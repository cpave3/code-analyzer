package rust

import (
	"path"
	"slices"
	"sort"
	"strings"

	"github.com/cameron/code-evaluator/internal/model"
)

// Crate is one Cargo target: a library, binary, example, test, bench or
// build script, with its root file.
type Crate struct {
	Name    string    // the identifier code uses for it
	Root    string    // its root file
	Kind    string    // lib | bin | example | test | bench | build
	Package *Manifest // nil when no manifest governs it
}

// Module is a file's place in a crate's module tree.
type Module struct {
	Crate *Crate
	Path  []string // module path from the crate root
}

// MissingMod is a `mod name;` whose file is in the snapshot under none of its
// possible paths.
type MissingMod struct {
	File, Name string
	Line       int
	Cfg        bool // the declaration carries a #[cfg(...)]
	Tried      []string
}

// Workspace is the snapshot's Cargo packages, their targets and the module
// tree of each target, read from manifests and the files' parse results.
type Workspace struct {
	Manifests []*Manifest
	Crates    []*Crate
	Missing   []MissingMod
	Diags     []model.Diagnostic

	modules  map[string]Module
	children map[string]map[string]string // file -> child module name -> file (an inline module maps to its own file)
	vis      map[string]string            // file + "\x00" + child module name -> its visibility ("" private)
	libs     map[string]*Crate            // library crate name -> crate
	parsed   func(string) *model.ParsedFile
	exists   map[string]bool
}

// Builtin crates every Rust file may use without a manifest entry.
var Builtin = map[string]bool{"std": true, "core": true, "alloc": true, "proc_macro": true, "test": true}

// LoadWorkspace reads every Cargo.toml in the snapshot (outside target/ and
// vendored code), finds each package's targets and walks their module trees.
// parsed returns a file's parse result (nil when it has none).
func LoadWorkspace(paths []string, read func(string) ([]byte, error), parsed func(string) *model.ParsedFile) *Workspace {
	w := &Workspace{modules: map[string]Module{}, children: map[string]map[string]string{}, vis: map[string]string{}, libs: map[string]*Crate{}, parsed: parsed, exists: map[string]bool{}}
	for _, p := range paths {
		w.exists[p] = true
	}
	w.readManifests(paths, read)
	for _, m := range w.Manifests {
		if m.Package != "" {
			w.targets(m, paths)
		}
	}
	if len(w.Manifests) == 0 {
		w.inferCrates(paths)
	}
	// libraries first, so a module shared by targets belongs to the library
	sort.SliceStable(w.Crates, func(i, j int) bool { return w.Crates[i].Kind == "lib" && w.Crates[j].Kind != "lib" })
	for _, c := range w.Crates {
		if _, dup := w.libs[c.Name]; c.Kind == "lib" && !dup {
			w.libs[c.Name] = c
		}
		if _, seen := w.modules[c.Root]; !seen {
			w.modules[c.Root] = Module{Crate: c}
			w.walk(c, c.Root, nil, path.Dir(c.Root))
		}
	}
	return w
}

func (w *Workspace) readManifests(paths []string, read func(string) ([]byte, error)) {
	for _, p := range paths {
		if path.Base(p) != "Cargo.toml" || skipped(p) {
			continue
		}
		data, err := read(p)
		if err != nil {
			w.Diags = append(w.Diags, model.Diagnostic{Severity: model.SevWarning, Code: "cargo_unreadable", Message: err.Error(), File: p, Language: "rust"})
			continue
		}
		w.Manifests = append(w.Manifests, ParseManifest(p, data))
	}
}

// inferCrates makes, without any manifest, every lib.rs and main.rs a crate
// root, named after the directory above src/ (or its own directory).
func (w *Workspace) inferCrates(paths []string) {
	kinds := map[string]string{"lib.rs": "lib", "main.rs": "bin"}
	for _, p := range paths {
		kind := kinds[path.Base(p)]
		if kind == "" || skipped(p) {
			continue
		}
		dir := path.Dir(p)
		if path.Base(dir) == "src" {
			dir = path.Dir(dir)
		}
		w.Crates = append(w.Crates, &Crate{Name: strings.ReplaceAll(path.Base(dir), "-", "_"), Root: p, Kind: kind})
	}
}

func skipped(p string) bool {
	seg := "/" + p
	return strings.Contains(seg, "/target/") || strings.Contains(seg, "/vendor/") || strings.Contains(seg, "/node_modules/")
}

