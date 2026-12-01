package golang

import (
	"testing"

	"github.com/cameron/code-evaluator/internal/rules/catalog"
)

func TestLogAndContinue(t *testing.T) {
	check(t, []tc{{"log and continue", catalog.LogAndContinue, map[string]string{"a/a.go": `package a

import (
	"fmt"
	"log"
	"log/slog"
	"os"
)

type S struct{ logger *slog.Logger }

func (s S) Load(p string) []byte {
	data, err := os.ReadFile(p)
	if err != nil {
		log.Printf("read %s: %v", p, err)
	}
	return data
}

func Save(p string) error {
	if err := os.WriteFile(p, nil, 0o600); err != nil {
		slog.Error("write", "err", err)
		return nil
	}
	return nil
}

func (s S) Sync() error {
	err := os.Sync()
	if err != nil {
		s.logger.Warn("sync", "err", err)
		fmt.Fprintln(os.Stderr, "sync failed:", err)
	}
	return os.Remove("lock")
}

// Near misses: each does something with the error, or nothing follows.

func Wrap(p string) error {
	if _, err := os.Stat(p); err != nil {
		log.Print(err)
		return fmt.Errorf("stat %s: %w", p, err)
	}
	return nil
}

func Remember(p string) (failed bool) {
	if _, err := os.Stat(p); err != nil {
		log.Print(err)
		failed = true
	}
	return failed
}

func Cleanup(p string) {
	if err := os.Remove(p); err != nil {
		log.Print(err)
		os.Remove(p + ".tmp")
	}
	log.Print("done")
}

func Last(p string) {
	if err := os.Remove(p); err != nil {
		log.Printf("remove: %v", err)
	}
}

func Fatal(p string) {
	if err := os.Remove(p); err != nil {
		log.Fatalf("remove: %v", err)
	}
	log.Print("removed")
}

func Closer(f *os.File) {
	defer func() {
		if err := f.Close(); err != nil {
			log.Print(err)
		}
	}()
	log.Print("closing")
}

func Count(p string) int {
	if _, err := os.Stat(p); err != nil {
		log.Print(err)
		return 0
	}
	return 1
}
`}, []string{
		"advisory:`if err != nil` only logs: the error is logged and execution continues as if `os.ReadFile` succeeded",
		"advisory:`if err != nil` only logs: the error is logged and the function returns a nil error as if `os.WriteFile` succeeded",
		"advisory:`if err != nil` only logs: the error is logged and execution continues as if `os.Sync` succeeded",
	}}})
}
