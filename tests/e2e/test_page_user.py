"""alice's session ends, her tabs stay open, bob signs in in the same browser
(Whom a page was opened for in docs/spec/security.md): what she then does
there is refused and says why, what she typed stays, and nothing is bob's."""

from datetime import date

import pytest
from conftest import box_of, make_list, settle
from editor_driver import page_editor, task_comment
from playwright.sync_api import expect

from tests import settings

WHY = "Not saved: you’re no longer signed in as alice in this browser."


@pytest.fixture()
def alices(page, wiki, monkeypatch):
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1"), "bob": ("pw", "t2")})
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    return page


def test_a_tab_left_open_writes_nothing_as_who_signed_in_since(alices, wiki):
    page = alices
    wiki.write("main/shopping", "# Shopping\n\n- [ ] Milk\n")
    for title in ("Water the plants", "Call the plumber"):
        assert page.request.post("/api/tasks", data={"title": title}).status == 201
    list_tab = page.context.new_page()
    list_tab.goto("/page/main/shopping")
    page.goto("/tasks")
    page.locator(".task-item", has_text="Water the plants").locator(".task-title").click()
    page.get_by_role("button", name="Write a comment…").click()
    comment = task_comment(page)
    comment.type("Only on Mondays")

    page.request.post("/login", form={"username": "bob", "password": "pw"})
    assert page.request.post("/api/tasks", data={"title": "His own"}).status == 201
    before = page.request.get("/api/tasks").json()
    said = page.locator(".raw-toast", has_text=WHY)

    comment.press("Control+Enter")
    expect(said).to_be_visible()
    comment.expect_text("Only on Mondays")
    comment.locator.fill("")
    comment.press("Escape")
    expect(said).to_have_count(0, timeout=8000)

    page.locator("#task-add-btn").click()
    title = page.get_by_role("dialog").locator("#task-edit-title")
    title.fill("Feed the cat")
    title.press("Enter")
    expect(said).to_be_visible()
    expect(title).to_have_value("Feed the cat")
    page.get_by_role("dialog").get_by_role("button", name="Cancel").click()
    expect(said).to_have_count(0, timeout=8000)

    tick = page.locator(".task-item", has_text="Call the plumber").locator(".task-checkbox input")
    tick.click()
    expect(said).to_be_visible()
    expect(tick).not_to_be_checked()

    list_tab.bring_to_front()
    milk = list_tab.locator("article input[type=checkbox]")
    milk.click()
    expect(list_tab.locator(".raw-toast", has_text=WHY)).to_be_visible()
    expect(milk).not_to_be_checked()

    assert page.request.get("/api/tasks").json() == before
    assert wiki.read("main/shopping") == "# Shopping\n\n- [ ] Milk\n"


def refuse(page, path):
    """Every request for path is answered as the write of another user's page is."""
    page.route(path, lambda r: r.fulfill(status=403, content_type="text/plain; charset=utf-8", body=WHY + "\n"))


def test_a_refused_order_of_the_pins_goes_back_and_says_why(page, wiki):
    for name in ("a", "b"):
        make_list(page, name, pin=True)
    page.goto("/tasks")
    pins = page.locator(".lists-rail-pins .lists-rail-item")
    expect(pins).to_have_text(["a", "b"])
    refuse(page, "**/tasks/pin-order")
    pins.nth(1).drag_to(pins.nth(0), target_position={"x": 20, "y": 2})
    expect(page.locator(".raw-toast", has_text=WHY)).to_be_visible()
    expect(pins).to_have_text(["a", "b"])


def test_a_refused_preview_is_never_shown_as_the_page(page, wiki):
    wiki.write("main/garden", "# Garden\n\nBeds.\n")
    page.goto("/edit/main/garden")
    preview = page.locator("#editor-preview")
    expect(preview).to_contain_text("Beds.")
    refuse(page, "**/api/preview*")
    page.keyboard.press("Control+End")
    with page.expect_response("**/api/preview*"):
        page_editor(page).type("More")
    settle(page)
    expect(preview).to_contain_text("Beds.")
    expect(preview).not_to_contain_text("Not saved")


def undo_toast(page, words):
    return page.locator(".task-undo-toast", has_text=words).filter(has=page.get_by_role("button", name="Undo"))


