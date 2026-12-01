package csharp

import (
	"fmt"
	"regexp"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/rules"
)

// logInvocation matches console, Debug/Trace and logger calls.
var logInvocation = regexp.MustCompile(`^(?:Console(?:\.Error|\.Out)?\.Write(?:Line)?|(?:System\.Diagnostics\.)?(?:Debug|Trace)\.\w+|(?:\w+\.)*_?[lL]og(?:ger)?\.\w+)$`)

func logStatement(f *rules.File, s *sitter.Node) bool {
	if s.Kind() != "expression_statement" {
		return false
	}
	e := rules.Named(s)
	return len(e) == 1 && e[0].Kind() == "invocation_expression" && logInvocation.MatchString(f.Text(e[0].ChildByFieldName("function")))
}

var csConstant = map[string]bool{"null_literal": true, "boolean_literal": true, "integer_literal": true, "real_literal": true, "string_literal": true, "default_expression": true}

// blockOf is a node's block child, or nil.
func blockOf(n *sitter.Node) *sitter.Node {
	for _, ch := range rules.Named(n) {
		if ch.Kind() == "block" {
			return ch
		}
	}
	return nil
}

// catchVerdict says what a catch block does after logging: "" unless it
// only logs and the code after the try carries on, or logs and returns a
// constant.
func catchVerdict(f *rules.File, try *sitter.Node, stmts []*sitter.Node) string {
	logs := 0
	for logs < len(stmts) && logStatement(f, stmts[logs]) {
		logs++
	}
	switch {
	case logs == 0:
		return ""
	case logs == len(stmts) && rules.Followed(try):
		return "execution continues"
	case logs == len(stmts)-1 && stmts[logs].Kind() == "return_statement":
		// Returning false tells the caller the operation failed.
		if vals := rules.Named(stmts[logs]); len(vals) == 1 && csConstant[vals[0].Kind()] && f.Text(vals[0]) != "false" {
			return "a constant (`" + rules.Norm(f.Text(vals[0])) + "`) is returned"
		}
	}
	return ""
}

// logAndContinue reports catch blocks that only log the exception while the
// code after the try carries on, or log it and return a constant.
func logAndContinue(c *rules.Context) {
	c.EachNode(false, []string{"catch_clause"}, func(f *rules.File, n *sitter.Node) {
		body, try := blockOf(n), n.Parent()
		if body == nil || try == nil || try.Kind() != "try_statement" {
			return
		}
		if what := catchVerdict(f, try, rules.Code(body)); what != "" {
			at(c, f, n, "logcont:"+rules.Norm(f.Text(body)), fmt.Sprintf("the catch block only logs: the error is logged and %s as if the try block succeeded. Rethrow, return or handle the error", what), "")
		}
	})
}
