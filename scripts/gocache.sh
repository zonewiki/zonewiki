#!/bin/sh
# Run a command that uses Go's build cache (the zt-gocache volume of
# ./run.sh quick and ask), clearing the cache first when it has grown past
# 100 GB: gocache.sh COMMAND…. Go drops only what went unused for five days
# and has no limit of size; many worktrees filled 328 GB in two days
# (2026-12-22). Every command holds the cache's lock shared while it runs
# (fd 8, which the command inherits), and it is cleared only by one that
# gets it alone: Go can't build from a cache cleared under it. Measuring
# takes a while, so it is done at most once an hour.
dir=${GOCACHE:-/root/.cache/go-build}
cap=${ZONE_GOCACHE_CAP_KB:-97656250}
# The redirect is tried in a subshell: in this shell a failing one would end
# the script (":" is a special builtin), and the command would never run.
if command -v flock >/dev/null 2>&1 && mkdir -p "$dir" && ( : >>"$dir/zone.lock" ) 2>/dev/null; then
  exec 8>>"$dir/zone.lock"
  if flock -n -x 8; then
    if [ -z "$(find "$dir/zone.checked" -mmin -60 2>/dev/null)" ]; then
      size=$(du -sk "$dir" | cut -f1)
      case $size in
        ''|*[!0-9]*) echo "gocache.sh: couldn't measure the Go build cache; its cap isn't checked." >&2 ;;
        *)
          if [ "$size" -gt "$cap" ]; then
            echo "The Go build cache (zt-gocache) is over its cap: clearing it; this run builds from scratch…" >&2
            go clean -cache || echo "gocache.sh: clearing the Go build cache failed." >&2
          fi
          touch "$dir/zone.checked" ;;
      esac
    fi
  elif [ -n "$(find "$dir/zone.checked" -mmin +1440 2>/dev/null)" ]; then
    echo "gocache.sh: the Go build cache hasn't been measured for a day, as something always holds $dir/zone.lock." >&2
  fi
  if ! flock -n -s 8; then
    echo "Waiting for another command to measure or clear the Go build cache…" >&2
    flock -s 8
  fi
fi
exec "$@"
