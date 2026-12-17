//go:build (darwin && cgo) || windows

package apps

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestSystemApplicationIcon(t *testing.T) {
	exe := "/System/Library/CoreServices/Finder.app/Contents/MacOS/Finder"
	if runtime.GOOS == "windows" {
		exe = filepath.Join(os.Getenv("SystemRoot"), "explorer.exe")
	}
	if _, err := os.Stat(exe); err != nil {
		t.Fatal(err)
	}
	icon, err := png.Decode(bytes.NewReader(nativeIcon(exe)))
	if err != nil {
		t.Fatalf("read icon for %s: %v", exe, err)
	}
	bounds := icon.Bounds()
	if bounds.Dx() != 32 || bounds.Dy() != 32 {
		t.Fatalf("unexpected process icon size %v", bounds)
	}
	for y := range 32 {
		for x := range 32 {
			if _, _, _, alpha := icon.At(x, y).RGBA(); alpha != 0 {
				return
			}
		}
	}
	t.Fatal("the system application icon was entirely transparent")
}
