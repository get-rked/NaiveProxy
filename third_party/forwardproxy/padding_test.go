package forwardproxy

import (
	"bytes"
	"io"
	"testing"
)

func TestPaddingStreamRoundTripFirstEightFrames(t *testing.T) {
	var wire bytes.Buffer
	writer := newPaddingWriter(&wire)
	payloads := [][]byte{
		[]byte("client hello"),
		[]byte("settings"),
		[]byte("connect headers"),
		[]byte("first tunnel bytes"),
		[]byte("dns query"),
		[]byte("dns response"),
		[]byte("application data"),
		[]byte("last padded frame"),
		[]byte("unpadded tail"),
	}
	var want []byte
	for _, payload := range payloads {
		if n, err := writer.Write(payload); err != nil || n != len(payload) {
			t.Fatalf("write %q: n=%d err=%v", payload, n, err)
		}
		want = append(want, payload...)
	}

	reader := &paddingReader{source: bytes.NewReader(wire.Bytes())}
	got, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("decode padded stream: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("padding round trip mismatch: got %q want %q", got, want)
	}
}

func TestPaddingReaderHandlesPartialReads(t *testing.T) {
	var wire bytes.Buffer
	writer := newPaddingWriter(&wire)
	payload := bytes.Repeat([]byte("fragment"), 1024)
	if _, err := writer.Write(payload); err != nil {
		t.Fatal(err)
	}
	reader := &paddingReader{source: bytes.NewReader(wire.Bytes())}
	got := make([]byte, len(payload))
	if _, err := io.ReadFull(reader, got); err != nil {
		t.Fatalf("read padded payload in fragments: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatal("partial-read padding round trip mismatch")
	}
}

func TestMakePaddingHeader(t *testing.T) {
	header, err := makePaddingHeader()
	if err != nil {
		t.Fatal(err)
	}
	if len(header) < 30 || len(header) >= 62 {
		t.Fatalf("padding header length %d outside [30, 62)", len(header))
	}
	for i, char := range header {
		if i < 16 {
			if !bytes.Contains([]byte("!#$()+<>?@[]^`{}"), []byte(string(char))) {
				t.Fatalf("unexpected padding header character %q at %d", char, i)
			}
		} else if char != '~' {
			t.Fatalf("unexpected padding header suffix character %q at %d", char, i)
		}
	}
}
