package changemap

import (
	"regexp"
	"sort"
	"strings"
)

// ERD bounds: the entities drawn, and the columns a context entity shows.
const (
	MaxEntities    = 12
	contextColumns = 6
	maxReverseRefs = 4
)

type erdBuilder struct {
	b        *builder
	p, pb    *program // target and base
	entities map[string]*Entity
	order    []string
	rels     map[string]*Relation
}

// erd lists the data shapes the change reshapes (classes and records made
// mostly of properties) with each column's change, and one hop of
// relations: property types, types that hold them, and *Id names (≈).
func (b *builder) erd(p, pb *program) *ERD {
	eb := &erdBuilder{b: b, p: p, pb: pb, entities: map[string]*Entity{}, rels: map[string]*Relation{}}
	for _, fi := range b.files {
		if fi.code() && langOf(b.in.TargetSnap, fi.path)+langOf(b.in.BaseSnap, fi.oldPath) != "" {
			eb.changedFile(fi)
		}
	}
	eb.rank()
	changed := append([]string{}, eb.order...)
	for _, id := range changed {
		eb.relations(eb.entities[id])
	}
	out := &ERD{Entities: []*Entity{}, Relations: []*Relation{}}
	for _, id := range eb.order {
		e := eb.entities[id]
		trimColumns(e)
		out.Entities = append(out.Entities, e)
	}
	for _, k := range sortedKeys(eb.rels) {
		r := eb.rels[k]
		if eb.entities[r.From] != nil && eb.entities[r.To] != nil {
			out.Relations = append(out.Relations, r)
		}
	}
	return out
}

// isData: a type made mostly of properties, or any type with properties
// in the Models layer (an entity with a few methods is still data).
func (eb *erdBuilder) isData(t *codeType) bool {
	return isData(t) || t != nil && t.kind != "interface" && len(t.props) > 0 && eb.b.layerOf(t.name, t.file) == "Models"
}

func isData(t *codeType) bool {
	if t == nil || t.kind == "interface" || len(t.props) == 0 {
		return false
	}
	methods := 0
	for _, m := range t.methods {
		if m.name != "ctor" {
			methods++
		}
	}
	return methods*2 <= len(t.props)
}

func (eb *erdBuilder) changedFile(fi *fileInfo) {
	var now, was []*codeType
	if cf := eb.p.file(fi.path); cf != nil && fi.fc.Status != "deleted" {
		now = cf.types
	}
	if cf := eb.pb.file(fi.oldPath); cf != nil && fi.fc.Status != "added" {
		was = cf.types
	}
	byName := map[string]*codeType{}
	for _, t := range was {
		byName[t.name] = t
	}
	seen := map[string]bool{}
	for _, t := range now {
		seen[t.name] = true
		if eb.isData(t) || eb.isData(byName[t.name]) {
			eb.diff(t, byName[t.name], fi.path)
		}
	}
	for _, t := range was {
		if !seen[t.name] && eb.isData(t) {
			eb.diff(nil, t, fi.oldPath)
		}
	}
}

// diff compares a type's properties at base and target; an unchanged
// shape is not an entity.
func (eb *erdBuilder) diff(now, was *codeType, file string) {
	t := now
	if t == nil {
		t = was
	}
	e := &Entity{ID: t.name, Label: t.name, File: file, Line: t.line, Columns: []*Column{}}
	switch {
	case was == nil:
		e.Status = "added"
	case now == nil:
		e.Status = "deleted"
	default:
		e.Status = "changed"
	}
	e.Columns = diffColumns(now, was)
	shapeChanged := e.Status != "changed"
	for _, c := range e.Columns {
		shapeChanged = shapeChanged || c.Status != "same"
	}
	if !shapeChanged || eb.entities[e.ID] != nil {
		return
	}
	eb.entities[e.ID] = e
	eb.order = append(eb.order, e.ID)
}

// rank keeps the changed entities most worth drawing: data-layer types
// (by the Models layer) first, then the most changed columns, leaving room
// for related context entities.
func (eb *erdBuilder) rank() {
	score := func(id string) (int, int) {
		e := eb.entities[id]
		n := 0
		for _, c := range e.Columns {
			if c.Status != "same" {
				n++
			}
		}
		layer := 1
		if eb.b.layerOf(e.Label, e.File) == "Models" {
			layer = 0
		}
		return layer, -n
	}
	sort.SliceStable(eb.order, func(i, j int) bool {
		li, ni := score(eb.order[i])
		lj, nj := score(eb.order[j])
		if li != lj {
			return li < lj
		}
		return ni < nj
	})
	keep := MaxEntities * 2 / 3
	if len(eb.order) > keep {
		for _, id := range eb.order[keep:] {
			delete(eb.entities, id)
		}
		eb.order = eb.order[:keep]
	}
}

