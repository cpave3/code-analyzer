package judgement

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/change"
	"github.com/cameron/code-evaluator/internal/config"
	"github.com/cameron/code-evaluator/internal/lang/sitterutil"
	"github.com/cameron/code-evaluator/internal/model"
	"github.com/cameron/code-evaluator/internal/rules"
)

const islandCaveat = "References are matched by name: the same name in older code, even in a string or comment, hides an island, so one can be missed but not made up; " +
	"code reached only from files CodeEval does not parse (JavaScript, templates, configuration) or by a framework convention it does not know looks unwired"

// changeIslands finds groups of new production functions and types that refer
// to each other while no code that existed before the change refers to any of
// them: a call added to an existing file wires them in, a call from other new
// code does not. Entry points and library surface are wired by definition (see
// entryPoint), and so is what they refer to. A single new symbol that nothing
// uses is the dead-code rules' to report.
func changeIslands(r *run, _ config.Judgement) []found {
	is := newIslands(r)
	if len(is.nodes) < 2 {
		return nil
	}
	is.scan()
	groups := is.groups()
	if len(groups) > 0 {
		is.confirm(groups)
		groups = is.groups()
	}
	var out []found
	for _, g := range groups {
		if f, ok := is.found(g); ok {
			out = append(out, f)
		}
	}
	return out
}

// node is a new function or type, with its methods; a root is one that code
// this change cannot see may reach (an entry point, library surface, a method
// of an existing type).
type node struct {
	sym   *model.Symbol
	root  bool
	wired bool
	refs  map[string]bool // names its code uses
}

// span is a new symbol's lines and the node its code belongs to.
type span struct {
	sym *model.Symbol
	n   *node
}

type islands struct {
	r      *run
	nodes  []*node
	byName map[string][]*node // language and name → nodes
	spans  map[string][]span  // file → new symbols in it
	wired  map[string]bool    // language and name used outside new code
	entry  map[string]bool    // TypeScript package entry files, read on first need
}

func key(language, name string) string { return language + "\x00" + name }

func newIslands(r *run) *islands {
	is := &islands{r: r, byName: map[string][]*node{}, spans: map[string][]span{}, wired: map[string]bool{}}
	var methods []*model.Symbol
	for _, sc := range r.in.Change.Symbols {
		t := sc.Target
		if sc.Status != change.SymAdded || r.in.Renamed[t.Key] != nil || !is.production(t.File) {
			continue
		}
		if t.Kind == model.KindMethod {
			methods = append(methods, t)
			continue
		}
		is.add(&node{sym: t, root: is.entryPoint(t)}, t)
	}
	for _, m := range methods {
		n := is.container(m)
		if n == nil {
			n = &node{sym: m, root: true} // a new method of an existing type
		}
		is.spans[m.File] = append(is.spans[m.File], span{m, n})
	}
	return is
}

func (is *islands) add(n *node, s *model.Symbol) {
	n.refs = map[string]bool{}
	is.nodes = append(is.nodes, n)
	k := key(is.language(s.File), s.Name)
	is.byName[k] = append(is.byName[k], n)
	is.spans[s.File] = append(is.spans[s.File], span{s, n})
}

func (is *islands) language(file string) string { return is.r.in.Target.Files[file].Language }

// production: a source file of a language with a grammar.
func (is *islands) production(file string) bool {
	f := is.r.in.Target.Files[file]
	return f != nil && f.Class == model.ClassSource && grammars[f.Language] != nil
}

// container is the new type a new method belongs to.
func (is *islands) container(m *model.Symbol) *node {
	g := grammars[is.language(m.File)]
	for _, n := range is.byName[key(g.id, m.Container)] {
		if n.sym.Kind == model.KindType && g.samePlace(n.sym, m) {
			return n
		}
	}
	return nil
}

