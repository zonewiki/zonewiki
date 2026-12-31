"""Tasks filter field, commit link, phone editor menu, card swipes, checkbox undo."""

import re
import json
from datetime import date, timedelta

import pytest
from playwright.sync_api import expect

from conftest import TOUCH_PHONE, box_of, card, filter_field, make_list, quick_touch, settle, still, today_tabs, wait_until
from editor_driver import composed_key, is_done, page_editor
from test_visual_editor import visual_editor_default, visual_editor_open
from tests import layout, settings


def titles(page):
    return page.locator(".task-item .task-title").all_text_contents()


def task(page, title):
    return next(t for t in page.request.get("/api/tasks").json() if t["title"] == title)


def seed_tasks(page, wiki, embed="[[tasks:]]"):
    for title, tags in (("Fix bug", "work"), ("Buy milk", "home"), ("Fix fence", "home,work")):
        page.request.post("/api/tasks", data={"title": title, "tags": tags})
    wiki.write("main/tasks", f"# Tasks\n\n{embed}\n")
    page.goto("/page/main/tasks?view=open&group=none")


# ── 4. One filter field: text plus #tags ─────────────────────────────────────

def filter_chips(page):
    """The filter field's chips (completed tag words), as their labels."""
    return page.locator(".tasks-filter .tag-chip-label")


def tag_chips(page):
    """The edit modal Tags field's chips."""
    return page.locator("#task-edit-modal .tag-chip-label")


def test_tag_suggestions_after_free_text(page, wiki):
    # Regression: suggestions came only from tasks matching the whole rest of
    # the field, text included, so "some text #ho" (text matching no task yet)
    # suggested nothing. Free text no longer narrows the suggestions.
    seed_tasks(page, wiki)
    field = filter_field(page)
    field.click()
    field.press_sequentially("some text #ho")
    expect(page.locator(".wikilink-ac-item")).to_have_text(["#home"])
    field.press("Enter")
    expect(filter_chips(page)).to_have_text(["#home"])
    expect(field).to_have_value("some text ")
    # Other tag words still narrow them: with #home set, only #work remains
    # (it co-occurs with home), and home itself isn't offered twice.
    field.press_sequentially("#")
    expect(page.locator(".wikilink-ac-item")).to_have_text(["#work"])


def test_hash_key_starts_a_tag_word(page, wiki):
    seed_tasks(page, wiki)
    page.locator("body").click(position={"x": 5, "y": 5})
    page.keyboard.press("#")
    field = filter_field(page)
    expect(field).to_be_focused()
    expect(field).to_have_value("#")


def test_filter_field_clear_button(page, wiki):
    # An × at the field's end while it holds text or a chip of the viewer's:
    # it empties the field, keeps the page's own chips and the focus.
    seed_tasks(page, wiki, "[[tasks: tag=work]]")
    field = filter_field(page)
    clear = page.locator(".tasks-filter .chip-input-clear")
    expect(filter_chips(page)).to_have_text(["#work"])
    expect(clear).to_be_hidden()               # only the page's chip: nothing to clear
    assert "@name" in field.get_attribute("title")       # with users: '@' names a person
    assert "!high" in field.get_attribute("title")
    field.click()
    field.press_sequentially("#ho")
    field.press("Enter")                       # a chip of the viewer's
    expect(filter_chips(page)).to_have_text(["#work", "#home"])
    expect(clear).to_be_visible()
    field.press_sequentially("fence")
    expect(page.locator(".task-item .task-title")).to_have_text(["Fix fence"])
    clear.click()
    expect(filter_chips(page)).to_have_text(["#work"])
    expect(field).to_have_value("")
    expect(field).to_be_focused()
    expect(clear).to_be_hidden()
    expect(page.locator(".task-item")).to_have_count(2)
    field.press_sequentially("bug")            # text alone shows it too
    expect(clear).to_be_visible()
    clear.click()
    expect(page.locator(".task-item")).to_have_count(2)


def test_embed_tag_param_lands_in_filter_field(page, wiki):
    seed_tasks(page, wiki, "[[tasks: tag=home,work]]")
    expect(filter_chips(page)).to_have_text(["#home", "#work"])
    expect(page.locator("#task-filter-search")).to_have_value("")
    expect(page.locator(".task-item .task-title")).to_have_text(["Fix fence"])


def test_new_task_takes_tags_from_filter(page, wiki):
    seed_tasks(page, wiki)
    filter_field(page).fill("#work|home #urgent text")
    page.get_by_role("button", name="New task").click()
    # Only unambiguous (single-tag) words become default tags.
    expect(tag_chips(page)).to_have_text(["#urgent"])
    expect(page.locator("#task-edit-tags")).to_have_value("")


# ── 5. Commit as a word on the "Changed …" line ──────────────────────────────

def test_commit_link_shares_the_changed_line_on_phone(new_page, wiki):
    wiki.write("main/draft", "# Draft\n\nNot committed.\n")
    phone = new_page(**TOUCH_PHONE)
    phone.goto("/page/main/draft")
    still(phone)
    meta = box_of(phone.locator(".page-changed"))
    link = box_of(phone.locator(".commit-link"))
    assert abs((link["y"] + link["height"] / 2) - (meta["y"] + meta["height"] / 2)) < 6


# ── 6. The editor's ⋯: the switch, Rename…, Delete… ─────────────────────────

