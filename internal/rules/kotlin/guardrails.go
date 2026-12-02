package kotlin

import (
	"bytes"
	"path"
	"regexp"
	"strconv"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	lkt "github.com/cameron/code-evaluator/internal/lang/kotlin"
	"github.com/cameron/code-evaluator/internal/rules"
)

// ---- guardrails: suppression directives ----

var suppressAnnotations = map[string]string{"Suppress": "@Suppress", "kotlin.Suppress": "@Suppress",
	"SuppressWarnings": "@SuppressWarnings", "java.lang.SuppressWarnings": "@SuppressWarnings"}

var (
	noinspectionRe = regexp.MustCompile(`^//\s*noinspection\s+(.*)$`)
	ktlintRe       = regexp.MustCompile(`^(?://|/\*)\s*ktlint-(disable|enable)\b([^*]*)`)
)

func suppressionDirective(c *rules.Context) {
	for _, f := range c.Files {
		src := f.Source()
		if !bytes.Contains(src, []byte("Suppress")) && !bytes.Contains(src, []byte("noinspection")) && !bytes.Contains(src, []byte("ktlint-")) {
			continue
		}
		trailing := trailingComments(f)
		var ktlint []*sitter.Node
		rules.Walk(f.Root(), func(n *sitter.Node) bool {
			switch n.Kind() {
			case "annotation", "file_annotation":
				suppressAnnotation(c, f, n, trailing)
			case "line_comment", "block_comment":
				if m := noinspectionRe.FindStringSubmatch(f.Text(n)); m != nil {
					scope, target := nextScope(f, n)
					c.ReportDirective(f, n, symbol(f, target), rules.Directive{Kind: "//noinspection", Tool: "IntelliJ inspections", Scope: scope, Rules: inspections(m[1])})
				}
				if ktlintRe.MatchString(f.Text(n)) {
					ktlint = append(ktlint, n)
				}
				return false
			}
			return true
		})
		ktlintDirectives(c, f, ktlint)
	}
}

// trailingComments maps a line (0-based row) to the comment that ends it,
// for reasons written after an annotation.
func trailingComments(f *rules.File) map[uint]*sitter.Node {
	out := map[uint]*sitter.Node{}
	rules.Walk(f.Root(), func(n *sitter.Node) bool {
		if n.Kind() == "line_comment" && rules.Inline(f, n) {
			out[n.StartPosition().Row] = n
		}
		return true
	})
	return out
}

// suppressAnnotation reports @Suppress, @file:Suppress and
// @SuppressWarnings with the names they list.
func suppressAnnotation(c *rules.Context, f *rules.File, n *sitter.Node, trailing map[uint]*sitter.Node) {
	typ, argList, target := annotationParts(n)
	kind := suppressAnnotations[f.Text(typ)]
	if kind == "" {
		return
	}
	var names []string
	rules.Walk(argList, func(s *sitter.Node) bool {
		if s.Kind() == "string_literal" {
			names = append(names, strings.Trim(f.Text(s), `"`))
			return false
		}
		return true
	})
	scope := rules.ScopeFile
	if n.Kind() == "file_annotation" {
		kind = strings.Replace(kind, "@", "@file:", 1)
	} else {
		scope = rules.ScopeLine
		if target.EndPosition().Row > codeStart(target) {
			scope = rules.ScopeBlock
		}
	}
	reason := ""
	if cm := trailing[n.EndPosition().Row]; cm != nil && cm.StartByte() > n.EndByte() {
		reason = rules.CommentBody(f.Text(cm))
	}
	c.ReportDirective(f, n, symbol(f, target), rules.Directive{Kind: kind, Tool: suppressTool(names), Scope: scope, Rules: names, Reason: reason})
}

