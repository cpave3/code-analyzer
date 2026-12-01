package scorev2

import (
	"testing"

	"github.com/cameron/code-evaluator/internal/model"
)

// A callable owes complexity, parameter and length debt above each limit,
// each as its own factor; one within every limit owes nothing.
func TestCallableDebtAndCompanions(t *testing.T) {
	a := &Analysis{Weights: DefaultWeights(), Thresholds: Thresholds{HotspotCognitive: 15, MaxParameters: 4, MaxLines: 80}}
	u := &Unit{ID: "m"}
	wide := &model.Symbol{Name: "wide", File: "m/a.go", Metrics: &model.Metrics{Cognitive: 20, Params: 8, Lines: 105}}
	narrow := &model.Symbol{Name: "narrow", File: "m/a.go", Metrics: &model.Metrics{Cognitive: 15, Params: 4, Lines: 80}}
	a.callable(u, wide, "go")
	a.callable(u, narrow, "go")
	c := u.Components
	if c.Callables != 2 || c.Hotspots != 1 || c.CognitiveExcess != 5 || c.ParameterExcess != 16 || c.LengthExcess != 25 {
		t.Fatalf("components: %+v", c)
	}
	d := DebtOf(c, a.Weights)
	if d.Complexity != 5 || d.Parameters != 16 || d.Length != 2.5 || d.Total != 23.5 {
		t.Errorf("debt: %+v", d)
	}
	if len(a.Callables) != 1 || a.Callables[0].Debt != 23.5 {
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

// Parameter debt is the square of the excess over the limit of 4: cheap at
// 5 or 6, more than a split can save (the hotspot threshold, 15) from 8.
func TestParameterDebtIsQuadratic(t *testing.T) {
	a := &Analysis{Weights: DefaultWeights(), Thresholds: Thresholds{HotspotCognitive: 15, MaxParameters: 4, MaxLines: 80}}
	for params, want := range map[int]float64{3: 0, 4: 0, 5: 1, 6: 4, 7: 9, 8: 16, 10: 36} {
		u := &Unit{ID: "m"}
		a.Callables = nil
		a.callable(u, &model.Symbol{Name: "f", File: "m/a.go", Metrics: &model.Metrics{Params: params}}, "go")
		if got := DebtOf(u.Components, a.Weights).Parameters; got != want {
			t.Errorf("%d parameters: debt %v, want %v", params, got, want)
		}
	}
}

// A debt component the configuration turns off owes nothing; the
// measurements behind it (a hotspot is still a hotspot) are kept.
func TestDebtComponentOff(t *testing.T) {
	a := &Analysis{Weights: DefaultWeights(), Thresholds: Thresholds{HotspotCognitive: 15, MaxParameters: 4, MaxLines: 80}, Off: []string{"complexity", "length"}}
	u := &Unit{ID: "m"}
	a.callable(u, &model.Symbol{Name: "wide", File: "m/a.go", Metrics: &model.Metrics{Cognitive: 20, Params: 8, Lines: 105}}, "go")
	c := u.Components
	if c.Hotspots != 1 || c.CognitiveExcess != 0 || c.LengthExcess != 0 || c.ParameterExcess != 16 {
		t.Fatalf("components: %+v", c)
	}
	if len(a.Callables) != 1 || a.Callables[0].Debt != 16 || len(callableFactors(a.Callables[0], a.Thresholds, a.Weights)) != 1 {
		t.Errorf("only parameter debt is owed: %+v", a.Callables)
	}
}
