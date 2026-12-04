# TECH: dependencies, design and trade-offs

## Dependencies (pinned in go.mod)

| Purpose | Choice | Why / trade-off |
|---|---|---|
| Language | Go 1.26 | Required by the PRD. One CLI binary; cgo (Tree-sitter) means it is not fully static. |
| Parsing | `github.com/tree-sitter/go-tree-sitter` v0.25.0 (official bindings) + `github.com/tree-sitter/tree-sitter-go` v0.25.0, `tree-sitter-typescript` v0.23.2, `tree-sitter-c-sharp` v0.23.5 (v0.23.5 rather than v0.23.1: on a 5,221-file C# repository it parses all but 40 files, 34 of them generated with #if branches, against 122 for v0.23.1) | Required by the PRD. These are the official, maintained bindings, and grammars for TypeScript and C# exist for the same runtime. Trade-off: cgo, so a C compiler is needed to build. There was no toolchain blocker, so the prescribed parser was kept. `go/ast` would have been simpler for Go alone but would not generalise to TS/C#. |
| TypeScript grammar | `github.com/tree-sitter/tree-sitter-typescript` v0.23.2 | Official grammar (TypeScript and TSX) for the same Tree-sitter runtime; added in 0.2.0, fetched once through the Go module proxy with checksum verification. Known grammar gaps seen on Legato: a semicolon-free interface member whose name starts with `in` (e.g. `in_review: number`) and `typeof import("…")` inside type arguments produce parse errors; affected symbols are excluded from duplication and the files are reported. |
| Kotlin grammar | `github.com/tree-sitter-grammars/tree-sitter-kotlin` v1.1.0 | The maintained Kotlin grammar for this runtime. It has few fields (a call's callee and arguments, a function's body, an if's branches and a navigation's parts are read by position), so the shared cognitive walk and the judgement detectors take optional hooks for them, and `true`, `false`, `null`, `break` and `continue` parse as identifiers. Known gaps: `fun interface`, and a one-line body holding a property (`object O { val x = 1 }`), are parse errors; the affected symbols are excluded from duplication and the files are reported. |
| Rust grammar | `github.com/tree-sitter/tree-sitter-rust` v0.24.2 | The official Rust grammar for this runtime. Macro arguments are token trees, not expressions: their identifiers are recorded as references (and inline format arguments are read from string literals), but their branches, calls and boolean operators are invisible to complexity, calls and assertions are compared as token text. `if let A = x && y` is a `let_chain` without fields, so its `&&` is not counted. Comments are `line_comment` and `block_comment`, which the shared walks now recognise (`sitterutil.IsComment`). |
| Index | `modernc.org/sqlite` v1.63.0 | Pure-Go SQLite, so no second cgo dependency. Stores parse results and a queryable `symbol` table keyed by (adapter, adapter version, blob id). Unchanged blobs are never reparsed across snapshots, commits or runs. |
| Git | `git` CLI | Required by the PRD. Uses plumbing only: `rev-parse`, `ls-tree -z`, `cat-file --batch`, `diff --name-status -M -z`, `rev-list --first-parent`, `ls-files -z`. |

Builds are offline and pinned: `GOTOOLCHAIN=local GOPROXY=off
GOFLAGS=-mod=readonly`, with the module cache populated (README → Build from
source). CI builds and tests with the Go version `go.mod` names and the
runner's C compiler. A release is built natively on a GitHub runner per
platform, since cgo rules out cross-compiling from one host, and the binary
is stamped with the release's version through `-ldflags -X`
(README → CI and releases).

There are no other third-party dependencies. Line diffs (bounded Myers),
glob matching, MinHash and Tarjan SCC are small in-process implementations.

## Pipeline

```
resolve revs ─▶ index base snapshot ─┐
               index target snapshot ┴▶ change set (files, line ranges, symbol mapping)
                                     ─▶ scoring/v2 (debt per snapshot, ledger, factors), judgement, defect rules, clones
                                     ─▶ reports (versioned JSON + Markdown)
```

- **Snapshot** (`internal/index`): every tracked file (in worktree mode also untracked, non-ignored files) is classified by role
  and language. Supported files are parsed through the cache, in parallel,
  and symbols get identity keys (`lang:unit|package|Container.Name`). Graphs
  are built per adapter. A snapshot is immutable, and the evaluator keeps a
  three-entry LRU so a run over first-parent steps reuses each commit's
  snapshot for the next step.
- **Change set** (`internal/change`): name-status with rename detection, and
  in-process line diffs for line counts and changed ranges. Symbols are
  matched by key across all changed files. Unmatched symbols with an
  identical exact fingerprint (which excludes the name) are paired as
  `renamed`. The other statuses are `modified`, `moved` (same identity and
  body, different file), `formatting_only` (touched but token-identical),
  `added` and `deleted`.
- **Engine** (`internal/engine`): opens the repository read-only, resolves
  revisions, builds snapshots and change sets with the cache, and walks
  first-parent steps for the commands. Scoring v1's analyzers and its
  coverage, scoring and report assembly were removed; what they measured
  that v2 did not was carried into `check` (CHANGELOG inventory).

### Defect rules (`internal/rules`)

```
snapshot ─▶ per language: source/test/generated files without syntax errors, re-parsed to Tree-sitter trees
         ─▶ each rule × language Impl.Check(ctx)   (ctx: files, all paths, reader, graph, config, memo)
         ─▶ findings (generated files dropped, --path filter) ─▶ [change mode] multiset compare by rule|file|key
```

Rules are not debt. Rules report defects that are either provable (gate) or need a human decision
(advisory), and they are never folded into a score. The registry keeps the
definition (catalog) separate from implementations (one per language), so
coverage gaps are explicit and listed. Trees are parsed once per run and
shared by all rules. Values shared across rules, such as the TS resolver,
manifests and module lists, are memoised per language.

Rules about files that are not source (manifests, `tsconfig.json`,
`.golangci.yml`) belong to the language whose tools read them and find them
through the context's paths and reader, as the dependency rules read
`go.mod` and `package.json`. A `codeeval-ignore` comment in such a file
applies to its findings like one in source. A rule that cannot check a
snapshot (`config/undeclared-key` without a configured declaration file)
calls `Context.Unavailable`, and its coverage is `unavailable` with the
reason, not `checked`. In a change, `NewReport` leaves out the findings of a
rule and language that was unavailable on one side only (status
`not_comparable` when the base lacked it), rather than reporting each one as
introduced or resolved.

An implementation can also check one file at the repository root
(`Impl.Path`) instead of one language's files: the `.codeeval.json` part of
`guardrails/relaxed-analysis-config` (language `codeeval`). It runs like a
single-file check, and has a coverage row only in a snapshot that has the
file, so reports of repositories without one are unchanged.

Rules that judge prose or style, not provable defects (the `comments`
rules), are advisory and file-local, so they run in the quick tier. Their
language-neutral part (the narration lexicon, word splitting and
stemming in `prose.go`, the comment walk in `comments.go`) lives in the
rules package; each language passes only its statement-block node kinds
and how it names the enclosing declaration. Lexicon phrases are anchored
against their ordinary uses, and each detector was run over the whole
first-parent history before shipping (precision over recall).

### Judgement (`internal/judgement`)

```
change.Set + lineage ─▶ new callables and the changed ones that call them, as Tree-sitter trees of the changed files
                     ─▶ each detector (through a grammar: Go, TypeScript, Kotlin, Rust) ─▶ items, accepted items, moves
                     ─▶ scorev2.CheckReport.AddJudgement: the section, the relocated-debt note from the moves,
                        and the diverged-copies note from the divergent clone groups
```

Judgement items are not rules: rules have a severity and can gate, and these
must not be able to. They are attached to the check report after it has
decided, so no fail mode, fingerprint or budget can read them. A detector asks
the grammar what a node is, so a language is supported once it has a grammar.

- *Speculative generality* (`speculative.go`) needs no repository-wide call
  graph: a call of a new function can only be in code the change touched,
  and judgement already holds those trees, so the four detectors read call
  arguments from them (each in its caller's source). An item is asked only
  when the name's reference count in the repository equals the calls found
  and no test names it, so anything unseen (a use as a value, a top-level
  call, a same-named function) hides an item rather than creating one.
  `single-implementation` reads Go method sets by receiver name across the
  target snapshot, and TS `extends` clauses in files that mention the name.
- *Moved code* is a local alignment (match 2, gap or mismatch -1) of the new
  body with the tokens on the lines its caller lost. Containment alone would
  let common tokens scattered over a large deletion add up to a copy.
- *Divergent clone* reads the base's structural clone groups (the population
  of duplication debt) and the change's modified callables. A copy counts as
  left behind when its body text is unchanged (same exact fingerprint); a copy
  that now shares the edited callable's fingerprint was edited the same way.
  The diverged-copies note counts a group only when the edit was the one change
  to it, so the debt the group lost is that edit's.
- *Change island* is reachability by name over the target. Each identifier
  in a file with new symbols is attributed to the innermost new symbol around
  it (a method to its new type), else to older code; a file without new
  symbols contributes its parse result's references. An identifier is a
  declaration only as the name of a declaration kind each grammar lists; a
  JSX tag, a generic or qualified type and an import specifier also have a
  name field, and are uses. A name used by older
  code, an entry point or library surface wires that symbol, and wiring
  spreads along what wired symbols use. What is left, joined by references in
  groups of two or more, is checked once more against the text of older code
  (strings and comments included, new symbols and their doc comments blanked)
  before it is reported, so a use the parse results do not record hides an
  island rather than leaving one.
- *Unrelated tuple* is data flow without order: a local depends on everything
  ever assigned to it and on the conditions that guard it, except conditions on
  an error alone. `s.With` and `s.hookOffs()` are different inputs; `s` as a
  whole overlaps both.

## Key decisions

- **No single score.** Debt is reported by component, module and language;
  defects, near duplication and questions are separate sections. This
  follows the PRD's "no single opaque score". (scoring/v1, removed, gave a
  −2…+2 score per analyzer from absolute thresholds.)
