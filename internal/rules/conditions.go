package rules

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"
)

// A condition is a boolean expression of && and || read as groups: a run of
// one operator (a || b || c, however long) is one group, and a group of the
// other operator inside it, in parentheses, is a nested group. Parentheses
// around a group of the same operator change nothing, and a negated group
// counts as its De Morgan dual: a && !(b || c) is the flat a && !b && !c,
// while a && !(b && c) nests an || group. The grammars of every supported
// language share the node kinds read here: binary_expression with an
// operator field, parenthesized_expression and a prefix `!` (Rust's
// let_chain is a run of &&, C#'s and/or patterns are runs too; GDScript's
// binary_operator names its operator op, and it negates with `!` or `not`).

// Condition is the shape of one condition.
type Condition struct {
	Node *sitter.Node
	// Depth is the number of alternating levels: 1 for a flat run.
	Depth int
	// Nested counts the groups inside a group of the other operator, at any
	// level.
	Nested int
	// Operands counts the operands that are not themselves groups.
	Operands int
	// Op is the top-level group's operator. Groups are the groups to name:
	// the top-level group's nested groups, or, when it has only one and
	// that one has groups of its own, those (and so on down).
	Op     string
	Groups []*sitter.Node
	// Bare: some nested group has no parentheses of its own, so reading it
	// relies on && binding tighter than ||.
	Bare bool
}

// cgroup is one run of an operator while a condition is measured.
type cgroup struct {
	op       string
	node     *sitter.Node
	operands int
	children []*cgroup
	bare     bool // no parentheses or `!` around it
}

// logical reads n as a run of && or || (in C# patterns, and or or): its
// operator and its two (let_chain: several) operands.
func logical(src []byte, n *sitter.Node) (string, []*sitter.Node) {
	switch n.Kind() {
	case "binary_expression", "binary_operator", "and_pattern", "or_pattern":
		o, l, r := binary(n)
		if o == nil || l == nil || r == nil {
			return "", nil
		}
		switch text(src, o) {
		case "&&", "and":
			return "&&", []*sitter.Node{l, r}
		case "||", "or":
			return "||", []*sitter.Node{l, r}
		}
	case "let_chain":
		return "&&", Named(n)
	}
	return "", nil
}

// binary is a binary expression's operator and operands (GDScript's
// binary_operator names its operator op).
func binary(n *sitter.Node) (op, left, right *sitter.Node) {
	op = n.ChildByFieldName("operator")
	if n.Kind() == "binary_operator" {
		op = n.ChildByFieldName("op")
	}
	return op, n.ChildByFieldName("left"), n.ChildByFieldName("right")
}

// negation reports a prefix `!` (GDScript also writes `not`).
func negation(src []byte, n *sitter.Node) bool {
	switch n.Kind() {
	case "unary_expression", "prefix_unary_expression", "unary_operator":
		op := ""
		if n.ChildCount() > 0 {
			op = text(src, n.Child(0))
		}
		return op == "!" || op == "not"
	}
	return false
}

// unwrap looks through parentheses and `!`, and says whether an odd number
// of `!` was passed.
func unwrap(src []byte, n *sitter.Node) (*sitter.Node, bool) {
	negated := false
	for {
		switch n.Kind() {
		case "parenthesized_expression", "parenthesized_pattern":
			inner := Named(n)
			if len(inner) != 1 {
				return n, negated
			}
			n = inner[0]
		case "unary_expression", "prefix_unary_expression", "unary_operator":
			inner := Named(n)
			if !negation(src, n) || len(inner) == 0 {
				return n, negated
			}
			n, negated = inner[len(inner)-1], !negated
		default:
			return n, negated
		}
	}
}

func text(src []byte, n *sitter.Node) string { return string(src[n.StartByte():n.EndByte()]) }

// ConditionRoot reports whether n is a whole condition: a run of && or ||
// (through parentheses and `!`) that is not an operand of a larger one.
func ConditionRoot(src []byte, n *sitter.Node) bool { return conditionRoot(src, n) }

// Transparent reports a node a condition is read through: parentheses and
// a prefix `!`.
func Transparent(src []byte, n *sitter.Node) bool { return transparent(src, n) }

func dual(op string) string {
	if op == "&&" {
		return "||"
	}
	return "&&"
}

// transparent reports a node that unwrap looks through.
func transparent(src []byte, n *sitter.Node) bool {
	switch n.Kind() {
	case "parenthesized_expression", "parenthesized_pattern":
		return true
	}
	return negation(src, n)
}

// conditionRoot reports whether n is a whole condition: a run of && or ||
// that is not an operand of a larger one.
func conditionRoot(src []byte, n *sitter.Node) bool {
	if op, _ := logical(src, n); op == "" {
		return false
	}
	p := n.Parent()
	for p != nil && transparent(src, p) {
		p = p.Parent()
	}
	if p == nil {
		return true
	}
	op, _ := logical(src, p)
	return op == ""
}

// collect adds n's operands to g: a run of g's operator joins it, any other
// group becomes a child.
func collect(src []byte, g *cgroup, n *sitter.Node) {
	u, negated := unwrap(src, n)
	op, operands := logical(src, u)
	if op == "" {
		g.operands++
		return
	}
	if negated {
		op = dual(op)
	}
	if op == g.op {
		for _, o := range operands {
			collect(src, g, o)
		}
		return
	}
	if op == "&&" && !negated && isRange(src, operands) {
		g.operands++ // lo <= x && x <= hi is one idea: x is in a range
		return
	}
	child := &cgroup{op: op, node: n, bare: u.Id() == n.Id()}
	for _, o := range operands {
		collect(src, child, o)
	}
	g.children = append(g.children, child)
}

