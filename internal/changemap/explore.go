package changemap

import (
	"sort"

	"github.com/cameron/code-evaluator/internal/config"

	"github.com/cameron/code-evaluator/internal/index"
	"github.com/cameron/code-evaluator/internal/model"
)

var exploreNotes = []string{
	"Explore lens: every source, test and generated file of the revision (to file level, to keep the page small), the name-based file edges within the unit graph, and the runtime wiring.",
	changeNotes[0], changeNotes[1],
}

// BuildExplore maps one revision with the same hierarchy as the change
// lens: nothing is changed, sizes are line counts.
func BuildExplore(repo, tool string, rev Rev, s *index.Snapshot, wiring config.Wiring) *Map {
	b := &builder{in: Input{TargetSnap: s, BaseSnap: s}, nodes: map[string]*Node{}, edges: map[string]*Edge{}, inDiff: map[string]bool{},
		m: &Map{Schema: Schema, Tool: tool, Repository: repo, Lens: LensExplore, Target: rev, Notes: exploreNotes, Uncharted: []string{}, Nodes: []*Node{}, Edges: []*Edge{}}}
	var files []string
	for _, p := range s.Paths {
		f := s.Files[p]
		if f.Parsed == nil || !(codeClass(f.Class) || f.Class == model.ClassTest) {
			continue
		}
		files = append(files, p)
		b.nodes["f:"+p] = &Node{ID: "f:" + p, Kind: KindFile, Path: p, Lang: f.Language, Class: string(f.Class), Size: f.Parsed.Lines, Line: 1}
	}
	d := newDecls(s)
	for _, p := range files {
		for _, t := range d.targets(p) {
			b.addEdge("f:"+p, "f:"+t, EdgeRef, EdgeSame, "")
		}
	}
	for _, l := range newWiringReader(wiring).links(s) {
		b.addEdge("f:"+l.from, "f:"+l.to, l.kind, EdgeSame, l.name)
	}
	b.h = newHierarchy(s.Paths)
	b.h.place(files)
	b.h.group(b.h.allAreas())
	b.hangExplore(files)
	b.emit()
	return b.m
}

func (b *builder) hangExplore(files []string) {
	sort.Strings(files)
	for _, p := range files {
		n := b.nodes["f:"+p]
		n.Label, n.Parent = b.h.fileLabel(p), b.h.parentOf(p)
		for _, a := range b.h.chain(p) {
			if b.nodes[a.ID] == nil {
				b.nodes[a.ID] = a
			}
			b.nodes[a.ID].Size += n.Size
		}
	}
}
