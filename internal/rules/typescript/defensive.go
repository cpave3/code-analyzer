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
	pos  bool // passes when the value is present (x != null, x, ?. never)
}

func unparen(n *sitter.Node) *sitter.Node {
	for n != nil && n.Kind() == "parenthesized_expression" {
		if c := rules.Named(n); len(c) == 1 {
			n = c[0]
		} else {
			break
		}
	}
	return n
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
		if a := unparen(cond.ChildByFieldName("argument")); f.Text(cond.ChildByFieldName("operator")) == "!" && a != nil && a.Kind() == "identifier" {
			return nullTest{f.Text(a), text, false, false}, true
		}
	case "binary_expression":
		l, r, op := cond.ChildByFieldName("left"), cond.ChildByFieldName("right"), f.Text(cond.ChildByFieldName("operator"))
		if l == nil || r == nil || l.Kind() != "identifier" || !(r.Kind() == "null" || r.Kind() == "undefined" || f.Text(r) == "undefined") {
			return nullTest{}, false
		}
		switch op {
		case "==", "===":
			return nullTest{f.Text(l), text, true, false}, true
		case "!=", "!==":
			return nullTest{f.Text(l), text, true, true}, true
		}
	}
	return nullTest{}, false
}

// leaves reports a statement or block that ends by return or throw.
func leaves(n *sitter.Node) bool {
	if n == nil {
		return false
	}
	if n.Kind() == "statement_block" {
		s := blockStatements(n)
		if len(s) == 0 {
			return false
		}
		n = s[len(s)-1]
	}
	return n.Kind() == "return_statement" || n.Kind() == "throw_statement"
}

var closureKinds = map[string]bool{"arrow_function": true, "function_expression": true, "function": true, "function_declaration": true, "method_definition": true, "class": true}

// mentions counts identifier references to name in n, closures included
// (inClosure reports whether any is inside one).
func mentions(f *rules.File, n *sitter.Node, name string) (inClosure, assigned bool) {
	var walk func(n *sitter.Node, closure bool)
	walk = func(n *sitter.Node, closure bool) {
		closure = closure || closureKinds[n.Kind()]
		switch n.Kind() {
		case "identifier":
			if f.Text(n) == name && closure {
				inClosure = true
			}
		case "assignment_expression", "augmented_assignment_expression":
			if l := n.ChildByFieldName("left"); l != nil && l.Kind() == "identifier" && f.Text(l) == name {
				assigned = true
			}
		case "update_expression":
			if a := n.ChildByFieldName("argument"); a != nil && f.Text(a) == name {
				assigned = true
			}
		}
		for i := uint(0); i < n.NamedChildCount(); i++ {
			walk(n.NamedChild(i), closure)
		}
	}
	walk(n, false)
	return
}

var simpleStatement = map[string]bool{"expression_statement": true, "lexical_declaration": true, "variable_declaration": true}

// walkUnconditional visits nodes of s that run whenever s runs: not inside
// closures, behind && / || / ??, or in a conditional expression's branches.
func walkUnconditional(f *rules.File, s *sitter.Node, visit func(*sitter.Node)) {
	var walk func(n *sitter.Node)
	walk = func(n *sitter.Node) {
		if closureKinds[n.Kind()] || n.Kind() == "ternary_expression" {
			return
		}
		visit(n)
		if n.Kind() == "binary_expression" {
			if o := f.Text(n.ChildByFieldName("operator")); o == "&&" || o == "||" || o == "??" {
				walk(n.ChildByFieldName("left"))
				return
			}
		}
		for i := uint(0); i < n.NamedChildCount(); i++ {
			walk(n.NamedChild(i))
		}
	}
	walk(s)
}

