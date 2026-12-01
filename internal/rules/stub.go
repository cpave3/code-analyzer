package rules

import (
	"fmt"
	"regexp"

	sitter "github.com/tree-sitter/go-tree-sitter"
)

// stubMarker matches a not-implemented message.
var stubMarker = regexp.MustCompile(`(?i)\b(?:not (?:yet )?implemented|unimplemented|todo)\b`)

// todoMarker matches a comment that marks missing work.
var todoMarker = regexp.MustCompile(`(?i)\b(?:todo|fixme)\b`)

// StubMessage reports whether a string literal node's text is a
// not-implemented message.
func StubMessage(f *File, lit *sitter.Node) bool {
	return lit != nil && stubMarker.MatchString(f.Text(lit))
}

// MarkedLiteral reports whether n contains a string literal (one of kinds)
// that is a not-implemented message.
func MarkedLiteral(f *File, n *sitter.Node, kinds ...string) bool {
	found := false
	Walk(n, func(c *sitter.Node) bool {
		for _, k := range kinds {
			if c.Kind() == k && StubMessage(f, c) {
				found = true
			}
		}
		return !found
	})
	return found
}

// Stub is a callable body with nothing but a not-implemented marker.
type Stub struct {
	Decl  *sitter.Node // the callable
	Body  *sitter.Node // its body
	Stmts []*sitter.Node
}

// TodoOnly reports whether a body without statements holds a TODO or
// FIXME comment.
func TodoOnly(f *File, body *sitter.Node, stmts []*sitter.Node) bool {
	if len(stmts) > 0 {
		return false
	}
	todo := false
	Walk(body, func(c *sitter.Node) bool {
		if c.Kind() == "comment" && todoMarker.MatchString(f.Text(c)) {
			todo = true
		}
		return !todo
	})
	return todo
}

// ReportStub reports a stub body: what it holds, and what to do.
func (c *Context) ReportStub(f *File, s Stub, symbol string) {
	what := "only a TODO comment"
	if len(s.Stmts) == 1 {
		what = "`" + Norm(f.Text(s.Stmts[0])) + "`"
		if r := []rune(what); len(r) > 90 {
			what = string(r[:86]) + "...`"
		}
	}
	c.At(f, s.Decl, symbol, "stub", fmt.Sprintf("`%s` is a stub: its whole body is %s. Implement it, or remove it and its callers", symbol, what), "")
}
