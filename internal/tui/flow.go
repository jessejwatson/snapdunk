package tui

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jessejwatson/snapdunk/internal/config"
	"github.com/jessejwatson/snapdunk/internal/project"
	"github.com/jessejwatson/snapdunk/internal/snapshot"
)

var nameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._ -]*$`)

func (m Model) keyName(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.name.Blur()
		m.scr = scrWelcome
		return m, nil
	case "enter":
		v := strings.TrimSpace(m.name.Value())
		if !nameRe.MatchString(v) {
			m.flash = "Use letters, digits, space, dot, dash or underscore"
			return m, nil
		}
		p, err := project.Create(v)
		if errors.Is(err, project.ErrExists) {
			m.flash = "A project called " + v + " already exists — pick another name or open it from the welcome screen"
			return m, nil
		} else if err != nil {
			m.flash = "Can't create project: " + err.Error()
			return m, nil
		}
		m.name.Blur()
		m.proj = p
		m.pkg = p.Package
		m.scr = scrMode
		m.menu = int(m.mode)
		return m, nil
	}
	var cmd tea.Cmd
	m.name, cmd = m.name.Update(msg)
	return m, cmd
}

func (m Model) viewName() string {
	body := titleStyle.Render("Name this project") + "\n\n" +
		"It becomes the package name and the saved-project folder.\n\n" +
		m.name.View()
	return m.frame("New snapshot", body, simpleKeys("enter", "next", "esc", "back"))
}

func (m Model) keyMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		// The project already exists (as "not started"); go back to the menu.
		m.proj = nil
		m.scr = scrWelcome
		m.menu = 0
		return m, nil
	case "c":
		m.checksum = !m.checksum
	case "enter":
		m.mode = snapshot.Mode(m.menu)
		if !m.preflightDone {
			if g := m.preflightDenied(); len(g) > 0 {
				return m.showPrivacy(g, true, privToScan), nil
			}
			m.preflightDone = true
		}
		return m.startScan(1)
	default:
		m.menu = moveCursor(msg.String(), m.menu, 2)
	}
	return m, nil
}

func (m Model) viewMode() string {
	items := []string{
		"New files only      — only paths that did not exist before",
		"New & modified      — also changed files (size / mtime / inode)",
	}
	cb := "[ ]"
	if m.checksum {
		cb = okStyle.Render("[x]")
	}
	body := titleStyle.Render("What should count as a change?") + "\n\n" +
		menuView(items, m.menu) + "\n" +
		cb + " Compare SHA-256 checksums for modified files " + dimStyle.Render("(slower; press c)") + "\n\n" +
		dimStyle.Render("Roots: "+strings.Join(m.opts.Roots, "  "))
	return m.frame("Snapshot mode", body, simpleKeys("↑/↓", "move", "c", "checksum", "enter", "take first snapshot", "esc", "back"))
}

func (m Model) startScan(phase int) (tea.Model, tea.Cmd) {
	m.phase = phase
	if phase == 1 && m.proj != nil {
		m.proj.Mode, m.proj.Checksum = m.mode, m.checksum
		m.proj.Roots, m.proj.RootOverride = m.opts.Roots, m.opts.RootOverride
	}
	label := "Taking the baseline snapshot…"
	if phase == 2 {
		label = "Taking the second snapshot…"
	}
	m.scan = newScanner(label)
	m.scr = scrScanning
	return m, m.scan.start(m.opts.Roots, m.trialHomes(), m.opts.Config, m.checksum && m.mode == snapshot.NewAndModified)
}

func (m Model) onScanDone(msg scanDoneMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		m.flash = "Scan cancelled: " + msg.err.Error()
		if m.phase == 1 {
			m.scr = scrMode
		} else {
			m.scr = scrReady
		}
		return m, nil
	}
	if m.phase == 1 {
		m.before = msg.snap
		m.scr = scrReady
		if err := m.proj.SaveSnapshot("before", m.before); err != nil {
			m.flash = "Could not save snapshot: " + err.Error()
		} else {
			m.proj.Stage = project.StageBaseline
			m.saveProject()
		}
		if g := deniedGroups(m.before); len(g) > 0 {
			return m.showPrivacy(g, false, privToReady), nil
		}
		return m, nil
	}
	m.after = msg.snap
	if err := m.proj.SaveSnapshot("after", m.after); err != nil {
		m.flash = "Could not save snapshot: " + err.Error()
	} else {
		m.proj.Stage = project.StageDiffed
		m.saveProject()
	}
	m.changes = snapshot.Diff(m.before, m.after, m.mode)
	if g := deniedGroups(m.after); len(g) > 0 {
		return m.showPrivacy(g, false, privToDiff), nil
	}
	return m.enterDiff()
}

func (m Model) keyReady(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "enter":
		return m.startScan(2)
	case "q":
		return m, tea.Quit
	}
	return m, nil
}

func (m Model) viewReady() string {
	var b strings.Builder
	b.WriteString(okStyle.Render("✓ Baseline snapshot taken") + "  " +
		dimStyle.Render(fmt.Sprintf("%d items", len(m.before.Entries))) + "\n\n")
	if g := deniedGroups(m.before); len(g) > 0 {
		labels := make([]string, len(g))
		for i, x := range g {
			labels[i] = x.Label
		}
		b.WriteString(warnStyle.Width(m.textWidth()).Render(fmt.Sprintf("Not scanned (access denied): %s", strings.Join(labels, ", "))) + "\n")
	}
	if n := len(m.before.Errors); n > 0 {
		b.WriteString(warnStyle.Render(fmt.Sprintf("%d other paths could not be read", n)) + "\n")
	}
	b.WriteString(boxStyle.Render(titleStyle.Render("Ready.") + "\n\n" +
		"Install your software, then press " + titleStyle.Render("Enter") + " to take the second snapshot."))
	b.WriteString("\n\n" + titleStyle.Render("Scanned:") + "\n")
	home := config.UserHome()
	for _, r := range m.scannedRoots() {
		b.WriteString("  " + tildePath(r, home))
		if r == home {
			b.WriteString(dimStyle.Render("  (your home folder: Desktop, Documents, Library…)"))
		}
		b.WriteString("\n")
	}
	if m.opts.RootOverride {
		b.WriteString(dimStyle.Render("Only the --root folders are scanned; the roots in " + tildePath(config.Path(), home) + " are not used."))
	} else {
		b.WriteString(dimStyle.Render("Need another location? Edit " + tildePath(config.Path(), home)))
	}
	b.WriteString("\n\n" + dimStyle.Render("Need a reboot? The baseline is saved — quit, reboot, then rerun snapdunk and choose\n\"Open saved project\" → "+m.proj.Name+"."))
	return m.frame("Ready", b.String(), simpleKeys("enter", "second snapshot", "q", "quit"))
}

// scannedRoots are the roots of the baseline (resolved, existing), or the
// configured ones before any scan.
func (m Model) scannedRoots() []string {
	if m.before != nil && len(m.before.Roots) > 0 {
		return m.before.Roots
	}
	return m.opts.Roots
}

// tildePath shows p relative to home as ~/...
func tildePath(p, home string) string {
	if home != "" && home != "/" && (p == home || strings.HasPrefix(p, home+"/")) {
		return "~" + strings.TrimPrefix(p, home)
	}
	return p
}
