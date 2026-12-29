"""The Inbox and My tasks with users, in the browser (docs/spec/tasks.md,
Lists): filing an Inbox task into a shared list (the dialog, the move
dialog), a shared list's unassigned tasks, Leave out of My tasks in List
settings, and where Delete… sends a list's tasks.

The Inbox's pill and view, c t and the line under a new task's title are in
test_tasks.py (test_the_inbox_has_a_pill_and_a_view_of_its_own,
test_c_t_makes_a_private_task_in_the_users_inbox,
test_a_name_on_a_new_inbox_task_moves_it_to_a_shared_list); what My tasks
holds with users in test_task_assignee.py."""

import json
import re
from datetime import date, timedelta

import pytest
from playwright.sync_api import expect

from conftest import card, make_list, more_menu, open_edit, pick_date, say_yes, settle, today_tabs, wait_until
from editor_driver import task_comment, task_notes
from tests.conftest import bare
from tests import layout
from tests import said as say
from tests import settings


@pytest.fixture()
def alice(page, wiki, monkeypatch):
    """The browser, signed in as alice, in a wiki with bob and a shared list
    team (not pinned)."""
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", ""), "bob": ("pw", "")})
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    make_list(page, "team")
    return page


def new(page, title, **fields):
    resp = page.request.post("/api/tasks", data={"title": title, **fields})
    assert resp.ok, resp.text()
    return resp.json()


def task(page, title):
    return next(t for t in page.request.get("/api/tasks").json() if t["title"] == title)


def wait_for(page, title, **fields):
    """Wait until the task has these fields (None: not set)."""
    def there():
        found = [t for t in page.request.get("/api/tasks").json() if t["title"] == title]
        return bool(found) and all(found[0].get(k) == v for k, v in fields.items())
    wait_until(page, there)


def open_list_settings(page):
    more_menu(page)
    page.get_by_role("menuitem", name="List settings…").click()
    dialog = page.locator("#task-settings-modal")
    expect(dialog).to_be_visible()
    return dialog


SHARES = "Who is in the main space will see and change this task. It can’t be made private again."


@pytest.mark.task_dialog
def test_filing_an_inbox_task_through_the_dialog_shares_it_assigned_to_you(alice):
    """The List field takes an Inbox task into a shared list: the dialog
    says that this shares it, and assigns it to its user, so what was hers
    stays in her My tasks; she can take her name off."""
    for title in ("Idea", "Hand over", "Second thoughts"):
        new(alice, title)
    alice.goto("/tasks?list=inbox&view=open&group=none")
    modal = open_edit(alice, "Idea")
    lists, note = modal.locator("#task-edit-list"), modal.locator("#task-edit-list-note")
    chips = modal.locator(".task-field-assignee .tag-chip-label")
    expect(lists).to_have_value("")
    expect(note).to_have_text(say.PRIVATE_TASK)
    expect(chips).to_have_text(["@alice"])                           # hers: the field says so, with no ×
    expect(modal.locator(".task-field-assignee .tag-chip-x")).to_have_count(0)
    lists.select_option("team")
    expect(note).to_have_text(SHARES)
    expect(chips).to_have_text(["@alice"])
    expect(modal.locator(".task-field-assignee .tag-chip-x")).to_have_count(1)     # a name the task keeps now: it can go
    modal.get_by_role("button", name="Save").click()
    say_yes(alice)
    wait_for(alice, "Idea", private=False, list="team", assignee="alice")
    # It left the Inbox, and the notice says where it went; My tasks still has it.
    expect(card(alice, "Idea")).to_have_count(0)
    expect(alice.get_by_text("Saved to list “team”.")).to_be_visible()
    assert {"shared", "assigned"} <= {e["event"] for e in task(alice, "Idea")["history"]}

    # Her name taken off: the task is the list's, no one's.
    modal = open_edit(alice, "Hand over")
    lists.select_option("team")
    expect(chips).to_have_text(["@alice"])
    modal.locator(".task-field-assignee .tag-chip-x").click()
    expect(chips).to_have_count(0)
    lists.select_option("")                    # back and forth: the name isn't put back a second time
    expect(chips).to_have_text(["@alice"])     # (in her Inbox it is hers, whatever she took off)
    lists.select_option("team")
    expect(chips).to_have_count(0)
    modal.get_by_role("button", name="Save").click()
    say_yes(alice)
    wait_for(alice, "Hand over", private=False, list="team", assignee=None)

    # Back in the Inbox before Save: nothing is shared, no one assigned.
    modal = open_edit(alice, "Second thoughts")
    lists.select_option("team")
    lists.select_option("")
    expect(note).to_have_text(say.PRIVATE_TASK)
    expect(chips).to_have_text(["@alice"])
    expect(modal.locator(".task-field-assignee .tag-chip-x")).to_have_count(0)
    modal.locator("#task-edit-title").fill("Second thoughts, kept")
    modal.get_by_role("button", name="Save").click()
    wait_for(alice, "Second thoughts, kept", private=True, list=None, assignee=None)

    alice.goto("/tasks?list=mine&view=open&group=none")
    titles = alice.locator(".task-item .task-title")
    expect(titles).to_have_count(2)
    assert sorted(titles.all_text_contents()) == ["Idea", "Second thoughts, kept"]
    expect(card(alice, "Idea").locator(".task-assignee")).to_have_count(0)   # yours, as all of My tasks: the card doesn't say it
    assert task(alice, "Idea")["assignee"] == "alice"
    expect(card(alice, "Idea").locator(".task-private")).to_have_count(0)
    # bob sees what was filed, not what stayed.
    alice.request.post("/login", form={"username": "bob", "password": "pw"})
    assert sorted(t["title"] for t in alice.request.get("/api/tasks").json()) == ["Hand over", "Idea"]


def test_the_move_dialog_files_inbox_tasks_assigned_to_you(alice):
    """Move to list… on Inbox tasks: a shared list's row says that it shares
    them; moved, they are assigned to their user, and no undo takes a share
    back. The Inbox's row is where they are."""
    make_list(alice, "own", private=True)
    for title in ("Two", "One"):
        new(alice, title)
    new(alice, "Bob's", list="team", assignee="bob")
    alice.goto("/tasks?list=inbox&view=open&group=none")
    card(alice, "One").locator(".task-title").click()
    card(alice, "Two").locator(".task-title").click(modifiers=["Shift"])
    alice.keyboard.press("m")
    dlg = alice.locator(".bulk-list-modal")
    rows = dlg.locator(".bulk-list-row")
    expect(rows).to_have_text(["Inbox", re.compile(r"team\s*shares it with the main space, assigned to you"), "Private / own", "+New list…"])
    expect(dlg.locator(".bulk-list-row[data-list='']")).to_have_attribute("aria-current", "true")
    dlg.locator(".bulk-list-row[data-list=team]").click()
    say_yes(alice, 2)
    toast = alice.get_by_text("2 tasks moved to list “team”")
    expect(toast).to_be_visible()
    for title in ("One", "Two"):
        wait_for(alice, title, private=False, list="team", assignee="alice")
        expect(card(alice, title)).to_have_count(0)                 # out of the Inbox
    expect(alice.get_by_role("button", name="Undo")).to_have_count(0)
    assert task(alice, "Bob's")["assignee"] == "bob"
    # In her My tasks still, by her name.
    alice.goto("/tasks?list=mine&view=open&group=none")
    titles = alice.locator(".task-item .task-title")
    expect(titles).to_have_count(2)
    assert sorted(titles.all_text_contents()) == ["One", "Two"]
    # Into her own list a task stays private, with no name on it, and comes back with Undo.
    new(alice, "Three")
    alice.goto("/tasks?list=inbox&view=open&group=none")
    card(alice, "Three").locator(".task-title").click(button="right")
    alice.locator(".task-menu").get_by_role("menuitem", name="Move to list…").click()
    dlg.locator(".bulk-list-row[data-list='private/own']").click()
    wait_for(alice, "Three", private=True, list="private/own", assignee=None)
    alice.get_by_role("button", name="Undo").click()
    wait_for(alice, "Three", private=True, list=None)
    expect(card(alice, "Three")).to_be_visible()


def test_a_shared_list_says_how_many_of_its_tasks_no_one_has(alice):
    """Under a shared list's heading: "N unassigned", a link to the list's
    Open tab filtered by @none, from Today too (which shows only some of
    them). Not on a private list, whose tasks have no assignee."""
    today_tabs(alice, "team", opens_on="")
    make_list(alice, "own", private=True)
    new(alice, "Free one", list="team")
    new(alice, "Free two", list="team")
    new(alice, "Bob's", list="team", assignee="bob")
    new(alice, "Hers", list="team", assignee="alice")
    new(alice, "Own one", list="private/own")
    alice.goto("/tasks?list=team&view=open&group=none")
    facts = alice.locator(".tasks-list-facts")
    expect(facts).to_have_text("2 unassigned.")
    link = facts.locator("a.tasks-unassigned")
    expect(link).to_have_attribute("href", "/tasks?list=team&view=open&assignee=none")
    expect(alice.locator(".task-item")).to_have_count(4)
    alice.locator("#tasks-tabs [data-tab='0']").click()
    expect(alice.locator("#tasks-tabs [aria-selected='true']")).to_have_text(["Today"])
    link.click()
    alice.wait_for_url(re.compile(r"/tasks\?list=team&view=open&assignee=none$"))
    expect(alice.locator("h1")).to_have_text("List: team")
    expect(alice.locator("#tasks-tabs [aria-selected='true']")).to_have_text(["Open"])
    titles = alice.locator(".task-item .task-title")
    expect(titles).to_have_count(2)
    assert sorted(titles.all_text_contents()) == ["Free one", "Free two"]
    expect(alice.locator(".tasks-filter .tag-chip-label")).to_have_text(["team", "@none"])
    # Taken (a, then her name), a task is no longer counted.
    card(alice, "Free one").locator(".task-title").click()
    alice.keyboard.press("a")
    alice.locator(".bulk-assign-modal .bulk-list-row", has_text="@alice").click()
    wait_for(alice, "Free one", assignee="alice")
    alice.goto("/tasks?list=team")
    expect(facts).to_have_text("1 unassigned.")
    # None left: no line. Nor on a list of her own.
    alice.request.put(f"/api/tasks/{task(alice, 'Free two')['id']}", data={"assignee": "bob"})
    alice.reload()
    expect(facts).to_have_count(0)
    alice.goto("/tasks?list=private/own")
    expect(alice.locator(".task-item, .tasks-empty").first).to_be_attached()
    expect(facts).to_have_count(0)


