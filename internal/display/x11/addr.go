// Package x11 draws the live view in an X11 window by speaking the core X
// protocol directly over the server's unix socket. It needs no Xlib and no
// third-party modules.
package x11

import (
	"fmt"
	"strings"
)

// parseDisplay maps a DISPLAY value to the unix socket path and display
// number. It accepts ":N[.S]" (the standard /tmp/.X11-unix/XN socket) and
// "/path/to/socket:N[.S]". TCP hosts are not supported.
func parseDisplay(s string) (socket string, number string, err error) {
	i := strings.LastIndexByte(s, ':')
	if i < 0 {
		return "", "", fmt.Errorf("invalid DISPLAY %q: missing ':'", s)
	}
	host, rest := s[:i], s[i+1:]
	number, _, _ = strings.Cut(rest, ".")
	if number == "" || strings.Trim(number, "0123456789") != "" {
		return "", "", fmt.Errorf("invalid DISPLAY %q: bad display number", s)
	}
	switch {
	case host == "":
		return "/tmp/.X11-unix/X" + number, number, nil
	case strings.HasPrefix(host, "/"):
		return host, number, nil
	default:
		return "", "", fmt.Errorf("unsupported DISPLAY %q: only local unix sockets are supported", s)
	}
}
