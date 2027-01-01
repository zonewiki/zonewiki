#!/usr/bin/env bash
# Run Zonewiki with compose, and run its tests. Where it is decides which Zonewiki:
# in a checkout (a Containerfile beside it) it builds the image from the code
# there (compose.build.yaml); downloaded on its own next to compose.yaml, it
# runs the prebuilt image (ghcr.io/zonewiki/zonewiki). The tests and the other
# commands for working on Zonewiki need the checkout. This script works out what
# compose can't: the build string from git, the port's bind address from
# ZONE_ALLOW_REMOTE, your user ID, the host's timezone, and the wiki path.
set -e

# The commands, for ./run.sh --help.
usage() {
  cat <<'USAGE'
Usage: ./run.sh [COMMAND] [ARGS…]

Runs Zonewiki with compose: in a checkout of Zonewiki, the image built from
it; beside compose.yaml alone, the prebuilt image.

Running Zonewiki:
  up [--init]              start it (the default); in a checkout, build its
                           image first. --init: make a folder that holds files
                           already a wiki first; they move into main/
  down                     stop it
  logs                     follow its log
  update [--init]          pull the newest code (checkout) or image, and start
                           it again

The wiki's settings file:
  user list                list the users
  user ACTION NAME         ACTION: add, passwd, token, role, email, group,
                           disable, enable, shared, invite, reset, remove
  group list               list the groups
  group includes NAME [+G] [-G]
                           make a group of groups
  group owners NAME [+U] [-U]
                           set a group's owners
  space list [--member U]  list the spaces (those U is a member of)
  space add NAME +E…       add a space with its members
  space members NAME [+E] [-W]
                           change a space's members
  space title NAME TEXT    set a space's title
  config check             check the settings file
  config set KEY VALUE     set a key
  config unset KEY         set a key back to its default

Moving a wiki:
  export > FILE            write the whole wiki, its history and its users,
                           to one file (exit code 3: written, but without
                           what it names on stderr; 4: written, but something
                           couldn't be read)
  import [OPTIONS] < FILE  make the wiki from such a file, in an empty wiki
                           folder (--users-only, --max-size SIZE)

Only in a checkout:
  build                    build the container image only
  test                     gofmt, go vet, go test -race, the unit/API tests;
                           in CI without the guards
  api                      the unit/API tests alone, for narrowed runs
                           (-k, a file); a change lands after test
  quick [go/PKG…|go/FILE.go…] [tests/FILE…] [-run RE] [-k EXPR]
        [-shuffle on|off|N]
        [-count N]
        [-noguards]        while building: gofmt, go vet, go test (no -race)
                           of the packages and every package's guards,
                           pytest of the files; without any, what differs
                           from main; not queued. -noguards, with -run only,
                           leaves the guards out but the one on complexity
  e2e                      the browser and tasks-core tests
  flaky [N]                run chosen browser tests N times each (20) on a
                           busy machine, to find one that fails now and then
  owncoverage [--lower]    raise go/owncoverage.txt from a run of the Go tests
  bench                    the tasks at a team's size against their budgets,
                           then under the race detector
  bench-together           two people typing on one page, on each editor
                           (ZONE_BENCH_TOGETHER_JSON=FILE: the table as JSON)
  retrieval                search on the sample wiki against its floor
  eval [FILE]              search on your wiki against the questions in FILE
                           (in the wiki; default _eval/retrieval.json)
  crash [hunt] [--seed N] [--for 8h] [--jobs 3]
                           random writes to a server under strace, power cuts
                           computed from it and real kills, and what a start
                           makes of them; findings go to
                           ~/.local/state/zonewiki-crash
  crash judge FOLDER       a finding's folder once more
  crash plants [NAME]      faults put into the server, each to be found
  crash check              the recorder and the model alone
  crash short [NAME…]      the suites' short check alone, or whether it
                           catches these faults
  binaries                 the release binaries (Linux and macOS, amd64 and
                           arm64) into dist/, with SHA256SUMS
  leaks                    scan the git history for secrets
  ask COMMAND…             gopls, ast-grep, go build or go vet in one
                           long-running tools container (cgo for go … -race)
  ask-stop                 stop that container
  screenshots              redo the README's screenshots

Extra args of test, api, e2e and flaky go to pytest; of leaks, to gitleaks.
test, api, owncoverage, e2e, flaky, bench, bench-together and retrieval run
one at a time on a machine, across worktrees (ZONE_NO_TEST_LOCK=1: no wait).
USAGE
}

# Help works without an engine or a compose file.
case "${1:-}" in
  -h|--help|help) usage; exit 0 ;;
esac

# Where it was called from: ask runs its command there.
CALLER_DIR=$(pwd -P)
cd "$(dirname "$0")"

if [[ -f Containerfile ]]; then
  CHECKOUT=1
  COMPOSE_FILES=(-f compose.build.yaml)
elif [[ -f compose.yaml ]]; then
  CHECKOUT=
  COMPOSE_FILES=(-f compose.yaml)
else
  echo "Error: run.sh needs compose.yaml beside it (the prebuilt image), or a checkout of Zonewiki." >&2
  exit 1
fi

# Read an optional KEY from .env (empty when unset) as compose reads it for
# the container, or the two would differ on a setting: a value's quotes, a
# comment after it (" #") and a CR are no part of it, and a name's last line
# wins; "KEY: value" and a BOM are read too, and bytes that aren't UTF-8
# (LC_ALL). Not done as compose does: $NAME and a backslash stay as written,
# and a quoted value ends with its line.
env_val() {
  local LC_ALL=C line value="" bom=$'\xef\xbb\xbf' cr=$'\r' sq="'" dq='"'
  local re="^[[:space:]]*(export[[:space:]]+)?$1[[:space:]]*[=:][[:space:]]*(.*)\$"
  [[ -r .env ]] || return 0
  while IFS= read -r line || [[ -n "$line" ]]; do
    line=${line#"$bom"}
    [[ "${line%"$cr"}" =~ $re ]] || continue
    value=${BASH_REMATCH[2]}
    case "$value" in
      "$sq"*) value=${value#"$sq"} value=${value%%"$sq"*} ;;
      "$dq"*) value=${value#"$dq"} value=${value%%"$dq"*} ;;
      *) value=${value%%" #"*} value=${value%"${value##*[![:space:]]}"} ;;
    esac
  done < .env
  printf '%s\n' "$value"
}

# Say what the script is doing, on stderr (stdout is what a command prints,
# and build_image's is the image ID).
say() {
  echo "==> $*" >&2
}

# Podman if it's there, else Docker; each with its compose.
if command -v podman >/dev/null 2>&1; then
  ENGINE=podman
elif command -v docker >/dev/null 2>&1; then
  ENGINE=docker
else
  echo "Error: neither podman nor docker is installed." >&2
  exit 1
fi
compose() {
  local provider status=0
  if ! provider=$($ENGINE compose version 2>/dev/null); then
    echo "Error: '$ENGINE compose' doesn't work: install a compose provider" \
         "(podman-compose or docker-compose)." >&2
    exit 1
  fi
  $ENGINE compose "${COMPOSE_FILES[@]}" "$@" || status=$?
  if [[ $status -ne 0 && $provider != *podman-compose* ]] && podman_socket_down; then
    local user=" --user"
    [[ "$(id -u)" -ne 0 ]] || user=""
    echo "Podman's socket doesn't answer, and Compose needs it: start it (systemctl$user start podman.socket) or install podman-compose and set PODMAN_COMPOSE_PROVIDER=podman-compose." >&2
  fi
  return "$status"
}

# Podman's own socket doesn't answer: docker-compose, run by podman compose,
# talks to it (podman-compose runs podman itself). Asked only once Compose has
# failed, as it takes two calls of podman. Asked by a call: a socket's file
# stays behind when its service ends. Not where DOCKER_HOST names another, nor
# where Podman runs in a machine (macOS), whose socket isn't systemd's here.
# Each call gets 5 seconds, where there is a timeout (macOS has none): a
# socket may take the call and never answer.
podman_socket_down() {
  local socket limit=""
  [[ $ENGINE == podman && -z "${DOCKER_HOST:-}" ]] || return 1
  if command -v timeout >/dev/null 2>&1; then
    limit="timeout 5"
  fi
  socket=$($limit $ENGINE info --format '{{if not .Host.ServiceIsRemote}}{{.Host.RemoteSocket.Path}}{{end}}' 2>/dev/null) || return 1
  [[ -n "$socket" ]] && ! $limit $ENGINE --url "unix://${socket#unix://}" version >/dev/null 2>&1
}

# The wiki folder from .env, default ~/zonewiki, with ~ expanded (compose
# would hand ZONE_HOST_DATA a literal ~).
ZONE_DATA=$(env_val ZONE_DATA)
[[ -n "$ZONE_DATA" ]] || ZONE_DATA="~/zonewiki"
case "$ZONE_DATA" in
  "~") ZONE_DATA="$HOME" ;;
  "~/"*) ZONE_DATA="$HOME/${ZONE_DATA:2}" ;;
esac
export ZONE_DATA

# The port's bind address from ZONE_ALLOW_REMOTE: 1 → all interfaces (LAN),
# unset/empty → ZONE_BIND from .env (what compose used without this script
# takes), else loopback only (localhost only, more secure). Exported, it
# would win over .env's, hence read here. Lowercased with tr, not ${,,}:
# macOS ships bash 3.2, which this script must run on.
ZONE_ALLOW_REMOTE=$(env_val ZONE_ALLOW_REMOTE | tr '[:upper:]' '[:lower:]')
case "$ZONE_ALLOW_REMOTE" in
  1|true|yes) ZONE_BIND="0.0.0.0" ;;
  *) ZONE_BIND=$(env_val ZONE_BIND) ;;
