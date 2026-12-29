"""Task references in the browser: the chip's checkbox completes the task in
the tasks (with undo), the editor completes `[[task:` from open tasks, and
"Make task" turns a line or selection into a task and its reference."""

import json
import re
import unicodedata
from datetime import date, timedelta

import pytest
from playwright.sync_api import expect

from conftest import has_icon, make_list, pick_date
from editor_driver import END, MarkdownField, page_editor, press_tool, task_notes
from tests import settings
from tests.conftest import bare, own_tasks_file
from test_usability import wait_until


def _task(page, **fields):
    made = page.request.post("/api/tasks", data=fields).json()
    return {**made, "id": bare(made["id"])}   # as a reference and its chip have it


def _tasks_task(wiki, task_id):
    """The task as stored, open or completed (None if neither). Looked for
    twice: it may move from closed.json to tasks.json between the two reads."""
    for name in ("tasks.json", "closed.json") * 2:
        path = own_tasks_file(wiki.root, name)
        if path.exists():
            for t in json.loads(path.read_text()):
                if t["id"] == task_id:
                    return t
    return None


def test_chip_checkbox_completes_and_undo_reopens(page, wiki):
    t = _task(page, title="Call the plumber")
    wiki.write("main/notes", f"# Notes\n\nToday: [[task:{t['id'][:8]}]]\n")
    page.goto("/page/main/notes")
    chip = page.locator(f'.task-ref[data-task-id="{t["id"]}"]')
    expect(chip).to_contain_text("Call the plumber")
    chip.locator(".task-ref-check").check()
    expect(page.locator(".task-undo-toast")).to_contain_text("Done “Call the plumber”")
    wait_until(page, lambda: (_tasks_task(wiki, t["id"]) or {}).get("closed_at"))
    expect(page.locator(f'.task-ref-done[data-task-id="{t["id"]}"]')).to_be_visible()

    page.locator(".task-undo-toast").get_by_role("button", name="Undo").click()
    wait_until(page, lambda: not _tasks_task(wiki, t["id"])["closed_at"])
    reopened = page.locator(f'.task-ref[data-task-id="{t["id"]}"]')
    expect(reopened).not_to_have_class("task-ref task-ref-done")
    expect(reopened.locator(".task-ref-check")).not_to_be_checked()
    # Undo leaves no trace in the task's history.
    assert [e["event"] for e in _tasks_task(wiki, t["id"])["history"]] == ["created"]


def test_a_chip_ticked_while_signed_out_goes_back_and_says_so(page, wiki):
    t = _task(page, title="Call the plumber")
    wiki.write("main/notes", f"# Notes\n\nToday: [[task:{t['id'][:8]}]]\n")
    page.goto("/page/main/notes")
    page.context.clear_cookies()
    page.locator(".task-ref-check").click()
    expect(page.locator(".task-undo-toast")).to_contain_text("Not saved: you’re no longer signed in")
    expect(page.locator(".task-ref-check")).not_to_be_checked()
    assert not _tasks_task(wiki, t["id"])["closed_at"]


def test_a_chip_of_a_task_closed_as_wont_do_meanwhile_says_so_and_shows_it(page, wiki):
    t = _task(page, title="Call the plumber")
    wiki.write("main/notes", f"# Notes\n\nToday: [[task:{t['id'][:8]}]]\n")
    page.goto("/page/main/notes")
    page.request.put(f"/api/tasks/{t['id']}", data={"wont_do": True})
    page.locator(".task-ref-check").click()
    expect(page.locator(".task-undo-toast")).to_contain_text("The task is already closed as won't do: reopen it first")
    expect(page.locator(".task-ref-wontdo .task-ref-check")).to_be_disabled()


def test_a_chips_undo_while_signed_out_says_so_and_works_later(page, wiki):
    t = _task(page, title="Call the plumber")
    wiki.write("main/notes", f"# Notes\n\nToday: [[task:{t['id'][:8]}]]\n")
    page.goto("/page/main/notes")
    page.locator(".task-ref-check").click()
    toast = page.locator(".task-undo-toast")
    expect(toast).to_contain_text("Done “Call the plumber”")
    signed_in = page.context.cookies()
    page.context.clear_cookies()
    toast.get_by_role("button", name="Undo").click()
    expect(toast).to_contain_text("Not saved: you’re no longer signed in")
    expect(page.locator(".task-ref-check")).to_be_checked()
    page.context.add_cookies(signed_in)
    toast.get_by_role("button", name="Undo").click()          # offered again: no need to find the task
    expect(page.locator(".task-ref-check")).not_to_be_checked()


