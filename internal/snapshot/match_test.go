package snapshot

import "testing"

func TestMatcher(t *testing.T) {
	m := NewMatcher([]string{
		"Caches",
		".DS_Store",
		"/private/var/folders",
		"Preferences/com.apple.*",
		"swapfile*",
		"/Users/*/Library/Logs",
		"",
	})
	cases := map[string]bool{
		"/Library/Caches":                                   true,
		"/Users/a/Library/Caches/com.foo/x.db":              true,
		"/Applications/Foo.app/Contents/.DS_Store":          true,
		"/private/var/folders":                              true,
		"/private/var/folders/xy/T/tmp":                     true,
		"/private/var/foldersX":                             false,
		"/opt/private/var/folders":                          false, // anchored
		"/Library/Preferences/com.apple.loginwindow.plist":  true,
		"/Users/a/Library/Preferences/com.apple.dock.plist": true,
		"/Users/a/Library/Preferences/com.vendor.app.plist": false,
		"/Library/Application Support/com.apple.foo":        false, // not under Preferences
		"/private/var/vm/swapfile0":                         true,
		"/Users/bob/Library/Logs/app.log":                   true,
		"/Users/bob/Library/LogsX":                          false,
		"/Applications/Cachesss.app":                        false,
		"/Applications/Foo.app/Contents/MacOS/Foo":          false,
	}
	for p, want := range cases {
		if got := m.Match(p); got != want {
			t.Errorf("Match(%q) = %v, want %v", p, got, want)
		}
	}
}

func TestNilMatcher(t *testing.T) {
	var m *Matcher
	if m.Match("/anything") {
		t.Fatal("nil matcher should match nothing")
	}
}

func TestMatcherDoubleStar(t *testing.T) {
	m := NewMatcher([]string{"/Users/a/**/node_modules", "/x/**"})
	cases := map[string]bool{
		"/Users/a/node_modules":           true,
		"/Users/a/node_modules/p/i.js":    true,
		"/Users/a/src/app/node_modules/p": true,
		"/Users/a/src/app":                false,
		"/Users/b/node_modules":           false,
		"/usr/local/lib/node_modules":     false,
		"/x":                              true,
		"/x/y/z":                          true,
	}
	for p, want := range cases {
		if got := m.Match(p); got != want {
			t.Errorf("Match(%q) = %v, want %v", p, got, want)
		}
	}
}

func TestMatchUnderRootInsideExclusion(t *testing.T) {
	m := NewMatcher([]string{"/private/var/folders", "Caches", "/Users/me/**/node_modules", "T", "/x/**"})
	root := "/private/var/folders/bp/T/TestX/003"
	cases := map[string]bool{
		// An exclusion matching the root or an ancestor never hides the subtree.
		root + "/Users/trialuser/Desktop/note.txt": false,
		root + "/a": false,
		// Exclusions that match deeper paths still apply.
		root + "/Library/Caches":               true,
		root + "/Library/Caches/x.db":          true,
		root + "/T":                            true,
		"/private/var/folders/bp/T/other/file": true, // outside the root: plain Match
	}
	for p, want := range cases {
		r := root
		if !isUnder(p, root) {
			r = "/"
		}
		if got := m.MatchUnder(p, r); got != want {
			t.Errorf("MatchUnder(%q, %q) = %v, want %v", p, r, got, want)
		}
	}
	// ** spanning the root boundary: the match must end below the root.
	if m.MatchUnder("/Users/me/node_modules/pkg/src/x.js", "/Users/me/node_modules/pkg") {
		t.Error("root inside node_modules hidden")
	}
	if !m.MatchUnder("/Users/me/node_modules/pkg/node_modules/dep", "/Users/me/node_modules/pkg") {
		t.Error("node_modules below the root not excluded")
	}
	if m.MatchUnder("/x/y/z", "/x/y") || !m.Match("/x/y/z") {
		t.Error("trailing ** must behave like the folder itself")
	}
	// Plain Match is MatchUnder("/"): unchanged.
	if !m.Match(root+"/a") || !m.Match("/Library/Caches") {
		t.Error("Match changed")
	}
}
