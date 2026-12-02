package rust

import (
	"slices"
	"testing"

	"github.com/cameron/code-evaluator/internal/model"
)

// Regression tests for the 4c24d1f review (findings R1–R7, R14).

// R1: only a cfg predicate that requires test marks test code.
func TestCfgTestPredicates(t *testing.T) {
	for attr, test := range map[string]bool{
		`#[cfg(test)]`:                          true,
		`#[cfg(all(test, feature = "slow"))]`:   true,
		`#[cfg(all(unix, any(test, doctest)))]`: false, // doctest is not a test build of this code
		`#[cfg(any(test, test))]`:               true,
		`#[cfg(feature = "test")]`:              false,
		`#[cfg(any(test, unix))]`:               false,
		`#[cfg(not(test))]`:                     false,
		`#[cfg(all(not(test), unix))]`:          false,
		`#[cfg(test_utils)]`:                    false,
	} {
		pf, err := New().Parse([]byte(attr + "\nfn f(x: u8) -> u8 { if x > 1 { 1 } else { 0 } }\n"))
		if err != nil {
			t.Fatal(err)
		}
		if got := len(pf.Symbols) == 0; got != test {
			t.Errorf("%s: test code = %v, want %v", attr, got, test)
		}
	}
}

func workspaceOf(t *testing.T, files map[string]string) *Workspace {
	t.Helper()
	in := graphInput(t, files)
	parsed := map[string]*model.ParsedFile{}
	for _, f := range in.Files {
		parsed[f.Path] = f.Parsed
	}
	return LoadWorkspace(in.AllPaths, in.ReadFile, func(p string) *model.ParsedFile { return parsed[p] })
}

// R2: a module loaded through #[path] keeps its children beside it, as a
// mod.rs file does.
func TestPathModuleChildren(t *testing.T) {
	w := workspaceOf(t, map[string]string{
		"Cargo.toml":        "[package]\nname = \"p\"\n",
		"src/lib.rs":        "#[path = \"alt/custom.rs\"]\npub mod custom;\n",
		"src/alt/custom.rs": "pub mod child;\n",
		"src/alt/child.rs":  "pub fn f() {}\n",
	})
	if len(w.Missing) != 0 {
		t.Errorf("missing: %+v", w.Missing)
	}
	if m, ok := w.ModuleOf("src/alt/child.rs"); !ok || !slices.Equal(m.Path, []string{"custom", "child"}) {
		t.Errorf("child module: %+v %v", m, ok)
	}
}

// R3, R6: a path through an inline module, and through a module re-exported
// under another name, reaches the file of the module it names.
func TestInlineAndReexportedModulePaths(t *testing.T) {
	g, _ := New().BuildGraph(graphInput(t, map[string]string{
		"Cargo.toml":        "[package]\nname = \"p\"\n",
		"src/lib.rs":        "pub mod outer { pub mod leaf; }\nmod real;\npub use real as alias;\nmod user;\nmod other;\n",
		"src/outer/leaf.rs": "pub fn work() {}\n",
		"src/real.rs":       "pub mod leaf;\n",
		"src/real/leaf.rs":  "pub fn work() {}\n",
		"src/user.rs":       "pub fn run() { crate::outer::leaf::work(); }\n",
		"src/other.rs":      "pub fn run() { crate::alias::leaf::work(); }\n",
	}))
	got := edges(g)
	for _, want := range []string{"src/user.rs -> src/outer/leaf.rs", "src/other.rs -> src/real/leaf.rs"} {
		if !slices.Contains(got, want) {
			t.Errorf("missing edge %s; have %v", want, got)
		}
	}
}

// R4: a use inside a function body is an import too.
func TestFunctionLocalUse(t *testing.T) {
	g, _ := New().BuildGraph(graphInput(t, map[string]string{
		"Cargo.toml":  "[package]\nname = \"p\"\n",
		"src/lib.rs":  "mod leaf;\nmod user;\n",
		"src/leaf.rs": "pub fn work() {}\n",
		"src/user.rs": "pub fn run() { use crate::leaf::work; work(); }\n",
	}))
	if got := edges(g); !slices.Contains(got, "src/user.rs -> src/leaf.rs") {
		t.Errorf("edges %v", got)
	}
}

