package rust

import (
	"regexp"
	"strings"
	"unicode"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/lang/sitterutil"
	"github.com/cameron/code-evaluator/internal/model"
)

// declKinds are the kinds whose name field declares that name.
var declKinds = map[string]bool{
	"function_item": true, "function_signature_item": true, "struct_item": true, "enum_item": true, "union_item": true,
	"trait_item": true, "type_item": true, "const_item": true, "static_item": true, "mod_item": true, "enum_variant": true,
	"macro_definition": true, "field_declaration": true, "type_parameter": true, "extern_crate_declaration": true,
	"associated_type": true, "const_parameter": true,
}

// DeclName reports whether n is the name a declaration declares.
func DeclName(n *sitter.Node) bool {
	par := n.Parent()
	if par == nil || !declKinds[par.Kind()] {
		return false
	}
	nn := par.ChildByFieldName("name")
	return nn != nil && nn.StartByte() == n.StartByte() && nn.EndByte() == n.EndByte()
}

// placeholder is a named argument in a format string: {name}, {name:?}.
var placeholder = regexp.MustCompile(`\{([A-Za-z_][A-Za-z0-9_]*)(?:[:}])`)

// FormatNames are the names a string literal inside a macro's arguments uses
// as inline format arguments ("{name}" in println!, format!, write!, log
// macros ...); none for any other literal.
func FormatNames(n *sitter.Node, src []byte) []string {
	if n.Kind() != "string_literal" || n.Parent() == nil || n.Parent().Kind() != "token_tree" {
		return nil
	}
	text := strings.ReplaceAll(n.Utf8Text(src), "{{", "")
	var out []string
	for _, m := range placeholder.FindAllStringSubmatch(text, -1) {
		out = append(out, m[1])
	}
	return out
}

// skipRefs are kinds that hold no references (comments aside).
var skipRefs = map[string]bool{"attribute_item": true, "inner_attribute_item": true, "raw_string_literal": true, "char_literal": true}

// ref records what node n uses (identifier references, declaration names,
// comments, attributes and test code skipped) and reports whether its
// children hold more.
func (p *fileParser) ref(n *sitter.Node) bool {
	k := n.Kind()
	switch {
	case skipRefs[k], sitterutil.IsComment(k), itemKinds[k] && TestItem(n, p.src):
		return false
	case k == "string_literal":
		for _, name := range FormatNames(n, p.src) {
			p.pf.Refs[name]++
		}
		return false
	case identKinds[k]:
		if !DeclName(n) {
			p.pf.Refs[p.text(n)]++
		}
		return false
	}
	if q := p.qualified(n); q != "" {
		p.pf.Refs[q]++
	}
	return true
}

// qualified is the qualified name a member access or path uses: obj.field
// for x.field, module.Name for a::module::Name; "" for anything else.
func (p *fileParser) qualified(n *sitter.Node) string {
	switch n.Kind() {
	case "field_expression":
		obj, field := n.ChildByFieldName("value"), n.ChildByFieldName("field")
		if obj != nil && field != nil && obj.Kind() == "identifier" {
			return p.text(obj) + "." + p.text(field)
		}
	case "scoped_identifier", "scoped_type_identifier":
		path, name := n.ChildByFieldName("path"), n.ChildByFieldName("name")
		if path == nil || name == nil {
			return ""
		}
		if q := lastSegment(p, path); q != "" {
			return q + "." + p.text(name)
		}
	}
	return ""
}

// lastSegment is the last name of a path (b of a::b), "" for crate, self,
// super or a generic path.
func lastSegment(p *fileParser, path *sitter.Node) string {
	switch path.Kind() {
	case "identifier", "type_identifier":
		return p.text(path)
	case "scoped_identifier", "scoped_type_identifier":
		if nm := path.ChildByFieldName("name"); nm != nil && nm.Kind() == "identifier" {
			return p.text(nm)
		}
	}
	return ""
}

// Segments are a path's names: crate::a::B is [crate a B]; a leading :: is
// dropped.
func Segments(n *sitter.Node, src []byte) []string {
	if n == nil {
		return nil
	}
	switch n.Kind() {
	case "scoped_identifier", "scoped_type_identifier", "scoped_use_list":
		return append(Segments(n.ChildByFieldName("path"), src), Segments(n.ChildByFieldName("name"), src)...)
	case "generic_type":
		return Segments(n.ChildByFieldName("type"), src)
	case "identifier", "type_identifier", "crate", "self", "super", "metavariable":
		return []string{n.Utf8Text(src)}
	}
	return nil
}

// UseTree is one name a use declaration imports.
type UseTree struct {
	Path  []string // crate::a::B as [crate a B]; a glob ends in "*"
	Alias string   // `as X`, "" when none ("_" for `as _`)
}