// targets adds a package's crates: [lib] or src/lib.rs, src/main.rs, [[bin]]
// and src/bin, examples, tests, benches and the build script.
func (w *Workspace) targets(m *Manifest, paths []string) {
	lib, libName := "src/lib.rs", m.Package
	if m.Lib != nil {
		lib, libName = cmpOr(m.Lib.Path, lib), cmpOr(m.Lib.Name, libName)
	}
	w.addCrate(m, libName, lib, "lib")
	w.addCrate(m, m.Package, "src/main.rs", "bin")
	for _, b := range m.Bins {
		if b.Path != "" {
			w.addCrate(m, cmpOr(b.Name, m.Package), b.Path, "bin")
		}
	}
	for _, dir := range []struct{ dir, kind string }{{"src/bin", "bin"}, {"examples", "example"}, {"tests", "test"}, {"benches", "bench"}} {
		prefix := path.Join(m.Dir, dir.dir) + "/"
		for _, p := range paths {
			if name := targetName(p, prefix); name != "" {
				w.addCrate(m, name, strings.TrimPrefix(p, m.Dir+"/"), dir.kind)
			}
		}
	}
	if m.Build != "false" {
		w.addCrate(m, "build_script_build", cmpOr(m.Build, "build.rs"), "build")
	}
}

// targetName is the target a file under a target directory roots: x for
// prefix/x.rs and prefix/x/main.rs, "" for anything else.
func targetName(p, prefix string) string {
	rest, ok := strings.CutPrefix(p, prefix)
	if !ok || !strings.HasSuffix(p, ".rs") {
		return ""
	}
	switch parts := strings.Split(rest, "/"); {
	case len(parts) == 1:
		return strings.TrimSuffix(rest, ".rs")
	case len(parts) == 2 && parts[1] == "main.rs":
		return parts[0]
	}
	return ""
}

