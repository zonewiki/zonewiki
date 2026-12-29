"""Sharing mode: for sharing the screen, everything that shows other pages
around the one on screen is hidden; the page itself stays."""

import base64
import re
from pathlib import Path

import pytest
from playwright.sync_api import TimeoutError as NothingCame
from playwright.sync_api import expect

from conftest import _sign_in_tester, box_of, wait_until
from editor_driver import page_editor, task_comment
from test_visual_editor import FRONT_PAGE, visual_callout_raw
from tests import layout, settings


def sharing_on(page):
    """Switch sharing mode on (S) and wait for the page, reloaded for it.
    Waiting for html.sharing is not enough: the server renders it before
    zonewiki.js has loaded, and a key pressed then is lost."""
    with page.expect_navigation():
        page.keyboard.press("Shift+S")
    expect(page.locator("html.sharing")).to_have_count(1)


def _wiki(wiki):
    wiki.write("main/release", "# Release\n\nSee [[Rollout]].\n\n## Plan\n\nText.\n")
    wiki.write("main/rollout", "# Rollout\n\nBack to [[Release]].\n")
    wiki.write("main/q4", "# Q4\n\n[[Release]] in Q4.\n")


def test_sharing_mode_hides_the_surroundings(new_page, wiki):
    _wiki(wiki)
    page = new_page(viewport={"width": 1600, "height": 900})
    page.request.post("/api/tasks", data={"title": "Ship [[/main/release#Plan]]"})
    for url in ("/page/main/q4", "/page/main/rollout", "/page/main/release"):
        page.goto(url)
    hidden = (".rail-links .backlinks", ".section-tasks")
    for sel in hidden:
        expect(page.locator(sel).first).to_be_visible()
    expect(page.locator("html.sharing")).to_have_count(0)
    # Off, the top row has no switch for it (S and the user menu turn it on).
    expect(page.locator(".top-sharing")).to_have_count(0)
    sharing_on(page)
    # On, an amber chip at the top right says so and turns it off.
    expect(page.locator(".top-sharing")).to_have_text("Sharing")
    expect(page.locator(".top-sharing")).to_have_attribute("aria-pressed", "true")
    for sel in hidden:
        expect(page.locator(sel).first).to_be_hidden()
    # The page itself stays: title, text, its own table of contents.
    expect(page.locator(".page-header h1")).to_have_text("Release")
    expect(page.locator(".page-content")).to_contain_text("See Rollout.")
    # A thin bar across the top says it is on.
    bar = page.evaluate("getComputedStyle(document.body, '::before').height")
    assert bar == "3px"
    # Remembered: a reload (and another page) keeps it, from the first paint.
    page.reload()
    expect(page.locator("html.sharing")).to_have_count(1)
    expect(page.locator(".rail-links .backlinks").first).to_be_hidden()
    # The chip switches it off again, and goes.
    page.locator(".top-sharing").click()
    expect(page.locator("html.sharing")).to_have_count(0)
    expect(page.locator(".rail-links .backlinks").first).to_be_visible()
    expect(page.locator(".top-sharing")).to_have_count(0)


def test_the_user_menu_has_no_sharing_mode(new_page, wiki, monkeypatch):
    # The switch is S and, while on, the chip: the account menu has no item.
    from tests import settings
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "")})
    page = new_page(viewport={"width": 1400, "height": 900})
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    page.goto("/page/main/index")
    page.locator(".top-user").click()
    expect(page.get_by_role("menuitem", name="Help")).to_be_visible()
    expect(page.get_by_role("menuitem", name="Sharing mode")).to_have_count(0)
    page.keyboard.press("Escape")
    sharing_on(page)
    page.locator(".top-user").click()
    expect(page.get_by_role("menuitem", name="Help")).to_be_visible()
    expect(page.get_by_role("menuitem", name="Turn sharing mode off")).to_have_count(0)


def test_sharing_mode_search_lists_nothing_until_typed(new_page, wiki):
    _wiki(wiki)
    page = new_page(viewport={"width": 1600, "height": 900})
    page.goto("/page/main/rollout")
    page.goto("/page/main/release")
    sharing_on(page)
    page.keyboard.press("Control+p")
    expect(page.locator("#search-modal")).to_be_visible()
    expect(page.locator("#modal-page-list .page-list-item")).to_have_count(0)   # nor the pages visited
    expect(page.locator("#modal-page-list .section-label")).to_have_count(0)
    page.keyboard.press("ArrowDown")
    expect(page.locator("#modal-preview .search-preview-title")).to_have_count(0)
    page.locator("#modal-filter").fill("roll")                  # typed: found as usual
    expect(page.locator("#modal-page-list .page-list-item").first).to_contain_text("Rollout")


def test_sharing_mode_editor_page_list_waits_for_letters(new_page, wiki):
    _wiki(wiki)
    page = new_page(viewport={"width": 1600, "height": 900})
    page.goto("/page/main/release")
    sharing_on(page)
    page.goto("/edit/main/release")
    page_editor(page).press("Control+End")
    page.keyboard.type("\n[[")
    expect(page.locator(".wikilink-ac")).to_be_hidden()
    page.keyboard.type("ro")
    expect(page.locator(".wikilink-ac")).to_contain_text("rollout")


def test_no_sharing_switch_in_the_way_on_phones(new_page, wiki):
    from conftest import TOUCH_PHONE
    phone = new_page(**TOUCH_PHONE)
    phone.goto("/page/main/index")
    expect(phone.locator(".top-sharing")).to_be_hidden()
    phone.context.add_cookies([{"name": "zone-sharing", "value": "1", "url": phone.url}])
    phone.reload()
    expect(phone.locator("html.sharing")).to_have_count(1)
    expect(phone.locator(".top-sharing")).to_be_hidden()


