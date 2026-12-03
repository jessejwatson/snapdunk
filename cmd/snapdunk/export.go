package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/jessejwatson/snapdunk/internal/build"
	"github.com/jessejwatson/snapdunk/internal/config"
	"github.com/jessejwatson/snapdunk/internal/snapshot"
	"github.com/jessejwatson/snapdunk/internal/tree"
)

// runExport implements `snapdunk export`: package everything under --root
// without the TUI. It treats the root's current contents as "new" (an empty
// baseline), applies the configured exclusions and noise rules, and exports.
// Used by CI for a smoke test and handy for scripting.
func runExport(args []string, cfg config.Config) error {
	fs := flag.NewFlagSet("export", flag.ExitOnError)
	var roots multiFlag
	fs.Var(&roots, "root", "directory whose contents become the payload (repeatable, required)")
	name := fs.String("name", "", "package name (default: base name of the first --root)")
	ident := fs.String("identifier", "", "package identifier (default com.snapdunk.<name>)")
	version := fs.String("version", "1.0", "package version")
	out := fs.String("out", config.DesktopDir(), "output folder")
	format := fs.String("format", "pkg", "pkg, dmg or pkg+dmg")
	sign := fs.String("sign", "", "Developer ID Installer identity for productsign (optional)")
	keep := fs.Bool("keep-stage", false, "keep the temporary staging folder")
	fs.Parse(args)
	if len(roots) == 0 {
		fs.Usage()
		return fmt.Errorf("--root is required")
	}

	resolved := snapshot.ResolveRoots(roots)
	if len(resolved) == 0 {
		return fmt.Errorf("none of the --root directories exist")
	}
	snap, err := snapshot.Scan(context.Background(), snapshot.Options{
		Roots:   resolved,
		Exclude: snapshot.NewMatcher(config.ExpandAll(cfg.Exclude)),
	})
	if err != nil {
		return err
	}
	// The roots themselves are context, not payload.
	for _, r := range resolved {
		delete(snap.Entries, r)
	}
	empty := &snapshot.Snapshot{Entries: map[string]snapshot.Entry{}}
	root := tree.Build(snapshot.Diff(empty, snap, snapshot.NewOnly),
		snapshot.NewMatcher(config.ExpandAll(cfg.Noise)))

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

	plan := build.PlanFromTree(root)
	sum := build.Summarize(plan, s, config.IsRoot())
	fmt.Printf("%d files, %d folders, %d symlinks (%d bytes)\n", sum.Files, sum.Dirs, sum.Symlinks, sum.Bytes)
	for _, w := range sum.Warnings {
		fmt.Println("warning:", w)
	}
	logf := func(l string) { fmt.Println(l) }
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	x := build.Exporter{Runner: build.ExecRunner{Log: logf}, IsRoot: config.IsRoot(), Log: logf, KeepStage: *keep}
	res, err := x.Export(ctx, plan, s)
	if *keep && res.StageDir != "" {
		fmt.Println("staging folder kept at", res.StageDir)
	}
	if err != nil {
		return err
	}
	for _, o := range res.Outputs {
		fmt.Println("wrote", o)
	}
	return nil
}

func exitErr(err error) {
	fmt.Fprintln(os.Stderr, "snapdunk:", err)
	os.Exit(1)
}