// addCrate adds a target whose root (relative to the manifest) exists.
func (w *Workspace) addCrate(m *Manifest, name, rel, kind string) {
	root := path.Clean(path.Join(m.Dir, rel))
	if w.exists[root] {
		w.Crates = append(w.Crates, &Crate{Name: strings.ReplaceAll(name, "-", "_"), Root: root, Kind: kind, Package: m})
	}
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// walk follows a module file's mod declarations. dir is the directory its
// child modules live in.
func (w *Workspace) walk(c *Crate, file string, modPath []string, dir string) {
	pf := w.parsed(file)
	if pf == nil {
		return
	}
	for _, imp := range pf.Imports {
		segs := strings.Split(imp.Path, "::")[1:] // drop self
		d, isMod := ParseModDecl(imp.Name)
		if !isMod || len(segs) == 0 {
			continue
		}
		key := strings.Join(segs, "::")
		w.vis[file+"\x00"+key] = d.Vis
		if d.Inline {
			w.child(file, key, file)
			continue
		}
		target, tried := w.locate(file, dir, d.PathAttr, segs)
		if target == "" {
			w.Missing = append(w.Missing, MissingMod{File: file, Name: segs[len(segs)-1], Line: imp.Line, Cfg: d.Cfg, Tried: tried})
			continue
		}
		w.child(file, key, target)
		if _, seen := w.modules[target]; seen {
			continue
		}
		mp := append(append([]string{}, modPath...), segs...)
		w.modules[target] = Module{Crate: c, Path: mp}
		// children live in foo/ beside foo.rs, or beside a mod.rs or a file
		// loaded through #[path]
		next := strings.TrimSuffix(target, ".rs")
		if path.Base(target) == "mod.rs" || d.PathAttr != "" {
			next = path.Dir(target)
		}
		w.walk(c, target, mp, next)
	}
}

// locate finds the file of `mod name;` declared in file (inside the inline
// modules segs[:len-1]): name.rs or name/mod.rs in the child directory, or
// the #[path] given. It returns the paths it tried.
func (w *Workspace) locate(file, dir, pathAttr string, segs []string) (string, []string) {
	name, inline := segs[len(segs)-1], segs[:len(segs)-1]
	childDir := path.Join(append([]string{dir}, inline...)...)
	tried := []string{path.Join(childDir, name+".rs"), path.Join(childDir, name, "mod.rs")}
	if pathAttr != "" {
		base := path.Dir(file)
		if len(inline) > 0 {
			base = childDir
		}
		tried = []string{path.Clean(path.Join(base, pathAttr))}
	}
	for _, t := range tried {
		if w.exists[t] {
			return t, tried
		}
	}
	return "", tried
}

func (w *Workspace) child(file, name, target string) {
	if w.children[file] == nil {
		w.children[file] = map[string]string{}
	}
	w.children[file][name] = target
}

// ModuleOf is a file's place in a module tree (ok false for a file no target
// reaches).
func (w *Workspace) ModuleOf(file string) (Module, bool) {
	m, ok := w.modules[file]
	return m, ok
}

// Nested reports whether one of two module files is nested in the other:
// both are in one crate's module tree and one's module path starts with the
// other's (a crate root is the ancestor of all its modules).
func (w *Workspace) Nested(a, b string) bool {
	ma, okA := w.modules[a]
	mb, okB := w.modules[b]
	if !okA || !okB || ma.Crate != mb.Crate || a == b {
		return false
	}
	short, long := ma.Path, mb.Path
	if len(short) > len(long) {
		short, long = long, short
	}
	return len(short) < len(long) && slices.Equal(short, long[:len(short)])
}

// fileOf is the file of a module path in a crate ("" when unknown).
func (w *Workspace) fileOf(c *Crate, modPath []string) string {
	at := place{file: c.Root}
	for _, s := range modPath {
		next, ok := w.step(at, s)
		if !ok {
			return ""
		}
		at = next
	}
	return at.file
}

// place is a module: its file, and the inline modules within it.
type place struct {
	file   string
	inline []string
}

// step goes from a module to its child module of that name: another file,
// or an inline module of the same file.
func (w *Workspace) step(at place, name string) (place, bool) {
	segs := append(append([]string{}, at.inline...), name)
	target, ok := w.children[at.file][strings.Join(segs, "::")]
	switch {
	case !ok:
		return at, false
	case target == at.file:
		return place{file: target, inline: segs}, true
	}
	return place{file: target}, true
}

// ManifestOf is the package manifest governing a file: the nearest Cargo.toml
// with a [package] above it.
func (w *Workspace) ManifestOf(file string) *Manifest {
	var best *Manifest
	for _, m := range w.Manifests {
		if m.Package == "" || !(m.Dir == "." || strings.HasPrefix(file, m.Dir+"/")) {
			continue
		}
		if best == nil || len(m.Dir) > len(best.Dir) {
			best = m
		}
	}
	return best
}

// Resolution is where a path leads.
type Resolution struct {
	File     string // the module file that declares what it names (internal)
	External string // the crate it names outside the workspace ("" when internal or unknown)
	// Item is the item the path reached in File (its declared name, after
	// any re-exports), "" when it reached a module or stopped at a name it
	// could not find. Rest are the names after the item, or from the name
	// not found on.
	Item string
	// ItemIn is the inline module path within File that declares Item
	// (inner.deep for mod inner { mod deep { .. } }), "" at the file's top
	// level: the symbol with Name Item and Container ItemIn.
	ItemIn string
	Rest   []string
}

// Resolve follows a path (crate::a::B, super::x, serde::Deserialize, a
// name imported by a use) from a file to the module file that declares what
// it names, through re-exports (named and glob, each hop's visibility
// checked from the module that names the path). ok is false when the path
// cannot be placed: an unknown first name, or a file no target reaches.
//
// Whenever what a name is cannot be decided (two globs bring it in, two
// enum globs might, a re-export cycle), the path stops at the module whose
// re-export left it open: a true, less precise edge. It never guesses a
// target, so no edge, rule violation or cycle rests on a guess.
func (w *Workspace) Resolve(from string, segs []string) (Resolution, bool) {
	r, _, ok := w.trace(from, segs, place{file: from}, map[string]bool{})
	return r, ok
}

// hop is what one name is in a module: a module (at), or an item declared
// in at's file under the name item.
type hop struct {
	at   place
	item string
}

// key identifies a hop: two globs that reach the same thing agree.
func (h hop) key() string {
	return h.at.file + "\x00" + strings.Join(h.at.inline, "::") + "\x00" + h.item
}

// trace resolves a path named in module viewer and also returns what it
// ends at, so a re-export of it is known to be a module or an item. seen
// holds the re-exports being followed, so a re-export cycle ends.
func (w *Workspace) trace(from string, segs []string, viewer place, seen map[string]bool) (Resolution, hop, bool) {
	if len(segs) == 0 {
		return Resolution{}, hop{}, false
	}
	switch segs[0] {
	case "crate", "$crate", "self", "super":
		cur, rest := w.anchor(from, segs)
		if cur == "" {
			return Resolution{}, hop{}, false
		}
		r, end := w.walkPath(place{file: cur}, rest, viewer, seen)
		return r, end, true
	}
	return w.named(from, segs, viewer, seen)
}

// anchor is the module file a path through crate, self or super starts
// from, and the names after it ("" when the file is in no module tree or
// climbs above its crate).
func (w *Workspace) anchor(from string, segs []string) (string, []string) {
	if segs[0] == "self" {
		return from, segs[1:]
	}
	mod, ok := w.modules[from]
	if !ok {
		return "", nil
	}
	if segs[0] != "super" {
		return mod.Crate.Root, segs[1:]
	}
	up := 0
	for up < len(segs) && segs[up] == "super" {
		up++
	}
	if up > len(mod.Path) {
		return "", nil
	}
	return w.fileOf(mod.Crate, mod.Path[:len(mod.Path)-up]), segs[up:]
}

// named resolves a path that starts with a name: a child module, a name a
// use brought in, a workspace library, or an external crate.
func (w *Workspace) named(from string, segs []string, viewer place, seen map[string]bool) (Resolution, hop, bool) {
	head, rest := segs[0], segs[1:]
	if child, isChild := w.step(place{file: from}, head); isChild {
		r, end := w.walkPath(child, rest, viewer, seen)
		return r, end, true
	}
	if p, imported := w.imported(from, head); imported && !slices.Equal(p, segs[:1]) && !seen["use\x00"+from+"\x00"+head] {
		seen["use\x00"+from+"\x00"+head] = true
		return w.trace(from, append(append([]string{}, p...), rest...), viewer, seen)
	}
	if c := w.crateNamed(from, head); c != nil {
		if _, walked := w.modules[c.Root]; walked {
			r, end := w.walkPath(place{file: c.Root}, rest, viewer, seen)
			return r, end, true
		}
	}
	if m := w.ManifestOf(from); Builtin[head] || m != nil && m.dep(head) != nil {
		return Resolution{External: head, Rest: rest}, hop{item: head}, true
	}
	return Resolution{}, hop{}, false
}

// walkPath follows names from a module, one rule per name: what the name is
// in the current module, seen from viewer (lookup), decides; a module is
// entered and the walk goes on, an item ends it in the file that declares
// the item, and a name not found ends it where it is.
func (w *Workspace) walkPath(at place, rest []string, viewer place, seen map[string]bool) (Resolution, hop) {
	for i, s := range rest {
		if s == "*" {
			break
		}
		h, found := w.lookup(at, s, viewer, seen)
		switch {
		case !found:
			return Resolution{File: at.file, Rest: rest[i:]}, hop{at: at, item: s}
		case h.item != "":
			return Resolution{File: h.at.file, Item: h.item, ItemIn: strings.Join(h.at.inline, "."), Rest: rest[i+1:]}, h
		}
		at = h.at
	}
	return Resolution{File: at.file}, hop{at: at}
}

// lookup is what a name is in a module as viewer can name it: a child
// module or an item declared there whose visibility reaches viewer, or what
// a re-export there whose own visibility reaches viewer brings in.
func (w *Workspace) lookup(at place, name string, viewer place, seen map[string]bool) (hop, bool) {
	if child, ok := w.step(at, name); ok && w.visible(w.vis[at.file+"\x00"+strings.Join(append(append([]string{}, at.inline...), name), "::")], at, viewer) {
		return hop{at: child}, true
	}
	if vis, ok := w.declared(at, name); ok && w.visible(vis, at, viewer) {
		return hop{at: at, item: name}, true
	}
	key := at.file + "\x00" + strings.Join(at.inline, "::") + "\x00" + name
	if len(at.inline) > 0 || seen[key] {
		return hop{}, false
	}
	seen[key] = true
	defer delete(seen, key)
	return w.reexported(at, name, viewer, seen)
}

// reexported is what a module file's use declarations visible to viewer
// bring in under name: a named one first (it shadows globs), then globs. A
// glob of a module brings in what that module holds, seen from viewer, so
// an item re-exported outward needs both the glob and itself to reach
// viewer; a glob of an enum brings in its variants. Two candidates are an
// ambiguity: the path stops here.
func (w *Workspace) reexported(at place, name string, viewer place, seen map[string]bool) (hop, bool) {
	pf := w.parsed(at.file)
	if pf == nil {
		return hop{}, false
	}
	for _, imp := range pf.Imports {
		// the use's own module names its target
		if segs, bound, vis, ok := binding(imp); ok && bound == name && w.visible(vis, at, viewer) {
			if _, end, ok := w.trace(at.file, segs, at, seen); ok && end.at.file != "" {
				return end, true
			}
		}
	}
	return w.throughGlobs(at, name, viewer, seen)
}

// throughGlobs is what a module's visible globs bring in under name: one
// module candidate, or else the one enum whose variants may hold it; with
// two candidates (or two enums and no module candidate) it is open and the
// path stops at the re-exporting module.
func (w *Workspace) throughGlobs(at place, name string, viewer place, seen map[string]bool) (hop, bool) {
	var hits, enums []hop
	for _, imp := range w.parsed(at.file).Imports {
		segs, bound, vis, ok := binding(imp)
		if !ok || bound != "*" || !w.visible(vis, at, viewer) {
			continue
		}
		_, end, ok := w.trace(at.file, segs[:len(segs)-1], at, seen)
		switch {
		case !ok || end.at.file == "":
		case end.item == "":
			if h, found := w.lookup(end.at, name, viewer, seen); found && !slices.ContainsFunc(hits, func(x hop) bool { return x.key() == h.key() }) {
				hits = append(hits, h)
			}
		case w.enumVisible(end, viewer):
			enums = append(enums, hop{at: end.at, item: name})
		}
	}
	switch {
	case len(hits) == 1:
		return hits[0], true
	case len(hits) == 0 && len(enums) == 1:
		return enums[0], true // in code that compiles, the name is that enum's variant
	case len(hits) == 0 && len(enums) == 0:
		return hop{}, false
	}
	return hop{at: at, item: name}, true
}

// enumVisible: a hop ends at an enum whose visibility reaches viewer.
func (w *Workspace) enumVisible(h hop, viewer place) bool {
	pf := w.parsed(h.at.file)
	if pf == nil {
		return false
	}
	container := strings.Join(h.at.inline, ".")
	for _, s := range pf.Symbols {
		if s.Name == h.item && s.Container == container && s.Kind == model.KindType && s.Signature == "enum" {
			return w.visible(s.Visibility, h.at, viewer)
		}
	}
	return false
}

// visible: something declared in module decl with visibility vis can be
// named from module viewer. Private (and pub(self)) reaches decl and its
// descendants, pub(super) its parent's, pub(in path) that module's,
// pub(crate) the crate, pub everything. A file in no module tree cannot be
// judged and does not restrict.
func (w *Workspace) visible(vis string, decl, viewer place) bool {
	dm, okD := w.modules[decl.file]
	vm, okV := w.modules[viewer.file]
	if !okD || !okV {
		return true // a file no target reaches: nothing to judge by
	}
	declPath := append(append([]string{}, dm.Path...), decl.inline...)
	viewPath := append(append([]string{}, vm.Path...), viewer.inline...)
	within := func(scope []string) bool {
		return dm.Crate == vm.Crate && len(viewPath) >= len(scope) && slices.Equal(viewPath[:len(scope)], scope)
	}
	switch {
	case vis == "pub":
		return true
	case vis == "pub(crate)":
		return dm.Crate == vm.Crate
	case vis == "pub(super)":
		return within(declPath[:max(len(declPath)-1, 0)])
	case strings.HasPrefix(vis, "pub(in"):
		scope, ok := scopePath(strings.TrimSuffix(strings.TrimPrefix(vis, "pub(in"), ")"), declPath)
		return ok && within(scope)
	}
	return within(declPath) // private, pub(self)
}

// scopePath is the module path a pub(in ...) restriction names, from the
// declaring module's path.
func scopePath(p string, declPath []string) ([]string, bool) {
	segs := strings.Split(p, "::")
	switch segs[0] {
	case "crate":
		return segs[1:], true
	case "self":
		return append(append([]string{}, declPath...), segs[1:]...), true
	case "super":
		up := 0
		for up < len(segs) && segs[up] == "super" {
			up++
		}
		if up > len(declPath) {
			return nil, false
		}
		return append(append([]string{}, declPath[:len(declPath)-up]...), segs[up:]...), true
	}
	return nil, false
}

// declared is the visibility of a symbol a module declares at its level,
// and whether it declares one.
func (w *Workspace) declared(at place, name string) (string, bool) {
	pf := w.parsed(at.file)
	if pf == nil {
		return "", false
	}
	container := strings.Join(at.inline, ".")
	for _, s := range pf.Symbols {
		if s.Name == name && s.Container == container {
			return s.Visibility, true
		}
	}
	return "", false
}

// binding reads a use import: its path, the name it binds (the last
// segment, its alias, or * for a glob) and its visibility ("" private). ok
// is false for imports that are not use declarations.
func binding(imp model.Import) (segs []string, name, vis string, ok bool) {
	kind, alias, aliased := strings.Cut(imp.Name, " as ")
	vis, isUse := strings.CutSuffix(kind, " use")
	if kind != "use" && (!isUse || !strings.HasPrefix(vis, "pub")) {
		return nil, "", "", false
	}
	if kind == "use" {
		vis = ""
	}
	segs = strings.Split(imp.Path, "::")
	name = segs[len(segs)-1]
	if aliased {
		name = alias
	}
	return segs, name, vis, true
}

// imported is the full path a name was brought into a file by (use a::b::Name
// or use a::b::X as Name).
func (w *Workspace) imported(file, name string) ([]string, bool) {
	pf := w.parsed(file)
	if pf == nil || name == "*" || name == "self" {
		return nil, false
	}
	for _, imp := range pf.Imports {
		if segs, bound, _, ok := binding(imp); ok && bound == name {
			return segs, true
		}
	}
	return nil, false
}

// crateNamed is the workspace library a file may name: its own package's
// library, or a library its package depends on (by path or through the
// workspace; a renamed dependency by its key), or any workspace library when
// no manifest governs the file.
func (w *Workspace) crateNamed(from, name string) *Crate {
	m := w.ManifestOf(from)
	if m == nil {
		return w.libs[name]
	}
	if c := w.libs[name]; c != nil && c.Package == m {
		return c
	}
	d := m.dep(name)
	if d == nil {
		return nil
	}
	dir, rel, pkg := m.Dir, d.Path, d.Package
	if root := w.workspaceRoot(m); d.Workspace && root != nil {
		// inherited: the workspace entry gives the path (from the root) and
		// the package
		wd := root.WorkspaceDeps[d.Key]
		dir, rel, pkg = root.Dir, wd.Path, cmpOr(pkg, wd.Package)
	}
	if c := w.libAt(path.Join(dir, rel)); rel != "" && c != nil {
		return c
	}
	return w.libs[strings.ReplaceAll(cmpOr(pkg, name), "-", "_")]
}

// workspaceRoot is the nearest manifest with a [workspace] table at or above
// a package's directory (nil when none).
func (w *Workspace) workspaceRoot(m *Manifest) *Manifest {
	var best *Manifest
	for _, r := range w.Manifests {
		if r.Workspace && (r.Dir == "." || r.Dir == m.Dir || strings.HasPrefix(m.Dir, r.Dir+"/")) && (best == nil || len(r.Dir) > len(best.Dir)) {
			best = r
		}
	}
	return best
}

// libAt is the library target of the package in a directory (nil when none).
func (w *Workspace) libAt(dir string) *Crate {
	dir = path.Clean(dir)
	for _, c := range w.Crates {
		if c.Kind == "lib" && c.Package != nil && c.Package.Dir == dir {
			return c
		}
	}
	return nil
}

// dep is the dependency code names as name (nil when none).
func (m *Manifest) dep(name string) *Dep {
	for i := range m.Deps {
		if m.Deps[i].CrateName() == name {
			return &m.Deps[i]
		}
	}
	return nil
}

// Lib is the library crate of that name in the workspace (nil when none).
func (w *Workspace) Lib(name string) *Crate { return w.libs[name] }

type noReader struct{}

func (noReader) Error() string { return "no reader" }

var errNoReader error = noReader{}

// Parsed is a file's parse result as the workspace was given it.
func (w *Workspace) Parsed(file string) *model.ParsedFile { return w.parsed(file) }

// Children are a module file's child modules by name (an inline module maps
// to the file itself).
func (w *Workspace) Children(file string) map[string]string { return w.children[file] }
