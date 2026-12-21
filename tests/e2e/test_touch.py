"""Tasks on a touch phone: tap to edit, the ⋯ menu as a bottom sheet."""

import re
from datetime import date, timedelta

import pytest
from playwright.sync_api import expect

from conftest import LONG_PRESS_MS, TOUCH_PHONE, box_of, make_list, open_tab, pick_date, quick_touch, rank, still, today_tabs, wait_until
from tests import settings


def day(offset: int) -> str:
    return (date.today() + timedelta(days=offset)).isoformat()


def pick_day(picker, d: str):
    """Tap date `d` in an open date picker (conftest.pick_date)."""
    pick_date(picker, d, tap=True)


def tasks_by_title(page) -> dict:
    return {t["title"]: t for t in page.request.get("/api/tasks").json()}


def card(page, title):
    return page.locator(".task-item").filter(has=page.get_by_text(title, exact=True))


@pytest.fixture()
def phone(new_page, wiki):
    pg = new_page(**TOUCH_PHONE)
    pg.request.post("/api/tasks", data={"title": "Water plants", "start_date": day(0)})
    pg.request.post("/api/tasks", data={"title": "Weekly review",
                                       "rec_type": "weekly", "due_date": day(2)})
    wiki.write("main/tasks", "# Tasks\n\n[[tasks:]]\n")
    pg.goto("/page/main/tasks?view=open&group=none")
    return pg


def open_menu(page, title):
    card(page, title).locator(".task-menu-btn").tap()
    menu = page.locator(".task-menu")
    expect(menu).to_be_visible()
    return menu


def test_first_tap_selects_second_opens_editor(phone):
    water = card(phone, "Water plants")
    water.locator(".task-title").tap()
    expect(water).to_contain_class("task-selected")
    expect(phone.locator("#task-edit-modal")).to_be_hidden()
    card(phone, "Weekly review").locator(".task-title").tap()          # another card: selects it
    expect(phone.locator("#task-edit-modal")).to_be_hidden()
    expect(water).not_to_contain_class("task-selected")
    water.locator(".task-title").tap()
    expect(phone.locator("#task-edit-modal")).to_be_hidden()
    water.locator(".task-title").tap()                                  # the selected one: opens
    expect(phone.locator("#task-edit-modal")).to_be_visible()
    # A double tap is just these two taps: one modal, nothing else.
    expect(phone.locator("#task-edit-title")).to_have_value("Water plants")


def test_tap_on_a_cards_list_selects_first_then_opens_the_list(new_page, wiki):
    # The list on a card is a link, in the line a thumb taps to select: the
    # first tap selects the card as anywhere else on it, a tap on the
    # selected card follows the link; in selection mode it only selects.
    pg = new_page(**TOUCH_PHONE)
    make_list(pg, "shop")
    pg.request.post("/api/tasks", data={"title": "Milk", "list": "shop"})
    pg.request.post("/api/tasks", data={"title": "Eggs", "list": "shop"})
    here = re.compile(r"/tasks\?view=open&group=none$")
    pg.goto("/tasks?view=open&group=none")
    milk, eggs = card(pg, "Milk"), card(pg, "Eggs")
    expect(milk.locator("a.task-tag-list")).to_have_attribute("href", "/tasks?list=shop")
    milk.locator("a.task-tag-list").tap()
    expect(milk).to_contain_class("task-selected")
    expect(pg.locator("#task-edit-modal")).to_be_hidden()
    eggs.locator("a.task-tag-list").tap()                               # another card's: selects that one
    expect(eggs).to_contain_class("task-selected")
    expect(milk).not_to_contain_class("task-selected")
    expect(pg).to_have_url(here)
    touch_drag(pg, milk, milk)                                          # selection mode: a tap adds the card
    expect(pg.locator(".tasks-app")).to_contain_class("tasks-selecting")
    expect(pg.locator("#task-selbar .tasks-selbar-count")).to_have_text("1 selected")
    eggs.locator("a.task-tag-list").tap()
    expect(pg.locator("#task-selbar .tasks-selbar-count")).to_have_text("2 selected")
    expect(pg).to_have_url(here)
    pg.goto("/tasks?view=open&group=none")
    milk.locator(".task-title").tap()
    expect(milk).to_contain_class("task-selected")
    milk.locator("a.task-tag-list").tap()                               # the selected card's: the list opens
    pg.wait_for_url(re.compile(r"/tasks\?list=shop$"))
    expect(pg.locator("h1")).to_contain_text("shop")


def test_tapping_checkbox_completes_not_edits(phone):
    card(phone, "Water plants").locator("input[type=checkbox]").tap()
    expect(phone.locator("#task-edit-modal")).to_be_hidden()
    expect(card(phone, "Water plants")).to_contain_class("task-completing")


def test_checkbox_target_reaches_beside_the_box(phone):
    # The box is 1.35rem; a finger landing just beside it (the card's
    # padding, the gap before the title) used to hit the card, which
    # selected it (and expanded it, moving the line), so the tick took
    # a second tap. (Chromium's emulated tap snaps to the box anyway, so
    # what is under those points is checked, not a tap.)
    c = card(phone, "Water plants")
    box = box_of(c.locator("input[type=checkbox]"))
    card_box, title = box_of(c), box_of(c.locator(".task-content"))
    mid_x, mid_y = box["x"] + box["width"] / 2, box["y"] + box["height"] / 2
    # Left: past the card's border (3px on a task planned for now).
    points = [(card_box["x"] + 5, mid_y), (title["x"] - 2, mid_y),
              (mid_x, box["y"] - 4), (mid_x, box["y"] + box["height"] + 4)]
    for x, y in points:
        assert phone.evaluate("([x, y]) => !!document.elementFromPoint(x, y).closest('.task-checkbox')",
                              [x, y]), (x, y)
    # The box stays centred on the line: the bigger target moves nothing.
    line = box_of(c.locator(".task-content"))
    assert abs(mid_y - (line["y"] + line["height"] / 2)) < 1.5
    phone.touchscreen.tap(card_box["x"] + 5, mid_y)
    expect(c).to_contain_class("task-completing")
    expect(c).not_to_contain_class("task-selected")
    expect(phone.locator("#task-edit-modal")).to_be_hidden()


def test_hover_icons_hidden_menu_button_is_a_real_target(phone):
    expect(card(phone, "Weekly review").locator(".task-wontdo-btn")).to_have_count(0)
    expect(card(phone, "Weekly review").locator(".task-skip-btn")).to_be_hidden()
    box = box_of(card(phone, "Weekly review").locator(".task-menu-btn"))
    assert box["width"] >= 40 and box["height"] >= 40


