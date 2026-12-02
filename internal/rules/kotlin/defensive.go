package kotlin

import (
	"fmt"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	lkt "github.com/cameron/code-evaluator/internal/lang/kotlin"
	"github.com/cameron/code-evaluator/internal/rules"
)

// ---- defensive: needless null checks ----

// nullCheck is a null check of a plain name: x == null, x != null, x ?: y,
// x?.y or x!!.
type nullCheck struct {
	node *sitter.Node
	name string
	what string // as written, shortened
}

// nullCheckOf reads a null check of a plain name, ok false for anything
// else.
func nullCheckOf(f *rules.File, n *sitter.Node) (nullCheck, bool) {
	var nm, what string
	switch n.Kind() {
	case "binary_expression":
		nm, what = binaryNullCheck(f, n)
	case "navigation_expression":
		if n.ChildCount() >= 2 && n.Child(1).Kind() == "?." {
			nm = name(f, n.Child(0))
			what = nm + "?."
		}
	case "unary_expression":
		if op := n.ChildByFieldName("operator"); op != nil && op.Kind() == "!!" {
			nm = name(f, n.ChildByFieldName("argument"))
			what = nm + "!!"
		}
	}
	return nullCheck{n, nm, what}, nm != ""
}

// equality are the operators of a comparison with null.
var equality = map[string]bool{"==": true, "!=": true, "===": true, "!==": true}

// binaryNullCheck reads x == null (either way round, any equality) and
// x ?: y: the name checked and the check as written.
func binaryNullCheck(f *rules.File, n *sitter.Node) (nm, what string) {
	l, r, op := n.ChildByFieldName("left"), n.ChildByFieldName("right"), n.ChildByFieldName("operator")
	switch {
	case l == nil || r == nil || op == nil:
	case op.Kind() == "?:":
		nm = name(f, l)
		return nm, nm + " ?: …"
	case equality[op.Kind()] && f.Text(r) == "null":
		return name(f, l), f.Text(n)
	case equality[op.Kind()] && f.Text(l) == "null":
		return name(f, r), f.Text(n)
	}
	return "", ""
}

// declarationKinds bind a name in a function body.
var declarationKinds = map[string]bool{"variable_declaration": true, "parameter": true, "class_parameter": true, "catch_block": true}

// bound counts how often each name is declared in a function (parameters,
// locals, loop, lambda and catch variables).
func bound(f *rules.File, fn *sitter.Node) map[string]int {
	out := map[string]int{}
	rules.Walk(fn, func(n *sitter.Node) bool {
		if declarationKinds[n.Kind()] {
			if id := firstOf(n, "identifier"); id != nil {
				out[f.Text(id)]++
			}
		}
		return true
	})
	return out
}

// typeParams are the type parameters visible in a function: its own and
// those of the classes around it.
func typeParams(f *rules.File, fn *sitter.Node) map[string]bool {
	out := map[string]bool{}
	for p := fn; p != nil; p = p.Parent() {
		for _, tp := range rules.Named(firstOf(p, "type_parameters")) {
			if id := firstOf(tp, "identifier"); id != nil {
				out[f.Text(id)] = true
			}
		}
	}
	return out
}

// nonNullType reports whether a declared type cannot hold null: a plain
// type that is not a type parameter (T may be nullable) or dynamic.
func nonNullType(f *rules.File, t *sitter.Node, tps map[string]bool) bool {
	if t == nil || t.Kind() != "user_type" {
		return t != nil && t.Kind() == "function_type"
	}
	name := f.Text(t)
	if i := strings.Index(name, "<"); i >= 0 {
		name = name[:i]
	}
	return !tps[name[strings.LastIndex(name, ".")+1:]] && name != "dynamic"
}

// mayBeNull adds the repository's type aliases to a function's type
// parameters: names whose nullability syntax does not tell.
func mayBeNull(tps, aliases map[string]bool) map[string]bool {
	for a := range aliases {
		tps[a] = true
	}
	return tps
}

// fileAliases are the type aliases a file declares (cached by content).
func fileAliases(f *rules.File) []string {
	return f.Memo("kt:aliases", func() any {
		var out []string
		for _, n := range rules.Named(f.Root()) {
			if n.Kind() == "type_alias" {
				out = append(out, lkt.TypeName(n, f.Source()))
			}
		}
		return out
	}).([]string)
}

// aliases are the type aliases the repository's Kotlin declares: one may
// stand for a nullable type (typealias Maybe = String?).
func aliases(c *rules.Context) map[string]bool {
	return c.Memo("kt:allAliases", func() any {
		out := map[string]bool{}
		for _, f := range c.Files {
			for _, a := range fileAliases(f) {
				out[a] = true
			}
		}
		return out
	}).(map[string]bool)
}

// declaredType is a declaration's type node (the type after its name).
func declaredType(n *sitter.Node) *sitter.Node {
	return firstOf(n, "user_type", "nullable_type", "function_type", "parenthesized_type", "non_nullable_type")
}

// needlessCheck reports null checks of names that cannot be null: declared
// with a non-nullable type, or settled by an earlier guard in the block.
func needlessCheck(c *rules.Context) {
	for _, f := range c.Files {
		rules.Walk(f.Root(), func(fn *sitter.Node) bool {
			if fn.Kind() != "function_declaration" || firstOf(fn, "function_body") == nil {
				return true
			}
			checkFunction(c, f, fn, aliases(c))
			return true
		})
	}
}

// once is one function's facts (its bindings, visible type parameters),
// and reports each check node at most once in it: a guard after a
// non-null declaration proves what the declaration already did.
type once struct {
	c     *rules.Context
	f     *rules.File
	fn    *sitter.Node
	binds map[string]int
	tps   map[string]bool
	seen  map[uintptr]bool
}

