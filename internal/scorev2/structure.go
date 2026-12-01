package scorev2

import (
	"fmt"
	"io"
	"strings"

	"github.com/cameron/code-evaluator/internal/change"
	"github.com/cameron/code-evaluator/internal/index"
	"github.com/cameron/code-evaluator/internal/model"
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
//   - c: a duplication factor the change introduced or worsened: a new
//     clone group, or a new member of one;
//   - d: a rule violation or cycle factor the change introduced.
//
// (c) and (d) follow what the change added, not the repository-wide gates,
// whose net counts a removal elsewhere in the change can cancel.
func (h callableHistory) structural(factors []Factor, after *Analysis) []Block {
	var out []Block
	add := func(c string, f Factor, detail string) {
		out = append(out, Block{Case: c, What: caseWhat[c], Location: f.Location, Detail: detail, ID: f.ID})
	}
	for _, f := range factors {
		switch {
		case f.Kind == KindComplexity:
			c := h.after[f.Location.File+":"+f.Location.Symbol]
			if p, as := h.past(c.Key); p != nil {
				if was, limit := p.Metrics.Cognitive, after.Thresholds.HotspotCognitive; was <= limit || c.Cognitive-was >= after.growth {
					add(CaseHotspotGrew, f, fmt.Sprintf("cognitive complexity %d → %d%s, above %d", was, c.Cognitive, as, limit))
				}
			} else if c.Cognitive > after.newAbove {
				add(CaseNewFarAbove, f, fmt.Sprintf("new, cognitive complexity %d, above %d for new code", c.Cognitive, after.newAbove))
			}
		case f.Kind == KindDuplicate:
			add(CaseNewClone, f, f.Explanation)
		case f.Kind == KindViolation, f.Kind == KindCycle:
			add(CaseArchitecture, f, f.Explanation)
		}
	}
	return out
}

// past is the callable a target callable descends from, with a note when
// that is a judgement rather than the same name: lineage paired it by
// structural similarity with a callable of another name or file, or it took
// over a deleted callable's callers (see orphans). Heuristic identity
// decides case (a), so the block says which it used.
func (h callableHistory) past(key string) (*model.Symbol, string) {
	if p := h.pred[key]; p != nil && p.Key != key {
		return p, fmt.Sprintf(" (paired with deleted `%s` by structural similarity)", p.DisplayName())
	} else if p != nil {
		return p, ""
	}
	if o := h.orphan[key]; o != nil {
		return o, fmt.Sprintf(" (taken as `%s`, deleted beside it: its callers call this now)", o.DisplayName())
	}
	return nil, ""
}

// orphans pairs, file by file, the one callable a change added with no past
// (lineage found none, typically a rename whose rewrite changed the body too
// much) with the one it deleted with no heir, when each is the only one in
// that file and the deleted one's callers moved over: it had callers, each
// of those files now uses the new name, and the old name is used nowhere.
// Only fail-on structure reads it; the debt numbers keep lineage's view.
func orphans(cs *change.Set, pred map[string]*model.Symbol, base, target *index.Snapshot) map[string]*model.Symbol {
	inherited := map[*model.Symbol]bool{}
	for _, b := range pred {
		inherited[b] = true
	}
	added, deleted := map[string][]*model.Symbol{}, map[string][]*model.Symbol{}
	for _, sc := range cs.Symbols {
		switch {
		case sc.Base == nil && sc.Target != nil && sc.Target.Callable() && pred[sc.Target.Key] == nil:
			added[sc.Target.File] = append(added[sc.Target.File], sc.Target)
		case sc.Target == nil && sc.Base != nil && sc.Base.Callable() && !inherited[sc.Base]:
			deleted[sc.Base.File] = append(deleted[sc.Base.File], sc.Base)
		}
	}
	out := map[string]*model.Symbol{}
	for file, a := range added {
		if d := deleted[file]; len(a) == 1 && len(d) == 1 && callersMoved(d[0], a[0], base, target) {
			out[a[0].Key] = d[0]
		}
	}
	return out
}

// callersMoved reports whether the files that used old's name in base all
// use now's name in target, and none uses old's name any more.
func callersMoved(old, now *model.Symbol, base, target *index.Snapshot) bool {
	callers := 0
	for p, f := range base.Files {
		if f.Parsed == nil || f.Parsed.Refs[old.Name] == 0 {
			continue
		}
		callers++
		if t := target.Files[p]; t == nil || t.Parsed == nil || t.Parsed.Refs[now.Name] == 0 {
			return false
		}
	}
	for _, f := range target.Files {
		if f.Parsed != nil && f.Parsed.Refs[old.Name] > 0 {
			return false
		}
	}
	return callers > 0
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
