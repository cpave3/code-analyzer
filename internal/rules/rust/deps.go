package rust

import (
	"regexp"
	"slices"
	"strings"
	"unicode"

	sitter "github.com/tree-sitter/go-tree-sitter"

	lrust "github.com/cameron/code-evaluator/internal/lang/rust"
	"github.com/cameron/code-evaluator/internal/model"
	"github.com/cameron/code-evaluator/internal/rules"
)

// workspace is the snapshot's Cargo workspace, built once per run from the
// files' parse results.
func workspace(c *rules.Context) *lrust.Workspace {
	return c.Memo("rs:workspace", func() any {
		parsed := map[string]*model.ParsedFile{}
		for _, f := range c.Files {
			parsed[f.Path] = f.Parsed
		}
		return lrust.LoadWorkspace(c.AllPaths, c.ReadFile, func(p string) *model.ParsedFile { return parsed[p] })
	}).(*lrust.Workspace)
}

// ---- unresolved modules and paths ----

func unresolvedImport(c *rules.Context) {
	w := workspace(c)
	missingMods(c, w)
	for _, f := range c.Files {
		if f.Parsed == nil {
			continue
		}
		for _, imp := range f.Parsed.Imports {
			if segs := anchoredUse(imp); segs != nil {
				if missing := missingName(w, c.ReadFile, f.Path, imp); missing != "" {
					c.Report(rules.Finding{File: f.Path, Line: imp.Line, Key: "use:" + imp.Path,
						Message: "use " + imp.Path + " does not resolve: " + missing})
				}
			}
		}
	}
}

// missingMods reports the mod declarations of checked files that have no
// file, cfg-gated ones left out.
func missingMods(c *rules.Context, w *lrust.Workspace) {
	checked := map[string]bool{}
	for _, f := range c.Files {
		checked[f.Path] = true
	}
	for _, m := range w.Missing {
		if !m.Cfg && checked[m.File] {
			c.Report(rules.Finding{File: m.File, Line: m.Line, Key: "mod:" + m.Name,
				Message: "`mod " + m.Name + ";` has no file: none of " + strings.Join(m.Tried, ", ") + " is in the snapshot"})
		}
	}
}

// anchoredUse is a use import's path when it starts at crate, self or super.
func anchoredUse(imp model.Import) []string {
	kind, _, _ := strings.Cut(imp.Name, " as ")
	segs := strings.Split(imp.Path, "::")
	isUse := kind == "use" || strings.HasPrefix(kind, "pub") && strings.HasSuffix(kind, " use")
	if !isUse || segs[0] != "crate" && segs[0] != "self" && segs[0] != "super" {
		return nil
	}
	return segs
}

// missingName explains why a crate::, self:: or super:: use path names
// nothing: the module it reaches has no child module, item or word of the
// next name. "" when it may resolve (or cannot be judged: a glob import, a
// file no target reaches).
func missingName(w *lrust.Workspace, read func(string) ([]byte, error), from string, imp model.Import) string {
	res, ok := w.Resolve(from, strings.Split(imp.Path, "::"))
	if !ok || res.File == "" || res.Item != "" || len(res.Rest) == 0 || res.Rest[0] == "*" || res.Rest[0] == "self" {
		return ""
	}
	if pf := w.Parsed(res.File); pf == nil || slices.ContainsFunc(pf.Imports, func(imp model.Import) bool { return strings.HasSuffix(imp.Path, "::*") }) {
		return "" // a glob import may bring the name in
	}
	src, err := read(res.File)
	if err != nil {
		return ""
	}
	if res.File == from { // the use declaration itself names it
		lines := strings.Split(string(src), "\n")
		if imp.Line-1 < len(lines) {
			lines[imp.Line-1] = ""
		}
		src = []byte(strings.Join(lines, "\n"))
	}
	name := res.Rest[0]
	if regexp.MustCompile(`\b` + regexp.QuoteMeta(name) + `\b`).Match(src) {
		return ""
	}
	return res.File + " has no module or item named " + name
}

// ---- dependencies ----

var primitives = map[string]bool{"u8": true, "u16": true, "u32": true, "u64": true, "u128": true, "usize": true, "i8": true, "i16": true,
	"i32": true, "i64": true, "i128": true, "isize": true, "f32": true, "f64": true, "bool": true, "char": true, "str": true}

// localNames are the names a file declares or imports, which a path may
// start with: modules, items, use bindings, extern crate aliases, generic
// parameters. glob is set when production code has a glob import.
func localNames(f *rules.File) (out map[string]bool, glob bool) {
	out = map[string]bool{}
	rules.Walk(f.Root(), func(n *sitter.Node) bool {
		switch n.Kind() {
		case "use_declaration":
			glob = useNames(f, n, out) || glob
			return false
		case "extern_crate_declaration":
			out[f.Text(n.ChildByFieldName("alias"))] = true
		}
		if lrust.DeclName(n) {
			out[f.Text(n)] = true
		}
		return true
	})
	return out, glob
}

// useNames adds the names a use declaration binds and reports whether it is
// a glob import outside test code.
func useNames(f *rules.File, n *sitter.Node, out map[string]bool) bool {
	glob := false
	for _, t := range lrust.UseTrees(n.ChildByFieldName("argument"), f.Source(), nil) {
		if len(t.Path) > 1 || t.Alias != "" {
			out[importedName(t)] = true // `use some_crate;` binds the crate's own name, still a crate
		}
		glob = glob || len(t.Path) > 0 && t.Path[len(t.Path)-1] == "*"
	}
	return glob && !lrust.InTest(n, f.Source())
}

