package changemap

import (
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/cameron/code-evaluator/internal/config"
	"github.com/cameron/code-evaluator/internal/model"
)

// MaxArchNodes is the most boxes the architecture's first screen draws;
// past it, unchanged components fold into one "others" box, then the
// smallest changed ones into another.
const MaxArchNodes = 12

// defaultLayers sort a component's classes and files when the
// configuration names none.
var defaultLayers = []config.MapLayer{
	{Name: "Functions", Paths: []string{"/Functions/", "/functions/", "/Controllers/", "/pages/", "/routes/", "/Endpoints/"},
		Suffixes: []string{"Function", "Functions", "Controller", "Endpoint", "Endpoints", "Page"}},
	{Name: "Services", Paths: []string{"/Services/", "/Workers/", "/Logic/", "/hooks/", "/Helpers/", "/Communicators/", "/components/"},
		Suffixes: []string{"Service", "Worker", "Manager", "Helper", "Communicator", "Processor", "Resolver", "Policy", "Builder", "Factory", "Validator", "Handler", "Section"}},
	{Name: "Repositories/clients", Paths: []string{"/Repositories/", "/Clients/", "/Infrastructure/", "/api/"},
		Suffixes: []string{"Repository", "Client", "Provider", "Store", "Gateway", "Publisher", "Sender", "Api"}},
	{Name: "Models", Paths: []string{"/Models/", "/Entities/", "/Contracts/", "/EventContracts/", "/Requests/", "/Responses/", "/Dtos/", "/Enums/", "/types/", "/Data.Domain/"},
		Suffixes: []string{"Model", "Entity", "Dto", "Request", "Response", "Event", "Command", "Settings", "Options", "Record", "Props", "Type"}},
}

func (b *builder) layers() []config.MapLayer {
	if len(b.in.Map.Layers) > 0 {
		return b.in.Map.Layers
	}
	return defaultLayers
}

// layerOf sorts a class or file: by its name's suffix first, then by its
// path.
func (b *builder) layerOf(name, file string) string {
	for _, l := range b.layers() {
		for _, s := range l.Suffixes {
			if strings.HasSuffix(name, s) {
				return l.Name
			}
		}
	}
	for _, l := range b.layers() {
		for _, p := range l.Paths {
			if strings.Contains("/"+file, p) {
				return l.Name
			}
		}
	}
	return "Other"
}

func (b *builder) component(file string) string { return b.h.area(file) }

func (b *builder) fileChanged(file string) bool { return b.inDiff[file] }

// componentKinds: a component with a wired or configured entrypoint is a
// service, a TypeScript one with pages an app, the rest packages.
func (b *builder) componentKinds(p *program) map[string]string {
	if b.kinds != nil {
		return b.kinds
	}
	out := map[string]string{}
	for _, f := range p.attributed(append(entryNames(b.in.Map.Wiring), keys(b.in.Map.Entrypoints.Attributes)...)) {
		out[b.component(f.file)] = "service"
	}
	for _, path := range b.in.TargetSnap.Paths {
		f := b.in.TargetSnap.Files[path]
		if f.Parsed == nil || !codeClass(f.Class) {
			continue
		}
		c := b.component(path)
		switch {
		case out[c] == "service":
		case f.Language == "typescript" && matchesAny(b.in.Map.Entrypoints.Pages, path):
			out[c] = "app"
		case out[c] == "":
			out[c] = "package"
		}
	}
	b.kinds = out
	return out
}

func entryNames(w config.Wiring) []string {
	var out []string
	if w.Events != nil {
		out = append(append(out, w.Events.Subscribe...), w.Events.Queue...)
	}
	if w.HTTP != nil {
		out = append(out, w.HTTP.Trigger...)
	}
	return out
}

func keys(m map[string]string) []string { return sortedKeys(m) }

func matchesAny(globs []string, p string) bool {
	for _, g := range globs {
		if config.Match(g, p) {
			return true
		}
	}
	return false
}

// ---------- the architecture ----------

type archBuilder struct {
	b     *builder
	fl    *flow
	kinds map[string]string
	nodes map[string]*DNode
	edges map[string]*DEdge
}

