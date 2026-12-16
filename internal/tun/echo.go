package tun

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"net"
	"net/netip"
	"sync"
	"time"

	"golang.org/x/net/ipv4"
	"golang.org/x/net/ipv6"
	"gvisor.dev/gvisor/pkg/buffer"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/checksum"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/stack"

	"netpilot/internal/engine"
	"netpilot/internal/nics"
)

// tun2socks and the IPv6 stack normally answer echo requests locally for
// every captured address. Consume requests even on failure, so a silent
// server cannot appear reachable and no local response can win the race.
type echoRelay struct {
	stack *stack.Stack
	b     *engine.Balancer

	mu     sync.Mutex
	ctx    context.Context
	cancel context.CancelFunc
	busy   chan struct{}
	wg     sync.WaitGroup
}

func installEchoRelay(s *stack.Stack, b *engine.Balancer) *echoRelay {
	r := &echoRelay{stack: s, b: b, busy: make(chan struct{}, 64)}
	s.SetTransportProtocolHandler(header.ICMPv4ProtocolNumber, r.handle)
	s.SetTransportProtocolHandler(header.ICMPv6ProtocolNumber, r.handle)
	return r
}

// The macOS adapter can stay open across multiple On/Off cycles.
func (r *echoRelay) start() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ctx, r.cancel = context.WithCancel(context.Background())
}

func (r *echoRelay) stop() {
	if r == nil {
		return
	}
	r.mu.Lock()
	if r.cancel != nil {
		r.cancel()
		r.ctx, r.cancel = nil, nil
	}
	r.mu.Unlock()
	r.wg.Wait()
}