esac
export ZONE_BIND="${ZONE_BIND:-127.0.0.1}"

# The user Zonewiki runs as (the compose files' user:), so the files it writes
# are the host user's: your own IDs, unless .env names others (a NAS, where
# the wiki folder's owner isn't who runs this). Rootless podman maps them
# into the container as they are (keep-id, compose.podman.yaml, which has to
# be beside this script). Rootless docker can't: there the container's root
# is you, and any other UID would be a subordinate one.
ZONE_UID=$(env_val ZONE_UID) ZONE_GID=$(env_val ZONE_GID)
export ZONE_UID="${ZONE_UID:-$(id -u)}" ZONE_GID="${ZONE_GID:-$(id -g)}"
if [[ $ENGINE == podman && "$(id -u)" -ne 0 ]]; then
  if [[ ! -f compose.podman.yaml ]]; then
    echo "Error: rootless podman needs compose.podman.yaml beside run.sh (it keeps your user ID in the container)." >&2
    exit 1
  fi
  COMPOSE_FILES+=(-f compose.podman.yaml)
elif [[ $ENGINE == docker && "$(id -u)" -ne 0 && -z "$(env_val ZONE_UID)" ]] &&
     docker info --format '{{.SecurityOptions}}' 2>/dev/null | grep -q rootless; then
  export ZONE_UID=0 ZONE_GID=0
fi

# The build Zonewiki's image comes from ("<hash> <commit date> UTC", "+dirty" with
# uncommitted source changes), shown next to Zonewiki's version; same format as
# a local go build's (go/internal/store/config.go sourceBuild).
# Only a checkout's: the prebuilt image carries CI's.
ZONE_BUILD=
[[ -z "$CHECKOUT" ]] ||
  ZONE_BUILD=$(TZ=UTC git log -1 --format='%h %cd' --date=format-local:'%Y-%m-%d %H:%M UTC' 2>/dev/null || true)
if [[ -n "$ZONE_BUILD" && -n "$(git status --porcelain -- go public 2>/dev/null)" ]]; then
  ZONE_BUILD="$ZONE_BUILD +dirty"
fi
export ZONE_BUILD="${ZONE_BUILD:-unknown}"

# The user's timezone, so "today" (due badge, tasks dates, note names,
# "Last changed") is their day instead of UTC: TZ in .env (e.g. Europe/Berlin),
# else the host's, else UTC.
TZ=$(env_val TZ)
if [[ -z "$TZ" ]]; then
  if [[ -r /etc/timezone ]]; then
    TZ=$(head -n1 /etc/timezone)
  elif [[ -L /etc/localtime ]]; then
    TZ=$(readlink /etc/localtime | sed 's|.*/zoneinfo/||')
  fi
fi
export TZ="${TZ:-UTC}"

# Run a command in an image with the repo at /repo: in_image IMAGE [OPTION…]
# -- COMMAND…, the options going to the engine. The repo is bind-mounted, or
# with ZONE_COPY_REPO=1 (CI) copied in: there the engine is the host's while
# the checkout lives in the job container, so a mount would name a host path.
# Copied, nothing the command writes comes back; the trap removes the
# container with its anonymous volumes (the bench's -v /bench) on every exit.
# No --rm there: podman's removes the container but leaves its volumes.
# A cancelled CI job kills this script, not the container: the runner knows
# only its job container, and the tests went on beside the next run, which
# then took three times as long and failed where a test waits for the
# browser. So in a CI run (GITHUB_RUN_ID) the container carries its run
# (the label zonewiki-ci-run), and the next run of the repository first
# removes what another run left: runs don't overlap (the workflow's
# concurrency group), so another run's container is a cancelled one's.
in_image() {
  local image=$1 opts=()
  shift
  while [[ $1 != -- ]]; do opts+=("$1"); shift; done
  shift
  # CI (GitHub's and Forgejo's set it) goes in only where it is set: a test
  # that skips on an old git fails instead under CI, whose image has a new one.
  [[ -z "${CI:-}" ]] || opts+=(-e "CI=$CI")
  # /tmp in memory: the tests make and delete many small wikis there, and
  # on the container's overlay they went to the disk (one package of Go
  # tests: 1.27 GB, in memory 19 MB; 2026-12-08). In CI too: there the
  # tests waited for the disk's syncs, 43 GB written, the processors 90 %
  # idle, and packages that write took over 15 times as long as in memory
  # (2026-12-23). It counts as memory: a full
  # ./run.sh test peaked at 3.4 GB of the 8 GB cap (Go's tests and pytest
  # still one after the other, 2026-12-09).
  local tmp=(--tmpfs /tmp:rw,exec,size=8g)
  if [[ -n "$ZONE_COPY_REPO" ]]; then
    local c
    if [[ -n "${GITHUB_RUN_ID:-}" ]]; then
      local repo="${GITHUB_REPOSITORY:-}#" left
      left=$($ENGINE ps -a --filter label=zonewiki-ci-run --format '{{.ID}} {{.Label "zonewiki-ci-run"}}' |
             awk -v repo="$repo" -v run="$repo$GITHUB_RUN_ID" 'index($2, repo) == 1 && $2 != run { print $1 }')
      if [[ -n "$left" ]]; then
        say "Removing the containers an earlier run left behind (a cancelled run's tests go on)…"
        # shellcheck disable=SC2086
        $ENGINE rm -f -v $left >/dev/null || true
      fi
      opts+=(--label "zonewiki-ci-run=$repo$GITHUB_RUN_ID")
    fi
    c=$($ENGINE create "${tmp[@]}" "${opts[@]}" -w /repo "$image" "$@")
    trap "$ENGINE rm -f -v $c >/dev/null" EXIT
    $ENGINE cp ./. "$c:/repo"
    $ENGINE start -a "$c"
  else
    # The test lock (test_lock, fd 9) goes to the engine too: its conmon
    # holds it as long as the container runs, so a run.sh killed meanwhile
    # (a tool's timeout, Ctrl+C) doesn't free it for the next run while its
    # tests go on (podman, 2026-12-15: held after kill -9, free once the
    # container ended; podman's pause process doesn't keep it).
    $ENGINE run --rm "${tmp[@]}" "${opts[@]}" -v "$PWD:/repo:z" -w /repo "$image" "$@"
  fi
}

# Build an image and print its ID: build_image TAG [OPTION…]. Commands run
# it by ID, so two builds at once (CI runs on one engine) can't swap a shared
# tag under them. The build's output (podman's -q still shows what RUN steps
# print, e.g. apt's) is shown only when it fails; each build says which
# image it builds from which file, a first build that it takes minutes.
build_image() {
  local tag=$1 log iid file=Containerfile a prev=
  shift
  for a in "$@"; do
    [[ $prev != -f ]] || file=$a
    prev=$a
  done
  if ! $ENGINE image inspect "$tag" >/dev/null 2>&1; then
    say "Building the $tag image from $file (first time; takes a few minutes)…"
  else
    say "Building the $tag image from $file (cached where nothing changed)…"
  fi
  log=$(mktemp) iid=$(mktemp)
  if ! $ENGINE build -q --iidfile "$iid" -t "$tag" "$@" . >"$log" 2>&1; then
    cat "$log" >&2
    rm -f "$log" "$iid"
    return 1
  fi
  cat "$iid"
  rm -f "$log" "$iid"
}

# The commands for working on Zonewiki need a checkout: say so instead of
# failing somewhere in compose.
needs_checkout() {
  if [[ -z "$CHECKOUT" ]]; then
    echo "./run.sh $1 needs a checkout of Zonewiki (git clone https://github.com/zonewiki/zonewiki);" \
         "beside compose.yaml alone, run.sh runs the prebuilt image: up, down, logs, update, user, group, space, config, export, import." >&2
    exit 1
  fi
}

# Beside test_lock's wait: lock_watch FLOCK_PID. Says each minute whose run
# it waits for, until a line on stdin says the wait is over. When stdin ends
# without one, the waiting shell was ended (Ctrl+C, a kill): it ends the flock
# too, which would else stay in the queue. So it outlives a Ctrl+C itself, and
# a closed stderr; and it doesn't hold the lock (fd 9).
lock_watch() {
  local rc start
  exec 9>&-
  trap '' INT QUIT PIPE
  while :; do
    rc=0 start=$SECONDS
    read -r -t 60 || rc=$?
    [[ $rc -ne 0 ]] || return 0
    # Over 128 is the minute gone by. Bash 3.2 says 1 for that too, but a
    # closed stdin's read returns at once, the next one at the latest.
    if [[ $rc -gt 128 ]] || { [[ ${BASH_VERSINFO[0]} -lt 4 ]] && [[ $((SECONDS - start)) -ge 2 ]]; }; then
      say "Still waiting for $(cat "$TEST_LOCK" 2>/dev/null)…" || true
    else
      kill "$1" 2>/dev/null || true
      return 0
    fi
  done
}

