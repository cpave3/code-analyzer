#!/usr/bin/env bash
# Legato plugin action "analyze": CodeEval's report on a range of the agent's
# work, as JSON on stdout, for the plugin's page. Written by
# `codeeval plugin install --tool legato`.
#
# Legato runs it when the page asks, in a sandbox of its own: in the agent's
# work tree, read-only, with no network and none of the operator's
# environment; only $HOME and /tmp are writable, and both go when it ends.
# Its arguments come on stdin with the agent's context:
#   {"version": 1, "plugin", "action", "args": {...}, "context": {...}}
# args: from (a commit, required), to (a commit), tree (bool: the working
# tree instead of a commit), checks (all, the default, or quick).
#
# Exit 0 with the report; 127 when there is no codeeval binary, with how to
# install it on stderr; anything else is codeeval's error.
set -u
export GIT_OPTIONAL_LOCKS=0

# args: the "args" object of stdin. Its values are commits, booleans and
# choices, so it holds no braces; the context after it is never read.
args=$(tr -d '\n' | grep -oE '"args"[[:space:]]*:[[:space:]]*\{[^{}]*\}' | head -1)
# arg KEY: the value of KEY in args, without quotes.
arg() { printf '%s' "$args" | grep -oE "\"$1\"[[:space:]]*:[[:space:]]*(\"[^\"]*\"|true|false)" | head -1 | sed -E 's/^"[^"]*"[[:space:]]*:[[:space:]]*"?//; s/"$//'; }

# The binary: the path PLUGIN.yaml requires (a file, or a folder holding
# codeeval), else CODEEVAL_BIN, else PATH.
find_bin() {
  local p
  for p in "${LEGATO_PLUGIN_PATH_CODEEVAL:-}" "${CODEEVAL_BIN:-}"; do
    [ -n "$p" ] || continue
    [ -d "$p" ] && p="$p/codeeval"
    [ -f "$p" ] && [ -x "$p" ] && { echo "$p"; return; }
  done
  command -v codeeval 2>/dev/null
}
if ! bin=$(find_bin); then
  echo "codeeval: no binary at ${LEGATO_PLUGIN_PATH_CODEEVAL:-the path PLUGIN.yaml requires}. Install a CodeEval release in ~/.local/share/codeeval and point its current link at it (task release, in the code-analyzer repository), then run: codeeval plugin install --tool legato" >&2
  exit 127
fi

from=$(arg from) to=$(arg to) checks=$(arg checks)
[ -n "$from" ] || { echo "codeeval: no from commit given" >&2; exit 2; }
work=${LEGATO_PLUGIN_WORK_TREE:-$(pwd)}
run=(analyze --repo "$work" --base "$from" --checks "${checks:-all}" --format json
  --debt-fail-on none --defects-fail-on none --cache-dir "${TMPDIR:-/tmp}/codeeval-cache" --files 0)
if [ "$(arg tree)" = "true" ]; then
  run+=(--working-tree)
else
  run+=(--target "${to:-HEAD}")
fi
exec "$bin" "${run[@]}"
