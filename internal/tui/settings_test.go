package tui

import (
	"testing"

	"github.com/jessejwatson/snapdunk/internal/build"
)

func TestToggleHomeExclusive(t *testing.T) {
	cur := build.DefaultUserHomeTargets // current user only
	cur = toggleHome(cur, sfHomeTemplate)
	if !cur.Console || !cur.Template || cur.Existing {
		t.Fatalf("current user + new users must combine: %+v", cur)
	}
	cur = toggleHome(cur, sfHomeExisting)
	if cur.Console || !cur.Existing || !cur.Template {
		t.Fatalf("ticking existing users must untick current user: %+v", cur)
	}
	cur = toggleHome(cur, sfHomeConsole)
	if !cur.Console || cur.Existing {
		t.Fatalf("ticking current user must untick existing users: %+v", cur)
	}
	if err := cur.Validate(); err != nil {
		t.Fatal(err)
	}
	cur = toggleHome(cur, sfHomeDefer)
	if !cur.Defer {
		t.Fatal("defer must toggle with current user on")
	}
	cur = toggleHome(cur, sfHomeExisting)
	if cur.Defer || cur.Console {
		t.Fatalf("existing users must clear current user and defer: %+v", cur)
	}
	if cur = toggleHome(cur, sfHomeDefer); cur.Defer {
		t.Fatal("defer must be disabled without current user")
	}
	if err := cur.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestSettingsSkipsHiddenHomeFields(t *testing.T) {
	s := settingsState{focus: sfPayloadFree}
	s.move(1)
	if s.focus != sfPre {
		t.Errorf("hidden user-home fields must be skipped, focus=%d", s.focus)
	}
	s.move(sfCount - 1)
	if s.focus != sfPayloadFree {
		t.Errorf("backwards: focus=%d", s.focus)
	}
	s.hasHome = true
	s.move(1)
	if s.focus != sfHomeConsole {
		t.Errorf("visible user-home fields must be reachable, focus=%d", s.focus)
	}
}
