package kotlin

import (
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/rules"
)

// exemptModifiers are class kinds whose empty body is how they are used.
var exemptModifiers = []string{"sealed", "abstract", "enum", "annotation", "data", "value", "inline", "expect", "external", "@"}

// emptyClass reports production classes with no members that say nothing
// else either: no constructor parameters, supertype, annotation or type
// parameters, and not an interface or a sealed, abstract, enum, annotation,
// data, value or expect class.
func emptyClass(c *rules.Context) {
	c.EachNode(true, []string{"class_declaration"}, func(f *rules.File, n *sitter.Node) {
		name := n.ChildByFieldName("name")
		if name == nil || rules.HasChild(n, "interface") {
			return
		}
		for _, ch := range rules.Named(n) {
			switch ch.Kind() {
			case "delegation_specifiers", "type_parameters", "enum_class_body":
				return
			case "modifiers":
				for _, m := range exemptModifiers {
					if strings.Contains(f.Text(ch), m) {
						return
					}
				}
			case "primary_constructor":
				if rules.Contains(ch, "class_parameter") {
					return
				}
			case "class_body":
				if len(rules.Code(ch)) > 0 || rules.HasComment(ch) {
					return
				}
			}
		}
		c.At(f, n, symbol(f, n), "empty-class", "class `"+f.Text(name)+"` is empty: give it its members, use an interface or an object if it only names a type, or remove it", "")
	})
}
