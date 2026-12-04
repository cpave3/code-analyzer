package csharp

import (
	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/rules"
)

// caughtName is the name a catch clause gives the exception ("" when it
// declares none).
func caughtName(f *rules.File, n *sitter.Node) string {
	for _, ch := range rules.Named(n) {
		if ch.Kind() == "catch_declaration" {
			return f.Text(ch.ChildByFieldName("name"))
		}
	}
	return ""
}

// rethrow reads a statement as a rethrow of the caught exception: `throw;`
// or `throw e;` for the caught name. It says which.
func rethrow(f *rules.File, s *sitter.Node, name string) (bare, ok bool) {
	if s.Kind() != "throw_statement" {
		return false, false
	}
	v := rules.Named(s)
	if len(v) == 0 {
		return true, true
	}
	return false, len(v) == 1 && name != "" && v[0].Kind() == "identifier" && f.Text(v[0]) == name
}

// laterCatch reports a catch clause of the same try after n.
func laterCatch(n *sitter.Node) bool {
	for s := n.NextNamedSibling(); s != nil; s = s.NextNamedSibling() {
		if s.Kind() == "catch_clause" {
			return true
		}
	}
	return false
}

// uselessCatch reports the last catch of a try when it only rethrows.
func uselessCatch(c *rules.Context) {
	c.EachNode(false, []string{"catch_clause"}, func(f *rules.File, n *sitter.Node) {
		body := blockOf(n)
		if body == nil || rules.HasChild(n, "catch_filter_clause") || laterCatch(n) {
			return
		}
		stmts := rules.Code(body)
		if len(stmts) != 1 {
			return
		}
		name := caughtName(f, n)
		bare, ok := rethrow(f, stmts[0], name)
		if !ok {
			return
		}
		msg := "the catch only rethrows: without it the exception propagates the same way. Remove the catch"
		if !bare {
			msg = "the catch only rethrows `" + name + "`, and `throw " + name + ";` also resets its stack trace: without the catch the exception propagates unchanged. Remove the catch"
		}
		at(c, f, n, "useless-catch:"+rules.Hash(rules.Tokens(f, n.Parent())), msg, "")
	})
}

// logAndRethrow reports catch clauses that log the exception and rethrow
// it unchanged.
func logAndRethrow(c *rules.Context) {
	c.EachNode(false, []string{"catch_clause"}, func(f *rules.File, n *sitter.Node) {
		body := blockOf(n)
		if body == nil {
			return
		}
		stmts := rules.Code(body)
		k := len(stmts)
		if k < 2 {
			return
		}
		name := caughtName(f, n)
		if _, ok := rethrow(f, stmts[k-1], name); !ok {
			return
		}
		for _, s := range stmts[:k-1] {
			if !logStatement(f, s) {
				return
			}
		}
		what := "the exception"
		if name != "" {
			what = "`" + name + "`"
		}
		at(c, f, n, "log-rethrow:"+rules.Hash(rules.Tokens(f, n)),
			"the catch logs "+what+" and rethrows it unchanged: whoever handles it upstream will likely log it again. Log it here and handle it, or rethrow it (with context added), not both", "")
	})
}
