package tui

import (
	"errors"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jessejwatson/snapdunk/internal/build"
	"github.com/jessejwatson/snapdunk/internal/config"
	"github.com/jessejwatson/snapdunk/internal/project"
	"github.com/jessejwatson/snapdunk/internal/snapshot"
	"github.com/jessejwatson/snapdunk/internal/tree"
)

func (m Model) enterApp() (tea.Model, tea.Cmd) {
	m.appIn = newInput("/path/to/Something.app (drag it into the terminal)", 1024)
	m.appIn.Width = 70
	m.scr = scrApp
	return m, m.appIn.Focus()
}

func (m Model) keyApp(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.appIn.Blur()
		m.scr = scrWelcome
		return m, nil
	case "enter":
		return m.buildFromApp(m.appIn.Value())
	}
	var cmd tea.Cmd
	m.appIn, cmd = m.appIn.Update(msg)
	return m, cmd
}

// cleanDroppedPath undoes the quoting/escaping terminals add when a file is
// dragged in: 'My App.app' or My\ App.app.
func cleanDroppedPath(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && (s[0] == '\'' || s[0] == '"') && s[len(s)-1] == s[0] {
		s = s[1 : len(s)-1]
	}
	return strings.ReplaceAll(s, `\ `, " ")
}

func (m Model) buildFromApp(raw string) (tea.Model, tea.Cmd) {
	info, err := build.InspectApp(config.ExpandHome(cleanDroppedPath(raw)))
	if err != nil {
		m.flash = err.Error()
		return m, nil
	}
	e, err := snapshot.StatEntry(info.Path)
	if err != nil {
		m.flash = err.Error()
		return m, nil
	}
	// Pick a free project name: "Foo", "Foo 2", ...
	var p *project.Project
	for i := 1; i < 100; i++ {
		name := info.Name
		if i > 1 {
			name = fmt.Sprintf("%s %d", info.Name, i)
		}
		p, err = project.Create(name)
		if !errors.Is(err, project.ErrExists) {
			break
		}
	}
	if err != nil {
		m.flash = "Can't create project: " + err.Error()
		return m, nil
	}
	p.Stage = project.StageApp
	p.AppSource = info.Path
	if info.Version != "" {
		p.Package.Version = info.Version
	}
	if info.BundleID != "" {
		p.Package.Identifier = info.BundleID
	}
	p.Package.Name = info.Name
	m.appIn.Blur()
	m.proj = p
	m.pkg = p.Package

	root := tree.NewRoot()
	root.AddManual(info.InstallPath(), info.Path, e)
	mm, cmd := m.enterTree(root)
	m = mm.(Model)
	root.SetExpanded(true)
	m.tv.refresh()
	m.saveProject()
	m.flash = "Placed " + info.Name + ".app in /Applications — press n for package settings"
	return m, cmd
}

func (m Model) viewApp() string {
	body := titleStyle.Render("Build from a .app") + "\n\n" +
		"The bundle is placed at /Applications/<Name>.app in the package; snapshots are skipped.\n" +
		"You can still add files, edit permissions and add scripts afterwards.\n\n" +
		m.appIn.View()
	return m.frame("Build from .app", body, simpleKeys("enter", "continue", "esc", "back"))
}
