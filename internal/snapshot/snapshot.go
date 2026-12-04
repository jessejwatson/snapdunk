// Package snapshot records filesystem state and computes the difference
// between two snapshots.
package snapshot

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"sync/atomic"
	"syscall"
	"time"
)

// Entry is the recorded state of one path. Symlinks are recorded, never followed.
type Entry struct {
	Path    string      `json:"p"`
	Mode    fs.FileMode `json:"m"`
	Size    int64       `json:"s"`
	ModTime int64       `json:"t"` // unix nanoseconds
	Inode   uint64      `json:"i,omitempty"`
	UID     uint32      `json:"u"`
	GID     uint32      `json:"g"`
	Link    string      `json:"l,omitempty"` // symlink target
	Hash    string      `json:"h,omitempty"` // sha256, regular files, checksum mode only
}

// IsDir reports whether the entry is a directory.
func (e Entry) IsDir() bool { return e.Mode.IsDir() }

// IsSymlink reports whether the entry is a symbolic link.
func (e Entry) IsSymlink() bool { return e.Mode&fs.ModeSymlink != 0 }

// Snapshot is a full scan of a set of roots.
type Snapshot struct {
	Roots    []string         `json:"roots"`
	Checksum bool             `json:"checksum"`
	TakenAt  time.Time        `json:"taken_at"`
	Entries  map[string]Entry `json:"entries"`
	Errors   []string         `json:"errors,omitempty"` // other read errors (first 200)
	// Denied lists every path that could not be read because of a permission
	// error. On macOS, EPERM usually means privacy protection (TCC: Full
	// Disk Access); EACCES means plain file permissions.
	Denied []Denial `json:"denied,omitempty"`
}

// Denial is one path the scan was not allowed to read.
type Denial struct {
	Path string `json:"p"`
	// TCC is true for EPERM ("Operation not permitted"), which on macOS is
	// privacy protection rather than file permissions.
	TCC bool `json:"tcc,omitempty"`
}

// Options control a scan.
type Options struct {
	Roots    []string
	Exclude  *Matcher
	Checksum bool
	// Progress, if non-nil, is incremented once per recorded entry. It is
	// read concurrently by the UI to draw a live count.
	Progress *atomic.Int64
}

// ResolveRoots cleans roots, resolves symlinked roots (/tmp → /private/tmp on
// macOS) and drops ones that do not exist or are nested in another root.
func ResolveRoots(roots []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, r := range roots {
		r = filepath.Clean(r)
		if !filepath.IsAbs(r) {
			if abs, err := filepath.Abs(r); err == nil {
				r = abs
			}
		}
		if real, err := filepath.EvalSymlinks(r); err == nil {
			r = real
		} else {
			continue
		}
		if !seen[r] {
			seen[r] = true
			out = append(out, r)
		}
	}
	sort.Strings(out)
	var dedup []string
	for _, r := range out {
		if len(dedup) > 0 && isUnder(r, dedup[len(dedup)-1]) {
			continue
		}
		dedup = append(dedup, r)
	}
	return dedup
}

func isUnder(p, dir string) bool {
	if dir == "/" {
		return true
	}
	return p == dir || (len(p) > len(dir) && p[:len(dir)] == dir && p[len(dir)] == '/')
}

// Scan walks the roots and records every non-excluded path. Roots are
// expected to be resolved already (see ResolveRoots). Unreadable directories
// are noted in Snapshot.Errors rather than aborting the scan.
func Scan(ctx context.Context, opt Options) (*Snapshot, error) {
	s := &Snapshot{
		Roots:    opt.Roots,
		Checksum: opt.Checksum,
		TakenAt:  time.Now(),
		Entries:  make(map[string]Entry, 1<<14),
	}
	for _, root := range opt.Roots {
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if cerr := ctx.Err(); cerr != nil {
				return cerr
			}
			if err != nil {
				s.noteErr(p, err)
				if d != nil && d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if p != root && opt.Exclude.MatchUnder(p, root) {
				if d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			info, err := d.Info() // Lstat semantics: symlinks are not followed
			if err != nil {
				s.noteErr(p, err)
				return nil
			}
			e := entryFromInfo(p, info)
			if e.IsSymlink() {
				e.Link, _ = os.Readlink(p)
			} else if opt.Checksum && info.Mode().IsRegular() {
				if h, err := hashFile(p); err == nil {
					e.Hash = h
				}
			}
			s.Entries[p] = e
			if opt.Progress != nil {
				opt.Progress.Add(1)
			}
			return nil
		})
		if err != nil && (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) {
			return nil, err
		}
	}
	return s, nil
}

func entryFromInfo(p string, info fs.FileInfo) Entry {
	e := Entry{
		Path:    p,
		Mode:    info.Mode(),
		Size:    info.Size(),
		ModTime: info.ModTime().UnixNano(),
	}
	e.Inode, e.UID, e.GID = statSys(info)
	if e.IsDir() {
		e.Size = 0 // directory sizes are filesystem noise
	}
	return e
}

// StatEntry records a single path (used for manually added items).
func StatEntry(p string) (Entry, error) {
	info, err := os.Lstat(p)
	if err != nil {
		return Entry{}, err
	}
	e := entryFromInfo(p, info)
	if e.IsSymlink() {
		e.Link, _ = os.Readlink(p)
	}
	return e, nil
}

func hashFile(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

const maxErrors = 200

func (s *Snapshot) noteErr(p string, err error) {
	if d, ok := DenialFor(p, err); ok {
		s.Denied = append(s.Denied, d)
		return
	}
	if len(s.Errors) < maxErrors {
		s.Errors = append(s.Errors, err.Error())
	}
}

// DenialFor classifies err for path p: ok is false unless it is a
// permission error (EPERM or EACCES).
func DenialFor(p string, err error) (Denial, bool) {
	if !errors.Is(err, fs.ErrPermission) {
		return Denial{}, false
	}
	return Denial{Path: p, TCC: errors.Is(err, syscall.EPERM)}, true
}
