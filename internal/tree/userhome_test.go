package tree

import (
	"io/fs"
	"testing"

	"github.com/jessejwatson/snapdunk/internal/snapshot"
)

func homeSample(base string) *Node {
	p := func(s string) string { return base + s }
	r := Build([]snapshot.Change{
		ch(snapshot.New, p("/Applications/Foo.app"), true),
		ch(snapshot.New, p("/Users/alice/Desktop"), true),
		ch(snapshot.New, p("/Users/alice/Desktop/note.txt"), false),
		ch(snapshot.New, p("/Users/alice/Library/Preferences/com.foo.plist"), false),
		ch(snapshot.New, p("/Users/Shared/shared.txt"), false),
		ch(snapshot.New, p("/Users/.localized"), false),
	}, nil)
	bases := []string{""}
	if base != "" {
		bases = append(bases, base)
	}
	r.SetHomeBases(bases)
	return r
}

func TestUserHomeGrouping(t *testing.T) {
	for _, base := range []string{"", "/private/tmp/snapdunk-trial"} {
		r := homeSample(base)
		g := r.UserHomeGroup()
		if g == nil || r.HomeCount() != 1 {
			t.Fatalf("base %q: no group (homes=%d)", base, r.HomeCount())
		}
		rows := r.Rows(View{})
		if rows[0].Node != g || rows[0].Depth != 0 {
			t.Fatalf("base %q: group must be the first row, got %s", base, rows[0].Node.Path)
		}
		var names []string
		for _, row := range rows {
			if row.Node.Parent != nil && r.IsHome(row.Node.Parent) {
				names = append(names, row.Node.Name)
			}
			if row.Node.Path == base+"/Users/alice" {
				t.Errorf("base %q: home folder itself must be hidden", base)
			}
		}
		if len(names) != 2 || names[0] != "Desktop" || names[1] != "Library" {
			t.Errorf("base %q: group children = %v, want [Desktop Library] (relative to ~)", base, names)
		}
		// /Users/Shared stays at its absolute path, so /Users is still shown.
		var sawShared bool
		for _, row := range rows {
			sawShared = sawShared || row.Node.Path == base+"/Users/Shared/shared.txt"
		}
		if !sawShared {
			t.Errorf("base %q: /Users/Shared must stay in the normal tree", base)
		}

		note := r.Find(base + "/Users/alice/Desktop/note.txt")
		home, rel, ok := r.UserHomeOf(note)
		if !ok || home.Name != "alice" || rel != "Desktop/note.txt" {
			t.Errorf("base %q: UserHomeOf = %v %q %v", base, home, rel, ok)
		}
		if _, _, ok := r.UserHomeOf(r.Find(base + "/Users/Shared/shared.txt")); ok {
			t.Errorf("base %q: Shared must not be a user home", base)
		}

		// Toggling the virtual group cascades to the home's content only.
		g.Toggle()
		if note.Included || r.Find(base+"/Users/Shared/shared.txt").Included == false {
			t.Errorf("base %q: group toggle cascade wrong", base)
		}
		if g.EditReason() == "" {
			t.Error("virtual group must not be permission-editable")
		}
	}
}

func TestUserHomeTrialBaseOnlyWhenGiven(t *testing.T) {
	// Without the trial root as a base, <root>/Users/x is just a folder.
	r := Build([]snapshot.Change{ch(snapshot.New, "/tmp/t/Users/bob/a.txt", false)}, nil)
	r.SetHomeBases([]string{""})
	if r.UserHomeGroup() != nil {
		t.Error("trial path grouped without its base")
	}
	r.SetHomeBases([]string{"", "/tmp/t"})
	if r.UserHomeGroup() == nil {
		t.Error("trial path not grouped with its base")
	}
}

func TestRefreshHomesAfterManualAdd(t *testing.T) {
	r := homeSample("")
	r.AddManual("/Users/alice/Documents/extra.txt", "", snapshot.Entry{Mode: fs.FileMode(0o644)})
	r.RefreshHomes()
	var found bool
	for _, c := range r.UserHomeGroup().Children {
		found = found || c.Name == "Documents"
	}
	if !found {
		t.Error("manual add under a home not shown in the group after RefreshHomes")
	}
}
