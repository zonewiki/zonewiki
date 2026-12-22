"""The modules (switcher and phone tab bar), action buttons (phone and desktop),
status badges on phones, and the compact Plan board."""

import re
import time
from datetime import date

import pytest
from playwright.sync_api import expect

from conftest import SCREENSHOT_DIR, TABLET, TOUCH_PHONE, box_of, list_page, make_list, open_tab, still, wait_until
from editor_driver import page_editor
from test_touch import touch_drag
from tests import layout, settings

# The signed-in TEST_USER's own space: their notes and their Inbox.
OWN = layout.own(settings.TEST_USER)


def _overlap(a, b) -> bool:
    return not (a["x"] + a["width"] <= b["x"] or b["x"] + b["width"] <= a["x"] or
                a["y"] + a["height"] <= b["y"] or b["y"] + b["height"] <= a["y"])


# ── Phone search button ──────────────────────────────────────────────────────
# Search is otherwise Ctrl+P, which a phone doesn't have.

def test_search_button_on_phones(new_page, wiki):
    phone = new_page(**TOUCH_PHONE)
    phone.goto("/page/main/index")
    btn = phone.locator(".action-search")
    expect(btn).to_be_visible()
    box = box_of(btn)
    assert box["width"] >= 44 and box["height"] >= 44
    assert box["x"] + box["width"] > 390 - 40 and box["y"] + box["height"] > 844 - 40  # bottom right


def test_search_button_opens_search_and_steps_aside_while_typing(new_page, wiki):
    phone = new_page(**TOUCH_PHONE)
    phone.goto("/page/main/index")
    phone.locator(".action-search").tap()
    expect(phone.locator("#search-modal")).to_be_visible()
    # The search field has focus (keyboard up), so the button steps aside.
    expect(phone.locator(".action-search")).to_be_hidden()


def test_no_action_buttons_in_editor(new_page, wiki):
    phone = new_page(**TOUCH_PHONE)
    # The keyboard and the visual editor's bar use its room.
    phone.goto("/edit/main/index")
    expect(phone.locator(".action-buttons")).to_be_hidden()


def test_page_end_not_hidden_behind_search_button(new_page, wiki):
    wiki.write("main/long", "# Long\n\n" + "Filler.\n\n" * 60 + "The last line.\n")
    phone = new_page(**TOUCH_PHONE)
    phone.goto("/page/main/long")
    phone.evaluate("scrollTo(0, document.body.scrollHeight)")
    last = box_of(phone.get_by_text("The last line."))
    assert last["y"] + last["height"] <= box_of(phone.locator(".action-search"))["y"]


# ── Phone tab bar ────────────────────────────────────────────────────────────
# The phone's way to the modules: Wiki, Private (the signed-in user's own
# space), Tasks, Notes, then a divider and the desktop's actions: New note,
# New task and Search.

def test_phone_tab_bar_spans_the_bottom_edge(new_page, wiki):
    phone = new_page(**TOUCH_PHONE)
    phone.goto("/page/main/index")
    bar = phone.locator(".action-buttons")
    b = box_of(bar)
    assert b["x"] == 0 and b["width"] == 390 and abs(b["y"] + b["height"] - 844) < 1
    items = bar.locator(".action-module, button")
    expect(items).to_have_text(["Wiki", "Private", "Tasks", "Notes", "Note", "Task", "Search"])
    boxes = [box_of(i) for i in items.all()]
    assert all(x["width"] >= 44 and x["height"] >= 44 for x in boxes)
    assert all(abs(x["y"] - boxes[0]["y"]) < 1 for x in boxes)   # one row
    # Dividers set apart navigation (the modules), the "new" actions and Search.
    # With users the modules are two groups as well: Wiki · Private | Tasks · Notes.
    seps = [box_of(s) for s in bar.locator(".action-sep").all()]
    assert len(seps) == 3
    assert all(s["width"] <= 1.5 and s["height"] >= 20 for s in seps), seps
    for sep, after in zip(seps, (1, 3, 5)):
        assert boxes[after]["x"] + boxes[after]["width"] <= sep["x"] <= boxes[after + 1]["x"], (sep, after)
    # The actions say what they make.
    expect(bar.locator(".action-new-note")).to_have_attribute("aria-label", "New note")
    expect(bar.locator(".action-task")).to_have_attribute("aria-label", "New task")
    # The breadcrumb's switcher shrinks to the logo: the bar has the rest.
    expect(phone.locator(".breadcrumb .module-link[data-module=wiki] svg")).to_be_visible()
    expect(phone.locator(".breadcrumb .module-link[data-module=tasks]")).to_be_hidden()
    for label in phone.locator(".breadcrumb .module-label").all():
        expect(label).to_be_hidden()


def test_phone_tab_bar_marks_and_opens_modules(new_page, wiki):
    phone = new_page(**TOUCH_PHONE)
    phone.goto("/page/main/index")
    tab = lambda m: phone.locator(f".action-buttons .action-module[data-module={m}]")
    expect(tab("wiki")).to_have_attribute("aria-current", "page")
    tab("tasks").tap()
    phone.wait_for_url("**/tasks")
    expect(tab("tasks")).to_have_attribute("aria-current", "page")
    expect(tab("wiki")).not_to_have_attribute("aria-current", "page")
    tab("notes").tap()
    phone.wait_for_url("**/notes")
    expect(tab("notes")).to_have_attribute("aria-current", "page")


def test_no_note_in_a_full_wiki(page, wiki, monkeypatch):
    """storage-max: the note isn't made, and an alert says why."""
    monkeypatch.setattr(settings, "CONFIG_FILE", "storage-max = 10KB\n")
    (wiki.root / layout.uploads()).mkdir(parents=True, exist_ok=True)
    (wiki.root / layout.uploads(layout.MAIN, "big.bin")).write_bytes(b"x" * 20_000)
    page.goto("/page/main/index")
    page.keyboard.press("c")
    page.keyboard.press("n")
    page.locator("#new-note-title").fill("Idea")
    with page.expect_event("dialog") as dialog:
        page.locator("#new-note-title").press("Enter")
    assert "The wiki is full:" in dialog.value.message
    dialog.value.accept()
    expect(page).to_have_url(re.compile(r"/page/main/index$"))


