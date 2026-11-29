package tun

import (
	"io"
	"net"
	"testing"
	"time"

	M "github.com/xjasonlyu/tun2socks/v2/metadata"

	"netpilot/internal/engine"
	"netpilot/internal/nics"
)

// An app sends its request, half-closes, and keeps reading the answer. The read deadline tun2socks
// then sets must not cut the download, and the half-close must still reach the server.
func TestHalfClosedDownloadKeepsReading(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		c.SetReadDeadline(time.Now().Add(2 * time.Second))
		_, err = io.Copy(io.Discard, c) // the request, until the app half-closes
		time.Sleep(100 * time.Millisecond)
		if err == nil {
			c.Write([]byte("fin"))
		} else {
			c.Write([]byte("no fin"))
		}
	}()
	addr := ln.Addr().(*net.TCPAddr).AddrPort()
	sched := engine.NewScheduler([]nics.Nic{{Name: "loopback", IP: net.ParseIP("127.0.0.1"), Weight: 1}})
	proxy := tunProxy{b: engine.NewBalancer(sched)}
	c, err := proxy.DialContext(t.Context(), &M.Metadata{
		DstIP: addr.Addr().Unmap(), DstPort: addr.Port(),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.(interface{ CloseWrite() error }).CloseWrite(); err != nil {
		t.Fatal(err)
	}
	// tun2socks sets a deadline on the remaining direction when the app finishes sending.
	if err := c.SetReadDeadline(time.Now()); err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(c)
	if err != nil || string(b) != "fin" {
		t.Fatalf("read %q, %v", b, err)
	}
}
