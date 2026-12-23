#!/bin/sh
# Prints what go test takes to run the fault points' tests, for ./run.sh
# test: -run=^(TestA|TestB)$ and then their packages (./internal/store …).
#
#   scripts/faultpointtests.sh [FOLDER]    (go/ without one)
#
# They are read from the test files built only with the tag faultpoints
# (docs/spec/testing.md), so that none is forgotten: a list kept by hand
# left three out. It fails when it finds none.
set -e
cd "${1:-$(dirname "$0")/../go}"

files=$(find . -name '*_test.go' -exec grep -l '^//go:build .*faultpoints' {} + | sort)
if [ -z "$files" ]; then
  echo "scripts/faultpointtests.sh: no test file built with the tag faultpoints under $(pwd)." >&2
  exit 1
fi
names=$(sed -n 's/^func \(Test[A-Za-z0-9_]*\)(.*/\1/p' $files | sort -u | paste -s -d '|' -)
printf '^(%s)$ %s\n' "$names" "$(dirname $files | sort -u | paste -s -d ' ' -)" | sed 's/^/-run=/'
