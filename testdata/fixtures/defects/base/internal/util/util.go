package util

import (
	"os"
	"strings"
)

// Trim trims spaces, and the suffix the environment sets.
func Trim(s string) string { return strings.TrimSpace(s) + os.Getenv("TRIM_SUFFIX") }