def test_a_note_git_fails_says_so(page, wiki):
    """A commit git refuses (its branch locked): an alert says the note wasn't saved."""
    lock = wiki.branch_lock(layout.own(settings.TEST_USER))   # a new note goes into her own space
    page.goto("/page/main/index")
    page.keyboard.press("c")
    page.keyboard.press("n")
    page.locator("#new-note-title").fill("Idea")
    with page.expect_event("dialog") as dialog:
        page.locator("#new-note-title").press("Enter")
    assert dialog.value.message == "Not saved: Zonewiki couldn\u2019t write the note (its log says why)."
    dialog.value.accept()
    expect(page).to_have_url(re.compile(r"/page/main/index$"))
    lock.unlink()


def test_notes_page_has_a_new_note_button(page, wiki):
    # Also with no notes yet; the note made, the list has it.
    page.goto("/notes")
    expect(page.get_by_text("No entries yet.")).to_be_visible()
    page.locator(".page-header").get_by_role("button", name="New note").click()
    expect(page.locator("#modal")).to_be_visible()
    expect(page.locator("#new-note-title")).to_be_focused()
    page.locator("#new-note-title").fill("Shopping idea")
    page.locator("#new-note-title").press("Enter")
    expect(page).to_have_url(re.compile(rf"/edit/{re.escape(OWN)}/\d{{4}}-\d{{2}}-\d{{2}}_\d{{2}}-\d{{2}}-\d{{2}}_shopping-idea$"))
    page.goto("/notes")
    expect(page.locator(".notes-list li a")).to_have_text(["Shopping idea"])
    expect(page.locator(".page-header").get_by_role("button", name="New note")).to_be_visible()


def test_note_creates_a_quicknote(new_page, wiki):
    phone = new_page(**TOUCH_PHONE)
    # In every module, the wiki too: Note always means a note.
    phone.goto("/page/main/index")
    phone.locator(".action-new-note").tap()
    expect(phone.locator("#modal")).to_be_visible()
    # The title field has focus (keyboard up), so the bar steps aside.
    expect(phone.locator(".action-buttons")).to_be_hidden()
    phone.locator("#new-note-title").fill("Shopping idea")
    phone.locator("#new-note-title").press("Enter")
    expect(phone).to_have_url(re.compile(rf"/edit/{re.escape(OWN)}/\d{{4}}-\d{{2}}-\d{{2}}_\d{{2}}-\d{{2}}-\d{{2}}_shopping-idea$"))
    # The cursor waits under the title, so typing starts the body.
    editor = page_editor(phone)
    expect(editor.locator).to_be_focused()
    assert [editor.caret(), len(editor.text())] == [len("# Shopping idea\n\n")] * 2
    phone.keyboard.type("milk")
    editor.expect_text("# Shopping idea\n\nmilk")


def test_task_adds_a_task_to_your_inbox_from_the_wiki(new_page, wiki):
    phone = new_page(**TOUCH_PHONE)
    list_page(phone, wiki, "main/tasks", "# My tasks\n\n[[tasks: list=task view=today pin=1]]\n")
    phone.goto("/page/main/index")
    phone.locator(".action-task").tap()
    modal = phone.locator(".task-edit-modal[open]")
    expect(modal).to_be_visible()
    expect(modal.locator("select[id^=task-edit-list]")).to_have_value("")         # the Inbox, whatever is pinned
    expect(modal.locator(".task-edit-target")).to_have_text("Adds to your Inbox: only you see it.")
    expect(phone).to_have_url(re.compile(r"/page/main/index$"))   # stays on the page


def test_task_creates_a_task_in_the_tasks(new_page, wiki):
    phone = new_page(**TOUCH_PHONE)
    phone.goto("/tasks")
    phone.locator(".action-task").tap()
    expect(phone.locator(".task-edit-modal[open]")).to_be_visible()


def _phone_with_twelve_due(new_page, width):
    """A phone `width` px wide, signed in (seven tabs), with 12 tasks due:
    the bar, the Tasks tab and its due count."""
    phone = new_page(**{**TOUCH_PHONE, "viewport": {"width": width, "height": 640}})
    for i in range(12):
        phone.request.post("/api/tasks", data={
            "title": f"Task {i}", "due_date": "2020-01-01", "start_date": date.today().isoformat()})
    phone.goto("/page/main/index")
    bar = phone.locator(".action-buttons")
    expect(bar.locator(".module-due")).to_have_text("12")
    return bar, bar.locator(".action-module[data-module=tasks]"), bar.locator(".module-due")


@pytest.mark.parametrize("width", [320, 390])
def test_tasks_tab_counts_stand_beside_the_icon(new_page, wiki, width):
    # Regression: two two-digit counts hung past the narrow Tasks tab, over
    # its neighbour; moved in, they covered the icon. The link shows one
    # number now, what is due, right of the icon and clear of the label;
    # how much is for today is in its tooltip.
    bar, tasks, due = _phone_with_twelve_due(new_page, width)
    expect(bar.locator(".module-focus")).to_be_hidden()
    expect(tasks).to_have_attribute("title", "Tasks: 12 for today · 12 overdue")
    icon, label, d = box_of(tasks.locator("svg")), box_of(tasks.locator(".action-label")), box_of(due)
    assert d["x"] >= icon["x"] + icon["width"], (d, icon)                # beside the icon
    assert not _overlap(d, label), (d, label)
    # The icons stay evenly spaced in a group: the counts take no room from a wider Tasks tab.
    xs = [box_of(bar.locator(f".action-module[data-module={m}] > svg")) for m in ("wiki", "private", "tasks", "notes")]
    centres = [x["x"] + x["width"] / 2 for x in xs]
    assert abs((centres[1] - centres[0]) - (centres[3] - centres[2])) < 1, centres


@pytest.mark.parametrize("width", [320, 390])
def test_a_two_digit_due_count_stays_clear_of_the_next_tabs_icon(new_page, wiki, width):
    # Regression: on a 320px phone, signed in (seven tabs), "12" touched the
    # Notes tab's icon (navigation.md, The phone's tab bar).
    bar, _, due = _phone_with_twelve_due(new_page, width)
    nxt = box_of(bar.locator(".action-module[data-module=tasks] ~ .action-module svg").first)
    d = box_of(due)
    assert d["x"] + d["width"] < nxt["x"], (d, nxt)


