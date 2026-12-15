package netmerge

import (
	"errors"
	"net"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"netpilot/internal/engine"
	"netpilot/internal/nics"
	"netpilot/internal/state"
)

func TestSettingsSyncAndModeConfirmation(t *testing.T) {
	dir := t.TempDir()
	c := NewController(dir)
	defer c.Close()
	server, err := startPolicyServer(&bridgeTestResolver{})
	if err != nil {
		t.Fatal(err)
	}
	client, err := OpenPolicyClient(server.socket)
	if err != nil {
		server.close()
		t.Fatal(err)
	}
	st := state.Status{EngineSource: "builtin", PID: 42, Since: time.Now(), Updated: time.Now(), SystemAppRules: true, RoutingMode: "speed"}
	c.mu.Lock()
	c.launchedSince, c.launchedPID = st.Since, st.PID
	c.launched = BinaryInfo{EngineSource: "builtin"}
	c.launchedConfig = c.config.Clone()
	c.policyServer = server
	c.applySchedulerModeLocked()
	c.mu.Unlock()
	state.Write(dir, st)
	defer state.Clear(dir)
	b := engine.NewBalancer(engine.NewScheduler([]nics.Nic{
		{Name: "cable", IP: net.ParseIP("192.0.2.10")},
		{Name: "wifi", IP: net.ParseIP("192.0.2.11")},
	}))
	if err := client.SyncSettings(b); err != nil {
		t.Fatal(err)
	}
	established := b.S.Acquire(nil)
	defer b.S.Release(established)
	primary, secondary := "wifi", "cable"
	if established.Name == primary {
		primary, secondary = secondary, primary
	}
	if err := c.SetRoutingMode("backup", primary, secondary); err != nil {
		t.Fatal(err)
	}
	if err := c.SetSchedulerSettings("low-latency", []string{"192.0.2.5"}, nil); err != nil {
		t.Fatal(err)
	}
	mobile := c.GetConfig().MobileSettings()
	mobile.InternetCheck = engine.CheckCustomDNS
	mobile.CheckDNS = []string{"192.0.2.1:5353"}
	if _, err := c.SaveMobileSettings(mobile); err != nil {
		t.Fatal(err)
	}
	mobile.CheckDNS[0] = "changed"
	if err := c.SetIPv6Mode("off"); err != nil {
		t.Fatal(err)
	}
	if info, _ := c.GetStatus(); !info.ModeChangePending || info.RestartForMode || info.RoutingMode != "speed" || !info.SystemAppRules {
		t.Fatalf("reported a change before confirmation or requested a restart: %+v", info)
	}
	if err := client.SyncSettings(b); err != nil {
		t.Fatal(err)
	}
	if check := b.S.InternetCheck(); check.Mode != engine.CheckCustomDNS || len(check.DNS) != 1 || check.DNS[0].String() != "192.0.2.1:5353" {
		t.Fatalf("helper check: %+v", check)
	}
	active := b.S.Acquire(nil)
	defer b.S.Release(active)
	if b.V6Mode() != engine.V6Off || !b.S.LatencyAware() || active.Name != primary || established.Name != secondary || established == active {
		t.Fatalf("helper routed old/new flows %s/%s, ipv6=%v low latency=%v", established.Name, active.Name, b.V6Mode(), b.S.LatencyAware())
	}
	st.PrimaryAdapter, st.SecondaryAdapter, st.RoutingMode, st.NICs = primary, secondary, "backup", b.S.Snapshot()
	state.Write(dir, st)
	if info, _ := c.GetStatus(); info.ModeChangePending || info.RestartForMode || info.ActiveUplink != primary || info.ActiveAdapter != primary+" (Primary)" {
		t.Fatalf("ignored updated helper status: %+v", info)
	}
	st.Since = st.Since.Add(-time.Minute)
	state.Write(dir, st)
	if err := c.SwitchMode("speed"); err != nil {
		t.Fatal(err)
	}
	if info, _ := c.GetStatus(); !info.ModeChangePending || !info.RestartForMode || info.SystemAppRules || info.RoutingMode != "backup" {
		t.Fatalf("assumed control of an independent runner: %+v", info)
	}
	if err := c.SwitchMode("backup"); err != nil {
		t.Fatal(err)
	}
	if cfg := c.GetConfig(); cfg.PrimaryAdapter != primary || cfg.SecondaryAdapter != secondary {
		t.Fatal("tray switch lost adapter order")
	}
}

