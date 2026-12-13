// Package matcher recognises swipe gestures from a stream of swipe events.
// It is a pure state machine: no I/O, no goroutines.
package matcher

import (
	"fmt"
	"math"

	"tpswipe/internal/input"
)

// Direction is the way the fingers moved.
type Direction string

const (
	North Direction = "n"
	East  Direction = "e"
	South Direction = "s"
	West  Direction = "w"
)

// Match is a recognised gesture.
type Match struct {
	Fingers   int
	Direction Direction
}

// Name is the config key for the gesture, e.g. "swipe3_n" or "swipe4_e".
func (m Match) Name() string { return fmt.Sprintf("swipe%d_%s", m.Fingers, m.Direction) }

// accepted lists the finger counts that can form a gesture. Two-finger
// movement is scrolling and never matches.
var accepted = map[int]bool{3: true, 4: true}

// Matcher accumulates one swipe at a time.
type Matcher struct {
	minDistance float64
	open        bool
	fingers     int
	dx, dy      float64
}

// New returns a Matcher for 3- and 4-finger swipes of at least minDistance
// unaccelerated units.
func New(minDistance float64) *Matcher { return &Matcher{minDistance: minDistance} }

// Feed consumes one event. It returns ok=true with the match when a swipe
// completes, and a non-empty reason when a swipe ends without matching.
func (m *Matcher) Feed(e input.Event) (match Match, ok bool, reason string) {
	switch e.Kind {
	case input.SwipeBegin:
		if m.open {
			reason = "restarted"
		}
		*m = Matcher{minDistance: m.minDistance, open: true, fingers: e.Fingers}
		return Match{}, false, reason
	case input.SwipeUpdate:
		if m.open {
			m.dx += e.Dx
			m.dy += e.Dy
		}
		return Match{}, false, ""
	case input.SwipeEnd:
		defer func() { m.open = false }()
		return m.end(e)
	}
	return Match{}, false, ""
}

func (m *Matcher) end(e input.Event) (Match, bool, string) {
	switch dist := math.Hypot(m.dx, m.dy); {
	case !m.open:
		return Match{}, false, "end without begin"
	case e.Cancelled:
		return Match{}, false, "cancelled"
	case !accepted[m.fingers]:
		return Match{}, false, fmt.Sprintf("fingers=%d", m.fingers)
	case dist < m.minDistance:
		return Match{}, false, fmt.Sprintf("distance %.1f < %g", dist, m.minDistance)
	}
	return Match{Fingers: m.fingers, Direction: direction(m.dx, m.dy)}, true, ""
}

// direction picks the dominant axis; ties go to the vertical axis.
func direction(dx, dy float64) Direction {
	if math.Abs(dy) >= math.Abs(dx) {
		if dy < 0 {
			return North
		}
		return South
	}
	if dx > 0 {
		return East
	}
	return West
}
