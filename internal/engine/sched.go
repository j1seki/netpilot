package engine

import (
	"math"
	"math/rand/v2"
	"net"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"netpilot/internal/nics"
)

// Family selects which address of a NIC a flow is pinned to. Load, speed and health are tracked
// per family because one link can behave very differently over each (e.g. a carrier hotspot that
// is fast over native IPv6 and slow over translated IPv4).
type Family int

const (
	Fam4 Family = iota
	Fam6
)

// linkState is the result of the internet probe: new adapters are "unknown" (still preferred
// over dead ones, so a probe that can't run never causes an outage) until the first probe lands.
type linkState int

const (
	stateUnknown linkState = iota
	stateUp
	stateDown
)

func (l linkState) String() string {
	return [...]string{"checking", "up", "no internet"}[l]
}

type slotAddr struct {
	index    int
	ip4, ip6 net.IP
}

func (a *slotAddr) ip(f Family) net.IP {
	if f == Fam6 {
		return a.ip6
	}
	return a.ip4
}

// Slot is a NIC plus its live counters. Counters are atomic so the data path never takes a lock.
type Slot struct {
	Name string
	key  string
	addr atomic.Pointer[slotAddr]

	active, total, failed atomic.Int64 // active is across families (idle check on removal)
	actF                  [2]atomic.Int64
	bytesIn, bytesOut     [2]atomic.Int64
	limit                 atomic.Pointer[limitPair] // nil = unlimited; see limit.go
	phone                 atomic.Bool               // a phone sharing its mobile data; see phone.go

	// guarded by Scheduler.mu
	weight          [2]float64
	present         bool
	state           [2]linkState
	probing         [2]*probeJob
	lastProbe       [2]time.Time
	heard           [2]time.Time     // the last tick that saw data arrive, see probeDue
	suspect         [2]bool          // a connection timed out: probe now, see Suspect
	timedOut        [2]time.Time     // when a connection in this family last timed out, see SetState
	suspectWait     [2]time.Duration // see Suspect
	probedSuspect   [2]bool          // the probe in flight was brought forward by Suspect
	recheck         [2]bool          // a failed probe was set aside as the link was busy: probe again soon
	heat            time.Duration
	cooling         bool // held at the cool rate, see cool
	downUntil       [2]time.Time
	lastIn, lastOut [2]int64
	rateIn, rateOut [2]float64 // bytes/s over the last tick
	peak            [2]float64 // observed capacity: max recent rateIn+rateOut
	flows           [2]map[*flowActivity]struct{}
	udpFlows        [2]map[*udpFlowActivity]struct{}
	gameActive      bool

	// Internet-probe timing, used by the latency-aware scheduler. rttOK is false until the
	// first successful probe, so a brand-new adapter is not penalised for having no sample.
	rttEWMA    [2]float64
	jitterEWMA [2]float64
	lastRTT    [2]float64
	rttOK      [2]bool

	// The adapter's total traffic from the OS's counters (all apps, not only net-merge's flows).
	linkIn, linkOut         uint64
	linkRateIn, linkRateOut float64
	linkPrimed              bool
}

// flowActivity separates recent data transfer from long-lived idle sockets. Byte
// accounting is lock-free; membership and sampled activity are guarded by mu.
type flowActivity struct {
	bytes atomic.Int64
	last  int64
	idle  time.Duration
}

const flowIdleAfter = 2 * time.Second

func (s *Scheduler) track(sl *Slot, f Family) *flowActivity {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := &flowActivity{}
	if sl.flows[f] == nil {
		sl.flows[f] = make(map[*flowActivity]struct{})
	}
	sl.flows[f][a] = struct{}{}
	return a
}

func (s *Scheduler) untrack(sl *Slot, f Family, a *flowActivity) {
	s.mu.Lock()
	delete(sl.flows[f], a)
	s.mu.Unlock()
}

// trackUDP follows one socket for game detection. appPort is the application's own port: the tunnel
// opens a socket per destination, so who an application talks to is only seen across its sockets.
func (s *Scheduler) trackUDP(sl *Slot, f Family, appPort uint16) *udpFlowActivity {
	s.mu.Lock()
	defer s.mu.Unlock()
	app := s.apps[appPort]
	if app == nil {
		if s.apps == nil {
			s.apps = map[uint16]*appPeers{}
		}
		app = &appPeers{}
		s.apps[appPort] = app
	}
	app.sockets++
	u := &udpFlowActivity{app: app, appPort: appPort}
	if sl.udpFlows[f] == nil {
		sl.udpFlows[f] = make(map[*udpFlowActivity]struct{})
	}
	sl.udpFlows[f][u] = struct{}{}
	return u
}
func (s *Scheduler) untrackUDP(sl *Slot, f Family, u *udpFlowActivity) {
	s.mu.Lock()
	delete(sl.udpFlows[f], u)
	if u.app != nil {
		if u.app.sockets--; u.app.sockets == 0 {
			delete(s.apps, u.appPort)
		}
	}
	s.mu.Unlock()
}

