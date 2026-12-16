package changemap

import (
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Flow bounds: how far back from a change entrypoints are searched, how
// many functions the search may visit, and the sequence caps.
const (
	MaxFlowDepth     = 6
	maxFlowNodes     = 3000
	MaxParticipants  = 8
	MaxMessages      = 20
	MaxSequenceDepth = 6
	maxSequences     = 80
)

// flow is the part of the call graph that reaches the change: every
// function from which a changed function is reachable within
// MaxFlowDepth calls, with the edges between them.
type flow struct {
	p       *program
	changed map[*fn]bool
	in      map[*fn][]edge // callee → edges from its callers, within the flow
	reach   map[*fn]bool
	dist    map[*fn]int // calls from the function to its nearest change
	entries []*fn
}

func newFlow(p *program, changed []*fn) *flow {
	fl := &flow{p: p, changed: map[*fn]bool{}, in: map[*fn][]edge{}, reach: map[*fn]bool{}, dist: map[*fn]int{}}
	frontier := []*fn{}
	for _, f := range changed {
		if !fl.reach[f] {
			fl.changed[f], fl.reach[f], fl.dist[f] = true, true, 0
			frontier = append(frontier, f)
		}
	}
	for depth := 0; depth < MaxFlowDepth && len(frontier) > 0 && len(fl.reach) < maxFlowNodes; depth++ {
		var next []*fn
		for _, g := range frontier {
			for _, e := range p.callers(g) {
				fl.in[g] = append(fl.in[g], e)
				if !fl.reach[e.from] {
					fl.reach[e.from], fl.dist[e.from] = true, depth+1
					next = append(next, e.from)
				}
			}
		}
		frontier = next
	}
	for f := range fl.reach {
		if k, _ := p.entry(f); k != "" && !fl.rendered(f, k) {
			fl.entries = append(fl.entries, f)
		}
	}
	sort.Slice(fl.entries, func(i, j int) bool { return fl.entries[i].key() < fl.entries[j].key() })
	return fl
}

// rendered reports whether a page is drawn by another page: then it is a
// part of that page, not an entrypoint of its own.
func (fl *flow) rendered(f *fn, kind string) bool {
	if kind != "page" {
		return false
	}
	for _, e := range fl.p.callers(f) {
		if k, _ := fl.p.entry(e.from); k == "page" || matchesAny(fl.p.cfg.Entrypoints.Pages, e.from.file) {
			return true
		}
	}
	return false
}

// toward are a function's edges that step closer to a change (or, from a
// change, to another change), plus the store accesses of functions next to
// a change: the shortest paths, without side branches.
func (fl *flow) toward(f *fn) []edge {
	var out []edge
	d := fl.dist[f]
	for _, e := range fl.p.edges(f) {
		switch {
		case e.kind == storeKind:
			if d <= 1 {
				out = append(out, e)
			}
		case e.to != nil && fl.reach[e.to]:
			closer := fl.dist[e.to] < d
			changeToChange := d == 0 && fl.dist[e.to] == 0
			if closer || changeToChange {
				out = append(out, e)
			}
		}
	}
	return out
}

// reached counts the changed functions reachable from f in the flow.
func (fl *flow) reached(f *fn) (int, bool) {
	seen := map[*fn]bool{f: true}
	stack, n, approx := []*fn{f}, 0, false
	for len(stack) > 0 {
		g := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if fl.changed[g] {
			n++
		}
		for _, e := range fl.toward(g) {
			if e.to != nil && !seen[e.to] {
				seen[e.to] = true
				approx = approx || e.approx
				stack = append(stack, e.to)
			}
		}
	}
	return n, approx
}

// entrypoints ranks the flow's entrypoints by the changed functions they
// reach.
func (b *builder) entrypoints(fl *flow) []*Entrypoint {
	var out []*Entrypoint
	for _, f := range fl.entries {
		kind, name := fl.p.entry(f)
		n, approx := fl.reached(f)
		if n == 0 {
			continue
		}
		out = append(out, &Entrypoint{ID: "e:" + f.key(), Kind: kind, Name: clipWords(name, 5), Component: b.component(f.file),
			File: f.file, Line: f.line, Reaches: n, Changed: fl.changed[f], Approx: approx})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Reaches != out[j].Reaches {
			return out[i].Reaches > out[j].Reaches
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// ---------- sequences ----------

type seqBuilder struct {
	fl          *flow
	b           *builder
	byComponent bool
	seq         *Sequence
	parts       map[string]*Participant
	seen        map[*fn]bool
	cut         int
	// internalOutcomes lets an entrypoint's folded store steps show; they
	// go first when participants overflow.
	internalOutcomes bool
}

// sequence draws the calls from an entrypoint to the changes it reaches:
// paths that reach no change are left out, a run of unchanged calls that
// only passes through is one "…" step, depth is capped, and past
// MaxParticipants the participants merge into their components.
func (b *builder) sequence(fl *flow, entry *fn) *Sequence {
	for _, try := range []struct{ byComponent, internalOutcomes bool }{{false, true}, {false, false}, {true, true}} {
		s := b.sequenceBy(fl, entry, try.byComponent, try.internalOutcomes)
		if len(s.Participants) <= MaxParticipants || try.byComponent {
			return s
		}
	}
	return nil
}

func (b *builder) sequenceBy(fl *flow, entry *fn, byComponent, internalOutcomes bool) *Sequence {
	sb := &seqBuilder{fl: fl, b: b, byComponent: byComponent, internalOutcomes: internalOutcomes,
		seq:   &Sequence{ByComponent: byComponent, Participants: []*Participant{}, Messages: []*Message{}},
		parts: map[string]*Participant{}, seen: map[*fn]bool{entry: true}}
	sb.participant(entry)
	sb.walk(entry, 0)
	sb.seq.Cut = sb.cut
	return sb.seq
}

func (sb *seqBuilder) walk(f *fn, depth int) {
	for _, e := range sb.fl.toward(f) {
		if len(sb.seq.Messages) >= MaxMessages {
			sb.cut++
			continue
		}
		target, hidden := sb.passThrough(e)
		from := sb.participant(f)
		var to *Participant
		if e.kind == storeKind {
			to = sb.store(e.store)
		} else {
			to = sb.participant(target)
		}
		changed := target != nil && sb.fl.changed[target]
		if from == to && !changed && e.kind == callKind && hidden == 0 {
			sb.descend(target, depth) // an internal step: its calls show, it does not
			continue
		}
		m := &Message{From: from.ID, To: to.ID, Label: sb.label(e, target, hidden), Kind: e.kind, Approx: e.approx, Alts: e.alts,
			Collapsed: hidden, Changed: changed, Depth: depth, Site: Site{File: f.file, Line: e.line}}
		if target != nil {
			m.Target = &Site{File: target.file, Line: target.line}
		}
		if from != to {
			m.Returns = returnLabel(e)
		}
		if sb.repeat(m) || sb.foldSelf(m) {
			sb.descend(target, depth)
			continue
		}
		sb.seq.Messages = append(sb.seq.Messages, m)
		sb.descend(target, depth)
	}
	if sb.fl.changed[f] {
		sb.outcomes(f, depth)
	}
}

// repeat folds a message into the one before when it is the same call.
func (sb *seqBuilder) repeat(m *Message) bool {
	n := len(sb.seq.Messages)
	if n == 0 {
		return false
	}
	last := sb.seq.Messages[n-1]
	if last.From != m.From || last.To != m.To || last.Label != m.Label || last.Depth != m.Depth {
		return false
	}
	last.Repeat = max(last.Repeat, 1) + 1
	return true
}

// foldSelf folds a call a participant makes on itself into the self call
// just before it: a run of internal helpers reads as one step.
func (sb *seqBuilder) foldSelf(m *Message) bool {
	n := len(sb.seq.Messages)
	if n == 0 || m.From != m.To || m.Kind != callKind {
		return false
	}
	last := sb.seq.Messages[n-1]
	if last.From != m.From || last.To != m.To || last.Kind != callKind || last.Depth != m.Depth {
		return false
	}
	if len(last.Also) == 0 {
		last.Also = []Step{{Label: last.Label, Site: last.Site}}
	}
	last.Also = append(last.Also, Step{Label: m.Label, Site: m.Site})
	last.Changed = last.Changed || m.Changed
	last.Label = clipWords(last.Also[0].Label+", "+last.Also[1].Label, 4)
	if extra := len(last.Also) - 2; extra > 0 {
		last.Label += " +" + strconv.Itoa(extra)
	}
	return true
}

var (
	// a verb is a whole word: Save or SaveTeam, not Saved
	writeVerb = regexp.MustCompile(`^(?:use)?(?i:update|set|save|create|delete|remove|add|send|publish|patch|upsert|post|put|clear|assign|invalidate|insert|write|store|replace|mark|enqueue|schedule|notify|submit|cancel|reset|toggle|approve|reject|unassign|move|copy|upload|import|export|sync)(?:[A-Z]|$)`)
	readVerb  = regexp.MustCompile(`^(?:use)?(?i:get|load|query|fetch|find|read|list|search|lookup|select|count|to|as|parse|map|build|compute|calculate|format)([A-Z]\w*)$`)
)

// returnLabel is what a call hands back, when its result is used and it
// is not a write: its type argument (Load<Agency>), else its name without
// the read verb (GetTeamsForAgency: TeamsForAgency), else the name it is
// bound to, else its own name.
func returnLabel(e edge) string {
	name := strings.TrimSuffix(e.name, "Async")
	if !e.used || e.kind == eventKind || writeVerb.MatchString(name) {
		return ""
	}
	switch m := readVerb.FindStringSubmatch(name); {
	case e.typeArg != "":
		return e.typeArg
	case m != nil:
		return m[1]
	case e.bound != "" && e.bound != "_":
		return e.bound
	}
	return name
}

// MaxOutcomeDepth bounds the search for what a changed function ends in.
const MaxOutcomeDepth = 5

// outcomes adds, for a changed function, one folded step to each external
// service its other calls end in (an email sender, say): what the change
// leads to, past the change itself.
func (sb *seqBuilder) outcomes(f *fn, depth int) {
	type hop struct {
		f *fn
		d int
	}
	seen, queue := map[*fn]bool{f: true}, []hop{{f, 0}}
	found := map[string]bool{}
	k, _ := sb.fl.p.entry(f)
	nearTop := k != "" || depth <= 1
	ownStores := sb.internalOutcomes && nearTop // an entrypoint's own stores show too
	for len(queue) > 0 && len(seen) < 300 {
		h := queue[0]
		queue = queue[1:]
		for _, e := range sb.fl.p.edges(h.f) {
			known := sb.parts["s:"+e.store] != nil && nearTop // adds no participant
			shown := sb.external(e.store) || ownStores || known
			if e.kind == storeKind && h.d > 0 && shown && !found[e.store] {
				found[e.store] = true
				if len(sb.seq.Messages) >= MaxMessages {
					sb.cut++
					continue
				}
				from := sb.participant(f)
				sb.seq.Messages = append(sb.seq.Messages, &Message{From: from.ID, To: sb.store(e.store).ID, Label: clipWords("… "+e.label, 5), Kind: storeKind,
					Collapsed: h.d, Depth: depth, Site: Site{File: e.from.file, Line: e.line}, Approx: e.approx})
			}
			if e.to != nil && !seen[e.to] && h.d+1 < MaxOutcomeDepth && e.kind == callKind {
				seen[e.to] = true
				queue = append(queue, hop{e.to, h.d + 1})
			}
		}
	}
}

func (sb *seqBuilder) external(store string) bool {
	for _, s := range sb.fl.p.cfg.Stores {
		if s.Name == store {
			return s.Kind == "external"
		}
	}
	return false
}

func (sb *seqBuilder) descend(target *fn, depth int) {
	if target == nil || sb.seen[target] || depth+1 >= MaxSequenceDepth {
		return
	}
	sb.seen[target] = true
	sb.walk(target, depth+1)
}

// passThrough skips a run of unchanged functions that each make exactly one
// call within the flow, returning where the run ends and its length.
func (sb *seqBuilder) passThrough(e edge) (*fn, int) {
	t, hidden := e.to, 0
	for t != nil && !sb.fl.changed[t] && hidden < 4 {
		k, _ := sb.fl.p.entry(t)
		next := sb.fl.toward(t)
		if k != "" || len(next) != 1 || next[0].kind != callKind || next[0].to == nil || sb.seen[next[0].to] {
			break
		}
		t, hidden = next[0].to, hidden+1
	}
	return t, hidden
}

func (sb *seqBuilder) label(e edge, target *fn, hidden int) string {
	var l string
	switch e.kind {
	case httpKind:
		l = "HTTP " + e.label
	case eventKind:
		l = "event " + e.label
	case storeKind:
		l = e.label
	default:
		l = e.label
	}
	if hidden > 0 && target != nil {
		l = "… " + target.name
	}
	if e.approx {
		l = "≈ " + l
	}
	return clipWords(l, 5)
}

func (sb *seqBuilder) participant(f *fn) *Participant {
	comp := sb.b.component(f.file)
	id, label, kind := "p:"+f.file+"#"+f.container, f.container, "class"
	if f.lang == "typescript" || f.container == "" {
		id, label, kind = "p:"+f.file, path.Base(f.file), "file"
	}
	if sb.byComponent {
		id, label, kind = "c:"+comp, componentLabel(comp), "component"
	}
	if pt, ok := sb.parts[id]; ok {
		if sb.fl.changed[f] {
			pt.Status = "changed"
		}
		return pt
	}
	pt := &Participant{ID: id, Label: clipWords(label, 5), Kind: kind, Component: comp, Status: "context", File: f.file, Line: f.line}
	if sb.byComponent {
		pt.File, pt.Line = "", 0
	}
	if sb.fl.changed[f] || sb.b.fileChanged(f.file) && !sb.byComponent {
		pt.Status = "changed"
	}
	sb.parts[id] = pt
	sb.seq.Participants = append(sb.seq.Participants, pt)
	return pt
}

func (sb *seqBuilder) store(name string) *Participant {
	id := "s:" + name
	if pt, ok := sb.parts[id]; ok {
		return pt
	}
	pt := &Participant{ID: id, Label: name, Kind: "store", Status: "context"}
	sb.parts[id] = pt
	sb.seq.Participants = append(sb.seq.Participants, pt)
	return pt
}
