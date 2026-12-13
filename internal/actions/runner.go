// Package actions runs the shell command bound to a matched gesture.
package actions

import (
	"context"
	"io"
	"os"
	"os/exec"
	"syscall"
)

// Runner runs one action command.
type Runner interface {
	Run(ctx context.Context, command string) (output []byte, err error)
}

// ShellRunner runs commands with `sh -c` in their own process group, so
// cancelling ctx kills the command and everything it started.
type ShellRunner struct{}

// maxOutput caps how much action output is read back for logging.
const maxOutput = 64 << 10

// Run returns once the shell exits. Output goes to an unlinked temp file
// rather than a pipe, so a backgrounded child (`firefox &`) neither holds
// the action open nor dies of SIGPIPE when it writes later.
func (ShellRunner) Run(ctx context.Context, command string) ([]byte, error) {
	f, err := os.CreateTemp("", "tpswipe-action-*")
	if err != nil {
		return nil, err
	}
	defer f.Close()
	os.Remove(f.Name())

	cmd := exec.CommandContext(ctx, "sh", "-c", command)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.Stdout, cmd.Stderr = f, f
	runErr := cmd.Run()

	out, _ := io.ReadAll(io.NewSectionReader(f, 0, maxOutput))
	return out, runErr
}
