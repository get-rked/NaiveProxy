package forwardproxy

import (
 "net/http/httptest"
 "strings"
 "sync/atomic"
 "testing"
)

func TestCountingWriterPreservesHTTPResponseFlush(t *testing.T) {
 recorder := httptest.NewRecorder()
 counter := &atomic.Int64{}
 wrapped := &countingWriter{Writer: recorder, counter: counter}
 written, err := flushingIoCopy(wrapped, strings.NewReader("streamed-response"), make([]byte, 4), NoPadding)
 if err != nil { t.Fatalf("flushingIoCopy returned error: %v", err) }
 if written != int64(len("streamed-response")) { t.Fatalf("written=%d", written) }
 if recorder.Body.String() != "streamed-response" { t.Fatalf("body=%q", recorder.Body.String()) }
 if !recorder.Flushed { t.Fatal("wrapped HTTP response writer was not flushed") }
 if counter.Load() != int64(len("streamed-response")) { t.Fatalf("counted=%d", counter.Load()) }
}
