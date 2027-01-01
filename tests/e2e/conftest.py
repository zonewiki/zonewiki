"""Browser (end-to-end) test harness.

Runs Zonewiki's server, a process per test (tests/goserver.py), and drives it
with headless Chromium via Playwright. Every test gets a fresh temp wiki
(with a real git repo) and a fresh browser context (clean
localStorage/sessionStorage).

Skipped automatically when Playwright is not installed, so a plain
`pytest tests/` keeps working everywhere. Run it via the dedicated image:

    ./run.sh e2e
"""

import faulthandler
import os
import re
import subprocess
import sys
import threading
import time
from pathlib import Path

import pytest

pytest.importorskip("playwright.sync_api", reason="playwright not installed (use ./run.sh e2e)")
from playwright.sync_api import APIRequestContext, Error as PlaywrightError, expect, sync_playwright  # noqa: E402

from tests import layout, settings  # noqa: E402
from tests.conftest import write_page  # noqa: E402
from tests.goserver import LiveServer, session_port, task_address  # noqa: E402

# What a test asks itself (page.request) of a task by the name the API gave it.
for _name in ("get", "post", "put", "delete"):
    setattr(APIRequestContext, _name, lambda self, url, _ask=getattr(APIRequestContext, _name), **kw: _ask(self, task_address(url), **kw))

PHONE = {"width": 390, "height": 844}
DESKTOP = {"width": 1280, "height": 800}
# A window too narrow for the sidebar's names (from 1024px), the lists' among
# them: the row of pills shows (docs/spec/tasks.md, The list switcher).
TABLET = {"width": 900, "height": 800}
# A real phone: touch input, no hover, coarse pointer.
TOUCH_PHONE = {"viewport": PHONE, "has_touch": True, "is_mobile": True}


# ── A test that never ends ───────────────────────────────────────────────────

# The slowest test takes under 10 seconds. One still running after
# TEST_TIMEOUT is waiting for an answer that won't come: under load
# Playwright's driver or the browser sometimes dies (new_page then fails
# with "Target crashed" or "Connection closed while reading from the
# driver"), and the next call of its sync API waits forever. It held a whole
# run up for 19 minutes once, with nothing to say which test it was.
TEST_TIMEOUT = 120
# A module whose tests take longer on purpose (a bench that replays a minute
# of typing at a person's pace) sets its own TEST_TIMEOUT.


@pytest.hookimpl(wrapper=True)
def pytest_runtest_protocol(item, nextitem):
    """Stop the process of a test (its setup and teardown too) that runs
    longer than TEST_TIMEOUT, saying which one and where it stands: a hung
    browser call can't be interrupted from inside. With pytest-xdist that is
    one worker: the run reports its test as failed (the worker crashed) and
    goes on with a new worker."""
    def stuck():
        # pytest holds the process's stderr while a test runs: hand it back,
        # or what is written here goes nowhere.
        try:
            item.config.pluginmanager.getplugin("capturemanager").suspend_global_capture(in_=True)
        except Exception:
            pass
        sys.stderr.write(f"\n{item.nodeid} ran longer than {limit} s: its browser or Playwright's driver no "
                         "longer answers. Stopping this test process; where it stood:\n")
        faulthandler.dump_traceback(file=sys.stderr, all_threads=True)
        sys.stderr.flush()
        os._exit(70)
    limit = getattr(item.module, "TEST_TIMEOUT", TEST_TIMEOUT)
    timer = threading.Timer(limit, stuck)
    timer.daemon = True
    timer.start()
    try:
        return (yield)
    finally:
        timer.cancel()


# ── Server ────────────────────────────────────────────────────────────────────


# The server of the running test. A setting the test changes restarts it at
# once (_WatchedSettings): requests the test makes itself (page.request)
# don't pass _new_page's route.
_go: LiveServer | None = None


class _WatchedSettings(type(settings)):
    def __setattr__(self, name, value):
        super().__setattr__(name, value)
        if _go:
            _go.ensure()


settings.__class__ = _WatchedSettings


@pytest.fixture(scope="session")
def base_url():
    # One port for the session (session_port: never one the kernel hands out
    # for port 0); each test's wiki fixture starts a server on it.
    yield f"http://127.0.0.1:{session_port()}"


