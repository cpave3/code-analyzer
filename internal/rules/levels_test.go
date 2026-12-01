package rules

import (
	"strings"
	"testing"

	"github.com/cameron/code-evaluator/internal/config"
	"github.com/cameron/code-evaluator/internal/report"
)

// A rule's configured level: off disables it; another level is given to
// every finding of the rule, and the report shows the default beside it.
func TestConfiguredLevels(t *testing.T) {
	reg := NewRegistry()
	gate := Rule{ID: "dead-code/g", Category: CatDeadCode, Severity: Gate, Summary: "x"}
	adv := Rule{ID: "lost-errors/a", Category: CatLostErrors, Severity: Advisory, Summary: "x"}
	other := Rule{ID: "comments/c", Category: CatComments, Severity: Advisory, Summary: "x"}
	for _, r := range []Rule{gate, adv, other} {
		if err := reg.Define(r); err != nil {
			t.Fatal(err)
		}
	}
	cfg, err := config.Build(config.Layer{Origin: config.Origin{Source: config.SourceFile, Path: "c.json"},
		Data: []byte(`{"rules": {"dead-code/g": "advisory", "lost-errors/a": "gate", "comments": "off"}}`)})
	if err != nil {
		t.Fatal(err)
	}
	res := &Result{}
	for _, r := range []Rule{gate, adv} {
		if res.off(r, cfg) {
			t.Errorf("%s is not off", r.ID)
		}
	}
	if !res.off(other, cfg) || res.off(other, nil) {
		t.Error("comments/c is off by its category, and on without a configuration")
	}
	var cov []Coverage
	for _, r := range []Rule{gate, adv} {
		cov = append(cov, Coverage{Rule: r.ID, Language: "go", Status: "checked"})
	}
	res.Coverage = cov
	// An implementation may lower a finding; the configured level is given
	// to every finding of the rule.
	res.Findings = []Finding{{Rule: gate.ID, File: "a", Key: "1", Severity: Gate}, {Rule: gate.ID, File: "a", Key: "2", Severity: Advisory},
		{Rule: adv.ID, File: "a", Key: "3", Severity: Advisory}}
	res.relevel()
	if s := []Severity{res.Findings[0].Severity, res.Findings[1].Severity, res.Findings[2].Severity}; s[0] != Advisory || s[1] != Advisory || s[2] != Gate {
		t.Errorf("severities %v", s)
	}
	r := NewReport(reg, nil, res, FailGate)
	if r.Totals.Gate != 1 || r.Totals.Advisory != 2 || !r.Failed {
		t.Errorf("totals %+v failed %v", r.Totals, r.Failed)
	}
	if r.Rules[0].ID != gate.ID || r.Rules[0].Severity != Advisory || r.Rules[0].DefaultSeverity != Gate || r.Rules[1].Severity != Gate || r.Rules[1].DefaultSeverity != Advisory {
		t.Errorf("rule summaries %+v", r.Rules)
	}
	var md strings.Builder
	r.Revision = &report.Revision{Ref: "HEAD"}
	WriteMarkdown(&md, r)
	if !strings.Contains(md.String(), "| `dead-code/g` | advisory (default gate) |") {
		t.Errorf("markdown:\n%s", md.String())
	}
	if (&Result{}).off(gate, nil) || len((&Result{}).levels) != 0 {
		t.Error("no configuration: default levels")
	}
}

// A level set to the rule's own default still applies to every finding:
// an explicit gate keeps a finding an implementation lowered to advisory
// a gate, and the report shows no "(default gate)".
func TestExplicitDefaultLevel(t *testing.T) {
	reg := NewRegistry()
	rule := Rule{ID: "lost-errors/e", Category: CatLostErrors, Severity: Gate, Summary: "x"}
	if err := reg.Define(rule); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Build(config.Layer{Origin: config.Origin{Source: config.SourceFile, Path: "c.json"},
		Data: []byte(`{"rules": {"lost-errors/e": "gate"}}`)})
	if err != nil {
		t.Fatal(err)
	}
	res := &Result{}
	if res.off(rule, cfg) {
		t.Fatal("not off")
	}
	res.Coverage = []Coverage{{Rule: rule.ID, Language: "go", Status: "checked"}}
	res.Findings = []Finding{{Rule: rule.ID, File: "a", Key: "1", Severity: Advisory}}
	res.relevel()
	if res.Findings[0].Severity != Gate {
		t.Errorf("an explicit gate must apply to a lowered finding: %s", res.Findings[0].Severity)
	}
	r := NewReport(reg, nil, res, FailGate)
	if !r.Failed || r.Rules[0].DefaultSeverity != "" {
		t.Errorf("failed %v, summary %+v", r.Failed, r.Rules[0])
	}
}