// annotationParts are an annotation's type, its argument list and what it
// applies to: the declaration whose modifiers hold it, the declaration the
// grammar detached it from (lkt.DetachedAnnotation), or the annotated
// expression. The type is nil for an annotation without arguments.
func annotationParts(n *sitter.Node) (typ, argList, target *sitter.Node) {
	if inv := firstOf(n, "constructor_invocation"); inv != nil {
		typ, argList = firstOf(inv, "user_type"), firstOf(inv, "value_arguments")
	}
	target = n
	switch p := n.Parent(); {
	case p == nil:
	case p.Kind() == "modifiers" && p.Parent() != nil:
		target = p.Parent()
	case lkt.DetachedAnnotation(p) != nil:
		typ, argList, target = firstOf(n, "user_type"), rules.Named(p)[1], lkt.DetachedAnnotation(p)
	default:
		target = p
	}
	return typ, argList, target
}

// codeStart is the row a declaration's code starts on, after its
// modifiers (annotations) and comments.
func codeStart(n *sitter.Node) uint {
	for i := uint(0); i < n.ChildCount(); i++ {
		if c := n.Child(i); c.Kind() != "modifiers" && !rules.IsComment(c.Kind()) {
			return c.StartPosition().Row
		}
	}
	return n.StartPosition().Row
}

// suppressTool names what a @Suppress list silences.
func suppressTool(names []string) string {
	ktlint, detekt := 0, 0
	for _, n := range names {
		switch {
		case strings.HasPrefix(n, "ktlint"):
			ktlint++
		case strings.HasPrefix(n, "detekt"):
			detekt++
		}
	}
	switch {
	case len(names) > 0 && ktlint == len(names):
		return "ktlint rules"
	case len(names) > 0 && detekt == len(names):
		return "detekt rules"
	case ktlint+detekt > 0:
		return "compiler warnings, inspections and lint rules"
	}
	return "compiler warnings and inspections"
}

// inspections splits a //noinspection list; ALL names every inspection.
func inspections(list string) []string {
	var out []string
	for _, s := range strings.FieldsFunc(list, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' }) {
		if s != "ALL" {
			out = append(out, s)
		}
	}
	return out
}

// nextScope is what a comment directive on its own line governs: the next
// declaration or statement (a block when it spans lines). A trailing one
// governs its line.
func nextScope(f *rules.File, n *sitter.Node) (string, *sitter.Node) {
	if rules.Inline(f, n) {
		return rules.ScopeLine, n
	}
	next := n.NextNamedSibling()
	for next != nil && rules.IsComment(next.Kind()) {
		next = next.NextNamedSibling()
	}
	switch {
	case next == nil:
		return rules.ScopeLine, n
	case next.EndPosition().Row > next.StartPosition().Row:
		return rules.ScopeBlock, next
	}
	return rules.ScopeLine, next
}

// ktlintDirectives reports // ktlint-disable comments (ktlint 0.x): one
// trailing code covers its line; one on its own line runs to a
// ktlint-enable that names one of its rules (or none), else to the end of
// the file, which is the whole file when no code comes before it.
func ktlintDirectives(c *rules.Context, f *rules.File, comments []*sitter.Node) {
	for i, n := range comments {
		m := ktlintRe.FindStringSubmatch(f.Text(n))
		if m[1] != "disable" {
			continue
		}
		names := strings.Fields(m[2])
		scope := rules.ScopeLine
		if !rules.Inline(f, n) {
			enabled := false
			for _, later := range comments[i+1:] {
				lm := ktlintRe.FindStringSubmatch(f.Text(later))
				enabled = enabled || lm[1] == "enable" && !rules.Inline(f, later) && rules.Restores(names, strings.Fields(lm[2]))
			}
			scope = rules.RegionScope(f, n, enabled)
		}
		c.ReportDirective(f, n, symbol(f, n), rules.Directive{Kind: "ktlint-disable", Tool: "ktlint rules", Scope: scope, Rules: names})
	}
}

// ---- guardrails: relaxed configuration ----

