package csharp

import (
	"bytes"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/rules"
)

// ---- configuration keys ----

func undeclaredKey(c *rules.Context) { rules.UndeclaredKeys(c, fileKeyReads) }

// fileKeyReads are a file's Environment.GetEnvironmentVariable calls with a
// literal key, cached by content.
func fileKeyReads(f *rules.File) []rules.KeyRead {
	return f.Memo("cs:keyreads", func() any {
		var out []rules.KeyRead
		if !bytes.Contains(f.Source(), []byte("GetEnvironmentVariable")) {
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

// envRead is the literal key of [System.]Environment.GetEnvironmentVariable("K").
func envRead(f *rules.File, n *sitter.Node) string {
	on, name, ok := rules.MemberCall(f, n, "invocation_expression", "member_access_expression", "expression", "name")
	if !ok || name != "GetEnvironmentVariable" || on != "Environment" && on != "System.Environment" {
		return ""
	}
	args := rules.Named(n.ChildByFieldName("arguments"))
	if len(args) == 0 || args[0].NamedChildCount() == 0 {
		return ""
	}
	switch lit := args[0].NamedChild(0); lit.Kind() {
	case "string_literal":
		return strings.Trim(f.Text(lit), `"`)
	case "verbatim_string_literal":
		return strings.TrimSuffix(strings.TrimPrefix(f.Text(lit), `@"`), `"`)
	}
	return ""
}
