//go:build windows

package update

import (
	"archive/zip"
	_ "embed"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"golang.org/x/sys/windows/registry"

	"netpilot/internal/execx"
)

func canAutoInstall() (bool, string) {
	exe, err := os.Executable()
	if err != nil {
		return false, "Cannot locate the running program. Download the release manually."
	}
	if installedWithSetup(exe) {
		return true, "The installer will ask for administrator permission and restart NetPilot."
	}
	if ensureWritableDir(filepath.Dir(exe)) != nil {
		return false, "Move the portable build into a writable folder or extract the new ZIP manually."
	}
	return true, "NetPilot will update the portable build in place and restart."
}

func currentAsset(r *Release) (*Asset, error) {
	if runtime.GOARCH != "amd64" {
		return nil, fmt.Errorf("no Windows package is published for windows/%s", runtime.GOARCH)
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	return windowsAsset(r, installedWithSetup(exe))
}

// Never hand the ZIP to ShellExecute or an installer to the ZIP reader.
func windowsAsset(r *Release, setup bool) (*Asset, error) {
	if setup {
		return findAsset(r, "-installer.exe")
	}
	return findAsset(r, "-windows-amd64-portable.zip")
}

func installedWithSetup(exe string) bool {
	// Inno Setup records custom install locations under the AppId from
	// installer/netpilot.iss. Writability alone cannot tell the two modes apart.
	const uninstall = `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\{9C1E8F2A-5B3D-4E7A-9C41-2D6B8E0F7B24}_is1`
	if key, err := registry.OpenKey(registry.LOCAL_MACHINE, uninstall, registry.QUERY_VALUE|registry.WOW64_64KEY); err == nil {
		defer key.Close()
		if dir, _, err := key.GetStringValue("InstallLocation"); err == nil && dir != "" &&
			strings.EqualFold(filepath.Clean(dir), filepath.Dir(exe)) {
			return true
		}
	}
	for _, env := range []string{"ProgramW6432", "ProgramFiles"} {
		dir := strings.TrimSpace(os.Getenv(env))
		if dir != "" && strings.EqualFold(filepath.Join(dir, "NetPilot"), filepath.Dir(exe)) {
			return true
		}
	}
	return false
}

func install(assetPath string, rel *Release) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	exe, err = filepath.Abs(exe)
	if err != nil {
		return err
	}
	setup := installedWithSetup(exe)
	want, err := windowsAsset(rel, setup)
	if err != nil {
		return err
	}
	if !strings.EqualFold(filepath.Base(assetPath), want.Name) {
		return fmt.Errorf("expected the Windows update package %s", want.Name)
	}
	// Stage portable files on the same volume so the helper can replace
	// each file by rename and undo a partially completed update.
	dir := ""
	if !setup {
		dir = filepath.Dir(exe)
	}
	work, err := os.MkdirTemp(dir, ".netpilot-update-*")
	if err != nil {
		return err
	}
	launched := false
	defer func() {
		if !launched {
			os.RemoveAll(work)
		}
	}()
	mode := "setup"
	if !setup {
		mode = "portable"
		if err := extractPortable(assetPath, work); err != nil {
			return err
		}
	}
	script := filepath.Join(work, "update.ps1")
	if err := os.WriteFile(script, []byte(windowsHelper), 0o600); err != nil {
		return err
	}
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive",
		"-ExecutionPolicy", "Bypass", "-File", script,
		strconv.Itoa(os.Getpid()), mode, assetPath, exe)
	execx.PrepareCommand(cmd)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start the update helper: %w", err)
	}
	launched = true
	return cmd.Process.Release()
}

//go:embed install_windows.ps1
var windowsHelper string

func extractPortable(zipPath, dir string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer zr.Close()
	remaining := int64(maxAssetSize)
	for _, f := range zr.File {
		base := filepath.Base(f.Name)
		switch {
		case strings.EqualFold(base, "netpilot.exe"),
			strings.EqualFold(base, "wintun.dll"),
			strings.EqualFold(base, "wintun-LICENSE.txt"),
			strings.EqualFold(base, "netpilot.ico"):
		default:
			continue
		}
		if f.UncompressedSize64 == 0 || f.UncompressedSize64 > uint64(remaining) || !f.Mode().IsRegular() {
			return fmt.Errorf("invalid portable package entry %q", f.Name)
		}
		remaining -= int64(f.UncompressedSize64)
		in, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(filepath.Join(dir, base), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o755)
		if err != nil {
			in.Close()
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			in.Close()
			out.Close()
			return err
		}
		in.Close()
		if err := out.Close(); err != nil {
			return err
		}
	}
	for _, name := range []string{"netpilot.exe", "wintun.dll", "wintun-LICENSE.txt", "netpilot.ico"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			return fmt.Errorf("portable package does not contain %s", name)
		}
	}
	return nil
}
