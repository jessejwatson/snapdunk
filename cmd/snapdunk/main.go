// Command snapdunk is a terminal UI that snapshots the filesystem before and
// after an install, lets you curate the difference, and exports it as a
// macOS .pkg or .dmg.
package main

import (
	"flag"
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/OWNER/snapdunk/internal/tui"
	"github.com/OWNER/snapdunk/internal/version"
)

func main() {
	showVersion := flag.Bool("version", false, "print version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Println(version.String())
		return
	}

	p := tea.NewProgram(tui.New(), tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "snapdunk:", err)
		os.Exit(1)
	}
}
