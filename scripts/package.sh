#!/usr/bin/env bash
# Build a release archive for this machine's platform:
# OUT/codeeval_VERSION_OS_ARCH.tar.gz, holding the folder scripts/release.sh
# builds, with the binary stamped VERSION. Fails unless `codeeval version`
# reports VERSION. Prints the archive's path.
#
#   scripts/package.sh VERSION [OUT]   (default OUT: bin/dist)
set -eu
root=$(cd "$(dirname "$0")/.." && pwd)
version=${1:?usage: $0 VERSION [OUT]}
out=${2:-$root/bin/dist}
name="codeeval_${version}_$(go env GOOS)_$(go env GOARCH)"
mkdir -p "$out"
out=$(cd "$out" && pwd)
rm -rf "${out:?}/$name"
CODEEVAL_VERSION=$version "$root/scripts/release.sh" "$out/$name" > /dev/null
got=$("$out/$name/codeeval" version)
case "$got" in
  "codeeval $version "*) ;;
  *) echo "the packaged binary reports \"$got\", not version $version" >&2; exit 1 ;;
esac
tar -czf "$out/$name.tar.gz" -C "$out" "$name"
echo "$out/$name.tar.gz"
