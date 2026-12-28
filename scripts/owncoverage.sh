#!/bin/sh
# A package's own coverage, the statements its own tests run (what go test
# -cover prints per package), doesn't drop below go/owncoverage.txt
# (docs/spec/testing.md, Where tests live):
#
#   scripts/owncoverage.sh PROFILE                    check (run.sh test)
#   scripts/owncoverage.sh --write [--lower] PROFILE  raise the baseline
#
# PROFILE is a go test -cover -coverprofile of go/ (./...). The baseline has
# a line a package, "internal/wiki 41230/53110 77.6%" (covered/total
# statements; the percent is for reading). A package passes when its percent
# now is at least the baseline's less TOLERANCE points; a package new to the
# baseline is reported, not failed; one of the baseline missing from the
# profile fails (a rename would start it over), until --lower drops it. On a drop it
# names the functions at 0% in the go files changed since main (git
# merge-base), when git finds main. --write rewrites the baseline from the
# profile, a line only upward, unless --lower: a lowered line needs its
# reason in the commit message. It names each package whose percent went
# down, however little, from what to what, and still ends with 0. The lines
# of the UNSTEADY packages stay as they are, up or down (--lower lowers one
# only on a drop past TOLERANCE): raise one by hand, to what every run
# reaches. A missing, empty or unreadable profile or baseline fails: never
# "nothing to compare".
set -e

TOLERANCE=0.1
# Packages whose tests reach a few statements more in some runs than in
# others: a line raised from a lucky run asks too much of the next.
UNSTEADY="internal/news internal/semantic internal/spacerepo"
repo=$(cd "$(dirname "$0")/.." && pwd -P)
baseline=$repo/go/owncoverage.txt
write= lower=
while [ "$#" -gt 1 ]; do
  case "$1" in
    --write) write=1 ;;
    --lower) lower=1 ;;
    --baseline) baseline=$2; shift ;;
    *) break ;;
  esac
  shift
done
if [ "$#" -ne 1 ] || { [ -n "$lower" ] && [ -z "$write" ]; }; then
  echo "Usage: $0 [--write [--lower]] [--baseline FILE] PROFILE" >&2
  exit 2
fi
profile=$1

if [ ! -s "$profile" ]; then
  echo "Own coverage: the profile $profile is missing or empty: nothing was measured." >&2
  exit 1
fi

