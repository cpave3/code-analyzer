package judgement

import (
	"fmt"
	"path"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/lang/kotlin"
	"github.com/cameron/code-evaluator/internal/lang/sitterutil"
	"github.com/cameron/code-evaluator/internal/model"
	"github.com/cameron/code-evaluator/internal/rules"
)

func init() { grammars[ktID] = ktGrammar }

// ktID is the Kotlin adapter's language id.
const ktID = "kotlin"

// The Kotlin grammar has few fields: a call's callee and arguments, a
// function's body, an if's branches and a navigation's parts are read by
// position (internal/lang/kotlin), so the member fields are left empty and
// the hooks name what the shared code reads from fields.
var ktGrammar = &grammar{
	id:           ktID,
	declarations: set("function_declaration"),
	function:     func(d *sitter.Node) *sitter.Node { return d },
	identifiers:  set("identifier"),
	call:         "call_expression",
	closures:     set("lambda_literal", "anonymous_function"),
	statement:    func(string) bool { return false }, // counted by countStatements
	nests:        kotlin.Nests,
	literals:     set("string_literal", "multiline_string_literal", "number_literal", "float_literal", "character_literal"),
	branch:       set("if_expression", "when_entry"),
	check:        set("lambda_literal", "anonymous_function", "object_literal", "callable_reference"),
	loop:         ktLoop,
	elements:     ktElements,
	params:       ktParams,
	assignment:   ktAssignment,
	effect: func(n *sitter.Node) bool {
		return n.Kind() == "call_expression" && n.Parent() != nil && (n.Parent().Kind() == "block" || n.Parent().Kind() == "lambda_literal")
	},
	condition: ktCondition,
	// Exported is "not private": a private declaration is visible in its
	// file only (a private member in its class, which is in one file).
	private:   func(s *model.Symbol) bool { return !s.Exported },
	samePlace: func(a, b *model.Symbol) bool { return a.File == b.File },
	names:     set("identifier"),
	opaque:    set("line_comment", "block_comment"),
	declares:  set("function_declaration", "class_declaration", "object_declaration", "companion_object"),
	hooks: hooks{
		qualified:        ktQualified,
		calleeOf:         kotlin.Callee,
		body:             func(fn *sitter.Node) *sitter.Node { return ktChild(fn, "function_body") },
		parameters:       ktParamList,
		reads:            ktReads,
		results:          ktResults,
		implementations:  ktImplementations,
		implCaveat:       "implementations are matched by the name in supertype lists across the repository's Kotlin; a test file that mentions the name counts as a test implementation; Java, generated and unsupported files are not seen",
		entry:            ktEntry,
		arguments:        ktArguments,
		literal:          ktLiteral,
		countStatements:  kotlin.Statements,
		implicitReceiver: true,
	},
}

// ktChild is n's first named child of kind, or nil.
func ktChild(n *sitter.Node, kind string) *sitter.Node {
	for _, c := range named(n) {
		if c.Kind() == kind {
			return c
		}
	}
	return nil
}

// ktQualified reads a member call's name: x.name(...) or x?.name(...).
func ktQualified(fn *sitter.Node, src []byte) (string, bool, bool) {
	if fn.Kind() != "navigation_expression" {
		return "", false, false
	}
	_, name := kotlin.Navigation(fn)
	if name == nil || name.Kind() != "identifier" {
		return "", false, false
	}
	return name.Utf8Text(src), true, true
}

// ktParamList reads function_value_parameters: a default value (the = after
// a parameter) makes it optional, a vararg modifier variadic.
func ktParamList(fn *sitter.Node, src []byte) []param {
	list := ktChild(fn, "function_value_parameters")
	var out []param
	variadic := false
	for i := uint(0); list != nil && i < list.ChildCount(); i++ {
		switch c := list.Child(i); c.Kind() {
		case "parameter_modifiers":
			variadic = strings.Contains(c.Utf8Text(src), "vararg")
		case "parameter":
			p := param{variadic: variadic}
			if id := ktChild(c, "identifier"); id != nil {
				p.name = id.Utf8Text(src)
			}
			out, variadic = append(out, p), false
		case "=":
			if len(out) > 0 {
				out[len(out)-1].optional = true
			}
		}
	}
	return out
}

func ktParams(fn *sitter.Node, src []byte) map[string]bool {
	out := map[string]bool{"this": true}
	for _, p := range ktParamList(fn, src) {
		if p.name != "" {
			out[p.name] = true
		}
	}
	return out
}

