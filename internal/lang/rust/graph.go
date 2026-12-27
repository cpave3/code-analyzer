package rust

import (
	"strings"

	"github.com/cameron/code-evaluator/internal/lang"
	"github.com/cameron/code-evaluator/internal/model"
)

// BuildGraph builds the module graph: one node per module file, an edge for
// each use declaration and module path that resolves to another module file
// of the workspace (re-exports followed to the module that declares the
// name). mod declarations are the tree's structure and add no edge. An edge
// between a module and one nested in it (a parent that re-exports or calls
// its child, a child that names its parent through super::) is marked
// nested: it is a dependency inside one module family, which is one unit
// where units are directories, and cycle detection leaves it out.
// External crates are recorded per module. Test files and test code are
// left out.
func (a *Adapter) BuildGraph(in lang.GraphInput) (*lang.Graph, []model.Diagnostic) {
	b := &graphBuilder{g: lang.NewGraph(), parsed: map[string]*model.ParsedFile{}}
	b.g.Note = "Rust module files linked by use declarations and crate::/self::/super::/crate-name paths, resolved through each Cargo target's mod tree (pub use re-exports followed) and across workspace crates a package depends on; mod declarations add no edge; edges between a module and its own submodules are kept but are not cycles; test code excluded"
	for _, f := range in.Files {
		b.parsed[f.Path] = f.Parsed
		if f.Class == model.ClassSource || f.Class == model.ClassGenerated {
			b.g.Nodes[f.Path] = true
		}
	}
	read := in.ReadFile
	if read == nil {
		read = func(string) ([]byte, error) { return nil, errNoReader }
	}
	b.w = LoadWorkspace(in.AllPaths, read, func(p string) *model.ParsedFile { return b.parsed[p] })
	b.diags = append(b.diags, b.w.Diags...)
	for _, f := range in.Files {
		if b.g.Nodes[f.Path] && f.Parsed != nil {
			for _, imp := range f.Parsed.Imports {
				b.link(f.Path, imp)
			}
		}
	}
	return b.g, b.diags
}

type graphBuilder struct {
	g      *lang.Graph
	w      *Workspace
	parsed map[string]*model.ParsedFile
	diags  []model.Diagnostic
}

// link records what one import of a file names: an edge to another module
// file, an external crate, or an unresolved use path through crate:: or
// super::.
func (b *graphBuilder) link(from string, imp model.Import) {
	if strings.HasPrefix(imp.Name, "mod") {
		return
	}
	segs := strings.Split(imp.Path, "::")
	if strings.HasPrefix(imp.Name, "extern") {
		segs = []string{imp.Path}
	}
	r, ok := b.w.Resolve(from, segs)
	switch {
	case !ok && imp.Name != "path" && (segs[0] == "crate" || segs[0] == "super"):
		b.diags = append(b.diags, model.Diagnostic{Severity: model.SevInfo, Code: "import_unresolved", Message: "use path not resolved to a module: " + imp.Path, File: from, Line: imp.Line, Language: "rust"})
	case !ok:
	case r.External != "":
		if b.g.External[from] == nil {
			b.g.External[from] = map[string]bool{}
		}
		b.g.External[from][r.External] = true
	case b.g.Nodes[r.File]:
		b.g.AddEdge(from, r.File, model.Location{File: from, Line: imp.Line})
		if b.w.Nested(from, r.File) {
			b.g.MarkNested(from, r.File)
		}
	}
}
