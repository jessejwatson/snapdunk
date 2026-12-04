package tui

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/jessejwatson/snapdunk/internal/config"
	"github.com/jessejwatson/snapdunk/internal/snapshot"
	"github.com/jessejwatson/snapdunk/internal/tree"
)

type inputMode int

const (
	inputNone inputMode = iota
	inputFilter
	inputAdd
)

// treeState is the tree screen's view state.
type treeState struct {
	root   *tree.Node
	view   tree.View
	rows   []tree.Row
	cursor int
	offset int
	input  inputMode
	ti     textinput.Model
}

func (m Model) enterDiff() (tea.Model, tea.Cmd) {
	noise := snapshot.NewMatcher(config.ExpandPatterns(m.opts.Config.Noise, m.trialHomes()))
	return m.enterTree(tree.Build(m.changes, noise))
}

func (m Model) enterTree(root *tree.Node) (tea.Model, tea.Cmd) {
	ti := textinput.New()
	ti.CharLimit = 1024
	root.SetHomeBases(m.homeBases())
	m.tv = treeState{root: root, ti: ti}
	m.tv.refresh()
	m.scr = scrDiff
	return m, nil
}

// trialHomes are <root>/Users/* for --root runs, so "~/" exclusion and
// noise patterns also apply to a trial root's fake user homes.
func (m Model) trialHomes() []string {
	if !m.opts.RootOverride {
		return nil
	}
	return config.TrialHomes(snapshot.ResolveRoots(m.opts.Roots))
}

// homeBases are the prefixes under which /Users/<name> is a user home: the
// live system, plus each --root (so a trial root's Users/<name> counts).
func (m Model) homeBases() []string {
	bases := []string{""}
	if m.opts.RootOverride {
		bases = append(bases, snapshot.ResolveRoots(m.opts.Roots)...)
	}
	return bases
}

// refresh recomputes visible rows and keeps the cursor in range.
func (t *treeState) refresh() {
	var sel *tree.Node
	if t.cursor < len(t.rows) {
		sel = t.rows[t.cursor].Node
	}
	t.rows = t.root.Rows(t.view)
	t.cursor = min(t.cursor, max(len(t.rows)-1, 0))
	if sel != nil {
		for i, r := range t.rows {
			if r.Node == sel {
				t.cursor = i
				break
			}
		}
	}
}

func (t *treeState) current() *tree.Node {
	if t.cursor < len(t.rows) {
		return t.rows[t.cursor].Node
	}
	return nil
}

func (m Model) keyDiff(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	t := &m.tv
	if t.input != inputNone {
		return m.keyTreeInput(msg)
	}
	cur := t.current()
	switch msg.String() {
	case "q":
		return m.quit()
	case "w":
		m.saveProject()
		if m.flash == "" {
			m.flash = "Saved to " + m.proj.Dir
		}
	case "up", "k":
		t.cursor = max(t.cursor-1, 0)
	case "down", "j":
		t.cursor = min(t.cursor+1, max(len(t.rows)-1, 0))
	case "pgup", "ctrl+u":
		t.cursor = max(t.cursor-m.treeHeight(), 0)
	case "pgdown", "ctrl+d":
		t.cursor = min(t.cursor+m.treeHeight(), max(len(t.rows)-1, 0))
	case "home", "g":
		t.cursor = 0
	case "end", "G":
		t.cursor = max(len(t.rows)-1, 0)
	case "right", "l":
		if cur != nil && len(cur.Children) > 0 {
			if cur.Expanded && t.cursor+1 < len(t.rows) {
				t.cursor++
			}
			cur.Expanded = true
		}
	case "left", "h":
		if cur != nil {
			if cur.Expanded && len(cur.Children) > 0 {
				cur.Expanded = false
			} else if cur.Parent != nil && cur.Parent != t.root {
				target := cur.Parent
				if t.root.IsHome(target) {
					target = t.root.UserHomeGroup() // home folders are shown as "~"
				}
				for i, r := range t.rows {
					if r.Node == target {
						t.cursor = i
					}
				}
			}
		}
	case "enter":
		if cur != nil && len(cur.Children) > 0 {
			cur.Expanded = !cur.Expanded
		}
	case " ", "x":
		if cur != nil {
			cur.Toggle()
		}
	case "p":
		return m.enterPerms()
	case "n", "tab":
		return m.enterSettings()
	case "E":
		t.root.SetExpanded(true)
	case "C":
		t.root.SetExpanded(false)
	case "s":
		t.view.SelectedOnly = !t.view.SelectedOnly
	case "/":
		t.input = inputFilter
		t.ti.Placeholder = "filter by path…"
		t.ti.SetValue(t.view.Filter)
		t.refresh()
		return m, t.ti.Focus()
	case "a":
		t.input = inputAdd
		t.ti.Placeholder = "path to include, e.g. /Library/LaunchDaemons/com.vendor.plist"
		t.ti.SetValue("")
		return m, t.ti.Focus()
	case "esc":
		if t.view.Filter != "" {
			t.view.Filter = ""
		}
	}
	t.refresh()
	t.scroll(m.treeHeight())
	return m, nil
}

