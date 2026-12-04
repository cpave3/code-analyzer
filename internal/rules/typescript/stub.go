package typescript

import (
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/rules"
)

// named reports callables a stub finding can name: declarations, methods,
// and functions assigned to a variable.
func named(n *sitter.Node) bool {
	switch n.Kind() {
	case "function_declaration", "generator_function_declaration", "method_definition":
		return true
	case "arrow_function", "function_expression", "function":
		return n.Parent() != nil && n.Parent().Kind() == "variable_declarator"
	}
	return false
}

// stubThrow reports `throw new …Error("…not implemented…")`.
func stubThrow(f *rules.File, s *sitter.Node) bool {
	return s.Kind() == "throw_statement" && strings.HasPrefix(f.Text(s), "throw new ") && rules.MarkedLiteral(f, s, "string", "template_string")
}

var callableKinds = []string{"function_declaration", "generator_function_declaration", "method_definition", "arrow_function", "function_expression", "function"}

// stubBody reports production callables whose whole body is
// `throw new Error("not implemented")` or a TODO comment.
func stubBody(c *rules.Context) {
	c.EachNode(true, callableKinds, func(f *rules.File, n *sitter.Node) {
		body := n.ChildByFieldName("body")
		if !named(n) || body == nil || body.Kind() != "statement_block" {
			return
		}
		stmts := rules.Code(body)
		name := symbol(f, body)
		stub := len(stmts) == 1 && stubThrow(f, stmts[0]) || rules.TodoOnly(f, body, stmts)
		if name != "" && stub {
			c.ReportStub(f, rules.Stub{Decl: n, Body: body, Stmts: stmts}, name)
		}
	})
}
