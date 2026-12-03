package build

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultIdentifier(t *testing.T) {
	for in, want := range map[string]string{
		"MyApp":       "com.snapdunk.myapp",
		"Office 365!": "com.snapdunk.office-365",
		"  ":          "com.snapdunk.package",
		"a.b":         "com.snapdunk.a.b",
	} {
		if got := DefaultIdentifier(in); got != want {
			t.Errorf("DefaultIdentifier(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestValidateAndScripts(t *testing.T) {
	dir := t.TempDir()
	s := DefaultSettings("Demo", "/out")
	s.ScriptsDir = dir
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
	s.Identifier = "nodots"
	if s.Validate() == nil {
		t.Error("bad identifier accepted")
	}
	s.Identifier = "com.x.y"

	s.PayloadFree = true
	if s.Validate() == nil {
		t.Error("payload-free without scripts accepted")
	}
	// The untouched template does not count as a script.
	os.WriteFile(filepath.Join(dir, "postinstall"), []byte(ScriptTemplate("postinstall")), 0o755)
	if len(s.Scripts()) != 0 {
		t.Error("template counted as a script")
	}
	os.WriteFile(filepath.Join(dir, "postinstall"), []byte("#!/bin/sh\necho hi\n"), 0o755)
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
	s.Format = FormatBoth
	if s.Validate() == nil {
		t.Error("payload-free dmg accepted")
	}
}
