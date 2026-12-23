#!/bin/sh
# One of the checks in Forgejo's CI (.forgejo/workflows/ci.yml):
#
#   scripts/ci-check.sh test|e2e|leaks
#
# Runs ./run.sh CHECK, but for one case: a pushed v* tag on a commit whose
# checks all passed in main's run already (scripts/main-checked.mjs). Then
# only the tag itself is checked, which main's run couldn't. On any doubt the
# check runs (A tag after main's run in docs/spec/deployment.md).
# CHECKS_TOKEN is the run's own token, to read the repository's runs.
set -e

if [ "$#" -ne 1 ]; then
  echo "Usage: $0 CHECK" >&2
  exit 2
fi
cd "$(dirname "$0")/.."

case "$GITHUB_EVENT_NAME $GITHUB_REF" in
  "push refs/tags/v"*)
    if sha=$(git rev-parse HEAD) && run=$(node scripts/main-checked.mjs "$1" "$sha") && [ -n "$run" ]; then
      scripts/check-release-tag.sh "${GITHUB_REF#refs/tags/}"
      echo "Not run again: ./run.sh $1. Every check passed on this commit ($sha) in main's run $run."
      exit 0
    fi
    ;;
esac
unset CHECKS_TOKEN
exec ./run.sh "$1"
