package dashboard

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/cameron/code-evaluator/internal/scorev2"
	"github.com/cameron/code-evaluator/internal/viz"
)

// The page's graph carries each callable's debt by component, from the
// analysis; one list of callables, no score.
func TestGraphCallableDebt(t *testing.T) {
	a := &scorev2.Analysis{Callables: []scorev2.CallableDebt{{File: "a.go", StartLine: 3, Name: "Big", Params: 6, Debt: 13.5, ComplexityDebt: 7, ParameterDebt: 4, LengthDebt: 2.5}}}
	d := &viz.Data{Modules: []viz.Module{{ID: "go:m", Lines: 1000}}, Callables: []viz.Callable{{ID: "a.go:3:Big", Cognitive: 22, Debt: 13.5}, {ID: "b.go:1:copy", CloneDebt: 2}}}
	b, err := json.Marshal(withCallableDebt(d, a))
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, want := range []string{`"cog":22,`, `"params":6,"complexityDebt":7,"parameterDebt":4,"lengthDebt":2.5`, `"cloneDebt":2,"params":0,"complexityDebt":0`} {
		if !strings.Contains(s, want) {
			t.Errorf("graph JSON lacks %s:\n%s", want, s)
		}
	}
	if strings.Count(s, `"callables":[`) != 1 || strings.Contains(s, `"score"`) {
		t.Errorf("one callables list and no score:\n%s", s)
	}
}