def test_sharing_mode_hides_the_backlinks_chip_and_page_end(new_page, wiki):
    # Below the side columns' width the links are at the page's end, and the
    # breadcrumb has the backlinks chip.
    _wiki(wiki)
    page = new_page(viewport={"width": 1100, "height": 900})
    page.goto("/page/main/release")
    expect(page.locator(".bl-count")).to_be_visible()
    expect(page.locator(".page-foot .backlinks").first).to_be_visible()
    sharing_on(page)
    expect(page.locator(".bl-count")).to_be_hidden()
    expect(page.locator(".page-foot")).to_be_hidden()


def test_noshare_pages_hidden_in_sharing_mode(new_page, wiki):
    # Pages tagged #noshare (noshare's default) are left out: their
    # page shows "Hidden page", links to them are plain words, search and
    # the editor's completion don't offer them.
    wiki.write("main/bob", "---\ntags: noshare\n---\n# Bob Private\n\nNotes about Bob.\n")
    wiki.write("main/team", "# Team\n\nTalk to [[Bob]] about notes.\n")
    page = new_page(viewport={"width": 1400, "height": 900})
    page.goto("/page/main/team")
    expect(page.locator(".page-content a", has_text="Bob")).to_have_count(1)
    sharing_on(page)
    expect(page.locator(".page-content a", has_text="Bob")).to_have_count(0)
    expect(page.locator(".page-content .wikilink-hidden")).to_have_text("Bob")
    page.goto("/page/main/bob")
    expect(page.locator("h1")).to_have_text("Hidden page")
    expect(page.locator("body")).not_to_contain_text("Bob Private")
    page.keyboard.press("Control+p")
    page.locator("#modal-filter").fill("notes")
    expect(page.locator(".search-result-card").first).to_contain_text("Team")
    expect(page.locator(".search-result-card", has_text="Bob Private")).to_have_count(0)
    # Off again: everything is back.
    page.keyboard.press("Escape")
    page.locator(".top-sharing").click()
    expect(page.locator("h1")).to_have_text("Bob Private")


PIXEL = base64.b64decode("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==")


@pytest.mark.parametrize("name", ["chromium", "firefox", "webkit"])
def test_files_not_for_sharing_show_in_a_page_and_not_opened(playwright_driver, name, wiki, base_url, monkeypatch):
    """A shown page keeps the picture and the HTML file it holds, of a folder
    not for sharing; opened by themselves they say Hidden file, and a
    Download link never saves that answer as the file."""
    monkeypatch.setattr(settings, "NOSHARE_FOLDERS", ("~/tester/",))
    uploads = wiki.root / layout.uploads("~/tester/home")
    uploads.mkdir(parents=True, exist_ok=True)
    (uploads / "quince.png").write_bytes(PIXEL)
    (uploads / "quince.html").write_text("<!DOCTYPE html><p>Harvest</p>")
    wiki.write("main/fruit", "# Fruit\n\n![pic](/uploads/~tester/quince.png)\n\n![Yield](/uploads/~tester/quince.html)\n")
    engine = getattr(playwright_driver, name).launch()
    ctx = engine.new_context(base_url=base_url, accept_downloads=True)
    _sign_in_tester(ctx)
    ctx.add_cookies([{"name": "zone-sharing", "value": "1", "url": base_url}])
    page = ctx.new_page()
    page.goto("/page/main/fruit")
    expect(page.locator("html.sharing")).to_have_count(1)
    page.wait_for_function("document.querySelector('.page-content img')?.naturalWidth === 1")
    figure = page.locator("figure.html-file")
    expect(figure.frame_locator("iframe").locator("p")).to_have_text("Harvest")
    try:
        with page.expect_download(timeout=3000) as down:
            figure.get_by_role("link", name="Download").click()
        if down.value.failure() is None:
            assert "Harvest" in Path(down.value.path()).read_text()
    except NothingCame:
        pass  # Firefox: a refused download never starts
    for address in ("/uploads/~tester/quince.png", "/uploads/~tester/quince.html", "/view/uploads/~tester/quince.html"):
        page.goto(address)
        expect(page.locator("h1")).to_have_text("Hidden file")
        assert "quince" not in page.content()
    engine.close()


def test_commit_all_counts_the_files_not_for_sharing(page, wiki, monkeypatch):
    """In sharing mode Commit All says how many files it commits that the
    list doesn't name; out of it the question is as ever."""
    monkeypatch.setattr(settings, "NOSHARE_FOLDERS", ("~/tester/",))
    page.goto("/page/main/index")   # her space is made
    uploads = wiki.root / layout.uploads("~/tester/home")
    uploads.mkdir(parents=True, exist_ok=True)
    (uploads / "quince.png").write_bytes(PIXEL)
    page.goto("/uncommitted")
    expect(page.locator(".hist-table")).to_contain_text("quince.png")
    asked = []
    page.on("dialog", lambda d: (asked.append(d.message), d.accept() if "also" in d.message else d.dismiss()))
    page.locator("#commit-all-btn").click()
    sharing_on(page)
    expect(page.locator(".hist-empty")).to_have_text("1 file not for sharing")
    assert "quince" not in page.content()
    page.locator("#commit-all-btn").click()
    expect(page.locator(".hist-empty")).to_have_text("No uncommitted changes")
    assert asked == ["Commit all uncommitted files? Each file will get its own commit.",
                     "Commit all uncommitted files, also 1 not for sharing? Each file will get its own commit."]


