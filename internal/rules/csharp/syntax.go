package csharp

import (
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/rules"
)

// syntax names the statement and branch kinds the shared readability checks
// read.
var syntax = &rules.Syntax{If: "if_statement", Return: "return_statement", Throw: "throw_statement", Ternary: "conditional_expression",
	Blocks: map[string]bool{"block": true}, Symbol: symbol}

func init() {
	syntax.Switches = []string{"switch_statement"}
	syntax.Arms = arms
	syntax.Decl = decl
}

// binding are label parts that bind a name or guard the case: such a
// section cannot be merged with another.
var binding = []string{"declaration_pattern", "var_pattern", "recursive_pattern", "when_clause", "declaration_expression"}

// arms are a switch statement's sections, a final break left out.
func arms(_ *rules.File, n *sitter.Node) []rules.Arm {
	var out []rules.Arm
	for _, sec := range rules.Named(n.ChildByFieldName("body")) {
		if sec.Kind() != "switch_section" {
			continue
		}
		a := rules.Arm{At: sec, Default: rules.HasChild(sec, "default")}
		for _, ch := range rules.Named(sec) {
			switch {
			case strings.HasSuffix(ch.Kind(), "_statement") || ch.Kind() == "block":
				a.Body = append(a.Body, ch)
			case rules.Contains(ch, binding...):
				a.Skip = true
			}
		}
		if len(a.Body) == 1 && a.Body[0].Kind() == "block" {
			a.Body = rules.Code(a.Body[0])
		}
		if k := len(a.Body); k > 0 && a.Body[k-1].Kind() == "break_statement" {
			a.Body = a.Body[:k-1]
		}
		out = append(out, a)
	}
	return out
}

// decl reads `var x = v;` with one name: an explicit type may convert the
// value, and `using var` disposes it.
func decl(f *rules.File, s *sitter.Node) (string, *sitter.Node, bool) {
	if s.Kind() != "local_declaration_statement" || rules.HasChild(s, "using") || rules.HasChild(s, "await") {
		return "", nil, false
	}
	vd := rules.Named(s)
	if len(vd) != 1 || vd[0].Kind() != "variable_declaration" {
		return "", nil, false
	}
	t := vd[0].ChildByFieldName("type")
	var decls []*sitter.Node
	for _, ch := range rules.Named(vd[0]) {
		if ch.Kind() == "variable_declarator" {
			decls = append(decls, ch)
		}
	}
	if t == nil || t.Kind() != "implicit_type" || len(decls) != 1 {
		return "", nil, false
	}
	parts := rules.Named(decls[0])
	name := decls[0].ChildByFieldName("name")
	if name == nil || len(parts) != 2 || name.Kind() != "identifier" {
		return "", nil, false
	}
	return f.Text(name), parts[1], true
}
