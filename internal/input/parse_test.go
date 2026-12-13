package input

import (
	"bufio"
	"math"
	"os"
	"testing"
	"time"
)

func floatEq(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func TestParseLine(t *testing.T) {
	tests := []struct {
		name string
		line string
		want Event
		ok   bool
	}{
		{"begin", " event4   GESTURE_SWIPE_BEGIN     +9.189s\t3",
			Event{Kind: SwipeBegin, Time: 9189 * time.Millisecond, Fingers: 3}, true},
		{"update negative dy", " event4   GESTURE_SWIPE_UPDATE    +9.189s\t3  0.22/-2.55 ( 0.23/-2.74 unaccelerated)",
			Event{Kind: SwipeUpdate, Time: 9189 * time.Millisecond, Fingers: 3, Dx: 0.23, Dy: -2.74}, true},
		{"update spaced positive", " event4   GESTURE_SWIPE_UPDATE    +9.041s\t3  0.00/ 0.14 ( 0.00/ 0.22 unaccelerated)",
			Event{Kind: SwipeUpdate, Time: 9041 * time.Millisecond, Fingers: 3, Dx: 0, Dy: 0.22}, true},
		{"update negative dx", " event4   GESTURE_SWIPE_UPDATE    +1.000s\t3 -1.50/ 2.00 (-1.75/ 2.25 unaccelerated)",
			Event{Kind: SwipeUpdate, Time: time.Second, Fingers: 3, Dx: -1.75, Dy: 2.25}, true},
		{"end", " event4   GESTURE_SWIPE_END       +9.322s\t3",
			Event{Kind: SwipeEnd, Time: 9322 * time.Millisecond, Fingers: 3}, true},
		{"end cancelled", " event4   GESTURE_SWIPE_END       +23.667s\t3 cancelled",
			Event{Kind: SwipeEnd, Time: 23667 * time.Millisecond, Fingers: 3, Cancelled: true}, true},
		{"device added", "-event4   DEVICE_ADDED            VEN_04F3:00 04F3:31D1 Touchpad    seat0 default group1  cap:pg", Event{}, false},
		{"pointer motion", " event4   POINTER_MOTION          +9.015s\t  0.00/ -0.38 ( +0.00/ -1.88)", Event{}, false},
		{"hold begin", " event4   GESTURE_HOLD_BEGIN      +23.070s\t3", Event{}, false},
		{"hold end cancelled", " event4   GESTURE_HOLD_END        +23.246s\t3 cancelled", Event{}, false},
		{"empty", "", Event{}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok, err := ParseLine(tt.line)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if ok != tt.ok {
				t.Fatalf("ok = %v, want %v", ok, tt.ok)
			}
			if got.Kind != tt.want.Kind || got.Time != tt.want.Time || got.Fingers != tt.want.Fingers ||
				got.Cancelled != tt.want.Cancelled || !floatEq(got.Dx, tt.want.Dx) || !floatEq(got.Dy, tt.want.Dy) {
				t.Fatalf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestParseLineErrors(t *testing.T) {
	lines := []string{
		" event4   GESTURE_SWIPE_BEGIN     +x.s\t3",
		" event4   GESTURE_SWIPE_BEGIN     +1.0s\tthree",
		" event4   GESTURE_SWIPE_UPDATE    +1.0s\t3  0.1/0.2",
		" event4   GESTURE_SWIPE_UPDATE    +1.0s\t3 ( a/ b unaccelerated)",
	}
	for _, line := range lines {
		if _, _, err := ParseLine(line); err == nil {
			t.Errorf("expected error for %q", line)
		}
	}
}

func TestParseHostCapture(t *testing.T) {
	f, err := os.Open("../../testdata/host-capture.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	counts := map[Kind]int{}
	cancelled, skipped := 0, 0
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		ev, ok, err := ParseLine(sc.Text())
		if err != nil {
			t.Fatalf("parse error: %v", err)
		}
		if !ok {
			skipped++
			continue
		}
		counts[ev.Kind]++
		if ev.Cancelled {
			cancelled++
		}
	}
	if counts[SwipeBegin] != 5 || counts[SwipeUpdate] != 134 || counts[SwipeEnd] != 5 {
		t.Errorf("counts = %v, want begin=5 update=134 end=5", counts)
	}
	if cancelled != 1 {
		t.Errorf("cancelled = %d, want 1", cancelled)
	}
	if skipped != 27 {
		t.Errorf("skipped = %d, want 27", skipped)
	}
}
