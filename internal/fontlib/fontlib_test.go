package fontlib

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestCatalogIsConsistent(t *testing.T) {
	seen := map[string]bool{}
	defaults := 0
	for _, f := range All() {
		if f.ID == "" || f.Family == "" || f.File == "" || f.Name == "" || f.NameZH == "" {
			t.Errorf("incomplete catalog entry: %+v", f)
		}
		if seen[f.ID] {
			t.Errorf("duplicate font id %q", f.ID)
		}
		seen[f.ID] = true
		if f.License != "OFL-1.1" {
			t.Errorf("%s: only OFL fonts may be bundled, got %q", f.ID, f.License)
		}
		hasZH := false
		for _, s := range f.Scripts {
			hasZH = hasZH || s == "zh-Hans"
		}
		if hasZH != f.HasCJK {
			t.Errorf("%s: scripts %v disagree with HasCJK=%v", f.ID, f.Scripts, f.HasCJK)
		}
		if f.Default {
			defaults++
		}
	}
	if defaults != 1 {
		t.Fatalf("want exactly one default font, got %d", defaults)
	}
	if d, ok := Lookup(DefaultID); !ok || !d.Default || !d.HasCJK {
		t.Fatalf("default font %q must exist and cover Chinese", DefaultID)
	}
	if fb, ok := Lookup(FallbackCJKID); !ok || !fb.HasCJK {
		t.Fatalf("CJK fallback %q must cover Chinese", FallbackCJKID)
	}
	if _, ok := Lookup(" Noto_Sans_SC "); !ok {
		t.Fatalf("Lookup should ignore case and surrounding space")
	}
	if _, ok := Lookup("comic_sans"); ok {
		t.Fatalf("unknown id must not resolve")
	}
}

func TestPathSearchesConfiguredDirs(t *testing.T) {
	dir := t.TempDir()
	f, _ := Lookup("anton")
	if err := os.WriteFile(filepath.Join(dir, f.File), []byte("font"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CUTSPEC_FONT_DIRS", dir)
	if got := f.Path(); got != filepath.Join(dir, f.File) {
		t.Fatalf("Path() = %q, want file in CUTSPEC_FONT_DIRS", got)
	}
}

func TestCatalogJSONHidesFilePaths(t *testing.T) {
	var out struct {
		Default string           `json:"default"`
		Fonts   []map[string]any `json:"fonts"`
	}
	if err := json.Unmarshal(CatalogJSON(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Default != DefaultID || len(out.Fonts) != len(All()) {
		t.Fatalf("unexpected catalog: %+v", out)
	}
	for _, f := range out.Fonts {
		for _, k := range []string{"File", "file", "path", "searchPaths"} {
			if _, ok := f[k]; ok {
				t.Fatalf("catalog JSON must not expose %q: %v", k, f)
			}
		}
		if f["id"] == "" || f["license"] != "OFL-1.1" {
			t.Fatalf("bad entry %v", f)
		}
	}
}