def test_the_inbox_is_named_in_sharing_mode(page, wiki):
    assert page.request.post("/api/tasks", data={"title": "Buy milk"}).ok
    wiki.write("main/plan", "# Plan\n\n[[tasks: list=inbox]]\n")
    page.goto("/page/main/plan?view=open&group=none")
    sharing_on(page)
    expect(page.locator(".tasks-filter-text")).to_have_text("Inbox")
    page.locator(".tasks-filter-btn").click()
    expect(page.locator(".tasks-filter .tag-chip-locked .tag-chip-label")).to_have_text("Inbox")


@pytest.fixture()
def spaces_lists(page, wiki, monkeypatch):
    """bob, with a task in each of three lists: herbs of the main space, his
    own diary, and plum of the space orchard (Fruit club), alice in it."""
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1"), "bob": ("pw", "t2")})
    page.request.post("/login", form={"username": "bob", "password": "pw"})
    made = page.request.post("/spaces", form={"name": "orchard", "title": "Fruit club", "members": "alice"})
    assert made.ok, made.text()
    for name, place, ref, title in (("herbs", "", "herbs", "Buy salt"), ("diary", "private", "private/diary", "Write letter"),
                                    ("plum", "group:orchard", "orchard/plum", "Book room")):
        assert page.request.post("/tasks/new-list", form={"name": name, "for": place, "pin": "0"}, max_redirects=0).status == 302
        made = page.request.post("/api/tasks", data={"title": title, "list": ref, "due_date": "2026-01-05"})
        assert made.ok, made.text()
    return page


def test_task_lists_are_named_in_sharing_mode(spaces_lists, wiki):
    """As with sharing off, whosever space they are in: in the sidebar, on a
    card, By list, in the completion of [[task: and in a page's box."""
    page = spaces_lists
    page.set_viewport_size({"width": 1400, "height": 900})
    names = ["Fruit club / plum", "Private / diary", "herbs"]
    page.goto("/tasks")
    sharing_on(page)
    for name in names:
        expect(page.locator(".lists-rail").get_by_text(name)).to_have_count(1)
    page.goto("/tasks?view=open&group=none")
    expect(page.locator(".task-tag-list")).to_have_count(3)
    assert sorted(t.strip() for t in page.locator(".task-tag-list").all_inner_texts()) == names
    expect(page.locator('.task-tag-list[href="/tasks?list=orchard/plum"]')).to_have_count(1)
    page.goto("/tasks?view=open&group=list")
    for name in names:
        expect(page.locator(".board-day-label", has_text=name)).to_have_count(1)
    wiki.write(layout.own("bob") + "/plan", "# Plan\n\n[[tasks: list=orchard/plum]]\n")
    page.goto("/page/" + layout.own("bob") + "/plan?view=open&group=none")
    expect(page.locator(".tasks-filter-text")).to_contain_text("plum")
    page.goto("/edit/" + layout.own("bob") + "/plan")
    page_editor(page)
    page.keyboard.press("Control+End")
    page.keyboard.type("[[task:Book")
    expect(page.locator(".wikilink-ac-item", has_text="Book room").locator(".wikilink-ac-meta")).to_contain_text("orchard/plum")


# ── The browser's other tabs ─────────────────────────────────────────────────

BOB = "---\ntags: noshare\n---\n# Bob Private\n\nNotes about Bob.\n\n- [ ] Call\n"
SHOWN = "document.dispatchEvent(new Event('visibilitychange'))"
NO_FOCUS = "document.hasFocus = () => false"   # Playwright's tabs all say they have it


def _tab(page):
    """Another tab of page's browser, its clock the test's to run ahead, with
    the pages it asked for."""
    other = page.context.new_page()
    other.clock.install()
    other.asked = []
    other.on("request", lambda r: other.asked.append(r.method) if r.is_navigation_request() and r.frame == other.main_frame else None)
    return other


def _tabs(page, url):
    """The tab sharing mode is switched in, and another on url."""
    page.goto("/page/main/index")
    other = _tab(page)
    other.goto(url)
    expect(other.locator("html[data-ready]")).to_have_count(1)
    other.asked.clear()
    return other


def _kept(other):
    """In sharing mode, its page not asked for again at the next looks."""
    expect(other.locator("html.sharing")).to_have_count(1)
    other.clock.run_for(3500)
    other.evaluate("fetch('/api/pages-list').then(r => r.text())")   # a page asked for would have been by its answer
    assert other.asked == []
    assert other.evaluate("getComputedStyle(document.body, '::before').height") == "3px"
    expect(other.locator(".top-updates")).to_be_hidden()   # the server leaves it out


def _hidden(other):
    """It followed; the clock runs on to its next look."""
    other.clock.run_for(1100)
    expect(other.locator("h1")).to_have_text("Hidden page")


def _turned_on_and_heard(page):
    """Turned on in page, and a third tab has followed: for a tab whose
    navigation is held, which answers no question meanwhile."""
    third = page.context.new_page()
    third.goto("/page/main/bob")
    expect(third.locator("html[data-ready]")).to_have_count(1)
    page.bring_to_front()
    sharing_on(page)
    expect(third.locator("h1")).to_have_text("Hidden page")
    page.request.get("/page/main/index")


def _held(tab, url):
    held = []
    tab.route(url, lambda route: held.append(route))
    return held


@pytest.mark.parametrize("name", ["chromium", "firefox", "webkit"])
def test_the_other_tabs_follow(playwright_driver, name, wiki, base_url):
    """Turned on, the other tabs reload in sharing mode, once, though the one
    that says so reloads at once; turned off, none does, nor one in sharing
    mode as it is turned on again or shown."""
    wiki.write("main/bob", BOB)
    engine = getattr(playwright_driver, name).launch()
    ctx = engine.new_context(base_url=base_url)
    _sign_in_tester(ctx)
    page = ctx.new_page()
    other = _tabs(page, "/page/main/bob")
    expect(other.locator("h1")).to_have_text("Bob Private")
    sharing_on(page)
    expect(other.locator("h1")).to_have_text("Hidden page")
    expect(other.locator(".top-sharing")).to_have_text("Sharing")
    expect(other.locator("html[data-ready]")).to_have_count(1)
    assert other.asked == ["GET"]
    other.asked.clear()
    with page.expect_navigation():
        page.locator(".top-sharing").click()
    expect(page.locator("html.sharing")).to_have_count(0)
    _kept(other)
    expect(page.locator("html[data-ready]")).to_have_count(1)
    sharing_on(page)
    other.evaluate(SHOWN)
    _kept(other)
    engine.close()


