package rust

import (
	"fmt"
	"path"
	"regexp"
	"strconv"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	lrust "github.com/cameron/code-evaluator/internal/lang/rust"
	"github.com/cameron/code-evaluator/internal/rules"
)

// ---- suppression attributes ----

var lintLevels = map[string]bool{"allow": true, "expect": true}

// lints reads a lint attribute's token tree: the lints it names (none for
// `warnings`, which is every lint) and its reason = "...".
func lints(f *rules.File, tt *sitter.Node) (names []string, reason string) {
	var cur []string
	flush := func() {
		if len(cur) == 0 {
			return
		}
		if cur[0] == "reason" && len(cur) >= 3 {
			reason = strings.Trim(cur[len(cur)-1], `"`)
		} else if n := strings.Join(cur, ""); n != "warnings" {
			names = append(names, n)
		}
		cur = nil
	}
	for i := uint(1); i+1 < tt.ChildCount(); i++ {
		c := tt.Child(i)
		if c.Kind() == "," {
			flush()
			continue
		}
		cur = append(cur, f.Text(c))
	}
	flush()
	return names, reason
}

// directive reads an attribute as a suppression: #[allow(..)], #[expect(..)],
// or either inside #[cfg_attr(predicate, ...)].
func directive(f *rules.File, attr *sitter.Node) (rules.Directive, bool) {
	inner := attr.Kind() == "inner_attribute_item"
	bang := ""
	if inner {
		bang = "!"
	}
	p := lrust.AttrPath(attr, f.Source())
	var a *sitter.Node
	for i := uint(0); i < attr.NamedChildCount(); i++ {
		if attr.NamedChild(i).Kind() == "attribute" {
			a = attr.NamedChild(i)
		}
	}
	tt := a.ChildByFieldName("arguments")
	if tt == nil {
		return rules.Directive{}, false
	}
	switch {
	case lintLevels[p]:
		names, reason := lints(f, tt)
		return rules.Directive{Kind: "#" + bang + "[" + p + "]", Tool: "rustc/Clippy lints", Rules: names, Reason: reason}, true
	case p == "cfg_attr":
		for i := uint(0); i+1 < tt.ChildCount(); i++ {
			if c := tt.Child(i); c.Kind() == "identifier" && lintLevels[f.Text(c)] && tt.Child(i+1).Kind() == "token_tree" {
				names, reason := lints(f, tt.Child(i+1))
				return rules.Directive{Kind: "#" + bang + "[cfg_attr(.., " + f.Text(c) + ")]", Tool: "rustc/Clippy lints", Rules: names, Reason: reason}, true
			}
		}
	}
	return rules.Directive{}, false
}

// target is what an outer attribute applies to: the next item or statement.
func target(n *sitter.Node) *sitter.Node {
	next := n.NextNamedSibling()
	for next != nil && (next.Kind() == "attribute_item" || rules.IsComment(next.Kind())) {
		next = next.NextNamedSibling()
	}
	return next
}

func suppressionDirective(c *rules.Context) {
	c.EachNode(false, []string{"attribute_item", "inner_attribute_item"}, func(f *rules.File, n *sitter.Node) {
		d, ok := directive(f, n)
		if !ok {
			return
		}
		sym, anchor := "", n
		switch {
		case n.Kind() == "inner_attribute_item" && n.Parent() != nil && n.Parent().Kind() == "source_file":
			d.Scope = rules.ScopeFile
		case n.Kind() == "inner_attribute_item":
			d.Scope, sym = rules.ScopeBlock, symbol(f, n)
		default:
			t := target(n)
			d.Scope = rules.ScopeBlock
			if t != nil {
				sym = symbol(f, t)
				if t.StartPosition().Row == t.EndPosition().Row {
					d.Scope = rules.ScopeLine
				}
			}
		}
		if d.Reason == "" {
			d.Reason = trailingComment(f, n)
		}
		c.ReportDirective(f, anchor, sym, d)
	})
}

// trailingComment is the text of a // comment on the attribute's line.
func trailingComment(f *rules.File, n *sitter.Node) string {
	next := n.NextSibling()
	if next != nil && rules.IsComment(next.Kind()) && next.StartPosition().Row == n.EndPosition().Row {
		return rules.CommentBody(f.Text(next))
	}
	return ""
}

// ---- relaxed analysis configuration ----

