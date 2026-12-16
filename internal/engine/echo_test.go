package engine

import (
	"net"
	"net/netip"
	"testing"
	"time"

	"netpilot/internal/nics"
)

func TestEchoFollowsActivePeerAndHonorsPolicy(t *testing.T) {
	now := time.Now()
	s := NewScheduler([]nics.Nic{
		{Name: "primary", IP: net.IPv4(192, 0, 2, 1), Index: 11, Weight: 1},
		{Name: "game", IP: net.IPv4(192, 0, 2, 2), Index: 22, Weight: 1},
	})
	s.now = func() time.Time { return now }
	s.SetMode(ModeBackup, "primary", "game")
	for _, sl := range s.slots {
		s.SetState(sl, Fam4, true)
	}
	b := NewBalancer(s)
	host := netip.MustParseAddr("198.51.100.8")
	peer := net.UDPAddrFromAddrPort(netip.AddrPortFrom(host, 7788))
	check := func(ip string, index int) {
		t.Helper()
		got, idx := b.EchoLink(host)
		if idx != index || index == 0 && got.IsValid() || index != 0 && got.String() != ip {
			t.Fatalf("echo link %v/%d, want %s/%d", got, idx, ip, index)
		}
	}
	check("192.0.2.1", 11)
	game := s.slots[1]
	flow := s.trackUDP(game, Fam4, 33333)
	defer s.untrackUDP(game, Fam4, flow)
	flow.record(75, peer, now)
	check("192.0.2.2", 22)
	if _, idx := b.EchoLink(netip.MustParseAddr("198.51.100.9")); idx != 11 {
		t.Fatal("unrelated ping followed the game link")
	}
	r := &fakeResolver{policy: FlowPolicy{PreferredNIC: "primary"}}
	b.SetPolicyResolver(r)
	check("192.0.2.1", 11)
	r.policy = FlowPolicy{PreferredNIC: "missing"}
	check("", 0)
	r.policy.FallbackNIC = "game"
	check("192.0.2.2", 22)
	r.policy.QuotaExceeded = true
	check("", 0)
	r.policy = FlowPolicy{Unavailable: true}
	check("", 0)
	b.SetPolicyResolver(nil)
	s.SetState(game, Fam4, false)
	check("192.0.2.1", 11)
	s.SetState(game, Fam4, true)
	now = now.Add(4 * time.Second)
	check("192.0.2.1", 11)
	for _, slot := range s.Snapshot() {
		if slot.Active != 0 {
			t.Fatalf("ping held a balancing slot on %s", slot.Name)
		}
	}
}

func TestEchoRequiresRealInterfaceAndEnabledFamily(t *testing.T) {
	b := NewBalancer(NewScheduler([]nics.Nic{
		{Name: "v6", IP6: net.ParseIP("2001:db8::1"), Index: 5, Weight: 1},
		{Name: "no-index", IP: net.IPv4(192, 0, 2, 2), Weight: 1},
	}))
	b.SetV6Mode(V6Off)
	for _, dst := range []string{"192.0.2.10", "2001:db8::9", "::ffff:192.0.2.10", "224.0.0.1", "::"} {
		if addr, index := b.EchoLink(netip.MustParseAddr(dst)); addr.IsValid() || index != 0 {
			t.Fatalf("echo unexpectedly allowed for %s", dst)
		}
	}
	b.SetV6Mode(V6On)
	if src, index := b.EchoLink(netip.MustParseAddr("2001:db8::9")); index != 5 || src.String() != "2001:db8::1" {
		t.Fatalf("wrong IPv6 source %v/%d", src, index)
	}
}
