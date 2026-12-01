package util

import (
	"os"
	"strings"
)

// Trim trims spaces, and adds what the environment sets.
func Trim(s string) string { return strings.TrimSpace(s) + os.Getenv("TRIM_SUFFIX") + os.Getenv("TRIM_PREFIX") }

// Shout upper-cases; nothing calls it.
//nolint:unused // kept for the CLI
func Shout(s string) string { return strings.ToUpper(s) }
