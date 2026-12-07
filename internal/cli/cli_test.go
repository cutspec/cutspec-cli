package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestAuthConfigLifecycle(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.json")
	t.Setenv("CUTSPEC_CONFIG", cfgPath)
	t.Setenv("CUTSPEC_API_KEY", "")
	t.Setenv("CUTSPEC_API_URL", "")

	var out, errBuf bytes.Buffer
	code := Run(context.Background(), []string{"auth", "set-key", "cs_live_1234567890abcdef", "--api-url", "https://api.example.com/"}, nil, &out, &errBuf)
	if code != 0 {
		t.Fatalf("auth set-key exit=%d stderr=%s", code, errBuf.String())
	}

	fi, err := os.Stat(cfgPath)
	if err != nil {
		t.Fatalf("stat config: %v", err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("expected 0600 permissions, got %o", fi.Mode().Perm())
	}

	out.Reset()
	code = Run(context.Background(), []string{"auth", "status", "--json"}, nil, &out, &errBuf)
	if code != 0 {
		t.Fatalf("auth status exit=%d stderr=%s", code, errBuf.String())
	}
	var st map[string]any
	if err := json.Unmarshal(out.Bytes(), &st); err != nil {
		t.Fatalf("decode status json: %v", err)
	}
	if st["api_url"] != "https://api.example.com" || st["configured"] != true {
		t.Fatalf("unexpected status: %v", st)
	}
	if strings.Contains(st["api_key"].(string), "1234567890") {
		t.Fatalf("expected masked api_key, got %s", st["api_key"])
	}

	out.Reset()
	code = Run(context.Background(), []string{"auth", "logout"}, nil, &out, &errBuf)
	if code != 0 {
		t.Fatalf("auth logout exit=%d", code)
	}
	if _, err := os.Stat(cfgPath); !os.IsNotExist(err) {
		t.Fatalf("expected config file removed")
	}
}

func TestSchemaAndOfflineValidate(t *testing.T) {
	var out, errBuf bytes.Buffer
	if code := Run(context.Background(), []string{"schema"}, nil, &out, &errBuf); code != 0 {
		t.Fatalf("schema exit=%d stderr=%s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), `"CutSpec Declarative Timeline Schema"`) {
		t.Fatalf("unexpected schema output")
	}

	validSpec := `{"output":{"format":"mp4","resolution":"320x180","fps":24},"sources":{"a":"asset://ast_1"},"timeline":[{"source":"a","start":0,"end":1.5}]}`
	out.Reset()
	errBuf.Reset()
	if code := Run(context.Background(), []string{"validate", "--json", "-"}, strings.NewReader(validSpec), &out, &errBuf); code != 0 {
		t.Fatalf("validate valid exit=%d out=%s err=%s", code, out.String(), errBuf.String())
	}
	var res map[string]any
	if err := json.Unmarshal(out.Bytes(), &res); err != nil || res["valid"] != true {
		t.Fatalf("expected valid=true, got %s", out.String())
	}

	invalidSpec := `{"output":{"format":"mp4","resolution":"320x180","fps":24},"sources":{},"timeline":[]}`
	out.Reset()
	errBuf.Reset()
	if code := Run(context.Background(), []string{"validate", "-"}, strings.NewReader(invalidSpec), &out, &errBuf); code == 0 {
		t.Fatalf("expected non-zero exit for invalid spec")
	}
}

func TestUploadAndRenderWaitDownload(t *testing.T) {
	tmp := t.TempDir()
	sample := filepath.Join(tmp, "clip.mp4")
	if err := os.WriteFile(sample, []byte("fake-mp4-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}

	var uploadedBytes []byte
	var polls atomic.Int32
	var gotIdemKey string

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/uploads/init":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"asset_id":    "ast_test123",
				"asset_uri":   "asset://ast_test123",
				"upload_type": "single",
				"upload_url":  srv.URL + "/r2-put",
			})
		case r.Method == http.MethodPut && r.URL.Path == "/r2-put":
			uploadedBytes, _ = io.ReadAll(r.Body)
			w.Header().Set("ETag", `"etag1"`)
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodPost && r.URL.Path == "/v1/uploads/ast_test123/complete":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"asset_id": "ast_test123", "status": "READY"})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/renders":
			gotIdemKey = r.Header.Get("Idempotency-Key")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(map[string]any{"job_id": "job_999", "status": "QUEUED", "reserved_credits": 2})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/renders/job_999":
			n := polls.Add(1)
			w.Header().Set("Content-Type", "application/json")
			if n == 1 {
				_ = json.NewEncoder(w).Encode(map[string]any{"job_id": "job_999", "status": "ENCODING_FINAL", "progress": 60})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"job_id":         "job_999",
				"status":         "COMPLETED",
				"progress":       100,
				"actual_credits": 2,
				"output_url":     srv.URL + "/out.mp4",
				"thumbnail_url":  srv.URL + "/thumb.jpg",
			})
		case r.Method == http.MethodGet && r.URL.Path == "/out.mp4":
			_, _ = w.Write([]byte("rendered-mp4-data"))
		case r.Method == http.MethodGet && r.URL.Path == "/thumb.jpg":
			_, _ = w.Write([]byte("\xff\xd8thumb-jpeg"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	t.Setenv("CUTSPEC_API_URL", srv.URL)
	t.Setenv("CUTSPEC_API_KEY", "cs_live_testkey12345678")

	var out, errBuf bytes.Buffer
	code := Run(context.Background(), []string{"upload", "--json", sample}, nil, &out, &errBuf)
	if code != 0 {
		t.Fatalf("upload exit=%d err=%s", code, errBuf.String())
	}
	if string(uploadedBytes) != "fake-mp4-bytes" {
		t.Fatalf("unexpected R2 PUT bytes: %q", string(uploadedBytes))
	}

	outFile := filepath.Join(tmp, "out.mp4")
	thumbFile := filepath.Join(tmp, "thumb.jpg")
	spec := `{"output":{"format":"mp4","resolution":"320x180","fps":24,"thumbnail":{"enabled":true,"at_seconds":0.5}},"sources":{"a":"asset://ast_test123"},"timeline":[{"source":"a","start":0,"end":1.0}]}`
	out.Reset()
	errBuf.Reset()
	code = Run(context.Background(), []string{"render", "--wait", "--poll-interval", "500ms", "-o", outFile, "--thumb", thumbFile, "--json", "-"}, strings.NewReader(spec), &out, &errBuf)
	if code != 0 {
		t.Fatalf("render exit=%d out=%s err=%s", code, out.String(), errBuf.String())
	}
	if !strings.HasPrefix(gotIdemKey, "cli-") {
		t.Fatalf("expected auto-generated cli-* Idempotency-Key, got %q", gotIdemKey)
	}
	gotOut, _ := os.ReadFile(outFile)
	gotThumb, _ := os.ReadFile(thumbFile)
	if string(gotOut) != "rendered-mp4-data" || string(gotThumb) != "\xff\xd8thumb-jpeg" {
		t.Fatalf("downloaded files mismatch: out=%q thumb=%q", string(gotOut), string(gotThumb))
	}
}

func TestSkillAddAndList(t *testing.T) {
	tmp := t.TempDir()
	dest := filepath.Join(tmp, "my-skills", "cutspec")

	var out, errBuf bytes.Buffer
	code := Run(context.Background(), []string{"skill", "add", "--dir", dest, "--json"}, nil, &out, &errBuf)
	if code != 0 {
		t.Fatalf("skill add exit=%d stderr=%s", code, errBuf.String())
	}
	for _, rel := range []string{
		"SKILL.md",
		filepath.Join("references", "timeline-capabilities.md"),
		filepath.Join("references", "recipes.md"),
		filepath.Join("references", "api-and-mcp.md"),
	} {
		if _, err := os.Stat(filepath.Join(dest, rel)); err != nil {
			t.Fatalf("expected installed file %s: %v", rel, err)
		}
	}

	out.Reset()
	errBuf.Reset()
	code = Run(context.Background(), []string{"skill", "list", "--json"}, nil, &out, &errBuf)
	if code != 0 {
		t.Fatalf("skill list exit=%d stderr=%s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "SKILL.md") || !strings.Contains(out.String(), "references/recipes.md") {
		t.Fatalf("unexpected skill list output: %s", out.String())
	}
}
