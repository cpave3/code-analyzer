package kotlin

import (
	"path"
	"regexp"
	"strings"
)

// GradleText is a build script's text with its comments blanked (layout
// kept, so offsets and lines still match), and code: the same with the
// contents of its string literals blanked too, quotes kept. A pattern
// matched against code is outside comments and strings; one whose strings
// matter (a project path) is matched against noComments and checked against
// code at its start.
func GradleText(data []byte) (noComments, code []byte) {
	noComments, code = append([]byte(nil), data...), append([]byte(nil), data...)
	blank := func(b []byte, from, to int) {
		for i := from; i < to && i < len(b); i++ {
			if b[i] != '\n' {
				b[i] = ' '
			}
		}
	}
	for i := 0; i < len(data); {
		switch {
		case strings.HasPrefix(string(data[i:min(i+2, len(data))]), "//"):
			end := i
			for end < len(data) && data[end] != '\n' {
				end++
			}
			blank(noComments, i, end)
			blank(code, i, end)
			i = end
		case strings.HasPrefix(string(data[i:min(i+2, len(data))]), "/*"):
			end := strings.Index(string(data[i+2:]), "*/")
			if end < 0 {
				end = len(data)
			} else {
				end += i + 4
			}
			blank(noComments, i, end)
			blank(code, i, end)
			i = end
		case data[i] == '"' || data[i] == '\'':
			end := stringEnd(data, i)
			blank(code, i+1, end-1)
			i = end
		default:
			i++
		}
	}
	return noComments, code
}

// stringEnd is the offset after the string literal opening at i ('…', "…"
// or """…"""), escapes followed.
func stringEnd(data []byte, i int) int {
	q := string(data[i])
	if q == `"` && strings.HasPrefix(string(data[i:]), `"""`) {
		if end := strings.Index(string(data[i+3:]), `"""`); end >= 0 {
			return i + 3 + end + 3
		}
		return len(data)
	}
	for j := i + 1; j < len(data); j++ {
		switch {
		case data[j] == '\\':
			j++
		case string(data[j]) == q, data[j] == '\n':
			return j + 1
		}
	}
	return len(data)
}

// projectRe matches a project dependency, with the configuration before it
// when there is one: implementation(project(":core")), api project(':a:b').
var projectRe = regexp.MustCompile(`(?:(\w+)\s*\(\s*|(\w+)\s+)?\bproject\(\s*(?:path\s*[=:]\s*)?["'](:[^"']*)["']`)

// accessorRe matches type-safe project accessors (projects.core).
var accessorRe = regexp.MustCompile(`\bprojects\.[a-zA-Z]`)

// testScoped reports a configuration or source set that is test code:
// testImplementation, androidTestApi, commonTest, jvmTest ...
func testScoped(name string) bool {
	return strings.HasPrefix(name, "test") || strings.Contains(name, "Test")
}

// projectDeps reads the production project dependencies of a build script,
// as module directories: comments, strings, test configurations and test
// source set blocks are left out. open is true when it uses type-safe
// project accessors, which are not read.
func projectDeps(data []byte, root string) (deps []string, open bool) {
	noComments, code := GradleText(data)
	for _, m := range projectRe.FindAllSubmatchIndex(noComments, -1) {
		at := m[0] + strings.LastIndex(string(noComments[m[0]:m[1]]), "project(")
		config := ""
		for _, g := range []int{2, 4} {
			if m[g] >= 0 {
				config = string(noComments[m[g]:m[g+1]])
			}
		}
		if code[at] == ' ' || testScoped(config) || inTestBlock(code, at) {
			continue // in a string, a test configuration or a test source set
		}
		rel := strings.ReplaceAll(strings.TrimPrefix(string(noComments[m[6]:m[7]]), ":"), ":", "/")
		deps = append(deps, path.Clean(path.Join(root, rel)))
	}
	return deps, accessorRe.Match(code)
}

// blockLabel is the last word before a block's opening brace: commonTest {,
// jvmTest.dependencies {, val jvmTest by getting {.
var blockLabel = regexp.MustCompile(`(\w+)(?:\.\w+)?\s*(?:by\s+\w+\s*)?(?:\([^()]*\))?\s*$`)

// labelBefore is the label of the block whose brace is at offset i: the
// last word on its line before the brace, or the property of
// `val jvmTest by getting {`.
func labelBefore(code []byte, i int) string {
	start := i
	for start > 0 && code[start-1] != '\n' && code[start-1] != '{' && code[start-1] != '}' {
		start--
	}
	head := string(code[start:i])
	if f := strings.Fields(head); len(f) > 2 && f[0] == "val" && f[2] == "by" {
		return f[1]
	}
	if m := blockLabel.FindStringSubmatch(head); m != nil {
		return m[1]
	}
	return ""
}

// inTestBlock reports whether offset at of code (comments and strings
// blanked) is inside a block whose label is test scoped.
func inTestBlock(code []byte, at int) bool {
	var labels []string
	for i := 0; i < at; i++ {
		switch code[i] {
		case '{':
			labels = append(labels, labelBefore(code, i))
		case '}':
			if len(labels) > 0 {
				labels = labels[:len(labels)-1]
			}
		}
	}
	for _, l := range labels {
		if testScoped(l) {
			return true
		}
	}
	return false
}
