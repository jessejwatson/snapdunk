package tree

import (
	"fmt"
	"io/fs"
	"strconv"
	"strings"

	"github.com/jessejwatson/snapdunk/internal/snapshot"
)

// PermEdit is a permission change requested for a node's staged payload
// copy. It is never applied to the live system.
type PermEdit struct {
	Owner           string `yaml:"owner,omitempty"` // user name or numeric uid; empty = unchanged
	Group           string `yaml:"group,omitempty"` // group name or numeric gid; empty = unchanged
	Mode            uint32 `yaml:"mode,omitempty"`  // permission bits incl. setuid/setgid/sticky
	SetMode         bool   `yaml:"set_mode,omitempty"`
	Recursive       bool   `yaml:"recursive,omitempty"` // folders: also apply to enclosed items
	StripQuarantine bool   `yaml:"strip_quarantine,omitempty"`
}

// Empty reports whether the edit changes nothing.
func (p *PermEdit) Empty() bool {
	return p == nil || (p.Owner == "" && p.Group == "" && !p.SetMode && !p.StripQuarantine)
}

func (p *PermEdit) String() string {
	var parts []string
	if p.Owner != "" || p.Group != "" {
		parts = append(parts, orDash(p.Owner)+":"+orDash(p.Group))
	}
	if p.SetMode {
		parts = append(parts, FormatMode(p.Mode))
	}
	if p.StripQuarantine {
		parts = append(parts, "-quarantine")
	}
	if p.Recursive {
		parts = append(parts, "(recursive)")
	}
	return strings.Join(parts, " ")
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// Effective is the permission outcome for one node after inheritance.
type Effective struct {
	Owner, Group    string
	Mode            uint32
	SetMode         bool
	StripQuarantine bool
}

// Empty reports whether nothing needs applying.
func (e Effective) Empty() bool {
	return e.Owner == "" && e.Group == "" && !e.SetMode && !e.StripQuarantine
}

// Resolve computes the permissions that apply to n: recursive edits on
// ancestors are applied outermost first, then n's own edit overrides them
// field by field. Fields left empty in an edit do not override.
func (n *Node) Resolve() Effective {
	var chain []*Node
	for x := n.Parent; x != nil; x = x.Parent {
		chain = append(chain, x)
	}
	var e Effective
	for i := len(chain) - 1; i >= 0; i-- {
		if p := chain[i].Perm; p != nil && p.Recursive {
			e.merge(p)
		}
	}
	if n.Perm != nil {
		e.merge(n.Perm)
	}
	return e
}

func (e *Effective) merge(p *PermEdit) {
	if p.Owner != "" {
		e.Owner = p.Owner
	}
	if p.Group != "" {
		e.Group = p.Group
	}
	if p.SetMode {
		e.Mode, e.SetMode = p.Mode, true
	}
	if p.StripQuarantine {
		e.StripQuarantine = true
	}
}

// ParseMode parses an octal mode such as "755" or "0644" or "4755".
func ParseMode(s string) (uint32, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, fmt.Errorf("empty mode")
	}
	v, err := strconv.ParseUint(s, 8, 32)
	if err != nil || v > 0o7777 {
		return 0, fmt.Errorf("mode must be octal 000–7777")
	}
	return uint32(v), nil
}

// FormatMode renders mode bits as 4-digit octal.
func FormatMode(m uint32) string { return fmt.Sprintf("%04o", m&0o7777) }

// RWX renders the low 9 bits like ls: rwxr-xr-x.
func RWX(m uint32) string {
	return fs.FileMode(m & 0o777).String()[1:]
}

// UnixMode extracts permission + special bits from an fs.FileMode.
func UnixMode(m fs.FileMode) uint32 {
	v := uint32(m.Perm())
	if m&fs.ModeSetuid != 0 {
		v |= 0o4000
	}
	if m&fs.ModeSetgid != 0 {
		v |= 0o2000
	}
	if m&fs.ModeSticky != 0 {
		v |= 0o1000
	}
	return v
}

// EditReason returns "" when n's permissions can be edited, or a sentence
// saying why not. Any node with something included at or below it is
// editable, including synthetic parent folders (context nodes) that only
// exist because a descendant changed: the edit applies to the staged folder.
func (n *Node) EditReason() string {
	switch {
	case n == nil:
		return "Nothing is selected."
	case n.Virtual:
		return "“" + n.Name + "” is a virtual group; edit the files and folders inside it."
	case n.Kind == snapshot.Deleted:
		return n.Name + " was deleted after the first snapshot; deleted items are never packaged."
	case n.State() == None:
		return "Nothing in " + n.Name + " is included, so it won't be packaged. Tick it with space first."
	}
	return ""
}
