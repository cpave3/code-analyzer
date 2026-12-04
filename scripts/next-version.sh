#!/usr/bin/env bash
# Print the version a release would get: the highest vX.Y.Z tag with its
# patch, minor or major part raised.
#
#   scripts/next-version.sh patch|minor|major
#
# Without a release tag the base is 0.9.3, the last version built before
# releases were tagged, so the first `major` release is 1.0.0.
set -eu
bump=${1:-}
case "$bump" in
  patch|minor|major) ;;
  *) echo "usage: $0 patch|minor|major" >&2; exit 2 ;;
esac
latest=$(git tag --list 'v[0-9]*.[0-9]*.[0-9]*' | grep -E '^v[0-9]+\.[0-9]+\.[0-9]+$' | sed 's/^v//' | sort -t. -k1,1n -k2,2n -k3,3n | tail -n 1 || true)
IFS=. read -r major minor patch <<< "${latest:-0.9.3}"
case "$bump" in
  patch) patch=$((patch + 1)) ;;
  minor) minor=$((minor + 1)); patch=0 ;;
  major) major=$((major + 1)); minor=0; patch=0 ;;
esac
echo "$major.$minor.$patch"
