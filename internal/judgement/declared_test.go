package judgement

import (
	"testing"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/lang"
	lgo "github.com/cameron/code-evaluator/internal/lang/golang"
	"github.com/cameron/code-evaluator/internal/lang/sitterutil"
	lts "github.com/cameron/code-evaluator/internal/lang/typescript"
)

// A name field marks a declaration only in a declaration: a JSX tag, a
// generic or qualified type and an import or export specifier name a use.
func TestDeclaredName(t *testing.T) {
	for _, tc := range []struct {
		g      *grammar
		parser lang.SyntaxParser
		src    string
		// decls are declared somewhere; used are used somewhere and never
		// declared.
		decls, used []string
	}{
		{tsGrammar, lts.New(), `import { pad as padded } from "./util";
export { Header };
type Options<T> = { value: T };
class Shelf { place(): Options<string> { return { value: "" }; } }
function Header({ size }: { size: number }) {
  return <div><Picker /><Menu.Item>{padded(size)}</Menu.Item></div>;
}
`, []string{"Options", "T", "Shelf", "place", "Header", "value"}, []string{"pad", "Picker", "Menu", "Item"}},
		{goGrammar, lgo.New(), `package a

import alias "example.com/layout"

type Row struct{ Cols int }

func Make(r Row) alias.Grid { return alias.Grid{Cols: r.Cols} }
`, []string{"Row", "Cols", "Make", "r"}, []string{"Grid"}},
	} {
		tree, err := tc.parser.ParseSyntax([]byte(tc.src))
		if err != nil {
			t.Fatal(err)
		}
		decls, uses := map[string]bool{}, map[string]bool{}
		sitterutil.Walk(tree.RootNode(), func(n *sitter.Node) bool {
			if tc.g.names[n.Kind()] {
				if tc.g.declaredName(n) {
					decls[n.Utf8Text([]byte(tc.src))] = true
				} else {
					uses[n.Utf8Text([]byte(tc.src))] = true
				}
			}
			return true
		})
		tree.Close()
		for _, d := range tc.decls {
			if !decls[d] {
				t.Errorf("%s: %s should be declared; declared %v", tc.g.id, d, decls)
			}
		}
		for _, u := range tc.used {
			if !uses[u] || decls[u] {
				t.Errorf("%s: %s should be a use only; used %v, declared %v", tc.g.id, u, uses, decls)
			}
		}
	}
}
