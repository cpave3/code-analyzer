// Package svc counts lines.
package svc

import "strings"

// Count returns the number of non-empty lines.
func Count(text string) int {
	n := 0
	for _, l := range strings.Split(text, "\n") {
		if l != "" {
			n++
		}
	}
	return n
}
