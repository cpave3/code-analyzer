package changemap

import (
	"maps"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/cameron/code-evaluator/internal/index"
	"github.com/cameron/code-evaluator/internal/lang"
	"github.com/cameron/code-evaluator/internal/lang/sitterutil"
	"github.com/cameron/code-evaluator/internal/model"
)

// Wiring facts read from C# trees.
const (
	factSub   = "sub"   // [EventSubscription(typeof(X))]
	factQueue = "queue" // [QueueTrigger("x")]
	factHTTP  = "http"  // a function with an [HttpTrigger] parameter
	factNew   = "new"   // new X(...) / new X { ... }
)

type fact struct {
	kind, name string
	line       int
}

// wiringReader reads wiring facts from files, memoised by blob so the base
// and target snapshots share the work.
type wiringReader struct {
	memo map[string][]fact
}

func newWiringReader() *wiringReader { return &wiringReader{memo: map[string][]fact{}} }

var triggerNames = []string{"EventSubscription", "QueueTrigger", "HttpTrigger"}

// wiredFile is whether a C# file can hold wiring (a trigger attribute, or a
// use of one of the event names), by its name references.
func wiredFile(f *index.File, events map[string]bool) bool {
	if f.Language != "csharp" || f.Parsed == nil || !codeClass(f.Class) {
		return false
	}
	for _, t := range triggerNames {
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
		out = append(out, nodeFacts(n, src)...)
		return true
	})
	w.memo[f.Blob] = out
	return out
}

func nodeFacts(n *sitter.Node, src []byte) []fact {
	switch n.Kind() {
	case "object_creation_expression":
		if t := n.ChildByFieldName("type"); t != nil {
			return []fact{{factNew, lastIdent(text(t, src)), sitterutil.Line(n)}}
		}
	case "attribute":
		return attributeFacts(n, src)
	}
	return nil
}

func attributeFacts(n *sitter.Node, src []byte) []fact {
	name := strings.TrimSuffix(lastIdent(text(n.ChildByFieldName("name"), src)), "Attribute")
	line := sitterutil.Line(n)
	switch name {
	case "EventSubscription":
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
	case "QueueTrigger":
		if s := firstString(n, src); s != "" {
			return []fact{{factQueue, s, line}}
		}
	case "HttpTrigger":
		if fn := functionName(n, src); fn != "" {
			return []fact{{factHTTP, fn, line}}
		}
	}
	return nil
}

// functionName is the [Function(...)] name of the method an attribute sits
// in, else the method's own name.
func functionName(n *sitter.Node, src []byte) string {
	m := n
	for m != nil && m.Kind() != "method_declaration" {
		m = m.Parent()
	}
	if m == nil {
		return ""
	}
	for _, c := range sitterutil.Named(m) {
		if c.Kind() != "attribute_list" {
			continue
		}
		for _, a := range sitterutil.Named(c) {
			if a.Kind() == "attribute" && strings.TrimSuffix(lastIdent(text(a.ChildByFieldName("name"), src)), "Attribute") == "Function" {
				return functionArg(a, src)
			}
		}
	}
	return text(m.ChildByFieldName("name"), src)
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
// and client hooks to HTTP functions.
func (w *wiringReader) links(s *index.Snapshot) []link {
	events := eventTypes(s)
	byKind := map[string]map[string][]Site{}
	add := func(kind, name string, site Site) {
		if byKind[kind] == nil {
			byKind[kind] = map[string][]Site{}
		}
		byKind[kind][name] = append(byKind[kind][name], site)
	}
	for _, p := range s.Paths {
		f := s.Files[p]
		if !wiredFile(f, events) {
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
	return append(out, httpLinks(s, byKind[factHTTP])...)
}

// eventTypes are the C# types declared under an EventContracts directory
// whose name ends in Event.
func eventTypes(s *index.Snapshot) map[string]bool {
	out := map[string]bool{}
	for _, sym := range s.Symbols {
		if sym.Kind == model.KindType && sym.Container == "" && strings.HasSuffix(sym.Name, "Event") &&
			inContracts(sym.File) && strings.HasSuffix(sym.File, ".cs") {
			out[sym.Name] = true
		}
	}
	return out
}

// inContracts reports whether a file sits under an EventContracts
// directory, at any depth including the repository root.
func inContracts(file string) bool { return strings.Contains("/"+file, "/EventContracts/") }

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

var clientRe = regexp.MustCompile(`\.([A-Za-z0-9-]+)\.client$`)

// httpLinks matches a TypeScript file that imports a generated client
// (@scope/x.<service>.client) and names use<Fn>, useInvalidateUse<Fn> or
// <fn> to the C# HTTP function Fn in a directory named after the service.
// Both the service and the exact name must match; nothing is inferred.
func httpLinks(s *index.Snapshot, http map[string][]Site) []link {
	if len(http) == 0 {
		return nil
	}
	var out []link
	for _, p := range s.Paths {
		f := s.Files[p]
		if f.Language != "typescript" || f.Parsed == nil || !codeClass(f.Class) {
			continue
		}
		for _, svc := range clientServices(f.Parsed) {
			out = append(out, clientLinks(p, f.Parsed, svc, http)...)
		}
	}
	return out
}

func clientServices(pf *model.ParsedFile) []string {
	seen := map[string]bool{}
	for _, im := range pf.Imports {
		if m := clientRe.FindStringSubmatch(im.Path); m != nil {
			seen[serviceKey(m[1])] = true
		}
	}
	return sortedSet(seen)
}

func clientLinks(p string, pf *model.ParsedFile, svc string, http map[string][]Site) []link {
	var out []link
	for _, fn := range sortedKeys(http) {
		if !namesFunction(pf, fn) {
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

func namesFunction(pf *model.ParsedFile, fn string) bool {
	return pf.Refs["use"+fn] > 0 || pf.Refs["useInvalidateUse"+fn] > 0 || pf.Refs[lowerFirst(fn)] > 0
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