def test_the_editor_menu_holds_the_switch_rename_and_delete(new_page, wiki):
    wiki.write("main/notes", "# Notes\n")
    phone = new_page(**TOUCH_PHONE)
    phone.goto("/edit/main/notes")
    bar = phone.locator(".page-header-actions")
    assert bar.evaluate("el => el.scrollWidth <= el.clientWidth")
    # A phone's Preview and Done are an eye and a check mark, named for a screen reader.
    assert bar.get_by_role("button").evaluate_all("bs => bs.map(b => b.ariaLabel)") == ["Preview", "Done", "More actions"]
    expect(bar.get_by_role("button", name="Done").locator(".btn-word")).to_be_hidden()
    expect(bar.get_by_role("button", name="Done").locator("svg")).to_be_visible()
    expect(bar.get_by_role("button", name="Preview").locator("svg")).to_be_visible()
    more = bar.locator(".page-menu-btn")
    more.tap()
    expect(more).to_have_attribute("aria-expanded", "true")
    expect(phone.locator("#page-menu [role=menuitem]:visible")).to_have_text(
        ["On this page", "Edit visually", "Rename…", "Delete…"])
    phone.get_by_role("menuitem", name="Rename…").tap()
    expect(phone.locator("#page-rename-dialog")).to_be_visible()
    expect(phone.locator("#page-menu")).to_be_hidden()
    phone.locator("#page-rename-cancel").tap()
    expect(phone.locator("#page-rename-dialog")).to_be_hidden()
    expect(phone).to_have_url(re.compile(r"/edit/main/notes$"))


def editor_menu_item(page, name):
    """Opens the editor's ⋯ and presses its item name."""
    page.locator(".edit-bar .page-menu-btn").click()
    page.get_by_role("menuitem", name=name).click()


def test_a_rename_from_the_editor_takes_the_unsaved_text_and_stays_in_it(page, wiki):
    wiki.write("main/notes", "# Notes\n\nOld.\n")
    page.goto("/edit/main/notes")
    editor = page_editor(page)
    editor.caret_after("Old.")
    editor.type(" Typed.")   # no auto-save yet: it waits 2 s
    editor_menu_item(page, "Rename…")
    page.locator("#page-rename-input").fill("main/jottings")
    page.locator("#page-rename-dialog").get_by_role("button", name="Rename").click()
    page.wait_for_url("**/edit/main/jottings")
    page_editor(page).expect_text("# Notes\n\nOld. Typed.\n")
    assert wiki.read("main/jottings") == "# Notes\n\nOld. Typed.\n"


def test_done_pressed_while_a_renames_save_is_out_goes_first(page, wiki):
    """Ctrl+S under the dialog: Done's save is on its way to the old name, so
    the rename isn't posted beside it."""
    wiki.write("main/notes", "# Notes\n\nOld.\n")
    page.goto("/edit/main/notes")
    editor = page_editor(page)
    editor.caret_after("Old.")
    editor.type(" Typed.")
    saves, renames = [], []
    page.route("**/api/save/main/notes", lambda route: saves.append(route))
    page.route("**/rename/main/notes", lambda route: (renames.append(route), route.fulfill(status=204)))
    editor_menu_item(page, "Rename…")
    page.locator("#page-rename-input").fill("main/jottings")
    page.locator("#page-rename-dialog").get_by_role("button", name="Rename").click()
    wait_until(page, lambda: len(saves) == 1, settled=False)
    page.keyboard.press("Control+s")
    expect(page.locator("#editor-textarea")).to_have_js_property("readOnly", True)
    saves[0].continue_()
    wait_until(page, lambda: len(saves) == 2, settled=False)
    assert is_done(saves[1].request)
    page.wait_for_timeout(200)   # the dialog's turn after its save
    assert not renames
    saves[1].continue_()
    page.wait_for_url("**/page/main/notes")
    assert wiki.read("main/notes") == "# Notes\n\nOld. Typed.\n"


@pytest.mark.parametrize("answered", [True, False], ids=["answered", "failed"])
@pytest.mark.parametrize("name", ["Rename", "Delete"])
def test_back_to_the_editor_after_a_rename_or_delete_loads_what_is_there(page, wiki, name, answered):
    """The post out, the editor takes no text; back in it out of the
    back/forward cache it is loaded again: usable, with what was typed, where
    the post failed, else never making the page again under its old name."""
    wiki.write("main/notes", "# Notes\n\nOld.\n")
    page.goto("/edit/main/notes")
    editor = page_editor(page)
    editor.caret_after("Old.")
    editor.type(" Typed.")
    editor_menu_item(page, f"{name}…")
    if name == "Rename":
        page.locator("#page-rename-input").fill("main/jottings")

    def post(route):
        if answered:
            assert route.fetch(max_redirects=0).status in (302, 303)
        route.fulfill(status=204)      # the page stays, as one in the cache does
    page.route(f"**/{name.lower()}/main/notes", post)
    dialog = page.locator(f"#page-{name.lower()}-dialog")
    with page.expect_response(f"**/{name.lower()}/main/notes"):
        dialog.get_by_role("button", name=name).click()
    expect(page.locator("#editor-textarea")).to_have_js_property("readOnly", True)
    dialog.get_by_role("button", name="Cancel").click()
    expect(page.locator("#editor-note")).to_contain_text("reload the page")
    with page.expect_event("load"):
        page.evaluate("dispatchEvent(new PageTransitionEvent('pageshow', { persisted: true }))")
    settle(page)
    if answered:
        assert not (wiki.root / "main/notes.md").exists()
        expect(page.locator("body")).not_to_contain_text("Typed.")
    else:
        editor = page_editor(page)
        editor.expect_text("# Notes\n\nOld. Typed.\n")
        editor.caret_after("Typed.")
        editor.type(" More.")
        wait_until(page, lambda: "Typed. More." in wiki.read("main/notes"))


