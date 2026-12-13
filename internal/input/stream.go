package input

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

// ErrStreamEnded means libinput exited while we were still reading.
var ErrStreamEnded = errors.New("libinput event stream ended")

// ReadEvents parses r line by line and sends swipe events to out until EOF or
// ctx is done. Malformed swipe lines are logged and skipped.
func ReadEvents(ctx context.Context, r io.Reader, out chan<- Event, log *slog.Logger) error {
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := sc.Text()
		ev, ok, err := ParseLine(line)
		if err != nil {
			log.Warn("skipping malformed line", "error", err)
			continue
		}
		if !ok {
			log.Debug("skipped line", "line", line)
			continue
		}
		select {
		case out <- ev:
		case <-ctx.Done():
			return nil
		}
	}
	return sc.Err()
}

// Command streams events from `stdbuf -oL <libinput> debug-events --device <device>`.
type Command struct {
	LibinputPath string
	Device       string
	Log          *slog.Logger
}

// Run starts libinput and sends its swipe events to out. It returns nil when
// ctx is cancelled, and an error wrapping ErrStreamEnded if libinput exits on
// its own. It never closes out.
func (c Command) Run(ctx context.Context, out chan<- Event) error {
	cmd := exec.CommandContext(ctx, "stdbuf", "-oL", c.LibinputPath, "debug-events", "--device", c.Device)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start libinput: %w", err)
	}
	c.Log.Debug("libinput started", "pid", cmd.Process.Pid, "args", cmd.Args)

	readErr := ReadEvents(ctx, stdout, out, c.Log)
	if ctx.Err() != nil {
		// Stop the process group even if ReadEvents returned on ctx before
		// exec noticed the cancellation.
		_ = cmd.Cancel()
	}
	waitErr := cmd.Wait()
	if msg := strings.TrimSpace(stderr.String()); msg != "" {
		c.Log.Warn("libinput stderr", "output", msg)
	}
	if ctx.Err() != nil || (killedBySignal(waitErr) && shutdownFollows(ctx)) {
		return nil
	}
	if err := errors.Join(readErr, waitErr); err != nil {
		return fmt.Errorf("%w: %v", ErrStreamEnded, err)
	}
	return ErrStreamEnded
}

// shutdownGrace is how long to wait for our own shutdown after libinput was
// killed by a signal. systemd's default KillMode signals every process in the
// unit, so libinput can die just before tpswipe handles its own SIGTERM.
const shutdownGrace = 500 * time.Millisecond

func shutdownFollows(ctx context.Context) bool {
	select {
	case <-ctx.Done():
		return true
	case <-time.After(shutdownGrace):
		return false
	}
}

func killedBySignal(err error) bool {
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		return false
	}
	ws, ok := exitErr.Sys().(syscall.WaitStatus)
	if !ok || !ws.Signaled() {
		return false
	}
	switch ws.Signal() {
	case syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP:
		return true
	}
	return false
}
