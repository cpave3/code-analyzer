package e2e

import (
	"encoding/json"
	"testing"

	"github.com/cameron/code-evaluator/internal/scorev2"
)

// Invariants of the debt model, each an explicit expectation on the
// invariants fixture (testdata/fixtures/invariants/README.md). The base owes
// 10.1: Total at cognitive complexity 23 (8) and a clone pair (2.1).
func TestDebtInvariants(t *testing.T) {
	if s := snapshotV2(t, "invariants", "base"); !near(s.Codebase.Debt.Total, 10.1) {
		t.Errorf("base debt %.2f, want 10.10", s.Codebase.Debt.Total)
	}
	for _, c := range []struct {
		from, variant, invariant string
		delta                    float64 // the codebase debt change expected
	}{
		{"base", "rename", "renaming a callable does not lower debt", 0},
		{"base", "move", "moving a callable to another file does not lower debt", 0},
		{"base", "format", "comments and blank lines do not lower debt", 0},
		{"base", "padding", "padding with simple lines does not lower debt", 0},
		{"thin", "thin-accepted", "accepting a judgement item does not lower debt", 0},
		{"base", "consolidate", "consolidating clones lowers debt", -2.1},
		{"base", "narrow", "extracting a narrow subroutine from a hotspot lowers debt", -8},
	} {
		d := deltaV2(t, repos["invariants"], "", c.from, c.variant)
		if got := d.Ledger.Debt.Total; !near(got, c.delta) {
			t.Errorf("%s: %s: debt change %+.2f, want %+.2f (%+v)", c.variant, c.invariant, got, c.delta, d.Ledger.Debt)
		}
		if c.variant == "padding" && !(*d.After.DebtPerKLOC < *d.Before.DebtPerKLOC) {
			t.Errorf("padding dilutes debt per kLOC, which is why it is not a target: %v → %v", *d.Before.DebtPerKLOC, *d.After.DebtPerKLOC)
		}
	}
}

// Accepting is real in the pair above: thin raises a thin-wrapper item and
// thin-accepted records it as accepted.
func TestDebtInvariantAcceptanceIsReal(t *testing.T) {
	judged := func(target string) (items, accepted int) {
		r := cli(t, "check", "--repo", repos["invariants"], "--base", "base", "--target", target, "--format", "json", "--no-cache")
		var ck scorev2.CheckReport
		if err := json.Unmarshal([]byte(r.stdout), &ck); err != nil || ck.Judgement == nil {
			t.Fatalf("%s: decode: %v\n%s", target, err, r.stdout)
		}
		return len(ck.Judgement.Items), len(ck.Judgement.Accepted)
	}
	if i, a := judged("thin"); i != 1 || a != 0 {
		t.Errorf("thin: %d items, %d accepted; want 1, 0", i, a)
	}
	if i, a := judged("thin-accepted"); i != 0 || a != 1 {
		t.Errorf("thin-accepted: %d items, %d accepted; want 0, 1", i, a)
	}
}

// Known violation, kept visible rather than tuned away: moving Total's tail
// into finish, which takes eight parameters, should not lower debt, but it
// does. Total's cognitive excess (8) goes, because finish sits at the
// threshold (15) and Total falls to 8, while the parameters cost
// 2 × (8 − 5) = 6. A split removes up to the threshold's worth of excess and
// only parameters above 5 are charged, so threading locals through a helper
// is cheaper than the hotspot whenever 2 × (p − 5) is less than the excess
// removed. If the model changes so that the invariant holds, this test fails:
// then expect a change of at least 0.
func TestDebtInvariantThreadingLocalsKnownViolation(t *testing.T) {
	d := deltaV2(t, repos["invariants"], "", "base", "careless")
	want := scorev2.Debt{Complexity: -8, Parameters: 6, Total: -2}
	got := d.Ledger.Debt
	if !near(got.Complexity, want.Complexity) || !near(got.Parameters, want.Parameters) || !near(got.Total, want.Total) {
		t.Errorf("threading eight values through finish: debt change %+v, documented violation is %+v", got, want)
	}
}
