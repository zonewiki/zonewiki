# Deployment

Part of Zonewiki's spec (see `AGENTS.md` for the index).

How Zonewiki is built and run: the files that deploy it (`Containerfile`, the compose files, `run.sh`, `.env`), the commands,
running it without `run.sh` or from source, the release binaries, with the prebuilt image (on a computer, a server or a NAS), CI on Forgejo and GitHub,
network access (a Unix socket, systemd), mail, phone access, the version string, the home-screen app,
the data directory (its data format) and its backups, moving a wiki to another Zonewiki (export and import), how Zonewiki packs the wiki's git repository, how big a wiki can be, and moving from Zonewiki 1.

## Files

| File | What it is |
|------|------------|
| `Containerfile` | The image, in three stages |
| `.dockerignore` | What an image build is sent: only what the `Containerfile`s copy (podman reads it too) |
| `compose.yaml` | Runs the prebuilt image, without the repo (a computer, a server, a NAS) |
| `compose.volume.yaml` | Runs the prebuilt image with the wiki in a Docker volume, without a `.env`: pasted into a NAS's container app |
| `compose.build.yaml` | In a checkout: builds the image from it and runs the `zonewiki` container |
| `compose.podman.yaml` | Rootless podman only: `userns_mode: keep-id` (`run.sh` adds it) |
| `run.sh` | The entry point: drives compose (the prebuilt image beside `compose.yaml`, a build in a checkout), runs the tests in the tools image |
| `.env.example` | The template for `.env` |
| `.env` | The deployment's settings (gitignored) |
| `.zone/config` | The wiki's own settings and its users, in the wiki |

### Containerfile

Three stages:

| Stage | What it does |
|-------|--------------|
| `build` | Go (a pinned release, checked against its checksum) builds the server from `go/`, without cgo and with Go's `simd` experiment, Zonewiki's own files built in |
| `semantic` | With `ZONE_SEMANTIC_SEARCH=on`, the model's files; off, an empty folder |
| the image | Ubuntu 26.04 LTS with what the two stages made |

`build` runs `go mod download` first, so a code change doesn't fetch the modules again;
it copies the root's `go.mod` beside `go/` for it, the module of Zonewiki's own files (What the binary holds, below).
Then it copies what `zonefiles.go` builds in (the browser code, the docs, the licenses) and the server's code, and builds:
with `CGO_ENABLED=0` (a static binary; the stage has no C compiler) and `GOEXPERIMENT=simd`, Go's vector arithmetic, on which the binary runs semantic search's model itself (Running the model in `docs/spec/search.md`).

`semantic` fetches the model's files (a fixed revision),
each checked against its SHA-256.
It is its own stage, copying nothing from the repo, so a code change never downloads the model again.

The image has:

