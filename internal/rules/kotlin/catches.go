package kotlin

import (
	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/rules"
)

// catchParts are a catch block's exception name and its block.
func catchParts(f *rules.File, n *sitter.Node) (name string, body *sitter.Node) {
	for _, ch := range rules.Named(n) {
		switch {
		case ch.Kind() == "identifier" && name == "":
			name = f.Text(ch)
		case ch.Kind() == "block":
			body = ch
		}
	}
	return name, body
}

// throwsName reports a statement that is `throw <name>`.
func throwsName(f *rules.File, s *sitter.Node, name string) bool {
	if s.Kind() != "throw_expression" || name == "" {
		return false
	}
	v := rules.Named(s)
	return len(v) == 1 && v[0].Kind() == "identifier" && f.Text(v[0]) == name
}

// uselessCatch reports the last catch of a try when it only rethrows.
func uselessCatch(c *rules.Context) {
	c.EachNode(false, []string{"catch_block"}, func(f *rules.File, n *sitter.Node) {
		for s := n.NextNamedSibling(); s != nil; s = s.NextNamedSibling() {
			if s.Kind() == "catch_block" {
				return
			}
		}
		name, body := catchParts(f, n)
		if stmts := statements(body); body == nil || len(stmts) != 1 || !throwsName(f, stmts[0], name) {
			return
		}
		c.At(f, n, symbol(f, n), "useless-catch:"+rules.Hash(rules.Tokens(f, n.Parent())),
			"the catch only rethrows `"+name+"`: without it the exception propagates the same way. Remove the catch", "")
	})
}

// logAndRethrow reports catch blocks that log the exception and rethrow it
// unchanged.
func logAndRethrow(c *rules.Context) {
	c.EachNode(false, []string{"catch_block"}, func(f *rules.File, n *sitter.Node) {
		name, body := catchParts(f, n)
		stmts := statements(body)
		k := len(stmts)
		if body == nil || k < 2 || logs(f, stmts) != k-1 || !throwsName(f, stmts[k-1], name) {
			return
		}
		c.At(f, n, symbol(f, n), "log-rethrow:"+rules.Hash(rules.Tokens(f, n)),
			"the catch logs `"+name+"` and rethrows it unchanged: whoever handles it upstream will likely log it again. Log it here and handle it, or rethrow it (with context added), not both", "")
	})
}
