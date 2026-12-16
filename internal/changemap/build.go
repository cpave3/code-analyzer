package changemap

import (
	"fmt"
	"sort"

	"github.com/cameron/code-evaluator/internal/change"
	"github.com/cameron/code-evaluator/internal/config"
	"github.com/cameron/code-evaluator/internal/index"
)

// Input is what a change map is built from.
type Input struct {
	Repository string
	Tool       string
	Base       Rev
	Target     Rev
	BaseSnap   *index.Snapshot
	TargetSnap *index.Snapshot
	Change     *change.Set
	Refs       []string         // extra names to list ≈ callers for (--refs)
	Map        config.ChangeMap // the map configuration: wiring, stores, entrypoints, layers
}

var changeNotes = []string{
	"Edges are name-based: a file uses a name a file in its own unit, or in a unit its unit graph edge reaches, declares. No type resolution.",
	"Wiring follows the project's map.wiring configuration (C# event publishers to subscribers, TypeScript client calls to C# HTTP functions); without it the map draws none.",
	"≈ callers: files at the target outside the change that use the name (name-based, same language). Bounded: of those, files whose unit is the declaring unit or has a unit-graph edge to it.",
	"Relabel folds hold hunks made only of token-pair replacements that at least 3 files make; any other edit keeps the hunk out.",
}

type builder struct {
	in     Input
	m      *Map
	files  []*fileInfo
	hunks  map[string]*Hunk
	nodes  map[string]*Node
	inDiff map[string]bool
	h      *hierarchy
	edges  map[string]*Edge
	kinds  map[string]string // component → service, app, package
}

// BuildChange maps a change.
func BuildChange(in Input) (*Map, error) {
	base := in.Base
	b := &builder{in: in, hunks: map[string]*Hunk{}, nodes: map[string]*Node{}, inDiff: map[string]bool{}, edges: map[string]*Edge{},
		m: &Map{Schema: Schema, Tool: in.Tool, Repository: in.Repository, Lens: LensChange, Base: &base, Target: in.Target, Notes: changeNotes, Uncharted: []string{}, Nodes: []*Node{}, Edges: []*Edge{}}}
	files, err := buildFiles(in.Change, in.BaseSnap, in.TargetSnap)
	if err != nil {
		return nil, err
	}
	b.files = files
	attachSymbols(files, in.Change)
	b.number()
	fo := newFolder(in.Change)
	fo.symbolFolds(files)
	fo.relabelFolds(files)
	b.h = newHierarchy(append(append([]string{}, in.TargetSnap.Paths...), in.BaseSnap.Paths...))
	links := b.wiring()
	cl := &clusterer{area: b.h.area, bound: b.bound, refsOf: b.refsOf}
	cl.build(files, links)
	cl.attach(files, b.refsOf)
	fo.docsFold(files)
	cl.label(b.hunks)
	b.groups(cl.clusters, fo)
	b.place()
	b.addEdges(cl, links)
	b.addCallers(cl)
	b.m.Views = b.views()
	b.finish()
	return b.m, nil
}

// bound reports whether two files share a language and from's unit is
// to's or has a unit-graph edge to it, at the target or the base.
func (b *builder) bound(from, to string) bool {
	for _, s := range []*index.Snapshot{b.in.TargetSnap, b.in.BaseSnap} {
		f, t := s.Files[from], s.Files[to]
		if f != nil && t != nil && f.Language == t.Language && bounded(s, from, to) {
			return true
		}
	}
	return false
}

// number gives hunks stable ids and records the diff's paths.
func (b *builder) number() {
	n := 0
	for _, f := range b.files {
		b.inDiff[f.path], b.inDiff[f.oldPath] = true, true
		for _, h := range f.hunks {
			n++
			h.ID = fmt.Sprintf("h%d", n)
			b.hunks[h.ID] = h
			b.m.Hunks = append(b.m.Hunks, h)
		}
	}
}

