package judgement

import (
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/lang/sitterutil"
	"github.com/cameron/code-evaluator/internal/model"
)

// grammar is what the detectors need to know of a language's syntax tree.
type grammar struct {
	id string
	// declarations are the kinds that declare a callable, named by their
	// name field.
	declarations map[string]bool
	// function is the node with the parameters and body of a declaration.
	function func(decl *sitter.Node) *sitter.Node
	// identifiers are variable and function names (not members or types).
	identifiers map[string]bool
	// member is the kind of a member access, with its object and member.
	member, object, property string
	// call is the kind of a call; its function field is what is called.
	call string
	// closures are function literals, a body of their own.
	closures  map[string]bool
	statement func(kind string) bool
	nests     func(n *sitter.Node) bool
	// params are the names of a function's parameters (and receiver) that
	// count as inputs.
	params func(fn *sitter.Node, src []byte) map[string]bool
	// assignment is what a node assigns: each target takes its source group,
	// or all of them when the counts differ.
	assignment func(n *sitter.Node) (targets []*sitter.Node, sources [][]*sitter.Node, ok bool)
	// effect: a call as a statement.
	effect func(n *sitter.Node) bool
	// condition is what decides whether or how often a node's parts run.
	condition func(n *sitter.Node) *sitter.Node
	// private: the symbol cannot be used outside its file or package.
	private func(s *model.Symbol) bool
	// samePlace: an identifier in one place can name the other's private
	// declarations.
	samePlace func(a, b *model.Symbol) bool
}

var grammars = map[string]*grammar{"go": goGrammar, "typescript": tsGrammar}

func grammarIDs() []string { return []string{"go", "typescript"} }

// callee is the name a call uses, and whether it is a member (x.name).
func (g *grammar) callee(call *sitter.Node, src []byte) (name string, member bool) {
	fn := call.ChildByFieldName("function")
	if fn == nil {
		return "", false
	}
	switch {
	case g.identifiers[fn.Kind()]:
		return fn.Utf8Text(src), false
	case fn.Kind() == g.member:
		if p := fn.ChildByFieldName(g.property); p != nil {
			return p.Utf8Text(src), true
		}
	}
	return "", false
}

// statements counts a body's statements, without an if's initializer. An
// expression body is one.
func (g *grammar) statements(body *sitter.Node) int {
	n := 0
	sitterutil.Walk(body, func(c *sitter.Node) bool {
		if g.statement(c.Kind()) && !isInitializer(c) {
			n++
		}
		return true
	})
	return max(n, 1)
}

func isInitializer(n *sitter.Node) bool {
	p := n.Parent()
	if p == nil {
		return false
	}
	i := p.ChildByFieldName("initializer")
	return i != nil && i.Id() == n.Id()
}

func set(kinds ...string) map[string]bool {
	out := map[string]bool{}
	for _, k := range kinds {
		out[k] = true
	}
	return out
}

var goGrammar = &grammar{
	id:           "go",
	declarations: set("function_declaration", "method_declaration"),
	function:     func(d *sitter.Node) *sitter.Node { return d },
	identifiers:  set("identifier"),
	member:       "selector_expression", object: "operand", property: "field",
	call:     "call_expression",
	closures: set("func_literal"),
	statement: func(kind string) bool {
		return strings.HasSuffix(kind, "_statement") || kind == "short_var_declaration" || kind == "var_declaration" || kind == "const_declaration"
	},
	nests: func(n *sitter.Node) bool {
		switch n.Kind() {
		case "if_statement":
			return n.Parent() == nil || n.Parent().Kind() != "if_statement"
		case "for_statement", "expression_switch_statement", "type_switch_statement", "select_statement", "func_literal":
			return true
		}
		return false
	},
	params:     goParams,
	assignment: goAssignment,
	effect:     func(n *sitter.Node) bool { return n.Kind() == "expression_statement" },
	condition: func(n *sitter.Node) *sitter.Node {
		switch n.Kind() {
		case "if_statement":
			return n.ChildByFieldName("condition")
		case "for_statement":
			return n.NamedChild(0) // the range or for clause, or the condition
		case "expression_switch_statement", "type_switch_statement":
			return n.ChildByFieldName("value")
		}
		return nil
	},
	private:   func(s *model.Symbol) bool { return s.Name != "" && !isUpper(s.Name) },
	samePlace: func(a, b *model.Symbol) bool { return a.Package == b.Package },
}

func isUpper(name string) bool { return strings.ToUpper(name[:1]) == name[:1] && name[0] != '_' }

var tsFunctions = set("arrow_function", "function_expression", "function", "generator_function")