// MaxColumns is the most columns a changed entity shows: its changed ones
// first, then the others in order, with the rest counted.
const MaxColumns = 12

func trimColumns(e *Entity) {
	if len(e.Columns) <= MaxColumns || e.Status == "context" {
		return
	}
	keep := map[*Column]bool{}
	for _, c := range e.Columns {
		if c.Status != "same" && len(keep) < MaxColumns {
			keep[c] = true
		}
	}
	for _, c := range e.Columns {
		if len(keep) >= MaxColumns {
			break
		}
		keep[c] = true
	}
	var cols []*Column
	for _, c := range e.Columns {
		if keep[c] {
			cols = append(cols, c)
		}
	}
	e.Hidden += len(e.Columns) - len(cols)
	e.Columns = cols
}

// diffColumns lists the target's properties with their change, then the
// base's removed ones.
func diffColumns(now, was *codeType) []*Column {
	old := map[string]*codeProp{}
	if was != nil {
		for _, p := range was.props {
			old[p.name] = p
		}
	}
	cols := []*Column{}
	if now != nil {
		for _, p := range now.props {
			cols = append(cols, column(p, old[p.name], was == nil))
			delete(old, p.name)
		}
	}
	if was != nil {
		for _, p := range was.props {
			if old[p.name] != nil {
				cols = append(cols, &Column{Name: p.name, Type: p.typ, Status: "removed", Key: refKey(p)})
			}
		}
	}
	return cols
}

// column is a target property against its base one (o nil: none).
func column(p, o *codeProp, newType bool) *Column {
	c := &Column{Name: p.name, Type: p.typ, Line: p.line, Status: "same", Key: refKey(p)}
	newlyObsolete := obsolete(p) && (o == nil || !obsolete(o))
	switch {
	case newType || o == nil:
		c.Status = "added"
	case o.typ != p.typ:
		c.Status, c.Was = "changed", o.typ
	case newlyObsolete:
		c.Status = "obsolete"
	case obsolete(p):
		c.Type += " (obsolete)"
	}
	return c
}

func obsolete(p *codeProp) bool {
	for _, a := range p.attrs {
		if a.name == "Obsolete" {
			return true
		}
	}
	return false
}

func refKey(p *codeProp) string {
	if len(p.name) > 2 && strings.HasSuffix(p.name, "Id") {
		return "ref"
	}
	return ""
}

var collectionRe = regexp.MustCompile(`^(?:I?List|I?Collection|IEnumerable|IReadOnlyList|IReadOnlyCollection|HashSet|ISet|ImmutableList|ImmutableArray)<(.+)>$`)

// elemType is a property type's element type and whether it is a
// collection: List<T>, T[], Dictionary<K, V> (V), T?.
func elemType(t string) (string, bool) {
	t = strings.TrimSuffix(strings.TrimSpace(t), "?")
	if strings.HasSuffix(t, "[]") {
		return lastIdent(strings.TrimSuffix(t, "[]")), true
	}
	if m := collectionRe.FindStringSubmatch(t); m != nil {
		return lastIdent(m[1]), true
	}
	if strings.HasPrefix(t, "Dictionary<") || strings.HasPrefix(t, "IDictionary<") || strings.HasPrefix(t, "IReadOnlyDictionary<") {
		inner := t[strings.IndexByte(t, '<')+1 : len(t)-1]
		if i := strings.LastIndexByte(inner, ','); i >= 0 {
			return lastIdent(strings.TrimSpace(inner[i+1:])), true
		}
	}
	return lastIdent(t), false
}

func (eb *erdBuilder) dataType(name string) *codeType {
	for _, t := range eb.p.typesNamed(name) {
		if eb.isData(t) {
			return t
		}
	}
	return nil
}

// relations adds one hop around a changed entity.
func (eb *erdBuilder) relations(e *Entity) {
	for _, c := range e.Columns {
		if c.Status == "removed" {
			continue
		}
		if el, many := elemType(c.Type); el != e.ID {
			if t := eb.dataType(el); t != nil {
				eb.relate(e.ID, t, c.Name, cardOf(many), false, Site{File: e.File, Line: c.Line})
			}
		}
		if c.Key == "ref" {
			if t := eb.dataType(strings.TrimSuffix(c.Name, "Id")); t != nil && t.name != e.ID {
				eb.relate(e.ID, t, c.Name, "one", true, Site{File: e.File, Line: c.Line})
			}
		}
	}
	eb.holders(e)
}

