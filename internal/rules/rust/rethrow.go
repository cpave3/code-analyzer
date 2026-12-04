package rust

import (
	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/rules"
)

// errOf reports `Err(name)`.
func errOf(f *rules.File, e *sitter.Node, name string) bool {
	if e == nil || e.Kind() != "call_expression" || f.Text(e.ChildByFieldName("function")) != "Err" {
		return false
	}
	args := rules.Named(e.ChildByFieldName("arguments"))
	return len(args) == 1 && args[0].Kind() == "identifier" && f.Text(args[0]) == name
}

// logAndRethrow reports error handlers that log the error and return it
// unchanged: `Err(e) => { error!(...); return Err(e); }`, or a final
// `Err(e)`.
func logAndRethrow(c *rules.Context) {
	eachHandler(c, func(f *rules.File, h handler) {
		stmts := code(h.body)
		k := len(stmts)
		if k < 2 || h.binding == "_" {
			return
		}
		last := statement(stmts[k-1])
		if last.Kind() == "return_expression" {
			if v := rules.Named(last); len(v) == 1 {
				last = v[0]
			}
		}
		if !errOf(f, last, h.binding) {
			return
		}
		for _, s := range stmts[:k-1] {
			if !logs(f, s) {
				return
			}
		}
		c.At(f, h.node, symbol(f, h.node), "log-rethrow:"+rules.Hash(rules.Tokens(f, h.node)),
			h.what+" logs `"+h.binding+"` and returns it unchanged: whoever handles it up the call chain will likely log it again. Return it with context added, or handle and log it here, not both", "")
	})
}
