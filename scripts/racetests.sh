#!/bin/sh
# scripts/racetests.sh PROFILE [FLAG…]: every Go test, under the race
# detector, for ./run.sh test and owncoverage; PROFILE gets each package's
# own coverage. mdimport's run without the detector (10 to 30 s, not
# minutes): nothing there runs at the same time as anything else.
prof=$1
shift
cd "$(dirname "$0")/../go" || exit 1
all=$(go list ./...) || exit 1
race=$(printf '%s\n' "$all" | grep -vx zonewiki/internal/mdimport) || exit 1    # none left: go test would take the root package alone
failed=0
CGO_ENABLED=1 go test "$@" -race -cover -coverprofile="$prof" -timeout 180m $race || failed=1
go test "$@" -cover -coverprofile="$prof.plain" -timeout 180m ./internal/mdimport || failed=1
tail -n +2 "$prof.plain" >>"$prof" && rm "$prof.plain" || failed=1
exit "$failed"
