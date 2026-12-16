package changemap

import (
	"sort"

	"github.com/cameron/code-evaluator/internal/config"

	"github.com/cameron/code-evaluator/internal/index"
	"github.com/cameron/code-evaluator/internal/model"

	"github.com/cameron/code-evaluator/internal/change"
)

func (b *builder) addEdge(from, to, kind, status, label string) {
	if from == to {
		return
	}
	k := from + "|" + to + "|" + kind + "|" + status + "|" + label
	e := b.edges[k]
	if e == nil {
		e = &Edge{From: from, To: to, Kind: kind, Status: status, Label: label}
		b.edges[k] = e
	}
	e.Count++
}

// wiring computes the runtime links at both revisions and keeps the ones
// that touch the change or differ between them. It returns the target's
// links that touch a changed file, for clustering.
func (b *builder) wiring() []link {
	wr := newWiringReader(b.in.Map.Wiring)
	baseLinks, targetLinks := wr.links(b.in.BaseSnap), wr.links(b.in.TargetSnap)
	before := map[string]link{}
	for _, l := range baseLinks {
		l.from, l.to = b.targetPath(l.from), b.targetPath(l.to)
		before[l.key()] = l
	}
	after := map[string]link{}
	for _, l := range targetLinks {
		after[l.key()] = l
	}
	wires := map[string]*Wire{}
	var touching []link
	for _, k := range sortedKeys(keysOf(before, after)) {
		l, st := statusOf(k, before, after)
		if st == EdgeSame && !b.inDiff[l.from] && !b.inDiff[l.to] {
			continue
		}
		if st != EdgeRemoved {
			touching = append(touching, l)
		}
		b.wire(wires, l, st)
	}
	for _, k := range sortedKeys(wires) {
		b.m.Wiring = append(b.m.Wiring, wires[k])
	}
	b.m.Stats.Wiring = wiringStats(b.m.Wiring)
	return append(touching, contractLinks(touching, b.in.TargetSnap, b.in.Map.Wiring.Events)...)
}

// contractLinks joins an event's contract file to the event's publishers
// and subscribers, for clustering only: a contract that changed belongs
// with the code that fills or reads it.
func contractLinks(links []link, s *index.Snapshot, e *config.EventWiring) []link {
	decl := map[string]string{}
	if e == nil {
		return nil
	}
	for _, sym := range s.Symbols {
		if sym.Kind == model.KindType && sym.Container == "" && inDir(sym.File, e.ContractDir) {
			decl[sym.Name] = sym.File
		}
	}
	var out []link
	for _, l := range links {
		if d := decl[l.name]; l.kind == "event" && d != "" {
			out = append(out, link{kind: "contract", name: l.name, from: d, to: l.from}, link{kind: "contract", name: l.name, from: d, to: l.to})
		}
	}
	return out
}

// keysOf is the set of keys in either map.
func keysOf[V any](a, b map[string]V) map[string]bool {
	out := map[string]bool{}
	for _, m := range []map[string]V{a, b} {
		for k := range m {
			out[k] = true
		}
	}
	return out
}

func statusOf(k string, before, after map[string]link) (link, string) {
	a, inA := after[k]
	bl, inB := before[k]
	switch {
	case inA && inB:
		return a, EdgeSame
	case inA:
		return a, EdgeAdded
	}
	return bl, EdgeRemoved
}

func (b *builder) wire(wires map[string]*Wire, l link, st string) {
	k := l.kind + "|" + l.name
	w := wires[k]
	if w == nil {
		w = &Wire{Kind: l.kind, Name: l.name, Status: EdgeSame}
		wires[k] = w
	}
	w.Links = append(w.Links, Link{From: l.from, To: l.to, Status: st})
	w.Publishers = appendSite(w.Publishers, Site{File: l.from, Line: l.fromLine})
	w.Subscribers = appendSite(w.Subscribers, Site{File: l.to, Line: l.toLine})
	if st != EdgeSame {
		w.Status = st
	}
	from, to := b.fileOrContext(l.from), b.fileOrContext(l.to)
	b.addEdge(from, to, l.kind, st, l.name)
}

func appendSite(list []Site, s Site) []Site {
	for _, x := range list {
		if x.File == s.File {
			return list
		}
	}
	return append(list, s)
}

func wiringStats(ws []*Wire) map[string]int {
	out := map[string]int{}
	for _, w := range ws {
		for _, l := range w.Links {
			out[w.Kind+"."+l.Status]++
		}
	}
	return out
}

func (b *builder) fileOrContext(p string) string {
	if b.nodes["f:"+p] != nil {
		return "f:" + p
	}
	return b.contextNode(p)
}

// addEdges adds the file edges of every changed code file at both
// revisions, the symbol edges its hunks make, and the edges from attached
// tests to their subjects.
func (b *builder) addEdges(cl *clusterer, _ []link) {
	bd, td := newDecls(b.in.BaseSnap), newDecls(b.in.TargetSnap)
	for _, f := range b.files {
		if f.code() {
			b.fileEdges(f, bd, td)
		}
	}
	for _, h := range b.m.Hunks {
		b.symbolEdges(cl, h)
	}
}

