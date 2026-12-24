"""The selected task's details beside the list on the Tasks page
(public/js/taskpanel.js; The details beside the list in docs/spec/tasks.md):
what it shows as the selection moves, how it saves and keeps what is typed,
and that the form comes back to it after the dialog, whatever ended that."""

import json
import re

import pytest
from playwright.sync_api import expect

from conftest import PHONE, TABLET, TOUCH_PHONE, _new_page, box_of, filter_field, list_page, make_list, quick_touch, settle, still, wait_until
from editor_driver import composed_key, task_comment, task_notes
from test_layout import large_text_browser  # noqa: F401 (a fixture)
from test_space_reader import main_members
from test_task_inbox import drop_upload, held_route, start_upload
from tests import settings

SELECT = "Select a task to see it here."
BACK = "The details are back here once the dialog closes."


def new(page, title, **fields):
    resp = page.request.post("/api/tasks", data={"title": title, **fields})
    assert resp.ok, resp.text()
    return resp.json()


def stored(page, task_id):
    return next(t for t in page.request.get("/api/tasks").json() if t["id"] == task_id)


def row(page, title):
    return page.locator(".task-item").filter(has=page.get_by_text(title, exact=True))


def pick(page, title, **kw):
    row(page, title).locator(".task-title").click(**kw)


def panel(page):
    return page.get_by_role("complementary", name="Task details")


def shows(page, title):
    """The panel shows this task, its form there and not in the dialog."""
    expect(panel(page).locator("#task-edit-title")).to_have_value(title)
    expect(panel(page).locator("#task-edit-form")).to_be_visible()
    expect(panel(page).locator(".task-panel-words")).to_be_hidden()


def unsaved(page):
    """Save and Discard are there, Won't do isn't."""
    foot = panel(page).locator(".task-edit-actions")
    expect(foot.get_by_role("button")).to_have_text(["Save", "Discard"])


def saved(page):
    foot = panel(page).locator(".task-edit-actions")
    expect(foot.get_by_role("button")).to_have_text(["Won't do"])


def asked(page, title):
    """The question before another task takes the panel, about what isn't
    saved of this one, its focus on Stay."""
    question = page.get_by_role("dialog", name=f"“{title}” has changes that aren’t saved.")
    expect(question).to_be_visible()
    expect(question.get_by_role("button", name="Stay")).to_be_focused()
    return question


def answers(page, title, answer):
    """The question answered, once it takes an answer (ASKED_WAIT in js/taskpanel.js)."""
    question = asked(page, title)
    page.wait_for_timeout(450)
    question.get_by_role("button", name=answer).click()
    expect(question).to_be_hidden()


def not_asked(page):
    expect(page.locator("#task-leave-modal")).to_be_hidden()


def says(page, words):
    expect(panel(page).locator(".task-panel-words")).to_have_text(words)
    expect(page.locator(".task-panel #task-edit-form:visible")).to_have_count(0)


def in_dialog(page, title, width=1440):
    """The task in the dialog, the panel beside the list again under it: it
    was opened in a narrow window, which then grew. The dialog."""
    page.set_viewport_size(TABLET)
    expect(panel(page)).to_be_hidden()
    pick(page, title)
    page.keyboard.press("Enter")
    modal = page.locator("#task-edit-modal")
    expect(modal).to_be_visible()
    page.set_viewport_size({"width": width, "height": 800})
    expect(panel(page)).to_be_visible()
    return modal


@pytest.fixture()
def tasks(page):
    """Three tasks, the Tasks page on them."""
    page.request.post("/login")
    made = [new(page, t, description=f"About **{t}**") for t in ("One", "Two", "Three")]
    page.goto("/tasks")
    expect(page.locator(".task-item")).to_have_count(3)
    return made


def test_the_panel_follows_what_is_selected(page, tasks):
    """A click, j and k, several, selection mode's and none; the keys stay
    the list's, and the bold description is drawn, not its markdown."""
    says(page, SELECT)
    pick(page, "Two")
    shows(page, "Two")
    expect(panel(page).locator("#task-edit-preview strong")).to_have_text("Two")
    page.keyboard.press("k")
    first = page.locator(".task-item.task-selected .task-title").inner_text()
    assert first != "Two"
    shows(page, first)
    page.keyboard.press("j")
    shows(page, "Two")
    page.keyboard.press("Control+a")
    says(page, "3 tasks selected")
    pick(page, "One")
    shows(page, "One")
    pick(page, "Two", modifiers=["Control"])
    says(page, "2 tasks selected")
    page.keyboard.press("Escape")
    says(page, SELECT)


def test_the_panel_asks_for_nothing_the_page_brought(page, tasks):
    """The description is drawn from the HTML its card has."""
    asked = []
    page.on("request", lambda r: asked.append(r.url) if "/api/" in r.url else None)
    for title in ("Three", "Two", "One"):
        pick(page, title)
        shows(page, title)
        expect(panel(page).locator("#task-edit-preview strong")).to_have_text(title)
    assert asked == []


def test_nothing_can_be_typed_ticked_or_saved_by_who_only_reads(page, wiki, monkeypatch):
    before = paint_only_read(page, monkeypatch, "- [ ] nails")
    shows(page, "Paint")
    p = panel(page)
    expect(p.locator(".task-comment-text")).to_have_text("Grey")
    expect(p.locator("#task-edit-title")).not_to_be_editable()
    expect(p.locator("#task-edit-preview input[type=checkbox]")).to_be_disabled()
    expect(p.locator("button:visible")).to_have_count(3)     # Due's and Start's, which are inert, and
    dots = p.locator("button:visible:not([inert] button)")
    expect(dots).to_have_accessible_name("Task actions")
    dots.click()
    expect(page.get_by_role("menuitem")).to_have_text(["Open…", "Copy link"])
    page.keyboard.press("Escape")
    p.locator("#task-edit-title").click()
    page.keyboard.type("x j n")
    page.keyboard.press("Enter")
    expect(page.locator("#task-edit-modal")).not_to_be_visible()
    shows(page, "Paint")
    page.keyboard.press("Escape")       # back to the list, whose key leads into the panel
    expect(p.locator("#task-edit-title")).not_to_be_focused()
    page.keyboard.press("Enter")
    expect(p.locator("#task-edit-title")).to_be_focused()
    expect(page.locator("#task-edit-modal")).not_to_be_visible()
    assert stored(page, before["id"]) == before


def test_a_comments_boxes_cant_be_ticked(page, wiki):
    """Nothing would save the tick: neither in the panel nor in the dialog."""
    t = new(page, "Shed")
    page.request.post(f"/api/tasks/{t['id']}/comments", data={"text": "- [ ] nails\n- [x] screws"})
    page.goto("/tasks")
    pick(page, "Shed")
    shows(page, "Shed")
    for host in (panel(page), page.locator("#task-edit-modal")):
        ticks = host.locator(".task-comment-text input[type=checkbox]")
        expect(ticks).to_have_count(2)
        for i in range(2):
            expect(ticks.nth(i)).to_be_disabled()
        if host is not page.locator("#task-edit-modal"):
            page.goto("/tasks")
            in_dialog(page, "Shed")        # for the second round


@pytest.mark.parametrize("then", ["closed", "closed, another selected", "reopened"])
@pytest.mark.parametrize("field", ["description", "comment"])
def test_an_upload_still_running_when_the_dialog_gives_the_form_back(page, tasks, field, then):
    """The panel having the form is no dialog opened again, nor one that
    shows another task."""
    modal = in_dialog(page, "Two")
    held = start_upload(page, modal, field)
    modal.locator(".task-edit-actions").get_by_role("button", name="Cancel").click()
    shows(page, "Two")
    why = "its dialog was closed"
    if then == "closed, another selected":
        pick(page, "One")
        shows(page, "One")
    elif then == "reopened":
        in_dialog(page, "Two")
        why = "the dialog was opened again"
    held[0].continue_()
    expect(page.get_by_text(f"“one.txt” wasn’t attached: {why}.")).to_be_visible()
    task_notes(page).expect_text("About **One**" if "another" in then else "About **Two**")
    task_comment(page).expect_text("")
    assert stored(page, tasks[1]["id"])["description"] == "About **Two**"


def test_the_lists_keys_stop_at_the_panel(page, tasks):
    pick(page, "Two")
    shows(page, "Two")
    summary = panel(page).locator("#task-edit-history > summary")
    summary.click()
    page.keyboard.press("Space")
    page.keyboard.press("j")
    shows(page, "Two")
    assert not stored(page, tasks[1]["id"]).get("closed_at")
    expect(page.locator(".task-ticked")).to_have_count(0)


@pytest.mark.parametrize("end", ["Cancel", "Escape"])
def test_the_form_is_back_after_the_dialog_is_left(page, tasks, end):
    """The panel says so meanwhile; left, it has the task as it is, not what
    was typed."""
    modal = in_dialog(page, "Two")
    title = modal.locator("#task-edit-title")
    expect(title).to_be_focused()
    expect(title).to_be_editable()
    expect(modal.locator("#task-edit-form")).not_to_have_class(re.compile("task-reads"))
    says(page, BACK)
    title.fill("Changed")
    if end == "Cancel":
        modal.get_by_role("button", name="Cancel", exact=True).last.click()
    else:
        page.keyboard.press("Escape")
    expect(modal).not_to_be_visible()
    shows(page, "Two")
    expect(panel(page).locator("#task-edit-title")).not_to_be_focused()
    expect(panel(page).locator("#task-edit-cancel")).to_have_text("Discard")


def held_save(page, answer):
    """The next change of a task waits; what lets it go, by answer(route)."""
    held = []

    def hold(route):
        if route.request.method == "PUT" and not held:
            held.append(route)
        else:
            route.fallback()

    def go():
        wait_until(page, lambda: bool(held), settled=False)
        answer(held[0])
    page.route("**/api/tasks/*", hold)
    return go


def test_the_panel_waits_for_a_save(page, tasks):
    in_dialog(page, "Two")
    page.locator("#task-edit-title").fill("Two, saved")
    go = held_save(page, lambda r: r.continue_())
    page.keyboard.press("Control+s")
    says(page, "Saving…")
    pick(page, "One")
    says(page, "Saving…")        # the form keeps what may be refused
    pick(page, "Two")
    go()
    shows(page, "Two, saved")


def test_a_refused_save_brings_its_text_back_over_the_panel(page, tasks):
    in_dialog(page, "Two")
    page.locator("#task-edit-title").fill("Two, typed")
    go = held_save(page, lambda r: r.fulfill(status=409, content_type="application/json",
                                             body=json.dumps({"error": "Someone changed it."})))
    page.keyboard.press("Control+s")
    says(page, "Saving…")
    pick(page, "One")
    go()
    modal = page.locator("#task-edit-modal")
    expect(modal).to_be_visible()
    expect(modal.locator("#task-edit-title")).to_have_value("Two, typed")
    expect(modal.locator("#task-edit-title")).to_be_editable()
    says(page, BACK)
    page.keyboard.press("Control+s")      # again, and taken: of the task it was opened on
    shows(page, "One")
    assert stored(page, tasks[1]["id"])["title"] == "Two, typed"


@pytest.mark.parametrize("at", ["another task", "the task"])
def test_what_a_refused_dialog_left_comes_back_in_the_panel(page, tasks, at):
    """Refused while another dialog is open: the task's next opening has it.
    Shown again already, it has it at once."""
    in_dialog(page, "Two")
    page.locator("#task-edit-title").fill("Two, typed")
    go = held_save(page, lambda r: r.fulfill(status=409, content_type="application/json", body='{"error": "No."}'))
    page.keyboard.press("Control+s")
    says(page, "Saving…")
    page.keyboard.press("n")
    expect(page.locator("#task-edit-modal #task-edit-title")).to_have_value("")
    if at == "the task":
        page.keyboard.press("Escape")
        shows(page, "Two")
        go()
    else:
        go()
        expect(page.get_by_text("what you typed comes back when you open it again")).to_be_visible()
        page.keyboard.press("Escape")
    shows(page, "Two, typed")
    unsaved(page)
    panel(page).get_by_role("button", name="Save", exact=True).click()
    saved(page)
    assert stored(page, tasks[1]["id"])["title"] == "Two, typed"


def test_a_new_task_has_the_dialog_over_the_panel(page, tasks):
    pick(page, "Two")
    shows(page, "Two")
    page.keyboard.press("n")
    modal = page.locator("#task-edit-modal")
    title = modal.locator("#task-edit-title")
    expect(title).to_be_focused()
    expect(title).to_have_value("")
    says(page, BACK)
    page.keyboard.press("Escape")
    shows(page, "Two")
    page.locator("#task-add-btn").click()
    title.fill("Four")
    page.keyboard.press("Enter")
    expect(modal).not_to_be_visible()
    shows(page, "Four")           # selected, as it was made


REFUSED = {"status": 400, "content_type": "application/json", "body": '{"error": "Someone changed it."}'}


def test_what_changed_is_saved_or_discarded(page, tasks):
    """A double-click or Enter leads into the title. Save and Discard are
    there while something differs, not for a value typed back."""
    row(page, "Two").dblclick(position={"x": 300, "y": 10})
    shows(page, "Two")
    title = panel(page).locator("#task-edit-title")
    expect(title).to_be_focused()
    expect(page.locator("#task-edit-modal")).not_to_be_visible()
    saved(page)
    title.fill("Two, typed")
    unsaved(page)
    title.fill("Two")
    saved(page)
    title.fill("Two, dropped")
    panel(page).get_by_role("button", name="Discard").click()
    shows(page, "Two")
    saved(page)
    assert stored(page, tasks[1]["id"])["title"] == "Two"
    page.keyboard.press("Escape")       # the keys were the panel's, whose button went
    page.keyboard.press("Enter")
    expect(title).to_be_focused()
    title.fill("Two, saved")
    page.keyboard.press("Enter")
    saved(page)
    expect(row(page, "Two, saved")).to_be_visible()
    expect(title).to_be_focused()
    page.keyboard.press("Escape")
    expect(title).not_to_be_focused()
    page.keyboard.press("j")
    expect(title).not_to_have_value("Two, saved")


