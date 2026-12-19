package gdscript

import (
	"errors"
	"path"
	"slices"
	"sort"
	"strings"

	"github.com/cameron/code-evaluator/internal/lang"
	"github.com/cameron/code-evaluator/internal/model"
)

const graphNote = "GDScript files linked by res:// and relative paths in extends, preload() and load() (string literals), by extends of a class_name, and by uses of a class_name or an autoload singleton (project.godot) of the same Godot project; non-script resources are not edges; test files excluded"

// BuildGraph builds the file graph of each Godot project (the directory of
// a project.godot; the repository root when a file is in none). An edge
// links a script to another script of its project that it extends,
// preloads or loads by a literal path, or whose class_name or autoload
// name it uses.
func (a *Adapter) BuildGraph(in lang.GraphInput) (*lang.Graph, []model.Diagnostic) {
	g := lang.NewGraph()
	g.Note = graphNote
	ps, diags := readProjects(in)
	for _, f := range in.Files {
		if (f.Class == model.ClassSource || f.Class == model.ClassGenerated) && f.Parsed != nil {
			g.Nodes[f.Path] = true
			if name := f.Parsed.PackageName; name != "" { // its class_name
				ps.of(f.Path).globals[name] = f.Path
			}
		}
	}
	for _, f := range in.Files {
		if g.Nodes[f.Path] {
			diags = append(diags, ps.of(f.Path).link(g, f)...)
		}
	}
	return g, diags
}

// project is one Godot project: its root and the global names its
// scripts declare (class_name) or project.godot registers (autoloads).
type project struct {
	root    string
	globals map[string]string // name -> script
}

type projects struct {
	roots []string // longest first, "." last
	byDir map[string]*project
}

func (ps *projects) of(file string) *project { return ps.byDir[Root(ps.roots, file)] }

// readProjects finds every project.godot and reads its autoloads.
func readProjects(in lang.GraphInput) (*projects, []model.Diagnostic) {
	ps := &projects{roots: Roots(in.AllPaths), byDir: map[string]*project{}}
	var diags []model.Diagnostic
	for _, root := range ps.roots {
		pr := &project{root: root, globals: map[string]string{}}
		ps.byDir[root] = pr
		if root == "." && !slices.Contains(in.AllPaths, "project.godot") {
			continue
		}
		p := path.Join(root, "project.godot")
		src, err := read(in, p)
		if err != nil {
			diags = append(diags, model.Diagnostic{Severity: model.SevWarning, Code: "project_unreadable", Message: err.Error(), File: p, Language: "gdscript"})
			continue
		}
		for name, res := range Autoloads(src) {
			pr.globals[name] = Resolve(root, "", res)
		}
	}
	return ps, diags
}

// Roots are the Godot projects' roots in a snapshot: the directories of
// its project.godot files, innermost first, and "." (the repository root,
// for files in no project) last.
func Roots(allPaths []string) []string {
	var roots []string
	for _, p := range allPaths {
		if path.Base(p) == "project.godot" && path.Dir(p) != "." {
			roots = append(roots, path.Dir(p))
		}
	}
	sort.Slice(roots, func(i, j int) bool { return len(roots[i]) > len(roots[j]) })
	return append(roots, ".")
}

// Root is the root of the project a file is in (see Roots).
func Root(roots []string, file string) string { return lang.Owner(roots, path.Dir(file)) }

var errNoReader = errors.New("no reader for project files")

func read(in lang.GraphInput, p string) ([]byte, error) {
	if in.ReadFile == nil {
		return nil, errNoReader
	}
	return in.ReadFile(p)
}

// Resolve maps a resource path a script names to a repository path: res://
// from the project's root, a relative path from the script's directory;
// "" when it names neither (uid://, user://), or for a relative path
// without a script.
func Resolve(root, from, res string) string {
	if rest, ok := strings.CutPrefix(res, "res://"); ok {
		return path.Join(root, rest)
	}
	if strings.Contains(res, "://") || from == "" {
		return ""
	}
	return path.Join(path.Dir(from), res)
}

// link adds a script's edges: its path imports, the class it extends, and
// the global names it uses.
func (pr *project) link(g *lang.Graph, f lang.GraphFile) []model.Diagnostic {
	var diags []model.Diagnostic
	for _, imp := range f.Parsed.Imports {
		to := pr.target(imp, f.Path)
		switch {
		case g.Nodes[to]:
			g.AddEdge(f.Path, to, model.Location{File: f.Path, Line: imp.Line})
		case strings.HasSuffix(to, ".gd"):
			diags = append(diags, model.Diagnostic{Severity: model.SevInfo, Code: "import_unresolved", Message: imp.Path + " is not a script of the project",
				File: f.Path, Line: imp.Line, Language: "gdscript"})
		}
	}
	for name, to := range pr.globals {
		if f.Parsed.Refs[name] > 0 && g.Nodes[to] && g.Edges[f.Path][to] == nil { // an import is better evidence
			g.AddEdge(f.Path, to, model.Location{File: f.Path, Line: 1})
		}
	}
	return diags
}

// target is the script an import names: a resolved path, or the script
// declaring the class an extends names ("" for an engine class).
func (pr *project) target(imp model.Import, from string) string {
	if imp.Name == "extends" && !strings.ContainsAny(imp.Path, "/.") {
		return pr.globals[imp.Path]
	}
	return Resolve(pr.root, from, imp.Path)
}

// Autoloads are the singletons a project.godot registers in its [autoload]
// section (name -> resource path): entries enabled as globals, whose value
// starts with *.
func Autoloads(src []byte) map[string]string {
	out := map[string]string{}
	section := ""
	for _, ln := range strings.Split(string(src), "\n") {
		ln = strings.TrimSpace(ln)
		if strings.HasPrefix(ln, "[") {
			section = strings.Trim(ln, "[]")
			continue
		}
		name, val, ok := strings.Cut(ln, "=")
		if res, global := strings.CutPrefix(strings.Trim(val, `"`), "*"); ok && section == "autoload" && global {
			out[strings.TrimSpace(name)] = res
		}
	}
	return out
}
