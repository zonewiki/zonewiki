# Zonewiki

A self-hosted, browser-based wiki with built-in tasks and quick notes, for one person or a team of up to a hundred, and their AI assistants.
Markdown files are served and rendered at runtime by a Go server (one binary).
Pages can be edited directly on disk or via an in-browser editor.
Full-text search runs server-side.
Tasks (lists, assignees, dates, series) and Notes (quick notes filed into the wiki later) sit beside the wiki as modules and share its links and search; tasks are stored as JSON, not markdown (see Goals & Principles).
With users, every page and task is in a space: a user's own (private), a made space with a member list, or the main space (everything outside `spaces/`); a group is only people, named on member lists. Assistants reach all of it over MCP, a connection limited to some spaces.

---

## Meta

- **Keep this file and the spec up to date** — whenever the commands, constraints, or conventions change, update `AGENTS.md`, and `docs/structure.md` when the project structure does; whenever a feature's behaviour changes, update its file in `docs/spec/` (see Spec).
  Do it in the same change.
- **Keep the manual up to date** — a change users see (a feature, a label, a step, a setting) updates its page in `docs/manual/` in the same change, as it updates the spec.
  The manual is for users, the spec for whoever builds Zonewiki: the manual says how to do things in what a user sees and clicks, briefly, and links to the spec for the full rules (see Manual).
  The manual, the README and the spec are also Zonewiki's help: `/help` shows the manual in the browser, and the MCP tool `zone_help` serves all three to assistants answering users' questions about Zonewiki (the manual's passages first), so a feature's spec should say how to use it, not only how it is built.
- **Commit messages** — a short subject (at most 72 characters) that says what the commit does, in the imperative ("Give shared lists owners", "Fix the tab bar's touch times"), a blank line, then the body: why, what was found on the way, what the tests cover, wrapped at about 72 columns.
  The explanation goes in the body, never in the subject: GitHub's commit list and blame cut a subject at about 70 characters.
  Older commits state the result instead ("A shared list has owners"); they stay as they are.

## Spec

How each feature behaves, in detail, lives in `docs/spec/`.
Read the file for the area you are working on before changing it (its headings say what else it covers):

| File | Covers |
|------|--------|
| `docs/spec/routes.md` | Every route, the task API, what a page view shows, side columns |
| `docs/spec/rendering.md` | The page view, Zonewiki's markdown, wikilinks, frontmatter, math and diagrams, version history, how a page write is made, templates, client code, styling |
| `docs/spec/editor.md` | The in-browser editor, its helpers, rename, importing pages, the mobile editor, several editors |
| `docs/spec/navigation.md` | Search modal, deleted pages, modules, watching, sharing mode, notes, keyboard shortcuts, presentation mode |
| `docs/spec/search.md` | Full-text search: syntax, results, who searches what; indexing, ranking, semantic search, measuring retrieval |
| `docs/spec/mcp.md` | The MCP server: connecting, the tools, what every write does, guides, `zone_help` |
| `docs/spec/tasks.md` | Tasks: syntax, dates, views, history, comments, mail, lists and who sees them, a task's files; storage |
| `docs/spec/security.md` | Principles, sessions, the settings file, the permission model, public wikis, OAuth, the checks, CSP, limits, supply chain (pins, vendored libraries) |
| `docs/spec/users.md` | Several users: `.zone/config` and its commands, roles, groups, invites, spaces and their member lists, moves to another space, commit authors |
| `docs/spec/deployment.md` | Containerfile, compose, `run.sh`, `.env`, CI, mail, network, the data directory and its format, backups, export and import, packing, size |
| `docs/spec/testing.md` | The harness, the guards (and the access code file by file, the catalog, the layers), where tests live, suites and the bench, asking about the code, secret scanning |

The spec and this file are written a sentence a line (a long sentence a clause a line; a list item's following lines indented under its text), so a change shows as the sentence that changed, not as its paragraph.
Markdown joins the lines when it renders them.

A spec file is Zonewiki's help as much as its design (`zone_help` hands it out by section), so it is laid out for a reader:
per feature, how to use it first (what a user sees and does), how it works after (the code, the files, the reasons);
enumerations (routes, tools, keys, shortcuts, syntax) as tables, a cell a line or two, the detail in a section below;
real headings, not long bullets with a bold label, and each heading unique in its file (`go/internal/wiki/manual.go` finds a section by it);
and the rule as it is now, not how it was measured: measurements and test results go in the commit message (a spec says where the current numbers live, as How big a wiki can be in `docs/spec/deployment.md` does).

## Manual

`docs/manual/` is Zonewiki's manual, for users: `README.md` is its contents and fixes the reading order, one file per area (getting started, pages, writing, history, notes, tasks, search, getting around, teams, assistants, the wiki guide, your data, importing notes, running Zonewiki yourself).
It is in the browser at `/help` (Help in `docs/spec/routes.md`), in `zone_help`, and on zonewiki.com (`zonewiki manual DIR` writes it out as HTML).
The site's copy is a build of main's manual, made apart from this repository: a change here shows there only once the site is rebuilt from it.
It is written like the spec, a sentence a line, with headings unique in a file, but for a person in a browser: what to click or type and what happens, the words on the screen in **bold**, no function or file names of the code, only what is built.
A page stays readable in a few minutes; the full rules are a link away (`../spec/tasks.md#views`).
Links are written for the files (`tasks.md#lists`, `../screenshots/page.png`), and `tests/test_help.py` fails for one that leads nowhere, a heading renamed included.

---

## Goals & Principles

- **Simple over clever** — minimal dependencies, no build step, no bundler
- **Markdown is the source of truth** — `.md` files in the data directory (`$ZONE_DATA`) are the wiki content.
  Deliberate exception: Tasks live in `_tasks/tasks.json`/`_tasks/closed.json` (a list's in `_tasks/lists/<name>/`) and their lists in `_tasks/lists.json` (structured fields, concurrency-safe writes) — still plain files, still git-versioned, but not markdown.
- **Editable two ways** — edit files in any text editor, or click "Edit" in the browser
- **First-class for people and for their assistants** — more and more of a wiki is read and written by an AI assistant acting for its user, so an assistant is a user's second pair of hands, not an add-on;
  and a person's UX is never traded for an assistant's, nor the other way round (Zonewiki must be as good in the browser as if no assistant ever used it):
  what a person does in the browser an assistant can do over MCP, through the same operations (never a second implementation) and never with more than its user;
  what an assistant did is seen, told apart from its user's own work and undone as easily as it was done;
  and the wiki stays plain files that any model, tool or person reads without Zonewiki.
  Zonewiki is the memory and the rules, not the assistant: it brings no model of its own to chat with.
- **Good UX** — a feature is done when it is easy to use, not when it works: few steps, the obvious thing where a person looks for it, and nothing to learn that the screen could say.
- **Conceptually sound and clean** — a few ideas that hold everywhere (a page's place, a list's members, who may write), each said once and used by every door; a new feature fits them or the ideas change, never a special case beside them.
- **Nice looking** — clean typography, readable line lengths, good contrast
- **Searchable** — server-side full-text search across all pages
- **Secure by default** — a wiki holds what people would not publish, so every door (browser, MCP, files, mail links) is closed until it is opened on purpose, and a new feature adds no way around a rule that holds elsewhere.
  Least privilege: a token, link or user can do what it was given and no more, and a leaked one is limited, expiring or revocable.
  Input is untrusted (escaped on output, checked on arrival), secrets stay out of git and logs, and `docs/spec/security.md` says what each protection is and tests prove it.
- **One robust permission model** — who may read, write or administer a page, a task, a list or a folder is decided in one place that every door asks (the web UI, MCP tools, search, history, exports, mail digests), never re-implemented per feature.
  It denies by default, is the same for a person and for an AI agent acting for them (an agent never has more than its user), and what a user may not see doesn't appear in a search result, a count, a link preview or an error message.
  A rule is easy to read and to change, and tested at each door, including that a denied thing is really denied.
- **Scalable** — a wiki stays fast as it grows in pages, tasks and users (tens of thousands of pages, a team of a hundred):
  a request doesn't cost in proportion to the whole wiki where an index can answer it,
  and what is said about size is measured, not assumed.

---

## Tech Stack

A Go server (`net/http`, `go/`), one process, one binary; markdown rendered by `goldmark` with Zonewiki's rules (`go/internal/render/markdown.go`); views in Go `html/template` (`go/internal/web/templates`, embedded, auto-escaped: what every page's layout shows is a typed `pageShell`, a view's data a struct embedding `view`, and `page()` takes nothing else).
The browser's code is plain ES modules and custom classless CSS (`public/`), with highlight.js, KaTeX, Mermaid and the headings' font vendored in `public/vendor/`; the editor a `<textarea>` with live preview.
Search is BM25 (`go/internal/textsearch`), optionally fused with semantic search run in Go (`go/internal/semantic`, `go/internal/encoder`); storage is plain `.md` files in `$ZONE_DATA` (tasks in `_tasks/*.json`); Compose with Podman or Docker; tests are `go test`, pytest over HTTP and Playwright.
No build step for the browser code (no bundler: the server serves `public/` as it is).
The binary carries `public/` and the docs too (`go:embed` in `zonefiles.go`), but a checkout's folders win, so an edit there needs no rebuild.
No database.
Auth is optional (a password, or users; see Key Constraints).
The full table (fonts, the look's tokens, the base image) is Tech stack in `docs/structure.md`.

---

## Project Structure

The repository's layout, a line for each file and folder and what it is for, is in `docs/structure.md`.
Read it before looking for where something lives; when the project structure changes, update it in the same change.

Page content does not live in the repo tree.
It lives in the host directory pointed to by `ZONE_DATA` (default: `~/zonewiki`), where markdown files sit at the root and in folders (a folder is part of the slug, see Key Constraints) and uploads live under `_assets/`.

---

## Running

```bash
./run.sh            # build the image from the checkout and start Zonewiki (default: "up"), via compose.build.yaml
./run.sh build|up|down|logs|update   # beside compose.yaml alone (no checkout), run.sh runs the prebuilt image instead
./run.sh test       # gofmt + go vet + go test -race, then the unit/API tests, in the tools image (extra args go to pytest)
./run.sh e2e        # browser tests + tasks-core.js (Node) tests in the tools image
./run.sh flaky [N] [pytest args]  # chosen browser tests N times each (20) on a busy machine: finds a test that fails now and then
./run.sh bench      # the tasks at a team's size against their budgets, then under the race detector (CI's bench job)
./run.sh retrieval  # search on the sample wiki (tests/retrieval) against its floor, by keywords and by meaning (CI's retrieval job)
./run.sh binaries   # the release binaries (Linux, macOS; amd64, arm64) into dist/, with SHA256SUMS (CI's release job, on a v* tag)
./run.sh leaks      # scan the git history for secrets (gitleaks, in the tools image)
./run.sh ask CMD…   # gopls, ast-grep, a quick go build or go vet in one long-running tools container (ask-stop stops it)
./run.sh screenshots  # redo the README's screenshots from a sample wiki
./run.sh eval [FILE]  # measure retrieval on your wiki (questions in FILE, default _eval/retrieval.json in the wiki)
./run.sh user|group|space|config …   # the users, groups, spaces' member lists and settings in the wiki's settings files (Commands in docs/spec/deployment.md)
./run.sh export > FILE, import < FILE  # the whole wiki in one file, with its history and users, and a wiki made from one in an empty folder (zonewiki export, zonewiki import)
```

Zonewiki is at **http://localhost:5080**.
The deployment's settings are in `.env` (gitignored; `ZONE_DATA`, `ZONE_ALLOW_REMOTE`, `TZ` …, read once into `Cfg`); the wiki's own (users, password, MCP token, hosts, locale …) are in the wiki's settings file `.zone/config`, kept out of git and reloaded when it changes (`Settings()`).
The wiki lives outside the repo, in `ZONE_DATA` (default `~/zonewiki`), which must exist (unset, the binary makes `~/zonewiki`): pages at its root and in folders, uploads in `_assets/`, tasks and their lists in `_tasks/`, the settings file, the search index files, the semantic cache and session key in `.zone/`.
Details: `docs/spec/deployment.md`.

Without the container (Go 1.27; `GOEXPERIMENT=simd` builds semantic search's model at full speed, a plain build many times slower):

```bash
(cd go && go build -o zonewiki .)
go/zonewiki                                      # http://localhost:5080, the wiki in ~/zonewiki (ZONE_DATA=… for another), the checkout's public/ and docs/
ZONE_DATA=~/zonewiki go/zonewiki eval FILE       # measure retrieval
```

`zonewiki --help` lists the flags, commands and environment.
Flags are written with two dashes everywhere (`--addr :8080`, `user add NAME --mcp-token`); one dash works too.

### Asking about the code

The tools image has gopls (Go's language server) and ast-grep (a search by syntax tree): `./run.sh ask CMD…` runs one in a long-running container (`./run.sh ask-stop` stops it), from a worktree too, and only for questions; the checks keep their own containers.
Before looking for where a Go name is declared, called or used, or renaming one, read Asking about the code in `docs/spec/testing.md` (the recipes, the container).
A rename changes the code, not text: the guards' lists (`"file.go function"` in `go/access_guard_test.go`, `go/structure_guard_test.go`) and the comments that name the function are changed in the same commit.

---

## Styling Guidelines

No external CSS frameworks: `style.css` and `tasks.css` (the task app's) stay self-contained; light and dark by `prefers-color-scheme`; content at most `720px` wide; phones from `640px` down (the editor fully usable there), side columns from 1320px; the settings and admin pages share one look (`.sheet.settings`).
Before changing the look, read Styling guidelines in `docs/spec/rendering.md` (fonts, sizes, the nav, the breakpoints).

---

## Tests

**Always run the full test suite before and after making changes to the server (`go/`).**

**A change to search (chunking, tokens, ranking, the model) is held to the retrieval floor** (`tests/retrieval/`, its `README.md`): `./run.sh test` fails when the keyword ranking finds less, or more, than `floors.json` says, `./run.sh retrieval` measures the hybrid ranking too. Raise the floor with a gain, in the same commit; never tune the sample wiki to a question.

**Always add tests as part of the same change** — whenever a new feature is implemented or a bug is fixed, add tests covering the new behavior (and, for bugs, a regression test that fails without the fix).
A feature or fix is not complete until it has test coverage.

**Do not accept flaky tests** — a test that fails once and passes when run again has failed: the suite is not green because a second run was.
Don't merge, publish or deploy on it, whatever code the test is about and whether or not the change touches it.
Find why it fails now and then (`./run.sh flaky [N] -k <test>` runs it N times on a busy machine) and fix the test or the code first, or stop and say so.

Two kinds of tests: **Go tests** (`go/*_test.go`, `go/internal/*/`) for what is inside the server; **pytest** (`tests/`) for what a user or client reaches over HTTP, against the real server, a temp wiki and server per test; prefer an HTTP test when the behaviour shows through a route.
Settings a test changes go in `tests/settings.py` (`monkeypatch.setattr(settings, "PASSWORD", "pw")`); helpers and fixtures are in `tests/conftest.py`; pytest runs in parallel (`-n 0` for one process), so tests share nothing outside `tmp_path`.
Before writing a test, read Harness, Where tests live and Suites and runs in `docs/spec/testing.md` (fixtures, the browser tests' gotchas, the parallel runs); browser tests skip without Playwright, Node tests without Node; keep the `playwright==` pin in `tests/requirements.txt` equal to `Containerfile.tools`' image tag.
CI runs the same `run.sh` commands in the image `Containerfile.tools` builds, so a dependency or a test command changes in one place.

**Secrets never go into the repo.** Turn on the pre-commit hook once per clone (`git config core.hooksPath .githooks`): it refuses a commit whose staged changes contain a secret (gitleaks); CI scans the whole history (`./run.sh leaks`; Secret scanning in `docs/spec/testing.md`).

---

## Dependencies

`go/go.mod`: `github.com/yuin/goldmark` (markdown), `golang.org/x/text` (search's case folding and NFKD).
Nothing else; add a dependency only when it clearly pays for itself.
**Everything is pinned to an exact version** (Go modules by `go.sum`, Go, gitleaks, ast-grep and the model by version and SHA-256, base images by digest and CI actions by commit, never by tag alone): to update, raise a version, run `./run.sh test` and `./run.sh e2e`, and commit the new pins; `tests/test_image.py` checks that they agree.
**What Zonewiki ships keeps its license notices** (`THIRD_PARTY_LICENSES`, a vendored library's `LICENSE`; `tests/test_image.py` checks).
The browser's libraries (highlight.js, gemoji, KaTeX, Mermaid) are vendored in `public/vendor/` as downloaded: no CDN, no npm, and pages load nothing from other hosts.
Before adding or updating a dependency, a vendored library, the model or a pin, read Pins and vendored libraries in `docs/spec/security.md` (each library's files, the update steps, the model's `simd` build, the tests' packages and ESLint).
GitHub's code scanning is told which functions check a path, a redirect or HTML in `.github/codeql/extensions/zone-go/models.yml` (Code scanning in `docs/spec/security.md`): a check that is renamed or moved takes its row along (`tests/test_image.py` fails for a row without its function), and only a function that really checks gets one.

---

## Key Constraints

Rules an agent would break without noticing.
Each says what to do and where the full rule and its reasons are; read that before changing the area.
Where a guard is named, it fails for a forgotten step; where none is, only the review catches it.
When a guard fails, read its message and do what it asks; its detail is in Guards in `docs/spec/testing.md`.

- No database, files are the only storage; no build step or bundler for the browser code.
- **One permission model** (the access code in `go/internal/wiki/`: `place.go` what a place is and where it is kept, `membership.go` who is in one, `access.go` who may see and change what, `placewords.go` how a place is said and shown; The permission model in `docs/spec/security.md`):
  every route and tool that shows, lists or changes a page, task or list asks it (`CanSee`, `CanWrite`, `CanSeePath`, `CanSeeTask`, `CanSeeList`, `CanWriteList`; of a place `Place.Sees`, `seesTasksAt`, `Place.Writes`, `MayWriteTasksAt`), denies by default, and holds for `Visitor` too: never test `user != ""`.
  A page's or list's place is who sees it (`PlaceOf`, `OwnerPlace`): nothing outside `spaces/` is everyone's by its place alone; code that asks "is this private" says which it means (`Place.Shared`, `Place.Own`, `Place.Within`).
  Who is in a place is one question, `Place.member`, answered from the place's member list (none, or one that can't be read: no one's); who is in a group (`MemberOf`, `GroupMembers`) is a fact about people, never asked to decide which page, task or list an asker sees.
  A place's kind and name are read only in `place.go`, `membership.go` and `placewords.go`; elsewhere code asks the place, which comes from `PlaceOf`, `PlaceAt`, `OwnerPlace`, `PlaceOfTask` or `Everyone()`, never from a `Place{…}` written out; a place nobody named (`Place{}`) is no one's.
  A place's folder is put together only in `place.go` (`Place.Folder()`, `UserFolder`, `SpaceFolder` …), a route is spelled where it is registered, and nothing in `place.go` takes an asker.
  A new route or tool gets its probes in `tests/test_places.py` (and `tests/test_narrowed.py`), which fails until it has them.
  Guards: the seven of the access code in `go/access_guard_test.go`, each with a list of today's exceptions that only gets shorter (`TestTheKeptFoldersAreBuiltInOnePlace`: folders; `TestAPlacesKindIsNamedInOnePlace`: kinds; `TestMembershipIsAskedInOnePlace`: groups; `TestAPlaceIsWhatItIsWhoeverAsks`: no asker in `place.go`; and the write and connection guards below); beside them `TestAPageIsWrittenInOnePlace` (a page written only through `writeFiles`).
  They count names: new code that decides by calling a function on a list passes them, and only the review catches it.
  Before changing the access code or adding a door, read The access code, file by file in `docs/spec/testing.md`: what each file alone says and what is counted where.
- **Who asks is an asker, not a name** (Who asks is an asker in `docs/spec/security.md`): a permission takes `userOf(r)` / `rq.User`, never `AsUser(name)`; a commit's author or a name written out is `Asker.Name`.
  Ownership and who is in a place are answered only in `go/internal/wiki/membership.go`, never by comparing with `user.Name` or by asking the settings with an asker's name; "is this task private" is `Task.Private()`, never `Owner == ""`.
  A connection's limits (`Asker.HasPrivate`, `HasSpace`, `NoPrivate`, `OnlySpaces`) are never read to decide outside `Place.member`: ask the place, `hasPrivate` or `LacksPrivate`.
  Guards: `TestAskersAreMadeInFewPlaces`, `TestWhatIsTheirsIsAskedInOnePlace` (a narrow regex, easy to slip past), `TestAConnectionsLimitsDecideInOnePlace`.
- **A write asks with what it writes** (A write, in Who asks is an asker in `docs/spec/security.md`): `CanWrite` with the page, `CanWriteList` with the list, or with the place it goes to `Place.Writes` (pages, files) and `MayWriteTasksAt` (tasks, lists); what offers a write asks the same.
  Never the user alone (`ChangesNothing`, `MayWriteTasks`: for where there is no place to ask with, each use listed with its reason), never `IsViewer`, and never a place made up to have one (`Everyone()` where what is written isn't everyone's).
  `Place.Writes` doesn't ask who sees the place: ask `Place.Sees` too, or `CanWrite`/`CanWriteList`, which ask both.
  Guards: `TestAWriteIsAskedWithWhatItWrites`, `TestAWriteIsAskedWithItsOwnPlace`.
  Viewers and read-only connections write nowhere (`ChangesNothing`); a writing MCP tool says so in `ToolTable`; a token becomes an asker only in `mcpAuthorized`.
  A new write route gets a probe in `tests/test_roles.py`.
- **A task's owner is a type** (`taskmodel.Owner`, `go/internal/taskmodel/owner.go`; The code in `docs/spec/tasks.md`): whose tasks and lists are is made by `SharedOwner`, `UserOwner(name)`, `SpaceOwner(group)` or `ParseOwner(text)` and asked by its methods (`Shared`, `User`, `Group`, `Personal`, `Private`), and written as text only with `String` (a key, a message).
  Outside that file, the task store and the access code too, an owner is never compared with a string, converted, or taken apart or put together as text (`owner == ""`, `"@" + g`, `strings.HasPrefix(owner, "@")`); who sees an owner's tasks is `OwnerPlace(owner)`.
  Guard: `TestAnOwnerIsAskedNotSpelled` (an empty list).
- **A move to another space is asked** (`checkReaders`: whoever writes in both, the question first; `mayNarrowTask` for a task; Who may move a page to another space in `docs/spec/users.md`): no move may skip it.
  A shared task never goes into a private list, a private one leaves only with `share` (`applyList`).
  A group's name is never reused for another (`GroupNameTaken`), nor a space's (`SpaceNameTaken`: what the history or a watch holds under it would be a stranger's), and what a non-admin may change in the settings file stays one group they own (`go/internal/wiki/groups.go`): don't widen either.
- **A task's files** go to `_tasks/files/<id>/_assets/` of the task's space's folder (`TaskFilesFolder`), never the shared `_assets/`, and go with the task to another space in the task write's commit (`carryTaskFiles`); their past is the folder's space's (`seesTaskFilesPast`, `CanSeeInHistoryAt`), so a new task's dialog's files wait in the uploader's own space.
  Before changing them, read A task's files in `docs/spec/tasks.md` (refused beforehand, mended at start, who sees them by a path in `docs/spec/security.md`).
- **Guides are their owners'** (`guideRefused`): the wiki's guide (`wiki-guide`, the top's `AGENTS.md`/`CLAUDE.md` and the pages they pull in) an admin's, a folder's `AGENTS.md`/`CLAUDE.md` its space's owners'; a guide pulls in only pages of its own place. The wiki's guide is a place of its own, read by every user (`Place.WikiGuide`), and found in a list, search or history only by who is in the main space (`Place.Finds`, `CanFind`): a door that lists asks that, one that opens a page by its name `CanSee`.
- **Gates for new routes**: one that must answer before a login is set goes in `setupExempt` (First run); one visitors may reach goes in `visitorRoutes`/`visitorEdits` and in `tests/test_public.py`, only after checking it answers nothing of a task, a note or a private page (Public wikis); a viewer's write in `viewerWrites`.
- **Don't loosen the doors** (each in `docs/spec/security.md`): `/mcp` needs a token; OAuth's rules (registered redirect URIs only, PKCE, Allow takes the password, hashed tokens, one-use refresh); tokens and passwords are made or changed in the browser only for oneself, with the password again (`go/internal/web/assistant.go`, `go/internal/web/password.go`), a mail address too, and no mail goes to an address its owner didn't confirm (`go/internal/web/email.go`: only a confirmation, sign-up or the host writes `email`, which `mails` asks for); the Host check (`hostAllowed`) and the Origin check (`crossSite`); the page policy (`pageCSP`: no source added, no inline script or `on…=` handler or `eval`); body caps and `storage-max` (an edit, delete or rename always goes through); login throttling.
- **Sessions**: renew one with `renewSession` (keeps the id), never `setSession`; signing out ends it everywhere (`go/internal/web/signout.go`).
- **The settings file** `.zone/config` (hashes only) and all of `.zone/` stay out of git and are never shown; the commands write it 0600; a broken reload keeps the settings from before; it changes only between requests (`betweenRequests`). See The settings file in `docs/spec/users.md`.
- **Paths**: check every path with `SafePath()` before reading or writing (inside the wiki, no `_…`/`.…` folders, no symlinks, no control character or backslash); a path handed to git names one file (`GIT_LITERAL_PATHSPECS`), don't turn that off.
  Slugs are paths relative to `ZONE_DATA` without `.md`, lowercase with hyphens and `/` (`mdtext.ToSlug()`), and a `~` only as the first letter of a user's folder, `spaces/~<user>/` (`UserMarkPlaced`: `SafePath` opens no other); `IterPages()` skips `_*` and hidden folders.
- **A page write is an operation in `go/internal/wiki/pageops.go`**, under `PagesMu` taken by the door (`writesPages`, `ToolWritesPages`), lock order `PagesMu` → `TaskFiles.Lock` → `CommitMu`; it keeps text not yet in git (`keepPending`) and returns `GitCommit`'s error.
  Code writing a task file itself calls `TaskFiles.Hold()` first, or writes it with `TaskFiles.WriteHeld`, which does both.
  A new write gets a test through each door in `tests/test_page_writes.py`; no guard catches a miss.
  See How a page write is made in `docs/spec/rendering.md`.
- **One process.** The binary serves with `net/http` (at most 100 connections, idle ones closed after 60s); Zonewiki must stay a single process: the page and task locks (`PagesMu`, `TaskFiles`' lock), the page/search caches, the throttles and the semantic-search worker live in its memory, so two processes on one wiki lose page and task writes.
- **The wiki's timezone** (`timezone`; The wiki's timezone in `docs/spec/users.md`): the time is `Now()`, the day `Today()`, a time to show `t.In(Zone())`; never `time.Local` or `.Local()`, which are the process's.
  Guard: `TestTheZoneIsAskedInOnePlace`.
- **The data format** (`.zone-format`, `WikiFormat` in `go/internal/wiki/wikiformat.go`): a change to what Zonewiki keeps in git that an older Zonewiki would misread raises it, with a start-up step that writes the new number in its own commit (The data format in `docs/spec/deployment.md`).
- **No new state of the process, no longer functions**: a variable at the top of a file that changes while Zonewiki runs (a cache, a lock, a count, a setting) is not added, nor a function made longer than 100 lines; what is there today is listed and only gets less.
  What a wiki keeps is a field of `Wiki`, and a function that reaches it is a method of `*Wiki` (receiver `wk`), in the web of `*Server` (`sv`), in the tools of `*Tools` (`tl`); package main hands `wk *wiki.Wiki` first, and no variable holds a wiki.
  Before adding such a function or a variable at the top of a file, read What a wiki keeps, and who reaches it in `docs/spec/testing.md`.
  In the browser's code HTML is not put together as text in new places (`innerHTML = …`), and the code passes ESLint.
  Guards: `TestTheProcessKeepsNoNewState`, `TestNoFunctionGetsLonger` (`go/structure_guard_test.go`), `tests/test_js_guards.py`.
- **The Go code is packages whose imports point down** (from the bottom: the leaf packages, `go/internal/render`, `go/internal/semantic`, `go/internal/wiki`, `go/internal/mcp`, `go/internal/web`, package main in `go/`): each imports of Zonewiki only what its guard's list names, each with why; a new file goes in the package of what it holds, and package main keeps the flags, the start and the commands.
  The renderer and the index know no wiki, the tools never import the web, and only the web serves HTTP.
  Guards: the six of `go/layers_guard_test.go` (`TestRenderImportsOnlyLeaves`, `TestSemanticImportsOnlyLeaves`, `TestWikiImportsOnlyThoseBelow`, `TestMCPImportsOnlyThoseBelow`, `TestWebImportsOnlyThoseBelow`, `TestOnlyTheWebServesHTTP`).
  Before adding an import between them or a file to one, read The packages' layers in `docs/spec/testing.md`.
- **Every exported name has a doc comment** (the wiki, the tools, the web, the renderer, the semantic index, `wikitest`): in the colon form (`// Name: …`), what it is or gives and why or when, not the signature again; a method that only fulfils an interface from outside Zonewiki (`Error`, `Write`, goldmark's `Kind`) is left out, its type says once which interface it is.
  Each package's comment (`doc.go`) says what it is, what it must not know, and where to start reading.
  Guard: `TestExportedNamesSayWhatTheyAre` (`go/docs_guard_test.go`).
- **What an operation refuses with is a catalog** (`go/internal/wiki/messages.go`, `go/internal/wiki/refusal.go`): a refusal is `Refuse`, `RefuseAs` or `RefuseSaid` with a key, a question asked first `&AskError{…}`, and the text a `message` constant in its area's `go/internal/wiki/messages_*.go`; no sentence is put together in an operation, and one text is one key.
  Guard: `TestMessagesAreTheCatalogs` (`go/messages_guard_test.go`).
  Before writing a refusal or a message, read The refusal catalog in `docs/spec/testing.md` (values, `said`, what is not in the catalog).
- `index.md` always exists and can't be deleted or renamed; a rename re-points the links to the page, on pages and in tasks, wherever every reader sees where it went: in the rename's commit those beside the page that the mover writes, the others in Zonewiki's right after, one per place (Who commits the links in `docs/spec/editor.md`).
- `ZONE_ALLOW_REMOTE` is the one knob for network access, with `run.sh` and for the binary; unset, the port is bound to loopback (compose's mapping; the binary's `--addr :PORT` on `127.0.0.1`, `ListenAddr`).
  The container itself listens on every interface (the `Containerfile`'s `--addr 0.0.0.0:5080`); don't make the binary's default do so.
- **Other guards** (each a row in Guards in `docs/spec/testing.md`, with what to do when it fails): every route and tool probed (`test_every_route_is_covered`, `test_every_tool_is_covered`; for viewers `tests/test_roles.py`; for visitors `tests/test_public.py`); a group's list by hand (`tests/test_group_lists.py`); search keeps no index apart for everyone and makes a doc the same whoever searches (`go/retrieval_test.go`); a place's folder needs nothing of the Groups page (`TestAPlacesFolderNeedsNoGroupsPage`); the wiki's test helpers are `wikitest`'s twins (`TestTheWikisHelpersAreWikitests`); `Task.Same` notices every field (`TestSame`); Go and browser text functions agree (`TestGolden`, `tests/test_text_parity.py`, the `*_cases.json` runners); the task app's parts are wired (`tests/test_task_app_wiring.py`); pins, licenses and CodeQL rows (`tests/test_image.py`); `.env.example` lists every setting (`tests/test_env_example.py`); `--help` names every command (`TestUsage`); browser tests measure with `box_of` (`tests/test_e2e_harness.py`) and load nothing from other hosts, throw no JS error and break no CSP (`tests/e2e/conftest.py`).

---

## Code quality

Build so the next change is cheap.

- **Remove before adding**: when fixing something, first ask whether a mechanism can go instead; no new journal, mark, stored file, cache or start-time repair unless the commit message says why nothing existing serves.
- **One function behind every door**: a rule about who sees or writes what is decided in one function (`go/internal/wiki/access.go`, `membership.go`, `place.go`) that the browser, MCP, search, history and mail all ask; extend it, never re-check beside it.
- **A failed or empty answer never grants**: a git error, an unreadable file or member list refuses, or tells the user in Zonewiki's words (the refusal catalog); it is never read as "nothing there, go ahead".
- **Fix where every door passes**: a bug is fixed in the function all doors share, not in the door it was seen at, with a test seen failing before the fix.
- **Tests use what is shared**: they assert sentences and paths through the shared helpers and fixtures where there are any (`tests/conftest.py`, `wikitest`), not copies of them, and don't repeat what another test already asserts.
- **Say what a change cost** when you report it to whoever asked for it: lines added and removed, the new mechanisms (files, stored state, exported functions) or none, the longest function added, and what was left to clean up.
