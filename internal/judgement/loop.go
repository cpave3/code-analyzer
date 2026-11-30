package judgement

import (
	"fmt"
	"maps"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/config"
	"github.com/cameron/code-evaluator/internal/lang/sitterutil"
)

// literalCheckLoops finds loops over a literal collection of checks (objects,
// closures, or functions the loop calls) whose checks were branches of the
// same callable, or of the one it was split from, and no longer are.
func literalCheckLoops(r *run, cfg config.Judgement) []found {
	var out []found
	for _, c := range r.changed {
		var removed []map[string]bool
		for _, b := range r.origins(c) {
			removed = append(removed, removedBranches(b, c)...)
		}
		if len(removed) == 0 {
			continue
		}
		for _, l := range c.loops() {
			checks := c.checks(l)
			n := matched(distinct(checks), removed)
			if n < cfg.LiteralCheckLoop.Limit() || 2*n < len(checks) {
				continue
			}
			out = append(out, found{c: c, line: sitterutil.Line(l.node), end: sitterutil.EndLine(l.node),
				detail: fmt.Sprintf("loop over %d literal checks, %d of which were branches", len(checks), n)})
		}
	}
	return out
}

// origins are the base callables a changed callable's code may come from: its
// own past, and, when it is new, its callers'.
func (r *run) origins(c *callable) []*callable {
	if b := r.predecessor(c); b != nil {
		return []*callable{b}
	}
	var out []*callable
	for _, o := range r.ancestors(c) {
		out = append(out, o.base)
	}
	return out
}

// loop is a loop over a collection, and how its elements are named.
type loop struct {
	node       *sitter.Node
	collection *sitter.Node
	variable   string
	body       *sitter.Node
}

// loops are a callable's loops over a literal collection, inline or held by a
// local that is assigned once.
func (c *callable) loops() []loop {
	var out []loop
	sitterutil.Walk(c.body, func(n *sitter.Node) bool {
		l, ok := c.file.g.loop(n, c.file.src)
		if !ok {
			return true
		}
		if c.file.g.identifiers[l.collection.Kind()] {
			l.collection = c.literalOf(l.collection.Utf8Text(c.file.src))
		}
		if l.collection != nil && c.file.g.elements(l.collection) != nil {
			out = append(out, l)
		}
		return true
	})
	return out
}

// literalOf is the only value a local is ever assigned (nil when there are
// several, or none).
func (c *callable) literalOf(name string) *sitter.Node {
	var values []*sitter.Node
	sitterutil.Walk(c.body, func(node *sitter.Node) bool {
		targets, sources, _ := c.file.g.assignment(node)
		for i, t := range targets {
			if t.Utf8Text(c.file.src) == name && i < len(sources) {
				values = append(values, sources[i][0])
			}
		}
		return true
	})
	if len(values) != 1 {
		return nil
	}
	return values[0]
}

// checks are the words of each check a loop's collection holds: nil unless
// every element is an object, a closure, or a function the loop calls.
func (c *callable) checks(l loop) []map[string]bool {
	called := false
	for _, call := range c.file.g.callsIn(l.body, c.file.src, 0) {
		called = called || call.name == l.variable && !call.member
	}
	var out []map[string]bool
	for _, e := range c.file.g.elements(l.collection) {
		if !c.file.g.check[e.Kind()] && !(called && c.file.g.identifiers[e.Kind()]) {
			return nil
		}
		out = append(out, words(c.file.g, e, c.file.src))
	}
	return out
}

// words are the names and literals of a piece of code.
func words(g *grammar, n *sitter.Node, src []byte) map[string]bool {
	out := map[string]bool{}
	for _, t := range tokens(g, n, src) {
		if t.word {
			out[t.text] = true
		}
	}
	return out
}

// distinct keeps the words only one check has: shared ones (an argument, field
// names) say nothing about which check it is.
func distinct(checks []map[string]bool) []map[string]bool {
	uses := map[string]int{}
	for _, check := range checks {
		for w := range check {
			uses[w]++
		}
	}
	out := make([]map[string]bool, len(checks))
	for i, check := range checks {
		out[i] = maps.Clone(check)
		maps.DeleteFunc(out[i], func(w string, _ bool) bool { return uses[w] > 1 })
	}
	return out
}

// removedBranches are the words of each branch (an if, a case) of the base
// callable that the target no longer has.
func removedBranches(base, target *callable) []map[string]bool {
	left := map[string]int{}
	for _, b := range target.branches() {
		left[text(target.file, b)]++
	}
	var out []map[string]bool
	for _, b := range base.branches() {
		if t := text(base.file, b); left[t] > 0 {
			left[t]--
			continue
		}
		out = append(out, words(base.file.g, b, base.file.src))
	}
	return out
}

// branches are a callable's branches. One that holds others counts as well:
// matched gives each check one branch at most.
func (c *callable) branches() []*sitter.Node {
	var out []*sitter.Node
	sitterutil.Walk(c.body, func(n *sitter.Node) bool {
		if c.file.g.branch[n.Kind()] {
			out = append(out, n)
		}
		return true
	})
	return out
}

func text(f *file, n *sitter.Node) string {
	out := ""
	for _, t := range tokens(f.g, n, f.src) {
		out += t.text + "\x00"
	}
	return out
}

// matched counts the checks that have a removed branch of their own: one that
// shares more of the check's distinct words than any other free one.
func matched(checks, removed []map[string]bool) int {
	used := make([]bool, len(removed))
	n := 0
	for _, check := range checks {
		best, most := -1, 0
		for i, b := range removed {
			if used[i] {
				continue
			}
			if s := common(check, b); s > most {
				best, most = i, s
			}
		}
		if best >= 0 {
			used[best] = true
			n++
		}
	}
	return n
}

func common(a, b map[string]bool) int {
	n := 0
	for w := range a {
		if b[w] {
			n++
		}
	}
	return n
}
