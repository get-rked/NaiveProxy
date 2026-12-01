package forwardproxy

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"io"
	"net/http"
)

const (
	paddingFrameCount = 8
	maxPaddingBytes   = 255
)

var errInvalidPaddingFrame = errors.New("invalid NaiveProxy padding frame")

// makePaddingHeader advertises support for the NaiveProxy padding protocol.
// The alphabet is deliberately chosen so HTTP/2 header compression does not
// Huffman-encode these bytes.
func makePaddingHeader() (string, error) {
	var entropy [9]byte
	if _, err := rand.Read(entropy[:]); err != nil {
		return "", err
	}
	length := 30 + int(entropy[0]&31)
	const alphabet = "!#$()+<>?@[]^`{}"
	out := make([]byte, length)
	bits := binary.LittleEndian.Uint64(entropy[1:])
	for i := 0; i < 16; i++ {
		out[i] = alphabet[bits&15]
		bits >>= 4
	}
	for i := 16; i < len(out); i++ {
		out[i] = '~'
	}
	return string(out), nil
}

func randomPaddingSize() (byte, error) {
	var b [1]byte
	if _, err := rand.Read(b[:]); err != nil {
		return 0, err
	}
	return b[0], nil
}

// paddingReadCloser removes the first eight NaiveProxy payload padding frames
// while preserving the original request body's close semantics.
type paddingReadCloser struct {
	source io.ReadCloser
	reader *paddingReader
}

func newPaddingReadCloser(source io.ReadCloser) *paddingReadCloser {
	return &paddingReadCloser{source: source, reader: &paddingReader{source: source}}
}

func (r *paddingReadCloser) Read(p []byte) (int, error) { return r.reader.Read(p) }
func (r *paddingReadCloser) Close() error              { return r.source.Close() }

type paddingReader struct {
	source      io.Reader
	frames      int
	remaining   int
	paddingLeft int
}

func (r *paddingReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	for {
		if r.frames >= paddingFrameCount {
			return r.source.Read(p)
		}
		if r.remaining == 0 && r.paddingLeft == 0 {
			var header [3]byte
			if _, err := io.ReadFull(r.source, header[:]); err != nil {
				return 0, err
			}
			r.remaining = int(header[0])<<8 | int(header[1])
			r.paddingLeft = int(header[2])
			r.frames++
			if r.remaining == 0 {
				if r.paddingLeft > 0 {
					if _, err := io.CopyN(io.Discard, r.source, int64(r.paddingLeft)); err != nil {
						return 0, err
					}
					r.paddingLeft = 0
				}
				continue
			}
		}

		want := len(p)
		if want > r.remaining {
			want = r.remaining
		}
		n, err := io.ReadFull(r.source, p[:want])
		r.remaining -= n
		if r.remaining == 0 && r.paddingLeft > 0 {
			_, padErr := io.CopyN(io.Discard, r.source, int64(r.paddingLeft))
			r.paddingLeft = 0
			if err == nil {
				err = padErr
			}
		}
		if n > 0 {
			if err == io.EOF || err == io.ErrUnexpectedEOF {
				return n, nil
			}
			return n, err
		}
		return 0, err
	}
}

// paddingWriter adds up to eight length-prefixed payload padding frames.
// It also exposes the underlying ResponseWriter for ResponseController.Flush.
type paddingWriter struct {
	destination io.Writer
	frames      int
}

func newPaddingWriter(destination io.Writer) *paddingWriter {
	return &paddingWriter{destination: destination}
}

func (w *paddingWriter) Write(p []byte) (int, error) {
	original := len(p)
	for len(p) > 0 && w.frames < paddingFrameCount {
		chunk := len(p)
		if chunk > 65535 {
			chunk = 65535
		}
		paddingSize, err := randomPaddingSize()
		if err != nil {
			return original - len(p), err
		}
		var header [3]byte
		binary.BigEndian.PutUint16(header[:2], uint16(chunk))
		header[2] = paddingSize
		if _, err := writeFull(w.destination, header[:]); err != nil {
			return original - len(p), err
		}
		if _, err := writeFull(w.destination, p[:chunk]); err != nil {
			return original - len(p), err
		}
		if paddingSize > 0 {
			var padding [maxPaddingBytes]byte
			if _, err := writeFull(w.destination, padding[:int(paddingSize)]); err != nil {
				return original - len(p), err
			}
		}
		p = p[chunk:]
		w.frames++
	}
	if len(p) > 0 {
		n, err := w.destination.Write(p)
		consumed := original - len(p) + n
		if err != nil {
			return consumed, err
		}
		if n != len(p) {
			return consumed, io.ErrShortWrite
		}
	}
	return original, nil
}

func (w *paddingWriter) Flush() {
	_ = w.FlushError()
}

func (w *paddingWriter) FlushError() error {
	if responseWriter, ok := w.destination.(http.ResponseWriter); ok {
		return http.NewResponseController(responseWriter).Flush()
	}
	if flusher, ok := w.destination.(http.Flusher); ok {
		flusher.Flush()
		return nil
	}
	return http.ErrNotSupported
}

func (w *paddingWriter) Unwrap() http.ResponseWriter {
	if unwrapped, ok := w.destination.(interface{ Unwrap() http.ResponseWriter }); ok {
		return unwrapped.Unwrap()
	}
	if rw, ok := w.destination.(http.ResponseWriter); ok {
		return rw
	}
	return nil
}

func preparePaddingStream(w http.ResponseWriter, r *http.Request) (io.ReadCloser, io.Writer, error) {
	header, err := makePaddingHeader()
	if err != nil {
		return nil, nil, err
	}
	w.Header().Set("Padding", header)
	body := r.Body
	var destination io.Writer = w
	if r.Header.Get("Padding") != "" {
		body = newPaddingReadCloser(body)
		destination = newPaddingWriter(destination)
	}
	return body, destination, nil
}
