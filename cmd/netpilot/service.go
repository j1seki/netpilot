package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"netpilot/internal/analytics"
	"netpilot/internal/apps"
	"netpilot/internal/branding"
	"netpilot/internal/capability"
	"netpilot/internal/db"
	"netpilot/internal/diagnostics"
	"netpilot/internal/engine"
	"netpilot/internal/execx"
	"netpilot/internal/failover"
	"netpilot/internal/hotspot"
	"netpilot/internal/logger"
	"netpilot/internal/mode"
	"netpilot/internal/netmerge"
	"netpilot/internal/netmerge/releases"
	"netpilot/internal/nettools"
	"netpilot/internal/nics"
	"netpilot/internal/notify"
	"netpilot/internal/procnet"
	"netpilot/internal/profiles"
	"netpilot/internal/rules"
	"netpilot/internal/scenarios"
	"netpilot/internal/speedtest"
	"netpilot/internal/state"
	"netpilot/internal/testrunner"
	"netpilot/internal/ttlmgr"
	"netpilot/internal/tun"
	"netpilot/internal/update"
)

type cachedWAN struct {
	pending bool
	source  string
	ip      string
	isp     string
	loc     string
	at      time.Time
}

var errDryRunNetworkChange = errors.New("switch to Live Mode in Settings to make this network change")

type cachedLatency struct {
	routerMs float64
	webMs    float64
	at       time.Time
}

// NetPilotService is the backend RPC service exposed to the Wails 3 React frontend.
type NetPilotService struct {
	hostTraffic      procnet.TrafficMonitor
	mcp              diagnosticMCP
	networkMu        sync.RWMutex
	shuttingDown     bool
	database         *db.Database
	ringLog          *logger.RingLogger
	capDetector      *capability.Detector
	modeCtrl         *mode.Controller
	ruleEngine       *rules.Engine
	failoverSM       *failover.StateMachine
	appManager       *apps.Manager
	analytics        *analytics.Collector
	scenarios        *scenarios.Engine
	diagnostics      *diagnostics.Generator
	testRunner       *testrunner.Runner
	testRunMu        sync.Mutex
	desktopTests     desktopTestBridge
	copyText         func(string) bool
	promptReportPath func(string) (string, error)
	netmergeCtrl     *netmerge.Controller
	ttlManager       *ttlmgr.Manager
	wanMu            sync.RWMutex
	wanCache         map[string]cachedWAN
	latencyMu        sync.RWMutex
	latencyCache     map[string]cachedLatency

	profileStore *profiles.Store
	hotspotFile  string
	hotspotMu    sync.Mutex
	hotspot      hotspotStatus

	updateMu        sync.Mutex
	updateCheckMu   sync.Mutex
	updateInstallMu sync.Mutex
	updateDir       string
	updateSettings  update.Settings
	updateStatus    UpdateStatus
	updateRelease   *update.Release
	updateWake      chan struct{}
	updateQuit      func()

	notificationMu     sync.Mutex
	notificationFile   string
	notificationPrefs  notificationPreferences
	latestNotification *notificationEvent

	monitorOnce sync.Once
	quotaMu     sync.Mutex
	quotaSeen   map[string]uint64
	quotaLimit  map[string]float64
	linkMu      sync.Mutex
	lastActive  string
	lastRunning bool
	flaps       int
	lastFlapAt  time.Time
}

// hotspotStatus is the persisted state of the one-click hotspot mode.
type hotspotStatus struct {
	Enabled    bool                     `json:"enabled"`
	AutoApply  bool                     `json:"autoApply"`
	Profile    string                   `json:"profile"`
	Adapters   []string                 `json:"adapters"`
	MTU        int                      `json:"mtu"`
	AppliedAt  time.Time                `json:"appliedAt,omitempty"`
	Note       string                   `json:"note,omitempty"`
	PrevMTU    int                      `json:"prevMtu,omitempty"`
	PrevIPv6   string                   `json:"prevIpv6,omitempty"`
	PrevMobile *netmerge.MobileSettings `json:"prevMobile,omitempty"`
}

// SpeedtestResult is one link's benchmark result.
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

// NewNetPilotService constructs the centralized backend service.
func NewNetPilotService(
	database *db.Database,
	ringLog *logger.RingLogger,
	capDetector *capability.Detector,
	modeCtrl *mode.Controller,
	ruleEngine *rules.Engine,
	failoverSM *failover.StateMachine,
	appManager *apps.Manager,
	analytics *analytics.Collector,
	scenarios *scenarios.Engine,
	diagnostics *diagnostics.Generator,
	testRunner *testrunner.Runner,
	netmergeCtrl *netmerge.Controller,
	ttlManager *ttlmgr.Manager,
) *NetPilotService {
	s := &NetPilotService{
		database:     database,
		ringLog:      ringLog,
		capDetector:  capDetector,
		modeCtrl:     modeCtrl,
		ruleEngine:   ruleEngine,
		failoverSM:   failoverSM,
		appManager:   appManager,
		analytics:    analytics,
		scenarios:    scenarios,
		diagnostics:  diagnostics,
		testRunner:   testRunner,
		netmergeCtrl: netmergeCtrl,
		ttlManager:   ttlManager,
		wanCache:     make(map[string]cachedWAN),
		latencyCache: make(map[string]cachedLatency),
		quotaSeen:    make(map[string]uint64),
		quotaLimit:   make(map[string]float64),
		updateWake:   make(chan struct{}, 1),
	}
	s.initUpdates()
	s.initNotifications(filepath.Join(s.updateDir, "notifications.json"))
	dir := state.DefaultDir()
	_ = os.MkdirAll(dir, 0o755)
	if store, err := profiles.Open(dir); err == nil {
		s.profileStore = store
	}
	s.hotspotFile = filepath.Join(s.updateDir, "netpilot-hotspot.json")
	s.hotspot.Profile = "hotspot-bypass"
	data, err := os.ReadFile(s.hotspotFile)
	if os.IsNotExist(err) {
		data, err = os.ReadFile(filepath.Join(dir, "netpilot-hotspot.json"))
	}
	if err == nil {
		_ = json.Unmarshal(data, &s.hotspot)
	}
	if netmergeCtrl != nil && ruleEngine != nil {
		netmergeCtrl.SetPolicyResolver(s)
	}
	return s
}

// Resolve implements engine.PolicyResolver: it evaluates the per-application rule set for a
// flow that is about to be dialed through the merged connection.
func (s *NetPilotService) Resolve(appName, appPath, destination string) engine.FlowPolicy {
	policy := engine.FlowPolicy{AppName: appName, AppPath: appPath}
	if s.ruleEngine == nil {
		return policy
	}
	d := s.ruleEngine.Evaluate(appName, appPath, destination, "")
	policy.PreferredNIC = d.PreferredInterface
	policy.FallbackNIC = d.FallbackInterface
	policy.CustomDNS = d.CustomDNS
	policy.BandwidthLimitMbps = d.BandwidthLimitMbps
	policy.QuotaExceeded = d.QuotaExceeded
	policy.RuleID = d.MatchedRuleID
	if policy.FallbackNIC == policy.PreferredNIC {
		policy.FallbackNIC = ""
	}
	return policy
}

// ReportUsage implements engine.PolicyResolver, feeding per-application quota counters.
func (s *NetPilotService) ReportUsage(policy engine.FlowPolicy, bytesIn, bytesOut int64) {
	if s.ruleEngine != nil {
		s.ruleEngine.RecordRuleUsage(policy.RuleID, bytesIn, bytesOut)
	}
}

// GetBrandingInfo returns application branding metadata.
func (s *NetPilotService) GetBrandingInfo() map[string]string {
	return branding.Info()
}

// GetCapabilities returns the full capability detection matrix.
func (s *NetPilotService) GetCapabilities() capability.Report {
	return s.capDetector.Detect()
}

// GetExecutionMode returns the current active execution mode and safety details.
func (s *NetPilotService) GetExecutionMode() mode.State {
	return s.modeCtrl.GetState()
}

// SetExecutionMode switches between Dry-Run and Live modes.
func (s *NetPilotService) SetExecutionMode(targetMode string, forceLive bool) (mode.State, error) {
	s.networkMu.Lock()
	defer s.networkMu.Unlock()

	current := s.modeCtrl.GetState()
	if targetMode == string(mode.ModeDryRun) && current.CurrentMode != mode.ModeDryRun &&
		s.netmergeCtrl != nil && s.netmergeCtrl.IsForwarding() {
		return current, fmt.Errorf("stop Net-Merge and the SOCKS5 proxy before switching to Dry-Run")
	}

	op := s.ringLog.StartOperation("SetExecutionMode", "ModeController", string(s.modeCtrl.Current()), "common", "")
	op.Step(logger.PhaseValidationStarted, "Validating mode transition request to "+targetMode, nil)

	st, err := s.modeCtrl.SetMode(mode.ExecutionMode(targetMode), forceLive)
	if err != nil {
		op.Fail(logger.PhasePolicyCompleted, "SafetyGating", err, "Remain in current safe mode", "NONE", nil)
		return st, err
	}

	op.Complete("SUCCESS", map[string]interface{}{"newMode": targetMode})
	return st, nil
}

// beginLiveNetworkChange keeps a mode transition from overlapping a host network
// change. Configuration edits and explicit previews can run in either mode.
func (s *NetPilotService) beginLiveNetworkChange() (func(), error) {
	s.networkMu.RLock()
	if s.shuttingDown {
		s.networkMu.RUnlock()
		return nil, fmt.Errorf("NetPilot is shutting down")
	}
	if s.modeCtrl != nil && s.modeCtrl.Current() == mode.ModeDryRun {
		s.networkMu.RUnlock()
		return nil, errDryRunNetworkChange
	}
	return s.networkMu.RUnlock, nil
}

func (s *NetPilotService) stopForwarding() error {
	s.networkMu.Lock()
	defer s.networkMu.Unlock()
	s.shuttingDown = true
	return s.netmergeCtrl.Close()
}

// ListRules returns all configured routing rules.
func (s *NetPilotService) ListRules() ([]db.RuleRecord, error) {
	rules, err := s.database.ListRules()
	if rules == nil {
		// An empty table must serialize as [] rather than null: the frontend treats null
		// as "no backend data" and refuses to render the whole dashboard batch.
		rules = []db.RuleRecord{}
	}
	return rules, err
}

// SaveRule inserts or updates a routing rule.
func (s *NetPilotService) SaveRule(r db.RuleRecord) error {
	op := s.ringLog.StartOperation("SaveRule", "RulesEngine", string(s.modeCtrl.Current()), "common", "")
	op.Step(logger.PhaseValidationStarted, "Validating rule semantics for "+r.AppName, nil)

	if err := s.ruleEngine.ValidateRule(r); err != nil {
		op.Fail(logger.PhaseValidationCompleted, "ValidationError", err, "Reject rule modification", "NONE", nil)
		return err
	}

	if err := s.database.EditRule(r); err != nil {
		op.Fail(logger.PhaseBackendStarted, "DatabaseError", err, "Rollback", "NONE", nil)
		return err
	}

	if err := s.ruleEngine.Reload(); err != nil {
		return fmt.Errorf("policy saved but could not be loaded into the engine: %w", err)
	}
	op.Complete("SUCCESS", map[string]interface{}{"ruleId": r.ID})
	return nil
}

// DeleteRule removes a rule.
func (s *NetPilotService) DeleteRule(id string) error {
	op := s.ringLog.StartOperation("DeleteRule", "RulesEngine", string(s.modeCtrl.Current()), "common", "")
	if err := s.database.DeleteRule(id); err != nil {
		op.Fail(logger.PhaseBackendStarted, "DatabaseError", err, "None", "NONE", nil)
		return err
	}
	if err := s.ruleEngine.Reload(); err != nil {
		return fmt.Errorf("policy deleted but the engine could not reload its policies: %w", err)
	}
	op.Complete("SUCCESS", map[string]interface{}{"ruleId": id})
	return nil
}

// InterfaceInfo summarizes an adapter's status.
type InterfaceInfo struct {
	Name            string    `json:"name"`
	Label           string    `json:"label,omitempty"`
	DisplayName     string    `json:"displayName"`
	IP              string    `json:"ip"`
	WanIP           string    `json:"wanIp"`
	WanPending      bool      `json:"wanPending,omitempty"`
	Eligible        bool      `json:"eligible"`
	ISP             string    `json:"isp,omitempty"`
	Location        string    `json:"location,omitempty"`
	IsUp            bool      `json:"isUp"`
	IsHardware      bool      `json:"isHardware"`
	IsDefault       bool      `json:"isDefault"` // carries the OS default route
	IsVirtual       bool      `json:"isVirtual"` // VPN / tunnel / software adapter
	LatencyRouterMs float64   `json:"latencyRouterMs"`
	LatencyWebMs    float64   `json:"latencyWebMs"`
	RxMbps          float64   `json:"rxMbps"`
	TxMbps          float64   `json:"txMbps"`
	LinkState       string    `json:"linkState"`
	LastProbeAt     time.Time `json:"lastProbeAt"`
	RxLimitMbps     float64   `json:"rxLimitMbps"`
	TxLimitMbps     float64   `json:"txLimitMbps"`
	DataQuotaMB     float64   `json:"dataQuotaMb"`
	DataUsedMB      float64   `json:"dataUsedMb"`
}

