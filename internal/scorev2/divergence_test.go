package scorev2

import (
	"testing"

	"github.com/cameron/code-evaluator/internal/judgement"
	"github.com/cameron/code-evaluator/internal/model"
)

func TestDivergence(t *testing.T) {
	sym := func(name, file string) *model.Symbol { return &model.Symbol{Name: name, File: file, Tokens: 60} }
	a, b, c := sym("a", "x/a.go"), sym("b", "x/b.go"), sym("c", "y/c.go")
	pair := judgement.Divergence{Edited: a, Members: []*model.Symbol{a, b}, Alone: true}
	three := judgement.Divergence{Edited: a, Members: []*model.Symbol{a, b, c}, Alone: true}
	report := func(before, after float64, scope ...string) *CheckReport {
		r := &CheckReport{Scope: Scope{Paths: scope}, dupDebt: [2]float64{before, after}}
		r.Weights.TokensPerPoint = 20
		return r
	}
	for _, tc := range []struct {
		name   string
		r      *CheckReport
		ds     []judgement.Divergence
		points float64 // 0: no note
	}{
		// A pair of 60-token copies owes 60 tokens (3 points); split, nothing.
		{"a pair", report(3, 0), []judgement.Divergence{pair}, 3},
		// Three owe 120 tokens (6 points); the two left owe 60 (3).
		{"a group of three", report(6, 3), []judgement.Divergence{three}, 3},
		{"at most the drop", report(5, 4), []judgement.Divergence{pair}, 1},
		{"in scope only", report(1.5, 0, "x/b.go"), []judgement.Divergence{pair}, 1.5},
		{"debt did not fall", report(3, 3), []judgement.Divergence{pair}, 0},
		{"other copies changed too", report(3, 0), []judgement.Divergence{{Edited: a, Members: pair.Members}}, 0},
		{"nothing diverged", report(3, 0), nil, 0},
	} {
		d := tc.r.divergence(tc.ds)
		switch {
		case tc.points == 0 && d != nil:
			t.Errorf("%s: want no note, got %+v", tc.name, d)
		case tc.points != 0 && (d == nil || d.Points != tc.points || d.Note == ""):
			t.Errorf("%s: want %v points, got %+v", tc.name, tc.points, d)
		}
	}
}
