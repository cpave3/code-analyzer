package typescript

import (
	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/rules"
)

// rethrows reports statements that are only `throw <name>`.
func rethrows(f *rules.File, stmts []*sitter.Node, name string) bool {
	if len(stmts) != 1 || stmts[0].Kind() != "throw_statement" || name == "" {
		return false
	}
	v := rules.Named(stmts[0])
	return len(v) == 1 && v[0].Kind() == "identifier" && f.Text(v[0]) == name
}

// caught is the name a catch clause or a rejection callback binds the
// error to, or "".
func caught(f *rules.File, n *sitter.Node) string {
	p := n.ChildByFieldName("parameter")
	if p == nil && n.Kind() != "catch_clause" {
		if ps := rules.Named(n.ChildByFieldName("parameters")); len(ps) == 1 {
			p = ps[0]
			if pat := p.ChildByFieldName("pattern"); pat != nil {
				p = pat
			}
		}
	}
	if p == nil || p.Kind() != "identifier" {
		return ""
	}
	return f.Text(p)
}

// uselessCatch reports catch clauses and .catch/.then rejection callbacks
// whose only statement rethrows the caught error.
func uselessCatch(c *rules.Context) {
	c.EachNode(false, []string{"catch_clause", "call_expression"}, func(f *rules.File, n *sitter.Node) {
		if n.Kind() == "call_expression" {
			cb := rejection(f, n)
			if cb != nil && rethrows(f, handlerBody(cb), caught(f, cb)) {
				c.At(f, cb, symbol(f, n), "useless-catch:"+rules.Hash(rules.Tokens(f, n)),
					"the rejection callback only rethrows `"+caught(f, cb)+"`: the promise rejects the same way without it. Remove the callback", "")
			}
			return
		}
		name := caught(f, n)
		if !rethrows(f, rules.Code(n.ChildByFieldName("body")), name) {
			return
		}
		what := "Remove the catch"
		if try := n.Parent(); try != nil && try.ChildByFieldName("finalizer") == nil {
			what = "Remove the try and catch"
		}
		c.At(f, n, symbol(f, n), "useless-catch:"+rules.Hash(rules.Tokens(f, n.Parent())),
			"the catch only rethrows `"+name+"`: without it the error propagates the same way. "+what, "")
	})
}

// logRethrow reports statements that log, then rethrow the caught name.
func logRethrow(f *rules.File, stmts []*sitter.Node, name string) bool {
	k := len(stmts)
	if k < 2 || !rethrows(f, stmts[k-1:], name) {
		return false
	}
	for _, s := range stmts[:k-1] {
		if !logCall(f, s) {
			return false
		}
	}
	return true
}

// logAndRethrow reports catch clauses and rejection callbacks that log the
// error and rethrow it unchanged.
func logAndRethrow(c *rules.Context) {
	c.EachNode(false, []string{"catch_clause", "call_expression"}, func(f *rules.File, n *sitter.Node) {
		at, name, stmts := n, "", []*sitter.Node(nil)
		if n.Kind() == "call_expression" {
			if cb := rejection(f, n); cb != nil {
				at, name, stmts = cb, caught(f, cb), handlerBody(cb)
			}
		} else {
			name, stmts = caught(f, n), rules.Code(n.ChildByFieldName("body"))
		}
		if logRethrow(f, stmts, name) {
			c.At(f, at, symbol(f, n), "log-rethrow:"+rules.Hash(rules.Tokens(f, at)), rethrowMessage(name), "")
		}
	})
}

func rethrowMessage(name string) string {
	return "the handler logs `" + name + "` and rethrows it unchanged: whoever handles it upstream will likely log it again. " +
		"Log it here and handle it, or rethrow it (with context added), not both"
}
