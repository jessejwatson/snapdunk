package build

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/jessejwatson/snapdunk/internal/tree"
)

// Item is one payload entry.
type Item struct {
	Src       string // live path read from
	Dest      string // absolute install path (mirrored under the stage root)
	IsDir     bool
	Recursive bool // copy the whole directory (app bundles, manual adds)
	Perm      tree.Effective
	// PermDeep applies Perm to everything inside a recursively copied folder,
	// because a recursive permission edit covers items that have no node.
	PermDeep bool
	// PermOnly items are not copied (an enclosing bundle already was); only
	// their permission edits are applied to the staged copy.
	PermOnly bool

	// UserHome marks items inside a user's home folder (/Users/<name>/…).
	// UserRel is the path relative to that home ("" for the home itself)
	// and HomePath the live home folder.
	UserHome bool
	UserRel  string
	HomePath string
	// MetaSrcRoot/MetaDestRoot map staged ancestor folders of a remapped
	// item back to live folders, so their modes are copied correctly.
	MetaSrcRoot, MetaDestRoot string
}

// Plan is the ordered payload (parents before children).
type Plan struct {
	Items []Item
	// Notes are informational warnings produced while planning.
	Notes []string
}

// isBundle reports whether n is an application bundle directory.
func isBundle(n *tree.Node) bool {
	return n.IsDir() && strings.HasSuffix(n.Name, ".app")
}

// outerBundle returns the outermost .app at or above n, or nil.
func outerBundle(n *tree.Node) *tree.Node {
	var b *tree.Node
	for x := n; x != nil; x = x.Parent {
		if isBundle(x) {
			b = x
		}
	}
	return b
}

func hasRecursivePerm(n *tree.Node) bool {
	for x := n; x != nil; x = x.Parent {
		if x.Perm != nil && x.Perm.Recursive {
			return true
		}
	}
	return false
}

// PlanFromTree collects the included nodes of a curated tree, in path order
// (parents before children).
//
// App bundles are packaged whole: if anything inside a .app is selected, the
// entire bundle is copied from disk, because a bundle missing its
// Info.plist or executable is invalid (pkgbuild rejects it, and Installer
// would leave a broken app). Permission edits on nodes inside the bundle are
// still applied, as PermOnly items after the bundle copy.
//
// Folders that are not payload items themselves but have included content
// (synthetic parent folders, or unticked folders with ticked children) are
// created during staging anyway; a permission edit on one becomes a PermOnly
// item so it is applied to the staged folder instead of being dropped.
func PlanFromTree(root *tree.Node) Plan {
	var p Plan
	root.Walk(func(n *tree.Node) bool {
		if n == root {
			return true
		}
		if isBundle(n) {
			if n.State() != tree.None {
				p.addBundle(n)
			}
			return false
		}
		switch {
		case n.Selectable() && n.Included:
			it := Item{
				Src:       n.SourcePath(),
				Dest:      n.Path,
				IsDir:     n.IsDir(),
				Recursive: n.Manual && n.IsDir(),
				Perm:      n.Resolve(),
			}
			if it.Recursive {
				it.PermDeep = hasRecursivePerm(n)
				p.Items = append(p.Items, it)
				return false // the folder copy covers everything below
			}
			p.Items = append(p.Items, it)
		case !n.Perm.Empty() && n.IsDir() && n.State() != tree.None:
			p.Items = append(p.Items, Item{
				Src:       n.SourcePath(),
				Dest:      n.Path,
				IsDir:     true,
				Recursive: n.Perm.Recursive,
				Perm:      n.Resolve(),
				PermDeep:  n.Perm.Recursive,
				PermOnly:  true,
			})
		}
		return true
	})
	markUserHome(root, &p)
	return p
}

// markUserHome flags items that live inside a grouped user home.
func markUserHome(root *tree.Node, p *Plan) {
	for i := range p.Items {
		it := &p.Items[i]
		n := root.Find(it.Dest)
		if n == nil {
			continue
		}
		if home, rel, ok := root.UserHomeOf(n); ok {
			it.UserHome, it.UserRel, it.HomePath = true, rel, home.Path
		}
	}
}

