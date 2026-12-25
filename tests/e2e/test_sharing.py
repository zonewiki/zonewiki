"""Sharing mode: for sharing the screen, everything that shows other pages
around the one on screen is hidden; the page itself stays."""

import base64
import re
from pathlib import Path

import pytest
from playwright.sync_api import TimeoutError as NothingCame
from playwright.sync_api import expect

from conftest import _sign_in_tester, make_list, say_yes
from editor_driver import page_editor, switch_editor, task_comment, task_notes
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


def said_in_the_task_app(page):
    """All that a box and its dialogs say, shown now or not: texts,
    tooltips, names for a screen reader, placeholders, links."""
    return said_in(page, ".tasks-app, .tasks-app *, dialog, dialog *")


def said_in(page, sel):
    return "\n".join(page.evaluate("""sel => [...document.querySelectorAll(sel)]
      .filter(el => el.tagName !== 'SCRIPT')
      .flatMap(el => [...[...el.childNodes].filter(n => n.nodeType === 3).map(n => n.data),
        ...['title', 'aria-label', 'placeholder', 'href'].map(a => el.getAttribute(a) || '')])""", sel))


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


@pytest.mark.parametrize("url", ["/page/main/all?view=open&group=none", "/tasks?view=open&group=none", "/tasks?view=open&group=list"],
                         ids=["box", "tasks", "by-list"])
@pytest.mark.parametrize("sharing", [False, True], ids=["off", "on"])
def test_every_task_shown_does_not_name_a_hidden_list_in_sharing_mode(page, wiki, sharing, url):
    """Where every task shows, those of a list set to Hide when sharing do
    too, and nothing says the list: not a card, a heading, the dialogs, a
    message or a link's address (the browser shows it under the pointer)."""
    make_list(page, "layoffs")
    make_list(page, "shop")
    assert page.request.post("/api/tasks/settings", data={"list": "layoffs", "set": {"noshare": "1"}}).ok
    for title, fields in {"Write letter": {"list": "layoffs", "recurrence": {"type": "weekly"}, "start_date": "2026-01-05"},
                          "Book room": {"list": "layoffs"}, "Buy milk": {"list": "shop"}}.items():
        made = page.request.post("/api/tasks", data={"title": title, **fields})
        assert made.ok, made.text()
        if "recurrence" in fields:   # the next one's history links to this one
            assert page.request.put(f"/api/tasks/{made.json()['id']}", data={"completed": True}).ok
    wiki.write("main/all", "# All\n\n[[tasks:]]\n")
    page.goto("/tasks")
    if sharing:
        sharing_on(page)
    page.goto(url)
    titles = page.locator(".task-item .task-title")
    expect(titles).to_have_count(3)
    name = "(hidden)" if sharing else "layoffs"

    def named(where):
        said = said_in(page, "body, body *")
        assert ("layoffs" in said) is not sharing, where
        assert "shop" in said, where   # another list is named as ever

    def row(title):
        return page.locator(".task-item", has_text=title)

    if "group=list" in url:
        expect(page.locator(".board-day-label", has_text=name)).to_have_count(1)
    else:
        chip = row("Book room").locator(".task-tag-list")
        expect(chip).to_have_text(name)
        assert (chip.get_attribute("href") is None) is sharing
        assert row("Buy milk").locator(".task-tag-list").get_attribute("href") == "/tasks?list=shop"
    named("the cards")
    page.locator(".tasks-filter-btn").click()
    page.locator("#task-filter-search").fill("letter")
    expect(titles).to_have_text(["Write letter"])
    named("the filter")
    page.keyboard.press("Escape")
    page.locator(".tasks-filter-clear").click()
    expect(titles).to_have_count(3)
    page.locator(".task-title", has_text="Write letter").click()
    page.keyboard.press("Enter")
    expect(page.locator("#task-edit-list")).to_be_visible()
    assert page.locator("#task-edit-list option:checked").inner_text() == name
    expect(page.locator(".task-history-before")).to_have_attribute("href", re.compile("view=closed"))
    named("a task's dialog")
    page.keyboard.press("Escape")
    row("Buy milk").locator(".task-title").click()
    page.keyboard.press("m")   # Move to a list
    expect(page.locator("dialog[open]")).to_be_visible()
    named("Move to a list")
    page.locator("dialog[open] .bulk-list-row", has_text=name).click()
    expect(page.get_by_text(f"1 task moved to list “{name}”")).to_be_visible()
    assert ("layoffs" in said_in(page, "body, body *")) is not sharing, "the message"


