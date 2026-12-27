// Package rust is the Rust language adapter, built on Tree-sitter
// (tree-sitter-rust).
//
// It extracts free functions, methods of impl blocks and default methods of
// traits as callables; structs, enums, unions, traits and type aliases as
// types; per-callable cognitive and cyclomatic complexity, decisions,
// nesting, length, statements and parameters (self not counted);
// exact/structural fingerprints; name-based references; and a module-level
// dependency graph from `use` declarations and paths, resolved through the
// crate's module tree (`mod` declarations from each Cargo target's root) and
// across workspace crates that a package declares as dependencies.
//
// Test code is left out of the parse result: items marked #[cfg(test)] or
// with a test attribute (#[test], #[tokio::test], ...) produce no symbols,
// references or imports, so inline `mod tests` is not production debt.
// Files under tests/ and benches/ and *_test.rs are test files by path.
//
// It does not type-check, expand macros, evaluate cfg predicates or resolve
// trait method dispatch.
package rust

import (
	"bytes"
	"maps"
	"regexp"
	"sort"
	"strconv"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"
	tsrust "github.com/tree-sitter/tree-sitter-rust/bindings/go"

	"github.com/cameron/code-evaluator/internal/lang"
	"github.com/cameron/code-evaluator/internal/lang/fingerprint"
	"github.com/cameron/code-evaluator/internal/lang/sitterutil"
	"github.com/cameron/code-evaluator/internal/model"
)

// Adapter implements lang.Adapter for Rust.
type Adapter struct{ language *sitter.Language }

// New returns the Rust adapter.
func New() *Adapter { return &Adapter{language: sitter.NewLanguage(tsrust.Language())} }

func (a *Adapter) ID() string           { return "rust" }
func (a *Adapter) Version() string      { return "rust-adapter/7+tree-sitter-rust/0.24.2" }
func (a *Adapter) Extensions() []string { return []string{".rs"} }

// capabilities are what the adapter extracts, with how faithfully.
var capabilities = map[lang.Capability]string{
	lang.CapSymbols:      "free functions, impl and trait (default) methods, structs, enums, unions, traits and type aliases (items of inline modules named mod.Item; trait impl methods under <Type as Trait>); test code (#[cfg(test)], #[test]) left out",
	lang.CapComplexity:   "cognitive: if/if let/else if/else, match, while/while let, loop, for, let-else, runs of &&/||, labelled break/continue, direct recursion, closures and nested fns nest; `?` is free; cyclomatic = 1 + if/while/for/match arm (not a bare `_`)/let-else/`?`/&&/||",
	lang.CapFingerprints: "exact token text and structural kinds (identifiers/literals abstracted), comments and attributes ignored; macro arguments are token trees",
	lang.CapDependencies: "module-level graph (unit = module file): use declarations and crate::/self::/super:: paths resolved through each Cargo target's mod tree, re-exports (pub use) followed; workspace crates through path or workspace dependencies; mod declarations are structure, not edges; test code and test files excluded",
	lang.CapReferences:   "name-based identifier references, including names in use declarations and in format strings ({name}); member access as object.field, paths as module.Name; no type or trait resolution; test code left out",
}

func (a *Adapter) Capabilities() map[lang.Capability]string { return maps.Clone(capabilities) }

