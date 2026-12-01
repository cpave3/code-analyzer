package golang

import (
	"fmt"
	"regexp"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/rules"
)

// logFunc matches logging calls that return: the standard log package's
// Print family (not Fatal or Panic), slog, fmt's Print family, and the
// Debug/Info/Warn/Error/Print/Log methods of a value named log or logger.
var logFunc = regexp.MustCompile(`^(?:log\.Print(?:f|ln)?|slog\.(?:Debug|Info|Warn|Error|Log)(?:Context)?|fmt\.Print(?:f|ln)?|(?:\w+\.)*(?:log|logger|Logger)\.(?:Debug|Info|Warn|Warning|Error|Print|Log)\w*)$`)

var fprint = regexp.MustCompile(`^fmt\.Fprint(?:f|ln)?$`)

// logCall reports whether a statement is only a logging call.
func logCall(f *rules.File, s *sitter.Node) bool {
	if s.Kind() != "expression_statement" {
		return false
	}
	call := rules.Named(s)
	if len(call) != 1 || call[0].Kind() != "call_expression" {
		return false
	}
	fn := f.Text(call[0].ChildByFieldName("function"))
	if logFunc.MatchString(fn) {
		return true
	}
	args := rules.Named(call[0].ChildByFieldName("arguments"))
	return fprint.MatchString(fn) && len(args) > 0 && (f.Text(args[0]) == "os.Stderr" || f.Text(args[0]) == "os.Stdout")
}

// zeroValue reports a return value that carries nothing: nil, a literal,
// an empty composite literal.
func zeroValue(f *rules.File, n *sitter.Node) bool {
	switch n.Kind() {
	case "nil", "true", "false", "int_literal", "float_literal", "interpreted_string_literal", "raw_string_literal":
		return true
	case "composite_literal":
		b := n.ChildByFieldName("body")
		return b != nil && len(rules.Named(b)) == 0
	}
	return false
}

// nilReturn reports `return nil` or `return <zero values>, nil`.
func nilReturn(f *rules.File, s *sitter.Node) bool {
	if s.Kind() != "return_statement" {
		return false
	}
	vals := rules.Named(s)
	if len(vals) != 1 {
		return false
	}
	exprs := []*sitter.Node{vals[0]}
	if vals[0].Kind() == "expression_list" {
		exprs = rules.Named(vals[0])
	}
	if len(exprs) == 0 || exprs[len(exprs)-1].Kind() != "nil" {
		return false
	}
	for _, e := range exprs {
		if !zeroValue(f, e) {
			return false
		}
	}
	return true
}

// failedCall names the call whose error an `if err != nil` checks: in the
// if's initializer, or the statement before it that assigns the error.
func failedCall(f *rules.File, ifs *sitter.Node, name string) string {
	src := ifs.ChildByFieldName("initializer")
	if src == nil {
		if prev := ifs.PrevNamedSibling(); prev != nil && (prev.Kind() == "short_var_declaration" || prev.Kind() == "assignment_statement") &&
			prev.ChildByFieldName("left") != nil && rules.CountIdents(f, prev.ChildByFieldName("left"), map[string]bool{"identifier": true})[name] > 0 {
			src = prev.ChildByFieldName("right")
		}
	}
	var call string
	if src != nil {
		rules.Walk(src, func(c *sitter.Node) bool {
			if call == "" && c.Kind() == "call_expression" {
				call = f.Text(c.ChildByFieldName("function"))
			}
			return call == ""
		})
	}
	if call == "" {
		return "the operation"
	}
	return "`" + call + "`"
}

// nextStatement reports whether a statement is followed by another in its
// block.
func nextStatement(n *sitter.Node) bool {
	for s := n.NextNamedSibling(); s != nil; s = s.NextNamedSibling() {
		if s.Kind() != "comment" {
			return true
		}
	}
	return false
}

// logAndContinue reports `if err != nil` branches that only log the error
// and let execution continue, or log it and return nil as the error.
func logAndContinue(c *rules.Context) {
	for _, f := range c.Files {
		rules.Walk(f.Root(), func(n *sitter.Node) bool {
			if n.Kind() != "if_statement" || n.ChildByFieldName("alternative") != nil {
				return true
			}
			name := errNotNil(f, n.ChildByFieldName("condition"))
			cons := n.ChildByFieldName("consequence")
			if name == "" || cons == nil {
				return true
			}
			stmts := statements(cons)
			logs := 0
			for logs < len(stmts) && logCall(f, stmts[logs]) {
				logs++
			}
			var what string
			switch {
			case logs == 0:
				return true
			case logs == len(stmts) && nextStatement(n):
				what = "execution continues"
			case logs == len(stmts)-1 && nilReturn(f, stmts[logs]):
				fn := rules.Ancestor(n, "function_declaration", "method_declaration", "func_literal")
				if fn == nil || !returnsError(f, fn) {
					return true
				}
				what = "the function returns a nil error"
			default:
				return true
			}
			sym := funcName(f, n)
			c.At(f, n, sym, "logcont:"+name+"|"+rules.Norm(f.Text(cons)),
				fmt.Sprintf("`if %s != nil` only logs: the error is logged and %s as if %s succeeded. Return or handle the error", name, what, failedCall(f, n, name)), "")
			return true
		})
	}
}
