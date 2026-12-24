#!/bin/sh
# Prints the pattern of the guards' names (docs/spec/testing.md, Guards):
# ./run.sh test in CI leaves them out with it (go test -skip), and
# ./run.sh quick runs every package's guards by it (-run):
#
#   scripts/guardnames.sh [FOLDER]               (go/ without one)
#   scripts/guardnames.sh --packages [FOLDER]    their packages instead (. ./internal/x), one a line
#   scripts/guardnames.sh --below [FOLDER]       those packages without the root
#
# The names are read from the *_guard_test.go files, each matched whole:
# ^(TestA|TestB)$. It fails without printing anything when it finds none
# (an empty answer is none to "which are the guards"), when a folder or
# file can't be read (those found beside it aren't all), and
# when a test in another file has a guard's name: -skip goes by the name in
# every package, and would drop that test too.
set -e
asked=
case "$1" in --packages|--below) asked=$1; shift ;; esac
cd "${1:-$(dirname "$0")/../go}"

# Each reader's exit code counts, so none stands inside a pipe. The lists
# split on their spaces below: a Go file's name has none.
files=$(find . -name '*_test.go')
guards=$(printf '%s\n' "$files" | sed -n '/_guard_test\.go$/p')
names=
if [ -n "$guards" ]; then
  names=$(sed -n 's/^func \(Test[A-Za-z0-9_]*\)(.*/\1/p' $guards)
  names=$(printf '%s\n' "$names" | sort -u | paste -s -d '|' -)
fi
if [ -z "$names" ]; then
  echo "scripts/guardnames.sh: no test in a *_guard_test.go file under $(pwd): the guards can't be told from the other tests." >&2
  exit 1
fi
others=$(printf '%s\n' "$files" | sed '/_guard_test\.go$/d')
# grep: 1 is none found, above it a file it couldn't read.
also=$(grep -HE "^func ($names)\(" /dev/null $others) || [ $? -eq 1 ]
if [ -n "$also" ]; then
  echo "scripts/guardnames.sh: a test has a guard's name and would be left out with it; rename one:" >&2
  printf '%s\n' "$also" >&2
  exit 1
fi
if [ -z "$asked" ]; then
  printf '^(%s)$\n' "$names"
  exit
fi
packages=$(dirname $guards | sort -u)
if [ "$asked" = --below ]; then
  packages=$(printf '%s\n' "$packages" | sed '/^\.$/d')
  if [ -z "$packages" ]; then
    echo "scripts/guardnames.sh: no *_guard_test.go file below $(pwd): the packages' guards can't be found." >&2
    exit 1
  fi
fi
printf '%s\n' "$packages"
