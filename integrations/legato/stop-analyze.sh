#!/usr/bin/env bash
# Legato managed hook, "stop": before an agent ends its turn, check what it
# changed since Legato started it with `codeeval analyze --checks quick` (v2
# debt, and the single-file defect rules on the changed files). Written by
# `codeeval hook install --tool legato`.
#
# Exit 2 blocks, with the report on stderr; 0 passes; 1 is "could not check"
# (no binary, no state folder, a codeeval error), which Legato records as
# failed and lets through. An invalid repository configuration is not a
# codeeval error: it blocks.
#
# Base: the later of the seed's head (the commit checked out when Legato
# started the agent) and the merge-base with the default branch, so commits
# that came in from there since (a merge, a rebase) are never the agent's.
# After a rebase or reset that dropped the seed from HEAD's history it is the
# merge-base too. Where neither holds the other (main merged into a branch
# begun before the agent) it is the merge-base: the branch's own work. Without
# a seed head: CODEEVAL_BASE, else the merge-base, else HEAD. The report says
# which was used. The default branch is origin/HEAD, else main or master, on
# origin or else local; without one, the seed, or HEAD if it was dropped.
#
# In a checkout other agents may share, which is one on the default branch,
# that range holds their commits and uncommitted files too. There the check is
# limited to the files this agent's transcript (transcript_path on stdin)
# shows it or its subagents editing (analyze --transcript): Git does not say
# which agent made a commit, and Legato does not say which files an agent
# touched. A file only a shell command wrote is then not checked, and a file
# two agents edited is judged whole. Without a transcript the base is HEAD at
# the last stop that passed (last-stop in the state folder), if it is later:
# less of the others' work, but what they did since that stop is still in it.
#
# A change past CodeEval's limits (analyze exits 5: too many changed files or
# lines, or past CODEEVAL_MAX_MEMORY, 1024 MB here) is let through with a
# message: a hook must never take the machine, or the agent, down.
#
# Configuration: the repository's .codeeval.json is read (--config-rev) from
# the merge-base with the default branch, else from the seed's head, else
# from the base at the execution's first stop (config-base in the state
# folder): an edit of the file takes effect only once it is on the
# default branch. When the file there is not valid (analyze exits 4), every
# stop blocks with one line that names it, its commit and the error, rather
# than being let through as "could not check".
#
# It differs from codeeval-stop-analyze.sh (the Claude Code hook) in that:
#   - state (fingerprints shown, block count, cache) is in
#     $LEGATO_HOOK_STATE_DIR, per execution; nothing goes in the repository
#     but, when the configuration turns the tally on, the tally line
#     (--tally: codeeval/raised.jsonl in the common git directory, which no
#     check reads; a sandbox that cannot write there loses the line, never
#     the check);
#   - it re-checks when stop_hook_active is set: Legato caps the blocks;
#   - there is no background check: Legato kills the hook's process group;
#   - Legato turns it on and off, not CODEEVAL_HOOK.
# As there, the same failure never blocks twice, at most
# CODEEVAL_HOOK_MAX_BLOCKS (default 3) stops are blocked, debt blocks only on
# structure (CODEEVAL_DEBT_FAIL_ON=structure, the default; net-debt brings
# back the CODEEVAL_DEBT_BUDGET budget, default 10), and once the branch's
# pull request
# is approved (gh pr view) a failure is reported without blocking
# (CODEEVAL_HOOK_WHEN_APPROVED=block keeps blocking).
#
# Code that requires judgement (refactors that may only lower a score, divergent
# clone edits, change islands) is not a failure: a stop that passes hands each
# item over once, as additionalContext, and a stop that blocks for something
# else lists them too. Legato's runner does not forward a stop's context yet;
# until it does, the agent sees the items with a block.
#
# Environment (optional): CODEEVAL_BIN, CODEEVAL_BASE, CODEEVAL_CONFIG,
# CODEEVAL_PATHS, CODEEVAL_DEBT_FAIL_ON, CODEEVAL_DEBT_BUDGET,
# CODEEVAL_DEFECTS_FAIL_ON, CODEEVAL_HOOK_MAX_BLOCKS,
# CODEEVAL_HOOK_WHEN_APPROVED, CODEEVAL_GH, CODEEVAL_MAX_MEMORY (MB).
set -u
export CODEEVAL_MAX_MEMORY=${CODEEVAL_MAX_MEMORY:-1024}
export GIT_OPTIONAL_LOCKS=0   # never refresh the agent's index
input=$(cat)
failed() { echo "codeeval hook: $*" >&2; exit 1; }

