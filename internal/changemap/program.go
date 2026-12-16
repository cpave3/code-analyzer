package changemap

import (
	"path"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"unicode"

	"github.com/cameron/code-evaluator/internal/config"
	"github.com/cameron/code-evaluator/internal/index"
	"github.com/cameron/code-evaluator/internal/lang/typescript"
	"github.com/cameron/code-evaluator/internal/model"
)

// Call-graph bounds. A name-only call with more candidates than
// MaxNameCandidates is left out rather than guessed.
const (
	MaxNameCandidates = 4
	maxCallerFiles    = 600 // files read to find the callers of one name
)

// program is a snapshot's code read on demand: files are parsed when a
// question needs them, and every answer is memoised.
type program struct {
	snap      *index.Snapshot
	cfg       config.ChangeMap
	files     map[string]*codeFile
	typeFiles map[string][]string        // type name → declaring files
	fnSyms    map[string][]*model.Symbol // method/function name → declarations
	impls     map[string][]*codeType     // type name → it and the types deriving from it
	out       map[*fn][]edge
	stores    map[string]config.Store // client type → store
	res       *typescript.Resolver
	httpFns   map[string][]*fn // HTTP function name → functions
	subs      map[string][]*fn // event type → subscribers
	events    map[string]bool
	clientRe  *regexp.Regexp
	attrKinds map[string]string // entry attribute → kind
}

// edge is one resolved call from a function: to a function, a store, or
// through runtime wiring (http, event).
type edge struct {
	from   *fn
	to     *fn // nil for a store
	kind   string
	label  string
	store  string
	approx bool // resolved by name only
	alts   int  // candidates of a name-only call
	line   int
	// the call itself: the callee's name, its type argument, and whether
	// and to what its result is bound
	name, typeArg, bound string
	used                 bool
}

// Edge kinds of the call graph.
const (
	callKind  = "call"
	httpKind  = "http"
	eventKind = "event"
	storeKind = "store"
)

func newProgram(s *index.Snapshot, cfg config.ChangeMap) *program {
	p := &program{snap: s, cfg: cfg, files: map[string]*codeFile{}, typeFiles: map[string][]string{}, fnSyms: map[string][]*model.Symbol{},
		impls: map[string][]*codeType{}, out: map[*fn][]edge{}, stores: map[string]config.Store{}, attrKinds: map[string]string{}}
	for _, sym := range s.Symbols {
		f := s.Files[sym.File]
		if f == nil || !codeClass(f.Class) {
			continue
		}
		switch sym.Kind {
		case model.KindType:
			p.typeFiles[sym.Name] = appendNew(p.typeFiles[sym.Name], sym.File)
		case model.KindMethod, model.KindFunction:
			p.fnSyms[sym.Name] = append(p.fnSyms[sym.Name], sym)
		}
	}
	for _, st := range cfg.Stores {
		for _, t := range st.Types {
			p.stores[t] = st
		}
	}
	for a, k := range cfg.Entrypoints.Attributes {
		p.attrKinds[strings.TrimSuffix(a, "Attribute")] = k
	}
	if h := cfg.Wiring.HTTP; h != nil {
		p.clientRe = regexp.MustCompile(h.ClientImport)
	}
	p.events = eventTypes(s, cfg.Wiring.Events)
	return p
}

func (p *program) file(path string) *codeFile {
	if cf, ok := p.files[path]; ok {
		return cf
	}
	cf := p.parse(path)
	p.files[path] = cf
	return cf
}

func (p *program) parse(path string) *codeFile {
	if f := p.snap.Files[path]; f != nil && (codeClass(f.Class) || f.Class == model.ClassTest) {
		return parseCode(p.snap, f)
	}
	return nil
}

// prefetch parses the files not yet read, in parallel.
func (p *program) prefetch(paths []string) {
	var todo []string
	for _, path := range paths {
		if _, ok := p.files[path]; !ok {
			todo = append(todo, path)
		}
	}
	out := make([]*codeFile, len(todo))
	var wg sync.WaitGroup
	sem := make(chan struct{}, runtime.GOMAXPROCS(0))
	for i, path := range todo {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			out[i] = p.parse(path)
		}()
	}
	wg.Wait()
	for i, path := range todo {
		p.files[path] = out[i]
	}
}

