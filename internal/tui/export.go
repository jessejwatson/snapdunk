package tui

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/jessejwatson/snapdunk/internal/build"
	"github.com/jessejwatson/snapdunk/internal/config"
)

// exportState tracks the summary → exporting → done screens.
type exportState struct {
	plan    build.Plan
	summary build.Summary
	spin    spinner.Model
	log     *logBuf
	cancel  context.CancelFunc
	running bool
	result  build.Result
	err     error
	done    bool
	errOff  int // scroll offset of the wrapped error text
}

// logBuf is appended to by the export goroutine and read by View.
type logBuf struct {
	mu    sync.Mutex
	lines []string
}

func (l *logBuf) add(s string) {
	l.mu.Lock()
	l.lines = append(l.lines, s)
	l.mu.Unlock()
}

func (l *logBuf) tail(n int) []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.lines) <= n {
		return append([]string(nil), l.lines...)
	}
	return append([]string(nil), l.lines[len(l.lines)-n:]...)
}

type exportDoneMsg struct {
	res build.Result
	err error
}

func (m Model) enterSummary() (tea.Model, tea.Cmd) {
	plan := build.PlanFromTree(m.tv.root)
	m.ex = exportState{plan: plan, summary: build.Summarize(plan, m.pkg, config.IsRoot())}
	m.scr = scrSummary
	return m, nil
}

func (m Model) keySummary(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	e := &m.ex
	switch {
	case e.running:
		if msg.String() == "esc" && e.cancel != nil {
			e.cancel()
		}
		return m, nil
	case e.done:
		switch msg.String() {
		case "up", "k":
			e.errOff = max(e.errOff-1, 0)
		case "down", "j":
			e.errOff++
		case "pgup":
			e.errOff = max(e.errOff-m.bodyHeight()/2, 0)
		case "pgdown", " ":
			e.errOff += m.bodyHeight() / 2
		case "q":
			return m.quit()
		case "esc", "b":
			m.scr = scrDiff
		case "enter", "s":
			return m.enterSettings()
		}
		if e.err != nil {
			maxOff := len(m.wrapLines(e.err.Error())) - max(m.bodyHeight()-5, 3)
			e.errOff = max(min(e.errOff, maxOff), 0)
		}
		return m, nil
	}
	switch msg.String() {
	case "esc":
		return m.enterSettings()
	case "enter":
		return m.startExport()
	case "q":
		return m.quit()
	}
	return m, nil
}

func (m Model) startExport() (tea.Model, tea.Cmd) {
	ctx, cancel := context.WithCancel(context.Background())
	e := &m.ex
	e.cancel = cancel
	e.running = true
	e.log = &logBuf{}
	e.spin = spinner.New()
	e.spin.Spinner = spinner.Dot
	e.spin.Style = titleStyle
	log := e.log
	x := build.Exporter{Runner: build.ExecRunner{}, IsRoot: config.IsRoot(), Log: log.add}
	plan, settings := e.plan, m.pkg
	run := func() tea.Msg {
		res, err := x.Export(ctx, plan, settings)
		return exportDoneMsg{res: res, err: err}
	}
	return m, tea.Batch(run, e.spin.Tick)
}

func (m Model) onExportDone(msg exportDoneMsg) (tea.Model, tea.Cmd) {
	m.ex.running, m.ex.done = false, true
	m.ex.result, m.ex.err = msg.res, msg.err
	return m, nil
}

