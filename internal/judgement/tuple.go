package judgement

import (
	"fmt"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/config"
	"github.com/cameron/code-evaluator/internal/lang/sitterutil"
)

// unrelatedTuples finds new callables that return several values whose
// computations share no input: no parameter, no member of one, no call and no
// local. A value nothing is called for (arithmetic, a constant) is not a
// computation, errors are not counted, and a context.Context is not an input.
func unrelatedTuples(r *run, cfg config.Judgement) []found {
	var out []found
	for _, c := range r.fresh {
		values := r.returned(c)
		if len(values) < cfg.UnrelatedTuple.Limit() {
			continue
		}
		if n := groups(values); n >= 2 {
			out = append(out, found{c: c, detail: fmt.Sprintf("new function returns %d values computed independently: %d groups with no shared input", len(values), n)})
		}
	}
	return out
}

// inputs is what a value is computed from: "p:name" or "p:name.member" for a
// parameter, "c:byte" for a call.
type inputs map[string]bool

func (a inputs) add(b inputs) bool {
	grew := false
	for k := range b {
		if !a[k] {
			a[k], grew = true, true
		}
	}
	return grew
}

func (a inputs) computed() bool {
	for k := range a {
		if strings.HasPrefix(k, "c:") {
			return true
		}
	}
	return false
}

// shares reports whether two values have an input in common: a whole
// parameter is in common with any member of it.
func (a inputs) shares(b inputs) bool {
	for x := range a {
		for y := range b {
			if x == y || strings.HasPrefix(x, y+".") || strings.HasPrefix(y, x+".") {
				return true
			}
		}
	}
	return false
}

// groups counts the sets of values that share inputs, leaving out values that
// are not computed.
func groups(values []inputs) int {
	var sets []inputs
	for _, v := range values {
		if !v.computed() {
			continue
		}
		joined := inputs{}
		joined.add(v)
		kept := sets[:0]
		for _, s := range sets {
			if s.shares(v) {
				joined.add(s)
			} else {
				kept = append(kept, s)
			}
		}
		sets = append(kept, joined)
	}
	return len(sets)
}

// flow is the data flow of one callable, without order: a local is computed
// from everything ever assigned to it.
type flow struct {
	c      *callable
	params map[string]bool
	locals map[string]inputs // parameters and calls read directly
	uses   map[string]inputs // other locals read
}

// returned is what each value a callable returns is computed from, errors
// left out.
func (r *run) returned(c *callable) []inputs {
	results := r.resultNodes(c)
	fl := &flow{c: c, params: c.file.g.params(c.fn, c.file.src), locals: map[string]inputs{}, uses: map[string]inputs{}}
	fl.walk(c.body, nil)
	out := make([]inputs, len(results))
	for i, nodes := range results {
		out[i] = inputs{}
		for _, n := range nodes {
			out[i].add(fl.returnedInputs(n))
		}
	}
	return out
}

// walk records assignments. ctrl are the conditions that guard them.
func (fl *flow) walk(n *sitter.Node, ctrl []*sitter.Node) {
	g := fl.c.file.g
	if targets, sources, ok := g.assignment(n); ok {
		fl.assign(targets, sources, ctrl)
	} else if g.effect(n) {
		// A call made for its effect may move any of its operands into any
		// other: x.push(y), fill(&x, y).
		fl.assign([]*sitter.Node{n}, [][]*sitter.Node{{n}}, ctrl)
	}
	cond := g.condition(n)
	for i := uint(0); i < n.ChildCount(); i++ {
		child := n.Child(i)
		if cond != nil && !fl.errorOnly(cond) && child.Id() != cond.Id() {
			fl.walk(child, append(ctrl[:len(ctrl):len(ctrl)], cond))
		} else {
			fl.walk(child, ctrl)
		}
	}
}

