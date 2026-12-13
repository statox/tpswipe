package e2e

import (
	"bytes"
	"context"
	bin "encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"testing"
	"time"
)

const (
	opPolyFillArc = 71
	opImageText8  = 76
	opInternAtom  = 16

	opGetModifierMapping = 119
)

var le = bin.LittleEndian

// xreq is one request received by the fake X server; body includes the
// 4-byte header.
type xreq struct {
	op   uint8
	body []byte
}

// fakeX is a minimal X server: it accepts one connection, answers the setup
// InternAtom and GetModifierMapping requests and records every request.
type fakeX struct {
	mu   sync.Mutex
	reqs []xreq
}

func pad4(b []byte) []byte {
	for len(b)%4 != 0 {
		b = append(b, 0)
	}
	return b
}

// setupReply returns a minimal valid success setup reply with one pixmap
// format and one screen holding one TrueColor visual.
func setupReply() []byte {
	var b []byte
	b = le.AppendUint32(b, 1)        // release
	b = le.AppendUint32(b, 0x200000) // resource-id-base
	b = le.AppendUint32(b, 0x1fffff) // resource-id-mask
	b = le.AppendUint32(b, 0)        // motion-buffer-size
	b = le.AppendUint16(b, 4)        // vendor length
	b = le.AppendUint16(b, 0xffff)   // maximum-request-length
	b = append(b, 1, 1)              // screens, formats
	b = append(b, 0, 0, 32, 32, 8, 255)
	b = append(b, 0, 0, 0, 0)
	b = pad4(append(b, "test"...))
	b = append(b, 24, 32, 32, 0, 0, 0, 0, 0) // pixmap format
	// Screen.
	b = le.AppendUint32(b, 0x100)    // root
	b = le.AppendUint32(b, 0x20)     // default colormap
	b = le.AppendUint32(b, 0xffffff) // white
	b = le.AppendUint32(b, 0)        // black
	b = le.AppendUint32(b, 0)        // current input masks
	b = le.AppendUint16(b, 1920)
	b = le.AppendUint16(b, 1080)
	b = le.AppendUint16(b, 508)
	b = le.AppendUint16(b, 286)
	b = le.AppendUint16(b, 1)
	b = le.AppendUint16(b, 1)
	b = le.AppendUint32(b, 0x21) // root visual
	b = append(b, 0, 0, 24, 1)   // backing stores, save unders, depth, nDepths
	b = append(b, 24, 0)         // depth
	b = le.AppendUint16(b, 1)    // visuals
	b = append(b, 0, 0, 0, 0)    // unused
	b = le.AppendUint32(b, 0x21) // visual id
	b = append(b, 4, 8)          // TrueColor, bits per rgb
	b = le.AppendUint16(b, 256)  // colormap entries
	b = le.AppendUint32(b, 0xff0000)
	b = le.AppendUint32(b, 0x00ff00)
	b = le.AppendUint32(b, 0x0000ff)
	b = append(b, 0, 0, 0, 0)
	hdr := []byte{1, 0}
	hdr = le.AppendUint16(hdr, 11)
	hdr = le.AppendUint16(hdr, 0)
	hdr = le.AppendUint16(hdr, uint16(len(b)/4))
	return append(hdr, b...)
}

// startFakeX listens on a unix socket in dir and returns its path.
func startFakeX(t *testing.T, dir string) (string, *fakeX) {
	t.Helper()
	path := filepath.Join(dir, "x.sock")
	ln, err := net.Listen("unix", path)
	must(t, err)
	s := &fakeX{}
	var conn net.Conn
	var connMu sync.Mutex
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		connMu.Lock()
		conn = c
		connMu.Unlock()
		s.serve(c)
	}()
	t.Cleanup(func() {
		ln.Close()
		connMu.Lock()
		defer connMu.Unlock()
		if conn != nil {
			conn.Close()
		}
	})
	return path, s
}

func (s *fakeX) serve(c net.Conn) {
	hdr := make([]byte, 12)
	if _, err := io.ReadFull(c, hdr); err != nil {
		return
	}
	nameLen, dataLen := int(le.Uint16(hdr[6:])), int(le.Uint16(hdr[8:]))
	auth := make([]byte, nameLen+(4-nameLen%4)%4+dataLen+(4-dataLen%4)%4)
	if _, err := io.ReadFull(c, auth); err != nil {
		return
	}
	if _, err := c.Write(setupReply()); err != nil {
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
		s.reqs = append(s.reqs, xreq{op: h[0], body: body})
		if h[0] == opInternAtom {
			var r [32]byte
			r[0] = 1
			le.PutUint16(r[2:], seq)
			le.PutUint32(r[8:], atom)
			atom++
			c.Write(r[:])
		}
		if h[0] == opGetModifierMapping {
			// Two keycodes per modifier: Shift = [Shift_L (50)], Mod4 =
			// [Super_L (133)], every other slot unused.
			r := make([]byte, 32+8*2)
			r[0], r[1] = 1, 2
			le.PutUint16(r[2:], seq)
			le.PutUint32(r[4:], 8*2/4)
			r[32] = 50
			r[32+6*2] = 133
			c.Write(r)
		}
		s.mu.Unlock()
	}
}

