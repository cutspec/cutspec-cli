package cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Client is a thin HTTP client for the CutSpec REST API and Direct-to-R2 uploads.
type Client struct {
	BaseURL    string
	APIKey     string
	HTTPClient *http.Client
}

// APIError represents a non-2xx JSON response from the CutSpec API.
type APIError struct {
	StatusCode int
	Code       string
	Message    string
	RawBody    string
}

func (e *APIError) Error() string {
	if e.Code != "" && e.Message != "" {
		return fmt.Sprintf("HTTP %d (%s): %s", e.StatusCode, e.Code, e.Message)
	}
	if e.Message != "" {
		return fmt.Sprintf("HTTP %d: %s", e.StatusCode, e.Message)
	}
	return fmt.Sprintf("HTTP %d: %s", e.StatusCode, strings.TrimSpace(e.RawBody))
}

func NewClient(baseURL, apiKey string) *Client {
	return &Client{
		BaseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		APIKey:  strings.TrimSpace(apiKey),
		HTTPClient: &http.Client{
			Timeout: 120 * time.Second,
		},
	}
}

func (c *Client) requireKey() error {
	if c.APIKey == "" {
		return errors.New("API key is required: set CUTSPEC_API_KEY or run `cutspec auth set-key <cs_live_...>`")
	}
	return nil
}

// DoJSON performs an authenticated JSON request and returns the raw response body.
func (c *Client) DoJSON(ctx context.Context, method, path string, body any, extraHeaders map[string]string, requireAuth bool) ([]byte, int, error) {
	if requireAuth {
		if err := c.requireKey(); err != nil {
			return nil, 0, err
		}
	}
	var reader io.Reader
	if body != nil {
		switch v := body.(type) {
		case []byte:
			reader = bytes.NewReader(v)
		case json.RawMessage:
			reader = bytes.NewReader(v)
		default:
			encoded, err := json.Marshal(v)
			if err != nil {
				return nil, 0, fmt.Errorf("marshal request: %w", err)
			}
			reader = bytes.NewReader(encoded)
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, reader)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", "cutspec-cli/"+Version)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
	}
	for k, v := range extraHeaders {
		req.Header.Set(k, v)
	}

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	if resp.StatusCode >= 400 {
		apiErr := &APIError{StatusCode: resp.StatusCode, RawBody: string(raw)}
		var envelope struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(raw, &envelope) == nil && (envelope.Error.Code != "" || envelope.Error.Message != "") {
			apiErr.Code = envelope.Error.Code
			apiErr.Message = envelope.Error.Message
		}
		return raw, resp.StatusCode, apiErr
	}
	return raw, resp.StatusCode, nil
}

// UploadResult summarizes a completed Direct-to-R2 upload or SHA-256 instant hit.
type UploadResult struct {
	AssetID    string `json:"asset_id"`
	AssetURI   string `json:"asset_uri"`
	Filename   string `json:"filename"`
	SizeBytes  int64  `json:"size_bytes"`
	SHA256     string `json:"sha256"`
	InstantHit bool   `json:"instant_hit"`
}