func (sl *Slot) busy(f Family) int64 {
	// Acquired but not yet tracked flows are connecting, and must count too.
	n := max(int64(0), sl.actF[f].Load()-int64(len(sl.flows[f])))
	for a := range sl.flows[f] {
		if a.idle < flowIdleAfter {
			n++
		}
	}
	return n
}

func (sl *Slot) ip(f Family) net.IP {
	return sl.addr.Load().ip(f)
}

// Index returns the current OS interface index. Socket binding uses a single
// slotAddr snapshot so the index and source IP always belong to the same scan.
func (sl *Slot) Index() int { return sl.addr.Load().index }

type SlotStats struct {
	Name              string
	IP                string
	IP6               string
	State             string // IPv4 probe state, "-" if the adapter has no IPv4
	State6            string
	Weight, Weight6   float64
	Present           bool
	Active, Total     int64
	Failed            int64
	BytesIn, BytesOut int64
	RateIn, RateOut   float64 // through net-merge, both families summed (bytes/s)
	LinkIn, LinkOut   float64 // through the adapter by any app, from the OS's counters (bytes/s)
	LinkBytesIn       uint64  // cumulative bytes through the adapter by any app
	LinkBytesOut      uint64
	Peak, Peak6       float64
	LimitMbps         float64 // cap in Mbit/s, 0 = unlimited

	LatencyMs float64 // smoothed internet-probe RTT, 0 until the first successful probe
	JitterMs  float64 // smoothed variation between probe RTTs
	Phone     bool    // a phone sharing its mobile data
	CoolMbps  float64 // Mbit/s the phone saver holds it to right now, 0 = not held
}

// RoutingMode controls how the scheduler selects across healthy adapters:
//   - ModeSpeed ("speed"): default net-merge behavior; distributes flows across all healthy
//     adapters simultaneously according to their weights / busy flow load for maximum combined speed.
//   - ModeBackup ("backup"): active-passive failover; sends all flows through the primary adapter
//     while it is healthy and not cooling down, switching to the secondary (or next available)
//     adapter only when the primary fails.
type RoutingMode string

const (
	ModeSpeed  RoutingMode = "speed"
	ModeBackup RoutingMode = "backup"
)

// Scheduler uses weighted least-busy-flows per address family in Speed mode, or active-passive
// failover in Backup mode. Automatic mode discounts idle TCP sockets; static mode
// retains weighted least-open-flows. Data transfer accounting stays lock-free.
type Scheduler struct {
	mu          sync.Mutex
	slots       []*Slot
	auto        bool
	mode        RoutingMode
	primaryNIC  string
	backupNIC   string
	limits      map[string]float64 // configured caps in Mbit/s
	quotaLimits map[string]float64 // temporary quota caps in Mbit/s
	now         func() time.Time

	latencyAware bool
	probe4       []string
	probe6       []string
	gameMode     bool
	apps         map[uint16]*appPeers
	coolOn       atomic.Bool
	coolMbps     float64
	check        InternetCheck // guarded by mu
}

func NewScheduler(nics []nics.Nic) *Scheduler {
	s := &Scheduler{now: time.Now, mode: ModeSpeed, coolMbps: DefaultCoolMbps}
	s.Update(nics)
	return s
}

// SetMode switches between ModeSpeed (simultaneous multi-link aggregation) and ModeBackup
// (primary adapter with automatic failover to secondary only when primary fails).
func (s *Scheduler) SetMode(mode RoutingMode, primaryNIC, backupNIC string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if mode != ModeBackup {
		mode = ModeSpeed
	}
	s.mode = mode
	s.primaryNIC = primaryNIC
	s.backupNIC = backupNIC
}

// Mode returns the current routing mode and configured primary/backup adapter names.
func (s *Scheduler) Mode() (RoutingMode, string, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.mode == "" {
		return ModeSpeed, s.primaryNIC, s.backupNIC
	}
	return s.mode, s.primaryNIC, s.backupNIC
}

