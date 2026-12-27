// Package scorev2 is the debt model.
//
// v2 measures an absolute snapshot of a codebase (and of each module in it)
// as debt points from transparent components, then derives deltas as
// after − before. Because every component is a function of a single
// snapshot, deltas telescope: the per-step deltas along a first-parent chain
// sum exactly to the net delta. Debt is additive across modules: module debts
// sum to the codebase debt.
//
//   - complexity debt: cognitive complexity above the hotspot threshold, Σ max(0, cognitive − H)
//
// so a callable carries complexity debt exactly when it is a hotspot
// (cognitive > H), and growth below the threshold carries none. Cognitive
// complexity already charges nesting, so there is no separate nesting debt.
//   - parameter debt: parameters above the limit, Σ max(0, params − P) × weight
//   - length debt:    lines above the limit, Σ max(0, lines − L) ÷ 10 × weight
//
// The two companions make a careless split cost something: a helper that
// needs many of its caller's locals owes parameter debt, a long one length
// debt, so extraction lowers debt only when the new subroutine has a narrow
// interface.
//   - duplication debt: redundant tokens in structural clone groups / tokens-per-point
//   - architecture debt: configured rule-violating edges and units in cycles
//
// A component the configuration turns off (debt/<component>: "off") is not
// measured: its excess, clone groups or violations and cycles are left out of
// every unit, so it is absent from totals, modules, deltas and factors alike,
// and additivity and telescoping hold as before.
//
// Debt is the quantity to work on: adding simple code cannot dilute it, as
// it could a size-normalised score. Debt per kLOC is reported for comparing
// modules of different sizes. Weights are uncalibrated defaults and are
// recorded in every report.
package scorev2

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"

	"github.com/cameron/code-evaluator/internal/config"
	"github.com/cameron/code-evaluator/internal/index"
	"github.com/cameron/code-evaluator/internal/lang"
	"github.com/cameron/code-evaluator/internal/model"
)

// Versions and schemas.
const (
	Version        = "scoring/v2-experimental"
	SnapshotSchema = "codeeval.snapshot/v2"
	DeltaSchema    = "codeeval.delta/v2"
)

// Weights convert raw excess into debt points. They are uncalibrated defaults.
type Weights struct {
	CognitiveExcess  float64 `json:"cognitiveExcessPoint"`        // debt per cognitive point above the hotspot threshold
	ParameterExcess  float64 `json:"parameterExcessSquaredPoint"` // debt per unit of (parameters − limit)², per callable
	LengthPer10Lines float64 `json:"lengthExcessPer10Lines"`      // debt per 10 lines above the limit
	TokensPerPoint   float64 `json:"redundantTokensPerPoint"`     // redundant clone tokens per debt point
	RuleViolation    float64 `json:"ruleViolationEdge"`           // debt per configured-rule-violating edge
	CycleUnit        float64 `json:"cycleUnit"`                   // debt per unit inside a dependency cycle
}

// DefaultWeights returns the v2 defaults.
func DefaultWeights() Weights {
	return Weights{CognitiveExcess: 1, ParameterExcess: 1, LengthPer10Lines: 1, TokensPerPoint: 20, RuleViolation: 10, CycleUnit: 20}
}

// Thresholds copied from the configuration.
type Thresholds struct {
	HotspotCognitive int `json:"hotspotCognitive"`
	MaxParameters    int `json:"maxParameters"`
	MaxLines         int `json:"maxLines"`
	MinTokens        int `json:"minCloneTokens"`
}

