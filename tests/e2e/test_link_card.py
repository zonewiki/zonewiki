"""A link's preview card (js/linkcard.js): what it says of a page and of a
task, when it opens and goes, where it stands, and that nothing but a good
answer, still wanted, shows anything."""

import re
from base64 import b64encode
from datetime import date, timedelta

import pytest
from playwright.sync_api import Error as PlaywrightError
from playwright.sync_api import expect

from conftest import LONG_PRESS_MS, TOUCH_PHONE, box_of, has_icon, make_list, settle, still, wait_until
from test_sharing import sharing_on
from tests import layout, settings

ASKED = re.compile(r"/api/page-preview/.*[?&]card=1|/api/tasks/[^/]+/card$")


@pytest.fixture()
def shed(page, wiki):
    """A page that links to two others, open, its clock the test's to move."""
    wiki.write("main/garden/rain-barrel", "# Rain barrel\n\n![a barrel](/x.png)\n\n300 litres, *next* to the shed.\n\n## Overflow\n\nInto the gravel bed.\n")
    wiki.write("main/garden/compost", "# Compost\n\nTwo heaps.\n")
    wiki.write("main/shed", "# Shed\n\nBy the [[garden/rain barrel]], see [[garden/compost]].\n")
    return reading(page, "main/shed")


def reading(page, slug):
    """The page slug open, with every ask for a card kept in page.asked."""
    page.asked = []
    page.on("request", lambda r: page.asked.append(r.url) if ASKED.search(r.url) else None)
    page.clock.install()
    page.goto(f"/page/{slug}")
    still(page)
    return page


def link(page, words):
    return page.locator("article.page-content a", has_text=words).first


def card(page):
    return page.locator("#link-card")


def rest(page, target):
    """The pointer on target for longer than a card takes to open."""
    still(page)
    target.hover()
    page.clock.run_for(400)
    settle(page)   # a request it sent is in page.asked, its answer shown


def tab_to(page, target):
    """The focus moved to target by the Tab key."""
    page.evaluate("""a => { const before = document.createElement('button');
        before.id = 'before'; document.getElementById('before')?.remove();
        a.before(before); before.focus({ preventScroll: true }); }""", target.element_handle())
    page.keyboard.press("Tab")
    expect(target).to_be_focused()


def leave(page):
    page.mouse.move(1, 1)
    page.clock.run_for(250)


def shows_nothing(page, target):
    """The pointer rests on target, its card is asked for and none is shown."""
    before = len(page.asked)
    rest(page, target)
    wait_until(page, lambda: len(page.asked) > before)
    settle(page)
    expect(card(page)).to_be_hidden()


# ── What it says ──────────────────────────────────────────────────────────────

def test_a_page_says_where_it_is_its_title_its_words_and_when_it_changed(shed):
    rest(shed, link(shed, "rain barrel"))
    expect(card(shed).locator(".link-card-title")).to_have_text("Rain barrel")
    expect(card(shed).locator(".link-card-where")).to_have_text(re.compile(r"^.+ / Garden$"))
    expect(card(shed).locator(".link-card-text")).to_have_text("300 litres, next to the shed.")
    expect(card(shed).locator(".link-card-facts")).to_have_text(re.compile("^Changed .+"))