def test_a_refused_rename_comes_back_to_the_editor_with_its_dialog(page, wiki):
    wiki.write("main/notes", "# Notes\n")
    wiki.write("main/taken", "# Taken\n")
    page.goto("/edit/main/notes")
    page_editor(page)
    editor_menu_item(page, "Rename…")
    page.locator("#page-rename-input").fill("main/taken")
    page.locator("#page-rename-dialog").get_by_role("button", name="Rename").click()
    page.wait_for_url("**/edit/main/notes")
    dialog = page.locator("#page-rename-dialog")
    expect(dialog).to_be_visible()
    expect(dialog.locator(".rename-error")).to_contain_text("already exists")
    page.locator("#page-rename-cancel").click()
    expect(dialog).to_be_hidden()
    page_editor(page).expect_text("# Notes\n")


def test_a_delete_from_the_editor_saves_the_text_first(page, wiki):
    wiki.write("main/notes", "# Notes\n\nOld.\n")
    page.goto("/edit/main/notes")
    editor = page_editor(page)
    editor.caret_after("Old.")
    editor.type(" Typed.")
    editor_menu_item(page, "Delete…")
    page.locator("#page-delete-dialog").get_by_role("button", name="Delete").click()
    page.wait_for_url(lambda url: "/edit/main/notes" not in url)
    assert not (wiki.root / "main/notes.md").exists()
    # The text deleted is the one typed: history has it.
    assert "Old. Typed." in wiki.git("log", "-p", "--all", "--", "notes.md")


def test_a_page_deleted_with_no_page_visited_before_leads_home(page, wiki):
    """Nothing to go back to in this tab: the wiki's home, in main/."""
    wiki.write("main/only", "# Only\n")
    page.goto("/page/main/only")
    page.locator(".page-menu-btn").first.click()
    page.get_by_role("menuitem", name="Delete…").click()
    page.locator("#page-delete-dialog").get_by_role("button", name="Delete").click()
    page.wait_for_url("**/page/main/index")
    expect(page.locator(".page-header h1")).to_have_text("Home")


LEAVING = [("Rename…", "Rename", "/rename/"), ("Delete…", "Delete", "/delete/")]


def leave_with_text_typed(page, wiki, item, button, held=None, saves=None):
    """The editor of notes with " Typed." not saved yet, item's dialog
    opened from its ⋯ and its button pressed. held: the auto-save is held
    back (its routes go there); saves: the auto-save answers that.
    Returns the rename and delete POSTs the page sends."""
    wiki.write("main/notes", "# Notes\n\nOld.\n")
    posts = []
    page.on("request", lambda r: posts.append(r.url) if r.method == "POST" and ("/rename/" in r.url or "/delete/" in r.url) else None)
    if held is not None:
        page.route("**/api/save/main/**", lambda r: held.append(r))
    if saves is not None:
        page.route("**/api/save/main/**", lambda r: r.fulfill(**saves))
    page.goto("/edit/main/notes")
    editor = page_editor(page)
    editor.caret_after("Old.")
    editor.type(" Typed.")
    editor_menu_item(page, item)
    if item == "Rename…":
        page.locator("#page-rename-input").fill("main/jottings")
    dialog = page.get_by_role("dialog")
    dialog.get_by_role("button", name=button, exact=True).click()
    return posts


@pytest.mark.parametrize("item,button,_", LEAVING)
def test_a_rename_or_delete_cancelled_while_the_text_saves_is_not_sent(page, wiki, item, button, _):
    held = []
    posts = leave_with_text_typed(page, wiki, item, button, held=held)
    wait_until(page, lambda: held, settled=False)
    page.get_by_role("dialog").get_by_role("button", name="Cancel").click()
    held[0].continue_()
    wait_until(page, lambda: "Typed." in wiki.read("main/notes"))
    page.wait_for_timeout(300)
    assert posts == []
    expect(page).to_have_url(re.compile(r"/edit/main/notes$"))
    assert not (wiki.root / "main/jottings.md").exists()


@pytest.mark.parametrize("item,button,_", LEAVING)
def test_a_rename_or_delete_is_not_sent_when_the_text_fails_to_save(page, wiki, item, button, _):
    posts = leave_with_text_typed(page, wiki, item, button, saves={"status": 500, "body": "down"})
    expect(page.locator("#editor-note")).to_contain_text("isn’t saved")
    expect(page.get_by_role("dialog")).to_be_hidden()
    page.wait_for_timeout(300)
    assert posts == []
    expect(page).to_have_url(re.compile(r"/edit/main/notes$"))
    assert wiki.read("main/notes") == "# Notes\n\nOld.\n"
    assert not (wiki.root / "main/jottings.md").exists()


def test_ctrl_delete_in_the_editor_deletes_a_word_not_the_page(page, wiki):
    wiki.write("main/notes", "# Notes\n\nOne two.\n")
    page.goto("/edit/main/notes")
    editor = page_editor(page)
    editor.caret_after("One ")
    editor.press("Control+Delete")
    editor.expect_text("# Notes\n\nOne .\n")
    expect(page.locator("#page-delete-dialog")).to_be_hidden()


# ── 7a. Swipe a card: in and out of Focus ─────────────────────────────────────

def swipe(page, locator, dx, dy=0, steps=8, release=True):
    cdp = page.context.new_cdp_session(page)
    expect(locator).to_be_visible()   # drawn again after a write: no box until it is back
    b = box_of(locator)
    x0, y0 = b["x"] + b["width"] / 2, b["y"] + b["height"] / 2

    def send(kind, points):
        cdp.send("Input.dispatchTouchEvent", {"type": kind, "touchPoints": points})

    quick_touch(page, cdp, (x0, y0), (x0 + dx / steps, y0 + dy / steps))
    page.wait_for_timeout(16)
    for i in range(2, steps + 1):
        send("touchMove", [{"x": x0 + dx * i / steps, "y": y0 + dy * i / steps}])
        page.wait_for_timeout(16)
    if release:
        send("touchEnd", [])
    return send


