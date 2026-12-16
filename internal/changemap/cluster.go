package changemap

import (
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"

	"github.com/cameron/code-evaluator/internal/model"
)

// MinLinkName is the shortest changed name that links hunks; MaxLinkFiles
// is the most files that may declare it (a name declared everywhere, such
// as Handle, links nothing).
const (
	MinLinkName  = 4
	MaxLinkFiles = 2
	// MaxSpread is the most other changed files that may use the names a
	// file declares before the file is a hub: a hub links hunks only within
	// its area, so a shared type every service adopts does not fuse the
	// services into one cluster (its edges still show).
	MaxSpread = 3
)

// clusterer groups the unclaimed hunks of code files into connected
// components and attaches tests and other files to them.
type clusterer struct {
	area     func(file string) string
	refsOf   func(*fileInfo) map[string]int
	bound    func(from, to string) bool // same language, and a unit-graph edge (or the same unit)
	declFile map[string]string          // symbol node id → declaring file
	hubs     map[string]bool            // hub declaring files
	uf       *unionFind
	names    map[string][]string // changed name → symbol node ids declaring it
	clusters []*Group
	unitOf   map[string]*Group // symbol or file unit → cluster
}

// linkNames is every changed name in a code file that is long and rare
// enough to link: the changed symbols' names, and the names declared on
// changed lines that the adapters do not record as symbols (an exported
// TypeScript const, a C# property), which stand for their file.
func linkNames(files []*fileInfo) map[string][]string {
	decl := map[string]map[string]bool{}
	ids := map[string][]string{}
	add := func(name, id, file string) {
		if len(name) >= MinLinkName && !keywords[name] {
			addTo(decl, name, file)
			ids[name] = appendNew(ids[name], id)
		}
	}
	for _, f := range files {
		if !f.code() {
			continue
		}
		for _, sc := range f.syms {
			add(sc.Primary().Name, symID(sc), f.path)
		}
		for _, n := range declaredOnChangedLines(f) {
			add(n, "f:"+f.path, f.path)
		}
	}
	for name, fs := range decl {
		if len(fs) > MaxLinkFiles {
			delete(ids, name)
		}
	}
	return ids
}

// declRe finds a name declared on a line: an exported TypeScript binding,
// or a public C# member (property, field, method).
var declRe = regexp.MustCompile(`\bexport\s+(?:declare\s+)?(?:const|let|function|class|type|interface|enum)\s+([A-Za-z_]\w*)|\bpublic\s+(?:[\w<>\[\]?,.]+\s+)+([A-Z]\w*)\s*(?:\{|=>|=|;|\()`)

func declaredOnChangedLines(f *fileInfo) []string {
	seen := map[string]bool{}
	scan := func(lines [][]byte, r [2]int) {
		for l := r[0]; l <= r[1] && l <= len(lines); l++ {
			for _, m := range declRe.FindAllStringSubmatch(string(lines[l-1]), -1) {
				seen[m[1]+m[2]] = true
			}
		}
	}
	for _, h := range f.hunks {
		scan(f.oldLines, h.Old)
		scan(f.newLines, h.New)
	}
	return sortedSet(seen)
}

// keywords are words of the supported languages that tokenise like names
// and must never link.
var keywords = map[string]bool{}

func init() {
	for _, k := range strings.Fields(`type this void null true false return string class const async await public static
		private protected internal import export interface function readonly record using namespace object number boolean
		default extends implements override virtual sealed partial abstract throw yield where select from case else switch
		while break continue foreach typeof nameof value undefined keyof infer never unknown declare module require enum
		struct event delegate params base lock checked unchecked fixed unsafe operator implicit explicit extern volatile`) {
		keywords[k] = true
	}
}

func anchor(h *Hunk) string { return "f:" + h.File }

func (c *clusterer) build(files []*fileInfo, links []link) {
	c.uf = newUnionFind()
	c.names = linkNames(files)
	c.declFile = map[string]string{}
	for _, f := range files {
		c.declFile["f:"+f.path] = f.path
		for _, sc := range f.syms {
			c.declFile[symID(sc)] = f.path
		}
		c.joinFile(f)
	}
	c.hubs = hubNames(files, c.names, c.declFile)
	for _, f := range files {
		for _, h := range unclaimedCode(f) {
			c.linkNames(h)
		}
	}
	claimed := map[string]bool{}
	for _, f := range files {
		if len(unclaimedCode(f)) > 0 {
			claimed[f.path] = true
		}
	}
	c.linkFiles(files, claimed)
	for _, l := range links {
		if claimed[l.from] && claimed[l.to] {
			c.uf.union("f:"+l.from, "f:"+l.to)
		}
	}
	c.collect(files)
}

