package rules

import sitter "github.com/tree-sitter/go-tree-sitter"

// AtNode is At with the symbol named by a language's SymbolOf: a finding at
// node n of file f, inside the declaration that encloses n.
func (c *Context) AtNode(f *File, n *sitter.Node, of SymbolOf, key, message string, sev Severity) {
	c.At(f, n, of(f, n), key, message, sev)
}
