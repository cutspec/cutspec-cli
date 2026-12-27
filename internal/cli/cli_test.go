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
	if errs, ok := res["errors"].([]any); !ok || len(errs) != 0 {
		t.Fatalf("expected \"errors\": [], got %s", out.String())
	}

	invalidSpec := `{"output":{"format":"mp4","resolution":"320x180","fps":24},"sources":{},"timeline":[]}`
	out.Reset()
	errBuf.Reset()
	if code := Run(context.Background(), []string{"validate", "-"}, strings.NewReader(invalidSpec), &out, &errBuf); code == 0 {
		t.Fatalf("expected non-zero exit for invalid spec")
	}
}

func TestOfflineValidateReportsWarnings(t *testing.T) {
	// Valid, but the thumbnail is past the 1.5 s video: a warning with a fix.
	spec := `{"output":{"format":"mp4","resolution":"320x180","fps":24,"thumbnail":{"enabled":true,"at_seconds":9}},"sources":{"a":"asset://ast_1"},"timeline":[{"source":"a","start":0,"end":1.5}]}`

	var out, errBuf bytes.Buffer
	if code := Run(context.Background(), []string{"validate", "--json", "-"}, strings.NewReader(spec), &out, &errBuf); code != 0 {
		t.Fatalf("exit=%d out=%s err=%s", code, out.String(), errBuf.String())
	}
	var res struct {
		Valid    bool `json:"valid"`
		Warnings []struct {
			Code           string            `json:"code"`
			Path           string            `json:"path"`
			SuggestedPatch []json.RawMessage `json:"suggested_patch"`
		} `json:"warnings"`
	}
	if err := json.Unmarshal(out.Bytes(), &res); err != nil {
		t.Fatalf("parse: %v\n%s", err, out.String())
	}
	if !res.Valid || len(res.Warnings) != 1 || res.Warnings[0].Code != "THUMBNAIL_AFTER_END" ||
		res.Warnings[0].Path != "/output/thumbnail/at_seconds" || len(res.Warnings[0].SuggestedPatch) != 1 {
		t.Fatalf("unexpected result: %s", out.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := Run(context.Background(), []string{"validate", "-"}, strings.NewReader(spec), &out, &errBuf); code != 0 {
		t.Fatalf("text mode exit=%d err=%s", code, errBuf.String())
	}
	text := out.String()
	if !strings.HasPrefix(text, "VALID") || !strings.Contains(text, "warning THUMBNAIL_AFTER_END at /output/thumbnail/at_seconds") ||
		!strings.Contains(text, `suggested_patch: [{"op":"replace","path":"/output/thumbnail/at_seconds"`) {
		t.Fatalf("text output missing the warning:\n%s", text)
	}
}

func TestWriteQualityReport(t *testing.T) {
	var q qualityReport
	if err := json.Unmarshal([]byte(`{"integrated_lufs":-14.2,"true_peak_dbtp":-0.4,"black_segments":[{"start":0,"end":1.5}],
		"warnings":[{"code":"BLACK_SEGMENT","message":"the picture is black from 0.00s to 1.50s"}]}`), &q); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	writeQualityReport(&out, &q)
	want := "quality: loudness=-14.2 LUFS, true_peak=-0.4 dBTP\n" +
		"quality warning BLACK_SEGMENT: the picture is black from 0.00s to 1.50s\n"
	if out.String() != want {
		t.Fatalf("got:\n%s\nwant:\n%s", out.String(), want)
	}

	out.Reset()
	writeQualityReport(&out, &qualityReport{})
	if out.String() != "quality: no warnings\n" {
		t.Fatalf("clean report: %q", out.String())
	}
	// No audio track: no loudness line, only the warnings.
	out.Reset()
	writeQualityReport(&out, &qualityReport{Warnings: q.Warnings})
	if out.String() != "quality warning BLACK_SEGMENT: the picture is black from 0.00s to 1.50s\n" {
		t.Fatalf("report without audio: %q", out.String())
	}

	out.Reset()
	writeQualityReport(&out, nil)
	if out.Len() != 0 {
		t.Fatalf("no report must print nothing, got %q", out.String())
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

	t.Setenv("HOME", tmp)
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

func TestSchemaSectionAndEnums(t *testing.T) {
	var out, errBuf bytes.Buffer
	code := Run(context.Background(), []string{"schema", "--enums"}, nil, &out, &errBuf)
	if code != 0 {
		t.Fatalf("schema --enums exit=%d err=%s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "fit_duration") || !strings.Contains(out.String(), "trim") {
		t.Fatalf("expected fit_duration enum in output, got: %s", out.String())
	}

	out.Reset()
	errBuf.Reset()
	code = Run(context.Background(), []string{"schema", "--section", "output"}, nil, &out, &errBuf)
	if code != 0 {
		t.Fatalf("schema --section output exit=%d err=%s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), `"output"`) || !strings.Contains(out.String(), "resolution") {
		t.Fatalf("unexpected schema --section output: %s", out.String())
	}
}

func TestValidateRemoteFailsFastLocallyWithEnumHint(t *testing.T) {
	var remoteCalled atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		remoteCalled.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	t.Setenv("HOME", t.TempDir())
	t.Setenv("CUTSPEC_API_URL", srv.URL)
	t.Setenv("CUTSPEC_API_KEY", "cs_live_testkey12345678")

	// fit_duration passed as bool instead of string -> offline fail-fast with enum hint, 0 remote calls.
	badSpec := `{"output":{"format":"mp4","resolution":"1080x1920","fps":30},"sources":{"a":"asset://ast_1","bgm":"asset://ast_2"},"timeline":[{"source":"a","start":0,"end":2}],"audio_overlay":[{"source":"bgm","fit_duration":true}]}`
	var out, errBuf bytes.Buffer
	code := Run(context.Background(), []string{"validate", "--remote", "-"}, strings.NewReader(badSpec), &out, &errBuf)
	if code == 0 {
		t.Fatalf("expected validation failure, got exit 0")
	}
	if remoteCalled.Load() != 0 {
		t.Fatalf("expected 0 remote calls when offline validation fails, got %d", remoteCalled.Load())
	}
	if !strings.Contains(out.String(), "allowed values") || !strings.Contains(out.String(), "trim") {
		t.Fatalf("expected enum hint in error output, got: %s", out.String())
	}
}

func TestAuthStatusVerifyAndInspectAssetURI(t *testing.T) {
	tmp := t.TempDir()
	sample := filepath.Join(tmp, "clip.bin")
	if err := os.WriteFile(sample, []byte("not-a-real-video"), 0o644); err != nil {
		t.Fatal(err)
	}

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/assets":
			_ = json.NewEncoder(w).Encode(map[string]any{"assets": []any{}})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/uploads/init":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"instant_hit": true,
				"asset_id":    "ast_hit123",
				"asset_uri":   "asset://ast_hit123",
			})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/media/inspect":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"duration_sec": 12.5,
				"width":        1920,
				"height":       1080,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	t.Setenv("HOME", tmp)
	t.Setenv("CUTSPEC_API_URL", srv.URL)
	t.Setenv("CUTSPEC_API_KEY", "cs_live_testkey12345678")

	var out, errBuf bytes.Buffer
	code := Run(context.Background(), []string{"auth", "status", "--verify", "--json"}, nil, &out, &errBuf)
	if code != 0 {
		t.Fatalf("auth status --verify exit=%d err=%s out=%s", code, errBuf.String(), out.String())
	}
	if !strings.Contains(out.String(), `"verified": true`) {
		t.Fatalf("expected verified: true, got: %s", out.String())
	}

	out.Reset()
	errBuf.Reset()
	code = Run(context.Background(), []string{"inspect", "--remote", "--json", sample}, nil, &out, &errBuf)
	if code != 0 {
		t.Fatalf("inspect --remote exit=%d err=%s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), `"asset_uri": "asset://ast_hit123"`) {
		t.Fatalf("expected injected asset_uri in remote inspect output, got: %s", out.String())
	}
}

func TestFontsCommand(t *testing.T) {
	var out, errBuf bytes.Buffer
	if code := Run(context.Background(), []string{"fonts"}, nil, &out, &errBuf); code != 0 {
		t.Fatalf("fonts exit %d: %s", code, errBuf.String())
	}
	for _, want := range []string{"noto_sans_sc (default)", "lxgw_wenkai", "霞鹜文楷", "bebas_neue", "font_url", "OFL"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("fonts output missing %q:\n%s", want, out.String())
		}
	}

	out.Reset()
	if code := Run(context.Background(), []string{"fonts", "--json"}, nil, &out, &errBuf); code != 0 {
		t.Fatalf("fonts --json exit %d: %s", code, errBuf.String())
	}
	var cat struct {
		Default string `json:"default"`
		Fonts   []struct {
			ID string `json:"id"`
		} `json:"fonts"`
	}
	if err := json.Unmarshal(out.Bytes(), &cat); err != nil || cat.Default != "noto_sans_sc" || len(cat.Fonts) == 0 {
		t.Fatalf("fonts --json = %v, %s", err, out.String())
	}
}

// Installing the Skill for another deployment points it at that API.
func TestSkillAddUsesConfiguredAPI(t *testing.T) {
	t.Setenv("CUTSPEC_CONFIG", filepath.Join(t.TempDir(), "config.json"))
	t.Setenv("CUTSPEC_API_URL", "https://api.cutspec.cn/")
	dest := filepath.Join(t.TempDir(), "cutspec")
	var out, errBuf bytes.Buffer
	if code := Run(context.Background(), []string{"skill", "add", "--dir", dest}, nil, &out, &errBuf); code != 0 {
		t.Fatalf("skill add exit=%d stderr=%s", code, errBuf.String())
	}
	b, err := os.ReadFile(filepath.Join(dest, "references", "api-and-mcp.md"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "api.cutspec.dev") || !strings.Contains(string(b), "https://api.cutspec.cn") {
		t.Fatalf("skill not pointed at the configured API:\n%s", b)
	}
	if skillAPIRewriter(DefaultAPIURL) != nil {
		t.Fatal("default API must install the Skill unchanged")
	}
}

func TestSkillAPIRewriterKeepsPathPrefix(t *testing.T) {
	r := skillAPIRewriter("https://cutspec.cn/api/")
	if got := r.Replace("https://api.cutspec.dev/mcp and api.cutspec.dev/v1"); got != "https://cutspec.cn/api/mcp and cutspec.cn/api/v1" {
		t.Fatalf("got %s", got)
	}
}

func TestUploadMultipartStrategyConcurrent(t *testing.T) {
	var completedParts []map[string]any
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/uploads/init":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"asset_id":"ast_multi1",
				"asset_uri":"asset://ast_multi1",
				"instant_hit":false,
				"strategy":"multipart",
				"parts":[
					{"part_number":1,"size_bytes":4,"presigned_url":"` + srv.URL + `/put/1"},
					{"part_number":2,"size_bytes":4,"presigned_url":"` + srv.URL + `/put/2"},
					{"part_number":3,"size_bytes":2,"presigned_url":"` + srv.URL + `/put/3"}
				]
			}`))
		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/put/"):
			part := strings.TrimPrefix(r.URL.Path, "/put/")
			w.Header().Set("ETag", `"etag-`+part+`"`)
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodPost && r.URL.Path == "/v1/uploads/ast_multi1/complete":
			var body struct {
				Parts []map[string]any `json:"parts"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			completedParts = body.Parts
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"asset_id":"ast_multi1","status":"READY"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	src := filepath.Join(t.TempDir(), "big.mp4")
	if err := os.WriteFile(src, []byte("0123456789"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := NewClient(srv.URL, "cs_live_test")
	res, err := c.UploadFile(context.Background(), src)
	if err != nil {
		t.Fatalf("UploadFile multipart failed: %v", err)
	}
	if res.AssetURI != "asset://ast_multi1" || len(completedParts) != 3 {
		t.Fatalf("unexpected result=%+v parts=%+v", res, completedParts)
	}
	for i, wantETag := range []string{`"etag-1"`, `"etag-2"`, `"etag-3"`} {
		if completedParts[i]["etag"] != wantETag {
			t.Fatalf("part[%d] = %+v, want etag %s", i, completedParts[i], wantETag)
		}
	}
}

func TestContactSheetOmitsBase64WhenSavedToFile(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/media/contact-sheet":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"image_base64":"AAAA","image_url":"` + srv.URL + `/sheet.jpg","timestamps":[0,2]}`))
		case "/sheet.jpg":
			_, _ = w.Write([]byte("jpegbytes"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	t.Setenv("CUTSPEC_CONFIG", filepath.Join(t.TempDir(), "config.json"))
	t.Setenv("CUTSPEC_API_URL", srv.URL)
	t.Setenv("CUTSPEC_API_KEY", "cs_live_test")

	outFile := filepath.Join(t.TempDir(), "sheet.jpg")
	var out, errBuf bytes.Buffer
	if code := Run(context.Background(), []string{"contact-sheet", "-o", outFile, "--json", "asset://ast_1"}, nil, &out, &errBuf); code != 0 {
		t.Fatalf("contact-sheet failed: %s", errBuf.String())
	}
	if strings.Contains(out.String(), "image_base64") || !strings.Contains(out.String(), `"output_path"`) {
		t.Fatalf("expected base64 omitted and output_path added, got:\n%s", out.String())
	}
}

func TestLocalizeWaitJSONPreservesStudioURL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/workflows/localize":
			_, _ = w.Write([]byte(`{"job_id":"job-loc-1","status":"QUEUED","reserved_credits":100,"project_id":"proj-9","studio_url":"https://cutspec.dev/console/localize?project=proj-9"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/renders/job-loc-1":
			_, _ = w.Write([]byte(`{"job_id":"job-loc-1","status":"COMPLETED","progress":100,"actual_credits":80,"output_url":"https://example.invalid/out.mp4"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	t.Setenv("CUTSPEC_CONFIG", filepath.Join(t.TempDir(), "config.json"))
	t.Setenv("CUTSPEC_API_URL", srv.URL)
	t.Setenv("CUTSPEC_API_KEY", "cs_live_test")

	var out, errBuf bytes.Buffer
	if code := Run(context.Background(), []string{"localize", "--target-lang", "en", "--wait", "--poll-interval", "500ms", "--json", "asset://ast_1"}, nil, &out, &errBuf); code != 0 {
		t.Fatalf("localize failed: %s", errBuf.String())
	}
	if !strings.Contains(out.String(), `"project_id": "proj-9"`) || !strings.Contains(out.String(), `"studio_url": "https://cutspec.dev/console/localize?project=proj-9"`) {
		t.Fatalf("expected project_id and studio_url preserved in --wait --json output:\n%s", out.String())
	}
}

func TestDubPlanAcceptsSourceLangAndJSONFlagsAndRetries429(t *testing.T) {
	var attempts int
	var gotPayload map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/media/dub-plan" {
			http.NotFound(w, r)
			return
		}
		attempts++
		if attempts == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":{"code":"workspace_media_busy","message":"busy"}}`))
			return
		}
		_ = json.NewDecoder(r.Body).Decode(&gotPayload)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"target_lang":"zh","voice_rate":5.4,"segments":[]}`))
	}))
	defer srv.Close()
	t.Setenv("CUTSPEC_CONFIG", filepath.Join(t.TempDir(), "config.json"))
	t.Setenv("CUTSPEC_API_URL", srv.URL)
	t.Setenv("CUTSPEC_API_KEY", "cs_live_test")

	var out, errBuf bytes.Buffer
	code := Run(context.Background(), []string{"dub-plan", "--source-lang", "en", "--target-lang", "zh", "--json", "asset://ast_1"}, nil, &out, &errBuf)
	if code != 0 {
		t.Fatalf("dub-plan failed (code=%d): %s", code, errBuf.String())
	}
	if attempts != 2 {
		t.Fatalf("expected 429 auto-retry (2 attempts), got %d", attempts)
	}
	if gotPayload["language"] != "en" || gotPayload["target_lang"] != "zh" {
		t.Fatalf("unexpected dub-plan payload: %+v", gotPayload)
	}
}

func TestClientDoesNotRetryLongRetryAfter429(t *testing.T) {
	var attempts int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		w.Header().Set("Retry-After", "3600")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"code":"transcript_daily_limit","message":"daily limit reached"}}`))
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "cs_live_test")
	_, status, err := c.DoJSON(context.Background(), http.MethodPost, "/v1/media/transcript", map[string]any{"source": "asset://ast_1"}, nil, true)
	if err == nil || status != http.StatusTooManyRequests {
		t.Fatalf("expected 429 error, got status=%d err=%v", status, err)
	}
	if attempts != 1 {
		t.Fatalf("expected no retry when Retry-After > 10s, got %d attempts", attempts)
	}
}
