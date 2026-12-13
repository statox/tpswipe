package input

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

var swipeKinds = map[string]Kind{
	"GESTURE_SWIPE_BEGIN":  SwipeBegin,
	"GESTURE_SWIPE_UPDATE": SwipeUpdate,
	"GESTURE_SWIPE_END":    SwipeEnd,
}

// ParseLine parses one line of `libinput debug-events` output.
// It returns ok=false for lines that are not swipe events, and an error for
// swipe lines it cannot parse.
func ParseLine(line string) (ev Event, ok bool, err error) {
	fields := strings.Fields(line)
	if len(fields) < 2 {
		return Event{}, false, nil
	}
	kind, isSwipe := swipeKinds[fields[1]]
	if !isSwipe {
		return Event{}, false, nil
	}
	if len(fields) < 4 {
		return Event{}, false, fmt.Errorf("truncated swipe line: %q", line)
	}
	ts, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimPrefix(fields[2], "+"), "s"), 64)
	if err != nil {
		return Event{}, false, fmt.Errorf("bad timestamp in %q: %w", line, err)
	}
	fingers, err := strconv.Atoi(fields[3])
	if err != nil {
		return Event{}, false, fmt.Errorf("bad finger count in %q: %w", line, err)
	}
	ev = Event{Kind: kind, Time: time.Duration(ts * float64(time.Second)), Fingers: fingers}
	switch kind {
	case SwipeEnd:
		ev.Cancelled = len(fields) > 4 && fields[4] == "cancelled"
	case SwipeUpdate:
		if ev.Dx, ev.Dy, err = parseUnaccelerated(line); err != nil {
			return Event{}, false, err
		}
	}
	return ev, true, nil
}

// parseUnaccelerated extracts dx/dy from "( 0.23/-2.74 unaccelerated)".
func parseUnaccelerated(line string) (dx, dy float64, err error) {
	open, end := strings.IndexByte(line, '('), strings.IndexByte(line, ')')
	if open < 0 || end < open {
		return 0, 0, fmt.Errorf("missing unaccelerated deltas in %q", line)
	}
	inner := strings.TrimSpace(strings.Replace(line[open+1:end], "unaccelerated", "", 1))
	x, y, found := strings.Cut(inner, "/")
	if !found {
		return 0, 0, fmt.Errorf("bad deltas in %q", line)
	}
	if dx, err = strconv.ParseFloat(strings.TrimSpace(x), 64); err != nil {
		return 0, 0, fmt.Errorf("bad dx in %q: %w", line, err)
	}
	if dy, err = strconv.ParseFloat(strings.TrimSpace(y), 64); err != nil {
		return 0, 0, fmt.Errorf("bad dy in %q: %w", line, err)
	}
	return dx, dy, nil
}
