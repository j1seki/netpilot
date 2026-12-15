package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"netpilot/internal/netmerge"
)

func TestRunSpeedtestMeasuresSystemDefault(t *testing.T) {
	const maxMB = 1
	var downloadConnections sync.Map
	var uploaded atomic.Int64
	mux := http.NewServeMux()
	mux.HandleFunc("/down", func(w http.ResponseWriter, r *http.Request) {
		downloadConnections.Store(r.RemoteAddr, struct{}{})
		_, _ = w.Write(make([]byte, 128<<10))
	})
	mux.HandleFunc("/up", func(w http.ResponseWriter, r *http.Request) {
		if _, reused := downloadConnections.Load(r.RemoteAddr); reused {
			t.Error("upload reused a connection from the download phase")
		}
		n, err := io.Copy(io.Discard, r.Body)
		if err != nil {
			t.Errorf("read upload body: %v", err)
		}
		uploaded.Add(n)
		_, _ = w.Write([]byte("ok"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	svc, _ := newTestService(t)
	results := svc.RunSpeedtest(context.Background(), SpeedtestRequest{
		DurationSec: 1,
		Streams:     1,
		DownURL:     srv.URL + "/down",
		UpURL:       srv.URL + "/up",
		PingURL:     srv.URL + "/down",
		MaxMB:       maxMB,
	})
	if len(results) != 1 {
		t.Fatalf("results = %+v, want one system-default result", results)
	}
	r := results[0]
	if r.Adapter != "System Default" || r.DownMbps <= 0 || r.UpMbps <= 0 || r.Error != "" {
		t.Fatalf("unexpected result: %+v", r)
	}
	if got := uploaded.Load(); got != maxMB<<20 {
		t.Fatalf("server received %d upload bytes, want %d", got, maxMB<<20)
	}
}

func TestSpeedtestMissingLinkNeverUsesAnotherRoute(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { hits.Add(1) }))
	defer server.Close()
	svc, _ := newTestService(t)
	svc.netmergeCtrl = netmerge.NewController(t.TempDir())
	defer svc.netmergeCtrl.Close()
	results := svc.RunSpeedtest(t.Context(), SpeedtestRequest{Adapters: []string{"missing-phone-qa"}, DownURL: server.URL, UpURL: server.URL, PingURL: server.URL, IncludeMerged: true})
	if hits.Load() != 0 || len(results) != 2 || results[0].Adapter != "missing-phone-qa" || results[0].Error == "" || results[1].Adapter != "net-merge" || results[1].Error == "" {
		t.Fatalf("missing or unrequested connection: %+v, requests %d", results, hits.Load())
	}
}

func TestSpeedtestCancellationIsScopedToCurrentRun(t *testing.T) {
	svc, _ := newTestService(t)
	started := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
	}))
	defer server.Close()
	done := make(chan []SpeedtestResult, 1)
	go func() {
		done <- svc.RunSpeedtest(t.Context(), SpeedtestRequest{ID: "run", DownURL: server.URL, UpURL: server.URL, PingURL: server.URL})
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("test did not begin")
	}
	if svc.benchmark.stop("other") || !svc.benchmark.stop("run") {
		t.Fatal("wrong test cancelled")
	}
	select {
	case results := <-done:
		if len(results) != 1 || results[0].Grade != "" || results[0].Error == "" {
			t.Fatalf("cancelled test result: %+v", results)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("test kept running after cancellation")
	}
}