def test_a_chips_title_is_a_link_in_text_and_text_in_a_checklist_row(page, wiki):
    ref = f"[[task:{_task(page, title='Call the plumber')['id'][:8]}]]"
    wiki.write("main/notes", f"# Notes\n\nToday: {ref}, then [this](https://example.org/).\n\n- {ref}\n")
    page.goto("/page/main/notes")
    ink = "e => getComputedStyle(e).color"
    text = page.locator("p", has=page.locator(".task-ref"))
    link = text.locator("a[href='https://example.org/']").evaluate(ink)
    assert text.evaluate(ink) != link
    assert text.locator(".task-ref-title").evaluate(ink) == link
    assert page.locator(".task-ref-item .task-ref-title").evaluate(ink) == text.evaluate(ink)


def test_keep_task_chip_comes_back_and_undo_restores_its_dates(page, wiki):
    today = date.today().isoformat()
    t = _task(page, title="Milk", keep=True, start_date=today)
    wiki.write("main/notes", f"# Shopping\n\n- [[task:{t['id'][:8]}]]\n")
    page.goto("/page/main/notes")
    page.locator(".task-ref-check").check()
    has_icon(page.locator(".task-ref"), "keep", "Comes back when ticked off")
    has_icon(page.locator(".task-ref"), "done", "Last done")      # today, still open
    expect(page.locator(".task-ref-check")).not_to_be_checked()
    assert _tasks_task(wiki, t["id"])["start_date"] is None
    page.locator(".task-undo-toast").get_by_role("button", name="Undo").click()
    wait_until(page, lambda: _tasks_task(wiki, t["id"])["start_date"] == today)
    assert _tasks_task(wiki, t["id"])["last_done"] is None


def test_ticked_chip_keeps_linking_to_the_tasks_list(page, wiki):
    # A task in a list, on a page that shows another list (of the name of
    # one of its tags). The chip links to the task's list, re-rendered after
    # ticking too.
    for name in ("presentideas", "task"):
        make_list(page, name)
    t = _task(page, title="Lego", keep=True, list="presentideas", tags=["task"])
    wiki.write("main/todo", f"# Todo\n\n[[tasks: list=task]]\n\n[[task:{t['id'][:8]}]]\n")
    page.goto("/page/main/todo")
    link = page.locator(".page-content .task-ref-title")
    expect(link).to_have_attribute("href", re.compile(r"list=presentideas$"))
    page.locator(".page-content .task-ref-check").check()
    has_icon(page.locator(".page-content .task-ref"), "done", "Last done")   # re-rendered
    expect(link).to_have_attribute("href", re.compile(r"list=presentideas$"))


def test_editor_completes_task_references(page, wiki):
    _task(page, title="Book flights")
    t = _task(page, title="Renew passport", due_date="2030-01-02")
    wiki.write("main/notes", "# Notes\n\n")
    page.goto("/edit/main/notes")
    page.keyboard.press("Control+End")
    page.keyboard.type("[[task:pass")
    item = page.locator(".wikilink-ac-item")
    expect(item).to_have_count(1)
    expect(item).to_contain_text("Renew passport")
    expect(item).to_contain_text("due 2030-01-02")
    page.keyboard.press("Enter")
    page_editor(page).expect_text(f"# Notes\n\n[[task:{t['id'][:8]}]]")


def test_format_bar_button_starts_a_task_reference(page, wiki):
    t = _task(page, title="Water plants")
    wiki.write("main/notes", "# Notes\n\n")
    page.goto("/edit/main/notes")
    page.keyboard.press("Control+End")
    page.locator('#format-bar .fmt-btn[data-fmt="taskref"]').click()
    expect(page.locator(".wikilink-ac-item")).to_contain_text("Water plants")
    page.locator(".wikilink-ac-item", has_text="Water plants").click()
    page_editor(page).expect_text(f"# Notes\n\n[[task:{t['id'][:8]}]]")


# ── Make task (from the editor) ──────────────────────────────────────────────

def _open_tasks(wiki):
    path = own_tasks_file(wiki.root)
    return json.loads(path.read_text()) if path.exists() else []


def _edit_with_cursor(page, wiki, text, at, end=None):
    wiki.write("main/notes", "# Notes\n\n" + text)
    page.goto("/edit/main/notes")
    off = len("# Notes\n\n")
    page_editor(page).select(off + at, None if end is None else off + end)
    page.locator(".tasks-app[data-ready]").wait_for(state="attached")   # the hidden tasks has started


