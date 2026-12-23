"""Sharing mode: for sharing the screen, everything that shows other pages
around the one on screen is hidden; the page itself stays."""

import re

import pytest
from playwright.sync_api import expect

from conftest import make_list
from editor_driver import page_editor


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


def said_in_the_task_app(page):
    """All that a box and its dialogs say, shown now or not: texts,
    tooltips, names for a screen reader, placeholders."""
    return "\n".join(page.evaluate("""() => [...document.querySelectorAll('.tasks-app, .tasks-app *, dialog, dialog *')]
      .filter(el => el.tagName !== 'SCRIPT')
      .flatMap(el => [...[...el.childNodes].filter(n => n.nodeType === 3).map(n => n.data),
        ...['title', 'aria-label', 'placeholder'].map(a => el.getAttribute(a) || '')])"""))


@pytest.mark.parametrize("sharing", [False, True], ids=["off", "on"])
def test_a_box_does_not_name_its_hidden_list_in_sharing_mode(page, wiki, sharing):
    """A list set to Hide when sharing: a page's box shows its tasks, and
    names it nowhere (its line, the open field, a task's dialogs)."""
    make_list(page, "layoffs")
    assert page.request.post("/api/tasks/settings", data={"list": "layoffs", "set": {"noshare": "1"}}).ok
    for title in ("Write letter", "Book room"):
        assert page.request.post("/api/tasks", data={"title": title, "list": "layoffs"}).ok
    wiki.write("main/plan", "# Plan\n\n[[tasks: list=layoffs]]\n")
    page.goto("/page/main/plan?view=open&group=none")
    if sharing:
        sharing_on(page)
    titles = page.locator(".task-item .task-title")
    expect(titles).to_have_count(2)

    def named(where):
        assert ("layoffs" in said_in_the_task_app(page)) is not sharing, where

    named("closed field")
    if sharing:
        expect(page.locator(".tasks-filter-line")).to_be_hidden()
    else:
        expect(page.locator(".tasks-filter-text")).to_have_text("layoffs")
    page.locator(".tasks-filter-btn").click()
    expect(page.locator(".tasks-filter .tag-chip-locked")).to_have_count(0 if sharing else 1)
    page.locator("#task-filter-search").fill("letter")
    expect(titles).to_have_text(["Write letter"])
    named("open field")
    page.keyboard.press("Escape")
    expect(page.locator(".tasks-filter-text")).to_have_text("letter" if sharing else "layoffs letter")
    expect(page.locator(".tasks-filter-text")).to_have_accessible_name(
        "Edit the filter: letter" + ("" if sharing else ". Set by the page: list layoffs"))
    page.locator(".tasks-filter-clear").click()
    expect(titles).to_have_count(2)
    page.locator("#task-add-btn").click()
    expect(page.locator("#task-edit-target")).to_have_text(re.compile(
        r"^Adds to the list \(hidden\): " if sharing else r"^Adds to the list layoffs: "))
    named("a new task")
    page.keyboard.press("Escape")
    expect(page.locator("#task-edit-modal")).to_be_hidden()
    page.locator(".task-title", has_text="Book room").click()
    page.keyboard.press("m")   # Move to a list
    expect(page.locator("dialog[open]")).to_be_visible()
    named("the lists a task can go to")
