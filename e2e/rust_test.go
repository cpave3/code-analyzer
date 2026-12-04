package e2e

import (
	"encoding/json"
	"testing"

	"github.com/cameron/code-evaluator/internal/rules"
	"github.com/cameron/code-evaluator/internal/rules/catalog"
)

// rustGaps mirror the Rust entries of knownGaps in internal/rules/all.
var rustGaps = map[string]bool{"defensive/needless-check": true, "readability/nested-ternary": true, "defensive/useless-catch": true, "incomplete/empty-class": true}

// rustDefects runs `defects` on the defects-rust scenario.
func rustDefects(t *testing.T, wantCode int, args ...string) *rules.Report {
	t.Helper()
	full := append([]string{"defects", "--repo", repos["defects-rust"], "--config", scenarios["defects-rust"].Config, "--format", "json", "--no-cache"}, args...)
	r := cli(t, full...)
	if r.code != wantCode {
		t.Fatalf("exit %d (want %d): %s\n%s", r.code, wantCode, r.stderr, r.stdout)
	}
	var rep rules.Report
	if err := json.Unmarshal([]byte(r.stdout), &rep); err != nil {
		t.Fatalf("decode: %v\n%s", err, r.stdout)
	}
	return &rep
}

// Every Rust rule detects its defect in the bad variant, and the gap
// reports nothing.
func TestRustDefectsEveryRuleDetects(t *testing.T) {
	rep := rustDefects(t, 0, "--rev", "bad")
	seen := map[string]bool{}
	for _, f := range rep.Findings {
		if f.Language == "rust" {
			seen[f.Rule] = true
		}
	}
	for _, rule := range catalog.Rules {
		if seen[rule.ID] == rustGaps[rule.ID] {
			t.Errorf("%s: Rust finding %v, recorded gap %v", rule.ID, seen[rule.ID], rustGaps[rule.ID])
		}
	}
	for _, f := range rep.Findings {
		if f.Language == "rust" && (f.Rule == catalog.UnusedExport || f.Rule == catalog.UnusedDependency || f.Rule == catalog.ErrorToSuccess) && f.Severity != rules.Advisory {
			t.Errorf("%s must be advisory: %+v", f.Rule, f)
		}
	}
}

// The base has no findings and checks Rust files; the bad change fails the
// gate; the clean change introduces nothing; reverting bad resolves all.
func TestRustDefectsChange(t *testing.T) {
	base := rustDefects(t, 0, "--rev", "base")
	if len(base.Findings) != 0 {
		t.Fatalf("clean base has findings: %+v", base.Findings)
	}
	checked := false
	for _, lf := range base.Files {
		checked = checked || lf.Language == "rust" && lf.Checked > 0
	}
	if !checked {
		t.Errorf("no Rust files checked: %+v", base.Files)
	}
	bad := rustDefects(t, 3, "--base", "base", "--target", "bad")
	if !bad.Failed || bad.Totals.Gate == 0 {
		t.Fatalf("bad change: failed=%v totals=%+v", bad.Failed, bad.Totals)
	}
	if clean := rustDefects(t, 0, "--base", "base", "--target", "clean"); len(clean.Findings) != 0 {
		t.Fatalf("clean change introduced findings: %+v", clean.Findings)
	}
	back := rustDefects(t, 0, "--base", "bad", "--target", "base")
	if len(back.Findings) != 0 || len(back.Resolved) != len(rustDefects(t, 0, "--rev", "bad").Findings) {
		t.Fatalf("revert: introduced %d resolved %d", len(back.Findings), len(back.Resolved))
	}
}

// Every judgement detector that applies to Rust asks about its case in the
// positive variant and about nothing in the near miss.
func TestRustJudgement(t *testing.T) {
	c, _ := judged(t, "judgement-rust", "positive")
	wantSignals(t, "positive", signals(c),
		"trimmed thin-wrapper", "extras thin-wrapper", "extras unrelated-tuple", "csv_escape thin-wrapper",
		"problems literal-check-loop", "price flat-split", "csv_row change-island", "rated unused-parameter",
		"rated constant-argument", "Area single-implementation", "order_label divergent-clone", "old_total unrelated-churn")
	for _, it := range c.Judgement.Items {
		if it.Language != "rust" {
			t.Errorf("item not in Rust: %+v", it)
		}
		if it.Symbol == "price" && len(it.Signals[0].Related) != 2 {
			t.Errorf("the flat split names its two pieces: %+v", it.Signals[0].Related)
		}
	}
	flatOff := writeConfig(t, `{"configVersion": 1, "rules": {"judgement/flat-split": "off"}}`)
	c, _ = judged(t, "judgement-rust", "positive", "--config", flatOff)
	wantSignals(t, "flat-split off", signals(c, "flat-split", "moved-code"), "shipping moved-code", "discounts moved-code")
	c, _ = judged(t, "judgement-rust", "near-miss")
	wantSignals(t, "near miss", signals(c))
}

// A structural copy of a function joins the base's clone group of
// order_label and user_label: the duplication factor worsens and cites all
// three.
func TestRustStructuralClone(t *testing.T) {
	c, _ := checked(t, "judgement-rust", "base", "copy")
	var dup []string
	for _, f := range c.Factors {
		if f.Kind == "duplication" {
			if f.Change != "worsened" {
				t.Errorf("the group existed in the base: %+v", f)
			}
			for _, r := range f.Related {
				dup = append(dup, r.File+" "+r.Symbol)
			}
		}
	}
	wantSignals(t, "duplication", dup, "src/admin.rs admin_label", "src/label.rs order_label", "src/label.rs user_label")
}

// The defects-rust bad variant makes store.rs import api.rs, which already
// imports store.rs: a dependency cycle, and a violation of the configured
// rule that store.rs must not depend on api.rs.
func TestRustCycleAndLayering(t *testing.T) {
	c, _ := checked(t, "defects-rust", "base", "bad", "--config", scenarios["defects-rust"].Config, "--fail-on", "none")
	kinds := map[string][]string{}
	for _, f := range c.Factors {
		if f.Kind == "cycle" || f.Kind == "rule_violation" {
			kinds[f.Kind] = append(kinds[f.Kind], f.Location.File)
		}
	}
	wantSignals(t, "cycle units", kinds["cycle"], "src/api.rs", "src/store.rs")
	wantSignals(t, "rule violations", kinds["rule_violation"], "src/store.rs")
}
