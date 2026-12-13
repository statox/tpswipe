package x11

import (
	"bytes"
	"strings"
	"testing"
)

func pad4(b []byte) []byte {
	for len(b)%4 != 0 {
		b = append(b, 0)
	}
	return b
}

// buildSetupReply returns a minimal valid success setup reply: vendor "test",
// one pixmap format and one screen with one depth holding the root visual.
func buildSetupReply(info setupInfo) []byte {
	var body []byte
	body = le.AppendUint32(body, 1)                // release
	body = le.AppendUint32(body, info.idBase)      // resource-id-base
	body = le.AppendUint32(body, info.idMask)      // resource-id-mask
	body = le.AppendUint32(body, 0)                // motion-buffer-size
	body = le.AppendUint16(body, 4)                // vendor length
	body = le.AppendUint16(body, 0xffff)           // maximum-request-length
	body = append(body, 1, 1)                      // screens, formats
	body = append(body, 0, 0, 32, 32, 8, 255)      // byte orders, scanline unit/pad, keycodes
	body = append(body, 0, 0, 0, 0)                // unused
	body = pad4(append(body, "test"...))           // vendor
	body = append(body, 24, 32, 32, 0, 0, 0, 0, 0) // pixmap format
	// Screen.
	body = le.AppendUint32(body, info.root)
	body = le.AppendUint32(body, 0x20) // default colormap
	body = le.AppendUint32(body, info.white)
	body = le.AppendUint32(body, info.black)
	body = le.AppendUint32(body, 0) // current input masks
	body = le.AppendUint16(body, 1920)
	body = le.AppendUint16(body, 1080)
	body = le.AppendUint16(body, 508)
	body = le.AppendUint16(body, 286)
	body = le.AppendUint16(body, 1) // min installed maps
	body = le.AppendUint16(body, 1) // max installed maps
	body = le.AppendUint32(body, info.rootVisual)
	body = append(body, 0, 0, info.rootDepth, 1) // backing stores, save unders, depth, nDepths
	// Depth with one visual.
	body = append(body, info.rootDepth, 0)
	body = le.AppendUint16(body, 1)
	body = append(body, 0, 0, 0, 0)
	body = le.AppendUint32(body, info.rootVisual)
	body = append(body, 4, 8) // class TrueColor, bits per rgb
	body = le.AppendUint16(body, 256)
	body = le.AppendUint32(body, 0xff0000)
	body = le.AppendUint32(body, 0x00ff00)
	body = le.AppendUint32(body, 0x0000ff)
	body = append(body, 0, 0, 0, 0)

	hdr := []byte{1, 0}
	hdr = le.AppendUint16(hdr, 11)
	hdr = le.AppendUint16(hdr, 0)
	hdr = le.AppendUint16(hdr, uint16(len(body)/4))
	return append(hdr, body...)
}

func failedSetupReply(status uint8, reason string) []byte {
	padded := pad4([]byte(reason))
	b := []byte{status, uint8(len(reason))}
	b = le.AppendUint16(b, 11)
	b = le.AppendUint16(b, 0)
	b = le.AppendUint16(b, uint16(len(padded)/4))
	return append(b, padded...)
}

func TestEncodeSetup(t *testing.T) {
	b := encodeSetup(cookieName, cookieA)
	if len(b) != 48 {
		t.Fatalf("len = %d, want 48", len(b))
	}
	if b[0] != 'l' {
		t.Errorf("byte order = %q, want 'l'", b[0])
	}
	if got := le.Uint16(b[2:]); got != 11 {
		t.Errorf("major = %d, want 11", got)
	}
	if got := le.Uint16(b[6:]); got != 18 {
		t.Errorf("name length = %d, want 18", got)
	}
	if got := le.Uint16(b[8:]); got != 16 {
		t.Errorf("data length = %d, want 16", got)
	}
	if got := string(b[12:30]); got != cookieName {
		t.Errorf("name = %q", got)
	}
	if got := string(b[32:48]); got != cookieA {
		t.Errorf("data = %q", got)
	}
	if got := encodeSetup("", ""); len(got) != 12 {
		t.Errorf("no-auth setup len = %d, want 12", len(got))
	}
}