def test_a_shared_lists_unassigned_tasks_can_be_in_my_tasks(alice):
    """The list's ⋯ menu puts its unassigned tasks in her My tasks: they show
    there and count, until someone else has them; one she takes stays.
    They say that no one has them, and are under what she ranked; one she
    takes is hers, on top, and says so no more."""
    today = date.today().isoformat()
    ranked = [new(alice, title, list="team", assignee="alice")["id"].split("@")[0] for title in ("First", "Second")]
    own_order = lambda: alice.request.get("/api/tasks?with=order").json()["order"]
    moved = alice.request.post("/api/tasks/reorder", data={"mine": True, "moves": [{"id": ranked[0], "after": None, "before": ranked[1]}]})
    assert moved.ok and own_order() == ranked
    for title in ("Free one", "Free two"):
        new(alice, title, list="team", due_date=today)
    alice.goto("/tasks?list=mine&view=open&group=none")
    badge = alice.locator('.tasks-place[data-place="mine"] .module-due')
    expect(card(alice, "Free one")).to_have_count(0)
    expect(badge).to_be_hidden()
    alice.goto("/tasks?list=team")
    more_menu(alice)
    with alice.expect_navigation():
        alice.get_by_role("menuitem", name="Show unassigned in My tasks").click()
    expect(badge).to_have_text("2")
    alice.goto("/tasks?list=mine&view=open&group=none")
    expect(alice.locator(".tasks-mine-line")).to_have_text("Your own tasks, what is assigned to you, and what is unassigned in team.")
    titles = alice.locator(".task-item .task-title")
    expect(titles).to_have_text(["First", "Second", "Free two", "Free one"])
    marks = alice.locator(".task-item .task-assignee")
    expect(marks).to_have_text(["Unassigned", "Unassigned"])
    expect(card(alice, "Free one").locator(".task-assignee")).to_be_visible()
    # A move among her own gives those below no place.
    card(alice, "Second").locator(".task-title").click()
    alice.keyboard.press("Control+Shift+ArrowUp")
    expect(titles).to_have_text(["Second", "First", "Free two", "Free one"])
    wait_until(alice, lambda: own_order() == ranked[::-1])
    # The whole word shows, in the narrowest wide row (beside the sidebar) and on a phone.
    for width in (800, 390):
        alice.set_viewport_size({"width": width, "height": 800})
        expect(marks.first).to_be_visible()
        assert marks.first.evaluate("el => el.scrollWidth <= el.clientWidth"), width
    alice.set_viewport_size({"width": 1280, "height": 800})
    # bob takes one: it is gone from her view, and from the count.
    alice.request.put(f"/api/tasks/{task(alice, 'Free one')['id']}", data={"assignee": "bob"})
    alice.reload()
    expect(card(alice, "Free two")).to_be_visible()
    expect(card(alice, "Free one")).to_have_count(0)
    expect(badge).to_have_text("1")
    # She takes the other: it stays. Given to bob, it leaves, and the notice says who has it.
    for who in ("alice", "bob"):
        card(alice, "Free two").locator(".task-title").click()
        alice.keyboard.press("a")
        alice.locator(".bulk-assign-modal .bulk-list-row", has_text=f"@{who}").click()
        wait_for(alice, "Free two", assignee=who)
        expect(card(alice, "Free two")).to_have_count(1 if who == "alice" else 0)
        if who == "alice":   # hers now: on top, at once and as the server has it, with no word of who has it
            for _ in range(2):
                expect(titles).to_have_text(["Free two", "Second", "First"])
                expect(marks).to_have_count(0)
                alice.reload()
    expect(alice.get_by_text("1 task assigned to bob")).to_be_visible()
    # Hidden again, no line of it.
    alice.goto("/tasks?list=team")
    more_menu(alice)
    with alice.expect_navigation():
        alice.get_by_role("menuitem", name="Hide unassigned from My tasks").click()
    alice.goto("/tasks?list=mine")
    expect(alice.locator(".tasks-mine-line")).to_have_text("Your own tasks and what is assigned to you. Given to others: 2")


def test_leave_out_of_my_tasks_is_a_setting_of_your_own_lists(alice, wiki):
    """List settings… of a list of her own: Leave out of My tasks. Its tasks
    then show in the list alone: not in My tasks, not on the Tasks link. A
    shared list has no such setting where tasks are assigned: what is in My
    tasks of it is what is hers."""
    make_list(alice, "someday", private=True, pin=True)
    today = date.today().isoformat()
    new(alice, "Learn the oboe", list="private/someday", due_date=today)
    new(alice, "Call Sam", due_date=today)
    link = alice.locator(".sidebar .module-link[data-module=tasks]")
    alice.goto("/tasks?list=private/someday&view=open&group=none")
    expect(link.locator(".module-due")).to_have_text("2")
    expect(alice.locator(".tasks-list-facts")).to_have_count(0)
    dialog = open_list_settings(alice)
    box = dialog.locator("#task-settings-home")
    expect(box).to_be_hidden()
    word = dialog.locator(".task-add-field[data-more=home]")
    expect(word).to_have_text("Leave out of My tasks")
    word.click()
    expect(box).to_be_visible()
    expect(box).to_be_checked()                     # asked for: ticked
    expect(dialog.locator("label", has=alice.locator("#task-settings-home"))).to_have_text("Leave its tasks out of My tasks")
    expect(word).to_be_hidden()
    with alice.expect_navigation():
        dialog.get_by_role("button", name="Save").click()
    registry = wiki.root / layout.lists_file(layout.own("alice"))
    assert '"home": "off"' in registry.read_text()
    # The list says so, keeps its pill and its tasks; My tasks and the Tasks link are without them.
    facts = alice.locator(".tasks-list-facts")
    expect(facts).to_have_text("Left out of My tasks.")
    expect(facts.locator("a")).to_have_attribute("href", "/tasks?list=mine")
    expect(alice.locator('.tasks-place-pinned[data-place="list:private/someday"]')).to_have_count(1)
    expect(card(alice, "Learn the oboe")).to_be_visible()
    expect(link.locator(".module-due")).to_have_text("1")
    expect(alice.locator('.tasks-place[data-place="mine"] .module-due')).to_have_text("1")
    facts.locator("a").click()
    alice.wait_for_url(re.compile(r"/tasks\?list=mine$"))
    expect(alice.locator(".tasks-mine-line")).to_have_text(
        "Your own tasks and what is assigned to you, but the lists left out of it (Private / someday).")
    alice.locator("#tasks-tabs [data-view='open']").click()
    expect(alice.locator(".task-item .task-title")).to_have_text(["Call Sam"])
    # A task made in the list while My tasks is open elsewhere doesn't show there either:
    # the page knows the lists left out.
    assert alice.locator(".tasks-app").get_attribute("data-init-out") == "private/someday"
    # Unticked, they are back.
    alice.goto("/tasks?list=private/someday")
    dialog = open_list_settings(alice)
    expect(box).to_be_visible()                     # set: shown
    expect(box).to_be_checked()
    box.uncheck()
    with alice.expect_navigation():
        dialog.get_by_role("button", name="Save").click()
    assert '"home"' not in registry.read_text()
    expect(alice.locator(".tasks-list-facts")).to_have_count(0)
    expect(link.locator(".module-due")).to_have_text("2")
    alice.goto("/tasks?list=mine")
    expect(alice.locator(".tasks-mine-line")).to_have_text("Your own tasks and what is assigned to you.")
    # A shared list: not hers to leave out. My tasks and the Inbox have no such setting either.
    alice.goto("/tasks?list=team")
    dialog = open_list_settings(alice)
    expect(dialog.locator(".task-add-field:visible")).to_have_text(["Tags of a new task", "Keep tasks"])
    expect(box).to_be_hidden()
    alice.keyboard.press("Escape")
    alice.goto("/tasks?list=mine")
    dialog = open_list_settings(alice)
    expect(dialog.locator(".task-add-field[data-more=home]")).to_be_hidden()


def delete_dialog(page):
    page.locator(".page-header-actions .page-menu-btn").click()
    page.locator("#list-delete-btn").click()
    dialog = page.locator("#list-delete-dialog")
    expect(dialog).to_be_visible()
    return dialog


