package tree

import (
	"io/fs"
	"testing"

	"github.com/jessejwatson/snapdunk/internal/snapshot"
)

func ch(k snapshot.Kind, p string, dir bool) snapshot.Change {
	m := fs.FileMode(0o644)
	if dir {
		m = fs.ModeDir | 0o755
	}
	return snapshot.Change{Kind: k, Entry: snapshot.Entry{Path: p, Mode: m}}
}

func sample() *Node {
	return Build([]snapshot.Change{
		ch(snapshot.New, "/Applications/Foo.app", true),
		ch(snapshot.New, "/Applications/Foo.app/Contents", true),
		ch(snapshot.New, "/Applications/Foo.app/Contents/Info.plist", false),
		ch(snapshot.New, "/Applications/Foo.app/Contents/.DS_Store", false),
		ch(snapshot.Modified, "/Library/Preferences/com.apple.dock.plist", false),
		ch(snapshot.New, "/Library/Preferences/com.foo.plist", false),
		ch(snapshot.Deleted, "/usr/local/bin/old", false),
	}, snapshot.NewMatcher([]string{".DS_Store", "Preferences/com.apple.*"}))
}

func TestBuildNoiseAndDeleted(t *testing.T) {
	r := sample()
	if r.Find("/Applications/Foo.app/Contents/.DS_Store").Included {
		t.Error(".DS_Store should start unticked")
	}
	if r.Find("/Library/Preferences/com.apple.dock.plist").Included {
		t.Error("com.apple prefs should start unticked")
	}
	if !r.Find("/Library/Preferences/com.foo.plist").Included {
		t.Error("vendor pref should start ticked")
	}
	del := r.Find("/usr/local/bin/old")
	if del.Included || del.Selectable() {
		t.Error("deletions are informational only")
	}
	if r.Find("/Library").HasEntry {
		t.Error("/Library is a context node")
	}
}

func TestToggleCascade(t *testing.T) {
	r := sample()
	app := r.Find("/Applications/Foo.app")
	if app.State() != Partial {
		t.Fatalf("state = %v, want Partial (DS_Store unticked)", app.State())
	}
	app.Toggle() // partial → all
	if app.State() != All || !r.Find("/Applications/Foo.app/Contents/.DS_Store").Included {
		t.Fatal("toggle on partial should include everything")
	}
	app.Toggle() // all → none
	r.Find("/Applications").Walk(func(n *Node) bool {
		if n.Included {
			t.Errorf("%s still included", n.Path)
		}
		return true
	})
	// Toggling a context parent cascades too, but never includes deletions.
	r.Find("/usr").Toggle()
	if r.Find("/usr/local/bin/old").Included {
		t.Error("deleted node got included")
	}
	if r.Find("/usr").State() != None {
		t.Error("subtree with only deletions should be None")
	}
}

func TestSelected(t *testing.T) {
	r := sample()
	var got []string
	for _, n := range r.Selected() {
		got = append(got, n.Path)
	}
	want := []string{
		"/Applications/Foo.app",
		"/Applications/Foo.app/Contents",
		"/Applications/Foo.app/Contents/Info.plist",
		"/Library/Preferences/com.foo.plist",
	}
	if len(got) != len(want) {
		t.Fatalf("Selected = %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("Selected = %v", got)
		}
	}
}

func paths(rows []Row) []string {
	var out []string
	for _, r := range rows {
		out = append(out, r.Node.Path)
	}
	return out
}

func TestRowsFilterAndSelectedOnly(t *testing.T) {
	r := sample()
	// Default: context nodes expanded, changed dirs collapsed.
	rows := paths(r.Rows(View{}))
	want := []string{"/Applications", "/Applications/Foo.app", "/Library", "/Library/Preferences",
		"/Library/Preferences/com.apple.dock.plist", "/Library/Preferences/com.foo.plist",
		"/usr", "/usr/local", "/usr/local/bin", "/usr/local/bin/old"}
	if len(rows) != len(want) {
		t.Fatalf("rows = %v", rows)
	}

	// Filter reveals collapsed matches with their ancestors only.
	rows = paths(r.Rows(View{Filter: "info.PLIST"}))
	want = []string{"/Applications", "/Applications/Foo.app", "/Applications/Foo.app/Contents",
		"/Applications/Foo.app/Contents/Info.plist"}
	if len(rows) != len(want) || rows[3] != want[3] {
		t.Fatalf("filtered rows = %v", rows)
	}

	// Selected only hides unticked leaves and deletion-only branches.
	rows = paths(r.Rows(View{SelectedOnly: true}))
	for _, p := range rows {
		if p == "/Library/Preferences/com.apple.dock.plist" || p == "/usr" {
			t.Errorf("unselected %s shown", p)
		}
	}
}

func TestAddManual(t *testing.T) {
	r := NewRoot()
	e := snapshot.Entry{Path: "/src/Bar.app", Mode: fs.ModeDir | 0o755}
	n := r.AddManual("/Applications/Bar.app", "/src/Bar.app", e)
	if n.SourcePath() != "/src/Bar.app" || !n.Included || !n.Manual {
		t.Fatalf("manual node = %+v", n)
	}
	// Children under a manual folder are covered by the recursive copy.
	r.AddManual("/Applications/Bar.app/extra", "", snapshot.Entry{Mode: 0o644})
	if s := r.Selected(); len(s) != 1 {
		t.Fatalf("Selected = %d nodes, want 1", len(s))
	}
}
