// Package tree turns a snapshot diff into an editable tree: include/exclude
// with cascading, filtering, manual additions and permission edits.
package tree

import (
	"path/filepath"
	"sort"
	"strings"

	"github.com/jessejwatson/snapdunk/internal/snapshot"
)

// Node is one path in the tree. Nodes that only exist to connect a change to
// the filesystem root ("context" nodes) have HasEntry == false.
type Node struct {
	Name string
	Path string // absolute install path
	// Source is the live path to copy from when it differs from Path (e.g.
	// "Build from .app"). Empty means Path.
	Source   string
	Kind     snapshot.Kind // New / Modified / Deleted, or Unchanged for context & manual nodes
	Manual   bool          // added by hand; directories are copied recursively
	Entry    snapshot.Entry
	HasEntry bool
	Included bool
	Expanded bool
	Perm     *PermEdit
	// Virtual nodes are display-only groupings (the "User home (~)" node).
	Virtual bool

	Parent   *Node
	Children []*Node

	home *homeInfo // root only; see SetHomeBases
}

// SourcePath returns where the payload for this node is read from.
func (n *Node) SourcePath() string {
	if n.Source != "" {
		return n.Source
	}
	return n.Path
}

// IsDir reports whether the node is a directory (context nodes are dirs).
func (n *Node) IsDir() bool { return !n.HasEntry || n.Entry.IsDir() }

// Selectable reports whether the node itself can be included in a payload.
func (n *Node) Selectable() bool { return n.HasEntry && n.Kind != snapshot.Deleted }

// NewRoot returns an empty tree rooted at "/".
func NewRoot() *Node { return &Node{Name: "/", Path: "/", Expanded: true} }

// Build creates a tree from diff changes. Paths matched by noise start unticked;
// deletions are shown but can never be included.
func Build(changes []snapshot.Change, noise *snapshot.Matcher) *Node {
	root := NewRoot()
	for _, c := range changes {
		n := root.ensure(c.Entry.Path)
		n.Kind = c.Kind
		n.Entry = c.Entry
		n.HasEntry = true
		n.Included = c.Kind != snapshot.Deleted && !noise.Match(c.Entry.Path)
		n.Expanded = false
	}
	return root
}

// ensure returns the node for path, creating context ancestors as needed.
func (n *Node) ensure(path string) *Node {
	path = filepath.Clean(path)
	if path == n.Path {
		return n
	}
	cur := n
	for _, part := range strings.Split(strings.TrimPrefix(path, "/"), "/") {
		if part == "" {
			continue
		}
		child := cur.child(part)
		if child == nil {
			child = &Node{Name: part, Path: filepath.Join(cur.Path, part), Parent: cur, Expanded: true}
			cur.insert(child)
		}
		cur = child
	}
	return cur
}

func (n *Node) child(name string) *Node {
	i := sort.Search(len(n.Children), func(i int) bool { return n.Children[i].Name >= name })
	if i < len(n.Children) && n.Children[i].Name == name {
		return n.Children[i]
	}
	return nil
}

func (n *Node) insert(c *Node) {
	i := sort.Search(len(n.Children), func(i int) bool { return n.Children[i].Name >= c.Name })
	n.Children = append(n.Children, nil)
	copy(n.Children[i+1:], n.Children[i:])
	n.Children[i] = c
}

// Find returns the node at path or nil.
func (n *Node) Find(path string) *Node {
	path = filepath.Clean(path)
	if path == n.Path {
		return n
	}
	cur := n
	for _, part := range strings.Split(strings.TrimPrefix(path, "/"), "/") {
		if part == "" {
			continue
		}
		if cur = cur.child(part); cur == nil {
			return nil
		}
	}
	return cur
}

// Walk visits n and its descendants depth-first in path order. Returning
// false from fn skips the node's children.
func (n *Node) Walk(fn func(*Node) bool) {
	if !fn(n) {
		return
	}
	for _, c := range n.Children {
		c.Walk(fn)
	}
}

// Check is the tri-state selection of a subtree.
type Check int

const (
	None Check = iota
	Partial
	All
)

