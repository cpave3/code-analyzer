package typescript

import (
	"bytes"
	"encoding/json"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	tslang "github.com/cameron/code-evaluator/internal/lang/typescript"
	"github.com/cameron/code-evaluator/internal/model"
	"github.com/cameron/code-evaluator/internal/rules"
)

// ---- guardrails: suppression comments ----

var (
	eslintRe = regexp.MustCompile(`^eslint-(disable|enable)(-next-line|-line)?(?:\s|$)`)
	tsRe     = regexp.MustCompile(`^@ts-(ignore|expect-error|nocheck)(?:[\s:]|$)(.*)$`)
	// descRe separates an ESLint directive's rules from its description.
	descRe = regexp.MustCompile(`(?:^|\s)-{2,}(?:\s|$)`)
)

// directive is a comment that may be a suppression directive.
type directive struct {
	n    *sitter.Node
	text string // without the comment markers, whitespace collapsed
}

func suppressionDirective(c *rules.Context) {
	for _, f := range c.Files {
		if src := f.Source(); !bytes.Contains(src, []byte("eslint-")) && !bytes.Contains(src, []byte("@ts-")) {
			continue
		}
		ds := directives(f)
		for i, dc := range ds {
			if d, ok := suppression(f, dc, ds[i+1:]); ok {
				c.ReportDirective(f, dc.n, symbol(f, dc.n), d)
			}
		}
	}
}

// directives are a file's comments that start with eslint- or @ts-.
func directives(f *rules.File) []directive {
	var out []directive
	rules.Walk(f.Root(), func(n *sitter.Node) bool {
		if n.Kind() != "comment" {
			return true
		}
		if t := commentText(f.Text(n)); strings.HasPrefix(t, "eslint-") || strings.HasPrefix(t, "@ts-") {
			out = append(out, directive{n, t})
		}
		return false
	})
	return out
}

func commentText(raw string) string {
	if t, ok := strings.CutPrefix(raw, "//"); ok {
		raw = t
	} else if t, ok := strings.CutPrefix(raw, "/*"); ok {
		raw = strings.TrimSuffix(t, "*/")
	}
	return strings.Join(strings.Fields(raw), " ")
}

// suppression reads a directive comment; later are the directives after it.
func suppression(f *rules.File, dc directive, later []directive) (rules.Directive, bool) {
	if m := eslintRe.FindStringSubmatch(dc.text); m != nil && m[1] == "disable" {
		names, reason := eslintRules(dc.text[len(m[0]):])
		d := rules.Directive{Kind: "eslint-disable" + m[2], Tool: "ESLint rules", Scope: rules.ScopeLine, Rules: names, Reason: reason}
		if m[2] == "" {
			d.Scope = rules.RegionScope(f, dc.n, reenabled(names, later))
		}
		return d, true
	}
	m := tsRe.FindStringSubmatch(dc.text)
	if m == nil {
		return rules.Directive{}, false
	}
	d := rules.Directive{Kind: "@ts-" + m[1], Tool: "TypeScript checks", Scope: rules.ScopeLine, Reason: strings.TrimLeft(m[2], ":- ")}
	if m[1] == "nocheck" {
		d.Scope = rules.ScopeFile
		return d, !rules.CodeBefore(f, dc.n) // TypeScript reads it only above the code
	}
	return d, true
}

// eslintRules splits what follows an ESLint directive into the rules it names
// and its description (after --).
func eslintRules(rest string) (names []string, reason string) {
	if at := descRe.FindStringIndex(rest); at != nil {
		rest, reason = rest[:at[0]], strings.TrimSpace(rest[at[1]:])
	}
	for _, r := range strings.Split(rest, ",") {
		if r = strings.TrimSpace(r); r != "" {
			names = append(names, r)
		}
	}
	return names, reason
}

// reenabled: a later eslint-enable turns the disabled rules back on.
func reenabled(disabled []string, later []directive) bool {
	return slices.ContainsFunc(later, func(d directive) bool {
		m := eslintRe.FindStringSubmatch(d.text)
		if m == nil || m[1] != "enable" || m[2] != "" {
			return false
		}
		enabled, _ := eslintRules(d.text[len(m[0]):])
		return rules.Restores(disabled, enabled)
	})
}

// ---- guardrails: relaxed configuration ----

// strictFlags are TypeScript's strict-family compiler options: each is on
// under strict, and false turns that check off.
var strictFlags = []string{"strict", "alwaysStrict", "noImplicitAny", "noImplicitThis", "strictBindCallApply", "strictBuiltinIteratorReturn",
	"strictFunctionTypes", "strictNullChecks", "strictPropertyInitialization", "useUnknownInCatchVariables"}

