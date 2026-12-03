// Command snapdunk is a terminal UI that snapshots the filesystem before and
// after an install, lets you curate the difference, and exports it as a
// macOS .pkg or .dmg.
package main

import (
	"flag"
	"fmt"
	"os"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jessejwatson/snapdunk/internal/config"
	"github.com/jessejwatson/snapdunk/internal/tui"
	"github.com/jessejwatson/snapdunk/internal/version"
)

// multiFlag collects a repeatable string flag.
type multiFlag []string

func (m *multiFlag) String() string     { return strings.Join(*m, ",") }
func (m *multiFlag) Set(v string) error { *m = append(*m, v); return nil }

func main() {
	if len(os.Args) > 1 && os.Args[1] == "project" {
		if err := runProject(os.Args[2:], os.Stdin, os.Stdout, stdinIsTTY()); err != nil {
			exitErr(err)
		}
		return
	}
	if len(os.Args) > 1 && (os.Args[1] == "export" || os.Args[1] == "snapshot") {
		cfg, err := config.Load()
		if err != nil {
			fmt.Fprintln(os.Stderr, "snapdunk: warning:", err)
		}
		run := runExport
		if os.Args[1] == "snapshot" {
			run = runSnapshot
		}
		if err := run(os.Args[2:], cfg); err != nil {
			exitErr(err)
		}
		return
	}

	var roots multiFlag
	showVersion := flag.Bool("version", false, "print version and exit")
	flag.Var(&roots, "root", "scan this directory instead of the configured roots (repeatable); no sudo needed")
	flag.Usage = usage
	flag.Parse()

	if *showVersion {
		fmt.Println(version.String())
		return
	}

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "snapdunk: warning:", err)
	}

	opts := tui.Options{Config: cfg}
	if len(roots) > 0 {
		opts.Roots = roots
		opts.RootOverride = true
	} else {
		opts.Roots = config.ExpandAll(cfg.Roots)
	}

	p := tea.NewProgram(tui.New(opts), tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		exitErr(err)
	}
}

func usage() {
	fmt.Fprintf(os.Stderr, `snapdunk — snapshot an install and package it as .pkg/.dmg

Usage:
  snapdunk [--root DIR]...            open the full-screen TUI
  snapdunk snapshot --root DIR --out FILE
                                      take a baseline snapshot without the TUI
  snapdunk project list | rm <name> [--yes]
                                      list saved projects / move one to the Trash
  snapdunk export --root DIR [--baseline FILE] [flags]
                                      package DIR's changes (or contents) without
                                      the TUI (run "snapdunk export -h" for flags)
  snapdunk --version

Flags:
`)
	flag.PrintDefaults()
}
