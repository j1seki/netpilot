package speedtest

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func benchmarkServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/down", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(make([]byte, 256<<10))
	})
	mux.HandleFunc("/up", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		_, _ = w.Write([]byte("ok"))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestRunAdapterMeasuresThroughput(t *testing.T) {
	srv := benchmarkServer(t)
	opts := Options{
		Duration: 400 * time.Millisecond,
		Streams:  2,
		DownURL:  srv.URL + "/down",
		UpURL:    srv.URL + "/up",
		PingURL:  srv.URL + "/down",
		MaxBytes: 2 << 20,
	}
	res := RunAdapter(context.Background(), Adapter{Name: "test"}, opts)
	if res.Error != "" {
		t.Fatalf("unexpected error: %s", res.Error)
	}
	if res.DownMbps <= 0 {
		t.Fatalf("download not measured: %+v", res)
	}
	if res.UpMbps <= 0 {
		t.Fatalf("upload not measured: %+v", res)
	}
	if res.Grade == "" {
		t.Fatalf("grade missing: %+v", res)
	}
}

func TestRunAdapterHonoursByteBudget(t *testing.T) {
	srv := benchmarkServer(t)
	opts := Options{
		Duration: 500 * time.Millisecond,
		Streams:  4,
		DownURL:  srv.URL + "/down",
		UpURL:    srv.URL + "/up",
		PingURL:  srv.URL + "/down",
		MaxBytes: 1 << 20,
	}
	res := RunAdapter(context.Background(), Adapter{Name: "test"}, opts)
	if res.DownMbps > 0 && res.DownMbps > 1e6 {
		t.Fatalf("impossible throughput suggests the budget was ignored: %+v", res)
	}
}

func TestUnreachableAdapterGetsNoBufferbloatGrade(t *testing.T) {
	srv := benchmarkServer(t)
	srv.Close()
	res := RunAdapter(context.Background(), Adapter{Name: "unreachable"}, Options{
		Duration: 200 * time.Millisecond, Streams: 1,
		DownURL: srv.URL, UpURL: srv.URL, PingURL: srv.URL,
	})
	if res.Grade != "" || res.Error == "" {
		t.Fatalf("unmeasured latency must not get a grade: %+v", res)
	}
}

func TestMissingUploadIsReported(t *testing.T) {
	srv := benchmarkServer(t)
	upload := benchmarkServer(t)
	upload.Close()
	res := RunAdapter(context.Background(), Adapter{Name: "test"}, Options{
		Duration: time.Second,
		Streams:  1,
		DownURL:  srv.URL + "/down",
		UpURL:    upload.URL + "/up",
		PingURL:  srv.URL + "/down",
		MaxBytes: 1 << 20,
	})
	if res.DownMbps <= 0 || res.UpMbps != 0 || res.Grade != "" || res.Error != "Upload throughput was not measured" {
		t.Fatalf("unexpected result with an unreachable upload endpoint: %+v", res)
	}
}

func TestConcurrentDownloadStreamsShareByteBudget(t *testing.T) {
	const budgetBytes = int64(64 << 10)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(make([]byte, 1<<20))
	}))
	defer srv.Close()
	transport := &http.Transport{}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var remaining int64
	var total atomic.Int64
	atomic.StoreInt64(&remaining, budgetBytes)
	results := make(chan struct{}, 8)
	done := make(chan struct{})
	for i := 0; i < cap(results); i++ {
		go func() {
			downloadStream(ctx, client, srv.URL, &total, &remaining, func() {})
			results <- struct{}{}
		}()
	}
	for i := 0; i < cap(results); i++ {
		<-results
	}
	close(done)
	if got := total.Load(); got > budgetBytes {
		t.Fatalf("parallel downloads received %d bytes; budget is %d", got, budgetBytes)
	}
	if got := atomic.LoadInt64(&remaining); got < 0 {
		t.Fatalf("shared budget went negative: %d", got)
	}
}

func TestConcurrentUploadStreamsShareByteBudget(t *testing.T) {
	const budgetBytes = int64(64 << 10)
	var received atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n, _ := io.Copy(io.Discard, r.Body)
		received.Add(n)
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()
	client := srv.Client()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var remaining int64
	atomic.StoreInt64(&remaining, budgetBytes)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			uploadStream(ctx, client, srv.URL, &remaining)
		}()
	}
	wg.Wait()
	if got := received.Load(); got > budgetBytes {
		t.Fatalf("parallel uploads sent %d bytes; budget is %d", got, budgetBytes)
	}
	if got := atomic.LoadInt64(&remaining); got < 0 {
		t.Fatalf("shared budget went negative: %d", got)
	}
}

func TestGrade(t *testing.T) {
	cases := map[float64]string{0: "A", 29: "A", 30: "B", 70: "C", 150: "D", 400: "F"}
	for in, want := range cases {
		if got := Grade(in); got != want {
			t.Errorf("Grade(%v) = %s, want %s", in, got, want)
		}
	}
}

func TestHTTPFailuresDoNotEarnGrades(t *testing.T) {
	for _, broken := range []string{"/idle", "/down", "/up"} {
		t.Run(broken, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body)
				if r.URL.Path == broken {
					http.Error(w, "Link unavailable", http.StatusServiceUnavailable)
					return
				}
				_, _ = w.Write(make([]byte, 8192))
			}))
			defer server.Close()
			result := RunAdapter(t.Context(), Adapter{Name: "wired"}, Options{Duration: time.Second, Streams: 1, MaxBytes: 8192, DownURL: server.URL + "/down", UpURL: server.URL + "/up", PingURL: server.URL + "/idle"})
			if result.Error == "" || result.Grade != "" || broken == "/down" && result.DownMbps != 0 || broken == "/up" && result.UpMbps != 0 || broken == "/idle" && result.IdleMs != 0 {
				t.Fatalf("reported success after failed %s: %+v", broken, result)
			}
		})
	}
}

func TestLatencyIsMeasuredWhileDownloading(t *testing.T) {
	// Keep the transfer open until a probe really overlaps it. A fixed
	// download duration races the client on a loaded host or under emulation.
	downloading, probed := make(chan struct{}), make(chan struct{})
	signal := sync.OnceFunc(func() { close(probed) })
	var overlapped atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/down":
			close(downloading)
			_, _ = w.Write(make([]byte, 4096))
			w.(http.Flusher).Flush()
			select {
			case <-probed:
				overlapped.Store(true)
			case <-r.Context().Done():
				return
			}
			_, _ = w.Write(make([]byte, 4096))
		case "/ping":
			select {
			case <-downloading:
				time.Sleep(20 * time.Millisecond)
				signal()
			default:
			}
			_, _ = w.Write([]byte("ok"))
		case "/up":
			_, _ = io.Copy(io.Discard, r.Body)
		}
	}))
	defer server.Close()
	result := RunAdapter(t.Context(), Adapter{Name: "wired"}, Options{Duration: time.Second, Streams: 1, MaxBytes: 8192, DownURL: server.URL + "/down", UpURL: server.URL + "/up", PingURL: server.URL + "/ping"})
	if result.Error != "" || !overlapped.Load() || result.LoadedMs < 18 {
		t.Fatalf("no concurrent ping: %+v", result)
	}
}
