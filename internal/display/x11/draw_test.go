package x11

import (
	"slices"
	"testing"

	"tpswipe/internal/display"
)

func TestPlanDrawDots(t *testing.T) {
	s := display.Scene{Aspect: 1.65, Dots: []display.Dot{{X: 0.5, Y: 0.5}}, Text: "hi"}
	p := planDraw(nil, s, 660, 400, false)
	want := []rect{{x: 330 - 6, y: 200 - 6, w: 12, h: 12}}
	if !slices.Equal(p.dots, want) {
		t.Errorf("dots = %+v, want %+v", p.dots, want)
	}
	if p.text != "hi" || p.textX != 8 || p.textY != 392 {
		t.Errorf("text = %q at (%d,%d), want \"hi\" at (8,392)", p.text, p.textX, p.textY)
	}
	if want := (rect{x: 0, y: 380, w: 660, h: 20}); p.textErase != want {
		t.Errorf("textErase = %+v, want %+v", p.textErase, want)
	}
}

func TestPlanDrawMinimumRadius(t *testing.T) {
	p := planDraw(nil, display.Scene{Aspect: 1, Dots: []display.Dot{{X: 0, Y: 0}}}, 100, 100, false)
	if want := []rect{{x: -2, y: -2, w: 4, h: 4}}; !slices.Equal(p.dots, want) {
		t.Errorf("dots = %+v, want %+v", p.dots, want)
	}
}

func TestPlanDrawErasesPrevious(t *testing.T) {
	prev := []rect{{1, 2, 12, 12}, {30, 40, 12, 12}}
	s := display.Scene{Aspect: 1.65}

	p := planDraw(prev, s, 660, 400, false)
	if p.clearAll {
		t.Error("clearAll set when not full")
	}
	if !slices.Equal(p.erase, prev) {
		t.Errorf("erase = %+v, want %+v", p.erase, prev)
	}

	p = planDraw(prev, s, 660, 400, true)
	if !p.clearAll {
		t.Error("clearAll not set when full")
	}
	if len(p.erase) != 0 {
		t.Errorf("erase = %+v, want none when full", p.erase)
	}
}
