package scorev2

import (
	"fmt"
	"sort"
	"strings"

	"github.com/cameron/code-evaluator/internal/change"
	"github.com/cameron/code-evaluator/internal/config"
	"github.com/cameron/code-evaluator/internal/index"
	"github.com/cameron/code-evaluator/internal/judgement"
	"github.com/cameron/code-evaluator/internal/lang"
	"github.com/cameron/code-evaluator/internal/model"
	"github.com/cameron/code-evaluator/internal/report"
)

// Schemas for factor reports.
const (
	ExplainSchema = "codeeval.explain/v2"
	CheckSchema   = "codeeval.check/v2"
)

// Factor kinds.
const (
	KindComplexity = "complexity" // cognitive complexity above the hotspot threshold
	KindParameters = "parameters" // parameters above the limit
	KindLength     = "length"     // lines above the limit
	KindDuplicate  = "duplication"
	KindViolation  = "rule_violation"
	KindCycle      = "cycle"
)

// Location points at source.
type Location struct {
	File      string `json:"file"`
	StartLine int    `json:"startLine"`
	EndLine   int    `json:"endLine,omitempty"`
	Symbol    string `json:"symbol,omitempty"`
}

// Remediation is deterministic, rule-based guidance for fixing a factor.
type Remediation struct {
	Strategy   string   `json:"strategy"`
	Target     string   `json:"target"`
	Steps      []string `json:"steps"`
	Acceptance []string `json:"acceptance"`
	Caution    string   `json:"caution,omitempty"`
}

// Factor is one item contributing debt to a scope.
type Factor struct {
	ID              string         `json:"id"`
	Kind            string         `json:"kind"`
	Module          string         `json:"module"`
	Language        string         `json:"language"`
	Location        Location       `json:"location"`
	Metrics         map[string]int `json:"metrics,omitempty"`
	Debt            float64        `json:"debt"`
	Share           float64        `json:"shareOfScopeDebt"` // 0–1
	CumulativeShare float64        `json:"cumulativeShare"`
	Explanation     string         `json:"explanation"`
	Related         []Location     `json:"related,omitempty"`
	Remediation     Remediation    `json:"remediation"`
	// check mode only
	Change    string  `json:"change,omitempty"`    // introduced | worsened
	DebtDelta float64 `json:"debtDelta,omitempty"` // after − before for this item
}

// Scope selects files by path prefix or glob.
type Scope struct {
	Paths []string `json:"paths"` // empty = whole codebase
}

// Match reports whether a repository path is in scope. A pattern without
// glob characters matches the path itself or anything below it.
func (s Scope) Match(p string) bool {
	if len(s.Paths) == 0 {
		return true
	}
	for _, pat := range s.Paths {
		pat = strings.TrimSuffix(strings.TrimPrefix(pat, "./"), "/")
		if strings.ContainsAny(pat, "*?") {
			if config.Match(pat, p) {
				return true
			}
			continue
		}
		if pat == "" || pat == "." || p == pat || strings.HasPrefix(p, pat+"/") {
			return true
		}
	}
	return false
}

// ScopeTotals summarises the scope.
type ScopeTotals struct {
	SourceFiles int      `json:"sourceFiles"`
	SourceLines int      `json:"sourceLines"`
	Callables   int      `json:"callables"`
	Hotspots    int      `json:"hotspots"`
	Debt        Debt     `json:"debt"`
	DebtPerKLOC *float64 `json:"debtPerKLOC"`
	Modules     []string `json:"modules"`
}

// ExplainReport lists the factors behind a scope's debt.
type ExplainReport struct {
	Header
	Revision report.Revision `json:"revision"`
	Scope    Scope           `json:"scope"`
	Coverage Coverage        `json:"coverage"`
	Totals   ScopeTotals     `json:"totals"`
	Factors  []Factor        `json:"factors"`
	Omitted  int             `json:"factorsOmitted"`
	// Concentration: how many of the largest factors make up 50% / 80% of the scope's debt.
	Concentration struct {
		Factors  int `json:"factors"`
		For50Pct int `json:"factorsFor50Percent"`
		For80Pct int `json:"factorsFor80Percent"`
	} `json:"concentration"`
	Guidance []string `json:"guidance"`
}