func (a *Adapter) Limits() []string {
	return []string{
		"no type checking, trait resolution or macro expansion: references are matched by name, and code inside macro arguments is a token tree (its identifiers count as references; its branches and boolean operators do not count toward complexity)",
		"cfg predicates are not evaluated: every cfg variant is indexed together; only #[cfg(test)] and test attributes mark test code",
		"the module graph follows mod declarations from Cargo targets' roots (src/lib.rs, src/main.rs, src/bin, examples, build.rs, [lib]/[[bin]] paths) and #[path]; modules declared through macros (cfg_if!) or include! are not followed, and their files are unresolved",
		"edges come from use declarations and crate::, self::, super:: and crate-name paths; re-exports are followed hop by hop, each binding's visibility checked from the module naming the path; a bare path through a name imported by a glob is not resolved",
		"where resolution is uncertain (two globs bring a name in, two enum globs might, a re-export cycle, an item the viewer cannot see), the edge stops at the module whose re-export left it open: a true, less precise edge, never a guessed target",
		"workspace crates are linked through path and workspace dependencies in Cargo.toml; registry dependencies are external; Cargo features and renamed packages are read but not evaluated",
		"graph units are module files; module cycles inside a crate are legal in Rust and indicate coupling, not build errors; an edge between a module and its own submodule (either direction, the crate root included) is kept but is not part of a cycle",
		"constants, statics and macro_rules! are not symbols (the model's kinds are functions, methods and types), so they carry no metrics and are not part of exported API changes",
		"the `&&` of a let chain (if let A = x && y) is not counted toward cognitive complexity",
		"code reached only from inline #[cfg(test)] modules counts as unreferenced; tests/ files are test files",
	}
}

var testPathRe = regexp.MustCompile(`(^|/)(tests|benches)/|_test\.rs$|(^|/)tests\.rs$`)

// IsTestPath: integration tests (tests/), benchmarks (benches/), *_test.rs,
// and a tests.rs module (the conventional file of `#[cfg(test)] mod tests;`).
func (a *Adapter) IsTestPath(p string) bool { return testPathRe.MatchString(p) }

// PackageOf is the module file itself. A Rust module is a file (foo.rs or
// foo/mod.rs; lib.rs and main.rs are crate roots), not a directory: privacy
// stops at the module, `use crate::a::b` names a file, and the files of one
// directory are sibling modules of a parent declared elsewhere. So symbol
// identity, the dependency graph's nodes, architecture rules (globs over
// these paths) and unrelated-churn grouping all work per module file, as the
// compiler does. Inline `mod x { }` blocks stay in their file's unit and
// prefix their items' names instead.
func (a *Adapter) PackageOf(p string) string { return p }

var generatedRe = regexp.MustCompile(`(?i)@generated|automatically generated|auto-generated|do not edit`)

// ParseSyntax returns the Tree-sitter syntax tree (lang.SyntaxParser).
func (a *Adapter) ParseSyntax(src []byte) (*sitter.Tree, error) {
	return sitterutil.Parse(a.language, src)
}

// Parse parses Rust source.
func (a *Adapter) Parse(src []byte) (*model.ParsedFile, error) {
	tree, err := sitterutil.Parse(a.language, src)
	if err != nil {
		return nil, err
	}
	defer tree.Close()
	root := tree.RootNode()
	pf := &model.ParsedFile{Refs: map[string]int{}, Lines: bytes.Count(src, []byte{'\n'}) + 1}
	head := src
	if len(head) > 600 {
		head = head[:600]
	}
	pf.Generated = generatedRe.Match(head)
	p := &fileParser{src: src, pf: pf, errs: sitterutil.Errors{Language: "rust"}, paths: map[string]bool{}}
	if root.HasError() {
		p.errs.Collect(root)
		pf.ParseErrors = p.errs.Diags
	}
	p.items(root, nil)
	p.distinguish()
	sort.SliceStable(pf.Symbols, func(i, j int) bool { return pf.Symbols[i].StartLine < pf.Symbols[j].StartLine })
	return pf, nil
}

type fileParser struct {
	src   []byte
	pf    *model.ParsedFile
	errs  sitterutil.Errors
	paths map[string]bool // code paths already recorded
	cfgs  []string        // per symbol: the #[cfg(...)] that gates it, "" when none
}

var line, endLine = sitterutil.Line, sitterutil.EndLine

func (p *fileParser) text(n *sitter.Node) string {
	if n == nil {
		return ""
	}
	return n.Utf8Text(p.src)
}

func norm(s string) string { return strings.Join(strings.Fields(s), " ") }

