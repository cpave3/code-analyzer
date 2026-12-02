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
// group, on its first symbol (a type counts as much as a function), naming
// the rest.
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
// behaviour and it has a symbol to name.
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
		c := r.anchor(r.in.Target, s)
		if c == nil {
			continue
		}
		if f.c == nil {
			f.c = c
			continue
		}
		f.members = append(f.members, c)
		f.related = append(f.related, Place{File: s.File, Symbol: s.DisplayName(), StartLine: s.StartLine, EndLine: s.EndLine})
		f.scope = append(f.scope, s.File) // asked about where any of the group is
	}
	if f.c == nil {
		return found{}, false
	}
	f.detail = fmt.Sprintf("only reformatted, renamed or moved code in %s (%d symbol(s)), not within two dependency hops of the change's main units (%s)",
		strings.Join(g, ", "), len(syms), strings.Join(main, ", "))
	f.caveat = "locality is the import graph only: runtime wiring, configuration and tests are invisible to it"
	return f, true
}

// churnUnits are the units the change touched in source files: those of
// its changed symbols and those of its changed files. A unit changed
// behaviour when a symbol in it did, or when one of its changed files has no
// churn symbol (the change is elsewhere: imports, package-level code) or
// changed its imports.
func churnUnits(cs *change.Set, base, target *index.Snapshot) map[string]*churnUnit {
	units := map[string]*churnUnit{}
	churned := map[string]bool{} // target files with a churn symbol
	for _, sc := range cs.Symbols {
		snap := target
		if sc.Target == nil {
			snap = base
		}
		u := unitOf(units, snap, sc.Primary().File)
		if u == nil {
			continue
		}
		switch sc.Status {
		case change.SymFormatting, change.SymMoved, change.SymRenamed:
			u.churn = append(u.churn, sc.Target)
			churned[sc.Target.File] = true
		default:
			u.behavioural = true
		}
	}
	for _, fc := range cs.Files {
		old := cmp.Or(fc.OldPath, fc.Path)
		u := unitOf(units, target, fc.Path)
		if u == nil {
			u = unitOf(units, base, old)
		}
		if u != nil && (!churned[fc.Path] || !sameImports(base.Files[old], target.Files[fc.Path])) {
			u.behavioural = true
		}
	}
	return units
}

// unitOf is the unit of a supported source file, added to units (nil for
// any other file).
func unitOf(units map[string]*churnUnit, snap *index.Snapshot, path string) *churnUnit {
	f := snap.Files[path]
	if f == nil || f.Class != model.ClassSource || !f.Supported() {
		return nil
	}
	name := f.Adapter.PackageOf(path)
	if units[name] == nil {
		units[name] = &churnUnit{lang: f.Language}
	}
	return units[name]
}

// sameImports: both sides exist and import the same paths under the same
// names.
func sameImports(a, b *index.File) bool {
	if a == nil || b == nil || a.Parsed == nil || b.Parsed == nil {
		return false
	}
	key := func(f *index.File) []string {
		var out []string
		for _, im := range f.Parsed.Imports {
			out = append(out, im.Name+" "+im.Path)
		}
		slices.Sort(out)
		return out
	}
	return slices.Equal(key(a), key(b))
}

// localGroups joins units of one language within two hops of each other in
// the union of the base and target dependency graphs: the group with the
// most units that changed behaviour first, then the largest.
func localGroups(units map[string]*churnUnit, base, target *index.Snapshot) [][]string {
	adj := undirected(base, target)
	groups := joined(slices.Sorted(maps.Keys(units)), func(a, b string) bool {
		return units[a].lang == units[b].lang && adj.near(a, b)
	})
	slices.SortFunc(groups, func(a, b []string) int { return cmp.Or(cmp.Compare(len(b), len(a)), strings.Compare(a[0], b[0])) })
	behavioural := func(g []string) int {
		return len(slices.DeleteFunc(slices.Clone(g), func(u string) bool { return !units[u].behavioural }))
	}
	slices.SortStableFunc(groups, func(a, b []string) int { return cmp.Compare(behavioural(b), behavioural(a)) })
	return groups
}

// adjacency is an undirected dependency graph between units.
type adjacency map[string]map[string]bool

// undirected is the union of the snapshots' dependency graphs, every edge
// in both directions.
func undirected(snaps ...*index.Snapshot) adjacency {
	adj := adjacency{}
	for _, snap := range snaps {
		for _, g := range snap.Graphs {
			for from, tos := range g.Edges {
				for to := range tos {
					adj.link(from, to)
					adj.link(to, from)
				}
			}
		}
	}
	return adj
}

func (adj adjacency) link(a, b string) {
	if adj[a] == nil {
		adj[a] = map[string]bool{}
	}
	adj[a][b] = true
}

// near: b is one or two hops from a.
func (adj adjacency) near(a, b string) bool {
	return adj[a][b] || slices.ContainsFunc(slices.Sorted(maps.Keys(adj[a])), func(m string) bool { return adj[m][b] })
}

// joined partitions names into the groups that related links, transitively
// (union-find), each group in the order of names.
func joined(names []string, related func(a, b string) bool) [][]string {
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
			if ra, rb := find(a), find(b); ra != rb && related(a, b) {
				parent[max(ra, rb)] = min(ra, rb)
			}
		}
	}
	by := map[string][]string{}
	for _, u := range names {
		by[find(u)] = append(by[find(u)], u)
	}
	return slices.Collect(maps.Values(by))
}
