package rust

import (
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	lrust "github.com/cameron/code-evaluator/internal/lang/rust"
	"github.com/cameron/code-evaluator/internal/rules"
)

// ---- tautological assertions ----

var eqAsserts = map[string]bool{"assert_eq": true, "debug_assert_eq": true}
var neAsserts = map[string]bool{"assert_ne": true, "debug_assert_ne": true}

// literalToken: one literal token.
func literalToken(toks []*sitter.Node) bool {
	return len(toks) == 1 && lrust.LiteralKinds[toks[0].Kind()]
}

// effectful: tokens holding a call or macro (a nested delimited group or a
// !), which may be a deliberate determinism check.
func effectful(toks []*sitter.Node) bool {
	for _, t := range toks {
		if t.Kind() == "token_tree" || t.Kind() == "!" {
			return true
		}
	}
	return false
}

// assertionTautology explains why an assertion macro cannot fail, or "".
func assertionTautology(f *rules.File, n *sitter.Node) string {
	name := macroName(f, n)
	as := args(n)
	switch {
	case (name == "assert" || name == "debug_assert") && len(as) >= 1 && tokenText(f, as[0]) == "true":
		return "asserts a constant"
	case len(as) < 2:
		return ""
	case eqAsserts[name] && literalToken(as[0]) && literalToken(as[1]):
		return "compares two literals"
	case eqAsserts[name] && strings.ReplaceAll(tokenText(f, as[0]), " ", "") == strings.ReplaceAll(tokenText(f, as[1]), " ", "") && !effectful(as[0]):
		return "compares " + rules.Norm(tokenText(f, as[0])) + " with itself"
	case neAsserts[name] && literalToken(as[0]) && literalToken(as[1]) && tokenText(f, as[0]) != tokenText(f, as[1]):
		return "compares two different literals"
	}
	return ""
}

func tautological(c *rules.Context) {
	c.EachNode(false, []string{"macro_invocation"}, func(f *rules.File, n *sitter.Node) {
		if !testCode(f, n) {
			return
		}
		why := assertionTautology(f, n)
		if why == "" {
			return
		}
		text := rules.Norm(f.Text(n))
		c.At(f, n, symbol(f, n), "assert:"+text, "`"+text+"` "+why+" and cannot fail", "")
	})
}

// ---- assertions lost in spawned threads and tasks ----

// detached are the modules whose spawn detaches a thread or task:
// thread::spawn, tokio::spawn, task::spawn (tokio, async-std). A scoped
// thread (thread::Scope::spawn, scope.spawn) is joined at the end of its
// scope, which propagates its panic.
var detached = map[string]bool{"thread": true, "tokio": true, "task": true}

// spawn: a call of a detaching spawn, by path.
func spawn(f *rules.File, call *sitter.Node) bool {
	if call == nil || call.Kind() != "call_expression" {
		return false
	}
	segs := lrust.Segments(call.ChildByFieldName("function"), f.Source())
	return len(segs) >= 2 && segs[len(segs)-1] == "spawn" && detached[segs[len(segs)-2]]
}

// asserts: n holds an assertion or a panic.
func asserts(f *rules.File, n *sitter.Node) bool {
	found := false
	rules.Walk(n, func(c *sitter.Node) bool {
		if name := macroName(f, c); strings.HasPrefix(name, "assert") || strings.HasPrefix(name, "debug_assert") || name == "panic" {
			found = true
		}
		return !found
	})
	return found
}

func lostAsync(c *rules.Context) {
	c.EachNode(false, []string{"expression_statement"}, func(f *rules.File, n *sitter.Node) {
		e := statement(n)
		if !spawn(f, e) || !testCode(f, n) || !asserts(f, e.ChildByFieldName("arguments")) {
			return
		}
		text := rules.Norm(f.Text(e))
		c.At(f, n, symbol(f, n), "spawned:"+text, "`"+text+"` asserts in a spawned thread or task whose JoinHandle is dropped: a failure there panics that thread, not the test. Join or await the handle", "")
	})
}
