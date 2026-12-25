"""An undo takes back its own change only (docs/spec/tasks.md): what someone
else, or another tab, wrote on the task meanwhile stays, and where that is the
very field, the notice says so."""

import pytest
from playwright.sync_api import expect

from conftest import wait_until
from test_task_tags import elsewhere, made
from test_tasks import card, open_edit, select_by_keys, task_by_title


def undo(page):
    page.locator(".task-undo-btn").click()


def fields(page, title: str, *keys: str) -> list:
    task = task_by_title(page, title)
    return [task[k] for k in keys]


@pytest.mark.parametrize("since, title, notice", [
    ({"due_date": "2099-05-05", "description": "Theirs"}, "Shed", None),
    ({"title": "Barn", "due_date": "2099-05-05", "description": "Theirs"}, "Barn", "Not undone, as changed since: title"),
])
def test_the_undo_of_a_save_out_of_view(page, wiki, since, title, notice):
    task = made(page, "Shed", "sam")
    wiki.write("main/sam", "# Sam\n\n[[tasks: tag=sam]]\n")
    page.goto("/page/main/sam?view=open&group=none")
    modal = open_edit(page, "Shed")
    elsewhere(page, task, start_date="2099-01-01")   # not known to the page
    modal.locator("#task-edit-title").fill("House")
    modal.get_by_role("button", name="Remove #sam").click()
    modal.get_by_role("button", name="Save").click()
    expect(card(page, "House")).to_have_count(0)
    elsewhere(page, task, **since)
    undo(page)
    expect(card(page, title)).to_be_visible()
    assert fields(page, title, "tags", "start_date", "due_date", "description") == [["sam"], "2099-01-01", "2099-05-05", "Theirs"]
    if notice:
        expect(page.get_by_text(notice)).to_be_visible()
    else:
        expect(page.get_by_text("Not undone")).to_have_count(0)


def test_the_undo_of_a_start_date_changed_since(page, wiki):
    task = made(page, "Shed", "")
    page.goto("/tasks?view=open&group=none")
    card(page, "Shed").locator(".task-title").click()
    page.keyboard.press("1")
    expect(page.locator(".task-undo-btn")).to_be_visible()
    elsewhere(page, task, start_date="2099-05-05", importance="high")
    undo(page)
    expect(page.get_by_text("Not undone, as changed since: start date")).to_be_visible()
    assert page.locator(".task-undo-btn").count() == 0   # not offered again (a toast goes by itself: no waiting)
    assert fields(page, "Shed", "start_date", "importance") == ["2099-05-05", "high"]


def test_the_undo_of_several_counts_those_changed_since(page, wiki):
    two, one = made(page, "Two", ""), made(page, "One", "")   # newest first
    page.goto("/tasks?view=open&group=none")
    select_by_keys(page, "One", 2)
    page.keyboard.press("1")
    expect(page.locator(".task-undo-btn")).to_be_visible()
    elsewhere(page, one, start_date="2099-05-05")
    elsewhere(page, two, title="Two", description="Theirs")
    undo(page)
    expect(page.get_by_text("Not undone, as changed since: 1 of 2 tasks")).to_be_visible()
    assert fields(page, "One", "start_date") == ["2099-05-05"]
    assert fields(page, "Two", "start_date", "description") == [None, "Theirs"]


def test_unticking_a_keep_task_leaves_a_date_changed_since(page, wiki):
    task = page.request.post("/api/tasks", data={"title": "Water", "keep": True, "start_date": "2020-01-01", "due_date": "2020-01-02"}).json()
    page.goto("/tasks?view=open&group=none")
    box = card(page, "Water").locator(".task-checkbox input")
    box.click()
    wait_until(page, lambda: fields(page, "Water", "last_done")[0])
    elsewhere(page, task, start_date="2099-05-05")
    box.click()
    expect(page.get_by_text("Not undone, as changed since: start date")).to_be_visible()
    assert fields(page, "Water", "last_done", "start_date") == [None, "2099-05-05"]


def test_an_undo_offers_no_second_one(page, wiki):
    """The task went to another list since: the undo reopens it there."""
    for name in ("shed", "yard"):
        assert page.request.post("/api/tasks/lists", data={"name": name}).ok
    task = page.request.post("/api/tasks", data={"title": "Saw", "list": "shed"}).json()
    page.goto("/tasks?list=shed&view=open&group=none")
    card(page, "Saw").locator(".task-title").click()
    page.keyboard.press("Delete")
    expect(page.locator(".task-undo-btn")).to_be_visible()
    elsewhere(page, task, list="yard")
    undo(page)
    expect(page.get_by_text("Saved to list “yard”")).to_be_visible()
    assert page.locator(".task-undo-btn").count() == 0
    assert fields(page, "Saw", "list") == ["yard"]


def test_an_undo_that_leaves_a_field_offers_no_second_one(page, wiki):
    """Nor where the task is out of the view by then: the notice says what stayed."""
    for name in ("shed", "yard"):
        assert page.request.post("/api/tasks/lists", data={"name": name}).ok
    task = page.request.post("/api/tasks", data={"title": "Saw", "list": "shed"}).json()
    page.goto("/tasks?list=shed&view=open&group=none")
    card(page, "Saw").locator(".task-title").click()
    page.keyboard.press("1")
    expect(page.locator(".task-undo-btn")).to_be_visible()
    elsewhere(page, task, list="yard", start_date="2099-05-05")
    undo(page)
    expect(page.get_by_text("Not undone, as changed since: start date")).to_be_visible()
    assert page.locator(".task-undo-btn").count() == 0
    page.keyboard.press("Control+z")
    page.wait_for_load_state("networkidle")
    assert fields(page, "Saw", "list", "start_date") == ["yard", "2099-05-05"]


@pytest.mark.task_dialog
def test_the_undo_of_a_deleted_comment_puts_back_that_one_alone(page, wiki):
    task = made(page, "Shed", "")
    url = f"/api/tasks/{task['id']}/comments"
    for text in ("First", "Second"):
        first = page.request.post(url, data={"text": text}).json()["comments"][0]
    page.goto("/tasks?view=open&group=none")
    texts = open_edit(page, "Shed").locator(".task-comment-text")
    oldest = page.locator(".task-comment-list li").last
    oldest.hover()
    oldest.get_by_role("button", name="Delete comment").click()
    expect(page.locator(".task-undo-toast")).to_contain_text("Comment deleted")
    [second] = page.request.get("/api/tasks").json()[0]["comments"]
    page.request.put(f"{url}/{second['id']}", data={"text": "Second, more"})
    page.request.post(url, data={"text": "Since"})
    undo(page)
    expect(texts).to_have_text(["Since", "Second, more", "First"])
    [comments] = fields(page, "Shed", "comments")
    assert comments[0] == first and [c["text"] for c in comments] == ["First", "Second, more", "Since"]