def test_a_list_the_page_does_not_know_is_not_named_in_sharing_mode(page, wiki):
    """Made or renamed since the page came: whether it hides isn't known."""
    make_list(page, "shop")
    assert page.request.post("/api/tasks", data={"title": "Buy milk", "list": "shop"}).ok
    page.goto("/tasks")
    sharing_on(page)
    page.goto("/tasks?view=open&group=list")
    expect(page.locator(".board-day-label", has_text="shop")).to_have_count(1)
    make_list(page, "layoffs")
    assert page.request.post("/api/tasks", data={"title": "Book room", "list": "layoffs"}).ok
    page.evaluate("document.dispatchEvent(new Event('visibilitychange'))")
    expect(page.locator(".task-item", has_text="Book room")).to_be_visible(timeout=15000)
    expect(page.locator(".board-day-label", has_text="(hidden)")).to_have_count(1)
    assert "layoffs" not in said_in(page, "body, body *")


def test_the_inbox_is_named_in_sharing_mode(page, wiki):
    """It is no list, and none that hides."""
    assert page.request.post("/api/tasks", data={"title": "Buy milk"}).ok
    wiki.write("main/plan", "# Plan\n\n[[tasks: list=inbox]]\n")
    page.goto("/page/main/plan?view=open&group=none")
    sharing_on(page)
    expect(page.locator(".tasks-filter-text")).to_have_text("Inbox")
    page.locator(".tasks-filter-btn").click()
    expect(page.locator(".tasks-filter .tag-chip-locked .tag-chip-label")).to_have_text("Inbox")


def hidden_list(page):
    """Two lists, layoffs set to Hide when sharing, a task in each."""
    ids = {}
    for name, title in {"layoffs": "Write letter", "shop": "Buy milk"}.items():
        make_list(page, name)
        made = page.request.post("/api/tasks", data={"title": title, "list": name})
        assert made.ok, made.text()
        ids[name] = made.json()["id"]
    assert page.request.post("/api/tasks/settings", data={"list": "layoffs", "set": {"noshare": "1"}}).ok
    return ids


def completes_unnamed(page, field, sharing):
    """The [[task: completion in field offers both tasks, and says the list
    of each but the hidden one's."""
    metas = {}
    for title in ("Write letter", "Buy milk"):
        field.fill("")
        field.press_sequentially("[[task:" + title[:5])
        item = page.locator(".wikilink-ac-item", has_text=title)
        expect(item).to_be_visible()
        metas[title] = item.locator(".wikilink-ac-meta").inner_text()
        field.fill("")
        expect(item).to_be_hidden()
    assert metas == {"Write letter": "(hidden)" if sharing else "layoffs", "Buy milk": "shop"}


@pytest.mark.parametrize("sharing", [False, True], ids=["off", "on"])
def test_the_completion_of_a_task_does_not_name_its_hidden_list(page, wiki, sharing):
    """In a task's notes and a comment, and in the page's editor, both ways
    of writing it."""
    hidden_list(page)
    wiki.write("main/plan", "# Plan\n\nText.\n")
    page.goto("/tasks")
    if sharing:
        sharing_on(page)
    page.goto("/tasks?view=open&group=none")
    page.locator(".task-title", has_text="Buy milk").click()
    page.keyboard.press("Enter")
    # A click on the notes drawn opens their field.
    for field in (task_notes(page), task_comment(page)):
        if not field.locator.is_visible():
            page.get_by_text(re.compile("Add a description|Write a comment")).locator("visible=true").first.click()
        completes_unnamed(page, field.locator, sharing)
    page.goto("/edit/main/plan")
    page_editor(page)
    for to in ("markdown", "visual"):
        if page.locator("#editor-form").get_attribute("data-surface") != to:
            switch_editor(page, to)
        page_editor(page)
        page.keyboard.press("Control+End")
        completes_unnamed(page, page.locator(":focus"), sharing)


def test_a_bulk_change_does_not_name_the_hidden_list_the_tasks_left_for(page, wiki):
    """Someone moved them meanwhile; the message says where they are."""
    ids = hidden_list(page)
    other = page.request.post("/api/tasks", data={"title": "Buy bread", "list": "shop"}).json()["id"]
    page.goto("/tasks")
    sharing_on(page)
    page.goto("/tasks?list=shop&view=open&group=none")
    expect(page.locator(".task-item")).to_have_count(2)
    page.route("**/api/tasks?*", lambda r: r.abort())   # the page doesn't hear of it
    for task in (ids["shop"], other):
        assert page.request.put(f"/api/tasks/{task}", data={"list": "layoffs"}).ok
    page.locator(".task-title", has_text="Buy milk").click()
    page.keyboard.press("Control+a")
    page.keyboard.press("t")
    page.locator("dialog[open] input[type=text]").first.fill("late")
    page.keyboard.press("Enter")
    expect(page.get_by_text("2 tasks saved to list “(hidden)”.")).to_be_visible()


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


