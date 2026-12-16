package engine

import (
	"crypto/rand"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"time"

	"netpilot/internal/nics"
	"netpilot/internal/stopwatch"
)

// Internet reachability probes: a TCP connect to a well-known anycast IP, bound to the NIC. Some
// networks block these (mainland China, some colleges: #128, #130), so the internet check can use
// other addresses, or ask a DNS server through the adapter instead (see InternetCheck).
var probeTargetsDefault = [2][]string{
	Fam4: {"1.1.1.1:443", "8.8.8.8:443"},
	Fam6: {"[2606:4700:4700::1111]:443", "[2001:4860:4860::8888]:443"},
}

// What the internet check connects to. CheckDefault is probeTargetsDefault.
const (
	CheckDefault        = ""                // Cloudflare and Google
	CheckMicrosoftApple = "microsoft-apple" // for networks that block public DNS resolvers
	CheckAliDNS         = "alidns"          // reachable in mainland China
	CheckNetworkDNS     = "network"         // each adapter's own DNS servers (router, ISP, phone)
	CheckCustomDNS      = "custom"          // DNS servers the user typed
)

// presetTargets are the other address sets. A family a preset has nothing for uses probeTargetsDefault.
// The Microsoft and Apple addresses are the ones the reporter of #128 found open on such a network.
var presetTargets = map[string][2][]string{
	CheckMicrosoftApple: {Fam4: {"13.107.42.14:443", "17.253.144.10:443"}},
	CheckAliDNS:         {Fam4: {"223.5.5.5:443", "223.6.6.6:443"}, Fam6: {"[2400:3200::1]:443", "[2400:3200:baba::1]:443"}},
}

// InternetCheck is the chosen check. DNS is only used by CheckCustomDNS.
type InternetCheck struct {
	Mode string
	DNS  []netip.AddrPort
}

// maxCustomDNS is how many DNS servers a custom check takes.
const maxCustomDNS = 4

// ParseInternetCheck checks a mode and, for CheckCustomDNS, its servers ("223.5.5.5" or
// "[2400:3200::1]:53"; port 53 unless given). "cloudflare-google" is CheckDefault by name.
func ParseInternetCheck(mode string, dns []string) (InternetCheck, error) {
	if mode == "cloudflare-google" {
		mode = CheckDefault
	}
	switch mode {
	case CheckDefault, CheckMicrosoftApple, CheckAliDNS, CheckNetworkDNS:
		return InternetCheck{Mode: mode}, nil
	case CheckCustomDNS:
	default:
		return InternetCheck{}, fmt.Errorf("unknown internet check %q", mode)
	}
	if len(dns) == 0 || len(dns) > maxCustomDNS {
		return InternetCheck{}, fmt.Errorf("give 1 to %d DNS server addresses", maxCustomDNS)
	}
	c := InternetCheck{Mode: mode}
	for _, d := range dns {
		ap, err := netip.ParseAddrPort(d)
		if err != nil {
			a, aerr := netip.ParseAddr(d)
			if aerr != nil {
				return InternetCheck{}, fmt.Errorf("%q is not an IP address", d)
			}
			ap = netip.AddrPortFrom(a, 53)
		}
		a := ap.Addr().Unmap()
		if a.IsUnspecified() || a.IsMulticast() || a.Zone() != "" || ap.Port() == 0 {
			return InternetCheck{}, fmt.Errorf("%q is not a DNS server address", d)
		}
		c.DNS = append(c.DNS, netip.AddrPortFrom(a, ap.Port()))
	}
	return c, nil
}

// SetInternetCheck switches the check and runs it again on every adapter right away.
func (s *Scheduler) SetInternetCheck(c InternetCheck) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c.Mode == s.check.Mode && slices.Equal(c.DNS, s.check.DNS) {
		return
	}
	c.DNS = slices.Clone(c.DNS)
	s.check = c
	for _, f := range []Family{Fam4, Fam6} {
		s.invalidateProbesLocked(f)
	}
}

// InternetCheck is the check in use.
func (s *Scheduler) InternetCheck() InternetCheck {
	s.mu.Lock()
	defer s.mu.Unlock()
	return InternetCheck{Mode: s.check.Mode, DNS: slices.Clone(s.check.DNS)}
}

const (
	probeTimeout   = 2 * time.Second
	probeEveryUp   = 15 * time.Second
	probeEveryDown = 4 * time.Second
)

func probe(addr *slotAddr, f Family, targets []string, c InternetCheck) (bool, time.Duration) {
	ip := addr.ip(f)
	if ip == nil {
		return false, 0
	}
	if len(targets) == 0 {
		targets = probeTargetsDefault[f]
	}
	if t := presetTargets[c.Mode][f]; len(t) > 0 {
		targets = t
	}
	var dns []netip.AddrPort
	switch c.Mode {
	case CheckCustomDNS:
		dns = c.DNS
	case CheckNetworkDNS:
		for _, a := range nics.DNSServers(addr.index) {
			dns = append(dns, netip.AddrPortFrom(a, 53))
		}
	}
	var ours []netip.AddrPort // servers of this family; with none, the check falls back to targets
	for _, d := range dns {
		if d.Addr().Is6() == (f == Fam6) {
			ours = append(ours, d)
		}
	}
	if len(ours) > 0 {
		return probeDNS(addr, f, ip, ours)
	}
	network := "tcp4"
	if f == Fam6 {
		network = "tcp6"
	}
	for _, t := range targets {
		d := net.Dialer{LocalAddr: &net.TCPAddr{IP: ip}, Control: nics.ForceEgress(addr.index, f == Fam6), Timeout: probeTimeout}
		start := stopwatch.Start()
		if c, err := d.Dial(network, t); err == nil {
			rtt := start.Elapsed()
			c.Close()
			return true, rtt
		}
	}
	return false, 0
}

