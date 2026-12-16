package changemap

import (
	"maps"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/config"
	"github.com/cameron/code-evaluator/internal/index"
	"github.com/cameron/code-evaluator/internal/lang"
	"github.com/cameron/code-evaluator/internal/lang/sitterutil"
	"github.com/cameron/code-evaluator/internal/model"
)

// Wiring facts read from C# trees, by the attribute names the
// configuration (config.Wiring) gives.
const (
	factSub   = "sub"   // [Subscribe(typeof(X))]
	factQueue = "queue" // [Queue("x")]
	factHTTP  = "http"  // a method with a [Trigger] parameter
	factNew   = "new"   // new X(...) / new X { ... }
)

type fact struct {
	kind, name string
	line       int
}

// wiringReader reads wiring facts from files, memoised by blob so the base
// and target snapshots share the work. With no configuration it reads none.
type wiringReader struct {
	memo      map[string][]fact
	cfg       config.Wiring
	attrs     map[string]string // attribute name → fact kind
	clientRe  *regexp.Regexp
	callNames map[string][]string // HTTP function → the client names that call it
}

func newWiringReader(cfg config.Wiring) *wiringReader {
	w := &wiringReader{memo: map[string][]fact{}, cfg: cfg, attrs: map[string]string{}, callNames: map[string][]string{}}
	if e := cfg.Events; e != nil {
		setAll(w.attrs, e.Subscribe, factSub)
		setAll(w.attrs, e.Queue, factQueue)
	}
	if h := cfg.HTTP; h != nil {
		setAll(w.attrs, h.Trigger, factHTTP)
		w.clientRe = regexp.MustCompile(h.ClientImport) // validated by config
	}
	return w
}

func setAll(m map[string]string, keys []string, v string) {
	for _, k := range keys {
		m[strings.TrimSuffix(k, "Attribute")] = v
	}
}

// wiredFile is whether a C# source file can hold wiring (one of the
// attributes, or a use of one of the event names), by its name references.
func (w *wiringReader) wiredFile(f *index.File, events map[string]bool) bool {
	if f.Language != "csharp" || f.Parsed == nil || !codeClass(f.Class) {
		return false
	}
	for t := range w.attrs {
		if f.Parsed.Refs[t] > 0 {
			return true
		}
	}
	for e := range events {
		if f.Parsed.Refs[e] > 0 {
			return true
		}
	}
	return false
}

func (w *wiringReader) facts(s *index.Snapshot, f *index.File) []fact {
	if fs, ok := w.memo[f.Blob]; ok {
		return fs
	}
	sp, ok := f.Adapter.(lang.SyntaxParser)
	if !ok {
		return nil
	}
	src, err := s.Content(f.Path)
	if err != nil {
		return nil
	}
	tree, err := sp.ParseSyntax(src)
	if err != nil {
		return nil
	}
	defer tree.Close()
	var out []fact
	sitterutil.Walk(tree.RootNode(), func(n *sitter.Node) bool {
		out = append(out, w.nodeFacts(n, src)...)
		return true
	})
	w.memo[f.Blob] = out
	return out
}

func (w *wiringReader) nodeFacts(n *sitter.Node, src []byte) []fact {
	switch n.Kind() {
	case "object_creation_expression":
		if t := n.ChildByFieldName("type"); t != nil {
			return []fact{{factNew, lastIdent(text(t, src)), sitterutil.Line(n)}}
		}
	case "attribute":
		return w.attributeFacts(n, src)
	}
	return nil
}

func (w *wiringReader) attributeFacts(n *sitter.Node, src []byte) []fact {
	line := sitterutil.Line(n)
	switch w.attrs[attrName(n, src)] {
	case factSub:
		var out []fact
		sitterutil.Walk(n, func(c *sitter.Node) bool {
			if c.Kind() == "typeof_expression" {
				if t := c.ChildByFieldName("type"); t != nil {
					out = append(out, fact{factSub, lastIdent(text(t, src)), line})
				}
			}
			return true
		})
		return out
	case factQueue:
		if s := firstString(n, src); s != "" {
			return []fact{{factQueue, s, line}}
		}
	case factHTTP:
		if fn := w.functionName(n, src); fn != "" {
			return []fact{{factHTTP, fn, line}}
		}
	}
	return nil
}