def test_menu_is_a_bottom_sheet_with_context_items(team15b_mate, phone):
    menu = open_menu(phone, "Weekly review")
    items = menu.get_by_role("menuitem")
    expect(items).to_have_text(["Edit…", "Today", "Tomorrow", "Pick…", "Due date…", "Skip this occurrence",
                                "Importance…", "Move to list…", "Assign…", "Won't do", "Copy link"])
    box = box_of(menu)
    assert box["x"] == 0 and abs(box["y"] + box["height"] - 844) < 1, box
    assert box["width"] == 390
    # Its groups: Edit…, its time, where it is and who has it, what ends it, its link.
    expect(menu.locator(".task-menu-sep")).to_have_count(4)
    assert menu.evaluate("m => [...m.children].slice(1).map(c => c.matches('hr') ? '-' : c.matches('.task-menu-row') ? 'row' : c.textContent)") == [
        "Edit…", "-", "row", "Due date…", "Skip this occurrence", "-", "Importance…", "Move to list…", "Assign…", "-", "Won't do",
        "-", "Copy link"]
    # The start dates are one line, each a finger's size, inside the sheet.
    row = menu.locator(".task-menu-row")
    expect(row.locator(".task-menu-row-label")).to_have_text("Start")
    boxes = [box_of(b) for b in row.get_by_role("menuitem").all()]
    assert len({b["y"] for b in boxes}) == 1, boxes
    assert all(b["height"] >= 36 and b["x"] >= 0 and b["x"] + b["width"] <= 390 for b in boxes), boxes
    # A task with a start date has Unplan there too, still on that line.
    phone.touchscreen.tap(200, 100)
    row = open_menu(phone, "Water plants").locator(".task-menu-row")
    expect(row.get_by_role("menuitem")).to_have_text(["Today", "Tomorrow", "Pick…", "Unplan"])
    boxes = [box_of(b) for b in row.get_by_role("menuitem").all()]
    assert len({b["y"] for b in boxes}) == 1 and boxes[-1]["x"] + boxes[-1]["width"] <= 390, boxes
    # On a narrow phone too.
    phone.set_viewport_size({"width": 360, "height": 800})
    boxes = [box_of(b) for b in row.get_by_role("menuitem").all()]
    assert len({b["y"] for b in boxes}) == 1 and boxes[-1]["x"] + boxes[-1]["width"] <= 360, boxes
    phone.set_viewport_size({"width": 390, "height": 844})
    menu = phone.locator(".task-menu")
    # Tapping outside (the backdrop) closes it without doing anything.
    phone.touchscreen.tap(200, 100)
    expect(menu).to_have_count(0)
    expect(phone.locator("#task-edit-modal")).to_be_hidden()


def test_menu_plan_and_unplan(phone):
    open_menu(phone, "Weekly review").get_by_role("menuitem", name="Start tomorrow").tap()
    wait_until(phone, lambda: tasks_by_title(phone)["Weekly review"]["start_date"] == day(1))
    # The card has it too: the menu goes by what the page holds, not the server.
    expect(card(phone, "Weekly review").locator(".task-start-info")).to_contain_text("Tomorrow")
    menu = open_menu(phone, "Weekly review")
    menu.get_by_role("menuitem", name="Unplan").tap()
    wait_until(phone, lambda: tasks_by_title(phone)["Weekly review"]["start_date"] is None)
    phone.locator(".task-undo-btn").tap()
    wait_until(phone, lambda: tasks_by_title(phone)["Weekly review"]["start_date"] == day(1))


def test_menu_pick_date_opens_picker(phone):
    open_menu(phone, "Water plants").get_by_role("menuitem", name="Pick start date…").tap()
    picker = phone.locator(".tasks-datepicker")
    expect(picker).to_be_visible()
    pick_day(picker, day(3))
    wait_until(phone, lambda: tasks_by_title(phone)["Water plants"]["start_date"] == day(3))


def test_menu_due_date_opens_picker(phone):
    # A card without a due date shows no ⏰ to tap: the menu has it.
    assert tasks_by_title(phone)["Water plants"]["due_date"] is None
    open_menu(phone, "Water plants").get_by_role("menuitem", name="Due date…").tap()
    picker = phone.locator(".tasks-datepicker")
    expect(picker).to_be_visible()
    pick_day(picker, day(4))
    wait_until(phone, lambda: tasks_by_title(phone)["Water plants"]["due_date"] == day(4))
    assert tasks_by_title(phone)["Water plants"]["start_date"] == day(0)      # the start stays
    expect(card(phone, "Water plants").locator(".task-due")).not_to_contain_class("task-date-empty")
    # A task that repeats has it too, with what its time group holds.
    menu = open_menu(phone, "Weekly review")
    expect(menu.get_by_role("menuitem", name="Due date…")).to_be_visible()


def test_menu_skip_and_wont_do(phone):
    open_menu(phone, "Weekly review").get_by_role("menuitem", name="Skip this occurrence").tap()
    # The series continues: a new instance with a later due date replaces it.
    wait_until(phone, lambda: tasks_by_title(phone).get("Weekly review", {}).get("due_date") == day(9))
    open_menu(phone, "Water plants").get_by_role("menuitem", name="Won't do").tap()
    wait_until(phone, lambda: "Water plants" not in tasks_by_title(phone))


def test_completed_task_menu(phone):
    t = tasks_by_title(phone)["Water plants"]
    phone.request.put(f"/api/tasks/{t['id']}", data={"completed": True})
    phone.reload()
    open_tab(phone, "closed")
    menu = open_menu(phone, "Water plants")
    expect(menu.get_by_role("menuitem")).to_have_text(["Edit…", "Reopen", "Delete for good…", "Copy link"])
    expect(menu.locator(".task-menu-sep")).to_have_count(2)
    menu.get_by_role("menuitem", name="Reopen").tap()
    wait_until(phone, lambda: "Water plants" in tasks_by_title(phone))



# ── Selection mode (a long press) ────────────────────────────────────────────


