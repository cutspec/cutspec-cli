package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
)

// stringList is a repeatable string flag.
type stringList []string

func (l *stringList) String() string     { return strings.Join(*l, ", ") }
func (l *stringList) Set(v string) error { *l = append(*l, v); return nil }

const reviseUsage = `usage: cutspec revise [--wait] [-o out.mp4] [--thumb cover.jpg] [--dry-run] [--refresh] [--json]
                      <job_id> (<patch.json | -> | --set <path>=<json> ...)

Creates a new render from <job_id>'s timeline with a JSON Patch (RFC 6902)
applied. Stages whose inputs did not change are reused and not charged.

  patch.json / -          a JSON Patch array, e.g.
                          [{"op":"replace","path":"/captions/highlight_color","value":"#FFD400"}]
  --set /path=<json>      shorthand for one "add" op ("replace" for array indices
                          like /timeline/1); repeatable. A value that is not valid
                          JSON is taken as a string:
                          --set /captions/highlight_color=#FFD400 --set /timeline/2/end=12.5
  --refresh               recompute every stage instead of reusing cached results
  --dry-run               print the revised timeline and estimated credits; create nothing`

func cmdRevise(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("revise", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprintln(stderr, reviseUsage)
		fmt.Fprintln(stderr, "\nFlags:")
		fs.PrintDefaults()
	}
	wait := fs.Bool("wait", false, "Poll until render completes or fails")
	outPath := fs.String("o", "", "Download finished video to local file (implies --wait)")
	thumbPath := fs.String("thumb", "", "Download auto-generated thumbnail JPEG to local file (implies --wait)")
	dryRun := fs.Bool("dry-run", false, "Print the revised timeline and credit estimate without creating a job")
	refresh := fs.Bool("refresh", false, "Recompute every stage instead of reusing cached results")
	var sets stringList
	fs.Var(&sets, "set", "Set or add one field: <json-pointer>=<json value> (repeatable)")
	idemKey := fs.String("idempotency-key", "", "Custom Idempotency-Key (auto-generated UUID if omitted)")
	pollInterval := fs.Duration("poll-interval", 2*time.Second, "Polling interval when --wait is enabled")
	asJSON := fs.Bool("json", false, "Output JSON")
	apiURL := fs.String("api-url", "", "Override API base URL")
	apiKey := fs.String("api-key", "", "Override API key")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return err
	}
	if len(pos) < 1 || len(pos) > 2 {
		return errors.New(reviseUsage)
	}
	jobID := strings.TrimSpace(pos[0])

	var ops []json.RawMessage
	if len(pos) == 2 {
		raw, err := readInputJSON(pos[1], stdin)
		if err != nil {
			return err
		}
		if err := json.Unmarshal(raw, &ops); err != nil {
			return fmt.Errorf("patch must be a JSON array of operations: %w", err)
		}
	}
	setOps, err := setFlagsToPatch(sets)
	if err != nil {
		return err
	}
	ops = append(ops, setOps...)
	if len(ops) == 0 && !*refresh {
		return errors.New("nothing to change: give a patch file, - for stdin, or --set (or --refresh to re-render unchanged)\n\n" + reviseUsage)
	}
	if ops == nil {
		ops = []json.RawMessage{}
	}

	client, err := newClientFromFlags(*apiURL, *apiKey)
	if err != nil {
		return err
	}
	key := strings.TrimSpace(*idemKey)
	if key == "" {
		key = "cli-" + uuid.NewString()
	}
	headers := map[string]string{}
	if !*dryRun {
		headers["Idempotency-Key"] = key
	}
	raw, _, err := client.DoJSON(ctx, http.MethodPost, "/v1/renders/"+url.PathEscape(jobID)+"/revise", map[string]any{
		"patch":   ops,
		"dry_run": *dryRun,
		"refresh": *refresh,
	}, headers, true)
	if err != nil {
		var apiErr *APIError
		if errors.As(err, &apiErr) && len(raw) > 0 && (*dryRun || apiErr.Code == "invalid_patch" || apiErr.Code == "validation_failed") {
			_ = writePrettyJSON(stdout, raw)
		}
		return err
	}
	if *dryRun {
		return writePrettyJSON(stdout, raw)
	}

	var submitResp struct {
		JobID           string `json:"job_id"`
		ParentJobID     string `json:"parent_job_id"`
		Status          string `json:"status"`
		ReservedCredits int    `json:"reserved_credits"`
	}
	_ = json.Unmarshal(raw, &submitResp)
	if !(*wait || *outPath != "" || *thumbPath != "") {
		if *asJSON {
			return writePrettyJSON(stdout, raw)
		}
		fmt.Fprintf(stdout, "job_id: %s  parent_job_id: %s  status: %s  reserved_credits: %d\n",
			submitResp.JobID, submitResp.ParentJobID, submitResp.Status, submitResp.ReservedCredits)
		return nil
	}
	return pollAndDownload(ctx, client, submitResp.JobID, *pollInterval, *outPath, *thumbPath, *asJSON, stdout, stderr)
}

