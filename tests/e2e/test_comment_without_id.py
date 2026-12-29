"""A comment written into the task's file by hand, without an id: ✎ changes it
and × deletes it (with undo), as any other (commentKey in
public/js/taskcomments.js; Who may change a comment in docs/spec/tasks.md)."""

import json
import re

import pytest
from playwright.sync_api import expect

from conftest import wait_until
from editor_driver import task_comment
from test_task_inbox import start_upload, upload_ends
from test_task_panel import panel, pick
from test_tasks import open_edit, task_by_title
from tests.conftest import own_tasks_file

HAND = {"at": "2026-01-02T10:00", "text": 'By "hand"\n\n- two lines'}
OTHER = {"at": "2026-01-02T10:01", "text": "Other"}


def by_hand(wiki, *comments):
    """The one task there is, with the comments a hand wrote."""
    path = own_tasks_file(wiki.root, "tasks.json")
    [task] = json.loads(path.read_text())
    path.write_text(json.dumps([{**task, "comments": list(comments)}]))


def texts(page):
    return [c["text"] for c in task_by_title(page, "Shop")["comments"]]


def opened(page, beside):
    """The task's details: beside the list, or its dialog."""
    page.goto("/tasks?view=open&group=none")
    if not beside:
        return open_edit(page, "Shop")
    pick(page, "Shop")
    return panel(page)


def press(form, which, name):
    item = form.locator(".task-comment-list li").nth(which)
    item.hover()
    item.get_by_role("button", name=name).click()


def edited(page, wiki, beside):
    page.request.post("/api/tasks", data={"title": "Shop"})
    by_hand(wiki, HAND, OTHER)
    form = opened(page, beside)
    press(form, 1, "Edit comment")
    field = task_comment(form)
    field.expect_text(HAND["text"])
    field.set_text("Changed")
    field.press("Control+Enter")
    expect(form.locator(".task-comment-text")).to_have_text(["Other", "Changed"])
    assert texts(page) == ["Changed", "Other"]
    press(form, 1, "Edit comment")                     # it has an id by now
    field.set_text("Again")
    field.press("Control+Enter")
    expect(form.locator(".task-comment-text")).to_have_text(["Other", "Again"])
    assert texts(page) == ["Again", "Other"]


@pytest.mark.task_dialog
def test_an_edit_changes_it_in_the_dialog(page, wiki):
    edited(page, wiki, beside=False)


def test_an_edit_changes_it_beside_the_list(page, wiki):
    edited(page, wiki, beside=True)


def refused(page, wiki, beside):
    """Changed in the file while it is edited: nothing is written, no comment
    is added beside it, and what was typed stays in its field."""
    page.request.post("/api/tasks", data={"title": "Shop"})
    by_hand(wiki, HAND)
    form = opened(page, beside)
    press(form, 0, "Edit comment")
    field = task_comment(form)
    field.set_text("Mine")
    by_hand(wiki, {**HAND, "text": "Theirs"})
    field.press("Control+Enter")
    expect(page.get_by_text("This comment isn't there any more as you saw it")).to_be_visible()
    field.expect_text("Mine")
    assert texts(page) == ["Theirs"]


@pytest.mark.task_dialog
def test_one_changed_meanwhile_is_refused_in_the_dialog(page, wiki):
    refused(page, wiki, beside=False)


def test_one_changed_meanwhile_is_refused_beside_the_list(page, wiki):
    refused(page, wiki, beside=True)


@pytest.mark.task_dialog
def test_a_delete_and_its_undo(page, wiki):
    """It comes back where it was, and neither it nor the other is said to be
    anyone's now: both are still no one's."""
    page.request.post("/api/tasks", data={"title": "Shop"})
    by_hand(wiki, HAND, OTHER)
    form = opened(page, beside=False)
    press(form, 1, "Delete comment")
    expect(form.locator(".task-comment-text")).to_have_text(["Other"])
    assert texts(page) == ["Other"]
    page.locator(".task-undo-toast").get_by_role("button", name="Undo").click()
    wait_until(page, lambda: texts(page) == [HAND["text"], "Other"])
    assert [c.get("by") for c in task_by_title(page, "Shop")["comments"]] == [None, None]


