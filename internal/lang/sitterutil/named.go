package sitterutil

import sitter "github.com/tree-sitter/go-tree-sitter"

// Named are a node's named children, comments left out.
func Named(n *sitter.Node) []*sitter.Node {
	var out []*sitter.Node
	for i := uint(0); n != nil && i < n.NamedChildCount(); i++ {
		if c := n.NamedChild(i); !IsComment(c.Kind()) {
			out = append(out, c)
		}
	}
	return out
}
