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
// Each component may use filepath.Match globs (*, ?, [...]). A matched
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
	if m == nil || len(m.pats) == 0 {
		return false
	}
	comps := splitPath(path)
	for _, p := range m.pats {
		if p.anchored {
			if windowMatch(p.parts, comps, 0) {
				return true
			}
			continue
		}
		for i := 0; i+len(p.parts) <= len(comps); i++ {
			if windowMatch(p.parts, comps, i) {
				return true
			}
		}
	}
	return false
}

func windowMatch(parts, comps []string, at int) bool {
	if at+len(parts) > len(comps) {
		return false
	}
	for j, pp := range parts {
		ok, err := filepath.Match(pp, comps[at+j])
		if err != nil || !ok {
			return false
		}
	}
	return true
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
