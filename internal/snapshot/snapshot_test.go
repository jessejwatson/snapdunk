package snapshot

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func write(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func scan(t *testing.T, root string, checksum bool) *Snapshot {
	t.Helper()
	var n atomic.Int64
	s, err := Scan(context.Background(), Options{
		Roots:    ResolveRoots([]string{root}),
		Exclude:  NewMatcher([]string{"Caches", ".DS_Store"}),
		Checksum: checksum,
		Progress: &n,
	})
	if err != nil {
		t.Fatal(err)
	}
	if int(n.Load()) != len(s.Entries) {
		t.Fatalf("progress %d != entries %d", n.Load(), len(s.Entries))
	}
	return s
}

func kinds(cs []Change, root string) map[string]Kind {
	out := map[string]Kind{}
	for _, c := range cs {
		rel, _ := filepath.Rel(root, c.Entry.Path)
		out[rel] = c.Kind
	}
	return out
}

func TestScanAndDiff(t *testing.T) {
	root, _ := filepath.EvalSymlinks(t.TempDir())
	write(t, filepath.Join(root, "keep.txt"), "same")
	write(t, filepath.Join(root, "change.txt"), "v1")
	write(t, filepath.Join(root, "gone.txt"), "bye")
	write(t, filepath.Join(root, "Caches", "junk"), "x")
	if err := os.Symlink("keep.txt", filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	// A symlink to a directory must not be followed.
	if err := os.Symlink(root, filepath.Join(root, "loop")); err != nil {
		t.Fatal(err)
	}

	before := scan(t, root, false)
	if _, ok := before.Entries[filepath.Join(root, "Caches", "junk")]; ok {
		t.Fatal("excluded path recorded")
	}
	if _, ok := before.Entries[filepath.Join(root, "loop", "keep.txt")]; ok {
		t.Fatal("followed a symlink")
	}
	if e := before.Entries[filepath.Join(root, "link")]; !e.IsSymlink() || e.Link != "keep.txt" {
		t.Fatalf("symlink not recorded properly: %+v", e)
	}

	time.Sleep(10 * time.Millisecond)
	write(t, filepath.Join(root, "change.txt"), "v2 longer")
	os.Remove(filepath.Join(root, "gone.txt"))
	write(t, filepath.Join(root, "Applications", "New.app", "Contents", "Info.plist"), "<plist/>")
	os.Remove(filepath.Join(root, "link"))
	os.Symlink("change.txt", filepath.Join(root, "link"))
	write(t, filepath.Join(root, "Caches", "more"), "y")
	write(t, filepath.Join(root, ".DS_Store"), "z")

	after := scan(t, root, false)

	got := kinds(Diff(before, after, NewOnly), root)
	want := map[string]Kind{
		"Applications":                             New,
		"Applications/New.app":                     New,
		"Applications/New.app/Contents":            New,
		"Applications/New.app/Contents/Info.plist": New,
		"gone.txt": Deleted,
	}
	assertKinds(t, "NewOnly", got, want)

	got = kinds(Diff(before, after, NewAndModified), root)
	want["change.txt"] = Modified
	want["link"] = Modified
	assertKinds(t, "NewAndModified", got, want)
}

func TestChecksumModified(t *testing.T) {
	root, _ := filepath.EvalSymlinks(t.TempDir())
	p := filepath.Join(root, "f")
	write(t, p, "aaaa")
	mt := time.Unix(1_700_000_000, 0)
	os.Chtimes(p, mt, mt)
	before := scan(t, root, true)

	// Same size, same mtime, same inode, different content: only a checksum catches it.
	if err := os.WriteFile(p, []byte("bbbb"), 0o644); err != nil {
		t.Fatal(err)
	}
	os.Chtimes(p, mt, mt)

	if n := len(Diff(before, scan(t, root, false), NewAndModified)); n != 0 {
		t.Fatalf("metadata-only diff should see no change, got %d", n)
	}
	got := kinds(Diff(before, scan(t, root, true), NewAndModified), root)
	assertKinds(t, "checksum", got, map[string]Kind{"f": Modified})
}

func assertKinds(t *testing.T, name string, got, want map[string]Kind) {
	t.Helper()
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: %s = %v, want %v", name, k, got[k], v)
		}
	}
	for k, v := range got {
		if _, ok := want[k]; !ok {
			t.Errorf("%s: unexpected change %s (%v)", name, k, v)
		}
	}
}

func TestSaveLoad(t *testing.T) {
	root, _ := filepath.EvalSymlinks(t.TempDir())
	write(t, filepath.Join(root, "a"), "1")
	s := scan(t, root, true)
	p := filepath.Join(t.TempDir(), "snap.json.gz")
	if err := Save(p, s); err != nil {
		t.Fatal(err)
	}
	l, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Entries) != len(s.Entries) || !l.Checksum {
		t.Fatalf("round trip mismatch: %d vs %d", len(l.Entries), len(s.Entries))
	}
	if l.Entries[filepath.Join(root, "a")] != s.Entries[filepath.Join(root, "a")] {
		t.Fatal("entry mismatch")
	}
}

func TestResolveRoots(t *testing.T) {
	d, _ := filepath.EvalSymlinks(t.TempDir())
	os.MkdirAll(filepath.Join(d, "a", "b"), 0o755)
	os.Symlink(filepath.Join(d, "a"), filepath.Join(d, "lnk"))
	got := ResolveRoots([]string{filepath.Join(d, "a", "b"), filepath.Join(d, "lnk"), filepath.Join(d, "missing")})
	if len(got) != 1 || got[0] != filepath.Join(d, "a") {
		t.Fatalf("ResolveRoots = %v", got)
	}
}
