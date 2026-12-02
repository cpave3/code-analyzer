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

// A glob re-export brings in only what is visible from the re-exporting
// module: a private fn of a sibling is not (rustc resolves facade::work to
// b.rs), a private child module is not, pub(super) only below its scope;
// two visible candidates are ambiguous and the path stops at the facade.
func TestGlobVisibility(t *testing.T) {
	g, _ := New().BuildGraph(graphInput(t, map[string]string{
		"Cargo.toml": "[package]\nname = \"p\"\nedition = \"2021\"\n",
		"src/lib.rs": "pub mod a;\npub mod b;\npub mod facade;\npub mod user;\npub mod m;\npub mod modfacade;\npub mod moduser;\n" +
			"pub mod both_a;\npub mod both_b;\npub mod both;\npub mod bothuser;\npub mod scoped;\npub mod scopeduser;\npub mod parent;\npub mod kiduser;\n",
		"src/a.rs":            "fn work() {}\npub(super) fn near() {}\n",
		"src/b.rs":            "pub fn work() {}\n",
		"src/facade.rs":       "pub use crate::a::*;\npub use crate::b::*;\n",
		"src/user.rs":         "pub fn run() { crate::facade::work(); }\n",
		"src/m.rs":            "mod hidden;\npub mod shown;\npub fn hidden() {}\n",
		"src/m/hidden.rs":     "pub fn f() {}\n",
		"src/m/shown.rs":      "pub fn f() {}\n",
		"src/modfacade.rs":    "pub use crate::m::*;\n",
		"src/moduser.rs":      "pub fn run() { crate::modfacade::shown::f(); crate::modfacade::hidden(); }\n",
		"src/both_a.rs":       "pub fn dup() {}\n",
		"src/both_b.rs":       "pub fn dup() {}\n",
		"src/both.rs":         "pub use crate::both_a::*;\npub use crate::both_b::*;\n",
		"src/bothuser.rs":     "pub fn run() { crate::both::dup(); }\n",
		"src/scoped.rs":       "pub mod inner;\npub use self::inner::*;\n",
		"src/scoped/inner.rs": "pub(super) fn close() {}\nfn private() {}\npub mod deep { pub use super::*; }\n",
		"src/scopeduser.rs":   "pub fn run() { crate::scoped::close(); }\n",
		// a child's glob of its parent sees the parent's private items
		"src/parent.rs":     "fn secret() {}\npub mod kid;\n",
		"src/parent/kid.rs": "pub use super::*;\n",
		"src/kiduser.rs":    "pub fn run() { crate::parent::kid::secret(); }\n",
	}))
	from := map[string][]string{}
	for _, e := range edges(g) {
		if f, to, ok := strings.Cut(e, " -> "); ok {
			from[f] = append(from[f], to)
		}
	}
	for user, want := range map[string][]string{
		"src/user.rs":       {"src/b.rs"},
		"src/moduser.rs":    {"src/m.rs", "src/m/shown.rs"}, // hidden() is m.rs's fn, not the private module
		"src/bothuser.rs":   {"src/both.rs"},
		"src/scopeduser.rs": {"src/scoped/inner.rs"}, // pub(super) close is visible from scoped.rs, its parent
		"src/kiduser.rs":    {"src/parent.rs"},
	} {
		if !slices.Equal(from[user], want) {
			t.Errorf("%s -> %v, want %v", user, from[user], want)
		}
	}
}