def test_a_refused_tick_in_a_tasks_notes_offers_no_undo(page, wiki):
    page.request.post("/api/tasks", data={"title": "Plan trip", "description": "- [ ] tickets"})
    page.goto("/tasks")
    page.locator(".task-item .task-subtasks").click()
    box = page.locator(".task-desc .task-list-item-checkbox")
    refuse(page, "**/toggle-check")
    box.click()
    expect(page.locator(".raw-toast")).to_have_text([WHY])
    expect(box).not_to_be_checked()
    expect(page.locator(".raw-toast")).to_have_count(0, timeout=8000)

    # One that went through, its Undo refused: said, and offered again.
    page.unroute("**/toggle-check")
    box.click()
    undo = undo_toast(page, "Checked “tickets”")
    expect(undo).to_be_visible()
    refuse(page, "**/toggle-check")
    undo.get_by_role("button").click()
    why = page.locator(".raw-toast", has_text=WHY)
    expect(why).to_be_visible()
    expect(undo).to_be_visible()
    above, below = box_of(why), box_of(undo)
    assert above["y"] + above["height"] <= below["y"], "the reason and its Undo lie on each other"
    expect(box).to_be_checked()
    page.unroute("**/toggle-check")
    undo.get_by_role("button").click()
    expect(box).not_to_be_checked()

    # Without an answer it may have been done, and a second toggle would undo that: not again.
    box.click()
    expect(undo).to_be_visible()
    page.route("**/toggle-check", lambda r: r.abort())
    undo.get_by_role("button").click()
    expect(page.locator(".raw-toast", has_text="Could not save the checkbox")).to_be_visible()
    expect(undo).to_have_count(0)


def test_a_closed_task_not_reopened_stays_ticked(page, wiki):
    task = page.request.post("/api/tasks", data={"title": "Plan trip"}).json()
    page.request.put(f"/api/tasks/{task['id']}", data={"completed": True})
    page.goto("/tasks?view=closed")
    box = page.locator(".task-item .task-checkbox input")
    expect(box).to_be_checked()
    refuse(page, "**/api/tasks/*")
    box.click()
    expect(page.locator(".raw-toast")).to_have_text([WHY])
    expect(box).to_be_checked()


def test_a_chips_refused_undo_can_be_tried_again(page, wiki):
    today = date.today().isoformat()
    task = page.request.post("/api/tasks", data={"title": "Milk", "keep": True, "start_date": today}).json()
    wiki.write("main/shopping", f"# Shopping\n\n- [[task:{task['id'][:8]}]]\n")
    page.goto("/page/main/shopping")
    page.locator(".task-ref-check").check()
    undo = page.locator(".task-undo-toast").get_by_role("button", name="Undo")
    expect(page.locator(".task-undo-toast")).to_contain_text("Done “Milk”")
    refuse(page, f"**/api/tasks/{task['id']}")
    undo.click()
    expect(page.locator(".task-undo-toast")).to_contain_text(WHY)
    page.unroute(f"**/api/tasks/{task['id']}")
    with page.expect_response(f"**/api/tasks/{task['id']}") as answer:
        undo.click()
    assert answer.value.json()["start_date"] == today


def test_a_refused_undo_on_updates_can_be_tried_again(alices, wiki, new_page):
    page, bob = alices, new_page()
    make_list(page, "team")
    bob.request.post("/login", form={"username": "bob", "password": "pw"})
    assert bob.request.post("/edit/main/minutes", form={"content": "# Minutes\n\nAsk @alice about it.\n"}).ok
    assert bob.request.post("/api/tasks", data={"title": "From bob", "list": "team", "assignee": "alice"}).ok
    page.goto("/updates")
    expect(page.locator(".task-item.task-update")).to_have_count(1)
    button, read = page.locator("#updates-read-btn"), page.locator(".updates-row.updates-read, .task-item.task-read")
    button.click()
    expect(button).to_have_text("Undo")
    expect(read).to_have_count(2)
    refuse(page, "**/updates/unread")
    refuse(page, "**/api/tasks/*")
    button.click()
    expect(page.locator(".raw-toast", has_text=WHY).first).to_be_visible()
    settle(page)
    expect(button).to_have_text("Undo")
    expect(button).to_be_visible()
    expect(read).to_have_count(2)
    page.unroute("**/updates/unread")
    page.unroute("**/api/tasks/*")
    button.click()
    expect(read).to_have_count(0)
    expect(button).to_have_text("Mark all read")
