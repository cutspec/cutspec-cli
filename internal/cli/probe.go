package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/cutspec/cutspec-cli/internal/schema"
)

var errNoLocalFFProbe = errors.New("local ffprobe not found in PATH: install FFmpeg, or pass --remote to upload the file and inspect it on the server")

// LocalMediaInfo mirrors the JSON shape of POST /v1/media/inspect for zero-upload local inspection.
type LocalMediaInfo struct {
	Source        string  `json:"source"`
	ProbeMode     string  `json:"probe_mode"`
	DurationSec   float64 `json:"duration_sec"`
	Width         int     `json:"width"`
	Height        int     `json:"height"`
	FPS           float64 `json:"fps"`
	BitrateBps    int64   `json:"bitrate_bps"`
	SizeBytes     int64   `json:"size_bytes"`
	FormatName    string  `json:"format_name"`
	VideoCodec    string  `json:"video_codec"`
	AudioCodec    string  `json:"audio_codec"`
	HasAudio      bool    `json:"has_audio"`
	PixFmt        string  `json:"pix_fmt,omitempty"`
	ColorSpace    string  `json:"color_space,omitempty"`
	ColorTransfer string  `json:"color_transfer,omitempty"`
	IsHDR         bool    `json:"is_hdr"`
}

// localFFProbe inspects a local media file using system ffprobe without uploading any bytes.
func localFFProbe(ctx context.Context, path string) (*LocalMediaInfo, error) {
	bin, err := exec.LookPath("ffprobe")
	if err != nil {
		return nil, errNoLocalFFProbe
	}
	// An absolute path and the whitelist: ffprobe would read a file name such
	// as "tcp:host" as a URL, and one that starts with "-" as an option.
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, bin,
		"-v", "error",
		"-protocol_whitelist", "file",
		"-print_format", "json",
		"-show_format",
		"-show_streams",
		"-i", abs,
	)
	var out, stderr bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("ffprobe failed: %w (%s)", err, strings.TrimSpace(stderr.String()))
	}

	var parsed struct {
		Format struct {
			FormatName string `json:"format_name"`
			Duration   string `json:"duration"`
			Size       string `json:"size"`
			BitRate    string `json:"bit_rate"`
		} `json:"format"`
		Streams []struct {
			CodecType     string `json:"codec_type"`
			CodecName     string `json:"codec_name"`
			Width         int    `json:"width"`
			Height        int    `json:"height"`
			PixFmt        string `json:"pix_fmt"`
			ColorSpace    string `json:"color_space"`
			ColorTransfer string `json:"color_transfer"`
			AvgFrameRate  string `json:"avg_frame_rate"`
			RFrameRate    string `json:"r_frame_rate"`
			Duration      string `json:"duration"`
			Tags          struct {
				Rotate string `json:"rotate"`
			} `json:"tags"`
			SideData []struct {
				Rotation float64 `json:"rotation"`
			} `json:"side_data_list"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(out.Bytes(), &parsed); err != nil {
		return nil, fmt.Errorf("parse ffprobe json: %w", err)
	}

	info := &LocalMediaInfo{
		Source:     path,
		ProbeMode:  "local_ffprobe",
		FormatName: parsed.Format.FormatName,
	}
	if d, err := strconv.ParseFloat(parsed.Format.Duration, 64); err == nil && d > 0 {
		info.DurationSec = math.Round(d*1000) / 1000
	}
	if sz, err := strconv.ParseInt(parsed.Format.Size, 10, 64); err == nil && sz > 0 {
		info.SizeBytes = sz
	} else if st, serr := os.Stat(path); serr == nil {
		info.SizeBytes = st.Size()
	}
	if br, err := strconv.ParseInt(parsed.Format.BitRate, 10, 64); err == nil && br > 0 {
		info.BitrateBps = br
	}

	for _, s := range parsed.Streams {
		switch s.CodecType {
		case "video":
			if info.VideoCodec != "" {
				continue
			}
			info.VideoCodec = s.CodecName
			info.Width = s.Width
			info.Height = s.Height
			if streamQuarterTurn(s.SideData, s.Tags.Rotate) {
				info.Width, info.Height = s.Height, s.Width
			}
			info.PixFmt = s.PixFmt
			info.ColorSpace = s.ColorSpace
			info.ColorTransfer = s.ColorTransfer
			info.FPS = parseFFProbeFPS(s.AvgFrameRate, s.RFrameRate)
			ct := strings.ToLower(s.ColorTransfer)
			if ct == "smpte2084" || ct == "arib-std-b67" {
				info.IsHDR = true
			}
			if info.DurationSec == 0 {
				if d, err := strconv.ParseFloat(s.Duration, 64); err == nil && d > 0 {
					info.DurationSec = math.Round(d*1000) / 1000
				}
			}
		case "audio":
			info.HasAudio = true
			if info.AudioCodec == "" {
				info.AudioCodec = s.CodecName
			}
			if info.DurationSec == 0 {
				if d, err := strconv.ParseFloat(s.Duration, 64); err == nil && d > 0 {
					info.DurationSec = math.Round(d*1000) / 1000
				}
			}
		}
	}
	return info, nil
}

func streamQuarterTurn(sideData []struct {
	Rotation float64 `json:"rotation"`
}, tagRotate string) bool {
	isQuarter := func(deg float64) bool {
		turn := math.Abs(math.Mod(deg, 180))
		return math.Abs(turn-90) < 1
	}
	for _, sd := range sideData {
		if isQuarter(sd.Rotation) {
			return true
		}
	}
	if deg, err := strconv.ParseFloat(strings.TrimSpace(tagRotate), 64); err == nil && isQuarter(deg) {
		return true
	}
	return false
}

func parseFFProbeFPS(avg, real string) float64 {
	for _, raw := range []string{avg, real} {
		if raw == "" || raw == "0/0" {
			continue
		}
		if parts := strings.SplitN(raw, "/", 2); len(parts) == 2 {
			num, err1 := strconv.ParseFloat(parts[0], 64)
			den, err2 := strconv.ParseFloat(parts[1], 64)
			if err1 == nil && err2 == nil && den > 0 && num > 0 {
				return math.Round((num/den)*1000) / 1000
			}
		} else if f, err := strconv.ParseFloat(raw, 64); err == nil && f > 0 {
			return math.Round(f*1000) / 1000
		}
	}
	return 0
}

// isLocalFile returns true when src is not a URI/URL and exists on the local filesystem.
func isLocalFile(src string) bool {
	s := strings.TrimSpace(src)
	if s == "" || strings.HasPrefix(s, "asset://") || strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "http://") {
		return false
	}
	st, err := os.Stat(s)
	return err == nil && !st.IsDir()
}

// injectJSONField adds key=val to a JSON object payload if not already present.
func injectJSONField(raw []byte, key string, val any) []byte {
	if val == nil || val == "" {
		return raw
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
		return raw
	}
	if _, exists := obj[key]; exists {
		return raw
	}
	obj[key] = val
	out, err := json.Marshal(obj)
	if err != nil {
		return raw
	}
	return out
}

func removeJSONField(raw []byte, key string) []byte {
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
		return raw
	}
	if _, exists := obj[key]; !exists {
		return raw
	}
	delete(obj, key)
	out, err := json.Marshal(obj)
	if err != nil {
		return raw
	}
	return out
}

// enrichParseError appends allowed enum values from the embedded JSON Schema when
// a JSON type mismatch occurs on an enum-constrained field (e.g. fit_duration).
func enrichParseError(parseErr error, schemaBytes []byte) string {
	if parseErr == nil {
		return ""
	}
	msg := parseErr.Error()
	var typeErr *json.UnmarshalTypeError
	if !errors.As(parseErr, &typeErr) || typeErr.Field == "" {
		return msg
	}
	enums, err := schema.ExtractSchemaEnums(schemaBytes)
	if err != nil {
		return msg
	}
	fieldLeaf := typeErr.Field
	if dot := strings.LastIndex(fieldLeaf, "."); dot >= 0 {
		fieldLeaf = fieldLeaf[dot+1:]
	}
	for path, vals := range enums {
		if path == typeErr.Field || strings.HasSuffix(path, "."+fieldLeaf) {
			if b, merr := json.Marshal(vals); merr == nil {
				return fmt.Sprintf("%s (allowed values for %s: %s)", msg, path, string(b))
			}
		}
	}
	return msg
}
