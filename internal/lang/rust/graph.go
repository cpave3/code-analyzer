package rust

import (
	"strings"

	"github.com/cameron/code-evaluator/internal/lang"
	"github.com/cameron/code-evaluator/internal/model"
)

// BuildGraph builds the module graph: one node per module file, an edge for
// each use declaration and module path that resolves to another module file
// of the workspace (re-exports followed to the module that declares the
// name). mod declarations are the tree's structure and add no edge, so a
// parent and the children it declares are not a cycle by themselves.
// External crates are recorded per module. Test files and test code are
// left out.
func (a *Adapter) BuildGraph(in lang.GraphInput) (*lang.Graph, []model.Diagnostic) {
	g := lang.NewGraph()
	g.Note = "Rust module files linked by use declarations and crate::/self::/super::/crate-name paths, resolved through each Cargo target's mod tree (pub use re-exports followed) and across workspace crates a package depends on; mod declarations add no edge; test code excluded"
	byPath := map[string]*model.ParsedFile{}
	inGraph := map[string]bool{}
	for _, f := range in.Files {
		byPath[f.Path] = f.Parsed
		if f.Class == model.ClassSource || f.Class == model.ClassGenerated {
			inGraph[f.Path] = true
			g.Nodes[f.Path] = true
		}
	}
	read := in.ReadFile
	if read == nil {
		read = func(string) ([]byte, error) { return nil, errNoReader }
	}
	w := LoadWorkspace(in.AllPaths, read, func(p string) *model.ParsedFile { return byPath[p] })
	diags := append([]model.Diagnostic{}, w.Diags...)
	for _, f := range in.Files {
		if !inGraph[f.Path] || f.Parsed == nil {
			continue
		}
		for _, imp := range f.Parsed.Imports {
			if strings.HasPrefix(imp.Name, "mod") {
				continue
			}
			segs := strings.Split(imp.Path, "::")
			if strings.HasPrefix(imp.Name, "extern") {
				segs = []string{imp.Path}
			}
			r, ok := w.Resolve(f.Path, segs)
			switch {
			case !ok:
				if imp.Name != "path" && (segs[0] == "crate" || segs[0] == "super") {
					diags = append(diags, model.Diagnostic{Severity: model.SevInfo, Code: "import_unresolved", Message: "use path not resolved to a module: " + imp.Path, File: f.Path, Line: imp.Line, Language: "rust"})
				}
			case r.External != "":
				ext := g.External[f.Path]
				if ext == nil {
					ext = map[string]bool{}
					g.External[f.Path] = ext
				}
				ext[r.External] = true
			case inGraph[r.File]:
				g.AddEdge(f.Path, r.File, model.Location{File: f.Path, Line: imp.Line})
			}
		}
	}
	return g, diags
}