def test_delete_sends_a_private_lists_tasks_to_your_inbox(alice):
    """Delete… on a private list: its tasks go to her Inbox unless she
    names a list; her own lists come before the shared ones."""
    make_list(alice, "own", private=True)
    make_list(alice, "notes", private=True)
    new(alice, "Own one", list="private/own")
    alice.goto("/tasks?list=private/own")
    dialog = delete_dialog(alice)
    expect(dialog.locator("#list-delete-to option")).to_have_text(["Your Inbox", "#notes (private)", "#team (shared)"])
    expect(dialog.locator("#list-delete-to")).to_have_value("")
    expect(dialog.locator("#list-delete-share")).to_have_count(0)     # into a shared list: asked first, no box
    dialog.locator("#list-delete-submit").click()
    alice.wait_for_url(re.compile(r"/tasks$"))
    wait_for(alice, "Own one", private=True, list=None)
    alice.goto("/tasks?list=inbox&view=open&group=none")
    expect(card(alice, "Own one")).to_be_visible()
    expect(alice.locator('.tasks-place[data-place="list:own"], .lists-more-item[data-place="list:own"]')).to_have_count(0)


def test_delete_sends_a_shared_lists_tasks_to_general(alice, monkeypatch):
    """Delete… on a shared list, with users: a shared task is always in a
    list, so its tasks go to another shared list: #general (made if it
    isn't there) unless one is named. Her private lists and her Inbox are
    not offered. general is the main space's owners' to manage: alice
    deletes it once she is one (an admin), and renames it as any list."""
    make_list(alice, "board")
    make_list(alice, "own", private=True)
    new(alice, "Agenda", list="team")
    new(alice, "Minutes", list="board")
    alice.goto("/tasks?list=team")
    dialog = delete_dialog(alice)
    expect(dialog.locator("#list-delete-to option")).to_have_text(["#general", "#board"])
    expect(dialog.locator("#list-delete-share")).to_have_count(0)
    dialog.locator("#list-delete-submit").click()
    alice.wait_for_url(re.compile(r"/tasks$"))
    wait_for(alice, "Agenda", private=False, list="general")
    # general is made for them: a list of the switcher (under More: nobody pinned it).
    expect(alice.locator('.lists-more-item[data-place="list:general"]')).to_have_count(1)
    expect(alice.locator('[data-place="list:team"]')).to_have_count(0)
    alice.goto("/tasks?list=general&view=open&group=none")
    expect(card(alice, "Agenda")).to_be_visible()
    # With a general there, it is offered once; a named list takes them instead.
    make_list(alice, "team")
    alice.goto("/tasks?list=board")
    dialog = delete_dialog(alice)
    expect(dialog.locator("#list-delete-to option")).to_have_text(["#general", "#team"])
    dialog.locator("#list-delete-to").select_option("team")
    dialog.locator("#list-delete-submit").click()
    alice.wait_for_url(re.compile(r"/tasks\?list=team$"))
    wait_for(alice, "Minutes", private=False, list="team")
    # general itself goes to another shared list; as the only one, it has none to
    # name, which the dialog says (and the server, when it has tasks).
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"role": "admin"}})
    alice.request.post("/login", form={"username": "alice", "password": "pw"})
    alice.goto("/tasks?list=general")
    dialog = delete_dialog(alice)
    expect(dialog.locator("#list-delete-to option")).to_have_text(["#team"])
    alice.keyboard.press("Escape")
    alice.goto("/tasks?list=team")
    dialog = delete_dialog(alice)
    dialog.locator("#list-delete-to").select_option(label="#general")
    dialog.locator("#list-delete-submit").click()
    alice.wait_for_url(re.compile(r"/tasks$"))
    wait_for(alice, "Minutes", list="general")
    alice.goto("/tasks?list=general")
    dialog = delete_dialog(alice)
    expect(dialog.locator("#list-delete-to option")).to_have_text(["No other shared list"])
    dialog.locator("#list-delete-submit").click()
    expect(dialog).to_be_visible()
    expect(dialog.locator(".rename-error")).to_contain_text("A shared task is always in a list")
    assert task(alice, "Agenda")["list"] == "general"
    # general is a name as any other: renamed away, its tasks go along, and a
    # list made general takes the next tasks that lose theirs.
    alice.keyboard.press("Escape")
    alice.locator(".page-header-actions .page-menu-btn").click()
    alice.locator("#list-rename-btn").click()
    alice.locator("#list-rename-input").fill("minutes")
    alice.locator("#list-rename-submit").click()
    alice.wait_for_url("**/tasks?list=minutes")
    wait_for(alice, "Agenda", list="minutes")
    make_list(alice, "general")
    alice.goto("/tasks?list=minutes")
    dialog = delete_dialog(alice)
    expect(dialog.locator("#list-delete-to option")).to_have_text(["#general"])


@pytest.mark.task_dialog
def test_a_task_changing_hands_in_my_tasks_is_at_once_where_the_server_has_it(alice):
    """Let go, taken, reopened: the open page has the task where a page
    opened anew has it (the server's places), so a move beside it saves the
    order that shows. A move that isn't saved leaves the order as it was."""
    for title, who in (("A", "alice"), ("B", "alice"), ("C", "alice"), ("Free 1", ""), ("Free 2", "")):
        new(alice, title, list="team", assignee=who)
    assert alice.request.post("/tasks/mine-unassigned", form={"list": "team", "show": "1"}).ok
    mine = "/tasks?list=mine&view=open&group=none"
    other = alice.context.new_page()

    def both_show(*titles):
        shown = ".tasks-list > .task-item .task-title"
        expect(alice.locator(shown)).to_have_text(list(titles))
        other.goto(mine)
        expect(other.locator(shown)).to_have_text(list(titles))

    def give(title, who):
        modal = open_edit(alice, title)
        modal.locator("#task-edit-assignee").click()
        for _ in range(0 if who else 2):
            alice.keyboard.press("Backspace")
        if who:
            modal.locator("#task-edit-assignee").fill(who)
        modal.get_by_role("button", name="Save").click()
        expect(modal).to_be_hidden()
        wait_until(alice, lambda: (task(alice, title).get("assignee") or "") == who)

    def up(title):
        alice.keyboard.press("Escape")
        card(alice, title).locator(".task-title").click()
        with alice.expect_request(lambda r: r.url.endswith("/api/tasks/reorder")) as sent:
            alice.keyboard.press("Control+Shift+ArrowUp")
        sent.value.response()

    alice.goto(mine)
    both_show("C", "B", "A", "Free 2", "Free 1")
    give("C", "")                      # nothing ranked: under her own, at once
    both_show("B", "A", "Free 2", "Free 1", "C")
    alice.route("**/api/tasks**", lambda route: route.abort())
    up("A")
    expect(alice.get_by_text("Order not saved")).to_be_visible()
    alice.unroute("**/api/tasks**")
    both_show("B", "A", "Free 2", "Free 1", "C")
    up("A")
    both_show("A", "B", "Free 2", "Free 1", "C")
    give("Free 1", "alice")            # without a place: on top
    both_show("Free 1", "A", "B", "Free 2", "C")
    give("B", "")                      # with one: it stays
    both_show("Free 1", "A", "B", "Free 2", "C")
    # Ticked off it stays where it was; its place goes with the next move.
    box = card(alice, "A").locator(".task-checkbox input")
    box.check()
    wait_until(alice, lambda: all(t["title"] != "A" for t in alice.request.get("/api/tasks").json()))
    up("B")
    ticked = ["Free 1", "B", "A", "Free 2", "C"]
    expect(alice.locator(".tasks-list > .task-item .task-title")).to_have_text(ticked)
    with alice.expect_response(lambda r: "with=order" in r.url):   # read again: the server's order lacks it
        new(alice, "New", list="team", assignee="alice")
        alice.evaluate("document.dispatchEvent(new Event('visibilitychange'))")
    expect(alice.locator(".tasks-list > .task-item .task-title")).to_have_text(["New", *ticked])
    box.uncheck()
    both_show("New", "A", "Free 1", "B", "Free 2", "C")


def test_ranking_in_my_tasks_leaves_the_lists_order_alone(alice):
    """My tasks has the user's own manual order: a task ranked there is
    ranked for them, in that view; the list's order, which is everyone's,
    stays as it was."""
    page = alice
    for title in ("One", "Two"):
        new(page, title, list="team", assignee="alice")
    titles = page.locator(".tasks-list > .task-item .task-title")
    # On Today, where My tasks opens, the menu is there and says so too.
    page.goto("/tasks?list=mine&view=focus")
    expect(page.locator("select.tasks-sort")).to_be_visible()
    expect(page.locator("select.tasks-sort option").first).to_have_text("My order")
    page.goto("/tasks?list=mine&view=open&group=none")
    expect(titles).to_have_text(["Two", "One"])           # the list's order until ranked here
    # The Order menu says whose order this is.
    order = page.locator("select.tasks-sort")
    expect(order.locator("option").first).to_have_text("My order")
    expect(order).to_have_attribute("title", "Order (o): My order (yours alone: ranking here moves nothing in a list), Due date or Created")
    # And the way back from a sort is that entry.
    order.select_option("due")
    order.select_option(label="My order")
    expect(order).to_have_value("manual")
    expect(titles).to_have_text(["Two", "One"])
    one, two = task(page, "One")["id"], task(page, "Two")["id"]
    card(page, "One").locator(".task-title").click()
    with page.expect_request(lambda r: r.url.endswith("/api/tasks/reorder")) as sent:
        page.keyboard.press("Control+Shift+ArrowUp")
    assert sent.value.post_data_json == {"mine": True, "moves": [{"id": one, "after": None, "before": two}]}
    wait_until(page, lambda: page.request.get("/api/tasks?with=order").json()["order"] == [bare(one), bare(two)])
    # Nor does a write right after it, before the tasks are read again, move its card.
    card(page, "Two").locator(".task-title").click()
    with page.expect_response(lambda r: r.request.method == "PUT"):
        page.keyboard.press("i")
    expect(card(page, "Two").locator(".task-importance")).to_be_visible()
    expect(titles).to_have_text(["One", "Two"])
    # No task was written: the list's order is as it was.
    assert {t["title"]: t["sort_order"] for t in page.request.get("/api/tasks").json()} == {"One": 0, "Two": -1}
    page.goto("/tasks?list=team&view=open&group=none")
    expect(titles).to_have_text(["Two", "One"])
    expect(order.locator("option").first).to_have_text("Manual")
    expect(order).to_have_attribute("title", "Order (o): Manual, Due date or Created")
    # Back in My tasks, One is where it was put.
    page.goto("/tasks?list=mine&view=open&group=none")
    expect(titles).to_have_text(["One", "Two"])
    # A change to the task keeps its place (the answer's sort_order is the list's).
    page.request.put(f"/api/tasks/{one}", data={"due_date": "2031-01-01"})
    page.evaluate("document.dispatchEvent(new Event('visibilitychange'))")
    expect(card(page, "One").locator(".task-due, [class*=due]").first).to_be_visible()
    expect(titles).to_have_text(["One", "Two"])
    # bob's My tasks has his own order: nothing of alice's.
    page.request.post("/login", form={"username": "bob", "password": "pw"})
    assert page.request.get("/api/tasks?with=order").json()["order"] is None