def phone_tasks(new_page, wiki, view="open", **fields):
    phone = new_page(**TOUCH_PHONE)
    if view == "focus":
        today_tabs(phone)   # All tasks has Open alone until a set is saved
    phone.request.post("/api/tasks", data={"title": "Water plants", **fields})
    wiki.write("main/tasks", "# Tasks\n\n[[tasks:]]\n")
    # The views by what they showed before 2026-11's names: open the one list, plan the board, focus Today.
    phone.goto("/tasks?view=" + {"open": "open&group=none", "plan": "open&group=day", "focus": "today"}[view])
    return phone


def today():
    # Asked when it is needed, not once for the file: a run may pass midnight.
    return date.today().isoformat()


def next_week():
    return (date.today() + timedelta(days=7)).isoformat()


def test_swipe_right_on_open_starts_today(new_page, wiki):
    phone = phone_tasks(new_page, wiki)
    c = card(phone, "Water plants")
    send = swipe(phone, c, 200, release=False)
    expect(c).to_have_class(re.compile(r"\btask-swipe-armed\b"))
    assert c.get_attribute("data-swipe-label") == "Start today"
    send("touchEnd", [])
    wait_until(phone, lambda: task(phone, "Water plants")["start_date"] == today())
    expect(phone.locator(".task-undo-toast")).to_contain_text("Starts")
    expect(phone.locator("#task-edit-modal")).to_be_hidden()   # not also a tap


def test_swipe_left_on_open_does_nothing(new_page, wiki):
    day = next_week()
    phone = phone_tasks(new_page, wiki, start_date=day)
    c = card(phone, "Water plants")
    send = swipe(phone, c, -200, release=False)
    assert c.evaluate("el => el.style.transform") in ("", "translateX(0px)")
    expect(c).not_to_have_class(re.compile(r"\btask-swipe-armed\b"))
    send("touchEnd", [])
    phone.wait_for_timeout(300)
    assert task(phone, "Water plants")["start_date"] == day


def test_swipe_right_on_open_task_already_in_focus_does_nothing(new_page, wiki):
    phone = phone_tasks(new_page, wiki, start_date=(date.today() - timedelta(days=3)).isoformat())
    c = card(phone, "Water plants")
    send = swipe(phone, c, 200, release=False)
    expect(c).not_to_have_class(re.compile(r"\btask-swipe-armed\b"))
    send("touchEnd", [])
    phone.wait_for_timeout(300)
    assert task(phone, "Water plants")["start_date"] != today()


def test_swipe_right_on_plan_commits_carried_over_task_again(new_page, wiki):
    phone = phone_tasks(new_page, wiki, view="plan",
                       start_date=(date.today() - timedelta(days=3)).isoformat())
    c = card(phone, "Water plants")
    send = swipe(phone, c, 200, release=False)
    expect(c).to_have_class(re.compile(r"\btask-swipe-armed\b"))
    send("touchEnd", [])
    wait_until(phone, lambda: task(phone, "Water plants")["start_date"] == today())


def test_swipe_left_on_focus_moves_back_to_open(new_page, wiki):
    phone = phone_tasks(new_page, wiki, view="focus", start_date=today())
    c = card(phone, "Water plants")
    send = swipe(phone, c, -200, release=False)
    expect(c).to_have_class(re.compile(r"\btask-swipe-armed\b"))
    assert c.get_attribute("data-swipe-label") == "Unplan"
    send("touchEnd", [])
    wait_until(phone, lambda: task(phone, "Water plants")["start_date"] is None)
    expect(c).to_have_count(0)   # left Focus
    expect(phone.locator(".task-undo-toast")).to_contain_text("Start date cleared")


def test_a_tab_of_more_days_than_today_swipes_as_open(new_page, wiki):
    """Only a tab of today alone swipes as Today: on one of the next days
    (by:+3), a task starting later is swiped right to start today."""
    phone = new_page(**TOUCH_PHONE)
    make_list(phone, "chores")
    phone.request.post("/api/tasks", data={"title": "Water plants", "start_date": (date.today() + timedelta(days=2)).isoformat()})
    phone.goto("/tasks?list=mine")
    was = json.loads(phone.locator("#tasks-tabs").get_attribute("data-tabs-mine"))
    tabs = [{"name": "Open", "open": "1"}, {"name": "Today", "filter": "by:today"}, {"name": "Soon", "filter": "by:+3"}]
    assert phone.request.post("/api/tasks/settings", data={"mine": True, "tabs": tabs, "was_tabs": was}).ok
    phone.goto("/tasks?list=mine&view=soon&group=none")
    c = card(phone, "Water plants")
    send = swipe(phone, c, 200, release=False)
    expect(c).to_have_class(re.compile(r"\btask-swipe-armed\b"))
    send("touchEnd", [])
    wait_until(phone, lambda: task(phone, "Water plants")["start_date"] == today())


def test_swipe_right_on_focus_does_nothing(new_page, wiki):
    day = today()
    phone = phone_tasks(new_page, wiki, view="focus", start_date=day)
    c = card(phone, "Water plants")
    swipe(phone, c, 200)
    phone.wait_for_timeout(300)
    expect(c).not_to_have_class(re.compile(r"\btask-completing\b"))   # no swipe-to-done
    t = task(phone, "Water plants")
    assert t["start_date"] == day and not t["closed_at"]


def test_due_task_cannot_be_swiped_out_of_focus(new_page, wiki):
    day = today()
    # Clearing the start date would leave it for today: the deadline keeps it.
    phone = phone_tasks(new_page, wiki, view="focus", start_date=day, due_date=day)
    c = card(phone, "Water plants")
    send = swipe(phone, c, -200, release=False)
    expect(c).not_to_have_class(re.compile(r"\btask-swipe-armed\b"))
    send("touchEnd", [])
    phone.wait_for_timeout(300)
    assert task(phone, "Water plants")["start_date"] == day


