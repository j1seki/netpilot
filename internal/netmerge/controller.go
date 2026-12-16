package netmerge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"netpilot/internal/engine"
	"netpilot/internal/execx"
	"netpilot/internal/logx"
	"netpilot/internal/netmerge/embedded"
	"netpilot/internal/nics"
	"netpilot/internal/platform"
	"netpilot/internal/settingsfile"
	"netpilot/internal/state"
	"netpilot/internal/tun"
)

// Config represents all controllable parameters of the net-merge engine and NetPilot behavior.
type Config struct {
	AutoPause        bool               `json:"autoPause"`
	AutoWeight       bool               `json:"autoWeight"`
	IPv6Mode         string             `json:"ipv6Mode"` // "auto", "on", "off"
	MTU              int                `json:"mtu"`      // 1280 - 65535
	IncludeNICs      string             `json:"includeNics"`
	RescanSec        int                `json:"rescanSec"`
	SocksAddress     string             `json:"socksAddress"` // e.g. "127.0.0.1:1080"
	Weights          map[string]float64 `json:"weights"`
	ShowConsole      bool               `json:"showConsole"`
	Autostart        bool               `json:"autostart"`
	EngineSource     string             `json:"engineSource"` // builtin, bundled, release or external
	BinaryPath       string             `json:"binaryPath,omitempty"`
	RoutingMode      string             `json:"routingMode"`      // "speed" (default) or "backup"
	PrimaryAdapter   string             `json:"primaryAdapter"`   // primary NIC name in backup mode
	SecondaryAdapter string             `json:"secondaryAdapter"` // secondary/failover NIC name in backup mode
	CloseAction      string             `json:"closeAction"`      // "minimize" (default) or "close"
	Scheduling       string             `json:"scheduling"`       // "balanced" (default) or "low-latency"
	ProbeTargetsV4   []string           `json:"probeTargetsV4,omitempty"`
	ProbeTargetsV6   []string           `json:"probeTargetsV6,omitempty"`
	InternetCheck    string             `json:"internetCheck,omitempty"`
	CheckDNS         []string           `json:"checkDns,omitempty"`
}

// StatusInfo represents the runtime state of net-merge.
type StatusInfo struct {
	IsRunning         bool               `json:"isRunning"`
	PID               int                `json:"pid"`
	Mode              string             `json:"mode"`
	RoutingMode       string             `json:"routingMode"`            // "speed" or "backup"
	DefaultAdapter    string             `json:"defaultAdapter"`         // "net-merge" when active, "System Default" when inactive
	ActiveUplink      string             `json:"activeUplink,omitempty"` // raw adapter name in Backup mode
	ActiveAdapter     string             `json:"activeAdapter"`          // currently active primary/failover adapter or "net-merge"
	V6State           string             `json:"v6State"`
	UptimeSec         int64              `json:"uptimeSec"`
	Autostart         bool               `json:"autostart"`
	SocksRunning      bool               `json:"socksRunning"`
	SocksAddress      string             `json:"socksAddress"`
	Config            Config             `json:"config"`
	NICs              []engine.SlotStats `json:"nics"`
	Limits            map[string]float64 `json:"limits"`
	Binary            BinaryInfo         `json:"binary"`
	RunningVersion    string             `json:"runningVersion,omitempty"`
	RunningSource     string             `json:"runningSource,omitempty"`
	RunningMTU        int                `json:"runningMtu,omitempty"`
	ModeChangePending bool               `json:"modeChangePending"`
	RestartForMode    bool               `json:"restartForMode"`
	SystemAppRules    bool               `json:"systemAppRules"`
}

// Controller coordinates all net-merge operations directly inside NetPilot.
type Controller struct {
	limitsDir    string
	mu           sync.RWMutex
	installMu    sync.Mutex
	stateDir     string
	configFile   string
	config       Config
	socksLn      net.Listener
	socksCancel  context.CancelFunc
	socksRunning bool
	socksAddr    string

	// In-process scheduler and balancer
	sched          *engine.Scheduler
	balancer       *engine.Balancer
	policy         engine.PolicyResolver
	policyServer   *policyServer
	tunDev         *tun.Tun
	tunOn          bool
	tunSince       time.Time
	stopCh         chan struct{}
	stopMonitor    sync.Once
	cachedAuto     bool
	lastAutoAt     time.Time
	launchedPID    int
	launched       BinaryInfo
	launchedConfig Config
	launchedSince  time.Time
}

// NewController creates and initializes the Net-Merge controller with a live scheduler.
func NewController(stateDir string) *Controller {
	configDir := stateDir
	if stateDir == "" {
		stateDir = state.DefaultDir()
		if runtime.GOOS == "darwin" {
			configDir = ""
			if base, err := os.UserConfigDir(); err == nil {
				configDir = filepath.Join(base, "NetPilot")
			}
		} else {
			configDir = stateDir
		}
	}
	_ = state.Prepare(stateDir)

	return newController(stateDir, configDir)
}

func newController(stateDir, configDir string) *Controller {
	cfgPath := ""
	if configDir != "" {
		cfgPath = filepath.Join(configDir, "netpilot-netmerge-config.json")
	}
	cfg := Config{
		AutoPause:    true,
		AutoWeight:   true,
		IPv6Mode:     "auto",
		MTU:          tun.DefaultMTU,
		IncludeNICs:  "",
		RescanSec:    3,
		SocksAddress: "127.0.0.1:1080",
		Weights:      make(map[string]float64),
		ShowConsole:  false,
		EngineSource: "builtin",
		RoutingMode:  "speed",
		CloseAction:  "minimize",
		Scheduling:   "balanced",
	}

	if b, err := os.ReadFile(cfgPath); err == nil {
		_ = json.Unmarshal(b, &cfg)
	}
	cfg = normalizeConfig(cfg)

	c := &Controller{
		stateDir:   stateDir,
		configFile: cfgPath,
		config:     cfg,
		socksAddr:  cfg.SocksAddress,
		stopCh:     make(chan struct{}),
	}

	c.limitsDir = stateDir
	if runtime.GOOS == "darwin" && configDir != "" && configDir != stateDir {
		// The desktop user cannot write the daemon's global macOS directory.
		c.limitsDir = configDir
		if _, err := os.Stat(state.LimitsPath(configDir)); os.IsNotExist(err) {
			if legacy, err := state.LoadLimits(stateDir); err == nil && len(legacy) > 0 {
				_ = state.SaveLimits(configDir, legacy)
			}
		}
	}
	c.initScheduler()
	return c
}

