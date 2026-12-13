#!/bin/sh
# The stores' benchmark of the storage design's section 5 (BenchmarkStores
# in go/internal/sqlitestore/bench_test.go): open, Read of one page, Names,
# List, Texts, Folders, Grep and Size at 5,000 and 20,000 pages, with resident
# memory after each (rss-MB) and a baseline before the first, for the git
# store and the SQLite store on one tree. One process first makes each
# size's tree and loads it into its database (TestStoreBenchPrepare); then
# each store and size runs in a process of its own, git then sqlite,
# ROUNDS times (default 5), so that they alternate and no process's memory
# holds what another did. Run it in the tools image, from go/, on a quiet
# machine:
#
#   podman run --rm -v "$PWD:/repo:z" -w /repo/go localhost/zonewiki-tools:latest \
#     sh ../scripts/storebench.sh [ROUNDS] > storebench.txt
#
# The trees and databases are made in TMPDIR (the container's own disk
# above; ./run.sh's in-memory /tmp would hold them in memory).
# ZONE_STOREBENCH_PAGES=50 (comma separated) measures other sizes, to see
# that it works; BENCHTIME (go test's -benchtime, default 1s) how long each.
set -e
rounds=${1:-5}
pages=${ZONE_STOREBENCH_PAGES:-5000,20000}
work=$(mktemp -d)
bin=$work/storebench.test
go test -c -tags sqlitestore -o "$bin" ./internal/sqlitestore
mkdir "$work/trees"
ZONE_STOREBENCH_DIR=$work/trees ZONE_STOREBENCH_PAGES=$pages "$bin" -test.run '^TestStoreBenchPrepare$' >&2
i=0
while [ "$i" -lt "$rounds" ]; do
  for n in $(echo "$pages" | tr ',' ' '); do
    for store in git sqlite; do
      ZONE_STOREBENCH_DIR=$work/trees ZONE_STOREBENCH_PAGES=$pages \
        "$bin" -test.run '^$' -test.bench "^BenchmarkStores\$/^$store\$/^$n\$/" -test.benchtime "${BENCHTIME:-1s}"
    done
  done
  i=$((i + 1))
done