// linkNames unions a hunk with the declarations of the changed names its
// changed lines use. Across areas the link must be bounded by the unit
// graph and must not lead into a hub file: the hunks of one area that use
// a hub join each other instead (that area's adoption of it).
func (c *clusterer) linkNames(h *Hunk) {
	for _, n := range sortedSet(h.idents) {
		for _, id := range c.names[n] {
			d := c.declFile[id]
			a := c.area(h.File)
			if a != c.area(d) && !c.bound(h.File, d) {
				continue
			} else if a != c.area(d) && c.hubs[d] {
				c.uf.union(anchor(h), "hub:"+d+"@"+a) // this area's adoption of the hub
				continue
			}
			c.uf.union(anchor(h), id)
		}
	}
}

// linkFiles joins two changed code files of one area when one uses (by
// its file references) a changed name the other declares.
func (c *clusterer) linkFiles(files []*fileInfo, claimed map[string]bool) {
	declares := map[string][]string{} // file → its changed link names
	for n, ids := range c.names {
		for _, id := range ids {
			declares[c.declFile[id]] = append(declares[c.declFile[id]], n)
		}
	}
	for _, a := range files {
		if !claimed[a.path] {
			continue
		}
		refs := c.refsOf(a)
		for _, b := range files {
			if b != a && claimed[b.path] && c.area(a.path) == c.area(b.path) && usesAny(refs, declares[b.path]) {
				c.uf.union("f:"+a.path, "f:"+b.path)
			}
		}
	}
}

func usesAny(refs map[string]int, names []string) bool {
	for _, n := range names {
		if refs[n] > 0 {
			return true
		}
	}
	return false
}

// hubNames are the changed files whose declared names more than MaxSpread
// other changed files use on their changed lines.
func hubNames(files []*fileInfo, names map[string][]string, declFile map[string]string) map[string]bool {
	users := map[string]map[string]bool{}
	for _, f := range files {
		for _, h := range unclaimedCode(f) {
			for _, d := range declaringFiles(h, names, declFile) {
				if d != f.path {
					addTo(users, d, f.path)
				}
			}
		}
	}
	out := map[string]bool{}
	for d, u := range users {
		if len(u) > MaxSpread {
			out[d] = true
		}
	}
	return out
}

// declaringFiles lists the files declaring the changed names a hunk uses.
func declaringFiles(h *Hunk, names map[string][]string, declFile map[string]string) []string {
	var out []string
	for n := range h.idents {
		for _, id := range names[n] {
			out = append(out, declFile[id])
		}
	}
	return out
}

// joinFile unions a code file's unclaimed hunks, their symbols and the
// changed symbols it declares.
func (c *clusterer) joinFile(f *fileInfo) {
	hs := unclaimedCode(f)
	if len(hs) == 0 {
		return
	}
	a := "f:" + f.path
	c.uf.find(a)
	for _, h := range hs {
		for _, id := range h.Symbols {
			c.uf.union(a, id)
		}
	}
	for _, sc := range f.syms {
		c.uf.union(a, symID(sc))
	}
}

func unclaimedCode(f *fileInfo) []*Hunk {
	if !f.code() {
		return nil
	}
	var out []*Hunk
	for _, h := range f.hunks {
		if h.Owner == "" {
			out = append(out, h)
		}
	}
	return out
}

// collect turns the components that hold hunks into clusters, largest
// first.
func (c *clusterer) collect(files []*fileInfo) {
	byRoot := map[string]*Group{}
	var order []*Group
	for _, f := range files {
		for _, h := range unclaimedCode(f) {
			r := c.uf.find(anchor(h))
			g := byRoot[r]
			if g == nil {
				g = &Group{Kind: "cluster"}
				byRoot[r] = g
				order = append(order, g)
			}
			g.Hunks = append(g.Hunks, h.ID)
			g.Files = appendNew(g.Files, h.File)
		}
	}
	sort.SliceStable(order, func(i, j int) bool { return len(order[i].Hunks) > len(order[j].Hunks) })
	c.unitOf = map[string]*Group{}
	for i, g := range order {
		g.ID = fmt.Sprintf("c%d", i+1)
	}
	for u := range c.uf.parent {
		if g := byRoot[c.uf.find(u)]; g != nil {
			c.unitOf[u] = g
		}
	}
	c.clusters = order
	for _, f := range files {
		for _, h := range unclaimedCode(f) {
			h.Owner = c.unitOf[anchor(h)].ID
		}
	}
}

