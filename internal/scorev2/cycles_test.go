package scorev2

import (
	"reflect"
	"testing"

	"github.com/cameron/code-evaluator/internal/lang"
	"github.com/cameron/code-evaluator/internal/model"
)

// Nested edges (a unit and a unit nested in it) are left out of cycle
// detection: a parent and its children are no cycle, while siblings that
// depend on each other, and a cycle across families, still are.
func TestCyclesLeaveNestedEdgesOut(t *testing.T) {
	g := lang.NewGraph()
	edge := func(from, to string, nested bool) {
		g.AddEdge(from, to, model.Location{File: from, Line: 1})
		if nested {
			g.MarkNested(from, to)
		}
	}
	edge("hull.rs", "hull/cut.rs", true)
	edge("hull/cut.rs", "hull.rs", true)
	edge("battles.rs", "battles/tick.rs", true)
	edge("battles/tick.rs", "battles.rs", true)
	edge("battles/tick.rs", "battles/fire.rs", false)
	edge("battles/fire.rs", "battles/tick.rs", false)
	edge("battles.rs", "ships.rs", false)
	edge("ships.rs", "battles.rs", false)
	want := [][]string{{"battles.rs", "ships.rs"}, {"battles/fire.rs", "battles/tick.rs"}}
	if got := sccs(g); !reflect.DeepEqual(got, want) {
		t.Errorf("cycles\n got %v\nwant %v", got, want)
	}
}
