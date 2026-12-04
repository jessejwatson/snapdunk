// Package tui implements the snapdunk full-screen terminal interface.
package tui

import (
	"strings"

	"github.com/charmbracelet/bubbles/help"
	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/jessejwatson/snapdunk/internal/build"
	"github.com/jessejwatson/snapdunk/internal/config"
	"github.com/jessejwatson/snapdunk/internal/project"
	"github.com/jessejwatson/snapdunk/internal/snapshot"
	"github.com/jessejwatson/snapdunk/internal/version"
)

// Options configure the TUI from command-line flags and the config file.
type Options struct {
	Config config.Config
	// Roots to scan. Already "~"-expanded.
	Roots []string
	// RootOverride is true when --root was given (no root privileges needed).
	RootOverride bool
	// Preflight, if set, probes privacy-protected folders before the first
	// snapshot (macOS; see privacy.Preflight). Skipped with --root.
	Preflight func() []snapshot.Denial
}

type screen int

const (
	scrRootWarn screen = iota
	scrWelcome
	scrName
	scrMode
	scrScanning
	scrReady
	scrDiff
	scrPerms
	scrSettings
	scrSummary
	scrOpen
	scrApp
	scrPrivacy
)

// Model is the root Bubble Tea model.
type Model struct {
	opts          Options
	width, height int
	help          help.Model
	scr           screen

	menu int // cursor on list screens

	name     textinput.Model
	mode     snapshot.Mode
	checksum bool

	scan    scanner
	phase   int // 1 = baseline, 2 = after install
	before  *snapshot.Snapshot
	after   *snapshot.Snapshot
	changes []snapshot.Change
	tv      treeState
	perm    permState
	set     settingsState
	pkg     build.Settings
	ex      exportState
	proj    *project.Project
	open    openState
	appIn   textinput.Model
	priv    privacyState

	preflightDone bool // the privacy preflight ran (or was waved through)

	flash string // one-line status message
	err   error
}

// New returns the initial model.
func New(opts Options) Model {
	ti := textinput.New()
	ti.Placeholder = "MyApp"
	ti.CharLimit = 64
	m := Model{
		opts:     opts,
		help:     help.New(),
		scr:      scrWelcome,
		name:     ti,
		mode:     snapshot.NewAndModified,
		checksum: opts.Config.Checksum,
	}
	m.flash = opts.Config.Notice
	if !opts.RootOverride && !config.IsRoot() {
		m.scr = scrRootWarn
	}
	return m
}

func (m Model) Init() tea.Cmd { return nil }

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.help.Width = msg.Width
		return m, nil
	case exportDoneMsg:
		return m.onExportDone(msg)
	case spinner.TickMsg:
		if m.scr == scrSummary && m.ex.running {
			var cmd tea.Cmd
			m.ex.spin, cmd = m.ex.spin.Update(msg)
			return m, cmd
		}
		if m.scr == scrScanning {
			var cmd tea.Cmd
			m.scan, cmd = m.scan.update(msg)
			return m, cmd
		}
		return m, nil
	case scanDoneMsg:
		return m.onScanDone(msg)
	case editorDoneMsg:
		if msg.err != nil {
			m.set.err = "editor: " + msg.err.Error()
		} else {
			m.flash = "Saved " + msg.name
		}
		return m, m.set.focusInput()
	case tea.KeyMsg:
		if msg.String() == "ctrl+c" {
			m.scan.stop()
			if m.ex.cancel != nil {
				m.ex.cancel()
			}
			return m, tea.Quit
		}
		m.flash = ""
		return m.handleKey(msg)
	}
	return m.updateInputs(msg)
}

func (m Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch m.scr {
	case scrRootWarn:
		return m.keyRootWarn(msg)
	case scrWelcome:
		return m.keyWelcome(msg)
	case scrName:
		return m.keyName(msg)
	case scrMode:
		return m.keyMode(msg)
	case scrScanning:
		if msg.String() == "esc" {
			m.scan.stop()
		}
		return m, nil
	case scrReady:
		return m.keyReady(msg)
	case scrDiff:
		return m.keyDiff(msg)
	case scrPerms:
		return m.keyPerms(msg)
	case scrSettings:
		return m.keySettings(msg)
	case scrSummary:
		return m.keySummary(msg)
	case scrOpen:
		return m.keyOpen(msg)
	case scrApp:
		return m.keyApp(msg)
	case scrPrivacy:
		return m.keyPrivacy(msg)
	}
	return m, nil
}