# covered/total a package, from the profile; a block counted once (covered
# when any run reached it).
now=$(awk '
  NR == 1 { if ($0 !~ /^mode: /) { bad = NR ": " $0; exit 1 } next }
  $0 !~ /^[^ ]+\.go:[0-9]+\.[0-9]+,[0-9]+\.[0-9]+ [0-9]+ [0-9]+$/ { bad = NR ": " $0; exit 1 }
  {
    if (!($1 in stmts)) stmts[$1] = $2
    if ($3 > 0) hit[$1] = 1
  }
  END {
    if (bad != "") { print "bad line " bad; exit 1 }
    for (b in stmts) {
      file = b; sub(/:.*/, "", file)
      pkg = file; sub(/\/[^\/]*$/, "", pkg)
      if (pkg !~ /\//) pkg = "."; else sub(/^[^\/]*\//, "", pkg)
      total[pkg] += stmts[b]
      if (b in hit) cov[pkg] += stmts[b]
      n++
    }
    if (n == 0) { print "no blocks"; exit 1 }
    for (p in total) print p, cov[p] + 0, total[p]
  }' "$profile") || {
  echo "Own coverage: the profile $profile doesn't read as go test -coverprofile's ($now)." >&2
  exit 1
}
now=$(printf '%s\n' "$now" | sort)

# A missing or empty baseline fails the check; --write starts one.
if [ -n "$write" ] && [ ! -e "$baseline" ]; then
  was=
elif [ ! -s "$baseline" ] || ! grep -q '^[^#]' "$baseline"; then
  echo "Own coverage: the baseline $baseline is missing or empty (./run.sh owncoverage writes it)." >&2
  exit 1
else
was=$(awk '
  /^#/ || /^$/ { next }
  NF != 3 || $2 !~ /^[0-9]+\/[0-9]+$/ { print "bad line " NR ": " $0; exit 1 }
  { split($2, a, "/"); print $1, a[1], a[2] }' "$baseline") || {
  echo "Own coverage: the baseline $baseline doesn't read ($was)." >&2
  exit 1
}
fi

# One line a package: name, then was and now (covered total each; - when
# absent), then its verdict: same, up, within (down within the tolerance),
# drop, new, gone; when writing, an UNSTEADY package's up or within is held.
compared=$(printf '%s\n' "$was" | awk -v tol="$TOLERANCE" -v nowlist="$now" -v unsteady="${write:+$UNSTEADY}" '
  function pct(c, t) { return t == 0 ? 100 : 100 * c / t }
  NF == 3 { wc[$1] = $2; wt[$1] = $3; pk[$1] = 1 }
  END {
    k = split(unsteady, u, " "); for (i = 1; i <= k; i++) hold[u[i]] = 1
    m = split(nowlist, lines, "\n")
    for (i = 1; i <= m; i++) { if (split(lines[i], f, " ") != 3) continue; nc[f[1]] = f[2]; nt[f[1]] = f[3]; pk[f[1]] = 1 }
    for (p in pk) {
      if (!(p in wc)) v = "new"
      else if (!(p in nc)) v = "gone"
      else {
        d = pct(nc[p], nt[p]) - pct(wc[p], wt[p])
        v = d >= 0 ? (nc[p] == wc[p] && nt[p] == wt[p] ? "same" : "up") : d >= -tol - 1e-9 ? "within" : "drop"
        if ((p in hold) && (v == "up" || v == "within")) v = "held"
      }
      print p, (p in wc ? wc[p] " " wt[p] : "- -"), (p in nc ? nc[p] " " nt[p] : "- -"), v
    }
  }' | sort)

line() { # covered total -> "covered/total pct%"
  awk -v c="$1" -v t="$2" 'BEGIN { printf "%d/%d %.1f%%", c, t, t == 0 ? 100 : 100 * c / t }'
}

fromto() { # was and now (covered total each) -> "75.0% -> 74.8% (was 750/1000, now 748/1000)"
  echo "$(line "$1" "$2" | cut -d' ' -f2) -> $(line "$3" "$4" | cut -d' ' -f2) (was $1/$2, now $3/$4)"
}

if [ -n "$write" ]; then
  drops=$(printf '%s\n' "$compared" | awk '$6 == "drop" || $6 == "within"')
  if [ -n "$drops" ]; then
    kept="its line stays (--lower lowers it)"
    [ -z "$lower" ] || kept="its line is lowered"
    printf '%s\n' "$drops" | while read -r p wcov wtot ncov ntot v; do
      echo "Own coverage: $p went down, $(fromto "$wcov" "$wtot" "$ncov" "$ntot"); $kept." >&2
    done
  fi
  printf '%s\n' "$compared" | awk '$6 == "held"' | while read -r p wcov wtot ncov ntot v; do
    echo "Own coverage: $p varies from run to run, $(fromto "$wcov" "$wtot" "$ncov" "$ntot"); its line stays (a gain is raised by hand)." >&2
  done
  gone=$(printf '%s\n' "$compared" | awk '$6 == "gone" { print $1 }')
  if [ -n "$gone" ] && [ -z "$lower" ]; then
    printf '%s\n' "$gone" | while read -r p; do
      echo "Own coverage: $p is not in the profile; its line stays (--lower drops it)." >&2
    done
  fi
  tmp=$baseline.tmp
  {
    echo "# Each package's own coverage: statements its own tests run / its statements"
    echo "# (go test -cover). scripts/owncoverage.sh checks it; ./run.sh owncoverage raises it."
    printf '%s\n' "$compared" | while read -r p wcov wtot ncov ntot v; do
      case "$v" in
        held) echo "$p $(line "$wcov" "$wtot")" ;;
        gone) [ -n "$lower" ] || echo "$p $(line "$wcov" "$wtot")" ;;
        drop|within) if [ -n "$lower" ]; then echo "$p $(line "$ncov" "$ntot")"; else echo "$p $(line "$wcov" "$wtot")"; fi ;;
        *) echo "$p $(line "$ncov" "$ntot")" ;;
      esac
    done
  } >"$tmp"
  mv "$tmp" "$baseline"
  echo "Own coverage: wrote $baseline." >&2
  if [ -n "$lower" ] && [ -n "$drops$gone" ]; then
    echo "Lowered lines: say why in the commit message." >&2
  fi
  exit 0
