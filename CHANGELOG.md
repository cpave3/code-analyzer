# Changelog

Releases are tagged `vX.Y.Z` and published on
[GitHub](https://github.com/cpave3/code-analyzer/releases); the release
workflow turns `## Unreleased` into the new version's section and uses it as
the release notes. Versions up to 0.9.3-poc were local builds, without tags
or releases.

## Unreleased

- **The Legato managed hook runs on every compatible agent by default.**
  `integrations/legato/HOOK.yaml` no longer lists `agent_tools` (it named
  only Claude Code and Chimera): with the field absent Legato drives the
  hook for every compatible adapter, including Pi, unless an agent is
  opted out in Legato. The stop script already needed no Claude Code
  fields, so a stop payload with no `transcript_path` checks as before;
  `yields_to` (Claude duplicate detection), `requires.paths` (missing
  dependency turns the hook off) and the safety gates are unchanged.
  Releases copy the one source file, so a packaged `legato-hook/` gets
  the same default.
- **Fix: memory followed the size of the checkout.** Working-tree mode read
  every tracked file, assets included, and kept the bytes, and diffed changed
  files it has no use for: in a 4.9 GB checkout a stop hook grew to 7.8 GB and
  was killed, its agent with it. Unmodified files are no longer opened, assets
  and large data never are, and only changed source is held: the same change
  now peaks at about 70 MB. A binary file under a source extension is no
  longer parsed.
- **Limits** (README, "Limits"): `analyze` skips a change of more than
  `limits.maxFiles` (2,000) source files or `limits.maxLines` (200,000)
  changed lines, and every command stops past `CODEEVAL_MAX_MEMORY` (2,048
  MB; 1,024 in the Legato hook). Both are the new **exit code 5**, "too large
  to analyse", with the reason in the report (`skipped`). The hooks let it
  through and say so.
- **The Legato hook in a shared checkout** (on the default branch) checks
  only the files the agent's transcript shows it or its subagents editing,
  not every agent's commits since it started. Files changed only by shell
  commands are not checked there. Without a transcript the base is the last
  passing stop. New flag: `analyze --transcript FILE`.
- **Faster on large changes:** a judgement detector walked every changed
  function once per new function. A change of 200 new Go files (30,000 lines)
  took 48 s and now takes 2 s.
- Reports name at most 10 paths of a scope (JSON has them all).

## 0.11.0 (2026-12-04)

- **`readability/mixed-condition`** (advisory, new category `readability`):
  a condition whose `&&` and `||` alternate, groups of one operator nested
  in a run of the other, 3 or more levels deep or with 3 or more such
  groups. Flat runs pass however long, and so do ordinary guards. Go,
  TypeScript, C# (with `and`/`or` patterns), Kotlin and Rust (with let
  chains), in one shared walker. A range check (`lo <= x && x <= hi`) is
  one operand. The message lists the groups to name, says
  when one relies on `&&` binding tighter than `||`, and asks for names; a
  C# LINQ predicate gets expression-safe advice (chained `.Where`, named
  `Expression<Func<T, bool>>` or `IQueryable<T>` extension methods).
  Limits in the new `defects.mixedCondition` (`maxDepth`, `maxNested`,
  default 2 each), left out of the configuration hash when unset; raising
  one is a reported relaxation. Defaults set from measurements of two
  repositories (README, "Readability items"). Reports of code with such
  conditions gain advisory findings.