# json_str KEY: the first string value of KEY on stdin. A quoted key inside
# another string is escaped (\"key\"), so it does not match.
json_str() {
  tr -d '\n' | grep -oE "\"$1\"[[:space:]]*:[[:space:]]*\"([^\"\\\\]|\\\\.)*\"" | head -1 |
    sed -E -e 's/^"[^"]*"[[:space:]]*:[[:space:]]*"//' -e 's/"$//' \
      -e 's/\\u0026/\&/g' -e 's/\\u003[cC]/</g' -e 's/\\u003[eE]/>/g' -e 's/\\(["\/\\])/\1/g'
}

json() { local s=${1//\\/\\\\}; s=${s//\"/\\\"}; s=${s//$'\t'/\\t}; printf '"%s"' "${s//$'\n'/\\n}"; }

state=${LEGATO_HOOK_STATE_DIR:-}
[ -n "$state" ] && mkdir -p "$state" 2>/dev/null || failed "no state folder (LEGATO_HOOK_STATE_DIR=$state)"

# The binary: the path HOOK.yaml requires (a file, or a folder holding
# codeeval), else the codeeval resource of a Legato without requires.paths
# (the same, or several joined with ":"), else CODEEVAL_BIN, else PATH.
find_bin() {
  local p paths
  IFS=: read -r -a paths <<< "${LEGATO_HOOK_RESOURCE_CODEEVAL:-}"
  for p in "${LEGATO_HOOK_PATH_CODEEVAL:-}" ${paths[@]+"${paths[@]}"} "${CODEEVAL_BIN:-}"; do
    [ -n "$p" ] || continue
    [ -d "$p" ] && p="$p/codeeval"
    [ -f "$p" ] && [ -x "$p" ] && { echo "$p"; return; }
  done
  command -v "${CODEEVAL_BIN:-codeeval}" 2>/dev/null || command -v codeeval 2>/dev/null
}
bin=$(find_bin) || failed "no codeeval binary in the path HOOK.yaml requires (LEGATO_HOOK_PATH_CODEEVAL=${LEGATO_HOOK_PATH_CODEEVAL:-}): run codeeval hook install --tool legato again, or set CODEEVAL_BIN"

work=$(printf '%s' "$input" | json_str work_dir)
[ -n "$work" ] || work=$(printf '%s' "$input" | json_str cwd)
[ -n "$work" ] || work=$(pwd)
cd "$work" 2>/dev/null || failed "cannot enter the work tree $work"
git rev-parse --is-inside-work-tree >/dev/null 2>&1 || exit 0   # not a checkout: nothing to check
git rev-parse -q --verify HEAD >/dev/null 2>&1 || exit 0        # no commit to compare with

commit() { [ -n "$1" ] && git rev-parse -q --verify "$1^{commit}" 2>/dev/null; }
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
seed=$( { [ -r "${LEGATO_HOOK_SEED:-}" ] && json_str head < "$LEGATO_HOOK_SEED"; } 2>/dev/null)
if seed=$(commit "$seed"); then
  if ! ancestor "$seed" HEAD; then
    base=${fork:-$(git rev-parse HEAD)} why=${fork:+merge-base}
    why="${why:-HEAD}: history rewritten since the seed ${seed:0:12}"
  elif [ -n "$fork" ] && ! ancestor "$fork" "$seed"; then
    base=$fork why="merge-base: $from merged in"
  else
    base=$seed why="seed"
  fi
elif base=$(commit "${CODEEVAL_BASE:-}"); then
  why="CODEEVAL_BASE"
elif [ -n "$fork" ]; then
  base=$fork why="merge-base with $from"
else
  base=$(git rev-parse HEAD) why="HEAD"
fi

# shared: the checkout is on the default branch, so others may work in it.
shared() {
  local b r=refs/remotes/origin here
  here=$(git symbolic-ref -q HEAD) || return 1
  b=$(git symbolic-ref -q $r/HEAD 2>/dev/null)
  [ -n "$b" ] || b=$(git for-each-ref --count=1 --format='%(refname)' $r/main $r/master)
  [ -n "$b" ] || b=$(git for-each-ref --count=1 --format='%(refname)' refs/heads/main refs/heads/master)
  b=${b#refs/heads/}
  [ "$here" = "refs/heads/${b#$r/}" ]
}
head=$(git rev-parse HEAD) own=() scoped="" laststop=""
if [ "$why" != "CODEEVAL_BASE" ] && shared; then
  transcript=$(printf '%s' "$input" | json_str transcript_path)
  if [ -n "$transcript" ] && [ -r "$transcript" ]; then
    own=(--transcript "$transcript")
    scoped=$'\n'"Only the files this agent's transcript shows it or its subagents editing were checked: others may work in this checkout."
  else
    laststop="$state/last-stop"
    last=$(commit "$(cat "$laststop" 2>/dev/null)") && ancestor "$last" HEAD && ancestor "$base" "$last" &&
      base=$last why="last passing stop: others may work in this checkout"
  fi
fi
# passed: the next stop in a shared checkout starts from here.
passed() { [ -z "$laststop" ] || echo "$head" > "$laststop"; }

# The configuration's revision: the merge-base, else the seed, else the base
# at the execution's first stop (config-base), never a later one: without a
# seed or a default branch the base is HEAD, which moves with the agent.
if [ -n "$fork" ]; then
  cfgrev=$fork cfgwhy="merge-base with $from"
elif [ -n "$seed" ]; then
  cfgrev=$seed cfgwhy="seed"
elif ! cfgrev=$(commit "$(cat "$state/config-base" 2>/dev/null)"); then
  cfgrev=$base cfgwhy="first stop"
  echo "$cfgrev" > "$state/config-base"
else
  cfgwhy="first stop"
fi

# --tally records what this run raised, for codeeval votes (no check reads it).
session=${LEGATO_EXECUTION_ID:-$(printf '%s' "$input" | json_str session_id)}
args=(analyze --repo "$work" --base "$base" --config-rev "$cfgrev" --working-tree --checks quick --tally "${session:-legato}"
  --debt-fail-on "${CODEEVAL_DEBT_FAIL_ON:-structure}" --debt-budget "${CODEEVAL_DEBT_BUDGET:-10}"
  --defects-fail-on "${CODEEVAL_DEFECTS_FAIL_ON:-gate}" --cache-dir "$state/cache" --files 15 --top 10 --actions 8 --format md)
args+=(${own[@]+"${own[@]}"})
[ -n "${CODEEVAL_CONFIG:-}" ] && args+=(--config "$CODEEVAL_CONFIG")
[ -n "${CODEEVAL_PATHS:-}" ] && args+=(--path "$CODEEVAL_PATHS")
out=$("$bin" "${args[@]}" 2>"$state/analyze.err"); code=$?
if [ "$code" -eq 4 ]; then   # the configuration is not valid: block, so committing one cannot turn the hook off
  err=$(sed -n 's/^error: //p' "$state/analyze.err" | head -1)
  echo "CodeEval cannot check this stop: the repository's .codeeval.json at ${cfgrev:0:12} ($cfgwhy), where the hook reads its configuration, is not valid: ${err:-see codeeval analyze}. Fix the file there; until then every stop is blocked." >&2
  exit 2
fi
if [ "$code" -eq 5 ]; then   # too large to analyse: say so, never block
  passed
  printf '{"systemMessage": %s}\n' "$(json "CodeEval did not check this stop: $(sed -n 's/^codeeval: skipped: //p' "$state/analyze.err" | head -1)")"
  exit 0
fi
[ "$code" -eq 0 ] || [ "$code" -eq 3 ] || failed "codeeval analyze exited $code: $(tail -c 1000 "$state/analyze.err")"

shown="$state/shown" blocks="$state/blocks" judged="$state/judged" listed="$state/listed"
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
# hint: once per execution, the first block or hand-over says the agent can
# vote on a check (codeeval votes shows the tally to the owner), when the
# tally is on at the configuration's revision. want_hint asks codeeval (vote
# --enabled) only while the hint has not been shown.
hint=""
want_hint() {
  local q=(vote --enabled --repo "$work" --config-rev "$cfgrev")
  [ -f "$state/vote-hint" ] && return
  [ -n "${CODEEVAL_CONFIG:-}" ] && q+=(--config "$CODEEVAL_CONFIG")
  "$bin" "${q[@]}" >/dev/null 2>&1 && hint="Was a check here useful, or noise? \`codeeval vote <check> up|down --reason \"...\"\` records it (check names as in the report: lost-errors/log-and-continue, judgement/thin-wrapper, debt/complexity ...). A vote changes nothing by itself; the repository's owner reads the tally."
}
hinted() { [ -z "$hint" ] || : > "$state/vote-hint"; }
# offer: a stop that passes hands the new items over as context, not a block.
offer() {
  local new
  new=$(unasked "$(items "$out")" "$judged")
  [ -n "$new" ] && ! approved || return 0
  ask "$new"
  printf '%s\n' "${asked[@]}" >> "$judged"
  want_hint
  printf '{"hookSpecificOutput": {"hookEventName": "Stop", "additionalContext": %s}}\n' "$(json "$request${hint:+$'\n\n'$hint}")"
  hinted
}

[ "$code" -eq 0 ] && { passed; offer; exit 0; }
fp=$(printf '%s\n' "$out" | sed -n 's/^Failure fingerprint: `\([0-9a-f]*\)`.*/\1/p' | head -1)
[ -n "$fp" ] && [ -f "$shown" ] && grep -qx "$fp" "$shown" && { passed; offer; exit 0; }   # this failure was shown
count=$( [ -f "$blocks" ] && wc -l < "$blocks" || echo 0 )
[ "$count" -ge "${CODEEVAL_HOOK_MAX_BLOCKS:-3}" ] && { passed; offer; exit 0; }   # session budget spent
echo "${fp:-unknown}" >> "$shown"

if approved; then
  passed
  printf '{"systemMessage": "CodeEval found new findings since %s, but this branch'"'"'s pull request is already approved, so the stop was not blocked. To see them: codeeval analyze --base %s --working-tree --checks quick"}\n' "${base:0:12}" "${base:0:12}"
  exit 0
fi
echo block >> "$blocks"
request="" asked=()
judge=$(unasked "$(items "$out")" "$listed")   # not "$judged": Legato may have dropped what a pass offered
if [ -n "$judge" ]; then
  ask "$judge"
  printf '%s\n' "${asked[@]}" | tee -a "$listed" >> "$judged"
fi
want_hint

msg="codeeval analyze failed: fix what this change introduced, or explain in your reply why it is justified. Work down \"Do this first\": reuse existing code before deleting dead code, and both before restructuring.
Base: ${base:0:12} ($why), compared with the working tree.$scoped
This is reported once: the same findings will not block again. For a false positive, add \`codeeval-ignore <rule-id>: <reason>\` on or above the line rather than reshaping correct code.

$(report "$out")"
# Legato's limit is 10,000 characters with its own prefix. Counted in bytes,
# and cut at a line's end, so no character is split.
LC_ALL=C
limit=$((9000 - ${#request} - ${#hint}))
if [ "${#msg}" -gt "$limit" ]; then
  msg=${msg:0:$((limit - 100))}
  msg="${msg%$'\n'*}"$'\n'"(report cut to fit)"
fi
printf '%s\n' "$msg" >&2
[ -n "$request" ] && printf '\n%s\n' "$request" >&2
[ -n "$hint" ] && printf '\n%s\n' "$hint" >&2
hinted
exit 2
