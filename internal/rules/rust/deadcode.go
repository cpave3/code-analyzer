package rust

import (
	"strings"
	"unicode"

	sitter "github.com/tree-sitter/go-tree-sitter"

	lrust "github.com/cameron/code-evaluator/internal/lang/rust"
	"github.com/cameron/code-evaluator/internal/model"
	"github.com/cameron/code-evaluator/internal/rules"
)

var identKinds = map[string]bool{"identifier": true, "type_identifier": true, "field_identifier": true, "shorthand_field_identifier": true}

// names counts the identifiers under n by text, inline format arguments
// ("{name}") included.
func names(f *rules.File, n *sitter.Node) map[string]int {
	out := map[string]int{}
	rules.Walk(n, func(c *sitter.Node) bool {
		if identKinds[c.Kind()] {
			out[f.Text(c)]++
		}
		for _, name := range lrust.FormatNames(c, f.Source()) {
			out[name]++
		}
		return true
	})
	return out
}

// fileIdents counts a file's identifiers (cached by content).
func fileIdents(f *rules.File) map[string]int {
	return f.Memo("rs:idents", func() any { return names(f, f.Root()) }).(map[string]int)
}

// allIdents sums the identifiers of every Rust file in the run.
func allIdents(c *rules.Context) map[string]int {
	return c.Memo("rs:allIdents", func() any {
		out := map[string]int{}
		for _, f := range c.Files {
			for k, v := range fileIdents(f) {
				out[k] += v
			}
		}
		return out
	}).(map[string]int)
}

// ---- unused imports ----

// importUses counts the names under n that can refer to an imported name:
// identifiers that do not follow :: (std::fs::read names std, not fs) and
// are not fields, inline format arguments included.
func importUses(f *rules.File, n *sitter.Node) map[string]int {
	out := map[string]int{}
	rules.Walk(n, func(c *sitter.Node) bool {
		switch c.Kind() {
		case "identifier", "type_identifier":
			p := c.Parent()
			if prev := c.PrevSibling(); prev != nil && prev.Kind() == "::" {
				return true
			}
			if p != nil && (p.Kind() == "scoped_identifier" || p.Kind() == "scoped_type_identifier") && p.ChildByFieldName("path") != nil {
				if nm := p.ChildByFieldName("name"); nm != nil && nm.StartByte() == c.StartByte() {
					return true
				}
			}
			out[f.Text(c)]++
		}
		for _, name := range lrust.FormatNames(c, f.Source()) {
			out[name]++
		}
		return true
	})
	return out
}

func unusedImport(c *rules.Context) {
	w := workspace(c)
	for _, f := range c.Files {
		idents := importUses(f, f.Root())
		rules.Walk(f.Root(), func(n *sitter.Node) bool {
			if n.Kind() != "use_declaration" {
				return true
			}
			if lrust.Visible(n) {
				return false // a re-export
			}
			own := importUses(f, n)
			for _, t := range lrust.UseTrees(n.ChildByFieldName("argument"), f.Source(), nil) {
				name := importedName(t)
				if name == "" || idents[name] > own[name] || !reportable(w, f, t, name) {
					continue
				}
				at(c, f, n, "import:"+strings.Join(t.Path, "::"), "use of "+strings.Join(t.Path, "::")+" is never referenced: nothing in the file names "+name, "")
			}
			return false
		})
	}
}

// importedName is the name a use tree binds ("" for a glob or `as _`).
func importedName(t lrust.UseTree) string {
	if len(t.Path) == 0 || t.Alias == "_" {
		return ""
	}
	last := t.Path[len(t.Path)-1]
	switch {
	case t.Alias != "":
		return t.Alias
	case last == "*", last == "self", last == "super", last == "crate":
		return ""
	}
	return last
}

// reportable: a lower-case name (module, function, macro) can only be used
// by name; a capitalised one may be a trait imported for its methods, so it
// is reported only when it resolves to a workspace type that is not a trait.
func reportable(w *lrust.Workspace, f *rules.File, t lrust.UseTree, name string) bool {
	if r := []rune(name)[0]; unicode.IsLower(r) || r == '_' {
		return true
	}
	res, ok := w.Resolve(f.Path, t.Path)
	if !ok || res.File == "" || len(res.Rest) != 1 {
		return false
	}
	pf := w.Parsed(res.File)
	if pf == nil {
		return false
	}
	for _, s := range pf.Symbols {
		if s.Name == res.Rest[0] && s.Container == "" && s.Kind == model.KindType {
			return s.Signature != "trait"
		}
	}
	return false
}

// ---- unused variables ----

func unusedVariable(c *rules.Context) {
	for _, f := range c.Files {
		rules.Walk(f.Root(), func(fn *sitter.Node) bool {
			if fn.Kind() != "function_item" {
				return true
			}
			body := fn.ChildByFieldName("body")
			if body == nil {
				return false
			}
			used := names(f, body)
			rules.Walk(body, func(n *sitter.Node) bool {
				if n.Kind() == "function_item" {
					return false // checked on its own
				}
				if n.Kind() != "let_declaration" {
					return true
				}
				pat := n.ChildByFieldName("pattern")
				if pat == nil || pat.Kind() != "identifier" {
					return true
				}
				name := f.Text(pat)
				if !strings.HasPrefix(name, "_") && used[name] <= 1 {
					at(c, f, pat, "var:"+name, "local variable "+name+" is bound and never used", "")
				}
				return true
			})
			return true
		})
	}
}

