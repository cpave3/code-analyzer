package rules

import (
	"strings"
	"testing"

	"github.com/cameron/code-evaluator/internal/report"
)

// A rule unavailable on one side of a change is not compared: its findings
// on the other side are neither introduced nor resolved, and the coverage
// says why.
func TestReportNotComparable(t *testing.T) {
	const id = "config/k"
	reg := NewRegistry()
	if err := reg.Define(Rule{ID: id, Category: CatConfig, Severity: Advisory, Summary: "x"}); err != nil {
		t.Fatal(err)
	}
	if err := reg.Implement(Impl{Rule: id, Language: "go", Check: func(*Context) {}}); err != nil {
		t.Fatal(err)
	}
	unavailable := func() *Result {
		return &Result{Coverage: []Coverage{{Rule: id, Language: "go", Status: Unavailable, Note: "no declaration file"}}}
	}
	checked := func() *Result {
		return &Result{Coverage: []Coverage{{Rule: id, Language: "go", Status: "checked", Files: 2}},
			Findings: []Finding{{Rule: id, Language: "go", File: "a.go", Key: "env:K", Severity: Advisory}}}
	}

	after := checked()
	r := NewReport(reg, unavailable(), after, FailAny)
	if len(r.Findings) != 0 || r.Failed || r.Coverage[0].Status != NotComparable || !strings.Contains(r.Coverage[0].Note, "unavailable in the base (no declaration file)") {
		t.Errorf("added declarations: findings %v, coverage %+v", r.Findings, r.Coverage)
	}
	if after.Coverage[0].Status != "checked" {
		t.Error("the target's own coverage must not change")
	}
	r = NewReport(reg, checked(), unavailable(), FailAny)
	if len(r.Resolved) != 0 || r.Coverage[0].Status != Unavailable || !strings.Contains(r.Coverage[0].Note, "not compared") {
		t.Errorf("removed declarations: resolved %v, coverage %+v", r.Resolved, r.Coverage)
	}
	var md strings.Builder
	r.Base, r.Target = &report.Revision{Ref: "base"}, &report.Revision{Ref: "target"}
	WriteMarkdown(&md, r)
	if !strings.Contains(md.String(), "- `config/k` for go: unavailable, not checked (no declaration file; the base's findings are not compared in this change)") {
		t.Errorf("markdown:\n%s", md.String())
	}
	if r = NewReport(reg, checked(), checked(), FailAny); r.Persisting != 1 || len(r.Findings) != 0 {
		t.Errorf("both sides checked compare as usual: %+v", r)
	}
	if r = NewReport(reg, unavailable(), checked(), FailAny); len(r.Findings) != 0 {
		t.Errorf("findings: %v", r.Findings)
	}
}