// UseTrees expands a use declaration's argument into the paths it imports:
// use a::{b, c::{self, D as E}, f::*} is a::b, a::c, a::c::D as E, a::f::*.
func UseTrees(n *sitter.Node, src []byte, prefix []string) []UseTree {
	if n == nil {
		return nil
	}
	join := func(rest []string) []string { return append(append([]string{}, prefix...), rest...) }
	switch n.Kind() {
	case "use_as_clause":
		return []UseTree{{Path: join(Segments(n.ChildByFieldName("path"), src)), Alias: n.ChildByFieldName("alias").Utf8Text(src)}}
	case "use_wildcard":
		var inner []string
		for i := uint(0); i < n.NamedChildCount(); i++ {
			inner = append(inner, Segments(n.NamedChild(i), src)...)
		}
		return []UseTree{{Path: join(append(inner, "*"))}}
	case "scoped_use_list":
		sub := join(Segments(n.ChildByFieldName("path"), src))
		return UseTrees(n.ChildByFieldName("list"), src, sub)
	case "use_list":
		var out []UseTree
		for i := uint(0); i < n.NamedChildCount(); i++ {
			c := n.NamedChild(i)
			if c.Kind() == "self" {
				out = append(out, UseTree{Path: append([]string{}, prefix...)})
				continue
			}
			out = append(out, UseTrees(c, src, prefix)...)
		}
		return out
	}
	if segs := Segments(n, src); len(segs) > 0 {
		return []UseTree{{Path: join(segs)}}
	}
	return nil
}

// relative rewrites a path written inside inline module mod of the file so
// it is relative to the file's own module: self:: gains the inline modules,
// each super:: climbs one of them first.
func relative(segs []string, mod []string) []string {
	if len(mod) == 0 || len(segs) == 0 {
		return segs
	}
	switch segs[0] {
	case "self":
		return append(append([]string{"self"}, mod...), segs[1:]...)
	case "super":
		up := 0
		for up < len(segs) && segs[up] == "super" {
			up++
		}
		if up <= len(mod) {
			return append(append([]string{"self"}, mod[:len(mod)-up]...), segs[up:]...)
		}
		return append(segs[:up-len(mod)], segs[up:]...)
	}
	return segs
}

// use records a use declaration's paths as imports: Name "use", or its
// visibility before it ("pub use", "pub(crate) use"), with " as X" for an
// alias.
func (p *fileParser) use(n *sitter.Node, mod []string) {
	kind := "use"
	if v := Visibility(n, p.src); v != "" {
		kind = v + " use" // pub use, pub(crate) use, ...
	}
	for _, t := range UseTrees(n.ChildByFieldName("argument"), p.src, nil) {
		if len(t.Path) == 0 {
			continue
		}
		imp := model.Import{Path: strings.Join(relative(t.Path, mod), "::"), Name: kind, Line: line(n)}
		if t.Alias != "" {
			imp.Name += " as " + t.Alias
		}
		p.pf.Imports = append(p.pf.Imports, imp)
	}
}

// codePaths records the use declarations inside functions and blocks, and
// the paths code uses outside use declarations
// (crate::a::f(), super::T, serde_json::to_string, log::warn!) as imports
// with Name "path", once per file: a module path through crate, self or
// super, or a lower-case first name that may be a crate or module.
func (p *fileParser) codePaths(n *sitter.Node, mod []string) {
	sitterutil.Walk(n, func(c *sitter.Node) bool {
		k := c.Kind()
		switch {
		case itemKinds[k] && TestItem(c, p.src):
			return false
		case k == "use_declaration":
			if c.Id() != n.Id() {
				p.use(c, mod) // a use inside a function body imports as one at module level does
			}
			return false
		case k == "attribute_item", k == "inner_attribute_item", sitterutil.IsComment(k):
			return false
		case k == "scoped_identifier" || k == "scoped_type_identifier":
			segs := Segments(c, p.src)
			if len(segs) < 2 || !pathHead(segs[0]) {
				return false
			}
			path := strings.Join(relative(segs, mod), "::")
			if !p.paths[path] {
				p.paths[path] = true
				p.pf.Imports = append(p.pf.Imports, model.Import{Path: path, Name: "path", Line: line(c)})
			}
			return false
		}
		return true
	})
}

// pathHead: a first path segment that can name a module or crate.
func pathHead(s string) bool {
	if s == "crate" || s == "self" || s == "super" {
		return true
	}
	if s == "" || s == "Self" || strings.HasPrefix(s, "$") {
		return false
	}
	r := []rune(s)[0]
	return unicode.IsLower(r) || r == '_' && len(s) > 1
}
