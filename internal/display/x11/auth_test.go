package x11

import (
	"encoding/binary"
	"testing"
)

const cookieName = "MIT-MAGIC-COOKIE-1"

func xauthRecord(family uint16, fields ...string) []byte {
	b := binary.BigEndian.AppendUint16(nil, family)
	for _, f := range fields {
		b = binary.BigEndian.AppendUint16(b, uint16(len(f)))
		b = append(b, f...)
	}
	return b
}

var (
	cookieA = "0123456789abcdef"
	cookieB = "fedcba9876543210"
)

func twoEntryXauth() []byte {
	b := xauthRecord(256, "myhost", "0", cookieName, cookieA)
	return append(b, xauthRecord(0, "\x0a\x00\x00\x01", "1", cookieName, cookieB)...)
}

func TestParseXauthAndPickCookie(t *testing.T) {
	es, err := parseXauth(twoEntryXauth())
	if err != nil {
		t.Fatalf("parseXauth: %v", err)
	}
	if len(es) != 2 {
		t.Fatalf("got %d entries, want 2", len(es))
	}
	want := xauthEntry{family: 256, address: "myhost", number: "0", name: cookieName, data: cookieA}
	if es[0] != want {
		t.Errorf("entry 0 = %+v, want %+v", es[0], want)
	}

	tests := []struct {
		hostname, number string
		name, data       string
	}{
		{"myhost", "0", cookieName, cookieA},
		{"myhost", "1", cookieName, cookieB},
		{"otherhost", "0", cookieName, cookieA},
	}
	for _, tt := range tests {
		name, data := pickCookie(es, tt.hostname, tt.number)
		if name != tt.name || data != tt.data {
			t.Errorf("pickCookie(%q, %q) = (%q, %q), want (%q, %q)", tt.hostname, tt.number, name, data, tt.name, tt.data)
		}
	}
}

func TestPickCookiePrefersLocalHostMatch(t *testing.T) {
	b := xauthRecord(0, "\x0a\x00\x00\x01", "0", cookieName, cookieB)
	b = append(b, xauthRecord(256, "myhost", "0", cookieName, cookieA)...)
	es, err := parseXauth(b)
	if err != nil {
		t.Fatalf("parseXauth: %v", err)
	}
	if _, data := pickCookie(es, "myhost", "0"); data != cookieA {
		t.Errorf("pickCookie picked %q, want the Local entry %q", data, cookieA)
	}
}

func TestPickCookieNoMatch(t *testing.T) {
	es, err := parseXauth(twoEntryXauth())
	if err != nil {
		t.Fatalf("parseXauth: %v", err)
	}
	if name, data := pickCookie(es, "myhost", "7"); name != "" || data != "" {
		t.Errorf("pickCookie(display 7) = (%q, %q), want empty", name, data)
	}
}

func TestPickCookieIgnoresOtherAuthNames(t *testing.T) {
	es := []xauthEntry{{family: 256, address: "myhost", number: "0", name: "XDM-AUTHORIZATION-1", data: "x"}}
	if name, data := pickCookie(es, "myhost", "0"); name != "" || data != "" {
		t.Errorf("pickCookie = (%q, %q), want empty", name, data)
	}
}

func TestParseXauthTruncated(t *testing.T) {
	full := twoEntryXauth()
	for _, cut := range []int{1, 3, 10, len(full) - 1} {
		if _, err := parseXauth(full[:cut]); err == nil {
			t.Errorf("parseXauth(first %d bytes) succeeded, want error", cut)
		}
	}
}

func TestParseXauthEmpty(t *testing.T) {
	es, err := parseXauth(nil)
	if err != nil || len(es) != 0 {
		t.Errorf("parseXauth(nil) = (%v, %v), want no entries and no error", es, err)
	}
}