def test_a_page_has_its_spaces_sign_and_a_titles_lock_stays_text(page, wiki, monkeypatch):
    """The sign says who sees the page, whatever its space's title begins
    with; the title goes in as text. The shared one's lock is written in
    its file: from before it was refused there."""
    (wiki.root / ".zone/spaces").mkdir(parents=True, exist_ok=True)
    (wiki.root / layout.member_list("dev")).write_text("title = 🔒 <b>Team</b>\nmembers = bob:owns, alice:writes\n")
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1"), "bob": ("pw", "t2")})
    page.request.post("/login", form={"username": "bob", "password": "pw"})
    assert page.request.post("/spaces", form={"for": "me", "name": "journal", "title": "👥 Mine"}).ok
    pages = {layout.space("dev", "trips/rome"): ("people", "Shared", " 🔒 <b>Team</b> / Trips"),
             layout.private("bob", "journal", "trips/oslo"): ("private", "Private", " 👥 Mine / Trips"),
             layout.own("bob", "trips/bern"): ("private", "", " Private / Trips"),
             "main/trips/wien": (None, None, "The main space / Trips")}
    for slug in pages:
        wiki.write(slug, f"# {slug.split('/')[-1].title()}\n\nWords.\n")
    wiki.write(layout.own("bob", "all"), "# All\n\n" + "".join(f"[{s.split('/')[-1]}](/page/{s})\n\n" for s in pages))
    reading(page, layout.own("bob", "all"))
    for slug, (sign, name, where) in pages.items():
        rest(page, link(page, slug.split("/")[-1]))
        line = card(page).locator(".link-card-where")
        expect(line).to_have_text(where)
        expect(line.locator("b")).to_have_count(0)
        if sign:
            has_icon(line, sign, name)
        else:
            expect(line.locator("svg")).to_have_count(0)
        leave(page)


def test_a_page_with_a_summary_shows_it(page, wiki):
    wiki.write("main/barrel", "---\ntldr: Water for the beds.\n---\n# Barrel\n\n300 litres.\n")
    wiki.write("main/shed", "# Shed\n\n[[barrel]]\n")
    reading(page, "main/shed")
    rest(page, link(page, "barrel"))
    expect(card(page).locator(".link-card-text")).to_have_text("Water for the beds.")


def test_a_link_to_a_section_shows_the_section(page, shed, wiki):
    wiki.write("main/shed", "# Shed\n\n[[garden/rain barrel#Overflow]]\n")
    page.goto("/page/main/shed")
    rest(page, link(page, "Overflow"))
    expect(card(page).locator(".link-card-title")).to_have_text("Rain barrel › Overflow")
    expect(card(page).locator(".link-card-text")).to_have_text("Into the gravel bed.")


def test_a_task_says_its_state_its_list_and_its_date(page, wiki):
    make_list(page, "shop")
    today = date.today().isoformat()
    task = page.request.post("/api/tasks", data={
        "title": "Order screws", "list": "shop", "due_date": today, "description": "A box of 500."}).json()
    wiki.write("main/shed", f"# Shed\n\nNext: [[task:{task['id'][:8]}]]\n")
    reading(page, "main/shed")
    rest(page, link(page, "Order screws"))
    expect(card(page).locator(".link-card-where")).to_have_text("Task, open, in shop")
    expect(card(page).locator(".link-card-title")).to_have_text("Order screws")
    expect(card(page).locator(".link-card-text")).to_have_text("A box of 500.")
    expect(card(page).locator(".link-card-facts")).to_have_text("Due today")
    # Its box ticked, the chip is another element: that has its card too.
    page.locator(".task-ref-check").check()
    expect(page.locator(".task-ref-done")).to_be_visible()
    expect(card(page)).to_be_hidden()
    rest(page, link(page, "Order screws"))
    expect(card(page).locator(".link-card-where")).to_have_text("Task, done, in shop")
    expect(card(page).locator(".link-card-facts")).to_have_text(re.compile("^Done "))


@pytest.mark.parametrize("answer, where, facts", [
    ({"state": "open", "list": "shop", "due": "2026-03-01", "start": "2026-03-04", "comments": 2},
     "Task, open, in shop", "Overdue since Mar 1, Starts today, 2 comments"),
    ({"state": "open", "due": "2026-03-09", "start": "2026-03-05", "comments": 1}, "Task, open", "Due Mar 9, Starts Mar 5, 1 comment"),
    ({"state": "open", "start": "2026-03-01"}, "Task, open", None),
    ({"state": "done", "due": "2026-03-01", "closed": "2026-03-02"}, "Task, done", "Done Mar 2"),
    ({"state": "wontdo", "closed": "2025-12-31"}, "Task, won't do", "Closed Dec 31, 2025"),
], ids=["overdue", "due", "started", "done", "wontdo"])
def test_a_tasks_facts_in_words(page, wiki, answer, where, facts):
    wiki.write("main/shed", "# Shed\n\n[the screws](/tasks?task=0a1b2c3d&view=open)\n")
    page.route("**/api/tasks/0a1b2c3d/card", lambda r: r.fulfill(
        json={"title": "Order screws", "today": "2026-03-04", "comments": 0, **answer}))
    reading(page, "main/shed")
    rest(page, link(page, "the screws"))
    expect(card(page).locator(".link-card-where")).to_have_text(where)
    lines = card(page).locator("> *")
    expect(lines).to_have_text([where, "Order screws"] + ([facts] if facts else []))   # an empty line is left out