@pytest.mark.parametrize("change", ["importance", "tag", "half a tag", "date", "description", "comment", "box"])
def test_every_kind_of_change_offers_save(page, wiki, change):
    """Also those that come without an input event. Saved, it is stored."""
    t = new(page, "Shed", description="- [ ] nails", tags=["garden"])
    page.goto("/tasks")
    pick(page, "Shed")
    shows(page, "Shed")
    p = panel(page)
    saved(page)
    if change == "importance":
        p.locator("#task-edit-importance").focus()
        p.locator("#task-edit-importance").select_option("high")
    elif change == "tag":
        p.get_by_role("button", name="Remove #garden").click()
    elif change == "half a tag":
        p.locator("#task-edit-tags").press_sequentially("hou")
    elif change == "date":
        p.locator('[data-date-trigger="task-edit-due"]').click()
        page.locator(".tasks-datepicker .dp-quick-btn").first.click()
    elif change == "description":
        p.get_by_role("button", name="Edit", exact=True).click()
        task_notes(page).set_text("screws")
    elif change == "comment":
        p.get_by_role("button", name="Write a comment…").click()
        task_comment(page).type("On Saturday")
    else:
        p.locator("#task-edit-preview input[type=checkbox]").click()
    unsaved(page)
    page.keyboard.press("Control+s")
    saved(page)
    now = stored(page, t["id"])
    assert {
        "importance": now.get("importance") == "high", "tag": not now.get("tags"), "half a tag": now.get("tags") == ["garden", "hou"],
        "date": bool(now.get("due_date")), "description": now["description"] == "screws",
        "comment": [c["text"] for c in now.get("comments") or []] == ["On Saturday"], "box": now["description"].startswith("- [x] nails"),
    }[change], now


def test_another_row_leaves_the_panel_on_its_text(page, tasks):
    """It asks each time, and Stay leaves all as it was. Saved, the panel goes
    to the row chosen."""
    pick(page, "Two")
    title = panel(page).locator("#task-edit-title")
    title.fill("Two, typed")
    for _ in range(2):
        pick(page, "One")
        answers(page, "Two", "Stay")
        expect(row(page, "Two")).to_have_class(re.compile("task-selected"))
        shows(page, "Two, typed")
        unsaved(page)
    pick(page, "One")
    answers(page, "Two", "Save")
    shows(page, "One")
    expect(row(page, "One")).to_have_class(re.compile("task-selected"))
    assert stored(page, tasks[1]["id"])["title"] == "Two, typed"


@pytest.mark.parametrize("gone", ["filtered", "Escape", "all", "tab", "reloaded"])
def test_a_selection_that_goes_takes_no_text(page, tasks, gone):
    """render() drops it, or a key: the panel stays, and Save still saves."""
    pick(page, "Two")
    title = panel(page).locator("#task-edit-title")
    title.fill("Two, typed")
    title.press("Escape")               # the keys are the list's again; nothing discarded
    if gone == "filtered":
        filter_field(page).fill("One")
        expect(page.locator(".task-item")).to_have_count(1)
    elif gone == "Escape":
        page.keyboard.press("Escape")
        expect(page.locator(".task-selected")).to_have_count(0)
    elif gone == "all":
        page.keyboard.press("Control+a")
        expect(page.locator(".task-selected")).to_have_count(3)
    elif gone == "tab":
        page.keyboard.press("Tab")
    else:                                # moved away by someone: no longer in the list at all
        page.route(re.compile(r"/api/tasks(\?.*)?$"), lambda r: r.fulfill(json=[t for t in r.fetch().json() if t["title"] != "Two"]))
        new(page, "Four")
        page.evaluate("document.dispatchEvent(new Event('visibilitychange'))")
        expect(row(page, "Two")).to_have_count(0)
    shows(page, "Two, typed")
    unsaved(page)
    title.press("Control+s")
    wait_until(page, lambda: stored(page, tasks[1]["id"])["title"] == "Two, typed")
    if gone in ("filtered", "Escape", "reloaded"):
        title.press("Escape")
        says(page, SELECT)


def test_a_comment_being_written_outlives_its_row(page, tasks):
    """The HTML of an earlier comment arrives once the task is gone from the
    list, which draws the comments again: the field stays, and is saved."""
    first = []

    def late(route):      # the first comment's HTML: refused, then asked for again and held
        if "First" not in route.request.post_data:
            return route.continue_()
        first.append(route)
        return route.abort() if len(first) == 1 else None
    page.route("**/api/render-notes", late)
    pick(page, "Two")
    panel(page).get_by_role("button", name="Write a comment…").click()
    page.keyboard.type("First")
    page.keyboard.press("Control+Enter")
    wait_until(page, lambda: len(first) == 2, settled=False)
    panel(page).get_by_role("button", name="Write a comment…").click()
    page.keyboard.type("On Saturday")
    page.route(re.compile(r"/api/tasks(\?.*)?$"), lambda r: r.fulfill(json=[t for t in r.fetch().json() if t["title"] != "Two"])
               if r.request.method == "GET" else r.fallback())
    new(page, "Four")
    page.evaluate("document.dispatchEvent(new Event('visibilitychange'))")
    expect(row(page, "Two")).to_have_count(0)
    with page.expect_response("**/api/render-notes"):
        first[1].continue_()
    page.unroute("**/api/render-notes")
    settle(page)
    task_comment(page).expect_text("On Saturday")
    expect(task_comment(page).locator).to_be_visible()
    task_comment(page).press("Control+Enter")
    wait_until(page, lambda: [c["text"] for c in stored(page, tasks[1]["id"]).get("comments") or []] == ["First", "On Saturday"])


@pytest.mark.parametrize("end", ["taken", "refused", "unanswered"])
def test_typing_goes_on_during_a_save(page, tasks, end):
    """What is typed meanwhile stays, whatever the save's end, with the caret
    where it was; Discard is off until the answer."""
    page.request.put(f"/api/tasks/{tasks[1]['id']}", data={"description": "first\n\nlast"})
    page.reload()
    pick(page, "Two")
    p = panel(page)
    p.get_by_role("button", name="Edit", exact=True).click()
    notes = task_notes(page)
    notes.caret_after("first")
    page.keyboard.type(" one")
    go = held_save(page, {"taken": lambda r: r.continue_(), "refused": lambda r: r.fulfill(**REFUSED),
                          "unanswered": lambda r: r.abort()}[end])
    page.keyboard.press("Control+s")
    expect(p.locator("#task-edit-state")).to_have_text("Saving…")
    expect(p.get_by_role("button", name="Discard")).to_be_disabled()
    page.keyboard.type(" two")
    page.keyboard.press("Control+s")     # a second Save does nothing
    go()
    expect(p.locator("#task-edit-state")).to_have_text("")
    expect(p.get_by_role("button", name="Discard")).to_be_enabled()
    page.keyboard.type(" three")
    notes.expect_text("first one two three\n\nlast")
    unsaved(page)
    assert stored(page, tasks[1]["id"])["description"] == ("first one" if end == "taken" else "first") + "\n\nlast"
    page.keyboard.press("Control+s")
    saved(page)
    assert stored(page, tasks[1]["id"])["description"] == "first one two three\n\nlast"


@pytest.mark.parametrize("answer", ["taken", "refused"])
def test_a_row_chosen_during_a_save_waits_for_its_end(page, tasks, answer):
    pick(page, "Two")
    title = panel(page).locator("#task-edit-title")
    title.fill("Two, typed")
    go = held_save(page, lambda r: r.continue_() if answer == "taken" else r.fulfill(**REFUSED))
    title.press("Control+s")
    row(page, "One").dblclick(position={"x": 300, "y": 10})
    shows(page, "Two, typed")
    not_asked(page)
    expect(panel(page).locator("#task-edit-state")).to_have_text("Saving, then “One”…")
    go()
    if answer == "taken":
        shows(page, "One")
        expect(title).to_be_focused()     # the double-click's: it led into the panel
    else:
        expect(panel(page).locator("#task-edit-state")).to_have_text("")
        expect(row(page, "Two")).to_have_class(re.compile("task-selected"))
        not_asked(page)
        shows(page, "Two, typed")
        unsaved(page)


@pytest.mark.parametrize("why", ["no title", "a comment refused"])
def test_a_save_that_doesnt_go_out_keeps_all(page, tasks, why):
    pick(page, "Two")
    p = panel(page)
    p.locator("#task-edit-importance").focus()
    p.locator("#task-edit-importance").select_option("high")
    if why == "no title":
        p.locator("#task-edit-title").fill("")
    else:
        page.keyboard.press("Alt+c")
        task_comment(page).type("On Saturday")
        page.route("**/api/tasks/*/comments", lambda r: r.fulfill(**REFUSED))
    page.keyboard.press("Control+s")
    unsaved(page)
    expect(p.locator("#task-edit-state")).to_have_text("")
    expect(p.locator("#task-edit-importance")).to_have_value("high")
    if why == "a comment refused":
        expect(page.get_by_text("Someone changed it.")).to_be_visible()
        expect(task_comment(page).locator).to_be_focused()
        task_comment(page).expect_text("On Saturday")
        page.unroute("**/api/tasks/*/comments")
        page.keyboard.press("Control+s")
        saved(page)
        assert [c["text"] for c in stored(page, tasks[1]["id"])["comments"]] == ["On Saturday"]
    assert (stored(page, tasks[1]["id"]).get("importance") == "high") == (why == "a comment refused")


@pytest.mark.parametrize("esc", [False, True])
@pytest.mark.parametrize("answer", ["taken", "refused"])
def test_a_comment_typed_on_while_it_is_saved(page, tasks, answer, esc):
    """The rest becomes an edit of the comment saved; the caret stays, or,
    after Esc, the keys the list's: neither puts the field away."""
    pick(page, "Two")
    panel(page).get_by_role("button", name="Write a comment…").click()
    page.keyboard.type("On")
    held = held_route(page, "**/api/tasks/*/comments")
    page.keyboard.press("Control+Enter")
    wait_until(page, lambda: held, settled=False)
    expect(panel(page).get_by_role("button", name="Discard")).to_be_disabled()
    page.keyboard.type(" Saturday")
    if esc:
        page.keyboard.press("Escape")
    held[0].continue_() if answer == "taken" else held[0].fulfill(**REFUSED)
    expect(panel(page).get_by_role("button", name="Discard")).to_be_enabled()
    (expect(task_comment(page).locator).not_to_be_focused if esc else expect(task_comment(page).locator).to_be_focused)()
    task_comment(page).expect_text("On Saturday")
    unsaved(page)
    page.unroute("**/api/tasks/*/comments")
    task_comment(page).press("Control+Enter")
    saved(page)
    assert [c["text"] for c in stored(page, tasks[1]["id"])["comments"]] == ["On Saturday"]


@pytest.mark.parametrize("added", [False, True])
@pytest.mark.parametrize("field", ["description", "comment"])
def test_discard_ends_an_upload_and_its_comment(page, tasks, field, added):
    """Linked nowhere, a notice names the file; a comment whose Add (or a
    Save) waits for it isn't written."""
    pick(page, "Two")
    p = panel(page)
    if field == "description":
        p.get_by_role("button", name="Edit", exact=True).click()
    held = start_upload(page, p, field)
    unsaved(page)
    if added:
        page.keyboard.press("Control+s")
        expect(p.locator("#task-edit-state")).to_have_text("Waiting for a file…")
    p.get_by_role("button", name="Discard").click()
    saved(page)
    held[0].continue_()
    expect(page.get_by_text("“one.txt” wasn’t attached: you discarded the changes.")).to_be_visible()
    task_notes(page).expect_text("About **Two**")
    task_comment(page).expect_text("")
    saved(page)
    now = stored(page, tasks[1]["id"])
    assert now["description"] == "About **Two**" and not now.get("comments")


@pytest.mark.parametrize("focus", ["the list", "the title"])
def test_a_late_upload_leaves_the_focus_alone(page, tasks, focus):
    """Neither the list's keys nor a field typed in lose it to the link."""
    pick(page, "Two")
    p = panel(page)
    p.get_by_role("button", name="Edit", exact=True).click()
    held = start_upload(page, p, "description")
    title, notes = p.locator("#task-edit-title"), task_notes(page).locator
    if focus == "the list":
        page.keyboard.press("Escape")
    else:
        title.fill("Two, ")
        page.keyboard.type("ty")
    held[0].continue_()
    expect(notes).to_have_value(re.compile(r"\[one.txt\]\(/"))
    expect(notes).not_to_be_focused()
    unsaved(page)
    if focus == "the list":
        page.keyboard.press("j")
        asked(page, "Two")
    else:
        page.keyboard.type("ped")
        expect(title).to_have_value("Two, typed")