def test_swipes_on_plan_go_both_ways(new_page, wiki):
    phone = phone_tasks(new_page, wiki, view="plan", start_date=next_week())
    swipe(phone, card(phone, "Water plants"), 200)
    wait_until(phone, lambda: task(phone, "Water plants")["start_date"] == today())
    swipe(phone, card(phone, "Water plants"), -200)
    wait_until(phone, lambda: task(phone, "Water plants")["start_date"] is None)


def test_short_swipe_does_nothing(new_page, wiki):
    phone = phone_tasks(new_page, wiki)
    c = card(phone, "Water plants")
    swipe(phone, c, 40)
    phone.wait_for_timeout(300)
    assert task(phone, "Water plants")["start_date"] is None
    assert c.evaluate("el => el.style.transform") == ""


def test_vertical_move_is_not_a_swipe(new_page, wiki):
    phone = phone_tasks(new_page, wiki)
    c = card(phone, "Water plants")
    swipe(phone, c, 30, dy=120)
    phone.wait_for_timeout(300)
    assert task(phone, "Water plants")["start_date"] is None


def test_swipe_does_not_scroll_page_sideways(new_page, wiki):
    phone = phone_tasks(new_page, wiki)
    swipe(phone, card(phone, "Water plants"), 250, release=False)
    assert phone.evaluate("document.documentElement.scrollWidth") <= 390


# ── 7b. Page-view checkbox: undo toast ───────────────────────────────────────

def test_checkbox_toggle_offers_undo(page, wiki):
    wiki.write("main/todo", "# Todo\n\n- [ ] Call the plumber\n")
    page.goto("/page/main/todo")
    page.locator(".task-list-item-checkbox").check()
    toast = page.locator(".task-undo-toast")
    expect(toast).to_contain_text("Checked “Call the plumber”")
    wait_until(page, lambda: "- [x] Call the plumber" in wiki.read("main/todo"))
    toast.get_by_role("button", name="Undo").click()
    expect(page.locator(".task-list-item-checkbox")).not_to_be_checked()
    wait_until(page, lambda: "- [ ] Call the plumber" in wiki.read("main/todo"))


def test_quick_undo_never_overtakes_the_toggle(page, wiki):
    # Undo straight after the tap: the requests are chained, so the file ends
    # up where it started, not double-toggled out of order.
    wiki.write("main/todo", "# Todo\n\n- [ ] Call the plumber\n")
    page.goto("/page/main/todo")
    page.locator(".task-list-item-checkbox").check()
    page.locator(".task-undo-toast").get_by_role("button", name="Undo").click()
    page.wait_for_timeout(500)
    assert "- [ ] Call the plumber" in wiki.read("main/todo")


def test_a_tick_on_a_page_changed_since_finds_its_item(page, wiki):
    # Someone added an item above after the page was loaded: the tick goes to
    # the one clicked, by its line; one no longer there once says so.
    wiki.write("main/todo", "# Todo\n\n- [ ] Call the plumber\n- [ ] Buy milk\n")
    page.goto("/page/main/todo")
    wiki.write("main/todo", "# Todo\n\n- [ ] New one\n- [ ] Call the plumber\n- [ ] Buy milk\n")
    page.locator(".task-list-item-checkbox").nth(1).check()
    wait_until(page, lambda: "- [x] Buy milk" in wiki.read("main/todo"))
    assert "- [ ] New one" in wiki.read("main/todo")
    wiki.write("main/todo", "# Todo\n\n- [ ] Call the plumber today\n")
    # A click, not check(): the app unticks the box again, and check() fails
    # when that happens before it looks.
    page.locator(".task-list-item-checkbox").nth(0).click()
    toast = page.locator(".task-undo-toast", has_text="The page changed")
    expect(toast).to_be_visible()
    expect(page.locator(".task-list-item-checkbox").nth(0)).not_to_be_checked()
    toast.get_by_role("button", name="Reload").click()
    expect(page.locator(".task-list-item")).to_have_text(["Call the plumber today"])


# ── Tag completion: the best match is preselected everywhere ─────────────────

def seed_tags(page, wiki):
    """work on 3 tasks, workshop and wood on 1 each, home on 1."""
    for title, tags in (("A", "work"), ("B", "work"), ("C", "work,workshop"),
                        ("D", "wood"), ("E", "home")):
        page.request.post("/api/tasks", data={"title": title, "tags": tags})
    wiki.write("main/tasks", "# Tasks\n\n[[tasks:]]\n")
    page.goto("/page/main/tasks?view=open&group=none")


def test_filter_tab_completes_to_best_match(page, wiki):
    seed_tags(page, wiki)
    field = filter_field(page)
    field.click()
    field.press_sequentially("#wo")
    items = page.locator(".wikilink-ac-item")
    # Prefix matches, most-used first; the first is highlighted from the start.
    expect(items).to_have_text(["#work", "#wood", "#workshop"])
    expect(items.first).to_have_class(re.compile(r"\bselected\b"))
    # The field names it, for a screen reader; its other list (@) is closed.
    expect(field).to_have_attribute("aria-activedescendant", items.first.get_attribute("id"))
    field.press("Tab")
    expect(filter_chips(page)).to_have_text(["#work"])
    expect(field).to_have_value("")
    expect(field).to_be_focused()
    # The chip's own word again: #workshop while it is typed, whole nothing,
    # so Enter doesn't take #workshop and Esc closes the field.
    field.press_sequentially("#wor")
    expect(items).to_have_text(["#workshop"])
    field.press_sequentially("k")
    expect(items).to_have_count(0)
    field.press("Enter")
    expect(filter_chips(page)).to_have_text(["#work"])
    field.fill("")
    field.press_sequentially("#work")
    field.press("Escape")
    expect(field).to_be_hidden()


