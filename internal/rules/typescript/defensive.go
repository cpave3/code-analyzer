package typescript

import (
	"fmt"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/rules"
)

// A known fact about a local name, established by an earlier statement of
// the same block.
type nilFact struct {
	kind  string // "object" (bound to an object/array/new), "primitive" (a string or number literal), "guarded", "deref"
	what  string
	falsy bool // the guard was `!x`, so a falsy value is excluded too
}

// nullTest is a test of a name against null/undefined or its truthiness.
type nullTest struct {
	name string
	text string
	null bool // == / === null or undefined, ?. or ??; otherwise !x or x
	pos  bool // passes when the value is present (x != null, x)
}

func unparen(n *sitter.Node) *sitter.Node {
	for n != nil && n.Kind() == "parenthesized_expression" && len(rules.Named(n)) == 1 {
		n = rules.Named(n)[0]
	}
	return n
}

func nullish(f *rules.File, n *sitter.Node) bool {
	return n != nil && (n.Kind() == "null" || n.Kind() == "undefined" || f.Text(n) == "undefined")
}

// readCheck reads an if condition that tests one name.
func readCheck(f *rules.File, cond *sitter.Node) (nullTest, bool) {
	cond = unparen(cond)
	if cond == nil {
		return nullTest{}, false
	}
	text := rules.Norm(f.Text(cond))
	switch cond.Kind() {
	case "identifier":
		return nullTest{f.Text(cond), text, false, true}, true
	case "unary_expression":
		a := unparen(cond.ChildByFieldName("argument"))
		return nullTest{f.Text(a), text, false, false}, f.Text(cond.ChildByFieldName("operator")) == "!" && a != nil && a.Kind() == "identifier"
	case "binary_expression":
		return readComparison(f, cond, text)
	}
	return nullTest{}, false
}

// readComparison reads x == null, x !== undefined and the like.
func readComparison(f *rules.File, cond *sitter.Node, text string) (nullTest, bool) {
	l, r, op := cond.ChildByFieldName("left"), cond.ChildByFieldName("right"), f.Text(cond.ChildByFieldName("operator"))
	if l == nil || l.Kind() != "identifier" || !nullish(f, r) {
		return nullTest{}, false
	}
	switch op {
	case "==", "===":
		return nullTest{f.Text(l), text, true, false}, true
	case "!=", "!==":
		return nullTest{f.Text(l), text, true, true}, true
	}
	return nullTest{}, false
}

// leaving is the return or throw a guard's consequence ends with, or nil.
func leaving(n *sitter.Node) *sitter.Node {
	if n != nil && n.Kind() == "statement_block" {
		s := rules.Code(n)
		if len(s) == 0 {
			return nil
		}
		n = s[len(s)-1]
	}
	if n == nil || n.Kind() != "return_statement" && n.Kind() != "throw_statement" {
		return nil
	}
	return n
}

var closureKinds = map[string]bool{"arrow_function": true, "function_expression": true, "function": true, "function_declaration": true, "method_definition": true, "class": true}

var assignKinds = map[string]bool{"assignment_expression": true, "augmented_assignment_expression": true, "update_expression": true}

// assigns reports whether n assigns or updates name.
func assigns(f *rules.File, n *sitter.Node, name string) bool {
	found := false
	rules.Walk(n, func(c *sitter.Node) bool {
		target := c.ChildByFieldName("left")
		if c.Kind() == "update_expression" {
			target = c.ChildByFieldName("argument")
		}
		found = found || assignKinds[c.Kind()] && target != nil && target.Kind() == "identifier" && f.Text(target) == name
		return !found
	})
	return found
}

// captured reports whether a closure in n refers to name.
func captured(f *rules.File, n *sitter.Node, name string) bool {
	found := false
	rules.Walk(n, func(c *sitter.Node) bool {
		if closureKinds[c.Kind()] {
			found = found || rules.CountIdents(f, c, map[string]bool{"identifier": true})[name] > 0
			return false
		}
		return !found
	})
	return found
}

