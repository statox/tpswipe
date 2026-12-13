package input

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var discard = slog.New(slog.NewTextHandler(io.Discard, nil))

func captureFile(t *testing.T) string {
	t.Helper()
	p, err := filepath.Abs("../../testdata/host-capture.txt")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestReadEventsHostCapture(t *testing.T) {
	f, err := os.Open(captureFile(t))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	out := make(chan Event, 200)
	if err := ReadEvents(context.Background(), f, out, discard); err != nil {
		t.Fatal(err)
	}
	if len(out) != 144 {
		t.Errorf("events = %d, want 144", len(out))
	}
}

func TestReadEventsSkipsMalformedSwipeLine(t *testing.T) {
	in := strings.Join([]string{
		" event4   GESTURE_SWIPE_BEGIN     +1.000s\t3",
		" event4   GESTURE_SWIPE_UPDATE    +1.010s\t3 garbage",
		" event4   GESTURE_SWIPE_UPDATE    +1.020s\t3  0.10/ 0.20 ( 0.10/ 0.20 unaccelerated)",
		" event4   GESTURE_SWIPE_END       +1.030s\t3",
	}, "\n")
	out := make(chan Event, 10)
	if err := ReadEvents(context.Background(), strings.NewReader(in), out, discard); err != nil {
		t.Fatal(err)
	}
	if len(out) != 3 {
		t.Errorf("events = %d, want 3", len(out))
	}
}

func TestCommandStreamsAndEnds(t *testing.T) {
	libinput := writeExec(t, t.TempDir(), "libinput", `cat "`+captureFile(t)+`"`)
	out := make(chan Event, 200)
	err := Command{LibinputPath: libinput, Device: "/dev/null", Log: discard}.Run(context.Background(), out)
	if !errors.Is(err, ErrStreamEnded) {
		t.Errorf("err = %v, want ErrStreamEnded", err)
	}
	if len(out) != 144 {
		t.Errorf("events = %d, want 144", len(out))
	}
}

func TestCommandCancelKillsProcessGroup(t *testing.T) {
	libinput := writeExec(t, t.TempDir(), "libinput", `cat "`+captureFile(t)+`"; sleep 30`)
	out := make(chan Event, 200)
	ctx, cancel := context.WithCancel(context.Background())
	errc := make(chan error, 1)
	go func() { errc <- Command{LibinputPath: libinput, Device: "/dev/null", Log: discard}.Run(ctx, out) }()

	select {
	case <-out:
	case <-time.After(2 * time.Second):
		t.Fatal("no event received")
	}
	cancel()
	select {
	case err := <-errc:
		if err != nil {
			t.Errorf("err = %v, want nil on cancel", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Run did not return within 3s of cancel")
	}
}

// Under systemd's default KillMode, libinput and tpswipe get SIGTERM together:
// libinput may die before our own signal handler cancels ctx.
func TestCommandLibinputKilledBeforeCancelIsClean(t *testing.T) {
	libinput := writeExec(t, t.TempDir(), "libinput", `kill -TERM $$`)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	time.AfterFunc(100*time.Millisecond, cancel)
	err := Command{LibinputPath: libinput, Device: "/dev/null", Log: discard}.Run(ctx, make(chan Event, 1))
	if err != nil {
		t.Errorf("err = %v, want nil when shutdown follows libinput's SIGTERM", err)
	}
}

func TestCommandLibinputKilledWithoutShutdownIsStreamEnd(t *testing.T) {
	libinput := writeExec(t, t.TempDir(), "libinput", `kill -TERM $$`)
	err := Command{LibinputPath: libinput, Device: "/dev/null", Log: discard}.Run(context.Background(), make(chan Event, 1))
	if !errors.Is(err, ErrStreamEnded) {
		t.Errorf("err = %v, want ErrStreamEnded", err)
	}
}
