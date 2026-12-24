#!/bin/sh
# Prints what go test takes to run the fault points' tests, for ./run.sh
# test and quick: -run=^(TestA|TestB)$ and then their packages
# (./internal/store …).
#
#   scripts/faultpointtests.sh [FOLDER]    (go/ without one)
#   scripts/faultpointtests.sh --of "PKG…" [--covering "PKG…"] [--run RE] [FOLDER]
#
# They are read from the test files built only with the tag faultpoints
# (docs/spec/testing.md), so that none is forgotten: a list kept by hand
# left three out. It fails when it finds none.
#
# --of (quick's): those of the packages named alone (./internal/store, .,
# ./...), and nothing where they have none. --covering: beside them those
# that cover one of its packages: the tests of a package that imports it,
# itself or through others, where it writes through atomicfile, whose writes
# the points stop.
# The root, which imports everything, only where it is named itself.
# --run: those alone whose name RE finds; one with a / (a subtest's) isn't
# matched here, and is go test's to match.
set -e
of= covering= run=
while :; do
  case "$1" in
    --of) of=$2; shift 2 ;;
    --covering) covering=$2; shift 2 ;;
    --run) run=$2; shift 2 ;;
    *) break ;;
  esac
done
cd "${1:-$(dirname "$0")/../go}"

files=$(find . -name '*_test.go' -exec grep -l '^//go:build .*faultpoints' {} + | sort)
if [ -z "$files" ]; then
  echo "scripts/faultpointtests.sh: no test file built with the tag faultpoints under $(pwd)." >&2
  exit 1
fi

# covering: the packages (./internal/wiki …) whose tests reach one of
# --covering's that imports atomicfile, or atomicfile itself.
covering() {
  module=$(go list -m) || return
  imports=$(go list -buildvcs=false -tags faultpoints -f '{{.ImportPath}} {{join .Imports " "}}' $covering) || return
  reach=$(go list -buildvcs=false -tags faultpoints -test -f '{{.ImportPath}} {{join .Deps " "}}' $(dirname $files | sort -u)) || return
  printf '%s\n==\n%s\n' "$imports" "$reach" | awk -v m="$module/" '
    $1 == "==" { tests = 1; next }
    !tests { for (i = 1; i <= NF; i++) if ($i == m "internal/atomicfile") writes[$1] = 1; next }
    # A package with its tests is PKG.test; the root is the module, no m before it.
    index($1, m) == 1 && sub(/\.test$/, "", $1) {
      for (i = 2; i <= NF; i++) if ($i in writes) { print "./" substr($1, length(m) + 1); next }
    }'
}

if [ -n "$of" ]; then
  if [ -n "$covering" ]; then more=$(covering) || exit 1; of="$of $more"; fi
  kept=
  for f in $files; do
    d=$(dirname "$f")
    for p in $of; do
      case "$p" in
        "$d"|"$d/.") ;;
        */...) case "$d/" in "${p%...}"*) ;; *) continue ;; esac ;;
        *) continue ;;
      esac
      kept="$kept $f"
      break
    done
  done
  files=$kept
fi

case "$run" in
  ""|*/*) ;;
  *)
    kept=
    for f in $files; do
      code=0
      sed -n 's/^func \(Test[A-Za-z0-9_]*\)(.*/\1/p' "$f" | grep -qP -e "$run" || code=$?
      case $code in
        0) kept="$kept $f" ;;
        1) ;;
        *) echo "scripts/faultpointtests.sh: grep can't read the pattern '$run'." >&2; exit 1 ;;
      esac
    done
    files=$kept ;;
esac
[ -n "$files" ] || exit 0

names=$(sed -n 's/^func \(Test[A-Za-z0-9_]*\)(.*/\1/p' $files | sort -u)
case "$run" in ""|*/*) ;; *) names=$(printf '%s\n' "$names" | grep -P -e "$run") ;; esac
printf -- '-run=^(%s)$ %s\n' "$(printf '%s\n' "$names" | paste -s -d '|' -)" "$(dirname $files | sort -u | paste -s -d ' ' -)"