@pytest.mark.task_dialog
def test_a_file_attached_in_the_dialog_is_the_tasks(alice, wiki):
    """A file attached to a new task is uploaded for an id the dialog makes
    up, and the task is created with that id: its files are kept by the task
    in its space (here her own: a new task is in her Inbox), so they are
    seen by who sees it. An existing task's go by its id."""
    alice.goto("/tasks?list=team")
    alice.keyboard.press("c")
    alice.keyboard.press("t")
    modal = alice.locator("#task-edit-modal")
    expect(modal).to_be_visible()
    modal.locator("#task-edit-title").fill("With a file")
    modal.locator("#task-edit-attach").set_input_files({"name": "notes.txt", "mimeType": "text/plain", "buffer": b"hello"})
    notes = task_notes(modal)
    notes.expect_text(re.compile(r"^\[notes\.txt\]\(/_tasks/files/[0-9a-f-]{36}/_assets/notes\.txt\)$"))
    id = re.search(r"files/([0-9a-f-]{36})/", notes.text()).group(1)
    modal.get_by_role("button", name="Save").click()
    wait_for(alice, "With a file", id=f"{id}@~/alice/home")
    assert (wiki.root / layout.task_upload(layout.own("alice"), id, "notes.txt")).read_bytes() == b"hello"
    assert not (wiki.root / layout.task_files(layout.MAIN, id)).exists()
    # An edited task's files go by its id.
    alice.goto("/tasks?view=open&group=none")
    modal = open_edit(alice, "With a file")
    modal.locator("#task-edit-attach").set_input_files({"name": "more.txt", "mimeType": "text/plain", "buffer": b"more"})
    task_notes(modal).expect_text(re.compile(rf"/_tasks/files/{id}/_assets/more\.txt"))


def test_a_file_of_a_new_task_without_random_uuid(alice, wiki):
    """Over plain http a browser has no crypto.randomUUID: the dialog puts
    the new task's id together itself, and another one for the next task."""
    alice.add_init_script("delete Crypto.prototype.randomUUID")
    alice.goto("/tasks?view=open&group=none")
    assert alice.evaluate("typeof crypto.randomUUID") == "undefined"
    modal = alice.locator("#task-edit-modal")
    ids = []
    for title in ("One", "Two"):
        alice.locator("#task-add-btn").click()
        expect(modal).to_be_visible()
        modal.locator("#task-edit-title").fill(title)
        modal.locator("#task-edit-attach").set_input_files({"name": "notes.txt", "mimeType": "text/plain", "buffer": b"hello"})
        notes = task_notes(modal)
        notes.expect_text(re.compile(r"/_tasks/files/[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}/_assets/notes\.txt\)$"))
        ids.append(re.search(r"files/([0-9a-f-]{36})/", notes.text()).group(1))
        modal.get_by_role("button", name="Save").click()
        wait_for(alice, title, id=f"{ids[-1]}@~/alice/home")
        expect(modal).to_be_hidden()
    assert ids[0] != ids[1]


@pytest.mark.task_dialog
def test_a_file_pasted_into_a_comment_is_the_tasks(alice, wiki):
    """A comment's file is kept by the task, as its description's are."""
    id = bare(new(alice, "Talked about")["id"])
    alice.goto("/tasks?view=open&group=none")
    modal = open_edit(alice, "Talked about")
    modal.locator("#task-edit-comment-open").click()
    comment = task_comment(modal)
    comment.locator.evaluate("""ta => { const data = new DataTransfer();
        data.items.add(new File(['hello'], 'notes.txt', { type: 'text/plain' }));
        ta.dispatchEvent(new ClipboardEvent('paste', { clipboardData: data, bubbles: true, cancelable: true })); }""")
    comment.expect_text(re.compile(rf"\(/_tasks/files/{id}/_assets/notes\.txt\)"))


@pytest.mark.parametrize("which", ["a deleted task's", "a new task's, sent by a page of the version before"])
@pytest.mark.task_dialog
def test_a_file_refused_as_no_tasks_leaves_the_text(alice, which):
    """An upload for an id no task has that doesn't say the task is new:
    the dialog says why, and only the file's placeholder goes."""
    first = new(alice, "First", description="As it was")
    alice.goto("/tasks?view=open&group=none")
    modal = alice.locator("#task-edit-modal")
    notes = task_notes(modal)
    if which.startswith("a deleted"):
        open_edit(alice, "First")
        assert alice.request.delete(f"/api/tasks/{first['id']}").ok
    else:
        alice.evaluate("""() => { const append = FormData.prototype.append;
            FormData.prototype.append = function (name, ...rest) { if (name !== 'new') append.call(this, name, ...rest); }; }""")
        alice.locator("#task-add-btn").click()
        notes.set_text("As it was")
    said = []   # accepted as it opens: an open alert holds the page
    alice.once("dialog", lambda d: (said.append(d.message), d.accept()))
    with alice.expect_event("dialog"):
        modal.locator("#task-edit-attach").set_input_files(ATTACHED[:1])
    assert [s.strip() for s in said] == ["No such task"]
    notes.expect_text("As it was")
    expect(modal).to_be_visible()


def held_route(page, url):
    """The requests to url, held back until a test lets them go."""
    held = []
    page.route(url, lambda route: held.append(route))
    return held


ATTACHED = [{"name": n, "mimeType": "text/plain", "buffer": b"hello"} for n in ("one.txt", "two.txt")]


@pytest.mark.parametrize("answer", ["uploaded", "cut off", "conflict"])
@pytest.mark.parametrize("first, then", [("First", "Second"), ("First", None), (None, None)])
@pytest.mark.task_dialog
def test_an_upload_still_running_leaves_the_next_task_alone(alice, first, then, answer):
    """A file still uploading when the dialog opens on another task (None: a
    new one) isn't linked there, nor are the files after it uploaded for
    it: a notice says that each wasn't attached."""
    for title in ("First", "Second"):
        new(alice, title, description="As it was")
    alice.goto("/tasks?view=open&group=none")
    modal = alice.locator("#task-edit-modal")
    notes = task_notes(modal)

    def open_dialog(title):
        if title:
            return open_edit(alice, title)
        alice.locator("#task-add-btn").click()
        expect(modal).to_be_visible()
        notes.set_text("As it was")

    held = held_route(alice, "**/api/upload")
    open_dialog(first)
    modal.locator("#task-edit-attach").set_input_files(ATTACHED)
    wait_until(alice, lambda: held, settled=False)
    modal.get_by_role("button", name="Cancel").click()
    expect(modal).to_be_hidden()
    open_dialog(then)
    modal.locator("#task-edit-title").focus()
    if answer == "uploaded":
        held[0].continue_()
    elif answer == "cut off":
        held[0].abort()
    else:
        held[0].fulfill(status=409, json={"conflict": True, "filename": "one.txt"})
    for name in ("one.txt", "two.txt"):
        expect(alice.get_by_text(f"“{name}” wasn’t attached: the dialog shows another task now.")).to_be_visible()
    notes.expect_text("As it was")
    expect(modal.locator("#task-edit-title")).to_be_focused()
    expect(alice.locator("#upload-conflict-modal")).to_be_hidden()
    assert len(held) == 1


def drop_upload(page, field, name):
    """A file of that name dropped on the field (the comment field has no
    Attach button), as the description's Attach gives one."""
    files = page.evaluate_handle("""name => {
        const dt = new DataTransfer();
        dt.items.add(new File(['hello'], name, { type: 'text/plain' }));
        return dt;
    }""", name)
    field.dispatch_event("drop", {"dataTransfer": files})


def start_upload(page, modal, field):
    """one.txt attached in the dialog's field ("description" or "comment"),
    its upload held: the held routes."""
    held = held_route(page, "**/api/upload")
    if field == "comment":
        modal.locator("#task-edit-title").press("Alt+c")
        task_comment(modal).set_text("See ")
        drop_upload(page, task_comment(modal).locator, "one.txt")
    else:
        modal.locator("#task-edit-attach").set_input_files(ATTACHED[:1])
    wait_until(page, lambda: held, settled=False)
    return held


