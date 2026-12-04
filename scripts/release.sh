#!/usr/bin/env bash
# Build a release folder: the codeeval binary, the Claude Code integration's
# README and skill, legato-hook/ (the Legato managed hook) and legato-plugin/
# (the Legato plugin), as embedded in the binary.
#
#   scripts/release.sh [DIR]   (default bin/release/<short commit>)
#
# CODEEVAL_VERSION=X.Y.Z stamps the binary with that version (`codeeval
# version`, and tool.version in every report); without it the binary is a
# dev build named by its commit.
#
# To install it, put the folder in ~/.local/share/codeeval and move the
# `current` link there to it: that is the path the hook's HOOK.yaml and the
# plugin's PLUGIN.yaml require, and `codeeval hook install --tool legato` and
# `codeeval plugin install --tool legato` link through it, so both follow. Installed elsewhere, that command writes the hook's files instead.
set -eu
root=$(cd "$(dirname "$0")/.." && pwd)
dir=${1:-$root/bin/release/$(git -C "$root" rev-parse --short=7 HEAD)}
mkdir -p "$dir"
dir=$(cd "$dir" && pwd)
if [ -n "${CODEEVAL_RELEASE_BIN:-}" ]; then   # an already built binary (tests)
  cp "$CODEEVAL_RELEASE_BIN" "$dir/codeeval"
else
  ldflags=
  if [ -n "${CODEEVAL_VERSION:-}" ]; then
    ldflags="-X github.com/cameron/code-evaluator/internal/report.ToolVersion=$CODEEVAL_VERSION"
  fi
  (cd "$root" && go build -trimpath -ldflags "$ldflags" -o "$dir/codeeval" ./cmd/codeeval)
fi
cp "$root/integrations/claude-code/README.md" "$dir/README.md"
cp "$root/integrations/claude-code/skills/codeeval-complexity/SKILL.md" "$dir/SKILL.md"
mkdir -p "$dir/legato-hook"
install -m 644 "$root/integrations/legato/HOOK.yaml" "$dir/legato-hook/HOOK.yaml"
install -m 755 "$root/integrations/legato/stop-analyze.sh" "$dir/legato-hook/stop-analyze.sh"
mkdir -p "$dir/legato-plugin"
install -m 644 "$root/integrations/legato-plugin/PLUGIN.yaml" "$dir/legato-plugin/PLUGIN.yaml"
install -m 755 "$root/integrations/legato-plugin/run.sh" "$dir/legato-plugin/run.sh"
install -m 644 "$root/integrations/legato-plugin/index.html" "$dir/legato-plugin/index.html"
echo "$dir"
