package x11

import "testing"

func TestParseDisplay(t *testing.T) {
	tests := []struct {
		in      string
		socket  string
		number  string
		wantErr bool
	}{
		{":0", "/tmp/.X11-unix/X0", "0", false},
		{":0.0", "/tmp/.X11-unix/X0", "0", false},
		{":12.1", "/tmp/.X11-unix/X12", "12", false},
		{"/abs/x.sock:3", "/abs/x.sock", "3", false},
		{"", "", "", true},
		{"host:0", "", "", true},
		{":", "", "", true},
		{":x", "", "", true},
		{"0", "", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			socket, number, err := parseDisplay(tt.in)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("parseDisplay(%q) = (%q, %q), want error", tt.in, socket, number)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseDisplay(%q): %v", tt.in, err)
			}
			if socket != tt.socket || number != tt.number {
				t.Errorf("parseDisplay(%q) = (%q, %q), want (%q, %q)", tt.in, socket, number, tt.socket, tt.number)
			}
		})
	}
}