- git, `tzdata` and CA certificates via `apt`;
- the model in `/opt/zonewiki-model` (`ZONE_MODEL_DIR`), when built with `ZONE_SEMANTIC_SEARCH=on`;
- the binary as `/app/zonewiki`, with the browser code and the docs built in (no `public/` beside it: it serves its own copies);
- the licenses as `/app/LICENSE`,
  `/app/THIRD_PARTY_LICENSES` (Go, the Go modules, the model)
  (the vendored libraries' are in the binary, with its copy of `public/vendor/`: `zonewiki licenses` prints them all;
  Mermaid's bundled packages in `public/vendor/mermaid/THIRD_PARTY_LICENSES`, written by `docs/licenses/mermaid_notices.py`);
- `HOME=/tmp` (Zonewiki may run as a UID without an account);
- the command `/app/zonewiki --addr 0.0.0.0:5080`: every interface, so the container's network bridge reaches Zonewiki (the binary's default port alone would be the container's localhost); what the host exposes is the port mapping's (Network access, below).

Build args: `ZONE_SEMANTIC_SEARCH` and `ZONE_BUILD` (last layer).
The image is about 0.23 GB, 0.9 GB with the model.

### compose.build.yaml

It builds the image (`build:` with those args) and runs the `zonewiki` container (project and service `zonewiki`).
`run.sh` takes it in a checkout; it works on its own too (`docker compose -f compose.build.yaml up -d --build`), with `unknown` as the build and UTC unless `.env` sets `TZ`.

| Setting | Value and why |
|---------|---------------|
| `env_file: .env` | Passes every setting |
| `environment` | Adds `ZONE_DATA=/wiki-data` (overriding `.env`'s), `ZONE_HOST_DATA` and `TZ` |
| port | `${ZONE_BIND:-127.0.0.1}:${ZONE_PORT:-5080}:5080` |
| the wiki | A bind mount with `create_host_path: false` and `selinux: Z` |
| `init: true` | A minimal init as PID 1 reaps orphaned processes |
| `restart: unless-stopped` | |
| `user: ${ZONE_UID:-1000}:${ZONE_GID:-1000}` | Not root: Zonewiki writes the wiki as the host user |
| healthcheck | `/app/zonewiki health` |
| log driver | `json-file` |

- `ZONE_HOST_DATA` is the host path, for the MCP tools' `file:` lines.
- `create_host_path: false`: a mistyped path errors instead of starting an empty wiki.
- `init: true`: with Zonewiki as PID 1 orphaned processes piled up as zombies (see Packing the repository, below).
- The healthcheck, `/app/zonewiki health`, fetches `/api/health` from localhost (port 5080;
  `zonewiki health :8080` for a Zonewiki started with `--addr :8080`, `zonewiki health unix:PATH` for one on a socket).
  It fails while the settings file has an error Zonewiki didn't take (see Reloading in `docs/spec/users.md`).
  The image has no curl or Python.
  It is reported by `compose ps`;
  restarting an unhealthy container is podman's `--health-on-failure` or an autoheal container's job.
- The log driver `json-file` is Docker's default and podman's alias for k8s-file, so `logs -f` works on both.

With docker compose the settings reach the container through the API;
podman-compose turns `env_file` into `podman create -e KEY=value` arguments, so there the secrets are on a command line for that moment.

### compose.yaml

Zonewiki without the repo: it runs the prebuilt image `ghcr.io/zonewiki/zonewiki:latest` (amd64 and arm64, built by GitHub's CI, see CI (GitHub Actions)) instead of building it,
so the machine needs only Docker (or Podman) with Compose: a computer, a server or a NAS.
It is the way the manual offers first for running Zonewiki in a container, with `run.sh` beside it or on its own (`docker compose up -d`; a Synology's Container Manager finds it by its name);
`compose.build.yaml` is for a checkout, to run its code (a change, a branch, semantic search).
See With the prebuilt image.

Unlike `compose.build.yaml`:

- no `build:`;
- `ZONE_DATA`, `ZONE_UID` and `ZONE_GID` are required (`${…:?message}`: compose stops with the message instead of guessing;
  a wrong UID would only show later as files Zonewiki can't write; `run.sh` fills them in);
- no `selinux: Z` (NAS systems have no SELinux, and older compose versions reject the option):
  on a host with SELinux enforcing (Fedora), label the wiki folder once, `chcon -Rt container_file_t <folder>`, or run Zonewiki from the repo;
- the log is capped (`max-size` 10m, 3 files);
- what is built in comes with the image, not from git or `.env`: the build string is CI's (`ZONE_BUILD`, Version), and semantic search's model is the image's (`ZONE_SEMANTIC_SEARCH=on` in `.env` turns it on).

The rest is as in `compose.build.yaml` (`init`, `restart`, healthcheck, `create_host_path: false`, the port: localhost only until `ZONE_BIND=0.0.0.0`, `ZONE_PORT` another port on the host).

### compose.volume.yaml

The quick way on a NAS: one file to paste, with no `.env`, no wiki folder and no user ID to look up (On a NAS in `docs/manual/self-hosting.md`).
The wiki is in the named volume `zonewiki-data`, and Zonewiki runs as 1000:1000.
That works because the image has `/wiki-data` owned by 1000:1000 (`Containerfile`), and Docker and Podman give a new, empty volume the owner and mode of the image's folder it is mounted on.
The two numbers belong together: an existing volume keeps its owner.
An image from before `/wiki-data` was in it leaves the volume root's, and Zonewiki can't write it.
The image's folder is no place for a wiki by itself: a container run as 1000 with `ZONE_DATA=/wiki-data` and nothing mounted there starts, and its wiki is deleted with the container.

It is made for the network, unlike `compose.yaml`: the port is published on every interface, with `ZONE_ALLOW_REMOTE=1` and `ZONE_BIND=0.0.0.0`, so the first-run page asks for a login before anything is shown.
`ZONE_HOST_DATA` is unset: the pages have no path on the host an assistant could open.
What it costs: the files can't be edited or backed up as files, so a backup is an export, and `down -v` deletes the wiki.
`run.sh` doesn't know this file.

### run.sh

The entry point, driving `<engine> compose` (podman if installed, else docker; a compose provider must be installed) for up/down/logs/update and the settings file's commands (its commands: Commands, below).
Where it is decides which Zonewiki it runs:

| Beside it | Compose file | `up` |
|-----------|--------------|------|
| A `Containerfile` (a checkout) | `compose.build.yaml` | Builds the image from the checkout, then starts it (`compose up -d --build`) |
| `compose.yaml` alone (downloaded with it) | `compose.yaml` | Starts the prebuilt image, pulled if it isn't there yet (`compose up -d`) |

Neither, it says it needs `compose.yaml` beside it.
When compose fails with Podman and a provider other than podman-compose, and Podman's socket doesn't answer, `run.sh` adds the way out below compose's own message (start `podman.socket`, or install podman-compose and set `PODMAN_COMPOSE_PROVIDER=podman-compose`, as Podman prefers docker-compose where both are there) and ends with compose's exit code; it looks only after a failure, for 5 seconds a call at most where there is a `timeout`, and not where `DOCKER_HOST` is set or Podman runs in a machine (macOS).
Without a checkout, the commands for working on Zonewiki (`build`, `test`, `e2e`, `bench`, `retrieval`, `binaries`, `leaks`, `screenshots`, `eval`) say they need one, and do nothing.

It works out and exports what compose interpolates:

| Variable | From |
|----------|------|
| `ZONE_DATA` | `.env`, with `~` expanded (default `~/zonewiki`) |
| `ZONE_BIND` | `ZONE_ALLOW_REMOTE`: `0.0.0.0`; else `.env`'s `ZONE_BIND`; else `127.0.0.1` |
| `ZONE_BUILD` | git, in a checkout (see Version) |
| `TZ` | `.env`'s, else the host's from `/etc/timezone` or the `/etc/localtime` link, else UTC |
| `ZONE_UID`/`ZONE_GID` | `.env`'s, else `id -u`/`id -g`; 0 with rootless docker (unless `.env` names them) |

- A variable it exports wins over `.env`'s in compose's interpolation, so it reads `ZONE_BIND` and `ZONE_UID`/`ZONE_GID` from `.env` itself: what compose without `run.sh` takes from there holds with it too (a NAS whose wiki folder belongs to another user than who runs `run.sh`).

- `TZ` makes "today" on the server (due count, tasks dates, note names, a page's "Changed …") the user's day.
- With rootless podman it adds `compose.podman.yaml` (`userns_mode: keep-id`: the host user keeps its UID inside, so Zonewiki runs as you and the wiki's files stay yours); beside `compose.yaml` that file has to be there too, or it says so.
- With rootless docker, which has no keep-id, `ZONE_UID`/`ZONE_GID` are 0 (the container's root is the host user there; another UID would be a subordinate one).

`up` refuses a missing wiki folder or `.env`, then starts Zonewiki as the table says; `update` first pulls the newest code (`git pull`, in a checkout) or image (`compose pull`), then does the same.
It says where Zonewiki runs only once it does (`wait_up`):
compose is content with a container that exits at once and is started again (`restart: unless-stopped`), so `up` waits for the line Zonewiki prints when it listens, in the container's log since this start;
a container compose left running as it was counts as up.
One that stops running (a folder Zonewiki won't make a wiki, a wiki a newer Zonewiki wrote), or doesn't listen within a minute, fails the start, with the end of its log, how to follow it (`./run.sh logs`) and how to stop the retries (`./run.sh down`).
`test`/`e2e` use the engine directly (no `.env` needed), in the tools image.

Platforms: Linux is the only tested one; it is meant to work also on macOS and, on Windows, in WSL2 (Docker Desktop and Podman run on it there).
It sticks to bash 3.2 (macOS's stock bash: no `${x,,}`, no `declare -A`, no `mapfile`) and to options BSD tools share with GNU ones.
`.gitattributes` keeps `*.sh` and `.githooks/*` at LF line endings, so a Windows checkout with `core.autocrlf` doesn't break them.
Without the container, Zonewiki itself should run on any OS Go builds for, with git (From source, below), though only Linux is tested.

### .env.example

The template for `.env` (`cp .env.example .env`): every setting with a comment, optional ones commented out, no real values.
`tests/test_env_example.py` keeps it in step with the code: every `ZONE_*` name the source, `run.sh`, `compose.build.yaml` or `compose.yaml` reads is in it, and nothing else is (a typo in `.env` is silently ignored).

### .env

The deployment's settings, read by `run.sh`, compose and Zonewiki at start; gitignored.
Zonewiki itself reads no `.env` file, only its environment: `run.sh` and compose pass the file's settings on, and a binary run by hand (downloaded or built) takes them as environment variables (`ZONE_DATA=~/notes ./zonewiki`; Where settings live in `docs/manual/self-hosting.md` shows a start script for several).

| Setting | What it sets |
|---------|--------------|
| `ZONE_DATA` | The wiki's folder (default `~/zonewiki`; Data directory, below) |
| `ZONE_INIT` | `1`: make a folder that holds files a wiki, as `--init` does (A new wiki, below) |
| `ZONE_ALLOW_REMOTE` | Network access (Network access, below) |
| `TZ` | The timezone |
| `ZONE_SEMANTIC_SEARCH` | Semantic search at build time |
| `ZONE_PUBLIC` | `view` or `edit`: the wiki is shown, or open to edits, without signing in |
| `ZONE_SIGNUP`, `ZONE_SMTP_*`, `ZONE_MAIL_FROM` | Sign-up and the mail server (Mail, below) |
| `ZONE_MAIL_SPOOL` | `1`: no mail server; each mail is a file in the wiki, which the host sends (The mail folder, below) |
| `ZONE_BIND`, `ZONE_UID`/`ZONE_GID` | For compose without `run.sh`; with it, they win over what it works out (run.sh, above) |
| `ZONE_PORT` | The host's port, for compose (default 5080) |
| `ZONE_SYNC` | `off`: writes aren't synced to disk; faster, but a power cut can lose saves and damage the repository (Which writes are synced, below) |
| `ZONE_STORE` | Only in a build with the tag `sqlitestore`: `sqlite` keeps the wiki in a SQLite database, `git` (the default) as files in git (The SQLite store, below). A build without the tag ignores it |

`ZONE_PUBLIC` is described in Public wikis in `docs/spec/security.md`.
With rootless podman, keep-id (`compose.podman.yaml`) runs Zonewiki as the host user, so files written to the mounted wiki directory are the host user's.

### .zone/config

The wiki's own settings and its users
(an old `password`, `mcp-token` and `mcp-read-token` (known; the tokens read into nothing), `hosts`, `base-url`, `git-remote`, `noshare`, `locale`, `date-format`, `timezone`, `query-log`, `semantic-min-score`, `trusted-proxies`, `upload-max`, `storage-max`, `external-content`, `notice`, `imprint`, `privacy`, `no-login` (ignored), `mcp-oauth`, `oauth-log`, `clone`, `signup-domains`, `signup-role`, `signup-approval`, `require-email`),
in the wiki,
kept out of git (it holds the users: back it up with the data folder),
reloaded when it changes,
edited by hand or with `./run.sh user …`/`./run.sh group …`/`./run.sh config …` (The settings file in `docs/spec/users.md`).

## Commands

| Command | What it does |
|---------|--------------|
| `./run.sh` | Start Zonewiki (default: "up") |
| `./run.sh up [--init]` | Start in detached mode: in a checkout built first (`compose up -d --build`), beside `compose.yaml` the prebuilt image (`compose up -d`); `--init` sets `ZONE_INIT=1` for this start (the compose files pass it on, else `.env`'s), so a folder that holds files becomes a wiki (A new wiki, below) |
| `./run.sh down` | Stop and remove the container (`compose down`) |
| `./run.sh logs` | Follow the container's logs |
| `./run.sh update [--init]` | Pull the newest code (`git pull`) or prebuilt image (`compose pull`), then `up` |
| `./run.sh user …` | The users in the wiki's settings file (`zonewiki user`) |
| `./run.sh group …` | Groups made of groups and a group's owners (`zonewiki group`) |
| `./run.sh config …` | The wiki's settings file (`zonewiki config`) |
| `./run.sh space …` | The spaces' member lists and titles (`zonewiki space`) |
| `./run.sh export > FILE` | The whole wiki in one file, to move it to another Zonewiki (`zonewiki export`; Moving a wiki, below) |
| `./run.sh import < FILE` | The wiki from such a file, into an empty wiki folder (`zonewiki import`; its options before the `<`) |
| `./run.sh build` | Checkout only: build the container image only (`compose build`) |
| `./run.sh test` | gofmt, go vet, then go test -race and the unit/API tests (at the same time on 8 threads or more, outside CI), in the tools image; in CI without the guards (Guards in `docs/spec/testing.md`) |
| `./run.sh e2e` | The browser tests and the tasks-core.js (Node) tests, in the tools image |
| `./run.sh flaky [N]` | Chosen browser tests N times each on a busy machine, to find one that fails now and then (A test that fails now and then in `docs/spec/testing.md`) |
| `./run.sh bench` | The tasks at a team's size against their budgets, then against a race build |
| `./run.sh retrieval` | Search on the sample wiki (`tests/retrieval`) against its floor |
| `./run.sh binaries` | The release binaries into `dist/`, in the tools image (Release binaries, below) |
| `./run.sh leaks` | Scan the git history for secrets with gitleaks, in the tools image |
| `./run.sh ask CMD…` | Run gopls, ast-grep, a quick go build or go vet in one long-running tools container; `ask-stop` stops it (Asking about the code in `docs/spec/testing.md`) |
| `./run.sh screenshots` | Redo the README's screenshots from a sample wiki, in the tools image |
| `./run.sh eval [FILE]` | Measure retrieval on your wiki, in the app image |

From `test` on, the commands need a checkout (run.sh, above).
`./run.sh --help` (`-h`, `help`) lists every command on stdout, within 80 columns, also without podman, Docker or a compose file; an unknown command or an option `up` and `update` don't know is refused in one line on stderr that points to `--help`, and nothing runs.

Each command says what it does, in lines starting with `==>` on stderr:
the image it builds and from which file (a first build, that it takes minutes; the build's own output only when it fails),
where it runs (the tools image, the app's, compose),
its steps (`test`: gofmt and go vet, go test, pytest; `binaries`: each file as it is built),
and where what it makes lands (`binaries`: the `dist/` folder by its full path; `screenshots`: `docs/screenshots/`).
`build` and `up` say that the binary is compiled inside the image, not into the checkout, and `build` points to `binaries` for files.

- **One test run at a time on a machine:** `test`, `api`, `e2e`, `flaky`, `bench`, `owncoverage` and `retrieval` take a lock in the clone's git folder (`.git/zone-tests.lock`, `flock`; `test_lock` in `run.sh`), which every worktree of the clone shares, so sessions in different worktrees or sandboxes that don't see each other's containers queue instead of running out of memory together (two full runs at once ran a 64 GB machine out of it, 2026-12-14).
  A second run says whose run it waits for (the command, its folder and since when, from the lock file) and says so again each minute.
  The container holds the lock too (its conmon has the descriptor), so it goes only when the run and its container have ended, also when `run.sh` is killed while its tests go on (a tool's timeout).
  Not in CI (its runs are queued: One run at a time, below), and not with `ZONE_NO_TEST_LOCK=1`.
  `quick` takes none: it checks a few packages or test files while building, and waiting minutes behind a full run would undo what it is for.
  Where it can't be taken (no `flock`, as on macOS; git can't name the clone's folder; the file can't be opened; `flock` fails) the run goes on without it and says why; a lock file another user made is locked through a descriptor for reading.
  Clones of their own don't share it.
- `test`: extra args go to pytest; a tests/… path replaces the default whole suite but the browser tests.
- `e2e`: extra args go to pytest.
- `bench`: `tests/bench_tasks.py`, then once more against a server built with the race detector;
  `ZONE_BENCH_SLACK=3` allows three times the time budgets (The bench in `docs/spec/testing.md`).
- `retrieval`: by keywords and by meaning, in the app's image with the model.
- `binaries`: Linux and macOS, amd64 and arm64, with `SHA256SUMS`, `LICENSE` and `THIRD_PARTY_LICENSES`; CI's release job runs it on a `v*` tag.
- `leaks`: extra args go to `gitleaks git`; a leak exits with 3.
- `ask`: the command runs as given, in the folder it is called from, which is in the checkout; the first ask starts the container and the next reuse it.
- `screenshots`: `docs/screenshots/*.png`, compressed with pngquant (the README shows phone.png at 640px).
- `eval`: see Measuring retrieval in `docs/spec/search.md`; with semantic search as `ZONE_SEMANTIC_SEARCH` says.
- `user`: `user add|passwd|token|role|email|group|disable|enable|shared|invite|reset|remove NAME`, `user list`, in a one-off container (compose run; see `docs/spec/users.md`); in a checkout the image is built first, quietly.
- `group`: `group includes NAME [+G] [-G]`, `group owners NAME [+U] [-U]`, `group list`.
- `config`: `config check|set|unset`: check it, set or unset a key (a password and an MCP token are a user's: `user passwd`, `user token`).
- `space`: `space list [--member U]`, `space add NAME +ENTRY…`, `space members NAME [+E] [-W]`, `space title NAME TEXT`: the spaces' member lists and titles (`.zone/spaces/<name>`; `zonewiki space` in `docs/spec/users.md`). `space adopt` needs its source mounted, so in a container it is run by compose itself (Adopting a repository, below).

Zonewiki is available at **http://localhost:5080** after `./run.sh up` (the port `ZONE_PORT` says, if set).
To update: `./run.sh update`.
To point Zonewiki at an existing folder of Markdown notes, set `ZONE_DATA` to it: Zonewiki makes it a git repository (if it isn't one) and adds a home page.

## Without run.sh

`run.sh` fills in what the compose files can't work out themselves: the commit the image is built from, the timezone, the user ID and the address from `ZONE_ALLOW_REMOTE`.
Without it, `docker compose up -d` runs the prebuilt image (`compose.yaml`; With the prebuilt image, below), and in a checkout `docker compose -f compose.build.yaml up -d --build` builds it (a bare `docker compose up` there runs the prebuilt image too, not the checkout's code).
For either, set in `.env`:

- `ZONE_DATA` as an absolute path (no `~`);
- `ZONE_BIND=0.0.0.0` together with `ZONE_ALLOW_REMOTE=1`, for network access;
- `ZONE_UID` and `ZONE_GID` (`id -u`, `id -g`): `compose.yaml` requires them, `compose.build.yaml` takes 1000 without;
- `TZ`, or the container runs on UTC.

With rootless Podman, add the file that keeps your user ID inside the container: `podman compose -f compose.yaml -f compose.podman.yaml up -d` (or after `compose.build.yaml`).

## From source

With Go 1.27 or newer and git:

```bash
(cd go && go build -o zonewiki .)
go/zonewiki                          # the wiki in ~/zonewiki; ZONE_DATA=/path/to/wiki go/zonewiki for another
```

A checkout named `zonewiki` in the home folder (what `git clone` there makes) is `~/zonewiki`, the default wiki: Zonewiki refuses it (A new wiki, below), so clone under another name or set `ZONE_DATA`.
In Windows PowerShell: `cd go; go build -o zonewiki.exe .; cd ..`, then `$env:ZONE_DATA="$HOME\zonewiki"; go\zonewiki.exe`.
For semantic search at full speed, build with Go's vector arithmetic, `(cd go && GOEXPERIMENT=simd go build -o zonewiki .)` (an experiment of Go 1.27, which the images and the release binaries are built with); a plain build embeds many times slower (Running the model in `docs/spec/search.md`).
It needs Go 1.27 itself: an older `go` that fetches 1.27 for the plain build (`GOTOOLCHAIN=auto`) fails on the unknown experiment before it switches (seen with 1.24).
At the repository's root, `go build` builds the package of Zonewiki's built-in files instead, and writes an archive named `zonewiki` that doesn't run.
It listens on localhost only: a port alone in `--addr` (`:5080`, the default; `:5081`) is `127.0.0.1`'s unless `ZONE_ALLOW_REMOTE` is set, which opens it on every interface (`ListenAddr` in `go/internal/web/server.go`).
An address with a host is taken as written (`--addr 0.0.0.0:5080`), and asks for a login first, as `ZONE_ALLOW_REMOTE` does (First run in `docs/spec/security.md`).
A port another program has stops Zonewiki with what to do (`portTaken` in `go/internal/web/server.go`): the default is not 5000, which a Mac's AirPlay Receiver and a Synology's DSM use, but another program may have 5080 too, most often a Zonewiki started before: `--addr :5081`.
The message asks whether a Zonewiki runs already, and names AirPlay Receiver only for port 5000.
`zonewiki --help` lists the flags, the commands (`user`, `group`, `config`, `eval`, `health`, `manual`, `licenses`; each takes `--help` too) and the environment.
A word left after the flags is refused with exit 2 and nothing starts (`noCommand` in `go/main.go`): a typo, `upgrade` (0.8's), or a command written after a flag.
`zonewiki version` (or `--version`) prints the version and the build, as the start-up line does (`Zonewiki 0.5.0 (c28ec9e 2026-09-26 19:22 UTC)`), without a wiki.

### What the binary holds

The binary carries Zonewiki's own files, so it is all a machine needs besides git:
the browser code (`public/`), the docs Help and `zone_help` show (`README.md`, `docs/manual/*.md`, `docs/spec/*.md`, `docs/screenshots/*.png`)
and the licenses (`LICENSE`, `THIRD_PARTY_LICENSES`; the vendored libraries' are in `public/vendor/`).
`zonewiki licenses` prints every license file it holds, each under its path, so a binary passed on alone still carries them.

A folder on disk wins over the copy built in, so a checkout serves its files as they are edited, without a rebuild (`go/internal/shared/files.go`):

| Files | From the first of |
|-------|-------------------|
| The browser code | `--public FOLDER`; `public/` beside the binary, or in the checkout it was built in (`go/zonewiki` → `public/`); the binary's copy |
| The docs | `--docs FOLDER` (a folder without them: none, and Help says so); the folder the browser code's folder is in, when `docs/spec/` is there; the binary's copy |

A `public/` found from the binary counts only when it holds Zonewiki's entry module, `zonewiki.js`:
on a Mac's case-insensitive disk, `../public` of a binary in `~/Downloads` is `~/Public`, which Zonewiki would otherwise serve.
And only when the folder and that file are whoever runs Zonewiki's, or root's, and no one else may write to them (`OwnFolder`):
the browser runs what is in it as Zonewiki's own code, so a binary started in a shared place (`/tmp`) doesn't take a `public/` another user put beside it.
A folder passed over is named in the log, and the binary's copy is served; `--public` takes any folder.

Both are served alike (`go/internal/web/static.go`): a file's type by its extension, `Last-Modified` (for the binary's copies, which have no time of their own, the time of the binary's file),
`/public/vendor/` scripts and styles gzipped,
a folder or a missing file a 404,
and a name with `..`, an empty part or a NUL refused before it is looked up.

### How the browser keeps its code

A browser must never run old browser code after an update, or after going back to an older image, and shouldn't ask again for it between updates.
So the binary's copy of `public/` goes under its stamp, `/public/<stamp>/<file>`: 12 hex digits of a SHA-256 of its files' names and bytes, `vendor/` too, worked out once, when it is first needed (`PublicStamp` in `go/internal/shared/files.go`).
Every page names its files there (`templates/layout.html`, the template function `public`), and what they load in turn is named relative to them (ES module imports, `new URL(…, import.meta.url)` in `js/figures.js` and `js/completion.js`, `url()` in `style.css`, the icons in `manifest.json`), so it carries the stamp too.
An update or a rollback that changes any file changes the stamp, and with it every URL; the build string isn't used, since it can be `unknown` and doesn't tell a rollback's files apart.

| Asked for | `Cache-Control` |
|-----------|-----------------|
| `/public/<today's stamp>/<file>`, from the binary's copy | `public, max-age=31536000, immutable`: kept a year, never asked for again |
| `/public/<another stamp>/<file>` (a page opened before an update) | `no-cache`: today's file, asked for again each time, so an old URL is never kept for good with new bytes |
| `/public/<file>`, no stamp (an old open page, anything from outside) | `no-cache` |
| Anything from a folder (`--public`, a checkout), which changes as it is edited; its pages name `/public/<file>` | `no-cache` |
| A missing file (404), one that can't be read (500) | none, nor an `ETag`: not kept |

The binary's answers carry the stamp as their `ETag` (a gzipped one `<stamp>-gzip`, as its bytes are others), so a browser asking again after an update or a rollback (`If-None-Match`) gets the file whatever the times say; a folder's are asked again by `Last-Modified`.
`servePublic` in `go/internal/web/static.go`.

The files are built in by `go:embed` in `zonefiles.go` at the repository's root, package `zonefiles`:
`go:embed` reaches only files below its package's folder, and the server's module is `go/`.
The root is a module of its own (`go.mod` there, `module zonefiles`), which `go/go.mod` requires and takes from `../` (`replace zonefiles => ../`),
so `go build` in `go/` from a fresh clone builds it in, with no step before it.

## Release binaries

Each `v*` tag's GitHub release carries Zonewiki as one file per platform, for a desktop or a server without Docker:

| File | For |
|------|-----|
| `zonewiki-linux-amd64` | Linux on a PC or server (x86-64) |
| `zonewiki-linux-arm64` | Linux on ARM (64-bit: a Raspberry Pi 4 or 5, an ARM server) |
| `zonewiki-macos-arm64` | A Mac with Apple silicon |
| `zonewiki-macos-amd64` | A Mac with an Intel processor |
| `SHA256SUMS` | The files' SHA-256 sums (`sha256sum -c SHA256SUMS --ignore-missing`; on a Mac `shasum -a 256 -c`) |
| `LICENSE`, `THIRD_PARTY_LICENSES` | Zonewiki's license and the notices of what the binaries hold |

How to use one is in the manual (With the binary in `docs/manual/self-hosting.md`): download, `chmod +x`, run, open `http://localhost:5080`.

A tag is the version the binary says: `v0.5.0` for `const Version = "0.5.0"` in `go/internal/store/config.go` (so the tagged commit is the one without `-dev`).
CI's test job fails a `v*` tag that isn't (`scripts/check-release-tag.sh`, which `./run.sh test` runs for the tag in `GITHUB_REF`), and with it nothing of the tag is released: the image, the binaries and Forgejo's push to GitHub wait for the checks.
A release's notes are its tag's message: the tag is annotated (`git tag -a`), and the release job makes the GitHub release with them (`gh release create --notes-from-tag`), since there are no pull requests to generate notes from.
The release job fetches the tag as GitHub has it first, since `actions/checkout` leaves a lightweight tag of its own, and `gh` would then take the release commit's message as the notes (0.7.0's release had only "Release Zonewiki 0.7.0" until its notes were set by hand).
GitHub reads a bare `@word` in a release's notes as a mention of the account of that name, notifies it and lists it among the release's contributors, so the test job refuses a `v*` tag that isn't annotated or whose message mentions anyone outside code (`scripts/check-tag-message.sh`, which also checks a tag before it is pushed: `scripts/check-tag-message.sh v0.7.0`).

### What a release binary is

- Zonewiki's server with its own files built in (What the binary holds, above): the browser code, Help's docs, the licenses (`zonewiki licenses`).
- Built without cgo (`CGO_ENABLED=0`), so statically linked on Linux, and with Go's `simd` experiment (the tools image's `GOEXPERIMENT=simd`).
  Semantic search works in it as in the image (`ZONE_SEMANTIC_SEARCH=on`): the binary runs the model itself and downloads its files (0.32 GB, checked against their hashes) to `~/.cache/zonewiki/` when first used.
- 24 to 26 MB each (`-trimpath -ldflags="-s -w"`); the build string is the tagged commit and its date, from `go build`'s own record of the checkout (`sourceBuild`, Version below).
- It needs git at run time, for the wiki's history: Zonewiki looks for it on `PATH` at start (`exec.LookPath`) and without it runs with no history, versions or undo.
- Started with nothing set, the wiki is `~/zonewiki`, made at the first start (Data directory, below), and it listens on port 5080 of localhost only (`127.0.0.1:5080`), printing where to open it.
  There too it shows only its first-run page until its first user is set (First run in `docs/spec/security.md`).
- It isn't signed or notarized: macOS keeps a downloaded one from starting until the quarantine mark is taken off (`xattr -d com.apple.quarantine zonewiki`).
  The arm64 Mac binary carries the ad-hoc signature Go's linker gives every darwin/arm64 binary, which Apple silicon requires to run code at all.
- No Windows binary: Zonewiki isn't built or tested for Windows, where a file's path and name follow other rules (which the permissions rest on) and no runner of Zonewiki's CI could check them.
  On Windows it runs in WSL2: the Linux binary there, or the container (Docker Desktop, Podman).

### How CI builds them

`./run.sh binaries` builds the four in the tools image, with its Go (pinned and checked against its checksum, the same as the `Containerfile`'s: `tests/test_image.py`),
`GOOS`/`GOARCH` set for each (Go cross-compiles without cgo), into `dist/` (gitignored), checks that each links no module but goldmark, x/text and x/sys (`scripts/released-modules.sh`, from `go version -m`: the SQLite store's driver, which `go.mod` names, is for a build with the tag `sqlitestore` alone), then copies `LICENSE` and `THIRD_PARTY_LICENSES` beside them and writes `SHA256SUMS` for all six.
It passes git `safe.directory`, so the build string comes from the checkout even when the repo's owner isn't the container's user.
Run in a git worktree, the container can't reach the repository's own `.git`, and the build string is `unknown`.

GitHub's **release** job (CI (GitHub Actions), below) runs on a `v*` tag once the checks pass:
it runs `./run.sh binaries`, makes the tag's release when it has none (`gh release create --verify-tag`, titled `Zonewiki <version>`, with the tag's message as its notes)
and attaches `dist/*` to it (`gh release upload --clobber`, so a run again replaces them),
with `gh`, which GitHub's runners have, and the workflow's token (`contents: write`): no action of a third party, no secret.
A release already made for the tag (by hand, with notes of its own) is kept, and gets the files.
Forgejo's workflow builds no binaries.

## With the prebuilt image

Any machine with Docker and Compose (your own computer, a server, a NAS, a Raspberry Pi) can run Zonewiki from the prebuilt image, without the repo, git or a build:
`run.sh`, `compose.yaml` (and for rootless Podman `compose.podman.yaml`) and a `.env` with `ZONE_DATA` in one folder, then `./run.sh up`.
`run.sh` fills in the rest, as in a checkout (run.sh, above), and gives the same commands (`./run.sh user add alice`, `./run.sh config set hosts …`, `./run.sh update`).
Without `run.sh`, `docker compose up -d` in that folder, with the `.env` below.
The image is `ghcr.io/zonewiki/zonewiki`, for amd64 and arm64 (Docker picks the right one):
`latest` follows `main`, a version tag (`1.2.0`, `1.2`) stays put, a short commit hash names one build.
To update: `./run.sh update` (without it, `docker compose pull`, then `up -d` again).
The wiki is untouched by an update; it lives in the folder `ZONE_DATA` names.

`.env` needs (`.env.example` has them all):

- `ZONE_DATA`: the wiki folder; it must exist (create it first, empty or with Markdown files in it).
  Without `run.sh`, as an absolute path.
- Without `run.sh`, or for another owner than who runs it: `ZONE_UID`, `ZONE_GID`, the owner of that folder (`id -u` and `id -g` as that user, or `ls -nd <folder>`).
  Zonewiki runs as that user and writes the wiki as it.
- Without `run.sh` (which takes the host's): `TZ`, e.g. `Europe/Vienna`, so "today" is your day (else UTC).
- For other devices (a NAS, a server): `ZONE_ALLOW_REMOTE=1` with `run.sh`, or `ZONE_BIND=0.0.0.0`, which publishes the port on every interface instead of localhost.
- Optional: `ZONE_PORT` (the host's port, default 5080), `ZONE_SEMANTIC_SEARCH=on` (semantic search: the model is in the image; plan on roughly 1 GB more RAM).

The wiki's own settings go in its settings file (`.zone/config`, `docs/spec/users.md`), through the container, in the folder of `compose.yaml` and `.env` (no repo needed):

```bash
./run.sh config set hosts nas.local, 192.168.1.20, wiki.example.org
./run.sh user add alice     # the first user names the wiki
# without run.sh: docker compose run --rm zonewiki /app/zonewiki config set hosts …
```

The login needs no command: opened in a browser, a wiki not named yet asks for its first user
(First run in `docs/spec/security.md`), and shows nothing before.
The commands above set it just as well.

`hosts` are the names and addresses you open Zonewiki by (The Host check in `docs/spec/security.md`);
without them only localhost gets in, and a browser opening Zonewiki by another name gets a 400 that says to add it (the log names it too).
`ZONE_ALLOW_REMOTE=1` in `.env` instead lets in any IP address (`http://192.168.1.20:5080`) with nothing to set up, while `hosts` is empty; a name (`nas.local`) still goes in `hosts`, and then the IP address does too.
Until its first user is set Zonewiki shows only its first-run page (an old `no-login = yes` is ignored);
`user token NAME` makes a token for AI clients.

Zonewiki is then at `http://localhost:5080`, or on the network at `http://<nas>:<ZONE_PORT>`.
Over the internet, put HTTPS in front (a reverse proxy, below); the session cookie is `Secure` and named `__Host-session` when the proxy sends `X-Forwarded-Proto: https`.
That header is needed: without it Zonewiki sees the request as plain http, and the cookie is `session` without `Secure`, which a page on http:// of the host or a sibling subdomain can plant (The session cookie in `docs/spec/security.md`).

On a NAS, from its container app and without `run.sh`: On a NAS in `docs/manual/self-hosting.md`, with a Synology's own steps.

### Behind a NAS's reverse proxy

The NAS's own proxy (DSM's, under Login Portal) reaches the container through Docker's network, so Zonewiki sees it as the network's gateway (`172.17.0.1` or another in `172.16.0.0/12`).
Zonewiki's log names it on the first proxied request ("requests from … carry X-Forwarded-For"),
and `config set trusted-proxies <that address>` lets Zonewiki tell the proxy's clients apart when it throttles wrong passwords (without it they count as one).

## CI (Forgejo Actions)

`.forgejo/workflows/ci.yml` runs on a push to `main` or a `v*` tag, on every pull request and when started by hand (`workflow_dispatch`);
runs go one at a time in the order they came, whatever their branch or tag, and none is cancelled (`concurrency: ci`, One run at a time, below).
Its **checks** are a job per `run.sh` command, as on your machine, all in the tools image (`Containerfile.tools`),
so CI keeps no package lists or test commands of its own.
A tag's run takes the checks' result from main's run on the same commit, where that passed them all (A tag after main's run, below).

### One run at a time

The jobs run their tests on the runner host's engine (Forgejo's runner, below), so two runs at once share its CPUs:
main and a tag pushed together took three times as long, and failed the browser tests where they wait and the bench at its budgets.
So the workflow has one concurrency group for the repository (`group: ci`, `cancel-in-progress: false`):
Forgejo queues every run of the group and starts them in the order they came, a tag's run after main's, and cancels none.
A push made while a run goes waits for it; the jobs of one run still go side by side.
Forgejo knows a group for a workflow only (one on a job is read and ignored), and without `cancel-in-progress: false` it would cancel, not queue.

A run cancelled by hand leaves its tests running: the runner removes the job's container, not the one `run.sh` started beside it on the host's engine.
So `run.sh` marks the container of a CI run with its run (the label `zonewiki-ci-run`, `<owner>/<repo>#<run id>`),
and each job first removes the containers another run of the repository left (`in_image`).
That is safe because runs don't overlap; with the queue turned off on the server (`CONCURRENCY_GROUP_QUEUE_ENABLED = false`) a run would remove its neighbour's.

### A tag after main's run

A release pushes main and its `v*` tag together, on one commit, and the tag's run comes after main's.
Its checks would only repeat main's, so each check's job (`scripts/ci-check.sh`) first asks Forgejo for main's result (`scripts/main-checked.mjs`),
and leaves `./run.sh <check>` out when a run has all of this:

- it is a run of `ci.yml` for a push to `main` (the pushed ref, `refs/heads/main`), on exactly the commit checked out;
- it has ended, passed or failed (the bench may fail after the checks passed), not cancelled;
- every check in the workflow's `matrix` has one job in it, and that job was successful. The list is read from `ci.yml` itself, so a new check counts at once.

The job is then successful, its log names the run it relied on, and the jobs after the checks run as ever: retrieval, the image, the bench and the push to GitHub.
The tag itself is still checked, as main's run couldn't: its version and its message (`scripts/check-release-tag.sh`).

On any doubt the check runs: no answer, an error, an answer that can't be read or lists only some of the runs, a check that is missing, skipped, cancelled or still running.
A push to main, a pull request and a run started by hand never ask.
The script and not an `if:` on the step decides, so nothing Forgejo reads differently in an expression can leave a check out.

It asks with the run's own token (`github.token`), which may read the runs of its own repository, at the address the runner uses (`GITHUB_SERVER_URL`); there is nothing to set up.
Over https the server's certificate is always checked, whatever `NODE_TLS_REJECT_UNAUTHORIZED` says: a wrong one gets no token, and the check runs.
A redirect isn't followed; the check runs then too.
GitHub's workflow has none of this: its tag's run does every check.
Tests: `tests/test_ci_check.py`.

### Forgejo's jobs

| Job | Runs | When |
|-----|------|------|
| **test** | gofmt, go vet, go test, the unit/API tests (`./run.sh test`), without the guards that read the source (Guards in `docs/spec/testing.md`) | Every run but a pull request from another repository (Forgejo's runner, below); a tag's takes main's result where it can (A tag after main's run, above) |
| **e2e** | The browser and Node tasks-core tests (`./run.sh e2e`) | The same |
| **leaks** | gitleaks over every commit (`./run.sh leaks`) | The same |
| **bench** | `./run.sh bench` with `ZONE_BENCH_SLACK=3` | After the checks, retrieval and the image (whatever those two end in) |
| **retrieval** | `./run.sh retrieval` | After the checks |
| **image** | Builds the `Containerfile` and pushes it to the Forgejo registry | Not a pull request's run, once the three checks pass |
| **github** | Pushes main's commit or the tag to another repository, as it is (Publishing to GitHub, below) | A push, with `PUBLISH_REPO` set, once the three checks pass |

Only **leaks** and **github** fetch the full history; the others check out the last commit.

**bench** (The bench in `docs/spec/testing.md`): the image job doesn't wait for it, so a slow runner fails a job that is looked at and holds up no image.
It waits for the checks because the jobs share the host's engine:
beside test's worker per CPU and e2e's browsers, the bench's clients at once measured the CPU they waited for
(a page beside thirty searches seven times slower than alone, where the slack allows three).
It waits for retrieval and the image as well, for the same reason (beside them the reads beside writes did a third less), and runs once the checks have passed, whether those two passed, failed or were skipped.
GitHub's workflow has no bench: what reaches GitHub has passed Forgejo's run (a fork's pull request runs no bench anywhere),
and GitHub's shared runners would measure their neighbours more than Zonewiki, a red mark on the public main that says nothing.

**retrieval** measures search's quality on the sample wiki against its floor (Measuring retrieval in `docs/spec/search.md`).
It builds the app's image with the model, under a tag of its own (`zonewiki-retrieval`), from the engine's cache unless the code or the model changed.

**image** runs on a push to `main` or a `v*` tag, or a run started by hand.
It builds the `Containerfile` with `ZONE_SEMANTIC_SEARCH=on` and the `ZONE_BUILD` string `run.sh` would compute,
and pushes it as `<REGISTRY>/<owner>/<repo>:<short-sha>` (the repository's name, lowercase),
plus `:latest` (main) or `:<version>` (tag `v1.2.3` → `1.2.3`).
The repo variable `REGISTRY` is Forgejo's public host, e.g. `git.example.org`: the host's engine pushes, and the runner's server URL is the internal `http://web:3000`.
Without the variable the image job is skipped, so forks just test.

### run.sh in CI

`run.sh` builds each image quietly (the build's output, which podman's `-q` doesn't hide for `RUN` steps, goes to a log shown only when the build fails;
a first build, with no image of that tag yet, prints one line saying so)
and runs it by ID, so parallel jobs on one engine can't swap a shared tag.
With `ZONE_COPY_REPO=1` (set by CI) it copies the repo into the container (`create`, `cp`, `start -a`, then `rm -f -v` with its anonymous volumes; a cancelled run's container goes on and is removed by the next run: One run at a time, above) instead of bind-mounting it,
since the checkout lives in the job container while the engine is the host's;
nothing the command writes comes back.

### Forgejo's runner

All jobs run in the official `docker:cli` image (plus `nodejs`, `git`, `bash` from apk)
and build against the host engine (the checks through `run.sh`, the image job with plain `docker build -f Containerfile`/`docker push`),
so layers are cached between runs.
They reach it through the socket mounted into job containers:

- runner label `docker`, runner config `container.docker_host: automount`;
- so a job runs with root on the host: the engine's socket lets it start any container, with the host's disk mounted.
  A pull request from another repository (a fork) runs nothing there (the checks' `if:`, on `github.event.pull_request.head.repo.full_name`; bench and retrieval need the checks, the image runs for no pull request), since its code would take the runner, the layer cache the image is built from, and the registry token of the next image job;
  a fork can change that `if:` in its pull request, so what holds then is Forgejo's approval of a fork's run (CI runs no stranger's code with the host's engine in `docs/spec/security.md`);
  its checks run on GitHub (CI (GitHub Actions), below), or by hand after a look, or once it is pushed as a branch of this repository;
- the host's engine trusts the internal certificate via `/etc/docker/certs.d/<REGISTRY>/ca.crt`, which the runner also mounts read-only into job containers via `container.options`;
- checkout goes over the runner's internal `http://web:3000`, so no job needs a `ca-certificates` package.

Repo settings:

| Setting | Kind | What |
|---------|------|------|
| `REGISTRY` | Variable | The registry host; required for the image |
| `REGISTRY_TOKEN` | Secret | A token with package write scope |
| `REGISTRY_USER` | Variable, optional | Default: the repo owner |
| `PUBLISH_REPO` | Variable | `owner/name` of the repository to publish to (GitHub); without it the **github** job is skipped |
| `PUBLISH_KEY` | Secret | A private ssh key that may push there (a deploy key with write access); without it the job publishes nothing |
| `PUBLISH_CHECK` | Secret, optional | A shell script that refuses a push by failing (Publishing to GitHub, below) |

### Publishing to GitHub

Forgejo is where the work happens; the **github** job makes a copy elsewhere (GitHub) only when the checks have passed, and nothing is pushed by hand.
It pushes what Forgejo has, as it is: main's commit (`<sha>:refs/heads/main`) or the `v*` tag, never forced, so every commit there has the hash it has here.
A commit made later is a fast-forward on both sides, and the hashes stay the same.
GitHub's own workflow (CI (GitHub Actions), below) then runs there as for any push, and on a tag builds the release.

To set it up once:

1. Make a key for this alone: `ssh-keygen -t ed25519 -N "" -C "forgejo to github" -f KEY`.
2. In the other repository: Settings → Deploy keys → Add deploy key, with `KEY.pub` and **Allow write access**. A deploy key reaches that one repository only.
3. In this repository: variable `PUBLISH_REPO` (`owner/name`) and secret `PUBLISH_KEY` (the private key's text); then delete the key files.
4. The other repository should be empty (no README or license made with it): the first push puts main there, and a repository with history of its own refuses it.

What the job does, in order:

1. Does nothing without `PUBLISH_KEY` (a clone without the setting just tests).
2. Takes GitHub's host key with `ssh-keyscan` and checks it against the fingerprint GitHub publishes for it (written in the workflow); another key stops the job, so the key is never offered to an impostor.
3. For main: skips a commit the other repository has, and refuses (never forces) one whose history doesn't continue the other's main.
   A tag may name a commit the other repository has already, so it is pushed all the same.
4. Runs `PUBLISH_CHECK` if there is one: a script of the operator's own that gets `BASE` (the other repository's main, empty when it has none) and `HEAD` (the commit pushed) and refuses the push by failing.
   It is a secret so that a rule that is one person's business stays out of the repository.
5. Pushes. A tag is fetched again from this repository first, since `actions/checkout` puts a lightweight tag of its own in place of an annotated one, and the release's notes are the tag's message.
   The tag may have been moved or made again while the run waited, so the job stops, and pushes nothing, unless the tag is on the commit this run checked (it names both),
   is annotated, and has a message that mentions no one (`scripts/check-tag-message.sh`, again on the tag as fetched). It pushes that very tag object, by its hash.
   main is pushed by the hash of the run's own commit, whatever main has become.

The runs of the repository go one at a time (One run at a time, above), so two don't race for main.
A pull request runs nothing of this: only a push to this repository starts the job, and secrets don't reach other repositories' pull requests.
Tests: `tests/test_image.py` (the job's shape: after the checks, a push only, never forced, the host key's fingerprint), `tests/test_ci_publish.py` (the job's step run between repositories on disk: a tag moved, made again or not annotated).

## CI (GitHub Actions)

`.github/workflows/ci.yml` runs the same **checks** (`./run.sh test`, `e2e`, `leaks`), on the same events, on GitHub's `ubuntu-26.04` runners, through `run.sh`
(with podman, which the runners have and `run.sh` prefers; the checkout is on the runner, so no `ZONE_COPY_REPO`).

### GitHub's jobs

| Job | Runs | When |
|-----|------|------|
| **test**, **e2e**, **leaks** | The checks, as on Forgejo | Every run, a tag's too |
| **image** | Builds the `Containerfile` once per architecture, pushes it by digest | Not a pull request's run, once the checks pass |
| **manifest** | Joins the two digests under the tags | After **image** |
| **release** | `./run.sh binaries`, the files attached to the tag's GitHub release (Release binaries) | A `v*` tag, once the checks pass |

GitHub publishes the image `compose.yaml` runs.
**image** builds the `Containerfile` (`ZONE_SEMANTIC_SEARCH=on`, the `ZONE_BUILD` string) once per architecture,
each natively on its own runner (`ubuntu-26.04` for amd64, `ubuntu-26.04-arm` for arm64;
no emulation, so the arm64 build is as fast as the other),
and pushes it to `ghcr.io/<owner>/zonewiki` by digest only (cached between runs in GitHub's cache, a scope per architecture).
**manifest** joins the two digests under the tags:
`latest` (main),
the short commit hash,
and on a tag `v1.2.0` also `1.2.0` and `1.2`.

It logs in with the workflow's own `GITHUB_TOKEN` (`packages: write`), so the repo needs no secrets.
The image carries `org.opencontainers.image.source`, which links the package to the repo.
A new package on ghcr.io is private: make it public once in its settings on GitHub, so a NAS pulls without logging in.

### GitHub's code scanning

`.github/workflows/codeql.yml` is a second workflow: CodeQL over the Go, the browser code, the scripts and the workflows, a job a language, on a push to main, a pull request and once a week.
What it leaves out and what it is told of Zonewiki's checks is in `.github/codeql/` (Code scanning in `docs/spec/security.md`).

## Network access

`ZONE_ALLOW_REMOTE` is the single knob for network access, with `run.sh` and for the binary run by hand.

- Unset, `run.sh` exports `ZONE_BIND=127.0.0.1`, so the container's port 5080 is only exposed on the host's loopback interface, and the host-header check rejects any `Host` header but localhost and the settings file's `hosts`.
- With `ZONE_ALLOW_REMOTE=1`, `run.sh` exports `ZONE_BIND=0.0.0.0` (LAN-accessible port binding),
  and without `hosts` the host-header check lets in any IP address too (and names in `.internal`), so the LAN reaches Zonewiki by address;
  a name it is opened by goes in `hosts`.

Both compose files map `${ZONE_BIND:-127.0.0.1}:${ZONE_PORT:-5080}:5080`; without `run.sh`, `ZONE_BIND=0.0.0.0` must be set in `.env`, alongside `ZONE_ALLOW_REMOTE=1` or `hosts`.

The binary run by hand listens on `127.0.0.1` unless `ZONE_ALLOW_REMOTE=1` (`ZONE_ALLOW_REMOTE=1 ./zonewiki`), which opens a port alone in `--addr` on every interface.
The `Host` check alone wouldn't keep the network out: a client on the LAN sends `Host: localhost`.

### A Unix socket

`zonewiki --addr unix:PATH` listens on a Unix socket at PATH and on no port:
for a reverse proxy on the same machine, when Zonewiki runs from the binary or in a container with the socket's folder mounted and no network of its own.
Caddy reaches it with `reverse_proxy unix//run/zone/zone.sock`, nginx with `proxy_pass http://unix:/run/zone/zone.sock:;`.
nginx sends neither the scheme nor the client by itself: add `proxy_set_header Host $host;`, `proxy_set_header X-Forwarded-Proto $scheme;` and `proxy_set_header X-Forwarded-For $remote_addr;`, or the session cookie is neither `Secure` nor `__Host-session` (`docs/spec/security.md`).

Who may connect is who may reach the path: the socket itself is open to every local user (mode 0666, as a port on localhost is), so the folder it is in decides, and the proxy's user must be able to enter that folder.
Zonewiki replaces a socket file that a Zonewiki that was killed left behind;
it doesn't start when something still listens there, or when the path is a file of another kind (`Listen` in `go/internal/web/server.go`).

Whoever connects has no address and is taken for the proxy: its `X-Forwarded-For` names the client, whatever `trusted-proxies` holds (Throttling in `docs/spec/security.md`).
`hosts` and the rest of a proxy's setup stay as with a port.
A wiki on a socket, as any other, shows only its first-run page until its first user is set (First run in `docs/spec/security.md`).
The healthcheck over it: `zonewiki health unix:PATH`.

### Started by systemd, asleep when idle

`zonewiki --addr fd:3` serves on a listening socket Zonewiki was started with, the way systemd hands one to a service it starts for a socket unit
(socket activation; `fd:3` is the first such socket, and Podman passes it on into a container).
systemd holds the socket and starts Zonewiki when a connection comes:

```
# zone.socket                          # zone.service
[Socket]                               [Service]
ListenStream=/run/zone/zone.sock       Environment=ZONE_DATA=/srv/wiki ZONE_IDLE_EXIT=15m
                                       ExecStart=/usr/local/bin/zonewiki --addr fd:3
```

With `ZONE_IDLE_EXIT` (a duration: `15m`, `1h`; unset or `off`: never) Zonewiki exits, with exit code 0, once no request came for that long (`exitWhenIdle` in `go/internal/web/server.go`),
and uses no memory until the next one starts it again:
that one waits in the socket for the start, a fraction of a second, since the search index is in its files.
One that comes on a new connection just as Zonewiki goes is answered first, if it asks within 5 seconds (`shutDown`).

What counts as a request is everything but `/api/health`, so whatever watches Zonewiki doesn't keep it up, and `/api/page-hash/…`, an open editor's own question whether its page changed (Live changes in `docs/spec/editor.md`);
a browser tab nobody is at asks nothing either (`whileUsed`, Modules in `docs/spec/navigation.md`).
Nor is the save of a draft left idle (Saved after 10 minutes in `docs/spec/editor.md`): it keeps no Zonewiki up and wakes none, and the drafts still open at the exit are committed by the exit itself (`CommitDrafts`).

Zonewiki stays up:

- while a request runs;
- while a throttle remembers a wrong password or token (for a day after a client's last wrong try, until its right one): an exit would forget the count and give a guesser five new tries each time;
- while it packs the repository (Packing the repository, below): a join of the packs stopped halfway is done again from the start;
- while the morning's mails go out (below).

**A Zonewiki that nobody asked sleeps again after a minute**, not after `ZONE_IDLE_EXIT`: one that no request reached since its start was started for its own work, by a health check or for the morning's mail, and that isn't someone using the wiki (`idleAfter`, `unaskedIdle` in `go/internal/web/server.go`).
The minute counts from its start, and anew from when the morning's mails are out; what keeps a Zonewiki up, above, still does.
A Zonewiki started by a request is as before: the request waits in the socket and is the first thing answered, and from then on the setting's time holds.

**The morning's mail needs Zonewiki up in the morning** (The morning's mail in `docs/spec/tasks.md`): it goes out from 7:00 to noon in the wiki's time, the first time Zonewiki looks, and a Zonewiki asleep looks at nothing.
So Zonewiki says when it wants to be started (When to be started, below), and whoever holds the socket starts it then, with any request;
the healthcheck does (`zonewiki health unix:/run/zone/zone.sock`, or `GET /api/health`), which starts Zonewiki and doesn't keep it up afterwards.
Without a start in the morning the mail goes out on the mornings someone opens the wiki before noon, and on no others.

### When to be started

`.zone/wake` in the wiki's folder is one line: the next moment Zonewiki has something to do by itself, in UTC.

```
2026-11-26T06:00:00Z
```

| The file says | When |
|---------------|------|
| The next 7:00 of the wiki (its `timezone`: The wiki's timezone in `docs/spec/users.md`) | while a user has the morning's mail turned on and an address to send it to |
| This morning's 7:00, which may be past | until each of them was looked into today, up to noon |
| Tomorrow's 7:00 | from then on, and from noon |
| Nothing: there is no file | nobody wants the morning's mail, or Zonewiki sends no mail |

It means "from then on", not "at": the mail goes out until noon, so whoever starts Zonewiki sets the pace, and a host with many wikis needn't start them all in one minute.
A start a few minutes late costs nothing; one after noon sends no mail that day.

One wiki on one machine can be started by a timer at the wiki's hour, or by a script that reads the file:

```ini
# zone-morning.timer                   # zone-morning.service
[Timer]                                [Service]
OnCalendar=*-*-* 07:05:00              Type=oneshot
                                       ExecStart=/usr/local/bin/zonewiki health unix:/run/zone/zone.sock
```

Zonewiki writes the file when it starts, each minute when it changed, when a user turns the morning's mail on or off, when the settings change (an address confirmed, the timezone), and before it exits for being idle;
readable by its owner alone, and whole or not there (`WriteWake`, `nextWake` in `go/internal/news/digest.go`).
Whoever reads it for many wikis reads it as untrusted: a wiki's admin, or whoever writes its files, can say any time.

What an exit loses is what a restart loses: the caches, which are built again, and the texts an editor's save is merged from,
so a tab left open over a sleep saves as after any restart
(plainly if the page is as it was; with a conflict to settle if it changed meanwhile; Several editors in `docs/spec/editor.md`).
Who wrote a draft that isn't committed yet is only in memory, so before the exit each draft is committed in its author's name (`CommitDrafts` in `go/internal/content/commitdrafts.go`).

`ZONE_IDLE_EXIT` on a socket or port Zonewiki opened itself is ignored, with a line in the log, since nothing would start Zonewiki again.
A Unix socket handed over is treated as one Zonewiki opened (`--addr unix:PATH`, above): its peer is the proxy; the file is the holder's and stays when Zonewiki exits.

## Mail

Zonewiki sends mail for sign-up (Sign-up in `docs/spec/users.md`), for the link that confirms a user's address (Mail addresses there) and to tell a user that someone gave them a task (Assigning tasks there), mentions them or comments on a task of theirs, the morning's mail, once a day (Mail and The morning's mail in `docs/spec/tasks.md`; each kind only once the user turns it on), and a problem a user reports to whoever runs Zonewiki (Problem reports, below),
through an SMTP server the deployment names in `.env` (`go/internal/store/mail.go`, Go's `net/smtp`; no dependency):

```bash
ZONE_SIGNUP=1
ZONE_SMTP_HOST=smtp.example.org
ZONE_SMTP_PORT=587                 # default 587; 465 with ZONE_SMTP_TLS=tls
ZONE_SMTP_USER=wiki@example.org    # optional: AUTH PLAIN
ZONE_SMTP_PASSWORD=…
ZONE_SMTP_TLS=starttls             # starttls (default), tls or none
ZONE_MAIL_FROM=wiki@example.org
```

The password is a secret in `.env` (gitignored), as compose hands every setting over (`env_file`).

Mail is set up with a mail server or with the mail folder (below), one of the two:
where neither is, Zonewiki sends no mail, the **Notifications** tab of Settings isn't shown, and sign-up is refused at start.

### The mail folder

`ZONE_MAIL_SPOOL=1` instead of a mail server: Zonewiki sends nothing itself.
It writes each mail as a file into the wiki's `.zone/outbox/`, and whoever runs the host sends what is there and takes each file away.
It is for a Zonewiki that has no network of its own (a container without one), or a host with its own relay and its own rules for what goes out.

| | |
|---|---|
| The file's name | The time it was written, UTC, to the nanosecond, and 16 random hex digits: `20261125T193248.000000001Z-0123456789abcdef.json`. The oldest sorts first |
| What it holds | One JSON object with four fields (a problem report has more: Problem reports, below): `to` (one address), `subject` (one line), `body` (plain text, `\n` line ends) and `at` (when it was written, RFC 3339, UTC) |
| Its rights | The folder is the owner's alone (0700), a file too (0600) |
| Whole or not there | A mail is written beside the folder (`.zone/outbox-….tmp`) and renamed into it: what is in the folder is a whole mail |
| At most 500 | With 500 files waiting, a new mail is dropped and the log says which (to whom, its subject): nobody fetching them mustn't fill the wiki. A problem report is refused from 50 on, so reports leave the room to the other mail |

Whoever sends a file writes the mail's headers (From, Date, Message-ID); Zonewiki says only who it is for and what it says.
A sender should treat a file as what the wiki's users wrote (a task's title is in a subject), and send it once: Zonewiki never looks at the folder again.
Zonewiki itself mails only an address its owner confirmed (Mail addresses in `docs/spec/users.md`), and the link that asks them to.

With the folder, mail counts as set up: every kind of mail is there as with a server.
`.zone/` is out of git and out of an export, so a mail waiting is in neither.

`go/internal/store/spool.go`; tests: `TestTheMailFolder` in `tests/test_email.py`, `TestSpoolMail` in `go/internal/store/email_ext_test.go` and `TestLoadMailSpool` in `go/internal/store/email_test.go`.

### Problem reports

`ZONE_REPORT_TO=help@example.org` lets every signed-in user report a problem from the browser (Reporting a problem in `docs/spec/navigation.md`): what they write is mailed to that address, with the reply address they gave as the mail's `Reply-To`.
Without the setting there is no such thing: no menu item, no dialog, no route.
It counts only where mail is set up; set without mail it does nothing, and the start's log says so.
An address that isn't one stops the start.

A report's file in the mail folder has, besides the four fields, `reply_to` (one address, typed by the user and confirmed by no one) and, with a picture, `picture` (its bytes, base64, at most 5 MB of them) and `picture_type` (`image/png`, `image/jpeg` or `image/webp`).
Whoever sends the folder's mail has to know these before `ZONE_REPORT_TO` is set there: Zonewiki counts a mail in the folder as on its way.

`MailConfig.Reports` in `go/internal/store/mail.go`; tests: `go/internal/store/report_test.go`.

### Encrypted

Mail is encrypted unless `ZONE_SMTP_TLS=none`:

| `ZONE_SMTP_TLS` | What it does |
|-----------------|--------------|
| `starttls` (the default) | Refuses a server that doesn't offer STARTTLS, rather than sending the link in the clear |
| `tls` | Speaks TLS from the start (the default for port 465) |
| `none` | For a relay that takes mail unencrypted (a local postfix) |

The certificate is checked against `ZONE_SMTP_HOST`.
With `none` the password goes only to this machine (`net/smtp`'s `PlainAuth` refuses otherwise).

### Checked at start

Zonewiki won't start on a mail setting without `ZONE_SMTP_HOST`,
a port or TLS mode it doesn't know,
a password without a user,
a missing or invalid `ZONE_MAIL_FROM` (a bare address, no name),
`ZONE_MAIL_SPOOL` beside any `ZONE_SMTP_*` or `ZONE_MAIL_FROM` (one way to send, not both),
`ZONE_SIGNUP` without a mail server or the mail folder,
or a `ZONE_REPORT_TO` that isn't an address.

### Time limits

20 seconds to connect, a minute for the whole mail.
The sign-up form waits for it, so it can say when the mail couldn't be sent (and logs why).
The mail about an assigned task is sent in the background: a task write never waits for the mail server, and a failure is only logged.

## Mobile / phone access

Set `ZONE_ALLOW_REMOTE=1` in `.env` (and restart with `./run.sh up`) to bind on all interfaces:
`run.sh` then maps `0.0.0.0:5080` and the server's host-header check lets in any IP address (a name goes in `hosts`).
Phones on the same network reach Zonewiki at `http://<host-LAN-IP>:5080`.

A wiki not named yet answers only `/setup`, where the first user is chosen, wherever it is reached from
(First run in `docs/spec/security.md`, `go/internal/web/setup.go`);
a first user set from the terminal (`./run.sh user add NAME`) does the same.

The UI is responsive down to phone widths and the editor works on mobile.
The viewport meta sets `interactive-widget=resizes-content`, so on Android the on-screen keyboard shrinks the layout viewport rather than only the visual one.
Without it, full-screen views (the tasks edit modal, the mobile editor) keep their full height and their bottom bars end up behind the keyboard.
iOS Safari ignores the setting.

## Version

Zonewiki's version is a semver constant, `Version` in `go/internal/store/config.go`, bumped by hand.
Zonewiki is an alpha, so its version starts with 0:
a release with a new feature, or one that changes something people rely on (how tasks are stored, the settings file's keys, the MCP tools, URLs), raises the minor number,
a release of fixes only the patch number, so `0.5.x` is `0.5.0` and its fixes.
Between releases the version carries `-dev` and names the next release (`0.6.0-dev`), so a build from a commit after a tag never says it is the tagged release.
The release commit drops the suffix and gets the tag; the commit after it starts the next `-dev`.
1.0 will promise that a newer Zonewiki takes an older wiki over by itself (a step for each change of The data format, below) and that the MCP tools and settings don't break without notice.
(The numbers 1.0 to 2.0 in the history from before Zonewiki was published were never released.)
Next to it the build is shown: the commit it was built from plus that commit's date with its time zone, e.g. `c28ec9e 2026-09-26 19:22 UTC`, with ` +dirty` when `go/` or `public/` had uncommitted changes
(a commit can't contain its own hash, so this part can't be a committed constant).

| Where | What it shows |
|-------|---------------|
| The shortcuts modal (`?`) | Both (`Zonewiki 0.5.0 · c28ec9e 2026-09-26 19:22 UTC`) |
| Every page's bottom right corner | The version and short hash (`Zonewiki 0.5.0 · c28ec9e`, `+dirty` when so) |
| The `<meta name="generator">` tag | The version |
| `/api/version` | `{ version, build }` |
| `zonewiki version`, `--version` | Both, as the start-up line (`Zonewiki 0.5.0 (c28ec9e 2026-09-26 19:22 UTC)`) |

The date is always in UTC, which it names: run.sh, CI and a binary built from a checkout write it so.
The page's bottom right corner shows it from 1024px (`.zone-build`, template `zone_build`), the full build on hover: in the room under the page's content, so at a long page's end, before a login too.

The image has no `.git`, so `run.sh` computes the build string and passes it as the `ZONE_BUILD` build arg
(the `Containerfile` sets it as an env var in its last layer, so a new commit only rebuilds that layer).
Without the container, the binary has the same string from what `go build` recorded of the checkout (`sourceBuild()`: the commit, its time, whether the tree had changes);
`$ZONE_BUILD` wins when set, and with neither the modal shows the version alone.

The shortcuts modal (`?`) also links to Zonewiki's source (`SourceURL` in `go/internal/store/config.go`) and names its license, AGPL-3.0-or-later:
whoever runs a changed Zonewiki for others over a network has to offer them its source, so a fork points that constant at its own copy.

## Home-screen app

`public/manifest.json` plus `apple-touch-icon.png`, `icon-192.png` and `icon-512.png` (linked from every page's `<head>` by `templates/layout.html`) give "Add to home screen" a proper Zonewiki name and icon.
Everything under `/public/` is reachable without login, which matters because browsers may fetch these without the session cookie.
The PNGs are rendered once from `public/icon.svg` (full-bleed green square, the white open frame inside the central 80% "maskable" safe zone; written with the favicon and `docs/logo/` by `docs/logo/make_logo.py`) and committed, so there is still no build step.
To change the icon, change the drawing in `make_logo.py` and run it with `--png` in the Playwright image (`zonewiki-tools`), which renders the PNGs from the SVG.
Caveat: Android only installs a standalone app over HTTPS; over plain `http://` on the LAN it adds a shortcut that opens in a browser tab.
iOS Safari is more lenient.

## Data directory

Set `ZONE_DATA` in `.env` to any host path (default: `~/zonewiki`).
`run.sh` expands a leading `~` to your home directory before starting the container.
A folder that `ZONE_DATA` names must exist: neither `run.sh up` nor Zonewiki creates it (`LoadConfig` exits with "no wiki at …"), so a mistyped path can't start an empty wiki somewhere else.
Where Zonewiki can't tell whether it is there (a folder on its way that it may not enter), it exits with that reason instead.

Zonewiki started with `ZONE_DATA` unset (or empty), as the binary is on a desktop, takes `~/zonewiki` (`defaultData` in `go/internal/store/config.go`: `$HOME/zonewiki`),
and makes that one folder at the first start, saying so in its log ("ZONE_DATA isn't set: made a new wiki at …");
the commands (`zonewiki user …`, `config …`) do the same, so a password can be set before the first start.
It makes nothing else: without a home folder, or with a file at `~/zonewiki`, it exits and says to set `ZONE_DATA`;
when that file is the running binary itself (downloaded into the home folder and named `zonewiki`, as the README's steps name it), it says so, and to move the binary to another folder (`isExecutable`).
At start it prints where to open it and where the wiki is, under the line it listens on:
`Open http://localhost:5080 in a browser. The wiki is /home/anna/zonewiki`
(`base-url` when it is set; no such line on a socket or behind compose, whose port mapping Zonewiki doesn't know: `ZONE_BIND` set).

In an existing wiki folder Zonewiki creates what it needs (`_assets/`, `_tasks/`, `index.md`):

```
ZONE_DATA=~/zonewiki    # or /home/user/my-wiki, /mnt/nas/wiki, etc.
```

Inside the container it is always mounted at `/wiki-data`.

### One Zonewiki per folder

One Zonewiki runs on a wiki folder at a time.
The start takes the folder's lock first, before it mends or writes anything (`TakeFolderLock`, in `StartFromSettings`):
the folder itself opened and locked (`flock`, exclusive, without waiting; `store.LockFolder`), no file made, held as long as the process runs and freed however it ends.
A second Zonewiki started on the folder stops there: "another Zonewiki is running on … (it holds the folder's lock)".
`zonewiki import` takes the same lock and is refused beside a running Zonewiki (How an import is made, below).
The settings commands (`zonewiki user …`, `group …`, `space …`, `config …`) don't take it: they run beside a running Zonewiki, one at a time under the settings file's own lock (`.zone/config.lock`, below; `TestUserCommandRunsBesideServer`).
`zonewiki import` moves its `.zone` into place under the settings lock too (`moveIntoPlace`: entry by entry beside the lock's file), so a settings command run beside it waits and then finds the imported file.
Where the lock can't be had (a file system without locks; Windows, which has no `flock`), the start goes on without it and says so in its log.
The lock's file is closed in every process Zonewiki starts, so a git left running after Zonewiki was killed holds none.
Zonewikis from before this release take no lock and don't see one: stop an old Zonewiki before starting a new one on the same folder (`./run.sh update` and compose replace the container that way).
A lock held is needed for what only a lone Zonewiki may do (the start's prune, Pruning what nothing reaches), but it proves no Zonewiki on another machine is running: a network file system that locks only locally (NFS with `local_lock`) grants each machine its own.

### A new wiki

A folder is a wiki when it has a format file (`.zone/format`, or an older wiki's root `.zone-format`; The data format, below).
A `.zone/secret_key` or a `.zone/imported` (which `zonewiki import` leaves) with no format file is a wiki of an older Zonewiki (served, or imported by one from an archive of before the file): this Zonewiki doesn't start it (The start's refusals, below).
A folder with a `.zone-import/` holds an import that didn't finish, and Zonewiki doesn't start there (`UnfinishedImport`), nor where it can't look for one.
That is told before any other check speaks of what the folder holds, by a start (with `--init` too; only a folder another Zonewiki holds is said first) and by the commands that take the wiki's folder (`TakeFolder`), and nothing in it is changed; only `zonewiki import` takes it, to start over.
A start on a folder that isn't a wiki makes it one in format 4 (`StartFolder`): `.zone/` with the format file saying `4 unnamed`, the guard beside it (`.zone-format` saying `4`; The data format, below), then `main/`, the main space's folder, with a repository of its own (its first commit by Zonewiki, "Start this space's history") and a home page in it.
The word `unnamed` goes with the wiki's first user (Naming a wiki, below).
The root is no repository, and no start makes one there: each space is a repository of its own.
`main/` is made in `.zone/tmp`, put on `.zone/repos` and renamed into place; a start cut off at any step is finished by the next one, with `--init` or without (`startNotNamed`).
No stop leaves `main/` without a format file, so a folder found so has lost the file and is refused (The start's refusals, below).
Until `main/` is made, files put at the top are judged as in a folder without a format file: refused without `--init`, asked for and moved with it; once it is made they are no space's, said in the log and left.
A `main/` that is on `.zone/repos` but gone, or without its `.git`, is lost (a volume not mounted, a restore cut short) or was made where git wasn't installed: the start refuses it, with `--init` too, and makes nothing in its place (`mainLostError`). Where its line names a first commit it had a history, so a missing `.git` is refused without git installed too.
The home page is just `# Home`, and while it stays so its view shows the Getting started panel (`docs/spec/routes.md`).
An empty folder (or one with only `.zone/`, which the commands write before a first start, and `_assets/`) is made a wiki without asking.
A folder that holds files is made one only with `--init` (`NewWikiError`, `InitFolder`):
otherwise Zonewiki doesn't start, leaves the folder as it was, and names the first files it found and what `--init` does with them.
That is what a folder of Markdown notes wants once, and what a mistyped `ZONE_DATA` (the home folder, `~/Documents`) must never get: all its files made pages.
`--init` (or `ZONE_INIT=1`) lists the files at the top and says it will move them into `main/`.
On a terminal it asks, y or yes to go on, anything else (Enter too) is no, and nothing moves.
Without a terminal (a container, a service) no one is asked: it refuses, naming the files, so nothing moves unasked; move the files into `main/` yourself and start again.
Then it moves each entry at the top but `.zone/`, the guard `.zone-format` and `main/` into `main/` (a rename, never over anything: where `main/` holds the name already it refuses before it moves any), writes the format file, makes `main/` a repository (one commit holding the files as they were) and puts it on `.zone/repos` as a new wiki's start does, all three under the settings lock.
A folder at the top that holds a `_tasks/` is a space's, of a wiki whose `.zone/` was lost: `--init` refuses it and moves nothing, as `main/`'s members would read it (`initSpaceIn`), and a start without `--init` answers with the same refusal, not with how to move the files.
A space that never kept a task looks like a folder of pages and is only listed in the question; one with an `_assets/`, which a folder of notes may hold too, is named there as possibly a space's, with who reads it after a yes: the main space's members (`initMayBeSpaces`), and a start without `--init` says the same.
Where the top holds `spaces/`, `private/` or `groups/`, a start without `--init` says that an older wiki has no upgrade and runs on with Zonewiki 0.8, and names no move into `main/`.
A start cut off in the move is finished by the next one with `--init`, which asks again for the rest; one cut off before `main/` has its repository needs `--init` again, and asks nothing; one cut off after the listing goes on with it or without.
It refuses, with its reason, a folder with a `.git` at its top or inside an entry it would move (a history is not moved), one that keeps users' pages as an older wiki does (`private/`, `groups/`, `spaces/`, `~/`: a wiki of 0.8 or older runs on with 0.8, one of this release gets its `.zone/` back from a backup), a `main/` that is a file, or a `main/.git` that isn't on `.zone/repos`.
`--init` lists only the `main/.git` it made itself, never one it finds, whatever its first commit says (anyone can write a commit that names Zonewiki): it says to move `main/.git` out of the wiki's folder, never to remove it, since it may be the user's own history (the files stay, and `--init` makes them the first commit), or to move `main/` out of the wiki's folder and adopt it from there as a made space after (`zonewiki space adopt THAT-FOLDER SPACE`); a start cut off between making `main/.git` and listing it is refused so too, and so is a `main/.git` that appears while `--init` waits for its answer (looked for again under the settings lock, right before `git init`).
After the first start the folder is a wiki, so `ZONE_INIT` may stay set.
A `.git` at the root doesn't make a folder a wiki, and `--init` doesn't take it in (a history is not moved): a project's checkout and a home folder kept in git have one, and a wiki commits into no repository but its spaces' own.
Without `--init` the start refuses such a folder, before anything is written: it names what works for it, in the same words from every check, the commands' too (`rootRepoNoWiki`), and never `--init`:
to make that repository a space of a wiki, its history kept, a wiki made in another folder and named, and `zonewiki space adopt THIS-FOLDER dev +NAME:owns` there, which reads this folder where it lies;
for an older wiki cloned from its git remote, that it has no upgrade and runs on with Zonewiki 0.8, its `.zone/` put back from a backup;
else `ZONE_DATA` set to another folder.
With `--init`, `InitFolder` refuses it first, saying that a history isn't moved and to move it out.
Zonewiki's own checkout (a `zonefiles.go` and a `go/go.mod`; `isSourceCheckout`) is told apart, since `git clone` in the home folder makes `~/zonewiki`, the default wiki:
the message says the folder is Zonewiki's source code, not a wiki, and to set `ZONE_DATA` or clone under another name, without offering `--init`.
A folder that can't be listed (written but not read) is refused the same way, without `--init`: what it holds can't be seen.
These checks run at start before Zonewiki writes anything in the folder, under the folder's lock (The start's refusals, below).

### Layout

In format 4 each space is a folder of its own at the root, named by its key, and a git repository of its own; the root is no repository (Each space its own repository, below).

- `$ZONE_DATA/main/` — the main space: its pages (`*.md`; edit on the host, changes are live immediately), `_assets/` (uploaded images, served at `/_assets/<filename>`), `_tasks/` (the tasks: `tasks.json`, `closed.json`, `closed-YYYY-MM.json`, each list's in `lists/<name>/`, and `lists.json`, the lists' registry, with the settings of All tasks; see Storage in `docs/spec/tasks.md`) and `.git/`
- `$ZONE_DATA/<space>/` — a made space (`docs/spec/spaces.md`), laid out as `main/` is, with its own `.git/`; a made space's name is the folder's
- `$ZONE_DATA/~/<user>/home/` — a user's personal space, and `~/<user>/<name>/` each of their private spaces, each with its own `.git/` (`docs/spec/users.md`); the folder `~/` is no space, only the users' folders; a task's files are in `_tasks/files/<task id>/_assets/` of its space's folder
- Each space's `.git/` is its history: Zonewiki makes it with the space (at the first start for `main/`, for another space when the space or its user is made; or the format made it) and commits every change made through it into that space's repository alone (Packing the repository, below).
  A folder with a `.git` that a space's place holds is opened only where the settings list the space and `.zone/repos` lists that repository (A repository per space, below).
- `$ZONE_DATA/.zone/` — Zonewiki's own state, out of git (What is in .zone/, below)
- the format file — the format the wiki's files are in, a number, in no repository (The data format, below)

A root entry that is no space's place (a file, a folder of no space the settings list) is no one's: the start says so in its log, no page opens from it, and Zonewiki leaves it as it is.
While a folder there with a name a space can have (`backup`, say) has no space's file, importing tasks is refused for everyone ("task storage temporarily unavailable"): put the file back, make the folder a space (The commands in `docs/spec/users.md`), or move it out of the wiki's folder.
Zonewiki takes no repository at the root: a `.git` there is refused at the start (The start's refusals, below).
Without git on `PATH` the wiki keeps no history, and the log says so.

Uploaded image URLs use `/_assets/<filename>` for the main space's files (served by `serveUpload`), and the others' by the routes in `docs/spec/routes.md`, not the static file path.

### What is in .zone/

Zonewiki's own state, in no repository (the root is none, and no space's folder holds it; Kept out of git in `docs/spec/users.md`; each file's name is `StatePath(…)` in the code):

- `config` — the settings file: the wiki's settings and users, password and token hashes (`docs/spec/users.md`)
- `.gitignore` — `*`, written with the folder by a settings command or an import, and by a start where it is missing: a git repository around the wiki passes over all of `.zone/` (Kept out of git in `docs/spec/users.md`); in no export, as the next start writes it
- `secret_key` — the key that signs the session cookies (0600; `SecretKey`)
- `signed-out` — the ids of sessions signed out, until their cookies expire (`docs/spec/security.md`)
- `links` — the open invite, reset and sign-up links, their tokens as hashes (`docs/spec/users.md`)
- `removed-users` — the names of the users removed, which no one takes by signing up (Sign-up in `docs/spec/users.md`)
- `grants` — the assistants' OAuth connections, their tokens as hashes (`docs/spec/mcp.md`)
- `spaces/<name>` — a made space's member list and title, one file a space, whose folder is `<name>/` in the wiki (0600; A space's member list in `docs/spec/users.md`); `spaces/.<name>.lock`, the empty file a write of it locks
- `spaces/main` — the main space's member list and title, `main/` (The main space's member list in `docs/spec/users.md`): written when a wiki is made with users, by its first user's `/setup` or `zonewiki user add`, when the first users come with a change of the settings, and at the start that names a wiki of format 0/1; without it the main space is no one's, and a start says so
- `spaces.log` — a line for each change Zonewiki makes to a space's file: when, by whom, which space, the entries added, taken out and changed, the title it was given; and for a change of the settings, who came into a space and left it by way of a group its list names or of `admins` (one JSON object a line, 0600); a line that can't be written there is in the server's log (a command's: in its error output), whole
- `config.lock`, `links.lock`, `grants.lock`, `removed-users.lock` — empty files the writers of those four lock (`LockFile`, flock), so two writers take turns;
  `config.lock` is also taken shared by every write of a space's file, under that file's own lock (`ShareSettings`), so a holder of the settings lock (a change of the settings file) keeps the spaces' files still too, while the spaces' writers run beside each other
- `usage/counts.json`, `usage/users.json` — how much the wiki is used, as counts a day for 8 weeks, and the day each user was last active (Usage in `docs/spec/users.md`); `counts.json` holds no name and is the one file here a host may read
- `seen/<user>.json` — what each user has seen of the tasks' news (What you have seen, under News on your tasks in `docs/spec/tasks.md`)
- `watch/<user>.json` — the pages and folders each user watches, what they have seen of them (Watching pages in `docs/spec/navigation.md`), the kinds of mail they turned on (Notifications in `docs/spec/users.md`), the pages that mention them or they were told of (Mentions on pages and Telling someone about a page in `docs/spec/navigation.md`), the task lists they follow and the tasks of them they unfollowed (Following a list in `docs/spec/tasks.md`), the editor they last switched to (Choosing the editor in `docs/spec/editor.md`) and, for a day, what they marked read on Updates (so that it can be unread again)
- `digest.json` — the last morning each user's mail was looked into, and up to when they were told what is new (The morning's mail in `docs/spec/tasks.md`)
- `wake` — the next moment Zonewiki wants to be started for the morning's mail, one line in UTC; no file when nobody wants it (When to be started, above)
- `aside/<n>/` — the old files a landing overwrites or removes, set aside for its take-back while it runs (a private space's among them), taken away when it is done; what a stop left is cleared by the next start (How a page write is made in `docs/spec/rendering.md`)
- `aside/kept-<n>/` — the old files a landing whose take-back failed couldn't put back, or didn't as someone had edited the new one since (`ErrTakeBack` names the folder), which may be their only copy: never taken away by Zonewiki, said in the log at every start, to be put back or removed by hand
- `task-files-mixed.json` — what Zonewiki 0.8 kept of the main space's `_tasks/files/` past; this release no longer reads it, and it may be deleted
- `unsaved-files.json` — who pasted the first file for a task not made yet (a new task's dialog before its first Save), whose those files are until then (A task's files in `docs/spec/tasks.md`)
- `drafts/<user>/` — an editor's text left in a conflict when its tab closed, for its user's next edit, 30 days at most (`docs/spec/editor.md`)
- `last-change/<store>.json` — on a wiki that Zonewiki 0.9 changed to format 4 alone: who changed each page last before each space had its own repository (author, address, assistant, co-writers, time, the old commit), written by that change from the old history, with the first commit it gave the space's repository: a page whose last commit is that commit (by Zonewiki), and whose file is no newer than its old commit, names that change on its search results instead, said to each reader as the old commit was. A repository made again since (its `.git` lost, a space deleted and made again under the same name) has another first commit, and its pages name no one from the table. An export carries it
- `sequences/<id>/` — a change across a wiki's stores (a move between spaces kept in different repositories) while it lands: `intent.json` (its parts in order, each's state, and of moved tasks which the new space was found to have) and `part-<n>.json` (each part's writes and the files it read), removed once every part is in place; one a stop or a refusal left is finished by the next start, or kept where a part is left (its old copy changed meanwhile or its removal taken back only in part, its new one gone, or a write beside it failed), said in the log at every start and on the admin page (`FinishSequences`, `OpenSequences`). A left loss is cleared by the start once its old copies are removed by hand (not behind another part left before it); an admin may remove such an entry by hand after looking at both stores (the log line names its files), as the old copy may be the only one of a file: Zonewiki then no longer holds back moves of those old copies. A space's deletion for good has its intent here too, and its `space/` is the deleted space's folder until its bytes are gone (A space's folder deleted for good in `docs/spec/spaces.md`)
- `repos` — the list of the repositories Zonewiki made, one line a space (its key, how it came, its first commit: by the start, made with its space (`write`), an adopt or an import, or by Zonewiki 0.9's change to format 4); the start opens a space's repository only where the settings list the space and this list its `.git` (A repository per space, below); `repos.lock`, the empty file its writers lock (a leaf below the settings lock)
- `tmp/` — a three-way merge's scratch files, removed after each merge; `tmp/store-<random>/`, a space's repository while it is made (`store/`) and its line for `.zone/repos` (`key`), before it is renamed into place: one a stop left is taken away by the next start, which first puts the one whose line is on `.zone/repos` in place; `tmp/adopt-<random>/`, the same for `zonewiki space adopt`, whose next run does that too, and `adopt.lock`, the empty file an adopt holds locked while it runs (Adopting a repository, below)
- `adopt.json`, `adopt/` — Zonewiki 0.9.0's journal and stage of an adopt it was cut off in: a start refuses beside `adopt.json` (An adopt 0.9.0 left, below)
- `archive/adopted/<key>-<date>/` — a folder 0.9.0's adopt replaced, as it was; no adopt makes one any more. Deleting the space for good takes it along (A space deleted for good in `docs/spec/spaces.md`), and it may be moved away before, once nobody needs it
- `imports/<id>/` — a zip of notes uploaded to import, unpacked, waiting for its uploader's Import or Cancel, an hour at most, and all removed at a start (The waiting import in `docs/spec/editor.md`)
- `index/` — search's files: `pages.idx` and `sections.idx` (the BM25 indexes of the shared pages), `tasks-pages.idx` and `tasks-sections.idx` (those of the shared tasks and the pages that refer to one, which no visitor's search reads), `spaces/<group>/` (the same for each group's pages and its lists' tasks, read by its members' searches alone), `tasks/<hash>.gob` (each closed tasks' archive's search docs) and `embeddings.json` (the semantic search cache) (`docs/spec/search.md`)
- `queries.jsonl` — the query log, only with `query-log = yes`
- `tasks-checked` — the mark that a start has checked the task files, so later starts skip it while git says they haven't changed (Storage in `docs/spec/tasks.md`)
- `booted` — the mark that a start has checked every space's history in this boot of the machine: the boot's id, the wiki folder's device and inode, and the spaces found whole, their saved texts committed (0600; A history a power cut broke, below); without it the next start checks them all
- `imported` — a line `zonewiki import` leaves, with its date and version: the folder is a wiki that was moved here (Moving a wiki, below)
- `spaces-move.json` — the journal Zonewiki 0.8 kept of a move into `spaces/` it began; a start that finds it is refused, sent to 0.8, which finishes the move (`cutOffMove`, The move into spaces/, below)
- `format`, the format file (The data format, below); `format-stage/`, `format-journal.json` — the stage and the journal of a change to format 4 that Zonewiki 0.9 began and didn't finish: this one refuses the folder (A wiki from before format 4, below)
- `archive/before-format-4/` — the wiki as it was before Zonewiki 0.9 changed it to format 4 (owner-only); never read nor removed by Zonewiki (What the change to format 4 left, below)

### The SQLite store

A build with the tag `sqlitestore` (`go build -tags sqlitestore`; never a release binary or the image) can keep the wiki in a SQLite database instead of files in git: `ZONE_STORE=sqlite` picks it, `git` or unset keeps the git store, any other word stops Zonewiki.
The database is `wiki.db` in the wiki's folder (`ZONE_DATA`), beside `.zone`, which stays a folder of files (settings, sessions, the search index); SQLite keeps `wiki.db-wal` and `wiki.db-shm` beside it; `ZONE_SYNC=off` syncs a write when SQLite's log says, not at each commit.
Neither build serves the other's folder: a git build refuses a folder holding `wiki.db` (or its `-wal` or `-shm`), which it would commit to git and a push would copy; the SQLite build refuses one holding `.git`, pages or uploads, beside which it would serve an empty wiki.
The commands (`user`, `space`, `group`, `config`, `export`, `import`) refuse it alike, before they read or write anything there (`OtherStoreError`): else `zonewiki user add` would name a git wiki from an empty database.
What a start or a naming reads of the SQLite store before the server opened it makes no database where none is: no `wiki.db` yet is a wiki with no version and no folder (`openedStore`), which only a folder the check passed reaches.
It keeps a history, but no remote (`git-remote` is said in the log to be ignored, once at each start and change) and no `export`/`import` of a repository.
The server and the commands start on it, and the access checks ask its history as they ask git's: a removed user's or space's name its versions hold stays taken (`HistoryHas`), and a `wiki.db` copied without `.zone` (no format file) is refused where it holds any folder, main's too, or a user's or a visitor's version (`storeNewWikiError`); with `.zone/format` but no users' file, always where the file says `4`, and where it says `4 unnamed` if it holds a folder at its top other than `main/` (`~`, a made space's) or such a version (`reposLostUsers`) (Settings that name no user in `docs/spec/users.md`).
Pages are read and written there by their names, an editor's save too (Names in the SQLite store, below); a page's file on disk (`PagePath`) it refuses, so the tools name none.

### The data format

`.zone/format` says which format the wiki's files are in: a number and a newline (`4`; `4 unnamed` in a wiki that has no user yet, Naming a wiki, below), in `.zone`, which is in no repository (`store.formatPathIn`, the one place that says where it is).
A wiki in format 3 or older says it in `.zone-format` at its root, in git; Zonewiki reads that file where `.zone/format` isn't there.
**The guard**: a wiki in format 4 has a root `.zone-format` too, in no repository, saying `4` and nothing more (`store.writeFormatGuard`). Zonewiki 0.8 and older read that file alone and would take a wiki without it for one from before it, showing every space's pages to every member; with it their start (and 0.8's `import`) refuses a newer Zonewiki's wiki. The older `user`, `group`, `space` and `config` commands never read the format, so the guard doesn't stop them: never run them there.
Whatever makes a wiki writes the guard right after `.zone/format` (a start on a new folder, `--init`, an import, the SQLite store). A start on a format 4 wiki without one writes it and says so in the log (`keepFormatGuard`); where it can't, the start stops and says to mend the folder: an older Zonewiki started there later would show what only some may read.
It is a plain file or none (`readRootFormat`, the one judge of it, which a start and the commands ask): a link, wherever it leads, a folder, or a file that says no format is refused, saying to put a plain file saying `4` in its place and start again, never to remove it alone: a start stopped before it writes the guard again would leave a wiki an older Zonewiki serves. No write goes through a link.
It is no file of the wiki's: `--init` doesn't move it, and the start doesn't name it among the entries that are no space's, nor the empty `_assets/` an older Zonewiki makes before the guard has it refuse.
Where the two can't be told apart, Zonewiki refuses (`store.ReadFormatIn`): a root `.zone-format` saying 4 or more without `.zone/format`, which was lost, and with it whether the wiki has users (restore `.zone` from a backup, or write `4` into `.zone/format`); both files there saying different formats (`formatsDiffer` says which one to put right: beside a `.zone/format` saying 4 the guard, beside a guard saying 4 the format file; never to remove the guard, without which an older Zonewiki would serve the wiki); a `.zone/format` saying less than 4 without a root `.zone-format`, which no Zonewiki leaves (restore both from a backup, never on to 0.8, which would take a wiki in format 4 that lost its guard for its own; `formatFileAlone`); and what a change of format that a build from before 0.9.0 began and didn't finish left, its stage (a folder at `.zone/format`) or its journal (`.zone/format.json`): finish or abort it with that build, or restore the snapshot taken before it (`formatLeftByEarlier`). 0.9's journal is another, `.zone/format-journal.json` (A wiki from before format 4, below).
A format file saying more than this release serves is a newer Zonewiki's whatever the root file says or is, and is refused as that; so is a root file saying more, alone or beside another number.
This Zonewiki's format is 4 (`WikiFormat`, `ReposFormat`): each space its own repository.
A start that makes a new wiki writes the file first, then makes `main/` (A new wiki, above); the file is in no repository, so nothing commits it.
It serves format 4 and nothing else: a wiki in another format is refused with the way to go on (The start's refusals, below), and Zonewiki takes nothing over from an older Zonewiki's files (A wiki from before format 4, below).
The commands give the same answers as the start (`store.FormatRefusalIn`).

| The file says | Zonewiki |
|---------------|------|
| Nothing, and nothing of a wiki's in the folder | A new wiki: writes `4 unnamed`, makes `main/` (A new wiki, above) |
| Nothing, and files, a session key (`.zone/secret_key`), an import's mark (`.zone/imported`) or a space's repository | Doesn't start: files are `--init`'s, a wiki from before the file has no upgrade, a wiki whose file was lost gets it back (The start's refusals, below) |
| 4 | A named wiki: starts, unless its settings name no user (the users' file is lost) or `main/` is missing |
| `4 unnamed` | A wiki not named yet: finishes making it where a stop cut that off, then waits for its first user, or names it where the settings have one (Naming a wiki, below) |
| 3 | Doesn't start: says to stop its Zonewiki, take a snapshot of the folder and run Zonewiki 0.9's `zonewiki format` on it |
| 2 or 1 | Doesn't start: says that there is no upgrade and that the wiki runs on with Zonewiki 0.8 |
| A newer format | Doesn't start: "the wiki's files are in format 5 (.zone/format), which a newer Zonewiki wrote" |
| Anything else (`unnamed` after another number too) | Doesn't start, and says how to mend it |
| Whatever it says, with a journal or a stage of a change to format 4 there | Doesn't start: the change is Zonewiki 0.9's to finish (A wiki from before format 4, below) |

| Format | Says |
|--------|------|
| 1 | The first: a wiki from before Zonewiki 0.8, with users or not, or one of 0.8 not named yet (this release makes a new wiki in format 4) |
| 2 | Named: a user's pages are in `spaces/~/<user>/` and a group's in `spaces/<group>/`, not in `private/` and `groups/`; Zonewiki 0.8 moved them (The move into spaces/, below) |
| 3 | Named, and every task view's tabs are its source's: a view's tab names, WIP limits and the tab it opens on are in its tabs and its `view`, not in `labels` and `limit`; embeds say `list=mine`, not `mine=1`; the whole wiki in one repository (A wiki from before format 4, below) |
| 4 | Each space its own repository, in a folder at the root named by its key (`main/`, `dev/`, `~/alice/home/`), and none at the root; its format file is `.zone/format`, in no repository; made by a start of a new wiki, or from format 3 by Zonewiki 0.9; the one format this release serves (`ReposFormat`, `WikiFormat`) |

**Why it is refused**: a newer Zonewiki changed files in ways this one would misread and then write over (an image rolled back after an upgrade).
Start the newer Zonewiki again, or go back: revert, newest first, the commits that raised the number (in format 3, `git log -- .zone-format`), and with them the steps they wrote.

**Why it was in git up to format 3, and is in `.zone/` now**: in format 3 it spoke for the files in the wiki's one repository, so it moved with them.
A revert of a step's commit took back the files and the number together, and so did a `git pull` and a checkout of an older commit;
a number in `.zone/` would still have said the newer format, so the older Zonewiki would have refused the wiki, and the newer one would have skipped the step the revert took back.
In format 4 the root is no repository and each space has its own, so no one history speaks for the whole wiki: the file is in `.zone/`, and the guard keeps a Zonewiki that knows no format 4 from taking the folder for an older wiki (above).
A backup or a copy of the folder has the file either way.
No route or tool reads or writes it (`SafePath` takes only a page's `.md`).

**How it works** (`go/internal/store/wikiformat.go`, `formatrefusal.go`): `FormatRefusalIn` looks for what an unfinished change of format left and reads the format file, once, before anything at start writes: the start's and the commands' one check of the format (The start's refusals, below).
A new wiki gets the file from its start, saying `4 unnamed`, written durably before `main/` is made (`WriteUnnamedIn`; on the SQLite store after the database, since a `wiki.db` without the file is known to hold nothing); `NoteFormat` writes the number alone at the wiki's naming.
Whether the wiki is named the file says by the word `unnamed` being there or not (`UnnamedIn`); nothing missing ever says it: a folder with a wiki in it and no format file is refused by the start and the commands, on the SQLite store too (`storeNewWikiError`), and only one without a wiki is a new wiki's, not named yet (`NotNamedYet`). A reload that takes the last user away is refused (`loginTakenAway`).
A change to what Zonewiki keeps that an older Zonewiki would misread raises `WikiFormat`, and a command takes a wiki of the format before over; a start does not (it refuses, saying so).
Readers stay lenient all the same: the number says which steps Zonewiki ran, not that every file is as Zonewiki wrote it (a file edited by hand or pulled from elsewhere is read as before).
The settings file and the rest of `.zone/` aren't covered: they are no wiki data (What is in .zone/, above), though a step follows in them what names a path it moves.

What holds users' words or secrets is written readable by Zonewiki's user alone (0600), whatever the umask: `config`, `secret_key`, `signed-out`, `links`, `grants`, `seen/`, `watch/`, `digest.json`, `usage/users.json`, `unsaved-files.json`, `drafts/`, `last-change/`, the index files (the groups' in `index/spaces/` among them, with their pages' words), `index/tasks/` (private tasks' titles among them), `embeddings.json` (every page's slug) and `queries.jsonl` (every user's queries and what they found) (`atomicfile.WriteOwnerOnly`; a file from before is made so at its next write).
The pages themselves, in the wiki, keep the umask's mode, as a file made in an editor does.

### A repository per space

In format 4 the wiki's spaces are read from its folders: the start lists the root, `~/` and each user's folder (`scanStores`), and a space's store is opened where the settings list the space (the main space always, a made space by its file in `.zone/spaces/`, a user's personal space by the user, a private space by its file) and `.zone/repos` lists the repository in that folder.
Each space then has its own history, packed and pruned on its own (Packing the repository, below), and a change across spaces (a page moved from one to another) is a commit in each, which the start finishes or leaves open where a stop cut it (`sequences/`, What is in .zone/, above).
The table is read again after anything that makes or ends a space (a space or a user made, a space ended, a user removed, a change of the settings or of `.zone/repos`, an import).

| A space's folder | The start |
|---|---|
| Listed, has a `.git` on the list | A space: its store is opened |
| Listed, on `.zone/repos`, no `.git` (it was removed) | That space alone fails: every read and write of it answers with why ("the store has no repository in its folder: restore it from a backup, or move the folder away"), never as an empty history; the others are served |
| Listed, no `.git` and not on `.zone/repos` (a folder made by hand, empty or not) | That space alone fails too, and nothing is made in the folder; but the wiki's top, its size and its whole history are told without it, as without a closed space (below), and the log names the folder: "… has no repository in its folder …, and by `.zone/repos` Zonewiki never made one there. Move the folder away", or, if the space had pages (a `.zone/repos` restored from before the space was made reads the same), take the folder with its `.git` and the list back from a backup. Its lists' names stay hidden from who may not see them (`TestASpacesFolderMadeByHandKeepsItsListNamesHidden`), and a `git init` there changes nothing for the others (`TestAFolderMadeByHandGivenAGitLeavesTheTopListed`). Where it is a closed private space's and holds tasks or their files, which task ids are free can't be told until it is mended (`TestAClosedSpaceOffTheListOfRepositoriesKeepsItsTaskIDs`). Moved away, the space is made at the next change of the users or spaces, or the next start (`TestAFolderMadeByHandLeavesTheTopListed`). A folder that can't be read, or a list that lacks even `main/`'s line, stays an error there: never taken as empty (`TestAFolderMadeByHandThatCantBeReadIsAnError`) |
| On `.zone/repos`, and its folder gone (a volume not mounted, a folder moved away), at a start or at any later reading of the table | That space alone fails, as above (`goneOnDisk`; not one deleted for good or moved to a private space, whose line a stop left, `TestASpaceEndedForGoodIsNoLostStore`): its names and task ids don't count as free, and no write makes a repository in its place; the start goes on, but for `main/`, which it refuses (The start's refusals, below) (`TestAStoreLostIsNeverMadeAnew`). While Zonewiki runs that is so from the first call on, before the table is read again, and for a folder that is empty (`TestAStoreWhoseFolderWentIsUnread`) or holds other files but no `.git` (`TestAStoreWithoutItsRepositoryIsUnreadPastOtherFiles`), told by the repository found there since the start, so there not where git isn't installed. Mount the folder again, or restore the space beside the wiki and rename its folder into place in one step: a space whose `.git` is there while its pages are still being copied can't be told from a whole one, and would be served without them. Once its own repository is back the space answers without a restart, from the next call on, or up to a second later where a call just found another `.git` there (`repoBack`). Its own is a `.git` folder (no link, and no file naming another) that git takes for a repository, with a commit at HEAD and the first commit `.zone/repos` names (none for an imported space); with any other the space stays closed, the log saying once which it is (`TestALostStoreIsOpenedByItsOwnRepositoryAlone`). A history rewritten on purpose is taken by a restart, which doesn't compare it. Where git isn't installed, the space answers once the table is read again. Where it was removed on purpose, take the space's line off `.zone/repos`: the space is one never written in then (the next row), and can be deleted for good (`TestAStoreLostStartsAnewOnceItsLineIsOff`) |
| Listed in the settings, no folder and not on `.zone/repos` | Not made yet: the start makes it before it serves (below); until then reads say truthfully that nothing is there, a listing goes on without it, and no page there has a name (`TestAStoreNotMadeYetIsEmptyAndTakesNoWrite`). Where `.zone/repos` can't be read, or lacks even `main/`'s line though `main/` has its repository, whether it had one can't be told: **closed** (below), and nothing is made there (`TestTheMakerAsksTheListOfTheRepositories`) |
| Listed, a link or a file at its place, or on the way (`~/`, `~/<user>/`) | The scan refuses: a start serves no store, its reads answering why; a scan again keeps the table and closes a space that was none of it (below), and the space's store, opened earlier or not, is reached through no link: before every call the pages' router looks at each part of the way from the wiki's folder by `lstat` (`storeWay`), and a link or a file there fails that call ("… is a link or a file, no folder"), never "not there"; a listing that reaches the store fails whole, and an end or a removal of the space is refused before anything is written, the folder linked to untouched (`TestStoreWayRefusesALinkedStore`, `TestStoreWayAStartOverALinkedStore`). Take the link away and put the folder back |
| Has a `.git`, listed in the settings, not on `.zone/repos` (put there by hand, or by a restore of one space) | **Closed** (below): no git runs there, nothing is made over it, every read and write fails; the log says to move the folder out of the wiki's folder, and that `zonewiki space adopt THAT-FOLDER SPACE` then takes its history in; for `main/`, which adopt doesn't take in as main, to take `.zone/repos` back from a backup where the history is the wiki's own, else to move `main/` out (adopted as another space if wanted) and take the wiki's `main/` back |
| Has a `.git`, no space or user lists it | No one's: logged at the start, left as it is |
| Not listed, no `.git` | No one's |

`.zone/repos` is the list of the repositories Zonewiki made, so that a `.git` that anyone else put at a space's place (a repository with a hook or a filter in its config, from a download) is never handed to git: Zonewiki runs no git there until `zonewiki space adopt` has taken it in.
A list that can't be read, or has a line that isn't one of its own, refuses the scan and every making of a repository: never read as empty.
**A closed space** is one the settings list that has something at its place Zonewiki didn't make, or of which can't be told whether it ever had a repository (the list, or a folder of spaces, can't be read): it is in no answer of `Repositories`, so no git runs there, but the pages' router knows it with why (`repos.closed`, written by each scan), so that every read, listing, search, history, draft, upload, move and clone there fails, never as "not there" (`TestAStoreThatCantBeToldIsClosed`).
Who sees the space is told that a part of the wiki couldn't be read; anyone else gets byte for byte what they get for a space that doesn't exist (`TestAClosedSpaceIsSaidToWhoSeesIt`).
Whatever is asked about the whole wiki answers for everyone else as if the space held nothing: a home's folder that can't be listed closes that user's spaces alone, the others are kept, made and served (`TestAUsersFolderThatCantBeListedClosesTheirsAlone`, `TestAUsersFolderThatCantBeListedKeepsWhatWasThere`), and only the wiki's top, `~/` itself or `.zone/repos` failing closes every space that was none of the table; the wiki's size (`storage-max`), the folders of tasks' files, the names of lists that commit messages hide and Settings, Users leave the closed ones out or say it of their own user alone (`TestAClosedStoreIsLeftOutOfWhatIsAskedOfAllTogether`, `TestAClosedStoreHidesNoListNameMore`, `TestAClosedHomeIsUnreadInItsUsersRowAlone`).
Whether a commit names someone (a sign-up) is asked without one that is known never to have had a repository, something else lying at its place (`router.ErrNotOurs`); one that can't be told, or that is lost, still answers that it may (`TestTheWholeWikisHistoryIsToldWithoutAnothersRepository`).
Once the cause is mended, the next reading of the table takes it back: a change of the users or spaces, `zonewiki space adopt` or another change of `.zone/repos`, or a restart.
Nothing looks at the disk for it by itself, and the log line that says which spaces are closed says so too.
A missing list means none made.
An import writes it for the repositories it brought that its settings list; the maker puts a space on it right before its folder is renamed into place, never where the list has a line of that space already.

**A space's repository is made together with the space**, by the server alone (`MakeStores`, `MakeStore`): after every change of the users or spaces that takes effect, a hand edit's and a command's too, after a deletion for good, and at the start before it serves, it makes what the settings list and the table lacks, homes of viewers and closed spaces included, up to four side by side.
Who makes a space, a private space or a user in the browser, or signs up, is answered once that one's repository is there; nobody waits for the repositories of another's change, but the request whose look takes a hand edit up waits for all it brings.
A command on the host makes none (`zonewiki user add`, `space add`; `space adopt` brings its own): the running server makes it at its next look, else the next start does.
One that can't be made (a full disk) is said in the log, the space or user stays, and the others are made all the same (`TestAHomeThatFailsHoldsNoOtherBack`); the next change that takes effect and the next start try again.
After ten failures in a row a round ends, and the log says how many it left (`TestARoundThatMakesNothingEnds`); one store at a time is put in place, so a change of the settings file has its turn during a round (`TestAChangeOfTheSettingsHasItsTurnInARound`).
Nothing is made where the list, the spaces' files or an open deletion can't be read, for a space whose own file can't be read, nor over anything at the place or through a link on the way (`TestWhatCantBeToldIsNeverMakeIt`, `TestNothingIsMadeOverWhatIsThere`).
A repository is put in place and into the table under one hold of the settings lock, shared, which a deletion for good holds alone, once asked under it whether the space is still one: a space deleted meanwhile never comes back (`TestASpaceErasedBeforeItIsPlacedStaysGone`, `TestADeletionWaitsUntilAPlacedStoreIsInTheTable`).
A scan of the stores waits for the same, so it never says that a store being made is lost or found (`TestAScanBesideAMakingSaysNeitherGoneNorFound`).
No write makes one: where a space has none yet all the same, a landing there, or a move or another change one of whose files lies there, is refused before anything is written and leaves no folder (`storeFor`, `router.ErrNotMade`, `TestNoWriteMakesAStore`).
Who may write there reads, for a store not made yet and for a closed one: "Nothing was written: a space this change writes in can't be written to right now. Ask whoever runs this wiki to look at Zonewiki's log, which says why.", a conflict at every door that comes as far as the landing, a tool's answer to an assistant; the store and why are in the log alone (`pagefiles.StoreAway`, `awayRefused`, `TestDoorsSayAStoreNotMade`, `TestDoorsSayAHomeNotMade`).
In a closed space a task's write is refused before that, as its lists can't be read (503, the task API's own words; New list… too: `TestDoorsSayAClosedStore`).
Who isn't in the space reads what they read for a space that isn't there (`TestAnOutsiderReadsNothingOfAStoreNotMade`).
The doors refuse a page there before: its name can't be judged, and who sees the space is told that a part of the wiki couldn't be read (`TestUnmadeStoresPageUnjudged`, `TestUnmadeDoorsTakeNoPage`); who doesn't is told what they are for a space that isn't there (`TestAWriteToAnUnseenPlaceIsRefusedAlike`, `TestUnmadeDoorsUploadIsRefused`).
A user added while Zonewiki runs has My tasks' tabs, written in their home: whoever's round makes a home gives them once it ends, a change of the users or spaces, the second try of the request that added the user, or a deletion for good (`HomesMade`, called with none of the maker's locks held: `TestHomesMadeFollowsAMadeHome`, `TestAUserAddedHasTheirTabs`, `TestAUserAddedBesideAnothersRoundHasTheirTabs`, `TestAHomeMadeByASpacesRoundHasItsTabs`, `TestAHomeMadeByTheSecondTryHasItsTabs`, `TestAHomeMadeByADeletionHasItsTabs`).
The start gives them itself, later, once drafts an earlier run left are kept (`MakeReady`); a change of the settings still gives them to a user whose home was there before (one enabled again, a viewer made an editor).
A read there says that nothing is there only where the place is empty: a folder or file already at the place, a link on the way, or a registry that can't be read is an error, before the table is read again too, so an upload over a file put there by hand is refused and kept as it is, and a user's visit of `/private` over a stray folder at a home not made yet fails, logged, and makes nothing (`TestAReadOfAStoreNotListedFailsClosed`, `TestARegistryThatCantTellIsNeverNotThere`, `TestUnmadeDoorsUploadKeepsAHandFile`, `TestUnmadeDoorsStrayFolderAtAHome`).
The repository is made in a folder in `.zone/tmp/` (one commit by Zonewiki, "Start this space's history", its key in a trailer), synced whole where `ZONE_SYNC` is on (`atomicfile.SyncTree`: `git init` syncs neither `HEAD` nor `config`), then put on `.zone/repos` with its first commit and renamed into place, its parent synced, and only then is a space (`putInPlace`).
A rename that fails takes the line off again.
The next start finishes what a stop left, before it judges any space as gone (`finishTemps`): a temp folder whose line isn't on the list, its first commit included, is taken away, and one whose line is there is renamed into place.
A folder no longer needed that can't be removed is left, said in the log, and the start goes on; one still needed that can't be finished stops it only where it is `main/`'s.
`main/`'s stops it too while the folder left still holds its line and its repository: a later start could put that in the place of a `main/` that is away.
Where something has come to the place since, git is asked whether it holds the space's first commit: if so (a copy of the wiki made between the two steps) the line stays; if not, or where it can't be judged, the line is taken off and the folder judged as any other, a `.git` as one Zonewiki didn't make. The log says how the line goes back where the folder is the space's own after all.
A temp folder of `zonewiki space adopt` (`adopt-*`) is finished or taken away the same way, but only by whoever holds adopt's lock, `.zone/adopt.lock` (`AdoptLockPath`), since an adopt may run beside a server's start: where another holds the lock, or it can't be had, the start leaves the folder, logs it and goes on (`TestFinishAdopts…`). What a cut-off adopt put in place still lacks its space's file, so no one reads it, and no space of the name is made (`keyHeld`): the log says that the same command, run again, finishes it.
Of both kinds only a folder named as Zonewiki names them, `store-` or `adopt-` and then digits alone, or as 0.9.0 named one it made (`store-write-` or `store-start-`, the digest of its key, digits), is finished or taken away; any other in `.zone/tmp/` stays as it is (`TestFinishTempsLeavesOtherNames`).
A space made without git has no first commit to tell it from an older one whose disk is away: its line stays whatever is at the place. With nothing there the space stays closed until its line is taken out of `.zone/repos` by hand, only `main/` is put in place all the same; what somebody put there since, before the next start, is served as the space.
A store is never put in place through a link, nor does git look through one: with a link or a file on the way (`storeWay`) none is made, and the start leaves the temp folder and the line until it is moved away.
A temp folder that can't be read or finished is left and logged; only `main/`'s stops the start, and one that can't be read while `main/` isn't there, as it may be `main/`'s.
A folder that Zonewiki 0.9.0 renamed into place and was stopped before it listed counts as one Zonewiki didn't make; the log names it and says that it may be moved away.
A folder that is already at the place is judged by reading the table again and never renamed over.

### Pages and files by name in a store

The rules are A page is the file its name says in `docs/spec/security.md`; this is how each store keeps them, and what the code above it asks.
Content, access, the web, the MCP tools and news read a page's text and list the pages through the store (`Access.PageStore`, `Content.PageText`, `PageThere`; `IterPages`, which search, the backlinks and the page lists read), which holds every name to `SafeSlug`'s rules.

| Asked | Answer |
|---|---|
| `SafePath` | The page's file, by the name's rules and the store's judgement of the path (`PagePath`); none where either refuses |
| `PageNamed` | Whether it is a page's name, by the same two; a store that keeps no page as a file (`storage.ErrNoFile`, the SQLite store) is no refusal of the name, any other refusal of the store is |
| `PagePathKey` (`go/internal/access/pagepaths.go`) | The path a write names the page by: `SafePath`'s file on git, else the path its name has in the wiki's root (`WikiRoot`, as the guide checks name what a guide pulls in); "" where `PageNamed` refuses the name |
| `PageThere`, `PageText`, `storage.Exists` | Whether the page is there, and its text; an error where the store couldn't tell |

Where `PagePathKey` gives a write no path, `pathUnjudged` says why, a file in the way included.

**Files** (`fileOK`, the store's `NameRules.File`): the store takes what `SafeSlug` takes (a file put in a page's folder by hand), an upload and a task file.
An upload is a file directly in one of the uploads' folders (`place.UploadFolderGlobs`, each `*` a name a page's folder may have and no `~`), under a name an upload may have (`pagefiles.UploadNamed`: no leading `.`, so no temp file or staged copy).
A task file is an owner's `tasks.json`, `closed.json`, `closed-YYYY-MM.json` or `lists.json` in their `_tasks` folder, the first three in a list's folder there too (`taskfiles.TaskRel`).
Nothing else in a `_` or `.` folder is taken.
It says what the store may name, not who may write there: `~/<user>/<folder>/_assets` is an upload's folder whether `<folder>` is a private space or a page's folder, and the checks above the store decide.
An upload is read by `OpenUpload` and `StatUpload` (`Files.Open`, `Stat`), which judge the way to it a part at a time and open it through no link, so a link swapped in after the name was judged is not followed either.
Every writer lands the file as a write of its own (an upload, an import's file, a move's copy, an undo's), whose path the store judges the same way.

**Parts of the wiki.**
Where a store can't be listed the stores after it are still asked (`Router.fanOut`), and what is shown to a user is completed from the places they see alone, each listed by itself (`ListedAround`, `Req.listSeen`, `Req.ShownStats`).
What is made for every asker at once lists each part by itself where the whole can't be (`Req.StatsApart`, `Req.PagesApart`, `Access.ByParts`), a part that failed `access.Unlisted`; the log names the store and the cause once, again when the cause changes or it answered in between (`oplog.Said`).
An entry a listing skips is a `storage.Skipped` (`storage.OnlyPagesSkipped`: none of them a folder; `storage.UnreadPages`: a page's text among them); `PartPages` names the parts that skipped one, `SeenPagesStrict` is an error over a skipped folder, `FolderUse` over one the store can't list.
A seen store is read whole, as each of its pages is in the one space asked.

#### Names in the git store

The store reads a file through no link: one on the way to it (to a folder, a file or nothing, or a chain of them), there or not, or at its place is an error to Stat, Open and List, never "not there", so a write by its path is refused rather than led into another folder.
It reads only the file it looked at (`os.SameFile` of the open file and its look, the open not following a link), and looks again when the file changed between the two.
On Linux it opens a page's file from the store's folder through no link on the way, so no folder there is swapped for one: in one call (`openat2` with `RESOLVE_NO_SYMLINKS`), or, where the kernel or a sandbox refuses that call or renames keep racing it, a folder at a time (`openat` with `O_NOFOLLOW`).
Elsewhere only the file's own look holds.
The listing of the pages opens each folder the same way (elsewhere it looks afterwards whether a link led to it): one swapped for a link after its own folder was read is skipped and named, never gone through (`TestTheReadAheadWalkMeetsChanges`).
A name through a file is not there, with `ENOTDIR` beside it.

A space's folder is its store's root, which judges only the way below it.
So the pages' router judges the way above it, from the wiki's folder (which may itself be a link) to the space's folder (`garden`; `~`, `~/alice`, `~/alice/home`), by `lstat`, before every call it hands to that store, one opened earlier too (`Router.Store`, `WithWay`: `storeWay`, the walk shared with the maker's `unmadeWay`).
A link or a file at any part fails the call, never as "not there": a read, a listing (whole), the wiki's size and a landing are refused, a landing of files on disk by their paths too (`landPaths` asks `storeWay` itself), and an end or a removal of a space whose folder is a link deletes nothing of the folder linked to.
The link is neither followed nor resolved, and the store stays opened for when it is taken away.
Left open: a link put there between that look and git's own write (the window the store's look below its root has too), and a `.git` that is a link.

#### Names in the SQLite store

No page has a file, so the doors go by the page's name or its key, and the rules hold as on git:

- **Reading**: a new page's empty editor only where the store says the page isn't there, else a save would write over its text. A draft left in conflict is kept by the page's name, so it is offered on that page's editor to its own user. The history names the page `<slug>.md` all the same, and is that of the page there, not of a page deleted; its changes not committed are none (404).
- **Writing**: a page is changed, deleted, set aside, made, restored (a version or a deleted page), renamed (its links following), its change undone, a private home made, a note made, appended or moved into the wiki, an import landed (its home made first), a link relinked or pointed into its space, by its name. A new page lands only where the store finds none at the landing: one made meanwhile is refused as there, never written over. A viewer is told a page is read-only, and a new page is offered in a private space too (`SharedNewOffer`).
- **Guides**: a page a space's guide pulls in is a guide's page there too (`GuidePage` by the page's key), so who writes the space but not its guides doesn't change it, nor commits a guide's text not yet in a version (`MayCommit` in `go/internal/pages/merge.go`, which the web asks too). A move's early guide check (`MovePullsRefused`, before the move's question) asks the pages' keys.
- **A name through a file**: the store keeps paths as keys, so it looks up the folders on the way, only where no entry is, and a failed lookup is an error, never "nothing in the way". Its `PagePath` answers `ENOTDIR`, not `ErrNoFile`, so `PageNamed` refuses the name as git's `SafePath` does.
- **The places an asker sees** are those the settings name (`seenByName`), so a damaged row of another's is never come to; where the spaces' files can't be listed it is an error, never only the places that can be told.
- **The Users tab** says, on both stores, that a user's private pages stay where the store's `Folders` lists their folder: one holding nothing has none.

### Adopting a repository

`zonewiki space adopt SOURCE SPACE [+ENTRY…]` makes the history of a git repository outside the wiki's folder a space of the wiki in `ZONE_DATA` (`go/adopt.go`, `go/internal/adopt`):

```
zonewiki space adopt /srv/notes dev +anna:owns --dry-run
zonewiki space adopt /srv/notes dev +anna:owns
```

In a container the source is mounted for the one run, read-only if you like; the container's user has to be able to read it.
Never mount a folder that holds the wiki's folder or lies in it: Zonewiki can't see that there (SOURCE, below).
`./run.sh space adopt` mounts only the wiki's folder, so run compose yourself, beside its files:

```
docker compose run --rm -v /srv/notes:/source:ro zonewiki /app/zonewiki space adopt /source dev +anna:owns
```

- **The prebuilt image**: the line as it stands, with `ZONE_UID` and `ZONE_GID` in `.env` (both 0 with rootless docker). `run.sh` fills them in for its own runs only; without them compose stops with "required variable ZONE_UID is missing".
- **A checkout** that `run.sh` runs: `docker compose -f compose.build.yaml run …`, for the image built there and not the released one; `ZONE_UID` and `ZONE_GID` in `.env` where yours aren't 1000 (both 0 with rootless docker).
- **Rootless podman**: `podman compose -f compose.yaml -f compose.podman.yaml run …`, in a checkout `compose.build.yaml` in place of `compose.yaml`; the IDs as in the two cases above.

What the command is given:

- **SOURCE** is the folder that holds the `.git`. It is only read, no git runs in it, and it stays as it is. One inside the wiki's folder is refused (move it out first), and so are one around the wiki's folder and a link.
  In a container Zonewiki can't see where a mounted folder lies on the host, so there it refuses neither of the first two: don't mount one that holds the wiki's folder or lies in it. A history that tracks the wiki's own files (`.zone/config` with its password hashes, private pages) would become readable to the space's people.
- **SPACE** is a made space (`dev`, with its entries, one of them owning, and `--title TEXT`), a user's private space (`~/alice/journal`, with `--title` too) or a user's personal space (`~/alice/home`). The last two take no entries: they are that user's alone.
  A start makes the personal space of every admin and editor who can sign in, not a viewer's, so theirs is nearly always there and has to be moved away first (What is refused, below).
- It is the git store's. The wiki is in format 4 and named: a user is there and Zonewiki was started since. Zonewiki may run meanwhile, and takes the space up without a restart.

**What is taken** is the last commit of the branch the source's `HEAD` names, with every commit before it; on top Zonewiki puts one commit of its own.
Everything else stays behind in the source: files not committed (those its `.gitignore` names too, which a plain `git add` passes over), other branches, tags, the repository's config and hooks, and what a filter, `ident` or a sparse checkout changed in the working tree.
Zonewiki doesn't look whether there is any of it, and the report says so: commit first what should come along.
There is no copy of the source in the wiki's folder: keep the source as long as you may want it.

**Who reads it**: the space's people read the whole history, every version of every file, those gone since too, and each author's name and address.
A run says that before it puts anything in place, with the files the space keeps but never shows and the pages whose links led by `/` now name a space.
`--dry-run` ends there and changes nothing; `--json` says the summary as one object.

**What is refused**, each reason on a line `refused: WORD: …`, nothing adopted (exit 3):

| Refused | Why, or what to do |
|---------|--------------------|
| The name is taken: a space or its file, something at its place in any case of the name, a line on `.zone/repos` | With Zonewiki stopped, move what lies there (a space's file too) out of the wiki's folder and take its line out of `.zone/repos`; or take another name (a run cut off before: below). A personal space's folder holds that user's pages and tasks: look into it first |
| `HEAD` names no branch, or one without a commit | Check out the branch to adopt |
| `.git` is a file or a link (a linked worktree's, a submodule's), has linked worktrees, or holds a link or a special file | Adopt the repository's own folder |
| Borrowed objects (`alternates`), replace refs, grafts, a shallow or partial clone, a damaged object, SHA-256 objects | The history isn't whole or isn't what it says: adopt a full clone |
| In the last commit: submodules, symlinks, a name at the top that Zonewiki keeps for itself, two paths that differ only in case, a `.gitattributes` with a filter, an encoding, `ident` or a line ending | Commit without them first |
| A commit by a user of a Zonewiki (`…@zone`) | This wiki's users aren't known to be the same people |
| Less free room than three times the source's `.git/objects`; the space's place on another mount than `.zone/tmp` | |

**How it is taken**: no git runs in the source or on it, whatever its `.git/config` says (a filter, `core.worktree`: never read).
Its objects are copied, never linked, and the branch laid out in a repository of its own, without the source's config, hooks, `info/` or index (`MakeSkeleton` in `go/internal/adopt`); from there it is fetched into one Zonewiki makes.
The source is opened once, and the checks and the copy read the folder that was opened (`os.Root`), so one swapped for a link meanwhile, itself or a folder on its way, gives nobody another's repository; its head is read once too, so a commit made meanwhile isn't taken.

**After a stop**: what a run does, in order, is a temp folder in `.zone/tmp/`, the space's line on `.zone/repos`, the rename into the space's place, the space's file (the last three under the settings lock).
Until that file is there no one reads a made or private space, and no other of its name is made.
The exit code says where it stopped, and the way on is always the same command again:

| Exit | The wiki | What to do |
|------|----------|------------|
| 0 | the space is there (or nothing refuses the dry run) | |
| 1 | nothing changed: the wiki can't be opened | what the message says |
| 2 | nothing changed: the arguments are wrong | |
| 3 | nothing adopted: refused | what each line says |
| 4 | nothing changed: stopped before the line on the list | run it again |
| 5 | the name is held, and nobody reads a made or private space yet | run the same command again, which finishes it, once a file laid by hand at the space's file's name meanwhile is moved away (the message says so) |

A run that was killed is one of the last two: the next start, or the next run, takes its temp folder away, or puts the repository in place where its line was written (A repository per space, above).
Killed once the space's file was written, it was done: the next run is refused, as the space is there.
A personal space has no file, so it is its user's as soon as it is in place; a second run then says that it is adopted.

A second run finishes only what is the source's and nothing else (`Store.AdoptedHead`), as the people it names would read whatever lies there. A graft or a forged commit-graph in the space's `.git` doesn't change which commit that is. Else it is refused (exit 3) and names the way out:

- **The source has another last commit** than the one adopted: give a clone of the source set to that commit, or begin anew (below).
- **The space's folder holds files its last commit doesn't**, ignored ones too: move them out of the wiki's folder, then run it again.
- **Files of its last commit are changed or missing**: begin anew, as moving files can't mend that.
- **The space was written in since** (a personal space, or one whose file was lost long ago): it is adopted already. To adopt in its place all the same, begin anew.

For a personal space every refusal but the first says before its way out that nothing needs doing if an earlier adopt put the space there and its pages and their history are as they should be: a start or its user may have written there since, and beginning anew would move a good space away.
For a made or private space every refusal but the first ends with the other case: if this is no adopt cut off but a space that lost its file, that file comes back from a backup instead.

To begin anew: stop Zonewiki, move the space's folder out of the wiki's folder, take its line out of `.zone/repos`, adopt again. Move it away, never delete it: someone may have written there.

Tests: `TestAdoptPutsInPlace`, `TestAdoptOrder`, `TestAdoptKilledAtEachPoint`, `TestAdoptSecondRunOnlyOfItsSource`, `TestAdoptDryRunTouchesNothing` and `TestAdoptStageRefusals` in `go`, `TestAdoptFolderRefusals` in `go/internal/adopt`, `tests/test_adopt.py`.
What an adopt by Zonewiki 0.9.0 left is another matter (An adopt 0.9.0 left, below).

### The start's refusals

A start reads and refuses before it writes: it loads the settings, takes the folder's lock (One Zonewiki per folder, above), and only then reads the format and the folder (`OpenFolder`, `StartFromSettings`; no `_assets/` is made at the root any more).
A refusal leaves the folder as it was, except that the start drops the temp files of a format-file write a kill cut off.
Each says what to do; the commands (`user`, `group`, `space`, `config`, `export`, `eval`) give the format's answers too, before they read or write anything (`store.FormatRefusalIn`: as they take the folder, and the settings commands again under the settings lock), and `import` into an empty folder, `version`, `help`, `health` and `licenses` run on a folder the start refuses.

| The start finds | It stops and says | The admin |
|---|---|---|
| The folder's lock held | "another Zonewiki is running on …" (a second Zonewiki, an import, or 0.9's `zonewiki format` holds it) | Stops that one first |
| A change to format 4 that began and didn't finish (its journal or its stage is there, whatever the format files say) | "a change of the wiki to format 4 began and didn't finish (… is there): finish it with Zonewiki 0.9's zonewiki format, then start this Zonewiki"; format 4 with the stage and no journal: "restore the snapshot taken before it"; a format below 4 beside `.zone/archive/before-format-4/`: write 4 into `.zone/format`, or restore the whole wiki from one backup (`formatUnfinishedIn`; `TestFormatRefusalOneCheck`) | Finishes it with 0.9, or restores (A wiki from before format 4, below) |
| Format 3 | "this wiki's files are in format 3, and this Zonewiki serves format 4 only: stop the Zonewiki that serves it, if one does, take a snapshot of its folder and run Zonewiki 0.9's zonewiki format on it first" (`formatNotServed`) | Does that (A wiki from before format 4, below) |
| Format 1 or 2, or no format file with a `.zone/secret_key` or a `.zone/imported` | "from Zonewiki 0.8 or older: this release doesn't open such a wiki, and there is no upgrade: it runs on with Zonewiki 0.8", and that an archive of it is no way in either; without the file, also to restore it where it was lost (`formatNotServed`) | Runs it on with 0.8, whose files the refusal leaves as they were |
| `.zone/adopt.json` is there (or can't be looked for): Zonewiki 0.9.0 was cut off in an adopt | "an adopt by Zonewiki 0.9.0 was cut off … with Zonewiki 0.9.0, run `zonewiki space adopt` again with that key, the entries (each with a +) and the title that file says, then start this one" (`AdoptCutOffIn`; every command that opens the wiki, `TestStartRefusesCutAdopt`) | Does that, or finishes it by hand (An adopt 0.9.0 left, below) |
| 0.8's journal of its move into `spaces/` (`.zone/spaces-move.json`), whatever the format | "was cut off … only Zonewiki 0.8 finishes it", and that there is no upgrade (`cutOffMove`) | Starts 0.8, which finishes the move and runs the wiki on |
| A newer format | "which a newer Zonewiki wrote … start the newer Zonewiki" | Starts that one, or restores |
| No format file and files in the folder | "holds files (…) but isn't a wiki yet": `--init` makes it one (A new wiki, above), a wiki of an older Zonewiki has no upgrade | Decides which it is |
| `.zone/format` and the root `.zone-format` saying two numbers | "are both there and both say a format", and which one to put right (The data format, above) | Does so |
| No `.zone/format`, and the root `.zone-format` (the guard) saying `4` | "it was lost. Restore .zone from a backup, or write 4 into .zone/format" | Does one of them |
| `.zone/format` saying less than 4, and no root `.zone-format` | "which no Zonewiki writes there … Restore both files from a backup, then start again" (`formatFileAlone`) | Restores them |
| A format file that is empty or says no number (the root `.zone-format` where `.zone/format` doesn't say `4`) | "take it back from a backup or, if no newer Zonewiki ran on this wiki, write the format into it again" | Does one of them |
| `.zone/format` saying `4`, and a guard that is a link or a folder, is empty or says no number | "put a plain file saying 4 in the place of …/.zone-format, then start again" | Does so |
| No format file, and a space's repository there (`main/.git` on `.zone/repos`, or a home under `~/`, which the list never names) | "put the format file back (it says 4) rather than start the wiki as one store" | Writes `4` into the format file, or restores |
| No format file, and a store's repository there that isn't on `.zone/repos` (or no list at all) | For `main/.git`, what `--init` says of it (A new wiki, above): move `main/.git` out (`--init` makes the files main's first commit), or move `main/` out and adopt it as a made space; for another store, what the log says of a closed space (move the folder out of the wiki's, from where `zonewiki space adopt` takes its history in); never to write 4, which would serve the person's own repository as the space's. A list that can't be read is said so | Moves the repository out, or restores |
| A `.git` at the root, no format file | "has a git repository at its root and isn't a wiki yet": and the files beside it, where there are some: names `zonewiki space adopt` (to make it a space of a wiki in another folder), that an older wiki (a clone of one) has no upgrade, else to set `ZONE_DATA` elsewhere; `--init` does not take it in, and isn't named | Adopts it into a wiki elsewhere, or sets `ZONE_DATA` |
| A `.git` at the root of a format 4 wiki | "no repository holds another": move the root's repository away | Moves it (it is no space's) |
| Format 4, the settings name no user, and the format file says `4`, or `~/` or a made space's folder is there | "the users' file is lost": restore `.zone/config` from a backup, or add a user (`zonewiki user add NAME`, which ends every connection and link from before). Where the format file says `4 unnamed`, adding one is named only if the naming would take it (Naming a wiki, below); else restore `.zone/` whole, and why no user can be added is said. Only where the format file says `4`, `main/` alone is there and on `.zone/repos`, `.zone` holds no `spaces/`, `spaces.log`, `grants`, `links` or `removed-users`, and the history was read and names no user, also: if the wiki never had a user, write `4 unnamed` into `.zone/format` (whoever opens it first then makes its first user) | Restores the settings, or adds a user |
| `4 unnamed`, `main/` not made yet, and files at the top or in `main/` | Names them (or `main/`, an empty one too), and `--init`, which makes them the main space's (A new wiki, above) | Starts it with `--init`, or moves them out |
| `4 unnamed`, or no format file with `--init`, and `main/` on `.zone/repos` but gone or without its `.git` | "isn't there or has no history": take `main/` back, whole, from a backup or where it was moved | Restores `main/` |
| `4 unnamed`, and `main/` there without its `.git`, its line in `.zone/repos` naming no first commit | "has no history": both ways it can have come to that, as nothing on disk tells them apart. Made where git wasn't installed, it never had one: take main's line out of `.zone/repos` and start with `--init`, which makes its files the first commit. Made with git, it is lost: take `main/` back from a backup | Knows which it was |
| `4 unnamed`, `~/` there, and no `main/` made or listed | "the users' file is lost", or with users in the settings that `main/` and `.zone/repos` are: never `--init`, which doesn't move users' pages | Restores them |
| A SQLite build (`ZONE_STORE=sqlite`) on a format 4 wiki or a new one | "which this build's store doesn't keep (it keeps a wiki whole): start the build with the git store on it"; a git build on a folder with `wiki.db` is refused as before (The SQLite store, above) | Starts the git build |
| A folder, or the format file, that can't be listed or read | Says which and that it can't be told what the wiki is; never taken for new | Makes it readable |
| Format 4, named, and no `main/` | "main/ is missing … which always has the main space's repository there": take `main/` back from a backup or where it was moved (a wiki is named only once `main/` is made, so it was lost) | Restores `main/` |
| `.zone/tmp` that is a link or a file | "isn't a folder"; the start finishes and removes no temp folder through it | Replaces it with a folder |
| `.zone/repos` unreadable or malformed | Refuses the scan (A repository per space, above) | Mends it |

Not a refusal: a listed space with no repository fails alone; a root entry that is no space's place, and a repository no space lists, are said in the log and left as they are (A repository per space, above).

#### An adopt 0.9.0 left

Zonewiki 0.9.0 kept a journal of a running adopt, `.zone/adopt.json`, and moved the adopted folder into `.zone/archive/adopted/`.
Cut off in between, that folder may lie in the archive alone, so nothing may be made, written or deleted at its key: a start refuses, and changes nothing, while `adopt.json` is there.
The best way is 0.9.0's own: run its `zonewiki space adopt` again with the key, the entries (each with a `+`: `+alice:owns`) and the title (`--title`) that `adopt.json` says, which finishes the adopt, then start this release.
By hand, with Zonewiki stopped and a copy of the whole folder taken first, `key` in `adopt.json` says which space it is:

1. The adopt is finished where a made or private space has its file (`.zone/spaces/dev`, `.zone/spaces/~alice/journal`).
   A personal space (`~/alice/home`) never has one: it is finished where its line in `.zone/repos` says `adopt` and its folder is there.
   Then only move `.zone/adopt.json` and `.zone/adopt/` out of the wiki's folder, and start.
   In doubt it isn't finished: where nothing lies at the space's place, never move only these two, as the archive may hold the only copy, and a new space of that name deleted for good would take it along.
2. Else the folder as it was is the one `archive` in `adopt.json` names, or, where nothing is there, the one at the space's place.
   Move it out of the wiki's folder.
3. Move away whatever is still at the space's place, take the space's line, if it has one, out of `.zone/repos`, and move `.zone/adopt.json` and `.zone/adopt/` out too.
4. Before Zonewiki is started again (a start would make a personal space anew), adopt the folder of step 2 from where it is now (Adopting a repository, above), with the entries, each with a `+`, and the title that `adopt.json` says.

What 0.9.0 left, by how far it had come, and which step finishes it (`TestAdopt090CutOffFinishedByHand`):

| Cut off | `step` in `adopt.json` | The folder as it was | At the space's place | By hand |
|---------|------------------------|----------------------|----------------------|---------|
| in its stage | `stage` | at the space's place | the folder itself | 2 to 4 |
| in its switch, before the first rename | `switch` | at the space's place | the folder itself | 2 to 4 |
| in its switch, later | `switch` | in the archive | nothing, or 0.9.0's copy | 2 to 4 |
| a personal space, its line written | `switch` | in the archive | the space, whole | 1 |
| after the space's file | `switch` | in the archive | the space, whole | 1 |

Move away, never delete, a folder at a space's place: someone may have written there since.

### A wiki from before format 4

This release serves format 4 alone and changes no older wiki.
**Zonewiki 0.9 is the version that changes one**: its `zonewiki format` takes a wiki in format 3 (the whole wiki in one repository, written only by builds between Zonewiki 0.8 and 0.9.0, on hosted wikis) to format 4, and finishes such a change that was cut off.
So for a wiki in format 3:

1. Stop the Zonewiki that serves it, and take a snapshot or a copy of the folder.
2. Run Zonewiki 0.9's `zonewiki format` on it, as that version's documentation says.
3. Start this release.

An archive of one (`zonewiki export`) goes the same way: import it with Zonewiki 0.9, format it there, export it again (An import, below).
A wiki of a published Zonewiki (0.8 or older: format 1, 2 or none) has no upgrade: 0.9 refuses it too, and it runs on with 0.8.

**A change that began and didn't finish** is refused by what it leaves in `.zone` (`formatUnfinishedIn` in `go/internal/store/formatrefusal.go`), whatever the format files say and whatever else is in the folder:
its journal, `.zone/format-journal.json`, there from its first step to its last, whether it can be read or not, or its stage, `.zone/format-stage/`.
In the middle of it the folder can look like one no wiki was ever in, its old entries in the archive and the new ones not yet at their places: it is never taken for a new one.
Where the journal, the stage or the archive can't be looked for, the folder is refused as well.
Format 4 with the stage and no journal is one 0.9 can't finish either: restore the snapshot.
A format below 4 beside `.zone/archive/before-format-4/` is a changed wiki whose format file was lost: the refusal says to write `4` into `.zone/format` where the spaces' folders are repositories of their own, else to restore the whole wiki from one backup (`formatArchiveLeft`); a start there would make a repository at the root over the spaces' own.

### What the change to format 4 left

On a wiki that Zonewiki 0.9 changed, `.zone` holds what no other wiki's does. This release writes none of it:

- **The archive**, `.zone/archive/before-format-4/`, owner-only: the wiki as it was before. `git/` is the old `.git`, a plain repository that git reads without Zonewiki (`git --git-dir .zone/archive/before-format-4/git log`), `tree/` the old root's other entries, `state/` the old `.zone`'s entries but `index/` and the lock files, and `about.json` the facts of the change (the format the wiki had, when, the old head, the version that ran it) and every rename.
  Nothing of it is read, and Zonewiki deletes none of it: who runs the host removes `tree/` once the wiki serves, `git/` too once its history is not wanted.
  Only whether it is there is asked: by the check of the format (above), and as a space is deleted for good, since it may still hold the space's older history (Deleting a space for good in `docs/spec/spaces.md`).
- **The last-change tables**, `.zone/last-change/<store>.json` (What is in .zone/, above), read as long as a page's last commit is the one its repository began with.
- `.zone/redirects`, where 0.9 led the addresses from before format 4 (a line a space: its old folder, a tab, its folder now), and `.zone/format.lock`: nothing reads them any more, and nothing writes or deletes them, so `redirects` still names a space deleted for good. Both may be removed by hand.

### Which writes are synced

Every file Zonewiki writes is written whole: to a temporary file beside it, with its final mode, renamed into place (`atomicfile`), so a killed Zonewiki, a full disk or an upload's lost connection leaves the old file (or none, where there was none) or the new one, never half of one or an empty one.
The temporary file is named after the file (`.<name>.tmp-<n>`, a dot file, which git leaves out: `atomicfile.TempGlob`), or short (`.~.tmp-<n>`, `shortTemp`) where that name would pass the file system's 255 bytes (a name of more than 239 bytes: an upload or an import's file of 240 to 255 bytes is written all the same); a short one names no file, so only the sweep below finds it, never `DropTemps`.
**A start takes away the temporary files a kill left** (`SweepAtStart`, from `MakeReady`, each named in the log), in the folders the start's one walk of the pages goes into (`StartWalk`, the walk that finds the names with a `~`: no walk of its own) and in every uploads' folder (`atomicfile.TempsIn`: `_assets/` in the main space, in a space's or a user's folder, and a task's in `_tasks/<id>/_assets/`), never in a folder reached through a link, nor one in a linked folder; an uploads' folder that can't be read is said in the log and stops no start.
Before that walk it clears `.zone/aside/`, where the git store's landings set aside the old files they overwrite or remove for their take-back (How a page write is made in `docs/spec/rendering.md`): what a stop left there (a private space's file among them) is cleared at start only, never while serving; an entry it can't take away is said in the log and left, and the start goes on. A folder `kept-<n>` (a failed take-back's, which may hold an old file's only copy) is left and said in the log at every start ("… holds old files a failed write couldn't put back: left, to be put back or removed by hand").
It also takes away the packs a git add or repack stopped while writing left (`.git/objects/pack/tmp_pack_*`, as large as they got, which git never removes; `cutPacks`): a regular file last changed before the process started, never in a packs' folder reached through a link, each removal and each failed one said in the log.
It takes away every file whose name is in the writer's own form (`atomicfile.IsTemp`: a dot, a name, `.tmp-`, a number as Zonewiki writes it, `.notes.md.tmp-42`), that is a regular file (a link is neither followed nor removed, nor is a folder), last changed before the process started (a write running now is newer) and that git doesn't track (`storage.UntrackedOf`: not in the newest version nor added to the index; none where git can't be asked).
Git ignores these names (`.git/info/exclude`), so a person's file named so is tracked only when added with `git add -f`, and is otherwise taken away like Zonewiki's own; one in a repository of a person's own inside the wiki (a `.git` in a folder between the wiki's top and the file) is left (`cutTempsInnerRepo`).
Where the wiki has a history (`.git`, a folder or a gitdir file) that git can't be asked about (not on `PATH`, an error), nothing is taken away, said in the log; a wiki without `.git` goes by the name and the time alone.
The task files' own folders (`_tasks/` but its tasks' `_assets/`), `.zone/` and other hidden or `_` folders are not looked in, and a folder a batch's staging made stays when the batch stops early (an empty folder a person made can't be told from it).
With `ZONE_SYNC` on (the default, `Config.Sync`) a content write is on disk before Zonewiki says it is done: the bytes of each page, draft, task file and upload are synced before its rename (`atomicfile.WriteSynced`, `WriteFromSynced`; a file an upload, an import or a move lands is staged and synced in a temporary file beside its place, then put under its name (a move's copies expect their names free, so a name already there is never written over); a write of many pages, an import, writes and syncs all their temporary files first, many at a time, then renames each, `atomicfile.StageSynced`, `StageNew`), the write's folders up to the wiki's top once each, side by side, before git is asked (`Store.Land`, `atomicfile.SyncDirs`; an auto-save's and a tick's too, which ask git nothing; a folder sync the filesystem can't do, `EINVAL` or `ENOTSUP`, fails nothing; any other error of it fails the write before git is asked, kept as a draft).
A file in place already that a landing commits (its `Also`: a draft, one changed by hand) is synced side by side with those folders (`atomicfile.SyncDirsAndFiles`), as git's copy of it isn't.
A save refused as an edit by hand came over the text it had put in place is answered once that edit is synced, its text first, then the folders (`handSynced`), or a power cut could take the edit's rename away and bring the refused text back; one before that sync still can. Where the sync fails the save stays refused, and the log says it.
**A save's commit isn't synced**: its objects and the branch reach the disk when the system writes them (within about half a minute, on XFS and btrfs 40 to 65 seconds by what is known of them, not tested), and what a power cut took of them a start makes up for (A history a power cut broke, below).
A commit of a text that lay there already is synced before a write over it, as the text may be old and the write leaves no other copy: all of `.git` is on disk before anything of the write is placed, else the write is refused and the space's next one syncs again.
Where the text is committed for that write (a hand edit, a draft another left, a moved task's old copy: `Keep` of `storage.Landing`), its commit is synced at once.
Where it is committed by itself (Commit, Commit all, an idle draft's save, **Done** on a text an auto-save had put there), the space's first write after it, of whatever page, syncs it (`KeptUnsynced` of gitstore's `Options`): many such commits cost one sync, and the writes after that none.
The same holds for a write that takes such a text into its own commit (an upload's copy a move finds in place already), and for a text that came by hand while a write was made and went into its commit: once git is done, the write looks again at the files it placed or took away, and where one isn't as it left it, or can't be looked at, the space's next write syncs first.
Git syncs only what it writes in place of something else that is removed after: packs, their indexes and the commit-graph (`core.fsync=pack,derived-metadata,-loose-object,-reference`, passed in git's environment, never written to `.git/config`; not `none,pack`: git passes over `none` in a list).
**The saved note**, `.git/zonewiki-saved` (0600) of each store's repository, says what was saved last, for a repair after a power cut (`go/internal/gitstore/savednote.go`; read by `SavedLines` at a start that checks the space's history, and removed once what it names is committed, with the temp file of a rewrite that a crash cut off: A history a power cut broke, below).
With `ZONE_SYNC` on, each landing that makes a version (never a draft) adds a line under the commit lock, before git is asked: `{"at":<unix seconds>,"head":"<the branch's id before it>","files":{"p.md":[<mtime ns>,<size>],"old.md":null}}`, its files as they lie (`null`: not there; folders and links left out; `head` read from git's files, left out where they don't tell it).
The line is synced side by side with the write's folders (`atomicfile.SyncDirsAndFiles`), and so is `.git`, as nothing else puts the note's name on the disk; one that can't be written or synced fails the save as a failed folder sync does.
Each line that stays is closed by a second: `{"made":"<the commit's id>","parent":"<its first parent, as git names it>"}`, or `{"made":""}` where nothing was to commit or git didn't name the commit in full. A commit whose parent git couldn't say has `unknown` there, a first commit no `parent`: no way back leads past either.
A closing line that can't be written is passed over: a line that isn't closed says that a commit may have been made.
No save waits for the closing line's sync: the server syncs the note in the background once the line is written (`go/internal/store/notesync.go`), one sync at a time for each space, and one more for all the lines closed while it ran.
A kill loses no closing line that was written; a power cut before that sync may, and the start then goes by the branch and its log (A history a power cut broke).
Where the background's sync fails, no save fails and nothing is tried again at once: as Linux reports a failed write once to each open file and may count its bytes as written, the next save, or a change across spaces, first writes the note anew (a synced temp file renamed into place, then `.git` synced; so after any failed sync of the note, remembered in memory alone), and is refused where that fails. The log says so once, and again only after one that succeeded.
The server turns this on as it starts (`KeepNotesSynced`); a command leaves its last closing line to the system.
Before a change across spaces writes anything (a move of pages, folders, lists or tasks, a tag renamed or an undo in several spaces), the note of each space it writes to is synced as it is, once, or written anew where a sync of it failed or one still runs (`MendSaved`, from `beginSequence` in `go/internal/store/intent.go`): a start finishes one cut while its first part was put in place only where the note still has the line that closed the last save before it (A history a power cut broke).
Then every file the change read and rests on (the old copies it takes away, the files it writes over) is synced as found, with the folders that name them, each folder once, also the folder where it found no file (`syncFound` there): a page a person replaced just before by hand may not be on disk yet, and a power cut in the change would bring back its older text, which a start can't tell from a later edit, or a page just deleted by hand.
A file changed after it was read is left as any changed meanwhile.
Where one of these syncs fails the change is refused, nothing written.
The `parent` wins over `head`, which a person's commit or change of branch beside the save can make stale.
A save that fails, or panics, before its commit is made has its line cut out again, synced, so a text whose writer was told that it isn't saved is never in the note; a cut that fails is said beside the save's error.
Over 256 KB the note is synced and renamed to `zonewiki-saved.old` before a line is added, but not over an `.old` last written less than ten minutes ago: the note grows till then.
There is none with `ZONE_SYNC=off`, without a history, or where `.git` is a file naming the repository elsewhere; an export leaves it out.
A start can mend only a history kept in `.git`'s own files. In a space whose `.git` is a file, or that has reftable refs, a shallow or shared clone or a detached `HEAD`, git syncs each commit's objects and the branch itself (`Repo.env` in `go/internal/gitrepo/gitrepo.go`, by the repair's own test of the layout), though not their folders; a start leaves a broken history there as it is and says so. Zonewiki's git makes no reftable repository, whatever the host's git config says.
A repository that is made or brought is synced whole, git's own files (`HEAD`, `config`) too, before it becomes the wiki's (`atomicfile.SyncTree`): a new space's in its stage, one adopted in its stage, `main/`'s that `--init` makes in place before it is put on `.zone/repos`, an import's before the move into place.
A pack or a join of packs has the packs' folder synced before anything it stands for is removed (`Repo.SyncPacks` in `go/internal/gitrepo`), and so has the start's prune; where that fails nothing is removed.
With `ZONE_SYNC=off` none of that is synced: a few syncs less per save, but after a power cut or a crash of the host a page may be old, empty, cut short or missing, and the repository may be left with empty objects.
Zonewiki's own state is never synced but as below (`watch/`, `seen/`, `digest.json`, `usage/`, `wake`, the index files).
Those whose old or cut copy would change who sees what, or break a recovery, are synced: the temporary file before its rename, the folder after (`atomicfile.WriteDurable`):

| File | Why |
|------|-----|
| `spaces/` (the spaces' files, an import's too) | an old copy brings back a member taken off, a lowered role, an ended space |
| `spaces.log`, as an import writes it | an empty main space's file is mended from it at a start |
| `.zone/format`, `.zone-format` | an old number has an older Zonewiki serve a wiki it would misread, a new one without its files has none serve it |
| `unsaved-files.json` | lost, a new task's uploads stay stranded; damaged, they are nobody's and no new task's dialog takes a file, until it is mended or removed |
| `.zone/secret_key` | one a crash left of its full length with zeros would sign the session cookies with a key anyone knows (a key that is short or has a zero byte is never taken: a start makes a new one and writes it over it) |
| `.zone/config`, `grants`, `links`, `signed-out`, `removed-users`, `confirms` (`settingsfile.Write`) | an old copy brings back a removed user, a taken-back grant or link, a signed-out session |
| `_tasks/lists.json` | an old copy gives a list back an owner taken off |
| a task file Zonewiki makes new, with `ZONE_SYNC=off` | an empty one is refused by every write after, until it is mended by hand (with `ZONE_SYNC` on it is synced as a rewrite is, above: its bytes before the rename, its folder once by the write's `Land`) |
| the task files of a write that changes more than one owner's (a task made private, moved to another space) | an old copy keeps the task where those who are no longer to see it read it; each file synced in turn, the new one first, and a file the write removes has its folder synced after (with `ZONE_SYNC` on each file's bytes are synced anyway, and the order is kept by one sync of the written files' folders before the first file loses a task; a write that moves no task, a tag on two owners' tasks, syncs its folders once, in `Land`) |

A user's watch file that is empty (0 bytes, a write a host's crash cut off) is taken for none and written over by the next change, where one with anything else it can't read is kept as it is (Watching pages in `docs/spec/navigation.md`).

### The move into spaces/

Before format 2 a user's private pages were kept in `private/<user>/` and a group's in `groups/<group>/`; now they are in `spaces/~/<user>/` and `spaces/<group>/` (Private pages and Group pages in `docs/spec/users.md`), and `private/` and `groups/` are main-space folders like any other.
Zonewiki 0.8 moved a wiki with users from that layout at its first start: a commit "Move the users' and the groups' folders into spaces/" that wrote format 2 (after "Save N files before moving the folders into spaces/" where a file it took was uncommitted), and right after it "Re-point links, list names and pins to the folders in spaces/" (`repointedAtUpgrade` knows it by that subject).
This release neither moves nor opens a wiki of 0.8 or older: a start refuses format 1 and 2 and a wiki from before the format file whatever its users (`FormatRefusalIn`; The start's refusals), and one where 0.8's journal of a move it began is there (`.zone/spaces-move.json`, `cutOffMove`, asked before the format), which only 0.8 finishes; nothing is written first, and the wiki runs on with 0.8.
A user's commit is one whose author's address is `<name@zone>`, or `<name@leaf>` as Zonewiki wrote it from 2026-10-27 to 10-31 (`usersInHistory`).

What this release still reads of that move, in the history of a wiki a build between 0.8 and this release took on, and other leavings of older builds:

- No undo takes the commit of the links back (`repointedAtUpgrade`): undone, its links would lead where no page is; the move's first commit moved pages within the main space and into `spaces/`, and is refused as any page moved (rename it back); each reader reads them, as any commit, in Zonewiki's words where they don't see all their files.
- What the history holds in `private/` and `groups/`, and what lies there on disk, is the main space's, as any path there (`HistoryPlaceOf`, `PlaceOf`).
- What the history holds in `_tasks/files/` (where every task's files lay before the move, whatever its space) is the main space's past, every version of it (A task's files in `docs/spec/tasks.md`): in a wiki that went through the move, every member of the main space reads there the files the private and the group tasks had before it.
- A wiki an earlier start moved into `spaces/` without its tasks' files (they lie in `_tasks/files/`, the main space's now, and answer no one) keeps them there: no start moves them. An admin moves `<id>/` by hand into `_tasks/files/` of the task's space's folder, and commits it in both repositories, the main space's and that space's: no start does.
- A copy an older Zonewiki's move to another space wrote and didn't put in place (`.moving-<file>` in an uploads' folder, left by a kill or a crash; a move now lands its copies with its pages) is taken away at the next start, named in the log (`DropStagedCopies`).
- Whatever the format, named or not, the start's warnings name each page and folder with a `~` in its name where no page's name may hold one, which Zonewiki doesn't list, open or search (The users' folders are in `spaces/~/` in `docs/spec/users.md`; `StrayMarks`).
- A write of `.zone/format` that a kill cut off before its rename leaves its temp file beside it (`.zone/.format.tmp-<n>`): the next start takes it away first, and says so in the log (`DropFormatTemps`, `atomicfile.DropTemps`), so nothing commits it.

#### Naming a wiki

A new wiki not named yet has a format file saying `4 unnamed`, and its first user names it: no restart is needed, nothing moves, the reload leaves the settings file as it was written, and no commit is made at the root. The naming asks `HadUsersBefore` of every store the wiki may ever have had (each open one, each on `.zone/repos`, each folder at a space's place with a repository, and each folder of a user's space, whether the settings list its space or not), writes the main space's first list and ends the grants and links of a time the wiki had users, as below; its last step takes the word away (the file says `4`).
So a naming a stop, a failed step or a kill cut off anywhere is begun again by the next start, which finds the word and users in the settings (`StartKind`'s `NameNow`): it ends every connection and admin link from before, writes the main space's list only where it is missing, or empty with no line of it in `.zone/spaces.log` (a write of it cut off), and then takes the word away; any other file that can't be read is left as it is, and the main space is no one's until an admin says who is in it; nothing is served before that.
So is the naming of a wiki that ran without users, was stopped, and had its first user added meanwhile.

| `.zone/format` | Users in the settings | The start |
|---|---|---|
| `4 unnamed` | none | Waits for the first user; refused where `~/` or a made space's folder says it had some |
| `4 unnamed` | some | Names it, unless a user's space, its history or `private/` or `groups/` says it had users before, or a space's history is lost, isn't the one Zonewiki made, or can't be read (`HadUsersBefore`) |
| `4` | some | Starts; ends the connections and links of who is no user or admin any more |
| `4` | none | Refused, whatever the folder holds: the users' file is lost |

Restore `.zone/` whole, from one backup: an old `.zone/format` saying `4 unnamed` over a named wiki names it again, which ends its connections.

When the first users come with a change of the settings file while Zonewiki runs (`zonewiki user add`, the first-run page, a hand edit; sign-up needs a user first), the reload names the wiki before the change is in effect (`nameAtReload`, ReloadMu held, never the page lock), as a start names one (`nameWiki`):

- It asks what a start asks (`HadUsersBefore`): a user's commit in the history, or a folder in `private/` or `groups/` that holds a file outside a dot-named part (as a wiki with users kept its pages before spaces), is refused, nothing written, saying the ways out: if the wiki had users, restore `.zone/` whole (for the folders the whole wiki) from one backup; if it had none, rename `private/` and `groups/`. A history that can't be read is refused too, and so is a space whose repository Zonewiki made (its line on `.zone/repos`, whether its settings file is there or not) and that is lost (its `.git` or its folder gone, before the start or while Zonewiki runs; where the line names a first commit, without git installed too), naming the space and the way on; once it is back, the wiki can be named. Who removed a space on purpose takes its line out. So is a repository that lacks the first commit its line names: it is another one, or its history was rewritten. The space's own goes back from a backup; who rewrote the history on purpose stops Zonewiki and writes the first commit it has now (`git -C FOLDER rev-list --max-parents=0 HEAD`; any one, where it prints several) into the line (`TestUnnamedRewrittenHistoryNamedOnceListed`). A repository at a space's place that isn't on the list is refused, whether a space of the name is listed or not, and no git runs in it; so is a list, or a folder of the spaces' folders, that can't be read. Five losses leave nothing to see: a line without a first commit has nothing to compare, so a repository put in place of that space's is judged by its history alone; a space lost together with its line leaves no trace, and so does `main/` lost with its line while Zonewiki runs (a start refuses it); a `~` that is a link to nothing holds no user's space; and without git the empty mount point of a space made without git looks like a space nothing was written in. A folder made by hand at a space's place is refused too, as `.zone/repos` may be older than the space: move it away and start Zonewiki again (while it runs, the stores are looked at again only after a naming). **A user's space says that the wiki had users**, their home or a private one, with git or without: Zonewiki makes none before a wiki is named. One on `.zone/repos` refuses the naming whatever is left of it (restore `.zone/` whole); so does a folder at the place of one that isn't on the list, with a repository or not, until it is moved away, which needs no restart (a stray file there stops nothing). A wiki made without git has no history to lose and is named where no user's space is there. So /setup and `zonewiki user add` followed by a start answer a wiki alike.
- Then the main space's first list (`.zone/spaces/main`, which `zonewiki user add` and the first-run page write before the settings name the first user), the Inbox's shared tasks in `general` (`FileInGeneral`), every connection and admin link from a time the wiki had users ended (`EndGoneUsersGrants`, `EndFormerAdminsLinks`: a sweep that fails stops the naming, as at a start, else a later user of the same name inherited them), and last the format file without the word (`NoteFormat`).
- Only then are the users in effect (`PutInEffect`): no request runs as a user, and no user's commit is made, while the disk says that the wiki is not named.

A step that fails, or a refusal, keeps the settings from before, and the log and `/api/health` say why, as for a settings file with an error (`SettingsFailed`). The naming never writes the settings file. A change made in the browser (the first-run page) is then taken back whole, the first user's section with it, under the settings file's lock (`settingsChangeTakenBack`: a host's change made meanwhile is left as written, and the form says the file may hold the change), and its form says so, the log why (`SettingsRefused`); a hand edit leaves the file as written, and the next start, which asks the same, names the wiki or refuses it with the same words. `zonewiki user add` asks the same question before it writes anything (`NamingRefused`), and refuses with the same words.

One look at the settings file runs at a time, from its read to the settings put in effect.

The start of a new wiki made with users writes the main space's first list (`.zone/spaces/main`, `everyone:writes, admins:owns`) unless there is one.
First users that come while Zonewiki runs get the main space's file the same way.
A named wiki without the spaces' files (one a development build moved, or one put together by hand) is not mended: a folder in `spaces/` without a file is no one's, and nothing guesses a list from a group's name; the start's warnings name each such folder, and a missing main space's file, with what an admin does: on git the folder moved away, or `zonewiki space adopt` where it holds a git repository of one's own, or the file written by hand where Zonewiki made its repository; on SQLite `zonewiki space add NAME --existing-folder` (The commands in `docs/spec/users.md`), or the file written by hand where the name has a past of its own, such as a group's folder before the upgrade.
A named wiki whose settings name no user doesn't start (`StartKind`), and a reload refuses to take its users away: restore the settings file, or add a user on the host.

#### An import

`zonewiki import` takes the archive of a wiki in format 4, a repository per space.
One of a wiki kept whole, one repository at its top, is an older wiki's: it is refused before anything is fetched, the folder left empty (`olderWikiError`, `TestImportRefusesAWikiKeptWhole`), by the format its list says: format 3 is told to import it with Zonewiki 0.9, run its `zonewiki format` there and export it again; format 1, 2 or none, that there is no upgrade and that Zonewiki 0.8's own `zonewiki import` takes the archive; one whose list says no format (or that has no list, as Zonewiki wrote it before the list) is told both, by what its `.zone-format` says.

### A git remote

The setting `git-remote` does nothing: each space is a repository of its own (A repository per space, above), and there is no repository of the wiki to hold a remote.
It is still read, so a settings file that has it starts; the log says "this wiki keeps a repository per space: git-remote is ignored" at each start and when it changes (`sayRemoteIgnored`).
To push a space elsewhere, give its repository a remote with git, as the user Zonewiki runs as: `git -C main remote add origin URL` in the wiki folder, then `git -C main push origin HEAD`, and so for each space.
Zonewiki doesn't push by itself (Backups, below).

### Backups

**Back up the whole data directory** (`ZONE_DATA`): it is the wiki, and there is nothing of it anywhere else.
The simplest backup is a copy of that folder taken while Zonewiki is stopped (`./run.sh down`), or a snapshot of the file system it is on (a NAS's snapshots, ZFS, btrfs).
Zonewiki writes each file whole (a reader never sees half of one), but a copy taken file by file while Zonewiki runs can catch a git commit or a task write half done across files,
or, in the minutes after a start, the prune's packs half replaced (Pruning what nothing reaches), or, whenever packs are made one, neither the old packs nor the joined one (Joining the packs).

- **What git holds**: the pages, the uploads (`_assets/`) and the tasks and their lists (`_tasks/`) of each space, each with its history, in that space's repository (`main/`, `dev/`, `~/<user>/home/`).
  In format 4 each space's repository holds its own (`git -C "$ZONE_DATA/main" push …`, a remote the host adds to it: Zonewiki sets none and doesn't push by itself); a change made on disk and not committed yet is in no commit, and a file git ignores (`.gitignore`) never is: a push or a clone lacks it without a word, a copy of the folder has it. `.zone/repos` is part of `.zone/`, below.
- **What git doesn't hold, and a clone of the remote lacks**: `.zone/`, above all
  `config` (the users, their roles, groups, mail addresses and password hashes, the MCP tokens' hashes and every setting: without it, or emptied, a named wiki, or one whose history has users, won't start, `Store.StartKind`),
  `secret_key` (without it everyone signs in again),
  `grants` (without it every assistant connected through OAuth connects again),
  `links` (without it the open invite and reset links stop working)
  `signed-out` (without it a copy of a cookie signed out works again, until it expires)
  and `removed-users` (without it a stranger could sign up under the name of a user removed whose trace is only there).
  Back these up with the folder; where the git remote is the only copy, keep a copy of `.zone/` beside it.
  A tool that heeds `.gitignore` (git itself, some backup tools) passes over all of `.zone/` without a word: copy that folder with one that doesn't.
  `.zone/spaces/` is who is in each made space and in the main space: without it every made space and the main space are no one's (an export holds it, What an export holds, below).
  They hold password and token hashes and keys: keep the backup as confidential as the wiki (Before you open it up in `docs/spec/security.md`).
- **What can be rebuilt, and needn't be backed up**: `.zone/index/` (Zonewiki builds the search indexes again when they are first needed, which takes a while on a big wiki, and with semantic search embeds every section and task again in the background, which takes longer),
  `.zone/tmp/`, `.zone/imports/`, the lock files, the mark `pruned` (without it the next start prunes), the mark `booted` (without it the next start checks every space's history) and the mark `tasks-checked` (a start without it looks the task files through again and changes nothing that is right).
  Lost, `seen/` shows each user the tasks' news again, `watch/` leaves nobody watching a page and nobody with a mail turned on, `digest.json` has the next morning's mail tell of the last day, `drafts/` loses only a text left in a conflict, `unsaved-files.json` the files pasted in a dialog not saved yet to their uploader (no one opens them), and `queries.jsonl` is a log.
- **Restoring**: put the folder back where `ZONE_DATA` points and start Zonewiki;
  the files must belong to the user Zonewiki runs as, and `.zone/config` and `secret_key` should stay readable by it alone (0600: Zonewiki warns in its log when others may read the settings file).

## Moving a wiki

A wiki moves from one Zonewiki to another in one file: from a computer to a server, from a NAS to the hosted Zonewiki, or back.
`zonewiki export` writes the file, `zonewiki import` makes a wiki from it.
What moves is everything in the wiki's history (pages, uploads, tasks, lists), its users, who sign in as before, and what each of them keeps beside the wiki: the pages they watch, what they have read of those and of the tasks' news, and which mail they want (What each user keeps, below); a backup is the folder itself (Backups, above).

```bash
./run.sh export > my-wiki.tar.gz              # on the machine the wiki is on; Zonewiki may be running
./run.sh import < my-wiki.tar.gz              # on the other one: into an empty wiki folder, Zonewiki stopped
./run.sh config set hosts wiki.example.org    # the names it is opened by there, if any
./run.sh up
```

With the binary: `zonewiki export --output my-wiki.tar.gz` and `ZONE_DATA=/srv/wiki zonewiki import my-wiki.tar.gz`.
The hosted Zonewiki writes the same file (its account page's export) and takes one when a wiki is set up there.

| Command | What it does |
|---------|--------------|
| `zonewiki export` | Writes `zonewiki-YYYY-MM-DD.tar.gz` in the current folder |
| `zonewiki export --output FILE` | Writes FILE; `-` is stdout, which is what `./run.sh export` uses |
| `zonewiki export --work FOLDER` | Puts the export together in FOLDER, not beside FILE (for stdout: not in the wiki's `.zone/`) |
| `zonewiki import FILE` | Makes the wiki in `ZONE_DATA` from FILE; `-` is stdin, which is what `./run.sh import` uses |
| `zonewiki import --max-size SIZE FILE` | Refuses a wiki that would take more than SIZE on disk (`1GB`), its history and its files |
| `zonewiki import --users-only FILE` | Of the settings file, takes the users, the groups, `locale`, `date-format`, `timezone`, `noshare` and `editor` only; a user's mail address comes along not confirmed (Mail addresses in `docs/spec/users.md`) |
| `zonewiki import --work FOLDER FILE` | Unpacks the archive in FOLDER, not in `ZONE_DATA` |

An import's options come before the file.

The export's exit code says whether the archive has all of the wiki, so `zonewiki export --output FILE && …` goes on only where nothing was left out (`leftOutCode` in `go/transfer.go`; `./run.sh export` passes it on):

| Exit | The archive | What to do |
|------|-------------|------------|
| 0 | written, nothing left out: it holds no list of what was left out | |
| 1 | none, or not whole: the export failed, also where something couldn't be read too (`TestExportWithoutAWholeArchiveIsAFailure`), and where the settings as they were copied had a slip an import refuses, or named none of the wiki's users any more (`TestExportWithASlipInTheSettingsCopied`) | what the message says |
| 2 | none: the options are wrong | |
| 3 | written, without what stderr and the list name (The list of what was left out, below) | commit or copy that, or let it go; then delete the old wiki |
| 4 | written whole, with the list, which may not be all: a folder git can't open, a git call that failed, an unsaved text or a user's file that can't be read; also where a 3 would hold too | make it readable and export again |
| any other, such as 130 | none, or not whole: the command was stopped, or `./run.sh` couldn't run it | export again |

### What an export holds

The file is a gzipped tar with one folder, `wiki/`:

- `wiki/.zone/archive.json`, the list of the wiki's git repositories, the archive's first entry: `{"format": 3, "wiki_format": 4, "repos": [{"folder": "main"}]}`: the format of the wiki's files, with `"unnamed": true` beside it where the wiki has no user yet (`.zone/format` says `4 unnamed`; refused beside any other format), and each repository by its folder relative to `ZONE_DATA` : one for each space (`main`, `dev`, `~/alice/home`);
- of each repository listed, a clone at `wiki/<folder>`, its git data in `wiki/<folder>/.git`, with its files checked out: every commit, the branch that is checked out, the tags; no remote;
- `wiki/.zone/config`, the settings file, when the wiki has one: the settings, the users, their roles and groups, and the hashes of passwords and MCP tokens;
- `wiki/.zone/spaces/`, who is in each made space and in the main space (a file a space; not the locks), each user's private spaces' titles (`~<user>/<name>`), and `wiki/.zone/spaces.log`, the changes to them, with the settings file (Who is in each space, below);
- `wiki/NOT-IN-THIS-EXPORT.txt`, only when the export left something out or an import will: what that is (The list of what was left out, below).

So it holds every user's private pages and the password hashes, and is as confidential as the wiki: the command says so, and writes the file for its owner alone (0600).
An export doesn't write over a file that is there.

Unpacked, it is a wiki's folder: whoever leaves Zonewiki has the pages as files and the history as a git repository.

That is format 2 of the archive (`wikiarchive.Format`). Format 1, which Zonewiki wrote before it and the hosted Zonewiki's old export script wrote, has no list and one repository at `wiki/`: an older wiki's, refused (An import, above).
An import takes an archive of a repository for each space, each at a place a space has (`main`, a made space's name, `~/<user>/<space>`, a user's folder only for a user the archive's settings list). A repository anywhere else, or one at the top beside others, is refused, with how many the archive holds, and nothing is written; taking some alone would lose the rest.
An archive holding `wiki/.zone/format`, which no export writes there, is refused with the format it says, or, saying no format, as one whose format can't be read; never imported as an older one.
A list that can't be read (not JSON, a key it doesn't know, no repository, a folder with `..`, a hidden part or twice), of a newer format, naming a folder without a repository in the archive, or leaving out one the archive holds a history in, refuses the archive; keys are taken as written, each once.
A folder of the work tree with what looks like users' files (a page folder's `.zone/watch/` in the history) and no history is no repository: those files are passed by, as the work tree is.

### What each user keeps

Two folders of `.zone/` hold a file a user, with what is theirs alone and not in the wiki's history, and an export takes them along for the users the settings file names.
The archive keeps them a repository, in its folder's `.zone/` (`wiki/<folder>/.zone/watch/`): today the top's, `wiki/.zone/`, read from the wiki's `.zone/` where they have always been.

| In the file | Holds | |
|---|---|---|
| `.zone/watch/<user>.json` | the pages and folders they watch, what they have seen of them, the kinds of mail they turned on, the pages that mention them, the task lists they follow | Watching pages and Mentions on pages in `docs/spec/navigation.md`, Notifications in `docs/spec/users.md`, Following a list in `docs/spec/tasks.md` |
| `.zone/seen/<user>.json` | the tasks whose news they have read | News on your tasks in `docs/spec/tasks.md` |

So after a move a user watches what they watched, old news is not new again, and the mail they ticked is still ticked (it goes out once the address is confirmed where the wiki now is, if the import was made with `--users-only`).
The export leaves out one it can't read and says which in the log (`TestTransferSaysWhichUsersFileItCantRead`), and one over 1 MB, which it names on stderr (`TestExportNamesAUsersFileTooBig`).
An archive without these files (an older export, a wiki nobody watches a page in) imports as before.
The import says "What they watch, have read and want mailed came along (3 users)."

An import doesn't copy such a file: it reads it and writes what it understood (`importedWatch`, `importedSeen` in `go/transferstate.go`), for a user the imported settings have.

| In an archive | The import |
|---|---|
| A file of a name that is no user's | passes it over |
| A file that isn't JSON, or holds nothing to keep | passes it over: that user starts as new |
| A watch that could be no page or folder (`..`, an empty part, a control character), a mention of what could be no page or by what could be no user, a look at what could be no task, a kind of mail Zonewiki doesn't know, any other key | leaves it out, and keeps the rest |
| More than 5,000 watches or looks in one file | keeps the first 5,000 |
| A file over 1 MB | refuses the archive, as a settings file over 4 MB |
| A link or a folder where a file should be, a file of another folder of `.zone/` | not unpacked |

### Who is in each space

An export takes `.zone/spaces/` along, a file a space with its member list and title (the main space's `main`), and `.zone/spaces.log`, the changes to them, with the settings file; a file over 1 MB (the log: over 64 MB) is left out, and the export says so on stderr, but refuses where the file says that its space was deleted for good, or can't be read and may.
In place of the main space's file over 1 MB an empty list (`members =`) comes along, so that the space is no one's where the archive is imported until an admin says who is in it, which the export says too (`TestExportSaysMainsListTooBigClosesIt`); a made space with a repository whose file is left out refuses the export (`spaceFiles.reposKnown`, below).
Where `.zone/spaces/` or a user's folder in it can't be listed (no permission, a link that leads nowhere), or a user's folder or a space's file in it (the main space's too) is a link or can't be read, the export refuses and writes no archive, rather than one without the lists (`TestExportRefusesSpacesFilesItCantList`).
So it does where `.zone/last-change/` (What is in `.zone/`, above), a folder or a file in it is a link or can't be read (`TestExportRefusesALastChangeLink`).
**Closed spaces come along, still closed**, their repositories with them, and the export says how many; of a space deleted for good its file comes along, `ended = erased` and the names of its lists, so that its name stays taken and theirs hidden (`TestClosedSpacesMoveClosed`).
**While a space is being deleted for good, the export refuses**: "A space is being deleted for good. Start Zonewiki once to finish it, then export again."
A move left open only for links elsewhere doesn't stop it, an intent that can't be read does (`Store.SpaceUnderway`, asked before the copy is made and again after it, as Zonewiki may be running; `TestExportRefusesWhileASpaceIsUnderway`).
Nor does it go on where such a change began and ended while the copy was made, or a space was made or got its first page: the spaces the settings list and their lines on `.zone/repos` are read before the repositories are copied and again after the spaces' files (`Store.ListedRepos`), and where they differ it says "The spaces changed while the copy was made (…): export again." (`TestExportRefusesSpacesChangedMeanwhile`).
**A space on `.zone/repos` whose folder isn't there**, closed or open (a disk not mounted, a restore without it), is refused and named: the archive would hold its file without its pages. Who removed the folder on purpose stops Zonewiki and takes the space's line out of `.zone/repos`: the space is then one never written in (its folder put back later is taken in with `zonewiki space adopt`). One never written in is on no line and comes along as its file (`TestExportRefusesASpaceWhoseFolderIsAway`). The refusal is the lost space's own (`goneRepoErr`; A repository per space, above), which says both ways out. One made or moved between the reading of the stores and the look at the list refuses too: export again (`TestExportRefusesASpaceMadeAsItBegins`).
Last the export holds its copy against the import's own check of the repositories and files (`spaceFiles.reposKnown`, below), so it writes no archive an import would refuse for a space's file that is broken, too big or gone, nor for want of a settings file or of users in it: then a made space's repository is refused, and of a wiki of main alone the export says which spaces' files an import leaves out (`TestExportWithoutUsersSaysWhatStaysBehind`).
So after a move every space is its members' as before, the main space too.
Each user's private spaces' files (`.zone/spaces/~<user>/<name>`, Private spaces in `docs/spec/spaces.md`) come along under the same limit, not counted among the spaces: a private space is one again where the wiki moves to, with its title (its folder and pages are in the history anyway).

An import makes a whole wiki and never adds to one, so no space it writes is there before it.
It doesn't copy such a file: it reads it as a start would and writes what it understood (`ImportedSpaceFile` in `go/internal/spaces/spacetransfer.go`), so an imported list is never wider than the archive's file says:

| In an archive | The import |
|---|---|
| A space's file, with settings that name users | writes it anew: its title, archived, listed and ended (`yes` or `private`), and its entries that name a user or a group of the imported settings, `everyone` or `admins` |
| An entry that names no user and no group of the imported settings, or can't be read | leaves it out, and says so: a later user or group of that name is in no space by its name alone |
| Any other file that can't be read, or one of a name no space has | passes it over, and says so: that space is no one's until an admin says who is in it. In place of the main space's it writes an empty list (`members =`), with settings that name no user too: with no file there, the naming of a wiki not named yet would write the main space's first list, and everyone would write in it (`TestTransferUnnamedKeepsMainsBrokenFileClosed`) |
| The file of a space deleted for good (`ended = erased`) | writes that and its `lists` alone, with settings that name no user too: its name stays taken, and its lists' names hidden |
| A repository of such a space, of a made space without its file, or of a private space without its file or with one that can't be read | refuses the archive: whose it is, or whether it is closed, can't be told |
| A file that can't be read and has a line of `ended` (one without a value too) or, a made space's, is empty, no text or cut off before any `key = value`, or whose `lists` can't be read | refuses the archive, whether or not a repository goes with it: passed over, a closed space would be open again, or a deleted one's name free, or its lists' names shown |
| The folder of these files, or a user's in it, that can't be listed; the log of their changes that can't be read | refuses the archive the same way |
| No `spaces.log`, or an empty one, though the archive has the file of a made space not deleted for good or of the main space, one that can't be read too (Zonewiki logs the making of each, so the log was lost, or left out over 64 MB) | takes the archive and says so: "The archive holds no log of the changes to its spaces (.zone/spaces.log): …". Nobody's access differs, as who is in a space, and whether it is closed or deleted, is in its file alone; what is lost is who was put in or taken out before, when and by whom (the changes under **Manage…**). Nothing is said of an archive that rightly has none: of a wiki without users, or with only private spaces or ones deleted for good (`TestImportSaysTheSpacesLogIsMissing`) |
| Settings that name no user | passes every made space's file over, and says so: no one is asked. The main space's it writes as with users, so of its list what names a person is left out, and `everyone`, `admins` and the settings' groups stay: passed over, a wiki not named yet would get the main space's first list when it is named, and everyone would write in it (`TestTransferUnnamedMainsListNeverWider`) |
| The main space's file with an empty list, or one of whose entries none is kept, with users or without | writes it with an empty list, which a naming leaves as it is, and says that the space is no one's until an admin says who is in it. |
| No file of the main space, though the archive's `spaces.log` has a line of it, can't be read to its end or has a line that can't be read, which may be of it (an older Zonewiki's export left the file out over 1 MB) | the same: an empty list, and says so (`TestImportWithoutMainsFile`) |
| No file of the main space, no line of it in the log, and none that can't be read; or no log (missing, over 64 MB, or a link, which isn't unpacked) | writes none. A wiki not named yet gets the main space's first list when it is named, everyone's, and the import says so, and to write the file before the start if there was one: an older export that left one out over 1 MB can't be told from a wiki that had none |
| A line of `spaces.log` that isn't one Zonewiki writes (its time no RFC 3339 one, its `by` neither empty nor a user's name, an entry a member list doesn't read, a name in `came_in` or `left` no user can have, a title no space can have) | leaves it out, and counts it: no forged line says who changed what |
| A private space's file (`~<user>/<name>`) of a user of the imported settings | writes it anew with its title (the name where it has none, or one no space may have) and, where it is closed, `ended = yes`; any other key a space's file has, a member list above all, is left out: a private space lets no one in |
| A private space's file of a user the imported settings don't have | leaves it out, and says so, as an entry naming no one: the user's folder, which the history brings, is no one's, and stays so for a user added later under the name, for whom it takes the space's name |
| Under `.zone/spaces/`, a folder whose name is not `~` and a user's name, a file in it whose name no private space has (`index`, a capital, a temporary file), a file directly named `~<user>`, anything deeper | not unpacked: no such entry makes a made space or writes anywhere else |
| A private space's file that can't be read (an empty one, a key no space's file has), with no line of `ended` and no repository of its own | leaves it out, and says so: its folder is no one's |
| A lock, a link or a folder where a file should be | not unpacked |
| No space's file, in format 2 or later | the import says that every made space and the main space are no one's until an admin says who is in them; an archive in format 0/1, and one of a wiki not named yet, gets the main space's at the first start that names it, and is refused there if it had users (The data format, above) |

The import says "Who is in each space came along (3 spaces)." and "Private spaces came along (2 private spaces)."
What `zonewiki export` and `import` say on the terminal names what was read from files (an entry left out, a folder's name), so a control character in it (an escape that clears the screen or sets the window's title, a byte that is no UTF-8, a character that turns the text's direction) is shown escaped as Go writes it (`\x1b`), never as it is (`oplog.Printable`).

### What stays behind

| Not in the file | So, where the wiki moves to |
|---|---|
| `.zone/secret_key`, `signed-out` | everyone signs in again, with the password they had |
| `.zone/grants` | an assistant connected by signing in connects again (the address changes anyway); a static MCP token works as before |
| `.zone/links` | open invite and reset links don't work |
| `.zone/index/` | search's indexes are built again when first needed |
| `.zone/usage/` | the Usage page counts from nothing |
| `.zone/imports/` | a zip of notes waiting to be imported is uploaded again |
| `.zone/drafts/`, `removed-users`, `queries.jsonl` | a text left in a conflict is gone (the export names each: The list of what was left out, below); a removed user's name is still not a stranger's to sign up with where a private folder, a commit or a task names it (Sign-up in `docs/spec/users.md`) |
| What isn't committed | lost: see Text that is not committed, below |
| What git ignores (`.gitignore`) | lost, unless copied by hand: the same section |
| The host's settings: `hosts`, `base-url`, `git-remote`, `trusted-proxies`, `storage-max`, `imprint`, `privacy`, `oauth-log`, `require-email` | set them again where they are needed (`zonewiki config set`); the import names the ones it left out |

### Text that is not committed

An export holds what is in git.
Zonewiki commits a page's text at Done or at the page's next change, so an auto-save not followed by either, and a file edited on disk, are in no commit yet.
The export counts such files and names the first ones on stderr (`2 files hold changes that aren't committed yet, and those changes aren't in the export: …`), and writes the archive all the same.
Open and save what should come along, then export again.

**An edit git was told not to look at** (`git update-index --assume-unchanged` or `--skip-worktree` on the file) isn't in the export, and neither git status nor Zonewiki's commit at Done sees it.
The export names such files apart, a deleted one marked `assume-unchanged` too, with how to take the marks off.
It asks git status with an index of its own that has the space's files without the marks (`unmarkedIndex` in `go/transfer.go`), so the space's own keeps them; a marked file without an edit isn't named, nor is one a sparse checkout left out of the folder, which the history holds.

**A file git ignores** (one a `.gitignore` names and git doesn't track; Version history in `docs/spec/rendering.md`) isn't in the export either, and committing (Done) doesn't bring it in: git's rule stays.
The export says so apart, of the pages, uploads and task files among them (`2 files that git ignores (.gitignore) aren't in the export, and committing (Done) won't change that: …`), and how to take one along: take the line that names it out of `.gitignore` (`git check-ignore -v` says which it is, also in `.git/info/exclude` or git's own excludes file), commit the file and export again, or copy it by hand.
**A git repository inside a space's folder** is told apart too, by its folder, ignored or not, also where no page can lie (`.tool/`), and one committed as a gitlink: a commit takes none of its files, also not once its `.git` is taken away, so they are copied by hand or moved to a folder that is no repository.
So is an ignored markdown file whose name the wiki refuses as a page's (in a folder `_old`, `README.MD`): the wiki shows it nowhere, but it is a text (`ignoredTold` in `go/transfer.go`).
Other ignored files the wiki shows nowhere, such as an editor's backup or an image in no `_assets/`, aren't told and don't count for the exit code.
Where git can't say which files it doesn't hold, or can't open a folder, the export says that, beside what it found.
The exit code is 3 where any such file is named, 4 where they can't all be told (the table above), so a script that deletes the wiki after an export needs only that.

### The list of what was left out

Whatever the export says on stderr about what it left out or couldn't take whole is also in the archive, as `wiki/NOT-IN-THIS-EXPORT.txt`, for whoever gets only the file (a download from the hosted Zonewiki): texts left in the editor, texts not committed, edits git was told not to look at, files committed while the export was made, files git ignores, repositories inside a space, folders git can't open, a space's or a user's file left out.
A sentence saying what the file is comes first, then for each kind of thing left out what stderr says of it, and under that every one of them, a line each (`addLeftOut` in `go/transfer.go`).
stderr names the first three of a kind and counts the rest; the list is never cut (`TestExportsListNamesEveryFile`).
A repository inside a space is named by its folder, not file by file.
Where nothing was left out there is no such file, and the exit code is 0 exactly then (`TestExportsExitCodeSaysWhatWasLeftOut`); where it can't be written the export fails.
Every kind on it counts for the exit code, also what is in the archive but an import leaves out.

- It lies in `wiki/`, the archive's one folder, as an import refuses anything beside that; no space's folder can have its name.
- A line break or a control character in a name is written as an escape, so a name can't begin a line of its own.
- Paths are given from the wiki's folder: where that is on its computer the archive doesn't say, and of a path elsewhere that git names (a git store kept apart) the list has the last name alone.
- A text a user left in a conflict (`.zone/drafts/`; Leaving the page in conflict in `docs/spec/editor.md`) is named by its file, its user and its page, never with a word of it (`draftKinds` in `go/transfer.go`, `WaitingDrafts` in `go/internal/pages/waitingdrafts.go`).
  Its user opens the page's editor, which offers it, and the wiki is exported again; or the file is copied by hand.
  One that can't be read is named with why, and so is a folder of them that can't be looked into or is a link (`TestExportsListNamesTheDraftsLeft`).
  One older than its 30 days isn't named: the editor offers it no more, and it only waits for its removal.
- The archive is of the moment the copy was made.
  In a wiki that is running, what was committed after that, until git was asked what isn't committed, is named as a kind of its own (`3 files changed while the export was made, and those changes aren't in it: …`; `committedSince` in `go/transfercut.go`): a text typed before the copy may be among it (`TestExportsListNamesWhatWasCommittedMeanwhile`).
  Export again to take it along.
  What is saved later still isn't in the archive and may not be on the list.
- The other things that never move (What stays behind, above) aren't on it and don't count for the exit code, nor does what lies in the wiki's folder in no space's place, which Zonewiki shows nowhere.
- The names in it are of the whole wiki, private spaces too, as the archive's pages are; there is no export of a part of a wiki.

An import passes the file by, says so in a line, and never writes it into the wiki; Zonewiki 0.9 passes it by without a word.

### Where an import puts the wiki

Into `ZONE_DATA`, which must be empty, or not there yet (the import makes the folder; the folder it is in must exist).
A folder that holds anything is refused, the fresh wiki a first start made included: an import makes a whole wiki and never adds to one.
Empty the folder, or point `ZONE_DATA` at a new one.

The import says what came: how many pages, the format, the users, and the settings it left in the file.
Without users it says what the start will ask for: its settings file, or a user (`zonewiki user add NAME`).
A wiki not named yet, as its archive's list says, arrives so: the import writes `4 unnamed`, asks for no user, and its first start waits for the first one as any new wiki's does.
An archive that doesn't say it is a named wiki's.
Then start Zonewiki: it makes the folder's `_assets/`, the session key and the indexes.
A wiki in a format newer than this Zonewiki knows is refused, with the newer Zonewiki as the way to go.

Nothing is committed by an import: the history is the archive's, to the commit.

### How an export is made

`exportMain` in `go/transfer.go`.
It clones the repository as a git client fetches it (`git clone --no-local`), not by copying its files, which Zonewiki packs and prunes while it runs (Packing the repository, below): so each repository is copied whole whatever the server does meanwhile, and the export takes none of its locks.
The repositories are the store's (`Store.Repositories`), each space's in its folder (`exportRepos`); a store whose `.git` isn't there stops the export before anything is written, and the text left uncommitted, and the files git ignores, are told in each, named from the wiki's folder (`notInGit` in `go/transfer.go`).
**All the repositories are copied as they stood at one moment** (`wholeCut` in `go/transfercut.go`), so that a page moved from one space to another meanwhile, a commit in each repository, is in the archive once, at its old place or its new one (`TestExportHoldsAPageMovedMeanwhileOnce`).
Once all are cloned, a round first looks for a change across spaces still open in `.zone/sequences/` (What is in `.zone/`, above), then holds the last commit of each repository against its copy's.
None open and all as copied: so they stood when the comparing began, as a move begun after the look shows as a new commit, and one begun before it as open.
Where a repository has gone on, its new commits are fetched into the copy and another round begins; after ten the export refuses: "The wiki kept changing while the copy was made: export again, best when fewer people write in it."
It refuses too where a repository's last commit can't be read or there is none, and where its history was made anew meanwhile, as the copy would keep the old one (`TestExportRefusesACutItCantMake`).
A change across spaces still open is waited for, three seconds, then refused, before anything is copied and in each round: "A move of pages or tasks between spaces isn't finished (`.zone/sequences/<id>`). Start Zonewiki once (restart it where it runs) to finish it, then export again."; of one no start finishes, or whose record can't be read, it says that instead (`TestExportRefusesAMoveHalfMade`, `TestExportRefusesAMoveHalvedMeanwhile`, `TestExportRefusesAChangeAcrossSpacesUntold`).
The settings file and the spaces' files are copied at the start of each round, in place of the round's before: in the round that ends it no page came or went from before they were read until all was compared, so no archive lets into a space who was put in only after a page had left it, or was taken off before one came (`TestExportsMemberListsAreOfThePagesMoment`).
The look at the spaces after that (Who is in each space, above) is held against the one before the first clone: so a space that came, went or moved at any moment between makes the export refuse. One closed after the last round began comes along open, as it was then.
A move made by hand, in two commits of plain git, leaves no record: made whole while the copy is made it is in the archive once too, but where the export compares between its two commits, it can't be told from two changes that have nothing to do with each other, and the page is in the archive twice or not at all, as it is in the wiki at that moment.
The clone has `core.symlinks=false`, so a link in the history is a file that names its target; its `origin`, which would name the folder the wiki was in, is removed.
What git still keeps in `.zone/` (a `git add -f`, a wiki not started since its import) is taken out of the clone's files: the archive's `.zone/` is what the export writes.
The settings file is copied in as it is; Zonewiki writes it whole, by a rename, so the copy is never half a file.
The archive is written by Zonewiki itself (`internal/wikiarchive`), files and folders only, to a temporary file renamed into place.
The clone is made in a folder beside the output (for stdout in the wiki's `.zone/`, which the container can write and git ignores; `--work` names another) and removed afterwards, also when the command is stopped.
Stopped (^C, a kill), an export or an import first stops the git it runs, with every process git started, and waits for it to end before it removes its folder and, an export, the archive half written beside its target (`onInterrupt`): git runs in a process group of its own, which a terminal's ^C doesn't reach.

### How an import is made

`importMain` in `go/transfer.go`.
First it takes the folder's lock (One Zonewiki per folder, above) and holds it to the end: beside a running Zonewiki the import is refused before it touches anything, and a Zonewiki started during it is.
An archive is untrusted input: the hosted Zonewiki imports what its customers upload (An imported archive in `docs/spec/security.md`).
So nothing of it is used as it is:

1. **Unpack** (`wikiarchive.Read`), into `.zone-import/` in `ZONE_DATA`:
   only each repository's history (`<folder>/.git/HEAD`, `.git/packed-refs`, `.git/objects/`, `.git/refs/`), the list of them (`.zone/archive.json`), `.zone/config`, the users' files (`<folder>/.zone/watch/*.json`, `.zone/seen/*.json`: What each user keeps, above) and the spaces' files (`.zone/spaces/<name>`, a space's name or `main`, `.zone/spaces/~<user>/<name>`, a user's private space's, and `.zone/spaces.log`: Who is in each space, below) are written out, as plain files.
   The repository's `config`, its `hooks/`, its `info/`, `objects/info/alternates` and the whole work tree are passed by.
   An entry that isn't a file or a folder where one of those should be (a link, a device), a name with `..`, a leading `/`, a backslash or a control character, anything beside `wiki/`, a file twice, a name that is both a file and a folder: the archive is refused.
   So is one whose list doesn't hold (What an export holds, above), and, of format 1, one with a history anywhere but at the top; the list is checked once all is unpacked, since a tar made again by hand (`tar -czf`) may hold it after the histories.
   Of the repositories, the import takes those at a wiki's places (What an export holds, above).
   These checks aren't tar's: the package reads entries from a source (a gzipped tar here, or a zip) and unpacks them in one place (`wikiarchive.Unpack`), which its caller tells what to keep, how many bytes it may write (counted as they are written, not as a header states) and how many entries the archive may hold, and in which words to refuse.
   A zip's source refuses a name that isn't UTF-8 and takes a link from its mode bits; it is for the markdown import to come, and `zonewiki import` reads tar alone.
2. **Fetch the history** into a repository made here, for each space's at its folder (`git init`, then `git fetch` of all branches and tags, with `transfer.fsckObjects`): what git reads and runs is this repository's config, never the archive's. All their sizes are checked before any files are checked out; a failure in one leaves none.
3. **Check out** the branch the archive had checked out, with `core.symlinks=false`.
   With `--max-size`, the files' sizes are asked of the history first (`git ls-tree -l`): a small history can hold files far bigger than itself.
   What a space's history keeps in `.zone/` (a `git add -f`: a member list, a settings file, a key) stays in that space's folder, where nothing reads it: the wiki's own `.zone/` is beside the spaces' folders, no repository's, and the import writes it from what it read (`test_a_repository_that_brings_zone_changes_nothing_of_the_wikis`).
4. **Check the format**, by the archive's list, before anything is fetched: a newer one is refused, and so is an older wiki's (An import, above). An archive of one repository per space is a wiki in format 4, and the import writes that.
5. **Take the settings file** through the same parser and checks a start uses (`importedSettings`); one Zonewiki wouldn't start with is refused, with the line.
   The host's keys (`HostKeys` in `go/internal/people/configfile.go`) are taken out; with `--users-only` every key but the users, the groups and `UsersOnlyKeys`.
   It is written 0600.
   The users' files are written beside it, each anew from what was read of it, for the users these settings have (`readUserFiles`), and so are the spaces' files (`readSpaceFiles`).
6. **Move into place**: a list of the names about to be moved is written into `.zone-import/` (`moving.json`, on disk before the first, and where `ZONE_SYNC` is on the whole wiki in the stage before it), then the wiki's entries are renamed up into `ZONE_DATA`, the format file first (a folder of space repositories without it is refused), the top's `.git` last.
   Nothing is renamed over what somebody wrote at its name since the look beside the stage: the move stops there, naming it (`TestImportsMoveReplacesNothing`).
   `.zone-import/` is emptied after that (the names moved synced first, where `ZONE_SYNC` is on) but for its list, and leaves its place with it by one rename into `.zone/` (`import-moved`, synced too, else a power cut could bring the list back and the next import take the wiki away; then removed; a stop there leaves it, and it is nothing's).
   All of `.zone/` is written in the stage before, `.zone/repos` (A repository per space, above) after the settings and the spaces' files it is judged by, and is moved in before any space's folder: so no space's pages are in place without the file that says it is closed, and a stop between leaves `.zone-import/`, on which no Zonewiki starts.

A failure or a stop (^C) before step 6 has moved anything leaves `ZONE_DATA` empty again, but for the settings lock's file and what somebody wrote there meanwhile: the import refuses to move in beside that, naming it, and the next one says that the folder isn't empty.
A stop after it leaves the move as it is, for the next import; the stop never waits for the whole move (`TestImportStoppedBesideItsMove`).
`.zone-import/` is there from the first step to the last, so a folder that holds it holds an import that didn't finish (killed, or out of room while moving):
Zonewiki doesn't start there (`UnfinishedImport`), and the next import empties the folder and starts over, from wherever the move or an earlier starting over stopped, where all it holds beside `.zone-import/` is the cut-off import's (`notMovedIn`): a name on the list that `.zone-import/` no longer holds (`TestImportStartsOverFromEveryStopOfItsMove`).
Anything else is somebody's and stays: a name not on the list, one `.zone-import/` still holds, and everything where there is no list or it can't be read. The import refuses, naming it, and says to move it away and run the import again (`TestImportStartingOverKeepsWhatSomebodyWrote`).
What was written after the move began at a name already moved, or into a folder moved in, can't be told from the import's, and goes with it.

The import leaves `.zone/imported`, a line with its date and version.
It makes the folder a wiki for the next start though it may have no format file (an archive of a wiki from before it): A new wiki, above.

## Packing the repository

Zonewiki packs the wiki's git repository itself, in the background, so that no commit (and no request that made one) waits for git's housekeeping.
git's own maintenance is off; Zonewiki packs the loose objects every 50 commits, joins the packs into one when they have become many or heavy, and at a start every two weeks takes away what nothing has reached for two weeks.
A run that fails is logged and leaves the repository as it is, only larger.
In format 4 each space's repository is packed, joined and pruned on its own, one after the other (the prune's mark is written once after the pass).

### git's own maintenance is off

git runs with `maintenance.autoDetach=false` and `gc.autoDetach=false` (package `gitrepo`'s environment; the tests' own git calls set the same, `settings.GIT_ENV`).
git 2.47+ starts its automatic maintenance after a commit as a detached process,
which nobody reaped with Zonewiki as the container's PID 1,
so every commit left a zombie until the PID limit (2048) stopped everything (it also crashed test sessions).
Not detached, git reaps its own children; the compose files' `init: true` (a minimal init as PID 1) covers anything else.

git's own packing after a commit is off too (`gc.auto=0`, `maintenance.auto=false` in the same environment),
since it runs inside the commit, and the request that made it, when its turn comes.

### No hook runs

Every git Zonewiki runs has `core.hooksPath=/dev/null`, `core.fsmonitor=false`, `commit.gpgSign=false`, `tag.gpgSign=false`, `log.showSignature=false` and `hook.<event>.enabled=false` for every hook event of git 2.56 in the same environment (git 2.54, which has config-based hooks but no such key, is refused at the start), and `GIT_NO_LAZY_FETCH=1`, so nothing a repository's config or its `hooks/` folder names runs: no hook (a `post-commit` that pushes, a `pre-commit`, hooks `git init` copied from the host's `init.templateDir`, a config-based `hook.<name>.command` in any config git reads), no fsmonitor command, no `gpg.program` and no fetch of an object a partial clone lacks (No hook, fsmonitor or signing of a repository's runs in `docs/spec/security.md`).
The settings are a table (`basePairs` in `go/internal/gitrepo`, with `syncPairs` after them for `ZONE_SYNC`'s `core.fsync`); `GIT_CONFIG_COUNT` is its length and each key's index its place, and they come after a caller's `Repo.Env` and `Call.Env`, which can't drop or replace one; a `GIT_CONFIG_PARAMETERS` of theirs is left out, and a call's `-c` or `--config-env` naming a key of the table is refused.
Zonewiki never pushes, and `git-remote` does nothing (A git remote, below).
A host whose hook pushed every commit off-site pushes from a scheduled job instead, as the wiki folder's owner, in each repository the wiki keeps (one a space), e.g. a cron line for each, `*/15 * * * * git -C /srv/wiki/main push --quiet origin HEAD`; without it the off-site copy stops at the upgrade.

Every git call names the wiki's own repository (`GIT_DIR=<folder>/.git`, `GIT_WORK_TREE=<folder>`, the folder made absolute: `Repo.env` in `go/internal/gitrepo`), whatever environment Zonewiki was started with.
Git then looks for no repository: a `.git` it can't read (a garbage `HEAD`, an empty folder) is its "not a git repository", where looking from the folder up it took a repository around the wiki's folder for the wiki's, and reads came from it and commits and `user.name` went to it.
A ceiling (`GIT_CEILING_DIRECTORIES`) wouldn't hold for a relative `ZONE_DATA`, which git ignores in it, or a path with a `:`, where git splits it.
Only what is about another repository, or names it itself, looks for one: the start's check for a repository around the folder (`OuterRepo`, Layout), its check that `.git` is no bare repository (`--git-dir` names it), and an export's clone, which makes its own.
Named, git also skips its check of who owns the folder (`safe.directory`), so Zonewiki makes it (`OwnerError`): a data folder, `.git`, or the repository a `.git` file names (`gitdir:`), that another user owns than the one Zonewiki runs as (root in a container on the host user's folder) stops the start, and `zonewiki export` and `zonewiki import` before any git runs, saying to run Zonewiki as that user or to give it the folder (`chown -R`).
The start and an export ask each space's folder (`WikiFolderError`, `ReposOwnerError`), not the top of a wiki that is one, which may be another user's (a volume's top, root's); a new wiki's start and an import ask the data folder itself.
One whose owner can't be asked (a `.git` that can't be read) is refused too.
Under `sudo` Zonewiki runs as root and is refused on the user's own folder too: git lets root pass there when `SUDO_UID` is the owner's, Zonewiki doesn't (what it wrote would be root's, and the owner's start would refuse it), and the message says to run it without `sudo`; git's `safe.directory` settings aren't read either.
The variables git takes as local to a repository (`git rev-parse --local-env-vars`: `GIT_DIR`, `GIT_WORK_TREE`, `GIT_INDEX_FILE`, `GIT_OBJECT_DIRECTORY`, `GIT_CONFIG_PARAMETERS`, `GIT_CONFIG_COUNT` and the others, with its `GIT_CONFIG_KEY_n` and `GIT_CONFIG_VALUE_n`) are left out of what Zonewiki inherits (`withoutRepoVars` in `go/internal/gitrepo`).
So a `GIT_DIR` naming another repository (Zonewiki started from a git hook, or a shell that exports it) doesn't send the wiki's `user.name` and commits there.
`GIT_PROTOCOL`, which a client hands a git that serves it, is left out as well.
`GIT_CONFIG_GLOBAL`, `GIT_CONFIG_SYSTEM` and `GIT_CONFIG_NOSYSTEM` aren't in git's list and stay; a caller's own additions for a repository or a call (`Repo.Env`, `Call.Env`: the wiki's `TZ`, `GIT_LITERAL_PATHSPECS=0`, `LC_ALL=C`) stay too, but can't change git's settings: those are given last, and a `GIT_CONFIG_PARAMETERS` among them is left out.
`tests/test_routes.py` starts the binary with `GIT_DIR` and `GIT_INDEX_FILE` naming another repository.

A git that only reads takes no lock (`GIT_OPTIONAL_LOCKS=0`, git's `--no-optional-locks`, in the same environment):
`git status` (what is uncommitted, asked by every page) wrote back the index it had refreshed, holding the index's lock meanwhile,
and a commit beside it failed (`index.lock: File exists`), so a write (a task ticked off) answered 500.
`git diff` writes its refreshed index back all the same, so a page's uncommitted change is shown with `git diff-files -p`, which doesn't (the git store's `Diff` of no version, asked by `UncommittedDiff` in `go/internal/shared/unversioned.go`).
A page's diffs and line counts (its history, a version's diff, its uncommitted change) are of its own text: git runs them with `--no-textconv --no-ext-diff` and `GIT_ATTR_SOURCE` set to the empty tree, so neither the repository's config (`diff.external`, a textconv) nor a `.gitattributes` committed in the wiki (`*.md -diff`) makes them a program's output, "Binary files … differ" or 0 lines; `.git/info/attributes` still holds (`ownTextEnv` and, for the line counts, `countEnv` in `go/internal/gitstore/historyread.go`; a git older than 2.40 ignores the variable). A search (`git grep -I`) is given the same attributes, so a committed `*.md binary` doesn't hide every page from it (the git store's `Grep`, `go/internal/gitstore/grep.go`); where the wiki has no `.git`, or one git doesn't open as a repository (git 2.56), git refuses the variable and the search goes without it (`grepEnv`).
A git stopped while it writes the index (Zonewiki, its container or machine ended) leaves `.git/index.lock`, and every commit after it fails the same way, at once
(a save waits only for a lock less than a second old, a person's git at work: How a page write is made in `docs/spec/rendering.md`):
at start, before its first git write, Zonewiki removes one older than a minute and logs it; a younger one may be a person's git, and is left, logged (`RemoveStaleLocks` in `go/internal/spacerepo/locks.go`, called by `GitSetup`, and before a history is checked: A history a power cut broke, below).
A lock left so is looked at once more while Zonewiki runs, by the idle saves' loop (each 30 seconds: Saved after 10 minutes in `docs/spec/editor.md`), once it was seen over a minute ago by the server's own clock (`ClearLeftLocks` in `go/internal/store/leftlocks.go`):
still the same file, unchanged (inode, size, times), it is removed under the commit lock, so a Zonewiki killed inside a git and started again within seconds commits again without another restart;
another file by then is a living git's, and stays; one that can't be looked at stays too, with a line in the log.
What waited is then committed: the task files at once, as at a start (`CommitLeftTaskFiles`: in Zonewiki's name, a writer still known as co-author), a page's text as any draft left idle.
A change across spaces that the lock kept open, and a history that couldn't be checked beside it, wait for the next start.
The same goes for `HEAD.lock`, the branch's lock and `packed-refs.lock`, which git holds only while it writes a ref, or while its `reference-transaction` hook runs: a person's git still at it after a minute fails there, or, where another git took the lock again meanwhile, puts that one's half-written file in place.
And for `logs/HEAD.lock` and the lock of the branch's log (`logs/refs/heads/main.lock`), which git holds as it writes a log anew (`git reflog expire`, a start's own too: A history a power cut broke): a commit goes on beside one, but the logs can't be mended, and what was saved there without its commit waits for a start that can.
And for `config.lock`, which git holds only while it writes the repository's config: beside one a start can't give a repository without a committer Zonewiki's (`GiveCommitter`), and where the host has none either no save there is committed.
So once a young one the start left is gone, removed or by itself, the committer is given in the same run, before what waited is committed; where another file is there by then, a living git's, the next start gives it.
Zonewiki's own git calls end within the minute (`GitTimeout`), so an older one is a stopped git's, or a person's: `git commit -a` or `git commit PATH` holds it while its editor is open (git 2.43; a plain `git commit` doesn't),
and one open over a minute when Zonewiki starts, or for the minute after, loses it: git then says the repository was updated but its index not, and `git restore --staged :/` mends the index.
Where Zonewiki committed there before that editor closed (what waited, a page saved), git makes no commit instead (`cannot lock ref 'HEAD'`):
the pages lie as they were, and the message typed is in `.git/COMMIT_EDITMSG` only until Zonewiki's next commit writes its own there.
A time in the future (a clock set back) counts as young, and the lock goes the same way after its minute.

### A history a power cut broke

A power cut can leave the newest commits, their files or the branch's own file empty or missing, as none of them is synced (Which writes are synced, above).
What is lost for good is at most the entries of about the last half minute (on XFS and btrfs, the last minute or so), and a text saved and then saved over or deleted within it; never the text a page had last, nor one kept in a commit before a write over it.
The first start after the machine was booted checks each space's history before it reads any (`mendHistories` in `go/internal/store/mendhistories.go`, asked by `StartKind`), eight spaces at once, each for a minute at most (`GitTimeout`; a git still running then is stopped), and serves nothing until all are through:

- **A pack without its index** is indexed again before that, at every start (`mendPackIndex` in `go/internal/store/gitstore.go`, for each repository `MendPackIndex` in `go/internal/spacerepo/packindex.go`), from the pack alone: git syncs a pack, not the loose objects it was made from, so a cut can leave empty copies of them beside it, and the pack is what makes up for them.
  One that can't be read or that git can't index refuses the start, as it may hold the only whole copy of something. The refusal says to restore a backup only where the pack is cut short or damaged, that is, doesn't end in its own checksum (`packCut`); else it gives git's reason (a full disk), to be mended before the next start.
  Only a pack that is cut short and that a repack hadn't renamed yet (`.tmp-*`) is passed over, and named in the log: nothing can be had from it, and that repack had taken nothing away. The next join of the packs, or a day later the sweep of temp files, takes it away.
- The old locks go first (above), then `Repo.MendHistory` (`go/internal/gitrepo/mendhistory.go`) looks: a whole history stays as it is, but for a branch whose file is an older one (below), a broken one goes back to its newest whole commit by the saved note, and one that can't be told is left as it is. The log says which, and what helps.
  **A whole commit that the branch may have held at the cut and that no line of the note made is never given up**, whole meaning by itself: its own object, its tree and all texts in that are there, whatever it stands on (`alone` in `go/internal/gitrepo/mendbeside.go`). Only one that can't be told from the last save's own, where that save's line isn't closed, is taken for it (below). One that the branch's log shows it had gone back from before (a reset, an amend) wasn't the branch's any more. One that the branch names or leads to and that stands on something lost leaves the history to the admin, and so does one of which git can't tell.
  Someone's commit that is broken itself (its tree or a text of it is lost) is given up like a save's, and the log names it. Where the branch's log says that it amended another one, the branch goes back to that, if it is whole, else to the commit before it.
  Once the place to go back to is found, and before anything is written, `beside` asks whether a whole commit would drop out of the branch, packed or not, that no line of the note made (but for the last save's own, below) and that isn't under that place. It is left to the admin where
  - a commit given up brought it in: by any of its parents (a merge), or as the one the branch was at before, by its log (a rebase; not a reset, which gives it up by itself), also through others that are broken too (rebased twice) or, where `git commit --amend` made them anew, lost. Every line of the log to it counts, not the last alone. Where one of the others is lost, or the log has lost the line that says how the branch came to one, what it stood on can't be told;
  - the last save left the branch at it or found it there, or it lies under that: the branch's file may be an older one. Not where the log is whole and shows how the branch went on from that save to a commit that isn't in the note. Where that save's commit is lost and its line doesn't say what it stood on, it can't be told;
  - the branch's log may have lost its end, as it doesn't end at the branch's commit, and one of its last lines (ten minutes) names it or one that stands on it: a lost line may have been a rebase or a reset, whose changes went into a commit given up. Not where the note's lines lead without a gap from the log's end to the last save;
  - it stands on the last save's commit or beside it, on a commit given up that isn't Zonewiki's, or on what is lost (any lost commit, whatever its own time says, as a fetch or a rebase can write an old one today), or beside a commit given up of which neither the note nor the branch's log says what the branch was at before (an amend may have left it);
  - it is no older than the last save, or, where the branch names a commit that isn't in the note (there may be none), than the commits given up; there, with a log that may have lost its end, no older than its last line, or than ten minutes before the commits given up if that is later (with no log at all: than the last save, or without a note than those ten minutes). What the note's commits stand on lies under that save, however close in time.

  One that is broken itself holds up nothing, but what stands on it does; the log names it. Nor does one that the branch had gone back from (an earlier amend or reset), as its log says before its last line to that place; where the log may have lost its end, only one from more than ten minutes before that end. Zonewiki's log names it where one of the points above holds for it, and, however old, where the branch went back from it after the last commit made on that place's history: what it changed may have gone into the commit given up (`goneBackFrom`).
  An old whole commit of which nothing left says that the branch had it (an old branch merged in, a reset by its id, an amend made with the clock set back, the line lost each time) holds up nothing either, as every space where somebody once amended has such ones. Where the branch's log may have lost its end, Zonewiki's log names each commit, but a save's in the note, that would be on no branch, tag or other ref (`onNoRef`), of more than 50 the newest and how many more: those lie in the repository until git prunes them.
  **Where a person committed last, the branch's log shows the way** (`byHand` in `go/internal/gitrepo/mendway.go`). Where its last line is whole and says that a commit was made by hand on the one before (git's words `commit:`, `commit (cherry-pick):`, `cherry-pick:` or `revert:`), the branch goes
  - to that commit, where it is whole and only the branch's file is torn: nothing is given up;
  - to the commit it was made on, a save's or a person's, where it is lost, or its tree or a text of it. A lost amend (`commit (amend):`) goes back to the version before it, where that is whole. Where the commit under it is broken itself too, the way goes on from there, by the note or the log. Zonewiki's log names the lost ones and says that their changes are in the files as they lie, to be committed again.

  That is so only where the log's lines lead without a gap from where the last save left the branch to that commit, each made (or amended) by hand on the one before and none older than that save, and the branch's file names that commit or, torn, wasn't written later than a minute after the line (a commit whose message took longer to type is left to the admin). A torn file older than the line says nothing against it: the cut took the time of its last write too. As a clock set back gives the same picture, someone else's whole commit beside from a minute before the file's time on leaves it to the admin (`unloggedSince`). Where that save's line isn't closed and no commit of it is known, only a whole commit counts, as a lost one may be the save's.
  Without a saved note it is so only by a line `commit:` or `commit (amend):`.
  The branch's file may also be an older one, which names a commit that is given up on that way, a save's or a person's: git writes the log's line before the file and syncs neither. That is so only where the file is from an earlier second than the line and neither `ORIG_HEAD` nor `HEAD`'s log speaks for a reset, as below for a whole history; `beside` then counts as where the file is torn, and Zonewiki's log says that what else was lost there isn't known.
  A person's lost commit under a save's goes the same way, whether the branch names the save's or, its file an older one, still the person's: by its line, if the lines before it lead by hand from where the save before left the branch.
  Where the branch's file is an older one, the way starts below such a commit. It is given up too, and named, where its last line in the log is whole and says `commit:` (`madeOn`); what that line says it was made on is then asked for as well. Where the log has no line of it, that is where the branch was last known to be before the first save that found the branch at it (`placeBefore`, as below), and any whole commit beside counts, whatever its time. A last line that the cut ended before its words counts as none. Where its line says anything else or isn't whole otherwise, the admin decides.
  The later saves' commits are given up with it, whole or not, and named; the last text of each page they saved is in its file, and committed anew from there. Where the first and the last of them were made more than ten minutes apart, which no cut takes, the admin decides (`savedOn`).
  `beside` is asked as ever; here any whole commit on the place gone back to counts, whatever its time, and any no older than the last save or, without a note, than the line.
  Where the branch's file is torn, any whole commit on the commit before the place gone back to counts too, whatever its time: a lost line may have been an amend. Where the note shows the way, only if the file was written in a later second than the last save's and the log's last line (`writtenSince`).
  **Where the lost commit has no whole line in the log, the branch goes to where it was last known to be** (`byPlace` and `lastPlace` in `go/internal/gitrepo/mendplace.go`): the end of what is left of the log, where the last save (or, for one under a later save, also where the branch still names it, the save before) left the branch there or commits by hand lead there from it; without a note, where git's words say that a commit or an amend made it. Where the log ends before that save, it is that save's commit, unless `HEAD` was written since. This is so where
  - the branch names a lost commit that no line names;
  - its file is torn and there is no note;
  - its file is torn and written more than a minute after the last save, whose line is closed, and a whole line to that save's commit ends the log: somebody's commit on it is lost. Not where `HEAD` was written since, nor where `HEAD`'s log can't be read or says that anything but commits by hand was done there since (where it lost its line to that place: since the branch's log ends);
  - the log's last line is cut short in its ids or behind them, and starts from that place. Not where what is left of the second id fits a whole commit (the branch was going there), nor where the words left are another git command's. Zeros alone are no line.

  Nothing then shows what else the branch had there, so `beside` counts every whole commit that isn't on the way back, on any branch and of any age; only one that the log goes back from more than ten minutes before its end is named instead.
  A branch's file older than that save or than the log's end (unless it names a person's lost commit that a save stands on, or a save's under such a one, above), a last save that made no commit or none that is known (unless commits by hand follow it in the log, or the branch's torn file is of that save's own second, and neither the note, the logs nor the commit the save found shows that this was made earlier or that the branch went on from it: `madeInLast`), and a log that is gone leave it to the admin.
  **Two cuts, one soon after the other, can leave a space to the admin** though its newest whole commit is there. The first took the end of git's logs but not the branch's file nor any commit, so the start found the history whole and said nothing. Then somebody committed with git, before any save there, and the second cut took that commit with its line in the logs.
  Nothing left says that the branch was at the commit under it, so that one counts as a whole commit beside, and Zonewiki's log names it ("someone else's commit … stood on the branch, or beside it", or "is newer than what is lost").
  All texts are in their files, but until the admin acts nothing is committed in that space, and its changes, deleted pages and versions can't be shown. With Zonewiki and any git there stopped, the admin puts a torn branch file out of `.git` (the `mv` in the log's line) and asks `git -C FOLDER fsck --no-reflogs` for the dangling commits, those that nothing stands on; `git -C FOLDER log COMMIT` shows each one's time and what it stands on, not what stands on it.
  Only where the commit named is among them and is the newest of the space's own is this the case: then `git -C FOLDER update-ref refs/heads/BRANCH COMMIT`, and Zonewiki is started again. Where another stands on it or is newer, that one may be the branch's (or one that an earlier start gave up, or of another branch), and putting the branch at the one named would leave it out: the admin looks at both first. `update-ref` asks nothing, and moves a whole branch back as well.
  Where the branch's file and log don't say which commit was lost, `HEAD`'s log is asked, of which the cut may have left more (`offHead`): the lost ones it names after that place are named among those given up.
  Wherever the file is torn or a line is missing, Zonewiki's log says that what else was lost there isn't known.
  A lost commit that a merge, a pull, a rebase or a reset made is left to the admin, and so is any commit of a person's that is whole itself on one that is lost.
  Else the branch's log counts so: one that ends at a commit the note doesn't name says that someone else was there, unless it only lost its end (its last line is older than the last save, and none names that save's commit or the one before it). So does one whose last line is later than the last save and leads to neither its commit nor the one before it, even to an older save's: a reset. So does a last line cut short that still holds the id of such a commit, or that starts from the last save's, but for one that only says that the commit passed over (below) was made on the commit before the save: both ids whole, and nothing behind them of another line or of another git command. Where a commit is passed over, a second id cut short, on the commit before the save, must be the beginning of its id, of the one the branch names or of one the note names.
  Where the last save's line isn't closed, its commit is the one that the branch's log, or its file, shows as made on the commit before it within a minute of the line. Where two show, it can't be told.
  Where none shows, but a single one lies there that neither names (the cut took the log's line, or its end), it is never put on the branch, as it may be another branch's: the branch goes back to the commit before the save, and the log names the one passed over among those given up (`go/internal/gitrepo/mendpassed.go`).
  That is so only where it was made on that commit alone and within a minute of the line, nothing whole stands on it, and it either changes no file but those of the line, each to the size noted there (fewer may have changed, not none), or is broken itself (its files or a text lost). Where the commit under it is lost, it is compared so with the place gone back to, by the lines since, as is one that only the log or the branch's file shows as the last save's; one given up may also hold just the files of that place, as where the last save undid the one before. So compared, it must also hold one of the line's files as noted, as a commit of that save does: someone's revert or empty commit in that minute doesn't. Any other is left to the admin.
  A commit broken itself and made on that commit (its first parent) before the last save's line doesn't count, as the branch was at the commit under it by then: mostly it is one an earlier start gave up. The log names it among those given up, but not what stands on it. One that is whole, has no date that can be read or that git can't tell of is left to the admin.
  Any other lost commit for which neither the note nor the log shows a way back is left to the admin, as is an earlier line that isn't closed: the log names it.
  A commit without a parent, made after the branch's file was left torn and after the log's last line, is what git makes of a save there: it is left out, and the log names it. Any other may be a history someone made into one commit, and counts.
  The files aren't changed: what the commits given up had is committed anew, next.
  git's index is put aside (`index.damaged`) before the branch is written, and built anew after it: a start stopped between the two finds none, and any start builds a missing one, where an old one would show the commits' changes as staged. If the branch can't be written, the index is put back.
  The logs of `HEAD` and its branch are mended once the branch is on disk, also where it was merely old: `git reflog expire --stale-fix` takes out the lines whose commits are lost or stand on something lost, as git can't pack, join or prune beside them, and a last line cut short, in which git would write on (`go/internal/gitrepo/mendlogs.go`). As git syncs neither log, Zonewiki does, before anything is committed: a second cut between the two can still take older lines, but the branch is on disk by then. The log names the commits given up, and the id in a line cut short, whole or not: that commit may be whole, and on no branch. Where the logs can't be mended, what was saved there without its commit isn't committed by this start, and the log says so; the next one tries again.
  **Where the history is whole but the branch's file an older one, and its log ends at a newer commit made by hand**, the branch goes forward to that (`goForward` in `go/internal/gitrepo/mendforward.go`): git writes the log's line before the branch's file and syncs neither, so a cut, or a git killed between the two, leaves this.
  A reset by hand whose line is lost leaves the same ids, so it goes forward only where the times tell them apart and nothing speaks for a reset:
  - the log's last line is whole, and says that a commit was made or amended by hand (`commit:` or `commit (amend):`) at the id in the branch's file;
  - that commit is whole and a loose object, and the branch has a file of its own, from an earlier second than both the line's time and the object's file;
  - no save at or after the line's time found the branch elsewhere, `ORIG_HEAD` isn't that commit (nor torn), and `HEAD`'s log, from there on, shows nothing but switches and commits, none of them to where the branch is now;
  - no merge, cherry-pick or revert is under way, whose part in the index would be put aside.

  The branch is written under git's own lock on it: where a git holds that, or has written the branch meanwhile, it stays as it is.
  Beside a lock of git's (one a stop left there too, younger than a minute) it stays as well, and the next start checks the space again, in the same boot too; what was saved there without its commit waits for that.
  git's index is built anew then too, as above. The files aren't changed.
  Else the branch stays, the space counts as whole, and Zonewiki's log names every commit but a save's own that the last one in it that isn't lost leads to and the branch hasn't got, with the `git merge` that brings them in (where that one isn't whole, or that can't be told, the words are not to merge it, as here below), once a boot until the branch's log has a newer line. Where that last one stands on a lost commit, it names those the later lines of the log name and that aren't lost themselves. A log that can't be read is said too.
  **Where the branch's own log is damaged or lost its last line**, `HEAD`'s log may still know such a commit (`offHeadsLog`, there too), also where the history was taken back.
  Where that log's last commit that isn't lost isn't the one `HEAD` is at, Zonewiki's log names what it leads to and no branch, tag or other ref but the stash has, but for a save's own in the saved note and what is named already.
  The branch isn't moved by it and the start goes on.
  It says so once a boot until `HEAD`'s log has a newer line, as the next save writes.
  Where git can't tell what the refs have, the commits its later lines name are named; where the last save's end isn't noted, the words say that one may be that save's.
  Not where the history can't be told and is left to an admin, whose `git fsck` shows them.
  What isn't seen: a clock set back between the commit and a reset, all lines of the reset lost. The branch then goes forward to the commit that was reset; the log names both ids.
- **What was saved and has no commit** is committed later in the start, in each space it checked and found whole or made so (`CommitSaved` in `go/internal/store/commitsaved.go`): one commit a space, by Zonewiki, "Repaired after a power cut", told to nobody. Who saved the texts it doesn't say.
  A file goes in only where the saved note names it, git has it otherwise, and it lies as a line of the note says whose commit isn't in the history of `HEAD`: there with the time and size of any such line (a save cut short leaves its line, not its text), or gone where the last line has it gone. A line whose commit is there tells of nothing lost; one that was never closed counts.
  For a file that is gone, lines after that one which were never closed and have it there are passed over: the cut may have taken the text of a save or a restore it stopped, and the deletion before stands. A closed one had its text on disk, so a file gone after it was removed by hand and stays uncommitted. One removed by hand after a save that was never closed looks like the cut, and is committed as gone only where Zonewiki had deleted it before that save.
  So a draft, a saved page typed over since, a save that failed, a person's file, staged or changed by hand, one put back from a backup or taken out of git, and one git ignores (Version history in `docs/spec/rendering.md`) stay as they are. The same is done for a history that is whole but older than the last saves.
  Commits taken back by hand with `git reset`, the files left as saved, look the same: at the first start after the next boot these texts are committed again.
  A file that can't be read or looked at, or that git doesn't list because it can't list its folder or the folder is a repository of its own, is held back alone, the others are committed.
  It comes after the changes across spaces and the deletions an earlier run left open. In every space that one still open reaches into, and that a later start may finish (not one left for an admin), nothing is committed and the note stays: the next start may need both to finish it (below). A space being deleted for good is left alone too.
  It comes before the start commits the task files left over (Tasks, `tasks.md`), so its entry names no task.
  A deletion git's index already has, but not the newest version, is committed too.
  Then all of `.git` is synced and the note removed; it stays, and the space out of the mark, while a file or the space is held back, or a file isn't committed after all.
  Where `HEAD`'s branch has no commit nothing is committed, as that would begin a new history: the note stays, and the space isn't in the mark.
- **A change across spaces cut while its first part was put in place** is finished though the commit it stood on isn't in the history, where the space's saved note names that commit and leads from it, landing by landing, down to `HEAD` (`placedVersions` in `go/internal/store/intent.go`, `MadeSince` in `savednote.go`). So also after a start killed once it had taken the history back, and in a history that is whole but old. It is finished too where all of that part is in place. Anything else, as a person's rewrite, is left for an admin; a `git reset` can't be told from a cut.
- The mark (below) is written last, so a start stopped anywhere before leaves the next to do it all again, without a second entry.
- A damaged or missing index is mended after it (below), from the branch as it then is.
- **The mark** `.zone/booted`, `{"boot":"<id>","folder":"<device>:<inode>","whole":{"<space's folder>":"<device>:<inode>:<time>",…}}`, names the spaces found whole, each with its `.git`'s device and inode and the change time of its `HEAD` (ns; outside Linux its modification time), as a copy put back may get the same inode. A restart in the same boot loses nothing, so it looks at each `.git` once and runs no git for this, but for a space the mark doesn't name, or names with another `.git`.
  Not named, so checked at each start until it is whole: one that couldn't be told, ran out of time, has a saved note that can't be read, whose index's check was killed or died, in which what was saved couldn't all be committed or told, whose `HEAD` is on a branch without a commit, or whose repair left something undone (the index not built anew, the branch not known to be on disk, its log not mended, a commit-graph that can't be removed). Nor is one that couldn't be opened, one not listed at that start, or one made since: each is checked at the first start that finds it.
  A mark that is missing, can't be read or isn't understood, or that names another boot or folder, has every space checked. So has a system where the boot's id can't be read (neither Linux nor macOS), at each start.
- The log says before the first check that it runs, and of how many spaces. The whole has no limit: many spaces whose git hangs take a minute for each eight.
- A space that comes back while Zonewiki runs (a disk mounted again) is taken out of the mark: the next start checks it.
  One away and back while Zonewiki was stopped, without a reboot and as the same device, isn't noticed unless a start in between found it gone.
- Where the start refuses the folder for one of its repositories (a bare one, another user's, one git gives no answer about), it does so before this, and nothing is repaired or marked (`storesCheck` in `go/internal/wiki/startup.go`, the one place that asks).
  A start refused after it, over the format or the users (`StartKind`), has repaired what was broken, but committed nothing and written no mark: the next one checks again.
- Without the folder's lock (a file system without locks), or without git, nothing is checked, repaired or marked; the log says the first. A command never does any of it.
- Where `HEAD` names a branch without a commit though the repository has commits (a branch deleted by hand), the log says so at each start and the repair changes nothing.

### A damaged index

git never syncs its index (`.git/index`, its list of the files), so a power cut can leave it empty, cut short or full of zeros; with a damaged one, saves in that space may not be committed.
Each start mends it, space by space, after the stale lock and before its first git write there (`Repo.MendIndex` in package `gitrepo`, asked by `foundSetUp`):

- Only an index git calls corrupt or too small is damaged, or one that is missing where there is a commit.
  Any other fault (no permission, no `HEAD`, a missing object, a full disk) is left as it is, and so is an index beside an `index.lock`, whose git may be writing it: the next start looks again.
- Where git fails on an index without calling it damaged (it crashes on some, or runs out of time), the index stays, and the log says so and what to do: mend a fault git names first (no `HEAD`, a config it can't read), or else stop Zonewiki and any git there, move `.git/index` and any `.git/index.lock` (a git that crashed in a save leaves one) away and start again, as a missing index is built anew.
- A space whose `.git` is a file naming its repository (`gitdir:`) isn't looked at.
- An index that ends in its own checksum is whole, and git isn't asked, so a healthy space costs no git call.
  For any other, `git fsck` is asked: every other command takes most indexes cut short for whole ones, and only the commit fails.
  One that ends in zeros instead was written without a checksum (`index.skipHash`), or is a new one cut short: `git ls-files -s` is asked, and a file without an object id in it is damage too.
- git builds the new one from the last commit beside the old (`index.new`), then the damaged one is moved to `.git/index.damaged`, and the new one takes its name.
  One kept before, which may list what was only staged, is never written over: the next is kept as `index.damaged.1`, then `.2`; the log names it.
  A start stopped in between leaves a damaged index or none, which the next start mends.
- No file of the wiki is touched: what was changed, added or deleted and not committed shows as uncommitted.
  What was only staged with git (`git add`, then changed or deleted on disk) has to be staged again: `GIT_INDEX_FILE=.git/index.damaged git ls-files -s` may still list it.
  Marks only the index holds go too (`skip-worktree`, `assume-unchanged`, `git add -N`): in a sparse checkout the files left out then show as deleted, until `git sparse-checkout reapply`.
- The log says it in one line, or why the index couldn't be built anew and what helps: in a repository without a commit, moving the damaged one away.

### When Zonewiki packs

`packSoon`, `packNow` in `go/internal/store/gitstore.go` say when; `PackNow` and `JoinPacks` in `go/internal/spacerepo/pack.go` do it in one repository; `Repo.Pack` in package `gitrepo`.

- Every 50 commits (`PackEvery`), and once after the start, Zonewiki packs the loose objects in the background,
  one run at a time, beside whatever commits meanwhile.
- At start Zonewiki first prunes what nothing reaches, when that is due (Pruning what nothing reaches, below), then packs only when an earlier run left 200 loose objects or more, or packs to be made one (Joining the packs): a prune that fails at each start leaves a pack of the whole history each time.
- A pack is `git repack -l`, which leaves what is packed as it is.
- Then, while no commit runs (`CommitMu`), the loose objects that are packed now are removed
  (`git prune-packed`: beside a commit it would take away the folder a `git add` is writing into).
  Not beside another git that packs (Beside another git's gc nothing is dropped, below): they stay loose then, the log says why, and a later pack removes them.
- After each pack Zonewiki adds the new commits to the commit-graph (below), and at the start it writes one for a wiki that has none.

### The commit-graph

git's own maintenance would write a commit-graph, and it is off, so Zonewiki writes it (`WriteGraph` in `go/internal/history/gitstore.go`, `Repo.WriteGraph` in package `gitrepo`):
`git commit-graph write --reachable --changed-paths --split`, in the background beside whatever commits.
It holds, for each commit, a filter of the paths it changed (a Bloom filter, version 2 where git knows it),
so a log of one path (a page's history, its last change on the page view, whether a page was deleted, whether a name was ever used) reads only the commits that may have touched it, not the whole history.
`--split` writes what is new as a layer of its own, so a write costs the commits since the last one; git joins the layers as they grow.
The first write of a long history takes a second or two at 100,000 commits; until it is there, and for the commits since the last pack, git reads the history as it did without it.
It is a cache: the repository is whole without it, and git writes another from the commits.

A page's history follows renames without `git log --follow`, which reads every commit whatever the graph holds (Renames in the history in `docs/spec/rendering.md`).
A log of every path, as Changes, the deleted pages and who changed a page last read it, gets nothing from the filters: the deleted pages are read once and after that only from what was committed since (`ListDeletedPages`).

### Joining the packs

When the packs have become many or heavy they are made one, **with the differences between a file's versions computed anew** (`Repo.Join`: `git repack -a -l -f --window=50` as git calls `pack-objects` for it, with `--keep-unreachable`, which `repack` passes on only with `-d`).

**When** is decided by the packs' weight (`Repo.TimeToJoin`):

- there are more than 4 (`packsMany`) to join, and those beside the largest outweigh half of it;
- or there are more than 50 (`packsMost`, for a repository whose largest pack is mostly uploads).

A join reads the whole history, so it takes as long as the history is long.
By weight, a young repository joins after some hundred commits,
and a large one when what is new is half of what is joined, or after 2,500 commits at the latest,
with the repository at most half again its joined size meanwhile.
Where git's `pack.packSizeLimit` is set so low that a join itself writes more than 4 packs, they are to be joined again at once: every start and every 50 commits then read the whole history.

**No commit waits for the join** (`JoinPacks`):
the one pack is written beside whatever commits, on half of the machine's processors,
and only the packs it stands for (`Repo.Drop`) and what is loose and packed now are removed while no commit runs, which reads no object;
what is committed meanwhile stays loose, or in a pack `git add` wrote (a big file's), for the next pack.
The packs it stands for are listed under the commit lock before git reads what to join (a listing's wait for a commit): a pack `git add` writes is renamed into place before the index names its blobs, so listed beside the landing it would be dropped without them, its commit then naming blobs that are gone.
Every object of the packs is joined, whether anything reaches it or not (`--keep-unreachable`): a packed blob nothing reached when git read the refs and the index (a bulk add cut before its index write, its pack indexed again at start; a blob staged and staged away again) may be named by a commit meanwhile, since `git add` finds it packed and writes no copy, and a join of what was reached would drop it.
The cost: what no commit reaches stays, packed or loose (a cut add's blobs, undo's leftovers), until the start's prune takes it away two weeks after nothing reaches it (below).

A join has two hours (`joinTimeout`);
what git was writing when one was stopped is removed a day later (`removeStaleTemps`),
and a pack kept by hand (a `.keep` file) is left alone.
So is a cruft pack (git's `repack --cruft`: a pack of objects nothing reaches, each object's age in its `.mtimes`; a `.pack` with its `.mtimes` beside it, `Repo.joinable`):
it isn't counted, isn't dropped, and its objects aren't copied into the joined pack (`--keep-pack`), else each join gave them a fresh age and none ever grew old;
an object in it that a commit named since stays there, kept.
The packs, the `.keep` and the `.mtimes` files come from one listing of the folder, and git is told which packs to leave out by it (a `.keep` that comes and goes while it runs had its pack dropped without being joined); where it can't be listed, the join fails and nothing is dropped.
A pack without its `.idx` there, which git doesn't read (another git is putting it there), is neither counted nor dropped.
An index over several packs (`multi-pack-index`, or its layers in `multi-pack-index.d`, which git's own maintenance writes after a commit by hand) goes with the packs dropped, else `git fsck` fails over it.
The joined pack itself is never dropped: a join after one that was stopped before its drop writes it under the same name, which git says.

**Beside another git's gc nothing is dropped** (`Repo.Drop`).
A `git gc --keep-largest-pack` by hand (or one with `gc.bigPackThreshold` set) that lists the packs once the joined one is there may keep the largest old pack and remove the joined one: the old one dropped too, the history was gone.
So right before the drop, under the commit lock, Zonewiki looks that every pack the join wrote is there with its `.idx` (else such a gc is through), and that no gc runs: no `.git/gc.pid` and no `.git/objects/maintenance.lock`, or one older than 12 hours, git's own time (`Repo.gcRuns`).
The lock is the one of `git maintenance run`, which git starts by itself after a commit by hand and which writes no `gc.pid`; Zonewiki's own git calls start none.
It shows a detached maintenance only where that git holds it for as long as it runs; some gits may let go of it as they detach.
Without it a loose object is still kept by the look for an unfinished pack (below), while the drop has only its look at the joined pack.
Where either fails or can't be told, nothing is removed and the log says why; the packs left twice are made one by a later join.
Neither a join nor the start's prune's repack is begun while a gc runs, and the prune removes its old packs by the same drop, with the same look right before.
A `gc.pid` or `maintenance.lock` that a killed git left holds the removing of packed loose objects, joins and the prune up for 12 hours from its time; the log names the file.
So does one dated in the future, however far (git goes by it too: a gc under a wrong clock may be running); the log says the date and to remove the file if no gc runs.

**Nor is a loose object removed as packed beside another git's packing** (`Repo.Prune`; the start's prune before its `git prune`, which removes those too; `Repo.packsStay`).
A repack writes its pack under a temporary name first (`.tmp-<pid>-pack-<hash>` with its `.idx`), and git reads that one like any other.
A commit by hand of some thousand files started git's own maintenance, whose temporary pack held them all; Zonewiki, just started, removed the loose copies over it, that git failed for want of them and took its pack away, and the space's history was gone.
So right before, Zonewiki looks that no gc or maintenance runs, and then that no `.idx` in the packs' folder has another name than a finished pack's (`pack-*.idx`, or `loose-*.idx` from the maintenance's `loose-objects` task), however old it is; where one does, or the folder can't be listed, every loose object stays and the log says why.
A temporary pack that a killed git left with its index is never taken away by itself: the next join, which a refused removal doesn't hold up, or the start's prune takes its objects into its own pack, and the loose ones go then.
Until then every new object lies there twice, packed and loose, for 2,500 commits at the most where the packs are joined (`packsMost`, above): that costs disk space and a pack more at a start, and loses nothing.
A join takes in a temporary cruft pack as well, where it leaves a finished one out: its objects would be in no other pack once that git failed.

Not covered by the look: a git that puts its temporary pack there between the look and git's own reading of the folder, and then fails: for `git prune-packed` that is right after its start, while the start's `git prune` first walks all that is reached and removes the packed loose objects at its end, so there the gap is as long as that walk;
a bare `git repack -a -d --keep-pack=<the largest>` still running at the drop (it writes no `gc.pid`), or a gc that begins between the look and the last pack removed, the milliseconds it takes to remove some files, the same for a join and the prune: either may still remove the joined pack;
and a `.keep` set by hand on a pack once the join has listed it and taken away before the drop: git leaves out what nothing reaches in that pack, and it goes with the pack (what a commit names is joined).

Why `-f`: a file's versions become differences, so a task file written whole at every change takes what changed: about 0.4 KB a change with its commit and trees, once joined.
That needs `-f`: a pack of what was loose holds each file it touches whole once more, and a join without `-f` keeps what the packs have.
The task files' format makes no difference worth having (indented or a task a line, empty fields written or not).

### Pruning what nothing reaches

**What nothing has reached for two weeks is taken away, at a start, at most once in two weeks** (`pruneAtStart` in `go/internal/store/gitstore.go`, for each repository `PruneNow` in `go/internal/spacerepo/pack.go`; `Repo.PruneUnreachable` in package `gitrepo`).
Reached means named by a branch or other ref, a reflog entry, `HEAD` or the index, as git walks it (`--all --reflog --indexed-objects`).
Zonewiki writes no ref but the branch, and expires no reflog: a commit left by a reset or a rewrite by hand stays as long as its reflog entry (`git reflog expire` by hand makes such old history prunable).
The search for a lost settings file's users in commits no ref reaches (`userInObjects`, StartKind) finds what the reflogs keep, and less of what nothing does.

It runs first in the start's packing (`PackAtStart`, before its `packNow`, so no pack or join runs beside it), in the background, and **while no commit runs** (`CommitMu`) from its first check to its end:
a save waits for it, and so do the requests queued behind that save's page or task lock; reads go on.
It takes seconds, minutes on a wiki of GBs of uploads (it copies every object once: free disk about the repository's size), and has 10 minutes at most (`PruneTimeout`).

Its steps, each only when the one before it went through without a word on stderr:

| Step | What |
|------|------|
| leftovers | packs a stopped git was writing, a day old (`removeStaleTemps`) |
| checks | `git for-each-ref` lists every ref; `HEAD` names a branch with a commit (not detached, not unborn); no more than a tenth of the objects (each counted once) reach nothing, else it refuses with the counts; where nothing unreachable is old enough to go (every unreachable object loose, and none older: the objects `git prune -n` names, not its temp files or loose copies of packed objects), as on a new wiki or beside a git that is writing, it stops here, removes nothing and writes its mark |
| pack what is reached | git's `pack-objects`, called as for a join but with the differences the packs have, writes all that is reached into one pack under its finished name; a pack with a `.keep` stays out; where `ZONE_SYNC` is on the packs' folder is synced (`packFirst`; why: below) |
| repack | `git repack -a -l --cruft --cruft-expiration=<two weeks ago>` with `--keep-pack` for that pack and for each that has a `.keep` by the same listing, without `-d`, so it removes nothing: what nothing reaches and is younger in a cruft pack with each object's age (its `.mtimes`); the folder is synced again; then the same with `--keep-pack` for each pack just written and each that has a `.keep` by one listing (`--pack-kept-objects`: git looks for no `.keep` by itself, later), which writes a pack only of what another git wants again since; then the old packs are removed as after a join (`Repo.Drop`: right after a look for a gc, and only where the new ones are there), but not where a pack came or an old one changed meanwhile, and never one that had a `.keep` or no `.idx` as the second began, whose objects git leaves where they are (`repackCruft`; for that time the repository is there twice). None is begun while another git's gc runs: the prune fails there; a repack that fails takes the temp files written since it began along (not beside a gc, whose they may be), a prune refused for another reason takes none; git older than 2.37 has no `--cruft`: git is asked before anything is written, and the log says so |
| prune | `git prune --expire=<the same time>`: the loose objects nothing reaches that are older |
| graph | the commit-graph written anew (`--split=replace`), since it may name a pruned commit; failed, the commit-graph's files are removed (git reads the history without them, and the next pack writes it whole), no mark, and the next start prunes again |
| mark | `.zone/pruned`: when, in unix seconds |

It runs only where this Zonewiki holds the folder's lock (One Zonewiki per folder), and only when due: no mark, one that can't be read, one in the future, or one two weeks old.
A step that fails or runs out of time is logged with git's words, writes no mark and takes nothing more away in that space; the others are pruned, and the next start tries all again.
Out of time, git is killed with every process it started (its own process group, for every git call: `stopTogether` in package `gitrepo`): a repack's `pack-objects` left running finished a `.tmp-` pack that git reads as a pack, a later `prune-packed` took the loose copies, and the temp pack was removed a day later, the objects with it.
A `.tmp-` pack whose index is there is never removed as a temp file (`removeTemps`); the next join or prune takes it into its pack.
**What is reached has a pack of its own before `git repack --cruft` begins**, because that one keeps its first pack under a temporary name (`.tmp-<pid>-pack-<hash>`) until its end.
Another git's `repack -d` or `prune-packed` beside it removed the loose copies of what that pack held, repack's second `pack-objects` failed for want of them, repack took its first pack away, and the history since the last pack was gone.
Now that prune fails, loses none of it, and the next start's goes through; the history is read once more for it.
What a person's git commits or adds between that pack and the prune's end is still only loose or in repack's temporary pack, so the same rare meeting can cost those objects; so can a repack stopped by a signal just then, and that one also the younger objects nothing reaches.
A packed object's first age is its pack's time (when it was joined), so it is kept at least two weeks, maybe longer.

Stopped at any step, nothing reached is lost: git writes a new pack whole before it removes an old one, and with `ZONE_SYNC` on its name is on disk by then, so a power cut loses nothing either; packs left twice are made one by the next prune or join.

| Stopped | Left | Mended by |
|---------|------|-----------|
| writing the new packs | `tmp_pack_*`, `.tmp-*` in `objects/pack`, the old packs whole | the next start's sweep of cut temp files (`cutPacks`), or `removeStaleTemps` a day later |
| the new pack in place, its index not yet | a pack without its index | the start's `mendPackIndex` indexes it |
| before the old packs are removed | objects in two packs | the next prune or join |
| removing the old packs (index first) | a pack without its index, or a stray `.rev` or `.mtimes` | `mendPackIndex`; a `.mtimes` without its pack is no cruft pack |
| pruning the loose objects | some old ones left | the next prune |
| before the mark | no mark | the next start prunes again |

Not covered: a person's own git writing in the folder during a prune that removes something (git's own documented race, as beside `git gc`: `prune` removes an emptied object folder that git may have just made, and that `git add` fails; a start where nothing unreachable is old enough removes nothing), a backup copying `.git` file by file during it (stop Zonewiki, or use `zonewiki export`, Backups), and a repository that another uses as its alternate (`objects/info/alternates` elsewhere naming this one): that one loses what it borrowed and only this repository reached.
A partial clone isn't pruned (git warns of its promisor remote as it lists the objects, and each repack writes its promisor packs anew): the prune stops before its repack.
A `.git` that is a file naming the repository elsewhere is pruned like any other; but there git removes the old packs itself (`git repack -d`), and Zonewiki looks for a gc only before and after it packs what is reached, not once that repack runs.
Its packs are never joined by Zonewiki, so there a prune that fails at every start leaves one more pack of the whole history each time, until a prune goes through or a `git gc` by hand.

### Uploads

**Uploads are left out of the comparing** (`NoDeltaForUploadsIn`):
`-delta` for each uploads' folder, in the repository's own `.git/info/attributes`, which is in no commit, written at start beside what is there (the line that keeps files as they are stored among it: A repository's filters and config in `docs/spec/security.md`).
In format 4 each space's repository gets the two its folder has, `_assets/**` and `_tasks/files/*/_assets/**`.
Images and PDFs have no differences worth finding, and comparing them makes a join many times slower.

## How big a wiki can be

Zonewiki keeps no index of the wiki's pages or tasks in memory beyond per-page caches:
a page view walks the wiki's folders and looks at every page's links (cached by the file's mtime, so one `stat` a page) for its backlinks,
and reads the open tasks' file whole,
once a request (`OpenTasksFor(rq)`),
for the Tasks links' counts and the page's linked tasks;
the tasks API reads the task files whole.
So a request grows with the wiki.
Measured through the real handlers (`go/internal/web/bench_test.go`; `go test -run '^$' -bench . -benchtime 20x` in `go/`), warm, on a 16-core desktop in 2026-11:

| Request | Wiki | Time |
|---------|------|------|
| A page view | 1,000 pages, 500 open tasks | 4 ms |
| A page view | 5,000 pages | 10 ms |
| A page view | 20,000 pages | 50 ms |
| A page view | 1,000 pages, 5,000 open and 20,000 closed tasks | 27 ms |
| `GET /api/tasks` | 500 open tasks | 3 ms |
| `GET /api/tasks` | 5,000 open tasks | 31 ms |
| The page list (`/api/pages-list`) | 1,000 pages | 3 ms |
| The page list | 20,000 pages | 92 ms |

A personal wiki or a team's is far below where this is felt; past some ten thousand pages or open tasks every view pays for it, and a NAS's disk and CPU bring that point closer.

Who changed a page last, which a search result says (Who changed a page last in `docs/spec/search.md`), measured the same way (`BenchmarkWhoChanged`, its function rather than a route):

| What | Wiki | Time |
|------|------|------|
| The scan of the history, at a run's first search | 1,000 pages, 5,000 commits | 42 ms |
| The same | 20,000 pages, 100,000 commits | 2.2 s (git's log alone: 2.1 s) |
| A search after a commit | 20,000 pages, 100,000 commits | 1.6 ms |
| A search when nothing moved | 20,000 pages | 7 µs |

The pages' last commits take some 160 bytes a page in memory.

Changes and a page's history read git's log, and each commit costs git a walk of the trees it changed, so what lies beside a changed folder counts:
in format 4 each space is a repository of its own, so only what lies in the same space does, however many users and spaces there are.
In formats 1 to 3 the whole wiki is one repository, and that is why the users' folders are in `spaces/~/` there and not beside the made spaces' in `spaces/`.
Measured for those formats with git's log alone (`log --no-renames --name-status`, packed, with a commit graph) on a generated wiki of 2,500 users, 500 spaces and some 85,000 files, in 2026-12:
a history written in this layout reads its newest 500 commits in 38 ms and all of it in 1.4 s, as one with `private/` and `groups/` at the top did (37 ms, 1.3 s), where one with the users' folders beside the spaces' took 53 ms and 3.2 s.
An upgraded wiki's older commits keep the shape they were made in, so what this layout saves is in the commits made after the upgrade.
Zonewiki 0.8's move into `spaces/` is one commit that names every file it moves (85,447 on that wiki): until 500 commits have come after it, the newest 500 take some 70 ms where they would take 33 ms without it.

A page's history, a link to a deleted page and the deleted pages in a long history (100,000 commits) are measured by the bench's `test_a_long_history` (The bench in `docs/spec/testing.md`), against the budgets in `tests/bench_tasks.py`: a page's history in some 0.1 s, as it is in a short one, with the commit-graph (above).
Page writes run one at a time (the page lock, `WithPagesLocked`), each with its git commit (a few git processes), so a wiki is not for many people saving at once.
Closed tasks cost nothing until they are looked at: a page view doesn't read their files.
Most of what grows in a page view is the walk (`ListedStats`), which reads every folder and takes each page's mtime with a `stat`, since a folder listing has none.
What would lift the ceiling, when it is needed: a kept listing of the pages and an index of who links to whom, so a view asks only for its own page's backlinks.
That needs a sure sign of a file changed by hand or by git, which the walk sees at the next view, and backlinks still filtered for each reader.
A cheaper walk would only make each page cost less.
The task files are already parsed once and kept until a file's time, size or inode changes (`parsedFile` in `go/internal/taskfiles`).

## From Zonewiki 1 (or Leaf)

Zonewiki takes nothing over from an older Zonewiki's files (Older data in `docs/spec/tasks.md`).
A wiki last run by Zonewiki 1 (or Leaf) is started once with the last Zonewiki 1 release (it moves `.leaf/` to `.zone/` and `_deck/` to `_tasks/`), then once with Zonewiki 1caf0d78 or older, which takes its lists and views over, before this one; `[[deck …]]` embeds and Zonewiki 1's names (`/deck`, `leaf_help`, `LEAF_…` in `.env`) are rewritten by hand.
