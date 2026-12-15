package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestInvalidActionRequestsStopBeforeDispatch(t *testing.T) {
	for _, tc := range []struct {
		method, path, body string
		status             int
	}{
		{"GET", "netmerge/cleanup", "", 405},
		{"DELETE", "hotspot/revert", "", 405},
		{"POST", "netmerge/config", "null", 400},
		{"POST", "netmerge/toggle", "", 400},
		{"POST", "netmerge/toggle", `{"on":null}`, 400},
		{"POST", "netmerge/toggle", `{"enabled":true}`, 400},
		{"POST", "netmerge/socks", `{"action":"restart"}`, 400},
		{"POST", "netmerge/limit", `{"adapter":"eth0"}`, 400},
		{"POST", "netmerge/binary", `{}`, 400},
		{"POST", "netmerge/autostart", `{}`, 400},
		{"POST", "netmerge/config", `{"mode":"backup"}`, 400},
		{"POST", "diagnostics/mcp", `{}`, 400},
		{"POST", "hotspot/auto", `{}`, 400},
		{"POST", "notifications", `{"desktop":true}`, 400},
		{"POST", "system/console", `{}`, 400},
		{"POST", "testrunner/run-all", `{"adapter":"eth0"}`, 400},
		{"POST", "ttl/apply", `{}`, 400},
		{"POST", "ttl/restore", `{}`, 400},
		{"POST", "usage/reset", `{}`, 400},
		{"POST", "usage/reset", `{"scope":" "}`, 400},
		{"POST", "update/settings", `{"autoCheck":true} {}`, 400},
		{"POST", "update/settings", `{"channel":"beta","autoCheck":"never"}`, 400},
		{"POST", "ttl/restore", `{"dryRun":"yes"}`, 400},
		{"POST", "usage/reset", `{"scope":"all"} {}`, 400},
		{"POST", "adapter-labels", `{"label":`, 400},
	} {
		t.Run(tc.path, func(t *testing.T) {
			w := httptest.NewRecorder()
			new(NetPilotService).ServeHTTP(w, httptest.NewRequest(tc.method, "/api/"+tc.path, strings.NewReader(tc.body)))
			var response struct{ Error string }
			if w.Code != tc.status || json.Unmarshal(w.Body.Bytes(), &response) != nil || response.Error == "" {
				t.Fatalf("got HTTP %d: %s", w.Code, w.Body)
			}
			if w.Code == http.StatusMethodNotAllowed && w.Header().Get("Allow") != "POST" {
				t.Fatal("missing Allow: POST")
			}
		})
	}
}

func TestExplicitFalseAndZeroAreValidActionParameters(t *testing.T) {
	var body struct {
		On    bool    `json:"on"`
		Limit float64 `json:"limit"`
	}
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"on": false, "limit": 0}`))
	w := httptest.NewRecorder()
	if !decodeAPIObject(w, req, &body, "on", "limit") {
		t.Fatal(w.Body.String())
	}
}

func TestMissingResetScopePreservesUsage(t *testing.T) {
	svc, database := newTestService(t)
	if err := database.SetAdapterQuota("eth0", 20); err != nil {
		t.Fatal(err)
	}
	if err := database.AddAdapterUsage("eth0", 5); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ResetDataUsage("", ""); err == nil {
		t.Fatal("empty scope should not reset usage")
	}
	caps, err := database.GetAdapterCaps()
	if err != nil || len(caps) != 1 || caps[0].DataUsedMB != 5 {
		t.Fatalf("usage lost: %+v, %v", caps, err)
	}
}