// scan reads what production code refers to: the names a file without new
// symbols uses (its parse result), and in a file with new symbols what each
// one uses and what the code around them uses.
func (is *islands) scan() {
	snap := is.r.in.Target
	for _, p := range snap.Paths {
		f := snap.Files[p]
		if !f.Supported() || grammars[f.Language] == nil || f.Class != model.ClassSource && f.Class != model.ClassGenerated {
			continue
		}
		if spans := is.spans[p]; len(spans) > 0 {
			is.walk(p, spans)
			continue
		}
		for name := range f.Parsed.Refs {
			is.wired[key(f.Language, name[strings.LastIndex(name, ".")+1:])] = true
		}
	}
}

// walk attributes each name a file uses to the innermost new symbol around
// it, or to the code that is not new.
func (is *islands) walk(p string, spans []span) {
	file := is.r.file(is.r.in.Target, p)
	if file == nil {
		return
	}
	g := file.g
	sitterutil.Walk(file.tree.RootNode(), func(n *sitter.Node) bool {
		switch {
		case g.opaque[n.Kind()], g.testCode != nil && g.testCode(n, file.src):
			return false
		case n.Kind() == "export_statement":
			defaultExport(n, file.src, spans)
		case g.names[n.Kind()] && !g.declaredName(n):
			name := n.Utf8Text(file.src)
			if sp := innermost(spans, sitterutil.Line(n)); sp != nil && !sp.n.root {
				sp.n.refs[name] = true
			} else {
				is.wired[key(g.id, name)] = true
			}
		}
		return true
	})
}

// defaultExport makes a file's default export a root: frameworks load it by
// the file's path.
func defaultExport(n *sitter.Node, src []byte, spans []span) {
	decl := n.ChildByFieldName("declaration")
	if decl == nil || !rules.HasChild(n, "default") {
		return
	}
	if name := decl.ChildByFieldName("name"); name != nil {
		for _, sp := range spans {
			if sp.sym.Name == name.Utf8Text(src) {
				sp.n.root = true
			}
		}
	}
}

// declaredName: n is the name a declaration declares, not a use of it. Only
// declaration kinds count: a JSX tag, a generic or qualified type and an
// import specifier also hold a name field, and that name is a use.
func (g *grammar) declaredName(n *sitter.Node) bool {
	p := n.Parent()
	if p == nil || !g.declares[p.Kind()] {
		return false
	}
	name := p.ChildByFieldName("name")
	return name != nil && name.StartByte() == n.StartByte() && name.EndByte() == n.EndByte()
}

func innermost(spans []span, line int) *span {
	var best *span
	for i, sp := range spans {
		if sp.sym.StartLine <= line && line <= sp.sym.EndLine && (best == nil || sp.sym.EndLine-sp.sym.StartLine < best.sym.EndLine-best.sym.StartLine) {
			best = &spans[i]
		}
	}
	return best
}

// groups are the sets of two or more new symbols, joined by references, that
// nothing wired reaches.
func (is *islands) groups() [][]*node {
	is.spread()
	var out [][]*node
	seen := map[*node]bool{}
	for _, n := range is.nodes {
		if seen[n] || n.wired || n.root {
			continue
		}
		g := is.component(n, seen)
		if len(g) > 1 {
			out = append(out, g)
		}
	}
	return out
}

// spread wires every node whose name is used outside new code, and what wired
// nodes and roots use.
func (is *islands) spread() {
	for changed := true; changed; {
		changed = false
		for _, n := range is.nodes {
			if !n.wired && is.wired[key(is.language(n.sym.File), n.sym.Name)] {
				n.wired, changed = true, true
				is.wireRefs(n)
			}
		}
	}
}

func (is *islands) wireRefs(n *node) {
	for name := range n.refs {
		is.wired[key(is.language(n.sym.File), name)] = true
	}
}

