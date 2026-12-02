package rust

import (
	"slices"
	"strings"
	"testing"

	lrust "github.com/cameron/code-evaluator/internal/lang/rust"
	"github.com/cameron/code-evaluator/internal/rules/catalog"
	"github.com/cameron/code-evaluator/internal/rules/rulestest"
)

func run(t *testing.T, rule string, files map[string]string) []string {
	t.Helper()
	return rulestest.Summary(rulestest.Run(t, lrust.New(), Register, rule, files))
}

func expect(t *testing.T, got, want []string) {
	t.Helper()
	got, want = slices.Sorted(slices.Values(got)), slices.Sorted(slices.Values(want))
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

const manifest = "[package]\nname = \"shop\"\nedition = \"2021\"\n\n[dependencies]\nserde = \"1\"\nlog = \"0.4\"\n\n[dev-dependencies]\nproptest = \"1\"\n"

func TestUnusedImport(t *testing.T) {
	expect(t, run(t, catalog.UnusedImport, map[string]string{
		"Cargo.toml": manifest,
		"src/lib.rs": `mod model;
use std::fs;
use std::{str, io::{self, Write}};
use std::collections::HashMap;
use crate::model::{Item, Shape, Kind};
use log::info;
use serde::Serialize;
pub use model::Item as Exported;
use std::fmt::Write as _;
use std::env;

#[derive(Serialize)]
pub struct Order { items: HashMap<u32, Item> }

pub fn save(o: &Order) -> io::Result<()> {
    info!("saving {}", o.items.len());
    let _args = std::env::args();
    std::io::stdout().flush()
}
`,
		"src/model.rs": "pub struct Item;\npub trait Shape {}\npub enum Kind { A }\n",
	}), []string{
		"gate src/lib.rs:2 use of std::fs is never referenced: nothing in the file names fs",
		"gate src/lib.rs:5 use of crate::model::Kind is never referenced: nothing in the file names Kind",
		"gate src/lib.rs:10 use of std::env is never referenced: nothing in the file names env",
	})
}

func TestUnusedVariable(t *testing.T) {
	expect(t, run(t, catalog.UnusedVariable, map[string]string{
		"src/lib.rs": `pub fn total(xs: &[u32]) -> u32 {
    let unused = xs.len();
    let _ignored = 1;
    let named = 2;
    let shown = 3;
    let (a, b) = (1, 2);
    println!("{shown} {}", named);
    let mut sum = 0;
    for x in xs { sum += x; }
    sum
}
`,
	}), []string{"gate src/lib.rs:2 local variable unused is bound and never used"})
}

func TestUnreachable(t *testing.T) {
	expect(t, run(t, catalog.UnreachableCode, map[string]string{
		"src/lib.rs": `pub fn f(x: u32) -> u32 {
    if x > 1 {
        return 1;
        println!("never");
    }
    loop {
        break;
    }
    match x {
        0 => { todo!(); }
        _ => { unreachable!("no"); let y = 2; }
    }
    fn inner() {}
    x
}
pub fn g() -> u32 {
    return 1;
    #[allow(dead_code)]
    fn helper() {}
}
pub fn platform() -> bool {
    #[cfg(unix)]
    return true;
    #[cfg(windows)]
    return false;
}
`,
	}), []string{
		"gate src/lib.rs:4 unreachable: `println!(\"never\");` follows `return 1;`",
		"gate src/lib.rs:11 unreachable: `let y = 2;` follows `unreachable!(\"no\");`",
	})
}

func TestUnusedPrivateFunction(t *testing.T) {
	expect(t, run(t, catalog.UnusedPrivateFunction, map[string]string{
		"src/lib.rs": `mod util;
fn orphan() {}
fn _assert_send() {}
fn called() {}
fn in_macro() {}
fn by_format() -> u32 { 1 }
#[no_mangle]
fn exported_symbol() {}
pub fn api() { called(); println!("{}", in_macro()); }
pub struct S;
impl S {
    fn helper(&self) {}
    fn unused_method(&self) {}
    pub fn run(&self) { self.helper(); }
}
impl Clone for S { fn clone(&self) -> S { S } }
trait T { fn provided(&self) {} }
fn main() {}
#[cfg(test)]
mod tests {
    fn test_helper() {}
}
`,
		"src/util.rs": "pub(crate) fn shared() { super::by_format(); }\n",
	}), []string{
		"gate src/lib.rs:2 private function orphan is never referenced (name-based, across the repository's Rust)",
		"gate src/lib.rs:13 private method S.unused_method is never referenced (name-based, across the repository's Rust)",
	})
}

func TestUnusedExport(t *testing.T) {
	files := map[string]string{
		"Cargo.toml":  "[package]\nname = \"tool\"\n",
		"src/main.rs": "mod cmd;\nfn main() { cmd::run(); }\n",
		"src/cmd.rs":  "pub fn run() {}\npub fn stale() {}\npub(crate) fn also_stale() {}\n",
	}
	expect(t, run(t, catalog.UnusedExport, files), []string{
		"advisory src/cmd.rs:2 pub function stale is not referenced anywhere else in the repository (name-based)",
		"advisory src/cmd.rs:3 pub(crate) function also_stale is not referenced anywhere else in the repository (name-based)",
	})
	// a library's pub API is its surface; pub(crate) is not
	files["src/lib.rs"] = "pub mod api;\n"
	files["src/api.rs"] = "pub fn surface() {}\npub(crate) fn internal() {}\n"
	files["Cargo.toml"] = "[package]\nname = \"lib\"\n"
	delete(files, "src/main.rs")
	delete(files, "src/cmd.rs")
	expect(t, run(t, catalog.UnusedExport, files), []string{
		"advisory src/api.rs:2 pub(crate) function internal is not referenced anywhere else in the repository (name-based)",
	})
}