// optionalUse finds `x?.` or `x ?? …` on a name in s, unconditionally.
func optionalUses(f *rules.File, s *sitter.Node) map[string]string {
	out := map[string]string{}
	walkUnconditional(f, s, func(n *sitter.Node) {
		switch n.Kind() {
		case "binary_expression":
			if l := n.ChildByFieldName("left"); f.Text(n.ChildByFieldName("operator")) == "??" && l != nil && l.Kind() == "identifier" {
				out[f.Text(l)] = f.Text(l) + " ?? …"
			}
		case "member_expression", "subscript_expression", "call_expression":
			obj := n.ChildByFieldName("object")
			if n.Kind() == "call_expression" {
				obj = n.ChildByFieldName("function")
			}
			if obj != nil && obj.Kind() == "identifier" && rules.Contains(n, "optional_chain") {
				for i := uint(0); i < n.ChildCount(); i++ {
					if c := n.Child(i); c.Kind() == "optional_chain" && c.StartByte() == obj.EndByte() {
						out[f.Text(obj)] = rules.Norm(f.Text(obj)) + "?."
					}
				}
			}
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
		if n.Kind() != "member_expression" {
			return
		}
		obj := n.ChildByFieldName("object")
		if obj == nil || obj.Kind() != "identifier" {
			return
		}
		for i := uint(0); i < n.ChildCount(); i++ {
			if n.Child(i).Kind() == "optional_chain" {
				return
			}
		}
		out = append(out, f.Text(obj))
	})
	return out
}

// boundFact reads `const x = new T() / {} / [] / "s" / 1`.
func boundFact(f *rules.File, s *sitter.Node) (string, nilFact, bool) {
	if s.Kind() != "lexical_declaration" || !strings.HasPrefix(f.Text(s), "const ") {
		return "", nilFact{}, false
	}
	ds := rules.Named(s)
	var decls []*sitter.Node
	for _, d := range ds {
		if d.Kind() == "variable_declarator" {
			decls = append(decls, d)
		}
	}
	if len(decls) != 1 {
		return "", nilFact{}, false
	}
	name, v := decls[0].ChildByFieldName("name"), unparen(decls[0].ChildByFieldName("value"))
	if name == nil || name.Kind() != "identifier" || v == nil {
		return "", nilFact{}, false
	}
	switch v.Kind() {
	case "new_expression", "object", "array":
		return f.Text(name), nilFact{kind: "object", what: rules.Norm(f.Text(s))}, true
	case "string", "number", "template_string":
		return f.Text(name), nilFact{kind: "primitive", what: rules.Norm(f.Text(s))}, true
	}
	return "", nilFact{}, false
}

// needlessCheck reports null/undefined and truthiness checks that an
// earlier statement of the same block already settles.
func needlessCheck(c *rules.Context) {
	for _, f := range c.Files {
		rules.Walk(f.Root(), func(b *sitter.Node) bool {
			if b.Kind() == "statement_block" {
				checkBlock(c, f, blockStatements(b))
			}
			return true
		})
	}
}

// settles reports whether a fact decides a check, and why the check is
// needless.
func settles(fact nilFact, ch nullTest) bool {
	switch fact.kind {
	case "object":
		return true
	case "primitive", "deref":
		return ch.null
	case "guarded":
		return ch.null || fact.falsy
	}
	return false
}

func checkBlock(c *rules.Context, f *rules.File, stmts []*sitter.Node) {
	facts := map[string]nilFact{}
	for _, s := range stmts {
		switch s.Kind() {
		case "for_statement", "for_in_statement", "while_statement", "do_statement", "labeled_statement", "switch_statement", "try_statement":
			clear(facts)
			continue
		}
		if s.Kind() == "if_statement" {
			if ch, ok := readCheck(f, s.ChildByFieldName("condition")); ok {
				if fact, known := facts[ch.name]; known && settles(fact, ch) {
					reportCheck(c, f, s, ch.text, fact)
					delete(facts, ch.name)
					continue
				}
				if !ch.pos && s.ChildByFieldName("alternative") == nil && leaves(s.ChildByFieldName("consequence")) {
					facts[ch.name] = nilFact{kind: "guarded", what: "if (" + ch.text + ") " + firstWord(f, s.ChildByFieldName("consequence")), falsy: !ch.null}
					continue
				}
			}
		}
		for name, use := range optionalUses(f, s) {
			if fact, known := facts[name]; known && settles(fact, nullTest{name: name, null: true}) {
				reportCheck(c, f, s, use, fact)
				delete(facts, name)
			}
		}
		for name, fact := range facts {
			inClosure, assigned := mentions(f, s, name)
			if assigned || inClosure && fact.kind != "object" && fact.kind != "primitive" {
				delete(facts, name)
			}
		}
		if name, fact, ok := boundFact(f, s); ok {
			facts[name] = fact
			continue
		}
		for _, name := range derefs(f, s) {
			if _, ok := facts[name]; !ok {
				facts[name] = nilFact{kind: "deref", what: rules.Norm(f.Text(s))}
			}
		}
	}
}

// firstWord is "return …" or "throw …" for a guard's message.
func firstWord(f *rules.File, n *sitter.Node) string {
	if n.Kind() == "statement_block" {
		if s := blockStatements(n); len(s) > 0 {
			n = s[len(s)-1]
		}
	}
	if n.Kind() == "throw_statement" {
		return "throw …"
	}
	return "return …"
}

func reportCheck(c *rules.Context, f *rules.File, s *sitter.Node, test string, fact nilFact) {
	var why string
	switch fact.kind {
	case "object", "primitive":
		why = fmt.Sprintf("`%s` is never null or undefined", fact.what)
	case "guarded":
		why = fmt.Sprintf("the earlier `%s` in this block already left when it was", fact.what)
	default:
		why = fmt.Sprintf("the earlier `%s` in this block would have thrown first if it were null or undefined", fact.what)
	}
	if r := []rune(why); len(r) > 160 {
		why = string(r[:156]) + "…`"
	}
	sym := symbol(f, s)
	c.At(f, s, sym, "defensive:"+test+"|"+fact.kind+"|"+fact.what,
		fmt.Sprintf("`%s` is settled here: %s. Remove the check", test, why), "")
}
