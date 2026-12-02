package rust

import (
	"slices"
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
	return f.Counts("rs:idents", func(f *rules.File) map[string]int { return names(f, f.Root()) })
}

// ---- unused imports ----

// importUses counts the names under n that can refer to an imported name:
// identifiers that do not follow :: (std::fs::read names std, not fs) and
// are not fields, inline format arguments included.
func importUses(f *rules.File, n *sitter.Node) map[string]int {
	out := map[string]int{}
	rules.Walk(n, func(c *sitter.Node) bool {
		if (c.Kind() == "identifier" || c.Kind() == "type_identifier") && !pathTail(c) {
			out[f.Text(c)]++
		}
		for _, name := range lrust.FormatNames(c, f.Source()) {
			out[name]++
		}
		return true
	})
	return out
}

// pathTail: an identifier after :: (a path's later segment, or one in a
// macro's tokens), which names something inside the path, not an import.
func pathTail(c *sitter.Node) bool {
	if prev := c.PrevSibling(); prev != nil && prev.Kind() == "::" {
		return true
	}
	p := c.Parent()
	if p == nil || p.Kind() != "scoped_identifier" && p.Kind() != "scoped_type_identifier" || p.ChildByFieldName("path") == nil {
		return false
	}
	nm := p.ChildByFieldName("name")
	return nm != nil && nm.StartByte() == c.StartByte()
}

func unusedImport(c *rules.Context) {
	w := workspace(c)
	for _, f := range c.Files {
		uses := importUses(f, f.Root())
		rules.Walk(f.Root(), func(n *sitter.Node) bool {
			if n.Kind() != "use_declaration" {
				return true
			}
			for _, t := range unusedTrees(w, f, n, uses) {
				c.At(f, n, symbol(f, n), "import:"+strings.Join(t.Path, "::"), "use of "+strings.Join(t.Path, "::")+" is never referenced: nothing in the file names "+importedName(t), "")
			}
			return false
		})
	}
}

// unusedTrees are the names a use declaration (not a re-export) imports and
// nothing else in the file uses; uses counts the file's uses.
func unusedTrees(w *lrust.Workspace, f *rules.File, n *sitter.Node, uses map[string]int) []lrust.UseTree {
	if lrust.Visible(n) {
		return nil
	}
	own := importUses(f, n)
	var out []lrust.UseTree
	for _, t := range lrust.UseTrees(n.ChildByFieldName("argument"), f.Source(), nil) {
		if name := importedName(t); name != "" && uses[name] <= own[name] && reportable(w, f, t, name) {
			out = append(out, t)
		}
	}
	return out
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
	if primitives[name] {
		return false // use std::str: a later `&str` may be the primitive type or the module
	}
	// the imported item's own name, not its alias, says what it may be: a
	// trait imported as `write` is still a trait
	if r := []rune(t.Path[len(t.Path)-1])[0]; unicode.IsLower(r) || r == '_' {
		return true
	}
	res, ok := w.Resolve(f.Path, t.Path)
	if !ok || res.File == "" || res.Item == "" || len(res.Rest) != 0 {
		return false
	}
	pf := w.Parsed(res.File)
	if pf == nil {
		return false
	}
	// the item itself, in its inline module: every declaration of that name
	// there must be a type that is not a trait (cfg variants or a name
	// declared twice leave it open, and a gate does not guess)
	kinds := map[string]bool{}
	for _, s := range pf.Symbols {
		if s.Name == res.Item && s.Container == res.ItemIn {
			kinds[s.Kind+" "+s.Signature] = true
		}
	}
	if len(kinds) != 1 {
		return false
	}
	for k := range kinds {
		return strings.HasPrefix(k, model.KindType+" ") && k != model.KindType+" trait"
	}
	return false
}

// ---- unused variables ----

func unusedVariable(c *rules.Context) {
	c.EachNode(false, []string{"function_item"}, func(f *rules.File, fn *sitter.Node) {
		body := fn.ChildByFieldName("body")
		if body == nil {
			return
		}
		used := names(f, body)
		for _, pat := range lets(body) {
			if name := f.Text(pat); !strings.HasPrefix(name, "_") && used[name] <= 1 {
				c.At(f, pat, symbol(f, pat), "var:"+name, "local variable "+name+" is bound and never used", "")
			}
		}
	})
}

