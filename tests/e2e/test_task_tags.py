"""Tags of a task that exists, written from the browser as what was changed
(tagsChange in public/tasks-core.js; Two people on one task in
docs/spec/tasks.md): a tag someone else puts on or takes off meanwhile stays so."""

import json
import shutil

import pytest
from playwright.sync_api import expect

from conftest import settle, wait_until
from test_discuss import alice  # noqa: F401
from test_task_inbox import held_route
from test_tasks import card, open_edit, select_by_keys, task_by_title
from tests.conftest import bare
from tests import layout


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
    with page.expect_request(lambda r: r.method == "PUT" and bare(task["id"]) in r.url) as request:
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
    """Another's tag that comes with the answer is no change of this one's; one deleted meanwhile is said."""
    gone = made(page, "Screws", "")
    bolts = made(page, "Bolts", "a")
    made(page, "Nuts", "")
    page.goto("/tasks?view=open&group=none")
    select_by_keys(page, "Nuts", 3)
    elsewhere(page, bolts, add_tags=["theirs"])
    assert page.request.delete(f"/api/tasks/{gone['id']}").ok
    page.keyboard.press("t")
    page.locator("#bulk-tag-input").fill("a")
    page.keyboard.press("Enter")
    expect(page.get_by_text("Not changed, as not there any more, or not yours to change: 1 of 3 tasks")).to_be_visible()
    toast = page.locator(".task-undo-toast", has_text="#a added to 1 task")
    expect(toast).to_be_visible()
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
    # A 200 that isn't the tasks (a proxy's page): said, and still there too.
    apply.click()
    wait_until(page, lambda: len(held) == 2, settled=False)
    held[1].fulfill(status=200, content_type="text/html", body="<p>Hello</p>")
    expect(dlg.get_by_text("Not saved: no answer from Zonewiki")).to_be_visible()
    expect(dlg.get_by_role("button", name="Remove #garden")).to_be_enabled()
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


TWICE = "0a1b2c3d-0000-4000-8000-0000000000e1"


@pytest.fixture()
def dev_task(alice, wiki):  # noqa: F811
    """A task alice has in the space dev alone; copied() puts the same into main, as a
    move that stopped leaves it, and the page's lists hear of it. Each copy's file."""
    dev, main = (wiki.root / layout.tasks(space, "tasks.json") for space in ("dev", "main"))
    dev.parent.mkdir(parents=True, exist_ok=True)
    dev.write_text(json.dumps([{"id": TWICE, "title": "Shed", "description": "- [ ] nails", "tags": [], "created_by": "alice",
                                "created_at": "2026-01-01T00:00:00Z", "assignee": "alice"}]))

    def copied():
        shutil.copytree(dev.parent, main.parent, dirs_exist_ok=True)
        alice.evaluate("document.dispatchEvent(new CustomEvent('zone:tasks-changed'))")
        return main.read_text()
    return dev, main, copied


def test_tags_chosen_while_a_second_copy_came_go_to_the_one_chosen(alice, dev_task):  # noqa: F811
    dev, main, copied = dev_task
    alice.goto("/tasks?view=open&group=none")
    alice.locator(f'.task-item[data-id="{TWICE}@dev"]').click()
    alice.keyboard.press("t")
    expect(alice.locator("#bulk-tag-input")).to_be_visible()
    before = copied()
    expect(alice.locator(f'.task-item[data-id="{TWICE}@main"]')).to_be_visible()
    alice.locator("#bulk-tag-input").fill("urgent")
    alice.locator("#bulk-tag-ok").click()
    wait_until(alice, lambda: "urgent" in dev.read_text())
    alice.locator(".task-undo-btn").click()
    wait_until(alice, lambda: "urgent" not in dev.read_text())
    assert main.read_text() == before