def test_a_private_task_shared_in_the_panel_is_shared_from_then_on(page, wiki, monkeypatch):
    """The line about who will see it goes, and the private lists are off."""
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", ""), "bob": ("pw", "")})
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    make_list(page, "team")
    t = new(page, "Paint")
    page.goto("/tasks")
    pick(page, "Paint")
    p = panel(page)
    note = p.locator("#task-edit-list-note")
    expect(note).to_have_text("Private: only you see this task.")
    title = p.locator("#task-edit-title")
    p.locator("#task-edit-list").select_option("team")
    expect(note).to_contain_text("can’t be made private again")
    title.fill("Paint it")
    title.press("Control+s")
    page.get_by_role("button", name="Yes, move it").click()
    saved(page)
    assert stored(page, t["id"])["list"] == "team"
    title.focus()
    expect(note).to_be_hidden()
    expect(p.locator("#task-edit-list option", has_text="Inbox")).to_have_js_property("disabled", True)


@pytest.mark.parametrize("end", ["Save", "Discard"])
def test_a_panel_with_text_stays_as_the_window_narrows(page, tasks, end):
    """Above the list, whole and in sight; gone once saved or discarded."""
    pick(page, "Two")
    title = panel(page).locator("#task-edit-title")
    title.fill("Two, typed")
    page.set_viewport_size(TABLET)
    expect(title).to_be_in_viewport()
    expect(title).to_be_focused()
    side, sheet = box_of(panel(page)), box_of(page.locator("main .sheet"))
    assert side["y"] + side["height"] <= sheet["y"] and abs(side["width"] - sheet["width"]) < 2
    assert page.evaluate("document.documentElement.scrollWidth <= document.documentElement.clientWidth")
    page.emulate_media(media="print")
    expect(panel(page)).to_be_hidden()
    page.emulate_media(media="screen")
    expect(title).to_have_value("Two, typed")
    panel(page).get_by_role("button", name=end, exact=True).click()
    expect(panel(page)).to_be_hidden()
    assert (stored(page, tasks[1]["id"])["title"] == "Two, typed") == (end == "Save")
    pick(page, "One")
    page.keyboard.press("Enter")
    expect(page.locator("#task-edit-modal #task-edit-title")).to_have_value("One")


def panel_has_keys(page):
    """The panel itself has the focus: no field (whose keyboard a finger would
    bring up), and not the page, where Space completes the selected task."""
    expect(panel(page)).to_be_focused()


@pytest.mark.parametrize("comment", ["new", "edited"])
def test_esc_keeps_a_comment_typed(page, tasks, comment):
    """The keys go back to the list, the text stays; an empty field, or one
    with the comment as it was, is put away."""
    if comment == "edited":
        page.request.post(f"/api/tasks/{tasks[1]['id']}/comments", data={"text": "On"})
        page.reload()
    pick(page, "Two")
    p, field = panel(page), task_comment(page)
    leads_in = p.get_by_role("button", name="Write a comment…" if comment == "new" else "Edit comment")
    leads_in.click()
    field.expect_text("" if comment == "new" else "On")
    page.keyboard.press("Escape")
    expect(field.locator).to_be_hidden()
    leads_in.click()
    page.keyboard.type(" Saturday")
    page.keyboard.press("Escape")
    expect(field.locator).to_be_visible()
    expect(field.locator).not_to_be_focused()
    page.keyboard.press("j")
    answers(page, "Two", "Stay")
    unsaved(page)
    field.press("Control+Enter")
    wait_until(page, lambda: [c["text"] for c in stored(page, tasks[1]["id"]).get("comments") or []]
               == ["Saturday" if comment == "new" else "On Saturday"])
    if comment == "new":
        return
    pick(page, "Two")
    leads_in.click()
    page.keyboard.type(", no")
    p.locator("#task-edit-comment-cancel").click()      # the field's Cancel still drops it
    expect(field.locator).to_be_hidden()
    saved(page)


def test_the_keys_that_end_a_composition_are_not_the_panels(page, tasks):
    """The Escape that drops one leaves the focus in the title and the
    comment's field open; the Enter that ends one makes no tag."""
    pick(page, "Two")
    p, field = panel(page), task_comment(page)
    title, tags = p.locator("#task-edit-title"), p.locator("#task-edit-tags")
    title.click()
    composed_key(title, "Escape")
    expect(title).to_be_focused()
    page.keyboard.press("Escape")
    expect(title).not_to_be_focused()
    p.get_by_role("button", name="Write a comment…").click()
    expect(field.locator).to_be_focused()
    composed_key(field.locator, "Escape")
    expect(field.locator).to_be_visible()
    expect(field.locator).to_be_focused()
    page.keyboard.press("Escape")
    expect(field.locator).to_be_hidden()
    tags.fill("garden")
    composed_key(tags, "Enter")
    expect(tags).to_have_value("garden")
    page.keyboard.press("Enter")
    expect(tags).to_have_value("")
    expect(p.locator(".tag-chip-label")).to_have_text(["#garden"])


@pytest.mark.parametrize("field", ["title", "description"])
def test_what_is_typed_on_doesnt_go_into_the_next_task(page, tasks, field):
    """Another row is chosen during a save, then the caret is put back into the
    form: the panel goes on to that row, the keys to neither task."""
    pick(page, "Two")
    p = panel(page)
    if field == "description":
        p.get_by_role("button", name="Edit", exact=True).click()
    caret = task_notes(page).locator if field == "description" else p.locator("#task-edit-title")
    caret.click()
    page.keyboard.type("x")
    go = held_save(page, lambda r: r.continue_())
    page.keyboard.press("Control+s")
    pick(page, "One")
    caret.click()
    go()
    shows(page, "One")
    panel_has_keys(page)
    before = page.request.get("/api/tasks").json()
    page.keyboard.type(" more")
    page.keyboard.press("Control+s")
    settle(page)
    shows(page, "One")
    assert page.request.get("/api/tasks").json() == before
    page.keyboard.press("Escape")
    page.keyboard.press("j")
    expect(p.locator("#task-edit-title")).not_to_have_value("One")


@pytest.mark.parametrize("how", ["Save", "Space on Save", "Discard", "Won't do", "a comment deleted"])
def test_the_keys_stay_in_the_panel_as_its_button_goes(page, tasks, how):
    """A second Space would complete the task."""
    page.request.post(f"/api/tasks/{tasks[1]['id']}/comments", data={"text": "On Saturday"})
    page.reload()
    pick(page, "Two")
    p = panel(page)
    if how == "Won't do":
        p.get_by_role("button", name=how).click()
        says(page, SELECT)
    elif how == "a comment deleted":
        p.get_by_role("button", name="Delete comment").click()
        expect(p.locator(".task-comment-text")).to_have_count(0)
    else:
        p.locator("#task-edit-title").fill("Two, typed")
        button = p.get_by_role("button", name=how.split()[-1], exact=True)
        if how == "Space on Save":
            button.press("Space")
        else:
            button.click()
        saved(page)
    panel_has_keys(page)
    page.keyboard.press("Space")
    settle(page)
    assert len(page.request.get("/api/tasks").json()) == (2 if how == "Won't do" else 3)


def test_the_panel_takes_no_focus_from_elsewhere(page, tasks):
    """The filter typed in as a save ends and the panel goes on to the task
    selected keeps its caret."""
    pick(page, "Two")
    title = panel(page).locator("#task-edit-title")
    title.fill("Two, typed")
    go = held_save(page, lambda r: r.continue_())
    title.press("Control+s")
    pick(page, "One", modifiers=["Control"])
    pick(page, "Two", modifiers=["Control"])
    title.press("Escape")
    find = page.locator("#task-filter-search")
    page.keyboard.press("/")
    page.keyboard.type("O")
    go()
    shows(page, "One")
    expect(find).to_be_focused()


def test_a_finger_on_save_brings_up_no_keyboard(new_page, wiki):
    page = new_page(viewport={"width": 1440, "height": 800}, has_touch=True)
    new(page, "Two")
    page.goto("/tasks")
    row(page, "Two").locator(".task-title").tap()
    title = panel(page).locator("#task-edit-title")
    title.fill("Two, typed")
    panel(page).get_by_role("button", name="Save", exact=True).tap()
    saved(page)
    panel_has_keys(page)


@pytest.mark.parametrize("end", ["typed back", "Ctrl+S"])
def test_a_narrow_panel_stays_while_it_is_typed_in(page, tasks, end):
    """Nothing is left to save, and the caret is still in it: it goes once
    that is elsewhere."""
    pick(page, "Two")
    title = panel(page).locator("#task-edit-title")
    title.press("End")
    page.keyboard.type("x")
    page.set_viewport_size(TABLET)
    expect(title).to_be_in_viewport()
    page.keyboard.press("Backspace" if end == "typed back" else "Control+s")
    saved(page)
    still(page)
    page.keyboard.type(" and")
    expect(title).to_have_value("Two and" if end == "typed back" else "Twox and")
    expect(title).to_be_focused()
    page.keyboard.press("Control+s")
    saved(page)
    page.keyboard.press("Escape")
    expect(panel(page)).to_be_hidden()
    assert len(page.request.get("/api/tasks").json()) == 3


@pytest.mark.parametrize("end", ["taken", "refused", "saved", "discarded"])
def test_a_box_ticked_isnt_lost_to_another_row(page, wiki, end):
    """Where it is in the text is asked for as it is ticked: until then it
    isn't saved, and Save waits for it."""
    t = new(page, "Shed", description="- [ ] nails\n- [ ] screws")
    new(page, "Other")
    page.goto("/tasks")
    pick(page, "Shed")
    boxes = panel(page).locator("#task-edit-preview input[type=checkbox]")
    expect(boxes).to_have_count(2)
    held = []
    page.route("**/api/render-notes", lambda r: r.fallback() if held else held.append(r))     # the first one
    boxes.nth(0).click()
    boxes.nth(1).click()                      # one more while the first is out
    unsaved(page)
    pick(page, "Other")
    answers(page, "Shed", {"saved": "Save", "discarded": "Discard"}.get(end, "Stay"))
    if end == "discarded":
        shows(page, "Other")
    else:
        shows(page, "Shed")
    held[0].abort() if end == "refused" else held[0].continue_()
    if end == "refused":
        # The first is told; the second, asked for anew, is taken.
        expect(page.get_by_text("The box wasn’t changed")).to_have_count(1)
        expect(boxes.nth(1)).to_be_checked()
        expect(boxes.nth(0)).not_to_be_checked()
    if end in ("taken", "refused"):
        shows(page, "Shed")
        unsaved(page)
        pick(page, "Other")
        answers(page, "Shed", "Save")
    shows(page, "Other")
    ticked = [line[:5] == "- [x]" for line in stored(page, t["id"])["description"].splitlines()]
    assert ticked == {"refused": [False, True], "discarded": [False, False]}.get(end, [True, True])


def test_a_box_refused_lets_the_panel_go_on(page, wiki):
    new(page, "Shed", description="- [ ] nails")
    new(page, "Other")
    page.goto("/tasks")
    pick(page, "Shed")
    held = held_route(page, "**/api/render-notes")
    box = panel(page).locator("#task-edit-preview input[type=checkbox]")
    box.click()
    pick(page, "Other")
    answers(page, "Shed", "Stay")
    held[0].abort()
    expect(page.get_by_text("The box wasn’t changed")).to_be_visible()
    shows(page, "Shed")
    pick(page, "Other")
    shows(page, "Other")
    saved(page)


def outside(page, task, **fields):
    """A change of the task by someone else; the page hasn't heard of it."""
    resp = page.request.put(f"/api/tasks/{task['id']}", data=fields)
    assert resp.ok, resp.text()


def reloads(page):
    """The list asks for its tasks again, as when its tab is shown again."""
    with page.expect_response(re.compile(r"/api/tasks(\?|$)")):
        page.evaluate("document.dispatchEvent(new Event('visibilitychange'))")
    settle(page)


def lines(page):
    return panel(page).locator(".task-outside")


def types_description(page, text):
    panel(page).get_by_role("button", name="Edit", exact=True).click()
    notes = task_notes(page).locator
    notes.fill(text)
    return notes


@pytest.mark.parametrize("told", ["the list", "the server"])
@pytest.mark.parametrize("answer", ["Take it", "Keep mine"])
@pytest.mark.parametrize("field", ["title", "description"])
def test_a_text_changed_here_and_elsewhere_is_asked_about(page, tasks, field, answer, told):
    """Known from the list or only from the server's 409: the foot shows the
    other text, Save waits for the answer, and is taken after it."""
    pick(page, "Two")
    p, saves = panel(page), []
    text = types_description(page, "Mine") if field == "description" else p.locator("#task-edit-title")
    text.fill("Mine")
    outside(page, tasks[1], **{field: "Theirs"})
    page.on("request", lambda r: saves.append(r.post_data_json) if r.method == "PUT" else None)
    if told == "the list":
        reloads(page)
        expect(lines(page)).to_have_count(1)
    text.press("Control+s")
    expect(page.get_by_text("Not saved: this task was changed meanwhile. Choose Take it or Keep mine first.")).to_be_visible()
    expect(page.get_by_text("close the dialog")).to_have_count(0)
    assert len(saves) == (told == "the server")
    expect(lines(page).locator("p")).to_have_text(f"The {field} was changed outside this panel.")
    expect(lines(page).locator(".task-outside-text")).to_have_text("Theirs")
    expect(text).to_have_value("Mine")
    expect(p.locator(".task-edit-actions").get_by_role("button")).to_have_text(["Take it", "Keep mine", "Save", "Discard"])
    assert stored(page, tasks[1]["id"])[field] == "Theirs"
    lines(page).get_by_role("button", name=answer).click()
    expect(lines(page)).to_have_count(0)
    panel_has_keys(page)
    if answer == "Take it":
        expect(text).to_have_value("Theirs")
        saved(page)
        return
    expect(text).to_have_value("Mine")
    p.get_by_role("button", name="Save", exact=True).click()
    saved(page)
    assert stored(page, tasks[1]["id"])[field] == "Mine"
    assert len(saves) == (2 if told == "the server" else 1)