// scroll keeps the cursor inside the visible window of height h.
func (t *treeState) scroll(h int) {
	if t.cursor < t.offset {
		t.offset = t.cursor
	} else if t.cursor >= t.offset+h {
		t.offset = t.cursor - h + 1
	}
	t.offset = max(min(t.offset, len(t.rows)-h), 0)
}

func (m Model) keyTreeInput(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	t := &m.tv
	switch msg.String() {
	case "esc":
		if t.input == inputFilter {
			t.view.Filter = ""
		}
		t.input = inputNone
		t.ti.Blur()
		t.refresh()
		return m, nil
	case "enter":
		mode := t.input
		t.input = inputNone
		t.ti.Blur()
		if mode == inputAdd {
			m.addManual(strings.TrimSpace(t.ti.Value()))
		}
		t.refresh()
		return m, nil
	}
	var cmd tea.Cmd
	t.ti, cmd = t.ti.Update(msg)
	if t.input == inputFilter {
		t.view.Filter = t.ti.Value()
		t.cursor = 0
		t.refresh()
	}
	return m, cmd
}

func (m *Model) addManual(p string) {
	if p == "" {
		return
	}
	p = config.ExpandHome(p)
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	e, err := snapshot.StatEntry(p)
	if err != nil {
		m.flash = "Can't add: " + err.Error()
		return
	}
	n := m.tv.root.AddManual(p, "", e)
	for x := n.Parent; x != nil; x = x.Parent {
		x.Expanded = true
	}
	m.tv.root.RefreshHomes() // a path under /Users/<name> joins the ~ group
	m.tv.view.Filter = ""
	m.tv.refresh()
	for i, r := range m.tv.rows {
		if r.Node == n {
			m.tv.cursor = i
		}
	}
	m.flash = "Added " + p
}

func (m Model) treeHeight() int { return max(m.bodyHeight()-4, 3) }

func (m Model) viewDiff() string {
	t := &m.tv
	c := t.root.Count()
	var b strings.Builder
	fmt.Fprintf(&b, "%s %d  %s %d  %s %d  %s %d   %s",
		badgeNew, c.New, badgeMod, c.Modified, badgeDel, c.Deleted, badgeManual, c.Manual,
		okStyle.Render(fmt.Sprintf("%d selected", c.Included)))
	if t.view.SelectedOnly {
		b.WriteString("  " + warnStyle.Render("[selected only]"))
	}
	b.WriteString("\n")
	switch {
	case t.input != inputNone:
		label := "Filter: "
		if t.input == inputAdd {
			label = "Add path: "
		}
		b.WriteString(titleStyle.Render(label) + t.ti.View())
	case t.view.Filter != "":
		b.WriteString(dimStyle.Render("Filter: ") + t.view.Filter + dimStyle.Render("  (esc clears)"))
	}
	b.WriteString("\n\n")

	h := m.treeHeight()
	t.scroll(h)
	if len(t.rows) == 0 {
		b.WriteString(dimStyle.Render("  Nothing to show. Press a to add a path manually."))
	}
	w := max(m.width-6, 20)
	for i := t.offset; i < len(t.rows) && i < t.offset+h; i++ {
		open := i+1 < len(t.rows) && t.rows[i+1].Depth > t.rows[i].Depth
		line := t.renderRow(t.rows[i], w, open)
		if i == t.cursor {
			line = cursorStyle.Render(lipgloss.NewStyle().Width(w).Render(t.plainRow(t.rows[i], w, open)))
		}
		b.WriteString(line + "\n")
	}
	return m.frame("Changes", b.String(), simpleKeys(
		"↑↓/jk", "move", "←→/hl", "fold", "space", "include", "/", "filter",
		"s", "selected only", "a", "add path", "p", "permissions", "n", "next: settings", "w", "save", "E/C", "expand/collapse all", "q", "quit"))
}

