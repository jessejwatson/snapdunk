// Package tui implements the snapdunk full-screen terminal interface.
package tui

import (
	"strings"

	"github.com/charmbracelet/bubbles/help"
	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/OWNER/snapdunk/internal/version"
)

type keyMap struct {
	Up, Down, Enter, Back, Quit key.Binding
}

func (k keyMap) ShortHelp() []key.Binding  { return []key.Binding{k.Up, k.Down, k.Enter, k.Back, k.Quit} }
func (k keyMap) FullHelp() [][]key.Binding { return [][]key.Binding{k.ShortHelp()} }

var keys = keyMap{
	Up:    key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("↑/k", "up")),
	Down:  key.NewBinding(key.WithKeys("down", "j"), key.WithHelp("↓/j", "down")),
	Enter: key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "select")),
	Back:  key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "back")),
	Quit:  key.NewBinding(key.WithKeys("ctrl+c", "q"), key.WithHelp("q", "quit")),
}

// Model is the root Bubble Tea model.
type Model struct {
	width, height int
	help          help.Model
}

// New returns the initial model.
func New() Model {
	return Model{help: help.New()}
}

func (m Model) Init() tea.Cmd { return nil }

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.help.Width = msg.Width
	case tea.KeyMsg:
		if key.Matches(msg, keys.Quit) {
			return m, tea.Quit
		}
	}
	return m, nil
}

func (m Model) View() string {
	body := boxStyle.Render(titleStyle.Render("Welcome to snapdunk") + "\n\n" +
		dimStyle.Render("Snapshot → curate → export .pkg / .dmg"))
	return m.frame("Welcome", body, keys)
}

// frame wraps body with the coloured header and the key-help footer, padding
// the body so the footer sits on the last line of the terminal.
func (m Model) frame(screen, body string, km help.KeyMap) string {
	w := max(m.width, 40)
	left := headerStyle.Render("snapdunk " + version.Version)
	right := headerInfo.Render(screen)
	gap := max(w-lipgloss.Width(left)-lipgloss.Width(right), 0)
	header := left + headerInfo.Render(strings.Repeat(" ", max(gap-2, 0))) + right
	if gap < 2 {
		header = left + right
	}
	footer := footerStyle.Render(m.help.View(km))

	bodyH := m.height - lipgloss.Height(header) - lipgloss.Height(footer)
	body = lipgloss.NewStyle().Padding(1, 2).Render(body)
	if h := lipgloss.Height(body); bodyH > h {
		body += strings.Repeat("\n", bodyH-h)
	}
	return lipgloss.JoinVertical(lipgloss.Left, header, body, footer)
}
