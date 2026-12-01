package golang

import (
	"bytes"
	"path"
	"regexp"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/model"
	"github.com/cameron/code-evaluator/internal/rules"
)

// ---- guardrails ----

// nolintRe matches a golangci-lint directive comment: //nolint, //nolint:a,b,
// and the explanation after it (usually after a second //).
var nolintRe = regexp.MustCompile(`^//\s?nolint(?::([\w-]+(?:,\s*[\w-]+)*))?(?:$|[\s/])(.*)$`)

func suppressionDirective(c *rules.Context) {
	for _, f := range c.Files {
		if !bytes.Contains(f.Source(), []byte("nolint")) {
			continue
		}
		rules.Walk(f.Root(), func(n *sitter.Node) bool {
			if n.Kind() != "comment" {
				return true
			}
			if m := nolintRe.FindStringSubmatch(f.Text(n)); m != nil {
				scope, target := nolintScope(f, n)
				c.ReportDirective(f, n, funcName(f, target), rules.Directive{Kind: "//nolint", Tool: "golangci-lint linters",
					Scope: scope, Rules: linters(m[1]), Reason: strings.TrimSpace(strings.TrimLeft(m[2], "/ "))})
			}
			return false
		})
	}
}

// linters splits a nolint list; "all" names every linter.
func linters(list string) []string {
	var out []string
	for _, l := range strings.Split(list, ",") {
		if l = strings.TrimSpace(l); l != "" && l != "all" {
			out = append(out, l)
		}
	}
	return out
}

// nolintScope is what a nolint comment governs, as golangci-lint applies it:
// its own line when it trails code; the whole file above the package clause;
// otherwise the next declaration or statement.
func nolintScope(f *rules.File, n *sitter.Node) (string, *sitter.Node) {
	if rules.Inline(f, n) {
		return rules.ScopeLine, n
	}
	next := n.NextNamedSibling()
	for next != nil && next.Kind() == "comment" {
		next = next.NextNamedSibling()
	}
	switch {
	case next == nil:
		return rules.ScopeLine, n
	case next.Kind() == "package_clause":
		return rules.ScopeFile, n
	case next.EndPosition().Row > next.StartPosition().Row:
		return rules.ScopeBlock, next
	}
	return rules.ScopeLine, next
}

// relaxedConfig reports the linters a committed golangci-lint YAML config
// lists under linters.disable.
func relaxedConfig(c *rules.Context) {
	for _, p := range c.AllPaths {
		if b := path.Base(p); b != ".golangci.yml" && b != ".golangci.yaml" || strings.Contains(p, "vendor/") || strings.Contains(p, "testdata/") {
			continue
		}
		data, err := c.ReadFile(p)
		if err != nil {
			continue
		}
		disabled, ok := golangciDisabled(data)
		if !ok {
			c.Diagnose(model.Diagnostic{Severity: model.SevInfo, Code: "golangci_unread", File: p,
				Message: "linters.disable is written in YAML this reader does not follow (several documents, a flow mapping, an anchor, alias or tag); its disabled linters are not reported"})
			continue
		}
		for _, d := range disabled {
			c.Report(rules.Finding{File: p, Line: d.line, Key: "golangci:disable|" + d.name,
				Message: "golangci-lint config turns the linter " + d.name + " off (linters.disable)"})
		}
	}
}

type disabledLinter struct {
	name string
	line int
}

// golangciDisabled reads the linters under linters.disable in a golangci-lint
// YAML config (v1 or v2), as a block or one-line flow sequence, with comments
// and quotes. Nothing else in the file is interpreted. ok is false when the
// path to that list uses YAML this does not follow (several documents, flow
// mappings, anchors, aliases, tags), so nothing is guessed.
func golangciDisabled(data []byte) (out []disabledLinter, ok bool) {
	y := yamlLines(strings.Split(string(data), "\n"))
	if y.documents() > 1 {
		return nil, false
	}
	at, indent := y.child(-1, -1, "linters")
	if at < 0 {
		return nil, true
	}
	if y.value(at) != "" {
		return nil, false // linters: {...} or an alias
	}
	if at, indent = y.child(at, indent, "disable"); at < 0 {
		return nil, true
	}
	return y.list(at, indent)
}

// yamlLines is a YAML file read line by line, as far as golangciDisabled
// needs.
type yamlLines []string

// text is line i without its comment, and its indentation (-1 when blank).
func (y yamlLines) text(i int) (string, int) {
	l := stripYAMLComment(y[i])
	t := strings.TrimSpace(l)
	if t == "" {
		return "", -1
	}
	return t, len(l) - len(strings.TrimLeft(l, " "))
}

// value is what follows the key on line i.
func (y yamlLines) value(i int) string {
	t, _ := y.text(i)
	_, v, _ := strings.Cut(t, ":")
	return strings.TrimSpace(v)
}

// documents counts the YAML documents: a --- after content starts another.
func (y yamlLines) documents() int {
	n, content := 0, false
	for i := range y {
		switch t, ind := y.text(i); {
		case t == "---":
			content = false
		case ind >= 0 && !content:
			n, content = n+1, true
		}
	}
	return n
}

// child finds key among the entries of the mapping under line parent, which
// is indented parentIndent (-1: the top level), and returns its line and
// indentation, or -1.
func (y yamlLines) child(parent, parentIndent int, key string) (int, int) {
	want := -1
	for i := parent + 1; i < len(y); i++ {
		t, ind := y.text(i)
		switch {
		case ind < 0 || t == "---":
			continue
		case ind <= parentIndent:
			return -1, 0
		case want < 0:
			want = ind
		}
		if ind == want && strings.HasPrefix(t, key+":") {
			return i, ind
		}
	}
	return -1, 0
}

// list reads the sequence under the key on line at: one-line flow, or block
// items (indented, or at the key's own indentation).
func (y yamlLines) list(at, keyIndent int) ([]disabledLinter, bool) {
	v := y.value(at)
	if v == "" {
		return y.block(at, keyIndent)
	}
	if !strings.HasPrefix(v, "[") || !strings.HasSuffix(v, "]") {
		return nil, false // a scalar, an alias or a flow list over several lines
	}
	var out linterList
	for _, item := range strings.Split(v[1:len(v)-1], ",") {
		if !out.add(item, at+1) {
			return nil, false
		}
	}
	return out, true
}

// block reads the block sequence after line at.
func (y yamlLines) block(at, keyIndent int) ([]disabledLinter, bool) {
	var out linterList
	for i := at + 1; i < len(y); i++ {
		t, ind := y.text(i)
		item, isItem := strings.CutPrefix(t, "- ")
		if ind >= 0 && (!isItem || ind < keyIndent) {
			break
		}
		if ind >= 0 && !out.add(item, i+1) {
			return nil, false
		}
	}
	return out, true
}

type linterList []disabledLinter

// add adds a list item; false when it is not a plain linter name.
func (l *linterList) add(item string, line int) bool {
	item = strings.Trim(strings.TrimSpace(item), `"'`)
	if strings.ContainsAny(item, "&*!{}[]:") {
		return false
	}
	if item != "" {
		*l = append(*l, disabledLinter{item, line})
	}
	return true
}

// stripYAMLComment drops a # comment that is not inside quotes.
func stripYAMLComment(l string) string {
	var quote rune
	for i, r := range l {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			}
		case r == '"' || r == '\'':
			quote = r
		case r == '#' && (i == 0 || l[i-1] == ' ' || l[i-1] == '\t'):
			return l[:i]
		}
	}
	return l
}