func (b *builder) fileEdges(f *fileInfo, bd, td *decls) {
	before := map[string]bool{}
	if f.fc.Status != change.Added {
		for _, t := range bd.targets(f.oldPath) {
			before[b.targetPath(t)] = true
		}
	}
	after := map[string]bool{}
	if f.fc.Status != change.Deleted {
		for _, t := range td.targets(f.path) {
			after[t] = true
		}
	}
	for _, t := range sortedSet(keysOf(before, after)) {
		st := setStatus(before[t], after[t])
		if st == EdgeSame && !b.inDiff[t] {
			continue // an unchanged dependency: context, not drawn
		}
		b.addEdge("f:"+f.path, b.fileOrContext(t), EdgeRef, st, "")
	}
}

func setStatus(before, after bool) string {
	switch {
	case before && after:
		return EdgeSame
	case after:
		return EdgeAdded
	}
	return EdgeRemoved
}

// symbolEdges links a hunk's symbols (or its file) to the changed symbols
// whose names its changed lines use: added when only the new lines use the
// name, removed when only the old ones do. Hunks of test files make test
// edges.
func (b *builder) symbolEdges(cl *clusterer, h *Hunk) {
	from := h.Symbols
	if len(from) == 0 {
		from = []string{"f:" + h.File}
	}
	kind := EdgeRef
	if h.file.test() {
		kind = EdgeTest
	}
	oldSet, newSet := identSet(h.oldToks), identSet(h.newToks)
	for _, n := range sortedSet(h.idents) {
		st := setStatus(oldSet[n], newSet[n])
		for _, to := range cl.names[n] {
			if t := b.nodes[to]; t != nil && !contains(from, to) && t.Path != h.File && b.sameLang(t.Path, h.file) {
				for _, fr := range from {
					b.addEdge(fr, to, kind, st, n)
				}
			}
		}
	}
}

// sameLang reports whether a declaring file has the hunk's language: a
// name shared across languages is not evidence of a link.
func (b *builder) sameLang(declPath string, f *fileInfo) bool {
	n := b.nodes["f:"+declPath]
	return n != nil && n.Lang == f.fc.Language
}

func identSet(ts []string) map[string]bool {
	out := map[string]bool{}
	for _, t := range ts {
		if identRe.MatchString(t) {
			out[t] = true
		}
	}
	return out
}

func contains(list []string, x string) bool {
	for _, y := range list {
		if y == x {
			return true
		}
	}
	return false
}

// addCallers lists ≈ callers for every changed exported symbol (any type:
// C# internal types are visible across their assembly) in a code file
// whose body or signature changed, and for each --refs name. Each
// sampled caller becomes a context node with an edge to the symbol.
func (b *builder) addCallers(cl *clusterer) {
	seen := map[string]bool{}
	for i := range b.in.Change.Symbols {
		sc := &b.in.Change.Symbols[i]
		s, f := b.callerSide(sc)
		if !s.Exported && s.Kind != model.KindType || seen[s.Name] || len(s.Name) < 3 || !callerStatus[sc.Status] || f == nil || !codeClass(f.Class) {
			continue
		}
		seen[s.Name] = true // a name is listed once, at its first declaration
		c := callers(b.in.TargetSnap, s.Name, s.Container, f.Language, f.Path, b.inDiff)
		c.Symbol = symID(sc)
		b.keepCaller(c)
	}
	for _, name := range b.in.Refs {
		c := callers(b.in.TargetSnap, name, "", "", "", b.inDiff)
		c.Asked = true
		b.keepCaller(c)
	}
	sort.SliceStable(b.m.Callers, func(i, j int) bool { return b.m.Callers[i].Count > b.m.Callers[j].Count })
}

// callerSide is the declaration untouched callers still name: the base
// one for a deleted or renamed symbol, else the target one.
func (b *builder) callerSide(sc *change.SymbolChange) (*model.Symbol, *index.File) {
	if sc.Base != nil && (sc.Status == change.SymDeleted || sc.Status == change.SymRenamed) {
		return sc.Base, b.in.BaseSnap.Files[sc.Base.File]
	}
	s := sc.Primary()
	return s, b.in.TargetSnap.Files[b.targetPath(s.File)]
}

var callerStatus = map[string]bool{change.SymModified: true, change.SymDeleted: true, change.SymRenamed: true}

func (b *builder) keepCaller(c *Caller) {
	if c.Count == 0 && !c.Asked {
		return
	}
	b.m.Callers = append(b.m.Callers, c)
	if c.Symbol == "" || b.nodes[c.Symbol] == nil {
		return
	}
	for _, s := range c.Sample {
		b.addEdge(b.contextNode(s.File), c.Symbol, EdgeRef, EdgeSame, c.Name)
	}
}