@pytest.mark.task_dialog
def test_one_begun_while_another_is_typed(page, wiki):
    """The save of what the field holds gives every comment an id: the button
    pressed still means the comment it stood at."""
    page.request.post("/api/tasks", data={"title": "Shop"})
    by_hand(wiki, {**HAND, "at": HAND["at"] + ":30", "text": HAND["text"] + "\n"}, OTHER)
    form = opened(page, beside=False)
    press(form, 0, "Edit comment")
    field = task_comment(form)
    field.set_text("Changed")
    press(form, 1, "Edit comment")
    field.expect_text(HAND["text"])
    assert texts(page) == [HAND["text"], "Changed"]
    field.set_text("Mine")
    field.press("Control+Enter")
    expect(form.locator(".task-comment-text")).to_have_text(["Changed", "Mine"])
    assert texts(page) == ["Mine", "Changed"]


@pytest.mark.task_dialog
def test_one_changed_while_its_file_uploads_is_refused_after_the_dialog(page, wiki):
    """The dialog closed before the save went out: told by the notice, and no
    comment is added beside the changed one; its text is back in the next dialog."""
    page.request.post("/api/tasks", data={"title": "Shop"})
    by_hand(wiki, HAND)
    form = opened(page, beside=False)
    press(form, 0, "Edit comment")
    held = start_upload(page, form, "comment")
    form.locator("#task-edit-comments").get_by_role("button", name="Save", exact=True).click()
    form.locator(".task-edit-actions").get_by_role("button", name="Cancel").click()
    by_hand(wiki, {**HAND, "text": "Theirs"})
    upload_ends(page, held)
    expect(page.get_by_text("This comment isn't there any more as you saw it")).to_be_visible()
    assert texts(page) == ["Theirs"]
    open_edit(page, "Shop")
    expect(page.get_by_text("Your comment on “Shop” is back: it wasn’t saved yet.")).to_be_visible()
    task_comment(form).expect_text(re.compile(r"^See \[one\.txt\]\(/"))
    assert texts(page) == ["Theirs"]


@pytest.mark.task_dialog
def test_one_by_no_readable_name_has_no_edit_button(page, wiki):
    """It is someone's, whose edit the server would refuse."""
    page.request.post("/api/tasks", data={"title": "Shop"})
    by_hand(wiki, {**HAND, "by": ["bob"]}, OTHER)
    items = opened(page, beside=False).locator(".task-comment-list li")
    expect(items.nth(0).get_by_role("button", name="Edit comment")).to_have_count(1)
    expect(items.nth(1)).to_contain_text('["bob"]')
    expect(items.nth(1).get_by_role("button", name="Edit comment")).to_have_count(0)


@pytest.mark.task_dialog
def test_an_edit_is_kept_when_the_comment_got_an_id_while_its_file_uploads(page, wiki):
    """Another comment added meanwhile gives each an id: the text typed is in
    no field any more, so it goes to the comment, which reads as it did."""
    page.request.post("/api/tasks", data={"title": "Shop"})
    by_hand(wiki, HAND)
    form = opened(page, beside=False)
    press(form, 0, "Edit comment")
    held = start_upload(page, form, "comment")
    form.locator("#task-edit-comments").get_by_role("button", name="Save", exact=True).click()
    form.locator(".task-edit-actions").get_by_role("button", name="Cancel").click()
    task = task_by_title(page, "Shop")
    page.request.post(f"/api/tasks/{task['id']}/comments", data={"text": "Theirs"})
    upload_ends(page, held)
    wait_until(page, lambda: texts(page)[0] != HAND["text"])
    assert len(texts(page)) == 2 and texts(page)[1] == "Theirs"