@pytest.mark.parametrize("scheme", ["light", "dark"])
def test_a_card_looks_like_what_it_shows(new_page, wiki, scheme):
    """A task's title is in its row's sans, a page's a serif heading; a task's
    deadline has its chip's colour; in dark the card is lighter than the sheet."""
    page = new_page(color_scheme=scheme)
    today = date.today()
    ids = [page.request.post("/api/tasks", data={"title": title, "due_date": due.isoformat()}).json()["id"]
           for title, due in (("Order screws", today - timedelta(days=9)), ("Call Ann", today), ("Paint it", today + timedelta(days=9)))]
    wiki.write("main/barrel", "# Barrel\n\n300 litres.\n")
    wiki.write("main/shed", "# Shed\n\n[[barrel]]\n\n" + "".join(f"Next: [[task:{i[:8]}]]\n\n" for i in ids))
    reading(page, "main/shed")
    style = "(e, name) => getComputedStyle(e)[name]"
    title = card(page).locator(".link-card-title")
    for words, badge in (("Order screws", ".overdue"), ("Call Ann", ".due-today")):
        rest(page, link(page, words))
        assert title.evaluate(style, "fontFamily") == page.locator("body").evaluate(style, "fontFamily")
        assert (title.evaluate(style, "fontSize"), title.evaluate(style, "fontWeight")) == ("16px", "600")
        chip = page.locator(f".task-ref-due{badge}")
        assert card(page).locator(badge).evaluate(style, "color") == chip.evaluate(style, "color")
        leave(page)
    rest(page, link(page, "Paint it"))
    expect(card(page).locator(".link-card-facts")).to_have_text(re.compile("^Due "))
    expect(card(page).locator(".link-card-facts > *")).to_have_count(0)
    leave(page)
    rest(page, link(page, "barrel"))
    assert "Serif" in title.evaluate(style, "fontFamily") and title.evaluate(style, "fontSize") == "24px"
    lighter = pixel(page, card(page), 6, 6) - pixel(page, page.locator("article.page-content"), 1, 1)
    assert lighter >= 24 if scheme == "dark" else lighter == 0


def pixel(page, box, x, y):
    """How light box is x, y from its corner: red, green and blue added up."""
    at = box_of(box)
    shot = page.screenshot(clip={"x": at["x"] + x, "y": at["y"] + y, "width": 1, "height": 1})
    return sum(page.evaluate("""async png => {
        const shown = new Image();
        shown.src = png;
        await shown.decode();
        const ctx = new OffscreenCanvas(1, 1).getContext('2d');
        ctx.drawImage(shown, 0, 0);
        return [...ctx.getImageData(0, 0, 1, 1).data].slice(0, 3); }""", "data:image/png;base64," + b64encode(shot).decode()))


def test_what_the_answer_says_is_text(shed):
    evil = "<img src=x onerror=alert(1)><b id=modal>x</b>"
    shed.route(ASKED, lambda r: r.fulfill(json={
        "title": evil, "where": [evil, "b"], "section": evil, "text": evil, "changed": evil}))
    rest(shed, link(shed, "rain barrel"))
    expect(card(shed).locator("> *")).to_have_text([f"{evil} / b", f"{evil} › {evil}", evil, f"Changed {evil}"])
    expect(card(shed).locator("> * > *")).to_have_count(0)


# ── When it opens and goes ────────────────────────────────────────────────────

def test_it_opens_after_the_pointer_has_rested(shed):
    box = box_of(link(shed, "rain barrel"))
    shed.clock.pause_at(shed.evaluate("Date.now()") + 1000)
    shed.mouse.move(box["x"] + 5, box["y"] + 5)
    shed.clock.run_for(340)
    assert shed.asked == []
    shed.clock.run_for(20)
    wait_until(shed, lambda: len(shed.asked) == 1, settled=False)
    shed.clock.resume()
    expect(card(shed)).to_be_visible()


