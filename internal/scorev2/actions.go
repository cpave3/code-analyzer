package scorev2

import (
	"cmp"
	"fmt"
	"io"
	"slices"
	"strings"
)

// Action kinds, in the order they are worth doing: reuse existing code,
// delete dead code, fix what the defect rules found (comments ...), then
// restructure.
const (
	ActReuse      = "reuse"
	ActDelete     = "delete"
	ActHandle     = "handle"
	ActStub       = "stub"
	ActCheck      = "check"
	ActComment    = "comment"
	ActCondition  = "condition"
	ActTernary    = "ternary"
	ActRedundant  = "redundant"
	ActSimplify   = "simplify"
	ActNarrow     = "narrow"
	ActShorten    = "shorten"
	ActDependency = "dependency"
)

var actionOrder = []string{ActReuse, ActDelete, ActHandle, ActStub, ActCheck, ActComment, ActCondition, ActTernary, ActRedundant, ActSimplify, ActNarrow, ActShorten, ActDependency}

// Action is one concrete thing to do about what a change introduced.
type Action struct {
	Kind     string   `json:"kind"`
	Text     string   `json:"text"`
	Location Location `json:"location"`
	Debt     float64  `json:"debt,omitempty"`  // what it adds, when it is a debt factor
	Value    int      `json:"value,omitempty"` // the measure it is over: cognitive complexity, parameters or lines
	Limit    int      `json:"limit,omitempty"` // the threshold that measure is over
}

// ComplexityBar is what lowers complexity debt and what does not, stated
// once after the actions.
const ComplexityBar = "Extraction counts when the helper has a narrow interface; removing branches or calling existing code is the real fix."

// DefaultActions is how many actions a report lists before the remainder
// line.
const DefaultActions = 8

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
			a.Kind, a.Value, a.Limit = ActSimplify, f.Metrics["cognitive"], t.HotspotCognitive
			a.Text = fmt.Sprintf("Simplify %s: cognitive complexity %d, above %d.", at, a.Value, a.Limit)
		case KindParameters:
			a.Kind, a.Value, a.Limit = ActNarrow, f.Metrics["params"], t.MaxParameters
			a.Text = fmt.Sprintf("Narrow %s: %d parameters, above %d. Pass less, or keep the step inline in its caller", at, a.Value, a.Limit)
		case KindLength:
			a.Kind, a.Value, a.Limit = ActShorten, f.Metrics["lines"], t.MaxLines
			a.Text = fmt.Sprintf("Shorten %s: %d lines, above %d. Delete dead or duplicated code, or extract self-contained steps", at, a.Value, a.Limit)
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

// WriteActions renders actions as a numbered list under a heading, at most
// max of them (0 = all), then one line for what was cut, by kind, and the
// complexity bar once when a restructuring is asked for. Blocking items
// (fail-on structure) come first.
func WriteActions(w io.Writer, blocks []Block, as []Action, heading string, max int) {
	if len(as) == 0 && len(blocks) == 0 {
		return
	}
	fmt.Fprintf(w, "%s Do this first\n\n", heading)
	if len(blocks) > 0 {
		fmt.Fprint(w, "**Blocking** (fail-on structure): fix these, or say why the change needs them. Everything else below is guidance.\n\n")
		for _, t := range BlockingText(blocks) {
			fmt.Fprintf(w, "- %s\n", t)
		}
		fmt.Fprintln(w)
	}
	shown := as
	if max > 0 && len(as) > max {
		shown = as[:max]
	}
	for i, a := range shown {
		fmt.Fprintf(w, "%d. %s\n", i+1, a.Text)
	}
	if rest := as[len(shown):]; len(rest) > 0 {
		fmt.Fprintf(w, "\n%d more: %s. Full list below.\n", len(rest), remainder(rest))
	}
	if slices.ContainsFunc(as, func(a Action) bool { return a.Kind == ActSimplify || a.Kind == ActNarrow || a.Kind == ActShorten }) {
		fmt.Fprintf(w, "\n%s\n", ComplexityBar)
	}
	fmt.Fprintln(w)
}

// remainder says what was cut, by kind in action order, with the range of
// the measure each kind is over.
func remainder(as []Action) string {
	var parts []string
	for _, kind := range actionOrder {
		var vals []int
		for _, a := range as {
			if a.Kind == kind {
				vals = append(vals, a.Value)
			}
		}
		if len(vals) == 0 {
			continue
		}
		n, limit := len(vals), 0
		for _, a := range as {
			if a.Kind == kind {
				limit = a.Limit
				break
			}
		}
		var part string
		switch kind {
		case ActReuse:
			part = plural(n, "copy", "copies") + " to replace with a call"
		case ActDelete:
			part = plural(n, "piece", "pieces") + " of dead code to delete"
		case ActHandle:
			part = plural(n, "error", "errors") + " to handle or return"
		case ActStub:
			part = plural(n, "stub", "stubs") + " to implement or remove"
		case ActCheck:
			part = plural(n, "needless check", "needless checks") + " to remove"
		case ActComment:
			part = plural(n, "comment", "comments") + " to rewrite or delete"
		case ActCondition:
			part = plural(n, "condition", "conditions") + " to give named parts"
		case ActTernary:
			part = plural(n, "nested ternary", "nested ternaries") + " to rewrite"
		case ActRedundant:
			part = plural(n, "redundant construct", "redundant constructs") + " to simplify"
		case ActSimplify:
			part = fmt.Sprintf("%s above cognitive complexity %d (%s)", plural(n, "function", "functions"), limit, span(vals))
		case ActNarrow:
			part = fmt.Sprintf("%s with more than %d parameters (%s)", plural(n, "function", "functions"), limit, span(vals))
		case ActShorten:
			part = fmt.Sprintf("%s longer than %d lines (%s)", plural(n, "function", "functions"), limit, span(vals))
		default:
			part = plural(n, "dependency to fix", "dependencies to fix")
		}
		parts = append(parts, part)
	}
	return strings.Join(parts, "; ")
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// span is "lo to hi", or the one value.
func span(vals []int) string {
	lo, hi := slices.Min(vals), slices.Max(vals)
	if lo == hi {
		return fmt.Sprint(lo)
	}
	return fmt.Sprintf("%d to %d", lo, hi)
}
