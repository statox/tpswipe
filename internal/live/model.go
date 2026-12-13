// Package live turns touchpad frames and matched swipes into display scenes.
package live

import (
	"fmt"
	"maps"
	"slices"

	"tpswipe/internal/display"
	"tpswipe/internal/touch"
)

const fallbackAspect = 1.65

// Model is an immutable view model. Every With* method returns a new value.
type Model struct {
	contacts  []touch.Point
	lastMatch string
	count     int
	rng       touch.Range
	hasRange  bool
	seen      bool
	minX      int32
	maxX      int32
	minY      int32
	maxY      int32
	bound     map[string]string
}

// NewModel returns a Model; actions is the set of bound swipe names.
func NewModel(actions map[string]string) Model {
	return Model{bound: maps.Clone(actions)}
}

// WithFrame returns a Model showing the frame's contacts.
func (m Model) WithFrame(f touch.Frame) Model {
	m.contacts = slices.Clone(f.Contacts)
	for _, p := range m.contacts {
		if !m.seen {
			m.seen = true
			m.minX, m.maxX, m.minY, m.maxY = p.X, p.X, p.Y, p.Y
			continue
		}
		m.minX, m.maxX = min(m.minX, p.X), max(m.maxX, p.X)
		m.minY, m.maxY = min(m.minY, p.Y), max(m.maxY, p.Y)
	}
	return m
}

// WithMatch returns a Model recording a matched swipe.
func (m Model) WithMatch(name string) Model {
	m.lastMatch = name
	m.count++
	return m
}

// WithRange returns a Model normalising against the pad range.
func (m Model) WithRange(r touch.Range) Model {
	m.rng = r
	m.hasRange = true
	return m
}

// Scene builds the scene to draw.
func (m Model) Scene() display.Scene {
	s := display.Scene{Aspect: fallbackAspect, Text: "last match: -"}
	if m.hasRange {
		if a := m.rng.Aspect(); a > 0 {
			s.Aspect = a
		}
	}
	if m.count > 0 {
		s.Text = fmt.Sprintf("last match: %s (#%d)", m.lastMatch, m.count)
		if _, ok := m.bound[m.lastMatch]; !ok {
			s.Text += " - no action"
		}
	}
	for _, p := range m.contacts {
		lo, hi := m.minX, m.maxX
		loY, hiY := m.minY, m.maxY
		if m.hasRange {
			lo, hi, loY, hiY = m.rng.MinX, m.rng.MaxX, m.rng.MinY, m.rng.MaxY
		}
		s.Dots = append(s.Dots, display.Dot{X: norm(p.X, lo, hi), Y: norm(p.Y, loY, hiY)})
	}
	return s
}

func norm(v, lo, hi int32) float64 {
	if hi == lo {
		return 0.5
	}
	return min(max((float64(v)-float64(lo))/(float64(hi)-float64(lo)), 0), 1)
}
