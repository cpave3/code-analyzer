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
	literals  map[string]bool
	// branch kinds decide on a condition; check kinds are elements of a
	// collection that can be a check.
	branch, check map[string]bool
	// loop is the loop a node is, over a collection that may be a literal.
	loop func(n *sitter.Node, src []byte) (loop, bool)
	// elements of a literal collection, nil for anything else.
	elements func(n *sitter.Node) []*sitter.Node
	// private: the symbol cannot be used outside its file or package.
	private func(s *model.Symbol) bool
	// samePlace: an identifier in one place can name the other's private
	// declarations.
	samePlace func(a, b *model.Symbol) bool
	// names are the kinds that can refer to a declaration by name; opaque
	// kinds (comments, strings) hold none.
	names, opaque map[string]bool
	// declares are the kinds whose name field declares that name. Other kinds
	// with a name field refer to one: a JSX tag, a generic or qualified type,
	// an import or export specifier.
	declares map[string]bool

	// Optional hooks for a language whose syntax the shared code does not
	// read (Rust). Go and TypeScript leave them nil and keep their own paths.
	hooks
}

// hooks are a grammar's optional overrides; nil uses the shared code.
type hooks struct {
	// qualified names what a call of a path calls (Type::f, module::f),
	// when the function is neither an identifier nor a member access.
	qualified func(fn *sitter.Node, src []byte) (name string, member, ok bool)
	// parameters is a callable's parameter list, the receiver left out.
	parameters func(fn *sitter.Node, src []byte) []param
	// reads are names a body uses that are not identifier nodes (Rust's
	// inline format arguments, "{name}").
	reads func(body *sitter.Node, src []byte) []string
	// results lists, for each value a callable returns, its expressions.
	results func(r *run, c *callable) [][]*sitter.Node
	// implementations are a new abstraction's implementations (see
	// run.implementations), and caveat what that match cannot see.
	implementations func(r *run, f *file, s *model.Symbol) (impls []string, tests int, detail string, ok bool)
	implCaveat      string
	// entry: code reached without a reference the change can see.
	entry func(r *run, s *model.Symbol) bool
	// testCode: a node of a source file that is test code (Rust's
	// #[cfg(test)] modules), which wires nothing.
	testCode func(n *sitter.Node, src []byte) bool
	// calleeOf is what a call calls, for a grammar whose call has no
	// function field (Kotlin); body is a declaration's body, for one without
	// a body field.
	calleeOf func(call *sitter.Node) *sitter.Node
	body     func(fn *sitter.Node) *sitter.Node
	// arguments are a call's arguments in parameter order; ok is false when
	// they cannot be put in that order (named arguments, a trailing lambda),
	// and the call's callee is then not asked about.
	arguments func(call *sitter.Node, src []byte) (args []*sitter.Node, ok bool)
	// literal is an argument's text when it is a literal, else "".
	literal func(n *sitter.Node, src []byte) string
	// countStatements counts a body's statements, for a grammar whose statement
	// kinds do not tell a statement from an expression (Kotlin).
	countStatements func(body *sitter.Node) int
	// implicitReceiver: code in a method's own file can call it without a
	// receiver (Kotlin's implicit this).
	implicitReceiver bool
}

var grammars = map[string]*grammar{"go": goGrammar, "typescript": tsGrammar}

// callee is the name a call uses, and whether it is a member (x.name).
func (g *grammar) callee(call *sitter.Node, src []byte) (name string, member bool) {
	fn := call.ChildByFieldName("function")
	if g.calleeOf != nil {
		fn = g.calleeOf(call)
	}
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
	case g.qualified != nil:
		if name, member, ok := g.qualified(fn, src); ok {
			return name, member
		}
	}
	return "", false
}