def _make_task_at(page, wiki, text, anchor=None):
    """The editor on notes holding text, the caret after anchor, then Make
    task, on either surface. Without an anchor: text selected, from its
    start in the page's middle (markdown), or all of it (visual, which
    selects by blocks: the page's heading stays as it is)."""
    wiki.write("main/notes", "# Notes\n\n" + text)
    page.goto("/edit/main/notes")
    editor = page_editor(page)
    if anchor:
        editor.caret_after(anchor)
    elif isinstance(editor, MarkdownField):
        editor.select(len("# Notes\n\n"), END)
    else:
        editor.select_all()
    page.locator(".tasks-app[data-ready]").wait_for(state="attached")   # the hidden tasks has started
    press_tool(page, "Make a task from the line or selection")


def _save_modal(page):
    page.locator("#task-edit-modal").get_by_role("button", name="Save").click()


@pytest.mark.both_surfaces
def test_make_task_from_the_current_line_opens_the_tasks_modal(page, wiki):
    _make_task_at(page, wiki, "Action items:\n- [ ] Call Bob tomorrow #work\nend", "Call")
    modal = page.locator("#task-edit-modal")
    expect(modal).to_be_visible()
    expect(page.locator("#task-edit-title")).to_have_value("Call Bob tomorrow #work")
    expect(page.locator("#task-edit-title")).to_be_focused()
    task_notes(page).expect_text("From [[/main/notes]]")
    # The modal's quick-add preview reads the shorthand, as in the tasks.
    expect(page.locator("#task-edit-quick")).to_be_visible()
    page.keyboard.press("Enter")                     # Enter saves, as in the tasks
    expect(modal).to_be_hidden()
    expect(page.locator(".task-undo-toast")).to_contain_text("Task “Call Bob” created")
    [t] = _open_tasks(wiki)
    assert t["title"] == "Call Bob" and t["tags"] == ["work"]
    assert t["start_date"] == (date.today() + timedelta(days=1)).isoformat()
    assert t["description"] == "From [[/main/notes]]"
    page_editor(page).expect_text(
        f"# Notes\n\nAction items:\n- [[task:{t['id'][:8]}]]\nend")


def test_make_task_refused_comes_back_and_still_writes_the_ref(page, wiki):
    """The editor's Make task refused: the dialog comes back with the title,
    and its next Save makes the task and puts its reference in the line."""
    _edit_with_cursor(page, wiki, "Action items:\n- [ ] Call Bob\nend", 20)
    page.route("**/api/tasks", lambda route: route.fulfill(status=400, json={"error": "No room left"})
               if route.request.method == "POST" else route.fallback())
    page.locator('.fmt-btn[data-fmt="maketask"]').click()
    modal = page.locator("#task-edit-modal")
    expect(modal).to_be_visible()
    page.locator("#task-edit-title").fill("Call Bob back")
    _save_modal(page)
    expect(page.get_by_text("No room left")).to_be_visible()
    expect(modal).to_be_visible()
    expect(page.locator("#task-edit-title")).to_have_value("Call Bob back")
    page.unroute("**/api/tasks")
    _save_modal(page)
    expect(modal).to_be_hidden()
    wait_until(page, lambda: len(_open_tasks(wiki)) == 1)
    [t] = _open_tasks(wiki)
    assert t["title"] == "Call Bob back"
    page_editor(page).expect_text(
        f"# Notes\n\nAction items:\n- [[task:{t['id'][:8]}]]\nend")


def test_make_task_made_but_unanswered_still_writes_the_ref_once(page, wiki):
    """Make task's create made by the server but its answer lost: Save
    again takes that task, and the line gets its reference; one task."""
    _edit_with_cursor(page, wiki, "Action items:\n- [ ] Call Bob\nend", 20)
    sent = []

    def handle(route):
        if route.request.method != "POST" or sent:
            return route.fallback()
        sent.append(1)
        route.fetch()
        route.abort()
    page.route("**/api/tasks", handle)
    page.locator('.fmt-btn[data-fmt="maketask"]').click()
    modal = page.locator("#task-edit-modal")
    expect(modal).to_be_visible()
    _save_modal(page)
    expect(page.get_by_text("Not saved: no answer from Zonewiki")).to_be_visible()
    _save_modal(page)
    expect(modal).to_be_hidden()
    [t] = _open_tasks(wiki)
    page_editor(page).expect_text(
        f"# Notes\n\nAction items:\n- [[task:{t['id'][:8]}]]\nend")


