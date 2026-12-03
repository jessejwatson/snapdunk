package tui

import (
	"fmt"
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
}

func (m Model) enterOpen() (tea.Model, tea.Cmd) {
	list, err := project.List()
	m.open = openState{list: list, err: err}
	m.menu = 0
	m.scr = scrOpen
	return m, nil
}

func (m Model) keyOpen(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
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
		noise := snapshot.NewMatcher(config.ExpandAll(m.opts.Config.Noise))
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
	return m.frame("Open project", b.String(), simpleKeys("↑/↓", "move", "enter", "open", "esc", "back"))
}

func truncName(s string, n int) string {
	if len([]rune(s)) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}