@pytest.fixture()
def selecting(new_page, wiki):
    """A phone tasks on Open (newest first: Saw, Glue, Nuts, Bolts) in
    selection mode, started by a long press on Saw. All tasks has a Today
    (a tab to go to)."""
    pg = new_page(**TOUCH_PHONE)
    today_tabs(pg)
    for title in ("Bolts", "Nuts", "Glue", "Saw"):
        pg.request.post("/api/tasks", data={"title": title})
    pg.goto("/tasks?view=open&group=none")
    touch_drag(pg, card(pg, "Saw"), card(pg, "Saw"))
    expect(pg.locator(".tasks-app")).to_contain_class("tasks-selecting")
    return pg


def selected(page):
    return page.locator(".task-item.task-selected .task-title").all_inner_texts()


def test_select_mode_taps_toggle_cards(selecting):
    pg = selecting
    bar = pg.locator("#task-selbar")
    expect(bar.locator(".tasks-selbar-count")).to_have_text("1 selected")
    expect(pg.locator(".action-buttons")).to_be_hidden()        # the bar takes the tab bar's place
    box = box_of(bar)
    assert box["x"] == 0 and box["width"] == 390 and abs(box["y"] + box["height"] - 844) < 1, box
    card(pg, "Nuts").locator(".task-title").tap()
    card(pg, "Bolts").locator(".task-checkbox").tap()            # the checkbox selects, not completes
    assert selected(pg) == ["Saw", "Nuts", "Bolts"]
    expect(bar.locator(".tasks-selbar-count")).to_have_text("3 selected")
    card(pg, "Saw").locator(".task-title").tap()                 # a second tap drops it, no editor
    assert selected(pg) == ["Nuts", "Bolts"]
    expect(pg.locator("#task-edit-modal")).to_be_hidden()
    assert all(t["closed_at"] is None for t in tasks_by_title(pg).values())
    card(pg, "Nuts").locator(".task-title").tap()
    card(pg, "Bolts").locator(".task-title").tap()
    expect(bar.locator(".tasks-selbar-count")).to_have_text("Tap tasks to select")
    expect(bar.locator("[data-sel='tag']")).to_be_disabled()
    bar.locator("[data-sel='all']").tap()
    expect(bar.locator(".tasks-selbar-count")).to_have_text("4 selected")


def test_select_mode_bar_fits_every_action(team15b_mate, selecting, wiki):
    # Every action at once (a list to move to, something to unplan): the
    # buttons stay inside the bar, whole and finger-sized, on a phone.
    pg = selecting
    make_list(pg, "shop")
    for t in tasks_by_title(pg).values():
        pg.request.put(f"/api/tasks/{t['id']}", data={"start_date": date.today().isoformat()})
    pg.reload()
    touch_drag(pg, card(pg, "Saw"), card(pg, "Saw"))
    expect(pg.locator(".tasks-app")).to_contain_class("tasks-selecting")
    bar = pg.locator("#task-selbar")
    pg.locator("#task-selbar [data-sel='all']").tap()
    buttons = bar.locator(".tasks-selbar-actions .btn")
    expect(buttons).to_have_text(["Tag…", "List…", "Assign…", "Today", "Unplan", "Done", "Won't do"])
    assert pg.evaluate("document.documentElement.scrollWidth") <= 390
    box = box_of(bar)
    assert box["x"] == 0 and box["width"] == 390 and abs(box["y"] + box["height"] - 844) < 1, box
    for b in buttons.all():
        bb = box_of(b)
        assert bb["x"] >= 0 and bb["x"] + bb["width"] <= 390 and bb["height"] >= 44, (b.inner_text(), bb)
        assert b.evaluate("el => el.scrollWidth <= el.clientWidth"), b.inner_text()
    # The last card stays reachable above the bar.
    last = pg.locator(".task-item").last
    last.scroll_into_view_if_needed()
    lb = box_of(last)
    assert lb["y"] + lb["height"] <= box_of(bar)["y"] + 1, (lb, box_of(bar))


def test_select_mode_has_no_swipes_or_drags(selecting):
    pg = selecting
    touch_drag(pg, card(pg, "Bolts"), card(pg, "Saw"))
    pg.wait_for_timeout(200)
    expect(pg.locator(".task-drag-chip")).to_have_count(0)
    expect(pg.locator(".task-item .task-title")).to_have_text(["Saw", "Glue", "Nuts", "Bolts"])
    assert sorted(tasks_by_title(pg), key=lambda t: tasks_by_title(pg)[t]["sort_order"]) == ["Saw", "Glue", "Nuts", "Bolts"]


def test_select_mode_tag_keeps_the_mode(selecting):
    pg = selecting
    card(pg, "Glue").locator(".task-title").tap()
    pg.locator("#task-selbar [data-sel='tag']").tap()
    inp = pg.locator("#bulk-tag-input")
    expect(inp).to_be_focused()                  # no rows to tick: the field takes the keyboard
    inp.fill("shop")
    pg.locator(".bulk-tag-modal").get_by_role("button", name="Apply").tap()
    wait_until(pg, lambda: tasks_by_title(pg)["Glue"]["tags"] == ["shop"])
    assert tasks_by_title(pg)["Saw"]["tags"] == ["shop"]
    expect(pg.locator(".tasks-app")).to_contain_class("tasks-selecting")
    assert selected(pg) == ["Saw", "Glue"]


def test_select_mode_done_ends_it(selecting):
    pg = selecting
    card(pg, "Glue").locator(".task-title").tap()
    pg.locator("#task-selbar [data-sel='done']").tap()
    expect(pg.locator(".task-undo-toast")).to_contain_text("2 tasks completed")
    expect(pg.locator(".tasks-app")).not_to_contain_class("tasks-selecting")
    expect(pg.locator("#task-selbar")).to_be_hidden()
    expect(pg.locator(".action-buttons")).to_be_visible()
    expect(pg.locator(".task-item:not(.task-completing) .task-title")).to_have_text(["Nuts", "Bolts"])
    expect(pg.locator(".task-item.task-completing")).to_have_count(2)
    # Taps are taps again: the first selects, the second opens the editor.
    card(pg, "Nuts").locator(".task-title").tap()
    card(pg, "Nuts").locator(".task-title").tap()
    expect(pg.locator("#task-edit-modal")).to_be_visible()


@pytest.mark.parametrize("how", ["close", "back", "tab"])
def test_select_mode_ends(selecting, how):
    pg = selecting
    card(pg, "Glue").locator(".task-title").tap()
    if how == "close":
        pg.locator("#task-selbar [data-sel='clear']").tap()
    elif how == "back":
        pg.go_back()                             # a phone's back gesture: leaves the mode, not the page
    else:
        open_tab(pg, "focus")
    expect(pg.locator(".tasks-app")).not_to_contain_class("tasks-selecting")
    expect(pg.locator("#task-selbar")).to_be_hidden()
    assert pg.url.endswith("/tasks?view=open&group=none")
    assert selected(pg) == []
    # The mode's history entry goes with it: back is back to the page before.
    wait_until(pg, lambda: pg.evaluate("history.state?.tasksSelect === undefined"))


