package tui

import "github.com/charmbracelet/lipgloss"

var (
	colAccent = lipgloss.Color("#7D56F4")
	colNew    = lipgloss.Color("#04B575")
	colMod    = lipgloss.Color("#F2B134")
	colDel    = lipgloss.Color("#E8465B")
	colDim    = lipgloss.Color("#767676")
	colText   = lipgloss.Color("#FAFAFA")

	headerStyle = lipgloss.NewStyle().Bold(true).Foreground(colText).Background(colAccent).Padding(0, 1)
	headerInfo  = lipgloss.NewStyle().Foreground(colText).Background(lipgloss.Color("#5A3FC0")).Padding(0, 1)
	headerFill  = lipgloss.NewStyle().Background(lipgloss.Color("#5A3FC0"))
	footerStyle = lipgloss.NewStyle().Foreground(colDim).Padding(0, 1)
	titleStyle  = lipgloss.NewStyle().Bold(true).Foreground(colAccent)
	dimStyle    = lipgloss.NewStyle().Foreground(colDim)
	warnStyle   = lipgloss.NewStyle().Bold(true).Foreground(colMod)
	errStyle    = lipgloss.NewStyle().Bold(true).Foreground(colDel)
	okStyle     = lipgloss.NewStyle().Bold(true).Foreground(colNew)
	cursorStyle = lipgloss.NewStyle().Bold(true).Foreground(colText).Background(lipgloss.Color("#3C3C5A"))
	boxStyle    = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(colAccent).Padding(1, 2)

	badgeNew    = lipgloss.NewStyle().Bold(true).Foreground(colNew).Render("NEW")
	badgeMod    = lipgloss.NewStyle().Bold(true).Foreground(colMod).Render("MOD")
	badgeDel    = lipgloss.NewStyle().Bold(true).Foreground(colDel).Render("DEL")
	badgeManual = lipgloss.NewStyle().Bold(true).Foreground(colAccent).Render("ADD")
)
