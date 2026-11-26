package forwardproxy

import (
	"bytes"
	"encoding/binary"
	"net"
	"testing"
)

func TestReadUoTAddress(t *testing.T) {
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
			host, port, err := readUoTAddress(bytes.NewReader(test.wire))
			if err != nil {
				t.Fatal(err)
			}
			if host != test.host || port != test.port {
				t.Fatalf("got %s:%d, want %s:%d", host, port, test.host, test.port)
			}
		})
	}
}

func TestReadUoTAddressRejectsUnknownType(t *testing.T) {
	if _, _, err := readUoTAddress(bytes.NewReader([]byte{3})); err == nil {
		t.Fatal("unsupported address type accepted")
	}
}

func TestAppendAndReadUoTAddressRoundTrip(t *testing.T) {
	for _, host := range []string{"203.0.113.9", "2001:db8::9", "udp.example.com"} {
		wire, err := appendUoTAddress(nil, host, 5353)
		if err != nil {
			t.Fatal(err)
		}
		gotHost, gotPort, err := readUoTAddress(bytes.NewReader(wire))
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
