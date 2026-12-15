// Package settingsfile saves user-owned desktop settings and reports.
package settingsfile

import (
	"os"
	"path/filepath"

	"netpilot/internal/state"
)

// Write publishes a private file by replacing its destination only after
// all data has been written. Failures leave the prior contents intact.
func Write(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".netpilot-settings-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, writeErr := f.Write(data)
	closeErr := f.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	return state.ReplaceFile(f.Name(), path)
}
