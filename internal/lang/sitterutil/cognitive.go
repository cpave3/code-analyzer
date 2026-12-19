package sitterutil

import sitter "github.com/tree-sitter/go-tree-sitter"

// CognitiveSpec describes a language for cognitive complexity, after the
// SonarSource definition (G. Ann Campbell, "Cognitive Complexity", 2017).
type CognitiveSpec struct {
	// If is the if statement. Its consequence nests; an else-if (an if in
	// its alternative) and a plain else add 1 each, with no nesting
	// increment.
	If string
	// ElseClause wraps an if's alternative ("" when the alternative is the
	// statement itself).
	ElseClause string
	// ElseIf, when set, is a clause that continues an if chain and that
	// the if holds as a child beside its other clauses (GDScript's elif):
	// it scores as an else-if. Every ElseIf and ElseClause child of the if
	// is then an alternative.
	ElseIf string
	// Nesting kinds add 1 plus the nesting level and raise it for their
	// children: switch and select as a whole, loops, catch, the ternary.
	Nesting map[string]bool
	// Functions (closures, lambdas, nested functions) raise the nesting level
	// for their bodies and add nothing themselves.
	Functions map[string]bool
	// Jump adds 1 for a break in flow to a label: goto, labelled break or
	// continue.
	Jump func(n *sitter.Node) bool
	// Logical is the operator of a boolean binary expression ("&&", "||",
	// "??"), or "".
	Logical func(n *sitter.Node) string
	// Call is the kind of a call, whose function field names what it calls;
	// a call of the callable's own name is direct recursion and adds 1.
	Call string
	// Parens is the parenthesized expression, transparent to a sequence of
	// boolean operators.
	Parens string
	// Conditional, when set, picks out further nodes that score like a
	// Nesting kind only in some forms (Rust's let-else: a let declaration
	// with an else block). nil for languages without such a form.
	Conditional func(n *sitter.Node) bool
	// Branches, when set, returns an if's consequence and alternative for a
	// grammar that does not name them in fields (Kotlin). nil reads the
	// consequence and alternative fields.
	Branches func(n *sitter.Node) (consequence, alternative *sitter.Node)
	// Callee, when set, returns what a call calls for a grammar without a
	// function field (Kotlin). nil reads the function field.
	Callee func(call *sitter.Node) *sitter.Node
	// ElseCharged, when set, says whether a plain else (not an else-if)
	// adds 1: SonarSource's Kotlin implementation charges an if expression's
	// else only when it is a block. nil charges every else.
	ElseCharged func(alt *sitter.Node) bool
}

// Cognitive is the cognitive complexity of a callable's body. name is the
// callable's own name, for direct recursion ("" to skip it).
func Cognitive(body *sitter.Node, src []byte, name string, spec *CognitiveSpec) int {
	c := &cognitive{spec: spec, src: src, name: name}
	c.walk(body, 0)
	return c.total
}

type cognitive struct {
	spec  *CognitiveSpec
	src   []byte
	name  string
	total int
}

func (c *cognitive) walk(n *sitter.Node, nesting int) {
	if n == nil {
		return
	}
	s, k := c.spec, n.Kind()
	switch {
	case k == s.If:
		c.ifChain(n, nesting, false)
		return
	case s.Nesting[k], s.Conditional != nil && s.Conditional(n):
		c.total += 1 + nesting
		c.children(n, nesting+1)
		return
	case s.Functions[k]:
		c.children(n, nesting+1)
		return
	case s.Logical(n) != "":
		c.logical(n, nesting)
		return
	case s.Jump(n), k == s.Call && c.recursive(n):
		c.total++
	}
	c.children(n, nesting)
}

func (c *cognitive) children(n *sitter.Node, nesting int) {
	for i := uint(0); i < n.ChildCount(); i++ {
		c.walk(n.Child(i), nesting)
	}
}