// waitFor polls the recorded requests until one satisfies match or 5s pass.
func (s *fakeX) waitFor(t *testing.T, what string, match func(xreq) bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		s.mu.Lock()
		reqs := append([]xreq(nil), s.reqs...)
		s.mu.Unlock()
		for _, r := range reqs {
			if match(r) {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s; got %d requests", what, len(reqs))
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// evdevRec builds one 24-byte little-endian input_event record.
func evdevRec(typ, code uint16, val int32) []byte {
	b := make([]byte, 24)
	le.PutUint16(b[16:], typ)
	le.PutUint16(b[18:], code)
	le.PutUint32(b[20:], uint32(val))
	return b
}

// threeFingerFrame is one SYN_REPORT frame with three active contacts.
func threeFingerFrame() []byte {
	const (
		evSyn, evAbs                 = 0, 3
		slot, posX, posY, trackingID = 0x2f, 0x35, 0x36, 0x39
	)
	var b []byte
	for i := int32(0); i < 3; i++ {
		b = append(b, evdevRec(evAbs, slot, i)...)
		b = append(b, evdevRec(evAbs, trackingID, 10+i)...)
		b = append(b, evdevRec(evAbs, posX, 1000+500*i)...)
		b = append(b, evdevRec(evAbs, posY, 800+100*i)...)
	}
	return append(b, evdevRec(evSyn, 0, 0)...)
}

// liveRun is a started `tpswipe live` with a fake X server and a FIFO device.
type liveRun struct {
	cmd    *exec.Cmd
	stderr *bytes.Buffer
	x      *fakeX
	fifo   *os.File
	done   chan error
}

// startLive starts tpswipe live against a FIFO device and a fake X server.
// The FIFO is opened O_RDWR first so neither side blocks on open.
func startLive(t *testing.T) *liveRun {
	t.Helper()
	e := setup(t, "host-capture.txt", "")
	fifoPath := filepath.Join(e.dir, "fifo")
	must(t, syscall.Mkfifo(fifoPath, 0o600))
	fifo, err := os.OpenFile(fifoPath, os.O_RDWR, 0)
	must(t, err)
	t.Cleanup(func() { fifo.Close() })

	var actions string
	for _, d := range []string{"n", "e", "s", "w"} {
		if actions != "" {
			actions += ","
		}
		actions += fmt.Sprintf(`"swipe3_%s":"true"`, d)
	}
	cfg := fmt.Sprintf(`{"device":%q,"actions":{%s}}`, fifoPath, actions)
	must(t, os.WriteFile(e.config, []byte(cfg), 0o644))

	sock, x := startFakeX(t, e.dir)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	cmd, stderr := e.command(ctx, []string{
		"DISPLAY=" + sock + ":0",
		"TPSWIPE_HOLD=" + filepath.Join(e.dir, "pid"),
	}, "live", "--config", e.config)
	must(t, cmd.Start())
	r := &liveRun{cmd: cmd, stderr: stderr, x: x, fifo: fifo, done: make(chan error, 1)}
	go func() { r.done <- cmd.Wait() }()
	return r
}

// exitCode waits up to 5s for the process to exit and returns its code.
func (r *liveRun) exitCode(t *testing.T) int {
	t.Helper()
	select {
	case err := <-r.done:
		var exitErr *exec.ExitError
		if err != nil && !errors.As(err, &exitErr) {
			t.Fatalf("wait: %v", err)
		}
		return r.cmd.ProcessState.ExitCode()
	case <-time.After(5 * time.Second):
		r.cmd.Process.Kill()
		t.Fatalf("tpswipe live did not exit within 5s\n%s", r.stderr)
		return -1
	}
}

func (r *liveRun) waitForDots(t *testing.T) {
	t.Helper()
	_, err := r.fifo.Write(threeFingerFrame())
	must(t, err)
	r.x.waitFor(t, "PolyFillArc", func(q xreq) bool { return q.op == opPolyFillArc })
	r.x.waitFor(t, "last match text", func(q xreq) bool {
		return q.op == opImageText8 && bytes.Contains(q.body, []byte("swipe3_w (#4)"))
	})
}

func TestLiveShowsDotsAndFinalMatch(t *testing.T) {
	r := startLive(t)
	r.waitForDots(t)
	must(t, r.cmd.Process.Signal(syscall.SIGTERM))
	if code := r.exitCode(t); code != 0 {
		t.Errorf("exit = %d, want 0\n%s", code, r.stderr)
	}
}

func TestLiveDeviceGoneExits1(t *testing.T) {
	r := startLive(t)
	r.waitForDots(t)
	must(t, r.fifo.Close())
	if code := r.exitCode(t); code != 1 {
		t.Errorf("exit = %d, want 1\n%s", code, r.stderr)
	}
}

func TestLiveNoDisplay(t *testing.T) {
	e := setup(t, "host-capture.txt", "")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd, stderr := e.command(ctx, []string{"DISPLAY="}, "live", "--config", e.config)
	err := cmd.Run()
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != 2 {
		t.Errorf("err = %v, want exit 2\n%s", err, stderr)
	}
}
