//go:build !linux

package memlimit

func used() int64 { return goUsed() }