// architecture draws the components the change touches, the stores its
// changed code reaches, and the runtime links and calls between them.
func (b *builder) architecture(fl *flow) *Diagram {
	ab := &archBuilder{b: b, fl: fl, kinds: b.componentKinds(fl.p), nodes: map[string]*DNode{}, edges: map[string]*DEdge{}}
	for _, f := range b.files {
		if f.code() {
			ab.changedComponent(f)
		}
	}
	for _, f := range sortedFns(fl.changed) {
		ab.callEdges(f)
	}
	ab.wiringEdges()
	d := ab.diagram()
	ab.fold(d)
	return d
}

func (ab *archBuilder) node(comp string) *DNode {
	id := "c:" + comp
	if n := ab.nodes[id]; n != nil {
		return n
	}
	kind := ab.kinds[comp]
	if kind == "" {
		kind = "package"
	}
	n := &DNode{ID: id, Label: componentLabel(comp), Kind: kind, Status: "context", Path: comp, Drill: id}
	ab.nodes[id] = n
	return n
}

func (ab *archBuilder) storeNode(name string) *DNode {
	id := "s:" + name
	if n := ab.nodes[id]; n != nil {
		return n
	}
	kind := "store"
	for _, s := range ab.b.in.Map.Stores {
		if s.Name == name && s.Kind != "" {
			kind = s.Kind
		}
	}
	n := &DNode{ID: id, Label: name, Kind: kind, Status: "context"}
	ab.nodes[id] = n
	return n
}

func (ab *archBuilder) changedComponent(f *fileInfo) {
	n := ab.node(ab.b.component(f.path))
	n.Status = "changed"
	for _, h := range f.hunks {
		n.Added += h.Added
		n.Deleted += h.Deleted
		for _, g := range []string{h.Owner} {
			if g != "" {
				n.Groups = appendNew(n.Groups, g)
			}
		}
	}
}

// callEdges adds a changed function's calls and callers that cross a
// component boundary, and its store accesses.
func (ab *archBuilder) callEdges(f *fn) {
	from := ab.b.component(f.file)
	for _, e := range ab.fl.p.edges(f) {
		switch {
		case e.kind == storeKind:
			ab.addEdge(ab.node(from).ID, ab.storeNode(e.store).ID, e, e.label)
		case e.to != nil && ab.b.component(e.to.file) != from && (ab.fl.changed[e.to] || ab.b.lineChanged(f.file, e.line)):
			ab.addEdge(ab.node(from).ID, ab.node(ab.b.component(e.to.file)).ID, e, edgeLabel(e))
		}
	}
	for _, e := range ab.fl.in[f] {
		if c := ab.b.component(e.from.file); c != from {
			ab.addEdge(ab.node(c).ID, ab.node(from).ID, e, edgeLabel(e))
		}
	}
}

func edgeLabel(e edge) string {
	switch e.kind {
	case httpKind:
		return "HTTP " + e.label
	case eventKind:
		return "event " + e.label
	case storeKind:
		return e.label
	}
	if e.to != nil {
		return e.to.name // the class is on the card and in the sources
	}
	return e.label
}

func (ab *archBuilder) addEdge(from, to string, e edge, label string) {
	if from == to {
		return
	}
	k := from + ">" + to + ">" + e.kind
	d := ab.edges[k]
	if d == nil {
		d = &DEdge{From: from, To: to, Kind: e.kind, Status: "same", Approx: true}
		ab.edges[k] = d
	}
	d.Count++
	d.Approx = d.Approx && e.approx
	d.Sites = addSite(d.Sites, Site{File: e.from.file, Line: e.line})
	d.Label = mergeLabel(d.Label, label)
	if ab.b.lineChanged(e.from.file, e.line) && d.Status == "same" {
		d.Status = "changed"
	}
}

// mergeLabel keeps the first label and counts the others: "HTTP Get +2".
func mergeLabel(cur, add string) string {
	add = clipWords(add, 4)
	if cur == "" {
		return add
	}
	if cur == add || strings.HasPrefix(cur, add+" +") {
		return cur
	}
	base, n := cur, 1
	if i := strings.LastIndex(cur, " +"); i > 0 {
		if k, err := strconv.Atoi(cur[i+2:]); err == nil && k > 0 {
			base, n = cur[:i], k+1
		}
	}
	return base + " +" + strconv.Itoa(n)
}