// Components are raw, integer-or-token measurements of a unit.
type Components struct {
	SourceFiles     int     `json:"sourceFiles"`
	SourceLines     int     `json:"sourceLines"`
	Callables       int     `json:"callables"`
	CognitiveTotal  int     `json:"cognitiveTotal"`
	CyclomaticTotal int     `json:"cyclomaticTotal"` // measured, not judged
	DecisionPoints  int     `json:"decisionPoints"`  // measured, not judged
	Hotspots        int     `json:"hotspots"`        // callables with cognitive complexity above the threshold
	CognitiveExcess int     `json:"cognitiveExcess"`
	ParameterExcess int     `json:"parameterExcessSquared"`        // Σ (parameters − limit)² over callables above the limit
	LengthExcess    int     `json:"lengthExcess"`                  // lines above the limit, summed over callables
	ClonedCallables int     `json:"clonedCallables"`               // members of structural clone groups (size ≥ 2)
	ExactRedundant  int     `json:"exactRedundant,omitempty"`      // Σ(group size − 1), exact groups (codebase only)
	StructRedundant int     `json:"structuralRedundant,omitempty"` // Σ(group size − 1), structural groups (codebase only)
	RedundantTokens float64 `json:"redundantTokens"`
	RuleViolations  int     `json:"ruleViolations"`
	CycleUnits      int     `json:"cycleUnits"`
	InternalEdges   int     `json:"internalEdges"` // codebase: all edges; module: fan-out
}

// Sub returns c − o.
func (c Components) Sub(o Components) Components {
	return Components{
		SourceFiles: c.SourceFiles - o.SourceFiles, SourceLines: c.SourceLines - o.SourceLines,
		Callables: c.Callables - o.Callables, CognitiveTotal: c.CognitiveTotal - o.CognitiveTotal, CyclomaticTotal: c.CyclomaticTotal - o.CyclomaticTotal,
		DecisionPoints: c.DecisionPoints - o.DecisionPoints, Hotspots: c.Hotspots - o.Hotspots,
		CognitiveExcess: c.CognitiveExcess - o.CognitiveExcess, ParameterExcess: c.ParameterExcess - o.ParameterExcess, LengthExcess: c.LengthExcess - o.LengthExcess,
		ClonedCallables: c.ClonedCallables - o.ClonedCallables, ExactRedundant: c.ExactRedundant - o.ExactRedundant,
		StructRedundant: c.StructRedundant - o.StructRedundant, RedundantTokens: c.RedundantTokens - o.RedundantTokens,
		RuleViolations: c.RuleViolations - o.RuleViolations, CycleUnits: c.CycleUnits - o.CycleUnits,
		InternalEdges: c.InternalEdges - o.InternalEdges,
	}
}

func (c *Components) add(o Components) {
	c.SourceFiles += o.SourceFiles
	c.SourceLines += o.SourceLines
	c.Callables += o.Callables
	c.CognitiveTotal += o.CognitiveTotal
	c.CyclomaticTotal += o.CyclomaticTotal
	c.DecisionPoints += o.DecisionPoints
	c.Hotspots += o.Hotspots
	c.CognitiveExcess += o.CognitiveExcess
	c.ParameterExcess += o.ParameterExcess
	c.LengthExcess += o.LengthExcess
	c.ClonedCallables += o.ClonedCallables
	c.RedundantTokens += o.RedundantTokens
	c.RuleViolations += o.RuleViolations
	c.CycleUnits += o.CycleUnits
}

// Debt is debt points by component.
type Debt struct {
	Complexity   float64 `json:"complexity"`
	Parameters   float64 `json:"parameters"`
	Length       float64 `json:"length"`
	Duplication  float64 `json:"duplication"`
	Architecture float64 `json:"architecture"`
	Total        float64 `json:"total"`
}

// Sub returns d − o.
func (d Debt) Sub(o Debt) Debt { return d.each(o, func(a, b float64) float64 { return a - b }) }

// Scale returns d × f.
func (d Debt) Scale(f float64) Debt { return d.each(d, func(a, _ float64) float64 { return a * f }) }

func (d Debt) rounded() Debt { return d.each(d, func(a, _ float64) float64 { return r2(a) }) }

// Add returns d + o.
func (d Debt) Add(o Debt) Debt { return d.each(o, func(a, b float64) float64 { return a + b }) }