def test_tasks_tab_shows_the_due_count(new_page, wiki):
    phone = new_page(**TOUCH_PHONE)
    phone.request.post("/api/tasks", data={"title": "Pay rent", "due_date": date.today().isoformat()})
    phone.goto("/page/main/index")
    due = phone.locator(".action-buttons .module-due")
    expect(due).to_have_text("1")
    expect(due).to_be_visible()
    # Right of the icon; it may reach a little past the tab's edge, clear of
    # the next tab's icon (navigation.md, The phone's tab bar).
    d, icon = box_of(due), box_of(phone.locator(".action-buttons [data-module=tasks] > svg"))
    nxt = box_of(phone.locator(".action-buttons [data-module=tasks] ~ .action-module > svg").first)
    assert icon["x"] + icon["width"] <= d["x"] and d["x"] + d["width"] < nxt["x"], (d, icon, nxt)


def _count_trusted_clicks(phone):
    """From now on, count the clicks the browser itself dispatches
    (isTrusted), wherever they land; kept across a navigation."""
    phone.evaluate("""() => { sessionStorage.trusted = 0;
        document.addEventListener('click', e => { if (e.isTrusted) sessionStorage.trusted++; }, true); }""")


def _touch_tap(phone, locator, below=0):
    """A tap with real touch events, near the bottom edge of `locator`, or
    `below` px under it. The events carry their own times, 50ms apart: a
    busy CI runner can take longer than the bar's 500ms between the two
    calls, and the bar leaves a press that long to the browser."""
    b = box_of(locator)
    y = b["y"] + b["height"] + below if below else b["y"] + b["height"] - 4
    cdp = phone.context.new_cdp_session(phone)
    t = time.time()
    cdp.send("Input.dispatchTouchEvent", {"type": "touchStart", "timestamp": t, "touchPoints": [
        {"x": b["x"] + b["width"] / 2, "y": y}]})
    cdp.send("Input.dispatchTouchEvent", {"type": "touchEnd", "timestamp": t + 0.05, "touchPoints": []})


def test_tab_bar_tap_does_not_leave_its_click_to_the_browser(new_page, wiki):
    # Regression: Firefox for Android (installed app, toolbar scrolled away)
    # sent the click of a tap on the bar to the tasks card under it, which got
    # selected and scrolled into view. The bar acts on the touch and cancels
    # the browser's click, so where the browser would send it doesn't matter.
    phone = new_page(**TOUCH_PHONE)
    for i in range(30):
        phone.request.post("/api/tasks", data={"title": f"Task {i}"})
    phone.goto("/tasks")
    open_tab(phone, "open")
    phone.evaluate("scrollTo(0, 400)")
    _count_trusted_clicks(phone)
    with phone.expect_navigation():
        _touch_tap(phone, phone.locator(".action-module[data-module=notes]"))
    assert phone.url.endswith("/notes")
    assert phone.evaluate("sessionStorage.trusted") == "0"
    phone.goto("/tasks")
    _count_trusted_clicks(phone)
    _touch_tap(phone, phone.locator(".action-new-note"))
    expect(phone.locator("#modal")).to_be_visible()      # opened once, by the touch
    assert phone.evaluate("sessionStorage.trusted") == "0"
    expect(phone.locator(".task-item.task-selected")).to_have_count(0)


def test_tab_bar_takes_taps_below_its_box(new_page, wiki):
    # Regression: Firefox for Android (installed app, toolbar scrolled away)
    # draws the bar lower than it lays it out, so a tap on the strip under
    # the labels landed below the bar's box, on a task list card, which got
    # selected. Here the bar's box is lifted to leave that strip over the
    # cards, as Firefox has it: the tap still goes to the tab above.
    phone = new_page(**TOUCH_PHONE)
    for i in range(30):
        phone.request.post("/api/tasks", data={"title": f"Task {i}"})
    phone.goto("/tasks")
    open_tab(phone, "open")
    phone.evaluate("scrollTo(0, 400)")
    phone.evaluate("document.querySelector('.action-buttons').style.bottom = '40px'")
    tab = phone.locator(".action-module[data-module=notes]")
    b = box_of(tab)
    # The strip is over a card, not over the gap between two: the first card
    # that ends below it is scrolled to have its middle there.
    phone.evaluate("""y => {
      const r = [...document.querySelectorAll('.task-item')].map(c => c.getBoundingClientRect()).find(r => r.bottom > y);
      scrollBy(0, r.top + r.height / 2 - y);
    }""", b["y"] + b["height"] + 20)
    under = phone.evaluate(f"document.elementFromPoint({b['x'] + b['width'] / 2}, {b['y'] + b['height'] + 20}).closest('.task-item') !== null")
    assert under   # a card is what the browser finds there
    with phone.expect_navigation():
        _touch_tap(phone, tab, below=20)
    assert phone.url.endswith("/notes")


# ── Action buttons on desktop ────────────────────────────────────────────────
# At the top right, in line with the breadcrumb: Search (and, while sharing
# mode is on, the Sharing chip before it), the Updates bell and the user's
# button that opens the account menu.
# New notes and tasks come from the keyboard; the bottom bar is the phone's.

def test_top_actions_on_desktop(page, wiki):
    page.goto("/page/main/index")
    expect(page.locator(".action-buttons")).to_be_hidden()
    # Search, the bell and the menu's button: sharing mode, used now and then, takes no room while off.
    expect(page.locator(".top-actions > *")).to_have_count(3)
    assert page.locator(".top-actions > *").evaluate_all("els => els.map(e => e.ariaLabel)") == \
        ["Search", "Updates", f"{settings.TEST_USER}: account menu"]
    buttons = page.locator(".top-actions .top-search")
    crumb = box_of(page.locator(".top-bar > .breadcrumb"))
    vw = page.viewport_size["width"]
    sheet = box_of(page.locator(".page-col"))
    b = box_of(buttons)
    assert abs((b["y"] + b["height"] / 2) - (crumb["y"] + crumb["height"] / 2)) < 2   # in line
    # Search, the one used most, is a labelled pill with its shortcut.
    assert b["width"] > 100
    expect(buttons).to_contain_text("Search")
    expect(buttons.locator("kbd")).to_have_text("Ctrl P")
    # The menu's button after it, in line, the last thing in the row.
    m = box_of(page.locator(".top-actions .top-user"))
    assert b["x"] + b["width"] <= m["x"] and abs((m["y"] + m["height"] / 2) - (b["y"] + b["height"] / 2)) < 2
    assert abs(m["x"] + m["width"] - (sheet["x"] + sheet["width"])) < 2 and m["x"] + m["width"] <= vw
    _clear_of_the_breadcrumb(page, b)
    # While sharing mode is on, the amber Sharing chip comes before it, and
    # the breadcrumb keeps clear of both.
    with page.expect_navigation():
        page.keyboard.press("Shift+S")
    chip = page.locator(".top-actions .top-sharing")
    expect(chip).to_have_text("Sharing")
    c, b = box_of(chip), box_of(buttons)
    assert abs((c["y"] + c["height"] / 2) - (b["y"] + b["height"] / 2)) < 2
    assert c["x"] + c["width"] < b["x"]
    _clear_of_the_breadcrumb(page, c)


