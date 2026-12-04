package rules

import (
	"fmt"
	"slices"

	sitter "github.com/tree-sitter/go-tree-sitter"
)

// ImmediateReturns reports a local that is declared and, in the very next
// statement, returned or thrown as it is (SonarSource's S1488): the name
// adds a line and a step to follow, and nothing else, unless it says what
// the expression does not. A declaration with a type is not read (the type
// may convert, or check, the value).
func ImmediateReturns(c *Context, s *Syntax) {
	var kinds []string
	for k := range s.Blocks {
		kinds = append(kinds, k)
	}
	slices.Sort(kinds)
	c.EachNode(false, kinds, func(f *File, blk *sitter.Node) {
		stmts := Code(blk)
		for i := 0; i+1 < len(stmts); i++ {
			name, val, ok := s.Decl(f, stmts[i])
			if !ok {
				continue
			}
			what, verb := s.gives(f, stmts[i+1], i+2 == len(stmts), name)
			if what == "" {
				continue
			}
			c.AtNode(f, stmts[i], s.Symbol, "immediate:"+name+"|"+Hash(Tokens(f, stmts[i], stmts[i+1])),
				fmt.Sprintf("`%s` is %s right after it is assigned: %s `%s` directly, unless the name says something the expression does not", name, what, verb, Norm(f.Text(val))), "")
		}
	})
}

// gives says how a statement hands on the local name: returned, thrown, or
// (last in a Rust block) the block's value; "" when it does not.
func (s *Syntax) gives(f *File, next *sitter.Node, last bool, name string) (what, verb string) {
	is := func(n *sitter.Node) bool { return n != nil && n.Kind() == "identifier" && f.Text(n) == name }
	e := Expr(next)
	switch {
	case e.Kind() == s.Return && is(s.ReturnValue(e)):
		return "returned", "return"
	case s.Throw != "" && e.Kind() == s.Throw && is(s.ReturnValue(e)):
		return "thrown", "throw"
	case s.Tails && last && next.Kind() != "expression_statement" && is(next):
		return "the block's value", "end the block with"
	}
	return "", ""
}
