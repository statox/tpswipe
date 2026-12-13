// Package controller connects the input stream, the matcher and the actions.
package controller

import (
	"context"
	"log/slog"

	"tpswipe/internal/input"
	"tpswipe/internal/matcher"
)

// Source produces swipe events until ctx is done or the stream ends.
type Source interface {
	Run(ctx context.Context, out chan<- input.Event) error
}

// Dispatcher receives the names of matched gestures.
type Dispatcher interface {
	Dispatch(name string)
}

// Run feeds every event from src to m and dispatches each match to d. It
// returns the source's error once the stream is drained: nil after ctx is
// cancelled, input.ErrStreamEnded if libinput exits.
func Run(ctx context.Context, src Source, m *matcher.Matcher, d Dispatcher, log *slog.Logger) error {
	events := make(chan input.Event, 64)
	var srcErr error
	go func() {
		defer close(events)
		srcErr = src.Run(ctx, events)
	}()

	for e := range events {
		log.Debug("event", "kind", e.Kind, "fingers", e.Fingers, "dx", e.Dx, "dy", e.Dy, "cancelled", e.Cancelled)
		match, ok, reason := m.Feed(e)
		if ok {
			log.Info("swipe matched", "gesture", match.Name())
			d.Dispatch(match.Name())
		} else if reason != "" {
			log.Debug("swipe ignored", "reason", reason)
		}
	}
	return srcErr
}