def test_it_stays_while_the_pointer_is_on_it(shed):
    rest(shed, link(shed, "rain barrel"))
    expect(card(shed)).to_be_visible()
    card(shed).hover()
    shed.clock.run_for(2000)
    expect(card(shed)).to_be_visible()
    leave(shed)
    expect(card(shed)).to_be_hidden()
    rest(shed, link(shed, "rain barrel"))
    expect(card(shed)).to_be_visible()
    rest(shed, link(shed, "compost"))
    expect(card(shed)).to_contain_text("Compost")


def test_escape_closes_it_until_the_pointer_has_left(shed, wiki):
    wiki.write("main/shed", "# Shed\n\n[[garden/rain barrel|the barrel **behind** the shed]]\n")
    shed.goto("/page/main/shed")
    barrel = link(shed, "the barrel")
    rest(shed, barrel.locator("strong"))
    expect(card(shed)).to_be_visible()
    shed.keyboard.press("Escape")
    expect(card(shed)).to_be_hidden()
    box = box_of(barrel)
    shed.mouse.move(box["x"] + 3, box["y"] + box["height"] / 2)   # off the bold word, still on the link
    shed.clock.run_for(1000)
    settle(shed)
    assert len(shed.asked) == 1
    leave(shed)
    rest(shed, barrel)
    expect(card(shed)).to_be_visible()


def test_the_keyboard_opens_it_at_once(page, wiki):
    wiki.write("main/barrel", "# Barrel\n\n300 litres.\n")
    wiki.write("main/shed", "# Shed\n\n[[barrel]]\n\n" + "Boards.\n\n" * 60 + "[the last](/page/main/barrel)\n")
    reading(page, "main/shed")
    for words in ("barrel", "the last"):   # the second is below the fold: Tab scrolls to it
        target = link(page, words)
        tab_to(page, target)
        expect(card(page)).to_be_visible()
        expect(target).to_have_attribute("aria-describedby", "link-card")
        settle(page)   # the scroll's event has come
        expect(card(page)).to_be_visible()
        spot, shown = box_of(target), box_of(card(page))
        assert shown["y"] >= spot["y"] + spot["height"] or shown["y"] + shown["height"] <= spot["y"]
    page.evaluate("window.scrollTo(0, 0)")   # the link leaves the window
    expect(card(page)).to_be_hidden()
    expect(link(page, "the last")).not_to_have_attribute("aria-describedby", "link-card")


def test_a_scroll_closes_what_the_pointer_opened(page, wiki):
    wiki.write("main/barrel", "# Barrel\n")
    wiki.write("main/shed", "# Shed\n\n[[barrel]]\n\n" + "Boards.\n\n" * 60)
    reading(page, "main/shed")
    rest(page, link(page, "barrel"))
    expect(card(page)).to_be_visible()
    page.evaluate("window.scrollBy(0, 5)")
    expect(card(page)).to_be_hidden()


def test_a_click_closes_it_and_its_focus_opens_none(shed):
    shed.evaluate("document.addEventListener('click', e => e.preventDefault())")   # stay on the page
    barrel = link(shed, "rain barrel")
    rest(shed, barrel)
    expect(card(shed)).to_be_visible()
    barrel.click()
    expect(card(shed)).to_be_hidden()
    expect(barrel).to_be_focused()
    shed.clock.run_for(1000)
    settle(shed)
    expect(card(shed)).to_be_hidden()
    assert len(shed.asked) == 1


@pytest.mark.parametrize("change", ["a => a.replaceWith(a.cloneNode(true))", "a => { a.closest('p').hidden = true; }"],
                         ids=["replaced", "folded"])
def test_it_goes_when_the_page_under_it_changed(shed, change):
    barrel = link(shed, "rain barrel")
    rest(shed, barrel)
    expect(card(shed)).to_be_visible()
    card(shed).hover()   # so nothing but the change says that the link is gone
    shed.clock.run_for(1000)
    expect(card(shed)).to_be_visible()
    barrel.evaluate(change)
    expect(card(shed)).to_be_hidden()