func attrName(a *sitter.Node, src []byte) string {
	return strings.TrimSuffix(lastIdent(text(a.ChildByFieldName("name"), src)), "Attribute")
}

// functionName is the name attribute's argument on the method an
// attribute sits in, else the method's own name.
func (w *wiringReader) functionName(n *sitter.Node, src []byte) string {
	m := n
	for m != nil && m.Kind() != "method_declaration" {
		m = m.Parent()
	}
	if m == nil {
		return ""
	}
	if a := w.nameAttribute(m, src); a != nil {
		return functionArg(a, src)
	}
	return text(m.ChildByFieldName("name"), src)
}

func (w *wiringReader) nameAttribute(m *sitter.Node, src []byte) *sitter.Node {
	want := strings.TrimSuffix(w.cfg.HTTP.NameAttribute, "Attribute")
	if want == "" {
		return nil
	}
	for _, c := range sitterutil.Named(m) {
		if c.Kind() != "attribute_list" {
			continue
		}
		for _, a := range sitterutil.Named(c) {
			if a.Kind() == "attribute" && attrName(a, src) == want {
				return a
			}
		}
	}
	return nil
}

var nameofRe = regexp.MustCompile(`^nameof\(([^)]*)\)$`)

func functionArg(a *sitter.Node, src []byte) string {
	if s := firstString(a, src); s != "" {
		return s
	}
	var out string
	sitterutil.Walk(a, func(c *sitter.Node) bool {
		if out == "" && c.Kind() == "invocation_expression" {
			if m := nameofRe.FindStringSubmatch(text(c, src)); m != nil {
				out = lastIdent(m[1])
			}
		}
		return out == ""
	})
	return out
}

func firstString(n *sitter.Node, src []byte) string {
	var out string
	sitterutil.Walk(n, func(c *sitter.Node) bool {
		if out == "" && c.Kind() == "string_literal" {
			out = strings.Trim(text(c, src), `"`)
		}
		return out == ""
	})
	return out
}

func text(n *sitter.Node, src []byte) string {
	if n == nil {
		return ""
	}
	return string(src[n.StartByte():n.EndByte()])
}

// lastIdent is the last name of a qualified, generic or nullable type.
func lastIdent(s string) string {
	if i := strings.IndexByte(s, '<'); i >= 0 {
		s = s[:i]
	}
	s = strings.TrimRight(s, "?[] ")
	if i := strings.LastIndexByte(s, '.'); i >= 0 {
		s = s[i+1:]
	}
	return s
}

// link is one runtime edge between two files.
type link struct {
	kind, name, from, to string
	fromLine, toLine     int
}

func (l link) key() string { return l.kind + "|" + l.name + "|" + l.from + "|" + l.to }

// links reads a snapshot's runtime links: event publishers to subscribers,
// and client calls to HTTP functions, as configured.
func (w *wiringReader) links(s *index.Snapshot) []link {
	if len(w.attrs) == 0 {
		return nil
	}
	events := eventTypes(s, w.cfg.Events)
	byKind := map[string]map[string][]Site{}
	add := func(kind, name string, site Site) {
		if byKind[kind] == nil {
			byKind[kind] = map[string][]Site{}
		}
		byKind[kind][name] = append(byKind[kind][name], site)
	}
	for _, p := range s.Paths {
		f := s.Files[p]
		if !w.wiredFile(f, events) {
			continue
		}
		for _, ft := range w.facts(s, f) {
			if ft.kind == factNew && !events[ft.name] {
				continue
			}
			add(ft.kind, ft.name, Site{File: p, Line: ft.line})
		}
	}
	out := eventLinks(byKind, events)
	return append(out, w.httpLinks(s, byKind[factHTTP])...)
}

// eventTypes are the top-level C# types declared under the configured
// contract directory whose name ends in the configured suffix.
func eventTypes(s *index.Snapshot, e *config.EventWiring) map[string]bool {
	out := map[string]bool{}
	if e == nil {
		return out
	}
	for _, sym := range s.Symbols {
		if sym.Kind == model.KindType && sym.Container == "" && strings.HasSuffix(sym.Name, e.TypeSuffix) &&
			inDir(sym.File, e.ContractDir) && strings.HasSuffix(sym.File, ".cs") {
			out[sym.Name] = true
		}
	}
	return out
}