def test_every_field_says_what_it_was_changed_to(page, wiki):
    page.request.post("/login")
    make_list(page, "shop")
    make_list(page, "house")
    t = new(page, "One", tags=["a"], due_date="2031-05-01", list="house")
    page.goto("/tasks")
    pick(page, "One")
    p = panel(page)
    p.locator("#task-edit-importance").select_option("low")
    p.locator("#task-edit-tags").fill("mine,")
    p.locator("#task-edit-more-repeat").click()
    p.locator("#task-edit-rec-type").select_option("daily")
    outside(page, t, importance="high", tags=["b", "c"], rec_type="weekly", rec_interval=2, rec_from="completion",
            due_date="2031-05-09", description="New", list="shop")
    reloads(page)
    expect(lines(page).locator("p")).to_have_text([
        "The tags were changed outside this panel.", "The importance was changed outside this panel.",
        "The repeat was changed outside this panel."])
    expect(lines(page).locator(".task-outside-text")).to_have_text(["#b #c", "High", "Every 2 weeks, from done"])
    # What nobody typed in has the new value.
    expect(p.locator("#task-edit-due")).to_have_value("2031-05-09")
    expect(p.locator("#task-edit-list")).to_have_value("shop")
    expect(task_notes(page).locator).to_have_value("New")
    for _ in range(3):
        lines(page).get_by_role("button", name="Take it").first.click()
    saved(page)
    expect(p.locator("#task-edit-rec-type")).to_have_value("weekly")
    expect(p.locator("#task-edit-rec-interval")).to_have_value("2")
    expect(p.locator(".tag-chip-label").filter(has_text="#")).to_have_text(["#b", "#c"])


def test_a_tick_on_the_row_while_something_is_typed(page, tasks):
    """The user's own change is taken in as anyone's: no 409 at Save, and in
    a description typed in it is asked about."""
    outside(page, tasks[1], description="- [ ] nails")
    page.reload()
    pick(page, "Two")
    page.keyboard.press("ArrowRight")
    title = panel(page).locator("#task-edit-title")
    title.fill("Mine")
    box = row(page, "Two").locator(".task-list-item-checkbox")
    box.click()
    expect(panel(page).locator("#task-edit-preview .task-list-item-checkbox")).to_be_checked()
    title.press("Control+s")
    saved(page)
    now = stored(page, tasks[1]["id"])
    assert now["title"] == "Mine" and now["description"].startswith("- [x] nails")
    types_description(page, "- [x] nails\n- [ ] glue")
    row(page, "Mine").locator(".task-list-item-checkbox").click()
    expect(lines(page).locator(".task-outside-text")).to_contain_text("- [ ] nails")
    expect(task_notes(page).locator).to_have_value("- [x] nails\n- [ ] glue")


def test_the_caret_and_a_comment_stay_through_a_refresh(page, tasks):
    """The same elements, focused as they were; what changed is there."""
    pick(page, "Two")
    p = panel(page)
    notes = types_description(page, "one\ntwo")
    notes.press("Control+s")
    saved(page)
    notes.evaluate("el => { el.focus(); el.setSelectionRange(5, 5); }")
    outside(page, tasks[1], description="new\none\ntwo", title="Theirs")
    reloads(page)
    expect(notes).to_have_value("new\none\ntwo")
    expect(notes).to_be_focused()
    assert notes.evaluate("el => el.selectionStart") == 9
    expect(p.locator("#task-edit-title")).to_have_value("Theirs")
    saved(page)
    p.get_by_role("button", name="Write a comment…").click()
    page.keyboard.type("half a though")
    page.keyboard.press("ArrowLeft")
    blurs = page.evaluate_handle("() => { const n = []; document.activeElement.addEventListener('blur', () => n.push(1)); return n; }")
    page.request.post(f"/api/tasks/{tasks[1]['id']}/comments", data={"text": "Theirs"})
    reloads(page)
    expect(p.locator(".task-comment-text")).to_have_text(["Theirs"])
    comment = task_comment(page).locator
    expect(comment).to_be_focused()
    assert comment.evaluate("el => el.selectionStart") == 12 and blurs.evaluate("n => n.length") == 0
    expect(comment).to_have_value("half a though")


def test_a_refresh_draws_nothing_again_that_is_as_it_was(page, tasks):
    """History stays open and what is in the comments the same elements."""
    page.request.post(f"/api/tasks/{tasks[1]['id']}/comments", data={"text": "Grey"})
    page.reload()
    pick(page, "Two")
    p = panel(page)
    p.locator("#task-edit-history > summary").click()
    kept = [page.evaluate_handle(f"document.querySelector('{sel}')") for sel in (".task-comment-btn", "#task-edit-history-list > li")]
    reloads(page)
    outside(page, tasks[1], importance="high")
    reloads(page)
    expect(p.locator("#task-edit-importance")).to_have_value("high")
    assert [el.evaluate("el => el.isConnected") for el in kept] == [True, True]
    expect(p.locator("#task-edit-history")).to_have_attribute("open", "")


@pytest.mark.parametrize("told", ["the list", "at Save"])
@pytest.mark.parametrize("answer", ["Take it", "Keep mine"])
def test_an_edited_comment_changed_elsewhere_is_asked_about(page, tasks, answer, told):
    url = f"/api/tasks/{tasks[1]['id']}/comments"
    comment = page.request.post(url, data={"text": "Grey"}).json()["comments"][0]
    page.reload()
    pick(page, "Two")
    p = panel(page)
    p.get_by_role("button", name="Edit comment").click()
    field = task_comment(page).locator
    field.fill("Grey, mine")
    page.request.put(f"{url}/{comment['id']}", data={"text": "Theirs"})
    texts = lambda: [c["text"] for c in stored(page, tasks[1]["id"])["comments"]]  # noqa: E731
    if told == "the list":
        reloads(page)
        expect(lines(page)).to_have_count(1)
    field.press("Control+Enter")
    expect(lines(page).locator("p")).to_have_text("The comment was changed outside this panel.")
    expect(lines(page).locator(".task-outside-text")).to_have_text("Theirs")
    expect(field).to_have_value("Grey, mine")
    assert texts() == ["Theirs"]
    lines(page).get_by_role("button", name=answer).click()
    expect(lines(page)).to_have_count(0)
    if answer == "Take it":
        expect(field).to_have_value("Theirs")
        saved(page)
        return
    field.press("Control+Enter")
    saved(page)
    expect(p.locator(".task-comment-text")).to_have_text(["Grey, mine"])
    assert texts() == ["Grey, mine"]


def anywhere(page, task):
    """The task as stored, closed or not."""
    both = page.request.get("/api/tasks").json() + page.request.get("/api/tasks/closed").json()
    return next(t for t in both if t["id"] == task["id"])


def test_a_ticked_task_changed_elsewhere_is_asked_about(page, tasks):
    """Its row stays, ticked, though the list no longer answers it: the task
    is asked for as it is."""
    pick(page, "Two")
    title = panel(page).locator("#task-edit-title")
    title.fill("Mine")
    row(page, "Two").locator(".task-checkbox").click()
    wait_until(page, lambda: anywhere(page, tasks[1]).get("closed_at"))
    outside(page, tasks[1], title="Theirs")
    title.press("Control+s")
    expect(lines(page).locator(".task-outside-text")).to_have_text("Theirs")
    lines(page).get_by_role("button", name="Keep mine").click()
    title.press("Control+s")
    saved_or_gone(page)
    assert anywhere(page, tasks[1])["title"] == "Mine"


def saved_or_gone(page):
    expect(page.locator(".task-panel[data-unsaved]")).to_have_count(0)


@pytest.mark.parametrize("closed", ["ticked here", "elsewhere", "deleted"])
def test_an_edited_comment_of_a_task_that_went_overwrites_nothing(page, tasks, closed):
    url = f"/api/tasks/{tasks[1]['id']}/comments"
    comment = page.request.post(url, data={"text": "Grey"}).json()["comments"][0]
    page.reload()
    pick(page, "Two")
    if closed == "ticked here":
        row(page, "Two").locator(".task-checkbox").click()
        wait_until(page, lambda: anywhere(page, tasks[1]).get("closed_at"))
    panel(page).get_by_role("button", name="Edit comment").click()
    field = task_comment(page).locator
    field.fill("Grey, mine")
    if closed == "elsewhere":
        outside(page, tasks[1], completed=True)
    page.request.put(f"{url}/{comment['id']}", data={"text": "Theirs"})
    writes = []
    page.on("request", lambda r: writes.append(r.url) if "/comments" in r.url else None)
    if closed == "deleted":   # in neither answer
        page.route(re.compile(r"/api/tasks(\?|$)"), lambda r: r.fulfill(json=[t for t in r.fetch().json() if t["id"] != tasks[1]["id"]]))
    field.press("Control+Enter")
    if closed == "deleted":
        expect(page.get_by_text("Comment not saved: this task is no longer in this list. Copy what you typed.")).to_be_visible()
    else:
        expect(lines(page).locator(".task-outside-text")).to_have_text("Theirs")
    expect(field).to_have_value("Grey, mine")
    expect(field).to_be_visible()
    assert writes == [] and [c["text"] for c in anywhere(page, tasks[1])["comments"]] == ["Theirs"]
    if closed == "deleted":
        return
    lines(page).get_by_role("button", name="Keep mine").click()
    field.press("Control+Enter")
    saved_or_gone(page)
    assert [c["text"] for c in anywhere(page, tasks[1])["comments"]] == ["Grey, mine"]


@pytest.mark.parametrize("field", ["description", "comment"])
def test_take_it_ends_the_fields_upload(page, tasks, field):
    """The link would land in the middle of the other's text."""
    url = f"/api/tasks/{tasks[1]['id']}/comments"
    comment = page.request.post(url, data={"text": "Grey"}).json()["comments"][0]
    page.reload()
    pick(page, "Two")
    p = panel(page)
    if field == "comment":
        p.get_by_role("button", name="Edit comment").click()
        text = task_comment(page).locator
        text.fill("Mine")
    else:
        text = types_description(page, "Mine")
    held = start_upload(page, p, field)
    if field == "comment":
        page.request.put(f"{url}/{comment['id']}", data={"text": "Theirs"})
    else:
        outside(page, tasks[1], description="Theirs")
    page.evaluate("document.dispatchEvent(new Event('visibilitychange'))")
    lines(page).get_by_role("button", name="Take it").click()
    expect(page.get_by_text("“one.txt” wasn’t attached: you took the other text.")).to_be_visible()
    with page.expect_response(re.compile("/upload|/files|/assets")):
        held[0].continue_()
    settle(page)
    expect(text).to_have_value("Theirs")
    saved(page)


@pytest.mark.parametrize("typed", [True, False])
def test_closed_that_cant_be_loaded_keeps_its_rows(page, tasks, typed):
    """An error answered as JSON isn't "no closed tasks"."""
    outside(page, tasks[1], completed=True)
    page.goto("/tasks?view=closed")
    pick(page, "Two")
    shows(page, "Two")
    if typed:
        panel(page).locator("#task-edit-title").fill("Mine")
    page.route("**/api/tasks/closed?*", lambda r: r.fulfill(status=500, json={"error": "no"}))
    with page.expect_response("**/api/tasks/closed?*"):
        page.evaluate("document.dispatchEvent(new Event('visibilitychange'))")
    settle(page)
    expect(page.locator(".task-item")).to_have_count(1)
    shows(page, "Mine" if typed else "Two")
    expect(panel(page).locator(".task-outside-words")).to_have_count(0)


@pytest.mark.parametrize("what", ["an edited comment", "a save after a lost one"])
def test_signed_out_is_said_at_the_load_before_a_write(page, tasks, what):
    page.request.post(f"/api/tasks/{tasks[1]['id']}/comments", data={"text": "Grey"})
    page.reload()
    pick(page, "Two")
    if what == "an edited comment":
        panel(page).get_by_role("button", name="Edit comment").click()
        field = task_comment(page).locator
    else:
        field = panel(page).locator("#task-edit-title")
    field.fill("Mine")
    if what != "an edited comment":
        page.route("**/api/tasks/*", lambda r: r.abort())
        field.press("Control+s")
        expect(page.get_by_text("Not saved: no answer from Zonewiki")).to_be_visible()
        page.unroute("**/api/tasks/*")
    page.context.clear_cookies()
    field.press("Control+Enter")
    expect(page.get_by_text("You are signed out. Sign in in another tab, then try again here.")).to_be_visible()
    expect(page.get_by_text("Comment not saved")).to_have_count(0)
    expect(field).to_have_value("Mine")
    unsaved(page)


@pytest.mark.parametrize("arrived", [True, False])
def test_an_edited_comment_without_an_answer_is_no_one_elses(page, tasks, arrived):
    page.request.post(f"/api/tasks/{tasks[1]['id']}/comments", data={"text": "Grey"})
    page.reload()
    pick(page, "Two")
    panel(page).get_by_role("button", name="Edit comment").click()
    field = task_comment(page).locator
    field.fill("one")

    def lost(route):
        if arrived:
            route.fetch()
        route.abort()
    page.route("**/comments/*", lost)
    field.press("Control+Enter")
    expect(page.get_by_text("Comment not saved: no answer from Zonewiki")).to_be_visible()
    page.unroute("**/comments/*")
    field.press("End")
    page.keyboard.type(" two")
    field.press("Control+Enter")
    saved(page)
    expect(lines(page)).to_have_count(0)
    assert [c["text"] for c in stored(page, tasks[1]["id"])["comments"]] == ["one two"]