// ktReads are the $name templates of a body's strings, which the grammar
// reads as string content.
func ktReads(body *sitter.Node, src []byte) []string {
	var out []string
	sitterutil.Walk(body, func(n *sitter.Node) bool {
		if n.Kind() == "string_literal" || n.Kind() == "multiline_string_literal" {
			out = append(out, kotlin.TemplateNames(n, src)...)
		}
		return true
	})
	return out
}

// ktArguments are a call's value arguments in order; ok is false for named
// or spread arguments and a trailing lambda, which do not map to parameters
// by position.
func ktArguments(call *sitter.Node, src []byte) ([]*sitter.Node, bool) {
	if ktChild(call, "annotated_lambda") != nil {
		return nil, false
	}
	var out []*sitter.Node
	for _, a := range named(ktChild(call, "value_arguments")) {
		parts := named(a)
		if len(parts) != 1 || rules.HasChild(a, "=") || rules.HasChild(a, "*") {
			return nil, false
		}
		out = append(out, parts[0])
	}
	return out, true
}

// ktLiteral is an argument's text when it is a literal: a number,
// character, true/false/null, or a string without templates.
func ktLiteral(n *sitter.Node, src []byte) string {
	text := n.Utf8Text(src)
	switch n.Kind() {
	case "number_literal", "float_literal", "character_literal":
		return text
	case "identifier":
		if text == "true" || text == "false" || text == "null" {
			return text
		}
	case "string_literal":
		if ktChild(n, "interpolation") == nil && len(kotlin.TemplateNames(n, src)) == 0 {
			return text
		}
	}
	return ""
}

// ktFor reads a for loop's variable, collection and body.
func ktFor(n *sitter.Node) (variable, collection, body *sitter.Node) {
	in := false
	for i := uint(0); i < n.ChildCount(); i++ {
		c := n.Child(i)
		switch {
		case c.Kind() == "in":
			in = true
		case (c.Kind() == "variable_declaration" || c.Kind() == "multi_variable_declaration") && !in:
			variable = c
		case c.IsNamed() && in && collection == nil:
			collection = c
		case c.IsNamed() && collection != nil && !sitterutil.IsComment(c.Kind()):
			body = c
		}
	}
	return variable, collection, body
}

// ktLoop reads `for (x in xs)` and xs.forEach/any/all/none/find { x -> }.
func ktLoop(n *sitter.Node, src []byte) (loop, bool) {
	switch n.Kind() {
	case "for_statement":
		v, coll, body := ktFor(n)
		l := loop{node: n, collection: coll, body: body}
		if v != nil {
			l.variable = v.Utf8Text(src)
		}
		return l, coll != nil && body != nil
	case "call_expression":
		return ktLoopCall(n, src)
	}
	return loop{}, false
}

var ktLoopCalls = set("forEach", "any", "all", "none", "find", "firstOrNull")

func ktLoopCall(n *sitter.Node, src []byte) (loop, bool) {
	fn, lambda := kotlin.Callee(n), ktChild(ktChild(n, "annotated_lambda"), "lambda_literal")
	if fn == nil || fn.Kind() != "navigation_expression" || lambda == nil {
		return loop{}, false
	}
	obj, name := kotlin.Navigation(fn)
	if name == nil || !ktLoopCalls[name.Utf8Text(src)] {
		return loop{}, false
	}
	l := loop{node: n, collection: obj, body: lambda, variable: "it"}
	if ps := ktChild(lambda, "lambda_parameters"); ps != nil {
		l.variable = strings.TrimSpace(ps.Utf8Text(src))
	}
	return l, true
}

// ktElements are the arguments of a plain call without a trailing lambda
// (listOf(...), arrayOf(...), setOf(...)), or a collection literal's
// elements; nil for anything else. The callee's name cannot be read here
// (there is no source), so any such call is taken as a collection: the loop
// detector still needs every element to be a check (a lambda, an object, a
// function reference or a function the loop calls).
func ktElements(n *sitter.Node) []*sitter.Node {
	for n != nil && n.Kind() == "parenthesized_expression" {
		n = n.NamedChild(0)
	}
	switch {
	case n == nil:
		return nil
	case n.Kind() == "collection_literal":
		return named(n)
	case n.Kind() != "call_expression" || ktChild(n, "annotated_lambda") != nil:
		return nil
	}
	if fn := kotlin.Callee(n); fn == nil || fn.Kind() != "identifier" {
		return nil
	}
	var out []*sitter.Node
	for _, a := range named(ktChild(n, "value_arguments")) {
		if parts := named(a); len(parts) == 1 {
			out = append(out, parts[0])
		}
	}
	return out
}

