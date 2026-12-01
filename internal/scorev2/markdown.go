package scorev2

import (
	"fmt"
	"io"
	"strings"
)

func f2(v float64) string { return fmt.Sprintf("%.2f", v) }

func sf(v float64) string { return fmt.Sprintf("%+.2f", v) }

func si(v int) string { return fmt.Sprintf("%+d", v) }

func opt(p *float64) string {
	if p == nil {
		return "n/a"
	}
	return f2(*p)
}

func optSigned(p *float64) string {
	if p == nil {
		return "n/a"
	}
	return sf(*p)
}

func short(s string) string {
	if len(s) > 12 {
		return s[:12]
	}
	return s
}

func esc(s string) string { return strings.ReplaceAll(s, "|", `\|`) }

func writeHeader(w io.Writer, h Header) {
	fmt.Fprintf(w, "- **Scoring:** `%s` (experimental) · config `%s` · tool %s\n", h.Scoring, h.ConfigHash, h.Tool.Version)
	fmt.Fprintf(w, "- **Weights (uncalibrated):** cognitive excess ×%g, (parameters − limit)² ×%g per callable, %g per 10 lines of excess length, %g redundant tokens = 1 point, rule-violating edge ×%g, unit in cycle ×%g\n",
		h.Weights.CognitiveExcess, h.Weights.ParameterExcess, h.Weights.LengthPer10Lines, h.Weights.TokensPerPoint, h.Weights.RuleViolation, h.Weights.CycleUnit)
	fmt.Fprintf(w, "- **Thresholds:** hotspot above cognitive %d, at most %d parameters and %d lines per callable, clone min tokens %d\n",
		h.Thresholds.HotspotCognitive, h.Thresholds.MaxParameters, h.Thresholds.MaxLines, h.Thresholds.MinTokens)
	writeConfig(w, h)
	fmt.Fprintln(w)
}

// writeConfig lists the configuration files used and the debt components
// they turned off, if any.
func writeConfig(w io.Writer, h Header) {
	if n := h.DebtOffNote(); n != "" {
		fmt.Fprintf(w, "- %s\n", n)
	}
	fmt.Fprint(w, h.Config.Markdown("- ", "\n"))
}

// DebtOffNote names the debt components the configuration turned off (""
// when none is).
func (h Header) DebtOffNote() string {
	if len(h.DebtOff) == 0 {
		return ""
	}
	return "**Debt components off:** " + strings.Join(h.DebtOff, ", ") + " (configuration): not measured, in no total, delta or factor"
}

func writeCoverage(w io.Writer, c Coverage) {
	fmt.Fprintf(w, "**Coverage:** %d of %d production source files measured (%.1f%% of source bytes)", c.SupportedSourceFiles, c.SourceFiles, 100*c.SupportedByteShare)
	var un []string
	for _, l := range c.Languages {
		if !l.Supported {
			un = append(un, fmt.Sprintf("%s %d", l.Language, l.Files))
		}
	}
	if len(un) > 0 {
		fmt.Fprintf(w, "; not measured: %s", strings.Join(un, ", "))
	}
	if c.ParseErrorFiles > 0 {
		fmt.Fprintf(w, "; %d file(s) with parse errors", c.ParseErrorFiles)
	}
	fmt.Fprint(w, "\n\n")
}

func writeNotes(w io.Writer, h Header) {
	fmt.Fprint(w, "## Notes\n\n")
	for _, n := range h.Notes {
		fmt.Fprintf(w, "- %s\n", n)
	}
}

