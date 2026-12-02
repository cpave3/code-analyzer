package rust

import (
	"slices"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	lrust "github.com/cameron/code-evaluator/internal/lang/rust"
	"github.com/cameron/code-evaluator/internal/rules"
)

// handler is an error handler: a match arm Err(..) => value, or an
// `if let Err(..) = x { body }` without else.
type handler struct {
	node    *sitter.Node // the arm, or the if
	what    string       // how messages name it
	binding string       // the error's name, "_" when discarded
	body    *sitter.Node // the arm's value or the if's block
	stmt    *sitter.Node // the statement holding the match or if
}

// errPattern is the binding of an Err(..) pattern ("" when n is not one).
func errPattern(f *rules.File, n *sitter.Node) string {
	if n != nil && n.Kind() == "match_pattern" {
		if n.ChildByFieldName("condition") != nil {
			return "" // a guarded arm handles some errors only
		}
		n = n.NamedChild(0)
	}
	if n == nil || n.Kind() != "tuple_struct_pattern" {
		return ""
	}
	t := f.Text(n.ChildByFieldName("type"))
	if t != "Err" && !strings.HasSuffix(t, "::Err") {
		return ""
	}
	inner := rules.Named(n)
	if len(inner) < 2 {
		return "_"
	}
	switch b := inner[1]; {
	case b.Kind() == "identifier":
		return f.Text(b)
	case f.Text(b) == "_" || f.Text(b) == "..":
		return "_"
	}
	return "" // Err(Kind::NotFound): a specific error, handled on purpose
}

// handlerOf reads n as an error handler.
func handlerOf(f *rules.File, n *sitter.Node) (handler, bool) {
	switch n.Kind() {
	case "match_arm":
		b := errPattern(f, n.ChildByFieldName("pattern"))
		if b == "" {
			return handler{}, false
		}
		stmt := rules.Ancestor(n, "match_expression")
		if stmt != nil && stmt.Parent() != nil && stmt.Parent().Kind() == "expression_statement" {
			stmt = stmt.Parent()
		}
		return handler{node: n, what: "the `Err` match arm", binding: b, body: n.ChildByFieldName("value"), stmt: stmt}, true
	case "if_expression":
		cond := n.ChildByFieldName("condition")
		if cond == nil || cond.Kind() != "let_condition" || n.ChildByFieldName("alternative") != nil {
			return handler{}, false
		}
		b := errPattern(f, cond.ChildByFieldName("pattern"))
		if b == "" {
			return handler{}, false
		}
		stmt := n
		if n.Parent() != nil && n.Parent().Kind() == "expression_statement" {
			stmt = n.Parent()
		}
		return handler{node: n, what: "the `if let Err` block", binding: b, body: n.ChildByFieldName("consequence"), stmt: stmt}, true
	}
	return handler{}, false
}

// eachHandler calls fn for every error handler in the context's files.
func eachHandler(c *rules.Context, fn func(f *rules.File, h handler)) {
	c.EachNode(false, []string{"match_arm", "if_expression"}, func(f *rules.File, n *sitter.Node) {
		if h, ok := handlerOf(f, n); ok {
			fn(f, h)
		}
	})
}

// code is a block's statements and tail expression, or the expression
// itself when it is not a block.
func code(n *sitter.Node) []*sitter.Node {
	if n == nil {
		return nil
	}
	if n.Kind() == "block" {
		return rules.Code(n)
	}
	if n.Kind() == "unit_expression" {
		return nil
	}
	return []*sitter.Node{n}
}

// ---- empty handlers ----

func emptyHandler(c *rules.Context) {
	eachHandler(c, func(f *rules.File, h handler) {
		if len(code(h.body)) > 0 {
			return
		}
		sev, msg := rules.Gate, h.what+" is empty: the error is discarded"
		if h.body != nil && h.body.Kind() == "block" && rules.HasComment(h.body) {
			sev, msg = rules.Advisory, msg+" (the block holds only a comment)"
		}
		c.At(f, h.node, symbol(f, h.node), "empty-err", msg, sev)
	})
	c.EachNode(false, []string{"expression_statement"}, func(f *rules.File, n *sitter.Node) {
		if e := statement(n); method(f, e) == "ok" && len(rules.Named(e.ChildByFieldName("arguments"))) == 0 {
			text := rules.Norm(f.Text(e))
			c.At(f, n, symbol(f, n), "ok-discard:"+text, "`"+text+";` turns a Result into an Option and drops it: the error is discarded (name-based: .ok() is Result's)", rules.Advisory)
		}
	})
}

