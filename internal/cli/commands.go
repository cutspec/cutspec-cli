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
	"os"
	"strings"
	"time"

	"github.com/cutspec/cutspec-cli/internal/schema"
	"github.com/google/uuid"
)

// Version is overridden at build time via -ldflags.
var Version = "0.1.0"

// Run executes the CutSpec CLI with the provided arguments and stdio streams.
// Returns the process exit code.
func Run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		printRootUsage(stdout)
		return 0
	}

	cmd := args[0]
	rest := args[1:]

	var err error
	switch cmd {
	case "version", "--version", "-v":
		fmt.Fprintf(stdout, "cutspec %s\n", Version)
		return 0
	case "auth":
		err = cmdAuth(ctx, rest, stdin, stdout, stderr)
	case "upload":
		err = cmdUpload(ctx, rest, stdout, stderr)
	case "assets":
		err = cmdAssets(ctx, rest, stdout, stderr)
	case "inspect":
		err = cmdInspect(ctx, rest, stdout, stderr)
	case "silences":
		err = cmdSilences(ctx, rest, stdout, stderr)
	case "contact-sheet":
		err = cmdContactSheet(ctx, rest, stdout, stderr)
	case "transcript":
		err = cmdTranscript(ctx, rest, stdout, stderr)
	case "dub-plan":
		err = cmdDubPlan(ctx, rest, stdout, stderr)
	case "localize":
		err = cmdLocalize(ctx, rest, stdout, stderr)
	case "tts":
		err = cmdTTS(ctx, rest, stdin, stdout, stderr)
	case "schema":
		err = cmdSchema(ctx, rest, stdout, stderr)
	case "fonts":
		err = cmdFonts(rest, stdout, stderr)
	case "validate":
		err = cmdValidate(ctx, rest, stdin, stdout, stderr)
	case "render":
		err = cmdRender(ctx, rest, stdin, stdout, stderr)
	case "status":
		err = cmdStatus(ctx, rest, stdout, stderr)
	case "cancel":
		err = cmdCancel(ctx, rest, stdout, stderr)
	case "retry":
		err = cmdRetry(ctx, rest, stdout, stderr)
	case "revise":
		err = cmdRevise(ctx, rest, stdin, stdout, stderr)
	case "jobs":
		err = cmdJobs(ctx, rest, stdout, stderr)
	case "skill":
		err = cmdSkill(rest, stdout, stderr)
	default:
		fmt.Fprintf(stderr, "unknown command: %s\n\n", cmd)
		printRootUsage(stderr)
		return 2
	}

	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	return 0
}

func printRootUsage(w io.Writer) {
	fmt.Fprint(w, `CutSpec CLI — AI-native declarative video editing

Usage:
  cutspec <command> [flags] [args]

Commands:
  auth            Manage API key and endpoint (~/.config/cutspec/config.json)
  upload          Upload local media to R2 (SHA-256 instant dedupe) -> asset://...
  assets          List or delete uploaded workspace assets ('assets delete <asset_id>')
  inspect         Probe media metadata (0 credits; accepts local file, asset://, or https://)
  silences        Detect silent intervals in media (0 credits)
  contact-sheet   Extract tiled JPEG contact sheet (0 credits)
  transcript      Transcribe speech with word-level timestamps (0 credits)
  dub-plan        Plan a video translation dub: timed sentences + syllable budgets (0 credits)
  localize        One-step video localization: translate, dub, captions, optional subtitle erase & lip-sync
  tts             Synthesize speech audio (Fish Audio / OpenAI-compatible) -> asset://...
  schema          Print canonical Timeline JSON Schema
  fonts           List bundled caption fonts for captions.font (--json for machine output)
  validate        Validate Timeline JSON (offline by default, or --remote for credit estimate)
  render          Submit declarative Timeline JSON (--wait, -o out.mp4, --thumb cover.jpg, --refresh)
  status          Check or poll render job status (supports --wait, -o, --thumb)
  cancel          Cancel an active render job and refund reserved credits
  retry           Retry a failed render job (--wait, -o out.mp4, --thumb cover.jpg, --refresh)
  revise          Re-render an earlier job with only the changes (JSON Patch or --set)
  jobs            List recent render jobs
  skill           Install embedded CutSpec Agent Skill (add / install / list)
  version         Print CLI version

Environment:
  CUTSPEC_API_KEY   API key (cs_live_...), overrides saved config
  CUTSPEC_API_URL   API base URL (default: https://api.cutspec.dev)

Run 'cutspec <command> --help' for command-specific flags.
`)
}

func newClientFromFlags(apiURL, apiKey string) (*Client, error) {
	cfg, err := LoadConfig()
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(apiURL) != "" {
		cfg.APIURL = strings.TrimRight(strings.TrimSpace(apiURL), "/")
	}
	if strings.TrimSpace(apiKey) != "" {
		cfg.APIKey = strings.TrimSpace(apiKey)
	}
	return NewClient(cfg.APIURL, cfg.APIKey), nil
}

// resolveSource accepts an asset:// URI, an https:// URL, or an existing local file path
// (automatically uploading local files via Direct-to-R2).
// Returns (resolvedURI, wasUploaded, error).
func resolveSource(ctx context.Context, client *Client, src string, stderr io.Writer, quiet bool) (string, bool, error) {
	src = strings.TrimSpace(src)
	if src == "" {
		return "", false, errors.New("source is required")
	}
	if strings.HasPrefix(src, "asset://") || strings.HasPrefix(src, "https://") || strings.HasPrefix(src, "http://") {
		return src, false, nil
	}
	if _, err := os.Stat(src); err == nil {
		if !quiet {
			fmt.Fprintf(stderr, "uploading %s...\n", src)
		}
		res, uerr := client.UploadFile(ctx, src)
		if uerr != nil {
			return "", false, uerr
		}
		return res.AssetURI, true, nil
	}
	return src, false, nil
}

func writePrettyJSON(w io.Writer, raw []byte) error {
	var buf bytes.Buffer
	if err := json.Indent(&buf, raw, "", "  "); err != nil {
		_, werr := w.Write(raw)
		return werr
	}
	buf.WriteByte('\n')
	_, err := w.Write(buf.Bytes())
	return err
}

func readInputJSON(path string, stdin io.Reader) ([]byte, error) {
	if path == "-" {
		return io.ReadAll(io.LimitReader(stdin, 16<<20))
	}
	return os.ReadFile(path)
}

// parseInterspersed parses flags even when flags appear after positional arguments
// (e.g. `cutspec render timeline.json --wait -o out.mp4` or `cutspec upload a.mp4 --json`).
func parseInterspersed(fs *flag.FlagSet, args []string) ([]string, error) {
	var flagArgs, posArgs []string
	boolFlags := map[string]bool{}
	fs.VisitAll(func(f *flag.Flag) {
		if bf, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && bf.IsBoolFlag() {
			boolFlags[f.Name] = true
		}
	})
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			posArgs = append(posArgs, args[i+1:]...)
			break
		}
		if strings.HasPrefix(a, "-") && a != "-" {
			flagArgs = append(flagArgs, a)
			name := strings.TrimLeft(a, "-")
			if strings.Contains(name, "=") || boolFlags[name] || name == "h" || name == "help" {
				continue
			}
			if i+1 < len(args) {
				i++
				flagArgs = append(flagArgs, args[i])
			}
		} else {
			posArgs = append(posArgs, a)
		}
	}
	if err := fs.Parse(flagArgs); err != nil {
		return nil, err
	}
	return append(posArgs, fs.Args()...), nil
}

// --- auth ---