@pytest.mark.both_surfaces
def test_make_tasks_from_selected_lines_shares_the_modal_fields(page, wiki):
    existing = _task(page, title="Already a task")
    text = (f"## Action items\n- [ ] First thing\n\n1. Second thing tomorrow #home\n"
            f"- [[task:{existing['id'][:8]}]]\nPlain line")
    _make_task_at(page, wiki, text)
    batch = page.locator("#task-edit-batch")
    expect(batch).to_be_visible()
    expect(page.locator("#task-edit-title")).to_be_hidden()
    expect(page.locator("#task-edit-batch-label")).to_have_text("3 tasks")
    expect(page.locator("#task-edit-batch-list li")).to_have_count(3)
    expect(page.locator("#task-edit-batch-list li").nth(1)).to_contain_text("Second thing")
    expect(page.locator("#task-edit-batch-list li").nth(1)).to_contain_text("#home")
    expect(page.locator("#task-edit-tags")).to_be_focused()
    page.keyboard.type("work,")                   # one tag for all of them
    _save_modal(page)
    expect(page.locator(".task-undo-toast")).to_contain_text("3 tasks created")
    by_title = {t["title"]: t for t in _open_tasks(wiki)}
    assert set(by_title) == {"Already a task", "First thing", "Second thing", "Plain line"}
    assert by_title["First thing"]["tags"] == ["work"]
    assert by_title["Plain line"]["tags"] == ["work"]
    assert sorted(by_title["Second thing"]["tags"]) == ["home", "work"]
    assert by_title["Second thing"]["start_date"] == (date.today() + timedelta(days=1)).isoformat()
    assert by_title["First thing"]["start_date"] is None
    assert all(by_title[t]["description"] == "From [[/main/notes]]" for t in ("First thing", "Plain line"))
    ref = lambda title: f"[[task:{by_title[title]['id'][:8]}]]"
    page_editor(page).expect_text(
        f"# Notes\n\n## Action items\n- {ref('First thing')}\n\n1. {ref('Second thing')}\n"
        f"- [[task:{existing['id'][:8]}]]\n{ref('Plain line')}")


def test_a_lines_own_shorthand_wins_over_the_modals_fields(page, wiki, monkeypatch):
    # Several tasks at once: a line's date, importance and name are its own
    # task's; the other tasks have what the fields say.
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "token"), "bob": ("pw", "t2")})
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    make_list(page, "team")
    text = "Paint the fence @bob due:+3 !low\nBuy paint"
    _edit_with_cursor(page, wiki, text, 0, len(text))
    page.locator('.fmt-btn[data-fmt="maketask"]').click()
    modal = page.locator("#task-edit-modal")
    expect(modal.locator("#task-edit-batch-list li").first).to_contain_text("low importance")
    expect(modal.locator("#task-edit-batch-list li").nth(1)).to_have_text("Buy paint")
    modal.locator("#task-edit-list").select_option("team")
    modal.locator("#task-edit-importance").select_option("high")
    modal.locator("#task-edit-assignee").fill("me")
    page.keyboard.press("Enter")
    day = lambda n: (date.today() + timedelta(days=n)).isoformat()
    modal.locator("[data-date-trigger='task-edit-due']").click()
    pick_date(page.locator(".tasks-datepicker"), day(5))
    _save_modal(page)
    expect(page.locator(".task-undo-toast")).to_contain_text("2 tasks created")
    made = {t["title"]: (t["due_date"], t.get("importance"), t.get("assignee"), t.get("list"))
            for t in page.request.get("/api/tasks").json()}
    assert made == {"Paint the fence": (day(3), "low", "bob", "team"), "Buy paint": (day(5), "high", "alice", "team")}


def test_the_lines_of_several_tasks_are_read_by_the_list_shown(page, wiki, monkeypatch):
    # A line's @name is a name where Save takes it as one: in the Inbox nobody
    # chose and in a shared list. Each time by the dialog's own List field,
    # not by the one of the opening before.
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "token"), "bob": ("pw", "t2")})
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    make_list(page, "diary", private=True)
    make_list(page, "team")
    text = "Paint the fence due:+3 @bob\nBuy paint"
    _edit_with_cursor(page, wiki, text, 0, len(text))
    line, lists = page.locator("#task-edit-batch-list li").first, page.locator("#task-edit-list")
    named, text_only = re.compile(r"^Paint the fence due .*@bob$"), "Paint the fence due:+3 @bob"
    for _ in range(2):
        page.locator('.fmt-btn[data-fmt="maketask"]').click()
        # (In the Inbox the line's task for bob needs a shared list: the
        # private lists are off until one is chosen.)
        expect(line).to_have_text(re.compile(r"^Paint the fence due .*@bob · needs a shared list$"))
        lists.select_option("team")
        expect(line).to_have_text(named)
        lists.select_option(lists.locator("option", has_text="diary").get_attribute("value"))
        expect(line).to_have_text(text_only)
        page.keyboard.press("Escape")
        expect(page.locator("#task-edit-modal")).to_be_hidden()
        page_editor(page).select(9, END)
    page.locator('.fmt-btn[data-fmt="maketask"]').click()
    lists.select_option("team")
    expect(line).to_have_text(named)
    _save_modal(page)
    expect(page.locator(".task-undo-toast")).to_contain_text("2 tasks created")
    made = {t["title"]: (t.get("assignee"), t.get("list")) for t in page.request.get("/api/tasks").json()}
    assert made["Paint the fence"] == ("bob", "team")


