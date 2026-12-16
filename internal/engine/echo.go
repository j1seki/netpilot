package engine

import (
	"net/netip"
	"time"
)

// EchoLink selects a source address and interface together. ICMP carries no
// application port. Prefer an active UDP flow to the same host when there is
// no explicit destination rule, so a game's latency follows its data link.
func (b *Balancer) EchoLink(dst netip.Addr) (netip.Addr, int) {
	if !dst.IsGlobalUnicast() || dst.Is4In6() || (dst.Is6() && !b.V6Allowed()) {
		return netip.Addr{}, 0
	}
	policy := b.ResolvePolicy("", "", dst.String())
	if policy.blockError() != nil {
		return netip.Addr{}, 0
	}
	f := Fam4
	if dst.Is6() {
		f = Fam6
	}
	var sl *Slot
	if policy.PreferredNIC == "" {
		if name := b.S.recentPeerLink(f, dst); name != "" {
			sl = b.S.acquireFor(f, map[string]struct{}{name: {}}, nil, true, false, 0)
		}
	}
	if sl == nil {
		sl = b.acquirePolicySlot(f, policy, nil)
	}
	if sl == nil {
		return netip.Addr{}, 0
	}
	a := sl.addr.Load()
	b.S.ReleaseFor(sl, f)
	src, ok := netip.AddrFromSlice(a.ip(f))
	if !ok || a.index <= 0 {
		return netip.Addr{}, 0
	}
	return src.Unmap(), a.index
}

func (s *Scheduler) recentPeerLink(f Family, dst netip.Addr) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	latest := s.now().Add(-3 * time.Second)
	var name string
	for _, sl := range s.slots {
		if !sl.present {
			continue
		}
		for flow := range sl.udpFlows[f] {
			flow.mu.Lock()
			if flow.lastPeer == dst && flow.lastActive.After(latest) {
				latest, name = flow.lastActive, sl.key
			}
			flow.mu.Unlock()
		}
	}
	return name
}
