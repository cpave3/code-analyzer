package judgement

import (
	"slices"
	"strings"
	"sync"
	"unicode"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/index"
	"github.com/cameron/code-evaluator/internal/lang/rust"
	"github.com/cameron/code-evaluator/internal/lang/sitterutil"
	"github.com/cameron/code-evaluator/internal/model"
)

func init() {
	grammars[rustGrammar.id] = rustGrammar
	for k := range rust.LiteralKinds {
		literalKinds[k] = true // constant-argument reads Rust literals as Go's and TypeScript's
	}
}

// rustID is the Rust adapter's language id.
const rustID = "rust"

var rustClosures = set("closure_expression", "async_block", "function_item")

var rustGrammar = &grammar{
	id:           rustID,
	declarations: set("function_item"),
	function:     func(d *sitter.Node) *sitter.Node { return d },
	identifiers:  set("identifier", "self"),
	member:       "field_expression", object: "value", property: "field",
	call:     "call_expression",
	closures: rustClosures,
	statement: func(kind string) bool {
		return kind == "expression_statement" || kind == "let_declaration"
	},
	nests: func(n *sitter.Node) bool {
		switch n.Kind() {
		case "if_expression":
			return n.Parent() == nil || n.Parent().Kind() != "else_clause"
		case "match_expression", "while_expression", "loop_expression", "for_expression", "closure_expression":
			return true
		}
		return false
	},
	literals: rust.LiteralKinds,
	branch:   set("if_expression", "match_arm"),
	check:    set("closure_expression", "struct_expression", "tuple_expression"),
	loop:     rustLoop,
	elements: func(n *sitter.Node) []*sitter.Node {
		if n = rustUnwrap(n); n == nil || n.Kind() != "array_expression" {
			return nil
		}
		return named(n)
	},
	params:     rustParams,
	assignment: rustAssignment,
	effect:     func(n *sitter.Node) bool { return n.Kind() == "expression_statement" },
	condition: func(n *sitter.Node) *sitter.Node {
		switch n.Kind() {
		case "if_expression", "while_expression":
			return n.ChildByFieldName("condition")
		case "for_expression", "match_expression":
			return n.ChildByFieldName("value")
		case "match_arm":
			return n.ChildByFieldName("pattern")
		}
		return nil
	},
	private:   func(s *model.Symbol) bool { return !s.Exported },
	samePlace: func(a, b *model.Symbol) bool { return a.File == b.File },
	names:     set("identifier", "type_identifier", "field_identifier"),
	opaque:    set("line_comment", "block_comment", "string_literal", "raw_string_literal", "char_literal", "attribute_item", "inner_attribute_item"),
	declares: set("function_item", "function_signature_item", "struct_item", "enum_item", "union_item", "trait_item", "type_item",
		"const_item", "static_item", "mod_item", "enum_variant", "macro_definition", "field_declaration", "type_parameter",
		"associated_type", "const_parameter", "extern_crate_declaration"),
	hooks: hooks{
		qualified:       rustQualified,
		parameters:      rustParamList,
		reads:           rustReads,
		results:         rustResults,
		implementations: rustImplementations,
		implCaveat:      "implementations are `impl Trait for Type` blocks matched by the trait's last path segment across the repository's Rust (a blanket impl counts as one); generated, vendored and macro-generated impls are not seen",
		entry:           rustEntry,
		testCode:        func(n *sitter.Node, src []byte) bool { return rust.TestItem(n, src) },
	},
}

// rustQualified reads a path call: Type::f and Self::f call an associated
// function (a method symbol), module::f a function; f::<T> is f.
func rustQualified(fn *sitter.Node, src []byte) (string, bool, bool) {
	if fn.Kind() == "generic_function" {
		fn = fn.ChildByFieldName("function")
		if fn == nil {
			return "", false, false
		}
		if fn.Kind() == "identifier" {
			return fn.Utf8Text(src), false, true
		}
	}
	if fn.Kind() != "scoped_identifier" {
		return "", false, false
	}
	name := fn.ChildByFieldName("name")
	if name == nil {
		return "", false, false
	}
	path := rust.Segments(fn.ChildByFieldName("path"), src)
	member := false
	if len(path) > 0 {
		last := path[len(path)-1]
		member = last == "Self" || unicode.IsUpper([]rune(last)[0])
	}
	return name.Utf8Text(src), member, true
}