func (r *echoRelay) handle(id stack.TransportEndpointID, pkt *stack.PacketBuffer) bool {
	h := pkt.TransportHeader().Slice()
	v6 := pkt.NetworkProtocolNumber == header.IPv6ProtocolNumber
	if len(h) == 0 || (!v6 && h[0] != byte(header.ICMPv4Echo)) || (v6 && h[0] != byte(header.ICMPv6EchoRequest)) {
		return false
	}
	if len(h) < 8 || h[1] != 0 || pkt.NetworkPacketInfo.LocalAddressBroadcast {
		return true
	}
	dst, ok := netip.AddrFromSlice(id.LocalAddress.AsSlice())
	if !ok || !dst.IsGlobalUnicast() || dst.Is4In6() {
		return true
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ctx == nil {
		return true
	}
	select {
	case r.busy <- struct{}{}:
	default:
		return true
	}
	// Copy only the echo message, never retain the stack's packet buffer.
	body := stack.PayloadSince(pkt.TransportHeader())
	msg := bytes.Clone(body.AsSlice())
	body.Release()
	var ttl uint8
	if v6 {
		ttl = header.IPv6(pkt.NetworkHeader().Slice()).HopLimit()
	} else {
		ttl = header.IPv4(pkt.NetworkHeader().Slice()).TTL()
	}
	nic, proto := pkt.NICID, pkt.NetworkProtocolNumber
	ctx := r.ctx
	r.wg.Go(func() {
		defer func() { <-r.busy }()
		src, index := r.b.EchoLink(dst)
		if !src.IsValid() || index <= 0 || ctx.Err() != nil {
			return
		}
		reply := exchangeEcho(ctx, src, dst, index, ttl, msg)
		if reply == nil || ctx.Err() != nil {
			return
		}
		route, err := r.stack.FindRoute(nic, id.LocalAddress, id.RemoteAddress, proto, false)
		if err != nil {
			return
		}
		defer route.Release()
		transport := header.ICMPv4ProtocolNumber
		if v6 {
			transport = header.ICMPv6ProtocolNumber
		}
		// Translate the reply back to the TUN address and original echo ID.
		copy(reply[4:8], msg[4:8])
		setEchoChecksum(reply, id.LocalAddress, id.RemoteAddress)
		out := stack.NewPacketBuffer(stack.PacketBufferOptions{
			ReserveHeaderBytes: int(route.MaxHeaderLength()),
			Payload:            buffer.MakeWithData(reply),
		})
		defer out.DecRef()
		_ = route.WritePacket(stack.NetworkHeaderParams{Protocol: transport, TTL: route.DefaultTTL()}, out)
	})
	return true
}

func echoSum(msg []byte, src, dst tcpip.Address) uint16 {
	var initial uint16
	if src.Len() == header.IPv6AddressSize {
		initial = header.PseudoHeaderChecksum(header.ICMPv6ProtocolNumber, src, dst, uint16(len(msg)))
	}
	return checksum.Checksum(msg, initial)
}

func setEchoChecksum(msg []byte, src, dst tcpip.Address) {
	msg[2], msg[3] = 0, 0
	binary.BigEndian.PutUint16(msg[2:4], ^echoSum(msg, src, dst))
}

// Linux can grant a user permission to send echo requests without granting
// access to all ICMP traffic. Other platforms use the elevated tunnel.
var listenPingDatagram func(netip.Addr, int) *net.UDPConn

func openEcho(ctx context.Context, src netip.Addr, index int) (net.PacketConn, error) {
	if listenPingDatagram != nil {
		if c := listenPingDatagram(src, index); c != nil {
			return c, nil
		}
	}
	network := "ip4:1"
	if src.Is6() {
		network = "ip6:58"
	}
	lc := net.ListenConfig{Control: nics.ForceEgress(index, src.Is6())}
	return lc.ListenPacket(ctx, network, src.String())
}

// exchangeEcho uses the same interface binding as TCP/UDP to keep its own
// traffic out of the tunnel. A raw socket can see other processes' replies.
// Give each outstanding exchange its own wire ID and sequence, then verify
// the sender, checksum and entire message before returning anything.
func exchangeEcho(ctx context.Context, src, dst netip.Addr, index int, ttl uint8, msg []byte) []byte {
	if len(msg) < 8 || len(msg) > 65535 || ttl == 0 || index <= 0 || !src.IsValid() || src.BitLen() != dst.BitLen() || ctx.Err() != nil {
		return nil
	}
	replyType := byte(header.ICMPv4EchoReply)
	if dst.Is6() {
		replyType = byte(header.ICMPv6EchoReply)
	}
	c, err := openEcho(ctx, src, index)
	if err != nil {
		return nil
	}
	defer c.Close()
	cancel := context.AfterFunc(ctx, func() { c.Close() })
	defer cancel()
	if err := c.SetDeadline(time.Now().Add(4 * time.Second)); err != nil {
		return nil
	}
	if dst.Is6() {
		err = ipv6.NewPacketConn(c).SetHopLimit(int(ttl))
	} else {
		err = ipv4.NewPacketConn(c).SetTTL(int(ttl))
	}
	if err != nil {
		return nil
	}
	local := tcpip.AddrFromSlice(src.AsSlice())
	remote := tcpip.AddrFromSlice(dst.AsSlice())
	wire := bytes.Clone(msg)
	rand.Read(wire[4:8])
	var target net.Addr = &net.IPAddr{IP: dst.AsSlice()}
	if localAddr, ok := c.LocalAddr().(*net.UDPAddr); ok {
		// The Linux ping socket owns the echo ID, exposed as its port.
		binary.BigEndian.PutUint16(wire[4:6], uint16(localAddr.Port))
		target = &net.UDPAddr{IP: dst.AsSlice()}
	}
	setEchoChecksum(wire, local, remote)
	if _, err := c.WriteTo(wire, target); err != nil {
		return nil
	}
	// Go strips the outer IPv4 header after the socket read, so allow room
	// for the longest header as well as the expected echo data.
	buf := make([]byte, len(msg)+header.IPv4MaximumHeaderSize+1)
	for {
		n, from, err := c.ReadFrom(buf)
		if err != nil {
			return nil
		}
		var ip net.IP
		switch a := from.(type) {
		case *net.IPAddr:
			ip = a.IP
		case *net.UDPAddr:
			ip = a.IP
		}
		if !ip.Equal(dst.AsSlice()) {
			continue
		}
		if validEchoReply(buf[:n], wire, replyType, remote, local) {
			return buf[:n]
		}
	}
}

func validEchoReply(reply, wire []byte, typ byte, remote, local tcpip.Address) bool {
	return len(reply) >= 8 && len(reply) == len(wire) && reply[0] == typ && reply[1] == 0 &&
		bytes.Equal(reply[4:], wire[4:]) && echoSum(reply, remote, local) == 0xffff
}
