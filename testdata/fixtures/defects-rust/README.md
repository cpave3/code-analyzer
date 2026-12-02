Defect rules (`codeeval defects`, rules/v1) for Rust: a Cargo package `inventory` (lib with api, store and
util modules, an integration test). The Go, TypeScript and C# defects live in `defects`, whose base also carries
this crate's clean base under `rs/` so that Rust files are checked there.
- base: clean code with idioms the rules must not flag: a trait imported for its methods (`std::io::Write`), a
  `pub use` re-export, a `pub(crate)` helper used by a sibling module, an `Err(e) => return Err(..)` arm,
  inline format arguments (`{name}`), a `#[cfg(test)]` module whose helper only tests call, a `[lints]`
  table that only tightens.
- bad: one instance of every Rust rule except the recorded gap (defensive/needless-check), mostly in
  `src/slop.rs`; `src/store.rs` imports `src/api.rs`, which codeeval.json forbids; `mod gone;` has no file;
  `regex` is used but not declared and `chrono` is declared but not used; `dead_code = "allow"` relaxes the
  lints; `tests/store.rs` holds a tautological assertion and one in a dropped `thread::spawn`.
- clean: the same features as bad (a slop module, regex, an audit key read), without the defects.
codeeval.json: store.rs must not depend on api.rs; `.env.example` declares the keys (TRIM_SUFFIX).
