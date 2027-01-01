"""A task's assignee in the browser (docs/spec/users.md, Assigning tasks):
the modal's Assignee field, @name in a new task's title, the name on the
card, and the filter's @name, @me and @none."""

import html
import json
import re
import time
from datetime import date
from urllib.parse import quote

import pytest
from playwright.sync_api import expect

from conftest import box_of, card, filter_field, make_list, more_menu, open_edit, open_list_settings, say_yes, sign_in, today_tabs, wait_until
from editor_driver import composed_key, page_editor, task_comment
from tests import layout
from tests import said as say
from tests import settings


@pytest.fixture()
def alice(page, wiki, monkeypatch):
    """The browser, signed in as alice; bob can be assigned too, carol is a
    viewer and dan disabled. A task for someone is shared work, and with
    users a shared task is in a list: there is one, team (not pinned)."""
    monkeypatch.setattr(settings, "USERS", {name: ("pw", "") for name in ("alice", "bob", "carol", "dan")})
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"role": "admin"}, "carol": {"role": "viewer"},
                                                    "dan": {"disabled": "yes"}})
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    make_list(page, "team")
    return page


@pytest.fixture()
def bob(alice, new_page):
    """A second browser, signed in as bob."""
    page = new_page()
    page.request.post("/login", form={"username": "bob", "password": "pw"})
    return page


def new(page, title, **fields):
    """A task in the shared list team (list=None: in the user's Inbox)."""
    fields.setdefault("list", "team")
    resp = page.request.post("/api/tasks", data={"title": title, **{k: v for k, v in fields.items() if v is not None}})
    assert resp.ok, resp.text()
    return resp.json()


def task(page, title):
    return next(t for t in page.request.get("/api/tasks").json() if t["title"] == title)


def wait_for_assignee(page, title, name):
    def there():
        found = [t for t in page.request.get("/api/tasks").json() if t["title"] == title]
        return bool(found) and found[0].get("assignee") == name
    wait_until(page, there)


def test_the_card_names_who_has_it(alice):
    new(alice, "Mine", assignee="alice", tags=["work"])
    new(alice, "Bob's", assignee="bob")
    new(alice, "No one's")
    alice.goto("/tasks?view=open&group=none")
    mine = card(alice, "Mine").locator(".task-assignee")
    expect(mine).to_have_text("@alice")
    expect(mine).to_have_class(re.compile(r"\btask-assignee-me\b"))
    expect(mine).to_have_attribute("title", "Assigned to you")
    bobs = card(alice, "Bob's").locator(".task-assignee")
    expect(bobs).to_have_text("@bob")
    expect(bobs).not_to_have_class(re.compile(r"task-assignee-(me|former)"))
    expect(card(alice, "No one's").locator(".task-assignee")).to_have_count(0)
    # The list, then the tags; the name in its column (test_task_rows.py).
    expect(card(alice, "Mine").locator(".task-tags > *")).to_have_text(["team", "#work"])


@pytest.mark.task_dialog
def test_the_modal_assigns_with_completion(alice, monkeypatch):
    monkeypatch.setattr(settings, "USERS", {**settings.USERS, "bobby": ("pw", ""), "mel": ("pw", "")})
    new(alice, "Call Sam")
    alice.goto("/tasks?view=open&group=none")
    modal = open_edit(alice, "Call Sam")
    field = modal.locator("#task-edit-assignee")
    # A shared task always shows who has it: no one, and nothing to ask for.
    expect(field).to_be_visible()
    expect(field).to_have_attribute("placeholder", "No one")
    expect(modal.locator("[data-more=assignee]")).to_be_hidden()
    field.click()
    expect(modal.locator(".wikilink-ac-item")).to_have_count(0)     # nothing offered until something is typed
    field.type("@")
    expect(modal.locator(".wikilink-ac-item")).to_have_text(["@alice", "@bob", "@bobby", "@mel"])   # yourself first; no viewer, no one disabled
    field.type("b")
    expect(modal.locator(".wikilink-ac-item")).to_have_text(["@bob", "@bobby"])
    alice.keyboard.press("Tab")
    expect(modal.locator(".task-field-assignee .tag-chip-label")).to_have_text(["@bob"])
    expect(field).to_have_value("")
    expect(field).to_have_attribute("placeholder", "")         # not "No one" beside a name
    modal.get_by_role("button", name="Save").click()
    wait_for_assignee(alice, "Call Sam", "bob")
    expect(card(alice, "Call Sam").locator(".task-assignee")).to_have_text("@bob")
    # Another name replaces it, me too (not mel); the one there already, typed
    # whole, stays (not bobby); the × takes it off.
    modal = open_edit(alice, "Call Sam")
    expect(modal.locator(".task-field-assignee .tag-chip-label")).to_have_text(["@bob"])
    field = modal.locator("#task-edit-assignee")
    field.type("b")
    expect(modal.locator(".wikilink-ac-item")).to_have_text(["@bobby"])
    field.type("ob")
    expect(modal.locator(".wikilink-ac-item.selected")).to_have_text("@bob")
    alice.keyboard.press("Enter")
    expect(field).to_have_value("")
    expect(modal.locator(".task-field-assignee .tag-chip-label")).to_have_text(["@bob"])
    field.fill("me")
    alice.keyboard.press("Enter")
    expect(modal.locator(".task-field-assignee .tag-chip-label")).to_have_text(["@alice"])
    modal.locator(".task-field-assignee .tag-chip-x").click()
    expect(modal.locator(".task-field-assignee .tag-chip")).to_have_count(0)
    expect(modal.locator("#task-edit-assignee")).to_have_attribute("placeholder", "No one")
    modal.get_by_role("button", name="Save").click()
    wait_for_assignee(alice, "Call Sam", None)
    expect(card(alice, "Call Sam").locator(".task-assignee")).to_have_count(0)
    # The History says what happened.
    modal = open_edit(alice, "Call Sam")
    modal.locator("#task-edit-history summary").click()
    expect(modal.locator("#task-edit-history-list li").first).to_contain_text("Unassigned (was bob)")
    expect(modal.locator("#task-edit-history-list li").nth(1)).to_contain_text("Assigned to bob")


@pytest.mark.task_dialog
def test_a_name_that_is_no_user_keeps_the_modal_open(alice):
    new(alice, "Call Sam")
    alice.goto("/tasks?view=open&group=none")
    modal = open_edit(alice, "Call Sam")
    field = modal.locator("#task-edit-assignee")
    for name in ("carol", "dan", "zed"):
        field.fill(name)
        modal.get_by_role("button", name="Save").click()
        expect(modal).to_be_visible()
        assert "is no user a task can be assigned to" in field.evaluate("el => el.validationMessage")
    field.fill("bob")
    modal.get_by_role("button", name="Save").click()
    expect(modal).to_be_hidden()
    wait_for_assignee(alice, "Call Sam", "bob")


def test_a_new_task_s_title_assigns(alice, monkeypatch):
    """@name in a new task's title: the task is for that user, and the
    Assignee field shows it. A new task starts in the Inbox, which is alice's
    alone, so the dialog asks for a shared list and offers them; in a list of
    her own the task is hers, the field says so, and @name is text."""
    monkeypatch.setattr(settings, "USERS", {**settings.USERS, "mel": ("pw", "")})
    make_list(alice, "own", private=True)
    alice.goto("/tasks?view=open&group=none")
    alice.locator("#task-add-btn").click()
    modal = alice.locator("#task-edit-modal")
    title, lists = modal.locator("#task-edit-title"), modal.locator("#task-edit-list")
    expect(lists).to_have_value("")
    title.type("Call Sam @m")
    expect(modal.locator(".wikilink-ac-item")).to_have_text(["@mel"])
    title.type("e")                                # yourself, not mel
    alice.keyboard.press("Tab")
    expect(title).to_have_value("Call Sam @me")
    title.fill("")
    title.type("Call Sam @b")
    expect(modal.locator(".wikilink-ac-item")).to_have_text(["@bob"])
    alice.keyboard.press("Tab")
    expect(title).to_have_value("Call Sam @bob ")
    expect(modal.locator("#task-edit-quick")).to_have_text("@bob")
    expect(modal.locator(".task-field-assignee .tag-chip-label")).to_have_text(["@bob"])   # the field follows the title
    expect(lists).to_have_value("")                # nothing chosen for her
    target, note = modal.locator("#task-edit-target"), modal.locator("#task-edit-list-note")
    expect(target).to_have_text("A task for bob needs a shared list: choose or make one in List.")
    lists.select_option("team")
    expect(target).to_have_text(say.adds_to(say.MAIN_SEES, "team"))
    expect(note).to_be_hidden()                  # a new task: the line under the title says who sees it
    expect(modal.locator("#task-edit-assignee")).to_be_visible()   # in a shared list: who has it shows
    # A task in a private list she chose is hers: the field says so, and @bob is text.
    lists.select_option("private/own")
    expect(target).to_have_text(say.adds_to(say.ONLY_YOU, "Private / own"))
    expect(note).to_be_hidden()
    expect(modal.locator(".task-field-assignee .tag-chip-label")).to_have_text(["@alice"])
    expect(modal.locator(".task-field-assignee .tag-chip-x")).to_have_count(0)     # hers: not to be taken off
    expect(title).to_have_value("Call Sam @bob ")  # text now, and still there
    expect(modal.locator("#task-edit-quick")).to_be_hidden()
    # The same in the Inbox, once she chose it herself.
    lists.select_option("")
    expect(lists).to_have_value("")
    expect(target).to_have_text(say.adds_to(say.ONLY_YOU))
    expect(modal.locator(".task-field-assignee .tag-chip-label")).to_have_text(["@alice"])
    expect(modal.locator("#task-edit-quick")).to_be_hidden()
    lists.select_option("team")
    expect(target).to_have_text(say.adds_to(say.MAIN_SEES, "team"))
    expect(modal.locator("#task-edit-assignee")).to_be_visible()
    expect(modal.locator("#task-edit-quick")).to_have_text("@bob")
    modal.get_by_role("button", name="Save").click()
    wait_for_assignee(alice, "Call Sam", "bob")
    assert task(alice, "Call Sam")["list"] == "team" and task(alice, "Call Sam")["private"] is False
    # A name that is no user stays in the title, and the task in her Inbox.
    alice.locator("#task-add-btn").click()
    title.fill("Mail bob@example.org @zed")
    expect(modal.locator("#task-edit-quick")).to_be_hidden()
    expect(lists).to_have_value("")
    modal.get_by_role("button", name="Save").click()
    wait_until(alice, lambda: any(t["title"] == "Mail bob@example.org @zed" for t in alice.request.get("/api/tasks").json()))
    made = task(alice, "Mail bob@example.org @zed")
    assert "assignee" not in made and "list" not in made and made["private"] is True


def test_the_name_list_stays_when_the_filter_is_left_and_entered_again(alice, wiki):
    # Regression: leaving the field closes its list 150 ms later, and that
    # also closed the list of a field entered again meanwhile: Tab then
    # completed nothing (on a busy machine, in the test below).
    new(alice, "Bob's", assignee="bob")
    alice.goto("/tasks?view=open&group=none")
    search = filter_field(alice)
    search.focus()
    search.blur()
    search.type("@b")
    expect(alice.locator(".wikilink-ac-item")).to_have_text(["@bob"])
    alice.wait_for_timeout(300)                      # past the blur's 150 ms
    expect(alice.locator(".wikilink-ac-item")).to_have_text(["@bob"])


def test_the_filter_takes_names_me_and_none(alice, wiki):
    new(alice, "Mine", assignee="alice")
    new(alice, "Bob's", assignee="bob")
    new(alice, "Bob's too", assignee="bob")
    new(alice, "No one's")
    alice.goto("/tasks?view=open&group=none")
    expect(card(alice, "Mine")).to_be_visible()
    search = filter_field(alice)
    assert "@name" in search.get_attribute("title") and "@me" in search.get_attribute("title")   # the tooltip says so
    search.fill("@me")
    expect(alice.locator(".task-item")).to_have_count(1)
    expect(alice.locator(".task-item .task-title")).to_have_text(["Mine"])
    search.fill("@none")
    expect(alice.locator(".task-item")).to_have_count(1)
    expect(alice.locator(".task-item .task-title")).to_have_text(["No one's"])
    search.fill("-@me")
    expect(alice.locator(".task-item")).to_have_count(3)
    search.fill("@alice|bob")
    expect(alice.locator(".task-item")).to_have_count(3)
    # '@' from the list starts a name; me and none come first, then who has tasks.
    search.fill("")
    search.blur()
    alice.keyboard.press("@")
    expect(search).to_be_focused()
    expect(search).to_have_value("@")
    expect(alice.locator(".wikilink-ac-item")).to_have_text(["@me", "@none", "@bob", "@alice"])
    search.type("b")
    # Tab takes what the list offers: once it offers @bob alone, not before.
    expect(alice.locator(".wikilink-ac-item")).to_have_text(["@bob"])
    alice.keyboard.press("Tab")
    expect(alice.locator(".tasks-filter .tag-chip-label")).to_have_text(["@bob"])
    expect(alice.locator(".task-item")).to_have_count(2)
    # A new task here starts with the filter's assignee.
    alice.locator("#task-add-btn").click()
    modal = alice.locator("#task-edit-modal")
    expect(modal.locator(".task-field-assignee .tag-chip-label")).to_have_text(["@bob"])
    modal.locator("#task-edit-title").fill("Another for Bob")
    modal.locator("#task-edit-list").select_option("team")     # a task for someone: which shared list
    modal.get_by_role("button", name="Save").click()
    wait_for_assignee(alice, "Another for Bob", "bob")
    assert task(alice, "Another for Bob")["list"] == "team"      # out of her Inbox: a task for someone is shared
    expect(alice.locator(".task-item")).to_have_count(3)


@pytest.mark.task_dialog
def test_a_former_assignee_is_struck_through_and_counts_as_no_one(alice, monkeypatch):
    new(alice, "Bob's", assignee="bob")
    new(alice, "Mine", assignee="alice")
    # (erin: someone alice can still give a task to, so the dialog has its Assignee field.)
    monkeypatch.setattr(settings, "USERS", {**settings.USERS, "erin": ("pw", "")})
    monkeypatch.setattr(settings, "USER_SETTINGS", {**settings.USER_SETTINGS, "bob": {"disabled": "yes"}})
    alice.goto("/tasks?view=open&group=none")
    name = card(alice, "Bob's").locator(".task-assignee")
    expect(name).to_have_text("@bob")
    expect(name).to_have_class(re.compile(r"\btask-assignee-former\b"))
    search = filter_field(alice)
    search.fill("@none")
    expect(alice.locator(".task-item")).to_have_count(1)
    expect(alice.locator(".task-item .task-title")).to_have_text(["Bob's"])
    search.fill("@bob")                       # and is still found by the name
    expect(alice.locator(".task-item")).to_have_count(1)
    search.fill("")
    # The modal keeps the name through an edit, struck through.
    modal = open_edit(alice, "Bob's")
    chip = modal.locator(".task-field-assignee .tag-chip")
    expect(chip).to_have_class(re.compile(r"\btag-chip-former\b"))
    modal.locator("#task-edit-title").fill("Bob's old one")
    modal.get_by_role("button", name="Save").click()
    wait_for_assignee(alice, "Bob's old one", "bob")
    # Handed on, and the undo of a save that took it out of the view puts bob back.
    filter_field(alice).fill("@bob")
    expect(alice.locator(".task-item")).to_have_count(1)
    alice.keyboard.press("Escape")            # the completion's list lies over the card
    modal = open_edit(alice, "Bob's old one")
    modal.locator(".task-field-assignee .tag-chip-x").click()
    modal.locator("#task-edit-assignee").fill("alice")
    modal.get_by_role("button", name="Save").click()
    wait_for_assignee(alice, "Bob's old one", "alice")
    alice.get_by_role("button", name="Undo").click()
    wait_for_assignee(alice, "Bob's old one", "bob")
    assert [e["event"] for e in task(alice, "Bob's old one")["history"]] == ["created"]


