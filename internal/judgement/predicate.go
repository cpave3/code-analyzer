package judgement

import (
	"regexp"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/rules"
)

// placeholderPredicate matches names that say a predicate is a piece of a
// condition, not what it checks.
var placeholderPredicate = regexp.MustCompile(`(?i)^(cond|condition|check|predicate|pred|guard|clause|test|expr)\d*$`)

// returning are the kinds between a function's body and the condition it
// returns: a return statement and its value list, or an expression body.
var returning = set("return_statement", "return_expression", "jump_expression", "expression_list", "expression_statement", "statement_list", "statements", "block", "function_body")

// namedPredicate reports a callable whose whole body returns one && / ||
// condition, under a name that says what it checks rather than that it is
// a piece. That is what readability/mixed-condition asks for, so it is not
// asked about as a thin wrapper.
func namedPredicate(c *callable) bool {
	name := bare(c.sym.Name)
	if weakName.MatchString(name) || placeholderPredicate.MatchString(name) || c.body == nil {
		return false
	}
	src := c.file.src
	var root *sitter.Node
	rules.Walk(c.body, func(n *sitter.Node) bool {
		if root == nil && rules.ConditionRoot(src, n) {
			root = n
		}
		return root == nil
	})
	if root == nil {
		return false
	}
	for p := root; p.Id() != c.body.Id(); p = p.Parent() {
		if p.Parent() == nil || p.Id() != root.Id() && !rules.Transparent(src, p) && !returning[p.Kind()] {
			return false
		}
	}
	return true
}
