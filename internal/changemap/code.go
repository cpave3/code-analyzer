package changemap

import (
	"strconv"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/index"
	"github.com/cameron/code-evaluator/internal/lang"
	"github.com/cameron/code-evaluator/internal/lang/sitterutil"
)

// The code model is what the views read from a file's syntax tree: its
// types with their members, and its functions with the calls and object
// creations in their bodies. Nothing is type-checked: a call keeps its
// receiver's name, and the program (program.go) resolves it.

// codeFile is one parsed file.
type codeFile struct {
	path, lang string
	types      []*codeType
	fns        []*fn
	imports    map[string]tsImport // TypeScript: local name → import
	reexports  map[string]tsImport // TypeScript: exported name → its source ("*" + spec for export *)
}

// codeType is a C# class, record, struct or interface.
type codeType struct {
	name, kind, file string
	line, end        int
	bases            []string          // last names of the base types
	members          map[string]string // field, property and constructor parameter → type
	props            []*codeProp
	attrs            []attr
	methods          []*fn
}

type codeProp struct {
	name, typ string
	line      int
	attrs     []attr
}

// attr is an attribute with its first typeof(T), nameof(X) and string
// arguments.
type attr struct {
	name, typeOf, nameof, str string
	line                      int
}

// fn is a method or function.
type fn struct {
	file, lang, container, name string
	line, end                   int
	exported, isDefault         bool
	override                    bool
	params, locals              map[string]string // name → type
	attrs                       []attr            // on the method and its parameters
	calls                       []callSite
	news                        []newSite
}

func (f *fn) key() string {
	return f.file + "#" + f.container + "." + f.name + "@" + strconv.Itoa(f.line)
}

// label is Container.Name, or the name alone.
func (f *fn) label() string {
	if f.container == "" {
		return f.name
	}
	return f.container + "." + f.name
}

// callSite is one call in a function body. recv is the receiver's name
// when the receiver is a plain identifier ("" for a bare call); chained
// receivers are marked so they resolve by name only.
type callSite struct {
	recv, name, typeArg string
	chained, jsx        bool
	used                bool   // the call's result is used
	bound               string // the name the result is bound to, if any
	line                int
}

type newSite struct {
	typ  string
	line int
}

type tsImport struct{ spec, name string }

// parseCode builds the code model of a C# or TypeScript file.
func parseCode(s *index.Snapshot, f *index.File) *codeFile {
	sp, ok := f.Adapter.(lang.SyntaxParser)
	if !ok || f.Parsed == nil {
		return nil
	}
	src, err := s.Content(f.Path)
	if err != nil {
		return nil
	}
	tree, err := sp.ParseSyntax(src)
	if err != nil {
		return nil
	}
	defer tree.Close()
	cf := &codeFile{path: f.Path, lang: f.Language, imports: map[string]tsImport{}, reexports: map[string]tsImport{}}
	switch f.Language {
	case "csharp":
		(&csReader{cf: cf, src: src}).walk(tree.RootNode())
	case "typescript":
		(&tsReader{cf: cf, src: src}).read(tree.RootNode())
	default:
		return nil
	}
	return cf
}

// ---------- C# ----------

type csReader struct {
	cf  *codeFile
	src []byte
}

var csTypeKinds = map[string]string{
	"class_declaration": "class", "record_declaration": "record", "struct_declaration": "struct",
	"interface_declaration": "interface", "record_struct_declaration": "record",
}

func (r *csReader) walk(n *sitter.Node) {
	sitterutil.Walk(n, func(c *sitter.Node) bool {
		kind, ok := csTypeKinds[c.Kind()]
		if !ok {
			return true
		}
		r.typeDecl(c, kind)
		return true // nested types are their own types
	})
}

func (r *csReader) text(n *sitter.Node) string { return text(n, r.src) }

func (r *csReader) typeDecl(n *sitter.Node, kind string) {
	t := &codeType{name: r.text(n.ChildByFieldName("name")), kind: kind, file: r.cf.path,
		line: sitterutil.Line(n), end: sitterutil.EndLine(n), members: map[string]string{}}
	for _, c := range sitterutil.Named(n) {
		switch c.Kind() {
		case "base_list":
			for _, b := range sitterutil.Named(c) {
				t.bases = append(t.bases, lastIdent(r.text(b)))
			}
		case "parameter_list": // primary constructor
			r.params(c, t.members)
		case "attribute_list":
			t.attrs = append(t.attrs, r.attrs(c)...)
		}
	}
	body := n.ChildByFieldName("body")
	for _, m := range sitterutil.Named(body) {
		r.member(m, t)
	}
	r.cf.types = append(r.cf.types, t)
}