@pytest.mark.task_dialog
def test_the_undo_of_a_save_that_shared_a_task_leaves_it_hers(alice):
    """The task stays shared, so who the List field gave it to stays too: else
    it would be no one's, and gone from her My tasks."""
    make_list(alice, "own", private=True)
    new(alice, "Shed", list="private/own")
    alice.goto("/tasks?list=private/own&view=open&group=none")
    modal = open_edit(alice, "Shed")
    modal.locator("#task-edit-title").fill("Barn")
    modal.locator("#task-edit-list").select_option("team")
    expect(modal.locator(".task-field-assignee .tag-chip")).to_have_text(re.compile("@alice"))
    modal.get_by_role("button", name="Save").click()
    say_yes(alice)
    wait_for_assignee(alice, "Barn", "alice")
    alice.get_by_role("button", name="Undo").click()
    wait_for_assignee(alice, "Shed", "alice")
    left = task(alice, "Shed")
    assert left["list"] == "team" and [e["event"] for e in left["history"]] == ["created", "shared", "assigned", "listed"]


def test_one_page_shows_each_user_their_own_tasks(alice, wiki):
    """[[tasks: assignee=me]]: a locked @me chip; a new task there is yours:
    in your Inbox, where it needs no name and no shared list."""
    new(alice, "Alice's", assignee="alice")
    new(alice, "Bob's", assignee="bob")
    new(alice, "No one's")
    wiki.write("main/mine", "# Mine\n\n[[tasks: assignee=me view=open group=none]]\n")
    alice.goto("/page/main/mine")
    expect(alice.locator(".task-item .task-title")).to_have_text(["Alice's"])
    chip = alice.locator(".tasks-filter .tag-chip")
    expect(chip.locator(".tag-chip-label")).to_have_text(["@me"])
    expect(chip.locator(".tag-chip-x")).to_have_count(0)            # set by the page
    alice.locator("#task-add-btn").click()
    modal = alice.locator("#task-edit-modal")
    expect(modal.locator(".task-field-assignee .tag-chip-label")).to_have_text(["@alice"])
    modal.locator("#task-edit-title").fill("Another of mine")
    expect(modal.locator("#task-edit-target")).to_have_text(say.adds_to(say.ONLY_YOU))   # no question
    modal.get_by_role("button", name="Save").click()
    expect(alice.locator(".task-item")).to_have_count(2)
    made = task(alice, "Another of mine")
    assert made["private"] is True and "assignee" not in made and "list" not in made
    # Bob, on the same page.
    sign_in(alice, "bob")
    alice.goto("/page/main/mine")
    expect(alice.locator(".task-item .task-title")).to_have_text(["Bob's"])
    # ?assignee= on /tasks gives an ordinary chip.
    alice.goto("/tasks?view=open&group=none&assignee=none")
    expect(alice.locator(".task-item .task-title")).to_have_text(["No one's"])
    expect(alice.locator(".tasks-filter .tag-chip .tag-chip-x")).to_have_count(1)


def test_the_settings_dialog_sets_whose_tasks_a_list_shows(alice, wiki):
    new(alice, "Bob's", assignee="bob", tags=["work"])
    new(alice, "Alice's", assignee="alice", tags=["work"])
    wiki.write("main/work", "# Work\n\n[[tasks: tag=work view=open group=none]]\n")
    alice.goto("/page/main/work")
    expect(alice.locator(".task-item")).to_have_count(2)
    more_menu(alice)
    alice.get_by_role("menuitem", name="List settings…").click()
    dialog = alice.locator("#task-settings-modal")
    expect(dialog.locator("[name=tag]")).to_be_visible()   # shown: the list has that filter
    dialog.locator(".task-add-field", has_text="Filter by person").click()
    dialog.locator("[name=assignee]").fill("@Bob")
    with alice.expect_navigation():
        dialog.get_by_role("button", name="Save").click()
    assert wiki.read("main/work") == "# Work\n\n[[tasks: tag=work view=open group=none assignee=bob]]\n"
    expect(alice.locator(".task-item .task-title")).to_have_text(["Bob's"])
    # It opens with what the page says, More open since it is set.
    more_menu(alice)
    alice.get_by_role("menuitem", name="List settings…").click()
    expect(dialog.locator("[name=assignee]")).to_have_value("bob")


def test_whoever_sees_a_list_exports_it(alice, wiki):
    # Export tasks is no list setting: a member who doesn't manage the list
    # has it, Import…, and List settings… for what is their own of it;
    # a viewer has Export alone.
    new(alice, "Ship it")
    sign_in(alice, "bob")
    alice.goto("/tasks?list=team")
    more_menu(alice)
    expect(alice.locator("#page-menu [role=menuitem]:visible")).to_have_text(["List settings…", "New list…", "Export tasks", "Import tasks…"])
    alice.keyboard.press("Escape")
    sign_in(alice, "carol")
    alice.goto("/tasks?list=team")
    expect(card(alice, "Ship it")).to_be_visible()
    more_menu(alice)
    expect(alice.locator("#page-menu [role=menuitem]:visible")).to_have_text(["Export tasks"])
    with alice.expect_download() as download:
        alice.locator("#page-menu").get_by_role("menuitem", name="Export tasks").click()
    assert download.value.suggested_filename.startswith("zone-tasks-team-")
    assert [t["title"] for t in json.loads(open(download.value.path()).read())["tasks"]] == ["Ship it"]
    # On a page, the embed's ⋯ the same.
    wiki.write("main/team-page", "# Team\n\n[[tasks: list=team]]\n")
    alice.goto("/page/main/team-page")
    more_menu(alice)
    expect(alice.get_by_role("menuitem")).to_have_text(["Export tasks"])


def test_several_selected_tasks_are_assigned_at_once(alice):
    """Assign… on a selection (the bar's button, the a key): to a user or
    to no one, with one undo."""
    for title in ("Three", "Two", "One"):
        new(alice, title)
    new(alice, "Bob's already", assignee="bob")
    alice.goto("/tasks?view=open&group=none")
    card(alice, "Three").locator(".task-title").click()
    card(alice, "Bob's already").locator(".task-title").click(modifiers=["Shift"])
    expect(alice.locator(".task-item.task-selected")).to_have_count(4)
    alice.locator("#task-selbar [data-sel=assign]").click()
    dlg = alice.locator(".bulk-assign-modal")
    expect(dlg.locator(".modal-label")).to_have_text("Assign 4 tasks")
    expect(dlg.locator(".bulk-list-note")).to_have_count(0)      # shared tasks: nothing to say of a list
    expect(dlg.locator(".bulk-list-row")).to_have_text(["@alice", re.compile(r"@bob\s*1 of 4"), re.compile(r"No one\s*3 of 4")])
    dlg.locator(".bulk-list-row", has_text="@bob").click()
    expect(alice.get_by_text("3 tasks assigned to bob")).to_be_visible()
    for title in ("One", "Two", "Three"):
        wait_for_assignee(alice, title, "bob")
        expect(card(alice, title).locator(".task-assignee")).to_have_text("@bob")
    alice.get_by_role("button", name="Undo").click()
    for title in ("One", "Two", "Three"):
        wait_for_assignee(alice, title, None)
    assert [e["event"] for e in task(alice, "One")["history"]] == ["created"]      # no trace
    wait_for_assignee(alice, "Bob's already", "bob")
    # The a key, and to no one.
    card(alice, "Bob's already").locator(".task-title").click()
    alice.keyboard.press("a")
    expect(dlg.locator(".bulk-list-row[aria-current=true]")).to_have_text(re.compile("@bob"))
    dlg.locator(".bulk-list-row", has_text="No one").click()
    expect(alice.get_by_text("1 task assigned to no one")).to_be_visible()
    wait_for_assignee(alice, "Bob's already", None)


def test_my_tasks_holds_what_is_mine(alice, wiki):
    """My tasks, where the Tasks link goes: her own tasks (her Inbox, her
    private lists unless one is left out) and the shared ones assigned to
    her, wherever they are; a pin decides nothing. A task given to someone
    else leaves it; its settings are her own."""
    make_list(alice, "side")
    make_list(alice, "own", private=True)
    make_list(alice, "someday", private=True)
    alice.request.post("/tasks/pin-list", form={"list": "team", "pin": "1"}, max_redirects=0)   # no visit to the list
    assert alice.request.post("/api/tasks/settings", data={"list": "private/someday", "set": {"home": "off"}}).ok
    today = date.today().isoformat()
    new(alice, "Alice's", assignee="alice", due_date=today)
    new(alice, "Bob's", assignee="bob", due_date=today)
    new(alice, "Nobody's", due_date=today)                   # in a pinned list, but no one's: the list's
    new(alice, "Hers elsewhere", assignee="alice", list="side", due_date=today)
    new(alice, "Nobody's elsewhere", list="side")
    new(alice, "Loose", list=None, due_date=today)           # her Inbox
    new(alice, "Own one", list="private/own", due_date=today)
    new(alice, "Some day", list="private/someday", due_date=today)   # left out
    alice.goto("/page/main/index")
    link = alice.locator(".sidebar .lists-rail-item[data-place=mine]")
    expect(link.locator(".module-due")).to_have_text("4")    # what My tasks shows
    link.click()
    alice.wait_for_url("**/tasks?list=mine")
    expect(alice.locator("h1")).to_have_text("My tasks")
    line = alice.locator(".tasks-mine-line")
    expect(line).to_have_text("Your own tasks and what is assigned to you, but the lists left out of it (Private / someday). Given to others: 1")
    expect(line.locator("a").first).to_have_attribute("href", "/tasks?list=private/someday")
    alice.goto("/tasks?list=mine&view=open&group=none")
    titles = alice.locator(".task-item .task-title")
    expect(titles).to_have_count(4)
    assert sorted(titles.all_text_contents()) == ["Alice's", "Hers elsewhere", "Loose", "Own one"]
    expect(alice.locator(".tasks-filter .tag-chip")).to_have_count(0)        # no filter: the view is the rule
    expect(card(alice, "Hers elsewhere").locator(".task-tag-list")).to_have_text("side")
    expect(card(alice, "Loose").locator(".task-tag-list")).to_have_count(0)
    expect(card(alice, "Loose").locator(".task-private")).to_be_visible()
    # The list itself shows everyone's.
    alice.goto("/tasks?list=team&view=open&group=none")
    expect(alice.locator(".task-item")).to_have_count(3)
    # Given to bob, a task leaves My tasks and its count; undone, it is back.
    alice.goto("/tasks?list=mine&view=open&group=none")
    card(alice, "Alice's").locator(".task-title").click()
    alice.keyboard.press("a")
    alice.locator(".bulk-assign-modal .bulk-list-row", has_text="@bob").click()
    expect(card(alice, "Alice's")).to_have_count(0)
    wait_for_assignee(alice, "Alice's", "bob")
    expect(titles).to_have_count(3)
    expect(link.locator(".module-due")).to_have_text("3")
    alice.get_by_role("button", name="Undo").click()
    expect(card(alice, "Alice's")).to_be_visible()
    wait_for_assignee(alice, "Alice's", "alice")
    # Taken from the list's backlog, a task is in My tasks.
    alice.goto("/tasks?list=team&view=open&group=none")
    card(alice, "Nobody's").locator(".task-title").click()
    alice.keyboard.press("a")
    alice.locator(".bulk-assign-modal .bulk-list-row", has_text="@alice").click()
    wait_for_assignee(alice, "Nobody's", "alice")
    alice.goto("/tasks?list=mine&view=open&group=none")
    expect(card(alice, "Nobody's")).to_be_visible()
    expect(titles).to_have_count(5)
    # Its settings: her own, and what a new task gets is not among them.
    alice.goto("/tasks?list=mine")
    more_menu(alice)
    alice.get_by_role("menuitem", name="List settings…").click()
    dialog = alice.locator("#task-settings-modal")
    expect(dialog.locator(".task-settings-where")).to_have_text("For My tasks: yours alone.")
    expect(dialog.locator(".task-settings-pin")).to_be_hidden()
    expect(dialog.locator(".task-add-field:visible")).to_have_count(0)     # tab names and limit are the tabs' now
    dialog.locator("[name=view]").select_option("open")
    with alice.expect_navigation():
        dialog.get_by_role("button", name="Save").click()
    assert '"mine": {"view": "open"}' in (wiki.root / layout.lists_file(layout.own("alice"))).read_text()
    expect(alice.locator(".task-item .task-title")).to_have_count(5)        # it opens on Open now


def test_a_task_someone_gave_you_is_marked_new(alice, wiki):
    # bob gives alice a task: its card says "new" until she does something
    # with it. What she took herself isn't new.
    alice.request.post("/login", form={"username": "bob", "password": "pw"})
    new(alice, "From bob", assignee="alice")
    alice.request.post("/login", form={"username": "alice", "password": "pw"})
    new(alice, "Her own", assignee="alice")
    alice.goto("/tasks?view=open&group=none")
    mark = card(alice, "From bob").locator(".task-new")
    expect(mark).to_have_text("new")
    expect(mark).to_have_attribute("title", re.compile(r"^bob gave you this task on "))
    expect(card(alice, "Her own").locator(".task-new")).to_have_count(0)
    # bob sets its date afterwards: news too, but the card still says "new" (headline).
    # (It was given earlier, in its file: a date in the minute it was given
    # is part of giving it, and the API takes no made-up history.)
    path = wiki.root / layout.tasks_file(layout.MAIN, "team")
    path.write_text(path.read_text().replace(f'"{task(alice, "From bob")["history"][0]["at"]}"', '"2026-01-05T09:00"'))
    alice.request.post("/login", form={"username": "bob", "password": "pw"})
    alice.request.put(f"/api/tasks/{task(alice, 'From bob')['id']}", data={"due_date": "2029-12-01"})
    alice.request.post("/login", form={"username": "alice", "password": "pw"})
    alice.reload()
    expect(card(alice, "From bob").locator(".task-new")).to_have_text("new")
    # A date she sets is hers: the mark goes.
    alice.request.put(f"/api/tasks/{task(alice, 'From bob')['id']}", data={"due_date": "2030-01-01"})
    alice.reload()
    expect(card(alice, "From bob")).to_be_visible()
    expect(card(alice, "From bob").locator(".task-new")).to_have_count(0)


def test_notifications_turn_the_mails_on(page, wiki, monkeypatch):
    # Settings, Notifications has a box for each kind of mail, none ticked:
    # mail is for who asks for it. My tasks' settings have none of it.
    monkeypatch.setattr(settings, "USERS", {name: ("pw", "") for name in ("alice", "bob")})
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"email": "alice@example.org"}})
    monkeypatch.setattr(settings, "ENV", {"ZONE_SMTP_HOST": "127.0.0.1", "ZONE_SMTP_PORT": "9", "ZONE_SMTP_TLS": "none",
                                          "ZONE_MAIL_FROM": "wiki@example.org"})
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    make_list(page, "team", pin=True)
    page.goto("/tasks?list=mine")
    more_menu(page)
    page.get_by_role("menuitem", name="List settings…").click()
    dialog = page.locator("#task-settings-modal")
    expect(dialog).to_be_visible()
    expect(dialog).not_to_contain_text("Mail me")
    page.goto("/notifications")
    expect(page.locator(".settings-tabs [aria-current=page]")).to_have_text("Notifications")
    expect(page.locator(".email-state")).to_have_text("alice@example.org is confirmed.")
    form = page.locator(".notify-form")
    expect(form.locator("legend")).to_have_text(["Mentions", "Tasks", "Each morning"])
    expect(form.locator(".notify-check")).to_have_text(
        ["someone mentions me (@name), on a page or in a task", "a task is given to me",
         "someone comments on a task I have, gave or follow",
         "the day starts: what is new on my tasks, which pages mention me, which pages I watch changed, and what is due today"])
    boxes = form.locator("[name=mail]")
    for i in range(4):
        expect(boxes.nth(i)).not_to_be_checked()
    form.get_by_label("a task is given to me").check()
    form.get_by_label("someone comments on a task").check()
    form.get_by_label("the day starts").check()             # the morning's mail
    watch = wiki.root / ".zone/watch/alice.json"
    wait_until(page, lambda: watch.exists() and json.loads(watch.read_text())["mail"] == ["assigned", "comments", "digest"])
    page.reload()
    expect(form.get_by_label("a task is given to me")).to_be_checked()
    expect(form.get_by_label("the day starts")).to_be_checked()
    expect(form.get_by_label("someone mentions me")).not_to_be_checked()
    for i in range(4):
        boxes.nth(i).uncheck()
    wait_until(page, lambda: not watch.exists())
    # bob has no address: the boxes are there and say that nothing goes out
    # yet, and above them he sets one: it waits for the link Zonewiki mails
    # (no server here: it says so).
    page.request.post("/login", form={"username": "bob", "password": "pw"})
    page.goto("/")
    page.locator(".top-user").click()
    page.get_by_role("menuitem", name="Settings").click()
    page.locator(".settings-tabs").get_by_role("link", name="Notifications").click()
    expect(page).to_have_url(re.compile(r"/notifications$"))
    expect(page.locator(".email-state")).to_have_text("You have no mail address here.")
    expect(form).to_contain_text("Nothing is sent until you have a confirmed mail address.")
    page.get_by_label("Mail address", exact=True).fill("bob@example.org")
    page.get_by_label("Your password").fill("pw")
    page.get_by_role("button", name="Save and send the link").click()
    expect(page.locator(".email-pending")).to_contain_text("bob@example.org isn't confirmed yet")
    expect(page.get_by_role("button", name="Send the link again")).to_be_visible()
    assert "email-pending = bob@example.org" in (wiki.root / ".zone/config").read_text()


