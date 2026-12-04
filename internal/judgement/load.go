package judgement

import (
	"cmp"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/change"
	"github.com/cameron/code-evaluator/internal/index"
	"github.com/cameron/code-evaluator/internal/lang"
	"github.com/cameron/code-evaluator/internal/lang/sitterutil"
	"github.com/cameron/code-evaluator/internal/model"
)

// file is a parsed source file.
type file struct {
	g    *grammar
	src  []byte
	tree *sitter.Tree
}

// callable is a function or method with its syntax.
type callable struct {
	sym  *model.Symbol
	file *file
	fn   *sitter.Node // has the parameters and the body
	body *sitter.Node
	// before is the base callable it descends from: itself, or the one whose
	// body it took over.
	before *model.Symbol
	// calls are what the body calls.
	calls []call
}

type call struct {
	name   string
	member bool
	depth  int // nesting in the caller
}

// run is a change with the syntax of what it touched.
type run struct {
	in Input
	// changed are the target's new and modified source callables; fresh are
	// the new ones.
	changed, fresh []*callable
	base           map[*model.Symbol]*callable // base callables, loaded on demand
	files          map[*index.Snapshot]map[string]*file
	extracted      []*extraction // see extractions; nil until asked
}

func load(in Input) *run {
	r := &run{in: in, base: map[*model.Symbol]*callable{}, files: map[*index.Snapshot]map[string]*file{}}
	kept := keptNames(in.Change)
	for _, sc := range in.Change.Symbols {
		c := r.callable(in.Target, sc.Target)
		if c == nil || sc.Status == change.SymFormatting {
			continue
		}
		c.before = cmp.Or(in.Renamed[sc.Target.Key], sc.Base)
		r.changed = append(r.changed, c)
		if sc.Base == nil && (c.before == nil || kept[c.before]) {
			r.fresh = append(r.fresh, c)
		}
	}
	return r
}

// keptNames are the base symbols still there under their old name. A callable
// that took over the body of one of them is new, not renamed.
func keptNames(cs *change.Set) map[*model.Symbol]bool {
	out := map[*model.Symbol]bool{}
	for _, sc := range cs.Symbols {
		if sc.Base != nil && sc.Target != nil && sc.Status != change.SymRenamed {
			out[sc.Base] = true
		}
	}
	return out
}

func (r *run) close() {
	for _, side := range r.files {
		for _, f := range side {
			if f != nil {
				f.tree.Close()
			}
		}
	}
}

// file parses a source file of a supported language (nil otherwise).
func (r *run) file(snap *index.Snapshot, path string) *file {
	if r.files[snap] == nil {
		r.files[snap] = map[string]*file{}
	}
	if f, ok := r.files[snap][path]; ok {
		return f
	}
	r.files[snap][path] = parse(snap, path)
	return r.files[snap][path]
}

func parse(snap *index.Snapshot, path string) *file {
	f := snap.Files[path]
	if f == nil || !f.Supported() || f.Class != model.ClassSource || grammars[f.Language] == nil {
		return nil
	}
	parser, ok := f.Adapter.(lang.SyntaxParser)
	if !ok {
		return nil
	}
	src, err := snap.Content(path)
	if err != nil {
		return nil
	}
	tree, err := parser.ParseSyntax(src)
	if err != nil {
		return nil
	}
	return &file{g: grammars[f.Language], src: src, tree: tree}
}

// anchor is a symbol as an item's anchor, for a detector that needs its name,
// place and source (for suppression comments) but not its syntax: any
// symbol, callable or not, in a file of any language with an adapter.
func (r *run) anchor(snap *index.Snapshot, s *model.Symbol) *callable {
	f := snap.Files[s.File]
	if f == nil || !f.Supported() {
		return nil
	}
	src, err := snap.Content(s.File)
	if err != nil {
		return nil
	}
	g := grammars[f.Language]
	if g == nil {
		g = &grammar{id: f.Language}
	}
	return &callable{sym: s, file: &file{g: g, src: src}}
}

// callable finds a symbol's syntax (nil when it has none that can be read).
func (r *run) callable(snap *index.Snapshot, s *model.Symbol) *callable {
	if s == nil || !s.Callable() || s.InErrorRegion {
		return nil
	}
	f := r.file(snap, s.File)
	if f == nil {
		return nil
	}
	c := &callable{sym: s, file: f}
	sitterutil.Walk(f.tree.RootNode(), func(n *sitter.Node) bool {
		if c.body != nil || sitterutil.EndLine(n) < s.StartLine || sitterutil.Line(n) > s.EndLine {
			return false
		}
		if fn := f.declared(n, s); fn != nil {
			c.fn, c.body = fn, fn.ChildByFieldName("body")
			if f.g.body != nil {
				c.body = f.g.body(fn)
			}
		}
		return true
	})
	if c.body == nil {
		return nil
	}
	c.calls = f.g.callsIn(c.body, f.src, 0)
	return c
}

// declared is the function a node declares, when it declares s.
func (f *file) declared(n *sitter.Node, s *model.Symbol) *sitter.Node {
	if !f.g.declarations[n.Kind()] || sitterutil.Line(n) < s.StartLine {
		return nil
	}
	if name := n.ChildByFieldName("name"); name == nil || name.Utf8Text(f.src) != s.Name {
		return nil
	}
	return f.g.function(n)
}

// baseCallable is a base symbol's syntax.
func (r *run) baseCallable(s *model.Symbol) *callable {
	if c, ok := r.base[s]; ok {
		return c
	}
	r.base[s] = r.callable(r.in.Base, s)
	return r.base[s]
}

// predecessor is the base callable a changed callable descends from.
func (r *run) predecessor(c *callable) *callable {
	if c.before == nil {
		return nil
	}
	return r.baseCallable(c.before)
}

func (g *grammar) callsIn(n *sitter.Node, src []byte, depth int) []call {
	var out []call
	if n.Kind() == g.call {
		if name, member := g.callee(n, src); name != "" {
			out = append(out, call{name, member, depth})
		}
	}
	if g.nests(n) {
		depth++
	}
	for i := uint(0); i < n.ChildCount(); i++ {
		out = append(out, g.callsIn(n.Child(i), src, depth)...)
	}
	return out
}

// site is a call of a new callable.
type site struct {
	caller *callable
	depth  int
}

// sites are the calls of a new callable in the changed code, matched by name.
func (r *run) sites(c *callable) []site {
	var out []site
	for _, caller := range r.changed {
		if caller == c || caller.file.g != c.file.g {
			continue
		}
		for _, call := range caller.calls {
			if call.name == c.sym.Name && c.reachable(caller, call) {
				out = append(out, site{caller, call.depth})
			}
		}
	}
	return out
}

// reachable says whether a call of c's name in caller can be a call of c.
func (c *callable) reachable(caller *callable, call call) bool {
	g := c.file.g
	here := g.samePlace(c.sym, caller.sym)
	visible := here || !g.private(c.sym)
	if c.sym.Kind == model.KindMethod {
		// A method is called on a receiver, or, where the grammar allows
		// it, by its bare name from inside its own unit.
		onReceiver := call.member || g.implicitReceiver && here
		return onReceiver && visible
	}
	// A function is called by its bare name in its own unit, or from
	// another where it is visible.
	if here {
		return !call.member
	}
	return visible
}
