package textdiff

import (
	"reflect"
	"testing"
)

// Hunks pairs each run of deleted lines with the inserted lines that
// replace it; a pure insertion or deletion has an empty side.
func TestHunks(t *testing.T) {
	old := []byte("a\nb\nc\nd\ne\n")
	cur := []byte("a\nB\nc\nd\nnew\ne\n")
	got, approx := Hunks(old, cur)
	want := []Hunk{
		{Old: Range{2, 2}, New: Range{2, 2}},
		{Old: Range{5, 4}, New: Range{5, 5}},
	}
	if approx || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v (approx %v), want %+v", got, approx, want)
	}
	if got, _ := Hunks(cur, cur); got != nil {
		t.Fatalf("identical texts: %+v", got)
	}
}
