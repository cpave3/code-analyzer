package rust

import (
	"regexp"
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

var (
	testWord = regexp.MustCompile(`\btest\b`)
	notCall  = regexp.MustCompile(`\bnot\s*\(`)
)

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
		args := AttrArgs(attr, src)
		return testWord.MatchString(args) && !notCall.MatchString(args)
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

// TestFunction reports a function with a test attribute (#[test],
// #[tokio::test], ...), not merely one inside a cfg(test) module.
func TestFunction(n *sitter.Node, src []byte) bool {
	if n.Kind() != "function_item" {
		return false
	}
	for _, a := range Attributes(n) {
		if testAttr(a, src) && AttrPath(a, src) != "cfg" {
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