func TestEncoders(t *testing.T) {
	if got, want := encodeMapWindow(0x00200001), []byte{0x08, 0x00, 0x02, 0x00, 0x01, 0x00, 0x20, 0x00}; !bytes.Equal(got, want) {
		t.Errorf("encodeMapWindow = % x, want % x", got, want)
	}

	rs := []rect{{1, 2, 3, 4}, {5, 6, 7, 8}}
	tests := []struct {
		name    string
		b       []byte
		op      uint8
		wantLen int
	}{
		{"InternAtom", encodeInternAtom("WM_DELETE_WINDOW"), 16, 8 + 16},
		{"CreateWindow", encodeCreateWindow(1, 2, 660, 400, 24, 0x21, 0, 1<<0|1<<15|1<<17), 1, 40},
		{"ChangeProperty", encodeChangeProperty(1, 39, 31, 8, []byte("tpswipe")), 18, 24 + 8},
		{"OpenFont", encodeOpenFont(3, "fixed"), 45, 12 + 8},
		{"CreateGC font", encodeCreateGC(4, 1, 5, 6, 3), 55, 16 + 12},
		{"CreateGC no font", encodeCreateGC(4, 1, 5, 6, 0), 55, 16 + 8},
		{"MapWindow", encodeMapWindow(1), 8, 8},
		{"PolyFillRectangle", encodePolyFillRectangle(1, 4, rs), 70, 12 + 16},
		{"PolyFillArc", encodePolyFillArc(1, 4, rs), 71, 12 + 24},
		{"ImageText8", encodeImageText8(1, 4, 10, 20, "hello"), 76, 16 + 8},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if len(tt.b) != tt.wantLen {
				t.Errorf("len = %d, want %d", len(tt.b), tt.wantLen)
			}
			if len(tt.b)%4 != 0 {
				t.Errorf("len %d not a multiple of 4", len(tt.b))
			}
			if tt.b[0] != tt.op {
				t.Errorf("opcode = %d, want %d", tt.b[0], tt.op)
			}
			if got := int(le.Uint16(tt.b[2:])); got != len(tt.b)/4 {
				t.Errorf("length field = %d, want %d", got, len(tt.b)/4)
			}
		})
	}
}

func TestEncodeCreateWindowLayout(t *testing.T) {
	mask := uint32(1<<0 | 1<<15 | 1<<17)
	b := encodeCreateWindow(0x200001, 0x100, 660, 400, 24, 0x21, 0x112233, mask)
	if b[1] != 24 {
		t.Errorf("depth = %d", b[1])
	}
	words := []struct {
		off  int
		want uint32
	}{{4, 0x200001}, {8, 0x100}, {24, 0x21}, {28, 0x802}, {32, 0x112233}, {36, mask}}
	for _, w := range words {
		if got := le.Uint32(b[w.off:]); got != w.want {
			t.Errorf("u32 at %d = %#x, want %#x", w.off, got, w.want)
		}
	}
	halves := []struct {
		off  int
		want uint16
	}{{12, 0}, {14, 0}, {16, 660}, {18, 400}, {20, 0}, {22, 1}}
	for _, h := range halves {
		if got := le.Uint16(b[h.off:]); got != h.want {
			t.Errorf("u16 at %d = %d, want %d", h.off, got, h.want)
		}
	}
}

func TestEncodeChangePropertyLayout(t *testing.T) {
	b := encodeChangeProperty(1, 67, 31, 8, []byte("tpswipe\x00tpswipe\x00"))
	if b[1] != 0 || b[16] != 8 {
		t.Errorf("mode = %d, format = %d", b[1], b[16])
	}
	if got := le.Uint32(b[20:]); got != 16 {
		t.Errorf("n = %d, want 16", got)
	}
	b = encodeChangeProperty(1, 2, 4, 32, make([]byte, 8))
	if got := le.Uint32(b[20:]); got != 2 {
		t.Errorf("n for format 32 = %d, want 2", got)
	}
}

func TestEncodeCreateGCValues(t *testing.T) {
	b := encodeCreateGC(4, 1, 0xaa, 0xbb, 3)
	if got := le.Uint32(b[12:]); got != 0x400c {
		t.Errorf("mask = %#x, want 0x400c", got)
	}
	for i, want := range []uint32{0xaa, 0xbb, 3} {
		if got := le.Uint32(b[16+4*i:]); got != want {
			t.Errorf("value %d = %#x, want %#x", i, got, want)
		}
	}
	if got := le.Uint32(encodeCreateGC(4, 1, 0xaa, 0xbb, 0)[12:]); got != 0xc {
		t.Errorf("no-font mask = %#x, want 0xc", got)
	}
}

func TestEncodePolyFillArcAngles(t *testing.T) {
	b := encodePolyFillArc(1, 4, []rect{{-1, 2, 3, 4}})
	if got := int16(le.Uint16(b[12:])); got != -1 {
		t.Errorf("x = %d", got)
	}
	if a1, a2 := le.Uint16(b[20:]), le.Uint16(b[22:]); a1 != 0 || a2 != 360*64 {
		t.Errorf("angles = %d, %d, want 0, %d", a1, a2, 360*64)
	}
}

func TestEncodeImageText8Truncates(t *testing.T) {
	b := encodeImageText8(1, 4, 10, -2, strings.Repeat("a", 300))
	if b[1] != 255 {
		t.Errorf("data = %d, want 255", b[1])
	}
	if len(b) != 16+256 {
		t.Errorf("len = %d, want %d", len(b), 16+256)
	}
	if got := int16(le.Uint16(b[14:])); got != -2 {
		t.Errorf("y = %d, want -2", got)
	}
}

