package netmerge

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"netpilot/internal/engine"
)

// Running flows retain their adapter. These are the settings the desktop and
// its elevated helper can change without recreating the tunnel or the listener.
type liveSettings struct {
	Limits                                        map[string]float64
	RoutingMode, PrimaryAdapter, SecondaryAdapter string
	IPv6Mode, Scheduling                          string
	AutoWeight                                    bool
	ProbeTargetsV4, ProbeTargetsV6                []string
	InternetCheck                                 string
	CheckDNS                                      []string
}

func (cfg Config) live() liveSettings {
	return liveSettings{
		RoutingMode: cfg.RoutingMode, PrimaryAdapter: cfg.PrimaryAdapter, SecondaryAdapter: cfg.SecondaryAdapter,
		IPv6Mode: cfg.IPv6Mode, Scheduling: cfg.Scheduling, AutoWeight: cfg.AutoWeight && len(cfg.Weights) == 0,
		ProbeTargetsV4: cfg.ProbeTargetsV4, ProbeTargetsV6: cfg.ProbeTargetsV6,
		InternetCheck: cfg.InternetCheck, CheckDNS: cfg.CheckDNS,
	}
}

// Clone returns an independent copy, including maps and probe lists.
func (cfg Config) Clone() Config {
	cfg.ProbeTargetsV4 = slices.Clone(cfg.ProbeTargetsV4)
	cfg.ProbeTargetsV6 = slices.Clone(cfg.ProbeTargetsV6)
	cfg.CheckDNS = slices.Clone(cfg.CheckDNS)
	cfg.Weights = maps.Clone(cfg.Weights)
	return cfg
}

func (l liveSettings) apply(s *engine.Scheduler, b *engine.Balancer) {
	if l.Limits != nil && !maps.Equal(l.Limits, s.Limits()) {
		s.SetLimits(l.Limits)
	}
	s.SetAuto(l.AutoWeight)
	s.SetLatencyAware(l.Scheduling == "low-latency")
	s.SetProbeTargets(l.ProbeTargetsV4, l.ProbeTargetsV6)
	if check, err := engine.ParseInternetCheck(l.InternetCheck, l.CheckDNS); err == nil {
		s.SetInternetCheck(check)
	}
	s.SetMode(engine.RoutingMode(l.RoutingMode), l.PrimaryAdapter, l.SecondaryAdapter)
	if v6, ok := engine.ParseV6Mode(l.IPv6Mode); ok && b != nil {
		b.SetV6Mode(v6)
	}
}

func (l liveSettings) validate() error {
	if l.RoutingMode != "speed" && l.RoutingMode != "backup" {
		return fmt.Errorf("routing mode must be speed or backup")
	}
	if l.RoutingMode == "backup" && l.PrimaryAdapter != "" && l.PrimaryAdapter == l.SecondaryAdapter {
		return fmt.Errorf("choose different primary and backup adapters")
	}
	if _, ok := engine.ParseV6Mode(l.IPv6Mode); !ok {
		return fmt.Errorf("IPv6 mode must be auto, on or off")
	}
	if l.Scheduling != "balanced" && l.Scheduling != "low-latency" {
		return fmt.Errorf("unknown scheduling profile %q", l.Scheduling)
	}
	if _, err := engine.ParseInternetCheck(l.InternetCheck, l.CheckDNS); err != nil {
		return err
	}
	if l.InternetCheck != engine.CheckCustomDNS && len(l.CheckDNS) != 0 {
		return fmt.Errorf("choose Custom DNS to supply servers for the internet check")
	}
	for _, targets := range []struct {
		list []string
		ipv6 bool
	}{{l.ProbeTargetsV4, false}, {l.ProbeTargetsV6, true}} {
		for _, address := range targets.list {
			if !validProbe(strings.TrimSpace(address), targets.ipv6) {
				family := "IPv4"
				if targets.ipv6 {
					family = "IPv6"
				}
				return fmt.Errorf("invalid %s probe %q. Enter a hostname or %s address with an optional port from 1 to 65535", family, address, family)
			}
		}
	}
	for adapter, limit := range l.Limits {
		if strings.TrimSpace(adapter) == "" || limit == 0 || engine.CheckLimit(limit) != nil {
			return fmt.Errorf("invalid speed cap for %q", adapter)
		}
	}
	if data, err := json.Marshal(l); err != nil || len(data) >= policyMessageLimit {
		return fmt.Errorf("the adapter and probe settings are too long. Use fewer probe targets")
	}
	return nil
}