@pytest.mark.task_dialog
def test_opening_a_task_given_to_you_takes_the_new_away(alice):
    # bob gives alice two tasks. Opening one (its dialog, or its details)
    # takes its "new" away, on the card and on the Tasks link, and its
    # History says that she saw it.
    alice.request.post("/login", form={"username": "bob", "password": "pw"})
    new(alice, "With notes", assignee="alice", description="Read **this**")
    new(alice, "Plain", assignee="alice")
    alice.request.post("/login", form={"username": "alice", "password": "pw"})
    alice.goto("/tasks?list=mine&view=open&group=none")
    badge = alice.locator(".top-updates-count")
    expect(badge).to_have_text("2")
    # Its details opened: seen.
    card(alice, "With notes").locator(".task-has-notes").click()
    expect(card(alice, "With notes").locator(".task-desc strong")).to_be_visible()
    expect(card(alice, "With notes").locator(".task-new")).to_have_count(0)
    expect(card(alice, "Plain").locator(".task-new")).to_have_count(1)
    expect(badge).to_have_text("1")
    # Its dialog opened: seen, and the History says so.
    modal = open_edit(alice, "Plain")
    expect(card(alice, "Plain").locator(".task-new")).to_have_count(0)
    expect(badge).to_be_hidden()
    modal.locator("#task-edit-history summary").click()
    expect(modal.locator("#task-edit-history")).to_contain_text("Seen")
    alice.keyboard.press("Escape")
    events = [(e["event"], e.get("by")) for e in task(alice, "Plain")["history"]]
    assert events == [("created", "bob"), ("seen", "alice")]
    # bob, who gave them, opens one: nothing is logged for him.
    alice.request.post("/login", form={"username": "bob", "password": "pw"})
    alice.goto("/tasks?list=team&view=open&group=none")
    open_edit(alice, "Plain")
    alice.wait_for_timeout(300)
    assert [e["event"] for e in task(alice, "Plain")["history"]] == ["created", "seen"]


def section(page, key):
    return page.locator(f".board-day-divider[data-drop-bucket='{key}']")


def cut(page):
    """The choices of the Open tab's control that show, by their names."""
    return page.locator(".tasks-cut button:visible").all_inner_texts()


def test_by_person_shows_who_has_what_and_a_drop_assigns(alice):
    """The Open tab By person (docs/spec/tasks.md, Views): a section per
    assignee, Unassigned and your own first, and a card dropped on a
    section is that user's, with an undo."""
    new(alice, "Bob's", assignee="bob")
    new(alice, "Mine", assignee="alice")
    new(alice, "No one's")
    alice.goto("/tasks?list=team&view=open&group=none")
    assert cut(alice) == ["Flat", "Plan", "By person"]
    alice.locator(".tasks-cut [data-group=person]").click()
    expect(alice.locator(".board-day-label")).to_have_text(["Unassigned", "You", "@bob"])
    expect(section(alice, "p:bob").locator(".board-day-count")).to_have_text("1")
    card(alice, "No one's").drag_to(section(alice, "p:bob"))
    wait_for_assignee(alice, "No one's", "bob")
    expect(section(alice, "p:bob").locator(".board-day-count")).to_have_text("2")
    expect(alice.get_by_text("1 task assigned to bob")).to_be_visible()
    alice.keyboard.press("Control+z")
    wait_for_assignee(alice, "No one's", None)
    # On Unassigned a task is let go; on your own it is taken.
    card(alice, "Bob's").drag_to(section(alice, "p:"))
    wait_for_assignee(alice, "Bob's", None)
    card(alice, "Bob's").drag_to(section(alice, "p:alice"))
    wait_for_assignee(alice, "Bob's", "alice")
    # d goes through the choices; a reload stays By person.
    alice.reload()
    expect(alice.locator(".tasks-cut [data-group=person]")).to_have_attribute("aria-pressed", "true")
    card(alice, "Mine").locator(".task-title").click()
    alice.keyboard.press("d")
    expect(alice.locator(".tasks-cut [data-group=none]")).to_have_attribute("aria-pressed", "true")


@pytest.mark.task_dialog
def test_the_enter_that_ends_a_composition_names_no_one(alice):
    new(alice, "Call Sam")
    alice.goto("/tasks?view=open&group=none")
    modal = open_edit(alice, "Call Sam")
    field, chips = modal.locator("#task-edit-assignee"), modal.locator(".task-field-assignee .tag-chip-label")
    field.fill("bob")
    alice.keyboard.press("Escape")       # the list of names closed
    expect(modal.locator(".wikilink-ac-item")).to_have_count(0)
    composed_key(field, "Enter")
    expect(field).to_have_value("bob")
    expect(chips).to_have_count(0)
    alice.keyboard.press("Enter")
    expect(chips).to_have_text(["@bob"])


def share_screen(page):
    """Sharing mode on, the page loaded again in it."""
    page.context.add_cookies([{"name": "zone-sharing", "value": "1", "url": page.url}])
    page.reload()
    expect(page.locator("html.sharing")).to_have_count(1)


@pytest.mark.task_dialog
def test_a_task_changed_in_sharing_mode_stays_in_my_tasks(alice):
    """A shared task of hers stays hers."""
    new(alice, "Mine", assignee="alice")
    alice.goto("/tasks?list=mine&view=open&group=none")
    share_screen(alice)
    modal = open_edit(alice, "Mine")
    modal.locator("#task-edit-title").fill("Still mine")
    modal.get_by_role("button", name="Save").click()
    expect(modal).to_be_hidden()
    wait_for_assignee(alice, "Still mine", "alice")
    expect(card(alice, "Still mine")).to_be_visible()


def test_by_person_is_offered_in_sharing_mode(alice):
    """As with sharing off: its sections head the screen with users' names,
    which are no content."""
    new(alice, "Bob's", assignee="bob")
    alice.goto("/tasks?list=team&view=open&group=none")
    assert cut(alice) == ["Flat", "Plan", "By person"]
    share_screen(alice)
    expect(card(alice, "Bob's")).to_be_visible()
    assert cut(alice) == ["Flat", "Plan", "By person"]
    alice.locator(".tasks-cut [data-group=person]").click()
    expect(alice.locator(".board-day-label", has_text="@bob")).to_have_count(1)


def test_assign_is_not_offered_beside_only_a_viewer(alice, monkeypatch):
    """Assign… and the a key go with the dialog's Assignee field: in a team,
    with someone else to give a task to. Beside only a viewer there is no
    one, so neither the card's menu, a selection's, the a key nor the
    editor's list dialog offers it; Follow still shows (a team)."""
    monkeypatch.setattr(settings, "USERS", {name: ("pw", "") for name in ("alice", "carol")})
    new(alice, "One")
    new(alice, "Two")
    alice.goto("/tasks?list=team&view=open&group=none")
    expect(alice.locator("#task-edit-assignee-field")).to_have_count(0)
    card(alice, "One").locator(".task-title").click(button="right")
    menu = alice.locator(".task-menu")
    expect(menu.get_by_role("menuitem", name="Follow")).to_be_visible()
    expect(menu.get_by_role("menuitem", name="Assign…")).to_have_count(0)
    alice.keyboard.press("Escape")
    card(alice, "One").locator(".task-title").click()
    card(alice, "Two").locator(".task-title").click(modifiers=["Shift"])
    expect(alice.locator(".task-item.task-selected")).to_have_count(2)
    alice.keyboard.press("a")
    alice.wait_for_timeout(300)
    expect(alice.locator(".bulk-assign-modal")).to_have_count(0)
    card(alice, "Two").locator(".task-title").click(button="right")
    expect(menu.get_by_role("menuitem", name="Move to list…")).to_be_visible()
    expect(menu.get_by_role("menuitem", name="Assign…")).to_have_count(0)
    alice.goto("/edit/main/fmt")
    expect(alice.locator("#task-settings-modal-editor")).to_have_count(1)
    expect(alice.locator("#task-settings-modal-editor [data-more=assignee]")).to_have_count(0)


def test_by_list_in_my_tasks_and_a_drop_moves(alice):
    """By list, where a view holds several lists: a section per list, the
    Inbox first; a drop moves the task, a private one into a shared list
    only after asking, and a shared one never into the Inbox."""
    new(alice, "Shared", assignee="alice")
    new(alice, "Private", list=None)
    alice.goto("/tasks?list=mine&view=open&group=none")
    assert cut(alice) == ["Flat", "Plan", "By list"]      # My tasks are all yours: not By person
    alice.locator(".tasks-cut [data-group=list]").click()
    expect(alice.locator(".board-day-label")).to_have_text(["Inbox", "team"])
    card(alice, "Shared").drag_to(section(alice, "l:"))
    expect(section(alice, "l:team").locator(".board-day-count")).to_have_text("1")   # a shared task stays shared
    card(alice, "Private").drag_to(section(alice, "l:team"))
    modal = alice.locator("#task-share-modal")
    expect(modal).to_contain_text(say.gains(say.quoted("Private"), "everyone and admins", say.MAIN, say.sees("alice")))
    modal.locator("#task-share-cancel").click()
    assert task(alice, "Private").get("list") is None
    card(alice, "Private").drag_to(section(alice, "l:team"))
    modal.locator("#task-share-confirm").click()
    wait_until(alice, lambda: task(alice, "Private").get("list") == "team")
    expect(section(alice, "l:team").locator(".board-day-count")).to_have_text("2")


@pytest.mark.task_dialog
def test_by_list_names_a_list_renamed_since_the_page_was_drawn(alice, bob):
    """By list with a list the page doesn't know (bob renamed it while
    alice's page was open, docs/spec/tasks.md, Views): its tasks are under
    its new name, not in her private Inbox; the List field names it too, and
    a Save that doesn't touch the field doesn't move the task."""
    make_list(bob, "errands")
    new(bob, "Buy stamps", list="errands", assignee="alice")
    alice.goto("/tasks?list=mine&view=open&group=none")
    alice.locator(".tasks-cut [data-group=list]").click()
    expect(alice.locator(".board-day-label")).to_have_text(["Inbox", "errands"])
    resp = bob.request.post("/tasks/rename-list", form={"list": "errands", "new_name": "chores"}, max_redirects=0)
    assert resp.status == 302, resp.text()
    alice.evaluate("document.dispatchEvent(new CustomEvent('zone:tasks-changed'))")   # what chrome.js tells every minute
    expect(alice.locator(".board-day-label")).to_have_text(["Inbox", "chores"])
    expect(section(alice, "l:").locator(".board-day-count")).to_have_text("0")
    modal = open_edit(alice, "Buy stamps")
    lists = modal.locator("#task-edit-list")
    expect(lists).to_have_value("chores")
    expect(lists.locator("option:checked")).to_have_text("chores")
    sent = []
    alice.on("request", lambda r: sent.append(r.post_data_json) if r.method == "PUT" and "/api/tasks/" in r.url else None)
    modal.locator("#task-edit-title").fill("Buy stamps, ten")
    modal.get_by_role("button", name="Save").click()
    wait_until(alice, lambda: [t["list"] for t in alice.request.get("/api/tasks").json() if t["title"] == "Buy stamps, ten"] == ["chores"])
    assert sent and all("list" not in body for body in sent), sent


def test_a_drop_from_a_list_renamed_since_the_page_was_drawn_is_undone_into_it(alice, bob):
    """A card dragged out of a list the page doesn't know (bob renamed it)
    onto a known list goes back into its list with Undo, not the Inbox."""
    make_list(bob, "errands")
    new(bob, "Buy stamps", list="errands", assignee="alice")
    new(alice, "Plan the week", assignee="alice")
    alice.goto("/tasks?list=mine&view=open&group=none")
    alice.locator(".tasks-cut [data-group=list]").click()
    expect(alice.locator(".board-day-label")).to_have_text(["Inbox", "errands", "team"])
    resp = bob.request.post("/tasks/rename-list", form={"list": "errands", "new_name": "chores"}, max_redirects=0)
    assert resp.status == 302, resp.text()
    alice.evaluate("document.dispatchEvent(new CustomEvent('zone:tasks-changed'))")
    expect(alice.locator(".board-day-label")).to_have_text(["Inbox", "team", "chores"])
    card(alice, "Buy stamps").drag_to(section(alice, "l:team"))
    wait_until(alice, lambda: task(alice, "Buy stamps")["list"] == "team")
    expect(alice.get_by_text("1 task moved to list “team”")).to_be_visible()
    alice.keyboard.press("Control+z")
    wait_until(alice, lambda: task(alice, "Buy stamps")["list"] == "chores")


def test_one_person_has_list_and_plan(page, wiki):
    """In your own Inbox every task is yours and it is one list: the control
    is what the Plan switch was, Flat and Plan (no By person, no By list)."""
    page.request.post("/api/tasks", data={"title": "One"})
    page.goto("/tasks?list=inbox&view=open&group=none")
    expect(card(page, "One")).to_be_visible()
    assert cut(page) == ["Flat", "Plan"]
    expect(page.locator(".tasks-cut [data-group=none]")).to_have_attribute("aria-pressed", "true")
    page.locator(".tasks-cut [data-group=day]").click()
    expect(page.locator(".board-day-divider[data-drop-bucket='unplanned']")).to_be_visible()


def test_a_task_given_to_you_is_in_updates_and_stays_there_when_read(alice, bob):
    """Updates (docs/spec/tasks.md, News on your tasks) holds what someone
    gave you and you haven't opened, whatever its dates: a view of its own,
    with no tabs. Opened, the task is read and its card stays, dimmed, until
    the page is left; it is in My tasks all along, as it is hers to do."""
    assert bob.request.post("/api/tasks", data={"title": "From bob", "list": "team", "assignee": "alice"}).ok
    new(alice, "Own, today", assignee="alice", start_date=date.today().isoformat())
    alice.goto("/tasks?updates=1")                  # where Updates was: it is a page of its own now
    expect(alice).to_have_url(re.compile(r"/updates$"))
    expect(alice.locator(".page-header h1")).to_have_text("Updates")
    expect(alice.locator(".top-updates")).to_have_attribute("aria-current", "page")
    expect(alice.locator(".updates-tasks h2")).to_have_text("Tasks 1")       # the heading says how many are unread
    expect(alice.locator(".tasks-places")).to_have_count(0)        # no switcher: it is not a view of Tasks
    for gone in ("#tasks-tabs", "#task-add-btn", "#task-closed-link", "#task-cut"):
        expect(alice.locator(gone)).to_be_hidden()
    expect(alice.locator(".task-item .task-title")).to_have_text(["From bob"])     # her own task is no news
    expect(alice.locator(".task-item.task-update[draggable]")).to_have_count(0)    # nothing is ranked there
    expect(card(alice, "From bob").locator(".task-news-what")).to_have_text("bob gave it to you")
    pill = alice.locator(".top-updates-count")
    expect(pill).to_have_text("1")
    # Opened: read, and still there.
    open_edit(alice, "From bob")
    alice.keyboard.press("Escape")
    expect(pill).to_be_hidden()
    expect(alice.locator(".task-item.task-update.task-read .task-title")).to_have_text(["From bob"])
    expect(card(alice, "From bob").locator(".task-news.task-news-read .task-news-what")).to_have_text("bob gave it to you")
    expect(card(alice, "From bob").locator(".task-read-btn")).to_have_text("Mark unread")
    expect(alice.locator(".updates-tasks h2")).to_have_text("Tasks")
    # Left and come back to: nothing is new, which the page says in a line, with no empty section.
    alice.reload()
    expect(alice.locator("#updates-clear")).to_have_text("You're all caught up.")
    expect(alice.locator(".updates-section:visible")).to_have_count(0)
    # It is hers to do: in My tasks, and without a date on Open.
    alice.goto("/tasks?list=mine&view=open&group=none")
    expect(card(alice, "From bob")).to_be_visible()
    expect(alice.locator(".updates-heading")).to_have_count(0)
    # The Tasks links keep going to the view before Updates.
    alice.goto("/tasks?list=team")
    alice.goto("/updates")
    alice.goto("/page/main/index")
    expect(alice.locator(".sidebar .module-link[data-module=tasks]")).to_have_attribute("href", "/tasks?list=team")


