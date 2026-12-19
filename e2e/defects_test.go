package e2e

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/cameron/code-evaluator/internal/rules"
	"github.com/cameron/code-evaluator/internal/rules/catalog"
)

func defects(t *testing.T, wantCode int, args ...string) *rules.Report {
	t.Helper()
	full := append([]string{"defects", "--repo", repos["defects"], "--config", scenarios["defects"].Config, "--format", "json", "--no-cache"}, args...)
	r := cli(t, full...)
	if r.code != wantCode {
		t.Fatalf("exit %d (want %d): %s\n%s", r.code, wantCode, r.stderr, r.stdout)
	}
	var rep rules.Report
	if err := json.Unmarshal([]byte(r.stdout), &rep); err != nil {
		t.Fatalf("decode: %v\n%s", err, r.stdout)
	}
	if rep.Schema != rules.Schema || rep.RulesVersion != rules.Version {
		t.Fatalf("schema %s %s", rep.Schema, rep.RulesVersion)
	}
	return &rep
}

func TestDefectsBaseIsClean(t *testing.T) {
	rep := defects(t, 0, "--rev", "base")
	if len(rep.Findings) != 0 {
		t.Fatalf("clean base has findings: %+v", rep.Findings)
	}
	for _, lf := range rep.Files {
		if lf.Checked == 0 {
			t.Errorf("%s: no files checked", lf.Language)
		}
	}
}

// Every rule × language pair must detect its defect in the bad variant.
func TestDefectsEveryRuleAndLanguageDetects(t *testing.T) {
	rep := defects(t, 0, "--rev", "bad")
	seen := map[string]bool{}
	for _, f := range rep.Findings {
		seen[f.Rule+"|"+f.Language] = true
	}
	for _, rule := range catalog.Rules {
		for _, l := range []string{"go", "typescript", "csharp"} {
			if goGaps[rule.ID] && l == "go" {
				continue
			}
			if csharpGaps[rule.ID] && l == "csharp" {
				if seen[rule.ID+"|"+l] {
					t.Errorf("%s is a recorded C# gap but reported a C# finding", rule.ID)
				}
				continue
			}
			if !seen[rule.ID+"|"+l] {
				t.Errorf("%s found nothing in %s", rule.ID, l)
			}
		}
	}
	for _, f := range rep.Findings {
		if f.Rule == catalog.UnusedExport || f.Rule == catalog.UnusedDependency || f.Rule == catalog.ErrorToSuccess {
			if f.Severity != rules.Advisory {
				t.Errorf("%s must be advisory: %+v", f.Rule, f)
			}
		}
	}
}

func TestDefectsChangeGate(t *testing.T) {
	bad := defects(t, 3, "--base", "base", "--target", "bad")
	if !bad.Failed || bad.Mode != "change" || bad.Totals.Gate == 0 || bad.Persisting != 0 {
		t.Fatalf("bad change: failed=%v mode=%s totals=%+v persisting=%d", bad.Failed, bad.Mode, bad.Totals, bad.Persisting)
	}
	for _, f := range bad.Findings {
		if f.Change != "introduced" {
			t.Errorf("finding without change marker: %+v", f)
		}
	}
	clean := defects(t, 0, "--base", "base", "--target", "clean")
	if clean.Failed || len(clean.Findings) != 0 {
		t.Fatalf("clean change introduced findings: %+v", clean.Findings)
	}
	// Reverting bad resolves everything and introduces nothing.
	back := defects(t, 0, "--base", "bad", "--target", "base")
	if len(back.Findings) != 0 || len(back.Resolved) != len(defects(t, 0, "--rev", "bad").Findings) {
		t.Fatalf("revert: introduced %d resolved %d", len(back.Findings), len(back.Resolved))
	}
}

