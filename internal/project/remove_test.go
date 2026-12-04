package project

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func trashFixture(t *testing.T) (trash string) {
	t.Helper()
	t.Setenv("SNAPDUNK_DATA_DIR", t.TempDir())
	trash = filepath.Join(t.TempDir(), "Trash")
	old := TrashDir
	TrashDir = func() string { return trash }
	t.Cleanup(func() { TrashDir = old })
	return trash
}

func TestMoveToTrash(t *testing.T) {
	trash := trashFixture(t)
	p, err := Create("Demo")
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(p.Dir, "before.json.gz"), []byte("12345"), 0o644)
	in, err := Stat("Demo")
	if err != nil || in.Size < 5 || in.Updated.IsZero() {
		t.Fatalf("Stat = %+v, %v", in, err)
	}
	dest, err := MoveToTrash("Demo", "")
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(dest) != trash {
		t.Errorf("moved to %s, not into the trash", dest)
	}
	if _, err := os.Stat(filepath.Join(dest, "before.json.gz")); err != nil {
		t.Errorf("contents not moved: %v", err)
	}
	if _, err := os.Stat(p.Dir); !os.IsNotExist(err) {
		t.Error("project folder still there")
	}
	if list, _ := List(); len(list) != 0 {
		t.Errorf("List after removal = %v", list)
	}
	// Same name again: a second Trash entry, not an overwrite.
	Create("Demo")
	dest2, err := MoveToTrash("Demo", "")
	if err != nil || dest2 == dest {
		t.Errorf("second removal: %s %v", dest2, err)
	}
	if _, err := MoveToTrash("Demo", ""); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing project: %v", err)
	}
}

func TestRemoveRejectsTraversal(t *testing.T) {
	trashFixture(t)
	// A folder next to the projects dir that must never be reachable.
	outside := filepath.Join(filepath.Dir(Root()), "victim")
	os.MkdirAll(outside, 0o755)
	os.WriteFile(filepath.Join(outside, "project.yaml"), []byte("name: x\n"), 0o644)
	os.MkdirAll(Root(), 0o755)
	for _, name := range []string{"", ".", "..", "../victim", "a/b", "/etc", "x/..", "..hidden", `a\b`} {
		if _, err := MoveToTrash(name, ""); err == nil || !strings.Contains(err.Error(), "invalid project name") {
			t.Errorf("%q: want invalid name, got %v", name, err)
		}
		if err := RemovePermanently(name, ""); err == nil {
			t.Errorf("%q: permanent delete accepted", name)
		}
	}
	// A symlink inside the projects dir pointing elsewhere is refused too.
	os.Symlink(outside, filepath.Join(Root(), "link"))
	if _, err := MoveToTrash("link", ""); err == nil {
		t.Error("symlinked project accepted")
	}
	// A folder without project.yaml is not a project.
	os.MkdirAll(filepath.Join(Root(), "notaproject"), 0o755)
	if err := RemovePermanently("notaproject", ""); err == nil {
		t.Error("non-project folder accepted")
	}
	if _, err := os.Stat(filepath.Join(outside, "project.yaml")); err != nil {
		t.Fatal("outside folder was touched")
	}
}

func TestRemoveRefusesOpenProject(t *testing.T) {
	trashFixture(t)
	p, _ := Create("Busy")
	if _, err := MoveToTrash("Busy", p.Dir); !errors.Is(err, ErrIsOpen) {
		t.Errorf("open project moved: %v", err)
	}
	if err := RemovePermanently("Busy", p.Dir+"/"); !errors.Is(err, ErrIsOpen) {
		t.Errorf("open project deleted: %v", err)
	}
	if err := RemovePermanently("Busy", ""); err != nil {
		t.Fatal(err)
	}
}

func TestMoveToTrashFailureLeavesProject(t *testing.T) {
	trashFixture(t)
	p, _ := Create("Stay")
	// The "Trash" is a file, so the move must fail without touching the project.
	f := filepath.Join(t.TempDir(), "file")
	os.WriteFile(f, nil, 0o644)
	TrashDir = func() string { return f }
	_, err := MoveToTrash("Stay", "")
	var te *TrashError
	if !errors.As(err, &te) {
		t.Fatalf("want *TrashError, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(p.Dir, "project.yaml")); err != nil {
		t.Error("project damaged by a failed move")
	}
}