func TestProfileAndPartialSavesAreIsolated(t *testing.T) {
	dir := t.TempDir()
	c := NewController(dir)
	defer c.Close()
	cfg := c.GetConfig()
	cfg.ProbeTargetsV4 = []string{"198.51.100.100"}
	cfg.Weights = map[string]float64{"first": 2}
	cfg.SocksAddress = "127.0.0.1:19090"
	if err := c.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	cfg.ProbeTargetsV4[0] = "changed"
	cfg.Weights["first"] = 0
	status, err := c.GetStatus()
	if err != nil || status.SocksAddress != "127.0.0.1:19090" {
		t.Fatalf("old proxy address: %+v, %v", status, err)
	}
	status.Config.ProbeTargetsV4[0] = "also changed"
	status.Config.Weights["first"] = -1
	if err := c.SetRoutingMode("backup", "first", "second"); err != nil {
		t.Fatal(err)
	}
	if err := c.SetCloseAction("close"); err != nil {
		t.Fatal(err)
	}
	mtu := 1410
	if err := c.UpdateTunnel(TunnelChanges{MTU: &mtu}); err != nil {
		t.Fatal(err)
	}
	got := c.GetConfig()
	if got.MTU != mtu || got.RoutingMode != "backup" || got.PrimaryAdapter != "first" || got.CloseAction != "close" || got.Weights["first"] != 2 || got.ProbeTargetsV4[0] != "198.51.100.100" {
		t.Fatalf("partial save overwrote other settings: %+v", got)
	}
	c.mu.Lock()
	c.configFile = filepath.Join(c.configFile, "cannot-write")
	c.mu.Unlock()
	if err := c.SetRoutingMode("speed", "a", "b"); err == nil {
		t.Fatal("save to child of regular file succeeded")
	}
	if mode, first, second := c.sched.Mode(); mode != engine.ModeBackup || first != "first" || second != "second" || !reflect.DeepEqual(got, c.GetConfig()) {
		t.Fatalf("failed write changed live settings: %s %q %q", mode, first, second)
	}
}

func TestProbeAndConfigValidation(t *testing.T) {
	for _, cfg := range []Config{
		{ProbeTargetsV4: []string{"[::1]:443"}}, {ProbeTargetsV6: []string{"1.1.1.1"}},
		{ProbeTargetsV6: []string{"[::]:443"}}, {ProbeTargetsV4: []string{"999.999.999.999"}},
		{ProbeTargetsV4: []string{"https://invalid"}}, {ProbeTargetsV4: []string{"server:65536"}},
		{ProbeTargetsV4: []string{"server:0"}}, {ProbeTargetsV4: []string{"foo..bar"}},
		{ProbeTargetsV4: strings.Fields(strings.Repeat("192.0.2.1 ", 4000))},
		{RoutingMode: "backup", PrimaryAdapter: "cell", SecondaryAdapter: "cell"},
		{InternetCheck: "unknown"}, {InternetCheck: engine.CheckCustomDNS}, {InternetCheck: engine.CheckCustomDNS, CheckDNS: []string{"invalid"}}, {CheckDNS: []string{"192.0.2.1"}},
		{RoutingMode: "invalid"}, {IPv6Mode: "invalid"}, {Scheduling: "invalid"}, {MTU: 900},
		{Weights: map[string]float64{"cell": 0}}, {SocksAddress: "0.0.0.0:1080"}, {SocksAddress: "localhost:99999"},
	} {
		if err := ValidateConfig(cfg); err == nil {
			t.Errorf("accepted invalid settings: %.200v", cfg)
		}
	}
	if err := ValidateConfig(Config{ProbeTargetsV4: []string{"1.1.1.1", "router.local:443", "test-one."}, ProbeTargetsV6: []string{"[::1]:80", "2001:db8::1", "[2001:db8::2]"}}); err != nil {
		t.Fatal(err)
	}
}

func TestBackupStatusMatchesSchedulerTiers(t *testing.T) {
	cfg := Config{RoutingMode: "backup", PrimaryAdapter: "phone", SecondaryAdapter: "wifi"}
	slots := []engine.SlotStats{{Name: "phone", State: "checking", Present: true}, {Name: "wifi", State: "up", Present: true}}
	check := func(want string) {
		t.Helper()
		if name, got := resolveActiveAdapter(cfg, slots); got != want || name != "" && !strings.HasPrefix(got, name+" (") {
			t.Fatalf("active = %q, expected %q", got, want)
		}
	}
	check("wifi (Backup Active)")
	slots[0].State = "up"
	check("phone (Primary)")
	slots[0].State = "-"
	check("wifi (Backup Active)")
	slots[1].Present = false
	check("No healthy adapter")
	slots[0].State6 = "up"
	check("phone (Primary)")
	cfg.IPv6Mode = "off"
	check("No healthy adapter")
}

