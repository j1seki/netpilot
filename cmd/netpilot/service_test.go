package main

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"netpilot/internal/capability"
	"netpilot/internal/db"
	"netpilot/internal/logger"
	"netpilot/internal/mode"
	"netpilot/internal/netmerge"
	"netpilot/internal/rules"
)

func TestDryRunBlocksNetworkChanges(t *testing.T) {
	svc, _ := newTestService(t)
	svc.modeCtrl = mode.NewController(capability.Report{})
	if _, err := svc.SetExecutionMode(string(mode.ModeDryRun), false); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ path, body string }{
		{"netmerge/toggle", `{"on":true}`},
		{"netmerge/toggle", `{"on":false}`},
		{"netmerge/socks", `{"action":"start"}`},
		{"netmerge/socks", `{"action":"stop"}`},
		{"netmerge/autostart", `{"enabled":true}`},
		{"netmerge/limit", `{"adapter":"eth0","mbps":1}`},
		{"netmerge/cleanup", `{}`},
		{"ttl/apply", `{"dryRun":false}`},
		{"ttl/restore", `{"dryRun":false}`},
		{"tools/wol", `{}`},
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/"+tc.path, strings.NewReader(tc.body))
		rec := httptest.NewRecorder()
		svc.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "switch to Live Mode") {
			t.Errorf("%s %s returned %d %s", tc.path, tc.body, rec.Code, rec.Body.String())
		}
	}
	req := httptest.NewRequest(http.MethodPost, "/api/ttl/apply", strings.NewReader(`{"dryRun":true}`))
	rec := httptest.NewRecorder()
	svc.ServeHTTP(rec, req)
	if !strings.Contains(rec.Body.String(), "TTL manager not initialized") {
		t.Fatalf("preview did not reach the TTL handler: %s", rec.Body.String())
	}
}

func TestDryRunTransitionRequiresForwardingToStop(t *testing.T) {
	svc, _ := newTestService(t)
	svc.modeCtrl = mode.NewController(capability.Report{})
	svc.netmergeCtrl = netmerge.NewController(t.TempDir())
	t.Cleanup(func() { _ = svc.netmergeCtrl.StopOwned() })
	if err := svc.StartNetMergeSocks("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	if st, err := svc.SetExecutionMode(string(mode.ModeDryRun), false); err == nil || st.CurrentMode != mode.ModeLive {
		t.Fatalf("transition allowed with an active proxy: %+v, %v", st, err)
	}
	if err := svc.StopNetMergeSocks(); err != nil {
		t.Fatal(err)
	}
	if st, err := svc.SetExecutionMode(string(mode.ModeDryRun), false); err != nil || st.CurrentMode != mode.ModeDryRun {
		t.Fatalf("transition with proxy stopped: %+v, %v", st, err)
	}
}

