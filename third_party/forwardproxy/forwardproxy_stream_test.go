package forwardproxy

import (
	"errors"
	"io"
	"net"
	"sync"
	"testing"
	"time"
)

type testBlockingReadCloser struct {
	once sync.Once
	done chan struct{}
}

func newTestBlockingReadCloser() *testBlockingReadCloser {
	return &testBlockingReadCloser{done: make(chan struct{})}
}

func (r *testBlockingReadCloser) Read([]byte) (int, error) {
	<-r.done
	return 0, io.ErrClosedPipe
}

func (r *testBlockingReadCloser) Close() error {
	r.once.Do(func() { close(r.done) })
	return nil
}

type testFailingWriter struct{ err error }

func (w testFailingWriter) Write([]byte) (int, error) { return 0, w.err }

type testErrorReader struct{ err error }

func (r testErrorReader) Read([]byte) (int, error) { return 0, r.err }
func (testErrorReader) Close() error               { return nil }

type testWriterFunc func([]byte) (int, error)

func (f testWriterFunc) Write(p []byte) (int, error) { return f(p) }

func TestDualStreamReturnsDownstreamFailureWithoutWaitingForUpload(t *testing.T) {
	target, peer := net.Pipe()
	defer peer.Close()
	defer target.Close()

	reader := newTestBlockingReadCloser()
	defer reader.Close()
	writerErr := errors.New("downstream closed")
	done := make(chan error, 1)
	go func() {
		done <- dualStream(target, reader, testFailingWriter{err: writerErr}, false)
	}()
	go func() {
		_, _ = peer.Write([]byte("response"))
		_ = peer.Close()
	}()

	select {
	case err := <-done:
		if !errors.Is(err, writerErr) {
			t.Fatalf("dualStream error = %v, want %v", err, writerErr)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("dualStream did not stop after downstream failure")
	}
}

func TestDualStreamDoesNotWaitForUploadPump(t *testing.T) {
	target, peer := net.Pipe()
	defer peer.Close()
	defer target.Close()

	reader := newTestBlockingReadCloser()
	defer reader.Close()

	var response []byte
	writer := testWriterFunc(func(p []byte) (int, error) {
		response = append(response, p...)
		return len(p), nil
	})

	done := make(chan error, 1)
	go func() {
		done <- dualStream(target, reader, writer, false)
	}()
	go func() {
		_, _ = peer.Write([]byte("response"))
		_ = peer.Close()
	}()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("dualStream error = %v, want nil", err)
		}
		if string(response) != "response" {
			t.Fatalf("downstream response = %q, want %q", response, "response")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("dualStream waited for the still-open upload direction")
	}
}