// lets are the names `let name = ...` binds in a body, nested functions
// left out (they are checked on their own).
func lets(body *sitter.Node) []*sitter.Node {
	var out []*sitter.Node
	rules.Walk(body, func(n *sitter.Node) bool {
		if n.Kind() == "let_declaration" {
			if pat := n.ChildByFieldName("pattern"); pat != nil && pat.Kind() == "identifier" {
				out = append(out, pat)
			}
		}
		return n.Kind() != "function_item"
	})
	return out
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

// notCode are kinds after a terminator that are not run there, besides any
// *_item declaration: macro definitions, attributes (they belong to what
// follows) and empty statements.
var notCode = map[string]bool{"macro_definition": true, "attribute_item": true, "inner_attribute_item": true, "empty_statement": true}

func unreachable(c *rules.Context) {
	c.EachNode(false, []string{"block"}, func(f *rules.File, n *sitter.Node) {
		if term, next := afterTerminator(f, rules.Named(n)); next != nil {
			c.At(f, next, symbol(f, next), "after:"+rules.Norm(f.Text(term))+"|"+rules.Norm(f.Text(next)),
				"unreachable: `"+rules.Norm(f.Text(next))+"` follows `"+rules.Norm(f.Text(term))+"`", "")
		}
	})
}

// afterTerminator is a block's first terminating statement and the first
// statement after it that is code (nil when there is none).
func afterTerminator(f *rules.File, stmts []*sitter.Node) (*sitter.Node, *sitter.Node) {
	i := slices.IndexFunc(stmts, func(s *sitter.Node) bool { return terminator(f, s) })
	if i < 0 || attributed(stmts[i]) {
		return nil, nil
	}
	for _, next := range stmts[i+1:] {
		if !notCode[next.Kind()] && !strings.HasSuffix(next.Kind(), "_item") {
			if attributed(next) {
				return nil, nil // #[cfg] alternatives: only one of them is compiled
			}
			return stmts[i], next
		}
	}
	return nil, nil
}

// attributed: a statement carries an attribute (#[cfg(...)] in practice).
func attributed(s *sitter.Node) bool { return len(lrust.Attributes(s)) > 0 }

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
		p := lrust.AttrPath(a, f.Source())
		if !quietAttrs[p] || p == "cfg_attr" && !quietCfgAttr(f, a) {
			return false
		}
	}
	return true
}

// quietCfgAttr: every attribute a cfg_attr may apply is quiet; one that may
// export the function (cfg_attr(unix, unsafe(no_mangle))) makes it reachable
// without its name.
func quietCfgAttr(f *rules.File, a *sitter.Node) bool {
	parts := lrust.SplitTokens(lrust.AttrArguments(a))
	for _, attr := range parts[min(1, len(parts)):] {
		var name []string
		for _, tok := range attr {
			if tok.Kind() == "token_tree" {
				break
			}
			name = append(name, f.Text(tok))
		}
		if !quietAttrs[strings.Join(name, "")] {
			return false
		}
	}
	return true
}

func unusedPrivate(c *rules.Context) {
	total := c.SumCounts("rs:allIdents", fileIdents)
	for _, f := range c.Files {
		if f.Test() {
			continue
		}
		for _, fn := range fileFuncs(f) {
			if fn.vis != "" || fn.name == "main" || strings.HasPrefix(fn.name, "_") || total[fn.name] > 1 {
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
	total := c.SumCounts("rs:allIdents", fileIdents)
	w := workspace(c)
	for _, f := range c.Files {
		if f.Class != model.ClassSource {
			continue
		}
		m, reached := w.ModuleOf(f.Path)
		for _, fn := range fileFuncs(f) {
			if fn.vis == "" || fn.name == "main" || strings.HasPrefix(fn.name, "_") || total[fn.name] > 1 {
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
