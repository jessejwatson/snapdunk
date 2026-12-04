package build

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// Stager copies payload items into a staging root that mirrors absolute paths.
type Stager struct {
	Runner Runner
	// Log receives command lines and tool output (optional).
	Log func(string)
	// UseDitto copies with /usr/bin/ditto, which preserves extended
	// attributes, ACLs and resource forks. True on macOS.
	UseDitto bool
	// IsRoot enables ownership preservation and chown edits.
	IsRoot bool
	// Warn receives non-fatal problems.
	Warn func(string)
}

func (s Stager) logf(l string) {
	if s.Log != nil {
		s.Log(l)
	}
}

func (s Stager) warn(format string, a ...any) {
	if s.Warn != nil {
		s.Warn(fmt.Sprintf(format, a...))
	}
}

// StagePath maps an absolute install path into the staging root.
func StagePath(stageRoot, dest string) string {
	return filepath.Join(stageRoot, filepath.FromSlash(dest))
}

// Stage copies every plan item into stageRoot. Missing sources are skipped
// with a warning; other copy failures abort.
func (s Stager) Stage(ctx context.Context, p Plan, stageRoot string) error {
	for _, it := range p.Items {
		if err := ctx.Err(); err != nil {
			return err
		}
		if it.PermOnly {
			continue // already copied as part of an enclosing bundle
		}
		info, err := os.Lstat(it.Src)
		if err != nil {
			s.warn("skipped %s: %v", it.Src, err)
			continue
		}
		dst := StagePath(stageRoot, it.Dest)
		if err := s.ensureParents(stageRoot, it); err != nil {
			return err
		}
		switch {
		case info.IsDir() && !it.Recursive:
			if err := os.MkdirAll(dst, 0o755); err != nil {
				return err
			}
			s.copyMeta(info, dst)
		case s.UseDitto && !(info.Mode()&fs.ModeSymlink != 0):
			if err := runLogged(ctx, s.Runner, s.logf, "ditto", it.Src, dst); err != nil {
				return err
			}
		default:
			if err := s.copyTree(it.Src, dst); err != nil {
				return err
			}
		}
	}
	return nil
}

// ensureParents creates the staged ancestors of dest, copying each live
// ancestor's mode (and ownership when root) so pkgbuild records them correctly.
func (s Stager) ensureParents(stageRoot string, it Item) error {
	var chain []string
	for d := filepath.Dir(it.Dest); d != "/" && d != "." && d != ""; d = filepath.Dir(d) {
		chain = append(chain, d)
	}
	for i := len(chain) - 1; i >= 0; i-- {
		sd := StagePath(stageRoot, chain[i])
		if _, err := os.Lstat(sd); err == nil {
			continue
		}
		if err := os.Mkdir(sd, 0o755); err != nil && !os.IsExist(err) {
			return err
		}
		live := chain[i]
		// A remapped item (user-home files) takes its parents' modes from the
		// matching live folders, e.g. userhome/Library ← /Users/me/Library.
		if r := it.MetaDestRoot; r != "" && (live == r || strings.HasPrefix(live, r+"/")) {
			live = it.MetaSrcRoot + strings.TrimPrefix(live, r)
		}
		if info, err := os.Stat(live); err == nil {
			s.copyMeta(info, sd)
		}
	}
	return nil
}

func (s Stager) copyMeta(info fs.FileInfo, dst string) {
	if info.Mode()&fs.ModeSymlink == 0 {
		_ = os.Chmod(dst, goMode(info.Mode()))
	}
	if s.IsRoot {
		if st, ok := info.Sys().(*syscall.Stat_t); ok {
			_ = os.Lchown(dst, int(st.Uid), int(st.Gid))
		}
	}
	if info.Mode()&fs.ModeSymlink == 0 {
		_ = os.Chtimes(dst, info.ModTime(), info.ModTime())
	}
}

