// Package speedtest measures per-adapter and merged throughput and bufferbloat.
//
// Each stream is pinned to one adapter with the same source binding and egress forcing the
// data path uses, so a result reflects what that link can actually carry rather than what the
// routing table happens to choose. The merged test goes through the running SOCKS5 front-end
// and therefore measures the combined pool.
package speedtest

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/net/proxy"

	"netpilot/internal/nics"
	"netpilot/internal/stopwatch"
)

// Adapter is one link to measure. Index 0 or a nil IP means "let the OS choose".
type Adapter struct {
	Name  string `json:"name"`
	Index int    `json:"index"`
	IP    net.IP `json:"-"`
}

// Options controls a run. Zero values are replaced by DefaultOptions.
type Options struct {
	Duration time.Duration `json:"durationSec"`
	Streams  int           `json:"streams"`
	DownURL  string        `json:"downUrl"`
	UpURL    string        `json:"upUrl"`
	PingURL  string        `json:"pingUrl"`
	MaxBytes int64         `json:"maxBytes"`
}

// DefaultOptions returns a short, low-data benchmark suitable for a UI button.
func DefaultOptions() Options {
	return Options{
		Duration: 5 * time.Second,
		Streams:  4,
		DownURL:  "https://speed.cloudflare.com/__down?bytes=10000000",
		UpURL:    "https://speed.cloudflare.com/__up",
		PingURL:  "https://speed.cloudflare.com/__down?bytes=1",
		MaxBytes: 25 << 20,
	}
}

func (o Options) normalized() Options {
	d := DefaultOptions()
	if o.Duration <= 0 || o.Duration > 30*time.Second {
		o.Duration = d.Duration
	}
	if o.Streams <= 0 || o.Streams > 16 {
		o.Streams = d.Streams
	}
	if o.DownURL == "" {
		o.DownURL = d.DownURL
	}
	if o.UpURL == "" {
		o.UpURL = d.UpURL
	}
	if o.PingURL == "" {
		o.PingURL = d.PingURL
	}
	if o.MaxBytes <= 0 {
		o.MaxBytes = d.MaxBytes
	}
	return o
}

// Result is one adapter's (or the merged pool's) benchmark outcome.
type Result struct {
	Adapter       string    `json:"adapter"`
	DownMbps      float64   `json:"downMbps"`
	UpMbps        float64   `json:"upMbps"`
	IdleMs        float64   `json:"idleMs"`
	LoadedMs      float64   `json:"loadedMs"`
	BufferbloatMs float64   `json:"bufferbloatMs"`
	Grade         string    `json:"grade"`
	Error         string    `json:"error,omitempty"`
	At            time.Time `json:"at"`
}

// RunAdapter benchmarks one pinned adapter.
func RunAdapter(ctx context.Context, a Adapter, opts Options) Result {
	dial := func(ctx context.Context, network, addr string) (net.Conn, error) {
		var local net.Addr
		ipv6 := a.IP != nil && a.IP.To4() == nil
		if a.IP != nil {
			local = &net.TCPAddr{IP: a.IP}
			network = "tcp4"
			if ipv6 {
				network = "tcp6"
			}
		}
		d := net.Dialer{
			LocalAddr: local,
			Control:   nics.ForceEgress(a.Index, ipv6),
			Timeout:   8 * time.Second,
		}
		return d.DialContext(ctx, network, addr)
	}
	return run(ctx, a.Name, dial, opts)
}

// RunProxy benchmarks the merged pool through the local SOCKS5 front-end.
func RunProxy(ctx context.Context, socksAddr string, opts Options) Result {
	d, err := proxy.SOCKS5("tcp", socksAddr, nil, &net.Dialer{Timeout: 8 * time.Second})
	if err != nil {
		return Result{Adapter: "net-merge", Error: err.Error(), At: time.Now()}
	}
	cd, ok := d.(proxy.ContextDialer)
	if !ok {
		return Result{Adapter: "net-merge", Error: "SOCKS5 dialer does not support context", At: time.Now()}
	}
	return run(ctx, "net-merge", cd.DialContext, opts)
}

