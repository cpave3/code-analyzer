package rules

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"
)

// A ternary is nested when one is the condition, the true branch or the
// false branch of another, directly or in parentheses (ESLint's
// no-nested-ternary reads it the same way). A ternary further inside a
// branch, in a call's arguments, a lambda or a JSX element, is not nested:
// it is its own expression. A chain, where only false branches hold
// ternaries (a ? x : b ? y : z), reads as else-if, so a short one passes.

// Ternary is the shape of one outermost ternary.
type Ternary struct {
	Node *sitter.Node
	// Nested counts the ternaries nested in it, at any level; Depth is the
	// most ternaries on one path, itself included.
	Nested, Depth int
	// Chain: every nested ternary is a false branch.
	Chain bool
}

// ternaryParts are a ternary's condition, true branch and false branch.
var ternaryParts = [3]string{"condition", "consequence", "alternative"}

// directTernary returns the ternary n is, through parentheses, or nil.
func directTernary(n *sitter.Node, kind string) *sitter.Node {
	for n != nil && n.Kind() == "parenthesized_expression" {
		inner := Named(n)
		if len(inner) != 1 {
			return nil
		}
		n = inner[0]
	}
	if n != nil && n.Kind() == kind {
		return n
	}
	return nil
}

// measureTernary walks t's nested ternaries: how many, how deep, and
// whether any is in a condition or a true branch.
func measureTernary(t *sitter.Node, kind string) (nested, depth int, chain bool) {
	chain = true
	for i, field := range ternaryParts {
		inner := directTernary(t.ChildByFieldName(field), kind)
		if inner == nil {
			continue
		}
		n, d, c := measureTernary(inner, kind)
		nested += 1 + n
		depth = max(depth, d)
		chain = chain && c && i == 2
	}
	return nested, depth + 1, chain
}

// outermost reports a ternary that is not directly nested in another.
func outermost(t *sitter.Node, kind string) bool {
	p := t.Parent()
	for p != nil && p.Kind() == "parenthesized_expression" {
		p = p.Parent()
	}
	return p == nil || p.Kind() != kind
}

// NestedTernaries reports outermost ternaries (of the language's kind) with
// another nested in them; a chain only when it is longer than
// defects.nestedTernary.maxChain ternaries.
func NestedTernaries(c *Context, kind string, symbol SymbolOf) {
	maxChain := c.Config.Defects.NestedTernary.Chain()
	c.EachNode(true, []string{kind}, func(f *File, n *sitter.Node) {
		if !outermost(n, kind) {
			return
		}
		nested, depth, chain := measureTernary(n, kind)
		if nested == 0 || chain && nested+1 <= maxChain {
			return
		}
		t := Ternary{Node: n, Nested: nested, Depth: depth, Chain: chain}
		h := sha256.Sum256([]byte(strings.Join(strings.Fields(f.Text(n)), " ")))
		c.AtNode(f, n, symbol, "ternary|"+hex.EncodeToString(h[:6]), ternaryMessage(t), "")
	})
}

func ternaryMessage(t Ternary) string {
	if t.Chain {
		return fmt.Sprintf("a chain of %d ternaries (a ? x : b ? y : z). Write it as if/else if with early returns, a switch or a lookup table, so each case reads on its own line", t.Nested+1)
	}
	return fmt.Sprintf("a ternary with %d more nested in its condition or branches, %d deep: which `:` closes which `?` has to be worked out. "+
		"Write it as if/else with early returns or a switch, or name the inner choice (a local, or a small function named for what it decides)", t.Nested, t.Depth)
}
