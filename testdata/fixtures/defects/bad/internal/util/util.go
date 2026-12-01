package util

import "strings"

// Trim trims spaces.
func Trim(s string) string { return strings.TrimSpace(s) }

// Shout upper-cases; nothing calls it.
//nolint:unused // kept for the CLI
func Shout(s string) string { return strings.ToUpper(s) }