// copyTree is the portable fallback for ditto: regular files, directories
// and symlinks (recreated, never followed), preserving mode and mtime.
func (s Stager) copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		target := filepath.Join(dst, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case info.Mode()&fs.ModeSymlink != 0:
			link, err := os.Readlink(p)
			if err != nil {
				return err
			}
			os.Remove(target)
			if err := os.Symlink(link, target); err != nil {
				return err
			}
		case info.IsDir():
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case info.Mode().IsRegular():
			if err := copyFile(p, target, info.Mode()); err != nil {
				return err
			}
		default:
			s.warn("skipped special file %s", p)
			return nil
		}
		s.copyMeta(info, target)
		return nil
	})
}

func copyFile(src, dst string, mode fs.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode.Perm()|0o200)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// goMode converts permission + special bits to an os.FileMode for Chmod.
func goMode(m fs.FileMode) fs.FileMode {
	return m & (fs.ModePerm | fs.ModeSetuid | fs.ModeSetgid | fs.ModeSticky)
}

func unixToGoMode(v uint32) fs.FileMode {
	m := fs.FileMode(v & 0o777)
	if v&0o4000 != 0 {
		m |= fs.ModeSetuid
	}
	if v&0o2000 != 0 {
		m |= fs.ModeSetgid
	}
	if v&0o1000 != 0 {
		m |= fs.ModeSticky
	}
	return m
}

// ApplyPerms applies the plan's permission edits to the staged copies only.
// Items are processed in path order, so a child's own edit is applied after
// (and therefore overrides) its parent's recursive one.
func (s Stager) ApplyPerms(ctx context.Context, p Plan, stageRoot string, stripQuarantine func(ctx context.Context, path string, recursive bool) error) error {
	for _, it := range p.Items {
		e := it.Perm
		if e.Empty() {
			continue
		}
		dst := StagePath(stageRoot, it.Dest)
		if _, err := os.Lstat(dst); err != nil {
			continue // skipped during staging
		}
		uid, gid := -1, -1
		if e.Owner != "" || e.Group != "" {
			if !s.IsRoot {
				s.warn("ownership of %s not changed: needs sudo", it.Dest)
			} else {
				var err error
				if uid, err = lookupID(e.Owner, false); err != nil {
					return err
				}
				if gid, err = lookupID(e.Group, true); err != nil {
					return err
				}
			}
		}
		apply := func(path string, d fs.DirEntry) error {
			if uid != -1 || gid != -1 {
				if err := os.Lchown(path, uid, gid); err != nil {
					return err
				}
			}
			if e.SetMode && (d == nil || d.Type()&fs.ModeSymlink == 0) {
				if err := os.Chmod(path, unixToGoMode(e.Mode)); err != nil {
					return err
				}
			}
			return nil
		}
		deep := it.Recursive && it.PermDeep
		if deep {
			err := filepath.WalkDir(dst, func(path string, d fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				return apply(path, d)
			})
			if err != nil {
				return err
			}
		} else {
			fi, _ := os.Lstat(dst)
			if err := apply(dst, fs.FileInfoToDirEntry(fi)); err != nil {
				return err
			}
		}
		if e.StripQuarantine && stripQuarantine != nil {
			if err := stripQuarantine(ctx, dst, deep); err != nil {
				s.warn("could not strip quarantine from %s: %v", it.Dest, err)
			}
		}
	}
	return nil
}

// lookupID resolves a user/group name or numeric id; "" means unchanged (-1).
func lookupID(name string, group bool) (int, error) {
	if name == "" {
		return -1, nil
	}
	if n, err := strconv.Atoi(name); err == nil {
		return n, nil
	}
	if group {
		g, err := user.LookupGroup(name)
		if err != nil {
			return 0, fmt.Errorf("unknown group %q", name)
		}
		return strconv.Atoi(g.Gid)
	}
	u, err := user.Lookup(name)
	if err != nil {
		return 0, fmt.Errorf("unknown user %q", name)
	}
	return strconv.Atoi(u.Uid)
}