// allowed are the crate names a node of a file may use: the governing
// manifest's dependencies (dev-dependencies in test code, tests, benches and
// examples; only build-dependencies in a build script) and its own library.
func allowed(w *lrust.Workspace, m *lrust.Manifest, f *rules.File, test bool) map[string]bool {
	out := map[string]bool{strings.ReplaceAll(m.Package, "-", "_"): true}
	if m.Lib != nil && m.Lib.Name != "" {
		out[m.Lib.Name] = true
	}
	mod, _ := w.ModuleOf(f.Path)
	build := mod.Crate != nil && mod.Crate.Kind == "build"
	devTarget := mod.Crate != nil && (mod.Crate.Kind == "example" || mod.Crate.Kind == "bench" || mod.Crate.Kind == "test")
	for _, d := range m.Deps {
		switch {
		case build && d.Kind == "build",
			!build && d.Kind == "normal",
			!build && d.Kind == "dev" && (test || devTarget || f.Test()):
			out[d.CrateName()] = true
		}
	}
	return out
}

// pathHead is a use or code path's first name and where it is.
type pathHead struct {
	name string
	node *sitter.Node
	use  bool
}

// heads are a file's path heads that may name a crate: every use
// declaration's, and lower-case ones of paths in code.
func heads(f *rules.File) []pathHead {
	var out []pathHead
	rules.Walk(f.Root(), func(n *sitter.Node) bool {
		switch n.Kind() {
		case "use_declaration":
			for _, t := range lrust.UseTrees(n.ChildByFieldName("argument"), f.Source(), nil) {
				if len(t.Path) > 0 && t.Path[0] != "*" {
					out = append(out, pathHead{t.Path[0], n, true}) // `use some_crate;` names a crate too
				}
			}
			return false
		case "scoped_identifier", "scoped_type_identifier":
			if segs := lrust.Segments(n, f.Source()); len(segs) > 1 && segs[0] != "" && unicode.IsLower([]rune(segs[0])[0]) {
				out = append(out, pathHead{segs[0], n, false})
			}
			return false
		case "attribute_item", "inner_attribute_item", "macro_definition":
			return false
		}
		return true
	})
	return out
}

func undeclaredDependency(c *rules.Context) {
	w := workspace(c)
	for _, f := range c.Files {
		m := w.ManifestOf(f.Path)
		if m == nil {
			continue
		}
		local, glob := scope(w, m, f)
		seen := map[string]bool{}
		for _, h := range heads(f) {
			if seen[h.name] || known(h.name, local) || !h.use && glob || allowed(w, m, f, lrust.InTest(h.node, f.Source()))[h.name] {
				continue // a glob import may have brought a code path's name in
			}
			seen[h.name] = true
			c.Report(rules.Finding{File: f.Path, Line: rules.Line(h.node), Symbol: symbol(f, h.node), Key: "crate:" + h.name,
				Message: "`" + h.name + "` is used as a crate but " + m.Path + " declares no dependency named " + h.name + " for this code"})
		}
	}
}

// scope are the names a path in the file may start with besides crates: its
// local names, and in an edition 2015 package the crate root's modules (use
// paths there are crate-relative).
func scope(w *lrust.Workspace, m *lrust.Manifest, f *rules.File) (map[string]bool, bool) {
	local, glob := localNames(f)
	if mod, ok := w.ModuleOf(f.Path); ok && (m.Edition == "" || m.Edition == "2015") {
		for name := range w.Children(mod.Crate.Root) {
			local[name] = true
		}
	}
	return local, glob
}

// known: a name that is not a crate of the manifest's: local, std and its
// siblings, a primitive type or a path keyword.
func known(name string, local map[string]bool) bool {
	return local[name] || lrust.Builtin[name] || primitives[name] || pathKeyword[name]
}

var pathKeyword = map[string]bool{"crate": true, "self": true, "super": true, "Self": true, "$crate": true}

func unusedDependency(c *rules.Context) {
	w := workspace(c)
	governed := map[*lrust.Manifest][]*rules.File{}
	for _, f := range c.Files {
		if m := w.ManifestOf(f.Path); m != nil {
			governed[m] = append(governed[m], f)
		}
	}
	for _, m := range w.Manifests {
		for _, d := range unusedDeps(m, governed[m]) {
			c.Report(rules.Finding{File: m.Path, Line: d.Line, Key: "dep:" + d.Kind + ":" + d.Key,
				Message: d.Key + " (" + d.Kind + " dependency) is declared but no Rust file of package " + m.Package + " names " + d.CrateName()})
		}
	}
}

// unusedDeps are a manifest's normal and build dependencies no file it
// governs names. A manifest that governs no checked file says nothing; a
// -sys crate is linked for its native library and often never named; a
// dev-dependency may be used only by doctests and examples a published
// crate leaves out.
func unusedDeps(m *lrust.Manifest, files []*rules.File) []lrust.Dep {
	var out []lrust.Dep
	for _, d := range m.Deps {
		sys := strings.HasSuffix(d.Key, "-sys") || strings.HasSuffix(d.Key, "_sys")
		if len(files) > 0 && !sys && d.Kind != "dev" && !slices.ContainsFunc(files, func(f *rules.File) bool { return fileIdents(f)[d.CrateName()] > 0 }) {
			out = append(out, d)
		}
	}
	return out
}
