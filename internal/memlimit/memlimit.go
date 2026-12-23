// Package memlimit gives the process a memory budget: a soft limit the
// garbage collector works to stay under, and a watch that ends the work
// before it can take the machine down.
package memlimit

import (
	"os"
	"runtime/debug"
	"sync"
	"time"
)

// interval is how often the watch looks.
const interval = 20 * time.Millisecond

// Watch calls exceeded, once, when the process uses more than limit bytes.
// It counts what the operating system has given the process, syntax trees
// allocated in C among it, where that can be read (see used). Until then the
// garbage collector is told to keep the Go heap under three quarters of the
// limit, unless GOMEMLIMIT already says otherwise.
//
// The first look is made before Watch returns. After stop returns, exceeded
// is not running and is never called.
func Watch(limit int64, exceeded func(used int64)) (stop func()) {
	if os.Getenv("GOMEMLIMIT") == "" {
		debug.SetMemoryLimit(limit / 4 * 3)
	}
	var mu sync.Mutex
	done := false
	look := func() bool {
		mu.Lock()
		defer mu.Unlock()
		if n := used(); !done && n > limit {
			done = true
			exceeded(n)
		}
		return !done
	}
	if look() {
		go func() {
			for look() {
				time.Sleep(interval)
			}
		}()
	}
	return func() {
		mu.Lock()
		defer mu.Unlock()
		done = true
	}
}