func (p *program) resolver() *typescript.Resolver {
	if p.res == nil {
		p.res = typescript.NewResolver(p.snap.Paths, p.snap.Content)
	}
	return p.res
}

// fnFor is the function a symbol declares.
func (p *program) fnFor(sym *model.Symbol) *fn {
	cf := p.file(sym.File)
	if cf == nil {
		return nil
	}
	var best *fn
	for _, f := range cf.fns {
		if f.name == sym.Name && (f.container == sym.Container || sym.Container == "") && f.line <= sym.StartLine && sym.StartLine <= f.end {
			if best == nil || f.line > best.line {
				best = f
			}
		}
	}
	return best
}

// fnAt is the innermost function of a file around a line.
func (p *program) fnAt(path string, line int) *fn {
	cf := p.file(path)
	if cf == nil {
		return nil
	}
	var best *fn
	for _, f := range cf.fns {
		if f.line <= line && line <= f.end && (best == nil || f.line >= best.line) {
			best = f
		}
	}
	return best
}

func (p *program) typesNamed(name string) []*codeType {
	var out []*codeType
	for _, file := range p.typeFiles[name] {
		if cf := p.file(file); cf != nil {
			for _, t := range cf.types {
				if t.name == name {
					out = append(out, t)
				}
			}
		}
	}
	return out
}

// implementers are the types named name and the classes that list it as
// a base, read from the files that name it.
func (p *program) implementers(name string) []*codeType {
	if out, ok := p.impls[name]; ok {
		return out
	}
	out := p.typesNamed(name)
	for _, cf := range p.filesNaming("csharp", []string{name}, maxCallerFiles) {
		for _, t := range cf.types {
			if t.name != name && contains(t.bases, name) {
				out = append(out, t)
			}
		}
	}
	p.impls[name] = out
	return out
}

// edges are a function's resolved calls, memoised.
func (p *program) edges(f *fn) []edge {
	if es, ok := p.out[f]; ok {
		return es
	}
	p.out[f] = nil // a cycle sees no edges while this one resolves
	var out []edge
	for _, c := range f.calls {
		out = append(out, p.resolve(f, c)...)
	}
	for _, n := range f.news {
		if p.events[n.typ] {
			for _, s := range p.subscribers(n.typ) {
				out = append(out, edge{from: f, to: s, kind: eventKind, label: n.typ, line: n.line})
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].line < out[j].line })
	p.out[f] = out
	return out
}

func (p *program) resolve(f *fn, c callSite) []edge {
	if f.lang == "typescript" {
		return p.resolveTS(f, c)
	}
	return p.resolveCS(f, c)
}

// ---------- C# ----------

func (p *program) resolveCS(f *fn, c callSite) []edge {
	at := edge{from: f, kind: callKind, label: c.name, line: c.line, name: c.name, typeArg: c.typeArg, bound: c.bound, used: c.used}
	if c.chained {
		return p.byName(f, c, at)
	}
	typ, static := p.receiverType(f, c.recv)
	if st, ok := p.stores[typ]; ok {
		at.to, at.kind, at.store = nil, storeKind, st.Name
		at.label = strings.TrimSpace(strings.TrimSuffix(c.name, "Async") + " " + c.typeArg)
		return []edge{at}
	}
	switch {
	case c.recv == "": // a call on this
		if ms := p.methods(p.typesNamed(f.container), c.name, f); len(ms) > 0 {
			return p.to(at, ms)
		}
		return p.byName(f, c, at)
	case typ != "":
		ts := p.typesNamed(typ)
		if !static {
			ts = p.implementers(typ)
		}
		if len(ts) == 0 {
			return nil // a library type
		}
		if ms := p.methods(ts, c.name, f); len(ms) > 0 {
			return p.to(at, ms)
		}
		return p.byName(f, c, at) // an extension method, say
	}
	return p.byName(f, c, at)
}