def _a_new_task(tab):
    tab.keyboard.press("c")
    tab.keyboard.press("t")
    title = tab.locator("dialog[open] input[name=title]")
    title.fill("Half a title")
    return lambda: expect(title).to_have_value("Half a title")


def _a_comment(tab):
    tab.locator(".task-item .task-title").first.click()
    tab.get_by_role("button", name="Write a comment…").click()
    task_comment(tab).type("Half a comment")
    expect(tab.locator("dialog[open]")).to_have_count(0)   # beside the list
    return lambda: task_comment(tab).expect_text("Half a comment")


def _a_form(tab):
    field = tab.locator("input[name=current]")
    field.fill("half")
    return lambda: expect(field).to_have_value("half")


def _a_choice(tab):
    tab.locator(".changes-filter-btn").click()
    choice = tab.locator("form select[name=user]")
    choice.select_option(index=1)
    chosen = choice.input_value()
    return lambda: expect(choice).to_have_value(chosen)


def _a_tick(tab):
    tab.locator(".changes-filter-btn").click()
    box = tab.locator("form input[name=watched]")
    box.check()
    return lambda: expect(box).to_be_checked()


def _a_refused_form(tab):
    for name in ("current", "password", "again"):
        tab.locator(f"input[name={name}]").fill("wrong-one")
    with tab.expect_navigation():
        tab.locator("input[name=again]").press("Enter")
    expect(tab.locator("html[data-ready]")).to_have_count(1)
    tab.asked.clear()
    refused = tab.get_by_role("alert").first
    said = refused.inner_text()
    return lambda: expect(refused).to_have_text(said)


@pytest.mark.parametrize("url, begin", [
    ("/page/main/bob", _a_new_task), ("/tasks", _a_comment), ("/password", _a_form), ("/changes", _a_choice), ("/changes", _a_tick),
    ("/password", _a_refused_form)])
def test_a_tab_that_could_lose_something_only_gets_the_bar(page, wiki, monkeypatch, url, begin):
    """Not reloaded, neither when told nor when shown again; what was typed is there."""
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1"), "bob": ("pw", "t2")})
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    assert page.request.post("/api/tasks", data={"title": "Water"}).ok
    wiki.write("main/bob", BOB)
    other = _tabs(page, url)
    still_there = begin(other)
    sharing_on(page)
    _kept(other)
    other.evaluate(SHOWN)
    _kept(other)
    still_there()


def _keys_in_a_new_task(tab):
    for key in "ct":
        tab.keyboard.press(key)
    expect(tab.locator("dialog[open] input[name=title]")).to_be_focused()   # a moment after
    tab.keyboard.type("Half a title")


def _a_press_then_keys(tab):
    tab.mouse.click(*tab.spot)
    expect(tab.locator("dialog[open] input[name=title]")).to_be_focused()
    tab.keyboard.type("Half a title")


def _text_put_in(tab):
    """Without a key: pasted by the mouse, dictated."""
    tab.keyboard.insert_text("Half a title")


# Not the press in WebKit: /tasks asks for the page list as it reloads, and
# Playwright's WebKit now and then loses its network process, the cookies with
# it, over a request a route sees that is cancelled.
@pytest.mark.parametrize("name, url, field, begin", [
    (name, *how) for name in ("chromium", "firefox", "webkit") for how in (
        ("/page/main/bob", "dialog[open] input[name=title]", _keys_in_a_new_task),
        ("/tasks", "dialog[open] input[name=title]", _a_press_then_keys),
        ("/import", "#import-folder", _text_put_in)) if (name, how[0]) != ("webkit", "/tasks")])
def test_typed_before_the_reloads_answer_stops_it(playwright_driver, name, wiki, base_url, url, field, begin):
    """The page takes keys until the answer is there; it follows once that is
    given up."""
    wiki.write("main/bob", BOB)
    engine = getattr(playwright_driver, name).launch()
    ctx = engine.new_context(base_url=base_url)
    _sign_in_tester(ctx)
    page = ctx.new_page()
    other = _tabs(page, url)
    if begin is _a_press_then_keys:
        box = box_of(other.locator("#task-add-btn"), moving=True)
        other.spot = box["x"] + box["width"] / 2, box["y"] + box["height"] / 2
    elif begin is _text_put_in:
        other.locator(field).focus()
    held = _held(other, "**" + url)
    sharing_on(page)
    wait_until(page, lambda: held, settled=False)
    begin(other)   # the keyboard or mouse first: a locator would wait for the page
    held[0].continue_()
    expect(other.locator(field)).to_have_value("Half a title")
    other.clock.run_for(3500)
    page.request.get("/page/main/index")
    assert other.asked == ["GET"]
    expect(other.locator(field)).to_have_value("Half a title")
    assert other.evaluate("sessionStorage.getItem('zone-followed')") is None   # the next load isn't follow's
    other.unroute("**" + url)
    if url == "/import":
        other.locator(field).fill("")
    else:
        other.locator("dialog[open]").get_by_role("button", name="Cancel").first.click()
    other.clock.run_for(1100)
    expect(other.locator(".top-sharing")).to_have_count(1)
    engine.close()