- **New functionality is not degradation by itself.** A new callable a
  little above the hotspot threshold is guidance; new dependency edges are
  information, and only cycles and configured rule violations are debt.
- **Duplication is attributed by delta**, by comparing each repository-wide
  clone group before and after. Pre-existing duplication, renames and moves
  leave groups unchanged. Consolidation shrinks groups and is credited.
- **Structural similarity is a candidate signal.** Exact-structure matches
  are measured facts, but their meaning is labelled with a caveat.
  Near-miss pairs (`clones/v1`) are verified and never scored.
- **Unsupported is not neutral.** Changed files in languages without an
  adapter are counted as not measured, changed files with syntax errors are
  named as not reliably measured, and snapshot reports carry coverage.
- **Deterministic output.** No timestamps, sorted findings, sorted maps, and deterministic Git identities in fixtures. A test
  asserts byte-identical JSON across cold-cache, warm-cache and no-cache runs.
- **Read-only evaluation.** See the README's "What it reads and writes".
- **Configuration can come from the evaluated repository, from the base.**
  This replaced the earlier rule that configuration is never read from the
  evaluated repository. A project tunes checks where it works on them, in a
  committed `.codeeval.json` (names and levels, ESLint-style), so the rule
  that was there to protect the check now governs where the file is read
  from: through `ls-tree` and `cat-file` (never the working tree) at the
  revision under evaluation, which for a change is its base. A change is
  judged by the configuration it started from, so it cannot relax its own
  check; its edit applies once merged, and the report says so. The file is
  data: a regular file of at most 64 KiB, strict JSON, unknown keys and
  names refused, nothing run. An invalid file fails the command instead of
  falling back to the defaults, which would quietly re-enable what the
  project turned off or drop the gates it set. A `--config` file is laid
  over it (decoded over the merged result, as one file is over the
  defaults; for levels a name beats its category in any file, and the
  upper file wins for the same name). Relaxations in the file are findings
  of `guardrails/relaxed-analysis-config`, keyed by setting and value, so a
  change that relaxes one shows it as introduced. A hook's base follows the
  agent's commits, so the hooks name the configuration's revision apart
  (`--config-rev`, the merge-base with the default branch): the file that
  judges an agent is one the agent cannot have committed, and an edit
  applies once it is on the default branch. An invalid file at that
  revision is its own exit code (4), distinct from "could not check" (1),
  so the hooks block on it instead of letting the stop through; the cost
  is that a broken file on the default branch blocks every agent until a
  person fixes it, which is the point. What this cannot stop is stated in
  the README: once on the default branch, a relaxation applies.