func normalizeConfig(cfg Config) Config {
	if cfg.InternetCheck == "cloudflare-google" {
		cfg.InternetCheck = engine.CheckDefault
	}
	if cfg.IPv6Mode == "" {
		cfg.IPv6Mode = "auto"
	}
	if cfg.MTU < 1280 || cfg.MTU > 65535 {
		cfg.MTU = tun.DefaultMTU
	}
	if cfg.RescanSec <= 0 || time.Duration(cfg.RescanSec) > (1<<63-1)/time.Second {
		cfg.RescanSec = 3
	}
	if cfg.SocksAddress == "" {
		cfg.SocksAddress = "127.0.0.1:1080"
	}
	if cfg.Weights == nil {
		cfg.Weights = make(map[string]float64)
	}
	if cfg.EngineSource != "external" && cfg.EngineSource != "bundled" && cfg.EngineSource != "release" {
		if strings.TrimSpace(cfg.BinaryPath) != "" && cfg.EngineSource == "" {
			cfg.EngineSource = "external"
		} else {
			cfg.EngineSource = "builtin"
		}
	}
	if cfg.RoutingMode != "backup" {
		cfg.RoutingMode = "speed"
	}
	if cfg.EngineSource != "builtin" {
		cfg.RoutingMode = "speed"
	}
	if cfg.CloseAction != "close" {
		cfg.CloseAction = "minimize"
	}
	if cfg.Scheduling != "low-latency" {
		cfg.Scheduling = "balanced"
	}
	return cfg
}

func (c *Controller) parseIncludes() []string {
	var inc []string
	for _, s := range strings.Split(c.config.IncludeNICs, ",") {
		if s = strings.TrimSpace(s); s != "" {
			inc = append(inc, s)
		}
	}
	return inc
}

func (c *Controller) discover() ([]nics.Nic, error) {
	found, _, err := nics.DiscoverNicsWithFallback(c.parseIncludes(), c.config.Weights)
	if err != nil {
		return nil, fmt.Errorf("discover network adapters: %w", err)
	}
	return found, nil
}

// Upstream skips software devices even in a VM with no hardware interfaces.
// Keep automatic discovery for physical links (including future hot-plugs).
// Only pass an explicit list when NetPilot had to fall back to routed links.
func (c *Controller) runnerIncludes() (string, error) {
	cfg := c.config
	if cfg.IncludeNICs != "" || (cfg.EngineSource != "bundled" && cfg.EngineSource != "release") {
		return cfg.IncludeNICs, nil
	}
	physical, err := nics.DiscoverNics(nil, cfg.Weights)
	if err != nil {
		return "", fmt.Errorf("discover network adapters: %w", err)
	}
	if len(physical) > 0 {
		return "", nil
	}
	found, err := c.discover()
	if err != nil {
		return "", err
	}
	return fallbackIncludes(found, cfg.IPv6Mode != "off")
}

func fallbackIncludes(found []nics.Nic, allowIPv6 bool) (string, error) {
	var names []string
	for _, nic := range found {
		if nic.IP == nil && (!allowIPv6 || nic.IP6 == nil) {
			continue
		}
		// The upstream CLI splits -include on commas and trims each name.
		if nic.Name == "" || strings.TrimSpace(nic.Name) != nic.Name || strings.Contains(nic.Name, ",") {
			return "", fmt.Errorf("the upstream engine cannot select adapter %q by name. Select the NetPilot engine in Settings", nic.Name)
		}
		names = append(names, nic.Name)
	}
	if len(names) == 0 {
		return "", fmt.Errorf("no eligible adapter with an enabled IP family. Connect an uplink or review the IPv6 settings")
	}
	return strings.Join(names, ","), nil
}

// updateSchedulerFromDiscovery applies only successful scans. In particular, an empty
// successful result is meaningful and removes vanished adapters; an error must not do so.
func updateSchedulerFromDiscovery(sched *engine.Scheduler, found []nics.Nic, discoveryErr error) error {
	if discoveryErr != nil {
		return discoveryErr
	}
	sched.Update(found)
	return nil
}

func (c *Controller) applySchedulerModeLocked() {
	live := c.config.live()
	if c.sched != nil {
		live.apply(c.sched, c.balancer)
	}
	if c.policyServer != nil {
		live.Limits = c.sched.Limits()
		c.policyServer.setSettings(live)
	}
}

func (c *Controller) initScheduler() {
	initial, err := c.discover()
	if err != nil {
		logx.Printf("warning: initial adapter discovery failed: %v\n", err)
		initial = nil
	}
	c.sched = engine.NewScheduler(initial)

	if limits, err := state.LoadLimits(c.limitsDir); err == nil {
		c.sched.SetLimits(limits)
	}
	c.balancer = engine.NewBalancer(c.sched)
	c.applySchedulerModeLocked()

	go c.sched.RunProbes(c.stopCh)
	go func() {
		rescanEvery := time.Duration(c.GetConfig().RescanSec) * time.Second
		rescanTicker := time.NewTicker(rescanEvery)
		tickTicker := time.NewTicker(1 * time.Second)
		defer rescanTicker.Stop()
		defer tickTicker.Stop()
		last := time.Now()
		for {
			select {
			case <-c.stopCh:
				return
			case <-rescanTicker.C:
				c.mu.RLock()
				found, err := c.discover()
				c.mu.RUnlock()
				if err := updateSchedulerFromDiscovery(c.sched, found, err); err != nil {
					logx.Printf("warning: adapter rescan failed: %v\n", err)
				}
			case now := <-tickTicker.C:
				c.sched.Tick(now.Sub(last))
				c.balancer.FlushPolicyUsage()
				last = now
				c.mu.RLock()
				if interval := time.Duration(c.config.RescanSec) * time.Second; interval != rescanEvery {
					rescanEvery = interval
					rescanTicker.Reset(rescanEvery)
				}
				isOn := c.tunOn
				since := c.tunSince
				rm := c.config.RoutingMode
				if isOn {
					modeDesc := "system-wide (Speed Mode)"
					if rm == "backup" {
						modeDesc = "system-wide (Backup Failover)"
					}
					state.Write(c.stateDir, state.Status{
						Version: nativeVersionLabel(), EngineSource: "builtin", RoutingMode: rm, MTU: c.tunDev.MTU,
						PrimaryAdapter: c.config.PrimaryAdapter, SecondaryAdapter: c.config.SecondaryAdapter,
						PID:     os.Getpid(),
						Mode:    modeDesc,
						V6:      c.balancer.V6State(),
						Since:   since,
						Updated: now,
						NICs:    c.sched.Snapshot(),
					})
				}
				c.mu.RUnlock()
			}
		}
	}()
}

