package judgement

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/cameron/code-evaluator/internal/change"
	"github.com/cameron/code-evaluator/internal/config"
	"github.com/cameron/code-evaluator/internal/index"
	"github.com/cameron/code-evaluator/internal/model"
)

// churnUnit is a unit (package, module) the change touched: its language,
// whether any change in it does something, and the symbols only
// reformatted, renamed or moved there.
type churnUnit struct {
	lang        string
	behavioural bool
	churn       []*model.Symbol
}

// unrelatedChurn finds formatting-, rename- or move-only changes in units
// that are not within two dependency hops of the change's main group of
// units (the group with the most units that changed behaviour): edits a
// reviewer has to read that do nothing for the change. One item per such
// group, on its first callable, naming the rest.
func unrelatedChurn(r *run, _ config.Judgement) []found {
	units := churnUnits(r.in.Change, r.in.Base, r.in.Target)
	groups := localGroups(units, r.in.Base, r.in.Target)
	if len(groups) < 2 {
		return nil
	}
	var out []found
	for _, g := range groups[1:] {
		if f, ok := r.churnItem(g, units, groups[0]); ok {
			out = append(out, f)
		}
	}
	return out
}

// churnItem is the question about one group, when nothing in it changed
// behaviour and it has a callable to name.
func (r *run) churnItem(g []string, units map[string]*churnUnit, main []string) (found, bool) {
	var syms []*model.Symbol
	for _, u := range g {
		if units[u].behavioural {
			return found{}, false
		}
		syms = append(syms, units[u].churn...)
	}
	var f found
	for _, s := range syms {
		c := r.callable(r.in.Target, s)
		if c == nil {
			continue
		}
		if f.c == nil {
			f.c = c
			continue
		}
		f.members = append(f.members, c)
		f.related = append(f.related, Place{File: s.File, Symbol: s.DisplayName(), StartLine: s.StartLine, EndLine: s.EndLine})
	}
	if f.c == nil {
		return found{}, false
	}
	f.detail = fmt.Sprintf("only reformatted, renamed or moved code in %s (%d symbol(s)), not within two dependency hops of the change's main units (%s)",
		strings.Join(g, ", "), len(syms), strings.Join(main, ", "))
	f.caveat = "locality is the import graph only: runtime wiring, configuration and tests are invisible to it"
	return f, true
}

// churnUnits are the units the change touched in source files.
func churnUnits(cs *change.Set, base, target *index.Snapshot) map[string]*churnUnit {
	units := map[string]*churnUnit{}
	for _, sc := range cs.Symbols {
		p, snap := sc.Primary(), target
		if sc.Target == nil {
			snap = base
		}
		f := snap.Files[p.File]
		if f == nil || f.Class != model.ClassSource || !f.Supported() {
			continue
		}
		u := f.Adapter.PackageOf(p.File)
		if units[u] == nil {
			units[u] = &churnUnit{lang: f.Language}
		}
		switch sc.Status {
		case change.SymFormatting, change.SymMoved, change.SymRenamed:
			units[u].churn = append(units[u].churn, sc.Target)
		default:
			units[u].behavioural = true
		}
	}
	return units
}

// localGroups joins units of one language within two hops of each other in
// the union of the base and target dependency graphs, largest group first,
// then the group with the most units that changed behaviour first.
func localGroups(units map[string]*churnUnit, base, target *index.Snapshot) [][]string {
	adj := map[string]map[string]bool{}
	link := func(a, b string) {
		if adj[a] == nil {
			adj[a] = map[string]bool{}
		}
		adj[a][b] = true
	}
	for _, snap := range []*index.Snapshot{base, target} {
		for _, g := range snap.Graphs {
			for from, tos := range g.Edges {
				for to := range tos {
					link(from, to)
					link(to, from)
				}
			}
		}
	}
	near := func(a, b string) bool {
		return adj[a][b] || slices.ContainsFunc(slices.Sorted(maps.Keys(adj[a])), func(m string) bool { return adj[m][b] })
	}
	names := slices.Sorted(maps.Keys(units))
	parent := map[string]string{}
	var find func(string) string
	find = func(x string) string {
		if p, ok := parent[x]; ok && p != x {
			parent[x] = find(p)
			return parent[x]
		}
		return x
	}
	for i, a := range names {
		for _, b := range names[i+1:] {
			if ra, rb := find(a), find(b); ra != rb && units[a].lang == units[b].lang && near(a, b) {
				parent[max(ra, rb)] = min(ra, rb)
			}
		}
	}
	by := map[string][]string{}
	for _, u := range names {
		by[find(u)] = append(by[find(u)], u)
	}
	groups := slices.Collect(maps.Values(by))
	slices.SortFunc(groups, func(a, b []string) int { return cmp.Or(cmp.Compare(len(b), len(a)), strings.Compare(a[0], b[0])) })
	behavioural := func(g []string) int {
		return len(slices.DeleteFunc(slices.Clone(g), func(u string) bool { return !units[u].behavioural }))
	}
	slices.SortStableFunc(groups, func(a, b []string) int { return cmp.Compare(behavioural(b), behavioural(a)) })
	return groups
}
