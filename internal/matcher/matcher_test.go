package matcher

import (
	"bufio"
	"os"
	"slices"
	"strings"
	"testing"

	"tpswipe/internal/input"
)

func swipe(fingers int, dx, dy float64, cancelled bool) []input.Event {
	return []input.Event{
		{Kind: input.SwipeBegin, Fingers: fingers},
		{Kind: input.SwipeUpdate, Fingers: fingers, Dx: dx / 2, Dy: dy / 2},
		{Kind: input.SwipeUpdate, Fingers: fingers, Dx: dx / 2, Dy: dy / 2},
		{Kind: input.SwipeEnd, Fingers: fingers, Cancelled: cancelled},
	}
}

// feedAll returns the matches and the last non-empty reason.
func feedAll(m *Matcher, events []input.Event) (names []string, reason string) {
	for _, e := range events {
		match, ok, r := m.Feed(e)
		if ok {
			names = append(names, match.Name())
		}
		if r != "" {
			reason = r
		}
	}
	return names, reason
}

func TestFeedDirections(t *testing.T) {
	tests := []struct {
		dx, dy float64
		want   string
	}{
		{25.7, -221.8, "swipe3_n"},
		{148.4, 26.7, "swipe3_e"},
		{-23.5, 207.9, "swipe3_s"},
		{-173.8, -69.9, "swipe3_w"},
	}
	for _, tt := range tests {
		names, _ := feedAll(New(50), swipe(3, tt.dx, tt.dy, false))
		if !slices.Equal(names, []string{tt.want}) {
			t.Errorf("(%v,%v): got %v, want [%s]", tt.dx, tt.dy, names, tt.want)
		}
	}
}

func TestFeedFourFingerDirections(t *testing.T) {
	tests := []struct {
		dx, dy float64
		want   string
	}{
		{25.7, -221.8, "swipe4_n"},
		{148.4, 26.7, "swipe4_e"},
		{-23.5, 207.9, "swipe4_s"},
		{-173.8, -69.9, "swipe4_w"},
	}
	for _, tt := range tests {
		names, _ := feedAll(New(50), swipe(4, tt.dx, tt.dy, false))
		if !slices.Equal(names, []string{tt.want}) {
			t.Errorf("(%v,%v): got %v, want [%s]", tt.dx, tt.dy, names, tt.want)
		}
	}
}

// Each swipe is judged by the finger count of its own BEGIN.
func TestFeedFingerCountFromBegin(t *testing.T) {
	events := []input.Event{
		{Kind: input.SwipeBegin, Fingers: 3},
		{Kind: input.SwipeUpdate, Fingers: 3, Dy: -200},
		{Kind: input.SwipeBegin, Fingers: 4},
		{Kind: input.SwipeUpdate, Fingers: 4, Dx: 150},
		{Kind: input.SwipeEnd, Fingers: 4},
	}
	if names, _ := feedAll(New(50), events); !slices.Equal(names, []string{"swipe4_e"}) {
		t.Errorf("got %v, want [swipe4_e]", names)
	}
}

func TestFeedTieIsVertical(t *testing.T) {
	if names, _ := feedAll(New(50), swipe(3, 40, -40, false)); !slices.Equal(names, []string{"swipe3_n"}) {
		t.Errorf("(40,-40): got %v, want [swipe3_n]", names)
	}
	if names, _ := feedAll(New(50), swipe(3, -60, 60, false)); !slices.Equal(names, []string{"swipe3_s"}) {
		t.Errorf("(-60,60): got %v, want [swipe3_s]", names)
	}
}

func TestFeedNoMatch(t *testing.T) {
	tests := []struct {
		name   string
		events []input.Event
		reason string
	}{
		{"cancelled", swipe(3, 0, -200, true), "cancelled"},
		{"two fingers", swipe(2, 0, -200, false), "fingers=2"},
		{"five fingers", swipe(5, 0, -200, false), "fingers=5"},
		{"too short", swipe(3, 20, 20, false), "distance 28.3 < 50"},
		{"orphan end", []input.Event{{Kind: input.SwipeEnd, Fingers: 3}}, "end without begin"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			names, reason := feedAll(New(50), tt.events)
			if len(names) != 0 {
				t.Fatalf("unexpected matches %v", names)
			}
			if !strings.Contains(reason, tt.reason) {
				t.Fatalf("reason = %q, want it to contain %q", reason, tt.reason)
			}
		})
	}
}

func TestFeedBeginWhileOpenRestarts(t *testing.T) {
	events := []input.Event{
		{Kind: input.SwipeBegin, Fingers: 3},
		{Kind: input.SwipeUpdate, Fingers: 3, Dy: -200},
		{Kind: input.SwipeBegin, Fingers: 3},
		{Kind: input.SwipeUpdate, Fingers: 3, Dx: 100},
		{Kind: input.SwipeEnd, Fingers: 3},
	}
	if names, _ := feedAll(New(50), events); !slices.Equal(names, []string{"swipe3_e"}) {
		t.Errorf("got %v, want [swipe3_e]", names)
	}
}

// captureMatches replays a recorded libinput capture through New(50).
func captureMatches(t *testing.T, path string) []string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var events []input.Event
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if ev, ok, err := input.ParseLine(sc.Text()); err == nil && ok {
			events = append(events, ev)
		}
	}
	names, _ := feedAll(New(50), events)
	return names
}

func TestFeedHostCapture(t *testing.T) {
	want := []string{"swipe3_n", "swipe3_e", "swipe3_s", "swipe3_w"}
	if got := captureMatches(t, "../../testdata/host-capture.txt"); !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestFeedHostCapture4f(t *testing.T) {
	want := []string{"swipe4_n", "swipe4_e", "swipe4_s", "swipe4_w"}
	if got := captureMatches(t, "../../testdata/host-capture-4f.txt"); !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