// receiverType is the declared type of a receiver name: a local, a
// parameter, a member of the function's type, or a type itself (static).
func (p *program) receiverType(f *fn, recv string) (string, bool) {
	if recv == "" {
		return "", false
	}
	for _, m := range []map[string]string{f.locals, f.params} {
		if t, ok := m[recv]; ok {
			return typeName(t), false
		}
	}
	if cf := p.file(f.file); cf != nil {
		for _, t := range cf.types {
			if t.name == f.container {
				if mt, ok := t.members[recv]; ok {
					return typeName(mt), false
				}
			}
		}
	}
	if len(p.typeFiles[recv]) > 0 || unicode.IsUpper(firstRune(recv)) {
		return recv, true
	}
	return "", false
}

// typeName is a declared type's last name without generics or nullability.
func typeName(t string) string { return lastIdent(t) }

func firstRune(s string) rune {
	for _, r := range s {
		return r
	}
	return 0
}

// methods are the methods named name in types (and their bases), not the
// calling function itself; implementations rather than interface members.
func (p *program) methods(ts []*codeType, name string, caller *fn) []*fn {
	ms := &methodSearch{p: p, name: name, caller: caller, seen: map[*codeType]bool{}}
	for _, t := range ts {
		ms.visit(t, 0)
	}
	return p.implementations(ms.out)
}

type methodSearch struct {
	p      *program
	name   string
	caller *fn
	seen   map[*codeType]bool
	out    []*fn
}

// visit adds a type's methods so named, else looks in its bases.
func (ms *methodSearch) visit(t *codeType, depth int) {
	if ms.seen[t] || depth > 2 {
		return
	}
	ms.seen[t] = true
	n := len(ms.out)
	for _, m := range t.methods {
		if m.name == ms.name && m != ms.caller {
			ms.out = append(ms.out, m)
		}
	}
	if len(ms.out) > n {
		return
	}
	for _, b := range t.bases {
		for _, bt := range ms.p.typesNamed(b) {
			ms.visit(bt, depth+1)
		}
	}
}

// implementations drops interface members when an implementation is among
// the candidates.
func (p *program) implementations(ms []*fn) []*fn {
	if len(ms) < 2 {
		return ms
	}
	var impl []*fn
	for _, m := range ms {
		if t := p.typeOf(m); t == nil || t.kind != "interface" {
			impl = append(impl, m)
		}
	}
	if len(impl) == 0 {
		return ms
	}
	return impl
}

func (p *program) typeOf(f *fn) *codeType {
	if cf := p.file(f.file); cf != nil {
		for _, t := range cf.types {
			if t.name == f.container && t.line <= f.line && f.end <= t.end {
				return t
			}
		}
	}
	return nil
}

// to turns candidate targets into edges: one target is exact, several are
// name-level alternatives.
func (p *program) to(at edge, ms []*fn) []edge {
	if len(ms) == 1 {
		at.to = ms[0]
		return []edge{at}
	}
	if len(ms) > MaxNameCandidates {
		return nil
	}
	out := make([]edge, 0, len(ms))
	for _, m := range ms {
		e := at
		e.to, e.approx, e.alts = m, true, len(ms)
		out = append(out, e)
	}
	return out
}

// byName resolves a call by its name alone: the same-language functions so
// named within the caller's unit graph reach. Always approximate.
func (p *program) byName(f *fn, c callSite, at edge) []edge {
	var ms []*fn
	for _, sym := range p.fnSyms[c.name] {
		file := p.snap.Files[sym.File]
		if file == nil || file.Language != langOf(p.snap, f.file) || !bounded(p.snap, f.file, sym.File) {
			continue
		}
		if m := p.fnFor(sym); m != nil && m != f {
			ms = append(ms, m)
		}
		if len(ms) > MaxNameCandidates {
			return nil
		}
	}
	if len(ms) == 0 {
		return nil
	}
	out := p.to(at, ms)
	for i := range out {
		out[i].approx, out[i].alts = true, len(ms)
	}
	return out
}

func langOf(s *index.Snapshot, p string) string {
	if f := s.Files[p]; f != nil {
		return f.Language
	}
	return ""
}

// ---------- TypeScript ----------

