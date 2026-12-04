package snapshot

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// lockedDir creates dir with a file inside and removes all permissions
// (restored at cleanup so TempDir can delete it).
func lockedDir(t *testing.T, dir string) {
	t.Helper()
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "hidden.txt"), []byte("x"), 0o644)
	os.Chmod(dir, 0)
	t.Cleanup(func() { os.Chmod(dir, 0o755) })
}

func TestScanRecordsDenied(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read chmod 000 folders")
	}
	root, _ := filepath.EvalSymlinks(t.TempDir())
	os.MkdirAll(filepath.Join(root, "Open"), 0o755)
	os.WriteFile(filepath.Join(root, "Open", "seen.txt"), []byte("x"), 0o644)
	lockedDir(t, filepath.Join(root, "Desktop"))
	lockedDir(t, filepath.Join(root, "Library", "Mail"))

	s, err := Scan(context.Background(), Options{Roots: []string{root}})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Entries[filepath.Join(root, "Open", "seen.txt")]; !ok {
		t.Error("readable file missing")
	}
	got := map[string]bool{}
	for _, d := range s.Denied {
		got[d.Path] = true
		if d.TCC {
			t.Errorf("%s: chmod 000 is EACCES, not a privacy block", d.Path)
		}
	}
	for _, want := range []string{filepath.Join(root, "Desktop"), filepath.Join(root, "Library", "Mail")} {
		if !got[want] {
			t.Errorf("denied %v, missing %s", s.Denied, want)
		}
	}
	if len(s.Errors) != 0 {
		t.Errorf("permission errors also in Errors: %v", s.Errors)
	}
	// The denied list survives a save/load round trip.
	p := filepath.Join(t.TempDir(), "s.json.gz")
	if err := Save(p, s); err != nil {
		t.Fatal(err)
	}
	l, err := Load(p)
	if err != nil || len(l.Denied) != len(s.Denied) {
		t.Errorf("loaded denied = %v, %v", l.Denied, err)
	}
}
