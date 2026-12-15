package diagnostics

import (
	"bytes"
	"testing"

	"netpilot/internal/capability"
	"netpilot/internal/db"
	"netpilot/internal/logger"
	"netpilot/internal/mode"
)

func TestRedactedBundleKeepsDiagnosticsPrivateAcrossPlatforms(t *testing.T) {
	t.Setenv("USER", "")
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	for _, r := range []db.RuleRecord{
		{ID: "sensitive-id", AppName: "sensitive-client", AppPath: `C:\Users\sensitive-name\client.exe`,
			DomainPattern: "*.sensitive.example", CustomDNS: "[fd00::12]:53", PreferredInterface: "sensitive-wifi", FallbackInterface: "sensitive-tether", Priority: 50},
		{ID: "other-id", AppPath: "/Users/sensitive-name/tool", PreferredInterface: "sensitive-tether", Priority: 10},
	} {
		if err := database.SaveRule(r); err != nil {
			t.Fatal(err)
		}
	}
	logs := logger.NewRingLogger(5)
	logs.Log(logger.LogEntry{
		Component: "RulesEngine", OperationName: "SaveRule", Level: logger.LevelError, ErrorCategory: "ValidationError",
		Message: "sensitive-client on 10.1.2.3", ErrorMessage: "lookup sensitive.example", RecoveryAction: "remove sensitive-name",
		Metadata: map[string]any{"nested": map[string]string{"path": "/sensitive-metadata"}},
	})
	g := NewGenerator(capability.NewDetector(), mode.NewController(capability.Report{}), logs, database)
	bundle := g.Generate(true)
	if len(bundle.ActiveRules) != 2 || bundle.ActiveRules[0].FallbackInterface != bundle.ActiveRules[1].PreferredInterface ||
		bundle.ActiveRules[0].PreferredInterface == bundle.ActiveRules[0].FallbackInterface || bundle.ActiveRules[1].FallbackInterface != "" ||
		bundle.ActiveRules[0].Priority != 50 || bundle.ActiveRules[1].AppName != "" {
		t.Fatalf("lost policy structure: %+v", bundle.ActiveRules)
	}
	data, err := g.ToJSON(true)
	if err != nil {
		t.Fatal(err)
	}
	for _, out := range [][]byte{data, logs.ExportJSONL(true)} {
		for _, secret := range []string{"sensitive-", "sensitive.example", "10.1.2.3", "fd00::12", "other-id"} {
			if bytes.Contains(out, []byte(secret)) {
				t.Fatalf("private value %q in strict export", secret)
			}
		}
		if !bytes.Contains(out, []byte("ValidationError")) {
			t.Fatal("missing failure category")
		}
	}
	full, err := g.ToJSON(false)
	if err != nil || !bytes.Contains(full, []byte("sensitive-metadata")) || !bytes.Contains(full, []byte("sensitive-client")) {
		t.Fatal("strict export changed the local data")
	}
}