func guidance() []string {
	return []string{
		"preserve behaviour: add or confirm characterisation tests for a factor's code before changing it; the evaluator does not run code",
		"remove complexity, do not only move it: removing branches or reusing existing code is the real fix; check the cognitive ledger of the changed callables with `codeeval check`",
		"extract a subroutine only with a narrow interface and one purpose; avoid creating new hotspot helpers (cognitive above the threshold) while removing a root's debt",
		"do not delete features, inline configuration into data tables, or reshape syntax solely to lower the number; debt is an uncalibrated structural proxy",
		"verify each fix by re-running `codeeval explain` on the same scope (the factor should disappear or shrink) and `codeeval check` on the change (gates pass, no new factors)",
	}
}

func remediation(f *Factor, t Thresholds) Remediation {
	switch f.Kind {
	case KindComplexity:
		cog := f.Metrics["cognitive"]
		return Remediation{
			Strategy: "lower this callable's cognitive complexity",
			Target:   fmt.Sprintf("cognitive ≤ %d (now %d) removes this factor; each point less removes 1 debt point", t.HotspotCognitive, cog),
			Steps: []string{
				"remove branches that are not needed: merge conditions that lead to the same outcome, drop dead cases, and call existing code that already does a step",
				"flatten nesting with guard clauses that return or continue early; each level of nesting raises the cost of every branch inside it",
				"extract a self-contained step into a subroutine with a narrow interface (few parameters, one purpose); a helper that needs many of this callable's locals adds parameter debt instead of removing debt",
				"keep each extracted helper at or below the hotspot threshold",
			},
			Acceptance: []string{
				fmt.Sprintf("`%s` cognitive ≤ %d, or a justified won't-fix", f.Location.Symbol, t.HotspotCognitive),
				"no new hotspot callables introduced in the same change",
				"cognitive complexity across the changed callables does not increase",
				"existing and characterisation tests pass",
			},
			Caution: "large roots usually need several focused changes; split work per responsibility and verify between steps",
		}
	case KindParameters:
		return Remediation{
			Strategy: "narrow this callable's interface",
			Target:   fmt.Sprintf("≤ %d parameters (now %d) removes this factor; it owes the square of the excess, so each parameter removed saves more than the next", t.MaxParameters, f.Metrics["params"]),
			Steps: []string{
				"pass what the callable needs, not everything its caller has: compute values inside it, or split it by responsibility",
				"if it was extracted from a larger function and needs many of its locals, keep that step inline or move more of the work, with its data, into it",
				"remove parameters that are unused or always passed the same value",
			},
			Acceptance: []string{fmt.Sprintf("`%s` has ≤ %d parameters, or a justified won't-fix", f.Location.Symbol, t.MaxParameters), "existing and characterisation tests pass"},
			Caution:    "bundling the parameters into one struct or object lowers the count without narrowing the interface; this measure does not see that, a reviewer does",
		}
	case KindLength:
		return Remediation{
			Strategy: "shorten this callable",
			Target:   fmt.Sprintf("≤ %d lines (now %d) removes this factor", t.MaxLines, f.Metrics["lines"]),
			Steps: []string{
				"delete dead and duplicated code first, and call existing code that already does a step",
				"extract self-contained steps into subroutines with narrow interfaces (few parameters, one purpose)",
			},
			Acceptance: []string{fmt.Sprintf("`%s` has ≤ %d lines, or a justified won't-fix", f.Location.Symbol, t.MaxLines), "existing and characterisation tests pass"},
			Caution:    "do not join lines or drop blank lines to fit; the count is of source lines and the goal is less code to read",
		}
	case KindDuplicate:
		exact := f.Metrics["exact"] == 1
		r := Remediation{
			Strategy: "consolidate duplicated callables",
			Target:   fmt.Sprintf("one implementation instead of %d copies", f.Metrics["members"]),
			Steps: []string{
				"confirm the copies have the same semantics (structural clones may differ in literals or names that matter)",
				"move one implementation to a module every caller may import under the configured architecture rules",
				"replace the other copies with calls; delete the copies",
			},
			Acceptance: []string{"the clone group shrinks to one member (or is removed)", "no new architecture rule violations", "tests for every caller pass"},
		}
		if !exact {
			r.Caution = "structural similarity is a candidate signal, not proof of equivalence; if semantics differ or layering forbids a shared home, record a won't-fix with the reason"
		}
		return r
	case KindViolation:
		return Remediation{
			Strategy:   "remove the forbidden dependency",
			Target:     "no import from " + f.Metrics2("from") + " to " + f.Metrics2("to"),
			Steps:      []string{"find what the importing unit uses from the target", "route it through a permitted layer (an interface owned by the importer, or a service it may depend on)", "remove the import"},
			Acceptance: []string{"the rule violation disappears", "no new cycle or violation elsewhere"},
			Caution:    "confirm the rule reflects intent before changing code; documented rules can drift from accepted practice",
		}
	case KindCycle:
		return Remediation{
			Strategy:   "break the dependency cycle",
			Target:     "no strongly connected component containing this unit",
			Steps:      []string{"pick the cycle edge with the fewest import sites (listed as related locations)", "invert or move the shared type/function so that edge disappears"},
			Acceptance: []string{"the unit is no longer part of a cycle", "no new cycles introduced"},
			Caution:    "in TypeScript directory cycles are legal; treat as coupling to review, not a defect",
		}
	}
	return Remediation{}
}

