package scorev2

import (
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/cameron/code-evaluator/internal/judgement"
	"github.com/cameron/code-evaluator/internal/model"
)

// Relocation says how much of a debt drop is code that moved into new
// callables nearly unchanged.
type Relocation struct {
	// Points is the estimate: the debt the callables would have with the
	// moved code back in them (at most what they had before), less what they
	// and the moved code have now.
	Points float64 `json:"points"`
	// Drop is what it is compared with: the fall in scope debt, or, when
	// scope debt did not fall, what existing callables lost.
	Drop float64  `json:"drop"`
	Into []string `json:"into"`
	Note string   `json:"note"`
}

// AddJudgement attaches the code that requires judgement, and says when a debt
// drop is mostly relocated code, or a duplication drop partly diverged copies.
// None of it changes the debt or the verdict.
func (r *CheckReport) AddJudgement(s *judgement.Section) {
	r.Judgement = s
	r.Diverged = r.divergence(s.Diverged)
	moved := map[*model.Symbol][]judgement.Move{}
	for _, m := range s.Moves {
		moved[m.From] = append(moved[m.From], m)
	}
	rel := &Relocation{}
	for _, moves := range moved {
		if p := r.relocated(moves); p > 0 {
			rel.Points += p
			for _, m := range moves {
				rel.Into = append(rel.Into, m.Helper.DisplayName())
			}
		}
	}
	slices.Sort(rel.Into)
	net := r2(r.ScopeDebtAfter - r.ScopeDebtBefore)
	rel.Drop = max(-net, 0)
	what := fmt.Sprintf("debt down %g", rel.Drop)
	if net >= 0 {
		rel.Drop = r.takenOff()
		what = fmt.Sprintf("debt %+g, after %g taken off existing code", net, rel.Drop)
	}
	rel.Points = r2(min(rel.Points, rel.Drop))
	if rel.Points <= 0 || 2*rel.Points < rel.Drop {
		return // not most of the drop
	}
	rel.Note = fmt.Sprintf("%s, of which ~%g is relocated code (%s): the logic moved, it did not shrink", what, rel.Points, strings.Join(rel.Into, ", "))
	r.Relocated = rel
}

// takenOff is the complexity and nesting debt existing callables lost.
func (r *CheckReport) takenOff() float64 {
	sum := 0.0
	for _, f := range r.Improved {
		if f.Kind == KindComplexity || f.Kind == KindNesting {
			sum -= f.DebtDelta
		}
	}
	return r2(sum)
}

// relocated estimates how much of a callable's debt drop is code that moved
// out of it: what its debt would be with that code inlined again, capped at
// what it was, less its debt now and the moved code's own.
func (r *CheckReport) relocated(moves []judgement.Move) float64 {
	b, t := moves[0].Origin, moves[0].From
	cc, nest := t.Metrics.Cyclomatic, t.Metrics.MaxNesting
	own := r.debtOf(t.Metrics.Cyclomatic, t.Metrics.MaxNesting)
	for _, m := range moves {
		cc += m.Helper.Metrics.Decisions
		nest = max(nest, m.Depth+m.Helper.Metrics.MaxNesting)
		own += r.debtOf(m.Helper.Metrics.Cyclomatic, m.Helper.Metrics.MaxNesting)
	}
	return r.debtOf(min(cc, b.Metrics.Cyclomatic), min(nest, b.Metrics.MaxNesting)) - own
}

func (r *CheckReport) debtOf(cyclomatic, nesting int) float64 {
	return float64(max(0, cyclomatic-r.Thresholds.HotspotCyclomatic+1))*r.Weights.CyclomaticExcess +
		float64(max(0, nesting-r.Thresholds.HotspotNesting+1))*r.Weights.NestingExcess
}

// WriteJudgementMarkdown renders the section, with a heading of the given
// level. Each item is one line that starts with its ID, so a hook can pick
// the items it has not shown.
func WriteJudgementMarkdown(w io.Writer, s *judgement.Section, heading string) {
	if s == nil || len(s.Items)+len(s.Accepted) == 0 {
		return
	}
	fmt.Fprintf(w, "%s Requires judgement (%d)\n\n", heading, len(s.Items))
	if len(s.Items) > 0 {
		fmt.Fprint(w, "Questions, not failures: these never fail the check and add no debt. Decide on each: keep it, with a one-line reason, or undo or redo it.\n\n")
	}
	for _, it := range s.Items {
		var sigs []string
		for _, sig := range it.Signals {
			s := fmt.Sprintf("**%s**: %s. %s", sig.Detector, sig.Detail, sig.Question)
			if sig.Caveat != "" {
				s += " (" + sig.Caveat + ".)"
			}
			sigs = append(sigs, s)
		}
		fmt.Fprintf(w, "- [%s] `%s` at `%s`: %s\n", it.ID, esc(it.Symbol), locStr(Location{File: it.File, StartLine: it.StartLine, EndLine: it.EndLine}), strings.Join(sigs, " "))
	}
	for _, a := range s.Accepted {
		fmt.Fprintf(w, "- Accepted (%s): %s in `%s`, `%s`: %s\n", a.By, a.Detector, esc(a.Symbol), a.File, a.Reason)
	}
	fmt.Fprintln(w)
}
