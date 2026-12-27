package rust

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/cameron/code-evaluator/internal/lang"
	"github.com/cameron/code-evaluator/internal/model"
)

// workspace is a two-crate Cargo workspace: app depends on shop-core by path.
var workspace = map[string]string{
	"Cargo.toml": `[workspace]
members = [
  "app",
  "core", # the library
]
[workspace.dependencies]
serde = { version = "1", features = ["derive"] }
`,
	"core/Cargo.toml": `[package]
name = "shop-core"
version = "0.1.0"

[dependencies]
serde.workspace = true
`,
	"core/src/lib.rs":   "pub mod model;\nmod store;\npub use store::Store;\n",
	"core/src/model.rs": "use crate::Store;\nuse serde::Serialize;\npub struct Item;\npub fn total(s: &Store) -> u32 { 0 }\n",
	"core/src/store.rs": "use super::model::Item;\npub struct Store { items: Vec<Item> }\n",
	"app/Cargo.toml": `[package]
name = "app"

[dependencies]
shop-core = { path = "../core" }
anyhow = "1"

[dev-dependencies]
pretty_assertions = "1"
`,
	"app/src/main.rs":     "mod cli;\nmod gone;\nuse shop_core::model::Item;\nfn main() { cli::run(); let _ = anyhow::anyhow!(\"x\"); }\n",
	"app/src/cli/mod.rs":  "mod args;\npub fn run() { args::parse(); }\n",
	"app/src/cli/args.rs": "use crate::cli::run;\npub fn parse() {}\n#[cfg(test)]\nmod tests { use shop_core::Store; }\n",
	"app/tests/it.rs":     "use shop_core::Store;\n",
}

func graphInput(t *testing.T, files map[string]string) lang.GraphInput {
	t.Helper()
	var in lang.GraphInput
	for p, content := range files {
		in.AllPaths = append(in.AllPaths, p)
		if !strings.HasSuffix(p, ".rs") {
			continue
		}
		pf, err := New().Parse([]byte(content))
		if err != nil {
			t.Fatal(err)
		}
		class := model.ClassSource
		if New().IsTestPath(p) {
			class = model.ClassTest
		}
		in.Files = append(in.Files, lang.GraphFile{Path: p, Class: class, Parsed: pf})
	}
	sort.Strings(in.AllPaths)
	sort.Slice(in.Files, func(i, j int) bool { return in.Files[i].Path < in.Files[j].Path })
	in.ReadFile = func(p string) ([]byte, error) {
		if c, ok := files[p]; ok {
			return []byte(c), nil
		}
		return nil, fmt.Errorf("%s: not found", p)
	}
	return in
}

func edges(g *lang.Graph) []string {
	var out []string
	for from, tos := range g.Edges {
		for to := range tos {
			out = append(out, from+" -> "+to)
		}
	}
	sort.Strings(out)
	return out
}

func TestGraph(t *testing.T) {
	g, _ := New().BuildGraph(graphInput(t, workspace))
	want := []string{
		"app/src/cli/args.rs -> app/src/cli/mod.rs", // use crate::cli::run
		"app/src/cli/mod.rs -> app/src/cli/args.rs", // args::parse(), a path through the child module
		"app/src/main.rs -> app/src/cli/mod.rs",     // cli::run()
		"app/src/main.rs -> core/src/model.rs",      // use shop_core::model::Item, across the workspace
		"core/src/lib.rs -> core/src/store.rs",      // pub use store::Store
		"core/src/model.rs -> core/src/store.rs",    // use crate::Store, followed through lib.rs's re-export
		"core/src/store.rs -> core/src/model.rs",    // use super::model::Item
	}
	if got := edges(g); !slices.Equal(got, want) {
		t.Errorf("edges\n got %v\nwant %v", got, want)
	}
	if !g.External["core/src/model.rs"]["serde"] || !g.External["app/src/main.rs"]["anyhow"] {
		t.Errorf("external crates: %v", g.External)
	}
	if g.Nodes["app/tests/it.rs"] {
		t.Error("a test file is a graph node")
	}
}

