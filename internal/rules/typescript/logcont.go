package typescript

import (
	"fmt"
	"regexp"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/rules"
)

// logObject and logMethod: console's logging methods, and those of a value
// named log, logger or logging.
var (
	logObject = regexp.MustCompile(`^(?:console|(?:[\w$]+\.)*(?:log|logger|logging|Logger))$`)
	logMethod = map[string]bool{"log": true, "error": true, "warn": true, "warning": true, "info": true, "debug": true, "trace": true}
)

const continues = "execution continues"

// logCall reports an expression that is only a logging call.
func logCall(f *rules.File, e *sitter.Node) bool {
	if e != nil && e.Kind() == "expression_statement" {
		if es := rules.Named(e); len(es) == 1 {
			e = es[0]
		}
	}
	if e == nil || e.Kind() != "call_expression" {
		return false
	}
	fn := e.ChildByFieldName("function")
	return fn != nil && fn.Kind() == "member_expression" && logObject.MatchString(f.Text(fn.ChildByFieldName("object"))) &&
		logMethod[f.Text(fn.ChildByFieldName("property"))]
}

// handlerVerdict says what a handler's statements do after logging: "" when
// they do anything but log, or log and return a constant. Returning false is
// not reported: it tells the caller the operation failed.
func handlerVerdict(f *rules.File, stmts []*sitter.Node) string {
	logs := 0
	for logs < len(stmts) && logCall(f, stmts[logs]) {
		logs++
	}
	switch {
	case logs == 0:
		return ""
	case logs == len(stmts):
		return continues
	case logs == len(stmts)-1 && stmts[logs].Kind() == "return_statement":
		if vals := rules.Named(stmts[logs]); len(vals) == 1 && constantValue(f, vals[0]) && f.Text(vals[0]) != "false" {
			return "a constant (`" + rules.Norm(f.Text(vals[0])) + "`) is returned"
		}
	}
	return ""
}

// handlerBody is a callback's statements: its block's, or its expression
// body as one.
func handlerBody(fn *sitter.Node) []*sitter.Node {
	body := fn.ChildByFieldName("body")
	if body == nil {
		return nil
	}
	if body.Kind() == "statement_block" {
		return rules.Code(body)
	}
	return []*sitter.Node{body}
}

// promiseUsed reports whether a .catch/.then call's result matters: it is
// awaited with more statements after it, or its value is used (assigned,
// returned, passed on, chained).
func promiseUsed(call *sitter.Node) bool {
	n, awaited := call, false
	for p := n.Parent(); p != nil && (p.Kind() == "await_expression" || p.Kind() == "parenthesized_expression"); p = n.Parent() {
		awaited = awaited || p.Kind() == "await_expression"
		n = p
	}
	p := n.Parent()
	if p == nil {
		return false
	}
	if p.Kind() == "expression_statement" {
		return awaited && rules.Followed(p)
	}
	return true
}

// handler is a catch block (without finally) whose try has statements after
// it: its statements, and what they treat as succeeded.
func catchHandler(n *sitter.Node) ([]*sitter.Node, string, bool) {
	body, try := n.ChildByFieldName("body"), n.Parent()
	if body == nil || try == nil || try.ChildByFieldName("finalizer") != nil {
		return nil, "", false
	}
	return rules.Code(body), "the try block", rules.Followed(try)
}

var callbackKinds = map[string]bool{"arrow_function": true, "function_expression": true, "function": true}

// rejection is the rejection callback of p.catch(cb) or p.then(ok, cb).
func rejection(f *rules.File, call *sitter.Node) *sitter.Node {
	fn := call.ChildByFieldName("function")
	if fn == nil || fn.Kind() != "member_expression" {
		return nil
	}
	args := rules.Named(call.ChildByFieldName("arguments"))
	at := map[string]int{"catch": 0, "then": 1}[f.Text(fn.ChildByFieldName("property"))]
	want := map[string]int{"catch": 1, "then": 2}[f.Text(fn.ChildByFieldName("property"))]
	if want == 0 || len(args) != want || !callbackKinds[args[at].Kind()] {
		return nil
	}
	return args[at]
}

// promiseHandler is a used promise's rejection callback: its statements,
// and the promise it handles.
func promiseHandler(f *rules.File, call *sitter.Node) ([]*sitter.Node, string, bool) {
	cb := rejection(f, call)
	if cb == nil || !promiseUsed(call) {
		return nil, "", false
	}
	what := "`" + rules.Norm(f.Text(call.ChildByFieldName("function").ChildByFieldName("object"))) + "`"
	if r := []rune(what); len(r) > 60 {
		what = string(r[:56]) + "...`"
	}
	return handlerBody(cb), what, true
}

// logAndContinue reports catch blocks and .catch/.then rejection callbacks
// that only log the error, or log it and return a constant, while the code
// after them carries on.
func logAndContinue(c *rules.Context) {
	c.EachNode(false, []string{"catch_clause", "call_expression"}, func(f *rules.File, n *sitter.Node) {
		stmts, what, followed := promiseHandler(f, n)
		if n.Kind() == "catch_clause" {
			stmts, what, followed = catchHandler(n)
		}
		verdict := handlerVerdict(f, stmts)
		if verdict == "" || verdict == continues && !followed {
			return
		}
		c.At(f, n, symbol(f, n), "logcont:"+rules.Norm(f.Text(n.ChildByFieldName("body"))+f.Text(n.ChildByFieldName("arguments"))),
			fmt.Sprintf("the handler only logs: the error is logged and %s as if %s succeeded. Rethrow, return or handle the error", verdict, what), "")
	})
}
