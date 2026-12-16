package changemap

// Views are the hand-shaped diagrams of a change, each made for one shape
// of change: the architecture it touches, a sequence from an entrypoint it
// reaches, the data it reshapes, and the call sites one changed symbol
// fans out to. Every node, message and column cites its source.
type Views struct {
	Architecture *Diagram             `json:"architecture"`
	Components   map[string]*Diagram  `json:"components"` // component id → its layers
	Entrypoints  []*Entrypoint        `json:"entrypoints"`
	Sequences    map[string]*Sequence `json:"sequences"` // entrypoint id → sequence
	ERD          *ERD                 `json:"erd"`
	FanOut       []*FanOut            `json:"fanOut"`
	Shapes       map[string][]string  `json:"shapes"` // cluster or fold id → its shapes, best first
	Notes        []string             `json:"notes"`
}

// Diagram is a box-and-arrow view: the architecture, or one component's
// layers.
type Diagram struct {
	Nodes  []*DNode `json:"nodes"`
	Edges  []*DEdge `json:"edges"`
	Merged int      `json:"merged,omitempty"` // components folded into "others" nodes to keep the first screen small
}

// DNode is a component, store, or (in a component's view) a class or file.
type DNode struct {
	ID      string   `json:"id"`
	Label   string   `json:"label"`
	Kind    string   `json:"kind"`            // service, app, package, store, others; or a layer's class or file
	Layer   string   `json:"layer,omitempty"` // in a component view
	Status  string   `json:"status"`          // changed, added, deleted, context
	Added   int      `json:"added"`
	Deleted int      `json:"deleted"`
	Path    string   `json:"path,omitempty"`
	Line    int      `json:"line,omitempty"`
	Drill   string   `json:"drill,omitempty"` // the component view it opens
	Symbols []SymRef `json:"symbols,omitempty"`
	Members []string `json:"members,omitempty"` // an "others" node's components
	Groups  []string `json:"groups,omitempty"`  // clusters and folds
}

// SymRef is a changed symbol on a card.
type SymRef struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Status  string `json:"status"`
	File    string `json:"file"`
	Line    int    `json:"line"`
	Added   int    `json:"added"`
	Deleted int    `json:"deleted"`
}

// DEdge is a runtime link, a call between components, or a store access.
type DEdge struct {
	From   string `json:"from"`
	To     string `json:"to"`
	Kind   string `json:"kind"` // http, event, call, store
	Label  string `json:"label"`
	Status string `json:"status"` // added, removed, changed, same
	Approx bool   `json:"approx,omitempty"`
	Count  int    `json:"count"`
	Sites  []Site `json:"sites"`
}

// Entrypoint is where the code is entered and whose forward calls reach
// changed code.
type Entrypoint struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"` // http, event, queue, page, timer, migration, ...
	Name      string `json:"name"`
	Component string `json:"component"`
	File      string `json:"file"`
	Line      int    `json:"line"`
	Reaches   int    `json:"reaches"` // changed functions reached
	Changed   bool   `json:"changed"` // the entrypoint itself changed
	Approx    bool   `json:"approx,omitempty"`
}

// Sequence is the calls from one entrypoint to the changes it reaches.
type Sequence struct {
	Participants []*Participant `json:"participants"`
	Messages     []*Message     `json:"messages"`
	ByComponent  bool           `json:"byComponent,omitempty"` // participants merged to their components
	Cut          int            `json:"cut,omitempty"`         // messages left out past the cap
}

type Participant struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	Kind      string `json:"kind"` // class, file, component, store, client
	Component string `json:"component"`
	Status    string `json:"status"`
	File      string `json:"file,omitempty"`
	Line      int    `json:"line,omitempty"`
}

