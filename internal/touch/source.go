package touch

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"syscall"
	"unsafe"
)

// EVIOCGABS(code) = _IOR('E', 0x40+code, struct input_absinfo), 24 bytes.
const (
	eviocgabsX = 0x80184575
	eviocgabsY = 0x80184576
)

// Range is the multitouch position range and resolution of a pad.
type Range struct{ MinX, MaxX, MinY, MaxY, ResX, ResY int32 }

// Aspect returns the physical width/height ratio, using the resolution when
// both axes have one and unit ratio otherwise. It returns 0 when degenerate.
func (r Range) Aspect() float64 {
	w, h := float64(r.MaxX-r.MinX), float64(r.MaxY-r.MinY)
	if w <= 0 || h <= 0 {
		return 0
	}
	if r.ResX > 0 && r.ResY > 0 {
		w /= float64(r.ResX)
		h /= float64(r.ResY)
	}
	return w / h
}

func absInfo(f *os.File, req uintptr) ([6]int32, error) {
	var info [6]int32 // value, min, max, fuzz, flat, resolution
	// Use SyscallConn rather than Fd: Fd switches the file to blocking mode,
	// which would stop Close from unblocking a pending read.
	rc, err := f.SyscallConn()
	if err != nil {
		return info, fmt.Errorf("EVIOCGABS: %w", err)
	}
	var errno syscall.Errno
	if err := rc.Control(func(fd uintptr) {
		_, _, errno = syscall.Syscall(syscall.SYS_IOCTL, fd, req, uintptr(unsafe.Pointer(&info)))
	}); err != nil {
		return info, fmt.Errorf("EVIOCGABS: %w", err)
	}
	if errno != 0 {
		return info, fmt.Errorf("EVIOCGABS: %w", errno)
	}
	return info, nil
}

// Ranges reads the multitouch X and Y ranges of the evdev device f.
func Ranges(f *os.File) (Range, error) {
	x, err := absInfo(f, eviocgabsX)
	if err != nil {
		return Range{}, err
	}
	y, err := absInfo(f, eviocgabsY)
	if err != nil {
		return Range{}, err
	}
	return Range{MinX: x[1], MaxX: x[2], ResX: x[5], MinY: y[1], MaxY: y[2], ResY: y[5]}, nil
}

// ErrDeviceEnded means the touch device stream ended while we were reading.
var ErrDeviceEnded = errors.New("touch device stream ended")

// Source streams decoded frames from an evdev device node.
type Source struct {
	Device string
	Log    *slog.Logger
}

// Run sends the pad range once (when available) and then every decoded frame.
// It returns nil when ctx is cancelled and an error wrapping ErrDeviceEnded if
// the device stream ends on its own. It never closes its channels.
func (s Source) Run(ctx context.Context, ranges chan<- Range, out chan<- Frame) error {
	f, err := os.Open(s.Device)
	if err != nil {
		return fmt.Errorf("open touch device: %w", err)
	}
	defer f.Close()

	if r, err := Ranges(f); err != nil {
		s.Log.Warn("touch range unavailable", "error", err)
	} else {
		select {
		case ranges <- r:
		case <-ctx.Done():
			return nil
		}
	}

	raw := make(chan RawEvent)
	readDone := make(chan error, 1)
	go func() { readDone <- ReadRaw(f, raw) }()

	stop := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			f.Close() // unblock the read
		case <-stop:
		}
	}()

	// finish closes the file and drains raw so the reader goroutine can exit.
	finish := func() error {
		close(stop)
		f.Close()
		for {
			select {
			case err := <-readDone:
				return err
			case <-raw:
			}
		}
	}

	var dec Decoder
	for {
		select {
		case <-ctx.Done():
			finish()
			return nil
		case e := <-raw:
			fr, ok := dec.Feed(e)
			if !ok {
				continue
			}
			select {
			case out <- fr:
			case <-ctx.Done():
				finish()
				return nil
			}
		case err := <-readDone:
			close(stop)
			if ctx.Err() != nil {
				return nil
			}
			if err != nil {
				return fmt.Errorf("%w: %v", ErrDeviceEnded, err)
			}
			return ErrDeviceEnded
		}
	}
}
