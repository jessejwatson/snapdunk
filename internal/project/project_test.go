package project

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jessejwatson/snapdunk/internal/build"
	"github.com/jessejwatson/snapdunk/internal/snapshot"
	"github.com/jessejwatson/snapdunk/internal/tree"
)

func TestRoundTrip(t *testing.T) {
	t.Setenv("SNAPDUNK_DATA_DIR", t.TempDir())
	p, err := Create("Demo")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Create("Demo"); err != ErrExists {
		t.Fatalf("duplicate create: %v", err)
	}

	snap := &snapshot.Snapshot{Roots: []string{"/x"}, TakenAt: time.Now(), Entries: map[string]snapshot.Entry{
		"/x/a": {Path: "/x/a", Mode: 0o644, Size: 3},
	}}
	if err := p.SaveSnapshot("before", snap); err != nil {
		t.Fatal(err)
	}
	p.Stage = StageBaseline
	p.Mode = snapshot.NewAndModified
	p.Roots = []string{"/x"}
	p.Package.Version = "3.1"
	p.Package.UserHome = &build.UserHomeTargets{Console: true, Template: true, Defer: true}
	if err := p.Save(); err != nil {
		t.Fatal(err)
	}

	list, err := List()
	if err != nil || len(list) != 1 {
		t.Fatalf("List = %v, %v", list, err)
	}
	q := list[0]
	if q.Stage != StageBaseline || q.Mode != snapshot.NewAndModified || q.Package.Version != "3.1" {
		t.Fatalf("loaded %+v", q)
	}
	if u := q.Package.UserHome; u == nil || *u != (build.UserHomeTargets{Console: true, Template: true, Defer: true}) {
		t.Errorf("user home targets not persisted: %+v", u)
	}
	if q.Package.ScriptsDir != filepath.Join(q.Dir, "scripts") {
		t.Errorf("scripts dir %s", q.Package.ScriptsDir)
	}
	s, err := q.LoadSnapshot("before")
	if err != nil || s.Entries["/x/a"].Size != 3 {
		t.Fatalf("snapshot %v %v", s, err)
	}
}

func TestLoadOldProjectUserHomeDefaults(t *testing.T) {
	t.Setenv("SNAPDUNK_DATA_DIR", t.TempDir())
	p, err := Create("Old")
	if err != nil {
		t.Fatal(err)
	}
	// A project.yaml written before the user-home setting existed, and one
	// with only some of the keys.
	for _, c := range []struct {
		yaml string
		want build.UserHomeTargets
	}{
		{"name: Old\nstage: baseline\npackage:\n  name: Old\n  identifier: com.snapdunk.old\n  version: \"1.0\"\n  format: pkg\n",
			build.UserHomeTargets{Console: true}},
		{"name: Old\nstage: baseline\npackage:\n  name: Old\n  user_home:\n    newUsers: true\n",
			build.UserHomeTargets{Console: true, Template: true}},
	} {
		if err := os.WriteFile(filepath.Join(p.Dir, "project.yaml"), []byte(c.yaml), 0o644); err != nil {
			t.Fatal(err)
		}
		list, err := List()
		if err != nil || len(list) != 1 {
			t.Fatalf("List = %v, %v", list, err)
		}
		if got := list[0].Package.HomeTargets(); got != c.want {
			t.Errorf("loaded %+v, want %+v from:\n%s", got, c.want, c.yaml)
		}
	}
}

func TestCaptureApplyTree(t *testing.T) {
	t.Setenv("SNAPDUNK_DATA_DIR", t.TempDir())
	p, _ := Create("T")
	manual := filepath.Join(t.TempDir(), "extra.conf")
	os.WriteFile(manual, []byte("x"), 0o644)

	changes := []snapshot.Change{
		{Kind: snapshot.New, Entry: snapshot.Entry{Path: "/opt/a", Mode: fs.ModeDir | 0o755}},
		{Kind: snapshot.New, Entry: snapshot.Entry{Path: "/opt/a/b", Mode: 0o644}},
		{Kind: snapshot.New, Entry: snapshot.Entry{Path: "/opt/a/c", Mode: 0o644}},
	}
	build := func() *tree.Node { return tree.Build(changes, nil) }

	r := build()
	r.Find("/opt/a/b").Included = false
	r.Find("/opt").Perm = &tree.PermEdit{Owner: "root", Recursive: true}
	e, _ := snapshot.StatEntry(manual)
	r.AddManual("/etc/extra.conf", manual, e)
	p.CaptureTree(r)
	if err := p.Save(); err != nil {
		t.Fatal(err)
	}

	q, _ := Load(p.Dir)
	r2 := build()
	if w := q.ApplyTree(r2); len(w) != 0 {
		t.Fatal(w)
	}
	if r2.Find("/opt/a/b").Included || !r2.Find("/opt/a/c").Included {
		t.Error("inclusion not restored")
	}
	if r2.Find("/opt").Perm == nil || r2.Find("/opt").Perm.Owner != "root" {
		t.Error("perm on context node not restored")
	}
	if n := r2.Find("/etc/extra.conf"); n == nil || n.SourcePath() != manual || !n.Included {
		t.Error("manual add not restored")
	}

	os.Remove(manual)
	if w := q.ApplyTree(build()); len(w) != 1 {
		t.Errorf("expected a warning for a vanished manual path, got %v", w)
	}
}
