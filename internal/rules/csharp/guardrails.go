package csharp

import (
	"bytes"
	"regexp"
	"strings"
	"unicode"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/rules"
)

// pragmaRe reads #pragma warning disable|restore, its codes and the comment
// after them.
var pragmaRe = regexp.MustCompile(`^#\s*pragma\s+warning\s+(disable|restore)\b([^/\n]*)(?://\s*(.*))?`)

func suppressionDirective(c *rules.Context) {
	for _, f := range c.Files {
		if !bytes.Contains(f.Source(), []byte("pragma")) {
			continue
		}
		pragmas, nodes := warningPragmas(f)
		for i, m := range pragmas {
			if m[1] != "disable" {
				continue
			}
			codes, restored := warningCodes(m[2]), false
			for _, later := range pragmas[i+1:] {
				restored = restored || later[1] == "restore" && rules.Restores(codes, warningCodes(later[2]))
			}
			c.ReportDirective(f, nodes[i], symbol(f, nodes[i]), rules.Directive{Kind: "#pragma warning disable", Tool: "compiler warnings",
				Scope: rules.RegionScope(f, nodes[i], restored), Rules: codes, Reason: strings.TrimSpace(m[3])})
		}
	}
}

// warningPragmas are a file's #pragma warning directives, read by pragmaRe,
// with their nodes.
func warningPragmas(f *rules.File) (pragmas [][]string, nodes []*sitter.Node) {
	rules.Walk(f.Root(), func(n *sitter.Node) bool {
		if n.Kind() != "preproc_pragma" {
			return true
		}
		if m := pragmaRe.FindStringSubmatch(f.Text(n)); m != nil {
			pragmas, nodes = append(pragmas, m), append(nodes, n)
		}
		return false
	})
	return pragmas, nodes
}

func warningCodes(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ',' || unicode.IsSpace(r) })
}
