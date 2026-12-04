package rules

import (
	"fmt"

	sitter "github.com/tree-sitter/go-tree-sitter"
)

// Branches are identical when their code is the same token for token,
// comments and layout aside (SonarSource's S1871 and S3923). As in
// SonarSource's rules, a branch of a single statement is reported only when
// every branch of its chain, the last an else or default, is the same:
// merging two one-line cases trades one line for a longer condition, while
// a chain whose branches all agree does not need its conditions at all.

// IdenticalBranches reports branches of an if chain, a switch (when,
// match) or a ternary that do the same thing.
func IdenticalBranches(c *Context, s *Syntax) {
	kinds := append([]string{s.If}, s.Switches...)
	if s.Ternary != "" {
		kinds = append(kinds, s.Ternary)
	}
	c.EachNode(false, kinds, func(f *File, n *sitter.Node) {
		switch {
		case n.Kind() == s.If:
			if !s.ElseIf(n) {
				s.identicalArms(c, f, n, "if/else chain", s.chain(n))
			}
		case n.Kind() == s.Ternary:
			a, b := n.ChildByFieldName("consequence"), n.ChildByFieldName("alternative")
			if a != nil && b != nil && Tokens(f, a) == Tokens(f, b) {
				c.AtNode(f, n, s.Symbol, "identical:"+Hash(Tokens(f, n)),
					fmt.Sprintf("both branches of the ternary are `%s`: the condition makes no difference", Norm(f.Text(a))), "")
			}
		case s.Arms != nil:
			s.identicalArms(c, f, n, map[string]string{"when_expression": "when", "match_expression": "match"}[n.Kind()], s.Arms(f, n))
		}
	})
}

// chain is an if's branches: its own, each else-if's, and the final else's.
func (s *Syntax) chain(n *sitter.Node) []Arm {
	var arms []Arm
	for x := n; x != nil; {
		_, then, els := s.IfParts(x)
		arms = append(arms, Arm{At: x, Body: s.Stmts(then)})
		switch {
		case els == nil:
			return arms
		case els.Kind() == s.If:
			x = els
		default:
			return append(arms, Arm{At: els, Body: s.Stmts(els), Default: true})
		}
	}
	return arms
}

func (s *Syntax) identicalArms(c *Context, f *File, n *sitter.Node, what string, arms []Arm) {
	if what == "" {
		what = "switch"
	}
	if len(arms) < 2 {
		return
	}
	code := make([]string, len(arms))
	same, whole := true, arms[len(arms)-1].Default
	for i, a := range arms {
		if !a.Skip && len(a.Body) > 0 {
			code[i] = Tokens(f, a.Body...)
		}
		same = same && code[i] != "" && code[i] == code[0]
	}
	if same && whole {
		c.AtNode(f, n, s.Symbol, "identical-all:"+Hash(Tokens(f, n)),
			fmt.Sprintf("every branch of this %s does the same thing: the conditions make no difference, so keep the code once without them", what), "")
		return
	}
	for i := 1; i < len(arms); i++ {
		if code[i] == "" || len(arms[i].Body) < 2 {
			continue
		}
		for j := 0; j < i; j++ {
			if code[j] == code[i] {
				c.AtNode(f, arms[i].At, s.Symbol, "identical:"+Hash(Tokens(f, arms[i].At)),
					fmt.Sprintf("this branch of the %s does the same as the one at line %d (%d statements): merge their conditions, or move the shared code out", what, Line(arms[j].At), len(arms[i].Body)), "")
				break
			}
		}
	}
}