func validProbe(address string, ipv6 bool) bool {
	host := address
	if h, p, err := net.SplitHostPort(address); err == nil {
		port, err := strconv.ParseUint(p, 10, 16)
		if err != nil || port == 0 {
			return false
		}
		host = h
	} else if strings.HasPrefix(address, "[") && strings.HasSuffix(address, "]") {
		host = address[1 : len(address)-1]
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.Is6() == ipv6 && !ip.Is4In6() && !ip.IsUnspecified() && !ip.IsMulticast() && ip.Zone() == "" && (ipv6 || !strings.HasPrefix(address, "["))
	}
	if strings.Contains(address, "[") || len(host) > 254 || strings.Trim(host, "0123456789.") == "" {
		return false
	}
	for _, part := range strings.Split(strings.TrimSuffix(host, "."), ".") {
		if len(part) == 0 || len(part) > 63 || part[0] == '-' || part[len(part)-1] == '-' {
			return false
		}
		for _, r := range part {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-') {
				return false
			}
		}
	}
	return true
}

func parseSocksAddress(addr string) (string, error) {
	host, port, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil {
		return "", fmt.Errorf("invalid SOCKS5 address: %w", err)
	}
	if strings.EqualFold(host, "localhost") {
		host = "127.0.0.1"
	}
	if ip := net.ParseIP(host); ip == nil || ip.To4() == nil || !ip.IsLoopback() || strings.Contains(host, ":") {
		return "", fmt.Errorf("the SOCKS5 proxy requires an IPv4 loopback address such as 127.0.0.1:1080")
	}
	if _, err := strconv.ParseUint(port, 10, 16); err != nil {
		return "", fmt.Errorf("enter a SOCKS5 port from 1 to 65535, or 0 for automatic selection")
	}
	return net.JoinHostPort(host, port), nil
}

// ValidateConfig validates supplied settings before any part of a profile or
// configuration import is saved. Missing fields from older exports use defaults.
func ValidateConfig(cfg Config) error {
	if cfg.MTU != 0 && (cfg.MTU < 1280 || cfg.MTU > 65535) {
		return fmt.Errorf("set an MTU between 1280 and 65535")
	}
	if cfg.RoutingMode != "" && cfg.RoutingMode != "speed" && cfg.RoutingMode != "backup" {
		return fmt.Errorf("routing mode must be speed or backup")
	}
	if cfg.Scheduling != "" && cfg.Scheduling != "balanced" && cfg.Scheduling != "low-latency" {
		return fmt.Errorf("unknown scheduling profile %q", cfg.Scheduling)
	}
	if cfg.CloseAction != "" && cfg.CloseAction != "close" && cfg.CloseAction != "minimize" {
		return fmt.Errorf("invalid close action %q", cfg.CloseAction)
	}
	if cfg.RescanSec < 0 || time.Duration(cfg.RescanSec) > math.MaxInt64/time.Second {
		return fmt.Errorf("invalid rescan interval")
	}
	if cfg.SocksAddress != "" {
		if _, err := parseSocksAddress(cfg.SocksAddress); err != nil {
			return err
		}
	}
	for name, weight := range cfg.Weights {
		if strings.TrimSpace(name) == "" || weight <= 0 || math.IsNaN(weight) || math.IsInf(weight, 0) {
			return fmt.Errorf("provide a positive weight for each adapter")
		}
	}
	cfg.EngineSource = "builtin" // selection is controlled separately
	return normalizeConfig(cfg).live().validate()
}
