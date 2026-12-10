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
- **Keep the manual up to date** — a change users see (a feature, a label, a step, a setting) updates its page in `docs/manual/` in the same change (see Manual).
  The manual, the README and the spec are also Zonewiki's help (`/help`, and `zone_help` for assistants), so a feature's spec says how to use it, not only how it is built.
- **Commit messages** — a subject of at most 72 characters saying what the commit does, in the imperative ("Give shared lists owners"), a blank line, then the body: why, what was found on the way, what the tests cover, wrapped at about 72 columns.
  The why goes in the body, never in the subject; older commits stay as they are.
  Guard: `.githooks/commit-msg` refuses a longer subject or a body without the blank line before it.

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

The spec, the manual and this file are written a sentence a line (a long sentence a clause a line; a list item's following lines indented under its text), so a diff shows the sentence that changed.
A spec file is help as much as design (`zone_help` hands it out by section): per feature, how to use it first, how it works after; enumerations as tables; real headings, each unique in its file (content's `manual.go` finds a section by it); the rule as it is now, measurements in the commit message.

## Manual

`docs/manual/` is the users' manual (`README.md` its contents, one file per area), shown at `/help`, by `zone_help` and on zonewiki.com.
It is written for a person in a browser: what to click or type and what happens, the screen's words in **bold**, no names from the code, only what is built, a page readable in a few minutes, the full rules a link away (`../spec/tasks.md#views`).
Links are written for the files (`tasks.md#lists`); `tests/test_help.py` fails for one that leads nowhere.

---

## Goals & Principles

- **Simple over clever** — minimal dependencies, no build step, no bundler
- **Markdown is the source of truth** — `.md` files in the data directory (`$ZONE_DATA`) are the wiki content.
  Deliberate exception: Tasks live in `_tasks/tasks.json`/`_tasks/closed.json` (a list's in `_tasks/lists/<name>/`) and their lists in `_tasks/lists.json` (structured fields, concurrency-safe writes) — still plain files, still git-versioned, but not markdown.
- **Editable two ways** — edit files in any text editor, or click "Edit" in the browser
- **First-class for people and for their assistants** — an assistant is a user's second pair of hands, not an add-on, and neither's UX is traded for the other's:
  what a person does in the browser an assistant can do over MCP, through the same operations and never with more than its user;
  what an assistant did is seen, told apart from its user's work and undone as easily;
  the wiki stays plain files anyone reads without Zonewiki, and Zonewiki brings no model of its own.
- **Good UX** — a feature is done when it is easy to use, not when it works: few steps, the obvious thing where a person looks for it, and nothing to learn that the screen could say.
- **Conceptually sound and clean** — a few ideas that hold everywhere (a page's place, a list's members, who may write), each said once and used by every door; a new feature fits them or the ideas change, never a special case beside them.
- **Nice looking** — clean typography, readable line lengths, good contrast
- **Searchable** — server-side full-text search across all pages
- **Secure by default** — a wiki holds what people would not publish, so every door (browser, MCP, files, mail links) is closed until it is opened on purpose, and a new feature adds no way around a rule that holds elsewhere.
  Least privilege: a token, link or user can do what it was given and no more, and a leaked one is limited, expiring or revocable.
  Input is untrusted (escaped on output, checked on arrival), secrets stay out of git and logs, and `docs/spec/security.md` says what each protection is and tests prove it.
- **One robust permission model** — who may read, write or administer anything is decided in one place that every door asks (web, MCP, search, history, exports, mail), denies by default, and is tested at each door, including that a denied thing is really denied;
  what a user may not see doesn't appear in a search result, a count, a link preview or an error message.
- **Scalable** — a wiki stays fast as it grows in pages, tasks and users (tens of thousands of pages, a team of a hundred):
  a request doesn't cost in proportion to the whole wiki where an index can answer it,
  and what is said about size is measured, not assumed.

---

## Tech Stack

A Go server (`net/http`, `go/`), one process, one binary, no database; markdown by `goldmark` (`go/internal/render/markdown.go`); views in `html/template` (`go/internal/web/templates`: a page's layout gets a typed `pageShell`, a view's data a struct embedding `view`, and `page()` takes nothing else).
The browser's code is plain ES modules and classless CSS in `public/`, served as it is (libraries vendored in `public/vendor/`); the binary embeds `public/` and the docs, but a checkout's folders win, so an edit needs no rebuild.
Search is BM25 (`go/internal/textsearch`), optionally fused with semantic search in Go (`go/internal/semantic`); tests are `go test`, pytest over HTTP and Playwright.
The full table is Tech stack in `docs/structure.md`.

---

## Project Structure

The repository's map, what each folder and package is for and where to look for which kind of thing, is in `docs/structure.md`; what a single Go file is for is its header comment.
Read it before looking for where something lives; when the project structure changes, update it in the same change.

---

## Running

```bash
./run.sh            # build the image from the checkout and start Zonewiki (default: "up"), via compose.build.yaml
./run.sh build|up|down|logs|update   # beside compose.yaml alone (no checkout), run.sh runs the prebuilt image instead
./run.sh test       # gofmt + go vet + go test -race and the unit/API tests, in the tools image (extra args go to pytest)
./run.sh api        # the unit/API tests alone, without the Go checks: for narrowed runs while building (-k, a file); a change lands only after ./run.sh test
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
The deployment's settings are in `.env` (gitignored, read once into `Cfg`); the wiki's own (users, password, MCP token …) in its settings file `.zone/config`, kept out of git and reloaded when it changes (`Settings()`).
The wiki lives outside the repo, in `ZONE_DATA` (default `~/zonewiki`): pages at its root and in folders, uploads in `_assets/`, tasks in `_tasks/`, settings, indexes and caches in `.zone/` (`docs/spec/deployment.md`).
Without the container: `(cd go && go build -o zonewiki .)` with Go 1.27 (`GOEXPERIMENT=simd` for full-speed semantic search); `zonewiki --help` lists the flags (written with two dashes), commands and environment.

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
`./run.sh api -k <tests>` reruns chosen API tests while building, without the Go suite; the full suite is `./run.sh test`, and a change lands only after it passes.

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

`go/go.mod` has `goldmark` and `golang.org/x/text`, nothing else; add a dependency only when it clearly pays for itself.
Everything is pinned to an exact version (never a tag alone) and shipped code keeps its license notices (`tests/test_image.py` checks both); the browser's libraries are vendored as downloaded (no CDN, no npm), and pages load nothing from other hosts (`tests/e2e/conftest.py`).
The vendored files are committed raw; the release builds gzip the big ones in a copy (`scripts/pack-vendor.sh`), never the checkout.
Before adding or updating a dependency, a vendored library, the model or a pin, read Pins and vendored libraries in `docs/spec/security.md`.
A path, redirect or HTML check renamed or moved takes its row in `.github/codeql/extensions/zone-go/models.yml` along (Code scanning in `docs/spec/security.md`).

---

## Key Constraints

Rules an agent would break without noticing.
Each says what to do and where the full rule and its reasons are; read that before changing the area.
Where a guard is named, it fails for a forgotten step; where none is, only the review catches it.
When a guard fails, read its message and do what it asks; its detail is in Guards in `docs/spec/testing.md`.

- No database, files are the only storage; no build step or bundler for the browser code.
- **One permission model** (the access code in `go/internal/access/`: `place.go` and `go/internal/place` what a place is and where it is kept, `membership.go` and `go/internal/people` who is in one, `access.go` who may see and change what, `placewords.go` how a place is said and shown; The permission model in `docs/spec/security.md`):
  every route and tool that shows, lists or changes a page, task or list asks it (`CanSee`, `CanWrite`, `CanSeePath`, `CanSeeTask`, `CanSeeList`, `CanWriteList`; of a place `Sees`, `SeesTasksAt`, `Writes`, `MayWriteTasksAt`), denies by default, and holds for `Visitor` too: never test `user != ""`.
  A page's or list's place is who sees it (`PlaceOf`, `OwnerPlace`): nothing outside `spaces/` is everyone's by its place alone; code that asks "is this private" says which it means (`Place.Shared`, `Own`, `Within`).
  Who is in a place is one question, `Member`, answered from the place's member list (none, or one that can't be read: no one's); who is in a group (`MemberOf`, `GroupMembers`) is a fact about people, never asked to decide which page, task or list an asker sees.
  A place's kind and name are read only in `place.go`, `membership.go` and `placewords.go`; elsewhere code asks the place, which comes from `PlaceOf`, `PlaceAt`, `OwnerPlace`, `PlaceOfTask` or `Everyone()`, never from a `Place{…}` written out; a place nobody named (`Place{}`) is no one's.
  A place's folder is put together only in `place.go` and package place (`Place.Folder()`, `UserFolder`, `SpaceFolder` …; a personal space in an address (`~alice`) is `AddressedFolder`'s), a route is spelled where it is registered, and neither takes an asker.
  A new route or tool gets its probes in `tests/test_places.py` (and `tests/test_narrowed.py`), which fails until it has them.
  Guards: the seven of the access code in `go/access_guard_test.go`, each with a list of today's exceptions that only gets shorter (`TestTheKeptFoldersAreBuiltInOnePlace`: folders, and beside it `TestTheUsersFolderIsSpelledInOnePlace`: no `spaces/~` in a string outside `place.go`; `TestAPlacesKindIsNamedInOnePlace`: kinds; `TestMembershipIsAskedInOnePlace`: groups; `TestAPlaceIsWhatItIsWhoeverAsks`: no asker in `place.go`; and the write and connection guards below); beside them `TestAPageIsWrittenInOnePlace` (a page written only through `WriteFiles`).
  They count names: new code that decides by calling a function on a list passes them, and only the review catches it.
  Before changing the access code or adding a door, read The access code, file by file in `docs/spec/testing.md`: what each file alone says and what is counted where.
- **Who asks is an asker, not a name** (Who asks is an asker in `docs/spec/security.md`): a permission takes `userOf(r)` / `rq.User`, never `AsUser(name)`; a commit's author or a name written out is `Asker.Name`.
  Ownership and who is in a place are answered only in `go/internal/access/membership.go`, never by comparing with `user.Name` or by asking the settings with an asker's name; "is this task private" is `Task.Private()`, never `Owner == ""`.
  A connection's limits (`Asker.HasPrivate`, `HasSpace`, `NoPrivate`, `OnlySpaces`) are never read to decide outside `Member`: ask the place, `HasPrivate` or `LacksPrivate`.
  Guards: `TestAskersAreMadeInFewPlaces`, `TestWhatIsTheirsIsAskedInOnePlace` (a narrow regex, easy to slip past), `TestAConnectionsLimitsDecideInOnePlace`.
- **A write asks with what it writes** (A write, in Who asks is an asker in `docs/spec/security.md`): `CanWrite` with the page, `CanWriteList` with the list, or with the place it goes to `Writes` (pages, files) and `MayWriteTasksAt` (tasks, lists); what offers a write asks the same.
  Never the user alone (`ChangesNothing`, `MayWriteTasks`: for where there is no place to ask with, each use listed with its reason), never `IsViewer`, and never a place made up to have one (`Everyone()` where what is written isn't everyone's).
  `Writes` doesn't ask who sees the place: ask `Sees` too, or `CanWrite`/`CanWriteList`, which ask both.
  Guards: `TestAWriteIsAskedWithWhatItWrites`, `TestAWriteIsAskedWithItsOwnPlace`.
  Viewers and read-only connections write nowhere (`ChangesNothing`); a writing MCP tool says so in `ToolTable`; a token becomes an asker only in `mcpAuthorized`.
  A new write route gets a probe in `tests/test_roles.py`.
- **A task's owner is a type** (`taskmodel.Owner`, `go/internal/taskmodel/owner.go`): made by its constructors and `ParseOwner`, asked by its methods, written as text only with `String`; outside that file an owner is never compared with, taken apart from or put together as a string (`owner == ""`, `"@" + g`); who sees an owner's tasks is `OwnerPlace(owner)`.
  Guard: `TestAnOwnerIsAskedNotSpelled` (its list stays empty: the task store and the access code too).
- **A move to another space is asked** (`checkReaders`: whoever writes in both, the question first; `mayNarrowTask` for a task; Who may move a page to another space in `docs/spec/users.md`): no move may skip it.
  A shared task never goes into a private list, a private one leaves only with `share` (`applyList`).
  A group's name is never reused for another (`GroupNameTaken`), nor a space's (`SpaceNameTaken`: what the history or a watch holds under it would be a stranger's), and what a non-admin may change in the settings file stays one group they own (`groupops.go`): don't widen either.
- **A task's files** go to `_tasks/files/<id>/_assets/` of the task's space's folder (`TaskFilesFolder`), never the shared `_assets/`, and go with the task to another space in the task write's commit (`CarryTaskFiles`); their past is the folder's space's (`seesTaskFilesPast`, `CanSeeInHistoryAt`), so a new task's dialog's files wait in the uploader's own space.
  Before changing them, read A task's files in `docs/spec/tasks.md` (refused beforehand, mended at start, who sees them by a path in `docs/spec/security.md`).
- **Guides are their owners'** (`GuideRefused`): the wiki's guide (`wiki-guide`, the top's `AGENTS.md`/`CLAUDE.md` and the pages they pull in) an admin's, a folder's `AGENTS.md`/`CLAUDE.md` its space's owners'; a guide pulls in only pages of its own place. The wiki's guide is a place of its own, read by every user (`Place.WikiGuide`), and found in a list, search or history only by who is in the main space (`Finds`, `CanFind`): a door that lists asks that, one that opens a page by its name `CanSee`.
- **Gates for new routes**: one that must answer before a login is set goes in `setupExempt` (First run); one visitors may reach goes in `visitorRoutes`/`visitorEdits` and in `tests/test_public.py`, only after checking it answers nothing of a task, a note or a private page (Public wikis); a viewer's write in `viewerWrites`.
- **Don't loosen the doors** (each in `docs/spec/security.md`): `/mcp` needs a token; OAuth's rules (registered redirect URIs only, PKCE, Allow takes the password, hashed tokens, one-use refresh); tokens and passwords are made or changed in the browser only for oneself, with the password again (`go/internal/web/assistant.go`, `go/internal/web/password.go`), a mail address too, and no mail goes to an address its owner didn't confirm (`go/internal/web/email.go`: only a confirmation, sign-up or the host writes `email`, which `mails` asks for); the Host check (`hostAllowed`) and the Origin check (`crossSite`); the page policy (`pageCSP`: no source added, no inline script or `on…=` handler or `eval`); body caps and `storage-max` (an edit, delete or rename always goes through); login throttling.
- **Sessions**: renew one with `renewSession` (keeps the id), never `setSession`; signing out ends it everywhere (`go/internal/web/signout.go`).
- **The settings file** `.zone/config` (hashes only) and all of `.zone/` stay out of git and are never shown; the commands write it 0600; a broken reload keeps the settings from before; it changes only between requests (`BetweenRequests`). See The settings file in `docs/spec/users.md`.
- **Paths**: check every path with `SafePath()` before reading or writing (inside the wiki, no `_…`/`.…` folders, no symlinks, no control character or backslash); a path handed to git names one file (`GIT_LITERAL_PATHSPECS`), don't turn that off.
  Slugs are paths relative to `ZONE_DATA` without `.md`, lowercase with hyphens and `/` (`mdtext.ToSlug()`), and a `~` only as the users' folder, `spaces/~/<user>/` (`UserMarkPlaced`: `SafePath` opens no other; `spaces/~<user>/`, the folders' spelling before, is no page's); `IterPages()` skips `_*` and hidden folders.
- **A page write is an operation in `internal/content/pageops.go`**, under `PagesMu` taken by the door (`writesPages`, `ToolWritesPages`), lock order `PagesMu` → `TaskFiles.Lock` → `CommitMu`; it keeps text not yet in git (`KeepPending`) and returns `Land`'s error (`TestContentIsCommittedByLandOnly`).
  Code writing a task file calls `TaskFiles.Hold()` first, or `TaskFiles.WriteHeld`, which does both.
  A new write gets a test through each door in `tests/test_page_writes.py`; no guard catches a miss.
  See How a page write is made in `docs/spec/rendering.md`.
- **One process.** The locks, caches, throttles and the semantic-search worker live in its memory, so two processes on one wiki lose writes.
- **The wiki's timezone** (`timezone`; The wiki's timezone in `docs/spec/users.md`): the time is `Now()`, the day `Today()`, a time to show `t.In(Zone())`; never `time.Local` or `.Local()`, which are the process's.
  Guard: `TestTheZoneIsAskedInOnePlace`.
- **The data format** (`.zone-format`, `WikiFormat` in `go/internal/store/wikiformat.go`): a change to what Zonewiki keeps in git that an older Zonewiki would misread raises it, with a start-up step that writes the new number in its own commit (The data format in `docs/spec/deployment.md`).
- **No new state of the process, no longer or more complex functions**: a variable at the top of a file that changes while Zonewiki runs (a cache, a lock, a count, a setting) is not added, nor a function made longer than 100 lines or of cyclomatic complexity over 15; what is there today is listed and only gets less.
  What a wiki keeps is a field of `Wiki` or its `Content`, reached by methods of `*Wiki` (`wk`), `*Content` (`cn`), `*Server` (`sv`) or `*Tools` (`tl`); no variable holds a wiki; before adding one, read What a wiki keeps, and who reaches it in `docs/spec/testing.md`.
  In the browser's code HTML is not put together as text in new places (`innerHTML = …`), and the code passes ESLint.
  Guards: `TestTheProcessKeepsNoNewState`, `TestNoFunctionGetsLonger`, `TestNoFunctionGetsMoreComplex` (`go/structure_guard_test.go`), `tests/test_js_guards.py`.
- **The Go code is packages whose imports point down** (leaves, `internal/render`, `internal/semantic`, `internal/wiki`, `internal/mcp`, `internal/web`, package main): a new file goes in the package of what it holds; the renderer and the index know no wiki, the tools never import the web, only the web serves HTTP, and package main keeps the flags, the start and the commands.
  Guards: the 13 of `go/layers_guard_test.go`; before adding an import between packages, read The packages' layers in `docs/spec/testing.md`.
- **Every exported name has a doc comment** in the colon form (`// Name: …`): what it is or gives and why or when, not the signature again; each package's `doc.go` says what it is, what it must not know and where to start reading.
  Guard: `TestExportedNamesSayWhatTheyAre` (`go/docs_guard_test.go`).
- **What an operation refuses with is a catalog** (`go/internal/wiki/messages.go`, `go/internal/refusal/refusal.go`): a refusal is `refusal.Refuse`, `refusal.RefuseAs` or `refusal.RefuseSaid` with a key, a question asked first `&AskError{…}`, and the text a `Message` constant in its area's `go/internal/wiki/messages_*.go`; no sentence is put together in an operation, and one text is one key.
  Guard: `TestMessagesAreTheCatalogs` (`go/messages_guard_test.go`).
  Before writing a refusal or a message, read The refusal catalog in `docs/spec/testing.md` (values, `said`, what is not in the catalog).
- `index.md` always exists and can't be deleted or renamed; a rename re-points the links to the page, on pages and in tasks, wherever every reader sees where it went: in the rename's commit those beside the page that the mover writes, the others in Zonewiki's right after, one per place (Who commits the links in `docs/spec/editor.md`).
- `ZONE_ALLOW_REMOTE` is the one knob for network access, with `run.sh` and for the binary; unset, the port is bound to loopback (compose's mapping; the binary's `--addr :PORT` on `127.0.0.1`, `ListenAddr`).
  The container itself listens on every interface (the `Containerfile`'s `--addr 0.0.0.0:5080`); don't make the binary's default do so.
- A new task or list route gets a probe in `tests/test_group_lists.py` by hand: nothing fails for a missing one.
- **Other guards** (route and tool coverage, text parity between Go and the browser, `Task.Same`, `.env.example`, `--help`, the browser tests' harness and more) fail with what to do; each is a row in Guards in `docs/spec/testing.md`.

---

## Code quality

Build so the next change is cheap.

- **Remove before adding**: when fixing something, first ask whether a mechanism can go instead; no new journal, mark, stored file, cache or start-time repair unless the commit message says why nothing existing serves.
- **One function behind every door**: a rule about who sees or writes what is decided in one function (`go/internal/access/access.go`, `membership.go`, `place.go`) that the browser, MCP, search, history and mail all ask; extend it, never re-check beside it.
- **A failed or empty answer never grants**: a git error, an unreadable file or member list refuses, or tells the user in Zonewiki's words (the refusal catalog); it is never read as "nothing there, go ahead".
- **Fix where every door passes**: a bug is fixed in the function all doors share, not in the door it was seen at, with a test seen failing before the fix.
- **Tests use what is shared**: they assert sentences and paths through the shared helpers and fixtures where there are any (`tests/conftest.py`, `wikitest`), not copies of them, and don't repeat what another test already asserts.
- **Say what a change cost** when you report it to whoever asked for it: lines added and removed, the new mechanisms (files, stored state, exported functions) or none, the longest function added, and what was left to clean up.