func cmdAuth(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprint(stdout, `Usage:
  cutspec auth set-key [--api-url https://api.cutspec.dev]   # asks for the key
  cutspec auth set-key - < key.txt                           # reads the key from stdin
  cutspec auth status [--verify] [--json]
  cutspec auth logout
`)
		return nil
	}
	switch args[0] {
	case "set-key":
		fs := flag.NewFlagSet("auth set-key", flag.ContinueOnError)
		fs.SetOutput(stderr)
		apiURL := fs.String("api-url", "", "API base URL (default: https://api.cutspec.dev)")
		pos, err := parseInterspersed(fs, args[1:])
		if err != nil {
			return err
		}
		var key string
		if len(pos) > 0 && pos[0] != "-" {
			key = strings.TrimSpace(pos[0])
			fmt.Fprintln(stderr, "note: a key in the command line stays in the shell history; run `cutspec auth set-key` without it to be asked for the key")
		} else if key, err = readAPIKey(ctx, strings.Join(pos, " "), stdin, stderr); err != nil {
			return err
		}
		cfg, _ := LoadConfig()
		cfg.APIKey = key
		if strings.TrimSpace(*apiURL) != "" {
			cfg.APIURL = strings.TrimSpace(*apiURL)
		}
		if err := SaveConfig(cfg); err != nil {
			return err
		}
		p, _ := ConfigPath()
		fmt.Fprintf(stdout, "Saved API key (%s) for %s -> %s\n", MaskKey(cfg.APIKey), cfg.APIURL, p)
		return nil
	case "status":
		fs := flag.NewFlagSet("auth status", flag.ContinueOnError)
		fs.SetOutput(stderr)
		verify := fs.Bool("verify", false, "Verify API connectivity and key validity against the server")
		asJSON := fs.Bool("json", false, "Output JSON")
		apiURL := fs.String("api-url", "", "Override API base URL")
		apiKey := fs.String("api-key", "", "Override API key")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		cfg, err := LoadConfig()
		if err != nil {
			return err
		}
		if strings.TrimSpace(*apiURL) != "" {
			cfg.APIURL = strings.TrimRight(strings.TrimSpace(*apiURL), "/")
		}
		if strings.TrimSpace(*apiKey) != "" {
			cfg.APIKey = strings.TrimSpace(*apiKey)
		}
		p, _ := ConfigPath()
		out := map[string]any{
			"api_url":     cfg.APIURL,
			"api_key":     MaskKey(cfg.APIKey),
			"configured":  cfg.APIKey != "",
			"config_path": p,
		}
		var verifyErr error
		if *verify {
			client := NewClient(cfg.APIURL, cfg.APIKey)
			_, status, reqErr := client.DoJSON(ctx, http.MethodGet, "/v1/assets?limit=1", nil, nil, true)
			if reqErr != nil {
				out["verified"] = false
				out["verify_error"] = reqErr.Error()
				verifyErr = reqErr
			} else {
				out["verified"] = true
				out["http_status"] = status
			}
		}
		if *asJSON {
			b, _ := json.MarshalIndent(out, "", "  ")
			fmt.Fprintln(stdout, string(b))
			return verifyErr
		}
		fmt.Fprintf(stdout, "API URL:     %s\nAPI Key:     %s\nConfig Path: %s\n", cfg.APIURL, MaskKey(cfg.APIKey), p)
		if *verify {
			if verifyErr != nil {
				fmt.Fprintf(stdout, "Verified:    FAILED (%v)\n", verifyErr)
				return verifyErr
			}
			fmt.Fprintln(stdout, "Verified:    OK (connected & authenticated)")
		}
		return nil
	case "logout":
		if err := ClearConfig(); err != nil {
			return err
		}
		fmt.Fprintln(stdout, "Cleared saved CutSpec CLI credentials.")
		return nil
	default:
		return fmt.Errorf("unknown auth subcommand: %s", args[0])
	}
}

// --- upload ---

func cmdUpload(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("upload", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "Output JSON")
	apiURL := fs.String("api-url", "", "Override API base URL")
	apiKey := fs.String("api-key", "", "Override API key")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return err
	}
	if len(pos) == 0 {
		return errors.New("usage: cutspec upload [--json] <file> [file2...]")
	}
	client, err := newClientFromFlags(*apiURL, *apiKey)
	if err != nil {
		return err
	}

	results := make([]*UploadResult, 0, len(pos))
	for _, path := range pos {
		res, err := client.UploadFile(ctx, path)
		if err != nil {
			return err
		}
		results = append(results, res)
	}

	if *asJSON {
		var out any = results
		if len(results) == 1 {
			out = results[0]
		}
		b, _ := json.MarshalIndent(out, "", "  ")
		fmt.Fprintln(stdout, string(b))
		return nil
	}
	for _, r := range results {
		tag := "uploaded"
		if r.InstantHit {
			tag = "instant-hit"
		}
		fmt.Fprintf(stdout, "%s  (%s, %d bytes, %s)\n", r.AssetURI, r.Filename, r.SizeBytes, tag)
	}
	return nil
}

// --- assets ---