// updateInputs forwards non-key messages (cursor blink etc.) to focused inputs.
func (m Model) updateInputs(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	switch {
	case m.scr == scrName:
		m.name, cmd = m.name.Update(msg)
	case m.scr == scrDiff && m.tv.input != inputNone:
		m.tv.ti, cmd = m.tv.ti.Update(msg)
	case m.scr == scrSettings && m.set.focus < len(m.set.inputs):
		m.set.inputs[m.set.focus], cmd = m.set.inputs[m.set.focus].Update(msg)
	case m.scr == scrApp:
		m.appIn, cmd = m.appIn.Update(msg)
	case m.scr == scrPerms:
		m.perm.owner, cmd = m.perm.owner.Update(msg)
	}
	return m, cmd
}

func (m Model) View() string {
	switch m.scr {
	case scrRootWarn:
		return m.viewRootWarn()
	case scrWelcome:
		return m.viewWelcome()
	case scrName:
		return m.viewName()
	case scrMode:
		return m.viewMode()
	case scrScanning:
		return m.frame("Scanning", m.scan.view(), simpleKeys("esc", "cancel"))
	case scrReady:
		return m.viewReady()
	case scrDiff:
		return m.viewDiff()
	case scrPerms:
		return m.viewPerms()
	case scrSettings:
		return m.viewSettings()
	case scrSummary:
		return m.viewSummary()
	case scrOpen:
		return m.viewOpen()
	case scrApp:
		return m.viewApp()
	case scrPrivacy:
		return m.viewPrivacy()
	}
	return ""
}

// helpKeys adapts a flat binding list to help.KeyMap.
type helpKeys []key.Binding

func (h helpKeys) ShortHelp() []key.Binding { return h }

// FullHelp splits the bindings into columns of three for narrow terminals.
func (h helpKeys) FullHelp() [][]key.Binding {
	var cols [][]key.Binding
	for i := 0; i < len(h); i += 3 {
		cols = append(cols, h[i:min(i+3, len(h))])
	}
	return cols
}

// simpleKeys builds help entries from key/description pairs.
func simpleKeys(pairs ...string) helpKeys {
	var out helpKeys
	for i := 0; i+1 < len(pairs); i += 2 {
		out = append(out, key.NewBinding(key.WithKeys(pairs[i]), key.WithHelp(pairs[i], pairs[i+1])))
	}
	return out
}

// bodyHeight is the number of lines available between header and footer
// (the footer wraps to three lines on narrow terminals).
func (m Model) bodyHeight() int {
	foot := 1
	if m.width < 150 {
		foot = 3
	}
	return max(m.height-2-foot, 5)
}

// frame wraps body with the coloured header and the key-help footer, padding
// the body so the footer sits on the last line of the terminal.
func (m Model) frame(title, body string, km help.KeyMap) string {
	w := max(m.width, 40)
	left := headerStyle.Render("snapdunk " + version.Version)
	right := headerInfo.Render(title)
	if m.proj != nil {
		right = headerInfo.Render("▣ "+m.proj.Name) + right
	}
	if m.opts.RootOverride {
		right = headerInfo.Render("--root") + right
	} else if config.IsRoot() {
		right = headerInfo.Render("root") + right
	}
	gap := w - lipgloss.Width(left) - lipgloss.Width(right)
	header := left + headerFill.Render(strings.Repeat(" ", max(gap, 0))) + right

	hm := m.help
	hm.Width = 0 // measure untruncated
	foot := hm.View(km)
	if lipgloss.Width(foot) > w-2 {
		hm.ShowAll = true
		foot = hm.View(km)
	}
	if m.flash != "" {
		foot = warnStyle.Render(m.flash) + "  " + foot
	}
	footer := footerStyle.Render(foot)
	body = lipgloss.NewStyle().Padding(1, 2, 0, 2).Render(body)
	bodyH := m.height - lipgloss.Height(header) - lipgloss.Height(footer)
	if h := lipgloss.Height(body); bodyH > h {
		body += strings.Repeat("\n", bodyH-h)
	} else if h > bodyH && bodyH > 0 {
		// Never push the header off screen: clip the body to the space left.
		body = strings.Join(strings.Split(body, "\n")[:bodyH], "\n")
	}
	return lipgloss.JoinVertical(lipgloss.Left, header, body, footer)
}

// menuView renders a vertical list with a highlighted cursor row.
func menuView(items []string, cur int) string {
	var b strings.Builder
	for i, it := range items {
		if i == cur {
			b.WriteString(cursorStyle.Render(" ▸ " + it + " "))
		} else {
			b.WriteString("   " + it)
		}
		b.WriteString("\n")
	}
	return b.String()
}

// moveCursor applies up/down keys to a cursor within [0,n).
func moveCursor(k string, cur, n int) int {
	switch k {
	case "up", "k":
		if cur > 0 {
			cur--
		}
	case "down", "j":
		if cur < n-1 {
			cur++
		}
	}
	return cur
}
