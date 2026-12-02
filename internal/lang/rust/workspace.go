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
	for _, m := range w.Manifests {
		if m.Package != "" {
			w.targets(m, paths)
		}
	}
	if len(w.Manifests) == 0 {
		// No manifest: every lib.rs and main.rs is a crate root, named after
		// the directory above src/ (or its own directory).
		for _, p := range paths {
			if b := path.Base(p); (b == "lib.rs" || b == "main.rs") && !skipped(p) {
				dir := path.Dir(p)
				if path.Base(dir) == "src" {
					dir = path.Dir(dir)
				}
				kind := map[string]string{"lib.rs": "lib", "main.rs": "bin"}[b]
				w.Crates = append(w.Crates, &Crate{Name: strings.ReplaceAll(path.Base(dir), "-", "_"), Root: p, Kind: kind})
			}
		}
	}
	// libraries first, so a module shared by targets belongs to the library
	sort.SliceStable(w.Crates, func(i, j int) bool { return w.Crates[i].Kind == "lib" && w.Crates[j].Kind != "lib" })
	for _, c := range w.Crates {
		if c.Kind == "lib" {
			if _, dup := w.libs[c.Name]; !dup {
				w.libs[c.Name] = c
			}
		}
	}
	for _, c := range w.Crates {
		if _, seen := w.modules[c.Root]; seen || !w.exists[c.Root] {
			continue
		}
		w.modules[c.Root] = Module{Crate: c}
		w.walk(c, c.Root, nil, path.Dir(c.Root))
	}
	return w
}

func skipped(p string) bool {
	seg := "/" + p
	return strings.Contains(seg, "/target/") || strings.Contains(seg, "/vendor/") || strings.Contains(seg, "/node_modules/")
}

// targets adds a package's crates: [lib] or src/lib.rs, src/main.rs, [[bin]]
// and src/bin, examples, tests, benches and the build script.
func (w *Workspace) targets(m *Manifest, paths []string) {
	under := func(rel string) string { return path.Clean(path.Join(m.Dir, rel)) }
	add := func(name, root, kind string) {
		if w.exists[root] {
			w.Crates = append(w.Crates, &Crate{Name: strings.ReplaceAll(name, "-", "_"), Root: root, Kind: kind, Package: m})
		}
	}
	lib := under("src/lib.rs")
	libName := m.Package
	if m.Lib != nil {
		if m.Lib.Path != "" {
			lib = under(m.Lib.Path)
		}
		if m.Lib.Name != "" {
			libName = m.Lib.Name
		}
	}
	add(libName, lib, "lib")
	add(m.Package, under("src/main.rs"), "bin")
	for _, b := range m.Bins {
		if b.Path != "" {
			add(cmpOr(b.Name, m.Package), under(b.Path), "bin")
		}
	}
	for _, dir := range []struct{ dir, kind string }{{"src/bin", "bin"}, {"examples", "example"}, {"tests", "test"}, {"benches", "bench"}} {
		prefix := under(dir.dir) + "/"
		for _, p := range paths {
			rest, ok := strings.CutPrefix(p, prefix)
			if !ok || !strings.HasSuffix(p, ".rs") {
				continue
			}
			switch parts := strings.Split(rest, "/"); {
			case len(parts) == 1:
				add(strings.TrimSuffix(rest, ".rs"), p, dir.kind)
			case len(parts) == 2 && parts[1] == "main.rs":
				add(parts[0], p, dir.kind)
			}
		}
	}
	switch m.Build {
	case "false":
	case "":
		add("build_script_build", under("build.rs"), "build")
	default:
		add("build_script_build", under(m.Build), "build")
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
		if !strings.HasPrefix(imp.Name, "mod") {
			continue
		}
		segs := strings.Split(imp.Path, "::")[1:] // drop self
		if len(segs) == 0 {
			continue
		}
		if imp.Name == "mod inline" {
			w.child(file, strings.Join(segs, "::"), file)
			continue
		}
		name := segs[len(segs)-1]
		inline := segs[:len(segs)-1]
		childDir := path.Join(append([]string{dir}, inline...)...)
		var tried []string
		if attr, ok := strings.CutPrefix(imp.Name, "mod path="); ok {
			attr = strings.TrimSuffix(attr, " cfg")
			base := path.Dir(file)
			if len(inline) > 0 {
				base = childDir
			}
			tried = []string{path.Clean(path.Join(base, attr))}
		} else {
			tried = []string{path.Join(childDir, name+".rs"), path.Join(childDir, name, "mod.rs")}
		}
		target := ""
		for _, t := range tried {
			if w.exists[t] {
				target = t
				break
			}
		}
		if target == "" {
			w.Missing = append(w.Missing, MissingMod{File: file, Name: name, Line: imp.Line, Cfg: strings.HasSuffix(imp.Name, " cfg"), Tried: tried})
			continue
		}
		w.child(file, strings.Join(segs, "::"), target)
		if _, seen := w.modules[target]; seen {
			continue
		}
		mp := append(append(append([]string{}, modPath...), inline...), name)
		w.modules[target] = Module{Crate: c, Path: mp}
		next := path.Join(path.Dir(target), strings.TrimSuffix(path.Base(target), ".rs"))
		if path.Base(target) == "mod.rs" {
			next = path.Dir(target)
		}
		w.walk(c, target, mp, next)
	}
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
	cur := c.Root
	for _, s := range modPath {
		next, ok := w.children[cur][s]
		if !ok {
			return ""
		}
		cur = next
	}
	return cur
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
	mod, ok := w.modules[from]
	head, rest := segs[0], segs[1:]
	cur := ""
	switch head {
	case "crate", "$crate":
		if !ok {
			return Resolution{}, false
		}
		cur = mod.Crate.Root
	case "self":
		cur = from
	case "super":
		if !ok {
			return Resolution{}, false
		}
		up := 0
		for up < len(segs) && segs[up] == "super" {
			up++
		}
		if up > len(mod.Path) {
			return Resolution{}, false
		}
		cur, rest = w.fileOf(mod.Crate, mod.Path[:len(mod.Path)-up]), segs[up:]
	default:
		if child, isChild := w.children[from][head]; isChild {
			cur = child
			break
		}
		if p, imported := w.imported(from, head); imported && !slices.Equal(p, segs[:1]) {
			return w.resolve(from, append(append([]string{}, p...), rest...), depth+1)
		}
		if c := w.crateNamed(from, head); c != nil {
			if _, walked := w.modules[c.Root]; walked {
				cur = c.Root
				break
			}
		}
		if Builtin[head] || w.declares(from, head) {
			return Resolution{External: head, Rest: rest}, true
		}
		return Resolution{}, false
	}
	if cur == "" {
		return Resolution{}, false
	}
	for i, s := range rest {
		if s == "*" {
			return Resolution{File: cur}, true
		}
		if next, isChild := w.children[cur][s]; isChild {
			cur = next
			continue
		}
		if target := w.reexport(cur, s, depth); target != "" {
			return Resolution{File: target, Rest: rest[i+1:]}, true
		}
		return Resolution{File: cur, Rest: rest[i:]}, true
	}
	return Resolution{File: cur}, true
}

