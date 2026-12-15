package main

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"strings"
	"sync"
	"time"

	"netpilot/internal/speedtest"
)

type SpeedtestResult struct {
	Adapter  string  `json:"adapter"`
	DownMbps float64 `json:"downMbps"`
	UpMbps   float64 `json:"upMbps"`
	IdleMs   float64 `json:"idleMs"`
	LoadedMs float64 `json:"loadedMs"`
	BloatMs  float64 `json:"bufferbloatMs"`
	Grade    string  `json:"grade"`
	Error    string  `json:"error,omitempty"`
}

// A desktop client supplies the exact set it previewed. An absent list
// preserves the original headless API's request for all detected uplinks.
type SpeedtestRequest struct {
	ID            string   `json:"id,omitempty"`
	Adapters      []string `json:"adapters"`
	DurationSec   int      `json:"durationSec"`
	Streams       int      `json:"streams"`
	DownURL       string   `json:"downUrl"`
	UpURL         string   `json:"upUrl"`
	PingURL       string   `json:"pingUrl"`
	MaxMB         int      `json:"maxMB"`
	IncludeMerged bool     `json:"includeMerged"`
}

func (r SpeedtestRequest) validate() error {
	if r.DurationSec < 0 || r.DurationSec > 30 || r.Streams < 0 || r.Streams > 16 || r.MaxMB < 0 || int64(r.MaxMB) > (1<<43-1) {
		return fmt.Errorf("invalid data budget, duration or stream count")
	}
	if r.Adapters != nil && len(r.Adapters) == 0 && !r.IncludeMerged {
		return fmt.Errorf("select an adapter to measure")
	}
	names := map[string]bool{}
	for _, name := range r.Adapters {
		if strings.TrimSpace(name) == "" || names[name] {
			return fmt.Errorf("select each adapter only once")
		}
		names[name] = true
	}
	for _, endpoint := range []string{r.DownURL, r.UpURL, r.PingURL} {
		if endpoint == "" {
			continue
		}
		u, err := url.Parse(endpoint)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
			return fmt.Errorf("use an HTTP or HTTPS speed test endpoint without embedded credentials")
		}
	}
	return nil
}

// Some desktop webviews do not propagate fetch cancellation to the request
// context. Allow the initiating client to cancel its own run in that case.
type benchmarkRun struct {
	mu     sync.Mutex
	id     string
	cancel context.CancelFunc
}

func (run *benchmarkRun) start(ctx context.Context, id string) (context.Context, func()) {
	run.mu.Lock()
	defer run.mu.Unlock()
	if run.cancel != nil {
		return nil, nil
	}
	ctx, cancel := context.WithCancel(ctx)
	run.id, run.cancel = id, cancel
	return ctx, func() {
		run.mu.Lock()
		defer run.mu.Unlock()
		cancel()
		run.id, run.cancel = "", nil
	}
}

func (run *benchmarkRun) stop(id string) bool {
	run.mu.Lock()
	defer run.mu.Unlock()
	if id == "" || run.id != id || run.cancel == nil {
		return false
	}
	run.cancel()
	return true
}

func (s *NetPilotService) RunSpeedtest(ctx context.Context, req SpeedtestRequest) []SpeedtestResult {
	if err := req.validate(); err != nil {
		return []SpeedtestResult{{Error: err.Error()}}
	}
	ctx, done := s.benchmark.start(ctx, req.ID)
	if done == nil {
		return []SpeedtestResult{{Error: "Another speed test is running"}}
	}
	defer done()
	opts := speedtest.Options{Duration: time.Duration(req.DurationSec) * time.Second, Streams: req.Streams,
		DownURL: req.DownURL, UpURL: req.UpURL, PingURL: req.PingURL, MaxBytes: int64(req.MaxMB) << 20}

	names := req.Adapters
	if names == nil {
		if s.netmergeCtrl == nil {
			// Direct-mode service without a routing controller.
			names = []string{"System Default"}
		} else {
			for _, n := range s.netmergeCtrl.Uplinks() {
				if n.Present {
					names = append(names, n.Name)
				}
			}
		}
	}
	results := make([]SpeedtestResult, 0, len(names)+1)
	add := func(r speedtest.Result) {
		results = append(results, SpeedtestResult{Adapter: r.Adapter, DownMbps: r.DownMbps, UpMbps: r.UpMbps,
			IdleMs: r.IdleMs, LoadedMs: r.LoadedMs, BloatMs: r.BufferbloatMs, Grade: r.Grade, Error: r.Error})
	}
	for _, name := range names {
		if ctx.Err() != nil {
			return results
		}
		if s.netmergeCtrl == nil && req.Adapters == nil {
			add(speedtest.RunAdapter(ctx, speedtest.Adapter{Name: name}, opts))
			continue
		}
		a, ok := s.benchmarkAdapter(name)
		if !ok {
			results = append(results, SpeedtestResult{Adapter: name, Error: "Adapter is disconnected or unavailable to NetPilot"})
			continue
		}
		add(speedtest.RunAdapter(ctx, a, opts))
	}
	if req.IncludeMerged && ctx.Err() == nil {
		if st, err := s.GetNetMergeStatus(); err == nil && st.SocksRunning && st.SocksAddress != "" {
			add(speedtest.RunProxy(ctx, st.SocksAddress, opts))
		} else {
			results = append(results, SpeedtestResult{Adapter: "net-merge", Error: "Start the SOCKS5 proxy in Net-Merge to measure the pool"})
		}
	}
	if len(results) == 0 && ctx.Err() == nil {
		results = append(results, SpeedtestResult{Error: "No connected adapter available"})
	}
	return results
}

// Recheck each link just before testing. A disconnected phone must never
// turn a metered benchmark into an unbound request on a different network.
func (s *NetPilotService) benchmarkAdapter(name string) (speedtest.Adapter, bool) {
	if s.netmergeCtrl == nil {
		return speedtest.Adapter{}, false
	}
	iface, err := net.InterfaceByName(name)
	if err != nil || iface.Index <= 0 || iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
		return speedtest.Adapter{}, false
	}
	for _, link := range s.netmergeCtrl.Uplinks() {
		if link.Name != name || !link.Present {
			continue
		}
		ip := net.ParseIP(link.IP)
		if ip == nil {
			ip = net.ParseIP(link.IP6)
		}
		if ip != nil {
			return speedtest.Adapter{Name: name, Index: iface.Index, IP: ip}, true
		}
	}
	return speedtest.Adapter{}, false
}
