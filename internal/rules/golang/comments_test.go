package golang

import (
	"testing"

	"github.com/cameron/code-evaluator/internal/rules/catalog"
)

func TestComments(t *testing.T) {
	src := `package a

//go:generate stringer -type=K

// Now returns the current tick. It is used to compute deadlines.
func Now() int {
	// Now uses the shared clock instead of the old one.
	ticks := tick()
	// increment the counter
	counter++
	counter++ // increment the counter
	// return the ticks
	return ticks
}

// tick reads the clock.
func tick() int {
	// for now, a fixed value
	n := 1
	// Load the config from disk; the path comes from the flag.
	// load the config
	cfg := load()
	// the counter, incremented below so the first value is one
	counter = cfg +
		n
	return counter
}

var counter int

func load() int { return 0 }
`
	check(t, []tc{
		{"narration", catalog.ChangeNarration, map[string]string{"a/a.go": src}, []string{
			"advisory:narrates the change that wrote it (\"now uses\")",
			"advisory:defers the work (\"for now\")",
		}},
		{"restates", catalog.RestatesCode, map[string]string{"a/a.go": src}, []string{
			"advisory:comment \"increment the counter\" restates the statement below it (`counter++`)",
			"advisory:comment \"return the ticks\" restates the statement below it (`return ticks`)",
		}},
	})
}
