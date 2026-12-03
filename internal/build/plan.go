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
	Recursive bool // copy the whole directory (manual adds, Build-from-.app)
	Perm      tree.Effective
	// PermDeep applies Perm to everything inside a recursively copied folder,
	// because a recursive permission edit covers items that have no node.
	PermDeep bool
}

// Plan is the ordered payload (parents before children).
type Plan struct {
	Items []Item
}

// PlanFromTree collects the included nodes of a curated tree.
func PlanFromTree(root *tree.Node) Plan {
	var p Plan
	for _, n := range root.Selected() {
		it := Item{
			Src:       n.SourcePath(),
			Dest:      n.Path,
			IsDir:     n.IsDir(),
			Recursive: n.Manual && n.IsDir(),
			Perm:      n.Resolve(),
		}
		if it.Recursive {
			for x := n; x != nil; x = x.Parent {
				if x.Perm != nil && x.Perm.Recursive {
					it.PermDeep = true
					break
				}
			}
		}
		p.Items = append(p.Items, it)
	}
	return p
}

// Summary describes what an export will contain.
type Summary struct {
	Files, Dirs, Symlinks int
	Bytes                 int64
	Warnings              []string
}

// Summarize stats the live sources of the plan.
func Summarize(p Plan, s Settings, isRoot bool) Summary {
	var sum Summary
	var missing, users []string
	add := func(info fs.FileInfo) {
		switch {
		case info.Mode()&fs.ModeSymlink != 0:
			sum.Symlinks++
		case info.IsDir():
			sum.Dirs++
		default:
			sum.Files++
			sum.Bytes += info.Size()
		}
	}
	ownerEdits := false
	for _, it := range p.Items {
		if it.Perm.Owner != "" || it.Perm.Group != "" {
			ownerEdits = true
		}
		if strings.HasPrefix(it.Dest, "/Users/") {
			users = append(users, it.Dest)
		}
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
	if s.PayloadFree {
		*w = append(*w, "Payload-free: only the scripts are packaged; the selected files are ignored.")
	} else if len(p.Items) == 0 {
		*w = append(*w, "Nothing is selected — the package would be empty.")
	}
	if len(users) > 0 && !s.PayloadFree {
		*w = append(*w, fmt.Sprintf("%d item(s) under /Users install into that exact home folder, e.g. %s. Consider a postinstall script for per-user files.", len(users), users[0]))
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