// clippyDefaults are Clippy's defaults for the thresholds a clippy.toml can
// raise.
var clippyDefaults = map[string]int{
	"too-many-arguments-threshold": 7, "cognitive-complexity-threshold": 25, "too-many-lines-threshold": 100,
	"type-complexity-threshold": 250, "max-fn-params-bools": 3, "max-struct-bools": 3, "max-trait-bounds": 3,
	"enum-variant-size-threshold": 200, "large-error-threshold": 128, "single-char-binding-names-threshold": 4,
}

var (
	tomlInt   = regexp.MustCompile(`^\s*([a-z0-9-]+)\s*=\s*(\d+)\s*(?:#.*)?$`)
	flagValue = regexp.MustCompile(`"([^"]*)"|'([^']*)'`)
)

func relaxedConfig(c *rules.Context) {
	for _, p := range c.AllPaths {
		if strings.Contains("/"+p, "/vendor/") || strings.Contains("/"+p, "/testdata/") || strings.Contains("/"+p, "/target/") {
			continue
		}
		switch b := path.Base(p); {
		case b == "Cargo.toml":
			cargoLints(c, p)
		case b == "clippy.toml" || b == ".clippy.toml":
			clippyThresholds(c, p)
		case (b == "config.toml" || b == "config") && path.Base(path.Dir(p)) == ".cargo":
			rustflags(c, p)
		}
	}
}

func cargoLints(c *rules.Context, p string) {
	data, err := c.ReadFile(p)
	if err != nil {
		return
	}
	for _, l := range lrust.ParseManifest(p, data).Lints {
		if l.Level != "allow" {
			continue
		}
		c.Report(rules.Finding{File: p, Line: l.Line, Key: "cargo-lints:" + l.Table + "|" + l.Name,
			Message: "Cargo.toml [" + l.Table + "] sets " + l.Name + " to allow: the lint is off for the package"})
	}
}

func clippyThresholds(c *rules.Context, p string) {
	data, err := c.ReadFile(p)
	if err != nil {
		return
	}
	for i, l := range strings.Split(string(data), "\n") {
		m := tomlInt.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		def, known := clippyDefaults[m[1]]
		if v, _ := strconv.Atoi(m[2]); known && v > def {
			c.Report(rules.Finding{File: p, Line: i + 1, Key: "clippy:" + m[1],
				Message: fmt.Sprintf("%s raises Clippy's %s from %d to %d", path.Base(p), m[1], def, v)})
		}
	}
}

// rustflags reports lint switches in a Cargo config's rustflags (an array
// of flags or one string of them): -A lint, -Alint, --allow lint,
// --allow=lint, --cap-lints level. Comments are not settings.
func rustflags(c *rules.Context, p string) {
	data, err := c.ReadFile(p)
	if err != nil {
		return
	}
	lines := strings.Split(string(data), "\n")
	for i := range lines {
		lines[i] = lrust.StripTOMLComment(lines[i])
	}
	for i := 0; i < len(lines); i++ {
		if !strings.HasPrefix(strings.TrimSpace(lines[i]), "rustflags") {
			continue
		}
		start, text := i, lines[i]
		for strings.Count(text, "[") > strings.Count(text, "]") && i+1 < len(lines) { // a multi-line array
			i++
			text += "\n" + lines[i]
		}
		var flags []string
		for _, m := range flagValue.FindAllStringSubmatch(text, -1) {
			flags = append(flags, strings.Fields(m[1]+m[2])...)
		}
		for _, lint := range lintFlags(flags) {
			c.Report(rules.Finding{File: p, Line: start + 1, Key: "rustflags:" + lint,
				Message: path.Base(p) + " passes `" + lint + "` to rustc in rustflags: lints are off for every build that reads it"})
		}
	}
}

// lintFlags are the lint switches among flags, each with its value.
func lintFlags(flags []string) []string {
	var out []string
	for j, fl := range flags {
		switch {
		case (fl == "-A" || fl == "--allow" || fl == "--cap-lints") && j+1 < len(flags):
			out = append(out, fl+" "+flags[j+1])
		case strings.HasPrefix(fl, "-A") && len(fl) > 2, strings.HasPrefix(fl, "--allow="), strings.HasPrefix(fl, "--cap-lints="):
			out = append(out, fl)
		}
	}
	return out
}
