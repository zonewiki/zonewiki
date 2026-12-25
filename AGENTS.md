# Zonewiki

A self-hosted, browser-based wiki with built-in tasks and quick notes, for one person or a team of up to a hundred, and their AI assistants.
Markdown files, edited on disk or in the browser, are rendered and searched by a Go server (one binary).
Tasks (lists, assignees, dates, series) and Notes (quick notes filed into the wiki later) sit beside the wiki as modules and share its links and search; tasks are stored as JSON, not markdown (see Goals & Principles).
Every page and task is in a space: a user's own (private), a made space with a member list, or the main space (everything outside `spaces/`); a group is only people, named on member lists. Assistants reach all of it over MCP, a connection limited to some spaces.

---

## Meta

- **Keep this file and the spec up to date** — update `AGENTS.md` when commands, constraints or conventions change, `docs/structure.md` when the structure does, and a feature's file in `docs/spec/` when its behaviour does (see Spec).
  Do it in the same change.
- **Keep the manual up to date** — a change users see (a feature, a label, a step, a setting) updates its page in `docs/manual/` in the same change, written by `docs/manual-style.md` (see Manual).
  The manual, the README and the spec are also Zonewiki's help (`/help`, and `zone_help` for assistants), so a feature's spec says how to use it, not only how it is built.
- **Commit messages** — a subject of at most 72 characters saying what the commit does, in the imperative ("Give shared lists owners"), a blank line, then the body: why, what was found on the way, what the tests cover, wrapped at about 72 columns.
  The why goes in the body, never in the subject; older commits stay as they are.

## Spec

How each feature behaves, in detail, lives in `docs/spec/`.
Read your area's file before changing it (its headings say what else it covers):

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
| `docs/spec/users.md` | `.zone/config` and its commands, roles, groups, invites, sign-in, private and group pages, commit authors |
| `docs/spec/spaces.md` | Kinds of space, members, private spaces, moving a page, what follows a space |
| `docs/spec/deployment.md` | Containerfile, compose, `run.sh`, `.env`, CI, mail, network, the data directory and its format, backups, export and import, packing, size |
| `docs/spec/testing.md` | The harness, the guards (access code file by file, catalog, layers), where tests live, suites and the bench, asking about the code, secret scanning |

