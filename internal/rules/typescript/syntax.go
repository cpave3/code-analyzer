package typescript

import (
	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/rules"
)

// syntax names the statement and branch kinds the shared readability checks
// read.
var syntax = &rules.Syntax{If: "if_statement", Return: "return_statement", Throw: "throw_statement", Ternary: "ternary_expression",
	Blocks: map[string]bool{"statement_block": true}, Symbol: symbol, Coerce: "Boolean(%s)"}

func init() {
	syntax.Switches = []string{"switch_statement"}
	syntax.Arms = arms
}

// arms are a switch's cases, a final break left out. A case with no
// statements shares the next one's; a case that falls through into the next
// cannot be merged.
func arms(_ *rules.File, n *sitter.Node) []rules.Arm {
	var out []rules.Arm
	cases := rules.Named(n.ChildByFieldName("body"))
	for i, cs := range cases {
		a := rules.Arm{At: cs, Default: cs.Kind() == "switch_default"}
		for j := uint(0); j < cs.ChildCount(); j++ {
			if cs.FieldNameForChild(uint32(j)) == "body" && !rules.IsComment(cs.Child(j).Kind()) {
				a.Body = append(a.Body, cs.Child(j))
			}
		}
		if len(a.Body) == 1 && a.Body[0].Kind() == "statement_block" {
			a.Body = rules.Code(a.Body[0])
		}
		k := len(a.Body)
		switch {
		case k > 0 && a.Body[k-1].Kind() == "break_statement":
			a.Body = a.Body[:k-1]
		case k > 0 && i < len(cases)-1 && !exits[a.Body[k-1].Kind()]:
			a.Skip = true
		}
		out = append(out, a)
	}
	return out
}

var exits = map[string]bool{"return_statement": true, "throw_statement": true, "continue_statement": true}