def test_desktop_click_selects_does_not_edit(page, wiki):
    page.request.post("/api/tasks", data={"title": "Water plants"})
    wiki.write("main/tasks", "# Tasks\n\n[[tasks:]]\n")
    page.goto("/page/main/tasks?view=open&group=none")
    card(page, "Water plants").locator(".task-content").click()
    expect(card(page, "Water plants")).to_contain_class("task-selected")
    expect(page.locator("#task-edit-modal")).to_be_hidden()


def test_desktop_menu_popover_and_keyboard(page, wiki):
    # With a mouse ⋯ is always shown; right-click (or the menu key, or
    # Shift+F10 on the selected card) opens the menu as a popover too.
    page.request.post("/api/tasks", data={"title": "Water plants", "start_date": day(3)})
    wiki.write("main/tasks", "# Tasks\n\n[[tasks:]]\n")
    page.goto("/page/main/tasks?view=open&group=none")
    page.mouse.move(0, 0)
    expect(card(page, "Water plants").locator(".task-menu-btn")).to_be_visible()
    title = card(page, "Water plants").locator(".task-title")
    tb = box_of(title)
    page.mouse.click(tb["x"] + 5, tb["y"] + 5, button="right")
    menu = page.locator(".task-menu")
    # A popover at the pointer, not a bottom sheet.
    mb = box_of(menu)
    assert abs(mb["x"] - (tb["x"] + 5)) < 6 and mb["width"] < 400
    expect(menu.get_by_role("menuitem").first).to_be_focused()
    # A key that does the same is named beside the row, and is no part of its name.
    after = "b => getComputedStyle(b, '::after').content"
    assert '"Enter"' in menu.get_by_role("menuitem", name="Edit…", exact=True).evaluate(after)
    assert '"Del"' in menu.get_by_role("menuitem", name="Won't do", exact=True).evaluate(after)
    assert menu.get_by_role("menuitem", name="Copy link", exact=True).evaluate(after) == "none"
    # Down and up go line by line, the start dates being one line; right and left along it.
    page.keyboard.press("ArrowUp")
    expect(menu.get_by_role("menuitem", name="Copy link")).to_be_focused()     # the last row
    page.keyboard.press("ArrowDown")
    expect(menu.get_by_role("menuitem", name="Edit…")).to_be_focused()
    page.keyboard.press("ArrowDown")
    expect(menu.get_by_role("menuitem", name="Start today")).to_be_focused()
    page.keyboard.press("ArrowRight")
    expect(menu.get_by_role("menuitem", name="Start tomorrow")).to_be_focused()
    page.keyboard.press("ArrowDown")
    expect(menu.get_by_role("menuitem", name="Due date…")).to_be_focused()
    page.keyboard.press("ArrowUp")
    expect(menu.get_by_role("menuitem", name="Start today")).to_be_focused()
    page.keyboard.press("ArrowLeft")
    expect(menu.get_by_role("menuitem", name="Unplan")).to_be_focused()
    page.keyboard.press("ArrowRight")
    expect(menu.get_by_role("menuitem", name="Start today")).to_have_attribute("title", "Start today (f)")
    # The row, Unplan included, and its label fit the popover: nothing wraps or sticks out.
    expect(menu.locator(".task-menu-row").get_by_role("menuitem")).to_have_text(["Today", "Tomorrow", "Pick…", "Unplan"])
    row, mbox = box_of(menu.locator(".task-menu-row")), box_of(menu)
    assert row["x"] >= mbox["x"] and row["x"] + row["width"] <= mbox["x"] + mbox["width"] and row["height"] < 40, (row, mbox)
    page.keyboard.press("Enter")
    expect(menu).to_have_count(0)
    expect(page.locator("#task-edit-modal")).to_be_hidden()   # tasks keys stayed out
    wait_until(page, lambda: tasks_by_title(page)["Water plants"]["start_date"] == day(0))
    # Keyboard: Shift+F10 on the selected card; Esc closes.
    expect(card(page, "Water plants")).to_have_class(re.compile(r"\btask-selected\b"))
    page.keyboard.press("Shift+F10")
    expect(menu.locator(".task-menu-title")).to_have_text("Water plants")
    page.keyboard.press("Escape")
    expect(page.locator(".task-menu")).to_have_count(0)
    page.keyboard.press("ContextMenu")
    expect(menu).to_be_visible()


# ── Edit modal on small screens ──────────────────────────────────────────────
# Regression: the modal was centred with a transform and had overflow:visible,
# so on a phone (content ~1270px, screen 844px) everything below the fold —
# including Save — was unreachable: the fixed dialog could not be scrolled.

def open_editor(page, title="Weekly review"):
    card(page, title).locator(".task-title").tap()     # selects
    card(page, title).locator(".task-title").tap()     # opens
    modal = page.locator("#task-edit-modal")
    expect(modal).to_be_visible()
    return modal


def in_viewport(page, locator) -> bool:
    box = box_of(locator)
    vp = page.viewport_size
    return box["y"] >= 0 and box["y"] + box["height"] <= vp["height"] + 0.5


def test_edit_modal_save_reachable_on_phone(new_page, wiki):
    # A short window (e.g. phone with the keyboard open): the form must scroll.
    phone = new_page(viewport={"width": 360, "height": 460}, has_touch=True, is_mobile=True)
    phone.request.post("/api/tasks", data={"title": "Weekly review", "rec_type": "weekly"})
    wiki.write("main/tasks", "# Tasks\n\n[[tasks:]]\n")
    phone.goto("/page/main/tasks?view=open&group=none")
    modal = open_editor(phone)
    save = modal.get_by_role("button", name="Save")
    # The action bar sticks to the bottom: Save is on screen without scrolling.
    assert in_viewport(phone, save)
    # And the rest of the form scrolls into reach inside the dialog.
    assert modal.evaluate("d => d.scrollHeight > d.clientHeight && getComputedStyle(d).overflowY === 'auto'")
    last_field = modal.locator("#task-edit-rec-type")
    last_field.scroll_into_view_if_needed()
    assert in_viewport(phone, last_field)
    assert in_viewport(phone, save)
    # Saving from the bottom works.
    modal.locator("#task-edit-title").fill("Weekly review (edited)")
    save.tap()
    expect(modal).to_be_hidden()
    wait_until(phone, lambda: "Weekly review (edited)" in tasks_by_title(phone))


