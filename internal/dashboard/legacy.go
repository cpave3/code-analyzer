package dashboard

import (
	"math"

	"github.com/cameron/code-evaluator/internal/config"
	"github.com/cameron/code-evaluator/internal/scorev2"
	"github.com/cameron/code-evaluator/internal/viz"
)

// The web UI (web/dist) was built for the earlier model: cyclomatic and
// nesting debt and a 0–100 score. Until it is rebuilt, the API keeps the
// fields it reads, filled from the current model so its numbers agree with
// the debt the rest of CodeEval reports:
//
//   - debt.complexity is all callable debt (cognitive excess, and the
//     parameter and length debt of callables); debt.nesting is 0, since
//     cognitive complexity charges nesting;
//   - a callable's cc is its cognitive complexity, and thresholds.cyclomatic
//     is the hotspot threshold + 1, so the UI's "cc − threshold + 1" is the
//     cognitive excess; thresholds.nesting is above any real depth, so the
//     UI shows no nesting points;
//   - score is computed here, for the UI only: 100 × 25 ÷ (25 + debt/kLOC).

// legacyNesting is above any nesting depth a callable has.
const legacyNesting = 1000

// legacyHalfScore is the debt per kLOC at which the UI's score is 50.
const legacyHalfScore = 25.0

// legacyDebt is debt in the UI's four components.
type legacyDebt struct {
	Complexity   float64 `json:"complexity"`
	Nesting      float64 `json:"nesting"`
	Duplication  float64 `json:"duplication"`
	Architecture float64 `json:"architecture"`
	Total        float64 `json:"total"`
}

func toLegacy(d scorev2.Debt) legacyDebt {
	r := d.Rounded()
	return legacyDebt{Complexity: r2(r.Total - r.Duplication - r.Architecture), Duplication: r.Duplication, Architecture: r.Architecture, Total: r.Total}
}

// legacyScore is the UI's 0–100 score for debt over source lines.
func legacyScore(total float64, lines int) *float64 {
	if lines <= 0 {
		return nil
	}
	s := r2(100 * legacyHalfScore / (legacyHalfScore + total/(float64(lines)/1000)))
	return &s
}

func legacyThresholds(cfg *config.Config) map[string]int {
	return map[string]int{"cyclomatic": cfg.Complexity.HotspotCognitive + 1, "nesting": legacyNesting, "minCloneTokens": cfg.Duplication.MinTokens}
}

func legacyWeights() map[string]float64 {
	w := scorev2.DefaultWeights()
	return map[string]float64{"cyclomaticExcessPoint": w.CognitiveExcess, "nestingExcessLevel": 0, "redundantTokensPerPoint": w.TokensPerPoint,
		"ruleViolationEdge": w.RuleViolation, "cycleUnit": w.CycleUnit, "halfScoreDensity": legacyHalfScore}
}

// legacyModule is a graph module with the UI's debt and score.
type legacyModule struct {
	viz.Module
	Debt  legacyDebt `json:"debt"`
	Score *float64   `json:"score"`
}

// legacyGraphData is the graph data in the UI's shape.
type legacyGraphData struct {
	*viz.Data
	Modules []legacyModule `json:"modules"`
}

// legacyGraph is the graph data with each module's debt in the UI's
// components and its score, and each callable's cc set to its cognitive
// complexity.
func legacyGraph(d *viz.Data) legacyGraphData {
	for i := range d.Callables {
		d.Callables[i].Cyclomatic = d.Callables[i].Cognitive
	}
	out := legacyGraphData{Data: d}
	for _, m := range d.Modules {
		out.Modules = append(out.Modules, legacyModule{Module: m, Debt: toLegacy(m.Debt), Score: legacyScore(m.Debt.Total, m.Lines)})
	}
	return out
}

// legacyExplain gives callable factors the kind the UI files under
// complexity: parameter and length debt are callable debt too.
func legacyExplain(r *scorev2.ExplainReport) *scorev2.ExplainReport {
	for i, f := range r.Factors {
		if f.Kind == scorev2.KindParameters || f.Kind == scorev2.KindLength {
			r.Factors[i].Kind = scorev2.KindComplexity
		}
	}
	return r
}

func r2(v float64) float64 { return math.Round(v*100) / 100 }