func cmdAssets(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	if len(args) > 0 && args[0] == "delete" {
		return cmdAssetDelete(ctx, args[1:], stdout, stderr)
	}
	fs := flag.NewFlagSet("assets", flag.ContinueOnError)
	fs.SetOutput(stderr)
	limit := fs.Int("limit", 20, "Max assets to return")
	asJSON := fs.Bool("json", false, "Output JSON")
	apiURL := fs.String("api-url", "", "Override API base URL")
	apiKey := fs.String("api-key", "", "Override API key")
	if err := fs.Parse(args); err != nil {
		return err
	}
	client, err := newClientFromFlags(*apiURL, *apiKey)
	if err != nil {
		return err
	}
	raw, _, err := client.DoJSON(ctx, http.MethodGet, fmt.Sprintf("/v1/assets?limit=%d", *limit), nil, nil, true)
	if err != nil {
		return err
	}
	if *asJSON {
		return writePrettyJSON(stdout, raw)
	}
	var resp struct {
		Assets []struct {
			AssetURI  string `json:"asset_uri"`
			Filename  string `json:"filename"`
			SizeBytes int64  `json:"size_bytes"`
			Status    string `json:"status"`
		} `json:"assets"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return writePrettyJSON(stdout, raw)
	}
	if len(resp.Assets) == 0 {
		fmt.Fprintln(stdout, "No assets found.")
		return nil
	}
	for _, a := range resp.Assets {
		fmt.Fprintf(stdout, "%s  %-10s  %10d B  %s\n", a.AssetURI, a.Status, a.SizeBytes, a.Filename)
	}
	return nil
}

// --- inspect ---

func cmdInspect(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("inspect", flag.ContinueOnError)
	fs.SetOutput(stderr)
	remote := fs.Bool("remote", false, "Force remote /v1/media/inspect (uploads local files)")
	asJSON := fs.Bool("json", false, "Output JSON")
	apiURL := fs.String("api-url", "", "Override API base URL")
	apiKey := fs.String("api-key", "", "Override API key")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return err
	}
	if len(pos) < 1 {
		return errors.New("usage: cutspec inspect [--remote] [--json] <source>")
	}

	// A local file is uploaded only with --remote.
	if !*remote && isLocalFile(pos[0]) {
		info, err := localFFProbe(ctx, strings.TrimSpace(pos[0]))
		if err != nil {
			return err
		}
		b, _ := json.Marshal(info)
		return writePrettyJSON(stdout, b)
	}

	client, err := newClientFromFlags(*apiURL, *apiKey)
	if err != nil {
		return err
	}
	src, uploaded, err := resolveSource(ctx, client, pos[0], stderr, *asJSON)
	if err != nil {
		return err
	}
	raw, _, err := client.DoJSON(ctx, http.MethodPost, "/v1/media/inspect", map[string]any{"source": src}, nil, true)
	if err != nil {
		return err
	}
	if uploaded {
		raw = injectJSONField(raw, "asset_uri", src)
	}
	return writePrettyJSON(stdout, raw)
}

// --- silences ---

func cmdSilences(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("silences", flag.ContinueOnError)
	fs.SetOutput(stderr)
	noiseDB := fs.Float64("noise-db", -35, "Silence threshold in dB")
	minDur := fs.Float64("min-duration", 0.5, "Minimum silence duration in seconds")
	asJSON := fs.Bool("json", false, "Output JSON")
	apiURL := fs.String("api-url", "", "Override API base URL")
	apiKey := fs.String("api-key", "", "Override API key")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return err
	}
	if len(pos) < 1 {
		return errors.New("usage: cutspec silences [--noise-db -35] [--min-duration 0.5] [--json] <source>")
	}
	client, err := newClientFromFlags(*apiURL, *apiKey)
	if err != nil {
		return err
	}
	src, uploaded, err := resolveSource(ctx, client, pos[0], stderr, *asJSON)
	if err != nil {
		return err
	}
	raw, _, err := client.DoJSON(ctx, http.MethodPost, "/v1/media/silences", map[string]any{
		"source":       src,
		"noise_db":     *noiseDB,
		"min_duration": *minDur,
	}, nil, true)
	if err != nil {
		return err
	}
	if uploaded {
		raw = injectJSONField(raw, "asset_uri", src)
	}
	return writePrettyJSON(stdout, raw)
}

// --- contact-sheet ---

func cmdContactSheet(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("contact-sheet", flag.ContinueOnError)
	fs.SetOutput(stderr)
	interval := fs.Float64("interval", 2.0, "Interval between frames in seconds")
	cols := fs.Int("columns", 4, "Grid columns")
	rows := fs.Int("rows", 3, "Grid rows")
	outPath := fs.String("o", "", "Download contact sheet JPEG to local file")
	asJSON := fs.Bool("json", false, "Output JSON")
	apiURL := fs.String("api-url", "", "Override API base URL")
	apiKey := fs.String("api-key", "", "Override API key")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return err
	}
	if len(pos) < 1 {
		return errors.New("usage: cutspec contact-sheet [--interval 2] [--columns 4] [--rows 3] [-o sheet.jpg] [--json] <source>")
	}
	client, err := newClientFromFlags(*apiURL, *apiKey)
	if err != nil {
		return err
	}
	src, uploaded, err := resolveSource(ctx, client, pos[0], stderr, *asJSON)
	if err != nil {
		return err
	}
	raw, _, err := client.DoJSON(ctx, http.MethodPost, "/v1/media/contact-sheet", map[string]any{
		"source":       src,
		"interval_sec": *interval,
		"columns":      *cols,
		"rows":         *rows,
	}, nil, true)
	if err != nil {
		return err
	}
	if uploaded {
		raw = injectJSONField(raw, "asset_uri", src)
	}
	if *outPath != "" {
		var resp struct {
			ImageURL string `json:"image_url"`
		}
		if json.Unmarshal(raw, &resp) == nil && resp.ImageURL != "" {
			n, derr := client.DownloadFile(ctx, resp.ImageURL, *outPath)
			if derr != nil {
				return derr
			}
			// Omit huge base64 blob from stdout once saved to disk so agents do not blow up context.
			raw = removeJSONField(raw, "image_base64")
			raw = injectJSONField(raw, "output_path", *outPath)
			if !*asJSON {
				fmt.Fprintf(stderr, "saved contact sheet (%d bytes) -> %s\n", n, *outPath)
			}
		}
	}
	return writePrettyJSON(stdout, raw)
}

// --- transcript ---

func cmdTranscript(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("transcript", flag.ContinueOnError)
	fs.SetOutput(stderr)
	lang := fs.String("language", "", "Optional ISO language code (e.g. en, zh)")
	asJSON := fs.Bool("json", false, "Output JSON")
	apiURL := fs.String("api-url", "", "Override API base URL")
	apiKey := fs.String("api-key", "", "Override API key")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return err
	}
	if len(pos) < 1 {
		return errors.New("usage: cutspec transcript [--language en] [--json] <source>")
	}
	client, err := newClientFromFlags(*apiURL, *apiKey)
	if err != nil {
		return err
	}
	src, uploaded, err := resolveSource(ctx, client, pos[0], stderr, *asJSON)
	if err != nil {
		return err
	}
	payload := map[string]any{"source": src}
	if strings.TrimSpace(*lang) != "" {
		payload["language"] = strings.TrimSpace(*lang)
	}
	raw, _, err := client.DoJSON(ctx, http.MethodPost, "/v1/media/transcript", payload, nil, true)
	if err != nil {
		return err
	}
	if uploaded {
		raw = injectJSONField(raw, "asset_uri", src)
	}
	return writePrettyJSON(stdout, raw)
}

// --- dub-plan ---

func cmdDubPlan(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dub-plan", flag.ContinueOnError)
	fs.SetOutput(stderr)
	lang := fs.String("language", "", "Optional source spoken-language hint (e.g. zh, en)")
	sourceLang := fs.String("source-lang", "", "Alias for --language (source spoken-language hint, e.g. zh, en)")
	target := fs.String("target-lang", "", "Target language code (default en)")
	rate := fs.Float64("voice-rate", 0, "Target voice speed in syllables/second for budgets (2-8, default auto by target-lang)")
	translate := fs.Bool("translate", false, "Also translate every segment on the platform (managed mode), fitted to its budget")
	glossaryFile := fs.String("glossary", "", "With --translate: JSON file mapping source terms to fixed translations")
	_ = fs.Bool("json", true, "Output JSON (dub-plan always prints JSON; accepted for CLI consistency)")
	apiURL := fs.String("api-url", "", "Override API base URL")
	apiKey := fs.String("api-key", "", "Override API key")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return err
	}
	if len(pos) < 1 {
		return errors.New("usage: cutspec dub-plan [--source-lang en] [--target-lang zh] [--voice-rate 5.4] [--translate [--glossary terms.json]] [--json] <source>")
	}
	if *rate != 0 && (*rate < 2 || *rate > 8) {
		return errors.New("--voice-rate must be between 2 and 8 syllables per second")
	}
	client, err := newClientFromFlags(*apiURL, *apiKey)
	if err != nil {
		return err
	}
	// Output is always JSON (the plan is meant to be edited); upload progress goes to stderr.
	// Transcription plus managed translation of a long video can take
	// minutes (the API allows up to 11).
	client.HTTPClient.Timeout = 11 * time.Minute
	src, uploaded, err := resolveSource(ctx, client, pos[0], stderr, false)
	if err != nil {
		return err
	}
	payload := map[string]any{"source": src}
	srcLangVal := strings.TrimSpace(*sourceLang)
	if srcLangVal == "" {
		srcLangVal = strings.TrimSpace(*lang)
	}
	if srcLangVal != "" {
		payload["language"] = srcLangVal
	}
	if v := strings.TrimSpace(*target); v != "" {
		payload["target_lang"] = v
	}
	if *rate != 0 {
		payload["voice_rate"] = *rate
	}
	if *translate {
		payload["translate"] = true
	}
	if *glossaryFile != "" {
		if !*translate {
			return errors.New("--glossary needs --translate")
		}
		b, err := os.ReadFile(*glossaryFile)
		if err != nil {
			return fmt.Errorf("read --glossary: %w", err)
		}
		var g map[string]string
		if err := json.Unmarshal(b, &g); err != nil {
			return fmt.Errorf("--glossary must be a JSON object of source term -> translation: %w", err)
		}
		payload["glossary"] = g
	}
	raw, _, err := client.DoJSON(ctx, http.MethodPost, "/v1/media/dub-plan", payload, nil, true)
	if err != nil {
		return err
	}
	if uploaded {
		raw = injectJSONField(raw, "asset_uri", src)
	}
	return writePrettyJSON(stdout, raw)
}

// --- tts ---

func cmdTTS(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("tts", flag.ContinueOnError)
	fs.SetOutput(stderr)
	provider := fs.String("provider", "auto", "TTS provider: auto, fish_audio, openai_compat, or dashscope")
	voice := fs.String("voice", "", "Voice preset name or Fish Audio reference_id")
	model := fs.String("model", "", "Optional TTS model override")
	speed := fs.Float64("speed", 1.0, "Speaking speed (0.5-2.0)")
	format := fs.String("format", "mp3", "Audio format: mp3 or wav")
	instructions := fs.String("instructions", "", "Optional delivery style instructions (openai_compat)")
	refAudio := fs.String("ref-audio", "", "Optional local file, asset://, or https:// reference audio for voice cloning (fish_audio, dashscope)")
	refText := fs.String("ref-text", "", "Optional transcript of --ref-audio")
	textFile := fs.String("file", "", "Read text script from file (or - for stdin)")
	outPath := fs.String("o", "", "Download synthesized audio to local file")
	asJSON := fs.Bool("json", false, "Output JSON")
	apiURL := fs.String("api-url", "", "Override API base URL")
	apiKey := fs.String("api-key", "", "Override API key")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return err
	}

	var text string
	if strings.TrimSpace(*textFile) != "" {
		b, rerr := readInputJSON(*textFile, stdin)
		if rerr != nil {
			return rerr
		}
		text = strings.TrimSpace(string(b))
	} else if len(pos) > 0 {
		if pos[0] == "-" {
			b, rerr := io.ReadAll(io.LimitReader(stdin, 1<<20))
			if rerr != nil {
				return rerr
			}
			text = strings.TrimSpace(string(b))
		} else {
			text = strings.TrimSpace(strings.Join(pos, " "))
		}
	}
	if text == "" {
		return errors.New("usage: cutspec tts [--provider auto|fish_audio|openai_compat|dashscope] [--voice ...] [--model ...] [--speed 1.0] [--format mp3|wav] [--ref-audio clip.wav] [-o out.mp3] [--json] <text | - | --file script.txt>")
	}

	client, err := newClientFromFlags(*apiURL, *apiKey)
	if err != nil {
		return err
	}
	payload := map[string]any{
		"text":     text,
		"provider": strings.TrimSpace(*provider),
		"speed":    *speed,
		"format":   strings.TrimSpace(*format),
	}
	if strings.TrimSpace(*voice) != "" {
		payload["voice"] = strings.TrimSpace(*voice)
	}
	if strings.TrimSpace(*model) != "" {
		payload["model"] = strings.TrimSpace(*model)
	}
	if strings.TrimSpace(*instructions) != "" {
		payload["instructions"] = strings.TrimSpace(*instructions)
	}
	if strings.TrimSpace(*refAudio) != "" {
		refURI, _, rerr := resolveSource(ctx, client, *refAudio, stderr, *asJSON)
		if rerr != nil {
			return rerr
		}
		payload["reference_audio"] = refURI
	}
	if strings.TrimSpace(*refText) != "" {
		payload["reference_text"] = strings.TrimSpace(*refText)
	}

	raw, _, err := client.DoJSON(ctx, http.MethodPost, "/v1/media/tts", payload, nil, true)
	if err != nil {
		return err
	}
	var resp struct {
		AssetURI    string  `json:"asset_uri"`
		DownloadURL string  `json:"download_url"`
		Provider    string  `json:"provider"`
		Model       string  `json:"model"`
		Voice       string  `json:"voice"`
		DurationSec float64 `json:"duration_sec"`
		SizeBytes   int64   `json:"size_bytes"`
		CreditsUsed int     `json:"credits_used"`
	}
	_ = json.Unmarshal(raw, &resp)

	if *outPath != "" && resp.DownloadURL != "" {
		n, derr := client.DownloadFile(ctx, resp.DownloadURL, *outPath)
		if derr != nil {
			return derr
		}
		if !*asJSON {
			fmt.Fprintf(stderr, "saved tts audio (%d bytes) -> %s\n", n, *outPath)
		}
	}
	if *asJSON {
		return writePrettyJSON(stdout, raw)
	}
	fmt.Fprintf(stdout, "%s  provider=%s  model=%s  duration=%.2fs  size=%d B  credits=%d\n",
		resp.AssetURI, resp.Provider, resp.Model, resp.DurationSec, resp.SizeBytes, resp.CreditsUsed)
	return nil
}

// --- schema ---

func cmdSchema(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("schema", flag.ContinueOnError)
	fs.SetOutput(stderr)
	remote := fs.Bool("remote", false, "Fetch schema from remote /v1/schema instead of embedded copy")
	section := fs.String("section", "", "Extract a single top-level property or $def (e.g. timeline, audio_overlay, output)")
	enumsOnly := fs.Bool("enums", false, "Print a compact JSON map of all enum-constrained fields")
	apiURL := fs.String("api-url", "", "Override API base URL")
	if err := fs.Parse(args); err != nil {
		return err
	}
	raw := schema.RawTimelineSchema()
	if *remote {
		client, err := newClientFromFlags(*apiURL, "")
		if err != nil {
			return err
		}
		var err2 error
		raw, _, err2 = client.DoJSON(ctx, http.MethodGet, "/v1/schema", nil, nil, false)
		if err2 != nil {
			return err2
		}
	}
	if *enumsOnly {
		enums, err := schema.ExtractSchemaEnums(raw)
		if err != nil {
			return err
		}
		b, _ := json.MarshalIndent(enums, "", "  ")
		fmt.Fprintln(stdout, string(b))
		return nil
	}
	if strings.TrimSpace(*section) != "" {
		sec, err := schema.ExtractSchemaSection(raw, *section, "available top-level sections")
		if err != nil {
			return err
		}
		fmt.Fprintln(stdout, string(sec))
		return nil
	}
	return writePrettyJSON(stdout, raw)
}

// --- validate ---

func cmdValidate(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("validate", flag.ContinueOnError)
	fs.SetOutput(stderr)
	remote := fs.Bool("remote", false, "Validate against remote /v1/renders/validate (includes credit estimate)")
	asJSON := fs.Bool("json", false, "Output JSON")
	apiURL := fs.String("api-url", "", "Override API base URL")
	apiKey := fs.String("api-key", "", "Override API key")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return err
	}
	if len(pos) < 1 {
		return errors.New("usage: cutspec validate [--remote] [--json] <timeline.json | ->")
	}
	payload, err := readInputJSON(pos[0], stdin)
	if err != nil {
		return err
	}

	// Always run fast offline validation first so schema errors fail immediately without a wasted network round-trip.
	spec, parseErr := schema.ParseTimeline(payload)
	if parseErr != nil {
		res := map[string]any{
			"valid": false,
			"errors": []map[string]string{{
				"field":   "root",
				"code":    "INVALID_JSON",
				"message": enrichParseError(parseErr, schema.RawTimelineSchema()),
			}},
		}
		b, _ := json.MarshalIndent(res, "", "  ")
		fmt.Fprintln(stdout, string(b))
		return errors.New("timeline validation failed")
	}
	errs := schema.ValidateTimeline(ctx, spec, schema.DefaultLimits(), nil)
	// Same non-blocking checks as POST /v1/renders/validate, minus the ones
	// that need the uploaded assets (--remote runs those).
	warnings := schema.LintTimeline(spec)
	// [] rather than null in --json, like the API.
	if errs == nil {
		errs = []schema.ValidationError{}
	}
	if warnings == nil {
		warnings = []schema.ValidationError{}
	}
	if len(errs) > 0 {
		res := map[string]any{
			"valid":         false,
			"has_gpu_stage": schema.HasGPUStage(spec),
			"duration_sec":  schema.TotalDurationSeconds(spec),
			"errors":        errs,
			"warnings":      warnings,
		}
		b, _ := json.MarshalIndent(res, "", "  ")
		fmt.Fprintln(stdout, string(b))
		return fmt.Errorf("timeline validation failed with %d error(s)", len(errs))
	}

	if *remote {
		client, err := newClientFromFlags(*apiURL, *apiKey)
		if err != nil {
			return err
		}
		raw, status, reqErr := client.DoJSON(ctx, http.MethodPost, "/v1/renders/validate", payload, nil, true)
		if status == http.StatusBadRequest && len(raw) > 0 {
			_ = writePrettyJSON(stdout, raw)
			return errors.New("timeline validation failed")
		}
		if reqErr != nil {
			return reqErr
		}
		return writePrettyJSON(stdout, raw)
	}

	res := map[string]any{
		"valid":         true,
		"has_gpu_stage": schema.HasGPUStage(spec),
		"duration_sec":  schema.TotalDurationSeconds(spec),
		"errors":        errs,
		"warnings":      warnings,
	}
	if *asJSON {
		b, _ := json.MarshalIndent(res, "", "  ")
		fmt.Fprintln(stdout, string(b))
	} else {
		fmt.Fprintf(stdout, "VALID (duration=%.2fs, gpu=%v)\n", schema.TotalDurationSeconds(spec), schema.HasGPUStage(spec))
		writeValidationWarnings(stdout, warnings)
	}
	return nil
}

// writeValidationWarnings prints lint warnings one per line, each followed by
// its suggested_patch (RFC 6902) when the fix is certain.
func writeValidationWarnings(w io.Writer, warnings []schema.ValidationError) {
	for _, v := range warnings {
		where := v.Path
		if where == "" {
			where = v.Field
		}
		fmt.Fprintf(w, "warning %s at %s: %s\n", v.Code, where, v.Message)
		if len(v.SuggestedPatch) > 0 {
			if b, err := json.Marshal(v.SuggestedPatch); err == nil {
				fmt.Fprintf(w, "  suggested_patch: %s\n", b)
			}
		}
	}
}

// --- render ---

func cmdRender(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("render", flag.ContinueOnError)
	fs.SetOutput(stderr)
	wait := fs.Bool("wait", false, "Poll until render completes or fails")
	outPath := fs.String("o", "", "Download finished video to local file (implies --wait)")
	thumbPath := fs.String("thumb", "", "Download auto-generated thumbnail JPEG to local file (implies --wait)")
	idemKey := fs.String("idempotency-key", "", "Custom Idempotency-Key (auto-generated UUID if omitted)")
	pollInterval := fs.Duration("poll-interval", 2*time.Second, "Polling interval when --wait is enabled")
	skipValidate := fs.Bool("skip-local-validate", false, "Skip offline schema pre-check")
	refresh := fs.Bool("refresh", false, "Recompute every stage instead of reusing cached results (sets output.cache to \"refresh\")")
	asJSON := fs.Bool("json", false, "Output JSON")
	apiURL := fs.String("api-url", "", "Override API base URL")
	apiKey := fs.String("api-key", "", "Override API key")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return err
	}
	if len(pos) < 1 {
		return errors.New("usage: cutspec render [--wait] [-o out.mp4] [--thumb cover.jpg] [--refresh] [--json] <timeline.json | ->")
	}
	payload, err := readInputJSON(pos[0], stdin)
	if err != nil {
		return err
	}
	if *refresh {
		if payload, err = withCacheRefresh(payload); err != nil {
			return err
		}
	}

	if !*skipValidate {
		spec, perr := schema.ParseTimeline(payload)
		if perr != nil {
			return fmt.Errorf("local validation failed: %w", perr)
		}
		if verrs := schema.ValidateTimeline(ctx, spec, schema.DefaultLimits(), nil); len(verrs) > 0 {
			return fmt.Errorf("local validation failed: %s (%s)", verrs[0].Message, verrs[0].Field)
		}
	}

	client, err := newClientFromFlags(*apiURL, *apiKey)
	if err != nil {
		return err
	}

	key := strings.TrimSpace(*idemKey)
	if key == "" {
		key = "cli-" + uuid.NewString()
	}
	raw, _, err := client.DoJSON(ctx, http.MethodPost, "/v1/renders", payload, map[string]string{
		"Idempotency-Key": key,
	}, true)
	if err != nil {
		return err
	}

	var submitResp struct {
		JobID           string `json:"job_id"`
		Status          string `json:"status"`
		ReservedCredits int    `json:"reserved_credits"`
	}
	_ = json.Unmarshal(raw, &submitResp)

	shouldWait := *wait || *outPath != "" || *thumbPath != ""
	if !shouldWait {
		if *asJSON {
			return writePrettyJSON(stdout, raw)
		}
		fmt.Fprintf(stdout, "job_id: %s  status: %s  reserved_credits: %d\n", submitResp.JobID, submitResp.Status, submitResp.ReservedCredits)
		return nil
	}

	return pollAndDownload(ctx, client, submitResp.JobID, *pollInterval, *outPath, *thumbPath, *asJSON, stdout, stderr)
}

// --- localize ---

func cmdLocalize(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("localize", flag.ContinueOnError)
	fs.SetOutput(stderr)
	targetLang := fs.String("target-lang", "", "Target language code (e.g. en, es, ja, fr, zh)")
	targetLangs := fs.String("target-langs", "", "Comma-separated target language codes for shared-cache batch localization (up to 8, e.g. en,es,fr,ja)")
	sourceLang := fs.String("source-lang", "", "Optional source spoken-language hint (e.g. zh)")
	eraseSubs := fs.Bool("erase-subtitles", false, "Remove burned-in source subtitles before dubbing (GPU)")
	subBand := fs.String("subtitle-band", "lower", "Subtitle detection region when --erase-subtitles is set (lower|upper|full)")
	lipSync := fs.String("lip-sync", "off", "Lip-sync mode: off, fast, or quality")
	noCaptions := fs.Bool("no-captions", false, "Disable target-language captions")
	captionPreset := fs.String("caption-preset", "clean", "Caption style preset (default clean)")
	captionFont := fs.String("caption-font", "", "Optional bundled font id")
	noKeepBg := fs.Bool("no-keep-background", false, "Do not separate/preserve original background music")
	glossaryID := fs.String("glossary-id", "", "Optional saved workspace brand glossary ID")
	glossaryFile := fs.String("glossary", "", "Optional JSON file mapping source terms to fixed translations")
	quality := fs.String("quality", "final", "Render quality: final or draft")
	dryRun := fs.Bool("dry-run", false, "Plan and estimate credits without submitting a render")
	wait := fs.Bool("wait", false, "Poll until render completes or fails")
	outPath := fs.String("o", "", "Download finished video to local file (implies --wait; single-language mode)")
	thumbPath := fs.String("thumb", "", "Download thumbnail JPEG to local file (implies --wait; single-language mode)")
	srtOut := fs.String("srt-out", "", "Write target-language .srt subtitle file (implies --wait; single-language mode)")
	biSrtOut := fs.String("bilingual-srt-out", "", "Write bilingual (target over source) .srt file (implies --wait; single-language mode)")
	idemKey := fs.String("idempotency-key", "", "Custom Idempotency-Key (auto-generated UUID if omitted)")
	pollInterval := fs.Duration("poll-interval", 2*time.Second, "Polling interval when --wait is enabled")
	asJSON := fs.Bool("json", false, "Output JSON")
	apiURL := fs.String("api-url", "", "Override API base URL")
	apiKey := fs.String("api-key", "", "Override API key")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return err
	}
	var batchLangs []string
	if raw := strings.TrimSpace(*targetLangs); raw != "" {
		for _, part := range strings.Split(raw, ",") {
			if s := strings.TrimSpace(part); s != "" {
				batchLangs = append(batchLangs, s)
			}
		}
	}
	if len(pos) < 1 || (strings.TrimSpace(*targetLang) == "" && len(batchLangs) == 0) {
		return errors.New("usage: cutspec localize (--target-lang <lang> | --target-langs en,es,ja) [--source-lang zh] [--glossary-id <id>] [--erase-subtitles] [--lip-sync off|fast|quality] [--quality draft|final] [--dry-run] [--wait] [-o out.mp4] [--srt-out out.srt] <source>")
	}
	var glossary map[string]string
	if strings.TrimSpace(*glossaryFile) != "" {
		b, err := os.ReadFile(strings.TrimSpace(*glossaryFile))
		if err != nil {
			return fmt.Errorf("read glossary file: %w", err)
		}
		if err := json.Unmarshal(b, &glossary); err != nil {
			return fmt.Errorf("parse glossary JSON: %w", err)
		}
	}

	client, err := newClientFromFlags(*apiURL, *apiKey)
	if err != nil {
		return err
	}
	// Planning + translation of a long video can take several minutes.
	client.HTTPClient.Timeout = 11 * time.Minute

	sourceURI, uploaded, err := resolveSource(ctx, client, pos[0], stderr, *asJSON)
	if err != nil {
		return err
	}

	captionsOn := !*noCaptions
	keepBg := !*noKeepBg
	body := map[string]any{
		"source":          sourceURI,
		"erase_subtitles": *eraseSubs,
		"lip_sync":        strings.TrimSpace(*lipSync),
		"captions":        captionsOn,
		"keep_background": keepBg,
		"quality":         strings.TrimSpace(*quality),
		"dry_run":         *dryRun,
	}
	if v := strings.TrimSpace(*sourceLang); v != "" {
		body["source_lang"] = v
	}
	if *eraseSubs && strings.TrimSpace(*subBand) != "" {
		body["subtitle_band"] = strings.TrimSpace(*subBand)
	}
	if captionsOn {
		if v := strings.TrimSpace(*captionPreset); v != "" {
			body["caption_preset"] = v
		}
		if v := strings.TrimSpace(*captionFont); v != "" {
			body["caption_font"] = v
		}
	}
	if v := strings.TrimSpace(*glossaryID); v != "" {
		body["glossary_id"] = v
	}
	if len(glossary) > 0 {
		body["glossary"] = glossary
	}

	var headers map[string]string
	if !*dryRun {
		key := strings.TrimSpace(*idemKey)
		if key == "" {
			key = "cli-" + uuid.NewString()
		}
		headers = map[string]string{"Idempotency-Key": key}
	}

	// Multi-language batch mode
	if len(batchLangs) > 0 {
		body["target_langs"] = batchLangs
		raw, _, err := client.DoJSON(ctx, http.MethodPost, "/v1/workflows/localize/batch", body, headers, true)
		if err != nil {
			return err
		}
		if uploaded {
			raw = injectJSONField(raw, "asset_uri", sourceURI)
		}
		if *dryRun || *asJSON {
			return writePrettyJSON(stdout, raw)
		}
		var batchResp struct {
			BatchID                string `json:"batch_id"`
			ProjectID              string `json:"project_id"`
			StudioURL              string `json:"studio_url"`
			ReservedCreditsTotal   int    `json:"reserved_credits_total"`
			EstimatedNetCredits    int    `json:"estimated_net_credits"`
			EstimatedSharedSavings int    `json:"estimated_shared_savings"`
			Jobs                   []struct {
				TargetLang      string `json:"target_lang"`
				JobID           string `json:"job_id"`
				Status          string `json:"status"`
				ReservedCredits int    `json:"reserved_credits"`
			} `json:"jobs"`
		}
		_ = json.Unmarshal(raw, &batchResp)
		fmt.Fprintf(stdout, "batch_id: %s  est_net: %d Cr  shared_savings: %d Cr (reserved: %d Cr)\n",
			batchResp.BatchID, batchResp.EstimatedNetCredits, batchResp.EstimatedSharedSavings, batchResp.ReservedCreditsTotal)
		for _, j := range batchResp.Jobs {
			fmt.Fprintf(stdout, "  [%s] job_id=%s status=%s reserved=%d\n", j.TargetLang, j.JobID, j.Status, j.ReservedCredits)
		}
		if batchResp.StudioURL != "" {
			fmt.Fprintf(stdout, "studio: %s\n", batchResp.StudioURL)
		}
		return nil
	}

	body["target_lang"] = strings.TrimSpace(*targetLang)
	raw, _, err := client.DoJSON(ctx, http.MethodPost, "/v1/workflows/localize", body, headers, true)
	if err != nil {
		return err
	}
	if uploaded {
		raw = injectJSONField(raw, "asset_uri", sourceURI)
	}
	if *dryRun {
		return writePrettyJSON(stdout, raw)
	}

	var submitResp struct {
		JobID           string `json:"job_id"`
		Status          string `json:"status"`
		ReservedCredits int    `json:"reserved_credits"`
		ProjectID       string `json:"project_id"`
		StudioURL       string `json:"studio_url"`
	}
	_ = json.Unmarshal(raw, &submitResp)

	shouldWait := *wait || *outPath != "" || *thumbPath != "" || *srtOut != "" || *biSrtOut != ""
	if !shouldWait {
		if *asJSON {
			return writePrettyJSON(stdout, raw)
		}
		fmt.Fprintf(stdout, "job_id: %s  status: %s  reserved_credits: %d\n", submitResp.JobID, submitResp.Status, submitResp.ReservedCredits)
		if submitResp.StudioURL != "" {
			fmt.Fprintf(stdout, "studio: %s\n", submitResp.StudioURL)
		}
		return nil
	}

	extra := map[string]any{}
	if submitResp.ProjectID != "" {
		extra["project_id"] = submitResp.ProjectID
	}
	if submitResp.StudioURL != "" {
		extra["studio_url"] = submitResp.StudioURL
	}
	if err := pollAndDownloadWithMeta(ctx, client, submitResp.JobID, *pollInterval, *outPath, *thumbPath, *asJSON, extra, stdout, stderr); err != nil {
		return err
	}
	if !*asJSON && submitResp.StudioURL != "" {
		fmt.Fprintf(stdout, "studio: %s\n", submitResp.StudioURL)
	}
	if *srtOut != "" || *biSrtOut != "" {
		if err := exportJobSubtitles(ctx, client, submitResp.JobID, *srtOut, *biSrtOut); err != nil {
			return err
		}
	}
	return nil
}

func exportJobSubtitles(ctx context.Context, client *Client, jobID, srtOut, biSrtOut string) error {
	raw, _, err := client.DoJSON(ctx, http.MethodGet, "/v1/renders/"+url.PathEscape(jobID), nil, nil, true)
	if err != nil {
		return fmt.Errorf("fetch completed job for subtitles: %w", err)
	}
	var job struct {
		Payload struct {
			Dub struct {
				Segments []struct {
					ID         string  `json:"id"`
					Start      float64 `json:"start"`
					End        float64 `json:"end"`
					SourceText string  `json:"source_text"`
					Text       string  `json:"text"`
				} `json:"segments"`
			} `json:"dub"`
		} `json:"payload"`
		Stages []struct {
			StageName string `json:"stage_name"`
			Metrics   struct {
				Dub struct {
					Segments []struct {
						ID  string `json:"id"`
						Fit struct {
							Start float64 `json:"start"`
							End   float64 `json:"end"`
						} `json:"fit"`
					} `json:"segments"`
				} `json:"dub"`
			} `json:"metrics"`
		} `json:"stages"`
	}
	if err := json.Unmarshal(raw, &job); err != nil {
		return fmt.Errorf("parse job for subtitles: %w", err)
	}
	fitTimes := make(map[string][2]float64)
	for _, st := range job.Stages {
		if st.StageName == "DUBBING" {
			for _, seg := range st.Metrics.Dub.Segments {
				if seg.Fit.End > seg.Fit.Start {
					fitTimes[seg.ID] = [2]float64{seg.Fit.Start, seg.Fit.End}
				}
			}
		}
	}
	formatTS := func(sec float64) string {
		if sec < 0 {
			sec = 0
		}
		ms := int64(sec*1000 + 0.5)
		h := ms / 3600000
		ms %= 3600000
		m := ms / 60000
		ms %= 60000
		s := ms / 1000
		ms %= 1000
		return fmt.Sprintf("%02d:%02d:%02d,%03d", h, m, s, ms)
	}
	build := func(bilingual bool) string {
		var b strings.Builder
		idx := 1
		for _, seg := range job.Payload.Dub.Segments {
			txt := strings.TrimSpace(seg.Text)
			src := strings.TrimSpace(seg.SourceText)
			if txt == "" {
				continue
			}
			st, en := seg.Start, seg.End
			if ft, ok := fitTimes[seg.ID]; ok {
				st, en = ft[0], ft[1]
			}
			if en <= st {
				en = st + 0.5
			}
			if idx > 1 {
				b.WriteString("\n")
			}
			body := txt
			if bilingual && src != "" && src != txt {
				body = txt + "\n" + src
			}
			fmt.Fprintf(&b, "%d\n%s --> %s\n%s\n", idx, formatTS(st), formatTS(en), body)
			idx++
		}
		return b.String()
	}
	if srtOut != "" {
		if err := os.WriteFile(srtOut, []byte(build(false)), 0o644); err != nil {
			return fmt.Errorf("write %s: %w", srtOut, err)
		}
	}
	if biSrtOut != "" {
		if err := os.WriteFile(biSrtOut, []byte(build(true)), 0o644); err != nil {
			return fmt.Errorf("write %s: %w", biSrtOut, err)
		}
	}
	return nil
}

// --- status ---

// qualityReport is the part of a job's quality_report (the machine-readable
// check of the finished output) that the text output shows.
type qualityReport struct {
	IntegratedLUFS *float64 `json:"integrated_lufs"`
	TruePeakDBTP   *float64 `json:"true_peak_dbtp"`
	Warnings       []struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"warnings"`
}

// writeQualityReport prints the loudness line and one line per warning; the
// full report (black/frozen/silent segments) is in --json.
func writeQualityReport(w io.Writer, q *qualityReport) {
	if q == nil {
		return
	}
	var parts []string
	if q.IntegratedLUFS != nil {
		parts = append(parts, fmt.Sprintf("loudness=%.1f LUFS", *q.IntegratedLUFS))
	}
	if q.TruePeakDBTP != nil {
		parts = append(parts, fmt.Sprintf("true_peak=%.1f dBTP", *q.TruePeakDBTP))
	}
	if len(q.Warnings) == 0 {
		parts = append(parts, "no warnings")
	}
	// No audio track and some warnings: the warning lines say it all.
	if len(parts) > 0 {
		fmt.Fprintf(w, "quality: %s\n", strings.Join(parts, ", "))
	}
	for _, qw := range q.Warnings {
		fmt.Fprintf(w, "quality warning %s: %s\n", qw.Code, qw.Message)
	}
}

func cmdStatus(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	fs.SetOutput(stderr)
	wait := fs.Bool("wait", false, "Poll until terminal state")
	outPath := fs.String("o", "", "Download finished video to local file")
	thumbPath := fs.String("thumb", "", "Download thumbnail JPEG to local file")
	pollInterval := fs.Duration("poll-interval", 2*time.Second, "Polling interval when --wait is enabled")
	asJSON := fs.Bool("json", false, "Output JSON")
	apiURL := fs.String("api-url", "", "Override API base URL")
	apiKey := fs.String("api-key", "", "Override API key")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return err
	}
	if len(pos) < 1 {
		return errors.New("usage: cutspec status [--wait] [-o out.mp4] [--thumb cover.jpg] [--json] <job_id>")
	}
	client, err := newClientFromFlags(*apiURL, *apiKey)
	if err != nil {
		return err
	}
	jobID := strings.TrimSpace(pos[0])
	if *wait {
		return pollAndDownload(ctx, client, jobID, *pollInterval, *outPath, *thumbPath, *asJSON, stdout, stderr)
	}
	raw, _, err := client.DoJSON(ctx, http.MethodGet, "/v1/renders/"+jobID, nil, nil, true)
	if err != nil {
		return err
	}
	if *outPath != "" || *thumbPath != "" {
		if derr := maybeDownloadOutputs(ctx, client, raw, *outPath, *thumbPath, *asJSON, stderr); derr != nil {
			return derr
		}
	}
	return writePrettyJSON(stdout, raw)
}