def _clear_of_the_breadcrumb(page, box):
    """The breadcrumb's own right end (the backlinks chip) keeps clear of the
    top actions, whose leftmost box is box."""
    crumb = page.locator(".top-bar > .breadcrumb")
    b = box_of(crumb)
    pad = float(crumb.evaluate("el => getComputedStyle(el).paddingRight").rstrip("px"))
    assert b["x"] + b["width"] - pad <= box["x"]


def test_a_phone_has_the_bell_and_the_menus_button_alone_of_the_top_actions(new_page, wiki):
    # Search is in the bar.
    phone = new_page(**TOUCH_PHONE)
    phone.goto("/page/main/index")
    expect(phone.locator(".top-actions > :visible")).to_have_count(2)
    expect(phone.locator(".top-actions .top-updates")).to_be_visible()
    expect(phone.locator(".top-actions .top-user")).to_be_visible()
    expect(phone.locator(".top-search")).to_be_hidden()
    expect(phone.locator(".action-buttons")).to_be_visible()


def test_top_search_and_the_new_note_key(page, wiki):
    page.goto("/page/main/index")
    page.locator(".top-search").click()
    expect(page.locator("#search-modal")).to_be_visible()
    page.keyboard.press("Escape")
    expect(page.locator("#search-modal")).to_be_hidden()
    page.keyboard.press("c")
    page.keyboard.press("n")
    expect(page.locator("#modal")).to_be_visible()


# ── New task: into the Inbox ────────────────────────────────────────────────
# c t makes a task in the Inbox from any page, starting today; no list's
# pin, tags or keep decide anything about it.

def _tags(modal):
    """The Tags field's chips (the assignee field has chips of its own)."""
    return modal.locator(".task-field:has([id^=task-edit-tags]) .tag-chip")


def new_task(page):
    page.keyboard.press("c")
    page.keyboard.press("t")


def _home(page, wiki, embed="[[tasks: list=task view=today pin=1]]"):
    """A pinned list and a page that shows it, and a page without tasks."""
    list_page(page, wiki, "main/tasks", f"# My tasks\n\n{embed}\n")
    wiki.write("main/garden", "# Garden\n\nBeds.\n")


def test_new_task_stays_on_the_page(team15b_mate, page, wiki):
    # A page without a task list app loads a hidden one: the modal opens right
    # there, for a task in the Inbox that starts today (though a list is
    # pinned, and opens on Open); a toast says where the task went.
    _home(page, wiki, "[[tasks: list=task view=open group=none pin=1]]")
    page.goto("/page/main/garden")
    new_task(page)
    modal = page.locator(".task-edit-modal[open]")
    expect(modal).to_be_visible()
    assert page.url.endswith("/page/main/garden")
    expect(modal.locator("select[id^=task-edit-list]")).to_have_value("")
    expect(modal.locator(".task-edit-target")).to_have_text("Adds to your Inbox: only you see it.")
    expect(_tags(modal)).to_have_count(0)
    expect(modal.locator(".tag-chip-yours")).to_have_text("@" + settings.TEST_USER)   # the Inbox's: yours
    expect(modal.locator("[id^=task-edit-start]")).to_have_value(date.today().isoformat())
    modal.locator("[id^=task-edit-title]").fill("Order seeds")
    page.keyboard.press("Enter")
    expect(page.locator(".task-undo-toast")).to_contain_text("Added “Order seeds” to your tasks")
    tasks = page.request.get("/api/tasks").json()
    assert [(t["title"], t.get("list"), t["tags"], t["start_date"]) for t in tasks] == [("Order seeds", None, [], date.today().isoformat())]
    # A second time doesn't load the tasks again.
    page.keyboard.press("c")
    page.keyboard.press("t")
    expect(modal).to_be_visible()
    expect(page.locator(".tasks-app[data-headless]")).to_have_count(1)


def test_new_task_is_the_same_on_every_page(page, wiki):
    # c t presses no list's New task: on My tasks' Open tab, and on a list's own
    # page, it is still a task in the Inbox that starts today. (On a page
    # with My tasks it pressed that list's New task once, and what it made
    # depended on the tab.)
    page.request.post("/api/tasks/lists", data={"name": "shop"})
    today = date.today().isoformat()
    for url, title in (("/tasks?list=mine&view=open", "From my tasks"), ("/tasks?list=shop&view=open", "From the shop list")):
        page.goto(url)
        expect(page.locator(".tasks-app[data-ready]").first).to_be_visible()
        new_task(page)
        modal = page.locator(".task-edit-modal[open]")
        expect(modal.locator("select[id^=task-edit-list]")).to_have_value("")
        expect(modal.locator("[id^=task-edit-start]")).to_have_value(today)
        modal.locator("[id^=task-edit-title]").fill(title)
        page.keyboard.press("Enter")
        expect(modal).to_be_hidden()
        wait_until(page, lambda: any(t["title"] == title for t in page.request.get("/api/tasks").json()))
        made = next(t for t in page.request.get("/api/tasks").json() if t["title"] == title)
        assert (made.get("list"), made["start_date"]) == (None, today)
    # The list's own New task: in the list, and no date on its Open tab.
    page.locator("[id^=task-add-btn]").click()
    modal = page.locator(".task-edit-modal[open]")
    expect(modal.locator("select[id^=task-edit-list]")).to_have_value("shop")
    expect(modal.locator("[id^=task-edit-start]")).to_have_value("")


def test_new_task_falls_back_to_my_tasks(page, wiki):
    # Should the hidden tasks fail to load, My tasks opens with the modal,
    # whose task goes into the Inbox.
    _home(page, wiki)
    page.route("**/api/tasks/headless", lambda route: route.fulfill(status=500, body="no"))
    page.goto("/page/main/garden")
    new_task(page)
    page.wait_for_url(re.compile(r"/tasks\?list=mine(&new=1)?$"))
    modal = page.locator(".task-edit-modal[open]")
    expect(modal).to_be_visible()
    expect(modal.locator("select[id^=task-edit-list]")).to_have_value("")


