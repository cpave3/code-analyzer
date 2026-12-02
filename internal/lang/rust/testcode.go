package rust

import (
	"slices"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/lang/sitterutil"
)

// Attributes are the outer attributes (#[...]) written before an item, in
// source order. Tree-sitter keeps them as the item's preceding siblings.
func Attributes(n *sitter.Node) []*sitter.Node {
	var out []*sitter.Node
	for p := n.PrevNamedSibling(); p != nil; p = p.PrevNamedSibling() {
		switch {
		case p.Kind() == "attribute_item":
			out = append([]*sitter.Node{p}, out...)
		case sitterutil.IsComment(p.Kind()):
		default:
			return out
		}
	}
	return out
}

// AttrPath is an attribute item's path as written: "test", "tokio::test",
// "cfg", "allow".
func AttrPath(attr *sitter.Node, src []byte) string {
	for i := uint(0); i < attr.NamedChildCount(); i++ {
		if a := attr.NamedChild(i); a.Kind() == "attribute" {
			if p := a.NamedChild(0); p != nil {
				return strings.Join(strings.Fields(p.Utf8Text(src)), "")
			}
		}
	}
	return ""
}

// AttrArgs is an attribute's argument text: "(test)" for #[cfg(test)], `"x.rs"`
// for #[path = "x.rs"] ("" when it has none).
func AttrArgs(attr *sitter.Node, src []byte) string {
	for i := uint(0); i < attr.NamedChildCount(); i++ {
		if a := attr.NamedChild(i); a.Kind() == "attribute" {
			if v := a.ChildByFieldName("arguments"); v != nil {
				return v.Utf8Text(src)
			}
			if v := a.ChildByFieldName("value"); v != nil {
				return v.Utf8Text(src)
			}
		}
	}
	return ""
}

// testAttr reports an attribute that marks test code: #[test] and the test
// macros of the common async runtimes and test crates (#[tokio::test],
// #[rstest], #[test_case(..)], #[bench], ...), or #[cfg(...)] whose
// predicate names test outside a not(...).
func testAttr(attr *sitter.Node, src []byte) bool {
	p := AttrPath(attr, src)
	switch {
	case p == "test" || p == "bench" || strings.HasSuffix(p, "::test") || p == "rstest" || p == "test_case" || p == "quickcheck" || p == "proptest":
		return true
	case p == "cfg":
		preds := SplitTokens(AttrArguments(attr))
		return len(preds) == 1 && testOnly(preds[0], src)
	}
	return false
}

// AttrArguments is an attribute's argument token tree (nil when none).
func AttrArguments(attr *sitter.Node) *sitter.Node {
	for i := uint(0); i < attr.NamedChildCount(); i++ {
		if a := attr.NamedChild(i); a.Kind() == "attribute" {
			return a.ChildByFieldName("arguments")
		}
	}
	return nil
}

// SplitTokens splits a token tree's contents at its top-level commas.
func SplitTokens(tt *sitter.Node) [][]*sitter.Node {
	if tt == nil || tt.Kind() != "token_tree" {
		return nil
	}
	var out [][]*sitter.Node
	var cur []*sitter.Node
	for i := uint(1); i+1 < tt.ChildCount(); i++ { // inside the delimiters
		if c := tt.Child(i); c.Kind() == "," {
			out, cur = append(out, cur), nil
		} else {
			cur = append(cur, c)
		}
	}
	if len(cur) > 0 {
		out = append(out, cur)
	}
	return out
}

// testOnly: a cfg predicate that holds only when compiling tests: `test`,
// all(..) with one such operand, any(..) whose operands all are. A key-value
// predicate (feature = "test"), not(..) and any other name are not.
func testOnly(pred []*sitter.Node, src []byte) bool {
	if len(pred) == 0 || pred[0].Kind() != "identifier" {
		return false
	}
	name := pred[0].Utf8Text(src)
	if len(pred) == 1 {
		return name == "test"
	}
	if len(pred) != 2 || pred[1].Kind() != "token_tree" {
		return false
	}
	ops := SplitTokens(pred[1])
	only := func(p []*sitter.Node) bool { return testOnly(p, src) }
	switch name {
	case "all":
		return slices.ContainsFunc(ops, only)
	case "any":
		return len(ops) > 0 && !slices.ContainsFunc(ops, func(p []*sitter.Node) bool { return !only(p) })
	}
	return false
}

// TestItem reports whether an item is test code: an item carrying a test
// attribute or #[cfg(test)] (a `mod tests`, a test function, a test-only
// helper or impl).
func TestItem(n *sitter.Node, src []byte) bool {
	for _, a := range Attributes(n) {
		if testAttr(a, src) {
			return true
		}
	}
	return false
}

// InTest reports whether n is inside (or is) test code.
func InTest(n *sitter.Node, src []byte) bool {
	for p := n; p != nil; p = p.Parent() {
		if itemKinds[p.Kind()] && TestItem(p, src) {
			return true
		}
	}
	return false
}

// itemKinds are the item kinds attributes can mark.
var itemKinds = map[string]bool{
	"function_item": true, "mod_item": true, "impl_item": true, "struct_item": true, "enum_item": true, "union_item": true,
	"trait_item": true, "type_item": true, "const_item": true, "static_item": true, "use_declaration": true,
	"macro_definition": true, "extern_crate_declaration": true, "foreign_mod_item": true, "function_signature_item": true,
}

// SymbolName names the declaration enclosing n as the adapter names its
// symbol: fn, Type.fn, <Type as Trait>.fn, Trait.fn, inner.fn for an inline
// module; "" outside any.
func SymbolName(n *sitter.Node, src []byte) string {
	d := n
	for d != nil && !namedItems[d.Kind()] {
		d = d.Parent()
	}
	if d == nil {
		return ""
	}
	parts := []string{d.ChildByFieldName("name").Utf8Text(src)}
	for p := d.Parent(); p != nil; p = p.Parent() {
		if c := containerName(p, src); c != "" {
			parts = append([]string{c}, parts...)
		}
	}
	return strings.Join(parts, ".")
}

// namedItems are the declarations a symbol is named after.
var namedItems = map[string]bool{"function_item": true, "struct_item": true, "enum_item": true, "union_item": true, "trait_item": true, "type_item": true}

// containerName is the part of a symbol's name an enclosing impl, trait or
// module adds ("" for anything else).
func containerName(p *sitter.Node, src []byte) string {
	switch p.Kind() {
	case "impl_item":
		return implContainer(p, src)
	case "trait_item", "mod_item":
		return p.ChildByFieldName("name").Utf8Text(src)
	}
	return ""
}

// implContainer is an impl block's symbol container: Type, or <Type as
// Trait> for a trait impl.
func implContainer(n *sitter.Node, src []byte) string {
	t := n.ChildByFieldName("type")
	typ := ""
	if t != nil {
		if t.Kind() == "generic_type" && t.ChildByFieldName("type") != nil {
			t = t.ChildByFieldName("type")
		}
		typ = norm(t.Utf8Text(src))
	}
	if trait := n.ChildByFieldName("trait"); trait != nil {
		return "<" + typ + " as " + norm(trait.Utf8Text(src)) + ">"
	}
	return typ
}
