//go:build linux

package main

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"github.com/godbus/dbus/v5"

	"netpilot/internal/icon"
	"netpilot/internal/state"
)

// prepareLinuxTrayEnvironment ensures that icon files exist in both the user icon theme
// and the NetPilot state directory. Wails itself owns and registers the StatusNotifierItem;
// registering it again here produced two icons on desktops which proxy both KDE and
// freedesktop watcher interfaces (notably AppImage hosts running AppIndicator).
func prepareLinuxTrayEnvironment() bool {
	// Wails needs this same shared connection to publish its tray properties.
	// Without it, a later icon update can dereference uninitialised properties.
	// A watcher can appear after login, so only require a working bus here.
	conn, err := dbus.SessionBus()
	if err != nil || !conn.Connected() {
		return false
	}
	iconDir := filepath.Join(state.DefaultDir(), "icons")
	_ = os.MkdirAll(iconDir, 0o755)
	_ = os.WriteFile(filepath.Join(iconDir, "netpilot.png"), icon.PNG(true), 0o644)
	_ = os.WriteFile(filepath.Join(iconDir, "netpilot-off.png"), icon.PNG(false), 0o644)

	dataHome := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(dataHome) {
		dataHome = ""
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			dataHome = filepath.Join(home, ".local", "share")
		}
	}
	if dataHome != "" {
		hicolor := filepath.Join(dataHome, "icons", "hicolor", "32x32", "apps")
		if os.MkdirAll(hicolor, 0o755) == nil {
			_ = os.WriteFile(filepath.Join(hicolor, "netpilot.png"), icon.PNG(true), 0o644)
		}
	}
	return true
}

// Only hide the window for the watcher that Wails actually registers with.
func isLinuxTrayHostAvailable() bool {
	conn, err := dbus.SessionBus()
	if err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	var hasOwner bool
	err = conn.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.NameHasOwner", 0,
		"org.kde.StatusNotifierWatcher").Store(&hasOwner)
	return err == nil && hasOwner
}
