#!/bin/sh
# Run a command that uses Go's build cache (the zt-gocache volume of
# ./run.sh quick and ask), trimming the cache first when it has grown past
# 100 GB: gocache.sh COMMAND…. Go drops only what went unused for five days
# and has no limit of size; many worktrees filled 328 GB in two days
# (2026-12-22). Every command holds the cache's lock shared while it runs
# (fd 8, which the command inherits), and it is trimmed only by one that
# gets it alone: Go can't build from a cache trimmed under it. Measuring
# takes a while, so it is done at most once an hour.
#
# The trim deletes the entries that went unused longest until three quarters
# of the cap are left: at the 7 GB an hour of those two days the next trim is
# some hours away, and what the running work built stays. An entry's mtime
# says when it was last used (Go sets it on use, at most once an hour), and an
# action (-a) without its output (-d), or the reverse, is a cache miss to Go.
dir=${GOCACHE:-/root/.cache/go-build}
cap=${ZONE_GOCACHE_CAP_KB:-97656250}

measure() { du -sk "$dir/" | cut -f1; }

# trim KB: deletes the oldest entries that take KB on disk together. Only
# names Go gives an entry pass, so none needs quoting; an executable's -d is a
# folder, which du sums up.
trim() (
  CDPATH= cd -- "$dir" &&
    du -ak -d 2 --time --time-style=+%s . | sort -k2,2n |
    awk -F '\t' -v need="$1" '
      freed < need && $3 ~ /^\.\/[0-9a-f][0-9a-f]\/[0-9a-f]+-[ad]$/ { freed += $1; print $3 }' |
      xargs -r rm -rf --
)

# The redirect is tried in a subshell: in this shell a failing one would end
# the script (":" is a special builtin), and the command would never run.
if command -v flock >/dev/null 2>&1 && mkdir -p "$dir" && ( : >>"$dir/zone.lock" ) 2>/dev/null; then
  exec 8>>"$dir/zone.lock"
  if flock -n -x 8; then
    if [ -z "$(find "$dir/zone.checked" -mmin -60 2>/dev/null)" ]; then
      size=$(measure)
      case $size in
        ''|*[!0-9]*) echo "gocache.sh: couldn't measure the Go build cache; its cap isn't checked." >&2 ;;
        *)
          if [ "$size" -gt "$cap" ]; then
            echo "The Go build cache (zt-gocache) is over its cap: deleting what went unused longest…" >&2
            trim $((size - cap * 3 / 4))
            size=$(measure)
            [ "${size:-$((cap + 1))}" -le "$cap" ] ||
              echo "gocache.sh: trimming failed: the Go build cache is still over its cap." >&2
          fi
          touch "$dir/zone.checked" ;;
      esac
    fi
  elif [ -n "$(find "$dir/zone.checked" -mmin +1440 2>/dev/null)" ]; then
    echo "gocache.sh: the Go build cache hasn't been measured for a day, as something always holds $dir/zone.lock." >&2
  fi
  if ! flock -n -s 8; then
    echo "Waiting for another command to measure or trim the Go build cache…" >&2
    flock -s 8
  fi
fi
exec "$@"
