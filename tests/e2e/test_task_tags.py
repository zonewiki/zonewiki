"""Tags of a task that exists, written from the browser as what was changed
(tagsChange in public/tasks-core.js; Two people on one task in
docs/spec/tasks.md): a tag someone else puts on or takes off meanwhile stays so."""

import pytest
from playwright.sync_api import expect

from conftest import settle, wait_until
from test_task_inbox import held_route
from test_tasks import card, open_edit, select_by_keys, task_by_title


def made(page, title: str, tags: str) -> dict:
    return page.request.post("/api/tasks", data={"title": title, "tags": tags}).json()


def elsewhere(page, task: dict, **change):
    """Written by someone else: the page isn't told."""
    assert page.request.put(f"/api/tasks/{task['id']}", data=change).ok


def wait_for_tags(page, title: str, *tags: str):
    """In any order: a tag put back comes last."""
    wait_until(page, lambda: sorted(task_by_title(page, title)["tags"]) == sorted(tags))


@pytest.mark.parametrize("typed, sent, tags", [
    ("mine,", {"add_tags": ["mine"]}, ["old", "theirs", "mine"]),
    ("", {"importance": "high"}, ["old", "theirs"]),
])
def test_save_keeps_a_tag_added_while_the_dialog_was_open(page, wiki, typed, sent, tags):
    task = made(page, "Shed", "old,gone")
    wiki.write("main/tasks", "# Tasks\n\n[[tasks:]]\n")
    page.goto("/page/main/tasks?view=open&group=none")
    modal = open_edit(page, "Shed")
    elsewhere(page, task, add_tags=["theirs"], remove_tags=["gone"])
    if typed:
        modal.locator("#task-edit-tags").press_sequentially(typed)
    else:
        modal.locator("#task-edit-importance").select_option("high")
    with page.expect_request(lambda r: r.method == "PUT" and r.url.endswith(task["id"])) as request:
        modal.get_by_role("button", name="Save").click()
    assert request.value.post_data_json == sent
    wait_for_tags(page, "Shed", *tags)


def test_undo_of_a_save_out_of_view_takes_back_its_own_tags(page, wiki):
    task = made(page, "Shed", "task,sam")
    wiki.write("main/sam", "# Sam\n\n[[tasks: tag=sam]]\n")
    page.goto("/page/main/sam?view=open&group=none")
    modal = open_edit(page, "Shed")
    modal.locator("#task-edit-tags").click()
    page.keyboard.press("Backspace")      # drops #sam
    modal.locator("#task-edit-tags").press_sequentially("mine,")
    modal.get_by_role("button", name="Save").click()
    expect(card(page, "Shed")).to_have_count(0)
    elsewhere(page, task, add_tags=["theirs"], remove_tags=["task"])
    page.locator(".task-undo-btn").click()
    expect(card(page, "Shed")).to_be_visible()
    wait_for_tags(page, "Shed", "sam", "theirs")


def test_a_tag_spelled_anew_and_back_by_the_undo(page, wiki):
    """In its place; a tag added elsewhere meanwhile stays."""
    task = made(page, "Shed", "work,garden,sam")
    wiki.write("main/sam", "# Sam\n\n[[tasks: tag=sam]]\n")
    page.goto("/page/main/sam?view=open&group=none")
    for typed, tags in (("Work,", ["Work", "garden", "sam", "theirs"]), ("WORK,", ["WORK", "garden", "theirs"])):
        modal = open_edit(page, "Shed")
        elsewhere(page, task, add_tags=["theirs"])
        if typed == "WORK,":
            modal.get_by_role("button", name="Remove #sam").click()
        modal.get_by_role("button", name="Remove #work").click()
        modal.locator("#task-edit-tags").press_sequentially(typed)
        modal.get_by_role("button", name="Save").click()
        wait_until(page, lambda: task_by_title(page, "Shed")["tags"] == tags)
    expect(card(page, "Shed")).to_have_count(0)
    page.locator(".task-undo-btn").click()
    wait_until(page, lambda: task_by_title(page, "Shed")["tags"] == ["Work", "garden", "theirs", "sam"])