func (c *Controller) checkAutostartCached() bool {
	if time.Since(c.lastAutoAt) > 30*time.Second {
		c.cachedAuto = platform.DesktopAutostartEnabled()
		c.lastAutoAt = time.Now()
	}
	return c.cachedAuto
}

// IsActive returns true if net-merge is currently active (either in-process or via status.json).
// When IsActive is false, NetPilot's default adapter is "System Default" and NetPilot does nothing
// (pure standby).
func (c *Controller) IsActive() bool {
	c.mu.RLock()
	inProc := c.tunOn
	stateDir := c.stateDir
	c.mu.RUnlock()
	if inProc {
		return true
	}
	_, ok := state.Read(stateDir)
	return ok
}

// IsForwarding reports whether the TUN or the in-app SOCKS proxy is active.
func (c *Controller) IsForwarding() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.tunOn || c.socksRunning {
		return true
	}
	_, ok := state.Read(c.stateDir)
	return ok
}

// Uplinks returns the scheduler's current adapter list without loading
// binary information or sign-in settings on every telemetry tick.
func (c *Controller) Uplinks() []engine.SlotStats {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if !c.tunOn {
		if st, ok := state.Read(c.stateDir); ok && st.NICs != nil {
			return st.NICs
		}
	}
	if c.sched == nil {
		return nil
	}
	return c.sched.Snapshot()
}

// SystemRoute returns the active tunnel and the links its desktop rules
// can use. A nil map means the system tunnel does not run these rules.
// An empty map means the rules are active but no link is usable.
func (c *Controller) SystemRoute(destination string) (active bool, health map[string]bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	var slots []engine.SlotStats
	var v6 bool
	if c.tunOn {
		if c.balancer == nil || !c.balancer.HasPolicyResolver() {
			return true, nil
		}
		slots, v6 = c.sched.Snapshot(), c.balancer.V6Allowed()
	} else {
		st, ok := state.Read(c.stateDir)
		if !ok || !c.ownsPolicyTunnel(st) {
			return ok, nil
		}
		slots = st.NICs
		v6 = strings.HasPrefix(st.V6, "on") || strings.HasPrefix(st.V6, "auto: balanced")
	}
	ip := net.ParseIP(destination)
	allow4 := ip == nil || ip.To4() != nil
	allow6 := v6 && (ip == nil || ip.To4() == nil)
	health = make(map[string]bool, len(slots))
	usable := func(state string) bool { return state == "up" || state == "checking" }
	for _, slot := range slots {
		if slot.Present && (allow4 && usable(slot.State) || allow6 && usable(slot.State6)) {
			health[slot.Name] = true
		}
	}
	return true, health
}

// ProcessRates reports attributed traffic from the integrated TUN or SOCKS engine.
func (c *Controller) ProcessRates() map[int]float64 {
	c.mu.RLock()
	tunOn, socksOn := c.tunOn, c.socksRunning
	b := c.balancer
	c.mu.RUnlock()
	var local map[int]float64
	if (tunOn || socksOn) && b != nil {
		local = b.ProcessRates(time.Now())
	}
	if tunOn {
		return local
	}
	if st, ok := state.Read(c.stateDir); ok && len(st.ProcessMbps) != 0 {
		// The state snapshot belongs to a separate process. The local SOCKS
		// listener can still carry its own flows while that tunnel is up.
		for pid, rate := range local {
			st.ProcessMbps[pid] += rate
		}
		return st.ProcessMbps
	}
	return local
}

// InspectProcess returns recent metadata from forwarding owned by this desktop.
func (c *Controller) InspectProcess(pid int) ([]engine.ProcessActivity, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.desktopPolicyTunnelLocked() {
		events := c.policyServer.inspect(pid)
		if c.socksRunning {
			events = append(events, c.balancer.InspectProcess(pid)...)
			slices.SortStableFunc(events, func(a, b engine.ProcessActivity) int { return b.At.Compare(a.At) })
		}
		return events, true
	}
	if c.balancer == nil || (!c.tunOn && !c.socksRunning) {
		return nil, false
	}
	return c.balancer.InspectProcess(pid), true
}

// RuleRouteProbe reports an outbound socket opened using the live application policy.
type RuleRouteProbe struct {
	RuleID    string `json:"ruleId"`
	Preferred string `json:"preferred"`
	Fallback  string `json:"fallback,omitempty"`
	Adapter   string `json:"adapter"`
	SourceIP  string `json:"sourceIp"`
	Peer      string `json:"peer"`
}

func (c *Controller) TestRuleRoute(ctx context.Context, app, path, host string, port int) (RuleRouteProbe, error) {
	c.mu.RLock()
	b, active := c.balancer, c.tunOn || c.socksRunning || c.desktopPolicyTunnelLocked()
	c.mu.RUnlock()
	if !active || b == nil || !b.HasPolicyResolver() {
		return RuleRouteProbe{}, fmt.Errorf("start NetPilot’s system tunnel or SOCKS5 proxy to test a live rule")
	}
	policy := b.ResolvePolicy(app, path, host)
	if policy.RuleID == "" {
		return RuleRouteProbe{}, fmt.Errorf("no enabled policy matches this process and destination")
	}
	if policy.QuotaExceeded {
		return RuleRouteProbe{}, fmt.Errorf("rule %q blocks new traffic because its quota has been reached", policy.RuleID)
	}
	conn, slot, family, err := b.DialTCPFor(ctx, host, port, policy)
	if err != nil {
		return RuleRouteProbe{}, fmt.Errorf("rule %q selected %s but could not connect to %s on TCP %d: %w", policy.RuleID, policy.PreferredNIC, host, port, err)
	}
	defer conn.Close()
	defer b.S.ReleaseFor(slot, family)
	return RuleRouteProbe{
		RuleID: policy.RuleID, Preferred: policy.PreferredNIC, Fallback: policy.FallbackNIC,
		Adapter: slot.Name, SourceIP: conn.LocalAddr().(*net.TCPAddr).IP.String(), Peer: conn.RemoteAddr().String(),
	}, nil
}