// method is the method a call calls (x.name(...)), "" for anything else.
func method(f *rules.File, call *sitter.Node) string {
	if fn := member(call); fn != nil {
		return f.Text(fn.ChildByFieldName("field"))
	}
	return ""
}

// member is the member access a method call calls through (x.name, also
// x.name::<T>), nil for anything else.
func member(call *sitter.Node) *sitter.Node {
	if call == nil || call.Kind() != "call_expression" {
		return nil
	}
	fn := call.ChildByFieldName("function")
	if fn != nil && fn.Kind() == "generic_function" {
		fn = fn.ChildByFieldName("function")
	}
	if fn == nil || fn.Kind() != "field_expression" {
		return nil
	}
	return fn
}

// receiver is the value a method call is made on.
func receiver(call *sitter.Node) *sitter.Node {
	return member(call).ChildByFieldName("value")
}

// ---- errors turned into success ----

// constant: a literal, None, (), Ok(()) or Ok(constant), Default::default(),
// T::new()/T::default() without arguments, an empty vec![], or a block or
// return holding one.
func constant(f *rules.File, n *sitter.Node) bool {
	if n == nil {
		return false
	}
	switch k := n.Kind(); {
	case lrust.LiteralKinds[k], k == "unit_expression":
		return true
	case k == "identifier":
		return f.Text(n) == "None"
	case k == "block":
		cs := code(n)
		return len(cs) == 1 && constant(f, statement(cs[0]))
	case k == "return_expression":
		return n.NamedChildCount() == 0 || constant(f, n.NamedChild(0))
	case k == "macro_invocation":
		return macroName(f, n) == "vec" && len(args(n)) == 0
	case k == "call_expression":
		fn, as := n.ChildByFieldName("function"), rules.Named(n.ChildByFieldName("arguments"))
		switch text := f.Text(fn); {
		case text == "Ok" || text == "Some":
			return len(as) == 1 && constant(f, as[0])
		case fn != nil && fn.Kind() == "scoped_identifier" && len(as) == 0:
			name := f.Text(fn.ChildByFieldName("name"))
			return name == "default" || name == "new"
		}
	}
	return false
}

// fallibleCalls are std calls that return a Result, by name.
var fallibleCalls = map[string]bool{"parse": true, "var": true, "var_os": false, "read_to_string": true, "from_str": true,
	"from_utf8": true, "try_into": true, "try_from": true, "canonicalize": true, "metadata": true, "read_dir": true}

// fallible: a call that returns a Result, by name, or .ok() of one.
func fallible(f *rules.File, n *sitter.Node) bool {
	if n == nil || n.Kind() != "call_expression" {
		return false
	}
	if m := method(f, n); m != "" {
		if m == "ok" {
			return fallible(f, receiver(n))
		}
		return fallibleCalls[m]
	}
	fn := n.ChildByFieldName("function")
	if fn != nil && fn.Kind() == "scoped_identifier" {
		return fallibleCalls[f.Text(fn.ChildByFieldName("name"))]
	}
	return false
}

func errorToSuccess(c *rules.Context) {
	eachHandler(c, func(f *rules.File, h handler) {
		// an Err(..) arm that gives a constant without using the error
		if h.node.Kind() != "match_arm" || !constant(f, h.body) || h.binding != "_" && names(f, h.body)[h.binding] > 0 {
			return
		}
		text := rules.Norm(f.Text(h.body))
		c.At(f, h.node, symbol(f, h.node), "err-const:"+text, h.what+" only gives `"+text+"`: the failure becomes an ordinary value and the error is not used", "")
	})
	c.EachNode(false, []string{"call_expression"}, func(f *rules.File, n *sitter.Node) {
		if why := orConstant(f, n); why != "" {
			text := rules.Norm(f.Text(n))
			c.At(f, n, symbol(f, n), "or-const:"+text, "`"+text+"`: "+why+"; the caller cannot tell the operation failed", "")
		}
	})
}

