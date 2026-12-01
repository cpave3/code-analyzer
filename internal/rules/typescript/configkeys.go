package typescript

import (
	"bytes"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/rules"
)

// ---- configuration keys ----

func undeclaredKey(c *rules.Context) { rules.UndeclaredKeys(c, fileKeyReads) }

// fileKeyReads are a file's process.env and import.meta.env reads with a
// literal key, cached by content.
func fileKeyReads(f *rules.File) []rules.KeyRead {
	return f.Memo("ts:keyreads", func() any {
		var out []rules.KeyRead
		if src := f.Source(); !bytes.Contains(src, []byte(".env")) {
			return out
		}
		rules.Walk(f.Root(), func(n *sitter.Node) bool {
			if k := envRead(f, n); k != "" {
				out = append(out, rules.KeyRead{Key: k, Symbol: symbol(f, n), Line: rules.Line(n)})
			}
			return true
		})
		return out
	}).([]rules.KeyRead)
}

// envRead is the literal key of process.env.K, process.env["K"] or
// import.meta.env.K ("" otherwise).
func envRead(f *rules.File, n *sitter.Node) string {
	switch n.Kind() {
	case "member_expression":
		if envObject(f, n.ChildByFieldName("object")) {
			return f.Text(n.ChildByFieldName("property"))
		}
	case "subscript_expression":
		index := n.ChildByFieldName("index")
		if envObject(f, n.ChildByFieldName("object")) && index != nil && index.Kind() == "string" {
			return strings.Trim(f.Text(index), `"'`)
		}
	}
	return ""
}

func envObject(f *rules.File, n *sitter.Node) bool {
	t := strings.Join(strings.Fields(f.Text(n)), "")
	return t == "process.env" || t == "import.meta.env"
}