// DefaultAdapterName returns "net-merge" when net-merge is active, or "System Default" when inactive.
func (c *Controller) DefaultAdapterName() string {
	if c.IsActive() {
		return "net-merge"
	}
	return "System Default"
}

// GetCloseAction returns the configured window close action ("minimize" or "close").
func (c *Controller) GetCloseAction() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.config.CloseAction == "close" {
		return "close"
	}
	return "minimize"
}

// SetCloseAction updates the window close button behavior ("minimize" to tray or "close" app).
func (c *Controller) SetCloseAction(action string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	action = strings.ToLower(strings.TrimSpace(action))
	if action != "minimize" && action != "close" {
		return fmt.Errorf("close action must be minimize or close")
	}
	previous := c.config.CloseAction
	c.config.CloseAction = action
	if err := c.saveConfigLocked(); err != nil {
		c.config.CloseAction = previous
		return err
	}
	return nil
}

// SetRoutingMode updates the routing mode ("speed" vs "backup") and primary/secondary adapters.
func (c *Controller) SetRoutingMode(mode, primary, secondary string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	mode = strings.ToLower(strings.TrimSpace(mode))
	cfg := c.config
	cfg.RoutingMode, cfg.PrimaryAdapter, cfg.SecondaryAdapter = mode, primary, secondary
	return c.saveRoutingLocked(cfg)
}

// SwitchMode retains the adapter order when only the mode was selected.
func (c *Controller) SwitchMode(mode string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	cfg := c.config
	cfg.RoutingMode = mode
	return c.saveRoutingLocked(cfg)
}

// SetPolicyResolver wires the per-application rule engine into the live balancer.
func (c *Controller) SetPolicyResolver(r engine.PolicyResolver) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.policy = r
	if c.balancer != nil {
		c.balancer.SetPolicyResolver(r)
	}
}

func (c *Controller) desktopPolicyTunnelLocked() bool {
	if c.policyServer == nil {
		return false
	}
	st, ok := state.Read(c.stateDir)
	return ok && c.ownsPolicyTunnel(st)
}

func (c *Controller) ownsPolicyTunnel(st *state.Status) bool {
	return c.policyServer != nil && c.ownsRunner(st) && st.EngineSource == "builtin" && st.SystemAppRules
}

func (c *Controller) ownsRunner(st *state.Status) bool {
	return c.launchedPID > 0 && st.PID == c.launchedPID && st.Since.Equal(c.launchedSince)
}

func resolveActiveAdapter(cfg Config, snap []engine.SlotStats) (string, string) {
	if cfg.RoutingMode != "backup" {
		return "", "net-merge"
	}
	// Match the scheduler's health tiers. The dashboard shows the IPv4
	// route when available and the IPv6 route on IPv6-only networks.
	for _, ipv6 := range []bool{false, true} {
		if ipv6 && cfg.IPv6Mode == "off" {
			break
		}
		for _, tier := range []string{"up", "checking"} {
			backup, fallback := "", ""
			for _, slot := range snap {
				health := slot.State
				if ipv6 {
					health = slot.State6
				}
				if !slot.Present || health != tier {
					continue
				}
				switch {
				case slot.Name == cfg.PrimaryAdapter || cfg.PrimaryAdapter == "" && slot.Name != cfg.SecondaryAdapter:
					return slot.Name, slot.Name + " (Primary)"
				case slot.Name == cfg.SecondaryAdapter:
					backup = slot.Name
				case fallback == "":
					fallback = slot.Name
				}
			}
			if backup != "" {
				return backup, backup + " (Backup Active)"
			}
			if fallback != "" {
				return fallback, fallback + " (Failover)"
			}
		}
	}
	return "", "No healthy adapter"
}

// GetStatus returns the current net-merge status and slot statistics without spawning processes on every poll.
func (c *Controller) GetStatus() (StatusInfo, error) {
	c.mu.Lock()
	auto := c.checkAutostartCached()
	c.config.Autostart = auto
	c.mu.Unlock()

	c.mu.RLock()
	defer c.mu.RUnlock()
	inProcOn, inProcSince, cfg := c.tunOn, c.tunSince, c.config.Clone()

	snap := []engine.SlotStats{}
	if c.sched != nil {
		snap = c.sched.Snapshot()
	}

	binInfo := c.resolve(cfg.EngineSource, cfg.BinaryPath)

	info := StatusInfo{
		IsRunning:      inProcOn,
		RoutingMode:    cfg.RoutingMode,
		DefaultAdapter: "System Default",
		ActiveAdapter:  "System Default",
		Autostart:      auto,
		SocksRunning:   c.socksRunning,
		SocksAddress:   c.socksAddr,
		Config:         cfg,
		NICs:           snap,
		Limits:         make(map[string]float64),
		Binary:         binInfo,
	}

	if lims, err := state.LoadLimits(c.limitsDir); err == nil {
		info.Limits = lims
	}

	if inProcOn {
		info.SystemAppRules = c.balancer != nil && c.balancer.HasPolicyResolver()
		if c.tunDev != nil {
			info.RunningMTU = c.tunDev.MTU
		}
		info.RunningVersion = nativeVersionLabel()
		info.RunningSource = "builtin"
		info.PID = os.Getpid()
		if cfg.RoutingMode == "backup" {
			info.Mode = "system-wide (Backup Mode)"
		} else {
			info.Mode = "system-wide (Speed Mode)"
		}
		info.DefaultAdapter = "net-merge"
		info.ActiveUplink, info.ActiveAdapter = resolveActiveAdapter(cfg, snap)
		if c.balancer != nil {
			info.V6State = c.balancer.V6State()
		}
		info.UptimeSec = int64(time.Since(inProcSince).Seconds())
		return info, nil
	}

	// Check if an external net-merge daemon/tray wrote status.json
	if st, ok := state.Read(c.stateDir); ok {
		info.IsRunning = true
		info.PID = st.PID
		info.Mode = st.Mode
		info.RunningVersion = st.Version
		info.RunningSource = st.EngineSource
		info.SystemAppRules = c.ownsPolicyTunnel(st)
		info.RoutingMode = "speed"
		if st.RoutingMode == "backup" {
			info.RoutingMode = "backup"
		}
		if c.ownsRunner(st) {
			info.RunningVersion = c.launched.Version
			info.RunningSource = c.launched.EngineSource
			if st.MTU == 0 {
				st.MTU = c.launchedConfig.MTU
			}
			if st.EngineSource == "" {
				info.RoutingMode = c.launchedConfig.RoutingMode
				st.PrimaryAdapter, st.SecondaryAdapter = c.launchedConfig.PrimaryAdapter, c.launchedConfig.SecondaryAdapter
			}
		}
		info.RestartForMode = !info.SystemAppRules
		info.RunningMTU = st.MTU
		info.ModeChangePending = info.RoutingMode != cfg.RoutingMode ||
			(cfg.RoutingMode == "backup" && (st.PrimaryAdapter != cfg.PrimaryAdapter || st.SecondaryAdapter != cfg.SecondaryAdapter))
		info.V6State = st.V6
		info.UptimeSec = int64(time.Since(st.Since).Seconds())
		if len(st.NICs) > 0 {
			info.NICs = st.NICs
		}
		info.DefaultAdapter = "net-merge"
		if info.RoutingMode == "backup" {
			live := Config{RoutingMode: "backup", PrimaryAdapter: st.PrimaryAdapter, SecondaryAdapter: st.SecondaryAdapter, IPv6Mode: cfg.IPv6Mode}
			info.ActiveUplink, info.ActiveAdapter = resolveActiveAdapter(live, info.NICs)
		} else {
			info.ActiveAdapter = "net-merge"
		}
		return info, nil
	}

	return info, nil
}

