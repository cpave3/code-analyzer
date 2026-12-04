package kotlin

import (
	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/rules"
)

// stubExpression reports a not-implemented marker: TODO(...),
// throw NotImplementedError(...), or another throw or error(...) whose
// message says the body is unimplemented.
func stubExpression(f *rules.File, s *sitter.Node) bool {
	switch s.Kind() {
	case "call_expression":
		nm, obj := callee(f, s)
		if obj != nil {
			return false
		}
		return nm == "TODO" || nm == "error" && rules.MarkedLiteral(f, s, "string_literal")
	case "throw_expression":
		if v := rules.Named(s); len(v) == 1 && v[0].Kind() == "call_expression" {
			if nm, _ := callee(f, v[0]); nm == "NotImplementedError" {
				return true
			}
		}
		return rules.MarkedLiteral(f, s, "string_literal")
	}
	return false
}

// stubBody reports production functions whose whole body, a block or an
// expression, is a not-implemented marker or a TODO comment.
func stubBody(c *rules.Context) {
	c.EachNode(true, []string{"function_declaration"}, func(f *rules.File, n *sitter.Node) {
		body := firstOf(n, "function_body")
		if body == nil {
			return
		}
		stmts := rules.Named(body) // an expression body
		block := firstOf(body, "block")
		if block != nil {
			stmts = rules.Code(block)
		}
		if len(stmts) == 1 && stubExpression(f, stmts[0]) || block != nil && rules.TodoOnly(f, block, stmts) {
			c.ReportStub(f, rules.Stub{Decl: n, Body: body, Stmts: stmts}, symbol(f, body))
		}
	})
}
