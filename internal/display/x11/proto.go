package x11

import (
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
)

var le = binary.LittleEndian

// Request opcodes.
const (
	opCreateWindow       = 1
	opMapWindow          = 8
	opInternAtom         = 16
	opChangeProperty     = 18
	opOpenFont           = 45
	opCreateGC           = 55
	opPolyFillRectangle  = 70
	opPolyFillArc        = 71
	opImageText8         = 76
	opGetModifierMapping = 119
)

// Event and reply kinds (first byte with the SendEvent bit cleared).
const (
	kindError           = 0
	kindReply           = 1
	kindKeyPress        = 2
	kindExpose          = 12
	kindConfigureNotify = 22
	kindClientMessage   = 33
)

// Event masks.
const (
	maskKeyPress        = 1 << 0
	maskExposure        = 1 << 15
	maskStructureNotify = 1 << 17
)

// Predefined atoms.
const (
	atomATOM    = 4
	atomSTRING  = 31
	atomWMName  = 39
	atomWMClass = 67
)

// Window and GC value-mask bits.
const (
	cwBackPixel      = 0x2
	cwEventMask      = 0x800
	gcForeground     = 0x4
	gcBackground     = 0x8
	gcFont           = 0x4000
	classInputOutput = 1
	propModeReplace  = 0
)

// pad returns the padding needed to round n up to a multiple of 4.
func pad(n int) int { return (4 - n%4) % 4 }

// request starts a request whose total size is size bytes (a multiple of 4)
// and fills in the opcode, data byte and length field.
func request(op, data uint8, size int) []byte {
	b := make([]byte, 4, size)
	b[0], b[1] = op, data
	le.PutUint16(b[2:], uint16(size/4))
	return b
}

func appendPadded(b []byte, s []byte) []byte {
	b = append(b, s...)
	return append(b, make([]byte, pad(len(s)))...)
}

// encodeSetup builds the connection setup request (little-endian,
// protocol 11.0) carrying the given authorization.
func encodeSetup(authName, authData string) []byte {
	b := make([]byte, 0, 12+len(authName)+pad(len(authName))+len(authData)+pad(len(authData)))
	b = append(b, 'l', 0)
	b = le.AppendUint16(b, 11)
	b = le.AppendUint16(b, 0)
	b = le.AppendUint16(b, uint16(len(authName)))
	b = le.AppendUint16(b, uint16(len(authData)))
	b = le.AppendUint16(b, 0)
	b = appendPadded(b, []byte(authName))
	return appendPadded(b, []byte(authData))
}

// setupInfo is the part of the setup reply the window needs.
type setupInfo struct {
	idBase, idMask, root, white, black uint32
	rootDepth                          uint8
	rootVisual                         uint32
}

var errSetupTruncated = errors.New("x11: truncated setup reply")

// parseSetup decodes a full setup reply, including its 8-byte header, and
// returns the first screen's details. A Failed (0) or Authenticate (2)
// status yields an error carrying the server's reason.
func parseSetup(b []byte) (setupInfo, error) {
	if len(b) < 8 {
		return setupInfo{}, errSetupTruncated
	}
	extra := 8 + 4*int(le.Uint16(b[6:]))
	switch b[0] {
	case 1:
	case 0:
		n := min(8+int(b[1]), len(b))
		return setupInfo{}, fmt.Errorf("x11: connection refused: %s", b[8:n])
	case 2:
		n := min(extra, len(b))
		return setupInfo{}, fmt.Errorf("x11: authentication required: %s", strings.TrimRight(string(b[8:n]), "\x00"))
	default:
		return setupInfo{}, fmt.Errorf("x11: unknown setup status %d", b[0])
	}
	if len(b) < extra {
		return setupInfo{}, errSetupTruncated
	}
	b = b[:extra]
	if len(b) < 40 {
		return setupInfo{}, errSetupTruncated
	}
	info := setupInfo{idBase: le.Uint32(b[12:]), idMask: le.Uint32(b[16:])}
	vendorLen := int(le.Uint16(b[24:]))
	nScreens, nFormats := b[28], int(b[29])
	if nScreens == 0 {
		return setupInfo{}, errors.New("x11: setup reply lists no screens")
	}
	off := 40 + vendorLen + pad(vendorLen) + 8*nFormats
	if len(b) < off+40 {
		return setupInfo{}, errSetupTruncated
	}
	s := b[off:]
	info.root = le.Uint32(s[0:])
	info.white = le.Uint32(s[8:])
	info.black = le.Uint32(s[12:])
	info.rootVisual = le.Uint32(s[32:])
	info.rootDepth = s[38]
	return info, nil
}

// encodeInternAtom builds an InternAtom request with only-if-exists false.
// The reply carries the atom as a u32 at offset 8.
func encodeInternAtom(name string) []byte {
	b := request(opInternAtom, 0, 8+len(name)+pad(len(name)))
	b = le.AppendUint16(b, uint16(len(name)))
	b = le.AppendUint16(b, 0)
	return appendPadded(b, []byte(name))
}

// encodeCreateWindow builds an InputOutput CreateWindow at (0,0) with no
// border, setting the background pixel and event mask.
func encodeCreateWindow(wid, parent uint32, w, h uint16, depth uint8, visual, bg, eventMask uint32) []byte {
	b := request(opCreateWindow, depth, 40)
	b = le.AppendUint32(b, wid)
	b = le.AppendUint32(b, parent)
	b = le.AppendUint16(b, 0) // x
	b = le.AppendUint16(b, 0) // y
	b = le.AppendUint16(b, w)
	b = le.AppendUint16(b, h)
	b = le.AppendUint16(b, 0) // border width
	b = le.AppendUint16(b, classInputOutput)
	b = le.AppendUint32(b, visual)
	b = le.AppendUint32(b, cwBackPixel|cwEventMask)
	b = le.AppendUint32(b, bg)
	return le.AppendUint32(b, eventMask)
}

