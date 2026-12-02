package lang

import "strings"

// Owner is the directory of dirs (sorted longest first, so the innermost
// wins) that contains dir, "." containing everything, or "" when none does:
// the project or module a source directory belongs to.
func Owner(dirs []string, dir string) string {
	for _, d := range dirs {
		if d == "." || dir == d || strings.HasPrefix(dir, d+"/") {
			return d
		}
	}
	return ""
}
