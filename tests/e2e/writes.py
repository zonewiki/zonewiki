"""The writes the page scripts make, one row for each call of sendWrite,
sendJson or putTask in public/: test_writes_under_faults.py runs every row
refused, without an answer, refused late and taken late. A call without a row fails
test_every_write_has_a_row_or_a_reason (tests/test_js_guards.py), which reads
file and route here as they are written: both plain strings.

Each row starts signed in as alice, with a shared list team."""

import json
from collections.abc import Callable
from dataclasses import dataclass, field as with_default
from typing import Any

from playwright.sync_api import expect

from conftest import card, edit_lines, make_list, more_menu, open_edit, settle, sign_in
from editor_driver import task_comment
from test_task_inbox import new
from tests.conftest import notes_zip

TASKS = "/tasks?list=team&view=open&group=none"


@dataclass(frozen=True)
class Write:
    """One write. file and route: where the call is and what it writes to,
    as the guard reads them (* for what is put in). ready brings the page to
    where the write is one press away, with what the user typed; press makes
    it, and again after a fault. lost: the page's own words without an
    answer. field: where typed is to be found after a fault. other opens
    another dialog once this one was closed, or while a write without one is
    out (None: not tried so), with something typed in it. undo: the write is an Undo's, so that Undo is
    offered again. sends: how many requests one press makes. taken: what the
    page says of the write taken late, where it can't show it. alert: a failure
    is said in the browser's own box. to: where the write goes, for a route
    that is an expression. page: the text of a page main/shopping, there
    before and not committed. then: all that Save in the other dialog sends,
    each write's path and body. bugs: what is
    known to go wrong, by fault ("refused",
    "no answer", "refused late", "taken late")."""
    name: str
    file: str
    route: str
    ready: Callable[[Any], None]
    press: Callable[[Any], None]
    lost: str
    typed: str | None = None
    field: Callable[[Any], Any] | None = None
    other: Callable[[Any], None] | None = None
    undo: bool = False
    sends: int = 1
    taken: str = ""
    alert: bool = False
    to: str = ""
    page: str = ""
    then: tuple = ()
    bugs: dict[str, str] = with_default(default_factory=dict)


def two_tasks(page, **fields):
    for title in ("First", "Second"):
        new(page, title, list="team", **fields)
    page.goto(TASKS)


def button(name, within="dialog[open]"):
    return lambda page: page.locator(within).get_by_role("button", name=name, exact=True).click()


def menu(page, title, item):
    card(page, title).locator(".task-title").click(button="right")
    page.get_by_role("menuitem", name=item).click()


def undo(page):
    page.locator(".task-undo-toast").get_by_role("button", name="Undo").click()


def another_task(page):
    page.keyboard.press("Escape")   # none selected: a selection's menu has no Edit…
    open_edit(page, "Second").locator("#task-edit-title").fill("Another title")


def edit_title(page):
    return page.locator("#task-edit-title")


# ── One task ──

def new_task(page):
    two_tasks(page)
    page.locator("#task-add-btn").click()
    edit_title(page).fill("Paint the door")


def edited_task(page):
    two_tasks(page)
    open_edit(page, "First")
    edit_title(page).fill("First, renamed")


def comment_typed(page):
    two_tasks(page)
    open_edit(page, "First")
    edit_title(page).press("Alt+c")
    task_comment(page.locator("#task-edit-modal")).set_text("Called")


def another_comment(page):
    another_task(page)
    edit_title(page).press("Alt+c")
    task_comment(page.locator("#task-edit-modal")).set_text("A draft")


def closed_task(page):
    done = new(page, "First", list="team")
    assert page.request.put(f"/api/tasks/{done['id']}", data={"completed": True}).ok
    page.goto("/tasks?list=team&view=closed")


def delete_first(page):
    menu(page, "First", "Delete for good…")


def first_lower(page):
    card(page, "Second").locator(".task-title").click()
    page.keyboard.press("Control+Shift+ArrowDown")


def notes_shown(page):
    new(page, "Plan trip", list="team", description="- [ ] tickets")
    page.goto(TASKS)
    page.locator(".task-item .task-subtasks").click()