# What tells of the lists diary and plum: their names, spaces and members.
TELLING = re.compile(r"diary|plum|orchard|Fruit club|alice|Private /|private/|List \(private|Shared")


def attributes_and_words(page, sel):
    """Every word and every attribute's value of what sel finds, and inside,
    but for those by which a heading By list finds its section: the page's
    source may name a list, the screen (a tooltip, a link's address) not."""
    return "\n".join(page.locator(sel).evaluate_all("""els => els.flatMap(el => [el.textContent,
      ...[el, ...el.querySelectorAll('*')].flatMap(e => [...e.attributes].filter(a => !/^data-(drop-bucket|drop-list|header-tasks|fold|draw-more)$/.test(a.name)).map(a => `${a.name}=${a.value}`))])"""))


@pytest.mark.parametrize("url", ["/page/main/all?view=open&group=none", "/tasks?view=open&group=none", "/tasks?view=open&group=list"],
                         ids=["box", "tasks", "by-list"])
@pytest.mark.parametrize("sharing", [False, True], ids=["off", "on"])
def test_every_task_shown_names_no_spaces_list_in_sharing_mode(spaces_lists, wiki, sharing, url):
    """Cards and By list headings say "(hidden)" for a list of a private or
    made space, and no tooltip or link tells of it; what is opened names it."""
    page = spaces_lists
    wiki.write("main/all", "# All\n\n[[tasks:]]\n")
    page.goto("/tasks")
    if sharing:
        sharing_on(page)
    page.goto(url)
    expect(page.locator(".task-item")).to_have_count(3)
    by_list = "group=list" in url
    said = attributes_and_words(page, ".tasks-list")
    assert "herbs" in said
    if sharing:
        assert not TELLING.search(said), TELLING.search(said)
        expect(page.locator(".board-day-label" if by_list else ".task-tag-list", has_text="(hidden)")).to_have_count(2)
    else:
        for telling in ("Private / diary", "Fruit club / plum", *(() if by_list else ("list=private/diary", "alice"))):
            assert telling in said
    page.locator(".task-title", has_text="Buy salt").click()
    page.keyboard.press("m")   # Move to a list
    page.locator("dialog[open] .bulk-list-row", has_text="Fruit club / plum").click()
    say_yes(page)
    expect(page.get_by_text("1 task moved to list “Fruit club / plum”")).to_be_visible()


def test_a_section_by_list_without_a_name_works_in_sharing_mode(spaces_lists):
    """Its heading folds it, also after a reload, lists what is overdue and
    takes a drop, each heading for its own list."""
    page = spaces_lists
    page.goto("/tasks")
    sharing_on(page)
    page.goto("/tasks?view=open&group=list")
    letter = page.locator(".task-item", has_text="Write letter")
    room = page.locator(".task-item", has_text="Book room")
    heads = page.locator(".board-day-divider", has_text="(hidden)")
    expect(heads).to_have_count(2)   # diary, one's own, stands before plum
    heads.nth(0).locator(".board-day-overdue").click()
    expect(page.get_by_role("menuitem", name="Write letter")).to_be_visible()
    page.keyboard.press("Escape")
    heads.nth(1).locator(".board-day-fold").click()
    expect(room).to_have_count(0)
    page.goto("/tasks?view=open&group=list")
    expect(letter).to_be_visible()
    expect(room).to_have_count(0)
    expect(heads.nth(1).locator(".board-day-fold")).to_have_attribute("aria-expanded", "false")
    letter.drag_to(heads.nth(1))
    say_yes(page)   # diary's readers are bob alone, plum's not
    expect(page.get_by_text("1 task moved to list “(hidden)”")).to_be_visible()   # as the heading reads
    expect(letter).to_have_count(0)
    lists = {t["title"]: t["list"] for t in page.request.get("/api/tasks").json()}
    assert lists["Write letter"] == "orchard/plum"


