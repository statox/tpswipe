package x11

import (
	"encoding/binary"
	"errors"
)

const (
	familyLocal    = 256
	mitMagicCookie = "MIT-MAGIC-COOKIE-1"
)

// xauthEntry is one record of an .Xauthority file.
type xauthEntry struct {
	family                      uint16
	address, number, name, data string
}

var errXauthTruncated = errors.New("xauthority: truncated record")

// parseXauth decodes an .Xauthority file: records of a big-endian u16
// family followed by four length-prefixed (big-endian u16) fields.
func parseXauth(b []byte) ([]xauthEntry, error) {
	var es []xauthEntry
	for len(b) > 0 {
		if len(b) < 2 {
			return nil, errXauthTruncated
		}
		e := xauthEntry{family: binary.BigEndian.Uint16(b)}
		b = b[2:]
		for _, f := range []*string{&e.address, &e.number, &e.name, &e.data} {
			if len(b) < 2 {
				return nil, errXauthTruncated
			}
			n := int(binary.BigEndian.Uint16(b))
			if len(b) < 2+n {
				return nil, errXauthTruncated
			}
			*f = string(b[2 : 2+n])
			b = b[2+n:]
		}
		es = append(es, e)
	}
	return es, nil
}

// pickCookie selects the MIT-MAGIC-COOKIE-1 for the display: first a Local
// entry for this hostname and display number, then any entry for the display
// number. It returns empty strings when none matches.
func pickCookie(es []xauthEntry, hostname, number string) (name, data string) {
	match := func(local bool) (string, string, bool) {
		for _, e := range es {
			if e.name != mitMagicCookie || e.number != number {
				continue
			}
			if local && (e.family != familyLocal || e.address != hostname) {
				continue
			}
			return e.name, e.data, true
		}
		return "", "", false
	}
	if name, data, ok := match(true); ok {
		return name, data
	}
	name, data, _ = match(false)
	return name, data
}
