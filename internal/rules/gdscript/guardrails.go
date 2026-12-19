package gdscript

import (
	"path"
	"regexp"
	"strconv"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	lgd "github.com/cameron/code-evaluator/internal/lang/gdscript"
	"github.com/cameron/code-evaluator/internal/rules"
)

// ---- suppression directives ----

// warningAnnotation is a @warning_ignore, @warning_ignore_start or
// @warning_ignore_restore annotation's kind and the warnings it names.
func warningAnnotation(f *rules.File, n *sitter.Node) (kind string, names []string) {
	parts := rules.Named(n)
	if len(parts) == 0 || !strings.HasPrefix(f.Text(parts[0]), "warning_ignore") {
		return "", nil
	}
	for _, a := range args(n) {
		if a.Kind() == "string" {
			names = append(names, lgd.StringValue(a, f.Source()))
		}
	}
	return f.Text(parts[0]), names
}

// annotated is what an annotation applies to: the declaration or statement
// whose annotations hold it, or the next statement.
func annotated(n *sitter.Node) *sitter.Node {
	if p := n.Parent(); p != nil && p.Kind() == "annotations" && p.Parent() != nil {
		return p.Parent()
	}
	if next := rules.NextCode(n); next != nil {
		return next
	}
	return n
}

// trailing is the comment on the same line after n, as a reason.
func trailing(f *rules.File, n *sitter.Node) string {
	next := n.NextSibling()
	if next == nil && n.Parent() != nil {
		next = n.Parent().NextSibling()
	}
	if next != nil && rules.IsComment(next.Kind()) && next.StartPosition().Row == n.EndPosition().Row {
		return rules.CommentBody(f.Text(next))
	}
	return ""
}

// regions are a file's directives that hold until another turns the
// warnings on again (@warning_ignore_start, # gdlint: disable), and the
// names each kind turns back on.
type regions struct {
	starts   []*sitter.Node
	restored map[string][]string
}

func suppressionDirective(c *rules.Context) {
	for _, f := range c.Files {
		rs := &regions{restored: map[string][]string{}}
		rules.Walk(f.Root(), func(n *sitter.Node) bool {
			switch n.Kind() {
			case "annotation":
				rs.warningIgnore(c, f, n)
			case "comment":
				rs.gdlint(c, f, n)
			}
			return true
		})
		for _, n := range rs.starts {
			kind, names := directiveOf(f, n)
			scope := rules.RegionScope(f, n, rules.Restores(names, rs.restored[kind]))
			c.ReportDirective(f, n, symbol(f, n), rules.Directive{Kind: kind, Tool: tools[kind], Scope: scope, Rules: names, Reason: trailing(f, n)})
		}
	}
}

var tools = map[string]string{"@warning_ignore": "GDScript warnings", "@warning_ignore_start": "GDScript warnings", "# gdlint: ignore": "gdlint checks", "# gdlint: disable": "gdlint checks"}

// warningIgnore reports @warning_ignore at once, and collects the start and
// restore annotations of regions.
func (rs *regions) warningIgnore(c *rules.Context, f *rules.File, n *sitter.Node) {
	kind, names := warningAnnotation(f, n)
	switch kind {
	case "warning_ignore":
		target := annotated(n)
		scope := rules.ScopeLine
		if target.EndPosition().Row > target.StartPosition().Row {
			scope = rules.ScopeBlock
		}
		c.ReportDirective(f, n, symbol(f, target), rules.Directive{Kind: "@warning_ignore", Tool: tools["@warning_ignore"], Scope: scope, Rules: names, Reason: trailing(f, n)})
	case "warning_ignore_start":
		rs.starts = append(rs.starts, n)
	case "warning_ignore_restore":
		rs.restored["@warning_ignore_start"] = append(rs.restored["@warning_ignore_start"], names...)
	}
}

// gdlintRe reads gdtoolkit's directives: `# gdlint: ignore=a,b` (the next
// line), `# gdlint: disable=a` and `# gdlint: enable=a`.
var gdlintRe = regexp.MustCompile(`^#\s*gdlint\s*:\s*(ignore|disable|enable)\s*=\s*([\w\-, ]+)`)