@pytest.fixture()
def wiki_server(wiki_dir, git_settings, base_url, tmp_path_factory):
    """The test's server, on a fresh wiki directory: its start gives the
    wiki its git repo."""
    global _go
    _go = LiveServer(tmp_path_factory.mktemp("go") / "server.log", int(base_url.rsplit(":", 1)[1]))
    _go.ensure()
    yield
    _go.stop()
    _go = None


@pytest.fixture()
def wiki(wiki_server, git_wiki_dir):
    """A server on a fresh wiki directory with its own git repo. The server
    first: git_wiki_dir (tests/conftest.py) then starts none of its own."""
    return Wiki(git_wiki_dir)


class Wiki:
    """Small helper around the temp wiki dir for arranging and asserting state."""

    def __init__(self, root: Path):
        self.root = root

    def write(self, rel: str, content: str) -> Path:
        """The page at the wiki rel (main/x, ~/alice/home/x), as write_page writes it."""
        return write_page(self.root, rel, content)

    def read(self, rel: str) -> str:
        return (self.root / f"{rel}.md").read_text(encoding="utf-8")

    def git(self, *args: str, space: str = layout.MAIN) -> str:
        """git in a space's repository (the main space's unless named)."""
        return subprocess.run(["git", *args], cwd=self.root / space, capture_output=True,
                              text=True, check=True, env=settings.GIT_ENV).stdout

    def head(self, space: str = layout.MAIN) -> str:
        return self.git("rev-parse", "HEAD", space=space).strip()

    def branch_lock(self, space: str = layout.MAIN) -> Path:
        """Make git refuse every commit in the space's repository until the
        returned lock is removed: Zonewiki's git runs no hook (a failing
        pre-commit was the way), so the branch's ref is locked, as another
        git moving it would (go/internal/branchlocktest)."""
        lock = self.root / space / ".git" / (self.git("symbolic-ref", "HEAD", space=space).strip() + ".lock")
        lock.write_text("")
        return lock


_EMBED_RE = re.compile(r"\[\[tasks:\s*([^\]]*)\]\]", re.I)


def make_list(page, name: str, private: bool = False, pin: bool = False):
    """Make a task list as New list… does (private: the signed-in user's
    own), through the route its dialog posts to; but not pinned (the dialog
    pins the list it makes: pin=True), so a test pins what it means to.
    The redirect to the list isn't followed: the browser hasn't been on it,
    so the Tasks links don't come back to it (zone-tasks-place)."""
    resp = page.request.post("/tasks/new-list", form={"name": name, "pin": "1" if pin else "0", **({"private": "1"} if private else {})},
                             max_redirects=0)
    where = resp.headers.get("location", "")
    assert resp.status == 302 and "newlist_name=" not in where, where
    return resp


# A source's set before any is saved, as the page shows it (data-tabs-*):
# Open alone (DefaultTabs).
TODAY_TABS_DEFAULT = [{"name": "Open", "open": "1"}]
TODAY_TABS = TODAY_TABS_DEFAULT + [{"name": "Today", "filter": "by:today"}]


def today_tabs(page, list: str = "", opens_on: str = "Today"):
    """Gives a source with no set saved yet (All tasks; the Inbox as
    list="inbox"; else the list of that address) Open and Today, as its
    shared set, opening on opens_on: the tabs a test of a filter tab works
    with, now that every source has Open alone until a set is saved (The
    tabs in docs/spec/tasks.md). Through the route the page saves with, by
    the main space's owner or who manages the list."""
    place = {"inbox": True} if list == "inbox" else {"list": list} if list else {"all": True}
    assert page.request.post("/api/tasks/settings", data={**place, "tabs": TODAY_TABS, "was_tabs": TODAY_TABS_DEFAULT}).ok
    if opens_on:
        was = {} if "list" in place else {"was": ""}
        assert page.request.post("/api/tasks/settings", data={**place, "set": {"view": opens_on}, **was}).ok


def say_yes(page, times: int = 1):
    """Yes to the server's question of a move to another space, times
    questions in a row (several tasks moved at once are asked one by one:
    Moving a task or a list to another space in docs/spec/tasks.md)."""
    ask, said = page.locator("#task-share-modal"), None
    for _ in range(times):
        expect(ask).to_be_visible()
        if said is not None:
            expect(ask.locator("[id^=task-share-text]")).not_to_have_text(said)
        said = ask.locator("[id^=task-share-text]").text_content()
        ask.locator("[id^=task-share-confirm]").click()