def test_new_task_on_a_page_that_shows_a_list_goes_to_the_inbox(page, wiki):
    # c t is the same on every page: on one that shows a list (a pinned one
    # too) its task is still the Inbox's; the list's own "New task" adds to the list.
    _home(page, wiki)
    page.goto("/page/main/tasks")
    new_task(page)
    modal = page.locator(".task-edit-modal[open]")
    expect(modal).to_be_visible()
    expect(modal.locator("select[id^=task-edit-list]")).to_have_value("")
    expect(modal.locator(".task-edit-target")).to_have_text("Adds to your Inbox: only you see it.")
    assert page.url.endswith("/page/main/tasks")
    page.keyboard.press("Escape")
    page.locator("#task-add-btn").click()
    expect(modal.locator("select[id^=task-edit-list]")).to_have_value("task")
    expect(modal.locator(".task-edit-target")).to_have_text("Adds to the list task: the main space sees it.")


def test_new_task_on_a_tags_view_has_no_lists_tags_nor_the_views(team15b_mate, page, wiki):
    # A page with a task list (here /tasks filtered by a tag): the modal opens
    # there, for a task in the Inbox, without the view's filter and without
    # what a pinned list gives its new tasks (tags, keep).
    _home(page, wiki, "[[tasks: list=shop keep=1 new=food pin=1]]")
    page.goto("/tasks?tag=garden")
    new_task(page)
    modal = page.locator(".task-edit-modal[open]")
    expect(modal).to_be_visible()
    expect(modal.locator("select[id^=task-edit-list]")).to_have_value("")
    expect(_tags(modal)).to_have_count(0)
    expect(modal.locator(".tag-chip-yours")).to_have_text("@" + settings.TEST_USER)   # the Inbox's: yours
    expect(modal.locator("[id^=task-edit-keep]")).not_to_be_checked()
    expect(modal.locator("[id^=task-edit-start]")).to_have_value(date.today().isoformat())
    assert "/tasks" in page.url


def test_new_task_without_a_home_has_no_tags(team15b_mate, page, wiki):
    wiki.write("main/garden", "# Garden\n")
    page.goto("/page/main/garden")
    page.keyboard.press("c")
    page.keyboard.press("t")
    modal = page.locator(".task-edit-modal[open]")
    expect(modal).to_be_visible()
    assert page.url.endswith("/page/main/garden")
    expect(_tags(modal)).to_have_count(0)
    expect(modal.locator(".tag-chip-yours")).to_have_text("@" + settings.TEST_USER)   # the Inbox's: yours


def test_c_t_in_the_editor_goes_to_the_inbox(team15b_mate, page, wiki):
    # The editor has a hidden tasks: the modal opens right there, for a task
    # in the Inbox.
    _home(page, wiki, "[[tasks: list=work pin=1]]")
    page.goto("/edit/main/garden")
    page_editor(page).blur()
    page.keyboard.press("c")
    page.keyboard.press("t")
    modal = page.locator(".task-edit-modal[open]")
    expect(modal).to_be_visible()
    expect(modal.locator("select[id^=task-edit-list]")).to_have_value("")
    expect(_tags(modal)).to_have_count(0)
    expect(modal.locator(".tag-chip-yours")).to_have_text("@" + settings.TEST_USER)   # the Inbox's: yours
    assert "/edit/main/garden" in page.url


def test_g_t_goes_to_my_tasks(page, wiki):
    _home(page, wiki)
    page.goto("/page/main/garden")
    page.keyboard.press("g")
    page.keyboard.press("t")
    page.wait_for_url(re.compile(r"/tasks\?list=mine$"))
    expect(page.locator("h1")).to_have_text("My tasks")
    # None pinned any more (its redirect to the list not followed: no visit).
    assert page.request.post("/tasks/pin-list", form={"list": "task", "pin": "0"}, max_redirects=0).status == 302
    page.goto("/page/main/garden")
    page.keyboard.press("g")
    page.keyboard.press("t")
    page.wait_for_url(re.compile(r"/tasks\?list=mine$"))    # My tasks still: a pin decides nothing about it



def test_c_n_opens_a_new_note_and_g_n_g_a_go_to_notes_and_all_tasks(page, wiki):
    wiki.write("main/garden", "# Garden\n")
    page.goto("/page/main/garden")
    page.keyboard.press("c")
    page.keyboard.press("n")
    expect(page.locator("#modal")).to_be_visible()
    page.goto("/page/main/garden")
    page.keyboard.press("g")
    page.keyboard.press("n")
    page.wait_for_url("**/notes")
    page.keyboard.press("g")
    page.keyboard.press("a")
    page.wait_for_url(re.compile(r"/tasks$"))


# ── Module switcher on desktop ───────────────────────────────────────────────
# The breadcrumb starts with the modules: Wiki (with the logo), Tasks, Notes
# (with users two pills: Wiki · Private and Tasks · Notes).

def test_desktop_breadcrumb_switches_modules(page, wiki):
    wiki.write("main/garden", "# Garden\n\nBeds.\n")
    page.goto("/page/main/garden")
    switch = page.locator(".breadcrumb .module-switch .module-link")
    expect(switch.locator(".module-label")).to_have_text(["Wiki", "Private", "Tasks", "Notes"])
    expect(switch.nth(0)).to_have_attribute("aria-current", "page")
    # One line with the page title after it.
    boxes = [box_of(m) for m in switch.all()]
    title = box_of(page.locator(".breadcrumb > span", has_text="Garden"))
    assert all(abs(b["y"] - boxes[0]["y"]) < 3 for b in boxes)
    assert boxes[-1]["x"] + boxes[-1]["width"] < title["x"]
    page.locator(".breadcrumb .module-link[data-module=tasks]").click()
    page.wait_for_url("**/tasks")
    expect(page.locator(".breadcrumb .module-link[data-module=tasks]")).to_have_attribute("aria-current", "page")
    page.locator(".breadcrumb .module-link[data-module=notes]").click()
    page.wait_for_url("**/notes")


