---
name: codeeval-complexity
description: Check a change or a module for complexity, parameter, length, duplication and dependency-rule debt with codeeval, and fix the reported factors without gaming the metrics. Use when asked to check a PR or branch for added complexity, to reduce complexity/duplication in a module or path, or when a codeeval hook reports new debt.
---

# Checking and fixing complexity with codeeval

codeeval measures structure read-only (Go and TypeScript). It never runs code,
so behaviour must be protected by tests. Its numbers are an uncalibrated
structural proxy: use them to find and verify work, not as a target to game.

## The bar

- Keep functions flat. When a function grows, pull out a nested step with a
  narrow interface (few parameters, one purpose): that lowers its cognitive
  complexity, because the step no longer pays for the nesting around it.
- Splitting flat code is fine when each piece is a unit a reader would name:
  a phase (parse, validate, apply), a case, a loop body; one thing each, a
  name that says what it does, few parameters, sensible without its caller.
  Such a split does not lower the total, so it is asked about
  (`judgement/flat-split`), never blocked.
- What blocks (the hooks' `structure` mode): an existing function that grows
  as a hotspot (it crosses cognitive complexity 15, or was above it and grew
  by 3 or more), a new function
  above twice that (30), a new structural clone, a new dependency rule
  violation or cycle.
- Everything else (a new function a little above 15, parameter or length
  debt, the debt total) is guidance under "Do this first": fix it where it
  makes the code better, not to move a number.

## Commands

Run from the repository root (outputs must go outside the repository, e.g. `/tmp`):

```bash
# PR / branch check: factors this change introduced or worsened (exit 3 = fails)
codeeval check --repo . --base "$(git merge-base HEAD origin/main)" --working-tree \
  --fail-on structure --top 15 --format md
# (use --target <sha> instead of --working-tree for a committed range;
#  --fail-on structure is what the Stop hooks block on: a grown hotspot, a
#  new function above 30, a new clone, a new dependency violation or cycle;
#  --fail-on net-debt --debt-budget N fails on the debt total instead)

# Before you push or open a PR: the Stop hook's quick check, so a finding
# never arrives after review (the session's start prints it with its settings)
codeeval analyze --base "$(git merge-base HEAD origin/main)" --working-tree \
  --checks quick --debt-fail-on structure

# Debt factors in a module, application folder, path or glob, largest first
codeeval explain --repo . --rev HEAD --path internal/service --top 20 --format md
codeeval explain --repo . --rev HEAD --path 'web/src/**/*.tsx' --format json   # machine-readable
```

A `.codeeval.json` at the repository root (rule levels, thresholds,
architecture rules, exclusions) is read automatically, from the base of a
change; add `--config <file>` for a config kept outside the repository (it is
laid over the repository's). `codeeval rules` shows every check's level and
what set it. `--format json` gives a stable schema (`codeeval.check/v2`,
`codeeval.explain/v2`): each factor has `kind`, `location` (file, lines, symbol),
`metrics`, `debt`, `shareOfScopeDebt`, `explanation` and `remediation`
(`strategy`, `target`, `steps`, `acceptance`, `caution`).

## Workflow: fixing a PR check

1. Run `codeeval check`. Read "Do this first": one concrete action per
   item, reuse first, then dead code to delete, then complexity (with
   `analyze`, dead code comes from the defect rules).
2. Work down that list (the "Fix these" factors give the detail):
   - Open the location. Understand what the code does and why it grew.
   - Make sure tests cover the behaviour you are about to touch; add
     characterisation tests first if they do not.
   - Apply the factor's remediation (see "How to fix" below).
3. Re-run `codeeval check`. The factor should be gone or reduced, no new
   factors should appear, and the cognitive complexity of the changed
   callables should not rise. Run the project's tests.
4. Stop when the check passes, or when the remaining factors are justified. In
   that case, write a short won't-fix note (factor, reason) in the PR
   description instead of forcing a change.

## Workflow: reducing debt in a module or path

1. `codeeval explain --path <scope>`. Note the concentration line: usually a
   few factors carry most of the debt.
2. Pick one factor (or one responsibility inside a large root). Keep each
   change small and separately reviewable.
3. Follow steps 2–4 above, using `explain` on the same scope to confirm the
   factor shrank and `check --working-tree` to confirm nothing new was added.

## How to fix each kind, in this order

- **duplication** (reuse): the action names the copy and what it copies.
  Call the existing code and delete the copy. Confirm the copies really
  mean the same thing first; structural matches may differ in ways that
  matter, and if they do, or if layering forbids a shared home, record a
  won't-fix.
- **dead code** (delete, from `analyze`): remove the unused import,
  variable, function or unreachable statement the change left.
- **mixed condition** (`readability/mixed-condition`, advisory): give each
  nested group of the condition a name that says what it means (a local
  boolean, or a predicate named for the rule it checks) and combine the
  names. Names like `cond1` or a wrapper per operand do not help a reader.
  In a C# LINQ predicate on an EF `IQueryable`, name the parts as query
  steps (chained `.Where`, a named `Expression<Func<T, bool>>`, an
  `IQueryable<T>` extension method): EF does not translate a method or
  local inside the lambda.
- **nested ternary** (`readability/nested-ternary`, advisory): a chain that
  compares one value in every case is a lookup: a map (`Record`, C#
  `Dictionary`) or a `switch` (C#: a switch expression). Otherwise rewrite
  it as if/else with early returns, or give the inner choice a name
  (a local, or a small function named for what it decides). In JSX, compute
  the value above the return or render a small component per case.
- **redundant constructs** (advisory): a spelled-out boolean
  (`readability/redundant-boolean`): return or use the condition itself,
  as the message writes it. Identical branches
  (`readability/identical-branches`): merge the cases or conditions, or
  move the shared code out of the branches; when every branch agrees, drop
  the conditions. A local returned right after it is assigned
  (`readability/immediate-return`): return the expression, unless the name
  says what the expression does not. A catch that only rethrows
  (`defensive/useless-catch`): delete it.
- **commented-out code** (`comments/commented-out-code`, advisory): delete
  it; version control keeps the old version. An example kept on purpose
  should say so in prose.
- **log and rethrow** (`lost-errors/log-and-rethrow`, advisory): either
  handle the error here (and log it), or pass it on with context added
  (Go `fmt.Errorf("…: %w", err)`, a wrapping exception), not log and pass
  it on unchanged.
- **empty class** (`incomplete/empty-class`, advisory): give it its
  members, make it an interface or type if it only names a type, or delete
  it.
- **complexity** (cognitive complexity above the threshold): remove
  branches first: merge conditions with the same outcome, drop dead cases,
  call existing code that already does a step. Flatten nesting with guard
  clauses and early returns; each level of nesting raises the cost of every
  branch inside it. Extracting a subroutine with a narrow interface lowers
  debt; a helper that needs many parameters adds parameter debt instead.
  Keep every new helper at or below the threshold.
- **parameters**: pass less, compute values inside the callable, or keep
  the step inline. Parameter debt is the square of the count above 4, so 8
  parameters owe 16: more than splitting a hotspot can save. Bundling the parameters into one struct only hides them.
- **length**: delete dead and duplicated code, then extract self-contained
  steps with narrow interfaces.
- **rule_violation**: check the rule still reflects intent, then route the
  dependency through a permitted layer (an interface owned by the importer,
  or a service) and remove the import.
- **cycle**: break the edge with the fewest import sites by moving or
  inverting the shared piece. TypeScript directory cycles are legal: treat
  them as coupling to review.

## Requires judgement

Items under "Requires judgement" never fail a check. Decide on each before you
finish: keep it and say why in one line, or undo or redo it. "The check passes"
is not a reason. When the report says a debt drop is relocated code, or a
duplication drop is copies that diverged, do not present the drop as an
improvement. Use
`codeeval-ignore judgement/<detector>: <reason>` only for code you would keep
whatever the score.

## Do not

- Do not split functions mechanically just to get under the threshold. If the
  branching only moves into helpers, the changed callables' cognitive total
  stays the same; the report shows this.
- Do not delete features, move logic into opaque data tables, or reshape
  syntax only to lower the number.
- Do not weaken or delete tests, or change behaviour, to make a refactor pass.
- Do not edit the codeeval config (`.codeeval.json`: levels, thresholds,
  exclusions, rules) to make a check pass unless the user asks for that. It
  would not help anyway: the hooks read `.codeeval.json` from the
  merge-base with the default branch, so the edit applies only once it is
  there, and each relaxation is reported
  (`guardrails/relaxed-analysis-config`). Exit 4 means the file the check
  reads is not valid.
- Do not claim correctness from a passing check. It measures structure only.

## Voting on a check

When the repository keeps a tally (`codeeval vote --enabled` exits 0; the
hooks mention it) and a finding was useful, or noise, say so:
`codeeval vote <check> up|down --reason "one line" [--finding j-1a2b3c4d]`
(the check's name as the report gives it). A vote changes nothing by
itself: no check reads it, and the repository's owner reads the tally
(`codeeval votes`). Voting a check down does not excuse a finding; fix it,
explain it, or suppress it with a reasoned `codeeval-ignore`.
