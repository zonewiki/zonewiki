"""Another task chosen while the details beside the list hold something that
isn't saved (leaveFor in public/js/taskedit.js, the question in
public/js/taskpanel.js; Choosing another task with unsaved text in
docs/spec/tasks.md): what asks, what doesn't, and what each answer does."""

import re
from contextlib import nullcontext

import pytest
from playwright.sync_api import expect

from conftest import TABLET, box_of, filter_field, make_list, settle, wait_until
from editor_driver import task_comment, task_notes
from test_task_inbox import held_route, start_upload
from test_task_panel import (REFUSED, SELECT, answers, asked, held_save, lines, new, not_asked, outside, panel,
                             panel_has_keys, pick, reloads, row, saved, says, shows, stored, tasks, unsaved)  # noqa: F401 (tasks: a fixture)

CHOSEN = re.compile("task-selected")


def types(page, text="Mine"):
    """Two chosen, its title typed over, the keys the list's again."""
    pick(page, "Two")
    title = panel(page).locator("#task-edit-title")
    title.fill(text)
    title.press("Escape")
    return title


def state(page):
    return expect(panel(page).locator("#task-edit-state"))


def menu(page, title):
    row(page, title).locator(".task-menu-btn").click()
    page.get_by_role("menuitem", name="Edit…").click()


def time_stands(page, late=False):
    """The question's clock held, so that all comes too early for it, or late
    enough: how fast the test is doesn't matter."""
    page.evaluate("late => { const t = window.heldAt ??= performance.now(); performance.now = () => t + (late ? 400 : 0); }", late)


ACTS = {
    "click": lambda page: pick(page, "One"),
    "right-click": lambda page: pick(page, "One", button="right"),
    "details": lambda page: row(page, "One").locator(".task-expand-btn").click(),
    "Edit…": lambda page: menu(page, "One"),
    "key": lambda page: page.keyboard.press("j" if below(page) else "k"),
    "n": lambda page: page.keyboard.press("n"),
    "New": lambda page: page.locator("#task-add-btn").click(),
}


def below(page):
    """Whether One stands below Two."""
    return box_of(row(page, "One"))["y"] > box_of(row(page, "Two"))["y"]


@pytest.mark.parametrize("act", ACTS)
def test_what_chooses_another_task_asks(page, tasks, act):  # noqa: F811
    """Stay: nothing has happened. Discard: the act goes on as it would have."""
    types(page)
    ACTS[act](page)
    answers(page, "Two", "Stay")
    expect(row(page, "Two")).to_have_class(CHOSEN)
    expect(page.locator(".task-menu, #task-edit-modal[open], .task-details")).to_have_count(0)
    shows(page, "Mine")
    unsaved(page)
    ACTS[act](page)
    answers(page, "Two", "Discard")
    if act in ("n", "New"):
        expect(page.locator("#task-edit-modal #task-edit-title")).to_have_value("")
        page.keyboard.press("Escape")
        shows(page, "Two")
    else:
        shows(page, "One")
        expect(row(page, "One")).to_have_class(CHOSEN)
        saved(page)
    if act == "right-click":
        expect(page.locator(".task-menu-title")).to_have_text("One")
    if act == "details":
        expect(row(page, "One")).to_have_class(re.compile("task-details"))
    if act == "Edit…":
        expect(panel(page).locator("#task-edit-title")).to_be_focused()
    assert stored(page, tasks[1]["id"])["title"] == "Two"


def test_shift_click_with_nothing_selected_asks(page, tasks):  # noqa: F811
    """It has no range to select: a click."""
    types(page)
    page.keyboard.press("Escape")
    expect(page.locator(".task-selected")).to_have_count(0)
    pick(page, "One", modifiers=["Shift"])
    answers(page, "Two", "Discard")
    shows(page, "One")


def test_a_task_from_a_sections_menu_asks(page, wiki):
    """Its section, folded, opens only once it goes there."""
    new(page, "Two")
    new(page, "Late", due_date="2020-01-01")
    page.goto("/tasks?view=open&group=day")
    types(page)
    page.locator("[data-header-tasks]").first.click()
    page.get_by_role("menuitem", name="Late").click()
    answers(page, "Two", "Save")
    shows(page, "Late")
    expect(row(page, "Late")).to_have_class(CHOSEN)