// comparisons are the operators a range check is made of.
var comparisons = map[string]bool{"<": true, "<=": true, ">": true, ">=": true}

// bound is one comparison read as an order: lo < hi (or <=), whatever way
// round it was written.
type bound struct{ lo, hi string }

// asBound reads a comparison, through parentheses, as a bound.
func asBound(src []byte, n *sitter.Node) (bound, bool) {
	u, negated := unwrap(src, n)
	if negated || u.Kind() != "binary_expression" && u.Kind() != "binary_operator" {
		return bound{}, false
	}
	op, l, r := binary(u)
	if op == nil || l == nil || r == nil || !comparisons[text(src, op)] {
		return bound{}, false
	}
	b := bound{strings.Join(strings.Fields(text(src, l)), " "), strings.Join(strings.Fields(text(src, r)), " ")}
	if t := text(src, op); t == ">" || t == ">=" {
		b.lo, b.hi = b.hi, b.lo
	}
	return b, true
}

// isRange reports a pair of comparisons that bound one value from both
// sides: lo <= x && x <= hi, x >= lo && x < hi.
func isRange(src []byte, operands []*sitter.Node) bool {
	if len(operands) != 2 {
		return false
	}
	a, ok1 := asBound(src, operands[0])
	b, ok2 := asBound(src, operands[1])
	// The shared value is above one bound and below the other.
	return ok1 && ok2 && (a.hi == b.lo || a.lo == b.hi)
}

// measure returns a group's depth, nested groups and operands, and
// whether a group inside it is bare.
func (g *cgroup) measure() (depth, nested, operands int, bare bool) {
	operands = g.operands
	for _, c := range g.children {
		d, n, o, b := c.measure()
		depth = max(depth, d)
		nested += 1 + n
		operands += o
		bare = bare || b || c.bare
	}
	return depth + 1, nested, operands, bare
}

// MeasureCondition measures the condition rooted at n (see conditionRoot).
func MeasureCondition(src []byte, n *sitter.Node) Condition {
	op, operands := logical(src, n)
	g := &cgroup{op: op, node: n}
	for _, o := range operands {
		collect(src, g, o)
	}
	c := Condition{Node: n, Op: op}
	c.Depth, c.Nested, c.Operands, c.Bare = g.measure()
	// A guard around one big group (a && (b || (c && d))) is named from
	// inside that group: its own groups are the parts to name.
	shown := g
	for len(shown.children) == 1 && len(shown.children[0].children) > 0 {
		shown = shown.children[0]
	}
	for _, ch := range shown.children {
		c.Groups = append(c.Groups, ch.node)
	}
	return c
}

// EachCondition calls fn with every whole condition in the context's
// production files.
func (c *Context) EachCondition(fn func(f *File, cond Condition)) {
	for _, f := range c.Files {
		if f.Test() {
			continue
		}
		Walk(f.Root(), func(n *sitter.Node) bool {
			if conditionRoot(f.Source(), n) {
				fn(f, MeasureCondition(f.Source(), n))
			}
			return true
		})
	}
}

// MixedConditions reports conditions whose && and || alternate past the
// configured limits (Defects.MixedCondition): deeper than MaxDepth levels,
// or with more than MaxNested groups of the other operator. advice, when
// set, gives a language's own advice for the condition (a LINQ predicate)
// in place of the general one.
func MixedConditions(c *Context, symbol SymbolOf, advice func(*File, *sitter.Node) string) {
	limits := c.Config.Defects.MixedCondition
	c.EachCondition(func(f *File, cond Condition) {
		if cond.Depth <= limits.Depth() && cond.Nested <= limits.Nested() {
			return
		}
		todo := "Give each group a name that says what it means (a local boolean, or a small predicate named for the rule it checks) and combine the names, so the condition reads as one level"
		if advice != nil {
			if a := advice(f, cond.Node); a != "" {
				todo = a
			}
		}
		msg := mixedMessage(f, cond) + " " + todo
		h := sha256.Sum256([]byte(strings.Join(strings.Fields(f.Text(cond.Node)), " ")))
		c.AtNode(f, cond.Node, symbol, "mixed|"+hex.EncodeToString(h[:6]), msg, "")
	})
}

// mixedMessage says how the condition alternates and which groups it
// nests.
func mixedMessage(f *File, cond Condition) string {
	var groups []string
	for i, g := range cond.Groups {
		if i == 3 {
			groups = append(groups, fmt.Sprintf("%d more", len(cond.Groups)-3))
			break
		}
		groups = append(groups, "`"+excerpt(f.Text(g))+"`")
	}
	bare := ""
	if cond.Bare {
		bare = " Some groups have no parentheses, so reading them relies on `&&` binding tighter than `||`."
	}
	return fmt.Sprintf("condition alternates `%s` and `%s` %d levels deep, with %d nested group(s) and %d operands; the groups to name: %s.%s",
		cond.Op, dual(cond.Op), cond.Depth, cond.Nested, cond.Operands, strings.Join(groups, ", "), bare)
}

// excerpt shortens code to one line of at most 100 characters.
func excerpt(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 100 {
		return string(r[:97]) + "..."
	}
	return s
}