// WriteSnapshotMarkdown renders the absolute report. modules limits the
// module table (0 = all).
func WriteSnapshotMarkdown(w io.Writer, r *SnapshotReport, modules int) {
	fmt.Fprintf(w, "# CodeEval v2 snapshot: %s @ `%s`\n\n", r.Repository, short(r.Revision.Commit))
	fmt.Fprintf(w, "- **Revision:** `%s` tree `%s` %s\n", r.Revision.Commit, short(r.Revision.Tree), r.Revision.CommitTime)
	writeHeader(w, r.Header)
	writeCoverage(w, r.Coverage)
	c, d := r.Codebase.Components, r.Codebase.Debt
	fmt.Fprint(w, "## Codebase\n\n")
	fmt.Fprintf(w, "| Debt | Debt / kLOC | Source lines | Callables |\n|---:|---:|---:|---:|\n| **%s** | %s | %d | %d |\n\n",
		f2(d.Total), opt(r.Codebase.DebtPerKLOC), c.SourceLines, c.Callables)
	fmt.Fprint(w, "| Component | Raw | Debt |\n|---|---|---:|\n")
	fmt.Fprintf(w, "| complexity | cognitive excess %d (hotspots %d; cognitive total %d; measured: cyclomatic total %d, decision points %d) | %s |\n", c.CognitiveExcess, c.Hotspots, c.CognitiveTotal, c.CyclomaticTotal, c.DecisionPoints, f2(d.Complexity))
	fmt.Fprintf(w, "| parameters | Σ (parameters − %d)²: %d | %s |\n", r.Thresholds.MaxParameters, c.ParameterExcess, f2(d.Parameters))
	fmt.Fprintf(w, "| length | lines above %d: %d | %s |\n", r.Thresholds.MaxLines, c.LengthExcess, f2(d.Length))
	fmt.Fprintf(w, "| duplication | redundant tokens %s (structural redundant %d, exact %d, cloned callables %d) | %s |\n", f2(c.RedundantTokens), c.StructRedundant, c.ExactRedundant, c.ClonedCallables, f2(d.Duplication))
	fmt.Fprintf(w, "| architecture | rule-violating edges %d, units in cycles %d (internal edges %d) | %s |\n\n", c.RuleViolations, c.CycleUnits, c.InternalEdges, f2(d.Architecture))

	if len(r.Languages) > 1 {
		heads, align := partHeads("")
		fmt.Fprintf(w, "## By language\n\n| Language | Debt | Debt/kLOC | Lines | Callables | Hotspots |%s\n|---|---:|---:|---:|---:|---:|%s\n", heads, align)
		for _, l := range r.Languages {
			fmt.Fprintf(w, "| %s | %s | %s | %d | %d | %d |%s\n", l.ID, f2(l.Debt.Total), opt(l.DebtPerKLOC), l.Components.SourceLines, l.Components.Callables, l.Components.Hotspots,
				partCells(l.Debt, f2))
		}
		fmt.Fprint(w, "\nComplexity is measured per language adapter; cognitive counts are not directly comparable across languages (see adapter capability notes).\n\n")
	}
	n := len(r.Modules)
	if modules > 0 && n > modules {
		n = modules
	}
	fmt.Fprintf(w, "## Modules (top %d of %d by debt)\n\n", n, len(r.Modules))
	heads, align := partHeads("")
	fmt.Fprintf(w, "| Module | Debt | Debt/kLOC | Lines |%s\n|---|---:|---:|---:|%s\n", heads, align)
	for _, m := range r.Modules[:n] {
		fmt.Fprintf(w, "| `%s` | %s | %s | %d |%s\n", esc(m.ID), f2(m.Debt.Total), opt(m.DebtPerKLOC), m.Components.SourceLines, partCells(m.Debt, f2))
	}
	fmt.Fprint(w, "\n## Largest callable debts\n\n| Callable | Location | cognitive | lines | debt |\n|---|---|---:|---:|---:|\n")
	for _, c := range r.Callables {
		fmt.Fprintf(w, "| `%s` | %s:%d-%d | %d | %d | %s |\n", esc(c.Name), esc(c.File), c.StartLine, c.EndLine, c.Cognitive, c.Lines, f2(c.Debt))
	}
	fmt.Fprint(w, "\n## Largest clone groups\n\n| Kind | Redundant tokens | Debt | Members |\n|---|---:|---:|---|\n")
	for _, g := range r.Clones {
		kind := "structural"
		if g.Exact {
			kind = "exact"
		}
		var ms []string
		for _, m := range g.Members {
			ms = append(ms, fmt.Sprintf("`%s` %s:%d", esc(m.Name), esc(m.File), m.StartLine))
		}
		fmt.Fprintf(w, "| %s | %s | %s | %s |\n", kind, f2(g.RedundantTokens), f2(g.Debt), strings.Join(ms, "; "))
	}
	if len(r.Violations) > 0 {
		fmt.Fprint(w, "\n## Rule-violating edges\n\n| Rule | Edge | Import |\n|---|---|---|\n")
		for _, v := range r.Violations {
			fmt.Fprintf(w, "| %s | `%s` → `%s` | %s:%d |\n", esc(v.Rule), v.From, v.To, esc(v.File), v.Line)
		}
	}
	if len(r.Cycles) > 0 {
		fmt.Fprint(w, "\n## Cycles\n\n")
		for _, c := range r.Cycles {
			fmt.Fprintf(w, "- %s\n", strings.Join(c, " ↔ "))
		}
	}
	fmt.Fprintln(w)
	writeNotes(w, r.Header)
}