func (p *program) resolveTS(f *fn, c callSite) []edge {
	at := edge{from: f, kind: callKind, label: c.name, line: c.line, name: c.name, typeArg: c.typeArg, bound: c.bound, used: c.used}
	if c.recv != "" || c.chained {
		return nil
	}
	cf := p.file(f.file)
	if cf == nil {
		return nil
	}
	if imp, ok := cf.imports[c.name]; ok {
		if es := p.httpCalls(f, c, imp, at); es != nil {
			return es
		}
		if m := p.exported(f.file, imp, 0); m != nil {
			at.to = m
			return []edge{at}
		}
		return nil
	}
	for _, m := range cf.fns {
		if m.name == c.name && m != f && m.container == "" {
			at.to = m
			return []edge{at}
		}
	}
	return nil
}

// exported follows an import to the function it names, through re-exports.
func (p *program) exported(from string, imp tsImport, depth int) *fn {
	if depth > 4 || imp.spec == "" {
		return nil
	}
	r := p.resolver().Resolve(from, imp.spec)
	if r.Target == "" {
		return nil
	}
	cf := p.file(r.Target)
	if cf == nil {
		return nil
	}
	name := imp.name
	if name == "default" {
		if d, ok := cf.reexports["default"]; ok && d.spec == "" {
			name = d.name
		}
	}
	for _, m := range cf.fns {
		defaultExport := imp.name == "default" && m.isDefault
		if m.container == "" && (m.name == name || defaultExport) {
			return m
		}
	}
	if re, ok := cf.reexports[imp.name]; ok && re.spec != "" {
		return p.exported(r.Target, re, depth+1)
	}
	for k, re := range cf.reexports {
		if strings.HasPrefix(k, "*") {
			if m := p.exported(r.Target, tsImport{re.spec, imp.name}, depth+1); m != nil {
				return m
			}
		}
	}
	return nil
}

// httpCalls links a call of a generated client's hook to the HTTP function
// it calls, by the wiring configuration.
func (p *program) httpCalls(f *fn, c callSite, imp tsImport, at edge) []edge {
	h := p.cfg.Wiring.HTTP
	if h == nil || p.clientRe == nil {
		return nil
	}
	m := p.clientRe.FindStringSubmatch(imp.spec)
	if m == nil {
		return nil
	}
	svc := serviceKey(m[1])
	var out []edge
	for _, tpl := range h.CallNames {
		name, ok := templateName(tpl, imp.name)
		if !ok {
			continue
		}
		for _, target := range p.httpFunctions()[name] {
			if inService(target.file, svc) {
				e := at
				e.to, e.kind, e.label = target, httpKind, name // e.name stays the hook called: its verb says read or write
				out = append(out, e)
			}
		}
		if out != nil {
			return out
		}
	}
	return nil
}

// templateName matches a call name against a template (use{Fn}) and
// returns Fn.
func templateName(tpl, name string) (string, bool) {
	for _, hole := range []string{"{Fn}", "{fn}"} {
		i := strings.Index(tpl, hole)
		if i < 0 {
			continue
		}
		pre, suf := tpl[:i], tpl[i+len(hole):]
		if len(name) <= len(pre)+len(suf) || !strings.HasPrefix(name, pre) || !strings.HasSuffix(name, suf) {
			return "", false
		}
		mid := name[len(pre) : len(name)-len(suf)]
		if hole == "{fn}" {
			r := []rune(mid)
			r[0] = unicode.ToUpper(r[0])
			mid = string(r)
		}
		if !unicode.IsUpper(firstRune(mid)) {
			return "", false
		}
		return mid, true
	}
	return "", false
}

// ---------- wiring and entrypoints ----------

// httpFunctions indexes the HTTP-triggered functions by function name.
func (p *program) httpFunctions() map[string][]*fn {
	if p.httpFns != nil {
		return p.httpFns
	}
	p.httpFns = map[string][]*fn{}
	h := p.cfg.Wiring.HTTP
	if h == nil {
		return p.httpFns
	}
	for _, f := range p.attributed(h.Trigger) {
		if name := p.functionName(f); name != "" {
			p.httpFns[name] = append(p.httpFns[name], f)
		}
	}
	return p.httpFns
}