func TestDefectsSelectionScopeAndFailOn(t *testing.T) {
	rep := defects(t, 0, "--rev", "bad", "--rule", "test-oracle", "--path", "web")
	if len(rep.Findings) != 2 {
		t.Fatalf("want the 2 TypeScript test-oracle findings, got %+v", rep.Findings)
	}
	for _, f := range rep.Findings {
		if !strings.HasPrefix(f.Rule, "test-oracle/") || !strings.HasPrefix(f.File, "web/") {
			t.Errorf("out of selection: %+v", f)
		}
	}
	defects(t, 3, "--rev", "bad", "--fail-on", "gate")
	defects(t, 0, "--base", "base", "--target", "bad", "--fail-on", "none")
	for _, args := range [][]string{
		{"--rev", "bad", "--base", "base"},
		{"--base", "base"},
		{"--rev", "bad", "--rule", "no-such-rule"},
		{"--rev", "bad", "--fail-on", "sometimes"},
	} {
		full := append([]string{"defects", "--repo", repos["defects"], "--no-cache"}, args...)
		if r := cli(t, full...); r.code != 2 {
			t.Errorf("%v: exit %d, want 2", args, r.code)
		}
	}
}

func TestDefectsMarkdownAndRulesCommand(t *testing.T) {
	r := cli(t, "defects", "--repo", repos["defects"], "--config", scenarios["defects"].Config, "--base", "base", "--target", "bad", "--no-cache")
	if r.code != 3 || !strings.Contains(r.stdout, "**FAIL** (fail-on gate)") || !strings.Contains(r.stdout, "## Introduced findings") {
		t.Fatalf("markdown:\n%s", r.stdout)
	}
	list := cli(t, "rules")
	if list.code != 0 {
		t.Fatalf("rules: %s", list.stderr)
	}
	// "not implemented" appears only for the recorded gaps.
	rule := ""
	for _, line := range strings.Split(list.stdout, "\n") {
		if strings.Contains(line, "  [") && !strings.HasPrefix(line, " ") {
			rule = strings.Fields(line)[0]
		}
		if strings.Contains(line, "not implemented") && !(strings.Contains(line, "go ") && goGaps[rule]) && !(strings.Contains(line, "csharp") && csharpGaps[rule]) && !(strings.Contains(line, "kotlin") && kotlinGaps[rule]) && !(strings.Contains(line, "rust") && rustGaps[rule]) && !(strings.Contains(line, "gdscript") && gdscriptGaps[rule]) {
			t.Errorf("unexpected gap under %s: %s", rule, line)
		}
	}
	for _, rule := range catalog.Rules {
		if !strings.Contains(list.stdout, rule.ID+"  ["+string(rule.Severity)+"]") {
			t.Errorf("rules output lacks %s", rule.ID)
		}
	}
}

// goGaps mirror the Go entries of knownGaps in internal/rules/all.
var goGaps = map[string]bool{"readability/nested-ternary": true, "defensive/useless-catch": true, "incomplete/empty-class": true}

// csharpGaps mirror knownGaps in internal/rules/all.
var csharpGaps = map[string]bool{
	"dead-code/unused-import": true, "dead-code/unused-export": true, "dependencies/unresolved-import": true,
	"dependencies/undeclared-dependency": true, "dependencies/unused-dependency": true,
	"guardrails/relaxed-analysis-config": true, "defensive/needless-check": true,
}

