package gdscript

import (
	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/lang/sitterutil"
	"github.com/cameron/code-evaluator/internal/model"
)

// measure is a callable body's metrics; name is the callable's own name,
// for direct recursion.
func measure(body *sitter.Node, src []byte, name string, params int) *model.Metrics {
	m := &model.Metrics{Params: params}
	sitterutil.Measure(body, 0, m, measureSpec(src))
	m.Statements = Statements(body)
	m.Cognitive = sitterutil.Cognitive(body, src, name, cognitiveSpec)
	m.Cyclomatic = 1 + m.Decisions
	return m
}

// Logical is a boolean binary operator's operator, the word forms read as
// the symbols (`and` is &&, `or` is ||), or "".
func Logical(n *sitter.Node) string {
	if n.Kind() != "binary_operator" {
		return ""
	}
	switch n.ChildByFieldName("op").Kind() {
	case "and", "&&":
		return "&&"
	case "or", "||":
		return "||"
	}
	return ""
}

// Callee is what a call calls: its first child (the grammar has no
// function field). A method call (obj.f()) is an attribute_call instead.
func Callee(call *sitter.Node) *sitter.Node {
	if call.NamedChildCount() == 0 {
		return nil
	}
	return call.NamedChild(0)
}

// Branches are an if's or elif's body; its elif and else clauses are read
// by kind (an if holds them all as children).
func Branches(n *sitter.Node) (cons, alt *sitter.Node) { return n.ChildByFieldName("body"), nil }

// cognitiveSpec is GDScript for cognitive complexity (SonarSource): if,
// and each elif and else at the if's level; match as a whole (a switch);
// for and while; the ternary (x if c else y); a run of like boolean
// operators (and/&&, or/||); direct recursion. Lambdas raise the nesting
// level. GDScript has no labelled jumps.
var cognitiveSpec = &sitterutil.CognitiveSpec{
	If:         "if_statement",
	ElseIf:     "elif_clause",
	ElseClause: "else_clause",
	Nesting:    sitterutil.Kinds("match_statement", "for_statement", "while_statement", "conditional_expression"),
	Functions:  sitterutil.Kinds("lambda"),
	Jump:       func(*sitter.Node) bool { return false },
	Logical:    Logical,
	Call:       "call", Parens: "parenthesized_expression",
	Branches: Branches, Callee: Callee,
}

var nestingKinds = sitterutil.Kinds("if_statement", "for_statement", "while_statement", "match_statement", "lambda")

// measureSpec counts decisions: if, elif, loops, the ternary, each match
// section but the `_` default, and boolean operators (cyclomatic).
func measureSpec(src []byte) *sitterutil.MeasureSpec {
	return &sitterutil.MeasureSpec{
		Decision: func(n *sitter.Node) bool {
			switch n.Kind() {
			case "if_statement", "elif_clause", "for_statement", "while_statement", "conditional_expression":
				return true
			case "pattern_section":
				return !Wildcard(n, src)
			}
			return Logical(n) != ""
		},
		Statement: func(string) bool { return false }, // counted by Statements
		Nests:     func(n *sitter.Node) bool { return nestingKinds[n.Kind()] },
	}
}

// Wildcard reports a match section whose only pattern is `_`.
func Wildcard(section *sitter.Node, src []byte) bool {
	pats := named(section)
	return len(pats) == 2 && text(pats[0], src) == "_" && pats[1].Kind() == "body"
}

// Statements counts the statements of a callable's bodies (blocks of
// functions, accessors, branches, loops, match sections and lambdas).
func Statements(n *sitter.Node) int {
	count := 0
	sitterutil.Walk(n, func(c *sitter.Node) bool {
		if c.Kind() == "body" {
			count += len(named(c))
		}
		return true
	})
	return count
}