// probeDNS asks each server, through the adapter, for a name nobody has asked before, so no cache can
// answer: a reply means the server reached the internet. Any reply counts, the name existing or not.
// A captive portal that answers every name passes too, which the TCP check would have caught.
func probeDNS(addr *slotAddr, f Family, ip net.IP, servers []netip.AddrPort) (bool, time.Duration) {
	network := "udp4"
	if f == Fam6 {
		network = "udp6"
	}
	for _, srv := range servers {
		d := net.Dialer{LocalAddr: &net.UDPAddr{IP: ip}, Control: nics.ForceEgress(addr.index, f == Fam6)}
		c, err := d.Dial(network, srv.String())
		if err != nil {
			continue
		}
		start := stopwatch.Start()
		ok := askDNS(c)
		c.Close()
		if ok {
			return true, start.Elapsed()
		}
	}
	return false, 0
}

func askDNS(c net.Conn) bool {
	c.SetDeadline(time.Now().Add(probeTimeout))
	var r [10]byte
	rand.Read(r[:])
	id := [2]byte{r[0], r[1]}
	name := fmt.Sprintf("%x.check.net-merge.org", r[2:])
	if _, err := c.Write(dnsQuery(id, name)); err != nil {
		return false
	}
	buf := make([]byte, 512)
	for {
		n, err := c.Read(buf)
		if err != nil {
			return false
		}
		if answered, ours := dnsAnswered(buf[:n], id); ours {
			return answered
		}
	}
}

// dnsQuery is a DNS query for name's A record, recursion desired.
func dnsQuery(id [2]byte, name string) []byte {
	q := []byte{id[0], id[1], 0x01, 0x00, 0, 1, 0, 0, 0, 0, 0, 0}
	for start := 0; start < len(name); {
		end := start
		for end < len(name) && name[end] != '.' {
			end++
		}
		q = append(q, byte(end-start))
		q = append(q, name[start:end]...)
		start = end + 1
	}
	return append(q, 0, 0, 1, 0, 1) // root, type A, class IN
}

// dnsAnswered reads a reply's header: ours is whether it answers query id, answered whether the
// server got an answer (the name exists or does not), not SERVFAIL or REFUSED.
func dnsAnswered(b []byte, id [2]byte) (answered, ours bool) {
	if len(b) < 12 || b[0] != id[0] || b[1] != id[1] || b[2]&0x80 == 0 {
		return false, false
	}
	rcode := b[3] & 0x0f
	return rcode == 0 || rcode == 3, true
}

type probeJob struct {
	sl   *Slot
	f    Family
	addr *slotAddr
}

// RunProbes checks every adapter's internet access per address family: new ones immediately,
// healthy ones occasionally, dead ones more often so they rejoin quickly. A tether with no data
// or a captive-portal Wi-Fi therefore never receives flows, and a recovered link is used again
// within seconds. Runs until stop is closed (nil = forever).
func (s *Scheduler) RunProbes(stop <-chan struct{}) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
		}
		for _, j := range s.probeDue() {
			go func() {
				targets := s.probeTargets(j.f)
				up, rtt := probe(j.addr, j.f, targets, s.InternetCheck())
				s.finishProbe(j, up, rtt)
			}()
		}
	}
}

// probeDue returns the (slot, family) pairs that need a probe now and marks them in flight.
func (s *Scheduler) probeDue() []*probeJob {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	var due []*probeJob
	for _, sl := range s.slots {
		if !sl.present {
			continue
		}
		for _, f := range []Family{Fam4, Fam6} {
			if sl.ip(f) == nil || sl.probing[f] != nil {
				continue
			}
			every := probeEveryUp
			switch sl.state[f] {
			case stateUnknown:
				every = 0
			case stateDown:
				every = probeEveryDown
			case stateUp:
				// A probe wakes a phone's mobile radio, which then stays on for seconds. So a
				// phone that is up is probed rarely, and not at all while traffic arrives over
				// it: that proves as much as a probe does. A timed-out connection brings the
				// probe forward (see Suspect).
				if sl.phone.Load() && !sl.suspect[f] && !sl.recheck[f] {
					every = probeEveryPhone
				}
			}
			if now.Sub(sl.lastProbe[f]) < every {
				continue
			}
			// Data arriving now, not just some time ago, stands in for the probe. The probe stays
			// due, so it runs once the data stops: a phone that lost its signal mid-transfer is
			// found within probeEveryUp, not probeEveryPhone after the last skipped probe. Probes
			// are still at least probeEveryPhone apart.
			if every == probeEveryPhone && now.Sub(sl.heard[f]) < probeEveryUp {
				continue
			}
			sl.probedSuspect[f] = sl.suspect[f] && !sl.recheck[f]
			sl.lastProbe[f], sl.suspect[f], sl.recheck[f] = now, false, false
			job := &probeJob{sl: sl, f: f, addr: sl.addr.Load()}
			sl.probing[f] = job
			due = append(due, job)
		}
	}
	return due
}

func (s *Scheduler) finishProbe(job *probeJob, up bool, rtt time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sl, f := job.sl, job.f
	if sl.probing[f] == job {
		sl.probing[f] = nil
		if sl.present {
			s.recordProbeLocked(sl, f, up, rtt)
		}
	}
}
