package service

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"tpswipe/internal/config"
	"tpswipe/internal/input"
)

var discard = slog.New(slog.NewTextHandler(io.Discard, nil))

var cfg = config.Config{
	Device:        "/dev/input/event4",
	LibinputPath:  "libinput",
	MinDistance:   50,
	ActionTimeout: time.Second,
	Actions:       map[string]string{"swipe3_n": "cmd-n"},
}

func okCheck(string, string) error { return nil }

type fakeSource struct {
	events []input.Event
	err    error
	block  bool
	ran    bool
}

func (s *fakeSource) Run(ctx context.Context, out chan<- input.Event) error {
	s.ran = true
	for _, e := range s.events {
		out <- e
	}
	if s.block {
		<-ctx.Done()
		return nil
	}
	return s.err
}

type slowRunner struct {
	mu    sync.Mutex
	calls []string
}

func (r *slowRunner) Run(ctx context.Context, command string) ([]byte, error) {
	time.Sleep(100 * time.Millisecond)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, command)
	return nil, nil
}

var northSwipe = []input.Event{
	{Kind: input.SwipeBegin, Fingers: 3},
	{Kind: input.SwipeUpdate, Fingers: 3, Dy: -200},
	{Kind: input.SwipeEnd, Fingers: 3},
}

func TestServeStreamEndWaitsForActions(t *testing.T) {
	runner := &slowRunner{}
	src := &fakeSource{events: northSwipe, err: input.ErrStreamEnded}
	err := Serve(context.Background(), cfg, discard, Deps{Check: okCheck, Source: src, Runner: runner})
	if !errors.Is(err, input.ErrStreamEnded) {
		t.Errorf("err = %v, want ErrStreamEnded", err)
	}
	runner.mu.Lock()
	defer runner.mu.Unlock()
	if len(runner.calls) != 1 || runner.calls[0] != "cmd-n" {
		t.Errorf("calls = %v, want [cmd-n]", runner.calls)
	}
}

func TestServeCancelReturnsNil(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	errc := make(chan error, 1)
	go func() {
		errc <- Serve(ctx, cfg, discard, Deps{Check: okCheck, Source: &fakeSource{block: true}, Runner: &slowRunner{}})
	}()
	cancel()
	select {
	case err := <-errc:
		if err != nil {
			t.Errorf("err = %v, want nil", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Serve did not return within 1s")
	}
}

func TestServeCheckFailure(t *testing.T) {
	src := &fakeSource{}
	failCheck := func(string, string) error { return errors.New("no libinput") }
	err := Serve(context.Background(), cfg, discard, Deps{Check: failCheck, Source: src, Runner: &slowRunner{}})
	if err == nil || !strings.Contains(err.Error(), "input unavailable") {
		t.Errorf("err = %v, want input unavailable", err)
	}
	if src.ran {
		t.Error("source ran despite failed check")
	}
}