var tsGrammar = &grammar{
	id:           "typescript",
	declarations: set("function_declaration", "generator_function_declaration", "method_definition", "variable_declarator", "public_field_definition"),
	function: func(d *sitter.Node) *sitter.Node {
		v := d.ChildByFieldName("value")
		if v == nil {
			return d
		}
		return tsFunction(v)
	},
	identifiers: set("identifier", "shorthand_property_identifier", "this"),
	member:      "member_expression", object: "object", property: "property",
	call:     "call_expression",
	closures: tsFunctions,
	statement: func(kind string) bool {
		return strings.HasSuffix(kind, "_statement") || kind == "lexical_declaration" || kind == "variable_declaration"
	},
	nests: func(n *sitter.Node) bool {
		switch n.Kind() {
		case "if_statement":
			return n.Parent() == nil || n.Parent().Kind() != "else_clause"
		case "for_statement", "for_in_statement", "while_statement", "do_statement", "switch_statement", "catch_clause":
			return true
		}
		return tsFunctions[n.Kind()]
	},
	params:     tsParams,
	assignment: tsAssignment,
	effect:     func(n *sitter.Node) bool { return n.Kind() == "expression_statement" },
	condition: func(n *sitter.Node) *sitter.Node {
		switch n.Kind() {
		case "if_statement", "while_statement":
			return n.ChildByFieldName("condition")
		case "for_in_statement":
			return n.ChildByFieldName("right")
		case "for_statement":
			return n.ChildByFieldName("condition")
		case "switch_statement":
			return n.ChildByFieldName("value")
		}
		return nil
	},
	private:   func(s *model.Symbol) bool { return !s.Exported },
	samePlace: func(a, b *model.Symbol) bool { return a.File == b.File },
}

// tsFunction is the function a value holds: itself, or the first argument of
// a wrapping call such as memo().
func tsFunction(v *sitter.Node) *sitter.Node {
	for v != nil && !tsFunctions[v.Kind()] {
		switch v.Kind() {
		case "parenthesized_expression", "as_expression", "satisfies_expression":
			v = v.NamedChild(0)
		case "call_expression":
			v = v.ChildByFieldName("arguments")
			if v != nil {
				v = v.NamedChild(0)
			}
		default:
			return nil
		}
	}
	return v
}

func goParams(fn *sitter.Node, src []byte) map[string]bool {
	out := map[string]bool{}
	for _, field := range []string{"receiver", "parameters"} {
		for _, p := range named(fn.ChildByFieldName(field)) {
			if t := p.ChildByFieldName("type"); t != nil && t.Utf8Text(src) == "context.Context" {
				continue
			}
			for _, n := range fieldNodes(p, "name") {
				out[n.Utf8Text(src)] = true
			}
		}
	}
	return out
}

func goAssignment(n *sitter.Node) ([]*sitter.Node, [][]*sitter.Node, bool) {
	switch n.Kind() {
	case "short_var_declaration", "assignment_statement":
		left, right := named(n.ChildByFieldName("left")), named(n.ChildByFieldName("right"))
		sources := single(right)
		if op := n.ChildByFieldName("operator"); op != nil && op.Kind() != "=" {
			for i := range sources {
				sources[i] = append(sources[i], left...) // x += y reads x
			}
		}
		return left, sources, true
	case "var_spec":
		return fieldNodes(n, "name"), single(named(n.ChildByFieldName("value"))), true
	case "range_clause":
		return named(n.ChildByFieldName("left")), [][]*sitter.Node{{n.ChildByFieldName("right")}}, n.ChildByFieldName("left") != nil
	}
	return nil, nil, false
}

// single is one group per source.
func single(nodes []*sitter.Node) [][]*sitter.Node {
	out := make([][]*sitter.Node, len(nodes))
	for i, n := range nodes {
		out[i] = []*sitter.Node{n}
	}
	return out
}

func tsParams(fn *sitter.Node, src []byte) map[string]bool {
	out := map[string]bool{"this": true}
	for _, field := range []string{"parameters", "parameter"} {
		p := fn.ChildByFieldName(field)
		if p == nil {
			continue
		}
		sitterutil.Walk(p, func(n *sitter.Node) bool {
			switch n.Kind() {
			case "type_annotation":
				return false
			case "identifier", "shorthand_property_identifier_pattern":
				out[n.Utf8Text(src)] = true
			}
			return true
		})
	}
	return out
}

func tsAssignment(n *sitter.Node) ([]*sitter.Node, [][]*sitter.Node, bool) {
	switch n.Kind() {
	case "variable_declarator":
		name, value := n.ChildByFieldName("name"), n.ChildByFieldName("value")
		if name == nil || value == nil {
			return nil, nil, false
		}
		return []*sitter.Node{name}, [][]*sitter.Node{{value}}, true
	case "assignment_expression", "augmented_assignment_expression":
		left, right := n.ChildByFieldName("left"), n.ChildByFieldName("right")
		source := []*sitter.Node{right}
		if n.Kind() == "augmented_assignment_expression" {
			source = append(source, left)
		}
		return []*sitter.Node{left}, [][]*sitter.Node{source}, true
	case "for_in_statement":
		left := n.ChildByFieldName("left")
		return []*sitter.Node{left}, [][]*sitter.Node{{n.ChildByFieldName("right")}}, left != nil
	}
	return nil, nil, false
}
