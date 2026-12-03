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
	Run(ctx context.Context, name string, args ...string) error
	LookPath(name string) (string, error)
}

// ExecRunner runs commands for real, folding their output into errors.
type ExecRunner struct {
	// Log, if set, receives each command line before it runs.
	Log func(string)
}

func (r ExecRunner) Run(ctx context.Context, name string, args ...string) error {
	if r.Log != nil {
		r.Log("$ " + CommandLine(name, args))
	}
	cmd := exec.CommandContext(ctx, name, args...)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(out.String())
		if len(msg) > 2000 {
			msg = msg[len(msg)-2000:]
		}
		return fmt.Errorf("%s failed: %w\n%s", name, err, msg)
	}
	return nil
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