func cmdAssetDelete(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("assets delete", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "Output JSON")
	apiURL := fs.String("api-url", "", "Override API base URL")
	apiKey := fs.String("api-key", "", "Override API key")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return err
	}
	if len(pos) < 1 {
		return errors.New("usage: cutspec assets delete [--json] <asset_id|asset://...>")
	}
	client, err := newClientFromFlags(*apiURL, *apiKey)
	if err != nil {
		return err
	}
	assetID := strings.TrimPrefix(strings.TrimSpace(pos[0]), "asset://")
	raw, _, err := client.DoJSON(ctx, http.MethodDelete, "/v1/assets/"+url.PathEscape(assetID), nil, nil, true)
	if err != nil {
		return err
	}
	if *asJSON {
		return writePrettyJSON(stdout, raw)
	}
	fmt.Fprintf(stdout, "Deleted asset %s\n", assetID)
	return nil
}

func cmdCancel(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("cancel", flag.ContinueOnError)
	fs.SetOutput(stderr)
	apiURL := fs.String("api-url", "", "Override API base URL")
	apiKey := fs.String("api-key", "", "Override API key")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return err
	}
	if len(pos) < 1 {
		return errors.New("usage: cutspec cancel <job_id>")
	}
	client, err := newClientFromFlags(*apiURL, *apiKey)
	if err != nil {
		return err
	}
	jobID := strings.TrimSpace(pos[0])
	raw, _, err := client.DoJSON(ctx, http.MethodPost, "/v1/renders/"+url.PathEscape(jobID)+"/cancel", map[string]any{}, nil, true)
	if err != nil {
		return err
	}
	return writePrettyJSON(stdout, raw)
}

