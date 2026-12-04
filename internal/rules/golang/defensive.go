package golang

import (
	"fmt"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/rules"
)

// A known fact about a local name, established by an earlier statement of
// the same block.
type nilFact struct {
	kind string // "bound" (to a value that cannot be nil), "guarded", "deref"
	what string // the statement that established it, for the message
}

// nilCheck reads `x == nil` / `x != nil` on an identifier.
func nilCheck(f *rules.File, cond *sitter.Node) (name, op string) {
	if cond == nil || cond.Kind() != "binary_expression" {
		return "", ""
	}
	l, r, o := cond.ChildByFieldName("left"), cond.ChildByFieldName("right"), f.Text(cond.ChildByFieldName("operator"))
	if l == nil || r == nil || l.Kind() != "identifier" || r.Kind() != "nil" || o != "==" && o != "!=" {
		return "", ""
	}
	return f.Text(l), o
}

// exits reports a block that ends by leaving: return, panic, continue,
// break, goto.
func exits(f *rules.File, block *sitter.Node) bool {
	s := statements(block)
	if len(s) == 0 {
		return false
	}
	last := s[len(s)-1]
	switch last.Kind() {
	case "return_statement", "continue_statement", "break_statement", "goto_statement":
		return true
	case "expression_statement":
		t := f.Text(last)
		return len(t) > 6 && t[:6] == "panic("
	}
	return false
}

// neverNil reports a value that cannot be nil: &T{...}, make(...), new(T),
// a slice or map literal.
func neverNil(f *rules.File, v *sitter.Node) bool {
	switch v.Kind() {
	case "unary_expression":
		a := v.ChildByFieldName("operand")
		return f.Text(v.ChildByFieldName("operator")) == "&" && a != nil && a.Kind() == "composite_literal"
	case "call_expression":
		fn := f.Text(v.ChildByFieldName("function"))
		return fn == "make" || fn == "new"
	case "composite_literal":
		t := v.ChildByFieldName("type")
		return t != nil && (t.Kind() == "slice_type" || t.Kind() == "map_type")
	}
	return false
}

// touches reports whether s may change what is known about name: assigns
// or redeclares it, takes its address, or captures it in a closure.
func touches(f *rules.File, s *sitter.Node, name string) bool {
	found := false
	rules.Walk(s, func(n *sitter.Node) bool {
		if n.Kind() == "func_literal" {
			found = found || rules.CountIdents(f, n, map[string]bool{"identifier": true})[name] > 0
			return false
		}
		found = found || assignsName(f, n, name) || addressOf(f, n, name)
		return !found
	})
	return found
}

var idents = map[string]bool{"identifier": true}

// assignsName reports an assignment, declaration or ++/-- of name.
func assignsName(f *rules.File, n *sitter.Node, name string) bool {
	switch n.Kind() {
	case "assignment_statement", "short_var_declaration":
		l := n.ChildByFieldName("left")
		return l != nil && rules.CountIdents(f, l, idents)[name] > 0
	case "var_spec":
		return rules.CountIdents(f, n, idents)[name] > 0
	case "inc_dec_statement":
		return f.Text(rules.Named(n)[0]) == name
	}
	return false
}

// addressOf reports &name.
func addressOf(f *rules.File, n *sitter.Node, name string) bool {
	a := n.ChildByFieldName("operand")
	return n.Kind() == "unary_expression" && f.Text(n.ChildByFieldName("operator")) == "&" && a != nil && f.Text(a) == name
}

var simple = map[string]bool{"expression_statement": true, "assignment_statement": true, "short_var_declaration": true, "inc_dec_statement": true, "send_statement": true}

// dereferenced is the name n reads a field of, or dereferences with *.
func dereferenced(f *rules.File, n *sitter.Node) string {
	switch n.Kind() {
	case "selector_expression":
		if op := n.ChildByFieldName("operand"); op != nil && op.Kind() == "identifier" && !calledFunction(n) {
			return f.Text(op)
		}
	case "unary_expression":
		if a := n.ChildByFieldName("operand"); f.Text(n.ChildByFieldName("operator")) == "*" && a != nil && a.Kind() == "identifier" {
			return f.Text(a)
		}
	}
	return ""
}