def test_edit_modal_is_full_screen_on_phone(phone):
    box = box_of(open_editor(phone))
    assert box["x"] == 0 and box["y"] == 0 and box["width"] == 390 and abs(box["height"] - 844) < 1


def test_a_tag_typed_on_a_phone_keyboard_becomes_a_chip(team15b_mate, phone):
    # A phone keyboard types with input events, no keys, and its action key
    # in a form was Next (Chrome on Android): it moved on to the next field
    # without an Enter, and "garden" stayed text instead of a tag. The key is
    # an Enter now, and leaving the field makes the typed tag a chip.
    modal = open_editor(phone)
    tags = modal.locator("#task-edit-tags")
    expect(tags).to_have_attribute("enterkeyhint", "enter")
    tags.tap()
    phone.keyboard.insert_text("garden")
    modal.locator("#task-edit-title").focus()      # what Next does
    expect(modal.locator(".task-field:has(#task-edit-tags) .tag-chip-label")).to_have_text(["#garden"])
    # A task of tester's Inbox is private, and so tester's: the assignee
    # field names them (test_task_assignee.py), apart from the tags.
    expect(modal.locator(".task-field-assignee .tag-chip-label")).to_have_text([f"@{settings.TEST_USER}"])
    expect(tags).to_have_value("")
    modal.get_by_role("button", name="Save").tap()
    wait_until(phone, lambda: tasks_by_title(phone)["Weekly review"].get("tags") == ["garden"])


def test_edit_modal_inputs_do_not_trigger_ios_zoom(phone):
    # iOS Safari zooms the page when focusing an input with font-size < 16px.
    modal = open_editor(phone)
    sizes = modal.evaluate("""d => [...d.querySelectorAll('input:not([type=checkbox]):not([type=hidden]), textarea, select')]
        .filter(el => el.offsetParent).map(el => parseFloat(getComputedStyle(el).fontSize))""")
    assert sizes and min(sizes) >= 16, sizes


def test_date_picker_in_modal_stays_on_screen(phone):
    modal = open_editor(phone)
    trigger = modal.locator(".date-trigger").first
    trigger.scroll_into_view_if_needed()
    trigger.tap()
    picker = phone.locator(".tasks-datepicker")
    expect(picker).to_be_visible()
    assert in_viewport(phone, picker)
    tb, pb = box_of(trigger), box_of(picker)
    # Right next to its trigger (below it, or above when there's no room).
    assert abs(pb["y"] - (tb["y"] + tb["height"] + 4)) < 2 or abs(pb["y"] + pb["height"] + 4 - tb["y"]) < 2


def test_edit_modal_scrolls_on_short_desktop_window(new_page, wiki):
    pg = new_page(viewport={"width": 1280, "height": 560})
    pg.request.post("/api/tasks", data={"title": "Weekly review", "rec_type": "weekly"})
    wiki.write("main/tasks", "# Tasks\n\n[[tasks:]]\n")
    pg.goto("/page/main/tasks?view=open&group=none")
    c = card(pg, "Weekly review")
    c.dblclick(position={"x": box_of(c)["width"] * 0.6, "y": 12})   # empty space in the card
    modal = pg.locator("#task-edit-modal")
    expect(modal).to_be_visible()
    assert in_viewport(pg, modal.get_by_role("button", name="Save"))
    box = box_of(modal)
    assert box["y"] >= 0 and box["y"] + box["height"] <= 560
    # Centred horizontally, not full-screen.
    assert abs(box["x"] + box["width"] / 2 - 640) < 2 and box["width"] < 1280


# Regression: the ⏰/📅 chips sit at the right edge of a card, and the picker
# opened left-aligned at the chip, so on a phone most of it was off-screen.
@pytest.mark.parametrize("field", ["due_date", "start_date"])
def test_card_date_picker_fits_on_phone(phone, field):
    # A card has a chip only for a date it has (touch has no hover for the
    # empty ones).
    title = "Water plants" if field == "start_date" else "Weekly review"
    chip = card(phone, title).locator(f".task-clickable-date[data-field='{field}']")
    still(phone)
    chip.tap()
    picker = phone.locator(".tasks-datepicker")
    expect(picker).to_be_visible()
    still(phone)
    pb, cb = box_of(picker), box_of(chip)
    assert pb["x"] >= 0 and pb["x"] + pb["width"] <= 390, pb
    assert pb["y"] >= 0 and pb["y"] + pb["height"] <= 844, pb
    assert pb["y"] >= cb["y"] + cb["height"] or pb["y"] + pb["height"] <= cb["y"]  # not covering the chip
    pick_day(picker, day(4))
    wait_until(phone, lambda: tasks_by_title(phone)[title][field] == day(4))


def test_edit_modal_fields_have_no_dead_space_on_phone(phone):
    # Regression: stacked in a column, each field kept a 7rem flex-basis as its
    # height, leaving large empty gaps between the fields. Each of the small
    # fields is a box one control tall.
    modal = open_editor(phone)
    heights = modal.evaluate("""d => [...d.querySelectorAll('.task-props .task-prop')].filter(f => f.offsetParent)
        .map(f => [f.textContent.trim().slice(0, 20), f.getBoundingClientRect().height])""")
    assert len(heights) >= 5 and all(h <= 48 for _, h in heights), heights


# Regression: the picker's size was measured before the calendar was drawn
# (height ~0), so the "no room below → open above" flip never happened and a
# chip near the bottom of the screen opened a picker running off the bottom.
def _open_chip_picker_at_bottom(page, field="start_date"):
    c = card(page, "Water plants")
    # Push the list down until the card sits at the bottom of the screen.
    c.evaluate("el => { const gap = innerHeight - el.getBoundingClientRect().bottom - 8;"
               " document.querySelector('.tasks-app').style.marginTop = gap + 'px'; }")
    chip = c.locator(f".task-clickable-date[data-field='{field}']")
    # Not tap(): Playwright would scroll the page (content follows the card,
    # e.g. the Sorted heading) and the card would leave the bottom edge.
    chip.dispatch_event("click")
    picker = page.locator(".tasks-datepicker")
    expect(picker).to_be_visible()
    return chip, picker