type Message struct {
	From      string `json:"from"`
	To        string `json:"to"`
	Label     string `json:"label"`
	Kind      string `json:"kind"` // call, http, event, store
	Approx    bool   `json:"approx,omitempty"`
	Alts      int    `json:"alts,omitempty"`
	Collapsed int    `json:"collapsed,omitempty"` // unchanged calls folded into this step
	Repeat    int    `json:"repeat,omitempty"`    // the same call made this many times in a row
	// Returns is what comes back to the caller when the call's result is
	// used and the call is not a write: drawn as a dashed return arrow.
	Returns string `json:"returns,omitempty"`
	// Also are the further calls a participant makes on itself, folded into
	// this message (a run of internal helpers).
	Also    []Step `json:"also,omitempty"`
	Changed bool   `json:"changed,omitempty"` // it reaches a changed function
	Depth   int    `json:"depth"`
	Site    Site   `json:"site"`
	Target  *Site  `json:"target,omitempty"`
}

// ERD is the changed data shapes and their one-hop relations.
// Step is one folded call: its callee and call site.
type Step struct {
	Label string `json:"label"`
	Site  Site   `json:"site"`
}

type ERD struct {
	Entities  []*Entity   `json:"entities"`
	Relations []*Relation `json:"relations"`
}

type Entity struct {
	ID      string    `json:"id"`
	Label   string    `json:"label"`
	Status  string    `json:"status"` // added, changed, deleted, context
	File    string    `json:"file"`
	Line    int       `json:"line"`
	Columns []*Column `json:"columns"`
	Hidden  int       `json:"hidden,omitempty"` // unchanged columns of a context entity left out
}

type Column struct {
	Name   string `json:"name"`
	Type   string `json:"type"`
	Was    string `json:"was,omitempty"` // the type at base, when it changed
	Status string `json:"status"`        // added, removed, changed, obsolete, same
	Key    string `json:"key,omitempty"` // ref: an *Id column
	Line   int    `json:"line,omitempty"`
}

type Relation struct {
	From   string `json:"from"`
	To     string `json:"to"`
	Via    string `json:"via"`
	Card   string `json:"card"` // one, many
	Approx bool   `json:"approx,omitempty"`
	Site   Site   `json:"site"`
}

// FanOut is a changed function called from many changed files: each call
// site with its line before and after the change.
type FanOut struct {
	Symbol string       `json:"symbol"`
	File   string       `json:"file"`
	Line   int          `json:"line"`
	Rows   []*FanOutRow `json:"rows"`
}

type FanOutRow struct {
	Caller string `json:"caller"`
	Site   Site   `json:"site"`
	Before string `json:"before,omitempty"`
	After  string `json:"after"`
	Status string `json:"status"` // added, changed, same
	Approx bool   `json:"approx,omitempty"`
}

var viewNotes = []string{
	"Calls are read from the syntax tree, not type-checked: a call resolves through its receiver's declared type (a local, parameter, field or constructor parameter) and the classes implementing that type; otherwise by name within the unit graph, drawn dashed and marked ≈.",
	"Sequences keep only the paths that reach a changed function, fold a run of unchanged pass-through calls into one … step, cap depth and messages, and merge participants into components past 8.",
	"Stores, entrypoint kinds and layers come from the map configuration (map.stores, map.entrypoints, map.layers); runtime links from map.wiring.",
}

// views builds the diagrams from the target and base code.
func (b *builder) views() *Views {
	p, pb := newProgram(b.in.TargetSnap, b.in.Map), newProgram(b.in.BaseSnap, b.in.Map)
	fl := newFlow(p, b.changedFns(p))
	v := &Views{Components: map[string]*Diagram{}, Sequences: map[string]*Sequence{}, Shapes: map[string][]string{}, Notes: viewNotes}
	v.Architecture = b.architecture(fl)
	kinds := b.componentKinds(p)
	for _, comp := range b.changedComponents() {
		v.Components["c:"+comp] = b.componentView(fl, comp, kinds)
	}
	v.Entrypoints = b.entrypoints(fl)
	byID := map[string]*fn{}
	for _, f := range fl.entries {
		byID["e:"+f.key()] = f
	}
	for i, e := range v.Entrypoints {
		if i >= maxSequences {
			break
		}
		v.Sequences[e.ID] = b.sequence(fl, byID[e.ID])
	}
	v.ERD = b.erd(p, pb)
	v.FanOut = append([]*FanOut{}, b.fanOut(fl)...)
	v.Shapes = b.shapes(v)
	return v
}

