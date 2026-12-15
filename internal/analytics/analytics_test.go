package analytics

import (
	"testing"
	"time"

	"netpilot/internal/db"
)

func TestBatchDoesNotDoubleCountTunnelOrStaleAdapters(t *testing.T) {
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	c := NewCollector(database)
	start := time.Date(2026, 11, 1, 8, 0, 0, 0, time.UTC)
	c.recordBatch(map[string]counters{"wifi": {10, 20}, "net-merge": {10, 20}, "lo": {10, 20}}, start)
	c.recordBatch(map[string]counters{"wifi": {1000010, 500020}, "net-merge": {1000010, 500020}, "lo": {1000010, 500020}}, start.Add(time.Second))
	for range 20 {
		nics, _ := c.Snapshot()
		history := c.GetHistory()
		if len(nics) != 1 || len(history) != 2 || history[1].TotalRxMbps != 8 || history[1].TotalTxMbps != 4 || nics[0].Name != "wifi" {
			t.Fatalf("unexpected snapshot: %+v\n%+v", nics, history)
		}
	}
	c.recordBatch(nil, start.Add(2*time.Second))
	c.recordBatch(map[string]counters{"wifi": {9000000, 5000000}}, start.Add(3*time.Second))
	c.recordBatch(map[string]counters{"wifi": {0, 0}}, start.Add(4*time.Second))
	for _, point := range c.GetHistory()[2:] {
		if point.TotalRxMbps != 0 || point.TotalTxMbps != 0 {
			t.Fatalf("stale rate after reconnect: %+v", point)
		}
	}
	if err := database.RecordMonthlyUsage("2026-11", "net-merge", "system", 123456, 654321); err != nil {
		t.Fatal(err)
	}
	rows, err := database.GetMonthlyHistory("2026-11")
	if err != nil || len(rows) != 1 || rows[0].BytesIn != 1000000 || rows[0].BytesOut != 500000 {
		t.Fatalf("monthly counters: %+v, %v", rows, err)
	}
	days, err := database.GetDailyHistory("2026-11-01", "2026-11-01")
	if err != nil || len(days) != 1 || days[0].BytesIn != 1000000 || days[0].BytesOut != 500000 {
		t.Fatalf("daily counters: %+v, %v", days, err)
	}
}