def sign_in(page, name: str):
    """The page's browser signed in as name instead (password pw)."""
    page.request.post("/logout")
    page.request.post("/login", form={"username": name, "password": "pw"})


def card(page, title: str):
    """The task's row. Exact title match: has_text is a substring match
    ("Planned one" would also hit "Unplanned one")."""
    return page.locator(".task-item").filter(has=page.get_by_text(title, exact=True))


def open_edit(page, title: str):
    """The task's dialog, opened from its row's menu."""
    card(page, title).locator(".task-title").click(button="right")
    page.get_by_role("menuitem", name="Edit…").click()
    modal = page.locator("#task-edit-modal")
    expect(modal).to_be_visible()
    return modal


def list_page(page, wiki: "Wiki", slug: str, content: str) -> Path:
    """wiki.write, and the lists the page's [[tasks: list=…]] embeds show,
    made through the routes the browser uses (as tests/conftest.py's
    list_page): each list if it isn't there yet (private for a page in
    ~/<user>/), with the embed's list settings (view, keep, plan,
    new) when it was made here, and pinned as a pin= in the embed
    says. A list is no longer declared by a page nor pinned by one: pin= in
    the text means nothing to Zonewiki, it tells this helper what the test
    wants. Code is skipped."""
    path = wiki.write(slug, content)
    text = re.sub(r"```.*?```|`[^`\n]*`", "", content, flags=re.S)
    for m in _EMBED_RE.finditer(text):
        p = dict(w.split("=", 1) for w in m.group(1).split() if "=" in w)
        name = p.get("list", "").strip("#").lower()
        if not name:
            continue
        # Redirects not followed, as in make_list: the browser hasn't been on the list.
        made = page.request.post("/tasks/new-list", form={"name": name, "pin": "0", **({"private": "1"} if slug.startswith("~/") else {})},
                                 max_redirects=0)
        ref = f"private/{name}" if slug.startswith("~/") and "/" not in name else name   # its address
        own = {k: p[k] for k in ("view", "keep", "plan", "new") if k in p}
        if own and "newlist_name=" not in made.headers.get("location", ""):
            assert page.request.post("/api/tasks/settings", data={"list": ref, "set": own}).ok
        if p.get("pin"):
            pin = "first" if p["pin"].lower() == "default" else "1"
            assert page.request.post("/tasks/pin-list", form={"list": ref, "pin": pin, "shown": ref}, max_redirects=0).status == 302   # it alone
    return path


# How long an expect() waits for what it expects (Playwright's own default
# is 5 s), and wait_until below: on a machine busy with other work a browser
# gets little of a CPU, and what takes 100 ms alone can take seconds. A
# passing test waits no longer for it; only a failing one takes this long
# to say so.
WAIT_MS = 15_000
expect.set_options(timeout=WAIT_MS)

# Whether the page takes clicks and keys as Zonewiki's code means them: its
# entry module has run (<html data-ready>, public/zonewiki.js) and every
# task list that started shows its tasks (data-loaded, js/taskdata.js). A
# page without Zonewiki's script (a download, an error page) is ready as it is;
# one still being read is not yet known to be such a page (wait_for_url
# returns when the address is the new one, before any of the page is there).
READY_JS = """() => {
  if (document.readyState === 'loading') return false;
  if (!document.querySelector('script[src$="/zonewiki.js"]')) return true;
  if (!document.documentElement.dataset.ready) return false;
  return [...document.querySelectorAll('.tasks-app[data-ready]:not([data-headless])')].every(a => a.dataset.loaded);
}"""


def wait_ready(page):
    """Wait until the page is ready (READY_JS). For a navigation the test
    didn't start with goto, reload or wait_for_url, which wait themselves: a
    link clicked, a form that leaves the page."""
    for _ in range(5):
        try:
            page.wait_for_function(READY_JS)
            return
        except PlaywrightError as e:
            # The page went on to another one meanwhile (a redirect in the
            # browser): wait for that one.
            if "context was destroyed" not in str(e) and "navigat" not in str(e).lower():
                raise
    page.wait_for_function(READY_JS)