// Metrics2 holds string metadata for violation factors.
func (f *Factor) Metrics2(k string) string {
	for _, r := range f.Related {
		if r.Symbol == k {
			return r.File
		}
	}
	return ""
}

// cycleSites are the edges from unit u to the other units of its cycle
// comp, each at its first import site; nested edges are not cycle edges.
func cycleSites(g *lang.Graph, u string, comp []string) []Location {
	var rel []Location
	for to, locs := range g.Edges[u] {
		if contains(comp, to) && !g.IsNested(u, to) {
			rel = append(rel, Location{File: locs[0].File, StartLine: locs[0].Line, Symbol: fmt.Sprintf("%s → %s (%d import site(s))", u, to, len(locs))})
		}
	}
	return rel
}

// factors builds every debt factor of a snapshot within scope.
func factors(snap *index.Snapshot, a *Analysis, scope Scope) []Factor {
	var out []Factor
	w := a.Weights
	for _, c := range a.Callables {
		if scope.Match(c.File) {
			out = append(out, callableFactors(c, a.Thresholds, w)...)
		}
	}
	for _, g := range a.Clones {
		n := float64(len(g.Members))
		var in []CloneMember
		var rel []Location
		for _, m := range g.Members {
			rel = append(rel, Location{File: m.File, StartLine: m.StartLine, EndLine: m.EndLine, Symbol: m.Name})
			if scope.Match(m.File) {
				in = append(in, m)
			}
		}
		if len(in) == 0 {
			continue
		}
		debt := 0.0
		for _, m := range in {
			debt += float64(m.Tokens) * (n - 1) / n / w.TokensPerPoint
		}
		ex := 0
		if g.Exact {
			ex = 1
		}
		first := in[0]
		kind := "structural"
		if g.Exact {
			kind = "exact"
		}
		lang := ""
		if f := snap.Files[first.File]; f != nil {
			lang = f.Language
		}
		out = append(out, Factor{ID: "dup:" + first.File + ":" + first.Name, Kind: KindDuplicate, Module: first.Module, Language: lang,
			Location: Location{File: first.File, StartLine: first.StartLine, EndLine: first.EndLine, Symbol: first.Name},
			Metrics:  map[string]int{"members": len(g.Members), "membersInScope": len(in), "exact": ex, "tokens": first.Tokens},
			Debt:     debt, Related: rel,
			Explanation: fmt.Sprintf("%s clone group of %d callables (%d in scope); %.0f redundant tokens attributed to this scope", kind, len(g.Members), len(in), debt*w.TokensPerPoint)})
	}
	for _, v := range a.Violations {
		if !scope.Match(v.File) {
			continue
		}
		out = append(out, Factor{ID: "rule:" + v.From + "->" + v.To, Kind: KindViolation, Module: v.From, Language: v.Language,
			Location: Location{File: v.File, StartLine: v.Line}, Debt: w.RuleViolation,
			Related:     []Location{{Symbol: "from", File: v.From}, {Symbol: "to", File: v.To}},
			Explanation: fmt.Sprintf("import %s → %s violates configured rule %q", v.From, v.To, v.Rule)})
	}
	for _, comp := range a.Cycles {
		for _, u := range comp {
			if !scope.Match(u) && !(len(scope.Paths) > 0 && anyPrefix(scope, u)) {
				continue
			}
			var rel []Location
			lang := ""
			for gid, g := range snap.Graphs {
				if !g.Nodes[u] {
					continue
				}
				lang = gid
				rel = append(rel, cycleSites(g, u, comp)...)
			}
			sort.Slice(rel, func(i, j int) bool { return rel[i].Symbol < rel[j].Symbol })
			out = append(out, Factor{ID: "cycle:" + u, Kind: KindCycle, Module: u, Language: lang, Location: Location{File: u}, Debt: w.CycleUnit, Related: rel,
				Metrics:     map[string]int{"cycleSize": len(comp)},
				Explanation: fmt.Sprintf("unit is in a %d-unit dependency cycle: %s", len(comp), strings.Join(comp, " ↔ "))})
		}
	}
	for i := range out {
		out[i].Debt = r2(out[i].Debt)
		out[i].Remediation = remediation(&out[i], a.Thresholds)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Debt != out[j].Debt {
			return out[i].Debt > out[j].Debt
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func anyPrefix(s Scope, unit string) bool {
	for _, p := range s.Paths {
		p = strings.TrimSuffix(p, "/")
		if strings.HasPrefix(unit, p) {
			return true
		}
	}
	return false
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

func shares(fs []Factor, total float64) {
	cum := 0.0
	for i := range fs {
		if total > 0 {
			fs[i].Share = r4(fs[i].Debt / total)
			cum += fs[i].Debt / total
			fs[i].CumulativeShare = r4(cum)
		}
	}
}

// NewExplainReport builds the factor report for a scope. top limits the
// factors listed (0 = all); totals always cover every factor.
func NewExplainReport(repo, cfgHash string, rev report.Revision, snap *index.Snapshot, a *Analysis, scope Scope, top int) *ExplainReport {
	r := &ExplainReport{Header: header(ExplainSchema, repo, cfgHash, a), Revision: rev, Scope: scope, Coverage: a.Coverage, Guidance: guidance()}
	if r.Scope.Paths == nil {
		r.Scope.Paths = []string{}
	}
	fs := factors(snap, a, scope)
	var t Components
	mods := map[string]bool{}
	for _, p := range snap.Paths {
		f := snap.Files[p]
		if f.Class != model.ClassSource || !f.Supported() || !scope.Match(p) {
			continue
		}
		t.SourceFiles++
		t.SourceLines += f.Parsed.Lines
		mods[f.Adapter.PackageOf(p)] = true
	}
	for _, s := range snap.Symbols {
		f := snap.Files[s.File]
		if s.Callable() && f != nil && f.Class == model.ClassSource && f.Supported() && scope.Match(s.File) {
			t.Callables++
			if s.Metrics.Cognitive > a.Thresholds.HotspotCognitive {
				t.Hotspots++
			}
		}
	}
	var d Debt
	for _, f := range fs {
		switch f.Kind {
		case KindComplexity:
			d.Complexity += f.Debt
		case KindParameters:
			d.Parameters += f.Debt
		case KindLength:
			d.Length += f.Debt
		case KindDuplicate:
			d.Duplication += f.Debt
		default:
			d.Architecture += f.Debt
		}
	}
	d.Total = d.Complexity + d.Parameters + d.Length + d.Duplication + d.Architecture
	r.Totals = ScopeTotals{SourceFiles: t.SourceFiles, SourceLines: t.SourceLines, Callables: t.Callables, Hotspots: t.Hotspots, Debt: d.rounded(), Modules: sortedKeys(mods)}
	if t.SourceLines > 0 {
		dens := d.Total / (float64(t.SourceLines) / 1000)
		r.Totals.DebtPerKLOC = fp(r2(dens))
	}
	shares(fs, d.Total)
	r.Concentration.Factors = len(fs)
	for i, f := range fs {
		if r.Concentration.For50Pct == 0 && f.CumulativeShare >= .5 {
			r.Concentration.For50Pct = i + 1
		}
		if r.Concentration.For80Pct == 0 && f.CumulativeShare >= .8 {
			r.Concentration.For80Pct = i + 1
		}
	}
	r.Factors = limit(fs, top)
	r.Omitted = len(fs) - len(r.Factors)
	return r
}

// ---- PR check ----

// CheckReport lists factors a change introduced or worsened.
type CheckReport struct {
	Header
	Base            report.Revision  `json:"base"`
	Target          report.Revision  `json:"target"`
	Scope           Scope            `json:"scope"`
	Size            ChangeSize       `json:"size"`
	Ledger          Ledger           `json:"ledger"`
	Changed         ChangedCallables `json:"changedCallables"`
	Gates           []Gate           `json:"gates"`
	Factors         []Factor         `json:"factors"`  // introduced or worsened in this change
	Improved        []Factor         `json:"improved"` // factors this change reduced or removed (base-side)
	ScopeDebtBefore float64          `json:"scopeDebtBefore"`
	ScopeDebtAfter  float64          `json:"scopeDebtAfter"`
	Failed          bool             `json:"failed"`
	FailOn          string           `json:"failOn"`
	// Blocking is why fail-on structure failed (set only in that mode).
	Blocking []Block `json:"blocking,omitempty"`
	// API and Dependencies are exported-API and internal-dependency changes
	// in scope: information for a reviewer, never a failure.
	API          []APIChange        `json:"apiChanges,omitempty"`
	Dependencies []DependencyChange `json:"dependencyChanges,omitempty"`
	DebtBudget   float64            `json:"debtBudget"` // debt points a change may add before net-debt or new-debt fails
	Guidance     []string           `json:"guidance"`
	// Judgement is code to decide on. It has no part in Failed or the debt.
	Judgement *judgement.Section `json:"judgement,omitempty"`
	// Relocated is set when most of a debt drop is moved code.
	Relocated *Relocation `json:"relocatedDebt,omitempty"`
	// Actions are what to do about the introduced and worsened factors,
	// reuse first, then restructuring.
	Actions   []Action `json:"actions"`
	actionCap int
	// Diverged is set when part of a fall in duplication debt is copies that
	// diverged rather than merged.
	Diverged *Divergence `json:"divergedDuplication,omitempty"`

	dupDebt    [2]float64 // duplication debt in scope, before and after
	structural []Block    // what fail-on structure fails on
}

// NewCheckReport compares two snapshots and lists factor changes within scope.
func NewCheckReport(repo, cfgHash string, baseRev, targetRev report.Revision, base, target *index.Snapshot, before, after *Analysis, cs *change.Set, scope Scope, failOn string) *CheckReport {
	r := &CheckReport{Header: header(CheckSchema, repo, cfgHash, after), Base: baseRev, Target: targetRev, Scope: scope, FailOn: failOn, Guidance: guidance()}
	if r.Scope.Paths == nil {
		r.Scope.Paths = []string{}
	}
	r.Size = size(cs)
	r.Size.addContext(cs, base, target)
	r.API, r.Dependencies = apiChanges(cs, base, target, scope), dependencyChanges(base, target, scope)
	r.Ledger = ledger(before.Codebase, after.Codebase)
	r.Changed = changed(base, target, cs)
	r.Gates = gates(r.Ledger, r.Changed)

	// Each changed target callable's base predecessor, following renames and
	// moved bodies.
	pred := Lineage(cs)
	heir := map[string]string{} // base key → target key
	for t, b := range pred {
		heir[b.Key] = t
	}
	hist := newCallableHistory(before, after, cs, pred)
	hist.orphan = orphans(cs, pred, base, target)
	tf := factors(target, after, scope)
	bfs := factors(base, before, scope)
	for _, f := range tf {
		r.ScopeDebtAfter += f.Debt
	}
	for _, f := range bfs {
		r.ScopeDebtBefore += f.Debt
	}
	r.dupDebt = [2]float64{kindDebt(bfs, KindDuplicate), kindDebt(tf, KindDuplicate)}
	r.ScopeDebtBefore, r.ScopeDebtAfter = r2(r.ScopeDebtBefore), r2(r.ScopeDebtAfter)
	baseByID := map[string]Factor{}
	for _, f := range bfs {
		baseByID[f.ID] = f
	}
	targetByID := map[string]Factor{}
	for _, f := range tf {
		targetByID[f.ID] = f
	}
	baseClone := map[string]int{}
	for _, g := range before.Clones {
		baseClone[g.Key] = len(g.Members)
	}
	cloneKeyOf := map[string]string{}
	for _, g := range after.Clones {
		for _, m := range g.Members {
			cloneKeyOf["dup:"+m.File+":"+m.Name] = g.Key
		}
	}
	for _, f := range tf {
		switch f.Kind {
		case KindComplexity, KindParameters, KindLength:
			if g, ok := hist.worse(f, after.Thresholds); ok {
				r.Factors = append(r.Factors, g)
			}
		case KindDuplicate:
			k := cloneKeyOf[f.ID]
			if n := f.Metrics["members"]; n > baseClone[k] {
				f.Change, f.DebtDelta = "introduced", f.Debt
				if baseClone[k] > 1 {
					f.Change = "worsened"
				}
				r.Factors = append(r.Factors, f)
			}
		default:
			if _, ok := baseByID[f.ID]; !ok {
				f.Change, f.DebtDelta = "introduced", f.Debt
				r.Factors = append(r.Factors, f)
			}
		}
	}
	// Improvements: base factors that disappeared or shrank (by id, or for a
	// callable by its heir's id).
	afterByKey := map[string]CallableDebt{}
	for _, c := range after.Callables {
		afterByKey[c.Key] = c
	}
	beforeCall := map[string]CallableDebt{}
	for _, c := range before.Callables {
		beforeCall[c.File+":"+c.Name] = c
	}
	for _, f := range bfs {
		id := f.ID
		if callableKind(f.Kind) {
			if h, ok := heir[beforeCall[f.Location.File+":"+f.Location.Symbol].Key]; ok {
				id = strings.SplitN(f.ID, ":", 2)[0] + ":" + afterByKey[h].File + ":" + afterByKey[h].Name
			}
		}
		if t, ok := targetByID[id]; !ok || t.Debt < f.Debt {
			after := 0.0
			if ok {
				after = t.Debt
			}
			f.DebtDelta = r2(after - f.Debt)
			f.Change = "reduced"
			if !ok {
				f.Change = "removed"
			}
			if callableKind(f.Kind) || f.Kind == KindDuplicate || !ok {
				r.Improved = append(r.Improved, f)
			}
		}
	}
	sort.SliceStable(r.Factors, func(i, j int) bool { return r.Factors[i].DebtDelta > r.Factors[j].DebtDelta })
	sort.SliceStable(r.Improved, func(i, j int) bool { return r.Improved[i].DebtDelta < r.Improved[j].DebtDelta })
	if r.Factors == nil {
		r.Factors = []Factor{}
	}
	if r.Improved == nil {
		r.Improved = []Factor{}
	}
	if r.Actions = actions(r.Factors, after.Thresholds, hist.isNew); r.Actions == nil {
		r.Actions = []Action{}
	}
	r.structural = hist.structural(r.Factors, after)
	r.Decide(0)
	return r
}

// Decide sets Failed under the report's fail-on mode, letting the change add
// up to budget debt points: net-debt compares the rise in scope debt, and
// new-debt the sum of what introduced and worsened factors added. A budget
// never excuses a failed gate.
func (r *CheckReport) Decide(budget float64) {
	r.DebtBudget, r.Failed = budget, false
	const eps = 0.001
	switch r.FailOn {
	case "new-debt":
		added := 0.0
		for _, f := range r.Factors {
			added += f.DebtDelta
		}
		r.Failed = len(r.Factors) > 0 && added > budget+eps
	case "net-debt":
		r.Failed = r.ScopeDebtAfter > r.ScopeDebtBefore+budget+eps
	case "gates":
		for _, g := range r.Gates {
			if !g.Passed {
				r.Failed = true
			}
		}
	case FailStructure:
		r.Blocking = r.structural
		r.Failed = len(r.Blocking) > 0
	}
}

// Limit keeps the first n introduced/worsened and improved factors (0 = all).
// Judgement items are never cut: each needs a decision.
// CapActions lists at most n actions in Markdown (0 = all); JSON keeps all.
func (r *CheckReport) CapActions(n int) { r.actionCap = n }

func (r *CheckReport) Limit(n int) {
	r.Factors, r.Improved = limit(r.Factors, n), limit(r.Improved, n)
}