def test_card_date_picker_opens_upward_near_bottom(phone):
    chip, picker = _open_chip_picker_at_bottom(phone)
    cb, pb = box_of(chip), box_of(picker)
    assert cb["y"] > 844 - 300, cb          # the chip really is near the bottom
    assert pb["y"] + pb["height"] <= cb["y"], (pb, cb)   # opened above it
    assert in_viewport(phone, picker)
    # Paging through months (5- vs 6-week months) keeps it on screen.
    for _ in range(6):
        picker.locator(".dp-nav").last.tap()
        assert in_viewport(phone, picker)


def test_date_picker_pinned_on_screen_when_it_fits_nowhere(new_page, wiki):
    # Landscape phone: 390px tall — no room above or below a mid-screen chip.
    pg = new_page(viewport={"width": 844, "height": 390}, has_touch=True, is_mobile=True)
    pg.request.post("/api/tasks", data={"title": "Water plants", "start_date": day(0)})
    wiki.write("main/tasks", "# Tasks\n\n[[tasks:]]\n")
    pg.goto("/page/main/tasks?view=open&group=none")
    c = card(pg, "Water plants")
    c.evaluate("el => { document.body.style.paddingBottom = '100vh'; el.scrollIntoView({block: 'center'}); }")
    c.locator(".task-clickable-date[data-field='start_date']").tap()
    picker = pg.locator(".tasks-datepicker")
    expect(picker).to_be_visible()
    assert in_viewport(pg, picker), box_of(picker)


def test_edit_modal_is_compact_on_phone(phone):
    # Small fields share lines on a phone instead of one full-width row each,
    # so the whole form of a recurring task fits on a 390×844 screen.
    modal = open_editor(phone)
    assert modal.evaluate("d => d.scrollHeight <= d.clientHeight"), \
        modal.evaluate("d => [d.scrollHeight, d.clientHeight]")
    def top(sel):
        return box_of(modal.locator(sel))["y"]
    # The List (signed in, the Inbox's 🔒 at least) and Due share a line,
    # Start and Importance the next.
    assert abs(top(".task-prop-list") - top(".task-prop:has([data-date-trigger='task-edit-due'])")) <= 1.5
    assert abs(top(".task-prop:has([data-date-trigger='task-edit-start'])") - top(".task-prop:has(#task-edit-importance)")) <= 1.5
    assert abs(top(".task-prop:has(#task-edit-rec-type)") - top(".task-prop:has(#task-edit-rec-interval)")) <= 1.5
    # The action bar sits at the bottom edge, within thumb reach.
    save = box_of(modal.get_by_role("button", name="Save"))
    assert save["y"] + save["height"] > 844 - 60, save


# ── Touch drag ───────────────────────────────────────────────────────────────
# Phones never fire HTML5 drag events; a long press picks the card up instead.
# Playwright has no touch-move API, so the gestures go through CDP.

def touch_drag(page, source, target, *, hold_ms=450, steps=8, release=True, at=0.5):
    """Long-press the centre of `source`, move to `target` (`at`: how far down
    it, 0.25 its upper half, 0.75 its lower one), lift."""
    cdp = page.context.new_cdp_session(page)
    s, t = box_of(source), box_of(target)
    x0, y0 = s["x"] + s["width"] / 2, s["y"] + s["height"] / 2
    x1, y1 = t["x"] + t["width"] / 2, t["y"] + t["height"] * at

    def send(kind, points):
        cdp.send("Input.dispatchTouchEvent", {"type": kind, "touchPoints": points})

    move = lambda i: {"x": x0 + (x1 - x0) * i / steps, "y": y0 + (y1 - y0) * i / steps}  # noqa: E731
    if hold_ms < LONG_PRESS_MS:     # a quick move: not held, however busy the machine
        quick_touch(page, cdp, (x0, y0), (move(1)["x"], move(1)["y"]))
        page.wait_for_timeout(16)
        first = 2
    else:
        send("touchStart", [{"x": x0, "y": y0}])
        page.wait_for_timeout(hold_ms)
        first = 1
    for i in range(first, steps + 1):
        send("touchMove", [move(i)])
        page.wait_for_timeout(16)
    if release:
        send("touchEnd", [])
    return send


def test_touch_drag_on_board_sets_start_date(phone):
    open_tab(phone, "plan")
    target = phone.locator(".board-day-divider[data-drop-day]", has_text="Tomorrow")
    touch_drag(phone, card(phone, "Water plants"), target)
    wait_until(phone, lambda: tasks_by_title(phone)["Water plants"]["start_date"] == day(1))
    expect(phone.locator(".task-drag-chip")).to_have_count(0)
    # The drop is not also a tap: the editor stays closed.
    expect(phone.locator("#task-edit-modal")).to_be_hidden()


def test_touch_drop_on_a_header_does_not_fold_it(new_page, wiki):
    # The whole header folds its section on a tap; a drop on it is no tap.
    tall = new_page(viewport={"width": 390, "height": 1400}, has_touch=True, is_mobile=True)
    tall.request.post("/api/tasks", data={"title": "Water plants", "start_date": day(0)})
    tall.request.post("/api/tasks", data={"title": "Loose"})
    wiki.write("main/tasks", "# Tasks\n\n[[tasks:]]\n")
    tall.goto("/page/main/tasks?view=open&group=none")
    open_tab(tall, "plan")
    target = tall.locator(".board-day-divider[data-drop-bucket='unplanned']")
    touch_drag(tall, card(tall, "Water plants"), target)
    wait_until(tall, lambda: tasks_by_title(tall)["Water plants"]["start_date"] is None)
    expect(target).not_to_have_class(re.compile(r"\bboard-day--folded\b"))
    expect(card(tall, "Loose")).to_be_visible()


def test_touch_drag_to_unplanned_clears_start(new_page, wiki):
    tall = new_page(viewport={"width": 390, "height": 1400}, has_touch=True, is_mobile=True)
    tall.request.post("/api/tasks", data={"title": "Water plants", "start_date": day(0)})
    wiki.write("main/tasks", "# Tasks\n\n[[tasks:]]\n")
    tall.goto("/page/main/tasks?view=open&group=none")
    open_tab(tall, "plan")
    target = tall.locator(".board-day-divider[data-drop-bucket='unplanned']")
    touch_drag(tall, card(tall, "Water plants"), target)
    wait_until(tall, lambda: tasks_by_title(tall)["Water plants"]["start_date"] is None)