func addSite(sites []Site, s Site) []Site {
	for _, x := range sites {
		if x == s {
			return sites
		}
	}
	if len(sites) >= 12 {
		return sites
	}
	return append(sites, s)
}

// wiringEdges adds the runtime links that touch the change or that the
// change adds or removes.
func (ab *archBuilder) wiringEdges() {
	for _, w := range ab.b.m.Wiring {
		for _, l := range w.Links {
			if l.Status == "same" && !ab.b.inDiff[l.To] {
				continue // a link the change neither makes, breaks nor changes the end of
			}
			from, to := ab.node(ab.b.component(l.From)), ab.node(ab.b.component(l.To))
			if from == to {
				continue
			}
			label := "HTTP " + w.Name
			if w.Kind == "event" {
				label = "event " + w.Name
			}
			k := from.ID + ">" + to.ID + ">" + w.Kind
			d := ab.edges[k]
			if d == nil {
				d = &DEdge{From: from.ID, To: to.ID, Kind: w.Kind, Status: l.Status}
				ab.edges[k] = d
			}
			d.Approx = false
			d.Count++
			d.Label = mergeLabel(d.Label, label)
			d.Sites = addSite(d.Sites, wireSite(w, l.From))
			if l.Status != "same" {
				d.Status = l.Status
			}
		}
	}
}

func wireSite(w *Wire, file string) Site {
	for _, s := range append(append([]Site{}, w.Publishers...), w.Subscribers...) {
		if s.File == file {
			return s
		}
	}
	return Site{File: file}
}

func (ab *archBuilder) diagram() *Diagram {
	d := &Diagram{Nodes: []*DNode{}, Edges: []*DEdge{}}
	for _, id := range sortedKeys(ab.nodes) {
		n := ab.nodes[id]
		n.Symbols = ab.b.symbolsIn(n.Path)
		d.Nodes = append(d.Nodes, n)
	}
	for _, k := range sortedKeys(ab.edges) {
		d.Edges = append(d.Edges, ab.edges[k])
	}
	return d
}

// fold keeps the first screen at MaxArchNodes boxes: unchanged components
// merge into one "others" box, then the smallest changed ones into one.
func (ab *archBuilder) fold(d *Diagram) {
	if len(d.Nodes) <= MaxArchNodes {
		return
	}
	merge := func(id, label, status string, pick func(*DNode) bool, keep int) {
		var cand []*DNode
		for _, n := range d.Nodes {
			if pick(n) {
				cand = append(cand, n)
			}
		}
		sort.SliceStable(cand, func(i, j int) bool { return churn(cand[i]) > churn(cand[j]) })
		if keep < 0 {
			keep = 0
		}
		if len(cand)-keep < 2 {
			return
		}
		folded := cand[keep:]
		into := &DNode{ID: id, Label: label, Kind: "others", Status: status}
		gone := map[string]bool{}
		for _, n := range folded {
			gone[n.ID] = true
			into.Members = append(into.Members, n.Label)
			into.Added += n.Added
			into.Deleted += n.Deleted
		}
		into.Label = clipWords(strconv.Itoa(len(folded))+" "+label, 5)
		d.Merged += len(folded)
		var nodes []*DNode
		for _, n := range d.Nodes {
			if !gone[n.ID] {
				nodes = append(nodes, n)
			}
		}
		d.Nodes = append(nodes, into)
		d.Edges = reroute(d.Edges, gone, id)
	}
	over := len(d.Nodes) - MaxArchNodes
	ctx := func(n *DNode) bool { return n.Status == "context" && strings.HasPrefix(n.ID, "c:") }
	merge("c:~others", "other components", "context", ctx, countIf(d.Nodes, ctx)-over-1)
	if over = len(d.Nodes) - MaxArchNodes; over > 0 {
		chg := func(n *DNode) bool {
			return n.Status == "changed" && strings.HasPrefix(n.ID, "c:") && n.Kind != "others"
		}
		merge("c:~changed", "smaller changed components", "changed", chg, countIf(d.Nodes, chg)-over-1)
	}
}