func (o *once) at(chk nullCheck, key, msg string) {
	if !o.seen[chk.node.Id()] {
		o.seen[chk.node.Id()] = true
		o.c.AtNode(o.f, chk.node, symbol, key, msg, "")
	}
}

func checkFunction(c *rules.Context, f *rules.File, fn *sitter.Node, aliases map[string]bool) {
	o := &once{c: c, f: f, fn: fn, binds: bound(f, fn), tps: mayBeNull(typeParams(f, fn), aliases), seen: map[uintptr]bool{}}
	binds, tps := o.binds, o.tps
	body := firstOf(fn, "function_body")
	// Parameters declared non-null: every check in the body is needless.
	for _, p := range rules.Named(firstOf(fn, "function_value_parameters")) {
		id := firstOf(p, "identifier")
		if p.Kind() != "parameter" || id == nil || binds[f.Text(id)] != 1 || !nonNullType(f, declaredType(p), tps) {
			continue
		}
		for _, chk := range checksOf(f, body, f.Text(id)) {
			reportDeclared(o, chk, "parameter", f.Text(declaredType(p)))
		}
	}
	rules.Walk(body, func(n *sitter.Node) bool {
		if n.Kind() == "function_declaration" {
			return false // a local function has its own names
		}
		if !ktBlocks[n.Kind()] {
			return true
		}
		stmts := statements(n)
		for i, s := range stmts {
			localChecks(o, s, stmts[i+1:])
			guardChecks(o, s, stmts[i+1:])
		}
		return true
	})
}

// localChecks reports checks, later in the block, of a local declared here
// with a non-nullable type.
func localChecks(o *once, s *sitter.Node, rest []*sitter.Node) {
	if s.Kind() != "property_declaration" {
		return
	}
	f := o.f
	v := firstOf(s, "variable_declaration")
	id := firstOf(v, "identifier")
	if v == nil || id == nil || o.binds[f.Text(id)] != 1 || !nonNullType(f, declaredType(v), o.tps) {
		return
	}
	for _, r := range rest {
		for _, chk := range checksOf(f, r, f.Text(id)) {
			reportDeclared(o, chk, "local", f.Text(declaredType(v)))
		}
	}
}

func reportDeclared(o *once, chk nullCheck, what, typ string) {
	o.at(chk, "declared:"+chk.name+"|"+rules.Norm(chk.what),
		fmt.Sprintf("`%s` checks %s %s for null, but it is declared `%s`, which cannot be null: the check is dead code", rules.Norm(chk.what), what, chk.name, typ))
}

// guardChecks reports checks, later in the block, of a parameter or local
// val that this statement's guard already proved non-null: `if (x == null)
// return` (or throw, break, continue), requireNotNull(x), checkNotNull(x).
func guardChecks(o *once, s *sitter.Node, rest []*sitter.Node) {
	f := o.f
	nm := guarded(f, s)
	if nm == "" || o.binds[nm] != 1 || !stable(f, o.fn, nm) {
		return
	}
	for _, r := range rest {
		for _, chk := range checksOf(f, r, nm) {
			o.at(chk, "guarded:"+nm+"|"+rules.Norm(chk.what),
				fmt.Sprintf("`%s` checks %s for null, but `%s` above already excluded null: the check is dead code", rules.Norm(chk.what), nm, rules.Norm(f.Text(s))))
		}
	}
}

// guarded is the name a statement proves non-null for what follows it, or
// "".
func guarded(f *rules.File, s *sitter.Node) string {
	switch s.Kind() {
	case "call_expression":
		nm, obj := callee(f, s)
		if as := args(s); obj == nil && (nm == "requireNotNull" || nm == "checkNotNull") && len(as) >= 1 {
			return name(f, as[0])
		}
	case "if_expression":
		chk, ok := nullCheckOf(f, s.ChildByFieldName("condition"))
		op := s.ChildByFieldName("condition").ChildByFieldName("operator")
		cons, alt := lkt.IfBranches(s)
		if !ok || op == nil || op.Kind() != "==" && op.Kind() != "===" || alt != nil || !exits(f, cons) {
			return ""
		}
		return chk.name
	}
	return ""
}

// exits reports a branch that always leaves: a jump, or a block ending in
// one.
func exits(f *rules.File, b *sitter.Node) bool {
	if b == nil {
		return false
	}
	if b.Kind() == "block" {
		stmts := statements(b)
		return len(stmts) > 0 && jump(f, stmts[len(stmts)-1])
	}
	return jump(f, b)
}

// stable reports whether a name is a parameter or a local val of fn (a var
// can be reassigned between the guard and the check).
func stable(f *rules.File, fn *sitter.Node, nm string) bool {
	ok := false
	rules.Walk(fn, func(n *sitter.Node) bool {
		switch n.Kind() {
		case "parameter":
			ok = ok || f.Text(firstOf(n, "identifier")) == nm
		case "property_declaration":
			if v := firstOf(n, "variable_declaration"); v != nil && f.Text(firstOf(v, "identifier")) == nm {
				ok = rules.HasChild(n, "val")
			}
		}
		return true
	})
	return ok
}

// checksOf are the null checks of nm under n, outside lambdas and local
// functions (they may run later, when nothing above is known).
func checksOf(f *rules.File, n *sitter.Node, nm string) []nullCheck {
	var out []nullCheck
	rules.Walk(n, func(x *sitter.Node) bool {
		switch x.Kind() {
		case "lambda_literal", "function_declaration", "anonymous_function", "object_literal":
			return false
		}
		if chk, ok := nullCheckOf(f, x); ok && chk.name == nm {
			out = append(out, chk)
		}
		return true
	})
	return out
}
