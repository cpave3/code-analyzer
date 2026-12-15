package changemap

import (
	"path"
	"regexp"
	"sort"
	"strings"

	"github.com/cameron/code-evaluator/internal/index"
	"github.com/cameron/code-evaluator/internal/model"
)

// MaxCallerSample is how many ≈ files each name lists with a line.
const MaxCallerSample = 12

// decls indexes a snapshot's exported top-level declarations by graph
// unit, for name-based file edges bounded by the unit graph.
type decls struct {
	snap   *index.Snapshot
	byUnit map[string][]*model.Symbol
}

// unitOf is the unit-graph key of path p under f's language adapter (a
// directory for most languages, the file itself for Rust).
func unitOf(f *index.File, p string) string {
	if f == nil || f.Adapter == nil {
		return path.Dir(p)
	}
	return f.Adapter.PackageOf(p)
}

func newDecls(s *index.Snapshot) *decls {
	d := &decls{snap: s, byUnit: map[string][]*model.Symbol{}}
	for _, sym := range s.Symbols {
		f := s.Files[sym.File]
		if f == nil || !codeClass(f.Class) || !sym.Exported || sym.Container != "" {
			continue
		}
		if f.Language == "csharp" && sym.Kind != model.KindType {
			continue
		}
		u := unitOf(f, sym.File)
		d.byUnit[u] = append(d.byUnit[u], sym)
	}
	return d
}

func codeClass(c model.FileClass) bool {
	return c == model.ClassSource || c == model.ClassGenerated
}

// targets lists the files p uses a declaration of: in its own unit, or in
// a unit its unit has a graph edge to from p itself.
func (d *decls) targets(p string) []string {
	f := d.snap.Files[p]
	if f == nil || f.Parsed == nil {
		return nil
	}
	units := []string{unitOf(f, p)}
	if g := d.snap.Graphs[f.Language]; g != nil {
		for to, sites := range g.Edges[units[0]] {
			if citedBy(sites, p) {
				units = append(units, to)
			}
		}
	}
	seen := map[string]bool{}
	for _, u := range units {
		for _, sym := range d.byUnit[u] {
			if sym.File != p && f.Parsed.Refs[sym.Name] > 0 && d.snap.Files[sym.File].Language == f.Language {
				seen[sym.File] = true
			}
		}
	}
	return sortedSet(seen)
}

func citedBy(sites []model.Location, p string) bool {
	for _, s := range sites {
		if s.File == p {
			return true
		}
	}
	return false
}

// bounded reports whether a file's unit is the declaring unit or has a
// graph edge to it.
func bounded(s *index.Snapshot, caller, declFile string) bool {
	f := s.Files[caller]
	cd, dd := unitOf(f, caller), unitOf(f, declFile)
	if cd == dd {
		return true
	}
	if f == nil {
		return false
	}
	g := s.Graphs[f.Language]
	return g != nil && g.Edges[cd][dd] != nil
}

// callers lists the files at the target outside the change that use name
// (same language as decl when known); for a member, the sample is drawn
// from the files that also name its type. decl is "" for a name asked for
// with --refs that no changed symbol declares.
func callers(s *index.Snapshot, name, container, language, declFile string, inDiff map[string]bool) *Caller {
	c := &Caller{Name: name}
	var files []string
	for _, p := range s.Paths {
		f := s.Files[p]
		if inDiff[p] || f.Parsed == nil || f.Class == model.ClassVendor || f.Class == model.ClassDocs {
			continue
		}
		if language != "" && f.Language != language {
			continue
		}
		if f.Parsed.Refs[name] > 0 {
			files = append(files, p)
		}
	}
	c.Count = len(files)
	if declFile != "" {
		n := 0
		for _, p := range files {
			if bounded(s, p, declFile) {
				n++
			}
		}
		c.Bounded = &n
	}
	if container != "" {
		qualify(c, s, container, files)
	} else {
		c.Sample = sample(s, name, files)
	}
	return c
}

// qualify counts the caller files that also use the member's container
// type: a bare member name (Resolve) matches every same-named method.
func qualify(c *Caller, s *index.Snapshot, container string, files []string) {
	n := 0
	var kept []string
	for _, p := range files {
		if s.Files[p].Parsed.Refs[container] > 0 {
			n++
			kept = append(kept, p)
		}
	}
	c.Qualified = &n
	c.Sample = sample(s, c.Name, kept)
}

// sample picks up to MaxCallerSample files, spread across areas (one per
// directory first), with the first line naming the name.
func sample(s *index.Snapshot, name string, files []string) []Site {
	sort.SliceStable(files, func(i, j int) bool { return files[i] < files[j] })
	var pick []string
	seenDir := map[string]bool{}
	for _, p := range files {
		if len(pick) < MaxCallerSample && !seenDir[path.Dir(p)] {
			seenDir[path.Dir(p)] = true
			pick = append(pick, p)
		}
	}
	for _, p := range files {
		if len(pick) >= MaxCallerSample {
			break
		}
		pick = appendNew(pick, p)
	}
	sort.Strings(pick)
	word := regexp.MustCompile(`\b` + regexp.QuoteMeta(name) + `\b`)
	out := make([]Site, 0, len(pick))
	for _, p := range pick {
		out = append(out, Site{File: p, Line: firstLine(s, p, word)})
	}
	return out
}

func firstLine(s *index.Snapshot, p string, word *regexp.Regexp) int {
	b, err := s.Content(p)
	if err != nil {
		return 0
	}
	for i, l := range strings.Split(string(b), "\n") {
		if word.MatchString(l) {
			return i + 1
		}
	}
	return 0
}