// Rounded is d with each component rounded to 2 decimals.
func (d Debt) Rounded() Debt { return d.rounded() }

// each applies op to each component of d and o.
func (d Debt) each(o Debt, op func(a, b float64) float64) Debt {
	return Debt{op(d.Complexity, o.Complexity), op(d.Parameters, o.Parameters), op(d.Length, o.Length), op(d.Duplication, o.Duplication),
		op(d.Architecture, o.Architecture), op(d.Total, o.Total)}
}

// debtPart is one component of debt.
type debtPart struct {
	name string
	get  func(Debt) float64
}

// debtParts are the components of debt, in report order.
var debtParts = []debtPart{
	{"complexity", func(d Debt) float64 { return d.Complexity }},
	{"parameters", func(d Debt) float64 { return d.Parameters }},
	{"length", func(d Debt) float64 { return d.Length }},
	{"duplication", func(d Debt) float64 { return d.Duplication }},
	{"architecture", func(d Debt) float64 { return d.Architecture }},
}

// PartsText lists debt by component, as "complexity 1.00, duplication 2.00"
// (signed: "+1.00").
func (d Debt) PartsText(signed bool) string {
	var out []string
	for _, p := range debtParts {
		v := fmt.Sprintf("%.2f", p.get(d))
		if signed {
			v = fmt.Sprintf("%+.2f", p.get(d))
		}
		out = append(out, p.name+" "+v)
	}
	return strings.Join(out, ", ")
}

// partCells are table cells, one per component, after a leading "|".
func partCells(d Debt, format func(float64) string) string {
	var b strings.Builder
	for _, p := range debtParts {
		b.WriteString(" " + format(p.get(d)) + " |")
	}
	return b.String()
}

// partHeads are table headings, one per component, and their alignment row.
func partHeads(prefix string) (heads, align string) {
	for _, p := range debtParts {
		heads += " " + prefix + p.name + " |"
		align += "---:|"
	}
	return heads, align
}

// DebtOf converts components into debt.
func DebtOf(c Components, w Weights) Debt {
	d := Debt{
		Complexity:   float64(c.CognitiveExcess) * w.CognitiveExcess,
		Parameters:   float64(c.ParameterExcess) * w.ParameterExcess,
		Length:       float64(c.LengthExcess) / 10 * w.LengthPer10Lines,
		Duplication:  c.RedundantTokens / w.TokensPerPoint,
		Architecture: float64(c.RuleViolations)*w.RuleViolation + float64(c.CycleUnits)*w.CycleUnit,
	}
	d.Total = d.Complexity + d.Parameters + d.Length + d.Duplication + d.Architecture
	return d
}

// Unit is a scored module or the whole codebase.
type Unit struct {
	ID          string     `json:"id"`
	Language    string     `json:"language,omitempty"`
	Components  Components `json:"components"`
	Debt        Debt       `json:"debt"`
	DebtPerKLOC *float64   `json:"debtPerKLOC"`
}

func finishUnit(u *Unit, w Weights) {
	u.Debt = DebtOf(u.Components, w)
	if u.Components.SourceLines > 0 {
		dens := u.Debt.Total / (float64(u.Components.SourceLines) / 1000)
		u.DebtPerKLOC = fp(r2(dens))
	}
}

// CallableDebt is one callable's debt and the measurements behind it.
type CallableDebt struct {
	Module         string  `json:"module"`
	File           string  `json:"file"`
	Name           string  `json:"name"`
	StartLine      int     `json:"startLine"`
	EndLine        int     `json:"endLine"`
	Cognitive      int     `json:"cognitive"`
	Params         int     `json:"params"`
	Cyclomatic     int     `json:"cyclomatic"` // measured, not judged
	Nesting        int     `json:"nesting"`    // measured, not judged
	Lines          int     `json:"lines"`
	Decisions      int     `json:"decisions"`
	Debt           float64 `json:"debt"` // the three below
	ComplexityDebt float64 `json:"complexityDebt"`
	ParameterDebt  float64 `json:"parameterDebt"`
	LengthDebt     float64 `json:"lengthDebt"`
	Language       string  `json:"language"`
	Key            string  `json:"-"`
}