FILE_IN = """type => {
  const files = new DataTransfer();
  files.items.add(new File(['hello'], 'one.txt', { type: 'text/plain' }));
  const text = document.querySelector('.ProseMirror p'), at = text.getBoundingClientRect();
  const how = { bubbles: true, cancelable: true, clientX: at.x + 5, clientY: at.y + 5 };
  text.dispatchEvent(type === 'drop' ? new DragEvent(type, { ...how, dataTransfer: files })
    : type === 'paste' ? new ClipboardEvent(type, { ...how, clipboardData: files }) : new Event(type, how));
}"""


@pytest.mark.parametrize("editor_surface", ["visual"], indirect=True)   # the markdown one's upload is an input at once
@pytest.mark.parametrize("ends", ["click", "drop", "paste", "touchend"])
def test_the_end_of_a_press_begun_before_the_reload_stops_it(page, wiki, editor_surface, ends):
    """What it does (a file sent, a dialog opened) would go with the page, or
    be stopped by the next key."""
    wiki.write("main/board", FRONT_PAGE)
    url = "/tasks" if ends == "click" else "/edit/main/board"
    other = _tabs(page, url)
    if ends == "click":
        other.locator("#task-add-btn").hover()
        other.mouse.down()
    else:
        page_editor(other)
        other.evaluate(NO_FOCUS)
        # Told by the first tab: the page answers no question while its reload is held.
        other.evaluate(f"() => {{ const c = new BroadcastChannel('ends'); c.onmessage = () => {{ ({FILE_IN})('{ends}'); c.postMessage(''); }}; }}")
    other.evaluate("() => { window.still = true; }")
    held = _held(other, "**" + url)
    sharing_on(page)
    wait_until(page, lambda: held, settled=False)
    if ends == "click":
        other.mouse.up()
    else:
        page.evaluate("() => new Promise(done => { const c = new BroadcastChannel('ends'); c.onmessage = done; c.postMessage(''); })")
    held[0].continue_()
    page.request.get("/page/main/index")
    assert other.evaluate("window.still")
    if ends == "click":
        expect(other.locator("dialog[open] input[name=title]")).to_have_count(1)
    elif ends != "touchend":
        wait_until(page, lambda: "[one.txt](_assets/" in wiki.read("main/board"))


@pytest.mark.parametrize("name", ["chromium", "firefox", "webkit"])
def test_a_link_just_followed_isnt_cancelled(playwright_driver, name, wiki, base_url):
    wiki.write("main/bob", BOB + "\nSee [[Team]].\n")
    wiki.write("main/team", "# Team\n")
    engine = getattr(playwright_driver, name).launch()
    ctx = engine.new_context(base_url=base_url)
    _sign_in_tester(ctx)
    page = ctx.new_page()
    other = _tabs(page, "/page/main/bob")
    held = _held(other, "**/page/main/team")
    link = other.locator(".page-content a", has_text="Team")
    other.clock.set_fixed_time(other.evaluate("Date.now()"))   # however slow the machine; timers run
    link.click(no_wait_after=True)
    wait_until(page, lambda: held, settled=False)
    _turned_on_and_heard(page)
    assert other.asked == ["GET"]
    held[0].continue_()
    expect(other.locator("h1")).to_have_text("Team")
    engine.close()


def test_the_sign_in_page_stays_as_it_is(page, wiki, monkeypatch):
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1")})
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    wiki.write("main/bob", BOB)
    other = _tabs(page, "/login")
    expect(other.locator("input[name=username]")).to_have_count(1)
    _turned_on_and_heard(page)
    other.clock.run_for(3500)
    page.request.get("/page/main/index")
    assert other.asked == []
    expect(other.locator("html.sharing")).to_have_count(0)


@pytest.mark.parametrize("url", ["/password", "/changes"])
def test_a_form_filled_in_as_the_scripts_load_counts(page, wiki, url):
    """What was typed before they ran; a box a script then ticked, put back."""
    page.goto("/page/main/index")
    other = _tab(page)
    held = _held(other, "**/js/unsaved.js*")
    other.goto(url, wait_until="commit")
    wait_until(page, lambda: held, settled=False)
    field = other.locator("input[name=current]" if url == "/password" else "form input[name=watched]")
    if url == "/password":
        field.fill("half")
    else:
        field.evaluate("box => document.addEventListener('DOMContentLoaded', () => { box.checked = true; })")
    held[0].continue_()
    expect(other.locator("html[data-ready]")).to_have_count(1)
    if url == "/changes":
        other.locator(".changes-filter-btn").click()
        field.uncheck()
    other.asked.clear()
    sharing_on(page)
    _kept(other)
    if url == "/password":
        expect(field).to_have_value("half")
    else:
        expect(field).not_to_be_checked()


def _typed_not_saved(tab, wiki):
    held = _held(tab, "**/api/save/**")
    page_editor(tab).press("Control+End")
    tab.keyboard.type(" and more")
    tab.clock.run_for(2500)
    wait_until(tab, lambda: held, settled=False)
    return lambda: held[0].continue_()


def _a_failed_save_undone(tab, wiki):
    """It may have been written, as long as the page's question whether it was
    has no answer; the text is the one before it again."""
    for url in ("**/api/save/**", "**/api/page-hash/**"):
        tab.route(url, lambda route: route.fulfill(status=500, body="no"))
    page_editor(tab).press("Control+End")
    tab.keyboard.type("x")
    tab.clock.run_for(2500)
    expect(tab.locator("#save-failed")).to_be_visible()
    tab.keyboard.press("Backspace")
    page_editor(tab).expect_text(FRONT_PAGE)

    def let():
        tab.unroute("**/api/save/**")
        tab.unroute("**/api/page-hash/**")
        tab.keyboard.type("y")
    return let


