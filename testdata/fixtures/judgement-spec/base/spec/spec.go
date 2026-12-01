// Package spec renders values.
package spec

import "fmt"

// Run renders each value.
func Run(xs []int) []string {
	var out []string
	for _, x := range xs {
		out = append(out, fmt.Sprint(x))
	}
	return out
}
