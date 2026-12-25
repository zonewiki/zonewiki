#!/bin/sh
# Run a command that uses Go's build cache (the zt-gocache volume of
# ./run.sh quick and ask), trimming the cache first when it has grown past
# 100 GB: gocache.sh COMMAND…. Go drops only what went unused for five days
# and has no limit of size; many worktrees filled 328 GB in two days
# (2026-12-22). Every command holds the cache's lock (zone.lock) shared while
# it runs (fd 8, which the command inherits), and it is trimmed only by one
# that gets it alone: Go can't build from a cache trimmed under it.
#
# Measuring takes a while, so one command does it once an hour
# (zone.checked), whoever else runs; zone.measuring keeps a second one from
# doing it too. Over the cap it waits for the lock, ten minutes at most, then
# trims, or says that it couldn't and leaves it to the next hour. As running
# commands overlap all day, those that start meanwhile queue behind it: it
# holds the gate (zone.gate) alone while it waits and trims, and every command
# passes the gate before it takes the lock, waiting there no longer than ten
# minutes either. A trim under way is always waited for.
#
# The trim deletes the entries that went unused longest until three quarters
# of the cap are left: at the 7 GB an hour of those two days the next trim is
# some hours away, and what the running work built stays. An entry's mtime
# says when it was last used (Go sets it on use, at most once an hour), and an
# action (-a) without its output (-d), or the reverse, is a cache miss to Go.
dir=${GOCACHE:-/root/.cache/go-build}
cap=${ZONE_GOCACHE_CAP_KB:-97656250}
wait=${ZONE_GOCACHE_WAIT_S:-600}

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

# alone: takes the gate, then the cache's lock, exclusively. The lock stays
# with the script's fd 8 when the subshell of check ends, the gate doesn't.
alone() {
  flock -w "$wait" -x 9 || return
  flock -n -x 8 && return
  echo "The Go build cache (zt-gocache) is over its cap: waiting up to $wait s for the commands that use it, to trim it…" >&2
  flock -w "$wait" -x 8
}

# check: once an hour, measures the cache and trims it when it is over its cap.
# A zone.checked from the future (the clock was set back) doesn't count.
check() (
  flock -n -x 7 && [ -z "$(find "$dir/zone.checked" -mmin -60 ! -mmin -0 2>/dev/null)" ] || exit 0
  size=$(measure 2>/dev/null) # files go while others build: no error
  case $size in
    ''|*[!0-9]*)
      echo "gocache.sh: couldn't measure the Go build cache; its cap isn't checked." >&2
      exit 0 ;;
  esac
  if [ "$size" -gt "$cap" ]; then
    if alone; then
      size=$(measure) # it changed during the wait
      if [ "${size:-0}" -gt "$cap" ]; then
        echo "The Go build cache (zt-gocache) is over its cap: deleting what went unused longest…" >&2
        trim $((size - cap * 3 / 4))
        size=$(measure)
      fi
      [ "${size:-$((cap + 1))}" -le "$cap" ] ||
        echo "gocache.sh: trimming failed: the Go build cache is still over its cap." >&2
    else
      echo "gocache.sh: the Go build cache is over its cap but not trimmed, as other commands kept using it; the next try is in an hour." >&2
    fi
  fi
  touch "$dir/zone.checked"
) 7>>"$dir/zone.measuring" 9>>"$dir/zone.gate"

# pass_gate: queues behind a command that waits to trim, and holds nothing after.
pass_gate() (
  flock -n -s 9 && exit
  echo "Waiting for another command to trim the Go build cache…" >&2
  flock -w "$wait" -s 9
) 9>>"$dir/zone.gate"

# As a container's process 1 (quick, crash) the shell gets no signal it has no
# handler for: a SIGTERM during a wait would be lost and the command run. The
# shell acts on it once the wait ends; exec takes the handler away.
trap 'exit 143' TERM

# The redirect is tried in a subshell: in this shell a failing one would end
# the script (":" is a special builtin), and the command would never run.
if command -v flock >/dev/null 2>&1 && mkdir -p "$dir" && ( : >>"$dir/zone.lock" ) 2>/dev/null; then
  exec 8>>"$dir/zone.lock"
  check
  pass_gate
  if ! flock -n -s 8; then
    echo "Waiting for another command's trim of the Go build cache to end…" >&2
    flock -s 8
  fi
fi
exec "$@"
