package kotlin

import (
	"bytes"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/rules"
)

// ---- configuration keys ----

func undeclaredKey(c *rules.Context) { rules.UndeclaredKeys(c, fileKeyReads) }

// fileKeyReads are a file's System.getenv calls with a literal key, cached
// by content.
func fileKeyReads(f *rules.File) []rules.KeyRead {
	return f.Memo("kt:keyreads", func() any {
		var out []rules.KeyRead
		if !bytes.Contains(f.Source(), []byte("getenv")) {
			return out
		}
		imported := bytes.Contains(f.Source(), []byte("import java.lang.System.getenv"))
		rules.Walk(f.Root(), func(n *sitter.Node) bool {
			if k := envRead(f, n, imported); k != "" {
				out = append(out, rules.KeyRead{Key: k, Symbol: symbol(f, n), Line: rules.Line(n)})
			}
			return true
		})
		return out
	}).([]rules.KeyRead)
}

// envRead is the literal key of [java.lang.]System.getenv("K"), or of
// getenv("K") where getenv is imported.
func envRead(f *rules.File, n *sitter.Node, imported bool) string {
	nm, obj := callee(f, n)
	if nm != "getenv" || obj == nil && !imported || obj != nil && f.Text(obj) != "System" && f.Text(obj) != "java.lang.System" {
		return ""
	}
	as := args(n)
	if len(as) != 1 || as[0].Kind() != "string_literal" || !constant(f, as[0]) {
		return ""
	}
	return strings.Trim(f.Text(as[0]), `"`)
}
