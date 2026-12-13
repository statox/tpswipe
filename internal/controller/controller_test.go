package controller

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"time"

	"tpswipe/internal/input"
	"tpswipe/internal/matcher"
)

var discard = slog.New(slog.NewTextHandler(io.Discard, nil))

type fakeSource struct {
	events []input.Event
	err    error
	block  bool // wait for ctx after sending, then return nil
}

func (s fakeSource) Run(ctx context.Context, out chan<- input.Event) error {
	for _, e := range s.events {
		out <- e
	}
	if s.block {
		<-ctx.Done()
		return nil
	}
	return s.err
}

type fakeDispatcher struct {
	mu    sync.Mutex
	names []string
}

func (d *fakeDispatcher) Dispatch(name string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.names = append(d.names, name)
}

func swipe(fingers int, dx, dy float64, cancelled bool) []input.Event {
	return []input.Event{
		{Kind: input.SwipeBegin, Fingers: fingers},
		{Kind: input.SwipeUpdate, Fingers: fingers, Dx: dx, Dy: dy},
		{Kind: input.SwipeEnd, Fingers: fingers, Cancelled: cancelled},
	}
}

func TestRunDispatchesMatchesInOrder(t *testing.T) {
	src := fakeSource{events: append(swipe(3, 150, 0, false), swipe(3, -150, 0, false)...), err: input.ErrStreamEnded}
	d := &fakeDispatcher{}
	err := Run(context.Background(), src, matcher.New(50), d, discard)
	if !errors.Is(err, input.ErrStreamEnded) {
		t.Errorf("err = %v, want ErrStreamEnded", err)
	}
	if !slices.Equal(d.names, []string{"swipe3_e", "swipe3_w"}) {
		t.Errorf("dispatched %v", d.names)
	}
}

func TestRunIgnoresNonMatches(t *testing.T) {
	src := fakeSource{events: append(swipe(3, 150, 0, true), swipe(2, 0, -200, false)...), err: input.ErrStreamEnded}
	d := &fakeDispatcher{}
	_ = Run(context.Background(), src, matcher.New(50), d, discard)
	if len(d.names) != 0 {
		t.Errorf("dispatched %v, want none", d.names)
	}
}

func TestRunStopsOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	errc := make(chan error, 1)
	go func() { errc <- Run(ctx, fakeSource{block: true}, matcher.New(50), &fakeDispatcher{}, discard) }()
	cancel()
	select {
	case err := <-errc:
		if err != nil {
			t.Errorf("err = %v, want nil", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Run did not return within 1s")
	}
}