// component is the unwired nodes n is joined to by references either way.
func (is *islands) component(n *node, seen map[*node]bool) []*node {
	seen[n] = true
	out := []*node{n}
	for i := 0; i < len(out); i++ {
		for _, m := range is.nodes {
			if !seen[m] && !m.wired && !m.root && is.joined(out[i], m) {
				seen[m] = true
				out = append(out, m)
			}
		}
	}
	slices.SortFunc(out, func(a, b *node) int {
		return cmp.Or(strings.Compare(a.sym.File, b.sym.File), cmp.Compare(a.sym.StartLine, b.sym.StartLine))
	})
	return out
}

func (is *islands) joined(a, b *node) bool {
	return is.language(a.sym.File) == is.language(b.sym.File) && (a.refs[b.sym.Name] || b.refs[a.sym.Name])
}

// confirm looks for the islands' names as words in the text of code that is
// not new, strings and comments included, so a use the parse results do not
// record (reflection by name, a template literal) wires them.
func (is *islands) confirm(groups [][]*node) {
	names := map[string][]string{} // language → names
	for _, g := range groups {
		for _, n := range g {
			l := is.language(n.sym.File)
			names[l] = append(names[l], regexp.QuoteMeta(n.sym.Name))
		}
	}
	words := map[string]*regexp.Regexp{}
	for l, ns := range names {
		words[l] = regexp.MustCompile(`\b(?:` + strings.Join(ns, "|") + `)\b`)
	}
	snap := is.r.in.Target
	for _, p := range snap.Paths {
		f := snap.Files[p]
		if words[f.Language] == nil || f.Class != model.ClassSource && f.Class != model.ClassGenerated {
			continue
		}
		for _, w := range words[f.Language].FindAllString(is.oldText(p), -1) {
			is.wired[key(f.Language, w)] = true
		}
	}
}

// oldText is a file's text without the lines of new symbols that are not
// roots, doc comments included.
func (is *islands) oldText(p string) string {
	src, err := is.r.in.Target.Content(p)
	if err != nil {
		return ""
	}
	lines := strings.Split(string(src), "\n")
	for _, sp := range is.spans[p] {
		from := sp.sym.StartLine
		for from > 1 && isComment(lines[from-2]) {
			from--
		}
		for l := from; l <= sp.sym.EndLine && l <= len(lines) && !sp.n.root; l++ {
			lines[l-1] = ""
		}
	}
	is.blankTests(p, lines)
	return strings.Join(lines, "\n")
}

// blankTests blanks the lines of a file's test code, for a grammar that
// marks test code inside source files: a name that only tests use does not
// wire a symbol.
func (is *islands) blankTests(p string, lines []string) {
	g := grammars[is.language(p)]
	if g == nil || g.testCode == nil {
		return
	}
	file := is.r.file(is.r.in.Target, p)
	if file == nil {
		return
	}
	sitterutil.Walk(file.tree.RootNode(), func(n *sitter.Node) bool {
		if !g.testCode(n, file.src) {
			return true
		}
		for l := sitterutil.Line(n); l <= sitterutil.EndLine(n) && l <= len(lines); l++ {
			lines[l-1] = ""
		}
		return false
	})
}

func isComment(line string) bool {
	t := strings.TrimSpace(line)
	return strings.HasPrefix(t, "//") || strings.HasPrefix(t, "/*") || strings.HasPrefix(t, "*")
}

// found is the item for an island, anchored at its first member in scope.
func (is *islands) found(g []*node) (found, bool) {
	var members []*callable
	var ps []Place
	for _, n := range g {
		s := n.sym
		if c := (&callable{sym: s, file: is.r.file(is.r.in.Target, s.File)}); c.file != nil {
			members = append(members, c)
		}
		ps = append(ps, Place{File: s.File, Symbol: s.DisplayName(), StartLine: s.StartLine, EndLine: s.EndLine})
	}
	at := slices.IndexFunc(members, func(c *callable) bool { return is.r.in.InScope == nil || is.r.in.InScope(c.sym.File) })
	if at < 0 || len(members) != len(g) {
		return found{}, false
	}
	return found{c: members[at], members: slices.Delete(slices.Clone(members), at, at+1), caveat: islandCaveat,
		related: slices.Delete(slices.Clone(ps), at, at+1),
		detail:  fmt.Sprintf("%d new symbols refer to each other, and no code that existed before this change refers to any of them: %s", len(g), places(ps))}, true
}

