package scorev2

import (
	"cmp"
	"fmt"
	"io"
	"math"
	"sort"
	"strings"

	"github.com/cameron/code-evaluator/internal/change"
	"github.com/cameron/code-evaluator/internal/config"
	"github.com/cameron/code-evaluator/internal/index"
	"github.com/cameron/code-evaluator/internal/model"
	"github.com/cameron/code-evaluator/internal/report"
)

// Header is common report metadata.
type Header struct {
	Schema     string      `json:"schema"`
	Scoring    string      `json:"scoringVersion"`
	Tool       report.Tool `json:"tool"`
	ConfigHash string      `json:"configHash"`
	Repository string      `json:"repository"`
	Weights    Weights     `json:"weights"`
	Thresholds Thresholds  `json:"thresholds"`
	Notes      []string    `json:"notes"`
	// DebtOff lists the debt components the configuration turned off.
	DebtOff []string `json:"debtOff,omitempty"`
	// Config says which configuration files were used (nil: the defaults).
	Config *config.Used `json:"config,omitempty"`
}

// SnapshotReport is the absolute measurement of one revision.
type SnapshotReport struct {
	Header
	Revision   report.Revision `json:"revision"`
	Coverage   Coverage        `json:"coverage"`
	Codebase   Unit            `json:"codebase"`
	Languages  []Unit          `json:"languages"`
	Modules    []Unit          `json:"modules"`
	Callables  []CallableDebt  `json:"topCallables"`
	Clones     []CloneGroup    `json:"topCloneGroups"`
	Violations []Violation     `json:"violations"`
	Cycles     [][]string      `json:"cycles"`
}

// ChangedCallables decomposes cognitive complexity in the callables a change
// touched, so a split shows whether complexity left or only moved.
type ChangedCallables struct {
	Modified          int    `json:"modified"`
	ModifiedCognitive [2]int `json:"modifiedCognitiveBeforeAfter"`
	Added             int    `json:"added"`
	AddedCognitive    int    `json:"addedCognitive"`
	Deleted           int    `json:"deleted"`
	DeletedCognitive  int    `json:"deletedCognitive"`
	NetCognitive      int    `json:"netCognitive"` // changed scope, after − before
}

// ModuleDelta is one module's change.
type ModuleDelta struct {
	ID         string  `json:"id"`
	Language   string  `json:"language"`
	DebtBefore float64 `json:"debtBefore"`
	DebtAfter  float64 `json:"debtAfter"`
	DebtDelta  Debt    `json:"debtDelta"`
}

// LanguageLedger is one language's before/after totals.
type LanguageLedger struct {
	Language string `json:"language"`
	Before   Unit   `json:"before"`
	After    Unit   `json:"after"`
	Ledger   Ledger `json:"ledger"`
}

func languageLedgers(before, after *Analysis) []LanguageLedger {
	bm, am := map[string]Unit{}, map[string]Unit{}
	for _, u := range before.Languages {
		bm[u.ID] = u
	}
	for _, u := range after.Languages {
		am[u.ID] = u
	}
	keys := map[string]bool{}
	for k := range bm {
		keys[k] = true
	}
	for k := range am {
		keys[k] = true
	}
	out := []LanguageLedger{}
	for _, k := range sortedKeys(keys) {
		b, a := bm[k], am[k]
		out = append(out, LanguageLedger{Language: k, Before: roundUnit(b), After: roundUnit(a), Ledger: ledger(b, a)})
	}
	return out
}

// Gate is an advisory pass/fail check.
type Gate struct {
	Name   string `json:"name"`
	Passed bool   `json:"passed"`
	Detail string `json:"detail"`
}

// Ledger is after − before for the codebase.
type Ledger struct {
	Components  Components `json:"components"`
	Debt        Debt       `json:"debt"`
	DebtPerKLOC *float64   `json:"debtPerKLOC"`
}

