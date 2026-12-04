package golang

import (
	"fmt"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/rules"
)

// returnsErr reports `return err` or `return <zero values>, err` for the
// error's name, unwrapped.
func returnsErr(f *rules.File, s *sitter.Node, name string) bool {
	if s.Kind() != "return_statement" {
		return false
	}
	vals := rules.Named(s)
	if len(vals) == 1 && vals[0].Kind() == "expression_list" {
		vals = rules.Named(vals[0])
	}
	if len(vals) == 0 || vals[len(vals)-1].Kind() != "identifier" || f.Text(vals[len(vals)-1]) != name {
		return false
	}
	for _, v := range vals[:len(vals)-1] {
		if !zeroValue(v) {
			return false
		}
	}
	return true
}

// logAndRethrow reports `if err != nil` branches that log the error and
// return it unchanged.
func logAndRethrow(c *rules.Context) {
	c.EachNode(false, []string{"if_statement"}, func(f *rules.File, n *sitter.Node) {
		name := errNotNil(f, n.ChildByFieldName("condition"))
		stmts := statements(n.ChildByFieldName("consequence"))
		k := len(stmts)
		if name == "" || k < 2 || n.ChildByFieldName("alternative") != nil || !returnsErr(f, stmts[k-1], name) {
			return
		}
		for _, s := range stmts[:k-1] {
			if !logCall(f, s) {
				return
			}
		}
		c.At(f, n, funcName(f, n), "log-rethrow:"+name+"|"+rules.Hash(rules.Tokens(f, n)),
			fmt.Sprintf("`if %s != nil` logs %s and returns it unchanged: whoever handles it up the call chain will likely log it again. Return it wrapped with context (fmt.Errorf(\"…: %%w\", %s)), or handle and log it here, not both", name, name, name), "")
	})
}
