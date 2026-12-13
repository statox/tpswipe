package x11

import (
	"io"
	"net"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// req is one request the fake server received. body holds the whole
// request, including its 4-byte header, so encoder offsets apply.
type req struct {
	op   uint8
	body []byte
}

// fakeServer is a minimal X server on a unix socket. It accepts one
// connection, answers the setup, InternAtom (atoms 100, 101, ...) and
// GetModifierMapping (fakeModifierMapping), and records every request.
type fakeServer struct {
	ln        net.Listener
	connected chan struct{}

	mu       sync.Mutex // guards conn writes, reqs and authName
	conn     net.Conn
	reqs     []req
	authName string
}

var fakeSetup = setupInfo{idBase: 0x200000, idMask: 0x1fffff, root: 0x100, white: 0xffffff, black: 0, rootDepth: 24, rootVisual: 0x21}

// fakeModifierMapping is the GetModifierMapping reply body after the 32-byte
// header: two keycodes per modifier, Shift = [Shift_L (50)], Mod4 =
// [Super_L (133)], every other slot unused.
var fakeModifierMapping = func() []byte {
	b := make([]byte, 8*2)
	b[0] = 50    // Shift
	b[6*2] = 133 // Mod4
	return b
}()

func newFakeServer(t *testing.T) (string, *fakeServer) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "X0")
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	s := &fakeServer{ln: ln, connected: make(chan struct{})}
	go s.serve()
	t.Cleanup(func() {
		ln.Close()
		s.Disconnect()
	})
	return path, s
}

func (s *fakeServer) serve() {
	c, err := s.ln.Accept()
	if err != nil {
		return
	}
	s.mu.Lock()
	s.conn = c
	s.mu.Unlock()
	hdr := make([]byte, 12)
	if _, err := io.ReadFull(c, hdr); err != nil {
		return
	}
	nameLen, dataLen := int(le.Uint16(hdr[6:])), int(le.Uint16(hdr[8:]))
	auth := make([]byte, nameLen+pad(nameLen)+dataLen+pad(dataLen))
	if _, err := io.ReadFull(c, auth); err != nil {
		return
	}
	s.mu.Lock()
	s.authName = string(auth[:nameLen])
	_, err = c.Write(buildSetupReply(fakeSetup))
	s.mu.Unlock()
	close(s.connected)
	if err != nil {
		return
	}
	var seq uint16
	atom := uint32(100)
	for {
		h := make([]byte, 4)
		if _, err := io.ReadFull(c, h); err != nil {
			return
		}
		body := make([]byte, 4*int(le.Uint16(h[2:])))
		copy(body, h)
		if _, err := io.ReadFull(c, body[4:]); err != nil {
			return
		}
		seq++
		s.mu.Lock()
		s.reqs = append(s.reqs, req{op: h[0], body: body})
		if h[0] == opInternAtom {
			var r [32]byte
			r[0] = kindReply
			le.PutUint16(r[2:], seq)
			le.PutUint32(r[8:], atom)
			atom++
			c.Write(r[:])
		}
		if h[0] == opGetModifierMapping {
			r := make([]byte, 32, 32+len(fakeModifierMapping))
			r[0], r[1] = kindReply, uint8(len(fakeModifierMapping)/8)
			le.PutUint16(r[2:], seq)
			le.PutUint32(r[4:], uint32(len(fakeModifierMapping)/4))
			c.Write(append(r, fakeModifierMapping...))
		}
		s.mu.Unlock()
	}
}

// Requests returns a copy of the requests received so far.
func (s *fakeServer) Requests() []req {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]req(nil), s.reqs...)
}

// AuthName returns the authorization protocol name the client sent.
func (s *fakeServer) AuthName() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.authName
}

// Send writes a 32-byte event or error to the client once it is connected.
func (s *fakeServer) Send(ev [32]byte) {
	<-s.connected
	s.mu.Lock()
	defer s.mu.Unlock()
	s.conn.Write(ev[:])
}

// Disconnect closes the client connection, if any.
func (s *fakeServer) Disconnect() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conn != nil {
		s.conn.Close()
	}
}

// waitFor polls the recorded requests until cond holds or 2s pass.
func (s *fakeServer) waitFor(t *testing.T, what string, cond func([]req) bool) []req {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		rs := s.Requests()
		if cond(rs) {
			return rs
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s; got %d requests", what, len(rs))
		}
		time.Sleep(time.Millisecond)
	}
}
