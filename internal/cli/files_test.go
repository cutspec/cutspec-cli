package cli

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// victimFile returns a file outside the project that must stay as it is.
func victimFile(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "victim")
	if err := os.WriteFile(path, []byte("precious"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func wantContent(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil || string(got) != want {
		t.Fatalf("%s = %q, %v; want %q", path, got, err, want)
	}
}

func symlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
}

// Audit: a repository could make the project install overwrite any file of the
// user through a committed symlink.
func TestProjectSkillInstallStaysInProject(t *testing.T) {
	add := func(args ...string) (int, string) {
		var out, errBuf bytes.Buffer
		code := Run(context.Background(), append([]string{"skill", "add"}, args...), nil, &out, &errBuf)
		return code, errBuf.String()
	}
	t.Setenv("CUTSPEC_CONFIG", filepath.Join(t.TempDir(), "config.json"))

	t.Run("linked file", func(t *testing.T) {
		t.Chdir(t.TempDir())
		victim := victimFile(t)
		skill := filepath.Join(".agents", "skills", "cutspec", "SKILL.md")
		symlink(t, victim, skill)
		if code, msg := add("--target", "project"); code != 0 {
			t.Fatalf("exit %d: %s", code, msg)
		}
		wantContent(t, victim, "precious")
		if fi, err := os.Lstat(skill); err != nil || !fi.Mode().IsRegular() {
			t.Fatalf("SKILL.md = %v, %v; want a regular file", fi, err)
		}
	})
	for _, args := range [][]string{{"--target", "project"}, {"--dir", ".agents/skills/cutspec"}} {
		t.Run("linked directory "+args[0], func(t *testing.T) {
			t.Chdir(t.TempDir())
			outside := t.TempDir()
			symlink(t, outside, filepath.Join(".agents", "skills"))
			if code, _ := add(args...); code == 0 {
				t.Fatal("the install must fail")
			}
			if entries, err := os.ReadDir(outside); err != nil || len(entries) != 0 {
				t.Fatalf("written outside the project: %v, %v", entries, err)
			}
		})
	}
}

// Audit: the download wrote through a symlink planted at <output>.part.
func TestDownloadDoesNotFollowPlantedLink(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("video"))
	}))
	defer srv.Close()
	dir := t.TempDir()
	dest := filepath.Join(dir, "out.mp4")
	victim, other := victimFile(t), victimFile(t)
	symlink(t, victim, dest+".part")
	symlink(t, other, dest)

	n, err := NewClient(srv.URL, "").DownloadFile(context.Background(), srv.URL, dest)
	if err != nil || n != 5 {
		t.Fatalf("n = %d, err = %v", n, err)
	}
	wantContent(t, dest, "video")
	wantContent(t, victim, "precious")
	wantContent(t, other, "precious")
	if entries, _ := os.ReadDir(dir); len(entries) != 2 {
		t.Fatalf("left behind: %v", entries)
	}
}

// Audit: a key saved over an existing config file kept that file's permissions.
func TestSaveConfigTightensPermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no Unix permissions")
	}
	dir := t.TempDir()
	real := filepath.Join(dir, "dotfiles.json")
	if err := os.WriteFile(real, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "config.json")
	symlink(t, real, link)
	t.Setenv("CUTSPEC_CONFIG", link)
	if err := SaveConfig(Config{APIKey: "cs_live_x"}); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(real); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("config file = %v, %v; want 0600", fi, err)
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("the user's own link was replaced: %v, %v", fi, err)
	}
}

func TestSetKeyFromStdin(t *testing.T) {
	t.Setenv("CUTSPEC_CONFIG", filepath.Join(t.TempDir(), "config.json"))
	t.Setenv("CUTSPEC_API_KEY", "")
	run := func(stdin string, args ...string) (int, string) {
		var out, errBuf bytes.Buffer
		code := Run(context.Background(), append([]string{"auth", "set-key"}, args...), strings.NewReader(stdin), &out, &errBuf)
		return code, errBuf.String()
	}
	if code, msg := run("cs_live_fromstdin\n", "-"); code != 0 {
		t.Fatalf("exit %d: %s", code, msg)
	}
	if cfg, err := LoadConfig(); err != nil || cfg.APIKey != "cs_live_fromstdin" {
		t.Fatalf("saved %+v, %v", cfg, err)
	}
	for name, stdin := range map[string]string{"empty": "\n", "two words": "a b"} {
		if code, _ := run(stdin, "-"); code == 0 {
			t.Errorf("%s: a bad key was saved", name)
		}
	}
	if code, msg := run("cs_live_x"); code == 0 || !strings.Contains(msg, "set-key -") {
		t.Errorf("without a terminal: exit %d, %s", code, msg)
	}
}

// fakeFFProbe puts a program on PATH that prints its arguments to a file.
func fakeFFProbe(t *testing.T) (argsFile string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("needs a shell script")
	}
	bin := t.TempDir()
	argsFile = filepath.Join(bin, "args")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > '" + argsFile + "'\necho '{}'\n"
	if err := os.WriteFile(filepath.Join(bin, "ffprobe"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	return argsFile
}

// Audit: ffprobe read a file name such as "tcp:host" as a URL.
func TestInspectPassesNameAsFile(t *testing.T) {
	argsFile := fakeFFProbe(t)
	t.Chdir(t.TempDir())
	if err := os.WriteFile("tcp:host", []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errBuf bytes.Buffer
	if code := Run(context.Background(), []string{"inspect", "tcp:host"}, nil, &out, &errBuf); code != 0 {
		t.Fatalf("exit %d: %s", code, errBuf.String())
	}
	raw, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	args := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if last := args[len(args)-1]; !filepath.IsAbs(last) || filepath.Base(last) != "tcp:host" {
		t.Errorf("input = %q, want an absolute path", last)
	}
	if !strings.Contains(string(raw), "-protocol_whitelist\nfile\n") {
		t.Errorf("no protocol whitelist in %q", args)
	}
}

// Audit: without ffprobe, inspect uploaded the file although it promises not to.
func TestInspectNeverUploadsWithoutRemote(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("request to %s", r.URL.Path)
		http.NotFound(w, r)
	}))
	defer srv.Close()
	t.Setenv("CUTSPEC_API_URL", srv.URL)
	t.Setenv("CUTSPEC_API_KEY", "cs_live_testkey12345678")
	file := victimFile(t)
	t.Setenv("PATH", t.TempDir())
	var out, errBuf bytes.Buffer
	if code := Run(context.Background(), []string{"inspect", "--json", file}, nil, &out, &errBuf); code == 0 || !strings.Contains(errBuf.String()+out.String(), "--remote") {
		t.Fatalf("exit %d, %s%s", code, out.String(), errBuf.String())
	}
}