// rustParamList: each parameter's name when it is a plain identifier (mut x
// included); self is the receiver. Rust has no optional or variadic
// parameters.
func rustParamList(fn *sitter.Node, src []byte) []param {
	var out []param
	for _, p := range named(fn.ChildByFieldName("parameters")) {
		if p.Kind() != "parameter" {
			continue
		}
		pat := p.ChildByFieldName("pattern")
		if pat == nil || pat.Kind() == "self" {
			continue
		}
		pr := param{}
		if pat.Kind() == "identifier" {
			pr.name = pat.Utf8Text(src)
		}
		out = append(out, pr)
	}
	return out
}

func rustParams(fn *sitter.Node, src []byte) map[string]bool {
	out := map[string]bool{}
	for _, p := range named(fn.ChildByFieldName("parameters")) {
		switch p.Kind() {
		case "self_parameter":
			out["self"] = true
		case "parameter":
			sitterutil.Walk(p.ChildByFieldName("pattern"), func(n *sitter.Node) bool {
				if n.Kind() == "identifier" || n.Kind() == "self" {
					out[n.Utf8Text(src)] = true
				}
				return true
			})
		}
	}
	return out
}

// rustReads are the inline format arguments of a body's macros.
func rustReads(body *sitter.Node, src []byte) []string {
	var out []string
	sitterutil.Walk(body, func(n *sitter.Node) bool {
		out = append(out, rust.FormatNames(n, src)...)
		return true
	})
	return out
}

func rustAssignment(n *sitter.Node) ([]*sitter.Node, [][]*sitter.Node, bool) {
	switch n.Kind() {
	case "let_declaration":
		pat, value := n.ChildByFieldName("pattern"), n.ChildByFieldName("value")
		if pat == nil || value == nil {
			return nil, nil, false
		}
		return []*sitter.Node{pat}, [][]*sitter.Node{{value}}, true
	case "assignment_expression":
		return []*sitter.Node{n.ChildByFieldName("left")}, [][]*sitter.Node{{n.ChildByFieldName("right")}}, true
	case "compound_assignment_expr":
		left := n.ChildByFieldName("left")
		return []*sitter.Node{left}, [][]*sitter.Node{{n.ChildByFieldName("right"), left}}, true
	case "for_expression":
		pat, value := n.ChildByFieldName("pattern"), n.ChildByFieldName("value")
		if pat == nil || value == nil {
			return nil, nil, false
		}
		return []*sitter.Node{pat}, [][]*sitter.Node{{value}}, true
	}
	return nil, nil, false
}

// rustUnwrap strips parentheses and & from a collection.
func rustUnwrap(n *sitter.Node) *sitter.Node {
	for n != nil && (n.Kind() == "parenthesized_expression" || n.Kind() == "reference_expression") {
		n = n.NamedChild(n.NamedChildCount() - 1)
	}
	return n
}

var rustLoopCalls = set("for_each", "any", "all", "find", "position", "find_map", "filter_map", "try_for_each")

// rustLoop: a for loop, or a call that runs a closure per element
// (checks.iter().any(|c| ...)).
func rustLoop(n *sitter.Node, src []byte) (loop, bool) {
	switch n.Kind() {
	case "for_expression":
		l := loop{node: n, collection: rustCollection(n.ChildByFieldName("value"), src), body: n.ChildByFieldName("body")}
		if pat := n.ChildByFieldName("pattern"); pat != nil {
			l.variable = strings.TrimPrefix(pat.Utf8Text(src), "&")
		}
		return l, l.collection != nil && l.body != nil
	case "call_expression":
		fn, args := n.ChildByFieldName("function"), named(n.ChildByFieldName("arguments"))
		if fn == nil || fn.Kind() != "field_expression" || len(args) == 0 || args[0].Kind() != "closure_expression" {
			return loop{}, false
		}
		if f := fn.ChildByFieldName("field"); f == nil || !rustLoopCalls[f.Utf8Text(src)] {
			return loop{}, false
		}
		l := loop{node: n, collection: rustCollection(fn.ChildByFieldName("value"), src), body: args[0]}
		if ps := named(args[0].ChildByFieldName("parameters")); len(ps) == 1 {
			l.variable = strings.TrimPrefix(ps[0].Utf8Text(src), "&")
		}
		return l, l.collection != nil
	}
	return loop{}, false
}

