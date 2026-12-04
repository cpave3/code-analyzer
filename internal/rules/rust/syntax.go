package rust

import (
	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/rules"
)

// syntax names the statement and branch kinds the shared readability checks
// read.
var syntax = &rules.Syntax{If: "if_expression", Return: "return_expression",
	Blocks: map[string]bool{"block": true}, Symbol: symbol, CompareLiterals: true, Tails: true}

func init() {
	syntax.Switches = []string{"match_expression"}
	syntax.Arms = arms
	syntax.Decl = decl
}

// arms are a match's arms. An arm with a guard, or whose pattern binds a
// name, is not merged.
func arms(f *rules.File, n *sitter.Node) []rules.Arm {
	var out []rules.Arm
	for _, arm := range rules.Named(n.ChildByFieldName("body")) {
		if arm.Kind() != "match_arm" {
			continue
		}
		pat, val := arm.ChildByFieldName("pattern"), arm.ChildByFieldName("value")
		if pat == nil || val == nil {
			continue
		}
		a := rules.Arm{At: arm, Default: f.Text(pat) == "_", Skip: pat.ChildByFieldName("condition") != nil || binds(f, pat)}
		a.Body = syntax.Stmts(val)
		out = append(out, a)
	}
	return out
}

// binds reports a pattern that binds a name: a lower-case identifier that
// is not part of a path (constants and variants are capitalised).
func binds(f *rules.File, pat *sitter.Node) bool {
	found := false
	rules.Walk(pat, func(c *sitter.Node) bool {
		if found {
			return false
		}
		if k := c.Kind(); k == "scoped_identifier" || k == "scoped_type_identifier" {
			return false
		}
		if c.Kind() == "identifier" {
			t := f.Text(c)
			found = t != "" && t[0] >= 'a' && t[0] <= 'z'
		}
		return true
	})
	return found
}

// decl reads `let x = v;` (let mut) with one name, no type and no else.
func decl(f *rules.File, s *sitter.Node) (string, *sitter.Node, bool) {
	if s.Kind() != "let_declaration" || s.ChildByFieldName("type") != nil || s.ChildByFieldName("alternative") != nil {
		return "", nil, false
	}
	pat, val := s.ChildByFieldName("pattern"), s.ChildByFieldName("value")
	if pat == nil || val == nil || pat.Kind() != "identifier" {
		return "", nil, false
	}
	return f.Text(pat), val, true
}
