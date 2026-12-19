package rules

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"
)

// Syntax names a language's statement and branch node kinds, for the checks
// that read blocks, ifs, ternaries and switches the same way in every
// language (readability/redundant-boolean, readability/identical-branches,
// readability/immediate-return). The grammars agree on the field names
// condition, consequence and alternative; Kotlin's if has only a condition
// field, and its branches are the children around the `else` token.
type Syntax struct {
	If      string // if_statement or if_expression
	Return  string // return_statement or return_expression
	Throw   string // "" when the language has none
	Ternary string // "" when the language has none
	// Blocks are the kinds whose named children are statements (Go's block
	// holds a statement_list, which is one too).
	Blocks map[string]bool
	Symbol SymbolOf
	// Switches are the multi-way branch kinds; Arms reads one's arms.
	Switches []string
	Arms     func(f *File, n *sitter.Node) []Arm
	// CompareLiterals: comparing with true or false is redundant, because
	// the language has no nullable or truthy booleans that make it mean
	// something (Go, Rust).
	CompareLiterals bool
	// Coerce, when set, is how a condition that is not a boolean becomes
	// one (TypeScript: Boolean(%s)), for messages.
	Coerce string
	// Tails: a block's last expression, without a semicolon, is its value
	// (Rust).
	Tails bool
	// Decl reads a statement that declares one local name with a value and
	// no declared type: the name and the value.
	Decl func(f *File, s *sitter.Node) (name string, value *sitter.Node, ok bool)
	// Elif, when set, is a clause that continues an if chain and that
	// the if holds beside its other clauses (GDScript's elif_clause, with
	// condition and body fields; the else is an else_clause): an elif is
	// read as an else-if.
	Elif string
}

// Arm is one case of a switch, when, or match.
type Arm struct {
	At   *sitter.Node   // where a finding about the arm points
	Body []*sitter.Node // its statements, a trailing break left out
	// Skip: the arm cannot be merged with another as it is: it binds names
	// (a type switch case, a pattern with bindings, a smart cast), has a
	// guard, or falls through.
	Skip    bool
	Default bool
}

// Expr is the expression an expression statement holds, or s.
func Expr(s *sitter.Node) *sitter.Node {
	if s != nil && s.Kind() == "expression_statement" {
		if e := Named(s); len(e) == 1 {
			return e[0]
		}
	}
	return s
}

// Stmts is what a branch runs: a block's statements, or the branch itself
// when it is a lone statement or expression.
func (s *Syntax) Stmts(n *sitter.Node) []*sitter.Node {
	if n == nil {
		return nil
	}
	if !s.Blocks[n.Kind()] {
		return []*sitter.Node{n}
	}
	out := Code(n)
	if len(out) == 1 && out[0].Kind() == "statement_list" {
		return Code(out[0])
	}
	return out
}

// ReturnValue is the one value a return or throw gives, or nil (none, or
// several).
func (s *Syntax) ReturnValue(n *sitter.Node) *sitter.Node {
	var vals []*sitter.Node
	for _, v := range Named(n) {
		if v.Kind() == "expression_list" {
			vals = append(vals, Named(v)...)
		} else if v.Kind() != "label" {
			vals = append(vals, v)
		}
	}
	if len(vals) != 1 {
		return nil
	}
	return vals[0]
}

// Yield is what a branch gives when it does one thing: the value it returns
// (ret), or the expression it is (an expression branch, or a block that is
// only an expression without a semicolon). nil otherwise.
func (s *Syntax) Yield(branch *sitter.Node) (v *sitter.Node, ret bool) {
	stmts := s.Stmts(branch)
	if len(stmts) != 1 {
		return nil, false
	}
	e := Expr(stmts[0])
	if e.Kind() == s.Return {
		return s.ReturnValue(e), true
	}
	if stmts[0].Kind() == "expression_statement" || strings.HasSuffix(e.Kind(), "_statement") || strings.HasSuffix(e.Kind(), "_declaration") {
		return nil, false
	}
	return e, false
}

// BoolLit reads n, through parentheses, as true or false.
func BoolLit(f *File, n *sitter.Node) (value, ok bool) {
	for n != nil && n.Kind() == "parenthesized_expression" {
		inner := Named(n)
		if len(inner) != 1 {
			return false, false
		}
		n = inner[0]
	}
	if n == nil {
		return false, false
	}
	switch f.Text(n) {
	case "true":
		return true, true
	case "false":
		return false, true
	}
	return false, false
}

