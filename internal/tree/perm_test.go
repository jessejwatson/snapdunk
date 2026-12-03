package tree

import (
	"io/fs"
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