@pytest.mark.parametrize("act", ["Ctrl+click", "Shift+click", "all", "Escape", "filter", "Tab", "Delete", "tick", "drag"])
def test_everything_else_asks_nothing(page, tasks, act):  # noqa: F811
    """The panel stays on its text, whatever becomes of the selection."""
    page.goto("/tasks?view=open&group=none")
    title = types(page)
    if act in ("Ctrl+click", "Shift+click"):
        pick(page, "One", modifiers=["Control" if act == "Ctrl+click" else "Shift"])
        expect(row(page, "One")).to_have_class(CHOSEN)
    elif act == "filter":
        filter_field(page).fill("One")
        expect(page.locator(".task-item")).to_have_count(1)
    elif act == "tick":
        row(page, "One").locator(".task-checkbox").click()
    elif act == "drag":
        titles = page.locator(".task-item .task-title")
        first, _, last = titles.all_inner_texts()
        row(page, last).drag_to(row(page, first), target_position={"x": 200, "y": 3})
        expect(titles.first).to_have_text(last)
    else:
        page.keyboard.press({"all": "Control+a"}.get(act, act))
    settle(page)
    not_asked(page)
    expect(title).to_have_value("Mine")
    unsaved(page)


@pytest.mark.parametrize("end", ["taken", "refused", "unanswered"])
def test_save_goes_there_only_once_all_is_taken(page, tasks, end):  # noqa: F811
    types(page)
    pick(page, "One")
    go = held_save(page, {"taken": lambda r: r.continue_(), "refused": lambda r: r.fulfill(**REFUSED),
                          "unanswered": lambda r: r.abort()}[end])
    answers(page, "Two", "Save")
    state(page).to_have_text("Saving, then “One”…")
    shows(page, "Mine")
    page.keyboard.press("n")                      # a later act takes its place
    state(page).to_have_text("Saving, then a new task…")
    pick(page, "Three")
    state(page).to_have_text("Saving, then “Three”…")
    go()
    if end == "taken":
        shows(page, "Three")
        assert stored(page, tasks[1]["id"])["title"] == "Mine"
        return
    state(page).to_have_text("")
    shows(page, "Mine")
    expect(row(page, "Two")).to_have_class(CHOSEN)
    if end == "refused":
        page.unroute("**/api/tasks/*")
    panel(page).get_by_role("button", name="Save", exact=True).click()
    saved(page)                                   # what waited is forgotten
    shows(page, "Mine")


def test_a_save_that_cant_go_out_forgets_the_row(page, tasks):  # noqa: F811
    """The browser's own check, as the foot's Save has it."""
    title = types(page, "")
    pick(page, "One")
    answers(page, "Two", "Save")
    expect(title).to_be_focused()
    title.fill("Mine")
    title.press("Control+s")
    saved(page)
    shows(page, "Mine")


@pytest.mark.parametrize("answer", ["Save", "Save twice", "Discard"])
@pytest.mark.parametrize("field", ["description", "comment"])
def test_a_file_on_its_way(page, tasks, field, answer):  # noqa: F811
    pick(page, "Two")
    p = panel(page)
    if field == "description":
        p.get_by_role("button", name="Edit", exact=True).click()
    held = start_upload(page, p, field)
    pick(page, "One")
    answers(page, "Two", answer.split()[0])
    if answer != "Discard":
        state(page).to_have_text("Waiting for a file, then “One”…")
        shows(page, "Two")
    if answer == "Save twice":
        p.get_by_role("button", name="Save", exact=True).click()
    elif answer == "Save":
        held[0].continue_()
    shows(page, "One")
    now = stored(page, tasks[1]["id"])
    text = now["description"] if field == "description" else "".join(c["text"] for c in now.get("comments") or [])
    assert ("one.txt" in text) == (answer == "Save")
    if answer != "Save":
        held[0].continue_()


@pytest.mark.parametrize("answer", ["Save", "refused", "Discard"])
def test_a_comment_being_written(page, tasks, answer):  # noqa: F811
    pick(page, "Two")
    panel(page).get_by_role("button", name="Write a comment…").click()
    page.keyboard.type("On Saturday")
    if answer == "refused":
        page.route("**/api/tasks/*/comments", lambda r: r.fulfill(**REFUSED))
    pick(page, "One")
    answers(page, "Two", "Discard" if answer == "Discard" else "Save")
    if answer == "refused":
        expect(page.get_by_text("Someone changed it.")).to_be_visible()
        shows(page, "Two")
        task_comment(page).expect_text("On Saturday")
        state(page).to_have_text("")
    else:
        shows(page, "One")
    said = [c["text"] for c in stored(page, tasks[1]["id"]).get("comments") or []]
    assert said == (["On Saturday"] if answer == "Save" else [])


