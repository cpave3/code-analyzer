package judgement

import (
	"fmt"
	"slices"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/config"
	"github.com/cameron/code-evaluator/internal/lang/sitterutil"
	"github.com/cameron/code-evaluator/internal/model"
	"github.com/cameron/code-evaluator/internal/rules"
)

// speculativeCaveat is what the parameter detectors cannot see.
const speculativeCaveat = "calls are matched by name in the code the change touched; a function also used as a value, called from a test or at top level, or sharing its name with another is not asked about"

// param is one declared parameter, in order.
type param struct {
	name     string // "" when destructured or unnamed
	optional bool   // TS `p?` or a default value
	variadic bool   // Go ...T, TS ...rest
}

// paramList is a callable's parameters in order, the receiver left out.
func (g *grammar) paramList(fn *sitter.Node, src []byte) []param {
	if g.parameters != nil {
		return g.parameters(fn, src)
	}
	if g == goGrammar {
		return goParamList(fn, src)
	}
	return tsParamList(fn, src)
}

func goParamList(fn *sitter.Node, src []byte) []param {
	var out []param
	for _, p := range named(fn.ChildByFieldName("parameters")) {
		v := p.Kind() == "variadic_parameter_declaration"
		names := fieldNodes(p, "name")
		if len(names) == 0 {
			out = append(out, param{variadic: v})
		}
		for _, n := range names {
			out = append(out, param{name: n.Utf8Text(src), variadic: v})
		}
	}
	return out
}

func tsParamList(fn *sitter.Node, src []byte) []param {
	if p := fn.ChildByFieldName("parameter"); p != nil {
		return []param{{name: p.Utf8Text(src)}}
	}
	var out []param
	for _, p := range named(fn.ChildByFieldName("parameters")) {
		if p.Kind() == "required_parameter" || p.Kind() == "optional_parameter" {
			if pr := tsParam(p, src); pr.name != "this" {
				out = append(out, pr)
			}
		}
	}
	return out
}

func tsParam(p *sitter.Node, src []byte) param {
	pr := param{optional: p.Kind() == "optional_parameter" || p.ChildByFieldName("value") != nil}
	if pat := p.ChildByFieldName("pattern"); pat != nil {
		pr.name = map[bool]string{true: pat.Utf8Text(src)}[pat.Kind() == "identifier"]
		pr.variadic = pat.Kind() == "rest_pattern"
	}
	return pr
}

// callSite is one call's arguments, in its caller's source.
type callSite struct {
	args []*sitter.Node
	src  []byte
	// unordered: the arguments could not be put in parameter order.
	unordered bool
	// literal reads a literal argument (nil: the shared reading).
	literal func(n *sitter.Node, src []byte) string
}

// argsOf are a call's arguments, comments left out.
func argsOf(call *sitter.Node) []*sitter.Node {
	var out []*sitter.Node
	for _, a := range named(call.ChildByFieldName("arguments")) {
		if !sitterutil.IsComment(a.Kind()) {
			out = append(out, a)
		}
	}
	return out
}

// callsOf are the calls of c in caller's body, which is walked only when it
// calls something of that name: this runs for every new function and caller.
func callsOf(c, caller *callable) []callSite {
	var out []callSite
	if !slices.ContainsFunc(caller.calls, func(k call) bool { return k.name == c.sym.Name }) {
		return nil
	}
	g := c.file.g
	sitterutil.Walk(caller.body, func(n *sitter.Node) bool {
		if n.Kind() == g.call {
			if name, member := g.callee(n, caller.file.src); name == c.sym.Name && c.reachable(caller, call{name, member, 0}) {
				site := callSite{args: argsOf(n), src: caller.file.src, literal: g.literal}
				if g.arguments != nil {
					args, ok := g.arguments(n, caller.file.src)
					site.args, site.unordered = args, !ok
				}
				out = append(out, site)
			}
		}
		return true
	})
	return out
}

