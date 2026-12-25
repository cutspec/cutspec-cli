package cli

import (
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

//go:embed all:skilldata/cutspec
var embeddedSkillFS embed.FS

type skillTarget struct {
	Name        string
	DetectDir   string // relative to $HOME; empty for project
	InstallPath string // relative to $HOME or cwd (for project)
	IsProject   bool
}

var knownSkillTargets = []skillTarget{
	{Name: "claude", DetectDir: ".claude", InstallPath: filepath.Join(".claude", "skills", "cutspec")},
	{Name: "cursor", DetectDir: ".cursor", InstallPath: filepath.Join(".cursor", "skills", "cutspec")},
	{Name: "codex", DetectDir: ".codex", InstallPath: filepath.Join(".codex", "skills", "cutspec")},
	{Name: "openclaw", DetectDir: ".openclaw", InstallPath: filepath.Join(".openclaw", "skills", "cutspec")},
	{Name: "antigravity", DetectDir: filepath.Join(".gemini", "antigravity"), InstallPath: filepath.Join(".gemini", "antigravity", "skills", "cutspec")},
	{Name: "agents", DetectDir: ".agents", InstallPath: filepath.Join(".agents", "skills", "cutspec")},
	{Name: "project", IsProject: true, InstallPath: filepath.Join(".agents", "skills", "cutspec")},
}

func cmdSkill(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprint(stdout, `Usage:
  cutspec skill add [--target auto|claude|cursor|codex|openclaw|antigravity|agents|project|all] [--dir <path>] [--json]
  cutspec skill install [same flags as add]
  cutspec skill list [--json]

Examples:
  cutspec skill add                    # Auto-detect installed agents and install cutspec skill
  cutspec skill add --target claude    # Install into ~/.claude/skills/cutspec
  cutspec skill add --target project   # Install into ./.agents/skills/cutspec
  cutspec skill add --dir /custom/dir  # Install into a custom directory
`)
		return nil
	}

	switch args[0] {
	case "add", "install":
		return cmdSkillAdd(args[1:], stdout, stderr)
	case "list":
		return cmdSkillList(args[1:], stdout, stderr)
	default:
		return fmt.Errorf("unknown skill subcommand: %s (expected add, install, or list)", args[0])
	}
}

func cmdSkillAdd(args []string, stdout, stderr io.Writer) error {
	fsFlags := flag.NewFlagSet("skill add", flag.ContinueOnError)
	fsFlags.SetOutput(stderr)
	target := fsFlags.String("target", "auto", "Target agent: auto, claude, cursor, codex, openclaw, antigravity, agents, project, all")
	customDir := fsFlags.String("dir", "", "Custom destination directory for the skill files")
	asJSON := fsFlags.Bool("json", false, "Output JSON")
	if _, err := parseInterspersed(fsFlags, args); err != nil {
		return err
	}

	type dest struct {
		Target string `json:"target"`
		Path   string `json:"path"`
		Files  int    `json:"files"`
		// See extractEmbeddedSkill.
		base string
	}

	var dests []dest
	if strings.TrimSpace(*customDir) != "" {
		abs, err := filepath.Abs(strings.TrimSpace(*customDir))
		if err != nil {
			return err
		}
		d := dest{Target: "custom", Path: abs}
		if filepath.IsLocal(strings.TrimSpace(*customDir)) {
			if d.base, err = os.Getwd(); err != nil {
				return err
			}
		}
		dests = append(dests, d)
	} else {
		resolved, err := resolveSkillDestinations(strings.ToLower(strings.TrimSpace(*target)))
		if err != nil {
			return err
		}
		for _, r := range resolved {
			dests = append(dests, dest{Target: r.name, Path: r.path, base: r.base})
		}
	}

	// The Skill is written for api.cutspec.dev: point it at the API this CLI
	// is configured for (CUTSPEC_API_URL / auth set-key --api-url).
	cfg, _ := LoadConfig()
	for i := range dests {
		n, err := extractEmbeddedSkill(dests[i].base, dests[i].Path, cfg.APIURL)
		if err != nil {
			return fmt.Errorf("install to %s: %w", dests[i].Path, err)
		}
		dests[i].Files = n
	}

	if *asJSON {
		b, _ := json.MarshalIndent(map[string]any{
			"skill":        "cutspec",
			"version":      Version,
			"destinations": dests,
		}, "", "  ")
		fmt.Fprintln(stdout, string(b))
		return nil
	}
	for _, d := range dests {
		fmt.Fprintf(stdout, "Installed cutspec skill (%d files) -> %s [%s]\n", d.Files, d.Path, d.Target)
	}
	return nil
}