type dialFunc func(ctx context.Context, network, addr string) (net.Conn, error)

func run(parent context.Context, name string, dial dialFunc, opts Options) Result {
	opts = opts.normalized()
	res := Result{Adapter: name, At: time.Now()}
	if name == "" {
		res.Adapter = "direct"
	}

	transport := &http.Transport{
		DialContext:         dial,
		DisableCompression:  true,
		MaxIdleConnsPerHost: opts.Streams,
	}
	client := &http.Client{Transport: transport}
	defer transport.CloseIdleConnections()

	// Compare the same small request on the same warm connection both
	// before and during the download. Time to the first byte of a large
	// transfer includes a fresh TLS handshake and is not a latency sample.
	pingTransport := transport.Clone()
	defer pingTransport.CloseIdleConnections()
	pingClient := &http.Client{Transport: pingTransport}
	idleCtx, idleCancel := context.WithTimeout(parent, opts.Duration)
	res.IdleMs = ping(idleCtx, pingClient, opts.PingURL, nil)
	idleCancel()

	ctx, cancel := context.WithTimeout(parent, opts.Duration)
	defer cancel()
	var downloaded atomic.Int64
	budget := opts.MaxBytes
	var wg sync.WaitGroup
	downStart := stopwatch.Start()
	busy, finished := make(chan struct{}), make(chan struct{})
	started := sync.OnceFunc(func() { close(busy) })
	for range opts.Streams {
		wg.Go(func() { downloadStream(ctx, client, opts.DownURL, &downloaded, &budget, started) })
	}
	var downElapsed float64
	go func() {
		wg.Wait()
		downElapsed = downStart.Elapsed().Seconds()
		close(finished)
	}()
	select {
	case <-busy:
		res.LoadedMs = ping(ctx, pingClient, opts.PingURL, finished)
	case <-finished:
		// Very small local transfers can finish before this goroutine runs.
		if downloaded.Load() > 0 {
			res.LoadedMs = ping(ctx, pingClient, opts.PingURL, finished)
		}
	}
	<-finished
	res.DownMbps = mbps(downloaded.Load(), downElapsed)
	cancel()
	if parent.Err() != nil {
		res.Error = "Speed test cancelled"
		return res
	}
	if res.DownMbps <= 0 {
		res.Error = "Download throughput was not measured"
		return res
	}

	// Use a separate connection pool for uploads. A stale download connection
	// can fail as a POST starts, and the transport cannot safely replay its body.
	transport.CloseIdleConnections()
	uploadTransport := transport.Clone()
	defer uploadTransport.CloseIdleConnections()
	uploadClient := &http.Client{Transport: uploadTransport}

	upCtx, upCancel := context.WithTimeout(parent, opts.Duration)
	defer upCancel()
	var up atomic.Int64
	upBudget := opts.MaxBytes
	upStart := stopwatch.Start()
	for i := 0; i < opts.Streams; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			up.Add(uploadStream(upCtx, uploadClient, opts.UpURL, &upBudget))
		}()
	}
	wg.Wait()
	res.UpMbps = mbps(up.Load(), upStart.Elapsed().Seconds())

	if parent.Err() != nil {
		res.Error = "Speed test cancelled"
		return res
	}
	if res.IdleMs <= 0 || res.LoadedMs <= 0 {
		res.Error = "No bufferbloat grade: idle or loaded latency was not measured"
		return res
	}
	if res.UpMbps <= 0 {
		res.Error = "Upload throughput was not measured"
		return res
	}
	res.BufferbloatMs = res.LoadedMs - res.IdleMs
	if res.BufferbloatMs < 0 {
		res.BufferbloatMs = 0
	}
	res.Grade = Grade(res.BufferbloatMs)
	return res
}

func mbps(bytes int64, seconds float64) float64 {
	if seconds <= 0 {
		return 0
	}
	return float64(bytes) * 8 / seconds / 1e6
}

// Grade turns loaded-latency increase into an A-F bufferbloat grade.
func Grade(extraMs float64) string {
	switch {
	case extraMs < 30:
		return "A"
	case extraMs < 60:
		return "B"
	case extraMs < 100:
		return "C"
	case extraMs < 200:
		return "D"
	default:
		return "F"
	}
}

