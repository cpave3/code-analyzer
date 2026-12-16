package changemap

import (
	"reflect"
	"testing"

	"github.com/cameron/code-evaluator/internal/change"
	"github.com/cameron/code-evaluator/internal/model"
)

// A function replaced by another on the same lines keeps both symbols:
// equal spans do not contain each other, and base lines are never
// compared with target lines.
func TestInnermostKeepsEqualSpans(t *testing.T) {
	oldFn := &change.SymbolChange{Status: change.SymDeleted, Base: &model.Symbol{Key: "OldFn"}}
	newFn := &change.SymbolChange{Status: change.SymAdded, Target: &model.Symbol{Key: "NewFn"}}
	class := &change.SymbolChange{Status: change.SymModified, Target: &model.Symbol{Key: "C"}}
	target := []symHit{{newFn, [2]int{10, 15}}, {class, [2]int{1, 40}}}
	base := []symHit{{oldFn, [2]int{10, 15}}}
	got := innermost(base, innermost(target, nil))
	if want := []string{"s:NewFn", "s:OldFn"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}
