package nics

import (
	"fmt"
	"net"
	"regexp"
	"strings"
)

// Nic is one physical adapter with the source addresses flows are pinned to: its IPv4 address
// and/or its global IPv6 address (either may be nil).
type Nic struct {
	Name   string
	Index  int // interface index, used to force egress (IP_UNICAST_IF); 0 = don't force
	IP     net.IP
	IP6    net.IP
	Weight float64
	Phone  bool // a phone sharing its mobile data: the scheduler goes easy on it (see engine/phone.go)
}

// Skip is an adapter that was seen but not used, with the reason (shown by `net-merge list`).
type Skip struct{ Name, Reason string }

// Second line of defence after the adapter type check: virtual adapters that report as plain
// Ethernet (virtual switches, VPN TAP drivers, VM host-only adapters, container bridges), matched
// by name or driver description. The anchored names are Linux interface naming conventions.
var (
	virtualName = regexp.MustCompile(`(?i)loopback|vethernet|wsl|tailscale|zerotier|wintun|net-merge|docker|podman|^veth|^virbr|^br-|^vboxnet|^vmnet|^vnet\d|^lxc|^lxdbr|^cni|^flannel|^wg\d|^tun\d|^tap\d|^zt`)
	virtualDesc = regexp.MustCompile(`(?i)virtual|vpn|\btap\b|tap-|tunnel|wintun|wireguard|tailscale|zerotier|openvpn|anyconnect|fortinet|vmware|npcap|miniport|teredo|isatap|6to4|pseudo`)
)

// An iPhone or iPad sharing its connection. Personal Hotspot always hands out an address in
// 172.20.10.0/28 with a /28 mask, over USB, Wi-Fi and Bluetooth alike, so the address finds it on
// every OS and with -include (which skips the adapter details). Both have to match: office and
// campus networks on 172.20.0.0/16 can hand out 172.20.10.x too, but not with a /28. The
// description catches a tether that has no IPv4 address yet: "iPhone USB" on macOS, "Apple Mobile
// Device Ethernet" on Windows, the ipheth driver on Linux.
var (
	iosHotspot = net.IPNet{IP: net.IPv4(172, 20, 10, 0).To4(), Mask: net.CIDRMask(28, 32)}
	iosDesc    = regexp.MustCompile(`(?i)iphone|ipad|apple mobile device|^ipheth$`)
)

func isPhone(ip4 net.IP, maskBits int, desc string) bool {
	return (ip4 != nil && maskBits == 28 && iosHotspot.Contains(ip4)) || iosDesc.MatchString(desc)
}

func DiscoverNics(include []string, weights map[string]float64) ([]Nic, error) {
	nics, _, err := DiscoverNicsDetailed(include, weights)
	return nics, err
}

// IsVirtualName reports whether an interface name is a well-known VPN, tunnel or
// software adapter. It is a cheap name-only fallback for callers that only have a
// net.Interface value; VirtualAdapterMap uses the richer platform metadata.
func IsVirtualName(name string) bool {
	return virtualName.MatchString(name)
}

// VirtualAdapterMap returns the adapters the platform reports as virtual/tunnel
// interfaces, keyed by interface index. The value is a human-readable reason.
// A missing index means the adapter looks like real hardware.
func VirtualAdapterMap() map[int]string {
	infos, err := adapterInfos()
	if err != nil || infos == nil {
		return nil
	}
	out := make(map[int]string)
	for idx, ai := range infos {
		if ai.virtual != "" {
			out[idx] = ai.virtual
		}
	}
	return out
}

func DiscoverNicsDetailed(include []string, weights map[string]float64) ([]Nic, []Skip, error) {
	return discoverNicsDetailed(include, weights, false)
}

// DiscoverNicsWithFallback also tries software adapters with default routes
// when a VM or container exposes no hardware adapters to the guest.
func DiscoverNicsWithFallback(include []string, weights map[string]float64) ([]Nic, []Skip, error) {
	found, skipped, err := DiscoverNicsDetailed(include, weights)
	if err != nil || len(found) > 0 || len(include) > 0 {
		return found, skipped, err
	}
	return discoverNicsDetailed(nil, weights, true)
}

func discoverNicsDetailed(include []string, weights map[string]float64, allowSoftware bool) ([]Nic, []Skip, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, nil, err
	}
	// Auto mode only takes real hardware adapters that have a default gateway (can reach the
	// internet), per family. An explicit -include list overrides all of these checks.
	var info map[int]adapterInfo
	if len(include) == 0 {
		info, _ = adapterInfos() // nil on error: fall back to name filtering only
	}
	if allowSoftware && info == nil {
		return nil, nil, fmt.Errorf("could not verify default routes for software adapters")
	}
	var out []Nic
	var skipped []Skip
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		skip := func(reason string) { skipped = append(skipped, Skip{ifc.Name, reason}) }
		ai, haveInfo := info[ifc.Index]
		if len(include) > 0 {
			if !containsFold(include, ifc.Name) {
				continue
			}
		} else {
			switch {
			case virtualName.MatchString(ifc.Name):
				skip("looks like a virtual/VPN adapter (name)")
				continue
			case haveInfo && ai.virtual != "" && !allowSoftware:
				skip(ai.virtual)
				continue
			case allowSoftware && ifc.Flags&net.FlagPointToPoint != 0:
				skip("point-to-point interface")
				continue
			case haveInfo && virtualDesc.MatchString(ai.desc):
				skip(fmt.Sprintf("virtual/VPN adapter (%s)", ai.desc))
				continue
			}
		}
		addrs, err := ifc.Addrs()
		if err != nil {
			continue
		}
		var ip4, ip6 net.IP
		var ip4Bits int
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			if v4 := ipn.IP.To4(); v4 != nil {
				if ip4 == nil && !v4.IsLinkLocalUnicast() { // 169.254/16: no DHCP lease, no internet
					ip4 = v4
					ones, bits := ipn.Mask.Size()
					if bits == 128 { // an IPv4 address with a 16-byte mask
						ones -= 96
					}
					ip4Bits = ones
				}
			} else if ip6 == nil && ipn.IP.IsGlobalUnicast() && !ipn.IP.IsPrivate() { // skips fe80:: and ULA
				ip6 = ipn.IP
			}
		}
		phone := isPhone(ip4, ip4Bits, ai.desc)
		if info != nil {
			if !ai.v4 {
				ip4 = nil
			}
			if !ai.v6 {
				ip6 = nil
			}
		}
		if ip4 == nil && ip6 == nil {
			if info != nil && !ai.v4 && !ai.v6 {
				skip("no default gateway (no internet route)")
			} else {
				skip("no usable IP address")
			}
			continue
		}
		w := 1.0
		if v, ok := weights[ifc.Name]; ok {
			w = v
		}
		out = append(out, Nic{Name: ifc.Name, Index: ifc.Index, IP: ip4, IP6: ip6, Weight: w, Phone: phone})
	}
	return out, skipped, nil
}

func containsFold(list []string, s string) bool {
	for _, x := range list {
		if strings.EqualFold(x, s) {
			return true
		}
	}
	return false
}