// callArgs are the argument lists of every call of a new function, found in
// the changed code. ok is false unless every use of its name is one of
// these calls (none as a value, at top level, from a test, or of a
// same-named function).
func (r *run) callArgs(c *callable) (sites []callSite, ok bool) {
	for _, caller := range r.changed {
		if caller != c && caller.file.g == c.file.g && caller.body != nil {
			sites = append(sites, callsOf(c, caller)...)
		}
	}
	ok = len(sites) > 0 && r.named(c.sym, model.ClassSource) == len(sites) && r.named(c.sym, model.ClassTest) == 0 &&
		!slices.ContainsFunc(sites, func(s callSite) bool { return s.unordered })
	return sites, ok
}

var literalKinds = map[string]bool{"true": true, "false": true, "nil": true, "null": true, "undefined": true, "int_literal": true, "float_literal": true,
	"rune_literal": true, "interpreted_string_literal": true, "raw_string_literal": true, "number": true, "string": true}

// literal is an argument's text when it is a literal, else "".
func literal(n *sitter.Node, src []byte) string {
	text := n.Utf8Text(src)
	switch {
	case literalKinds[n.Kind()]:
		return text
	case n.Kind() == "identifier" && text == "undefined":
		return text
	case n.Kind() == "template_string" && !rules.Contains(n, "template_substitution"):
		return text
	}
	return ""
}

// sameLiteral is the literal every site passes at position i, or "".
func sameLiteral(sites []callSite, i int) string {
	v := ""
	for _, s := range sites {
		lit := ""
		switch {
		case i < len(s.args) && s.literal != nil:
			lit = s.literal(s.args[i], s.src)
		case i < len(s.args):
			lit = literal(s.args[i], s.src)
		}
		if lit == "" || v != "" && lit != v {
			return ""
		}
		v = lit
	}
	return v
}

// plainFunction reports a new function (not a method) to ask about.
func plainFunction(c *callable) bool {
	return c.sym.Kind == model.KindFunction && c.body != nil && c.fn != nil
}

// askable reports a new plain function, private when that is required,
// every use of which is a call in the change: its call sites.
func (r *run) askable(c *callable, private bool) ([]callSite, bool) {
	if !plainFunction(c) || private && !c.file.g.private(c.sym) {
		return nil, false
	}
	return r.callArgs(c)
}

// constantArguments finds new private functions where every call (two or
// more) passes the same literal for a parameter.
func constantArguments(r *run, _ config.Judgement) []found {
	var out []found
	for _, c := range r.fresh {
		sites, ok := r.askable(c, true)
		if !ok || len(sites) < 2 {
			continue // one caller passing a literal says little
		}
		var hits, questions []string
		for i, p := range c.file.g.paramList(c.fn, c.file.src) {
			if v := sameLiteral(sites, i); v != "" && !p.variadic && p.name != "" && p.name != "_" {
				hits = append(hits, fmt.Sprintf("`%s` for `%s`", v, p.name))
				questions = append(questions, fmt.Sprintf("Every caller passes `%s` for `%s`: is the parameter needed?", v, p.name))
			}
		}
		if len(hits) > 0 {
			out = append(out, found{c: c, question: questions[0], caveat: speculativeCaveat,
				detail: fmt.Sprintf("new private function; its %d call(s) all pass %s", len(sites), strings.Join(hits, ", "))})
		}
	}
	return out
}

// unpassed are the optional and variadic parameters no site passes.
func unpassed(params []param, sites []callSite) []string {
	var out []string
	for i, p := range params {
		passed := slices.ContainsFunc(sites, func(s callSite) bool { return len(s.args) > i })
		if (p.optional || p.variadic) && !passed {
			out = append(out, "`"+cmpOr(p.name, "...")+"`")
		}
	}
	return out
}

