package scorev2

import (
	"fmt"
	"maps"
	"strings"

	"github.com/cameron/code-evaluator/internal/change"
	"github.com/cameron/code-evaluator/internal/model"
)

// callableKind: a factor kind owed by one callable.
func callableKind(kind string) bool {
	return kind == KindComplexity || kind == KindParameters || kind == KindLength
}

// kindDebt is what the callable owes of one factor kind.
func (c CallableDebt) kindDebt(kind string) float64 {
	switch kind {
	case KindComplexity:
		return c.ComplexityDebt
	case KindParameters:
		return c.ParameterDebt
	case KindLength:
		return c.LengthDebt
	}
	return 0
}

// callableFactors are a callable's factors: one per kind it owes debt of.
func callableFactors(c CallableDebt, t Thresholds, w Weights) []Factor {
	m := map[string]int{"cognitive": c.Cognitive, "params": c.Params, "lines": c.Lines, "cyclomatic": c.Cyclomatic, "decisions": c.Decisions, "nesting": c.Nesting}
	loc := Location{File: c.File, StartLine: c.StartLine, EndLine: c.EndLine, Symbol: c.Name}
	f := func(prefix, kind string, debt float64, why string) Factor {
		return Factor{ID: prefix + ":" + c.File + ":" + c.Name, Kind: kind, Module: c.Module, Language: c.Language, Location: loc, Metrics: m, Debt: debt, Explanation: why}
	}
	var out []Factor
	if c.ComplexityDebt > 0 {
		out = append(out, f("cog", KindComplexity, c.ComplexityDebt, fmt.Sprintf("cognitive complexity %d is %d point(s) above the hotspot threshold %d (max nesting %d, %d lines)",
			c.Cognitive, c.Cognitive-t.HotspotCognitive, t.HotspotCognitive, c.Nesting, c.Lines)))
	}
	if c.ParameterDebt > 0 {
		out = append(out, f("params", KindParameters, c.ParameterDebt, fmt.Sprintf("%d parameters, %d above the limit of %d: %d² (×%g)",
			c.Params, c.Params-t.MaxParameters, t.MaxParameters, c.Params-t.MaxParameters, w.ParameterExcess)))
	}
	if c.LengthDebt > 0 {
		out = append(out, f("len", KindLength, c.LengthDebt, fmt.Sprintf("%d lines, %d above the limit of %d (%g per 10 lines)",
			c.Lines, c.Lines-t.MaxLines, t.MaxLines, w.LengthPer10Lines)))
	}
	return out
}

// callableHistory compares a changed callable's factors with its past: its
// base predecessor, following renames and moved bodies.
type callableHistory struct {
	after   map[string]CallableDebt // file:name → target callable
	before  map[string]CallableDebt // key → base callable
	changed map[string]bool         // target keys the change touched
	names   map[string]bool         // file:name of the target callables the change touched
	pred    map[string]*model.Symbol
	// orphan pairs a callable added without a past with the one deleted
	// without an heir in its file, for fail-on structure only (see orphans).
	orphan map[string]*model.Symbol
}

// isNew reports whether the change wrote or edited the callable.
func (h callableHistory) isNew(file, name string) bool { return h.names[file+":"+name] }

func newCallableHistory(before, after *Analysis, cs *change.Set, pred map[string]*model.Symbol) callableHistory {
	h := callableHistory{after: map[string]CallableDebt{}, before: map[string]CallableDebt{}, changed: map[string]bool{}, names: map[string]bool{}, pred: pred}
	for _, c := range after.Callables {
		h.after[c.File+":"+c.Name] = c
	}
	for _, c := range before.Callables {
		h.before[c.Key] = c
	}
	for _, sc := range cs.Symbols {
		if sc.Target != nil {
			h.changed[sc.Target.Key] = true
			h.names[sc.Target.File+":"+sc.Target.DisplayName()] = true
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
	measure, now, before, limit := "cognitive", c.Cognitive, b.Cognitive, t.HotspotCognitive
	switch f.Kind {
	case KindParameters:
		measure, now, before, limit = "parameters", c.Params, b.Params, t.MaxParameters
	case KindLength:
		measure, now, before, limit = "lines", c.Lines, b.Lines, t.MaxLines
	}
	f.Metrics = maps.Clone(f.Metrics)
	f.Metrics["base"+strings.ToUpper(measure[:1])+measure[1:]] = before
	f.Remediation.Acceptance = append([]string{}, f.Remediation.Acceptance...)
	f.Remediation.Target = fmt.Sprintf("at minimum, back to the pre-change %s %d (now %d); ideally ≤ %d, which removes the factor", measure, before, now, limit)
	f.Remediation.Acceptance[0] = fmt.Sprintf("`%s` %s ≤ %d (its pre-change value), or a justified won't-fix", c.Name, measure, before)
}