// Visible reports whether an item has a visibility modifier (pub, pub(crate),
// pub(super), pub(in path)): it can be used outside its module.
func Visible(n *sitter.Node) bool {
	for i := uint(0); i < n.NamedChildCount(); i++ {
		if n.NamedChild(i).Kind() == "visibility_modifier" {
			return true
		}
	}
	return false
}

// items walks a source file or module body. mod is the inline module path
// within the file.
func (p *fileParser) items(n *sitter.Node, mod []string) {
	for i := uint(0); i < n.NamedChildCount(); i++ {
		c := n.NamedChild(i)
		if itemKinds[c.Kind()] && TestItem(c, p.src) {
			continue
		}
		container := strings.Join(mod, ".")
		switch c.Kind() {
		case "function_item":
			p.function(c, container, model.KindFunction, Visible(c))
		case "impl_item":
			p.impl(c, mod)
		case "trait_item":
			p.trait(c, mod)
		case "struct_item", "enum_item", "union_item", "type_item":
			p.typeDecl(c, container, strings.TrimSuffix(c.Kind(), "_item"), Visible(c))
		case "mod_item":
			p.module(c, mod)
			continue
		case "use_declaration":
			p.use(c, mod)
		case "extern_crate_declaration":
			p.externCrate(c)
		}
		sitterutil.Walk(c, p.ref)
		p.codePaths(c, mod)
	}
}

// module records a mod declaration: an inline module's items under its
// name, or the import of a module file (with its #[path] and whether a
// #[cfg] gates it).
func (p *fileParser) module(c *sitter.Node, mod []string) {
	name := p.text(c.ChildByFieldName("name"))
	imp := model.Import{Path: strings.Join(append(append([]string{"self"}, mod...), name), "::"), Name: "mod", Line: line(c)}
	var d ModDecl
	for _, a := range Attributes(c) {
		switch AttrPath(a, p.src) {
		case "path":
			d.PathAttr = strings.Trim(AttrArgs(a, p.src), `"`)
		case "cfg":
			d.Cfg = true
		}
	}
	d.Vis = Visibility(c, p.src)
	body := c.ChildByFieldName("body")
	d.Inline = body != nil
	imp.Name = d.String()
	p.pf.Imports = append(p.pf.Imports, imp)
	if body != nil {
		p.items(body, append(append([]string{}, mod...), name))
	}
}

// ModDecl is a mod declaration as its import's Name records it:
// "mod[ inline][ path=X][ cfg][ vis=V]".
type ModDecl struct {
	Inline   bool
	PathAttr string // #[path = "..."]
	Cfg      bool   // a #[cfg(...)] gates it
	Vis      string // its visibility, "" when private
}

func (d ModDecl) String() string {
	s := "mod"
	if d.Inline {
		s += " inline"
	}
	if d.PathAttr != "" {
		s += " path=" + d.PathAttr
	}
	if d.Cfg {
		s += " cfg"
	}
	if d.Vis != "" {
		s += " vis=" + d.Vis
	}
	return s
}

// ParseModDecl reads an import's Name as a mod declaration (ok false for
// any other import).
func ParseModDecl(name string) (d ModDecl, ok bool) {
	rest, ok := strings.CutPrefix(name, "mod")
	if !ok || rest != "" && rest[0] != ' ' {
		return ModDecl{}, false
	}
	if i := strings.LastIndex(rest, " vis="); i >= 0 {
		rest, d.Vis = rest[:i], rest[i+len(" vis="):]
	}
	rest, d.Cfg = strings.CutSuffix(rest, " cfg")
	rest, d.Inline = strings.CutPrefix(rest, " inline")
	d.PathAttr = strings.TrimPrefix(rest, " path=")
	return d, true
}

// Visibility is an item's visibility modifier with spaces removed (pub,
// pub(crate), pub(super), pub(self), pub(incrate::a)), "" when private.
func Visibility(n *sitter.Node, src []byte) string {
	for i := uint(0); i < n.NamedChildCount(); i++ {
		if v := n.NamedChild(i); v.Kind() == "visibility_modifier" {
			return strings.Join(strings.Fields(v.Utf8Text(src)), "")
		}
	}
	return ""
}