@pytest.mark.parametrize("field", ["new description", "description", "comment"])
@pytest.mark.task_dialog
def test_save_while_a_file_uploads_waits_for_its_link(alice, field):
    """Save pressed while a file is still uploading: the dialog stays open
    until the upload is done, then saves the text with the file's link,
    never the placeholder [one.txt]()."""
    new(alice, "First", description="As it was")
    alice.goto("/tasks?view=open&group=none")
    modal = alice.locator("#task-edit-modal")
    if field == "new description":
        alice.locator("#task-add-btn").click()
        modal.locator("#task-edit-title").fill("Paint the door")
    else:
        open_edit(alice, "First")
    held = start_upload(alice, modal, field.split()[-1])
    save = modal.locator(".task-edit-actions").get_by_role("button", name="Save")
    save.click()
    expect(modal).to_be_visible()
    held[0].continue_()
    expect(modal).to_be_hidden()
    if field == "comment":
        wait_until(alice, lambda: task(alice, "First").get("comments"))
        texts = [c["text"] for c in task(alice, "First")["comments"]]
        assert len(texts) == 1
        saved = texts[0]
    else:
        title = "Paint the door" if field == "new description" else "First"
        wait_until(alice, lambda: "one.txt" in (next((t for t in alice.request.get("/api/tasks").json()
                                                       if t["title"] == title), {}).get("description") or ""))
        saved = task(alice, title)["description"]
    assert re.search(r"\[one\.txt\]\(/_tasks/files/[^)]+/one\.txt\)", saved), saved
    assert "[one.txt]()" not in saved


@pytest.mark.parametrize("then", ["closed", "Second", "First"])
@pytest.mark.task_dialog
def test_cancel_while_save_waits_for_a_file_saves_nothing(alice, then):
    """Nor when the same task or another one was opened since."""
    for title in ("First", "Second"):
        new(alice, title, description="As it was")
    alice.goto("/tasks?view=open&group=none")
    modal = alice.locator("#task-edit-modal")
    title = modal.locator("#task-edit-title")
    open_edit(alice, "First")
    title.fill("Dropped")
    held = start_upload(alice, modal, "description")
    puts = []
    alice.on("request", lambda r: puts.append(r.post_data) if r.method == "PUT" else None)
    modal.locator(".task-edit-actions [type=submit]").click()
    modal.locator("#task-edit-cancel").click()
    expect(modal).to_be_hidden()
    if then != "closed":
        open_edit(alice, then)
        title.fill("typing")
    held[0].continue_()
    alice.wait_for_timeout(800)
    assert puts == []
    if then != "closed":
        expect(modal).to_be_visible()
        expect(title).to_have_value("typing")


@pytest.mark.task_dialog
def test_save_waiting_for_a_file_saves_the_assignee_typed_meanwhile(alice):
    """Save waits for a file still uploading; the name typed into Assignee
    meanwhile is the one saved, not the one there when Save was pressed."""
    new(alice, "First", description="As it was", list="team")
    alice.goto("/tasks?view=open&group=none")
    modal = open_edit(alice, "First")
    held = start_upload(alice, modal, "description")
    modal.locator(".task-edit-actions").get_by_role("button", name="Save").click()
    expect(modal).to_be_visible()
    modal.locator("#task-edit-assignee").fill("bob")
    held[0].continue_()
    expect(modal).to_be_hidden()
    wait_until(alice, lambda: "one.txt" in (task(alice, "First").get("description") or ""))
    assert task(alice, "First").get("assignee") == "bob"


@pytest.mark.parametrize("then", ["closed", "reopened"])
@pytest.mark.parametrize("field", ["description", "comment"])
@pytest.mark.task_dialog
def test_an_upload_still_running_when_its_dialog_closes_is_linked_nowhere(alice, field, then):
    """A file still uploading when its dialog is cancelled, and the dialog
    perhaps opened again on the same task: its link goes into no field (not
    the closed one, not the reopened one); a notice says it wasn't
    attached, and why."""
    new(alice, "First", description="As it was")
    alice.goto("/tasks?view=open&group=none")
    modal = open_edit(alice, "First")
    held = start_upload(alice, modal, field)
    modal.locator(".task-edit-actions").get_by_role("button", name="Cancel").click()
    expect(modal).to_be_hidden()
    if then == "reopened":
        open_edit(alice, "First")
    held[0].continue_()
    why = "its dialog was closed" if then == "closed" else "the dialog was opened again"
    expect(alice.get_by_text(f"“one.txt” wasn’t attached: {why}.")).to_be_visible()
    if then == "closed":
        open_edit(alice, "First")
    task_notes(modal).expect_text("As it was")
    modal.locator("#task-edit-title").press("Alt+c")
    task_comment(modal).expect_text("")
    assert task(alice, "First")["description"] == "As it was"
    assert not task(alice, "First").get("comments")


@pytest.mark.parametrize("answer", ["uploaded", "cut off"])
@pytest.mark.parametrize("then", ["closed", "reopened"])
@pytest.mark.task_dialog
def test_a_comment_added_while_its_file_uploads_is_saved_after_cancel(alice, then, answer):
    """Add pressed while a file uploads into the comment, then the dialog
    cancelled (and perhaps opened again on the task): the comment is saved
    all the same once the upload ends, with the file's link (without its
    placeholder when the upload failed); the reopened field stays empty."""
    new(alice, "First", description="As it was")
    alice.goto("/tasks?view=open&group=none")
    modal = open_edit(alice, "First")
    held = start_upload(alice, modal, "comment")
    modal.locator("#task-edit-comments").get_by_role("button", name="Add").click()
    modal.locator(".task-edit-actions").get_by_role("button", name="Cancel").click()
    expect(modal).to_be_hidden()
    if then == "reopened":
        open_edit(alice, "First")
    if answer == "uploaded":
        held[0].continue_()
    else:
        held[0].abort()
    wait_until(alice, lambda: task(alice, "First").get("comments"))
    [saved] = [c["text"] for c in task(alice, "First")["comments"]]
    if answer == "uploaded":
        assert re.fullmatch(r"See \[one\.txt\]\(/_tasks/files/[^)]+/one\.txt\)", saved), saved
    else:
        assert saved == "See"
    if then == "reopened":
        expect(modal.locator(".task-comment-text")).to_have_count(1)
        modal.locator("#task-edit-title").press("Alt+c")
        task_comment(modal).expect_text("")
    assert task(alice, "First")["description"] == "As it was"


def comments_of(page, title="First"):
    return [c["text"] for c in task(page, title).get("comments") or []]


def in_dialog(page, *comments):
    """First with these comments, its dialog open: the dialog, what a button
    of its comments does, its foot's Save, the comment field."""
    made = new(page, "First")
    for text in comments:
        page.request.post(f"/api/tasks/{made['id']}/comments", data={"text": text})
    page.goto("/tasks?view=open&group=none")
    modal = open_edit(page, "First")
    box = modal.locator("#task-edit-comments")
    return (modal, lambda name: box.get_by_role("button", name=name, exact=True).click(),
            modal.locator(".task-edit-actions").get_by_role("button", name="Save"), task_comment(modal))


def upload_ends(page, held):
    with page.expect_response("**/api/upload"):
        held[0].continue_()
    settle(page)


@pytest.mark.parametrize("added", [False, True])
@pytest.mark.task_dialog
def test_a_cancelled_comment_is_dropped_with_its_file(alice, added):
    """Also one whose Add waits for the file: nothing of it is saved, and the
    link isn't put in the next comment, which stays to be added."""
    modal, press, _, field = in_dialog(alice)
    held = start_upload(alice, modal, "comment")
    if added:
        press("Add")
    press("Cancel")
    expect(alice.get_by_text("“one.txt” wasn’t attached: you cancelled the comment.")).to_be_visible()
    press("Write a comment…")
    field.set_text("Another")
    upload_ends(alice, held)
    field.expect_text("Another")
    assert comments_of(alice) == []
    press("Add")
    expect(field.locator).to_be_hidden()
    assert comments_of(alice) == ["Another"]


@pytest.mark.task_dialog
def test_a_save_waiting_for_a_comment_goes_on_as_that_is_cancelled(alice):
    """At once, without the comment, whether its upload ever ends or not."""
    modal, press, save, _ = in_dialog(alice)
    modal.locator("#task-edit-title").fill("Renamed")
    held = start_upload(alice, modal, "comment")
    save.click()
    press("Cancel")
    expect(modal).to_be_hidden()
    wait_until(alice, lambda: card(alice, "Renamed").count() == 1, settled=False)
    upload_ends(alice, held)
    assert comments_of(alice, "Renamed") == []


@pytest.mark.task_dialog
def test_edit_waiting_for_a_comment_ends_as_that_is_cancelled(alice):
    """The older comment doesn't take the field from what is typed next."""
    modal, press, _, field = in_dialog(alice, "Older")
    held = start_upload(alice, modal, "comment")
    press("Edit comment")
    press("Cancel")
    press("Write a comment…")
    field.set_text("Another")
    upload_ends(alice, held)
    field.expect_text("Another")
    assert comments_of(alice) == ["Older"]


