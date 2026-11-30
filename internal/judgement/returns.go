package judgement

import (
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/lang/sitterutil"
)

// resultNodes lists, for each value a callable returns (errors left out), the
// expressions it is returned as; nil when it does not return several values.
func (r *run) resultNodes(c *callable) [][]*sitter.Node {
	if c.file.g == goGrammar {
		return goResults(c)
	}
	return r.tsResults(c)
}

// returnsOf are a body's own return statements.
func returnsOf(g *grammar, body *sitter.Node) []*sitter.Node {
	var out []*sitter.Node
	sitterutil.Walk(body, func(n *sitter.Node) bool {
		if n.Kind() == "return_statement" {
			out = append(out, n)
		}
		return !g.closures[n.Kind()]
	})
	return out
}

func goResults(c *callable) [][]*sitter.Node {
	list := c.fn.ChildByFieldName("result")
	if list == nil || list.Kind() != "parameter_list" {
		return nil
	}
	src := c.file.src
	type result struct {
		name *sitter.Node
		typ  string
	}
	var rs []result
	for _, p := range named(list) {
		typ := ""
		if t := p.ChildByFieldName("type"); t != nil {
			typ = t.Utf8Text(src)
		}
		names := fieldNodes(p, "name")
		if len(names) == 0 {
			names = []*sitter.Node{nil}
		}
		for _, n := range names {
			rs = append(rs, result{n, typ})
		}
	}
	out := make([][]*sitter.Node, len(rs))
	for _, ret := range returnsOf(c.file.g, c.body) {
		var values []*sitter.Node
		if list := ret.NamedChild(0); list != nil {
			values = named(list)
		}
		for i := range rs {
			switch {
			case len(values) == len(rs):
				out[i] = append(out[i], values[i])
			case len(values) == 1:
				out[i] = append(out[i], values[0]) // return f(): one call gives all
			case rs[i].name != nil:
				out[i] = append(out[i], rs[i].name)
			}
		}
	}
	var kept [][]*sitter.Node
	for i, nodes := range out {
		if rs[i].typ != "error" {
			kept = append(kept, nodes)
		}
	}
	if len(kept) < 2 {
		return nil
	}
	return kept
}

// tsResults reads a returned array or object literal as several values when
// it is typed as a tuple, or taken apart by a destructuring call in its file.
func (r *run) tsResults(c *callable) [][]*sitter.Node {
	var literals []*sitter.Node
	if c.body.Kind() != "statement_block" {
		literals = append(literals, unwrap(c.body))
	}
	for _, ret := range returnsOf(c.file.g, c.body) {
		literals = append(literals, unwrap(ret.NamedChild(0)))
	}
	byKey := map[string][]*sitter.Node{}
	var keys []string
	add := func(key string, n *sitter.Node) {
		if byKey[key] == nil {
			keys = append(keys, key)
		}
		byKey[key] = append(byKey[key], n)
	}
	for _, l := range literals {
		switch {
		case l == nil:
		case l.Kind() == "array":
			for i, e := range named(l) {
				add(string(rune('0'+i)), e)
			}
		case l.Kind() == "object":
			for _, p := range named(l) {
				switch p.Kind() {
				case "pair":
					add(p.ChildByFieldName("key").Utf8Text(c.file.src), p.ChildByFieldName("value"))
				case "shorthand_property_identifier":
					add(p.Utf8Text(c.file.src), p)
				}
			}
		}
	}
	if len(keys) < 2 || !c.tupleTyped() && !c.destructured() {
		return nil
	}
	var out [][]*sitter.Node
	for _, k := range keys {
		if !isErr(k) {
			out = append(out, byKey[k])
		}
	}
	return out
}

func (c *callable) tupleTyped() bool {
	t := c.fn.ChildByFieldName("return_type")
	return t != nil && strings.HasPrefix(strings.TrimLeft(t.Utf8Text(c.file.src), ": "), "[")
}

// destructured: `const {a, b} = f()` or `const [a, b] = await f()` in the file.
func (c *callable) destructured() bool {
	found := false
	sitterutil.Walk(c.file.tree.RootNode(), func(n *sitter.Node) bool {
		if n.Kind() == "variable_declarator" {
			name, value := n.ChildByFieldName("name"), n.ChildByFieldName("value")
			if value != nil && value.Kind() == "await_expression" {
				value = value.NamedChild(0)
			}
			if value != nil && value.Kind() == c.file.g.call && (name.Kind() == "object_pattern" || name.Kind() == "array_pattern") {
				callee, _ := c.file.g.callee(value, c.file.src)
				found = found || callee == c.sym.Name
			}
		}
		return !found
	})
	return found
}

func unwrap(n *sitter.Node) *sitter.Node {
	for n != nil && (n.Kind() == "parenthesized_expression" || n.Kind() == "as_expression" || n.Kind() == "satisfies_expression") {
		n = n.NamedChild(0)
	}
	return n
}

// named are a node's named children without comments.
func named(n *sitter.Node) []*sitter.Node {
	var out []*sitter.Node
	for i := uint(0); n != nil && i < n.NamedChildCount(); i++ {
		if c := n.NamedChild(i); c.Kind() != "comment" {
			out = append(out, c)
		}
	}
	return out
}

func fieldNodes(n *sitter.Node, field string) []*sitter.Node {
	cursor := n.Walk()
	defer cursor.Close()
	var out []*sitter.Node
	for _, c := range n.ChildrenByFieldName(field, cursor) {
		out = append(out, &c)
	}
	return out
}
