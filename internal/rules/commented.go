package rules

import (
	"fmt"
	"regexp"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"
)

// Commented-out code is told from prose by the language's own grammar: a
// comment's text, tried at the top level of a file, in a function body and
// in a class body, must parse without a syntax error. Prose rarely does,
// since words side by side are not an expression; what does parse is
// filtered: text without any of ; { } ( ) = [ ] := => -> (a word or two),
// a label ("Note: ...", "TODO: fix()", a URL's "https:"), and a word
// followed by a space and a parenthesis ("Retry (once)"), which formatters
// never write in code. Adjacent line comments are read as one group, and in
// a group that is not code as a whole the longest runs of lines that are
// are found, except in a doc comment directly above a declaration, whose
// code examples are part of its prose.

// CodeComments is how a language parses comment text as code.
type CodeComments struct {
	Parse func([]byte) (*sitter.Tree, error)
	// Wraps are the contexts (prefix, suffix) a comment's text is parsed in.
	Wraps  [][2]string
	Symbol SymbolOf
	// ProseKinds are node kinds whose presence in a parse means prose
	// (Kotlin's infix calls: `the server keeps it` is a chain of them).
	ProseKinds []string
	// TabDoc: a line comment whose marker is followed by a tab is a doc
	// comment's code block (gofmt writes them so), not commented-out code.
	TabDoc bool
}

var (
	codeChars = regexp.MustCompile(`[;{}()=\[\]]|:=|=>|->`)
	// proseParen: a word, a space, then a parenthesis. Keywords that take a
	// parenthesized part are code.
	proseParen   = regexp.MustCompile(`\b([A-Za-z_]\w*) \(`)
	parenKeyword = map[string]bool{"if": true, "for": true, "while": true, "switch": true, "catch": true, "return": true, "function": true,
		"func": true, "fn": true, "when": true, "match": true, "foreach": true, "using": true, "lock": true, "typeof": true, "sizeof": true,
		"nameof": true, "await": true, "yield": true, "throw": true, "new": true, "in": true, "of": true, "and": true, "or": true, "not": true,
		"is": true, "as": true, "else": true, "do": true, "fixed": true, "checked": true, "unchecked": true, "default": true, "case": true,
		"go": true, "defer": true, "async": true, "const": true, "let": true, "var": true, "val": true, "init": true, "get": true, "set": true}
	proseLabel = regexp.MustCompile(`^\s*[A-Za-z][\w-]*:\s`)
	proseWord  = regexp.MustCompile(`^[A-Za-z]+[,.]?$`)
	// keywords of the supported languages that run together in code
	// (public static async Task, pub async fn, private suspend fun).
	keywords = map[string]bool{"public": true, "private": true, "protected": true, "internal": true, "static": true, "async": true,
		"await": true, "override": true, "virtual": true, "abstract": true, "sealed": true, "partial": true, "readonly": true, "const": true,
		"export": true, "default": true, "function": true, "class": true, "interface": true, "struct": true, "enum": true, "record": true,
		"void": true, "return": true, "new": true, "var": true, "let": true, "val": true, "fun": true, "fn": true, "func": true, "pub": true,
		"mut": true, "impl": true, "suspend": true, "inline": true, "data": true, "object": true, "companion": true, "open": true,
		"extern": true, "unsafe": true, "type": true, "declare": true, "else": true, "if": true, "is": true, "as": true, "in": true,
		"out": true, "ref": true, "this": true, "self": true, "super": true, "throw": true, "throws": true, "go": true, "defer": true,
		"package": true, "namespace": true, "using": true, "import": true, "use": true, "from": true, "extends": true, "implements": true}
)

// plainWords reports four words in a row that are not keywords: prose.
func plainWords(text string) bool {
	for _, line := range strings.Split(text, "\n") {
		run := 0
		for _, w := range strings.Fields(line) {
			if proseWord.MatchString(w) && !keywords[strings.TrimRight(w, ",.")] {
				if run++; run == 4 {
					return true
				}
			} else {
				run = 0
			}
		}
	}
	return false
}