# One test run at a time on the machine: test_lock COMMAND. A full test or
# e2e run takes most of the machine's threads and gigabytes of memory, and
# two at once (sessions in worktrees or sandboxes that don't see each other's
# containers) ran a 64 GB host out of memory (2026-12-14). So the test
# commands take a lock in the repository's git folder, which every worktree
# of a clone shares, and a second run waits for the first and says whose it
# is. It waits in one flock from start to end: a wait given up and begun
# again goes to the back of the kernel's queue, behind runs that came later.
# The lock is the kernel's: it goes when the run and its
# container end, also when they are killed. Not in CI (runs there are
# queued, One run at a time in docs/spec/deployment.md, and a copy has no
# shared folder), nor with ZONE_NO_TEST_LOCK=1. Where it can't be taken (no
# flock, as on macOS; git can't name the folder; the file can't be opened;
# flock fails) the run goes on unqueued and says why; a flock killed while
# it waits ends the run, as another has the machine.
test_lock() {
  [[ -z "${CI:-}" && -z "$ZONE_COPY_REPO" && -z "${ZONE_NO_TEST_LOCK:-}" ]] || return 0
  local dir rc waiter
  if ! command -v flock >/dev/null 2>&1; then
    say "Not queued behind other test runs: there is no flock here."
    return 0
  fi
  if ! dir=$(git rev-parse --git-common-dir 2>/dev/null); then
    say "Not queued behind other test runs: git can't name this clone's folder (git rev-parse --git-common-dir fails)."
    return 0
  fi
  TEST_LOCK="$dir/zone-tests.lock"
  # Anyone's to lock: made writable for all, and a file another user made
  # is locked through a descriptor for reading (flock needs no more).
  ( umask 0; : >>"$TEST_LOCK" ) 2>/dev/null || true
  if ! { exec 9>>"$TEST_LOCK"; } 2>/dev/null && ! { exec 9<"$TEST_LOCK"; } 2>/dev/null; then
    say "Not queued behind other test runs: $TEST_LOCK can't be opened."
    return 0
  fi
  if ! flock -n 9; then
    say "Another test run has the machine ($(cat "$TEST_LOCK" 2>/dev/null)): waiting for it to end (ZONE_NO_TEST_LOCK=1 doesn't wait)…"
    # lock_watch reads fd 8: a line says the wait is over, its end without
    # one that this shell is gone, however it ended.
    rc=0
    flock 9 &
    waiter=$!
    exec 8> >(lock_watch "$waiter")
    wait "$waiter" || rc=$?
    ( echo >&8 ) 2>/dev/null || true
    exec 8>&-
    if [[ $rc -gt 128 ]]; then
      say "Not run: the wait for the other test run was killed (flock's exit $rc)."
      exit "$rc"
    elif [[ $rc -ne 0 ]]; then
      say "Not queued behind other test runs: flock failed on $TEST_LOCK (exit $rc)."
      return 0
    fi
  fi
  echo "./run.sh $1 in $(pwd -P), since $(date '+%Y-%m-%d %H:%M:%S')" 2>/dev/null >"$TEST_LOCK" || true
}

# up and the settings file's commands need the wiki and .env: Zonewiki doesn't
# make a wiki where a typo in .env points.
needs_wiki() {
  if [[ ! -d "$ZONE_DATA" ]]; then
    why=$(LC_ALL=C stat -L -- "$ZONE_DATA" 2>&1 >/dev/null) || [[ $why == *"No such file"* ]] ||
      { echo "The wiki's folder can't be looked at ($why). Put that right, or set ZONE_DATA in .env to your wiki." >&2; exit 1; }
    echo "No wiki at $ZONE_DATA. Create the folder, or set ZONE_DATA in .env to your wiki." >&2
    exit 1
  fi
  if [[ ! -f .env ]]; then
    echo "No .env: create one with ZONE_DATA=<your wiki folder> (in a checkout: cp .env.example .env, see README)." >&2
    exit 1
  fi
}

# up's and update's options: --init (INIT) makes a folder that holds files a
# wiki before this start (init_wiki).
start_options() {
  local cmd=$1 a
  INIT=
  shift
  for a in "$@"; do
    case "$a" in
      --init) INIT=1 ;;
      *)
        echo "Unknown option for ./run.sh $cmd: $a (./run.sh --help lists the commands)" >&2
        exit 1
        ;;
    esac
  done
}

# Make the wiki's folder a wiki (up --init, update --init): zonewiki init in a
# one-off container, not a flag of the service's, which each restart would
# repeat, on whatever ZONE_DATA shows then. The service is stopped first; one
# that runs on holds the folder's lock, and init refuses.
init_wiki() {
  say "Making $ZONE_DATA a wiki (zonewiki init)…"
  if [[ -n "$CHECKOUT" ]]; then
    compose build
  fi
  compose stop zonewiki || true
  compose run --rm --no-deps -T zonewiki /app/zonewiki init
}

# Start Zonewiki (up, update): a checkout builds the image first, compose.yaml
# pulls the prebuilt one if it isn't here yet.
start() {
  needs_wiki
  if [[ -n "$INIT" ]]; then
    init_wiki
  fi
  local since started
  since=$(date -u +%Y-%m-%dT%H:%M:%SZ)
  started=$(container_started)
  if [[ -n "$CHECKOUT" ]]; then
    say "Building Zonewiki's image from this checkout with $ENGINE compose (the binary is compiled inside it, not into this folder) and starting it…"
    compose up -d --build
  else
    say "Starting Zonewiki from the prebuilt image (ghcr.io/zonewiki/zonewiki) with $ENGINE compose…"
    compose up -d
  fi
  wait_up "$since" "$started"
  local port
  port=$(env_val ZONE_PORT)
  echo "Zonewiki running at http://localhost:${port:-5080}"
  echo "Zonewiki data: $ZONE_DATA"
}

# When the container's current run began (empty: none, or not running).
container_started() {
  $ENGINE inspect -f '{{if .State.Running}}{{.State.StartedAt}}{{end}}' zonewiki 2>/dev/null || true
}

# Say that Zonewiki runs only once it does. A start that fails (a folder
# Zonewiki won't make a wiki, a wiki a newer Zonewiki wrote) exits at once,
# and restart: unless-stopped starts it again, so compose up -d is content
# either way: wait for the line Zonewiki prints when it listens, in the log
# since this start ($1). A container compose left as it was (the same run
# as before up, $2) is up already. One that isn't running any more (exited,
# or restarting after an exit), or hasn't listened within a minute, shows
# the log's end instead, and the start fails.
wait_up() {
  local since=$1 started=$2 i log
  for i in $(seq 1 60); do
    log=$($ENGINE logs --since "$since" zonewiki 2>&1 || true)
    if grep -q " listening on " <<<"$log"; then
      return 0
    fi
    if [[ -n "$started" && "$(container_started)" == "$started" ]]; then
      return 0
    fi
    if [[ -z "$(container_started)" ]]; then
      break
    fi
    sleep 1
  done
  echo "Zonewiki didn't start. The end of its log (./run.sh logs follows it; ./run.sh down stops the retries):" >&2
  tail -n 5 <<<"$log" | sort -u >&2
  exit 1
}

# The unit/API tests in the tools image (test, api), one worker per CPU (-n 0:
# one process), an idle one taking over tests queued for another. Extra args go to pytest; without a tests/… path the whole
# suite runs but the browser and tasks-core tests (e2e). A passed test's
# tmp_path is deleted when it ends (retention "failed"): kept to the end of
# the session, the suite's ~16000 small wikis filled the 8 GB /tmp it shares
# with go test -race (2026-12-19).
API_TESTS='for a in "$@"; do case "$a" in tests*) paths=1;; esac; done
       [ -n "$paths" ] || set -- tests --ignore=tests/e2e --ignore=tests/test_tasks_core.py "$@"
       echo "==> pytest $*" >&2
       python3 -m pytest -q -p no:cacheprovider -o tmp_path_retention_policy=failed -n auto --dist worksteal "$@"'

