#!/usr/bin/env bash
# Read and stamp CHANGELOG.md for a release.
#
#   scripts/changelog.sh notes [VERSION]   print the section's entries: the
#                                          "## Unreleased" section, or the
#                                          "## VERSION" one; exit 1 if it is empty
#   scripts/changelog.sh stamp VERSION DATE
#                                          turn "## Unreleased" into
#                                          "## VERSION (DATE)" under a new,
#                                          empty "## Unreleased"
#
# CHANGELOG (default CHANGELOG.md beside this script's parent) names the file.
set -eu
file=${CHANGELOG:-$(cd "$(dirname "$0")/.." && pwd)/CHANGELOG.md}
cmd=${1:-}
case "$cmd" in
  notes)
    heading=${2:-Unreleased}
    notes=$(awk -v h="$heading" '
      /^## / { if (in_section) exit; split(substr($0, 4), w, " "); in_section = (w[1] == h); next }
      in_section { line[++n] = $0; if ($0 ~ /[^[:space:]]/) { if (!first) first = n; last = n } }
      END { for (i = first; first && i <= last; i++) print line[i] }
    ' "$file")
    if [ -z "$notes" ]; then
      echo "CHANGELOG has no entries under \"## $heading\"" >&2
      exit 1
    fi
    printf '%s\n' "$notes"
    ;;
  stamp)
    version=${2:?usage: $0 stamp VERSION DATE}
    date=${3:?usage: $0 stamp VERSION DATE}
    if ! grep -qx '## Unreleased' "$file"; then
      echo "CHANGELOG has no \"## Unreleased\" heading" >&2
      exit 1
    fi
    if grep -Eq "^## $version( |\$)" "$file"; then
      echo "CHANGELOG already has a \"## $version\" section" >&2
      exit 1
    fi
    tmp=$(mktemp)
    awk -v v="$version" -v d="$date" '
      !done && $0 == "## Unreleased" { print; print ""; print "## " v " (" d ")"; done = 1; next }
      { print }
    ' "$file" > "$tmp"
    cat "$tmp" > "$file"
    rm -f "$tmp"
    ;;
  *)
    echo "usage: $0 notes [VERSION] | stamp VERSION DATE" >&2
    exit 2
    ;;
esac