func checkbox(n *tree.Node) string {
	if n.Kind == snapshot.Deleted {
		return dimStyle.Render(" · ")
	}
	switch n.State() {
	case tree.All:
		return okStyle.Render("[x]")
	case tree.Partial:
		return warnStyle.Render("[-]")
	}
	return "[ ]"
}

func nodeBadge(n *tree.Node) string {
	switch {
	case n.Manual:
		return badgeManual
	case !n.HasEntry:
		return "   "
	}
	return badge(n.Kind)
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

// arrow shows ▾ when the node's children are on screen (open), which a
// filter can force even for collapsed folders.
func arrow(n *tree.Node, open bool) string {
	if len(n.Children) == 0 {
		return "  "
	}
	if open {
		return "▾ "
	}
	return "▸ "
}

func (t *treeState) rowText(r tree.Row) (name, meta string) {
	n := r.Node
	name = n.Name
	if n.Virtual {
		return name, "  → each target user's home (see package settings)"
	}
	if n.IsDir() {
		name += "/"
	}
	if t.root.HomeCount() > 1 && n.Parent != nil && t.root.IsHome(n.Parent) {
		meta += "  (from " + n.Parent.Name + ")"
	}
	if n.HasEntry && n.Entry.IsSymlink() {
		name += " → " + n.Entry.Link
	}
	if n.Source != "" {
		meta += "  ← " + n.Source
	}
	if n.HasEntry && !n.IsDir() {
		meta += "  " + humanSize(n.Entry.Size)
	}
	if n.Perm != nil && !n.Perm.Empty() {
		meta += "  ✎ " + n.Perm.String()
	}
	return name, meta
}

func (t *treeState) renderRow(r tree.Row, w int, open bool) string {
	n := r.Node
	name, meta := t.rowText(r)
	indent := strings.Repeat("  ", r.Depth)
	if n.Kind == snapshot.Deleted {
		name = lipgloss.NewStyle().Foreground(colDel).Strikethrough(true).Render(name)
	} else if n.IsDir() {
		name = lipgloss.NewStyle().Bold(true).Render(name)
	}
	line := checkbox(n) + " " + nodeBadge(n) + " " + indent + arrow(n, open) + name + dimStyle.Render(meta)
	return truncate(line, w)
}

// plainRow renders the cursor row as plain text so the highlight
// background spans the whole line uniformly.
func (t *treeState) plainRow(r tree.Row, w int, open bool) string {
	n := r.Node
	name, meta := t.rowText(r)
	cb := "[ ]"
	if n.Kind == snapshot.Deleted {
		cb = " · "
	} else {
		switch n.State() {
		case tree.All:
			cb = "[x]"
		case tree.Partial:
			cb = "[-]"
		}
	}
	bd := "   "
	switch {
	case n.Manual:
		bd = "ADD"
	case n.HasEntry && n.Kind == snapshot.New:
		bd = "NEW"
	case n.HasEntry && n.Kind == snapshot.Modified:
		bd = "MOD"
	case n.HasEntry && n.Kind == snapshot.Deleted:
		bd = "DEL"
	}
	s := cb + " " + bd + " " + strings.Repeat("  ", r.Depth) + arrow(n, open) + name + meta
	if lipgloss.Width(s) > w {
		s = string([]rune(s)[:max(w-1, 1)]) + "…"
	}
	return s
}

func truncate(s string, w int) string {
	if lipgloss.Width(s) <= w {
		return s
	}
	return lipgloss.NewStyle().MaxWidth(w).Render(s)
}

func humanSize(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for x := n / unit; x >= unit; x /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}
