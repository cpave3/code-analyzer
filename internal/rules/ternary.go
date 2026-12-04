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
	// Tests, for a chain, is the one value every case compares for
	// equality (tile.state in tile.state === "done" ? …): a lookup.
	Tests string
}

// equalities are the operators a lookup case compares with.
var equalities = map[string]bool{"==": true, "===": true}

// sides are the values a condition compares for equality: both sides of
// x === "a" (or x == A, or x is A's x), and for an || of comparisons, the
// sides they share. nil when the condition is something else.
func sides(src []byte, n *sitter.Node) map[string]bool {
	u, negated := unwrap(src, n)
	if negated {
		return nil
	}
	if op, operands := logical(src, u); op == "||" {
		var out map[string]bool
		for i, o := range operands {
			s := sides(src, o)
			if i == 0 {
				out = s
			} else {
				out = shared(out, s)
			}
		}
		return out
	} else if op != "" {
		return nil
	}
	norm := func(n *sitter.Node) string { return strings.Join(strings.Fields(text(src, n)), " ") }
	switch u.Kind() {
	case "binary_expression":
		op, l, r := u.ChildByFieldName("operator"), u.ChildByFieldName("left"), u.ChildByFieldName("right")
		if op != nil && l != nil && r != nil && equalities[text(src, op)] {
			return map[string]bool{norm(l): true, norm(r): true}
		}
	case "is_pattern_expression":
		if e := u.ChildByFieldName("expression"); e != nil {
			return map[string]bool{norm(e): true}
		}
	}
	return nil
}

func shared(a, b map[string]bool) map[string]bool {
	out := map[string]bool{}
	for k := range a {
		if b[k] {
			out[k] = true
		}
	}
	return out
}

// lookupOf is the one value every case of a chain compares, or "".
func lookupOf(src []byte, t *sitter.Node, kind string) string {
	var common map[string]bool
	for first := true; t != nil; first = false {
		s := sides(src, t.ChildByFieldName("condition"))
		if first {
			common = s
		} else {
			common = shared(common, s)
		}
		if len(common) == 0 {
			return ""
		}
		t = directTernary(t.ChildByFieldName("alternative"), kind)
	}
	if len(common) != 1 {
		return ""
	}
	for k := range common {
		return k
	}
	return ""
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
		if chain {
			t.Tests = lookupOf(f.Source(), n, kind)
		}
		h := sha256.Sum256([]byte(strings.Join(strings.Fields(f.Text(n)), " ")))
		c.AtNode(f, n, symbol, "ternary|"+hex.EncodeToString(h[:6]), ternaryMessage(t, kind), "")
	})
}

// lookups say, per language, what a chain on one value should be.
var lookups = map[string]string{
	"ternary_expression":     "a lookup (an object or `Record` from value to result, or a `Map`) or a `switch`",
	"conditional_expression": "a switch expression (`%s switch { … }`) or a `Dictionary` lookup",
}

func ternaryMessage(t Ternary, kind string) string {
	if t.Chain && t.Tests != "" {
		return fmt.Sprintf("a chain of %d ternaries that each compare `%s`: that is a lookup. Write it as %s, so each value and its result read as one entry",
			t.Nested+1, t.Tests, strings.ReplaceAll(lookups[kind], "%s", t.Tests))
	}
	if t.Chain {
		return fmt.Sprintf("a chain of %d ternaries (a ? x : b ? y : z). When its cases are values of one thing, make it a lookup or a switch on that thing; "+
			"otherwise write it as if/else if with early returns, so each case reads on its own line", t.Nested+1)
	}
	return fmt.Sprintf("a ternary with %d more nested in its condition or branches, %d deep: which `:` closes which `?` has to be worked out. "+
		"Write it as if/else with early returns or a switch, or name the inner choice (a local, or a small function named for what it decides)", t.Nested, t.Depth)
}
