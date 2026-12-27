"""Sharing mode: for sharing the screen, everything that shows other pages
around the one on screen is hidden; the page itself stays."""

import base64
from pathlib import Path

import pytest
from playwright.sync_api import TimeoutError as NothingCame
from playwright.sync_api import expect

from conftest import _sign_in_tester
from editor_driver import page_editor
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
