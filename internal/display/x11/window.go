package x11

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"slices"
	"sync"

	"tpswipe/internal/display"
)

const (
	initialWidth  = 660
	initialHeight = 400
	wmClass       = "tpswipe\x00tpswipe\x00"
	fontName      = "fixed"
)

// Window is an X11 window showing a live Scene. It implements
// display.Display.
type Window struct {
	conn                    net.Conn
	win, font, white, black uint32
	deleteAtom              uint32
	modifiers               map[uint8]bool // keycodes bound to modifiers; read-only after setup

	mu     sync.Mutex // guards writes to conn, w, h, scene and dots
	w, h   int
	scene  display.Scene
	dots   []rect // dot boxes currently drawn
	done   chan struct{}
	once   sync.Once
	err    error // set once, before done is closed
	closed sync.Once
	exited chan struct{} // closed when the reader goroutine returns
}

var _ display.Display = (*Window)(nil)

// Open connects to the X server named by displayEnv (a DISPLAY value),
// authenticating with the cookie from the xauth file at xauthPath (a missing
// file means no authorization), and maps a titled window.
func Open(displayEnv, xauthPath, title string) (*Window, error) {
	socket, number, err := parseDisplay(displayEnv)
	if err != nil {
		return nil, err
	}
	authName, authData, err := readCookie(xauthPath, number)
	if err != nil {
		return nil, err
	}
	conn, err := net.Dial("unix", socket)
	if err != nil {
		return nil, fmt.Errorf("x11: connect to %s: %w", displayEnv, err)
	}
	w, err := setup(conn, authName, authData, title)
	if err != nil {
		conn.Close()
		return nil, err
	}
	go w.read()
	return w, nil
}

// readCookie loads the MIT-MAGIC-COOKIE-1 for the display number. An empty
// path or a missing file yields no authorization.
func readCookie(path, number string) (name, data string, err error) {
	if path == "" {
		return "", "", nil
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", "", nil
	}
	if err != nil {
		return "", "", fmt.Errorf("x11: read xauthority: %w", err)
	}
	es, err := parseXauth(b)
	if err != nil {
		return "", "", fmt.Errorf("x11: %s: %w", path, err)
	}
	host, _ := os.Hostname()
	name, data = pickCookie(es, host, number)
	return name, data, nil
}

// setup performs the connection handshake and creates the window, font and
// GCs. It runs before the reader goroutine starts, so it reads replies
// directly.
func setup(conn net.Conn, authName, authData, title string) (*Window, error) {
	if _, err := conn.Write(encodeSetup(authName, authData)); err != nil {
		return nil, fmt.Errorf("x11: send setup: %w", err)
	}
	hdr := make([]byte, 8)
	if _, err := io.ReadFull(conn, hdr); err != nil {
		return nil, fmt.Errorf("x11: read setup reply: %w", err)
	}
	reply := make([]byte, 8+4*int(le.Uint16(hdr[6:])))
	copy(reply, hdr)
	if _, err := io.ReadFull(conn, reply[8:]); err != nil {
		return nil, fmt.Errorf("x11: read setup reply: %w", err)
	}
	info, err := parseSetup(reply)
	if err != nil {
		return nil, err
	}
	id := func(n uint32) uint32 { return info.idBase | (n & info.idMask) }
	w := &Window{
		conn: conn, win: id(1), font: id(2), white: id(3), black: id(4),
		w: initialWidth, h: initialHeight,
		done: make(chan struct{}), exited: make(chan struct{}),
	}

	protocols, err := internAtom(conn, "WM_PROTOCOLS")
	if err != nil {
		return nil, err
	}
	if w.deleteAtom, err = internAtom(conn, "WM_DELETE_WINDOW"); err != nil {
		return nil, err
	}
	if w.modifiers, err = modifierKeycodes(conn); err != nil {
		return nil, err
	}

	mask := uint32(maskKeyPress | maskExposure | maskStructureNotify)
	var b []byte
	b = append(b, encodeCreateWindow(w.win, info.root, initialWidth, initialHeight, info.rootDepth, info.rootVisual, info.black, mask)...)
	b = append(b, encodeChangeProperty(w.win, atomWMName, atomSTRING, 8, []byte(title))...)
	b = append(b, encodeChangeProperty(w.win, atomWMClass, atomSTRING, 8, []byte(wmClass))...)
	b = append(b, encodeChangeProperty(w.win, protocols, atomATOM, 32, le.AppendUint32(nil, w.deleteAtom))...)
	b = append(b, encodeOpenFont(w.font, fontName)...)
	b = append(b, encodeCreateGC(w.white, w.win, info.white, info.black, w.font)...)
	b = append(b, encodeCreateGC(w.black, w.win, info.black, info.black, 0)...)
	b = append(b, encodeMapWindow(w.win)...)
	if _, err := conn.Write(b); err != nil {
		return nil, fmt.Errorf("x11: create window: %w", err)
	}
	return w, nil
}