def _an_open_box(tab, wiki):
    """Typed in, saved; not applied."""
    raw = visual_callout_raw(tab)
    tab.keyboard.type(" Or fall.")
    tab.clock.run_for(2500)
    wait_until(tab, lambda: "Or fall." in wiki.read("main/board"))
    return lambda: raw.press("Escape")


def _an_upload(tab, wiki):
    held = _held(tab, "**/api/upload")
    with tab.expect_file_chooser() as chosen:
        tab.get_by_role("button", name="Attach").first.click()
    chosen.value.set_files([{"name": "one.txt", "mimeType": "text/plain", "buffer": b"hello"}])
    wait_until(tab, lambda: held, settled=False)
    return lambda: held[0].continue_()


def _the_focus(tab, wiki):
    tab.evaluate("document.hasFocus = () => true")
    return lambda: tab.evaluate(NO_FOCUS)


@pytest.mark.parametrize("editor_surface, begin", [
    ("markdown", _typed_not_saved), ("visual", _typed_not_saved), ("markdown", _a_failed_save_undone), ("visual", _an_open_box),
    ("visual", _an_upload), ("markdown", _the_focus)], indirect=["editor_surface"])
def test_an_editor_stays_while_something_is_unsaved(page, wiki, editor_surface, begin):
    """Or while it has the focus; then it is loaded again in sharing mode."""
    wiki.write("main/board", FRONT_PAGE)
    other = _tabs(page, "/edit/main/board")
    page_editor(other)
    other.evaluate(NO_FOCUS)
    over = begin(other, wiki)
    sharing_on(page)
    _kept(other)
    over()
    with other.expect_navigation():
        for _ in range(60):   # the save's next try may be a minute away
            other.clock.run_for(1000)
            page.request.get("/page/main/index")
            if other.asked:
                break
    expect(other.locator(".top-sharing")).to_have_count(1)


@pytest.mark.parametrize("editor_surface", ["markdown", "visual"], indirect=True)
def test_a_saved_editor_without_the_focus_follows(page, wiki, editor_surface):
    wiki.write("main/bob", BOB)
    other = _tabs(page, "/edit/main/bob")
    page_editor(other)
    other.evaluate(NO_FOCUS)
    sharing_on(page)
    _hidden(other)
    assert wiki.read("main/bob") == BOB


def test_an_editor_still_loading_stays(page, wiki, monkeypatch):
    monkeypatch.setattr(settings, "CONFIG_FILE", "editor = visual\n" + settings.CONFIG_FILE)
    wiki.write("main/bob", BOB)
    page.goto("/page/main/index")
    other = _tab(page)
    other.add_init_script(NO_FOCUS)
    held = _held(other, "**/js/visual/surface.js*")
    other.goto("/edit/main/bob", wait_until="commit")
    wait_until(page, lambda: held, settled=False)
    expect(other.locator("html[data-ready]")).to_have_count(1)
    other.asked.clear()
    sharing_on(page)
    _kept(other)
    other.route("**/js/visual/surface.js*", lambda route: route.continue_())   # Firefox may ask again
    for route in held:
        route.continue_()
    expect(other.locator("h1")).to_have_text("Hidden page")   # loaded, it goes at its next look


def test_a_tab_follows_once_its_save_has_ended(page, wiki):
    """Not in the second after its answer either: it is still being read."""
    wiki.write("main/bob", BOB)
    other = _tabs(page, "/page/main/bob")
    held = _held(other, "**/api/toggle-checkbox/**")
    other.locator("article .task-list-item-checkbox").click()
    wait_until(other, lambda: held, settled=False)
    sharing_on(page)
    _kept(other)
    other.clock.pause_at(other.evaluate("Date.now()") + 100)
    with other.expect_response("**/api/toggle-checkbox/**"):
        held[0].continue_()
    other.evaluate(SHOWN)
    other.evaluate("fetch('/api/pages-list').then(r => r.text())")
    assert other.asked == []
    expect(other.locator("h1")).to_have_text("Bob Private")
    other.clock.run_for(1000)
    _hidden(other)
    assert "- [x] Call" in wiki.read("main/bob")


def test_a_tab_whose_form_is_on_its_way_waits_for_the_answer(page, wiki):
    """A reload would give up the answer; that one is rendered for sharing."""
    wiki.write("main/bob", BOB)
    other = _tabs(page, "/page/main/bob")
    held = _held(other, "**/watch")
    other.locator(".page-menu-btn").click()
    other.get_by_role("menuitem", name="Watch", exact=True).click(no_wait_after=True)
    wait_until(page, lambda: held, settled=False)
    _turned_on_and_heard(page)
    assert other.asked == ["POST"]
    held[0].continue_()
    expect(other.locator("h1")).to_have_text("Hidden page")


def test_a_tab_that_signs_out_isnt_stopped(page, wiki, monkeypatch):
    """Held while it posts the texts not saved, before the form is sent."""
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1")})
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    wiki.write("main/bob", BOB)
    other = _tabs(page, "/edit/main/bob")
    other.route("**/api/save/**", lambda route: route.abort())
    page_editor(other).press("Control+End")
    other.keyboard.type(" more")
    other.clock.run_for(2500)
    expect(other.locator("#save-failed")).to_be_visible()
    other.on("dialog", lambda d: d.accept())
    other.goto("/page/main/index")
    other.unroute("**/api/save/**")
    expect(other.locator("html[data-ready]")).to_have_count(1)
    other.asked.clear()
    out = _held(other, "**/logout")
    other.route("**/api/save/**", lambda route: route.fulfill(status=500, body="no"))
    other.evaluate("() => { setTimeout(() => document.querySelector('.menu-signout button').click()) }")   # a click would wait for the page
    wait_until(page, lambda: out, settled=False)
    page.wait_for_timeout(1100)   # the posts are over by then: no save is under way
    _turned_on_and_heard(page)
    assert other.asked == ["POST"]
    out[0].continue_()
    other.wait_for_url(re.compile("/login"))