def test_undo_of_a_bulk_tag_takes_back_its_own_tags(page, wiki):
    """A tag there before the change that this page didn't know of, too."""
    bolts, nuts = made(page, "Bolts", "a,b"), made(page, "Nuts", "a,new")
    page.goto("/tasks?view=open&group=none")
    select_by_keys(page, "Nuts", 2)                   # newest first: Nuts, Bolts
    elsewhere(page, bolts, add_tags=["before"])
    page.keyboard.press("t")
    dlg = page.locator(".bulk-tag-modal")
    dlg.locator(".bulk-tag-row").filter(has_text="#a").click()   # on both: off
    page.locator("#bulk-tag-input").press_sequentially("new,")
    dlg.get_by_role("button", name="Apply").click()
    toast = page.locator(".task-undo-toast")
    expect(toast).to_contain_text("Tags changed on 2 tasks")
    wait_for_tags(page, "Bolts", "b", "before", "new")
    elsewhere(page, bolts, add_tags=["after"], remove_tags=["b"])
    toast.locator(".task-undo-btn").click()
    wait_for_tags(page, "Bolts", "a", "before", "after")
    wait_for_tags(page, "Nuts", "a", "new")           # it had #new
    assert nuts["id"] == task_by_title(page, "Nuts")["id"]


def test_a_bulk_tag_counts_only_the_tasks_it_changed(page, wiki):
    """Another's tag that comes with the answer is no change of this one's."""
    bolts = made(page, "Bolts", "a")
    made(page, "Nuts", "")
    page.goto("/tasks?view=open&group=none")
    select_by_keys(page, "Nuts", 2)
    elsewhere(page, bolts, add_tags=["theirs"])
    page.keyboard.press("t")
    page.locator("#bulk-tag-input").fill("a")
    page.keyboard.press("Enter")
    toast = page.locator(".task-undo-toast")
    expect(toast).to_contain_text("#a added to 1 task")
    toast.locator(".task-undo-btn").click()
    wait_for_tags(page, "Nuts")
    wait_for_tags(page, "Bolts", "a", "theirs")


def test_the_tag_dialog_takes_nothing_while_its_save_is_out(page, wiki):
    """What was typed then would go with the dialog as the save goes through.
    Refused, it takes what is typed again, and Apply sends it all; Cancel
    works meanwhile."""
    made(page, "Bolts", "a"), made(page, "Nuts", "a")
    page.goto("/tasks?view=open&group=none")
    select_by_keys(page, "Nuts", 2)
    page.keyboard.press("t")
    dlg = page.locator(".bulk-tag-modal")
    field, row, apply = dlg.locator("#bulk-tag-input"), dlg.locator(".bulk-tag-row"), dlg.locator("#bulk-tag-ok")
    field.press_sequentially("garden,")
    held = held_route(page, "**/api/tasks/batch-tag")
    field.press("Enter")
    wait_until(page, lambda: held, settled=False)
    for control in (field, row, apply, dlg.get_by_role("button", name="Remove #garden")):
        expect(control).to_be_disabled()
    page.keyboard.type("more ")      # nothing takes it, nor is Cancel pressed
    expect(dlg).to_be_focused()
    held[0].fulfill(status=409, json={"error": "Not now"})
    expect(field).to_be_focused()
    settle(page)
    page.unroute("**/api/tasks/batch-tag")
    field.press_sequentially("shed")
    apply.click()
    expect(dlg).to_have_count(0)
    for title in ("Bolts", "Nuts"):
        wait_for_tags(page, title, "a", "garden", "shed")

    # Cancelled meanwhile: the save goes on.
    held = held_route(page, "**/api/tasks/batch-tag")
    page.keyboard.press("t")
    field.press_sequentially("late")
    apply.click()
    wait_until(page, lambda: held, settled=False)
    dlg.locator("#bulk-tag-cancel").click()
    expect(dlg).to_have_count(0)
    held[0].continue_()
    wait_for_tags(page, "Bolts", "a", "garden", "shed", "late")
