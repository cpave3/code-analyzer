package judgement

import (
	"slices"
	"strconv"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/lang/sitterutil"
)

// resultNodes lists, for each value a callable returns (errors left out), the
// expressions it is returned as.
func (r *run) resultNodes(c *callable) [][]*sitter.Node {
	if c.file.g.results != nil {
		return c.file.g.results(r, c)
	}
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

// goResult is a declared result: its name (nil for none) and type.
type goResult struct {
	name *sitter.Node
	typ  string
}

func goDeclared(c *callable) []goResult {
	var out []goResult
	for _, p := range named(c.fn.ChildByFieldName("result")) {
		typ := p.ChildByFieldName("type")
		if typ == nil {
			return nil // a single, unnamed type
		}
		names := fieldNodes(p, "name")
		if len(names) == 0 {
			names = []*sitter.Node{nil}
		}
		for _, n := range names {
			out = append(out, goResult{n, typ.Utf8Text(c.file.src)})
		}
	}
	return out
}

func goResults(c *callable) [][]*sitter.Node {
	var values [][]*sitter.Node // per return
	for _, ret := range returnsOf(c.file.g, c.body) {
		values = append(values, named(ret.NamedChild(0)))
	}
	var out [][]*sitter.Node
	for i, r := range goDeclared(c) {
		if r.typ == "error" {
			continue
		}
		var nodes []*sitter.Node
		for _, vs := range values {
			switch {
			case i < len(vs):
				nodes = append(nodes, vs[i])
			case len(vs) == 1: // return f(): one call gives every value
				nodes = append(nodes, vs[0])
			case r.name != nil: // a bare return
				nodes = append(nodes, r.name)
			}
		}
		out = append(out, nodes)
	}
	return out
}

// tsResults reads a returned array or object literal as several values when
// it is typed as a tuple, or taken apart by a destructuring call in its file.
func (r *run) tsResults(c *callable) [][]*sitter.Node {
	if !c.tupleTyped() && !c.destructured() {
		return nil
	}
	index := map[string]int{}
	var out [][]*sitter.Node
	for _, n := range tsReturned(c) {
		for _, f := range tsFields(unwrap(n), c.file.src) {
			if isErr(f.key) {
				continue
			}
			i, ok := index[f.key]
			if !ok {
				i = len(out)
				index[f.key] = i
				out = append(out, nil)
			}
			out[i] = append(out[i], f.value)
		}
	}
	return out
}

// tsReturned are the expressions a callable returns: its returns', and an arrow
// function's body.
func tsReturned(c *callable) []*sitter.Node {
	out := []*sitter.Node{c.body}
	for _, ret := range returnsOf(c.file.g, c.body) {
		out = append(out, ret.NamedChild(0))
	}
	return out
}

type tsField struct {
	key   string
	value *sitter.Node
}

// tsFields are the elements of an array literal or the properties of an
// object literal (none for anything else).
func tsFields(n *sitter.Node, src []byte) []tsField {
	if n == nil || n.Kind() != "array" && n.Kind() != "object" {
		return nil
	}
	var out []tsField
	for i, e := range named(n) {
		switch {
		case n.Kind() == "array":
			out = append(out, tsField{strconv.Itoa(i), e})
		case e.Kind() == "pair":
			out = append(out, tsField{e.ChildByFieldName("key").Utf8Text(src), e.ChildByFieldName("value")})
		case e.Kind() == "shorthand_property_identifier":
			out = append(out, tsField{e.Utf8Text(src), e})
		}
	}
	return out
}

// tupleTyped: the return type is a tuple, or an array is returned `as const`
// (an object `as const` is a record).
func (c *callable) tupleTyped() bool {
	if isTupleType(c.fn.ChildByFieldName("return_type"), c.file.src) {
		return true
	}
	return slices.ContainsFunc(tsReturned(c), func(v *sitter.Node) bool {
		return v != nil && v.Kind() == "as_expression" && unwrap(v).Kind() == "array" && strings.HasSuffix(v.Utf8Text(c.file.src), "as const")
	})
}

// isTupleType: [A, B], also when readonly, Readonly<> or promised.
func isTupleType(t *sitter.Node, src []byte) bool {
	if t == nil {
		return false
	}
	switch t.Kind() {
	case "tuple_type":
		return true
	case "type_annotation", "readonly_type", "parenthesized_type":
		return isTupleType(t.NamedChild(0), src)
	case "generic_type":
		name, args := t.ChildByFieldName("name"), t.ChildByFieldName("type_arguments")
		wraps := name != nil && (name.Utf8Text(src) == "Promise" || name.Utf8Text(src) == "Readonly")
		return wraps && args != nil && isTupleType(args.NamedChild(0), src)
	}
	return false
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
		if c := n.NamedChild(i); !sitterutil.IsComment(c.Kind()) {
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
