package tui

import (
	"context"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/jessejwatson/snapdunk/internal/config"
	"github.com/jessejwatson/snapdunk/internal/snapshot"
)

// scanner drives one background scan and renders a spinner with a live count.
type scanner struct {
	spin    spinner.Model
	count   *atomic.Int64
	cancel  context.CancelFunc
	started time.Time
	label   string
}

type scanDoneMsg struct {
	snap *snapshot.Snapshot
	err  error
}

func newScanner(label string) scanner {
	sp := spinner.New()
	sp.Spinner = spinner.Dot
	sp.Style = titleStyle
	return scanner{spin: sp, count: new(atomic.Int64), label: label}
}

// start returns the commands that run the scan and animate the spinner.
//
// trialHomes are extra homes for "~/" patterns (see config.TrialHomes).
func (s *scanner) start(roots []string, trialHomes []string, cfg config.Config, checksum bool) tea.Cmd {
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.started = time.Now()
	count := s.count
	resolved := snapshot.ResolveRoots(roots)
	excl := snapshot.NewMatcher(config.ExpandPatterns(cfg.Exclude, trialHomes))
	run := func() tea.Msg {
		snap, err := snapshot.Scan(ctx, snapshot.Options{
			Roots: resolved, Exclude: excl, Checksum: checksum, Progress: count,
		})
		return scanDoneMsg{snap: snap, err: err}
	}
	return tea.Batch(run, s.spin.Tick)
}

func (s *scanner) stop() {
	if s.cancel != nil {
		s.cancel()
	}
}

func (s scanner) update(msg tea.Msg) (scanner, tea.Cmd) {
	var cmd tea.Cmd
	s.spin, cmd = s.spin.Update(msg)
	return s, cmd
}

func (s scanner) view() string {
	el := time.Since(s.started).Truncate(time.Second)
	return fmt.Sprintf("%s %s\n\n   %s items recorded · %s elapsed",
		s.spin.View(), titleStyle.Render(s.label),
		okStyle.Render(fmt.Sprint(s.count.Load())), el)
}