def test_each_source_opens_on_its_opens_on(alice):
    """No kind of source picks its tab: each opens where its Opens on says,
    else on its leftmost tab, Open. My tasks opens on Today because a new
    user's is given Today and that Opens on; a list's setting moves it."""
    make_list(alice, "diary", private=True)
    alice.goto("/tasks?list=mine")
    expect(alice.locator("#tasks-tabs [aria-selected='true']")).to_have_text(["Today"])
    for url in ("/tasks?list=team", "/tasks?list=private/diary", "/tasks?list=inbox", "/tasks"):
        alice.goto(url)
        expect(alice.locator("#tasks-tabs [aria-selected='true']")).to_have_text(["Open"])
    today_tabs(alice, "team")
    alice.goto("/tasks?list=team")
    expect(alice.locator("#tasks-tabs [aria-selected='true']")).to_have_text(["Today"])


def test_what_you_gave_to_others_is_one_click_from_my_tasks(alice):
    """My tasks links to the open tasks you made that someone else has
    (docs/spec/tasks.md, Lists → My tasks): not yours to do, so not in it."""
    new(alice, "For bob", assignee="bob")
    new(alice, "Mine", assignee="alice")
    new(alice, "No one's")
    assert task(alice, "For bob")["created_by"] == "alice"
    alice.goto("/tasks?list=mine&view=open&group=none")
    expect(card(alice, "For bob")).to_have_count(0)
    link = alice.locator(".tasks-given")
    expect(link).to_have_text("Given to others: 1")
    link.click()
    expect(alice.locator(".task-item .task-title")).to_have_text(["For bob"])
    expect(alice.locator(".board-day-label")).to_have_text(["Unassigned", "You", "@bob"])
    expect(alice.locator(".tasks-cut [data-group=person]")).to_have_attribute("aria-pressed", "true")


@pytest.mark.task_dialog
def test_a_comment_is_its_authors(alice, bob):
    """Only its author edits or deletes a comment; its space's owners delete
    any (alice, an admin, owns the main space: admins:owns)."""
    t = new(alice, "Talk", assignee="bob")
    url = f"/api/tasks/{t['id']}/comments"
    cid = bob.request.post(url, data={"text": "bob's word"}).json()["comments"][0]["id"]
    mine = alice.request.post(url, data={"text": "alice's word"}).json()["comments"][1]["id"]
    # bob can't touch alice's; alice (an owner of the main space) may delete bob's, not edit it.
    assert bob.request.put(f"{url}/{mine}", data={"text": "changed"}).status == 403
    assert bob.request.delete(f"{url}/{mine}").status == 403
    assert alice.request.put(f"{url}/{cid}", data={"text": "changed"}).status == 403
    assert [c["text"] for c in task(alice, "Talk")["comments"]] == ["bob's word", "alice's word"]
    # In the dialog: bob's comment has no ✎ for alice, but × (she owns the main space); her own has both.
    alice.goto("/tasks?list=team")
    modal = open_edit(alice, "Talk")
    theirs = modal.locator(f"[data-comment='{cid}']")
    expect(theirs.locator("[data-comment-action=edit]")).to_have_count(0)
    expect(theirs.locator("[data-comment-action=delete]")).to_have_count(1)
    expect(modal.locator(f"[data-comment='{mine}'] [data-comment-action=edit]")).to_have_count(1)
    # bob's own: he edits and deletes it, and the delete's undo puts it back.
    assert bob.request.put(f"{url}/{cid}", data={"text": "bob's second word"}).ok
    undo = bob.request.delete(f"{url}/{cid}").json()["undo"]
    assert bob.request.put(f"/api/tasks/{t['id']}", data={"undo": undo}).ok
    assert [c["text"] for c in task(alice, "Talk")["comments"]] == ["bob's second word", "alice's word"]


def members(wiki, space, line):
    """The space's members file says line (a look at it is at most once a second)."""
    path = wiki.root / layout.member_list(space)
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(line)
    path.chmod(0o600)
    time.sleep(1.1)


def offers_to_read_only(page, title):
    """The card of title offers it to read: no tick, a menu with Open… and
    Copy link alone, whose dialog changes, saves and comments on nothing;
    Space and a leave nothing changed (the task is still open)."""
    c = card(page, title)
    expect(c.locator(".task-checkbox input")).to_be_disabled()
    c.locator(".task-title").click(button="right")
    expect(page.get_by_role("menu").get_by_role("menuitem")).to_have_text(["Open…", "Copy link"])
    page.get_by_role("menuitem", name="Open…").click()
    modal = page.locator("#task-edit-modal")
    expect(modal).to_be_visible()
    expect(modal.locator("#task-edit-title")).not_to_be_editable()
    for hidden in ("button[type=submit]", ".task-comment-open", ".task-follow-btn", ".task-edit-wontdo"):
        expect(modal.locator(hidden)).to_be_hidden()
    modal.locator("#task-edit-cancel").filter(has_text="Close").click()
    expect(modal).to_be_hidden()
    c.locator(".task-title").click()
    page.keyboard.press(" ")
    page.keyboard.press("a")
    expect(page.locator("dialog[open]")).to_have_count(0)
    page.wait_for_timeout(300)
    assert not task(page, title).get("closed_at")   # still among the open ones


@pytest.mark.task_dialog
def test_a_reader_of_a_space_is_offered_its_tasks_to_read(alice, bob, wiki):
    """bob reads the space garden alone: its list, a page that shows it and
    All tasks offer him its task to read, nothing to change (no New, no
    tick, no menu but Open… and Copy link, a dialog with nothing to save,
    no keys); his own Inbox task beside it in All tasks is his as ever.
    The list's backlog pill doesn't offer to take one; he still follows
    the list, in its settings."""
    members(wiki, "garden", "members = alice:owns, bob:reads\n")
    assert alice.request.post("/tasks/new-list", form={"name": "seeds", "for": "group:garden"}).ok
    sow = new(alice, "Sow", list="garden/seeds")
    alice.request.post(f"/api/tasks/{sow['id']}/comments", data={"text": "soon"})
    wiki.write("main/beds", "# Beds\n\n[[tasks: list=garden/seeds]]\n")
    new(bob, "Own", list=None)
    bob.goto("/tasks?list=garden/seeds&view=open")
    expect(card(bob, "Sow")).to_be_visible()
    expect(bob.locator("#task-add-btn")).to_be_hidden()
    bob.keyboard.press("n")
    expect(bob.locator("#task-edit-modal")).to_be_hidden()
    expect(bob.locator(".tasks-unassigned")).to_have_attribute("title", "The tasks of this list that no one has")
    expect(open_list_settings(bob).locator("h3")).to_have_text(["Only for you"])
    expect(bob.locator("#list-follow")).to_be_visible()
    bob.keyboard.press("Escape")
    offers_to_read_only(bob, "Sow")
    bob.goto("/page/main/beds")
    expect(card(bob, "Sow")).to_be_visible()
    expect(bob.locator("#task-add-btn")).to_be_hidden()
    expect(card(bob, "Sow").locator(".task-checkbox input")).to_be_disabled()
    bob.goto("/tasks?view=open&group=none")
    expect(bob.locator("#task-add-btn")).to_be_visible()
    expect(card(bob, "Own").locator(".task-checkbox input")).to_be_enabled()
    offers_to_read_only(bob, "Sow")
    card(bob, "Own").locator(".task-title").click()
    bob.keyboard.press("Control+a")
    expect(bob.locator(".tasks-selbar [data-sel=done]")).to_be_disabled()
    card(bob, "Sow").locator(".task-title").click()
    card(bob, "Own").locator(".task-checkbox input").check()
    wait_until(bob, lambda: all(t["title"] != "Own" for t in bob.request.get("/api/tasks").json()))   # closed


@pytest.mark.parametrize("crew", [False, True])
@pytest.mark.task_dialog
def test_a_reader_of_the_main_space_reads_and_a_writer_through_a_group_writes(alice, bob, wiki, monkeypatch, crew):
    """Under everyone:reads bob reads the main space's list team alone and
    is offered its task to read; in the group crew, which writes there, he
    has New, the tick and the whole menu."""
    monkeypatch.setattr(settings, "USER_SETTINGS", {**settings.USER_SETTINGS, "bob": {"groups": "crew"} if crew else {}})
    new(alice, "Shared")
    members(wiki, "main", "members = everyone:reads, alice:owns, @crew:writes\n")
    bob.goto("/tasks?list=team&view=open")
    expect(card(bob, "Shared")).to_be_visible()
    if not crew:
        expect(bob.locator("#task-add-btn")).to_be_hidden()
        offers_to_read_only(bob, "Shared")
        return
    expect(bob.locator("#task-add-btn")).to_be_visible()
    expect(card(bob, "Shared").locator(".task-checkbox input")).to_be_enabled()
    card(bob, "Shared").locator(".task-title").click(button="right")
    for name in ("Edit…", "Assign…", "Follow", "Won't do"):
        expect(bob.get_by_role("menuitem", name=name)).to_be_visible()


@pytest.mark.task_dialog
def test_a_spaces_owners_delete_its_tasks_and_comments(alice, bob, wiki):
    """In the space garden bob owns and alice, the admin, only writes: bob
    has Delete for good… on a closed task alice made and × on her comment;
    alice has neither on his, and no ✎."""
    members(wiki, "garden", "members = bob:owns, alice:writes\n")
    assert alice.request.post("/tasks/new-list", form={"name": "seeds", "for": "group:garden"}).ok
    for who, title in ((alice, "Hers"), (bob, "His")):
        t = new(who, title, list="garden/seeds")
        who.request.post(f"/api/tasks/{t['id']}/comments", data={"text": f"{title} word"})
        who.request.put(f"/api/tasks/{t['id']}", data={"wont_do": True})
    for who, theirs in ((bob, "Hers"), (alice, "His")):
        who.goto("/tasks?view=closed")
        card(who, theirs).locator(".task-title").click(button="right")
        expect(who.get_by_role("menuitem", name="Reopen")).to_be_visible()
        expect(who.get_by_role("menuitem", name="Delete for good…")).to_have_count(1 if who is bob else 0)
        who.keyboard.press("Escape")
        modal = open_edit(who, theirs)
        comment = modal.locator(".task-comments [data-comment]").filter(has_text=f"{theirs} word")
        expect(comment).to_have_count(1)
        expect(comment.locator("[data-comment-action=delete]")).to_have_count(1 if who is bob else 0)
        expect(comment.locator("[data-comment-action]")).to_have_count(1 if who is bob else 0)      # and no ✎


def test_updates_show_what_happened_on_your_tasks(alice, bob, wiki, new_page, monkeypatch):
    """Updates (docs/spec/tasks.md, News on your tasks): a comment on a task
    you gave away, with what happened in words, though it is not yours to
    do; Mark read sees one without opening it, Mark all read all of them,
    and the cards stay; the Tasks link counts them meanwhile."""
    monkeypatch.setattr(settings, "USERS", {**settings.USERS, "erin": ("pw", "")})
    t = new(alice, "For bob", assignee="bob")
    other = new(alice, "Also for bob", assignee="bob")
    assert bob.request.post(f"/api/tasks/{t['id']}/comments", data={"text": "Need the contract first"}).ok
    assert bob.request.put(f"/api/tasks/{other['id']}", data={"completed": True}).ok
    # Not hers to do: My tasks has neither. The bell says there are two, and
    # leads to Updates; the list switcher has no entry for it (no view of Tasks).
    alice.goto("/tasks?list=mine")
    expect(alice.locator(".tasks-app[data-loaded]")).to_be_visible()
    expect(alice.locator(".task-item")).to_have_count(0)
    expect(alice.locator(".top-updates-count")).to_have_text("2")
    expect(alice.locator('.tasks-places a[href="/updates"], .lists-rail a[href="/updates"]')).to_have_count(0)
    alice.locator(".top-updates").click()
    expect(alice).to_have_url(re.compile(r"/updates$"))
    expect(alice.locator(".task-item.task-update")).to_have_count(2)
    expect(card(alice, "For bob").locator(".task-news-what")).to_have_text("bob commented")
    expect(card(alice, "Also for bob").locator(".task-news-what")).to_have_text("bob closed it")   # a closed task too
    # The card says what the comment says, so it is read without opening the
    # task; a card whose news is no comment has no such line, and the small
    # mark other views have isn't there beside the line.
    expect(card(alice, "For bob").locator(".task-news-comment")).to_have_text("Need the contract first")
    expect(card(alice, "Also for bob").locator(".task-news-comment")).to_have_count(0)
    expect(alice.locator(".task-item.task-update .task-new")).to_have_count(0)
    # More since she last looked: all of it on the line, the latest comment under it.
    assert bob.request.post(f"/api/tasks/{t['id']}/comments", data={"text": "Got it, *starting* now"}).ok
    # A browser in another timezone than the wiki's says how long ago it was as well.
    alice.context.new_cdp_session(alice).send("Emulation.setTimezoneOverride", {"timezoneId": "Pacific/Kiritimati"})
    alice.reload()
    expect(card(alice, "For bob").locator(".task-news-what")).to_have_text("bob commented twice")
    expect(card(alice, "For bob").locator(".task-news-comment")).to_have_text("Got it, *starting* now")
    expect(card(alice, "For bob").locator(".task-news-when")).to_have_text(re.compile(r"^(just now|\d+ minutes? ago)$"))
    dot = alice.locator(".top-updates-count")
    expect(dot).to_have_text("2")
    # Mark read on a card: that one is read, and stays.
    card(alice, "For bob").locator(".task-read-btn").click()
    expect(alice.locator(".task-item.task-read .task-title")).to_have_text(["For bob"])
    expect(dot).to_have_text("1")
    assert [e["event"] for e in task(alice, "For bob")["history"]][-1] == "seen"
    # Mark unread on that card takes the look back: news again.
    card(alice, "For bob").locator(".task-read-btn").click()
    expect(alice.locator(".task-item.task-read")).to_have_count(0)
    expect(dot).to_have_text("2")
    assert [e["event"] for e in task(alice, "For bob")["history"]][-1] != "seen"
    card(alice, "For bob").locator(".task-read-btn").click()
    expect(dot).to_have_text("1")
    # Mark all read, beside the heading: the rest, and the button is Undo.
    button = alice.locator("#updates-read-btn")
    button.click()
    expect(alice.locator(".task-item.task-read")).to_have_count(2)
    expect(button).to_have_text("Undo")
    expect(dot).to_be_hidden()
    # Undo puts back what Mark all read read, not what was read before it.
    button.click()
    expect(alice.locator(".task-item.task-read .task-title")).to_have_text(["For bob"])
    expect(button).to_have_text("Mark all read")
    expect(dot).to_have_text("1")
    # A comment, and later news by someone else: the comment's title names
    # who wrote it, not who the latest news is by.
    both = new(alice, "By two", assignee="bob")
    assert bob.request.post(f"/api/tasks/{both['id']}/comments", data={"text": "Nearly there"}).ok
    # (Written earlier: within one minute a comment counts as the later news.)
    path = wiki.root / layout.tasks_file(layout.MAIN, "team")
    path.write_text(path.read_text().replace(f'"{task(alice, "By two")["comments"][0]["at"]}"', '"2026-01-05T09:00"'))
    erin = new_page()
    erin.request.post("/login", form={"username": "erin", "password": "pw"})
    assert erin.request.put(f"/api/tasks/{both['id']}", data={"completed": True}).ok
    alice.reload()
    expect(card(alice, "By two").locator(".task-news-what")).to_have_text("bob commented · erin closed it")
    expect(card(alice, "By two").locator(".task-news-comment")).to_have_attribute("title", "bob's comment")