func cardOf(many bool) string {
	if many {
		return "many"
	}
	return "one"
}

// holders are the data types with a property of the entity's type.
func (eb *erdBuilder) holders(e *Entity) {
	n := 0
	for _, cf := range eb.p.filesNaming("csharp", []string{e.ID}, maxCallerFiles) {
		for _, t := range cf.types {
			if eb.isData(t) && t.name != e.ID {
				n += eb.holds(t, e.ID, cf.path)
			}
		}
		if n >= maxReverseRefs {
			return
		}
	}
}

// holds relates each property of t whose type is the entity's.
func (eb *erdBuilder) holds(t *codeType, entity, file string) int {
	n := 0
	for _, p := range t.props {
		if el, many := elemType(p.typ); el == entity {
			eb.relateFrom(t, entity, p.name, cardOf(many), Site{File: file, Line: p.line})
			n++
		}
	}
	return n
}

func (eb *erdBuilder) relate(from string, to *codeType, via, card string, approx bool, site Site) {
	if !eb.context(to) {
		return
	}
	eb.rels[from+">"+to.name+">"+via] = &Relation{From: from, To: to.name, Via: via, Card: card, Approx: approx, Site: site}
}

func (eb *erdBuilder) relateFrom(from *codeType, to, via, card string, site Site) {
	if !eb.context(from) {
		return
	}
	eb.rels[from.name+">"+to+">"+via] = &Relation{From: from.name, To: to, Via: via, Card: card, Site: site}
}

// context adds an unchanged related type, with a few of its columns.
func (eb *erdBuilder) context(t *codeType) bool {
	if eb.entities[t.name] != nil {
		return true
	}
	if len(eb.order) >= MaxEntities {
		return false
	}
	e := &Entity{ID: t.name, Label: t.name, Status: "context", File: t.file, Line: t.line, Columns: []*Column{}}
	for i, p := range t.props {
		if i >= contextColumns {
			e.Hidden = len(t.props) - contextColumns
			break
		}
		e.Columns = append(e.Columns, &Column{Name: p.name, Type: p.typ, Status: "same", Key: refKey(p), Line: p.line})
	}
	eb.entities[t.name] = e
	eb.order = append(eb.order, t.name)
	return true
}

// ---------- fan-out ----------

// MinFanOut is how many changed files must call a changed function for it
// to get a fan-out table.
const MinFanOut = 4

// fanOut lists changed functions called from MinFanOut or more changed
// files, with each changed call site's line before and after.
func (b *builder) fanOut(fl *flow) []*FanOut {
	var out []*FanOut
	for _, g := range sortedFns(fl.changed) {
		var rows []*FanOutRow
		files := map[string]bool{}
		for _, e := range fl.in[g] {
			if e.kind != callKind || !b.lineChanged(e.from.file, e.line) {
				continue
			}
			files[e.from.file] = true
			before, after, status := b.siteLines(e.from.file, e.line)
			rows = append(rows, &FanOutRow{Caller: e.from.label(), Site: Site{File: e.from.file, Line: e.line}, Before: before, After: after, Status: status, Approx: e.approx})
		}
		if len(files) < MinFanOut {
			continue
		}
		sort.SliceStable(rows, func(i, j int) bool {
			if rows[i].Site.File != rows[j].Site.File {
				return rows[i].Site.File < rows[j].Site.File
			}
			return rows[i].Site.Line < rows[j].Site.Line
		})
		out = append(out, &FanOut{Symbol: g.label(), File: g.file, Line: g.line, Rows: rows})
	}
	sort.SliceStable(out, func(i, j int) bool { return len(out[i].Rows) > len(out[j].Rows) })
	if len(out) > 6 {
		out = out[:6]
	}
	return out
}

// siteLines is a changed line's text and, when its hunk replaced lines,
// the old line at the same offset.
func (b *builder) siteLines(file string, line int) (before, after, status string) {
	for _, fi := range b.files {
		if fi.path != file {
			continue
		}
		after = lineText(fi.newLines, line)
		for _, h := range fi.hunks {
			if h.New[0] <= line && line <= h.New[1] {
				if h.Old[1] < h.Old[0] {
					return "", after, "added"
				}
				off := min(line-h.New[0], h.Old[1]-h.Old[0])
				return lineText(fi.oldLines, h.Old[0]+off), after, "changed"
			}
		}
	}
	return "", after, "same"
}

func lineText(lines [][]byte, n int) string {
	if n < 1 || n > len(lines) {
		return ""
	}
	s := strings.TrimSpace(string(lines[n-1]))
	if len(s) > 140 {
		s = s[:140] + "…"
	}
	return s
}