// externCrate records `extern crate name (as alias);`.
func (p *fileParser) externCrate(c *sitter.Node) {
	imp := model.Import{Path: p.text(c.ChildByFieldName("name")), Name: "extern", Line: line(c)}
	if a := c.ChildByFieldName("alias"); a != nil {
		imp.Name += " as " + p.text(a)
	}
	p.pf.Imports = append(p.pf.Imports, imp)
}

func (p *fileParser) impl(n *sitter.Node, mod []string) {
	container := implContainer(n, p.src)
	if len(mod) > 0 {
		container = strings.Join(mod, ".") + "." + container
	}
	trait := n.ChildByFieldName("trait")
	body := n.ChildByFieldName("body")
	for i := uint(0); body != nil && i < body.NamedChildCount(); i++ {
		m := body.NamedChild(i)
		if m.Kind() == "function_item" && !TestItem(m, p.src) {
			// a trait impl's methods are reachable wherever the trait is
			p.function(m, container, model.KindMethod, trait != nil || Visible(m))
		}
	}
}

func (p *fileParser) trait(n *sitter.Node, mod []string) {
	name := p.text(n.ChildByFieldName("name"))
	exported := Visible(n)
	p.typeDecl(n, strings.Join(mod, "."), "trait", exported)
	container := name
	if len(mod) > 0 {
		container = strings.Join(mod, ".") + "." + name
	}
	body := n.ChildByFieldName("body")
	for i := uint(0); body != nil && i < body.NamedChildCount(); i++ {
		if m := body.NamedChild(i); m.Kind() == "function_item" && !TestItem(m, p.src) {
			p.function(m, container, model.KindMethod, exported)
		}
	}
}

func (p *fileParser) typeDecl(n *sitter.Node, container, kind string, exported bool) {
	var fb fingerprint.Builder
	if body := n.ChildByFieldName("body"); body != nil {
		for i := uint(0); i < body.NamedChildCount(); i++ {
			if nn := body.NamedChild(i).ChildByFieldName("name"); nn != nil {
				fb.Add(p.text(nn), "ID")
			}
		}
	}
	if t := n.ChildByFieldName("type"); t != nil && kind == "type" {
		p.tokens(t, &fb)
	}
	sym := model.Symbol{Name: p.text(n.ChildByFieldName("name")), Container: container, Kind: model.KindType, Exported: exported, Visibility: Visibility(n, p.src),
		StartLine: line(n), EndLine: endLine(n), ExactFP: fb.Exact(), StructFP: fb.Struct(), Tokens: fb.Tokens(), Signature: kind}
	sym.InErrorRegion = p.errs.In(sym.StartLine, sym.EndLine)
	p.add(n, sym)
}

func (p *fileParser) function(n *sitter.Node, container, kind string, exported bool) {
	body := n.ChildByFieldName("body")
	name := p.text(n.ChildByFieldName("name"))
	if body == nil || name == "" {
		return
	}
	sym := model.Symbol{Name: name, Container: container, Kind: kind, Exported: exported, Visibility: Visibility(n, p.src), StartLine: line(n), EndLine: endLine(n)}
	params, ret, tps := n.ChildByFieldName("parameters"), n.ChildByFieldName("return_type"), n.ChildByFieldName("type_parameters")
	sym.Signature = norm(p.text(tps)) + norm(p.text(params))
	if ret != nil {
		sym.Signature += " -> " + norm(p.text(ret))
	}
	var fb fingerprint.Builder
	for _, part := range []*sitter.Node{tps, params, ret, body} {
		if part != nil {
			p.tokens(part, &fb)
		}
	}
	sym.ExactFP, sym.StructFP, sym.Tokens, sym.MinHash = fb.Exact(), fb.Struct(), fb.Tokens(), fb.MinHash()
	m := &model.Metrics{Lines: sym.EndLine - sym.StartLine + 1, Params: ParamCount(params)}
	sitterutil.Measure(body, 0, m, measureSpec)
	m.Cognitive = sitterutil.Cognitive(body, p.src, name, cognitiveSpec)
	m.Cyclomatic = 1 + m.Decisions
	sym.Metrics = m
	sym.InErrorRegion = p.errs.In(sym.StartLine, sym.EndLine)
	p.add(n, sym)
}