def test_the_closed_view_shows_a_page_and_asks_for_more(alice):
    """Closed shows the latest closed tasks and says how many more there
    are; Show more and the filter ask the server again."""
    for i in range(53):
        t = new(alice, f"Done {i:02d}", tags=["odd"] if i % 2 else [])
        assert alice.request.put(f"/api/tasks/{t['id']}", data={"completed": True}).ok
    alice.goto("/tasks?list=team&view=closed")
    cards = alice.locator(".task-item")
    expect(cards).to_have_count(50)
    more = alice.locator("#tasks-show-more-btn")
    expect(more).to_have_text("Show more (3 remaining)")
    more.click()
    expect(cards).to_have_count(53)
    expect(more).to_have_count(0)
    # The filter is the server's too: all of what it matches, counted.
    field = filter_field(alice)
    field.fill("#odd")
    field.press("Enter")
    expect(cards).to_have_count(26)
    field.fill("Done 07")
    expect(cards).to_have_count(1)


def test_a_private_task_is_yours_and_assign_gives_it_away_with_a_shared_list(alice):
    """A private task is its user's (docs/spec/users.md, A private task is
    yours): Assign… has their name ticked and no No one, and someone else's
    name asks for a shared list next, which shares the task and gives it to
    them in one write."""
    make_list(alice, "own", private=True)
    new(alice, "My own", list=None)
    new(alice, "Kept", list="private/own")
    alice.goto("/tasks?list=mine&view=open&group=none")
    card(alice, "My own").locator(".task-title").click(button="right")
    alice.get_by_role("menuitem", name="Assign…").click()
    dialog = alice.locator(".bulk-assign-modal")
    expect(dialog.locator(".modal-label")).to_have_text("Assign 1 task")
    expect(dialog.locator(".bulk-list-note")).to_have_text("This task is private, yours alone: for someone else, you choose a shared list next.")
    expect(dialog.locator(".bulk-list-row")).to_have_text([re.compile("@alice"), "@bob"])      # no No one: it is hers
    expect(dialog.locator(".bulk-list-row[aria-current=true]")).to_have_text(re.compile("@alice"))
    # Her own name: it is hers already, and nothing is written.
    dialog.locator(".bulk-list-row", has_text="@alice").click()
    expect(dialog).to_have_count(0)
    assert task(alice, "My own")["private"] is True and [e["event"] for e in task(alice, "My own")["history"]] == ["created"]
    # Bob: which shared list? Only those, and a new one; Cancel leaves it hers.
    card(alice, "My own").locator(".task-title").click()
    alice.keyboard.press("a")
    dialog.locator(".bulk-list-row", has_text="@bob").click()
    lists = alice.locator(".bulk-list-modal:not(.bulk-assign-modal)")
    expect(lists.locator(".modal-label")).to_have_text("Give 1 task to bob: choose a shared list")
    expect(lists.locator(".bulk-give-note")).to_have_text(
        "This task is private, yours alone. Whoever sees the list will see and change it, and it can’t be made private again.")
    expect(lists.locator(".bulk-list-row")).to_have_text([re.compile(r"team\s*shares it with the main space$"), "+New list…"])
    lists.get_by_role("button", name="Cancel").click()
    assert task(alice, "My own")["private"] is True
    alice.keyboard.press("a")
    dialog.locator(".bulk-list-row", has_text="@bob").click()
    lists.locator(".bulk-list-row", has_text="team").click()
    say_yes(alice)
    wait_for_assignee(alice, "My own", "bob")
    given = task(alice, "My own")
    assert given["private"] is False and given["list"] == "team"
    assert [e["event"] for e in given["history"]] == ["created", "shared", "listed", "assigned"]      # to bob at once, never to her
    expect(alice.get_by_text("1 task shared in list “team” and assigned to bob")).to_be_visible()
    expect(alice.get_by_role("button", name="Undo")).to_have_count(0)       # shared is shared
    expect(card(alice, "My own")).to_have_count(0)          # bob's: no longer in her My tasks

    # Several, a shared one of hers among them: one write gives them all, and
    # the undo takes back what can be (who has the shared one).
    new(alice, "Shared, mine", assignee="alice")
    alice.goto("/tasks?list=mine&view=open&group=none")
    card(alice, "Kept").locator(".task-title").click()
    card(alice, "Shared, mine").locator(".task-title").click(modifiers=["ControlOrMeta"])
    alice.locator("#task-selbar [data-sel=assign]").click()
    expect(dialog.locator(".modal-label")).to_have_text("Assign 2 tasks")
    expect(dialog.locator(".bulk-list-note")).to_have_text("One of them is private, yours alone: for someone else, you choose a shared list next.")
    expect(dialog.locator(".bulk-list-row")).to_have_text([re.compile("@alice"), "@bob", re.compile("No one")])
    dialog.locator(".bulk-list-row", has_text="@bob").click()
    expect(lists.locator(".modal-label")).to_have_text("Give 1 task to bob: choose a shared list")
    # A new list for it: shared, not her own.
    lists.locator(".bulk-list-new").click()
    expect(lists.locator(".modal-label")).to_have_text("Give 1 task to bob: a new shared list")
    expect(lists.locator("#new-list-for option[value=private]")).to_have_js_property("disabled", True)
    expect(lists.locator("#new-list-for")).to_have_value("")
    lists.locator("#new-list-name").fill("handover")
    lists.get_by_role("button", name="Create and move").click()
    say_yes(alice)
    wait_for_assignee(alice, "Kept", "bob")
    wait_for_assignee(alice, "Shared, mine", "bob")
    assert task(alice, "Kept")["list"] == "handover" and task(alice, "Kept")["private"] is False
    expect(alice.get_by_text("2 tasks assigned to bob, 1 of them shared in the new list “handover”")).to_be_visible()
    alice.get_by_role("button", name="Undo").click()
    wait_for_assignee(alice, "Shared, mine", "alice")
    assert task(alice, "Kept")["assignee"] == "bob" and task(alice, "Kept")["private"] is False


@pytest.mark.task_dialog
def test_the_dialog_of_a_private_task_names_you_and_another_name_asks_for_a_shared_list(page, wiki, monkeypatch):
    """The Assignee field of a private task holds its user's name, with no ×;
    someone else's asks for a shared list: the List field is marked, the line
    under the fields says why, only the lists that person sees can be chosen
    (not a group's they are none of), and Save waits for one."""
    monkeypatch.setattr(settings, "USERS", {name: ("pw", "") for name in ("alice", "bob", "carol")})
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"role": "admin", "groups": "hiring"}, "carol": {"groups": "hiring"}})
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    make_list(page, "team")
    assert page.request.post("/tasks/new-list", form={"name": "hiring", "for": "group:hiring", "pin": "0"}, max_redirects=0).status == 302
    new(page, "Ask Sam", list=None)
    new(page, "Ask Zed", list=None)
    page.goto("/tasks?list=mine&view=open&group=none")
    modal = open_edit(page, "Ask Sam")
    field, lists, note = modal.locator("#task-edit-assignee"), modal.locator("#task-edit-list"), modal.locator("#task-edit-list-note")
    chips = modal.locator(".task-field-assignee .tag-chip-label")
    warn, marked = re.compile(r"\btask-edit-target-warn\b"), re.compile(r"\btask-prop-warn\b")
    box = modal.locator("[data-field=list]")
    to_choose = "el => [...el.options].filter(o => !o.disabled).map(o => o.textContent)"
    everything = ["🔒 Inbox", "team", say.members_see("hiring / hiring"), "New list…"]
    assert lists.evaluate(to_choose) == everything
    expect(chips).to_have_text(["@alice"])
    expect(modal.locator(".task-field-assignee .tag-chip-x")).to_have_count(0)
    expect(modal.locator(".task-field-assignee .tag-chip")).to_have_attribute(
        "title", "A private task is yours. Name someone else to give it away: it then goes to a shared list")
    expect(field).to_have_attribute("placeholder", "")
    expect(note).to_have_text(say.PRIVATE_TASK)
    # Her own name is what it is; Backspace takes nothing off.
    field.fill("me")
    page.keyboard.press("Enter")
    expect(chips).to_have_text(["@alice"])
    expect(modal.locator(".task-field-assignee .tag-chip-x")).to_have_count(0)
    field.press("Backspace")
    expect(chips).to_have_text(["@alice"])
    expect(note).to_have_text(say.PRIVATE_TASK)
    # Bob: the List field asks, with the lists he sees, and Save waits for one.
    field.fill("bob")
    page.keyboard.press("Enter")
    expect(chips).to_have_text(["@bob"])
    expect(note).to_have_text("A task for bob needs a shared list: choose or make one in List.")
    expect(note).to_have_class(warn)
    expect(note.locator("button")).to_have_count(0)        # the field is where a list is chosen
    expect(box).to_have_class(marked)
    assert lists.evaluate(to_choose) == ["team", "New list…"]      # not her Inbox, not the group's he isn't in
    assert lists.locator("option", has_text="hiring").get_attribute("title") == "bob isn’t in the space hiring, whose list it is"
    expect(lists).to_have_value("")                         # nothing chosen for her
    modal.get_by_role("button", name="Save").click()
    expect(modal).to_be_visible()
    assert lists.evaluate("el => el.validationMessage") == "A task for someone else needs a shared list"
    assert task(page, "Ask Sam")["private"] is True
    # Carol is in the group: its list is hers to be given a task in too.
    field.fill("carol")
    page.keyboard.press("Enter")
    expect(note).to_have_text("A task for carol needs a shared list: choose or make one in List.")
    assert lists.evaluate(to_choose) == ["team", say.members_see("hiring / hiring"), "New list…"]
    # The name taken off: hers again, and nothing to ask.
    modal.locator(".task-field-assignee .tag-chip-x").click()
    expect(chips).to_have_text(["@alice"])
    expect(note).to_have_text(say.PRIVATE_TASK)
    expect(note).not_to_have_class(warn)
    expect(box).not_to_have_class(marked)
    assert lists.evaluate(to_choose) == everything
    # Bob again, and the list: it is shared there and his.
    field.fill("bob")
    page.keyboard.press("Enter")
    lists.select_option("team")
    expect(box).not_to_have_class(marked)
    expect(chips).to_have_text(["@bob"])                    # her name isn't put over his
    expect(note).to_have_text("Who is in the main space will see and change this task. It can’t be made private again.")
    modal.get_by_role("button", name="Save").click()
    say_yes(page)
    wait_for_assignee(page, "Ask Sam", "bob")
    given = task(page, "Ask Sam")
    assert given["private"] is False and given["list"] == "team"
    assert [e["event"] for e in given["history"]] == ["created", "shared", "listed", "assigned"]

    # Into a group's list, the note names the group, not everyone.
    modal = open_edit(page, "Ask Zed")
    lists.select_option("hiring/hiring")
    expect(note).to_have_text("The members of the space hiring will see and change this task. It can’t be made private again.")
    expect(chips).to_have_text(["@alice"])                  # shared by her: hers, a name now, to be taken off
    expect(modal.locator(".task-field-assignee .tag-chip-x")).to_have_count(1)
    page.keyboard.press("Escape")
    # And the move dialog's row says whom it shares it with.
    card(page, "Ask Zed").locator(".task-title").click()
    page.keyboard.press("m")
    rows = page.locator(".bulk-list-modal .bulk-list-row")
    expect(rows.filter(has_text="hiring")).to_have_text(re.compile(r"shares it with the space hiring, assigned to you$"))
    expect(rows.filter(has_text="team")).to_have_text(re.compile(r"shares it with the main space, assigned to you$"))


def test_a_private_task_dropped_on_someone_asks_for_a_shared_list(alice):
    """By person, a private task dropped on someone else's section goes to
    them with a shared list, as Assign… does it; on Unassigned it stays: a
    private task is never no one's."""
    new(alice, "Bob's", assignee="bob")
    new(alice, "My own", list=None)
    alice.goto("/tasks?view=open&group=person")
    expect(alice.locator(".board-day-label")).to_have_text(["Unassigned", "You", "@bob"])
    card(alice, "My own").drag_to(section(alice, "p:"))         # not taken: the section doesn't light up for it
    expect(section(alice, "p:").locator(".board-day-count")).to_have_text("0")
    assert task(alice, "My own")["private"] is True
    card(alice, "My own").drag_to(section(alice, "p:bob"))
    lists = alice.locator(".bulk-list-modal")
    expect(lists.locator(".modal-label")).to_have_text("Give 1 task to bob: choose a shared list")
    lists.locator(".bulk-list-row", has_text="team").click()
    say_yes(alice)
    wait_for_assignee(alice, "My own", "bob")
    assert task(alice, "My own")["list"] == "team" and task(alice, "My own")["private"] is False
    expect(section(alice, "p:bob").locator(".board-day-count")).to_have_text("2")


def test_closed_hides_the_lines_about_open_tasks(alice):
    """A list's "N unassigned" is of its open tasks: it isn't shown while
    Closed is, and is back with the tab."""
    new(alice, "No one's")
    done = new(alice, "Done", assignee="alice")
    alice.request.put(f"/api/tasks/{done['id']}", data={"completed": True})
    alice.goto("/tasks?list=team")
    line = alice.locator(".tasks-list-facts")
    expect(line).to_contain_text("1 unassigned")
    alice.locator("#task-closed-link").click()
    expect(card(alice, "Done")).to_be_visible()
    expect(line).to_be_hidden()
    alice.locator("#task-closed-link").click()
    expect(line).to_be_visible()


def test_the_tasks_link_has_one_number_and_a_dot(alice):
    """The Tasks link shows what is due and, when there is news, a dot: how
    many updates there are is in its tooltip, and My tasks lists them."""
    new(alice, "Due", assignee="alice", due_date=date.today().isoformat())
    alice.request.post("/login", form={"username": "bob", "password": "pw"})
    new(alice, "From bob", assignee="alice")
    alice.request.post("/login", form={"username": "alice", "password": "pw"})
    alice.goto("/page/main/index")
    link = alice.locator(".sidebar .module-link[data-module=tasks]")
    expect(link.locator(".module-due")).to_have_text("1")
    expect(link.locator(".module-focus")).to_be_hidden()
    # The news is not the Tasks link's: the bell beside the search has it, with its number.
    expect(link.locator(".module-new")).to_be_hidden()
    expect(link).to_have_attribute("title", "Tasks: 1 for today · 1 due today")
    expect(alice.locator(".top-updates-count")).to_have_text("1")


def test_the_bell_is_on_every_page_and_follows_what_is_read(alice):
    """Updates are listed on Updates; the sidebar's bell says how many there
    are, on every page, and follows without a reload."""
    alice.request.post("/login", form={"username": "bob", "password": "pw"})
    new(alice, "From bob", assignee="alice")
    alice.request.post("/login", form={"username": "alice", "password": "pw"})
    for where in ("/", "/tasks?list=mine&view=today", "/changes", "/tasks?list=mine&view=open&group=none"):
        alice.goto(where)
        expect(alice.locator(".top-updates-count")).to_have_text("1")
        expect(alice.locator(".top-updates")).to_have_attribute("href", "/updates")
        # The Tasks link, and My tasks' place, say what is due, not the news.
        expect(alice.locator('.sidebar .module-link[data-module="tasks"]')).to_have_attribute("title", "Tasks")
        expect(alice.locator(".module-new:visible")).to_have_count(0)
    # Read where it is, the number goes without a reload.
    card(alice, "From bob").locator(".task-title").click()
    alice.keyboard.press("f")                        # starts today: hers now
    expect(alice.locator(".top-updates-count")).to_be_hidden()
    expect(alice.locator(".top-updates")).to_be_visible()             # the bell stays