// assign makes each target depend on its sources: pairwise when they match,
// else on all of them.
func (fl *flow) assign(targets []*sitter.Node, sources [][]*sitter.Node, ctrl []*sitter.Node) {
	for i, target := range targets {
		from := ctrl[:len(ctrl):len(ctrl)]
		for j, group := range sources {
			if len(sources) != len(targets) || i == j {
				from = append(from, group...)
			}
		}
		for _, name := range fl.names(target) {
			if fl.locals[name] == nil {
				fl.locals[name], fl.uses[name] = inputs{}, inputs{}
			}
			for _, src := range from {
				direct, used := fl.read(src)
				fl.locals[name].add(direct)
				fl.uses[name].add(used)
			}
		}
	}
}

func isErr(name string) bool {
	l := strings.ToLower(name)
	return l == "err" || strings.HasSuffix(l, "err") || strings.HasSuffix(l, "error")
}

// errorOnly: a condition on nothing but an error guards no value.
func (fl *flow) errorOnly(cond *sitter.Node) bool {
	names := 0
	onlyErr := true
	sitterutil.Walk(cond, func(n *sitter.Node) bool {
		if fl.c.file.g.identifiers[n.Kind()] {
			names++
			onlyErr = onlyErr && isErr(n.Utf8Text(fl.c.file.src))
		}
		return true
	})
	return names > 0 && onlyErr
}

// names are the variables a node mentions, errors left out.
func (fl *flow) names(n *sitter.Node) []string {
	var out []string
	sitterutil.Walk(n, func(c *sitter.Node) bool {
		if fl.c.file.g.identifiers[c.Kind()] || c.Kind() == "shorthand_property_identifier_pattern" {
			if name := c.Utf8Text(fl.c.file.src); !isErr(name) && name != "_" {
				out = append(out, name)
			}
		}
		return true
	})
	return out
}

// read is what an expression reads: parameters and calls, and other names.
func (fl *flow) read(n *sitter.Node) (direct, used inputs) {
	direct, used = inputs{}, inputs{}
	g, src := fl.c.file.g, fl.c.file.src
	sitterutil.Walk(n, func(c *sitter.Node) bool {
		switch {
		case c.Kind() == g.call:
			direct[fmt.Sprintf("c:%d", c.StartByte())] = true
		case c.Kind() == g.member:
			obj, prop := c.ChildByFieldName(g.object), c.ChildByFieldName(g.property)
			if obj != nil && prop != nil && g.identifiers[obj.Kind()] && fl.params[obj.Utf8Text(src)] {
				direct["p:"+obj.Utf8Text(src)+"."+prop.Utf8Text(src)] = true
				return false
			}
		case g.identifiers[c.Kind()]:
			name := c.Utf8Text(src)
			switch {
			case isErr(name):
			case fl.params[name]:
				direct["p:"+name] = true
			default:
				used[name] = true
			}
		}
		return true
	})
	return direct, used
}

// returnedInputs is everything a returned value is computed from: its
// expression, and the conditions that choose it. A constant is not chosen: a
// guard that gives up early computes nothing.
func (fl *flow) returnedInputs(n *sitter.Node) inputs {
	out := fl.inputsOf(n)
	if len(out) == 0 {
		return out
	}
	body := fl.c.body.Id()
	for p := n; p != nil && p.Id() != body; p = p.Parent() {
		if cond := fl.c.file.g.condition(p); cond != nil && !fl.errorOnly(cond) {
			out.add(fl.inputsOf(cond))
		}
	}
	return out
}

// inputsOf is everything an expression is computed from, through locals.
func (fl *flow) inputsOf(n *sitter.Node) inputs {
	out, pending := fl.read(n)
	seen := inputs{}
	for len(pending) > 0 {
		next := inputs{}
		for name := range pending {
			if seen[name] {
				continue
			}
			seen[name] = true
			out.add(fl.locals[name])
			next.add(fl.uses[name])
		}
		pending = next
	}
	return out
}
