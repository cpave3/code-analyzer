package golang

import (
	"bytes"
	"strconv"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/rules"
)

// ---- configuration keys ----

func undeclaredKey(c *rules.Context) { rules.UndeclaredKeys(c, fileKeyReads) }

// fileKeyReads are a file's os.Getenv and os.LookupEnv calls with a literal
// key, cached by content.
func fileKeyReads(f *rules.File) []rules.KeyRead {
	return f.Memo("go:keyreads", func() any {
		var out []rules.KeyRead
		if !bytes.Contains(f.Source(), []byte("os.")) {
			return out
		}
		rules.Walk(f.Root(), func(n *sitter.Node) bool {
			if k, ok := envRead(f, n); ok {
				out = append(out, rules.KeyRead{Key: k, Symbol: funcName(f, n), Line: rules.Line(n)})
			}
			return true
		})
		return out
	}).([]rules.KeyRead)
}

// envRead is the literal key of an os.Getenv or os.LookupEnv call.
func envRead(f *rules.File, n *sitter.Node) (string, bool) {
	pkg, name, ok := rules.MemberCall(f, n, "call_expression", "selector_expression", "operand", "field")
	if !ok || pkg != "os" || name != "Getenv" && name != "LookupEnv" {
		return "", false
	}
	args := rules.Named(n.ChildByFieldName("arguments"))
	if len(args) == 0 {
		return "", false
	}
	switch arg := f.Text(args[0]); args[0].Kind() {
	case "interpreted_string_literal":
		k, err := strconv.Unquote(arg)
		return k, err == nil && k != ""
	case "raw_string_literal":
		k := strings.Trim(arg, "`")
		return k, k != ""
	}
	return "", false
}
