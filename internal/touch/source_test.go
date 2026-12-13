package touch

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestRangeAspect(t *testing.T) {
	tests := []struct {
		name string
		r    Range
		want float64
	}{
		{"equal resolution", Range{0, 3000, 0, 1800, 30, 30}, 1.6667},
		{"unequal resolution", Range{0, 3000, 0, 1800, 30, 15}, 0.8333},
		{"no resolution", Range{0, 3000, 0, 1800, 0, 0}, 1.6667},
		{"zero", Range{}, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.r.Aspect(); math.Abs(got-tt.want) > 1e-3 {
				t.Errorf("Aspect() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestIoctlNumbers(t *testing.T) {
	derive := func(code int) uintptr { return uintptr((2 << 30) | (24 << 16) | ('E' << 8) | (0x40 + code)) }
	if eviocgabsX != 0x80184575 || eviocgabsX != derive(AbsMTPositionX) {
		t.Errorf("eviocgabsX = %#x, derived %#x", uintptr(eviocgabsX), derive(AbsMTPositionX))
	}
	if eviocgabsY != 0x80184576 || eviocgabsY != derive(AbsMTPositionY) {
		t.Errorf("eviocgabsY = %#x, derived %#x", uintptr(eviocgabsY), derive(AbsMTPositionY))
	}
}

func TestRangesENOTTY(t *testing.T) {
	f, err := os.Create(filepath.Join(t.TempDir(), "plain"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := Ranges(f); !errors.Is(err, syscall.ENOTTY) {
		t.Fatalf("err = %v, want ENOTTY", err)
	}
}

func mkfifo(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "ev")
	if err := syscall.Mkfifo(p, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestSourceFIFOFramesThenEOF(t *testing.T) {
	p := mkfifo(t)
	go func() {
		w, err := os.OpenFile(p, os.O_WRONLY, 0)
		if err != nil {
			return
		}
		defer w.Close()
		var buf bytes.Buffer
		for _, e := range []RawEvent{
			{EvAbs, AbsMTSlot, 0}, {EvAbs, AbsMTTrackingID, 1}, {EvAbs, AbsMTPositionX, 10}, {EvAbs, AbsMTPositionY, 20},
			{EvAbs, AbsMTSlot, 1}, {EvAbs, AbsMTTrackingID, 2}, {EvAbs, AbsMTPositionX, 30}, {EvAbs, AbsMTPositionY, 40},
			{EvSyn, SynReport, 0},
		} {
			buf.Write(rec(t, e.Type, e.Code, e.Value))
		}
		w.Write(buf.Bytes())
	}()
	ranges := make(chan Range, 1)
	out := make(chan Frame, 4)
	s := Source{Device: p, Log: slog.New(slog.DiscardHandler)}
	err := s.Run(context.Background(), ranges, out)
	if !errors.Is(err, ErrDeviceEnded) {
		t.Fatalf("err = %v, want ErrDeviceEnded", err)
	}
	if len(ranges) != 0 {
		t.Error("unexpected range sent")
	}
	if len(out) != 1 {
		t.Fatalf("frames = %d, want 1", len(out))
	}
	if f := <-out; len(f.Contacts) != 2 {
		t.Errorf("contacts = %d, want 2", len(f.Contacts))
	}
}

func TestSourceCancelUnblocksRead(t *testing.T) {
	p := mkfifo(t)
	w, err := os.OpenFile(p, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	s := Source{Device: p, Log: slog.New(slog.DiscardHandler)}
	go func() { done <- s.Run(ctx, make(chan Range, 1), make(chan Frame)) }()
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("err = %v, want nil", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Run did not return after cancel")
	}
}