// SetAuto makes Tick derive weights from observed throughput instead of the static ones.
func (s *Scheduler) SetAuto(on bool)     { s.mu.Lock(); s.auto = on; s.mu.Unlock() }
func (s *Scheduler) SetGameMode(on bool) { s.mu.Lock(); s.gameMode = on; s.mu.Unlock() }
func (s *Scheduler) GameMode() bool      { s.mu.Lock(); defer s.mu.Unlock(); return s.gameMode }

// SetLatencyAware makes new flows prefer adapters with lower probe RTT and jitter. It is
// deliberately opt-in: aggressive latency preference can leave a fast but high-latency link
// under-used for bulk transfers, which is the opposite of what Speed mode is for.
func (s *Scheduler) SetLatencyAware(on bool) {
	s.mu.Lock()
	s.latencyAware = on
	s.mu.Unlock()
}

// LatencyAware reports whether new flows prefer low-latency adapters.
func (s *Scheduler) LatencyAware() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.latencyAware
}

// SetProbeTargets replaces the reachability probe endpoints per address family. Empty lists
// keep the defaults. A user behind a captive portal or a firewall that blocks one anycast
// address can point the probe at a host that is reachable on their network.
func (s *Scheduler) SetProbeTargets(v4, v6 []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	// A new target supersedes any in-flight result for the previous target.
	// Keep current health until the replacement probe completes.
	for f, targets := range [2][]string{cleanTargets(v4), cleanTargets(v6)} {
		current := &s.probe4
		if Family(f) == Fam6 {
			current = &s.probe6
		}
		if slices.Equal(*current, targets) {
			continue
		}
		*current = targets
		s.invalidateProbesLocked(Family(f))
	}
}

func (s *Scheduler) invalidateProbesLocked(f Family) {
	for _, slot := range s.slots {
		slot.probing[f] = nil
		slot.lastProbe[f] = time.Time{}
		slot.heard[f] = time.Time{}
		slot.rttOK[f] = false
	}
}

func (s *Scheduler) probeTargets(f Family) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.probe4
	if f == Fam6 {
		list = s.probe6
	}
	if len(list) == 0 {
		return probeTargetsDefault[f]
	}
	return append([]string(nil), list...)
}

// RecordProbe stores a reachability result and its round-trip time. Successful probes feed
// the smoothed RTT and jitter estimates used by latency-aware scheduling.
func (s *Scheduler) RecordProbe(sl *Slot, f Family, up bool, rtt time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.recordProbeLocked(sl, f, up, rtt)
}

func (s *Scheduler) recordProbeLocked(sl *Slot, f Family, up bool, rtt time.Duration) {
	s.setStateLocked(sl, f, up)
	if up {
		ms := float64(rtt) / float64(time.Millisecond)
		if ms < 0 {
			ms = 0
		}
		if sl.rttOK[f] {
			delta := ms - sl.lastRTT[f]
			if delta < 0 {
				delta = -delta
			}
			sl.jitterEWMA[f] = 0.8*sl.jitterEWMA[f] + 0.2*delta
			sl.rttEWMA[f] = 0.7*sl.rttEWMA[f] + 0.3*ms
		} else {
			sl.rttEWMA[f] = ms
			sl.jitterEWMA[f] = 0
			sl.rttOK[f] = true
		}
		sl.lastRTT[f] = ms
	}
}

func cleanTargets(in []string) []string {
	out := make([]string, 0, len(in))
	for _, t := range in {
		if t = strings.TrimSpace(t); t != "" {
			out = append(out, normalizeTarget(t))
		}
	}
	return out
}

// normalizeTarget accepts "host", "host:port", "1.2.3.4" and "[2001:db8::1]" and returns a
// dialable address, defaulting the port to 443. A user typing a bare address in the UI should
// not silently produce a probe that always fails.
func normalizeTarget(t string) string {
	if _, _, err := net.SplitHostPort(t); err == nil {
		return t
	}
	host := t
	if strings.HasPrefix(t, "[") && strings.HasSuffix(t, "]") {
		host = t[1 : len(t)-1]
	}
	if ip := net.ParseIP(host); ip != nil {
		return net.JoinHostPort(host, "443")
	}
	return net.JoinHostPort(t, "443")
}

