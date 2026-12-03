package tui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

func (m Model) keyRootWarn(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q", "esc":
		return m, tea.Quit
	case "c", "enter":
		m.scr = scrWelcome
	}
	return m, nil
}

func (m Model) viewRootWarn() string {
	body := boxStyle.BorderForeground(colMod).Render(
		warnStyle.Render("⚠  snapdunk is not running as root") + "\n\n" +
			"Without root, many system paths (/Library, /private/etc, other users'\n" +
			"files) can't be read, so the snapshot will miss changes and the\n" +
			"exported package can't preserve ownership.\n\n" +
			"Recommended: quit and rerun with " + titleStyle.Render("sudo snapdunk") + "\n" +
			dimStyle.Render("(or use --root DIR to snapshot a directory you own)"))
	return m.frame("Warning", body, simpleKeys("q", "quit & rerun with sudo", "c", "continue anyway"))
}

var welcomeItems = []string{
	"New snapshot        — before/after an install",
	"Build from a .app   — package an application bundle",
	"Open saved project  — resume a previous session",
	"Quit",
}

func (m Model) keyWelcome(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q", "esc":
		return m, tea.Quit
	case "enter":
		switch m.menu {
		case 0:
			m.scr = scrName
			m.name.SetValue("")
			return m, m.name.Focus()
		case 1:
			m.flash = "Not available yet"
		case 2:
			return m.enterOpen()
		case 3:
			return m, tea.Quit
		}
	default:
		m.menu = moveCursor(msg.String(), m.menu, len(welcomeItems))
	}
	return m, nil
}

func (m Model) viewWelcome() string {
	logo := titleStyle.Render(`  ___ _ __   __ _ _ __   __| |_   _ _ __ | | __
 / __| '_ \ / _' | '_ \ / _' | | | | '_ \| |/ /
 \__ \ | | | (_| | |_) | (_| | |_| | | | |   <
 |___/_| |_|\__,_| .__/ \__,_|\__,_|_| |_|_|\_\
                 |_|`)
	var b strings.Builder
	b.WriteString(logo + "\n\n")
	b.WriteString(dimStyle.Render("Snapshot → curate → export .pkg / .dmg") + "\n\n")
	b.WriteString(menuView(welcomeItems, m.menu))
	b.WriteString("\n" + dimStyle.Render("Scan roots: "+strings.Join(m.opts.Roots, "  ")))
	return m.frame("Welcome", b.String(), simpleKeys("↑/↓", "move", "enter", "select", "q", "quit"))
}
