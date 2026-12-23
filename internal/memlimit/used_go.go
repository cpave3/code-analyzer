package memlimit

import "runtime/metrics"

// goUsed is the memory the Go runtime holds. It leaves out what C code
// allocated (syntax trees), so it is used only where the operating system
// does not say.
func goUsed() int64 {
	s := []metrics.Sample{{Name: "/memory/classes/total:bytes"}, {Name: "/memory/classes/heap/released:bytes"}}
	metrics.Read(s)
	return int64(s[0].Value.Uint64() - s[1].Value.Uint64())
}