def news(page):
    sign_in(page, "bob")
    new(page, "For alice", list="team", assignee="alice")
    sign_in(page, "alice")
    page.goto("/updates")


# ── Several tasks ──

def both(page):
    """First and Second selected, whether they were or not."""
    page.keyboard.press("Escape")
    card(page, "First").locator(".task-title").click(modifiers=["Control"])
    card(page, "Second").locator(".task-title").click(modifiers=["Control"])


def selected(do):
    """press on the bar of the two tasks, selected anew each time."""
    def press(page):
        both(page)
        page.locator(f"#task-selbar [data-sel={do}]").click()
    return press


def tags_typed(page):
    two_tasks(page)
    selected("tag")(page)
    page.locator("#bulk-tag-input").fill("garden")


def move_to_shop(page):
    selected("list")(page)
    page.locator("dialog[open] .bulk-list-row", has_text="shop").click()


def with_shop(page):
    make_list(page, "shop")
    two_tasks(page)


def kept_done(page):
    two_tasks(page, keep=True)
    selected("done")(page)
    expect(page.get_by_text("2 tasks completed")).to_be_visible()
    settle(page)


def new_list_form(page, title, name):
    menu(page, title, "Move to list…")
    page.locator(".bulk-list-new").click()
    page.locator("#new-list-name").fill(name)


def new_list(page):
    two_tasks(page)
    new_list_form(page, "First", "garden")


# ── A list's settings, tabs and import ──

def list_settings(page, new_tags="#garden"):
    more_menu(page)
    page.get_by_role("menuitem", name="List settings…").click()
    page.locator("#task-settings-modal [data-more=new]").click()
    page.locator("#task-settings-new").fill(new_tags)


def plan_and_tags(page):
    list_settings(page)
    page.locator("#task-settings-group").select_option("none")


def follow_in_settings(page):
    more_menu(page)
    page.get_by_role("menuitem", name="List settings…").click()
    page.get_by_label("Follow this list").check()


def rename_tab(page, name="Plants"):
    page.locator("#tasks-tabs [role=tab]", has_text="Today").click(button="right")
    page.locator(".task-menu").get_by_role("menuitem", name="Rename…").click()
    page.locator("#task-tab-modal [name=name]").fill(name)


def with_today_tab(page):
    was = [{"name": "Open", "open": "1"}]
    tabs = [*was, {"name": "Today", "filter": "by:today"}]
    assert page.request.post("/api/tasks/settings", data={"list": "team", "tabs": tabs, "was_tabs": was}).ok
    page.goto(TASKS)
    rename_tab(page)


def pick_import(page, title="Milk", tag="garden"):
    more_menu(page)
    with page.expect_file_chooser() as chooser:
        page.get_by_role("menuitem", name="Import tasks…").click()
    chooser.value.set_files({"name": f"{title}.json", "mimeType": "application/json",
                             "buffer": json.dumps([{"title": title}]).encode()})
    page.locator("#task-import-tag").fill(tag)


def on_team(then):
    def ready(page):
        page.goto(TASKS)
        then(page)
    return ready


def imported(page):
    page.goto(TASKS)
    pick_import(page)
    button("Import")(page)
    expect(page.get_by_text("Imported 1 task")).to_be_visible()
    settle(page)


# ── The other pages ──

def note_typed(page, title="Plums"):
    page.keyboard.press("c")
    page.keyboard.press("n")
    page.locator("#new-note-title").fill(title)


def at(path):
    return lambda page: page.goto(path)


def click(selector):
    return lambda page: page.locator(selector).click()


def task_on_a_page(page):
    task = new(page, "First", list="team")
    assert page.request.post("/api/save/main/plan", form={"done": "1", "content": f"# Plan\n\nNext: [[task:{task['id'][:8]}]]\n"}).ok
    page.goto("/page/main/plan")


def ticked_on_a_page(page):
    task_on_a_page(page)
    click(".task-ref-check")(page)
    expect(page.get_by_text("Done “First”")).to_be_visible()
    settle(page)


def two_pins(page):
    page.set_viewport_size({"width": 640, "height": 700})   # the row of pills
    for name in ("shed", "shop"):
        make_list(page, name, pin=True)
    page.goto("/tasks")