// SetSystemWide turns system-wide aggregation on or off.
func (c *Controller) SetSystemWide(on bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if !on {
		defer c.closePolicyServerLocked()
		c.stopLocalTunnelLocked()
		if _, ok := state.Read(c.stateDir); ok || platform.InstanceRunning() {
			return c.stopRunnerLocked()
		}
		return nil
	}

	// Turning ON:
	if c.tunOn {
		return nil
	}
	if _, ok := state.Read(c.stateDir); ok {
		return nil
	}

	c.closePolicyServerLocked()
	if err := c.validateRoutingLocked(c.config, nil); err != nil {
		return err
	}
	c.applySchedulerModeLocked()
	_ = embedded.EnsureWintunDLL(c.stateDir)

	if c.config.EngineSource == "builtin" && platform.InstanceRunning() {
		if err := state.SendMarker(c.stateDir, "on"); err != nil {
			return err
		}
		if c.waitForActiveStatus(6 * time.Second) {
			return nil
		}
	}

	// 1. If built-in mode (default) and we have admin/root/CAP_NET_ADMIN privileges, start TUN in-process directly!
	if c.config.EngineSource == "builtin" && platform.IsAdmin() {
		found, err := c.discover()
		if err := updateSchedulerFromDiscovery(c.sched, found, err); err != nil {
			return err
		}
		if !hasTunnelUplink(found, c.balancer.V6Allowed()) {
			return fmt.Errorf("no eligible adapter with an enabled IP family; connect an uplink or review the adapter and IPv6 settings")
		}
		if err := platform.CheckDriver(); err != nil {
			return fmt.Errorf("TUN driver check failed: %w", err)
		}
		t := tun.New(c.balancer)
		mtu := c.config.MTU
		if mtu < 1280 || mtu > 65535 {
			mtu = tun.DefaultMTU
		}
		t.MTU = mtu
		if err := t.On(); err != nil {
			return fmt.Errorf("failed to start built-in net-merge TUN adapter: %w", err)
		}
		c.tunDev = t
		c.tunOn = true
		c.tunSince = time.Now()
		modeDesc := "system-wide (Speed Mode)"
		if c.config.RoutingMode == "backup" {
			modeDesc = "system-wide (Backup Mode)"
		}
		state.Write(c.stateDir, state.Status{
			Version: nativeVersionLabel(), EngineSource: "builtin", RoutingMode: c.config.RoutingMode, MTU: t.MTU,
			PrimaryAdapter: c.config.PrimaryAdapter, SecondaryAdapter: c.config.SecondaryAdapter,
			PID:     os.Getpid(),
			Mode:    modeDesc,
			V6:      c.balancer.V6State(),
			Since:   c.tunSince,
			Updated: time.Now(),
			NICs:    c.sched.Snapshot(),
		})
		return nil
	}

	// 2. Built-in mode without admin privileges, or external binary mode:
	// Spawn the daemon (`run`) and wait for it to write active status.json.
	bin := c.resolve(c.config.EngineSource, c.config.BinaryPath)
	if !bin.IsValid || bin.Path == "" {
		return fmt.Errorf("net-merge binary is not valid: %s", bin.Error)
	}

	logPath := filepath.Join(c.stateDir, "net-merge.log")
	args := []string{
		"run",
		"-state-dir", c.stateDir,
		"-log", logPath,
		"-mtu", fmt.Sprintf("%d", c.config.MTU),
		"-ipv6", c.config.IPv6Mode,
		fmt.Sprintf("-auto-weight=%t", c.config.AutoWeight),
		"-rescan", fmt.Sprintf("%ds", c.config.RescanSec),
	}
	weights := make([]string, 0, len(c.config.Weights))
	for name, weight := range c.config.Weights {
		weights = append(weights, fmt.Sprintf("%s=%g", name, weight))
	}
	sort.Strings(weights)
	for _, weight := range weights {
		args = append(args, "-weight", weight)
	}
	include, err := c.runnerIncludes()
	if err != nil {
		return err
	}
	if include != "" {
		args = append(args, "-include", include)
	}
	if bin.EngineSource == "builtin" {
		args = append(args,
			"-mode", c.config.RoutingMode, "-primary", c.config.PrimaryAdapter, "-secondary", c.config.SecondaryAdapter,
			"-internet-check", c.config.InternetCheck, "-check-dns", strings.Join(c.config.CheckDNS, ","),
			"-scheduling", c.config.Scheduling, "-probe4", strings.Join(c.config.ProbeTargetsV4, ","), "-probe6", strings.Join(c.config.ProbeTargetsV6, ","),
		)
	} else if c.config.RoutingMode == "backup" {
		return fmt.Errorf("this engine supports Speed only; select the NetPilot engine for Backup Failover")
	}
	if runtime.GOOS == "windows" {
		args = append(args, "-hidden")
	}

	state.TakeMarker(c.stateDir, "off")
	_ = state.Prepare(c.stateDir)

	var policy *policyServer
	if !platform.IsAdmin() && bin.EngineSource == "builtin" && c.policy != nil {
		var err error
		policy, err = startPolicyServer(c.policy)
		if err != nil {
			return fmt.Errorf("could not start local application routing. Try running NetPilot as administrator: %w", err)
		}
		defer func() {
			if c.policyServer != policy {
				policy.close()
			}
		}()
		settings := c.config.live()
		settings.Limits = c.sched.Limits()
		if err := settings.validate(); err != nil {
			return err
		}
		policy.setSettings(settings)
		args = append(args, "-policy-socket", policy.socket)
	}

	var launchErr error
	if runtime.GOOS == "windows" && !platform.IsAdmin() && bin.EngineSource == "builtin" {
		// Start only the privileged runner. The desktop still owns the database.
		launchErr = platform.RelaunchElevated(args, true)
	} else if runtime.GOOS == "linux" && !platform.IsAdmin() {
		launchErr = startElevatedLinux(bin.Path, args, bin.EngineSource == "builtin")
	} else {
		cmd := exec.Command(bin.Path, args...)
		execx.PrepareCommand(cmd)
		launchErr = cmd.Start()
		if launchErr == nil {
			go cmd.Wait()
		}
	}

	if launchErr != nil {
		return fmt.Errorf("failed to launch net-merge engine: %w", launchErr)
	}

	if c.waitForActiveStatus(12 * time.Second) {
		if st, ok := state.Read(c.stateDir); ok {
			if policy != nil && (st.EngineSource != "builtin" || !st.SystemAppRules) {
				return fmt.Errorf("the running engine has no connection to NetPilot's application rules")
			}
			c.launchedPID, c.launched = st.PID, bin
			c.launchedConfig = c.config.Clone()
			c.launchedSince = st.Since
			c.policyServer = policy
			return nil
		}
	}

	if logBytes, err := os.ReadFile(logPath); err == nil && len(logBytes) > 0 {
		lines := strings.TrimSpace(string(logBytes))
		if len(lines) > 300 {
			lines = lines[len(lines)-300:]
		}
		return fmt.Errorf("net-merge engine did not become active: %s", lines)
	}
	return fmt.Errorf("net-merge engine did not start within timeout (check admin/UAC permissions or adapter connectivity)")
}