// commentLines is a comment's text without its markers, one entry per
// line, and whether it is a doc comment (///, //!, /**, GDScript's ##). With tabDoc, a
// `//<tab>` line is a doc code block and reads as blank.
func commentLines(text string, tabDoc bool) (lines []string, doc bool) {
	switch {
	case strings.HasPrefix(text, "///") || strings.HasPrefix(text, "//!") || strings.HasPrefix(text, "/**") && text != "/**/":
		return nil, true
	case tabDoc && strings.HasPrefix(text, "//\t"):
		return []string{""}, false
	case strings.HasPrefix(text, "//"):
		l := strings.TrimPrefix(text, "//")
		return []string{strings.TrimPrefix(l, " ")}, false
	case strings.HasPrefix(text, "##"):
		return nil, true
	case strings.HasPrefix(text, "#"):
		return []string{strings.TrimPrefix(strings.TrimPrefix(text, "#"), " ")}, false
	case strings.HasPrefix(text, "/*"):
		body := strings.TrimSuffix(strings.TrimPrefix(text, "/*"), "*/")
		for _, l := range strings.Split(body, "\n") {
			t := strings.TrimLeft(l, " \t")
			if strings.HasPrefix(t, "* ") || t == "*" {
				t = strings.TrimPrefix(strings.TrimPrefix(t, "*"), " ")
				l = t
			}
			lines = append(lines, strings.TrimRight(l, " \t\r"))
		}
		return lines, false
	}
	return nil, false
}

// commentGroup is one comment, or line comments in one column with only
// blank lines between them.
type commentGroup struct {
	nodes []*sitter.Node // a node per line for line comments (a blank line: the comment after it)
	lines []string
	block bool
}

func (g *commentGroup) at(line int) *sitter.Node {
	if g.block {
		return g.nodes[0]
	}
	return g.nodes[line]
}

// commentGroups are a file's comments, line comments in one column merged
// across blank lines; doc comments, tool directives and comments after code
// on their line left out.
func (cc CodeComments) commentGroups(f *File) []*commentGroup {
	var out []*commentGroup
	var last *sitter.Node
	src := f.Source()
	Walk(f.Root(), func(n *sitter.Node) bool {
		if !IsComment(n.Kind()) {
			return true
		}
		text := strings.TrimSpace(f.Text(n))
		lines, doc := commentLines(text, cc.TabDoc)
		if doc || len(lines) == 0 || Inline(f, n) || Tooling(CommentBody(text)) {
			last = nil
			return false
		}
		block := !strings.HasPrefix(text, "//") && !strings.HasPrefix(text, "#") // # is GDScript's line comment
		g := tail(out)
		if !block && last != nil && g != nil && !g.block && last.StartPosition().Column == n.StartPosition().Column &&
			strings.TrimSpace(string(src[last.EndByte():n.StartByte()])) == "" {
			for gap := last.EndPosition().Row + 1; gap < n.StartPosition().Row; gap++ {
				g.nodes, g.lines = append(g.nodes, n), append(g.lines, "")
			}
			g.nodes, g.lines = append(g.nodes, n), append(g.lines, lines...)
		} else {
			out = append(out, &commentGroup{nodes: []*sitter.Node{n}, lines: lines, block: block})
		}
		last = n
		if block {
			last = nil
		}
		return false
	})
	return out
}

func tail(gs []*commentGroup) *commentGroup {
	if len(gs) == 0 {
		return nil
	}
	return gs[len(gs)-1]
}

// docAbove reports a group directly above a declaration.
func docAbove(g *commentGroup) bool {
	end := g.nodes[len(g.nodes)-1]
	next := end.NextNamedSibling()
	if next != nil && next.Kind() == "export_statement" {
		if d := next.ChildByFieldName("declaration"); d != nil {
			next = d
		}
	}
	return next != nil && next.StartPosition().Row <= end.EndPosition().Row+1 && declarationKind(next.Kind())
}

// trailing is a comment at the end of a line of code, or a whole line
// that is a comment (commented-out code keeps its own comments).
var trailing = regexp.MustCompile(`(?m)(?:^|\s)//.*$`)

// readsAsCode reports comment text that has code characters and is not
// prose by the checks below (no parse): commented-out code, for rules that
// read comments as prose.
func readsAsCode(text string) bool { return codeChars.MatchString(text) && !prose(text) }

// prose rules out text that parses but reads as words. Comments inside it
// are not read.
func prose(text string) bool {
	text = quoted.ReplaceAllString(trailing.ReplaceAllString(text, ""), `""`)
	if !codeChars.MatchString(text) || proseLabel.MatchString(text) || plainWords(text) {
		return true
	}
	for _, m := range proseParen.FindAllStringSubmatch(text, -1) {
		if !parenKeyword[m[1]] {
			return true
		}
	}
	return false
}