// rustCollection strips .iter()/.into_iter(), & and parentheses.
func rustCollection(n *sitter.Node, src []byte) *sitter.Node {
	for n = rustUnwrap(n); n != nil && n.Kind() == "call_expression"; n = rustUnwrap(n) {
		fn := n.ChildByFieldName("function")
		if fn == nil || fn.Kind() != "field_expression" || len(named(n.ChildByFieldName("arguments"))) > 0 {
			return n
		}
		if f := fn.ChildByFieldName("field"); f == nil || f.Utf8Text(src) != "iter" && f.Utf8Text(src) != "into_iter" {
			return n
		}
		n = fn.ChildByFieldName("value")
	}
	return n
}

// rustResults reads a returned tuple as several values when the return type
// is a tuple, also inside Result or Option: each return's value and the
// body's tail expression, Ok(..) and Some(..) unwrapped, Err(..) left out.
func rustResults(_ *run, c *callable) [][]*sitter.Node {
	if !rustTupleType(c.fn.ChildByFieldName("return_type"), c.file.src) {
		return nil
	}
	var returned []*sitter.Node
	for _, r := range rustReturns(c.body) {
		returned = append(returned, r.NamedChild(0))
	}
	if tail := rustTail(c.body); tail != nil {
		returned = append(returned, tail)
	}
	var out [][]*sitter.Node
	for _, v := range returned {
		v = rustOk(v, c.file.src)
		if v == nil || v.Kind() != "tuple_expression" {
			continue
		}
		for i, e := range named(v) {
			for len(out) <= i {
				out = append(out, nil)
			}
			out[i] = append(out[i], e)
		}
	}
	return out
}

func rustTupleType(t *sitter.Node, src []byte) bool {
	if t == nil {
		return false
	}
	switch t.Kind() {
	case "tuple_type":
		return true
	case "generic_type":
		name, args := t.ChildByFieldName("type"), t.ChildByFieldName("type_arguments")
		if name == nil || args == nil || (name.Utf8Text(src) != "Result" && name.Utf8Text(src) != "Option") {
			return false
		}
		first := named(args)
		return len(first) > 0 && first[0].Kind() == "tuple_type"
	}
	return false
}

// rustReturns are a body's own return expressions.
func rustReturns(body *sitter.Node) []*sitter.Node {
	var out []*sitter.Node
	sitterutil.Walk(body, func(n *sitter.Node) bool {
		if n.Kind() == "return_expression" && n.NamedChildCount() > 0 {
			out = append(out, n)
		}
		return !rustClosures[n.Kind()]
	})
	return out
}

// rustTail is a block's tail expression: its last child, when that is an
// expression and not a statement.
func rustTail(block *sitter.Node) *sitter.Node {
	kids := named(block)
	if len(kids) == 0 {
		return nil
	}
	last := kids[len(kids)-1]
	if last.Kind() == "expression_statement" || last.Kind() == "let_declaration" || strings.HasSuffix(last.Kind(), "_item") {
		return nil
	}
	return last
}

// rustOk unwraps Ok(x) and Some(x) to x; an Err(..) is no value.
func rustOk(v *sitter.Node, src []byte) *sitter.Node {
	if v == nil || v.Kind() != "call_expression" {
		return v
	}
	fn := v.ChildByFieldName("function")
	if fn == nil || fn.Kind() != "identifier" {
		return v
	}
	switch fn.Utf8Text(src) {
	case "Ok", "Some":
		if args := named(v.ChildByFieldName("arguments")); len(args) == 1 {
			return args[0]
		}
	case "Err":
		return nil
	}
	return v
}

