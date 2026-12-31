package gdscript

import (
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/lang/sitterutil"
	"github.com/cameron/code-evaluator/internal/model"
)

// keywords the grammar reads as identifiers.
var keywords = map[string]bool{"self": true, "super": true}

// Keyword reports an identifier that is a keyword (self, super).
func Keyword(name string) bool { return keywords[name] }

// refs records name-based identifier uses and the res:// paths of
// extends, preload() and load(). Declaration names (a name node, a
// parameter, a loop or pattern variable), annotation names, comments and
// strings are not uses.
func (p *fileParser) refs(n *sitter.Node) {
	switch k := n.Kind(); {
	case sitterutil.IsComment(k), k == "string", k == "string_name", k == "node_path", k == "get_node":
		return
	case k == "annotation":
		if args := n.ChildByFieldName("arguments"); args != nil {
			p.refs(args)
		}
		return
	case k == "attribute":
		p.attribute(n)
	case k == "identifier":
		if t := p.text(n); !keywords[t] && !DeclaredName(n) {
			p.pf.Refs[t]++
		}
		return
	case k == "extends_statement", k == "call", k == "attribute_call":
		p.importOf(n)
	}
	for i := uint(0); i < n.ChildCount(); i++ {
		p.refs(n.Child(i))
	}
}

// attribute records object.member for an attribute that starts with a
// plain name (Inventory.remove()); its parts are visited as uses.
func (p *fileParser) attribute(n *sitter.Node) {
	parts := named(n)
	if len(parts) < 2 || parts[0].Kind() != "identifier" || keywords[p.text(parts[0])] {
		return
	}
	member := parts[1]
	if member.Kind() == "attribute_call" || member.Kind() == "attribute_subscript" {
		member = member.NamedChild(0)
	}
	if member != nil && member.Kind() == "identifier" {
		p.pf.Refs[p.text(parts[0])+"."+p.text(member)]++
	}
}

// declParents are the parents whose first child declares a name: the
// parameter forms and a match pattern's var binding.
var declParents = sitterutil.Kinds("parameters", "typed_parameter", "default_parameter", "typed_default_parameter", "variadic_parameter", "pattern_binding")

// DeclaredName reports an identifier that declares a name: a parameter, a
// for loop's variable, an enumerator or a match pattern binding.
func DeclaredName(n *sitter.Node) bool {
	par := n.Parent()
	if par == nil {
		return false
	}
	switch k := par.Kind(); {
	case k == "parameters":
		return true
	case declParents[k]:
		first := par.NamedChild(0)
		return first != nil && first.Id() == n.Id()
	case k == "for_statement", k == "enumerator":
		left := par.ChildByFieldName("left")
		return left != nil && left.Id() == n.Id()
	}
	return false
}

// loaders are the calls whose string argument names a resource.
var loaders = map[string]bool{"preload": true, "load": true}

// importOf records the path an extends statement, a preload()/load() call
// or ResourceLoader.load() names with a string literal, and the class an
// extends statement names.
func (p *fileParser) importOf(n *sitter.Node) {
	var lit *sitter.Node
	kind := "extends"
	switch n.Kind() {
	case "extends_statement":
		lit = firstNamed(n)
		if lit != nil && lit.Kind() == "type" { // extends ClassName
			p.pf.Imports = append(p.pf.Imports, model.Import{Path: p.text(lit), Name: kind, Line: line(n)})
			return
		}
	case "call", "attribute_call":
		kind = p.text(Callee(n))
		if !loaders[kind] || n.Kind() == "attribute_call" && !resourceLoader(n, p.src) {
			return
		}
		lit = firstNamed(n.ChildByFieldName("arguments"))
	}
	if lit == nil || lit.Kind() != "string" {
		return
	}
	p.pf.Imports = append(p.pf.Imports, model.Import{Path: StringValue(lit, p.src), Name: kind, Line: line(n)})
}

// resourceLoader reports a method call whose object is ResourceLoader.
func resourceLoader(call *sitter.Node, src []byte) bool {
	prev := call.PrevNamedSibling()
	return prev != nil && text(prev, src) == "ResourceLoader"
}

func firstNamed(n *sitter.Node) *sitter.Node {
	if kids := named(n); len(kids) > 0 {
		return kids[0]
	}
	return nil
}

// StringValue is a string literal's content without its quotes (and raw
// prefix); escapes are kept as written.
func StringValue(lit *sitter.Node, src []byte) string {
	t := strings.TrimPrefix(text(lit, src), "r")
	for _, q := range []string{`"""`, `'''`, `"`, `'`} {
		if len(t) >= 2*len(q) && strings.HasPrefix(t, q) && strings.HasSuffix(t, q) {
			return t[len(q) : len(t)-len(q)]
		}
	}
	return t
}
