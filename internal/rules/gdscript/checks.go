package gdscript

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	lgd "github.com/cameron/code-evaluator/internal/lang/gdscript"
	"github.com/cameron/code-evaluator/internal/rules"
)

// callName is the name a call or method call calls: f for f(x), m for
// obj.m(x); "" for anything else.
func callName(f *rules.File, n *sitter.Node) string {
	if n == nil || n.Kind() != "call" && n.Kind() != "attribute_call" {
		return ""
	}
	return f.Text(lgd.Callee(n))
}

// args are a call's argument expressions.
func args(n *sitter.Node) []*sitter.Node { return rules.Named(n.ChildByFieldName("arguments")) }

// receiver is the text of the object a method call is made on (OS in
// OS.get_environment(...)), "" for a plain call.
func receiver(f *rules.File, call *sitter.Node) string {
	if call.Kind() != "attribute_call" {
		return ""
	}
	if prev := call.PrevNamedSibling(); prev != nil {
		return f.Text(prev)
	}
	return ""
}

// ---- dependencies: unresolved resource paths ----

func unresolvedImport(c *rules.Context) {
	roots, have := lgd.Roots(c.AllPaths), map[string]bool{}
	for _, p := range c.AllPaths {
		have[p] = true
	}
	for _, f := range c.Files {
		root := lgd.Root(roots, f.Path)
		for _, imp := range f.Parsed.Imports {
			to := lgd.Resolve(root, f.Path, imp.Path)
			if to == "" || have[to] || imp.Name == "extends" && !strings.Contains(imp.Path, "/") && !strings.HasSuffix(imp.Path, ".gd") {
				continue
			}
			c.Report(rules.Finding{File: f.Path, Line: imp.Line, Key: "path:" + imp.Path,
				Message: fmt.Sprintf("%s names %s, which is not in the repository (%s)", imp.Name, imp.Path, resRoot(root))})
		}
	}
}

func resRoot(root string) string {
	if root == "." {
		return "res:// is the repository root"
	}
	return "res:// is " + root + "/"
}

// ---- lost errors: an error code checked and dropped ----

// errorCheck reports `x != OK` (or Error.OK, either way round).
func errorCheck(f *rules.File, cond *sitter.Node) bool {
	cond = rules.Unparen(cond)
	if cond == nil || cond.Kind() != "binary_operator" || f.Text(cond.ChildByFieldName("op")) != "!=" {
		return false
	}
	ok := func(n *sitter.Node) bool { t := f.Text(n); return t == "OK" || t == "Error.OK" }
	return ok(cond.ChildByFieldName("left")) || ok(cond.ChildByFieldName("right"))
}

func emptyHandler(c *rules.Context) {
	c.EachNode(false, []string{"if_statement"}, func(f *rules.File, n *sitter.Node) {
		body := n.ChildByFieldName("body")
		if !errorCheck(f, n.ChildByFieldName("condition")) || n.ChildByFieldName("alternative") != nil || body == nil || rules.HasComment(body) {
			return
		}
		if stmts := rules.Code(body); len(stmts) == 1 && stmts[0].Kind() == "pass_statement" {
			cond := rules.Norm(f.Text(n.ChildByFieldName("condition")))
			c.AtNode(f, n, symbol, "error-code:"+cond, "`if "+cond+"` only passes: the error code is checked and dropped. Handle it, return it, or report it (push_error)", "")
		}
	})
}

// ---- test oracles ----

var literalKinds = map[string]bool{"string": true, "integer": true, "float": true, "true": true, "false": true, "null": true, "string_name": true}

func literal(n *sitter.Node) bool { return n != nil && literalKinds[n.Kind()] }

// comparisons are the GUT assertions that compare their first two
// arguments; constants the ones that cannot fail on their literal.
var (
	comparisons = map[string]bool{"assert_eq": true, "assert_ne": true, "assert_same": true, "assert_not_same": true, "assert_eq_deep": true, "assert_ne_deep": true,
		"assert_almost_eq": true, "assert_almost_ne": true}
	constants = map[string]string{"assert_true": "true", "assert_false": "false", "assert_null": "null", "assert": "true"}
	// fluent are gdUnit4's comparing methods: assert_that(a).is_equal(b).
	fluent = map[string]bool{"is_equal": true, "is_not_equal": true, "is_same": true, "is_not_same": true}
)

// tautology explains why an assertion call cannot fail, or "".
func tautology(f *rules.File, n *sitter.Node) string {
	name, as := callName(f, n), args(n)
	switch {
	case n.Kind() == "call" && comparisons[name] && len(as) >= 2:
		return rules.Tautology(as[0], as[1], f.Source(), literal, "call", "attribute_call")
	case n.Kind() == "call" && constants[name] != "" && len(as) >= 1 && f.Text(as[0]) == constants[name]:
		return "asserts the literal " + constants[name]
	case n.Kind() == "attribute_call" && fluent[name] && len(as) == 1:
		if subject := n.PrevNamedSibling(); subject != nil && strings.HasPrefix(callName(f, subject), "assert_") && len(args(subject)) == 1 {
			return rules.Tautology(args(subject)[0], as[0], f.Source(), literal, "call", "attribute_call")
		}
	}
	return ""
}

