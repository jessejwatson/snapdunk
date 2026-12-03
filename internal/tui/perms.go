package tui

import (
	"fmt"
	"io/fs"
	"os/user"
	"strconv"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/jessejwatson/snapdunk/internal/snapshot"
	"github.com/jessejwatson/snapdunk/internal/tree"
)

// Field indices on the permissions screen.
const (
	pfOwner      = 0
	pfGroup      = 1
	pfMode       = 2
	pfBits       = 3 // 9 rwx toggles: pfBits+0 = user r … pfBits+8 = other x
	pfRecursive  = pfBits + 9
	pfQuarantine = pfRecursive + 1
	pfCount      = pfQuarantine + 1
)

type permState struct {
	node      *tree.Node
	live      snapshot.Entry // current on-disk metadata, for defaults and display
	focus     int
	owner     textinput.Model
	group     textinput.Model
	mode      textinput.Model
	bits      uint32
	modeDirty bool
	recursive bool
	quar      bool
	err       string
}

func newInput(ph string, limit int) textinput.Model {
	ti := textinput.New()
	ti.Placeholder = ph
	ti.CharLimit = limit
	ti.Width = 24
	return ti
}

func lookupUser(uid uint32) string {
	if u, err := user.LookupId(strconv.Itoa(int(uid))); err == nil {
		return u.Username
	}
	return strconv.Itoa(int(uid))
}

func lookupGroup(gid uint32) string {
	if g, err := user.LookupGroupId(strconv.Itoa(int(gid))); err == nil {
		return g.Name
	}
	return strconv.Itoa(int(gid))
}

func (m Model) enterPerms() (tea.Model, tea.Cmd) {
	n := m.tv.current()
	if why := n.EditReason(); why != "" {
		m.flash = why
		return m, nil
	}
	live := liveEntry(n)
	p := permState{node: n, live: live,
		owner: newInput(lookupUser(live.UID), 64),
		group: newInput(lookupGroup(live.GID), 64),
		mode:  newInput("", 4),
		bits:  tree.UnixMode(live.Mode),
	}
	if e := n.Perm; e != nil {
		p.owner.SetValue(e.Owner)
		p.group.SetValue(e.Group)
		if e.SetMode {
			p.bits, p.modeDirty = e.Mode, true
		}
		p.recursive, p.quar = e.Recursive, e.StripQuarantine
	}
	p.mode.SetValue(tree.FormatMode(p.bits))
	m.perm = p
	m.scr = scrPerms
	return m, m.perm.owner.Focus()
}

func (p *permState) focusInput() tea.Cmd {
	p.owner.Blur()
	p.group.Blur()
	p.mode.Blur()
	switch p.focus {
	case pfOwner:
		return p.owner.Focus()
	case pfGroup:
		return p.group.Focus()
	case pfMode:
		return p.mode.Focus()
	}
	return nil
}

func (p *permState) skip(dir int) {
	for {
		p.focus = (p.focus + dir + pfCount) % pfCount
		if p.focus != pfRecursive || p.node.IsDir() {
			return
		}
	}
}

func (m Model) keyPerms(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	p := &m.perm
	p.err = ""
	k := msg.String()
	switch k {
	case "esc":
		m.scr = scrDiff
		return m, nil
	case "enter":
		if err := m.savePerms(); err != nil {
			p.err = err.Error()
			return m, nil
		}
		m.scr = scrDiff
		return m, nil
	case "ctrl+r":
		p.node.Perm = nil
		m.flash = "Permission edits cleared"
		m.scr = scrDiff
		return m, nil
	case "tab":
		p.skip(1)
		return m, p.focusInput()
	case "shift+tab":
		p.skip(-1)
		return m, p.focusInput()
	}
	inBits := p.focus >= pfBits && p.focus < pfBits+9
	if !inBits && (k == "down" || k == "up") {
		if k == "down" {
			p.skip(1)
		} else if p.focus == pfRecursive || (p.focus == pfQuarantine && !p.node.IsDir()) {
			p.focus = pfBits + 6 // bottom-left of the grid
		} else {
			p.skip(-1)
		}
		return m, p.focusInput()
	}
	if inBits {
		switch k {
		case "down", "j":
			if p.focus+3 < pfBits+9 {
				p.focus += 3
			} else {
				p.focus = pfRecursive
				if !p.node.IsDir() {
					p.focus = pfQuarantine
				}
			}
		case "up", "k":
			if p.focus-3 >= pfBits {
				p.focus -= 3
			} else {
				p.focus = pfMode
				return m, p.focusInput()
			}
		case "left", "h":
			if p.focus > pfBits {
				p.focus--
			}
		case "right", "l":
			if p.focus < pfBits+8 {
				p.focus++
			}
		case " ", "x":
			p.bits ^= 1 << (8 - uint(p.focus-pfBits))
			p.modeDirty = true
			p.mode.SetValue(tree.FormatMode(p.bits))
		}
		return m, nil
	}
	if k == " " && p.focus == pfRecursive {
		p.recursive = !p.recursive
		return m, nil
	}
	if k == " " && p.focus == pfQuarantine {
		p.quar = !p.quar
		return m, nil
	}
	var cmd tea.Cmd
	switch p.focus {
	case pfOwner:
		p.owner, cmd = p.owner.Update(msg)
	case pfGroup:
		p.group, cmd = p.group.Update(msg)
	case pfMode:
		p.mode, cmd = p.mode.Update(msg)
		if v, err := tree.ParseMode(p.mode.Value()); err == nil {
			p.bits = v
			p.modeDirty = true
		}
	}
	return m, cmd
}

