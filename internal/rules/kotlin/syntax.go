package kotlin

import (
	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/rules"
)

// syntax names the statement and branch kinds the shared readability checks
// read.
var syntax = &rules.Syntax{If: "if_expression", Return: "return_expression", Throw: "throw_expression",
	Blocks: map[string]bool{"block": true}, Symbol: symbol}

func init() {
	syntax.Switches = []string{"when_expression"}
	syntax.Arms = arms
	syntax.Decl = decl
}

// arms are a when's entries. An `is` entry smart-casts its subject, so its
// code means something else in another entry: it is not merged.
func arms(_ *rules.File, n *sitter.Node) []rules.Arm {
	var out []rules.Arm
	for _, e := range rules.Named(n) {
		if e.Kind() != "when_entry" {
			continue
		}
		a := rules.Arm{At: e, Default: rules.HasChild(e, "else"), Skip: rules.Contains(e, "type_test")}
		if kids := rules.Named(e); len(kids) > 0 {
			a.Body = syntax.Stmts(kids[len(kids)-1])
		}
		out = append(out, a)
	}
	return out
}

// decl reads `val x = v` (var) with one name, no type, no delegate and no
// accessors.
func decl(f *rules.File, s *sitter.Node) (string, *sitter.Node, bool) {
	if s.Kind() != "property_declaration" || rules.Contains(s, "property_delegate", "getter", "setter") {
		return "", nil, false
	}
	var name, val *sitter.Node
	for _, ch := range rules.Named(s) {
		switch ch.Kind() {
		case "modifiers":
		case "variable_declaration":
			parts := rules.Named(ch)
			if len(parts) != 1 || parts[0].Kind() != "identifier" {
				return "", nil, false
			}
			name = parts[0]
		default:
			val = ch
		}
	}
	if name == nil || val == nil {
		return "", nil, false
	}
	return f.Text(name), val, true
}
