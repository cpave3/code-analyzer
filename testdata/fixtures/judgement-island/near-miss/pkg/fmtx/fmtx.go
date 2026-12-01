// Package fmtx is library surface: Title is exported outside internal/, so
// code outside this repository may call it.
package fmtx

import "strings"

// Title upper-cases a name.
func Title(s string) string { return upper(s) }

func upper(s string) string { return strings.ToUpper(s) }