func (rs *regions) gdlint(c *rules.Context, f *rules.File, n *sitter.Node) {
	m := gdlintRe.FindStringSubmatch(f.Text(n))
	if m == nil {
		return
	}
	switch m[1] {
	case "ignore":
		c.ReportDirective(f, n, symbol(f, annotated(n)), rules.Directive{Kind: "# gdlint: ignore", Tool: tools["# gdlint: ignore"], Scope: rules.ScopeLine, Rules: listOf(m[2])})
	case "disable":
		rs.starts = append(rs.starts, n)
	case "enable":
		rs.restored["# gdlint: disable"] = append(rs.restored["# gdlint: disable"], listOf(m[2])...)
	}
}

// directiveOf reads a region directive's kind and names.
func directiveOf(f *rules.File, n *sitter.Node) (string, []string) {
	if n.Kind() == "annotation" {
		_, names := warningAnnotation(f, n)
		return "@warning_ignore_start", names
	}
	return "# gdlint: disable", listOf(gdlintRe.FindStringSubmatch(f.Text(n))[2])
}

func listOf(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// ---- relaxed analysis configuration ----

// warningDefaults are the Godot 4 warnings whose default level is not
// warn (1): ignored (0) or an error (2).
var warningDefaults = map[string]int{
	"unsafe_property_access": 0, "unsafe_method_access": 0, "unsafe_cast": 0, "unsafe_call_argument": 0, "untyped_declaration": 0,
	"inferred_declaration": 0, "return_value_discarded": 0, "missing_await": 0,
	"inference_on_variant": 2, "native_method_override": 2, "get_node_default_without_onready": 2, "onready_with_export": 2,
}

// warningSetting reads `gdscript/warnings/<name>=<level>` (and enable=).
var warningSetting = regexp.MustCompile(`^gdscript/warnings/(\w+)\s*=\s*(\w+)`)

func relaxedConfig(c *rules.Context) {
	for _, p := range c.AllPaths {
		switch path.Base(p) {
		case "project.godot":
			projectWarnings(c, p)
		case "gdlintrc", ".gdlintrc":
			gdlintDisabled(c, p)
		}
	}
}

// projectWarnings reports project.godot turning GDScript warnings off or
// below their default level.
func projectWarnings(c *rules.Context, p string) {
	data, err := c.ReadFile(p)
	if err != nil {
		return
	}
	for i, ln := range strings.Split(string(data), "\n") {
		m := warningSetting.FindStringSubmatch(strings.TrimSpace(ln))
		if m == nil {
			continue
		}
		msg := ""
		level, err := strconv.Atoi(m[2])
		def, known := warningDefaults[m[1]]
		switch {
		case m[1] == "enable" && m[2] == "false":
			msg = "project.godot turns every GDScript warning off (gdscript/warnings/enable=false)"
		case err != nil || m[1] == "enable" || m[1] == "exclude_addons":
		case level < cmpDefault(def, known):
			msg = "project.godot sets the GDScript warning " + m[1] + " to " + levelNames[level] + ", below its default " + levelNames[cmpDefault(def, known)]
		}
		if msg != "" {
			c.Report(rules.Finding{File: p, Line: i + 1, Key: "godot-warning:" + m[1], Message: msg})
		}
	}
}

func cmpDefault(def int, known bool) int {
	if known {
		return def
	}
	return 1
}

var levelNames = map[int]string{0: "ignore", 1: "warn", 2: "error"}

// gdlintDisabled reports the checks a gdlintrc's disable list turns off.
func gdlintDisabled(c *rules.Context, p string) {
	data, err := c.ReadFile(p)
	if err != nil {
		return
	}
	inList := false
	for i, ln := range strings.Split(string(data), "\n") {
		l := rules.StripYAMLComment(ln)
		switch t := strings.TrimSpace(l); {
		case strings.HasPrefix(t, "disable:"):
			rest := strings.Trim(strings.TrimSpace(strings.TrimPrefix(t, "disable:")), "[]")
			for _, name := range listOf(rest) {
				c.Report(rules.Finding{File: p, Line: i + 1, Key: "gdlint-disable:" + name, Message: "gdlintrc disables the gdlint check " + name})
			}
			inList = rest == ""
		case inList && strings.HasPrefix(t, "- "):
			name := strings.TrimSpace(strings.TrimPrefix(t, "- "))
			c.Report(rules.Finding{File: p, Line: i + 1, Key: "gdlint-disable:" + name, Message: "gdlintrc disables the gdlint check " + name})
		case t != "":
			inList = false
		}
	}
}
