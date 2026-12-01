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

// viteBuiltins are the import.meta.env values Vite sets itself; no dotenv
// file declares them.
var viteBuiltins = map[string]bool{"MODE": true, "DEV": true, "PROD": true, "SSR": true, "BASE_URL": true}

// envRead is the literal key read by process.env.K, process.env["K"] or
// import.meta.env.K ("" otherwise). An assignment or delete is not a read.
func envRead(f *rules.File, n *sitter.Node) string {
	obj, key := envAccess(f, n)
	if key == "" || written(n) || obj == "import.meta.env" && viteBuiltins[key] {
		return ""
	}
	return key
}

// envAccess is the environment object and the literal key n accesses.
func envAccess(f *rules.File, n *sitter.Node) (obj, key string) {
	switch n.Kind() {
	case "member_expression":
		obj, key = envObject(f, n.ChildByFieldName("object")), f.Text(n.ChildByFieldName("property"))
	case "subscript_expression":
		if index := n.ChildByFieldName("index"); index != nil && index.Kind() == "string" {
			obj, key = envObject(f, n.ChildByFieldName("object")), strings.Trim(f.Text(index), `"'`)
		}
	}
	if obj == "" {
		return "", ""
	}
	return obj, key
}

// envObject is process.env or import.meta.env when n is one, else "".
func envObject(f *rules.File, n *sitter.Node) string {
	t := strings.Join(strings.Fields(f.Text(n)), "")
	if t == "process.env" || t == "import.meta.env" {
		return t
	}
	return ""
}

// written: n is the target of a plain assignment or of delete.
func written(n *sitter.Node) bool {
	p := n.Parent()
	switch {
	case p == nil:
		return false
	case p.Kind() == "assignment_expression":
		left := p.ChildByFieldName("left")
		return left != nil && left.Id() == n.Id()
	case p.Kind() == "unary_expression":
		op := p.ChildByFieldName("operator")
		return op != nil && op.Kind() == "delete"
	}
	return false
}