// CloneMember is one member of a clone group.
type CloneMember struct {
	Module    string `json:"module"`
	File      string `json:"file"`
	Name      string `json:"name"`
	StartLine int    `json:"startLine"`
	EndLine   int    `json:"endLine"`
	Tokens    int    `json:"tokens"`
	Key       string `json:"-"`
}

// CloneGroup is a structural clone group with its debt.
type CloneGroup struct {
	Key             string        `json:"-"`
	Exact           bool          `json:"exact"`
	RedundantTokens float64       `json:"redundantTokens"`
	Debt            float64       `json:"debt"`
	Members         []CloneMember `json:"members"`
}

// Violation is a rule-violating edge.
type Violation struct {
	Language string `json:"language"`
	Rule     string `json:"rule"`
	From     string `json:"from"`
	To       string `json:"to"`
	File     string `json:"file"`
	Line     int    `json:"line"`
}

// LanguageCoverage counts production source per language.
type LanguageCoverage struct {
	Language  string `json:"language"`
	Supported bool   `json:"supported"`
	Files     int    `json:"files"`
	Bytes     int64  `json:"bytes"`
}

// Coverage says how much production source v2 could measure.
type Coverage struct {
	Languages            []LanguageCoverage `json:"languages"`
	SupportedSourceFiles int                `json:"supportedSourceFiles"`
	SourceFiles          int                `json:"sourceFiles"`
	SupportedByteShare   float64            `json:"supportedByteShare"` // 0–1
	ParseErrorFiles      int                `json:"parseErrorFiles"`
}

// Analysis is the full v2 measurement of one snapshot.
type Analysis struct {
	Weights    Weights
	Thresholds Thresholds
	// Off lists the debt components the configuration turned off.
	Off        []string
	Coverage   Coverage
	Codebase   Unit
	Languages  []Unit // per-language totals (sum of that language's modules)
	Modules    []Unit
	Callables  []CallableDebt // all callables with debt > 0, worst first
	Clones     []CloneGroup   // all structural groups, worst first
	Violations []Violation
	Cycles     [][]string

	newAbove int // fail-on structure: new callables above this cognitive complexity fail
	growth   int // fail-on structure: an existing hotspot fails when it grew by at least this
}

// callable adds one callable's measurements and debt to its module: it is a
// hotspot when its cognitive complexity is above the threshold, and owes
// the excess; it owes parameter and length debt above their limits.
func (a *Analysis) callable(u *Unit, s *model.Symbol, language string) {
	m, t, w := s.Metrics, a.Thresholds, a.Weights
	c := &u.Components
	c.Callables++
	c.CognitiveTotal += m.Cognitive
	c.CyclomaticTotal += m.Cyclomatic
	c.DecisionPoints += m.Decisions
	cog, params, lines := max0(m.Cognitive-t.HotspotCognitive), max0(m.Params-t.MaxParameters), max0(m.Lines-t.MaxLines)
	if cog > 0 {
		c.Hotspots++ // a measurement, kept when complexity debt is off
	}
	cog, params, lines = a.on(config.DebtComplexity, cog), a.on(config.DebtParameters, params), a.on(config.DebtLength, lines)
	c.CognitiveExcess += cog
	params *= params // quadratic: a helper that threads many locals costs more than a split saves
	c.ParameterExcess += params
	c.LengthExcess += lines
	cd := CallableDebt{Module: u.ID, File: s.File, Name: s.DisplayName(), StartLine: s.StartLine, EndLine: s.EndLine,
		Cognitive: m.Cognitive, Params: m.Params, Cyclomatic: m.Cyclomatic, Nesting: m.MaxNesting, Lines: m.Lines, Decisions: m.Decisions,
		ComplexityDebt: float64(cog) * w.CognitiveExcess, ParameterDebt: float64(params) * w.ParameterExcess,
		LengthDebt: float64(lines) / 10 * w.LengthPer10Lines, Language: language, Key: s.Key}
	if cd.Debt = cd.ComplexityDebt + cd.ParameterDebt + cd.LengthDebt; cd.Debt > 0 {
		a.Callables = append(a.Callables, cd)
	}
}