def test_today_is_open_with_a_filter_and_groups_as_open_does(alice):
    """The Today tab shows the tasks to do now, drawn as the Open tab draws
    its own: as one list, or in sections by person or by list (not by day:
    they are all today's). Each tab keeps its own choice; a link names it."""
    today_tabs(alice, "team", opens_on="")
    today = date.today().isoformat()
    new(alice, "Mine today", assignee="alice", start_date=today)
    new(alice, "Bob's today", assignee="bob", start_date=today)
    new(alice, "No one's today", start_date=today)
    new(alice, "Bob's later", assignee="bob")
    alice.goto("/tasks?list=team&view=today")
    active = alice.locator("#tasks-tabs .active")
    expect(active).to_have_text(["Today"])
    cut = alice.locator(".tasks-cut")
    expect(cut.locator("button:visible")).to_have_text(["Flat", "By person"])
    expect(cut.locator("[aria-pressed='true']")).to_have_text(["Flat"])
    expect(alice.locator(".task-item")).to_have_count(3)
    cut.get_by_role("button", name="By person").click()
    expect(active).to_have_text(["Today"])
    heads = alice.locator(".board-day-divider .board-day-label")
    expect(heads).to_have_text(["Unassigned", "You", "@bob"])
    expect(alice.locator(".task-item")).to_have_count(3)
    expect(card(alice, "Bob's later")).to_have_count(0)
    # A new task made there starts today, as on Today as one list.
    alice.locator("#task-add-btn").click()
    modal = alice.locator("#task-edit-modal")
    expect(modal).to_be_visible()
    expect(modal.locator("#task-edit-start")).to_have_value(today)
    alice.keyboard.press("Escape")
    # The Open tab keeps its own: the board by day; back on Today, by person still.
    alice.locator('#tasks-tabs [data-view="open"]').click()
    expect(cut.locator("[aria-pressed='true']")).to_have_text(["Plan"])
    expect(card(alice, "Bob's later")).to_be_visible()
    alice.locator('#tasks-tabs [data-tab="0"]').click()
    expect(cut.locator("[aria-pressed='true']")).to_have_text(["By person"])
    expect(heads).to_have_text(["Unassigned", "You", "@bob"])
    # A link says it too.
    alice.goto("/tasks?list=team&view=today&group=person")
    expect(active).to_have_text(["Today"])
    expect(heads).to_have_text(["Unassigned", "You", "@bob"])
    alice.goto("/tasks?list=team&view=today&group=day")            # by day is no choice of Today's
    expect(cut.locator("[aria-pressed='true']")).to_have_text(["Flat"])


# ── A group's lists ──────────────────────────────────────────────────────────

def test_a_groups_list_is_made_and_its_tasks_go_to_its_members(page, wiki, monkeypatch):
    """New list… makes a group's list (For: a group she is in); the heading
    says it, Who sees it… changes it, and Assign…, the Assignee field and the
    title's @name offer the group's members only."""
    monkeypatch.setattr(settings, "USERS", {name: ("pw", "") for name in ("alice", "bob", "carol", "dave")})
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"role": "admin", "groups": "hiring"}, "carol": {"groups": "hiring"}})
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    make_list(page, "team")
    page.goto("/tasks")
    page.locator(".page-menu-btn").click()
    page.locator("#list-new-btn").click()
    dialog = page.locator("#list-new-dialog")
    dialog.locator("input[name=name]").fill("hiring")
    field = dialog.locator("#list-new-for")
    expect(field.locator("option")).to_have_text([say.members_see("The main space"), say.members_see("hiring"), "Only you"])
    field.select_option("group:hiring")
    dialog.locator("#list-new-submit").click()
    page.wait_for_url(re.compile(r"/tasks\?list=hiring/hiring$"))
    lock = page.locator("h1 .list-for")
    expect(lock).to_have_attribute("title", f"{say.group_list('hiring')} (alice, carol)")

    # A task there: the title's @name and the Assignee field know its members.
    page.locator("#task-add-btn").click()
    modal = page.locator("#task-edit-modal")
    # The line under the title says who sees it: not everyone.
    expect(modal.locator("#task-edit-target")).to_have_text(say.adds_to(say.space_sees("hiring"), "hiring / hiring"))
    title = modal.locator("#task-edit-title")
    title.type("Call Zed @")
    expect(modal.locator(".wikilink-ac-item")).to_have_text(["@alice", "@carol"])
    title.fill("Call Zed @bob")                               # not in the group: text
    expect(modal.locator("#task-edit-quick")).to_be_hidden()
    title.fill("Call Zed @carol")
    expect(modal.locator(".task-field-assignee .tag-chip-label")).to_have_text(["@carol"])
    modal.get_by_role("button", name="Save").click()
    wait_for_assignee(page, "Call Zed", "carol")
    # Assign…: its members, and no one.
    card(page, "Call Zed").locator(".task-title").click(button="right")
    page.get_by_role("menuitem", name="Assign…").click()
    rows = page.locator(".bulk-assign-modal .bulk-list-row")
    expect(rows).to_have_text(["@alice", re.compile("@carol"), "No one"])
    rows.first.click()
    wait_for_assignee(page, "Call Zed", "alice")

    # Who sees it: everyone.
    open_list_settings(page).locator("#list-for-btn").click()
    who = page.locator("#list-for-dialog")
    expect(who.locator("#list-for-input")).to_have_value("group:hiring")
    who.locator("#list-for-input").select_option("")
    who.locator("#list-for-submit").click()
    expect(who).to_contain_text(say.gains(None, "everyone and admins", say.MAIN))   # asked first
    who.locator("#list-for-submit").click()
    page.wait_for_url(re.compile(r"/tasks\?list=hiring$"))
    expect(page.locator("h1 .list-for")).to_have_count(0)
    card(page, "Call Zed").locator(".task-title").click(button="right")
    page.get_by_role("menuitem", name="Assign…").click()
    expect(page.locator(".bulk-assign-modal .bulk-list-row")).to_have_text([re.compile("@alice"), "@bob", "@carol", "@dave", "No one"])


def test_many_people_are_found_by_typing(page, wiki, monkeypatch):
    """Past twelve people Assign… has a field: what is typed leaves the names
    that hold it, and Enter takes the first."""
    names = ["alice"] + [f"user{i:02d}" for i in range(14)] + ["zoe"]
    monkeypatch.setattr(settings, "USERS", {name: ("pw", "") for name in names})
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    make_list(page, "team")
    new(page, "Hand me on")
    page.goto("/tasks?list=team&view=open")
    card(page, "Hand me on").locator(".task-title").click(button="right")
    page.get_by_role("menuitem", name="Assign…").click()
    dlg = page.locator(".bulk-assign-modal")
    find = dlg.locator("#bulk-assign-find")
    expect(find).to_be_focused()
    expect(dlg.locator(".bulk-list-row:visible")).to_have_count(17)
    find.fill("zo")
    expect(dlg.locator(".bulk-list-row:visible")).to_have_text(["@zoe", re.compile("No one")])
    find.press("Enter")
    wait_for_assignee(page, "Hand me on", "zoe")


@pytest.mark.task_dialog
def test_a_task_leaving_a_groups_list_says_who_will_see_it(page, wiki, monkeypatch):
    """Out of a group's list into one for everyone: the move dialog's row
    and the edit dialog's line say it, and a drop asks, as sharing a private
    task does."""
    monkeypatch.setattr(settings, "USERS", {name: ("pw", "") for name in ("alice", "bob", "carol")})
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"role": "admin", "groups": "hiring"}, "carol": {"groups": "hiring"}})
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    make_list(page, "team")
    assert page.request.post("/tasks/new-list", form={"name": "hiring", "for": "group:hiring"}).ok
    new(page, "Offer", list="hiring/hiring")
    new(page, "Other", list="hiring/hiring")
    new(page, "Chairs")                                       # in team: By list has its section

    # The move dialog's row says what the move does.
    page.goto("/tasks?list=hiring/hiring&view=open")
    card(page, "Offer").locator(".task-title").click()
    page.keyboard.press("m")
    row = page.locator(".bulk-list-modal .bulk-list-row[data-list=team]")
    expect(row.locator(".bulk-tag-count")).to_have_text("more people will see it")
    page.keyboard.press("Escape")
    # The edit dialog's line too.
    modal = open_edit(page, "Offer")
    note = modal.locator("#task-edit-list-note")
    expect(note).to_be_hidden()
    modal.locator("#task-edit-list").select_option("team")
    expect(note).to_have_text("Who is in the main space will see and change this task. Now only the members of the space hiring do.")
    modal.locator("#task-edit-list").select_option("hiring/hiring")
    expect(note).to_be_hidden()
    page.keyboard.press("Escape")
    # So it does where the space's lists couldn't be read for the page.
    lists = wiki.root / layout.lists_file(layout.space("hiring"))
    kept = lists.read_text()
    lists.write_text("not read")
    page.goto("/tasks?view=open")
    open_edit(page, "Offer")
    expect(modal.locator("#task-edit-list")).to_have_value("hiring/hiring")
    expect(note).to_be_hidden()
    modal.locator("#task-edit-list").select_option("team")
    expect(note).to_have_text("Who is in the main space will see and change this task. Now only the members of the space hiring do.")
    page.keyboard.press("Escape")
    lists.write_text(kept)

    # A drop asks.
    page.goto("/tasks?view=open&group=list")
    card(page, "Other").drag_to(section(page, "l:team"))
    ask = page.locator("#task-share-modal")
    expect(ask).to_contain_text(say.gains(say.quoted("Other"), "everyone and admins", say.MAIN, say.sees("@hiring"), "bob"))
    ask.locator("#task-share-cancel").click()
    assert task(page, "Other")["list"] == "hiring/hiring"
    card(page, "Other").drag_to(section(page, "l:team"))
    ask.locator("#task-share-confirm").click()
    wait_until(page, lambda: task(page, "Other")["list"] == "team")


def test_who_only_reads_a_list_now_no_longer_has_its_tasks(alice, wiki):
    """bob made to only read the space garden: his task there keeps the
    name, struck through, and the card says that he only reads the space."""
    members(wiki, "garden", "members = alice:owns, bob:writes\n")
    assert alice.request.post("/tasks/new-list", form={"name": "seeds", "for": "group:garden"}).ok
    new(alice, "Sow", list="garden/seeds", assignee="bob")
    members(wiki, "garden", "members = alice:owns, bob:reads\n")
    alice.goto("/tasks?list=garden/seeds&view=open&group=none")
    name = card(alice, "Sow").locator(".task-assignee")
    expect(name).to_have_class(re.compile(r"\btask-assignee-former\b"))
    expect(name).to_have_attribute("title", "bob only reads the space garden, whose list it is: the task counts as no one’s")
    # So does his My tasks, which has it once he shows the list's unassigned
    # tasks there: his name on a card there else goes without saying.
    alice.request.post("/login", form={"username": "bob", "password": "pw"})
    assert alice.request.post("/tasks/mine-unassigned", form={"list": "garden/seeds", "show": "1"}).ok
    alice.goto("/tasks?list=mine&view=open&group=none")
    expect(name).to_have_class(re.compile(r"\btask-assignee-former\b"))


@pytest.mark.task_dialog
def test_the_dialog_says_of_a_reader_that_he_only_reads_the_space(alice, wiki):
    """bob made to only read the space garden: the chip of his task, his
    name typed into Assignee and the List field's choice say that he only
    reads it, not that he isn't in it. Of the main space, where the page
    doesn't tell a reader from one not in it, they say that he doesn't
    write there. In the Inbox, no space's list, he is named as anyone."""
    members(wiki, "garden", "members = alice:owns, bob:writes\n")
    assert alice.request.post("/tasks/new-list", form={"name": "seeds", "for": "group:garden"}).ok
    new(alice, "Sow", list="garden/seeds", assignee="bob")
    new(alice, "Rake", assignee="bob")
    new(alice, "Ask", list=None)
    members(wiki, "garden", "members = alice:owns, bob:reads\n")
    members(wiki, "main", "members = alice:owns, bob:reads\n")
    main = "bob doesn’t write in the space Wiki"
    for title, ref, said in (("Sow", "garden/seeds", "bob only reads the space garden"), ("Rake", "team", main)):
        alice.goto(f"/tasks?list={ref}&view=open&group=none")
        modal = open_edit(alice, title)
        expect(modal.locator(".task-field-assignee .tag-chip")).to_have_attribute(
            "title", f"{said}, whose list it is: the task counts as no one’s")
        field = modal.locator("#task-edit-assignee")
        field.fill("bob")
        field.press("Enter")
        assert field.evaluate("el => el.validationMessage").startswith(f"{said}, whose list ")
        alice.keyboard.press("Escape")
    alice.goto("/tasks?list=mine&view=open&group=none")
    modal = open_edit(alice, "Ask")
    modal.locator("#task-edit-assignee").fill("bob")
    options = modal.locator("#task-edit-list option")
    expect(options.filter(has_text="seeds")).to_have_attribute("title", "bob only reads the space garden, whose list it is")
    expect(options.filter(has_text="team")).to_have_attribute("title", f"{main}, whose list it is")
    # The Inbox is no space's list: he is taken there, for a list elsewhere.
    modal.locator("#task-edit-assignee").press("Enter")
    chip = modal.locator(".task-field-assignee .tag-chip:not(.tag-chip-yours)")
    expect(chip).to_have_text(re.compile("^@bob"))
    expect(chip).not_to_have_class(re.compile("tag-chip-former"))
    # So does a new task's title.
    alice.goto("/tasks?view=open")
    alice.keyboard.press("n")
    modal.locator("#task-edit-title").fill("Dig @bob")
    expect(chip.locator(".tag-chip-label")).to_have_text("@bob")


@pytest.mark.task_dialog
def test_who_no_longer_sees_a_list_no_longer_has_its_tasks(page, wiki, monkeypatch):
    """A list moved to a group: the task of someone not in it keeps the name,
    struck through, and counts as no one's (the filter's @none, By person's
    Unassigned), so it is found and handed on."""
    monkeypatch.setattr(settings, "USERS", {name: ("pw", "") for name in ("alice", "bob", "carol")})
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"role": "admin", "groups": "hiring"}, "carol": {"groups": "hiring"}})
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    make_list(page, "team")
    new(page, "Bob's", assignee="bob")
    new(page, "Carol's", assignee="carol")
    asked = page.request.post("/tasks/list-for", form={"list": "team", "for": "group:hiring"}).text()   # the dialog, asking
    yes = html.unescape(re.search(r'name="confirm" value="([^"]+)"', asked).group(1))
    assert page.request.post("/tasks/list-for", form={"list": "team", "for": "group:hiring", "confirm": yes}).ok
    page.goto("/tasks?list=hiring/team&view=open&group=none")
    name = card(page, "Bob's").locator(".task-assignee")
    expect(name).to_have_class(re.compile(r"\btask-assignee-former\b"))
    expect(name).to_have_attribute("title", "Assigned to bob, who doesn’t see this list anymore: it counts as no one’s")
    expect(card(page, "Carol's").locator(".task-assignee")).not_to_have_class(re.compile(r"\btask-assignee-former\b"))
    expect(page.locator(".tasks-unassigned")).to_contain_text("1 unassigned")
    search = filter_field(page)
    search.fill("@none")
    expect(page.locator(".task-item .task-title")).to_have_text(["Bob's"])
    search.fill("@bob")
    expect(page.locator(".task-item .task-title")).to_have_text(["Bob's"])
    search.fill("")
    page.locator(".tasks-cut [data-group=person]").click()
    expect(section(page, "p:").locator("~ .task-item .task-title").first).to_have_text("Bob's")
    # The dialog says why the name is struck, and it is handed on to a member.
    page.locator(".tasks-cut [data-group=none]").click()
    modal = open_edit(page, "Bob's")
    chip = modal.locator(".task-field-assignee .tag-chip")
    expect(chip).to_have_class(re.compile(r"\btag-chip-former\b"))
    expect(chip).to_have_attribute("title", "bob isn’t in the space hiring, whose list it is: the task counts as no one’s")
    page.keyboard.press("Escape")
    # In sharing mode too: the page still has the list's members.
    share_screen(page)
    expect(name).to_have_class(re.compile(r"\btask-assignee-former\b"))
    expect(name).to_have_attribute("title", "Assigned to bob, who doesn’t see this list anymore: it counts as no one’s")
    expect(card(page, "Carol's").locator(".task-assignee")).not_to_have_class(re.compile(r"\btask-assignee-former\b"))
    filter_field(page).fill("@none")
    expect(page.locator(".task-item .task-title")).to_have_text(["Bob's"])
    filter_field(page).fill("")
    chip = open_edit(page, "Bob's").locator(".task-field-assignee .tag-chip")
    expect(chip).to_have_class(re.compile(r"\btag-chip-former\b"))
    expect(chip).to_have_attribute("title", re.compile("^bob isn’t in the space "))
    page.keyboard.press("Escape")
    page.context.clear_cookies(name="zone-sharing")
    page.reload()
    card(page, "Bob's").locator(".task-title").click(button="right")
    page.get_by_role("menuitem", name="Assign…").click()
    page.locator(".bulk-assign-modal .bulk-list-row", has_text="@carol").click()
    wait_for_assignee(page, "Bob's", "carol")
    page.reload()                                             # the list's line is the page's
    expect(page.locator(".tasks-unassigned")).to_have_count(0)


