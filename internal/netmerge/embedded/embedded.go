package embedded

import (
	"bytes"
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"netpilot/internal/netmerge/releases"
	"netpilot/internal/settingsfile"
)

//go:embed bin/*
var binFS embed.FS

func ReleaseTag() string {
	b, _ := binFS.ReadFile("bin/release.tag")
	parts := strings.Fields(string(b))
	arch := runtime.GOARCH
	if runtime.GOOS == "darwin" {
		arch = "universal"
	}
	if len(parts) != 2 || !releases.ValidTag(parts[0]) || parts[1] != runtime.GOOS+"/"+arch {
		return ""
	}
	return parts[0]
}

func ReleaseCLI(dir string) (string, error) {
	tag := ReleaseTag()
	if tag == "" {
		return "", fmt.Errorf("no bundled release for this platform")
	}
	dst := filepath.Join(dir, "bundled-"+tag)
	if err := os.MkdirAll(dst, 0o700); err != nil {
		return "", err
	}
	if runtime.GOOS == "windows" {
		if _, err := install(binFS, dst, "wintun.dll"); err != nil {
			return "", fmt.Errorf("extract bundled Wintun: %w", err)
		}
	}
	return install(binFS, dst, releases.CLIName(runtime.GOOS))
}

// ExtractBinaries writes any embedded net-merge and net-merge-tray (plus wintun.dll on Windows)
// binaries to stateDir/bin if present in the embedded filesystem, returning their paths.
// On Windows, if wintun.dll is embedded, it is also extracted beside the current executable
// so WireGuard/Wintun can load it directly from a single-file portable netpilot.exe.
func ExtractBinaries(stateDir string) (cli string, tray string) {
	if runtime.GOOS == "windows" {
		_ = EnsureWintunDLL(stateDir)
	}
	if stateDir == "" {
		return "", ""
	}
	outDir := filepath.Join(stateDir, "bin")
	trayName := "net-merge-tray"
	if runtime.GOOS == "windows" {
		trayName += ".exe"
		_, _ = install(binFS, outDir, "wintun.dll")
	}
	cli, _ = install(binFS, outDir, releases.CLIName(runtime.GOOS))
	tray, _ = install(binFS, outDir, trayName)
	return cli, tray
}

// EnsureWintunDLL ensures wintun.dll is extracted next to the executable (or stateDir/bin) on Windows.
func EnsureWintunDLL(stateDir string) string {
	if runtime.GOOS != "windows" {
		return ""
	}
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		dllPath := filepath.Join(exeDir, "wintun.dll")
		if _, err := os.Stat(dllPath); err == nil {
			return dllPath
		}
		if p, err := install(binFS, exeDir, "wintun.dll"); err == nil {
			return p
		}
	}
	if stateDir != "" {
		outDir := filepath.Join(stateDir, "bin")
		if p, err := install(binFS, outDir, "wintun.dll"); err == nil {
			return p
		}
	}
	return ""
}

var installMu sync.Mutex
var installed = map[string]os.FileInfo{}

// Status is read once a second. Reuse an unchanged file, but recheck its
// contents after a replacement, truncated write, or permission change.
func install(source fs.FS, dir, name string) (string, error) {
	installMu.Lock()
	defer installMu.Unlock()
	dst := filepath.Join(dir, name)
	info, err := os.Lstat(dst)
	if err == nil && info.Mode().IsRegular() {
		if saved := installed[dst]; saved != nil && os.SameFile(saved, info) && saved.Size() == info.Size() &&
			saved.Mode() == info.Mode() && saved.ModTime().Equal(info.ModTime()) {
			return dst, nil
		}
	}
	delete(installed, dst)
	data, err := fs.ReadFile(source, "bin/"+name)
	if err != nil {
		return "", err
	}
	if len(data) == 0 {
		return "", fmt.Errorf("empty bundled file %s", name)
	}
	if info != nil && info.Mode().IsRegular() && info.Size() == int64(len(data)) &&
		(runtime.GOOS == "windows" || info.Mode().Perm() == 0o700) {
		if existing, err := os.ReadFile(dst); err == nil && bytes.Equal(existing, data) {
			installed[dst] = info
			return dst, nil
		}
	}
	if err := settingsfile.WriteExecutable(dst, data); err != nil {
		return "", err
	}
	info, err = os.Lstat(dst)
	if err != nil {
		return "", err
	}
	installed[dst] = info
	return dst, nil
}