@pytest.mark.parametrize("end", ["given up", "saved"])
def test_a_tab_follows_once_its_dialog_is_closed(page, wiki, end):
    """On the screen all the time: nothing shows it again."""
    wiki.write("main/bob", BOB)
    other = _tabs(page, "/page/main/bob")
    _a_new_task(other)
    sharing_on(page)
    _kept(other)
    other.locator("dialog[open]").get_by_role("button", name="Save" if end == "saved" else "Cancel").first.click()
    other.clock.run_for(3000)
    _hidden(other)
    assert [t["title"] for t in page.request.get("/api/tasks").json()] == (["Half a title"] if end == "saved" else [])


def test_a_kept_tab_names_no_page_not_for_sharing(page, wiki):
    """The search, open or opened before, and the editor's [[ ask again; [[
    once more as it is typed, had that failed (a stopped reload stops it)."""
    wiki.write("main/bob", BOB)
    other = _tabs(page, "/edit/main/index")
    editor = page_editor(other)
    editor.press("Control+End")
    other.keyboard.type(" [[bo")
    offer, listed = other.locator(".wikilink-ac-item", has_text="bob"), other.locator("#modal-page-list li", has_text="Bob Private")
    expect(offer).to_be_visible()
    other.keyboard.press("Escape")
    other.keyboard.press("Control+p")
    expect(listed).to_be_visible()
    failed = []
    other.route("**/api/pages", lambda route: (failed.append(route), route.abort()), times=1)
    sharing_on(page)
    _kept(other)
    assert len(failed) == 1
    expect(other.locator("#search-modal")).to_be_hidden()
    expect(listed).to_have_count(0)
    with other.expect_response("**/api/pages-list"):
        other.keyboard.press("Control+p")
    other.locator("#modal-filter").fill("index")
    expect(other.locator("#modal-page-list .page-list-item").first).to_be_visible()
    other.locator("#modal-filter").fill("bob")
    expect(other.locator("#modal-page-list .page-list-item")).to_have_count(0)
    other.keyboard.press("Escape")
    expect(other.locator("#search-modal")).to_be_hidden()
    editor.press("Control+End")
    other.clock.run_for(200)   # a list left with the field's focus closes a moment later, one opened since with it
    other.keyboard.type("x]] [[ind")
    expect(other.locator(".wikilink-ac-item").first).to_be_visible()
    for _ in "ind":
        other.keyboard.press("Backspace")
    other.keyboard.type("bo")
    expect(offer).to_have_count(0)


@pytest.mark.parametrize("editor_surface", ["markdown", "visual"], indirect=True)
def test_an_open_list_of_pages_in_a_kept_editor_closes(page, wiki, editor_surface):
    """Without a key; on a private page, where a new page is still offered."""
    plan = layout.own(settings.TEST_USER) + "/plan"
    wiki.write(plan, "# Plan\n")
    wiki.write("main/bob", BOB)
    other = _tabs(page, "/edit/" + plan)
    page_editor(other).press("Control+End")
    other.keyboard.type(" [[bo")
    offer = other.locator(".wikilink-ac-item", has_text="main/bob")
    other.clock.run_for(2500)
    wait_until(other, lambda: "[[bo" in wiki.read(plan))   # the save looks at the list again
    expect(offer.first).to_be_visible()
    sharing_on(page)
    _kept(other)
    expect(offer).to_have_count(0)


def test_lists_of_pages_asked_for_before_the_switch_are_dropped(page, wiki):
    """Answered after it, with the page not for sharing."""
    wiki.write("main/bob", BOB)
    page.goto("/page/main/index")
    other = _tab(page)
    first = {}   # what each list was asked with first, held

    def hold(route):
        if route.request.url in first:
            route.continue_()
        else:
            first[route.request.url] = route
    other.route(re.compile("/api/pages(-list)?$"), hold)
    other.goto("/edit/main/index")
    editor = page_editor(other)
    other.keyboard.press("Control+p")
    wait_until(page, lambda: len(first) == 2, settled=False)
    late = [(route, route.fetch()) for route in first.values()]
    assert all("main/bob" in answer.text() for _, answer in late)
    other.asked.clear()
    with other.expect_response("**/api/pages"):   # asked again, answered first
        sharing_on(page)
    for route, answer in late:
        with other.expect_response(route.request.url) as came:
            route.fulfill(response=answer)
        came.value.finished()
    _kept(other)
    other.keyboard.press("Control+p")
    other.locator("#modal-filter").fill("index")
    expect(other.locator("#modal-page-list .page-list-item").first).to_be_visible()
    other.locator("#modal-filter").fill("bob")
    expect(other.locator("#modal-page-list .page-list-item")).to_have_count(0)
    other.keyboard.press("Escape")
    editor.press("Control+End")
    other.clock.run_for(200)
    other.keyboard.type(" [[ind")
    expect(other.locator(".wikilink-ac-item").first).to_be_visible()
    for _ in "ind":
        other.keyboard.press("Backspace")
    other.keyboard.type("bo")
    expect(other.locator(".wikilink-ac-item", has_text="main/bob")).to_have_count(0)


def test_a_kept_notes_choice_of_pages_goes(page, wiki):
    """Those Append to page… offers, one not for sharing among them."""
    wiki.write("main/bob", BOB)
    made = page.request.post("/api/notes", form={"title": "Milk"})
    assert made.ok, made.text()
    page.goto("/notes")
    other = _tabs(page, page.locator(".notes-list a").first.get_attribute("href"))
    choice = other.locator('#wiki-pages option[value="main/bob"]')
    expect(choice).to_have_count(1)
    _a_new_task(other)
    sharing_on(page)
    _kept(other)
    expect(choice).to_have_count(0)