// changedFns are the functions the change adds or edits, outside tests.
func (b *builder) changedFns(p *program) []*fn {
	var out []*fn
	for i := range b.in.Change.Symbols {
		sc := &b.in.Change.Symbols[i]
		if sc.Target == nil || sc.Status == "formatting_only" || sc.Status == "deleted" {
			continue
		}
		if sc.Target.Kind != "method" && sc.Target.Kind != "function" {
			continue
		}
		if f := b.in.TargetSnap.Files[sc.Target.File]; f == nil || !codeClass(f.Class) {
			continue
		}
		if g := p.fnFor(sc.Target); g != nil && b.realChange(g) {
			out = append(out, g)
		}
	}
	return out
}

// realChange reports whether a function holds a hunk no fold explains: a
// relabel, move or format change alone is not a change a flow follows.
func (b *builder) realChange(g *fn) bool {
	folds := map[string]bool{}
	for _, fo := range b.m.Folds {
		folds[fo.ID] = true
	}
	for _, fi := range b.files {
		if fi.path != g.file {
			continue
		}
		for _, h := range fi.hunks {
			if h.New[0] <= g.end && g.line <= max(h.New[1], h.New[0]) && !folds[h.Owner] {
				return true
			}
		}
	}
	return false
}

func (b *builder) changedComponents() []string {
	seen := map[string]bool{}
	for _, f := range b.files {
		if f.code() {
			seen[b.component(f.path)] = true
		}
	}
	return sortedSet(seen)
}

// shapes tags each cluster and fold with the views that show it: a
// sequence reaches its changes, the ERD holds its data, a fan-out table
// its call sites; folds by their kind.
func (b *builder) shapes(v *Views) map[string][]string {
	tags := fileShapes(v)
	out := map[string][]string{}
	for _, g := range b.m.Folds {
		out[g.ID] = []string{foldShape(g.Kind)}
	}
	for _, g := range b.m.Clusters {
		out[g.ID] = b.clusterShapes(g, tags)
	}
	return out
}

// fileShapes tags the files each view shows changed.
func fileShapes(v *Views) map[string]map[string]bool {
	tags := map[string]map[string]bool{}
	add := func(file, shape string) {
		if tags[file] == nil {
			tags[file] = map[string]bool{}
		}
		tags[file][shape] = true
	}
	for _, s := range v.Sequences {
		for _, m := range s.Messages {
			if m.Changed && m.Target != nil {
				add(m.Target.File, "sequence")
			}
		}
	}
	for _, e := range v.ERD.Entities {
		if e.Status != "context" {
			add(e.File, "data")
		}
	}
	for _, fo := range v.FanOut {
		add(fo.File, "fan-out")
		for _, r := range fo.Rows {
			add(r.Site.File, "fan-out")
		}
	}
	return tags
}

// clusterShapes are the views showing any of a cluster's files, else
// "ui" for TypeScript alone, else "local".
func (b *builder) clusterShapes(g *Group, tags map[string]map[string]bool) []string {
	var list []string
	for _, s := range []string{"sequence", "data", "fan-out"} {
		if anyTagged(g.Files, tags, s) {
			list = append(list, s)
		}
	}
	switch {
	case len(list) > 0:
		return list
	case allTS(b, g.Files):
		return []string{"ui"}
	}
	return []string{"local"}
}

func anyTagged(files []string, tags map[string]map[string]bool, shape string) bool {
	for _, f := range files {
		if tags[f][shape] {
			return true
		}
	}
	return false
}

func foldShape(kind string) string {
	switch kind {
	case "relabel":
		return "rename"
	case "formatting":
		return "format"
	case "moved", "renamed":
		return "move"
	}
	return kind
}

func allTS(b *builder, files []string) bool {
	for _, f := range files {
		if langOf(b.in.TargetSnap, f) != "typescript" {
			return false
		}
	}
	return len(files) > 0
}
