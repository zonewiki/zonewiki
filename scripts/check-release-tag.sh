#!/bin/sh
# Checks a release tag in CI before anything of it is released (Release
# binaries in docs/spec/deployment.md):
#
#   scripts/check-release-tag.sh v0.9.0
#
# The tag is the version the binary says (go/internal/store/config.go), and
# its message, the release's notes, mentions no one on GitHub
# (scripts/check-tag-message.sh). actions/checkout may leave the tag
# lightweight, without its message: it is fetched as it is first. run.sh test
# runs this on a v* tag, and scripts/ci-check.sh where it leaves the checks out.
set -e

if [ "$#" -ne 1 ]; then
  echo "Usage: $0 TAG" >&2
  exit 2
fi
cd "$(dirname "$0")/.."

if ! grep -qxF "const Version = \"${1#v}\"" go/internal/store/config.go; then
  echo "The tag $1 isn't the version in go/internal/store/config.go ($(grep '^const Version = ' go/internal/store/config.go)):" \
       "raise the version in a commit, then tag that commit." >&2
  exit 1
fi
git fetch -q --no-tags origin "+refs/tags/$1:refs/tags/$1" || true
scripts/check-tag-message.sh "$1"