def test_a_card_open_in_a_kept_tab_closes(page, wiki):
    wiki.write("main/bob", BOB)
    wiki.write("main/team", "# Team\n\nTalk to [[Bob]].\n\n- [ ] Call\n")
    other = _tabs(page, "/page/main/team")
    held = _held(other, "**/api/toggle-checkbox/**")   # what keeps it
    other.locator("article .task-list-item-checkbox").click()
    wait_until(other, lambda: held, settled=False)
    other.locator(".page-content a", has_text="Bob").hover()
    card = other.locator("#link-card")
    expect(card).to_be_visible()
    sharing_on(page)
    expect(card).to_be_hidden()
    _kept(other)


@pytest.mark.parametrize("reloaded", [False, True])
def test_a_page_loading_as_sharing_is_turned_on_follows(page, wiki, reloaded):
    """Rendered before, its scripts not run as the message comes: it looks as
    they run, not once every picture is there."""
    wiki.write("main/bob", BOB + "\n![x](/uploads/slow.png)\n")
    page.goto("/page/main/index")
    other = _tab(page)
    _held(other, "**/uploads/slow.png")
    if reloaded:
        other.goto("/page/main/bob", wait_until="commit")
        expect(other.locator("html[data-ready]")).to_have_count(1)
    held = _held(other, "**/js/followsharing.js*")
    if reloaded:
        other.evaluate("() => { setTimeout(() => location.reload()) }")
        other.clock.run_for(100)
    else:
        other.goto("/page/main/bob", wait_until="commit")
    wait_until(page, lambda: held, settled=False)
    sharing_on(page)
    other.unroute("**/js/followsharing.js*")
    held[0].continue_()
    expect(other.locator("h1")).to_have_text("Hidden page")


def test_a_server_that_ignores_the_cookie_is_asked_once(page, wiki):
    """The bar is there all the same."""
    wiki.write("main/bob", BOB)
    other = _tabs(page, "/page/main/bob")
    plain = page.request.get("/page/main/bob").text()
    other.route("**/page/main/bob", lambda route: route.fulfill(body=plain, content_type="text/html; charset=utf-8"))
    sharing_on(page)
    wait_until(page, lambda: other.asked, settled=False)
    expect(other.locator("html.sharing[data-ready]")).to_have_count(1)
    other.clock.run_for(5000)
    other.evaluate(SHOWN)
    other.evaluate("fetch('/api/pages-list').then(r => r.text())")
    assert other.asked == ["GET"]


@pytest.mark.parametrize("event", ["new Event('visibilitychange')", "Object.assign(new Event('pageshow'), { persisted: true })"])
@pytest.mark.parametrize("channel", ["delete window.BroadcastChannel", "window.BroadcastChannel = class { constructor() { throw new DOMException('no', 'SecurityError'); } }"])
def test_a_tab_that_missed_the_message_follows_when_shown(page, wiki, event, channel):
    """Frozen in the background, or kept for Back, say: nothing told it."""
    wiki.write("main/bob", BOB)
    page.context.add_init_script(channel)
    other = _tabs(page, "/page/main/bob")
    sharing_on(page)
    other.clock.run_for(3000)
    expect(other.locator("html.sharing")).to_have_count(0)
    if "pageshow" in event:   # left by a link just before: no reason to wait now
        other.route("**/page/main/index", lambda route: route.fulfill(status=204))
        other.clock.set_fixed_time(other.evaluate("Date.now()"))
        other.evaluate("() => { setTimeout(() => { location.href = '/page/main/index'; }) }")
        wait_until(page, lambda: other.asked, settled=False)
        other.evaluate("fetch('/api/pages-list').then(r => r.text())")   # the answer is there by its own
    other.evaluate(f"({'window' if 'pageshow' in event else 'document'}).dispatchEvent({event})")
    expect(other.locator("h1")).to_have_text("Hidden page")


def test_a_reload_that_failed_is_tried_again(page, wiki):
    wiki.write("main/bob", BOB)
    other = _tabs(page, "/page/main/bob")
    other.route("**/page/main/bob", lambda route: route.fulfill(status=204) if len(other.asked) == 1 else route.continue_())
    other.clock.pause_at(other.evaluate("Date.now()") + 100)
    sharing_on(page)
    other.clock.run_for(1100)   # the cookie may come after the message
    wait_until(page, lambda: other.asked, settled=False)
    other.clock.run_for(3000)
    page.request.get("/page/main/index")
    assert other.asked == ["GET"]   # it may just take its time
    other.clock.run_for(3000)
    expect(other.locator("h1")).to_have_text("Hidden page")


def test_the_bar_is_there_before_the_reloads_answer(page, wiki):
    wiki.write("main/bob", BOB)
    other = _tabs(page, "/page/main/bob")
    other.evaluate("""() => window.addEventListener('beforeunload', e => {
      if (e.isTrusted) sessionStorage.setItem('zone-test', document.documentElement.className); })""")
    sharing_on(page)
    expect(other.locator("h1")).to_have_text("Hidden page")
    assert "sharing" in other.evaluate("sessionStorage.getItem('zone-test')")


def test_an_untouched_list_of_members_is_not_filled_in(page, wiki):
    """js/rolepick.js writes the field its own way and hides it."""
    assert page.request.post("/spaces", form={"name": "orchard", "title": "Fruit club", "members": ""}).ok
    other = _tabs(page, "/spaces")
    expect(other.locator(".roles-role").first).to_be_attached()
    sharing_on(page)
    expect(other.locator(".top-sharing")).to_have_count(1)