@pytest.mark.parametrize("arrived", [True, False])
def test_a_save_that_ends_in_the_servers_error_may_be_written(page, tasks, arrived):
    pick(page, "Two")
    title = panel(page).locator("#task-edit-title")
    title.fill("Mine")

    def broken(route):
        if arrived:
            route.fetch()
        route.fulfill(status=502, content_type="text/html", body="<h1>Bad gateway</h1>")
    page.route("**/api/tasks/*", broken)
    title.press("Control+s")
    expect(page.get_by_text("Not saved: no answer from Zonewiki")).to_be_visible()
    expect(page.get_by_text("Update rejected")).to_have_count(0)
    page.unroute("**/api/tasks/*")
    saves = []
    page.on("response", lambda r: saves.append((r.status, r.request.post_data_json)) if r.request.method == "PUT" else None)
    title.press("End")
    page.keyboard.type(", and on")
    title.press("Control+s")
    saved(page)
    assert saves == [(200, {"title": "Mine, and on", "was": {"title": "Mine" if arrived else "Two"}})]


def test_the_foots_lines_are_heard_and_answered_one_after_the_other(page, tasks):
    """The live region is rendered before it has text, taking no room; an
    answer leads to the next line, Enter held down answers one."""
    pick(page, "Two")
    p = panel(page)
    region = p.locator("#task-edit-outside")

    def rendered():
        assert region.evaluate("el => [getComputedStyle(el).display !== 'none', el.offsetWidth, el.getClientRects().length]") == [True, 0, 1]
    rendered()
    p.locator("#task-edit-title").fill("Mine")
    types_description(page, "Mine")
    rendered()
    p.locator("#task-edit-importance").select_option("low")
    outside(page, tasks[1], title="Theirs", description="Theirs", importance="high")
    reloads(page)
    expect(lines(page)).to_have_count(3)
    keep = lines(page).get_by_role("button", name="Keep mine")
    keep.nth(1).focus()
    page.keyboard.down("Enter")
    page.keyboard.down("Enter")
    page.keyboard.up("Enter")
    expect(lines(page).locator("p")).to_have_text(["The title was changed outside this panel.", "The importance was changed outside this panel."])
    expect(keep.nth(1)).to_be_focused()
    page.keyboard.press("Enter")
    expect(keep.first).to_be_focused()
    page.keyboard.press("Enter")
    expect(lines(page)).to_have_count(0)
    panel_has_keys(page)


def test_an_open_comment_nobody_typed_in_takes_the_change(page, tasks):
    url = f"/api/tasks/{tasks[1]['id']}/comments"
    comment = page.request.post(url, data={"text": "Grey"}).json()["comments"][0]
    page.reload()
    pick(page, "Two")
    panel(page).get_by_role("button", name="Edit comment").click()
    page.request.put(f"{url}/{comment['id']}", data={"text": "Theirs"})
    reloads(page)
    expect(task_comment(page).locator).to_have_value("Theirs")
    saved(page)
    page.keyboard.press("Escape")
    expect(panel(page).locator(".task-comment-text")).to_have_text(["Theirs"])


@pytest.mark.parametrize("arrived", [True, False])
def test_a_save_without_an_answer_is_looked_for_before_the_next(page, tasks, arrived):
    pick(page, "Two")
    title = panel(page).locator("#task-edit-title")
    title.fill("Mine")
    statuses = []

    def lost(route):
        if arrived:
            route.fetch()
        route.abort()
    page.route("**/api/tasks/*", lost)
    title.press("Control+s")
    expect(page.get_by_text("Not saved: no answer from Zonewiki")).to_be_visible()
    unsaved(page)
    page.unroute("**/api/tasks/*")
    page.on("response", lambda r: statuses.append(r.status) if r.request.method == "PUT" else None)
    title.press("End")
    page.keyboard.type(", and on")
    title.press("Control+s")
    saved(page)
    assert stored(page, tasks[1]["id"])["title"] == "Mine, and on"
    assert statuses == [200]


def test_without_a_list_an_unanswered_save_stays_as_typed(page, tasks):
    pick(page, "Two")
    title = panel(page).locator("#task-edit-title")
    title.fill("Mine")
    page.route(re.compile("/api/tasks"), lambda r: r.abort())
    for _ in range(2):
        title.press("Control+s")
        expect(page.get_by_text("Not saved: no answer from Zonewiki").last).to_be_visible()
        expect(panel(page).locator("#task-edit-state")).to_have_text("")
        unsaved(page)
        expect(title).to_have_value("Mine")
    page.unroute(re.compile("/api/tasks"))


def test_a_row_that_went_leaves_the_text_and_says_so(page, tasks):
    """Closed elsewhere: Save still tries; changed as well, it can only be copied."""
    pick(page, "Two")
    title = panel(page).locator("#task-edit-title")
    title.fill("Mine")
    outside(page, tasks[1], title="Theirs", completed=True)
    reloads(page)
    words = panel(page).locator(".task-outside-words")
    expect(words).to_have_text("This task is no longer in this list. What you typed isn’t saved yet.")
    unsaved(page)
    title.press("Control+s")
    expect(words).to_have_text("This task was changed and is no longer in this list. Copy what you typed.")
    expect(title).to_have_value("Mine")
    panel(page).get_by_role("button", name="Discard").click()
    says(page, SELECT)


def test_a_row_that_went_is_saved_all_the_same(page, tasks):
    pick(page, "Two")
    title = panel(page).locator("#task-edit-title")
    title.fill("Mine")
    outside(page, tasks[1], completed=True)
    reloads(page)
    title.press("Control+s")
    says(page, SELECT)
    closed = page.request.get("/api/tasks/closed").json()
    assert [t["title"] for t in closed] == ["Mine"]


def test_closed_keeps_its_rows_and_the_panel_through_a_refresh(page, tasks):
    outside(page, tasks[1], completed=True)
    page.goto("/tasks?view=closed")
    pick(page, "Two")
    shows(page, "Two")
    held = []
    page.route("**/api/tasks/closed?*", lambda r: r.fallback() if held else held.append(r))
    page.evaluate("document.dispatchEvent(new Event('visibilitychange'))")
    wait_until(page, lambda: held, settled=False)
    expect(page.locator(".task-item")).to_have_count(1)
    shows(page, "Two")
    outside(page, tasks[1], title="Theirs")
    held[0].continue_()
    shows(page, "Theirs")


def test_what_was_typed_stays_to_copy_once_a_task_is_only_read(page, wiki):
    """Moved elsewhere to a list the user only reads (the page's word for it
    put in here): text and comment are there, nothing to save; Discard shows
    the task."""
    page.request.post("/login")
    make_list(page, "locked")
    make_list(page, "shop")
    task = new(page, "Paint", description="Old", list="shop")

    def only_reads(route):
        got = route.fetch()
        body, n = re.subn(r"(&#34;ref&#34;:&#34;[^&]*locked&#34;)", r"\1,&#34;reads&#34;:true", got.text())
        assert n
        route.fulfill(response=got, body=body)
    page.route(re.compile(r"/tasks$"), lambda r: only_reads(r) if r.request.is_navigation_request() else r.fallback())
    page.goto("/tasks")
    pick(page, "Paint")
    p = panel(page)
    notes = types_description(page, "Mine")
    p.get_by_role("button", name="Write a comment…").click()
    page.keyboard.type("Half")
    outside(page, task, list="locked")
    reloads(page)
    expect(p.locator(".task-outside-words")).to_have_text("You can only read this task now. What you typed isn’t saved: copy what you need.")
    expect(p.locator(".task-edit-actions").get_by_role("button")).to_have_text(["Discard"])
    for field, text in ((notes, "Mine"), (task_comment(page).locator, "Half")):
        expect(field).to_be_visible()
        expect(field).to_have_value(text)
        expect(field).to_have_js_property("readOnly", True)
    p.get_by_role("button", name="Discard").click()
    expect(p.locator("#task-edit-preview")).to_have_text("Old")


@pytest.mark.task_dialog
def test_a_text_changed_elsewhere_keeps_the_dialogs_words(page, tasks):
    pick(page, "Two")
    page.keyboard.press("Enter")
    title = page.locator("#task-edit-modal #task-edit-title")
    title.fill("Mine")
    page.request.put(f"/api/tasks/{tasks[1]['id']}", data={"title": "Theirs"})
    title.press("Control+s")
    expect(page.get_by_text("Copy what you wrote, close the dialog and open the task again.")).to_be_visible()
    expect(title).to_have_value("Mine")


@pytest.mark.parametrize("answer", ["taken", "typed on", "refused"])
def test_save_waits_for_a_comment_on_its_way(page, tasks, answer):
    """Add, then Save before its answer: the rest is saved after it."""
    pick(page, "Two")
    p = panel(page)
    p.locator("#task-edit-title").fill("Two, typed")
    p.get_by_role("button", name="Write a comment…").click()
    page.keyboard.type("On")
    held = held_route(page, "**/api/tasks/*/comments")
    p.get_by_role("button", name="Add", exact=True).click()
    wait_until(page, lambda: held, settled=False)
    if answer == "typed on":
        task_comment(page).locator.press("End")
        page.keyboard.type(" Saturday")
    p.get_by_role("button", name="Save", exact=True).click()
    held[0].fulfill(**REFUSED) if answer == "refused" else held[0].continue_()
    if answer == "refused":
        expect(page.get_by_text("Someone changed it.")).to_have_count(1)
        expect(p.get_by_role("button", name="Discard")).to_be_enabled()
        unsaved(page)
        assert stored(page, tasks[1]["id"])["title"] == "Two" and len(held) == 1
        return
    saved(page)
    now = stored(page, tasks[1]["id"])
    assert (now["title"], [c["text"] for c in now["comments"]]) == ("Two, typed", ["On Saturday" if answer == "typed on" else "On"])


def test_a_second_add_keeps_the_new_task_chosen(page, tasks):
    pick(page, "Two")
    p = panel(page)
    p.get_by_role("button", name="Write a comment…").click()
    page.keyboard.type("On Saturday")
    held = held_route(page, "**/api/tasks/*/comments")
    p.get_by_role("button", name="Add", exact=True).click()
    wait_until(page, lambda: held, settled=False)
    page.locator("#task-add-btn").click()
    p.get_by_role("button", name="Add", exact=True).click()
    held[0].continue_()
    expect(page.locator("#task-edit-modal")).to_be_visible()
    assert len(held) == 1


@pytest.mark.parametrize("body", ["{}", "[]", '{"ok": true}', "null", ""])
@pytest.mark.parametrize("what", ["the task", "a comment"])
def test_an_answer_that_isnt_the_task_is_no_save(page, tasks, what, body):
    pick(page, "Two")
    p = panel(page)
    odd = lambda r: r.fulfill(status=200, content_type="application/json", body=body) if r.request.method != "GET" else r.fallback()  # noqa: E731
    page.route("**/api/tasks/**", odd)
    if what == "the task":
        p.locator("#task-edit-title").fill("Two, typed")
    else:
        p.get_by_role("button", name="Write a comment…").click()
        page.keyboard.type("On Saturday")
    page.keyboard.press("Control+s")
    expect(page.get_by_text("Not saved: no answer from Zonewiki" if what == "the task" else "Comment not saved: no answer from Zonewiki")).to_be_visible()
    unsaved(page)
    expect(p.locator("#task-edit-state")).to_have_text("")
    page.unroute("**/api/tasks/**")
    page.keyboard.press("Control+s")
    saved(page)


@pytest.mark.parametrize("then", ["alone", "another begun", "another begun, no Add", "with Save"])
def test_a_comments_cancel_drops_it_while_it_waits(page, tasks, then):
    """Its Add waits for a file: put away, it isn't saved when that is there,
    nor the next one before its own Add; the file's link goes nowhere."""
    pick(page, "Two")
    p = panel(page)
    if then == "with Save":
        p.locator("#task-edit-title").fill("Two, typed")
    held = start_upload(page, p, "comment")
    if then == "with Save":
        page.keyboard.press("Control+s")
    elif "no Add" not in then:
        p.get_by_role("button", name="Add", exact=True).click()
    p.locator("#task-edit-comment-cancel").click()
    expect(page.get_by_text("“one.txt” wasn’t attached: you cancelled the comment.")).to_be_visible()
    if then == "with Save":
        saved(page)                               # the save waits for that file no longer
    if "another begun" in then:
        p.get_by_role("button", name="Write a comment…").click()
        page.keyboard.type("Another")
    with page.expect_response("**/api/upload"):
        held[0].continue_()
    settle(page)
    if "another begun" in then:
        expect(task_comment(page).locator).to_have_value("Another")
        unsaved(page)
    else:
        saved(page)
    now = stored(page, tasks[1]["id"])
    assert not now.get("comments")
    assert now["title"] == ("Two, typed" if then == "with Save" else "Two")


def test_a_change_from_outside_waits_for_the_field_to_be_left(page, tasks):
    """Only a blank typed yet, which counts as nothing: it stays, and what
    comes next goes behind it; left, the panel has the task as it is."""
    pick(page, "Two")
    page.keyboard.press("Enter")
    title = panel(page).locator("#task-edit-title")
    page.keyboard.press("End")
    page.keyboard.type(" ")
    saved(page)
    page.request.put(f"/api/tasks/{tasks[1]['id']}", data={"importance": "high"})
    new(page, "Four")
    page.evaluate("document.dispatchEvent(new Event('visibilitychange'))")
    expect(page.locator(".task-item")).to_have_count(4)
    page.keyboard.type("x")
    expect(title).to_have_value("Two x")
    page.keyboard.press("Backspace")
    title.press("Escape")
    expect(panel(page).locator("#task-edit-importance")).to_have_value("high")


