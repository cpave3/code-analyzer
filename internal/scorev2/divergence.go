package scorev2

import (
	"fmt"
	"slices"
	"strings"

	"github.com/cameron/code-evaluator/internal/judgement"
	"github.com/cameron/code-evaluator/internal/model"
)

// Divergence says how much of a fall in duplication debt is clone groups that
// shrank because the change edited one copy and left the others, not because
// it merged them.
type Divergence struct {
	// Points is what those groups owed in scope before, less what their
	// remaining copies owe now.
	Points float64 `json:"points"`
	// Drop is the fall in duplication debt in scope.
	Drop   float64  `json:"drop"`
	Edited []string `json:"edited"`
	Note   string   `json:"note"`
}

// divergence is nil unless duplication debt fell and part of the fall is a
// group the change split by editing one member and nothing else of it.
func (r *CheckReport) divergence(ds []judgement.Divergence) *Divergence {
	d := &Divergence{Drop: r2(r.dupDebt[0] - r.dupDebt[1])}
	if d.Drop <= 0 {
		return nil
	}
	for _, x := range ds {
		if !x.Alone {
			continue // other copies changed too: the fall is not this edit's alone
		}
		var rest []*model.Symbol
		for _, m := range x.Members {
			if m != x.Edited {
				rest = append(rest, m)
			}
		}
		if p := r.cloneDebt(x.Members) - r.cloneDebt(rest); p > 0 {
			d.Points += p
			d.Edited = append(d.Edited, x.Edited.DisplayName())
		}
	}
	d.Points = r2(min(d.Points, d.Drop))
	if d.Points <= 0 {
		return nil
	}
	slices.Sort(d.Edited)
	d.Edited = slices.Compact(d.Edited)
	who := "`" + strings.Join(d.Edited, "`, `") + "` was edited and its copies were not"
	if len(d.Edited) > 1 {
		who = strings.Replace(who, "was edited and its", "were edited and their", 1)
	}
	d.Note = fmt.Sprintf("duplication debt down %g, of which ~%g is copies that diverged: %s, so they no longer match; they were not merged", d.Drop, d.Points, who)
	return d
}

// kindDebt is the debt of the factors of one kind.
func kindDebt(fs []Factor, kind string) float64 {
	sum := 0.0
	for _, f := range fs {
		if f.Kind == kind {
			sum += f.Debt
		}
	}
	return sum
}

// cloneDebt is what a clone group of these members owes in scope, as
// duplication debt counts it.
func (r *CheckReport) cloneDebt(members []*model.Symbol) float64 {
	n := float64(len(members))
	if n < 2 {
		return 0
	}
	sum := 0.0
	for _, m := range members {
		if r.Scope.Match(m.File) {
			sum += float64(m.Tokens) * (n - 1) / n / r.Weights.TokensPerPoint
		}
	}
	return sum
}