// internAtom sends InternAtom and reads its 32-byte reply synchronously.
func internAtom(conn net.Conn, name string) (uint32, error) {
	if _, err := conn.Write(encodeInternAtom(name)); err != nil {
		return 0, fmt.Errorf("x11: intern %s: %w", name, err)
	}
	var r [32]byte
	if _, err := io.ReadFull(conn, r[:]); err != nil {
		return 0, fmt.Errorf("x11: intern %s: %w", name, err)
	}
	if e := decodeEvent(r); e.kind != kindReply {
		return 0, fmt.Errorf("x11: intern %s: X error %d on request %d", name, e.errCode, e.errMajor)
	}
	return le.Uint32(r[8:]), nil
}

// modifierKeycodes sends GetModifierMapping and reads its reply
// synchronously, returning the keycodes bound to modifiers.
func modifierKeycodes(conn net.Conn) (map[uint8]bool, error) {
	if _, err := conn.Write(encodeGetModifierMapping()); err != nil {
		return nil, fmt.Errorf("x11: get modifier mapping: %w", err)
	}
	r := make([]byte, 32)
	if _, err := io.ReadFull(conn, r); err != nil {
		return nil, fmt.Errorf("x11: get modifier mapping: %w", err)
	}
	if e := decodeEvent([32]byte(r)); e.kind != kindReply {
		return nil, fmt.Errorf("x11: get modifier mapping: X error %d on request %d", e.errCode, e.errMajor)
	}
	n := le.Uint32(r[4:]) // extra length in 4-byte units
	if n > 8*255/4 {
		return nil, fmt.Errorf("x11: get modifier mapping: reply too long (%d units)", n)
	}
	r = append(r, make([]byte, 4*int(n))...)
	if _, err := io.ReadFull(conn, r[32:]); err != nil {
		return nil, fmt.Errorf("x11: get modifier mapping: %w", err)
	}
	return parseModifierMapping(r)
}

// finish records the cause (nil for a user close) and closes done. Only the
// first call has an effect.
func (w *Window) finish(err error) {
	w.once.Do(func() {
		w.err = err
		close(w.done)
	})
}

// read handles events until the connection fails or the user closes the
// window.
func (w *Window) read() {
	defer close(w.exited)
	var buf [32]byte
	for {
		if _, err := io.ReadFull(w.conn, buf[:]); err != nil {
			w.finish(fmt.Errorf("X connection lost: %w", err))
			return
		}
		e := decodeEvent(buf)
		switch e.kind {
		case kindError:
			w.finish(fmt.Errorf("X error %d on request %d", e.errCode, e.errMajor))
			return
		case kindReply:
			// No request sent after setup has a reply, but skip any
			// extra data to stay in sync.
			if n := int64(le.Uint32(buf[4:])) * 4; n > 0 {
				if _, err := io.CopyN(io.Discard, w.conn, n); err != nil {
					w.finish(fmt.Errorf("X connection lost: %w", err))
					return
				}
			}
		case kindKeyPress:
			// Modifiers alone (e.g. the i3 Mod key) reach the focused
			// window; only other keys close it.
			if w.modifiers[e.detail] {
				continue
			}
			w.finish(nil)
			return
		case kindClientMessage:
			if e.atom == w.deleteAtom {
				w.finish(nil)
				return
			}
		case kindExpose:
			w.redraw(0, 0)
		case kindConfigureNotify:
			w.redraw(int(e.width), int(e.height))
		}
	}
}

// redraw repaints the whole window, first resizing to w×h when they are
// non-zero and differ from the current size. A ConfigureNotify that does
// not change the size needs no redraw.
func (w *Window) redraw(width, height int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if width != 0 && height != 0 {
		if width == w.w && height == w.h {
			return
		}
		w.w, w.h = width, height
	}
	// A write error also breaks the read loop, which reports it.
	_ = w.drawLocked(true)
}

// drawLocked draws the stored scene. The caller holds mu.
func (w *Window) drawLocked(full bool) error {
	p := planDraw(w.dots, w.scene, w.w, w.h, full)
	var b []byte
	if p.clearAll {
		b = append(b, encodePolyFillRectangle(w.win, w.black, []rect{{w: uint16(w.w), h: uint16(w.h)}})...)
	} else {
		b = append(b, encodePolyFillRectangle(w.win, w.black, append(slices.Clip(p.erase), p.textErase))...)
	}
	if len(p.dots) > 0 {
		b = append(b, encodePolyFillArc(w.win, w.white, p.dots)...)
	}
	if p.text != "" {
		b = append(b, encodeImageText8(w.win, w.white, p.textX, p.textY, p.text)...)
	}
	w.dots = p.dots
	if _, err := w.conn.Write(b); err != nil {
		return fmt.Errorf("X connection lost: %w", err)
	}
	return nil
}

// Show replaces the drawn scene. After Done is closed it draws nothing and
// returns the stored cause, or nil after a user close.
func (w *Window) Show(s display.Scene) error {
	select {
	case <-w.done:
		return w.err
	default:
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.scene = s
	if err := w.drawLocked(false); err != nil {
		select {
		case <-w.done: // closed meanwhile: report the recorded cause
			return w.err
		default:
			return err
		}
	}
	return nil
}

// Done is closed on user close, key press, connection loss or an X error.
func (w *Window) Done() <-chan struct{} { return w.done }

// Close releases the connection. It returns nil after a user close (or
// when called while the window is still open) and the cause after a
// failure.
func (w *Window) Close() error {
	w.finish(nil)
	w.closed.Do(func() { w.conn.Close() })
	<-w.exited
	return w.err
}