def last_pin_first(page):
    pins = page.locator(".tasks-places a.tasks-place-pinned")
    pins.last.drag_to(pins.first, target_position={"x": 2, "y": 10})


def many_spaces(page):
    page.set_viewport_size({"width": 1280, "height": 700})   # the strip has no heading
    for i in range(11):
        assert page.request.post("/spaces", form={"for": "me", "name": f"shelf{i}", "title": f"Shelf {i}"}).ok
    page.goto("/")
    edit_lines(page, "spaces")


def many_lists(page):
    page.set_viewport_size({"width": 1280, "height": 700})
    for name in ("shed", "shop"):
        assert page.request.post("/api/tasks/lists", data={"name": name}).ok
    page.goto("/")
    edit_lines(page, "tasks")


def last_pin(page):
    page.locator(".nav-edit-row:visible input").last.click()


def first_row_down(page):
    page.locator(".nav-edit-handle:visible").first.press("ArrowDown")


def mentioned(page):
    sign_in(page, "bob")
    assert page.request.post("/api/save/main/monday", form={"done": "1", "content": "# Monday\n\nAsk @alice.\n"}).ok
    sign_in(page, "alice")
    page.goto("/updates")


NO_ANSWER = "Not saved: no answer from Zonewiki"
LOST = "Can't tell whether that was saved: no answer from Zonewiki"   # a pin, their order, a list's settings and tabs, a user's own choice about it
ANOTHER_TAG = (("/api/tasks/settings", '{"list":"team","set":{"new":"#another"}}'),)

def zip_worked_on(page):
    page.goto("/import")
    page.get_by_label("Zip file").set_input_files({"name": "Vault.zip", "mimeType": "application/zip", "buffer": notes_zip({"a.md": "# A\n"})})
    page.get_by_label("Folder").fill("vault")
    page.route("**/import/progress?*", lambda route: route.fulfill(json={"step": "Unpacking", "done": 1, "total": 2, "unit": "files"}))
    page.get_by_role("button", name="Upload").click()
    expect(page.locator("#import-progress-text")).to_contain_text("1 of 2 files")


