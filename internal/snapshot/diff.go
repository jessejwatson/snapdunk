package snapshot

import "sort"

// Mode selects what counts as a change.
type Mode int

const (
	// NewOnly reports only paths that did not exist before.
	NewOnly Mode = iota
	// NewAndModified also reports paths whose content/metadata changed.
	NewAndModified
)

func (m Mode) String() string {
	if m == NewAndModified {
		return "New & modified"
	}
	return "New files only"
}

// Kind classifies a change.
type Kind int

const (
	Unchanged Kind = iota
	New
	Modified
	Deleted
)

func (k Kind) String() string {
	switch k {
	case New:
		return "new"
	case Modified:
		return "modified"
	case Deleted:
		return "deleted"
	}
	return "unchanged"
}

// Change is one entry in a diff. For deletions Entry is the old state.
type Change struct {
	Kind  Kind
	Entry Entry
}

// Diff compares two snapshots. Deletions are always reported (informational).
// In NewAndModified mode a non-directory counts as modified when its type,
// size, mtime, inode or symlink target changed, or — when both snapshots
// were taken with checksums — when its hash changed. Directory mtime churn
// is ignored because it changes whenever a child does.
func Diff(before, after *Snapshot, mode Mode) []Change {
	var out []Change
	for p, a := range after.Entries {
		b, ok := before.Entries[p]
		switch {
		case !ok:
			out = append(out, Change{Kind: New, Entry: a})
		case mode == NewAndModified && modified(b, a, before.Checksum && after.Checksum):
			out = append(out, Change{Kind: Modified, Entry: a})
		}
	}
	for p, b := range before.Entries {
		if _, ok := after.Entries[p]; !ok {
			out = append(out, Change{Kind: Deleted, Entry: b})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Entry.Path < out[j].Entry.Path })
	return out
}

func modified(b, a Entry, checksum bool) bool {
	if b.Mode.Type() != a.Mode.Type() {
		return true
	}
	if a.IsDir() {
		return false
	}
	if a.IsSymlink() {
		return a.Link != b.Link
	}
	if checksum && a.Hash != "" && b.Hash != "" {
		return a.Hash != b.Hash || a.Size != b.Size
	}
	return a.Size != b.Size || a.ModTime != b.ModTime || (a.Inode != 0 && a.Inode != b.Inode)
}