def test_touch_drag_reorders_all_tab(new_page, wiki):
    pg = new_page(**TOUCH_PHONE)
    ids = [pg.request.post("/api/tasks", data={"title": t}).json()["id"] for t in ("One", "Two", "Three")]
    rank(pg, ids)
    wiki.write("main/tasks", "# Tasks\n\n[[tasks:]]\n")
    pg.goto("/page/main/tasks?view=open&group=none")
    open_tab(pg, "open")
    send = touch_drag(pg, card(pg, "Three"), card(pg, "One"), release=False, at=0.25)
    # Mid-drag: a chip with the title follows the finger, a line marks where
    # it lands (above One: the finger is on its upper half).
    chip = pg.locator(".task-drag-chip")
    expect(chip).to_have_count(1)
    expect(chip).to_have_text("Three")
    expect(card(pg, "One")).to_have_class(re.compile(r"\btask-drop-before\b"))
    # The chip is above the finger and leaves the line in sight: it doesn't
    # cover the gap above One, where the line is.
    one, c = box_of(card(pg, "One")), box_of(chip)
    assert c["y"] + c["height"] <= one["y"] - 4
    line = card(pg, "One").evaluate(
        "el => { const s = getComputedStyle(el, '::before'); return [s.content, s.position] }")
    assert line == ['""', "absolute"]
    send("touchEnd", [])
    expect(pg.locator(".task-item .task-title")).to_have_text(["Three", "One", "Two"])
    wait_until(pg, lambda: [t["title"] for t in sorted(
        pg.request.get("/api/tasks").json(), key=lambda t: t["sort_order"])] == ["Three", "One", "Two"])


def test_touch_drop_in_the_gap_between_cards_lands_at_the_line(new_page, wiki):
    # Regression: in the gap between two cards the finger was over no card,
    # so the line went off as it crossed the gap and a drop there did
    # nothing. Now the line stays on the card it was on, and the drop lands.
    pg = new_page(**TOUCH_PHONE)
    ids = [pg.request.post("/api/tasks", data={"title": t}).json()["id"] for t in ("Alpha", "Bravo", "Charlie")]
    rank(pg, ids)
    wiki.write("main/tasks", "# Tasks\n\n[[tasks:]]\n")
    pg.goto("/page/main/tasks?view=open&group=none")
    open_tab(pg, "open")
    alpha, bravo = box_of(card(pg, "Alpha")), box_of(card(pg, "Bravo"))
    gap = (alpha["y"] + alpha["height"] + bravo["y"]) / 2
    send = touch_drag(pg, card(pg, "Charlie"), card(pg, "Bravo"), release=False,
                      at=(gap - bravo["y"]) / bravo["height"])
    assert pg.evaluate(f"document.elementFromPoint({bravo['x'] + bravo['width'] / 2}, {gap}).id") == "tasks-list"
    expect(card(pg, "Bravo")).to_have_class(re.compile(r"\btask-drop-before\b"))
    send("touchEnd", [])
    expect(pg.locator(".task-item .task-title")).to_have_text(["Alpha", "Charlie", "Bravo"])


def test_touch_drag_reorders_a_plan_day(new_page, wiki):
    pg = new_page(**TOUCH_PHONE)
    ids = [pg.request.post("/api/tasks", data={"title": t, "start_date": day(0)}).json()["id"]
           for t in ("One", "Two", "Three")]
    rank(pg, ids)
    pg.goto("/tasks?view=open&group=day")
    send = touch_drag(pg, card(pg, "Three"), card(pg, "One"), release=False, at=0.25)
    expect(card(pg, "One")).to_have_class(re.compile(r"\btask-drop-before\b"))
    send("touchEnd", [])
    wait_until(pg, lambda: [t["title"] for t in sorted(
        pg.request.get("/api/tasks").json(), key=lambda t: t["sort_order"])] == ["Three", "One", "Two"])


def test_quick_swipe_scrolls_instead_of_dragging(phone):
    # Moving before the long press completes is a scroll, not a pick-up.
    open_tab(phone, "plan")
    target = phone.locator(".board-day-divider[data-drop-day]", has_text="Tomorrow")
    touch_drag(phone, card(phone, "Water plants"), target, hold_ms=0)
    phone.wait_for_timeout(600)
    expect(phone.locator(".task-drag-chip")).to_have_count(0)
    assert tasks_by_title(phone)["Water plants"]["start_date"] == day(0)


def test_long_press_in_place_starts_selection_mode(phone):
    open_tab(phone, "plan")
    c = card(phone, "Water plants")
    touch_drag(phone, c, c)
    expect(phone.locator(".tasks-app")).to_contain_class("tasks-selecting")
    expect(phone.locator("#task-selbar .tasks-selbar-count")).to_have_text("1 selected")
    expect(phone.locator(".task-drag-chip")).to_have_count(0)
    expect(phone.locator("#task-edit-modal")).to_be_hidden()     # not a tap either
    assert tasks_by_title(phone)["Water plants"]["start_date"] == day(0)
    assert selected(phone) == ["Water plants"]
    # The release was no tap: the card stays selected, and the next tap drops it.
    card(phone, "Water plants").locator(".task-title").tap()
    assert selected(phone) == []


def complete_one(page, title="Old chore"):
    t = page.request.post("/api/tasks", data={"title": title}).json()
    page.request.put(f"/api/tasks/{t['id']}", data={"completed": True})
    page.reload()


def test_long_press_where_nothing_drags_starts_selection_mode(phone):
    complete_one(phone)
    open_tab(phone, "closed")
    c = card(phone, "Old chore")
    touch_drag(phone, c, c)
    expect(phone.locator(".tasks-app")).to_contain_class("tasks-selecting")
    assert selected(phone) == ["Old chore"]


def test_long_press_then_move_where_nothing_drags_does_nothing(phone):
    complete_one(phone)
    open_tab(phone, "closed")
    touch_drag(phone, card(phone, "Old chore"), phone.locator(".tasks-header"))
    phone.wait_for_timeout(200)
    expect(phone.locator(".tasks-app")).not_to_contain_class("tasks-selecting")
    expect(phone.locator("#task-selbar")).to_be_hidden()


