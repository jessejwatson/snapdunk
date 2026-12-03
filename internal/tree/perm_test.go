package tree

import (
	"io/fs"
	"strings"
	"testing"
)

func TestResolvePropagation(t *testing.T) {
	r := sample()
	app := r.Find("/Applications/Foo.app")
	plist := r.Find("/Applications/Foo.app/Contents/Info.plist")

	// Non-recursive edit on a folder does not reach children.
	app.Perm = &PermEdit{Owner: "root", Group: "admin", Mode: 0o775, SetMode: true}
	if e := plist.Resolve(); !e.Empty() {
		t.Fatalf("non-recursive edit leaked: %+v", e)
	}
	if e := app.Resolve(); e.Owner != "root" || e.Mode != 0o775 || !e.SetMode {
		t.Fatalf("own edit not applied: %+v", e)
	}

	// Recursive edit reaches every descendant.
	app.Perm.Recursive = true
	app.Perm.StripQuarantine = true
	e := plist.Resolve()
	if e.Owner != "root" || e.Group != "admin" || e.Mode != 0o775 || !e.StripQuarantine {
		t.Fatalf("recursive edit not inherited: %+v", e)
	}

	// A nearer edit overrides field by field; unset fields still inherit.
	r.Find("/Applications/Foo.app/Contents").Perm = &PermEdit{Mode: 0o755, SetMode: true, Recursive: true}
	plist.Perm = &PermEdit{Owner: "nobody"}
	e = plist.Resolve()
	if e.Owner != "nobody" || e.Group != "admin" || e.Mode != 0o755 {
		t.Fatalf("override order wrong: %+v", e)
	}
	// An outer recursive edit on a context node applies too.
	r.Find("/Applications").Perm = &PermEdit{Group: "wheel", Recursive: true}
	if e := app.Resolve(); e.Group != "admin" {
		t.Fatalf("own edit should beat ancestor: %+v", e)
	}
}

func TestModeHelpers(t *testing.T) {
	for in, want := range map[string]uint32{"755": 0o755, "0644": 0o644, "4755": 0o4755} {
		got, err := ParseMode(in)
		if err != nil || got != want {
			t.Errorf("ParseMode(%q) = %o, %v", in, got, err)
		}
	}
	for _, bad := range []string{"", "9", "17777", "rwx"} {
		if _, err := ParseMode(bad); err == nil {
			t.Errorf("ParseMode(%q) should fail", bad)
		}
	}
	if RWX(0o754) != "rwxr-xr--" {
		t.Errorf("RWX = %s", RWX(0o754))
	}
	if UnixMode(fs.ModeSetuid|0o755) != 0o4755 {
		t.Error("UnixMode setuid")
	}
	if FormatMode(0o644) != "0644" {
		t.Error("FormatMode")
	}
}

func TestEditReason(t *testing.T) {
	r := sample()
	// Synthetic parent folders with included content are editable — this
	// was the "p on /Users/<me>" bug: they have no snapshot entry.
	for _, p := range []string{"/Applications", "/Library", "/Library/Preferences", "/Applications/Foo.app"} {
		n := r.Find(p)
		if why := n.EditReason(); why != "" {
			t.Errorf("%s should be editable, got %q", p, why)
		}
	}
	if r.Find("/Library").HasEntry {
		t.Fatal("fixture: /Library must be a context node")
	}
	// Genuinely uneditable nodes say why.
	cases := map[string]string{
		"/usr/local/bin/old": "deleted",
		"/usr":               "Nothing in usr is included",
		"/Library/Preferences/com.apple.dock.plist": "Nothing in com.apple.dock.plist is included",
	}
	for p, want := range cases {
		if why := r.Find(p).EditReason(); !strings.Contains(why, want) {
			t.Errorf("%s: reason %q, want it to mention %q", p, why, want)
		}
	}
	if why := (&Node{Name: "User home (~)", Virtual: true}).EditReason(); !strings.Contains(why, "virtual") {
		t.Errorf("virtual: %q", why)
	}
}