func hasTunnelUplink(adapters []nics.Nic, allowIPv6 bool) bool {
	for _, adapter := range adapters {
		if adapter.IP != nil || (allowIPv6 && adapter.IP6 != nil) {
			return true
		}
	}
	return false
}

func (c *Controller) stopLocalTunnelLocked() {
	if c.tunDev != nil {
		c.tunDev.Close()
		c.tunDev = nil
	}
	if c.tunOn {
		c.tunOn = false
		state.Clear(c.stateDir)
	}
}

func (c *Controller) closePolicyServerLocked() {
	if c.policyServer != nil {
		c.policyServer.close()
		c.policyServer = nil
	}
}

func (c *Controller) stopRunnerLocked() error {
	if err := state.SendMarker(c.stateDir, "off"); err != nil {
		return err
	}
	// Wait for a helper or upstream engine we started to restore routes.
	// Independent engines process stop requests asynchronously.
	deadline := time.Now().Add(6 * time.Second)
	for {
		current, ok := state.Read(c.stateDir)
		if !ok || !c.ownsRunner(current) {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("the running tunnel did not confirm it stopped")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// Close stops monitoring and shuts down forwarding owned by this controller.
func (c *Controller) Close() error {
	c.stopMonitor.Do(func() { close(c.stopCh) })
	return c.StopOwned()
}

// StopOwned shuts down forwarding started by this desktop instance.
func (c *Controller) StopOwned() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	defer c.closePolicyServerLocked()
	socksErr := c.stopSocks5Locked()
	c.stopLocalTunnelLocked()
	if st, ok := state.Read(c.stateDir); ok && c.ownsRunner(st) {
		if err := c.stopRunnerLocked(); err != nil {
			return err
		}
	}
	return socksErr
}

func (c *Controller) waitForActiveStatus(timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if _, ok := state.Read(c.stateDir); ok {
			return true
		}
		time.Sleep(150 * time.Millisecond)
	}
	return false
}

// SetAutostart enables or disables launch at sign-in.
func (c *Controller) SetAutostart(enabled bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if err := platform.SetDesktopAutostart(enabled); err != nil {
		return err
	}
	c.config.Autostart = enabled
	c.cachedAuto = enabled
	c.lastAutoAt = time.Now()
	_ = c.saveConfigLocked()
	return nil
}

// SetLimit sets the maximum bandwidth in Mbit/s for a specific network adapter.
func (c *Controller) SetLimit(adapter string, mbps float64) error {
	if strings.TrimSpace(adapter) == "" {
		return fmt.Errorf("select an adapter for the speed cap")
	}
	if err := engine.CheckLimit(mbps); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	lims, err := state.LoadLimits(c.limitsDir)
	if err != nil {
		return err
	}
	if mbps <= 0 {
		delete(lims, adapter)
	} else {
		lims[adapter] = mbps
	}
	settings := c.config.live()
	settings.Limits = lims
	if err := settings.validate(); err != nil {
		return err
	}
	if err := state.SaveLimits(c.limitsDir, lims); err != nil {
		return err
	}
	if c.sched != nil {
		c.sched.SetLimit(adapter, mbps)
	}

	if c.policyServer != nil {
		c.applySchedulerModeLocked()
	} else if !c.tunOn {
		if _, active := state.Read(c.stateDir); active {
			return state.SendLimit(c.stateDir, state.LimitRequest{Adapter: adapter, Mbps: mbps})
		}
	}
	return nil
}

// SetQuotaLimits applies temporary caps and publishes them to a separately running NetPilot engine.
func (c *Controller) SetQuotaLimits(limits map[string]float64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sched.SetQuotaLimits(limits)
	return state.SaveQuotaLease(c.stateDir, limits)
}

// CleanupStale removes any leftover routes, gateway rules, or orphaned TUN devices.
func (c *Controller) CleanupStale() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.tunOn {
		if _, running := state.Read(c.stateDir); running {
			return fmt.Errorf("stop the running Net-Merge engine before cleaning up routes")
		}
	}
	c.stopLocalTunnelLocked()
	state.Clear(c.stateDir)
	tun.CleanupStale()
	return nil
}