def test_exact_match_comes_first(page, wiki):
    seed_tags(page, wiki)
    for title in ("F", "G", "H", "I"):   # workshop now more used than work
        page.request.post("/api/tasks", data={"title": title, "tags": "workshop"})
    page.reload()
    field = filter_field(page)
    field.click()
    field.press_sequentially("#work")
    expect(page.locator(".wikilink-ac-item").first).to_have_text("#work")


def test_edit_modal_tags_complete_and_chain(page, wiki):
    seed_tags(page, wiki)
    page.locator("#task-add-btn").click()
    modal = page.locator("#task-edit-modal")
    modal.locator("#task-edit-title").fill("Chained")
    tags = modal.locator("#task-edit-tags")
    tags.click()
    tags.press_sequentially("wo")
    tags.press("Enter")                      # completes to a chip; does not save
    expect(tag_chips(page)).to_have_text(["#work"])
    expect(tags).to_have_value("")           # no ", " after it
    expect(modal).to_be_visible()
    tags.press_sequentially("ho")
    tags.press("Tab")
    expect(tag_chips(page)).to_have_text(["#work", "#home"])
    # Esc with the dropdown open closes the dropdown, not the dialog.
    tags.press_sequentially("wo")
    tags.press("Escape")
    expect(page.locator(".wikilink-ac")).to_have_count(0)
    expect(modal).to_be_visible()
    tags.fill("")
    modal.get_by_role("button", name="Save").click()
    expect(page.locator(".task-item").filter(has_text="Chained")).to_be_visible()
    t = next(t for t in page.request.get("/api/tasks").json() if t["title"] == "Chained")
    assert t["tags"] == ["work", "home"]


def test_tags_complete_with_or_without_a_hash(page, wiki):
    # "#wo" in the Tags field suggests what "wo" does (it used to suggest
    # nothing, so Enter made a new tag "wo"); a lone "#" lists the tags in use.
    seed_tags(page, wiki)
    page.locator("#task-add-btn").click()
    modal = page.locator("#task-edit-modal")
    tags = modal.locator("#task-edit-tags")
    tags.click()
    tags.press_sequentially("wo")
    plain = page.locator(".wikilink-ac-item").all_text_contents()
    assert plain[0] == "#work"
    tags.fill("")
    tags.press_sequentially("#")
    expect(page.locator(".wikilink-ac-item").first).to_have_text("#work")   # the most used
    tags.press_sequentially("w")
    tags.press("ArrowDown")                  # the next letter marks the first again
    tags.press_sequentially("o")
    expect(page.locator(".wikilink-ac-item")).to_have_text(plain)
    tags.press("Enter")
    expect(tag_chips(page)).to_have_text(["#work"])
    expect(tags).to_have_value("")
    tags.press_sequentially("work")          # there already: not #workshop
    tags.press("Enter")
    expect(tags).to_have_value("")
    expect(tag_chips(page)).to_have_text(["#work"])
    tags.press_sequentially("#brandnew")     # no such tag yet: Enter makes it, without the #
    tags.press("Enter")
    expect(tag_chips(page)).to_have_text(["#work", "#brandnew"])
    modal.get_by_role("button", name="Cancel").click()
    # The bulk tag dialog's field too.
    page.locator(".task-item").filter(has=page.get_by_text("E", exact=True)).locator(".task-title").click()
    page.keyboard.press("t")
    inp = page.locator("#bulk-tag-input")
    inp.press_sequentially("#woo")
    expect(page.locator(".wikilink-ac-item").first).to_have_text("#wood")
    inp.fill("")
    for _ in range(2):
        inp.press_sequentially("work")
        inp.press("Tab")
        expect(inp).to_have_value("")
        expect(page.locator("dialog[open] .tag-chip-label")).to_have_text(["#work"])


def test_title_shorthand_tag_is_suggested(page, wiki):
    seed_tags(page, wiki)
    page.locator("#task-add-btn").click()
    title = page.locator("#task-edit-title")
    title.click()
    title.press_sequentially("Call Bob #wo")
    expect(page.locator(".wikilink-ac-item").first).to_have_text("#work")
    title.press("Shift+Tab")                 # back a field: what is typed stays as it is
    expect(title).not_to_be_focused()
    expect(title).to_have_value("Call Bob #wo")
    title.press("End")
    title.press_sequentially("r")
    title.press("Tab")
    expect(title).to_have_value("Call Bob #work ")
    expect(page.locator("#task-edit-quick")).to_have_text("#work")


def test_bulk_remove_suggests_only_tags_of_selected_tasks(page, wiki):
    seed_tags(page, wiki)
    card = page.locator(".task-item").filter(has=page.get_by_text("D", exact=True))
    card.locator(".task-title").click()          # select the "wood" task
    page.keyboard.press("Shift+T")               # remove-tag dialog
    inp = page.locator("#bulk-tag-input")
    expect(inp).to_be_focused()
    inp.press_sequentially("w")
    expect(page.locator(".wikilink-ac-item")).to_have_text(["#wood"])
    inp.press("Enter")                           # completes and applies
    expect(inp).to_have_count(0)
    expect(card.locator(".task-tag")).to_have_count(0)
    t = next(t for t in page.request.get("/api/tasks").json() if t["title"] == "D")
    assert t["tags"] == []
    # One turned off already, typed whole again, stays the one: not #workshop.
    page.locator(".task-item").filter(has=page.get_by_text("C", exact=True)).locator(".task-title").click()
    page.keyboard.press("Shift+T")
    for _ in range(2):
        inp.press_sequentially("work")
        inp.press("Tab")
        expect(inp).to_have_value("")
        expect(page.locator(".bulk-tag-row[aria-checked=false]")).to_have_text(["#work"])