fi

printf '%s\n' "$compared" | while read -r p wcov wtot ncov ntot v; do
  case "$v" in
    new) echo "Own coverage: $p is new, at $(line "$ncov" "$ntot") (./run.sh owncoverage adds it)." >&2 ;;
    gone) echo "Own coverage: $p is in the baseline but not in the profile (./run.sh owncoverage --lower drops it)." >&2 ;;
  esac
done
# A profile sharing no package with the baseline (another module name, a
# run of other packages) compared nothing: not a pass.
if ! printf '%s\n' "$compared" | awk '$6 != "new" && $6 != "gone" { found = 1 } END { exit !found }'; then
  echo "Own coverage: the profile $profile has none of the baseline's packages: nothing was compared." >&2
  exit 1
fi
drops=$(printf '%s\n' "$compared" | awk '$6 == "drop"')
if [ -z "$drops" ]; then
  # A package of the baseline missing from the profile fails (said above).
  printf '%s\n' "$compared" | awk '$6 == "gone" { exit 1 }' || exit 1
  exit 0
fi

printf '%s\n' "$drops" | while read -r p wcov wtot ncov ntot v; do
  echo "$p: own coverage $(fromto "$wcov" "$wtot" "$ncov" "$ntot")" >&2
done
echo "A package's own tests keep its coverage: test the new code in its package, or lower the line" \
     "(./run.sh owncoverage --lower) and say why in the commit message." >&2

# The functions at 0% in the dropped packages' files changed since main.
if base=$(git -C "$repo" merge-base main HEAD 2>/dev/null) && [ -n "$base" ] &&
   changed=$(git -C "$repo" diff --name-only "$base" -- 'go/*.go' 2>/dev/null); then
  pkgs=$(printf '%s\n' "$drops" | awk '{ print $1 }')
  case "$profile" in /*) abs=$profile ;; *) abs=$(pwd -P)/$profile ;; esac
  if funcs=$(cd "$repo/go" && go tool cover -func="$abs" 2>/dev/null); then
    zero=$(printf '%s\n' "$funcs" | awk -v changed="$changed" -v pkgs="$pkgs" '
      BEGIN {
        n = split(changed, c, "\n"); for (i = 1; i <= n; i++) { f = c[i]; sub(/^go\//, "", f); ch[f] = 1 }
        n = split(pkgs, q, "\n"); for (i = 1; i <= n; i++) pk[q[i]] = 1
      }
      $NF == "0.0%" {
        file = $1; sub(/:[0-9]+:$/, "", file); sub(/^[^\/]*\//, "", file)
        pkg = file; sub(/\/[^\/]*$/, "", pkg); if (pkg == file) pkg = "."
        if ((file in ch) && (pkg in pk)) print "  " $1 " " $2
      }')
    if [ -n "$zero" ]; then
      echo "Functions with no own test (0%) in the files changed since main:" >&2
      printf '%s\n' "$zero" >&2
    fi
  else
    echo "(go tool cover -func failed: no list of functions at 0%.)" >&2
  fi
else
  echo "(No main to compare with here: no list of the functions at 0%.)" >&2
fi
exit 1
