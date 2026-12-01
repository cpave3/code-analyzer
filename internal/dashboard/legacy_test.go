package dashboard

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/cameron/code-evaluator/internal/scorev2"
	"github.com/cameron/code-evaluator/internal/viz"
)

// The web UI reads debt in four components, a score per module and cc per
// callable; the API fills them from the current model.
func TestLegacyShapes(t *testing.T) {
	d := scorev2.Debt{Complexity: 4, Parameters: 2, Length: 1, Duplication: 3, Architecture: 10, Total: 20}
	if l := toLegacy(d); l.Complexity != 7 || l.Nesting != 0 || l.Duplication != 3 || l.Architecture != 10 || l.Total != 20 {
		t.Errorf("legacy debt: %+v", l)
	}
	if s := legacyScore(25, 1000); s == nil || *s != 50 {
		t.Errorf("score at 25 debt/kLOC: %v", s)
	}
	if legacyScore(5, 0) != nil {
		t.Error("no lines, no score")
	}
	g := &viz.Data{Modules: []viz.Module{{ID: "go:m", Lines: 1000, Debt: d}}, Callables: []viz.Callable{{ID: "c", Cognitive: 21, Cyclomatic: 9}}}
	b, err := json.Marshal(legacyGraph(g))
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, want := range []string{`"nesting":0`, `"score":55.56`, `"cc":21`, `"cog":21`} {
		if !strings.Contains(s, want) {
			t.Errorf("graph JSON lacks %s:\n%s", want, s)
		}
	}
	if strings.Count(s, `"modules"`) != 1 {
		t.Errorf("one modules list:\n%s", s)
	}
}
