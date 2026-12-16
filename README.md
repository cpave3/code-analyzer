# CodeEval

A local, read-only Go CLI that measures code quality **in the context of the
repository**: duplication against existing code, cognitive complexity,
dependency structure and rules, scope, and code left obsolete. It judges a
change (or a snapshot) itself, not what an agent or workflow says about it.
See [PRD.md](PRD.md) for the product brief, [TECH.md](TECH.md) for design and
trade-offs, and [CHANGELOG.md](CHANGELOG.md) for what changed in each version.

It measures structure. It never runs the evaluated code and makes no claim
about correctness or design quality.

## Commands at a glance

| Command | What it answers | Scoring |
|---|---|---|
| `codeeval score --rev R` | Absolute debt (and debt per kLOC) for a codebase, each module and each language | `scoring/v2-experimental` |
| `codeeval score --base A --target B [--steps]` | Debt ledger for a change, where per-commit steps sum exactly to the net | v2 |
| `codeeval explain --rev R --path P` | Which items make up a scope's debt, where they are, how much each contributes, and how to fix them | v2 |
| `codeeval check --base A --target B\|--working-tree` | PR check: items a change introduced or worsened, questions about its shape (`judgement/*`), and as information its exported API and dependency changes, test churn and what it could not measure. Exit 3 on failure | v2 |
| `codeeval graph --rev R --output g.html` | Interactive offline debt graph | v2 |
| `codeeval map --base A --target B` or `--rev R`, `--output map.html --json map.json` | Change map (spike): areas → projects → files → symbols, collapsed by default, with bundled edges, runtime wiring, clusters, folds and ≈ unchanged callers, and Vim keys ([Change map](#change-map-spike)) | `codeeval.map/v1` (no score) |
| `codeeval defects --rev R` or `--base A --target B\|--working-tree` | Concrete defects (dead code, lost errors, dependency integrity, architecture policy, test-oracle defects, undeclared configuration keys) and analysis bypasses (guardrails), or those a change introduced. Exit 3 on introduced gate findings | `rules/v1` (no score) |
| `codeeval analyze --rev R` or `--base A --target B\|--working-tree [--checks quick\|broad]` | Combined view in one report: v2 debt factors, defect findings, and near-miss and fragment duplication. A per-file table ranks files by gate defects, then debt, then advisory defects, then near-duplicate pairs. No combined score. In change mode `--checks quick` runs only v2 debt and the single-file defect rules on the changed files (seconds, for hooks); `--checks broad` runs the cross-file rules and near-duplication, never failing on debt. Together they report exactly what the default `all` does | v2 + `rules/v1` + `clones/v1` |
| `codeeval serve [PATH] [--base A] [--target B] [--max N]` | Local web dashboard of the checkout's history (HEAD back to the root by default) on 127.0.0.1: per-commit debt by component, hotspots, defects and near-duplication charts; a commit stepper that shows the module graph change; provenance grouping (agent, harness, workflow); the check tally (`codeeval votes`) | v2 + `rules/v1` + `clones/v1` |
| `codeeval hook install --tool claude-code` | Install the analyze Stop hook and session-base hook into the project you run it from (`uninstall` removes them) | – |
| `codeeval hook install --tool legato` | Give the quick check to every agent Legato starts, as a [Legato managed hook](#legato-managed-hook) (`uninstall` removes it) | – |
| `codeeval plugin install --tool legato` | A CodeEval button on each Legato agent's view: the report on that agent's changes, run when you ask, as a [Legato plugin](#legato-plugin) (`uninstall` removes it) | v2 + `rules/v1` + `clones/v1` |
| `codeeval rules` | Every named check (defect rules, `judgement/*`, `debt/*`) with its default and effective level and what set it, then the defect rules and which languages implement each ([Configuring rules](#configuring-rules)) | – |
| `codeeval vote <check> up\|down --reason "..."` | Record whether a check was useful, for the owner to read ([Votes](#votes-was-a-check-useful)). Writes `codeeval/votes.jsonl` in the common git directory; changes no check | – |
| `codeeval votes [--since DATE] [--format md\|json]` | Per check: items raised, fixed, kept and suppressed, up and down votes, voting sessions, recent reasons; level changes to consider (never applied) | `codeeval.votes/v1` |
| `codeeval attribution --base A --target B --group-by model,harness,workflow [--defects]` | Per-step v2 debt deltas (and defects) grouped by commit provenance: which model, harness and workflow made each change | v2 (+ `rules/v1`) |
| `codeeval languages` / `version` | Adapters and their limits, version | – |

Languages: **Go**, **TypeScript**, **C#**, **Kotlin** and **Rust**
(Tree-sitter adapters; see [Languages](#languages)). Other languages are
counted as unsupported coverage, never scored as neutral. The Claude Code
skill and hooks are in
[integrations/claude-code/](integrations/claude-code/README.md). Worked
examples on a real repository are in [examples/legato/](examples/legato/).

**scoring/v1 is gone.** v1 was the original change-attributed −2…+2 model
(`evaluate`, `history`, six analyzers). It was folded into v2 and removed
after 0.9.3: what it measured that v2 did not is now in `check` (see the inventory
in [CHANGELOG.md](CHANGELOG.md)); the removed commands exit 2 naming their
replacement. The v1 reports in `examples/legato` and `examples/fixtures` are
historical records that can no longer be regenerated. v2 is an experimental,
uncalibrated debt model; its debt should not be optimised on its own. The
earlier 0–100 v2 score is gone: it could be raised by adding simple code.

## Install

Each [GitHub release](https://github.com/cpave3/code-analyzer/releases) has
an archive per platform (`linux_amd64`, `linux_arm64`, `darwin_arm64`) and a
`checksums.txt`. An archive holds one folder: the `codeeval` binary, the
Claude Code integration's README and skill, `legato-hook/` and
`legato-plugin/`. The binary needs `git` at run time.

Releases go in `~/.local/share/codeeval`, with a `current` link to the one in
use. The Legato hook and plugin require that path, so moving the link
upgrades them too:

```bash
v=1.0.0 p=linux_amd64
mkdir -p ~/.local/share/codeeval ~/.local/bin
cd ~/.local/share/codeeval
gh release download "v$v" -R cpave3/code-analyzer -p "codeeval_${v}_$p.tar.gz" -p checksums.txt
grep "codeeval_${v}_$p.tar.gz" checksums.txt | sha256sum -c    # macOS: shasum -a 256 -c
tar -xzf "codeeval_${v}_$p.tar.gz"
ln -sfn "codeeval_${v}_$p" current
ln -sfn ~/.local/share/codeeval/current/codeeval ~/.local/bin/codeeval
codeeval version
```

Then, if you use them: `codeeval hook install --tool claude-code` in a
project, `codeeval hook install --tool legato`, and `codeeval plugin install
--tool legato`.

## Build from source

Requires Go 1.26+, git and a C compiler (Tree-sitter uses cgo). Builds are
not fully static, because the Tree-sitter grammars are C.

With [Task](https://taskfile.dev) installed, `Taskfile.yml` sets the offline,
pinned environment below (and `CGO_ENABLED=1`) for every task:

```bash
task build      # bin/codeeval (the binary the dogfood Stop hook runs)
task install    # go install into $GOBIN / $GOPATH/bin
task link       # build, then symlink $GOBIN/codeeval -> bin/codeeval
task check      # build, gofmt check, vet, all tests
task serve      # build and open the dashboard for this checkout (task serve -- PATH --max 100)
task package -- 1.2.3   # a release archive for this platform in bin/dist
task --list     # everything else: test:short, test:race, test:cover, analyze …
```

Without Task, set the same environment:

```bash
export CGO_ENABLED=1 GOTOOLCHAIN=local GOPROXY=off GOFLAGS=-mod=readonly
go build -o bin/codeeval ./cmd/codeeval
go vet ./... && go test -count=1 ./...
```

`GOPROXY=off` needs the modules in the module cache; for a first build,
run `go mod download` once without it. `GOTOOLCHAIN=local` uses the Go on
`PATH` and never downloads another, and `-mod=readonly` leaves `go.mod` as it
is. The e2e tests call `go` themselves (to build the binary and to run
`go test` in fixture variants), so Go must be on `PATH`; the scripts in
`scripts/` need it there too.

A build from source reports its version as `dev+<commit>` (`.dirty` with
uncommitted changes); release builds report their release's version. The
version is `tool.version` in every report.

### Pinned, reproducible build

For a binary that another workflow pins by checksum, build from a clean,
detached clone with `-trimpath` (no local paths in the binary, and
`vcs.modified=false` in its build info). `W` is any scratch directory
outside the repository:

```bash
W=$(mktemp -d)
git -c core.hooksPath=/dev/null clone -q https://github.com/cpave3/code-analyzer "$W/src"
git -C "$W/src" checkout -q --detach <commit>
cd "$W/src" && env GOTOOLCHAIN=local GOPROXY=off GOFLAGS=-mod=readonly CGO_ENABLED=1 \
  go build -trimpath -o "$W/bin/codeeval" ./cmd/codeeval
sha256sum "$W/bin/codeeval"; go version -m "$W/bin/codeeval" | grep vcs
```

The checksum depends on the Go and C toolchains as well as the commit. The
Legato cleanup pilot pins the build of `6639e38` (go1.26.0, GCC 16.1.1,
linux/amd64):
sha256 `e2ed35adaa66e85664fabf9a1dd71cb9a60b93a69df5c3d5e62ec284fba90229`.
The Legato v1 reports used the frozen `scoring/v1` build of `5e0c679` (see
[examples/legato/EVIDENCE.md](examples/legato/EVIDENCE.md)). Don't rebuild a
pinned binary from a different commit under the same name.

## Usage

```bash
# Check a change (JSON + Markdown summary); debt and defects together with analyze
codeeval check --repo ../some-repo --base main --target HEAD \
  --output /tmp/check.json --summary /tmp/check.md
codeeval analyze --repo ../some-repo --base main --target HEAD

# Working-tree changes against a base: tracked files plus untracked files that
# are not ignored (--untracked=false reads tracked files only)
codeeval check --repo ../some-repo --base HEAD --working-tree

# Net change plus a ledger per first-parent commit or merge in a window
codeeval score --repo ../some-repo --base <sha> --target <sha> --steps \
  --config my-rules.json --output /tmp/steps.json --summary /tmp/steps.md

codeeval languages   # adapters, capabilities, limits, unsupported languages
codeeval rules       # every named check and its level
```

Flags: `--config FILE` (JSON, `configVersion: 1`), `--format md|json|none`
(stdout), `--cache-dir DIR` (SQLite index, default `$XDG_CACHE_HOME/codeeval`),
`--no-cache`. Output is deterministic.

### What it reads and writes

The evaluated repository is only read through Git plumbing (`ls-tree`,
`cat-file --batch`, `diff --name-status -z`). The tool never checks out,
resets, stashes, fetches, creates worktrees or runs the repository's code,
scripts or hooks. It also:

- runs git with `--no-optional-locks`, `core.fsmonitor=false`,
  `core.hooksPath=/dev/null` and `protocol.allow=never`, without inherited
  `GIT_*` environment variables;
- disables external diff and textconv drivers and computes line diffs in
  process;
- reads NUL-separated paths, so unusual filenames are handled verbatim;
- refuses `--output`, `--summary` or `--cache-dir` paths inside the evaluated
  repository;
- reads the repository's own configuration, `.codeeval.json`, only through
  `ls-tree` and `cat-file` from the revision under evaluation (a change's
  base, never its target or the working tree, or from `--config-rev`), as a
  regular file of at most 64 KiB, and treats it as data
  ([Configuring rules](#configuring-rules));
- treats repository content, including commit subjects, as data;
- in `--working-tree` mode, reads tracked files and untracked files that Git
  does not ignore (`.gitignore`, `.git/info/exclude`, `core.excludesFile`),
  each up to 8 MB. Ignored files are never read. `--untracked=false` limits
  it to tracked files. Contents are only parsed or searched and never
  copied into reports; paths of untracked files can appear as added files.

The e2e tests fingerprint refs, status, stash, worktrees and every file
(content and mtime) before and after each run.

That is evaluating. Writing is explicit, and says where:
`hook install` writes the hooks (in `.claude/` or Legato's folder). The
tally is **off by default**, and then no check writes anything to the
repository: `analyze --tally` (which the hooks pass) is a no-op and `vote`
refuses. A project turns it on with `"tally": {"enabled": true}` in its
configuration; then `vote` appends to `codeeval/votes.jsonl` and `analyze
--tally SESSION` to `codeeval/raised.jsonl`, both in the repository's
common git directory (`git rev-parse --git-common-dir`, inside `.git`,
never tracked). Nothing in either file is read by any check: they feed a
tally a person reads ([Votes](#votes-was-a-check-useful)).

## What it measures

| What | Where | Measures |
|---|---|---|
| Debt | `score`, `explain`, `check` (scoring/v2) | Cognitive complexity above the hotspot threshold, parameters, length, structural duplication, configured dependency rules and cycles, per callable, module, language and codebase; a change's ledger and the factors it introduced, worsened or reduced (below) |
| Defects | `defects` (rules/v1) | Dead code, lost errors, dependency integrity, architecture policy, test-oracle defects, undeclared configuration keys, guardrails; in change mode those a change introduced or resolved |
| Near duplication | `analyze` (clones/v1, unscored) | Near-miss and fragment clone pairs a change introduced, verified exactly |
| Questions | `check`, `analyze` (judgement/v1) | Shapes a reviewer asks about: thin wrappers, moved or split code, divergent clones, unused parameters and options, unrelated churn, code left unused, and more |
| Context | `check`, `analyze` | Exported API added, removed (with the files that used it, by name), renamed or re-signed; internal dependencies added or removed; test churn; changed files with syntax errors; unsupported languages, never neutral |

Unsupported is **not** neutral: a changed file in a language without an
adapter is counted as not measured, and a changed file with syntax errors is
named as not reliably measured. Removed code is cited at the base revision,
everything else at the target; each report pins both revisions. Findings
that are heuristics say so and carry a caveat. File classes (source, test,
testdata, generated, vendor, build, docs, excluded, other) decide what is
measured: debt is production source only.

## Experimental scoring/v2: debt and telescoping deltas

`codeeval score` runs the separately versioned scoring model
`scoring/v2-experimental` (scoring/v1, its change-attributed predecessor, was
removed after 0.9.3).

```bash
codeeval score --repo PATH --rev REV [--config FILE] [--output F.json] [--summary F.md]          # absolute snapshot
codeeval score --repo PATH --base REV --target REV [--steps] [--config FILE] ...                # delta (+ per first-parent step)
```

**Debt points** are measured on a single snapshot, for the codebase and for
each module (Go package):

| Component | Raw | Default weight |
|---|---|---|
| complexity | Σ max(0, cognitive − H): debt exactly when a callable is a hotspot (cognitive above H = 15) | 1 per point |
| parameters | Σ max(0, parameters − P)² per callable, P = 4, the receiver not counted | 1 per unit (5 parameters owe 1, 6 owe 4, 7 owe 9, 8 owe 16) |
| length | Σ max(0, lines − L), L = 80 | 1 per 10 lines |
| duplication | redundant tokens in structural clone groups (each member carries (n−1)/n of its tokens) | 1 per 20 tokens |
| architecture | configured-rule-violating edges, units inside dependency cycles | 10 per edge, 20 per unit |

Properties: module debts **sum** to codebase debt; deltas are after − before
of one snapshot function, so per-step deltas **telescope** to the net delta
(`--steps` checks this). **Debt per kLOC** is reported for comparing
modules or codebases of different sizes; it can be diluted by adding simple
code, so it is never a target. There is no 0–100 score any more: the one
earlier versions reported was a function of debt per kLOC and could be raised
the same way (shown on Legato in
[examples/legato/v2/V2-EVIDENCE.md](examples/legato/v2/V2-EVIDENCE.md)).
Debt is not diluted that way, but it is an uncalibrated, size-sensitive
structural proxy: deleting features or code, or reshaping syntax (for
example splitting functions below the thresholds), can lower it without
improving engineering. Use debt together with its components, the raw
measurements and evidence, and behaviour/test, coverage and scope checks.
Telescoping is mathematical consistency under a fixed model and config, not
empirical calibration.
Deltas also report the cognitive complexity of the changed callables
(modified, added, deleted, and net), debt per changed kLOC, per-module deltas,
and advisory gates (no new exact/structural duplicates, rule violations or
cycles; no complexity growth in existing callables; no hotspot-excess growth).

**Cognitive complexity** (SonarSource's definition) is what judges
complexity: +1 for each break in linear flow (if, else if, else, a switch or
select as a whole, each loop, catch, the ternary, goto and labelled
break/continue, each run of like boolean operators, direct recursion), plus
the nesting level for the structures that nest; closures raise the nesting
level, and early returns are free. It charges nesting, so there is no
separate nesting debt, and a function has no base cost, so extracting a real
subroutine moves only the complexity it takes and drops the nesting it was
under. Cyclomatic complexity, decision points and max nesting are still
measured and reported, and feed no debt, gate or hotspot.

**Parameter and length debt** are companions to complexity, so a careless
split trades one debt for another instead of earning credit: a helper that
needs many of its caller's locals owes parameter debt, and a long one length
debt. Every function gets the hotspot threshold free, so a split can save
up to 15 points of cognitive excess per helper; parameter debt is the
*square* of the excess over 4 so that a helper needing 8 or more of its
caller's values (16 or more) always costs more than a split can save, while
5 or 6 parameters stay cheap (1 and 4). In the invariants fixture, splitting
a cognitive-23 function's tail (excess 8) through a helper changes debt by
−8 with 4 parameters, −7 with 5, **−4 with 6** (a split through a
6-parameter helper still lowers debt somewhat) and +8 with 8. Nothing judges
intent: the companions measure the shape of the result. Bundling the parameters into one struct or
object evades the parameter count; a reviewer sees that, this measure does
not.

**Invariants** (`e2e/invariants_test.go`, fixture `testdata/fixtures/invariants`),
each an explicit expectation: renaming, moving, comments and blank lines,
padding with straight-line code and accepting a judgement item leave debt
unchanged (padding lowers debt per kLOC, which is why that is not a target);
consolidating clones and extracting a narrow subroutine from a hotspot lower
it; threading eight locals through a helper raises it, with 4-, 5- and
6-parameter splits pinned to show the boundary.

Limits: weights are uncalibrated defaults recorded in every report; only
languages with adapters are measured (coverage is reported, unsupported is
not neutral); complexity growth below the hotspot threshold carries no debt
(it shows in the changed callables' cognitive ledger); architecture debt reflects only configured
import-level rules; correctness is not measured.

## Debt factor reports and PR checks (for fixing, by people or agents)

```bash
# Why does this module, application, path or glob carry debt? Largest factors first.
codeeval explain --repo PATH --rev REV [--path internal/service] [--path 'web/**/*.tsx'] [--top N] [--detailed N]
# What did this change add? Exit 3 when the check fails.
codeeval check --repo PATH --base REV (--target REV | --working-tree) [--path P] \
  [--fail-on new-debt|net-debt|gates|structure|none] [--debt-budget N] [--top N]
```

Every **factor** is one item of v2 debt in scope. It has a `kind`
(`complexity`, `parameters`, `length`, `duplication`, `rule_violation` or
`cycle`), a
location (file, lines, symbol), metrics, debt points, its share and
cumulative share of the scope's debt, an explanation, related locations
(clone members, cycle edges), and deterministic **remediation**: strategy,
target, steps, acceptance criteria and caution.
- **explain:** factors add up exactly to the scope's debt. A concentration
  line shows how many factors carry 50% and 80% of it.
- **check:** lists the factors a change *introduced* or *worsened* in scope.
  It also states, as context, the test files the change touched (never
  evidence of correctness), and names changed files with syntax errors,
  whose metrics come from error recovery and may be wrong. It lists, as
  information for a reviewer and never a failure, the exported API the
  change added, removed (with the number of other files that used the
  name, by name), renamed or re-signed, and the internal dependencies
  (between packages or modules) it added or removed (JSON `apiChanges`,
  `dependencyChanges`; the Markdown shows at most 10 of each).
  For a worsened factor the target is relative to its pre-change value. It
  also lists what the change improved, the cognitive complexity of the
  changed callables, and the advisory gates. `--top` cuts factors, never
  judgement items.
- **Do this first:** `check` and `analyze` (change mode) open with one
  concrete action per item, ordered by what it is worth: reuse first (*`slugTag`
  copies `Slugify` at text/slug.go:9; call it instead of keeping the copy*),
  then dead code the change left to delete (`analyze`, from the defect rules),
  then complexity, parameters, length and dependencies; within a kind, the
  largest added debt first. It lists at most `--actions` items (default 8,
  0 = all; a strict cap, no slots reserved per kind), then one line for the
  rest by kind, with the range of each kind's measure: *22 more: 22
  functions above cognitive complexity 15 (19 to 56). Full list below.*
  When a restructuring is asked for it states the bar once: extraction
  counts when the helper has a narrow interface; removing branches or
  calling existing code is the real fix. The cap cuts only this list: the
  detailed sections, JSON (`actions`), totals, fingerprints and pass/fail
  are unchanged. The hooks print this first, with `--actions 8`.
- **Renames:** a callable renamed or moved, or whose body moved to a new
  name, is compared with its old self (structural similarity of the bodies),
  so only what the change added to it counts.
- **Fail modes:** `new-debt` (any new or worsened factor), `net-debt` (debt
  in scope rises), `gates`, `structure` (below), or `none`. `--debt-budget N`
  lets a change add up to N points before `net-debt` (the rise) or
  `new-debt` (the sum the introduced and worsened factors added) fails;
  gates and `structure` ignore it.
- **`structure`** (the hooks' default) fails only when the change
  (a) made a callable that existed before it (renamed or moved, it is the
  same callable) grow as a hotspot: it is above
  `complexity.hotspotCognitive` and either crossed that threshold in this
  change or grew by at least `complexity.blockGrowth` (default 3; raising it
  is a relaxation), so a point or two added to a function that was already
  large is guidance, not a failure; (b) added a callable whose cognitive
  complexity is above `complexity.blockNewAbove` (default twice the hotspot
  threshold, 30; raising it is a relaxation; a value below
  `complexity.hotspotCognitive` is refused, since new code is judged from
  its complexity debt, which starts there); (c) added a structural clone
  (a duplication factor the change introduced or worsened: a new clone
  group, or a new member of one); (d) added a dependency rule violation or
  cycle (a violation or cycle factor the change introduced). (c) and (d)
  follow what the change added, not the repository-wide gates: removing a
  different clone or violation in the same change does not cancel a new
  one. A violation or cycle is identified by its units (directories), so
  moving a package that already breaks a rule or sits in a cycle counts as
  a new one. Everything else (a
  new callable modestly above the threshold, parameter and length debt,
  debt totals) is guidance in "Do this first", never a failure in this
  mode. A debt component that is `off` has no factors, so it cannot fail.
  The failure line names each case and callable (*debt: fail-on structure:
  a: `Discount` (existing callable grew as a hotspot)*), "Do this first"
  opens with them under **Blocking**, JSON lists them in `blocking`, and the
  failure fingerprint covers only them.

  **Which callable is "the same" is a judgement, and it decides (a).** A
  callable keeps its identity under its own name; renamed or moved, lineage
  pairs it with a deleted callable by structural similarity. When a rewrite
  changes the body too much for that (more than double the size), the
  callable added in a file is taken as the one deleted there if each is the
  only one, the deleted one had callers, they all call the new name now,
  and the old name is used nowhere. Either way the block says so (*paired
  with deleted `OldName` by structural similarity*, *taken as `OldName`,
  deleted beside it*), so a wrong pairing is visible. Both can err: deleting
  a function and adding an unrelated one of similar structure pairs them,
  so the new code is judged by (a) against the old instead of by (b); a
  rename that rewrites the body and also changes who calls it is judged as
  new code. So is a renamed and rewritten callable that nothing in the
  repository calls (an entry point, or library surface with outside
  consumers only): with no callers to follow, it is not paired, and it is
  held to (b), not (a).
- **Requires judgement:** see [below](#requires-judgement). Never part of a
  failure.

JSON schemas are `codeeval.explain/v2` and `codeeval.check/v2`. The Claude Code
skill and hooks are in
[integrations/claude-code/](integrations/claude-code/README.md), with Legato
samples in `examples/legato/fix/`. The remediation text is rule-based guidance,
not a guarantee. The numbers are uncalibrated structural proxies, and nothing
here checks behaviour.

### Requires judgement

A change can lower its debt without getting simpler, edit one copy of code and
leave the others, or add code nothing uses yet. `check` and `analyze`
(all and quick) list such code under **Requires judgement**
(`judgement/v1`, JSON `judgement`), each with the code, what was seen and the
question to answer. Detectors that read syntax cover Go, TypeScript, Kotlin
and Rust; `unrelated-churn` and `left-unused` read only names, references and
the dependency graph, so they cover every language whose adapter has those
(Go, TypeScript, C#, Kotlin and Rust). An item is a question: it never fails a check, adds no
debt and is in no fingerprint or budget. Whoever made the change decides on
each: keep it, with a one-line reason, or undo or redo it.

| Detector | Reports | Not reported |
|---|---|---|
| `thin-wrapper` | a new private function with one caller, at most 2 statements and 50 tokens, and no test that names it | exported, called or used elsewhere, named in a test |
| `unrelated-tuple` | a new function returning several values (errors aside) computed with no shared input: no parameter, member of one, call or local | values from the same loop, text, call or deciding condition; plain arithmetic; one value and an error |
| `literal-check-loop` | a loop over a literal collection of objects or closures, where at least 2 and half of them were branches (ifs, cases) the change removed | a table of new checks; a table that gained a row; a list of strings |
| `flat-split` | a changed function cut into new ones (each a piece: one caller, at least 80% of its body, 20 tokens or more, code the change deleted from that function, called directly or through other pieces) while the summed cognitive complexity of the function and its pieces did not fall: *split into 3 functions; total cognitive complexity 12 → 12, so nothing got simpler, the code was divided*. One item per function, naming the pieces, with cues when present: a piece with more than `complexity.maxParameters` parameters (*needs 6 of its caller's values*), a placeholder name (helper, part, step, stepN, inner, impl, do, handle with a number, the function's own name with a number), a piece of fewer than 3 statements | an extraction that lowered the sum (de-nesting); several callers; copies merged into one; rewritten code; a rename that left a one-line wrapper |
| `moved-code` | the pieces of a flat split, one item each, only when `flat-split` is off | everything else (see below) |
| `divergent-clone` | a production callable whose structure the change edited while, in the base, it had structural copies (a clone group of duplication debt: `duplication.minTokens` tokens or more) that the change left as they were; the item names the copies and asks whether the edit applies there too | copies all edited the same way; an edit of names or literals only, which leaves the structure (the fingerprint clone groups are built on) unchanged; a rename, move, deletion or formatting-only touch; near-miss copies |
| `change-island` | a group of new production functions and types (methods count with their type) that refer to each other while no code that existed before the change refers to any of them; one item per group, listing its members | a group wired in by a call added to existing code; entry points and library surface, and what they use (below); a new method of an existing type; a single new symbol nothing uses (the dead-code rules report that) |
| `unused-parameter` | a new private function (not a method) whose body never reads a parameter, when every use of its name is a call the change made | a function used as a value or callback, called from a test, at top level or sharing its name; parameters named `_` or starting with `_` |
| `constant-argument` | a new private function where every call (two or more) passes the same literal (`true`, `nil`, `null`, `undefined`, a number, a string) for a parameter: "every caller passes `X` for `p`: is the parameter needed?" | a single call; differing or non-literal arguments; the exclusions above |
| `unused-option` | a new function with a TS optional or defaulted parameter, or a Go variadic parameter, that none of its calls passes | an option some call passes; the exclusions above |
| `left-unused` | a non-exported callable, in a unit the change touched, that production code used before the change and does not after, left in place, where `dead-code/unused-private-function` is silent: only tests use it now, or it is a Go method (that rule covers functions); references by name | a callable deleted with its last use; one still used in production; one nothing uses at all (the dead-code rule reports it); `main`, `init` |
| `unrelated-churn` | code only reformatted, renamed or moved in units (packages, modules) not within two dependency hops of the change's main units (the group with the most units whose behaviour changed); one item per group, naming its symbols | units near the main change; a unit where anything changed behaviour; units reached only through runtime wiring, configuration or tests (invisible to the import graph) |
| `single-implementation` | a new Go interface that exactly one type in the repository implements (all its methods, by name), a new TS abstract class exactly one class extends, a new Kotlin interface, abstract or sealed class exactly one class or object lists as a supertype, or a new Rust trait with exactly one `impl Trait for Type` block, with none in tests (Kotlin: no test file mentions it; Rust: no impl in a test file or `#[cfg(test)]` code) | interfaces that embed others; a second implementation anywhere, a test fake included; TS interfaces (object literals implement them structurally, which is not seen) |

**Splits: who asks what.** Cognitive complexity charges nesting, so pulling
a nested block out of a function lowers the sum of the function and its
pieces (the block no longer pays for its surroundings), while cutting flat
code into pieces leaves it where it was. A split that lowered the sum is the
de-nesting CodeEval wants: nothing asks about it. A split that did not is
one `flat-split` question, on the function, whose answer is about chunking:

> Are these pieces units a reader would name? Split at boundaries with a purpose: a phase (parse, validate, apply), a case, a loop body. Each piece should do one thing, have a name that says what it does, take few parameters, and make sense without reading its caller. If a piece needs most of the caller's locals, or you can only name it part/step/helper, keep it inline or choose a different boundary.

`moved-code` asks the older question about each piece of a flat split only
when `flat-split` is off, so the same code is never asked about twice. Every
move `moved-code` finds is taken out of a changed function, so it has no
cases of its own beyond that. A piece may still be a `thin-wrapper`, which
asks about the piece rather than the split.

The detectors work in Go, TypeScript, Kotlin and Rust; C# has none yet. Differences:
- *Private* is unexported in its package (Go) or file (TypeScript).
- A TypeScript tuple is a returned array or object that is typed as a tuple
  (`[A, B]`, also `readonly`, `Readonly<>`, `Promise<>` or `as const`) or
  destructured in the same file. TypeScript loops include `forEach`, `find`,
  `findIndex`, `some` and `every` on a literal.
- A function nested in another is part of it, as for complexity, so a helper
  inside a component is not seen.
- Kotlin: *private* is the `private` modifier (a file or a class, which is in
  one file); `internal` and public functions are not private. A member called
  without `this.` is a call of it from its own file. A tuple is a returned
  `Pair(a, b)`, `Triple(a, b, c)` or `a to b` at every return. Loops include
  `forEach`, `any`, `all`, `none`, `find` and `firstOrNull` over `listOf(...)`,
  whose elements are lambdas, objects or function references (`::check`). An
  option is a default-valued or `vararg` parameter; a call with named
  arguments, a spread or a trailing lambda cannot be matched to parameters by
  position, so the function it calls is not asked about. Entry points for
  `change-island`: `main`, script (`.kts`) declarations, and annotated,
  overriding or subclassing declarations (a framework may create them by
  name). `left-unused`'s method case stays Go-only: the symbol model does not
  record `override`, so an override no longer called by name would be asked
  about.
- Rust: *private* is no visibility modifier (`pub(crate)` and the like are
  visible outside the module file, which is the unit). A call of a path is
  a call of its last name, a method's when the path ends in `Self` or a type
  (`Self::f`, `Store::new`). A tuple is a returned `(a, b)`, also inside
  `Ok(..)` or `Some(..)` of a `Result<(..)>`/`Option<(..)>` return type, at a
  `return` or as the tail expression. Loops include `for` and `for_each`,
  `any`, `all`, `find`, `position` (and the like) with a closure over an
  array literal, `.iter()` and `&` stripped. Rust has no optional or
  variadic parameters, so `unused-option` never asks. A `{name}` format
  argument reads a parameter. Entry points for `change-island`: `main`, a
  plain `pub` item of a library crate's module, every item of a build script
  or of a file no Cargo target reaches; trait impl methods are roots (the
  trait dispatches to them). `#[cfg(test)]` code wires nothing. `left-unused`
  does not ask in Rust: inline test code is not recorded as references and a
  module's tests in another file are another unit, so "only tests use it" is
  not seen, and the case nothing uses is the dead-code rule's.
- *Entry points and library surface* for `change-island`: Go `main` and
  `init`, and exported symbols outside `internal/`; TypeScript exported
  symbols of a package entry (`package.json` `main`, `module`, `types`, `bin`
  or `exports`; a `.js` path also names the `.ts` file beside it, a path into
  built output names nothing), of a route file (`page`, `layout`, `route`,
  `middleware`, `template`, `loading`, `error`, `not-found`) or of a file under
  `pages/`, a default export, and every symbol of a `*.config.*` file. Test
  files never wire code in.

Calls are matched by name, so a same-named function or field hides a thin
wrapper rather than making one up. An island's references are matched by name
too, and its item says so: the same name anywhere in older code, even in a
string or comment, hides the island; code reached only from files CodeEval
does not parse, or by a framework convention not listed above, looks unwired.
Everything is compared with the base: code
that was written and moved within the change was never in the base, so it is
not *moved*.

**Relocated debt:** when the pieces of a flat split account for at least half
of a debt drop, the report says so (a de-nesting split lowered complexity, so
its drop is not called relocated): *debt down 40, of which ~30 is relocated code*. If debt did
not fall in total, it is compared with what came off existing callables: *debt
+3, after 12 taken off existing code, of which ~10 is relocated code*. It is an
estimate: what the callables would owe with the moved code inlined again
(at most what they owed before), less what they and the new functions owe now.
Accepting an item does not change it.

**Diverged copies:** when duplication debt falls and part of the fall is a
clone group that lost a member because the change edited it, not because the
copies were merged, the report says so: *duplication debt down 8.15, of which
~8.15 is copies that diverged: `retailTotal` was edited and its copies were
not*. A group counts only when the edited callable is the one member the change
touched and nothing joined the group. The share is what the group owed in scope
before, less what its remaining copies owe now. Accepting an item does not
change it either.

To keep an item for good, put
`codeeval-ignore judgement/<detector>: <reason>` on or above it, or list it in
the configuration. Both are shown in the report as accepted. To turn a
detector off, set `"judgement/<detector>": "off"` under `rules`
([Configuring rules](#configuring-rules)) or list it in `judgement.disable`.

```json
{"configVersion": 1, "judgement": {
  "disable": ["unrelated-tuple"],
  "thinWrapper": {"maxStatements": 2, "maxTokens": 50},
  "unrelatedTuple": {"minResults": 2},
  "literalCheckLoop": {"minChecks": 2},
  "movedCode": {"similarity": 0.8, "minTokens": 20},
  "accept": [{"detector": "thin-wrapper", "path": "internal/cli/**", "symbol": "new*", "reason": "constructors are named"}]
}}
```

Left out, a threshold is the one shown. In `accept`, an empty `detector` means
every one; `path` and `symbol` are globs, and one of them and a `reason` are
required.

## Legato managed hook

[Legato](https://github.com/cpave3/legato) gives *managed hooks* to the agents
it starts. CodeEval's checks what an agent changed each time it ends its turn:

```bash
codeeval hook install --tool legato [--dir DIR] [--copy] [--bin PATH] [--dry-run]
codeeval hook uninstall --tool legato [--dir DIR]
```

- **Install:** writes the hook's files (`HOOK.yaml` and `stop-analyze.sh`) to
  `~/.legato/managed-hooks/codeeval`; install again after an upgrade. For a
  release that `~/.local/share/codeeval/current` leads to, it makes that
  folder a link to the release's `legato-hook/` instead, so moving `current`
  upgrades the hook of agents started after that (`--copy` writes files). A
  hook folder CodeEval did not write is left alone.
- **`--dir`:** CodeEval cannot read Legato's `managed_hooks.dir`. When that
  folder has moved, pass `--dir <folder>/codeeval`. Legato wants the folder
  (or link) named `codeeval`.
- **The binary:** `HOOK.yaml` declares it in `requires.paths`, and Legato
  mounts that path read-only for the hook only. No Legato resource is needed.
  The path is the release's folder (its `current` link when there is one),
  else the binary that ran the install; `--bin` requires the binary given.
  When it is missing the hook is off (`off:missing-dependency`). A sandboxed
  agent cannot write to it. The script looks in `LEGATO_HOOK_PATH_CODEEVAL`,
  then `LEGATO_HOOK_RESOURCE_CODEEVAL`, then `CODEEVAL_BIN`, then `PATH`.
- **Which Legato:** one with `requires.paths` (LEG-730). An older one lists
  the hook as invalid and leaves it off, so **upgrade Legato first, then
  install the hook**. To keep an older Legato, copy the files (`--copy`) and
  replace `requires` in `HOOK.yaml` with `resources: [codeeval]`, a resource
  you define in Legato. The shipped file does not have both: a Legato with
  `requires.paths` turns a hook off when a resource it names is not defined.
- **What it checks:** `codeeval analyze --checks quick` on the working tree:
  v2 debt and the single-file defect rules, on changed files. It blocks on an
  introduced gate defect or on structure (`--debt-fail-on structure`, see
  [fail modes](#debt-factor-reports-and-pr-checks-for-fixing-by-people-or-agents)):
  an existing function that grew as a hotspot, a new function above
  `complexity.blockNewAbove` (30), a new structural clone, a new dependency
  violation or cycle. Everything else is guidance; `CODEEVAL_DEBT_FAIL_ON=net-debt`
  brings back the `CODEEVAL_DEBT_BUDGET` budget (default 10). The report it
  shows opens with "Do this first", blocking items first. Legato has no
  session-start text, so the bar the Claude Code hook prints at
  `SessionStart` is not shown up front here; the skill states it.
- **Base:** the later of the commit checked out when Legato started the agent
  (`head` in its seed) and the merge-base with the default branch. Commits
  that came in from the default branch since, by a merge or a rebase, are
  never charged to the agent. When neither holds the other (the agent started
  on a branch that already had commits, then merged main in), and after a
  rebase or reset that dropped the seed from `HEAD`'s history, the base is the
  merge-base: the branch's own work, with what it held before the agent.
  Without a seed: `CODEEVAL_BASE`, else the merge-base, else `HEAD`. The
  default branch is `origin/HEAD`, else `main` or `master`, on `origin` or
  else local; a local branch that is checked out does not count. Without one,
  the base is the seed, or `HEAD` if the seed was dropped. The report says
  which and why (`seed`, `merge-base: main merged in`, `merge-base: history
  rewritten …`). Work already on the default branch, such as commits the agent
  pushed straight to it, is not measured.
- **Voting:** with the tally on ([Votes](#votes-was-a-check-useful)), the
  first block or hand-over of an execution says, in one paragraph, that the
  agent can vote on a check; later stops do not repeat it. With it off
  (the default), nothing is said and nothing recorded. The
  agent needs `codeeval` on its own `PATH` to vote: the path `HOOK.yaml`
  requires is mounted for the hook only.
- **Judgement items:** a stop that passes hands each [judgement
  item](#requires-judgement) over once, as `additionalContext`, and does not
  block. So it does with each readability finding the change introduced
  (`readability/mixed-condition`; see [Readability items](#readability-items)). Legato's runner reads a stop's context but does not forward it to the
  agent yet; until it does, the agent sees the items when a stop blocks for
  something else. One stop holds as many as fit in 3,500 characters, and
  passes and blocks each work through them all.
- **Exit codes:** 2 blocks, with the report (at most 9,000 characters) on
  stderr; 0 passes; 1 means it could not check, which Legato records as
  failed and lets through. An invalid `.codeeval.json` where the
  configuration is read from (`analyze` exit 4) is not "could not check":
  it blocks every stop, with one line naming the file, its commit and the
  error.

How it differs from the Claude Code hook
([integrations/claude-code/](integrations/claude-code/README.md)):

| | Claude Code hook | Legato managed hook |
|---|---|---|
| Where | one project's `.claude/` | every agent Legato starts |
| Base | `SessionStart` script, moved at each passing stop, or the merge-base if later | Legato's seed, fixed for the execution, or the merge-base if later |
| State | `.git/codeeval/<session_id>/` | `$LEGATO_HOOK_STATE_DIR`; nothing in the repository but the tally line, when it is on |
| Tally (`codeeval/raised.jsonl` in the common git dir), only when the configuration turns it on | under the session id | under `LEGATO_EXECUTION_ID`; a sandbox that cannot write there loses the line, never the check |
| A stop after a block (`stop_hook_active`) | passes | is checked again; Legato caps blocks at 3 per turn and 20 per session |
| Checks | quick, and broad in the background | quick only: Legato kills a hook's processes |
| Off switch | `CODEEVAL_HOOK=off` | Legato's Settings > Agents > Managed hooks |
| Approved pull request | tells the user, does not block | does not block; Legato does not show the message yet |

Both keep the fingerprint rule (the same failure never blocks twice) and
`CODEEVAL_HOOK_MAX_BLOCKS` (default 3), and read `CODEEVAL_CONFIG`,
`CODEEVAL_PATHS`, `CODEEVAL_DEBT_FAIL_ON` and `CODEEVAL_DEFECTS_FAIL_ON`.
Both read the repository's `.codeeval.json` (`--config-rev`) from the
merge-base with the default branch; without a default branch, from the
session's start (Claude Code: `session-base`, else `HEAD` at the session's
first stop) or the seed (Legato; without a seed, the base at the
execution's first stop, kept in its state folder). Never from a base that moves with the
agent's own commits, so an edit of the file takes effect only once it is on
the default branch. `CODEEVAL_CONFIG` is laid over it. When the file there
is not valid, both block every stop, outside the block budget, until it is
fixed ([Configuring rules](#configuring-rules)).

A release's `legato-hook/` requires `~/.local/share/codeeval/current`
([Install](#install)).

## Debt graph view

```bash
codeeval graph --repo PATH --rev REV --output debt-graph.html [--json data.json] [--max-callables N] [--config FILE]
```

This writes a self-contained, offline HTML page: a force-directed graph in the
style of Obsidian's graph view, showing v2 debt.
- **Nodes:** modules, plus the callables that carry complexity
  debt or belong to a structural clone group.
- **Links:** cyan links join clone-group members. Optional import edges
  are shown in red where they violate a configured rule or form a cycle.
- **Controls:** group by top-level folder, language or dominant debt
  component; colour by debt density, component, language or folder; size by
  debt, lines or complexity; filter by language and minimum debt; search;
  hover and click for details.

Sizes and colours are uncalibrated structural proxies, not quality verdicts.
See `examples/legato/viz/`.

## Change map (spike)

```bash
codeeval map --repo PATH --base A (--target B | --working-tree) [--refs NAME ...] --output map.html [--json map.json]
codeeval map --repo PATH --rev R --output map.html [--json map.json]
```

A deterministic, read-only map of a change (or, with `--rev`, of one
revision), written as `codeeval.map/v1` JSON and one offline page. It is a
spike (CE-11): the schema and the heuristics may change. Map one pull
request (`--base` its base, `--target` its head), not a whole stack.

The page opens on hand-shaped diagrams of the change (`views` in the
JSON), one per shape of change, with the clusters and folds listed beside
them, each tagged with the views that show it:

1. **Architecture:** the components the change touches (a manifest area: a
   Functions service, an app, a shared package), the stores and external
   services its changed code calls, and the runtime links and calls between
   them, coloured by change, at most 12 boxes (unchanged neighbours, then
   the smallest changed components, fold into "others" boxes). Opening a
   component shows its classes and files by layer (Functions → Services →
   Repositories/clients → Models), with the calls between them.
2. **Sequences:** the entrypoints whose calls reach changed code (HTTP
   functions, event and queue handlers, configured attributes such as
   timers, pages, migrations), ranked by how many changed functions they
   reach. One entrypoint's sequence follows calls toward the change (each
   step closer to it), across HTTP clients and events, folds a run of
   unchanged pass-through calls into one `…` step, shows the stores the
   path calls, caps depth and messages (20), and past 8 participants merges
   them into components. A call whose result is used and that is not a write
   (`Save…`, `Update…`, `Send…`) draws a dashed return with what comes back
   (`Load<Agency>`: Agency; `GetTeamsForAgency`: TeamsForAgency; else the
   name it is bound to). A call into a callee that goes on to call others is
   a step (an activation bar, its return after everything it does); one
   whose callee calls nothing more is a fetch (its return right under it).
   A run of calls a participant makes on itself folds into one message.
3. **Data:** the classes and records the change reshapes (mostly
   properties, or in the Models layer), each column added, removed,
   retyped or newly `[Obsolete]`, with one hop of relations: property
   types, the types that hold them, and `*Id` names (≈).
4. **Fan-out:** a changed function called from 4 or more changed files,
   each call site's line before and after.
5. **Files:** the folder graph below.

Calls come from the syntax tree, not a type checker: a call resolves
through its receiver's declared type (a local, a parameter, a field or a
constructor parameter) to that type or the classes implementing it; a
static call through the type's name; a TypeScript call through its import
and re-exports. Otherwise it resolves by name among the functions within
the caller's unit-graph reach, and is drawn dashed and marked ≈ (more than
4 candidates: left out). Every box, arrow, message and column cites its
source as file:line. The mouse does everything the keys do: click selects,
a second click, ▸ or a double-click opens, a drag pans (past 5 pixels;
less is a click), the wheel zooms, hovering shows details.

- **Hierarchy:** group → area → project → file → symbol. A project is the
  nearest directory with a manifest (`*.csproj`, `package.json`, `go.mod`,
  `Cargo.toml`); its area is the directory above it unless that is a package
  root or holds other areas. Areas come from every manifest of the
  snapshot, so a unit's place does not depend on what changed. When more
  than 10 areas changed, areas with a common parent are grouped. The page
  opens collapsed, at the top level, and draws one edge per pair of visible
  boxes with its count; new and removed edges are coloured.
- **Folds** (skim): hunks that only move, rename or reformat symbols (the
  change set's statuses), documentation, and **relabels**: hunks whose
  token diff is only replacements (`Admin Manager → Listings Admin`) that
  at least 3 files make. A hunk with any other edit stays out, and every
  relabel hunk is re-diffed to check it (`impureFoldHunks`).
- **Clusters** (read): connected components over the changed symbols,
  joined by the same file, by changed names their changed lines use, by a
  file of the same area using a changed name another declares, and by
  runtime wiring. Across areas a name link must be same-language and
  bounded by the unit graph, and a file whose names more than 3 changed
  files use (a hub) joins only its own area; each area's hunks that use a
  hub join each other. Tests and other files attach to the cluster whose
  names they use; anything unclaimed is **Uncharted**.
- **Wiring** (off unless configured): a project names its conventions
  in `map.wiring`, and CodeEval knows none by itself. `events`: a C# type
  under `contractDir` whose name ends in `typeSuffix` is an event; `new X`
  in source publishes it, an attribute in `subscribeAttributes` with
  `typeof(X)` subscribes, and (where none does) one in `queueAttributes`
  naming the queue `lower(X)`. `http`: a C# method with a parameter
  attribute in `triggerAttributes` is the function its `nameAttribute`
  names (string or `nameof`), else the method; a TypeScript file whose
  import matches `clientImport` (group 1 the service) and that names a
  `callNames` entry (`{Fn}`, or `{fn}` lower-cased) calls it when the
  function's file has a directory named after the service. Links present
  at only one revision are added or removed. For example (pass it with
  `--config`, or keep it in the repository's `.codeeval.json`):

  ```json
  {"configVersion": 1, "map": {"wiring": {
    "events": {"contractDir": "EventContracts", "typeSuffix": "Event",
               "subscribeAttributes": ["EventSubscription"], "queueAttributes": ["QueueTrigger"]},
    "http": {"triggerAttributes": ["HttpTrigger"], "nameAttribute": "Function",
             "clientImport": "\\.([A-Za-z0-9-]+)\\.client$",
             "callNames": ["use{Fn}", "useInvalidateUse{Fn}", "{fn}"]}}}}
  ```
- **Stores, entrypoints and layers** (also from `map`): `stores` lists the
  databases, storage and external services the code reaches through a
  client type (`{"name": "Cosmos", "kind": "database", "types":
  ["ICosmosService"]}`; a call on a value of one of `types` is a call to
  the store, and an `external` one is followed past the change, to show
  what it ends in). `entrypoints.attributes` maps further C# attributes to
  entrypoint kinds (`{"TimerTrigger": "timer"}`), `entrypoints.pages` are
  globs of TypeScript files whose default export is a page, and
  `entrypoints.bases` maps a base class to a kind for the public overrides
  of the classes deriving from it (`{"BaseMigration": "migration"}`).
  `layers` replaces the default layers (`{"name": "Services", "paths":
  ["/Services/"], "suffixes": ["Service"]}`; first match by suffix, then by
  path).
- **≈ unchanged callers:** files at the target outside the change that use
  a changed name (no type resolution), with how many of those are within
  the unit graph and, for a member, how many also name its type.
  `--refs NAME` lists them for any name.
- **Keys (diagrams):** `1`–`5` switch views, `j`/`k` move, `l`/`Enter`
  open (a component's layers, an entrypoint's sequence), `h`/Backspace back,
  `]e`/`[e` arrows, `n`/`p` entrypoints, `]c`/`[c` clusters, `e` copies
  `nvimctl open 'path' --line N`, `go` overview, `0` fit, `?` help.
- **Keys (files graph):** `j`/`k` move, `l`/`Enter` expand or step in, `h` collapse or
  step out, `za` `zM` `zR`, `]e`/`[e` new or removed edges, `]b` symbols
  with ≈ callers, `]u` Uncharted, `]c`/`[c` clusters, `]f`/`[f` folds,
  `gO` area card, `go` overview (clusters, folds, `--refs` callers), `e` copies `nvimctl open 'path' --line N`, `c` shows
  unchanged context, `?` help.

## Defect rules (`codeeval defects`, rules/v1)

```bash
# Every finding in a revision (optionally one category or rule, one scope)
codeeval defects --repo PATH --rev REV [--rule dead-code] [--path web/src]
# What a change introduced and resolved. Exit 3 when it introduces a gate finding.
codeeval defects --repo PATH --base origin/main --target HEAD
codeeval defects --repo PATH --base HEAD --working-tree
codeeval rules    # rule × language matrix with coverage notes
```

These checks report concrete defects, not whether code "looks AI-written".
They are findings, not a score, and they are not part of v1 or v2 debt.
Nothing is type-checked, built or run, so each rule covers what syntax and
repository files can prove. Each language's implementation states what it
covers and misses (`codeeval rules`, and `rules[].implementations` in the
JSON report).

| Rule | Severity | What it catches (Go / TypeScript) |
|---|---|---|
| `dead-code/unused-import` | gate | Unused import or binding. Go: unnamed imports whose package name is only inferred from a non-stdlib path are advisory |
| `dead-code/unused-variable` | gate | Local declared and never read in its function (TS: also non-exported module-level bindings) |
| `dead-code/unreachable-code` | gate | Statement after return/throw/panic/break/continue/goto in the same block |
| `dead-code/unused-private-function` | gate | Unexported Go function unused in its package; module-private TS function or private method unused |
| `dead-code/unused-export` | advisory | Go: exported function under `internal/` never referenced. TS: export no file imports, in a module others import by name |
| `lost-errors/empty-handler` | gate | Empty `if err != nil {}`, discarded `recover()`, `_ = err` (advisory); empty `catch {}`, empty `.catch()`/`.then(_, fn)` handler. Comment-only handlers are advisory |
| `lost-errors/error-to-success` | advisory | `if err != nil { return …, nil }`; `catch { return null/[]/{} }`, `.catch(() => constant)` |
| `lost-errors/log-and-continue` | advisory | A handler that only logs, so execution continues as if the operation succeeded: Go `if err != nil { log.Printf(...) }` with more statements after it, or logging then `return nil` (zero values and a nil error); TS a `catch` block, or a `.catch(cb)`/`.then(_, cb)` callback whose result is used or awaited before more statements, that only calls `console.*` or a log/logger value, or does that then returns a constant (other than `false`, which tells the caller it failed); C# a catch that only logs, or logs then returns a constant other than `false`. Logging is recognised by name (log/slog/fmt print functions, `console`, methods of a value named log or logger). A handler that is the last statement of its function (logging at the top of a call chain, as in `main`), or that assigns, calls anything else, rethrows, returns the error, exits (`log.Fatal`, `os.Exit`) or stops, is not reported; neither is a `try` with `finally` |
| `dependencies/unresolved-import` | gate | Import of repository code that resolves to nothing in the snapshot (TS alias/workspace misses are advisory) |
| `dependencies/undeclared-dependency` | gate | External import not covered by `go.mod` requires / any `package.json` from the file up to the root |
| `dependencies/unused-dependency` | advisory | Direct `go.mod` require or `package.json` dependency nothing imports or names |
| `architecture/import-policy` | gate | An edge that breaks a configured rule: `to` (forbidden) or the new `only` allow-list |
| `test-oracle/tautological-assertion` | gate | An assertion comparing an expression with itself or two literals, or asserting a constant |
| `test-oracle/lost-async-assertion` | gate | `expect(…).resolves/.rejects` neither awaited nor returned; `t.Fatal`/`FailNow`/`require.*` inside a goroutine |
| `guardrails/suppression-directive` | advisory | A comment that switches analysis off: Go `//nolint`; TS `eslint-disable`, `eslint-disable-line`, `eslint-disable-next-line`, `@ts-ignore`, `@ts-expect-error`, `@ts-nocheck`; C# `#pragma warning disable`. Each with its scope (whole file, block, one line), the rules it names (or all) and its reason. A file-wide one says so, and a blanket one (no rules named) too |
| `guardrails/relaxed-analysis-config` | advisory | Committed config that turns a check off: Go linters under `linters.disable` in `.golangci.yml`; TS strict-family `compilerOptions` set to `false` in `tsconfig*.json`, ESLint rules set to `"off"` or `0` in `.eslintrc`, `.eslintrc.json` or `package.json` `eslintConfig`; and, in any repository, CodeEval's own `.codeeval.json`: checks turned off or below their default level, thresholds moved to report less, excluded paths, accepted judgement patterns, or a file that is not valid ([Configuring rules](#configuring-rules)) |
| `config/undeclared-key` | advisory | An environment variable read by its literal name (Go `os.Getenv`, `os.LookupEnv`; TS `process.env.K`, `process.env["K"]`, `import.meta.env.K`; C# `Environment.GetEnvironmentVariable`) in production code, and missing from the declaration files the CodeEval config names (`configKeys.declarations`). Assignments and deletes are not reads; Vite's built-in `import.meta.env` MODE, DEV, PROD, SSR and BASE_URL are skipped |
| `comments/change-narration` | advisory, **off by default** | A comment that narrates the edit ("now uses", "changed to", "previously, …", "this used to", "we no longer", "instead of the old", "the new implementation", "refactored …", "fixed:", "as requested", "per review", "NEW:", "added/removed the …") or defers the work ("for now", "in a real implementation", "placeholder", "simplified version", "temporary fix"). A fixed lexicon, each phrase anchored against its ordinary uses: "returns the new value", "used to compute", "removed entries are skipped", "a temporary file" and "the input's placeholder" do not match, nor does a phrase in quotes or backticks (a comment about the phrase) |
| `comments/restates-code` | advisory | A one-line comment directly above a one-line statement in a function body whose content words (at least two, after a small stop list and crude stemming) are all words of the statement's identifiers, keywords or operators: `// increment the counter` above `counter++`. Doc comments, comment groups, trailing comments and multi-line statements are not checked |
| `incomplete/stub-body` | advisory | A production function or method whose whole body is a not-implemented marker: Go `panic("…not implemented…")` or a return of `errors.New`/`fmt.Errorf` with such a message; TS `throw new Error("not implemented")`; C# `throw new NotImplementedException()`; or only a TODO/FIXME comment. Messages match "not implemented", "not yet implemented", "unimplemented" or "TODO". Test files, interface and abstract declarations, closures and anonymous callbacks are not checked; a stub kept on purpose is reported too |
| `defensive/needless-check` | advisory | A nil/null check an earlier statement of the same block already settles: the name was just bound to a value that cannot be nil (Go `&T{}`, `make`, `new`, a slice or map literal; TS `const x = new T()`, an object, array, string or number literal); an earlier early-exit guard (`if x == nil { return }`, `if (!x) throw`) already excluded it; or an earlier statement dereferenced it unconditionally (Go a field read or `*x`, not a method call, which may accept a nil receiver; TS `x.f`, after which only null/undefined checks, `?.` and `??` are reported, never `!x`). Check sites: `if x == nil`/`!= nil`; TS `!x`, `x`, `== null`, `=== undefined` and negations, `x?.`, `x ?? …`. Only direct statements of one block: a loop, switch or try between the sites, a closure referencing the name, `&x` or any reassignment cancels what was known. C# is a recorded gap (nullable reference types already cover it) |
| `readability/mixed-condition` | advisory | A condition whose `&&` and `||` alternate: groups of one operator nested in a run of the other, 3 or more levels deep (`a || (b && (c || d))`) or with 3 or more such groups (`a || (b && c) || (d && e) || (f && g)`). A flat run of one operator passes however long it is, and so do ordinary guards (`a && (b || c)`, `(l || r) && (t || b)`). Parentheses around a group of the same operator change nothing; a negated group counts as its De Morgan dual (`a && !(b || c)` is flat); a range check (`lo <= x && x <= hi`) is one operand. The message lists the groups to name (inside the one big group, when the condition is a guard around one), says when a group relies on `&&` binding tighter than `||`, and asks for names: a local boolean or a small predicate named for the rule it checks. In C#, a condition inside a LINQ predicate (`.Where(...)`, `.Any(...)` …) is told to name its parts as query steps instead (chained `.Where`, a named `Expression<Func<T, bool>>` or an `IQueryable<T>` extension method), since EF does not translate a method or local inside the lambda. Limits: `defects.mixedCondition` (below) |
| `readability/nested-ternary` | advisory | A ternary nested in another's condition or true branch, directly or in parentheses (`a ? b ? c : d : e`), or an else-if chain of ternaries (nested only in false branches) longer than `defects.nestedTernary.maxChain` (default 2: `a ? x : b ? y : z` passes, a third ternary is reported; 1 reports every chain, as ESLint's `no-nested-ternary` does). A ternary inside a call, a lambda or a JSX element within a branch is its own expression. A chain whose cases all compare one value (`s === "a" ? … : s === "b" ? …`) is named a lookup: the message names the value and asks for a map or a `switch` (C#: a switch expression or a `Dictionary`). TypeScript and C#; Go, Kotlin and Rust have no ternary operator (recorded gaps) |
| `readability/redundant-boolean` | advisory | A boolean spelled out where the condition is the value (SonarSource S1126, S1125): `if c { return true } else { return false }`, an if that returns a literal followed by `return` of the other (Rust: a final expression), an if expression or ternary giving `true`/`false`, and in Rust `x == true`. The message gives the rewrite (`return c`, `return !(c)`); TypeScript adds `Boolean(c)` for a condition that is not already a comparison or a negation. Not read: else-if chains, an if with an initializer or an `if let`, the last of a chain of ifs that each return a literal (guards read alike), and literal comparisons outside Rust (`x == true` tests a nullable boolean in TS, C# and Kotlin, and an interface value in Go) or on a Rust index (`serde_json::Value` compares with `bool`) |
| `readability/identical-branches` | advisory | Branches of one if/else chain, switch (Kotlin `when`, Rust `match`) or ternary whose code is the same token for token (SonarSource S1871, S3923): a branch of two or more statements that repeats an earlier one, or a chain whose branches, the last an else or default, all agree (then the conditions make no difference). A ternary with two equal branches is always reported. Cases that cannot be merged are not compared: a Go type switch or `fallthrough` case, a TS case that falls through, a C# section that declares a name or has a `when` guard, a Kotlin `is` entry, a Rust arm with a guard or a binding |
| `readability/immediate-return` | advisory | A local declared with a value and, in the very next statement, returned or thrown as it is (SonarSource S1488): `const result = compute(); return result` (Rust: also `let r = …; r`). Not read: a declaration with a type (it may convert or check the value), `using` declarations, several names, a Kotlin delegate or accessor, a Rust let-else |
| `comments/commented-out-code` | advisory | A comment that holds code (SonarSource S125): its text parses with the file's own grammar at the top level, in a function body or in a class body, and is not prose. Prose that parses is filtered: no code character (`; { } ( ) = [ ] := => ->`), a leading label (`Note: …`, `TODO: fix()`, a URL), four plain words in a row, a word followed by ` (`, and in Kotlin any infix call. Line comments in one column form one group across blank lines (a commented-out file is one finding); a group that is not code as a whole is searched for its longest runs that are. Doc comments (`///`, `//!`, `/** */`, gofmt's `//<tab>` blocks, a group above a declaration unless all of it is code) are not read. `comments/restates-code` leaves comments that read as code to this rule |
| `defensive/useless-catch` | advisory | A catch whose only statement rethrows what it caught (SonarSource S2737): TS `catch (e) { throw e }` and `.catch(e => { throw e })`, C# `throw;` or `throw e;` (which also resets the stack trace), Kotlin `throw e`. Not reported when another catch of the same try follows (the rethrow keeps it out) or a C# `when` filter is present. Go and Rust have no exceptions (recorded gaps) |
| `lost-errors/log-and-rethrow` | advisory | A handler that only logs the error and then rethrows or returns it unchanged (SonarSource S2139), so it is likely logged again upstream: TS catch clauses and rejection callbacks ending in `throw e`, C# `throw;`/`throw e;`, Kotlin `throw e`, Go `if err != nil { log…; return …, err }`, Rust `Err(e)` arms and `if let Err(e)` blocks ending in `return Err(e)` or `Err(e)`. Logging is recognised as for log-and-continue; a handler that wraps or converts the error is not reported |
| `incomplete/empty-class` | advisory | A production class with no members that says nothing else either (SonarSource S2094): no base type, constructor parameters, type parameters, decorator, attribute or annotation, not abstract, sealed, partial or ambient; Kotlin interfaces, objects and enum, annotation, data, value and expect classes are not read, and neither is a body holding a comment. TypeScript, C# and Kotlin; Go and Rust are recorded gaps (an empty struct is idiomatic there) |

- **C#** implements 23 of the 30 (the comment rules, stub bodies and empty classes, log-and-continue, log-and-rethrow, useless catches and the readability rules too):
  - unused variable, unreachable code, unused private method, empty catch,
    and catch returning a constant;
  - tautological and un-awaited async assertions (xUnit, NUnit, MSTest,
    FluentAssertions);
  - import policy;
  - `#pragma warning disable`;
  - undeclared configuration keys.

  Unused usings, unused public API, the dependency rules and relaxed analysis
  configuration are recorded gaps: they need type resolution, `.csproj`
  package data or MSBuild evaluation. `codeeval rules` lists each gap.
- **Kotlin** implements 27 of the 30 (it has no ternary, so `readability/nested-ternary` is a recorded gap); the undeclared and unused dependency
  rules are recorded gaps (they need Gradle coordinates, version catalogs
  included, mapped to the packages each artifact provides). The Kotlin forms:
  - dead code: a single-name import whose name (or alias) the file never uses,
    KDoc `[links]` and `$name` templates counted, operator-convention names
    (`getValue`, `plus`, `invoke`, `componentN` …) and wildcards skipped; an
    unused local `val`/`var`; a statement after `return`, `throw`, `break` or
    `continue` (labelled or not); a `private` function nothing names; an
    `internal` top-level function nothing names (unused export: `internal` is
    the module-only surface, like Go's `internal/`);
  - lost errors: an empty `catch` (advisory when it holds a comment or names
    the exception `_`), and `runCatching { }` dropped as a statement (empty
    handler); a `catch` that only returns or yields a
    constant, and `runCatching { }.getOrNull()`, `.getOrDefault(…)` or
    `.getOrElse { }` that does not read the exception (error to success); a
    `catch` that only logs (`println`, `System.err`, `printStackTrace`,
    `Log`, `Timber`, a log or logger value) before more statements, or then
    returns or yields a constant other than `false`, unless the `try` has a
    `finally`, and `.onFailure { log }` dropped before more statements (log
    and continue);
  - an import whose package the repository's Kotlin declares but whose name
    no file of that package declares at top level and no `.java` file at that
    path provides (unresolved import; Android's generated `R`, `BuildConfig`,
    `Manifest` and view-binding classes skipped, and so is a package with a
    Kotlin file that does not parse);
  - assertions: `assertEquals`/`assertSame` (JUnit, kotlin.test), AssertJ,
    Truth and Strikt `assertThat(a).isEqualTo(b)`, Hamcrest, Kotest
    `shouldBe` comparing an expression with itself or two literals, and
    `assertTrue(true)`; an assertion inside `thread { }`, `Thread { }`,
    `GlobalScope.launch/async { }` or `executor.execute { }` (lost async: a
    failure on another thread does not fail the test; a coroutine launched in
    `runBlocking` or `runTest` propagates its failure and is not reported);
  - `@Suppress`, `@file:Suppress`, `@SuppressWarnings`, `//noinspection` and
    `// ktlint-disable` (suppression directives); `active: false` and
    `build.maxIssues` in detekt YAML, `ktlint_* = disabled` and
    `disabled_rules` in `.editorconfig`, `severity="ignore"` in Android
    `lint.xml`, and `suppressWarnings = true`, `allWarningsAsErrors = false`,
    `ignoreFailures = true`, `abortOnError = false` and lint `disable` lists in
    Gradle build files (relaxed configuration);
  - `TODO()`, `throw NotImplementedError()` or an `error(…)`/throw with a
    not-implemented message as a whole body, block or expression (stub);
  - a null check (`== null`, `!= null`, `?.`, `?:`, `!!`) of a parameter or
    local declared with a non-nullable type (type parameters excepted), or of
    a parameter or local `val` after an `if (x == null) return` guard or
    `requireNotNull(x)` in the same block (needless check; the compiler warns
    about the first kind, which is reported because a build may not fail on
    warnings);
  - `System.getenv("K")` (undeclared key; `System.getProperty` reads JVM
    properties, not the environment).
- **Rust** implements 26 of the 30 (no ternary either, and, as in Go, no exceptions or classes: `defensive/useless-catch` and `incomplete/empty-class` are recorded gaps); `defensive/needless-check` is a recorded
  gap (Rust has no null: references are never null and `Option` is
  unwrapped by pattern matching the compiler checks). Nothing is compiled
  or macro-expanded; a crate's targets and module tree come from
  `Cargo.toml` and `mod` declarations. The Rust forms:
  - dead code: a `use` (not `pub use`, a glob or `as _`) whose name nothing
    in the file names, attributes and macro arguments included and a name
    after `::` not counted; a lower-case name (module, function, macro)
    always, a capitalised one only when it resolves to a struct, enum, union
    or type alias of the workspace (an external one may be a trait imported
    for its methods), and never a primitive type's name (`use std::str`);
    an unused `let name`; a statement after `return`, `break`, `continue`,
    `panic!`, `unreachable!`, `todo!` or `unimplemented!` in the same block
    unless either carries an attribute (`#[cfg]` alternatives); a private
    free function or inherent method (no attribute beyond doc, inline, cold,
    must_use, track_caller, lint levels and cfg; not `_`-prefixed; outside
    test code) whose name appears nowhere else in the repository's Rust; a
    `pub(crate)`/`pub(super)`/`pub(in …)` function, or a plain `pub` one in a
    file no library target reaches, that nothing else names (unused export);
  - lost errors: an `Err(_)`/`Err(e)` match arm or `if let Err(..) = x` that
    is empty (advisory when it holds a comment), and `x.ok();` as a statement
    (advisory: `.ok()` is Result's, by name); an `Err` arm that gives a
    constant without reading the error, `.unwrap_or_else(|_| constant)`, and
    `.unwrap_or_default()`/`.unwrap_or(constant)` on `parse()`, `env::var()`
    and other std calls that return a Result (error to success); an `Err`
    handler that only logs (`println!`/`eprintln!`/`dbg!`, the `log` and
    `tracing` macros, a log or logger value) before code that goes on, or
    then returns a constant (log and continue). An arm for a specific error
    (`Err(Kind::NotFound)`) is handled on purpose;
  - dependencies: a `mod name;` with no `name.rs`, `name/mod.rs` or `#[path]`
    file (cfg-gated ones skipped) and a `use crate::`/`self::`/`super::` path
    whose module has no child module, item or word of the next name, when
    it has no glob import (unresolved import); a crate name in a `use` (or,
    in a file without glob imports, in a path) that is no local name, std
    crate, own library or dependency of the governing `Cargo.toml`, with
    dev-dependencies counted in tests, benches, examples and `#[cfg(test)]`
    code and only build-dependencies in a build script, and edition 2015's
    crate-relative paths allowed (undeclared dependency); a normal or build
    dependency no Rust file of its package names, `-sys` crates skipped
    (unused dependency; dev-dependencies are left out, since doctests may
    be their only users);
  - assertions: `assert_eq!(a, a)` and `assert_eq!`/`assert_ne!` of two
    literals, compared as tokens without calls, and `assert!(true)`, in test
    files and test code; a `thread::spawn`, `tokio::spawn` or `task::spawn`
    statement in test code (not a scoped thread, which is joined) whose
    closure asserts or panics while its handle
    is dropped (lost async);
  - `#[allow(..)]`, `#[expect(..)]`, `#![allow(..)]` and either inside
    `#[cfg_attr(.., ..)]`, with their lints and `reason = ".."` or a trailing
    comment (suppression directives; an inner attribute at the top of a file
    covers the file); `[lints.*]`/`[workspace.lints.*]` entries set to
    `allow` in `Cargo.toml`, `clippy.toml` thresholds raised above Clippy's
    defaults, and `-A`/`--allow`(`=`)/`--cap-lints` in `.cargo/config(.toml)`
    `rustflags` (relaxed configuration; `rustfmt.toml` configures formatting,
    not analysis, and is not read);
  - `todo!()`, `unimplemented!()` or `panic!` with a not-implemented message
    as a whole body, or only a TODO comment (stub; `unreachable!()` is not a
    stub: it states that the path cannot happen);
  - `std::env::var`/`var_os` (also `env::var`) and `env!`/`option_env!` with a
    literal key, outside test code (undeclared key).
- **Guardrails** report where analysis is switched off, not defects, and run
  no linter. In change mode the comparison shows what a change newly
  bypassed (introduced) or restored (resolved). A comment's scope is where
  the tool applies it: `//nolint` trailing code covers its line, above the
  package clause the file, else the next declaration or statement;
  `eslint-disable` and `#pragma warning disable` cover a block up to the
  `eslint-enable` or `restore` that turns their rules back on, else the rest
  of the file (the whole file when no code comes before them). Config files
  are read as written: `extends`, presets, flat `eslint.config.js` and YAML
  ESLint configs are not followed, and a `.golangci.yml` whose disable list
  uses anchors, aliases or flow mappings is skipped with a diagnostic. Test
  skips, assertion counts, type escapes (`as any`, `!`) and CI steps are out
  of scope.
- **Declared configuration keys:** the project marks a file complete in the
  CodeEval config (`.codeeval.json` or `--config`), never by a marker in the
  file itself: `"configKeys": {"declarations": [".env.example"]}`. Each file is
  repository-relative, in dotenv format (`KEY=value`, optional `export`). A
  commented-out assignment (`# KEY=value`) declares its key, since example
  files list optional keys that way; any other comment, and a mention in docs
  or code, does not. Without a declaration file, or when one is not in the
  snapshot, the rule is *unavailable*: no findings, and the coverage says so
  rather than that it passed. In a change where it is unavailable on one side
  only (the change adds or removes the declaration file), its findings are not
  compared: none is introduced or resolved, and the coverage says "not
  compared". A finding does not prove the key is missing in
  a deployment, and a declared key may still be unset there. Only literal
  names are read.
- **Change mode:** findings are matched across revisions by rule, file and a
  line-independent key, so pre-existing defects never fail a change. A
  finding in a moved file counts as resolved plus introduced.
- **Defaults:** `--fail-on gate` in change mode. In snapshot mode the
  default is `none` (report only).
- **Not covered:** redundant conditions need types and control flow. Mutation
  testing needs the tests to run, which the read-only rules forbid. Both are
  better left to `tsc --strict`, staticcheck and a mutation tool.
- **Suppressing a false positive:** put a comment on the line or the line
  above: `// codeeval-ignore dead-code/unused-export: kept for the plugin API`.
  It accepts a comma-separated list of rule IDs or categories, and the text
  after `:` is the reason. Suppressed findings are left out of counts and
  comparisons but listed in reports with their reason, so a suppression is
  visible in review. It works in any file that allows comments, such as
  `.golangci.yml` or a `tsconfig.json` (`# codeeval-ignore …`, `// codeeval-ignore …`).
- **Configuration:** `"rules": {"dead-code/unused-export": "off",
  "lost-errors/log-and-continue": "gate"}` turns a rule or a whole category
  off, or gives it another level ([Configuring rules](#configuring-rules));
  `"defects": {"disable": ["dead-code/unused-export"]}` still works. An architecture rule with
  `"only": ["web/src/shared/**"]` (and `"to": ""`) is an allow-list:
  `from` units may depend only on matching units or on units matching
  `from` itself. Allow-lists are enforced by `defects` only; v2 debt still
  reads only `to`.

### Readability items

The readability rules (`mixed-condition`, `nested-ternary`,
`redundant-boolean`, `identical-branches`, `immediate-return`) judge how
code reads, which is a matter of taste, so they are advisory and never fail
a check. They exist to
steer agents: in change mode, `analyze` lists the readability findings a
change introduced in a section of their own, **Readability**, one line per
item with an ID (`[r-…]`), as judgement items are listed. Both stop hooks
hand each one to the agent once at a stop that passes, without blocking,
and list them beside anything that blocks. "Do this first" names them too
(*Name the parts of the condition*, *Unnest the ternary*, *Use the
condition itself*, *Merge the identical branches*, *Return the value
directly*). `codeeval-ignore
readability/<rule>: <reason>` on or above the code keeps it.

What it asks for is a name per group, so the condition reads as one level:

```go
// before: three levels, and the inner && relies on precedence
return paid && (packed || (express && !held)) || express && held

// after
expressReady := express && !held
shippable := paid && (packed || expressReady)
return shippable || express && held
```

Splitting a condition into names it does not mean (`cond1`, `part2`, a
one-line wrapper per operand) is the way to game it. A small predicate
named for the rule it checks is not asked about as a
[`thin-wrapper`](#requires-judgement), since that is the shape this rule
asks for. A predicate named `cond`, `check`, `predicate`, `helper`, `part`,
`step` or the like, with or without a number, still is.

The limits are `defects.mixedCondition.maxDepth` (default 2: a third level
is reported) and `maxNested` (default 2: a third nested group is reported).
Raising either is a relaxation that `guardrails/relaxed-analysis-config`
reports. The defaults were set by measuring every condition that mixes
`&&` and `||` in two repositories and reading samples of each shape. In a
private C# and TypeScript repository of about 6,200 source files: 817
mixed conditions, 606 of them one nested group and 79 two groups; 131
reported. In Legato (Go and TypeScript, `29a388e7`): 549 mixed, 478 with
one group; 40 reported. Two groups, such as
`(l || r) && (t || b)`, mostly read well; a third level or a third group
is where the samples got hard to follow.

`readability/nested-ternary` asks for an if/else with early returns, a
switch, or a name for the inner choice. Its chain limit,
`defects.nestedTernary.maxChain` (default 2), lets a two-way else-if
through: those are most nested ternaries (152 of 210 in Legato, 231 of 334
in the private repository, mostly JSX), while ternaries nested in a
condition or a true branch (35 and 58) and longer chains (23 and 45) are
the ones reported. Raising `maxChain` is a reported relaxation.

### Rules after SonarSource

Seven rules follow SonarSource rules that flag the redundant and leftover
code its study of LLM-written Java found most often among code smells
(dead, unused or redundant code was 15 to 43% of each model's): S2737
(`defensive/useless-catch`), S125 (`comments/commented-out-code`), S1126
and S1125 (`readability/redundant-boolean`), S1871 and S3923
(`readability/identical-branches`), S1488 (`readability/immediate-return`),
S2139 (`lost-errors/log-and-rethrow`) and S2094 (`incomplete/empty-class`).
They are reimplementations on Tree-sitter syntax, not SonarSource's code or
results, and all are advisory: none has a threshold, and none was
calibrated beyond reading what it reports. What they report, by the
rules alone, at the pins the readability limits were measured at:

| Rule | CodeEval | Legato `29a388e7` | Private C#/TS repository |
|---|---|---|---|
| `comments/commented-out-code` | 0 | 0 | 12 |
| `readability/redundant-boolean` | 0 | 1 | 8 |
| `readability/identical-branches` | 3 | 4 | 7 |
| `readability/immediate-return` | 0 | 5 | 147 |
| `defensive/useless-catch` | 0 | 0 | 0 |
| `lost-errors/log-and-rethrow` | 0 | 5 | 21 |
| `incomplete/empty-class` | 0 | 0 | 0 |

CodeEval's three findings were checked against the source (each a real
repeat); elsewhere samples of each rule's findings were checked against
the source and the rest judged from their messages. The false positives
met on the way (Kotlin prose that parses as infix calls, Go package-doc
examples, a sentence's parenthetical, `m["k"] == true` on decoded JSON in
Go and Rust) shaped the limits above and are unit tests now. A count is
how often a shape occurs, not a measure of quality.

## Configuring rules

Every check that produces a finding, a question or debt has a name, and a
project can set its level in a configuration file committed in the
repository, `.codeeval.json` at its root, much as an ESLint config sets rule
severities. With no such file, and no `--config`, everything behaves as it
always has: the same results, levels and configuration hash.

```bash
codeeval rules [--repo .] [--rev HEAD] [--config FILE] [--no-repo-config]
```

`codeeval rules` lists every name with its default level, its effective
level and what set it (`default`, the repository's file at a commit, or a
`--config` file), then the defect rules by language.

| Names | Levels | Default |
|---|---|---|
| Defect rules (`lost-errors/log-and-continue`, ...); a category (`dead-code`) names all of its rules | `off`, `advisory`, `gate` | the rule's severity |
| `judgement/<detector>` (`judgement/thin-wrapper`, ...); `judgement` names all of them | `off`, `advisory` | `advisory` |
| `debt/complexity`, `debt/parameters`, `debt/length`, `debt/duplication`, `debt/architecture`; `debt` names all of them | `off`, `on` | `on` |

```json
{
  "configVersion": 1,
  "rules": {
    "lost-errors/log-and-continue": "gate",
    "dead-code/unused-export": "off",
    "comments": "off",
    "comments/change-narration": "advisory",
    "guardrails/relaxed-analysis-config": "gate",
    "judgement/thin-wrapper": "off",
    "debt/length": "off"
  },
  "defects": {"disable": ["incomplete/stub-body"], "mixedCondition": {"maxDepth": 2, "maxNested": 2}, "nestedTernary": {"maxChain": 2}},
  "judgement": {"disable": ["unused-option"], "movedCode": {"similarity": 0.9}},
  "complexity": {"hotspotCognitive": 20},
  "duplication": {"minTokens": 50},
  "exclude": ["gen/**"],
  "architecture": {"rules": [{"name": "store must not depend on cli", "from": "internal/store/**", "to": "internal/cli/**"}]},
  "configKeys": {"declarations": [".env.example"]},
  "tally": {"enabled": true}
}
```

This promotes log-and-continue to a gate (a change that adds one fails),
turns unused exports off, turns the comment rules off except
`change-narration` (a name wins over its category), makes relaxed analysis
configuration a gate (see below), turns the thin-wrapper question and
length debt off, and keeps the thresholds and other sections as they have
always worked (they are documented under
[Configuration](#configuration) and [Requires judgement](#requires-judgement)).

- **Defect rules:** `off` disables the rule (its coverage says
  `disabled`). `gate` or `advisory` gives every finding of the rule that
  level, including findings an implementation would have lowered to
  advisory; the report shows `gate (default advisory)` and JSON
  `defaultSeverity`. A change fails on introduced gate findings, so a
  promoted rule can fail it and a demoted one cannot.
- **Judgement detectors:** `off` or `advisory`. `gate` is refused: a
  question must never fail a check.
- **Debt components:** `off` removes the component from v2 debt
  everywhere alike: it is not measured, so it is in no total, module,
  delta, step, factor or action, modules still sum to the codebase and
  steps still telescope. Measurements that are not debt stay (a hotspot is
  still counted). Gates computed from the component pass; the gate on
  cognitive growth in existing callables is not debt and still applies.
  Reports list the components that are off (`debtOff`).
- **`defects.disable` and `judgement.disable`** keep working: each entry
  is the level `off` for that name (`judgement.disable` takes bare
  detector names). Within one file a name may not get two levels
  (`rules` saying `gate` and `defects.disable` listing it is an error).
- **Unknown names** are an error that names the nearest known ones:
  `unknown check "dead-code/unused-imports"; nearest: "dead-code/unused-import", ...`.
  Thresholds stay in their sections (`complexity`, `duplication`,
  `judgement`).

**Where the file is read from.** Through Git (`ls-tree`, then `cat-file`),
never from the working tree, at the revision under evaluation:

| Command | `.codeeval.json` from |
|---|---|
| `--rev R` (score, explain, graph, defects, analyze) | `R` |
| `--base A --target B` or `--base A --working-tree` (check, analyze, defects, score, attribution) | the base `A`, never the target or the working tree |
| `serve` | `--target` (default `HEAD`): the dashboard measures its whole history with one configuration |
| `rules` | `--rev` (default `HEAD`) |
| any of the above with `--config-rev REV` | `REV` (the hooks pass the merge-base with the default branch) |

A change therefore cannot relax the check that judges it: an agent that
turns a rule off in its own change is still judged by the rule, and the
edit takes effect only once it is merged into the base. The report says
which configuration it used, and when the target's file differs from the
base's:

> **Configuration:** built-in defaults, then `.codeeval.json` from `098042232a71` (blob `d4643760c8c3`)
>
> **Configuration edited:** the change changes `.codeeval.json`; that takes effect only after it is merged. This check used the base's configuration.

With `--config-rev` the report also says where it was read, and the note
compares the target's file with that revision's:

> **Configuration revision:** `.codeeval.json` is read at `origin/main` (`5e0c6794f1aa`) (`--config-rev`)

JSON reports carry the same as `config` (`files`, each with `source`,
`path`, `commit`, `blob`; `revision` with `ref`, `commit` and `found`,
only with `--config-rev`; `note`), omitted with the defaults alone. When the
edited file is not valid the note says so, since every check would fail
once it is merged.

**Precedence.** Built-in defaults, then the repository's file, then a
`--config` file (or `CODEEVAL_CONFIG` in the hooks); `--no-repo-config`
leaves the repository's file out. Each file is laid over the one below it
as a single file has always been laid over the defaults: a value it sets
replaces the one below; objects merge key by key, so a `--config` file
that sets `complexity.maxLines` keeps the repository's
`complexity.hotspotCognitive`; lists (`exclude`, `architecture.rules`,
`defects.disable`, `judgement.disable`, `judgement.accept`,
`configKeys.declarations`) replace the list below whole; `rules` merges
name by name. For a level, a name beats its category whichever file sets
them, and for the same name the upper file wins: the repository's
`"dead-code/unused-export": "gate"` stands against a `--config`
`"dead-code": "off"`, which turns the rest of `dead-code` off. The
configuration hash covers the merged result.

**The file is untrusted data.** Only a regular file at the root of at most
64 KiB is read (a symlink, submodule or directory there is an error), it
is strict JSON (no comments or trailing commas), unknown keys and names
are refused, paths in it must stay inside the repository, and nothing in it
is run. An invalid file fails every command that reads it (exit 4, with the
file and the commit; an invalid `--config` file is exit 1) rather than
falling back to the defaults: a broken
file must neither quietly disable the checks a project set to gate nor
quietly bring back checks it turned off, and a loud failure is what gets it
fixed. `--no-repo-config` runs without it.

**Relaxing is reported.** `guardrails/relaxed-analysis-config` reads
`.codeeval.json` too: each check turned off or set below its default
level (as it takes effect: a category setting that named settings
override relaxes only the checks it still decides, and names them), each threshold moved in the direction that reports less (a higher
`complexity.hotspotCognitive`, a lower `judgement.thinWrapper.maxStatements`),
each excluded path and each accepted judgement pattern is a finding,
compared with the built-in defaults and keyed by the setting and its value
(not its line), and an invalid file is one too. In a change, a newly
relaxed setting is *introduced*. It runs in the quick tier when the file
changed. It is advisory; a project that wants a relaxation decided on before
it lands sets it to `gate`, as in the example, and then a change that
relaxes the file fails its check (the hooks block on it once).

**In the hooks.** A hook's base can move with the agent's own commits (the
Claude Code hook moves it at each stop that passes), so the hooks read the
file from the merge-base with the default branch instead (`--config-rev`;
see [Legato managed hook](#legato-managed-hook)): a relaxation the agent
commits applies only once it is on the default branch. An invalid file
there is exit 4, on which both hooks block every stop rather than treat it
as "could not check", so committing a broken file cannot switch them off.
A file that is invalid only in the change is a finding, as above.

**What this does not stop.** Once a relaxation is on the default branch it
applies, by design; it is reported when it is made (the finding above, and
the edit note), and a gate on `guardrails/relaxed-analysis-config` blocks
the stop that makes it. A repository without a default branch the hooks
recognise reads the file from the session's start, so a relaxation
committed during a session applies to the next session. `codeeval` run by
hand with `--base` uses the base's file unless given `--config-rev`.

## Votes: was a check useful?

```bash
codeeval vote [--repo PATH] [--config FILE] [--no-repo-config] [--config-rev REV] <check> up|down --reason "text" [--finding REF]
codeeval vote --enabled [--repo PATH] [config flags]   # exit 0 when the tally is on, 1 when off
```

**The tally is off unless the configuration turns it on:**

```json
{"configVersion": 1, "tally": {"enabled": true}}
```

in `.codeeval.json` or a `--config` file. Turning it on is not a
relaxation, and the section is left out of the configuration hash while it
is off. Off, `vote` records nothing and exits 1 with one line saying so and
how to turn it on, `analyze --tally` writes nothing and creates no folder,
and the hooks do not mention voting; `codeeval votes` and the dashboard
still show whatever the files hold, and say that the tally is off. Which
configuration decides: for `analyze`, the one the run uses (the hooks'
`--config-rev`, so for them the default branch's file); for `vote` and
`votes`, `.codeeval.json` at `HEAD` (or `--config-rev`) and `--config`, as
for `codeeval rules`. The hooks ask `codeeval vote --enabled` with their
configuration revision, and only while they have not yet mentioned voting.

An agent (or a person) records whether a check helped: `up` when it found
something worth fixing, `down` when it was noise. A vote **changes nothing
by itself**: no check reads votes. They feed a tally the repository's owner
reads, who may then change a level in `.codeeval.json`.

- **`<check>`** is a check's name as `codeeval rules` lists it
  (`lost-errors/log-and-continue`, `judgement/thin-wrapper`,
  `debt/complexity`); a category is refused, and an unknown name is an
  error naming the nearest ones, as in the configuration.
- **`--reason`** is required; at most 500 bytes are kept. **`--finding`**
  is free text saying what the vote is about: a judgement item id
  (`j-1a2b3c4d`) or `file:line` (at most 200 bytes).
- **Where:** one JSON line appended to `codeeval/votes.jsonl` in the
  common git directory, so every worktree of a clone shares one tally with
  nothing to sync. The line is written in one append, so concurrent votes
  never interleave:

  ```json
  {"v":1,"check":"judgement/thin-wrapper","vote":"down","reason":"a named constructor","finding":"j-1a2b3c4d","commit":"<HEAD>","time":"2026-12-01T10:00:00Z","session":"<id>","model":"claude-opus-5-5","harness":"claude-code"}
  ```

  `session` is `CLAUDE_CODE_SESSION_ID`, else `LEGATO_EXECUTION_ID`, else
  empty; `model` and `harness` are `AGENT_MODEL` and `AGENT_HARNESS`, as for
  [provenance notes](#attribution-by-model-harness-and-workflow). No file
  content is stored, only what the voter typed.
- **Separate clones** keep separate tallies: syncing them is out of scope.
  Git notes on a dedicated ref, as provenance uses, would be the way.

**What was done, not only said.** Votes are opinions. Each time a hook runs
its check it also records what the check raised: `analyze --tally SESSION`
(change mode, `--checks all` or `quick`) appends one line per run to
`codeeval/raised.jsonl` beside the votes, and nothing without the option. It
records after the report is written and the exit code decided, and only to
a regular file in a real directory: a symlink, FIFO, device or directory in
its place is refused at once, on stderr, and never changes the verdict
(readers refuse them too):

```json
{"v":2,"session":"<id>","time":"2026-12-01T10:00:00Z","base":"<commit>",
 "checks":"quick","scope":["svc"],"config":"a656fa0ae8e4c954",
 "skipped":["dead-code/unused-export","dead-code/unused-private-function@go"],
 "raised":[{"check":"debt/complexity","key":"cog:svc/a.go:Handle","file":"svc/a.go","lang":"go"},{"check":"lost-errors/empty-handler","key":"svc/a.go|Handle|empty-if:err","file":"svc/a.go","lang":"go"},{"check":"judgement/thin-wrapper","key":"svc/a.go|newX","file":"svc/a.go","lang":"go","id":"j-1a2b3c4d"}],
 "suppressed":[{"check":"lost-errors/empty-handler","key":"svc/b.go|Close|empty-if:err","file":"svc/b.go","lang":"go"}]}
```

`checks`, `scope` (`--path`, left out for everything) and `config` (the
configuration hash) say what the run evaluated, and `skipped` the checks it
did not (off, deferred to the other tier, unavailable): a name, or
`name@language` where it evaluated the rule in other languages. Version 1
lines, which say none of this, are read as runs that evaluated everything.

`raised` is every introduced or worsened debt factor (named
`debt/<component>`, keyed by its identity), introduced defect finding (its
rule, keyed by file and finding key) and judgement item (one per detector,
keyed by file and symbol, with its id), before any `--top` cut;
`suppressed` is the findings silenced by `codeeval-ignore` and the accepted
judgement items. No key holds a line number, so an item that moves is the
same item. The Claude Code hook records under its session id, the Legato
hook under `LEGATO_EXECUTION_ID` (else the session id Legato passes).

What became of each item is worked out when reading, per session, from the
runs after the last one that raised it:
- **kept:** the session's last run still raises it, or it went away when
  the base moved on (the Claude Code hook moves its base at a stop that
  passes, so the item was in a commit a check passed with);
- **suppressed:** a later run lists it as suppressed or accepted;
- **fixed:** a later run with the same base and configuration evaluated
  its check, over its file and in its language, and did not raise it;
- **not rechecked:** it went away, but no later run evaluated it before
  the session ended or the base moved (a quick run after an all run, a
  `--path` without its file, a configuration change). The suggestions
  leave these out.

Limits: *fixed* means gone, not repaired; deleting the code fixes it too. A session that ends abruptly, or is
still running, counts what its last run raised as *kept*. An item fixed in
the same stop as the base moved on counts as *kept*. Items are matched by
key, so a rename is a new item.

**Reading the tally.**

```bash
codeeval votes [--repo PATH] [--format md|json] [--since DATE]
```

One row per check that was raised or voted on, sorted by items raised
(most first) then name: raised, fixed, kept, suppressed, not rechecked, up votes, down
votes, distinct sessions that voted (votes without a session are not
counted) and the two most recent reasons. *Raised* counts items once per
session, however many stops raised them. `--since` (a date, midnight UTC,
or an RFC 3339 time, compared at the precision given and repeated as given)
keeps the votes and runs from then on. The output
depends only on the two files; JSON is `codeeval.votes/v1`, with the
thresholds and the number of lines skipped as not valid.

Below the table come **suggestions for a person, never applied**:

| Suggestion | When | Constant |
|---|---|---|
| `"rules": {"<check>": "off"}` | raised at least 10 times and never fixed (items not rechecked do not count) | `tally.OffRaised` |
| `"rules": {"<check>": "off"}` | down votes from at least 3 distinct sessions and no up votes | `tally.OffDownSessions` |
| `"rules": {"<check>": "gate"}` | a defect rule advisory by default, raised at least 5 times and fixed every time | `tally.PromoteRaised` |

The promotion compares with the built-in default, not `.codeeval.json`, so
the output depends on the files alone; skip it for a rule the file already
gates.

**What an agent could do to the tally, and why no check changes.** An
agent can vote as often as it likes, under any reason, vote down a check
that keeps catching it, or run `analyze --tally` with made-up sessions; it
can write the files directly, since they are in `.git`. Each of these moves
numbers a person reads, nothing else: no check, level, hook or exit code
reads either file, and a suggestion is text. Levels change only when a
person edits `.codeeval.json`, and the hooks read that from the default
branch. Down votes count sessions, not votes, so one session voting ten
times is one; the session is self-reported, though, and the reasons show
who said what.

## Near-miss and fragment duplication (`clones/v1`, unscored)

v2 duplication debt counts only whole callables with identical structure
(exact, or with identifiers and literals renamed). `codeeval analyze` also
reports two kinds of duplication that this misses:
- **Near-miss clones:** callables whose abstracted token sequences
  (identifiers → ID, literals → LIT, no comments) are similar but not
  identical. The threshold is `duplication.nearThreshold` (default 0.85) on
  2·LCS/(|a|+|b|), and both callables must be ≥ `minTokens`. Candidates come
  from MinHash/LSH and every pair is verified exactly. This catches renamed
  copies where a statement was added, removed or changed.
- **Fragment clones:** a run of ≥ max(50, `minTokens`) identical abstracted
  tokens shared by two different callables, or by two non-overlapping places
  in one. This catches a copied block inside otherwise different code. Runs
  made of a short repeated unit (table rows, a list of calls) are dropped.

In change mode only the pairs the change introduced are listed (matched by
callable names, not lines). These pairs are not part of v2 debt.
Folding them into debt would be a new scoring version, after calibration.
Similar structure is not always a copy: parallel per-language
implementations and small boilerplate functions also match.

## Legato plugin

[Legato](https://github.com/cpave3/legato)'s plugins add a button to an
agent's view that opens a page in a large window. CodeEval's shows the
report on what the agent changed:

```bash
codeeval plugin install --tool legato [--dir DIR] [--copy] [--bin PATH] [--dry-run]
codeeval plugin uninstall --tool legato [--dir DIR]
```

- **Install** works as the [managed hook's](#legato-managed-hook) does: it
  writes `PLUGIN.yaml`, `run.sh` and `index.html` to
  `~/.legato/plugins/codeeval`, or, for a release that
  `~/.local/share/codeeval/current` leads to, links that folder to the
  release's `legato-plugin/`, so moving `current` upgrades it (`--copy`
  writes files). `PLUGIN.yaml` requires the release's folder (or the
  binary, or `--bin`) and `git`; a folder CodeEval did not write is left
  alone. When Legato's `plugins.dir` has moved, pass `--dir <folder>/codeeval`.
  Settings › Agents › Plugins turns it off.
- **On demand only.** Opening the window shows the latest report kept for the
  task (its range, checks and when it ran) and runs nothing. **Run on latest
  commit** analyses from where the branch left its base (Legato's agent
  context) to its tip, or to the working tree with **Include uncommitted
  changes**. **Choose range…** runs on a range of the agent's commits.
  **All checks** is `analyze`'s default; **Quick** is what the hook runs.
- **The report** is `codeeval analyze --format json`, shown with the
  dashboard's parts: the verdict (failed gates, introduced gate defects), the
  headline numbers, and tabs for Do this first, debt items, defects,
  judgement, near-duplication, files and gates. Only the latest run is kept
  (Legato's plugin values, per task), without the rule list and coverage.
- **The sandbox.** Legato runs the action in a sandbox of its own: the work
  tree read-only, no network, none of your environment, and a `/tmp` that goes
  when it ends, so the index cache does too and every run is cold (about 5 s
  for this repository). It needs `bwrap`. When `run.sh` finds no binary it
  exits 127 and the page says how to install one.
- **The stop hook's results** are not shown: the hook keeps them in its Legato
  state folder, which a plugin's sandbox does not see.

The page is built from the dashboard's sources (`src/plugin/`) into one
self-contained file, `integrations/legato-plugin/index.html`, which is
committed and embedded: `task web:plugin` rebuilds it (see [Changing the
dashboard page](#changing-the-dashboard-page)).

## Dashboard: quality over time (`codeeval serve`)

```bash
codeeval serve                                  # this checkout: the whole first-parent history of HEAD
codeeval serve ../other-repo                    # another checkout
codeeval serve --last 100                       # measure the newest 100 commits (default 50)
codeeval serve --since 2026-10-01 --until 2026-10-31   # measure a date range
codeeval serve --base v1.0 --target main --addr 127.0.0.1:8765
```

It serves a page built into the binary (no external scripts, fonts or
Node at run time) on a loopback address; other addresses are refused.

The page shows the current model: debt in its five components
(complexity, which is cognitive complexity above the hotspot threshold;
parameters; length; duplication; architecture), hotspots by cognitive
complexity, and no overall score. The **history strip** at the top
lists every commit, which is cheap even for thousands. Only a **window** is
measured: the newest 50 by default (`--last`, `--since`/`--until`). You can
move it from the page by dragging across the strip, or with the "last N" and
date controls. Measured commits are cached, so moving back costs nothing.
Charts, the stepper and the group table cover the window. Measuring runs
in two phases:
- **Fast phase:** v2 metrics and step sizes for the whole window. On
  Legato (3,248 files) a 20-commit window has its charts in about 10 s.
- **Detail phase** (opt-in: `--defects`, `--near-duplication`): defect
  rules and near-duplication for every commit in the window. This phase
  shares a content cache, so a file unchanged since an earlier commit is
  not re-checked. The first commit takes about 40 s, and later ones about
  5 s. Without these flags, defects are checked **on demand**, one commit
  at a time (below).

Graph requests are answered in under half a second even while the detail
phase runs. Metrics are computed in the background, **newest commit first**, so the recent end of a long history is
ready first. That takes about 4 s per commit on this repository. A commit's
step changes (changed lines, defects introduced and resolved) appear once
its parent has been measured.
The page has five views (tabs), the first four for the commit chosen in the header's
**Commit** menu (searchable; picking a commit outside the window moves the
window there). The commit is kept in the URL (`?commit=SHA`), so a view can
be linked. ← and → step through commits and space plays, on every view.
Light and dark themes follow the system, or the header's toggle.

- **Overview:** the commit's totals (debt and its change, debt per kLOC,
  hotspots, how much source was measured), the *Fix first* list of
  the largest debt items, debt by component, debt over the window, what
  changed in this commit (modules and functions whose debt rose, fell,
  appeared or went), languages not measured, and the modules with the most
  debt, each linking to its folder report.
- **Modules** (`/modules/PATH`): the structure treemap beside that folder's
  report.
  - Every module is a tile inside its parent folders. Single-child folder
    chains merge, and a folder holding one module is that module's tile.
    Click a box to open it; the breadcrumb goes back up.
  - Area is source lines (or debt); colour is debt per kLOC (or the
    dominant debt component). ↻ marks a module in an import cycle or
    breaking a rule.
  - Outlines mark modules whose debt rose (red) or fell (green) since the
    previous commit, and new ones (blue).
  - The **folder report** holds the same analysis as
    `codeeval explain --rev SHA --path DIR --top 0`: debt, debt per kLOC
    against the repository's, hotspots, debt by component, how concentrated
    the debt is, debt per subfolder (click one to open it), and every item
    grouped by severity band (critical, high, medium, low; the two worst
    open) with its metrics, related code, remediation steps and a *Copy as
    agent prompt* button.
  - Under the map, every item of the folder in a sortable, filterable table
    (virtualised, so tens of thousands of rows stay fast), and the same
    items rolled up per file.
  - **Defect findings**, grouped by rule with gate rules first (below).
- **Changes:** the history and the measured window.
  - The **history strip** colours every commit by its provenance group;
    drag across it to choose the window, or use *Last N* or a date range.
  - The **commit panel**: subject, author, provenance, deltas against the
    previous commit, the stepper (◀ ▶, slider, Play) and the defect check.
  - **Debt change per commit**, stacked by component (the steps sum to the
    net change).
  - **Metrics by commit:** v2 debt by component, debt/kLOC, hotspots
    and size (plus defect findings and near-duplication pairs with the flags
    above). Points are coloured by the provenance group chosen beside them.
- **Graph:**
  - **Dependencies:** who uses what. Modules are grouped by project or
    package (`.csproj`, `package.json`, `go.mod`; otherwise the top folder),
    with one arrow per pair of groups that import each other, thicker for
    more imports. The layout is layered, so each group sits above what it
    uses; groups in a cycle share a row, joined by red arrows. Click a group
    for what it uses and what uses it, with import counts and sample import
    lines; double-click or *Expand* opens it into subfolders, *Collapse all*
    resets.
  - **Network:** a force layout of modules and the functions with the most
    debt, pulled together by imports and clone links. Click a module for its
    debt by component, size, density, hotspots and costliest functions, or a
    function for where its debt comes from (for example cognitive complexity
    22 > 15 gives 7 complexity points; 6 parameters > 4 gives 4) and its
    clone partners. Hovering or selecting a node keeps only
    its imports and importers.
  - Functions keep their identity across commits by file and name, so a
    function that only moved is not shown as removed and added.
- **On-demand defects:** without `--defects`, the commit panel and each
  folder report offer *Check defects for this commit*. The rules run once
  for the whole commit (cross-file rules need it): about 30 s the first time
  on a large repository, under a second on this one. Every folder report of
  that commit then filters the kept result instantly, and the commit panel
  shows the gate and advisory totals. The last 16 checked commits are kept.
- **Checks** (`/checks`): the repository's tally, as `codeeval votes`
  reads it ([Votes](#votes-was-a-check-useful)): per check, items raised,
  fixed, kept and suppressed (a bar), up and down votes and voting
  sessions; click a check for its recent reasons and its suggestion; then
  the suggestions, never applied, with their thresholds. It reads the two
  files at each refresh and writes nothing.
- **About** (the ⓘ button): versions, how each debt component is computed
  from the configured thresholds and weights, and the limits of the numbers.
- **Group table:** step changes summed by provenance group (`--group-by` as
  checkboxes: model, harness and any `Agent-<Key>` metadata; model and harness by default). As with
  `attribution`, this is observational, not causal.

`--defects` and `--near-duplication` chart those checks for every commit in
the window. Both are off by default because they are slow per commit.

### Changing the dashboard page

The page is a Vite + React + TypeScript app in `internal/dashboard/web`
(charts: Apache ECharts; graphs: Sigma.js on graphology). Its build,
`internal/dashboard/web/dist`, is committed and embedded with `go:embed`,
so `go build` needs no Node and the pinned, offline build above is
unchanged. To change the page you need Node 22+ and pnpm:

```bash
task web:install   # once
task web:dev       # API on :8765 from this checkout, page with hot reload on http://127.0.0.1:5173
task web:check     # type check, lint, unit tests
task web:build     # rebuild dist/, then commit it with the sources
task web:plugin    # rebuild the Legato plugin's page (integrations/legato-plugin/index.html)
```

CI fails if the committed `dist` or plugin page is not what the sources build.

## Attribution by model, harness and workflow

Commits can declare what made them with git trailers. `Agent-Model:` and
`Agent-Harness:` are the standard fields (a bare `Agent:` from 0.4–0.6 is
read as the model); any `Agent-<Key>:` is free-form
metadata, such as `Agent-Workflow: proposal-stack@2`. Commits that are
already made can be annotated with notes in `refs/notes/agent-provenance`.
`codeeval attribution` groups first-parent step deltas by those fields. The
format, the `commit-msg` hook template and the reading rules are in
[integrations/git/](integrations/git/README.md). The comparison is
observational: groups differ in tasks, so differences are leads, not
effects.

## Languages

| Language | Status |
|---|---|
| Go | Supported: Tree-sitter adapter with symbols, complexity, fingerprints, package import graph (via the nearest `go.mod`) and name-based references |
| TypeScript (`.ts`, `.tsx`, `.mts`, `.cts`) | Supported (since 0.2.0): Tree-sitter adapter (TSX grammar with TypeScript fallback) with functions, classes/methods, interfaces/types/enums and top-level arrow-function components/hooks; complexity; fingerprints; a directory-level import graph resolved via relative specifiers, `tsconfig` `paths` and workspace package names; name-based references |
| C# (`.cs`) | Supported (since 0.8.0): Tree-sitter adapter (tree-sitter-c-sharp v0.23.5) with classes/structs/records/interfaces/enums (nested as Outer.Inner); methods, constructors, destructors, operators and properties/indexers with bodies; complexity (if/loops/switch sections/switch-expression arms/catch/ternary/&&/\|\|/??; lambdas and local functions count toward the enclosing member); fingerprints; a directory graph in which a `using` links only to the directories of that namespace that declare a type (or extension method) the file references, and only within its project or towards projects it references (`.csproj` `ProjectReference`, transitive), so an unused `using` adds no edge and impossible cross-project cycles cannot appear; name-based references. Defect rules: 23 of 30 (see `codeeval rules`) |
| Kotlin (`.kt`, `.kts`) | Supported: Tree-sitter adapter (tree-sitter-kotlin v1.1.0) with classes (data, sealed, enum, value, annotation, inner), interfaces, objects, companion objects and type aliases (nested as Outer.Inner); functions, member and extension functions (an extension's container is its receiver), secondary constructors, init blocks and properties with accessor bodies; cognitive complexity (`when` counts once, as a switch; labelled `break`/`continue` add 1, `return@label` does not; an `else` that is an expression, `if (c) a else b`, adds nothing, as in SonarSource's Kotlin implementation; `?:` and `?.` add nothing); parameters without the extension receiver, default-valued ones counted; fingerprints; a directory graph from `package` and imports resolved to the directories of the repository's packages that declare the imported name, and same-package names used across directories, restricted to a Gradle module or the modules it depends on (`project(":x")` outside comments, test configurations and test source sets; transitive); name-based references, `$name` templates included. Tests: Gradle test source sets and `*Test.kt`, `*Tests.kt`, `*Spec.kt`. Known gaps: Java sources are not read; `fun interface` and a one-line body holding a property are grammar parse errors. Defect rules: 27 of 30 |
| Rust (`.rs`) | Supported: Tree-sitter adapter (tree-sitter-rust v0.24.2) with free functions, impl methods and trait default methods, structs, enums, unions, traits and type aliases (items of an inline `mod x {}` named `x.Item`; trait impl methods under `<Type as Trait>`; `#[cfg]` variants of one item kept apart by their predicate); cognitive complexity (`if`/`if let`/`else`, `match` once, loops, `let`-`else`, runs of `&&`/`||`, labelled `break`/`continue`, direct recursion; closures and nested `fn`s nest; `?` is free; macro arguments are token trees and add nothing); parameters without `self`; fingerprints; a module-file graph from `use` declarations and `crate::`/`self::`/`super::`/crate-name paths, resolved through each Cargo target's `mod` tree (`#[path]` read, `pub use` re-exports followed) and across workspace crates a package depends on by path or workspace dependency; `mod` declarations are structure, not edges; name-based references, `{name}` format arguments included. Tests: `tests/`, `benches/`, `*_test.rs`, `tests.rs`, and inside source files every item under a cfg that requires test (`#[cfg(test)]`, `all(test, …)`; not `feature = "test"` or `any(test, unix)`) and every `#[test]`/`#[tokio::test]`-style function, which produce no symbols, references or imports. Defect rules: 26 of 30 |
| JS, Python, Swift, Java, SQL, shell | Recognised and counted as unsupported coverage |

The Go adapter does not type-check, resolve interface dispatch or build a call
graph, and it indexes all build-tag variants together. The TypeScript adapter
does not type-check either. It measures inner callbacks as part of the
enclosing callable (as Go func literals are), so React components with many
inline handlers and JSX conditionals score high. Its graph units are
directories, where cycles are legal. It does not follow node_modules, package
`exports` maps or re-export chains. These limits are also written into every
report. Cognitive counts are not directly comparable across languages.

The Rust adapter does not type-check, expand macros or evaluate `cfg`
predicates: every cfg variant is indexed, code inside macro arguments counts
only as names, and modules declared through macros (`cfg_if!`) or files
pulled in with `include!` are not followed. Its units are module files
(`foo.rs`, `foo/mod.rs`, `lib.rs`), as the compiler's are; module cycles
inside a crate are legal and show coupling, and a crate root that
re-exports (`pub use`) is linked to what it re-exports, while a `use` of the
re-exported name is followed to the module that declares it, hop by hop,
with each binding's visibility (`pub`, `pub(crate)`, `pub(super)`,
`pub(in …)`, private) checked from the module that names the path; a glob of
an enum brings in its variants. Where that leaves a name open (two globs
bring it in, two enum globs might, a re-export cycle), the edge stops at
the re-exporting module: a true, less precise edge, never a guessed one. Constants,
statics and `macro_rules!` are not symbols. Code reached only from inline
`#[cfg(test)]` modules counts as unreferenced.

Adding TypeScript changes what a report covers. Reports from 0.2.0 on
repositories with TypeScript are not comparable to 0.1.0 Go-only reports;
`tool.version` records which one produced a report.

## Extending

The CLI has no `switch` over languages. Adapters and defect rules are each
registered in one place. The language registration contract is tested in
`internal/engine/contract_test.go`: a toy language is added through the
public registry and is indexed, measured for the capabilities it declares
and counted in coverage without touching existing code.

### Add a language

`internal/lang/typescript/` is the most complete reference adapter (two
grammars, tsconfig/workspace resolution, callback-inclusive complexity).

1. Create `internal/lang/<name>/` and implement `lang.Adapter`
   (`internal/lang/lang.go`):
   - `ID`, `Version` (part of the parse-cache key) and `Extensions`
   - `Capabilities()`: declare only what you really extract, with a note on
     fidelity (`symbols`, `complexity`, `fingerprints`, `dependencies`,
     `references`)
   - `Limits()`: what you deliberately do not resolve
   - `IsTestPath`, `PackageOf`: the unit used for symbol identity and graph
     nodes (a directory for Go; a module file or a project for TS/C#)
   - `Parse(src) → model.ParsedFile`: symbols with ranges, metrics,
     fingerprints (feed tokens into `lang/fingerprint.Builder`), imports and
     refs. Report syntax errors in `ParseErrors`; don't return an error for
     them
   - `BuildGraph(GraphInput)`: resolve only what you can. The TS adapter
     reads `tsconfig.json` paths and workspace `package.json` names; C#
     would read `.csproj` `ProjectReference` and namespaces
2. Register it in `internal/languages/languages.go`. Its `Register` call
   supersedes the existing `Declare` entry for the same extensions.
3. Add a fixture scenario under `testdata/fixtures/` and assertions in
   `e2e/`.

Scoring needs no change. What needs a capability your adapter lacks does not
measure your files, and coverage says so.

### Add a defect rule

Rules are defined once and implemented per language, so a rule can start in
one language and gain others later.

1. Define it in `internal/rules/catalog/catalog.go`: ID `<category>/<name>`,
   severity (`gate` = provable, `advisory` = needs a human), summary and
   limits.
2. Implement it per language as a `rules.Impl{Rule, Note, Check}`. Put it in
   `internal/rules/golang/` and `internal/rules/typescript/` and add it to
   that package's `Register` list. A check that needs only the dependency
   graph goes in `internal/rules/generic/`. `Check(ctx)` gets the language's
   files with their Tree-sitter trees, all snapshot paths, a file reader, the
   graph and the config. It calls `ctx.Report(Finding{File, Line, Key,
   Message})`. The `Key` must not contain line numbers. Shared values (a
   resolver, parsed manifests) go through `ctx.Memo`.
3. Test it with `internal/rules/rulestest.Run` on in-memory sources, and add
   the defect to `testdata/fixtures/defects/bad`.
   `TestDefectsEveryRuleAndLanguageDetects` requires every rule × language
   pair to fire there. `internal/rules/all` fails when a rule lacks a
   language without a recorded reason (`knownGaps`).

A new language adapter gets rules by implementing `lang.SyntaxParser` and
adding a `internal/rules/<lang>` package to `internal/rules/all`.

### Add a judgement detector

A question about a change's shape (not a defect, not debt) is a detector in
`internal/judgement`: a function from the change to the callables it asks
about, a constant name in `internal/config/judgement.go`, a question in
`questions`, and an entry in `detectors` and `order`. It is then a named
check (`judgement/<name>`) that `codeeval rules` lists, `.codeeval.json`
can level, `accepted` patterns can silence and the tally counts. Give it a
positive case and a near miss in `testdata/fixtures/judgement-*` or in an
e2e test.

### Configuration

```json
{
  "configVersion": 1,
  "exclude": ["gen/**"],
  "duplication": {"minTokens": 40, "nearThreshold": 0.85, "includeTests": false},
  "complexity": {"hotspotCognitive": 15, "maxParameters": 4, "maxLines": 80},
  "architecture": {"rules": [
    {"name": "store must not depend on presentation", "from": "internal/store/**", "to": "internal/cli/**"},
    {"name": "lib allow-list", "from": "web/src/lib/**", "to": "", "only": ["web/src/shared/**"]}
  ]},
  "defects": {"disable": []},
  "configKeys": {"declarations": [".env.example"]},
  "tally": {"enabled": false}
}
```

The same keys, plus `rules` (levels of named checks), go in a
`.codeeval.json` at the repository's root, read from the revision under
evaluation; a `--config` file is laid over it. See
[Configuring rules](#configuring-rules) for the levels, where the file is
read from and how the two are merged.

scoring/v1's keys (`degradeAt` and `significantDegradeAt` in `duplication`
and `complexity`, `scope.formattingOnlyChurnAt`) are still accepted and
ignored, so existing files keep loading; they stay in the defaults so that
configuration hashes do not change.

Each report records a hash of the effective config and the
`scoringVersion` (`scoring/v2-experimental`). The `defects`, `configKeys`, `rules`, `map` and
[`judgement`](#requires-judgement) sections and `only` lists are
omitted from the hash when empty or absent, so hashes of earlier
configurations are unchanged. Reports also name the configuration files
used (`config`), which is left out when there are none.

## Fixtures and evidence

### Fixtures

`testdata/fixtures/` holds paired scenarios. Both variants of a pair
implement the same behaviour and pass the same tests (the e2e suite runs
`go test` in each variant), but they differ in quality. What `check` says
about each (asserted in `e2e/change_test.go` and `e2e/carried_test.go`):

| Pair | Better variant | Worse variant |
|---|---|---|
| reuse | reuses `text.Slugify`: nothing introduced | private structural copy: a duplication factor introduced, citing both copies at their declarations |
| consolidate | deletes both copies: the clone group is improved (base-side evidence) | leaves both copies: the group worsens to 3 members, and `dead-code/unused-private-function` reports both orphans |
| complexity | extracts helpers: `Discount` cognitive 3→0 with 3 new callables, nothing introduced | nested conditionals: `Discount` 3→17, a complexity factor introduced |
| layering (with config) | local formatting: nothing introduced | imports the presentation package: a rule violation introduced at the import line |
| cycle / cycle-removal | decouple: a dependency removed; remove cycle: two cycle factors improved | introduce a cycle: two cycle factors (does not compile in Go, so it only exercises the detector) |
| scope | focused fix: nothing to ask | the same fix plus formatting churn in unrelated packages: `judgement/unrelated-churn` asks about each |

Edge cases: unchanged baseline (nothing reported), rename-only (no added or
deleted code), symbol rename (not penalised), added and deleted symbols (the
removal cited at its base line), parse error (the file named as not reliably
measured), unsupported-only (a Swift file: not measured), mixed Go and
Swift, and an odd filename (`util/odd name ü.go`). TypeScript pairs
(`testdata/fixtures/ts`): reuse versus a renamed copy, extraction versus
in-place nesting, and an introduced directory cycle. Kotlin
(`testdata/fixtures/kotlin`, a two-module Gradle build): a bad variant with a
finding for every rule implemented for Kotlin and a clean one, reuse versus a
renamed copy, a directory cycle inside a module, nesting an existing function
into a hotspot, and a configured layering rule. Rust (`testdata/fixtures/defects-rust`, a Cargo
package): a bad variant with a finding for every rule implemented for Rust,
among them a module cycle and a configured layering rule that `check` also
reports, and a clean one; `defects/base/rs` keeps the clean crate in the
shared defects fixture.

Judgement fixtures (`judgement-go`, `judgement-ts`, `judgement-kotlin`,
`judgement-rust`) have a positive case and a near miss for each detector
(`judgement-rust` also has a `copy` variant for a structural clone); `judgement-leg727` rebuilds the splits of LEG-727
that prompted it; `judgement-clone` has divergent clone edits and
`judgement-island` change islands, in both languages.

```bash
go test ./...                    # unit, contract and e2e (real CLI subprocess) tests
```

`examples/fixtures/` holds the scoring/v1 reports of these pairs, made by
the removed `evaluate` command: a historical record that can no longer be
regenerated.

### Real repository: Legato

`examples/legato/` holds the scoring/v1 headline evaluation of a pinned Legato window,
`9a61e9f8..471bfd24` (start of 2026-11-26 to local HEAD on 2026-11-27, 23
first-parent merges). It has the net report, a report per merge, rerun
commands, coverage, timings and a list of findings separating useful ones
from misleading ones: [examples/legato/EVIDENCE.md](examples/legato/EVIDENCE.md).
Those v1 reports were made with removed commands and cannot be regenerated;
`scripts/legato-eval.sh` now writes the v2 step ledgers and analysis of the
same window to a directory of its own.

The same folder holds, each linked from `EVIDENCE.md`:

- frozen-evaluator measurements of the Legato cleanup fix batches
  (#434–#446) and of the final combined stack (`*-EVIDENCE.md`);
- the experimental v2 debt ledgers (`v2/`) and the TypeScript evidence
  (`ts/`), which records partial coverage and parser gaps;
- the debt graph (`viz/`) and sample factor reports and PR checks (`fix/`).

## Open work

- calibrating v2 weights and thresholds (per language), and percentile bands
  from a repository's own history
- rule types the config cannot express (stdlib-only, symbol-level), and
  TypeScript architecture rules for real projects
- type-resolved references and a call graph (references are name-based)
- detecting lines moved within a file (only symbol moves are detected)
- an optional LLM judgment layer (PRD phase 6); remediation text is
  rule-based
- a correctness signal from independently run tests
- calibrating any measure against human review
- Windows and `darwin_amd64` release builds

## CI and releases

`.github/workflows/ci.yml` runs on every push to `main` and every pull
request:

- **go:** gofmt, `go vet` and every test (unit, contract and e2e) on Linux.
- **package:** `scripts/package.sh` on each platform a release ships
  (`ubuntu-latest`, `ubuntu-24.04-arm`, `macos-latest`): it builds the
  release folder with a stamped version, checks that `codeeval version`
  reports it, and archives it.
- **web:** the dashboard page's type check, lint, unit tests and builds, and
  that the committed builds (`dist`, the Legato plugin's page) are what the
  sources build.

`.github/workflows/release.yml` makes a release. Run it from `main` with
the part of the version to raise:

```bash
task release:run -- minor     # or: gh workflow run release.yml --ref main -f bump=minor
```

1. **plan:** the version is the highest `vX.Y.Z` tag with that part raised
   (`scripts/next-version.sh`; without a tag the base is 0.9.3, the last
   untagged version, so the first `major` is 1.0.0). It stops if the tag
   exists or `CHANGELOG.md` has nothing under `## Unreleased`.
2. **test:** the whole CI workflow on that commit.
3. **tag:** `scripts/changelog.sh stamp` turns `## Unreleased` into
   `## X.Y.Z (date)` under a new, empty `## Unreleased`, and the commit
   `release: vX.Y.Z` and the annotated tag `vX.Y.Z` are pushed together. If
   `main` moved since the run began, the push fails and nothing is
   published.
4. **build:** `scripts/package.sh X.Y.Z` on each platform, from the tag.
5. **publish:** a GitHub release `vX.Y.Z` with the archives,
   `checksums.txt` (SHA-256) and the version's changelog section as its
   notes.

So every change that should be in the notes goes under `## Unreleased` in
`CHANGELOG.md` as it lands. The tag step pushes to `main` with the
workflow's token: branch protection that refuses that push stops the
release at that step. A run that fails after the tag is pushed (a build or
the publish) is finished with *Re-run failed jobs*.

`scripts/release.sh [DIR]` (`task release`) builds the same folder for this
machine without archiving it; `CODEEVAL_VERSION=X.Y.Z` stamps its binary.

## Dogfooding in this repository

`.claude/settings.json` wires two Claude Code hooks:
- **SessionStart:** records the session's base commit.
- **Stop:** runs the existing `bin/codeeval analyze` (it does not rebuild)
  from the session base to the working tree: the quick tier at every stop,
  the broad tier in the background, reported at the next stop. It blocks
  the stop on new gate defects or on structure (the hooks' default).

The same file sets `AGENT_MODEL` and `AGENT_HARNESS`, and `.git/hooks/post-commit`
(a link to `integrations/git/post-commit`, local and not tracked) records
them as provenance notes. Run `codeeval attribution` to read them.

## For agents working on this repository

`main` is the integration branch; the repository is
[cpave3/code-analyzer](https://github.com/cpave3/code-analyzer) on GitHub.

This project's learnings, pitfalls and open threads are kept in the engram
identity **`assayer`**. Run `engram --as assayer boot` at the start of a
session and `engram recall "<query>" --as assayer` before assuming. Build and
test with the offline environment described under
[Build from source](#build-from-source).
Never modify a repository you evaluate.