// rustImplementations: a new trait's impl blocks across the repository's
// Rust, in production code and in tests (test files and #[cfg(test)] code).
func rustImplementations(r *run, f *file, s *model.Symbol) ([]string, int, string, bool) {
	if s.Signature != "trait" || declaration(f, s, "trait_item") == nil {
		return nil, 0, "", false
	}
	var source []string
	tests := 0
	for _, p := range r.in.Target.Paths {
		ix := r.in.Target.Files[p]
		if ix == nil || ix.Language != rustID || !ix.Supported() {
			continue
		}
		types, inTests := rustImplsIn(r, p, s.Name, ix.Class == model.ClassTest)
		source, tests = append(source, types...), tests+inTests
	}
	slices.Sort(source)
	return source, tests, "new trait; only `%s` implements it, and no test type does", true
}

// rustImplsIn are the types a file implements a trait for, outside test
// code, and the count of its impls in test code (all of them in a test
// file).
func rustImplsIn(r *run, p, trait string, testFile bool) (types []string, tests int) {
	src, err := r.in.Target.Content(p)
	if err != nil || !strings.Contains(string(src), trait) {
		return nil, 0
	}
	tree, err := r.in.Target.Files[p].Adapter.(interface {
		ParseSyntax([]byte) (*sitter.Tree, error)
	}).ParseSyntax(src)
	if err != nil {
		return nil, 0
	}
	defer tree.Close()
	sitterutil.Walk(tree.RootNode(), func(n *sitter.Node) bool {
		if n.Kind() != "impl_item" {
			return true
		}
		switch t, segs := n.ChildByFieldName("type"), rust.Segments(n.ChildByFieldName("trait"), src); {
		case len(segs) == 0 || segs[len(segs)-1] != trait:
		case testFile || rust.InTest(n, src):
			tests++
		case t != nil:
			types = append(types, strings.Join(strings.Fields(t.Utf8Text(src)), " "))
		}
		return false
	})
	return types, tests
}

// rustEntry: main; a `pub` item (not pub(crate)) of a module file in a
// library crate, which is library surface; any item of a build script or
// of a file no Cargo target reaches (it may be compiled by means CodeEval
// does not follow).
func rustEntry(r *run, s *model.Symbol) bool {
	if s.Name == "main" && s.Container == "" {
		return true
	}
	w := targetWorkspace(r.in.Target)
	m, ok := w.ModuleOf(s.File)
	if !ok || m.Crate.Kind == "build" {
		return true
	}
	if m.Crate.Kind != "lib" {
		return false
	}
	f := r.file(r.in.Target, s.File)
	if f == nil {
		return false
	}
	decl := declaration(f, s, "function_item", "struct_item", "enum_item", "union_item", "trait_item", "type_item")
	return decl != nil && rustPub(decl, f.src)
}

// rustPub: a plain pub visibility.
func rustPub(n *sitter.Node, src []byte) bool {
	for i := uint(0); i < n.NamedChildCount(); i++ {
		if v := n.NamedChild(i); v.Kind() == "visibility_modifier" {
			return v.Utf8Text(src) == "pub"
		}
	}
	return false
}

// targetWorkspace is the Cargo workspace of a snapshot, kept for the last
// snapshot asked about.
func targetWorkspace(snap *index.Snapshot) *rust.Workspace {
	wsCache.Lock()
	defer wsCache.Unlock()
	if wsCache.snap != snap {
		wsCache.snap = snap
		wsCache.w = rust.LoadWorkspace(snap.Paths, snap.Content, func(p string) *model.ParsedFile {
			if f := snap.Files[p]; f != nil && f.Language == rustID {
				return f.Parsed
			}
			return nil
		})
	}
	return wsCache.w
}

var wsCache struct {
	sync.Mutex
	snap *index.Snapshot
	w    *rust.Workspace
}
