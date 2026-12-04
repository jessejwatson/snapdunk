package tui

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/jessejwatson/snapdunk/internal/build"
	"github.com/jessejwatson/snapdunk/internal/config"
)

const (
	sfName = iota
	sfIdent
	sfVersion
	sfSign
	sfOutput
	sfFormat
	sfPayloadFree
	sfHomeConsole // user-home targets; only shown when the plan has user-home items
	sfHomeDefer
	sfHomeExisting
	sfHomeTemplate
	sfPre
	sfPost
	sfCount
)

type settingsState struct {
	focus      int
	inputs     [5]textinput.Model // name, identifier, version, signing identity, output dir
	identTyped bool               // user edited identifier; stop auto-deriving it
	hasHome    bool               // plan has files in user home folders
	err        string
}

func (m Model) enterSettings() (tea.Model, tea.Cmd) {
	s := &m.set
	labels := []string{"MyApp", "com.example.myapp", "1.0", "Developer ID Installer: Name (TEAMID) — blank = unsigned", "~/Desktop"}
	vals := []string{m.pkg.Name, m.pkg.Identifier, m.pkg.Version, m.pkg.SigningIdentity, m.pkg.OutputDir}
	for i := range s.inputs {
		ti := newInput(labels[i], 256)
		ti.Width = 48
		ti.SetValue(vals[i])
		s.inputs[i] = ti
	}
	s.identTyped = m.pkg.Identifier != build.DefaultIdentifier(m.pkg.Name)
	s.hasHome = m.tv.root != nil && build.PlanFromTree(m.tv.root).HasUserHome()
	if !s.hasHome && isHomeField(s.focus) {
		s.focus = sfPre
	}
	s.err = ""
	m.scr = scrSettings
	return m, s.focusInput()
}

func (s *settingsState) focusInput() tea.Cmd {
	for i := range s.inputs {
		s.inputs[i].Blur()
	}
	if s.focus < len(s.inputs) {
		return s.inputs[s.focus].Focus()
	}
	return nil
}

// sync copies the input values back into the package settings.
func (m *Model) syncSettings() {
	s := &m.set
	m.pkg.Name = strings.TrimSpace(s.inputs[sfName].Value())
	m.pkg.Identifier = strings.TrimSpace(s.inputs[sfIdent].Value())
	m.pkg.Version = strings.TrimSpace(s.inputs[sfVersion].Value())
	m.pkg.SigningIdentity = strings.TrimSpace(s.inputs[sfSign].Value())
	m.pkg.OutputDir = config.ExpandHome(strings.TrimSpace(s.inputs[sfOutput].Value()))
}

type editorDoneMsg struct {
	name string
	err  error
}

// editScript opens the script in $VISUAL/$EDITOR (default vi), creating it
// from a template first.
func (m Model) editScript(name string) (tea.Model, tea.Cmd) {
	dir := m.pkg.ScriptsDir
	if err := config.MkdirAllOwned(dir); err != nil {
		m.set.err = err.Error()
		return m, nil
	}
	p := filepath.Join(dir, name)
	if _, err := os.Stat(p); os.IsNotExist(err) {
		if err := os.WriteFile(p, []byte(build.ScriptTemplate(name)), 0o755); err != nil {
			m.set.err = err.Error()
			return m, nil
		}
		config.ChownToInvoker(p)
	}
	editor := os.Getenv("VISUAL")
	if editor == "" {
		editor = os.Getenv("EDITOR")
	}
	if editor == "" {
		editor = "vi"
	}
	argv := append(strings.Fields(editor), p)
	cmd := exec.Command(argv[0], argv[1:]...)
	return m, tea.ExecProcess(cmd, func(err error) tea.Msg { return editorDoneMsg{name: name, err: err} })
}

func (m Model) keySettings(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	s := &m.set
	s.err = ""
	k := msg.String()
	switch k {
	case "esc":
		m.syncSettings()
		m.saveProject()
		m.scr = scrDiff
		return m, nil
	case "tab", "down":
		s.move(1)
		return m, s.focusInput()
	case "shift+tab", "up":
		s.move(sfCount - 1)
		return m, s.focusInput()
	case "ctrl+n":
		return m.settingsNext()
	}
	switch s.focus {
	case sfFormat:
		switch k {
		case " ", "right", "l", "left", "h":
			i := 0
			for j, f := range build.Formats {
				if f == m.pkg.Format {
					i = j
				}
			}
			d := 1
			if k == "left" || k == "h" {
				d = len(build.Formats) - 1
			}
			m.pkg.Format = build.Formats[(i+d)%len(build.Formats)]
		case "enter":
			return m.settingsNext()
		}
		return m, nil
	case sfPayloadFree:
		switch k {
		case " ":
			m.pkg.PayloadFree = !m.pkg.PayloadFree
			if m.pkg.PayloadFree {
				m.pkg.Format = build.FormatPKG
			}
		case "enter":
			return m.settingsNext()
		}
		return m, nil
	case sfHomeConsole, sfHomeExisting, sfHomeTemplate:
		switch k {
		case " ", "x":
			t := toggleHome(m.pkg.HomeTargets(), s.focus)
			m.pkg.UserHome = &t
		case "enter":
			return m.settingsNext()
		}
		return m, nil
	case sfPre, sfPost:
		switch k {
		case "enter", " ", "e":
			return m.editScript(build.ScriptNames[s.focus-sfPre])
		case "ctrl+d", "delete":
			os.Remove(filepath.Join(m.pkg.ScriptsDir, build.ScriptNames[s.focus-sfPre]))
			m.flash = "Removed " + build.ScriptNames[s.focus-sfPre]
		}
		return m, nil
	}
	if k == "enter" {
		return m.settingsNext()
	}
	var cmd tea.Cmd
	s.inputs[s.focus], cmd = s.inputs[s.focus].Update(msg)
	switch s.focus {
	case sfIdent:
		s.identTyped = true
	case sfName:
		if !s.identTyped {
			s.inputs[sfIdent].SetValue(build.DefaultIdentifier(s.inputs[sfName].Value()))
		}
	}
	return m, cmd
}

