package golang

import (
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/rules"
)

// statements are a block's statements, comments left out.
func statements(block *sitter.Node) []*sitter.Node {
	var out []*sitter.Node
	for _, c := range rules.Named(block) {
		switch c.Kind() {
		case "comment":
		case "statement_list":
			out = append(out, statements(c)...)
		default:
			out = append(out, c)
		}
	}
	return out
}

var goStrings = []string{"interpreted_string_literal", "raw_string_literal"}

// stubStatement reports a not-implemented statement: panic("not
// implemented"), or a return of errors.New / fmt.Errorf with such a message.
func stubStatement(f *rules.File, s *sitter.Node) bool {
	text := f.Text(s)
	switch {
	case s.Kind() == "expression_statement" && strings.HasPrefix(text, "panic("):
	case s.Kind() == "return_statement" && (strings.Contains(text, "errors.New(") || strings.Contains(text, "fmt.Errorf(")):
	default:
		return false
	}
	return rules.MarkedLiteral(f, s, goStrings...)
}

// stubBody reports production functions and methods whose whole body is a
// not-implemented marker or a TODO comment.
func stubBody(c *rules.Context) {
	for _, f := range c.Files {
		if f.Test() {
			continue
		}
		rules.Walk(f.Root(), func(n *sitter.Node) bool {
			if n.Kind() != "function_declaration" && n.Kind() != "method_declaration" {
				return true
			}
			body := n.ChildByFieldName("body")
			if body == nil {
				return false
			}
			stmts := statements(body)
			if len(stmts) == 1 && stubStatement(f, stmts[0]) || rules.TodoOnly(f, body, stmts) {
				c.ReportStub(f, rules.Stub{Decl: n, Body: body, Stmts: stmts}, funcName(f, n))
			}
			return false
		})
	}
}