def test_tag_with_space_is_findable_in_filter(page, wiki):
    # Regression: a tag saved as "locallm xxx" never matched "#locallm xxx",
    # since the filter splits on spaces. Tags are now one word each.
    page.request.post("/api/tasks", data={"title": "Try models", "tags": "locallm xxx"})
    page.request.post("/api/tasks", data={"title": "Other"})
    wiki.write("main/tasks", "# Tasks\n\n[[tasks:]]\n")
    page.goto("/page/main/tasks?view=open&group=none")
    field = filter_field(page)
    field.click()
    field.press_sequentially("#locallm")
    field.press("Tab")
    expect(filter_chips(page)).to_have_text(["#locallm-xxx"])
    expect(page.locator(".task-item .task-title")).to_have_text(["Try models"])


def test_tags_field_takes_several_tags_at_once(page, wiki):
    # Regression: only a comma made a chip; a space became a hyphen ("a b"
    # one tag "a-b") and Enter on a new tag saved the task. Tags are one
    # word each, so a comma, a space or Enter ends one.
    seed_tags(page, wiki)
    page.locator("#task-add-btn").click()
    modal = page.locator("#task-edit-modal")
    modal.locator("#task-edit-title").fill("Several")
    tags = modal.locator("#task-edit-tags")
    tags.click()
    tags.press_sequentially("alpha beta,gamma ")
    expect(tag_chips(page)).to_have_text(["#alpha", "#beta", "#gamma"])
    expect(tags).to_have_value("")
    tags.press_sequentially("brandnew")
    expect(page.locator(".wikilink-ac")).to_have_count(0)   # nothing to complete
    tags.press("Enter")                                         # a chip, not Save
    expect(tag_chips(page)).to_have_text(["#alpha", "#beta", "#gamma", "#brandnew"])
    expect(modal).to_be_visible()
    # Paste: "#a #b, c" — the part after the last separator stays to be
    # typed on, and Save takes it too.
    tags.evaluate("el => { el.value = '#a  #b, c'; el.dispatchEvent(new Event('input')); }")
    expect(tag_chips(page)).to_have_text(["#alpha", "#beta", "#gamma", "#brandnew", "#a", "#b"])
    expect(tags).to_have_value("c")
    modal.get_by_role("button", name="Save").click()
    expect(page.locator(".task-item").filter(has_text="Several")).to_be_visible()
    t = next(t for t in page.request.get("/api/tasks").json() if t["title"] == "Several")
    assert t["tags"] == ["alpha", "beta", "gamma", "brandnew", "a", "b", "c"]

    # The bulk tag dialog too: a space makes a chip.
    card = page.locator(".task-item").filter(has=page.get_by_text("E", exact=True))
    card.locator(".task-title").click()
    page.keyboard.press("t")
    inp = page.locator("#bulk-tag-input")
    inp.press_sequentially("new tag")
    expect(page.locator(".bulk-tag-modal .tag-chip-label")).to_have_text(["#new"])
    expect(inp).to_have_value("tag")


def test_c_t_with_a_task_selected_opens_only_new_task(page, wiki):
    # The t of the c t shortcut is not the task app's t (tag the selected tasks).
    seed_tags(page, wiki)
    card = page.locator(".task-item").filter(has=page.get_by_text("E", exact=True))
    card.locator(".task-title").click()
    page.keyboard.press("c")
    page.keyboard.press("t")
    expect(page.locator("#task-edit-modal")).to_be_visible()
    expect(page.locator("#bulk-tag-input")).not_to_be_visible()


def test_backspace_in_tags_field(page, wiki):
    # A chip can't be edited: one Backspace at the start of the field removes
    # it whole. Inside the typed text, Backspace deletes characters as usual.
    seed_tags(page, wiki)
    page.locator("#task-add-btn").click()
    tags = page.locator("#task-edit-tags")
    tags.click()
    tags.press_sequentially("zz,yy,")
    expect(tag_chips(page)).to_have_text(["#zz", "#yy"])
    tags.press("Backspace")
    expect(tag_chips(page)).to_have_text(["#zz"])
    tags.press_sequentially("abc")
    for _ in range(2):
        tags.press("Backspace")
    expect(tags).to_have_value("a")
    expect(tag_chips(page)).to_have_text(["#zz"])
    # The × removes a chip too.
    page.locator("#task-edit-modal .tag-chip-x").click()
    expect(tag_chips(page)).to_have_count(0)


def test_swipe_starting_on_a_date(new_page, wiki):
    # The dates sit on a card's first line, where a thumb starts a swipe: a
    # swipe from there works, and doesn't also open the date picker.
    phone = phone_tasks(new_page, wiki, view="plan", start_date=next_week())
    chip = card(phone, "Water plants").locator(".task-clickable-date[data-field='start_date']")
    swipe(phone, chip, 150)
    wait_until(phone, lambda: task(phone, "Water plants")["start_date"] == today())
    expect(phone.locator(".tasks-datepicker")).to_have_count(0)


# ── An input method's keys ───────────────────────────────────────────────────

def composed_then_real(page, field, typed, key, offers=None):
    """typed, then key as the one that ends a composition, which leaves the
    field as it is (and the list it offers open), then the real key."""
    expect(field).to_be_focused()
    field.press_sequentially(typed)
    if offers:
        expect(offers.first).to_be_visible()
    value, url = field.input_value(), page.url
    assert composed_key(field, key), (key, value)
    expect(field).to_be_focused()
    expect(field).to_have_value(value)
    if offers:
        expect(offers.first).to_be_visible()
    assert page.url == url
    page.keyboard.press(key)


