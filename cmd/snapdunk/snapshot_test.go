package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jessejwatson/snapdunk/internal/config"
	"github.com/jessejwatson/snapdunk/internal/snapshot"
)

func TestSnapshotStrict(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read chmod 000 folders")
	}
	t.Setenv("SUDO_USER", "")
	t.Setenv("HOME", t.TempDir())
	root := t.TempDir()
	desk := filepath.Join(root, "Users", "trialuser", "Desktop")
	os.MkdirAll(desk, 0o755)
	os.WriteFile(filepath.Join(desk, "note.txt"), []byte("x"), 0o644)
	locked := filepath.Join(root, "Users", "trialuser", "Documents")
	os.MkdirAll(locked, 0)
	t.Cleanup(func() { os.Chmod(locked, 0o755) })
	// Excluded relative to --root: never scanned, so never "denied".
	cache := filepath.Join(root, "Users", "trialuser", "Library", "Caches", "x")
	os.MkdirAll(filepath.Dir(cache), 0o755)
	os.Mkdir(cache, 0)
	t.Cleanup(func() { os.Chmod(cache, 0o755) })
	out := filepath.Join(t.TempDir(), "s.json.gz")
	cfg := config.Default()
	// On macOS t.TempDir() is under /private/var/folders, a default
	// exclusion. Exclude the temp dir's parent here too, so Linux reproduces
	// that: the explicit --root must still be scanned.
	cfg.Exclude = append(cfg.Exclude, filepath.Dir(root))

	if err := runSnapshot([]string{"--root", root, "--out", out}, cfg); err != nil {
		t.Fatalf("without --strict: %v", err)
	}
	s, err := snapshot.Load(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Denied) != 1 || !strings.HasSuffix(s.Denied[0].Path, "/Users/trialuser/Documents") {
		t.Errorf("denied = %+v", s.Denied)
	}
	found := false
	for p := range s.Entries {
		if strings.HasSuffix(p, "/Users/trialuser/Desktop/note.txt") {
			found = true
		}
		if strings.Contains(p, "/Library/Caches") {
			t.Errorf("excluded path recorded: %s", p)
		}
	}
	if !found {
		t.Error("Desktop file not recorded")
	}

	err = runSnapshot([]string{"--root", root, "--out", out, "--strict"}, cfg)
	var code exitCode
	if !errors.As(err, &code) || code != 2 {
		t.Errorf("--strict: %v, want exit status 2", err)
	}
}

func TestWarnDenied(t *testing.T) {
	t.Setenv("SUDO_USER", "")
	t.Setenv("HOME", "/Users/me")
	t.Setenv("TERM_PROGRAM", "Apple_Terminal")
	var b bytes.Buffer
	if warnDenied(&b, &snapshot.Snapshot{}) || b.Len() != 0 {
		t.Error("warning printed for a clean snapshot")
	}
	s := &snapshot.Snapshot{Roots: []string{"/Users/me"}, Denied: []snapshot.Denial{
		{Path: "/Users/me/Desktop", TCC: true}, {Path: "/Users/me/Downloads", TCC: true},
	}}
	if !warnDenied(&b, s) {
		t.Fatal("no warning")
	}
	for _, want := range []string{
		"snapdunk: warning: macOS blocked access to 2 folders (~/Desktop, ~/Downloads).",
		"Grant Full Disk Access to Terminal",
		"x-apple.systempreferences:com.apple.preference.security?Privacy_AllFiles",
		"  ~/Desktop (1 unreadable)",
	} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, b.String())
		}
	}
}
