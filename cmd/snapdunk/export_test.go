package main

import (
	"testing"

	"github.com/jessejwatson/snapdunk/internal/build"
)

func TestParseUserHome(t *testing.T) {
	for in, want := range map[string]build.UserHomeTargets{
		"current":       {Console: true},
		"current,new":   {Console: true, Template: true},
		"current,defer": {Console: true, Defer: true},
		"existing,new":  {Existing: true, Template: true},
		"none":          {},
	} {
		got, err := parseUserHome(in)
		if err != nil || got != want {
			t.Errorf("%q → %+v, %v; want %+v", in, got, err, want)
		}
	}
	if _, err := parseUserHome("everyone"); err == nil {
		t.Error("unknown target accepted")
	}
	for _, bad := range []string{"current,existing", "existing,defer"} {
		if t2, _ := parseUserHome(bad); t2.Validate() == nil {
			t.Errorf("%s must be rejected", bad)
		}
	}
}