def test_save_ends_at_a_change_from_outside(page, tasks):  # noqa: F811
    """Not answered yet: it asks, and Save stops there as the foot's does."""
    types(page)
    outside(page, tasks[1], title="Theirs")
    reloads(page)
    expect(lines(page)).to_have_count(1)
    pick(page, "One")
    answers(page, "Theirs", "Save")
    expect(page.get_by_text("Choose Take it or Keep mine first.")).to_be_visible()
    shows(page, "Mine")
    lines(page).get_by_role("button", name="Keep mine").click()
    panel(page).get_by_role("button", name="Save", exact=True).click()
    saved(page)
    shows(page, "Mine")
    assert stored(page, tasks[1]["id"])["title"] == "Mine"


@pytest.mark.parametrize("then", ["there", "changed", "no list"])
def test_after_a_save_without_an_answer(page, tasks, then):  # noqa: F811
    """It asks though the old text is typed again; its Save looks first
    whether the last one arrived, and may end in a line at the foot."""
    title = types(page)
    page.route("**/api/tasks/*", lambda r: r.abort())
    title.press("Control+s")
    expect(page.get_by_text("Not saved: no answer from Zonewiki")).to_be_visible()
    page.unroute("**/api/tasks/*")
    title.fill("Two")
    title.press("Escape")
    if then == "changed":
        title.fill("Mine")
        outside(page, tasks[1], title="Theirs")
    if then == "no list":
        page.route(re.compile("/api/tasks"), lambda r: r.abort())
    pick(page, "One")
    with page.expect_event("requestfailed") if then == "no list" else nullcontext():
        answers(page, "Two", "Save")
    if then == "there":
        shows(page, "One")
        return
    if then == "changed":
        expect(lines(page).locator(".task-outside-text")).to_have_text("Theirs")
    else:
        expect(page.get_by_text("Not saved: no answer from Zonewiki")).to_be_visible()
        page.unroute(re.compile("/api/tasks"))
    state(page).to_have_text("")
    expect(title).to_have_value("Mine" if then == "changed" else "Two")
    expect(panel(page).get_by_role("button", name="Discard")).to_be_enabled()
    expect(row(page, "Two" if then == "no list" else "Theirs")).to_have_class(CHOSEN)


def test_a_task_only_read_by_now_offers_no_save(page, wiki):
    make_list(page, "locked")
    make_list(page, "shop")
    task = new(page, "Two", list="shop")
    new(page, "One", list="shop")

    def only_reads(route):
        got = route.fetch()
        body, n = re.subn(r"(&#34;ref&#34;:&#34;[^&]*locked&#34;)", r"\1,&#34;reads&#34;:true", got.text())
        assert n
        route.fulfill(response=got, body=body)
    page.route(re.compile(r"/tasks$"), lambda r: only_reads(r) if r.request.is_navigation_request() else r.fallback())
    page.goto("/tasks")
    types(page)
    outside(page, task, list="locked")
    reloads(page)
    pick(page, "One")
    expect(asked(page, "Two").get_by_role("button")).to_have_text(["Discard", "Stay"])
    answers(page, "Two", "Discard")
    shows(page, "One")


def test_what_is_typed_on_during_the_save_is_asked_about(page, tasks):  # noqa: F811
    """What was being typed as the question came answers nothing."""
    title = types(page)
    time_stands(page)
    go = held_save(page, lambda r: r.continue_())
    title.press("Control+s")
    pick(page, "One")
    title.press("End")
    page.keyboard.type(", and")
    go()
    asked(page, "Mine")
    page.evaluate("document.querySelector('#task-leave-modal [data-leave=discard]').focus()")
    page.keyboard.press("Escape")
    page.keyboard.press("Enter")
    page.keyboard.press("Space")
    settle(page)
    expect(page.locator("#task-leave-modal")).to_be_visible()
    time_stands(page, late=True)
    page.keyboard.press("Enter")                  # meant: it discards
    not_asked(page)
    shows(page, "One")