@pytest.mark.parametrize("by", ["line", "field"])
def test_several_tasks_for_someone_on_a_private_list_ask_for_a_shared_one(page, wiki, monkeypatch, by):
    # As for one task: a line for someone else on a private list (a line's
    # @name in the Inbox nobody chose, or the Assignee field's name with a
    # private list chosen) needs a shared list. The line says so, and Save
    # says it in List, sends nothing and keeps the dialog as it was.
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "token"), "bob": ("pw", "t2")})
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    make_list(page, "diary", private=True)
    make_list(page, "team")
    text = "Paint @bob\nBuy paint"
    _edit_with_cursor(page, wiki, text, 0, len(text))
    posts = []
    page.on("request", lambda r: posts.append(r.url) if r.method == "POST" and r.url.endswith("/api/tasks") else None)
    page.locator('.fmt-btn[data-fmt="maketask"]').click()
    modal, lines, lists = page.locator("#task-edit-modal"), page.locator("#task-edit-batch-list li"), page.locator("#task-edit-list")
    if by == "field":
        lists.select_option(lists.locator("option", has_text="diary").get_attribute("value"))
        modal.locator("#task-edit-assignee").fill("bob")
        page.keyboard.press("Enter")
    expect(lines.first).to_contain_text("needs a shared list")
    if by == "field":   # the field's name is every line's
        expect(lines.nth(1)).to_contain_text("needs a shared list")
    else:
        expect(lines.nth(1)).to_have_text("Buy paint")
    modal.locator("#task-edit-tags").click()
    page.keyboard.type("paint,")
    _save_modal(page)
    expect(modal).to_be_visible()
    assert lists.evaluate("s => s.validationMessage") == "A task for someone else needs a shared list"
    assert posts == []
    lists.select_option("team")
    expect(lines.first).not_to_contain_text("needs a shared list")
    _save_modal(page)
    expect(page.locator(".task-undo-toast")).to_contain_text("2 tasks created")
    made = {t["title"]: (t.get("assignee"), t.get("list"), t["tags"]) for t in page.request.get("/api/tasks").json()}
    assert made == {"Paint": ("bob", "team", ["paint"]),
                    "Buy paint": ("bob" if by == "field" else None, "team", ["paint"])}


def test_several_tasks_for_someone_mark_list_and_turn_the_private_lists_off(page, wiki, monkeypatch):
    # As for one task: while a line needs a shared list, List is marked and
    # the private lists can't be chosen; a shared list chosen, both are back.
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "token"), "bob": ("pw", "t2")})
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    make_list(page, "diary", private=True)
    make_list(page, "team")
    text = "Paint @bob\nBuy paint"
    _edit_with_cursor(page, wiki, text, 0, len(text))
    page.locator('.fmt-btn[data-fmt="maketask"]').click()
    modal, lists = page.locator("#task-edit-modal"), page.locator("#task-edit-list")
    diary = lists.locator("option", has_text="diary")
    expect(modal.locator(".task-prop-warn")).to_have_count(1)
    expect(diary).to_have_js_property("disabled", True)
    lists.select_option("team")
    expect(modal.locator(".task-prop-warn")).to_have_count(0)
    expect(diary).to_have_js_property("disabled", False)


@pytest.mark.parametrize("text", ["Paint", "Paint\nBuy paint"])
def test_a_refused_list_is_free_again_once_no_one_else_is_named(page, wiki, monkeypatch, text):
    # Save stopped at List for bob on a private list; bob taken off again,
    # nothing needs a shared list and Save saves there, one task or several.
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "token"), "bob": ("pw", "t2")})
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    make_list(page, "diary", private=True)
    _edit_with_cursor(page, wiki, text, 0, len(text))
    page.locator('.fmt-btn[data-fmt="maketask"]').click()
    modal, lists = page.locator("#task-edit-modal"), page.locator("#task-edit-list")
    diary = lists.locator("option", has_text="diary").get_attribute("value")
    lists.select_option(diary)
    modal.locator("#task-edit-assignee").fill("bob")
    page.keyboard.press("Enter")
    _save_modal(page)
    expect(modal).to_be_visible()
    assert lists.evaluate("s => s.validationMessage") == "A task for someone else needs a shared list"
    modal.locator(".task-field-assignee .tag-chip-x").click()
    _save_modal(page)
    expect(modal).to_be_hidden()
    made = lambda: {(t["title"], t.get("assignee"), t.get("list")) for t in page.request.get("/api/tasks").json()}
    wait_until(page, lambda: made() == {(title, None, diary) for title in text.split("\n")})


