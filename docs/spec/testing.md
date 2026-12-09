# Tests

Part of Zonewiki's spec (see `AGENTS.md` for the index).

How the suite is set up, which tests guard against a forgotten step, where each area's tests live and how the suites run.
The rules (run it, add tests with every change) are in `AGENTS.md`.
What a test checks is said by its name and its docstring: this file names modules, not cases.

## Harness

### Fixtures and helpers

`tests/conftest.py` holds the shared setup: every test gets a fresh temp wiki (`wiki_dir`: just `index.md`, `_assets/` and `_tasks/`; `git_wiki_dir`: the same set up as a git repository, as Zonewiki does at start; `client`, a server on it),
plus helpers that modules import from `tests.conftest`: `HOST`,
`write_page`,
`create_task`,
`make_list` (a task list, made as New list… makes it) and `list_page` (`write_page`, plus the lists the page's `[[tasks: list=…]]` embeds show, made through the browser's routes with the embed's list settings, and pinned as a `pin=` there says: a page no longer makes or pins a list, so `pin=` in a test's page is this helper's to read, not Zonewiki's; the browser tests have both in `tests/e2e/conftest.py`, taking the page),
`content_hash`,
`section_fields` (the editor's hidden fields for a section, read from its `/edit` page),
`preview` (markdown as `/api/preview` renders it),
`rendered` (a page's article),
`backlinks` and `task_backlinks` (a page's link sections).
The browser tests' `wiki` fixture builds on `git_wiki_dir`.

### The server under test

`tests/goserver.py`: the binary is built once per run (`go build` in `go/`, by pytest's first process, which hands the path to the xdist workers in `ZONE_TEST_BINARY`).
The `client` fixture is a `GoClient`: it takes the calls of Flask's test client (get/post/put/delete with headers, data, json, query_string; cookies) and sends them over HTTP to a server started on the test's wiki,
answering with werkzeug's `TestResponse` (`get_json()`, `get_data(as_text=True)`, `status_code`, `headers`).
A request the server doesn't answer whole (the connection refused or closed, the answer cut off) fails with the HTTP client's own error, to which the client adds whether the server still runs and the end of its log (`_servers_state`; `tests/test_client_harness.py`): the log is gone with the test's folder otherwise.
The browser tests' `wiki` fixture starts one on a port fixed for the session.
That port is below the range the kernel hands out for port 0, in a block of the worker's own (`session_port` in `goserver.py`: `gw3` has 20300–20399):
between two tests it is free, and a port taken by another server, another worker or Chromium would fail every test the worker has left.

The settings a test changes in `tests/settings.py` (`monkeypatch.setattr(settings, "PASSWORD", …)`: `HOSTS`, `LOCALE`, `NOSHARE_TAGS`, `GIT_ENABLED` (a `PATH` without git) …) reach the server in its settings file,
`.zone/config` (`config_text` in `goserver.py`: the settings that differ from Zonewiki's defaults, passwords and tokens as their hashes, then `settings.CONFIG_FILE`, more of the file's text, then the users as `[user …]` sections;
written before the server starts, and removed once the settings give none),
the deployment's (`ZONE_ALLOW_REMOTE`, `settings.ENV`) as its environment): when they change,
it restarts on the same wiki (and port) before the next request;
the browser tests' server restarts the moment a test sets one (a `__setattr__` on the module), since requests made with `page.request` don't pass `_new_page`'s route.
`settings.USERS` maps a name to its password and token, `settings.USER_SETTINGS` a name to more of its section (`role`, `disabled`);
`goserver.py` writes their hashes into the settings file (`password_hash`: a fixed salt and few iterations, so the server's settings stay the same between requests and logins are quick).
The tests' server has `no-login = yes` (`settings.NO_LOGIN`), so the first-run page doesn't stand in the way.
Zonewiki looks at the settings file at most once a second, so a test that rewrites it while the server runs waits that out (`write` in `tests/test_config.py`) rather than polling logins, which the throttle would count.

Zonewiki's docs folder (`settings.DOCS`, which `TestZoneHelp` points elsewhere) reaches the server as `--docs`;
the semantic index (`settings.SEMANTIC`, a `tests/semantic.py` `FakeIndex`: words mapped to a few "concept" axes, so no model) as `--semantic-test`: the server gets the fake concept embedder and floors (`go/internal/semantic/embedtest.go`), syncs once at start when the test called `sync()`, and restarts after each `sync()`, so it sees the wiki as it is then.

A server makes the wiki a git repository at start (`GitSetup`), so every module's wiki is a repository, and `git_setup(tmp_path_factory)` (a server started and stopped) is how a test "restarts Zonewiki" (start-up commits, `index.md`, the yearly archives).
`settings.GIT_ENABLED = False` gives the server a `PATH` without git, for the fallbacks; the git tests skip when git is not installed.

### Other test doubles

- Mail: `FakeSMTP` in `tests/test_signup.py` is an SMTP server in the test (`ZONE_SMTP_TLS=none`); `tests/test_task_notify.py` uses it too.
  Task mail is sent in the background, so `mails(smtp, n)` waits for it.
  The Go side has `fakeSMTP` in `go/internal/wiki/mail_test.go` and `storeSMTP` in `go/internal/store/mail_test.go`.
- A failed commit: `tests/test_upgrade.py` puts a `pre-commit` hook in the wiki's repository to stop the move into `spaces/` half way, which the next start finishes (`test_a_start_stopped_half_way_is_finished_by_the_next`).
- `run.sh` without an engine: `tests/test_run_sh.py` puts a stub `podman` first on `PATH` (it logs its arguments; `run`/`start` exit with `FAKE_EXIT`), in a scratch git repo holding copies of `run.sh` and `.githooks/pre-commit`.
  Its hook tests skip when a local gitleaks is on `PATH` beside bash; one in a folder of its own (the tools image's) is left off the scratch repo's `PATH`, so they run there and in CI.
- A socket handed over as systemd would: `tests/test_socket.py` holds the socket itself and starts Zonewiki with `--addr fd:N` (and `ZONE_IDLE_EXIT=1s`).
- Node: `tests/test_tasks_core.py` and `tests/test_text_parity.py` run `public/tasks-core.js` and `public/js/mdtext.js` under Node (`node -e`) and skip without it; the tools image installs Ubuntu's `nodejs`.
- ESLint: `tests/test_js_guards.py` runs it over the browser's code with the rules in `tests/eslint/eslint.config.mjs`, and skips without it; the tools image installs it with `npm ci` from `tests/eslint/package-lock.json` (to `/opt/zonewiki-lint`; `ZONE_ESLINT` names another).
- The clock in the browser: Playwright's clock moves time where a test waits for a minute to pass (`test_tasks_show_what_someone_else_changed_within_a_minute`).

### Browser tests (`tests/e2e/`)

End-to-end tests drive the real app in headless Chromium via Playwright.
They run in the tools image (`Containerfile.tools`, based on Microsoft's Playwright image; it also has Go, Node, gitleaks, pngquant for the README's screenshots, and gopls and ast-grep for questions about the code) so the app image stays browser-free and the app still has no build step or npm.
`./run.sh e2e` builds that image (cached) and runs them in parallel (Suites and runs, below) with the repo bind-mounted; extra args pass through to pytest (e.g. `./run.sh e2e -k tasks`).
Without Playwright installed they skip, so plain `pytest tests/` is unaffected.

- `conftest.py` starts a server per test on a fresh temp wiki with its own git repo (on a port fixed for the session); each test gets a fresh browser context.
  Dates in the task app's date picker go through `pick_date(picker, d, tap=False)`: the tests take dates from the real clock (today + N), and the picker opens on the month of the date it holds, so near a month's end the date can be a page before or after.
  Tests of how the editor behaves over a slow connection (`test_editor.py`'s `slow_saves`) put a small proxy between the browser and the server that answers auto-saves 2.5 seconds late.
  A request to any other host is aborted (offline, deterministic) and fails the test: Zonewiki loads nothing from a CDN.
  Uncaught page JS errors fail the test.
- A test that never ends: under load Playwright's driver or the browser sometimes dies (`new_page` fails with "Target crashed" or "Connection closed while reading from the driver"), and the next call of its sync API then waits forever, which nothing inside the test can interrupt.
  So `conftest.py` stops the process of a test that runs longer than `TEST_TIMEOUT` (120 s; the slowest takes under 10), setup and teardown included (`pytest_runtest_protocol`), after writing which test it was and where every thread stood.
  With pytest-xdist that process is one worker: the run reports the test as failed ("worker crashed while running …") and goes on with a new worker, instead of standing still until someone stops it.
  Such a failure says the machine was short of CPU or memory, not that Zonewiki is wrong: run the test again by itself.
- A page is ready before a test acts on it: `page.goto`, `page.reload` and `page.wait_for_url` return only once Zonewiki's code has started on the page and every task list that started shows its tasks (`_wait_when_there`, `READY_JS` in `conftest.py`).
  Before that a click does what the plain HTML does (a dialog's form posted as it is, its error in the URL) and a task list has no cards, which on a busy machine is what a test met.
  The page says so itself: `<html data-ready>` once the entry module `zonewiki.js` has run, `data-loaded` on a `.tasks-app` once it has drawn its tasks (`fetchTasks` in `js/taskdata.js`; on Closed once those are there); only the tests read the two.
  A page without Zonewiki's script (a download, an error page) counts as ready, once it is read to its end: `wait_for_url` returns when the address has changed, before the new page's script tag is there to be found.
  `ready=False` on any of the three returns as Playwright does, for a test that keeps the script from running or looks at the page while it loads.
  After a navigation none of them started (a link clicked, a form that leaves the page), `wait_ready(page)` waits the same way where the next step needs it.
- Waiting: for what the page shows, `expect(…)`, which waits by itself, up to 15 s (`WAIT_MS`; Playwright's own 5 s ran out on a machine busy with other work).
  A passing test waits no longer for that; only a failing one takes so long to say so.
  An action whose result the app takes back is a `click()`, not a `check()`: `check()` fails when the box is unticked again before it looks.
  The page's address is asked with `expect(page).to_have_url(…)` / `not_to_have_url(…)`, not read from `page.url` right after the page changed it itself (`history.replaceState`): `page.url` is what Playwright last heard, which can be a moment behind what the page already shows.
  For what it can't watch (the API's answer, a file on disk, a request a route held back), `wait_until(page, predicate)` from `conftest.py`, which looks every 100 ms (as long as `expect`) through the page, so the page's routes and events go on meanwhile (`time.sleep` would stop them).
  A fixed `page.wait_for_timeout(…)` is only for showing that nothing happens (no request went out, a card stayed where it was) and for the pace of a gesture (a touch held, a drag's steps): never for something that is about to happen.
- The page catches up with the server: Zonewiki writes before it answers, so a test that saw a change in the API or on disk could act on a page that hadn't had the answer yet (a menu still offering Follow, a dialog opened from the task as it was, a box ticked and the page reloaded before its request went through).
  So `wait_until`, `page.goto` and `page.reload` first settle (`settle(page)` in `conftest.py`): they wait until the page's own fetch and XHR requests of its current document have their answers and the page has handled them, and fail naming a request that never ends.
  A test that holds a request back in a route passes `settled=False` (to `wait_until`, `goto` or `reload`).
  A request of a page that is gone is not waited for: the harness forgets a document's requests when the next one is asked for and again when it is there, since a page sends on until then (the uncommitted count, asked while the browser was sent to another host, never said it ended).
- Where things are: a test measures with `box_of(locator)` from `conftest.py`, never with Playwright's `locator.bounding_box()` (a guard fails for one: Guards, below).
  `box_of` first calls `still(page)`, which settles, then waits for the fonts (the serif heading font moves what is under it when it arrives) and for transitions and animations to end (on a phone the uncommitted badge comes with its request's answer and moves the page down).
  It never returns `None`: a list drawn again by a late answer replaces its cards, and a card found before and measured after had no box, which a busy machine met as `'NoneType' object is not subscriptable`; an element that isn't shown fails in `box_of`, by its name.
  `box_of(locator, moving=True)` measures at once, for a test that looks while something moves, or that stopped the page's clock or holds a request back (`still` would wait for what the test stopped).
  A pointer is put where a thing is, so the same holds before a `hover()` on what CSS shows only under the pointer: `still(page)` first.
  And before a size read in the page itself (`clientWidth`, `scrollWidth` in an `evaluate`), which `box_of` doesn't see: `still(page)` first.
  What fits itself to its room does so a frame after the room changed (the narrow breadcrumb's folders, by a `ResizeObserver`, when the uncommitted badge arrives), and a size read in between is the old layout in the new room.
- A view opened is there: `open_tab(page, view)` returns once the view has what it asked the server for (it settles).
  Completed loads after its link's click and draws the list again; `data-loaded` is from the page's load and says nothing of it.
  A test that looks between two steps of a gesture that a timer ends (the open card closing 400 ms after a press on another) stops the page's clock meanwhile (`page.clock.pause_at`, then `resume`), or a slow machine runs the timer out between the looks.
- The pace of a touch: a swipe or quick move starts with `quick_touch(page, cdp, start, first_move)`, which sends the finger down and its first move again when this process took longer between them than a long press would allow (`LONG_PRESS_MS`): a busy machine otherwise turned the swipe into a drag.
- No test is run again when it fails (no rerun plugin): a test that fails now and then waits for the wrong thing, and a rerun would hide that.
  Such a test is found, and its fix shown to hold, with `./run.sh flaky` (A test that fails now and then, below).
- Touch: `new_page(**TOUCH_PHONE)` gives a phone context with touch input, `hover: none` and `pointer: coarse` (use `.tap()`).
  Long-press drags are sent as CDP touch events.
  Full-page screenshots of such a context lose the touch/hover emulation (Playwright re-renders with changed device metrics), so assert on computed styles/sizes rather than on a full-page image.
- `test_screenshots` writes full-page PNGs of each view at phone/desktop × light/dark to `tests/e2e/_screenshots/` (gitignored) for visual review.
  It asserts nothing about appearance.
- Playwright's HTML5 drag cannot auto-scroll mid-drag, so drag tests must keep source and target on screen (e.g. enlarge the viewport).
- Keep the `playwright==` pin in `tests/requirements.txt` equal to `Containerfile.tools`' image tag version.
- Content-Security-Policy: Zonewiki's pages run under `script-src 'self'` (The page policy in `docs/spec/security.md`).
  The harness collects the violations Chromium reports on the console (`page.csp_violations`) and fails a test that has any, so new code can't bring in an inline script or handler unnoticed; a test that blocks one on purpose (`test_security.py`) clears the list.
  Under that policy Playwright can't `eval` in the page: `page.wait_for_function` needs a function (`"() => scrollY > 0"`), as an expression string is evaluated with `eval`; `page.evaluate` works either way.

## Guards

Tests that fail when a change forgets a step elsewhere: a new route, tool, setting, field or dependency that the rest of the suite or the docs don't know of yet.

| Test | Enforces | When it fails |
|------|----------|---------------|
| `test_every_route_is_covered` (`tests/test_places.py`) | Every route Zonewiki registers is probed for leaks of another user's private page and tasks, or exempt | Add a probe to `READS` or `WRITES` (or, with a reason, to `EXEMPT`) |
| `test_every_tool_is_covered` (`tests/test_places.py`) | Every MCP tool is probed the same way | Add a probe to `MCP_READS` or `MCP_WRITES` |
| `tests/test_places.py` | Those probes, asked of every place in `PLACES` as each of its outsiders: a user's private place as an editor, a group's folder and a made space (the probes that have to do with pages and files, aimed at it) as an editor and an admin outside it, the made space listed as the same (its title on `/spaces` in Listed spaces, or an admin's Other spaces, alone, and in no other answer), the made space ended as the same and its writes as its own members too (`closed_to`: nobody changes an ended space through any door), the made space with a user who reads it (`closed`: they change nothing of it through any door) and one who reads it and writes through a group (`writes_too`: never refused as one who reads it alone), and the main space narrowed and off as an editor and an admin outside it | Nothing to add for a place: each takes the tables' probes; fix the leak. A further kind of place is one more `Place` there |
| `tests/test_group_lists.py` | A group's list leaks nothing to non-members on the routes that show or write tasks and lists | No completeness check: add a probe to `READS`/`WRITES` for a new task or list route by hand |
| `tests/test_narrowed.py` | The MCP probes of the two modules above, asked by the owner through a connection without the place, answer as to a stranger | Fix the door that asks a name instead of the asker (`go/internal/access/access.go`, `go/internal/access/membership.go`) |
| `test_every_write_route_is_probed` (`tests/test_roles.py`) | Every write route is refused to a viewer with nothing changed or committed, and changes nothing of the main space for a user who reads it through `everyone:reads` (nor is one who also writes there through a group refused as one who reads it alone) | Add it to `WRITES` (or `EXEMPT`); a viewer's write goes in `viewerWrites` |
| `test_every_write_tool_is_probed` (`tests/test_roles.py`) | Every writing MCP tool is refused to a viewer | Add it to `MCP_WRITES` |
| `test_the_lists_are_the_servers` (`tests/test_public.py`) | The test's `VISITOR`/`EDITS` equal `visitorRoutes`/`visitorEdits` in `go/internal/web/server.go`, and name routes that exist | List a new visitor route in both, after checking it shows no task, note or private page |
| `test_every_route_is_a_visitors_or_closed` (`tests/test_public.py`) | Without a session every route sends to the login page unless it is a visitor's (or needs no login) | Close the route, or list it as above |
| `tests/test_task_app_wiring.py` | Every `app.name` a task-app part uses is put on `app` by `tasks.js` or returned by a part, none twice | Fix the misspelled or moved name, or return it from its part |
| `test_the_browsers_code_passes_eslint` (`tests/test_js_guards.py`) | The browser's code (`public/*.js`, `public/js/`) passes ESLint with the rules in `tests/eslint/eslint.config.mjs`: no name that isn't there (`no-undef`, the browser's names listed there), no class or constant used above its definition, `===`, nothing unused; and every script outside `public/vendor/` is among the files read | Fix the line; a browser name used for the first time goes on the config's list |
| `test_html_is_put_together_as_text_no_more_than_today` (`tests/test_js_guards.py`) | HTML set from text (`innerHTML =`, `outerHTML =`, `insertAdjacentHTML`; not the empty text or a constant in capitals) in no more places per file than `HTML_FROM_TEXT_TODAY` says, and no fewer | Build the elements (`createElement`, `textContent`) or the HTML with a function that escapes what it is handed; lower the number with the code |
| `TestAskersAreMadeInFewPlaces` (`go/asker_test.go`) | Only the listed functions call `AsUser`; no `AsUser(user.Name)` (or `rq.User.Name`, `userOf(r).Name`); an `asker{…}` written only where a connection's is made | Pass the request's asker; a deliberate new `AsUser` goes on the list after a look at where its name comes from |
| `TestWhatIsTheirsIsAskedInOnePlace` (`go/asker_test.go`) | Owners and group membership are asked of an asker only in `go/internal/access/membership.go` (`go/internal/access/place.go`, `go/internal/access/access.go` and `go/internal/access/placewords.go` are held to it as any other file) | Ask `Own`/`sees`, `CanSeeTask`, `CanSeeList`, `SpacePlaces` or `HasPrivate` instead |
| `TestAWriteIsAskedWithWhatItWrites` (`go/access_guard_test.go`) | Outside `go/internal/access/access.go` (`go/internal/access/place.go`, `go/internal/access/membership.go` and `go/internal/access/placewords.go` are held as any other file), `ChangesNothing` and `MayWriteTasks` (may this user write at all) are asked only in the functions its list names, as often as it says: where there is no place to ask with | Ask `CanWrite` with the page or `CanWriteList` with the list, or `Writes` / `MayWriteTasksAt` with the place the write goes to |
| `TestAWriteSaysWhyItIsRefusedInOneFunction` (`go/access_guard_test.go`) | A write's refusal worded on the spot (`MsgVisitor`, `MsgReadOnly`, `MsgReadOnlyConnection`, `MsgSpaceEndedClosed`, `MsgSpaceEndedPrivate`, `MsgSpaceReadsOnly`, `MsgGuide`, package access's, and the wiki's names for them) outside `WriteRefused` and the message files, but in the functions its list names, each with why | Say why with `WriteRefused(user, place)`, or `WriteRefused(user, Place{})` where no place is known yet |
| `TestAWriteIsDecidedInOneQuestion` (`go/access_guard_test.go`) | Who is in a place to write (`membership.writes`) read outside `Writes`, but in the functions its list names (`WritesGuide`) | Ask `Writes`, or `CanWrite`, `CanWriteList`, `MayWriteTasksAt`, which ask it |
| `TestAWriteIsAskedUnderTheNewestSettingsToo` (`go/access_guard_test.go`) | A question a write asks of the settings (`Writes`, `ChangesNothing`, `CapRefused`, `GuideRefused`, `MayRestore`, `AdminWrites`, `OwnsTasksAt`, `ManagesSpace`, `MayChangeComment`, `mayDeleteTask`) that doesn't ask `UnderBoth`; a function that reads the settings through `SettingsUnder` and `Settings` both | Ask through `UnderBoth`, and read the settings in what it asks through `SettingsUnder` alone |
| `TestAWriteIsAskedWithItsOwnPlace` (`go/access_guard_test.go`) | `Writes` and `MayWriteTasksAt` are handed a place made up on the spot (`Everyone()`, `Place{…}`) only in the functions its list names, where what is written is everyone's | Ask with the place that is written (`PlaceOf(slug)`, `OwnerPlace(owner)`); where there is none, the write is asked of the user and listed in the guard above |
| `TestAPageIsWrittenInOnePlace` (`go/access_guard_test.go`) | `pagefiles.WriteText` (a page written; found by what it is, under any import name, called or handed on, in package main and every package it imports) or `os.Rename` (a file moved) called outside `writeFiles` in `go/internal/wiki/pageops.go`, but in the functions its list names, each with why (Zonewiki's own upgrade and host commands, files that are no pages, a group's home made on a visit) | Write the page through `writeFiles` with every other file the operation writes, so what the wiki's guide pulls in after it is asked of them all at once (`GuidePullsRefused`) before anything is written |
| `TestOnlyTheWikiMovesFilesOfPagefiles` (`go/access_guard_test.go`) | A function its list `pagefilesWikiOnly` names (`pagefiles.MoveInto`, `MendInto`: a folder of files moved or mended into another, unasked and uncommitted) used outside `go/internal/wiki` and `go/internal/pagefiles`, a call or a value alike; a listed name `pagefiles` doesn't export fails | Call the wiki's operation, which asks who may first and commits what it moved |
| `TestTheStoreIsReachedThroughTheWiki` (`go/access_guard_test.go`) | A field or method of `store.Store` (promoted onto `*Wiki` by its embedding, or selected directly) used outside `go/internal/wiki` and `go/internal/store`, in any other package of `go/` and its tests, where its list `layerMembersToday` (keyed by folder and member) doesn't name it; a listed use that is gone fails too; it reads the linux build, so a file built only elsewhere that imports Zonewiki's code fails | Call the wiki's operation that checks who may; a deliberate use goes on the list with its reason in the commit |
| `TestOnlyTheWikiAsksTheAccessLayer` (`go/accessexports_guard_test.go`) | A name of its list `accessExports` (what the access layer exported for the wiki's own layers: `SettingsUnder`, `SeesIn`, `RemovePlaceFolder`, `NewAccess` …, matched by what it names, promoted onto `*Wiki` or not, or the wiki's alias or forwarder of it) used outside `go/internal/wiki` and `go/internal/access`, in any other package of `go/` and its tests, or an interface there declaring a method named as one of `Access`'s; a listed name package access doesn't declare fails | Call the wiki's operation that asks it |
| `TestOnlyTheListedPagefilesWrite` (`go/access_guard_test.go`) | In `go/internal/pagefiles`, os's writers (`osWriters`) or package `atomicfile` used by a function its list `pagefilesWriters` doesn't name (`WriteText`, `moveFilesInto`, `copyFile`), or more often than it says | Write through the wiki; a new writer in pagefiles is held as `WriteText` or `MoveInto` are before it goes on the list |
| `TestTheKeptFoldersAreBuiltInOnePlace` (`go/access_guard_test.go`) | Outside `go/internal/access/place.go` and `go/internal/place`, with an empty list: `SpacesDir`, `keptDirs`, `ClosedDir`, a field of those names (or `PrivateDir`/`GroupsDir`), a string that starts with `spaces/`, `private/` or `groups/` (the two folders that are no one's with users: code that still builds a path there reads or writes where no one sees), and the bare word as a part of a path (`filepath.Join("spaces", …)`, `fmt.Sprint`); and, outside `go/internal/access/place.go`, `go/internal/access/membership.go` and `go/internal/access/access.go`, with a list of their own, every use of `SpacesFolder()` (the folder of them all: listed, compared with, named in a message), however it is written | Ask `PlaceOf` whose a path is, `Place.Folder()`, `PrivateFolder`, `UserFolder`, `SpaceFolder` or `OwnerFolder` where a place is kept, `InUserFolder`/`InSpaceFolder` whether a path is in one; a pattern that spells such a path goes in `go/internal/access/place.go` |
| `TestTheUsersFolderIsSpelledInOnePlace` (`go/access_guard_test.go`) | In all of the Go code but its tests (the packages below the wiki and `wikitest` too), outside `go/internal/access/place.go`: a string that holds `spaces/~`, the users' folder; comments aren't read | Ask `UserFolder(name)` for a user's folder, `InUserFolder` whether a path is in one, `AddressedFolder` for the folder an address names (`~alice`); a log line or an error says the folder with `UserFolder("<name>")` |
| `TestAPlacesKindIsNamedInOnePlace` (`go/access_guard_test.go`) | Outside `go/internal/access/place.go`, `go/internal/place`, `go/internal/access/membership.go` and `go/internal/access/placewords.go` (so in `go/internal/access/access.go` too), with an empty list: a place's kind (`OfUser`, `OfSpace` …, `p.Kind`), whose it is (`p.Name`, `p.User()`, `p.Group()`), and a place made with its fields, told by its type: a literal with elements of `Place`, of another name of it or of a type of its fields (`Place{OfSpace, g}`, `Place{Kind: 2}`, the `{…}` of a `[]Place` or `map[k]Place`; `Place{}` is no one's), and a conversion to `Place`; and, with a list of their own, every use of what says whose a place is under a name of its own (`Place.Author`, `ListsOwner`, `IndexName`, `MarkedAs`, `PlaceName`, `NewFrom`) | Ask the place (`shared`, `personal`, `forMembers`, `own`, `sees`, `theirs`, `Within`, `folder`, `home`, `uploads` …) or a function of `go/internal/access/placewords.go` for its words and marks; get a place from `PlaceOf`, `PlaceAt`, `OwnerPlace`, `PlaceOfTask` or `Everyone()`; what none answers becomes a method of `Place` in `go/internal/place` (a function of the wiki's in `go/internal/access/place.go` where it needs the wiki; in `go/internal/access/membership.go` where it takes who asks), or a function in `go/internal/access/placewords.go` where it says a place in words or marks |
| `TestMembershipIsAskedInOnePlace` (`go/access_guard_test.go`) | Who is in a group, with two lists: outside `go/internal/access/membership.go`, the settings' `MemberOf`, `GroupsOf`, `groupIn`, `GroupMembers` (the people of a group, by a name); outside `go/internal/access/place.go`, `go/internal/access/membership.go` and `go/internal/access/access.go`, `SpacesFor` and `InSpace` (an asker's groups by their names: where a name is shown) | Ask the place (`Sees`, `CanSee`, `CanSeeTask`, `CanSeeList`) for what an asker sees, `PlaceAt(folder)` or `OwnerPlace(owner)` for the place a name means, `SpacePlaces` for the places an asker is in, `PlaceSeers` or `ListMembers` for a place's people |
| `TestAConnectionsLimitsDecideInOnePlace` (`go/access_guard_test.go`) | What a connection was given less than its user sees is read in `Member` and where an asker is made, in the functions its list names, in every file (`go/internal/access/membership.go` too): a call of `HasPrivate`, `HasSpace`, `Narrowed` or `WithSpaces`, a read of `NoPrivate` or `OnlySpaces`, and those two set in an `Asker{…}` | Ask the place (`Own`, `Sees`), `HasPrivate` or `LacksPrivate` for the asker's own private place, `SpacePlaces` or `SpacesFor` for their spaces |
| `TestAPlaceIsWhatItIsWhoeverAsks` (`go/access_guard_test.go`) | Nothing in `go/internal/access/place.go` or `go/internal/place` names who asks: not `Asker`, not `AsUser`, not a question of `Place` that takes one (`Member`, `Sees`, `Own`, `Theirs`, `Writes`) | Put what depends on who asks in `go/internal/access/membership.go` (who is in a place) or `go/internal/access/access.go` (who may see or change what is kept there) |
| `TestAnOwnerIsAskedNotSpelled` (`go/owner_guard_test.go`) | Outside `go/internal/taskmodel/owner.go`, in the package and in `go/internal/` (the task store too), with an empty list: a task's or a list's owner (`taskmodel.Owner`) treated as text: converted to or from a string, a string constant used as one (`o == ""`, `Owner: "alice"`, also through the standard library: `slices.Contains(owners, "alice")`), its `String()` compared, switched on, indexed, sliced, measured or handed to package `strings`, an owner indexed, sliced, ranged over, measured, added to or spread into an `append`, text put together with `+` or a constant starting with `@` handed to `UserOwner`, `SpaceOwner` or `ParseOwner`, and the names `GroupOf` and `privateOwner`; what it doesn't see is said below the table | Make an owner with `SharedOwner`, `UserOwner`, `SpaceOwner` or `ParseOwner` and ask it (`Shared`, `User`, `Group`, `Personal`, `Private`; two owners compare with `==`); who sees its tasks is `OwnerPlace(owner)`'s; what no method answers becomes one in `owner.go` |
| `TestSearchKeepsNoIndexForEveryoneApart` (`go/retrieval_test.go`) | In search's code (`go/internal/wiki/retrieval.go`, `go/internal/wiki/searchdocs.go`, `go/internal/wiki/searchindex.go`, `go/internal/wiki/searchrank.go`, `go/internal/wiki/semantic.go`) the shared place is named (`Everyone()`, `Place.Shared`) only in the function its list names, as often as it says: where a place's docs differ by what the place is (where its files are) | Ask the doc's place (`PlaceOfDoc`) and the place who sees it (`Sees`); keep the shared place's index as every place's is kept (`IndexCache.View`, `PlacePath`), not in a field, key or file of its own |
| `TestADocIsWhatItIsWhoeverSearches` (`go/retrieval_test.go`) | Nothing in `go/internal/wiki/searchdocs.go` names who asks: not `Asker`, `AsUser` or a request's `user`/`who`, not a question of what someone may see (`CanSee`, `CanSeeTask`, `SeesTasksAt`, `HiddenPage`, `HiddenDoc`, `DocVisible`, `Member`, `sees`, `own`, `theirs`, `writes`): a doc's text, tokens and key are made once for every reader of its place | Put which docs an asker's search reads in `go/internal/wiki/searchindex.go` (`DocPlace.SeenBy`), what of the results they see in `go/internal/wiki/retrieval.go` (`DocHider`) |
| `TestAPlacesFolderNeedsNoGroupsPage` (`go/placefolders_test.go`) | What is done to a place's folder (`go/internal/access/placefolders.go`, `spacefolders.go`) names nothing `go/internal/access/groups.go` or `groupops.go` declares (a function, type, constant, variable, field or method), told with `go/types`; what it doesn't see is said in the test's comment: the Groups page calls the folder's operations, never the other way round | Hand the folder's function what it needs (the folder, the words for what is done) from `go/internal/access/groups.go` or `groupops.go`, or move what both need out of them |
| `TestTheProcessKeepsNoNewState` (`go/structure_guard_test.go`) | The variables at the top of a file that are state of the process (assigned, changed or locked while Zonewiki runs: a setting, a cache, a lock, a count), in the package and in `go/internal/`, are the ones its two lists name: `processOwn`, what every wiki of the process shares on purpose or a value that never changes, each with its reason, and `processState`, the listener's few (where the browser files and docs are served from, the socket, when it was last asked), which wait for a process that serves several wikis; what counts is said at `stateVars` there | Make what a wiki keeps a field of `Wiki` (`go/internal/wiki/wiki.go`), reached by a method of it; a table that never changes isn't counted when it is made where it is declared; what is the process's on purpose goes in `processOwn` with its reason. An entry whose variable is gone is taken out |
| `TestNoFunctionGetsLonger` (`go/structure_guard_test.go`) | No function of the package or of `go/internal/` has over 100 lines but those its list `longFuncs` names, and none of those more than the list says | Split the function (its steps as functions, a table for what repeats); a listed one may get shorter, and leaves the list once it fits |
| `TestNoFunctionGetsMoreComplex` (`go/structure_guard_test.go`) | The same for complexity: no function there is more complex than 15 (1, and one for each `if`, `for`, `range`, case but the default, `&&` and `||`) but those its list `complexFuncs` names, and none of those more than the list says | Move decisions into functions with a name or a table, return early rather than nest, give each case of a big switch its own function; a listed one may get simpler, and leaves the list once it fits |
| `TestMessagesAreTheCatalogs` (`go/messages_guard_test.go`) | A `message` constant is declared only in a file of the catalog (`go/internal/wiki/messages*.go`, `go/internal/people/messages.go`, `go/internal/refusal/messages.go`, `go/internal/tasksyntax/messages.go`, `go/internal/tasklogic/messages.go`, `go/internal/pagefiles/messages.go`; each must be there), which declares nothing else; every key (by its name, or with its package's in front, as `tasksyntax.MsgSpaceMain`) handed to `refusal.Refuse` or `refusal.RefuseAs`, or given its values by `With`, is one of them, with as many values as its text has verbs, each of the verb's kind (`%d` an integer; `%s`, `%q` a string, an error or a Stringer); a text has no other verb, isn't empty, isn't `"%s"` alone but for `wholeTexts`, is used, and is no other key's text; `Refuse`, `RefuseAs` and `With` are only called, never taken as a value; no `refusalError` is written outside `Refuse`, `RefuseAs` and `RefuseSaid`; no `said` is written as a literal outside `go/internal/said` (whose file declares the types `Message` and `Said`, which `messages.go` names `message` and `said`, and their methods alone), in the package and in `go/internal/` | Put the text in its area's `go/messages_*.go` (one more than one area uses in `go/internal/wiki/messages.go`) and refuse with its key and the values it takes; for two keys with one text, keep one; a text from outside the program passed on whole goes in `wholeTexts`, with why |
| `TestRenderImportsOnlyLeaves` (`go/layers_guard_test.go`) | The renderer's files (`go/internal/render`, its tests too) import of Zonewiki only the leaf packages its list `renderImports` names, each with its reason (`mdtext`), and nothing of `net/http`; package main it can't import (Go refuses) | Hand the renderer what it needs of the wiki in `render.Env` (a function the wiki sets, as `LoadsFrom`); a pure helper it needs goes in it or in a leaf package, which then gets its line and reason |
| `TestPlaceImportsOnlyLeaves` (`go/layers_guard_test.go`) | Package place's files (`go/internal/place`, its tests too) import of Zonewiki only what its list `placeImports` names (`taskmodel`, `taskfiles`), and its code neither `os`, `io/fs` nor `net/http`: what a place is reads no file | Put what needs the wiki's files, users or an asker in `go/internal/access/place.go` or `membership.go` |
| `TestPeopleImportsOnlyLeaves` (`go/layers_guard_test.go`) | Package people's files (`go/internal/people`, its tests too) import of Zonewiki only what its list `peopleImports` names, each with its reason, and nothing of `net/http`: who is in what is asked of the settings, never of a request | Put what needs the wiki, an asker's limits or a request in `go/internal/access` (`membership.go`, `access.go`) |
| `TestRefusalImportsOnlyLeaves` (`go/layers_guard_test.go`) | Package refusal's files (`go/internal/refusal`, its tests too) import of Zonewiki only what its list `refusalImports` names (`said`), and nothing of `net/http`; its files but the tests are those `refusalPackage` lists | What a door answers for a refusal stays in the door (`refusalStatus`, `callMCPTool` in the web); a new file in package refusal is listed in `refusalPackage` only if it is a refusal's |
| `TestTasksyntaxImportsOnlyLeaves` (`go/layers_guard_test.go`) | Package tasksyntax's files (`go/internal/tasksyntax`, its tests too) import of Zonewiki only what its list `tasksyntaxImports` names, each with its reason (leaves: `asker`, `mdtext`, `oplog`, `people`, `place`, `refusal`, `said`, `taskfiles`, `taskmodel`), and nothing of `net/http`; its files but the tests are those `tasksyntaxPackage` lists | What reads or writes the wiki's files or asks the wiki stays in `go/internal/wiki`, which hands the syntax what it needs; a new file in package tasksyntax is listed in `tasksyntaxPackage` only if it is syntax, names or their catalog |
| `TestTasklogicImportsOnlyLeaves` (`go/layers_guard_test.go`) | Package tasklogic's files (`go/internal/tasklogic`, its tests too) import of Zonewiki only what its list `tasklogicImports` names, each with its reason (leaves: `asker`, `commitwords`, `jsonobj`, `mdtext`, `people`, `place`, `refusal`, `render`, `said`, `taskmodel`, `tasksyntax`), and nothing of `net/http`, `os` or `io/ioutil`; its files but the tests are those `tasklogicPackage` lists | What reads or writes the wiki's files or asks the wiki stays in `go/internal/wiki`, which hands the logic the tasks and histories; a new file in package tasklogic is listed in `tasklogicPackage` only if it is pure task logic |
| `TestHistoryImportsOnlyLeaves` (`go/layers_guard_test.go`) | Package history's files (`go/internal/history`, its tests too) import of Zonewiki only what `historyImports` names, each with its reason (leaves: `atomicfile`, `commitwords`, `gitrepo`, `oplog`, `people`, `place`, `taskmodel`, `tasksyntax`), and nothing of `net/http`; its files but the tests are those `historyPackage` lists | What asks the wiki or sees for a reader stays in `go/internal/wiki`; a new file in package history is listed only if it is what Zonewiki makes of git's answers |
| `TestOnlyTheWikiReadsHiddenChanges` (`go/access_guard_test.go`) | The names of `historyWikiOnly` (`LogEntry.HiddenChanges`, `LogEntry.AddHidden`, `CommitSplit`, `CommitSplit.Hidden`, `OwnStateCommit`, `GitEntry.MovedFrom`: what a commit's reader may not see; `GrepFound`: the process's answer) are used in the wiki, its store and package history alone, no interface elsewhere declares one of their methods, and the tests of main, the web and the tools name none of its functions, methods or types | Ask the wiki for what the reader sees; a new name that holds hidden changes goes on the list |
| `TestPagefilesImportsOnlyLeaves` (`go/layers_guard_test.go`) | Package pagefiles's files (`go/internal/pagefiles`, its tests too) import of Zonewiki only what its list `pagefilesImports` names, each with its reason (leaves: `atomicfile`, `mdtext`, `oplog`, `place`, `refusal`, `said`, `tasksyntax`), and nothing of `net/http`; its files but the tests are those `pagefilesPackage` lists | Who may reach a file, and what is asked of the wiki, stays in `go/internal/wiki`, which calls the pages' files after it has asked; a new file in package pagefiles is listed in `pagefilesPackage` only if it is files, paths or names |
| `TestSemanticImportsOnlyLeaves` (`go/layers_guard_test.go`) | The semantic index's files (`go/internal/semantic`, its tests too) import of Zonewiki only what its list `semanticImports` names, each with its reason (`encoder`, `tokenizer`, `mdtext`, `textsearch`, `render`), and of `net/http` only what `semanticHTTP` gives a file: `embed_model.go` a client for the model's files (no names of it but `semanticHTTPNames`), its test a server of them | Hand the index what it needs of the wiki in `semantic.Source` (a function the wiki sets, as `Files` or `MinScore`); a pure helper it needs goes in it or in a leaf package, which then gets its line and reason; serving or reading a request is the web layer's |
| `TestStoreImportsOnlyLeaves` (`go/layers_guard_test.go`) | The store's files (`go/internal/store`, its tests too) import of Zonewiki only what `storeImports` names, each with its reason (leaves: `atomicfile`, `commitwords`, `gitrepo`, `history`, `mdtext`, `oplog`, `pagefiles`, `people`, `place`, `refusal`, `said`, `settingsfile`, `tasksyntax`), and nothing of `net/http`; the wiki, which imports it, it can't (Go refuses), nor the tools or the web; its tests also what `storeTestImports` names, none that imports the store | What a commit or a change of the settings does above the store, the store tells through the hooks `store.New` takes; a pure helper it needs goes in it or in a leaf package |
| `TestAccessImportsOnlyThoseBelow` (`go/layers_guard_test.go`) | The access layer's files (`go/internal/access`, its tests too) import of Zonewiki only what `accessImports` names, each with its reason (the store and leaves), its tests also what `accessTestImports` names, none that imports access; nothing of `net/http`; the wiki, which imports it, it can't (Go refuses) | What a write does above access, the wiki does after asking it; a pure helper it needs goes in it or in a leaf package |
| `TestWikiImportsOnlyThoseBelow` (`go/layers_guard_test.go`) | The wiki's files (`go/internal/wiki`, its tests too) import of Zonewiki only what its list `wikiImports` names, each with its reason (the leaf packages, `store`, `render`, `semantic` and `zonefiles`), its external tests and `wikitest` also the wiki and `wikitest` (`wikiTestImports`), and nothing of `net/http`; package main, the tools and the web, which import it, it can't (Go refuses) | Hand the operation what it needs of a request (who asks, the form's values) and let it say what it did or why it refused; a pure helper it needs goes in it or in a leaf package, which then gets its line and reason |
| `TestMCPImportsOnlyThoseBelow` (`go/layers_guard_test.go`) | The tools' files (`go/internal/mcp`, their tests too) import of Zonewiki only what their list `mcpImports` names, each with its reason (the wiki, the leaf packages, `render`, `semantic`), their tests also `wikitest` (`mcpTestImports`), and nothing of `net/http`: never the web, whose door to them is /mcp | Hand the tool what it needs (who asks, its arguments) and let it answer with text; what is done with a tool's answer over HTTP is the web's; a pure helper the tools need goes in them, in the wiki or in a leaf package, which then gets its line and reason |
| `TestWebImportsOnlyThoseBelow` (`go/layers_guard_test.go`) | The web's files (`go/internal/web`, its tests too) import of Zonewiki only what its list `webImports` names, each with its reason (the tools, the wiki, the leaf packages, `render`), its tests also `wikitest`, `zonefiles` and, the external ones, the web (`webTestImports`) | What the start or a command does stays in package main; a pure helper the web needs goes in it, in the wiki or in a leaf package, which then gets its line and reason |
| `TestOnlyTheWebServesHTTP` (`go/layers_guard_test.go`) | No package below the web (`go/internal/*` but `web`, the leaf packages too, tests too) imports `net/http`, but the semantic index's model download, which its own guard holds; package main's files name of `net/http` only `mainHTTPNames` (the health command's client), so a handler, a route or a server there fails | A handler, a route or what serves goes in the web; an operation or a tool is handed what it needs of a request |
| `TestTheWikisLayersPointDown` (`go/wikilayers_guard_test.go`) | Every file of `go/internal/wiki` but its tests has a layer in `wikiLayerOf` (from the bottom `base`, `tasks`, `pages`, `search`, `news`, `spaces`, `start`: `wikiLayers`), and what a declaration uses of the package (a function, a method, a type, a variable, a constant, a field, which counts as its struct; `Wiki` and its own fields are `tasks`'s; the store and the access layer are packages `store` and `access`, below the wiki) is declared in its own layer or below, or is one of today's uses that point up in `wikiUpward` (`"tasks -> news: Watched"`), a list that only gets shorter; the files go build leaves out on Linux, which the guard can't read, are only those `wikiNotBuilt` names, of `go/internal/store` those `storeNotBuilt` names, of `go/internal/access` those `accessNotBuilt` names | A new file gets its layer in `wikiLayerOf`; a use that points up is cut, not listed: move what is used down or what uses it up, or hand it in from above (a parameter, a hook handed to `store.New` at start); an entry no longer used is taken out (`ZONE_GUARD_LIST=1 go test -run TestTheWikisLayersPointDown -v .` prints today's) |
| `TestTheWikisHelpersAreWikitests` (`go/twins_guard_test.go`) | Each helper of `go/internal/wiki/helpers_test.go` is a copy of its twin in `go/internal/wiki/wikitest`, token for token once `wiki.` is taken out and the helpers' names are mapped (`wikiHelperTwins`), and every twin listed is in both | Change a helper in both files the same way; a helper the internal tests alone use goes in their file, not in `helpers_test.go` |
| `TestExportedNamesSayWhatTheyAre` (`go/docs_guard_test.go`) | Every exported function, method, type, constant and variable of the wiki, the tools, the web, the renderer, the semantic index, the task syntax and logic, `mdtext`, `pagefiles`, `wikitest` and history (their tests aside) has a doc comment; left out by rule, not by a list: a method that fulfils an interface declared outside Zonewiki that its type implements (`Error`, `Write`, `Unwrap`, goldmark's `Kind` …; told by `go/types`), and a constant or variable in a group with a comment (`ZONE_GUARD_LIST=1` lists the methods left out) | Say above it, in the colon form (`// Name: …`), what it is or gives and why or when: what a reader can't get from the name and the types (the arguments' meaning, the empty or failing case, the lock, what not to use it for); for a method of an interface, say once on its type which interface it is |
| `TestSame` (`go/internal/taskmodel/task_test.go`) | `Task.Same` notices every field of a task | Give a new field a case there (and in `Same`) |
| `TestRetrievalHoldsItsFloor` (`go/eval_test.go`) | Keyword search on `tests/retrieval/` finds exactly what `floors.json` says, no less and no more | Fix the regression, or raise the floor in the same commit with a gain; never tune the sample wiki |
| `TestGolden` (`go/internal/web/golden_test.go`) | The Go text functions give `go/testdata/golden.json.gz`'s answers | After a deliberate change, update the file (Shared case files) |
| `tests/test_text_parity.py` | The browser's copies in `public/js/mdtext.js` give the same answers | Change the JavaScript along with the Go |
| `*_cases.json` runners (Shared case files) | The server's and the browser's task rules agree on one table | Change both sides, add the case to the table |
| `tests/test_image.py` | Base images and CI actions pinned by hash; the functions CodeQL is told are Zonewiki's checks exist (`.github/codeql/`); the model's revision and hashes are `go/internal/semantic/embed.go`'s; both images build with the same Go and fetch the modules with the root's `go.mod`; the build stage copies what `zonefiles.go` builds in, and the image no copy beside the binary; the image ships the licenses; a `v*` tag releases the four binaries `./run.sh binaries` builds; `THIRD_PARTY_LICENSES` names what is pinned; every `public/vendor/` library has a `LICENSE`; Mermaid's notices match the vendored bundle | Update the pin, hash or notice that drifted (Pins and vendored libraries in `docs/spec/security.md`; for Mermaid `python3 docs/licenses/mermaid_notices.py VERSION`) |
| `tests/test_env_example.py` | `.env.example` lists every setting the source, `run.sh` and the compose files read, and nothing else | Add the new variable to `.env.example`, or to `INTERNAL` if no user sets it (run, build, test or bench only) |
| `TestUsage` (`tests/test_routes.py`) | `zonewiki --help` names its commands, environment and flags (with two dashes); each command answers `--help` with exit 0 and without a wiki | Fix the usage text; a new command goes in the test's list |
| `tests/test_e2e_harness.py` | No browser test calls `locator.bounding_box()`: `box_of` in `conftest.py` is the one place | Measure with `box_of(locator)` (`moving=True` while something moves) |
| Browser harness (`tests/e2e/conftest.py`) | No request to another host, no uncaught JS error, no CSP violation | Load from `public/vendor/`, fix the error, move inline script into Zonewiki's script files |

`TestWhatIsTheirsIsAskedInOnePlace` is a regex over the lines of `go/*.go`, `go/internal/wiki/*.go`, `go/internal/mcp/*.go` and `go/internal/web/*.go`, so it catches only those written its way: `owner == user.Name` or `user.Name != owner` (a name ending in `owner`/`Owner`, `==` or `!=`), the same with the name made an owner (`t.Owner == taskmodel.UserOwner(user.Name)`), an owner's user compared with the name on the line that asks for it (`if u, ok := t.Owner.User(); ok && u == user.Name`), and `MemberOf(…)`/`GroupsOf(…)`, each with the asker named `user`, `rq.User`, `rq.Who()` or `userOf(r)`.
It misses an asker under another name (`u.Name`, `who.Name`), its name copied first (`name := user.Name`), an owner's user taken on one line and compared on the next, another way to compare (`slices.Contains(owners, user.Name)`, `strings.EqualFold`, a `switch`), another way into the settings (`s.Users[user.Name].Groups`, `GroupMembers`), a line broken in two, and the packages in `go/internal/`: a review still has to look.
`TestAskersAreMadeInFewPlaces` reads the source with `go/ast`, so it is not fooled by formatting.

The seven guards of the access code in `go/access_guard_test.go` (the eighth there, `TestAPageIsWrittenInOnePlace`, is about where a page is written) hold package main, the wiki, the tools, the web, place, people, the task syntax, the task logic, history and the pages' files (`go/*.go`, `go/internal/wiki/*.go`, `go/internal/mcp/*.go`, `go/internal/web/*.go`, `go/internal/place`, `go/internal/people`, `go/internal/tasksyntax`, `go/internal/tasklogic`, `go/internal/history`, `go/internal/pagefiles`: `heldFolders`) to what only one file of the access code, or only some of them, should say. A name a guard lists is looked up in package main, the wiki, the tools, the web, place and people (`held`), not in tasksyntax, tasklogic, history or pagefiles: a guard that names one of their functions adds it there first, or looks it up by itself as `TestAPageIsWrittenInOnePlace` does `pagefiles.WriteText`. `TestOnlyTheWikiTellsTaskNews` and `TestOnlyTheWikiReadsHiddenChanges` are the exceptions: it looks up the names of `tasklogicWikiOnly` (`NewsAllAs`, `NewsIn`, `NewsAllIn`, which tell a task's news to whoever their caller says the reader is, with no Private check) in package tasklogic and fails on a use outside the wiki and tasklogic, and on the names in the tests of package main, the tools and the web; the second looks up `historyWikiOnly` in package history.
The access code is `go/internal/access/place.go` with package place (`go/internal/place`), what a place is and where each place keeps what is its; `go/internal/access/membership.go`, who is in a place; `go/internal/access/access.go`, who sees and writes what;
and `go/internal/access/placewords.go`, how a place is said and shown (who sees it in words, its name, its mark, its folder's label), which tells the kinds of place apart as `go/internal/access/place.go` and `go/internal/access/membership.go` do.
Each guard names the files it leaves out: the two of a write `go/internal/access/access.go` alone (`accessFile`); the one of the kept folders `go/internal/access/place.go` with package place alone (`placeFile`; wherever `place.go` is left out, so is package place), and for the name of the folder of them all the three together (`accessFiles`); the one of who is in a group `go/internal/access/membership.go` alone (`membershipFile`), and for an asker's groups by their names the three together; the kind guard `go/internal/access/place.go`, `go/internal/access/membership.go` and `go/internal/access/placewords.go` (`kindFiles`); the guard of a connection's limits none, as they decide in one function of `go/internal/access/membership.go`, which its list names; and the last reads `go/internal/access/place.go` alone, which names no asker. So a write asked of the user in `go/internal/access/membership.go`, a kept folder built in `go/internal/access/access.go` or a group's members asked in `go/internal/access/placewords.go` fails as anywhere else.
Each has a list of today's exceptions, a function (`file.go function`) and how often it says it, each said why:
a use in a function that isn't listed fails, one more in a function that is fails,
and so does an entry whose uses are gone or fewer, so a list only gets shorter.
They read the source with `go/ast` and resolve its names with `go/types`, the other packages' too (`p.Kind` of a place, not the `Kind` of a refusal, nor the `Name` of another package's value), so neither formatting nor a variable of the same name fools them.
A member of `Place` or of the settings is told by what is selected, not by the type it is asked of: `p.Kind` counts through a struct that embeds a place (`DocPlace`), a pointer or another name of the type.
A function is named `file.go function` (a file of the wiki by its path from `go/`: `internal/access/access.go CanSee`), also one that is a method of `Wiki` (a function that is handed its wiki: an entry stays what it was when one becomes the other), a method of another type `file.go type.method`, what a variable, constant or type at the top of a file holds by that name; a file's `init` functions are one entry, and so are its variables called `_`.

What they don't watch: a function that asks the access code is itself a door.
New code that decides who sees or changes something by calling one (`IsQuicknote`, `IsPrivateHome`, `IsGroupHome`, `mayUndoUpload`, `UploadOf`, `mayDiscuss` …), or from a value such a function worked out, names nothing that is counted and passes.
So a list, and such a function, is also where a review looks: it answers for what it was written for, not for a new question.

Out of their reach too: the packages in `go/internal/` (the task store is told where an owner's files are, `OwnerFolder`, and asks an owner itself, `Owner.Shared`), the templates and the browser's code,
a place's folder or a path taken apart as text, or asked which folder of them all it is in to tell a group's from a user's (`NotYours`, `NotYoursFolder`: `InSpaceFolder`), an owner read as a place's kind (`Owner.Group`, `Owner.Personal`, `Task.Private`, `ListInfo.Group`),
a place asked through an interface, made by a literal of a type parameter whose constraint has its fields, from a variable of an unnamed struct of its fields filled field by field, or written through package `unsafe`,
and the settings read past the functions they name (`IsViewer`, `Asker.ReadOnly`, a user's `Groups`).
Of a connection's limits: `Asker.Spaces` read by itself (it says nothing without `OnlySpaces`), a field `NoPrivate` or `OnlySpaces` of one of the package's own types (a grant's `Less`, which is what a connection was given, kept and shown as data), and code that decides by a function that asks `Member` (`HasPrivate`, `LacksPrivate`, `SpacesFor`).
The membership guard tells its two questions apart by the function's name alone: `SpacesFor` asked to decide what an asker sees, instead of to show a name, passes in a listed function at the same count.
Nor a place made up for `Writes` or `MayWriteTasksAt` that is handed on in a variable (`p := Everyone()`), and the store's hook called by its field (`TaskFiles.MayWrite`).

`TestAnOwnerIsAskedNotSpelled` reads the package and the packages of `go/internal/` it imports, type-checked together (`readTypedSource`: a type of one is known in the others), with every other package type-checked from its source (`go/importer`'s `"source"`: the standard library, the modules `go.mod` requires), and the files taken as `go build` takes them (build constraints, cgo, `GOEXPERIMENT`); any type error fails it, since a name left unresolved would let anything pass.
So it tells an owner by its type, however it is named or reached (`t.Owner`, a store's argument, a map's key, what a function of the standard library hands back or makes an owner: `slices.Contains(owners, "alice")`, `cmp.Or(o, "alice")`, `slices.Clone(owners)[0] == ""`).
It doesn't see an owner formatted or written through an interface (`fmt`'s verbs, an error's text, JSON, a template), which is how one is shown, not read;
an owner's text used other than by comparison, `len` or package `strings` (`o.String()+"x" == "x"`, `slices.Contains` of a `[]string`, a regular expression matched on it), or kept in a variable and compared later;
text put together other than by `+` and handed to a constructor (`fmt.Sprint`, `strings.Join`, a variable);
an owner converted inside a generic function over `~string`;
an owner's user compared with an asker's name (`u, ok := o.User(); ok && u == user.Name`), which is `TestWhatIsTheirsIsAskedInOnePlace`'s question (it catches that line, and misses the comparison on a line of its own);
a file `go build` leaves out here (another system's, `go/internal/store/ctime_other.go`);
and the tests, which write owners as constants.
Of a kept folder's name: the bare word `spaces`, `private` or `groups` is counted where a path is put together from it (handed to `path.Join`, `filepath.Join` or `fmt.Sprint`, `Sprintf` or `Sprintln`, or added with `+`), not wherever it stands, since it is also a form's field, a key of the settings file and of JSON, and a module's name.
So it is missed in a constant or variable of the code's own,
in a join called through a function value (`j := filepath.Join; j("spaces", u)`),
and put into a path another way (`strings.Join`, a `strings.Builder`, a `[]string`).
The folder in the middle of a string, which doesn't start with it, is missed too (`root + "/spaces/" + u`, `"in spaces/%s"`, a regular expression), and so is a route's pattern or URL (`"GET /groups/{group}"`, `"/groups/" + g`): the routes are spelled where they are registered, not asked of `go/internal/access/place.go`.
Every use of `SpacesFolder()` is listed instead of guessed at: whatever joins a name to it (`+ "/" + g`, a `fmt.Sprintf`, `strings.Join`, a variable, a nested `Join`, the function handed on as a value) is a use the list doesn't have.
What it can't tell is a listed use changed, at the same count, from naming the folder to joining a name to it.
A review still has to look.

What the lists cost: the kept-folder guard counts a message's text too, when it names a folder, and a listed function that is split or renamed moves its entry.
So a number changes with the code now and then, after a look at whether an access decision moved with it.

### The access code, file by file

Read this before changing `go/internal/access/place.go`, `go/internal/access/membership.go`, `go/internal/access/access.go` or `go/internal/access/placewords.go`, or adding code that asks who sees or writes something (One permission model in `AGENTS.md` is the short form).

**One permission model** (the access code: `go/internal/access/place.go` for what a place is and where it is kept, `go/internal/access/membership.go` for who is in one, `go/internal/access/access.go` for who may see and change what, and `go/internal/access/placewords.go` for how a place is said and shown; The permission model in `docs/spec/security.md`):
every route and tool that shows, lists or changes a page, task or list asks it (`CanSee`, `CanWrite`, `CanSeePath`, `CanSeeTask`, `CanSeeList`, `CanWriteList`; of a place `Sees`, `SeesTasksAt`, `Writes`, `MayWriteTasksAt`), denies by default, and holds for `Visitor` too: never test `user != ""`.
A page's or list's place (the main space's, everything outside `spaces/`, whose list is `.zone/spaces/main` with users; the wiki's guide; a user's `spaces/~/<user>/`, a made space's `spaces/<name>/`, a group's folder among them; with users `private/` and `groups/` at the top are no one's) is who sees it (`PlaceOf`, `OwnerPlace`): nothing outside `spaces/` is everyone's by its place alone, so no door skips asking it; code that asks "is this private" says which it means (`Place.Shared`, `Own`, `Within`).
Who is in a place is one question, `Member` in `go/internal/access/membership.go`, answered from the place's member list (`Members`: everyone's and a user's worked out from the place, a made space's, `spaces/<name>/`, its file `.zone/spaces/<name>`, read in `go/internal/access/spacefile.go` into lookups the settings carry; none, or one that can't be read: no one's), as what (a member, an owner), where what a connection was given less is applied and nowhere else: `Sees`, `own` and `theirs` ask it, and so do the places an asker is in (`SpacePlaces`, `HasPrivate`, `LacksPrivate`; `SpacesFor` for a name that is shown, and for the owners whose task files the store reads, `TaskSpaces` and `TaskPrivateSpaces`) and a place's people (`PlaceSeers`, `losers`, `ListMembers`).
Who is in a group is the settings' fact about people (`MemberOf`, `GroupMembers`), asked by a name where the question is about people (the Groups page, a group in words), never to decide which page, task or list an asker sees (the Groups page shows its own parts by it, to the person signed in by a session, which no connection's token reaches); `Within` compares two places' member lists and goes by how groups are made (`groupIn`).
In the server's Go code a place's kind and name are read only in `go/internal/access/place.go`, `go/internal/place`, `go/internal/access/membership.go` and `go/internal/access/placewords.go`: elsewhere, in `go/internal/access/access.go` too, code asks the place what it wants to know (`Place.Personal`, `Place.ForMembers`, `Place.Home`, `Place.Uploads`, `EveryReaderAsk` …) or says it in words or marks with a function of `go/internal/access/placewords.go` (`PlaceWho`, `PlaceMark`, `FolderLabel`, `MarkedAs` for the templates …), and a place comes from `PlaceOf`, `PlaceAt`, `OwnerPlace`, `PlaceOfTask` or `Everyone()`, never from a `Place{…}` written out with its fields or a conversion. What still tells kinds apart without a place (a path's first folder, a task's owner by its methods, a link's `?from=`) is outside this rule.
A place nobody named (`Place{}`, an unset variable or field) is no one's; the shared place is written `Everyone()`, never left to the zero value.
A new route or tool gets its probes in `tests/test_places.py` (asked of a user's place and, where it has to do with pages or files, of a group's folder; and by `tests/test_narrowed.py`), which fails until it has them.
Where a place is kept is `go/internal/access/place.go`'s and package place's to say: in the server's Go code no place's folder is put together elsewhere, and a path into one starts from the folder `go/internal/access/place.go` gives (the templates' texts and the browser's code spell the names themselves). Code asks for a place's folder (`Place.Folder()`, `PrivateFolder`, `UserFolder(name)`, `SpaceFolder(name)`, `OwnerFolder`), whether a path is in a user's or a group's folder (`InUserFolder`, `InSpaceFolder`), and the name of the folder of them all where it lists that folder whole or names it in a message (`SpacesFolder()`); a pattern that spells such a path is defined in `go/internal/access/place.go`.
The routes are spelled where they are registered (`/private`, `/groups/{group}`, the uploads' `/spaces/{space}/_assets/{file}`), not asked of `go/internal/access/place.go`; in Go a link to one is built by one function (`GroupHomeURL`, `UploadURL`), and the templates spell the route.
What only one of these files says is counted outside it, in the other three too: a write asked of the user alone (`ChangesNothing`, `MayWriteTasks`: `go/internal/access/access.go`'s), a folder built from `SpacesDir` (or `private`/`groups`, which are no one's: `go/internal/access/place.go`'s; an empty list), who is in a group by the settings (`MemberOf`, `GroupsOf`, `groupIn`, `GroupMembers`: `go/internal/access/membership.go`'s). Counted outside the three together, in `go/internal/access/placewords.go` too: every use of `SpacesFolder()`, and an asker's groups by name (`SpacesFor`, `InSpace`). A connection's limits (`HasPrivate`, `HasSpace`, `NoPrivate`, `OnlySpaces`, `Narrowed`, `WithSpaces`) are counted in every file, `go/internal/access/membership.go` too. Counted outside `go/internal/access/place.go`, `go/internal/access/membership.go` and `go/internal/access/placewords.go`, so in `go/internal/access/access.go` too: a place's kind or whose it is (`OfSpace`, `p.Kind`, `p.Group()`) and a place made with its fields (an empty list), and every use of what says whose a place is under a name of its own (`Place.Author`, `ListsOwner`, `IndexName`, `MarkedAs`, `PlaceName`, `NewFrom`). And nothing in `go/internal/access/place.go` takes an asker: what a place is doesn't depend on who asks.
Guards: the seven of the access code in `go/access_guard_test.go` (beside `TestAPageIsWrittenInOnePlace`), each with a list of today's exceptions that only gets shorter: new code asks the page, the list or the place instead.
They count names: new code that decides by calling a function on a list passes them, and only the review catches it (Guards, above).

### What a wiki keeps, and who reaches it

Read this before adding a function that reaches the wiki, or a variable at the top of a file (No new state of the process in `AGENTS.md` is the short form; `TestTheProcessKeepsNoNewState` holds it).

What a wiki keeps is a field of `Wiki` (`go/internal/wiki/wiki.go`), and a function that reaches it is a method of `*Wiki`, its receiver called `wk` (`wk.CanSee(…)`, `wk.Cfg.Data`); a method of another type takes `wk *Wiki` first, and a value that something else calls by name (a template, the markdown library, JSON) keeps its wiki in a field.
In the web (`go/internal/web`) the same holds one package up: a function that reaches the wiki is a method of `*Server` (`go/internal/web/server.go`), its receiver called `sv`, asking the wiki as `sv.wk` (`sv.wk.CanSee(…)`, `sv.pageViewOf(…)`), and a method of another type there that calls one takes `sv *Server` first; an operation has no server, so it can't call a handler. A test that calls one makes a server with `web(wk)` in the web, `web.New(wk)` elsewhere.
In the tools (`go/internal/mcp`) it holds the same way: a function that reaches the wiki is a method of `*Tools` (`go/internal/mcp/mcp.go`), its receiver called `tl`, asking the wiki as `tl.wk` (`tl.wk.CanSee(…)`, `tl.readPage(…)`); an operation has no tools, so it can't call a tool. The web reaches them as `sv.tools()` (`mcp.For`), a test with `toolsFor(wk)` in the tools, `mcp.For(wk)` elsewhere.
In package main (flags, start-up, commands) a function that reaches the wiki takes `wk *wiki.Wiki` first (`userMain(wk, …)`): package main has no type of its own.
The server's code has no variable that holds a wiki: `main` makes the one it serves, and a Go test holds one of its own in a local `wk`, from `wikitest.New` (the tests of package main, the tools and the web, and the wiki's external ones) or `testWiki` (the wiki's internal tests, a copy in `go/internal/wiki/helpers_test.go`; both make it with `wiki.NewWikiIn`), and hands it to its helpers; no variable of the tests holds one either.

### The refusal catalog

Read this before writing a refusal, a question asked first or a message an operation returns (What an operation refuses with is a catalog in `AGENTS.md` is the short form; `TestMessagesAreTheCatalogs` holds it).

**What an operation refuses with is a catalog** (the comments of `go/internal/wiki/messages.go` and `go/internal/refusal/refusal.go`): a refusal is `refusal.Refuse(key, values…)`, `refusal.RefuseAs(kind, key, values…)` or `refusal.RefuseSaid(kind, said)`, and a question asked first `&AskError{key.With(…)}`.
The text is a `message` constant in its area's `go/internal/wiki/messages_*.go`, under the operation it belongs to; one that more than one area uses is in `go/internal/wiki/messages.go`, named without an area's noun.
The values are names and numbers as they are at the call, or a `said` for words; a helper that says why something can't be done (`ReadOnlyWhy`), or a part of a sentence (`PlaceWho`), returns a `said` (`msgNoPage.With(slug)`).
No sentence is put together in an operation, and one text is one key.
Not in the catalog: a tool's own errors (`ToolErr`), the commands' output, commit messages, the templates.
Guard: `TestMessagesAreTheCatalogs` (`go/messages_guard_test.go`).

### The packages' layers

Read this before adding an import between Zonewiki's packages or a file to one (The Go code is packages whose imports point down in `AGENTS.md` is the short form; `go/layers_guard_test.go` holds it).

**The Go code is packages whose imports point down** (from the bottom: the leaf packages, `go/internal/render`, `go/internal/semantic`, `go/internal/wiki`, `go/internal/mcp`, `go/internal/web`, package main in `go/`; `go/layers_guard_test.go`): each imports of Zonewiki only what its guard's list names, each with why; a new file goes in the package of what it holds, and package main keeps the flags, the start and the commands.
The renderer and the index know no wiki (what a render needs of one comes in `render.Env`, set by `Server.markdown`; what the index needs, in a `semantic.Source`, set by `Wiki.SemanticSource`); the wiki is the operations, which the packages above name as `wiki.X`; the tools never import the web. Only the web serves HTTP: below it nothing names `net/http` but the index's client that downloads its model, and package main names of it only the health command's client.
Inside `go/internal/wiki` the files are layers too (`go/wikilayers_guard_test.go`: `base`, `access`, `tasks`, `pages`, `search`, `news`, `spaces`, `start`), and a declaration uses only what its own layer or one below declares; the package is one tangle today, so the uses that point up are listed, and the list only gets shorter.
Guards: `TestRenderImportsOnlyLeaves`; `TestPlaceImportsOnlyLeaves`; `TestPeopleImportsOnlyLeaves`; `TestRefusalImportsOnlyLeaves`; `TestTasksyntaxImportsOnlyLeaves`; `TestTasklogicImportsOnlyLeaves`; `TestHistoryImportsOnlyLeaves`; `TestStoreImportsOnlyLeaves`; `TestAccessImportsOnlyThoseBelow`; `TestPagefilesImportsOnlyLeaves`; `TestSemanticImportsOnlyLeaves`; `TestWikiImportsOnlyThoseBelow`; `TestMCPImportsOnlyThoseBelow`; `TestWebImportsOnlyThoseBelow`; `TestOnlyTheWebServesHTTP`; `TestTheWikisLayersPointDown`.

## Where tests live

Kinds: **Go** (`go test`, inside the server), **API** (pytest over HTTP against the real server), **browser** (Playwright), **Node** (pytest running browser code under Node).
Prefer an API test when the behaviour shows through a route, a Go test when it doesn't.

### Go

Package main's tests are `go/*_test.go`: the commands', the start's and the guards'; the wiki's, the tools' and the web's are in `go/internal/wiki/`, `go/internal/mcp/` and `go/internal/web/`, each test in the lowest package whose code it reaches.
A test of a package that names only what the package exports is an external test (`package wiki_test`: a file `x_test.go`, or `x_ext_test.go` beside the internal half `x_test.go`); one that names what is the package's alone, or a helper of its internal tests (the tools' `toolsFor`, the web's `web`), is an internal test (`package wiki`).
A test's wiki and the helpers the tests of every package share are in `go/internal/wiki/wikitest` (`wikitest.New`, made by `wiki.NewWikiIn`), which the tests of package main, the tools and the web and the wiki's external tests import; the internal tests can't (it imports the wiki), so `go/internal/wiki/helpers_test.go` holds copies of the helpers they call, which `TestTheWikisHelpersAreWikitests` holds to their twins. The access layer's tests make an access layer alone with `testAccess` (`go/internal/access/helpers_test.go`), its store made by `store.NewIn` as `wiki.NewWikiIn` and the store's `testStore` make theirs, and keep copies of the wiki's helpers they call.

| Module | Spec | Covers |
|--------|------|--------|
| `go/internal/web/access_test.go`, `go/internal/mcp/access_test.go`, `go/internal/wiki/access_test.go`, `go/internal/access/access_test.go` | users.md, mcp.md | The permission rules: `CanSee`, `CanSeePath`, `HiddenPage` with sharing mode, `StrayPrivate`, group folders and the folders that are no one's, a `~` only in a user's folder and what has one elsewhere (`StrayMarks`), the uploads' route of a user's and a group's folder, narrowed and read-only askers |
| `go/internal/wiki/heldwrites_test.go` | security.md, users.md | A write under a change that waits for a request held open: refused at once (a page, a task, a task's files, an upload, the guide, the admin's gates) when a member is lowered, taken off, the space ended or its file broken, a viewer, a user removed, users given up for a password, an owner lowered (no list managed, no task or comment of another's deleted), an ended space managed by no one, the refusal in the words of the change (to a member taken off, that they read it alone), a wiki given users (another's task or comment deleted under the users at once), while what they read waits; a raise waits; asked once where no change waits |
| `go/internal/wiki/history_layout_test.go`, `history_layout_internal_test.go`, `go/internal/web/history_layout_test.go`, `go/internal/mcp/history_layout_test.go` | users.md, security.md | The history from before `spaces/` (`wikitest.OldLayout`: a history in `private/` and `groups/`, then the folders moved): every asker (members, a viewer, an admin in neither, a visitor, connections given less each way) reads through every door that reads the past (`PageLog`, `SeesPast`, Changes, a commit's message, `/history`, `/revision`, `/diff`, Deleted Pages, the MCP tool `history`) what the same asker read before the move, by a table of the answers Zonewiki gave before; `HistoryPlaceOf` against `PlaceOf`; what lies there now no one's (view, write, grep, search, the uncommitted list); restore and undo refused there; another's rename, folder move, note appended, tag or list renamed leaving the pages there unwritten and uncommitted; a group's or a sign-up's name taken by an old folder's history or a folder lying there, the spellings the history reads being those the name checks find; Changes in sharing mode reading no tag of a file lying there |
| `go/internal/wiki/uploadstore_test.go` | users.md | An upload cut off while written (a body that fails) leaves no file for a new name and the old bytes whole for one it replaces, no temp file beside; a temp file in an uploads folder is no upload's name, not offered for commit, taken away at a start |
| `go/internal/wiki/guidepulls_test.go`, `go/internal/access/guidepulls_test.go` | users.md, security.md | What the wiki's guide pulls in: read nearest first, so taking a file or a line away never makes it pull in more (tried on many guides); a line pulls in only a page it names plainly (`PullTarget`); an admin outside the main space can't make it pull in the main space's diary by any door that writes pages (a save, a replace, an edit, the editor's draft and save, Set aside, a rename and a folder's move with and without their checks, a note moved or appended, a tag's rename, a delete), and a refused write writes nothing |
| `go/internal/access/membership_test.go`, `go/internal/wiki/membership_test.go` | security.md | Who is in a place (`Member`): its answer for every kind of place and every kind of asker (the roles, a disabled user, a visitor, no user, connections given less each way), with users and without; that `Sees`, `Own`, `Theirs`, `InSpace`, `SpacePlaces`, `SpacesFor`, `HasPrivate`, `LacksPrivate`, `CanSeeList`, `CanSeeTask`, the task store's owners, `PlaceSeers`, `Losers` and `ListMembers` agree with it; `Within` by how groups are made; a task's files |
| `go/internal/wiki/peopleonce_test.go` | security.md | Who is in what as worked out once per settings (`settingsPeople`) against the same worked out anew on every call (naive functions kept there for it), over generated settings (roles, disabled and waiting users, groups of groups, a narrowed main space, spaces naming users, groups, a group there is none of, everyone and admins, a file that can't be read, an ended space): who sees, writes, finds and owns every place, its people, who loses what moves, a group's list's members, a group's people, Tell…'s people, the Spaces page's rows; and right after each kind of change (a member added and removed, a group's people, a user disabled, enabled, renamed, removed, a role, a space made and ended, a reload, a space's file edited by hand), with others reading (run under `-race`), the next answer from the new data; a refused reload keeps the answers; a copy of the settings works out its own |
| `go/internal/wiki/placewords_test.go`, `go/internal/access/placewords_test.go`, `go/internal/access/placewords_ext_test.go` | security.md | What a place answers, of every kind (everyone's, a user's own and another's, a group's the asker is in and isn't, a task's files, no one's, `Place{}`), with users and without: the questions `Place` answers for code outside the access code (`Personal`, `ForMembers`, `Author`, `ListsOwner`, `home`, `uploads`, `IndexName`), every function of `go/internal/access/placewords.go`, `PlaceAt`, and which tasks a page names every reader of its place sees (`tasksEveryReaderSees`) |
| `go/access_guard_test.go` | security.md | Guards (above): what only the access code says, counted where the rest of package main, the wiki, the tools and the web says it |
| `go/asker_test.go`, `go/internal/wiki/asker_test.go` | security.md | Guards (above); `TestAnAskerIsWrittenAsItsName` |
| `go/owner_guard_test.go` | tasks.md | Guards (above): a task's or list's owner treated as text, counted outside `go/internal/taskmodel/owner.go` in the package and in `go/internal/`, the source type-checked with the standard library |
| `go/placefolders_test.go` | users.md | Guards (above): `go/internal/access/placefolders.go`, `spacefolders.go` name nothing `go/internal/access/groups.go` or `groupops.go` declares |
| `go/structure_guard_test.go` | testing.md | Guards (above): the state the process keeps, the functions over 100 lines and those more complex than 15, each held to a list that only gets shorter |
| `go/layers_guard_test.go` | testing.md | Guards (above): what each package below package main imports of Zonewiki (the renderer, place, people, refusal, the task syntax, the pages' files, the semantic index, the wiki, the tools, the web), and that only the web serves HTTP |
| `go/wikilayers_guard_test.go` | testing.md | Guards (above): the layers inside `go/internal/wiki`, each file's, and the uses that point up, held to a list that only gets shorter |
| `go/assignee_test.go`, `go/internal/people/users_test.go` | tasks.md, users.md | `Assignable`, the reserved names in `zonewiki user add` and an invite, the open tasks `user disable`/`remove` count |
| `go/internal/web/bench_test.go`, `go/internal/wiki/bench_test.go` | deployment.md | Benchmarks behind How big a wiki can be (Suites and runs) |
| `go/configfile_test.go`, `go/internal/web/configfile_test.go`, `go/internal/wiki/configfile_test.go`, `go/internal/people/configfile_test.go` | users.md | The settings file: parser errors, keys and checks, reload, line edits, 0600 write, `zonewiki user`/`group`/`config` on a temp wiki, roles and links |
| `go/internal/semantic/embed_test.go` | search.md | The semantic index, over a folder of pages through a stand-in for what the wiki hands it: chunking (at the headings the parser finds), its cache, failure fallback, the worker, the floors |
| `go/internal/web/semantic_test.go`, `go/internal/wiki/semantic_test.go`, `go/internal/wiki/semantic_ext_test.go` | search.md | What the wiki hands the semantic index (a page's text as embedded, the floor as the settings reload), `ZONE_SEMANTIC_SEARCH`, rank fusion |
| `go/eval_test.go`, `go/internal/wiki/eval_test.go` | search.md | `zonewiki eval`, its report and `--new`; the retrieval floor (`TestEvalFloors`, `TestEvalCommandHoldsAFloor`, `TestRetrievalHoldsItsFloor`) |
| `go/internal/web/files_test.go`, `go/files_test.go`, `go/internal/wiki/files_test.go` | deployment.md | The binary's own files: all of `public/` in it, served as the folder serves it (type, `Last-Modified`, gzip, 404s, no way out), a folder winning, the built-in docs for Help and `zone_help`, `public/` found only with `zonewiki.js`, `zonewiki licenses` |
| `go/internal/web/gitstore_test.go`, `go/internal/store/gitstore_test.go`, `go/internal/wiki/gitstore_test.go` | rendering.md, users.md | Git helpers: commits, log, diffs, hung git, `TestLastChangedAsksGitOnce`, packing's schedule, drafts committed, `TestMissingUsers` |
| `go/internal/web/golden_test.go` | rendering.md | The text functions against `golden.json.gz` |
| `go/internal/wiki/importop_test.go`, `go/internal/wiki/imports_test.go` | editor.md, security.md | A markdown import's write (`ImportOp`: one commit, undone whole, refused whole), its options (the folder, a guide's name refused, files' names); the waiting imports swept after their hour and cleared at a start |
| `go/internal/wiki/lastchange_test.go` | search.md | Who changed a page last: a user, an assistant, a terminal, a visitor, a file changed since; the scan read only as far as needed, git asked again only when the repository moved, a reset |
| `go/internal/store/mail_test.go`, `go/internal/wiki/mail_test.go`, `go/internal/people/rules_test.go` | users.md, deployment.md | The SMTP client, mail settings, `ValidEmail`, sign-up keys, `pending` |
| `go/internal/mcp/mcp_test.go`, `go/internal/web/mcp_test.go`, `go/internal/wiki/mcp_test.go` | mcp.md | The protocol (versions, notifications, errors), tool definitions, cut answers, grep's timeouts, replace templates, a section's lines as the parser finds headings |
| `go/internal/web/mdtext_test.go`, `go/internal/wiki/mdtext_test.go`, `go/internal/web/text_test.go`, `go/internal/wiki/text_test.go` | rendering.md | Wikilinks, code masked, task lines, checkbox numbering, frontmatter and tags, section links |
| `go/internal/wiki/merge_test.go` | editor.md | `MergeText` and the bases kept |
| `go/internal/web/oauth_test.go` | security.md, mcp.md | OAuth's signed client ids, redirect URIs, PKCE, codes; what Allow's and Change…'s choices give a connection (`chooseReach`) and which change gives it more (`Less.Beyond`) |
| `go/internal/wiki/pages_test.go`, `go/internal/wiki/pages_ext_test.go` | editor.md, tasks.md | Links re-pointed on a rename, folder moves, tags and lists renamed in text, `IterPages` |
| `go/internal/web/render_test.go` | rendering.md, security.md | The renderer as the wiki hands it what it needs (`Server.markdown`, `renderMd`): images on other sites by the external-content setting, a reload seen by the next render, a page's boxes those it renders |
| `go/internal/web/retrieval_test.go`, `go/internal/wiki/retrieval_test.go` | search.md | Search's index: chunks, the cache by place (`TestIndexCacheStaysAsIfBuiltAfresh`), the index file at start, a group's pages and tasks in members' views alone, an edit in a group as a change to its index, a group's index files, the shared index chosen by its place (`TestTheSharedIndexIsChosenByItsPlace`), which places' indexes each kind of asker reads (`TestEveryAskerReadsTheIndexesOfTheirPlaces`), a wiki without shared docs, a visitor's search over what they are shown alone, a page that gets or loses its task reference and index files from before the tasks had their own (`TestAVisitorsSearchReadsNothingOfATask`), a page saved between a search's listing and its reading (`TestAPageSavedDuringASearchGivesAVisitorNoTask`), a page's sections made anew with its doc when a task it refers to changes (`TestAPagesSectionsFollowItsTasks`) |
| `go/internal/web/security_test.go`, `go/internal/wiki/security_test.go`, `go/internal/people/rules_test.go` | security.md | Throttles, client key, host names, the session key, signing out, the session's user |
| `go/server_test.go`, `go/internal/web/server_test.go`, `go/internal/web/server_ext_test.go`, `go/internal/wiki/server_test.go` | deployment.md | Healthcheck address, Unix and handed sockets, idle exit |
| `go/internal/web/stalls_test.go` | security.md | `noStalls`: a stalled body or response fails, a slow one doesn't |
| `go/internal/store/storage_test.go`, `go/internal/store/storage_ext_test.go`, `go/internal/people/rules_test.go`, `go/internal/people/configfile_test.go` | security.md, users.md | Sizes, the size settings, what counts toward `storage-max`, `CheckRoom` |
| `go/internal/web/tasklists_test.go`, `go/internal/wiki/tasklists_test.go`, `go/internal/wiki/tasklists_ext_test.go` | tasks.md | Lists as places, the Inbox, a start's #general, My tasks, pins, the case files, the search's task records, archives read at start |
| `go/internal/web/tasklogic_test.go`, `go/internal/wiki/tasklogic_test.go` | tasks.md, users.md | Per-user task files, `CanSeeTask`, a shared task staying shared, the news' cases |
| `go/internal/web/tasksettings_test.go`, `go/internal/wiki/tasksettings_test.go` | tasks.md | An embed's parameters set by the settings dialog |
| `go/internal/web/users_test.go`, `go/internal/access/users_test.go`, `go/internal/people/users_test.go` | users.md | The hash format, `Authenticate` |
| `go/internal/web/views_test.go` | routes.md | A page view and a search walk the wiki once |
| `go/internal/store/wikiformat_test.go`, `go/internal/wiki/wikiformat_test.go` | deployment.md, tasks.md | `.zone-format`: what it may say, a newer format refused, written once into a new wiki, which a start takes nothing over in |
| `go/internal/atomicfile/atomicfile_unix_test.go` | tasks.md, deployment.md | The atomic write: a new file's mode, an old one's kept, a link written through; a file's cut-off writes' temp files taken away (`DropTemps`); the default write syncs nothing, the durable one its temp file before the rename and its folder after |
| `go/internal/wiki/selectivesync_test.go` | deployment.md | Which writes are synced: a space's file (its members set, an entry taken out, the move's first lists), a list registry, `.zone-format`, `unsaved-files.json`, the move's journal and `task-files-mixed.json` durably, a page and a task of one owner without a sync; the move syncs the disk before its journal goes; an empty watch file is written over, a broken one isn't |
| `go/internal/gitrepo/gitrepo_test.go` | rendering.md | Git's time limit and context, its output streamed and stopped early, no pack inside a commit, Pack, Prune, Join, Drop, when to join |
| `go/internal/jsonobj/jsonobj_test.go` | mcp.md, tasks.md | JSON objects read a member at a time |
| `go/internal/mdimport/convert_test.go` | editor.md | Importing pages: slugs, titles, links found and rewritten, files, Obsidian's syntax, the report and index page; the sample vault and plain folder in `testdata/` against their `.golden` files (`-update` writes them) |
| `go/internal/mdtext/mdtext_test.go`, `text_test.go`, `sections_test.go` | rendering.md, editor.md | Frontmatter, lines, slugs, titles, wikilinks' parts, a section's splice |
| `go/internal/render/markdown_test.go` | rendering.md | The renderer: checkboxes, callouts, heading ids, images, links, raw HTML defused, concurrent renders |
| `go/internal/render/math_test.go` | rendering.md | The math parser and the source side agreeing with it |
| `go/internal/render/sections_test.go` | editor.md | Sections as the parser finds them: ✎s, `FindSection`, splices, CRLF |
| `go/internal/render/elementids_test.go`, `checkboxes_test.go` | rendering.md, editor.md | Zonewiki's own element ids, found in the templates and the browser's code, which no heading takes; a task's notes' boxes |
| `go/internal/settingsfile/settingsfile_test.go` | users.md | The settings file parsed, edited keeping comments, written owner-only, group sections |
| `go/internal/taskfiles/concurrent_test.go` | tasks.md | `TestReadersBesideWriters`, the store under the race detector |
| `go/internal/taskfiles/lists_test.go` | tasks.md | The registry file: format, no version, lenient reads, owners, who may write |
| `go/internal/taskfiles/members_test.go` | tasks.md | A group's tasks in the store: in its folder, read by its members only, others' writes refused |
| `go/internal/taskfiles/readers_test.go` | security.md | A write that would change a file of a space its writer only reads (an edit, a comment, an assignment, a reorder, a reopen, moves into and out of it, a registry) refused while it is planned, no file begun; one beside it goes through, that space's files left as they are where it would only refile them; no `MayWrite`, or one that fails, refuses |
| `go/internal/taskfiles/taskfiles_test.go` | tasks.md | Task files on disk: filing by owner, list and month, commits, corrupt files, parsed-once reads, `TestHolds` |
| `go/internal/taskmodel/task_test.go` | tasks.md | A task read leniently and written in key order, assignees, `TestSame`, `TestKnownKeysWrittenOnce` |
| `go/internal/taskmodel/owner_test.go` | tasks.md | An owner: each constructor, read back from its text and written again for every form (odd ones too: `"@"`, `"@@x"`, `" alice"`, `ſ`), each method's answer for every form, the same answers as the owner's text gave, and owners' order, comparison and JSON as their text's |
| `go/internal/textsearch/search_test.go` | search.md | BM25, stemming, fuzzy, query syntax, excerpts, an index's views and layers |
| `go/internal/textsearch/difflib_test.go`, `indexfile_test.go` | search.md | Typo matching's bounds; the mapped index file, bad files, `MergeIndex` |
| `go/internal/tokenizer/tokenizer_test.go` | search.md | The embedding model's tokenizer |
| `go/internal/encoder/*_test.go`, `go/internal/semantic/embed_model_test.go` | search.md | The model's download, and the embedding model run in Go: the kernels against plain loops, `exp` and GELU, a batch against each text alone, the whole network on a small made-up model against a plain reference, float16 and its widening, the safetensors file read where it is (also cut short or pointing outside itself), the weights outside Go's heap and a pass's memory reused; with the model's files, its vectors against onnxruntime's |
| `go/internal/wikiarchive/wikiarchive_test.go` | deployment.md, security.md | A wiki's archive: written and read back, what a reader refuses (names that lead out, links, devices, a file twice, no repository), what it passes by, the size |
| `go/internal/wikiarchive/unpack_test.go` | deployment.md, security.md | The unpacking a tar and a zip share: a table of hostile archives, each refused from both sources (names, links, devices, a file twice, a file and a folder of one name, the byte budget, the entries, a zip's understated size and non-UTF-8 name); a zip's keep; the size kept past the settings file |

### API (`tests/`)

| Module | Spec | Covers |
|--------|------|--------|
| `tests/test_admin.py` | users.md | The admin page's Users tab, groups of groups, invite and reset links |
| `tests/test_assistant.py` | mcp.md, security.md | Connect an assistant (`/assistant`): a token with the password, revoking |
| `tests/test_changes.py` | rendering.md, search.md | Changes (`/changes`): filters, which assistant, `source`, what it offers to undo; who changed a page last in search results |
| `tests/test_config.py` | users.md | The settings file through the server: reloads, a broken file, kept out of git |
| `tests/test_env_example.py` | deployment.md | Guard (above) |
| `tests/test_e2e_harness.py` | testing.md | Guard (above) |
| `tests/test_client_harness.py` | testing.md | The API tests' client: an answer that never comes says whether the server still runs and how its log ends |
| `tests/test_git.py` | rendering.md | Every git path: commit on write, history, diffs, restore, deleted pages, uncommitted, no git |
| `tests/test_getting_started.py` | routes.md | Getting started: the panel on an empty home page only, to whom, not in sharing mode; the example pages in one commit, a second click, one undo taking them back |
| `tests/test_group_pages.py` | users.md | A group's pages: members, moves, Share…, its home |
| `tests/test_groups_own.py` | users.md | Groups made in the browser: names, owners, leaving, ending, renaming |
| `tests/test_spaces_ended.py` | users.md | A space ended: its members read its history and Deleted Pages, its pages don't come back while it is ended, nothing else lists it but Ended on Spaces, its list and title stay as they stood; Restore the space, asked first, and who may; its pages moved out telling its members nothing of where; twins: to a stranger and an ex-member taken out before the end, every route and tool that reads or changes it or its past answers as for a name no space has |
| `tests/test_image.py` | deployment.md, security.md | Guard (above) |
| `tests/test_js_guards.py` | testing.md | Guards (above): ESLint over the browser's code, and HTML set from text counted per file |
| `tests/test_group_lists.py` | tasks.md | A group's lists: the leak probes, members, moving a list to or from a group, the task's files |
| `tests/test_import.py` | editor.md, security.md | Import pages: a private, a group's and a shared import, the report, who sees a waiting import, a viewer refused, zips refused (names, not a zip, too big, a full wiki) leaving nothing, the waiting folder gone after Import, Cancel, a second upload, an hour, a restart; a note named as a guide; the import undone |
| `tests/test_list_owners.py` | tasks.md | A shared list's owners and what a member who is none may do |
| `tests/test_math.py` | rendering.md | Math over HTTP, section editing below a `$$` block |
| `tests/test_member_change_delay.py` | security.md, users.md | A write refused at once while a signed-in request holds a change back: a member lowered to read, taken off, the space ended, a viewer, a user removed, users given up for a password, through the web and an assistant; a connection narrowed; a write given waits for the swap |
| `tests/test_mcp.py` | mcp.md | The MCP tools over HTTP: files, guides, reading and writing tools, `zone_help` |
| `tests/test_space_moves.py` | users.md | Who may move a page to another space, asked first, through every door |
| `tests/test_narrowed.py` | mcp.md | Connections given less to see: the leak probes again, the consent page's boxes, a group taken away and given back with Change…, a group's limit following its rename and end (a later group of the name not reached), a folder's watch only where the connection reaches |
| `tests/test_email.py` | users.md, deployment.md | A user's mail address: set with the password, confirmed by its link, no mail before, an admin's, the caps; the mail folder (`ZONE_MAIL_SPOOL`) |
| `tests/test_legal.py` | users.md | The imprint and privacy links: on the login page, for a visitor and without a login, none for the signed in or in the editor |
| `tests/test_notice.py` | users.md | The notice line: on every view, the login page and a visitor's, escaped, after a reload |
| `tests/test_oauth.py` | mcp.md, security.md | OAuth as a client plays it: registration, consent, tokens, connections, `TestReadOnly`, `TestChange` (Change…: less without the password, more with it, through the tokens it has) |
| `tests/test_page_writes.py` | editor.md, mcp.md | Each page write through both doors, Undo, tag and list renames |
| `tests/test_password.py` | users.md | Change password (`/password`) |
| `tests/test_places.py` | users.md, security.md | The leak probes on every route and tool, asked of a user's private place, a group's folder, a made space and the main space narrowed and off by who is outside it; guards (above) |
| `tests/test_main_space.py` | users.md, security.md | The main space's list: who it takes in, its file missing or unreadable, its uploads, where / leads who isn't in it, the wiki's guide read by every user and found by no one outside, what a guide pulls in, a visitor against each list, the first list written by a new wiki and by /setup |
| `tests/test_privacy.py` | users.md | Private pages and tasks: what their user does with her own, and the leaks no probe makes |
| `tests/test_public.py` | security.md | Public wikis (`ZONE_PUBLIC`): what a visitor reads and writes; a visitor's search and Related take nothing from the tasks (`test_a_visitors_search_takes_nothing_from_what_they_are_not_shown`, `test_related_tells_a_visitor_nothing_of_a_task`, `test_vectors_made_with_a_tasks_title_tell_a_visitor_nothing`) |
| `tests/test_rendering.py` | rendering.md | Rendering through the server: wikilinks, image widths, callouts, autolinks, a heading's id and its link's anchor |
| `tests/test_roles.py` | users.md | Viewers: every write refused, the interface; who reads the main space: every write changes nothing of it, following, pinning, watching and being told go through; guides written by admins only |
| `tests/test_routes.py` | routes.md, editor.md, security.md, deployment.md | The wiki's routes: pages, save and merge, uploads, search, Host and Origin checks, body limits, `TestUsage`, the binary started on its own (`TestTheBinaryAlone`) |
| `tests/test_run_sh.py` | deployment.md | `run.sh`'s container calls and what each command says it does, in a checkout and beside `compose.yaml` alone (the prebuilt image, `update`, the checkout's commands refused, `.env`'s address and user), and the pre-commit hook, against a stub engine; the pre-push hook |
| `tests/test_search_filters.py` | search.md, navigation.md | The search's `is:` and `in:` filters through each door (`/api/search`, `/search`, `search_wiki`, `search_tasks`), that they only narrow, the Where menu's groups |
| `tests/test_section_editing.py` | editor.md | Section editing over HTTP: a stale ✎, Keep mine |
| `tests/test_semantic.py` | search.md | Semantic search through the server with the fake embedder |
| `tests/test_settings_pages.py` | navigation.md | The menu's Settings and the settings pages' tabs |
| `tests/test_usage.py` | users.md | Usage: who sees the page, each count through its door, the files in `.zone/usage/` |
| `tests/test_setup.py` | security.md | The first-run page (`/setup`) |
| `tests/test_signup.py` | users.md | Sign-up against `FakeSMTP`, approval |
| `tests/test_socket.py` | deployment.md | Zonewiki on a Unix socket and one handed over, idle exit |
| `tests/test_task_app_wiring.py` | rendering.md | Guard (above) |
| `tests/test_task_assignee.py` | tasks.md | A task's assignee through API and MCP, My tasks per user, a shared task kept in a list |
| `tests/test_task_follow.py` | tasks.md | Following a task and what a follower is told |
| `tests/test_tell.py` | navigation.md | Telling someone about a page: who is told, a group, no commit, the mail, Updates, refusals, the menu, the tool `tell` |
| `tests/test_watch.py` | navigation.md | Watching a page and a folder: what is news, looking, the count, a rename followed, what a watch tells of pages not seen, the tool `watch_page` |
| `tests/test_page_discuss.py` | tasks.md | Discussing a page: who has Discuss… in the page menu, a linked task's comments and its dialog's id, a point seen by its list's readers only, `read_page`'s open tasks |
| `tests/test_task_notify.py` | tasks.md | The mail about a task given to someone, the news' `seen` |
| `tests/test_task_order.py` | tasks.md | The manual order by moves: a list's and My tasks' own; one order for every owner's tasks (the top above all, room made among tasks of others) |
| `tests/test_task_refs.py` | rendering.md, tasks.md | `[[task:…]]` references |
| `tests/test_tasks.py` | tasks.md | The task API: fields, series, closed archives by month, batches, history, comments, `Zone-Tasks` |
| `tests/test_tasks_embed.py` | tasks.md | The `[[tasks:]]` embed, the row of lists, the Inbox's pill, the tasks a page brings |
| `tests/test_tasks_export.py` | tasks.md | Export and Import tasks… |
| `tests/test_tasks_settings.py` | tasks.md | The task app's settings dialog and its route |
| `tests/test_transfer.py` | deployment.md, security.md | `zonewiki export` and `zonewiki import`: a wiki moved with its history and users (who sign in, private pages still private), the settings left behind, `--users-only`, `--max-size`, formats newer and older, an archive's hooks, git config, work tree and links not used, an import that didn't finish |
| `tests/test_users.py` | users.md | Users: sign-in, tokens, commit authors, drafts, disabled users, the private home, Make shared |
| `tests/test_tasks_core.py` (Node) | tasks.md | `public/tasks-core.js`: dates, filter, order, `@` words, the case files |
| `tests/test_text_parity.py` (Node) | rendering.md | Guard (above) |

`tests/bench_tasks.py` and `tests/bench_import.py` are no test modules (Suites and runs).

### Browser (`tests/e2e/`)

| Module | Spec | Covers |
|--------|------|--------|
| `test_admin.py` | users.md | The Users tab: the list fits its sheet, a row's ⋯ menu, its dialogs and buttons |
| `test_settings.py` | navigation.md, users.md | The settings pages: one look, the tabs on a phone, a group's line, the folded address form |
| `test_changes.py` | rendering.md | Changes found, filtered, leading to a diff, on a phone |
| `test_watch.py` | navigation.md | Watch in the page menu, the dot and the count, a change marked new and read |
| `test_discuss.py` | tasks.md | Discuss… from the page menu and a heading's bubble, the quote, the list asked for, the page's linked tasks without a reload and in their dialog |
| `test_editor.py` | editor.md | Auto-save, Done, preview, list continuation, the Task list dialog, slow saves |
| `test_figures.py` | rendering.md | Math and Mermaid from the vendored copies |
| `test_fold.py` | rendering.md | Folding sections |
| `test_import.py` | editor.md | Import pages from the search list: a zip uploaded, its report, Import, the folder's index, undone from Changes |
| `test_format_bar.py` | editor.md | The formatting bar |
| `test_groups.py` | users.md | Groups: Share…, the switcher, making, renaming and ending a group, name pills, the narrowing question |
| `test_layout.py` | routes.md | Side columns, no horizontal scroll at phone width, copy-link icons |
| `test_merge.py` | editor.md | Two editors on one page: merges and the conflict banner |
| `test_mobile_nav.py` | navigation.md | Modules, the tab bar, top actions, the account menu on a phone |
| `test_oauth.py` | mcp.md | OAuth from login to Allow under the page policy; Change…'s dialog and its password field |
| `test_print.py` | rendering.md | Printing and PDF |
| `test_private.py` | users.md, mcp.md | The user menu, private home, Make shared, Change password, Connect an assistant |
| `test_public.py` | security.md | A public wiki in the browser |
| `test_quiet_tab.py` | navigation.md | A tab nobody is at asks nothing until the pointer moves |
| `test_search.py` | navigation.md, search.md | The search modal (its filters, a long file name), Notes filter, the semantic mode indicator |
| `test_security.py` | security.md | What only a browser shows: CSP, `srcdoc`, `ping`, framing, ids as text |
| `test_sharing.py` | navigation.md | Sharing mode |
| `test_shortcuts.py` | navigation.md | The shortcuts dialog: fits a desktop screen, scrolls inside a phone's, names every key the code answers |
| `test_spaces.py` | users.md | Settings › Spaces: making a space, its members (with the question) and title, leaving, removing it with its pages deleted or moved, an admin outside it |
| `test_tables.py` | rendering.md | Sortable tables |
| `test_task_assignee.py` | tasks.md | Assignees, My tasks, news and following, a group's list's dialogs |
| `test_task_inbox.py` | tasks.md | Filing Inbox tasks, Leave out of My tasks, where Delete… sends tasks |
| `test_task_refs.py` | tasks.md | Ticking task chips, completion, Make task |
| `test_tasks.py` | tasks.md | The task app: views, boards, selection, drag, lists' dialogs and pills, long lists |
| `test_touch.py` | tasks.md, editor.md | The task app and the editor on a touch phone |
| `test_usability.py` | tasks.md, editor.md | Filter field, phone toolbars, card swipes, a checkbox's undo |

## Shared case files

Some rules are written twice, once in Go and once in the browser's JavaScript; one file of cases runs through both, so they can't drift apart.
A case added for one side is a case for both.

| File | Server side | Browser side |
|------|-------------|--------------|
| `go/testdata/golden.json.gz` | `TestGolden` (`go/internal/web/golden_test.go`) | `tests/test_text_parity.py` (`public/js/mdtext.js`: slugs, heading ids, a wikilink's parts, the checkboxes of a text and a tick (the browser's alone: no Go function gives them now), a query's words and its `is:`/`in:` filters, a list's name, a date word) |
| `go/testdata/mine_cases.json` | `TestInMineCases` (`go/internal/wiki/tasklists_ext_test.go`) | `TestMyTasks` (`tests/test_tasks_core.py`) |
| `go/testdata/news_cases.json` | `TestNewsCases` (`go/internal/wiki/tasklogic_test.go`) | `TestNewsCases` (`tests/test_tasks_core.py`) |
| `go/testdata/filter_cases.json` | `TestFilterCases` (`go/internal/wiki/tasklists_ext_test.go`) | `TestFilterCases` (`tests/test_tasks_core.py`) |
| `go/testdata/focus_cases.json` | `TestFocusCases` (`go/internal/wiki/tasklists_ext_test.go`) | `TestFocusCases` (`tests/test_tasks_core.py`) |
| `go/testdata/order_cases.json` | `TestOpenOrderCases` (`go/internal/wiki/tasklists_ext_test.go`) | `TestOrderCases` (`tests/test_tasks_core.py`) |

`golden.json.gz` holds the text functions' answers on every string in the tests from when Zonewiki was ported from Python (recorded from the Python Zonewiki) and on edge cases added since.
After a deliberate change to one of those functions, `ZONE_GOLDEN_UPDATE=1 go test -run TestGolden` (in `go/`) logs every case that changed and writes the new answers; then make the JavaScript give them too.
The `*_cases.json` files are edited by hand: add the case, then change both sides until both pass.

## Suites and runs

### Commands

| Command | Runs |
|---------|------|
| `./run.sh test` | gofmt, go vet, `go test -race -timeout 20m ./...`, then the API tests (pytest), in the tools image with the repo mounted; extra args go to pytest |
| `./run.sh api` | The API tests alone, as `test` runs them, without the Go checks: for narrowed runs while building (`-k`, a file); a change lands only after `./run.sh test` |
| `./run.sh e2e` | The browser tests and the Node tests (`tests/test_tasks_core.py`) in the tools image |
| `./run.sh flaky [N] [pytest args]` | The chosen browser tests N times each (20) on a machine made busy |
| `./run.sh bench` | `tests/bench_tasks.py` with its budgets, then against a race-built server; then `tests/bench_import.py` with its budgets |
| `./run.sh retrieval` | Search on `tests/retrieval/` by keywords and by meaning, in the app's image with the model |
| `./run.sh leaks` | gitleaks over the git history |
| `./run.sh ask CMD…` | gopls, ast-grep, a quick go build or go vet in one long-running tools container (Asking about the code, below); not a check |
| `(cd go && go test ./...)` | The Go tests with a local Go |
| `pytest tests/ --ignore=tests/e2e` | The API tests with a local Go and `pip install -r tests/requirements.txt` |

`./run.sh test` leaves the Node tests to `./run.sh e2e`.

### Parallelism

Both `./run.sh test` and `./run.sh e2e` run in parallel with pytest-xdist: `test` with `-n auto` (a worker per CPU), `e2e` with a worker per two CPUs (each runs its own Chromium; at one per CPU the browsers starve and timing-sensitive tests fail).
An `-n` in the extra args overrides it (`-n 0`: one process, e.g. to debug one test).
Workers are separate processes: each has its own temp wikis, servers (`base_url`) and browser, so the fixtures need no locking; a test must keep its files under `tmp_path`.

The wiki's Go tests (`go/internal/wiki/`) run at once too: a test that uses only its own wiki starts with `t.Parallel()`.
One that touches what the test binary shares stays without it, and runs alone before them: a package variable it sets (`wikitest.Set` on one of the wiki's; in people's tests, `keySlots`), the environment (`t.Setenv`), `os.Stderr` (a test of the log), the process's memory or parse counts, or the wall clock (a sleep, a time it must stay under).
`ReloadEvery` is set once for all of them (the package's `TestMain`), so `configWiki` and `wikitest.ConfigWiki` change it only in the other packages' tests.
A test that limits the size of a file (`go/internal/wiki/moveuploads_linux_test.go`) runs again, alone, in a child process of the test binary (`aloneInAChild`), since the limit is the process's.

### A test that fails now and then

A browser test that fails once in fifty runs fails on a busy machine: a CI runner with a second run beside it gives a browser a third of the CPU it has alone, and what was drawn in one frame takes several.
`./run.sh flaky [N] [pytest args]` makes the machine that busy on purpose: the chosen tests N times each (20 without a number; `ZONE_E2E_REPEAT` in `tests/e2e/conftest.py`), a worker per CPU (twice `e2e`'s) and four busy loops per CPU beside them.
`./run.sh flaky 50 -k one_line_per_task` before a fix shows the failure and how often it comes, and after it that it is gone; without `-k` it is the whole suite N times, which finds the tests nobody suspects.
A test that fails there waits for the wrong thing (Browser tests, above): fix what it waits for, never the number of tries.

### The race detector

**The Go tests run under the race detector** (`CGO_ENABLED=1 go test -race -timeout 20m ./...` in `run.sh`): two requests that read and write the same memory without a lock fail the run, where they would otherwise be a wrong answer once in a while.
The detector needs cgo, so the tools image has `gcc` and `libc6-dev`; it sets `CGO_ENABLED=0` for everything else, as the image and the release binaries are built.
The image also sets `GOEXPERIMENT=simd` (Go's vector arithmetic, which runs semantic search's model), and `run.sh test` runs `go/internal/encoder`'s tests once more without it, as a plain `go build` has them.
What it can see is what the tests run at once: `TestReadersBesideWriters` in `go/internal/taskfiles/concurrent_test.go` is the task store's test for it (writers that change, close, reopen and move tasks between lists, and one that changes five at once as a batch does, beside readers of every kind: each reader sees every task once, and a reader's change of what it was handed is nobody else's).

**The server itself under the detector**: `ZONE_TEST_RACE=1 ./run.sh test …` builds the server the API tests start with `-race` (`tests/goserver.py`), and a race ends that server (`GORACE=halt_on_error=1`), so the test that met it fails and the server's log says where.
It is several times slower, so it is no part of a plain run: run it with the bench (`ZONE_TEST_RACE=1 ./run.sh test tests/bench_tasks.py -n 0 -s`, whose budgets it then passes over) after a change to what requests share (the task store's locks, the kept counts, the search's records).

### The retrieval floor

`tests/retrieval/` holds a sample wiki, questions and the least search must find for them (its `README.md`; Measuring retrieval in `docs/spec/search.md`).
`TestRetrievalHoldsItsFloor` (Go, in `./run.sh test`) runs `zonewiki eval --floor` on a copy of it by keywords, and fails under the floor or above it (a gain is kept by raising the floor in `floors.json` in the same change).
`./run.sh retrieval` measures the hybrid ranking too, in the app's image with the model; it is CI's `retrieval` job and no part of the suites.
`tests/test_run_sh.py` holds `./run.sh retrieval` to the app's image built with the model and the three files.

### The bench

`tests/bench_tasks.py` measures the tasks at a team's size and is no part of the suites (its name is no test module's): `./run.sh bench`, which is also a job of Forgejo's CI, not GitHub's (or `./run.sh test tests/bench_tasks.py -n 0 -s` for the table alone).
`./run.sh bench` runs it twice: with its budgets, and then against a server built with the race detector (`ZONE_TEST_RACE=1`, without budgets), which is the only run of several clients at once on the real server under the detector.
`ZONE_BENCH_SIZE=small|team` picks the wiki's size (team by default).
It prints the table and fails where a number is over its budget (`BUDGETS`): run it before and after a change to how tasks are read, written or sent.
The numbers are the server's alone, over HTTP on loopback; no browser draws anything.
The wikis live in an anonymous volume (`TMPDIR`), not in the container's own filesystem, where podman makes an fsync free (`fsync=volatile`): there it costs what it costs on a disk, as on CI's runner, so a write that syncs more shows on a developer's machine too.

**A budget guards a design, not a millisecond**: a time's budget is about twice what the tools image measures on a developer's machine (the measure is beside it in the file), so a busy machine passes, and a read that waits for a commit again or a write that reads the wiki again does not.
`ZONE_BENCH_SLACK` multiplies the time budgets, for a slower machine: CI runs with 3.
Sizes and counts are the same on any machine and have no slack.

Its parts:

- **Tasks**: a generated wiki in git (100 users with ten Inbox tasks each, 40 shared lists, 5,000 open and 25,000 closed tasks, most assigned), signed in as one user, the median over HTTP of: a page without tasks, My tasks, one list, All tasks (time and size), the due count, a task changed, a task completed, My tasks reordered, ten tasks tagged at once, a search right after a write.
  The repository's growth per 100 writes is measured three ways: as the commits leave it, packed in steps as Zonewiki packs every 50 commits, and joined as Zonewiki joins its packs (with how long the join takes).
  It also reads the Zonewiki process's resident memory at the end.
- **Reads beside writes** (`test_reads_beside_writes`): six clients who open a page without tasks, My tasks and the due count without a pause, and four who each change a task four times a second, for fifteen seconds; the 95th percentile and the slowest of each.
- **A write beside a join** (`test_a_write_beside_a_join`): the repository is given a history first (20,000 commits to 40 files of tasks, with `git fast-import`, and 55 small packs after it, so that Zonewiki's next pack is followed by a join), then a task is changed again and again while Zonewiki joins the packs; the slowest write has a budget of 250 ms.
- **Pages and groups** (`test_pages_and_groups_at_a_teams_size`): 2,000 shared pages and 200 in the folder of each of ten groups (300 words a page), every user in one group and every fifth in two, a group made of three others, and a guide that pulls a page in.
  It measures a group's page, the page list, a search by the same person again, a search by thirty people in turn, and thirty people who search twice a second at once for ten seconds, with a page opened ten times a second beside them (a page view asks whether its reader may change it, which walks the wiki's guides at most once a second).
  The two searches by thirty guard that nothing is made per searcher (Nothing is kept per viewer in `docs/spec/search.md`).
- **A large group** (`test_a_large_group`): 2,000 shared pages and a group's folder of 2,000, a member and someone outside it.
  It measures a member's search after an edit in the group's folder, and after a start the first search of someone outside the group, of a member and of a member with nobody before:
  they guard that an edit in a group costs its one page and that a start reads the group's index from its files (A group's index files in `docs/spec/search.md`).
- **A big vault imported** (`tests/bench_import.py`, its own module, run by `./run.sh bench` after the tasks): a generated Obsidian vault of 5,000 notes in 50 folders (linked to each other by name, some by a heading, with tags, callouts, task lists, frontmatter) and 500 pictures of 60 KB (random bytes, as a photo's are to zip), zipped, uploaded through Import pages and imported.
  It measures the upload and its report, Import, the files in its commit and how the repository grew, the folder's index and the home page after it, the first search (5,000 pages indexed) and one after it, the page list, the server's memory at most and after, the import undone and that undo undone.
  `ZONE_BENCH_SIZE=limit` (not CI's) runs it near the zip's limit of entries, 18,000 notes and 1,800 smaller pictures, for the numbers behind the limits (What an upload may be).
- **A long history** (`test_a_long_history`): a wiki given 100,000 commits before its server starts (with `git fast-import`: pages in folders edited, made and deleted, task-like files changed more often, a page renamed twice), so the start writes its commit-graph (The commit-graph in `docs/spec/deployment.md`).
  It measures how long that takes, a page's history, a renamed page's, a link to a page that never was (Zonewiki asks whether it was deleted) and the deleted pages a second time (the first look, which reads every commit, is printed).
  A history read with `--follow`, or without the graph, passes the budgets many times over.

### Go benchmarks

`go/internal/web/bench_test.go` and `go/internal/wiki/bench_test.go` holds the benchmarks behind How big a wiki can be in `docs/spec/deployment.md` (a page view, with tasks, `GET /api/tasks`, the page list, who changed a page last).
**Nothing runs them**, neither `./run.sh test` (`go test` runs no benchmark without `-bench`) nor CI, so their numbers are as old as that table: `go test -run '^$' -bench . -benchtime 20x` in `go/`.

### Asking about the code

`./run.sh ask CMD…` runs a command in `zonewiki-ask`, one container of the tools image that the first ask starts and the next reuse; `./run.sh ask-stop` removes it, and so does a reboot (`--rm`; `podman ps` shows whether it runs).
It is for questions, not checks: `test`, `e2e` and the rest keep their own one-off containers, and nothing in CI uses it.

- The main checkout (`git rev-parse --git-common-dir`) is mounted at its own path, so git works in its worktrees (their `.git` files name it by its host path) and gopls prints host paths; the command runs in the caller's folder.
- The container's own process only waits (`sleep infinity`); `ask` runs the command as given.
  A question costs no container start, and gopls reads its cache on disk from the calls before.
- Volumes: `zt-gocache` (Go's build cache, `/root/.cache/go-build`) and `zt-gopls` (gopls's cache, `/root/.cache/gopls`); the modules are the image's.
  A new tools image is taken at the next start, after `ask-stop`.
- In `go/`, a `gopls references` call through `ask` took about 0.5 s for `RefuseAs` (91 uses) and 0.9 s for `Wiki` (1,304), of which about 0.25 s is `run.sh` and `podman exec` alone.

```bash
cd go
../run.sh ask gopls workspace_symbol RefuseAs                 # where RefuseAs is declared: file:line:column
../run.sh ask gopls call_hierarchy internal/refusal/refusal.go:LINE:COL  # who calls it (the position of its name)
../run.sh ask gopls references wiki.go:LINE:COL               # where Wiki, or a field at its column, is used
../run.sh ask gopls rename -d internal/refusal/refusal.go:LINE:COL refuseWith  # a rename as a diff; -w writes it
../run.sh ask ast-grep run -l go -p 'refusal.RefuseAs($$$)' . # every call, by syntax rather than text
```

A rename changes identifiers only: the guards' lists that name functions as text (`go/access_guard_test.go`, `go/structure_guard_test.go`) and the comments that name the function change in the same commit; a file renamed or moved to another package changes the guards' entries that name it by its path.
`references` finds uses of that one object (a method of another type with the same name is not among them), where `grep` finds every word.

### CI

Forgejo and GitHub run the same `run.sh` commands in the image `Containerfile.tools` builds (CI in `docs/spec/deployment.md`): the checks (`test`, `e2e`, `leaks`), the retrieval floor (`./run.sh retrieval`), and the image;
the bench (`./run.sh bench` with `ZONE_BENCH_SLACK=3`) only Forgejo, on the same runner every time (Forgejo's jobs in `docs/spec/deployment.md`).
A dependency or a test command changes in one place, `run.sh` or the tools image.

## Secret scanning

No secret goes into the repo (No secrets in the repo in `docs/spec/security.md`): `.env` (tokens, password) is gitignored, and gitleaks looks for the rest.

- **The pre-commit hook** `.githooks/pre-commit` (on once per clone: `git config core.hooksPath .githooks`) runs gitleaks over the staged changes, with a local gitleaks or else `./run.sh leaks --pre-commit --staged` in the tools image; a leak (exit 3) refuses the commit, a scan that can't run only warns.
  For `commit -a` and `commit <path>` git hands the hook a temporary index (`GIT_INDEX_FILE`, a host path); `run.sh leaks` passes it into the container as a `/repo/…` path, so those changes are scanned too (an index outside the repo: exit 2, a warning).
  `run.sh` says it is building the tools image (on the first run, that it takes minutes) and scanning.
- **The clone's own hooks**: `.githooks/pre-push`, `post-commit` and `post-rewrite` (one script, a copy for each name) run the clone's own `.git/hooks/<name>` when it has one (executable), with the same arguments and input; a pre-push that refuses refuses the push.
  `core.hooksPath` has git look only in `.githooks/`, so without it a check of one's own, kept outside the repo in `.git/hooks/` and shared by the clone's worktrees, would never run.
- **In a git worktree** `.git` is a file that names the repo's own `.git` by its host path, where the worktree's index is too: `run.sh leaks` mounts that folder into the container at the same path, read-only, so the hook and the scan of the history work there as in the repo.
- **CI's leaks job** scans every commit (`./run.sh leaks`). gitleaks is a pinned release, checked against its published checksums in `Containerfile.tools`.
- Tests: `tests/test_run_sh.py` (Where tests live).