func newTestService(t *testing.T) (*NetPilotService, *db.Database) {
	t.Helper()
	database, err := db.Open(filepath.Join(t.TempDir(), "netpilot.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })

	ruleEngine, err := rules.NewEngine(database)
	if err != nil {
		t.Fatalf("rules.NewEngine: %v", err)
	}
	return &NetPilotService{
		database:   database,
		ringLog:    logger.NewRingLogger(128),
		ruleEngine: ruleEngine,
	}, database
}

func TestConfigBundleRoundTrip(t *testing.T) {
	svc, database := newTestService(t)

	rule := db.RuleRecord{
		ID:                 "rule-1",
		AppName:            "Browser",
		PreferredInterface: "eth0",
		Priority:           20,
		Enabled:            true,
	}
	if err := database.SaveRule(rule); err != nil {
		t.Fatal(err)
	}
	if err := database.SaveAdapterCap(db.AdapterCapRecord{
		InterfaceName: "eth0",
		RxLimitMbps:   50,
		DataQuotaMB:   500,
		DataUsedMB:    123,
		Enabled:       true,
	}); err != nil {
		t.Fatal(err)
	}
	if err := database.SaveAdapterLabel("eth0", "Home Fiber"); err != nil {
		t.Fatal(err)
	}

	bundle, err := svc.ExportConfigBundle()
	if err != nil {
		t.Fatalf("ExportConfigBundle: %v", err)
	}
	if bundle.Schema != ConfigBundleSchema {
		t.Fatalf("schema = %q", bundle.Schema)
	}
	if len(bundle.Rules) != 1 || len(bundle.AdapterCaps) != 1 || len(bundle.AdapterLabels) != 1 {
		t.Fatalf("exported bundle = %+v", bundle)
	}

	// Change everything, then restore from the exported snapshot.
	if err := database.SaveAdapterLabel("eth0", "Changed"); err != nil {
		t.Fatal(err)
	}
	if err := database.SaveAdapterCap(db.AdapterCapRecord{
		InterfaceName: "eth0",
		RxLimitMbps:   1,
		DataUsedMB:    0,
		Enabled:       true,
	}); err != nil {
		t.Fatal(err)
	}

	result, err := svc.ImportConfigBundle(bundle)
	if err != nil {
		t.Fatalf("ImportConfigBundle: %v", err)
	}
	if result.RulesImported != 1 || result.AdapterCapsImported != 1 || result.LabelsImported != 1 {
		t.Fatalf("import result = %+v", result)
	}

	labels, _ := database.ListAdapterLabels()
	if len(labels) != 1 || labels[0].Label != "Home Fiber" {
		t.Fatalf("label not restored: %+v", labels)
	}
	caps, _ := database.GetAdapterCaps()
	if len(caps) != 1 || caps[0].RxLimitMbps != 50 || caps[0].DataUsedMB != 123 {
		t.Fatalf("cap not restored: %+v", caps)
	}
	rules, _ := database.ListRules()
	if len(rules) != 1 || rules[0].ID != "rule-1" {
		t.Fatalf("rule not restored: %+v", rules)
	}
}

func TestImportConfigBundleRejectsInvalidWithoutWriting(t *testing.T) {
	svc, database := newTestService(t)

	bundle := ConfigBundle{
		Schema: ConfigBundleSchema, Version: 1,
		Rules: []db.RuleRecord{{
			ID:      "bad-rule",
			AppName: "Browser",
			// PreferredInterface intentionally empty.
		}},
		AdapterCaps: []db.AdapterCapRecord{{InterfaceName: "eth0", RxLimitMbps: 10}},
	}
	if _, err := svc.ImportConfigBundle(bundle); err == nil {
		t.Fatal("invalid rule was accepted")
	}
	rules, _ := database.ListRules()
	if len(rules) != 0 {
		t.Fatalf("invalid import wrote rules: %+v", rules)
	}
	caps, _ := database.GetAdapterCaps()
	if len(caps) != 0 {
		t.Fatalf("invalid import wrote caps: %+v", caps)
	}

	bundle = ConfigBundle{Schema: "someone-else/v9"}
	if _, err := svc.ImportConfigBundle(bundle); err == nil {
		t.Fatal("unknown schema was accepted")
	}
}

func TestResetDataUsageService(t *testing.T) {
	svc, database := newTestService(t)
	if err := database.SaveAdapterCap(db.AdapterCapRecord{
		InterfaceName: "eth0",
		DataUsedMB:    99,
		Enabled:       true,
	}); err != nil {
		t.Fatal(err)
	}

	res, err := svc.ResetDataUsage("adapter", "eth0")
	if err != nil {
		t.Fatalf("ResetDataUsage: %v", err)
	}
	if res.AdapterCounters != 1 {
		t.Fatalf("reset result = %+v", res)
	}
	caps, _ := database.GetAdapterCaps()
	if len(caps) != 1 || caps[0].DataUsedMB != 0 {
		t.Fatalf("counter not cleared: %+v", caps)
	}
}

func TestPortableLimitsAndInvalidImportIsAllOrNothing(t *testing.T) {
	svc, database := newTestService(t)
	ctrl := netmerge.NewController(t.TempDir())
	defer ctrl.Close()
	svc.netmergeCtrl = ctrl
	if err := ctrl.SetLimit("phone", 3.5); err != nil {
		t.Fatal(err)
	}
	if err := ctrl.SetQuotaLimits(map[string]float64{"phone": 0.01}); err != nil {
		t.Fatal(err)
	}
	bundle, err := svc.ExportConfigBundle()
	if err != nil || bundle.SpeedLimits["phone"] != 3.5 {
		t.Fatalf("manual caps missing from export: %+v, %v", bundle, err)
	}
	bundle.Rules = []db.RuleRecord{{ID: " policy ", AppName: " sample  ", PreferredInterface: " phone ", Enabled: true}}
	bundle.NetMerge.MTU = 1450
	bundle.SpeedLimits["phone"] = 1
	original := ctrl.GetConfig()
	for _, fail := range []func(*ConfigBundle){
		func(b *ConfigBundle) { b.Version = 2 },
		func(b *ConfigBundle) { cfg := *b.NetMerge; cfg.MTU = -1; b.NetMerge = &cfg },
		func(b *ConfigBundle) { cfg := *b.NetMerge; cfg.SocksAddress = "0.0.0.0:1080"; b.NetMerge = &cfg },
		func(b *ConfigBundle) {
			cfg := *b.NetMerge
			cfg.ProbeTargetsV4 = []string{"broken:port"}
			b.NetMerge = &cfg
		},
		func(b *ConfigBundle) {
			b.Rules = append(b.Rules, db.RuleRecord{ID: "policy", AppName: "other", PreferredInterface: "wifi"})
		},
		func(b *ConfigBundle) { b.SpeedLimits = map[string]float64{"phone": -1} },
	} {
		bad := bundle
		fail(&bad)
		if _, err := svc.previewConfigBundle(bad); err == nil {
			t.Fatalf("bad preview succeeded: %+v", bad)
		}
		if _, err := svc.ImportConfigBundle(bad); err == nil {
			t.Fatalf("bad import succeeded: %+v", bad)
		}
		rules, err := database.ListRules()
		if err != nil || len(rules) != 0 {
			t.Fatalf("bad import wrote rules: %+v, %v", rules, err)
		}
		got, limits, err := ctrl.BackupSettings()
		if err != nil || got.MTU != original.MTU || limits["phone"] != 3.5 {
			t.Fatalf("bad import wrote settings: %+v %v %v", got, limits, err)
		}
	}
	review, err := svc.previewConfigBundle(bundle)
	if err != nil || review.Rules[0].ID != "policy" || review.NetMerge.MTU != 1450 || review.SpeedLimits["phone"] != 1 {
		t.Fatalf("invalid preview: %+v, %v", review, err)
	}
	before, err := svc.ExportConfigBundle()
	if err != nil || before.NetMerge.MTU != original.MTU || before.SpeedLimits["phone"] != 3.5 || len(before.Rules) != 0 {
		t.Fatalf("preview changed the saved configuration: %+v, %v", before, err)
	}
	if _, err := svc.ImportConfigBundle(review); err != nil {
		t.Fatal(err)
	}
	exported, err := svc.ExportConfigBundle()
	if err != nil || exported.NetMerge.MTU != 1450 || exported.SpeedLimits["phone"] != 1 || len(exported.Rules) != 1 || exported.Rules[0].ID != "policy" || exported.Rules[0].AppName != "sample" || exported.Rules[0].PreferredInterface != "phone" {
		t.Fatalf("incorrect restore: %+v, %v", exported, err)
	}
}

func TestRuleResetOnlyRestoresTheSelectedRoute(t *testing.T) {
	svc, database := newTestService(t)
	for _, id := range []string{"player", "browser"} {
		if err := database.SaveRule(db.RuleRecord{ID: id, AppName: id, Enabled: true, PreferredInterface: "eth0", DataQuotaMB: 1}); err != nil {
			t.Fatal(err)
		}
	}
	if err := svc.ruleEngine.Reload(); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"player", "browser"} {
		svc.ruleEngine.RecordRuleUsage(id, 1<<20, 0)
		if !svc.ruleEngine.Evaluate(id, "", "", "").QuotaExceeded {
			t.Fatal("expected quota block", id)
		}
	}
	request := func(method, body string, want int) {
		t.Helper()
		rec := httptest.NewRecorder()
		svc.ServeHTTP(rec, httptest.NewRequest(method, "/api/rules/reset-usage", strings.NewReader(body)))
		if rec.Code != want {
			t.Fatalf("got %d, expected %d: %s", rec.Code, want, rec.Body.String())
		}
	}
	request(http.MethodGet, "", 405)
	request(http.MethodPost, `{}`, 400)
	request(http.MethodPost, `{"id":"missing"}`, 400)
	request(http.MethodPost, `{"id":"player"}`, 200)
	for i := 0; i < 2; i++ {
		if d := svc.ruleEngine.Evaluate("player", "", "", ""); d.Blocked || d.DataUsedMB != 0 || d.SelectedInterface != "eth0" {
			t.Fatalf("route did not reopen: %+v", d)
		}
		if d := svc.ruleEngine.Evaluate("browser", "", "", ""); !d.QuotaExceeded || d.DataUsedMB != 1 {
			t.Fatalf("other rule changed: %+v", d)
		}
		if err := svc.ruleEngine.Reload(); err != nil {
			t.Fatal(err)
		}
	}
}