// on is excess, or 0 when the debt component is off.
func (a *Analysis) on(component string, excess int) int {
	if slices.Contains(a.Off, component) {
		return 0
	}
	return excess
}

// Analyze measures a snapshot.
func Analyze(snap *index.Snapshot, cfg *config.Config, w Weights) *Analysis {
	m := &measurer{snap: snap, cfg: cfg, units: map[string]*Unit{}, a: &Analysis{Weights: w, Thresholds: Thresholds{
		HotspotCognitive: cfg.Complexity.HotspotCognitive, MaxParameters: cfg.Complexity.MaxParameters,
		MaxLines: cfg.Complexity.MaxLines, MinTokens: cfg.Duplication.MinTokens}, newAbove: cfg.Complexity.NewAbove(), growth: cfg.Complexity.Growth()}}
	for _, c := range config.DebtComponents {
		if cfg.DebtOff(c) {
			m.a.Off = append(m.a.Off, c)
		}
	}
	m.coverage()
	m.callables()
	if !cfg.DebtOff(config.DebtDuplication) {
		m.duplication()
	}
	m.architecture()
	m.totals()
	return m.a
}

// measurer fills an Analysis from a snapshot, one component at a time. Each
// step adds what it measures to the module that owns it; totals sums them.
type measurer struct {
	snap  *index.Snapshot
	cfg   *config.Config
	a     *Analysis
	units map[string]*Unit // language and module ID → module
}

// unit is a language's module, made on first use.
func (m *measurer) unit(language, id string) *Unit {
	key := language + "\x00" + id
	u := m.units[key]
	if u == nil {
		u = &Unit{ID: id, Language: language}
		m.units[key] = u
	}
	return u
}

// module is the module that owns a file.
func (m *measurer) module(f *index.File) *Unit {
	return m.unit(f.Language, f.Adapter.PackageOf(f.Path))
}

// coverage counts production source by language, and the files and lines of
// each module that could be measured.
func (m *measurer) coverage() {
	cov := &m.a.Coverage
	byLang := map[string]*LanguageCoverage{}
	var supBytes, allBytes int64
	for _, p := range m.snap.Paths {
		f := m.snap.Files[p]
		if f.Class != model.ClassSource || f.Language == "" {
			continue
		}
		lc := byLang[f.Language]
		if lc == nil {
			lc = &LanguageCoverage{Language: f.Language}
			byLang[f.Language] = lc
		}
		lc.Files++
		lc.Bytes += f.Size
		cov.SourceFiles++
		allBytes += f.Size
		if !f.Supported() {
			continue
		}
		lc.Supported = true
		cov.SupportedSourceFiles++
		supBytes += f.Size
		if len(f.Parsed.ParseErrors) > 0 {
			cov.ParseErrorFiles++
		}
		u := m.module(f)
		u.Components.SourceFiles++
		u.Components.SourceLines += f.Parsed.Lines
	}
	for _, l := range sortedKeys(byLang) {
		cov.Languages = append(cov.Languages, *byLang[l])
	}
	if allBytes > 0 {
		cov.SupportedByteShare = r4(float64(supBytes) / float64(allBytes))
	}
}

// callables adds the complexity, parameter and length debt of every
// production callable, and orders those with debt worst first.
func (m *measurer) callables() {
	for _, s := range m.snap.Symbols {
		f := m.snap.Files[s.File]
		if s.Callable() && f != nil && f.Class == model.ClassSource && f.Supported() && lang.Has(f.Adapter, lang.CapComplexity) {
			m.a.callable(m.module(f), s, f.Language)
		}
	}
	slices.SortStableFunc(m.a.Callables, func(x, y CallableDebt) int {
		return cmp.Or(cmp.Compare(y.Debt, x.Debt), strings.Compare(x.File, y.File), cmp.Compare(x.StartLine, y.StartLine))
	})
}