func churn(n *DNode) int { return n.Added + n.Deleted }

func countIf(ns []*DNode, f func(*DNode) bool) int {
	n := 0
	for _, x := range ns {
		if f(x) {
			n++
		}
	}
	return n
}

// reroute points edges at merged nodes to the merged box, merging
// parallel edges and dropping self-loops.
func reroute(es []*DEdge, gone map[string]bool, into string) []*DEdge {
	byKey := map[string]*DEdge{}
	var out []*DEdge
	for _, e := range es {
		c := *e
		if gone[c.From] {
			c.From = into
		}
		if gone[c.To] {
			c.To = into
		}
		if c.From == c.To {
			continue
		}
		k := c.From + ">" + c.To + ">" + c.Kind
		if x := byKey[k]; x != nil {
			x.Count += c.Count
			x.Label = mergeLabel(x.Label, c.Label)
			x.Approx = x.Approx && c.Approx
			for _, s := range c.Sites {
				x.Sites = addSite(x.Sites, s)
			}
			if x.Status == "same" {
				x.Status = c.Status
			}
			continue
		}
		byKey[k] = &c
		out = append(out, &c)
	}
	return out
}

// symbolsIn lists a component's changed symbols for its card, the most
// changed first.
func (b *builder) symbolsIn(comp string) []SymRef {
	var out []SymRef
	for _, id := range sortedKeys(b.nodes) {
		n := b.nodes[id]
		if n.Kind != KindSymbol || n.Context || b.component(n.Path) != comp || b.isTest(n.Path) {
			continue
		}
		out = append(out, SymRef{ID: n.ID, Name: n.Label, Status: n.Status, File: n.Path, Line: n.Line, Added: n.Added, Deleted: n.Deleted})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Added+out[i].Deleted > out[j].Added+out[j].Deleted })
	if len(out) > 40 {
		out = out[:40]
	}
	return out
}

func (b *builder) isTest(p string) bool {
	f := b.in.TargetSnap.Files[p]
	if f == nil {
		f = b.in.BaseSnap.Files[p]
	}
	return f != nil && f.Class == model.ClassTest
}

// lineChanged reports whether a target line is inside a changed hunk.
func (b *builder) lineChanged(file string, line int) bool {
	for _, f := range b.files {
		if f.path != file {
			continue
		}
		for _, h := range f.hunks {
			if h.New[0] <= line && line <= h.New[1] {
				return true
			}
		}
	}
	return false
}

func sortedFns(m map[*fn]bool) []*fn {
	out := make([]*fn, 0, len(m))
	for f := range m {
		out = append(out, f)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].key() < out[j].key() })
	return out
}

// ---------- a component's layers ----------

// componentView draws one changed component by layer: its changed classes
// and files, the ones they call or are called by within it, and the
// components and stores they reach outside it.
func (b *builder) componentView(fl *flow, comp string, kinds map[string]string) *Diagram {
	cv := &compView{b: b, fl: fl, comp: comp, kinds: kinds, nodes: map[string]*DNode{}, edges: map[string]*DEdge{}}
	for _, f := range sortedFns(fl.changed) {
		if b.component(f.file) == comp {
			cv.fnEdges(f)
		}
	}
	for _, fi := range b.files {
		if fi.code() && b.component(fi.path) == comp {
			cv.changedFile(fi)
		}
	}
	d := &Diagram{Nodes: []*DNode{}, Edges: []*DEdge{}}
	for _, id := range sortedKeys(cv.nodes) {
		d.Nodes = append(d.Nodes, cv.nodes[id])
	}
	for _, k := range sortedKeys(cv.edges) {
		d.Edges = append(d.Edges, cv.edges[k])
	}
	return d
}

type compView struct {
	b     *builder
	fl    *flow
	comp  string
	kinds map[string]string
	nodes map[string]*DNode
	edges map[string]*DEdge
}