func (b *builder) refsOf(f *fileInfo) map[string]int {
	snap, p := b.in.TargetSnap, f.path
	if f.fc.Status == change.Deleted {
		snap, p = b.in.BaseSnap, f.oldPath
	}
	if sf := snap.Files[p]; sf != nil && sf.Parsed != nil {
		return sf.Parsed.Refs
	}
	return nil
}

// groups fills in the clusters and folds: files, symbols, areas, line
// counts, and the purity check of relabel folds.
func (b *builder) groups(clusters []*Group, fo *folder) {
	b.m.Clusters = clusters
	for _, id := range sortedKeys(fo.folds) {
		b.m.Folds = append(b.m.Folds, fo.folds[id])
	}
	sort.SliceStable(b.m.Folds, func(i, j int) bool { return len(b.m.Folds[i].Hunks) > len(b.m.Folds[j].Hunks) })
	for i, g := range b.m.Folds {
		g.ID = fmt.Sprintf("f%d", i+1)
		for _, id := range g.Hunks {
			b.hunks[id].Owner = g.ID
		}
	}
	for _, g := range append(append([]*Group{}, b.m.Clusters...), b.m.Folds...) {
		b.fillGroup(g)
	}
	b.m.Stats.ImpureFoldHunks = verifyPure(b.m.Folds, b.hunks)
	for _, h := range b.m.Hunks {
		if h.Owner == "" {
			b.m.Uncharted = append(b.m.Uncharted, h.ID)
		}
	}
}

func (b *builder) fillGroup(g *Group) {
	g.Files = nil
	for _, id := range append(append([]string{}, g.Hunks...), g.Tests...) {
		h := b.hunks[id]
		g.Files = appendNew(g.Files, h.File)
		g.Added += h.Added
		g.Deleted += h.Deleted
	}
	sort.Strings(g.Files)
	g.Symbols = symbolsOf(g, b.hunks)
}

// place builds the hierarchy over the changed files and the context files.
func (b *builder) place() {
	for _, f := range b.files {
		b.fileNode(f)
	}
	for i := range b.in.Change.Symbols {
		b.symbolNode(&b.in.Change.Symbols[i])
	}
	for _, h := range b.m.Hunks {
		b.countHunk(h)
	}
}

func (b *builder) fileNode(f *fileInfo) {
	n := &Node{ID: "f:" + f.path, Kind: KindFile, Path: f.path, Lang: f.fc.Language, Class: string(f.fc.Class), Status: f.fc.Status,
		Added: f.fc.Added, Deleted: f.fc.Deleted, Changed: true}
	if len(f.hunks) > 0 {
		n.Line = max(1, f.hunks[0].New[0])
	}
	for _, h := range f.hunks {
		b.tagOwner(n, h.Owner)
	}
	b.nodes[n.ID] = n
}

func (b *builder) tagOwner(n *Node, owner string) {
	switch {
	case owner == "":
	case owner[0] == 'c':
		n.Clusters = appendNew(n.Clusters, owner)
	default:
		n.Folds = appendNew(n.Folds, owner)
	}
}

func (b *builder) symbolNode(sc *change.SymbolChange) {
	s := sc.Primary()
	file := s.File
	if sc.Target == nil {
		file = b.targetPath(s.File)
	}
	if b.nodes["f:"+file] == nil {
		return
	}
	b.nodes[symID(sc)] = &Node{ID: symID(sc), Kind: KindSymbol, Parent: "f:" + file, Label: s.DisplayName(), Path: file,
		Status: sc.Status, Line: s.StartLine, Changed: true}
}

// targetPath maps a base path to its target path (renames), or keeps it.
func (b *builder) targetPath(p string) string {
	for _, f := range b.files {
		if f.oldPath == p {
			return f.path
		}
	}
	return p
}

func (b *builder) countHunk(h *Hunk) {
	for _, id := range h.Symbols {
		if n := b.nodes[id]; n != nil {
			n.Added += h.Added
			n.Deleted += h.Deleted
			b.tagOwner(n, h.Owner)
		}
	}
}

