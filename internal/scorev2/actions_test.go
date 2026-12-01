package scorev2

import (
	"strings"
	"testing"
)

// Actions come by what they are worth: reuse, then delete, then
// restructuring, each kind largest first; a copy names what it copies.
func TestActionsOrderAndReuse(t *testing.T) {
	th := Thresholds{HotspotCognitive: 15, MaxParameters: 5, MaxLines: 80}
	loc := func(file, sym string, line int) Location { return Location{File: file, Symbol: sym, StartLine: line} }
	fs := []Factor{
		{Kind: KindComplexity, Location: loc("a.go", "big", 3), DebtDelta: 9, Metrics: map[string]int{"cognitive": 24}},
		{Kind: KindParameters, Location: loc("a.go", "helper", 40), DebtDelta: 4, Metrics: map[string]int{"params": 7}},
		{Kind: KindDuplicate, Location: loc("b.go", "copy", 1), DebtDelta: 2, Related: []Location{loc("b.go", "copy", 1), loc("c.go", "orig", 9)}},
		{Kind: KindComplexity, Location: loc("a.go", "bigger", 60), DebtDelta: 12, Metrics: map[string]int{"cognitive": 27}},
	}
	as := actions(fs, th, func(file, name string) bool { return name != "orig" })
	as = append(as, Action{Kind: ActDelete, Text: "Delete: x"})
	SortActions(as)
	var kinds []string
	for _, a := range as {
		kinds = append(kinds, a.Kind+" "+a.Location.Symbol)
	}
	if got := strings.Join(kinds, ", "); got != "reuse copy, delete , simplify bigger, simplify big, narrow helper" {
		t.Errorf("order: %s", got)
	}
	if as[0].Text != "Reuse: `copy` (b.go:1) copies `orig` (c.go:9); call it instead of keeping the copy" {
		t.Errorf("reuse: %s", as[0].Text)
	}
	if !strings.Contains(as[2].Text, "cognitive complexity 27, above 15") {
		t.Errorf("simplify: %s", as[2].Text)
	}
	var b strings.Builder
	WriteActions(&b, nil, as, "##", 0)
	if !strings.Contains(b.String(), ComplexityBar) || !strings.HasPrefix(b.String(), "## Do this first\n\n1. Reuse") {
		t.Errorf("markdown:\n%s", b.String())
	}
}

// The list is capped strictly; one line says what was cut, by kind, with
// the range of each kind's measure. Under the cap there is no such line.
func TestWriteActionsCap(t *testing.T) {
	var as []Action
	for i, cog := range []int{56, 19, 30, 22} {
		as = append(as, Action{Kind: ActSimplify, Text: "Simplify f" + string(rune('a'+i)), Value: cog, Limit: 15, Debt: float64(cog - 15)})
	}
	as = append(as, Action{Kind: ActDelete, Text: "Delete: x"}, Action{Kind: ActDelete, Text: "Delete: y"},
		Action{Kind: ActShorten, Text: "Shorten g", Value: 91, Limit: 80, Debt: 1})
	SortActions(as)
	var b strings.Builder
	WriteActions(&b, nil, as, "##", 3)
	want := "## Do this first\n\n1. Delete: x\n2. Delete: y\n3. Simplify fa\n\n" +
		"4 more: 3 functions above cognitive complexity 15 (19 to 30); 1 function longer than 80 lines (91). Full list below.\n\n" +
		ComplexityBar + "\n\n"
	if b.String() != want {
		t.Errorf("capped:\n%s\nwant:\n%s", b.String(), want)
	}
	b.Reset()
	WriteActions(&b, nil, as, "##", 8)
	if strings.Contains(b.String(), "more:") || strings.Count(b.String(), ComplexityBar) != 1 || !strings.Contains(b.String(), "7. Shorten g") {
		t.Errorf("under the cap:\n%s", b.String())
	}
}