def _wait_when_there(page):
    """page.goto, page.reload and page.wait_for_url wait until the page is
    ready before they return, so no test acts on a page whose code hasn't
    started: a click then did what the plain HTML does, or met a task list
    without its tasks. ready=False: return as Playwright does (a test that
    holds a request back, or looks at the page while it loads).
    goto and reload also settle (below) before they leave the page: a box
    ticked and the page reloaded at once lost the tick, its request cut off.
    settled=False: leave at once (a test that holds a request back)."""
    for name in ("goto", "reload", "wait_for_url"):
        plain = getattr(page, name)

        def waiting(*args, ready=True, settled=True, _plain=plain, _leaves=name != "wait_for_url", **kwargs):
            if settled and _leaves:
                settle(page)
            result = _plain(*args, **kwargs)
            if ready:
                wait_ready(page)
            return result
        setattr(page, name, waiting)


# Lets the page run what is queued: a fetch's answer handled, its rendering
# done (a frame, then a task after it).
_TURN_JS = "() => new Promise(r => requestAnimationFrame(() => setTimeout(r)))"


def edit_lines(page, key: str):
    """The sidebar's edit mode of the section key ("spaces", "tasks"), opened
    from the ⋯ beside its heading."""
    section = page.locator(f'.nav-section[data-section="{key}"]')
    section.locator(".nav-head").hover()
    section.locator(".nav-dots").click()
    page.get_by_role("menuitem", name="Edit", exact=True).click()
    return section.locator(".nav-edit")


def line_pin(page, key: str, name: str):
    """The pin of the space or list name in the menu of those that aren't, opened
    from the ⋯ beside the section's heading."""
    menu = page.locator(f'.spaces-menu[data-module="more-{"lists" if key == "tasks" else key}"]')
    if not menu.is_visible():
        page.locator(f'.nav-section[data-section="{key}"] .nav-dots').click()
    return menu.get_by_role("menuitemcheckbox", name=f"Pin {name} to the sidebar", exact=True)


def line_tick(box, name: str):
    """The tick of the space or list name in edit mode (edit_lines)."""
    return box.get_by_role("checkbox", name=f"Pin {name} to the sidebar", exact=True)


def lines_ticked(box) -> list[str]:
    """The names ticked in edit mode, in their order, but All tasks."""
    return box.locator(".nav-edit-row:not([data-fixed])").evaluate_all("rows => rows.filter(r => r.querySelector('input').checked).map(r => r.innerText.trim())")


def drag_line(box, name: str, to: str, drop: bool = True, held: bool = False):
    """Drags the ticked row name onto the upper half of the row to (held: while
    the test holds a request back)."""
    page = box.page
    at = lambda name: box.locator(".nav-edit-row").filter(has=page.get_by_text(name, exact=True))  # noqa: E731
    a, b = box_of(at(name).locator(".nav-edit-handle"), held), box_of(at(to), held)
    page.mouse.move(a["x"] + a["width"] / 2, a["y"] + a["height"] / 2)
    page.mouse.down()
    page.mouse.move(a["x"] + a["width"] / 2, b["y"] + 4, steps=4)
    # It goes a place a frame: until it stands before to, or first in its half where to is in the other.
    page.wait_for_function("""([box, name, to]) => {
      const at = name => [...box.querySelectorAll('.nav-edit-row')].find(row => row.innerText.trim() === name), row = at(name), other = at(to);
      return other.previousElementSibling === row || other.parentElement !== row.parentElement && !row.previousElementSibling;
    }""", arg=[box.element_handle(), name, to])
    if drop:
        page.mouse.up()


