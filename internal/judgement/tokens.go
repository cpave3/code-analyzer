package judgement

import (
	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/lang/sitterutil"
)

// token is a leaf of code. A word is a name or a literal.
type token struct {
	text string
	word bool
	row  int // 0-based line
}

// tokens are the leaves of a node, comments left out; a literal is one.
func tokens(g *grammar, n *sitter.Node, src []byte) []token {
	var out []token
	var visit func(*sitter.Node)
	visit = func(n *sitter.Node) {
		kind := n.Kind()
		switch {
		case sitterutil.IsComment(kind):
		case n.ChildCount() == 0 || g.literals[kind]:
			out = append(out, token{n.Utf8Text(src), g.literals[kind] || n.IsNamed(), int(n.StartPosition().Row)})
		default:
			for i := uint(0); i < n.ChildCount(); i++ {
				visit(n.Child(i))
			}
		}
	}
	visit(n)
	return out
}
