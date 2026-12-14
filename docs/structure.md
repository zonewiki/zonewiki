# Project structure

A map of the repository: what each folder and package is for, and where to
look for what. What one Go file is for is in its header comment
(go/structure_guard_test.go keeps one on every file), and gopls lists
what it declares (`./run.sh ask`, AGENTS.md "Asking about the
code"); so this file names files only where a folder's role needs them.
`AGENTS.md` points here; keep it current when the structure changes, and
short (TestReadFirstDocsStaySmall).

## The repository's root

```
/
├── AGENTS.md, README.md, CONTRIBUTING.md, SECURITY.md   # How to work on Zonewiki (the spec's index); for people who find the repo; how a change gets in; how to report a vulnerability
├── LICENSE, THIRD_PARTY_LICENSES  # AGPL-3.0-or-later; Go's, the Go modules' and the model's licenses (the vendored libraries' are beside them)
├── zonefiles.go, go.mod    # Package zonefiles, a module of its own: Zonewiki's own files built into the binary (go:embed: public/, README.md, the manual, the spec, the screenshots, the licenses); go:embed reaches only below its folder, so go/go.mod takes it from ../ (replace)
├── docs/manual/            # The manual, for users (Manual in AGENTS.md); /help shows it
├── docs/spec/              # The feature spec, one file per area (Spec in AGENTS.md)
├── docs/structure.md       # This file
├── docs/licenses/          # mermaid_notices.py: public/vendor/mermaid/THIRD_PARTY_LICENSES from the bundle's source map
├── docs/screenshots/       # The README's and manual's screenshots + make_screenshots.py (./run.sh screenshots)
├── docs/logo/              # The logo (the mark with "Zonewiki" in Source Serif 4, light and dark; GitHub's social preview); make_logo.py writes the SVGs, with --png the PNGs and home-screen icons
├── Containerfile           # The image: a Go build stage (the big vendored bundles packed by scripts/pack-vendor.sh), the model (opt-in), an Ubuntu 26.04 LTS runtime
├── Containerfile.tools     # Tools image: Go with gcc (race detector), Playwright + Chromium, the tests' Python packages, Node, ESLint and TypeScript, gitleaks, git, pngquant, gopls and ast-grep
├── compose.yaml            # Runs the prebuilt ghcr.io image, no checkout or build (docs/spec/deployment.md); compose.build.yaml builds from the checkout; compose.podman.yaml: rootless podman's userns keep-id (run.sh adds it)
├── run.sh                  # The helper: up/down/logs/update, user/config, build, test/e2e/bench/retrieval/binaries/leaks (CI runs these too), ask; bash 3.2-compatible (macOS)
├── scripts/pack-vendor.sh  # Gzips the vendored bundles over 100 KB in a copy of public/ for release builds
├── .githooks/              # pre-commit refuses a secret (gitleaks; on with core.hooksPath .githooks); pre-push, post-commit, post-rewrite run the clone's own .git/hooks/ of the same name
├── .gitleaks.toml, .gitattributes  # gitleaks' rules (the generic key rule skips public/vendor/); LF endings for *.sh and .githooks/*
├── .env.example, .env      # Every setting, commented; your copy (gitignored)
├── dist/                   # Release binaries from ./run.sh binaries, with SHA256SUMS (gitignored)
├── .forgejo/, .github/     # CI (ci.yml: the checks, the bench, search's floor, the image; on GitHub also amd64 + arm64 to ghcr.io and a v* tag's binaries), CodeQL (codeql.yml, .github/codeql/: not tests/, Zonewiki's own models), issue templates (bug, feature; a security problem goes to a private report)
├── go/                     # The server (below)
├── tests/                  # pytest over HTTP against the server (conftest.py, goserver.py, settings.py); e2e/ in a browser; bench_tasks.py the tasks at a team's size (./run.sh bench, not in the suites); retrieval/ a sample wiki, questions and the least search must find (its README.md)
└── public/                 # The browser code, served as it is and built into the binary (below)
```

## go/: the server

Package main and the packages under it in go/internal/. From the bottom:
pure code without Zonewiki's state (the leaf packages), the markdown
renderer and the semantic index, the wiki, the assistants' tools and the
web. Each imports of Zonewiki only what its list in
go/layers_guard_test.go says, and only the web serves HTTP.

- **package main** (go/*.go): the flags, the order of the start, the usage
  and the table of commands (main.go); each command in its file:
  user, group, config (commands.go, editing the settings file as
  settingsedit.go does), export and import (transfer.go, transferstate.go),
  eval (eval.go, `./run.sh eval`); version, health and licenses in
  main.go; the rest where main.go's table points (zonewiki
  manual: internal/web/help.go). Its tests are go/*_test.go, among them the guards
  (*_guard_test.go) that read the whole source: layers, access, owners,
  messages, twins, docs, structure, and the layers inside internal/wiki
  (wikilayers_guard_test.go: each file's, and the uses that point up)
  and internal/content (contentlayers_guard_test.go: pages, tasks).
- **internal/web**: the routes and their handlers, the views and
  templates (templates/, embedded by views.go), login, sessions, OAuth,
  the browser's files (static.go), the HTTP door of /mcp (mcpweb.go), all
  through its Server (server.go), which main makes (New) and serves. A
  route's file is named after its page or area, `<area>web.go`; request
  checks and the session in security.go; the [[tasks:]] embed in tasksembed.go and the
  /api/tasks routes in tasksapi.go; the render's door (Server.markdown) in
  render.go.
- **internal/mcp**: the assistants' tools under the web, which names them
  as mcp.X and makes them for a call (For): the MCP protocol and the type
  Tools (mcp.go), the table of all tools (ToolTable in mcptools.go) and
  their definitions as clients see them (mcp_tools.json); a file a kind of
  tool (mcpwrite.go, mcpreplace.go, mcptasks.go, mcpguides.go, mcpfiles.go
  …, mcpargs.go what they share).
- **internal/wiki**: the wiki made of its parts and started: Wiki
  (wiki.go: NewWiki, by methods of *Wiki, wk), its start (startup.go,
  imports.go, gettingstarted.go; examples/tour/: the pages Add example
  pages writes, embedded); the names the doors read through it
  (contentnames.go, spacesnames.go …); refusals: the texts in messages.go
  and messages_<area>.go (constants alone; go/messages_guard_test.go;
  their types are internal/said's, a refusal is internal/refusal's,
  refusalalias.go names its type).
- **internal/content**: pages, tasks, notes, history, undo: Content
  (contentstruct.go, New; embeds Shared sh, Pages pg, Tasks tk), in
  Wiki; *Content cn; texts: messages*.go. Where:
  - pages: pages.go, pageops*.go (the doors' writes), placelanding.go,
    repointlinks.go, merge.go, folders.go, uploads.go, moveuploads.go,
    cuttemps.go, quicknotes.go, manual.go (zone_help's docs);
  - tasks and lists: tasks.go (writes), tasklogic.go, tasklists.go,
    taskrecords.go, movequestions.go, listrename.go, tagrename.go,
    listfollow.go, taskkinds.go (the kinds of embed: internal/embeds),
    watchfile.go, tasksyntax.go, taskaddress.go,
    taskalias.go (taskmodel's types), tasksetup.go (syntax, logic:
    internal/tasksyntax, internal/tasklogic);
  - history: changes.go, undo.go, lastchange.go, deletedpages.go,
    unversioned.go, versions.go (commits' words: commitwords);
- **internal/search**: Search (searchstruct.go, sr), in Wiki:
  retrieval.go (what a search calls), searchdocs.go, searchindex.go,
  searchrank.go, semantic.go.
- **internal/news**: News (newsstruct.go, nw), in Wiki: watch.go,
  mentions.go, tell.go, notify.go, digest.go.
- **internal/spaces**: Spaces (spacesstruct.go, New, sps), in Wiki, on
  content and news: spaces and groups (spaceops.go, spaceend.go,
  spaceprivate.go, spaceshare.go, spacemakeprivate.go, spaceview.go,
  spaceentries.go, spacemoves.go, spacetransfer.go, spacefolders.go,
  spaceask.go, groupops.go), the settings' edits (settingsedit.go; keys
  and users are internal/people), links.go, signup.go, forgot.go (reset
  mail), the naming (naming.go); texts: messages_spaces.go.
- **internal/storage**, **gitstore**: the storage interface, the git store
  (its pages; its Land: placing, take-back and commit; its grep).
- **internal/store**: land.go, openstore.go, gitstore.go, pagehistory.go,
  deletedhistory.go, commits.go, textgit.go, historyreader.go,
  configfile.go, config.go, mail.go, spool.go,
  usage.go, storage.go, throttle.go, secret.go, wikiformat.go.
- **internal/access**: the access layer Content embeds (*Access, ac;
  accessstruct.go): place.go (which place a path is; what a place is and
  where it is kept are internal/place), membership.go (who is in one for
  an asker; member lists are internal/people), access.go (who may see and
  change what), placewords.go (how a place is shown), pagepaths.go,
  guides.go, spacefile.go (a space's file written), groups.go,
  placefolders.go, private.go, users.go (viewers), grants.go (assistants'
  connections); go/access_guard_test.go says what each alone may say.
- **Test packages and helpers**: internal/wiki/wikitest is a wiki of its
  own for each test of main, the tools, the web and the wiki's external
  tests (New, NewWikiIn, Settle); internal/wiki/helpers_test.go holds
  copies of its helpers for the wiki's internal tests, held to them by
  TestTheWikisHelpersAreWikitests (go/twins_guard_test.go);
  internal/modetest says whether a file's mode holds against the tests'
  process (FolderModeHolds), for every package's tests. A package's
  tests name nothing above it; package x_test (x_test.go, or x_ext_test.go
  beside an internal x_test.go) where they name only what it exports,
  package x where they need its inside. Shared case files: go/testdata/.
- **The leaf packages and those between** (each one's package comment
  says the rest):
  - internal/render: markdown to HTML on goldmark with Zonewiki's rules,
    knowing no wiki (what it needs comes in Env); headings, sections and
    checkboxes as parsed; start at doc.go.
  - internal/semantic: optional semantic search (section embeddings, the
    index and its cache kept fresh in the background, Related pages),
    knowing no wiki (a Source hands it in); the tests' fake embedder;
    start at doc.go.
  - internal/encoder (the embedding model in Go, float16 weights,
    vector kernels with GOEXPERIMENT=simd) and internal/tokenizer (its
    byte-level BPE).
  - internal/textsearch: BM25 ranking, the query syntax, rank fusion,
    difflib's ratio, the index in a mapped file.
  - internal/textdiff: two texts diffed line by line as git diffs them;
    internal/textmerge: three texts merged as git merge-file merges them,
    on textdiff's script (a wiki without git merges with it).
  - internal/taskfiles: the tasks on disk (_tasks/ files filed by owner and
    month, under one lock, and the lists' registries, lists.json);
    internal/taskmodel: a task, its fields and file format, a series'
    dates, and Owner (go/owner_guard_test.go).
  - internal/mdtext (markdown source text: frontmatter, fences, masking,
    headings, wikilinks, slugs), internal/mdimport (a folder of notes, an
    Obsidian vault, planned as pages), internal/settingsfile (the
    settings file's format), internal/wikiarchive (the file a wiki
    moves in, read as untrusted), internal/asker (who is asking),
    internal/atomicfile (a file no reader sees half of), internal/jsonobj
    (JSON objects a member at a time), internal/gitrepo (git run under a
    time limit, pathspecs literal), internal/commitwords (the words of
    Zonewiki's commit subjects, said and read back by one table),
    internal/said (the types of the wiki's catalog of texts, a text and a text with its values;
    go/messages_guard_test.go), internal/oplog (Zonewiki's log, the
    operator's, and text as a terminal may be shown it), internal/place
    (what a place is, its kinds and folders, users', groups' and spaces'
    names; reads no file, knows no asker), internal/people (the settings,
    users, groups, the spaces' files and member lists, who is in what, which
    only the wiki asks; knows no wiki; texts in its messages.go; a test of
    it needing a wiki is the wiki's), internal/refusal (an operation's
    refusal: its kind and catalog text, Refuse, RefuseAs, RefuseSaid,
    RefusalOf, ErrNotFound; texts in messages.go; imports internal/said
    alone), internal/tasksyntax (task syntax in page text: embeds, their
    settings, references, tags; a list's name, address, place in words) and internal/tasklogic (pure task logic), texts in messages.go,
    internal/history (log entries, commit marks), internal/pagefiles (a
    page's path, name, links, uploads): the four ask no wiki.
    internal/embeds: the kinds of embed in page text, their registry.
    internal/sqlitestore: SQLite, tag sqlitestore only.

## public/: the browser code

No build step: served as it is. style.css (the look's tokens in :root)
and tasks.css; zonewiki.js, the entry module every page loads, imports
js/ (ES modules: the editor, search, menus, the page's parts, and the task
app's parts js/task*.js, which tasks.js puts together; see Client code in
`docs/spec/rendering.md`); tasks-core.js, pure task logic shared with the
editor and the Node-run tests. Icons (favicon.svg, icon.svg and the PNGs
rendered from it), manifest.json. vendor/: highlight.js, gemoji, KaTeX,
Mermaid (with its THIRD_PARTY_LICENSES and COPYING.GPL-3.0), Source Serif
4, each vendored with its version and license, no CDN.

## Tech stack

What each concern is built with (Tech Stack in `AGENTS.md` is the short form).

| Concern             | Choice                                       |
|---------------------|----------------------------------------------|
| Server              | Go (`net/http`), one process, one binary (`go/`) |
| Markdown render     | `goldmark` (server renders to HTML), with Zonewiki's rules (`go/internal/render/markdown.go`) |
| HTML views          | Go `html/template` in `go/internal/web/templates` (embedded in the binary), auto-escaped; what every page's layout shows is a typed `pageShell` (`.Shell`), a view's data a struct embedding `view` (`pageView`, `editView`, `historyListView` …; `page()` takes nothing else) |
| Syntax highlight    | `highlight.js` (vendored in `public/vendor/`, no CDN) |
| Math, diagrams      | KaTeX and Mermaid, vendored in `public/vendor/`, loaded by a page that has math or a diagram |
| Fonts               | The system's sans for text; Source Serif 4 for headings, vendored in `public/vendor/source-serif/` (variable weight, Latin and Latin Extended) |
| Styling             | Custom CSS (classless, semantic HTML); the look (warm paper and ink, a deep green accent, serif headings) is shared with zonewiki.com and Zonewiki CP's pages: its tokens are the `:root` variables at the top of `public/style.css` |
| In-browser editor   | Plain `<textarea>` with live preview         |
| Search              | BM25 in `go/internal/textsearch`, optionally fused with semantic search (`go/internal/semantic`; its model run in Go, `go/internal/encoder`); search modal (Ctrl+P) and `/search` |
| Storage             | Plain `.md` files in `$ZONE_DATA` (tasks in `_tasks/*.json`) |
| Container           | Compose with Podman or Docker (Ubuntu 26.04 LTS base image) |
| Tests               | `go test` for the server's internals; pytest over HTTP against the server, Playwright in a browser |

No build step for the browser code (no bundler: the server serves `public/` as it is).
The binary carries `public/` and the docs too (`go:embed` in `zonefiles.go` at the root, a module `go/go.mod` takes from `../`), but a checkout's folders win, so an edit there needs no rebuild (What the binary holds in `docs/spec/deployment.md`).
No database.
Auth is optional (a password, or users; see Key Constraints).
