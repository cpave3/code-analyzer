package textdiff

import (
	"fmt"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func TestLines(t *testing.T) {
	old := []byte("a\nb\nc\nd\ne\n")
	nw := []byte("a\nB\nc\nd\nx\ny\ne\n")
	r := Lines(old, nw)
	if r.Added != 3 || r.Deleted != 1 {
		t.Fatalf("added=%d deleted=%d", r.Added, r.Deleted)
	}
	if !reflect.DeepEqual(r.OldChanged, []Range{{2, 2}}) {
		t.Fatalf("old %v", r.OldChanged)
	}
	if !reflect.DeepEqual(r.NewChanged, []Range{{2, 2}, {5, 6}}) {
		t.Fatalf("new %v", r.NewChanged)
	}
	if r := Lines(old, old); r.Added+r.Deleted != 0 {
		t.Fatalf("identical: %+v", r)
	}
	if r := Lines(nil, old); r.Added != 5 || r.NewChanged[0] != (Range{1, 5}) {
		t.Fatalf("add all: %+v", r)
	}
}

// Two texts that share almost nothing are recognised as past the budget
// without the search, whose trace grows with the square of the edits.
func TestLinesGivesUpCheaplyOnARewrite(t *testing.T) {
	var a, b strings.Builder
	for i := range 6000 {
		fmt.Fprintf(&a, "old %d\n", i)
		fmt.Fprintf(&b, "new %d\n", i)
	}
	old, now := []byte(a.String()), []byte(b.String())
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	d := Lines(old, now)
	runtime.ReadMemStats(&after)
	if !d.Approximate || d.Added != 6000 || d.Deleted != 6000 {
		t.Errorf("want 6000 lines each way, approximate: %+v", d)
	}
	if mb := (after.TotalAlloc - before.TotalAlloc) >> 20; mb > 4 {
		t.Errorf("allocated %d MB", mb)
	}
}