func (r *csReader) member(m *sitter.Node, t *codeType) {
	switch m.Kind() {
	case "field_declaration":
		decl := firstOfKind(m, "variable_declaration")
		if decl == nil {
			return
		}
		typ := r.text(decl.ChildByFieldName("type"))
		for _, v := range sitterutil.Named(decl) {
			if v.Kind() == "variable_declarator" {
				t.members[r.text(nameOf(v))] = typ
			}
		}
	case "property_declaration":
		p := &codeProp{name: r.text(m.ChildByFieldName("name")), typ: r.text(m.ChildByFieldName("type")), line: sitterutil.Line(m)}
		for _, c := range sitterutil.Named(m) {
			if c.Kind() == "attribute_list" {
				p.attrs = append(p.attrs, r.attrs(c)...)
			}
		}
		t.members[p.name] = p.typ
		t.props = append(t.props, p)
	case "method_declaration", "constructor_declaration":
		f := r.method(m, t)
		t.methods = append(t.methods, f)
		r.cf.fns = append(r.cf.fns, f)
	}
}

func (r *csReader) method(m *sitter.Node, t *codeType) *fn {
	f := &fn{file: r.cf.path, lang: "csharp", container: t.name, name: r.text(m.ChildByFieldName("name")),
		line: sitterutil.Line(m), end: sitterutil.EndLine(m), params: map[string]string{}, locals: map[string]string{}}
	if m.Kind() == "constructor_declaration" {
		f.name = "ctor"
	}
	for _, c := range sitterutil.Named(m) {
		switch c.Kind() {
		case "attribute_list":
			f.attrs = append(f.attrs, r.attrs(c)...)
		case "modifier":
			switch r.text(c) {
			case "public", "internal":
				f.exported = true
			case "override":
				f.override = true
			}
		}
	}
	if ps := m.ChildByFieldName("parameters"); ps != nil {
		r.params(ps, f.params)
		for _, p := range sitterutil.Named(ps) {
			for _, c := range sitterutil.Named(p) {
				if c.Kind() == "attribute_list" {
					f.attrs = append(f.attrs, r.attrs(c)...)
				}
			}
		}
	}
	if body := m.ChildByFieldName("body"); body != nil {
		r.body(body, f)
	}
	return f
}

func (r *csReader) params(list *sitter.Node, into map[string]string) {
	for _, p := range sitterutil.Named(list) {
		if p.Kind() == "parameter" {
			into[r.text(p.ChildByFieldName("name"))] = r.text(p.ChildByFieldName("type"))
		}
	}
}

func (r *csReader) attrs(list *sitter.Node) []attr {
	var out []attr
	for _, a := range sitterutil.Named(list) {
		if a.Kind() != "attribute" {
			continue
		}
		at := attr{name: attrName(a, r.src), str: firstString(a, r.src), line: sitterutil.Line(a)}
		sitterutil.Walk(a, func(c *sitter.Node) bool {
			switch {
			case at.typeOf == "" && c.Kind() == "typeof_expression":
				at.typeOf = lastIdent(r.text(c.ChildByFieldName("type")))
			case at.nameof == "" && c.Kind() == "invocation_expression":
				if m := nameofRe.FindStringSubmatch(r.text(c)); m != nil {
					at.nameof = lastIdent(m[1])
				}
			}
			return true
		})
		out = append(out, at)
	}
	return out
}

// body records a function body's locals, calls and object creations.
func (r *csReader) body(body *sitter.Node, f *fn) {
	sitterutil.Walk(body, func(c *sitter.Node) bool {
		switch c.Kind() {
		case "variable_declaration":
			r.local(c, f)
		case "invocation_expression":
			if cs, ok := r.call(c); ok {
				f.calls = append(f.calls, cs)
			}
		case "object_creation_expression":
			if t := c.ChildByFieldName("type"); t != nil {
				f.news = append(f.news, newSite{lastIdent(r.text(t)), sitterutil.Line(c)})
			}
		}
		return true
	})
}

func (r *csReader) local(decl *sitter.Node, f *fn) {
	typ := r.text(decl.ChildByFieldName("type"))
	for _, v := range sitterutil.Named(decl) {
		if v.Kind() != "variable_declarator" {
			continue
		}
		name, t := r.text(nameOf(v)), typ
		if t == "var" {
			t = ""
			if oc := firstOfKind(v, "object_creation_expression"); oc != nil && oc.Parent() == v {
				t = r.text(oc.ChildByFieldName("type"))
			}
		}
		if name != "" && t != "" {
			f.locals[name] = t
		}
	}
}