def test_the_copied_link_of_an_inbox_task_opens_that_copy(alice, wiki):  # noqa: F811
    """The Inbox shows one copy, All tasks both: the link says the Inbox, and
    nothing of whose space the task is in."""
    for space, title in (("main", "Shed, shared"), ("~/alice/home", "Shed")):
        at = wiki.root / layout.tasks(space, "tasks.json")
        at.parent.mkdir(parents=True, exist_ok=True)
        at.write_text(json.dumps([{"id": TWICE, "title": title, "description": "", "tags": [], "created_by": "alice",
                                   "created_at": "2026-01-01T00:00:00Z", "assignee": "alice"}]))
    alice.context.grant_permissions(["clipboard-read", "clipboard-write"])
    alice.goto("/tasks?list=inbox&view=open")
    card(alice, "Shed").locator(".task-menu-btn").click()
    alice.locator(".task-menu").get_by_role("menuitem", name="Copy link").click()
    expect(alice.get_by_text("Link copied")).to_be_visible()
    link = alice.evaluate("navigator.clipboard.readText()")
    alice.goto("/")
    alice.goto(link)
    expect(alice.locator(".task-selected")).to_have_attribute("data-id", f"{TWICE}@~/alice/home")
    assert link.endswith(f"/tasks?task={TWICE}&view=open&list=inbox")
    # Copied where both are shown, too.
    alice.goto("/tasks?view=open&group=none")
    alice.locator(f'.task-item[data-id="{TWICE}@~/alice/home"] .task-menu-btn').click()
    alice.locator(".task-menu").get_by_role("menuitem", name="Copy link").click()
    expect(alice.get_by_text("Link copied")).to_be_visible()
    assert alice.evaluate("navigator.clipboard.readText()") == link

    def names_no_space(space):
        alice.goto("/tasks?view=open&group=none")
        alice.locator(f'.task-item[data-id="{TWICE}@{space}"] .task-menu-btn').click()
        alice.locator(".task-menu").get_by_role("menuitem", name="Copy link").click()
        expect(alice.get_by_text("Link copied")).to_be_visible()
        assert alice.evaluate("navigator.clipboard.readText()").endswith(f"/tasks?task={TWICE}&view=open"), space
    # A shared list called inbox leaves the Inbox no address: no list to say, and still no space.
    lists = wiki.root / layout.lists_file("main")
    lists.write_text(json.dumps({"lists": [{"name": "inbox"}]}))
    names_no_space("~/alice/home")
    # Nor for a task in a list its space's lists.json doesn't tell of, private or shared.
    lists.unlink()
    for space in ("main", "~/alice/home"):
        inbox, listed = (wiki.root / layout.tasks_file(space, name) for name in (None, "garden"))
        listed.parent.mkdir(parents=True, exist_ok=True)
        listed.write_text(json.dumps([{**json.loads(inbox.read_text())[0], "list": "garden"}]))
        inbox.write_text("[]")
    names_no_space("~/alice/home")
    names_no_space("main")


@pytest.mark.parametrize("on", ["a card's notes", "a page's chip"])
def test_a_ticks_undo_goes_to_its_own_copy(alice, wiki, dev_task, on):  # noqa: F811
    dev, main, copied = dev_task
    if on == "a page's chip":
        wiki.write("main/shed", f"# Shed\n\n[[task:{TWICE}]]\n")
        alice.goto("/page/main/shed")
        box = alice.locator(".task-ref-check")
    else:
        alice.goto("/tasks?view=open&group=none")
        alice.locator(f'.task-item[data-id="{TWICE}@dev"]').click()
        alice.keyboard.press("ArrowRight")   # its details
        box = alice.locator(".task-item .task-desc .task-list-item-checkbox")
    was = dev.read_text()
    box.click()
    undo = alice.locator(".task-undo-toast").get_by_role("button", name="Undo")
    expect(undo).to_be_visible()
    before = copied()
    if on != "a page's chip":
        expect(alice.locator(f'.task-item[data-id="{TWICE}@main"]')).to_be_visible()
    with alice.expect_response(lambda r: "/api/tasks/" in r.url and r.request.method != "GET") as answer:
        undo.click()
    assert answer.value.ok, answer.value.text()
    assert main.read_text() == before != was
    tasks = json.loads(dev.read_text())
    assert [(t["id"], t["description"]) for t in tasks] == [(TWICE, "- [ ] nails")]