// imported is the full path a name was brought into a file by (use a::b::Name
// or use a::b::X as Name).
func (w *Workspace) imported(file, name string) ([]string, bool) {
	pf := w.parsed(file)
	if pf == nil {
		return nil, false
	}
	for _, imp := range pf.Imports {
		if imp.Name != "use" && !strings.HasPrefix(imp.Name, "use as ") && imp.Name != "pub use" && !strings.HasPrefix(imp.Name, "pub use as ") {
			continue
		}
		segs := strings.Split(imp.Path, "::")
		alias := segs[len(segs)-1]
		if _, a, has := strings.Cut(imp.Name, " as "); has {
			alias = a
		}
		if alias == name && alias != "*" && alias != "self" {
			return segs, true
		}
	}
	return nil, false
}

// reexport follows `pub use path::name` (or an alias, or a glob) in a module
// file to the file that declares name; "" when the file declares it itself
// or does not re-export it.
func (w *Workspace) reexport(file, name string, depth int) string {
	pf := w.parsed(file)
	if pf == nil {
		return ""
	}
	for _, s := range pf.Symbols {
		if s.Name == name && s.Container == "" {
			return ""
		}
	}
	var globs [][]string
	for _, imp := range pf.Imports {
		if !strings.HasPrefix(imp.Name, "pub use") {
			continue
		}
		segs := strings.Split(imp.Path, "::")
		alias := segs[len(segs)-1]
		if _, a, has := strings.Cut(imp.Name, " as "); has {
			alias = a
		}
		switch {
		case alias == "*":
			globs = append(globs, segs[:len(segs)-1])
		case alias == name:
			if r, ok := w.resolve(file, segs, depth+1); ok && r.File != "" {
				return r.File
			}
		}
	}
	for _, g := range globs {
		r, ok := w.resolve(file, append(append([]string{}, g...), name), depth+1)
		if ok && r.File != "" && w.declaresItem(r.File, name) {
			return r.File
		}
	}
	return ""
}

// declaresItem: a file has a top-level symbol of that name.
func (w *Workspace) declaresItem(file, name string) bool {
	pf := w.parsed(file)
	if pf == nil {
		return false
	}
	for _, s := range pf.Symbols {
		if s.Name == name && s.Container == "" {
			return true
		}
	}
	return false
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
	for _, d := range m.Deps {
		if d.CrateName() != name {
			continue
		}
		target := name
		if d.Package != "" {
			target = strings.ReplaceAll(d.Package, "-", "_")
		}
		if c := w.libs[target]; c != nil {
			return c
		}
	}
	return nil
}

// declares: the governing manifest declares a dependency of that crate name.
func (w *Workspace) declares(from, name string) bool {
	m := w.ManifestOf(from)
	if m == nil {
		return false
	}
	for _, d := range m.Deps {
		if d.CrateName() == name {
			return true
		}
	}
	return false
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
