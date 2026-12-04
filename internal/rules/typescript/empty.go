package typescript

import (
	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/rules"
)

// emptyClass reports production class declarations with no members that
// say nothing else either: no base class or interface, no decorator, not
// abstract and not ambient (`declare class`).
func emptyClass(c *rules.Context) {
	c.EachNode(true, []string{"class_declaration"}, func(f *rules.File, n *sitter.Node) {
		body, name := n.ChildByFieldName("body"), n.ChildByFieldName("name")
		if body == nil || name == nil || len(rules.Code(body)) > 0 || rules.HasComment(body) ||
			rules.HasChild(n, "class_heritage") || rules.HasChild(n, "decorator") || n.ChildByFieldName("type_parameters") != nil {
			return
		}
		if p := n.Parent(); p != nil && (p.Kind() == "ambient_declaration" || p.Kind() == "export_statement" && rules.HasChild(p, "decorator")) {
			return
		}
		c.At(f, n, f.Text(name), "empty-class", emptyMessage(f.Text(name), "an interface or a type alias"), "")
	})
}

func emptyMessage(name, instead string) string {
	return "class `" + name + "` is empty: give it its members, use " + instead + " if it only names a type, or remove it"
}