WRITES = [
    Write("a new task", "js/taskdata.js", "/api/tasks", new_task, button("Save"), NO_ANSWER,
          typed="Paint the door", field=edit_title, other=another_task),
    Write("a task's edit", "js/taskdata.js", "/api/tasks/*", edited_task, button("Save"), NO_ANSWER,
          typed="First, renamed", field=edit_title, other=another_task),
    Write("Mark all read", "js/taskdata.js", "/api/tasks/*", news,
          lambda page: page.locator("#updates-read-btn").click(), NO_ANSWER),
    Write("Done for several", "js/taskdata.js", "/api/tasks/batch-complete", two_tasks, selected("done"), NO_ANSWER),
    Write("a comment", "js/taskcomments.js", "/api/tasks/*/comments*", comment_typed, button("Add"),
          "Comment not saved: no answer from Zonewiki", typed="Called",
          field=lambda page: task_comment(page.locator("#task-edit-modal")), other=another_comment),
    Write("tags of several", "js/taskselect.js", "/api/tasks/batch-tag", tags_typed, button("Apply"),
          "Could not change the tags", typed="garden", field=lambda page: page.locator("#bulk-tag-input"), other=another_task),
    Write("a move of several", "js/taskselect.js", "/api/tasks/batch-update", with_shop, move_to_shop, NO_ANSWER, other=another_task),
    Write("Undo of kept tasks done", "js/taskselect.js", "/api/tasks/*", kept_done, undo,
          "Undo failed: no answer from Zonewiki", undo=True, sends=2,
          bugs={"refused": "any 409 is told as “closed again since”, and Undo isn’t offered again"}),
    Write("a task's delete", "js/taskmenu.js", "/api/tasks/*", closed_task, delete_first, "Could not delete the task"),
    Write("a task's place", "js/taskmenu.js", "/api/tasks/reorder", two_tasks, first_lower,
          "Order not saved: no answer from Zonewiki"),
    Write("a list's settings", "js/tasksettings.js", "/api/tasks/settings", on_team(plan_and_tags), button("Save"),
          LOST, typed="#garden", field=lambda page: page.locator("#task-settings-new"),
          other=lambda page: list_settings(page, "#another"),
          taken="The settings are saved: reload the page to see them.", then=ANOTHER_TAG),
    Write("following a list", "js/tasksettings.js", "box.dataset.own", on_team(follow_in_settings), button("Save"),
          LOST, other=lambda page: list_settings(page, "#another"),
          taken="The settings are saved: reload the page to see them.", to="/tasks/follow-list", then=ANOTHER_TAG),
    Write("an import", "js/tasksettings.js", "/api/tasks/import", on_team(pick_import), button("Import"),
          "The tasks couldn’t be imported.", typed="garden", field=lambda page: page.locator("#task-import-tag"),
          other=lambda page: pick_import(page, "Bread", "another")),
    Write("Undo of an import", "js/tasksettings.js", "/api/tasks/batch-delete", imported, undo,
          "The import couldn’t be undone: no answer from Zonewiki", undo=True),
    Write("a tab's name", "js/taskeditabs.js", "/api/tasks/settings", with_today_tab, button("Save"),
          LOST, typed="Plants", field=lambda page: page.locator("#task-tab-modal [name=name]"),
          other=lambda page: rename_tab(page, "Another"),
          taken="The tabs are saved: reload the page to see them."),
    Write("a new list", "js/taskutil.js", "/api/tasks/lists", new_list, button("Create and move"),
          "The list couldn’t be made: no answer from Zonewiki", typed="garden",
          field=lambda page: page.locator("#new-list-name"), other=lambda page: new_list_form(page, "Second", "another"),
          taken="The list “garden” was made; no task was put in it."),
    Write("a tick in a task's notes", "tasks.js", "/api/tasks/*/toggle-check", notes_shown,
          lambda page: page.locator(".task-desc .task-list-item-checkbox").click(), "Could not save the checkbox"),
    Write("a new note", "js/actions.js", "/api/notes", on_team(note_typed), button("Create & Edit"), NO_ANSWER, typed="Plums",
          field=lambda page: page.locator("#new-note-title"), other=lambda page: note_typed(page, "Pears"),
          taken="The note “Plums” is in your notes", alert=True),
    Write("a page's tick", "js/page.js", "/api/toggle-checkbox/*", at("/page/main/shopping"),
          click("article .task-list-item-checkbox"), "Could not save the checkbox", page="# Shopping\n\n- [ ] Milk\n"),
    Write("a task's tick on a page", "js/page.js", "/api/tasks/*", task_on_a_page, click(".task-ref-check"), "Could not update the task"),
    Write("Undo of a task's tick on a page", "js/page.js", "/api/tasks/*", ticked_on_a_page, undo, "Could not undo", undo=True,
          bugs={"refused": "any 409 is taken for “closed again since”, and Undo isn’t offered again"}),
    Write("a page's commit", "js/git.js", "/api/commit-file", at("/page/main/shopping"), click(".commit-file-form button"),
          "Not committed: no answer from Zonewiki", page="# Shopping\n", alert=True, other=note_typed,
          taken="“Shopping” is committed: reload the page to see it."),
    Write("Commit All", "js/git.js", "/api/commit-all", at("/uncommitted"), click("#commit-all-btn"),
          "Not committed: no answer from Zonewiki", page="# Shopping\n", alert=True, other=note_typed,
          taken="The files are committed: reload the page to see it."),
    Write("the pins' order", "js/listsrow.js", "/tasks/pin-order", two_pins, last_pin_first, LOST),
    Write("a space pinned", "js/navedit.js", "/api/pin-space", many_spaces, last_pin, LOST),
    Write("the pinned spaces' order", "js/navedit.js", "/api/pin-space-order", many_spaces, first_row_down, LOST),
    Write("a list pinned", "js/listsrow.js", "/tasks/pin-list", many_lists, last_pin, LOST),
    Write("a mention read", "js/updates.js", "path", mentioned, click(".updates-mention .updates-row-read"), NO_ANSWER, to="/updates/*"),
    Write("an upload's work cancelled", "js/importform.js", "/import/cancel", zip_worked_on, click("#import-upload-cancel"),
          "The import couldn’t be cancelled.", typed="vault", field=lambda page: page.get_by_label("Folder")),
]
