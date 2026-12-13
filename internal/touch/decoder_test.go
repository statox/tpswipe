package touch

import (
	"slices"
	"testing"
)

func slotEvents(slot int32, id int32, x, y int32) []RawEvent {
	return []RawEvent{
		{EvAbs, AbsMTSlot, slot},
		{EvAbs, AbsMTTrackingID, id},
		{EvAbs, AbsMTPositionX, x},
		{EvAbs, AbsMTPositionY, y},
	}
}

var syn = RawEvent{EvSyn, SynReport, 0}

// feed returns the last frame emitted and whether any was.
func feed(d *Decoder, events ...RawEvent) (Frame, bool) {
	var f Frame
	var ok bool
	for _, e := range events {
		if fr, k := d.Feed(e); k {
			f, ok = fr, true
		}
	}
	return f, ok
}

func TestDecoderFingers(t *testing.T) {
	pts := []Point{{100, 200}, {300, 400}, {500, 600}}
	for n := 1; n <= 3; n++ {
		var d Decoder
		var evs []RawEvent
		for i := 0; i < n; i++ {
			evs = append(evs, slotEvents(int32(i), int32(10+i), pts[i].X, pts[i].Y)...)
		}
		evs = append(evs, syn)
		f, ok := feed(&d, evs...)
		if !ok || !slices.Equal(f.Contacts, pts[:n]) {
			t.Errorf("n=%d: got %v ok=%v, want %v", n, f.Contacts, ok, pts[:n])
		}
	}
}

func TestDecoderLift(t *testing.T) {
	var d Decoder
	feed(&d, append(append(slotEvents(0, 1, 10, 20), slotEvents(1, 2, 30, 40)...), syn)...)
	f, _ := feed(&d, RawEvent{EvAbs, AbsMTSlot, 1}, RawEvent{EvAbs, AbsMTTrackingID, -1}, syn)
	if want := []Point{{10, 20}}; !slices.Equal(f.Contacts, want) {
		t.Errorf("got %v, want %v", f.Contacts, want)
	}
}

func TestDecoderSlotReuse(t *testing.T) {
	var d Decoder
	feed(&d, append(slotEvents(0, 1, 10, 20), syn)...)
	feed(&d, RawEvent{EvAbs, AbsMTTrackingID, -1}, syn)
	f, _ := feed(&d, append(slotEvents(0, 5, 70, 80), syn)...)
	if want := []Point{{70, 80}}; !slices.Equal(f.Contacts, want) {
		t.Errorf("got %v, want %v", f.Contacts, want)
	}
}

func TestDecoderPartialUpdate(t *testing.T) {
	var d Decoder
	feed(&d, append(slotEvents(0, 1, 10, 20), syn)...)
	f, _ := feed(&d, RawEvent{EvAbs, AbsMTPositionX, 15}, syn)
	if want := []Point{{15, 20}}; !slices.Equal(f.Contacts, want) {
		t.Errorf("got %v, want %v", f.Contacts, want)
	}
}

func TestDecoderSynDropped(t *testing.T) {
	var d Decoder
	feed(&d, append(append(slotEvents(0, 1, 10, 20), slotEvents(1, 2, 30, 40)...), syn)...)
	f, ok := d.Feed(RawEvent{EvSyn, SynDropped, 0})
	if !ok || len(f.Contacts) != 0 {
		t.Errorf("SYN_DROPPED: got %v ok=%v, want empty true", f.Contacts, ok)
	}
	if _, ok := d.Feed(RawEvent{EvAbs, AbsMTPositionX, 99}); ok {
		t.Error("event after SYN_DROPPED returned a frame")
	}
	f, ok = d.Feed(syn)
	if !ok || len(f.Contacts) != 0 {
		t.Errorf("SYN_REPORT after drop: got %v ok=%v, want empty true", f.Contacts, ok)
	}
}