func (s *NetPilotService) lookupWanIP(ifaceName string, ifaceIdx int, localIP net.IP) cachedWAN {
	if localIP == nil || localIP.IsLoopback() || localIP.IsLinkLocalUnicast() {
		return cachedWAN{}
	}
	s.wanMu.Lock()
	defer s.wanMu.Unlock()
	c, ok := s.wanCache[ifaceName]

	if c.source != localIP.String() {
		c, ok = cachedWAN{}, false
	}
	if ok && time.Since(c.at) < 2*time.Minute {
		return c
	}

	c = cachedWAN{source: localIP.String(), pending: true, at: time.Now()}
	s.wanCache[ifaceName] = c
	go func(name string, idx int, ip net.IP) {
		result := cachedWAN{source: ip.String()}
		defer func() {
			s.wanMu.Lock()
			defer s.wanMu.Unlock()
			if current := s.wanCache[name]; current.source == result.source && current.at == c.at {
				result.at = time.Now()
				s.wanCache[name] = result
			}
		}()
		dialer := &net.Dialer{
			LocalAddr: &net.TCPAddr{IP: ip},
			Control:   nics.ForceEgress(idx, ip.To4() == nil),
			Timeout:   2500 * time.Millisecond,
		}
		tr := &http.Transport{
			DialContext:       dialer.DialContext,
			DisableKeepAlives: true,
		}
		client := &http.Client{
			Transport: tr,
			Timeout:   3000 * time.Millisecond,
		}

		// Try ipinfo.io/json first for rich WAN IP + ISP + Country
		resp, err := client.Get("https://ipinfo.io/json")
		if err == nil && resp != nil {
			b, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
			resp.Body.Close()
			var data struct {
				IP      string `json:"ip"`
				Org     string `json:"org"`
				City    string `json:"city"`
				Country string `json:"country"`
			}
			if resp.StatusCode == http.StatusOK && json.Unmarshal(b, &data) == nil && net.ParseIP(strings.TrimSpace(data.IP)) != nil {
				loc := data.Country
				if data.City != "" && data.Country != "" {
					loc = data.City + ", " + data.Country
				}
				result.ip, result.isp, result.loc = strings.TrimSpace(data.IP), strings.TrimSpace(data.Org), loc
				return
			}
		}

		// Fallback to a plain IP address when provider data is unavailable.
		for _, url := range []string{"https://api.ipify.org", "https://icanhazip.com"} {
			resp2, err2 := client.Get(url)
			if err2 == nil && resp2 != nil {
				b, _ := io.ReadAll(io.LimitReader(resp2.Body, 256))
				resp2.Body.Close()
				wanStr := strings.TrimSpace(string(b))
				if resp2.StatusCode == http.StatusOK && net.ParseIP(wanStr) != nil {
					result.ip = wanStr
					return
				}
			}
		}
	}(ifaceName, ifaceIdx, localIP)

	return c
}

var pingTimeRe = regexp.MustCompile(`(?i)time[=<]\s*([0-9]+(?:\.[0-9]+)?)\s*ms`)

// defaultRouteLocalIP asks the OS which source address it would use for a remote
// connection. A UDP dial does not send a packet; it only resolves the route, so
// this is a cheap cross-platform way to identify the current default adapter.
func defaultRouteLocalIP() net.IP {
	for _, target := range []string{"1.1.1.1:443", "[2606:4700:4700::1111]:443"} {
		conn, err := net.DialTimeout("udp", target, 500*time.Millisecond)
		if err != nil {
			continue
		}
		var ip net.IP
		if ua, ok := conn.LocalAddr().(*net.UDPAddr); ok && ua.IP != nil && !ua.IP.IsUnspecified() {
			ip = ua.IP
		}
		_ = conn.Close()
		if ip != nil {
			return ip
		}
	}
	return nil
}

// probeWebLatency measures a TCP handshake to a well-known anycast resolver,
// bound to one adapter, so each row can show its own internet latency.
func probeWebLatency(idx int, ip net.IP) (float64, bool) {
	if ip == nil {
		return 0, false
	}
	v6 := ip.To4() == nil
	network, target := "tcp4", "1.1.1.1:443"
	if v6 {
		network, target = "tcp6", "[2606:4700:4700::1111]:443"
	}
	d := net.Dialer{
		LocalAddr: &net.TCPAddr{IP: ip},
		Control:   nics.ForceEgress(idx, v6),
		Timeout:   1500 * time.Millisecond,
	}
	start := time.Now()
	conn, err := d.Dial(network, target)
	if err != nil {
		return 0, false
	}
	_ = conn.Close()
	return float64(time.Since(start).Microseconds()) / 1000.0, true
}

// pingLatency measures round-trip time to the adapter's own gateway. ICMP is used
// because routers rarely expose a TCP listener on a predictable port.
func pingLatency(gw, src net.IP, _ string) (float64, bool) {
	if gw == nil {
		return 0, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2500*time.Millisecond)
	defer cancel()

	cmdName := "ping"
	var args []string
	v6 := gw.To4() == nil
	switch runtime.GOOS {
	case "windows":
		args = []string{"-n", "1", "-w", "1000"}
		if v6 {
			args = append([]string{"-6"}, args...)
		} else {
			args = append([]string{"-4"}, args...)
		}
		if src != nil && (src.To4() == nil) == v6 {
			args = append(args, "-S", src.String())
		}
	case "darwin":
		if v6 {
			cmdName = "ping6"
			args = []string{"-n", "-c", "1", "-W", "1000"}
		} else {
			args = []string{"-n", "-c", "1", "-W", "1000"}
		}
		if src != nil && (src.To4() == nil) == v6 {
			args = append(args, "-S", src.String())
		}
	default:
		if v6 {
			args = []string{"-6", "-n", "-c", "1", "-W", "1"}
		} else {
			args = []string{"-n", "-c", "1", "-W", "1"}
		}
		if src != nil && (src.To4() == nil) == v6 {
			args = append(args, "-I", src.String())
		}
	}
	args = append(args, gw.String())

	pingCmd := exec.CommandContext(ctx, cmdName, args...)
	execx.PrepareCommand(pingCmd) // CREATE_NO_WINDOW on Windows: startup probes must stay silent
	out, err := pingCmd.CombinedOutput()
	if err != nil && len(out) == 0 {
		return 0, false
	}
	m := pingTimeRe.FindSubmatch(out)
	if m == nil {
		return 0, false
	}
	ms, err := strconv.ParseFloat(string(m[1]), 64)
	if err != nil {
		return 0, false
	}
	return ms, true
}

func (s *NetPilotService) lookupLatency(name string) (routerMs, webMs float64) {
	s.latencyMu.RLock()
	defer s.latencyMu.RUnlock()
	c, ok := s.latencyCache[name]
	if !ok || time.Since(c.at) > 2*time.Minute {
		return 0, 0
	}
	return c.routerMs, c.webMs
}

// sampleLatencies refreshes the per-adapter router/web latency cache and feeds the
// failover state machine so "FASTEST" rules finally have live RTT data.
func (s *NetPilotService) sampleLatencies() {
	ifaces, err := net.Interfaces()
	if err != nil {
		return
	}
	virtualMap := nics.VirtualAdapterMap()
	var wg sync.WaitGroup
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagLoopback != 0 || ifc.Flags&net.FlagUp == 0 {
			continue
		}
		addrs, _ := ifc.Addrs()
		var ip net.IP
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if !ok || ipn.IP.IsLinkLocalUnicast() {
				continue
			}
			if v4 := ipn.IP.To4(); v4 != nil {
				ip = v4
				break
			}
			if ip == nil && ipn.IP.To16() != nil {
				ip = ipn.IP
			}
		}
		if ip == nil {
			continue
		}
		_, virtualByPlatform := virtualMap[ifc.Index]
		isVirtual := virtualByPlatform || nics.IsVirtualName(ifc.Name) || len(ifc.HardwareAddr) == 0
		idx, name, localIP := ifc.Index, ifc.Name, ip
		wg.Add(1)
		go func() {
			defer wg.Done()
			webMs, webOK := probeWebLatency(idx, localIP)
			routerMs := 0.0
			if gw := nics.GatewayIP(idx); gw != nil {
				if ms, ok := pingLatency(gw, localIP, name); ok {
					routerMs = ms
				}
			}
			s.latencyMu.Lock()
			s.latencyCache[name] = cachedLatency{routerMs: routerMs, webMs: webMs, at: time.Now()}
			s.latencyMu.Unlock()

			// Feed the FASTEST rule selector, but never let a VPN/tunnel adapter
			// become the "lowest latency" physical link.
			if s.failoverSM != nil && !isVirtual {
				if webOK {
					_ = s.failoverSM.RecordProbe(name, true, time.Duration(webMs*float64(time.Millisecond)), "")
				} else {
					_ = s.failoverSM.RecordProbe(name, false, 0, "web latency probe failed")
				}
			}
		}()
	}
	wg.Wait()
}

func (s *NetPilotService) latencyLoop(ctx context.Context) {
	ticker := time.NewTicker(12 * time.Second)
	defer ticker.Stop()
	for {
		s.sampleLatencies()
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// GetInterfaces returns the local adapter snapshot without any WAN discovery.
func (s *NetPilotService) GetInterfaces() []InterfaceInfo {
	return s.interfaces(false)
}

func (s *NetPilotService) interfaces(showWAN bool) []InterfaceInfo {
	// Always return a non-nil slice: the frontend treats a JSON null as "backend has no
	// data" and would refuse to render, which previously hid every adapter (and, because
	// the dashboard loads its data in one batch, every process too) on a host whose
	// adapters were all filtered out.
	out := make([]InterfaceInfo, 0, 8)
	defaultIP := defaultRouteLocalIP()
	virtualMap := nics.VirtualAdapterMap()
	uplinks := map[string]engine.SlotStats{}
	if s.netmergeCtrl != nil {
		for _, link := range s.netmergeCtrl.Uplinks() {
			if link.Present {
				uplinks[link.Name] = link
			}
		}
	}

	nicSnap, _ := s.analytics.Snapshot()
	nicMetrics := make(map[string]analytics.NICMetric)
	for _, m := range nicSnap {
		nicMetrics[m.Name] = m
	}

	// Fetch configured adapter caps
	capsList, _ := s.database.GetAdapterCaps()
	capsMap := make(map[string]db.AdapterCapRecord)
	for _, c := range capsList {
		capsMap[c.InterfaceName] = c
	}

	// Friendly names are purely presentational; the system adapter name remains
	// the stable identifier used by rules and the net-merge engine.
	labelMap := make(map[string]string)
	if labels, err := s.database.ListAdapterLabels(); err == nil {
		for _, l := range labels {
			labelMap[l.InterfaceName] = l.Label
		}
	}

	ifaces, err := net.Interfaces()
	if err != nil {
		return out
	}

	healthMap := s.failoverSM.Snapshot()
	stateMap := make(map[string]failover.InterfaceHealth)
	for _, h := range healthMap {
		stateMap[h.Name] = h
	}

	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := ifc.Addrs()
		ipStr := ""
		var localV4, localV6 net.IP
		// Prefer a routable IPv4 address for the WAN probe, but fall back to an IPv6
		// address so IPv6-only adapters (common on Windows/macOS tethering and some
		// VPN setups) are still listed instead of silently disappearing.
		var ipv6Str string
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if !ok || ipn.IP.IsLinkLocalUnicast() {
				continue
			}
			if v4 := ipn.IP.To4(); v4 != nil {
				if localV4 == nil {
					localV4 = v4
					ipStr = ipn.String()
				}
			} else if ipv6Str == "" && ipn.IP.To16() != nil {
				localV6 = ipn.IP
				ipv6Str = ipn.String()
			}
		}
		if ipStr == "" {
			ipStr = ipv6Str
		}

		// Keep every adapter the OS says is up. An adapter can be up before it has an
		// address (DHCP in progress, VPN connecting), and hiding it makes the UI look
		// broken; only discard interfaces that are both down and unaddressed.
		isUp := ifc.Flags&net.FlagUp != 0
		if !isUp && ipStr == "" {
			continue
		}

		var wan cachedWAN
		uplink, eligible := uplinks[ifc.Name]
		if showWAN && isUp && !nics.IsVirtualName(ifc.Name) {
			probeIP := localV4
			if probeIP == nil {
				probeIP = localV6
			}
			wan = s.lookupWanIP(ifc.Name, ifc.Index, probeIP)
		}

		linkSt := "UP"
		if h, ok := stateMap[ifc.Name]; ok {
			linkSt = string(h.State)
		} else if !isUp {
			linkSt = "DOWN"
		}

		rxMbps := 0.0
		txMbps := 0.0
		if m, ok := nicMetrics[ifc.Name]; ok {
			rxMbps = m.CurrentRxMbps
			txMbps = m.CurrentTxMbps
		}

		rxLimit := 0.0
		txLimit := 0.0
		quotaMb := 0.0
		usedMb := 0.0
		if capRec, ok := capsMap[ifc.Name]; ok && capRec.Enabled {
			rxLimit = capRec.RxLimitMbps
			txLimit = capRec.TxLimitMbps
			quotaMb = capRec.DataQuotaMB
			usedMb = capRec.DataUsedMB
		}

		_, virtualByPlatform := virtualMap[ifc.Index]
		isVirtual := virtualByPlatform || nics.IsVirtualName(ifc.Name) || len(ifc.HardwareAddr) == 0
		isDefault := false
		if defaultIP != nil {
			isDefault = (localV4 != nil && localV4.Equal(defaultIP)) ||
				(localV6 != nil && localV6.Equal(defaultIP))
		}
		routerMs, webMs := s.lookupLatency(ifc.Name)
		if eligible {
			rxLimit, txLimit = uplink.LimitMbps, uplink.LimitMbps
			if uplink.LatencyMs > 0 {
				webMs = uplink.LatencyMs
			}
		}

		label := labelMap[ifc.Name]
		displayName := ifc.Name
		if label != "" {
			displayName = label
		}

		out = append(out, InterfaceInfo{
			Name:            ifc.Name,
			Label:           label,
			DisplayName:     displayName,
			IP:              ipStr,
			WanIP:           wan.ip,
			WanPending:      wan.pending,
			ISP:             wan.isp,
			Location:        wan.loc,
			Eligible:        eligible,
			IsUp:            isUp,
			IsHardware:      len(ifc.HardwareAddr) > 0 && !isVirtual,
			IsDefault:       isDefault,
			IsVirtual:       isVirtual,
			LatencyRouterMs: routerMs,
			LatencyWebMs:    webMs,
			RxMbps:          rxMbps,
			TxMbps:          txMbps,
			LinkState:       linkSt,
			RxLimitMbps:     rxLimit,
			TxLimitMbps:     txLimit,
			DataQuotaMB:     quotaMb,
			DataUsedMB:      usedMb,
		})
	}
	return out
}