// functionName is an HTTP function's name: its name attribute's argument,
// else the method name.
func (p *program) functionName(f *fn) string {
	want := strings.TrimSuffix(p.cfg.Wiring.HTTP.NameAttribute, "Attribute")
	for _, a := range f.attrs {
		if want != "" && a.name == want {
			if a.str != "" {
				return a.str
			}
			if a.nameof != "" {
				return a.nameof
			}
		}
	}
	return f.name
}

// subscribers are the functions handling an event type.
func (p *program) subscribers(event string) []*fn {
	if p.subs == nil {
		p.subs = map[string][]*fn{}
		e := p.cfg.Wiring.Events
		if e != nil {
			p.indexSubscribers(e)
		}
	}
	return p.subs[event]
}

func (p *program) indexSubscribers(e *config.EventWiring) {
	sub, queue := trimmed(e.Subscribe), trimmed(e.Queue)
	byQueue := map[string]string{}
	for ev := range p.events {
		byQueue[strings.ToLower(ev)] = ev
	}
	for _, f := range p.attributed(append(append([]string{}, e.Subscribe...), e.Queue...)) {
		found := map[string]bool{}
		for _, a := range f.attrs {
			if sub[a.name] && a.typeOf != "" {
				found[a.typeOf] = true
			}
		}
		for _, a := range f.attrs {
			if ev := byQueue[a.str]; queue[a.name] && ev != "" && len(found) == 0 {
				found[ev] = true
			}
		}
		for ev := range found {
			p.subs[ev] = append(p.subs[ev], f)
		}
	}
}

func trimmed(names []string) map[string]bool {
	out := map[string]bool{}
	for _, n := range names {
		out[strings.TrimSuffix(n, "Attribute")] = true
	}
	return out
}

// attributed are the C# source functions carrying one of the attributes.
func (p *program) attributed(names []string) []*fn {
	want := trimmed(names)
	var spelled []string
	for n := range want {
		spelled = append(spelled, n, n+"Attribute")
	}
	var out []*fn
	for _, cf := range p.filesNaming("csharp", spelled, 0) {
		for _, m := range cf.fns {
			if hasAttr(m, want) {
				out = append(out, m)
			}
		}
	}
	return out
}

func refsAny(pf *model.ParsedFile, names map[string]bool) bool {
	for n := range names {
		if pf.Refs[n] > 0 || pf.Refs[n+"Attribute"] > 0 {
			return true
		}
	}
	return false
}

func hasAttr(f *fn, names map[string]bool) bool {
	for _, a := range f.attrs {
		if names[a.name] {
			return true
		}
	}
	return false
}

// entry is how a function is entered from outside, or "".
func (p *program) entry(f *fn) (kind, name string) {
	if f.lang == "typescript" {
		return p.pageEntry(f)
	}
	for _, check := range []func(*fn) (string, string){p.httpEntry, p.eventEntry, p.attributeEntry, p.baseEntry} {
		if k, n := check(f); k != "" {
			return k, n
		}
	}
	return "", ""
}

// pageEntry: a page is a component a pages glob holds, exported as the
// file's default or named like a page.
func (p *program) pageEntry(f *fn) (string, string) {
	exportedPage := f.isDefault || f.exported && pageName(f)
	if !unicode.IsUpper(firstRune(f.name)) || !exportedPage || !matchesAny(p.cfg.Entrypoints.Pages, f.file) {
		return "", ""
	}
	return "page", f.name
}

func (p *program) httpEntry(f *fn) (string, string) {
	if h := p.cfg.Wiring.HTTP; h != nil && hasAttr(f, trimmed(h.Trigger)) {
		return "http", p.functionName(f)
	}
	return "", ""
}

// eventEntry: a subscription names its event; a queue trigger alone names
// its queue.
func (p *program) eventEntry(f *fn) (string, string) {
	e := p.cfg.Wiring.Events
	if e == nil {
		return "", ""
	}
	sub, queue := trimmed(e.Subscribe), trimmed(e.Queue)
	for _, a := range f.attrs {
		if sub[a.name] && a.typeOf != "" {
			return "event", a.typeOf
		}
	}
	for _, a := range f.attrs {
		if queue[a.name] && a.str != "" {
			return "queue", a.str
		}
	}
	return "", ""
}