func cmdRetry(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("retry", flag.ContinueOnError)
	fs.SetOutput(stderr)
	wait := fs.Bool("wait", false, "Poll until terminal state")
	refresh := fs.Bool("refresh", false, "Recompute every stage instead of reusing cached results")
	outPath := fs.String("o", "", "Download finished video to local file")
	thumbPath := fs.String("thumb", "", "Download thumbnail JPEG to local file")
	pollInterval := fs.Duration("poll-interval", 2*time.Second, "Polling interval when --wait is enabled")
	asJSON := fs.Bool("json", false, "Output JSON")
	apiURL := fs.String("api-url", "", "Override API base URL")
	apiKey := fs.String("api-key", "", "Override API key")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return err
	}
	if len(pos) < 1 {
		return errors.New("usage: cutspec retry [--wait] [-o out.mp4] [--thumb cover.jpg] [--refresh] [--json] <job_id>")
	}
	client, err := newClientFromFlags(*apiURL, *apiKey)
	if err != nil {
		return err
	}
	jobID := strings.TrimSpace(pos[0])
	retryBody := map[string]any{}
	if *refresh {
		retryBody["refresh"] = true
	}
	raw, _, err := client.DoJSON(ctx, http.MethodPost, "/v1/renders/"+url.PathEscape(jobID)+"/retry", retryBody, nil, true)
	if err != nil {
		return err
	}
	if !*wait {
		return writePrettyJSON(stdout, raw)
	}
	var created struct {
		JobID string `json:"job_id"`
	}
	if err := json.Unmarshal(raw, &created); err != nil || created.JobID == "" {
		return writePrettyJSON(stdout, raw)
	}
	return pollAndDownload(ctx, client, created.JobID, *pollInterval, *outPath, *thumbPath, *asJSON, stdout, stderr)
}