// IfParts are an if's condition, its branch, and its else branch (nil when
// it has none; an else-if is the inner if).
func (s *Syntax) IfParts(n *sitter.Node) (cond, then, els *sitter.Node) {
	if s.Elif != "" {
		return s.clauseParts(n)
	}
	cond, then, els = n.ChildByFieldName("condition"), n.ChildByFieldName("consequence"), n.ChildByFieldName("alternative")
	if then == nil || els == nil {
		then, els = positional(n, cond, then, els)
	}
	if els != nil && els.Kind() == "else_clause" {
		if inner := Named(els); len(inner) == 1 {
			els = inner[0]
		}
	}
	return cond, then, els
}

// positional fills an if's branches that its grammar does not name in
// fields (Kotlin): the first code after the condition, and the first after
// else.
func positional(n, cond, then, els *sitter.Node) (*sitter.Node, *sitter.Node) {
	afterElse := false
	for i := uint(0); i < n.ChildCount(); i++ {
		c := n.Child(i)
		switch {
		case c.Kind() == "else":
			afterElse = true
		case !c.IsNamed() || IsComment(c.Kind()) || cond != nil && c.Id() == cond.Id():
		case !afterElse && then == nil:
			then = c
		case afterElse && els == nil:
			els = c
		}
	}
	return then, els
}

// clauseParts are IfParts for an if or elif whose clauses are its
// children: the condition, the body, and the next clause (an elif, or the
// else's body).
func (s *Syntax) clauseParts(n *sitter.Node) (cond, then, els *sitter.Node) {
	cond, then = n.ChildByFieldName("condition"), n.ChildByFieldName("body")
	els = n.ChildByFieldName("alternative")
	if n.Kind() == s.Elif {
		els = NextCode(n)
	}
	if els != nil && els.Kind() == "else_clause" {
		els = els.ChildByFieldName("body")
	}
	return cond, then, els
}

// chains reports an if, or a clause continuing one.
func (s *Syntax) chains(n *sitter.Node) bool {
	return n.Kind() == s.If || s.Elif != "" && n.Kind() == s.Elif
}

// ElseIf reports an if that is the else branch of another.
func (s *Syntax) ElseIf(n *sitter.Node) bool {
	p := n.Parent()
	if p == nil {
		return false
	}
	if p.Kind() == "else_clause" {
		return true
	}
	if p.Kind() != s.If {
		return false
	}
	_, _, els := s.IfParts(p)
	return els != nil && els.Id() == n.Id()
}

// NextCode is the statement after the one that holds n (an expression
// statement around it included), comments skipped, or nil.
func NextCode(n *sitter.Node) *sitter.Node {
	if p := n.Parent(); p != nil && p.Kind() == "expression_statement" {
		n = p
	}
	for x := n.NextNamedSibling(); x != nil; x = x.NextNamedSibling() {
		if !IsComment(x.Kind()) {
			return x
		}
	}
	return nil
}

// Unparen is n without the parentheses around it.
func Unparen(n *sitter.Node) *sitter.Node {
	for n != nil && n.Kind() == "parenthesized_expression" {
		inner := Named(n)
		if len(inner) != 1 {
			break
		}
		n = inner[0]
	}
	return n
}

// Tokens is n's code as its leaves' text, comments left out, so two pieces
// of code that differ only in layout or comments compare equal. A node
// whose children leave some of its text out (GDScript's strings hold only
// their quotes as children) is one leaf.
func Tokens(f *File, ns ...*sitter.Node) string {
	var b strings.Builder
	for _, n := range ns {
		Walk(n, func(c *sitter.Node) bool {
			if IsComment(c.Kind()) {
				return false
			}
			leaf := c.ChildCount() == 0 || uncovered(c)
			if leaf {
				b.WriteString(f.Text(c))
				b.WriteByte(0)
			}
			return !leaf
		})
	}
	return b.String()
}

// uncovered reports a node with only anonymous children that do not span
// all of its text: content the grammar keeps in no child.
func uncovered(n *sitter.Node) bool {
	width := uint(0)
	for i := uint(0); i < n.ChildCount(); i++ {
		c := n.Child(i)
		if c.IsNamed() {
			return false
		}
		width += c.EndByte() - c.StartByte()
	}
	return width < n.EndByte()-n.StartByte()
}

// Hash is a short content hash for finding keys.
func Hash(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:6])
}