// ifChain scores an if, then its else-ifs and else at the same level.
func (c *cognitive) ifChain(n *sitter.Node, nesting int, elseIf bool) {
	if elseIf {
		c.total++
	} else {
		c.total += 1 + nesting
	}
	cons, alt := n.ChildByFieldName("consequence"), n.ChildByFieldName("alternative")
	if c.spec.Branches != nil {
		cons, alt = c.spec.Branches(n)
	}
	for i := uint(0); i < n.ChildCount(); i++ {
		switch ch := n.Child(i); {
		case cons != nil && ch.Id() == cons.Id():
			c.walk(ch, nesting+1)
		case c.alternativeOf(ch, alt):
			c.alternative(ch, nesting)
		default:
			c.walk(ch, nesting) // the condition (and a Go initializer)
		}
	}
}

// alternativeOf reports an if's child that is its alternative: alt, or an
// elif or else clause of a language whose if holds them as children
// (ElseIf set).
func (c *cognitive) alternativeOf(ch, alt *sitter.Node) bool {
	if c.spec.ElseIf != "" {
		return ch.Kind() == c.spec.ElseIf || ch.Kind() == c.spec.ElseClause
	}
	return alt != nil && ch.Id() == alt.Id()
}

// chains reports an if, or an elif continuing one.
func (c *cognitive) chains(kind string) bool {
	return kind == c.spec.If || c.spec.ElseIf != "" && kind == c.spec.ElseIf
}

func (c *cognitive) alternative(alt *sitter.Node, nesting int) {
	if alt.Kind() == c.spec.ElseClause {
		for i := uint(0); i < alt.NamedChildCount(); i++ {
			if ch := alt.NamedChild(i); !IsComment(ch.Kind()) {
				alt = ch
				break
			}
		}
	}
	if c.chains(alt.Kind()) {
		c.ifChain(alt, nesting, true)
		return
	}
	if c.spec.ElseCharged == nil || c.spec.ElseCharged(alt) {
		c.total++ // else
	}
	c.walk(alt, nesting+1)
}

// logical scores a tree of boolean operators: 1 per run of like operators
// in source order (a && b && c is 1, a && b || c is 2). Operands are walked
// as usual.
func (c *cognitive) logical(n *sitter.Node, nesting int) {
	var ops []string
	var operands []*sitter.Node
	var flatten func(*sitter.Node)
	flatten = func(x *sitter.Node) {
		if x.Kind() == c.spec.Parens && x.NamedChildCount() == 1 && c.spec.Logical(x.NamedChild(0)) != "" {
			x = x.NamedChild(0)
		}
		op := c.spec.Logical(x)
		if op == "" {
			operands = append(operands, x)
			return
		}
		flatten(x.ChildByFieldName("left"))
		ops = append(ops, op)
		flatten(x.ChildByFieldName("right"))
	}
	flatten(n)
	for i, op := range ops {
		if i == 0 || ops[i-1] != op {
			c.total++
		}
	}
	for _, o := range operands {
		c.walk(o, nesting)
	}
}

// recursive: a call of the callable's own name, unqualified.
func (c *cognitive) recursive(call *sitter.Node) bool {
	fn := call.ChildByFieldName("function")
	if c.spec.Callee != nil {
		fn = c.spec.Callee(call)
	}
	return c.name != "" && fn != nil && fn.Kind() == "identifier" && fn.Utf8Text(c.src) == c.name
}

// Kinds is a set of node kinds.
// ElseIf reports an if (ifKind) that continues an else-if chain: its
// parent is elseKind (the if itself in Go and C#, which hold the else
// branch directly; an else clause in TypeScript and Rust).
func ElseIf(n *sitter.Node, ifKind, elseKind string) bool {
	return n.Kind() == ifKind && n.Parent() != nil && n.Parent().Kind() == elseKind
}

func Kinds(kinds ...string) map[string]bool {
	out := map[string]bool{}
	for _, k := range kinds {
		out[k] = true
	}
	return out
}

// Operator is a binary expression's operator when it is one of ops, else "".
func Operator(n *sitter.Node, ops ...string) string {
	if n.Kind() != "binary_expression" {
		return ""
	}
	op := n.ChildByFieldName("operator")
	if op == nil {
		return ""
	}
	for _, o := range ops {
		if op.Kind() == o {
			return o
		}
	}
	return ""
}
