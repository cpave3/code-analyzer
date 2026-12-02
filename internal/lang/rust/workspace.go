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
	w := &Workspace{modules: map[string]Module{}, children: map[string]map[string]string{}, libs: map[string]*Crate{}, parsed: parsed, exists: map[string]bool{}}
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
		if !strings.HasPrefix(imp.Name, "mod") || len(segs) == 0 {
			continue
		}
		if imp.Name == "mod inline" {
			w.child(file, strings.Join(segs, "::"), file)
			continue
		}
		target, tried := w.locate(file, dir, imp.Name, segs)
		if target == "" {
			w.Missing = append(w.Missing, MissingMod{File: file, Name: segs[len(segs)-1], Line: imp.Line, Cfg: strings.HasSuffix(imp.Name, " cfg"), Tried: tried})
			continue
		}
		w.child(file, strings.Join(segs, "::"), target)
		if _, seen := w.modules[target]; seen {
			continue
		}
		mp := append(append([]string{}, modPath...), segs...)
		w.modules[target] = Module{Crate: c, Path: mp}
		// children live in foo/ beside foo.rs, or beside a mod.rs or a file
		// loaded through #[path]
		next := strings.TrimSuffix(target, ".rs")
		if path.Base(target) == "mod.rs" || strings.HasPrefix(imp.Name, "mod path=") {
			next = path.Dir(target)
		}
		w.walk(c, target, mp, next)
	}
}

// locate finds the file of `mod name;` declared in file (inside the inline
// modules segs[:len-1]): name.rs or name/mod.rs in the child directory, or
// the #[path] given. It returns the paths it tried.
func (w *Workspace) locate(file, dir, decl string, segs []string) (string, []string) {
	name, inline := segs[len(segs)-1], segs[:len(segs)-1]
	childDir := path.Join(append([]string{dir}, inline...)...)
	tried := []string{path.Join(childDir, name+".rs"), path.Join(childDir, name, "mod.rs")}
	if attr, ok := strings.CutPrefix(decl, "mod path="); ok {
		base := path.Dir(file)
		if len(inline) > 0 {
			base = childDir
		}
		tried = []string{path.Clean(path.Join(base, strings.TrimSuffix(attr, " cfg")))}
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
	File     string // the module file it names (internal)
	External string // the crate it names outside the workspace ("" when internal or unknown)
	Rest     []string
}

// Resolve follows a path (crate::a::B, super::x, serde::Deserialize, a
// name imported by a use) from a file to the module file that declares what
// it names, through pub use re-exports. ok is false when the path cannot be
// placed: an unknown first name, or a file no target reaches.
func (w *Workspace) Resolve(from string, segs []string) (Resolution, bool) {
	return w.resolve(from, segs, 0)
}

func (w *Workspace) resolve(from string, segs []string, depth int) (Resolution, bool) {
	if len(segs) == 0 || depth > 6 {
		return Resolution{}, false
	}
	var cur string
	var rest []string
	switch segs[0] {
	case "crate", "$crate", "self", "super":
		cur, rest = w.anchor(from, segs)
	default:
		return w.named(from, segs, depth)
	}
	if cur == "" {
		return Resolution{}, false
	}
	return w.descend(cur, rest, depth), true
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
func (w *Workspace) named(from string, segs []string, depth int) (Resolution, bool) {
	head, rest := segs[0], segs[1:]
	if child, isChild := w.step(place{file: from}, head); isChild {
		return w.walkPath(child, rest, depth), true
	}
	if p, imported := w.imported(from, head); imported && !slices.Equal(p, segs[:1]) {
		return w.resolve(from, append(append([]string{}, p...), rest...), depth+1)
	}
	if c := w.crateNamed(from, head); c != nil {
		if _, walked := w.modules[c.Root]; walked {
			return w.descend(c.Root, rest, depth), true
		}
	}
	if m := w.ManifestOf(from); Builtin[head] || m != nil && m.dep(head) != nil {
		return Resolution{External: head, Rest: rest}, true
	}
	return Resolution{}, false
}

// descend follows names from a module file through child modules, then
// through a re-export of the first name that is not a module.
func (w *Workspace) descend(cur string, rest []string, depth int) Resolution {
	return w.walkPath(place{file: cur}, rest, depth)
}

// walkPath follows names from a module through child modules (inline ones
// included); at a name that is not a module it follows a re-export of it:
// through a re-exported module it goes on (pub use real as alias;
// alias::leaf), at a re-exported item it stops in the item's module.
func (w *Workspace) walkPath(at place, rest []string, depth int) Resolution {
	for i, s := range rest {
		if s == "*" {
			return Resolution{File: at.file}
		}
		if next, isChild := w.step(at, s); isChild {
			at = next
			continue
		}
		if len(at.inline) == 0 && depth <= 6 {
			switch target, module := w.reexport(at.file, s, depth); {
			case module:
				return w.descend(target, rest[i+1:], depth+1)
			case target != "":
				// an item: the names after it are its own (Thing::work), so
				// the path stops at the module that declares it
				return Resolution{File: target, Rest: rest[i+1:]}
			}
		}
		return Resolution{File: at.file, Rest: rest[i:]}
	}
	return Resolution{File: at.file}
}

// binding reads a use import: its path, the name it binds (the last
// segment, its alias, or * for a glob) and whether it is pub. ok is false
// for imports that are not use declarations.
func binding(imp model.Import) (segs []string, name string, pub, ok bool) {
	kind, alias, aliased := strings.Cut(imp.Name, " as ")
	if kind != "use" && kind != "pub use" {
		return nil, "", false, false
	}
	segs = strings.Split(imp.Path, "::")
	name = segs[len(segs)-1]
	if aliased {
		name = alias
	}
	return segs, name, kind == "pub use", true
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

// reexport follows `pub use path::name` (or an alias, or a glob) in a module
// file to the file that declares name, and says whether name is a module
// there (the re-exported path ends at a module) rather than an item in it;
// "" when the file declares it itself or does not re-export it.
func (w *Workspace) reexport(file, name string, depth int) (target string, module bool) {
	pf := w.parsed(file)
	if pf == nil || w.declaresItem(file, name) {
		return "", false
	}
	var globs [][]string
	for _, imp := range pf.Imports {
		segs, bound, pub, ok := binding(imp)
		switch {
		case !ok || !pub:
		case bound == "*":
			globs = append(globs, segs[:len(segs)-1])
		case bound == name:
			// nothing left over: the path named a module, not an item in one
			if r, ok := w.resolve(file, segs, depth+1); ok && r.File != "" {
				return r.File, len(r.Rest) == 0
			}
		}
	}
	for _, g := range globs {
		r, ok := w.resolve(file, append(append([]string{}, g...), name), depth+1)
		if ok && r.File != "" && w.declaresItem(r.File, name) {
			return r.File, false
		}
	}
	return "", false
}

// declaresItem: a file has a top-level symbol of that name.
func (w *Workspace) declaresItem(file, name string) bool {
	pf := w.parsed(file)
	return pf != nil && slices.ContainsFunc(pf.Symbols, func(s model.Symbol) bool { return s.Name == name && s.Container == "" })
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
