//go:build !windows

// Package stopwatch measures short network operations using a monotonic clock.
package stopwatch

import "time"

type Timer struct{ start time.Time }

func Start() Timer                     { return Timer{time.Now()} }
func (t Timer) Elapsed() time.Duration { return time.Since(t.start) }