// DiscoverApplications returns currently active applications with matched policies.
// Policy predictions are included when the current system tunnel enforces them.
func (s *NetPilotService) DiscoverApplications() []apps.ProcessInfo {
	procs := s.appManager.Discover()
	host := s.hostTraffic.Snapshot()
	var rates map[int]float64
	if s.netmergeCtrl != nil {
		rates = s.netmergeCtrl.ProcessRates()
	}
	var isActive bool
	var health map[string]bool
	if s.netmergeCtrl != nil {
		isActive, health = s.netmergeCtrl.SystemRoute("")
	}
	defaultAdapter := "System Default"
	if isActive {
		defaultAdapter = "net-merge"
	}
	for i := range procs {
		if rate, ok := rates[procs[i].PID]; ok {
			procs[i].NetworkMbps = &rate
			procs[i].NetworkSource = "netpilot"
		} else if rate, ok := host.Rates[procs[i].PID]; ok {
			procs[i].NetworkMbps = &rate
			procs[i].NetworkSource = host.Source
		}
		procs[i].AssignedNIC = defaultAdapter
		if health == nil || s.ruleEngine == nil {
			continue
		}
		decision := s.ruleEngine.EvaluateWithHealth(procs[i].Name, procs[i].Executable, "", defaultAdapter, health)
		if decision.MatchedRuleID != "" {
			procs[i].AssignedNIC = decision.SelectedInterface
			if decision.Blocked {
				procs[i].AssignedNIC = "Blocked"
			}
			procs[i].RuleMatched = decision.MatchedRuleID
			procs[i].CustomDNS = decision.CustomDNS
			procs[i].BandwidthLimitMbps = decision.BandwidthLimitMbps
			procs[i].DataQuotaMB = decision.DataQuotaMB
			procs[i].DataUsedMB = decision.DataUsedMB
			procs[i].QuotaExceeded = decision.QuotaExceeded
		}
	}
	return procs
}

// GetAnalyticsSnapshot returns current metrics and time series points.
func (s *NetPilotService) GetAnalyticsSnapshot() map[string]interface{} {
	nics, appStats := s.analytics.Snapshot()
	history := s.analytics.GetHistory()
	var pt analytics.TimeSeriesPoint
	if len(history) > 0 {
		pt = history[len(history)-1]
	}

	return map[string]interface{}{
		"nics":        nics,
		"apps":        appStats,
		"latestPoint": pt,
		"history":     history,
	}
}

// QueryLogs searches memory ring logs with filtering.
func (s *NetPilotService) QueryLogs(opts logger.FilterOptions) []logger.LogEntry {
	entries := s.ringLog.Query(opts)
	if entries == nil {
		entries = []logger.LogEntry{}
	}
	return entries
}

