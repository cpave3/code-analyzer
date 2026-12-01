package scorev2

import (
	"fmt"
	"io"
	"strings"
)

// FailStructure is the fail-on mode that fails only on the structural
// cases below, whatever the debt totals: a change that adds a little debt
// passes, one that grows a hotspot, adds a callable far above the
// threshold, a clone or a dependency violation fails.
const FailStructure = "structure"

// Structure cases.
const (
	CaseHotspotGrew  = "a" // an existing callable above the threshold grew
	CaseNewFarAbove  = "b" // a new callable far above the threshold
	CaseNewClone     = "c" // a new structural clone
	CaseArchitecture = "d" // a new architecture rule violation or cycle
)

var caseWhat = map[string]string{
	CaseHotspotGrew:  "existing callable grew as a hotspot",
	CaseNewFarAbove:  "new callable far above the threshold",
	CaseNewClone:     "new structural clone",
	CaseArchitecture: "new dependency rule violation or cycle",
}

// Block is one reason fail-on structure fails: the case, where, and what
// was measured. ID is the factor's, for the failure fingerprint.
type Block struct {
	Case     string   `json:"case"`
	What     string   `json:"what"`
	Location Location `json:"location"`
	Detail   string   `json:"detail"`
	ID       string   `json:"id"`
}

// structural lists what fail-on structure fails on, from the introduced
// and worsened factors (a debt component that is off has none):
//   - a: a complexity factor of a callable that existed before the change
//     (lineage-aware: renamed or moved, it is the same callable) that is
//     above the hotspot threshold and either crossed it in this change or
//     grew by at least complexity.blockGrowth (default 3): a point or two
//     added to a function that was already large is guidance;
//   - b: a complexity factor of a new callable whose cognitive complexity
//     is above complexity.blockNewAbove (default twice the threshold);
//   - c: a duplication factor, when no_new_structural_duplicates failed;
//   - d: a rule violation or cycle factor, when no_new_rule_violations or
//     no_new_cycles failed.
func (h callableHistory) structural(factors []Factor, gates []Gate, after *Analysis) []Block {
	failed := map[string]bool{}
	for _, g := range gates {
		failed[g.Name] = !g.Passed
	}
	var out []Block
	add := func(c string, f Factor, detail string) {
		out = append(out, Block{Case: c, What: caseWhat[c], Location: f.Location, Detail: detail, ID: f.ID})
	}
	for _, f := range factors {
		switch {
		case f.Kind == KindComplexity:
			c := h.after[f.Location.File+":"+f.Location.Symbol]
			if p := h.pred[c.Key]; p != nil {
				if was, limit := p.Metrics.Cognitive, after.Thresholds.HotspotCognitive; was <= limit || c.Cognitive-was >= after.growth {
					add(CaseHotspotGrew, f, fmt.Sprintf("cognitive complexity %d → %d, above %d", was, c.Cognitive, limit))
				}
			} else if c.Cognitive > after.newAbove {
				add(CaseNewFarAbove, f, fmt.Sprintf("new, cognitive complexity %d, above %d for new code", c.Cognitive, after.newAbove))
			}
		case f.Kind == KindDuplicate && failed["no_new_structural_duplicates"]:
			add(CaseNewClone, f, f.Explanation)
		case f.Kind == KindViolation && failed["no_new_rule_violations"], f.Kind == KindCycle && failed["no_new_cycles"]:
			add(CaseArchitecture, f, f.Explanation)
		}
	}
	return out
}

// FailingIDs are the identities of what failed the debt check: the
// blocking items under fail-on structure, else every introduced or worsened
// factor.
func (r *CheckReport) FailingIDs() []string {
	var ids []string
	if r.FailOn == FailStructure {
		for _, b := range r.Blocking {
			ids = append(ids, b.ID)
		}
		return ids
	}
	for _, f := range r.Factors {
		ids = append(ids, f.ID)
	}
	return ids
}

// BlockingSummary is the failure line under fail-on structure: each case
// that fired, with its callables.
func (r *CheckReport) BlockingSummary() string {
	var parts []string
	for _, b := range r.Blocking {
		parts = append(parts, fmt.Sprintf("%s: `%s` (%s)", b.Case, blockName(b), b.What))
	}
	return strings.Join(parts, "; ")
}

func blockName(b Block) string {
	if b.Location.Symbol != "" {
		return b.Location.Symbol
	}
	return b.Location.File
}

// Blocks are the blocking items of a report, nil for none (or no report).
func (r *CheckReport) Blocks() []Block {
	if r == nil {
		return nil
	}
	return r.Blocking
}

// writeBlocking writes the check's Blocking line, when anything blocks.
func writeBlocking(w io.Writer, bs []Block) {
	if len(bs) > 0 {
		fmt.Fprintf(w, "- **Blocking:** %s\n", (&CheckReport{Blocking: bs}).BlockingSummary())
	}
}

// BlockingText is what the blocking items are, written for "Do this first".
func BlockingText(bs []Block) []string {
	var out []string
	for _, b := range bs {
		out = append(out, fmt.Sprintf("(%s) %s: `%s` at %s: %s", b.Case, b.What, blockName(b), locStr(b.Location), b.Detail))
	}
	return out
}