// UploadFile computes SHA-256, negotiates /v1/uploads/init (single, multipart, or instant hit),
// uploads bytes directly to R2, and finalizes /v1/uploads/{asset_id}/complete.
func (c *Client) UploadFile(ctx context.Context, localPath string) (*UploadResult, error) {
	if err := c.requireKey(); err != nil {
		return nil, err
	}
	fi, err := os.Stat(localPath)
	if err != nil {
		return nil, err
	}
	if fi.IsDir() {
		return nil, fmt.Errorf("%s is a directory", localPath)
	}
	digest, err := hashFileSHA256(localPath)
	if err != nil {
		return nil, fmt.Errorf("hash %s: %w", localPath, err)
	}
	filename := filepath.Base(localPath)
	contentType := detectContentType(localPath)

	initPayload := map[string]any{
		"filename":     filename,
		"size_bytes":   fi.Size(),
		"content_type": contentType,
		"sha256":       digest,
	}
	raw, _, err := c.DoJSON(ctx, http.MethodPost, "/v1/uploads/init", initPayload, nil, true)
	if err != nil {
		return nil, fmt.Errorf("upload init: %w", err)
	}

	var initResp struct {
		AssetID      string `json:"asset_id"`
		AssetURI     string `json:"asset_uri"`
		InstantHit   bool   `json:"instant_hit"`
		UploadType   string `json:"upload_type"`
		UploadURL    string `json:"upload_url"`
		PresignedURL string `json:"presigned_url"`
		Parts        []struct {
			PartNumber   int    `json:"part_number"`
			SizeBytes    int64  `json:"size_bytes"`
			PresignedURL string `json:"presigned_url"`
		} `json:"parts"`
	}
	if err := json.Unmarshal(raw, &initResp); err != nil {
		return nil, fmt.Errorf("decode upload init response: %w", err)
	}
	uri := initResp.AssetURI
	if uri == "" && initResp.AssetID != "" {
		uri = "asset://" + initResp.AssetID
	}

	if initResp.InstantHit {
		return &UploadResult{
			AssetID:    initResp.AssetID,
			AssetURI:   uri,
			Filename:   filename,
			SizeBytes:  fi.Size(),
			SHA256:     digest,
			InstantHit: true,
		}, nil
	}

	f, err := os.Open(localPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	// Use a client without a short timeout for large direct-to-R2 uploads.
	uploadHTTP := &http.Client{Timeout: 30 * time.Minute}
	var completedParts []map[string]any

	if initResp.UploadType == "multipart" && len(initResp.Parts) > 0 {
		var offset int64
		for _, part := range initResp.Parts {
			sr := io.NewSectionReader(f, offset, part.SizeBytes)
			etag, uerr := putPresigned(ctx, uploadHTTP, part.PresignedURL, sr, part.SizeBytes, "")
			if uerr != nil {
				return nil, fmt.Errorf("upload part %d: %w", part.PartNumber, uerr)
			}
			completedParts = append(completedParts, map[string]any{
				"part_number": part.PartNumber,
				"etag":        etag,
			})
			offset += part.SizeBytes
		}
	} else {
		putURL := initResp.UploadURL
		if putURL == "" {
			putURL = initResp.PresignedURL
		}
		if putURL == "" {
			return nil, errors.New("upload init returned no presigned URL")
		}
		if _, err := putPresigned(ctx, uploadHTTP, putURL, f, fi.Size(), contentType); err != nil {
			return nil, fmt.Errorf("upload to R2: %w", err)
		}
	}

	compBody := map[string]any{}
	if len(completedParts) > 0 {
		compBody["parts"] = completedParts
	}
	if _, _, err := c.DoJSON(ctx, http.MethodPost, "/v1/uploads/"+initResp.AssetID+"/complete", compBody, nil, true); err != nil {
		return nil, fmt.Errorf("upload complete: %w", err)
	}

	return &UploadResult{
		AssetID:    initResp.AssetID,
		AssetURI:   uri,
		Filename:   filename,
		SizeBytes:  fi.Size(),
		SHA256:     digest,
		InstantHit: false,
	}, nil
}

// DownloadFile downloads a public/signed URL to a local file path.
func (c *Client) DownloadFile(ctx context.Context, rawURL, destPath string) (int64, error) {
	dlClient := &http.Client{Timeout: 30 * time.Minute}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return 0, err
	}
	resp, err := dlClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return 0, fmt.Errorf("download failed: HTTP %d", resp.StatusCode)
	}
	if dir := filepath.Dir(destPath); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return 0, err
		}
	}
	tmp := destPath + ".part"
	out, err := os.Create(tmp)
	if err != nil {
		return 0, err
	}
	n, copyErr := io.Copy(out, resp.Body)
	closeErr := out.Close()
	if copyErr != nil {
		_ = os.Remove(tmp)
		return 0, copyErr
	}
	if closeErr != nil {
		_ = os.Remove(tmp)
		return 0, closeErr
	}
	if err := os.Rename(tmp, destPath); err != nil {
		_ = os.Remove(tmp)
		return 0, err
	}
	return n, nil
}

func putPresigned(ctx context.Context, hc *http.Client, url string, body io.Reader, size int64, contentType string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, url, body)
	if err != nil {
		return "", err
	}
	req.ContentLength = size
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := hc.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return "", fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	return resp.Header.Get("ETag"), nil
}

func hashFileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func detectContentType(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mp4", ".m4v":
		return "video/mp4"
	case ".mov":
		return "video/quicktime"
	case ".webm":
		return "video/webm"
	case ".mkv":
		return "video/x-matroska"
	case ".mp3":
		return "audio/mpeg"
	case ".wav":
		return "audio/wav"
	case ".m4a":
		return "audio/mp4"
	case ".aac":
		return "audio/aac"
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	case ".cube":
		return "text/plain"
	}
	if ct := mime.TypeByExtension(filepath.Ext(path)); ct != "" {
		return ct
	}
	return "application/octet-stream"
}