- **The tally is opt-in.** Writing into `.git` from a check, however
  small, is a change to what a check does to a repository, so it happens
  only when the project's configuration says so (`tally.enabled`), read
  from the same revision as every other setting: for the hooks, the
  default branch. The hooks do not parse configuration; they ask
  `codeeval vote --enabled`, and only until they have mentioned voting.
- **Splits are judged by the summed cognitive complexity.** Cognitive
  complexity charges nesting, so the sum over a function and the pieces cut
  from it falls when a nested block is pulled out and stays when flat code
  is cut. That one number separates the extraction worth rewarding from the
  one that only satisfies a per-function threshold, without guessing at
  intent: de-nesting is not asked about, a flat split is one question about
  chunking (with deterministic cues), and the relocated-debt note counts
  only flat splits. `moved-code` keeps its question only as the fallback
  when `flat-split` is off.
- **Votes are kept beside the repository, and read by no check.** A vote
  is an opinion; letting it change a level would let an agent vote a check
  off. So `vote` appends to `<common git dir>/codeeval/votes.jsonl` (shared
  by worktrees, never tracked, one `O_APPEND` write per line so concurrent
  writers do not interleave) and only `votes` reads it, for a person who may
  edit `.codeeval.json`. Separate clones do not share votes; git notes on a
  dedicated ref would carry them, as they carry provenance, and are left
  for when that is needed.
