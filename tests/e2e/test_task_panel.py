"""The selected task's details beside the list on the Tasks page
(public/js/taskpanel.js; The details beside the list in docs/spec/tasks.md):
what it shows as the selection moves, that it takes nothing, and that the
form comes back to it after the dialog, whatever ended that."""

import json
import re

import pytest
from playwright.sync_api import expect

from conftest import PHONE, TABLET, _new_page, box_of, list_page, make_list, still, wait_until
from editor_driver import task_comment, task_notes
from test_layout import large_text_browser  # noqa: F401 (a fixture)
from test_task_inbox import drop_upload, start_upload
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


def says(page, words):
    expect(panel(page).locator(".task-panel-words")).to_have_text(words)
    expect(page.locator(".task-panel #task-edit-form:visible")).to_have_count(0)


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


def test_nothing_in_the_panel_can_be_typed_ticked_or_saved(page, wiki):
    t = new(page, "Shed", description="- [ ] nails", tags=["garden"])
    page.request.post(f"/api/tasks/{t['id']}/comments", data={"text": "On Saturday"})
    before = stored(page, t["id"])
    page.goto("/tasks")
    pick(page, "Shed")
    shows(page, "Shed")
    p = panel(page)
    expect(p.locator(".task-comment-text")).to_have_text("On Saturday")
    expect(p.locator("#task-edit-title")).not_to_be_editable()
    expect(p.locator("#task-edit-preview input[type=checkbox]")).to_be_disabled()
    expect(p.locator("button:visible")).to_have_count(2)     # Due's and Start's, which are inert
    expect(p.locator("button:visible:not([inert] button)")).to_have_count(0)
    p.locator("#task-edit-title").click()
    page.keyboard.type("x j n")
    page.keyboard.press("Enter")
    expect(page.locator("#task-edit-modal")).not_to_be_visible()
    shows(page, "Shed")
    page.keyboard.press("Escape")       # back to the list, whose key opens the dialog
    expect(p.locator("#task-edit-title")).not_to_be_focused()
    assert stored(page, t["id"]) == before
    page.keyboard.press("Enter")
    expect(page.locator("#task-edit-modal")).to_be_visible()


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
        page.keyboard.press("Enter")       # the dialog, for the second round


@pytest.mark.parametrize("then", ["closed", "closed, another selected", "reopened"])
@pytest.mark.parametrize("field", ["description", "comment"])
def test_an_upload_still_running_when_the_dialog_gives_the_form_back(page, tasks, field, then):
    """The panel having the form is no dialog opened again, nor one that
    shows another task."""
    page.set_viewport_size({"width": 1440, "height": 800})
    pick(page, "Two")
    page.keyboard.press("Enter")
    modal = page.locator("#task-edit-modal")
    expect(modal).to_be_visible()
    held = start_upload(page, modal, field)
    modal.locator(".task-edit-actions").get_by_role("button", name="Cancel").click()
    shows(page, "Two")
    why = "its dialog was closed"
    if then == "closed, another selected":
        pick(page, "One")
        shows(page, "One")
    elif then == "reopened":
        page.keyboard.press("Enter")
        expect(modal).to_be_visible()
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
    """Opened by a double-click: editable there, the panel saying so; left,
    the panel has the task as it is, not what was typed."""
    row(page, "Two").dblclick(position={"x": 300, "y": 10})
    modal = page.locator("#task-edit-modal")
    expect(modal).to_be_visible()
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
    page.keyboard.press("Enter")
    expect(title).to_have_value("Two")
    expect(title).to_be_focused()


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
    pick(page, "Two")
    page.keyboard.press("Enter")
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
    pick(page, "Two")
    page.keyboard.press("Enter")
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


def test_a_draft_waits_for_the_dialog(page, tasks):
    """Refused while the dialog has another task: the panel neither shows nor
    spends what was typed, the dialog brings it back."""
    pick(page, "Two")
    page.keyboard.press("Enter")
    page.locator("#task-edit-title").fill("Two, typed")
    go = held_save(page, lambda r: r.fulfill(status=409, content_type="application/json", body='{"error": "No."}'))
    page.keyboard.press("Control+s")
    says(page, "Saving…")
    pick(page, "One")
    page.keyboard.press("Enter")
    modal = page.locator("#task-edit-modal")
    expect(modal.locator("#task-edit-title")).to_have_value("One")
    go()
    expect(page.get_by_text("what you typed comes back when you open it again")).to_be_visible()
    page.keyboard.press("Escape")
    shows(page, "One")
    pick(page, "Two")
    shows(page, "Two")
    page.keyboard.press("Enter")
    expect(modal.locator("#task-edit-title")).to_have_value("Two, typed")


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
    page.locator("#task-filter-search").fill("One")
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
    page.request.post(f"/api/tasks/{t['id']}/comments", data={"text": "Grey"})
    page.request.post("/logout")
    page.request.post("/login", form={"username": "vera", "password": "pw"})
    page.goto("/tasks?list=shop")
    pick(page, "Paint")


def test_who_only_reads_sees_in_the_panel_what_the_dialog_shows(page, wiki, monkeypatch):
    paint_only_read(page, monkeypatch, "Two coats")
    shows(page, "Paint")
    expect(panel(page).locator("#task-edit-preview p")).to_have_text("Two coats")
    form = page.locator("#task-edit-form")
    inside = lambda: re.sub(r"\s+", " ", form.locator(".task-edit-extras, .task-comments, .task-notes-preview").all_inner_texts().__str__())  # noqa: E731
    beside = inside()
    page.keyboard.press("Enter")
    modal = page.locator("#task-edit-modal")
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
    page.set_viewport_size({"width": width, "height": 800})
    text = "- [ ] first coat\n- [ ] second coat"
    paint_only_read(page, monkeypatch, text)
    page.keyboard.press("Enter")
    modal = page.locator("#task-edit-modal")
    ticks = modal.locator("#task-edit-preview input[type=checkbox]")
    expect(ticks).to_have_count(2)
    page.keyboard.press("F2")
    field = modal.locator("#task-edit-desc")
    expect(field).to_be_visible()
    expect(field).not_to_be_editable()
    field.click()
    page.keyboard.type("more")
    expect(field).to_have_value(text)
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
    page.locator(".task-item").first.click()
    page.keyboard.press("Enter")
    expect(page.locator("#task-edit-modal")).to_be_visible()
    title.evaluate(PASTE, url)
    page.keyboard.press("F2")
    field = page.locator("#task-edit-desc")
    expect(field).to_be_visible()
    field.evaluate(PASTE, url)
    expect(asks).to_be_hidden()
    field.evaluate(PASTE, {"file": "one.txt"})
    drop_upload(page, field, "two.txt")
    with page.expect_response("**/api/render-notes"):      # one later than an upload's would be
        page.keyboard.press("F2")
    assert sent == []
    expect(field).to_have_value("Two coats")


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