def test_several_tasks_are_read_by_their_own_dialog_while_they_are_made(page, wiki, monkeypatch):
    # The lines are made one after another, the dialog closed meanwhile: a
    # line's @name is read by the List of the dialog Save was pressed in,
    # not by one opened meanwhile.
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "token"), "bob": ("pw", "t2")})
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    make_list(page, "diary", private=True)
    make_list(page, "team")
    text = "One @bob\nTwo @bob\nThree"
    _edit_with_cursor(page, wiki, text, 0, len("One @bob\nTwo @bob"))
    page.locator('.fmt-btn[data-fmt="maketask"]').click()
    modal, lists = page.locator("#task-edit-modal"), page.locator("#task-edit-list")
    lists.select_option("team")
    held = []
    page.route("**/api/tasks", lambda r: held.append(r) if r.request.method == "POST" else r.fallback())
    _save_modal(page)
    wait_until(page, lambda: len(held) == 1, settled=False)
    page.once("dialog", lambda d: d.accept())
    page.keyboard.press("Escape")
    expect(modal).to_be_hidden()
    off = len("# Notes\n\n") + len("One @bob\nTwo @bob\n")
    page_editor(page).select(off, focus=True)
    page.locator('.fmt-btn[data-fmt="maketask"]').click()
    expect(page.locator("#task-edit-title")).to_have_value("Three")
    lists.select_option(lists.locator("option", has_text="diary").get_attribute("value"))
    held[0].continue_()
    wait_until(page, lambda: len(held) == 2, settled=False)
    held[1].continue_()
    page.unroute("**/api/tasks")
    wait_until(page, lambda: len(page.request.get("/api/tasks").json()) == 2)
    made = {(t["title"], t.get("assignee"), t.get("list")) for t in page.request.get("/api/tasks").json()}
    assert made == {("One", "bob", "team"), ("Two", "bob", "team")}


# A 200 that isn't the server's answer (a proxy's page).
A_PAGE = lambda route: route.fulfill(status=200, content_type="text/html", body="<p>Hello</p>")  # noqa: E731


@pytest.mark.parametrize("nth, answer, then", [
    (2, "refused", "Save, a delete lost"), (2, "lost", "Save"), (2, "lost", "Cancel"), (1, "lost", "Cancel"), (2, "refused", "Cancel, its delete lost"), (2, "refused", "Cancel, a page for its answer")])
def test_a_line_that_cant_be_made_a_task_stops_the_rest(page, wiki, nth, answer, then):
    # The first or second of three is refused, or made though its answer is lost:
    # the next isn't tried, and the text stays as it was. So does the dialog, with
    # what was typed and its file: Save makes each title one task, as it is typed
    # by then, whatever became of a delete; Cancel leaves none, or says which.
    tried = []

    def stop_at_the_nth(route):
        if route.request.method != "POST":
            return route.fallback()
        tried.append(route.request.post_data_json["title"])
        if len(tried) != nth:
            return route.fallback()
        if answer == "refused":
            return route.fulfill(status=400, json={"error": "No room"})
        route.fetch()
        return route.abort()

    page.route("**/api/tasks", stop_at_the_nth)
    if "delete lost" in then:
        page.route("**/api/tasks/batch-delete", lambda route: route.abort())
    if "a page" in then:
        page.route("**/api/tasks/batch-delete", A_PAGE)
    text = "one\ntwo\nthree"
    _edit_with_cursor(page, wiki, text, 0, len(text))
    page.locator('.fmt-btn[data-fmt="maketask"]').click()
    modal = page.locator("#task-edit-modal")
    notes = task_notes(modal)
    modal.locator("#task-edit-attach").set_input_files({"name": "notes.txt", "mimeType": "text/plain", "buffer": b"hello"})
    notes.expect_text(re.compile(r"_assets/notes\.txt"))
    attached = notes.text()
    link = re.search(r"\((/_tasks/files/[^)]*)\)", attached).group(1)
    _save_modal(page)
    expect(modal.locator(".task-edit-outside")).to_have_text("No room" if answer == "refused" else "Not saved: no answer from Zonewiki")
    notes.expect_text(attached)
    assert tried == ["one", "two"][:nth]
    page_editor(page).expect_text("# Notes\n\none\ntwo\nthree")
    if then.startswith("Save"):
        notes.set_text(attached + "\nFor all")
        _save_modal(page)
        expect(modal).to_be_hidden()
        expect(page.locator(".task-undo-toast", has_text="3 tasks created")).to_be_visible()
        expect(page.get_by_text("was made when Zonewiki didn’t answer")).to_have_count(0)
        made = _open_tasks(wiki)
        assert [(t["title"], t["description"]) for t in made] == [(title, attached + "\nFor all") for title in ("one", "two", "three")]
        page_editor(page).expect_text("# Notes\n\n" + "\n".join(f"[[task:{t['id'][:8]}]]" for t in made))
        assert page.request.get(link).status == 200
        return
    modal.get_by_role("button", name="Cancel").click()
    expect(modal).to_be_hidden()
    page_editor(page).expect_text("# Notes\n\none\ntwo\nthree")
    if then == "Cancel":
        wait_until(page, lambda: _open_tasks(wiki) == [])
    else:
        expect(page.get_by_text("Not deleted, so maybe still in your tasks: “one”", exact=True)).to_be_visible()
        assert [t["title"] for t in _open_tasks(wiki)] == ["one"]