- **Outcomes are recorded as what was raised, and derived when read.** The
  hook records each run's raised and suppressed items, keyed without line
  numbers (`analyze --tally`), and `votes` works out *fixed*, *kept* and
  *suppressed* per session from the run after an item's last raise. Writing
  outcomes at the time would need the hook to know the future; deriving
  them keeps the file append-only and lets the rule change without
  rewriting it. *Fixed* needs a later run that evaluated the item: same
  base and configuration hash, its check not among the run's unevaluated
  checks (per language, since a rule can be file-local in one language and
  cross-file in another), its file in scope. Anything else is *not
  rechecked*, which no suggestion counts, rather than a guess either way.
  The Claude Code hook's base moves at a stop that passes,
  which drops committed items from later runs; that is read as *kept*, not
  *fixed*, which is the more conservative reading for a tally whose purpose
  is to find checks nobody acts on.
- **The hooks block on structure, not on a debt budget.** A budget on net
  debt is a meter, and agents optimised for the meter: they reshaped code
  until the number fell under it. `fail-on structure` blocks only on what a
  person would also stop for: an existing function made worse as a hotspot
  (lineage-aware, so a rename is not a new function), a new function far
  above the threshold (twice it by default, so a modest new hotspot is
  advice, not a wall), a new structural clone, a new dependency violation
  or cycle. Everything else stays in "Do this first" as guidance, and flat
  splits are a judgement question rather than a block or a reward. The
  debt model, its numbers and every other fail mode are unchanged; only the
  hooks' default moved.
- **Levels are applied after checking, not inside rules.** A defect rule
  set to another level gives that level to every finding of the rule once
  the run is done, so findings cached per file content stay valid under any
  configuration. A debt component that is off is not measured at all, so
  totals, modules, deltas, factors and actions agree and telescoping holds.

## scoring/v2 (experimental)

`internal/scorev2` scores snapshots directly from the index (the same
symbols, metrics, fingerprints and graphs the rest of the tool uses) through
read-only engine accessors (`internal/engine/access.go`). Design choices:

- **State, not events.** Every quantity is a function of one snapshot, so a
  delta is after − before and per-step deltas telescope exactly (consistency
  under a fixed model and config, not calibration). scoring/v1's
  change-attributed scores did not have this property.
- **Additive debt.** Debt is attributed to the module that owns the callable,
  clone member (pro rata (n−1)/n) or importing unit, so modules sum to the
  codebase.
- **Cognitive complexity, not cyclomatic.** Debt, hotspots and gates use
  cognitive complexity (SonarSource): it weights each branch by how deeply it
  is nested and gives a function no base cost. Cyclomatic complexity counts
  every path equally and adds 1 per function, so it neither charged nesting
  (which needed its own debt component) nor credited a real extraction
  fairly. Cyclomatic complexity, decisions and max nesting stay as reported
  measurements.
