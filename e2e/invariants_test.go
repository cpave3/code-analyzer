package e2e

import (
	"encoding/json"
	"slices"
	"strings"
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

// Splitting the hotspot's tail off through a helper: the cognitive excess
// (8) goes either way, and the helper's parameter debt, (p − 4)², decides
// the result. Threading eight locals through costs 16, more than the
// threshold's worth (15) a split can ever save, so it raises debt; four
// parameters cost nothing; five and six still lower debt, by less.
func TestDebtInvariantThreadingLocals(t *testing.T) {
	for _, c := range []struct {
		variant, helper string
		params          float64
	}{
		{"careless", "finish, 8 parameters", 16},
		{"split6", "shippingTotal, 6 parameters", 4},
		{"split5", "withShipping, 5 parameters", 1},
		{"narrow", "shippingFor, 4 parameters", 0},
	} {
		d := deltaV2(t, repos["invariants"], "", "base", c.variant)
		want := scorev2.Debt{Complexity: -8, Parameters: c.params, Total: c.params - 8}
		got := d.Ledger.Debt
		if !near(got.Complexity, want.Complexity) || !near(got.Parameters, want.Parameters) || !near(got.Total, want.Total) {
			t.Errorf("%s (%s): debt change %+v, want %+v", c.variant, c.helper, got, want)
		}
	}
}

// Invariants of fail-on structure, the hooks' default, on the same fixture:
// what blocks (a to d), what is a question, and what is neither.
func TestStructureInvariants(t *testing.T) {
	for _, c := range []struct {
		variant, invariant string
		code               int
		blocking           string // case and symbol
		item               string // judgement items, as "symbol detector"
		action             string // an action kind "Do this first" must list
	}{
		{"denest", "pulling a nested block out of a hotspot lowers the summed complexity: passes, and is asked about by neither flat-split nor moved-code", 0, "", "", ""},
		{"narrow", "cutting a flat hotspot into well-formed pieces passes, as one flat-split question", 0, "", "Total flat-split", ""},
		{"careless", "a flat split through an 8-parameter helper passes the gate; the question says so and parameter debt is guidance", 0, "", "Total flat-split", scorev2.ActNarrow},
		{"grow", "growing an existing hotspot fails (a)", 3, "a Total", "", scorev2.ActSimplify},
		{"new31", "a new callable at cognitive 31 fails (b)", 3, "b Rate", "", scorev2.ActSimplify},
		{"new20", "a new callable at cognitive 20 passes, with guidance", 0, "", "", scorev2.ActSimplify},
		{"clone", "a new structural clone fails (c)", 3, "c itemsTotal", "", scorev2.ActReuse},
		{"rename", "a rename passes and raises nothing", 0, "", "", ""},
		{"move", "a move passes and raises nothing", 0, "", "", ""},
		{"format", "formatting passes and raises nothing", 0, "", "", ""},
		{"padding", "padding passes and raises nothing", 0, "", "", ""},
	} {
		r := cli(t, "check", "--repo", repos["invariants"], "--base", "base", "--target", c.variant, "--fail-on", "structure", "--format", "json", "--no-cache")
		var ck scorev2.CheckReport
		if err := json.Unmarshal([]byte(r.stdout), &ck); err != nil || ck.Judgement == nil {
			t.Fatalf("%s: decode: %v\n%s", c.variant, err, r.stdout)
		}
		var blocks, items, kinds []string
		for _, b := range ck.Blocking {
			blocks = append(blocks, b.Case+" "+b.Location.Symbol)
		}
		for _, it := range ck.Judgement.Items {
			for _, s := range it.Signals {
				items = append(items, it.Symbol+" "+s.Detector)
			}
		}
		for _, a := range ck.Actions {
			kinds = append(kinds, a.Kind)
		}
		if r.code != c.code || strings.Join(blocks, ", ") != c.blocking || strings.Join(items, ", ") != c.item ||
			c.action != "" && !slices.Contains(kinds, c.action) || c.action == "" && c.code == 0 && c.item == "" && len(kinds) > 0 {
			t.Errorf("%s: %s\nexit %d, blocking %v, items %v, actions %v", c.variant, c.invariant, r.code, blocks, items, kinds)
		}
	}
	// The flat-split questions: chunking guidance, and the wide interface.
	for variant, cue := range map[string]string{"narrow": "", "careless": "`finish` needs 8 of its caller's values"} {
		ck := checkJSON(t, variant)
		sig := ck.Judgement.Items[0].Signals[0]
		if !strings.HasPrefix(sig.Detail, "split into 2 functions; total cognitive complexity 23 → 23") || !strings.Contains(sig.Question, "Split at boundaries with a purpose") ||
			!strings.Contains(sig.Detail, cue) || cue == "" && strings.Contains(sig.Detail, "needs") {
			t.Errorf("%s: %+v", variant, sig)
		}
	}
}

func checkJSON(t *testing.T, variant string) scorev2.CheckReport {
	t.Helper()
	r := cli(t, "check", "--repo", repos["invariants"], "--base", "base", "--target", variant, "--fail-on", "structure", "--format", "json", "--no-cache")
	var ck scorev2.CheckReport
	if err := json.Unmarshal([]byte(r.stdout), &ck); err != nil || ck.Judgement == nil || len(ck.Judgement.Items) == 0 {
		t.Fatalf("%s: %v\n%s", variant, err, r.stdout)
	}
	return ck
}