// WriteDeltaMarkdown renders the comparison report.
func WriteDeltaMarkdown(w io.Writer, r *DeltaReport, modules int) {
	fmt.Fprintf(w, "# CodeEval v2 delta: %s `%s` → `%s`\n\n", r.Repository, short(r.Base.Commit), short(r.Target.Commit))
	fmt.Fprintf(w, "- **Base:** `%s` tree `%s` %s\n- **Target:** `%s` tree `%s` %s\n", r.Base.Commit, short(r.Base.Tree), r.Base.CommitTime, r.Target.Commit, short(r.Target.Tree), r.Target.CommitTime)
	writeHeader(w, r.Header)
	writeCoverage(w, r.CoverageAfter)
	fmt.Fprintf(w, "**Change size:** %d production source file(s), %d measured (%d changed lines)", r.Size.ChangedSourceFiles, r.Size.ChangedSupportedFiles, r.Size.ChangedSupportedLines)
	var un []string
	for l, n := range r.Size.UnsupportedChangedFiles {
		un = append(un, fmt.Sprintf("%s %d", l, n))
	}
	if len(un) > 0 {
		fmt.Fprintf(w, "; not measured: %s", strings.Join(sortStrings(un), ", "))
	}
	fmt.Fprint(w, "\n\n")

	b, a, l := r.Before, r.After, r.Ledger
	fmt.Fprint(w, "## Ledger (after − before; telescopes across commits)\n\n")
	fmt.Fprint(w, "| | Before | After | Δ | Δ per changed kLOC |\n|---|---:|---:|---:|---:|\n")
	for _, row := range debtRows {
		rate := "n/a"
		if r.Rate != nil {
			rate = sf(row.get(*r.Rate))
		}
		delta := sf(row.get(l.Debt))
		if row.bold {
			delta = "**" + delta + "**"
		}
		fmt.Fprintf(w, "| %s | %s | %s | %s | %s |\n", row.label, f2(row.get(b.Debt)), f2(row.get(a.Debt)), delta, rate)
	}
	fmt.Fprintf(w, "| debt / kLOC | %s | %s | %s | |\n\n", opt(b.DebtPerKLOC), opt(a.DebtPerKLOC), optSigned(l.DebtPerKLOC))

	if len(r.Languages) > 1 {
		heads, align := partHeads("Δ ")
		fmt.Fprintf(w, "| Language | Debt before → after | Δ total |%s\n|---|---|---:|%s\n", heads, align)
		for _, x := range r.Languages {
			fmt.Fprintf(w, "| %s | %s → %s | %s |%s\n", x.Language, f2(x.Before.Debt.Total), f2(x.After.Debt.Total), sf(x.Ledger.Debt.Total),
				partCells(x.Ledger.Debt, sf))
		}
		fmt.Fprintln(w)
	}
	bc, ac, lc := b.Components, a.Components, l.Components
	fmt.Fprint(w, "| Raw component | Before | After | Δ |\n|---|---:|---:|---:|\n")
	rows := []struct {
		n    string
		x, y int
	}{
		{"source lines", bc.SourceLines, ac.SourceLines}, {"callables", bc.Callables, ac.Callables},
		{"cognitive total", bc.CognitiveTotal, ac.CognitiveTotal}, {"hotspots", bc.Hotspots, ac.Hotspots},
		{"cognitive excess", bc.CognitiveExcess, ac.CognitiveExcess},
		{"parameter excess, squared", bc.ParameterExcess, ac.ParameterExcess}, {"length excess (lines)", bc.LengthExcess, ac.LengthExcess},
		{"decision points (measured)", bc.DecisionPoints, ac.DecisionPoints}, {"cyclomatic total (measured)", bc.CyclomaticTotal, ac.CyclomaticTotal},
		{"exact redundant callables", bc.ExactRedundant, ac.ExactRedundant},
		{"structural redundant callables", bc.StructRedundant, ac.StructRedundant}, {"rule-violating edges", bc.RuleViolations, ac.RuleViolations},
		{"units in cycles", bc.CycleUnits, ac.CycleUnits}, {"internal edges", bc.InternalEdges, ac.InternalEdges},
	}
	for _, row := range rows {
		fmt.Fprintf(w, "| %s | %d | %d | %s |\n", row.n, row.x, row.y, si(row.y-row.x))
	}
	fmt.Fprintf(w, "| redundant tokens | %s | %s | %s |\n\n", f2(bc.RedundantTokens), f2(ac.RedundantTokens), sf(lc.RedundantTokens))

	c := r.Changed
	fmt.Fprint(w, "## Changed callables: cognitive complexity\n\n")
	fmt.Fprintf(w, "- modified pre-existing: %d, cognitive %d → %d (%s)\n", c.Modified, c.ModifiedCognitive[0], c.ModifiedCognitive[1], si(c.ModifiedCognitive[1]-c.ModifiedCognitive[0]))
	fmt.Fprintf(w, "- added: %d (cognitive %d); deleted: %d (cognitive %d)\n", c.Added, c.AddedCognitive, c.Deleted, c.DeletedCognitive)
	fmt.Fprintf(w, "- **changed scope: cognitive %s** (a new function adds none of its own: what moved into it moved, what left left)\n\n", si(c.NetCognitive))

	fmt.Fprint(w, "## Advisory gates\n\n| Gate | Result | Detail |\n|---|---|---|\n")
	for _, g := range r.Gates {
		res := "pass"
		if !g.Passed {
			res = "**fail**"
		}
		fmt.Fprintf(w, "| %s | %s | %s |\n", g.Name, res, g.Detail)
	}
	n := len(r.Modules)
	if modules > 0 && n > modules {
		n = modules
	}
	label := "worst first"
	if modules > 0 && len(r.Modules) > modules {
		label = fmt.Sprintf("the %d worst and %d best", modules-modules/2, modules/2)
	}
	fmt.Fprintf(w, "\n## Module changes (%d changed; %s)\n\n", len(r.Modules), label)
	heads, align := partHeads("Δ ")
	fmt.Fprintf(w, "| Module | Debt before → after | Δ total |%s\n|---|---|---:|%s\n", heads, align)
	show := r.Modules[:n]
	if modules > 0 && len(r.Modules) > modules {
		// worst and best halves
		h := modules / 2
		show = append(append([]ModuleDelta{}, r.Modules[:modules-h]...), r.Modules[len(r.Modules)-h:]...)
	}
	for _, m := range show {
		fmt.Fprintf(w, "| `%s` | %s → %s | %s |%s\n", esc(m.ID), f2(m.DebtBefore), f2(m.DebtAfter), sf(m.DebtDelta.Total),
			partCells(m.DebtDelta, sf))
	}
	if len(r.Steps) > 0 {
		heads, align := partHeads("Δ ")
		fmt.Fprintf(w, "\n## First-parent steps\n\n| # | Commit | Subject (untrusted) | Changed lines | Δ debt |%s Gates failed |\n|---|---|---|---:|---:|%s---|\n", heads, align)
		for _, s := range r.Steps {
			fmt.Fprintf(w, "| %d | `%s` | %s | %d | %s |%s %s |\n", s.Index, short(s.Commit), esc(trunc(s.Subject, 70)), s.Size.ChangedSupportedLines,
				sf(s.Ledger.Debt.Total), partCells(s.Ledger.Debt, sf), strings.Join(s.Failed, ", "))
		}
		if sc := r.StepCheck; sc != nil {
			fmt.Fprintf(w, "\n**Telescoping check:** Σ step Δdebt %s vs net %s → %v (chain starts at base: %v)\n", sf(sc.SumOfStepDebt), sf(sc.NetDebt), sc.Telescopes, sc.ChainStartsAtBase)
		}
	}
	fmt.Fprintln(w)
	writeNotes(w, r.Header)
}

func trunc(s string, n int) string {
	if len([]rune(s)) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}

func sortStrings(s []string) []string {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
	return s
}

// debtRows are the ledger rows of the delta report, in order: the total,
// then each component.
var debtRows = func() []struct {
	label string
	bold  bool
	get   func(Debt) float64
} {
	rows := []struct {
		label string
		bold  bool
		get   func(Debt) float64
	}{{"**Total debt**", true, func(d Debt) float64 { return d.Total }}}
	for _, p := range debtParts {
		rows = append(rows, struct {
			label string
			bold  bool
			get   func(Debt) float64
		}{p.name + " debt", false, p.get})
	}
	return rows
}()