// relaxedConfig reports what committed Kotlin analysis configuration turns
// off: detekt rules, ktlint rules in .editorconfig, Android lint checks, and
// warning and failure switches in Gradle build files.
func relaxedConfig(c *rules.Context) {
	for _, p := range c.AllPaths {
		if strings.Contains("/"+p, "/build/") || strings.Contains(p, "testdata/") {
			continue
		}
		var read func(*rules.Context, string, []byte)
		switch b := path.Base(p); {
		case strings.HasPrefix(b, "detekt") && (path.Ext(b) == ".yml" || path.Ext(b) == ".yaml"):
			read = detektConfig
		case b == ".editorconfig":
			read = editorConfig
		case b == "lint.xml":
			read = lintXML
		case b == "build.gradle" || b == "build.gradle.kts":
			read = gradleBuild
		default:
			continue
		}
		if data, err := c.ReadFile(p); err == nil {
			read(c, p, data)
		}
	}
}

func relaxed(c *rules.Context, p string, line int, key, msg string) {
	c.Report(rules.Finding{File: p, Line: line, Key: key, Message: msg})
}

// detektSections are top-level keys of a detekt config that are not rule
// sets.
var detektSections = map[string]bool{"build": true, "config": true, "processors": true, "console-reports": true, "output-reports": true}

// detektConfig reads a detekt YAML config by indentation: `active: false`
// directly under a rule set or a rule, and build.maxIssues above 0.
func detektConfig(c *rules.Context, p string, data []byte) {
	var y yamlPath
	for i, raw := range strings.Split(string(data), "\n") {
		path, k, v, ok := y.line(raw)
		if !ok {
			continue
		}
		dotted := strings.Join(path, ".")
		switch {
		case k == "active" && v == "false" && len(path) == 1 && !detektSections[dotted]:
			relaxed(c, p, i+1, "detekt:"+dotted, "detekt config turns the rule set "+dotted+" off (active: false)")
		case k == "active" && v == "false" && len(path) == 2 && !detektSections[path[0]]:
			relaxed(c, p, i+1, "detekt:"+dotted, "detekt config turns the rule "+dotted+" off (active: false)")
		case k == "maxIssues" && dotted == "build" && positive(v):
			relaxed(c, p, i+1, "detekt:build.maxIssues", "detekt config lets the build pass with up to "+v+" issues (build.maxIssues)")
		}
	}
}

func positive(v string) bool {
	n, err := strconv.Atoi(v)
	return err == nil && n > 0
}

// yamlPath follows the keys of a block-mapping YAML file line by line, by
// indentation (sequences, flow collections and anchors are not followed).
type yamlPath struct {
	keys    []string
	indents []int
}

// line reads one line: the keys of the mappings it is in, its key and its
// value (quotes and comment removed); ok is false for a line without a key.
func (y *yamlPath) line(raw string) (path []string, key, value string, ok bool) {
	l := rules.StripYAMLComment(raw)
	t := strings.TrimSpace(l)
	if t == "" || strings.HasPrefix(t, "- ") || t == "---" {
		return nil, "", "", false
	}
	indent := len(l) - len(strings.TrimLeft(l, " "))
	for len(y.indents) > 0 && y.indents[len(y.indents)-1] >= indent {
		y.keys, y.indents = y.keys[:len(y.keys)-1], y.indents[:len(y.indents)-1]
	}
	key, value, ok = strings.Cut(t, ":")
	if !ok {
		return nil, "", "", false
	}
	key, value = strings.TrimSpace(key), strings.Trim(strings.TrimSpace(value), `"'`)
	path = append([]string(nil), y.keys...)
	if value == "" {
		y.keys, y.indents = append(y.keys, key), append(y.indents, indent)
	}
	return path, key, value, true
}

