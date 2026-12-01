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
	var out []param
	if g == goGrammar {
		for _, p := range named(fn.ChildByFieldName("parameters")) {
			names := fieldNodes(p, "name")
			v := p.Kind() == "variadic_parameter_declaration"
			if len(names) == 0 {
				out = append(out, param{variadic: v})
			}
			for _, n := range names {
				out = append(out, param{name: n.Utf8Text(src), variadic: v})
			}
		}
		return out
	}
	ps := fn.ChildByFieldName("parameters")
	if ps == nil {
		if p := fn.ChildByFieldName("parameter"); p != nil {
			return []param{{name: p.Utf8Text(src)}}
		}
		return nil
	}
	for _, p := range named(ps) {
		if p.Kind() != "required_parameter" && p.Kind() != "optional_parameter" {
			continue
		}
		pat := p.ChildByFieldName("pattern")
		pr := param{optional: p.Kind() == "optional_parameter" || p.ChildByFieldName("value") != nil}
		switch {
		case pat == nil:
		case pat.Kind() == "identifier":
			pr.name = pat.Utf8Text(src)
		case pat.Kind() == "rest_pattern":
			pr.variadic = true
		}
		if pr.name == "this" {
			continue
		}
		out = append(out, pr)
	}
	return out
}

// callSite is one call's arguments, in its caller's source.
type callSite struct {
	args []*sitter.Node
	src  []byte
}

// callArgs are the argument lists of every call of a new function, found in
// the changed code. ok is false unless every use of its name is one of
// these calls (none as a value, at top level, from a test, or of a
// same-named function).
func (r *run) callArgs(c *callable) (sites []callSite, ok bool) {
	g := c.file.g
	for _, caller := range r.changed {
		if caller == c || caller.file.g != g || caller.body == nil {
			continue
		}
		sitterutil.Walk(caller.body, func(n *sitter.Node) bool {
			if n.Kind() != g.call {
				return true
			}
			if name, member := g.callee(n, caller.file.src); name == c.sym.Name && c.reachable(caller, call{name, member, 0}) {
				var args []*sitter.Node
				for _, a := range named(n.ChildByFieldName("arguments")) {
					if a.Kind() != "comment" {
						args = append(args, a)
					}
				}
				sites = append(sites, callSite{args, caller.file.src})
			}
			return true
		})
	}
	ok = len(sites) > 0 && r.named(c.sym, model.ClassSource) == len(sites) && r.named(c.sym, model.ClassTest) == 0
	return sites, ok
}

// literal is an argument's text when it is a literal, else "".
func literal(g *grammar, n *sitter.Node, src []byte) string {
	switch n.Kind() {
	case "true", "false", "nil", "null", "undefined", "int_literal", "float_literal", "rune_literal",
		"interpreted_string_literal", "raw_string_literal", "number", "string":
		return n.Utf8Text(src)
	case "identifier":
		if g != goGrammar && n.Utf8Text(src) == "undefined" {
			return "undefined"
		}
	case "template_string":
		if !rules.Contains(n, "template_substitution") {
			return n.Utf8Text(src)
		}
	}
	return ""
}

// plainFunction reports a new function (not a method) to ask about.
func plainFunction(c *callable) bool {
	return c.sym.Kind == model.KindFunction && c.body != nil && c.fn != nil
}

// constantArguments finds new private functions where every call (two or
// more) passes the same literal for a parameter.
func constantArguments(r *run, _ config.Judgement) []found {
	var out []found
	for _, c := range r.fresh {
		g := c.file.g
		if !plainFunction(c) || !g.private(c.sym) {
			continue
		}
		sites, ok := r.callArgs(c)
		if !ok || len(sites) < 2 {
			continue // one caller passing a literal says little
		}
		var hits []string
		var question string
		for i, p := range g.paramList(c.fn, c.file.src) {
			if p.variadic || p.name == "" || p.name == "_" {
				continue
			}
			v := ""
			for _, site := range sites {
				lit := ""
				if i < len(site.args) {
					lit = literal(g, site.args[i], site.src)
				}
				if lit == "" || v != "" && lit != v {
					v = ""
					break
				}
				v = lit
			}
			if v != "" {
				hits = append(hits, fmt.Sprintf("`%s` for `%s`", v, p.name))
				if question == "" {
					question = fmt.Sprintf("Every caller passes `%s` for `%s`: is the parameter needed?", v, p.name)
				}
			}
		}
		if len(hits) > 0 {
			out = append(out, found{c: c, question: question, caveat: speculativeCaveat,
				detail: fmt.Sprintf("new private function; its %d call(s) all pass %s", len(sites), strings.Join(hits, ", "))})
		}
	}
	return out
}

