package tui

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jessejwatson/snapdunk/internal/config"
	"github.com/jessejwatson/snapdunk/internal/project"
	"github.com/jessejwatson/snapdunk/internal/snapshot"
	"github.com/jessejwatson/snapdunk/internal/tree"
)

// saveProject persists settings and tree choices. Errors surface as a flash.
func (m *Model) saveProject() {
	if m.proj == nil {
		return
	}
	m.proj.Package = m.pkg
	if m.tv.root != nil {
		m.proj.CaptureTree(m.tv.root)
	}
	if err := m.proj.Save(); err != nil {
		m.flash = "Save failed: " + err.Error()
	}
}

// quit saves (if there is a project) and exits.
func (m Model) quit() (tea.Model, tea.Cmd) {
	m.saveProject()
	return m, tea.Quit
}

type openState struct {
	list []*project.Project
	err  error
	// Removal: confirm is the project being confirmed (nil = none);
	// yes is the highlighted button (Cancel by default); permanent means
	// the Trash failed and we ask "Permanently delete? y/N".
	confirm   *project.Info
	yes       bool
	permanent bool
	trashErr  string
}

func (m Model) enterOpen() (tea.Model, tea.Cmd) {
	list, err := project.List()
	m.open = openState{list: list, err: err}
	m.menu = 0
	m.scr = scrOpen
	return m, nil
}

// reloadOpen refreshes the list after a removal, keeping the cursor in range.
func (m *Model) reloadOpen() {
	m.open.list, m.open.err = project.List()
	m.open.confirm, m.open.yes, m.open.permanent, m.open.trashErr = nil, false, false, ""
	if m.menu >= len(m.open.list) {
		m.menu = max(len(m.open.list)-1, 0)
	}
}

// openDir is the loaded project's folder ("" when none), which may not be removed.
func (m Model) openDir() string {
	if m.proj == nil {
		return ""
	}
	return m.proj.Dir
}

func (m Model) keyRemove(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	o := &m.open
	name := o.confirm.Name
	k := msg.String()
	if o.permanent {
		if k == "y" || k == "Y" {
			if err := project.RemovePermanently(name, m.openDir()); err != nil {
				m.flash = "Delete failed: " + err.Error()
			} else {
				m.flash = "Permanently deleted '" + name + "'"
			}
			m.reloadOpen()
			return m, nil
		}
		m.flash = "Kept '" + name + "'"
		o.confirm, o.permanent = nil, false
		return m, nil
	}
	switch k {
	case "left", "right", "h", "l", "tab", "shift+tab":
		o.yes = !o.yes
	case "esc", "n", "q":
		o.confirm = nil
	case "enter", " ":
		if !o.yes {
			o.confirm = nil
			return m, nil
		}
		dest, err := project.MoveToTrash(name, m.openDir())
		var te *project.TrashError
		switch {
		case errors.As(err, &te):
			o.permanent, o.trashErr = true, te.Error()
		case err != nil:
			m.flash = "Can't delete '" + name + "': " + err.Error()
			o.confirm = nil
		default:
			m.reloadOpen()
			m.flash = "Moved '" + name + "' to Trash (" + filepath.Dir(dest) + ")"
		}
	}
	return m, nil
}

func (m Model) keyOpen(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.open.confirm != nil {
		return m.keyRemove(msg)
	}
	switch msg.String() {
	case "d", "delete", "backspace":
		if m.menu < len(m.open.list) {
			p := m.open.list[m.menu]
			if m.proj != nil && filepath.Clean(m.proj.Dir) == filepath.Clean(p.Dir) {
				m.flash = "'" + p.Name + "' is open; it can't be deleted now"
				return m, nil
			}
			in, err := project.Stat(filepath.Base(p.Dir))
			if err != nil {
				m.flash = "Can't delete: " + err.Error()
				return m, nil
			}
			m.open.confirm, m.open.yes = &in, false
		}
	case "esc":
		m.scr = scrWelcome
		m.menu = 0
	case "q":
		return m, tea.Quit
	case "enter":
		if m.menu < len(m.open.list) {
			return m.resume(m.open.list[m.menu])
		}
	default:
		m.menu = moveCursor(msg.String(), m.menu, len(m.open.list))
	}
	return m, nil
}