// editorConfig reads ktlint switches from .editorconfig: ktlint_* =
// disabled, and the disabled_rules lists of ktlint 0.x.
func editorConfig(c *rules.Context, p string, data []byte) {
	for i, l := range strings.Split(string(data), "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(l), "=")
		if !ok || strings.HasPrefix(strings.TrimSpace(l), "#") || strings.HasPrefix(strings.TrimSpace(l), ";") {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		switch {
		case strings.HasPrefix(k, "ktlint_") && v == "disabled" && k != "ktlint_code_style":
			rule := strings.Replace(strings.TrimPrefix(k, "ktlint_"), "_", ":", 1)
			relaxed(c, p, i+1, "ktlint:"+rule, ".editorconfig turns ktlint "+rule+" off ("+k+" = disabled)")
		case k == "disabled_rules" || k == "ktlint_disabled_rules":
			for _, r := range strings.Split(v, ",") {
				if r = strings.TrimSpace(r); r != "" {
					relaxed(c, p, i+1, "ktlint:"+r, ".editorconfig turns the ktlint rule "+r+" off ("+k+")")
				}
			}
		}
	}
}

// xmlComments are XML comments, which configure nothing.
var xmlComments = regexp.MustCompile(`(?s)<!--.*?-->`)

// blankRune blanks a character but keeps line breaks.
func blankRune(r rune) rune {
	if r == '\n' {
		return r
	}
	return ' '
}

var lintIgnoreRe = regexp.MustCompile(`<issue\s+[^>]*\bid\s*=\s*"([^"]+)"[^>]*\bseverity\s*=\s*"ignore"|<issue\s+[^>]*\bseverity\s*=\s*"ignore"[^>]*\bid\s*=\s*"([^"]+)"`)

// lintXML reads Android lint.xml issues set to severity ignore.
func lintXML(c *rules.Context, p string, data []byte) {
	data = xmlComments.ReplaceAllFunc(data, func(m []byte) []byte { return bytes.Map(blankRune, m) })
	for _, m := range lintIgnoreRe.FindAllSubmatchIndex(data, -1) {
		id := ""
		for g := 2; g < len(m); g += 2 {
			if m[g] >= 0 {
				id = string(data[m[g]:m[g+1]])
			}
		}
		relaxed(c, p, bytes.Count(data[:m[0]], []byte{'\n'})+1, "lint:"+id, "Android lint config turns the check "+id+" off (severity ignore)")
	}
}

// gradleSwitches are build settings that turn warnings or failures off.
var gradleSwitches = []struct {
	re       *regexp.Regexp
	key, msg string
}{
	{regexp.MustCompile(`\bsuppressWarnings\s*(?:=|\.set\(|\s)\s*true\b`), "suppressWarnings", "turns every Kotlin compiler warning off (suppressWarnings = true)"},
	{regexp.MustCompile(`\ballWarningsAsErrors\s*(?:=|\.set\(|\s)\s*false\b`), "allWarningsAsErrors", "sets allWarningsAsErrors to false: compiler warnings do not fail the build"},
	{regexp.MustCompile(`\bignoreFailures\s*(?:=|\.set\(|\s)\s*true\b`), "ignoreFailures", "sets ignoreFailures = true: the check's failures do not fail the build"},
	{regexp.MustCompile(`\b(?:is)?[aA]bortOnError\s*(?:=|\s)\s*false\b`), "abortOnError", "sets abortOnError = false: Android lint errors do not fail the build"},
}

var lintDisableRe = regexp.MustCompile(`\bdisable\s*(?:\+=|\.add(?:All)?\(|\(|\s)\s*(?:setOf\(|listOf\()?\s*((?:["'][\w-]+["']\s*,?\s*)+)`)
var quotedRe = regexp.MustCompile(`["']([\w-]+)["']`)

// gradleBuild reads warning and failure switches and Android lint disable
// lists from a Gradle build file.
func gradleBuild(c *rules.Context, p string, data []byte) {
	lineAt := func(i int) int { return bytes.Count(data[:i], []byte{'\n'}) + 1 }
	noComments, code := lkt.GradleText(data) // settings in comments and strings are not active
	for _, s := range gradleSwitches {
		for _, m := range s.re.FindAllIndex(code, -1) {
			relaxed(c, p, lineAt(m[0]), "gradle:"+s.key, "Gradle build "+s.msg)
		}
	}
	for _, m := range lintDisableRe.FindAllSubmatchIndex(noComments, -1) {
		if code[m[0]] == ' ' {
			continue // inside a string
		}
		for _, q := range quotedRe.FindAllSubmatch(noComments[m[2]:m[3]], -1) {
			id := string(q[1])
			relaxed(c, p, lineAt(m[0]), "lint:"+id, "Android lint config turns the check "+id+" off (disable)")
		}
	}
}