def test_a_shortcut_closes_it(shed, wiki):
    wiki.write("main/shed", "# Shed\n\n[[garden/rain barrel]]\n\n## Plan\n\nBoards.\n")
    shed.goto("/page/main/shed")
    tab_to(shed, link(shed, "rain barrel"))
    expect(card(shed)).to_be_visible()
    shed.keyboard.press("p")
    expect(shed.locator(".presentation-overlay")).to_be_visible()
    expect(card(shed)).to_be_hidden()
    shed.keyboard.press("Escape")   # is the slides', not a hidden card's
    expect(shed.locator(".presentation-overlay")).to_have_count(0)


def test_a_shortcut_while_the_ask_is_out_ends_it(shed, wiki):
    wiki.write("main/shed", "# Shed\n\n[[garden/rain barrel]]\n\n## Plan\n\nBoards.\n")
    shed.goto("/page/main/shed")
    held = held_back(shed, "rain-barrel")
    tab_to(shed, link(shed, "rain barrel"))
    wait_until(shed, lambda: held, settled=False)
    shed.keyboard.press("p")
    expect(shed.locator(".presentation-overlay")).to_be_visible()
    let_go(shed, held[0])
    expect(card(shed)).to_be_hidden()
    shed.keyboard.press("Escape")
    expect(shed.locator(".presentation-overlay")).to_have_count(0)


def test_words_can_be_copied_from_it(shed):
    shed.evaluate("document.addEventListener('copy', () => { window.copied = String(getSelection()).trim(); })")
    rest(shed, link(shed, "rain barrel"))
    title = card(shed).locator(".link-card-title")
    title.dblclick(position={"x": 5, "y": 10})
    shed.keyboard.press("Control+c")
    assert shed.evaluate("window.copied") == "Rain"
    expect(card(shed)).to_be_visible()
    shed.evaluate("getSelection().removeAllRanges()")
    shed.keyboard.press("Control+c")   # any other such key closes it
    expect(card(shed)).to_be_hidden()


def test_selecting_text_across_a_link_opens_none(shed):
    box = box_of(link(shed, "rain barrel"))
    shed.mouse.move(box["x"] - 10, box["y"] + 5)
    shed.mouse.down()
    shed.mouse.move(box["x"] + 20, box["y"] + 5, steps=4)
    shed.clock.run_for(1000)
    settle(shed)
    shed.mouse.up()
    assert shed.asked == []


def test_a_button_pressed_on_the_link_stops_it(shed):
    barrel = link(shed, "rain barrel")
    still(shed)
    barrel.hover()
    barrel.click(button="right")   # before it opened
    shed.clock.run_for(1000)
    settle(shed)
    assert shed.asked == []
    leave(shed)
    rest(shed, barrel)
    expect(card(shed)).to_be_visible()
    barrel.click(button="right")
    expect(card(shed)).to_be_hidden()


def test_focus_given_back_opens_none(shed):
    shed.evaluate("document.addEventListener('click', e => e.preventDefault())")   # stay on the page
    barrel = link(shed, "rain barrel")
    barrel.click()
    leave(shed)
    before = len(shed.asked)
    shed.keyboard.press("Control+p")
    expect(shed.locator("#search-modal")).to_be_visible()
    shed.keyboard.press("Escape")
    expect(shed.locator("#search-modal")).to_be_hidden()
    expect(barrel).to_be_focused()
    settle(shed)
    assert len(shed.asked) == before


def test_escape_holds_when_the_window_gives_the_focus_back(shed):
    barrel = link(shed, "rain barrel")
    tab_to(shed, barrel)
    expect(card(shed)).to_be_visible()
    shed.keyboard.press("Escape")
    barrel.evaluate("a => { a.blur(); a.focus({ focusVisible: true }); }")   # as leaving and coming back does
    settle(shed)
    expect(card(shed)).to_be_hidden()
    assert len(shed.asked) == 1


