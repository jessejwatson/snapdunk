package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jessejwatson/snapdunk/internal/project"
)

func press(m Model, k string) Model {
	var msg tea.KeyMsg
	switch k {
	case "enter":
		msg = tea.KeyMsg{Type: tea.KeyEnter}
	case "right":
		msg = tea.KeyMsg{Type: tea.KeyRight}
	case "down":
		msg = tea.KeyMsg{Type: tea.KeyDown}
	default:
		msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
	}
	mm, _ := m.Update(msg)
	return mm.(Model)
}

func TestOpenListDelete(t *testing.T) {
	t.Setenv("SNAPDUNK_DATA_DIR", t.TempDir())
	trash := filepath.Join(t.TempDir(), "Trash")
	old := project.TrashDir
	project.TrashDir = func() string { return trash }
	defer func() { project.TrashDir = old }()
	a, _ := project.Create("Alpha")
	project.Create("Beta")

	mm, _ := New(Options{}).enterOpen()
	m := mm.(Model)
	m.menu = 0
	target := filepath.Base(m.open.list[0].Dir)

	// d opens the dialog with Cancel highlighted; Enter cancels.
	m = press(m, "d")
	if m.open.confirm == nil || m.open.yes || m.open.confirm.Name != target {
		t.Fatalf("dialog: %+v yes=%v", m.open.confirm, m.open.yes)
	}
	if v := m.viewOpen(); !strings.Contains(v, "Delete project “"+target+"”?") || !strings.Contains(v, "Last modified") {
		t.Errorf("dialog view:\n%s", v)
	}
	m = press(m, "enter")
	if m.open.confirm != nil || len(m.open.list) != 2 {
		t.Fatal("Enter on the default (Cancel) must not delete")
	}

	// → Delete, Enter: moved to the Trash, list refreshed, status line.
	m = press(press(press(m, "d"), "right"), "enter")
	if len(m.open.list) != 1 || !strings.Contains(m.flash, "Moved '"+target+"' to Trash") {
		t.Fatalf("after delete: list=%d flash=%q", len(m.open.list), m.flash)
	}
	if _, err := os.Stat(filepath.Join(trash, "snapdunk project "+target, "project.yaml")); err != nil {
		t.Error(err)
	}

	// The loaded project can't be deleted.
	if target != "Alpha" {
		m.proj = a
	} else {
		m.proj = m.open.list[0]
	}
	m.menu = 0
	m = press(m, "d")
	if m.open.confirm != nil || !strings.Contains(m.flash, "is open") {
		t.Errorf("open project: confirm=%v flash=%q", m.open.confirm, m.flash)
	}
	if !strings.Contains(m.viewOpen(), "d delete") && !strings.Contains(m.viewOpen(), "delete") {
		t.Error("key help must mention d delete")
	}
}
