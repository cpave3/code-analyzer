package csharp

import (
	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/rules"
)

// emptyClass reports production classes with no members that say nothing
// else either: no base type, attribute, primary constructor or type
// parameters, and not partial (a generator may add the rest) or abstract.
func emptyClass(c *rules.Context) {
	c.EachNode(true, []string{"class_declaration"}, func(f *rules.File, n *sitter.Node) {
		name := n.ChildByFieldName("name")
		body := n.ChildByFieldName("body")
		if name == nil || body != nil && (len(rules.Code(body)) > 0 || rules.HasComment(body)) {
			return
		}
		for _, ch := range rules.Named(n) {
			switch ch.Kind() {
			case "base_list", "attribute_list", "parameter_list", "type_parameter_list":
				return
			case "modifier":
				if t := f.Text(ch); t == "partial" || t == "abstract" {
					return
				}
			}
		}
		at(c, f, n, "empty-class", "class `"+f.Text(name)+"` is empty: give it its members, use an interface or a record if it only names a type, or remove it", "")
	})
}
