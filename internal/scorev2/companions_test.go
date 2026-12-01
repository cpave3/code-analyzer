package scorev2

import (
	"testing"

	"github.com/cameron/code-evaluator/internal/model"
)

// A callable owes complexity, parameter and length debt above each limit,
// each as its own factor; one within every limit owes nothing.
func TestCallableDebtAndCompanions(t *testing.T) {
	a := &Analysis{Weights: DefaultWeights(), Thresholds: Thresholds{HotspotCognitive: 15, MaxParameters: 5, MaxLines: 80}}
	u := &Unit{ID: "m"}
	wide := &model.Symbol{Name: "wide", File: "m/a.go", Metrics: &model.Metrics{Cognitive: 20, Params: 8, Lines: 105}}
	narrow := &model.Symbol{Name: "narrow", File: "m/a.go", Metrics: &model.Metrics{Cognitive: 15, Params: 5, Lines: 80}}
	a.callable(u, wide, "go")
	a.callable(u, narrow, "go")
	c := u.Components
	if c.Callables != 2 || c.Hotspots != 1 || c.CognitiveExcess != 5 || c.ParameterExcess != 3 || c.LengthExcess != 25 {
		t.Fatalf("components: %+v", c)
	}
	d := DebtOf(c, a.Weights)
	if d.Complexity != 5 || d.Parameters != 6 || d.Length != 2.5 || d.Total != 13.5 {
		t.Errorf("debt: %+v", d)
	}
	if len(a.Callables) != 1 || a.Callables[0].Debt != 13.5 {
		t.Fatalf("only the wide callable owes debt: %+v", a.Callables)
	}
	fs := callableFactors(a.Callables[0], a.Thresholds, a.Weights)
	var kinds []string
	sum := 0.0
	for _, f := range fs {
		kinds = append(kinds, f.ID)
		sum += f.Debt
	}
	if len(fs) != 3 || kinds[0] != "cog:m/a.go:wide" || kinds[1] != "params:m/a.go:wide" || kinds[2] != "len:m/a.go:wide" || sum != d.Total {
		t.Errorf("factors %v sum %v", kinds, sum)
	}
}