@pytest.mark.parametrize("ref", ["private/diary", "orchard/plum"])
def test_a_box_names_no_spaces_list_in_sharing_mode(spaces_lists, wiki, ref):
    """A page's box of such a list says it neither on its line nor in the open
    field; the list's own page, opened on purpose, has its name."""
    page = spaces_lists
    wiki.write(layout.own("bob") + "/plan", f"# Plan\n\n[[tasks: list={ref}]]\n")
    url = "/page/" + layout.own("bob") + "/plan?view=open&group=none"
    page.goto(url)
    expect(page.locator(".tasks-filter-text")).to_contain_text(ref.split("/")[1])
    sharing_on(page)
    expect(page.locator(".task-item")).to_have_count(1)
    expect(page.locator(".tasks-filter-line")).to_be_hidden()
    page.locator(".tasks-filter-btn").click()
    expect(page.locator(".tasks-filter .tag-chip-locked")).to_have_count(0)
    page.locator("#task-filter-search").fill("e")
    page.keyboard.press("Escape")
    expect(page.locator(".tasks-filter-text")).to_have_accessible_name("Edit the filter: e")
    said = attributes_and_words(page, ".tasks-filter, .tasks-filter-line, .tasks-list")
    assert not TELLING.search(said), TELLING.search(said)
    page.goto(f"/tasks?list={ref}")
    expect(page.locator("h1")).to_contain_text(ref.split("/")[1])
    page.locator(".tasks-filter-btn").click()
    expect(page.locator(".tasks-filter .tag-chip-locked .tag-chip-label")).to_contain_text(ref.split("/")[1])


def test_a_list_made_while_sharing_is_not_named_on_its_card(spaces_lists):
    """The page has it from the dialog that made it, not from the server."""
    page = spaces_lists
    page.goto("/tasks")
    sharing_on(page)
    page.goto("/tasks?view=open&group=none")
    page.locator(".task-title", has_text="Write letter").click()
    page.keyboard.press("m")
    dialog = page.locator(".bulk-list-modal")
    dialog.get_by_role("button", name="New list…").click()
    dialog.locator("#bulk-list-name").fill("quince")
    dialog.get_by_role("button", name="Create and move").click()
    expect(page.get_by_text(re.compile("moved to the new list “Private / quince”"))).to_be_visible()
    chip = page.locator(".task-item", has_text="Write letter").locator(".task-tag-list")
    expect(chip).to_have_text("(hidden)")
    assert "quince" not in attributes_and_words(page, ".tasks-list")


@pytest.mark.parametrize("count, change, said", [
    (1, "tags", "Saved to list “(hidden)”."), (2, "tags", "2 tasks saved to list “(hidden)”."), (1, "title", "Saved to list “(hidden)”.")])
def test_a_change_names_no_spaces_list_its_task_left_for_in_sharing_mode(spaces_lists, count, change, said):
    """It was moved meanwhile, elsewhere; who changes its tags or title asked
    for no list."""
    page = spaces_lists
    make_list(page, "quince", private=True)
    page.request.post("/api/tasks", data={"title": "Buy bread", "list": "private/diary"})
    ids = [t["id"] for t in page.request.get("/api/tasks").json() if t["title"] in ("Buy bread", "Write letter")[:count]]
    assert len(ids) == count
    page.goto("/tasks")
    sharing_on(page)
    page.goto("/tasks?list=private/diary&view=open&group=none")
    expect(page.locator(".task-item")).to_have_count(2)
    page.route("**/api/tasks?*", lambda r: r.abort())   # the page doesn't hear of it
    for task in ids:
        assert page.request.put(f"/api/tasks/{task}", data={"list": "private/quince"}).ok
    page.locator(".task-title", has_text="Buy bread").click()
    if count == 2:
        page.keyboard.press("Control+a")
    if change == "title":
        page.keyboard.press("Enter")
        page.locator("#task-edit-title").fill("Buy rolls")
        page.keyboard.press("Enter")
    else:
        page.keyboard.press("t")
        page.locator("dialog[open] input[type=text]").first.fill("late")
        page.keyboard.press("Enter")
    expect(page.get_by_text(said)).to_be_visible()


@pytest.mark.parametrize("group", ["none", "list"])
def test_a_spaces_list_made_since_is_not_named_in_sharing_mode(spaces_lists, group):
    """The page heard of its task and not of the list."""
    page = spaces_lists
    page.goto("/tasks")
    sharing_on(page)
    page.goto(f"/tasks?view=open&group={group}")
    expect(page.locator(".task-item")).to_have_count(3)
    make_list(page, "quince", private=True)
    assert page.request.post("/api/tasks", data={"title": "Buy jam", "list": "private/quince"}).ok
    page.evaluate("document.dispatchEvent(new Event('visibilitychange'))")
    expect(page.locator(".task-item", has_text="Buy jam")).to_be_visible(timeout=15000)
    assert not re.search("quince|diary|plum", attributes_and_words(page, ".tasks-list"))