- **`readability/nested-ternary`** (advisory): a ternary nested in
  another's condition or true branch (`a ? b ? c : d : e`), directly or in
  parentheses, or an else-if chain of more than
  `defects.nestedTernary.maxChain` ternaries (default 2, so
  `a ? x : b ? y : z` passes). TypeScript and C#; Go, Kotlin and Rust have
  no ternary (recorded gaps). A chain whose cases all compare one value
  is named a lookup, with a map or `switch` (C#: switch expression) as the
  fix. On Legato it reports 58 (35 nested, 23 longer
  chains), where ESLint's `no-nested-ternary` would report 210.
- **Seven rules after SonarSource** (all advisory; README, "Rules after
  SonarSource"), for the redundant and leftover code Sonar's study of
  LLM-written code found most often among code smells:
  `comments/commented-out-code` (S125; all five languages, the file's own
  grammar decides what is code, with prose filters),
  `readability/redundant-boolean` (S1126, S1125),
  `readability/identical-branches` (S1871, S3923) and
  `readability/immediate-return` (S1488), all five languages through a
  shared statement reader; `lost-errors/log-and-rethrow` (S2139, all five);
  `defensive/useless-catch` (S2737) and `incomplete/empty-class` (S2094),
  TypeScript, C# and Kotlin, with Go and Rust as recorded gaps. Reports
  gain advisory findings; `analyze` lists the simplifications under a new
  action kind, "redundant constructs to simplify".
  `comments/restates-code` no longer reports a comment that reads as code.
- **Readability items reach the agent.** In change mode `analyze` lists the
  readability findings a change introduced under **Readability**, one
  `[r-…]` line each, and "Do this first" names them (*Name the parts of
  the condition*). Both stop hooks hand each one to the agent once at a
  passing stop, as they do judgement items, and never block on them.
- **`judgement/thin-wrapper`** no longer asks about a new predicate whose
  whole body returns one `&&`/`||` condition under a name that says what it
  checks: the shape `readability/mixed-condition` asks for. A predicate
  named `cond`, `check`, `predicate`, `helper`, `part` or the like is still
  asked about.

## 0.10.0 (2026-12-04)

- **Releases.** `.github/workflows/release.yml`, run from `main` with
  `patch`, `minor` or `major`, raises the highest `vX.Y.Z` tag (0.9.3 when
  there is none), tests the commit with the CI workflow, stamps this file,
  pushes the release commit and tag, builds an archive per platform
  (`linux_amd64`, `linux_arm64`, `darwin_arm64`) and publishes a GitHub
  release with `checksums.txt` and this section as notes. New scripts:
  `scripts/next-version.sh`, `scripts/changelog.sh` and
  `scripts/package.sh` (`task package`); `task release:run` starts the
  workflow. CI gained a `package` job that builds and packages a release on
  each of those platforms.
- **The version comes from the build.** A release binary reports its
  release's version (set with `-ldflags -X`; `scripts/release.sh` stamps it
  from `CODEEVAL_VERSION` and now builds with `-trimpath`). Any other build
  reports `dev+<commit>`, with `.dirty` for uncommitted changes, where it
  reported 0.9.3-poc. `tool.version` in reports follows.
- **Documentation** no longer describes a proof of concept: the README has
  Install (from a release), Build from source (without one host's paths), CI
  and releases, and Open work; its read-only section is now "What it reads
  and writes".

- **Legato plugin** (`codeeval plugin install --tool legato`, LEG-760): a
  CodeEval button on each Legato agent's view opens the report on that
  agent's changes, run only when asked, on the latest commit (optionally
  with the uncommitted changes) or a range of the agent's commits, with all
  or quick checks. The page is built from the dashboard's sources into one
  embedded file; releases ship `legato-plugin/` beside `legato-hook/`. The
  Legato installer now serves both.

- **Kotlin is supported** (`.kt`, `.kts`; tree-sitter-kotlin v1.1.0), where
  it was counted as unsupported coverage. The adapter extracts classes and
  their kinds, interfaces, objects, companion objects and type aliases;
  functions, member and extension functions, secondary constructors, init
  blocks and properties with accessor bodies; cognitive complexity (`when`
  once, labelled `break`/`continue`, lambdas and local functions nest; `?:`
  and `?.` add nothing), parameter counts (the extension receiver not
  counted), fingerprints, references (`$name` templates included), Gradle
  test source sets and `*Test`/`*Tests`/`*Spec` files, and a directory graph
  from packages and imports, kept within a Gradle module or towards the
  modules it depends on. 19 of the 21 defect rules have a Kotlin
  implementation (the undeclared and unused dependency rules are recorded
  gaps), and the syntax judgement detectors read Kotlin through a grammar of
  their own. Shared code gained optional, unset-by-default hooks for a
  grammar without call, body, argument and branch fields (the cognitive spec
  and the judgement grammar), `rules.Context.AtNode`, `sitterutil.Named`,
  `lang.Owner` and `rules.StripYAMLComment` (the golangci-lint reader's
  helper, moved); Go, TypeScript and C# results and the default
  configuration hash (`a656fa0ae8e4c954`) are unchanged. The edge fixture's
  unsupported language is now Swift. Reports of repositories with Kotlin
  files now measure them: they are not comparable to earlier reports.

- **Rust is supported** (`.rs`; tree-sitter-rust v0.24.2), where it was
  counted as unsupported coverage. The adapter extracts free functions, impl
  and trait default methods, structs, enums, unions, traits and type aliases
  (inline modules as `mod.Item`, trait impl methods under `<Type as Trait>`,
  cfg variants of one item kept apart by their predicate); cognitive
  complexity (`match` once, `let`-`else` like an `if`, labelled
  `break`/`continue`, closures and nested `fn`s nest, `?` free, macro
  arguments add nothing), parameter counts without `self`, fingerprints,
  references (`{name}` format arguments included) and a module-file graph
  from `use` declarations and paths, resolved through each Cargo target's
  `mod` tree, `pub use` re-exports and workspace path dependencies. Test
  code is test files (`tests/`, `benches/`, `*_test.rs`, `tests.rs`) and,
  inside source files, `#[cfg(test)]` items and `#[test]`-style functions,
  which produce no symbols, references or imports, so inline test modules
  are not production debt. 20 of the 21 defect rules have a Rust
  implementation (`defensive/needless-check` is a recorded gap: Rust has no
  null), including Cargo-based undeclared and unused dependencies, `mod`
  files and `crate::` paths that do not resolve, `#[allow]`/`#[expect]`
  attributes and relaxed `[lints]`, `clippy.toml` and `rustflags`; the
  syntax judgement detectors read Rust through a grammar of their own
  (`unused-option` cannot ask: Rust has no optional parameters;
  `left-unused` does not, see the README). New fixtures: `defects-rust`,
  `judgement-rust`, and the clean crate in `defects/base/rs`. Shared code
  gained `sitterutil.IsComment` (Rust and Kotlin name comments
  `line_comment` and `block_comment`), `CognitiveSpec.Conditional`, optional
  judgement grammar hooks (path calls, parameter lists, extra reads,
  returned values, implementations, entry points, test code), and
  `rules.File.Counts`/`Context.SumCounts`; all are unset or unused for Go,
  TypeScript and C#, whose results and the default configuration hash
  (`a656fa0ae8e4c954`) are unchanged. Reports of repositories with Rust
  files now measure them: they are not comparable to earlier reports.

- **scoring/v1 is folded into v2 and removed.** `evaluate`, `history` and
  `analyzers` are gone (they exit 2 naming `check` or `analyze`, `score
  --steps` or `attribution`, and `rules`), with the six analyzers, the v1
  report and Markdown, `cmd/codeeval-fixtures` and
  `scripts/fixture-reports.sh`. `scripts/legato-eval.sh` now writes v2 step
  ledgers and the analysis to a directory of its own. Carried over first:
  `check` (and `analyze`) state test churn and changed files with syntax
  errors, and list exported API changes (with the files using a removed or
  re-signed name) and internal dependency changes, all information, never a
  failure (JSON `size.changedTestFiles`, `size.changedTestLines`,
  `size.syntaxErrorFiles`, `size.baseSyntaxErrorFiles`, `apiChanges`,
  `dependencyChanges` (an edge in scope through any of its import sites),
  all omitted when empty, so other check output is unchanged); two new
  judgement detectors, `judgement/unrelated-churn` and
  `judgement/left-unused`, advisory by default, which read only names,
  references and the dependency graph and so cover C# as well as Go and
  TypeScript. The v1 configuration keys are accepted and ignored
  (the default hash is unchanged, `a656fa0ae8e4c954`) and no longer
  reported as relaxed thresholds. The v1 reports in `examples/legato` and
  `examples/fixtures` are kept, with a note, as historical records. Every
  behaviour the v1 end-to-end tests reached has a v2 test
  (`e2e/change_test.go`, `e2e/carried_test.go`); the language half of the
  registration contract test is ported. Before anything was deleted, this
  is what v1 provided, and where each item is in v2, was carried over, or
  was dropped and why:

  | v1 item | v2 |
  |---|---|
  | Per-analyzer −2…+2 scores, score rules, directions | Dropped by design: debt, gates and `fail-on structure` replace the verdicts; v1 was frozen and never summed |
  | Duplication: exact and structural redundant callables, before/after | In v2: ledger components and the clone gates (`check`, `score`) |
  | Duplication: clone groups introduced or removed, with group size and evidence | In v2: duplication factors introduced/worsened and improved (`check`), structure case (c) |
  | Duplication: a pre-existing clone group touched (neutral) | In v2: `judgement/divergent-clone` asks when one copy is edited and the others are not; a touch that leaves the structure as it was is not reported (v1 marked it neutral) |
  | Duplication: near-structural MinHash candidates for changed callables | In v2: `clones/v1` near-miss pairs in `analyze` (broad tier), introduced pairs, verified exactly, plus fragments |
  | Complexity: per-callable before/after rows (cognitive, cyclomatic, decision points, nesting, lines, statements) | In v2: changed-callable totals (`check`), and every callable above a threshold as a factor with these metrics; rows of callables below every threshold are dropped (no threshold crossed, nothing to act on; the diff shows them) |
  | Complexity: hotspots added or deleted, hotspot transitions in existing code | In v2: complexity factors introduced/worsened and improved, structure cases (a) and (b) |
  | Complexity: "removed from modified callables, matched by added ones: redistribution" | In v2: the relocated-debt note, `judgement/flat-split`, `judgement/moved-code` |
  | Complexity: metrics of changed callables in a syntax-error region (diagnostic); base-side parse errors | Carried over: `check` and `analyze` name changed files with syntax errors on either side, base-only paths included, whose metrics are unreliable |
  | Dependencies: internal units and edges, before/after | In v2: ledger components (`score`, `check`) |
  | Dependencies: internal edges added and removed | Carried over: `check` and `analyze` list dependency changes (never a failure) |
  | Dependencies: fan-in and fan-out of touched units | Dropped from the CLI, deliberately: only their change is derivable from the dependency changes `check` lists; the absolute values need the snapshot graph, which the dashboard's Dependencies view shows per commit. v1 reported them as information only |
  | Dependencies: external dependency references (a count) | Dropped: a count with no judgement; external dependency problems are the defect rules `dependencies/*` |
  | Dependencies: cycles introduced/removed; rule violations introduced/resolved/pre-existing | In v2: cycle and violation factors, improved factors, gates, structure case (d), `architecture/import-policy` |
  | Scope: files and lines changed by class | In v2 for source and unsupported languages (`check` Change line); test files carried over (below); docs, build and generated counts dropped (counts with no judgement; `git diff --stat`) |
  | Scope: symbols by status (added, deleted, modified, renamed, moved, formatting-only) | In v2: modified/added/deleted callables and their cognitive totals; renames and moves feed lineage; the per-status counts are dropped (a diff summary) |
  | Scope: exported API added, removed, renamed, signature changed, with name-based referencing files | Carried over: `check` and `analyze` list exported API changes (information, never a failure) |
  | Scope: changed units disconnected from the main change (information, low confidence) | Dropped: v1 did not score it and called it low confidence |
  | Scope: formatting- or rename-only churn in units unrelated to the main change | Carried over: `judgement/unrelated-churn` (a question): churn on any symbol, types included; units from changed symbols and changed files (an import-only change is a unit); every language with a dependency graph, C# included; in a `--path` scope where any member of the group is |
  | Obsolete: non-exported callables referenced before and unreferenced after, left in place | In v2: `dead-code/unused-private-function` introduced in change mode covers functions nothing references any more; carried over: `judgement/left-unused` for what it misses (a function or method only tests call now; a Go unexported method no longer called), in every language whose adapter has references, C# included |
  | Obsolete: credit for deleting callables that were already unreferenced | In v2: the dead-code findings it resolves (`defects`, `analyze`: resolved) |
  | Correctness: "not assessed" | In v2: every report's notes say nothing checks behaviour |
  | Correctness: test-file churn as context | Carried over: `check` and `analyze` state test files and lines changed |
  | Coverage per analyzer and status (ok, partial, unsupported, error): unsupported is not neutral | In v2: unsupported languages are "not measured" (`check`), snapshot coverage (`score`, `explain`, dashboard), defect coverage per rule; syntax errors carried over (above) |
  | Evidence with side and commit per finding | Dropped: v2 reports name base and target once; locations are file:line, improvements are base-side |
  | Change summary: every changed symbol with status and both locations | Dropped: a diff listing with no judgement |
  | Language coverage (adapter versions, capabilities, limits, files by class) | In v2: `codeeval languages`, coverage in snapshot reports |
  | Diagnostics: change-level (parse errors, unsupported files) and snapshot counts by code | Parse errors and unsupported files: see above; snapshot counts by code dropped (aggregates with no action) |
  | Limitations | In v2: each report's notes; v1's statement of what working-tree mode reads is dropped from reports (the `--untracked` help and the README say it) |
  | `--timing` | Dropped: no v2 command had it; the dashboard shows cache statistics |
  | `history`: net report plus one per first-parent step | In v2: `score --steps` (telescoping per-step ledger), `attribution`, the dashboard |
  | `codeeval analyzers` | Dropped with the analyzers; `codeeval rules` lists every named check |
  | Analyzer registration contract (add an analyzer without touching others) | Dropped with the analyzers; the language-adapter half of the contract test is kept |
  | Config keys `duplication.degradeAt`, `duplication.significantDegradeAt`, `complexity.degradeAt`, `complexity.significantDegradeAt`, `scope.formattingOnlyChurnAt` | Kept accepted and ignored: rejecting them would break existing files, and removing them from the defaults would change every configuration hash |
  | `cmd/codeeval-fixtures`, `scripts/fixture-reports.sh`, `examples/fixtures`, `examples/legato` v1 reports | Tooling removed; the reports are kept as historical records that can no longer be regenerated |

- **`comments/change-narration` is off by default.** On real code it had
  reported comments that describe behaviour ("no longer", "placeholder",
  "now uses") and nothing else. Turn it on with
  `"rules": {"comments/change-narration": "advisory"}`. A rule can now be
  defined off by default (`defaultOff`); `codeeval rules` shows it.
- Fix: `comments/change-narration` no longer reports "placeholder" or "no
  longer" used as description. "placeholder" needs a deferral context (it
  opens the comment, "this is a placeholder", or "until"/"for now" after
  it); "no longer" needs to open a sentence about the code, or follow
  "we". Both false positives (a detector's "name is a placeholder", a
  mid-sentence "it no longer pays") are near-miss tests; at HEAD the rule
  now reports nothing in this repository, where it reported exactly those two.
  "now uses" and "the new implementation/code/…" likewise need to open a
  sentence (or, for "now uses", follow "this", "it", "we" or "the code"):
  "each file now uses the new name" and "the rest of the new code" are
  description.

