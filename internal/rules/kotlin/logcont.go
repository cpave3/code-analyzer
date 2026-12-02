package kotlin

import (
	"fmt"
	"regexp"

	sitter "github.com/tree-sitter/go-tree-sitter"

	lkt "github.com/cameron/code-evaluator/internal/lang/kotlin"
	"github.com/cameron/code-evaluator/internal/rules"
)

// logCallee matches what a logging call calls: print/println, System.out
// and System.err, an exception's printStackTrace, Android Log, Timber, and
// a log or logger value's members.
var logCallee = regexp.MustCompile(`^(?:println|print|System\.(?:out|err)\.print(?:ln)?|(?:\w+\.)*_?(?:[lL]og(?:ger)?|LOG(?:GER)?|Timber)\.\w+|\w+\.printStackTrace)$`)

// logs counts the logging calls a list of statements starts with.
func logs(f *rules.File, stmts []*sitter.Node) int {
	n := 0
	for n < len(stmts) && stmts[n].Kind() == "call_expression" && logCallee.MatchString(f.Text(lkt.Callee(stmts[n]))) {
		n++
	}
	return n
}

// catchVerdict says what a catch block does after logging: "" unless it
// only logs and the code after the try carries on, or logs and then returns
// or yields a constant other than false (false tells the caller it failed).
func catchVerdict(f *rules.File, try *sitter.Node, stmts []*sitter.Node) string {
	n := logs(f, stmts)
	switch {
	case n == 0:
		return ""
	case n == len(stmts) && !valueUsed(try) && rules.Followed(try):
		return "execution continues"
	case n == len(stmts)-1:
		last := stmts[n]
		v := last
		if last.Kind() == "return_expression" {
			vals := returnValue(last)
			if len(vals) != 1 {
				return ""
			}
			v = vals[0]
		} else if !valueUsed(try) {
			return ""
		}
		if constant(f, v) && f.Text(v) != "false" {
			what := "returned"
			if last.Kind() != "return_expression" {
				what = "used as the try's value"
			}
			return "a constant (`" + rules.Norm(f.Text(v)) + "`) is " + what
		}
	}
	return ""
}

// logAndContinue reports catch blocks that only log the exception while the
// code after the try carries on, or log it and return a constant; and
// runCatching { }.onFailure { log } dropped before more statements.
func logAndContinue(c *rules.Context) {
	c.EachNode(false, []string{"catch_block", "call_expression"}, func(f *rules.File, n *sitter.Node) {
		if n.Kind() == "call_expression" {
			onFailureLogs(c, f, n)
			return
		}
		body, try := catchBody(n), n.Parent()
		if body == nil || try == nil || try.Kind() != "try_expression" || firstOf(try, "finally_block") != nil {
			return // a finally block may be what handles the failure
		}
		if what := catchVerdict(f, try, statements(body)); what != "" {
			c.AtNode(f, n, symbol, "logcont:"+rules.Norm(f.Text(body)), fmt.Sprintf("the catch block only logs: the error is logged and %s as if the try block succeeded. Rethrow, return or handle the error", what), "")
		}
	})
}

func onFailureLogs(c *rules.Context, f *rules.File, n *sitter.Node) {
	nm, obj := callee(f, n)
	l := lambdaArg(n)
	if nm != "onFailure" || l == nil || obj == nil || runCatchingRoot(f, obj) == nil || !rules.Followed(n) || !discarded(n) {
		return
	}
	if stmts := statements(l); len(stmts) > 0 && logs(f, stmts) == len(stmts) {
		c.AtNode(f, n, symbol, "logcont:onFailure:"+rules.Norm(f.Text(l)), "runCatching { }.onFailure only logs: the error is logged and execution continues as if the block succeeded. Rethrow, return or handle the error", "")
	}
}