// R5: a member's `alias.workspace = true` takes the workspace entry's
// package and path.
func TestInheritedRenamedDependency(t *testing.T) {
	g, _ := New().BuildGraph(graphInput(t, map[string]string{
		"Cargo.toml":      "[workspace]\nmembers = [\"app\", \"core\"]\n[workspace.dependencies]\nalias = { package = \"real-core\", path = \"core\" }\n",
		"core/Cargo.toml": "[package]\nname = \"real-core\"\n",
		"core/src/lib.rs": "pub fn work() {}\n",
		"app/Cargo.toml":  "[package]\nname = \"app\"\n[dependencies]\nalias.workspace = true\n",
		"app/src/main.rs": "fn main() { alias::work(); }\n",
	}))
	if got := edges(g); !slices.Contains(got, "app/src/main.rs -> core/src/lib.rs") {
		t.Errorf("edges %v", got)
	}
}

// R7: a multi-line string's lines are its value, not tables and keys.
func TestManifestMultilineString(t *testing.T) {
	m := ParseManifest("Cargo.toml", []byte("[package]\nname = \"x\"\ndescription = \"\"\"\nA crate.\n[dependencies]\nphantom = \"1\" # not a comment\n\"\"\"\nreadme = '''\n[lib]\npath = \"no.rs\"\n'''\n[dependencies]\nreal = \"1\"\n"))
	var keys []string
	for _, d := range m.Deps {
		keys = append(keys, d.Key)
	}
	if !slices.Equal(keys, []string{"real"}) || m.Lib != nil {
		t.Errorf("deps %v, lib %+v", keys, m.Lib)
	}
}

// R14: a recursive call with explicit generic arguments is recursion.
func TestTurbofishRecursion(t *testing.T) {
	pf, err := New().Parse([]byte("fn plain(n: u32) -> u32 { if n == 0 { 0 } else { plain(n - 1) } }\nfn generic<T>(n: u32) -> u32 { if n == 0 { 0 } else { generic::<T>(n - 1) } }\n"))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range pf.Symbols {
		if s.Metrics.Cognitive != 3 {
			t.Errorf("%s cognitive %d, want 3 (if, else, recursion)", s.Name, s.Metrics.Cognitive)
		}
	}
}

// R6 regression: after a re-exported item (not a module), the remaining
// names are the item's (an associated fn), not a child module that shares
// one of them. Inline modules (R3) stop at an item the same way.
func TestReexportedItemStopsAtItsModule(t *testing.T) {
	g, _ := New().BuildGraph(graphInput(t, map[string]string{
		"Cargo.toml":        "[package]\nname = \"p\"\n",
		"src/lib.rs":        "pub mod real;\npub mod user;\npub use real::Thing as Alias;\npub mod outer { pub struct Type; impl Type { pub fn leaf() {} } pub mod leaf; }\npub mod inner;\n",
		"src/real.rs":       "pub struct Thing;\nimpl Thing { pub fn work() {} }\npub mod work;\n",
		"src/real/work.rs":  "pub fn unrelated() {}\n",
		"src/outer/leaf.rs": "pub fn unrelated() {}\n",
		"src/user.rs":       "pub fn run() { crate::Alias::work(); }\n",
		"src/inner.rs":      "pub fn run() { crate::outer::Type::leaf(); }\n",
	}))
	got := edges(g)
	for _, want := range []string{"src/user.rs -> src/real.rs", "src/inner.rs -> src/lib.rs"} {
		if !slices.Contains(got, want) {
			t.Errorf("missing edge %s; have %v", want, got)
		}
	}
	for _, wrong := range []string{"src/user.rs -> src/real/work.rs", "src/inner.rs -> src/outer/leaf.rs"} {
		if slices.Contains(got, wrong) {
			t.Errorf("edge %s goes through an item's name into a child module", wrong)
		}
	}
}
