package rules

import (
	"regexp"
	"slices"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/lang/sitterutil"
)

// Helpers shared by language implementations.

// Walk visits n and its descendants in source order. Returning false from
// visit skips the node's children.
var Walk = sitterutil.Walk

// CountIdents counts the leaves of the given kinds under n by their text,
// skipping subtrees of the skip kinds.
func CountIdents(f *File, n *sitter.Node, kinds map[string]bool, skip ...string) map[string]int {
	out := map[string]int{}
	Walk(n, func(c *sitter.Node) bool {
		if slices.Contains(skip, c.Kind()) {
			return false
		}
		if kinds[c.Kind()] {
			out[f.Text(c)]++
		}
		return true
	})
	return out
}

// Line is a node's 1-based start line.
func Line(n *sitter.Node) int { return int(n.StartPosition().Row) + 1 }

// Named returns a node's named children, without comments.
func Named(n *sitter.Node) []*sitter.Node {
	var out []*sitter.Node
	if n == nil {
		return nil
	}
	for i := uint(0); i < n.NamedChildCount(); i++ {
		c := n.NamedChild(i)
		if !IsComment(c.Kind()) {
			out = append(out, c)
		}
	}
	return out
}

// HasComment reports whether a node directly contains a comment.
func HasComment(n *sitter.Node) bool {
	for i := uint(0); i < n.ChildCount(); i++ {
		if IsComment(n.Child(i).Kind()) {
			return true
		}
	}
	return false
}

// IsComment reports whether a node kind is a comment (Rust and Kotlin name
// theirs line_comment and block_comment).
var IsComment = sitterutil.IsComment

// MemberCall reads a call of a member, obj.name(...): n is of kind call and
// its function of kind member, with the object and name in those fields.
// It returns the object's text and the member's name, or ok false.
func MemberCall(f *File, n *sitter.Node, call, member, object, name string) (obj, method string, ok bool) {
	fn := n.ChildByFieldName("function")
	if n.Kind() != call || fn == nil || fn.Kind() != member {
		return "", "", false
	}
	return f.Text(fn.ChildByFieldName(object)), f.Text(fn.ChildByFieldName(name)), true
}

// Ancestor returns the nearest ancestor whose kind is in kinds.
func Ancestor(n *sitter.Node, kinds ...string) *sitter.Node {
	for p := n.Parent(); p != nil; p = p.Parent() {
		for _, k := range kinds {
			if p.Kind() == k {
				return p
			}
		}
	}
	return nil
}

// Contains reports whether any descendant of n (or n) has one of kinds.
func Contains(n *sitter.Node, kinds ...string) bool {
	found := false
	Walk(n, func(c *sitter.Node) bool {
		if found {
			return false
		}
		for _, k := range kinds {
			if c.Kind() == k {
				found = true
				return false
			}
		}
		return true
	})
	return found
}

var space = regexp.MustCompile(`\s+`)

// Norm collapses whitespace and shortens text for keys and messages.
func Norm(s string) string {
	s = strings.TrimSpace(space.ReplaceAllString(s, " "))
	if len(s) > 80 {
		s = s[:77] + "..."
	}
	return s
}

// Same reports whether two nodes have identical text up to whitespace.
func Same(a, b *sitter.Node, src []byte) bool {
	if a == nil || b == nil {
		return false
	}
	return space.ReplaceAllString(a.Utf8Text(src), "") == space.ReplaceAllString(b.Utf8Text(src), "")
}

// Tautology explains why an assertion comparing a with b cannot fail: two
// literals, or the same expression on both sides (unless it contains one of
// effectKinds, e.g. calls, which may be a deliberate determinism check).
// It returns "" when the comparison can fail.
func Tautology(a, b *sitter.Node, src []byte, literal func(*sitter.Node) bool, effectKinds ...string) string {
	switch {
	case a == nil || b == nil:
		return ""
	case literal(a) && literal(b):
		return "compares two literals"
	case Same(a, b, src) && !Contains(a, effectKinds...):
		return "compares " + Norm(a.Utf8Text(src)) + " with itself"
	}
	return ""
}

// EachNode calls fn for every node of one of kinds in the context's files,
// test files left out when prod is set. It walks into matches too.
func (c *Context) EachNode(prod bool, kinds []string, fn func(f *File, n *sitter.Node)) {
	for _, f := range c.Files {
		if prod && f.Test() {
			continue
		}
		Walk(f.Root(), func(n *sitter.Node) bool {
			if slices.Contains(kinds, n.Kind()) {
				fn(f, n)
			}
			return true
		})
	}
}

// Followed reports whether a statement has another (not a comment) after it
// in its block.
func Followed(n *sitter.Node) bool {
	for s := n.NextNamedSibling(); s != nil; s = s.NextNamedSibling() {
		if !IsComment(s.Kind()) {
			return true
		}
	}
	return false
}

// Code is a block's statements, comments left out.
func Code(block *sitter.Node) []*sitter.Node {
	var out []*sitter.Node
	for _, s := range Named(block) {
		if !IsComment(s.Kind()) {
			out = append(out, s)
		}
	}
	return out
}

// HasContent reports a body that holds anything: code or a comment.
func HasContent(body *sitter.Node) bool { return len(Code(body)) > 0 || HasComment(body) }

// HasChild reports whether n has a direct child (named or not) of kind.
func HasChild(n *sitter.Node, kind string) bool {
	for i := uint(0); i < n.ChildCount(); i++ {
		if n.Child(i).Kind() == kind {
			return true
		}
	}
	return false
}

// EachBlock calls fn with the statements of every node of kind, as
// statements lists them.
func (c *Context) EachBlock(kind string, statements func(*sitter.Node) []*sitter.Node, fn func(f *File, stmts []*sitter.Node)) {
	c.EachNode(false, []string{kind}, func(f *File, n *sitter.Node) { fn(f, statements(n)) })
}
