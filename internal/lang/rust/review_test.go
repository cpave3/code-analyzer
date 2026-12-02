package rust

import (
	"slices"
	"strings"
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

// Re-export retest of 6c67588 (bundle codeeval-6c67588-neighbours): each
// user module's path must reach the module file that declares what it
// names. Chains of item re-exports stay items; a glob re-export of a
// module, and an alias of an inline module, lead into the module.
func TestReexportChains(t *testing.T) {
	g, _ := New().BuildGraph(graphInput(t, map[string]string{
		"Cargo.toml": "[package]\nname = \"reexports\"\nedition = \"2021\"\n",
		"src/lib.rs": "pub mod real;\npub mod first;\npub mod second;\npub mod globbed;\npub use real::Choice as Alias;\npub mod outer { pub mod leaf; }\npub use outer as InlineAlias;\n" +
			"pub mod user_item_chain;\npub mod user_module_chain;\npub mod user_glob_module;\npub mod user_glob_item;\npub mod user_enum_alias;\npub mod user_enum_chain;\npub mod user_inline_alias;\npub mod cycle_a;\npub mod cycle_b;\npub mod user_cycle;\n",
		"src/real.rs":              "pub struct Thing;\nimpl Thing { pub fn work() {} }\npub mod work;\npub enum Choice { Variant }\npub mod Variant;\n",
		"src/real/work.rs":         "pub fn unrelated() {}\n",
		"src/real/Variant.rs":      "pub fn unrelated() {}\n",
		"src/outer/leaf.rs":        "pub fn run() {}\n",
		"src/first.rs":             "pub use crate::real::Thing as First;\npub use crate::real as Module;\npub use crate::real::Choice as Choice;\n",
		"src/second.rs":            "pub use crate::first::First as Second;\npub use crate::first::Module as Module;\npub use crate::first::Choice as Choice;\n",
		"src/globbed.rs":           "pub use crate::real::*;\n",
		"src/user_item_chain.rs":   "pub fn run() { crate::second::Second::work(); }\n",
		"src/user_module_chain.rs": "pub fn run() { crate::second::Module::work::unrelated(); }\n",
		"src/user_glob_module.rs":  "pub fn run() { crate::globbed::work::unrelated(); }\n",
		"src/user_glob_item.rs":    "pub fn run() { crate::globbed::Thing::work(); }\n",
		"src/user_enum_alias.rs":   "pub fn run() { let _ = crate::Alias::Variant; }\n",
		"src/user_enum_chain.rs":   "pub fn run() { let _ = crate::second::Choice::Variant; }\n",
		"src/user_inline_alias.rs": "pub fn run() { crate::InlineAlias::leaf::run(); }\n",
		// a re-export cycle (not valid Rust) must end, not loop
		"src/cycle_a.rs":    "pub use crate::cycle_b::X;\n",
		"src/cycle_b.rs":    "pub use crate::cycle_a::X;\n",
		"src/user_cycle.rs": "pub fn run() { crate::cycle_a::X::f(); }\n",
	}))
	from := map[string][]string{}
	for _, e := range edges(g) {
		if f, to, ok := strings.Cut(e, " -> "); ok && strings.HasPrefix(f, "src/user_") {
			from[f] = append(from[f], to)
		}
	}
	for user, want := range map[string]string{
		"src/user_item_chain.rs":   "src/real.rs",
		"src/user_module_chain.rs": "src/real/work.rs",
		"src/user_glob_module.rs":  "src/real/work.rs",
		"src/user_glob_item.rs":    "src/real.rs",
		"src/user_enum_alias.rs":   "src/real.rs",
		"src/user_enum_chain.rs":   "src/real.rs",
		"src/user_inline_alias.rs": "src/outer/leaf.rs",
	} {
		if !slices.Equal(from[user], []string{want}) {
			t.Errorf("%s -> %v, want [%s]", user, from[user], want)
		}
	}
	if len(from["src/user_cycle.rs"]) != 1 {
		t.Errorf("cycle: %v", from["src/user_cycle.rs"])
	}
}

// A glob re-export brings in only what is visible: a private fn of a
// sibling is not (rustc resolves facade::work to b.rs), nor is a private
// child module (hidden() is m.rs's pub fn). Only code rustc accepts is
// asserted; restricted visibility through chains is in TestVisibilityRepros.
func TestGlobVisibility(t *testing.T) {
	g, _ := New().BuildGraph(graphInput(t, map[string]string{
		"Cargo.toml":       "[package]\nname = \"p\"\nedition = \"2021\"\n",
		"src/lib.rs":       "pub mod a;\npub mod b;\npub mod facade;\npub mod user;\npub mod m;\npub mod modfacade;\npub mod moduser;\n",
		"src/a.rs":         "fn work() {}\npub(super) fn near() {}\n",
		"src/b.rs":         "pub fn work() {}\n",
		"src/facade.rs":    "pub use crate::a::*;\npub use crate::b::*;\n",
		"src/user.rs":      "pub fn run() { crate::facade::work(); }\n",
		"src/m.rs":         "mod hidden;\npub mod shown;\npub fn hidden() {}\n",
		"src/m/hidden.rs":  "pub fn f() {}\n",
		"src/m/shown.rs":   "pub fn f() {}\n",
		"src/modfacade.rs": "pub use crate::m::*;\n",
		"src/moduser.rs":   "pub fn run() { crate::modfacade::shown::f(); crate::modfacade::hidden(); }\n",
	}))
	from := map[string][]string{}
	for _, e := range edges(g) {
		if f, to, ok := strings.Cut(e, " -> "); ok {
			from[f] = append(from[f], to)
		}
	}
	for user, want := range map[string][]string{
		"src/user.rs":    {"src/b.rs"},
		"src/moduser.rs": {"src/m.rs", "src/m/shown.rs"}, // hidden() is m.rs's fn, not the private module
	} {
		if !slices.Equal(from[user], want) {
			t.Errorf("%s -> %v, want %v", user, from[user], want)
		}
	}
}

// The e265035 retest's compiling repros, verbatim (cargo check passes on
// each): the edge from the user module goes to the file rustc resolves to.
// restricted-reexport: a pub(crate) use in another crate does not reach the
// facade, so other's pub work is the one; restricted-direct: the same for a
// pub(crate) fn; pub-in: pub(in crate::restricted) does not reach the
// facade; glob-chain: a child's pub use super::* serves the child (local)
// but does not re-export the parent's private work outward; enum-glob: a
// glob of an enum brings in its variants; trait-module-glob: a trait
// through a module glob.
func TestVisibilityRepros(t *testing.T) {
	workspace := map[string]string{
		"Cargo.toml":           "[workspace]\nmembers=[\"core\",\"other\",\"client\"]\nresolver=\"2\"\n",
		"core/Cargo.toml":      "[package]\nname=\"source-core\"\nversion=\"0.1.0\"\nedition=\"2021\"\n",
		"other/Cargo.toml":     "[package]\nname=\"other\"\nversion=\"0.1.0\"\nedition=\"2021\"\n",
		"client/Cargo.toml":    "[package]\nname=\"client\"\nversion=\"0.1.0\"\nedition=\"2021\"\n[dependencies]\nsource_core={package=\"source-core\",path=\"../core\"}\nother={path=\"../other\"}\n",
		"client/src/facade.rs": "pub use source_core::*; pub use other::*;\n",
		"client/src/lib.rs":    "pub mod facade; pub mod user;\n",
		"client/src/user.rs":   "pub fn run() { crate::facade::work(); }\n",
		"other/src/lib.rs":     "pub fn work() {}\n",
	}
	with := func(base map[string]string, extra map[string]string) map[string]string {
		out := map[string]string{}
		for k, v := range base {
			out[k] = v
		}
		for k, v := range extra {
			out[k] = v
		}
		return out
	}
	pkg := "[package]\nname=\"probe\"\nversion=\"0.1.0\"\nedition=\"2021\"\n"
	for name, tc := range map[string]struct {
		files      map[string]string
		user, want string
	}{
		"restricted-reexport": {with(workspace, map[string]string{"core/src/lib.rs": "pub mod inner;\npub(crate) use inner::work;\n", "core/src/inner.rs": "pub fn work() {}\n"}),
			"client/src/user.rs", "other/src/lib.rs"},
		"restricted-direct": {with(workspace, map[string]string{"core/src/lib.rs": "pub(crate) fn work() {}\n"}),
			"client/src/user.rs", "other/src/lib.rs"},
		"pub-in": {map[string]string{"Cargo.toml": pkg, "src/facade.rs": "pub use crate::restricted::leaf::*; pub use crate::public::*;\n",
			"src/lib.rs": "pub mod restricted; pub mod public; pub mod facade; pub mod user;\n", "src/public.rs": "pub fn work() {}\n",
			"src/restricted/leaf.rs": "pub(in crate::restricted) fn work() {}\n", "src/restricted.rs": "pub mod leaf;\n",
			"src/user.rs": "pub fn run() { crate::facade::work(); }\n"},
			"src/user.rs", "src/public.rs"},
		"glob-chain": {map[string]string{"Cargo.toml": pkg, "src/facade.rs": "pub use crate::parent::child::*; pub use crate::public::*;\n",
			"src/lib.rs": "pub mod parent; pub mod public; pub mod facade; pub mod user;\n", "src/parent/child.rs": "pub use super::*;\npub fn local() { work(); }\n",
			"src/parent.rs": "fn work() {}\npub mod child;\n", "src/public.rs": "pub fn work() {}\n", "src/user.rs": "pub fn run() { crate::facade::work(); }\n"},
			"src/user.rs", "src/public.rs"},
		"enum-glob": {map[string]string{"Cargo.toml": pkg, "src/facade.rs": "pub use crate::real::Choice::*;\n",
			"src/lib.rs": "pub mod real; pub mod facade; pub mod user;\n", "src/real.rs": "pub enum Choice { Variant }\n",
			"src/user.rs": "pub fn run() { let _ = crate::facade::Variant; }\n"},
			"src/user.rs", "src/real.rs"},
		"trait-module-glob": {map[string]string{"Cargo.toml": pkg, "src/facade.rs": "pub use crate::real::*;\n",
			"src/lib.rs": "pub mod real; pub mod facade; pub mod user;\n", "src/real.rs": "pub trait Ext { fn go(&self); } impl Ext for () { fn go(&self) {} }\n",
			"src/user.rs": "use crate::facade::Ext; pub fn run() { ().go(); }\n"},
			"src/user.rs", "src/real.rs"},
	} {
		g, _ := New().BuildGraph(graphInput(t, tc.files))
		var got []string
		for to := range g.Edges[tc.user] {
			got = append(got, to)
		}
		if !slices.Equal(got, []string{tc.want}) {
			t.Errorf("%s: %s -> %v, want [%s]", name, tc.user, got, tc.want)
		}
	}
}