func (p *program) attributeEntry(f *fn) (string, string) {
	for _, a := range f.attrs {
		if k, ok := p.attrKinds[a.name]; ok {
			return k, f.name
		}
	}
	return "", ""
}

// baseEntry: a public override in a class deriving from a configured base
// (a migration's run method, say).
func (p *program) baseEntry(f *fn) (string, string) {
	if !f.exported || !f.override {
		return "", ""
	}
	t := p.typeOf(f)
	if t == nil {
		return "", ""
	}
	for _, b := range t.bases {
		if k, ok := p.cfg.Entrypoints.Bases[b]; ok {
			return k, t.name + "." + f.name
		}
	}
	return "", ""
}

// pageName: an exported page component is named like one (Page suffix).
func pageName(f *fn) bool { return strings.HasSuffix(f.name, "Page") }

// ---------- callers ----------

// callers are the functions with an edge to g, read from the files that
// name it: by its name, by its client hook names for an HTTP function, and
// by its event's publishers for a handler.
func (p *program) callers(g *fn) []edge {
	if g.name == "ctor" {
		return nil
	}
	lang, names := p.callerNames(g)
	var out []edge
	for _, cf := range p.filesNaming(lang, names, maxCallerFiles) {
		out = append(out, p.edgesTo(cf, g, "")...)
	}
	if ev := p.handledEvent(g); ev != "" {
		for _, cf := range p.filesNaming("csharp", []string{ev}, 0) {
			out = append(out, p.edgesTo(cf, g, eventKind)...)
		}
	}
	return out
}

// callerNames are the names a caller of g writes, and their language.
func (p *program) callerNames(g *fn) (string, []string) {
	k, name := p.entry(g)
	if k != "http" || p.cfg.Wiring.HTTP == nil {
		return g.lang, []string{g.name}
	}
	var names []string
	for _, tpl := range p.cfg.Wiring.HTTP.CallNames {
		names = append(names, strings.NewReplacer("{Fn}", name, "{fn}", lowerFirst(name)).Replace(tpl))
	}
	return "typescript", names
}

// handledEvent is the event type a handler subscribes to, or "".
func (p *program) handledEvent(g *fn) string {
	switch k, ev := p.entry(g); k {
	case "event":
		return ev
	case "queue":
		return p.eventOfQueue(ev)
	}
	return ""
}

// filesNaming parses the source files of a language that name any of
// names, up to max (0: no bound).
func (p *program) filesNaming(lang string, names []string, max int) []*codeFile {
	var paths []string
	for _, path := range p.snap.Paths {
		f := p.snap.Files[path]
		if f.Language != lang || f.Parsed == nil || !codeClass(f.Class) || !refsAnyOf(f.Parsed, names) {
			continue
		}
		if max > 0 && len(paths) >= max {
			break
		}
		paths = append(paths, path)
	}
	p.prefetch(paths)
	var out []*codeFile
	for _, path := range paths {
		if cf := p.file(path); cf != nil {
			out = append(out, cf)
		}
	}
	return out
}

// edgesTo are a file's edges to g (of one kind, or any).
func (p *program) edgesTo(cf *codeFile, g *fn, kind string) []edge {
	var out []edge
	for _, m := range cf.fns {
		for _, e := range p.edges(m) {
			if e.to == g && (kind == "" || e.kind == kind) {
				out = append(out, e)
			}
		}
	}
	return out
}

func (p *program) eventOfQueue(q string) string {
	for ev := range p.events {
		if strings.ToLower(ev) == q {
			return ev
		}
	}
	return ""
}

func refsAnyOf(pf *model.ParsedFile, names []string) bool {
	for _, n := range names {
		if pf.Refs[n] > 0 {
			return true
		}
	}
	return false
}

// component is a file's component: its area.
func componentLabel(area string) string {
	a := strings.TrimSuffix(area, "/")
	if a == "." || a == "" {
		return "(root)"
	}
	return path.Base(a)
}