@pytest.mark.parametrize("deleted", ["yes", "lost", "a page"])
def test_tasks_made_for_a_text_that_changed_meanwhile_go_again(page, wiki, deleted):
    # The dialog closed with a yes while they are made, the text typed in: no
    # reference is put into it, and a delete that isn't answered, or by a page, is said.
    _edit_with_cursor(page, wiki, "one\ntwo", 0, len("one\ntwo"))
    page.locator('.fmt-btn[data-fmt="maketask"]').click()
    held = []
    page.route("**/api/tasks", lambda r: held.append(r) if r.request.method == "POST" else r.fallback())
    if deleted != "yes":
        page.route("**/api/tasks/batch-delete", A_PAGE if deleted == "a page" else lambda route: route.abort())
    _save_modal(page)
    wait_until(page, lambda: len(held) == 1, settled=False)
    page.once("dialog", lambda d: d.accept())
    page.keyboard.press("Escape")
    expect(page.locator("#task-edit-modal")).to_be_hidden()
    page_editor(page).set_text("# Notes\n\nother")
    held[0].continue_()
    wait_until(page, lambda: len(held) == 2, settled=False)
    held[1].continue_()
    expect(page.locator(".task-undo-toast", has_text="The text changed meanwhile; try again")).to_have_text(
        re.compile("again" if deleted == "yes" else "again. Not deleted, so maybe still in your tasks: “one”, “two”"))
    assert [t["title"] for t in _open_tasks(wiki)] == ([] if deleted == "yes" else ["one", "two"])
    page_editor(page).expect_text("# Notes\n\nother")


def test_batch_modal_then_single_modal_shows_the_title_again(page, wiki):
    text = "one\ntwo"
    _edit_with_cursor(page, wiki, text, 0, len(text))
    page.locator('.fmt-btn[data-fmt="maketask"]').click()
    expect(page.locator("#task-edit-batch")).to_be_visible()
    page.keyboard.press("Escape")
    assert _open_tasks(wiki) == []
    page_editor(page).expect_text("# Notes\n\none\ntwo")
    page_editor(page).select(END)
    page.locator('.fmt-btn[data-fmt="maketask"]').click()
    expect(page.locator("#task-edit-batch")).to_be_hidden()
    expect(page.locator("#task-edit-title")).to_have_value("two")


def test_make_task_from_a_selection_inside_a_sentence(page, wiki):
    _edit_with_cursor(page, wiki, "We agreed: send the slides. Done.", 11, 27)
    page.locator('.fmt-btn[data-fmt="maketask"]').click()
    expect(page.locator("#task-edit-title")).to_have_value("send the slides.")
    _save_modal(page)
    expect(page.locator(".task-undo-toast")).to_be_visible()
    [t] = _open_tasks(wiki)
    assert t["title"] == "send the slides."
    page_editor(page).expect_text(
        f"# Notes\n\nWe agreed: [[task:{t['id'][:8]}]] Done.")


@pytest.mark.both_surfaces
def test_make_task_undo_deletes_the_task_and_restores_the_text(page, wiki):
    _make_task_at(page, wiki, "- [ ] Water plants", "Water")
    _save_modal(page)
    expect(page.locator(".task-undo-toast")).to_be_visible()
    assert len(_open_tasks(wiki)) == 1
    page.locator(".task-undo-toast").get_by_role("button", name="Undo").click()
    page_editor(page).expect_text("# Notes\n\n- [ ] Water plants")
    wait_until(page, lambda: _open_tasks(wiki) == [])


