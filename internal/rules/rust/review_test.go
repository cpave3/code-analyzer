package rust

import (
	"testing"

	"github.com/cameron/code-evaluator/internal/rules/catalog"
)

// Regression tests for the 4c24d1f review (findings R8–R13, R15).

// R8: a scoped thread joins and propagates its panic; only a detached
// spawn whose handle is dropped loses an assertion.
func TestScopedSpawnIsNotLost(t *testing.T) {
	expect(t, run(t, catalog.LostAsyncAssertion, map[string]string{"tests/it.rs": `#[test]
fn scoped() {
    std::thread::scope(|scope| {
        std::thread::Scope::spawn(scope, || assert!(false));
        scope.spawn(|| assert!(false));
    });
    std::thread::spawn(|| assert!(false));
}
`}), []string{
		"gate tests/it.rs:7 `std::thread::spawn(|| assert!(false))` asserts in a spawned thread or task whose JoinHandle is dropped: a failure there panics that thread, not the test. Join or await the handle",
	})
}

// R9: a trait imported under a lower-case alias is still a trait import.
func TestLowerCaseTraitAlias(t *testing.T) {
	expect(t, run(t, catalog.UnusedImport, map[string]string{"src/lib.rs": `use std::io::Write as write;
use std::fs as filesystem;
pub fn f() { std::io::stdout().write_all(b"hello").unwrap(); }
`}), []string{
		"gate src/lib.rs:2 use of std::fs is never referenced: nothing in the file names filesystem",
	})
}

// R10: an export or framework attribute inside cfg_attr may apply, so the
// function may be reached without its name.
func TestCfgAttrExport(t *testing.T) {
	expect(t, run(t, catalog.UnusedPrivateFunction, map[string]string{"src/lib.rs": `#[cfg_attr(unix, unsafe(no_mangle))]
fn exported_from_c() {}
#[cfg_attr(unix, inline)]
fn quiet_and_unused() {}
#[cfg_attr(test, allow(dead_code), inline)]
fn also_unused() {}
`}), []string{
		"gate src/lib.rs:4 private function quiet_and_unused is never referenced (name-based, across the repository's Rust)",
		"gate src/lib.rs:6 private function also_unused is never referenced (name-based, across the repository's Rust)",
	})
}

// R11: `use some_crate;` imports the crate's root: its name is a crate the
// manifest must declare, and it does not make later paths local.
func TestBareCrateImport(t *testing.T) {
	expect(t, run(t, catalog.UndeclaredDependency, map[string]string{
		"Cargo.toml": "[package]\nname = \"p\"\nedition = \"2021\"\n[dependencies]\nserde = \"1\"\n",
		"src/lib.rs": "use nonexistent_crate;\nuse serde;\npub fn f() { nonexistent_crate::run(); serde::de::IgnoredAny; }\n",
	}), []string{
		"gate src/lib.rs:1 `nonexistent_crate` is used as a crate but Cargo.toml declares no dependency named nonexistent_crate for this code",
	})
}

// R12: explicit generic arguments do not change what a call returns.
func TestGenericParseFallback(t *testing.T) {
	expect(t, run(t, catalog.ErrorToSuccess, map[string]string{"src/lib.rs": `pub fn f(s: &str) -> u32 {
    let a = s.parse::<u32>().unwrap_or_default();
    let b = s.parse::<u32>().unwrap_or(0);
    let c = s.parse::<u32>().unwrap_or_else(|_| 0);
    a + b + c
}
`}), []string{
		"advisory src/lib.rs:2 `s.parse::<u32>().unwrap_or_default()`: the call returns a Result, and its error becomes a default value; the caller cannot tell the operation failed",
		"advisory src/lib.rs:3 `s.parse::<u32>().unwrap_or(0)`: the call returns a Result, and its error becomes a default value; the caller cannot tell the operation failed",
		"advisory src/lib.rs:4 `s.parse::<u32>().unwrap_or_else(|_| 0)`: the closure ignores the error and gives a constant; the caller cannot tell the operation failed",
	})
}

// R13: a handler that logs and then gives a constant as its value (a tail
// expression, not a return) logs and continues.
func TestLogThenConstantTail(t *testing.T) {
	expect(t, run(t, catalog.LogAndContinue, map[string]string{"src/lib.rs": `pub fn count(s: &str) -> u32 {
    let n = match s.parse::<u32>() {
        Ok(n) => n,
        Err(e) => { eprintln!("{e}"); 0 }
    };
    let m = match s.parse::<u32>() {
        Ok(n) => n,
        Err(e) => { eprintln!("{e}"); n }
    };
    n + m
}
`}), []string{
		"advisory src/lib.rs:4 the `Err` match arm only logs: the error is logged and a constant (`0`) is given as if the operation succeeded. Return or propagate the error, or handle it",
	})
}

// R15: a commented-out rustflags line is not a setting; --allow=lint and a
// single string of flags are.
func TestRustflagsForms(t *testing.T) {
	expect(t, run(t, catalog.RelaxedAnalysisConfig, map[string]string{
		"src/lib.rs":          "pub fn f() {}\n",
		".cargo/config.toml":  "[build]\n# rustflags = [\"-Adead_code\"]\nrustflags = [\"--allow=unused\", \"-D\", \"warnings\"] # not -Afoo\n",
		"sub/.cargo/config":   "[build]\nrustflags = \"--allow dead_code -Wclippy::all\"\n",
		"other/.cargo/config": "[target.x86_64-unknown-linux-gnu]\nrustflags = [\n  # \"-Afoo\",\n  \"--cap-lints\", \"warn\",\n]\n",
	}), []string{
		"advisory .cargo/config.toml:3 config.toml passes `--allow=unused` to rustc in rustflags: lints are off for every build that reads it",
		"advisory other/.cargo/config:2 config passes `--cap-lints warn` to rustc in rustflags: lints are off for every build that reads it",
		"advisory sub/.cargo/config:2 config passes `--allow dead_code` to rustc in rustflags: lints are off for every build that reads it",
	})
}

// A re-exported trait in an inline module is the trait, not a same-named
// struct beside it: the import is needed for `.go()` and is not reported.
// The mirror, an alias of a struct that nothing uses, is.
func TestImportOfInlineTrait(t *testing.T) {
	lib := `pub struct Extension;
pub mod inner { pub trait Extension { fn go(&self); } impl Extension for () { fn go(&self) {} } }
pub use inner::Extension as TraitAlias;
pub mod shapes { pub struct Extension; }
pub use shapes::Extension as StructAlias;
pub mod user;
pub mod other;
`
	expect(t, run(t, catalog.UnusedImport, map[string]string{
		"Cargo.toml":   "[package]\nname = \"p\"\nedition = \"2021\"\n",
		"src/lib.rs":   lib,
		"src/user.rs":  "use crate::TraitAlias;\npub fn run() { ().go(); }\n",
		"src/other.rs": "use crate::StructAlias;\npub fn run() {}\n",
	}), []string{
		"gate src/other.rs:1 use of crate::StructAlias is never referenced: nothing in the file names StructAlias",
	})
}