def test_the_links_own_title_waits_under_the_card(page, wiki):
    wiki.write("main/barrel", "# Barrel\n")
    wiki.write("main/shed", '# Shed\n\n[water](/page/main/barrel "By the shed")\n')
    reading(page, "main/shed")
    water = link(page, "water")
    rest(page, water)
    expect(card(page)).to_be_visible()
    assert water.get_attribute("title") is None
    leave(page)
    expect(card(page)).to_be_hidden()
    expect(water).to_have_attribute("title", "By the shed")


# ── Only a good answer, still wanted ──────────────────────────────────────────

def held_back(page, words):
    """The ask for the link with words waits in the list this gives."""
    held = []
    page.route(re.compile(f"/api/page-preview/.*{words}.*card=1"), lambda r: held.append(r))
    return held


def let_go(page, route):
    """The held ask answered, as well as a page that gave it up can be."""
    try:
        route.fulfill(json={"title": "Too late"})
    except PlaywrightError:
        pass
    page.wait_for_timeout(200)


@pytest.mark.parametrize("ms", [0, 300], ids=["just left", "long gone"])
def test_an_answer_after_the_pointer_has_gone_shows_nothing(shed, ms):
    held = held_back(shed, "rain-barrel")
    box = box_of(link(shed, "rain barrel"))
    shed.clock.pause_at(shed.evaluate("Date.now()") + 1000)
    shed.mouse.move(box["x"] + 5, box["y"] + 5)
    shed.clock.run_for(400)
    wait_until(shed, lambda: held, settled=False)
    shed.mouse.move(1, 1)
    if ms:
        shed.clock.run_for(ms)
    let_go(shed, held[0])
    assert not card(shed).is_visible()
    shed.clock.resume()


def test_an_answer_for_the_link_before_shows_nothing(shed):
    held = held_back(shed, "rain-barrel")
    still(shed)
    link(shed, "rain barrel").hover()
    shed.clock.run_for(400)
    wait_until(shed, lambda: held, settled=False)
    link(shed, "compost").hover()
    shed.clock.run_for(400)
    expect(card(shed)).to_contain_text("Compost")
    let_go(shed, held[0])
    expect(card(shed)).to_contain_text("Compost")
    expect(card(shed)).not_to_contain_text("Too late")


def test_an_ask_given_up_takes_no_other_links_card_along(shed):
    held = held_back(shed, "rain-barrel")
    tab_to(shed, link(shed, "rain barrel"))
    wait_until(shed, lambda: held, settled=False)
    link(shed, "compost").hover()   # the focus stays, so only this link's turn ends the other's
    shed.clock.run_for(400)
    expect(card(shed)).to_contain_text("Compost")
    let_go(shed, held[0])
    expect(card(shed)).to_contain_text("Compost")


@pytest.mark.parametrize("answer", [
    {"status": 500, "json": {"title": "Rain barrel"}},
    {"status": 403, "json": {"title": "Rain barrel"}},
    {"body": '{"title": "Rain barrel"}', "content_type": "text/html"},
    {"body": '{"title": ', "content_type": "application/json"},
    {"json": {}}, {"json": None, "body": "null", "content_type": "application/json"},
], ids=["500", "403", "html", "broken", "no title", "null"])
def test_no_good_answer_shows_nothing(shed, answer):
    shed.route(ASKED, lambda r: r.fulfill(**{k: v for k, v in answer.items() if v is not None}))
    shows_nothing(shed, link(shed, "rain barrel"))


def test_signed_out_meanwhile_shows_nothing(shed):
    shed.context.clear_cookies()   # the ask is sent on to the sign-in page
    shows_nothing(shed, link(shed, "rain barrel"))


def test_a_page_not_there_and_one_not_theirs_look_the_same(page, wiki, monkeypatch):
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1"), "bob": ("pw", "t2")})
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    wiki.write("~/bob/home/diary", "# Diary\n\nBob's own.\n")
    wiki.write("main/shed", "# Shed\n\n[one](/page/~/bob/home/diary) [two](/page/~/bob/home/nothing) [[Nothing here]]\n")
    reading(page, "main/shed")
    seen = []
    for words in ("one", "two"):
        shows_nothing(page, link(page, words))
        seen.append(page.evaluate("document.body.outerHTML"))
        leave(page)
    assert seen[0] == seen[1]
    asked = len(page.asked)
    rest(page, link(page, "Nothing here"))   # a missing wikilink isn't even asked about
    settle(page)
    assert len(page.asked) == asked