case "${1:-up}" in
  build)
    needs_checkout build
    say "Building Zonewiki's image with $ENGINE compose (the binary is compiled inside it, not into this folder)…"
    compose build
    say "Built. ./run.sh up starts it; ./run.sh binaries builds binaries into dist/."
    ;;
  up)
    start_options up "${@:2}"
    start
    ;;
  update)
    start_options update "${@:2}"
    # A checkout pulls the code and builds it; beside compose.yaml, the
    # newest prebuilt image. Then Zonewiki starts again on it.
    if [[ -n "$CHECKOUT" ]]; then
      say "Pulling the newest code (git pull)…"
      git pull
    else
      say "Pulling the newest prebuilt image…"
      compose pull
    fi
    start
    ;;
  down)
    say "Stopping Zonewiki…"
    compose down
    ;;
  logs)
    compose logs -f
    ;;
  test)
    needs_checkout test
    test_lock test
    # The server's own checks (gofmt, go vet, go test under the race detector,
    # which needs cgo: the image is without it otherwise; and the model's
    # arithmetic once more as a plain go build has it, without the simd
    # experiment the image sets; and the fault matrix's build, -tags
    # faultpoints, of the tests that only it takes, wherever they are
    # (scripts/faultpointtests.sh); and the SQLite store's build, -tags
    # sqlitestore, vetted, its packages tested (the SQLite tests of the store, storetest, the root, access, spaces, shared, pages, tasks, content, mcp, wiki and web, and the sqlite case of spaces', shared's, pages' and tasks' OnEveryStore ones; search's, news's and wikitest's suites on it), and a plain build's modules
    # checked as the release's are (scripts/released-modules.sh); each
    # package's own coverage from the race run against go/owncoverage.txt,
    # scripts/owncoverage.sh, the other runs not counted), then the unit/API
    # tests against it (API_TESTS), in the tools image (Containerfile.tools).
    # In CI on a v* tag (GITHUB_REF, GitHub's and Forgejo's) the tag is
    # checked first (scripts/check-release-tag.sh), or nothing is released:
    # the image, the binaries and the push to GitHub all wait for the checks.
    # In CI the guards are left out (docs/spec/testing.md, Guards): they read
    # the source, not what runs, and the run before landing had them. Go's by
    # their names (scripts/guardnames.sh), pytest's by their mark.
    case "${GITHUB_REF:-}" in
      refs/tags/v*) scripts/check-release-tag.sh "${GITHUB_REF#refs/tags/}" ;;
    esac
    image=$(build_image zonewiki-tools -f Containerfile.tools)
    # On a machine of 8 threads or more, go test -race and pytest run at the
    # same time: go test -race spends most of its time in one package,
    # internal/wiki, leaving half the threads idle (294 s instead of about
    # 375 s for both, 16 threads, 2026-12-09). Go's output is held back and
    # shown after pytest's, so a run killed from outside shows none of it.
    # In CI (GitHub's and Forgejo's set CI; Forgejo's runs a copy) one after
    # the other: both at once need more memory than its runners can spare.
    together=
    if [[ -z "$ZONE_COPY_REPO" && -z "${CI:-}" ]] && (( $(nproc 2>/dev/null || echo 1) >= 8 )); then
      together=1
    fi
    if [[ -n $together ]]; then
      say "Running the tests in the tools image: gofmt, go vet, then go test -race and pytest at the same time…"
    else
      say "Running the tests in the tools image: gofmt, go vet, go test -race, then pytest…"
    fi
    pyguards=()
    if [[ -n "${CI:-}" ]]; then
      say "In CI the guards are left out: ./run.sh test runs them where CI isn't set, before a change lands."
      pyguards=(-m "not guard")
    fi
    # Each run of the Go tests goes without the capabilities that let the
    # image's user, root, read and write past a file's mode (setpriv drops
    # DAC_OVERRIDE and DAC_READ_SEARCH), so the tests of a file or folder
    # Zonewiki can't read run instead of skipping. The Go tests alone: pytest and the writes into
    # the repo keep them, as a repo copied in (CI) or mounted by a rootful
    # engine belongs to another user.
    # ZONE_TEST_RACE=1: the server the API tests start is built with the race
    # detector too (tests/goserver.py); several times slower.
    in_image "$image" ${ZONE_TEST_RACE:+-e ZONE_TEST_RACE=1} ${together:+-e ZONE_TESTS_TOGETHER=1} -- sh -c \
      'echo "==> gofmt, go vet" >&2
       (cd go && f=$(gofmt -l . ../zonefiles.go) && if [ -n "$f" ]; then echo "Not gofmt-formatted (paths under go/; format them with ./run.sh ask gofmt -w go/FILE…):" $f >&2; exit 1; fi &&
         go vet ./...) || exit 1
       # -skip=^(TestA|TestB)$ in CI, unquoted below as $nodac is: no space, no * ? [ in it.
       skip=
       if [ -n "$CI" ]; then skip=$(scripts/guardnames.sh) || exit 1; skip="-skip=$skip"; fi
       gotests() {
         nodac="setpriv --bounding-set=-dac_override,-dac_read_search"
         gotest="$nodac go test $skip"
         cd go && echo "==> go test -race, and each package'"'"'s own coverage" >&2 && prof=$(mktemp) &&
           $nodac ../scripts/racetests.sh "$prof" $skip && ../scripts/owncoverage.sh "$prof" &&
           echo "==> the encoder without the simd experiment" >&2 && GOEXPERIMENT= go vet ./internal/encoder && GOEXPERIMENT= $gotest ./internal/encoder &&
           echo "==> the fault matrix'"'"'s build (-tags faultpoints)" >&2 && faults=$(../scripts/faultpointtests.sh) && go vet -tags faultpoints ${faults#* } && $gotest -tags faultpoints $faults &&
           echo "==> the SQLite store'"'"'s build (-tags sqlitestore), and the modules a plain build links" >&2 && go vet -tags sqlitestore . ./internal/sqlitestore ./internal/store ./internal/store/storetest ./internal/access ./internal/spaces ./internal/shared ./internal/pages ./internal/tasks ./internal/content ./internal/mcp ./internal/taskfiles ./internal/search ./internal/news ./internal/wiki ./internal/wiki/wikitest ./internal/web && $gotest -tags sqlitestore ./internal/sqlitestore ./internal/taskfiles ./internal/search ./internal/news ./internal/wiki/wikitest && $gotest -tags sqlitestore -run SQLite . ./internal/store ./internal/store/storetest ./internal/access ./internal/spaces ./internal/shared ./internal/pages ./internal/tasks ./internal/content ./internal/mcp ./internal/wiki ./internal/web && $gotest -tags sqlitestore -run 'OnEveryStore/^sqlite$' ./internal/spaces ./internal/shared ./internal/pages ./internal/tasks &&
           go build -tags sqlitestore -o /dev/null . && plain=$(mktemp) && go build -o "$plain" . && sh ../scripts/released-modules.sh "$plain"
       }
       if [ -z "$ZONE_TESTS_TOGETHER" ]; then
         (gotests) || exit 1
         '"$API_TESTS"'
         exit
       fi
       echo "==> go test -race and pytest at the same time (go test'"'"'s output after pytest'"'"'s)" >&2
       goout=$(mktemp)
       (gotests) >"$goout" 2>&1 &
       gopid=$!
       {
         '"$API_TESTS"'
       }
       prc=$?
       wait "$gopid"
       grc=$?
       cat "$goout"
       if [ "$grc" -ne 0 ]; then echo "go test failed (exit $grc)" >&2; exit "$grc"; fi
       exit "$prc"' -- "${pyguards[@]}" "${@:2}"
    ;;
  api)
    needs_checkout api
    test_lock api
    # The unit/API tests alone, as test runs them, without the Go checks:
    # for narrowed runs while building (-k, a test file). The server they
    # start is built by the tests themselves (tests/goserver.py). A change
    # still lands only after ./run.sh test.
    image=$(build_image zonewiki-tools -f Containerfile.tools)
    say "Running pytest alone in the tools image; gofmt, go vet and go test were skipped (./run.sh test is the full check)…"
    in_image "$image" ${ZONE_TEST_RACE:+-e ZONE_TEST_RACE=1} -- sh -c "$API_TESTS" -- "${@:2}"
    ;;
  quick)
    needs_checkout quick
    # The check while building, in seconds rather than test's minutes:
    # gofmt, go vet and go test (without -race) of the Go packages named or
    # changed, and pytest of the test files named or changed. A change lands
    # only after ./run.sh test. ./run.sh quick [go/PKG…|go/FILE.go…] [tests/FILE…]
    # [-run RE] [-k EXPR] [-shuffle on|off|N] [-count N] (also -flag=value; the last two
    # go test's, for a flaky or order-bound test) [-noguards]: without packages or
    # files, what differs from main (committed or not) picks them, the root
    # package where a file of its own does (one of go/guards: the guards). Any file changed, whatever it is
    # (the guards read more than Go), and any Go package tested, brings the guards,
    # those of every package with a *_guard_test.go, by their names
    # (scripts/guardnames.sh finds both), not narrowed by -run: a guard a
    # change breaks shows while building. The root's other tests (export, format,
    # adopt) run at the join unless it is named or changed. -noguards, only
    # with -run and not with go/guards named, leaves the guards out,
    # but the limit on complexity, which only parses (measured 2026-12-26: 0.4
    # to 4.2 s more after an edit, most of it compiling go/guards; next to
    # nothing from the cache), and what -run names of go/guards where a guard
    # there changed.
    # The fault points' tests (-tags faultpoints) of the packages tested
    # run too, and with nothing named those of a package that covers one
    # with more than its tests changed (scripts/faultpointtests.sh finds
    # both), narrowed by -run.
    # No test lock: it is
    # small, and waiting minutes behind a full run is what it is for
    # avoiding. Go's build and test cache is the zt-gocache volume (ask's),
    # so an unchanged package isn't tested again; scripts/gocache.sh caps it.
    pkgs=() pyargs=() kargs=() gorun= goshuffle= gocount= named= noguards= codechanged=
    shift
    while [[ $# -gt 0 ]]; do
      # Go's own spelling, -shuffle=on, means the same as -shuffle on.
      case "$1" in -run=*|-shuffle=*|-count=*) set -- "${1%%=*}" "${1#*=}" "${@:2}" ;; esac
      # One spelling for each package (no //, no /./, no / or /. at the end),
      # as the lists of the SQLite runs below and scripts/faultpointtests.sh
      # compare it as text. A Go file stands for its folder's package: go
      # test of the file alone would compile it without the rest.
      if [[ $1 == go/* ]]; then
        p=$(printf '%s\n' "$1" | sed -E 's#(/\.?)+/#/#g; s#/\.?$##')
        [[ $p != *.go ]] || p=$(dirname "$p")
        set -- "$p" "${@:2}"
      fi
      case "$1" in
        -run) gorun=${2:?./run.sh quick: -run needs a pattern}; shift 2 ;;
        -k) kargs=(-k "${2:?./run.sh quick: -k needs an expression}"); shift 2 ;;
        -shuffle)
          [[ ${2:-} =~ ^(on|off|[0-9]+)$ ]] || { echo "./run.sh quick: -shuffle takes on, off or a seed." >&2; exit 1; }
          goshuffle=$2; shift 2 ;;
        -count)
          [[ ${2:-} =~ ^[1-9][0-9]*$ ]] || { echo "./run.sh quick: -count takes a number above 0." >&2; exit 1; }
          gocount=$2; shift 2 ;;
        -noguards) noguards=1; shift ;;
        # A way up could name the root package, or leave go/, unseen.
        go/..|go/../*|go/*/..|go/*/../*) echo "./run.sh quick: '$1' has a .. in it; name the package itself." >&2; exit 1 ;;
        go) pkgs+=(.) named=1; shift ;;
        go/*) pkgs+=("./${1#go/}") named=1; shift ;;
        tests/*) pyargs+=("$1") named=1; shift ;;
        *) echo "./run.sh quick: '$1' is neither go/PKG, tests/FILE, -run RE, -k EXPR, -shuffle, -count nor -noguards." >&2; exit 1 ;;
      esac
    done
    if [[ -n $noguards ]]; then
      [[ -n $gorun ]] || { echo "./run.sh quick: -noguards needs -run: a whole package's run is a check, and has the guards." >&2; exit 1; }
      [[ -z $named || ${#pkgs[@]} -gt 0 ]] || { echo "./run.sh quick: -noguards needs a Go package: test files alone run no guards." >&2; exit 1; }
      ! printf '%s\n' "${pkgs[@]}" | grep -qxE '\./guards(/\.\.\.)?|\./\.\.\.' || { echo "./run.sh quick: -noguards can't go with go/guards named, nor with go/...: they hold the guards. Name another package, or leave -noguards out." >&2; exit 1; }
    fi
    guards= changed= untracked=
    if [[ -z $named ]]; then
      # A failed git is an error, never "nothing changed".
      base=$(git merge-base HEAD main) || { echo "./run.sh quick: no merge base with main; name what to check." >&2; exit 1; }
      # --no-renames: a moved file names the package it left too.
      changed=$(git -c core.quotePath=false diff --name-only --no-renames "$base") &&
        untracked=$(git -c core.quotePath=false ls-files --others --exclude-standard) || exit 1
      while IFS= read -r f; do
        # A file of go/guards (changed, new, renamed or gone): the guards by
        # name are its run (a guard of another package brings that package
        # whole, as any file); with -noguards, what -run names of go/guards
        # (the guard being tried).
        if [[ $f == go/guards/*_guard_test.go ]]; then
          [[ -z $noguards ]] || pkgs+=(./guards)
          continue
        fi
        case "$f" in
          # The package a file is part of (a template or testdata too): the
          # nearest folder up that still has Go files, the root left to root.
          go/go.mod|go/go.sum) pkgs+=(./...) ;;
          go/*)
            d=${f%%/testdata/*}
            [[ $d != "$f" ]] || d=$(dirname "$f")
            while [[ $d == go/* ]] && ! compgen -G "$d/*.go" >/dev/null; do d=$(dirname "$d"); done
            [[ $d != go/* ]] && p=. || p=./${d#go/}
            pkgs+=("$p")
            # The SQLite store has no files without its tag: go list fails.
            [[ $f == *_test.go || $p == ./internal/sqlitestore || " $codechanged " == *" $p "* ]] || codechanged+=" $p" ;;
          zonefiles.go) pkgs+=(.) ;;
        esac
        case "$f" in
          tests/e2e/*|tests/test_tasks_core.py) ;;
          tests/test_*.py) [[ ! -e $f ]] || pyargs+=("$f") ;;
          public/*.js) pyargs+=(tests/test_js_guards.py) ;;
          # The tests that read the docs: a change of these alone lands after
          # quick (Tests in AGENTS.md), so a new such test goes here too.
          README.md|docs/*)
            pkgs+=(./internal/web)
            pyargs+=(tests/test_help.py tests/test_mcp.py::TestZoneHelp
              tests/test_image.py::test_the_ordinary_build_has_no_fault_point
              tests/test_import.py::test_the_form_says_what_to_zip_and_asks_for_the_space
              tests/test_public.py::test_the_spec_lists_the_visitors_routes) ;;
        esac
      done < <(printf '%s\n' "$changed" "$untracked" | sort -u)
    fi
    # Each package and test file once, in a stable order (no mapfile: bash 3.2).
    # The SQLite store builds only with its tag: checked apart, with it.
    # A package test runs on SQLite too gets those runs as test has them:
    # taskfiles', search's, news's and wikitest's whole under the tag
    # (tagged); the SQLite tests of the others (tagsqlite, -run SQLite),
    # and the sqlite case of the OnEveryStore tests of four (tagevery);
    # with -run, its pattern (tagsqlite), skipping the tests neither
    # names, which are made for git and may fail under the tag.
    # ./... (a changed go.mod or go.sum) is each of them too, so it gets
    # all of those runs.
    # One list of each kind, read by both (a package on one list alone
    # would lose its SQLite run on a go.mod change).
    sqlite_whole=" ./internal/taskfiles ./internal/search ./internal/news ./internal/wiki/wikitest "
    sqlite_every=" ./internal/spaces ./internal/shared ./internal/pages ./internal/tasks "
    sqlite_tests=" . ./internal/store ./internal/store/storetest ./internal/access ./internal/content ./internal/mcp ./internal/wiki ./internal/web "
    if printf '%s\n' "${pkgs[@]}" | grep -qxF ./...; then
      # shellcheck disable=SC2206 # the lists split on their spaces
      pkgs+=(./internal/sqlitestore $sqlite_whole $sqlite_every $sqlite_tests)
    fi
    list=$(printf '%s\n' "${pkgs[@]}" | sort -u) pkgs=() tagged= tagsqlite= tagevery=
    while IFS= read -r a; do
      a=${a%/}
      if [[ -z $a ]]; then continue
      elif [[ $a == ./internal/sqlitestore ]]; then tagged+=" $a"
      elif [[ $sqlite_whole == *" $a "* ]]; then pkgs+=("$a") tagged+=" $a"
      elif [[ $sqlite_every == *" $a "* ]]; then pkgs+=("$a") tagsqlite+=" $a" tagevery+=" $a"
      elif [[ $sqlite_tests == *" $a "* ]]; then pkgs+=("$a") tagsqlite+=" $a"
      else pkgs+=("$a")
      fi
    done <<<"$list"
    [[ -z $gorun ]] || tagevery=
    tagged=${tagged# } tagsqlite=${tagsqlite# } tagevery=${tagevery# }
    list=$(printf '%s\n' "${pyargs[@]}" | sort -u) pyargs=()
    while IFS= read -r a; do [[ -z $a ]] || pyargs+=("$a"); done <<<"$list"
    [[ ${#kargs[@]} -eq 0 ]] || pyargs+=("${kargs[@]}")
    # Every package's guards run apart whenever a Go package is tested or a
    # file changed, also beside their package tested whole (./guards, ./...): go
    # test may answer for it from its cache, which sees no change outside go/.
    if [[ ${#pkgs[@]} -gt 0 || -n $tagged$changed$untracked ]]; then guards=1; fi
    [[ -z $noguards ]] || guards=
    if [[ ${#pkgs[@]} -eq 0 && -z $tagged && -z $guards && ${#pyargs[@]} -eq 0 ]]; then
      say "Nothing to check: no Go package or test file named, and none changed against main."
      exit 0
    fi
    image=$(build_image zonewiki-tools -f Containerfile.tools)
    say "A quick check in the tools image: ${pkgs[*]:-no Go packages}${tagged:+, -tags sqlitestore $tagged}${tagsqlite:+, -tags sqlitestore -run ${gorun:-SQLite} $tagsqlite}${guards:+, the guards}${noguards:+, without the guards but the limit on complexity}${pyargs[*]:+, pytest ${pyargs[*]}} (./run.sh test is the full check, before landing)…"
    # The fuzz's knobs (tests/e2e/test_together_fuzz.py) and the editors'
    # simulation's (tests/test_editsim.py), and which probe ask_all asks
    # (tests/asked.py), where set.
    fuzz=()
    for v in FUZZ_SEEDS FUZZ_STEPS FUZZ_REPLAY FUZZ_SHRINK SIM_ORDERS SIM_SEED SIM_ORDER SIM_PROFILE SIM_STEPS ZONE_PROBE; do [[ -z ${!v} ]] || fuzz+=(-e "$v=${!v}"); done
    in_image "$image" -v zt-gocache:/root/.cache/go-build -e "QUICK_PKGS=${pkgs[*]}" -e "QUICK_TAGGED=$tagged" -e "QUICK_RUN=$gorun" \
      -e "QUICK_TAGSQLITE=$tagsqlite" -e "QUICK_TAGEVERY=$tagevery" -e "QUICK_CODECHANGED=${codechanged# }" \
      -e "QUICK_SHUFFLE=$goshuffle" -e "QUICK_COUNT=$gocount" "${fuzz[@]}" \
      -e "QUICK_GUARDS=$guards" -e "QUICK_NOGUARDS=$noguards" -e "QUICK_PYTEST=${pyargs[*]:+1}" -- sh scripts/gocache.sh sh -c \
      'failed=
       # Every planned run runs, a failed one noted: the SQLite runs are
       # never left out behind a known red; the exit 1 at the end.
       note() { failed="$failed
  $1"; }
       if [ -n "$QUICK_PKGS" ]; then
         echo "==> gofmt, go vet, go test $QUICK_PKGS (without -race)" >&2
         (cd go && f=$(gofmt -l . ../zonefiles.go) && if [ -n "$f" ]; then echo "Not gofmt-formatted (paths under go/; format them with ./run.sh ask gofmt -w go/FILE…):" $f >&2; exit 1; fi &&
           go vet $QUICK_PKGS &&
           setpriv --bounding-set=-dac_override,-dac_read_search go test ${QUICK_RUN:+-run "$QUICK_RUN"} ${QUICK_SHUFFLE:+-shuffle "$QUICK_SHUFFLE"} ${QUICK_COUNT:+-count "$QUICK_COUNT"} $QUICK_PKGS) || note "go test $QUICK_PKGS"
       fi
       if [ -n "$QUICK_PKGS" ]; then
         if faults=$(scripts/faultpointtests.sh --of "$QUICK_PKGS" --covering "$QUICK_CODECHANGED" --run "$QUICK_RUN"); then
           if [ -n "$faults" ]; then
             pkgs=${faults#* } run=${faults%% *}
             run=${run#-run=}
             case $QUICK_RUN in */*) run=$QUICK_RUN ;; esac
             echo "==> go vet, go test -tags faultpoints -run $run $pkgs (without -race)" >&2
             (cd go && go vet -tags faultpoints $pkgs &&
               setpriv --bounding-set=-dac_override,-dac_read_search go test -tags faultpoints -run "$run" ${QUICK_SHUFFLE:+-shuffle "$QUICK_SHUFFLE"} ${QUICK_COUNT:+-count "$QUICK_COUNT"} $pkgs) || note "go test -tags faultpoints $pkgs"
           fi
         else
           note "scripts/faultpointtests.sh (which fault point tests to run)"
         fi
       fi
       if [ -n "$QUICK_TAGGED" ]; then
         echo "==> gofmt, go vet, go test -tags sqlitestore $QUICK_TAGGED (without -race)" >&2
         (cd go && f=$(gofmt -l .) && if [ -n "$f" ]; then echo "Not gofmt-formatted (paths under go/; format them with ./run.sh ask gofmt -w go/FILE…):" $f >&2; exit 1; fi &&
           go vet -tags sqlitestore $QUICK_TAGGED &&
           setpriv --bounding-set=-dac_override,-dac_read_search go test -tags sqlitestore ${QUICK_RUN:+-run "$QUICK_RUN"} ${QUICK_SHUFFLE:+-shuffle "$QUICK_SHUFFLE"} ${QUICK_COUNT:+-count "$QUICK_COUNT"} $QUICK_TAGGED) || note "go test -tags sqlitestore $QUICK_TAGGED"
       fi
       sqlitetests() {
         (cd go && if [ -n "$QUICK_RUN" ]; then
             gits=$(sed -nE "s/^func (Test[A-Za-z0-9_]*)\(.*/\1/p" "$1"/*_test.go | grep -vE "SQLite|OnEveryStore" | sort -u | paste -sd "|" -)
           fi
           go vet -tags sqlitestore "$@" &&
           setpriv --bounding-set=-dac_override,-dac_read_search go test -tags sqlitestore -run "$run" ${QUICK_RUN:+-skip "^($gits)\$|OnEveryStore/^git\$"} ${QUICK_SHUFFLE:+-shuffle "$QUICK_SHUFFLE"} ${QUICK_COUNT:+-count "$QUICK_COUNT"} "$@") || note "go test -tags sqlitestore -run $run $*"
       }
       if [ -n "$QUICK_TAGSQLITE" ]; then
         run=${QUICK_RUN:-SQLite}
         echo "==> go test -tags sqlitestore -run $run $QUICK_TAGSQLITE (without -race${QUICK_RUN:+, the SQLite and OnEveryStore tests alone})" >&2
         # With a pattern each package by itself: the names of all of them
         # are more than one argument may hold (128 KiB on Linux).
         if [ -n "$QUICK_RUN" ]; then for p in $QUICK_TAGSQLITE; do sqlitetests "$p"; done
         else sqlitetests $QUICK_TAGSQLITE; fi
       fi
       if [ -n "$QUICK_TAGEVERY" ]; then
         echo "==> go test -tags sqlitestore -run OnEveryStore/^sqlite\$ $QUICK_TAGEVERY (without -race)" >&2
         (cd go && setpriv --bounding-set=-dac_override,-dac_read_search go test -tags sqlitestore -run "OnEveryStore/^sqlite\$" ${QUICK_SHUFFLE:+-shuffle "$QUICK_SHUFFLE"} ${QUICK_COUNT:+-count "$QUICK_COUNT"} $QUICK_TAGEVERY) || note "go test -tags sqlitestore -run OnEveryStore/^sqlite\$ $QUICK_TAGEVERY"
       fi
       if [ -n "$QUICK_GUARDS" ]; then
         # No names or no packages is a failed run, never one of every test
         # or none.
         # -count=1: the guards read files outside the module go/ (AGENTS.md,
         # docs/), whose changes the test cache does not see.
         (names=$(scripts/guardnames.sh) && guarded=$(scripts/guardnames.sh --packages) && cd go &&
           echo "==> go test" $guarded "(the guards alone)" >&2 &&
           set -- && for p in $guarded; do set -- "$@" "$p"/*_guard_test.go; done &&
           f=$(gofmt -l "$@") && if [ -n "$f" ]; then echo "Not gofmt-formatted (paths under go/; format them with ./run.sh ask gofmt -w go/FILE…):" $f >&2; exit 1; fi &&
           setpriv --bounding-set=-dac_override,-dac_read_search go test -count=1 -run "$names" $guarded) || note "go test (the guards)"
       fi
       if [ -n "$QUICK_NOGUARDS" ]; then
         echo "==> go test ./guards (the limit on complexity alone)" >&2
         (cd go && setpriv --bounding-set=-dac_override,-dac_read_search go test -run "^TestNoFunctionGetsMoreComplex\$" ./guards) || note "go test ./guards (the limit on complexity)"
       fi
       if [ -n "$QUICK_PYTEST" ]; then
         { '"$API_TESTS"'
         } || note "pytest"
       fi
       if [ -n "$failed" ]; then
         echo "==> failed:$failed" >&2
         exit 1
       fi
       if [ -n "$QUICK_NOGUARDS" ]; then
         echo "==> without the guards but the limit on complexity: they still have to run before a commit (./run.sh quick with the packages, or go)" >&2
       fi' -- "${pyargs[@]}"
    ;;
  owncoverage)
    needs_checkout owncoverage
    test_lock owncoverage
    # Raise go/owncoverage.txt from a run of the Go tests as test runs them
    # (race, -cover), in the commit that adds tests: a line only upward,
    # unless --lower (its reason then goes in the commit message). The Go
    # tests without root's DAC capabilities, as test runs them.
    image=$(build_image zonewiki-tools -f Containerfile.tools)
    say "Measuring each package's own coverage (go test -race -cover) in the tools image, to raise go/owncoverage.txt…"
    in_image "$image" -- sh -c \
      'cd go && prof=$(mktemp) && setpriv --bounding-set=-dac_override,-dac_read_search ../scripts/racetests.sh "$prof" >&2 &&
       ../scripts/owncoverage.sh --write "$@" "$prof"' -- "${@:2}"
    ;;
  bench)
    needs_checkout bench
    test_lock bench
    # The tasks at a team's size (tests/bench_tasks.py: 100 users, 40 lists,
    # 5,000 open and 25,000 closed tasks), in the tools image: its table, and
    # a failure where a budget is passed; then once more against a server
    # built with the race detector, for what that reports (no budgets: it is
    # several times slower). ZONE_BENCH_SLACK=3 allows three times the time
    # budgets (CI's runners are slower and noisier than a desk's machine).
    # Then a big vault imported (tests/bench_import.py: 5,000 notes).
    # The wikis live in an anonymous volume (TMPDIR, removed with the
    # container), not in the container's own filesystem, which podman mounts
    # with fsync=volatile: there an fsync costs nothing, on a volume it is real,
    # as on CI's runner and a server, so the budgets see what syncs cost.
    image=$(build_image zonewiki-tools -f Containerfile.tools)
    say "Measuring the tasks at a team's size in the tools image (tests/bench_tasks.py)…"
    in_image "$image" -v /bench -e TMPDIR=/bench ${ZONE_BENCH_SLACK:+-e ZONE_BENCH_SLACK="$ZONE_BENCH_SLACK"} ${ZONE_BENCH_SIZE:+-e ZONE_BENCH_SIZE="$ZONE_BENCH_SIZE"} -- sh -c \
      'python3 -m pytest -q -p no:cacheprovider -n 0 -s tests/bench_tasks.py "$@" || exit 1
       echo; echo "The same against a server built with the race detector (no budgets):"
       ZONE_TEST_RACE=1 python3 -m pytest -q -p no:cacheprovider -n 0 tests/bench_tasks.py "$@" || exit 1
       echo; echo "A big vault imported (tests/bench_import.py, with its budgets):"
       python3 -m pytest -q -p no:cacheprovider -n 0 -s tests/bench_import.py' -- "${@:2}"
    ;;
  bench-together)
    needs_checkout bench-together
    test_lock bench-together
    # Two people on one page (tests/e2e/bench_together.py): alice and bob
    # type scripted phrases into one page at a person's pace, in Chromium, on
    # each editor, with the editor's own timers; a table of clashes, how long
    # a phrase takes to show in the other editor, caret jumps, view shifts and
    # lost text, against its budgets. One test at a time (-n 0): two browsers
    # beside another test's would make the times the machine's.
    # ZONE_BENCH_TOGETHER_JSON=FILE writes the table as JSON there too.
    image=$(build_image zonewiki-tools -f Containerfile.tools)
    out=()
    if [[ -n "${ZONE_BENCH_TOGETHER_JSON:-}" ]]; then
      json=$(realpath -m "$ZONE_BENCH_TOGETHER_JSON")
      mkdir -p "$(dirname "$json")"
      out=(-v "$(dirname "$json"):/bench-out:z" -e "ZONE_BENCH_TOGETHER_JSON=/bench-out/$(basename "$json")")
    fi
    say "Measuring two people on one page in the tools image (tests/e2e/bench_together.py, about 11 minutes)…"
    in_image "$image" --ipc=host "${out[@]}" ${ZONE_BENCH_SLACK:+-e ZONE_BENCH_SLACK="$ZONE_BENCH_SLACK"} -- sh -c \
      'python3 -m pytest -q -p no:cacheprovider -n 0 -s tests/e2e/bench_together.py "$@"' -- "${@:2}"
    ;;
  e2e)
    needs_checkout e2e
    test_lock e2e
    # Browser tests (headless Chromium via Playwright) plus the Node-run
    # tasks-core.js tests, in the tools image (Containerfile.tools).
    # In parallel (pytest-xdist), one worker per two CPUs: each runs its own
    # Chromium, and a worker per CPU starves the browsers until
    # timing-sensitive tests fail. -n 0 (or any -n) in the extra args
    # overrides it. An idle worker takes over tests queued for another.
    image=$(build_image zonewiki-tools -f Containerfile.tools)
    say "Running the browser and tasks-core tests in the tools image…"
    in_image "$image" --ipc=host -- sh -c \
      'n=$(( $(nproc) / 2 )); [ "$n" -ge 1 ] || n=1
       python3 -m pytest tests/e2e tests/test_tasks_core.py -v -p no:cacheprovider \
         -n "$n" --dist worksteal "$@"' -- "${@:2}"
    ;;
  flaky)
    needs_checkout flaky
    test_lock flaky
    # Finds a browser test that fails now and then, and shows that its fix
    # holds: the chosen tests N times each (20; ZONE_E2E_REPEAT in
    # tests/e2e/conftest.py) on a machine made busy, as a CI runner with a
    # second run beside it is: a worker per CPU, twice e2e's, and four busy
    # loops per CPU beside them. ./run.sh flaky [N] [pytest args], e.g.
    # ./run.sh flaky 50 -k one_line_per_task. Without -k it is the whole
    # suite N times: name the tests.
    n=20
    if [[ ${2:-} =~ ^[0-9]+$ ]]; then n=$2; shift; fi
    image=$(build_image zonewiki-tools -f Containerfile.tools)
    say "Running the chosen browser tests $n times each on a busy machine, in the tools image…"
    in_image "$image" --ipc=host -e "ZONE_E2E_REPEAT=$n" -- sh -c \
      'cpus=$(nproc); i=0
       while [ "$i" -lt $(( cpus * 4 )) ]; do (while :; do :; done) & i=$(( i + 1 )); done
       python3 -m pytest tests/e2e -q -p no:cacheprovider -n "$cpus" "$@"; code=$?
       kill $(jobs -p) 2>/dev/null
       exit $code' -- "${@:2}"
    ;;
  retrieval)
    needs_checkout retrieval
    test_lock retrieval
    # Search's quality against its floor (tests/retrieval: a sample wiki, the
    # questions asked of it and the least each ranking must find; Measuring
    # retrieval in docs/spec/search.md), in the app's image with the model
    # baked in, whatever .env says: the hybrid ranking can't be measured
    # without it. A tag of its own, so the image up runs stays as .env built
    # it. Measured on a copy the command makes a wiki of (--sample), never in
    # the checkout. Fails when a ranking finds less than its floor; the keyword
    # ranking's floor is held by ./run.sh test too (TestRetrievalHoldsItsFloor).
    image=$(build_image zonewiki-retrieval -f Containerfile --build-arg "ZONE_BUILD=$ZONE_BUILD" \
      --build-arg ZONE_SEMANTIC_SEARCH=on)
    say "Measuring search on tests/retrieval/ against floors.json, in the app's image…"
    in_image "$image" -e ZONE_SEMANTIC_SEARCH=on -- \
      /app/zonewiki eval --sample /repo/tests/retrieval/wiki --floor /repo/tests/retrieval/floors.json /repo/tests/retrieval/questions.json "${@:2}"
    ;;
  crash)
    needs_checkout crash
    # A server, its git children and edits by hand recorded under strace, and
    # what a power cut or a kill leaves of the wiki started again and judged
    # (tests/crash). What it finds is kept in ZONE_CRASH_KEEP, mounted under
    # its own name, where the lock of the one hunt lies too. The hunt and the
    # plants only by this command, never in test, quick, e2e or CI: those have
    # the short check (tests/test_crash_short.py). The wikis lie in memory in
    # /work. Four CPUs and 6 GB, where the engine can set limits: podman in a
    # pod can't (no cgroups), and the server's GOMAXPROCS (tests/crash) and
    # nice stand alone there.
    image=$(build_image zonewiki-tools -f Containerfile.tools)
    keep=${ZONE_CRASH_KEEP:-$HOME/.local/state/zonewiki-crash}
    mkdir -p "$keep"
    limits=(--cpus=4 --memory=6g)
    if ! $ENGINE run --rm "${limits[@]}" "$image" true >/dev/null 2>&1; then
      say "$ENGINE can't limit a container's CPUs and memory here: running without limits."
      limits=()
    fi
    say "Recording a server under strace in the tools image (tests/crash)…"
    # In the background, so that this shell hears SIGTERM and Ctrl+C at once
    # and passes them on: the harness then stops its server and ends.
    name=zonewiki-crash-$$
    trap '$ENGINE kill -s TERM "$name" >/dev/null 2>&1 || true' TERM INT
    in_image "$image" --name "$name" ${limits[@]+"${limits[@]}"} --tmpfs /work:rw,exec,size=3g -v zt-gocache:/root/.cache/go-build \
      -v "$keep:$keep:z" -e "ZONE_CRASH_KEEP=$keep" -e ZONE_CRASH_DIR=/work -e PYTHONDONTWRITEBYTECODE=1 -- \
      sh scripts/gocache.sh nice -n 10 python3 -m tests.crash "${@:2}" &
    run=$!
    while :; do
      code=0
      wait "$run" || code=$?
      kill -0 "$run" 2>/dev/null || break     # else a signal ended the wait, not the run
    done
    exit "$code"
    ;;
  binaries)
    needs_checkout binaries
    # The release binaries (Release binaries in docs/spec/deployment.md):
    # zonewiki for Linux and macOS, amd64 and arm64, without cgo (static on
    # Linux) and with the simd experiment the image sets (semantic search's
    # model at full speed), the browser code and the docs built in (zonefiles.go), into
    # dist/ with LICENSE, THIRD_PARTY_LICENSES and SHA256SUMS; in the tools
    # image, with its pinned Go (the image's). CI's release job attaches them
    # to a v* tag's GitHub release. The build string is git's, as for any go
    # build (safe.directory: the repo is the host user's, not the container's).
    # The big vendored bundles go in gzipped, as the image's do: packed in a
    # copy of public/ in the container's /tmp (scripts/pack-vendor.sh) and
    # swapped in by go build -overlay, which go:embed follows, so the
    # checkout stays as committed even if the build fails. Each binary links
    # no module but goldmark, x/text and x/sys (scripts/released-modules.sh: go
    # version -m), whatever else go.mod names for a tagged build.
    image=$(build_image zonewiki-tools -f Containerfile.tools)
    say "Building the release binaries in the tools image, into dist/…"
    in_image "$image" -e GIT_CONFIG_COUNT=1 -e GIT_CONFIG_KEY_0=safe.directory -e GIT_CONFIG_VALUE_0='*' -- sh -c \
      'set -e
       tmp=$(mktemp -d)
       cp -R public "$tmp/"
       sh scripts/pack-vendor.sh "$tmp/public" > "$tmp/packed"
       sep= overlay=
       while read -r p; do
         overlay="$overlay$sep\"$PWD/public/$p\":\"\",\"$PWD/public/$p.gz\":\"$tmp/public/$p.gz\""
         sep=,
       done < "$tmp/packed"
       echo "{\"Replace\":{$overlay}}" > "$tmp/overlay.json"
       rm -rf dist
       mkdir dist
       for target in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64; do
         os=${target%/*} arch=${target#*/}
         name=zonewiki-$(echo "$os" | sed s/darwin/macos/)-$arch
         echo "==> dist/$name" >&2
         (cd go && CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath -ldflags="-s -w" -overlay "$tmp/overlay.json" -o "../dist/$name" .)
       done
       sh scripts/released-modules.sh dist/zonewiki-*
       cp LICENSE THIRD_PARTY_LICENSES dist/
       cd dist
       sha256sum zonewiki-* LICENSE THIRD_PARTY_LICENSES > SHA256SUMS
       ls -l'
    if [[ -n "$ZONE_COPY_REPO" ]]; then
      say "Built in a copy of the repo (ZONE_COPY_REPO): nothing came back to dist/."
    else
      say "The binaries are in $PWD/dist/."
    fi
    ;;
  leaks)
    needs_checkout leaks
    # Secrets in the git history (gitleaks, in the tools image); extra args
    # go to `gitleaks git`, e.g. --pre-commit --staged for staged changes
    # only (the pre-commit hook). A leak exits with 3, so the hook can tell
    # it from an engine that doesn't work. safe.directory: the repo belongs
    # to the host user, not the container's. GIT_INDEX_FILE: for commit -a
    # or commit <path>, git hands the hook a temporary index (a host path);
    # without it, git in the container would scan .git/index, which lacks
    # those changes. One outside the repo can't be reached: exit 2.
    # In a git worktree .git is a file that names the repo's own .git by its
    # host path, where the worktree's index is too: that folder is mounted
    # at the same path, read-only, so git in the container finds both.
    idx=() gitdir=()
    repo=$(pwd -P)
    common=
    if [[ -f .git && -z "$ZONE_COPY_REPO" ]]; then
      common=$(git rev-parse --path-format=absolute --git-common-dir 2>/dev/null) &&
        common=$(cd "$common" 2>/dev/null && pwd -P) || common=
      [[ -z "$common" ]] || gitdir=(-v "$common:$common:ro,z")
    fi
    if [[ -n "$GIT_INDEX_FILE" ]]; then
      index="$(cd "$(dirname "$GIT_INDEX_FILE")" && pwd -P)/$(basename "$GIT_INDEX_FILE")"
      case "$index" in
        "$repo"/*) idx=(-e "GIT_INDEX_FILE=/repo/${index#"$repo"/}") ;;
        "${common:-/nowhere}"/*) idx=(-e "GIT_INDEX_FILE=$index") ;;
        *) echo "leaks: the index $GIT_INDEX_FILE is outside the repo." >&2; exit 2 ;;
      esac
    fi
    image=$(build_image zonewiki-tools -f Containerfile.tools)
    say "Scanning the git history for secrets (gitleaks, in the tools image)…"
    in_image "$image" "${gitdir[@]}" "${idx[@]}" -e GIT_CONFIG_COUNT=1 -e GIT_CONFIG_KEY_0=safe.directory \
      -e GIT_CONFIG_VALUE_0='*' -- \
      gitleaks git --redact --no-banner --exit-code 3 "${@:2}" .
    ;;
  ask)
    needs_checkout ask
    # Questions about the code (gopls, ast-grep, a quick go build or go vet)
    # in one long-running container of the tools image, zonewiki-ask, started
    # by the first ask and reused by the next, so that a question costs no
    # container start and gopls reads its cache on disk (the zt-gopls
    # volume) from the call before. The checks keep their own
    # containers. The main checkout is mounted at its own path, so git works
    # in its worktrees (.claude/worktrees/: their .git files name it by its
    # host path) and the paths gopls prints are the host's; a checkout
    # elsewhere (this one, if it is a worktree outside it) is mounted beside
    # it. The command runs as given, in the folder ask was called from; the
    # container's own process only waits. The Go build cache is the
    # zt-gocache volume (capped: scripts/gocache.sh), gopls's own cache
    # zt-gopls; the modules are the
    # image's. The container goes with ask-stop, or with the machine; a new
    # tools image is taken at the next start.
    common=$(git rev-parse --path-format=absolute --git-common-dir 2>/dev/null) &&
      common=$(cd "$common" 2>/dev/null && pwd -P) || common=
    main=$(pwd -P)
    [[ -z "$common" || $(basename "$common") != .git ]] || main=$(dirname "$common")
    here=$(pwd -P) mounts=(-v "$main:$main:z") within=$main
    case "$here/" in
      "$main"/*) ;;
      *) mounts+=(-v "$here:$here:z") within="$main or $here" ;;
    esac
    case "$CALLER_DIR/" in
      "$main"/*|"$here"/*) ;;
      *) echo "./run.sh ask runs its command where it is called from, which must be in $within (not $CALLER_DIR)." >&2
         exit 1 ;;
    esac
    if [[ $# -lt 2 ]]; then
      echo "Usage: ./run.sh ask COMMAND… (e.g. ./run.sh ask gopls references go/FILE.go:LINE:COLUMN, ./run.sh ask ast-grep run -l go -p 'refuseAs(\$\$\$)' go/)" >&2
      exit 1
    fi
    status=$($ENGINE inspect -f '{{.State.Status}}' zonewiki-ask 2>/dev/null || true)
    if [[ $status != running ]]; then
      # One that stopped without being removed (the machine went down under
      # it) is removed first.
      case "$status" in
        exited|stopped|dead) $ENGINE rm -f zonewiki-ask >/dev/null 2>&1 || true ;;
      esac
      image=$(build_image zonewiki-tools -f Containerfile.tools)
      say "Starting the zonewiki-ask container (the tools image, $main mounted at its own path; ./run.sh ask-stop stops it)…"
      # Two first asks at once: the second finds the name taken, and the
      # container the first one started; the engine's complaint is shown
      # only when none runs.
      if ! err=$($ENGINE run -d --rm --init --name zonewiki-ask "${mounts[@]}" \
             -v zt-gocache:/root/.cache/go-build -v zt-gopls:/root/.cache/gopls \
             -e GIT_CONFIG_COUNT=1 -e GIT_CONFIG_KEY_0=safe.directory -e GIT_CONFIG_VALUE_0='*' \
             -w "$main" "$image" sleep infinity 2>&1 >/dev/null) &&
         [[ "$($ENGINE inspect -f '{{.State.Status}}' zonewiki-ask 2>/dev/null || true)" != running ]]; then
        echo "The zonewiki-ask container didn't start: $err" >&2
        exit 1
      fi
    fi
    tty=()
    [[ ! -t 0 || ! -t 1 ]] || tty=(-t)
    # The image builds without cgo (Containerfile.tools); the race detector
    # (and -msan, -asan) needs it, so a go command given one of them gets it,
    # as test's run does. Any spelling turns it on, -race=false too: it is
    # this command's alone.
    cgo=()
    if [[ $2 == go ]]; then
      for arg in "${@:3}"; do
        case $arg in
          -race|--race|-race=*|--race=*|-msan|--msan|-msan=*|--msan=*|-asan|--asan|-asan=*|--asan=*)
            cgo=(-e CGO_ENABLED=1) ;;
        esac
      done
    fi
    # A running container may not have this checkout mounted (started from
    # another one): then the command runs without the cache's cap.
    exec $ENGINE exec -i "${tty[@]}" "${cgo[@]}" -w "$CALLER_DIR" zonewiki-ask \
      sh -c 'if [ -f "$0" ]; then exec sh "$0" "$@"; fi; exec "$@"' "$here/scripts/gocache.sh" "${@:2}"
    ;;
  ask-stop)
    needs_checkout ask-stop
    if ! $ENGINE inspect zonewiki-ask >/dev/null 2>&1; then
      say "The zonewiki-ask container isn't there."
    else
      say "Stopping the zonewiki-ask container…"
      $ENGINE rm -f zonewiki-ask >/dev/null
    fi
    ;;
  screenshots)
    needs_checkout screenshots
    # The README's screenshots (docs/screenshots/*.png), from a sample wiki,
    # in the tools image (Playwright).
    image=$(build_image zonewiki-tools -f Containerfile.tools)
    say "Taking the README's screenshots in the tools image…"
    in_image "$image" --ipc=host -- python3 docs/screenshots/make_screenshots.py
    say "The screenshots are in $PWD/docs/screenshots/."
    ;;
  eval)
    needs_checkout eval
    # Retrieval quality on your wiki (zonewiki eval, go/eval.go): the questions
    # are a file in the wiki (default _eval/retrieval.json), the wiki is
    # mounted read-only. The image is the app's with ZONE_SEMANTIC_SEARCH's model
    # baked in, as up builds it, so it compares keyword and hybrid ranking.
    file="${2:-_eval/retrieval.json}"
    if [[ ! -f "$ZONE_DATA/$file" ]]; then
      echo "No questions at $ZONE_DATA/$file (format: go/eval.go)." >&2
      exit 1
    fi
    semantic=$(env_val ZONE_SEMANTIC_SEARCH)
    image=$(build_image zonewiki -f Containerfile --build-arg "ZONE_BUILD=$ZONE_BUILD" \
      --build-arg "ZONE_SEMANTIC_SEARCH=$semantic")
    say "Measuring search on $ZONE_DATA against $file, in the app's image…"
    in_image "$image" -v "$ZONE_DATA:/wiki-data:ro,z" -e ZONE_DATA=/wiki-data \
      -e "ZONE_SEMANTIC_SEARCH=$semantic" -- \
      /app/zonewiki eval "/wiki-data/$file" "${@:3}"
    ;;
  user|group|space|config|export|import)
    # The settings file's commands (zonewiki user …, zonewiki group …, zonewiki config …; see
    # docs/spec/users.md), and the spaces' files' (zonewiki space …), in a one-off container of the app's image, with
    # .env and the wiki as up gives them, so the file is written as Zonewiki's
    # user and import sees .env. A running Zonewiki takes the change itself.
    #
    # export and import (zonewiki export, zonewiki import; Moving a wiki in
    # docs/spec/deployment.md) run the same way. The container sees the
    # wiki's folder and nothing else of this machine, so the archive goes
    # through stdout and stdin: ./run.sh export > wiki.tar.gz,
    # ./run.sh import < wiki.tar.gz (its options before the <).
    case "$1" in
      export)
        if [[ -t 1 ]]; then
          echo "./run.sh export writes the wiki's archive to stdout: ./run.sh export > wiki.tar.gz" >&2
          exit 1
        fi
        set -- export --output - "${@:2}"
        ;;
      import)
        if [[ -t 0 ]]; then
          echo "./run.sh import reads a wiki's archive from stdin: ./run.sh import < wiki.tar.gz" >&2
          exit 1
        fi
        set -- import "${@:2}" -
        ;;
    esac
    needs_wiki
    # In a checkout, the image as up builds it, its output only when the
    # build fails; the prebuilt image compose run pulls if it isn't here.
    if [[ -n "$CHECKOUT" ]]; then
      say "Building Zonewiki's image with $ENGINE compose…"
      log=$(mktemp)
      if ! compose build -q zonewiki >"$log" 2>&1; then
        cat "$log" >&2
        rm -f "$log"
        exit 1
      fi
      rm -f "$log"
    fi
    # No terminal for an export either: one would change the archive's bytes.
    tty=()
    [[ -t 0 && "$1" != export ]] || tty=(-T)
    compose run --rm --no-deps "${tty[@]}" zonewiki /app/zonewiki "$@"
    ;;
  *)
    echo "Unknown command: ./run.sh $1 (./run.sh --help lists the commands)" >&2
    exit 1
    ;;
esac
