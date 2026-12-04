package tui

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/jessejwatson/snapdunk/internal/project"
	"github.com/jessejwatson/snapdunk/internal/snapshot"
)

func privacyFixture(t *testing.T) (home string, opened *int) {
	t.Helper()
	home = t.TempDir()
	t.Setenv("SUDO_USER", "")
	t.Setenv("HOME", home)
	t.Setenv("SNAPDUNK_DATA_DIR", t.TempDir())
	t.Setenv("SNAPDUNK_CONFIG", filepath.Join(home, ".config", "snapdunk", "config.yaml"))
	n := 0
	oldOpen, oldApp := openSettings, terminalApp
	openSettings = func() error { n++; return nil }
	terminalApp = func() string { return "Terminal" }
	t.Cleanup(func() { openSettings, terminalApp = oldOpen, oldApp })
	return home, &n
}

func TestPreflightWarnsBeforeFirstSnapshot(t *testing.T) {
	home, opened := privacyFixture(t)
	calls := 0
	m := New(Options{Roots: []string{home}, Preflight: func() []snapshot.Denial {
		calls++
		return []snapshot.Denial{{Path: filepath.Join(home, "Desktop"), TCC: true}}
	}})
	m.width, m.height = 120, 40
	m.scr = scrMode

	m = press(m, "enter")
	if m.scr != scrPrivacy || !m.priv.preflight {
		t.Fatalf("screen = %v, want the privacy warning before scanning", m.scr)
	}
	v := m.View()
	for _, want := range []string{"macOS blocked access to 1 folder (~/Desktop)", "Full Disk Access to Terminal", "open System Settings", "continue anyway"} {
		if !strings.Contains(v, want) {
			t.Errorf("view lacks %q:\n%s", want, v)
		}
	}
	m = press(m, "o")
	if *opened != 1 {
		t.Error("o did not open System Settings")
	}
	m = press(m, "esc")
	if m.scr != scrMode {
		t.Fatalf("esc → %v", m.scr)
	}
	m = press(m, "enter") // warned again: nothing was granted yet
	m = press(m, "enter") // continue anyway
	if m.scr != scrScanning || !m.preflightDone {
		t.Fatalf("continue → %v", m.scr)
	}
	m.scan.stop()
	if calls != 2 {
		t.Errorf("preflight ran %d times", calls)
	}
}

func TestPreflightSkippedWithRootOverride(t *testing.T) {
	home, _ := privacyFixture(t)
	m := New(Options{Roots: []string{home}, RootOverride: true, Preflight: func() []snapshot.Denial {
		t.Error("preflight ran for a --root scan")
		return nil
	}})
	m.scr = scrMode
	m = press(m, "enter")
	if m.scr != scrScanning {
		t.Errorf("screen = %v", m.scr)
	}
	m.scan.stop()
}

func TestWarningAfterEachSnapshot(t *testing.T) {
	home, _ := privacyFixture(t)
	p, err := project.Create("Priv")
	if err != nil {
		t.Fatal(err)
	}
	m := New(Options{Roots: []string{home}})
	m.width, m.height = 120, 50
	m.proj, m.phase = p, 1
	snap := func() *snapshot.Snapshot {
		return &snapshot.Snapshot{Roots: []string{"/Applications", home}, Entries: map[string]snapshot.Entry{},
			Denied: []snapshot.Denial{
				{Path: filepath.Join(home, "Desktop"), TCC: true},
				{Path: filepath.Join(home, "Library", "Mail"), TCC: true},
			}}
	}
	mm, _ := m.onScanDone(scanDoneMsg{snap: snap()})
	m = mm.(Model)
	if m.scr != scrPrivacy || m.priv.next != privToReady {
		t.Fatalf("after baseline: screen %v", m.scr)
	}
	if v := m.View(); !strings.Contains(v, "~/Library/Mail") || !strings.Contains(v, "macOS blocked access to 2 folders") {
		t.Errorf("warning view:\n%s", v)
	}
	m = press(m, "enter")
	if m.scr != scrReady {
		t.Fatalf("continue → %v", m.scr)
	}
	v := m.View()
	for _, want := range []string{"Scanned:", "/Applications", "~  (your home folder", "Need another location? Edit ~/.config/snapdunk/config.yaml", "Not scanned (access denied): ~/Desktop, ~/Library/Mail"} {
		if !strings.Contains(v, want) {
			t.Errorf("ready view lacks %q:\n%s", want, v)
		}
	}

	m.phase = 2
	mm, _ = m.onScanDone(scanDoneMsg{snap: snap()})
	m = mm.(Model)
	if m.scr != scrPrivacy || m.priv.next != privToDiff {
		t.Fatalf("after second snapshot: screen %v", m.scr)
	}
	m = press(m, "c")
	if m.scr != scrDiff {
		t.Errorf("continue → %v", m.scr)
	}
}

func TestNoWarningWhenNothingDenied(t *testing.T) {
	home, _ := privacyFixture(t)
	p, _ := project.Create("Clean")
	m := New(Options{Roots: []string{home}})
	m.proj, m.phase = p, 1
	mm, _ := m.onScanDone(scanDoneMsg{snap: &snapshot.Snapshot{Roots: []string{home}, Entries: map[string]snapshot.Entry{}}})
	if mm.(Model).scr != scrReady {
		t.Errorf("screen = %v", mm.(Model).scr)
	}
}