@pytest.mark.task_dialog
def test_follow_a_task_and_its_news_is_under_updates(alice, bob):
    """Follow in a shared task's menu (docs/spec/tasks.md, News on your
    tasks): the task is not yours to do, and what happens on it is in
    Updates; the dialog says who follows
    and unfollows; is:following lists what you follow."""
    t = new(alice, "Bob's work", assignee="bob")
    new(alice, "Nobody follows", assignee="bob")
    alice.goto("/tasks?list=team")
    card(alice, "Bob's work").locator(".task-title").click(button="right")
    alice.get_by_role("menuitem", name="Follow", exact=True).click()
    wait_until(alice, lambda: task(alice, "Bob's work").get("followers") == ["alice"])
    # The menu offers the other way now, and the filter's word finds it.
    card(alice, "Bob's work").locator(".task-title").click(button="right")
    expect(alice.get_by_role("menuitem", name="Unfollow", exact=True)).to_be_visible()
    alice.keyboard.press("Escape")
    filter_field(alice).fill("is:following")
    expect(alice.locator(".task-item .task-title")).to_have_text(["Bob's work"])
    # Not hers to do: My tasks has nothing of it, until bob comments.
    alice.goto("/tasks?list=mine")
    expect(card(alice, "Bob's work")).to_have_count(0)
    assert bob.request.post(f"/api/tasks/{t['id']}/comments", data={"text": "Half done"}).ok
    alice.goto("/tasks?list=mine")
    expect(alice.locator(".tasks-app[data-loaded]")).to_be_visible()
    expect(card(alice, "Bob's work")).to_have_count(0)                  # still not hers to do
    alice.goto("/updates")
    expect(alice.locator(".task-item.task-update .task-title")).to_have_text(["Bob's work"])
    expect(card(alice, "Bob's work").locator(".task-news-what")).to_have_text("bob commented")
    expect(alice.locator(".top-updates-count")).to_have_text("1")
    # Its dialog says who follows, and unfollows: saved at once.
    modal = open_edit(alice, "Bob's work")
    expect(modal.locator("#task-edit-followers")).to_have_text("Followed by you")
    modal.locator("#task-edit-follow-btn").click()
    expect(modal.locator("#task-edit-follow-btn")).to_have_text("Follow")
    expect(modal.locator("#task-edit-followers")).to_have_text("")
    wait_until(alice, lambda: "followers" not in task(alice, "Bob's work"))
    # A private task has no such line, and no Follow in its menu.
    alice.keyboard.press("Escape")
    new(alice, "My own", list=None)
    alice.goto("/tasks?list=inbox")
    card(alice, "My own").locator(".task-title").click(button="right")
    expect(alice.get_by_role("menuitem", name="Edit…")).to_be_visible()
    expect(alice.get_by_role("menuitem", name="Follow", exact=True)).to_have_count(0)
    alice.get_by_role("menuitem", name="Edit…").click()
    expect(alice.locator("#task-edit-follow")).to_be_hidden()


def test_updates_has_the_pages_that_mention_you(alice, bob):
    """bob writes @alice on a page: the bell counts it, Updates lists it
    above the tasks, and the row leads to the page, which reads it. Mark
    all read reads the mentions and the tasks' news together."""
    for slug in ("main/roadmap", "main/minutes"):
        assert bob.request.post(f"/api/save/{slug}", form={"done": "1", "content": f"# {slug.removeprefix("main/").title()}\n\nAsk @alice about it.\n"}).ok
    assert bob.request.post("/api/tasks", data={"title": "From bob", "list": "team", "assignee": "alice"}).ok
    alice.goto("/")
    expect(alice.locator(".top-updates-count")).to_have_text("3")          # two pages and a task
    alice.locator(".top-updates").click()
    expect(alice.locator(".updates-section:visible h2")).to_have_text(["Mentions on pages 2", "Tasks 1"])   # no section without news
    rows = alice.locator(".updates-mention")
    expect(rows.locator(".updates-row-page")).to_have_text(["Minutes", "Roadmap"], use_inner_text=True)   # the latest first
    expect(rows.first.locator(".updates-row-what")).to_have_text("bob mentioned you")
    expect(alice.locator(".task-item.task-update .task-title")).to_have_text(["From bob"])
    # A row leads to the page, at the name: opened, it is read.
    rows.locator(".updates-row-page", has_text="Roadmap").click()
    expect(alice).to_have_url(re.compile(r"/page/main/roadmap"))
    expect(alice.locator(".top-updates-count")).to_have_text("2")
    alice.go_back()
    alice.reload()
    expect(rows.locator(".updates-row-page")).to_have_text(["Minutes"])
    # Mark all read: the mention and the task, both dimmed and still there; the bell is quiet.
    button = alice.locator("#updates-read-btn")
    expect(button).to_be_visible()
    button.click()
    expect(alice.locator(".updates-mention.updates-read")).to_have_count(1)
    expect(alice.locator(".task-item.task-read")).to_have_count(1)
    expect(button).to_have_text("Undo")
    expect(alice.locator(".top-updates-count")).to_be_hidden()
    alice.reload()
    expect(alice.locator(".updates-mention")).to_have_count(0)
    expect(alice.locator("#updates-clear")).to_have_text("You're all caught up.")
    expect(button).to_be_hidden()


def test_updates_few_cards_have_no_header_but_while_they_are_filtered(alice, bob):
    """What narrows the cards is seen: the words of ?search=, the field that
    / opens. The header goes again with the filter."""
    for title in ("Paint", "Fence"):
        t = new(alice, title, assignee="bob")
        assert bob.request.post(f"/api/tasks/{t['id']}/comments", data={"text": "Half done"}).ok
    alice.goto("/updates?search=fence")
    cards, line, header = alice.locator(".task-item.task-update"), alice.locator(".tasks-filter-text"), alice.locator(".tasks-header")
    expect(cards).to_have_count(1)
    expect(line).to_be_visible()
    expect(line).to_have_text("fence")
    alice.locator(".tasks-filter-clear").click()
    expect(cards).to_have_count(2)
    expect(header).to_be_hidden()
    alice.keyboard.press("/")
    expect(alice.locator("#task-filter-search")).to_be_focused()
    alice.keyboard.type("paint")
    expect(cards).to_have_count(1)
    alice.keyboard.press("Escape")
    expect(line).to_have_text("paint")
    alice.locator(".tasks-filter-clear").click()
    expect(header).to_be_hidden()


def test_updates_sheet_is_as_wide_as_other_views(alice):
    """Regression: Updates was a wide view without side columns, so on a
    big screen its sheet ran from one edge of the window to the other."""
    alice.set_viewport_size({"width": 1920, "height": 1000})
    alice.goto("/notes")
    notes = box_of(alice.locator(".sheet"))
    alice.goto("/updates")
    updates = box_of(alice.locator(".sheet"))
    assert abs(updates["width"] - notes["width"]) < 1 and abs(updates["x"] - notes["x"]) < 1


@pytest.mark.parametrize("size", [(1280, 800), (390, 800)])
def test_changed_guides_are_rows_of_updates(alice, bob, monkeypatch, size):
    """A row a space, its guides folded in it, and the wiki's guide: each is
    read, unread and undone whole, and nothing of it leaves a phone's width."""
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"role": "admin"}, "bob": {"role": "admin"}})
    for slug in ("wiki-guide", "minutes/AGENTS", "a-folder-with-a-rather-long-name/for-the-recipes-of-everyone/AGENTS"):
        assert bob.request.post(f"/api/save/main/{slug}", form={"done": "1", "content": "# How we write here\n"}).ok
    alice.set_viewport_size({"width": size[0], "height": size[1]})
    alice.goto("/updates")
    row, bell = alice.locator(".updates-guide-row"), alice.locator(".top-updates-count:visible")
    expect(row).to_have_count(2)
    expect(bell).to_have_text("2")
    expect(alice.locator(".updates-section:visible h2")).to_have_text(["Guides for you and your assistants 2"])
    folders = row.filter(has=alice.locator("details"))
    expect(folders.locator("summary")).to_contain_text("2 guides changed")
    expect(folders.locator("li").first).to_be_hidden()
    folders.locator("summary").click()
    expect(folders.locator("li a[href^='/page/']")).to_have_count(2)
    expect(folders.locator("li").first).to_contain_text("changed by bob")
    assert alice.evaluate("document.documentElement.scrollWidth <= innerWidth")
    # Mark read takes the row's guides, Mark unread gives them back. A
    # second press while the first is under way sends nothing.
    read, asked = folders.locator(".updates-row-read"), []
    def hold_first(route):
        asked.append(route)
        if len(asked) > 1:
            route.fallback()
    alice.route("**/updates/read", hold_first)
    read.dblclick()
    expect(read).to_have_attribute("aria-disabled", "true")
    assert len(asked) == 1
    asked[0].fallback()
    expect(read).to_have_text("Mark unread")
    expect(bell).to_have_text("1")
    read.click()
    expect(read).to_have_text("Mark read")
    expect(bell).to_have_text("2")
    # So do Mark all read and Undo.
    button = alice.locator("#updates-read-btn")
    button.click()
    expect(button).to_have_text("Undo")
    expect(bell).to_have_count(0)
    button.click()
    expect(bell).to_have_text("2")
    expect(alice.locator(".updates-row.updates-read")).to_have_count(0)
    # A third guide, while the page is open: the row stays unfolded.
    read.click()
    expect(bell).to_have_text("1")
    assert bob.request.post("/api/save/main/minutes/old/AGENTS", form={"done": "1", "content": "# Old\n"}).ok
    alice.evaluate("document.dispatchEvent(new CustomEvent('zone:counts', { detail: { updates: 2 } }))")
    expect(folders.locator("summary")).to_contain_text("1 guide changed")
    expect(folders.locator("li")).to_be_visible()


def test_updates_rows_are_read_unread_and_undone(alice, bob, wiki):
    """A row of Updates says enough to decide (the page's title and folder,
    what was written, how much changed), all of it leads to the page, and
    Mark read on it reads that one alone; Mark unread takes it back, and
    Undo after Mark all read puts everything back as it was. News that
    comes while the page is open shows without a reload, and g u leads
    here from anywhere."""
    for slug in ("main/roadmap", "main/minutes/monday"):
        assert alice.request.post(f"/api/save/{slug}", form={"done": "1", "content": "# Old\n"}).ok
    alice.goto("/page/main/roadmap")
    alice.locator(".page-menu-btn").first.click()
    alice.get_by_role("menuitem", name="Watch", exact=True).click()
    alice.wait_for_url("**/page/main/roadmap")
    assert bob.request.post("/api/save/main/roadmap", form={"done": "1", "content": "# The roadmap\n\nQ1.\n"}).ok
    assert bob.request.post("/api/save/main/roadmap", form={"done": "1", "content": "# The roadmap\n\nQ1, Q2.\n"}).ok
    assert bob.request.post("/api/save/main/minutes/monday", form={"done": "1", "content": "# Monday\n\n- Ask @alice about the *budget*.\n"}).ok
    alice.locator("body").press("g")
    alice.locator("body").press("u")
    alice.wait_for_url("**/updates")
    bell = alice.locator(".top-updates-count")
    mention, watched = alice.locator(".updates-mention"), alice.locator(".updates-watch")
    expect(mention.locator(".updates-row-page")).to_have_text("Monday")
    expect(mention.locator(".updates-row-folder")).to_have_text("main/minutes/")
    expect(mention.locator(".updates-row-said")).to_have_text("Ask @alice about the budget.")
    expect(watched.locator(".updates-row-what")).to_have_text("bob changed it · 2 changes")
    expect(alice.locator(".updates-section:visible h2")).to_have_text(["Mentions on pages 1", "Pages you watch 1"])
    expect(alice.locator(".updates-tasks")).to_be_hidden()                # no task has news: no section
    expect(alice.locator("#updates-clear")).to_be_hidden()
    expect(bell).to_have_text("2")
    expect(alice.locator(".updates-page")).not_to_contain_text("What is new for you")   # the page explains nothing
    # The rows are flat, a line between them; Mark read on a row mutes that
    # one, by colour and not by opacity, and it stays; Mark unread takes it back.
    look = """row => [row, ...row.querySelectorAll('.updates-row-page, .updates-row-what, .updates-row-said')].map(e => {
        const s = getComputedStyle(e); return [s.color, s.opacity, s.fontWeight]; })"""
    muted = mention.locator(".updates-row-when").evaluate("e => getComputedStyle(e).color")
    for css, value in (("border-bottom-width", "1px"), ("border-top-width", "0px"), ("border-left-width", "0px"),
                       ("border-radius", "0px"), ("box-shadow", "none"), ("background-color", "rgba(0, 0, 0, 0)")):
        expect(watched).to_have_css(css, value)
    assert all(ink != muted for ink, _, _ in mention.evaluate(look))
    mention.locator(".updates-row-read").click()
    expect(mention).to_have_class(re.compile("updates-read"))
    assert mention.evaluate(look)[1:] == [[muted, "1", "400"]] * 3 and mention.evaluate(look)[0][1] == "1"
    expect(mention.locator(".updates-row-read")).to_have_text("Mark unread")
    expect(alice.locator(".updates-mentions h2")).to_have_text("Mentions on pages")
    expect(bell).to_have_text("1")
    mention.locator(".updates-row-read").click()
    expect(mention).not_to_have_class(re.compile("updates-read"))
    expect(bell).to_have_text("2")
    # Mark all read, then Undo: both are news again, on the server too.
    button = alice.locator("#updates-read-btn")
    button.click()
    expect(alice.locator(".updates-row.updates-read")).to_have_count(2)
    expect(bell).to_be_hidden()
    expect(button).to_have_text("Undo")
    button.click()
    expect(alice.locator(".updates-row.updates-read")).to_have_count(0)
    expect(button).to_have_text("Mark all read")
    expect(bell).to_have_text("2")
    alice.reload()
    expect(alice.locator(".updates-row")).to_have_count(2)
    # News that comes while the page is open: its row is there when the counts are asked again.
    assert bob.request.post("/api/save/main/handbook", form={"done": "1", "content": "# Handbook\n\n@alice, see this.\n"}).ok
    alice.evaluate("import('/public/js/chrome.js').then(m => m.refreshDueBadge())")
    expect(mention.locator(".updates-row-page")).to_have_text(["Handbook", "Monday"])
    expect(alice.locator(".updates-mentions h2")).to_have_text("Mentions on pages 2")
    # What changed is everything since she looked, and looking at it reads the page.
    expect(watched.locator(".updates-row-diff")).to_have_attribute("href", re.compile(r"^/diff/main/roadmap/[0-9a-f]{7}\?since=[0-9a-f]{7}$"))
    watched.locator(".updates-row-diff").click()
    expect(alice.locator(".version-where")).to_contain_text("What the 2 saves after the version of")
    expect(bell).to_have_text("2")
    # Back with the browser's button: the page is as it is now, without the row just read.
    alice.go_back()
    expect(alice.locator(".updates-watch")).to_have_count(0)
    # The whole row leads to the page, not its title alone.
    box = box_of(mention.first)
    alice.mouse.click(box["x"] + box["width"] / 2, box["y"] + 8)
    alice.wait_for_url(re.compile(r"/page/main/handbook"))


def test_a_viewer_reads_the_mentions_of_them(alice, new_page):
    """carol, a viewer, is named on a page: she has the bell and Updates, and
    Mark all read is hers though she writes no task."""
    assert alice.request.post("/api/save/main/handbook", form={"done": "1", "content": "# Handbook\n\n@carol reads this.\n"}).ok
    carol = new_page()
    carol.request.post("/login", form={"username": "carol", "password": "pw"})
    carol.goto("/updates")
    expect(carol.locator(".updates-row-page")).to_have_text(["Handbook"])
    expect(carol.locator(".top-updates-count")).to_have_text("1")
    carol.locator("#updates-read-btn").click()
    expect(carol.locator(".updates-mention.updates-read")).to_have_count(1)
    expect(carol.locator("#updates-read-btn")).to_have_text("Undo")
    expect(carol.locator(".top-updates-count")).to_be_hidden()
    carol.locator("#updates-read-btn").click()                     # and hers to take back
    expect(carol.locator(".updates-mention.updates-read")).to_have_count(0)
    expect(carol.locator(".top-updates-count")).to_have_text("1")


