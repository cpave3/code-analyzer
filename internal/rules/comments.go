package rules

import (
	"fmt"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/lang/sitterutil"
)

// SymbolOf names the declaration enclosing a node, for a language.
type SymbolOf func(*File, *sitter.Node) string

// quote shortens a comment for a message.
func quote(body string) string {
	if r := []rune(body); len(r) > 80 {
		body = string(r[:77]) + "..."
	}
	return fmt.Sprintf("%q", body)
}

// NarratingComments reports comments that narrate the change that wrote
// them, or defer the work, instead of describing the code.
func NarratingComments(c *Context, symbol SymbolOf) {
	for _, f := range c.Files {
		Walk(f.Root(), func(n *sitter.Node) bool {
			if !IsComment(n.Kind()) {
				return true
			}
			body := CommentBody(f.Text(n))
			if Tooling(body) {
				return false
			}
			if phrase := Narration(body); phrase != "" {
				what := "narrates the change that wrote it"
				if deferral[phrase] {
					what = "defers the work"
				}
				c.At(f, n, symbol(f, n), "narrates:"+Norm(body),
					fmt.Sprintf("comment %s (%q): %s. Say what the code does and why, or delete the comment", what, phrase, quote(body)), "")
			}
			return false
		})
	}
}

var deferral = map[string]bool{"for now": true, "in a real implementation": true, "placeholder": true, "simplified version": true, "temporary": true}

// declarationKind reports node kinds a comment documents rather than
// restates.
func declarationKind(kind string) bool {
	for _, k := range []string{"function", "class", "interface", "type_", "method", "struct", "enum"} {
		if strings.Contains(kind, k) {
			return true
		}
	}
	return false
}

// lone reports a one-line comment on its own line, not part of a group.
func lone(f *File, n *sitter.Node) bool {
	row := n.StartPosition().Row
	if n.EndPosition().Row != row || Inline(f, n) {
		return false
	}
	prev := n.PrevNamedSibling()
	return prev == nil || !IsComment(prev.Kind()) || prev.EndPosition().Row+1 != row || Inline(f, prev)
}

// statementBelow is the one-line statement directly below a lone comment
// in a block (one of blocks), or nil.
func statementBelow(f *File, n *sitter.Node, blocks map[string]bool) *sitter.Node {
	if p := n.Parent(); p == nil || !blocks[p.Kind()] || !lone(f, n) {
		return nil
	}
	row := n.StartPosition().Row
	next := n.NextNamedSibling()
	if next == nil || IsComment(next.Kind()) || declarationKind(next.Kind()) || next.StartPosition().Row != row+1 || next.EndPosition().Row != row+1 {
		return nil
	}
	return next
}

// RestatingComments reports a one-line comment, alone, directly above a
// one-line statement in a block (one of blocks) whose content words all
// occur in that statement: it says nothing the code does not. A comment
// that reads as code is commented-out code, not a restatement.
func RestatingComments(c *Context, blocks map[string]bool, symbol SymbolOf) {
	c.EachNode(false, sitterutil.CommentKinds, func(f *File, n *sitter.Node) {
		next := statementBelow(f, n, blocks)
		body := CommentBody(f.Text(n))
		if next == nil || Tooling(body) || codeChars.MatchString(body) && !prose(body) || !Restates(body, f.Text(next)) {
			return
		}
		c.At(f, n, symbol(f, n), "restates:"+Norm(body)+"|"+Norm(f.Text(next)),
			fmt.Sprintf("comment %s restates the statement below it (`%s`): say why, or delete it", quote(body), Norm(f.Text(next))), "")
	})
}