func pollAndDownload(ctx context.Context, client *Client, jobID string, interval time.Duration, outPath, thumbPath string, asJSON bool, stdout, stderr io.Writer) error {
	return pollAndDownloadWithMeta(ctx, client, jobID, interval, outPath, thumbPath, asJSON, nil, stdout, stderr)
}

func pollAndDownloadWithMeta(ctx context.Context, client *Client, jobID string, interval time.Duration, outPath, thumbPath string, asJSON bool, extraFields map[string]any, stdout, stderr io.Writer) error {
	if interval < 500*time.Millisecond {
		interval = 500 * time.Millisecond
	}
	lastStatus := ""
	for {
		raw, _, err := client.DoJSON(ctx, http.MethodGet, "/v1/renders/"+jobID, nil, nil, true)
		if err != nil {
			return err
		}
		var st struct {
			Status           string         `json:"status"`
			Progress         int            `json:"progress"`
			ReservedCredits  int            `json:"reserved_credits"`
			ActualCredits    int            `json:"actual_credits"`
			RenderDurationMs int            `json:"render_duration_ms"`
			OutputURL        string         `json:"output_url"`
			ThumbnailURL     string         `json:"thumbnail_url"`
			ContactSheetURL  string         `json:"contact_sheet_url"`
			ErrorCode        string         `json:"error_code"`
			ErrorMessage     string         `json:"error_message"`
			ParentJobID      string         `json:"parent_job_id"`
			CacheSavings     map[string]int `json:"cache_savings"`
			QualityReport    *qualityReport `json:"quality_report"`
			Stages           []struct {
				StageName   string     `json:"stage_name"`
				Status      string     `json:"status"`
				StartedAt   *time.Time `json:"started_at"`
				CompletedAt *time.Time `json:"completed_at"`
			} `json:"stages"`
		}
		_ = json.Unmarshal(raw, &st)
		upper := strings.ToUpper(st.Status)

		if !asJSON && upper != lastStatus {
			fmt.Fprintf(stderr, "[%s] %s (%d%%)\n", jobID, upper, st.Progress)
			lastStatus = upper
		}

		switch upper {
		case "COMPLETED", "SUCCEEDED":
			if outPath != "" || thumbPath != "" {
				if err := maybeDownloadOutputs(ctx, client, raw, outPath, thumbPath, asJSON, stderr); err != nil {
					return err
				}
			}
			var localOut *LocalMediaInfo
			if outPath != "" {
				if info, perr := localFFProbe(ctx, outPath); perr == nil {
					localOut = info
				}
			}
			if asJSON {
				for k, v := range extraFields {
					raw = injectJSONField(raw, k, v)
				}
				if localOut != nil {
					raw = injectJSONField(raw, "local_output", localOut)
				}
				return writePrettyJSON(stdout, raw)
			}
			durStr := ""
			if st.RenderDurationMs > 0 {
				durStr = fmt.Sprintf("  render_time=%.1fs", float64(st.RenderDurationMs)/1000.0)
			}
			resStr := ""
			if st.ReservedCredits > 0 && st.ReservedCredits != st.ActualCredits {
				resStr = fmt.Sprintf(" (reserved=%d)", st.ReservedCredits)
			}
			fmt.Fprintf(stdout, "COMPLETED  job_id=%s  credits=%d%s%s\n", jobID, st.ActualCredits, resStr, durStr)
			if st.ParentJobID != "" {
				fmt.Fprintf(stdout, "parent_job_id: %s\n", st.ParentJobID)
			}
			if saved := formatCacheSavings(st.CacheSavings); saved != "" {
				fmt.Fprintf(stdout, "reused from cache (not charged): %s credits\n", saved)
			}
			if len(st.Stages) > 0 {
				var parts []string
				for _, sg := range st.Stages {
					if sg.StartedAt != nil && sg.CompletedAt != nil {
						parts = append(parts, fmt.Sprintf("%s=%.1fs", sg.StageName, sg.CompletedAt.Sub(*sg.StartedAt).Seconds()))
					} else {
						parts = append(parts, fmt.Sprintf("%s=%s", sg.StageName, sg.Status))
					}
				}
				fmt.Fprintf(stdout, "stages: %s\n", strings.Join(parts, ", "))
			}
			fmt.Fprintf(stdout, "output_url: %s\n", st.OutputURL)
			if st.ThumbnailURL != "" {
				fmt.Fprintf(stdout, "thumbnail_url: %s\n", st.ThumbnailURL)
			}
			if st.ContactSheetURL != "" {
				fmt.Fprintf(stdout, "contact_sheet_url: %s\n", st.ContactSheetURL)
			}
			writeQualityReport(stdout, st.QualityReport)
			if localOut != nil {
				fmt.Fprintf(stdout, "output_file: %s (%.2f MB, %.2fs, %dx%d @ %.2ffps, %s/%s)\n",
					outPath, float64(localOut.SizeBytes)/(1024*1024), localOut.DurationSec,
					localOut.Width, localOut.Height, localOut.FPS, localOut.VideoCodec, localOut.AudioCodec)
			}
			return nil
		case "FAILED", "CANCELED", "CANCELLED":
			if asJSON {
				_ = writePrettyJSON(stdout, raw)
			}
			return fmt.Errorf("render %s: %s %s", upper, st.ErrorCode, st.ErrorMessage)
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(interval):
		}
	}
}

