package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jessejwatson/snapdunk/internal/build"
	"github.com/jessejwatson/snapdunk/internal/config"
	"github.com/jessejwatson/snapdunk/internal/privacy"
	"github.com/jessejwatson/snapdunk/internal/snapshot"
	"github.com/jessejwatson/snapdunk/internal/tree"
)

// runSnapshot implements `snapdunk snapshot --root DIR --out FILE`: take a
// baseline snapshot headlessly (for `export --baseline`).
func runSnapshot(args []string, cfg config.Config) error {
	fs := flag.NewFlagSet("snapshot", flag.ExitOnError)
	var roots multiFlag
	fs.Var(&roots, "root", "directory to snapshot (repeatable, required)")
	out := fs.String("out", "", "file to write the snapshot to (required)")
	checksum := fs.Bool("checksum", false, "record SHA-256 checksums")
	strict := fs.Bool("strict", false, "exit with status 2 if any folder could not be read (e.g. macOS privacy protection)")
	fs.Parse(args)
	if len(roots) == 0 || *out == "" {
		fs.Usage()
		return fmt.Errorf("--root and --out are required")
	}
	resolved := snapshot.ResolveRoots(roots)
	if len(resolved) == 0 {
		return fmt.Errorf("none of the --root directories exist")
	}
	snap, err := snapshot.Scan(context.Background(), snapshot.Options{
		Roots:    resolved,
		Exclude:  snapshot.NewMatcher(config.ExpandPatterns(cfg.Exclude, config.TrialHomes(resolved))),
		Checksum: *checksum,
	})
	if err != nil {
		return err
	}
	if err := snapshot.Save(*out, snap); err != nil {
		return err
	}
	fmt.Printf("snapshot of %d items written to %s\n", len(snap.Entries), *out)
	if warnDenied(os.Stderr, snap) && *strict {
		return exitCode(2)
	}
	return nil
}

// exitCode is an error that makes main exit with that status (the message
// was already printed).
type exitCode int

func (e exitCode) Error() string { return fmt.Sprintf("exit status %d", int(e)) }

// warnDenied prints the unreadable-folder summary to w and reports whether
// there was anything to print.
func warnDenied(w io.Writer, snap *snapshot.Snapshot) bool {
	if len(snap.Denied) == 0 {
		return false
	}
	groups := privacy.GroupDenied(snap.Denied, snap.Roots, config.UserHome())
	fmt.Fprintln(w, "snapdunk: warning:", privacy.Warning(groups, privacy.TerminalApp(), config.IsRoot()))
	if privacy.HasTCC(groups) {
		fmt.Fprintln(w, "snapdunk: Full Disk Access settings:", privacy.SettingsURL)
	}
	for _, g := range groups {
		fmt.Fprintf(w, "  %s (%d unreadable)\n", g.Label, len(g.Paths))
	}
	return true
}