// ChangeSize is the size of the change in measured production source.
type ChangeSize struct {
	ChangedSourceFiles      int            `json:"changedSourceFiles"`
	ChangedSupportedFiles   int            `json:"changedSupportedSourceFiles"`
	ChangedSupportedLines   int            `json:"changedSupportedSourceLines"` // added + deleted
	UnsupportedChangedFiles map[string]int `json:"unsupportedChangedSourceFilesByLanguage"`
	// Set by check only: changed test files and their lines (context, not
	// evidence of correctness), and changed source or test files that have
	// syntax errors in the target, and in the base, whose metrics come from
	// error recovery.
	ChangedTestFiles     int      `json:"changedTestFiles,omitempty"`
	ChangedTestLines     int      `json:"changedTestLines,omitempty"`
	SyntaxErrorFiles     []string `json:"syntaxErrorFiles,omitempty"`
	BaseSyntaxErrorFiles []string `json:"baseSyntaxErrorFiles,omitempty"`
}

// addContext sets what a check states besides the size: test churn, and the
// changed files whose syntax errors, on either side, make their metrics
// unreliable (a path that exists only in the base is named on its side).
func (s *ChangeSize) addContext(cs *change.Set, base, target *index.Snapshot) {
	for _, f := range cs.Files {
		if f.Class == model.ClassTest {
			s.ChangedTestFiles++
			s.ChangedTestLines += f.Added + f.Deleted
		}
		if f.Class != model.ClassSource && f.Class != model.ClassTest {
			continue
		}
		if syntaxErrors(target, f.Path) {
			s.SyntaxErrorFiles = append(s.SyntaxErrorFiles, f.Path)
		}
		if old := cmp.Or(f.OldPath, f.Path); syntaxErrors(base, old) {
			s.BaseSyntaxErrorFiles = append(s.BaseSyntaxErrorFiles, old)
		}
	}
	sort.Strings(s.SyntaxErrorFiles)
	sort.Strings(s.BaseSyntaxErrorFiles)
}

func syntaxErrors(snap *index.Snapshot, path string) bool {
	f := snap.Files[path]
	return f != nil && f.Parsed != nil && len(f.Parsed.ParseErrors) > 0
}

// contextText is the test churn, for the line that states the change.
func (s ChangeSize) contextText() string {
	if s.ChangedTestFiles == 0 {
		return ""
	}
	return fmt.Sprintf("; tests: %d file(s), %d changed lines (context, not evidence of correctness)", s.ChangedTestFiles, s.ChangedTestLines)
}

// SizeRows writes the size of a change, with its test churn, and the
// changed files with syntax errors as rows of a Markdown table.
func (s ChangeSize) SizeRows(w io.Writer) {
	fmt.Fprintf(w, "| Change size | %d changed supported source lines in %d files%s |\n", s.ChangedSupportedLines, s.ChangedSupportedFiles, s.contextText())
	if t := s.syntaxErrorText(); t != "" {
		fmt.Fprintf(w, "| Not reliably measured | %s |\n", t)
	}
}

// syntaxErrorText names the changed files with syntax errors, on each side,
// or "".
func (s ChangeSize) syntaxErrorText() string {
	var parts []string
	if len(s.SyntaxErrorFiles) > 0 {
		parts = append(parts, strings.Join(s.SyntaxErrorFiles, ", ")+": syntax errors; their metrics come from error recovery and may be wrong")
	}
	if len(s.BaseSyntaxErrorFiles) > 0 {
		parts = append(parts, strings.Join(s.BaseSyntaxErrorFiles, ", ")+" in the base: syntax errors; the before measurements come from error recovery and may be wrong")
	}
	return strings.Join(parts, "; ")
}

// Step is one first-parent step's ledger.
type Step struct {
	Index     int              `json:"index"`
	Parent    string           `json:"parent"`
	Commit    string           `json:"commit"`
	Subject   string           `json:"subject"`
	Size      ChangeSize       `json:"size"`
	Ledger    Ledger           `json:"ledger"`
	Languages []LanguageLedger `json:"languages"`
	Rate      *Debt            `json:"debtPerChangedKLOC"`
	Failed    []string         `json:"gatesFailed"`
}

