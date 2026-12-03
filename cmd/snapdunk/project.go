package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/jessejwatson/snapdunk/internal/project"
)

// stdinIsTTY reports whether we can prompt the user.
func stdinIsTTY() bool {
	fi, err := os.Stdin.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

// runProject implements `snapdunk project list` and
// `snapdunk project rm <name> [--yes]`.
func runProject(args []string, in io.Reader, out io.Writer, tty bool) error {
	usage := errors.New("usage: snapdunk project list | snapdunk project rm <name> [--yes]")
	if len(args) == 0 {
		return usage
	}
	switch args[0] {
	case "list", "ls":
		list, err := project.List()
		if err != nil {
			return err
		}
		if len(list) == 0 {
			fmt.Fprintln(out, "No saved projects in", project.Root())
			return nil
		}
		w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "NAME\tMODIFIED\tSIZE\tSTAGE")
		for _, p := range list {
			name := filepath.Base(p.Dir)
			size := "?"
			if in, err := project.Stat(name); err == nil {
				size = humanBytes(in.Size)
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", name, p.Updated.Format(time.DateTime)[:16], size, p.Stage)
		}
		return w.Flush()
	case "rm", "remove", "delete":
		fs := flag.NewFlagSet("project rm", flag.ContinueOnError)
		fs.SetOutput(out)
		yes := fs.Bool("yes", false, "don't ask for confirmation")
		// Accept the flag before or after the name.
		var names []string
		rest := args[1:]
		for len(rest) > 0 {
			if err := fs.Parse(rest); err != nil {
				return err
			}
			if fs.NArg() == 0 {
				break
			}
			names = append(names, fs.Arg(0))
			rest = fs.Args()[1:]
		}
		if len(names) != 1 {
			return usage
		}
		return removeProject(names[0], *yes, bufio.NewReader(in), out, tty)
	}
	return usage
}

func removeProject(name string, yes bool, in *bufio.Reader, out io.Writer, tty bool) error {
	info, err := project.Stat(name)
	if err != nil {
		return err
	}
	ask := func(q string) bool {
		fmt.Fprint(out, q)
		line, _ := in.ReadString('\n')
		a := strings.ToLower(strings.TrimSpace(line))
		return a == "y" || a == "yes"
	}
	if !yes {
		if !tty {
			return fmt.Errorf("not a terminal: pass --yes to delete project %q", name)
		}
		fmt.Fprintf(out, "Project %q: last modified %s, %s\n  %s\n", info.Name,
			info.Updated.Format(time.DateTime)[:16], humanBytes(info.Size), info.Dir)
		if !ask("Move it to the Trash? [y/N] ") {
			fmt.Fprintln(out, "Cancelled.")
			return nil
		}
	}
	dest, err := project.MoveToTrash(name, "")
	var te *project.TrashError
	if errors.As(err, &te) {
		if !tty {
			return err
		}
		fmt.Fprintln(out, te.Error())
		if !ask("Permanently delete? y/N ") {
			fmt.Fprintln(out, "Kept.")
			return nil
		}
		if err := project.RemovePermanently(name, ""); err != nil {
			return err
		}
		fmt.Fprintf(out, "Permanently deleted '%s'\n", name)
		return nil
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "Moved '%s' to Trash (%s)\n", name, dest)
	return nil
}

func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}
