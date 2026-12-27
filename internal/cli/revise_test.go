package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestReviseSendsPatchAndPrintsSavings(t *testing.T) {
	var got struct {
		Patch   []map[string]any `json:"patch"`
		DryRun  bool             `json:"dry_run"`
		Refresh bool             `json:"refresh"`
	}
	var idemKey string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/renders/job-1/revise":
			idemKey = r.Header.Get("Idempotency-Key")
			body, _ := io.ReadAll(r.Body)
			if err := json.Unmarshal(body, &got); err != nil {
				t.Errorf("bad revise body %s: %v", body, err)
			}
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"job_id":"job-2","parent_job_id":"job-1","status":"QUEUED","reserved_credits":40}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/renders/job-2":
			_, _ = w.Write([]byte(`{"job_id":"job-2","parent_job_id":"job-1","status":"COMPLETED","progress":100,"reserved_credits":40,"actual_credits":5,"output_url":"https://example.invalid/out.mp4","cache_savings":{"tts":3,"rife":32}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CUTSPEC_API_URL", srv.URL)
	t.Setenv("CUTSPEC_API_KEY", "cs_live_testkey12345678")

	patch := `[{"op":"replace","path":"/timeline/0/end","value":2.5}]`
	var out, errBuf bytes.Buffer
	code := Run(context.Background(), []string{"revise", "job-1", "-", "--set", "/captions/highlight_color=#FFD400", "--set=/output/fps=60", "--wait", "--poll-interval", "500ms"},
		strings.NewReader(patch), &out, &errBuf)
	if code != 0 {
		t.Fatalf("revise exited %d: %s", code, errBuf.String())
	}
	if len(got.Patch) != 3 || got.DryRun || got.Refresh || idemKey == "" {
		t.Fatalf("unexpected request: %+v idempotency=%q", got, idemKey)
	}
	if got.Patch[1]["path"] != "/captions/highlight_color" || got.Patch[1]["value"] != "#FFD400" || got.Patch[1]["op"] != "add" {
		t.Fatalf("--set with a non-JSON value must become a string add: %+v", got.Patch[1])
	}
	if got.Patch[2]["value"] != float64(60) {
		t.Fatalf("--set with a JSON value must keep its type: %+v", got.Patch[2])
	}
	for _, want := range []string{"parent_job_id: job-1", "reused from cache (not charged): 35 (rife=32, tts=3) credits"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("output missing %q:\n%s", want, out.String())
		}
	}
}

func TestSetFlagsToPatchArrayIndexVsObjectMember(t *testing.T) {
	ops, err := setFlagsToPatch([]string{
		`/captions/highlight_color=#FFD400`,
		`/timeline/0/end=2.5`,
		`/timeline/1={"source":"cam","start":0,"end":3}`,
		`/timeline/-={"source":"cam","start":3,"end":5}`,
	})
	if err != nil {
		t.Fatalf("setFlagsToPatch: %v", err)
	}
	wantOps := []string{"add", "add", "replace", "add"}
	for i, raw := range ops {
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatalf("op[%d] unmarshal: %v", i, err)
		}
		if m["op"] != wantOps[i] {
			t.Errorf("op[%d] path=%v: got op=%v, want %s", i, m["path"], m["op"], wantOps[i])
		}
	}
}

func TestReviseNeedsAChange(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CUTSPEC_API_KEY", "cs_live_testkey12345678")
	var out, errBuf bytes.Buffer
	if code := Run(context.Background(), []string{"revise", "job-1"}, nil, &out, &errBuf); code == 0 {
		t.Fatal("revise with no patch, --set or --refresh must fail")
	}
	if !strings.Contains(errBuf.String(), "nothing to change") {
		t.Fatalf("unexpected error: %s", errBuf.String())
	}
	if code := Run(context.Background(), []string{"revise", "job-1", "--set", "captions=1"}, nil, &out, &errBuf); code == 0 {
		t.Fatal("--set without a JSON pointer must fail")
	}
}

func TestWithCacheRefresh(t *testing.T) {
	out, err := withCacheRefresh([]byte(`{"output":{"fps":30,"seed":12345678901234567890},"timeline":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), `"cache":"refresh"`) || !strings.Contains(string(out), `12345678901234567890`) {
		t.Fatalf("unexpected %s", out)
	}
	if out, err := withCacheRefresh([]byte(`{"timeline":[]}`)); err != nil || !strings.Contains(string(out), `"output":{"cache":"refresh"}`) {
		t.Fatalf("missing output must be created: %s %v", out, err)
	}
	if _, err := withCacheRefresh([]byte(`[1]`)); err == nil {
		t.Fatal("non-object timeline must fail")
	}
}