// unusedOptions finds new functions with an optional, defaulted or
// variadic parameter that no call passes.
func unusedOptions(r *run, _ config.Judgement) []found {
	var out []found
	for _, c := range r.fresh {
		if !plainFunction(c) {
			continue
		}
		g := c.file.g
		params := g.paramList(c.fn, c.file.src)
		if !slices.ContainsFunc(params, func(p param) bool { return p.optional || p.variadic }) {
			continue
		}
		sites, ok := r.callArgs(c)
		if !ok {
			continue
		}
		var unused []string
		for i, p := range params {
			if !p.optional && !p.variadic {
				continue
			}
			if !slices.ContainsFunc(sites, func(s callSite) bool { return len(s.args) > i }) {
				unused = append(unused, "`"+cmpOr(p.name, "...")+"`")
			}
		}
		if len(unused) > 0 {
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

// unusedParameters finds new private functions, only ever called, with a
// parameter their body never reads.
func unusedParameters(r *run, _ config.Judgement) []found {
	var out []found
	for _, c := range r.fresh {
		g := c.file.g
		if !plainFunction(c) || !g.private(c.sym) {
			continue
		}
		if _, ok := r.callArgs(c); !ok {
			continue
		}
		used := map[string]bool{}
		sitterutil.Walk(c.body, func(n *sitter.Node) bool {
			switch n.Kind() {
			case "identifier", "shorthand_property_identifier":
				used[n.Utf8Text(c.file.src)] = true
			}
			return true
		})
		var unused []string
		for _, p := range g.paramList(c.fn, c.file.src) {
			if p.name != "" && p.name != "_" && !strings.HasPrefix(p.name, "_") && !used[p.name] {
				unused = append(unused, "`"+p.name+"`")
			}
		}
		if len(unused) > 0 {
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
		if out != nil {
			return false
		}
		if slices.Contains(kinds, n.Kind()) && int(n.StartPosition().Row)+1 == s.StartLine {
			if nm := n.ChildByFieldName("name"); nm != nil && nm.Utf8Text(f.src) == s.Name {
				out = n
			}
		}
		return true
	})
	return out
}

// goInterfaceMethods are a new Go interface's method names; ok is false for
// anything else, or an interface that embeds another (its full method set
// is not known here).
func goInterfaceMethods(f *file, s *model.Symbol) ([]string, bool) {
	spec := declaration(f, s, "type_spec")
	if spec == nil {
		return nil, false
	}
	it := spec.ChildByFieldName("type")
	if it == nil || it.Kind() != "interface_type" {
		return nil, false
	}
	var names []string
	for _, m := range named(it) {
		switch m.Kind() {
		case "method_elem", "method_spec":
			names = append(names, m.ChildByFieldName("name").Utf8Text(f.src))
		case "comment":
		default:
			return nil, false
		}
	}
	return names, len(names) > 0
}

// goImplementers counts the types with every named method, by receiver
// type, in production files and in tests.
func (r *run) goImplementers(methods []string) (source []string, tests int) {
	type recv struct{ pkg, typ string }
	have := map[recv]map[string]bool{}
	inTest := map[recv]bool{}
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
	for k, ms := range have {
		if !slices.ContainsFunc(methods, func(m string) bool { return !ms[m] }) {
			if inTest[k] {
				tests++
			} else {
				source = append(source, k.typ)
			}
		}
	}
	slices.Sort(source)
	return source, tests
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
		sitterutil.Walk(f.tree.RootNode(), func(n *sitter.Node) bool {
			if n.Kind() != "class_declaration" && n.Kind() != "abstract_class_declaration" && n.Kind() != "class" {
				return true
			}
			for _, h := range named(n) {
				if h.Kind() != "class_heritage" {
					continue
				}
				for _, ext := range named(h) {
					if ext.Kind() != "extends_clause" {
						continue
					}
					if v := ext.ChildByFieldName("value"); v != nil && v.Utf8Text(f.src) == name {
						if ix.Class == model.ClassTest {
							tests++
						} else {
							source = append(source, n.ChildByFieldName("name").Utf8Text(f.src))
						}
					}
				}
			}
			return true
		})
	}
	return source, tests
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
		var impls []string
		var tests int
		what := ""
		switch f.g {
		case goGrammar:
			methods, ok := goInterfaceMethods(f, s)
			if !ok {
				continue
			}
			impls, tests = r.goImplementers(methods)
			what = fmt.Sprintf("new interface with %d method(s); only `%%s` has them all (by name), and no test type does", len(methods))
		case tsGrammar:
			if declaration(f, s, "abstract_class_declaration") == nil {
				continue
			}
			impls, tests = r.tsSubclasses(s.Name)
			what = "new abstract class; only `%s` extends it, and no test class does"
		default:
			continue
		}
		if len(impls) != 1 || tests != 0 {
			continue
		}
		out = append(out, found{c: &callable{sym: s, file: f}, detail: fmt.Sprintf(what, impls[0]),
			caveat: "implementations are matched by method name (Go) or extends clause (TypeScript) across the repository; generated, vendored and unsupported files are not seen"})
	}
	return out
}
