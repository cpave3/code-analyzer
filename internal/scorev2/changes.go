package scorev2

import (
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/cameron/code-evaluator/internal/change"
	"github.com/cameron/code-evaluator/internal/index"
	"github.com/cameron/code-evaluator/internal/lang"
	"github.com/cameron/code-evaluator/internal/model"
)

// APIChange is a change to a symbol exported from its package: what a
// reviewer checks the callers of. Information, never a failure.
type APIChange struct {
	Change   string   `json:"change"` // added | removed | renamed | signature
	Symbol   string   `json:"symbol"`
	From     string   `json:"from,omitempty"` // renamed: the old name
	Location Location `json:"location"`       // removed: in the base
	// ReferencingFiles counts other files that use the name, without type
	// resolution (unqualified in its package, package.Name elsewhere): in
	// the base for a removal, in the target for a signature change.
	ReferencingFiles int `json:"referencingFiles,omitempty"`
}

// DependencyChange is an internal dependency between units (packages,
// modules) a change added or removed. Information, never a failure: a
// feature legitimately adds dependencies; rule violations and cycles are
// factors of their own.
type DependencyChange struct {
	Change   string   `json:"change"` // added | removed
	Language string   `json:"language"`
	From     string   `json:"from"`
	To       string   `json:"to"`
	Location Location `json:"location"` // an import site, in the target (added) or the base (removed)
}

// apiChanges lists the exported symbols a change added, removed, renamed or
// changed the signature of, in scope.
func apiChanges(cs *change.Set, base, target *index.Snapshot, scope Scope) []APIChange {
	var out []APIChange
	add := func(c string, s *model.Symbol, snap *index.Snapshot, a APIChange) {
		f := snap.Files[s.File]
		if !scope.Match(s.File) || f == nil || f.Class != model.ClassSource || !f.Supported() {
			return
		}
		a.Change, a.Symbol = c, s.DisplayName()
		a.Location = Location{File: s.File, StartLine: s.StartLine, EndLine: s.EndLine, Symbol: s.DisplayName()}
		out = append(out, a)
	}
	for _, sc := range cs.Symbols {
		switch {
		case sc.Status == change.SymAdded && sc.Target.Exported:
			add("added", sc.Target, target, APIChange{})
		case sc.Status == change.SymDeleted && sc.Base.Exported:
			add("removed", sc.Base, base, APIChange{ReferencingFiles: referencingFiles(base, sc.Base)})
		case sc.Status == change.SymRenamed && (sc.Base.Exported || sc.Target.Exported):
			add("renamed", sc.Target, target, APIChange{From: sc.Base.DisplayName()})
		case sc.Status == change.SymModified && sc.SignatureChanged && sc.Base.Exported:
			add("signature", sc.Target, target, APIChange{ReferencingFiles: referencingFiles(target, sc.Target)})
		}
	}
	return out
}

// referencingFiles counts the files other than the declaring one that use
// a symbol's name: unqualified in its package, "pkg.Name" elsewhere.
func referencingFiles(snap *index.Snapshot, s *model.Symbol) int {
	decl := snap.Files[s.File]
	if decl == nil || decl.Parsed == nil {
		return 0
	}
	n := 0
	for _, p := range snap.Paths {
		f := snap.Files[p]
		if f.Parsed == nil || p == s.File || f.Language != decl.Language {
			continue
		}
		same := f.Adapter.PackageOf(p) == s.Package
		if same && f.Parsed.Refs[s.Name] > 0 || !same && f.Parsed.Refs[decl.Parsed.PackageName+"."+s.Name] > 0 {
			n++
		}
	}
	return n
}

// dependencyChanges lists the internal edges in the target and not the
// base (added) and the reverse (removed), from a unit in scope.
func dependencyChanges(base, target *index.Snapshot, scope Scope) []DependencyChange {
	ids := map[string]bool{}
	for id := range base.Graphs {
		ids[id] = true
	}
	for id := range target.Graphs {
		ids[id] = true
	}
	var out []DependencyChange
	for _, id := range sortedKeys(ids) {
		b, t := base.Graphs[id], target.Graphs[id]
		for _, d := range edgesOnlyIn(t, b, scope) {
			d.Change, d.Language = "added", id
			out = append(out, d)
		}
		for _, d := range edgesOnlyIn(b, t, scope) {
			d.Change, d.Language = "removed", id
			out = append(out, d)
		}
	}
	return out
}

// edgesOnlyIn is the edges of g that other lacks, sorted, each cited at its
// first import site in scope (an edge with none is left out).
func edgesOnlyIn(g, other *lang.Graph, scope Scope) []DependencyChange {
	if g == nil {
		return nil
	}
	var out []DependencyChange
	for _, from := range sortedKeys(g.Edges) {
		for _, to := range sortedKeys(g.Edges[from]) {
			if other != nil && other.Edges[from][to] != nil {
				continue
			}
			at := slices.IndexFunc(g.Edges[from][to], func(l model.Location) bool { return scope.Match(l.File) })
			if at < 0 {
				continue
			}
			site := g.Edges[from][to][at]
			out = append(out, DependencyChange{From: from, To: to, Location: Location{File: site.File, StartLine: site.Line}})
		}
	}
	return out
}

// writeChanges writes the exported API and dependency changes, at most
// listMax of each, as lines of a check.
func writeChanges(w io.Writer, api []APIChange, deps []DependencyChange) {
	if len(api) > 0 {
		var parts []string
		for _, a := range api {
			p := fmt.Sprintf("%s `%s`", a.Change, a.Symbol)
			if a.From != "" {
				p = fmt.Sprintf("renamed `%s` → `%s`", a.From, a.Symbol)
			}
			if a.ReferencingFiles > 0 {
				p += fmt.Sprintf(" (used in %d other file(s))", a.ReferencingFiles)
			}
			parts = append(parts, p)
		}
		fmt.Fprintf(w, "- **Exported API:** %s\n", capList(parts))
	}
	if len(deps) > 0 {
		var parts []string
		for _, d := range deps {
			parts = append(parts, fmt.Sprintf("%s %s → %s", d.Change, d.From, d.To))
		}
		fmt.Fprintf(w, "- **Dependencies:** %s\n", capList(parts))
	}
}

// listMax bounds the API and dependency lines; JSON lists all.
const listMax = 10

func capList(parts []string) string {
	if len(parts) <= listMax {
		return strings.Join(parts, "; ")
	}
	return fmt.Sprintf("%s; and %d more", strings.Join(parts[:listMax], "; "), len(parts)-listMax)
}