// ktAssignment reads val/var declarations (a destructuring one makes each
// name depend on the whole value), assignments (x += y also reads x) and
// for loops.
func ktAssignment(n *sitter.Node) ([]*sitter.Node, [][]*sitter.Node, bool) {
	switch n.Kind() {
	case "property_declaration":
		targets, value := ktDeclared(n)
		if value == nil || len(targets) == 0 {
			return nil, nil, false
		}
		return targets, [][]*sitter.Node{{value}}, true
	case "assignment":
		left, right := n.ChildByFieldName("left"), n.ChildByFieldName("right")
		if left == nil || right == nil {
			return nil, nil, false
		}
		source := []*sitter.Node{right}
		if op := n.ChildByFieldName("operator"); op != nil && op.Kind() != "=" {
			source = append(source, left)
		}
		return []*sitter.Node{left}, [][]*sitter.Node{source}, true
	case "for_statement":
		v, coll, _ := ktFor(n)
		if v == nil || coll == nil {
			return nil, nil, false
		}
		return []*sitter.Node{v}, [][]*sitter.Node{{coll}}, true
	}
	return nil, nil, false
}

// ktDeclared are the names a val/var declaration declares (each of a
// destructuring declaration's) and the value after its =.
func ktDeclared(n *sitter.Node) (targets []*sitter.Node, value *sitter.Node) {
	eq := false
	for i := uint(0); i < n.ChildCount(); i++ {
		c := n.Child(i)
		switch {
		case c.Kind() == "=":
			eq = true
		case eq && c.IsNamed():
			return targets, c
		case c.Kind() == "variable_declaration":
			targets = append(targets, ktChild(c, "identifier"))
		case c.Kind() == "multi_variable_declaration":
			for _, v := range named(c) {
				targets = append(targets, ktChild(v, "identifier"))
			}
		}
	}
	return targets, nil
}

func ktCondition(n *sitter.Node) *sitter.Node {
	switch n.Kind() {
	case "if_expression", "while_statement", "do_while_statement", "when_entry":
		return n.ChildByFieldName("condition")
	case "when_expression":
		return ktChild(n, "when_subject")
	case "for_statement":
		_, coll, _ := ktFor(n)
		return coll
	}
	return nil
}

// ktReturned are the expressions a callable returns: an expression body,
// or its return values outside lambdas, local functions and objects.
func ktReturned(c *callable) []*sitter.Node {
	if ktChild(c.body, "block") == nil {
		return named(c.body)
	}
	var out []*sitter.Node
	sitterutil.Walk(c.body, func(n *sitter.Node) bool {
		switch n.Kind() {
		case "lambda_literal", "anonymous_function", "function_declaration", "object_literal":
			return false
		case "return_expression":
			for i := uint(0); i < n.ChildCount(); i++ {
				if v := n.Child(i); v.IsNamed() && n.FieldNameForChild(uint32(i)) != "label" && !sitterutil.IsComment(v.Kind()) {
					out = append(out, v)
				}
			}
		}
		return true
	})
	return out
}

// ktResults reads a Pair or Triple a callable returns, as several values:
// Pair(a, b), Triple(a, b, c) or a to b at every return. Anything else
// returned is one value, and nothing is read.
func ktResults(_ *run, c *callable) [][]*sitter.Node {
	var out [][]*sitter.Node
	for _, v := range ktReturned(c) {
		parts := ktTuple(v, c.file.src)
		if parts == nil || out != nil && len(parts) != len(out) {
			return nil
		}
		if out == nil {
			out = make([][]*sitter.Node, len(parts))
		}
		for i, p := range parts {
			out[i] = append(out[i], p)
		}
	}
	return out
}

// ktTuple are the parts of Pair(a, b), Triple(a, b, c) or `a to b`.
func ktTuple(v *sitter.Node, src []byte) []*sitter.Node {
	switch v.Kind() {
	case "infix_expression":
		if parts := named(v); len(parts) == 3 && parts[1].Utf8Text(src) == "to" {
			return []*sitter.Node{parts[0], parts[2]}
		}
	case "call_expression":
		fn := kotlin.Callee(v)
		if fn == nil || fn.Kind() != "identifier" || fn.Utf8Text(src) != "Pair" && fn.Utf8Text(src) != "Triple" {
			return nil
		}
		args, ok := ktArguments(v, src)
		if ok && len(args) >= 2 {
			return args
		}
	}
	return nil
}