// StepCheck verifies telescoping.
type StepCheck struct {
	ChainStartsAtBase bool    `json:"chainStartsAtBase"`
	SumOfStepDebt     float64 `json:"sumOfStepDebtDelta"`
	NetDebt           float64 `json:"netDebtDelta"`
	Telescopes        bool    `json:"telescopes"`
}

// DeltaReport compares two revisions.
type DeltaReport struct {
	Header
	Base          report.Revision  `json:"base"`
	Target        report.Revision  `json:"target"`
	CoverageAfter Coverage         `json:"coverageAfter"`
	Size          ChangeSize       `json:"size"`
	Before        Unit             `json:"before"`
	After         Unit             `json:"after"`
	Ledger        Ledger           `json:"ledger"`
	Languages     []LanguageLedger `json:"languages"`
	Rate          *Debt            `json:"debtPerChangedKLOC"`
	Changed       ChangedCallables `json:"changedCallables"`
	Gates         []Gate           `json:"gates"`
	Modules       []ModuleDelta    `json:"modules"`
	Steps         []Step           `json:"steps,omitempty"`
	StepCheck     *StepCheck       `json:"stepCheck,omitempty"`
}

func notes() []string {
	return []string{
		"experimental scoring/v2: separate from and not comparable to scoring/v1 −2..+2 scores",
		"debt points = complexity (Σ max(0, cognitive − H): debt exactly when a callable is a hotspot; cognitive complexity charges nesting, so there is no separate nesting debt) + parameters (Σ max(0, parameters − P) × weight, the receiver not counted) + length (Σ max(0, lines − L) ÷ 10 × weight) + duplication (structural-clone redundant tokens ÷ tokens-per-point) + architecture (configured-rule-violating edges and units in cycles × weights)",
		"debt is additive across modules and telescopes across commits (Δ = after − before of one snapshot function); telescoping is mathematical consistency under a fixed model and config, not empirical calibration",
		"debt is an uncalibrated, size-sensitive structural proxy: deleting features or code, or reshaping syntax (e.g. splitting functions below the thresholds), can lower it without improving engineering; do not optimise it alone — keep the component and raw evidence, behaviour/test, coverage and scope checks",
		"debt per kLOC is a size-normalised view for comparing modules or codebases; it can be diluted by adding simple code and is never a target on its own",
		"weights are uncalibrated defaults; debt is a structural index, not a measure of correctness, design quality or behaviour",
		"only languages with adapters are measured; see coverage — unsupported source is not scored and not neutral",
		"architecture debt reflects only the configured import-level rules; rules the configuration cannot express are not measured",
		"complexity growth below the hotspot threshold carries no debt; it is reported in the cognitive ledger of the changed callables and checked by the existing-callable complexity gate",
		"cyclomatic complexity, decision points and max nesting are reported as measurements; they feed no debt, gate or hotspot",
		"parameter and length debt are companions to complexity: a split into a helper that needs many of its caller's locals, or a long one, owes them, so only extraction with a narrow interface lowers debt; bundling parameters into a struct or object evades the parameter count",
		"gates are advisory checks, not merge decisions",
	}
}

func header(schema, repo, cfgHash string, a *Analysis) Header {
	return Header{Schema: schema, Scoring: Version, Tool: report.Tool{Name: "codeeval", Version: report.ToolVersion},
		ConfigHash: cfgHash, Repository: repo, Weights: a.Weights, Thresholds: a.Thresholds, Notes: notes(), DebtOff: a.Off}
}

func roundUnit(u Unit) Unit {
	u.Debt = u.Debt.rounded()
	u.Components.RedundantTokens = r2(u.Components.RedundantTokens)
	return u
}

