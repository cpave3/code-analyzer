package golang

import (
	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/rules"
)

// syntax names the statement and branch kinds the shared readability checks
// read.
var syntax = &rules.Syntax{If: "if_statement", Return: "return_statement",
	Blocks: map[string]bool{"block": true, "statement_list": true}, Symbol: funcName}

func init() {
	syntax.Switches = []string{"expression_switch_statement"}
	syntax.Arms = arms
	syntax.Decl = decl
}

// arms are an expression switch's cases. A case that ends in fallthrough
// cannot be merged; a type switch is not read (its cases bind the value to
// different types).
func arms(_ *rules.File, n *sitter.Node) []rules.Arm {
	var out []rules.Arm
	for _, cs := range rules.Named(n) {
		if cs.Kind() != "expression_case" && cs.Kind() != "default_case" {
			continue
		}
		a := rules.Arm{At: cs, Default: cs.Kind() == "default_case"}
		for _, ch := range rules.Named(cs) {
			if ch.Kind() == "statement_list" {
				a.Body = rules.Code(ch)
			}
		}
		if k := len(a.Body); k > 0 && a.Body[k-1].Kind() == "fallthrough_statement" {
			a.Skip = true
		}
		out = append(out, a)
	}
	return out
}

// decl reads `x := v` and `var x = v` with one name and one value.
func decl(f *rules.File, s *sitter.Node) (string, *sitter.Node, bool) {
	var names, values []*sitter.Node
	switch s.Kind() {
	case "short_var_declaration":
		names, values = rules.Named(s.ChildByFieldName("left")), rules.Named(s.ChildByFieldName("right"))
	case "var_declaration":
		specs := rules.Named(s)
		if len(specs) != 1 || specs[0].Kind() != "var_spec" || specs[0].ChildByFieldName("type") != nil {
			return "", nil, false
		}
		for _, ch := range rules.Named(specs[0]) {
			switch ch.Kind() {
			case "identifier":
				names = append(names, ch)
			case "expression_list":
				values = rules.Named(ch)
			}
		}
	}
	if len(names) != 1 || len(values) != 1 || names[0].Kind() != "identifier" || f.Text(names[0]) == "_" {
		return "", nil, false
	}
	return f.Text(names[0]), values[0], true
}