// ---- unreachable code ----

var terminatorMacros = map[string]bool{"panic": true, "unreachable": true, "todo": true, "unimplemented": true}

// terminator reports a statement after which nothing in its block runs.
func terminator(f *rules.File, s *sitter.Node) bool {
	switch e := statement(s); e.Kind() {
	case "return_expression", "break_expression", "continue_expression":
		return true
	case "macro_invocation":
		p := macroPath(f, e)
		return terminatorMacros[macroName(f, e)] && (!strings.Contains(p, "::") || strings.HasPrefix(p, "std::") || strings.HasPrefix(p, "core::"))
	}
	return false
}

// reachable kinds that can follow a terminator without being code.
func notCode(n *sitter.Node) bool {
	k := n.Kind()
	return strings.HasSuffix(k, "_item") || k == "macro_definition" || k == "attribute_item" || k == "empty_statement" || k == "inner_attribute_item"
}

func unreachable(c *rules.Context) {
	for _, f := range c.Files {
		rules.Walk(f.Root(), func(n *sitter.Node) bool {
			if n.Kind() != "block" {
				return true
			}
			stmts := rules.Named(n)
			for i, s := range stmts {
				if !terminator(f, s) {
					continue
				}
				for _, next := range stmts[i+1:] {
					if notCode(next) {
						continue
					}
					at(c, f, next, "after:"+rules.Norm(f.Text(s))+"|"+rules.Norm(f.Text(next)),
						"unreachable: `"+rules.Norm(f.Text(next))+"` follows `"+rules.Norm(f.Text(s))+"`", "")
					break
				}
				break
			}
			return true
		})
	}
}

// ---- unused functions ----

// quietAttrs are attributes that do not make a function reachable another
// way (unlike #[no_mangle], #[export_name], framework macros).
var quietAttrs = map[string]bool{"doc": true, "inline": true, "cold": true, "must_use": true, "track_caller": true,
	"allow": true, "expect": true, "warn": true, "deny": true, "cfg": true, "cfg_attr": true, "rustfmt::skip": true}

type function struct {
	name, sym, vis string
	line           int
	method         bool
}

// fileFuncs are a file's free functions and inherent methods outside test
// code and traits, with only quiet attributes (cached by content).
func fileFuncs(f *rules.File) []function {
	return f.Memo("rs:funcs", func() any {
		var out []function
		rules.Walk(f.Root(), func(n *sitter.Node) bool {
			switch n.Kind() {
			case "trait_item":
				return false
			case "impl_item":
				return n.ChildByFieldName("trait") == nil
			case "function_item":
			default:
				return true
			}
			if lrust.InTest(n, f.Source()) || !quiet(f, n) {
				return false
			}
			vis := ""
			for i := uint(0); i < n.NamedChildCount(); i++ {
				if v := n.NamedChild(i); v.Kind() == "visibility_modifier" {
					vis = strings.Join(strings.Fields(f.Text(v)), "")
				}
			}
			method := rules.Ancestor(n, "impl_item") != nil && rules.Ancestor(n, "function_item") == nil
			out = append(out, function{name: f.Text(n.ChildByFieldName("name")), sym: symbol(f, n), vis: vis, line: rules.Line(n), method: method})
			return false
		})
		return out
	}).([]function)
}

func quiet(f *rules.File, n *sitter.Node) bool {
	for _, a := range lrust.Attributes(n) {
		if !quietAttrs[lrust.AttrPath(a, f.Source())] {
			return false
		}
	}
	return true
}

func unusedPrivate(c *rules.Context) {
	total := allIdents(c)
	for _, f := range c.Files {
		if f.Test() {
			continue
		}
		for _, fn := range fileFuncs(f) {
			if fn.vis != "" || fn.name == "main" || total[fn.name] > 1 {
				continue
			}
			what := "private function"
			if fn.method {
				what = "private method"
			}
			c.Report(rules.Finding{File: f.Path, Line: fn.line, Symbol: fn.sym, Key: "fn:" + fn.sym,
				Message: what + " " + fn.sym + " is never referenced (name-based, across the repository's Rust)"})
		}
	}
}

func unusedExport(c *rules.Context) {
	total := allIdents(c)
	w := workspace(c)
	for _, f := range c.Files {
		if f.Class != model.ClassSource {
			continue
		}
		m, reached := w.ModuleOf(f.Path)
		for _, fn := range fileFuncs(f) {
			if fn.vis == "" || fn.name == "main" || total[fn.name] > 1 {
				continue
			}
			if fn.vis == "pub" && (!reached || m.Crate.Kind == "lib") {
				continue // library surface, or a file no target reaches
			}
			c.Report(rules.Finding{File: f.Path, Line: fn.line, Symbol: fn.sym, Key: "export:" + fn.sym,
				Message: fn.vis + " function " + fn.sym + " is not referenced anywhere else in the repository (name-based)"})
		}
	}
}
