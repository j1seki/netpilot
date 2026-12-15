package netmerge

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestEmbeddedVersionMatchesVERSIONFile(t *testing.T) {
	b, err := os.ReadFile("VERSION")
	if err != nil {
		t.Fatal(err)
	}
	want := strings.TrimSpace(string(b))
	if want == "" {
		t.Fatal("VERSION is empty")
	}
	synced, err := os.ReadFile("UPSTREAM_VERSION")
	if err != nil {
		t.Fatal(err)
	}
	if source := "v" + strings.TrimPrefix(strings.TrimSpace(string(synced)), "v"); source != want {
		t.Fatalf("upstream source %s and runtime engine %s differ", source, want)
	}
	if got := EmbeddedVersion(); got != want {
		t.Fatalf("EmbeddedVersion() = %q, want %q (VERSION file)", got, want)
	}
}

// TestBinaryResolutionAndValidation tests:
// 1. Validation of the real net-merge binary.
// 2. Resolution when net-merge is located in a different location via CustomPath.
// 3. Resolution when net-merge is located in the same folder as the app.
// 4. Proper error reporting when binary is missing or invalid.
func TestBinaryResolutionAndValidation(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("skipping Unix binary test on Windows")
	}

	// 1. Locate our downloaded net-merge binary for testing
	downloadedBin := os.Getenv("NETPILOT_TEST_ENGINE")
	if downloadedBin == "" {
		t.Skip("set NETPILOT_TEST_ENGINE to the absolute path of a net-merge executable")
	}

	// Test ValidateBinary directly with real binary
	ver, err := ValidateBinary(downloadedBin)
	if err != nil {
		t.Fatalf("ValidateBinary failed on valid binary: %v", err)
	}
	if !strings.Contains(ver, "net-merge") {
		t.Fatalf("expected version output to contain 'net-merge', got %q", ver)
	}
	t.Logf("Validated net-merge version: %s", ver)

	// Test ValidateBinary with a non-existent path
	_, err = ValidateBinary("/path/that/does/not/exist/at/all")
	if err == nil {
		t.Fatalf("expected error for non-existent binary, got nil")
	}

	// Test ValidateBinary with a directory
	tmpDir := t.TempDir()
	_, err = ValidateBinary(tmpDir)
	if err == nil {
		t.Fatalf("expected error when validating directory, got nil")
	}

	// 2. Test Different Location via CustomPath
	customDir := filepath.Join(tmpDir, "custom-location")
	if err := os.MkdirAll(customDir, 0755); err != nil {
		t.Fatal(err)
	}
	customBin := filepath.Join(customDir, "net-merge")

	// Copy real binary to custom location
	content, err := os.ReadFile(downloadedBin)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(customBin, content, 0755); err != nil {
		t.Fatal(err)
	}

	info := ResolveBinary(customBin)
	if !info.IsValid || !info.Exists {
		t.Fatalf("expected custom binary to be valid and exist, got: %+v", info)
	}
	if info.Source != "custom" {
		t.Fatalf("expected source 'custom', got %q", info.Source)
	}
	if info.Path != customBin {
		t.Fatalf("expected path %q, got %q", customBin, info.Path)
	}
	t.Logf("Different location test passed: %+v", info)

	// 3. Test Same Folder Resolution
	// Create a dummy "app directory" containing both dummy netpilot and real net-merge
	sameFolderDir := filepath.Join(tmpDir, "app-folder")
	if err := os.MkdirAll(sameFolderDir, 0755); err != nil {
		t.Fatal(err)
	}
	sameFolderBin := filepath.Join(sameFolderDir, "net-merge")
	if err := os.WriteFile(sameFolderBin, content, 0755); err != nil {
		t.Fatal(err)
	}

	// Test with current working directory or environment simulation
	origWd, _ := os.Getwd()
	defer func() { _ = os.Chdir(origWd) }()
	if err := os.Chdir(sameFolderDir); err != nil {
		t.Fatal(err)
	}

	sameFolderInfo := ResolveBinary("")
	if !sameFolderInfo.IsValid || !sameFolderInfo.Exists {
		t.Fatalf("expected same-folder binary to be valid and exist, got: %+v", sameFolderInfo)
	}
	if sameFolderInfo.Source != "builtin" {
		t.Fatalf("a neighboring executable must not override the NetPilot engine, got %q", sameFolderInfo.Source)
	}
	t.Logf("Same folder test passed: %+v", sameFolderInfo)

	// 4. Test Controller Integration: set custom path, save and reload
	stateDir := filepath.Join(tmpDir, "state")
	ctrl := NewController(stateDir)
	defer ctrl.Close()

	// Initially with no custom path in clean state
	initialInfo := ctrl.GetBinaryInfo()
	t.Logf("Initial controller binary info: %+v", initialInfo)

	// Set custom path to our custom location
	updatedInfo, err := ctrl.SetCustomBinaryPath(customBin)
	if err != nil {
		t.Fatalf("SetCustomBinaryPath failed: %v", err)
	}
	if !updatedInfo.IsValid || updatedInfo.Source != "custom" {
		t.Fatalf("unexpected updatedInfo: %+v", updatedInfo)
	}

	// Recreate controller to ensure persistence
	ctrl2 := NewController(stateDir)
	defer ctrl2.Close()
	loadedInfo := ctrl2.GetBinaryInfo()
	if loadedInfo.CustomPath != customBin || !loadedInfo.IsValid {
		t.Fatalf("reloaded controller lost custom path: %+v", loadedInfo)
	}

	// Reset custom path back to auto-detect
	resetInfo, err := ctrl2.SetCustomBinaryPath("")
	if err != nil {
		t.Fatalf("failed to reset custom path: %v", err)
	}
	if resetInfo.CustomPath != "" {
		t.Fatalf("expected empty custom path after reset, got %q", resetInfo.CustomPath)
	}
	t.Logf("Controller persistence test passed")
}