// NewSnapshotReport builds the absolute report. top limits the callable and
// clone lists (0 = all).
func NewSnapshotReport(repo, cfgHash string, rev report.Revision, a *Analysis, top int) *SnapshotReport {
	r := &SnapshotReport{Header: header(SnapshotSchema, repo, cfgHash, a), Revision: rev, Coverage: a.Coverage,
		Codebase: roundUnit(a.Codebase), Violations: a.Violations, Cycles: a.Cycles}
	if r.Violations == nil {
		r.Violations = []Violation{}
	}
	if r.Cycles == nil {
		r.Cycles = [][]string{}
	}
	for _, m := range a.Modules {
		r.Modules = append(r.Modules, roundUnit(m))
	}
	for _, l := range a.Languages {
		r.Languages = append(r.Languages, roundUnit(l))
	}
	r.Callables = limit(a.Callables, top)
	r.Clones = limit(a.Clones, top)
	return r
}

func limit[T any](s []T, n int) []T {
	if s == nil {
		return []T{}
	}
	if n > 0 && len(s) > n {
		return s[:n]
	}
	return s
}

func ledger(before, after Unit) Ledger {
	l := Ledger{Components: after.Components.Sub(before.Components), Debt: after.Debt.Sub(before.Debt).rounded()}
	l.Components.RedundantTokens = r2(l.Components.RedundantTokens)
	if before.DebtPerKLOC != nil && after.DebtPerKLOC != nil {
		l.DebtPerKLOC = fp(r2(*after.DebtPerKLOC - *before.DebtPerKLOC))
	}
	return l
}

func size(cs *change.Set) ChangeSize {
	s := ChangeSize{UnsupportedChangedFiles: map[string]int{}}
	for _, f := range cs.Files {
		if f.Class != model.ClassSource || f.Language == "" {
			continue
		}
		s.ChangedSourceFiles++
		if f.Supported {
			s.ChangedSupportedFiles++
			s.ChangedSupportedLines += f.Added + f.Deleted
		} else {
			s.UnsupportedChangedFiles[f.Language]++
		}
	}
	return s
}

func rate(d Debt, s ChangeSize) *Debt {
	if s.ChangedSupportedLines == 0 {
		return nil
	}
	r := d.Scale(1000 / float64(s.ChangedSupportedLines)).rounded()
	return &r
}

func isSource(snap *index.Snapshot, s *model.Symbol) bool {
	f := snap.Files[s.File]
	return s.Callable() && f != nil && f.Class == model.ClassSource && f.Supported()
}

func changed(base, target *index.Snapshot, cs *change.Set) ChangedCallables {
	var c ChangedCallables
	for _, sc := range cs.Symbols {
		b := sc.Base != nil && isSource(base, sc.Base)
		t := sc.Target != nil && isSource(target, sc.Target)
		switch {
		case b && t && sc.Status != change.SymFormatting:
			c.Modified++
			c.ModifiedCognitive[0] += sc.Base.Metrics.Cognitive
			c.ModifiedCognitive[1] += sc.Target.Metrics.Cognitive
		case t && !b:
			c.Added++
			c.AddedCognitive += sc.Target.Metrics.Cognitive
		case b && !t:
			c.Deleted++
			c.DeletedCognitive += sc.Base.Metrics.Cognitive
		}
	}
	c.NetCognitive = c.ModifiedCognitive[1] - c.ModifiedCognitive[0] + c.AddedCognitive - c.DeletedCognitive
	return c
}

func gates(l Ledger, c ChangedCallables) []Gate {
	g := func(name string, ok bool, detail string) Gate { return Gate{name, ok, detail} }
	return []Gate{
		g("no_new_exact_duplicates", l.Components.ExactRedundant <= 0, itoa(l.Components.ExactRedundant)+" exact redundant callables"),
		g("no_new_structural_duplicates", l.Components.StructRedundant <= 0, itoa(l.Components.StructRedundant)+" structural redundant callables"),
		g("no_new_rule_violations", l.Components.RuleViolations <= 0, itoa(l.Components.RuleViolations)+" rule-violating edges"),
		g("no_new_cycles", l.Components.CycleUnits <= 0, itoa(l.Components.CycleUnits)+" units in cycles"),
		g("no_complexity_growth_in_existing_callables", c.ModifiedCognitive[1] <= c.ModifiedCognitive[0],
			itoa(c.ModifiedCognitive[1]-c.ModifiedCognitive[0])+" cognitive complexity in modified pre-existing callables"),
		g("no_hotspot_excess_growth", l.Components.CognitiveExcess <= 0, itoa(l.Components.CognitiveExcess)+" cognitive excess"),
	}
}