def test_a_compositions_key_does_nothing_around_the_field(page, wiki, monkeypatch):
    """The Enter or Escape that ends an input method's composition is not the
    list's, the menu's or the dialog's the field is in; the next one is."""
    names = ["alice"] + [f"user{i:02d}" for i in range(14)]          # Assign… has a find field
    (wiki.root / ".zone/spaces").mkdir(parents=True, exist_ok=True)
    for i in range(11):                                              # and so has the strip's Spaces
        (wiki.root / layout.member_list(f"s{i:02d}")).write_text("members = alice:writes\n")
    monkeypatch.setattr(settings, "USERS", {name: ("pw", "") for name in names})
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"role": "admin"}})
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    wiki.write("main/recipes", "# Recipes\n\n> [!NOTE]\n> Sauce.\n\n- salt\n- oil\n")
    make_list(page, "team")
    for title, tags in (("Cook", "work"), ("Dig", ""), ("Mow", "")):
        assert page.request.post("/api/tasks", data={"title": title, "tags": tags, "list": "team"}).ok
    page.goto("/tasks?list=team&view=open&group=none")
    offered = page.locator(".wikilink-ac-item")

    field = filter_field(page)
    composed_then_real(page, field, "", "Escape")
    expect(field).not_to_be_focused()

    # The bulk tag dialog, by the list's Enter and by its own.
    for title, typed, offers, tag in (("Dig", "wo", offered, "work"), ("Mow", "zzz", None, "zzz")):
        card(page, title).locator(".task-title").click()
        page.keyboard.press("t")
        composed_then_real(page, page.locator("#bulk-tag-input"), typed, "Enter", offers)
        expect(page.locator("#bulk-tag-input")).to_have_count(0)
        wait_until(page, lambda title=title, tag=tag: task(page, title)["tags"] == [tag])

    card(page, "Dig").locator(".task-title").click(button="right")
    page.get_by_role("menuitem", name="Assign…").click()
    find = page.locator("#bulk-assign-find")
    composed_then_real(page, find, "r03", "ArrowDown")
    expect(find).not_to_be_focused()
    find.focus()
    composed_then_real(page, find, "", "Enter")
    wait_until(page, lambda: task(page, "Dig").get("assignee") == "user03")

    # A task's title and Tags.
    page.locator("#task-add-btn").click()
    title, tags = page.locator("#task-edit-title"), page.locator("#task-edit-tags")
    composed_then_real(page, title, "Call #wo", "Enter", offered)
    expect(title).to_have_value("Call #work ")
    tags.click()
    composed_then_real(page, tags, "wo", "Escape", offered)
    expect(offered).to_have_count(0)
    tags.fill("")
    composed_then_real(page, tags, "wo", "Enter", offered)
    expect(tag_chips(page)).to_have_text(["#work"])
    expect(tags).to_have_value("")

    # The spaces' menu, the search dialog, a field of names.
    page.goto("/groups")
    page.keyboard.press("b")
    pill, menu = (page.locator(f'{at}[data-module="spaces"]') for at in (".sidebar .module-link", ".spaces-menu"))
    find = menu.get_by_role("searchbox", name="Find a space")
    pill.click()
    composed_then_real(page, find, "s0", "Escape")
    expect(menu).to_be_hidden()
    page.locator(".settings-new > summary").click()
    people = page.get_by_role("combobox", name="Who else is in it")
    people.click()
    composed_then_real(page, people, "user03", "Enter", offered)
    expect(page.locator("#new .pick-pill")).to_have_attribute("data-name", "user03")
    composed_key(people, "Backspace")                                # Android's keyboards say 229 for every key
    expect(page.locator("#new .pick-pill")).to_have_count(0)
    pill.click()
    composed_then_real(page, find, "s0", "Enter")
    page.wait_for_url(f"**/page/{layout.space('s00', 'index')}")
    page.keyboard.press("Control+p")
    composed_then_real(page, page.locator("#modal-filter"), "recipes", "Enter",
                       page.locator("#modal-page-list .page-list-item[data-slug='main/recipes']"))
    page.wait_for_url("**/page/main/recipes*")

    # The source of a block in the visual editor.
    visual_editor_default(page)
    visual_editor_open(page, "main/recipes")
    page.locator(".zv-box-callout > .zv-box-edit").click()
    source = page.locator(".zv-box-callout .zv-box-raw")
    composed_then_real(page, source, "More. ", "Escape")
    expect(source).to_have_count(0)
    # And its text: Esc, then Tab leaves it.
    text = page.get_by_role("textbox", name="Page text")
    text.get_by_text("oil").click()
    composed_key(text, "Escape")
    page.keyboard.press("Tab")
    expect(text).to_be_focused()
    page.keyboard.press("Escape")
    page.keyboard.press("Tab")
    expect(text).not_to_be_focused()


def test_a_task_whose_id_needs_encoding_is_ticked(page, wiki):
    """A task file written by hand can have any id: the address says all of it."""
    (wiki.root / layout.tasks()).mkdir(exist_ok=True)
    (wiki.root / layout.tasks_file()).write_text(json.dumps([{
        "id": "call sam?#1", "title": "Call Sam", "created_at": "2026-01-05T09:00:00"}]))
    page.goto("/tasks?view=open&group=none")
    with page.expect_response(lambda r: r.request.method == "PUT") as put:
        card(page, "Call Sam").locator(".task-checkbox").click()
    assert put.value.ok and put.value.url.endswith("/api/tasks/call%20sam%3F%231%40main")
    assert put.value.json()["closed_at"]