// SetLimit caps an adapter at mbitPerSec Mbit/s across all of its flows and both address families;
// 0 removes the cap. Saved in the scheduler, so an adapter that is unplugged and comes back keeps it.
func (s *Scheduler) SetLimit(name string, mbitPerSec float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.limits == nil {
		s.limits = map[string]float64{}
	}
	if mbitPerSec <= 0 {
		delete(s.limits, name)
	} else {
		s.limits[name] = mbitPerSec
	}
	for _, sl := range s.slots {
		if sl.key == name {
			s.applyLimit(sl)
		}
	}
}

// SetLimits replaces every cap, e.g. with what was saved on disk at startup.
func (s *Scheduler) SetLimits(limits map[string]float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.limits = make(map[string]float64, len(limits))
	for name, mbitPerSec := range limits {
		if name != "" && mbitPerSec > 0 {
			s.limits[name] = mbitPerSec
		}
	}
	for _, sl := range s.slots {
		s.applyLimit(sl)
	}
}

// SetQuotaLimits overlays the lower of each manual cap and its quota throttle.
func (s *Scheduler) SetQuotaLimits(limits map[string]float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.quotaLimits = make(map[string]float64, len(limits))
	for name, rate := range limits {
		if name != "" && rate > 0 {
			s.quotaLimits[name] = rate
		}
	}
	for _, sl := range s.slots {
		s.applyLimit(sl)
	}
}

func (s *Scheduler) effectiveLimit(name string) float64 {
	configured, quota := s.limits[name], s.quotaLimits[name]
	if quota > 0 && (configured == 0 || quota < configured) {
		return quota
	}
	return configured
}

// Limits returns the caps by adapter name in Mbit/s, for saving and for `net-merge status`.
func (s *Scheduler) Limits() map[string]float64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]float64, len(s.limits))
	for name, mbitPerSec := range s.limits {
		out[name] = mbitPerSec
	}
	return out
}

func normAddr(n nics.Nic) *slotAddr {
	a := &slotAddr{index: n.Index}
	if n.IP != nil {
		a.ip4 = n.IP.To4()
	}
	if n.IP6 != nil && n.IP6.To4() == nil {
		a.ip6 = n.IP6
	}
	return a
}

// Update applies a re-scan: keeps counters of known NICs, picks up changed addresses (DHCP
// renewal, a new IPv6 prefix) and a changed interface index (an adapter plugged back in), adds new
// ones (a tether plugged in later), and drops vanished ones once their last flow ends. Adapters are
// keyed by name.
func (s *Scheduler) Update(nics []nics.Nic) {
	s.mu.Lock()
	defer s.mu.Unlock()
	seen := make(map[string]bool, len(nics))
	for _, n := range nics {
		seen[n.Name] = true
		if n.Weight <= 0 || math.IsNaN(n.Weight) || math.IsInf(n.Weight, 0) {
			n.Weight = 1
		}
		na := normAddr(n)
		var found *Slot
		for _, sl := range s.slots {
			if sl.key == n.Name {
				found = sl
				break
			}
		}
		if found == nil {
			sl := &Slot{Name: n.Name, key: n.Name, weight: [2]float64{n.Weight, n.Weight}, present: true}
			sl.addr.Store(na)
			sl.phone.Store(n.Phone)
			s.applyLimit(sl)
			s.slots = append(s.slots, sl)
			continue
		}
		old := found.addr.Load()
		reconnected := !found.present || old.index != na.index
		found.present = true
		if reconnected {
			found.linkPrimed = false
			found.linkRateIn, found.linkRateOut = 0, 0
		}
		found.phone.Store(n.Phone)
		if !s.auto {
			found.weight = [2]float64{n.Weight, n.Weight}
		}
		for _, f := range []Family{Fam4, Fam6} {
			if reconnected || !old.ip(f).Equal(na.ip(f)) {
				found.state[f] = stateUnknown
				found.probing[f] = nil
				found.lastProbe[f], found.downUntil[f] = time.Time{}, time.Time{}
				found.heard[f], found.timedOut[f] = time.Time{}, time.Time{}
				found.suspect[f], found.probedSuspect[f], found.recheck[f] = false, false, false
				found.suspectWait[f] = 0
				found.rateIn[f], found.rateOut[f] = 0, 0
				found.lastIn[f], found.lastOut[f] = found.bytesIn[f].Load(), found.bytesOut[f].Load()
				found.peak[f] = 0
				found.rttOK[f] = false
				found.rttEWMA[f], found.jitterEWMA[f], found.lastRTT[f] = 0, 0, 0
				if s.auto {
					found.weight[f] = 1
				}
			}
		}
		if reconnected || !old.ip4.Equal(na.ip4) || !old.ip6.Equal(na.ip6) {
			found.addr.Store(na)
		}
	}
	kept := s.slots[:0]
	for _, sl := range s.slots {
		sl.present = seen[sl.key]
		if sl.present || sl.active.Load() > 0 {
			kept = append(kept, sl)
		}
	}
	s.slots = kept
}

