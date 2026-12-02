package rust

import (
	"testing"

	"github.com/cameron/code-evaluator/internal/rules/catalog"
)

func depsRepo() map[string]string {
	return map[string]string{
		"Cargo.toml": "[package]\nname = \"shop\"\nedition = \"2021\"\n\n[dependencies]\nserde = \"1\"\nlog = \"0.4\"\nanyhow = \"1\"\n\n[dev-dependencies]\nproptest = \"1\"\n\n[build-dependencies]\ncc = \"1\"\n",
		"src/lib.rs": `mod model;
mod gone;
#[cfg(feature = "extra")]
mod extra;
#[path = "platform/unix.rs"]
mod platform;
pub mod api;
use crate::model::Item;
use crate::model::Missing;
use crate::nowhere::Thing;
use self::api::handler;
use serde::Serialize;
use regex::Regex;
pub fn run() -> anyhow::Result<()> {
    let _ = serde_json::to_string(&1);
    let n = u32::MAX;
    log::info!("{n}");
    Ok(())
}
#[cfg(test)]
mod tests {
    use proptest::prelude::*;
    use super::*;
}
`,
		"src/model.rs":         "pub struct Item;\n",
		"src/platform/unix.rs": "pub fn id() {}\n",
		"src/api/mod.rs":       "pub fn handler() { super::model::Item; }\nuse super::model::Gone;\n",
		"build.rs":             "fn main() { cc::Build::new(); let _ = serde::de::IgnoredAny; }\n",
		"tests/it.rs":          "use shop::api;\nuse proptest::strategy::Just;\n",
		"examples/demo.rs":     "use shop::model;\nfn main() {}\n",
	}
}

func TestUnresolvedImport(t *testing.T) {
	expect(t, run(t, catalog.UnresolvedImport, depsRepo()), []string{
		"gate src/lib.rs:2 `mod gone;` has no file: none of src/gone.rs, src/gone/mod.rs is in the snapshot",
		"gate src/lib.rs:9 use crate::model::Missing does not resolve: src/model.rs has no module or item named Missing",
		"gate src/lib.rs:10 use crate::nowhere::Thing does not resolve: src/lib.rs has no module or item named nowhere",
		"gate src/api/mod.rs:2 use super::model::Gone does not resolve: src/model.rs has no module or item named Gone",
	})
}

func TestUndeclaredDependency(t *testing.T) {
	expect(t, run(t, catalog.UndeclaredDependency, depsRepo()), []string{
		"gate src/lib.rs:13 `regex` is used as a crate but Cargo.toml declares no dependency named regex for this code",
		"gate src/lib.rs:15 `serde_json` is used as a crate but Cargo.toml declares no dependency named serde_json for this code",
		"gate build.rs:1 `serde` is used as a crate but Cargo.toml declares no dependency named serde for this code",
	})
}

func TestUnusedDependency(t *testing.T) {
	files := depsRepo()
	files["Cargo.toml"] += "openssl-sys = \"0.9\"\nunused-crate = \"1\"\n\n[dev-dependencies.doc-only]\nversion = \"1\"\n"
	expect(t, run(t, catalog.UnusedDependency, files), []string{
		"advisory Cargo.toml:16 unused-crate (build dependency) is declared but no Rust file of package shop names unused_crate",
	})
}
