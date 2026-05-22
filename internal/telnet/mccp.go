package telnet

import (
	"compress/zlib"
	"fmt"
	"io"
)

// mccpReader wraps a zlib decompression reader around the remaining buffered
// bytes after the MCCP2 subnegotiation SE byte, plus the underlying conn.
type mccpReader struct {
	z io.ReadCloser
}

func newMCCPReader(r io.Reader, buffered []byte) (*mccpReader, error) {
	// Prepend any bytes already read from the network before MCCP started.
	combined := io.MultiReader(newByteReader(buffered), r)
	z, err := zlib.NewReader(combined)
	if err != nil {
		return nil, fmt.Errorf("mccp zlib init: %w", err)
	}
	return &mccpReader{z: z}, nil
}

func (m *mccpReader) Read(p []byte) (int, error) {
	return m.z.Read(p)
}

func (m *mccpReader) Close() error {
	return m.z.Close()
}

// byteReader is an io.Reader over a fixed byte slice.
type byteReader struct {
	b   []byte
	pos int
}

func newByteReader(b []byte) *byteReader { return &byteReader{b: b} }

func (br *byteReader) Read(p []byte) (int, error) {
	if br.pos >= len(br.b) {
		return 0, io.EOF
	}
	n := copy(p, br.b[br.pos:])
	br.pos += n
	return n, nil
}