func maybeDownloadOutputs(ctx context.Context, client *Client, raw []byte, outPath, thumbPath string, asJSON bool, stderr io.Writer) error {
	var st struct {
		OutputURL    string `json:"output_url"`
		ThumbnailURL string `json:"thumbnail_url"`
	}
	if err := json.Unmarshal(raw, &st); err != nil {
		return err
	}
	if outPath != "" && st.OutputURL != "" {
		n, err := client.DownloadFile(ctx, st.OutputURL, outPath)
		if err != nil {
			return fmt.Errorf("download output: %w", err)
		}
		if !asJSON {
			fmt.Fprintf(stderr, "saved output (%d bytes) -> %s\n", n, outPath)
		}
	}
	if thumbPath != "" && st.ThumbnailURL != "" {
		n, err := client.DownloadFile(ctx, st.ThumbnailURL, thumbPath)
		if err != nil {
			return fmt.Errorf("download thumbnail: %w", err)
		}
		if !asJSON {
			fmt.Fprintf(stderr, "saved thumbnail (%d bytes) -> %s\n", n, thumbPath)
		}
	}
	return nil
}

// --- jobs ---

func cmdJobs(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("jobs", flag.ContinueOnError)
	fs.SetOutput(stderr)
	limit := fs.Int("limit", 20, "Max jobs to return")
	asJSON := fs.Bool("json", false, "Output JSON")
	apiURL := fs.String("api-url", "", "Override API base URL")
	apiKey := fs.String("api-key", "", "Override API key")
	if err := fs.Parse(args); err != nil {
		return err
	}
	client, err := newClientFromFlags(*apiURL, *apiKey)
	if err != nil {
		return err
	}
	raw, _, err := client.DoJSON(ctx, http.MethodGet, fmt.Sprintf("/v1/renders?limit=%d", *limit), nil, nil, true)
	if err != nil {
		return err
	}
	if *asJSON {
		return writePrettyJSON(stdout, raw)
	}
	var resp struct {
		Jobs []struct {
			JobID         string `json:"job_id"`
			Status        string `json:"status"`
			ActualCredits int    `json:"actual_credits"`
			CreatedAt     string `json:"created_at"`
		} `json:"jobs"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return writePrettyJSON(stdout, raw)
	}
	if len(resp.Jobs) == 0 {
		fmt.Fprintln(stdout, "No render jobs found.")
		return nil
	}
	for _, j := range resp.Jobs {
		fmt.Fprintf(stdout, "%s  %-16s  credits=%-4d  %s\n", j.JobID, j.Status, j.ActualCredits, j.CreatedAt)
	}
	return nil
}
