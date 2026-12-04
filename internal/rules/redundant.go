package rules

import (
	"fmt"
	"regexp"

	sitter "github.com/tree-sitter/go-tree-sitter"
)

// A boolean is redundant where the condition already is the value:
// `if c { return true } else { return false }` (or an if that returns true
// followed by `return false`), an if expression or ternary that gives true
// or false, and, in languages without nullable or truthy booleans, a
// comparison with a literal (`x == true`). SonarSource's S1126 and S1125.
// Go is not read for comparisons: an interface value (a decoded JSON map's
// m["k"]) is tested that way, and nothing here knows types.

// RedundantBooleans reports booleans spelled out where the condition, or its
// negation, is the value.
func RedundantBooleans(c *Context, s *Syntax) {
	kinds := []string{s.If}
	if s.Ternary != "" {
		kinds = append(kinds, s.Ternary)
	}
	if s.CompareLiterals {
		kinds = append(kinds, "binary_expression")
	}
	c.EachNode(false, kinds, func(f *File, n *sitter.Node) {
		var msg string
		switch n.Kind() {
		case s.If:
			msg = s.redundantIf(f, n)
		case s.Ternary:
			msg = s.redundantTernary(f, n)
		default:
			msg = literalComparison(f, n)
		}
		if msg != "" {
			c.AtNode(f, n, s.Symbol, "redundant-boolean:"+Hash(Tokens(f, n)), msg, "")
		}
	})
}

var simpleExpr = regexp.MustCompile(`^[\w.$]+(?:\([^()]*\))?$`)

// negate is !c, with parentheses unless c is a name, a member or a call.
func negate(c string) string {
	if simpleExpr.MatchString(c) {
		return "!" + c
	}
	return "!(" + c + ")"
}

// value is the condition text for when it gives b: itself, or negated.
func value(cond string, b bool) string {
	if b {
		return cond
	}
	return negate(cond)
}

// boolOps are the operators whose result is a boolean.
var boolOps = map[string]bool{"==": true, "===": true, "!=": true, "!==": true, "<": true, ">": true, "<=": true, ">=": true, "instanceof": true, "in": true}

// boolean reports a condition that is a boolean whatever its operands are:
// a comparison, or a negation.
func boolean(f *File, n *sitter.Node) bool {
	n = Unparen(n)
	switch n.Kind() {
	case "unary_expression":
		op := n.ChildByFieldName("operator")
		return op != nil && f.Text(op) == "!"
	case "binary_expression":
		op := n.ChildByFieldName("operator")
		return op != nil && boolOps[f.Text(op)]
	}
	return false
}

// coerce says how to keep a non-boolean condition's meaning, when the
// language has truthiness and the condition is not already a boolean.
func (s *Syntax) coerce(f *File, n *sitter.Node, cond string, b bool) string {
	if s.Coerce == "" || !b || boolean(f, n) {
		return ""
	}
	return fmt.Sprintf(" (`%s` if it is not a boolean)", fmt.Sprintf(s.Coerce, cond))
}

// condition is an if's or ternary's condition as text, outer parentheses
// left out; "" when it is not a plain expression (an if let, an if with an
// initializer).
func condition(f *File, n, cond *sitter.Node) string {
	if cond == nil || n.ChildByFieldName("initializer") != nil {
		return ""
	}
	switch cond.Kind() {
	case "let_condition", "let_chain":
		return ""
	}
	return Norm(f.Text(Unparen(cond)))
}

func (s *Syntax) redundantIf(f *File, n *sitter.Node) string {
	cond, then, els := s.IfParts(n)
	c := condition(f, n, cond)
	v1, ret := s.Yield(then)
	b1, ok := BoolLit(f, v1)
	if c == "" || !ok {
		return ""
	}
	if els != nil {
		v2, ret2 := s.Yield(els)
		b2, ok := BoolLit(f, v2)
		if els.Kind() == s.If || !ok || ret != ret2 || b1 == b2 {
			return ""
		}
		if ret {
			return fmt.Sprintf("`if %s` returns %v, otherwise %v: return the condition itself (`return %s`)%s", c, b1, !b1, value(c, b1), s.coerce(f, cond, c, b1))
		}
		return fmt.Sprintf("`if %s` gives %v, otherwise %v: the if is the condition itself (`%s`)%s", c, b1, !b1, value(c, b1), s.coerce(f, cond, c, b1))
	}
	if !ret || s.guardBefore(f, n) {
		return ""
	}
	if b2, ok := s.finalLiteral(f, NextCode(n)); ok && b2 != b1 {
		return fmt.Sprintf("`if %s` returns %v and the next statement returns %v: return the condition itself (`return %s`)%s", c, b1, b2, value(c, b1), s.coerce(f, cond, c, b1))
	}
	return ""
}

// guardBefore reports an if right after another if that returns a boolean
// literal: the last of a chain of guards, which reads best as the others do.
func (s *Syntax) guardBefore(f *File, n *sitter.Node) bool {
	if p := n.Parent(); p != nil && p.Kind() == "expression_statement" {
		n = p
	}
	prev := n.PrevNamedSibling()
	for prev != nil && IsComment(prev.Kind()) {
		prev = prev.PrevNamedSibling()
	}
	if prev = Expr(prev); prev == nil || prev.Kind() != s.If {
		return false
	}
	_, then, _ := s.IfParts(prev)
	v, ret := s.Yield(then)
	_, ok := BoolLit(f, v)
	return ret && ok
}

// finalLiteral reads a statement as `return true|false`, or (Rust) a block's
// last expression true or false.
func (s *Syntax) finalLiteral(f *File, next *sitter.Node) (bool, bool) {
	if next == nil {
		return false, false
	}
	if e := Expr(next); e.Kind() == s.Return {
		return BoolLit(f, s.ReturnValue(e))
	}
	if s.Tails && next.Kind() != "expression_statement" && NextCode(next) == nil {
		return BoolLit(f, next)
	}
	return false, false
}

func (s *Syntax) redundantTernary(f *File, n *sitter.Node) string {
	cond := n.ChildByFieldName("condition")
	c := condition(f, n, cond)
	b1, ok1 := BoolLit(f, n.ChildByFieldName("consequence"))
	b2, ok2 := BoolLit(f, n.ChildByFieldName("alternative"))
	if c == "" || !ok1 || !ok2 || b1 == b2 {
		return ""
	}
	return fmt.Sprintf("`%s ? %v : %v` is the condition itself: write `%s`%s", c, b1, b2, value(c, b1), s.coerce(f, cond, c, b1))
}

// literalComparison reads `x == true`, `false != x` and the like.
func literalComparison(f *File, n *sitter.Node) string {
	op, l, r := n.ChildByFieldName("operator"), n.ChildByFieldName("left"), n.ChildByFieldName("right")
	if op == nil || l == nil || r == nil {
		return ""
	}
	eq := f.Text(op) == "=="
	if !eq && f.Text(op) != "!=" {
		return ""
	}
	lit, ok := BoolLit(f, r)
	x := l
	if !ok {
		lit, ok = BoolLit(f, l)
		x = r
	}
	if !ok {
		return ""
	}
	if _, both := BoolLit(f, x); both || x.Kind() == "index_expression" {
		return "" // an index of a dynamic value (serde_json's Value[...] == true) is not a bool
	}
	xs := Norm(f.Text(x))
	return fmt.Sprintf("`%s` compares with a boolean literal: write `%s`", Norm(f.Text(n)), value(xs, lit == eq))
}
