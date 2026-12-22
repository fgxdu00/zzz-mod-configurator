package rardecode

import (
	"bytes"
	"io"
	"testing"
)

type stubDecoder struct{ fills []func(*decodeReader) error }

func (s *stubDecoder) init(archiveFile, bool, int64, int) {}
func (s *stubDecoder) version() int                       { return decode50Ver }
func (s *stubDecoder) fill(d *decodeReader) error {
	if len(s.fills) == 0 {
		return io.EOF
	}
	f := s.fills[0]
	s.fills = s.fills[1:]
	return f(d)
}

// A filter queued while an earlier filter's block is still being read must keep its place.
func TestFilterQueuedInsideBlock(t *testing.T) {
	const size = 1024
	mark := func(b []byte, _ int64) ([]byte, error) { return bytes.Repeat([]byte{1}, len(b)), nil }
	d := &decodeReader{win: make([]byte, size), size: size}
	d.dec = &stubDecoder{fills: []func(*decodeReader) error{
		func(d *decodeReader) error {
			err := d.queueFilter(&filterBlock{offset: size - 10, length: 20, filter: mark})
			d.w = size
			return err
		},
		func(d *decodeReader) error {
			err := d.queueFilter(&filterBlock{offset: 50, length: 10, filter: mark})
			d.w = 100
			return err
		},
	}}
	got, err := io.ReadAll(d)
	want := make([]byte, size+100)
	copy(want[size-10:], bytes.Repeat([]byte{1}, 20))
	copy(want[size+50:], bytes.Repeat([]byte{1}, 10))
	if err != nil || !bytes.Equal(got, want) {
		t.Error("filters ran in the wrong place", len(got), err)
	}
}
