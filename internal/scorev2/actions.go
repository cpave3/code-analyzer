package scorev2

import (
	"cmp"
	"fmt"
	"io"
	"slices"
	"strings"
)

// Action kinds, in the order they are worth doing: reuse existing code, then
// delete dead code, then restructure.
const (
	ActReuse      = "reuse"
	ActDelete     = "delete"
	ActSimplify   = "simplify"
	ActNarrow     = "narrow"
	ActShorten    = "shorten"
	ActDependency = "dependency"
)

var actionOrder = []string{ActReuse, ActDelete, ActSimplify, ActNarrow, ActShorten, ActDependency}

// Action is one concrete thing to do about what a change introduced.
type Action struct {
	Kind     string   `json:"kind"`
	Text     string   `json:"text"`
	Location Location `json:"location"`
	Debt     float64  `json:"debt,omitempty"` // what it adds, when it is a debt factor
}

// ComplexityBar is what lowers complexity debt and what does not.
const ComplexityBar = "Extracting a subroutine with a narrow interface lowers debt; a helper that needs many parameters adds parameter debt instead; " +
	"removing branches or reusing existing code is the real fix."

// SortActions orders actions by kind (reuse first), then by debt.
func SortActions(as []Action) {
	slices.SortStableFunc(as, func(a, b Action) int {
		return cmp.Or(cmp.Compare(slices.Index(actionOrder, a.Kind), slices.Index(actionOrder, b.Kind)), cmp.Compare(b.Debt, a.Debt))
	})
}

// actions are what to do about the introduced and worsened factors. new
// reports whether a callable, by file and name, is new or changed code.
func actions(fs []Factor, t Thresholds, new func(file, name string) bool) []Action {
	var out []Action
	for _, f := range fs {
		a := Action{Location: f.Location, Debt: f.DebtDelta}
		at := fmt.Sprintf("`%s` (%s:%d)", f.Location.Symbol, f.Location.File, f.Location.StartLine)
		switch f.Kind {
		case KindDuplicate:
			a.Kind, a.Text = ActReuse, reuseText(f, new)
		case KindComplexity:
			a.Kind, a.Text = ActSimplify, fmt.Sprintf("Simplify %s: cognitive complexity %d, above %d. Remove branches or call existing code first; extract only a step with a narrow interface",
				at, f.Metrics["cognitive"], t.HotspotCognitive)
		case KindParameters:
			a.Kind, a.Text = ActNarrow, fmt.Sprintf("Narrow %s: %d parameters, above %d. Pass less, or keep the step inline in its caller", at, f.Metrics["params"], t.MaxParameters)
		case KindLength:
			a.Kind, a.Text = ActShorten, fmt.Sprintf("Shorten %s: %d lines, above %d. Delete dead or duplicated code, or extract self-contained steps", at, f.Metrics["lines"], t.MaxLines)
		default:
			a.Kind, a.Text = ActDependency, "Fix the dependency: "+f.Explanation
		}
		out = append(out, a)
	}
	SortActions(out)
	return out
}

// reuseText names the copy and what it copies: the members the change wrote
// copy the ones it did not.
func reuseText(f Factor, new func(file, name string) bool) string {
	var copies, originals []string
	for _, m := range f.Related {
		at := fmt.Sprintf("`%s` (%s:%d)", m.Symbol, m.File, m.StartLine)
		if new(m.File, m.Symbol) {
			copies = append(copies, at)
		} else {
			originals = append(originals, at)
		}
	}
	if len(copies) > 0 && len(originals) > 0 {
		return fmt.Sprintf("Reuse: %s copies %s; call it instead of keeping the copy", strings.Join(copies, ", "), originals[0])
	}
	all := append(copies, originals...)
	return fmt.Sprintf("Reuse: %s are copies of each other; keep one and call it", strings.Join(all, ", "))
}

// WriteActions renders actions as a numbered list under a heading (at most
// top, 0 = all), with the complexity bar when a restructuring is asked for.
func WriteActions(w io.Writer, as []Action, heading string, top int) {
	if len(as) == 0 {
		return
	}
	fmt.Fprintf(w, "%s Do this first\n\n", heading)
	restructure := false
	for i, a := range as {
		if top > 0 && i == top {
			fmt.Fprintf(w, "%d more below.\n", len(as)-top)
			break
		}
		fmt.Fprintf(w, "%d. %s\n", i+1, a.Text)
		restructure = restructure || a.Kind == ActSimplify || a.Kind == ActNarrow || a.Kind == ActShorten
	}
	if restructure {
		fmt.Fprintf(w, "\n%s\n", ComplexityBar)
	}
	fmt.Fprintln(w)
}
