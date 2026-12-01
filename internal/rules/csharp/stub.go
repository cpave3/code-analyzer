package csharp

import (
	"regexp"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/rules"
)

var notImplemented = regexp.MustCompile(`^throw new (?:System\.)?NotImplementedException\b`)

// stubBody reports production methods whose whole body is
// `throw new NotImplementedException()`, another exception with a
// not-implemented message, or a TODO comment.
func stubBody(c *rules.Context) {
	for _, f := range c.Files {
		if f.Test() {
			continue
		}
		rules.Walk(f.Root(), func(n *sitter.Node) bool {
			if n.Kind() != "method_declaration" && n.Kind() != "local_function_statement" {
				return true
			}
			body := n.ChildByFieldName("body")
			if body == nil || body.Kind() != "block" {
				return true
			}
			var stmts []*sitter.Node
			for _, s := range rules.Named(body) {
				if s.Kind() != "comment" {
					stmts = append(stmts, s)
				}
			}
			stub := len(stmts) == 1 && stmts[0].Kind() == "throw_statement" &&
				(notImplemented.MatchString(f.Text(stmts[0])) || rules.MarkedLiteral(f, stmts[0], "string_literal", "verbatim_string_literal"))
			if stub || rules.TodoOnly(f, body, stmts) {
				c.ReportStub(f, rules.Stub{Decl: n, Body: body, Stmts: stmts}, symbol(f, body))
			}
			return true
		})
	}
}