// encodeChangeProperty builds a Replace-mode ChangeProperty. format is 8,
// 16 or 32 and data holds len(data)/(format/8) units.
func encodeChangeProperty(win, prop, typ uint32, format uint8, data []byte) []byte {
	b := request(opChangeProperty, propModeReplace, 24+len(data)+pad(len(data)))
	b = le.AppendUint32(b, win)
	b = le.AppendUint32(b, prop)
	b = le.AppendUint32(b, typ)
	b = append(b, format, 0, 0, 0)
	units := len(data)
	if format >= 16 {
		units /= int(format) / 8
	}
	b = le.AppendUint32(b, uint32(units))
	return appendPadded(b, data)
}

// encodeOpenFont builds an OpenFont request.
func encodeOpenFont(fid uint32, name string) []byte {
	b := request(opOpenFont, 0, 12+len(name)+pad(len(name)))
	b = le.AppendUint32(b, fid)
	b = le.AppendUint16(b, uint16(len(name)))
	b = le.AppendUint16(b, 0)
	return appendPadded(b, []byte(name))
}

// encodeCreateGC builds a CreateGC setting foreground, background and, when
// font is non-zero, the font.
func encodeCreateGC(gc, drawable, fg, bg uint32, font uint32) []byte {
	mask, values := uint32(gcForeground|gcBackground), []uint32{fg, bg}
	if font != 0 {
		mask |= gcFont
		values = append(values, font)
	}
	b := request(opCreateGC, 0, 16+4*len(values))
	b = le.AppendUint32(b, gc)
	b = le.AppendUint32(b, drawable)
	b = le.AppendUint32(b, mask)
	for _, v := range values {
		b = le.AppendUint32(b, v)
	}
	return b
}

// encodeMapWindow builds a MapWindow request.
func encodeMapWindow(win uint32) []byte {
	return le.AppendUint32(request(opMapWindow, 0, 8), win)
}

// rect is an X rectangle, also used as the bounding box of an arc.
type rect struct {
	x, y int16
	w, h uint16
}

func appendRect(b []byte, r rect) []byte {
	b = le.AppendUint16(b, uint16(r.x))
	b = le.AppendUint16(b, uint16(r.y))
	b = le.AppendUint16(b, r.w)
	return le.AppendUint16(b, r.h)
}

// encodePolyFillRectangle builds a PolyFillRectangle request.
func encodePolyFillRectangle(d, gc uint32, rs []rect) []byte {
	b := request(opPolyFillRectangle, 0, 12+8*len(rs))
	b = le.AppendUint32(b, d)
	b = le.AppendUint32(b, gc)
	for _, r := range rs {
		b = appendRect(b, r)
	}
	return b
}

// encodePolyFillArc builds a PolyFillArc request drawing a full ellipse in
// each bounding box.
func encodePolyFillArc(d, gc uint32, as []rect) []byte {
	b := request(opPolyFillArc, 0, 12+12*len(as))
	b = le.AppendUint32(b, d)
	b = le.AppendUint32(b, gc)
	for _, a := range as {
		b = appendRect(b, a)
		b = le.AppendUint16(b, 0)
		b = le.AppendUint16(b, 360*64)
	}
	return b
}

// encodeImageText8 builds an ImageText8 request with the baseline origin at
// (x, y). s is truncated to 255 bytes.
func encodeImageText8(d, gc uint32, x, y int16, s string) []byte {
	if len(s) > 255 {
		s = s[:255]
	}
	b := request(opImageText8, uint8(len(s)), 16+len(s)+pad(len(s)))
	b = le.AppendUint32(b, d)
	b = le.AppendUint32(b, gc)
	b = le.AppendUint16(b, uint16(x))
	b = le.AppendUint16(b, uint16(y))
	return appendPadded(b, []byte(s))
}

// encodeGetModifierMapping builds a GetModifierMapping request, which has
// no body.
func encodeGetModifierMapping() []byte {
	return request(opGetModifierMapping, 0, 4)
}

var errModMapTruncated = errors.New("x11: truncated modifier mapping reply")

// parseModifierMapping decodes a full GetModifierMapping reply and returns
// the set of keycodes bound to any of the eight modifiers. Unused slots
// (keycode 0) are left out.
func parseModifierMapping(b []byte) (map[uint8]bool, error) {
	if len(b) < 32 {
		return nil, errModMapTruncated
	}
	if b[0] != kindReply {
		return nil, fmt.Errorf("x11: get modifier mapping: X error %d", b[1])
	}
	n := 8 * int(b[1])
	if len(b) < 32+n {
		return nil, errModMapTruncated
	}
	set := make(map[uint8]bool)
	for _, k := range b[32 : 32+n] {
		if k != 0 {
			set[k] = true
		}
	}
	return set, nil
}

// event is the decoded subset of a 32-byte event, error or reply header.
type event struct {
	kind              uint8
	detail            uint8 // KeyPress keycode
	width, height     uint16
	atom              uint32
	errCode, errMajor uint8
}

// decodeEvent decodes the fields the window uses. kind has the SendEvent
// bit cleared.
func decodeEvent(b [32]byte) event {
	e := event{kind: b[0] & 0x7f}
	switch e.kind {
	case kindError:
		e.errCode, e.errMajor = b[1], b[10]
	case kindKeyPress:
		e.detail = b[1]
	case kindConfigureNotify:
		e.width, e.height = le.Uint16(b[20:]), le.Uint16(b[22:])
	case kindClientMessage:
		e.atom = le.Uint32(b[12:])
	}
	return e
}
