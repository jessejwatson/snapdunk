package snapshot

import (
	"path/filepath"
	"strings"
)

// Matcher tests absolute paths against a list of patterns. Pattern syntax:
//
//   - "name"      a bare component; matches if any path component matches
//     (so everything under a "Caches" directory is matched too).
//   - "a/b"       consecutive components anywhere in the path.
//   - "/a/b"      anchored at the filesystem root; matches /a/b and below.
//
// Each component may use filepath.Match globs (*, ?, [...]); a "**"
// component matches any number of components (including none). A matched
// directory implies all of its descendants are matched.
type Matcher struct {
	pats []pattern
}

type pattern struct {
	anchored bool
	parts    []string
}

// NewMatcher compiles patterns. Empty patterns are ignored. "~" must already
// be expanded (see config.ExpandAll).
func NewMatcher(patterns []string) *Matcher {
	m := &Matcher{}
	for _, p := range patterns {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		anchored := strings.HasPrefix(p, "/")
		parts := splitPath(p)
		if len(parts) == 0 {
			continue
		}
		m.pats = append(m.pats, pattern{anchored: anchored, parts: parts})
	}
	return m
}

// Match reports whether path (absolute, cleaned) is matched by any pattern.
func (m *Matcher) Match(path string) bool {
	return m.MatchUnder(path, "/")
}

// MatchUnder is Match for a path inside the scan root root: a pattern only
// counts if the folder it matches is below root. An exclusion that matches
// root itself or one of its ancestors never hides the root's subtree (an
// explicit root wins), while patterns matching deeper paths still apply.
// For example "/private/var/folders" does not exclude anything when the
// root is /private/var/folders/xy/T/scan, but "Caches" still excludes
// /private/var/folders/xy/T/scan/Caches.
func (m *Matcher) MatchUnder(path, root string) bool {
	if m == nil || len(m.pats) == 0 {
		return false
	}
	comps := splitPath(path)
	minEnd := len(splitPath(root)) // index of the first component below root
	for _, p := range m.pats {
		if p.anchored {
			if windowMatch(p.parts, comps, 0, minEnd) {
				return true
			}
			continue
		}
		for i := 0; i < len(comps); i++ {
			if windowMatch(p.parts, comps, i, minEnd) {
				return true
			}
		}
	}
	return false
}

// windowMatch reports whether parts match comps starting at index at, with
// the last matched component at index minEnd or later. The pattern only
// needs to match a prefix of comps[at:] (descendants of a matched directory
// are matched too). A trailing "**" matches nothing more ("a/**" is "a").
func windowMatch(parts, comps []string, at, minEnd int) bool {
	for j, pp := range parts {
		if pp == "**" {
			rest := parts[j+1:]
			if len(rest) == 0 {
				return at+j-1 >= minEnd
			}
			for k := at + j; k < len(comps); k++ {
				if windowMatch(rest, comps, k, minEnd) {
					return true
				}
			}
			return false
		}
		if at+j >= len(comps) {
			return false
		}
		ok, err := filepath.Match(pp, comps[at+j])
		if err != nil || !ok {
			return false
		}
	}
	return at+len(parts)-1 >= minEnd
}

func splitPath(p string) []string {
	var out []string
	for _, c := range strings.Split(filepath.ToSlash(p), "/") {
		if c != "" && c != "." {
			out = append(out, c)
		}
	}
	return out
}
