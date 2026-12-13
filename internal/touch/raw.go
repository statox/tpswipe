// Package touch decodes raw Linux evdev multitouch streams into frames of
// finger positions.
package touch

import (
	"encoding/binary"
	"errors"
	"io"
)

// evdev event types, codes and multitouch axes used by the decoder.
const (
	EvSyn = 0x00
	EvAbs = 0x03

	SynReport  = 0
	SynDropped = 3

	AbsMTSlot       = 0x2f
	AbsMTPositionX  = 0x35
	AbsMTPositionY  = 0x36
	AbsMTTrackingID = 0x39
)

// recordSize is the size of a struct input_event on 64-bit Linux.
const recordSize = 24

// RawEvent is one evdev event without its timestamp.
type RawEvent struct {
	Type, Code uint16
	Value      int32
}

// ReadRaw reads 24-byte little-endian input_event records from r and sends
// them to out. It returns nil at a clean EOF and io.ErrUnexpectedEOF when the
// stream ends inside a record. Other read errors are returned as is.
func ReadRaw(r io.Reader, out chan<- RawEvent) error {
	buf := make([]byte, recordSize)
	for {
		if _, err := io.ReadFull(r, buf); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		out <- RawEvent{
			Type:  binary.LittleEndian.Uint16(buf[16:]),
			Code:  binary.LittleEndian.Uint16(buf[18:]),
			Value: int32(binary.LittleEndian.Uint32(buf[20:])),
		}
	}
}