func (r *csReader) call(c *sitter.Node) (callSite, bool) {
	fnNode := c.ChildByFieldName("function")
	cs := callSite{line: sitterutil.Line(c)}
	cs.used, cs.bound = resultUse(c, r.src)
	switch fnNode.Kind() {
	case "identifier":
		cs.name = r.text(fnNode)
	case "generic_name":
		cs.name, cs.typeArg = r.generic(fnNode)
	case "member_access_expression":
		cs.name, cs.typeArg = r.generic(fnNode.ChildByFieldName("name"))
		switch recv := fnNode.ChildByFieldName("expression"); recv.Kind() {
		case "identifier", "predefined_type":
			cs.recv = r.text(recv)
		case "this_expression", "base_expression":
		case "member_access_expression":
			if e := recv.ChildByFieldName("expression"); e != nil && e.Kind() == "this_expression" {
				cs.recv = r.text(recv.ChildByFieldName("name"))
			} else {
				cs.chained = true
			}
		default:
			cs.chained = true
		}
	default:
		return cs, false
	}
	if cs.name == "nameof" || cs.name == "" {
		return cs, false
	}
	return cs, true
}

// generic splits Name<T> into Name and T's last name.
func (r *csReader) generic(n *sitter.Node) (string, string) {
	if n == nil {
		return "", ""
	}
	if n.Kind() != "generic_name" {
		return r.text(n), ""
	}
	name, arg := "", ""
	for _, c := range sitterutil.Named(n) {
		switch c.Kind() {
		case "identifier":
			name = r.text(c)
		case "type_argument_list":
			if as := sitterutil.Named(c); len(as) > 0 {
				arg = lastIdent(r.text(as[0]))
			}
		}
	}
	return name, arg
}

// resultUse reports whether a call's result is used (not a statement of
// its own) and the name it is bound to: a variable, the first name of a
// destructuring, or an assignment's target.
func resultUse(call *sitter.Node, src []byte) (bool, string) {
	p := call.Parent()
	for p != nil && passThroughKinds[p.Kind()] {
		p = p.Parent()
	}
	if p == nil {
		return true, ""
	}
	switch p.Kind() {
	case "expression_statement":
		return false, ""
	case "variable_declarator":
		if n := nameOf(p); n != nil {
			return true, firstName(n, src)
		}
		return true, firstName(p, src) // var (a, b) = …: its first name
	case "assignment_expression":
		return true, lastIdent(text(p.ChildByFieldName("left"), src))
	}
	return true, ""
}

var passThroughKinds = map[string]bool{"await_expression": true, "parenthesized_expression": true, "non_null_expression": true,
	"as_expression": true, "satisfies_expression": true}

// firstName is a binding's name, or the first name a pattern binds.
func firstName(n *sitter.Node, src []byte) string {
	if n == nil {
		return ""
	}
	if n.Kind() == "identifier" {
		return text(n, src)
	}
	out := ""
	sitterutil.Walk(n, func(c *sitter.Node) bool {
		if out == "" && (c.Kind() == "identifier" || c.Kind() == "shorthand_property_identifier_pattern") {
			out = text(c, src)
		}
		return out == ""
	})
	return out
}

func firstOfKind(n *sitter.Node, kind string) *sitter.Node {
	for _, c := range sitterutil.Named(n) {
		if c.Kind() == kind {
			return c
		}
	}
	return nil
}

// nameOf is a declarator's name: its name field, else its first identifier.
func nameOf(v *sitter.Node) *sitter.Node {
	if n := v.ChildByFieldName("name"); n != nil {
		return n
	}
	return firstOfKind(v, "identifier")
}

// ---------- TypeScript ----------

type tsReader struct {
	cf  *codeFile
	src []byte
}

func (r *tsReader) text(n *sitter.Node) string { return text(n, r.src) }

func (r *tsReader) read(root *sitter.Node) {
	for _, c := range sitterutil.Named(root) {
		r.top(c, false, false)
	}
	if d, ok := r.cf.reexports["default"]; ok && d.spec == "" { // export default Name;
		for _, f := range r.cf.fns {
			if f.name == d.name && f.container == "" {
				f.isDefault, f.exported = true, true
			}
		}
	}
}