def test_desktop_switcher_is_set_apart_from_the_trail(page, wiki):
    # The switcher is a control, not a crumb: bordered pill groups, then a
    # thin vertical divider instead of "›" before the pages.
    wiki.write("main/garden", "# Garden\n")
    page.goto("/page/main/garden")
    switch = page.locator(".breadcrumb .module-switch")
    groups = switch.locator(".module-group")   # Wiki · Private, Tasks · Notes
    expect(groups).to_have_count(2)
    assert groups.evaluate_all("els => els.map(el => getComputedStyle(el).borderTopWidth)") == ["1px", "1px"]
    current = switch.locator(".module-link[aria-current]")
    assert current.evaluate("el => getComputedStyle(el).backgroundColor") != "rgba(0, 0, 0, 0)"
    divider = page.locator(".breadcrumb .module-switch + .breadcrumb-sep")
    d = box_of(divider)
    assert d["width"] <= 1.5 and d["height"] >= 10, d
    s, t = box_of(switch), box_of(page.locator(".breadcrumb > span", has_text="Garden"))
    assert s["x"] + s["width"] < d["x"] < t["x"]


def test_desktop_breadcrumb_tasks_link_shows_the_due_count(page, wiki):
    page.request.post("/api/tasks", data={"title": "Overdue", "due_date": "2020-01-01"})
    page.request.post("/api/tasks", data={"title": "Due today", "due_date": date.today().isoformat()})
    page.goto("/page/main/index")
    tasks = page.locator(".breadcrumb .module-link[data-module=tasks]")
    expect(tasks.locator(".module-due")).to_have_text("2")
    expect(tasks.locator(".module-focus")).to_have_text("2")
    expect(tasks).to_have_attribute("title", "Tasks: 2 for today · 1 overdue · 1 due today")


def test_task_counts_are_in_the_page_before_any_script(page, wiki):
    # Regression: the counts came from a fetch after the page had painted, so
    # the Tasks link grew a moment later on every page load (flicker). The
    # server renders them; with scripts off they are there all the same.
    page.request.post("/api/tasks", data={"title": "Pay rent", "due_date": date.today().isoformat()})
    page.request.post("/api/tasks", data={"title": "Water plants", "start_date": date.today().isoformat()})
    page.route("**/public/zonewiki.js", lambda route: route.abort())
    page.route("**/api/tasks/due-count", lambda route: route.abort())
    page.goto("/page/main/index", ready=False)       # its script never runs
    tasks = page.locator(".breadcrumb .module-link[data-module=tasks]")
    expect(tasks.locator(".module-due")).to_have_text("1")
    expect(tasks.locator(".module-focus")).to_have_text("2")
    expect(tasks).to_have_attribute("title", "Tasks: 2 for today · 1 due today")


def test_task_counts_follow_tasks_changes(page, wiki):
    # A task started from the tasks shows up in the Focus count at once.
    page.request.post("/api/tasks", data={"title": "Water plants"})
    page.goto("/tasks?view=open&group=none")
    tasks = page.locator(".breadcrumb .module-link[data-module=tasks]")
    expect(tasks.locator(".module-focus")).to_be_hidden()
    page.locator(".task-item").first.click()
    page.keyboard.press("f")   # start today
    expect(tasks.locator(".module-focus")).to_have_text("1")


def test_my_tasks_is_the_tasks_module(page, wiki):
    # The Tasks links go to My tasks, which has what is yours but the tasks
    # of a list left out of it (pinned or not) and counts as the Tasks module;
    # New task adds one to the Inbox, and it is no stop in the navigation
    # trail. A page that shows a list is a page like any other: of the wiki.
    list_page(page, wiki, "main/tasks", "# My tasks\n\n[[tasks: list=task view=today pin=1]]\n")
    make_list(page, "shop")
    make_list(page, "someday", private=True, pin=True)   # with users only a list of one's own is left out
    assert page.request.post("/api/tasks/settings", data={"list": "private/someday", "set": {"home": "off"}}).ok
    wiki.write("main/garden", "# Garden\n\nBeds.\n")
    # A shared list's task is in My tasks once it is assigned to the signed-in user.
    for title, name, who in (("Milk", "shop", settings.TEST_USER), ("Pay rent", "task", settings.TEST_USER),
                             ("Learn the oboe", "private/someday", None)):
        assert page.request.post("/api/tasks", data={"title": title, "list": name, "due_date": date.today().isoformat(),
                                                     **({"assignee": who} if who else {})}).ok
    page.goto("/page/main/garden")
    tasks = page.locator(".breadcrumb .module-link[data-module=tasks]")
    expect(tasks.locator(".module-due")).to_have_text("2")   # not the task of the list left out
    tasks.click()
    page.wait_for_url(re.compile(r"/tasks\?list=mine$"))
    expect(tasks).to_have_attribute("aria-current", "page")
    new_task(page)
    modal = page.locator(".task-edit-modal[open]")
    expect(modal).to_be_visible()
    expect(modal.locator("select[id^=task-edit-list]")).to_have_value("")
    page.keyboard.press("Escape")
    page.goto("/page/main/tasks")
    expect(page.locator("body")).to_have_attribute("data-module", "wiki")
    expect(tasks).not_to_have_attribute("aria-current", "page")


def test_tasks_comes_back_to_the_list_chosen(page, wiki):
    # Tasks, a list from the switcher, the wiki, Tasks again: the list, not
    # My tasks; on the phone's tab bar and with g t as well.
    page.set_viewport_size(TABLET)   # the row of pills: narrower than the lists' column
    make_list(page, "shop", pin=True)
    make_list(page, "work")
    wiki.write("main/garden", "# Garden\n")
    page.goto("/page/main/garden")
    tasks = page.locator(".breadcrumb .module-link[data-module=tasks]")
    tasks.click()
    page.wait_for_url(re.compile(r"/tasks\?list=mine$"))
    page.locator('.tasks-place[data-place="list:shop"]').click()
    page.wait_for_url(re.compile(r"/tasks\?list=shop$"))
    page.locator(".breadcrumb .module-link[data-module=wiki]").click()
    page.wait_for_url(re.compile(r"/$|/page/main/index$"))
    tasks.click()
    page.wait_for_url(re.compile(r"/tasks\?list=shop$"))
    expect(page.locator(".page-header h1")).to_have_text("List: shop")
    page.goto("/page/main/garden")
    expect(page.locator(".action-buttons .module-link[data-module=tasks]")).to_have_attribute("href", "/tasks?list=shop")
    page.keyboard.press("g")
    page.keyboard.press("t")
    page.wait_for_url(re.compile(r"/tasks\?list=shop$"))
    # A new task from anywhere still goes to the Inbox.
    page.goto("/page/main/garden")
    new_task(page)
    expect(page.locator(".task-edit-modal[open] select[id^=task-edit-list]")).to_have_value("")


