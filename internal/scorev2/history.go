package scorev2

import (
	"fmt"
	"maps"

	"github.com/cameron/code-evaluator/internal/change"
	"github.com/cameron/code-evaluator/internal/model"
)

// callableKind: a factor kind owed by one callable.
func callableKind(kind string) bool { return kind == KindComplexity }

// kindDebt is what the callable owes of one factor kind.
func (c CallableDebt) kindDebt(kind string) float64 {
	if kind == KindComplexity {
		return c.Debt
	}
	return 0
}

// callableHistory compares a changed callable's factors with its past: its
// base predecessor, following renames and moved bodies.
type callableHistory struct {
	after   map[string]CallableDebt // file:name → target callable
	before  map[string]CallableDebt // key → base callable
	changed map[string]bool         // target keys the change touched
	pred    map[string]*model.Symbol
}

func newCallableHistory(before, after *Analysis, cs *change.Set, pred map[string]*model.Symbol) callableHistory {
	h := callableHistory{after: map[string]CallableDebt{}, before: map[string]CallableDebt{}, changed: map[string]bool{}, pred: pred}
	for _, c := range after.Callables {
		h.after[c.File+":"+c.Name] = c
	}
	for _, c := range before.Callables {
		h.before[c.Key] = c
	}
	for _, sc := range cs.Symbols {
		if sc.Target != nil {
			h.changed[sc.Target.Key] = true
		}
	}
	return h
}

// worse is the factor as the change introduced or worsened it: only what the
// change added counts, and a worsened factor's target is its pre-change
// value. ok is false when the change did not add to it.
func (h callableHistory) worse(f Factor, t Thresholds) (Factor, bool) {
	c := h.after[f.Location.File+":"+f.Location.Symbol]
	if !h.changed[c.Key] {
		return f, false
	}
	prev, bc := 0.0, CallableDebt{}
	if p := h.pred[c.Key]; p != nil {
		bc = h.before[p.Key]
		prev = bc.kindDebt(f.Kind)
	}
	if f.Debt <= prev {
		return f, false
	}
	f.DebtDelta, f.Change = r2(f.Debt-prev), "introduced"
	if prev > 0 {
		f.Change = "worsened"
		baseline(&f, c, bc, t)
	}
	return f, true
}

// baseline aims a worsened factor at the callable's pre-change value.
func baseline(f *Factor, c, b CallableDebt, t Thresholds) {
	f.Metrics = maps.Clone(f.Metrics)
	f.Metrics["baseCognitive"] = b.Cognitive
	f.Remediation.Acceptance = append([]string{}, f.Remediation.Acceptance...)
	f.Remediation.Target = fmt.Sprintf("at minimum, back to the pre-change cognitive %d (now %d); ideally ≤ %d, which removes the factor", b.Cognitive, c.Cognitive, t.HotspotCognitive)
	f.Remediation.Acceptance[0] = fmt.Sprintf("`%s` cognitive ≤ %d (its pre-change value), or a justified won't-fix", c.Name, b.Cognitive)
}