// StartSocks5 initializes the in-process SOCKS5 proxy balancer.
func (c *Controller) StartSocks5(listenAddr string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.socksRunning {
		return nil
	}
	if c.config.EngineSource != "builtin" {
		return fmt.Errorf("the in-app SOCKS proxy requires the NetPilot engine; switch engines in Settings first")
	}

	if listenAddr == "" {
		listenAddr = c.config.SocksAddress
		if listenAddr == "" {
			listenAddr = "127.0.0.1:1080"
		}
	}

	address, err := parseSocksAddress(listenAddr)
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp4", address)
	if err != nil {
		return fmt.Errorf("failed to bind SOCKS5 listener on %s: %w", listenAddr, err)
	}

	previous := c.config.SocksAddress
	c.config.SocksAddress = address
	if err := c.saveConfigLocked(); err != nil {
		c.config.SocksAddress = previous
		_ = ln.Close()
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	c.socksLn = ln
	c.socksCancel = cancel
	c.socksRunning = true
	c.socksAddr = ln.Addr().String()
	go func() { _ = engine.ServeSocks5Context(ctx, ln, c.balancer) }()

	return nil
}

// StopSocks5 stops the running SOCKS5 proxy listener.
func (c *Controller) StopSocks5() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.stopSocks5Locked()
}

func (c *Controller) stopSocks5Locked() error {
	if !c.socksRunning || c.socksLn == nil {
		return nil
	}

	err := c.socksLn.Close()
	c.socksCancel()
	c.socksLn = nil
	c.socksCancel = nil
	c.socksRunning = false
	c.socksAddr = c.config.SocksAddress
	return err
}

// SetIPv6Mode updates the IPv6 balancing policy ("auto", "on", "off") immediately.
func (c *Controller) SetIPv6Mode(mode string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	cfg := c.config
	cfg.IPv6Mode = mode
	return c.saveRoutingLocked(cfg)
}

// MobileSettings contains the tunnel settings edited together in Mobile.
type MobileSettings struct {
	MTU            int      `json:"mtu"`
	IPv6Mode       string   `json:"ipv6Mode"`
	Scheduling     string   `json:"scheduling"`
	ProbeTargetsV4 []string `json:"probeTargetsV4"`
	ProbeTargetsV6 []string `json:"probeTargetsV6"`
	InternetCheck  string   `json:"internetCheck,omitempty"`
	CheckDNS       []string `json:"checkDns,omitempty"`
}

func (cfg Config) MobileSettings() MobileSettings {
	return MobileSettings{
		MTU: cfg.MTU, IPv6Mode: cfg.IPv6Mode, Scheduling: cfg.Scheduling,
		ProbeTargetsV4: cfg.ProbeTargetsV4, ProbeTargetsV6: cfg.ProbeTargetsV6,
		InternetCheck: cfg.InternetCheck, CheckDNS: cfg.CheckDNS,
	}
}

func DefaultMobileSettings() MobileSettings {
	return MobileSettings{MTU: tun.DefaultMTU, IPv6Mode: "auto", Scheduling: "balanced"}
}

// SaveMobileSettings updates the fields in the Mobile form as one config write.
func (c *Controller) SaveMobileSettings(settings MobileSettings) (MobileSettings, error) {
	return c.SaveMobileSettingsIfCurrent(settings, nil)
}

func (m MobileSettings) Equal(other MobileSettings) bool {
	return m.MTU == other.MTU && m.IPv6Mode == other.IPv6Mode && m.Scheduling == other.Scheduling &&
		m.InternetCheck == other.InternetCheck && slices.Equal(m.CheckDNS, other.CheckDNS) &&
		slices.Equal(m.ProbeTargetsV4, other.ProbeTargetsV4) && slices.Equal(m.ProbeTargetsV6, other.ProbeTargetsV6)
}

// SaveMobileSettingsIfCurrent protects a Mobile draft if another view or
// a profile updated the same fields while it was open.
func (c *Controller) SaveMobileSettingsIfCurrent(settings MobileSettings, expected *MobileSettings) (MobileSettings, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	cfg := c.config
	previous := cfg.Clone().MobileSettings()
	if expected != nil && !previous.Equal(*expected) {
		return previous, fmt.Errorf("tunnel settings changed while editing. Review the new values before applying")
	}
	cfg.MTU, cfg.IPv6Mode, cfg.Scheduling = settings.MTU, settings.IPv6Mode, settings.Scheduling
	cfg.ProbeTargetsV4, cfg.ProbeTargetsV6 = settings.ProbeTargetsV4, settings.ProbeTargetsV6
	cfg.InternetCheck, cfg.CheckDNS = settings.InternetCheck, settings.CheckDNS
	return previous, c.saveRoutingLocked(cfg)
}

// SetMobileTunnelSettings updates only the settings shared with Mobile presets.
func (c *Controller) SetMobileTunnelSettings(mtu int, ipv6 string) (Config, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	cfg := c.config
	cfg.MTU, cfg.IPv6Mode = mtu, ipv6
	previous := c.config.Clone()
	return previous, c.saveRoutingLocked(cfg)
}

func (c *Controller) SetSchedulerSettings(profile string, v4, v6 []string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	cfg := c.config
	cfg.Scheduling, cfg.ProbeTargetsV4, cfg.ProbeTargetsV6 = profile, v4, v6
	return c.saveRoutingLocked(cfg)
}

// TunnelChanges contains only fields edited on the Net-Merge page. A delayed
// save must not restore a stale profile, routing mode or sign-in preference.
type TunnelChanges struct {
	MTU        *int    `json:"mtu"`
	IPv6Mode   *string `json:"ipv6Mode"`
	AutoWeight *bool   `json:"autoWeight"`
}