// inDir reports whether a file sits under a directory named dir, at any
// depth including the repository root.
func inDir(file, dir string) bool {
	return dir != "" && strings.Contains("/"+file, "/"+strings.Trim(dir, "/")+"/")
}

func eventLinks(byKind map[string]map[string][]Site, events map[string]bool) []link {
	subs := map[string][]Site{}
	for name, sites := range byKind[factSub] {
		subs[name] = append(subs[name], sites...)
	}
	for e := range events {
		for q, sites := range byKind[factQueue] {
			if q == strings.ToLower(e) && len(subs[e]) == 0 {
				subs[e] = append(subs[e], sites...)
			}
		}
	}
	var out []link
	for _, e := range sortedKeys(byKind[factNew]) {
		for _, pub := range firstPerFile(byKind[factNew][e]) {
			for _, sub := range firstPerFile(subs[e]) {
				if pub.File != sub.File {
					out = append(out, link{"event", e, pub.File, sub.File, pub.Line, sub.Line})
				}
			}
		}
	}
	return out
}

// httpLinks matches a TypeScript source file that imports a client path
// (clientImport names the service) and names a configured call name of Fn
// to the C# HTTP function Fn in a directory named after the service. Both
// the service and the exact name must match; nothing is inferred.
func (w *wiringReader) httpLinks(s *index.Snapshot, http map[string][]Site) []link {
	if len(http) == 0 || w.clientRe == nil {
		return nil
	}
	var out []link
	for _, p := range s.Paths {
		f := s.Files[p]
		if f.Language != "typescript" || f.Parsed == nil || !codeClass(f.Class) {
			continue
		}
		for _, svc := range w.clientServices(f.Parsed) {
			out = append(out, w.clientLinks(p, f.Parsed, svc, http)...)
		}
	}
	return out
}

func (w *wiringReader) clientServices(pf *model.ParsedFile) []string {
	seen := map[string]bool{}
	for _, im := range pf.Imports {
		if m := w.clientRe.FindStringSubmatch(im.Path); m != nil {
			seen[serviceKey(m[1])] = true
		}
	}
	return sortedSet(seen)
}

func (w *wiringReader) clientLinks(p string, pf *model.ParsedFile, svc string, http map[string][]Site) []link {
	var out []link
	for _, fn := range sortedKeys(http) {
		if !w.namesFunction(pf, fn) {
			continue
		}
		for _, site := range firstPerFile(http[fn]) {
			if inService(site.File, svc) {
				out = append(out, link{"http", fn, p, site.File, 0, site.Line})
			}
		}
	}
	return out
}

func (w *wiringReader) namesFunction(pf *model.ParsedFile, fn string) bool {
	names, ok := w.callNames[fn]
	if !ok {
		r := strings.NewReplacer("{Fn}", fn, "{fn}", lowerFirst(fn))
		for _, n := range w.cfg.HTTP.CallNames {
			names = append(names, r.Replace(n))
		}
		w.callNames[fn] = names
	}
	for _, n := range names {
		if pf.Refs[n] > 0 {
			return true
		}
	}
	return false
}

func serviceKey(s string) string { return strings.ToLower(strings.ReplaceAll(s, "-", "")) }

func inService(file, svc string) bool {
	for _, seg := range strings.Split(file, "/") {
		if serviceKey(seg) == svc {
			return true
		}
	}
	return false
}

func lowerFirst(s string) string {
	if s == "" {
		return s
	}
	r := []rune(s)
	r[0] = unicode.ToLower(r[0])
	return string(r)
}

func firstPerFile(sites []Site) []Site {
	seen := map[string]bool{}
	var out []Site
	for _, s := range sites {
		if !seen[s.File] {
			seen[s.File] = true
			out = append(out, s)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].File < out[j].File })
	return out
}

// sortedKeys is a map's keys in order.
func sortedKeys[V any](m map[string]V) []string { return slices.Sorted(maps.Keys(m)) }
