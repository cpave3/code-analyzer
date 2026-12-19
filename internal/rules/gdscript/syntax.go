package gdscript

import (
	"fmt"

	sitter "github.com/tree-sitter/go-tree-sitter"

	lgd "github.com/cameron/code-evaluator/internal/lang/gdscript"
	"github.com/cameron/code-evaluator/internal/rules"
)

// syntax names the statement and branch kinds the shared readability checks
// read.
var syntax = &rules.Syntax{If: "if_statement", Elif: "elif_clause", Return: "return_statement",
	Blocks: blocks, Symbol: symbol}

func init() {
	syntax.Switches = []string{"match_statement"}
	syntax.Arms = arms
	syntax.Decl = decl
}

// arms are a match's sections. A section that binds a name (var x) or has
// a guard (when ...) is not merged; `_` is the default.
func arms(f *rules.File, n *sitter.Node) []rules.Arm {
	var out []rules.Arm
	for _, sec := range rules.Named(n.ChildByFieldName("body")) {
		if sec.Kind() != "pattern_section" {
			continue
		}
		a := rules.Arm{At: sec, Default: lgd.Wildcard(sec, f.Source()), Skip: rules.Contains(sec, "pattern_binding", "pattern_guard")}
		a.Body = syntax.Stmts(sec.ChildByFieldName("body"))
		out = append(out, a)
	}
	return out
}

// decl reads `var x = v` with no type (an annotation or := may convert or
// check the value) and no accessors.
func decl(f *rules.File, s *sitter.Node) (string, *sitter.Node, bool) {
	if s.Kind() != "variable_statement" || s.ChildByFieldName("type") != nil || s.ChildByFieldName("setget") != nil {
		return "", nil, false
	}
	name, val := s.ChildByFieldName("name"), s.ChildByFieldName("value")
	if name == nil || val == nil {
		return "", nil, false
	}
	return f.Text(name), val, true
}

// ---- nested ternaries ----

// ternary is GDScript's conditional expression: x if c else y.
const ternary = "conditional_expression"

// direct is the ternary n is, through parentheses, or nil.
func direct(n *sitter.Node) *sitter.Node {
	n = rules.Unparen(n)
	if n != nil && n.Kind() == ternary {
		return n
	}
	return nil
}

// shape counts the ternaries nested in t (in its value, condition or
// alternative, directly), how deep, and whether every one is an
// alternative (a chain: x if a else y if b else z).
func shape(t *sitter.Node) (nested, depth int, chain bool) {
	chain = true
	for _, field := range []string{"left", "condition", "right"} {
		inner := direct(t.ChildByFieldName(field))
		if inner == nil {
			continue
		}
		n, d, c := shape(inner)
		nested += 1 + n
		depth = max(depth, d)
		chain = chain && c && field == "right"
	}
	return nested, depth + 1, chain
}

// nestedIn reports a ternary directly (through parentheses) inside another.
func nestedIn(n *sitter.Node) bool {
	p := n.Parent()
	for p != nil && p.Kind() == "parenthesized_expression" {
		p = p.Parent()
	}
	return p != nil && p.Kind() == ternary
}

func nestedTernary(c *rules.Context) {
	maxChain := c.Config.Defects.NestedTernary.Chain()
	c.EachNode(true, []string{ternary}, func(f *rules.File, n *sitter.Node) {
		if nestedIn(n) {
			return // reported with the outermost
		}
		nested, depth, chain := shape(n)
		if nested == 0 || chain && nested+1 <= maxChain {
			return
		}
		msg := fmt.Sprintf("a ternary with %d more nested in its value, condition or else branch, %d deep: which `else` belongs to which `if` has to be worked out. "+
			"Write it as if/elif with early returns or a match, or name the inner choice (a local, or a small function named for what it decides)", nested, depth)
		if chain {
			msg = fmt.Sprintf("a chain of %d ternaries (x if a else y if b else z). When its cases are values of one thing, make it a match or a Dictionary lookup; "+
				"otherwise write it as if/elif with early returns, so each case reads on its own line", nested+1)
		}
		c.AtNode(f, n, symbol, "ternary|"+rules.Hash(rules.Norm(f.Text(n))), msg, "")
	})
}