@pytest.mark.parametrize("key", ["Enter", "Space"])
def test_a_key_held_down_answers_nothing(page, tasks, key):  # noqa: F811
    types(page)
    time_stands(page)
    page.keyboard.press("j")
    asked(page, "Two")
    page.keyboard.press("Tab")                    # too early as well
    asked(page, "Two")
    page.keyboard.down(key)
    time_stands(page, late=True)
    page.keyboard.down(key)                       # again without an up: a repeat
    page.keyboard.up(key)
    asked(page, "Two")
    page.keyboard.press(key)
    not_asked(page)
    shows(page, "Mine")


def test_the_question_by_keyboard(page, tasks):  # noqa: F811
    """Esc is Stay and gives the focus back where it was; the list's keys and
    Ctrl+Z are off under it."""
    pick(page, "Three")
    page.keyboard.press("Delete")
    expect(page.get_by_role("button", name="Undo")).to_be_visible()
    title = types(page)
    go = held_save(page, lambda r: r.continue_())
    title.press("Control+s")
    pick(page, "One")
    title.press("End")
    page.keyboard.type(", and")
    time_stands(page)
    go()
    question = asked(page, "Mine")
    time_stands(page, late=True)
    for key in ("Control+z", "j", "n", "x"):
        page.keyboard.press(key)
    assert len(page.request.get("/api/tasks").json()) == 2, "Ctrl+Z reopened Three under the question"
    page.keyboard.press("Shift+Tab")
    expect(question.get_by_role("button", name="Discard")).to_be_focused()
    page.keyboard.press("Escape")
    not_asked(page)
    expect(title).to_be_focused()
    page.keyboard.press("End")                    # the browser's own Ctrl+Z moved the caret
    page.keyboard.type(" on")
    expect(title).to_have_value("Mine, and on")
    title.press("Control+s")
    saved(page)
    shows(page, "Mine, and on")                   # Esc forgot the row


def test_a_double_click_answers_nothing(page, tasks):  # noqa: F811
    """Its second click lands on the question, perhaps on a button of it: the
    focus stays on Stay as well."""
    types(page)
    box = box_of(row(page, "One").locator(".task-title"))
    time_stands(page)
    page.mouse.dblclick(box["x"] + 5, box["y"] + 5)
    asked(page, "Two")
    page.keyboard.press("Escape")                 # too early, too
    asked(page, "Two")
    time_stands(page, late=True)
    page.keyboard.press("Escape")
    not_asked(page)
    time_stands(page)
    page.keyboard.press("j")
    page.evaluate("document.querySelector('[data-leave=discard]').dispatchEvent(new MouseEvent('mousedown', {bubbles: true, cancelable: true}))")
    page.evaluate("document.querySelector('[data-leave=discard]').click()")
    asked(page, "Two")
    assert stored(page, tasks[1]["id"])["title"] == "Two"


def test_a_row_gone_by_then_is_left_alone(page, tasks):  # noqa: F811
    types(page)
    pick(page, "One")
    go = held_save(page, lambda r: r.continue_())
    answers(page, "Two", "Save")
    filter_field(page).fill("Three")
    expect(page.locator(".task-item")).to_have_count(1)
    page.evaluate("document.activeElement.blur()")
    go()
    says(page, SELECT)
    expect(page.locator("#task-edit-modal")).to_be_hidden()


def test_the_panel_has_the_keys_after_a_held_act(page, tasks):  # noqa: F811
    """The caret was in the form as the save ended."""
    title = types(page)
    go = held_save(page, lambda r: r.continue_())
    title.press("Control+s")
    pick(page, "One")
    title.press("End")
    go()
    shows(page, "One")
    panel_has_keys(page)


def test_a_title_is_text_in_the_question(page, wiki):
    name = '<img src=x onerror="window.hit=1">'
    task = new(page, "Two")
    new(page, "One")
    outside(page, task, title=name)
    page.goto("/tasks")
    page.locator(".task-item").filter(has_text="onerror").locator(".task-title").click()
    panel(page).locator("#task-edit-title").fill("Mine")
    pick(page, "One")
    asked(page, name)
    expect(page.locator("#task-leave-modal img")).to_have_count(0)
    assert page.evaluate("window.hit") is None