// A NIC counts as measured once it has carried this much (bytes/s, about 0.4 Mbit/s).
const minMeasuredPeak = 50_000

// The lowest automatic weight. Throughput only shows what a link was asked for: a link that carried
// web pages while another carried a download looks 100x slower without being so. At 0.5 the
// "slower" link still gets every third new flow, so a wrong estimate is corrected by real traffic
// within seconds. (At 0.05 it needed twenty busy flows on the other link, which in practice meant
// never: one unlucky early sample switched a link off for good, until merging was paused.)
const minWeight = 0.5

// Tick samples flow activity and throughput per family. Automatic weights follow
// smoothed capacity estimates (floored at minWeight). Until all links are measured,
// weights stay equal. Quiet links retain capacity, while stale low estimates
// recover up to half the best link's capacity so they can be measured again.
func (s *Scheduler) Tick(dt time.Duration) {
	if dt <= 0 {
		return
	}
	// nics.Octets calls into the OS, so read the counters on a snapshot of the slots without s.mu
	// (it would stall AcquireFor and Update) and take the lock only to store the results.
	s.mu.Lock()
	slots := append([]*Slot(nil), s.slots...)
	s.mu.Unlock()

	type sample struct {
		in, out uint64
		ok      bool
		addr    *slotAddr
	}

	samples := make([]sample, len(slots))
	for i, sl := range slots {
		addr := sl.addr.Load()
		in, out, ok := nics.Octets(addr.index)
		samples[i] = sample{in, out, ok, addr}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	for _, app := range s.apps {
		app.playing = nil
	}
	for _, sl := range s.slots {
		sl.gameActive = false
		for _, f := range []Family{Fam4, Fam6} {
			for u := range sl.udpFlows[f] {
				if u.isGameLike(now) {
					sl.gameActive = true
					if app := s.apps[u.appPort]; app != nil {
						app.playing = sl
					}
				}
			}
		}
	}
	sec := dt.Seconds()
	for i, sl := range slots {
		if sl.addr.Load() != samples[i].addr {
			continue
		}
		in, out, ok := samples[i].in, samples[i].out, samples[i].ok
		if !sl.present || !ok {
			sl.linkRateIn, sl.linkRateOut, sl.linkPrimed = 0, 0, false
			continue
		}
		if sl.linkPrimed && in >= sl.linkIn && out >= sl.linkOut { // counters can reset when an adapter reconnects
			sl.linkRateIn = float64(in-sl.linkIn) / sec
			sl.linkRateOut = float64(out-sl.linkOut) / sec
		}
		sl.linkIn, sl.linkOut, sl.linkPrimed = in, out, true
	}
	for _, f := range []Family{Fam4, Fam6} {
		var maxPeak float64
		live, measured := 0, true
		idle := map[*Slot]bool{}
		// How many flows each link is moving data on, and the average over the live links.
		var busySum, busyN int64
		for _, sl := range s.slots {
			for a := range sl.flows[f] {
				n := a.bytes.Load()
				if n != a.last {
					a.idle = 0
				} else {
					a.idle += dt
				}
				a.last = n
			}
			if sl.present && sl.ip(f) != nil {
				busySum += sl.busy(f)
				busyN++
			}
		}
		for _, sl := range s.slots {
			in, out := sl.bytesIn[f].Load(), sl.bytesOut[f].Load()
			sl.rateIn[f] = float64(in-sl.lastIn[f]) / sec
			sl.rateOut[f] = float64(out-sl.lastOut[f]) / sec
			if in != sl.lastIn[f] {
				sl.heard[f] = now
			}
			sl.lastIn[f], sl.lastOut[f] = in, out
			r := sl.rateIn[f] + sl.rateOut[f]
			// A link that was given fewer busy flows than the others only shows what those flows
			// asked for, not what the link can do. Letting that lower its estimate starves it: a lower
			// weight brings fewer flows, which keep the estimate low, for good. So a falling sample only
			// counts on a link carrying at least its share; a rising one always does (a link can't move
			// more than it can carry).
			fairShare := busyN == 0 || sl.busy(f)*busyN >= busySum
			if r >= minMeasuredPeak && r >= 0.05*sl.peak[f] && (r >= sl.peak[f] || fairShare) {
				if sl.peak[f] == 0 {
					sl.peak[f] = r
				} else {
					// Fast but smoothed growth, slower decay. Neither a single burst
					// nor a quiet tick should abruptly invert link preference.
					tau := 2.0
					if r < sl.peak[f] {
						tau = 30
					}
					sl.peak[f] += (r - sl.peak[f]) * (1 - math.Exp(-sec/tau))
				}
			} else {
				idle[sl] = true
			}
			sl.capPeak(f)
			if !sl.present || sl.ip(f) == nil {
				continue
			}
			live++
			maxPeak = math.Max(maxPeak, sl.peak[f])
		}
		// An idle link may have a pessimistic estimate. Let it recover, but never
		// raise it above half the best link just because no traffic is flowing.
		for sl := range idle {
			if sl.present && sl.ip(f) != nil && sl.peak[f] > 0 {
				sl.peak[f] = math.Min(sl.peak[f]*1.03, math.Max(sl.peak[f], 0.5*maxPeak))
				sl.capPeak(f)
			}
		}
		for _, sl := range s.slots {
			if sl.present && sl.ip(f) != nil && sl.peak[f] < minMeasuredPeak {
				measured = false
			}
		}
		if !s.auto {
			continue
		}
		for _, sl := range s.slots {
			if !sl.present || sl.ip(f) == nil {
				continue
			}
			if live < 2 || !measured {
				sl.weight[f] = 1
			} else {
				floor := minWeight
				if lim := sl.limitMbps(); lim > 0 { // slow because capped: the floor must not lift it
					floor = math.Max(0.05, math.Min(minWeight, lim*bytesPerMbit/maxPeak))
				}
				sl.weight[f] = math.Max(floor, sl.peak[f]/maxPeak)
			}
		}
	}
	for _, sl := range s.slots {
		s.cool(sl, dt)
	}
}

// capPeak keeps a capped link's estimate at its cap, and a cooling phone's at the cool rate (cool
// installs it as the cap). The link can't carry more, yet its estimate would creep up: its low
// weight gives it fewer busy flows than the others, so its falling samples are set aside (see
// fairShare), and each one set aside lets the idle recovery raise the estimate by 3%, until the
// capped link got a third of the new flows and each of them crawled. The caller holds s.mu.
func (sl *Slot) capPeak(f Family) {
	if lim := sl.limitMbps(); lim > 0 {
		sl.peak[f] = math.Min(sl.peak[f], lim*bytesPerMbit)
	}
}

// Acquire picks an IPv4 NIC for a new flow, skipping the ones in skip. The caller must Release it.
func (s *Scheduler) Acquire(skip map[string]struct{}) *Slot { return s.AcquireFor(Fam4, skip) }
func (s *Scheduler) Release(sl *Slot)                       { s.ReleaseFor(sl, Fam4) }

// AcquireFor picks a NIC that has an address of the given family.
func (s *Scheduler) AcquireFor(f Family, skip map[string]struct{}) *Slot {
	return s.AcquireForAllowed(f, nil, skip)
}

// AcquireForAllowed is AcquireFor restricted to adapter names in allowed. A nil or empty
// allowed set means every adapter. It backs per-application adapter pinning: the caller
// offers the preferred adapter first, then any configured fallback.
func (s *Scheduler) AcquireForAllowed(f Family, allowed, skip map[string]struct{}) *Slot {
	return s.acquireFor(f, allowed, skip, false, false, 0)
}

// AcquireUDP is AcquireFor for a new UDP socket of the application whose own port is appPort.
// In Game Mode, while that application plays a game or call on one link, its new sockets stay on
// that link: they are the same game reaching a new peer, relay or voice server, which would
// otherwise go out through another link with another public address and latency.
func (s *Scheduler) AcquireUDP(f Family, skip map[string]struct{}, appPort uint16) *Slot {
	return s.acquireFor(f, nil, skip, false, false, appPort)
}

func (s *Scheduler) acquireFor(f Family, allowed, skip map[string]struct{}, requireUsable, fastest bool, appPort uint16) *Slot {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	// Tiers: 0 = probed up, 1 = not probed yet, 2 = probe failed or link error cooldown.
	// Only the best non-empty tier is used, so a dead tether gets no flows but, if every NIC
	// looks dead, flows still go somewhere rather than nowhere.
	var tiers [3][]*Slot
	for _, sl := range s.slots {
		if !sl.present || sl.ip(f) == nil {
			continue
		}
		if len(allowed) > 0 {
			if _, ok := allowed[sl.key]; !ok {
				continue
			}
		}
		if _, no := skip[sl.key]; no {
			continue
		}
		t := 1
		switch {
		case now.Before(sl.downUntil[f]) || sl.state[f] == stateDown:
			t = 2
		case sl.state[f] == stateUp:
			t = 0
		}
		if requireUsable && (t == 2 || fastest && !sl.rttOK[f]) {
			continue
		}
		tiers[t] = append(tiers[t], sl)
	}
	var pool []*Slot
	for _, tier := range tiers {
		if len(tier) > 0 {
			pool = tier
			break
		}
	}
	if len(pool) == 0 {
		return nil
	}
	// In Backup (active-passive failover) mode, always pick the primary adapter if it is in the
	// best healthy tier; only when the primary fails or cools down does traffic switch to the
	// secondary (or first healthy fallback) adapter.
	if s.mode == ModeBackup && !fastest {
		var best *Slot
		for _, sl := range pool {
			if sl.Name == s.primaryNIC || s.primaryNIC == "" && sl.Name != s.backupNIC {
				best = sl
				break
			}
		}
		if best == nil && s.backupNIC != "" {
			for _, sl := range pool {
				if sl.Name == s.backupNIC {
					best = sl
					break
				}
			}
		}
		if best == nil {
			best = pool[0]
		}
		best.active.Add(1)
		best.actF[f].Add(1)
		best.total.Add(1)
		return best
	}
	var best *Slot
	if s.gameMode && !fastest && appPort != 0 {
		if app := s.apps[appPort]; app != nil && slices.Contains(pool, app.playing) {
			best = app.playing // the game's own new socket: stay with the game
		}
	}
	if best == nil {
		if s.gameMode && !fastest { // keep new flows off a link with a game or call, if another can take them
			if free := slices.DeleteFunc(slices.Clone(pool), func(sl *Slot) bool { return sl.gameActive }); len(free) > 0 {
				pool = free
			}
		}
		if !fastest {
			pool = s.standby(pool, f)
		}
		// Random start so ties don't resonate with the arrival pattern (a rotating counter can
		// lock onto e.g. "every third flow is a short DNS-like one" and starve an adapter).
		start := rand.IntN(len(pool))
		bestScore := math.Inf(1)
		for i := range pool {
			sl := pool[(start+i)%len(pool)]
			load := sl.actF[f].Load()
			if s.auto {
				load = sl.busy(f)
			}
			score := float64(load+1) / sl.weight[f]
			if s.latencyAware && sl.rttOK[f] {
				// One flow-equivalent per 20 ms of smoothed RTT, plus half weight for jitter:
				// latency-sensitive flows avoid a congested cellular link without starving it
				// when it is genuinely the only low-load option.
				score += (sl.rttEWMA[f] + 0.5*sl.jitterEWMA[f]) / 20
			}
			if fastest {
				score = sl.rttEWMA[f]
			}
			if best == nil || score < bestScore {
				best, bestScore = sl, score
			}
		}
	}
	best.active.Add(1)
	best.actF[f].Add(1)
	best.total.Add(1)
	return best
}

// V6Usable reports whether any adapter can currently carry IPv6.
func (s *Scheduler) V6Usable() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, sl := range s.slots {
		if sl.present && sl.ip(Fam6) != nil && sl.state[Fam6] != stateDown {
			return true
		}
	}
	return false
}