func TestParseSetup(t *testing.T) {
	want := setupInfo{idBase: 0x200000, idMask: 0x1fffff, root: 0x3a7, white: 0xffffff, black: 0, rootDepth: 24, rootVisual: 0x21}
	got, err := parseSetup(buildSetupReply(want))
	if err != nil {
		t.Fatalf("parseSetup: %v", err)
	}
	if got != want {
		t.Errorf("parseSetup = %+v, want %+v", got, want)
	}
}

func TestParseSetupFailure(t *testing.T) {
	for _, status := range []uint8{0, 2} {
		_, err := parseSetup(failedSetupReply(status, "No protocol specified"))
		if err == nil || !strings.Contains(err.Error(), "No protocol specified") {
			t.Errorf("status %d: err = %v, want reason", status, err)
		}
	}
}

func TestParseSetupTruncated(t *testing.T) {
	full := buildSetupReply(setupInfo{rootDepth: 24})
	for _, cut := range []int{0, 7, 8, 40, 48, 80} {
		if _, err := parseSetup(full[:cut]); err == nil {
			t.Errorf("parseSetup(first %d bytes) succeeded, want error", cut)
		}
	}
}

func TestDecodeEvent(t *testing.T) {
	var errEv, reply, key, expose, configure, client, sent [32]byte
	errEv[0], errEv[1], errEv[10] = 0, 3, 55
	reply[0] = 1
	key[0], key[1] = 2, 38
	expose[0] = 12
	configure[0] = 22
	le.PutUint16(configure[20:], 800)
	le.PutUint16(configure[22:], 600)
	client[0] = 33
	le.PutUint32(client[12:], 0x123)
	sent[0] = 33 | 0x80
	le.PutUint32(sent[12:], 0x456)

	tests := []struct {
		name string
		in   [32]byte
		want event
	}{
		{"error", errEv, event{kind: 0, errCode: 3, errMajor: 55}},
		{"reply", reply, event{kind: 1}},
		{"KeyPress", key, event{kind: 2, detail: 38}},
		{"Expose", expose, event{kind: 12}},
		{"ConfigureNotify", configure, event{kind: 22, width: 800, height: 600}},
		{"ClientMessage", client, event{kind: 33, atom: 0x123}},
		{"SendEvent ClientMessage", sent, event{kind: 33, atom: 0x456}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := decodeEvent(tt.in); got != tt.want {
				t.Errorf("decodeEvent = %+v, want %+v", got, tt.want)
			}
		})
	}
}

// buildModifierMappingReply returns a GetModifierMapping reply with n
// keycodes per modifier, filling slots in order from keycodes (the rest 0).
func buildModifierMappingReply(n int, keycodes ...uint8) []byte {
	b := make([]byte, 32+8*n)
	b[0], b[1] = kindReply, uint8(n)
	le.PutUint32(b[4:], uint32(2*n))
	copy(b[32:], keycodes)
	return b
}

func TestEncodeGetModifierMapping(t *testing.T) {
	if got, want := encodeGetModifierMapping(), []byte{119, 0, 1, 0}; !bytes.Equal(got, want) {
		t.Errorf("encodeGetModifierMapping = % x, want % x", got, want)
	}
}

func TestParseModifierMapping(t *testing.T) {
	// Shift: [50, 0], Lock: [0, 0], Control: [0, 0], Mod1..Mod3: unused,
	// Mod4: [133, 0].
	reply := buildModifierMappingReply(2)
	reply[32] = 50
	reply[32+6*2] = 133
	set, err := parseModifierMapping(reply)
	if err != nil {
		t.Fatalf("parseModifierMapping: %v", err)
	}
	if !set[50] || !set[133] {
		t.Errorf("set = %v, want 50 and 133", set)
	}
	if set[0] {
		t.Errorf("set contains unused keycode 0")
	}
	if len(set) != 2 {
		t.Errorf("set = %v, want exactly 2 keycodes", set)
	}
}

func TestParseModifierMappingTruncated(t *testing.T) {
	full := buildModifierMappingReply(2, 50, 62)
	for _, cut := range []int{0, 1, 31, 32, 47} {
		if _, err := parseModifierMapping(full[:cut]); err == nil {
			t.Errorf("parseModifierMapping(first %d bytes) succeeded, want error", cut)
		}
	}
}

func TestParseModifierMappingNotReply(t *testing.T) {
	b := buildModifierMappingReply(2, 50)
	b[0] = kindError
	if _, err := parseModifierMapping(b); err == nil {
		t.Error("parseModifierMapping(error) succeeded, want error")
	}
}
