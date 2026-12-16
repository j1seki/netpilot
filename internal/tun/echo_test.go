package tun

import (
	"bytes"
	"net"
	"net/netip"
	"os"
	"testing"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/header"
)

func TestEchoRejectsMismatchedAndCorruptReplies(t *testing.T) {
	for _, v6 := range []bool{false, true} {
		src, dst := tcpip.AddrFrom4([4]byte{192, 0, 2, 10}), tcpip.AddrFrom4([4]byte{192, 0, 2, 11})
		request, response := byte(header.ICMPv4Echo), byte(header.ICMPv4EchoReply)
		if v6 {
			src, dst = tcpip.AddrFrom16([16]byte{32, 1, 13, 184, 1}), tcpip.AddrFrom16([16]byte{32, 1, 13, 184, 2})
			request, response = byte(header.ICMPv6EchoRequest), byte(header.ICMPv6EchoReply)
		}
		wire := []byte{request, 0, 0, 0, 10, 11, 1, 2, 3, 4, 5}
		setEchoChecksum(wire, src, dst)
		reply := bytes.Clone(wire)
		reply[0] = response
		setEchoChecksum(reply, dst, src)
		valid := func(b []byte) bool { return validEchoReply(b, wire, response, dst, src) }
		if !valid(reply) || valid(wire) || valid(nil) || valid(reply[:7]) || valid(append(bytes.Clone(reply), 0)) {
			t.Fatalf("failed to distinguish a matching reply, IPv6=%v", v6)
		}
		for i := range reply {
			changed := bytes.Clone(reply)
			changed[i] ^= 1
			if i != 2 && i != 3 {
				setEchoChecksum(changed, dst, src)
			}
			if valid(changed) {
				t.Fatalf("accepted changed byte %d, IPv6=%v", i, v6)
			}
		}
	}
}

// Tests the actual OS ICMP sockets, including the Windows interface binding,
// without installing Wintun or changing any routes.
func TestEchoLoopback(t *testing.T) {
	if os.Getenv("NETPILOT_TEST_ECHO") != "1" {
		t.Skip("set NETPILOT_TEST_ECHO=1 on a host with ICMP socket permissions")
	}
	links, err := net.Interfaces()
	if err != nil {
		t.Fatal(err)
	}
	for _, link := range links {
		if link.Flags&net.FlagLoopback == 0 || link.Flags&net.FlagUp == 0 {
			continue
		}
		addr := netip.MustParseAddr("127.0.0.1")
		msg := []byte{byte(header.ICMPv4Echo), 0, 0, 0, 1, 2, 3, 4, 'n', 'p', '1'}
		reply := exchangeEcho(t.Context(), addr, addr, link.Index, 64, msg)
		if len(reply) != len(msg) || reply[0] != byte(header.ICMPv4EchoReply) || !bytes.Equal(reply[8:], msg[8:]) {
			t.Fatalf("missing or invalid loopback reply on %s: %x", link.Name, reply)
		}
		return
	}
	t.Fatal("no active loopback adapter")
}
