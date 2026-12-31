#!/usr/bin/env bash
# Claude Code "Stop" hook: before Claude finishes, check everything changed
# since the session base, in two tiers so the agent never waits long:
#
#   quick (every stop, in the foreground, about 1-2 s): v2 debt, and the
#     single-file defect rules on the changed files only
#     (`codeeval analyze --checks quick`);
#   broad (in the background): cross-file defect rules (unused exports,
#     dependency and import-policy rules ...) and near-duplication
#     (`--checks broad`, about 20-30 s on a large repository). It starts at
#     each stop and its result is reported at the next one.
#
# A change past CodeEval's limits (analyze exits 5; README, "Limits") is let
# through with a message.
#
# When a check fails it exits 2 with the report head on stderr, which Claude
# Code feeds back to Claude. A background result describes the working tree
# as it was at the previous stop, and says so.
#
# Base: $CODEEVAL_BASE as it is, else the first in HEAD's history of the
# session's checked-base (HEAD at its last stop that did not block, so a later
# turn is not blocked on committed work an earlier check already covered) and
# session-base (written by codeeval-session-base.sh), or the merge-base with
# the default branch when that is not in the chosen commit's history: commits
# that came in from there since (a merge, a rebase) are never the session's.
# With neither in HEAD's history (a rebase, an amend) it is the merge-base.
# The default branch is origin/HEAD, else main or master, on origin or else
# local; without one, the session's base as it is, else HEAD. The report says
# which was used.
#
# Configuration: the repository's .codeeval.json is read (--config-rev) from
# the merge-base with the default branch, else from the session's
# session-base, else from HEAD at the session's first stop (config-base):
# never from the base, which moves with the agent's own commits. An edit of
# the file takes effect only once it is on the default branch. When the file
# there is not valid (analyze exits 4), every stop blocks with one line that
# names it, its commit and the error: a broken file must not switch the hook
# off.
#
# Debt blocks only on structure (CODEEVAL_DEBT_FAIL_ON=structure, the
# default): an existing callable that grew as a hotspot, a new callable far
# above the threshold (cognitive > complexity.blockNewAbove, 30), a new
# structural clone, a new dependency violation or cycle. Everything else
# (debt totals, a new callable modestly above the threshold, parameter and
# length debt) is guidance in "Do this first": blocking on a debt budget made
# agents reshape code to get under it. CODEEVAL_DEBT_FAIL_ON=net-debt brings
# the budget back (CODEEVAL_DEBT_BUDGET, default 10). Once the branch's pull request is approved (gh pr view), a
# failure is reported to the user and does not block, so a late finding does
# not send approved work back for review (CODEEVAL_HOOK_WHEN_APPROVED=block
# keeps blocking). SessionStart prints the same quick check for the agent to
# run before it pushes.
#
# Code that requires judgement (the detectors in the README: refactors that may
# only lower a score, divergent clone edits, change islands) is not a failure.
# A stop that passes hands each item to the agent once, as additionalContext
# (exit 0, no decision), and a stop that blocks for something else lists them
# too. A batch is bounded; the rest is asked about at the next stops, from
# judged-base once the base has moved on.
#
# Escape hatches, so the hook never traps an agent in a fixing loop or forces
# it to "fix" a false positive:
#   - it blocks at most once per turn (stop_hook_active), except on an
#     invalid repository configuration, which blocks every stop;
#   - it never blocks twice on the same failure: analyze prints a failure
#     fingerprint (the failing items' identities), and fingerprints already
#     shown this session pass;
#   - at most CODEEVAL_HOOK_MAX_BLOCKS blocks per session (default 3);
#   - it does not block once the pull request is approved (see above);
#   - CODEEVAL_HOOK=off disables it;
#   - a false positive can be suppressed in code with a reasoned comment
#     `codeeval-ignore <rule-id>: <reason>` (listed in reports, not hidden).
# State is per Claude session, in <git-dir>/codeeval/<session_id>/:
# session-base, checked-base, broad-base, config-base, hook-state{,.blocks}, judged{,-base},
# vote-hint, analyze.err and broad/ (reset by codeeval-session-base.sh when that session starts).
#
# Environment (optional): CODEEVAL_BIN, CODEEVAL_BASE, CODEEVAL_CONFIG,
# CODEEVAL_DEBT_FAIL_ON (structure|new-debt|net-debt|gates|none, default
# structure), CODEEVAL_DEBT_BUDGET (default 10, for net-debt and new-debt),
# CODEEVAL_DEFECTS_FAIL_ON (gate|any|none,
# default gate), CODEEVAL_PATHS, CODEEVAL_HOOK, CODEEVAL_HOOK_MAX_BLOCKS,
# CODEEVAL_HOOK_WHEN_APPROVED (advisory|block, default advisory), CODEEVAL_GH,
# CODEEVAL_STOP_CHECKS (tiered: quick + background broad, the default;
# quick: no background check; all: everything in the foreground, slow on
# large repositories).
set -u
input=$(cat)
[ "${CODEEVAL_HOOK:-on}" = "off" ] && exit 0
# A stop right after a block (stop_hook_active) is not checked again, but
# the configuration still is (below): an invalid one blocks every stop.
active=""
printf '%s' "$input" | grep -q '"stop_hook_active"[[:space:]]*:[[:space:]]*true' && active=1
bin=${CODEEVAL_BIN:-codeeval}
command -v "$bin" >/dev/null 2>&1 || [ -x "$bin" ] || exit 0
repo=${CLAUDE_PROJECT_DIR:-$(pwd)}
cd "$repo" 2>/dev/null || exit 0
git rev-parse --is-inside-work-tree >/dev/null 2>&1 || exit 0
gitdir=$(git rev-parse --absolute-git-dir)
sid=$(printf '%s' "$input" | sed -n 's/.*"session_id"[[:space:]]*:[[:space:]]*"\([A-Za-z0-9_-]*\)".*/\1/p' | head -1)
dir="$gitdir/codeeval/${sid:-default}"
mkdir -p "$dir" || exit 0
valid() { [ -n "$1" ] && git rev-parse -q --verify "$1^{commit}" >/dev/null 2>&1; }
ancestor() { git merge-base --is-ancestor "$1" "$2" 2>/dev/null; }
# fork_point: the merge-base with the default branch, in fork, and that
# branch, in from. A local branch that is checked out is HEAD, so no base.
fork_point() {
  local b r=refs/remotes/origin here
  here=$(git symbolic-ref -q HEAD)
  for b in "$(git symbolic-ref -q $r/HEAD 2>/dev/null)" $r/main $r/master refs/heads/main refs/heads/master; do
    [ -n "$b" ] && [ "$b" != "$here" ] && fork=$(git merge-base HEAD "$b" 2>/dev/null) || continue
    from=${b#refs/*/} from=${from#origin/}
    return
  done
  fork="" from=""
}
fork_point
# since CHECKPOINT: the base, in since, and why, in why. Each tier keeps its
# own checkpoint (checked-base, broad-base) on top of the session's base, so a
# broad run still in flight never loses the commits the quick tier has already
# moved past.
since() {
  local f c gone=""
  why="CODEEVAL_BASE" since=${CODEEVAL_BASE:-}
  valid "$since" && return
  for f in "$1" session-base; do
    c=$(cat "$dir/$f" 2>/dev/null)
    valid "$c" || continue
    if ! ancestor "$c" HEAD; then gone=${gone:-$c}; continue; fi
    why="seed" since=$c
    [ "$f" = session-base ] || why="last passing stop"
    [ -n "$fork" ] && ! ancestor "$fork" "$c" && since=$fork why="merge-base: $from merged in"
    return
  done
  since=${fork:-${gone:-$(git rev-parse HEAD)}} why="HEAD"
  [ -n "$fork" ] && why="merge-base with $from"
  [ -n "$gone" ] && why="${fork:+merge-base: }history rewritten since ${gone:0:12}"
}
since broad-base; bbase=$since
since checked-base; base=$since basewhy=$why
head=$(git rev-parse -q --verify HEAD 2>/dev/null)
# The configuration's revision: never a base that moves with the session.
cfgrev=$fork cfgwhy="merge-base with $from"
if [ -z "$cfgrev" ]; then
  cfgrev=$(cat "$dir/session-base" 2>/dev/null) cfgwhy="session start"
  if ! valid "$cfgrev"; then
    cfgrev=$(cat "$dir/config-base" 2>/dev/null) cfgwhy="first stop"
    valid "$cfgrev" || { cfgrev=$head; [ -n "$head" ] && echo "$head" > "$dir/config-base"; }
  fi
fi
mode=${CODEEVAL_STOP_CHECKS:-tiered}
args=(analyze --repo "$repo" --working-tree --debt-fail-on "${CODEEVAL_DEBT_FAIL_ON:-structure}"
  --debt-budget "${CODEEVAL_DEBT_BUDGET:-10}" --defects-fail-on "${CODEEVAL_DEFECTS_FAIL_ON:-gate}" --files 15 --top 10 --actions 8 --format md)
[ -n "$cfgrev" ] && args+=(--config-rev "$cfgrev")
[ -n "${CODEEVAL_CONFIG:-}" ] && args+=(--config "$CODEEVAL_CONFIG")
[ -n "${CODEEVAL_PATHS:-}" ] && args+=(--path "$CODEEVAL_PATHS")

# tally_query: codeeval vote --enabled with this stop's configuration: 0 the
# tally is on, 1 off, 4 the repository's configuration is not valid.
tally_query() {
  local q=(vote --enabled --repo "$repo")
  [ -n "$cfgrev" ] && q+=(--config-rev "$cfgrev")
  [ -n "${CODEEVAL_CONFIG:-}" ] && q+=(--config "$CODEEVAL_CONFIG")
  "$bin" "${q[@]}" >/dev/null 2>"$dir/analyze.err"
}
# invalid: block on an invalid .codeeval.json where the configuration is
# read from, always (no fingerprint, block budget or stop_hook_active), or
# committing one would turn the hook off.
invalid() {
  local err
  err=$(sed -n 's/^error: //p' "$dir/analyze.err" | head -1)
  echo "CodeEval cannot check this stop: the repository's .codeeval.json at ${cfgrev:0:12} ($cfgwhy), where the hook reads its configuration, is not valid: ${err:-see codeeval analyze}. Fix the file there; until then every stop is blocked." >&2
  exit 2
}
if [ -n "$active" ]; then
  tally_query
  [ $? -eq 4 ] && invalid
  exit 0
fi
state="$dir/hook-state"
broad="$dir/broad"
judged="$dir/judged"

fingerprint() { printf '%s\n' "$1" | sed -n 's/^Failure fingerprint: `\([0-9a-f]*\)`.*/\1/p' | head -1; }
shown() { [ -n "$1" ] && [ -f "$state" ] && grep -qx "$1" "$state"; }
# checked: the foreground check covered everything up to HEAD without
# blocking, so the next stop starts from here.
checked() { [ -n "$head" ] && { [ "$code" -eq 0 ] || [ "$code" -eq 3 ]; } && echo "$head" > "$dir/checked-base"; }
approved() {
  local gh=${CODEEVAL_GH:-gh} t=() d
  [ "${CODEEVAL_HOOK_WHEN_APPROVED:-advisory}" = "advisory" ] && command -v "$gh" >/dev/null 2>&1 || return 1
  command -v timeout >/dev/null 2>&1 && t=(timeout 10)
  d=$(${t[@]+"${t[@]}"} "$gh" pr view --json reviewDecision -q .reviewDecision 2>/dev/null) && [ "$d" = "APPROVED" ]
}

# Code that requires judgement, and new code the readability rules name, never
# fails a check: its items ([j-…], [r-…]) are asked about
# once each, without blocking, and come along with any block.
items() { printf '%s\n' "$1" | grep -E '^- \[[jr]-[0-9a-f]+\] '; }
report() { printf '%s\n' "$1" | awk '/^# /{skip = /^# (Requires judgement|Readability)/} !skip'; }
# ask ITEMS: the request, and (in asked) the IDs that fit in it.
ask() {
  local line n=0
  asked=() request="Requires judgement: these parts of your change need a decision (code that may only lower a score, an edit that left copies of the same code behind, new code nothing that existed refers to). They are questions, not failures. Decide on each: keep it, with a one-line reason, or undo or redo it. A reason in your reply is enough; \`codeeval-ignore judgement/<detector>: <reason>\` above the code keeps it for good. Readability items ([r-...]) name new code a reader has to work through, such as a condition whose \`&&\` and \`||\` groups nest: give the groups names that say what they mean, or keep it with \`codeeval-ignore <rule>: <reason>\`."$'\n'
  while IFS= read -r line; do
    [ -n "$line" ] || continue
    n=$((n + ${#line})); [ "$n" -gt 3500 ] && [ "${#asked[@]}" -gt 0 ] && break
    request="$request"$'\n'"$line"
    line=${line#- [}; asked+=("${line%%]*}")
  done <<< "$1"
}
# unasked ITEMS FILE: those whose IDs are not in the file.
unasked() {
  local line id
  while IFS= read -r line; do
    id=${line#- [}; id=${id%%]*}
    [ -n "$id" ] && ! grep -qx -- "$id" "$2" 2>/dev/null && printf '%s\n' "$line"
  done <<< "$1"
}
json() { local s=${1//\\/\\\\}; s=${s//\"/\\\"}; s=${s//$'\t'/\\t}; printf '"%s"' "${s//$'\n'/\\n}"; }
# hint: once per session, the first block or hand-over says the agent can
# vote on a check (codeeval votes shows the tally to the owner), when the
# tally is on at the configuration's revision. want_hint asks codeeval (vote
# --enabled) only while the hint has not been shown.
vcmd=codeeval; [ "$bin" = codeeval ] || vcmd=$bin
hint=""
want_hint() {
  [ -f "$dir/vote-hint" ] && return
  tally_query && hint="Was a check here useful, or noise? \`$vcmd vote <check> up|down --reason \"...\"\` records it (check names as in the report: lost-errors/log-and-continue, judgement/thin-wrapper, debt/complexity ...). A vote changes nothing by itself; the repository's owner reads the tally."
}
hinted() { [ -z "$hint" ] || : > "$dir/vote-hint"; }
# offer: a stop that passes hands the new items over as context, not a block.
offer() {
  local new
  new=$(unasked "$judge" "$judged")
  [ -n "$new" ] && ! approved || { pending ""; return 0; }
  ask "$new"
  printf '%s\n' "${asked[@]}" >> "$judged"
  pending "$(unasked "$judge" "$judged")"
  want_hint
  printf '{"hookSpecificOutput": {"hookEventName": "Stop", "additionalContext": %s}}\n' "$(json "$request${hint:+$'\n\n'$hint}")"
  hinted
}
# pending ITEMS: while items are left to ask about, the next stop looks for
# them from the same base, however far the checked base has moved.
pending() { if [ -n "$1" ]; then echo "$jbase" > "$dir/judged-base"; else rm -f "$dir/judged-base"; fi; }

# 1. The foreground check.
# --tally records what this run raised (codeeval votes reads it; no check does).
if [ "$mode" = "all" ]; then
  out=$("$bin" "${args[@]}" --base "$base" --tally "${sid:-default}" 2>"$dir/analyze.err"); code=$?
else
  out=$("$bin" "${args[@]}" --base "$base" --checks quick --tally "${sid:-default}" 2>"$dir/analyze.err"); code=$?
fi
[ "$code" -eq 4 ] && invalid
if [ "$code" -eq 5 ]; then   # too large to analyse: say so, never block
  printf '{"systemMessage": %s}\n' "$(json "CodeEval did not check this stop: $(sed -n 's/^codeeval: skipped: //p' "$dir/analyze.err" | head -1)")"
  exit 0
fi
judge=$(items "$out") jbase=$base
if valid "$(cat "$dir/judged-base" 2>/dev/null)"; then
  since judged-base; jbase=$since
  if [ "$jbase" != "$base" ] && jout=$("$bin" "${args[@]}" --base "$jbase" --checks quick --debt-fail-on none --defects-fail-on none 2>/dev/null); then
    judge=$(items "$jout")
  fi
fi
msg="" fps=()
if [ "$code" -eq 3 ]; then
  fp=$(fingerprint "$out")
  if ! shown "$fp"; then
    fps+=("${fp:-quick-unknown}")
    msg="$out"
  fi
fi

# 2. The previous stop's background check, if it has finished.
if [ "$mode" = "tiered" ] && [ -f "$broad/exit" ]; then
  bcode=$(cat "$broad/exit") bout=$(cat "$broad/out.md" 2>/dev/null) bwhen=$(cat "$broad/started" 2>/dev/null)
  bhead=$(cat "$broad/head" 2>/dev/null) bfrom=$bbase
  rm -f "$broad/exit" "$broad/out.md"
  fp=$(fingerprint "$bout")
  if [ "$bcode" = "3" ] && ! shown "$fp"; then
    fps+=("${fp:-broad-unknown}")
    [ -n "$msg" ] && msg="$msg"$'\n\n'
    msg="${msg}Background check (cross-file rules and near-duplication) of the working tree as of ${bwhen:-the previous stop}; if you have changed these files since, re-check with: codeeval analyze --base ${bfrom:0:12} --working-tree --checks broad"$'\n\n'"$bout"
  elif { [ "$bcode" = "0" ] || [ "$bcode" = "3" ]; } && valid "$bhead"; then
    # That run covered everything up to the HEAD it started at.
    echo "$bhead" > "$dir/broad-base"
    since broad-base; bbase=$since
  fi
fi

# 3. Start the next background check, unless one is still running.
if [ "$mode" = "tiered" ]; then
  mkdir -p "$broad"
  pid=$(cat "$broad/pid" 2>/dev/null)
  if [ -z "$pid" ] || ! kill -0 "$pid" 2>/dev/null; then
    date '+%H:%M:%S' > "$broad/started"
    printf '%s\n' "$head" > "$broad/head"
    # The pid file holds codeeval's own pid, so a new session can stop it.
    (
      "$bin" "${args[@]}" --base "$bbase" --checks broad > "$broad/out.tmp" 2>/dev/null &
      echo $! > "$broad/pid"
      wait $!
      c=$?
      [ -f "$broad/pid" ] || exit 0   # stopped by a new session
      mv "$broad/out.tmp" "$broad/out.md" && echo "$c" > "$broad/exit.tmp" && mv "$broad/exit.tmp" "$broad/exit"
      rm -f "$broad/pid"
    ) </dev/null >/dev/null 2>&1 &
  fi
fi

[ -z "$msg" ] && { checked; offer; exit 0; }   # pass, already shown, or a tool error: never block on our own failure
blocks=$( [ -f "$state.blocks" ] && wc -l < "$state.blocks" || echo 0 )
[ "$blocks" -ge "${CODEEVAL_HOOK_MAX_BLOCKS:-3}" ] && { checked; offer; exit 0; }   # session budget spent
printf '%s\n' "${fps[@]}" >> "$state"
if approved; then
  checked
  printf '{"systemMessage": "CodeEval found new findings since %s, but this branch'"'"'s pull request is already approved, so the Stop hook did not block. To see them: codeeval analyze --base %s --working-tree"}\n' "${base:0:12}" "${base:0:12}"
  exit 0
fi
echo block >> "$state.blocks"
request="" asked=()
new=$(unasked "$judge" "$judged")
if [ -n "$new" ]; then
  ask "$new"
  printf '%s\n' "${asked[@]}" >> "$judged"
fi
pending "$(unasked "$judge" "$judged")"
want_hint
{
  echo "codeeval analyze (base ${base:0:12}, $basewhy → working tree) failed: fix what this change introduced, or explain in your reply why it is justified. Work down \"Do this first\": reuse existing code before deleting dead code, and both before restructuring."
  echo "This is reported once: the same findings will not block again. For a false positive, add \`codeeval-ignore <rule-id>: <reason>\` on or above the line rather than reshaping correct code."
  echo
  report "$msg" | head -c $((9000 - ${#request} - ${#hint}))
  [ -n "$request" ] && printf '\n%s\n' "$request"
  [ -n "$hint" ] && printf '\n%s\n' "$hint"
} >&2
hinted
exit 2
