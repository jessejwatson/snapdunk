package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jessejwatson/snapdunk/internal/project"
)

func projectFixture(t *testing.T) string {
	t.Helper()
	t.Setenv("SNAPDUNK_DATA_DIR", t.TempDir())
	trash := filepath.Join(t.TempDir(), "Trash")
	old := project.TrashDir
	project.TrashDir = func() string { return trash }
	t.Cleanup(func() { project.TrashDir = old })
	if _, err := project.Create("Demo"); err != nil {
		t.Fatal(err)
	}
	return trash
}

func TestProjectRmNonTTYNeedsYes(t *testing.T) {
	projectFixture(t)
	var out bytes.Buffer
	err := runProject([]string{"rm", "Demo"}, strings.NewReader("y\n"), &out, false)
	if err == nil || !strings.Contains(err.Error(), "pass --yes") {
		t.Fatalf("non-TTY without --yes: %v", err)
	}
	if _, err := project.Stat("Demo"); err != nil {
		t.Error("project removed without confirmation")
	}
}

func TestProjectRm(t *testing.T) {
	trash := projectFixture(t)
	var out bytes.Buffer
	// TTY, answer no.
	if err := runProject([]string{"rm", "Demo"}, strings.NewReader("\n"), &out, true); err != nil || !strings.Contains(out.String(), "Cancelled") {
		t.Fatalf("%v\n%s", err, out.String())
	}
	// TTY, answer yes.
	out.Reset()
	if err := runProject([]string{"rm", "Demo"}, strings.NewReader("y\n"), &out, true); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Move it to the Trash? [y/N]") || !strings.Contains(out.String(), "Moved 'Demo' to Trash") {
		t.Errorf("output:\n%s", out.String())
	}
	if _, err := os.Stat(filepath.Join(trash, "snapdunk project Demo")); err != nil {
		t.Error(err)
	}
	// --yes, non-TTY, flag after the name.
	project.Create("Demo")
	out.Reset()
	if err := runProject([]string{"rm", "Demo", "--yes"}, strings.NewReader(""), &out, false); err != nil {
		t.Fatal(err)
	}
	// list
	out.Reset()
	runProject([]string{"list"}, nil, &out, false)
	if !strings.Contains(out.String(), "No saved projects") {
		t.Errorf("list:\n%s", out.String())
	}
	for _, bad := range []string{"../x", "a/b", ".."} {
		if err := runProject([]string{"rm", bad, "--yes"}, nil, &out, false); err == nil || !strings.Contains(err.Error(), "invalid project name") {
			t.Errorf("%q: %v", bad, err)
		}
	}
}
