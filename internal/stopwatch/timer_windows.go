// Package stopwatch measures short network operations using a monotonic clock.
package stopwatch

import (
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Windows' interrupt clock can stay unchanged over an entire short request.
// Measure intervals with the performance counter, without changing the system
// timer resolution. Its frequency is fixed at boot.
var (
	kernel    = windows.NewLazySystemDLL("kernel32.dll")
	counter   = kernel.NewProc("QueryPerformanceCounter")
	frequency = read(kernel.NewProc("QueryPerformanceFrequency"))
)

func read(proc *windows.LazyProc) int64 {
	var value int64
	if ok, _, _ := proc.Call(uintptr(unsafe.Pointer(&value))); ok == 0 {
		return 0
	}
	return value
}

type Timer struct {
	start time.Time
	ticks int64
}

func Start() Timer { return Timer{time.Now(), read(counter)} }

func (t Timer) Elapsed() time.Duration {
	if now := read(counter); frequency > 0 && t.ticks > 0 && now >= t.ticks {
		return time.Duration(float64(now-t.ticks) * float64(time.Second) / float64(frequency))
	}
	return time.Since(t.start)
}