var simpleStatement = map[string]bool{"expression_statement": true, "lexical_declaration": true, "variable_declaration": true}

// walkUnconditional visits nodes of n that run whenever n runs: not inside
// closures, behind && / || / ??, or in a conditional expression's branches.
func walkUnconditional(f *rules.File, n *sitter.Node, visit func(*sitter.Node)) {
	if n == nil || closureKinds[n.Kind()] || n.Kind() == "ternary_expression" {
		return
	}
	visit(n)
	if o := f.Text(n.ChildByFieldName("operator")); n.Kind() == "binary_expression" && (o == "&&" || o == "||" || o == "??") {
		walkUnconditional(f, n.ChildByFieldName("left"), visit)
		return
	}
	for i := uint(0); i < n.NamedChildCount(); i++ {
		walkUnconditional(f, n.NamedChild(i), visit)
	}
}

// optionalObject is the name x in x?.f, x?.[i] or x?.(), else "".
func optionalObject(f *rules.File, n *sitter.Node) string {
	obj := n.ChildByFieldName("object")
	if n.Kind() == "call_expression" {
		obj = n.ChildByFieldName("function")
	}
	if obj == nil || obj.Kind() != "identifier" {
		return ""
	}
	for i := uint(0); i < n.ChildCount(); i++ {
		if c := n.Child(i); c.Kind() == "optional_chain" && c.StartByte() == obj.EndByte() {
			return f.Text(obj)
		}
	}
	return ""
}

// optionalUses finds `x?.` and `x ?? …` in s, unconditionally.
func optionalUses(f *rules.File, s *sitter.Node) map[string]string {
	out := map[string]string{}
	walkUnconditional(f, s, func(n *sitter.Node) {
		if l := n.ChildByFieldName("left"); n.Kind() == "binary_expression" && f.Text(n.ChildByFieldName("operator")) == "??" && l != nil && l.Kind() == "identifier" {
			out[f.Text(l)] = f.Text(l) + " ?? …"
		}
		if name := optionalObject(f, n); name != "" {
			out[name] = name + "?."
		}
	})
	return out
}

// derefs lists names whose members s reads unconditionally (x.f, not x?.f).
func derefs(f *rules.File, s *sitter.Node) []string {
	if !simpleStatement[s.Kind()] {
		return nil
	}
	var out []string
	walkUnconditional(f, s, func(n *sitter.Node) {
		if obj := n.ChildByFieldName("object"); n.Kind() == "member_expression" && obj != nil && obj.Kind() == "identifier" && !rules.HasChild(n, "optional_chain") {
			out = append(out, f.Text(obj))
		}
	})
	return out
}

var boundKinds = map[string]string{"new_expression": "object", "object": "object", "array": "object", "string": "primitive", "number": "primitive", "template_string": "primitive"}

// boundFact reads `const x = new T() / {} / [] / "s" / 1`.
func boundFact(f *rules.File, s *sitter.Node) (string, nilFact, bool) {
	if s.Kind() != "lexical_declaration" || !strings.HasPrefix(f.Text(s), "const ") {
		return "", nilFact{}, false
	}
	var decls []*sitter.Node
	for _, d := range rules.Named(s) {
		if d.Kind() == "variable_declarator" {
			decls = append(decls, d)
		}
	}
	if len(decls) != 1 || decls[0].ChildByFieldName("name").Kind() != "identifier" {
		return "", nilFact{}, false
	}
	v := unparen(decls[0].ChildByFieldName("value"))
	if v == nil || boundKinds[v.Kind()] == "" {
		return "", nilFact{}, false
	}
	return f.Text(decls[0].ChildByFieldName("name")), nilFact{kind: boundKinds[v.Kind()], what: rules.Norm(f.Text(s))}, true
}

