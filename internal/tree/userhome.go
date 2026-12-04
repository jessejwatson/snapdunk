package tree

import (
	"path/filepath"
	"sort"
	"strings"
)

// UserHomeLabel is the display name of the virtual user-home group.
const UserHomeLabel = "👤 User home (~)"

// homeInfo is root-only state for user-home grouping.
type homeInfo struct {
	bases []string       // "" for the live system, plus --root dirs
	homes map[*Node]bool // /Users/<name> nodes being grouped
	group *Node          // the virtual "User home (~)" node
}

// IsUserName reports whether a /Users/<name> entry is a real user's home
// folder: not Shared, Guest, or a dot-file such as .localized.
func IsUserName(name string) bool {
	return name != "" && name != "Shared" && name != "Guest" && !strings.HasPrefix(name, ".")
}

// SetHomeBases enables user-home grouping. Each base is a filesystem prefix
// under which "/Users/<name>" counts as a home: "" for the live system, and
// the scan root for --root trial runs (so <root>/Users/<name>/... is
// treated as that user's home). Call RefreshHomes after structural changes.
func (n *Node) SetHomeBases(bases []string) {
	if len(bases) == 0 {
		bases = []string{""}
	}
	n.home = &homeInfo{
		bases: bases,
		group: &Node{Name: UserHomeLabel, Path: "~", Virtual: true, Expanded: true, Parent: n},
	}
	n.RefreshHomes()
}

// RefreshHomes recomputes which nodes are user homes and the virtual group's
// children (the homes' contents, shown relative to ~). Idempotent.
func (n *Node) RefreshHomes() {
	h := n.home
	if h == nil {
		return
	}
	h.homes = map[*Node]bool{}
	h.group.Children = nil
	for _, b := range h.bases {
		users := n.Find(filepath.Join("/", b, "Users"))
		if users == nil {
			continue
		}
		for _, c := range users.Children {
			if IsUserName(c.Name) && c.IsDir() && len(c.Children) > 0 {
				h.homes[c] = true
				h.group.Children = append(h.group.Children, c.Children...)
			}
		}
	}
	sort.SliceStable(h.group.Children, func(i, j int) bool {
		return h.group.Children[i].Name < h.group.Children[j].Name
	})
}

// UserHomeGroup returns the virtual group node, or nil when there is no
// user-home content.
func (n *Node) UserHomeGroup() *Node {
	if n.home == nil || len(n.home.group.Children) == 0 {
		return nil
	}
	return n.home.group
}

// HomeCount is the number of distinct user homes with content.
func (n *Node) HomeCount() int {
	if n.home == nil {
		return 0
	}
	return len(n.home.homes)
}

// IsHome reports whether x is a grouped /Users/<name> folder.
func (n *Node) IsHome(x *Node) bool { return n.home != nil && n.home.homes[x] }

// UserHomeOf reports whether x lies inside a grouped user home, returning the
// home folder node and x's path relative to it ("" for the home itself).
func (n *Node) UserHomeOf(x *Node) (home *Node, rel string, ok bool) {
	if n.home == nil {
		return nil, "", false
	}
	for y := x; y != nil; y = y.Parent {
		if n.home.homes[y] {
			r, _ := filepath.Rel(y.Path, x.Path)
			if r == "." {
				r = ""
			}
			return y, filepath.ToSlash(r), true
		}
	}
	return nil, "", false
}

// hidden reports whether x is hidden from the normal tree because its
// content is shown under the virtual group: the home folders themselves, and
// context folders (like /Users) whose children are all hidden.
func (n *Node) hidden(x *Node) bool {
	if n.home == nil {
		return false
	}
	if n.home.homes[x] {
		return true
	}
	if x.HasEntry || len(x.Children) == 0 {
		return false
	}
	for _, c := range x.Children {
		if !n.hidden(c) {
			return false
		}
	}
	return true
}
