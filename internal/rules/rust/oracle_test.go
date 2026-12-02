package rust

import (
	"testing"

	"github.com/cameron/code-evaluator/internal/rules/catalog"
)

func TestTautologicalAssertion(t *testing.T) {
	src := `pub fn f() -> u32 { 1 }
#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn checks() {
        let x = f();
        assert_eq!(x, x);
        assert_eq!(1, 1);
        assert_ne!(1, 2);
        assert_ne!(x, x + 1);
        assert!(true);
        assert_eq!(f(), f());
        assert_eq!(x, 1, "x is {}", x);
        debug_assert_eq!(x.len, x.len);
    }
}
pub fn not_a_test() { assert_eq!(1, 1); }
`
	expect(t, run(t, catalog.TautologicalAssertion, map[string]string{"src/lib.rs": src, "tests/it.rs": "#[test]\nfn t() { assert!(true, \"always\"); }\n"}), []string{
		"gate src/lib.rs:8 `assert_eq!(x, x)` compares x with itself and cannot fail",
		"gate src/lib.rs:9 `assert_eq!(1, 1)` compares two literals and cannot fail",
		"gate src/lib.rs:10 `assert_ne!(1, 2)` compares two different literals and cannot fail",
		"gate src/lib.rs:12 `assert!(true)` asserts a constant and cannot fail",
		"gate src/lib.rs:15 `debug_assert_eq!(x.len, x.len)` compares x.len with itself and cannot fail",
		"gate tests/it.rs:2 `assert!(true, \"always\")` asserts a constant and cannot fail",
	})
}

func TestLostAsyncAssertion(t *testing.T) {
	expect(t, run(t, catalog.LostAsyncAssertion, map[string]string{"tests/it.rs": `use std::thread;
#[test]
fn spawned() {
    thread::spawn(|| { assert_eq!(1 + 1, 3); });
    let h = std::thread::spawn(|| assert!(false));
    h.join().unwrap();
    std::thread::spawn(|| println!("no assertion"));
}
#[tokio::test]
async fn task() {
    tokio::spawn(async { panic!("lost") });
    tokio::spawn(async { assert!(true) }).await.unwrap();
}
`}), []string{
		"gate tests/it.rs:4 `thread::spawn(|| { assert_eq!(1 + 1, 3); })` asserts in a spawned thread or task whose JoinHandle is dropped: a failure there panics that thread, not the test. Join or await the handle",
		"gate tests/it.rs:11 `tokio::spawn(async { panic!(\"lost\") })` asserts in a spawned thread or task whose JoinHandle is dropped: a failure there panics that thread, not the test. Join or await the handle",
	})
}

func TestSuppressionDirective(t *testing.T) {
	expect(t, run(t, catalog.SuppressionDirective, map[string]string{"src/lib.rs": `#![allow(dead_code, clippy::all)]
#![deny(missing_docs)]

#[allow(clippy::too_many_arguments, reason = "mirrors the C API")]
pub fn wide(a: u8, b: u8) {
    #[allow(unused_variables)]
    let x = 1;
}

#[cfg_attr(test, allow(unused))] // only in tests
pub mod m {}

#[expect(warnings)]
fn quiet() {}

#[derive(Debug)]
pub struct S;
`}), []string{
		"advisory src/lib.rs:1 file-wide suppression: `#![allow]` turns off rustc/Clippy lints clippy::all, dead_code for the whole file, with no reason given",
		"advisory src/lib.rs:4 `#[allow]` turns off rustc/Clippy lints clippy::too_many_arguments for a block (reason: \"mirrors the C API\")",
		"advisory src/lib.rs:6 `#[allow]` turns off rustc/Clippy lints unused_variables for one line, with no reason given",
		"advisory src/lib.rs:10 `#[cfg_attr(.., allow)]` turns off rustc/Clippy lints unused for one line (reason: \"only in tests\")",
		"advisory src/lib.rs:13 `#[expect]` turns off all rustc/Clippy lints for one line, with no reason given",
	})
}

func TestRelaxedAnalysisConfig(t *testing.T) {
	expect(t, run(t, catalog.RelaxedAnalysisConfig, map[string]string{
		"Cargo.toml": `[package]
name = "x"
[lints.rust]
unsafe_code = "forbid"
dead_code = "allow"
[lints.clippy]
pedantic = { level = "warn", priority = -1 }
module_name_repetitions = { level = "allow", priority = 1 }
`,
		"clippy.toml":            "too-many-arguments-threshold = 12\ncognitive-complexity-threshold = 20\ntoo-many-lines-threshold = 300 # long handlers\n",
		".cargo/config.toml":     "[build]\nrustflags = [\n  \"-A\", \"dead_code\",\n  \"-Dwarnings\",\n  \"-Aclippy::pedantic\",\n]\n",
		"vendor/x/Cargo.toml":    "[lints.rust]\nwarnings = \"allow\"\n",
		"src/lib.rs":             "pub fn f() {}\n",
		"testdata/z/clippy.toml": "too-many-arguments-threshold = 99\n",
	}), []string{
		"advisory .cargo/config.toml:2 config.toml passes `-A dead_code` to rustc in rustflags: lints are off for every build that reads it",
		"advisory .cargo/config.toml:2 config.toml passes `-Aclippy::pedantic` to rustc in rustflags: lints are off for every build that reads it",
		"advisory Cargo.toml:5 Cargo.toml [lints.rust] sets dead_code to allow: the lint is off for the package",
		"advisory Cargo.toml:8 Cargo.toml [lints.clippy] sets clippy::module_name_repetitions to allow: the lint is off for the package",
		"advisory clippy.toml:1 clippy.toml raises Clippy's too-many-arguments-threshold from 7 to 12",
		"advisory clippy.toml:3 clippy.toml raises Clippy's too-many-lines-threshold from 100 to 300",
	})
}
