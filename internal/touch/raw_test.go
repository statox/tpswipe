package touch

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"slices"
	"testing"
)

// rec builds one 24-byte little-endian input_event record.
func rec(t *testing.T, typ, code uint16, val int32) []byte {
	t.Helper()
	b := make([]byte, 24)
	binary.LittleEndian.PutUint16(b[16:], typ)
	binary.LittleEndian.PutUint16(b[18:], code)
	binary.LittleEndian.PutUint32(b[20:], uint32(val))
	return b
}

func readAll(t *testing.T, data []byte) ([]RawEvent, error) {
	t.Helper()
	out := make(chan RawEvent, 16)
	err := ReadRaw(bytes.NewReader(data), out)
	close(out)
	var got []RawEvent
	for e := range out {
		got = append(got, e)
	}
	return got, err
}

func TestReadRaw(t *testing.T) {
	var data []byte
	data = append(data, rec(t, EvAbs, AbsMTPositionX, 1200)...)
	data = append(data, rec(t, EvAbs, AbsMTTrackingID, -1)...)
	data = append(data, rec(t, EvSyn, SynReport, 0)...)
	got, err := readAll(t, data)
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	want := []RawEvent{
		{EvAbs, AbsMTPositionX, 1200},
		{EvAbs, AbsMTTrackingID, -1},
		{EvSyn, SynReport, 0},
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestReadRawPartialRecord(t *testing.T) {
	data := append(rec(t, EvSyn, SynReport, 0), make([]byte, 10)...)
	got, err := readAll(t, data)
	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("err = %v, want ErrUnexpectedEOF", err)
	}
	if len(got) != 1 {
		t.Errorf("got %d events, want 1", len(got))
	}
}