// unit is the box a function is drawn in: its class, or its file.
func (cv *compView) unit(f *fn) *DNode {
	if cv.b.component(f.file) != cv.comp {
		c := cv.b.component(f.file)
		id := "c:" + c
		if n := cv.nodes[id]; n != nil {
			return n
		}
		n := &DNode{ID: id, Label: componentLabel(c), Kind: orDefault(cv.kinds[c], "package"), Status: "context", Path: c, Drill: id, Layer: "Outside"}
		cv.nodes[id] = n
		return n
	}
	id, label := "k:"+f.file+"#"+f.container, f.container
	if f.container == "" || f.lang == "typescript" {
		id, label = "k:"+f.file, strings.TrimSuffix(path.Base(f.file), path.Ext(f.file))
	}
	if n := cv.nodes[id]; n != nil {
		return n
	}
	n := &DNode{ID: id, Label: clipWords(label, 5), Kind: "class", Layer: cv.b.layerOf(label, f.file), Status: "context", Path: f.file, Line: f.line}
	if f.lang == "typescript" {
		n.Kind = "file"
	}
	if cv.b.inDiff[f.file] {
		n.Status = "changed"
	}
	cv.nodes[id] = n
	return n
}

func (cv *compView) fnEdges(f *fn) {
	from := cv.unit(f)
	from.Status = "changed"
	from.Symbols = appendSym(from.Symbols, SymRef{Name: f.name, Status: "changed", File: f.file, Line: f.line})
	for _, e := range cv.fl.p.edges(f) {
		switch {
		case e.kind == storeKind:
			id := "s:" + e.store
			if cv.nodes[id] == nil {
				cv.nodes[id] = &DNode{ID: id, Label: e.store, Kind: "store", Status: "context", Layer: "Outside"}
			}
			cv.add(from.ID, id, e, e.label)
		case e.to != nil:
			cv.add(from.ID, cv.unit(e.to).ID, e, edgeLabel(e))
		}
	}
	for _, e := range cv.fl.in[f] {
		cv.add(cv.unit(e.from).ID, from.ID, e, edgeLabel(e))
	}
}

func appendSym(list []SymRef, s SymRef) []SymRef {
	for _, x := range list {
		if x.Name == s.Name && x.File == s.File {
			return list
		}
	}
	return append(list, s)
}

func (cv *compView) add(from, to string, e edge, label string) {
	if from == to {
		return
	}
	k := from + ">" + to
	d := cv.edges[k]
	if d == nil {
		d = &DEdge{From: from, To: to, Kind: e.kind, Status: "same", Approx: true}
		cv.edges[k] = d
	}
	d.Count++
	d.Approx = d.Approx && e.approx
	d.Label = mergeLabel(d.Label, label)
	d.Sites = addSite(d.Sites, Site{File: e.from.file, Line: e.line})
	if cv.b.lineChanged(e.from.file, e.line) {
		d.Status = "changed"
	}
}

// changedFile adds the changed types of a file (models, say) that no
// changed function brought in.
func (cv *compView) changedFile(fi *fileInfo) {
	cf := cv.fl.p.file(fi.path)
	if cf == nil {
		return
	}
	for _, t := range cf.types {
		if !cv.b.typeChanged(fi, t) {
			continue
		}
		id := "k:" + fi.path + "#" + t.name
		n := cv.nodes[id]
		if n == nil {
			n = &DNode{ID: id, Label: t.name, Kind: "class", Layer: cv.b.layerOf(t.name, fi.path), Path: fi.path, Line: t.line}
			cv.nodes[id] = n
		}
		n.Status = "changed"
		if fi.fc.Status == "added" {
			n.Status = "added"
		}
		for _, h := range fi.hunks {
			if h.New[0] <= t.end && t.line <= h.New[1] {
				n.Added += h.Added
				n.Deleted += h.Deleted
			}
		}
	}
}

// typeChanged reports whether a hunk of the file falls inside the type.
func (b *builder) typeChanged(fi *fileInfo, t *codeType) bool {
	for _, h := range fi.hunks {
		if h.New[0] <= t.end && t.line <= h.New[1] && h.Added+h.Deleted > 0 {
			return true
		}
	}
	return false
}

func orDefault(s, d string) string {
	if s == "" {
		return d
	}
	return s
}