- **Companion debt instead of judging intent.** Cognitive complexity gives a
  function no base cost, so extracting code always lowers the caller's
  complexity, and a split below the threshold can look like a fix. Parameter
  debt ((parameters − 4)² per callable, the receiver not counted) and length
  debt (above 80 lines) charge the shape of the result. The square is the
  point: each helper gets the hotspot threshold (15) free, so a linear
  charge let a helper threading eight locals cost less than the excess the
  split removed; at (8 − 4)² = 16 it costs more. As with SonarQube's
  parameter and length rules, a helper that needs many of its caller's
  locals pays for its wide interface. Bundling parameters into a struct evades the count; that is
  stated, not detected.
- **Hotspot excess instead of hotspot counts.** Σ max(0, cognitive − H)
  removes the threshold-edge step of counting hotspots: shrinking a
  cognitive-60 function to 40 removes 20 points, and a new helper at 16 adds
  1. It rewards splitting large functions; the cognitive ledger of the
  changed callables shows whether complexity was removed or only moved.
- **Debt as the one scalar, no score.** A normalised score can be raised by
  adding low-complexity code, so the 0–100 score was removed; debt per kLOC
  stays as a measurement for comparing sizes. Debt cannot be diluted that way
  but is size-sensitive and gameable (deleting code or features, reshaping
  syntax), so it is reported with its components, raw measurements and
  evidence, alongside behaviour, coverage and scope guardrails.
- **Advisory gates** replace thresholds for "should never get worse" checks.
- Deferred: calibrated bands (percentiles of a repository's own historical
  step rates), configurable weights, non-import rule types.

## Known limitations

- Go references are matched by name. `obsolete` and `callers` can miss
  reflection, linkname, interface satisfaction and build tags. They are
  labelled heuristics.
- Go import cycles do not compile, so cycle fixtures are intentionally
  non-building. TypeScript directory cycles are legal and indicate coupling.
- Rust units are module files (`PackageOf` is the path): a module is a
  file, privacy stops at it and `use crate::a::b` names it, and the files of
  one directory are sibling modules of a parent declared elsewhere, so
  symbol identity, graph nodes, architecture globs and churn grouping work
  per file. Symbol keys carry inline modules (`inner.f`), trait impls
  (`<T as Display>.fmt`) and, for one item's cfg variants, the predicate
  (`N[cfg(unix)].f`). The graph needs the crate's module tree: targets come
  from each `Cargo.toml` (`[lib]`, `[[bin]]`, `src/lib.rs`, `src/main.rs`,
  `src/bin`, examples, tests, benches, `build.rs`; without any manifest every
  `lib.rs` and `main.rs` is a root) and the tree from `mod` declarations, so
  a file no target reaches has no module path and its `crate::` paths are not
  resolved. `Cargo.toml` is read by a small reader for the TOML Cargo uses
  (tables, array tables, dotted and quoted keys, basic and literal strings,
  triple-quoted strings over several lines, booleans and numbers as text, arrays and inline
  tables over several lines). It does not decode escapes (`\n`, `\u00e9`
  keep the escaped character as written, which no Cargo key it reads
  needs), and it reads only `[package]` name, build and edition (the
  `edition.workspace` marker, not `[workspace.package]` values),
  `[lib]` and `[[bin]]` name and path, the dependency tables (also under
  `[target.'cfg'.…]`, dotted `[dependencies.x]` and `x.workspace = true`
  forms), `[workspace]` members and dependencies, and lint tables:
  `[[example]]`, `[[test]]` and `[[bench]]` paths, features and `[patch]` are
  not read (the default `examples/`, `tests/` and `benches/` layout is).
- Kotlin units are directories (`PackageOf`): a package need not match its
  directory, but the declared package cannot be read from a path, and
  Gradle source sets keep one package's directories apart (commonMain and
  jvmMain, main and another module), which is what architecture globs, keys
  and churn grouping should see; symbol keys still carry the declared
  package. Graph edges come from imports and same-package names, kept within
  a Gradle module or towards the modules it names with `project(":x")`;
  type-safe project accessors, convention plugins, `projectDir` remapping and
  Java sources are not read.
- Locality uses a two-hop neighbourhood in the import graph only. Runtime
  wiring, config and tests are invisible to it.
- Lines moved within a file are not detected, only symbol moves.
- Very large diffs (more than 2000 line edits in a file) fall back to treating
  the whole file as changed (`approximateDiff: true` on that file).
- Per-step debt ledgers are additive (they telescope); the factors and
  defects of separate steps are not, since repository-wide measurements
  interact across steps.
