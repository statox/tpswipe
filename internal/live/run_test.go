package live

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
	"tpswipe/internal/display"
	"tpswipe/internal/input"
	"tpswipe/internal/touch"
)

var discard = slog.New(slog.NewTextHandler(io.Discard, nil))

type fakeDisplay struct {
	mu        sync.Mutex
	scenes    []display.Scene
	showDelay time.Duration
	done      chan struct{}
	closeErr  error
	closed    int
}

func newFakeDisplay() *fakeDisplay { return &fakeDisplay{done: make(chan struct{})} }

func (d *fakeDisplay) Show(s display.Scene) error {
	time.Sleep(d.showDelay)
	d.mu.Lock()
	defer d.mu.Unlock()
	d.scenes = append(d.scenes, s)
	return nil
}

func (d *fakeDisplay) Done() <-chan struct{} { return d.done }

func (d *fakeDisplay) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.closed++
	return d.closeErr
}

func (d *fakeDisplay) last() (display.Scene, int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.scenes) == 0 {
		return display.Scene{}, 0
	}
	return d.scenes[len(d.scenes)-1], len(d.scenes)
}

// waitScene polls until the last shown scene satisfies ok or 2s pass.
func (d *fakeDisplay) waitScene(t *testing.T, ok func(display.Scene) bool) display.Scene {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		s, n := d.last()
		if n > 0 && ok(s) {
			return s
		}
		if time.Now().After(deadline) {
			t.Fatalf("no matching scene within 2s; last = %+v (%d shown)", s, n)
		}
		time.Sleep(time.Millisecond)
	}
}

type fakeTouch struct {
	rng    *touch.Range
	frames []touch.Frame
	err    error // returned after sending; nil means block until ctx is done

	mu       sync.Mutex
	sendTime time.Duration
}

func (f *fakeTouch) Run(ctx context.Context, ranges chan<- touch.Range, out chan<- touch.Frame) error {
	if f.rng != nil {
		select {
		case ranges <- *f.rng:
		case <-ctx.Done():
			return nil
		}
	}
	for _, fr := range f.frames {
		start := time.Now()
		select {
		case out <- fr:
		case <-ctx.Done():
			return nil
		}
		f.mu.Lock()
		f.sendTime += time.Since(start)
		f.mu.Unlock()
	}
	if f.err != nil {
		return f.err
	}
	<-ctx.Done()
	return nil
}

func (f *fakeTouch) totalSend() time.Duration {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.sendTime
}

type fakeMatches struct {
	events []input.Event
	err    error // returned after sending; nil means block until ctx is done
}

func (s fakeMatches) Run(ctx context.Context, out chan<- input.Event) error {
	for _, e := range s.events {
		select {
		case out <- e:
		case <-ctx.Done():
			return nil
		}
	}
	if s.err != nil {
		return s.err
	}
	<-ctx.Done()
	return nil
}

func testConfig() config.Config {
	return config.Config{Device: "/dev/null", LibinputPath: "libinput", MinDistance: 50, Actions: map[string]string{"swipe3_e": "true"}}
}

func noCheck(string, string) error { return nil }

func startRun(ctx context.Context, deps Deps) <-chan error {
	errc := make(chan error, 1)
	go func() { errc <- Run(ctx, testConfig(), discard, deps) }()
	return errc
}

func waitErr(t *testing.T, errc <-chan error) error {
	t.Helper()
	select {
	case err := <-errc:
		return err
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not return within 2s")
		return nil
	}
}

func deps(d *fakeDisplay, tch TouchSource, m fakeMatches) Deps {
	return Deps{
		Check:   noCheck,
		Touch:   tch,
		Matches: m,
		Display: func() (display.Display, error) { return d, nil },
	}
}

func TestRunDotsFollowFrames(t *testing.T) {
	d := newFakeDisplay()
	rng := touch.Range{MinX: 0, MaxX: 100, MinY: 0, MaxY: 100}
	tch := &fakeTouch{rng: &rng, frames: []touch.Frame{{Contacts: []touch.Point{{X: 10, Y: 20}, {X: 80, Y: 90}}}}}
	errc := startRun(context.Background(), deps(d, tch, fakeMatches{}))
	d.waitScene(t, func(s display.Scene) bool { return len(s.Dots) == 2 })
	close(d.done)
	if err := waitErr(t, errc); err != nil {
		t.Errorf("err = %v, want nil", err)
	}
	if d.closed != 1 {
		t.Errorf("Close called %d times, want 1", d.closed)
	}
}