// isArrayIndexToken reports whether a JSON Pointer reference token (RFC 6901)
// is a non-negative array index ("0" or "[1-9][0-9]*").
func isArrayIndexToken(seg string) bool {
	if seg == "" {
		return false
	}
	if seg == "0" {
		return true
	}
	if seg[0] < '1' || seg[0] > '9' {
		return false
	}
	for i := 1; i < len(seg); i++ {
		if seg[i] < '0' || seg[i] > '9' {
			return false
		}
	}
	return true
}

// setFlagsToPatch turns --set <pointer>=<value> flags into RFC 6902 patch ops.
// Object members and array appends ("/-") use "add" so absent optional fields
// can be created; numeric array indices (e.g. "/timeline/1") use "replace" so
// existing elements are updated rather than shifted by insertion.
func setFlagsToPatch(sets []string) ([]json.RawMessage, error) {
	ops := make([]json.RawMessage, 0, len(sets))
	for _, s := range sets {
		path, val, ok := strings.Cut(s, "=")
		path = strings.TrimSpace(path)
		if !ok || !strings.HasPrefix(path, "/") {
			return nil, fmt.Errorf("--set %q: want <json-pointer>=<value>, e.g. /captions/highlight_color=#FFD400", s)
		}
		value := json.RawMessage(val)
		if !json.Valid(value) {
			quoted, _ := json.Marshal(val)
			value = quoted
		}
		opName := "add"
		if idx := strings.LastIndex(path, "/"); idx >= 0 && isArrayIndexToken(path[idx+1:]) {
			opName = "replace"
		}
		op, err := json.Marshal(map[string]any{"op": opName, "path": path, "value": value})
		if err != nil {
			return nil, err
		}
		ops = append(ops, op)
	}
	return ops, nil
}

// withCacheRefresh returns timeline JSON with output.cache set to "refresh".
func withCacheRefresh(payload []byte) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(payload))
	dec.UseNumber()
	var doc map[string]any
	if err := dec.Decode(&doc); err != nil || doc == nil {
		return nil, errors.New("--refresh: timeline must be a JSON object")
	}
	output, ok := doc["output"].(map[string]any)
	if !ok {
		if doc["output"] != nil {
			return nil, errors.New("--refresh: output must be a JSON object")
		}
		output = map[string]any{}
		doc["output"] = output
	}
	output["cache"] = "refresh"
	return json.Marshal(doc)
}

// formatCacheSavings renders a job's cache_savings as "12 (tts=3, rife=9)",
// or "" when nothing was reused.
func formatCacheSavings(savings map[string]int) string {
	total := 0
	parts := make([]string, 0, len(savings))
	for k, v := range savings {
		if v > 0 {
			total += v
			parts = append(parts, fmt.Sprintf("%s=%d", k, v))
		}
	}
	if total == 0 {
		return ""
	}
	sort.Strings(parts)
	return fmt.Sprintf("%d (%s)", total, strings.Join(parts, ", "))
}