def test_editor_has_the_views_top_row(page, wiki):
    # The editor is in the page's frame: the module switcher and the top
    # actions as on the view.
    page.goto("/edit/main/index")
    expect(page.locator(".breadcrumb .module-link[data-module=wiki] svg")).to_be_visible()
    expect(page.locator(".breadcrumb .module-link[data-module=tasks]")).to_be_visible()
    expect(page.locator(".top-actions .top-search")).to_be_visible()


def test_desktop_toast_clear_of_the_buttons(page, wiki):
    wiki.write("main/todo", "# Todo\n\n- [ ] Call the plumber\n")
    page.goto("/page/main/todo")
    page.locator(".task-list-item-checkbox").check()
    toast = page.locator(".task-undo-toast")
    expect(toast).to_be_visible()
    assert not _overlap(box_of(toast), box_of(page.locator(".top-actions")))


def test_no_action_buttons_in_desktop_editor(page, wiki):
    page.goto("/edit/main/index")
    expect(page.locator(".action-buttons")).to_be_hidden()


# ── Status badges on phones ──────────────────────────────────────────────────

def test_badges_do_not_cover_breadcrumb_on_phone(new_page, wiki):
    # Regression: the fixed badges sat on top of "Zonewiki ›" on narrow screens.
    wiki.write("main/draft", "# Draft\n\nNot committed yet.\n")   # → uncommitted badge
    phone = new_page(**TOUCH_PHONE)
    phone.goto("/page/main/draft")
    badge = phone.locator("#uncommitted-badge")
    expect(badge).to_be_visible()
    _clear_of_the_crumbs(phone, badge)


def _clear_of_the_crumbs(phone, el):
    """el is on the breadcrumb's row, right of everything the breadcrumb shows."""
    b, row = box_of(el), box_of(phone.locator(".breadcrumb"))
    assert row["y"] <= b["y"] and b["y"] + b["height"] <= row["y"] + row["height"] + 1, (b, row)
    for crumb in phone.locator(".breadcrumb > *").all():
        if crumb.is_visible():
            c = box_of(crumb)
            assert c["x"] + c["width"] <= b["x"], (c, b)


def test_the_badge_coming_moves_nothing_on_phone(new_page, wiki):
    # Regression: the uncommitted badge comes with /api/uncommitted's answer,
    # after the page is drawn. Without users (gone: a wiki without users has
    # only /setup) its row appeared then and moved the page down 9.6px; with
    # users (Sign out already in that row) main's top padding shrank as it
    # came and moved the page up a whole rem. It is on the breadcrumb's row
    # now, which keeps its room.
    wiki.write("main/draft", "# Draft\n\nNot committed yet.\n")   # → uncommitted badge
    phone = new_page(**TOUCH_PHONE)
    held = []
    phone.route("**/api/uncommitted", lambda route: held.append(route))
    phone.goto("/page/main/draft", settled=False)
    wait_until(phone, lambda: held, settled=False)
    badge = phone.locator("#uncommitted-badge")
    expect(badge).to_be_hidden()
    # moving=True: the request is held back, and still() waits for its answer.
    before = {sel: box_of(phone.locator(sel), moving=True)["y"] for sel in (".breadcrumb", "h1")}
    held[0].continue_()
    phone.unroute("**/api/uncommitted")
    expect(badge).to_be_visible()
    still(phone)
    assert {sel: box_of(phone.locator(sel))["y"] for sel in (".breadcrumb", "h1")} == before
    _clear_of_the_crumbs(phone, badge)
    # Left of the menu's button, on its row.
    b, u = box_of(badge), box_of(phone.locator(".top-user"))
    assert b["x"] + b["width"] <= u["x"] and abs((b["y"] + b["height"] / 2) - (u["y"] + u["height"] / 2)) <= 2, (b, u)


# ── Compact Plan board ───────────────────────────────────────────────────────

def test_empty_sections_are_single_rows(page, wiki):
    wiki.write("main/tasks", "# Tasks\n\n[[tasks:]]\n")
    page.request.post("/api/tasks", data={"title": "Today's", "start_date": date.today().isoformat()})
    page.goto("/page/main/tasks?view=open&group=none")
    open_tab(page, "plan")
    empties = page.locator(".board-day-divider.board-day--empty")
    expect(empties).to_have_count(8)   # Tomorrow + five more days + Later + Unplanned
    for row in empties.all():
        h = box_of(row)["height"]
        assert 28 <= h <= 36, h
    # Today is the only section with a task, so it is the only non-empty one.
    expect(page.locator(".board-day-divider:not(.board-day--empty)")).to_have_count(1)
    # A week of empty days fits in well under 300px (Unplanned, above Today,
    # is left out: the days and Later run below Today).
    below = page.locator(".board-day-divider.board-day--empty:not([data-drop-bucket='unplanned'])")
    first, last = box_of(below.first), box_of(below.last)
    assert last["y"] + last["height"] - first["y"] < 300


def test_empty_sections_are_finger_sized_on_touch(new_page, wiki):
    wiki.write("main/tasks", "# Tasks\n\n[[tasks:]]\n")
    phone = new_page(**TOUCH_PHONE)
    phone.goto("/page/main/tasks?view=open&group=none")
    open_tab(phone, "plan")
    assert all(box_of(r)["height"] >= 40
               for r in phone.locator(".board-day--empty").all())


def test_board_layout_does_not_change_when_a_drag_starts(new_page, wiki):
    # Nothing may grow or shift when a card is picked up: the section you
    # aim at has to stay where it was.
    wiki.write("main/tasks", "# Tasks\n\n[[tasks:]]\n")
    phone = new_page(**TOUCH_PHONE)
    phone.request.post("/api/tasks", data={"title": "Water plants",
                                          "start_date": date.today().isoformat()})
    phone.goto("/page/main/tasks?view=open&group=none")
    open_tab(phone, "plan")
    rows = phone.locator(".board-day-divider")
    before = [box_of(r) for r in rows.all()]
    card = phone.locator(".task-item").filter(has=phone.get_by_text("Water plants", exact=True))
    send = touch_drag(phone, card, rows.nth(3), release=False)
    expect(phone.locator(".task-drag-chip")).to_have_count(1)
    assert [box_of(r) for r in rows.all()] == before
    send("touchEnd", [])