// add records a symbol with the cfg predicate that gates its item or the
// impl or trait block around it.
func (p *fileParser) add(n *sitter.Node, sym model.Symbol) {
	cfg := cfgOf(n, p.src)
	if par := n.Parent(); cfg == "" && par != nil && par.Kind() == "declaration_list" && par.Parent() != nil {
		cfg = cfgOf(par.Parent(), p.src)
	}
	p.pf.Symbols = append(p.pf.Symbols, sym)
	p.cfgs = append(p.cfgs, cfg)
}

// cfgOf is an item's #[cfg(...)] predicate, whitespace collapsed ("" when
// it has none).
func cfgOf(n *sitter.Node, src []byte) string {
	for _, a := range Attributes(n) {
		if AttrPath(a, src) == "cfg" {
			return "cfg" + strings.Join(strings.Fields(AttrArgs(a, src)), " ")
		}
	}
	return ""
}

// distinguish gives symbols that share a display name in one file (cfg
// variants of one item) distinct containers, so each keeps its own identity
// key: the cfg predicate in brackets, or the occurrence number when there is
// none or it repeats (the first plain one keeps its name). Names are left
// alone, so references still match.
func (p *fileParser) distinguish() {
	seen := map[string]int{}
	for _, s := range p.pf.Symbols {
		seen[s.DisplayName()]++
	}
	used := map[string]bool{}
	for i := range p.pf.Symbols {
		s := &p.pf.Symbols[i]
		if seen[s.DisplayName()] < 2 {
			continue
		}
		name, tag := s.DisplayName(), p.cfgs[i]
		if tag == "" && !used[name] {
			used[name] = true // the first plain one keeps its name
			continue
		}
		for n := 2; tag == "" || used[name+tag]; n++ {
			tag = "#" + strconv.Itoa(n)
		}
		used[name+tag] = true
		s.Container += "[" + tag + "]"
	}
}

// ParamCount is the number of parameters; self (&self, mut self, self: T)
// is the receiver and is not counted.
func ParamCount(list *sitter.Node) int {
	n := 0
	for i := uint(0); list != nil && i < list.NamedChildCount(); i++ {
		c := list.NamedChild(i)
		if c.Kind() != "parameter" && c.Kind() != "variadic_parameter" {
			continue
		}
		if pat := c.ChildByFieldName("pattern"); pat != nil && pat.Kind() == "self" {
			continue
		}
		n++
	}
	return n
}

// LiteralKinds are Rust's literal node kinds.
var LiteralKinds = map[string]bool{
	"string_literal": true, "raw_string_literal": true, "char_literal": true, "integer_literal": true,
	"float_literal": true, "boolean_literal": true,
}

var identKinds = map[string]bool{"identifier": true, "type_identifier": true, "field_identifier": true, "shorthand_field_identifier": true}

func (p *fileParser) tokens(n *sitter.Node, fb *fingerprint.Builder) {
	kind := n.Kind()
	switch {
	case sitterutil.IsComment(kind), kind == "attribute_item", kind == "inner_attribute_item":
		return
	case LiteralKinds[kind]:
		fb.Add(p.text(n), "LIT")
		return
	case n.ChildCount() == 0:
		if identKinds[kind] {
			fb.Add(p.text(n), "ID")
		} else {
			fb.Add(p.text(n), kind)
		}
		return
	}
	for i := uint(0); i < n.ChildCount(); i++ {
		p.tokens(n.Child(i), fb)
	}
}
