package x11

import (
	"bytes"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"tpswipe/internal/display"
)

var _ display.Display = (*Window)(nil)

func openFake(t *testing.T) (*Window, *fakeServer) {
	t.Helper()
	sock, srv := newFakeServer(t)
	w, err := Open(sock+":0", "", "tpswipe")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { w.Close() })
	return w, srv
}

func ops(rs []req) []uint8 {
	out := make([]uint8, len(rs))
	for i, r := range rs {
		out[i] = r.op
	}
	return out
}

func countOp(rs []req, op uint8) int {
	n := 0
	for _, r := range rs {
		if r.op == op {
			n++
		}
	}
	return n
}

func waitDone(t *testing.T, w *Window) {
	t.Helper()
	select {
	case <-w.Done():
	case <-time.After(time.Second):
		t.Fatal("Done not closed within 1s")
	}
}

func TestOpenSendsWindowSetup(t *testing.T) {
	_, srv := openFake(t)
	want := []uint8{16, 16, 119, 1, 18, 18, 18, 45, 55, 55, 8}
	rs := srv.waitFor(t, "setup requests", func(rs []req) bool { return len(rs) >= len(want) })
	if got := ops(rs[:len(want)]); !slices.Equal(got, want) {
		t.Fatalf("opcodes = %v, want %v", got, want)
	}
	if !bytes.Contains(rs[5].body, []byte("tpswipe\x00tpswipe\x00")) {
		t.Errorf("WM_CLASS body = %q", rs[5].body)
	}
	if !bytes.Contains(rs[4].body, []byte("tpswipe")) {
		t.Errorf("WM_NAME body = %q", rs[4].body)
	}
	// WM_PROTOCOLS (atom 100) = [WM_DELETE_WINDOW (atom 101)].
	if p := rs[6].body; le.Uint32(p[8:]) != 100 || le.Uint32(p[24:]) != 101 {
		t.Errorf("WM_PROTOCOLS property = % x", p)
	}
	if wid := le.Uint32(rs[3].body[4:]); wid != 0x200001 {
		t.Errorf("window id = %#x, want 0x200001", wid)
	}
}

func TestWindowShowDrawsDotsAndText(t *testing.T) {
	w, srv := openFake(t)
	err := w.Show(display.Scene{Aspect: 1.65, Dots: []display.Dot{{X: 0.2, Y: 0.2}, {X: 0.8, Y: 0.8}}, Text: "last match: -"})
	if err != nil {
		t.Fatalf("Show: %v", err)
	}
	rs := srv.waitFor(t, "text request", func(rs []req) bool { return countOp(rs, opImageText8) == 1 })
	if n := countOp(rs, opPolyFillArc); n != 1 {
		t.Fatalf("PolyFillArc requests = %d, want 1", n)
	}
	for _, r := range rs {
		switch r.op {
		case opPolyFillArc:
			if n := (len(r.body) - 12) / 12; n != 2 {
				t.Errorf("arcs = %d, want 2", n)
			}
		case opImageText8:
			if !bytes.Contains(r.body, []byte("last match: -")) {
				t.Errorf("ImageText8 body = %q", r.body)
			}
		}
	}
}

func TestWindowConfigureNotifyRedrawsAtNewSize(t *testing.T) {
	w, srv := openFake(t)
	if err := w.Show(display.Scene{Aspect: 1.65, Dots: []display.Dot{{X: 0.5, Y: 0.5}}}); err != nil {
		t.Fatalf("Show: %v", err)
	}
	before := len(srv.waitFor(t, "first arc", func(rs []req) bool { return countOp(rs, opPolyFillArc) == 1 }))

	var ev [32]byte
	ev[0] = kindConfigureNotify
	le.PutUint16(ev[20:], 800)
	le.PutUint16(ev[22:], 300)
	srv.Send(ev)

	rs := srv.waitFor(t, "redraw", func(rs []req) bool { return countOp(rs, opPolyFillArc) == 2 })[before:]
	fill := slices.IndexFunc(rs, func(r req) bool {
		return r.op == opPolyFillRectangle && len(r.body) == 20 &&
			le.Uint16(r.body[12:]) == 0 && le.Uint16(r.body[14:]) == 0 &&
			le.Uint16(r.body[16:]) == 800 && le.Uint16(r.body[18:]) == 300
	})
	arc := slices.IndexFunc(rs, func(r req) bool { return r.op == opPolyFillArc })
	if fill < 0 || arc < fill {
		t.Fatalf("want full 800x300 fill then arc; got opcodes %v", ops(rs))
	}
	// The dot is re-centred in the 495x300 area at x=152: centre int(399.5)=399, r=4.
	if got, want := rs[arc].body[12:20], appendRect(nil, rect{395, 146, 8, 8}); !bytes.Equal(got, want) {
		t.Errorf("arc box = % x, want % x", got, want)
	}
}