def test_a_page_taken_away_between_two_hovers_shows_nothing(shed, wiki):
    rest(shed, link(shed, "rain barrel"))
    expect(card(shed)).to_be_visible()
    leave(shed)
    (wiki.root / "main/garden/rain-barrel.md").unlink()
    shows_nothing(shed, link(shed, "rain barrel"))


# ── Where it stands ───────────────────────────────────────────────────────────

def inside(page):
    shown, size = box_of(card(page)), page.viewport_size
    assert shown["x"] >= 8 and shown["y"] >= 8, shown
    assert shown["x"] + shown["width"] <= size["width"] - 8, shown
    assert shown["y"] + shown["height"] <= size["height"] - 8, shown
    return shown


def test_it_stands_inside_the_window(new_page, wiki):
    wiki.write("main/barrel", "# Barrel\n")
    wiki.write("main/shed", "# Shed\n\n" + "Boards.\n\n" * 60
               + "Water for the beds by the shed, all summer long, comes [from the barrel](/page/main/barrel)\n\n" + "Boards.\n\n" * 60)
    page = new_page(viewport={"width": 788, "height": 500})
    reading(page, "main/shed")
    target = link(page, "from the barrel")
    target.evaluate("a => window.scrollBy(0, a.getBoundingClientRect().bottom - innerHeight + 30)")
    rest(page, target)
    expect(card(page)).to_be_visible()
    shown = inside(page)
    spot = box_of(target)
    assert shown["y"] + shown["height"] <= spot["y"]   # above: below is no room
    assert shown["x"] < spot["x"]   # moved left: it would stand out at the right


def test_a_wrapped_links_card_stands_by_the_line_pointed_at(new_page, wiki):
    wiki.write("main/barrel", "# Barrel\n")
    wiki.write("main/shed", f"# Shed\n\n[{'the barrel by the shed ' * 6}](/page/main/barrel)\n")
    page = new_page(viewport={"width": 420, "height": 800})
    reading(page, "main/shed")
    second = link(page, "the barrel").evaluate("a => { const r = a.getClientRects()[1]; return { x: r.x, y: r.y, bottom: r.bottom }; }")
    page.mouse.move(second["x"] + 20, (second["y"] + second["bottom"]) / 2)
    page.clock.run_for(400)
    expect(card(page)).to_be_visible()
    assert abs(inside(page)["y"] - second["bottom"] - 8) < 1


@pytest.mark.parametrize("y", [120, 260, 300, 340, 480])
def test_a_long_card_leaves_its_link_free(new_page, wiki, y):
    wiki.write("main/barrel", "# Barrel\n")
    wiki.write("main/shed", "# Shed\n\n" + "Boards.\n\n" * 60 + "[from the barrel](/page/main/barrel)\n\n" + "Boards.\n\n" * 60)
    page = new_page(viewport={"width": 1366, "height": 600})
    page.route(ASKED, lambda r: r.fulfill(json={
        "title": "The barrel by the shed and all it waters", "where": ["Garden"], "changed": "just now", "text": "Water it. " * 30}))
    reading(page, "main/shed")
    target = link(page, "from the barrel")
    target.evaluate("(a, y) => window.scrollBy(0, a.getBoundingClientRect().top - y)", y)
    rest(page, target)
    expect(card(page)).to_be_visible()
    inside(page)
    spot = box_of(target)
    at = [spot["x"] + spot["width"] / 2, spot["y"] + spot["height"] / 2]
    assert page.evaluate("at => document.elementFromPoint(...at).textContent", at) == "from the barrel"
    # Its last line is all there: the words gave way, not the facts.
    facts, shown = box_of(card(page).locator(".link-card-facts")), box_of(card(page))
    assert facts["y"] + facts["height"] <= shown["y"] + shown["height"]


