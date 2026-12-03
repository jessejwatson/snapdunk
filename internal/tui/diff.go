package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/OWNER/snapdunk/internal/snapshot"
)

func (m Model) enterDiff() (tea.Model, tea.Cmd) {
	m.scr = scrDiff
	m.menu = 0
	return m, nil
}

func (m Model) keyDiff(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q":
		return m, tea.Quit
	default:
		m.menu = moveCursor(msg.String(), m.menu, len(m.changes))
	}
	return m, nil
}

func (m Model) viewDiff() string {
	var nNew, nMod, nDel int
	for _, c := range m.changes {
		switch c.Kind {
		case snapshot.New:
			nNew++
		case snapshot.Modified:
			nMod++
		case snapshot.Deleted:
			nDel++
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s %d   %s %d   %s %d\n\n", badgeNew, nNew, badgeMod, nMod, badgeDel, nDel)
	h := m.bodyHeight() - 3
	start := max(0, m.menu-h+1)
	for i := start; i < len(m.changes) && i < start+h; i++ {
		c := m.changes[i]
		line := badge(c.Kind) + " " + c.Entry.Path
		if i == m.menu {
			line = cursorStyle.Render(line)
		}
		b.WriteString(line + "\n")
	}
	return m.frame("Changes", b.String(), simpleKeys("↑/↓", "move", "q", "quit"))
}

func badge(k snapshot.Kind) string {
	switch k {
	case snapshot.New:
		return badgeNew
	case snapshot.Modified:
		return badgeMod
	case snapshot.Deleted:
		return badgeDel
	}
	return "   "
}