// parses reports text that is code in one of the language's contexts.
func (cc CodeComments) parses(text string) bool {
	if prose(text) {
		return false
	}
	for _, w := range cc.Wraps {
		tree, err := cc.Parse([]byte(w[0] + text + w[1]))
		if err != nil {
			continue
		}
		root := tree.RootNode()
		ok := !root.HasError() && !Contains(root, append([]string{"labeled_statement"}, cc.ProseKinds...)...)
		tree.Close()
		if ok {
			return true
		}
	}
	return false
}

// maxRunSearch caps the lines searched for runs of code at once: a longer
// group is searched paragraph by paragraph.
const maxRunSearch = 60

// codeRuns are the parts of a group that parse as code, as [start, end)
// line ranges: the whole group, or (unless it documents a declaration) the
// longest runs that do, each starting and ending on a line with a code
// character, so a line of prose next to code is not counted with it.
func (cc CodeComments) codeRuns(g *commentGroup) [][2]int {
	n := len(g.lines)
	if cc.parses(strings.Join(g.lines, "\n")) {
		return [][2]int{{0, n}}
	}
	if docAbove(g) {
		return nil
	}
	if n <= maxRunSearch {
		return cc.runs(g.lines, 0, n)
	}
	var out [][2]int
	for _, p := range paragraphs(g.lines) {
		if p[1]-p[0] <= maxRunSearch {
			out = append(out, cc.runs(g.lines, p[0], p[1])...)
		} else if cc.parses(strings.Join(g.lines[p[0]:p[1]], "\n")) {
			out = append(out, p)
		}
	}
	return out
}

// midSentence: a line of prose that the next line continues.
var midSentence = regexp.MustCompile(`[A-Za-z,]$`)

// runs finds the longest runs of code in lines[from:to]. A run that opens
// with a parenthesis cannot start right after a line that ends
// mid-sentence: that is the sentence going on ("the seeded target\n
// (orders/eu/seeded-target);"). Code under a line of prose ("TODO: restore\n
// x = load();") is still code.
func (cc CodeComments) runs(lines []string, from, to int) [][2]int {
	codeLine := func(i int) bool { return codeChars.MatchString(lines[i]) }
	var out [][2]int
	for i := from; i < to; i++ {
		if !codeLine(i) || i > from && strings.HasPrefix(strings.TrimSpace(lines[i]), "(") && midSentence.MatchString(strings.TrimSpace(lines[i-1])) {
			continue
		}
		for j := to; j > i; j-- {
			if codeLine(j-1) && cc.parses(strings.Join(lines[i:j], "\n")) {
				out = append(out, [2]int{i, j})
				i = j - 1
				break
			}
		}
	}
	return out
}

// paragraphs are runs of non-blank lines: [start, end) indexes.
func paragraphs(lines []string) [][2]int {
	var out [][2]int
	start := -1
	for i, l := range append(lines, "") {
		blank := strings.TrimSpace(l) == ""
		switch {
		case !blank && start < 0:
			start = i
		case blank && start >= 0:
			out = append(out, [2]int{start, i})
			start = -1
		}
	}
	return out
}

// codeIn is the code lines of a group's runs: how many, and their text.
func codeIn(g *commentGroup, runs [][2]int) (n int, code string) {
	for _, r := range runs {
		for _, l := range g.lines[r[0]:r[1]] {
			if t := strings.TrimSpace(l); t != "" {
				n++
				code += t + "\n"
			}
		}
	}
	return n, code
}

// CommentedOutCode reports comments that hold code: one finding per comment
// group, at its first line of code.
func CommentedOutCode(c *Context, cc CodeComments) {
	for _, f := range c.Files {
		for _, g := range cc.commentGroups(f) {
			runs := cc.codeRuns(g)
			if len(runs) == 0 {
				continue
			}
			n, code := codeIn(g, runs)
			lines := "a line"
			if n > 1 {
				lines = fmt.Sprintf("%d lines", n)
			}
			at := g.at(runs[0][0])
			c.At(f, at, cc.Symbol(f, at), "commented-out:"+Hash(code),
				fmt.Sprintf("%s of commented-out code (`%s`): delete it, version control keeps the old version; if it shows an example, say so in prose around it", lines, Norm(strings.SplitN(code, "\n", 2)[0])), "")
		}
	}
}