@pytest.mark.parametrize("answer", ["Save", "Discard", "Stay"])
def test_a_panel_kept_in_a_narrow_window_asks_too(page, tasks, answer):  # noqa: F811
    """Then the task chosen opens as it does there, in the dialog."""
    types(page)
    page.set_viewport_size(TABLET)
    pick(page, "One")
    answers(page, "Two", "Stay")
    row(page, "One").locator(".task-menu-btn").click()
    page.get_by_role("menuitem", name="Edit…").click()
    answers(page, "Two", answer)
    if answer == "Stay":
        shows(page, "Mine")
        return
    expect(page.locator("#task-edit-modal #task-edit-title")).to_have_value("One")
    expect(panel(page)).to_be_hidden()
    assert stored(page, tasks[1]["id"])["title"] == ("Mine" if answer == "Save" else "Two")


def test_a_tap_asks(new_page, wiki):
    page = new_page(viewport={"width": 1440, "height": 800}, has_touch=True)
    for title in ("One", "Two"):
        new(page, title)
    page.goto("/tasks")
    row(page, "Two").locator(".task-title").tap()
    panel(page).locator("#task-edit-title").fill("Mine")
    row(page, "One").locator(".task-title").tap()
    answers(page, "Two", "Stay")
    expect(row(page, "Two")).to_have_class(CHOSEN)
    row(page, "One").locator(".task-title").tap()
    answers(page, "Two", "Save")
    shows(page, "One")
    expect(row(page, "One")).to_have_class(CHOSEN)


def saving(page, act):
    """Two being saved, act held for its end; what lets the save go."""
    title = types(page)
    go = held_save(page, lambda r: r.continue_())
    title.press("Control+s")
    title.press("Escape")
    ACTS[act](page)
    return go


@pytest.mark.parametrize("act, since", [("right-click", "filter"), ("n", "filter"), ("n", "tag dialog"),
                                        ("click", "Ctrl+click"), ("click", "Escape"), ("click", "a menu")])
def test_what_waited_is_dropped_once_something_else_was_done(page, tasks, act, since):  # noqa: F811
    """No menu, dialog or task takes what is typed elsewhere by then, or the
    rows chosen since."""
    go = saving(page, act)
    state(page).to_have_text(re.compile("^Saving, then"))
    if since == "filter":
        page.keyboard.press("/")
        page.keyboard.type("T")
    elif since == "tag dialog":
        page.keyboard.press("t")
        expect(page.locator("#bulk-tag-input")).to_be_focused()
    elif since == "Ctrl+click":
        pick(page, "Three", modifiers=["Control"])
    elif since == "a menu":
        row(page, "One").locator(".task-menu-btn").click()
        expect(page.locator(".task-menu")).to_be_visible()
    else:
        page.keyboard.press("Escape")
    go()
    state(page).to_have_text("")
    settle(page)
    expect(page.locator("#task-edit-modal")).to_be_hidden()
    expect(row(page, "One").and_(page.locator(".task-selected"))).to_have_count(0)
    if since == "filter":
        page.keyboard.type("wo")
        expect(page.locator("#task-filter-search")).to_have_value("Two")
        expect(page.locator(".task-menu")).to_have_count(0)
    elif since == "tag dialog":
        page.keyboard.type("oak")
        expect(page.locator("#bulk-tag-input")).to_have_value("oak")
    elif since == "Ctrl+click":
        says(page, "2 tasks selected")
    elif since == "Escape":
        says(page, SELECT)


def test_a_save_that_takes_its_own_row_from_view_still_goes_on(page, wiki):
    """The selection went with the row, not by the user."""
    for title in ("One", "Two"):
        new(page, title)
    page.goto("/tasks")
    filter_field(page).fill("o")
    expect(page.locator(".task-item")).to_have_count(2)
    go = saving(page, "click")
    go()
    expect(row(page, "Mine")).to_have_count(0)
    shows(page, "One")


@pytest.mark.parametrize("by", ["Stay", "Escape"])
@pytest.mark.parametrize("field", ["title", "description"])
def test_stay_gives_the_caret_back(page, tasks, field, by):  # noqa: F811
    """The press on the row had taken it: what is typed on is text, not the
    list's keys."""
    pick(page, "Two")
    if field == "description":
        panel(page).get_by_role("button", name="Edit", exact=True).click()
    text = panel(page).locator("#task-edit-title") if field == "title" else task_notes(page).locator
    text.fill("Mine and")
    for _ in " and":
        page.keyboard.press("ArrowLeft")
    pick(page, "One")
    if by == "Stay":
        answers(page, "Two", "Stay")
    else:
        asked(page, "Two")
        page.wait_for_timeout(450)
        page.keyboard.press("Escape")
        not_asked(page)
    expect(text).to_be_focused()
    page.keyboard.type("if")
    expect(text).to_have_value("Mineif and")
    now = stored(page, tasks[1]["id"])
    assert not now.get("importance") and not now.get("start_date")
    text.press("Escape")                          # left by the keyboard, it stays left
    page.keyboard.press("j")
    answers(page, "Two", "Stay")
    expect(text).not_to_be_focused()


