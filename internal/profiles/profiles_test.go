package profiles

import (
	"testing"

	"netpilot/internal/netmerge"
)

func TestStoreRoundTrip(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.Save(Profile{Name: "Gaming", NetMerge: netmerge.Config{RoutingMode: "speed"}})
	if err != nil {
		t.Fatal(err)
	}
	if p.ID == "" {
		t.Fatal("save did not assign an id")
	}
	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	got, ok := reopened.Get(p.ID)
	if !ok || got.Name != "Gaming" || got.NetMerge.RoutingMode != "speed" {
		t.Fatalf("round trip = %+v, ok=%v", got, ok)
	}
	if err := reopened.Delete(p.ID); err != nil {
		t.Fatal(err)
	}
	if len(reopened.List()) != 0 {
		t.Fatal("delete did not persist")
	}
}

func TestSaveRequiresName(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Save(Profile{}); err == nil {
		t.Fatal("expected a name error")
	}
}

func TestBuiltinsApplyOnTopOfCurrentConfig(t *testing.T) {
	cur := netmerge.Config{
		RoutingMode: "speed",
		Scheduling:  "low-latency",
		MTU:         1500,
		Weights:     map[string]float64{"eth0": 2},
	}
	var lowLatency Profile
	for _, p := range Builtins(cur) {
		if p.ID == "builtin-low-latency" {
			lowLatency = p
		}
	}
	if lowLatency.Name == "" {
		t.Fatal("low-latency builtin missing")
	}
	if lowLatency.NetMerge.Weights["eth0"] != 2 || lowLatency.NetMerge.MTU != 1500 {
		t.Fatalf("builtin did not preserve current settings: %+v", lowLatency.NetMerge)
	}
}

func TestLegacyProfilesAreCopiedOnFirstChange(t *testing.T) {
	legacy, prefs := t.TempDir(), t.TempDir()
	old, err := Open(legacy)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := old.Save(Profile{Name: "Gaming", NetMerge: netmerge.Config{MTU: 1420, ProbeTargetsV4: []string{"192.0.2.1"}, Weights: map[string]float64{"cell": 3}}})
	if err != nil {
		t.Fatal(err)
	}
	store, err := OpenWithLegacy(prefs, legacy)
	if err != nil {
		t.Fatal(err)
	}
	if len(store.List()) != 1 {
		t.Fatal("missing cached profile")
	}
	for _, userCopy := range []Profile{saved, store.List()[0]} {
		userCopy.NetMerge.ProbeTargetsV4[0] = "invalid"
		userCopy.NetMerge.Weights["cell"] = -1
	}
	got, ok := store.Get(saved.ID)
	if !ok || got.NetMerge.ProbeTargetsV4[0] != "192.0.2.1" || got.NetMerge.Weights["cell"] != 3 {
		t.Fatalf("shared profile data: %+v", got)
	}
	if err := store.Delete(saved.ID); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]int{prefs: 0, legacy: 1} {
		reopened, err := OpenWithLegacy(path, legacy)
		if err != nil || len(reopened.List()) != want {
			t.Fatalf("unexpected profile count at %q: %v", path, err)
		}
	}
}

func TestFailedProfileWriteKeepsCurrentList(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	p, err := store.Save(Profile{Name: "Travel"})
	if err != nil {
		t.Fatal(err)
	}
	store.path += "/cannot-write"
	if err := store.Delete(p.ID); err == nil {
		t.Fatal("delete unexpectedly succeeded")
	}
	p.Name = "Changed"
	if _, err := store.Save(p); err == nil {
		t.Fatal("update unexpectedly succeeded")
	}
	if got, ok := store.Get(p.ID); !ok || got.Name != "Travel" {
		t.Fatalf("loss after failed write: %+v", got)
	}
}

func TestInvalidProfileCannotBeSaved(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Save(Profile{Name: "Invalid", NetMerge: netmerge.Config{MTU: 999}}); err == nil {
		t.Fatal("accepted an invalid MTU")
	}
	if _, err := store.Save(Profile{Name: "Reserved", ID: " builtin-hotspot "}); err == nil {
		t.Fatal("accepted a reserved id")
	}
}