// attach gives each unclaimed hunk of a test or other non-code file to the
// cluster whose changed names its changed lines use most (preferring its
// own area); a hunk that names none follows the other hunks of its file,
// else the names the whole file uses. Documentation is left for its fold.
func (c *clusterer) attach(files []*fileInfo, refsOf func(*fileInfo) map[string]int) {
	for _, f := range files {
		if !f.code() && f.fc.Class != model.ClassDocs {
			c.attachFile(f, refsOf)
		}
	}
}

func (c *clusterer) attachFile(f *fileInfo, refsOf func(*fileInfo) map[string]int) {
	var rest []*Hunk
	for _, h := range f.hunks {
		if h.Owner != "" {
			continue
		}
		if g := c.best(h.idents, f.path); g != nil {
			c.give(g, h)
		} else {
			rest = append(rest, h)
		}
	}
	g := c.majority(f)
	if g == nil {
		g = c.best(refNames(refsOf(f)), f.path)
	}
	for _, h := range rest {
		if g != nil {
			c.give(g, h)
		}
	}
}

func (c *clusterer) give(g *Group, h *Hunk) {
	h.Owner = g.ID
	g.Tests = append(g.Tests, h.ID)
	g.Files = appendNew(g.Files, h.File)
}

// majority is the cluster most of a file's hunks went to.
func (c *clusterer) majority(f *fileInfo) *Group {
	n := map[string]int{}
	for _, h := range f.hunks {
		if h.Owner != "" && h.Owner[0] == 'c' {
			n[h.Owner]++
		}
	}
	var best *Group
	for _, g := range c.clusters {
		if n[g.ID] > 0 && (best == nil || n[g.ID] > n[best.ID]) {
			best = g
		}
	}
	return best
}

func refNames(refs map[string]int) map[string]bool {
	out := map[string]bool{}
	for k, n := range refs {
		if n > 0 {
			out[k] = true
		}
	}
	return out
}

// best is the cluster declaring the most of the names; a cluster in the
// file's own area wins a tie.
func (c *clusterer) best(idents map[string]bool, file string) *Group {
	score := map[*Group]int{}
	for n := range idents {
		for _, id := range c.names[n] {
			if g := c.unitOf[id]; g != nil {
				score[g] += 2
			}
		}
	}
	var best *Group
	for _, g := range c.clusters {
		if score[g] == 0 {
			continue
		}
		if c.inArea(g, c.area(file)) {
			score[g]++
		}
		if best == nil || score[g] > score[best] {
			best = g
		}
	}
	return best
}

func (c *clusterer) inArea(g *Group, a string) bool {
	for _, f := range g.Files {
		if c.area(f) == a {
			return true
		}
	}
	return false
}

// label names each cluster after the changed name its hunks use most, and
// its file count (at most five words).
func (c *clusterer) label(hunks map[string]*Hunk) {
	names := map[*Group]string{}
	for _, g := range c.clusters {
		count := map[string]int{}
		for _, id := range g.Hunks {
			for n := range hunks[id].idents {
				if c.declaredIn(n, g) {
					count[n]++
				}
			}
		}
		name := path.Base(g.Files[0])
		best := 0
		for _, n := range sortedKeys(count) {
			if count[n] > best {
				name, best = n, count[n]
			}
		}
		names[g] = name
	}
	uses := map[string]int{}
	for _, n := range names {
		uses[n]++
	}
	for _, g := range c.clusters {
		name := names[g]
		if uses[name] > 1 { // two clusters, one name: say where each is
			name += " · " + componentLabel(c.area(g.Files[0]))
		}
		g.Label = fmt.Sprintf("%s · %d files", name, len(g.Files))
	}
}

func (c *clusterer) declaredIn(n string, g *Group) bool {
	for _, id := range c.names[n] {
		if c.unitOf[id] == g {
			return true
		}
	}
	return false
}

// symbolsOf lists the symbol ids a group's hunks touch.
func symbolsOf(g *Group, hunks map[string]*Hunk) []string {
	var out []string
	for _, id := range append(append([]string{}, g.Hunks...), g.Tests...) {
		out = appendNew(out, hunks[id].Symbols...)
	}
	return out
}