@pytest.mark.parametrize("by", ["Cancel", "dialog closed", "dialog closed, saved at the same time"])
@pytest.mark.task_dialog
def test_an_edit_waiting_for_its_file_overwrites_no_newer_one(alice, by):
    """The same comment edited again and saved before the file is there."""
    modal, press, _, field = in_dialog(alice, "Grey")
    press("Edit comment")
    field.set_text("Older ")
    held = held_route(alice, "**/api/upload")
    drop_upload(alice, field.locator, "one.txt")
    wait_until(alice, lambda: held, settled=False)
    press("Save")
    if by == "Cancel":
        press("Cancel")
    else:
        modal.locator(".task-edit-actions").get_by_role("button", name="Cancel").click()
        expect(modal).to_be_hidden()
        open_edit(alice, "First")
    press("Edit comment")
    field.set_text("Newer text")
    if "same time" in by:
        out = held_route(alice, "**/api/tasks/*/comments/*")
        press("Save")
        wait_until(alice, lambda: out, settled=False)
        with alice.expect_response("**/api/upload"):
            held[0].continue_()
        alice.wait_for_timeout(300)               # the older one waits for it: nothing to see
        assert len(out) == 1
        out[0].continue_()
        alice.unroute("**/api/tasks/*/comments/*")
        expect(field.locator).to_be_hidden()
    else:
        press("Save")
        expect(field.locator).to_be_hidden()
        upload_ends(alice, held)
    if by != "Cancel":
        expect(alice.get_by_text("Comment not saved: it was changed meanwhile.")).to_be_visible()
    settle(alice)
    assert comments_of(alice) == ["Newer text"]


@pytest.mark.task_dialog
def test_an_edit_waiting_for_its_file_is_saved_after_the_dialog(alice):
    """Nobody changed the comment meanwhile."""
    modal, press, _, field = in_dialog(alice, "Grey")
    press("Edit comment")
    field.set_text("Older ")
    held = held_route(alice, "**/api/upload")
    drop_upload(alice, field.locator, "one.txt")
    wait_until(alice, lambda: held, settled=False)
    press("Save")
    modal.locator(".task-edit-actions").get_by_role("button", name="Cancel").click()
    held[0].continue_()
    wait_until(alice, lambda: comments_of(alice) != ["Grey"])
    [text] = comments_of(alice)
    assert text.startswith("Older [one.txt](/_tasks/files/"), text


@pytest.mark.parametrize("then", ["typed", "added with a file", "reopened"])
@pytest.mark.task_dialog
def test_a_comment_begun_while_save_waits_for_a_file_is_saved_too(alice, then):
    """The file is the description's. In the dialog closed and opened again
    the old Save touches nothing."""
    modal, press, save, field = in_dialog(alice)
    held = start_upload(alice, modal, "description")
    save.click()
    if then == "reopened":
        modal.locator(".task-edit-actions").get_by_role("button", name="Cancel").click()
        expect(modal).to_be_hidden()
        open_edit(alice, "First")
    press("Write a comment…")
    field.set_text("Another ")
    if then == "added with a file":
        drop_upload(alice, field.locator, "two.txt")
        wait_until(alice, lambda: len(held) == 2, settled=False)
        press("Add")
        with alice.expect_response("**/api/upload"):
            held[0].continue_()
        alice.wait_for_timeout(300)               # Save waits on for this one's file: nothing to see
        expect(field.locator).to_be_visible()
        held[1].continue_()
    else:
        upload_ends(alice, held)
    if then == "reopened":
        expect(modal).to_be_visible()
        field.expect_text("Another ")
        assert comments_of(alice) == [] and not task(alice, "First").get("description")
        return
    expect(modal).to_be_hidden()
    wait_until(alice, lambda: "one.txt" in (task(alice, "First").get("description") or ""))
    [text] = comments_of(alice)
    assert text == "Another" if then == "typed" else text.startswith("Another [two.txt](/_tasks/files/"), text


@pytest.mark.parametrize("field, by", [("description", "Save"), ("comment", "Save"), ("comment", "Add")])
@pytest.mark.task_dialog
def test_a_second_save_while_a_file_uploads_saves_without_it(alice, field, by):
    """An upload that doesn't end holds Save (or Add) no longer than the
    next press: that one saves at once without the file, its placeholder
    taken out, and a notice names it; the upload, ending later, links
    nowhere."""
    new(alice, "First", description="As it was")
    alice.goto("/tasks?view=open&group=none")
    modal = open_edit(alice, "First")
    notes = task_notes(modal)
    if field == "description":
        notes.set_text("Blue ")
    held = start_upload(alice, modal, field)
    button = modal.locator(".task-edit-actions" if by == "Save" else "#task-edit-comments").get_by_role("button", name=by)
    button.click()
    expect(modal).to_be_visible()
    button.click()
    expect(alice.get_by_text("“one.txt” is still uploading: saved without it.")).to_be_visible()
    if by == "Save":
        expect(modal).to_be_hidden()
    else:
        expect(task_comment(modal).locator).to_be_hidden()
    if field == "description":
        wait_until(alice, lambda: task(alice, "First")["description"] != "As it was", settled=False)   # the upload still held
        assert task(alice, "First")["description"].strip() == "Blue"
    else:
        wait_until(alice, lambda: task(alice, "First").get("comments"), settled=False)
        assert [c["text"] for c in task(alice, "First")["comments"]] == ["See"]
    with alice.expect_response("**/api/upload"):
        held[0].continue_()
    if by == "Add":
        expect(task_comment(modal).locator).to_be_hidden()
        notes.expect_text("As it was")
    saved = task(alice, "First")
    assert "one.txt" not in saved["description"] + "".join(c["text"] for c in saved.get("comments", []))


@pytest.mark.parametrize("refused", [False, True])
@pytest.mark.parametrize("then", ["Second", "First"])
@pytest.mark.parametrize("by", ["Save", "Add"])
@pytest.mark.task_dialog
def test_a_comment_still_being_saved_leaves_the_next_dialog_alone(alice, by, then, refused):
    """The dialog cancelled while its comment is saved and opened again, on
    another task or the same: the end of that save neither saves, closes
    nor changes what is written there by now."""
    new(alice, "First", list="team", assignee="bob")
    new(alice, "Second", list="team")
    alice.goto("/tasks?list=team&view=open&group=none")
    held = held_route(alice, "**/api/tasks/*/comments")
    modal = open_edit(alice, "First")
    title, field = modal.locator("#task-edit-title"), task_comment(modal)
    title.fill("First, renamed")
    title.press("Alt+c")
    field.set_text("Called")
    modal.locator(".task-edit-actions" if by == "Save" else "#task-edit-comments").get_by_role("button", name=by).click()
    wait_until(alice, lambda: held, settled=False)
    modal.get_by_role("button", name="Cancel").last.click()
    expect(modal).to_be_hidden()

    open_edit(alice, then)
    title.fill("Another title")
    title.press("Alt+c")
    expect(field.locator).to_be_enabled()
    field.set_text("A draft")
    title.focus()
    if refused:
        held[0].fulfill(status=500, json={"error": "No room left"})
        expect(alice.get_by_text("No room left")).to_be_visible()
    else:
        held[0].continue_()
        expect(alice.locator(".task-item", has_text="First").locator(".task-comments-btn")).to_contain_text("1")
    expect(title).to_be_focused()
    expect(title).to_have_value("Another title")
    field.expect_text("A draft")
    assert {t["title"]: t.get("assignee") for t in alice.request.get("/api/tasks").json()} == {"First": "bob", "Second": None}

    # And the dialog saves as ever, its comment too.
    alice.unroute("**/api/tasks/*/comments")
    modal.locator(".task-edit-actions").get_by_role("button", name="Save").click()
    expect(modal).to_be_hidden()
    wait_for(alice, "Another title", assignee="bob" if then == "First" else None)
    assert [c["text"] for c in task(alice, "Another title")["comments"]] == (
        ["Called"] if then == "First" and not refused else []) + ["A draft"]


@pytest.mark.task_dialog
def test_cancel_while_the_comment_is_being_saved_drops_the_rest(alice):
    """Save saves the comment first; cancelled meanwhile, the comment is
    there and the task is as it was."""
    new(alice, "First", list="team")
    alice.goto("/tasks?list=team&view=open&group=none")
    held = held_route(alice, "**/api/tasks/*/comments")
    modal = open_edit(alice, "First")
    title = modal.locator("#task-edit-title")
    title.fill("First, renamed")
    title.press("Alt+c")
    task_comment(modal).set_text("Called")
    modal.locator(".task-edit-actions").get_by_role("button", name="Save").click()
    wait_until(alice, lambda: held, settled=False)
    modal.get_by_role("button", name="Cancel").last.click()
    expect(modal).to_be_hidden()
    sent = []
    alice.on("request", lambda r: sent.append((r.method, r.url.rsplit("/api/", 1)[-1])) if r.method != "GET" else None)
    held[0].continue_()
    expect(card(alice, "First").locator(".task-comments-btn")).to_contain_text("1")
    alice.wait_for_load_state("networkidle")
    assert [s for s in sent if s[1] != "render-notes"] == []
    expect(modal).to_be_hidden()
    assert task(alice, "First")["comments"][0]["text"] == "Called"


def held_writes(page, url, method):
    """The requests to url of this method, held back until a test lets them
    go; the others go on as ever."""
    held = []
    page.route(url, lambda route: held.append(route) if route.request.method == method else route.fallback())
    return held


def expect_fields(modal, list, assignee, tags, due, start, importance, repeat):
    """The task dialog's fields under the description hold these; repeat:
    its type, Every and From done."""
    field = lambda name: modal.locator(f"#task-edit-{name}")
    expect(field("list")).to_have_value(list)
    expect(modal.locator(".task-field-assignee .tag-chip-label")).to_have_text(assignee)
    expect(modal.locator(".task-field:has(#task-edit-tags) .tag-chip-label")).to_have_text(tags)
    expect(field("due")).to_have_value(due)
    expect(field("start")).to_have_value(start)
    expect(field("importance")).to_have_value(importance)
    rec_type, every, from_done = repeat
    expect(field("rec-type")).to_have_value(rec_type)
    expect(field("rec-interval")).to_have_value(every)
    expect(field("rec-from")).to_be_checked(checked=from_done)


