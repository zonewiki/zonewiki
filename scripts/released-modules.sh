#!/bin/sh
# The modules a released binary links are today's three, goldmark,
# golang.org/x/text and golang.org/x/sys (Linux's build: the format's
# statx) (and zonefiles, Zonewiki's own files), whatever else
# go/go.mod names: the SQLite store's driver is there for the build with
# the tag sqlitestore alone (Pins and vendored libraries in
# docs/spec/security.md). go version -m reads what each binary was built
# from; a module beyond those, or a binary it can't read, fails.
#
#   scripts/released-modules.sh BINARY…   (run.sh binaries, run.sh test)
#
# tests/test_image.py reads the list (ALLOWED) for the notices a release
# carries.
set -e
ALLOWED="github.com/yuin/goldmark golang.org/x/sys golang.org/x/text zonefiles"
[ $# -gt 0 ] || { echo "released-modules.sh: no binary named" >&2; exit 1; }
for bin in "$@"; do
  info=$(go version -m "$bin")
  deps=$(printf '%s\n' "$info" | sed -n 's/^[[:space:]]*dep[[:space:]][[:space:]]*\([^[:space:]]*\).*/\1/p')
  case " $(echo $deps) " in
    *" github.com/yuin/goldmark "*) ;;
    *) echo "$bin: go version -m names no goldmark, so its modules weren't read." >&2; exit 1 ;;
  esac
  for mod in $deps; do
    case " $ALLOWED " in
      *" $mod "*) ;;
      *) echo "$bin links $mod, which a released binary may not (only $ALLOWED): build it without the tag sqlitestore, and import the driver only in files with that tag (go/internal/sqlitestore, go/sqlitestore.go)." >&2
         exit 1 ;;
    esac
  done
done
