#!/usr/bin/env bash
# Build a release folder: the codeeval binary, the Claude Code integration's
# README and skill, and legato-hook/ (the Legato managed hook, written by the
# binary's own `hook install --tool legato --copy`).
#
#   scripts/release.sh [DIR]   (default bin/release/<short commit>)
#
# To install it, put the folder beside the others and move the `current` link
# to it: `codeeval hook install --tool legato` links through `current`, so
# the hook follows.
set -eu
root=$(cd "$(dirname "$0")/.." && pwd)
dir=${1:-$root/bin/release/$(git -C "$root" rev-parse --short=7 HEAD)}
mkdir -p "$dir"
dir=$(cd "$dir" && pwd)
if [ -n "${CODEEVAL_RELEASE_BIN:-}" ]; then   # an already built binary (tests)
  cp "$CODEEVAL_RELEASE_BIN" "$dir/codeeval"
else
  (cd "$root" && go build -o "$dir/codeeval" ./cmd/codeeval)
fi
cp "$root/integrations/claude-code/README.md" "$dir/README.md"
cp "$root/integrations/claude-code/skills/codeeval-complexity/SKILL.md" "$dir/SKILL.md"
"$dir/codeeval" hook install --tool legato --copy --dir "$dir/legato-hook" >/dev/null
echo "$dir"