// resume restores a saved project at the step where it was left.
func (m Model) resume(p *project.Project) (tea.Model, tea.Cmd) {
	m.proj = p
	m.pkg = p.Package
	m.mode = p.Mode
	m.checksum = p.Checksum
	if len(p.Roots) > 0 {
		m.opts.Roots = p.Roots
		m.opts.RootOverride = p.RootOverride
	}
	fail := func(err error) (tea.Model, tea.Cmd) {
		m.flash = "Can't open " + p.Name + ": " + err.Error()
		m.scr = scrOpen
		return m, nil
	}
	switch p.Stage {
	case project.StageNew:
		m.scr = scrMode
		m.menu = int(m.mode)
		return m, nil
	case project.StageBaseline:
		before, err := p.LoadSnapshot("before")
		if err != nil {
			return fail(err)
		}
		m.before = before
		m.scr = scrReady
		return m, nil
	case project.StageDiffed:
		before, err := p.LoadSnapshot("before")
		if err != nil {
			return fail(err)
		}
		after, err := p.LoadSnapshot("after")
		if err != nil {
			return fail(err)
		}
		m.before, m.after = before, after
		m.changes = snapshot.Diff(before, after, m.mode)
		noise := snapshot.NewMatcher(config.ExpandPatterns(m.opts.Config.Noise, m.trialHomes()))
		return m.restoreTree(tree.Build(m.changes, noise))
	case project.StageApp:
		return m.restoreTree(tree.NewRoot())
	}
	return fail(fmt.Errorf("unknown stage %q", p.Stage))
}

func (m Model) restoreTree(root *tree.Node) (tea.Model, tea.Cmd) {
	warnings := m.proj.ApplyTree(root)
	mm, cmd := m.enterTree(root)
	m = mm.(Model)
	if m.proj.Stage == project.StageApp {
		root.SetExpanded(true)
		m.tv.refresh()
	}
	if len(warnings) > 0 {
		m.flash = warnings[0]
	} else {
		m.flash = "Opened " + m.proj.Name
	}
	return m, cmd
}

func stageLabel(s project.Stage) string {
	switch s {
	case project.StageNew:
		return "not started"
	case project.StageBaseline:
		return warnStyle.Render("waiting for 2nd snapshot")
	case project.StageDiffed:
		return okStyle.Render("ready to edit")
	case project.StageApp:
		return okStyle.Render("from .app")
	}
	return string(s)
}

func (m Model) viewOpen() string {
	var b strings.Builder
	b.WriteString(titleStyle.Render("Saved projects") + "  " + dimStyle.Render(project.Root()) + "\n\n")
	if m.open.err != nil {
		b.WriteString(errStyle.Render(m.open.err.Error()) + "\n")
	}
	if len(m.open.list) == 0 {
		b.WriteString(dimStyle.Render("No saved projects yet."))
	}
	var items []string
	for _, p := range m.open.list {
		items = append(items, fmt.Sprintf("%-28s %-12s %s", truncName(p.Name, 28),
			p.Updated.Format(time.DateTime)[:16], stageLabel(p.Stage)))
	}
	b.WriteString(menuView(items, m.menu))
	if c := m.open.confirm; c != nil {
		b.WriteString("\n\n" + m.removeDialog(c))
		keys := simpleKeys("←/→", "choose", "enter", "confirm", "esc", "cancel")
		if m.open.permanent {
			keys = simpleKeys("y", "delete permanently", "any other key", "keep")
		}
		return m.frame("Delete project", b.String(), keys)
	}
	return m.frame("Open project", b.String(), simpleKeys("↑/↓", "move", "enter", "open", "d", "delete", "esc", "back"))
}

func (m Model) removeDialog(c *project.Info) string {
	var b strings.Builder
	b.WriteString(warnStyle.Render("Delete project “"+c.Name+"”?") + "\n")
	b.WriteString(dimStyle.Render(fmt.Sprintf("  Last modified %s · %s · %s",
		c.Updated.Format(time.DateTime)[:16], humanSize(c.Size), c.Dir)) + "\n")
	if m.open.permanent {
		b.WriteString("\n" + errStyle.Render(m.open.trashErr) + "\n")
		b.WriteString(warnStyle.Render("Permanently delete? y/N") + dimStyle.Render("  (this cannot be undone)"))
		return b.String()
	}
	b.WriteString(dimStyle.Render("  It is moved to your Trash.") + "\n\n")
	del, cancel := " Delete ", " Cancel "
	if m.open.yes {
		del = cursorStyle.Render(del)
	} else {
		cancel = cursorStyle.Render(cancel)
	}
	b.WriteString("  " + del + "   " + cancel)
	return b.String()
}

func truncName(s string, n int) string {
	if len([]rune(s)) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}
