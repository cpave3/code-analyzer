package dashboard

import (
	"fmt"
	"math"
	"net/http"

	"github.com/cameron/code-evaluator/internal/config"
	"github.com/cameron/code-evaluator/internal/scorev2"
	"github.com/cameron/code-evaluator/internal/tally"
	"github.com/cameron/code-evaluator/internal/viz"
)

// handleChecks returns the served repository's tally, as `codeeval votes
// --format json` prints it, read from its common git directory at each
// request (nothing is written).
func (s *Server) handleChecks(w http.ResponseWriter, r *http.Request) {
	dir, err := tally.Dir(s.ev.RepoPath())
	var sum *tally.Summary
	if err == nil {
		sum, err = tally.Load(dir, tally.Since{}, config.Checks(s.reg.Checks()))
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	sum.Enabled = s.cfg.Tally.Enabled // the served configuration's
	writeJSON(w, sum)
}

// graphCallable is a graph callable with what it owes by debt component.
type graphCallable struct {
	viz.Callable
	Params         int     `json:"params"`
	ComplexityDebt float64 `json:"complexityDebt"`
	ParameterDebt  float64 `json:"parameterDebt"`
	LengthDebt     float64 `json:"lengthDebt"`
}

// graphData is a commit's module graph for the page: its callables carry
// their debt by component, so a function's debt can be explained.
type graphData struct {
	*viz.Data
	Callables []graphCallable `json:"callables"`
}

// withCallableDebt adds each callable's debt by component from the
// analysis the graph was built from (a clone member that owes no callable
// debt has none).
func withCallableDebt(d *viz.Data, a *scorev2.Analysis) graphData {
	by := map[string]scorev2.CallableDebt{}
	for _, c := range a.Callables {
		by[fmt.Sprintf("%s:%d:%s", c.File, c.StartLine, c.Name)] = c
	}
	out := graphData{Data: d, Callables: make([]graphCallable, 0, len(d.Callables))}
	for _, c := range d.Callables {
		cd := by[c.ID]
		out.Callables = append(out.Callables, graphCallable{Callable: c, Params: cd.Params,
			ComplexityDebt: r2(cd.ComplexityDebt), ParameterDebt: r2(cd.ParameterDebt), LengthDebt: r2(cd.LengthDebt)})
	}
	return out
}

func r2(v float64) float64 { return math.Round(v*100) / 100 }