def test_wont_do_and_a_comment_in_the_panel(page, tasks):
    pick(page, "Two")
    p = panel(page)
    page.keyboard.press("l")
    p.get_by_role("button", name="Write a comment…").click()
    page.keyboard.type("Later")
    p.get_by_role("button", name="Add", exact=True).click()
    expect(p.locator(".task-comment-text")).to_have_text("Later")
    saved(page)
    p.get_by_role("button", name="Won't do").click()
    says(page, SELECT)
    assert tasks[1]["id"] not in [t["id"] for t in page.request.get("/api/tasks").json()]


def test_a_click_on_the_panels_text_leaves_the_task_alone(page, tasks):
    """The keys after it aren't the list's; Esc gives them back."""
    pick(page, "Two")
    panel(page).click(position={"x": 5, "y": 5})
    page.keyboard.press("j")
    page.keyboard.press("Space")
    expect(row(page, "Two")).to_have_class(re.compile("task-selected"))
    shows(page, "Two")
    page.keyboard.press("Escape")
    page.keyboard.press("j")
    expect(panel(page).locator("#task-edit-title")).not_to_have_value("Two")


def test_the_panel_keeps_up_with_its_task(page, tasks):
    """Changed by a key on its row; History stays open. Gone from the list
    (won't do), the panel follows the selection."""
    pick(page, "Two")
    shows(page, "Two")
    p = panel(page)
    p.locator("#task-edit-history > summary").click()
    page.keyboard.press("Escape")
    page.keyboard.press("i")
    expect(p.locator("#task-edit-importance")).to_have_value("high")
    expect(p.locator("#task-edit-history")).to_have_attribute("open", "")
    filter_field(page).fill("One")
    expect(page.locator(".task-item")).to_have_count(1)
    says(page, SELECT)
    pick(page, "One")
    shows(page, "One")
    page.keyboard.press("Delete")
    says(page, SELECT)


def test_a_drag_opens_nothing_until_it_ends(page, tasks):
    pick(page, "One")
    shows(page, "One")
    box = box_of(row(page, "Three"))
    page.mouse.move(box["x"] + 200, box["y"] + 10)
    page.mouse.down()
    expect(row(page, "Three")).to_have_class(re.compile("task-selected"))
    shows(page, "One")
    page.mouse.up()
    shows(page, "Three")


def test_the_panel_follows_a_drag_that_reorders(page, tasks):
    """The drop draws the list again, so the row dragged is out of the page
    when its drag ends."""
    page.goto("/tasks?view=open&group=none")
    titles = page.locator(".task-item .task-title")
    expect(titles).to_have_count(3)
    first, _, last = titles.all_inner_texts()
    pick(page, first)
    shows(page, first)
    row(page, last).drag_to(row(page, first), target_position={"x": 200, "y": 3})
    expect(titles.first).to_have_text(last)
    expect(row(page, last)).to_have_class(re.compile("task-selected"))
    shows(page, last)


def test_the_panel_follows_a_press_whose_end_got_lost(page, tasks):
    """The mouse button's coming up reached nothing: the next move ends the press."""
    pick(page, "One")
    shows(page, "One")
    box = box_of(row(page, "Three"))
    page.evaluate("window.addEventListener('mouseup', e => e.stopImmediatePropagation(), true)")
    page.mouse.move(box["x"] + 200, box["y"] + 10)
    page.mouse.down()
    page.mouse.up()
    expect(row(page, "Three")).to_have_class(re.compile("task-selected"))
    shows(page, "One")
    page.mouse.move(box["x"] + 210, box["y"] + 10)
    shows(page, "Three")


def test_a_task_is_seen_once_it_stood_in_the_panel(page, new_page, wiki, monkeypatch):
    """bob's task for alice: passed by with j it stays new, after a second
    in the panel it is seen."""
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", ""), "bob": ("pw", "")})
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    make_list(page, "team")
    bob = new_page()
    bob.request.post("/login", form={"username": "bob", "password": "pw"})
    ids = [new(bob, t, list="team", assignee="alice")["id"] for t in ("Passed", "Stood")]
    seen = lambda i: any(e["event"] == "seen" for e in stored(page, i).get("history") or [])  # noqa: E731
    page.clock.install()
    page.goto("/tasks?list=team")
    pick(page, "Passed")
    shows(page, "Passed")
    page.clock.run_for(600)
    pick(page, "Stood")
    shows(page, "Stood")
    page.clock.run_for(600)
    assert not seen(ids[0]) and not seen(ids[1])
    page.clock.run_for(600)
    wait_until(page, lambda: seen(ids[1]))
    assert not seen(ids[0])
    expect(panel(page).locator("#task-edit-followers")).to_be_attached()


def paint_only_read(page, monkeypatch, description):
    """The Tasks page of vera, who only reads the task Paint, on that task."""
    monkeypatch.setattr(settings, "USERS", {**settings.USERS, "vera": ("pw", "")})
    monkeypatch.setattr(settings, "USER_SETTINGS", {"vera": {"role": "viewer"}})
    make_list(page, "shop")
    t = new(page, "Paint", description=description, list="shop")
    t = page.request.post(f"/api/tasks/{t['id']}/comments", data={"text": "Grey"}).json()
    page.request.post("/logout")
    page.request.post("/login", form={"username": "vera", "password": "pw"})
    page.goto("/tasks?list=shop")
    pick(page, "Paint")
    return t


def test_who_only_reads_sees_in_the_panel_what_the_dialog_shows(page, wiki, monkeypatch):
    paint_only_read(page, monkeypatch, "Two coats")
    shows(page, "Paint")
    expect(panel(page).locator("#task-edit-preview p")).to_have_text("Two coats")
    form = page.locator("#task-edit-form")
    inside = lambda: re.sub(r"\s+", " ", form.locator(".task-edit-extras, .task-comments, .task-notes-preview").all_inner_texts().__str__())  # noqa: E731
    beside = inside()
    modal = in_dialog(page, "Paint")
    expect(modal.get_by_role("button", name="Close")).to_be_visible()
    expect(modal.locator("#task-edit-preview p")).to_have_text("Two coats")
    assert inside() == beside
    modal.get_by_role("button", name="Close").click()
    shows(page, "Paint")


PASTE = """(el, { file, text }) => {
    const dt = new DataTransfer();
    if (file) dt.items.add(new File(['hello'], file, { type: 'text/plain' }));
    else dt.setData('text/plain', text);
    el.dispatchEvent(new ClipboardEvent('paste', { clipboardData: dt, bubbles: true, cancelable: true }));
}"""


@pytest.mark.parametrize("width", [900, 1440])
def test_f2_in_a_dialog_only_read_changes_nothing(page, wiki, monkeypatch, width):
    text = "- [ ] first coat\n- [ ] second coat"
    paint_only_read(page, monkeypatch, text)
    modal = in_dialog(page, "Paint")
    page.set_viewport_size({"width": width, "height": 800})
    ticks = modal.locator("#task-edit-preview input[type=checkbox]")
    expect(ticks).to_have_count(2)
    page.keyboard.press("F2")
    field = task_notes(modal).locator
    expect(field).to_be_visible()
    expect(field).not_to_be_editable()
    field.click()
    page.keyboard.type("more")
    task_notes(modal).expect_text(text)
    with page.expect_response("**/api/render-notes"):
        page.keyboard.press("F2")
    expect(field).to_be_hidden()
    expect(ticks).to_have_count(2)
    for i in range(2):
        expect(ticks.nth(i)).to_be_disabled()


def test_a_field_only_read_uploads_nothing_and_asks_no_links_name(page, wiki, monkeypatch):
    paint_only_read(page, monkeypatch, "Two coats")
    sent = []
    page.on("request", lambda r: sent.append(r.url) if "/api/upload" in r.url else None)
    asks = page.locator("#url-name-modal")
    title = page.locator("#task-edit-title")
    url = {"text": "https://example.com/a"}
    shows(page, "Paint")
    title.evaluate(PASTE, url)                 # in the panel
    expect(asks).to_be_hidden()
    in_dialog(page, "Paint")
    title.evaluate(PASTE, url)
    page.keyboard.press("F2")
    field = task_notes(page).locator
    expect(field).to_be_visible()
    field.evaluate(PASTE, url)
    expect(asks).to_be_hidden()
    field.evaluate(PASTE, {"file": "one.txt"})
    drop_upload(page, field, "two.txt")
    with page.expect_response("**/api/render-notes"):      # one later than an upload's would be
        page.keyboard.press("F2")
    assert sent == []
    task_notes(page).expect_text("Two coats")


def test_sharing_mode_has_the_panel_as_the_dialog(page, tasks):
    page.context.add_cookies([{"name": "zone-sharing", "value": "1", "url": page.url}])
    page.reload()
    expect(page.locator("html.sharing")).to_have_count(1)
    says(page, SELECT)
    pick(page, "Two")
    shows(page, "Two")
    expect(panel(page).locator("#task-edit-assignee-field")).to_have_count(0)


@pytest.mark.parametrize("window", [TABLET, PHONE])
def test_no_panel_without_the_room(page, tasks, window):
    """The form stays in the dialog, and one narrowed away gives it back."""
    pick(page, "Two")
    shows(page, "Two")
    page.set_viewport_size(window)
    expect(panel(page)).to_be_hidden()
    pick(page, "One")
    page.keyboard.press("Enter")
    modal = page.locator("#task-edit-modal")
    expect(modal.locator("#task-edit-title")).to_have_value("One")
    page.keyboard.press("Escape")
    expect(modal).not_to_be_visible()
    page.set_viewport_size({"width": 1280, "height": 800})
    shows(page, "One")


def test_no_panel_beside_an_embed(page, wiki):
    new(page, "Two")
    list_page(page, wiki, "main/garden", "# Garden\n\n[[tasks:]]\n")
    page.goto("/page/main/garden")
    pick(page, "Two")
    expect(page.locator(".task-panel")).to_have_count(0)
    page.keyboard.press("Enter")
    expect(page.locator("#task-edit-modal")).to_be_visible()


def boxes(page):
    return [box_of(page.locator(s)) for s in ("main .sheet", ".task-panel", "main > .top-bar")]


@pytest.mark.parametrize("width", [1280, 1440, 1920])
def test_the_list_and_the_panel_are_centred_in_the_room(page, tasks, width):
    page.set_viewport_size({"width": width, "height": 800})
    pick(page, "Two")
    shows(page, "Two")
    sheet, side, top = boxes(page)
    assert sheet["width"] <= 768 and 420 <= side["width"] <= 600
    assert abs(side["x"] - sheet["x"] - sheet["width"] - 24) < 1
    left = box_of(page.locator("body > .sidebar"))["width"]
    right = page.evaluate("document.documentElement.clientWidth")
    assert abs((sheet["x"] - left) - (right - side["x"] - side["width"])) < 2
    assert abs(sheet["x"] - top["x"]) < 1 and abs(top["x"] + top["width"] - side["x"] - side["width"]) < 1
    assert page.evaluate("document.documentElement.scrollWidth <= document.documentElement.clientWidth")
    if width == 1920:
        assert (sheet["width"], side["width"]) == (768, 600)


def test_the_panel_asks_for_room_in_the_texts_size(large_text_browser, base_url, wiki):  # noqa: F811
    """At twice the usual text size it takes twice the room."""
    ctx, page = _new_page(large_text_browser, base_url)
    new(page, "Two")
    page.goto("/tasks")
    pick(page, "Two")
    for width in (1600, 1920, 2560):
        page.set_viewport_size({"width": width, "height": 900})
        still(page)
        sheet = box_of(page.locator("main .sheet"))
        if width < 2560:
            expect(panel(page)).to_be_hidden()
            assert sheet["width"] > 1000
        else:
            shows(page, "Two")
            assert 840 <= box_of(panel(page))["width"] <= 1200 and sheet["width"] >= 1032
    ctx.close()


def test_a_long_task_scrolls_in_the_panel(page, wiki):
    new(page, "Long", description="\n\n".join(f"Line {i}" for i in range(80)))
    new(page, "Short")
    page.goto("/tasks")
    pick(page, "Long")
    expect(panel(page).locator("#task-edit-preview p")).to_have_count(80)
    box = box_of(panel(page))
    assert box["y"] + box["height"] <= 800        # whole in the window, the page not scrolled
    panel(page).evaluate("el => { el.scrollTop = 500; }")
    pick(page, "Short")
    shows(page, "Short")
    pick(page, "Long")
    assert panel(page).evaluate("el => el.scrollTop") == 0


def in_a_line(page):
    """Nothing stands out of the panel sideways, nor makes it or the page
    scroll, and nothing lies under the title's ⋯."""
    assert page.evaluate("""() => {
        const p = document.querySelector('.task-panel'), box = p.getBoundingClientRect(), root = document.documentElement;
        const wide = [p, root].filter(el => el.scrollWidth > el.clientWidth).map(el => el.className || 'page');
        const menu = p.querySelector('.task-panel-menu').getBoundingClientRect();
        if (p.querySelector('[name="title"]').getBoundingClientRect().right > menu.left) wide.push('the title');
        for (const el of p.querySelectorAll('*')) {
            const r = el.getBoundingClientRect();
            if (r.width > 1 && !el.closest('.format-bar') && (r.left < box.left || r.right > box.right)) wide.push(el.className || el.tagName);
        }
        return wide;
    }""") == []


