#!/bin/sh
# Prints the pattern of the guards' names (docs/spec/testing.md, Guards):
# ./run.sh test in CI leaves them out with it (go test -skip), and
# ./run.sh quick runs package main's guards by it (-run):
#
#   scripts/guardnames.sh [FOLDER]    (go/ without one)
#
# The names are read from the *_guard_test.go files, each matched whole:
# ^(TestA|TestB)$. It fails without printing one when it finds no name
# (an empty pattern is no answer to "which are the guards"), and
# when a test in another file has a guard's name: -skip goes by the name in
# every package, and would drop that test too.
set -e
cd "${1:-$(dirname "$0")/../go}"

names=$(find . -name '*_guard_test.go' -exec sed -n 's/^func \(Test[A-Za-z0-9_]*\)(.*/\1/p' {} + | sort -u | paste -s -d '|' -)
if [ -z "$names" ]; then
  echo "scripts/guardnames.sh: no test in a *_guard_test.go file under $(pwd): the guards can't be told from the other tests." >&2
  exit 1
fi
also=$(find . -name '*_test.go' ! -name '*_guard_test.go' -exec grep -HE "^func ($names)\(" {} + || true)
if [ -n "$also" ]; then
  echo "scripts/guardnames.sh: a test has a guard's name and would be left out with it; rename one:" >&2
  printf '%s\n' "$also" >&2
  exit 1
fi
printf '^(%s)$\n' "$names"