func TestWorkspace(t *testing.T) {
	in := graphInput(t, workspace)
	parsed := map[string]*model.ParsedFile{}
	for _, f := range in.Files {
		parsed[f.Path] = f.Parsed
	}
	w := LoadWorkspace(in.AllPaths, in.ReadFile, func(p string) *model.ParsedFile { return parsed[p] })
	m, ok := w.ModuleOf("app/src/cli/args.rs")
	if !ok || m.Crate.Name != "app" || m.Crate.Kind != "bin" || !slices.Equal(m.Path, []string{"cli", "args"}) {
		t.Errorf("module of args.rs: %+v %v", m, ok)
	}
	if len(w.Missing) != 1 || w.Missing[0].Name != "gone" || !slices.Equal(w.Missing[0].Tried, []string{"app/src/gone.rs", "app/src/gone/mod.rs"}) {
		t.Errorf("missing modules: %+v", w.Missing)
	}
	app := w.ManifestOf("app/src/main.rs")
	if app == nil || app.Package != "app" || len(app.Deps) != 3 {
		t.Fatalf("app manifest: %+v", app)
	}
	if d := app.Deps[0]; d.Key != "shop-core" || d.Path != "../core" || d.Kind != "normal" || d.CrateName() != "shop_core" {
		t.Errorf("path dependency: %+v", d)
	}
	if d := app.Deps[2]; d.Kind != "dev" || d.Key != "pretty_assertions" {
		t.Errorf("dev dependency: %+v", d)
	}
	core := w.ManifestOf("core/src/model.rs")
	if core == nil || len(core.Deps) != 1 || !core.Deps[0].Workspace {
		t.Errorf("workspace-inherited dependency: %+v", core)
	}
	root := w.ManifestOf("Cargo.toml")
	if root != nil {
		t.Errorf("a virtual manifest governs no file: %+v", root)
	}
	if r, ok := w.Resolve("core/src/model.rs", []string{"crate", "Store"}); !ok || r.File != "core/src/store.rs" {
		t.Errorf("re-export not followed: %+v %v", r, ok)
	}
}

func TestManifestLints(t *testing.T) {
	m := ParseManifest("Cargo.toml", []byte(`[package]
name = "x"
[lints.rust]
dead_code = "allow"
unsafe_code = { level = "forbid", priority = 1 }
[lints.clippy]
pedantic = { level = "warn", priority = -1 }
too_many_arguments = "allow"
[workspace.lints.clippy]
all.level = "allow"
[[bin]]
name = "tool"
path = "src/tool.rs"
[lib]
path = "src/core.rs"
`))
	var got []string
	for _, l := range m.Lints {
		got = append(got, l.Table+" "+l.Name+"="+l.Level)
	}
	want := []string{"lints.rust dead_code=allow", "lints.rust unsafe_code=forbid", "lints.clippy clippy::pedantic=warn",
		"lints.clippy clippy::too_many_arguments=allow", "workspace.lints.clippy clippy::all=allow"}
	if !slices.Equal(got, want) {
		t.Errorf("lints\n got %v\nwant %v", got, want)
	}
	if len(m.Bins) != 1 || m.Bins[0].Path != "src/tool.rs" || m.Lib == nil || m.Lib.Path != "src/core.rs" {
		t.Errorf("targets: %+v %+v", m.Bins, m.Lib)
	}
}

// A module and the modules nested in it are one family: the edges between
// them stay in the graph and are marked nested, so a facade that re-exports
// its children, whose children name it through super::, is no cycle. Edges
// between siblings, and between a module and another module's child, are
// not nested.
func TestGraphNestedEdges(t *testing.T) {
	g, _ := New().BuildGraph(graphInput(t, map[string]string{
		"Cargo.toml":         "[package]\nname = \"x\"\n",
		"src/lib.rs":         "pub mod hull;\npub mod ships;\npub struct Id;\n",
		"src/hull.rs":        "mod cut;\nmod planes;\npub use cut::Cut;\npub struct Geometry;\n",
		"src/hull/cut.rs":    "use super::Geometry;\nuse super::planes::Plane;\nuse crate::Id;\npub struct Cut;\n",
		"src/hull/planes.rs": "use super::cut::Cut;\nuse crate::ships::Ship;\npub struct Plane;\n",
		"src/ships.rs":       "use crate::hull::Geometry;\npub struct Ship;\n",
	}))
	var nested, plain []string
	for _, e := range edges(g) {
		from, to, _ := strings.Cut(e, " -> ")
		if g.IsNested(from, to) {
			nested = append(nested, e)
		} else {
			plain = append(plain, e)
		}
	}
	wantNested := []string{
		"src/hull.rs -> src/hull/cut.rs", // pub use cut::Cut, a parent naming its child
		"src/hull/cut.rs -> src/hull.rs", // use super::Geometry, a child naming its parent
		"src/hull/cut.rs -> src/lib.rs",  // use crate::Id, the crate root is every module's ancestor
	}
	wantPlain := []string{
		"src/hull/cut.rs -> src/hull/planes.rs", // siblings
		"src/hull/planes.rs -> src/hull/cut.rs",
		"src/hull/planes.rs -> src/ships.rs", // another module's child
		"src/ships.rs -> src/hull.rs",
	}
	if !slices.Equal(nested, wantNested) {
		t.Errorf("nested edges\n got %v\nwant %v", nested, wantNested)
	}
	if !slices.Equal(plain, wantPlain) {
		t.Errorf("plain edges\n got %v\nwant %v", plain, wantPlain)
	}
}