// derefs lists names whose fields s reads, or that s dereferences with *,
// unconditionally: not inside a closure or behind && / ||.
func derefs(f *rules.File, s *sitter.Node) []string {
	if !simple[s.Kind()] {
		return nil
	}
	var out []string
	rules.Walk(s, func(n *sitter.Node) bool {
		o := f.Text(n.ChildByFieldName("operator"))
		conditional := n.Kind() == "binary_expression" && (o == "&&" || o == "||")
		if n.Kind() == "func_literal" || conditional {
			return false
		}
		if name := dereferenced(f, n); name != "" {
			out = append(out, name)
		}
		return true
	})
	return out
}

// needlessCheck reports nil checks that an earlier statement of the same
// block already settles.
func needlessCheck(c *rules.Context) {
	c.EachBlock("block", statements, func(f *rules.File, stmts []*sitter.Node) { (&blockFacts{c, f, map[string]nilFact{}}).run(stmts) })
}

// blockFacts is what the statements of a block so far establish.
type blockFacts struct {
	c     *rules.Context
	f     *rules.File
	facts map[string]nilFact
}

var barriers = map[string]bool{"for_statement": true, "select_statement": true, "labeled_statement": true}

func (b *blockFacts) run(stmts []*sitter.Node) {
	for _, s := range stmts {
		b.step(s)
	}
}

func (b *blockFacts) step(s *sitter.Node) {
	if s.Kind() == "if_statement" && s.ChildByFieldName("initializer") == nil && b.ifStatement(s) {
		return
	}
	if barriers[s.Kind()] {
		clear(b.facts)
		return
	}
	for name := range b.facts {
		if touches(b.f, s, name) {
			delete(b.facts, name)
		}
	}
	b.learn(s)
}

// ifStatement reports a settled nil check, or learns a guard; it says
// whether it did either.
func (b *blockFacts) ifStatement(s *sitter.Node) bool {
	name, op := nilCheck(b.f, s.ChildByFieldName("condition"))
	if name == "" {
		return false
	}
	if fact, ok := b.facts[name]; ok {
		b.report(s, name+" "+op+" nil", fact)
		delete(b.facts, name)
		return true
	}
	cons := s.ChildByFieldName("consequence")
	if op != "==" || cons == nil || s.ChildByFieldName("alternative") != nil || !exits(b.f, cons) {
		return false
	}
	last := statements(cons)[len(statements(cons))-1]
	b.facts[name] = nilFact{"guarded", "if " + name + " == nil { " + rules.Norm(b.f.Text(last)) + " }"}
	return true
}

// learn records what s establishes: a value that cannot be nil, or a
// dereference.
func (b *blockFacts) learn(s *sitter.Node) {
	if s.Kind() == "short_var_declaration" || s.Kind() == "assignment_statement" {
		l, r := rules.Named(s.ChildByFieldName("left")), rules.Named(s.ChildByFieldName("right"))
		if len(l) == 1 && len(r) == 1 && l[0].Kind() == "identifier" && neverNil(b.f, r[0]) {
			b.facts[b.f.Text(l[0])] = nilFact{"bound", rules.Norm(b.f.Text(s))}
			return
		}
	}
	for _, name := range derefs(b.f, s) {
		if _, ok := b.facts[name]; !ok {
			b.facts[name] = nilFact{"deref", rules.Norm(b.f.Text(s))}
		}
	}
}

var whyText = map[string]string{
	"bound":   "`%s` cannot be nil",
	"guarded": "the earlier `%s` in this block already returned when it was",
	"deref":   "the earlier `%s` in this block would have panicked first if it were",
}

// report reports test (`x == nil`) as settled by fact.
func (b *blockFacts) report(s *sitter.Node, test string, fact nilFact) {
	verdict := "never true"
	if strings.Contains(test, "!=") {
		verdict = "always true"
	}
	b.c.At(b.f, s, funcName(b.f, s), "defensive:"+test+"|"+fact.kind+"|"+fact.what,
		fmt.Sprintf("`%s` is %s here: %s. Remove the check", test, verdict, fmt.Sprintf(whyText[fact.kind], fact.what)), "")
}

// calledFunction reports whether n is the function a call calls (x.M in
// x.M()).
func calledFunction(n *sitter.Node) bool {
	p := n.Parent()
	if p == nil || p.Kind() != "call_expression" {
		return false
	}
	fn := p.ChildByFieldName("function")
	return fn != nil && fn.StartByte() == n.StartByte() && fn.EndByte() == n.EndByte()
}