// ExportDiagnosticReport creates a comprehensive diagnostic bundle JSON string.
func (s *NetPilotService) ExportDiagnosticReport(strictRedact bool) (string, error) {
	b, err := s.diagnostics.ToJSON(strictRedact)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// RunScenario executes a deterministic scenario.
func (s *NetPilotService) RunScenario(id string) scenarios.ScenarioResult {
	return s.scenarios.Run(id)
}

// RunAllScenarios runs all deterministic simulation scenarios.
func (s *NetPilotService) RunAllScenarios() []scenarios.ScenarioResult {
	return s.scenarios.RunAll()
}

// RunAllUnified executes all platform suites and scenarios in a single one-click run.
func (s *NetPilotService) RunAllUnified(skipDisruptive bool, tetherAdapter string) testrunner.UnifiedTestReport {
	s.testRunMu.Lock()
	defer s.testRunMu.Unlock()
	report := s.testRunner.RunAllUnified(skipDisruptive, s.scenarios, tetherAdapter)
	s.testRunner.RunChecks(&report, "application", s.applicationChecks())
	return report
}

// RunPlatformSuite executes a platform test suite.
func (s *NetPilotService) RunPlatformSuite(suite string) testrunner.SuiteReport {
	return s.testRunner.RunSuite(testrunner.PlatformSuite(suite))
}

// ListTestHistory returns historical test run summaries.
func (s *NetPilotService) ListTestHistory(limit int) ([]db.TestRunRecord, error) {
	return s.database.ListTestRuns(limit)
}

// GetFailoverStatus returns current failover state machine snapshots.
func (s *NetPilotService) GetFailoverStatus() []failover.InterfaceHealth {
	return s.failoverSM.Snapshot()
}

// SimFailInterface triggers a simulated interface failure for testing.
func (s *NetPilotService) SimFailInterface(name string) error {
	return s.failoverSM.ForceState(name, failover.StateDown)
}

// SimRecoverInterface triggers a simulated interface recovery for testing.
func (s *NetPilotService) SimRecoverInterface(name string) error {
	return s.failoverSM.ForceState(name, failover.StateUp)
}

// EvaluateRoute computes the routing outcome for a prospective flow.
// When net-merge is not active, default is "System Default" and NetPilot stands by without altering routes.
func (s *NetPilotService) EvaluateRoute(appName, path, destination string) rules.MatchDecision {
	var active bool
	var health map[string]bool
	if s.netmergeCtrl != nil {
		active, health = s.netmergeCtrl.SystemRoute(destination)
	}
	if !active {
		return rules.MatchDecision{
			AppName:           appName,
			Destination:       destination,
			SelectedInterface: "System Default",
			Reason:            "Net-Merge is inactive (Standby Mode): using System Default adapter; NetPilot is not modifying routes.",
			EvaluatedAt:       time.Now(),
		}
	}
	if health == nil || s.ruleEngine == nil {
		return rules.MatchDecision{
			AppName: appName, Destination: destination, SelectedInterface: "net-merge",
			Reason: "The active tunnel uses its own routing configuration", EvaluatedAt: time.Now(),
		}
	}
	return s.ruleEngine.EvaluateWithHealth(appName, path, destination, "net-merge", health)
}

// GetAdapterCaps returns configured adapter caps.
func (s *NetPilotService) GetAdapterCaps() ([]db.AdapterCapRecord, error) {
	caps, err := s.database.GetAdapterCaps()
	if caps == nil {
		caps = []db.AdapterCapRecord{}
	}
	return caps, err
}

// SaveAdapterCap persists speed limits and quotas for an interface.
func (s *NetPilotService) SaveAdapterCap(ac db.AdapterCapRecord) error {
	op := s.ringLog.StartOperation("SaveAdapterCap", "FailoverEngine", string(s.modeCtrl.Current()), "common", "")
	err := s.database.SaveAdapterCap(ac)
	if err != nil {
		op.Fail(logger.PhaseBackendStarted, "DatabaseError", err, "Rollback", "NONE", nil)
		return err
	}
	op.Complete("SUCCESS", map[string]interface{}{"interface": ac.InterfaceName})
	return nil
}

// GetMonthlyHistory retrieves historical bandwidth records.
func (s *NetPilotService) GetMonthlyHistory(yearMonth string) ([]db.MonthlyUsageRecord, error) {
	hist, err := s.database.GetMonthlyHistory(yearMonth)
	if hist == nil {
		hist = []db.MonthlyUsageRecord{}
	}
	return hist, err
}

// GetMonthlySummaries returns high-level monthly summaries.
func (s *NetPilotService) GetMonthlySummaries() ([]db.MonthlySummary, error) {
	summaries, err := s.database.GetAllMonthlySummaries()
	if summaries == nil {
		summaries = []db.MonthlySummary{}
	}
	return summaries, err
}

// UsageHistoryRecord is one period/adapter/application row in the usage view.
type UsageHistoryRecord struct {
	Period        string    `json:"period"`
	InterfaceName string    `json:"interfaceName"`
	AppName       string    `json:"appName"`
	BytesIn       int64     `json:"bytesIn"`
	BytesOut      int64     `json:"bytesOut"`
	RxMB          float64   `json:"rxMb"`
	TxMB          float64   `json:"txMb"`
	TotalMB       float64   `json:"totalMb"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

// UsageHistorySummary aggregates one bucket (a day or a month).
type UsageHistorySummary struct {
	Period    string  `json:"period"`
	TotalRxMB float64 `json:"totalRxMb"`
	TotalTxMB float64 `json:"totalTxMb"`
	TotalMB   float64 `json:"totalMb"`
}

// UsageHistoryResponse powers the Today / Last 7 Days / This Month / All Months
// toggles. Daily buckets come from daily_history; month/all come from the
// existing monthly_history so existing installs keep their history.
type UsageHistoryResponse struct {
	Period    string                `json:"period"`
	From      string                `json:"from"`
	To        string                `json:"to"`
	Records   []UsageHistoryRecord  `json:"records"`
	Summaries []UsageHistorySummary `json:"summaries"`
	TotalRxMB float64               `json:"totalRxMb"`
	TotalTxMB float64               `json:"totalTxMb"`
	TotalMB   float64               `json:"totalMb"`
}

func usageRecord(period, iface, app string, bytesIn, bytesOut int64, updated time.Time) UsageHistoryRecord {
	rx := float64(bytesIn) / (1024 * 1024)
	tx := float64(bytesOut) / (1024 * 1024)
	return UsageHistoryRecord{
		Period:        period,
		InterfaceName: iface,
		AppName:       app,
		BytesIn:       bytesIn,
		BytesOut:      bytesOut,
		RxMB:          rx,
		TxMB:          tx,
		TotalMB:       rx + tx,
		UpdatedAt:     updated,
	}
}

// GetUsageHistory returns usage rows for a human time range.
func (s *NetPilotService) GetUsageHistory(period string) UsageHistoryResponse {
	period = strings.ToLower(strings.TrimSpace(period))
	now := time.Now()
	resp := UsageHistoryResponse{
		Period:    period,
		Records:   []UsageHistoryRecord{},
		Summaries: []UsageHistorySummary{},
	}

	addRecord := func(r UsageHistoryRecord) {
		resp.Records = append(resp.Records, r)
		resp.TotalRxMB += r.RxMB
		resp.TotalTxMB += r.TxMB
		resp.TotalMB += r.TotalMB
	}

	switch period {
	case "today":
		day := now.Format("2006-01-02")
		resp.From, resp.To = day, day
		recs, _ := s.database.GetDailyHistory(day, day)
		for _, r := range recs {
			addRecord(usageRecord(day, r.InterfaceName, r.AppName, r.BytesIn, r.BytesOut, r.UpdatedAt))
		}
		resp.Summaries = append(resp.Summaries, UsageHistorySummary{
			Period: day, TotalRxMB: resp.TotalRxMB, TotalTxMB: resp.TotalTxMB, TotalMB: resp.TotalMB,
		})

	case "week":
		from := now.AddDate(0, 0, -6).Format("2006-01-02")
		to := now.Format("2006-01-02")
		resp.From, resp.To = from, to
		recs, _ := s.database.GetDailyHistory(from, to)
		byDay := make(map[string]*UsageHistorySummary)
		for _, r := range recs {
			rec := usageRecord(r.Day, r.InterfaceName, r.AppName, r.BytesIn, r.BytesOut, r.UpdatedAt)
			addRecord(rec)
			sum := byDay[r.Day]
			if sum == nil {
				sum = &UsageHistorySummary{Period: r.Day}
				byDay[r.Day] = sum
			}
			sum.TotalRxMB += rec.RxMB
			sum.TotalTxMB += rec.TxMB
			sum.TotalMB += rec.TotalMB
		}
		for day := to; day >= from; {
			if sum, ok := byDay[day]; ok {
				resp.Summaries = append(resp.Summaries, *sum)
			}
			t, err := time.Parse("2006-01-02", day)
			if err != nil {
				break
			}
			day = t.AddDate(0, 0, -1).Format("2006-01-02")
		}

	case "month":
		ym := now.Format("2006-01")
		resp.From, resp.To = ym, ym
		recs, _ := s.database.GetMonthlyHistory(ym)
		for _, r := range recs {
			addRecord(usageRecord(r.YearMonth, r.InterfaceName, r.AppName, r.BytesIn, r.BytesOut, r.UpdatedAt))
		}
		resp.Summaries = append(resp.Summaries, UsageHistorySummary{
			Period: ym, TotalRxMB: resp.TotalRxMB, TotalTxMB: resp.TotalTxMB, TotalMB: resp.TotalMB,
		})

	default: // "all"
		resp.Period = "all"
		resp.From, resp.To = "all", "all"
		recs, _ := s.database.GetMonthlyHistory("all")
		for _, r := range recs {
			addRecord(usageRecord(r.YearMonth, r.InterfaceName, r.AppName, r.BytesIn, r.BytesOut, r.UpdatedAt))
		}
		sums, _ := s.database.GetAllMonthlySummaries()
		for _, sum := range sums {
			resp.Summaries = append(resp.Summaries, UsageHistorySummary{
				Period: sum.YearMonth, TotalRxMB: sum.TotalRxMB, TotalTxMB: sum.TotalTxMB, TotalMB: sum.TotalMB,
			})
		}
	}
	return resp
}

// NetMerge Control RPC methods

func (s *NetPilotService) GetNetMergeStatus() (netmerge.StatusInfo, error) {
	if s.netmergeCtrl == nil {
		return netmerge.StatusInfo{}, fmt.Errorf("net-merge controller not initialized")
	}
	return s.netmergeCtrl.GetStatus()
}

func (s *NetPilotService) SetNetMergeMode(on bool) error {
	done, err := s.beginLiveNetworkChange()
	if err != nil {
		return err
	}
	defer done()
	if s.netmergeCtrl == nil {
		return fmt.Errorf("net-merge controller not initialized")
	}
	s.ringLog.Log(logger.LogEntry{
		Level:     logger.LevelInfo,
		Component: "NetMerge",
		Message:   fmt.Sprintf("System-wide aggregation state requested: %v", on),
	})
	return s.netmergeCtrl.SetSystemWide(on)
}

func (s *NetPilotService) SetNetMergeAutostart(enabled bool) error {
	done, err := s.beginLiveNetworkChange()
	if err != nil {
		return err
	}
	defer done()
	if s.netmergeCtrl == nil {
		return fmt.Errorf("net-merge controller not initialized")
	}
	return s.netmergeCtrl.SetAutostart(enabled)
}

func (s *NetPilotService) SetNetMergeLimit(adapter string, mbps float64) error {
	done, err := s.beginLiveNetworkChange()
	if err != nil {
		return err
	}
	defer done()
	if s.netmergeCtrl == nil {
		return fmt.Errorf("net-merge controller not initialized")
	}
	return s.netmergeCtrl.SetLimit(adapter, mbps)
}

func (s *NetPilotService) RunNetMergeCleanup() error {
	done, err := s.beginLiveNetworkChange()
	if err != nil {
		return err
	}
	defer done()
	if s.netmergeCtrl == nil {
		return fmt.Errorf("net-merge controller not initialized")
	}
	s.ringLog.Log(logger.LogEntry{
		Level:     logger.LevelWarn,
		Component: "NetMerge",
		Message:   "Invoked emergency route and stale interface cleanup",
	})
	return s.netmergeCtrl.CleanupStale()
}

func (s *NetPilotService) StartNetMergeSocks(addr string) error {
	done, err := s.beginLiveNetworkChange()
	if err != nil {
		return err
	}
	defer done()
	if s.netmergeCtrl == nil {
		return fmt.Errorf("net-merge controller not initialized")
	}
	return s.netmergeCtrl.StartSocks5(addr)
}

func (s *NetPilotService) StopNetMergeSocks() error {
	done, err := s.beginLiveNetworkChange()
	if err != nil {
		return err
	}
	defer done()
	if s.netmergeCtrl == nil {
		return fmt.Errorf("net-merge controller not initialized")
	}
	return s.netmergeCtrl.StopSocks5()
}

func (s *NetPilotService) SaveNetMergeConfig(cfg netmerge.Config) error {
	if s.netmergeCtrl == nil {
		return fmt.Errorf("net-merge controller not initialized")
	}
	return s.netmergeCtrl.SaveConfig(cfg)
}

func (s *NetPilotService) GetNetMergeBinaryInfo() (netmerge.BinaryInfo, error) {
	if s.netmergeCtrl == nil {
		return netmerge.BinaryInfo{}, fmt.Errorf("net-merge controller not initialized")
	}
	return s.netmergeCtrl.GetBinaryInfo(), nil
}

func (s *NetPilotService) SetNetMergeBinaryPath(path string) (netmerge.BinaryInfo, error) {
	if s.netmergeCtrl == nil {
		return netmerge.BinaryInfo{}, fmt.Errorf("net-merge controller not initialized")
	}
	return s.netmergeCtrl.SetCustomBinaryPath(path)
}

func (s *NetPilotService) SetNetMergeEngineSource(source, customPath string) (netmerge.BinaryInfo, error) {
	if s.netmergeCtrl == nil {
		return netmerge.BinaryInfo{}, fmt.Errorf("net-merge controller not initialized")
	}
	return s.netmergeCtrl.SetEngineSource(source, customPath)
}

func (s *NetPilotService) SetNetMergeRoutingMode(mode, primary, secondary string) error {
	if s.netmergeCtrl == nil {
		return fmt.Errorf("net-merge controller not initialized")
	}
	if err := s.netmergeCtrl.SetRoutingMode(mode, primary, secondary); err != nil {
		return err
	}
	s.ringLog.Log(logger.LogEntry{
		Level:     logger.LevelInfo,
		Component: "NetMerge",
		Message:   fmt.Sprintf("Routing mode updated to %s (primary=%s, secondary=%s)", mode, primary, secondary),
	})
	return nil
}

func (s *NetPilotService) GetCloseAction() string {
	if s.netmergeCtrl == nil {
		return "minimize"
	}
	return s.netmergeCtrl.GetCloseAction()
}

func (s *NetPilotService) SetCloseAction(action string) error {
	if s.netmergeCtrl == nil {
		return fmt.Errorf("net-merge controller not initialized")
	}
	return s.netmergeCtrl.SetCloseAction(action)
}

func (s *NetPilotService) SetConsoleWindow(show bool) error {
	return setConsoleVisible(show)
}

// TTL / Hop Limit Management Methods

func (s *NetPilotService) InspectTTL(ctx context.Context) (ttlmgr.Report, error) {
	if s.ttlManager == nil {
		return ttlmgr.Report{}, fmt.Errorf("TTL manager not initialized")
	}
	var ifaces []ttlmgr.IfaceInfo
	netIfaces, _ := net.Interfaces()
	for _, ni := range netIfaces {
		ifaces = append(ifaces, ttlmgr.IfaceInfo{
			Index: ni.Index,
			Name:  ni.Name,
		})
	}
	return s.ttlManager.Inspect(ctx, ifaces)
}

func (s *NetPilotService) ApplyTTL(ctx context.Context, bumpIPv4, bumpIPv6 int, policy string, ifaceList []string, dryRun bool) (ttlmgr.Outcome, error) {
	if !dryRun {
		done, err := s.beginLiveNetworkChange()
		if err != nil {
			return ttlmgr.Outcome{}, err
		}
		defer done()
	}
	if s.ttlManager == nil {
		return ttlmgr.Outcome{}, fmt.Errorf("TTL manager not initialized")
	}
	var ifaces []ttlmgr.IfaceInfo
	netIfaces, _ := net.Interfaces()
	for _, ni := range netIfaces {
		ifaces = append(ifaces, ttlmgr.IfaceInfo{
			Index: ni.Index,
			Name:  ni.Name,
		})
	}

	pol := ttlmgr.PolicyInterfaceNone
	if policy == "list" {
		pol = ttlmgr.PolicyInterfaceList
	} else if policy == "all-except" {
		pol = ttlmgr.PolicyInterfaceAllExcept
	}

	cfg := ttlmgr.DefaultConfig()
	cfg.Enabled = true
	cfg.BumpIPv4 = bumpIPv4
	cfg.BumpIPv6 = bumpIPv6
	cfg.Policy = pol
	if pol == ttlmgr.PolicyInterfaceAllExcept {
		cfg.ExcludeIfaces = ifaceList
	} else {
		cfg.IncludeIfaces = ifaceList
	}
	cfg.Updated = time.Now()

	return s.ttlManager.Apply(ctx, ttlmgr.ApplyRequest{
		Ifaces:   ifaces,
		DryRun:   dryRun,
		Confirm:  true,
		Reason:   "Configured via NetPilot Control Center UI",
		Override: &cfg,
	})
}

func (s *NetPilotService) RestoreTTL(ctx context.Context, dryRun bool) (ttlmgr.Outcome, error) {
	if !dryRun {
		done, err := s.beginLiveNetworkChange()
		if err != nil {
			return ttlmgr.Outcome{}, err
		}
		defer done()
	}
	if s.ttlManager == nil {
		return ttlmgr.Outcome{}, fmt.Errorf("TTL manager not initialized")
	}
	var ifaces []ttlmgr.IfaceInfo
	netIfaces, _ := net.Interfaces()
	for _, ni := range netIfaces {
		ifaces = append(ifaces, ttlmgr.IfaceInfo{
			Index: ni.Index,
			Name:  ni.Name,
		})
	}

	return s.ttlManager.Restore(ctx, ttlmgr.RestoreRequest{
		Ifaces:  ifaces,
		DryRun:  dryRun,
		Confirm: true,
	})
}

func (s *NetPilotService) GetTTLHistory() ([]ttlmgr.Event, error) {
	if s.ttlManager == nil {
		return []ttlmgr.Event{}, fmt.Errorf("TTL manager not initialized")
	}
	hist, err := s.ttlManager.Store().History(100)
	if hist == nil {
		hist = []ttlmgr.Event{}
	}
	return hist, err
}

// Network tools

// PingHost runs an ICMP echo probe against a validated host.
func (s *NetPilotService) PingHost(host string, count int, timeoutMs int) nettools.PingResult {
	timeout := time.Duration(timeoutMs) * time.Millisecond
	if timeout <= 0 {
		timeout = time.Second
	}
	if timeout > 5*time.Second {
		timeout = 5 * time.Second
	}
	if count <= 0 {
		count = 4
	}
	if count > 20 {
		count = 20
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(count)*timeout+10*time.Second)
	defer cancel()
	return nettools.Ping(ctx, host, count, timeout)
}

// LookupDNS resolves a hostname for a specific record type.
func (s *NetPilotService) LookupDNS(host, recordType string) nettools.DNSResult {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return nettools.LookupDNS(ctx, host, recordType)
}

// CheckTCPPort tests whether a remote TCP port accepts connections.
func (s *NetPilotService) CheckTCPPort(host string, port int, timeoutMs int) nettools.PortResult {
	timeout := time.Duration(timeoutMs) * time.Millisecond
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	if timeout > 30*time.Second {
		timeout = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout+2*time.Second)
	defer cancel()
	return nettools.CheckPort(ctx, host, port, timeout)
}

// SendWakeOnLAN broadcasts a Wake-on-LAN magic packet for the given MAC address.
func (s *NetPilotService) SendWakeOnLAN(macAddress, broadcast string, port int) error {
	done, err := s.beginLiveNetworkChange()
	if err != nil {
		return err
	}
	defer done()
	mac, err := nettools.ParseMAC(macAddress)
	if err != nil {
		return err
	}
	s.ringLog.Log(logger.LogEntry{
		Level:     logger.LevelInfo,
		Component: "NetworkTools",
		Message:   fmt.Sprintf("Sending Wake-on-LAN packet to %s", mac.String()),
	})
	return nettools.WakeOnLAN(mac, broadcast, port)
}

// Adapter labels

// ListAdapterLabels returns all user-assigned adapter friendly names.
func (s *NetPilotService) ListAdapterLabels() ([]db.AdapterLabelRecord, error) {
	labels, err := s.database.ListAdapterLabels()
	if labels == nil {
		labels = []db.AdapterLabelRecord{}
	}
	return labels, err
}

// SaveAdapterLabel persists a friendly name for an adapter. An empty label clears it.
func (s *NetPilotService) SaveAdapterLabel(interfaceName, label string) error {
	return s.database.SaveAdapterLabel(interfaceName, label)
}

// DeleteAdapterLabel removes a friendly name for an adapter.
func (s *NetPilotService) DeleteAdapterLabel(interfaceName string) error {
	return s.database.DeleteAdapterLabel(interfaceName)
}

// Usage reset

// ResetDataUsage clears recorded usage counters/history. Scope is one of
// "adapter", "daily", "monthly" or "all"; an empty interface name means all adapters.
func (s *NetPilotService) ResetDataUsage(scope, interfaceName string) (db.ResetUsageResult, error) {
	s.ringLog.Log(logger.LogEntry{
		Level:     logger.LevelWarn,
		Component: "Analytics",
		Message:   fmt.Sprintf("Resetting usage data (scope=%s, interface=%s)", scope, interfaceName),
	})
	return s.database.ResetUsage(scope, interfaceName)
}

// Configuration backup & restore

// ConfigBundleSchema identifies a portable NetPilot configuration export.
const ConfigBundleSchema = "netpilot.config/v1"

// ConfigBundle is a portable snapshot of user configuration.
type ConfigBundle struct {
	Schema        string                  `json:"schema"`
	Version       int                     `json:"version"`
	ExportedAt    time.Time               `json:"exportedAt"`
	AppVersion    string                  `json:"appVersion"`
	Rules         []db.RuleRecord         `json:"rules"`
	AdapterCaps   []db.AdapterCapRecord   `json:"adapterCaps"`
	AdapterLabels []db.AdapterLabelRecord `json:"adapterLabels,omitempty"`
	NetMerge      *netmerge.Config        `json:"netMerge,omitempty"`
}

// ConfigImportResult reports what a restore changed.
type ConfigImportResult struct {
	RulesImported       int  `json:"rulesImported"`
	AdapterCapsImported int  `json:"adapterCapsImported"`
	LabelsImported      int  `json:"labelsImported"`
	NetMergeImported    bool `json:"netMergeImported"`
}

// ExportConfigBundle returns all user configuration as a portable JSON document.
func (s *NetPilotService) ExportConfigBundle() (ConfigBundle, error) {
	rules, err := s.database.ListRules()
	if err != nil {
		return ConfigBundle{}, err
	}
	caps, err := s.database.GetAdapterCaps()
	if err != nil {
		return ConfigBundle{}, err
	}
	labels, err := s.database.ListAdapterLabels()
	if err != nil {
		return ConfigBundle{}, err
	}
	bundle := ConfigBundle{
		Schema:        ConfigBundleSchema,
		Version:       1,
		ExportedAt:    time.Now(),
		AppVersion:    branding.AppVersion,
		Rules:         rules,
		AdapterCaps:   caps,
		AdapterLabels: labels,
	}
	if s.netmergeCtrl != nil {
		cfg := s.netmergeCtrl.GetConfig()
		bundle.NetMerge = &cfg
	}
	if bundle.Rules == nil {
		bundle.Rules = []db.RuleRecord{}
	}
	if bundle.AdapterCaps == nil {
		bundle.AdapterCaps = []db.AdapterCapRecord{}
	}
	if bundle.AdapterLabels == nil {
		bundle.AdapterLabels = []db.AdapterLabelRecord{}
	}
	return bundle, nil
}

// ImportConfigBundle validates and applies a configuration snapshot. Nothing is
// written until every rule has passed validation, so a bad file cannot leave the
// database half-restored.
func (s *NetPilotService) ImportConfigBundle(bundle ConfigBundle) (ConfigImportResult, error) {
	var result ConfigImportResult

	if bundle.Schema != "" && bundle.Schema != ConfigBundleSchema {
		return result, fmt.Errorf("unsupported configuration schema %q", bundle.Schema)
	}

	for _, rule := range bundle.Rules {
		rule.ID = strings.TrimSpace(rule.ID)
		rule.AppName = strings.TrimSpace(rule.AppName)
		rule.PreferredInterface = strings.TrimSpace(rule.PreferredInterface)
		if err := s.ruleEngine.ValidateRule(rule); err != nil {
			return result, fmt.Errorf("invalid rule %q: %w", rule.ID, err)
		}
	}
	for _, cap := range bundle.AdapterCaps {
		if strings.TrimSpace(cap.InterfaceName) == "" {
			return result, fmt.Errorf("adapter cap is missing an interface name")
		}
		if cap.RxLimitMbps < 0 || cap.TxLimitMbps < 0 || cap.DataQuotaMB < 0 || cap.DataUsedMB < 0 {
			return result, fmt.Errorf("adapter cap %q contains a negative value", cap.InterfaceName)
		}
	}
	for _, label := range bundle.AdapterLabels {
		if strings.TrimSpace(label.InterfaceName) == "" {
			return result, fmt.Errorf("adapter label is missing an interface name")
		}
	}
	if bundle.NetMerge != nil && bundle.NetMerge.SocksAddress != "" {
		if _, _, err := net.SplitHostPort(bundle.NetMerge.SocksAddress); err != nil {
			return result, fmt.Errorf("invalid SOCKS5 address %q: %w", bundle.NetMerge.SocksAddress, err)
		}
	}

	for _, rule := range bundle.Rules {
		if err := s.database.SaveRule(rule); err != nil {
			return result, err
		}
		result.RulesImported++
	}
	for _, cap := range bundle.AdapterCaps {
		if err := s.database.SaveAdapterCap(cap); err != nil {
			return result, err
		}
		result.AdapterCapsImported++
	}
	for _, label := range bundle.AdapterLabels {
		if err := s.database.SaveAdapterLabel(label.InterfaceName, label.Label); err != nil {
			return result, err
		}
		result.LabelsImported++
	}
	if bundle.NetMerge != nil && s.netmergeCtrl != nil {
		if err := s.netmergeCtrl.SaveConfig(*bundle.NetMerge); err != nil {
			return result, err
		}
		result.NetMergeImported = true
	}
	if err := s.ruleEngine.Reload(); err != nil {
		return result, err
	}
	s.ringLog.Log(logger.LogEntry{
		Level:     logger.LevelInfo,
		Component: "Config",
		Message:   fmt.Sprintf("Imported configuration: %d rules, %d adapter caps, %d labels", result.RulesImported, result.AdapterCapsImported, result.LabelsImported),
	})
	return result, nil
}

// ExportMonthlyCSV returns CSV string representation of monthly network usage.
func (s *NetPilotService) ExportMonthlyCSV(yearMonth string) (string, error) {
	return s.database.ExportMonthlyCSV(yearMonth)
}

// -----------------------------------------
// Hotspot mode
// -----------------------------------------

func (s *NetPilotService) saveHotspotLocked(next hotspotStatus) error {
	if s.hotspotFile != "" {
		b, err := json.Marshal(next)
		if err != nil {
			return err
		}
		if err := writePrivateFile(s.hotspotFile, b); err != nil {
			return err
		}
	}
	s.hotspot = next
	return nil
}

// GetHotspotStatus reports the current hotspot mode and the adapters it targets.
func (s *NetPilotService) GetHotspotStatus() map[string]interface{} {
	s.hotspotMu.Lock()
	st := s.hotspot
	s.hotspotMu.Unlock()
	adapters := s.detectedTethers()
	return map[string]interface{}{
		"status":    st,
		"defaults":  netmerge.DefaultMobileSettings(),
		"adapters":  adapters,
		"profiles":  hotspot.Profiles(),
		"available": len(adapters) > 0,
	}
}

// detectedTethers lists the adapters that look like phone tethering or cellular modems.
func (s *NetPilotService) detectedTethers() []string {
	ifaces, _ := net.Interfaces()
	hints := nics.MobileAdapterHints()
	result := make([]string, 0)
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp != 0 && iface.Flags&net.FlagLoopback == 0 &&
			(hints[iface.Index] || hotspot.IsTether(iface.Name)) && !nics.IsVirtualName(iface.Name) {
			result = append(result, iface.Name)
		}
	}
	sort.Strings(result)
	return result
}

type mobileSettingsRequest struct {
	netmerge.MobileSettings
	Adapter   string `json:"adapter"`
	AutoApply bool   `json:"autoApply"`
	Profile   string `json:"profile"`
}

func (s *NetPilotService) saveMobileSettings(req mobileSettingsRequest) (hotspotStatus, error) {
	if s.netmergeCtrl == nil {
		return hotspotStatus{}, fmt.Errorf("tunnel controller not initialized")
	}
	var adapters []string
	if req.Adapter != "" {
		iface, err := net.InterfaceByName(req.Adapter)
		if err != nil || iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 ||
			len(iface.HardwareAddr) == 0 || nics.IsVirtualName(req.Adapter) || nics.VirtualAdapterMap()[iface.Index] != "" {
			return hotspotStatus{}, fmt.Errorf("select a connected physical hotspot adapter")
		}
		adapters = []string{iface.Name}
	}

	s.hotspotMu.Lock()
	defer s.hotspotMu.Unlock()
	previous, err := s.netmergeCtrl.SaveMobileSettings(req.MobileSettings)
	if err != nil {
		return s.hotspot, err
	}
	settingsChanged := previous.MTU != req.MTU || previous.IPv6Mode != req.IPv6Mode ||
		previous.Scheduling != req.Scheduling || !slices.Equal(previous.ProbeTargetsV4, req.ProbeTargetsV4) ||
		!slices.Equal(previous.ProbeTargetsV6, req.ProbeTargetsV6)
	next := s.hotspot
	if !next.Enabled && (settingsChanged || len(adapters) > 0) {
		next.Enabled = true
		next.PrevMTU, next.PrevIPv6 = previous.MTU, previous.IPv6Mode
		next.PrevMobile = &previous
	} else if next.Enabled && next.PrevMobile == nil && settingsChanged {
		previousBeforeProfile := previous
		if next.PrevMTU != 0 && next.PrevIPv6 != "" {
			previousBeforeProfile.MTU, previousBeforeProfile.IPv6Mode = next.PrevMTU, next.PrevIPv6
		}
		next.PrevMobile = &previousBeforeProfile
	}
	if _, ok := hotspot.Get(req.Profile); ok {
		next.Profile = req.Profile
	}
	next.AutoApply = req.AutoApply
	next.Adapters = adapters
	next.MTU = req.MTU
	next.AppliedAt = time.Now().UTC()
	next.Note = "Mobile settings saved."
	if err := s.saveHotspotLocked(next); err != nil {
		_, restoreErr := s.netmergeCtrl.SaveMobileSettings(previous)
		return s.hotspot, errors.Join(err, restoreErr)
	}
	return s.hotspot, nil
}

// ApplyHotspot saves the profile's TUN MTU and IPv6 policy. Packet header changes
// are managed separately and never triggered by tether detection.
func (s *NetPilotService) ApplyHotspot(ctx context.Context, profileID string, dryRun bool) (hotspotStatus, error) {
	return s.ApplyHotspotTo(ctx, profileID, dryRun, nil)
}

// ApplyHotspotTo is ApplyHotspot with an explicit adapter override. The override lets the
// user force a profile onto an adapter whose name does not match the tether heuristics
// (notably macOS, where iPhone USB tethering shows up as a plain "enN").
func (s *NetPilotService) ApplyHotspotTo(_ context.Context, profileID string, dryRun bool, adapters []string) (hotspotStatus, error) {
	p, ok := hotspot.Get(profileID)
	if !ok {
		return hotspotStatus{}, fmt.Errorf("unknown hotspot profile %q", profileID)
	}
	tethers := make([]string, 0, len(adapters))
	for _, a := range adapters {
		if a = strings.TrimSpace(a); a != "" {
			tethers = append(tethers, a)
		}
	}
	if len(tethers) == 0 {
		tethers = s.detectedTethers()
	}
	if len(tethers) == 0 {
		return hotspotStatus{}, fmt.Errorf("no tether or cellular adapter detected")
	}

	s.hotspotMu.Lock()
	defer s.hotspotMu.Unlock()
	if dryRun {
		return hotspotStatus{
			Profile: p.ID, Adapters: tethers, MTU: p.MTU,
			Note:    "dry run: no changes were made",
			PrevMTU: s.hotspot.PrevMTU, PrevIPv6: s.hotspot.PrevIPv6,
		}, nil
	}
	if s.netmergeCtrl == nil {
		return hotspotStatus{}, fmt.Errorf("tunnel controller not initialized")
	}
	return s.applyHotspotLocked(p, tethers)
}

func (s *NetPilotService) applyHotspotLocked(p hotspot.Profile, tethers []string) (hotspotStatus, error) {
	before, err := s.netmergeCtrl.SetMobileTunnelSettings(p.MTU, p.IPv6Mode)
	if err != nil {
		return s.hotspot, err
	}
	next := s.hotspot
	if !next.Enabled {
		next.PrevMTU, next.PrevIPv6 = before.MTU, before.IPv6Mode
	}
	next.Enabled = true
	next.Profile = p.ID
	next.Adapters = append([]string(nil), tethers...)
	next.MTU = p.MTU
	next.Note = "Tunnel profile saved"
	next.AppliedAt = time.Now().UTC()
	return s.finishHotspotChangeLocked(next, before)
}

func (s *NetPilotService) finishHotspotChangeLocked(next hotspotStatus, previous netmerge.Config) (hotspotStatus, error) {
	if err := s.saveHotspotLocked(next); err != nil {
		_, restoreErr := s.netmergeCtrl.SetMobileTunnelSettings(previous.MTU, previous.IPv6Mode)
		return s.hotspot, errors.Join(err, restoreErr)
	}
	return s.hotspot, nil
}

// RevertHotspot restores the tunnel settings captured before the first active profile.
func (s *NetPilotService) RevertHotspot(_ context.Context) (hotspotStatus, error) {
	return s.resetHotspot(false)
}

func (s *NetPilotService) resetHotspot(defaults bool) (hotspotStatus, error) {
	s.hotspotMu.Lock()
	defer s.hotspotMu.Unlock()
	if !defaults && !s.hotspot.Enabled {
		return s.hotspot, nil
	}
	if s.netmergeCtrl == nil {
		return s.hotspot, fmt.Errorf("tunnel controller not initialized")
	}
	if s.hotspot.PrevMobile != nil {
		settings := *s.hotspot.PrevMobile
		note := "Previous Mobile settings restored. Auto-apply is off."
		if defaults {
			settings = netmerge.DefaultMobileSettings()
			note = "Default Mobile settings restored. Auto-apply is off."
		}
		previous, err := s.netmergeCtrl.SaveMobileSettings(settings)
		if err != nil {
			return s.hotspot, err
		}
		if err := s.saveHotspotLocked(hotspotStatus{Profile: s.hotspot.Profile, Note: note}); err != nil {
			_, restoreErr := s.netmergeCtrl.SaveMobileSettings(previous)
			return s.hotspot, errors.Join(err, restoreErr)
		}
		return s.hotspot, nil
	}
	mtu, ipv6 := s.hotspot.PrevMTU, s.hotspot.PrevIPv6
	if defaults || mtu == 0 {
		mtu = tun.DefaultMTU
	}
	if _, ok := engine.ParseV6Mode(ipv6); defaults || !ok {
		ipv6 = "auto"
	}
	previous, err := s.netmergeCtrl.SetMobileTunnelSettings(mtu, ipv6)
	if err != nil {
		return s.hotspot, err
	}
	next := hotspotStatus{Profile: s.hotspot.Profile, Note: "Previous tunnel settings restored. Auto-apply is off."}
	if defaults {
		next.Profile = "hotspot-bypass"
		next.Note = "Default tunnel MTU and IPv6 settings restored. Auto-apply is off."
	}
	return s.finishHotspotChangeLocked(next, previous)
}

// SetHotspotAutoApply persists whether an eligible tether should be configured automatically.
func (s *NetPilotService) SetHotspotAutoApply(enabled bool) (hotspotStatus, error) {
	s.hotspotMu.Lock()
	defer s.hotspotMu.Unlock()
	next := s.hotspot
	next.AutoApply = enabled
	err := s.saveHotspotLocked(next)
	return s.hotspot, err
}

// -----------------------------------------
// Speedtest
// -----------------------------------------

// SpeedtestRequest configures a benchmark run.
type SpeedtestRequest struct {
	DurationSec   int    `json:"durationSec"`
	Streams       int    `json:"streams"`
	DownURL       string `json:"downUrl"`
	UpURL         string `json:"upUrl"`
	PingURL       string `json:"pingUrl"`
	MaxMB         int    `json:"maxMB"`
	IncludeMerged bool   `json:"includeMerged"`
}

// RunSpeedtest benchmarks each adapter individually and, optionally, the merged pool.
func (s *NetPilotService) RunSpeedtest(ctx context.Context, req SpeedtestRequest) []SpeedtestResult {
	opts := speedtest.DefaultOptions()
	if req.DurationSec > 0 {
		opts.Duration = time.Duration(req.DurationSec) * time.Second
	}
	if req.Streams > 0 {
		opts.Streams = req.Streams
	}
	if req.DownURL != "" {
		opts.DownURL = req.DownURL
	}
	if req.UpURL != "" {
		opts.UpURL = req.UpURL
	}
	if req.PingURL != "" {
		opts.PingURL = req.PingURL
	}
	if req.MaxMB > 0 {
		opts.MaxBytes = int64(req.MaxMB) << 20
	}

	ifaceIndex := map[string]int{}
	if ifaces, err := net.Interfaces(); err == nil {
		for _, ifc := range ifaces {
			ifaceIndex[ifc.Name] = ifc.Index
		}
	}

	var adapters []speedtest.Adapter
	if s.netmergeCtrl != nil {
		if st, err := s.netmergeCtrl.GetStatus(); err == nil {
			for _, n := range st.NICs {
				if !n.Present {
					continue
				}
				// Speedtest targets are IPv4 anycast URLs, so only pin an IPv4 source address.
				// An IPv6-only adapter is still selected by interface index, letting the OS
				// choose a compatible source rather than failing with a family mismatch.
				var ip net.IP
				if p := net.ParseIP(n.IP); p != nil && p.To4() != nil {
					ip = p
				}
				adapters = append(adapters, speedtest.Adapter{Name: n.Name, Index: ifaceIndex[n.Name], IP: ip})
			}
		}
	}
	if len(adapters) == 0 {
		adapters = append(adapters, speedtest.Adapter{Name: "System Default"})
	}
	if len(adapters) > 4 {
		adapters = adapters[:4]
	}

	results := make([]SpeedtestResult, 0, len(adapters)+1)
	for _, a := range adapters {
		if ctx.Err() != nil {
			break
		}
		r := speedtest.RunAdapter(ctx, a, opts)
		results = append(results, SpeedtestResult{
			Adapter: r.Adapter, DownMbps: r.DownMbps, UpMbps: r.UpMbps,
			IdleMs: r.IdleMs, LoadedMs: r.LoadedMs, BloatMs: r.BufferbloatMs,
			Grade: r.Grade, Error: r.Error,
		})
	}

	if req.IncludeMerged && s.netmergeCtrl != nil {
		if st, err := s.netmergeCtrl.GetStatus(); err == nil && st.SocksRunning && st.SocksAddress != "" {
			r := speedtest.RunProxy(ctx, st.SocksAddress, opts)
			results = append(results, SpeedtestResult{
				Adapter: "net-merge", DownMbps: r.DownMbps, UpMbps: r.UpMbps,
				IdleMs: r.IdleMs, LoadedMs: r.LoadedMs, BloatMs: r.BufferbloatMs,
				Grade: r.Grade, Error: r.Error,
			})
		}
	}
	return results
}

// -----------------------------------------
// Connection profiles
// -----------------------------------------

// ListProfiles returns user profiles followed by the built-ins for the current config.
func (s *NetPilotService) ListProfiles() []profiles.Profile {
	out := make([]profiles.Profile, 0, 8)
	if s.profileStore != nil {
		out = append(out, s.profileStore.List()...)
	}
	if s.netmergeCtrl != nil {
		out = append(out, profiles.Builtins(s.netmergeCtrl.GetConfig())...)
	}
	return out
}

// SaveProfile creates or updates a user profile.
func (s *NetPilotService) SaveProfile(p profiles.Profile) (profiles.Profile, error) {
	if s.profileStore == nil {
		return profiles.Profile{}, fmt.Errorf("profile store not initialized")
	}
	if p.NetMerge.MTU == 0 && s.netmergeCtrl != nil {
		p.NetMerge = s.netmergeCtrl.GetConfig()
	}
	return s.profileStore.Save(p)
}

// DeleteProfile removes a user profile.
func (s *NetPilotService) DeleteProfile(id string) error {
	if s.profileStore == nil {
		return fmt.Errorf("profile store not initialized")
	}
	return s.profileStore.Delete(id)
}

// ApplyProfile applies a saved or built-in profile, including its hotspot side effects.
func (s *NetPilotService) ApplyProfile(ctx context.Context, id string) error {
	var p profiles.Profile
	found := false
	if s.profileStore != nil {
		p, found = s.profileStore.Get(id)
	}
	if !found && s.netmergeCtrl != nil {
		for _, b := range profiles.Builtins(s.netmergeCtrl.GetConfig()) {
			if b.ID == id {
				p, found = b, true
				break
			}
		}
	}
	if !found {
		return fmt.Errorf("profile %q not found", id)
	}
	if s.netmergeCtrl != nil {
		if p.NetMerge.RoutingMode == "backup" && s.netmergeCtrl.GetConfig().EngineSource != "builtin" {
			return fmt.Errorf("this profile requires the NetPilot engine for Backup mode")
		}
		if err := s.netmergeCtrl.SaveConfig(p.NetMerge); err != nil {
			return err
		}
	}
	if p.Hotspot != "" {
		_, err := s.ApplyHotspot(ctx, p.Hotspot, false)
		return err
	}
	return nil
}

// -----------------------------------------
// Notifications
// -----------------------------------------

// SendTestNotification records an in-app test and reports the desktop delivery attempt.
func (s *NetPilotService) SendTestNotification() notificationDelivery {
	return s.publishNotification("test", "NetPilot test notification", "In-app notifications are working. Look for a desktop banner if desktop delivery is enabled.")
}

// -----------------------------------------
// Background monitors
// -----------------------------------------

// StartMonitors begins the quota guard, hotspot auto-apply and link-event notifications.
func (s *NetPilotService) StartMonitors(ctx context.Context) {
	s.monitorOnce.Do(func() {
		go s.monitorLoop(ctx)
		go s.latencyLoop(ctx)
	})
}

func (s *NetPilotService) primeLinkState() {
	if s.netmergeCtrl == nil {
		return
	}
	st, err := s.netmergeCtrl.GetStatus()
	if err != nil {
		return
	}
	s.linkMu.Lock()
	s.lastActive, s.lastRunning = st.ActiveAdapter, st.IsRunning
	s.linkMu.Unlock()
}

func (s *NetPilotService) monitorLoop(ctx context.Context) {
	s.primeLinkState()
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.sampleAdapterUsage()
			s.enforceAdapterQuotas()
			s.checkHotspotAuto()
			s.notifyLinkEvents()
		}
	}
}

// sampleAdapterUsage adds the delta of the OS's per-adapter byte counters to the stored
// quota usage. Using the OS counters means traffic from every application counts, not only
// flows that net-merge happened to carry.
func (s *NetPilotService) sampleAdapterUsage() {
	if s.netmergeCtrl == nil || s.database == nil {
		return
	}
	st, err := s.netmergeCtrl.GetStatus()
	if err != nil {
		return
	}
	for _, n := range st.NICs {
		used := n.LinkBytesIn + n.LinkBytesOut
		s.quotaMu.Lock()
		prev, ok := s.quotaSeen[n.Name]
		s.quotaSeen[n.Name] = used
		s.quotaMu.Unlock()
		if !ok || used < prev {
			continue
		}
		delta := used - prev
		if delta == 0 {
			continue
		}
		_ = s.database.AddAdapterUsage(n.Name, float64(delta)/(1024*1024))
	}
}

func (s *NetPilotService) enforceAdapterQuotas() {
	if s.netmergeCtrl == nil || s.database == nil {
		return
	}
	done, err := s.beginLiveNetworkChange()
	if err != nil {
		return
	}
	defer done()
	caps, err := s.database.GetAdapterCaps()
	if err != nil {
		return
	}
	limits := make(map[string]float64)
	for _, cap := range caps {
		if !cap.Enabled || cap.DataQuotaMB <= 0 {
			continue
		}
		threshold := cap.DataQuotaMB
		if s.quotaLimit[cap.InterfaceName] > 0 {
			threshold *= 0.9
		}
		if cap.DataUsedMB >= threshold {
			limits[cap.InterfaceName] = 0.01
		}
	}
	if len(limits) == 0 && len(s.quotaLimit) == 0 {
		return
	}
	if err := s.netmergeCtrl.SetQuotaLimits(limits); err != nil {
		s.ringLog.Log(logger.LogEntry{Level: logger.LevelWarn, Component: "AdapterQuota", Message: err.Error()})
	}
	for name := range limits {
		if s.quotaLimit[name] == 0 {
			_ = s.publishNotification("quotas", "NetPilot quota reached", fmt.Sprintf("%s reached its data quota and was throttled.", name))
		}
	}
	for name := range s.quotaLimit {
		if limits[name] == 0 {
			_ = s.publishNotification("quotas", "NetPilot quota restored", fmt.Sprintf("%s is using its configured speed cap again.", name))
		}
	}
	s.quotaLimit = limits
}

func (s *NetPilotService) checkHotspotAuto() {
	done, err := s.beginLiveNetworkChange()
	if err != nil {
		return
	}
	defer done()
	if s.netmergeCtrl == nil {
		return
	}
	tethers := s.detectedTethers()
	if len(tethers) == 0 {
		return
	}
	s.hotspotMu.Lock()
	defer s.hotspotMu.Unlock()
	if p, ok := hotspot.Get(s.hotspot.Profile); ok && s.hotspot.AutoApply && !s.hotspot.Enabled {
		_, _ = s.applyHotspotLocked(p, tethers)
	}
}

func (s *NetPilotService) notifyLinkEvents() {
	if s.netmergeCtrl == nil {
		return
	}
	st, err := s.netmergeCtrl.GetStatus()
	if err != nil {
		return
	}
	active := st.ActiveAdapter
	s.linkMu.Lock()
	prevActive, prevRunning := s.lastActive, s.lastRunning
	s.lastActive, s.lastRunning = active, st.IsRunning
	changed := prevActive != "" && active != "" && prevActive != active
	if changed {
		if time.Since(s.lastFlapAt) < 5*time.Minute {
			s.flaps++
		} else {
			s.flaps = 1
		}
		s.lastFlapAt = time.Now()
	}
	flaps := s.flaps
	s.linkMu.Unlock()

	if st.IsRunning != prevRunning {
		if st.IsRunning {
			_ = s.publishNotification("links", "NetPilot active", "The merged connection is running.")
		} else {
			_ = s.publishNotification("links", "NetPilot paused", "Traffic is using the system default adapter.")
		}
	}
	if changed {
		if flaps >= 3 {
			_ = s.publishNotification("links", "NetPilot link flapping", fmt.Sprintf("Active adapter changed %d times in 5 minutes (now %s).", flaps, active))
		} else {
			_ = s.publishNotification("links", "NetPilot switched adapter", fmt.Sprintf("Active adapter is now %s.", active))
		}
	}
}

// -----------------------------------------
// Live event stream (Server-Sent Events)
// -----------------------------------------

type telemetryPayload struct {
	At         time.Time           `json:"at"`
	Interfaces []InterfaceInfo     `json:"interfaces"`
	NetMerge   netmerge.StatusInfo `json:"netMerge"`
	Hotspot    hotspotStatus       `json:"hotspot"`
}

func (s *NetPilotService) serveEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		payload := telemetryPayload{At: time.Now().UTC(), Interfaces: s.GetInterfaces()}
		if s.netmergeCtrl != nil {
			if st, err := s.netmergeCtrl.GetStatus(); err == nil {
				payload.NetMerge = st
			}
		}
		s.hotspotMu.Lock()
		payload.Hotspot = s.hotspot
		s.hotspotMu.Unlock()
		if b, err := json.Marshal(payload); err == nil {
			_, _ = fmt.Fprintf(w, "event: telemetry\ndata: %s\n\n", b)
			flusher.Flush()
		}
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
		}
	}
}

// ServeHTTP handles /api requests routed by the Wails asset server.
func (s *NetPilotService) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/")
	path = strings.TrimPrefix(path, "api/")

	if path == "events" {
		s.serveEvents(w, r)
		return
	}

	w.Header().Set("Content-Type", "application/json")

	// Action routes must never run just because a client navigated to their URL.
	switch path {
	case "mobile/settings", "hotspot/apply", "hotspot/revert", "hotspot/defaults", "hotspot/auto", "netmerge/scheduler", "speedtest/run", "profiles/apply",
		"applications/inspect", "applications/test-route", "testrunner/run-all", "testrunner/export", "testrunner/desktop-result",
		"clipboard/copy", "notifications/test", "notifications/system-settings", "netmerge/toggle", "netmerge/autostart", "netmerge/limit",
		"netmerge/cleanup", "netmerge/socks", "netmerge/routing-mode", "system/console",
		"ttl/apply", "ttl/restore", "tools/ping", "tools/dns", "tools/port", "tools/wol",
		"usage/reset", "config/import", "adapter-caps/quota":
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			w.WriteHeader(http.StatusMethodNotAllowed)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "use POST for this action"})
			return
		}
	}

	switch {
	case path == "branding":
		_ = json.NewEncoder(w).Encode(s.GetBrandingInfo())

	case path == "capabilities":
		_ = json.NewEncoder(w).Encode(s.GetCapabilities())

	case path == "hotspot":
		_ = json.NewEncoder(w).Encode(s.GetHotspotStatus())

	case path == "mobile/settings":
		var req mobileSettingsRequest
		if !decodeAPIObject(w, r, &req) {
			return
		}
		st, err := s.saveMobileSettings(req)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(st)

	case path == "hotspot/apply":
		var body struct {
			Profile  string   `json:"profile"`
			DryRun   bool     `json:"dryRun"`
			Adapters []string `json:"adapters"`
		}
		if !decodeAPIObject(w, r, &body) {
			return
		}
		st, err := s.ApplyHotspotTo(r.Context(), body.Profile, body.DryRun, body.Adapters)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(st)

	case path == "hotspot/revert" || path == "hotspot/defaults":
		st, err := s.resetHotspot(path == "hotspot/defaults")
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(st)

	case path == "hotspot/auto":
		var body struct {
			Enabled bool `json:"enabled"`
		}
		if !decodeAPIObject(w, r, &body) {
			return
		}
		st, err := s.SetHotspotAutoApply(body.Enabled)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(st)

	case path == "netmerge/scheduler" && s.netmergeCtrl != nil:
		var body struct {
			Scheduling string   `json:"scheduling"`
			Probe4     []string `json:"probeTargetsV4"`
			Probe6     []string `json:"probeTargetsV6"`
		}
		if !decodeAPIObject(w, r, &body) {
			return
		}
		if err := s.netmergeCtrl.SetSchedulerSettings(body.Scheduling, body.Probe4, body.Probe6); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(s.netmergeCtrl.GetConfig())

	case path == "speedtest/run":
		var req SpeedtestRequest
		if !decodeAPIObject(w, r, &req) {
			return
		}
		_ = json.NewEncoder(w).Encode(s.RunSpeedtest(r.Context(), req))

	case path == "profiles":
		switch r.Method {
		case http.MethodDelete:
			if err := s.DeleteProfile(r.URL.Query().Get("id")); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "deleted"})
		case http.MethodPost:
			var p profiles.Profile
			if !decodeAPIObject(w, r, &p) {
				return
			}
			saved, err := s.SaveProfile(p)
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
				return
			}
			_ = json.NewEncoder(w).Encode(saved)
		default:
			_ = json.NewEncoder(w).Encode(s.ListProfiles())
		}

	case path == "profiles/apply":
		var body struct {
			ID string `json:"id"`
		}
		if !decodeAPIObject(w, r, &body) {
			return
		}
		if err := s.ApplyProfile(r.Context(), body.ID); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "applied"})

	case path == "update/status":
		_ = json.NewEncoder(w).Encode(s.GetUpdateStatus())

	case path == "update/settings":
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "method not allowed"})
			return
		}
		var body struct {
			Channel   *string `json:"channel"`
			AutoCheck *bool   `json:"autoCheck"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Channel != nil {
			if _, err := s.SetUpdateChannel(*body.Channel); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
				return
			}
		}
		if body.AutoCheck != nil {
			if _, err := s.SetAutoUpdateCheck(*body.AutoCheck); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
				return
			}
		}
		_ = json.NewEncoder(w).Encode(s.GetUpdateStatus())

	case path == "update/check":
		_ = json.NewEncoder(w).Encode(s.CheckForUpdate(r.Context()))

	case path == "update/install":
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "method not allowed"})
			return
		}
		st, err := s.InstallUpdate(r.Context())
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"error": err.Error(), "status": st})
			return
		}
		_ = json.NewEncoder(w).Encode(st)

	case path == "clipboard/copy":
		var body struct {
			Text string `json:"text"`
		}
		if !decodeAPIObject(w, r, &body) {
			return
		}
		if s.copyText == nil || !s.copyText(body.Text) {
			w.WriteHeader(http.StatusServiceUnavailable)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "desktop clipboard is unavailable"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]bool{"copied": true})

	case path == "notifications":
		if r.Method == http.MethodPost {
			var prefs notificationPreferences
			if !decodeAPIObject(w, r, &prefs) {
				return
			}
			if err := s.setNotifications(prefs); err != nil {
				w.WriteHeader(http.StatusInternalServerError)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
				return
			}
		}
		_ = json.NewEncoder(w).Encode(s.getNotifications())

	case path == "notifications/system-settings":
		if err := notify.OpenSettings(); err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "opened"})

	case path == "notifications/test":
		_ = json.NewEncoder(w).Encode(s.SendTestNotification())

	case path == "mode":
		if r.Method == http.MethodPost {
			var body struct {
				Mode      string `json:"mode"`
				ForceLive bool   `json:"forceLive"`
			}
			if !decodeAPIObject(w, r, &body) {
				return
			}
			st, err := s.SetExecutionMode(body.Mode, body.ForceLive)
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
				return
			}
			_ = json.NewEncoder(w).Encode(st)
		} else {
			_ = json.NewEncoder(w).Encode(s.GetExecutionMode())
		}

	case path == "interfaces":
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(s.interfaces(r.URL.Query().Get("wan") == "1"))

	case path == "applications":
		_ = json.NewEncoder(w).Encode(s.DiscoverApplications())

	case path == "applications/traffic":
		_ = json.NewEncoder(w).Encode(s.hostTraffic.Snapshot())

	case path == "applications/inspect" || path == "applications/test-route":
		s.serveProcessInspection(w, r, path == "applications/test-route")

	case path == "diagnostics/mcp":
		s.serveDiagnosticMCP(w, r)

	case path == "applications/icon" && r.Method == http.MethodGet:
		pid, _ := strconv.Atoi(r.URL.Query().Get("pid"))
		icon := s.appManager.Icon(pid, r.URL.Query().Get("executable"))
		if len(icon) == 0 {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "private, max-age=3600")
		_, _ = w.Write(icon)

	case path == "rules":
		if r.Method == http.MethodPost {
			var rule db.RuleRecord
			if !decodeAPIObject(w, r, &rule) {
				return
			}
			if err := s.SaveRule(rule); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "saved"})
		} else if r.Method == http.MethodDelete {
			id := r.URL.Query().Get("id")
			if err := s.DeleteRule(id); err != nil {
				w.WriteHeader(http.StatusInternalServerError)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "deleted"})
		} else {
			rules, err := s.ListRules()
			if err != nil {
				rules = []db.RuleRecord{}
			}
			_ = json.NewEncoder(w).Encode(rules)
		}

	case path == "scenarios":
		_ = json.NewEncoder(w).Encode(s.RunAllScenarios())

	case path == "failover":
		_ = json.NewEncoder(w).Encode(s.GetFailoverStatus())

	case path == "analytics":
		_ = json.NewEncoder(w).Encode(s.GetAnalyticsSnapshot())

	case path == "diagnostics":
		strict := r.URL.Query().Get("strict") != "false"
		rep, err := s.ExportDiagnosticReport(strict)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(rep))

	case path == "logs":
		level := r.URL.Query().Get("level")
		comp := r.URL.Query().Get("component")
		search := r.URL.Query().Get("search")
		errOnly := r.URL.Query().Get("errorsOnly") == "true"
		entries := s.QueryLogs(logger.FilterOptions{
			Level:      level,
			Component:  comp,
			SearchText: search,
			ErrorsOnly: errOnly,
			Limit:      150,
		})
		_ = json.NewEncoder(w).Encode(entries)

	case path == "suite":
		suite := r.URL.Query().Get("suite")
		if suite == "" {
			suite = "common"
		}
		rep := s.RunPlatformSuite(suite)
		_ = json.NewEncoder(w).Encode(rep)

	case path == "testrunner/run-all":
		var body struct {
			Adapter        string `json:"adapter"`
			SkipDisruptive bool   `json:"skipDisruptive"`
		}
		if !decodeAPIObject(w, r, &body) {
			return
		}
		_ = json.NewEncoder(w).Encode(s.RunAllUnified(body.SkipDisruptive, body.Adapter))

	case path == "testrunner/desktop-result":
		s.desktopTests.serveResult(w, r)

	case path == "testrunner/export":
		s.serveTestReportExport(w, r)

	case path == "adapter-caps/quota":
		var req struct {
			Adapter string   `json:"adapter"`
			QuotaMB *float64 `json:"quotaMb"`
			Reset   bool     `json:"reset"`
		}
		if !decodeAPIObject(w, r, &req) {
			return
		}
		if strings.TrimSpace(req.Adapter) == "" || req.Reset == (req.QuotaMB != nil) ||
			(req.QuotaMB != nil && *req.QuotaMB < 0) {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "choose an adapter and either enter a non-negative quota or reset its usage"})
			return
		}
		var err error
		if req.Reset {
			err = s.database.ResetAdapterUsage(req.Adapter)
		} else {
			err = s.database.SetAdapterQuota(req.Adapter, *req.QuotaMB)
		}
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "saved"})

	case path == "adapter-caps":
		if r.Method == http.MethodPost {
			var capRec db.AdapterCapRecord
			if !decodeAPIObject(w, r, &capRec) {
				return
			}
			if err := s.SaveAdapterCap(capRec); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "saved"})
		} else {
			caps, err := s.GetAdapterCaps()
			if err != nil {
				w.WriteHeader(http.StatusInternalServerError)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
				return
			}
			_ = json.NewEncoder(w).Encode(caps)
		}

	case path == "usage-history":
		_ = json.NewEncoder(w).Encode(s.GetUsageHistory(r.URL.Query().Get("period")))

	case path == "monthly-history":
		ym := r.URL.Query().Get("month")
		hist, err := s.GetMonthlyHistory(ym)
		if err != nil {
			hist = []db.MonthlyUsageRecord{}
		}
		summaries, _ := s.GetMonthlySummaries()
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"records":   hist,
			"summaries": summaries,
		})

	case path == "monthly-history/export":
		ym := r.URL.Query().Get("month")
		csvStr, err := s.ExportMonthlyCSV(ym)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		w.Header().Set("Content-Type", "text/csv")
		filename := fmt.Sprintf("netpilot-monthly-%s.csv", ym)
		if ym == "" || ym == "all" {
			filename = "netpilot-monthly-all.csv"
		}
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
		_, _ = w.Write([]byte(csvStr))

	case path == "netmerge/status":
		st, err := s.GetNetMergeStatus()
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(st)

	case path == "netmerge/toggle":
		var body struct {
			On bool `json:"on"`
		}
		if !decodeAPIObject(w, r, &body) {
			return
		}
		if err := s.SetNetMergeMode(body.On); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})

	case path == "netmerge/autostart":
		var body struct {
			Enabled bool `json:"enabled"`
		}
		if !decodeAPIObject(w, r, &body) {
			return
		}
		if err := s.SetNetMergeAutostart(body.Enabled); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})

	case path == "netmerge/limit":
		var body struct {
			Adapter string  `json:"adapter"`
			Mbps    float64 `json:"mbps"`
		}
		if !decodeAPIObject(w, r, &body) {
			return
		}
		if err := s.SetNetMergeLimit(body.Adapter, body.Mbps); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})

	case path == "netmerge/cleanup":
		if err := s.RunNetMergeCleanup(); err != nil {
			code := http.StatusInternalServerError
			if errors.Is(err, errDryRunNetworkChange) {
				code = http.StatusBadRequest
			}
			w.WriteHeader(code)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "cleaned"})

	case path == "netmerge/socks":
		var body struct {
			Action  string `json:"action"` // "start" or "stop"
			Address string `json:"address"`
		}
		if !decodeAPIObject(w, r, &body) {
			return
		}
		if body.Action == "start" {
			if err := s.StartNetMergeSocks(body.Address); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
				return
			}
		} else {
			if err := s.StopNetMergeSocks(); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
				return
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})

	case path == "netmerge/config":
		if r.Method == http.MethodPatch && s.netmergeCtrl != nil {
			var changes netmerge.TunnelChanges
			if !decodeAPIObject(w, r, &changes) {
				return
			}
			if err := s.netmergeCtrl.UpdateTunnel(changes); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "saved"})
		} else if r.Method == http.MethodPost {
			var cfg netmerge.Config
			if !decodeAPIObject(w, r, &cfg) {
				return
			}
			if err := s.SaveNetMergeConfig(cfg); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "saved"})
		} else {
			if s.netmergeCtrl != nil {
				_ = json.NewEncoder(w).Encode(s.netmergeCtrl.GetConfig())
			} else {
				_ = json.NewEncoder(w).Encode(map[string]string{})
			}
		}

	case path == "netmerge/releases" && r.Method == http.MethodGet:
		tags, err := releases.List(r.Context(), runtime.GOOS, runtime.GOARCH)
		if err != nil {
			w.WriteHeader(http.StatusBadGateway)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(tags)

	case path == "netmerge/releases" && r.Method == http.MethodPost && s.netmergeCtrl != nil:
		if contentType := r.Header.Get("Content-Type"); contentType != "application/json" {
			w.WriteHeader(http.StatusUnsupportedMediaType)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "Expected a JSON request"})
			return
		}
		var body struct {
			Tag string `json:"tag"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "Invalid release selection"})
			return
		}
		info, err := s.netmergeCtrl.InstallRelease(r.Context(), body.Tag)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(info)

	case path == "netmerge/binary":
		if r.Method == http.MethodPost {
			var body struct {
				Source string `json:"source"`
				Path   string `json:"path"`
			}
			if !decodeAPIObject(w, r, &body) {
				return
			}
			var info netmerge.BinaryInfo
			var err error
			if body.Source != "" {
				info, err = s.SetNetMergeEngineSource(body.Source, body.Path)
			} else {
				info, err = s.SetNetMergeBinaryPath(body.Path)
			}
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]interface{}{
					"error":  err.Error(),
					"binary": info,
				})
				return
			}
			_ = json.NewEncoder(w).Encode(info)
		} else {
			info, err := s.GetNetMergeBinaryInfo()
			if err != nil {
				w.WriteHeader(http.StatusInternalServerError)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
				return
			}
			_ = json.NewEncoder(w).Encode(info)
		}

	case path == "netmerge/routing-mode":
		var body struct {
			Mode      string `json:"mode"`
			Primary   string `json:"primary"`
			Secondary string `json:"secondary"`
		}
		if !decodeAPIObject(w, r, &body) {
			return
		}
		if err := s.SetNetMergeRoutingMode(body.Mode, body.Primary, body.Secondary); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok", "mode": body.Mode})

	case path == "system/close-action":
		if r.Method == http.MethodPost {
			var body struct {
				Action string `json:"action"`
			}
			if !decodeAPIObject(w, r, &body) {
				return
			}
			if err := s.SetCloseAction(body.Action); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"closeAction": s.GetCloseAction()})
		} else {
			_ = json.NewEncoder(w).Encode(map[string]string{"closeAction": s.GetCloseAction()})
		}

	case path == "system/console":
		var body struct {
			Show bool `json:"show"`
		}
		if !decodeAPIObject(w, r, &body) {
			return
		}
		_ = s.SetConsoleWindow(body.Show)
		_ = json.NewEncoder(w).Encode(map[string]bool{"visible": body.Show})

	case path == "ttl/inspect":
		rep, err := s.InspectTTL(r.Context())
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(rep)

	case path == "ttl/apply":
		var body struct {
			BumpIPv4 int      `json:"bumpIPv4"`
			BumpIPv6 int      `json:"bumpIPv6"`
			Policy   string   `json:"policy"`
			Ifaces   []string `json:"ifaces"`
			DryRun   bool     `json:"dryRun"`
		}
		if !decodeAPIObject(w, r, &body) {
			return
		}
		out, err := s.ApplyTTL(r.Context(), body.BumpIPv4, body.BumpIPv6, body.Policy, body.Ifaces, body.DryRun)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(out)

	case path == "ttl/restore":
		var body struct {
			DryRun bool `json:"dryRun"`
		}
		if !decodeAPIObject(w, r, &body) {
			return
		}
		out, err := s.RestoreTTL(r.Context(), body.DryRun)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(out)

	case path == "ttl/history":
		hist, err := s.GetTTLHistory()
		if err != nil {
			hist = []ttlmgr.Event{}
		}
		_ = json.NewEncoder(w).Encode(hist)

	case path == "tools/ping":
		var body struct {
			Host      string `json:"host"`
			Count     int    `json:"count"`
			TimeoutMs int    `json:"timeoutMs"`
		}
		if !decodeAPIObject(w, r, &body) {
			return
		}
		_ = json.NewEncoder(w).Encode(s.PingHost(body.Host, body.Count, body.TimeoutMs))

	case path == "tools/dns":
		var body struct {
			Host       string `json:"host"`
			RecordType string `json:"type"`
		}
		if !decodeAPIObject(w, r, &body) {
			return
		}
		_ = json.NewEncoder(w).Encode(s.LookupDNS(body.Host, body.RecordType))

	case path == "tools/port":
		var body struct {
			Host      string `json:"host"`
			Port      int    `json:"port"`
			TimeoutMs int    `json:"timeoutMs"`
		}
		if !decodeAPIObject(w, r, &body) {
			return
		}
		_ = json.NewEncoder(w).Encode(s.CheckTCPPort(body.Host, body.Port, body.TimeoutMs))

	case path == "tools/wol":
		var body struct {
			MAC       string `json:"mac"`
			Broadcast string `json:"broadcast"`
			Port      int    `json:"port"`
		}
		if !decodeAPIObject(w, r, &body) {
			return
		}
		if err := s.SendWakeOnLAN(body.MAC, body.Broadcast, body.Port); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "sent"})

	case path == "adapter-labels":
		switch r.Method {
		case http.MethodPost:
			var body struct {
				InterfaceName string `json:"interfaceName"`
				Label         string `json:"label"`
			}
			if !decodeAPIObject(w, r, &body) {
				return
			}
			if err := s.SaveAdapterLabel(body.InterfaceName, body.Label); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "saved"})
		case http.MethodDelete:
			name := r.URL.Query().Get("interface")
			if err := s.DeleteAdapterLabel(name); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "deleted"})
		default:
			labels, err := s.ListAdapterLabels()
			if err != nil {
				w.WriteHeader(http.StatusInternalServerError)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
				return
			}
			_ = json.NewEncoder(w).Encode(labels)
		}

	case path == "usage/reset":
		var body struct {
			Scope     string `json:"scope"`
			Interface string `json:"interface"`
		}
		if !decodeAPIObject(w, r, &body) {
			return
		}
		res, err := s.ResetDataUsage(body.Scope, body.Interface)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(res)

	case path == "config/export":
		bundle, err := s.ExportConfigBundle()
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Disposition", `attachment; filename="netpilot-config.json"`)
		_ = json.NewEncoder(w).Encode(bundle)

	case path == "config/import":
		var bundle ConfigBundle
		if !decodeAPIObject(w, r, &bundle) {
			return
		}
		res, err := s.ImportConfigBundle(bundle)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(res)

	default:
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "not found"})
	}
}