// V6CoversAll reports whether every adapter that can carry IPv4 can also carry IPv6, i.e. whether
// balancing IPv6 flows would use the same set of adapters as IPv4 does. If not, IPv6 would funnel
// everything onto the adapters that have it.
func (s *Scheduler) V6CoversAll() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	any6 := false
	for _, sl := range s.slots {
		if !sl.present {
			continue
		}
		has6 := sl.ip(Fam6) != nil && sl.state[Fam6] != stateDown
		if has6 {
			any6 = true
		}
		if sl.ip(Fam4) != nil && sl.state[Fam4] != stateDown && !has6 {
			return false
		}
	}
	return any6
}

func (s *Scheduler) ReleaseFor(sl *Slot, f Family) {
	sl.active.Add(-1)
	sl.actF[f].Add(-1)
}

// SetState records a probe result. A passing probe also clears any link-error cooldown. A failed
// one is set aside while the link is busy, as a full link answers too late to pass the probe, and
// the link is probed again soon (a phone's next probe would otherwise be minutes away).
//
// Data in the probed family proves that family works. Data in the other family only shows that
// the link is full, so it vouches for this family only until a real connection in it times out
// as well: IPv6 can stop routing while IPv4 is busy, and every new IPv6 flow sent there would
// wait for the connect timeout.
func (s *Scheduler) SetState(sl *Slot, f Family, up bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.setStateLocked(sl, f, up)
}

