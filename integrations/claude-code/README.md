# Claude Code integration

A skill and hooks for Claude Code. `codeeval hook install --tool
claude-code` installs the hooks into a project ([Install into a
project](#install-into-a-project)); the skill is copied by hand (below).

## Skill

Copy `skills/codeeval-complexity/` into a project's `.claude/skills/` (or your
user skills directory). Claude then uses it when asked to check a PR for
complexity, reduce debt in a module, or respond to the hook below.

## Stop hook

`hooks/codeeval-stop-check.sh` runs `codeeval check --working-tree` against the
merge base when Claude is about to finish. If debt in scope rose (default
`--fail-on net-debt`), it blocks the stop and hands Claude the fix list.
- **No loops:** it exits 0 when `stop_hook_active` is set, so it blocks at
  most once per turn.
- **Never blocks on itself:** it also exits 0 when codeeval is not installed
  or fails.

Example `.claude/settings.json` entry:

```json
{
  "hooks": {
    "Stop": [
      { "hooks": [ { "type": "command",
        "command": "\"$CLAUDE_PROJECT_DIR\"/.claude/hooks/codeeval-stop-check.sh",
        "timeout": 120 } ] }
    ]
  }
}
```

Configure it with environment variables: `CODEEVAL_BIN`, `CODEEVAL_BASE`,
`CODEEVAL_CONFIG`, `CODEEVAL_FAIL_ON` (`new-debt`, `net-debt`, `gates` or
`none`), `CODEEVAL_PATHS` and `CODEEVAL_TOP`. The repository's
`.codeeval.json`, read from the base, applies too; `CODEEVAL_CONFIG` is laid
over it.

## Install into a project

From anywhere inside the project's git repository:

```bash
codeeval hook install --tool claude-code [--config codeeval.json] [--bin /path/to/codeeval] [--dry-run]
codeeval hook uninstall --tool claude-code
```

- **What it writes:** `.claude/hooks/codeeval-session-base.sh` and
  `.claude/hooks/codeeval-stop-analyze.sh`, both embedded in the binary.
- **Settings:** it registers them in `.claude/settings.json` under
  `SessionStart` and `Stop`. Other settings and hooks are kept, with
  top-level key order unchanged.
- **Running it again:** a reinstall updates in place and changes nothing
  when already current.
- **Refusals:** it never rewrites a `settings.json` that is not valid JSON.
- **Which binary:** the hook runs `codeeval` from `PATH` when it is there.
  Otherwise it pins this binary's path. `--bin` overrides either.
- **Uninstall:** removes only CodeEval's entries and scripts.

This is the only CodeEval command that writes into a repository, and only
the one you run it in.

## Analyze Stop hook (session-wide)

`hooks/codeeval-stop-analyze.sh` runs `codeeval analyze` instead of `check`.
That covers v2 debt, the defect rules and near-duplication. It compares the
working tree with a base commit, so work the session already committed is
checked too:
- **Base:** the commit the session started from, which
  `hooks/codeeval-session-base.sh` records at `SessionStart`, until a stop
  passes. A stop that does not block moves the base to `HEAD`, so a later
  turn is checked from there and is never blocked on committed work an
  earlier check covered. A stop that blocks keeps the base, so the next stop
  still sees what it reported. The background tier keeps its own
  checkpoint, moved only to the `HEAD` a broad run started at once its
  result passes or has been shown, so commits made while a broad run is in
  flight are covered by the next one. `CODEEVAL_BASE` overrides both.
- **Merged-in work:** commits that came in from the default branch since
  that base, by a merge or a rebase, are never charged to the session: the
  base is then the merge-base with the default branch. So is it when neither
  the last passing stop's commit nor the session's start is in `HEAD`'s
  history. As the merge-base can be older than the last passing stop, a stop
  after a merge may count the branch's own earlier work again. The default
  branch is found as for the [Legato hook](../../README.md); without one, the
  session's base is used as it is. The report names the base and why.
- **Per session:** state lives in `.git/codeeval/<session_id>/`
  (`session-base`, `checked-base`, `broad-base`, `hook-state{,.blocks}`, `judged{,-base}`, `broad/`), so
  another Claude session starting in the same checkout leaves this one's
  base, block budget and background check alone. A resume or compact keeps
  the base. Session folders are never pruned; each holds a few small files.
- **Two tiers, so a stop stays fast** (`CODEEVAL_STOP_CHECKS`, default
  `tiered`):
  - *Quick, at every stop:* v2 debt and the single-file defect rules, on the
    changed files only (`analyze --checks quick`). On Legato (4,561 files)
    a stop takes about 1 s instead of about 72 s for the full analysis.
  - *Broad, in the background:* the cross-file defect rules (unused
    exports and private functions, unresolved imports, dependency and
    import-policy rules) and near-duplication (`--checks broad`, about 22 s
    on Legato). Each stop starts one, unless one is still running, and the
    next stop reports its result. That result describes the working tree at
    the earlier stop, and the message says so.
  - `quick` drops the background tier; `all` runs everything in the
    foreground, as before 0.8.5.
  - A new start of a session stops a background run left from an earlier
    start of the same session and clears its result. A result left when a
    session ends is never reported.
- **When it blocks:** on introduced gate defects (`CODEEVAL_DEFECTS_FAIL_ON`,
  default `gate`) or on structure (`CODEEVAL_DEBT_FAIL_ON`, default
  `structure`): (a) an existing function that grew as a hotspot, (b) a new
  function above `complexity.blockNewAbove` (default 30), (c) a new
  structural clone, (d) a new dependency rule violation or cycle
  ([fail modes](../../README.md#debt-factor-reports-and-pr-checks-for-fixing-by-people-or-agents)).
  Everything else (debt totals, a new function a little above 15, parameter
  and length debt) is guidance in "Do this first", never a block: blocking
  on a debt budget made agents reshape code to get under the meter.
  `CODEEVAL_DEBT_FAIL_ON=net-debt` brings the budget back
  (`CODEEVAL_DEBT_BUDGET`, default 10).
- **What Claude reads first:** the report opens with "Do this first": one
  action per item, reuse before deleting dead code, both before
  restructuring, with the bar for extraction (a narrow interface lowers debt;
  a helper with many parameters adds parameter debt).
- **Renames:** a callable that is renamed, or whose body moves to a new name
  (the old name left as a wrapper, say), keeps its debt: only what the
  change added to it is reported, as *worsened*, not *introduced*.
- **Before pushing:** `SessionStart` prints the same quick check, with the
  hook's binary, config and budget, against the branch's merge base, for the
  agent to run before it pushes or opens a pull request. It also prints the
  bar, before any code is written: keep functions flat; when one grows,
  pull out a nested step with a narrow interface (that lowers complexity);
  splitting flat code is fine when the pieces are units a reader would name,
  and is asked about; what blocks is an existing function grown as a hotspot,
  a new function above 30, a new structural clone, a new dependency
  violation or cycle; everything else is guidance. Run early, a
  finding never sends reviewed work back.
- **After approval:** when the branch's pull request is already approved
  (`gh pr view`), a failure is shown to the user and does not block
  (`CODEEVAL_HOOK_WHEN_APPROVED=block` keeps blocking; `CODEEVAL_GH` names
  the gh binary). It needs gh signed in; without it the hook blocks as
  before.
- **Thresholds and levels:** a callable is a hotspot above cognitive
  complexity 15 (a flat switch counts 1, each nested branch counts its
  depth). A repository that finds that too tight, or a rule too noisy,
  commits a `.codeeval.json` at its root with only the keys it changes:
  `{"configVersion": 1, "complexity": {"hotspotCognitive": 20}, "rules":
  {"comments": "off"}}` ([Configuring rules](../../README.md#configuring-rules)).
  The hook reads it from the merge-base with the default branch (without
  one, from the session's start), never from its base, which moves forward
  at each stop that passes: an edit applies only once it is on the default
  branch, and the report says which revision it used. A file that is not
  valid there blocks every stop with one line naming it, its commit and the
  error (outside the block budget), so committing a broken file cannot turn
  the hook off. A config outside the repository still works
  with `--config` at install (or `CODEEVAL_CONFIG`), laid over the
  repository's.
- **Code that requires judgement:** a stop that passes hands each new item
  ([what they are](../../README.md#requires-judgement)) to Claude once, as
  `additionalContext` (exit 0, no decision), and asks it to keep it with a
  one-line reason or undo or redo it. It spends no block. A stop that blocks
  for something else lists the new items too. One stop asks about as many as
  fit in 3,500 characters; `judged-base` keeps the base the rest are found
  from, so the next stops ask about them even after the base has moved, and
  not about code undone since. None are offered once the pull
  request is approved.
- **Readability items:** a condition the change added whose `&&` and `||`
  groups nest (`readability/mixed-condition`), a nested ternary
  (`readability/nested-ternary`), a spelled-out boolean, identical
  branches or a local returned right after it is assigned
  (`readability/redundant-boolean`, `identical-branches`,
  `immediate-return`), all advisory, is handed over the same
  way, once, without blocking
  ([Readability items](../../README.md#readability-items)).
- **Escape hatches:** these keep the hook from trapping an agent in a fixing
  loop or forcing it to "fix" a false positive.
  - It blocks at most once per turn, except on an invalid repository
    configuration, which blocks every stop (the retry right after a block
    asks `codeeval vote --enabled`, which validates it).
  - It never blocks twice in a session on the same failure. `analyze` prints
    a failure fingerprint of the failing items, and fingerprints already
    shown pass.
  - It does not block once the pull request is approved (see above).
  - It blocks at most `CODEEVAL_HOOK_MAX_BLOCKS` times per session
    (default 3). A stop that reports both tiers counts as one block.
  - `CODEEVAL_HOOK=off` disables it.
  - False positives can be suppressed with a reasoned
    `codeeval-ignore <rule>: <reason>` comment, which reports list.
- **Too large to analyse:** a change past CodeEval's
  [limits](../../README.md#limits) (`analyze` exits 5) is let through, and a
  message says it was not checked.
- **Untracked files:** they are checked by default (`--untracked`), except
  those Git ignores.
- **Voting:** when the tally is on (`"tally": {"enabled": true}` in the
  configuration the hook reads; off by default), the first block or
  hand-over of a session adds one paragraph:
  the agent can record whether a check was useful with
  `codeeval vote <check> up|down --reason "..."`, which changes nothing by
  itself and which the owner reads (`codeeval votes`). Later stops of the
  session do not repeat it.
- **Tally:** the foreground check passes `--tally <session_id>`; with the
  tally on it appends what it raised to `codeeval/raised.jsonl` in the
  common git directory, for `codeeval votes`
  ([Votes](../../README.md#votes-was-a-check-useful)), and off it writes
  nothing. No check reads it. The hook asks `codeeval vote --enabled` (with
  its configuration revision) only while it has not mentioned voting.

This repository uses both hooks on itself: see `.claude/settings.json` and
`.claude/hooks/dogfood-stop.sh`. The dogfood script uses the existing
`bin/codeeval` and does not rebuild it, so a change is never judged by its own
evaluator code. Rebuild it on purpose to update it.

## CI / PR

The same check works in CI:

```bash
codeeval check --repo . --base "$BASE_SHA" --target "$HEAD_SHA" --fail-on net-debt \
  --summary /tmp/codeeval-check.md --output /tmp/codeeval-check.json
```

Exit 3 means the check failed. Post the Markdown as a PR comment, or feed the
JSON to an agent: each factor carries its location, explanation and
remediation. All of this is experimental scoring/v2. The numbers are
uncalibrated structural proxies, and the check never establishes correctness.