// contextNode adds an unchanged file, drawn only on request.
func (b *builder) contextNode(p string) string {
	id := "f:" + p
	if b.nodes[id] == nil {
		f := b.in.TargetSnap.Files[p]
		n := &Node{ID: id, Kind: KindFile, Path: p, Context: true}
		if f != nil {
			n.Lang, n.Class = f.Language, string(f.Class)
		}
		b.nodes[id] = n
	}
	return id
}

// finish places every file in the hierarchy, adds the ancestors, sums the
// counts upwards and fills the stats.
func (b *builder) finish() {
	var files []string
	counted := map[string]bool{}
	for _, n := range b.nodes {
		if n.Kind == KindFile {
			files = append(files, n.Path)
		}
	}
	b.h.place(files)
	for _, n := range b.nodes {
		if n.Kind == KindFile && !n.Context {
			counted[b.h.areaOf[n.Path]] = true
		}
	}
	b.h.group(counted)
	b.hang()
	b.emit()
}

// hang adds each file's ancestors and the counts that roll up to them.
func (b *builder) hang() {
	var fileIDs []string
	for id, n := range b.nodes {
		if n.Kind == KindFile {
			fileIDs = append(fileIDs, id)
		}
	}
	sort.Strings(fileIDs)
	for _, id := range fileIDs {
		n := b.nodes[id]
		n.Label, n.Parent = b.h.fileLabel(n.Path), b.h.parentOf(n.Path)
		for _, a := range b.h.chain(n.Path) {
			b.ancestor(a, n)
		}
	}
}

func (b *builder) ancestor(a *Node, child *Node) {
	n := b.nodes[a.ID]
	if n == nil {
		n = a
		n.Context = true
		b.nodes[a.ID] = n
	}
	if child.Context {
		return
	}
	n.Context = false
	n.Changed = true
	n.Added += child.Added
	n.Deleted += child.Deleted
	n.Size++
	for _, c := range child.Clusters {
		n.Clusters = appendNew(n.Clusters, c)
	}
	for _, f := range child.Folds {
		n.Folds = appendNew(n.Folds, f)
	}
}

func (b *builder) emit() {
	for _, id := range sortedKeys(b.nodes) {
		b.m.Nodes = append(b.m.Nodes, b.nodes[id])
	}
	for _, k := range sortedKeys(b.edges) {
		b.m.Edges = append(b.m.Edges, b.edges[k])
	}
	st := &b.m.Stats
	st.Files, st.Hunks = len(b.files), len(b.m.Hunks)
	for _, f := range b.files {
		st.LinesAdded += f.fc.Added
		st.LinesDeleted += f.fc.Deleted
	}
	st.Clusters, st.Folds, st.Uncharted = len(b.m.Clusters), len(b.m.Folds), len(b.m.Uncharted)
	for _, g := range b.m.Folds {
		st.FoldedHunks += len(g.Hunks)
	}
	st.Nodes, st.Edges = len(b.m.Nodes), len(b.m.Edges)
	st.FirstScreen, st.MaxDepth = screenStats(b.nodes)
	for _, g := range b.m.Clusters {
		g.Areas = b.areasOf(g)
	}
}

func (b *builder) areasOf(g *Group) []string {
	var out []string
	for _, f := range g.Files {
		out = appendNew(out, b.h.areaOf[f])
	}
	sort.Strings(out)
	return out
}

// screenStats counts the top-level boxes drawn at first (context hidden)
// and the most expansions from them to the deepest box (a changed symbol
// in the change lens, a file in the explore lens).
func screenStats(nodes map[string]*Node) (top, depth int) {
	for _, n := range nodes {
		if n.Context {
			continue
		}
		if n.Parent == "" {
			top++
		}
		d := 0
		for p := nodes[n.Parent]; p != nil; p = nodes[p.Parent] {
			d++
		}
		depth = max(depth, d)
	}
	return top, depth
}