@pytest.mark.parametrize("then_closed", [False, True])
@pytest.mark.task_dialog
def test_a_save_refused_after_another_dialog_opened_keeps_what_was_typed(alice, then_closed):
    """A task's save refused once another dialog opened (and maybe closed
    again): that dialog is left alone, a notice says so, and what was typed
    or chosen, in every field, comes back when the task opens again, saved by
    its Save."""
    make_list(alice, "shed")
    for title in ("First", "Second"):
        new(alice, title, description="As it was", list="team")
    start, due = ((date.today() + timedelta(days=n)).isoformat() for n in (2, 5))
    alice.goto("/tasks?view=open&group=none")
    held = held_writes(alice, "**/api/tasks/*", "PUT")
    modal = open_edit(alice, "First")
    title, notes = modal.locator("#task-edit-title"), task_notes(modal)
    title.fill("First, renamed")
    notes.set_text("Typed in First")
    modal.locator("#task-edit-list").select_option("shed")
    modal.locator("#task-edit-assignee").fill("bob")
    modal.locator("#task-edit-assignee").press("Enter")
    modal.locator("#task-edit-tags").press_sequentially("garden,")
    for field, day in (("due", due), ("start", start)):
        modal.locator(f"[data-date-trigger='task-edit-{field}']").click()
        pick_date(alice.locator(".tasks-datepicker"), day)
    modal.locator("#task-edit-importance").select_option("high")
    modal.locator("#task-edit-more-repeat").click()
    modal.locator("#task-edit-rec-type").select_option("weekly")
    modal.locator("#task-edit-rec-interval").fill("2")
    modal.locator("#task-edit-rec-from").check()
    expect_fields(modal, list="shed", assignee=["@bob"], tags=["#garden"], due=due, start=start,
                  importance="high", repeat=("weekly", "2", True))
    modal.locator(".task-edit-actions").get_by_role("button", name="Save").click()
    wait_until(alice, lambda: held, settled=False)
    expect(modal).to_be_hidden()

    open_edit(alice, "Second")
    expect_fields(modal, list="team", assignee=[], tags=[], due="", start="", importance="", repeat=("", "1", False))
    title.fill("Second, renamed")
    if then_closed:
        modal.get_by_role("button", name="Cancel").last.click()
        expect(modal).to_be_hidden()
    else:
        title.focus()
    held[0].fulfill(status=409, json={"error": "Changed meanwhile"})
    expect(alice.get_by_text("“First, renamed” wasn’t saved: what you typed comes back when you open it again.")).to_be_visible()
    if then_closed:
        expect(modal).to_be_hidden()
    else:
        expect(title).to_be_focused()
        expect(title).to_have_value("Second, renamed")
        notes.expect_text("As it was")
        modal.get_by_role("button", name="Cancel").last.click()
    alice.unroute("**/api/tasks/*")
    assert task(alice, "First")["description"] == "As it was"

    open_edit(alice, "First")
    expect(title).to_have_value("First, renamed")
    notes.expect_text("Typed in First")
    expect_fields(modal, list="shed", assignee=["@bob"], tags=["#garden"], due=due, start=start,
                  importance="high", repeat=("weekly", "2", True))
    expect(alice.get_by_text("What you typed in “First, renamed” is back: it wasn’t saved yet.")).to_be_visible()
    modal.locator(".task-edit-actions").get_by_role("button", name="Save").click()
    expect(modal).to_be_hidden()
    wait_for(alice, "First, renamed", description="Typed in First", list="shed", assignee="bob", tags=["garden"],
             due_date=due, start_date=start, importance="high")
    repeat = task(alice, "First, renamed")["recurrence"]
    assert (repeat["type"], repeat["interval"], repeat["from"]) == ("weekly", 2, "completion")
    assert task(alice, "Second")["description"] == "As it was"


@pytest.mark.parametrize("then", ["deleted", "unreadable", "moved"])
@pytest.mark.task_dialog
def test_a_private_tasks_text_never_shows_as_the_shared_ones(alice, wiki, then):
    """Typed for an Inbox task and refused once another dialog opened. The shared copy of its id shows and
    saves its own fields: the text is offered to be copied where its task is deleted, and waits for it while
    its file can't be read. Moved to a shared list by its user, the task takes the text, its form saying
    where it is now."""
    alice.context.grant_permissions(["clipboard-read", "clipboard-write"])
    mine = new(alice, "First", due_date="2031-01-01")
    new(alice, "Copy", list="team")
    new(alice, "Second", list="team")
    files = {title: next(p for p in wiki.root.rglob("tasks.json") if f'"{title}"' in p.read_text(encoding="utf-8")) for title in ("First", "Copy")}
    if then != "moved":
        other = task(alice, "Copy")
        files["Copy"].write_text(files["Copy"].read_text(encoding="utf-8").replace(bare(other["id"]), bare(mine["id"])), encoding="utf-8")
    alice.goto("/tasks?view=open&group=none")
    held = held_writes(alice, "**/api/tasks/*", "PUT")
    modal = open_edit(alice, "First")
    title, lists, note = (modal.locator(f"#task-edit-{name}") for name in ("title", "list", "list-note"))
    save = modal.locator(".task-edit-actions").get_by_role("button", name="Save")
    title.fill("First, my secret")
    save.click()
    wait_until(alice, lambda: held, settled=False)
    open_edit(alice, "Second")
    if then == "deleted":      # the notice comes in a dialog that leaves the page as it closes
        assert alice.request.delete(f"/api/tasks/{mine['id']}").ok
        modal.get_by_role("button", name="Cancel").last.click()
        card(alice, "Second").locator(".task-title").click(button="right")
        alice.get_by_role("menuitem", name="Move to list…").click()
        expect(alice.locator(".bulk-list-modal")).to_be_visible()
    if then == "unreadable":
        whole = files["First"].read_text(encoding="utf-8")
        files["First"].write_text("<<<<<<< broken", encoding="utf-8")
    if then == "moved":
        held[0].fulfill(status=409, json={"error": "Changed meanwhile"})
    else:
        held[0].continue_()
    lost = alice.locator(".task-undo-toast", has_text="“First, my secret” wasn’t saved: the task is not there any more, or not yours to change.")
    waits = alice.get_by_text("“First, my secret” wasn’t saved: what you typed comes back when you open it again.")
    expect(lost if then == "deleted" else waits).to_be_visible()
    alice.unroute("**/api/tasks/*")
    if then == "deleted":
        alice.keyboard.press("Escape")
        expect(alice.locator(".bulk-list-modal")).to_have_count(0)
        expect(lost).to_be_visible()
    else:
        modal.get_by_role("button", name="Cancel").last.click()
    back = alice.get_by_text("What you typed in “First, my secret” is back: it wasn’t saved yet.")

    if then == "moved":
        card(alice, "First").locator(".task-title").click(button="right")
        alice.get_by_role("menuitem", name="Move to list…").click()
        alice.locator(".bulk-list-modal .bulk-list-row[data-list=team]").click()
        say_yes(alice)
        wait_for(alice, "First", private=False, list="team")
        open_edit(alice, "First")
        expect(back).to_contain_text("The task is in team now.")
        expect(title).to_have_value("First, my secret")
    else:
        open_edit(alice, "Copy")
        expect(title).to_have_value("Copy")
        expect(modal.locator("#task-edit-due")).to_have_value("")
        expect(back).to_have_count(0)
        title.fill("Copy, changed")
    if then == "unreadable":
        files["First"].write_text(whole, encoding="utf-8")   # (no task is saved while a file can't be read)
    expect(lists).to_have_value("team")
    expect(note).to_be_hidden()
    save.click()
    expect(modal).to_be_hidden()
    if then == "moved":
        wait_for(alice, "First, my secret", private=False, list="team", due_date="2031-01-01")
        return
    wait_for(alice, "Copy, changed", list="team", due_date=None)
    assert "secret" not in files["Copy"].read_text(encoding="utf-8")
    if then == "unreadable":      # it waits still, until its task is deleted here
        alice.evaluate("document.dispatchEvent(new Event('visibilitychange'))")
        alice.once("dialog", lambda d: d.accept())
        for item in ("Won't do", "Delete for good…"):
            card(alice, "First").locator(".task-title").click(button="right")
            alice.get_by_role("menuitem", name=item).click()
            if item == "Won't do":
                expect(card(alice, "First")).to_have_count(0)
                alice.locator("#task-closed-link").click()
        expect(lost).to_be_visible()
        lost.get_by_role("button", name="Close").click()
    else:
        lost.get_by_role("button", name="Copy what you typed").click()
        wait_until(alice, lambda: alice.evaluate("navigator.clipboard.readText()") == "First, my secret")
    expect(lost).to_have_count(0)


