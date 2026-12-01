package csharp

import (
	"regexp"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/rules"
)

var notImplemented = regexp.MustCompile(`^throw new (?:System\.)?NotImplementedException\b`)

// stubThrow reports `throw new NotImplementedException()`, or a throw whose
// message marks the body unimplemented.
func stubThrow(f *rules.File, s *sitter.Node) bool {
	return s.Kind() == "throw_statement" && (notImplemented.MatchString(f.Text(s)) || rules.MarkedLiteral(f, s, "string_literal", "verbatim_string_literal"))
}

// stubBody reports production methods whose whole body is
// `throw new NotImplementedException()`, another exception with a
// not-implemented message, or a TODO comment.
func stubBody(c *rules.Context) {
	c.EachNode(true, []string{"method_declaration", "local_function_statement"}, func(f *rules.File, n *sitter.Node) {
		body := n.ChildByFieldName("body")
		if body == nil || body.Kind() != "block" {
			return
		}
		stmts := rules.Code(body)
		if len(stmts) == 1 && stubThrow(f, stmts[0]) || rules.TodoOnly(f, body, stmts) {
			c.ReportStub(f, rules.Stub{Decl: n, Body: body, Stmts: stmts}, symbol(f, body))
		}
	})
}
