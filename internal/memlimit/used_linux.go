package memlimit

import (
	"bytes"
	"os"
	"strconv"
)

// used is the process's anonymous resident memory: what it allocated, in Go
// and in C, without the files it has mapped.
func used() int64 {
	data, err := os.ReadFile("/proc/self/statm")
	f := bytes.Fields(data)
	if err != nil || len(f) < 3 {
		return goUsed()
	}
	resident, _ := strconv.ParseInt(string(f[1]), 10, 64)
	shared, _ := strconv.ParseInt(string(f[2]), 10, 64)
	return (resident - shared) * int64(os.Getpagesize())
}