def test_code_in_a_wrapped_link_is_not_covered(new_page, wiki):
    wiki.write("main/barrel", "# Barrel\n")
    wiki.write("main/shed", f"# Shed\n\n[{'the barrel by the shed ' * 3}`tap` and more](/page/main/barrel)\n")
    page = new_page(viewport={"width": 420, "height": 800})
    reading(page, "main/shed")
    code = box_of(link(page, "the barrel").locator("code"))
    page.mouse.move(code["x"] + 5, code["y"] + 1)   # its box is taller than the link's line
    page.clock.run_for(400)
    expect(card(page)).to_be_visible()
    assert box_of(card(page))["y"] >= code["y"] + code["height"]


def test_it_is_not_on_paper(shed):
    rest(shed, link(shed, "rain barrel"))
    expect(card(shed)).to_be_visible()
    shed.emulate_media(media="print")
    assert card(shed).evaluate("e => getComputedStyle(e).display") == "none"


# ── Where there is none ───────────────────────────────────────────────────────

def test_a_tap_opens_the_page_and_no_card(new_page, wiki):
    wiki.write("main/barrel", "# Barrel\n")
    wiki.write("main/shed", "# Shed\n\n[[barrel]]\n")
    phone = new_page(**TOUCH_PHONE)
    reading(phone, "main/shed")
    box = box_of(link(phone, "barrel"))
    cdp = phone.context.new_cdp_session(phone)   # a finger held on the link first
    cdp.send("Input.dispatchTouchEvent", {"type": "touchStart", "touchPoints": [{"x": box["x"] + 5, "y": box["y"] + 5}]})
    phone.wait_for_timeout(LONG_PRESS_MS)
    phone.clock.run_for(1000)
    settle(phone)
    assert phone.asked == []
    cdp.send("Input.dispatchTouchEvent", {"type": "touchCancel", "touchPoints": []})
    link(phone, "barrel").tap()
    phone.wait_for_url("**/page/main/barrel")
    assert phone.asked == []


def test_a_pointer_that_touches_opens_none(page, wiki):
    wiki.write("main/barrel", "# Barrel\n")
    wiki.write("main/shed", "# Shed\n\n[[barrel]]\n")
    page.add_init_script("window.addEventListener('pointerover', e => "
                         "Object.defineProperty(e, 'pointerType', { value: window.kind || 'touch' }), true)")
    reading(page, "main/shed")
    rest(page, link(page, "barrel"))
    assert page.asked == []
    leave(page)
    page.evaluate("window.kind = 'mouse'")   # the same move by a mouse has one
    rest(page, link(page, "barrel"))
    assert len(page.asked) == 1


def test_links_without_a_card(page, wiki):
    wiki.write("main/barrel", "# Barrel\n\n[[shed#Plan]]\n")
    page.request.post("/api/tasks", data={"title": "Ship [[/main/shed#Plan]] and [[/main/barrel]]"})
    wiki.write("main/shed", "# Shed\n\n[here](#plan) [self](/page/main/shed#plan) [all tasks](/tasks) "
               "[elsewhere](https://example.org/tasks?task=0a1b2c3d) [there](https://example.org/page/main/barrel) "
               "<a href=\"http://[x\">broken</a>\n\n## Plan\n\n[[barrel]]\n")
    reading(page, "main/shed")
    for words in ("here", "self", "all tasks", "elsewhere", "there", "broken"):
        rest(page, link(page, words))
    page.locator(".section-tasks summary").click()
    rest(page, page.locator(".section-tasks a").first)
    assert page.asked == []
    rest(page, page.locator("article.page-content p a", has_text="barrel"))   # and one that has
    expect(card(page)).to_be_visible()


def test_no_card_in_sharing_mode(shed):
    sharing_on(shed)
    rest(shed, link(shed, "rain barrel"))
    settle(shed)
    assert shed.asked == []


def test_no_card_in_the_editors_preview(page, wiki):
    wiki.write("main/barrel", "# Barrel\n")
    wiki.write("main/shed", "# Shed\n\n[[barrel]]\n")
    reading(page, "main/shed")
    page.goto("/edit/main/shed")
    rest(page, page.locator("#editor-preview a.wikilink"))
    settle(page)
    assert page.asked == []
