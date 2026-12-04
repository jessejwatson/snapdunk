package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jessejwatson/snapdunk/internal/config"
	"github.com/jessejwatson/snapdunk/internal/privacy"
	"github.com/jessejwatson/snapdunk/internal/snapshot"
)

// privNext is where the privacy warning continues to.
type privNext int

const (
	privToScan  privNext = iota // preflight: take the baseline snapshot
	privToReady                 // after the baseline
	privToDiff                  // after the second snapshot
)

// privacyState is the "macOS blocked access" warning screen.
type privacyState struct {
	groups    []privacy.Group
	preflight bool
	next      privNext
}

// openSettings is replaced in tests.
var openSettings = privacy.OpenSettings

// terminalApp is replaced in tests.
var terminalApp = privacy.TerminalApp

// preflightDenied runs the configured preflight (macOS, configured roots
// only) and returns the denied folders, grouped.
func (m Model) preflightDenied() []privacy.Group {
	if m.opts.Preflight == nil || m.opts.RootOverride {
		return nil
	}
	home := config.UserHome()
	return privacy.GroupDenied(m.opts.Preflight(), []string{home}, home)
}

// deniedGroups groups a snapshot's denied paths.
func deniedGroups(s *snapshot.Snapshot) []privacy.Group {
	if s == nil || len(s.Denied) == 0 {
		return nil
	}
	return privacy.GroupDenied(s.Denied, s.Roots, config.UserHome())
}

// showPrivacy switches to the warning screen; Continue goes to next.
func (m Model) showPrivacy(groups []privacy.Group, preflight bool, next privNext) Model {
	m.priv = privacyState{groups: groups, preflight: preflight, next: next}
	m.scr = scrPrivacy
	return m
}

func (m Model) keyPrivacy(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "o":
		if !privacy.HasTCC(m.priv.groups) {
			break
		}
		if err := openSettings(); err != nil {
			m.flash = "Could not open System Settings: " + err.Error()
		} else {
			m.flash = "Opened System Settings. After granting access, quit and restart " + terminalApp() + "."
		}
	case "q":
		return m, tea.Quit
	case "esc":
		if m.priv.preflight {
			m.scr = scrMode
		}
	case "enter", "c":
		switch m.priv.next {
		case privToScan:
			m.preflightDone = true
			return m.startScan(1)
		case privToReady:
			m.scr = scrReady
		case privToDiff:
			return m.enterDiff()
		}
	}
	return m, nil
}

func (m Model) viewPrivacy() string {
	var b strings.Builder
	title := "Some folders can't be read"
	if privacy.HasTCC(m.priv.groups) {
		title = "macOS privacy protection is blocking snapdunk"
	}
	b.WriteString(warnStyle.Render(title) + "\n\n")
	b.WriteString(boxStyle.Width(m.textWidth()).Render(privacy.Warning(m.priv.groups, terminalApp(), config.IsRoot())))
	b.WriteString("\n\n")
	if m.priv.preflight {
		b.WriteString("Checked before the first snapshot, so you don't waste a scan.\n")
	}
	if privacy.HasTCC(m.priv.groups) {
		b.WriteString(dimStyle.Render("Press o to open Full Disk Access in System Settings. Continuing anyway leaves\n"+
			"these folders out of both snapshots.") + "\n")
	}
	if !m.priv.preflight {
		b.WriteString("\n" + dimStyle.Render("Unreadable folders:") + "\n")
		for i, g := range m.priv.groups {
			if i == 12 {
				b.WriteString(dimStyle.Render("  …") + "\n")
				break
			}
			b.WriteString("  " + g.Label + dimStyle.Render(" ("+plural(len(g.Paths), "path")+")") + "\n")
		}
	}
	keys := []string{"enter", "continue anyway"}
	if privacy.HasTCC(m.priv.groups) {
		keys = append(keys, "o", "open System Settings")
	}
	keys = append(keys, "q", "quit")
	if m.priv.preflight {
		keys = append(keys, "esc", "back")
	}
	return m.frame("Privacy", b.String(), simpleKeys(keys...))
}

func plural(n int, w string) string {
	if n == 1 {
		return "1 " + w
	}
	return fmt.Sprint(n) + " " + w + "s"
}

// textWidth is the width to wrap body text to (frame padding and box
// borders subtracted), at most 100 columns.
func (m Model) textWidth() int {
	return min(max(m.width-8, 40), 100)
}