// ktDeclaration is the declaration node of a symbol in its file: the
// function, class, object or property starting on its line with its name.
func ktDeclaration(f *file, s *model.Symbol) *sitter.Node {
	name := s.Name[strings.LastIndex(s.Name, ".")+1:]
	var out *sitter.Node
	sitterutil.Walk(f.tree.RootNode(), func(n *sitter.Node) bool {
		if out != nil || sitterutil.EndLine(n) < s.StartLine || sitterutil.Line(n) > s.StartLine {
			return out == nil
		}
		if sitterutil.Line(n) == s.StartLine && ktDeclName(n, f.src) == name {
			out = n
		}
		return out == nil
	})
	return out
}

func ktDeclName(n *sitter.Node, src []byte) string {
	switch n.Kind() {
	case "class_declaration", "object_declaration", "companion_object", "type_alias":
		return kotlin.TypeName(n, src)
	case "function_declaration":
		if nm := n.ChildByFieldName("name"); nm != nil {
			return nm.Utf8Text(src)
		}
	case "property_declaration":
		return kotlin.PropertyName(n, src)
	}
	return ""
}

// ktSupertypes are the names in a class's or object's supertype list.
func ktSupertypes(n *sitter.Node, src []byte) []string {
	var out []string
	for _, d := range named(ktChild(n, "delegation_specifiers")) {
		// Its own type: Iface, Base(...), Iface by x; not a type inside a
		// superclass constructor's arguments.
		t := ktChild(d, "user_type")
		for _, wrap := range []string{"constructor_invocation", "explicit_delegation"} {
			if w := ktChild(d, wrap); t == nil && w != nil {
				t = ktChild(w, "user_type")
			}
		}
		if t == nil {
			continue
		}
		name := t.Utf8Text(src)
		if i := strings.Index(name, "<"); i >= 0 {
			name = name[:i]
		}
		out = append(out, strings.TrimSpace(name[strings.LastIndex(name, ".")+1:]))
	}
	return out
}

// ktImplementations are the classes and objects that list a new interface,
// abstract or sealed class among their supertypes, in production files; a
// test file that mentions its name counts as a test implementation.
func ktImplementations(r *run, f *file, s *model.Symbol) ([]string, int, string, bool) {
	decl := ktDeclaration(f, s)
	if decl == nil || decl.Kind() != "class_declaration" {
		return nil, 0, "", false
	}
	kind := kotlin.TypeKind(decl, f.src)
	mods := kotlin.Modifiers(decl, f.src)
	what := "interface"
	switch {
	case kind == "interface":
	case mods["sealed"]:
		what = "sealed class"
	case mods["abstract"]:
		what = "abstract class"
	default:
		return nil, 0, "", false
	}
	name := s.Name[strings.LastIndex(s.Name, ".")+1:]
	var impls []string
	tests := 0
	for _, p := range r.in.Target.Paths {
		ix := r.in.Target.Files[p]
		if ix == nil || ix.Language != ktID || !ix.Supported() || ix.Parsed.Refs[name] == 0 {
			continue
		}
		if ix.Class == model.ClassTest {
			tests++
			continue
		}
		if g := r.file(r.in.Target, p); g != nil {
			impls = append(impls, ktSubtypes(g, name)...)
		}
	}
	return impls, tests, fmt.Sprintf("new %s; only `%%s` lists it as a supertype, and no test file mentions it", what), true
}

// ktSubtypes names the classes, objects and object expressions in f that
// list name among their supertypes.
func ktSubtypes(f *file, name string) []string {
	var out []string
	sitterutil.Walk(f.tree.RootNode(), func(n *sitter.Node) bool {
		switch n.Kind() {
		case "class_declaration", "object_declaration", "object_literal", "companion_object":
			for _, t := range ktSupertypes(n, f.src) {
				if t == name {
					sub := "object expression"
					if n.Kind() != "object_literal" {
						sub = kotlin.TypeName(n, f.src)
					}
					out = append(out, sub)
					break
				}
			}
		}
		return true
	})
	return out
}

// ktEntry: code reached without a reference the change can see: main, a
// script's declarations, an annotated or overriding declaration (framework
// and DI entry points, @Test, @Composable, interface methods), and a class
// with supertypes (a framework may instantiate it by name: an Activity in a
// manifest, a Worker, a service loader). A declaration that cannot be read
// counts as an entry point, so it hides an island rather than making one.
func ktEntry(r *run, s *model.Symbol) bool {
	if s.Name == "main" || path.Ext(s.File) == ".kts" {
		return true
	}
	f := r.file(r.in.Target, s.File)
	if f == nil {
		return true
	}
	decl := ktDeclaration(f, s)
	if decl == nil {
		return true
	}
	mods := kotlin.Modifiers(decl, f.src)
	return kotlin.Annotated(decl) || mods["override"] || mods["actual"] || len(ktSupertypes(decl, f.src)) > 0
}