func TestBuiltinVsExternalEngineModesAndInactiveStandby(t *testing.T) {
	tmpDir := t.TempDir()
	ctrl := NewController(tmpDir)
	defer ctrl.Close()

	// 1. Default engine source is builtin, default close action is minimize, default routing mode is speed
	cfg := ctrl.GetConfig()
	if cfg.EngineSource != "builtin" {
		t.Fatalf("expected default EngineSource='builtin', got %q", cfg.EngineSource)
	}
	if ctrl.GetCloseAction() != "minimize" {
		t.Fatalf("expected default CloseAction='minimize', got %q", ctrl.GetCloseAction())
	}
	if cfg.RoutingMode != "speed" {
		t.Fatalf("expected default RoutingMode='speed', got %q", cfg.RoutingMode)
	}

	// 2. When net-merge is not active, DefaultAdapterName is "System Default"
	if ctrl.IsActive() {
		t.Fatalf("expected controller to start inactive")
	}
	if got := ctrl.DefaultAdapterName(); got != "System Default" {
		t.Fatalf("expected DefaultAdapterName='System Default' when inactive, got %q", got)
	}

	st, err := ctrl.GetStatus()
	if err != nil {
		t.Fatal(err)
	}
	if st.DefaultAdapter != "System Default" {
		t.Fatalf("expected status DefaultAdapter='System Default' when inactive, got %q", st.DefaultAdapter)
	}
	if !st.Binary.IsValid || st.Binary.EngineSource != "builtin" {
		t.Fatalf("expected builtin binary to be valid, got %+v", st.Binary)
	}

	// 3. Test switching to Backup mode
	if err := ctrl.SetRoutingMode("backup", "eth0", "wlan0"); err != nil {
		t.Fatal(err)
	}
	cfg2 := ctrl.GetConfig()
	if cfg2.RoutingMode != "backup" || cfg2.PrimaryAdapter != "eth0" || cfg2.SecondaryAdapter != "wlan0" {
		t.Fatalf("unexpected backup mode config: %+v", cfg2)
	}

	// 4. Test switching CloseAction
	if err := ctrl.SetCloseAction("close"); err != nil {
		t.Fatal(err)
	}
	if ctrl.GetCloseAction() != "close" {
		t.Fatalf("expected CloseAction='close', got %q", ctrl.GetCloseAction())
	}
	_ = ctrl.SetCloseAction("minimize")
	if ctrl.GetCloseAction() != "minimize" {
		t.Fatalf("expected CloseAction='minimize', got %q", ctrl.GetCloseAction())
	}
}