var (
	configFile = regexp.MustCompile(`\.config\.[cm]?[jt]sx?$`)
	routeFile  = regexp.MustCompile(`^(page|layout|route|middleware|template|loading|error|not-found)\.[cm]?[jt]sx?$`)
)

// entryPoint: code that may be reached without a reference this change can
// see. Go: main and init, and exported symbols outside internal/ (library
// surface). TypeScript: exported symbols of a package entry file (package.json
// main, module, types, bin, exports), of a Next.js-style route file (page,
// layout, route, middleware, template, loading, error, not-found) or of a file
// under pages/, and every symbol of a *.config.* file. Default exports are
// found by the walk.
func (is *islands) entryPoint(s *model.Symbol) bool {
	if g := grammars[is.language(s.File)]; g != nil && g.entry != nil {
		return g.entry(is.r, s)
	}
	if is.language(s.File) == goGrammar.id {
		return s.Name == "main" || s.Name == "init" || s.Exported && !underInternal(s.File)
	}
	if configFile.MatchString(path.Base(s.File)) {
		return true
	}
	return s.Exported && (is.entries()[s.File] || conventional(s.File))
}

// conventional: a framework loads the file by its path (route files, pages/).
func conventional(p string) bool {
	return routeFile.MatchString(path.Base(p)) || strings.HasPrefix(p, "pages/") || strings.Contains(p, "/pages/")
}

func underInternal(p string) bool {
	return strings.HasPrefix(p, "internal/") || strings.Contains(p, "/internal/")
}

// entries are the source files package.json files name as their entry
// points, read on first need. A JavaScript path also names the TypeScript
// file beside it; a path into built output (dist/) names no source.
func (is *islands) entries() map[string]bool {
	if is.entry != nil {
		return is.entry
	}
	is.entry = map[string]bool{}
	snap := is.r.in.Target
	for _, p := range snap.Paths {
		if path.Base(p) != "package.json" || strings.Contains(p, "node_modules/") {
			continue
		}
		var pj map[string]any
		if data, err := snap.Content(p); err == nil && json.Unmarshal(data, &pj) == nil {
			for _, src := range packageEntries(path.Dir(p), pj) {
				is.entry[src] = true
			}
		}
	}
	return is.entry
}

// packageEntries are the source files a package.json in dir names.
func packageEntries(dir string, pj map[string]any) []string {
	var out []string
	for _, field := range []string{"main", "module", "types", "typings", "bin", "exports"} {
		for _, v := range stringsIn(pj[field]) {
			out = append(out, sourcesOf(path.Join(dir, v))...)
		}
	}
	return out
}

// stringsIn collects the strings in a JSON value.
func stringsIn(v any) []string {
	switch x := v.(type) {
	case string:
		return []string{x}
	case []any:
		var out []string
		for _, e := range x {
			out = append(out, stringsIn(e)...)
		}
		return out
	case map[string]any:
		var out []string
		for _, k := range slices.Sorted(maps.Keys(x)) {
			out = append(out, stringsIn(x[k])...)
		}
		return out
	}
	return nil
}

// sourcesOf are the TypeScript files an entry path may name.
func sourcesOf(p string) []string {
	ext := path.Ext(p)
	stem := strings.TrimSuffix(p, ext)
	switch ext {
	case ".js", ".mjs", ".cjs", ".jsx":
		return []string{p, stem + ".ts", stem + ".tsx", stem + ".mts", stem + ".cts"}
	case "":
		return []string{p + ".ts", p + ".tsx", p + "/index.ts", p + "/index.tsx"}
	}
	return []string{p}
}
