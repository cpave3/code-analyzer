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
// they do anything but log, or log and return a constant.
func handlerVerdict(f *rules.File, stmts []*sitter.Node) string {
	logs := 0
	for logs < len(stmts) && logCall(f, stmts[logs]) {
		logs++
	}
	switch {
	case logs == 0:
		return ""
	case logs == len(stmts):
		return "execution continues"
	case logs == len(stmts)-1 && stmts[logs].Kind() == "return_statement":
		if vals := rules.Named(stmts[logs]); len(vals) == 1 && constantValue(f, vals[0]) {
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
		return blockStatements(body)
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
		return awaited && nextStatement(p)
	}
	return true
}

func nextStatement(n *sitter.Node) bool {
	for s := n.NextNamedSibling(); s != nil; s = s.NextNamedSibling() {
		if s.Kind() != "comment" {
			return true
		}
	}
	return false
}

// logAndContinue reports catch blocks and .catch/.then rejection callbacks
// that only log the error, or log it and return a constant, while the code
// after them carries on.
func logAndContinue(c *rules.Context) {
	for _, f := range c.Files {
		rules.Walk(f.Root(), func(n *sitter.Node) bool {
			var stmts []*sitter.Node
			var what string
			switch n.Kind() {
			case "catch_clause":
				body := n.ChildByFieldName("body")
				try := n.Parent()
				if body == nil || try == nil || try.ChildByFieldName("finalizer") != nil {
					return true
				}
				stmts, what = blockStatements(body), "the try block"
				if v := handlerVerdict(f, stmts); v == "" || v == "execution continues" && !nextStatement(try) {
					return true
				}
			case "call_expression":
				fn := n.ChildByFieldName("function")
				if fn == nil || fn.Kind() != "member_expression" {
					return true
				}
				args := rules.Named(n.ChildByFieldName("arguments"))
				var cb *sitter.Node
				switch f.Text(fn.ChildByFieldName("property")) {
				case "catch":
					if len(args) == 1 {
						cb = args[0]
					}
				case "then":
					if len(args) == 2 {
						cb = args[1]
					}
				}
				if cb == nil || cb.Kind() != "arrow_function" && cb.Kind() != "function_expression" && cb.Kind() != "function" || !promiseUsed(n) {
					return true
				}
				stmts, what = handlerBody(cb), "`"+rules.Norm(f.Text(fn.ChildByFieldName("object")))+"`"
				if r := []rune(what); len(r) > 60 {
					what = string(r[:56]) + "...`"
				}
			default:
				return true
			}
			verdict := handlerVerdict(f, stmts)
			if verdict == "" {
				return true
			}
			sym := symbol(f, n)
			c.At(f, n, sym, "logcont:"+rules.Norm(f.Text(n.ChildByFieldName("body"))+f.Text(n.ChildByFieldName("arguments"))),
				fmt.Sprintf("the handler only logs: the error is logged and %s as if %s succeeded. Rethrow, return or handle the error", verdict, what), "")
			return true
		})
	}
}
