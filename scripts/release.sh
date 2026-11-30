#!/usr/bin/env bash
# Build a release folder: the codeeval binary, the Claude Code integration's
# README and skill, and legato-hook/ (the Legato managed hook, as embedded in
# the binary).
#
#   scripts/release.sh [DIR]   (default bin/release/<short commit>)
#
# To install it, put the folder in ~/.local/share/codeeval and move the
# `current` link there to it: that is the path the hook's HOOK.yaml requires,
# and `codeeval hook install --tool legato` links through it, so the hook
# follows. Installed elsewhere, that command writes the hook's files instead.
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
mkdir -p "$dir/legato-hook"
install -m 644 "$root/integrations/legato/HOOK.yaml" "$dir/legato-hook/HOOK.yaml"
install -m 755 "$root/integrations/legato/stop-analyze.sh" "$dir/legato-hook/stop-analyze.sh"
echo "$dir"