// A key read in code and missing from the declared .env.example is reported;
// without a declaration file the rule says it is unavailable, not that it
// passed.
func TestDefectsUndeclaredKey(t *testing.T) {
	rep := defects(t, 0, "--base", "base", "--target", "bad", "--rule", "config")
	var got []string
	for _, f := range rep.Findings {
		got = append(got, f.Language+" "+f.File+": "+f.Message)
	}
	want := []string{
		"go internal/util/util.go: reads the configuration key TRIM_PREFIX, which .env.example does not declare",
		"csharp svc/Domain/Order.cs: reads the configuration key AUDIT_TOPIC, which .env.example does not declare",
		"typescript web/src/lib/format.ts: reads the configuration key TITLE_LOCALE, which .env.example does not declare",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") || rep.Failed {
		t.Errorf("introduced:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	for _, c := range rep.Coverage {
		if c.Rule == catalog.UndeclaredKey && c.Status != "checked" {
			t.Errorf("configured: %+v", c)
		}
	}
	for name, cfg := range map[string]string{
		"unconfigured": `{"configVersion": 1}`,
		"missing file": `{"configVersion": 1, "configKeys": {"declarations": [".env.example", "deploy/missing.env"]}}`,
	} {
		r := cli(t, "defects", "--repo", repos["defects"], "--config", writeConfig(t, cfg), "--rev", "bad", "--rule", "config", "--no-cache")
		if r.code != 0 || !strings.Contains(r.stdout, "- `config/undeclared-key` for go: unavailable, not checked (") || strings.Contains(r.stdout, "| `config/undeclared-key` |") {
			t.Errorf("%s: the rule is unavailable, not passed:\n%s", name, r.stdout)
		}
	}
	// A declaration file only one side has: the rule ran on that side only,
	// so its findings are neither introduced nor resolved.
	added := writeConfig(t, `{"configVersion": 1, "configKeys": {"declarations": ["deploy/app.env"]}}`)
	for _, sides := range [][2]string{{"base", "bad"}, {"bad", "base"}} {
		r := cli(t, "defects", "--repo", repos["defects"], "--config", added, "--base", sides[0], "--target", sides[1], "--rule", "config", "--no-cache")
		if r.code != 0 || !strings.Contains(r.stdout, "Introduced: 0 gate, 0 advisory · resolved: 0") || !strings.Contains(r.stdout, "not compared") {
			t.Errorf("%s -> %s: not comparable:\n%s", sides[0], sides[1], r.stdout)
		}
	}
}

// Guardrail findings are advisory: a change that switches analysis off is
// listed as introduced and resolved like any finding, but never fails by
// default. codeeval-ignore works in a YAML config too.
func TestDefectsGuardrails(t *testing.T) {
	rep := defects(t, 0, "--base", "base", "--target", "bad", "--rule", "guardrails")
	var got []string
	for _, f := range rep.Findings {
		if f.Severity != rules.Advisory || f.Change != "introduced" {
			t.Errorf("an introduced advisory finding: %+v", f)
		}
		got = append(got, f.Language+" "+f.File+": "+f.Message)
	}
	want := []string{
		"go .golangci.yml: golangci-lint config turns the linter errcheck off (linters.disable)",
		"go internal/util/util.go: `//nolint` turns off golangci-lint linters unused for one line (reason: \"kept for the CLI\")",
		"csharp svc/Domain/Order.cs: `#pragma warning disable` turns off compiler warnings CS0219 for a block (reason: \"the count is kept for the audit\")",
		"typescript web/.eslintrc.json: ESLint config turns the rule no-console off",
		"typescript web/src/lib/format.ts: `eslint-disable-next-line` turns off ESLint rules no-console for one line (reason: \"debugging the parser\")",
		"typescript web/tsconfig.json: tsconfig sets compilerOptions.strictNullChecks to false: that strict type check is off",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("introduced:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if len(rep.Suppressed) != 1 || !strings.Contains(rep.Suppressed[0].Message, "linter dupl off") || !strings.Contains(rep.Suppressed[0].Message, "[suppressed: dupl reports the generated tables]") {
		t.Errorf("codeeval-ignore in .golangci.yml: %+v", rep.Suppressed)
	}
	back := defects(t, 0, "--base", "bad", "--target", "base", "--rule", "guardrails")
	if len(back.Findings) != 0 || len(back.Resolved) != len(want) {
		t.Errorf("reverting resolves them: introduced %d, resolved %d", len(back.Findings), len(back.Resolved))
	}
	off := writeConfig(t, `{"configVersion": 1, "defects": {"disable": ["guardrails/suppression-directive"]}}`)
	r := cli(t, "defects", "--repo", repos["defects"], "--config", off, "--base", "base", "--target", "bad", "--rule", "guardrails", "--format", "json", "--no-cache")
	var some rules.Report
	if err := json.Unmarshal([]byte(r.stdout), &some); err != nil || len(some.Findings) != 3 {
		t.Errorf("with suppression-directive disabled, the 3 config findings are left: %v %+v", err, some.Findings)
	}
}