def test_made_task_shows_as_a_chip_after_done(page, wiki):
    _edit_with_cursor(page, wiki, "- [ ] Renew passport", 3)
    page.locator('.fmt-btn[data-fmt="maketask"]').click()
    _save_modal(page)
    expect(page.locator(".task-undo-toast")).to_be_visible()
    page.keyboard.press("Control+s")
    expect(page).to_have_url(re.compile(r"/page/main/notes$"))
    expect(page.locator(".task-ref-item .task-ref")).to_contain_text("Renew passport")
    expect(page.locator("#task-backlinks")).to_have_count(0)   # shown inline, not repeated


def test_make_task_modal_takes_more_fields_and_cancel_changes_nothing(page, wiki):
    _edit_with_cursor(page, wiki, "- [ ] Water plants", 3)
    page.locator('.fmt-btn[data-fmt="maketask"]').click()
    page.keyboard.press("Escape")
    expect(page.locator("#task-edit-modal")).to_be_hidden()
    page_editor(page).expect_text("# Notes\n\n- [ ] Water plants")
    assert _open_tasks(wiki) == []
    # Again, this time with a field only the modal has.
    page.locator('.fmt-btn[data-fmt="maketask"]').click()
    page.locator("#task-edit-title").fill("Water plants today")
    page.locator("#task-edit-more-keep").click()        # shows the box, ticked
    expect(page.locator("#task-edit-keep")).to_be_checked()
    _save_modal(page)
    expect(page.locator(".task-undo-toast")).to_be_visible()
    [t] = _open_tasks(wiki)
    assert t["title"] == "Water plants" and t["keep"] is True
    assert t["start_date"] == date.today().isoformat()
    page_editor(page).expect_text(f"# Notes\n\n- [[task:{t['id'][:8]}]]")


def test_hidden_tasks_does_not_take_the_editors_keys(page, wiki):
    wiki.write("main/notes", "# Notes\n\n")
    page.goto("/edit/main/notes")
    page.locator(".tasks-app[data-ready]").wait_for(state="attached")
    page.keyboard.press("Control+End")
    page.keyboard.type("n/#")   # the task app's new task / filter keys
    expect(page.locator("#task-edit-modal")).to_be_hidden()
    page_editor(page).expect_text("# Notes\n\nn/#")
    expect(page.locator(".tasks-app")).to_be_hidden()


def test_a_rows_and_a_chips_signs_are_drawn_and_named(page, wiki):
    """No sign of a row is a character, by code point (letters, digits,
    punctuation, + and the importance's ↓ are left); a date past is named
    "Overdue" in the row and in the chip, there by its shape too; a private
    task's row reads "Private"."""
    day = lambda n: (date.today() + timedelta(days=n)).isoformat()  # noqa: E731
    late = _task(page, title="Late", due_date=day(-2), start_date=day(-3), description="Some notes")
    _task(page, title="Soon", due_date=day(1), start_date=day(0), recurrence={"type": "weekly", "interval": 1}, importance="low")
    page.request.post(f"/api/tasks/{late['id']}/comments", data={"text": "hm"})
    page.goto("/tasks?view=open&group=none")
    rows = page.locator(".task-item")
    expect(rows).to_have_count(2)
    row = rows.filter(has_text="Late")
    for icon, name in (("due", "Overdue"), ("start", "Start"), ("private", "Private"), ("description", ""), ("comments", "")):
        has_icon(row, icon, name)
    # In the line's colour, dark mode too: a button has black of its own.
    page.emulate_media(color_scheme="dark")
    colour = "e => getComputedStyle(e).color"
    assert row.locator(".task-has-notes").evaluate(colour) == row.locator(".task-comments-btn").evaluate(colour)
    soon = rows.filter(has_text="Soon")
    has_icon(soon.locator(".task-due"), "due", "Due")
    has_icon(soon, "repeats", "Repeats")
    expect(soon.locator(".task-skip-btn")).to_have_attribute("aria-label", "Skip this occurrence")   # hidden until hovered
    said = "".join(rows.all_text_contents())
    assert not [c for c in said if unicodedata.category(c) in ("So", "Sm", "Cs") and c not in "+↓"], said

    wiki.write("main/notes", f"# Notes\n\n[[task:{late['id'][:8]}]]\n")
    page.goto("/page/main/notes")
    has_icon(page.locator(".task-ref-due"), "overdue", "Overdue")
    has_icon(page.locator(".task-ref"), "overdue", "Overdue")
