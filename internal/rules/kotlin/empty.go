package kotlin

import (
	"slices"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/rules"
)

// exemptModifiers are class kinds whose empty body is how they are used.
var exemptModifiers = []string{"sealed", "abstract", "enum", "annotation", "data", "value", "inline", "expect", "external", "@"}

// meaningful reports a part of a class declaration that gives a class
// without members a meaning: constructor parameters, supertypes, type
// parameters, an enum body, an exempt modifier or annotation, or a body
// that holds anything.
func meaningful(f *rules.File, part *sitter.Node) bool {
	switch part.Kind() {
	case "delegation_specifiers", "type_parameters", "enum_class_body":
		return true
	case "modifiers":
		return slices.ContainsFunc(exemptModifiers, func(m string) bool { return strings.Contains(f.Text(part), m) })
	case "primary_constructor":
		return rules.Contains(part, "class_parameter")
	case "class_body":
		return rules.HasContent(part)
	}
	return false
}

// emptyClass reports production classes with no members that say nothing
// else either; interfaces and objects are not read.
func emptyClass(c *rules.Context) {
	c.EachNode(true, []string{"class_declaration"}, func(f *rules.File, n *sitter.Node) {
		name := n.ChildByFieldName("name")
		if name == nil || rules.HasChild(n, "interface") || slices.ContainsFunc(rules.Named(n), func(p *sitter.Node) bool { return meaningful(f, p) }) {
			return
		}
		c.At(f, n, symbol(f, n), "empty-class", "class `"+f.Text(name)+"` is empty: give it its members, use an interface or an object if it only names a type, or remove it", "")
	})
}