func TestWindowKeyPressClosesWithoutError(t *testing.T) {
	w, srv := openFake(t)
	var ev [32]byte
	ev[0] = kindKeyPress
	srv.Send(ev)
	waitDone(t, w)
	if err := w.Close(); err != nil {
		t.Errorf("Close = %v, want nil", err)
	}
	if err := w.Show(display.Scene{}); err != nil {
		t.Errorf("Show after close = %v, want nil", err)
	}
}

func TestWindowModifierKeyDoesNotClose(t *testing.T) {
	w, srv := openFake(t)
	var mod, key [32]byte
	mod[0], mod[1] = kindKeyPress, 133 // Super_L, a modifier in the fake mapping
	srv.Send(mod)
	select {
	case <-w.Done():
		t.Fatal("Done closed by a modifier key press")
	case <-time.After(50 * time.Millisecond):
	}
	key[0], key[1] = kindKeyPress, 38 // 'a'
	srv.Send(key)
	waitDone(t, w)
	if err := w.Close(); err != nil {
		t.Errorf("Close = %v, want nil", err)
	}
}

func TestWindowDeleteMessageCloses(t *testing.T) {
	w, srv := openFake(t)
	var other, del [32]byte
	other[0] = kindClientMessage
	le.PutUint32(other[12:], 100)
	srv.Send(other)
	del[0] = kindClientMessage
	le.PutUint32(del[12:], 101)
	srv.Send(del)
	waitDone(t, w)
	if err := w.Close(); err != nil {
		t.Errorf("Close = %v, want nil", err)
	}
}

func TestWindowConnectionLostReportsError(t *testing.T) {
	w, srv := openFake(t)
	srv.Disconnect()
	waitDone(t, w)
	if err := w.Close(); err == nil || !strings.Contains(err.Error(), "connection lost") {
		t.Errorf("Close = %v, want connection lost", err)
	}
}

func TestWindowXErrorIsFatal(t *testing.T) {
	w, srv := openFake(t)
	var ev [32]byte
	ev[0], ev[1], ev[10] = kindError, 8, 71
	srv.Send(ev)
	waitDone(t, w)
	err := w.Close()
	if err == nil || !strings.Contains(err.Error(), "X error 8 on request 71") {
		t.Errorf("Close = %v, want X error 8 on request 71", err)
	}
	if serr := w.Show(display.Scene{}); serr == nil || serr.Error() != err.Error() {
		t.Errorf("Show after X error = %v, want %v", serr, err)
	}
}

func TestWindowCloseWhileRunningReturnsNil(t *testing.T) {
	w, _ := openFake(t)
	if err := w.Close(); err != nil {
		t.Errorf("Close = %v, want nil", err)
	}
	waitDone(t, w)
}

func TestOpenWithoutXauthority(t *testing.T) {
	sock, srv := newFakeServer(t)
	w, err := Open(sock+":0", "/nonexistent", "tpswipe")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer w.Close()
	if got := srv.AuthName(); got != "" {
		t.Errorf("auth name = %q, want empty", got)
	}
}

func TestOpenNoServer(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "X9")
	if w, err := Open(sock+":9", "", "tpswipe"); err == nil {
		w.Close()
		t.Fatal("Open succeeded without a server")
	}
}
