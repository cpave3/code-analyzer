package e2e

import (
	"encoding/json"
	"testing"

	"github.com/cameron/code-evaluator/internal/rules"
	"github.com/cameron/code-evaluator/internal/rules/catalog"
)

// rustGaps mirror the Rust entries of knownGaps in internal/rules/all.
var rustGaps = map[string]bool{"defensive/needless-check": true}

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
