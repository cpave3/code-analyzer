package golang

import (
	"fmt"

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
		if found {
			return false
		}
		switch n.Kind() {
		case "assignment_statement", "short_var_declaration", "var_spec":
			if l := n.ChildByFieldName("left"); l != nil && rules.CountIdents(f, l, map[string]bool{"identifier": true})[name] > 0 {
				found = true
			}
			if nm := n.ChildByFieldName("name"); nm != nil && f.Text(nm) == name {
				found = true
			}
		case "inc_dec_statement":
			found = f.Text(rules.Named(n)[0]) == name
		case "unary_expression":
			if a := n.ChildByFieldName("operand"); f.Text(n.ChildByFieldName("operator")) == "&" && a != nil && f.Text(a) == name {
				found = true
			}
		case "func_literal":
			found = rules.CountIdents(f, n, map[string]bool{"identifier": true})[name] > 0
			return false
		}
		return !found
	})
	return found
}

var simple = map[string]bool{"expression_statement": true, "assignment_statement": true, "short_var_declaration": true, "inc_dec_statement": true, "send_statement": true}

// derefs lists names whose fields s reads, or that s dereferences with *,
// unconditionally: not inside a closure or behind && / ||.
func derefs(f *rules.File, s *sitter.Node) []string {
	if !simple[s.Kind()] {
		return nil
	}
	var out []string
	rules.Walk(s, func(n *sitter.Node) bool {
		switch n.Kind() {
		case "func_literal":
			return false
		case "binary_expression":
			if o := f.Text(n.ChildByFieldName("operator")); o == "&&" || o == "||" {
				return false
			}
		case "selector_expression":
			op := n.ChildByFieldName("operand")
			if op != nil && op.Kind() == "identifier" && !calledFunction(n) {
				out = append(out, f.Text(op))
			}
		case "unary_expression":
			if a := n.ChildByFieldName("operand"); f.Text(n.ChildByFieldName("operator")) == "*" && a != nil && a.Kind() == "identifier" {
				out = append(out, f.Text(a))
			}
		}
		return true
	})
	return out
}

// needlessCheck reports nil checks that an earlier statement of the same
// block already settles.
func needlessCheck(c *rules.Context) {
	for _, f := range c.Files {
		rules.Walk(f.Root(), func(b *sitter.Node) bool {
			if b.Kind() == "block" {
				checkBlock(c, f, statements(b))
			}
			return true
		})
	}
}

func checkBlock(c *rules.Context, f *rules.File, stmts []*sitter.Node) {
	facts := map[string]nilFact{}
	for _, s := range stmts {
		if s.Kind() == "if_statement" && s.ChildByFieldName("initializer") == nil {
			if name, op := nilCheck(f, s.ChildByFieldName("condition")); name != "" {
				if fact, ok := facts[name]; ok {
					reportCheck(c, f, s, name, op, fact)
					delete(facts, name)
					continue
				}
				if cons := s.ChildByFieldName("consequence"); op == "==" && cons != nil && s.ChildByFieldName("alternative") == nil && exits(f, cons) {
					facts[name] = nilFact{"guarded", "if " + name + " == nil { " + rules.Norm(f.Text(statements(cons)[len(statements(cons))-1])) + " }"}
					continue
				}
			}
		}
		switch s.Kind() {
		case "for_statement", "select_statement", "labeled_statement":
			clear(facts)
			continue
		}
		for name := range facts {
			if touches(f, s, name) {
				delete(facts, name)
			}
		}
		if s.Kind() == "short_var_declaration" || s.Kind() == "assignment_statement" {
			l, r := rules.Named(s.ChildByFieldName("left")), rules.Named(s.ChildByFieldName("right"))
			if len(l) == 1 && len(r) == 1 && l[0].Kind() == "identifier" && neverNil(f, r[0]) {
				facts[f.Text(l[0])] = nilFact{"bound", rules.Norm(f.Text(s))}
				continue
			}
		}
		for _, name := range derefs(f, s) {
			if _, ok := facts[name]; !ok {
				facts[name] = nilFact{"deref", rules.Norm(f.Text(s))}
			}
		}
	}
}

func reportCheck(c *rules.Context, f *rules.File, s *sitter.Node, name, op string, fact nilFact) {
	verdict := "never true"
	if op == "!=" {
		verdict = "always true"
	}
	var why string
	switch fact.kind {
	case "bound":
		why = fmt.Sprintf("`%s` cannot be nil", fact.what)
	case "guarded":
		why = fmt.Sprintf("the earlier `%s` in this block already returned when it was", fact.what)
	default:
		why = fmt.Sprintf("the earlier `%s` in this block would have panicked first if it were", fact.what)
	}
	sym := funcName(f, s)
	c.At(f, s, sym, "defensive:"+name+" "+op+" nil|"+fact.kind+"|"+fact.what,
		fmt.Sprintf("`%s %s nil` is %s here: %s. Remove the check", name, op, verdict, why), "")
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