// unusedOptions finds new functions with an optional, defaulted or
// variadic parameter that no call passes.
func unusedOptions(r *run, _ config.Judgement) []found {
	var out []found
	for _, c := range r.fresh {
		sites, ok := r.askable(c, false)
		if !ok {
			continue
		}
		if unused := unpassed(c.file.g.paramList(c.fn, c.file.src), sites); len(unused) > 0 {
			out = append(out, found{c: c, caveat: speculativeCaveat,
				question: fmt.Sprintf("No caller passes %s: is the option needed yet?", strings.Join(unused, ", ")),
				detail:   fmt.Sprintf("new function with an optional or variadic parameter that none of its %d call(s) passes: %s", len(sites), strings.Join(unused, ", "))})
		}
	}
	return out
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// unread are the named parameters c's body never reads.
func unread(c *callable) []string {
	used := map[string]bool{}
	sitterutil.Walk(c.body, func(n *sitter.Node) bool {
		if n.Kind() == "identifier" || n.Kind() == "shorthand_property_identifier" {
			used[n.Utf8Text(c.file.src)] = true
		}
		return true
	})
	if c.file.g.reads != nil {
		for _, name := range c.file.g.reads(c.body, c.file.src) {
			used[name] = true
		}
	}
	var out []string
	for _, p := range c.file.g.paramList(c.fn, c.file.src) {
		if p.name != "" && !strings.HasPrefix(p.name, "_") && !used[p.name] {
			out = append(out, "`"+p.name+"`")
		}
	}
	return out
}

// unusedParameters finds new private functions, only ever called, with a
// parameter their body never reads.
func unusedParameters(r *run, _ config.Judgement) []found {
	var out []found
	for _, c := range r.fresh {
		if _, ok := r.askable(c, true); !ok {
			continue
		}
		if unused := unread(c); len(unused) > 0 {
			out = append(out, found{c: c, caveat: speculativeCaveat,
				question: fmt.Sprintf("The body never reads %s: drop the parameter?", strings.Join(unused, ", ")),
				detail:   fmt.Sprintf("new private function whose body never reads %s, and every use of it is a call", strings.Join(unused, ", "))})
		}
	}
	return out
}

// declaration finds the node of one of kinds named like a symbol and
// starting on its line.
func declaration(f *file, s *model.Symbol, kinds ...string) *sitter.Node {
	var out *sitter.Node
	sitterutil.Walk(f.tree.RootNode(), func(n *sitter.Node) bool {
		nm := n.ChildByFieldName("name")
		if out == nil && slices.Contains(kinds, n.Kind()) && int(n.StartPosition().Row)+1 == s.StartLine && nm != nil && nm.Utf8Text(f.src) == s.Name {
			out = n
		}
		return out == nil
	})
	return out
}

// goInterfaceMethods are a new Go interface's method names; ok is false for
// anything else, or an interface that embeds another (its full method set
// is not known here).
func goInterfaceMethods(f *file, s *model.Symbol) ([]string, bool) {
	spec := declaration(f, s, "type_spec")
	if spec == nil || spec.ChildByFieldName("type") == nil || spec.ChildByFieldName("type").Kind() != "interface_type" {
		return nil, false
	}
	var names []string
	for _, m := range named(spec.ChildByFieldName("type")) {
		if m.Kind() != "method_elem" && m.Kind() != "method_spec" && m.Kind() != "comment" {
			return nil, false
		}
		if m.Kind() != "comment" {
			names = append(names, m.ChildByFieldName("name").Utf8Text(f.src))
		}
	}
	return names, len(names) > 0
}

// recv is a Go receiver type in a package.
type recv struct{ pkg, typ string }

// goMethodSets are the method names of each receiver type, and whether a
// test file declares any of them.
func (r *run) goMethodSets() (map[recv]map[string]bool, map[recv]bool) {
	have, inTest := map[recv]map[string]bool{}, map[recv]bool{}
	for _, s := range r.in.Target.Symbols {
		f := r.in.Target.Files[s.File]
		if s.Kind != model.KindMethod || f == nil || f.Language != goGrammar.id {
			continue
		}
		k := recv{s.Package, strings.TrimLeft(s.Container, "*")}
		if have[k] == nil {
			have[k] = map[string]bool{}
		}
		have[k][s.Name] = true
		inTest[k] = inTest[k] || f.Class == model.ClassTest
	}
	return have, inTest
}

// goImplementers counts the types with every named method, by receiver
// type, in production files and in tests.
func (r *run) goImplementers(methods []string) (source []string, tests int) {
	have, inTest := r.goMethodSets()
	for k, ms := range have {
		switch {
		case slices.ContainsFunc(methods, func(m string) bool { return !ms[m] }):
		case inTest[k]:
			tests++
		default:
			source = append(source, k.typ)
		}
	}
	slices.Sort(source)
	return source, tests
}

var classKinds = map[string]bool{"class_declaration": true, "abstract_class_declaration": true, "class": true}

// extends reports whether a class node extends name.
func extends(f *file, cls *sitter.Node, name string) bool {
	for _, h := range named(cls) {
		for _, ext := range named(h) {
			v := ext.ChildByFieldName("value")
			if h.Kind() == "class_heritage" && ext.Kind() == "extends_clause" && v != nil && v.Utf8Text(f.src) == name {
				return true
			}
		}
	}
	return false
}

// subclassesIn names the classes in f that extend name.
func subclassesIn(f *file, name string) []string {
	var out []string
	sitterutil.Walk(f.tree.RootNode(), func(n *sitter.Node) bool {
		if classKinds[n.Kind()] && extends(f, n, name) {
			out = append(out, n.ChildByFieldName("name").Utf8Text(f.src))
		}
		return true
	})
	return out
}

// tsSubclasses names the classes that extend an abstract class, in
// production files, and counts those in tests.
func (r *run) tsSubclasses(name string) (source []string, tests int) {
	for _, p := range r.in.Target.Paths {
		ix := r.in.Target.Files[p]
		if ix == nil || ix.Language != tsGrammar.id || !ix.Supported() || ix.Parsed.Refs[name] == 0 {
			continue
		}
		f := r.file(r.in.Target, p)
		if f == nil {
			continue
		}
		subs := subclassesIn(f, name)
		if ix.Class == model.ClassTest {
			tests += len(subs)
		} else {
			source = append(source, subs...)
		}
	}
	return source, tests
}

// implementations are a new abstraction's implementations in production
// code and tests, with the detail to report; ok is false for anything that
// is not an abstraction this detector reads.
func (r *run) implementations(f *file, s *model.Symbol) (impls []string, tests int, detail string, ok bool) {
	if f.g.implementations != nil {
		return f.g.implementations(r, f, s)
	}
	switch f.g {
	case goGrammar:
		methods, ok := goInterfaceMethods(f, s)
		if !ok {
			return nil, 0, "", false
		}
		impls, tests = r.goImplementers(methods)
		return impls, tests, fmt.Sprintf("new interface with %d method(s); only `%%s` has them all (by name), and no test type does", len(methods)), true
	case tsGrammar:
		if declaration(f, s, "abstract_class_declaration") == nil {
			return nil, 0, "", false
		}
		impls, tests = r.tsSubclasses(s.Name)
		return impls, tests, "new abstract class; only `%s` extends it, and no test class does", true
	}
	return nil, 0, "", false
}

// singleImplementations finds new Go interfaces that exactly one type
// implements (by method names), and new TypeScript abstract classes that
// exactly one class extends, with no other implementation in tests.
func singleImplementations(r *run, _ config.Judgement) []found {
	var out []found
	for _, sc := range r.in.Change.Symbols {
		s := sc.Target
		if sc.Base != nil || s == nil || s.Kind != model.KindType || r.in.Renamed[s.Key] != nil {
			continue
		}
		f := r.file(r.in.Target, s.File)
		if f == nil {
			continue
		}
		if impls, tests, detail, ok := r.implementations(f, s); ok && len(impls) == 1 && tests == 0 {
			caveat := "implementations are matched by method name (Go) or extends clause (TypeScript) across the repository; generated, vendored and unsupported files are not seen"
			if f.g.implCaveat != "" {
				caveat = f.g.implCaveat
			}
			out = append(out, found{c: &callable{sym: s, file: f}, detail: fmt.Sprintf(detail, impls[0]), caveat: caveat})
		}
	}
	return out
}