def settle(page, timeout_ms: int = WAIT_MS):
    """Wait until the page's own requests (fetch, XHR) have their answers
    and the page has handled them. The server writes before it answers, so
    a test that saw a change in the API (wait_until) or on disk could act on
    the page before the page knew of it: a menu still offering Follow, a
    dialog opened from the task as it was. Fails when a request never ends,
    naming it; a test that holds one back on purpose doesn't settle."""
    inflight = getattr(page, "inflight", None)
    if inflight is None:
        return
    for _ in range(timeout_ms // 50):
        if not inflight:
            try:
                page.evaluate(_TURN_JS)
            except PlaywrightError:
                return  # the page is going away: nothing left to wait for
            if not inflight:  # its handling sent no request of its own
                return
        else:
            page.wait_for_timeout(50)
    raise AssertionError(f"the page's requests never finished: {sorted(r.url for r in inflight)}")


# Whether the layout stands still: the fonts are in (a line's height changes
# when the serif heading font arrives) and no transition or animation runs
# (one that repeats forever is a spinner, not a move).
_STILL_JS = """async () => {
  await document.fonts.ready;
  const moving = () => document.getAnimations().filter(a =>
    a.playState === 'running' && a.effect?.getTiming().iterations !== Infinity);
  for (let a; (a = moving()).length; ) await Promise.all(a.map(x => x.finished.catch(() => {})));
  await new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r)));
}"""


def still(page):
    """Wait until nothing on the page moves (its requests answered and
    drawn, fonts loaded, transitions and animations done), for a test that
    measures where things are: a box measured mid-transition, before the
    heading font, or before a late answer drew a row above it, was a few
    pixels off on a busy machine."""
    settle(page)
    page.evaluate(_STILL_JS)


def has_icon(target, icon: str, name: str = ""):
    """The one sign icon (data-ic, js/icons.js) in target shows, read by a
    screen reader as name, or hidden from it where name is left out."""
    drawn = target.locator(f'svg.ic[data-ic="{icon}"]')
    expect(drawn).to_be_visible()
    if name:
        expect(drawn).to_have_role("img")
        expect(drawn).to_have_accessible_name(name)
    else:
        expect(drawn).to_have_attribute("aria-hidden", "true")


def page_fits(page) -> bool:
    """Nothing makes the page wider than its window as it was set. Not asked
    of innerWidth: a phone's (is_mobile) grows with a page too wide."""
    return page.evaluate("document.documentElement.scrollWidth") <= page.viewport_size["width"]


def box_of(target, moving: bool = False):
    """Where an element is and how big: its bounding box, measured once the
    page stands still (still(page)). The one way a test measures: a list
    drawn again by a late answer (Completed, loaded after its link's click)
    replaces its cards, and a card found before and measured after has no
    box (None), or the one of a layout about to change. Never None: an
    element that isn't shown fails here, by its name, not as a TypeError at
    the line after. moving=True measures at once, for a test that looks while
    something moves or holds the page's clock or a request back (still would
    wait for what the test stopped)."""
    page = target.page
    if not moving:
        still(page)
    for _ in range(WAIT_MS // 100):
        found = target.bounding_box()  # the one raw call (tests/test_e2e_harness.py)
        if found is not None:
            return found
        page.wait_for_timeout(100)
    raise AssertionError(f"{target} has no box: it isn't shown")


def more_menu(page):
    """Opens the ⋯ menu of the list shown: on the Tasks page the page's own
    (beside the heading), on a wiki page the ⋯ of the embed's toolbar."""
    from urllib.parse import urlparse
    if urlparse(page.url).path == "/tasks":
        page.locator(".page-header .page-menu-btn").click()
    else:
        page.locator("#task-more-btn").click()


def open_list_settings(page):
    """List settings…, first in the ⋯ menu: its dialog, open."""
    more_menu(page)
    page.get_by_role("menuitem", name="List settings…").click()
    dialog = page.locator("#task-settings-modal")
    dialog.wait_for()
    return dialog


def add_tab_menu(page):
    """Add a tab… of the menu of the tab shown (its ▾): the menu of presets it opens."""
    page.locator("#tasks-tabs .active").click()
    page.get_by_role("menuitem", name="Add a tab…").click()
    return page.locator(".task-menu")


def rank(page, ids):
    """Put the tasks ids in this manual order, below every other task: each
    at the bottom, one after the other (a test's starting order; the order
    itself is changed by moves, tests/test_task_order.py)."""
    for task_id in ids:
        assert page.request.put(f"/api/tasks/{task_id}", data={"position": "bottom"}).ok


def wait_until(page, predicate, timeout_ms: int = WAIT_MS, settled: bool = True):
    """Wait until predicate() holds, looking every 100 ms; fails when it
    never does. For what expect() can't watch: the API's answer, a file on
    disk, a request a route held back. It waits through the page, so the
    page's routes and events go on meanwhile (time.sleep would stop them).
    Then it settles (the page has the answers to its requests), so the next
    step meets a page that knows what the server has; settled=False for a
    request a route holds back."""
    for _ in range(timeout_ms // 100):
        if predicate():
            break
        page.wait_for_timeout(100)
    else:
        assert predicate(), "condition not met in time"
    if settled:
        settle(page, timeout_ms)


# A touch held this long without moving picks the card up (LONG_PRESS_MS in
# public/js/tasktouch.js).
LONG_PRESS_MS = 350


def quick_touch(page, cdp, start, first_move):
    """Put a finger down at `start` and move it to `first_move` quicker than
    a long press, as a swipe or a scroll does. Each event is a round trip
    from this process, which a busy machine can stall for longer than a long
    press: the card was then picked up, a drag instead of the swipe sent.
    Such a start is taken back (touchCancel) and sent again, so the page
    always meets the gesture the test means."""
    def send(kind, points):
        cdp.send("Input.dispatchTouchEvent", {"type": kind, "touchPoints": points})
    for _ in range(5):
        send("touchStart", [{"x": start[0], "y": start[1]}])
        t0 = time.monotonic()
        send("touchMove", [{"x": first_move[0], "y": first_move[1]}])
        if (time.monotonic() - t0) * 1000 < LONG_PRESS_MS * 0.6:
            return
        send("touchCancel", [])
        page.wait_for_timeout(LONG_PRESS_MS)
    raise AssertionError("the machine is too busy to send a quick touch")


def filter_field(page):
    """The filter field of the page's (first) task list, open and with the
    cursor in it: the filter button is clicked where it is closed. It closes
    when the focus leaves it, so a test asks for it again to type more."""
    field = page.locator("#task-filter-search")
    if field.is_hidden():
        page.locator("#tasks-app .tasks-filter-btn").click()
    expect(field).to_be_focused()
    return field


def open_tab(page, view: str):
    """Switch the tasks to a view by its name (open/plan/focus/closed).
    Completed has no tab; its link under the list opens it. Open and Plan
    are the Open tab as one list and as the Plan board (its control's
    List and Plan). Returns once the view has what it asked the server for
    (settle): Completed loads after the click and draws the list again."""
    def to_tab(selector):
        # A click on the tab already shown opens its menu: click another only.
        tab = page.locator(selector)
        if tab.evaluate("b => !b.classList.contains('active')"):
            tab.click()

    if view == "closed":
        page.locator("#task-closed-link").click()
    elif view in ("open", "plan"):
        to_tab("#tasks-tabs [data-view='open']")
        page.locator(f".tasks-cut [data-group='{'day' if view == 'plan' else 'none'}']").first.click()
    else:
        to_tab("#tasks-tabs [data-tab='0']" if view == "focus" else f"#tasks-tabs [data-view='{view}']")
    settle(page)


def pick_date(picker, d: str, tap: bool = False):
    """Click (or tap) date `d` (YYYY-MM-DD) in the task app's date picker, once it
    is open, paging toward it as needed: the picker opens on the month of the
    date it holds, which near a month's end may be after `d` or before it."""
    from playwright.sync_api import expect
    expect(picker).to_be_visible()
    for _ in range(13):
        cell = picker.locator(f".dp-day[data-date='{d}']")
        if cell.count():
            cell.tap() if tap else cell.click()
            return
        shown = picker.locator(".dp-day[data-date]").first.get_attribute("data-date")
        nav = picker.locator(f".dp-nav[data-nav='{-1 if d < shown else 1}']")
        nav.tap() if tap else nav.click()
    raise AssertionError(f"{d} not in the picker")


# ── The same test again and again ────────────────────────────────────────────


def pytest_generate_tests(metafunc):
    """ZONE_E2E_REPEAT=N runs every chosen test N times (./run.sh flaky): a
    test that fails once in fifty runs is found, and its fix shown to hold.
    A test marked both_surfaces runs once per editor surface (editor_surface)."""
    both = metafunc.definition.get_closest_marker("both_surfaces")
    if both:
        metafunc.parametrize("editor_surface", [both_surfaces_param(s, both.kwargs) for s in SURFACES],
                             indirect=True)
    n = int(os.environ.get("ZONE_E2E_REPEAT") or 1)
    if n > 1:
        metafunc.fixturenames.append("_again")
        metafunc.parametrize("_again", range(n))


# ── Both editor surfaces ──────────────────────────────────────────────────────

# The page editor's surfaces (docs/spec/editor.md, Choosing the editor).
SURFACES = ["markdown", "visual"]


def pytest_configure(config):
    config.addinivalue_line("markers", "task_dialog: the test opens an existing task's dialog on the Tasks page, so its window "
                            "is one that keeps it there (page_window)")
    config.addinivalue_line("markers", "both_surfaces(visual_xfail=None, visual_raises=None): run the test on each of the page "
                            "editor's surfaces, markdown and visual (the editor_surface fixture); visual_xfail: "
                            "why the visual run may fail yet (what it waits for), visual_raises: with which exception")


def both_surfaces_param(surface, kw):
    """One surface of a both_surfaces test: the visual one expected to fail
    (not strictly, and only with visual_raises, the failure it waits for)
    while visual_xfail names what it waits for."""
    why = kw.get("visual_xfail") if surface == "visual" else None
    if not why:
        return surface
    return pytest.param(surface, marks=pytest.mark.xfail(reason=why, raises=kw["visual_raises"], strict=False))


@pytest.fixture(autouse=True)
def _editor_surface_first(editor_surface):
    """Every test has its surface, set before the others' fixtures (autouse
    ones come first): the wiki's default editor is in its settings before
    its server starts."""


@pytest.fixture()
def editor_surface(request, monkeypatch):
    """The page editor's surface for the test: the wiki's default editor
    (editor = … in .zone/config) set to it; "markdown" when the test isn't
    parametrised. A test marked @pytest.mark.both_surfaces gets each in
    turn; editor_driver.page_editor gives the field of the one live, and
    fails when the page didn't open in it. A test that changes
    settings.CONFIG_FILE adds to it: replaced, the editor key is gone."""
    surface = getattr(request, "param", "markdown")
    if surface not in SURFACES:
        raise ValueError(f"no editor surface {surface!r}: {SURFACES}")
    # page_editor checks the page opened in it (the driver: imported by
    # the tests that use it, not here, where it isn't on the path when this
    # file is loaded as tests.e2e.conftest).
    driver = sys.modules.get("editor_driver")
    if driver:
        monkeypatch.setattr(driver, "WANTED", surface if hasattr(request, "param") else None)
    if surface == "visual":
        # First: before any [section] the test's own settings may open.
        monkeypatch.setattr(settings, "CONFIG_FILE", "editor = visual\n" + settings.CONFIG_FILE)
    return surface


# ── Browser ───────────────────────────────────────────────────────────────────


@pytest.fixture(scope="session")
def playwright_driver():
    """Playwright itself, one per worker: a second sync_playwright() in a
    process that runs one already is refused, so a file that drives another
    browser (test_firefox.py) launches it from this one."""
    with sync_playwright() as p:
        yield p


@pytest.fixture(scope="session")
def browser(playwright_driver):
    b = playwright_driver.chromium.launch()
    yield b
    b.close()


@pytest.fixture(scope="session")
def firefox_browser(playwright_driver):
    """Firefox, launched from this worker's Playwright, for the tests that
    run in it (a class or a module overrides browser with it)."""
    b = playwright_driver.firefox.launch()
    yield b
    b.close()


def _sign_in_tester(ctx):
    """TEST_USER signed in, as the API client is (GoClient): the context's
    pages share the session cookie. A test that set its own USERS has no
    TEST_USER and signs in itself. Signed in means a session came: a
    redirect alone is /login's answer to a wrong login."""
    if settings.TEST_USER not in settings.USERS:
        return
    resp = ctx.request.post("/login", max_redirects=0, form={
        "username": settings.TEST_USER, "password": settings.USERS[settings.TEST_USER][0]})
    session = [c for c in ctx.cookies() if c["name"] == "session" and c["value"]]
    assert resp.status == 302 and session, (
        f"{settings.TEST_USER}'s sign-in: {resp.status}, Location {resp.headers.get('location')}")


def _new_page(browser, base_url, *, viewport=DESKTOP, color_scheme="light", **context_opts):
    ctx = browser.new_context(base_url=base_url, viewport=viewport, color_scheme=color_scheme,
                              **context_opts)
    # Zonewiki loads nothing from other hosts (no CDN; highlight.js is vendored).
    # Such a request is blocked, keeping runs offline, and fails the test.
    host = base_url.split("//", 1)[1]
    external = []

    def route(r):
        if r.request.url.split("//", 1)[1].startswith(host):
            r.continue_()
        else:
            external.append(r.request.url)
            r.abort()
    ctx.route("**/*", route)
    _sign_in_tester(ctx)
    page = ctx.new_page()
    errors = []
    page.on("pageerror", lambda exc: errors.append(str(exc)))
    page.js_errors = errors
    page.external_requests = external
    # Zonewiki's own pages must run under its Content-Security-Policy (script-src
    # 'self': no inline scripts or handlers). Chromium reports a blocked one
    # on the console; a test that blocks one on purpose clears the list.
    violations = []
    page.on("console", lambda msg: violations.append(msg.text)
            if "Content Security Policy" in msg.text else None)
    page.csp_violations = violations
    # The page's own requests still waiting for their answer (settle): this
    # page's, not another tab's of its context. A new document drops those
    # of the one before: one left behind may never say it ended (Done's save
    # as the editor leaves). Dropped twice: when the new document is asked
    # for, and when it is there (framenavigated), since the old page goes on
    # until then and a request it sent in between (the uncommitted count,
    # while the browser was sent on to another host) is never heard of again.
    inflight = set()

    def started(r):
        if r.resource_type in ("fetch", "xhr"):
            inflight.add(r)
        elif r.resource_type == "document" and r.frame == page.main_frame:
            inflight.clear()
    page.on("request", started)
    page.on("framenavigated", lambda frame: inflight.clear() if frame == page.main_frame else None)
    page.on("requestfinished", lambda r: inflight.discard(r))
    page.on("requestfailed", lambda r: inflight.discard(r))
    page.inflight = inflight
    _wait_when_there(page)
    return ctx, page


@pytest.fixture()
def team15b_mate(monkeypatch):
    """A second user, pat, beside TEST_USER: the wiki is a team's (team in
    go/internal/web/views.go), so the team's doors show (Assign…, Follow,
    Discuss…, By person). Ask for it before page or wiki."""
    monkeypatch.setattr(settings, "USERS", {**settings.USERS, "pat": ("pw", "")})


def page_window(request):
    """The window of page and new_page: DESKTOP, but TABLET for a test marked
    task_dialog. The Tasks page shows a task's details beside the list
    where both fit: from 960px of room, about 1260px of window. Under 960px
    of window they can't, whatever the sidebar and the padding take or a wiki
    without lists leaves, so the dialog opens there. A test that
    opens the dialog of an existing task on /tasks is marked. One that opens
    only New isn't: a new task has the dialog at every width, as every task
    has on a wiki page's embed. Nor is one that needs a wide window."""
    return TABLET if request.node.get_closest_marker("task_dialog") else DESKTOP


@pytest.fixture()
def page(browser, base_url, wiki, request):
    ctx, pg = _new_page(browser, base_url, viewport=page_window(request))
    yield pg
    ctx.close()
    assert pg.js_errors == [], f"uncaught JS errors: {pg.js_errors}"
    assert pg.external_requests == [], f"requests to other hosts: {pg.external_requests}"
    assert pg.csp_violations == [], f"blocked by the Content-Security-Policy: {pg.csp_violations}"


@pytest.fixture()
def new_page(browser, base_url, wiki, request):
    """Factory for extra pages with a custom viewport / colour scheme / device
    (e.g. new_page(**TOUCH_PHONE)); without a viewport, page's (page_window)."""
    opened = []

    def make(**kwargs):
        ctx, pg = _new_page(browser, base_url, **{"viewport": page_window(request), **kwargs})
        opened.append((ctx, pg))
        return pg

    yield make
    for ctx, pg in opened:
        ctx.close()
        assert pg.js_errors == [], f"uncaught JS errors: {pg.js_errors}"
        assert pg.external_requests == [], f"requests to other hosts: {pg.external_requests}"
        assert pg.csp_violations == [], f"blocked by the Content-Security-Policy: {pg.csp_violations}"
