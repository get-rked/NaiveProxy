package forwardproxy

import (
	"bytes"
	"encoding/binary"
	"net"
	"testing"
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

func TestUoTResponseAddressUsesResolvedUDPSource(t *testing.T) {
	target, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer target.Close()

	remote := target.LocalAddr().(*net.UDPAddr)
	conn, err := net.DialUDP("udp4", nil, remote)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	host, port, err := uotResponseAddress(conn)
	if err != nil {
		t.Fatal(err)
	}
	if host != "127.0.0.1" || port != uint16(remote.Port) {
		t.Fatalf("got response source %s:%d, want 127.0.0.1:%d", host, port, remote.Port)
	}

	wire, err := appendUoTAddressV1(nil, host, port)
	if err != nil {
		t.Fatal(err)
	}
	gotHost, gotPort, err := readUoTAddressV1(bytes.NewReader(wire))
	if err != nil {
		t.Fatal(err)
	}
	if gotHost != "127.0.0.1" || gotPort != uint16(remote.Port) {
		t.Fatalf("encoded response source %s:%d, want 127.0.0.1:%d", gotHost, gotPort, remote.Port)
	}
}