@pytest.mark.task_dialog
def test_a_refused_save_brings_back_keep_after_done(alice):
    """Keep after done, ticked in a save that is refused once another dialog
    opened: not in that dialog, ticked again when the task opens again, and
    saved by its Save. (A test of its own: such a task can't repeat, as the
    one above does.)"""
    for title in ("First", "Second"):
        new(alice, title, list="team")
    alice.goto("/tasks?view=open&group=none")
    held = held_writes(alice, "**/api/tasks/*", "PUT")
    modal = open_edit(alice, "First")
    keep, save = modal.locator("#task-edit-keep"), modal.locator(".task-edit-actions").get_by_role("button", name="Save")
    modal.locator("#task-edit-more-keep").click()
    expect(keep).to_be_checked()
    save.click()
    wait_until(alice, lambda: held, settled=False)
    expect(modal).to_be_hidden()

    open_edit(alice, "Second")
    expect(keep).to_be_hidden()
    expect(keep).not_to_be_checked()
    held[0].fulfill(status=409, json={"error": "Changed meanwhile"})
    expect(alice.get_by_text("“First” wasn’t saved: what you typed comes back when you open it again.")).to_be_visible()
    expect(keep).not_to_be_checked()
    modal.get_by_role("button", name="Cancel").last.click()
    alice.unroute("**/api/tasks/*")
    assert not task(alice, "First").get("keep")

    open_edit(alice, "First")
    expect(keep).to_be_visible()
    expect(keep).to_be_checked()
    save.click()
    expect(modal).to_be_hidden()
    wait_for(alice, "First", keep=True)
    assert not task(alice, "Second").get("keep")


@pytest.mark.parametrize("then", [None, "Second"])
@pytest.mark.parametrize("answer", ["refused", "no answer"])
@pytest.mark.task_dialog
def test_a_new_tasks_refused_create_brings_back_what_was_typed(alice, answer, then):
    """A new task's create refused or unanswered: its dialog comes back with
    what was typed, or, once another dialog opened, the next Add task
    brings it back; its Save makes the task once, with the id it was sent
    with."""
    new(alice, "Second", description="As it was")
    alice.goto("/tasks?view=open&group=none")
    held = held_writes(alice, "**/api/tasks", "POST")
    modal = alice.locator("#task-edit-modal")
    title, notes = modal.locator("#task-edit-title"), task_notes(modal)
    save = modal.locator(".task-edit-actions").get_by_role("button", name="Save")
    alice.locator("#task-add-btn").click()
    title.fill("Paint the door #home")
    notes.set_text("Blue")
    save.click()
    wait_until(alice, lambda: held, settled=False)
    expect(modal).to_be_hidden()
    sent_id = held[0].request.post_data_json["id"]
    if then:
        open_edit(alice, then)
    if answer == "refused":
        held[0].fulfill(status=400, json={"error": "No room left"})
        expect(alice.get_by_text("No room left")).to_be_visible()
    else:
        held[0].abort()
        expect(alice.get_by_text("Not saved: no answer from Zonewiki")).to_be_visible()
    alice.unroute("**/api/tasks")
    if then:
        expect(alice.get_by_text("“Paint the door #home” wasn’t saved: what you typed comes back when you open it again.")).to_be_visible()
        expect(title).to_have_value(then)
        notes.expect_text("As it was")
        modal.get_by_role("button", name="Cancel").last.click()
        alice.locator("#task-add-btn").click()
    expect(modal).to_be_visible()
    expect(title).to_have_value("Paint the door #home")
    notes.expect_text("Blue")
    save.click()
    expect(modal).to_be_hidden()
    wait_for(alice, "Paint the door", description="Blue")
    made = [t for t in alice.request.get("/api/tasks").json() if t["title"] == "Paint the door"]
    assert [(bare(t["id"]), t["tags"]) for t in made] == [(sent_id, ["home"])]
    assert task(alice, "Second")["description"] == "As it was"


@pytest.mark.parametrize("which", ["existing", "new"])
@pytest.mark.task_dialog
def test_a_save_while_signed_out_says_so_and_keeps_what_was_typed(alice, which):
    """The session gone, a task's save is refused. The notice says to sign in, the dialog comes back with what
    was typed; signed in again, Save writes it."""
    new(alice, "First", description="As it was")
    alice.goto("/tasks?view=open&group=none")
    modal = alice.locator("#task-edit-modal")
    title, notes = modal.locator("#task-edit-title"), task_notes(modal)
    if which == "existing":
        open_edit(alice, "First")
    else:
        alice.locator("#task-add-btn").click()
        title.fill("Paint the door")
    notes.set_text("Typed")
    signed_in = alice.context.cookies()
    alice.context.clear_cookies()
    save = modal.locator(".task-edit-actions").get_by_role("button", name="Save")
    save.click()
    expect(alice.get_by_text("Not saved: you’re no longer signed in as")).to_be_visible()
    expect(modal).to_be_visible()
    notes.expect_text("Typed")

    alice.context.add_cookies(signed_in)
    save.click()
    expect(modal).to_be_hidden()
    wait_for(alice, "First" if which == "existing" else "Paint the door", description="Typed")


def test_two_new_tasks_refused_after_another_dialog_opened_both_come_back(alice):
    """Two new tasks' creates unanswered while another dialog is open: each
    is kept, and the next two presses of New task bring them back, oldest first."""
    alice.goto("/tasks?view=open&group=none")
    held = held_writes(alice, "**/api/tasks", "POST")
    modal = alice.locator("#task-edit-modal")
    title = modal.locator("#task-edit-title")
    save = modal.locator(".task-edit-actions").get_by_role("button", name="Save")
    for t in ("Task A", "Task B"):
        alice.locator("#task-add-btn").click()
        title.fill(t)
        save.click()
        expect(modal).to_be_hidden()
    wait_until(alice, lambda: len(held) == 2, settled=False)
    alice.locator("#task-add-btn").click()
    for route in held:
        route.abort()
    for t in ("Task A", "Task B"):
        expect(alice.get_by_text(f"“{t}” wasn’t saved: what you typed comes back when you open it again.")).to_be_visible()
    alice.unroute("**/api/tasks")
    modal.get_by_role("button", name="Cancel").last.click()
    for t in ("Task A", "Task B", ""):
        alice.locator("#task-add-btn").click()
        expect(title).to_have_value(t)
        modal.get_by_role("button", name="Cancel").last.click()
        expect(modal).to_be_hidden()


def made_but_unanswered(page):
    """POST /api/tasks: the first reaches the server, which makes the task,
    and its answer is lost; the rest go on as ever."""
    sent = []

    def handle(route):
        if route.request.method != "POST" or sent:
            return route.fallback()
        sent.append(route.request.post_data_json)
        route.fetch()
        route.abort()
    page.route("**/api/tasks", handle)
    return sent


def test_a_create_made_but_unanswered_is_found_on_the_next_save(alice):
    """A new task the server made but whose answer was lost: Save again
    finds it, says so, shows it in the list, and makes no second one."""
    alice.goto("/tasks?view=open&group=none")
    sent = made_but_unanswered(alice)
    modal = alice.locator("#task-edit-modal")
    alice.locator("#task-add-btn").click()
    modal.locator("#task-edit-title").fill("Paint the door")
    save = modal.locator(".task-edit-actions").get_by_role("button", name="Save")
    save.click()
    expect(alice.get_by_text("Not saved: no answer from Zonewiki")).to_be_visible()
    expect(modal).to_be_visible()
    save.click()
    expect(alice.get_by_text("“Paint the door” was made when Zonewiki didn’t answer.")).to_be_visible()
    expect(modal).to_be_hidden()
    expect(card(alice, "Paint the door")).to_be_visible()
    assert [bare(t["id"]) for t in alice.request.get("/api/tasks").json() if t["title"] == "Paint the door"] == [sent[0]["id"]]


@pytest.mark.parametrize("which", ["existing", "new"])
@pytest.mark.task_dialog
def test_a_save_answered_by_a_page_not_the_task_is_not_saved(alice, which):
    """A 200 that isn't the task (a proxy's page, say): no save as far as
    the dialog knows; the notice says so and the dialog keeps the text."""
    new(alice, "First", description="As it was")
    alice.goto("/tasks?view=open&group=none")
    modal = alice.locator("#task-edit-modal")
    notes = task_notes(modal)
    method = "PUT" if which == "existing" else "POST"
    alice.route("**/api/tasks**", lambda route: route.fulfill(status=200, content_type="text/html", body="<p>Hello</p>")
                if route.request.method == method else route.fallback())
    if which == "existing":
        open_edit(alice, "First")
    else:
        alice.locator("#task-add-btn").click()
        modal.locator("#task-edit-title").fill("Paint the door")
    notes.set_text("Typed")
    modal.locator(".task-edit-actions").get_by_role("button", name="Save").click()
    expect(alice.get_by_text("Not saved: no answer from Zonewiki")).to_be_visible()
    expect(modal).to_be_visible()
    notes.expect_text("Typed")


def test_the_inbox_beside_all_tasks_shows_no_shared_task(alice, wiki):
    """A page with the Inbox and All tasks gets the tasks of both at once:
    a shared task in no list (a file changed by hand) shows in All tasks
    alone from the first draw, the user's own in both."""
    new(alice, "Capture")
    path = wiki.root / layout.tasks_file()
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(json.dumps([{"id": "loose", "title": "Loose", "created_at": "2026-01-01T10:00:00"}]))
    wiki.write("main/desk", "# Desk\n\n[[tasks: list=inbox view=open group=none]]\n\n[[tasks: view=open group=none]]\n")
    # No refetch: the tasks are those the page came with.
    alice.route(re.compile(r"/api/tasks(\?|$)"), lambda route: route.abort())
    alice.goto("/page/main/desk")
    inbox, everything = (alice.locator(".tasks-app:not([data-headless])").nth(i).locator(".task-title") for i in (0, 1))
    expect(everything).to_have_text(["Loose", "Capture"])
    expect(inbox).to_have_text(["Capture"])
