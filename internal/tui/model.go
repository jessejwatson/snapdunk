// Package tui implements the snapdunk full-screen terminal interface.
package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/help"
	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/OWNER/snapdunk/internal/config"
	"github.com/OWNER/snapdunk/internal/snapshot"
	"github.com/OWNER/snapdunk/internal/version"
)

// Options configure the TUI from command-line flags and the config file.
type Options struct {
	Config config.Config
	// Roots to scan. Already "~"-expanded.
	Roots []string
	// RootOverride is true when --root was given (no root privileges needed).
	RootOverride bool
}

type screen int

const (
	scrWelcome screen = iota
	scrScanning
	scrScanned
)

// Model is the root Bubble Tea model.
type Model struct {
	opts          Options
	width, height int
	help          help.Model
	scr           screen
	scan          scanner
	snap          *snapshot.Snapshot
	err           error
}

// New returns the initial model.
func New(opts Options) Model {
	return Model{opts: opts, help: help.New()}
}

func (m Model) Init() tea.Cmd { return nil }

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.help.Width = msg.Width
		return m, nil
	case spinner.TickMsg:
		if m.scr == scrScanning {
			var cmd tea.Cmd
			m.scan, cmd = m.scan.update(msg)
			return m, cmd
		}
		return m, nil
	case scanDoneMsg:
		m.snap, m.err = msg.snap, msg.err
		m.scr = scrScanned
		return m, nil
	case tea.KeyMsg:
		if msg.String() == "ctrl+c" {
			m.scan.stop()
			return m, tea.Quit
		}
		switch m.scr {
		case scrWelcome, scrScanned:
			switch msg.String() {
			case "q":
				return m, tea.Quit
			case "enter":
				m.scan = newScanner("Taking snapshot…")
				m.scr = scrScanning
				return m, m.scan.start(m.opts.Roots, m.opts.Config, false)
			}
		case scrScanning:
			if msg.String() == "esc" {
				m.scan.stop()
			}
		}
	}
	return m, nil
}

func (m Model) View() string {
	switch m.scr {
	case scrScanning:
		return m.frame("Scanning", m.scan.view(), simpleKeys("esc", "cancel"))
	case scrScanned:
		var b strings.Builder
		if m.err != nil {
			b.WriteString(errStyle.Render("Scan failed: " + m.err.Error()))
		} else {
			fmt.Fprintf(&b, "%s %d entries across %d roots",
				okStyle.Render("✓"), len(m.snap.Entries), len(m.snap.Roots))
		}
		return m.frame("Snapshot", b.String(), simpleKeys("enter", "rescan", "q", "quit"))
	}
	body := boxStyle.Render(titleStyle.Render("Welcome to snapdunk") + "\n\n" +
		dimStyle.Render("Snapshot → curate → export .pkg / .dmg") + "\n\n" +
		"Roots: " + strings.Join(m.opts.Roots, ", "))
	return m.frame("Welcome", body, simpleKeys("enter", "snapshot", "q", "quit"))
}

// helpKeys adapts a flat binding list to help.KeyMap.
type helpKeys []key.Binding

func (h helpKeys) ShortHelp() []key.Binding  { return h }
func (h helpKeys) FullHelp() [][]key.Binding { return [][]key.Binding{h} }

// simpleKeys builds help entries from key/description pairs.
func simpleKeys(pairs ...string) helpKeys {
	var out helpKeys
	for i := 0; i+1 < len(pairs); i += 2 {
		out = append(out, key.NewBinding(key.WithKeys(pairs[i]), key.WithHelp(pairs[i], pairs[i+1])))
	}
	return out
}

// frame wraps body with the coloured header and the key-help footer, padding
// the body so the footer sits on the last line of the terminal.
func (m Model) frame(title, body string, km help.KeyMap) string {
	w := max(m.width, 40)
	left := headerStyle.Render("snapdunk " + version.Version)
	right := headerInfo.Render(title)
	if m.opts.RootOverride {
		right = headerInfo.Render("--root") + right
	} else if config.IsRoot() {
		right = headerInfo.Render("root") + right
	}
	gap := w - lipgloss.Width(left) - lipgloss.Width(right)
	header := left + headerFill.Render(strings.Repeat(" ", max(gap, 0))) + right

	footer := footerStyle.Render(m.help.View(km))
	body = lipgloss.NewStyle().Padding(1, 2).Render(body)
	bodyH := m.height - lipgloss.Height(header) - lipgloss.Height(footer)
	if h := lipgloss.Height(body); bodyH > h {
		body += strings.Repeat("\n", bodyH-h)
	}
	return lipgloss.JoinVertical(lipgloss.Left, header, body, footer)
}
