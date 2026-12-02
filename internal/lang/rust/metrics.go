package rust

import (
	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/lang/sitterutil"
)

// letElse is a let declaration with an else block (let Some(x) = y else
// { return; }): a conditional like an if.
func letElse(n *sitter.Node) bool {
	return n.Kind() == "let_declaration" && n.ChildByFieldName("alternative") != nil
}

// cognitiveSpec is Rust for cognitive complexity (SonarSource): if and if
// let (an else-if or else adds 1 without nesting); match as a whole; while,
// while let, loop and for; let-else; a run of like && or ||; a labelled
// break or continue; direct recursion. Closures and nested fns raise the
// nesting level. `?` is free: it is an early return, like a guard clause's
// return. Macro arguments are token trees and add nothing.
var cognitiveSpec = &sitterutil.CognitiveSpec{
	If:          "if_expression",
	ElseClause:  "else_clause",
	Nesting:     sitterutil.Kinds("match_expression", "while_expression", "loop_expression", "for_expression"),
	Functions:   sitterutil.Kinds("closure_expression", "function_item"),
	Jump:        labelled,
	Logical:     func(n *sitter.Node) string { return sitterutil.Operator(n, "&&", "||") },
	Call:        "call_expression",
	Parens:      "parenthesized_expression",
	Conditional: letElse,
	Callee:      callee,
}

// callee is what a call calls, its explicit generic arguments left out
// (f::<T>(x) calls f).
func callee(call *sitter.Node) *sitter.Node {
	fn := call.ChildByFieldName("function")
	if fn != nil && fn.Kind() == "generic_function" {
		return fn.ChildByFieldName("function")
	}
	return fn
}

// labelled: break 'outer or continue 'outer.
func labelled(n *sitter.Node) bool {
	if k := n.Kind(); k != "break_expression" && k != "continue_expression" {
		return false
	}
	for i := uint(0); i < n.NamedChildCount(); i++ {
		if n.NamedChild(i).Kind() == "label" {
			return true
		}
	}
	return false
}

var nestingKinds = map[string]bool{
	"if_expression": true, "match_expression": true, "while_expression": true, "loop_expression": true, "for_expression": true,
	"closure_expression": true, "function_item": true,
}

var measureSpec = &sitterutil.MeasureSpec{
	Decision: func(n *sitter.Node) bool {
		switch n.Kind() {
		case "if_expression", "while_expression", "for_expression", "try_expression":
			return true
		case "let_declaration":
			return letElse(n)
		case "match_arm":
			// a bare `_` arm without a guard is the default, not a decision
			pat := n.ChildByFieldName("pattern")
			return pat == nil || !(pat.ChildCount() == 1 && pat.Child(0).Kind() == "_")
		}
		return sitterutil.LogicalOp(n, "&&", "||")
	},
	Statement: func(kind string) bool { return kind == "expression_statement" || kind == "let_declaration" },
	Nests: func(n *sitter.Node) bool {
		// an else-if continues the chain rather than nesting deeper
		return nestingKinds[n.Kind()] && !(n.Kind() == "if_expression" && n.Parent() != nil && n.Parent().Kind() == "else_clause")
	},
}
