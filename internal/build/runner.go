package build

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
)

// Runner executes external tools. Tests substitute a recorder so no Apple
// tool is ever executed on Linux CI.
type Runner interface {
	// Run executes the command and returns its combined stdout/stderr.
	Run(ctx context.Context, name string, args ...string) (output string, err error)
	LookPath(name string) (string, error)
}

// ExecRunner runs commands for real.
type ExecRunner struct{}

func (ExecRunner) Run(ctx context.Context, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	return out.String(), err
}

func (ExecRunner) LookPath(name string) (string, error) { return exec.LookPath(name) }

// CommandLine renders a command for logs, quoting arguments with spaces.
func CommandLine(name string, args []string) string {
	parts := []string{name}
	for _, a := range args {
		if a == "" || strings.ContainsAny(a, " \t'\"$") {
			a = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
		}
		parts = append(parts, a)
	}
	return strings.Join(parts, " ")
}

// runLogged runs a command through r, logging the command line and its full
// output. On failure the error carries the complete, untruncated output.
func runLogged(ctx context.Context, r Runner, logf func(string), name string, args ...string) error {
	logf("$ " + CommandLine(name, args))
	out, err := r.Run(ctx, name, args...)
	out = strings.TrimRight(out, "\n")
	if out != "" {
		for _, l := range strings.Split(out, "\n") {
			logf("  " + l)
		}
	}
	if err != nil {
		if out != "" {
			return fmt.Errorf("%s failed: %w\n%s", name, err, out)
		}
		return fmt.Errorf("%s failed: %w", name, err)
	}
	return nil
}