func TestRunTextFollowsMatches(t *testing.T) {
	d := newFakeDisplay()
	m := fakeMatches{events: []input.Event{
		{Kind: input.SwipeBegin, Fingers: 3},
		{Kind: input.SwipeUpdate, Fingers: 3, Dx: 150},
		{Kind: input.SwipeEnd, Fingers: 3},
	}}
	errc := startRun(context.Background(), deps(d, &fakeTouch{}, m))
	d.waitScene(t, func(s display.Scene) bool { return s.Text == "last match: swipe3_e (#1)" })
	close(d.done)
	if err := waitErr(t, errc); err != nil {
		t.Errorf("err = %v, want nil", err)
	}
}

func TestRunCancelReturnsNil(t *testing.T) {
	d := newFakeDisplay()
	ctx, cancel := context.WithCancel(context.Background())
	errc := startRun(ctx, deps(d, &fakeTouch{}, fakeMatches{}))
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

func TestRunTouchEndedReturnsError(t *testing.T) {
	d := newFakeDisplay()
	errc := startRun(context.Background(), deps(d, &fakeTouch{err: touch.ErrDeviceEnded}, fakeMatches{}))
	if err := waitErr(t, errc); !errors.Is(err, touch.ErrDeviceEnded) {
		t.Errorf("err = %v, want ErrDeviceEnded", err)
	}
}

func TestRunMatchesEndedReturnsError(t *testing.T) {
	d := newFakeDisplay()
	errc := startRun(context.Background(), deps(d, &fakeTouch{}, fakeMatches{err: input.ErrStreamEnded}))
	if err := waitErr(t, errc); !errors.Is(err, input.ErrStreamEnded) {
		t.Errorf("err = %v, want ErrStreamEnded", err)
	}
}

func TestRunDisplayFailureReturnsError(t *testing.T) {
	d := newFakeDisplay()
	d.closeErr = errors.New("X connection lost")
	errc := startRun(context.Background(), deps(d, &fakeTouch{}, fakeMatches{}))
	close(d.done)
	err := waitErr(t, errc)
	if err == nil || err.Error() != "X connection lost" {
		t.Errorf("err = %v, want X connection lost", err)
	}
}

func TestRunSlowDisplayShowsLatestFrame(t *testing.T) {
	d := newFakeDisplay()
	d.showDelay = 30 * time.Millisecond
	rng := touch.Range{MinX: 0, MaxX: 499, MinY: 0, MaxY: 100}
	frames := make([]touch.Frame, 500)
	for i := range frames {
		frames[i] = touch.Frame{Contacts: []touch.Point{{X: int32(i), Y: 50}}}
	}
	tch := &fakeTouch{rng: &rng, frames: frames}
	errc := startRun(context.Background(), deps(d, tch, fakeMatches{}))
	d.waitScene(t, func(s display.Scene) bool { return len(s.Dots) == 1 && s.Dots[0].X == 1 })
	if st := tch.totalSend(); st >= time.Second {
		t.Errorf("total send time %v, want < 1s", st)
	}
	close(d.done)
	if err := waitErr(t, errc); err != nil {
		t.Errorf("err = %v, want nil", err)
	}
}

func TestRunThrottle(t *testing.T) {
	d := newFakeDisplay()
	rng := touch.Range{MinX: 0, MaxX: 49, MinY: 0, MaxY: 100}
	frames := make([]touch.Frame, 50)
	for i := range frames {
		frames[i] = touch.Frame{Contacts: []touch.Point{{X: int32(i), Y: 50}}}
	}
	start := time.Now()
	errc := startRun(context.Background(), deps(d, &fakeTouch{rng: &rng, frames: frames}, fakeMatches{}))
	d.waitScene(t, func(s display.Scene) bool { return len(s.Dots) == 1 && s.Dots[0].X == 1 })
	close(d.done)
	if err := waitErr(t, errc); err != nil {
		t.Errorf("err = %v, want nil", err)
	}
	elapsed := time.Since(start)
	_, n := d.last()
	if limit := int(elapsed/showInterval) + 2; n > limit {
		t.Errorf("%d Show calls in %v, want at most %d", n, elapsed, limit)
	}
}

func TestRunCheckFailure(t *testing.T) {
	called := false
	err := Run(context.Background(), testConfig(), discard, Deps{
		Check:   func(string, string) error { return errors.New("no libinput") },
		Touch:   &fakeTouch{},
		Matches: fakeMatches{},
		Display: func() (display.Display, error) { called = true; return newFakeDisplay(), nil },
	})
	if err == nil || !strings.Contains(err.Error(), "input unavailable") {
		t.Errorf("err = %v, want input unavailable", err)
	}
	if called {
		t.Error("display factory called after failed check")
	}
}

func TestMatchFeedDropsWhenFull(t *testing.T) {
	f := make(MatchFeed, 1)
	f.Dispatch("a")
	f.Dispatch("b") // must not block
	if got := <-f; got != "a" {
		t.Errorf("got %q, want a", got)
	}
}
