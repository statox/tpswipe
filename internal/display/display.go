// Package display defines the backend-neutral contract for drawing a live
// touchpad view. It holds the scene types and the Display interface that
// concrete backends (such as the X11 window) implement. It imports nothing
// project-internal.
package display

// Dot is a finger position. X and Y are in 0..1, with the origin at the
// top-left of the pad.
type Dot struct{ X, Y float64 }

// Scene is one frame of the live view.
type Scene struct {
	Aspect float64 // pad width divided by height
	Dots   []Dot
	Text   string
}

// Display draws Scenes to some output.
type Display interface {
	// Show replaces the currently drawn scene.
	Show(Scene) error
	// Done is closed on user close, key press, or connection loss.
	Done() <-chan struct{}
	// Close releases the display. It returns nil after a user close and the
	// cause after a failure.
	Close() error
}

// Fit returns the largest box with the given aspect ratio that fits in w×h,
// centred within it. Values are truncated to int, and fw and fh are at least 1.
func Fit(aspect float64, w, h int) (x, y, fw, fh int) {
	if float64(w) > aspect*float64(h) {
		fh = h
		fw = int(float64(h) * aspect)
	} else {
		fw = w
		fh = int(float64(w) / aspect)
	}
	fw = max(fw, 1)
	fh = max(fh, 1)
	x = (w - fw) / 2
	y = (h - fh) / 2
	return x, y, fw, fh
}
