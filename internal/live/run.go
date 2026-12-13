package live

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"tpswipe/internal/config"
	"tpswipe/internal/controller"
	"tpswipe/internal/display"
	"tpswipe/internal/input"
	"tpswipe/internal/matcher"
	"tpswipe/internal/touch"
)

// showInterval is the minimum time between two Show calls.
const showInterval = 16 * time.Millisecond

// TouchSource streams the pad range and touch frames until ctx is done.
type TouchSource interface {
	Run(ctx context.Context, ranges chan<- touch.Range, out chan<- touch.Frame) error
}

// Deps lets tests replace the real input check and sources. Nil Check, Touch
// and Matches use the real implementations; Display is required.
type Deps struct {
	Check   func(libinputPath, device string) error
	Touch   TouchSource
	Matches controller.Source
	Display func() (display.Display, error)
}

// MatchFeed carries matched swipe names to the live loop.
type MatchFeed chan string

// Dispatch sends name without blocking, dropping it when the feed is full.
func (f MatchFeed) Dispatch(name string) {
	select {
	case f <- name:
	default:
	}
}

// Run shows touchpad fingers and the last matched swipe until the display is
// closed (returns Close's error: nil for a user close), SIGINT/SIGTERM or ctx
// cancellation (returns nil), or a source ends (returns its error).
func Run(ctx context.Context, cfg config.Config, log *slog.Logger, deps Deps) error {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	deps = withDefaults(deps, cfg, log)
	if err := deps.Check(cfg.LibinputPath, cfg.Device); err != nil {
		return fmt.Errorf("input unavailable: %w", err)
	}

	d, err := deps.Display()
	if err != nil {
		return err
	}
	closed := false
	defer func() {
		if !closed {
			d.Close()
		}
	}()

	inner, cancel := context.WithCancel(ctx)
	ranges := make(chan touch.Range, 1)
	frames := make(chan touch.Frame, 64)
	feed := make(MatchFeed, 16)
	touchErr := make(chan error, 1)
	matchErr := make(chan error, 1)
	go func() { touchErr <- deps.Touch.Run(inner, ranges, frames) }()
	go func() {
		matchErr <- controller.Run(inner, deps.Matches, matcher.New(cfg.MinDistance), feed, log)
	}()
	// Runs before the display's Close: stop both sources and drain their
	// channels until each has returned.
	defer func() {
		cancel()
		for touchErr != nil || matchErr != nil {
			select {
			case <-touchErr:
				touchErr = nil
			case <-matchErr:
				matchErr = nil
			case <-ranges:
			case <-frames:
			case <-feed:
			}
		}
	}()

	l := loop{d: d, model: NewModel(cfg.Actions), timer: time.NewTimer(0)}
	l.timer.Stop()
	defer l.timer.Stop()
	l.dirty = true
	if err := l.show(); err != nil {
		return err
	}

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-d.Done():
			closed = true
			return d.Close()
		case err := <-touchErr:
			touchErr = nil
			return sourceEnded(ctx, "touch", err)
		case err := <-matchErr:
			matchErr = nil
			return sourceEnded(ctx, "libinput", err)
		case r := <-ranges:
			l.model = l.model.WithRange(r)
			l.dirty = true
		case f := <-frames:
			l.model = l.model.WithFrame(f)
			l.dirty = true
		case name := <-feed:
			l.model = l.model.WithMatch(name)
			l.dirty = true
		case <-l.timerC:
			l.timerC = nil
		}
		if err := l.show(); err != nil {
			return err
		}
	}
}

// sourceEnded maps a source's return value to Run's result.
func sourceEnded(ctx context.Context, name string, err error) error {
	if ctx.Err() != nil {
		return nil
	}
	if err == nil {
		return errors.New(name + " source stopped unexpectedly")
	}
	return err
}

// loop holds the throttled display state of Run.
type loop struct {
	d        display.Display
	model    Model
	dirty    bool
	lastShow time.Time
	timer    *time.Timer
	timerC   <-chan time.Time // nil when the timer is not armed
}

// show draws the model if it changed and showInterval has passed since the
// last Show; otherwise it arms the timer for the remainder.
func (l *loop) show() error {
	if !l.dirty {
		return nil
	}
	if wait := showInterval - time.Since(l.lastShow); wait > 0 {
		if l.timerC == nil {
			l.timer.Reset(wait)
			l.timerC = l.timer.C
		}
		return nil
	}
	if l.timerC != nil {
		l.timer.Stop()
		l.timerC = nil
	}
	if err := l.d.Show(l.model.Scene()); err != nil {
		return err
	}
	l.lastShow = time.Now()
	l.dirty = false
	return nil
}

func withDefaults(deps Deps, cfg config.Config, log *slog.Logger) Deps {
	if deps.Check == nil {
		deps.Check = input.CheckAvailability
	}
	if deps.Touch == nil {
		deps.Touch = touch.Source{Device: cfg.Device, Log: log}
	}
	if deps.Matches == nil {
		deps.Matches = input.Command{LibinputPath: cfg.LibinputPath, Device: cfg.Device, Log: log}
	}
	return deps
}