// duplicable: duplication compares this callable. It is the same population
// as the v1 duplication analyzer's.
func (m *measurer) duplicable(s *model.Symbol) bool {
	f, dup := m.snap.Files[s.File], m.cfg.Duplication
	if !s.Callable() || s.Tokens < dup.MinTokens || s.InErrorRegion || f == nil || !f.Supported() || !lang.Has(f.Adapter, lang.CapFingerprints) {
		return false
	}
	return f.Class == model.ClassSource || dup.IncludeTests && f.Class == model.ClassTest
}

// duplication groups callables by fingerprint: exact groups are counted,
// structural groups of two or more are clone groups and owe debt.
func (m *measurer) duplication() {
	exact, structural := map[string][]*model.Symbol{}, map[string][]*model.Symbol{}
	for _, s := range m.snap.Symbols {
		if !m.duplicable(s) {
			continue
		}
		if s.ExactFP != "" {
			exact[s.Kind+":"+s.ExactFP] = append(exact[s.Kind+":"+s.ExactFP], s)
		}
		if s.StructFP != "" {
			structural[s.Kind+":"+s.StructFP] = append(structural[s.Kind+":"+s.StructFP], s)
		}
	}
	for _, g := range exact {
		m.a.Codebase.Components.ExactRedundant += len(g) - 1
	}
	for _, k := range sortedKeys(structural) {
		if g := structural[k]; len(g) > 1 {
			m.a.Clones = append(m.a.Clones, m.cloneGroup(k, g))
		}
	}
	sort.SliceStable(m.a.Clones, func(i, j int) bool { return m.a.Clones[i].RedundantTokens > m.a.Clones[j].RedundantTokens })
}

// cloneGroup is the structural clone group g: each member carries (n−1)/n of
// its tokens as redundant, added to its module.
func (m *measurer) cloneGroup(key string, g []*model.Symbol) CloneGroup {
	sort.Slice(g, func(i, j int) bool { return g[i].Key < g[j].Key })
	n := float64(len(g))
	m.a.Codebase.Components.StructRedundant += len(g) - 1
	cg := CloneGroup{Exact: true, Key: key}
	for _, s := range g {
		u := m.module(m.snap.Files[s.File])
		share := float64(s.Tokens) * (n - 1) / n
		u.Components.ClonedCallables++
		u.Components.RedundantTokens += share
		cg.RedundantTokens += share
		cg.Members = append(cg.Members, CloneMember{Module: u.ID, File: s.File, Name: s.DisplayName(), StartLine: s.StartLine, EndLine: s.EndLine, Tokens: s.Tokens, Key: s.Key})
		cg.Exact = cg.Exact && s.ExactFP == g[0].ExactFP
	}
	cg.Debt = r2(cg.RedundantTokens / m.a.Weights.TokensPerPoint)
	cg.RedundantTokens = r2(cg.RedundantTokens)
	return cg
}

// architecture adds each graph's internal edges, the edges that break a
// configured rule (to the importing unit) and the units inside cycles; with
// architecture debt off, only the edges.
func (m *measurer) architecture() {
	off := m.cfg.DebtOff(config.DebtArchitecture)
	for _, gid := range sortedKeys(m.snap.Graphs) {
		g := m.snap.Graphs[gid]
		for _, from := range sortedKeys(g.Edges) {
			m.edges(gid, from, g.Edges[from], off)
		}
		if off {
			continue
		}
		for _, comp := range sccs(g) {
			m.a.Cycles = append(m.a.Cycles, comp)
			for _, id := range comp {
				m.unit(gid, id).Components.CycleUnits++
			}
		}
	}
}

