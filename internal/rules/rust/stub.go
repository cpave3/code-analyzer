package rust

import (
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	lrust "github.com/cameron/code-evaluator/internal/lang/rust"
	"github.com/cameron/code-evaluator/internal/rules"
)

// ---- stub bodies ----

// stubMacro: todo!() and unimplemented!() always; panic! with a
// not-implemented message. unreachable!() is a claim that the path cannot
// happen, not missing work.
func stubMacro(f *rules.File, n *sitter.Node) bool {
	switch macroName(f, n) {
	case "todo", "unimplemented":
		return true
	case "panic":
		return rules.MarkedLiteral(f, n, "string_literal")
	}
	return false
}

func stubBody(c *rules.Context) {
	c.EachNode(true, []string{"function_item"}, func(f *rules.File, n *sitter.Node) {
		body := n.ChildByFieldName("body")
		if body == nil || lrust.InTest(n, f.Source()) {
			return
		}
		stmts := rules.Code(body)
		switch {
		case len(stmts) == 0 && rules.TodoOnly(f, body, stmts):
		case len(stmts) == 1 && stubMacro(f, statement(stmts[0])):
		default:
			return
		}
		c.ReportStub(f, rules.Stub{Decl: n, Body: body, Stmts: stmts}, symbol(f, n))
	})
}

// ---- configuration keys ----

func undeclaredKey(c *rules.Context) { rules.UndeclaredKeys(c, fileKeyReads) }

// fileKeyReads are a file's environment reads by literal name outside test
// code: std::env::var("K"), env::var_os("K"), env!("K"), option_env!("K")
// (cached by content).
func fileKeyReads(f *rules.File) []rules.KeyRead {
	return f.Memo("rs:keyreads", func() any {
		var out []rules.KeyRead
		if !strings.Contains(string(f.Source()), "env") {
			return out
		}
		rules.Walk(f.Root(), func(n *sitter.Node) bool {
			if lrust.TestItem(n, f.Source()) && n.Kind() != "use_declaration" {
				return false
			}
			if k := envRead(f, n); k != "" {
				out = append(out, rules.KeyRead{Key: k, Symbol: symbol(f, n), Line: rules.Line(n)})
			}
			return true
		})
		return out
	}).([]rules.KeyRead)
}

// envRead is the literal key an environment read names, or "".
func envRead(f *rules.File, n *sitter.Node) string {
	var lit *sitter.Node
	switch n.Kind() {
	case "call_expression":
		segs := lrust.Segments(n.ChildByFieldName("function"), f.Source())
		if len(segs) < 2 || segs[len(segs)-2] != "env" || segs[len(segs)-1] != "var" && segs[len(segs)-1] != "var_os" {
			return ""
		}
		if as := rules.Named(n.ChildByFieldName("arguments")); len(as) > 0 {
			lit = as[0]
		}
	case "macro_invocation":
		if name := macroName(f, n); name != "env" && name != "option_env" {
			return ""
		}
		if as := args(n); len(as) > 0 && len(as[0]) == 1 {
			lit = as[0][0]
		}
	}
	if lit == nil || lit.Kind() != "string_literal" {
		return ""
	}
	return strings.Trim(f.Text(lit), `"`)
}
