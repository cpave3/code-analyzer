package memlimit

import (
	"runtime/debug"
	"testing"
	"time"
)

// A process that grows past its budget is told so, once, while it is still
// running; one that stays within it is not.
func TestWatchFiresWhenMemoryGrowsPastTheBudget(t *testing.T) {
	debug.FreeOSMemory() // what an earlier test left would be reused, not grown
	fired := make(chan int64, 10)
	limit := used() + 64<<20
	stop := Watch(limit, func(n int64) { fired <- n })
	defer stop()
	select {
	case n := <-fired:
		t.Fatalf("fired at %d MB, under the budget of %d MB", n>>20, limit>>20)
	case <-time.After(5 * interval):
	}
	hold := make([]byte, 128<<20)
	for i := range hold {
		hold[i] = 1 // resident, not only reserved
	}
	select {
	case n := <-fired:
		if n <= limit {
			t.Errorf("fired at %d, not over %d", n, limit)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("never fired")
	}
	time.Sleep(3 * interval)
	if hold[1] != 1 || len(fired) != 0 {
		t.Error("fired more than once")
	}
}

func TestStopEndsTheWatch(t *testing.T) {
	debug.FreeOSMemory()
	fired := make(chan int64, 1)
	stop := Watch(used()+64<<20, func(n int64) { fired <- n })
	stop()
	hold := make([]byte, 128<<20)
	for i := range hold {
		hold[i] = 1
	}
	time.Sleep(5 * interval)
	if len(fired) != 0 || hold[1] != 1 {
		t.Error("fired after stop")
	}
}
