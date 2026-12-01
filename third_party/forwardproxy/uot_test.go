package forwardproxy

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestReadUoTAddressV1(t *testing.T) {
	tests := []struct {
		name string
		wire []byte
		host string
		port uint16
	}{
		{name: "IPv4", wire: []byte{0, 203, 0, 113, 7, 1, 187}, host: "203.0.113.7", port: 443},
		{name: "IPv6", wire: append(append([]byte{1}, net.ParseIP("2001:db8::7").To16()...), 0x01, 0xbb), host: "2001:db8::7", port: 443},
		{name: "domain", wire: []byte{2, 11, 'e', 'x', 'a', 'm', 'p', 'l', 'e', '.', 'c', 'o', 'm', 0x01, 0xbb}, host: "example.com", port: 443},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			host, port, err := readUoTAddressV1(bytes.NewReader(test.wire))
			if err != nil {
				t.Fatal(err)
			}
			if host != test.host || port != test.port {
				t.Fatalf("got %s:%d, want %s:%d", host, port, test.host, test.port)
			}
		})
	}
}

func TestReadUoTAddressV2UsesSOCKS5AddressTypes(t *testing.T) {
	tests := []struct {
		name string
		wire []byte
		host string
		port uint16
	}{
		{name: "IPv4", wire: []byte{0x01, 203, 0, 113, 7, 0x01, 0xbb}, host: "203.0.113.7", port: 443},
		{name: "IPv6", wire: append(append([]byte{0x04}, net.ParseIP("2001:db8::7").To16()...), 0x01, 0xbb), host: "2001:db8::7", port: 443},
		{name: "domain", wire: []byte{0x03, 11, 'e', 'x', 'a', 'm', 'p', 'l', 'e', '.', 'c', 'o', 'm', 0x01, 0xbb}, host: "example.com", port: 443},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			host, port, err := readUoTAddressV2(bytes.NewReader(test.wire))
			if err != nil {
				t.Fatal(err)
			}
			if host != test.host || port != test.port {
				t.Fatalf("got %s:%d, want %s:%d", host, port, test.host, test.port)
			}
		})
	}
}

func TestReadUoTAddressRejectsUnknownTypes(t *testing.T) {
	if _, _, err := readUoTAddressV1(bytes.NewReader([]byte{3})); err == nil {
		t.Fatal("unsupported UoT v1 address type accepted")
	}
	if _, _, err := readUoTAddressV2(bytes.NewReader([]byte{0x02})); err == nil {
		t.Fatal("unsupported UoT v2 SOCKS address type accepted")
	}
}

func TestAppendAndReadUoTAddressV1RoundTrip(t *testing.T) {
	for _, host := range []string{"203.0.113.9", "2001:db8::9", "udp.example.com"} {
		wire, err := appendUoTAddressV1(nil, host, 5353)
		if err != nil {
			t.Fatal(err)
		}
		gotHost, gotPort, err := readUoTAddressV1(bytes.NewReader(wire))
		if err != nil {
			t.Fatal(err)
		}
		if gotHost != host || gotPort != 5353 {
			t.Fatalf("round trip got %s:%d, want %s:5353", gotHost, gotPort, host)
		}
	}
}

func TestUoTLengthPrefixIsBigEndian(t *testing.T) {
	var raw [2]byte
	binary.BigEndian.PutUint16(raw[:], 1500)
	if !bytes.Equal(raw[:], []byte{0x05, 0xdc}) {
		t.Fatalf("unexpected UoT frame prefix: %x", raw)
	}
}


// synchronizedBuffer records writes from UDP flow goroutines and lets tests
// wait until a response has reached the CONNECT stream.
type synchronizedBuffer struct {
	mu sync.Mutex
	data bytes.Buffer
	notify chan struct{}
}

func (b *synchronizedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	n, err := b.data.Write(p)
	select {
	case b.notify <- struct{}{}:
	default:
	}
	return n, err
}

func (b *synchronizedBuffer) contains(want []byte) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return bytes.Contains(b.data.Bytes(), want)
}

func startUoTEchoServer(t *testing.T) (*net.UDPConn, uint16) {
	t.Helper()
	conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	go func() {
		packet := make([]byte, uotMaxPacketSize)
		for {
			n, addr, readErr := conn.ReadFromUDP(packet)
			if readErr != nil {
				return
			}
			if _, writeErr := conn.WriteToUDP(packet[:n], addr); writeErr != nil {
				return
			}
		}
	}()
	return conn, uint16(conn.LocalAddr().(*net.UDPAddr).Port)
}

func writeUoTPacketFrame(t *testing.T, w io.Writer, port uint16, payload []byte) {
	t.Helper()
	frame, err := appendUoTAddressV1(nil, "127.0.0.1", port)
	if err != nil {
		t.Fatal(err)
	}
	var size [2]byte
	binary.BigEndian.PutUint16(size[:], uint16(len(payload)))
	frame = append(frame, size[:]...)
	frame = append(frame, payload...)
	if _, err := w.Write(frame); err != nil {
		t.Fatal(err)
	}
}

func TestUoTPacketModeSupportsConcurrentIndependentSessions(t *testing.T) {
	_, portA := startUoTEchoServer(t)
	_, portB := startUoTEchoServer(t)

	h := &Handler{aclRules: []aclRule{&aclAllRule{allow: true}}}
	type session struct {
		writer *io.PipeWriter
		output *synchronizedBuffer
		done chan error
	}
	sessions := make([]session, 2)

	for i := range sessions {
		reader, writer := io.Pipe()
		output := &synchronizedBuffer{notify: make(chan struct{}, 1)}
		done := make(chan error, 1)
		sessions[i] = session{writer: writer, output: output, done: done}
		go func() {
			done <- h.serveUoTPacketMode(context.Background(), bufio.NewReader(reader), output, nil, &atomic.Int64{}, &atomic.Int64{})
		}()
	}

	payloads := [][2][]byte{{[]byte("session-one-A"), []byte("session-one-B")}, {[]byte("session-two-A"), []byte("session-two-B")}}
	for i := range sessions {
		writeUoTPacketFrame(t, sessions[i].writer, portA, payloads[i][0])
		writeUoTPacketFrame(t, sessions[i].writer, portB, payloads[i][1])
	}

	for i := range sessions {
		deadline := time.After(3 * time.Second)
		for !sessions[i].output.contains(payloads[i][0]) || !sessions[i].output.contains(payloads[i][1]) {
			select {
			case <-sessions[i].output.notify:
			case <-deadline:
				t.Fatalf("session %d did not receive responses from both UDP destinations", i+1)
			}
		}
		_ = sessions[i].writer.Close()
		select {
		case err := <-sessions[i].done:
			if err != nil {
				t.Fatalf("session %d returned error: %v", i+1, err)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("session %d did not terminate after client stream close", i+1)
		}
	}
}
