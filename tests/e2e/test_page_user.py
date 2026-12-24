"""alice's session ends, her tabs stay open, bob signs in in the same browser
(Whom a page was opened for in docs/spec/security.md): what she then does
there is refused and says why, what she typed stays, and nothing is bob's."""

import pytest
from conftest import make_list, settle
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
