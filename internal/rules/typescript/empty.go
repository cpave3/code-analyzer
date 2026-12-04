package typescript

import (
	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/rules"
)

// decoratedOrAmbient reports a class declared under `declare`, or exported
// with a decorator in front of the export.
func decoratedOrAmbient(n *sitter.Node) bool {
	p := n.Parent()
	if p == nil {
		return false
	}
	exportDecorated := p.Kind() == "export_statement" && rules.HasChild(p, "decorator")
	return p.Kind() == "ambient_declaration" || exportDecorated
}

// emptyClass reports production class declarations with no members that
// say nothing else either: no base class or interface, no decorator, no
// type parameters, not abstract and not ambient (`declare class`).
func emptyClass(c *rules.Context) {
	c.EachNode(true, []string{"class_declaration"}, func(f *rules.File, n *sitter.Node) {
		body, name := n.ChildByFieldName("body"), n.ChildByFieldName("name")
		if body == nil || name == nil || rules.HasContent(body) || rules.HasChild(n, "class_heritage") || rules.HasChild(n, "decorator") ||
			n.ChildByFieldName("type_parameters") != nil || decoratedOrAmbient(n) {
			return
		}
		c.At(f, n, f.Text(name), "empty-class", "class `"+f.Text(name)+"` is empty: give it its members, use an interface or a type alias if it only names a type, or remove it", "")
	})
}