func (r *tsReader) top(c *sitter.Node, exported, isDefault bool) {
	switch c.Kind() {
	case "import_statement":
		r.importStmt(c)
	case "export_statement":
		if src := c.ChildByFieldName("source"); src != nil {
			r.reexport(c, strings.Trim(r.text(src), `'"`))
			return
		}
		def := strings.HasPrefix(strings.TrimSpace(strings.TrimPrefix(r.text(c), "export")), "default")
		for _, d := range sitterutil.Named(c) {
			if def && d.Kind() == "identifier" {
				r.cf.reexports["default"] = tsImport{spec: "", name: r.text(d)}
			}
			r.top(d, true, def)
		}
	case "function_declaration", "generator_function_declaration":
		r.function(c, r.text(c.ChildByFieldName("name")), c.ChildByFieldName("body"), exported, isDefault)
	case "lexical_declaration", "variable_declaration":
		for _, v := range sitterutil.Named(c) {
			val := v.ChildByFieldName("value")
			if v.Kind() == "variable_declarator" && val != nil && (val.Kind() == "arrow_function" || val.Kind() == "function_expression" || val.Kind() == "call_expression") {
				r.function(v, r.text(v.ChildByFieldName("name")), val, exported, false)
			}
		}
	case "class_declaration":
		r.class(c, exported, isDefault)
	}
}

func (r *tsReader) importStmt(c *sitter.Node) {
	spec := strings.Trim(r.text(c.ChildByFieldName("source")), `'"`)
	sitterutil.Walk(c, func(n *sitter.Node) bool {
		switch n.Kind() {
		case "import_specifier":
			name := r.text(n.ChildByFieldName("name"))
			local := name
			if a := n.ChildByFieldName("alias"); a != nil {
				local = r.text(a)
			}
			r.cf.imports[local] = tsImport{spec, name}
		case "import_clause":
			if id := firstOfKind(n, "identifier"); id != nil {
				r.cf.imports[r.text(id)] = tsImport{spec, "default"}
			}
		}
		return true
	})
}

// reexport records export { a, b as c } from 'x' and export * from 'x'.
func (r *tsReader) reexport(c *sitter.Node, spec string) {
	any := false
	sitterutil.Walk(c, func(n *sitter.Node) bool {
		if n.Kind() == "export_specifier" {
			any = true
			name := r.text(n.ChildByFieldName("name"))
			as := name
			if a := n.ChildByFieldName("alias"); a != nil {
				as = r.text(a)
			}
			r.cf.reexports[as] = tsImport{spec, name}
		}
		return true
	})
	if !any {
		r.cf.reexports["*"+spec] = tsImport{spec, "*"}
	}
}

func (r *tsReader) class(c *sitter.Node, exported, isDefault bool) {
	name := r.text(c.ChildByFieldName("name"))
	body := c.ChildByFieldName("body")
	for _, m := range sitterutil.Named(body) {
		if m.Kind() == "method_definition" {
			f := r.function(m, r.text(m.ChildByFieldName("name")), m.ChildByFieldName("body"), exported, false)
			f.container = name
		}
	}
	if isDefault && name != "" {
		r.cf.reexports["default"] = tsImport{spec: "", name: name}
	}
}

func (r *tsReader) function(decl *sitter.Node, name string, body *sitter.Node, exported, isDefault bool) *fn {
	f := &fn{file: r.cf.path, lang: "typescript", name: name, line: sitterutil.Line(decl), end: sitterutil.EndLine(decl),
		exported: exported, isDefault: isDefault, params: map[string]string{}, locals: map[string]string{}}
	if body != nil {
		sitterutil.Walk(body, func(n *sitter.Node) bool {
			if cs, ok := r.call(n); ok {
				f.calls = append(f.calls, cs)
			}
			return true
		})
	}
	r.cf.fns = append(r.cf.fns, f)
	return f
}

func (r *tsReader) call(n *sitter.Node) (callSite, bool) {
	cs := callSite{line: sitterutil.Line(n)}
	if n.Kind() == "call_expression" {
		cs.used, cs.bound = resultUse(n, r.src)
	}
	switch n.Kind() {
	case "call_expression":
		fnNode := n.ChildByFieldName("function")
		switch fnNode.Kind() {
		case "identifier":
			cs.name = r.text(fnNode)
		case "member_expression":
			cs.name = r.text(fnNode.ChildByFieldName("property"))
			if o := fnNode.ChildByFieldName("object"); o.Kind() == "identifier" {
				cs.recv = r.text(o)
			} else {
				cs.chained = true
			}
		default:
			return cs, false
		}
	case "jsx_opening_element", "jsx_self_closing_element":
		name := r.text(n.ChildByFieldName("name"))
		if name == "" || name[0] < 'A' || name[0] > 'Z' || strings.Contains(name, ".") {
			return cs, false
		}
		cs.name, cs.jsx = name, true
	default:
		return cs, false
	}
	return cs, cs.name != ""
}
