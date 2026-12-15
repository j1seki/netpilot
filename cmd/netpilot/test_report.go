package main

import (
	"encoding/json"
	"net/http"
	"time"

	"netpilot/internal/settingsfile"
)

// The webview supplies the displayed data. Only a native save dialog can
// choose the destination. Never take a file path from an API request.
func (s *NetPilotService) serveReportExport(w http.ResponseWriter, r *http.Request) {
	if s.promptReportPath == nil {
		w.WriteHeader(http.StatusNotImplemented)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "report export requires the desktop app"})
		return
	}
	var body struct {
		Kind   string                     `json:"kind"`
		Report map[string]json.RawMessage `json:"report"`
		CSV    string                     `json:"csv"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<20)
	if !decodeAPIObject(w, r, &body) {
		return
	}
	var data []byte
	var err error
	extension := ".json"
	switch {
	case body.Kind == "usage" && body.CSV != "":
		extension = ".csv"
		data = []byte(body.CSV)
	case body.Report != nil && (body.Kind == "tests" || body.Kind == "diagnostics" || body.Kind == "config"):
		data, err = json.MarshalIndent(body.Report, "", "  ")
	default:
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "invalid report"})
		return
	}
	if err == nil {
		var path string
		path, err = s.promptReportPath("netpilot-" + body.Kind + "-" + time.Now().Format("2006-01-02-150405") + extension)
		if err == nil && path != "" {
			err = settingsfile.Write(path, append(data, '\n'))
		}
		if err == nil {
			_ = json.NewEncoder(w).Encode(map[string]bool{"saved": path != ""})
			return
		}
	}
	w.WriteHeader(http.StatusInternalServerError)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}