The spec, the manual and this file are written a sentence a line (a long sentence a clause a line; a list item's following lines indented under its text), so a diff shows the sentence that changed.
A spec file is help as much as design (`zone_help` hands it out by section): per feature, how to use it first, how it works after; enumerations as tables; real headings, each unique in its file (content's `manual.go` finds a section by it); the rule as it is now, measurements in the commit message.

## Manual

`docs/manual/` is the users' manual (`README.md` its contents, one file per area), shown at `/help`, by `zone_help` and on zonewiki.com.
It is written for a person in a browser: what to click or type and what happens, the screen's words in **bold**, no names from the code, only what is built, a page readable in a few minutes, the full rules a link away (`../spec/tasks.md#views`).
Links are written for the files (`tasks.md#lists`); `tests/test_help.py` fails for one that leads nowhere.

---

## Goals & Principles

- **Simple over clever** — minimal dependencies, no build step (Tiptap aside)
- **Markdown is the source of truth** — `.md` files in the data directory (`$ZONE_DATA`) are the wiki content.
  Deliberate exception: tasks and their lists are JSON in `_tasks/` (structured fields, concurrency-safe writes): still plain files in git, but not markdown.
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

A Go server (`net/http`, `go/`), one process, one binary, no database; markdown by `goldmark` (`go/internal/render/markdown.go`); views in `html/template` (`go/internal/web/templates`).
The browser's code is plain ES modules and classless CSS in `public/`, served as it is (libraries vendored in `public/vendor/`); the binary embeds `public/` and the docs, but a checkout's folders win, so an edit needs no rebuild.
Search is BM25 (`go/internal/textsearch`), optionally fused with semantic search in Go (`go/internal/semantic`); tests are `go test`, pytest over HTTP and Playwright.
The full table is Tech stack in `docs/structure.md`.

---

## Project Structure

The repository's map, what each folder and package is for and where to look for which kind of thing, is in `docs/structure.md`; what a single Go file is for is its header comment.
Read it before looking for where something lives.

---

## Running

```bash
./run.sh            # build the image from the checkout and start Zonewiki (default: "up")
./run.sh test       # gofmt + go vet + go test -race and the unit/API tests, in the tools image (extra args go to pytest)
./run.sh api        # the unit/API tests alone, without the Go checks: for narrowed runs while building (-k, a file)
./run.sh quick      # while building: gofmt, vet, go test (no -race) of changed packages, their fault tests and guards, pytest of changed test files
./run.sh e2e        # browser tests + tasks-core.js (Node) tests in the tools image
./run.sh ask CMD…   # gopls, ast-grep, a quick go build or go vet in one long-running tools container (ask-stop stops it)
```

The test commands but `quick` run one at a time on a machine: a second one waits for the first, across worktrees too, and says whose it waits for (`ZONE_NO_TEST_LOCK=1` doesn't wait; Commands in `docs/spec/deployment.md`).
`./run.sh --help` lists the rest (`flaky`, `bench`, `retrieval`, `crash`, `owncoverage`, `leaks`, `binaries`, the settings' commands, `export`, `import`; Commands in `docs/spec/deployment.md`).
Zonewiki is at **http://localhost:5080**.
The deployment's settings are in `.env` (gitignored, read once into `Cfg`); the wiki's own (users, MCP tokens …) in its settings file `.zone/config`, reloaded when it changes (`Settings()`).
The wiki lives outside the repo, in `ZONE_DATA` (default `~/zonewiki`): a folder and repository per space (`main/`, `dev/`, `~/<user>/home/`) with its pages, `_assets/`, `_tasks/`; settings, indexes and caches in `.zone/` (`docs/spec/deployment.md`).
Without the container: `(cd go && go build -o zonewiki .)` with Go 1.27 (`GOEXPERIMENT=simd` for full-speed semantic search); `zonewiki --help` lists its flags (two dashes), commands and environment.

### Asking about the code

The tools image has gopls (Go's language server) and ast-grep (a search by syntax tree): `./run.sh ask CMD…` runs one in a long-running container, from a worktree too, and only for questions; the checks keep their own containers.
Before looking for where a Go name is declared, called or used, or renaming one, read Asking about the code in `docs/spec/testing.md` (the recipes, the container).
A rename changes the code, not text: the guards' lists (`"file.go function"` in `go/access_guard_test.go`, `go/structure_guard_test.go`) and the comments that name the function are changed in the same commit.

---

## Styling Guidelines

No external CSS frameworks: `style.css`, `tasks.css` (the task app's) and `dark.css` (all that is dark) stay self-contained; sizes, corners, colours: `:root` variables; a page's text at most 42rem, its sheet 48rem; phones from `640px` down (the editor fully usable there), right column from 1260px; settings and admin pages share one look (`.sheet.settings`).
Before changing the look, read Styling guidelines in `docs/spec/rendering.md` (fonts, sizes, the nav, the breakpoints).

---

## Tests

**Test narrowly while building, fully before landing.**
While working, run only what the change reaches: `./run.sh quick` (the Go packages and test files changed against main, every package's guards with them; or name them: `./run.sh quick go/internal/wiki -run TestMove`, `./run.sh quick tests/test_routes.py -k Auth`), in seconds.
The full suite, `./run.sh test` (about 5 minutes, the race detector, the SQLite and fault builds), runs once, and passes, before a change lands on main, and `./run.sh e2e` with it when the browser's code, a template or a route the browser calls changed.
A change of documentation alone (`README.md`, `AGENTS.md`, `CONTRIBUTING.md`, `SECURITY.md`, `docs/`) lands after `./run.sh quick` without names instead: it runs the guards and the tests that read the docs.
A break of export, format or adopt from a lower package shows there, not in `quick`.
Don't run it all before starting (main passed it) or after every edit.

**A change to search (chunking, tokens, ranking, the model) is held to the retrieval floor**: `./run.sh test` fails when the keyword ranking finds less, or more, than `tests/retrieval/floors.json` says; raise the floor with a gain in the same commit, never tune the sample wiki to a question (The retrieval floor in `docs/spec/testing.md`).

**Always add tests as part of the same change**: a feature or a fix is complete only with tests of what it does (a fix's seen failing without it); a package's own tests keep its coverage (`go/owncoverage.txt`, raised with `./run.sh owncoverage` in the commit that adds them).
A fix's test is a row or a check in a test that reaches the code fixed, else one new test; where that touches access, privacy, kept data or a crash, as many as it needs.

**Do not accept flaky tests** — a test that fails once and passes on a rerun has failed.
Never merge, publish or deploy on it.
Find why it fails (`./run.sh flaky`) and fix the test or the code first, or stop and say so.

Two kinds of tests: **Go tests** (`go/*_test.go`, `go/internal/*/`) first, in the lowest package whose code decides the behaviour (the reviewer's, as is changing every copy of a test helper); **pytest** (`tests/`, a real server and wiki per test) only for what a route itself does (who may call it, its status, its answer's shape, its wiring), at least one per route.
Before writing a test, read Harness (settings in `tests/settings.py`, fixtures in `tests/conftest.py`, parallel runs sharing nothing outside `tmp_path`), Where tests live and Suites and runs in `docs/spec/testing.md`.
A new route or tool gets its probes: `tests/test_places.py` and `tests/test_narrowed.py` (fail until it has them), a write `tests/test_roles.py`, a task or list route `tests/test_group_lists.py`, a page write one through each door in `tests/test_page_writes.py`.

**Secrets never go into the repo.** Turn on the pre-commit hook once per clone (`git config core.hooksPath .githooks`): it refuses a commit whose staged changes contain a secret (gitleaks); CI scans the whole history (`./run.sh leaks`; Secret scanning in `docs/spec/testing.md`).

---

## Dependencies

`go/go.mod` has `goldmark`, `golang.org/x/text`, `golang.org/x/sys` and the SQLite driver (tag `sqlitestore`); add one only when it clearly pays for itself.
Everything is pinned to an exact version (never a tag alone) and shipped code keeps its license notices (`tests/test_image.py` checks both); the browser's libraries are vendored as downloaded (Tiptap: bundled by `scripts/tiptap-bundle/build.sh`); no CDN or npm at run time; pages load nothing from other hosts.
Before adding or updating a dependency, a vendored library, the model or a pin, read Pins and vendored libraries in `docs/spec/security.md`.
A path, redirect or HTML check renamed or moved takes its row in `.github/codeql/extensions/zone-go/models.yml` along (Code scanning in `docs/spec/security.md`).

---

## Key Constraints

Rules an agent would break without noticing; read the place each names before changing its area.
A named guard fails for a forgotten step; where none is, only the review catches it.
When a guard fails, do what its message asks (Guards in `docs/spec/testing.md`).

### Every change

- No database, files are the only storage; no build step or bundler for the browser code (Tiptap aside).
- **One process.** The locks, caches, throttles and the semantic-search worker live in its memory, so two processes on one wiki lose writes.
- **Paths**: check every path with `SafePath()` before reading or writing (inside the wiki, no `_…`/`.…` folders, no symlinks, no control character or backslash); a path handed to git names one file (`GIT_LITERAL_PATHSPECS`), don't turn that off.
  Slugs are paths relative to `ZONE_DATA` without `.md`, lowercase with hyphens and `/` (`mdtext.ToSlug()`), and a `~` only as the users' folder, `spaces/~/<user>/` (`UserMarkPlaced`); `IterPages()` skips `_*` and hidden folders.
- **No new state of the process, no longer or more complex functions**: no variable at the top of a file that changes while Zonewiki runs (a cache, a lock, a count, a setting), no function over 100 lines or of cyclomatic complexity over 15; today's complex ones are listed and only get fewer (length: the reviewer's).
  What a wiki keeps is a field of `Wiki`, `Content`, `Search`, `News` or `Spaces`, reached by their methods or `*Server`/`*Tools`; no variable holds a wiki (What a wiki keeps in `docs/spec/testing.md`).
  The browser's code puts no HTML together as text in new places (`innerHTML = …`) and passes ESLint.
  Guards: `TestTheProcessKeepsNoNewState`, `TestNoFunctionGetsMoreComplex`, `tests/test_js_guards.py`.
- **The Go code is layers whose imports point down**: leaves < `store` < `access` < `shared` < `pages`, `tasks` < `content` < `search`, `news` < `spaces` < `wiki` < `mcp` < `web` < main; only the web serves HTTP, main keeps the flags, the start and the commands.
  Content is committed by `Store.Land`; doors reach store and access through the wiki's fields (`wk.Store`, `wk.Access`), naming of their packages only what `storeForDoors` and `accessForDoors` list; a name only its package uses isn't exported (the reviewer's), and only content and the wiki name the doors below that skip the access check (`contentDoors`).
  Before adding an import, export or file, read The packages' layers in `docs/spec/testing.md`; guards: `go/layers_guard_test.go` and its neighbours.
- **Every exported name has a doc comment** in the colon form (`// Name: …`): what it is or gives and why or when, not the signature again; each package's `doc.go` says what it is, what it must not know and where to start reading.
  The reviewer's.
- **Don't loosen the doors** (each in `docs/spec/security.md`): `/mcp` needs a token; OAuth's rules (registered redirect URIs, PKCE, Allow takes the password, hashed tokens, one-use refresh); tokens, passwords and a mail address change in the browser only for oneself, with the password again, and no mail goes to an unconfirmed address (only a confirmation, sign-up or the host writes `email`: Mail addresses in `docs/spec/users.md`); the Host check (`hostAllowed`) and the Origin check (`crossSite`); the page policy (`pageCSP`: no source added, no inline script or `on…=` handler or `eval`); body caps and `storage-max` (an edit, delete or rename always goes through); login throttling.
- **Other guards** (route and tool coverage, text parity between Go and the browser, `Task.Same`, `.env.example`, `--help`, the browser tests' harness and more) are rows of Guards in `docs/spec/testing.md`.

### By area

- **One permission model**: every access decision goes through `go/internal/access` (`place.go`, `membership.go`, `access.go`, `placewords.go`), denies by default and holds for `Visitor` too (never `user != ""`); before changing who sees or changes what, or adding a door, read The access code, file by file in `docs/spec/testing.md` and The permission model in `docs/spec/security.md`. Guards: `go/access_guard_test.go`.
- **Who asks is an asker, not a name**: a permission takes `userOf(r)` / `rq.User`, never `AsUser(name)`; who owns or is in something is answered only in `membership.go` (Who asks is an asker in `docs/spec/security.md`).
- **A write asks with what it writes**: `CanWrite`/`CanWriteList`, or `Writes`/`MayWriteTasksAt` of its place with `Sees`; never the user alone, `IsViewer` or a made-up place; viewers and read-only connections write nowhere (`ChangesNothing`), a writing MCP tool says so in `ToolTable`, and a token becomes an asker only in `mcpAuthorized` (A write, in Who asks is an asker).
- **A task's owner is a type** (`taskmodel.Owner`, `go/internal/taskmodel/owner.go`), never handled as a string.
- **What an operation refuses with is a catalog**: a key whose text is in its area's `go/internal/wiki/messages_*.go`, no sentence put together in an operation (The refusal catalog in `docs/spec/testing.md`).
- **The wiki's timezone**: `Now()`, `Today()`, `t.In(Zone())`, never `time.Local` (The wiki's timezone in `docs/spec/users.md`).
- **A move to another space is asked**: no page, task or list goes to another space without `CheckReaders`'s question (Who may move a page to another space in `docs/spec/users.md`, Moving a task or a list to another space in `docs/spec/tasks.md`); a shared task never goes into a private list, and a private one leaves only with the question's yes (`applyList`).
  A taken group or space name is never handed out again (`GroupNameTaken`: A name that is taken, `SpaceNameTaken`: A space's name, both in `docs/spec/users.md`), and what a non-admin may change in the settings file stays one group they own (`groupops.go`; A group's owners in `docs/spec/users.md`): don't widen it.
- **A task's files** stay in `_tasks/files/<id>/_assets/` of its space's folder, never the shared `_assets/`, and move with the task in its commit; their history is that space's, and a new task's files wait in the uploader's own space (A task's files in `docs/spec/tasks.md`).
- **Guides are their owners'**: an admin writes the wiki's guide, a space's owners its guides; a guide pulls in only pages of its own place; a door that lists, searches or reads history asks `Finds`/`CanFind`, one that opens a page by name `CanSee` (Guides are their owners' to write in `docs/spec/security.md`).
- **Gates for new routes**: none answers before the first user, to a visitor or for a viewer's write until put in `setupExempt`, `visitorRoutes`/`visitorEdits` or `viewerWrites`, a visitor's only if it shows nothing of a task, a note or a private page (First run, What a visitor reaches in `docs/spec/security.md`).
- **Sessions** are renewed only by `renewSession`, which keeps the id, never `setSession`, which makes a new id, so a sign-out in the browser would no longer end a copy of its cookie; signing out ends a session everywhere (Signing out in `docs/spec/security.md`).
- **The settings file** `.zone/config` (hashes only), and all of `.zone/`, is never committed or shown, is written 0600, is put in effect whole (`PutInEffect`), and a broken reload keeps the settings before (The settings file is never shown in `docs/spec/security.md`).
- **A page write is an operation in `go/internal/content/pageops*.go`**, under the page lock taken by the door alone (`WithPagesLocked`, whose `PagesHeld` every page write's path takes first; then `TaskFiles.Lock`, then `CommitMu`), keeping text not yet in git and returning `Land`'s error; code writing a task file calls `TaskFiles.Hold()` first (How a page write is made in `docs/spec/rendering.md`).
- **The data format**: what Zonewiki keeps in git never changes so an older Zonewiki would misread it without raising `WikiFormat` with a step (The data format in `docs/spec/deployment.md`).
- The home page `index` always exists and can't be deleted or renamed; a rename re-points the links to a page as Who commits the links in `docs/spec/editor.md` says.
- `ZONE_ALLOW_REMOTE` is the one knob for network access; the binary's default address stays loopback (Network access in `docs/spec/deployment.md`).

---

## Code quality

Build so the next change is cheap.

- **Remove before adding**: when fixing something, first ask whether a mechanism can go instead; no new journal, mark, stored file, cache or start-time repair unless the commit message says why nothing existing serves.
- **One function behind every door**: a rule about who sees or writes what is decided in one function of the access code that every door asks; extend it, never re-check beside it.
- **Fix where every door passes**: in what all doors share, not at the door the bug showed at.
- **A failed or empty answer never grants**: a git error, an unreadable file or member list refuses, or tells the user in Zonewiki's words (the refusal catalog); it is never read as "nothing there, go ahead".
- **Tests use what is shared**: they assert sentences and paths through the shared helpers and fixtures where there are any (`tests/conftest.py`, `wikitest`), not copies of them, and don't repeat another's checks.
- **Say what a change cost** when you report it to whoever asked for it: lines added and removed, the new mechanisms (files, stored state, exported functions) or none, the longest function added, and what was left to clean up.
