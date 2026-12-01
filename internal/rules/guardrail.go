package rules

import (
	"bytes"
	"fmt"
	"slices"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"
)

// Scopes of a suppression directive.
const (
	ScopeFile  = "file"  // the whole file
	ScopeBlock = "block" // a declaration, statement or region
	ScopeLine  = "line"  // one line
)

var scopeWords = map[string]string{ScopeFile: "the whole file", ScopeBlock: "a block", ScopeLine: "one line"}

// Directive is a comment or pragma that switches a tool's analysis off.
type Directive struct {
	Kind   string   // as written: //nolint, eslint-disable-next-line, @ts-ignore, #pragma warning disable
	Tool   string   // what it silences, plural: "golangci-lint linters", "ESLint rules"
	Scope  string   // ScopeFile, ScopeBlock or ScopeLine
	Rules  []string // the rules it names; none means every one
	Reason string   // the reason given with it, if any
}

// ReportDirective reports a suppression directive at node n of file f, keyed
// by its kind, scope and rules (not its line).
func (c *Context) ReportDirective(f *File, n *sitter.Node, symbol string, d Directive) {
	names := slices.Sorted(slices.Values(d.Rules))
	what, key := d.Tool+" "+strings.Join(names, ", "), strings.Join(names, ",")
	if len(names) == 0 {
		what, key = "all "+d.Tool, "all"
	}
	reason := ", with no reason given"
	if d.Reason != "" {
		reason = fmt.Sprintf(" (reason: %q)", Norm(d.Reason))
	}
	prefix := ""
	if d.Scope == ScopeFile {
		prefix = "file-wide suppression: "
		if len(names) == 0 {
			prefix = "file-wide blanket suppression: "
		}
	}
	c.At(f, n, symbol, "suppress:"+d.Kind+"|"+d.Scope+"|"+key, fmt.Sprintf("%s`%s` turns off %s for %s%s", prefix, d.Kind, what, scopeWords[d.Scope], reason), "")
}

// Inline reports whether code precedes node n on its first line (a trailing
// comment).
func Inline(f *File, n *sitter.Node) bool {
	src, start := f.Source(), int(n.StartByte())
	i := start
	for i > 0 && src[i-1] != '\n' {
		i--
	}
	return strings.TrimSpace(string(src[i:start])) != ""
}

// CodeBefore reports whether the file has code (anything but comments)
// before node n.
func CodeBefore(f *File, n *sitter.Node) bool {
	code := Named(f.Root())
	return len(code) > 0 && code[0].StartByte() < n.StartByte()
}

// Restores reports whether a directive that turns rules back on (eslint-enable,
// #pragma warning restore; none named means all) ends one that turned
// disabled off.
func Restores(disabled, enabled []string) bool {
	return len(enabled) == 0 || slices.ContainsFunc(disabled, func(r string) bool { return slices.Contains(enabled, r) })
}

// RegionScope is the scope of a directive that runs until a matching one
// turns the tool on again (eslint-enable, #pragma warning restore): a block
// when one follows, else to the end of the file, which is the whole file
// when no code comes before it.
func RegionScope(f *File, n *sitter.Node, reenabled bool) string {
	if reenabled || CodeBefore(f, n) {
		return ScopeBlock
	}
	return ScopeFile
}

// LineOf is the 1-based line of the first occurrence of needle in a file
// that is not parsed into a tree, such as a JSON config (1 when absent).
func LineOf(data []byte, needle string) int {
	i := bytes.Index(data, []byte(needle))
	if i < 0 {
		return 1
	}
	return bytes.Count(data[:i], []byte{'\n'}) + 1
}