func (p *Plan) addBundle(b *tree.Node) {
	p.Items = append(p.Items, Item{
		Src:       b.SourcePath(),
		Dest:      b.Path,
		IsDir:     true,
		Recursive: true,
		Perm:      b.Resolve(),
		PermDeep:  hasRecursivePerm(b),
	})
	unticked := 0
	for _, c := range b.Children {
		c.Walk(func(x *tree.Node) bool {
			if x.Selectable() && !x.Included {
				unticked++
			}
			if x.Perm != nil && !x.Perm.Empty() {
				p.Items = append(p.Items, Item{
					Src:       x.SourcePath(),
					Dest:      x.Path,
					IsDir:     x.IsDir(),
					Recursive: x.IsDir() && x.Perm.Recursive,
					Perm:      x.Resolve(),
					PermDeep:  x.IsDir() && x.Perm.Recursive,
					PermOnly:  true,
				})
			}
			return true
		})
	}
	if unticked > 0 {
		p.Notes = append(p.Notes, fmt.Sprintf(
			"%s is packaged whole (app bundles can't be split), so %d unticked item(s) inside it are included.", b.Name, unticked))
	}
}

// Summary describes what an export will contain.
type Summary struct {
	Files, Dirs, Symlinks int
	Bytes                 int64
	Warnings              []string
	// Info lines are neutral notes, e.g. where user-home files will go.
	Info []string
	// UserHomeFiles counts files inside user home folders.
	UserHomeFiles int
}

// Summarize stats the live sources of the plan.
func Summarize(p Plan, s Settings, isRoot bool) Summary {
	var sum Summary
	var missing []string
	inHome := false
	add := func(info fs.FileInfo) {
		switch {
		case info.Mode()&fs.ModeSymlink != 0:
			sum.Symlinks++
		case info.IsDir():
			sum.Dirs++
		default:
			sum.Files++
			sum.Bytes += info.Size()
			if inHome {
				sum.UserHomeFiles++
			}
		}
	}
	ownerEdits := false
	for _, it := range p.Items {
		if it.Perm.Owner != "" || it.Perm.Group != "" {
			ownerEdits = true
		}
		if it.PermOnly {
			continue // counted with its bundle
		}
		inHome = it.UserHome && it.UserRel != ""
		info, err := os.Lstat(it.Src)
		if err != nil {
			missing = append(missing, it.Src)
			continue
		}
		if it.Recursive && info.IsDir() {
			filepath.WalkDir(it.Src, func(_ string, d fs.DirEntry, err error) error {
				if err == nil {
					if fi, err := d.Info(); err == nil {
						add(fi)
					}
				}
				return nil
			})
			continue
		}
		add(info)
	}
	w := &sum.Warnings
	*w = append(*w, p.Notes...)
	if s.PayloadFree {
		*w = append(*w, "Payload-free: only the scripts are packaged; the selected files are ignored.")
	} else if len(p.Items) == 0 {
		*w = append(*w, "Nothing is selected — the package would be empty.")
	}
	if p.HasUserHome() && !s.PayloadFree {
		t := s.HomeTargets()
		files := fmt.Sprintf("%d file(s) in user home folders", sum.UserHomeFiles)
		if s.Format.WantsPKG() {
			sum.Info = append(sum.Info, fmt.Sprintf("%s → %s (.pkg postinstall)", files, t.Label()))
			if !t.Existing && !t.Console && !t.Template {
				*w = append(*w, "No user home target is selected: user files will be installed to the staging folder only.")
			}
			if t.Console {
				note := ConsoleUserNote
				if !t.Template {
					note += ConsoleUserHint
				}
				sum.Info = append(sum.Info, note)
			}
			sum.Info = append(sum.Info, NotTransactionalNote)
		}
		if s.Format.WantsDMG() {
			sum.Info = append(sum.Info, files+" stay at /Users/<name>/… in the .dmg. In Jamf, tick 'Fill existing users' / 'Fill user templates' on this package.")
		}
	}
	if len(missing) > 0 {
		*w = append(*w, fmt.Sprintf("%d item(s) no longer exist on disk and will be skipped, e.g. %s", len(missing), missing[0]))
	}
	if !isRoot && !s.PayloadFree {
		if ownerEdits {
			*w = append(*w, "Owner/group edits need sudo; without it they are skipped.")
		}
		*w = append(*w, "Not running as root: unreadable files fail to stage and the package uses pkgbuild's recommended ownership (root:wheel).")
	}
	if s.SigningIdentity == "" && s.Format.WantsPKG() {
		*w = append(*w, "The package is unsigned. Distribute it through an MDM, or add a signing identity.")
	}
	return sum
}