// statements counts a body's statements, without an if's initializer. An
// expression body is one.
func (g *grammar) statements(body *sitter.Node) int {
	if g.countStatements != nil {
		return max(g.countStatements(body), 1)
	}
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
	literals:   set("interpreted_string_literal", "raw_string_literal", "int_literal", "float_literal", "imaginary_literal", "rune_literal"),
	branch:     set("if_statement", "expression_case", "type_case"),
	check:      set("literal_value", "composite_literal", "unary_expression", "func_literal"),
	loop:       goLoop,
	elements:   goElements,
	params:     goParams,
	assignment: goAssignment,
	effect:     func(n *sitter.Node) bool { return n.Kind() == "expression_statement" },
	condition: func(n *sitter.Node) *sitter.Node {
		switch n.Kind() {
		case "if_statement":
			return n.ChildByFieldName("condition")
		case "for_statement":
			return n.NamedChild(0) // the range or for clause, or the condition
		case "expression_switch_statement", "type_switch_statement", "expression_case":
			return n.ChildByFieldName("value")
		}
		return nil
	},
	private:   func(s *model.Symbol) bool { return s.Name != "" && !isUpper(s.Name) },
	samePlace: func(a, b *model.Symbol) bool { return a.Package == b.Package },
	names:     set("identifier", "type_identifier", "field_identifier"),
	opaque:    set("comment", "interpreted_string_literal", "raw_string_literal"),
	// Not qualified_type: pkg.Type names a type.
	declares: set("function_declaration", "method_declaration", "method_elem", "type_spec", "type_alias", "const_spec", "var_spec",
		"field_declaration", "parameter_declaration", "variadic_parameter_declaration", "type_parameter_declaration", "import_spec"),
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
	literals: set("string", "template_string", "number", "regex", "jsx_text"),
	branch:   set("if_statement", "switch_case", "ternary_expression"),
	check:    set("object", "array", "arrow_function", "function_expression"),
	loop:     tsLoop,
	elements: func(n *sitter.Node) []*sitter.Node {
		if n = unwrap(n); n == nil || n.Kind() != "array" {
			return nil
		}
		return named(n)
	},
	params:     tsParams,
	assignment: tsAssignment,
	effect:     func(n *sitter.Node) bool { return n.Kind() == "expression_statement" },
	condition: func(n *sitter.Node) *sitter.Node {
		switch n.Kind() {
		case "if_statement", "while_statement", "do_statement":
			return n.ChildByFieldName("condition")
		case "for_in_statement":
			return n.ChildByFieldName("right")
		case "for_statement":
			return n.ChildByFieldName("condition")
		case "switch_statement", "switch_case":
			return n.ChildByFieldName("value")
		}
		return nil
	},
	private:   func(s *model.Symbol) bool { return !s.Exported },
	samePlace: func(a, b *model.Symbol) bool { return a.File == b.File },
	names:     set("identifier", "type_identifier", "property_identifier", "shorthand_property_identifier"),
	opaque:    set("comment", "string", "regex"),
	// Not jsx_*_element, generic_type, nested_type_identifier,
	// import_specifier, export_specifier or type_predicate: their name refers.
	declares: set("function_declaration", "generator_function_declaration", "function_expression", "generator_function", "function_signature",
		"class_declaration", "abstract_class_declaration", "class", "interface_declaration", "type_alias_declaration", "enum_declaration",
		"module", "internal_module", "variable_declarator", "method_definition", "method_signature", "abstract_method_signature",
		"public_field_definition", "property_signature", "index_signature", "enum_assignment", "enum_body", "required_parameter",
		"optional_parameter", "type_parameter", "mapped_type_clause"),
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
		if left == nil {
			return nil, nil, false
		}
		return []*sitter.Node{left}, [][]*sitter.Node{{n.ChildByFieldName("right")}}, true
	}
	return nil, nil, false
}

func goLoop(n *sitter.Node, src []byte) (loop, bool) {
	if n.Kind() != "for_statement" {
		return loop{}, false
	}
	for _, c := range named(n) {
		if c.Kind() != "range_clause" {
			continue
		}
		l := loop{node: n, collection: c.ChildByFieldName("right"), body: n.ChildByFieldName("body")}
		if left := named(c.ChildByFieldName("left")); len(left) > 0 {
			l.variable = left[len(left)-1].Utf8Text(src)
		}
		return l, l.collection != nil && l.body != nil
	}
	return loop{}, false
}

func goElements(n *sitter.Node) []*sitter.Node {
	if n == nil || n.Kind() != "composite_literal" {
		return nil
	}
	if t := n.ChildByFieldName("type"); t == nil || t.Kind() != "slice_type" && !strings.HasSuffix(t.Kind(), "array_type") {
		return nil
	}
	var out []*sitter.Node
	for _, e := range named(n.ChildByFieldName("body")) {
		if e.Kind() == "literal_element" {
			e = e.NamedChild(0)
		}
		if e != nil {
			out = append(out, e)
		}
	}
	return out
}

var tsLoopCalls = set("forEach", "find", "findIndex", "some", "every")

func tsLoop(n *sitter.Node, src []byte) (loop, bool) {
	switch n.Kind() {
	case "for_in_statement":
		l := loop{node: n, collection: n.ChildByFieldName("right"), body: n.ChildByFieldName("body")}
		if left := n.ChildByFieldName("left"); left != nil {
			l.variable = left.Utf8Text(src)
		}
		return l, l.collection != nil && l.body != nil
	case "call_expression":
		return tsLoopCall(n, src)
	}
	return loop{}, false
}

// tsLoopCall is a call that runs a callback per element: checks.find(...).
func tsLoopCall(n *sitter.Node, src []byte) (loop, bool) {
	fn, args := n.ChildByFieldName("function"), named(n.ChildByFieldName("arguments"))
	if fn == nil || fn.Kind() != "member_expression" || len(args) == 0 || !tsLoopCalls[fn.ChildByFieldName("property").Utf8Text(src)] {
		return loop{}, false
	}
	l := loop{node: n, collection: fn.ChildByFieldName("object"), body: args[0]}
	for _, p := range []string{"parameter", "parameters"} {
		if v := args[0].ChildByFieldName(p); v != nil {
			l.variable = strings.Trim(v.Utf8Text(src), "()")
		}
	}
	return l, true
}
