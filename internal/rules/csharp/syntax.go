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