# ── The menu on phones ───────────────────────────────────────────────────────

def test_sign_out_is_in_the_menu_on_a_phone(new_page, wiki, monkeypatch):
    # Sign out sat in a row of its own above the breadcrumb (before that in
    # the bottom-right corner, under the bar's buttons). It is in the menu,
    # whose button is on the breadcrumb's row.
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "")})
    phone = new_page(**TOUCH_PHONE)
    phone.request.post("/login", form={"username": "alice", "password": "pw"})
    phone.goto("/page/main/index")
    expect(phone.locator(".signout-form")).to_have_count(0)
    expect(phone.get_by_role("button", name="Sign out")).to_be_hidden()
    phone.locator(".top-user").tap()
    menu = phone.locator(".module-menu")
    expect(menu.locator('[role="menuitem"]:visible')).to_have_text(["Changes", "Watched pages", "Settings", "Help", "Sign out"])
    menu.get_by_role("menuitem", name="Sign out").tap()
    phone.wait_for_url("**/login**")


def test_the_menus_button_is_on_the_breadcrumbs_row_on_a_phone(new_page, wiki, monkeypatch):
    """A phone's page starts with the breadcrumb: no row above it. The round
    user button is at the row's right end, the breadcrumb clear of it."""
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "")})
    wiki.write("main/garden/beds/a-page-with-a-rather-long-name", "# A page with a rather long name for a phone's row\n")
    phone = new_page(**TOUCH_PHONE)
    phone.request.post("/login", form={"username": "alice", "password": "pw"})
    for url in ("/page/main/index", "/page/main/garden/beds/a-page-with-a-rather-long-name", "/tasks?list=mine", "/notes"):
        phone.goto(url)
        btn = phone.locator(".top-user")
        expect(btn).to_be_visible()
        expect(btn).to_have_text("A")
        b, row = box_of(btn), box_of(phone.locator(".breadcrumb"))
        assert abs(b["width"] - b["height"]) < 1 and b["width"] >= 36, (url, b)           # round, a finger's size
        assert btn.evaluate("el => getComputedStyle(el).borderRadius") == "50%"
        assert abs(b["x"] + b["width"] - (390 - 16)) <= 1, (url, b)                       # on the content's right edge
        assert abs((b["y"] + b["height"] / 2) - (row["y"] + row["height"] / 2)) <= 1, (url, b, row)
        _clear_of_the_crumbs(phone, btn)
        # Nothing above the row but the page's edge; nothing else of the top actions.
        # The badges are an item of the same row (the top bar), not a row of their own.
        expect(phone.locator("#uncommitted-badge")).to_be_visible()     # not an empty box, centred whatever its place
        badges = box_of(phone.locator(".top-bar > .top-badges"))
        assert row["y"] <= 14 and abs((badges["y"] + badges["height"] / 2) - (row["y"] + row["height"] / 2)) <= 1, (url, row, badges)
        expect(phone.locator(".top-search")).to_be_hidden()
    phone.screenshot(path=str(SCREENSHOT_DIR / "phone-user-button.png"))


def test_breadcrumb_crumbs_show_without_the_script(page, wiki):
    # The server draws the whole breadcrumb and no script changes it on a
    # wide row: its crumbs show from the first paint, its script or not.
    wiki.write("main/garden/beds", "# Beds\n")
    page.route("**/public/zonewiki.js", lambda route: route.abort())
    page.goto("/page/main/garden/beds", ready=False)        # its script never runs
    for name in ("Garden", "Beds"):
        crumb = page.locator(".breadcrumb > :is(a, span)", has_text=name)
        assert crumb.evaluate("el => getComputedStyle(el).visibility") == "visible", name


def test_the_user_button_opens_the_account_menu_on_a_phone(new_page, wiki, monkeypatch):
    """On a phone the account menu is behind the round user button, as on
    desktop: who is signed in, Settings (its Spaces tab also for who is in
    none: that is where one is made), Admin for an admin, Help and Sign
    out."""
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", ""), "bob": ("bob-pw", "")})
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"role": "admin"}})
    phone = new_page(**TOUCH_PHONE)
    phone.request.post("/login", form={"username": "bob", "password": "bob-pw"})
    phone.goto("/page/main/index")
    phone.locator(".top-user").tap()
    expect(phone.locator('.module-menu:not(.spaces-menu) [role="menuitem"]:visible')).to_have_text(["Changes", "Watched pages", "Settings", "Help", "Sign out"])   # no admin: no Admin
    phone.request.post("/logout")
    phone.request.post("/login", form={"username": "alice", "password": "pw"})   # an admin
    phone.goto("/page/main/index")
    expect(phone.locator('.action-buttons [data-module="spaces"]')).to_have_count(0)   # in no space: no tab
    expect(phone.get_by_role("link", name="Admin")).to_be_hidden()                    # nothing of it in the page's top
    btn = phone.locator(".top-user")
    btn.tap()
    expect(btn).to_have_attribute("aria-expanded", "true")
    menu = phone.locator(".module-menu:not(.spaces-menu)")
    expect(menu).to_be_visible()
    expect(menu.locator(".menu-who")).to_have_text("Signed in as alice")
    expect(menu.locator('[role="menuitem"]:visible')).to_have_text(["Changes", "Watched pages", "Settings", "Admin", "Help", "Sign out"])
    box = box_of(menu)   # a sheet at the bottom, as a phone's menus are
    assert box["x"] >= 0 and box["x"] + box["width"] <= phone.viewport_size["width"]
    assert box["y"] + box["height"] <= phone.viewport_size["height"] + 1
    assert all(box_of(i)["height"] >= 32 for i in menu.locator('[role="menuitem"]:visible').all())
    phone.screenshot(path=str(SCREENSHOT_DIR / "phone-user-menu.png"))
    menu.get_by_role("menuitem", name="Admin").tap()
    phone.wait_for_url("**/admin/users")
    phone.locator(".top-user").tap()
    menu.get_by_role("menuitem", name="Settings").tap()
    phone.wait_for_url("**/assistant")
    tabs = phone.get_by_role("navigation", name="Settings").get_by_role("link")
    expect(tabs).to_have_text(["Assistant", "Password", "Groups", "Spaces", "Usage"])   # Usage: an admin's
    tabs.nth(2).tap()
    phone.wait_for_url("**/groups")
    expect(phone.get_by_role("button", name="Make the group")).to_be_visible()