// State reports how much of the selectable content under n is included.
// A subtree with nothing selectable reports None.
func (n *Node) State() Check {
	var in, out int
	n.Walk(func(x *Node) bool {
		if x.Selectable() {
			if x.Included {
				in++
			} else {
				out++
			}
		}
		return true
	})
	switch {
	case in == 0:
		return None
	case out == 0:
		return All
	}
	return Partial
}

// SetIncluded sets the inclusion of n and every selectable descendant.
func (n *Node) SetIncluded(v bool) {
	n.Walk(func(x *Node) bool {
		if x.Selectable() {
			x.Included = v
		}
		return true
	})
}

// Toggle flips n's subtree: anything less than fully included becomes fully
// included, a fully included subtree becomes excluded.
func (n *Node) Toggle() {
	n.SetIncluded(n.State() != All)
}

// AddManual adds (or re-includes) a live path chosen by the user. source may
// differ from path (e.g. a .app placed under /Applications).
func (n *Node) AddManual(path, source string, e snapshot.Entry) *Node {
	x := n.ensure(path)
	if !x.HasEntry || x.Kind == snapshot.Deleted {
		x.Kind = snapshot.Unchanged
	}
	x.Manual = true
	x.HasEntry = true
	x.Entry = e
	if source != "" && source != path {
		x.Source = source
	}
	x.Included = true
	x.Expanded = false
	return x
}

// Row is a visible line in the tree view.
type Row struct {
	Node  *Node
	Depth int
}

// View controls which rows are visible.
type View struct {
	Filter       string // case-insensitive substring of the path
	SelectedOnly bool
}

// Rows flattens the visible tree (excluding the "/" root itself). With a
// filter, matching nodes and their ancestors are shown regardless of
// expansion, and a matching folder shows its whole subtree.
func (n *Node) Rows(v View) []Row {
	var out []Row
	f := strings.ToLower(v.Filter)
	var visit func(children []*Node, depth int, parentMatched bool)
	visit = func(children []*Node, depth int, parentMatched bool) {
		for _, c := range children {
			if n.hidden(c) {
				continue
			}
			matched := parentMatched || (f != "" && strings.Contains(strings.ToLower(c.Path), f))
			if v.SelectedOnly && c.State() == None {
				continue
			}
			if f != "" && !matched && !c.anyMatch(f) {
				continue
			}
			out = append(out, Row{Node: c, Depth: depth})
			if c.Expanded || (f != "" && !parentMatched) {
				visit(c.Children, depth+1, matched)
			}
		}
	}
	top := n.Children
	if g := n.UserHomeGroup(); g != nil {
		top = append([]*Node{g}, top...)
	}
	visit(top, 0, false)
	return out
}

func (n *Node) anyMatch(f string) bool {
	for _, c := range n.Children {
		if strings.Contains(strings.ToLower(c.Path), f) || c.anyMatch(f) {
			return true
		}
	}
	return false
}

// SetExpanded expands or collapses n and all descendants.
func (n *Node) SetExpanded(v bool) {
	n.Walk(func(x *Node) bool {
		if len(x.Children) > 0 {
			x.Expanded = v
		}
		return true
	})
	n.Expanded = true
	if n.Parent != nil {
		n.Expanded = v
	}
}

// Selected returns the included nodes that make up the payload, in path
// order. Descendants of a manually added (recursively copied) folder are
// omitted because the folder copy already covers them.
func (n *Node) Selected() []*Node {
	var out []*Node
	n.Walk(func(x *Node) bool {
		if x.Selectable() && x.Included {
			out = append(out, x)
			if x.Manual && x.Entry.IsDir() {
				return false
			}
		}
		return true
	})
	return out
}

// Counts summarises the tree for display.
type Counts struct{ New, Modified, Deleted, Manual, Included int }

// Count tallies node kinds and inclusions.
func (n *Node) Count() Counts {
	var c Counts
	n.Walk(func(x *Node) bool {
		if !x.HasEntry {
			return true
		}
		switch {
		case x.Manual:
			c.Manual++
		case x.Kind == snapshot.New:
			c.New++
		case x.Kind == snapshot.Modified:
			c.Modified++
		case x.Kind == snapshot.Deleted:
			c.Deleted++
		}
		if x.Selectable() && x.Included {
			c.Included++
		}
		return true
	})
	return c
}
