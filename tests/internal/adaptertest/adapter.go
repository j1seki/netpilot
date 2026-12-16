//go:build darwin || windows

// Package adaptertest exercises the same tun2socks device used by NetPilot,
// without configuring addresses, capture routes or host interface settings.
package adaptertest

import (
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/xjasonlyu/tun2socks/v2/core/device/tun"
)

func Lifecycle(t *testing.T, requested string) {
	t.Helper()
	if os.Getenv("NETPILOT_TEST_TUN") != "1" {
		t.Skip("set NETPILOT_TEST_TUN=1 on an elevated disposable test machine")
	}
	const mtu = 1420
	dev, err := tun.Open(requested, mtu)
	if err != nil {
		t.Fatal(err)
	}
	closed := false
	defer func() {
		if !closed {
			dev.Close()
		}
	}()
	name := dev.Name()
	if !strings.HasPrefix(name, requested) || dev.MTU() != mtu {
		t.Fatalf("opened unexpected device %q, MTU %d", name, dev.MTU())
	}
	waitVisible := func(want bool) {
		t.Helper()
		for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(100 * time.Millisecond) {
			links, err := net.Interfaces()
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, link := range links {
				if link.Name == name {
					found = true
					break
				}
			}
			if found == want {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("interface %q visible=%t, want %t", name, found, want)
			}
		}
	}
	waitVisible(true)
	dev.Close()
	closed = true
	waitVisible(false)
	t.Logf("created and removed %s with MTU %d", name, mtu)
}