@pytest.mark.parametrize("size", [1280, 1440, "text at 200%"])
def test_the_panels_look(size, request, base_url, wiki):
    """The title as a heading with ⋯ beside it, then a line for each field,
    the description and the comments, all from one edge; nothing scrolls
    sideways, whatever is long."""
    large = size == "text at 200%"
    browser = request.getfixturevalue("large_text_browser" if large else "browser")
    ctx, page = _new_page(browser, base_url, viewport={"width": 2700 if large else size, "height": 900})
    page.request.post("/login")
    t = new(page, "A title much longer than the panel is wide, " * 3, tags=["long-" * 30, "b"],
            due_date="2031-05-01", description="Text " * 40 + "w" * 200)
    new(page, "Two")
    page.goto("/tasks")
    pick(page, "Two")
    p, rem = panel(page), 32 if large else 16
    title, menu = p.locator("#task-edit-title"), p.get_by_role("button", name="Task actions")
    still(page)
    assert title.evaluate("e => getComputedStyle(e).fontSize") == f"{rem * 3 // 2}px"
    assert "Serif" not in title.evaluate("e => getComputedStyle(e).fontFamily")
    head, dots = box_of(title), box_of(menu)
    assert abs(head["y"] + head["height"] / 2 - dots["y"] - dots["height"] / 2) < 2
    assert abs(dots["x"] + dots["width"] + 1.5 * rem + 1 - box_of(p)["x"] - box_of(p)["width"]) < 2
    expect(p.get_by_role("textbox", name="Title")).to_have_value("Two")
    expect(p.get_by_role("textbox", name="Tags")).to_be_visible()
    order = [box_of(p.locator(f))["y"] for f in (
        "#task-edit-title", '[data-date-trigger="task-edit-start"]', '[data-date-trigger="task-edit-due"]',
        "#task-edit-importance", "#task-edit-tags", "#task-edit-more", ".task-notes-field", "#task-edit-comments")]
    assert order == sorted(order) and len(set(order)) == len(order)
    names = [box_of(p.get_by_text(name, exact=True))["x"] for name in ("Start", "Due", "Importance", "Description")]
    assert max(names) - min(names) < 1.5
    row(page, t["title"].strip()).locator(".task-title").click()
    expect(title).to_have_value(t["title"].strip())
    still(page)
    in_a_line(page)
    title.fill("Mine")
    types_description(page, "Mine")
    outside(page, t, title="Theirs " * 30, description="w" * 300)
    reloads(page)
    expect(lines(page)).to_have_count(2)
    still(page)
    in_a_line(page)
    take, keep = (box_of(lines(page).first.get_by_role("button", name=n)) for n in ("Take it", "Keep mine"))
    assert keep["x"] - take["x"] - take["width"] >= .45 * rem
    ctx.close()


def frame(loc):
    return loc.evaluate("e => getComputedStyle(e).borderTopColor")


def test_a_quiet_fields_frame_shows_when_it_is_used(page, tasks):
    pick(page, "Two")
    p = panel(page)
    title, due = p.locator("#task-edit-title"), p.locator(".task-prop:has(#task-edit-due)")
    none = "rgba(0, 0, 0, 0)"
    assert frame(title) == frame(due) == none
    title.hover()
    assert frame(title) != none
    due.hover()
    assert frame(due) != none and frame(title) == none
    for field, framed in ((title, title), (due.get_by_role("button"), due), (p.locator("#task-edit-tags"), p.locator(".task-field:has(#task-edit-tags)"))):
        field.focus()
        assert framed.evaluate("e => [getComputedStyle(e).outlineStyle, getComputedStyle(e).outlineWidth]") == ["solid", "2px"]
    # With the system's few colours it is always there (and on a touch screen, below).
    page.emulate_media(forced_colors="active")
    expect(due).not_to_have_css("border-top-color", none)


def test_tab_goes_through_the_panel_as_it_looks(page, tasks):
    pick(page, "Two")
    p = panel(page)
    p.get_by_role("button", name="Task actions").focus()
    seen = []
    for _ in range(5):
        page.keyboard.press("Tab")
        seen.append(page.evaluate("document.activeElement.dataset.dateTrigger || document.activeElement.id"))
    assert seen == ["task-edit-title", "task-edit-start", "task-edit-due", "task-edit-importance", "task-edit-tags"]


def test_the_panels_menu_is_the_rows_and_takes_no_text(page, tasks):
    pick(page, "Two")
    p, menu = panel(page), page.get_by_role("menu")
    dots, title = p.get_by_role("button", name="Task actions"), p.locator("#task-edit-title")
    row(page, "Two").hover()
    row(page, "Two").locator(".task-menu-btn").click()
    of_row = menu.inner_text()
    page.keyboard.press("Escape")
    dots.click()
    assert menu.inner_text() == of_row
    page.keyboard.press("Escape")
    expect(menu).to_have_count(0)
    expect(dots).to_be_focused()
    title.fill("Two, typed")
    for act in ("Start today", "Importance…"):
        dots.click()
        menu.get_by_role("menuitem", name=act).click()
    menu.get_by_role("menuitem", name="High").click()
    wait_until(page, lambda: stored(page, tasks[1]["id"]).get("importance") == "high")
    expect(p.locator("#task-edit-importance")).to_have_value("high")
    expect(p.locator('[data-date-trigger="task-edit-start"]')).to_have_text("Today")
    expect(title).to_have_value("Two, typed")
    unsaved(page)
    dots.click()
    menu.get_by_role("menuitem", name="Won't do").click()
    expect(row(page, "Two")).to_have_count(0)
    expect(title).to_have_value("Two, typed")
    unsaved(page)
    p.get_by_role("button", name="Discard").click()
    says(page, SELECT)
    expect(dots).to_be_hidden()
    # Closed elsewhere it has no row, so no menu either.
    pick(page, "One")
    title.fill("One, typed")
    outside(page, tasks[0], completed=True)
    reloads(page)
    expect(p.locator(".task-outside-words")).to_be_visible()
    expect(dots).to_be_disabled()
    expect(title).to_have_value("One, typed")


def test_the_panels_menu_is_its_tasks_alone(page, tasks):
    """Also while several are selected, whose menu a row's ⋯ is."""
    pick(page, "One")
    p, menu = panel(page), page.get_by_role("menu")
    dots, title = p.get_by_role("button", name="Task actions"), p.locator("#task-edit-title")
    title.fill("One, typed")
    pick(page, "Two", modifiers=["Control"])
    row(page, "Two").hover()
    row(page, "Two").locator(".task-menu-btn").click()
    expect(menu.locator(".task-menu-title")).to_have_text("2 tasks")
    page.keyboard.press("Escape")
    dots.click()
    expect(menu.locator(".task-menu-title")).to_have_text("One")
    expect(menu.get_by_role("menuitem", name="Edit…")).to_be_visible()
    menu.get_by_role("menuitem", name="Start today").click()
    wait_until(page, lambda: stored(page, tasks[0]["id"]).get("start_date"))
    dots.click()
    menu.get_by_role("menuitem", name="Won't do").click()
    expect(row(page, "One")).to_have_count(0)
    settle(page)
    two = stored(page, tasks[1]["id"])
    assert not two.get("start_date") and not two.get("closed_at")
    expect(title).to_have_value("One, typed")
    unsaved(page)


def test_the_panels_menu_is_there_beside_a_task_only_read(page, wiki, monkeypatch):
    """vera reads the main space alone, and writes her own tasks."""
    monkeypatch.setattr(settings, "USERS", {"bob": ("pw", "t1"), "vera": ("pw", "t2")})
    monkeypatch.setattr(settings, "USER_SETTINGS", {"bob": {"role": "admin"}})
    page.request.post("/login", form={"username": "bob", "password": "pw"})
    make_list(page, "shop")
    new(page, "Paint", list="shop")
    main_members(wiki, "bob, vera:reads")
    page.request.post("/logout")
    page.request.post("/login", form={"username": "vera", "password": "pw"})
    new(page, "Mine")
    page.goto("/tasks")
    pick(page, "Paint")
    expect(panel(page).locator("#task-edit-title")).not_to_be_editable()
    pick(page, "Mine")
    panel(page).locator("#task-edit-title").fill("Mine, typed")
    pick(page, "Paint", modifiers=["Control"])
    panel(page).get_by_role("button", name="Task actions").click()
    expect(page.get_by_role("menu").locator(".task-menu-title")).to_have_text("Mine")
    expect(page.get_by_role("menuitem", name="Won't do")).to_be_visible()


def test_edit_in_the_panels_menu_needs_no_row(page, tasks):
    pick(page, "One")
    p = panel(page)
    title = p.locator("#task-edit-title")
    title.fill("One, typed")
    filter_field(page).fill("Three")
    expect(row(page, "One")).to_have_count(0)
    p.get_by_role("button", name="Task actions").click()
    page.get_by_role("menuitem", name="Edit…").click()
    expect(title).to_be_focused()
    expect(title).to_have_value("One, typed")
    expect(page.get_by_text("changes that aren’t saved")).to_have_count(0)
    expect(page.locator("#task-edit-modal")).to_be_hidden()


def test_a_fingers_panel(new_page, wiki):
    """The title is no smaller, the fields and ⋯ are as high as a finger's,
    and a frame is always there."""
    page = new_page(viewport={"width": 1366, "height": 1000}, has_touch=True)
    new(page, "Two", tags=["a"])
    page.goto("/tasks")
    row(page, "Two").locator(".task-title").tap()
    shows(page, "Two")
    still(page)
    p = panel(page)
    title, due = p.locator("#task-edit-title"), p.locator(".task-prop:has(#task-edit-due)")
    assert title.evaluate("e => getComputedStyle(e).fontSize") == "24px"
    for field in (title, due, p.locator(".task-field:has(#task-edit-tags)"), p.get_by_role("button", name="Task actions")):
        assert box_of(field)["height"] >= 41
    assert "rgba(0, 0, 0, 0)" not in (frame(title), frame(due))
    in_a_line(page)


@pytest.mark.parametrize("height", [600, 800])
@pytest.mark.parametrize("told", [False, True])
def test_what_has_the_focus_stays_above_the_foot(new_page, wiki, height, told):
    """Above its fade too, and also while the foot asks about a change from outside."""
    page = new_page(viewport={"width": 1280, "height": height})
    t = new(page, "Two", description="\n".join(f"- [ ] box {i}" for i in range(40)))
    page.goto("/tasks")
    pick(page, "Two")
    p = panel(page)
    if told:
        p.locator("#task-edit-title").fill("Mine")
        outside(page, t, title="Theirs")
        reloads(page)
        expect(lines(page)).to_have_count(1)
    tabs_clear_of_the_foot(page)


@pytest.mark.parametrize("window", [TABLET, PHONE], ids=["tablet", "phone"])
def test_what_has_the_focus_stays_above_the_foot_where_the_page_scrolls(page, wiki, window):
    """A panel kept in a narrow window doesn't scroll itself. Once it is gone
    the page scrolls as it did."""
    clear = lambda: page.evaluate("getComputedStyle(document.documentElement).scrollPaddingBottom")
    page.set_viewport_size(window)
    new(page, "Two", description="\n".join(f"- [ ] box {i}" for i in range(40)))
    page.goto("/tasks")
    before = clear()
    page.set_viewport_size({"width": 1280, "height": 800})
    pick(page, "Two")
    panel(page).locator("#task-edit-title").fill("Mine")
    page.set_viewport_size(window)
    still(page)
    tabs_clear_of_the_foot(page)
    panel(page).get_by_role("button", name="Discard").click()
    expect(panel(page)).to_be_hidden()
    wait_until(page, lambda: clear() == before)


def tabs_clear_of_the_foot(page):
    """Tab through the 40 boxes of the description: none is under the foot or its fade."""
    boxes = panel(page).locator("#task-edit-preview input[type=checkbox]")
    expect(boxes).to_have_count(40)
    boxes.first.focus()
    under = page.evaluate_handle("""() => {
        const under = [], foot = document.querySelector('.task-panel .task-edit-actions');
        const fade = parseFloat(getComputedStyle(foot, '::before').height);
        document.addEventListener('focusin', e => requestAnimationFrame(() => {
            if (foot.contains(e.target)) return;
            const over = e.target.getBoundingClientRect().bottom - (foot.getBoundingClientRect().top - fade);
            under.push(over > 1 ? over : 0);
        }));
        return under;
    }""")
    for _ in range(39):
        page.keyboard.press("Tab")
    expect(boxes.last).to_be_focused()
    page.evaluate("() => new Promise(done => requestAnimationFrame(() => requestAnimationFrame(done)))")
    seen = under.json_value()
    assert len(seen) == 39 and not any(seen), seen


def test_add_a_tag_is_said_in_the_panel_alone(page, tasks):
    tags = page.locator("#task-edit-tags")
    pick(page, "Two")
    expect(tags).to_have_attribute("placeholder", "Add a tag")
    tags.fill("a,")
    expect(panel(page).locator(".tag-chip")).to_have_count(1)
    expect(tags).to_have_attribute("placeholder", "")
    panel(page).get_by_role("button", name="Discard").click()
    expect(tags).to_have_attribute("placeholder", "Add a tag")
    page.get_by_role("button", name="New task").click()
    expect(page.locator("#task-edit-modal")).to_be_visible()
    expect(tags).to_have_attribute("placeholder", "")


