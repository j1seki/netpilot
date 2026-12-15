package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
)

func invalidRequest(w http.ResponseWriter, message string) {
	w.WriteHeader(http.StatusBadRequest)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
}

// Decode the entire object before allowing a handler to change host settings.
// A missing field or JSON null must never stand in for an explicit false or
// zero on actions such as stopping the tunnel or removing a speed limit.
func decodeAPIObject[T any](w http.ResponseWriter, r *http.Request, dst *T, required ...string) bool {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16<<20))
	var value *T
	if err != nil || json.Unmarshal(data, &value) != nil || value == nil {
		invalidRequest(w, "expected one JSON object matching the request fields")
		return false
	}
	if len(required) > 0 {
		var fields map[string]json.RawMessage
		if json.Unmarshal(data, &fields) != nil {
			invalidRequest(w, "expected a JSON object")
			return false
		}
		for _, key := range required {
			if raw := fields[key]; raw == nil || string(raw) == "null" {
				invalidRequest(w, fmt.Sprintf("field %q is required", key))
				return false
			}
		}
	}
	*dst = *value
	return true
}