func ping(ctx context.Context, client *http.Client, url string, finished <-chan struct{}) float64 {
	var total float64
	var n int
	for i := 0; i < 4; i++ {
		if finished != nil && i > 0 {
			select {
			case <-finished:
				return total / float64(max(n, 1))
			case <-ctx.Done():
				return total / float64(max(n, 1))
			case <-time.After(100 * time.Millisecond):
			}
		}
		start := stopwatch.Start()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, withBuster(url, i), nil)
		if err != nil {
			break
		}
		req.Header.Set("Cache-Control", "no-store")
		resp, err := client.Do(req)
		if err != nil {
			break
		}
		_, err = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
		if err != nil || resp.StatusCode/100 != 2 {
			break
		}
		if i == 0 && finished == nil {
			continue
		} // warm the connection
		total += float64(start.Elapsed()) / float64(time.Millisecond)
		n++
	}
	return total / float64(max(n, 1))
}

func downloadStream(ctx context.Context, client *http.Client, url string, total *atomic.Int64, budget *int64, started func()) {
	for i := 0; ctx.Err() == nil; i++ {
		reserved := reserveBudget(budget, 1<<20)
		if reserved <= 0 {
			break
		}
		target := url
		if url == DefaultOptions().DownURL {
			// Request just the reserved amount to avoid wasting mobile data.
			target = fmt.Sprintf("https://speed.cloudflare.com/__down?bytes=%d", reserved)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, withBuster(target, i), nil)
		if err != nil {
			atomic.AddInt64(budget, reserved)
			break
		}
		req.Header.Set("Cache-Control", "no-store")
		resp, err := client.Do(req)
		if err != nil {
			atomic.AddInt64(budget, reserved)
			break
		}
		if resp.StatusCode/100 != 2 {
			resp.Body.Close()
			atomic.AddInt64(budget, reserved)
			break
		}
		started()
		n, _ := io.Copy(io.Discard, io.LimitReader(resp.Body, reserved))
		resp.Body.Close()
		total.Add(n)
		// Return unused reserved bytes. The bytes actually received remain
		// consumed from the shared budget, so concurrent streams cannot exceed it.
		atomic.AddInt64(budget, reserved-n)
		if n == 0 {
			break
		}
	}
}

type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

func uploadStream(ctx context.Context, client *http.Client, url string, budget *int64) int64 {
	var accepted int64
	// Start small enough to get a sample even on a slow cellular uplink.
	for chunk := int64(64 << 10); ctx.Err() == nil; chunk = min(1<<20, chunk*4) {
		reserved := reserveBudget(budget, chunk)
		if reserved <= 0 {
			break
		}
		body := io.LimitReader(zeroReader{}, reserved)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, withBuster(url, int(accepted)), body)
		if err != nil {
			break
		}
		req.ContentLength = reserved
		req.Header.Set("Content-Type", "application/octet-stream")
		req.Header.Set("Cache-Control", "no-store")
		resp, err := client.Do(req)
		if err != nil {
			break
		}
		_, err = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
		// Keep the reservation even on failure. A rejected request may
		// already have consumed every byte of its data allowance.
		if err != nil || resp.StatusCode/100 != 2 {
			break
		}
		accepted += reserved
	}
	return accepted
}

// reserveBudget atomically reserves up to maxBytes from a non-negative shared
// test budget. The caller returns any unused portion after the request completes.
func reserveBudget(budget *int64, maxBytes int64) int64 {
	for {
		remaining := atomic.LoadInt64(budget)
		if remaining <= 0 {
			return 0
		}
		reservation := min(remaining, maxBytes)
		if atomic.CompareAndSwapInt64(budget, remaining, remaining-reservation) {
			return reservation
		}
	}
}

func withBuster(raw string, i int) string {
	sep := "?"
	if strings.Contains(raw, "?") {
		sep = "&"
	}
	return fmt.Sprintf("%s%sr=%d", raw, sep, i)
}