func (s *Scheduler) setStateLocked(sl *Slot, f Family, up bool) {
	switch {
	case up:
		sl.state[f] = stateUp
		sl.downUntil[f] = time.Time{}
		sl.suspectResult(f, true)
	case sl.busyCarrying() && (sl.carrying(f) || s.now().Sub(sl.timedOut[f]) >= timedOutMemory):
		sl.recheck[f] = true
		sl.probedSuspect[f] = false // says nothing either way
	default:
		sl.state[f] = stateDown
		sl.suspectResult(f, false)
	}
}

// timedOutMemory is how long a timed-out connection counts against its family's next probe: long
// enough to reach it, as Suspect brings that probe within probeEveryUp.
const timedOutMemory = 2 * probeEveryUp

// busyCarrying reports whether net-merge is moving real data over the link: receiving it, or
// sending it while the acknowledgements come back (about 1% or more, from the OS's counters).
// Apps that bypass net-merge are not counted, as the OS's counters alone also include LAN traffic.
// The caller holds Scheduler.mu.
func (sl *Slot) busyCarrying() bool {
	in := sl.rateIn[Fam4] + sl.rateIn[Fam6]
	out := sl.rateOut[Fam4] + sl.rateOut[Fam6]
	return in >= minMeasuredPeak || out >= minMeasuredPeak && sl.linkRateIn >= out/100
}

