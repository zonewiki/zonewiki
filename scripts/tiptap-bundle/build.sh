#!/bin/sh
# Builds public/vendor/tiptap/: tiptap.js, the visual editor's one bundle,
# with Tiptap's LICENSE and the notices of every package bundled
# (THIRD_PARTY_LICENSES). Run only to update the library: raise the versions
# in package.json, regenerate package-lock.json, run this, commit its output
# (Pins and vendored libraries in docs/spec/security.md). The packages are
# installed as the lock names them (each by its hash), without install
# scripts, outside the repository, in a new temp folder removed at the end.
# The three files are written there first and moved into place only when all
# three are made, so a failed run leaves the committed ones as they were.
#
#   scripts/tiptap-bundle/build.sh
set -eu
here=$(cd "$(dirname "$0")" && pwd)
repo=$(cd "$here/../.." && pwd)
out="$repo/public/vendor/tiptap"
work=$(mktemp -d)
trap 'rm -rf "${work:?}"' EXIT
case "$work/" in "$repo"/*) echo "$0: $work is inside the repository" >&2; exit 2 ;; esac
cp "$here/package.json" "$here/package-lock.json" "$here/entry.js" "$here/licenses.js" "$work/"
(cd "$work" && npm ci --ignore-scripts --no-audit --no-fund >/dev/null)

# Tiptap's ordered list takes an item's text to start one column after its
# number, forgetting the "." ("1. " is three columns, not two), so a code
# block in an item gained a space at every save (spike finding, 3.35.2).
# A new version that changed the line stops the build here: check whether
# it still needs the fix.
old='const contentIndent = indentLevel + marker.length + 1;'
new='const contentIndent = indentLevel + marker.length + _separator.length + 1;'
for f in "$work"/node_modules/@tiptap/extension-list/dist/index.js "$work"/node_modules/@tiptap/extension-list/dist/index.cjs; do
  grep -qF "$old" "$f" || { echo "$0: the contentIndent patch no longer applies to $f" >&2; exit 1; }
  sed -i "s/$old/$new/" "$f"
  grep -qF "$new" "$f"
done

versions=$(cd "$work" && node -e '
const d = require("./package.json").dependencies;
console.log(Object.keys(d).map(n => `${n}@${d[n]}`).join(" "))')
mkdir -p "$work/out"
(cd "$work" && ./node_modules/.bin/esbuild entry.js --bundle --format=esm --minify \
  --legal-comments=eof --target=es2020 --metafile=meta.json \
  --banner:js="/*! Tiptap for Zonewiki, made by scripts/tiptap-bundle/build.sh (contentIndent patched) from: $versions */" \
  --outfile="$work/out/tiptap.js")
cp "$work/node_modules/@tiptap/core/LICENSE.md" "$work/out/LICENSE"
(cd "$work" && node licenses.js meta.json) > "$work/out/THIRD_PARTY_LICENSES"
mkdir -p "$out"
mv "$work/out/tiptap.js" "$work/out/LICENSE" "$work/out/THIRD_PARTY_LICENSES" "$out/"
ls -l "$out"