// settingsNext validates and moves on to the export summary.
func (m Model) settingsNext() (tea.Model, tea.Cmd) {
	m.syncSettings()
	m.saveProject()
	if err := m.pkg.Validate(); err != nil {
		m.set.err = err.Error()
		return m, nil
	}
	return m.enterSummary()
}

func (m Model) viewSettings() string {
	s := &m.set
	var b strings.Builder
	b.WriteString(titleStyle.Render("Package settings") + "\n\n")
	label := func(i int, txt string) string {
		txt = padRight(txt, 28)
		if s.focus == i {
			return cursorStyle.Render(" " + txt + " ")
		}
		return " " + txt + " "
	}
	names := []string{"Name", "Identifier", "Version", "Signing identity", "Output folder"}
	for i, n := range names {
		b.WriteString(label(i, n) + " " + s.inputs[i].View() + "\n")
	}
	var fmts []string
	for _, f := range build.Formats {
		if f == m.pkg.Format {
			fmts = append(fmts, okStyle.Render("‹"+string(f)+"›"))
		} else {
			fmts = append(fmts, dimStyle.Render(" "+string(f)+" "))
		}
	}
	b.WriteString(label(sfFormat, "Export as") + " " + strings.Join(fmts, " ") + "\n")
	cb := "[ ]"
	if m.pkg.PayloadFree {
		cb = okStyle.Render("[x]")
	}
	b.WriteString(label(sfPayloadFree, "Scripts only") + " " + cb + dimStyle.Render(" payload-free package (no files installed)") + "\n\n")
	if s.hasHome {
		b.WriteString(" " + titleStyle.Render("User home files") + dimStyle.Render(" — where files from ~ go when the .pkg installs") + "\n")
		t := m.pkg.HomeTargets()
		check := func(on bool) string {
			if on {
				return okStyle.Render("[x]")
			}
			return "[ ]"
		}
		b.WriteString(label(sfHomeConsole, build.LabelConsole) + " " + check(t.Console) + dimStyle.Render(" whoever is logged in at install time") + "\n")
		if t.Console {
			b.WriteString(label(sfHomeDefer, "  └ Defer") + " " + check(t.Defer) + dimStyle.Render(" "+build.LabelDefer) + "\n")
		} else {
			b.WriteString(label(sfHomeDefer, "  └ Defer") + " " + dimStyle.Render("[-] only with "+build.LabelConsole) + "\n")
		}
		b.WriteString(label(sfHomeExisting, build.LabelExisting) + " " + check(t.Existing) + dimStyle.Render(" every local user account (Fill existing users)") + "\n")
		b.WriteString(label(sfHomeTemplate, build.LabelTemplate) + " " + check(t.Template) + dimStyle.Render(" accounts created later (Fill user template)") + "\n")
		b.WriteString(dimStyle.Render(" "+build.LabelConsole+" and "+build.LabelExisting+" are mutually exclusive. The .dmg keeps /Users/<name>/ paths.") + "\n\n")
	}

	scripts := m.pkg.Scripts()
	for i, n := range build.ScriptNames {
		state := dimStyle.Render("none — enter to create in $EDITOR")
		if _, ok := scripts[n]; ok {
			state = okStyle.Render("✓ set") + dimStyle.Render(" — enter to edit, ctrl+d to remove")
		}
		b.WriteString(label(sfPre+i, strings.ToUpper(n[:1])+n[1:]) + " " + state + "\n")
	}
	if m.pkg.SigningIdentity == "" {
		b.WriteString("\n" + dimStyle.Render("Signing: none (package will be unsigned). Notarisation is not supported yet."))
	} else {
		b.WriteString("\n" + dimStyle.Render("Signing with productsign. Notarisation is not supported yet."))
	}
	if s.err != "" {
		b.WriteString("\n\n" + errStyle.Render(s.err))
	}
	return m.frame("Settings", b.String(), simpleKeys(
		"tab/↑↓", "field", "←→/space", "change", "enter", "continue / edit script", "esc", "back to tree"))
}

func padRight(s string, n int) string {
	w := len([]rune(s))
	if w >= n {
		return s
	}
	return s + strings.Repeat(" ", n-w)
}

func isHomeField(f int) bool { return f >= sfHomeConsole && f <= sfHomeTemplate }

// move steps the focus by d (mod sfCount), skipping the user-home fields
// when they are hidden.
func (s *settingsState) move(d int) {
	for {
		s.focus = (s.focus + d) % sfCount
		if s.hasHome || !isHomeField(s.focus) {
			return
		}
	}
}

// toggleHome flips one user-home target. "Current user" and "Existing
// users" are mutually exclusive: turning one on turns the other off.
func toggleHome(t build.UserHomeTargets, field int) build.UserHomeTargets {
	switch field {
	case sfHomeConsole:
		t.Console = !t.Console
		if t.Console {
			t.Existing = false
		} else {
			t.Defer = false
		}
	case sfHomeDefer:
		if t.Console { // only meaningful with the current user
			t.Defer = !t.Defer
		}
	case sfHomeExisting:
		t.Existing = !t.Existing
		if t.Existing {
			t.Console, t.Defer = false, false
		}
	case sfHomeTemplate:
		t.Template = !t.Template
	}
	return t
}