def test_a_sideways_move_where_nothing_swipes_is_no_long_press(phone):
    """A finger that moves sideways on a card with nothing to swipe (a closed
    task) before the long press is up has moved: the card is not held, and
    no selection starts while it rests there."""
    complete_one(phone)
    open_tab(phone, "closed")
    box = box_of(card(phone, "Old chore"))
    x, y = box["x"] + box["width"] / 2, box["y"] + box["height"] / 2
    cdp = phone.context.new_cdp_session(phone)

    def send(kind, points):
        cdp.send("Input.dispatchTouchEvent", {"type": kind, "touchPoints": points})

    send("touchStart", [{"x": x, "y": y}])
    for i in range(1, 5):
        send("touchMove", [{"x": x + 10 * i, "y": y}])
        phone.wait_for_timeout(16)
    phone.wait_for_timeout(600)                     # past the long press, the finger still down
    expect(phone.locator(".tasks-app")).not_to_contain_class("tasks-selecting")
    send("touchEnd", [])
    expect(phone.locator("#task-selbar")).to_be_hidden()


def test_touch_press_turns_off_native_drag(new_page, wiki):
    # Phone browsers start their own HTML5 drag on a long press of a
    # draggable="true" element, which cancelled the touch drag mid-gesture:
    # the first drop of an unselected card was lost. Under a finger a card is
    # not natively draggable; a mouse press makes it draggable again.
    pg = new_page(**TOUCH_PHONE)
    ids = [pg.request.post("/api/tasks", data={"title": t}).json()["id"] for t in ("One", "Two")]
    rank(pg, ids)
    wiki.write("main/tasks", "# Tasks\n\n[[tasks:]]\n")
    pg.goto("/page/main/tasks?view=open&group=none")
    open_tab(pg, "open")
    one = card(pg, "One")
    assert one.evaluate("el => el.draggable")
    send = touch_drag(pg, card(pg, "Two"), one, release=False, at=0.25)
    assert not pg.locator("#tasks-list .task-dragging").evaluate("el => el.draggable")
    # Picking a card up selects it (visible feedback, as with a mouse press).
    expect(pg.locator("#tasks-list .task-dragging")).to_have_class(re.compile(r"\btask-selected\b"))
    send("touchEnd", [])
    expect(pg.locator(".task-item .task-title")).to_have_text(["Two", "One"])
    card(pg, "Two").dispatch_event("pointerdown", {"pointerType": "mouse", "bubbles": True})
    assert card(pg, "Two").evaluate("el => el.draggable")


def test_touch_drag_reorders_focus(new_page, wiki):
    pg = new_page(**TOUCH_PHONE)
    for t in ("Alpha", "Bravo", "Charlie"):
        pg.request.post("/api/tasks", data={"title": t, "start_date": day(0)})
    wiki.write("main/tasks", "# Tasks\n\n[[tasks:]]\n")
    pg.goto("/tasks?view=today")
    order = lambda: sorted(tasks_by_title(pg), key=lambda t: tasks_by_title(pg)[t]["sort_order"])
    assert order() == ["Charlie", "Bravo", "Alpha"]
    # Onto Alpha's lower half: after it.
    touch_drag(pg, card(pg, "Charlie"), card(pg, "Alpha"), at=0.75)
    wait_until(pg, lambda: order() == ["Bravo", "Alpha", "Charlie"])
    expect(pg.locator(".task-item .task-title")).to_have_text(["Bravo", "Alpha", "Charlie"])


def test_tap_outside_only_closes_the_card_date_picker(phone):
    # Regression: the picker closed on mousedown, which touch fires only with
    # the click, so the same tap also opened the card under the finger.
    card(phone, "Water plants").locator(".task-clickable-date[data-field='start_date']").tap()
    picker = phone.locator(".tasks-datepicker")
    expect(picker).to_be_visible()
    card(phone, "Weekly review").locator(".task-title").tap()
    expect(picker).to_have_count(0)
    expect(phone.locator("#task-edit-modal")).to_be_hidden()
    # The next taps work normally again: select, then open.
    card(phone, "Weekly review").locator(".task-title").tap()
    expect(card(phone, "Weekly review")).to_contain_class("task-selected")
    card(phone, "Weekly review").locator(".task-title").tap()
    expect(phone.locator("#task-edit-modal")).to_be_visible()


def test_click_outside_only_closes_the_date_picker(page, wiki):
    # With a mouse too, the click that closes the picker does nothing else:
    # it neither selects another card nor ticks its checkbox.
    page.request.post("/api/tasks", data={"title": "Water plants", "start_date": day(0)})
    page.request.post("/api/tasks", data={"title": "Weekly review"})
    page.goto("/tasks?view=open&group=none")
    chip = card(page, "Water plants").locator(".task-clickable-date[data-field='start_date']")
    picker = page.locator(".tasks-datepicker")
    chip.click()
    expect(picker).to_be_visible()
    other = card(page, "Weekly review")
    other.locator(".task-title").click()
    expect(picker).to_have_count(0)
    expect(other).not_to_have_class(re.compile(r"\btask-selected\b"))
    chip.click()
    expect(picker).to_be_visible()
    other.locator(".task-checkbox input").click()
    expect(picker).to_have_count(0)
    page.wait_for_timeout(300)
    expect(other.locator(".task-checkbox input")).not_to_be_checked()
    assert tasks_by_title(page)["Weekly review"]["closed_at"] is None
    # The next click acts normally again.
    other.locator(".task-title").click()
    expect(other).to_have_class(re.compile(r"\btask-selected\b"))


def test_ticking_a_task_far_down_the_list_keeps_the_list_still(new_page, wiki):
    # On a phone, scrolled down a long list, a tick moves nothing on screen:
    # the ticked card and its neighbours stay where the thumb left them.
    pg = new_page(**TOUCH_PHONE)
    for i in range(40):
        pg.request.post("/api/tasks", data={"title": f"Chore {i:02d}"})
    pg.goto("/tasks?view=open&group=none")
    # A card tapped earlier, now off screen, stays selected: the list drawn
    # again after the tick used to scroll to it.
    card(pg, "Chore 01").locator(".task-title").tap()
    expect(card(pg, "Chore 01")).to_contain_class("task-selected")
    target = card(pg, "Chore 20")
    target.scroll_into_view_if_needed()
    pg.evaluate("window.scrollBy(0, 200)")
    still(pg)
    below = card(pg, "Chore 21")
    before = (box_of(target)["y"], box_of(below)["y"], pg.evaluate("scrollY"))
    target.locator("input[type=checkbox]").tap()
    expect(target).to_contain_class("task-completing")
    wait_until(pg, lambda: tasks_by_title(pg).get("Chore 20") is None)
    still(pg)
    assert (box_of(target)["y"], box_of(below)["y"], pg.evaluate("scrollY")) == before
