package typescript

import (
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/rules"
)

// blockStatements are a statement block's statements, comments left out.
func blockStatements(block *sitter.Node) []*sitter.Node {
	var out []*sitter.Node
	for _, c := range rules.Named(block) {
		if c.Kind() != "comment" {
			out = append(out, c)
		}
	}
	return out
}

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

// stubBody reports production callables whose whole body is
// `throw new Error("not implemented")` or a TODO comment.
func stubBody(c *rules.Context) {
	for _, f := range c.Files {
		if f.Test() {
			continue
		}
		rules.Walk(f.Root(), func(n *sitter.Node) bool {
			if !named(n) {
				return true
			}
			body := n.ChildByFieldName("body")
			if body == nil || body.Kind() != "statement_block" {
				return true
			}
			stmts := blockStatements(body)
			stub := len(stmts) == 1 && stmts[0].Kind() == "throw_statement" &&
				strings.HasPrefix(f.Text(stmts[0]), "throw new ") && rules.MarkedLiteral(f, stmts[0], "string", "template_string")
			if stub || rules.TodoOnly(f, body, stmts) {
				if name := symbol(f, body); name != "" {
					c.ReportStub(f, rules.Stub{Decl: n, Body: body, Stmts: stmts}, name)
				}
			}
			return true
		})
	}
}
