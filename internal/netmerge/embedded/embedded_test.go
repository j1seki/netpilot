package embedded

import (
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"testing/fstest"
)

func TestInstallRecoversFromChangedCache(t *testing.T) {
	dir := t.TempDir()
	const name = "net-merge"
	src := fstest.MapFS{"bin/" + name: {Data: []byte("verified")}}
	path, err := install(src, dir, name)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o700) {
		t.Fatalf("executable permissions: %v, %v", info, err)
	}
	if err := os.WriteFile(path, []byte("partial"), 0o600); err != nil {
		t.Fatal(err)
	}
	var group sync.WaitGroup
	for range 6 {
		group.Go(func() {
			got, err := install(src, dir, name)
			if err != nil || path != got {
				t.Errorf("install returned %q, %v", got, err)
				return
			}
			if data, err := os.ReadFile(got); err != nil || string(data) != "verified" {
				t.Errorf("contents %q, %v", data, err)
			}
		})
	}
	group.Wait()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err := install(src, dir, name); err != nil {
		t.Fatalf("restore missing file: %v", err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Fatalf("unexpected files after install: %v, %v", entries, err)
	}
}

func TestInstallReplacesSymlinkWithoutTouchingTarget(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "other")
	if err := os.WriteFile(target, []byte("preserve"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(dir, "net-merge")); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("Windows symlink creation unavailable: %v", err)
		}
		t.Fatal(err)
	}
	src := fstest.MapFS{"bin/net-merge": {Data: []byte("updated")}}
	if _, err := install(src, dir, "net-merge"); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(target); err != nil || string(got) != "preserve" {
		t.Fatalf("symlink target changed: %q, %v", got, err)
	}
}
