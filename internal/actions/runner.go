// Package actions runs the shell command bound to a matched gesture.
package actions

import (
	"context"
	"errors"
	"os/exec"
	"syscall"
	"time"
)

// Runner runs one action command.
type Runner interface {
	Run(ctx context.Context, command string) (output []byte, err error)
}

// ShellRunner runs commands with `sh -c` in their own process group, so
// cancelling ctx kills the command and everything it started.
type ShellRunner struct{}

// waitDelay bounds how long Run waits for output pipes after the shell exits,
// so a backgrounded child (`firefox &`) does not hold the action open.
const waitDelay = 500 * time.Millisecond

func (ShellRunner) Run(ctx context.Context, command string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "sh", "-c", command)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return killGroup(cmd) }
	cmd.WaitDelay = waitDelay
	out, err := cmd.CombinedOutput()
	if errors.Is(err, exec.ErrWaitDelay) {
		err = nil
	}
	return out, err
}

func killGroup(cmd *exec.Cmd) error {
	return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
}