// relaxedConfig reports strict-family compiler options set to false in
// tsconfig*.json files, and rules turned off in JSON ESLint configs.
func relaxedConfig(c *rules.Context) {
	for _, p := range c.AllPaths {
		switch b := path.Base(p); {
		case outsideProject(p):
		case strings.HasPrefix(b, "tsconfig") && strings.HasSuffix(b, ".json"):
			relaxedTSConfig(c, p)
		case b == ".eslintrc" || b == ".eslintrc.json" || b == "package.json":
			relaxedESLint(c, p)
		}
	}
}

// outsideProject: configuration of dependencies and fixtures, not the
// project's own.
func outsideProject(p string) bool {
	for _, d := range []string{"node_modules/", "vendor/", "testdata/"} {
		if strings.HasPrefix(p, d) || strings.Contains(p, "/"+d) {
			return true
		}
	}
	return false
}

func relaxedTSConfig(c *rules.Context, p string) {
	var tc struct {
		CompilerOptions map[string]any `json:"compilerOptions"`
	}
	data, ok := readConfig(c, p, &tc)
	if !ok {
		return
	}
	for _, flag := range strictFlags {
		if on, set := tc.CompilerOptions[flag].(bool); set && !on {
			msg := "tsconfig sets compilerOptions." + flag + " to false: that strict type check is off"
			if flag == "strict" {
				msg = "tsconfig sets compilerOptions.strict to false: the strict type checks are off unless each is turned on by itself"
			}
			c.Report(rules.Finding{File: p, Line: lineOf(data, `"`+flag+`"`), Key: "tsconfig:" + flag, Message: msg})
		}
	}
}

type eslintConfig struct {
	Rules     map[string]any `json:"rules"`
	Overrides []struct {
		Files any            `json:"files"`
		Rules map[string]any `json:"rules"`
	} `json:"overrides"`
}

func relaxedESLint(c *rules.Context, p string) {
	var cfg eslintConfig
	var data []byte
	if path.Base(p) == "package.json" {
		var pj struct {
			ESLint *eslintConfig `json:"eslintConfig"`
		}
		data, _ = c.ReadFile(p)
		if json.Unmarshal(data, &pj) != nil || pj.ESLint == nil {
			return // invalid package.json files are diagnosed with the manifests
		}
		cfg = *pj.ESLint
	} else if d, ok := readConfig(c, p, &cfg); ok {
		data = d
	} else {
		return
	}
	reportOff(c, p, data, "", cfg.Rules)
	for _, o := range cfg.Overrides {
		reportOff(c, p, data, filesText(o.Files), o.Rules)
	}
}

// reportOff reports the rules an ESLint rules map turns off, for the files
// of an override ("" for all).
func reportOff(c *rules.Context, p string, data []byte, files string, set map[string]any) {
	for _, rule := range slices.Sorted(maps.Keys(set)) {
		if !off(set[rule]) {
			continue
		}
		msg := "ESLint config turns the rule " + rule + " off"
		if files != "" {
			msg += " for " + files
		}
		c.Report(rules.Finding{File: p, Line: lineOf(data, `"`+rule+`"`), Key: "eslint:" + files + "|" + rule, Message: msg})
	}
}

// off reports whether an ESLint rule setting is "off" or 0, alone or first in
// an array.
func off(v any) bool {
	if a, ok := v.([]any); ok && len(a) > 0 {
		v = a[0]
	}
	return v == "off" || v == 0.0
}

func filesText(v any) string {
	switch f := v.(type) {
	case string:
		return f
	case []any:
		var out []string
		for _, x := range f {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
		return strings.Join(out, ", ")
	}
	return ""
}

// readConfig decodes a JSON (with comments) config file into v.
func readConfig(c *rules.Context, p string, v any) ([]byte, bool) {
	data, err := c.ReadFile(p)
	if err == nil {
		err = tslang.JSONC(data, v)
	}
	if err != nil {
		c.Diagnose(model.Diagnostic{Severity: model.SevInfo, Code: "config_unread", File: p, Message: "not read as JSON: " + err.Error()})
		return nil, false
	}
	return data, true
}

// lineOf is the 1-based line of the first occurrence of needle (1 when absent).
func lineOf(data []byte, needle string) int {
	i := bytes.Index(data, []byte(needle))
	if i < 0 {
		return 1
	}
	return bytes.Count(data[:i], []byte{'\n'}) + 1
}