def test_the_editor_completes_a_name_and_the_page_shows_it_as_a_chip(alice, wiki):
    """@ in the editor offers who reads the page, and Enter writes the name;
    saved, the name is a chip on the page, the reader's own marked. Not for
    a mail address's @, nor in code; on a private page nobody is offered.
    In sharing mode the same, a name being no content."""
    wiki.write("main/roadmap", "# Roadmap\n\n")
    alice.goto("/edit/main/roadmap")
    editor = page_editor(alice)
    editor.click()
    alice.keyboard.press("Control+End")
    items = alice.locator(".wikilink-ac-item")
    alice.keyboard.type("Ask @")
    expect(items).to_have_text(["@bob", "@carol"])            # not herself, not dan, who is disabled
    alice.keyboard.type("c")
    expect(items).to_have_text(["@carol"])
    alice.keyboard.press("Enter")
    editor.expect_text("# Roadmap\n\nAsk @carol ")
    expect(items).to_have_count(0)
    alice.keyboard.type("and @bo")
    expect(items).to_have_text(["@bob"])
    alice.keyboard.press("Tab")
    editor.expect_text("# Roadmap\n\nAsk @carol and @bob ")
    alice.keyboard.type("or mail bob@")                      # a mail address: no list
    expect(items).to_have_count(0)
    alice.keyboard.type("example.org, `@b")                  # in code: none
    expect(items).to_have_count(0)
    alice.keyboard.type("` and @alice")                      # her own name isn't offered
    expect(items).to_have_count(0)
    # The live preview has the chips already.
    expect(alice.locator("#editor-preview .mention")).to_have_text(["@carol", "@bob", "@alice"])
    alice.get_by_role("button", name="Done").click()
    alice.wait_for_url("**/page/main/roadmap")
    chips = alice.locator("article .mention")
    expect(chips).to_have_text(["@carol", "@bob", "@alice"])
    expect(alice.locator("article .mention-me")).to_have_text(["@alice"])
    expect(alice.locator("article code")).to_have_text("@b")
    # On her private page nobody would be told: nothing is offered.
    alice.goto(f"/edit/{layout.own('alice', 'diary')}")
    editor.click()
    alice.keyboard.type("Dear @")
    alice.wait_for_timeout(300)
    expect(items).to_have_count(0)
    alice.context.add_cookies([{"name": "zone-sharing", "value": "1", "url": alice.evaluate("location.origin")}])
    alice.goto("/edit/main/roadmap")
    expect(alice.locator("html.sharing")).to_have_count(1)
    editor.click()
    alice.keyboard.press("Control+End")
    alice.keyboard.type("\nAsk @")
    expect(items).to_have_text(["@bob", "@carol"])


def test_a_lists_settings_open_its_dialogs_over_them(alice):
    """Rename… and the others open over the settings, and Cancel comes back to
    them. With a change not saved they are off, and say so: they load the page
    again. Taken back, or saved, they are on."""
    alice.goto("/tasks?list=team")
    dialog = open_list_settings(alice)
    expect(dialog.locator("h3")).to_have_text(["The list", "Only for you"])
    buttons = [dialog.locator(b) for b in ("#list-rename-btn", "#list-delete-btn")]
    for button, over in zip(buttons, ("#list-rename-dialog", "#list-delete-dialog")):
        button.click()
        alice.locator(over).get_by_role("button", name="Cancel").click()
        expect(alice.locator(over)).to_be_hidden()
        expect(dialog).to_be_visible()
    for change, back in ((lambda: dialog.get_by_label("Follow this list").check(), lambda: dialog.get_by_label("Follow this list").uncheck()),
                         (lambda: dialog.locator("[name=group]").select_option("none"), lambda: dialog.locator("[name=group]").select_option("day"))):
        change()
        for button in buttons:
            expect(button).to_be_disabled()
            expect(button).to_have_attribute("title", "Save your changes first")
        back()
        for button in buttons:
            expect(button).to_be_enabled()


def test_a_save_of_a_lists_settings_refused_in_part(alice, wiki):
    """Each part goes to where it is kept, one refused or not. The dialog stays
    and says which wasn't saved; a second Save sends that one alone, and the
    page loads again."""
    alice.goto("/tasks?list=team")
    dialog = open_list_settings(alice)
    sent = []
    alice.on("request", lambda r: sent.append(r.url.rsplit("/", 1)[1]) if r.method == "POST" else None)
    alice.route("**/tasks/follow-list", lambda r: r.fulfill(status=507, content_type="text/plain", body="The wiki is full."), times=1)
    dialog.locator("[name=group]").select_option("none")
    dialog.get_by_label("Follow this list").check()
    dialog.get_by_label("Show its unassigned tasks in My tasks").check()
    dialog.get_by_role("button", name="Save").click()
    expect(dialog.locator(".task-settings-error")).to_have_text("“Follow this list”: The wiki is full. The rest is saved.")
    assert sent == ["settings", "follow-list", "mine-unassigned"]
    expect(dialog.locator("#list-rename-btn")).to_be_disabled()
    with alice.expect_navigation():
        dialog.get_by_role("button", name="Save").click()
    assert sent == ["settings", "follow-list", "mine-unassigned", "follow-list"]
    dialog = open_list_settings(alice)
    expect(dialog.get_by_label("Follow this list")).to_be_checked()
    expect(dialog.get_by_label("Show its unassigned tasks in My tasks")).to_be_checked()
    expect(dialog.locator("[name=group]")).to_have_value("none")
    # The user's own choice alone writes nothing of the list's.
    dialog.get_by_label("Follow this list").uncheck()
    with alice.expect_navigation():
        dialog.get_by_role("button", name="Save").click()
    assert sent[4:] == ["follow-list"]
    # Left with Cancel, the page loads again, to show the part that was saved.
    dialog = open_list_settings(alice)
    alice.route("**/tasks/follow-list", lambda r: r.fulfill(status=507, content_type="text/plain", body="The wiki is full."), times=1)
    dialog.get_by_label("Follow this list").check()
    dialog.get_by_label("Show its unassigned tasks in My tasks").uncheck()
    dialog.get_by_role("button", name="Save").click()
    expect(dialog.locator(".task-settings-error")).to_contain_text("The rest is saved.")
    with alice.expect_navigation():
        dialog.get_by_role("button", name="Cancel").click()
    expect(open_list_settings(alice).get_by_label("Show its unassigned tasks in My tasks")).not_to_be_checked()


def test_a_choice_about_a_list_is_saved_by_its_routes_answer_alone(alice, wiki):
    """Another page's 200 isn't its answer, nor that of the list's settings: the
    dialog stays, and says that it can't tell. One saved and not committed is said so and counts as saved:
    the next Save sends nothing and loads the page."""
    alice.goto("/tasks?list=team")
    dialog = open_list_settings(alice)
    box, save, error = dialog.get_by_label("Show its unassigned tasks in My tasks"), dialog.get_by_role("button", name="Save"), dialog.locator(".task-settings-error")
    group = dialog.locator("[name=group]")
    answers = ((lambda r: r.fulfill(status=200, content_type="text/html", body="<h1>Sign in</h1>"), "Can't tell whether that was saved"),
               (lambda r: r.fulfill(status=302, headers={"Location": "/page/main/index"}), "Can't tell whether that was saved"),
               (lambda r: r.fulfill(status=502, content_type="text/html", body="<h1>Bad gateway</h1>"), "Can't tell whether that was saved"),
               (lambda r: r.abort(), "Can't tell whether that was saved: no answer from Zonewiki"),
               (lambda r: r.fulfill(status=400, content_type="text/plain", body="Bad Request"), None))
    for path, change, back, refused in (
            ("**/api/tasks/settings", lambda: group.select_option("none"), lambda: group.select_option("day"), "The settings couldn’t be saved."),
            ("**/tasks/mine-unassigned", box.check, lambda: None, "It couldn’t be saved.")):
        change()
        for answer, said in answers:
            alice.route(path, answer, times=1)
            save.click()
            expect(error).to_have_text(said or refused)
            expect(dialog.locator("#list-rename-btn")).to_be_disabled()
        back()
    expect(box).to_be_checked()
    lock = wiki.branch_lock(layout.own("alice"))
    save.click()
    expect(error).to_have_text("Saved, but not committed to the history (Zonewiki's log says why).")
    expect(dialog.locator("#list-rename-btn")).to_be_enabled()
    lock.unlink()
    sent = []
    alice.on("request", lambda r: sent.append(r.url) if r.method == "POST" else None)
    with alice.expect_navigation():
        save.click()
    assert not sent
    expect(open_list_settings(alice).get_by_label("Show its unassigned tasks in My tasks")).to_be_checked()


@pytest.mark.task_dialog
def test_follow_list_tells_of_every_task_and_one_can_be_unfollowed(alice):
    # bob follows #team in its settings: a task alice adds is news to him, its
    # card says so; he unfollows that task alone from its own menu.
    sign_in(alice, "bob")
    alice.goto("/tasks?list=team")
    settings_of = open_list_settings(alice)
    settings_of.get_by_label("Follow this list").check()
    with alice.expect_navigation():
        settings_of.get_by_role("button", name="Save").click()
    expect(open_list_settings(alice).get_by_label("Follow this list")).to_be_checked()
    alice.keyboard.press("Escape")
    sign_in(alice, "alice")
    new(alice, "Added by alice")
    sign_in(alice, "bob")
    alice.goto("/tasks?list=team&view=open&group=none")
    mark = card(alice, "Added by alice").locator(".task-update-mark")
    expect(mark).to_have_text("alice added it")
    # One she took herself isn't given to someone else.
    sign_in(alice, "alice")
    new(alice, "Taken by alice")
    assert alice.request.put(f"/api/tasks/{task(alice, 'Taken by alice')['id']}", data={"assignee": "alice"}).ok
    sign_in(alice, "bob")
    alice.goto("/tasks?list=team&view=open&group=none")
    expect(card(alice, "Taken by alice").locator(".task-update-mark")).to_have_text("alice took it")
    # The dialog says he follows it with the list.
    card(alice, "Added by alice").locator(".task-title").click(button="right")
    expect(alice.get_by_role("menuitem", name="Unfollow")).to_be_visible()
    alice.get_by_role("menuitem", name="Unfollow").click()
    expect(mark).to_have_count(0)
    alice.reload()
    expect(card(alice, "Added by alice")).to_be_visible()
    expect(card(alice, "Added by alice").locator(".task-update-mark")).to_have_count(0)
    modal = open_edit(alice, "Added by alice")
    expect(modal.locator("#task-edit-follow-btn")).to_have_text("Follow")
    modal.locator("#task-edit-follow-btn").click()
    expect(modal.locator("#task-edit-followers")).to_have_text("Followed by you (with the list team)")


def test_tell_tells_someone_of_a_page(alice, bob):
    """Tell… in a page's menu: bob picked as a pill, a line to him; the page
    says who was told, and bob's Updates says alice wants him to see it."""
    assert alice.request.post("/api/save/main/roadmap", form={"done": "1", "content": "# Roadmap\n\nQ1.\n"}).ok
    alice.goto("/page/main/roadmap")
    alice.locator(".page-header-actions .page-menu-btn").click()
    alice.get_by_role("menuitem", name="Tell…").click()
    dialog = alice.locator("#page-tell-dialog")
    expect(dialog).to_be_visible()
    # Esc closes the list of names, not the dialog; Enter then, with nobody
    # named, sends the form, which says so.
    box = dialog.locator(".pick-input").first
    box.focus()
    expect(dialog.get_by_role("option").first).to_be_visible()
    box.press("Escape")
    expect(dialog.get_by_role("option")).to_have_count(0)
    expect(dialog).to_be_visible()
    box.press("ArrowDown")
    expect(dialog.get_by_role("option").first).to_be_visible()
    box.press("Enter")
    expect(dialog.locator(".tell-error")).to_be_visible()
    # So does Esc with the line that nobody has the name; the next is the dialog's.
    box.fill("x")
    expect(dialog.locator(".pick-wrong")).to_be_visible()
    box.press("Escape")
    expect(dialog.locator(".pick-wrong")).to_be_hidden()
    expect(dialog).to_be_visible()
    box.press("Escape")
    expect(dialog).to_be_hidden()
    alice.locator(".page-header-actions .page-menu-btn").click()
    alice.get_by_role("menuitem", name="Tell…").click()
    dialog.locator(".pick-input").fill("bo")
    dialog.locator(".pick-input").press("Enter")
    expect(dialog.locator(".pick-pills")).to_contain_text("bob")
    dialog.locator("textarea[name=note]").fill("Have a look")
    dialog.get_by_role("button", name="Tell", exact=True).click()
    expect(alice.locator(".task-undo-toast")).to_have_text(re.compile("Told bob"))
    expect(alice).to_have_url(re.compile(r"/page/main/roadmap$"))
    bob.goto("/updates")
    row = bob.locator(".updates-mention")
    expect(row.locator(".updates-row-what")).to_have_text("alice wants you to see this")
    expect(row.locator(".updates-row-said")).to_have_text("Have a look")
    # The page says why in its own words, and who only as names: a link's
    # words are no toast.
    words = "Your session ended. Sign in again at zone-login.example"
    for query, said in ((f"tell_error={quote(words)}", "Nobody was told."), ("tell_error=none-named", "Nobody was named to tell.")):
        alice.goto(f"/page/main/roadmap?{query}")
        expect(alice.locator(".task-undo-toast")).to_have_text(said)
    for told in (words, "sign-in-again-at-zone-login-example", "bob,zed"):
        alice.goto(f"/page/main/roadmap?told={quote(told)}")
        expect(alice).to_have_url(re.compile(r"/page/main/roadmap$"))
        assert alice.locator(".task-undo-toast").count() == 0, told    # at once: a toast goes by itself


def test_tell_takes_a_name_still_in_the_box(alice):
    """Tell tapped with a name typed and the box not left (a phone's button
    takes no focus): the name is taken and told at once; one that is nobody's
    isn't sent, and the box says why."""
    assert alice.request.post("/api/save/main/roadmap", form={"done": "1", "content": "# Roadmap\n\nQ1.\n"}).ok
    alice.goto("/page/main/roadmap")
    alice.locator(".page-header-actions .page-menu-btn").click()
    alice.get_by_role("menuitem", name="Tell…").click()
    dialog = alice.locator("#page-tell-dialog")
    box = dialog.locator(".pick-input")
    send = "f => f.requestSubmit(f.querySelector('button[type=submit]'))"   # a click here would leave the box first
    box.fill("bo")
    dialog.locator("form").evaluate(send)
    expect(dialog.locator(".pick-wrong")).to_have_text("No user called bo: choose one of the names offered.")
    expect(dialog.locator(".tell-error")).to_be_hidden()
    expect(dialog).to_be_visible()
    # The same when the box was left: the browser stops the form, the line is there.
    dialog.locator("textarea[name=note]").click()
    dialog.get_by_role("button", name="Tell", exact=True).click()
    expect(dialog.locator(".pick-wrong")).to_be_visible()
    expect(dialog).to_be_visible()
    box.fill("bob")
    expect(dialog.locator(".pick-wrong")).to_be_hidden()
    box.focus()
    dialog.locator("form").evaluate(send)
    expect(alice.locator(".task-undo-toast")).to_have_text(re.compile("Told bob"))


@pytest.mark.task_dialog
def test_tell_on_a_task_starts_a_comment_naming_someone(alice):
    """Tell… in a shared task's menu opens its comment field with @ typed:
    the names are offered, and the comment that names bob tells him."""
    new(alice, "Shared work")
    alice.goto("/tasks?view=open&group=none")
    card(alice, "Shared work").locator(".task-title").click(button="right")
    alice.get_by_role("menuitem", name="Tell…").click()
    field = task_comment(alice)
    expect(field.locator).to_be_focused()
    field.expect_text("@")
    items = alice.locator(".wikilink-ac-item")
    expect(items.first).to_be_visible()
    alice.keyboard.type("bo")
    expect(items).to_have_text(["@bob"])
    alice.keyboard.press("Enter")
    alice.keyboard.type("have a look")
    alice.locator("#task-edit-comment-add").click()
    wait_until(alice, lambda: any("@bob have a look" in c["text"] for c in task(alice, "Shared work").get("comments", [])))
    # A private task names nobody: no Tell….
    new(alice, "Mine alone", list=None)
    alice.goto("/tasks?list=mine&view=open&group=none")
    card(alice, "Mine alone").locator(".task-title").click(button="right")
    expect(alice.get_by_role("menuitem", name="Tell…")).to_have_count(0)
