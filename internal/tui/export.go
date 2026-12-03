package tui

import tea "github.com/charmbracelet/bubbletea"

func (m Model) enterSummary() (tea.Model, tea.Cmd) {
	m.scr = scrSummary
	return m, nil
}

func (m Model) keySummary(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if msg.String() == "esc" {
		return m.enterSettings()
	}
	return m, nil
}

func (m Model) viewSummary() string {
	return m.frame("Export", "Export is not implemented yet.", simpleKeys("esc", "back"))
}
