#!/bin/sh
# Packs the big vendored bundles of a copy of public/ for a release build:
# each .js and .css under DIR/vendor/ over 100 KB (Mermaid, KaTeX and
# highlight.js's scripts) is replaced by name.gz (gzip -9n: the same bytes
# every time), which the server serves at the name without .gz (servePacked
# in go/internal/web/static.go). Smaller ones aren't worth it: they gzip on
# the fly. Prints each packed file's path below DIR. Never run it on the
# checkout: the bundles are committed raw, so they stay readable.
#
#   scripts/pack-vendor.sh DIR
set -euf  # f: a name with [ or * is packed as it is, not matched as a pattern
[ $# -eq 1 ] && [ -d "$1/vendor" ] || { echo "usage: $0 DIR (a copy of public/)" >&2; exit 2; }
cd "$1"
names=$(find vendor -type f \( -name '*.js' -o -name '*.css' \) -size +100k)
# Nothing to pack is a broken build, not one to finish with the bundles raw.
[ -n "$names" ] || { echo "$0: no bundle over 100 KB in $1/vendor" >&2; exit 1; }
IFS='
'
for name in $names; do
  gzip -9n -- "$name"
  echo "$name"
done