func TestFailedDatabaseRestoreRollsBackFilesAndScheduler(t *testing.T) {
	dir := t.TempDir()
	c := NewController(dir)
	defer c.Close()
	if err := c.SetRoutingMode("backup", "wifi", "cell"); err != nil {
		t.Fatal(err)
	}
	if err := c.SetLimit("cell", 8); err != nil {
		t.Fatal(err)
	}
	cfg := c.GetConfig()
	cfg.RoutingMode = "speed"
	err := c.RestoreSettings(&cfg, map[string]float64{"cell": 4}, func() error { return errors.New("database unavailable") })
	if err == nil {
		t.Fatal("reported a successful restore")
	}
	reopened := NewController(dir)
	defer reopened.Close()
	for _, ctrl := range []*Controller{c, reopened} {
		mode, first, second := ctrl.sched.Mode()
		if mode != engine.ModeBackup || first != "wifi" || second != "cell" || ctrl.sched.Limits()["cell"] != 8 || ctrl.GetConfig().RoutingMode != "backup" {
			t.Fatalf("partial restore: %+v %v", ctrl.GetConfig(), ctrl.sched.Limits())
		}
	}
}

func TestConnectionProfileOnlyChangesRouting(t *testing.T) {
	c := NewController(t.TempDir())
	defer c.Close()
	original := c.GetConfig()
	original.CloseAction = "close"
	original.SocksAddress = "127.0.0.1:19009"
	original.ShowConsole = true
	if err := c.SaveConfig(original); err != nil {
		t.Fatal(err)
	}
	profile := Config{RoutingMode: "backup", PrimaryAdapter: "cell", SecondaryAdapter: "wifi", MTU: 1320,
		IPv6Mode: "off", Scheduling: "low-latency", ProbeTargetsV4: []string{"192.0.2.1"}, Autostart: true,
		EngineSource: "external", BinaryPath: "ignore", SocksAddress: "127.0.0.1:19023", CloseAction: "minimize"}
	before, err := c.ApplyProfile(profile)
	if err != nil || !reflect.DeepEqual(before, original) {
		t.Fatalf("state before profile: %+v, %v", before, err)
	}
	cfg := c.GetConfig()
	if cfg.Autostart || cfg.BinaryPath != "" || cfg.EngineSource != "builtin" || cfg.SocksAddress != original.SocksAddress ||
		cfg.CloseAction != "close" || !cfg.ShowConsole || cfg.MTU != 1320 || !cfg.MobileSettings().Equal(profile.MobileSettings()) {
		t.Fatalf("profile was applied incorrectly: %+v", cfg)
	}
	if mode, p, s := c.sched.Mode(); mode != engine.ModeBackup || p != "cell" || s != "wifi" {
		t.Fatal("scheduler did not receive profile")
	}
	stale := original.MobileSettings()
	if _, err := c.SaveMobileSettingsIfCurrent(stale, &stale); err == nil || !reflect.DeepEqual(cfg, c.GetConfig()) {
		t.Fatal("stale Mobile form overwrote profile")
	}
	actual := cfg.MobileSettings()
	if _, err := c.SaveMobileSettingsIfCurrent(stale, &actual); err != nil {
		t.Fatal(err)
	}
	if c.GetConfig().RoutingMode != "backup" {
		t.Fatal("Mobile save changed routing mode")
	}
}

func TestManualCapsUseEngineRange(t *testing.T) {
	c := NewController(t.TempDir())
	defer c.Close()
	if err := c.SetLimit("cell", 1); err != nil {
		t.Fatal(err)
	}
	for _, rate := range []float64{0.001, engine.QuotaThrottleMbps, 1e7} {
		if err := c.SetLimit("cell", rate); err == nil {
			t.Fatalf("saved invalid manual cap %v", rate)
		}
		if err := c.RestoreSettings(nil, map[string]float64{"cell": rate}, nil); err == nil {
			t.Fatalf("imported invalid manual cap %v", rate)
		}
	}
	if _, limits, err := c.BackupSettings(); err != nil || limits["cell"] != 1 || c.sched.Limits()["cell"] != 1 {
		t.Fatalf("failed save changed prior cap: %v, %v", limits, err)
	}
	if err := c.SetLimit("cell", engine.LimitMinMbps); err != nil {
		t.Fatal(err)
	}
	if err := c.SetLimit("cell", 0); err != nil {
		t.Fatal(err)
	}
}
