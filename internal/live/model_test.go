package live

import (
	"testing"

	"tpswipe/internal/display"
	"tpswipe/internal/touch"
)

func TestModelInitialScene(t *testing.T) {
	s := NewModel(nil).Scene()
	if s.Text != "last match: -" || len(s.Dots) != 0 || s.Aspect != 1.65 {
		t.Fatalf("got %+v", s)
	}
}

func TestModelMatchText(t *testing.T) {
	m := NewModel(map[string]string{"swipe3_e": "x"}).WithMatch("swipe3_e")
	if got := m.Scene().Text; got != "last match: swipe3_e (#1)" {
		t.Fatalf("got %q", got)
	}
	m = m.WithMatch("swipe3_n")
	if got := m.Scene().Text; got != "last match: swipe3_n (#2) - no action" {
		t.Fatalf("got %q", got)
	}
}

func TestModelWithRange(t *testing.T) {
	m := NewModel(nil).WithRange(touch.Range{MinX: 0, MaxX: 1000, MinY: 0, MaxY: 500, ResX: 10, ResY: 10}).
		WithFrame(touch.Frame{Contacts: []touch.Point{{X: 250, Y: 500}, {X: 5000, Y: -3}}})
	s := m.Scene()
	if s.Aspect != 2.0 {
		t.Fatalf("aspect %v", s.Aspect)
	}
	want := []display.Dot{{X: 0.25, Y: 1.0}, {X: 1.0, Y: 0}}
	if len(s.Dots) != 2 || s.Dots[0] != want[0] || s.Dots[1] != want[1] {
		t.Fatalf("got %v", s.Dots)
	}
}

func TestModelFallbackBoundingBox(t *testing.T) {
	m := NewModel(nil).WithFrame(touch.Frame{Contacts: []touch.Point{{X: 100, Y: 100}}})
	if d := m.Scene().Dots; len(d) != 1 || d[0] != (display.Dot{X: 0.5, Y: 0.5}) {
		t.Fatalf("got %v", d)
	}
	m = m.WithFrame(touch.Frame{Contacts: []touch.Point{{X: 100, Y: 100}, {X: 300, Y: 500}}})
	d := m.Scene().Dots
	if len(d) != 2 || d[0] != (display.Dot{}) || d[1] != (display.Dot{X: 1, Y: 1}) {
		t.Fatalf("got %v", d)
	}
}

func TestModelImmutable(t *testing.T) {
	m := NewModel(nil)
	f := touch.Frame{Contacts: []touch.Point{{X: 100, Y: 100}}}
	m2 := m.WithFrame(f)
	f.Contacts[0] = touch.Point{X: 999, Y: 999}
	if len(m.Scene().Dots) != 0 {
		t.Fatal("receiver mutated")
	}
	m3 := m2.WithFrame(touch.Frame{Contacts: []touch.Point{{X: 1, Y: 1}, {X: 3, Y: 3}}})
	if d := m2.Scene().Dots; len(d) != 1 || d[0] != (display.Dot{X: 0.5, Y: 0.5}) {
		t.Fatalf("m2 changed: %v", d)
	}
	_ = m3
}