- **Hook tests and docs for `structure`.** Hook tests whose fixtures relied
  on the net-debt budget now exercise `structure` (new functions above the
  bar), the budget keeps its own tests under
  `CODEEVAL_DEBT_FAIL_ON=net-debt`, and a Legato test checks that a block
  names its case. The README (fail modes, hooks sections, "Requires
  judgement"), TECH, the skill and the hook READMEs describe the new
  default; `codeeval rules` lists `judgement/flat-split`.

- **Invariants of `structure`** (`e2e/invariants_test.go`, five new
  variants of the invariants fixture): de-nesting a hotspot passes and is
  asked about by nothing; a well-formed flat split passes as one flat-split
  question; a flat split through an 8-parameter helper passes with the
  wide-interface cue and parameter debt as guidance; growing a hotspot
  fails (a); a new callable at cognitive 31 fails (b), at 20 passes with
  guidance; a new structural clone fails (c); rename, move, formatting and
  padding pass and raise nothing. The debt-model invariants are unchanged.

- **The bar, up front.** The Claude Code hook's `SessionStart` text, the
  skill and the hook docs state it before code is written: keep functions
  flat; when one grows, pull out a nested step with a narrow interface (it
  lowers complexity); splitting flat code is fine when the pieces are units
  a reader would name, and is asked about; what blocks is (a) to (d) of
  `structure`; everything else is guidance. The pre-push check it prints
  uses `--debt-fail-on structure`.

- **`judgement/flat-split`**, and de-nesting is no longer questioned.
  Cognitive complexity charges nesting, so pulling a nested block out
  lowers the summed complexity of a function and its pieces, while cutting
  flat code does not. When a changed function is cut into new ones (the
  pieces `moved-code` found) and the sum did not fall, one `flat-split`
  item on the function names the pieces ("split into N functions; total
  cognitive complexity B → A, so nothing got simpler, the code was
  divided"), asks the chunking question, and adds cues: a piece with more
  than `complexity.maxParameters` parameters, a placeholder name, a piece
  of fewer than 3 statements. When the sum fell (de-nesting) nothing is
  asked, and `moved-code` no longer asks about those pieces either; it
  asks about the pieces of a flat split only when `flat-split` is off. The
  relocated-debt note counts only flat splits. LEG-727's two de-nesting
  extractions are no longer questioned; its flat one is a `flat-split`.
  These are judgement items: no verdict, debt number or fingerprint
  changes, but the `judgement` section of every report lists the new
  detector.
  - Fix: the summed complexity covers every new callable the split
    callable reaches, directly or through new ones, whatever its size. A
    piece under `movedCode.minTokens` was left out, so `Process` 4 → 0 + 3
    (`large`) + 1 (`small`) read 4 → 3 and nothing was asked. The item
    lists those callables too.
  - Fix: a `--path` scope that holds only a split's pieces still asks
    about it: a flat-split item is in scope where its callable or any
    piece is. With `flat-split` on, `moved-code` stays quiet, so such a
    scope asked nothing.
  - Intended: with no moves on de-nesting, the relocated-debt note at the
    top of check and analyze reports no longer appears for a de-nesting
    extraction, under every fail mode.

- **`structure`, a fail mode that does not reward meter-chasing, is the
  hooks' default.** Blocking on a net debt budget made agents reshape code
  to get under it. `check --fail-on structure` / `analyze --debt-fail-on
  structure` fail only when a change (a) grows an existing callable as a
  hotspot (lineage-aware: it crosses the threshold, or was above it and
  grew by at least `complexity.blockGrowth`, default 3), (b) adds a callable above
  `complexity.blockNewAbove` (default twice the hotspot threshold, 30;
  raising it is a relaxation; left out of the hash unless set), (c) adds a
  structural clone, or (d) adds a dependency rule violation or cycle.
  Everything else is guidance in "Do this first". The failure line,
  "Do this first" (**Blocking**, first) and JSON (`blocking`) name each
  case and callable; the fingerprint covers only them. Both hooks default
  to it (`CODEEVAL_DEBT_FAIL_ON` still overrides; `net-debt` with
  `CODEEVAL_DEBT_BUDGET` behaves as before). The CLI's defaults, and every
  other mode's output, are unchanged.
  - Fix: (c) and (d) follow what the change introduced (a new clone group
    or member; a new violation or cycle) rather than the repository-wide
    net gates, which a removal elsewhere in the same change cancelled:
    deleting one clone while adding a 110-statement copy passed. LEG-727's
    split now fails (c): it made `Step.Start` and `Step.StartOnTask`
    structural copies, which the net gate hid.
  - Fix: a hotspot renamed and rewritten past lineage's size limit escaped
    (a) as new code under 30. When the one callable added in a file and
    the one deleted there are each alone and the deleted one's callers all
    call the new name, (a) judges the new one against the deleted one. A
    block that rests on such a pairing, or on lineage's similarity pairing,
    says so. The debt numbers keep lineage's view.
  - Fix: `complexity.blockNewAbove` below `complexity.hotspotCognitive`
    (after the files are laid over each other) is refused at load: it was
    accepted and not enforced, since (b) reads complexity debt, which starts
    at the hotspot threshold. `complexity.blockGrowth` of 0 is the default;
    a large value only leaves crossing the threshold to fire (a).

- **The tally is off by default.** `"tally": {"enabled": true}` in
  `.codeeval.json` or `--config` turns it on (not a relaxation; left out of
  the hash while off). Off, `analyze --tally` writes nothing and creates no
  folder, `codeeval vote` records nothing and exits 1 with one line saying
  how to turn it on, and the hooks do not mention voting; `codeeval votes`
  and the dashboard still read what the files hold and say the tally is
  off. `vote` and `votes` take `--config`, `--no-repo-config` and
  `--config-rev` and read `.codeeval.json` at `HEAD` by default; `analyze`
  goes by the configuration the run uses, so for the hooks the default
  branch's. `codeeval vote --enabled` exits 0 when it is on, 1 when off, 4
  when the repository's configuration is not valid; the hooks ask it, with
  their configuration revision, only while they have not mentioned voting.

- **Dashboard: the current model, and a Checks view.** The page no longer
  shows the removed 0–100 score, cyclomatic complexity or nesting: debt is
  in its five components (complexity, which is cognitive complexity above
  the hotspot threshold, parameters, length, duplication, architecture),
  hotspots and item tables use cognitive complexity, a function's detail
  says what each component charges it, and About explains each from the
  configured thresholds and weights. `internal/dashboard/legacy.go`, which
  translated the API into the old shapes, is gone; the API serves the
  model as it is (`debt` with all components, `thresholds` and `weights`
  as configured, callables with `params` and debt by component) and no
  `score` or `decisionPoints`. A new **Checks** view (`/api/checks`) shows
  the `codeeval votes` tally with reasons on expand and the suggestions.
  The page's build is regenerated and committed.

- **The hooks mention voting, once.** The first block or judgement
  hand-over of a session (Claude Code) or execution (Legato) adds one
  paragraph: `codeeval vote <check> up|down --reason "..."` records whether
  a check was useful, changes nothing by itself, and the owner reads the
  tally. The paragraph counts toward the existing size limits.

- **`codeeval votes [--since DATE] [--format md|json]`.** Per check that
  was raised or voted on, sorted by raised then name: items raised, fixed,
  kept, suppressed, up and down votes, distinct voting sessions and the two
  most recent reasons, then suggestions for a person, never applied: `off`
  for a check raised 10+ times and never fixed, or down-voted from 3+
  sessions with no up votes; `gate` for an advisory-by-default rule raised
  5+ times and fixed every time (thresholds are named constants, shown in
  the output). Deterministic for a given pair of files; JSON
  `codeeval.votes/v1`.
  - Fix: `--since` is compared at full precision (a vote at 10:00:00 is
    before `10:00:00.500Z`) and reported as given.

- **Outcome tally: `analyze --tally SESSION`.** In change mode (`--checks
  all` or `quick`) it appends one line per run to `codeeval/raised.jsonl`
  in the common git directory: session, time, base, what the check raised
  (debt factors as `debt/<component>`, defect findings, judgement items, by
  keys without line numbers, before `--top`) and what it suppressed. Both
  hooks pass it with their session id. Per session, an item still raised by
  the last run is *kept*, one that went away under the same base *fixed*,
  one a later run suppressed *suppressed*; one that went away as the base
  moved on counts as kept. Without the option nothing is written and every
  output is unchanged. No check reads the file.
  - Fix: the run is recorded after the report is written and the exit code
    decided, and the tally files are opened only as regular files (lstat,
    then `O_NOFOLLOW|O_NONBLOCK`), by writers and readers: a FIFO left at
    `raised.jsonl` made `analyze --tally` hang with no output.
  - Fix: an item is *fixed* only when a later run of the session, with the
    same base and configuration, evaluated its check over its file and in
    its language; one that went away otherwise is *not rechecked* (a quick
    run after an all run, another `--path`, a rule turned off) and counts
    for no suggestion. Run records are version 2: they add `checks`,
    `scope`, `config`, `skipped` and each item's `file` and `lang`;
    version 1 lines are read as runs that evaluated everything.

- **`codeeval vote <check> up|down --reason "..." [--finding REF]`.** Agents
  and people record whether a check was useful. One JSON line per vote
  (check, vote, reason, finding, HEAD, UTC time, session, model, harness)
  is appended in a single write to `codeeval/votes.jsonl` in the common git
  directory, shared by every worktree. The name is checked as configuration
  names are (nearest names suggested; categories refused), the reason is
  required and bounded. A writing command, like `hook install`; no check
  reads what it writes.

- **The hooks read `.codeeval.json` from the default branch, and block on
  an invalid one.** `--config-rev REV` (every command that reads the
  repository's file) reads it from `REV` instead of the evaluated revision;
  reports say so (`config.revision`; "**Configuration revision:**") and
  compare the target's file with that revision's. Both hooks pass the
  merge-base with the default branch (without one: the Claude Code
  session's start, Legato's seed), never a base that moves with the
  agent's commits, so a relaxation an agent commits no longer applies from
  its next turn. An invalid repository file is now exit 4 (an invalid
  `--config` file stays exit 1), and both hooks block every stop on it,
  outside the block budget, with one line naming the file, its commit and
  the error: committing a broken file no longer switches the hooks off.
  - Fix: the Legato hook, without a default branch or a seed, read the
    file at each stop's base, which is then `HEAD`: a relaxation committed
    during the execution applied from the next stop. It now reads it at
    the first stop's base, kept as `config-base` in its state folder.
  - Fix: the Claude Code hook's retry right after a block
    (`stop_hook_active`) passed without a check, so a block on an invalid
    configuration lasted one stop. The retry still skips the check, but
    validates the configuration (`codeeval vote --enabled`, exit 4) and
    blocks when it is not valid.

- **Named checks with levels, and a configuration file in the repository.**
  Every check that produces a finding, a question or debt has a name:
  defect rules (and their categories), `judgement/<detector>` and
  `debt/<component>`. A `"rules"` map sets levels: defect rules `off`,
  `advisory` or `gate` (promote or demote), judgement detectors `off` or
  `advisory` (never `gate`), debt components `off` or `on` (off is not
  measured, so it is in no total, delta, factor or action). A name beats its
  category; `defects.disable` and `judgement.disable` still work; unknown
  names are an error that names the nearest ones. `codeeval rules` lists
  each name with its default and effective level and what set it.
  **Design change:** configuration can now come from the evaluated
  repository: `.codeeval.json` at its root, read through Git (`ls-tree`,
  `cat-file`) from the revision under evaluation, which for a change is the
  base, so a change cannot relax the check that judges it. A `--config`
  file is laid over it; `--no-repo-config` leaves it out. An invalid file
  fails the command rather than falling back to the defaults. Reports name
  the configuration used (`config`) and say when a change edits
  `.codeeval.json` (the edit takes effect once merged).
  `guardrails/relaxed-analysis-config` reports what the file relaxes
  against the defaults (checks off or lowered, thresholds that report
  less, exclusions, accepted judgement patterns, an invalid file), keyed by
  setting and value, in the quick tier too. Without a `.codeeval.json` or
  `--config`, results, levels, the configuration hash and reports are
  unchanged (1,100 command outputs over the fixtures compared byte for
  byte with the previous build). `configVersion` stays 1; a config file
  with trailing content after its JSON value is now refused.
  - Fix: a level set to the rule's own default now applies too: an
    explicit `"lost-errors/empty-handler": "gate"` keeps a finding the
    implementation lowers to advisory (a comment-only handler) a gate.
  - Fix: a stray closing brace or bracket after the JSON value
    (`{"rules": {...}}}`) is now refused like any other trailing content.
  - Fix: the configuration hash covers the levels files laid over each
    other give: a rule one file disables and another gates by name no
    longer hashes the same as the reverse. A single file, and any layers
    whose levels the merged fields already say, hash as before.
  - Fix: `null` for `rules`, `defects.disable` or `judgement.disable` is
    refused. It cleared the merged field but left a lower file's levels in
    force, so `rules`, `defects` and the hash disagreed.
  - Fix: `relaxed-analysis-config` reads effective levels. A category set
    off whose every rule is kept at its default by name (`"incomplete":
    "off", "incomplete/stub-body": "advisory"`) relaxes nothing; one that
    still decides some of its rules names those.
  - Fix: a relaxation finding cites the setting's own line, found by its
    JSON path (`judgement.movedCode.minTokens` is no longer reported at
    `duplication.minTokens`), and a change's `.codeeval.json` is checked
    against the 64 KiB limit before it is decoded.

- **Speculative generality** (judgement, change mode, never fails), Go and
  TypeScript: `unused-parameter` (a new private function whose body never
  reads a parameter), `constant-argument` (every call, two or more, passes
  the same literal for a parameter), `unused-option` (an optional,
  defaulted or variadic parameter no call passes) and
  `single-implementation` (a new Go interface one type implements, or a TS
  abstract class one class extends). Calls of a new function can only be in
  code the change touched, so their arguments come from trees judgement
  already loads; an item is asked only when every use of the name is such
  a call, so a same-named function, a use as a value or a call from a test
  hides it. Over this repository's 69 first-parent commits they ask 4
  questions, all fair (two were this branch's own unused parameters, now
  fixed); a one-call `constant-argument` was dropped after review.

- **`defensive/needless-check`** (advisory, file-local, new category
  `defensive`), Go and TypeScript: a nil/null check that an earlier
  statement of the same block already settles, because the name was just
  bound to a value that cannot be nil, an earlier early-exit guard excluded
  it, or an earlier statement dereferenced it unconditionally. Purely
  syntactic and name-based within one block; loops, closures, address-of
  and reassignment cancel it. "Do this first" lists it after stubs, as
  "Remove the check". No hits in this repository's history. C# is a
  recorded gap.

- **`lost-errors/log-and-continue`** (advisory, file-local): an error
  handler that only logs, so execution continues as if the operation
  succeeded (Go `if err != nil { log.Printf(...) }` with more after it; a TS
  `catch` or a used/awaited `.catch(cb)`; a C# catch), or logs and returns a
  constant (Go: a nil error). It requires a logging call, so it never
  reports the same handler as `error-to-success`. A handler that is the last
  statement of its function, assigns, calls anything but a logger, rethrows,
  returns the error or exits is not reported. "Do this first" lists it right
  after dead code, as "Handle or return the error". No hits in this
  repository's history; the one near candidate exits with `os.Exit(1)`.

- **`incomplete/stub-body`** (advisory, file-local): a production callable
  whose whole body is a not-implemented marker (Go `panic("not
  implemented")` or a returned `errors.New`/`fmt.Errorf` saying so; TS
  `throw new Error("not implemented")`; C# `NotImplementedException`) or
  only a TODO/FIXME comment. "Do this first" lists it right after dead code,
  as "Implement or remove". No hits in this repository's history.

- **Comment rules** (category `comments`, advisory, file-local so the quick
  tier runs them), in Go, TypeScript and C#:
  `comments/change-narration` reports a comment that narrates the edit
  ("now uses", "changed to", "as requested", "refactored", "NEW:") or defers
  the work ("for now", "placeholder", "in a real implementation"), with each
  phrase anchored against its ordinary uses; `comments/restates-code`
  reports a one-line comment above a one-line statement that says nothing
  the statement does not (`// increment the counter` above `counter++`).
  "Do this first" lists them after dead code, as "Rewrite or delete the
  comment". On this repository's 65 first-parent commits, the dashboard
  source included, they find one distinct comment (true).

- **Cognitive complexity judges complexity everywhere.** The Go,
  TypeScript and C# adapters measure cognitive complexity (SonarSource's
  definition: breaks in linear flow, weighted by nesting; a flat switch is 1,
  a function has no base cost). v2 debt, hotspots, gates, explain and check
  factors and remediation, the graph, v1's complexity analyzer and the Claude
  Code skill use it. A hotspot is a callable above
  `complexity.hotspotCognitive` (default 15), and owes the excess as debt.
  The separate nesting debt is gone (cognitive complexity charges nesting);
  `hotspotCyclomatic` and `hotspotNesting` are no longer accepted.
  Cyclomatic complexity, decision points and max nesting are still
  measured and reported, and judge nothing. The changed-callables ledger and
  the existing-callable gate (`no_complexity_growth_in_existing_callables`)
  count cognitive complexity; v1's `significantDegradeAt` default is 15
  (cognitive points). Debt numbers are not comparable with earlier reports.
- **"Do this first" is capped** at `--actions` items (default 8, both hooks
  pass 8), with one line for the rest by kind and range (*22 more: 22
  functions above cognitive complexity 15 (19 to 56). Full list below.*).
  The extraction guidance is stated once after the list instead of on every
  Simplify line. JSON, the detailed sections, totals, fingerprints and
  pass/fail are unchanged; each action now carries `value` and `limit`.
- **Invariant tests** of the debt model on a new `invariants` fixture: rename,
  move, comments and blank lines, padding and accepting a judgement item
  leave debt unchanged; consolidating clones (−2.1) and extracting a narrow
  subroutine from a hotspot (−8) lower it; threading eight locals through a
  helper raises it (+8), and splits through 5- and 6-parameter helpers are
  pinned (−7, −4).
- **"Do this first"** opens `check` and `analyze` (change mode), and so what
  a blocked agent reads from either hook: one concrete action per item,
  ordered by what it is worth: reuse (*X copies Y at path; call it*), then
  dead code the change left to delete, then complexity, parameters, length
  and dependencies, with the bar for extraction stated once. JSON:
  `actions`. The hooks point at it; their size limits and failure
  fingerprints are unchanged. The default debt budget stays 10: on this
  repository's history, small commits rise by at most 10 points under the
  new measure, and about a fifth of commits rise by more (23%, against 21%
  under the cyclomatic measure).
- **The 0–100 score is gone** from `score`, `explain`, `check`, `analyze`,
  `graph` and `attribution` (JSON and Markdown), with its half-point weight:
  it could be raised by adding simple code. Debt, its components and debt per
  kLOC remain. The dashboard page, which could not be rebuilt offline, still
  shows a score computed for it alone (see README, "Dashboard").
- **Parameter and length debt**, companions to complexity: a callable owes
  the square of its parameters above `complexity.maxParameters` (default 4,
  the receiver not counted: 5 owe 1, 6 owe 4, 7 owe 9, 8 owe 16), so a
  helper threading 8 or more of its caller's values costs more than the 15
  points a split can save, and 1 point per 10 lines above `complexity.maxLines`
  (default 80), each a factor of its own (`parameters`, `length`) with
  remediation. A split that threads many locals through a helper trades
  complexity debt for parameter debt; a subroutine with a narrow interface
  lowers debt. Bundling parameters into a struct evades the count. The
  adapters count parameters (`metrics.params`).
- **The Legato hook declares its binary in `requires.paths`** (CE-8) instead
  of naming a Legato resource, so it is on without one. It needs a Legato
  with `requires.paths` (LEG-730): **upgrade Legato first**, since an older
  one lists the hook as invalid. `hook install --tool legato` writes the
  install's own path, and links a release only when
  `~/.local/share/codeeval/current` leads to it; elsewhere it writes files.
- **Commits merged in from the default branch are not the agent's** (CE-9):
  the Legato hook and the Claude Code Stop hook measure from the later of
  their own base and the merge-base with the default branch (`origin/HEAD`,
  else `main` or `master`). Merging main in used to charge its debt to the
  agent. The report names the base and why. The Claude Code hook also drops a
  base that a rebase or amend took out of `HEAD`'s history.
- **Divergent clone edits** (judgement `divergent-clone`): `check` and
  `analyze` ask about a callable the change edited while its structural
  copies in the base were left as they were ("the same code exists at X:
  does this change apply there too?"), in Go and TypeScript. When part of a
  fall in duplication debt is such copies, the report says so, beside the
  relocated-debt note. Neither changes a number or a verdict.
- **Guardrail rules** (category `guardrails`, advisory): where analysis is
  switched off, so change mode shows what a change newly bypassed.
  `guardrails/suppression-directive` reads `//nolint`, ESLint and `@ts-`
  comments and C# `#pragma warning disable`, each with its scope, rules and
  reason; `guardrails/relaxed-analysis-config` reads `.golangci.yml`
  `linters.disable`, strict-family `tsconfig` options set to false and ESLint
  rules set to off. C# config is a recorded gap. A `codeeval-ignore` comment
  now also works in config files that allow comments.
- **Change islands** (judgement `change-island`): `check` and `analyze` ask
  where new code is wired in when a group of new functions and types refers
  to each other but nothing that existed before the change refers to any of
  them. Entry points, library surface and new methods of existing types are
  wired by definition. References are matched by name, so an island can be
  missed but not made up; the item says so.
- **`config/undeclared-key`** (advisory): production code that reads an
  environment variable by its literal name (Go, TypeScript and C#) missing
  from the declaration files named in the new `configKeys.declarations`
  config section (dotenv files such as `.env.example`). Without a
  declaration file the rule is reported as unavailable, a new coverage
  status, never as passed; in a change where it is unavailable on one side
  only, its findings are not compared. The section is left out of the config hash when
  empty.

## 0.9.3-poc

- **Requires judgement** (CE-7): `check` and `analyze` list new code that may
  only lower a score (thin wrappers, unrelated tuples, literal-check loops,
  moved code), in Go and TypeScript, each with the question to answer. Items
  never fail a check and add no debt. Configured under `judgement`. See
  README, "Requires judgement".
- **Relocated debt:** the report says when at least half of a debt drop is code
  that only moved ("debt down 40, of which ~30 is relocated code").
- **Hooks:** a stop that passes hands each new item to the agent once, as
  `additionalContext`, without blocking; a stop that blocks lists them too.
  Legato does not forward a stop's context yet.

## 0.9.2-poc

- **`codeeval hook install|uninstall --tool legato`** (CE-2): a Legato managed
  hook that runs the quick check on every agent Legato starts, when it ends
  its turn. It links the installed release's `legato-hook/` folder, or writes
  the files (`--copy`, or outside a release). The base is Legato's seed, or
  the merge-base with the default branch once a rebase or reset has dropped
  that commit from `HEAD`'s history. See README, "Legato managed hook".
- **`scripts/release.sh`** builds a release folder, `legato-hook/` included.

## 0.9.1-poc

Fixes from the hooks' first use in Legato (CE-4) and per-session hook state
(CE-3).
- **Renames keep their debt.** `check` (and `analyze`) compare a callable
  with the one it came from, matched by structural similarity of the bodies,
  when it is renamed, moved, or its body moves to a new name while the old
  name becomes a wrapper. Only what the change added counts, reported as
  *worsened*. Before, the Legato case (`verifyPaneCommand` becoming
  `verifyPane` plus one condition) showed the whole callable as introduced
  and the old one as removed. scoring/v1 is unchanged.
- **`--debt-budget N`** on `check` and `analyze`: a change may add up to N
  debt points before `net-debt` or `new-debt` fails. The default is 0.
- **Stop hook:**
  - blocks only on a rise of more than `CODEEVAL_DEBT_BUDGET` points
    (default 10);
  - keeps its state per Claude session in `.git/codeeval/<session_id>/`, so
    another session in the same checkout no longer resets its base, block
    budget or background check (CE-3);
  - moves the session's base to `HEAD` at each stop that does not block, so
    a long session is checked per turn, not from where it started;
  - does not block once the branch's pull request is approved; it tells the
    user instead (`CODEEVAL_HOOK_WHEN_APPROVED=block` to keep blocking).
- **SessionStart** prints the quick check, with the hook's settings, for the
  agent to run before it pushes or opens a pull request.

## 0.9.0-poc

- **Dashboard rebuilt in Vite + React + TypeScript** (`codeeval serve`), to
  the approved design (CE-1). The hand-written `web/index.html` is replaced
  by an app in `internal/dashboard/web`; its build (`dist`) is committed and
  embedded, so `go build` still needs no Node and the binary stays
  self-contained. The JSON API is unchanged.
  - Four views instead of one long page: **Overview** (what to look at
    first: totals, *Fix first*, debt by component, trend, what changed),
    **Modules** (the structure treemap you drill into, beside the folder
    report, plus a virtualised table of every item and a per-file rollup),
    **Changes** (history strip, window, stepper, per-commit debt change,
    metrics by commit, provenance groups) and **Graph** (Dependencies and
    Network).
  - The commit is chosen once in the header (searchable) and kept in the
    URL, so views can be linked; the server answers the page's routes.
  - Off-the-shelf charts and graphs: Apache ECharts and Sigma.js
    (WebGL, on graphology), instead of hand-drawn SVG and canvas.
  - Light and dark themes (system or toggle); fonts are bundled.
  - `task web:install|web:dev|web:check|web:build|web:verify`, and a CI
    workflow (Go vet and tests; page type check, lint, tests, and a check
    that the committed build matches the sources).

## 0.8.5-poc

- **Tiered Stop hook.** The analyze Stop hook no longer runs the full
  analysis at every stop (about 72 s on Legato's 4,561 files):
  - *Quick, every stop:* v2 debt and the single-file defect rules on the
    changed files, about 1 s on Legato.
  - *Broad, in the background:* cross-file defect rules and
    near-duplication, about 22 s on Legato. It is reported at the next
    stop, labelled with the time of the tree it checked.
  - `CODEEVAL_STOP_CHECKS=quick|all` selects one tier or the old behaviour.
    A new session stops a leftover background run.
- **`analyze --checks quick|broad|all`** (change mode). Rules report the
  skipped tier as `deferred` in coverage. Quick plus broad equals all: this
  is tested on the fixtures and checked on Legato.
- **Faster change checks.** `analyze` and `defects` share one content cache
  between the base and target runs, so an unchanged file is checked once:
  `defects` on a Legato commit drops from 59 s to 30 s, with identical
  output.
- **Fix: near-duplication was nondeterministic.** Each callable keeps its
  best few near-miss partners, and ties were broken by map order, so
  repeated runs of the same change reported 97, 79 and 50 "introduced"
  pairs on Legato (the real number was 0). Ties now break on size, key and
  position. This also affects `serve --near-duplication` and `analyze`
  history.

## 0.8.4-poc

- **Dashboard folder reports:** clicking a folder in the Structure view
  opens a drawer with that folder's `codeeval explain --path` analysis:
  - totals, density against the repository, score and hotspots;
  - debt by component and by subfolder (subfolders are clickable);
  - every factor ranked into severity bands, with collapsed metrics,
    related code and remediation;
  - the folder's defect findings, grouped by rule.
  New endpoints: `GET /api/explain` and `GET /api/defects` (`cached=1`
  answers 204 when the commit has not been checked).
- **Defects on demand:** `serve` no longer runs defect rules or
  near-duplication for every commit by default (`--defects` and
  `--near-duplication` turn them back on). The commit panel and folder
  reports offer a one-commit check instead; its result is kept (last 16
  commits) and shared by every folder report of that commit.

## 0.8.3-poc

- **Dashboard Dependencies view** (alongside Structure and Network):
  - Imports aggregate to project or package groups (`.csproj`,
    `package.json`, `go.mod`, else the top folder), with arrow thickness by
    import count.
  - Layout is layered on the condensation of the strongly connected
    components, so users sit above what they use. Cycle members share a row
    with red edges.
  - Barycentre ordering reduces crossings, and wide layers wrap onto extra
    rows.
  - Clicking a group gives its uses and used-by lists with counts and
    sample import sites; double-click or *Expand* opens a group into
    subfolders.
  - On autopilot the top level is 74 groups in 5 layers with no cycles
    (`Agx.Core` at the bottom). On Legato, expanding `internal` and `web`
    shows `cmd` → `server`/`cli`/`tui` → `service` → `engine` → `leaf`,
    beside the `web/src` cycle.
- **Graph data** (`codeeval graph --json`, `/api/graph`): imports carry
  `count` and up to 3 sample `sites`; `roots` lists manifest directories.

## 0.8.2-poc

- **Dashboard structure view**, now the default graph: a squarified
  treemap of the directory tree.
  - Modules sit inside their folders. Single-child chains collapse, and
    one-module folders become the tile.
  - Area is lines or debt (*Size by*); colour is debt density.
  - Modules in an import cycle get a red corner marker instead of a mesh of
    arrows. On a 1,483-module repository the old view drew 1,705 cycle
    arrows.
  - A hovered or selected module shows its imports and importers.
  - The force layout stays as the "Network" view, which leaves out modules
    with no debt and under 150 lines.

## 0.8.1-poc

- **C# dependency graph fix.** The 0.8.0 graph linked a `using N` to every
  directory declaring namespace `N`. On a real repository this produced an
  impossible cycle across two projects, because one project declared
  namespaces named after the other. It also turned unused usings into
  edges. A `using` now links only to the following:
  - directories of `N` that declare a type the file references (`[Foo]`
    matches `FooAttribute`);
  - failing that, directories declaring an extension method (first parameter
    `this`) the file calls by name.

  Edges are also limited to the project itself and to projects it
  references (`.csproj` `ProjectReference`, transitively).

  On the same repository: cross-project cycles went from 1 to 0, directories
  in cycles from 142 to 128, and edges from 5,293 to 4,438. The 20 cycles
  that remain each lie within one project, and the sample checked against
  source is real. C# graphs, and the v2 architecture debt from them, differ
  from 0.8.0.

## 0.8.0-poc

- **C# adapter** (`internal/lang/csharp`, tree-sitter-c-sharp v0.23.5, the
  only new dependency):
  - Symbols: types (nested as Outer.Inner) and callables (methods,
    constructors, destructors, operators, properties and indexers with
    bodies).
  - Complexity: if, loops, switch sections, switch-expression arms (not `_`),
    catch, ternary, `&&`, `||` and `??`. Lambdas and local functions count
    toward their member.
  - Fingerprints and name-based references.
  - A directory graph from `using` directives resolved to the directories
    that declare each namespace. Namespaces not declared in the repository
    are external.
  - Limits, stated in reports: no type resolution; implicit
    enclosing-namespace access and fully qualified names are not followed;
    `.csproj` is not read; top-level statements are not measured.
  - On a 5,221-file C# repository, all but 40 files parse (34 of the 40 are
    generated with `#if` branches), and C# plus TypeScript now cover 98% of
    its source bytes.
- **C# defect rules** (`internal/rules/csharp`): 8 of 13.
  - Implemented: unused variable, unreachable code, unused private method
    (name-based across the repository, for partial classes), empty catch,
    catch returning a constant, tautological xUnit/NUnit/MSTest/
    FluentAssertions assertions, un-awaited async assertions, and
    architecture rules through the graph.
  - Recorded gaps, with reasons: unused usings, unused public API, and the
    three dependency rules.
  - The defects fixture has C# in its clean base and bad variant.
- Reports on repositories with C# are not comparable to 0.7 reports, which
  counted C# as unsupported coverage.
- **`codeeval hook install|uninstall --tool claude-code`:**
  - Installs the analyze Stop hook and session-base hook (embedded in the
    binary) into the git repository you run it from, and registers them in
    `.claude/settings.json`.
  - Keeps other settings, hooks and key order, and refuses invalid JSON.
  - Idempotent.
  - `--bin`, `--config`, `--dry-run`.

## 0.7.0-poc

- **Provenance standard fields are now model and harness:**
  - Trailers and notes use `Agent-Model:` and `Agent-Harness:`, and any other
    `Agent-<Key>:` stays free-form. A bare `Agent:` line (0.4–0.6) is still
    read as the model.
  - Records and JSON use `model` in place of `agent`. This changes
    `codeeval.attribution/v1` and the dashboard API.
  - `attribution` and the dashboard group by model and harness by default.
    `agent` is still accepted as an alias of `model` in `--group-by`.
  - The hooks read `AGENT_MODEL`, with `AGENT_ID` still accepted.
- **`Taskfile.yml`:** build, install, link, test (plus short, race and cover
  variants), vet, fmt, check, run, serve, analyze and fixtures:reports. It
  uses the offline pinned environment and `CGO_ENABLED=1`, because the
  Tree-sitter grammars are C.
- **Incremental defect rules** (`internal/memo`, `rules.Options.Cache`,
  `Impl.FileLocal`, `Registry.Prepare`):
  - Files load lazily, and their syntax trees are freed after the file's
    checks.
  - Single-file rules run file by file, with findings cached by content
    (blob id).
  - Cross-file rules read cached per-file facts (identifiers, declarations,
    imports) instead of syntax trees.
  - Clone extraction is cached by content the same way
    (`clones.AnalyzeCached`).
  - Results are byte-identical: the golden outputs and Legato defect reports
    match. On Legato, one run's peak memory went from 909 MB to 224 MB.
  - Across commits, `serve`'s detail phase went from about 36 s to about 5 s
    per commit after the first.
- **Dashboard in two phases:** charts and graphs first (v2 metrics, about
  0.4 s per commit), then defects and near-duplication. The detail phase
  does not hold the evaluator lock, so graph requests no longer wait on it.
- **Dashboard measured window:**
  - The whole first-parent history is listed from a few batched git calls,
    and only a window is measured: `--last 50` by default, or
    `--since`/`--until`.
  - On the page, a history strip shows every commit; dragging across it
    or using the last-N or date controls moves the window
    (`POST /api/window`, same-origin JSON only).
  - Charts, the stepper and the group table cover the window, and measured
    commits stay cached.
  - Graphs no longer prefetch neighbours except while playing.
  - `--base` lists the base commit as the first point.
- **`codeeval serve` defaults:**
  - `codeeval serve` (or `codeeval serve PATH`) shows the whole first-parent
    history of the checkout's HEAD. `--max` (now default 0 = all),
    `--target` and `--base` narrow it.
  - Metrics are computed newest-first.
  - Step changes are filled in when the parent is measured (`stepDone`).
- **Dashboard graph:**
  - It fills its card.
  - A "How to read this graph" section explains nodes, sizes, colours, lines,
    rings and the debt formula, using the configured thresholds.
  - Colour scales are explicit and fixed.
  - Clicking a node shows its detail (module debt by component; for a
    function, where its points come from and its clone partners).
  - A clickable list shows the biggest changes in each commit.
  - Functions are matched across commits by file and name, not line.
- **Provenance parsing:** message lines are read only from trailer-style
  paragraphs, in which every line is `Key: value`. Before, a prose line
  that wrapped to start with `Agent:` was parsed as the model; this
  happened in this repository's commit 18c442e.

## 0.6.0-poc

- **`codeeval serve`** (`internal/dashboard`): a local, read-only web
  dashboard of quality over the first-parent history.
  - Per-commit charts: v2 debt by component, score, debt/kLOC, hotspots,
    defects, near-duplication.
  - A commit stepper with the module graph changing in place: stable
    positions, rings for debt up, down and new.
  - Commit details with provenance and deltas.
  - A table of step changes grouped by agent, harness or any provenance
    metadata.
  - Loopback addresses only; a self-contained page with a strict CSP; metrics
    are computed in the background.
- **Provenance:** inferred co-author agent names are ID-styled
  ("Claude Opus 5.5" → `claude-opus-5-5`), so they group with declared IDs.

## 0.5.0-poc

- **Escape hatches for the Stop hook and the rules:**
  - `codeeval-ignore <rule>[, …]: <reason>` comments suppress defect findings
    on the same or the next line. Suppressed findings are listed in reports
    and never counted.
  - `analyze` reports a `failureFingerprint`.
  - The analyze Stop hook never blocks twice on the same fingerprint in a
    session, has a block budget (`CODEEVAL_HOOK_MAX_BLOCKS`, default 3) and
    can be switched off (`CODEEVAL_HOOK=off`).

- **`--working-tree` reads untracked files by default:** files Git does not
  ignore are read, each up to 8 MB, and appear as added files in the change
  set. `--untracked=false` restores the earlier tracked-only behaviour.
  Ignored files are never read. This applies to `evaluate`, `check`,
  `defects` and `analyze`, so their working-tree results differ from 0.4.0.
  Commit-to-commit results are unchanged.
- **Refactors guided by `codeeval analyze` on this repository.** Golden
  outputs of every command on all fixtures and on this repository are
  byte-identical before and after.
  - Shared CLI plumbing (`cmd/codeeval/cli.go`): v2 debt −124.
  - Shared Tree-sitter helpers for both adapters
    (`internal/lang/sitterutil`): −18.
- **Dogfooding:**
  - an analyze Stop hook;
  - a session-base SessionStart hook;
  - provenance written as git notes (`integrations/git/post-commit`).

## 0.4.0-poc

- **`codeeval analyze`** (schema `codeeval.analysis/v1`): one report holding
  the v2 debt factors (explain, or check in change mode) and the defect
  findings, with a summary and a per-file table ranked by gate defects, then
  debt, then advisory defects. Debt and defects are not summed into a score.
  `--debt-fail-on` (change mode) and `--defects-fail-on` control exit 3.
- **Near-miss and fragment duplication** (`internal/clones`, `clones/v1`,
  unscored), reported by `analyze`:
  - near misses are found with MinHash/LSH candidates, then verified exactly
    with LCS similarity on abstracted tokens;
  - fragments are shared runs of ≥ 50 abstracted tokens, with periodic
    repetition dropped;
  - in change mode only introduced pairs are listed.

  v2 duplication debt is unchanged.

- **Agent provenance:** `internal/provenance` reads it from commit-message
  lines (`Agent:` and `Agent-Harness:` are standard, `Agent-<Key>:` is
  arbitrary metadata), anywhere in the body except the subject, so it
  survives squash merges. Notes in `refs/notes/agent-provenance` fill in
  missing keys. Optionally (on by default), the agent is inferred from
  `Co-Authored-By` lines naming a known coding agent; that source is always
  labelled.
- **`codeeval attribution`** (schema `codeeval.attribution/v1`): for each
  first-parent step it reports the v2 debt delta, changed lines and
  decision points, and with `--defects` the defects introduced and resolved.
  Steps are grouped by `--group-by` provenance fields. Merge steps include
  the merged commits; a merge commit without provenance is ignored for
  grouping, and a step whose commits disagree is `(mixed)`. Observational
  only.
- **`integrations/git/commit-msg`:** a hook template that writes the
  trailers from `AGENT_ID`, `AGENT_HARNESS` and `AGENT_META_<KEY>`.

## 0.3.0-poc

- **`codeeval defects`** (`rules/v1`, schema `codeeval.defects/v1`): concrete
  defect findings for a revision, or the findings a change introduced and
  resolved. Findings are matched by line-independent keys. Exit 3 on
  introduced gate findings (`--fail-on gate|any|none`); also `--rule` and
  `--path`. There are 13 rules in five categories (dead code, lost errors,
  dependency integrity, architecture policy, test-oracle defects), and every
  rule is implemented for both Go and TypeScript. Findings are separate from
  v1 and v2 scoring, and that scoring is unchanged.
- **`codeeval rules`:** lists the rule × language matrix with
  per-implementation coverage notes.
- **Rule framework** (`internal/rules`): a rule is defined once in
  `catalog` and implemented per language (`rules/golang`,
  `rules/typescript`, or `rules/generic` for graph-only checks). Includes a
  `rulestest` harness and a contract test that every rule covers every
  language.
- **Adapters:** they implement `lang.SyntaxParser`. The TypeScript import
  resolution has moved into an exported `typescript.Resolver`, which the
  graph and the dependency rules share. Graph behaviour is unchanged.
- **Config:** architecture rules accept `only` allow-lists (enforced by
  `defects` only). A new `defects.disable` setting turns rules off. Neither
  changes existing configuration hashes. A rule now needs `from` plus `to`
  or `only`.
- **Fixtures:** `testdata/fixtures/defects`. Its base is clean, `bad` has
  every rule in both languages, and `clean` has the same features without
  defects.

## 0.2.0-poc

- **TypeScript adapter** (`.ts`, `.tsx`, `.mts`, `.cts`), built on
  tree-sitter-typescript v0.23.2 (the only new dependency).
  - Parsing: uses the TSX grammar, falling back to the TypeScript grammar.
  - Symbols: functions, classes and methods, interfaces, types and enums,
    and top-level arrow-function components and hooks.
  - Complexity: counts if, loops, case, catch, ternary, `&&`, `||` and
    `??`. Inline callbacks count toward the enclosing callable.
  - Graph: a directory-level import graph resolved through relative paths,
    tsconfig `paths` (aliases into node_modules are external) and workspace
    packages.
  - Fixtures: a paired TypeScript fixture scenario. The edge-case fixtures
    now use Kotlin as the unsupported language.
- **`codeeval score`** (experimental `scoring/v2`):
  - snapshot debt points (hotspot complexity and nesting excess,
    structural-clone redundant tokens, configured rule violations, cycle
    units) for the codebase, each module and each language;
  - a 0–100 size-normalised score, for comparison only;
  - deltas that telescope across first-parent steps;
  - the decision-point versus function-base-point split, and advisory gates.
- **`codeeval explain`:** a scoped factor report (module, application, path
  or glob). Each factor has a location, debt, share and rule-based
  remediation.
- **`codeeval check`:** a PR check listing factors introduced or worsened,
  with targets relative to the pre-change value. Fail modes are `new-debt`,
  `net-debt`, `gates` and `none`; exit 3 on failure. It also supports
  `--working-tree`.
- **`codeeval graph`:** an offline interactive force-graph view of v2 debt
  (POC).
- **Claude Code templates:** the `codeeval-complexity` skill and a Stop hook
  (`integrations/claude-code/`).
- Engine accessors for snapshot-level scorers. `scoring/v1` output is
  unchanged for Go-only repositories; repositories with TypeScript now get
  TypeScript coverage.

## 0.1.0-poc

- Go adapter, a SQLite index, and the v1 analyzers (duplication,
  complexity, dependencies, scope, obsolete, correctness = not assessed)
  with `scoring/v1` −2…+2 per analyzer and no overall score.
- `evaluate` and `history` commands, paired fixtures, end-to-end CLI tests,
  and the Legato evaluation. The frozen build `5e0c679` is the provenance for
  the Legato v1 reports and fix-batch measurements.