func (m Model) viewSummary() string {
	e := &m.ex
	var b strings.Builder
	pkgOut, dmgOut := build.OutputPaths(m.pkg)
	switch {
	case e.running:
		b.WriteString(e.spin.View() + " " + titleStyle.Render("Exporting…") + "\n\n")
		h := max(m.bodyHeight()-4, 3)
		var lines []string
		for _, l := range e.log.tail(h) {
			lines = append(lines, m.wrapLines(l)...)
		}
		if len(lines) > h {
			lines = lines[len(lines)-h:]
		}
		b.WriteString(dimStyle.Render(strings.Join(lines, "\n")))
		return m.frame("Exporting", b.String(), simpleKeys("esc", "cancel"))
	case e.done && e.err != nil:
		// Log path first so it is always visible; the full error is wrapped
		// (never cut at the terminal edge) and scrollable.
		b.WriteString(errStyle.Render("✗ Export failed") + "\n")
		if e.result.LogPath != "" {
			b.WriteString("Full build log: " + titleStyle.Render(e.result.LogPath) + "\n")
		}
		b.WriteString("\n")
		lines := m.wrapLines(e.err.Error())
		h := max(m.bodyHeight()-5, 3)
		e.errOff = max(min(e.errOff, len(lines)-h), 0)
		end := min(e.errOff+h, len(lines))
		b.WriteString(strings.Join(lines[e.errOff:end], "\n"))
		keys := simpleKeys("enter", "settings", "esc", "back to tree", "q", "quit")
		if len(lines) > h {
			b.WriteString("\n" + dimStyle.Render(fmt.Sprintf("— lines %d–%d of %d —", e.errOff+1, end, len(lines))))
			keys = append(simpleKeys("↑↓/pgup/pgdn", "scroll"), keys...)
		}
		return m.frame("Export failed", b.String(), keys)
	case e.done:
		b.WriteString(okStyle.Render("✓ Export complete") + "\n\n")
		for _, o := range e.result.Outputs {
			b.WriteString("   " + titleStyle.Render(o) + "\n")
		}
		if e.result.LogPath != "" {
			b.WriteString("\n" + dimStyle.Render("Build log: "+e.result.LogPath) + "\n")
		}
		if len(e.result.Warnings) > 0 {
			b.WriteString("\n" + warnStyle.Render("Warnings:") + "\n")
			for _, w := range e.result.Warnings {
				b.WriteString(m.wrap("  • ", w))
			}
		}
		return m.frame("Done", b.String(), simpleKeys("enter", "settings", "esc", "back to tree", "q", "quit"))
	}

	s := e.summary
	b.WriteString(titleStyle.Render("Ready to export") + "\n\n")
	row := func(k, v string) { fmt.Fprintf(&b, "   %-14s %s\n", k, v) }
	row("Package", fmt.Sprintf("%s %s  (%s)", m.pkg.Name, m.pkg.Version, m.pkg.Identifier))
	if m.pkg.PayloadFree {
		row("Payload", "none (scripts only)")
	} else {
		row("Payload", fmt.Sprintf("%d files, %d folders, %d symlinks — %s", s.Files, s.Dirs, s.Symlinks, humanSize(s.Bytes)))
	}
	var scripts []string
	for _, n := range build.ScriptNames {
		if _, ok := m.pkg.Scripts()[n]; ok {
			scripts = append(scripts, n)
		}
	}
	if e.plan.HasUserHome() && m.pkg.Format.WantsPKG() && !m.pkg.PayloadFree {
		scripts = append(scripts, "generated user-home preinstall/postinstall")
	}
	if len(scripts) == 0 {
		scripts = []string{"none"}
	}
	row("Scripts", strings.Join(scripts, ", "))
	sign := m.pkg.SigningIdentity
	if sign == "" {
		sign = "unsigned"
	}
	row("Signing", sign)
	if pkgOut != "" {
		row("Output", pkgOut)
	}
	if dmgOut != "" {
		row("Output", dmgOut)
	}
	if len(s.Info) > 0 {
		b.WriteString("\n" + titleStyle.Render("User home files") + "\n")
		for _, l := range s.Info {
			b.WriteString(m.wrap("  • ", l))
		}
	}
	if len(s.Warnings) > 0 {
		b.WriteString("\n" + warnStyle.Render("Warnings") + "\n")
		for _, w := range s.Warnings {
			b.WriteString(m.wrap("  ⚠ ", w))
		}
	}
	return m.frame("Summary", b.String(), simpleKeys("enter", "export", "esc", "back to settings", "q", "quit"))
}

// wrap renders a bullet with a hanging indent that fits the terminal.
func (m Model) wrap(bullet, text string) string {
	w := max(m.width-6-len([]rune(bullet)), 20)
	body := lipgloss.NewStyle().Width(w).Render(text)
	pad := strings.Repeat(" ", len([]rune(bullet)))
	lines := strings.Split(body, "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " ")
		if i == 0 {
			lines[i] = bullet + lines[i]
		} else {
			lines[i] = pad + lines[i]
		}
	}
	return strings.Join(lines, "\n") + "\n"
}

// wrapLines wraps text to the body width, hard-breaking long paths, so tool
// output is never cut off at the terminal edge.
func (m Model) wrapLines(text string) []string {
	w := max(m.width-6, 20)
	var out []string
	for _, l := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
		for len([]rune(l)) > w {
			r := []rune(l)
			out = append(out, string(r[:w]))
			l = string(r[w:])
		}
		out = append(out, l)
	}
	return out
}