func tautological(c *rules.Context) {
	for _, f := range c.Files {
		if !f.Test() {
			continue
		}
		rules.Walk(f.Root(), func(n *sitter.Node) bool {
			if why := tautology(f, n); why != "" {
				c.AtNode(f, n, symbol, "tautology:"+rules.Hash(rules.Norm(f.Text(n))), "`"+rules.Norm(f.Text(n))+"` cannot fail: it "+why, "")
			}
			return true
		})
	}
}

// asserts reports code that makes a test assertion (GUT's assert_* and
// fail_test, gdUnit4's assert_*, the built-in assert).
var assertName = regexp.MustCompile(`^(?:assert(?:_\w+)?|fail_test|fail)$`)

func asserts(f *rules.File, n *sitter.Node) bool {
	found := false
	rules.Walk(n, func(c *sitter.Node) bool {
		found = found || assertName.MatchString(callName(f, c))
		return !found
	})
	return found
}

// threaded are the calls that run a callable on another thread, and the
// call that waits for it.
var threaded = map[string]string{"start": "wait_to_finish", "add_task": "wait_for_task_completion", "add_group_task": "wait_for_group_task_completion"}

func lostAsync(c *rules.Context) {
	for _, f := range c.Files {
		if !f.Test() {
			continue
		}
		rules.Walk(f.Root(), func(n *sitter.Node) bool {
			wait := threaded[callName(f, n)]
			if wait == "" || n.Kind() != "attribute_call" || !slices.ContainsFunc(args(n), func(a *sitter.Node) bool { return a.Kind() == "lambda" && asserts(f, a) }) {
				return true
			}
			if fn := rules.Ancestor(n, "function_definition"); fn != nil && !strings.Contains(f.Text(fn), wait+"(") {
				c.AtNode(f, n, symbol, "thread:"+callName(f, n), "the lambda passed to "+callName(f, n)+"() asserts on another thread and nothing calls "+wait+"(): the test can end before it runs, and a failure there is not reported", "")
			}
			return true
		})
	}
}

// ---- configuration keys ----

func undeclaredKey(c *rules.Context) { rules.UndeclaredKeys(c, keyReads) }

var envReads = map[string]bool{"get_environment": true, "has_environment": true}

// keyReads are a file's OS.get_environment("K") and has_environment reads
// with a literal key.
func keyReads(f *rules.File) []rules.KeyRead {
	var out []rules.KeyRead
	rules.Walk(f.Root(), func(n *sitter.Node) bool {
		if envReads[callName(f, n)] && receiver(f, n) == "OS" && len(args(n)) == 1 && args(n)[0].Kind() == "string" {
			out = append(out, rules.KeyRead{Key: lgd.StringValue(args(n)[0], f.Source()), Symbol: symbol(f, n), Line: rules.Line(n)})
		}
		return true
	})
	return out
}

// ---- incomplete code ----

// stubCall reports a not-implemented marker: push_error, printerr or
// assert(false, ...) with a message that says so.
func stubCall(f *rules.File, s *sitter.Node) bool {
	call := rules.Expr(s)
	switch callName(f, call) {
	case "push_error", "printerr", "assert":
		return call.Kind() == "call" && rules.MarkedLiteral(f, call, "string")
	}
	return false
}

func stubBody(c *rules.Context) {
	c.EachNode(true, []string{"function_definition", "constructor_definition"}, func(f *rules.File, n *sitter.Node) {
		body := n.ChildByFieldName("body")
		if body == nil {
			return
		}
		stmts := slices.DeleteFunc(rules.Code(body), func(s *sitter.Node) bool { return s.Kind() == "pass_statement" })
		if len(stmts) == 1 && stubCall(f, stmts[0]) || rules.TodoOnly(f, body, stmts) {
			c.ReportStub(f, rules.Stub{Decl: n, Body: body, Stmts: stmts}, symbol(f, body))
		}
	})
}

func emptyClass(c *rules.Context) {
	c.EachNode(true, []string{"class_definition"}, func(f *rules.File, n *sitter.Node) {
		body := n.ChildByFieldName("body")
		if n.ChildByFieldName("extends") != nil || body != nil && slices.ContainsFunc(rules.Code(body), func(s *sitter.Node) bool { return s.Kind() != "pass_statement" }) || body != nil && rules.HasComment(body) {
			return
		}
		name := f.Text(n.ChildByFieldName("name"))
		c.At(f, n, symbol(f, body), "empty-class", "class `"+name+"` is empty: give it its members, or remove it", "")
	})
}

// ---- comments ----

var codeComments = rules.CodeComments{Parse: lgd.New().ParseSyntax, Wraps: [][2]string{{"", ""}}, Symbol: symbol}

func commentedOut(c *rules.Context) { rules.CommentedOutCode(c, codeComments) }