// carrying is busyCarrying for one address family. The OS's counters behind the acknowledgement
// check don't tell the families apart. The caller holds Scheduler.mu.
func (sl *Slot) carrying(f Family) bool {
	return sl.rateIn[f] >= minMeasuredPeak || sl.rateOut[f] >= minMeasuredPeak && sl.linkRateIn >= sl.rateOut[f]/100
}

// Fail sidelines a NIC whose link itself is broken (for one address family).
func (s *Scheduler) Fail(sl *Slot, f Family, cooldown time.Duration) {
	s.mu.Lock()
	sl.downUntil[f] = s.now().Add(cooldown)
	s.mu.Unlock()
	sl.failed.Add(1)
}

func (s *Scheduler) Snapshot() []SlotStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	out := make([]SlotStats, 0, len(s.slots))
	for _, sl := range s.slots {
		a := sl.addr.Load()
		st := SlotStats{
			Name: sl.Name, State: "-", State6: "-", Present: sl.present,
			Weight: sl.weight[Fam4], Weight6: sl.weight[Fam6],
			Active: sl.active.Load(), Total: sl.total.Load(), Failed: sl.failed.Load(),
			BytesIn:  sl.bytesIn[Fam4].Load() + sl.bytesIn[Fam6].Load(),
			BytesOut: sl.bytesOut[Fam4].Load() + sl.bytesOut[Fam6].Load(),
			RateIn:   sl.rateIn[Fam4] + sl.rateIn[Fam6], RateOut: sl.rateOut[Fam4] + sl.rateOut[Fam6],
			LinkIn: sl.linkRateIn, LinkOut: sl.linkRateOut,
			LinkBytesIn: sl.linkIn, LinkBytesOut: sl.linkOut,
			Peak: sl.peak[Fam4], Peak6: sl.peak[Fam6],
			LimitMbps: s.effectiveLimit(sl.key), Phone: sl.phone.Load(),
		}
		if sl.cooling && (st.LimitMbps <= 0 || s.coolMbps < st.LimitMbps) {
			st.CoolMbps = s.coolMbps
		}
		if sl.rttOK[Fam4] {
			st.LatencyMs = sl.rttEWMA[Fam4]
			st.JitterMs = sl.jitterEWMA[Fam4]
		}
		if a.ip4 != nil {
			st.IP, st.State = a.ip4.String(), sl.state[Fam4].String()
			if now.Before(sl.downUntil[Fam4]) {
				st.State = stateDown.String()
			}
		}
		if a.ip6 != nil {
			st.IP6, st.State6 = a.ip6.String(), sl.state[Fam6].String()
			if now.Before(sl.downUntil[Fam6]) {
				st.State6 = stateDown.String()
			}
		}
		out = append(out, st)
	}
	return out
}
