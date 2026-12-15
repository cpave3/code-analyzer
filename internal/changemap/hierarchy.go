package changemap

import (
	"maps"
	"path"
	"slices"
	"strings"
)

// MaxTop is the most boxes the first screen shows; past it, areas that share
// a parent directory are put in a group.
const MaxTop = 10

// manifestNames are the files that make a directory a project or package.
var manifestNames = map[string]bool{"package.json": true, "go.mod": true, "Cargo.toml": true}

func isManifest(p string) bool {
	b := path.Base(p)
	return manifestNames[b] || strings.HasSuffix(b, ".csproj")
}

// hierarchy places a path at repo → (group) → area → project → file. A
// project is the nearest directory holding a manifest; its area is the
// directory above it (notifications holds Agx.Notifications.Domain), unless
// that directory is itself a package root or the repository root, or holds
// other areas: then the project is its own area (apps/agx.staff-portal).
// Areas come from every manifest of the snapshot, so a unit's place does not
// depend on what changed.
type hierarchy struct {
	manifests map[string]bool
	areaOfDir map[string]string // manifest dir → area dir
	areas     map[string]bool
	areaOf    map[string]string // file → area dir
	projOf    map[string]string // file → project dir ("" when none or same as area)
	groupOf   map[string]string // area dir → group dir ("" = top level)
}

func newHierarchy(allPaths []string) *hierarchy {
	h := &hierarchy{manifests: map[string]bool{}, areaOfDir: map[string]string{}, areas: map[string]bool{},
		areaOf: map[string]string{}, projOf: map[string]string{}, groupOf: map[string]string{}}
	for _, p := range allPaths {
		if isManifest(p) && path.Dir(p) != "." {
			h.manifests[path.Dir(p)] = true
		}
	}
	cand := map[string]bool{}
	for m := range h.manifests {
		cand[h.candidateArea(m)] = true
	}
	for m := range h.manifests {
		a := h.candidateArea(m)
		if holdsOther(a, cand) {
			a = m // an area may not hold another: its projects are areas
		}
		h.areaOfDir[m] = a
		h.areas[a] = true
	}
	return h
}

// project is the nearest manifest directory above p, or "".
func (h *hierarchy) project(p string) string {
	for d := path.Dir(p); d != "." && d != "/"; d = path.Dir(d) {
		if h.manifests[d] {
			return d
		}
	}
	return ""
}

func (h *hierarchy) candidateArea(proj string) string {
	parent := path.Dir(proj)
	if parent == "." || h.manifests[parent] {
		return proj
	}
	return parent
}

// area is a file's area: its project's, else the deepest area holding it.
func (h *hierarchy) area(f string) string {
	if proj := h.project(f); proj != "" {
		return h.areaOfDir[proj]
	}
	return deepestHolder(f, h.areas)
}

// place assigns an area and project to every file.
func (h *hierarchy) place(files []string) {
	for _, f := range files {
		a := h.area(f)
		h.areaOf[f] = a
		if proj := h.project(f); proj != "" && proj != a {
			h.projOf[f] = proj
		}
	}
}

func holdsOther(a string, areas map[string]bool) bool {
	for b := range areas {
		if b != a && strings.HasPrefix(b, a+"/") {
			return true
		}
	}
	return false
}

// deepestHolder is the deepest area that contains f, else its top
// directory ("." for a file at the root).
func deepestHolder(f string, areas map[string]bool) string {
	best := ""
	for a := range areas {
		if strings.HasPrefix(f, a+"/") && len(a) > len(best) {
			best = a
		}
	}
	if best != "" {
		return best
	}
	if i := strings.IndexByte(f, '/'); i > 0 {
		return f[:i]
	}
	return "."
}

// group merges areas with a common parent directory, the largest set
// first, until the counted areas (the changed ones) fit on one screen.
func (h *hierarchy) group(counted map[string]bool) {
	top := func() int {
		n, groups := 0, map[string]bool{}
		for a := range counted {
			if g := h.groupOf[a]; g != "" {
				groups[g] = true
			} else {
				n++
			}
		}
		return n + len(groups)
	}
	for top() > MaxTop {
		parent := largestParent(counted, h.groupOf)
		if parent == "" {
			return
		}
		for a := range h.allAreas() {
			if h.groupOf[a] == "" && path.Dir(a) == parent {
				h.groupOf[a] = parent
			}
		}
	}
}

func largestParent(counted map[string]bool, grouped map[string]string) string {
	n := map[string]int{}
	for a := range counted {
		if grouped[a] == "" && a != "." {
			n[path.Dir(a)]++
		}
	}
	best := ""
	for p, c := range n {
		beats := best == "" || c > n[best] || c == n[best] && p < best // more areas, then the first path
		if c >= 2 && beats {
			best = p
		}
	}
	return best
}

func (h *hierarchy) allAreas() map[string]bool {
	out := map[string]bool{}
	for _, a := range h.areaOf {
		out[a] = true
	}
	return out
}

// chain returns the ancestor node ids of a file, top first: group, area,
// project (each only when it exists).
func (h *hierarchy) chain(f string) []*Node {
	a := h.areaOf[f]
	var out []*Node
	if g := h.groupOf[a]; g != "" {
		label := g + "/"
		if g == "." {
			label = "(root)/"
		}
		out = append(out, &Node{ID: "g:" + g, Kind: KindGroup, Label: label, Path: g})
	}
	out = append(out, &Node{ID: "a:" + a, Kind: KindArea, Label: areaLabel(a, h.groupOf[a]), Path: a})
	if p := h.projOf[f]; p != "" {
		out = append(out, &Node{ID: "p:" + p, Kind: KindProject, Label: strings.TrimPrefix(p, a+"/"), Path: p})
	}
	for i := 1; i < len(out); i++ {
		out[i].Parent = out[i-1].ID
	}
	return out
}

func areaLabel(a, group string) string {
	if a == "." {
		return "(root)"
	}
	if group != "" {
		return strings.TrimPrefix(a, group+"/")
	}
	return a
}

// fileLabel is a file's path below its project (or area).
func (h *hierarchy) fileLabel(f string) string {
	base := h.projOf[f]
	if base == "" {
		base = h.areaOf[f]
	}
	if base == "." {
		return f
	}
	return strings.TrimPrefix(f, base+"/")
}

// parentOf is the id of the node a file hangs under.
func (h *hierarchy) parentOf(f string) string {
	if p := h.projOf[f]; p != "" {
		return "p:" + p
	}
	return "a:" + h.areaOf[f]
}

// sortedSet is a set's members in order.
func sortedSet(m map[string]bool) []string { return slices.Sorted(maps.Keys(m)) }
