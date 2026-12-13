package display

import "testing"

func TestFit(t *testing.T) {
	tests := []struct {
		name           string
		aspect         float64
		w, h           int
		wx, wy, wf, wh int
	}{
		{"wide box fills width", 2, 200, 100, 0, 0, 200, 100},
		{"tall box letterboxes top and bottom", 2, 200, 200, 0, 50, 200, 100},
		{"narrow box pillarboxes sides", 1, 300, 100, 100, 0, 100, 100},
		{"initial window matches aspect", 1.65, 660, 400, 0, 0, 660, 400},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			x, y, fw, fh := Fit(tt.aspect, tt.w, tt.h)
			if x != tt.wx || y != tt.wy || fw != tt.wf || fh != tt.wh {
				t.Errorf("Fit(%v, %d, %d) = (%d, %d, %d, %d), want (%d, %d, %d, %d)",
					tt.aspect, tt.w, tt.h, x, y, fw, fh, tt.wx, tt.wy, tt.wf, tt.wh)
			}
		})
	}
}

func TestFitZeroSizeIsAtLeastOne(t *testing.T) {
	_, _, fw, fh := Fit(2, 0, 0)
	if fw < 1 || fh < 1 {
		t.Errorf("Fit(2, 0, 0) fw, fh = %d, %d; want both >= 1", fw, fh)
	}
}