func (m *Model) savePerms() error {
	p := &m.perm
	mode, err := tree.ParseMode(p.mode.Value())
	if err != nil {
		return err
	}
	for _, name := range []string{p.owner.Value(), p.group.Value()} {
		if strings.ContainsAny(name, ": \t") {
			return fmt.Errorf("owner/group must not contain spaces or ':'")
		}
	}
	e := &tree.PermEdit{
		Owner:           strings.TrimSpace(p.owner.Value()),
		Group:           strings.TrimSpace(p.group.Value()),
		Mode:            mode,
		SetMode:         p.modeDirty || mode != tree.UnixMode(p.live.Mode),
		Recursive:       p.recursive && p.node.IsDir(),
		StripQuarantine: p.quar,
	}
	if e.Empty() {
		p.node.Perm = nil
	} else {
		p.node.Perm = e
		m.flash = "Permissions set on " + p.node.Name + " (applied to the staged copy only)"
	}
	return nil
}

func (m Model) viewPerms() string {
	p := &m.perm
	n := p.node
	var b strings.Builder
	b.WriteString(titleStyle.Render("Permissions: ") + n.Path + "\n")
	b.WriteString(dimStyle.Render(fmt.Sprintf("Live: %s:%s %s %s — edits apply to the staged payload, never the live system",
		lookupUser(p.live.UID), lookupGroup(p.live.GID), tree.FormatMode(tree.UnixMode(p.live.Mode)),
		tree.RWX(tree.UnixMode(p.live.Mode)))) + "\n\n")

	label := func(i int, s string) string {
		if p.focus == i {
			return cursorStyle.Render(" " + s + " ")
		}
		return " " + s + " "
	}
	fmt.Fprintf(&b, "%s %s\n", label(pfOwner, "Owner"), p.owner.View())
	fmt.Fprintf(&b, "%s %s\n", label(pfGroup, "Group"), p.group.View())
	fmt.Fprintf(&b, "%s %s  %s\n\n", label(pfMode, "Mode "), p.mode.View(), dimStyle.Render(tree.RWX(p.bits)))

	b.WriteString("          r   w   x\n")
	for row, who := range []string{"user ", "group", "other"} {
		b.WriteString("   " + who + "  ")
		for col := 0; col < 3; col++ {
			i := row*3 + col
			on := p.bits&(1<<(8-uint(i))) != 0
			cell := "[ ]"
			if on {
				cell = okStyle.Render("[x]")
			}
			if p.focus == pfBits+i {
				cell = cursorStyle.Render(map[bool]string{true: "[x]", false: "[ ]"}[on])
			}
			b.WriteString(cell + " ")
		}
		b.WriteString("\n")
	}
	b.WriteString("\n")
	check := func(on bool) string {
		if on {
			return okStyle.Render("[x]")
		}
		return "[ ]"
	}
	if n.IsDir() {
		fmt.Fprintf(&b, "%s %s\n", check(p.recursive), label(pfRecursive, "Apply to enclosed items"))
	}
	fmt.Fprintf(&b, "%s %s\n", check(p.quar), label(pfQuarantine, "Strip com.apple.quarantine"))
	if _, _, ok := m.tv.root.UserHomeOf(n); ok {
		b.WriteString("\n" + warnStyle.Render("User home item: owner/group are ignored. Each copy is owned by its target user at install time; the mode still applies."))
	}
	b.WriteString("\n" + dimStyle.Render("Leave owner/group blank to keep them. Space toggles; type octal in Mode."))
	if p.err != "" {
		b.WriteString("\n\n" + errStyle.Render(p.err))
	}
	return m.frame("Permissions", b.String(), simpleKeys(
		"tab/↑↓", "field", "←→", "bit", "space", "toggle", "enter", "save", "ctrl+r", "reset", "esc", "cancel"))
}

// liveEntry returns the node's recorded metadata, or for synthetic parent
// folders (which have no snapshot entry) the folder's current on-disk state.
// If even that is unavailable it falls back to root:wheel 0755.
func liveEntry(n *tree.Node) snapshot.Entry {
	if n.HasEntry {
		return n.Entry
	}
	if e, err := snapshot.StatEntry(n.SourcePath()); err == nil {
		return e
	}
	return snapshot.Entry{Path: n.Path, Mode: fs.ModeDir | 0o755}
}