func cmdSkillList(args []string, stdout, stderr io.Writer) error {
	fsFlags := flag.NewFlagSet("skill list", flag.ContinueOnError)
	fsFlags.SetOutput(stderr)
	asJSON := fsFlags.Bool("json", false, "Output JSON")
	if _, err := parseInterspersed(fsFlags, args); err != nil {
		return err
	}

	var files []string
	_ = fs.WalkDir(embeddedSkillFS, "skilldata/cutspec", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		rel := strings.TrimPrefix(p, "skilldata/cutspec/")
		files = append(files, rel)
		return nil
	})
	sort.Strings(files)

	home, _ := os.UserHomeDir()
	cwd, _ := os.Getwd()
	type statusRow struct {
		Target    string `json:"target"`
		Path      string `json:"path"`
		Installed bool   `json:"installed"`
	}
	var rows []statusRow
	for _, t := range knownSkillTargets {
		full := filepath.Join(home, t.InstallPath)
		if t.IsProject {
			full = filepath.Join(cwd, t.InstallPath)
		}
		_, err := os.Stat(filepath.Join(full, "SKILL.md"))
		rows = append(rows, statusRow{Target: t.Name, Path: full, Installed: err == nil})
	}

	if *asJSON {
		b, _ := json.MarshalIndent(map[string]any{
			"skill":   "cutspec",
			"version": Version,
			"files":   files,
			"targets": rows,
		}, "", "  ")
		fmt.Fprintln(stdout, string(b))
		return nil
	}

	fmt.Fprintf(stdout, "Embedded cutspec skill (%d files):\n", len(files))
	for _, f := range files {
		fmt.Fprintf(stdout, "  - %s\n", f)
	}
	fmt.Fprintln(stdout, "\nTargets:")
	for _, r := range rows {
		state := "not installed"
		if r.Installed {
			state = "installed"
		}
		fmt.Fprintf(stdout, "  %-12s %-14s %s\n", r.Target, state, r.Path)
	}
	return nil
}

type resolvedDest struct {
	name string
	path string
	base string // see extractEmbeddedSkill
}

func resolveSkillDestinations(target string) ([]resolvedDest, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}

	if target == "all" {
		var out []resolvedDest
		for _, t := range knownSkillTargets {
			if t.IsProject {
				continue
			}
			out = append(out, resolvedDest{name: t.Name, path: filepath.Join(home, t.InstallPath)})
		}
		return out, nil
	}

	if target == "auto" || target == "" {
		var out []resolvedDest
		for _, t := range knownSkillTargets {
			if t.IsProject {
				continue
			}
			if info, statErr := os.Stat(filepath.Join(home, t.DetectDir)); statErr == nil && info.IsDir() {
				out = append(out, resolvedDest{name: t.Name, path: filepath.Join(home, t.InstallPath)})
			}
		}
		if len(out) == 0 {
			out = append(out, resolvedDest{name: "agents", path: filepath.Join(home, ".agents", "skills", "cutspec")})
		}
		return out, nil
	}

	for _, t := range knownSkillTargets {
		if t.Name == target {
			if t.IsProject {
				cwd, err := os.Getwd()
				if err != nil {
					return nil, err
				}
				return []resolvedDest{{name: t.Name, path: filepath.Join(cwd, t.InstallPath), base: cwd}}, nil
			}
			return []resolvedDest{{name: t.Name, path: filepath.Join(home, t.InstallPath)}}, nil
		}
	}
	return nil, errors.New("unknown target: " + target + " (valid: auto, claude, cursor, codex, openclaw, antigravity, agents, project, all)")
}

// extractEmbeddedSkill installs the Skill in destDir. With a base, a parent
// directory of destDir, nothing is written outside base: a cloned repository
// can contain symlinks that lead elsewhere.
func extractEmbeddedSkill(base, destDir, apiURL string) (int, error) {
	rewrite := skillAPIRewriter(apiURL)
	if base == "" {
		if err := os.MkdirAll(destDir, 0o755); err != nil {
			return 0, err
		}
		base = destDir
	}
	sub, err := filepath.Rel(base, destDir)
	if err != nil {
		return 0, err
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return 0, err
	}
	defer root.Close()

	count := 0
	err = fs.WalkDir(embeddedSkillFS, "skilldata/cutspec", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel("skilldata/cutspec", filepath.FromSlash(p))
		if err != nil {
			return err
		}
		targetPath := filepath.Join(sub, rel)
		if d.IsDir() {
			if targetPath == "." {
				return nil
			}
			return root.MkdirAll(targetPath, 0o755)
		}
		data, rerr := embeddedSkillFS.ReadFile(p)
		if rerr != nil {
			return rerr
		}
		if rewrite != nil && strings.HasSuffix(p, ".md") {
			data = []byte(rewrite.Replace(string(data)))
		}
		if err := replaceFile(root, targetPath, 0o644, func(w io.Writer) error {
			_, err := w.Write(data)
			return err
		}); err != nil {
			return err
		}
		count++
		return nil
	})
	return count, err
}

// skillAPIRewriter replaces https://api.cutspec.dev (and the bare host) in
// the Skill with apiURL; nil when apiURL is the default.
func skillAPIRewriter(apiURL string) *strings.Replacer {
	apiURL = strings.TrimRight(strings.TrimSpace(apiURL), "/")
	if apiURL == "" || apiURL == DefaultAPIURL {
		return nil
	}
	pairs := []string{DefaultAPIURL, apiURL}
	if u, err := url.Parse(apiURL); err == nil && u.Host != "" {
		// Keep a path prefix (https://cutspec.cn/api): "api.cutspec.dev/mcp"
		// must become "cutspec.cn/api/mcp", like the full URL.
		pairs = append(pairs, strings.TrimPrefix(DefaultAPIURL, "https://"), u.Host+strings.TrimRight(u.Path, "/"))
	}
	return strings.NewReplacer(pairs...)
}