// edges adds the edges out of one unit of graph gid, and its rule
// violations unless architecture debt is off.
func (m *measurer) edges(gid, from string, to map[string][]model.Location, off bool) {
	tos := sortedKeys(to)
	u := m.unit(gid, from)
	u.Components.InternalEdges += len(tos)
	m.a.Codebase.Components.InternalEdges += len(tos)
	for _, t := range tos {
		if off {
			break
		}
		for _, r := range m.cfg.Architecture.Rules {
			if config.Match(r.From, from) && config.Match(r.To, t) {
				u.Components.RuleViolations++
				loc := to[t][0]
				m.a.Violations = append(m.a.Violations, Violation{Language: gid, Rule: r.Name, From: from, To: t, File: loc.File, Line: loc.Line})
			}
		}
	}
}

// totals sums the modules into the codebase and into each language
// (codebase-only fields were set by the steps), and orders modules worst
// first.
func (m *measurer) totals() {
	a, w := m.a, m.a.Weights
	a.Codebase.ID = "codebase"
	byLang := map[string]*Unit{}
	for _, k := range sortedKeys(m.units) {
		u := m.units[k]
		finishUnit(u, w)
		a.Codebase.Components.add(u.Components)
		a.Modules = append(a.Modules, *u)
		lu := byLang[u.Language]
		if lu == nil {
			lu = &Unit{ID: u.Language, Language: u.Language}
			byLang[u.Language] = lu
		}
		lu.Components.add(u.Components)
		lu.Components.InternalEdges += u.Components.InternalEdges
	}
	finishUnit(&a.Codebase, w)
	for _, l := range sortedKeys(byLang) {
		finishUnit(byLang[l], w)
		a.Languages = append(a.Languages, *byLang[l])
	}
	slices.SortStableFunc(a.Modules, func(x, y Unit) int {
		return cmp.Or(cmp.Compare(y.Debt.Total, x.Debt.Total), strings.Compare(x.ID, y.ID))
	})
}

// cycleEdges are the edges cycle detection follows, each unit's targets in
// order: every edge that is not nested (see lang.Graph.Nested).
func cycleEdges(g *lang.Graph) map[string][]string {
	adj := map[string][]string{}
	for f, m := range g.Edges {
		for t := range m {
			if !g.IsNested(f, t) {
				adj[f] = append(adj[f], t)
			}
		}
		sort.Strings(adj[f])
	}
	return adj
}

// sccs are the graph's cycles: its strongly connected components of more
// than one unit, over the edges that are not nested (see lang.Graph.Nested).
func sccs(g *lang.Graph) [][]string {
	var nodes []string
	for n := range g.Nodes {
		nodes = append(nodes, n)
	}
	sort.Strings(nodes)
	adj := cycleEdges(g)
	idx, low, on := map[string]int{}, map[string]int{}, map[string]bool{}
	var stack []string
	var out [][]string
	i := 0
	var strong func(v string)
	strong = func(v string) {
		idx[v], low[v] = i, i
		i++
		stack = append(stack, v)
		on[v] = true
		for _, w := range adj[v] {
			if _, ok := idx[w]; !ok {
				strong(w)
				low[v] = min(low[v], low[w])
			} else if on[w] {
				low[v] = min(low[v], idx[w])
			}
		}
		if low[v] == idx[v] {
			var comp []string
			for {
				w := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				on[w] = false
				comp = append(comp, w)
				if w == v {
					break
				}
			}
			if len(comp) > 1 {
				sort.Strings(comp)
				out = append(out, comp)
			}
		}
	}
	for _, n := range nodes {
		if _, ok := idx[n]; !ok {
			strong(n)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i][0] < out[j][0] })
	return out
}

func sortedKeys[T any](m map[string]T) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func max0(v int) int {
	if v < 0 {
		return 0
	}
	return v
}

func r2(v float64) float64  { return math.Round(v*100) / 100 }
func r4(v float64) float64  { return math.Round(v*10000) / 10000 }
func fp(v float64) *float64 { return &v }