@pytest.mark.parametrize("by", ["click", "Enter"])
def test_stay_gives_the_caret_back_after_a_rows_menu(page, tasks, by):  # noqa: F811
    """The press on the ⋯ had taken it, not the one in the menu."""
    pick(page, "Two")
    title = panel(page).locator("#task-edit-title")
    title.fill("Mine and")
    row(page, "One").hover()
    row(page, "One").locator(".task-menu-btn").click()
    edit = page.get_by_role("menuitem", name="Edit…")
    if by == "click":
        edit.click()
    else:
        expect(edit).to_be_focused()
        page.keyboard.press("Enter")
    answers(page, "Two", "Stay")
    expect(title).to_be_focused()
    page.keyboard.type(" if")
    expect(title).to_have_value("Mine and if")
    title.press("Escape")                         # left by the keyboard, it stays left
    page.keyboard.press("j" if below(page) else "k")
    answers(page, "Two", "Stay")
    expect(title).not_to_be_focused()


@pytest.mark.parametrize("answer", ["Save", "Discard", "Stay"])
def test_a_double_click_on_an_answer_is_one_click(page, wiki, answer):
    """Its second click would land on the row under the question."""
    for i in range(1, 15):
        new(page, f"T{i}")
    page.goto("/tasks?view=open&group=none")
    pick(page, "T3")
    panel(page).locator("#task-edit-title").fill("Mine")
    pick(page, "T5")
    question = asked(page, "T3")
    page.wait_for_timeout(450)
    box = box_of(question.get_by_role("button", name=answer))
    x, y = box["x"] + box["width"] / 2, box["y"] + box["height"] / 2
    assert any(b["x"] < x < b["x"] + b["width"] and b["y"] < y < b["y"] + b["height"]
               for b in (box_of(r) for r in page.locator(".task-item").all())), "no row under the button"
    go = held_save(page, lambda r: r.continue_())
    page.mouse.dblclick(x, y)
    not_asked(page)
    if answer == "Save":
        state(page).to_have_text("Saving, then “T5”…")
        go()
    if answer == "Stay":
        shows(page, "Mine")
        expect(row(page, "T3")).to_have_class(CHOSEN)
        page.unroute("**/api/tasks/*")
        pick(page, "T5")                          # the next press is a press again
        answers(page, "T3", "Discard")
    shows(page, "T5")
    expect(row(page, "T5")).to_have_class(CHOSEN)
    expect(panel(page).locator("#task-edit-title")).not_to_be_focused()
    pick(page, "T9")
    shows(page, "T9")


def test_the_pages_keys_are_off_under_the_question(page, tasks):  # noqa: F811
    types(page)
    pick(page, "One")
    asked(page, "Two")
    page.wait_for_timeout(450)
    for key in ("c", "t", "c", "n", "g", "t", "?"):
        page.keyboard.press(key)
    asked(page, "Two")
    expect(page.locator("dialog[open]")).to_have_count(1)
    answers(page, "Two", "Discard")
    shows(page, "One")
    expect(page.locator("#task-edit-modal")).to_be_hidden()


def test_the_foot_forgets_the_row_with_the_panels_own_chosen(page, tasks):  # noqa: F811
    go = saving(page, "click")
    state(page).to_have_text("Saving, then “One”…")
    pick(page, "Two")
    state(page).to_have_text("Saving…")
    go()
    saved(page)
    shows(page, "Mine")


@pytest.mark.parametrize("answer", ["Save", "Discard"])
def test_nothing_unsaved_any_more_goes_on(page, tasks, answer):  # noqa: F811
    """Someone else gave it the same title while the question was open."""
    types(page)
    page.keyboard.press("Escape")
    expect(page.locator(".task-selected")).to_have_count(0)
    pick(page, "One")
    asked(page, "Two")
    outside(page, tasks[1], title="Mine")
    reloads(page)
    says(page, SELECT)
    answers(page, "Two", answer)
    shows(page, "One")
    expect(row(page, "One")).to_have_class(CHOSEN)