// settles reports whether a fact decides a check.
func settles(fact nilFact, ch nullTest) bool {
	switch fact.kind {
	case "object":
		return true
	case "primitive", "deref":
		return ch.null
	}
	return fact.kind == "guarded" && (ch.null || fact.falsy)
}

// needlessCheck reports null/undefined and truthiness checks that an
// earlier statement of the same block already settles.
func needlessCheck(c *rules.Context) {
	c.EachBlock("statement_block", rules.Code, func(f *rules.File, stmts []*sitter.Node) { (&blockFacts{c, f, map[string]nilFact{}}).run(stmts) })
}

// blockFacts is what the statements of a block so far establish.
type blockFacts struct {
	c     *rules.Context
	f     *rules.File
	facts map[string]nilFact
}

var barriers = map[string]bool{"for_statement": true, "for_in_statement": true, "while_statement": true, "do_statement": true,
	"labeled_statement": true, "switch_statement": true, "try_statement": true}

func (b *blockFacts) run(stmts []*sitter.Node) {
	for _, s := range stmts {
		b.step(s)
	}
}

func (b *blockFacts) step(s *sitter.Node) {
	if barriers[s.Kind()] {
		clear(b.facts)
		return
	}
	if s.Kind() == "if_statement" && b.ifStatement(s) {
		return
	}
	for name, use := range optionalUses(b.f, s) {
		if fact, known := b.facts[name]; known && settles(fact, nullTest{name: name, null: true}) {
			b.report(s, use, fact)
			delete(b.facts, name)
		}
	}
	b.forget(s)
	b.learn(s)
}

// ifStatement reports a settled check, or learns a guard; it says whether
// it did either.
func (b *blockFacts) ifStatement(s *sitter.Node) bool {
	ch, ok := readCheck(b.f, s.ChildByFieldName("condition"))
	if !ok {
		return false
	}
	if fact, known := b.facts[ch.name]; known && settles(fact, ch) {
		b.report(s, ch.text, fact)
		delete(b.facts, ch.name)
		return true
	}
	leave := leaving(s.ChildByFieldName("consequence"))
	if ch.pos || s.ChildByFieldName("alternative") != nil || leave == nil {
		return false
	}
	verb := strings.Fields(b.f.Text(leave))[0]
	b.facts[ch.name] = nilFact{kind: "guarded", what: "if (" + ch.text + ") " + verb + " …", falsy: !ch.null}
	return true
}

// forget drops what s may change: an assigned name, or one a closure
// refers to (unless it is a const bound to a value).
func (b *blockFacts) forget(s *sitter.Node) {
	for name, fact := range b.facts {
		bound := fact.kind == "object" || fact.kind == "primitive"
		if assigns(b.f, s, name) || !bound && captured(b.f, s, name) {
			delete(b.facts, name)
		}
	}
}

// learn records what s establishes: a bound value, or a dereference.
func (b *blockFacts) learn(s *sitter.Node) {
	if name, fact, ok := boundFact(b.f, s); ok {
		b.facts[name] = fact
		return
	}
	for _, name := range derefs(b.f, s) {
		if _, ok := b.facts[name]; !ok {
			b.facts[name] = nilFact{kind: "deref", what: rules.Norm(b.f.Text(s))}
		}
	}
}

var whyText = map[string]string{
	"object":    "`%s` is never null or undefined",
	"primitive": "`%s` is never null or undefined",
	"guarded":   "the earlier `%s` in this block already left when it was",
	"deref":     "the earlier `%s` in this block would have thrown first if it were null or undefined",
}

func (b *blockFacts) report(s *sitter.Node, test string, fact nilFact) {
	why := fmt.Sprintf(whyText[fact.kind], fact.what)
	if r := []rune(why); len(r) > 160 {
		why = string(r[:156]) + "…`"
	}
	b.c.At(b.f, s, symbol(b.f, s), "defensive:"+test+"|"+fact.kind+"|"+fact.what, fmt.Sprintf("`%s` is settled here: %s. Remove the check", test, why), "")
}