// orConstant explains how a call turns a Result's error into a value
// (unwrap_or_else(|_| constant), unwrap_or_default() or unwrap_or(constant)
// on a call that returns a Result), or "".
func orConstant(f *rules.File, n *sitter.Node) string {
	as := rules.Named(n.ChildByFieldName("arguments"))
	switch m := method(f, n); {
	case m == "unwrap_or_else" && len(as) == 1 && ignoresArg(f, as[0]):
		return "the closure ignores the error and gives a constant"
	case m != "unwrap_or_default" && (m != "unwrap_or" || len(as) != 1 || !constant(f, as[0])):
		return ""
	case fallible(f, receiver(n)):
		return "the call returns a Result, and its error becomes a default value"
	}
	return ""
}

// ignoresArg: a closure |_| constant (or |_e|) — a one-argument closure is
// Result's unwrap_or_else; Option's takes none.
func ignoresArg(f *rules.File, cl *sitter.Node) bool {
	if cl.Kind() != "closure_expression" {
		return false
	}
	ps := strings.Trim(f.Text(cl.ChildByFieldName("parameters")), "| ")
	if !strings.HasPrefix(ps, "_") || strings.Contains(ps, ",") {
		return false
	}
	return constant(f, cl.ChildByFieldName("body"))
}

// ---- log and continue ----

var logMacros = map[string]bool{"print": true, "println": true, "eprint": true, "eprintln": true, "dbg": true,
	"trace": true, "debug": true, "info": true, "warn": true, "error": true, "event": true}

var loggers = map[string]bool{"log": true, "logger": true, "self.log": true, "self.logger": true}

// logs: a statement that only logs.
func logs(f *rules.File, s *sitter.Node) bool {
	e := statement(s)
	switch e.Kind() {
	case "macro_invocation":
		p := macroPath(f, e)
		head, _, scoped := strings.Cut(p, "::")
		return logMacros[macroName(f, e)] && (!scoped || head == "log" || head == "tracing" || head == "std")
	case "call_expression":
		return method(f, e) != "" && loggers[strings.Join(strings.Fields(f.Text(receiver(e))), "")]
	}
	return false
}

func logAndContinue(c *rules.Context) {
	eachHandler(c, func(f *rules.File, h handler) {
		if msg := onlyLogs(f, h); msg != "" {
			c.At(f, h.node, symbol(f, h.node), "log-continue", h.what+" only logs: the error is logged and "+msg+" as if the operation succeeded. Return or propagate the error, or handle it", "")
		}
	})
}

// onlyLogs says what a handler that only logs does next: returns a constant,
// or lets execution continue; "" when it does anything else, or is the last
// statement of its block (logging at the top of a call chain).
func onlyLogs(f *rules.File, h handler) string {
	stmts := code(h.body)
	if len(stmts) == 0 {
		return ""
	}
	last := statement(stmts[len(stmts)-1])
	returnsConst := last.Kind() == "return_expression" && last.NamedChildCount() > 0 && constant(f, last)
	// a tail constant is the handler's value: `Err(e) => { log; 0 }`
	givesConst := stmts[len(stmts)-1].Kind() != "expression_statement" && constant(f, last)
	if returnsConst || givesConst {
		stmts = stmts[:len(stmts)-1]
	}
	if len(stmts) == 0 || slices.ContainsFunc(stmts, func(s *sitter.Node) bool { return !logs(f, s) }) {
		return ""
	}
	switch {
	case returnsConst:
		return "a constant (`" + rules.Norm(f.Text(last)) + "`) is returned"
	case givesConst:
		return "a constant (`" + rules.Norm(f.Text(last)) + "`) is given"
	case h.stmt != nil && continues(f, h.stmt):
		return "execution continues"
	}
	return ""
}

// continues: more code follows a statement in its block, and the next of it
// does not return, break or panic.
func continues(f *rules.File, stmt *sitter.Node) bool {
	for s := stmt.NextNamedSibling(); s != nil; s = s.NextNamedSibling() {
		if !rules.IsComment(s.Kind()) {
			return !terminator(f, s)
		}
	}
	return false
}