def test_a_panel_kept_on_a_phones_width_fits_at_twice_the_text(large_text_browser, base_url, wiki):
    ctx, page = _new_page(large_text_browser, base_url, viewport={"width": 2700, "height": 900})
    page.request.post("/login")
    new(page, "Two", tags=["garden", "shop"], due_date="2031-05-01", rec_type="weekly")
    page.goto("/tasks")
    pick(page, "Two")
    panel(page).locator("#task-edit-title").fill("Mine")
    page.set_viewport_size(PHONE)
    expect(panel(page).locator("#task-edit-title")).to_be_visible()
    still(page)
    in_a_line(page)
    # Each value whole, a tag on one line.
    assert page.evaluate("""() => [...document.querySelectorAll('.task-panel .date-trigger, .task-panel .tag-chip')]
        .filter(el => el.getClientRects().length && (el.scrollWidth > el.clientWidth + 1 || el.offsetHeight > 80)).map(el => el.textContent)""") == []
    ctx.close()


def test_one_edge_for_names_and_one_for_values(page, wiki, monkeypatch):
    page.request.post("/login")
    new(page, "Two", due_date="2031-05-01", rec_type="weekly")
    page.goto("/tasks")
    pick(page, "Two")
    p = panel(page)
    page.mouse.move(0, 0)
    still(page)
    from_done, due = p.locator("#task-edit-rec-from"), p.locator('[data-date-trigger="task-edit-due"]')
    assert abs(box_of(from_done)["x"] - box_of(due)["x"]) < 1.5
    assert frame(p.locator(".task-prop:has(#task-edit-rec-from)")) == "rgba(0, 0, 0, 0)"
    paint_only_read(page, monkeypatch, "Two coats")
    shows(page, "Paint")
    still(page)
    assert abs(box_of(p.locator("#task-edit-history"))["x"] - box_of(p.get_by_text("Description", exact=True))["x"]) < 1.5


def test_discard_looks_off_while_a_save_runs(page, tasks):
    go = held_save(page, lambda route: route.continue_())
    pick(page, "Two")
    p = panel(page)
    discard = p.get_by_role("button", name="Discard")
    p.locator("#task-edit-title").fill("Mine")
    on = discard.evaluate("e => getComputedStyle(e).opacity")
    p.get_by_role("button", name="Save", exact=True).click()
    expect(discard).to_be_disabled()
    discard.hover(force=True)
    assert on == "1"
    expect(discard).to_have_css("opacity", "0.45")
    expect(discard).to_have_css("cursor", "default")
    go()
    saved(page)


# A click on the drawn description edits it (switchOnClick in
# public/js/tasknotes.js), a mouse's once no second one can make it a double
# click (DOUBLE_MS): what must not switch is looked at after that.
SHED = """See [the shop](https://example.com/shop), then buy *some* long nails.

- [ ] nails for the roof
- [ ] nails

![plan](/public/apple-touch-icon.png)

Last words"""


def drawn(scope):
    return scope.locator("#task-edit-preview")


def hold(page):
    """Stops the page's clock: what follows is within the wait for a second
    click however slow the machine is, until stays_drawn or resume."""
    page.clock.pause_at(page.evaluate("Date.now()") / 1000 + 1)   # in seconds


def stays_drawn(page, scope):
    """Past the wait for a second click, on the page's clock (installed)."""
    page.clock.run_for(500)
    page.clock.resume()
    expect(drawn(scope)).to_be_visible()
    expect(task_notes(scope).locator).to_be_hidden()


def click_after(page, scope, words, **kw):
    """A click into the drawn description, right after words, the end of a
    text of its own."""
    at = drawn(scope).evaluate("""(el, words) => {
        const walk = document.createTreeWalker(el, NodeFilter.SHOW_TEXT);
        while (walk.nextNode()) {
            const i = walk.currentNode.data.indexOf(words);
            if (i < 0) continue;
            const r = document.createRange();
            walk.currentNode.parentElement.scrollIntoView({ block: 'center' });
            r.setStart(walk.currentNode, i); r.setEnd(walk.currentNode, i + words.length);
            const box = r.getBoundingClientRect();
            return [box.right - 1, box.top + box.height / 2];
        }
    }""", words)
    page.mouse.click(*at, **kw)


@pytest.fixture()
def shed(page):
    """A task with links, boxes and an image in its description, in the panel."""
    page.request.post("/login")
    made = new(page, "Shed", description=SHED)
    page.clock.install()
    page.goto("/tasks")
    pick(page, "Shed")
    expect(drawn(panel(page)).get_by_role("checkbox")).to_have_count(2)
    return made


def test_a_click_into_the_drawn_description_edits_it_there(page, shed):
    p = panel(page)
    expect(drawn(p)).to_have_css("cursor", "text")
    click_after(page, p, "long")
    notes = task_notes(p)
    expect(notes.locator).to_be_focused()
    expect(drawn(p)).to_be_hidden()
    expect(p.get_by_role("button", name="Edit", exact=True)).to_have_attribute("aria-pressed", "true")
    saved(page)                                  # nothing is changed yet
    page.keyboard.type("er")
    notes.expect_text(SHED.replace("long", "longer"))
    unsaved(page)
    p.get_by_role("button", name="Preview", exact=True).click()
    expect(drawn(p)).to_contain_text("longer nails")
    click_after(page, p, "Last words")
    expect(notes.locator).to_be_focused()
    page.keyboard.press("Control+s")
    saved(page)
    assert stored(page, shed["id"])["description"] == SHED.replace("long", "longer")
    page.keyboard.press("Escape")
    expect(row(page, "Shed")).to_have_class(re.compile("task-selected"))
    expect(notes.locator).not_to_be_focused()


@pytest.mark.parametrize("words, before", [("some", "See [the shop](https://example.com/shop), then buy *some"), ("nails for", "- [ ] nails for"),
                                           ("a & b", "")], ids=["in bold", "said twice", "not told"])
def test_the_caret_is_where_the_click_was_or_at_the_end(page, wiki, words, before):
    """At the end where the text drawn isn't found as it stands in the markdown."""
    text = SHED + "\n\na &amp; b"
    new(page, "Shed", description=text)
    page.goto("/tasks")
    pick(page, "Shed")
    p = panel(page)
    expect(drawn(p)).to_contain_text("a & b")
    click_after(page, p, words)
    notes = task_notes(p)
    expect(notes.locator).to_be_focused()
    line = text[:notes.caret()].split("\n")[-1]
    assert line == before if before else notes.caret() == len(text)


def test_a_click_with_a_job_of_its_own_doesnt_edit(page, shed):
    p = panel(page)
    box = drawn(p).get_by_role("checkbox").first
    box.click()
    expect(box).to_be_checked()
    stays_drawn(page, p)
    p.get_by_role("button", name="Discard").click()
    expect(box).not_to_be_checked()
    page.evaluate("addEventListener('click', e => { if (e.target.closest('a')) e.preventDefault(); })")
    drawn(p).locator("a").click()
    stays_drawn(page, p)
    for key in ("Control", "Shift", "Alt"):
        page.keyboard.down(key)
        click_after(page, p, "Last")
        page.keyboard.up(key)
        stays_drawn(page, p)
        page.evaluate("getSelection().removeAllRanges()")
    for button in ("right", "middle"):
        click_after(page, p, "Last", button=button)
        stays_drawn(page, p)


def test_selecting_the_drawn_description_doesnt_edit(page, shed):
    """A double click's word and a drag's words stay selected; a click takes
    the selection away and edits."""
    p = panel(page)
    selected = lambda: page.evaluate("getSelection().toString().trim()")  # noqa: E731
    last = drawn(p).get_by_text("Last words")
    box = box_of(last)
    hold(page)
    page.mouse.dblclick(box["x"] + 8, box["y"] + 8)
    assert selected() == "Last"
    stays_drawn(page, p)
    assert selected() == "Last"
    y = box["y"] + box["height"] / 2
    hold(page)
    page.mouse.click(box["x"] + 60, y)
    page.mouse.move(box["x"] + 1, y)
    page.mouse.down()
    page.clock.run_for(400)            # the press is held past the wait of the click before it
    page.mouse.move(box["x"] + 30, y, steps=4)
    page.mouse.up()
    assert selected()
    stays_drawn(page, p)
    assert selected()
    click_after(page, p, "nails for")
    expect(task_notes(p).locator).to_be_focused()


def test_a_click_left_at_once_doesnt_take_the_keys_back(page, shed):
    """Esc, or another task, before the click became an edit."""
    new(page, "Other", description="About it")
    page.reload()
    pick(page, "Shed")
    p = panel(page)
    expect(drawn(p)).to_contain_text("Last words")
    hold(page)
    click_after(page, p, "Last words")
    page.keyboard.press("Escape")
    stays_drawn(page, p)
    hold(page)
    click_after(page, p, "Last words")
    pick(page, "Other")
    stays_drawn(page, p)
    shows(page, "Other")


def test_a_click_edits_no_description_only_read(page, wiki, monkeypatch):
    page.clock.install()
    paint_only_read(page, monkeypatch, "Two coats")
    p = panel(page)
    expect(drawn(p)).to_have_css("cursor", "auto")
    click_after(page, p, "Two coats")
    stays_drawn(page, p)
    page.keyboard.press("Escape")
    modal = in_dialog(page, "Paint")
    click_after(page, modal, "Two coats")
    stays_drawn(page, modal)


def test_a_click_into_the_dialogs_preview_edits_it(page, shed):
    modal = in_dialog(page, "Shed")
    modal.get_by_role("button", name="Preview", exact=True).click()
    expect(drawn(modal)).to_contain_text("Last words")
    click_after(page, modal, "nails for")
    notes = task_notes(modal)
    expect(notes.locator).to_be_focused()
    page.keyboard.type(" all")
    notes.expect_text(SHED.replace("nails for", "nails for all"))


def test_a_click_on_an_image_that_opens_nothing_edits(page, shed):
    """An image is enlarged from its card, not from this drawing."""
    p = panel(page)
    drawn(p).get_by_role("img", name="plan").click()
    expect(task_notes(p).locator).to_be_focused()
    assert task_notes(p).caret() == len(SHED)


def test_a_click_edits_while_a_save_runs(page, shed):
    go = held_save(page, lambda route: route.continue_())
    p = panel(page)
    p.locator("#task-edit-title").fill("Shed, painted")
    p.get_by_role("button", name="Save", exact=True).click()
    expect(p.get_by_role("button", name="Discard")).to_be_disabled()
    click_after(page, p, "Last words")
    notes = task_notes(p)
    expect(notes.locator).to_be_focused()
    page.keyboard.type(" typed")
    go()
    expect(p.get_by_role("button", name="Discard")).to_be_enabled()
    notes.expect_text(SHED + " typed")
    expect(notes.locator).to_be_focused()
    page.keyboard.press("Control+s")
    saved(page)
    assert stored(page, shed["id"])["description"] == SHED + " typed"


def test_a_tap_edits_the_description_and_a_scroll_doesnt(new_page, wiki):
    page = new_page(viewport={"width": 1440, "height": 800}, has_touch=True)
    new(page, "Shed", description="\n\n".join(f"Line {n}" for n in range(80)))
    page.clock.install()
    page.goto("/tasks")
    row(page, "Shed").locator(".task-title").tap()
    p = panel(page)
    line = drawn(p).get_by_text("Line 5", exact=True)
    box = box_of(line)
    x, y = box["x"] + 10, box["y"] + 5
    cdp = page.context.new_cdp_session(page)
    quick_touch(page, cdp, (x, y), (x, y - 30))
    cdp.send("Input.dispatchTouchEvent", {"type": "touchMove", "touchPoints": [{"x": x, "y": y - 90}]})
    cdp.send("Input.dispatchTouchEvent", {"type": "touchEnd", "touchPoints": []})
    wait_until(page, lambda: p.evaluate("el => el.scrollTop") > 0)
    stays_drawn(page, p)
    line = drawn(p).get_by_text("Line 9", exact=True)
    line.tap()
    notes = task_notes(p)
    expect(notes.locator).to_be_focused()
    spot = notes.caret_spot()
    assert spot.before + spot.after == "Line 9"
    expect(notes.locator).to_be_in_viewport()


def test_a_tap_edits_the_description_in_the_tap_itself(new_page, wiki):
    """A phone shows its keyboard only for a focus in the tap itself; no row
    was tapped before."""
    phone = new_page(**TOUCH_PHONE)
    phone.request.post("/login")
    phone.goto("/tasks")
    phone.locator("#task-add-btn").tap()
    modal = phone.locator("#task-edit-modal")
    notes = task_notes(modal)
    notes.locator.tap()
    phone.keyboard.type("Buy long nails")
    modal.get_by_role("button", name="Preview", exact=True).tap()
    expect(drawn(modal)).to_have_text("Buy long nails")
    notes.locator.evaluate("""el => addEventListener('click', () => {
        window.inTheTap = el.contains(document.activeElement); }, { once: true })""")
    drawn(modal).get_by_text("Buy long nails").tap()
    expect(notes.locator).to_be_focused()
    assert phone.evaluate("window.inTheTap")


def test_a_mouse_selects_a_word_though_the_list_was_last_touched(new_page, wiki):
    page = new_page(viewport={"width": 1440, "height": 800}, has_touch=True)
    new(page, "Shed", description="Last words")
    page.clock.install()
    page.goto("/tasks")
    row(page, "Shed").locator(".task-title").tap()
    p = panel(page)
    box = box_of(drawn(p).get_by_text("Last words"))
    hold(page)
    page.mouse.dblclick(box["x"] + 8, box["y"] + 8)
    stays_drawn(page, p)
    assert page.evaluate("getSelection().toString().trim()") == "Last"
