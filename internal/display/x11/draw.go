package x11

import "tpswipe/internal/display"

// drawPlan is what one redraw sends: an optional full clear, the old dot
// boxes and text strip to erase, the new dot boxes and the text line.
type drawPlan struct {
	clearAll     bool
	erase        []rect
	dots         []rect
	text         string
	textX, textY int16
	textErase    rect
}

// planDraw lays out scene s in a w×h window. prevDots are the boxes drawn
// last time; they are erased unless full is set, in which case the whole
// window is cleared instead.
func planDraw(prevDots []rect, s display.Scene, w, h int, full bool) drawPlan {
	x, y, fw, fh := display.Fit(s.Aspect, w, h)
	r := max(2, int(0.015*float64(min(fw, fh))))
	p := drawPlan{
		clearAll:  full,
		text:      s.Text,
		textX:     8,
		textY:     int16(h - 8),
		textErase: rect{x: 0, y: int16(h - 20), w: uint16(w), h: 20},
	}
	if !full {
		p.erase = prevDots
	}
	for _, d := range s.Dots {
		cx := int(float64(x) + d.X*float64(fw))
		cy := int(float64(y) + d.Y*float64(fh))
		p.dots = append(p.dots, rect{x: int16(cx - r), y: int16(cy - r), w: uint16(2 * r), h: uint16(2 * r)})
	}
	return p
}
