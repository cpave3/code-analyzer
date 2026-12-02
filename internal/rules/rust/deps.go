package rust

import (
	"regexp"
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
	checked := map[string]*rules.File{}
	for _, f := range c.Files {
		checked[f.Path] = f
	}
	for _, m := range w.Missing {
		if m.Cfg || checked[m.File] == nil {
			continue
		}
		c.Report(rules.Finding{File: m.File, Line: m.Line, Key: "mod:" + m.Name,
			Message: "`mod " + m.Name + ";` has no file: none of " + strings.Join(m.Tried, ", ") + " is in the snapshot"})
	}
	for _, f := range c.Files {
		if f.Parsed == nil {
			continue
		}
		for _, imp := range f.Parsed.Imports {
			if imp.Name != "use" && !strings.HasPrefix(imp.Name, "use as") && !strings.HasPrefix(imp.Name, "pub use") {
				continue
			}
			segs := strings.Split(imp.Path, "::")
			if segs[0] != "crate" && segs[0] != "self" && segs[0] != "super" {
				continue
			}
			if missing := missingName(w, c, segs, f.Path, imp.Line); missing != "" {
				c.Report(rules.Finding{File: f.Path, Line: imp.Line, Key: "use:" + imp.Path,
					Message: "use " + imp.Path + " does not resolve: " + missing})
			}
		}
	}
}

// missingName explains why a crate::, self:: or super:: path names nothing:
// the module it reaches has no child module, item or word of the next name.
// "" when it may resolve (or cannot be judged: a glob re-export, a file no
// target reaches).
func missingName(w *lrust.Workspace, c *rules.Context, segs []string, from string, line int) string {
	res, ok := w.Resolve(from, segs)
	if !ok || res.File == "" || len(res.Rest) == 0 || res.Rest[0] == "*" || res.Rest[0] == "self" {
		return ""
	}
	pf := w.Parsed(res.File)
	if pf == nil {
		return ""
	}
	for _, imp := range pf.Imports {
		if strings.HasSuffix(imp.Path, "::*") {
			return "" // a glob may bring the name in
		}
	}
	src, err := c.ReadFile(res.File)
	if err != nil {
		return ""
	}
	if res.File == from { // the use declaration itself names it
		lines := strings.Split(string(src), "\n")
		if line-1 < len(lines) {
			lines[line-1] = ""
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
// start with: modules, items, use bindings, extern crate aliases.
func localNames(f *rules.File) (map[string]bool, bool) {
	out := map[string]bool{}
	glob := false
	rules.Walk(f.Root(), func(n *sitter.Node) bool {
		switch n.Kind() {
		case "use_declaration":
			for _, t := range lrust.UseTrees(n.ChildByFieldName("argument"), f.Source(), nil) {
				if name := importedName(t); name != "" {
					out[name] = true
				}
				if len(t.Path) > 0 && t.Path[len(t.Path)-1] == "*" && !lrust.InTest(n, f.Source()) {
					glob = true
				}
			}
			return false
		case "extern_crate_declaration":
			out[f.Text(n.ChildByFieldName("name"))] = true
			if a := n.ChildByFieldName("alias"); a != nil {
				out[f.Text(a)] = true
			}
		case "type_parameter", "const_parameter":
			out[f.Text(n.ChildByFieldName("name"))] = true
		}
		if lrust.DeclName(n) {
			out[f.Text(n)] = true
		}
		return true
	})
	return out, glob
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
				if len(t.Path) > 1 || len(t.Path) == 1 && t.Alias != "" {
					out = append(out, pathHead{t.Path[0], n, true})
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
		local, glob := localNames(f)
		if m.Edition == "" || m.Edition == "2015" {
			mod, ok := w.ModuleOf(f.Path)
			if ok {
				for name := range w.Children(mod.Crate.Root) {
					local[name] = true // 2015: use paths are crate-relative
				}
			}
		}
		seen := map[string]bool{}
		for _, h := range heads(f) {
			switch {
			case seen[h.name], local[h.name], lrust.Builtin[h.name], primitives[h.name], pathKeyword[h.name]:
				continue
			case !h.use && glob:
				continue // a glob import may have brought the name in
			}
			if allowed(w, m, f, lrust.InTest(h.node, f.Source()))[h.name] {
				continue
			}
			seen[h.name] = true
			c.Report(rules.Finding{File: f.Path, Line: rules.Line(h.node), Symbol: symbol(f, h.node), Key: "crate:" + h.name,
				Message: "`" + h.name + "` is used as a crate but " + m.Path + " declares no dependency named " + h.name + " for this code"})
		}
	}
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
		files := governed[m]
		if len(files) == 0 {
			continue // a manifest that governs no checked file says nothing
		}
		for _, d := range m.Deps {
			if strings.HasSuffix(d.Key, "-sys") || strings.HasSuffix(d.Key, "_sys") {
				continue // linked for its native library, often never named
			}
			used := false
			for _, f := range files {
				if fileIdents(f)[d.CrateName()] > 0 {
					used = true
					break
				}
			}
			if !used {
				c.Report(rules.Finding{File: m.Path, Line: d.Line, Key: "dep:" + d.Kind + ":" + d.Key,
					Message: d.Key + " (" + d.Kind + " dependency) is declared but no Rust file of package " + m.Package + " names " + d.CrateName()})
			}
		}
	}
}