func itoa(v int) string {
	s := ""
	if v > 0 {
		s = "+"
	}
	return s + fmtInt(v)
}

func fmtInt(v int) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var b []byte
	for v > 0 {
		b = append([]byte{byte('0' + v%10)}, b...)
		v /= 10
	}
	if neg {
		b = append([]byte{'-'}, b...)
	}
	return string(b)
}

func moduleDeltas(before, after *Analysis) []ModuleDelta {
	type key struct{ lang, id string }
	bm, am := map[key]Unit{}, map[key]Unit{}
	for _, u := range before.Modules {
		bm[key{u.Language, u.ID}] = u
	}
	for _, u := range after.Modules {
		am[key{u.Language, u.ID}] = u
	}
	seen := map[key]bool{}
	var out []ModuleDelta
	add := func(k key) {
		if seen[k] {
			return
		}
		seen[k] = true
		b, a := bm[k], am[k]
		d := a.Debt.Sub(b.Debt).rounded()
		if d == (Debt{}) {
			return
		}
		out = append(out, ModuleDelta{ID: k.id, Language: k.lang, DebtBefore: r2(b.Debt.Total), DebtAfter: r2(a.Debt.Total), DebtDelta: d})
	}
	for k := range bm {
		add(k)
	}
	for k := range am {
		add(k)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].DebtDelta.Total != out[j].DebtDelta.Total {
			return out[i].DebtDelta.Total > out[j].DebtDelta.Total
		}
		if out[i].Language != out[j].Language {
			return out[i].Language < out[j].Language
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// NewDeltaReport builds the comparison report.
func NewDeltaReport(repo, cfgHash string, baseRev, targetRev report.Revision, base, target *index.Snapshot, before, after *Analysis, cs *change.Set) *DeltaReport {
	r := &DeltaReport{Header: header(DeltaSchema, repo, cfgHash, after), Base: baseRev, Target: targetRev, CoverageAfter: after.Coverage,
		Size: size(cs), Before: roundUnit(before.Codebase), After: roundUnit(after.Codebase)}
	r.Ledger = ledger(before.Codebase, after.Codebase)
	r.Languages = languageLedgers(before, after)
	r.Rate = rate(after.Codebase.Debt.Sub(before.Codebase.Debt), r.Size)
	r.Changed = changed(base, target, cs)
	r.Gates = gates(r.Ledger, r.Changed)
	r.Modules = moduleDeltas(before, after)
	if r.Modules == nil {
		r.Modules = []ModuleDelta{}
	}
	return r
}

// NewStep builds one step's ledger.
func NewStep(i int, parent, commit, subject string, base, target *index.Snapshot, before, after *Analysis, cs *change.Set) Step {
	s := Step{Index: i, Parent: parent, Commit: commit, Subject: subject, Size: size(cs), Ledger: ledger(before.Codebase, after.Codebase), Languages: languageLedgers(before, after)}
	s.Rate = rate(after.Codebase.Debt.Sub(before.Codebase.Debt), s.Size)
	s.Failed = []string{}
	for _, g := range gates(s.Ledger, changed(base, target, cs)) {
		if !g.Passed {
			s.Failed = append(s.Failed, g.Name)
		}
	}
	return s
}

// CheckSteps verifies that step debt deltas sum to the net delta.
func CheckSteps(r *DeltaReport, startsAtBase bool) {
	sum := 0.0
	for _, s := range r.Steps {
		sum += s.Ledger.Debt.Total
	}
	r.StepCheck = &StepCheck{ChainStartsAtBase: startsAtBase, SumOfStepDebt: r2(sum), NetDebt: r.Ledger.Debt.Total,
		Telescopes: math.Abs(sum-r.Ledger.Debt.Total) <= 0.005*float64(len(r.Steps)+1)+1e-9}
}