// runExport implements `snapdunk export`: package changes under --root
// without the TUI. With --baseline it diffs against a snapshot taken by
// `snapdunk snapshot` (exactly like the TUI's before/after flow); without it,
// everything under the root counts as new. The configured exclusions and
// noise rules apply, then the same plan/export code as the TUI runs.
// Used by CI and handy for scripting.
func runExport(args []string, cfg config.Config) error {
	fs := flag.NewFlagSet("export", flag.ExitOnError)
	var roots multiFlag
	fs.Var(&roots, "root", "directory whose contents become the payload (repeatable, required)")
	baseline := fs.String("baseline", "", "snapshot from `snapdunk snapshot`; package only what changed since")
	modeFlag := fs.String("mode", "modified", "with --baseline: \"new\" (new files only) or \"modified\" (new & modified)")
	name := fs.String("name", "", "package name (default: base name of the first --root)")
	ident := fs.String("identifier", "", "package identifier (default com.snapdunk.<name>)")
	version := fs.String("version", "1.0", "package version")
	out := fs.String("out", config.DesktopDir(), "output folder")
	format := fs.String("format", "pkg", "pkg, dmg or pkg+dmg")
	sign := fs.String("sign", "", "Developer ID Installer identity for productsign (optional)")
	keep := fs.Bool("keep-stage", false, "keep the temporary staging folder")
	userHome := fs.String("user-home", "current", "where files under /Users/<name>/ go in the .pkg: comma-separated\n\"current\" (user logged in at install time), \"defer\" (with current: if nobody is logged in,\nthe first user who logs in), \"existing\" (all users), \"new\" (user template)")
	fs.Parse(args)
	if len(roots) == 0 {
		fs.Usage()
		return fmt.Errorf("--root is required")
	}

	resolved := snapshot.ResolveRoots(roots)
	if len(resolved) == 0 {
		return fmt.Errorf("none of the --root directories exist")
	}
	before := &snapshot.Snapshot{Entries: map[string]snapshot.Entry{}}
	mode := snapshot.NewOnly
	if *baseline != "" {
		var err error
		if before, err = snapshot.Load(*baseline); err != nil {
			return fmt.Errorf("load baseline: %w", err)
		}
		switch *modeFlag {
		case "new":
		case "modified":
			mode = snapshot.NewAndModified
		default:
			return fmt.Errorf("--mode must be new or modified")
		}
	}
	snap, err := snapshot.Scan(context.Background(), snapshot.Options{
		Roots:    resolved,
		Exclude:  snapshot.NewMatcher(config.ExpandPatterns(cfg.Exclude, config.TrialHomes(resolved))),
		Checksum: before.Checksum,
	})
	if err != nil {
		return err
	}
	warnDenied(os.Stderr, snap)
	if *baseline == "" {
		// The roots themselves are context, not payload.
		for _, r := range resolved {
			delete(snap.Entries, r)
		}
	}
	changes := snapshot.Diff(before, snap, mode)
	root := tree.Build(changes, snapshot.NewMatcher(config.ExpandPatterns(cfg.Noise, config.TrialHomes(resolved))))
	// <root>/Users/<name>/ counts as a user home, like /Users/<name>/.
	root.SetHomeBases(append([]string{""}, resolved...))
	fmt.Printf("%d changes since baseline\n", len(changes))

	n := *name
	if n == "" {
		n = filepath.Base(resolved[0])
	}
	s := build.DefaultSettings(n, *out)
	if *ident != "" {
		s.Identifier = *ident
	}
	s.Version = *version
	s.Format = build.Format(*format)
	s.SigningIdentity = *sign
	switch s.Format {
	case build.FormatPKG, build.FormatDMG, build.FormatBoth:
	default:
		return fmt.Errorf("--format must be pkg, dmg or pkg+dmg")
	}
	targets, err := parseUserHome(*userHome)
	if err != nil {
		return err
	}
	s.UserHome = &targets
	if err := targets.Validate(); err != nil {
		return err
	}

	plan := build.PlanFromTree(root)
	sum := build.Summarize(plan, s, config.IsRoot())
	fmt.Printf("%d files, %d folders, %d symlinks (%d bytes)\n", sum.Files, sum.Dirs, sum.Symlinks, sum.Bytes)
	for _, l := range sum.Info {
		fmt.Println("user home:", l)
	}
	for _, w := range sum.Warnings {
		fmt.Println("warning:", w)
	}
	logf := func(l string) { fmt.Println(l) }
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	x := build.Exporter{Runner: build.ExecRunner{}, IsRoot: config.IsRoot(), Log: logf, KeepStage: *keep}
	res, err := x.Export(ctx, plan, s)
	if *keep && res.StageDir != "" {
		fmt.Println("staging folder kept at", res.StageDir)
	}
	if res.LogPath != "" {
		fmt.Println("build log:", res.LogPath)
	}
	if err != nil {
		return err
	}
	for _, o := range res.Outputs {
		fmt.Println("wrote", o)
	}
	return nil
}

// parseUserHome parses --user-home ("current,new", "existing", "none").
func parseUserHome(v string) (build.UserHomeTargets, error) {
	var t build.UserHomeTargets
	for _, p := range strings.Split(v, ",") {
		switch strings.TrimSpace(p) {
		case "current", "console":
			t.Console = true
		case "existing", "feu":
			t.Existing = true
		case "new", "template", "fut":
			t.Template = true
		case "defer":
			t.Defer = true
		case "none", "":
		default:
			return t, fmt.Errorf("--user-home: unknown target %q (use current, defer, existing, new or none)", p)
		}
	}
	return t, nil
}

func exitErr(err error) {
	var code exitCode
	if errors.As(err, &code) {
		os.Exit(int(code))
	}
	fmt.Fprintln(os.Stderr, "snapdunk:", err)
	os.Exit(1)
}