func (c *Controller) UpdateTunnel(changes TunnelChanges) error {
	if changes.MTU == nil && changes.IPv6Mode == nil && changes.AutoWeight == nil {
		return fmt.Errorf("choose a tunnel setting to change")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	cfg := c.config
	if changes.MTU != nil {
		cfg.MTU = *changes.MTU
	}
	if changes.IPv6Mode != nil {
		cfg.IPv6Mode = *changes.IPv6Mode
	}
	if changes.AutoWeight != nil {
		cfg.AutoWeight = *changes.AutoWeight
	}
	return c.saveRoutingLocked(cfg)
}

// ApplyProfile changes only routing fields, retaining the desktop's current
// engine, listener address, startup and window preferences.
func (c *Controller) ApplyProfile(profile Config) (Config, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	cfg := c.config
	cfg.RoutingMode, cfg.PrimaryAdapter, cfg.SecondaryAdapter = profile.RoutingMode, profile.PrimaryAdapter, profile.SecondaryAdapter
	cfg.MTU, cfg.IPv6Mode, cfg.Scheduling = profile.MTU, profile.IPv6Mode, profile.Scheduling
	cfg.ProbeTargetsV4, cfg.ProbeTargetsV6 = profile.ProbeTargetsV4, profile.ProbeTargetsV6
	cfg.InternetCheck, cfg.CheckDNS = profile.InternetCheck, profile.CheckDNS
	cfg.AutoWeight = profile.AutoWeight
	if err := ValidateConfig(cfg); err != nil {
		return Config{}, err
	}
	if cfg.RoutingMode == "backup" && cfg.EngineSource != "builtin" {
		return Config{}, fmt.Errorf("Backup profiles require the NetPilot engine")
	}
	previous := c.config.Clone()
	return previous, c.saveRoutingLocked(normalizeConfig(cfg))
}

// SaveConfig updates NetPilot's full routing configuration.
func (c *Controller) SaveConfig(cfg Config) error {
	return c.RestoreSettings(&cfg, nil, nil)
}

// BackupSettings reads a coherent snapshot of the manual limits and routing
// settings. Temporary quota throttles never become permanent speed caps.
func (c *Controller) BackupSettings() (Config, map[string]float64, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	limits, err := state.LoadLimits(c.limitsDir)
	return c.config.Clone(), limits, err
}

// CheckRestoreSettings performs the same checks as a restore, without writing
// files or publishing to the scheduler. Recheck under the write lock on commit
// because the selected engine and other speed caps may have changed since review.
func (c *Controller) CheckRestoreSettings(config *Config, limits map[string]float64) error {
	c.mu.RLock()
	defer c.mu.RUnlock()
	_, _, _, err := c.planRestoreLocked(config, limits)
	return err
}

func (c *Controller) planRestoreLocked(config *Config, limits map[string]float64) (Config, map[string]float64, map[string]float64, error) {
	cfg := c.config
	if config != nil {
		cfg = config.Clone()
		if err := ValidateConfig(cfg); err != nil {
			return cfg, nil, nil, err
		}
		cfg.EngineSource, cfg.BinaryPath, cfg.Autostart = c.config.EngineSource, c.config.BinaryPath, c.config.Autostart
		if cfg.RoutingMode == "backup" && cfg.EngineSource != "builtin" {
			return cfg, nil, nil, fmt.Errorf("Backup Failover requires the NetPilot engine. Switch engines in Settings first")
		}
		cfg = normalizeConfig(cfg)
	}
	var prior, next map[string]float64
	if len(limits) > 0 {
		var err error
		prior, err = state.LoadLimits(c.limitsDir)
		if err != nil {
			return cfg, nil, nil, err
		}
		next = maps.Clone(prior)
		maps.Copy(next, limits)
	}
	if err := c.validateRoutingLocked(cfg, next); err != nil {
		return cfg, nil, nil, err
	}
	return cfg, prior, next, nil
}

// RestoreSettings coordinates the desktop's settings files with the SQLite
// transaction. The callback must only write the database, without reentering
// this controller. Publish the new scheduler settings after all writes succeed.
func (c *Controller) RestoreSettings(config *Config, limits map[string]float64, commit func() error) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	cfg, prior, next, err := c.planRestoreLocked(config, limits)
	if err != nil {
		return err
	}
	previous := c.config
	if config != nil {
		c.config = cfg
		if err := c.saveConfigLocked(); err != nil {
			c.config = previous
			return err
		}
	}
	rollback := func(cause error) error {
		if config != nil {
			c.config = previous
			cause = errors.Join(cause, c.saveConfigLocked())
		}
		return cause
	}
	if next != nil {
		if err := state.SaveLimits(c.limitsDir, next); err != nil {
			return rollback(err)
		}
	}
	if commit != nil {
		if err := commit(); err != nil {
			if prior != nil {
				err = errors.Join(err, state.SaveLimits(c.limitsDir, prior))
			}
			return rollback(err)
		}
	}
	if next != nil {
		c.sched.SetLimits(next)
	}
	if !c.socksRunning {
		c.socksAddr = cfg.SocksAddress
	}
	c.applySchedulerModeLocked()
	return nil
}

func (c *Controller) validateRoutingLocked(cfg Config, limits map[string]float64) error {
	settings := cfg.live()
	if limits == nil && c.sched != nil {
		limits = c.sched.Limits()
	}
	settings.Limits = limits
	return settings.validate()
}

// Only update live forwarding after the complete configuration is durable.
func (c *Controller) saveRoutingLocked(cfg Config) error {
	if cfg.MTU < 1280 || cfg.MTU > 65535 {
		return fmt.Errorf("set an MTU between 1280 and 65535")
	}
	if cfg.RoutingMode == "backup" && cfg.EngineSource != "builtin" {
		return fmt.Errorf("Backup Failover requires the NetPilot engine. Switch engines in Settings first")
	}
	if err := c.validateRoutingLocked(cfg, nil); err != nil {
		return err
	}
	previous := c.config
	c.config = cfg.Clone()
	if err := c.saveConfigLocked(); err != nil {
		c.config = previous
		return err
	}
	if !c.socksRunning {
		c.socksAddr = cfg.SocksAddress
	}
	c.applySchedulerModeLocked()
	return nil
}

// GetConfig returns a copy of the net-merge configuration.
func (c *Controller) GetConfig() Config {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.config.Clone()
}

func (c *Controller) saveConfigLocked() error {
	if c.configFile == "" {
		return fmt.Errorf("could not locate the NetPilot user settings folder")
	}
	b, err := json.MarshalIndent(c.config, "", "  ")
	if err != nil {
		return err
	}
	return settingsfile.Write(c.configFile, b)
}
