// Package input checks touchpad availability and turns `libinput debug-events`
// output into typed swipe events.
package input

import "time"

// Kind is the type of a swipe event.
type Kind int

const (
	SwipeBegin Kind = iota + 1
	SwipeUpdate
	SwipeEnd
)

func (k Kind) String() string {
	switch k {
	case SwipeBegin:
		return "begin"
	case SwipeUpdate:
		return "update"
	case SwipeEnd:
		return "end"
	}
	return "unknown"
}

// Event is one parsed GESTURE_SWIPE_* line.
type Event struct {
	Kind      Kind
	Time      time.Duration // since libinput started
	Fingers   int
	Dx, Dy    float64 // unaccelerated deltas; zero unless SwipeUpdate
	Cancelled bool    // SwipeEnd only
}
