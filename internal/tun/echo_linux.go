package tun

import (
	"net"
	"net/netip"
	"os"

	"golang.org/x/sys/unix"

	"netpilot/internal/nics"
)

func init() {
	listenPingDatagram = linuxPingSocket
}

// A Linux ICMP datagram socket receives only replies for its own echo ID.
// It also works for installations that have CAP_NET_ADMIN without CAP_NET_RAW
// when the user's group is in the kernel's ping_group_range.
func linuxPingSocket(src netip.Addr, index int) *net.UDPConn {
	family, protocol := unix.AF_INET, unix.IPPROTO_ICMP
	var local unix.Sockaddr
	if src.Is6() {
		family, protocol = unix.AF_INET6, unix.IPPROTO_ICMPV6
		local = &unix.SockaddrInet6{Addr: src.As16()}
	} else {
		local = &unix.SockaddrInet4{Addr: src.As4()}
	}
	fd, err := unix.Socket(family, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, protocol)
	if err != nil {
		return nil
	}
	file := os.NewFile(uintptr(fd), "netpilot-ping")
	defer file.Close()
	raw, err := file.SyscallConn()
	if err != nil || nics.ForceEgress(index, src.Is6())("", "", raw) != nil || unix.Bind(fd, local) != nil {
		return nil
	}
	pc, err := net.FilePacketConn(file)
	if err != nil {
		return nil
	}
	c, ok := pc.(*net.UDPConn)
	if !ok {
		pc.Close()
		return nil
	}
	return c
}
