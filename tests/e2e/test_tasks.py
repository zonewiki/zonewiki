"""Tasks: Plan board, start/due dates in the edit modal, views, sections and task links."""

import json
import re
import uuid
from datetime import date, datetime, timedelta

import pytest
from playwright.sync_api import expect

from conftest import TABLET, TOUCH_PHONE, _new_page, add_tab_menu, box_of, filter_field, has_icon, list_page, make_list, more_menu, open_tab, pick_date, rank, say_yes, settle, still, today_tabs, wait_until
from editor_driver import END, task_comment, task_notes
from test_format_bar import hint_scrolls
from test_layout import large_text_browser  # noqa: F401 (a fixture)
from tests import layout
from tests import said as say
from tests import settings
from tests.conftest import own_tasks_file


def tomorrow() -> str:
    return (date.today() + timedelta(days=1)).isoformat()


def task_by_title(page, title: str) -> dict:
    tasks = page.request.get("/api/tasks").json()
    return next(t for t in tasks if t["title"] == title)


def wait_for_field(page, title: str, field: str, expected, timeout_ms: int = 15000):
    """Poll the API until the task exists and its field reaches the expected
    value: a dialog's submit returns before its request is through, so a new
    task may not be there yet."""
    def there():
        task = next((t for t in page.request.get("/api/tasks").json() if t["title"] == title), None)
        return task is not None and task.get(field) == expected
    wait_until(page, there, timeout_ms)


def open_board(page, wiki):
    wiki.write("main/tasks", "# Tasks\n\n[[tasks:]]\n")
    page.goto("/page/main/tasks?view=open&group=none")
    open_tab(page, "plan")
    expect(page.locator(".board-day-divider").first).to_be_visible()


def open_details(page, title: str):
    """Open a card's description and comments under its line."""
    item = card(page, title)
    if "task-details" not in item.get_attribute("class"):
        item.locator(".task-expand-btn").click()
    expect(item).to_have_class(re.compile(r"\btask-details\b"))
    return item


def card(page, title: str):
    # Exact title match — has_text is a substring match ("Planned one" would
    # also hit "Unplanned one").
    return page.locator(".task-item").filter(
        has=page.get_by_text(title, exact=True))


def test_view_tabs_segmented_control(page, wiki):
    today_tabs(page)   # All tasks with a Today, opening on it
    page.request.post("/api/tasks", data={"title": "Some task"})
    wiki.write("main/tasks", "# Tasks\n\n[[tasks:]]\n")
    page.goto("/page/main/tasks")
    tabs = page.locator("#tasks-tabs [role='tab']")
    expect(tabs).to_have_text(["Open", "Today"])
    # Focus is the default view and the only one marked active.
    expect(page.locator("#tasks-tabs [aria-selected='true']")).to_have_text(["Today"])
    plan = page.locator(".tasks-cut [data-group=day]")
    as_list = page.locator(".tasks-cut [data-group=none]")
    expect(plan).to_be_hidden()

    # Open has Plan on at first: the board.
    tabs.nth(0).click()
    expect(page.locator("#tasks-tabs .active")).to_have_text(["Open"])
    expect(plan).to_have_attribute("aria-pressed", "true")
    expect(page.locator(".board-day-divider[data-drop-day]").first).to_be_visible()
    # List: one list, the manual order; d goes back and forth.
    as_list.click()
    expect(plan).to_have_attribute("aria-pressed", "false")
    expect(page.locator(".board-day-divider")).to_have_count(0)
    expect(page.locator(".tasks-list > .task-item").first).to_be_visible()
    expect(page.locator("#tasks-tabs .active")).to_have_text(["Open"])
    page.keyboard.press("d")
    expect(plan).to_have_attribute("aria-pressed", "true")
    page.keyboard.press("d")
    expect(plan).to_have_attribute("aria-pressed", "false")

    # Tab / Shift+Tab cycle through the tabs in on-screen order, wrapping;
    # keyboard focus follows the active view (from a tab), and Open comes
    # back as it was left. (A click on Open, shown, would open its menu.)
    tabs.nth(0).focus()
    page.keyboard.press("Tab")
    expect(page.locator("#tasks-tabs .active")).to_have_text(["Today"])
    expect(page.locator("#tasks-tabs .active")).to_be_focused()
    page.keyboard.press("Tab")
    expect(page.locator("#tasks-tabs .active")).to_have_text(["Open"])
    expect(plan).to_have_attribute("aria-pressed", "false")
    page.keyboard.press("Shift+Tab")
    expect(page.locator("#tasks-tabs .active")).to_have_text(["Today"])

    # The active view survives a reload within the browser tab; the
    # grouping is remembered for the tasks.
    page.reload()
    expect(page.locator("#tasks-tabs .active")).to_have_text(["Today"])
    tabs.nth(0).click()
    expect(plan).to_have_attribute("aria-pressed", "false")


def test_a_saved_tab_shows_its_tasks_and_is_kept(page, wiki):
    """A second filter tab saved in My tasks ("Next 2 days", by:+1 #work)
    shows only the tasks its words take; a link names it (?view=, `_` for a
    space), Tab cycles through every tab, and the session keeps it across a
    reload. (In a wiki without lists ?list=mine goes to /tasks: make one.)"""
    make_list(page, "chores")
    for title, tags, start in (("Work today", ["work"], date.today().isoformat()), ("Work tomorrow", ["work"], tomorrow()),
                               ("Home tomorrow", ["home"], tomorrow()), ("Work later", ["work"], "2099-01-01")):
        page.request.post("/api/tasks", data={"title": title, "tags": tags, "start_date": start})
    page.goto("/tasks?list=mine")
    was = json.loads(page.locator("#tasks-tabs").get_attribute("data-tabs-mine"))
    tabs = [{"name": "Open", "open": "1"}, {"name": "Today", "filter": "by:today"},
            {"name": "Next 2 days", "filter": "by:+1 #work", "group": "none"}]
    assert page.request.post("/api/tasks/settings", data={"mine": True, "tabs": tabs, "was_tabs": was}).ok

    page.goto("/tasks?list=mine&view=next_2_days")
    active = page.locator("#tasks-tabs .active")
    expect(active).to_have_text(["Next 2 days"])
    expect(card(page, "Work today")).to_be_visible()
    expect(card(page, "Work tomorrow")).to_be_visible()
    expect(card(page, "Home tomorrow")).to_have_count(0)
    expect(card(page, "Work later")).to_have_count(0)
    # The tab's words are no chips in the filter field.
    expect(page.locator(".tasks-header .chip")).to_have_count(0)

    page.keyboard.press("Tab")
    expect(active).to_have_text(["Open"])
    page.keyboard.press("Tab")
    expect(active).to_have_text(["Today"])
    expect(card(page, "Work tomorrow")).to_have_count(0)
    page.keyboard.press("Tab")
    expect(active).to_have_text(["Next 2 days"])
    expect(card(page, "Work tomorrow")).to_be_visible()

    page.goto("/tasks?list=mine")
    expect(active).to_have_text(["Next 2 days"])
    page.reload()
    expect(active).to_have_text(["Next 2 days"])
    expect(card(page, "Home tomorrow")).to_have_count(0)


# ── Editing tabs (js/taskeditabs.js) ──

TABS_EDIT = [{"name": "Open", "open": "1"}, {"name": "Today", "filter": "by:today"}, {"name": "Work", "filter": "#work"}]


def tabs_edit_mine(page, tabs=TABS_EDIT):
    """My tasks with tabs (Open, Today, Work by default), saved as the page
    would, and the page on it. (In a wiki without lists ?list=mine goes to
    /tasks: make one.)"""
    make_list(page, "chores")
    page.goto("/tasks?list=mine")
    was = json.loads(page.locator("#tasks-tabs").get_attribute("data-tabs-mine"))
    assert page.request.post("/api/tasks/settings", data={"mine": True, "tabs": tabs, "was_tabs": was}).ok
    page.goto("/tasks?list=mine")


def tabs_edit_menu(page, name):
    """The menu of the tab called name (a right-click on it), once the page
    loaded after a save has its tab menus (data-tab-menu)."""
    expect(page.locator("#tasks-tabs[data-tab-menu]")).to_have_count(1)
    page.locator("#tasks-tabs [role=tab]", has_text=name).click(button="right")
    return page.locator(".task-menu")


def tabs_edit_names(page):
    return page.locator("#tasks-tabs [role=tab]")


def tabs_edit_save(page, **fields):
    """Fills the tab dialog's fields and saves it."""
    dialog = page.locator("#task-tab-modal")
    expect(dialog).to_be_visible()
    for name, value in fields.items():
        field = dialog.locator(f"[name={name}]")
        field.select_option(value) if name in ("group", "sort") else field.fill(value)
    dialog.get_by_role("button", name="Save").click()


def test_the_filter_saved_as_a_tab_is_there_after_a_reload(page, wiki):
    """Save as tab, beside the filter while it holds the viewer's words:
    a name, then the words, the grouping and the order shown as a tab of
    My tasks, which opens."""
    make_list(page, "chores")
    page.request.post("/api/tasks", data={"title": "Work task", "tags": ["work"]})
    page.request.post("/api/tasks", data={"title": "Home task", "tags": ["home"]})
    page.goto("/tasks?list=mine&view=open")
    save = page.locator(".chip-input-save")
    expect(save).to_be_hidden()
    filter_field(page).fill("#work")
    # A disk, on any width: what it does is in its hover and its name.
    expect(save).to_be_visible()
    expect(save).to_have_text("")
    expect(save).to_have_attribute("title", "Save this filter as a tab")
    expect(save).to_have_attribute("aria-label", "Save as tab")
    assert box_of(save)["width"] <= 28
    assert save.evaluate("el => { const s = getComputedStyle(el, '::before'); return (s.maskImage || s.webkitMaskImage).startsWith('url('); }")
    page.locator(".tasks-cut [data-group=none]").click()
    page.locator(".tasks-filter-text").click()     # the field closed, its words opened again
    save.click()
    tabs_edit_save(page, name="Jobs")
    expect(page.locator("#tasks-tabs .active")).to_have_text(["Jobs"])
    expect(tabs_edit_names(page)).to_have_text(["Open", "Today", "Jobs"])
    expect(card(page, "Work task")).to_be_visible()
    expect(card(page, "Home task")).to_have_count(0)
    page.reload()
    expect(tabs_edit_names(page)).to_have_text(["Open", "Today", "Jobs"])
    jobs = page.locator("#tasks-tabs [data-tab='1']")
    expect(jobs).to_have_attribute("data-tab-filter", "#work")
    expect(jobs).to_have_attribute("data-tab-group", "none")


def test_a_tab_is_renamed(page, wiki):
    tabs_edit_mine(page)
    tabs_edit_menu(page, "Work").get_by_role("menuitem", name="Rename…").click()
    expect(page.locator("#task-tab-modal [name=filter]")).to_be_hidden()
    tabs_edit_save(page, name="Jobs")
    expect(tabs_edit_names(page)).to_have_text(["Open", "Today", "Jobs"])
    expect(page.locator("#tasks-tabs .active")).to_have_text(["Jobs"])
    # A name taken, in any case: the dialog says so.
    tabs_edit_menu(page, "Jobs").get_by_role("menuitem", name="Rename…").click()
    tabs_edit_save(page, name="today")
    expect(page.locator("#task-tab-error")).to_have_text("Two tabs are called today: each tab has a name of its own")


@pytest.mark.parametrize("width", [1280, 390])
def test_a_refused_tab_keeps_what_was_typed(page, wiki, width):
    """The server checks a tab: the dialog stays open with its reason in
    view, what was typed and the focus where it was (Save pressed by
    keyboard), and the next save goes."""
    tabs_edit_mine(page)
    page.set_viewport_size({"width": width, "height": 800})
    tabs_edit_menu(page, "Work").get_by_role("menuitem", name="Edit…").click()
    dialog, error = page.locator("#task-tab-modal"), page.locator("#task-tab-error")
    typed = {"name": "Jobs", "filter": "[[x]]", "group": "list", "sort": "due", "limit": "3"}
    for name, value in typed.items():
        field = dialog.locator(f"[name={name}]")
        field.select_option(value) if name in ("group", "sort") else field.fill(value)
    save = dialog.get_by_role("button", name="Save")
    save.focus()
    with page.expect_response("**/api/tasks/settings") as answer:
        page.keyboard.press("Enter")
    assert answer.value.status == 400
    expect(error).to_have_text(answer.value.json()["error"])
    expect(error).to_contain_text("A tab's filter has at most 300 characters")
    expect(error).to_be_in_viewport()
    for name, value in typed.items():
        expect(dialog.locator(f"[name={name}]")).to_have_value(value)
    expect(save).to_be_focused()
    dialog.locator("[name=filter]").fill("#home")
    dialog.locator("[name=filter]").press("Enter")
    jobs = page.locator("#tasks-tabs [role=tab]", has_text="Jobs")
    expect(jobs).to_have_attribute("data-tab-filter", "#home")
    expect(jobs).to_have_attribute("data-tab-limit", "3")


def test_a_tabs_words_are_edited(page, wiki):
    tabs_edit_mine(page)
    page.request.post("/api/tasks", data={"title": "Home task", "tags": ["home"]})
    tabs_edit_menu(page, "Work").get_by_role("menuitem", name="Edit…").click()
    expect(page.locator("#task-tab-modal [name=filter]")).to_have_value("#work")
    tabs_edit_save(page, filter="#home", limit="3", sort="due")
    work = page.locator("#tasks-tabs [data-tab='1']")
    expect(work).to_have_attribute("data-tab-filter", "#home")
    expect(work).to_have_attribute("data-tab-limit", "3")
    expect(work).to_have_attribute("data-tab-sort", "due")
    expect(card(page, "Home task")).to_be_visible()


def test_a_tab_is_moved(page, wiki):
    tabs_edit_mine(page)
    menu = tabs_edit_menu(page, "Work")
    expect(menu.get_by_role("menuitem", name="Move right")).to_have_count(0)
    menu.get_by_role("menuitem", name="Move left").click()
    expect(tabs_edit_names(page)).to_have_text(["Open", "Work", "Today"])
    # Work is the first filter tab now: deleted as any other.
    expect(tabs_edit_menu(page, "Work").get_by_role("menuitem", name="Delete")).to_have_count(1)


def test_the_first_filter_tab_offers_delete_and_open_none(page, wiki):
    """The first filter tab is deleted as any other; Open has Rename, Edit
    and Move, never Delete; the tab's menu is the keyboard's too (Shift+F10
    on a tab) and a click's on the tab shown."""
    tabs_edit_mine(page)
    page.locator("#tasks-tabs [data-tab='0']").focus()
    page.keyboard.press("Shift+F10")
    expect(page.locator(".task-menu [role=menuitem]")).to_have_text(["Rename…", "Edit…", "Move left", "Move right", "Delete"])
    page.keyboard.press("Escape")
    page.goto("/tasks?list=mine&view=open")
    expect(page.locator("#tasks-tabs .active")).to_have_text(["Open"])
    page.locator("#tasks-tabs [data-view=open]").click()
    expect(page.locator(".task-menu [role=menuitem]")).to_have_text(["Rename…", "Edit…", "Move right"])


def test_the_last_filter_tab_is_deleted(page, wiki):
    """Delete takes the tab whose menu it is in: Work, the second filter tab,
    goes and Today stays. Open alone is a set: Today, the only filter tab
    left, goes too, and stays gone after a load."""
    tabs_edit_mine(page)
    tabs_edit_menu(page, "Work").get_by_role("menuitem", name="Delete").click()
    expect(tabs_edit_names(page)).to_have_text(["Open", "Today"])
    tabs_edit_menu(page, "Today").get_by_role("menuitem", name="Delete").click()
    expect(tabs_edit_names(page)).to_have_text(["Open"])
    # Its Opens on may still name it (mine's view, Today since the seed): it opens on the leftmost tab.
    assert json.loads(own_tasks_file(wiki.root, "lists.json").read_text())["mine_tabs"] == [{"name": "Open", "open": "1"}]
    page.reload()
    expect(tabs_edit_names(page)).to_have_text(["Open"])
    expect(page.locator("#tasks-tabs .active")).to_have_text(["Open"])


def test_opens_edit_holds_its_name_and_wip_limit(page, wiki):
    """Edit… on Open asks its name and WIP limit alone, and the board on
    Open flags a day at Open's own limit."""
    tabs_edit_mine(page)
    for title in ("One", "Two"):
        page.request.post("/api/tasks", data={"title": title, "start_date": date.today().isoformat()})
    tabs_edit_menu(page, "Open").get_by_role("menuitem", name="Edit…").click()
    dialog = page.locator("#task-tab-modal")
    for name in ("filter", "group", "sort"):
        expect(dialog.locator(f"[name={name}]")).to_be_hidden()
    expect(dialog.locator("[name=limit]")).to_be_visible()
    tabs_edit_save(page, name="Everything", limit="2")
    open_btn = page.locator("#tasks-tabs [data-view='open']")
    expect(open_btn).to_have_text("Everything")
    expect(open_btn).to_have_attribute("data-tab-limit", "2")
    assert '{"name": "Everything", "open": "1", "limit": "2"}' in own_tasks_file(wiki.root, "lists.json").read_text()
    expect(page.locator("#tasks-tabs .active")).to_have_text(["Everything"])   # the page again on Open
    page.locator(".tasks-cut [data-group=day]").click()
    today = page.locator(f".board-day-divider[data-drop-day='{date.today().isoformat()}']")
    expect(today).to_have_class(re.compile(r"\bboard-day--over\b"))


def test_a_click_on_the_tab_shown_opens_its_menu_and_on_another_switches(page, wiki):
    """The tab shown, where tabs are yours to change, carries a caret: a click
    on it opens its menu instead of switching to it again; a click on
    another tab switches, with no menu."""
    tabs_edit_mine(page)
    active = page.locator("#tasks-tabs .active")
    page.goto("/tasks?list=mine&view=today")
    expect(active).to_have_text(["Today"])
    drawn = active.evaluate("b => { const s = getComputedStyle(b, '::after'); return [s.maskImage, s.width, s.height]; }")
    assert "M4.5 6.5L8 10" in drawn[0] and "auto" not in drawn, drawn
    active.click()
    expect(page.locator(".task-menu-title")).to_have_text("Tab: Today")
    page.keyboard.press("Escape")
    page.locator("#tasks-tabs [data-tab='1']").click()
    expect(active).to_have_text(["Work"])
    expect(page.locator(".task-menu")).to_have_count(0)


def test_the_header_gives_up_the_label_before_a_tab(page, wiki):
    """A header as its line gets shorter: New task drops its words
    first, with every tab still there and the toolbar beside them
    (js/taskfit.js); wide again, the label is back."""
    tabs_edit_mine(page, [{"name": "Open", "open": "1"}, {"name": "Today", "filter": "by:today"},
                          {"name": "Errands", "filter": "#t"}, {"name": "Garden", "filter": "#g"}, {"name": "Waiting", "filter": "#w"}])
    label = page.locator("#task-add-btn .task-add-label")
    page.set_viewport_size({"width": 1000, "height": 800})     # no details beside the list
    expect(label).to_be_visible()
    was = page.viewport_size
    state = lambda: page.evaluate("""() => new Promise(done => requestAnimationFrame(() => requestAnimationFrame(() => done({
        label: !!document.querySelector('#task-add-btn .task-add-label').getClientRects().length,
        more: !document.querySelector('.tasks-tabs-more').hidden,
        fit: document.querySelector('.tasks-header').dataset.fit}))))""")
    for width in range(was["width"], 648, -8):
        page.set_viewport_size({"width": width, "height": was["height"]})
        now = state()
        if not now["label"]:
            break
    else:
        raise AssertionError("the label never went")
    assert now["fit"] == "label" and not now["more"] and header_lines(page)["lines"] == 1, now
    page.set_viewport_size(was)
    expect(label).to_be_visible()


def test_tabs_that_dont_fit_go_under_more(page, wiki):
    """More tabs than the line holds: the last ones but the tab shown go
    under More ▾, nothing sticks out of the header, and picking one there
    shows it on the line."""
    tabs_edit_mine(page, [{"name": "Open", "open": "1"}, {"name": "Today", "filter": "by:today"}]
                   + [{"name": f"Some tab {i}", "filter": f"#t{i}"} for i in range(1, 9)])
    more = page.locator(".tasks-tabs-more")
    expect(more).to_be_visible()
    header = page.locator(".tasks-header")
    wait_until(page, lambda: box_of(page.locator("#tasks-tabs"))["x"] + box_of(page.locator("#tasks-tabs"))["width"]
               <= box_of(header)["x"] + box_of(header)["width"] + 1)
    more.click()
    items = page.locator(".task-menu [role=menuitem]")
    expect(items.last).to_have_text("Some tab 8")
    items.last.click()
    tab8 = page.locator("#tasks-tabs [role=tab]", has_text="Some tab 8")
    expect(tab8).to_have_class(re.compile(r"\bactive\b"))
    expect(tab8).to_be_visible()


def header_lines(page):
    """The header's tabs and its toolbar: on one line or two, and the tabs drawn."""
    return page.evaluate("""() => {
        const tabs = document.querySelector('#tasks-tabs').getBoundingClientRect();
        const bar = document.querySelector('.tasks-toolbar').getBoundingClientRect();
        return {lines: bar.top >= tabs.bottom - 1 ? 2 : 1,
                tabs: [...document.querySelectorAll('#tasks-tabs [role=tab]')].filter(b => b.getClientRects().length).length,
                fit: document.querySelector('.tasks-header').dataset.fit}
    }""")


def test_tabs_fold_before_the_toolbar_takes_a_second_line(page, wiki):
    """More tabs than leave the toolbar its room beside them: the last go
    under More ▾ and the toolbar stays on the tabs' line."""
    page.set_viewport_size({"width": 1600, "height": 800})     # a list of 768px beside the details
    tabs_edit_mine(page, [{"name": "Open", "open": "1"}, {"name": "Today", "filter": "by:today"}]
                   + [{"name": f"Tab {i}", "filter": f"#t{i}"} for i in range(1, 12)])
    expect(page.locator("#tasks-tabs .active")).to_have_text(["Today"])
    expect(page.locator(".tasks-tabs-more")).to_be_visible()
    wait_until(page, lambda: header_lines(page)["lines"] == 1)
    now = header_lines(page)
    assert 5 <= now["tabs"] < 13 and "wrap" not in now["fit"], now
    # Sorted, the Order says its name and takes room: more tabs fold, on one line.
    open_tab(page, "open")
    page.locator("select.tasks-sort").select_option("due")
    still(page)
    assert header_lines(page)["lines"] == 1 and header_lines(page)["tabs"] < now["tabs"]


def test_long_tab_names_dont_push_the_toolbar_down(page, wiki):
    """Long tab names beside Flat/Plan: tabs fold down to those that fit,
    and the toolbar stays on their line."""
    page.set_viewport_size({"width": 1600, "height": 800})     # a list of 768px beside the details
    tabs_edit_mine(page, [{"name": "Open", "open": "1"}, {"name": "This whole week", "filter": "by:+7"},
                          {"name": "Waiting for others", "filter": "#w"}, {"name": "Someday or never", "filter": "#s"}])
    open_tab(page, "open")
    expect(page.locator(".tasks-cut")).to_be_visible()
    expect(page.locator(".tasks-tabs-more")).to_be_visible()
    still(page)
    now = header_lines(page)
    assert now["lines"] == 1 and "wrap" not in now["fit"] and now["tabs"] < 4, now


def test_a_line_of_tabs_a_fraction_too_long_folds_one(page, wiki):
    """On a line of their own, two tabs and Flat/Plan that fit the header
    only once their widths are rounded: a tab folds. (By rounded widths none
    did, and Flat/Plan went to a third line.)"""
    tabs_edit_mine(page, [{"name": "Open", "open": "1"}, {"name": "Planned for much later", "filter": "#t1"}])
    open_tab(page, "open")
    expect(page.locator(".tasks-cut")).to_be_visible()
    still(page)
    page.evaluate("""() => {
      const header = document.querySelector('.tasks-header'), tabs = header.querySelector('.view-tabs'), cut = header.querySelector('.tasks-cut');
      const width = e => e.getBoundingClientRect().width;
      const widen = (e, box, rest) => {      // box to a whole pixel and rest
        e.style.paddingRight = `${parseFloat(getComputedStyle(e).paddingRight) + Math.ceil(width(box)) + rest - width(box)}px`;
      };
      tabs.querySelectorAll('[data-folded]').forEach(b => { delete b.dataset.folded; });
      const open = tabs.querySelector('.active');
      open.textContent = 'M'.repeat(20);     // the toolbar has no room beside it
      widen(open, tabs, .4);
      widen(cut, cut, 0);
      header.style.width = `${Math.floor(width(tabs)) + width(cut) + parseFloat(getComputedStyle(header).columnGap)}px`;
    }""")
    expect(page.locator(".tasks-tabs-more")).to_be_visible()
    still(page)
    assert "wrap" in header_lines(page)["fit"]
    assert box_of(page.locator(".tasks-cut"))["y"] == box_of(page.locator("#tasks-tabs"))["y"]


def test_the_toolbar_takes_a_second_line_under_a_tab_that_long(page, wiki):
    """The tab shown so long that it alone leaves the toolbar no room: the
    toolbar takes a line of its own, and the tabs' line holds what fits."""
    tabs_edit_mine(page, [{"name": "Open", "open": "1"}, {"name": "Today", "filter": "by:today"}]
                   + [{"name": f"{'M' * 28} {i}", "filter": f"#t{i}"} for i in range(1, 4)])
    page.locator(".tasks-tabs-more").click()
    page.get_by_role("menuitem", name=f"{'M' * 28} 1").click()
    wait_until(page, lambda: header_lines(page)["lines"] == 2)
    now = header_lines(page)
    assert now["fit"] == "wrap", now
    header = page.locator(".tasks-header")
    assert box_of(page.locator("#tasks-tabs"))["x"] + box_of(page.locator("#tasks-tabs"))["width"] <= box_of(header)["x"] + box_of(header)["width"] + 1


def test_a_mine_box_on_a_page_shows_and_edits_my_tasks_tabs(page, wiki):
    """A [[tasks: list=mine]] box on a page draws the viewer's My tasks tabs
    and edits them as My tasks does: a rename there is saved in My tasks'
    set, not in the page. Its Opens on offers Open and Today alone, by
    those words: the page's other readers don't have the viewer's tabs."""
    tabs_edit_mine(page, [{"name": "Backlog", "open": "1"}, {"name": "Now", "filter": "by:today"},
                          {"name": "Work", "filter": "#work"}])
    wiki.write("main/board", "# Board\n\n[[tasks: list=mine]]\n")
    page.goto("/page/main/board")
    expect(tabs_edit_names(page)).to_have_text(["Backlog", "Now", "Work"])
    tabs_edit_menu(page, "Work").get_by_role("menuitem", name="Rename…").click()
    tabs_edit_save(page, name="Jobs")
    expect(tabs_edit_names(page)).to_have_text(["Backlog", "Now", "Jobs"])
    assert '"Jobs"' in own_tasks_file(wiki.root, "lists.json").read_text()
    assert (wiki.root / "main/board.md").read_text() == "# Board\n\n[[tasks: list=mine]]\n"
    page.goto("/tasks?list=mine")
    expect(tabs_edit_names(page)).to_have_text(["Backlog", "Now", "Jobs"])
    page.goto("/page/main/board")
    open_list_settings(page)
    expect(page.locator("#task-settings-modal [name=view] option")).to_have_text(["Default", "Open"])


def test_a_save_keeps_the_view_a_box_names_no_drawn_tab_by(page, wiki):
    """A box's view= that names none of the tabs its dialog offers (a list=mine
    box's own tab, a tab no longer there) is kept in Opens on as written,
    and a Save that leaves Opens on alone leaves it in the page."""
    tabs_edit_mine(page, [{"name": "Backlog", "open": "1"}, {"name": "Soon", "filter": "by:today"}])
    for name, box in (("board", "list=mine view=Soon"), ("other", "view=Gone")):
        wiki.write(f"main/{name}", f"# Board\n\n[[tasks: {box}]]\n")
        page.goto(f"/page/main/{name}")
        open_list_settings(page)
        dialog = page.locator("#task-settings-modal")
        written = box.split("view=")[1]
        expect(dialog.locator("[name=view] option:checked")).to_have_text(written)
        dialog.locator(".task-add-field", has_text="Filter by tag").click()
        dialog.locator("[name=tag]").fill("work")
        with page.expect_navigation():
            dialog.get_by_role("button", name="Save").click()
        assert (wiki.root / f"main/{name}.md").read_text() == f"# Board\n\n[[tasks: {box} tag=work]]\n"


def list_tabs_e_shared(page):
    """The list shop's own set of tabs, as its page has it (data-tabs-shared)."""
    page.goto("/tasks?list=shop")
    return json.loads(page.locator("#tasks-tabs").get_attribute("data-tabs-shared"))


def test_a_lists_manager_edits_its_tabs_for_everyone(page, wiki):
    """Who manages a list (here who made it): Save as tab on its page, for
    Everyone, adds to the list's own set, in its entry, not to All tasks';
    its tabs offer all of the menu, and a rename is saved there too."""
    make_list(page, "shop")
    today_tabs(page, "shop", opens_on="")
    today_tabs(page)
    page.goto("/tasks?list=shop")
    expect(page.locator("#tasks-tabs")).to_have_attribute("data-tabs-whose", "own shared")
    filter_field(page).fill("#food")
    more_menu(page)
    page.get_by_role("menuitem", name="Save as tab…").click()
    page.locator("#task-tab-modal").get_by_label("Everyone").check()
    expect(page.locator("#task-tab-where")).to_contain_text("a tab of this list, for everyone")
    tabs_edit_save(page, name="Food")
    expect(tabs_edit_names(page)).to_have_text(["Open", "Today", "Food"])
    expect(page.locator("#tasks-tabs [data-tab-own]")).to_have_count(0)
    assert [t["name"] for t in list_tabs_e_shared(page)] == ["Open", "Today", "Food"]
    menu = tabs_edit_menu(page, "Food")
    expect(menu.locator("[role=menuitem]")).to_have_text(["Rename…", "Edit…", "Move left", "Delete"])
    menu.get_by_role("menuitem", name="Rename…").click()
    tabs_edit_save(page, name="Groceries")
    expect(tabs_edit_names(page)).to_have_text(["Open", "Today", "Groceries"])
    # All tasks' tabs are as they were.
    page.goto("/tasks?view=open")
    expect(tabs_edit_names(page)).to_have_text(["Open", "Today"])


def test_a_member_edits_only_their_own_tabs_of_a_list(team15b_mate, page, wiki):
    """pat, who doesn't manage shop: a tab saved there is pat's own of the
    list, an edit of the list's Today one of pat's of its name, the list's
    Open offers nothing; the list's set stays as it was. Use everyone's
    tabs takes pat's out."""
    make_list(page, "shop")
    today_tabs(page, "shop", opens_on="")
    today_tabs(page, opens_on="")
    shared = list_tabs_e_shared(page)
    page.request.post("/logout")
    page.request.post("/login", form={"username": "pat", "password": "pw"})
    page.goto("/tasks?list=shop")
    expect(page.locator("#tasks-tabs")).to_have_attribute("data-tabs-whose", "own")
    filter_field(page).fill("#mine")
    more_menu(page)
    page.get_by_role("menuitem", name="Save as tab…").click()
    expect(page.locator("#task-tab-where")).to_contain_text("a tab of yours on this list")
    tabs_edit_save(page, name="Mine")
    expect(tabs_edit_names(page)).to_have_text(["Open", "Today", "Mine"])
    expect(page.locator("#tasks-tabs [data-tab-own='1']")).to_have_text(["Mine"])
    assert '"shop"' in (wiki.root / layout.tasks(layout.own("pat"), "lists.json")).read_text()
    menu = tabs_edit_menu(page, "Today")
    expect(menu.locator("[role=menuitem]")).to_have_text(["Edit…"])
    menu.get_by_role("menuitem", name="Edit…").click()
    expect(page.locator("#task-tab-modal [name=name]")).to_have_attribute("readonly", "")
    tabs_edit_save(page, filter="by:+1")
    today = page.locator("#tasks-tabs [data-tab='0']")
    expect(today).to_have_attribute("data-tab-own", "1")
    expect(today).to_have_attribute("data-tab-filter", "by:+1")
    assert list_tabs_e_shared(page) == shared
    page.locator("#tasks-tabs [data-view=open]").click(button="right")
    expect(page.locator(".task-undo-toast")).to_contain_text("who manages the list changes it")
    # pat's own tabs of the list aren't on All tasks.
    page.goto("/tasks?view=open")
    expect(tabs_edit_names(page)).to_have_text(["Open", "Today"])
    page.goto("/tasks?list=shop")
    expect(page.locator("#tasks-tabs[data-tab-menu]")).to_have_count(1)
    # The list's Open, shown, offers pat nothing: no ▾, and a click on it
    # neither opens a menu nor says so; Today, which has Edit…, has one.
    shown = page.locator("#tasks-tabs [data-view=open]")
    expect(shown).to_have_class(re.compile(r"\bactive\b"))
    expect(page.locator("#tasks-tabs [data-view=open][data-menu]")).to_have_count(0)
    expect(page.locator("#tasks-tabs [data-tab='0'][data-menu]")).to_have_count(1)
    assert shown.evaluate("b => getComputedStyle(b, '::after').content") == "none"
    shown.click()
    expect(page.locator(".task-menu-backdrop")).to_have_count(0)
    expect(page.locator(".task-undo-toast")).to_have_count(0)
    more_menu(page)
    page.get_by_role("menuitem", name="Use everyone’s tabs").click()
    expect(tabs_edit_names(page)).to_have_text(["Open", "Today"])
    expect(page.locator("#tasks-tabs [data-tab-own]")).to_have_count(0)


def test_a_viewer_is_offered_no_edit_of_a_lists_tabs(page, wiki, monkeypatch):
    """vera, a viewer, saves no tabs: the list's page draws its tabs with
    no data-tabs-whose, no menu on the tab shown and no Save as tab."""
    monkeypatch.setattr(settings, "USERS", {**settings.USERS, "vera": ("pw", "")})
    monkeypatch.setattr(settings, "USER_SETTINGS", {"vera": {"role": "viewer"}})
    make_list(page, "shop")
    today_tabs(page, "shop", opens_on="")
    page.request.post("/logout")
    page.request.post("/login", form={"username": "vera", "password": "pw"})
    page.goto("/tasks?list=shop")
    expect(page.locator("#tasks-tabs")).to_have_attribute("data-tabs-list", "shop")
    expect(page.locator("#tasks-tabs")).not_to_have_attribute("data-tabs-whose", re.compile(".*"))
    expect(tabs_edit_names(page)).to_have_text(["Open", "Today"])
    expect(page.locator("#tasks-tabs[data-tab-menu]")).to_have_count(0)
    filter_field(page).fill("#x")
    expect(page.locator(".chip-input-save")).to_have_count(0)
    more_menu(page)
    expect(page.get_by_role("menuitem", name="Export tasks")).to_be_visible()
    expect(page.get_by_role("menuitem", name="Add a tab…")).to_be_hidden()


def test_a_list_box_saves_the_lists_tabs_and_a_tag_box_all_tasks(page, wiki):
    """A list= box on a page edits that list's tabs, as its page does;
    a tag= box, of no list, draws All tasks' set and edits it as /tasks
    does."""
    list_page(page, wiki, "main/shopping", "# Shopping\n\n[[tasks: list=shop]]\n")
    today_tabs(page, "shop", opens_on="")
    page.goto("/page/main/shopping")
    expect(page.locator("#tasks-tabs[data-tab-menu]")).to_have_count(1)
    filter_field(page).fill("#food")
    page.locator(".chip-input-save").click()
    page.locator("#task-tab-modal").get_by_label("Everyone").check()
    expect(page.locator("#task-tab-where")).to_contain_text("a tab of this list, for everyone")
    tabs_edit_save(page, name="Food")
    expect(tabs_edit_names(page)).to_have_text(["Open", "Today", "Food"])
    assert [t["name"] for t in list_tabs_e_shared(page)] == ["Open", "Today", "Food"]
    wiki.write("main/tagged", "# Tagged\n\n[[tasks: tag=food]]\n")
    page.goto("/page/main/tagged")
    expect(tabs_edit_names(page)).to_have_text(["Open"])
    expect(page.locator("#tasks-tabs")).to_have_attribute("data-tabs-whose", "own shared")
    expect(page.locator("#tasks-tabs")).not_to_have_attribute("data-tabs-list", re.compile(".*"))


def test_a_lists_tabs_changed_elsewhere_are_not_overwritten(page, wiki):
    """A save from a list's page loaded before another save of its set:
    the 409 said as on All tasks, and the page shows the set as it is."""
    make_list(page, "shop")
    today_tabs(page, "shop", opens_on="")
    was = list_tabs_e_shared(page)
    renamed = [dict(t, name="Elsewhere") if t["name"] == "Today" else t for t in was]
    assert page.request.post("/api/tasks/settings", data={"list": "shop", "tabs": renamed, "was_tabs": was}).ok
    tabs_edit_menu(page, "Today").get_by_role("menuitem", name="Rename…").click()
    tabs_edit_save(page, name="Now")
    expect(page.locator(".task-undo-toast")).to_contain_text("The tabs were changed elsewhere")
    expect(tabs_edit_names(page)).to_have_text(["Open", "Elsewhere"])


def test_a_list_view_without_its_address_offers_no_tab_edit(page, wiki):
    """A list's page whose tab control lost data-tabs-list (a render
    change) offers no tab editor: its saves would otherwise go to All
    tasks' tabs."""
    make_list(page, "shop")
    today_tabs(page, "shop", opens_on="")
    page.route("**/tasks?list=shop", lambda route: route.fulfill(
        response=(r := route.fetch()), body=r.text().replace(' data-tabs-list="shop"', '')))
    page.goto("/tasks?list=shop")
    expect(page.locator("#tasks-tabs")).to_have_attribute("data-tabs-whose", "own shared")
    expect(page.locator("#tasks-tabs")).not_to_have_attribute("data-tabs-list", re.compile(".*"))
    expect(tabs_edit_names(page)).to_have_text(["Open", "Today"])
    expect(page.locator("#tasks-tabs[data-tab-menu]")).to_have_count(0)


def test_list_settings_offer_no_tab_names_nor_limit(page, wiki):
    """Each tab has its name and WIP limit (Edit… on it): List settings
    offers neither, with or without a set of tabs of the list's own."""
    make_list(page, "shop")
    was = list_tabs_e_shared(page)
    dialog = page.locator("#task-settings-modal")
    for tabs in (None, [dict(t, name="Buy") if not t.get("open") else t for t in was]):
        if tabs:
            assert page.request.post("/api/tasks/settings", data={"list": "shop", "tabs": tabs, "was_tabs": was}).ok
        page.goto("/tasks?list=shop")
        open_list_settings(page)
        expect(dialog).to_be_visible()
        for name in ("label_open", "label_focus", "limit"):
            expect(dialog.locator(f"[name={name}]")).to_have_count(0)
        expect(dialog.locator(".task-add-field", has_text="Tab names")).to_have_count(0)
        expect(dialog.locator(".task-add-field", has_text="WIP limit")).to_have_count(0)
        page.keyboard.press("Escape")


def test_a_lists_settings_open_it_on_a_tab_by_name(page, wiki):
    """List settings… offers each of the list's tabs as Opens on, in their
    order, the leftmost chosen while none is set: a filter tab is written
    as its name (`_` for a space) and the list opens on it; a view= no tab
    has opens as none: the tab this browser tab remembers, else the
    leftmost."""
    make_list(page, "shop")
    for title, tags in (("Milk", ["food"]), ("Nails", ["tools"])):
        page.request.post("/api/tasks", data={"title": title, "tags": tags, "list": "shop"})
    page.goto("/tasks?list=shop")
    was = json.loads(page.locator("#tasks-tabs").get_attribute("data-tabs-shared"))
    tabs = [{"name": "Open", "open": "1"}, {"name": "Today", "filter": "by:today"},
            {"name": "Food stuff", "filter": "#food", "group": "none"}]
    assert page.request.post("/api/tasks/settings", data={"list": "shop", "tabs": tabs, "was_tabs": was}).ok
    page.goto("/tasks?list=shop")
    open_list_settings(page)
    dialog = page.locator("#task-settings-modal")
    expect(dialog.locator("[name=view] option")).to_have_text(["The leftmost tab", "Open", "Today", "Food stuff"])
    expect(dialog.locator("[name=view]")).to_have_value("")
    dialog.locator("[name=view]").select_option("Food_stuff")
    with page.expect_navigation():
        dialog.get_by_role("button", name="Save").click()
    assert '"view": "Food_stuff"' in (wiki.root / layout.lists_file()).read_text()
    expect(page.locator("#tasks-tabs [aria-selected='true']")).to_have_text(["Food stuff"])
    expect(card(page, "Milk")).to_be_visible()
    expect(card(page, "Nails")).to_have_count(0)
    open_list_settings(page)
    expect(dialog.locator("[name=view]")).to_have_value("Food_stuff")
    page.keyboard.press("Escape")

    # A name no tab has (the tab renamed since): as no view=, so the tab
    # this browser tab remembers, and in a fresh one the list's default.
    page.locator("#tasks-tabs [data-tab='0']").click()   # remembered by this browser tab
    assert page.request.post("/api/tasks/settings", data={"list": "shop", "set": {"view": "Gone"}}).ok
    page.goto("/tasks?list=shop")
    expect(page.locator("#tasks-tabs [aria-selected='true']")).to_have_text(["Today"])
    fresh = page.context.new_page()
    fresh.goto("/tasks?list=shop")
    expect(fresh.locator("#tasks-tabs [aria-selected='true']")).to_have_text(["Open"])
    open_list_settings(fresh)
    expect(fresh.locator("#task-settings-modal [name=view]")).to_have_value("")


def test_a_page_opens_on_its_view_then_the_tab_remembered_then_opens_on(page, wiki):
    """Which tab a page opens on: the embed's own view= over the tab this
    browser tab remembers, that over the source's Opens on, and Opens on
    over the leftmost tab."""
    make_list(page, "shop")
    was = list_tabs_e_shared(page)
    tabs = [{"name": "Open", "open": "1"}, {"name": "Soon", "filter": "by:+7"}, {"name": "Later", "filter": "by:+30"}]
    assert page.request.post("/api/tasks/settings", data={"list": "shop", "tabs": tabs, "was_tabs": was}).ok
    assert page.request.post("/api/tasks/settings", data={"list": "shop", "set": {"view": "Later"}}).ok
    active = page.locator("#tasks-tabs .active")
    fresh = page.context.new_page()
    fresh.goto("/tasks?list=shop")
    expect(fresh.locator("#tasks-tabs .active")).to_have_text(["Later"])     # Opens on, not the leftmost
    fresh.goto("/tasks?list=shop&view=Open")
    expect(fresh.locator("#tasks-tabs .active")).to_have_text(["Open"])      # a link's view, in any case
    fresh.close()
    page.goto("/tasks?list=shop")
    page.locator("#tasks-tabs [data-tab='0']").click()                        # Soon, remembered
    page.goto("/tasks?list=shop")
    expect(active).to_have_text(["Soon"])                                     # remembered over Opens on
    wiki.write("main/board", "# Board\n\n[[tasks: list=shop view=open]]\n")
    page.goto("/page/main/board")
    expect(active).to_have_text(["Open"])
    page.locator("#tasks-tabs [data-tab='0']").click()                        # remembered for this page
    page.goto("/page/main/board")
    expect(active).to_have_text(["Open"])                                     # the page's view= over it
    wiki.write("main/board", "# Board\n\n[[tasks: list=shop]]\n")
    page.goto("/page/main/board")
    expect(active).to_have_text(["Soon"])                                     # no view=: remembered


def test_a_tab_remembered_in_one_list_leaves_another_on_its_opens_on(page, wiki):
    """The tab this browser tab remembers is the source's: a tab chosen in
    one list on /tasks doesn't move another list, on the same path, off
    its Opens on."""
    for name in ("shop", "garden"):
        make_list(page, name)
        page.goto(f"/tasks?list={name}")
        was = json.loads(page.locator("#tasks-tabs").get_attribute("data-tabs-shared"))
        tabs = [{"name": "Open", "open": "1"}, {"name": "Soon", "filter": "by:+7"}, {"name": "Later", "filter": "by:+30"}]
        assert page.request.post("/api/tasks/settings", data={"list": name, "tabs": tabs, "was_tabs": was}).ok
    assert page.request.post("/api/tasks/settings", data={"list": "garden", "set": {"view": "Later"}}).ok
    active = page.locator("#tasks-tabs .active")
    page.goto("/tasks?list=shop")
    page.locator("#tasks-tabs [data-tab='0']").click()                        # Soon, in shop
    page.goto("/tasks?list=garden")
    expect(active).to_have_text(["Later"])                                    # garden's Opens on
    page.goto("/tasks?list=shop")
    expect(active).to_have_text(["Soon"])                                     # shop's still remembered


def test_my_tasks_and_all_tasks_remember_their_own_choices(page, wiki):
    """My tasks and All tasks are both /tasks: the grouping, the sort and
    the folded sections chosen in one are its own, not the other's."""
    make_list(page, "chores")   # without a list ?list=mine goes to /tasks
    page.request.post("/api/tasks", data={"title": "Loose"})
    sel, flat = page.locator("select.tasks-sort"), page.locator(".tasks-cut [data-group=none]")
    unplanned = page.locator(".board-day-divider[data-drop-bucket='unplanned']")
    folded = re.compile(r"\bboard-day--folded\b")

    page.goto("/tasks?list=all&view=open")
    fold(page, "unplanned")
    expect(unplanned).to_have_class(folded)
    sel.select_option("created")
    page.goto("/tasks?list=mine&view=open")
    expect(unplanned).to_be_visible()
    expect(unplanned).not_to_have_class(folded)
    expect(sel).to_have_value("manual")

    page.goto("/tasks?list=all&view=open")
    expect(unplanned).to_have_class(folded)
    expect(sel).to_have_value("created")
    flat.click()
    expect(flat).to_have_attribute("aria-pressed", "true")
    page.goto("/tasks?list=mine&view=open")
    expect(page.locator(".tasks-cut [data-group=day]")).to_have_attribute("aria-pressed", "true")
    page.goto("/tasks?list=all&view=open")
    expect(flat).to_have_attribute("aria-pressed", "true")


def test_opens_on_offers_only_the_tabs_everyone_sees(page, wiki):
    """All tasks' Opens on is everyone's: it offers everyone's tabs, not
    one of the user's own, nor one named as a view (Closed), whose name
    would open that view."""
    make_list(page, "shop")
    page.goto("/tasks?view=open")
    bar = page.locator("#tasks-tabs")
    shared = [{"name": "Open", "open": "1"}, {"name": "Today", "filter": "by:today"},
              {"name": "Team", "filter": "#team"}, {"name": "Closed", "filter": "#z"}]
    assert page.request.post("/api/tasks/settings", data={"all": True, "tabs": shared,
                                                          "was_tabs": json.loads(bar.get_attribute("data-tabs-shared"))}).ok
    page.goto("/tasks?view=open")
    own = [{"name": "Mine", "filter": "#mine"}]
    assert page.request.post("/api/tasks/settings", data={"all": True, "own": True, "tabs": own,
                                                          "was_tabs": json.loads(bar.get_attribute("data-tabs-own") or "[]")}).ok
    page.goto("/tasks?view=open")
    expect(bar.locator("[role=tab]")).to_have_text(["Open", "Today", "Team", "Closed", "Mine"])
    open_list_settings(page)
    expect(page.locator("#task-settings-modal [name=view] option")).to_have_text(["The leftmost tab", "Open", "Today", "Team"])


def test_a_member_has_tabs_of_their_own_on_all_tasks(team15b_mate, page, wiki):
    """pat, who doesn't own the main space: a tab saved on All tasks is
    their own, and an edit of everyone's Today one of theirs of its name;
    everyone's set stays as it was. Use everyone's tabs takes theirs out."""
    today_tabs(page, opens_on="")
    page.request.post("/logout")
    page.request.post("/login", form={"username": "pat", "password": "pw"})
    shared = wiki.root / layout.lists_file()
    before = shared.read_text() if shared.exists() else ""
    page.goto("/tasks?view=open")
    expect(page.locator("#tasks-tabs")).to_have_attribute("data-tabs-whose", "own")
    filter_field(page).fill("#mine")
    more_menu(page)
    page.get_by_role("menuitem", name="Save as tab…").click()
    tabs_edit_save(page, name="Mine")
    expect(tabs_edit_names(page)).to_have_text(["Open", "Today", "Mine"])
    expect(page.locator("#tasks-tabs [data-tab-own='1']")).to_have_text(["Mine"])
    menu = tabs_edit_menu(page, "Today")
    expect(menu.locator("[role=menuitem]")).to_have_text(["Edit…"])
    menu.get_by_role("menuitem", name="Edit…").click()
    expect(page.locator("#task-tab-modal [name=name]")).to_have_attribute("readonly", "")
    tabs_edit_save(page, filter="by:+1")
    today = page.locator("#tasks-tabs [data-tab='0']")
    expect(today).to_have_attribute("data-tab-own", "1")
    expect(today).to_have_attribute("data-tab-filter", "by:+1")
    assert (shared.read_text() if shared.exists() else "") == before
    expect(page.locator("#tasks-tabs[data-tab-menu]")).to_have_count(1)   # the page loaded again has its menus
    more_menu(page)
    page.get_by_role("menuitem", name="Use everyone’s tabs").click()
    expect(tabs_edit_names(page)).to_have_text(["Open", "Today"])
    expect(page.locator("#tasks-tabs [data-tab-own]")).to_have_count(0)
    # It is offered while there are some.
    expect(page.locator("#tasks-tabs[data-tab-menu]")).to_have_count(1)
    more_menu(page)
    expect(page.get_by_role("menuitem", name="Save as tab…")).to_be_visible()
    expect(page.locator("#page-menu [data-tasks-action=everyones]")).to_be_hidden()


def test_tabs_changed_elsewhere_are_not_overwritten(page, wiki):
    """A save from a page loaded before another save of the set: the
    server's 409, said, and the page loads again with the set as it is."""
    tabs_edit_mine(page)
    renamed = [dict(t, name="Elsewhere") if t["name"] == "Work" else t for t in TABS_EDIT]
    assert page.request.post("/api/tasks/settings", data={"mine": True, "tabs": renamed, "was_tabs": TABS_EDIT}).ok
    tabs_edit_menu(page, "Today").get_by_role("menuitem", name="Rename…").click()
    tabs_edit_save(page, name="Now")
    expect(page.locator(".task-undo-toast")).to_contain_text("The tabs were changed elsewhere")
    expect(tabs_edit_names(page)).to_have_text(["Open", "Today", "Elsewhere"])


def test_a_tab_refused_for_another_reason_keeps_what_was_typed(page, wiki):
    """A 409 that isn't about the tabs (their space can't be written to
    now): its reason in the dialog, which stays open with the new name."""
    tabs_edit_mine(page)
    page.route("**/api/tasks/settings", lambda route: route.fulfill(status=409, json={"error": "Nothing was written: try later."}))
    tabs_edit_menu(page, "Today").get_by_role("menuitem", name="Rename…").click()
    tabs_edit_save(page, name="Now")
    expect(page.locator("#task-tab-modal")).to_contain_text("Nothing was written: try later.")
    expect(page.locator("#task-tab-modal [name=name]")).to_have_value("Now")


def test_a_tab_saved_while_signed_out_keeps_what_was_typed(page, wiki):
    """The session gone, the save is refused. The dialog says so and keeps
    the name; signed in again, Save writes it."""
    tabs_edit_mine(page)
    signed_in = page.context.cookies()
    tabs_edit_menu(page, "Today").get_by_role("menuitem", name="Rename…").click()
    page.context.clear_cookies()
    tabs_edit_save(page, name="Now")
    dialog = page.locator("#task-tab-modal")
    expect(dialog).to_contain_text("Not saved: you’re no longer signed in")
    expect(dialog.locator("[name=name]")).to_have_value("Now")
    page.context.add_cookies(signed_in)
    tabs_edit_save(page, name="Now")
    expect(dialog).to_be_hidden()
    expect(tabs_edit_names(page).filter(has_text="Now")).to_have_count(1)


def test_settings_saved_while_signed_out_keep_what_was_chosen(page, wiki):
    """As a tab's save: the settings dialog says it and stays as chosen."""
    page.goto("/tasks?list=mine")
    open_list_settings(page)
    dialog = page.locator("#task-settings-modal")
    dialog.locator("[name=view]").select_option("open")
    signed_in = page.context.cookies()
    page.context.clear_cookies()
    dialog.get_by_role("button", name="Save").click()
    expect(dialog).to_contain_text("Not saved: you’re no longer signed in")
    expect(dialog.locator("[name=view]")).to_have_value("open")
    page.context.add_cookies(signed_in)
    dialog.get_by_role("button", name="Save").click()
    expect(dialog).to_be_hidden()


def test_the_owner_saves_a_tab_for_everyone(page, wiki):
    """The main space's owner: Save as tab on All tasks, for Everyone, adds
    to everyone's set, in the shared registry, whose tabs offer Move and
    Delete."""
    today_tabs(page, opens_on="")
    page.goto("/tasks?view=open")
    expect(page.locator("#tasks-tabs")).to_have_attribute("data-tabs-whose", "own shared")
    filter_field(page).fill("#team")
    more_menu(page)
    page.get_by_role("menuitem", name="Save as tab…").click()
    page.locator("#task-tab-modal").get_by_label("Everyone").check()
    expect(page.locator("#task-tab-where")).to_contain_text("for everyone")
    tabs_edit_save(page, name="Team")
    expect(tabs_edit_names(page)).to_have_text(["Open", "Today", "Team"])
    expect(page.locator("#tasks-tabs [data-tab-own]")).to_have_count(0)
    assert '"Team"' in (wiki.root / layout.lists_file()).read_text()
    expect(tabs_edit_menu(page, "Team").locator("[role=menuitem]")).to_have_text(["Rename…", "Edit…", "Move left", "Delete"])


def test_a_new_tab_is_just_mine_unless_i_say_everyone(page, wiki):
    """Who may save both sets (here who manages shop) is asked who a new
    tab is for, Just me chosen: saved so, it is their own of the list, and
    the list's set stays as it was. Where there is no choice (My tasks, a
    private list) the dialog asks nothing and says where the tab goes."""
    make_list(page, "shop")
    shared = list_tabs_e_shared(page)
    filter_field(page).fill("#food")
    more_menu(page)
    page.get_by_role("menuitem", name="Save as tab…").click()
    dialog = page.locator("#task-tab-modal")
    expect(dialog.locator("[data-tab-whom]")).to_be_visible()
    expect(dialog.get_by_label("Just me")).to_be_checked()
    expect(page.locator("#task-tab-where")).to_contain_text("a tab of yours on this list")
    dialog.get_by_label("Everyone").check()
    expect(page.locator("#task-tab-where")).to_contain_text("a tab of this list, for everyone")
    dialog.get_by_label("Just me").check()
    tabs_edit_save(page, name="Food")
    expect(page.locator("#tasks-tabs [data-tab-own='1']")).to_have_text(["Food"])
    assert list_tabs_e_shared(page) == shared
    # My tasks: its tabs are yours, no choice.
    page.goto("/tasks?list=mine")
    filter_field(page).fill("#food")
    page.locator(".chip-input-save").click()
    expect(dialog.locator("[data-tab-whom]")).to_be_hidden()
    expect(page.locator("#task-tab-where")).to_contain_text("a tab of My tasks")
    dialog.get_by_role("button", name="Cancel").click()
    # A private list: its set is its own alone.
    page.goto(make_list(page, "errands", private=True).headers["location"])
    expect(page.locator("#tasks-tabs")).to_have_attribute("data-tabs-whose", "shared")
    filter_field(page).fill("#food")
    page.locator(".chip-input-save").click()
    expect(dialog.locator("[data-tab-whom]")).to_be_hidden()
    expect(page.locator("#task-tab-where")).to_contain_text("a tab of this list, which only you see")


def test_add_a_tab_adds_one_from_presets(page, wiki):
    """Add a tab… in the ⋯ menu, and no + beside the tabs (the page's one +
    is New): Just me / Everyone at its top (Just me pressed), then Today,
    Tomorrow, Next 7 days. A preset is added at once, last, to the set
    chosen, and the page opens on it; a name the set has is refused in a
    notice. The filter's way in is Save as tab, beside it."""
    make_list(page, "shop")
    shared = list_tabs_e_shared(page)
    expect(page.locator("#tasks-tabs")).to_be_visible()
    expect(page.locator(".tasks-header button", has_text=re.compile(r"^\+$"))).to_have_count(0)
    more_menu(page)
    expect(page.locator("#page-menu [role=menuitem]:visible").nth(1)).to_have_text("Add a tab…")
    expect(page.locator("#page-menu [role=menuitem]:visible").nth(2)).to_have_text("Save as tab…")
    page.get_by_role("menuitem", name="Add a tab…").click()
    menu = page.locator(".task-menu")
    expect(menu.locator(".task-menu-row button")).to_have_text(["Just me", "Everyone"])
    expect(menu.get_by_role("menuitem", name="Just me")).to_have_attribute("aria-pressed", "true")
    expect(menu.locator(":scope > [role=menuitem]")).to_have_text(["Today", "Tomorrow", "Next 7 days"])
    menu.get_by_role("menuitem", name="Next 7 days").click()
    expect(page.locator("#tasks-tabs .active")).to_have_text(["Next 7 days"])
    added = page.locator("#tasks-tabs [role=tab]", has_text="Next 7 days")
    expect(added).to_have_attribute("data-tab-own", "1")
    expect(added).to_have_attribute("data-tab-filter", "by:+7")
    assert list_tabs_e_shared(page) == shared
    # For Everyone: the menu again with Everyone pressed, then a preset into the list's set.
    menu = add_tab_menu(page)
    menu.get_by_role("menuitem", name="Everyone").click()
    expect(menu.get_by_role("menuitem", name="Everyone")).to_have_attribute("aria-pressed", "true")
    menu.get_by_role("menuitem", name="Tomorrow").click()
    expect(page.locator("#tasks-tabs .active")).to_have_text(["Tomorrow"])
    assert [t["name"] for t in list_tabs_e_shared(page)] == [t["name"] for t in shared] + ["Tomorrow"]
    menu = add_tab_menu(page)
    menu.get_by_role("menuitem", name="Everyone").click()
    menu.get_by_role("menuitem", name="Tomorrow").click()
    expect(page.locator(".task-undo-toast")).to_contain_text("Two tabs are called")
    # With words in the field the menu is the same: they are saved by Save as tab.
    page.goto("/tasks?list=shop")
    filter_field(page).fill("#food")
    menu = add_tab_menu(page)
    expect(menu.locator(":scope > [role=menuitem]")).to_have_text(["Today", "Tomorrow", "Next 7 days"])


def test_add_a_tab_is_not_in_sharing_mode(page, wiki):
    make_list(page, "shop")
    page.goto("/tasks?list=shop")
    more_menu(page)
    expect(page.get_by_role("menuitem", name="Add a tab…")).to_be_visible()
    page.context.add_cookies([{"name": "zone-sharing", "value": "1", "url": page.url}])
    page.goto("/tasks?list=shop")
    expect(page.locator("html.sharing")).to_have_count(1)
    expect(page.locator("#tasks-tabs")).to_be_visible()
    # Sharing mode has no ⋯ menu at all, so nothing offers it.
    expect(page.locator(".page-menu-btn:visible, .tasks-more-btn:visible")).to_have_count(0)
    expect(page.locator("[data-tasks-action=addtab]:visible")).to_have_count(0)


def test_add_a_tab_adds_the_first_tab_for_everyone(page, wiki):
    """All tasks with no set of everyone's saved: the page draws the
    default, Open alone, as everyone's, and Everyone in Add a tab… adds the first
    tab after it (not "Open once")."""
    path = wiki.root / layout.lists_file()
    assert not path.exists() or "all_tabs" not in json.loads(path.read_text())   # a new wiki has none
    page.goto("/tasks?view=open")
    tabs = page.locator("#tasks-tabs")
    expect(tabs).to_have_attribute("data-tabs-whose", "own shared")
    assert json.loads(tabs.get_attribute("data-tabs-shared")) == [{"name": "Open", "open": "1"}]
    menu = add_tab_menu(page)
    menu.get_by_role("menuitem", name="Everyone").click()
    menu.get_by_role("menuitem", name="Tomorrow").click()
    expect(page.locator("#tasks-tabs .active")).to_have_text(["Tomorrow"])
    expect(page.locator(".task-undo-toast")).to_have_count(0)
    assert [t["name"] for t in json.loads(path.read_text())["all_tabs"]] == ["Open", "Tomorrow"]


def test_just_me_over_a_name_of_everyones_says_so(page, wiki):
    """Just me with a name one of everyone's tabs has (Today, on All
    tasks): the dialog says, before the save, that the own tab hides
    everyone's for you; a preset of that name opens the dialog first, and
    another name saves it as one's own without the words."""
    today_tabs(page, opens_on="")
    page.goto("/tasks?view=open")
    expect(page.locator("#tasks-tabs [role=tab]", has_text="Today")).to_have_count(1)
    where = page.locator("#task-tab-where")
    add_tab_menu(page).get_by_role("menuitem", name="Today").click()
    expect(page.locator("#task-tab-modal")).to_be_visible()
    expect(where).to_contain_text("Everyone’s tab “Today” is then hidden for you")
    page.locator("#task-tab-modal [name=name]").fill("Today mine")
    expect(where).not_to_contain_text("hidden for you")
    tabs_edit_save(page)
    expect(page.locator("#tasks-tabs .active")).to_have_text(["Today mine"])
    expect(page.locator("#tasks-tabs .active")).to_have_attribute("data-tab-own", "1")
    # Save as tab: the words follow the name typed, and Everyone takes them away.
    filter_field(page).fill("#team")
    more_menu(page)
    page.get_by_role("menuitem", name="Save as tab…").click()
    page.locator("#task-tab-modal [name=name]").fill("today")
    expect(where).to_contain_text("Everyone’s tab “today” is then hidden for you")
    page.locator("#task-tab-modal").get_by_label("Everyone").check()
    expect(where).not_to_contain_text("hidden for you")


def test_renaming_an_own_tab_over_everyones_says_so(page, wiki):
    """Rename… of a tab of one's own to a name of everyone's tabs (Today,
    on All tasks) says, as the name is typed, that it hides everyone's for
    you, as adding one does; another name says nothing."""
    today_tabs(page, opens_on="")
    page.goto("/tasks?view=open")
    expect(page.locator("#tasks-tabs [role=tab]", has_text="Today")).to_have_count(1)
    add_tab_menu(page).get_by_role("menuitem", name="Tomorrow").click()
    expect(page.locator("#tasks-tabs .active")).to_have_attribute("data-tab-own", "1")
    tabs_edit_menu(page, "Tomorrow").get_by_role("menuitem", name="Rename…").click()
    where = page.locator("#task-tab-where")
    expect(where).to_be_hidden()
    page.locator("#task-tab-modal [name=name]").fill("today")
    expect(where).to_contain_text("Everyone’s tab “today” is then hidden for you")
    page.locator("#task-tab-modal [name=name]").fill("Later")
    expect(where).to_be_hidden()
    tabs_edit_save(page)
    expect(page.locator("#tasks-tabs .active")).to_have_text(["Later"])


def test_add_a_tab_adds_each_preset_with_its_filter(page, wiki):
    """Each preset of Add a tab… is added with its filter: Today by:today,
    Tomorrow by:tomorrow, Next 7 days by:+7 (Just me, on a list whose set
    has none of them)."""
    make_list(page, "shop")
    was = list_tabs_e_shared(page)
    assert page.request.post("/api/tasks/settings", data={"list": "shop", "tabs": [{"name": "Open", "open": "1"}], "was_tabs": was}).ok
    for name, words in (("Today", "by:today"), ("Tomorrow", "by:tomorrow"), ("Next 7 days", "by:+7")):
        page.goto("/tasks?list=shop")
        add_tab_menu(page).get_by_role("menuitem", name=name).click()
        expect(page.locator("#tasks-tabs .active")).to_have_text([name])
        expect(page.locator("#tasks-tabs .active")).to_have_attribute("data-tab-filter", words)
        expect(page.locator("#tasks-tabs .active")).to_have_attribute("data-tab-own", "1")
    expect(tabs_edit_names(page)).to_have_text(["Open", "Today", "Tomorrow", "Next 7 days"])


def test_the_inbox_asks_no_whom(page, wiki):
    """The Inbox's tabs are one's own: Save as tab and Add a tab… ask no Just
    me / Everyone, and a preset is added to its set."""
    page.goto("/tasks?list=inbox")
    filter_field(page).fill("#food")
    page.locator(".chip-input-save").click()
    expect(page.locator("#task-tab-modal [data-tab-whom]")).to_be_hidden()
    page.locator("#task-tab-modal").get_by_role("button", name="Cancel").click()
    menu = add_tab_menu(page)
    expect(menu.locator(".task-menu-row button")).to_have_count(0)
    menu.get_by_role("menuitem", name="Tomorrow").click()
    expect(page.locator("#tasks-tabs .active")).to_have_text(["Tomorrow"])
    assert "Tomorrow" in json.dumps(json.loads(own_tasks_file(wiki.root, "lists.json").read_text()).get("inbox_tabs"))


def test_an_all_tasks_embed_draws_all_tasks_set(page, wiki):
    """An embed of All tasks on a page ([[tasks: tag=…]]) draws All
    tasks' stored set of everyone's, not the default."""
    page.goto("/tasks?view=open")
    was = json.loads(page.locator("#tasks-tabs").get_attribute("data-tabs-shared"))
    tabs = [{"name": "Open", "open": "1"}, {"name": "Doing", "filter": "by:today"}, {"name": "Later", "filter": "by:+7"}]
    assert page.request.post("/api/tasks/settings", data={"all": True, "tabs": tabs, "was_tabs": was}).ok
    wiki.write("main/tagged", "# Tagged\n\n[[tasks: tag=food]]\n")
    page.goto("/page/main/tagged")
    expect(tabs_edit_names(page)).to_have_text(["Open", "Doing", "Later"])
    expect(page.locator("#tasks-tabs [role=tab]", has_text="Later")).to_have_attribute("data-tab-filter", "by:+7")


def test_no_choice_of_whom_saves_nothing(page, wiki):
    """Neither Just me nor Everyone chosen (a value the page doesn't know):
    the dialog sends nothing, never a tab for everyone."""
    page.goto("/tasks?view=open")
    filter_field(page).fill("#team")
    more_menu(page)
    page.get_by_role("menuitem", name="Save as tab…").click()
    page.evaluate("document.querySelectorAll('#task-tab-modal [name=whom]').forEach(r => { r.checked = false; })")
    sent = []
    page.on("request", lambda r: sent.append(r.url) if "/api/tasks/settings" in r.url else None)
    tabs_edit_save(page, name="Team")
    expect(page.locator("#task-tab-error")).to_have_text("The tabs couldn’t be saved.")
    assert sent == []


def test_an_outsider_edits_a_default_tab_as_it_is(team15b_mate, page, wiki):
    """pat, outside the main space, sees the default tabs (Open alone) and
    none of everyone's set (here with a Today): a Today added from Add a tab… is
    pat's own, and Edit on it starts from its filter and saves the limit
    there."""
    today_tabs(page, opens_on="")
    path = wiki.root / layout.member_list("main")
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(f"members = {settings.TEST_USER}:owns\n")
    path.chmod(0o600)
    page.request.post("/logout")
    page.request.post("/login", form={"username": "pat", "password": "pw"})
    wait_until(page, lambda: 'data-tabs-shared' not in page.request.get("/tasks?view=open").text())
    page.goto("/tasks?view=open")
    expect(page.locator("#tasks-tabs")).to_have_attribute("data-tabs-whose", "own")
    expect(tabs_edit_names(page)).to_have_text(["Open"])
    add_tab_menu(page).get_by_role("menuitem", name="Today").click()
    expect(page.locator("#tasks-tabs .active")).to_have_text(["Today"])
    tabs_edit_menu(page, "Today").get_by_role("menuitem", name="Edit…").click()
    expect(page.locator("#task-tab-modal [name=filter]")).to_have_value("by:today")
    tabs_edit_save(page, limit="3")
    today = page.locator("#tasks-tabs [data-tab='0']")
    expect(today).to_have_attribute("data-tab-own", "1")
    expect(today).to_have_attribute("data-tab-filter", "by:today")
    expect(today).to_have_attribute("data-tab-limit", "3")


def test_an_own_tab_in_everyones_place_is_not_moved(team15b_mate, page, wiki):
    """pat's own Today stands where everyone's is: neither it nor its
    neighbour in pat's set offers a Move toward the other; the rest move."""
    today_tabs(page, opens_on="")
    page.request.post("/logout")
    page.request.post("/login", form={"username": "pat", "password": "pw"})
    page.goto("/tasks?view=open")
    was = json.loads(page.locator("#tasks-tabs").get_attribute("data-tabs-own"))
    page.set_viewport_size({"width": 1600, "height": 800})     # every tab on the line
    own = [{"name": "Today", "filter": "by:+1"}, {"name": "Mine", "filter": "#mine"}, {"name": "Later", "filter": "#later"}]
    assert page.request.post("/api/tasks/settings", data={"all": True, "own": True, "tabs": own, "was_tabs": was}).ok
    page.goto("/tasks?view=open")
    expect(tabs_edit_names(page)).to_have_text(["Open", "Today", "Mine", "Later"])
    expect(tabs_edit_menu(page, "Today").locator("[role=menuitem]")).to_have_text(["Rename…", "Edit…", "Delete"])
    page.keyboard.press("Escape")
    menu = tabs_edit_menu(page, "Mine")
    expect(menu.locator("[role=menuitem]")).to_have_text(["Rename…", "Edit…", "Move right", "Delete"])
    menu.get_by_role("menuitem", name="Move right").click()
    expect(tabs_edit_names(page)).to_have_text(["Open", "Today", "Later", "Mine"])


def test_a_saved_tab_is_not_sent_again_while_the_page_loads(page, wiki):
    """Enter pressed again after a good save, before the next page is there,
    sends nothing (it would be told "changed elsewhere"); on the page back
    from the browser's cache (pageshow, persisted) Save works again."""
    tabs_edit_mine(page)
    tabs_edit_menu(page, "Work").get_by_role("menuitem", name="Rename…").click()
    # (Playwright's evaluate waits for a page on its way: a key says pageshow.)
    page.evaluate("""addEventListener('keydown', e => {
        if (e.key === 'F9') dispatchEvent(new PageTransitionEvent('pageshow', {persisted: true}));
    })""")
    sent, loads = [], []
    page.on("request", lambda r: sent.append(r) if "/api/tasks/settings" in r.url else None)
    page.route(re.compile(r"/tasks\?list=mine"), lambda route: loads.append(route))   # the next page waits here
    page.locator("#task-tab-modal [name=name]").fill("Jobs")
    page.keyboard.press("Enter")
    wait_until(page, lambda: len(loads) == 1, settled=False)
    page.keyboard.press("Enter")
    page.wait_for_timeout(300)
    assert len(sent) == 1
    page.keyboard.press("F9")
    page.keyboard.press("Enter")
    wait_until(page, lambda: len(sent) == 2, settled=False)
    loads[0].continue_()


def test_a_late_refusal_is_not_said_in_another_tabs_dialog(page, wiki):
    """A save refused after its dialog was closed and another tab's opened:
    a notice says why, the other dialog shows no error and can be saved."""
    tabs_edit_mine(page)
    held = []   # the first save waits here
    page.route("**/api/tasks/settings", lambda route: route.continue_() if held else held.append(route))
    tabs_edit_menu(page, "Work").get_by_role("menuitem", name="Rename…").click()
    tabs_edit_save(page, name="today")
    wait_until(page, lambda: len(held) == 1, settled=False)
    page.keyboard.press("Escape")
    tabs_edit_menu(page, "Today").get_by_role("menuitem", name="Rename…").click()
    page.locator("#task-tab-modal [name=name]").fill("Now")
    held[0].continue_()
    expect(page.locator(".task-undo-toast")).to_contain_text("Two tabs are called today")
    expect(page.locator("#task-tab-error")).to_be_hidden()
    tabs_edit_save(page)
    expect(tabs_edit_names(page)).to_have_text(["Open", "Now", "Work"])


def test_a_second_save_waits_for_the_first(page, wiki):
    """Save pressed twice while the first is on its way sends one save: no
    "changed elsewhere" from the second."""
    tabs_edit_mine(page)
    held = []
    page.route("**/api/tasks/settings", lambda route: held.append(route))   # the first save waits here
    tabs_edit_menu(page, "Work").get_by_role("menuitem", name="Rename…").click()
    name = page.locator("#task-tab-modal [name=name]")
    name.fill("Jobs")
    name.press("Enter")
    wait_until(page, lambda: len(held) == 1, settled=False)
    name.press("Enter")
    page.wait_for_timeout(300)
    assert len(held) == 1
    held[0].continue_()
    expect(tabs_edit_names(page)).to_have_text(["Open", "Today", "Jobs"])
    expect(page.locator(".task-undo-toast")).to_have_count(0)


def test_a_later_tab_without_a_group_opens_flat(page, wiki):
    """A filter tab saved without a group opens Flat, not the view's
    grouping (My tasks' Open opens Plan), and Open keeps the view's."""
    make_list(page, "chores")
    page.request.post("/api/tasks", data={"title": "Work today", "tags": ["work"], "start_date": date.today().isoformat()})
    page.goto("/tasks?list=mine")
    was = json.loads(page.locator("#tasks-tabs").get_attribute("data-tabs-mine"))
    tabs = [{"name": "Open", "open": "1"}, {"name": "Today", "filter": "by:today"}, {"name": "Work", "filter": "#work"}]
    assert page.request.post("/api/tasks/settings", data={"mine": True, "tabs": tabs, "was_tabs": was}).ok

    page.goto("/tasks?list=mine&view=work")
    active, cut = page.locator("#tasks-tabs .active"), page.locator(".tasks-cut")
    expect(active).to_have_text(["Work"])
    expect(cut.locator("[data-group=none]")).to_have_attribute("aria-pressed", "true")
    page.locator("#tasks-tabs [data-view='open']").click()
    expect(cut.locator("[data-group=day]")).to_have_attribute("aria-pressed", "true")


def test_the_tab_a_page_opens_on_takes_its_group(page, wiki):
    """The filter tab a page opens on, whichever it is, shows its tasks as
    the page's group= says where the tab has no grouping of its own (Plan
    here); another such tab opens Flat."""
    make_list(page, "shop")
    page.request.post("/api/tasks", data={"title": "Some task", "list": "shop", "start_date": date.today().isoformat()})
    was = list_tabs_e_shared(page)
    tabs = [{"name": "Open", "open": "1"}, {"name": "Soon", "filter": "by:+7"}, {"name": "Later", "filter": "by:+30"}]
    assert page.request.post("/api/tasks/settings", data={"list": "shop", "tabs": tabs, "was_tabs": was}).ok
    wiki.write("main/board", "# Board\n\n[[tasks: list=shop view=Later group=day]]\n")
    page.goto("/page/main/board")
    expect(page.locator("#tasks-tabs .active")).to_have_text(["Later"])
    expect(page.locator(".tasks-cut [data-group=day]")).to_have_attribute("aria-pressed", "true")
    page.locator("#tasks-tabs [data-tab='0']").click()
    expect(page.locator(".tasks-cut [data-group=none]")).to_have_attribute("aria-pressed", "true")


def save_mine_tabs(page, *extra):
    """My tasks' tabs: Open, Today, then `extra` (name, words, and more of
    the tab's fields). (In a wiki without lists ?list=mine goes to /tasks:
    make one.)"""
    make_list(page, "chores")
    page.goto("/tasks?list=mine")
    was = json.loads(page.locator("#tasks-tabs").get_attribute("data-tabs-mine"))
    tabs = [{"name": "Open", "open": "1"}, {"name": "Today", "filter": "by:today"},
            *({"name": name, "filter": words, **(more[0] if more else {})} for name, words, *more in extra)]
    assert page.request.post("/api/tasks/settings", data={"mine": True, "tabs": tabs, "was_tabs": was}).ok


def day_number(days: int) -> str:
    return str((date.today() + timedelta(days=days)).day)


@pytest.mark.parametrize("words,start,empty", [
    ("by:+2 #work", 0, rf"Nothing planned up to \D*\b{day_number(2)}\b"),
    ("start:>=+7 #work", 7, rf"Nothing planned from \D*\b{day_number(7)}\b"),
    ("#work", None, r"^Nothing here\.$"),
])
def test_a_tabs_rules_come_from_its_days(page, wiki, words, start, empty):
    """A filter tab's rules go by the days its words cover (tabDays): what
    it says empty (its day), Plan on a tab of several days (an undated one
    covers every day, as Open), and a new task made on it starts on its first
    day (none on an undated one) with its single tags. (A tab of one day:
    test_tasks_core.py's TestTabDays.)"""
    save_mine_tabs(page, ("Work", words))
    page.goto("/tasks?list=mine&view=work")
    expect(page.locator("#tasks-tabs .active")).to_have_text(["Work"])
    expect(page.locator(".tasks-empty")).to_have_text(re.compile(empty))
    expect(page.locator(".tasks-cut [data-group=day]")).to_be_visible()
    page.locator(".tasks-app").get_by_role("button", name="New task").click()
    modal = page.locator("#task-edit-modal")
    modal.locator("#task-edit-title").fill("Made on the tab")
    modal.locator("#task-edit-title").press("Enter")
    want = None if start is None else (date.today() + timedelta(days=start)).isoformat()
    wait_for_field(page, "Made on the tab", "tags", ["work"])
    assert task_by_title(page, "Made on the tab").get("start_date") == want


def test_closed_takes_the_tabs_words_but_its_days(page, wiki):
    """Closed, opened from a filter tab, shows the closed tasks of its tags,
    lists and people, whenever they started (not its date words), and its
    link has no count, as with a word in the filter field."""
    save_mine_tabs(page, ("Work", "by:+2 #work"))
    for title, tags in (("Old work", ["work"]), ("Old home", ["home"])):
        page.request.post("/api/tasks", data={"title": title, "tags": tags, "start_date": "2020-01-01"})
        page.request.put(f"/api/tasks/{task_by_title(page, title)['id']}", data={"completed": True})
    page.goto("/tasks?list=mine&view=work")
    expect(page.locator("#task-closed-link")).to_have_text("Closed →")
    open_tab(page, "closed")
    expect(card(page, "Old work")).to_be_visible()
    expect(card(page, "Old home")).to_have_count(0)
    # A reload keeps it of the tab, and of the tab its link goes back to.
    page.reload()
    expect(card(page, "Old work")).to_be_visible()
    expect(card(page, "Old home")).to_have_count(0)
    expect(page.locator("#task-closed-link")).to_have_text("← Back to Work")


def test_the_board_flags_a_day_at_the_shown_tabs_limit(page, wiki):
    """A filter tab's board flags a day at the tab's own limit; Open's at
    its own (none here), never another tab's."""
    save_mine_tabs(page, ("Work", "by:+3 #work", {"group": "day", "limit": "2"}))
    for title in ("One", "Two"):
        page.request.post("/api/tasks", data={"title": title, "tags": ["work"], "start_date": date.today().isoformat()})
    page.goto("/tasks?list=mine&view=work")
    today = page.locator(f".board-day-divider[data-drop-day='{date.today().isoformat()}']")
    expect(today).to_have_class(re.compile(r"\bboard-day--over\b"))
    page.locator("#tasks-tabs [data-view='open']").click()
    page.locator(".tasks-cut [data-group=day]").click()
    expect(today).to_be_visible()
    expect(today).not_to_have_class(re.compile(r"\bboard-day--over\b"))


def test_tasks_link_counts_the_due_tasks_and_opens_focus(page, wiki):
    # The Tasks link counts deadlines (overdue + due today); the tasks opens on Focus.
    # There is no Due section: the counted tasks sit for today's order like
    # any other, marked by their deadline colour.
    today_tabs(page)   # All tasks with a Today, opening on it
    d = lambda n: (date.today() + timedelta(days=n)).isoformat()
    page.request.post("/api/tasks", data={"title": "Overdue", "due_date": d(-2)})
    page.request.post("/api/tasks", data={"title": "Due today", "due_date": d(0)})
    page.request.post("/api/tasks", data={"title": "Started", "start_date": d(-1)})
    page.request.post("/api/tasks", data={"title": "Started, due later",
                                         "start_date": d(0), "due_date": d(5)})
    # No tasks.md: the Tasks module link goes to the built-in /tasks page,
    # which opens on Focus.
    page.goto("/page/main/index")
    tasks = page.locator(".sidebar .module-link[data-module=tasks]")
    expect(tasks.locator(".module-due")).to_have_text("2")
    expect(tasks.locator(".module-focus")).to_have_text("4")
    expect(tasks).to_have_attribute("title", "Tasks: 4 for today · 1 overdue · 1 due today")
    page.locator(".sidebar .lists-rail-item[data-place=all]").click()   # where the sidebar has its names
    expect(page).to_have_url(re.compile(r"/tasks$"))
    expect(page.locator("#tasks-tabs .active")).to_have_text(["Today"])
    expect(page.locator(".task-inbox-divider--only")).to_have_count(0)   # no Due section
    # In Open's order (newest first).
    expect(_focus_titles(page)).to_have_text(["Started, due later", "Started", "Due today", "Overdue"])
    expect(card(page, "Overdue").locator(".task-due")).to_have_class(re.compile(r"\btask-overdue\b"))
    expect(card(page, "Due today").locator(".task-due")).to_have_class(re.compile(r"\btask-due-today\b"))


def test_list_switcher_is_a_capsule_of_pills(page, wiki):
    # One capsule with a border holding pills without one, the current pill
    # shaded. More, the last pill, is one of them.
    page.set_viewport_size(TABLET)   # the row of pills: the sidebar has no names there
    make_list(page, "shop", pin=True)
    make_list(page, "work")
    page.goto("/tasks?list=shop")
    style = lambda sel, *props: page.locator(sel).first.evaluate(
        "(el, props) => props.map(p => getComputedStyle(el)[p])", list(props))
    assert style(".tasks-places-group", "borderTopWidth", "borderTopStyle") == ["1px", "solid"]
    (height, border, ground), (h, b, g) = (style(f".tasks-place{sel}", "height", "borderTopWidth", "backgroundColor")
                                           for sel in ("[aria-current]", ":not([aria-current])"))
    assert height == h == "24px" and border == b == "0px" and ground != g == "rgba(0, 0, 0, 0)"
    # The pills are inside the capsule, on one line.
    group = box_of(page.locator(".tasks-places-group"))
    for b in (box_of(p) for p in page.locator(".tasks-place").all()):
        assert group["x"] < b["x"] and b["x"] + b["width"] < group["x"] + group["width"]
        assert group["y"] < b["y"] and b["y"] + b["height"] < group["y"] + group["height"]


def test_list_switcher_goes_between_the_lists_and_keeps_its_counts(page, wiki):
    # /tasks opens with the switcher above the heading: the lists by name
    # pinned lists as pills, then More with the others and All tasks; its
    # counts follow the task app's writes.
    page.set_viewport_size(TABLET)   # the row of pills: the sidebar has no names there
    list_page(page, wiki, "main/tasks", "# My tasks\n\n[[tasks: list=task view=today pin=1]]\n")
    list_page(page, wiki, "main/shop", "# Shop\n\n[[tasks: list=shop view=today pin=1]]\n")
    today_tabs(page, "task")
    make_list(page, "garden")
    page.request.post("/api/tasks", data={"title": "Milk", "list": "shop", "start_date": date.today().isoformat()})
    page.goto("/tasks?list=shop")
    places = page.locator(".tasks-places .tasks-place")
    expect(places.locator(".tasks-place-label")).to_have_text(["My tasks", "Inbox", "task", "shop", "More"])
    shop = places.and_(page.locator("[data-place='list:shop']"))
    expect(shop).to_have_attribute("aria-current", "page")
    expect(shop.locator(".module-focus")).to_be_hidden()      # a pill has one number: what is due
    expect(page.locator("h1")).to_have_text("List: shop")
    expect(page.locator(".page-foot #backlinks a")).to_have_text(["Shop"])
    # One row, above the heading.
    boxes = [box_of(b) for b in places.all()]
    assert all(abs(b["y"] - boxes[0]["y"]) < 1 for b in boxes)
    assert boxes[0]["y"] + boxes[0]["height"] <= box_of(page.locator("h1"))["y"]
    card(page, "Milk").locator("input[type=checkbox]").check()
    # Done at once; its card stays, ticked, until the view is another one.
    expect(card(page, "Milk")).to_have_class(re.compile(r"\btask-completing\b"))
    wait_until(page, lambda: all(t["title"] != "Milk" for t in page.request.get("/api/tasks").json()))
    page.locator(".tasks-place[data-place='list:task']").click()
    page.wait_for_url(re.compile(r"/tasks\?list=task$"))
    expect(page.locator(".tasks-place[aria-current]")).to_have_attribute("data-place", "list:task")
    expect(page.locator("#tasks-tabs .active")).to_have_text(["Today"])
    # More: the lists that aren't pinned, and All tasks. It opens under its
    # pill, closes on Escape and on a click elsewhere, and names the view
    # the page shows when that is one of its own.
    more = page.locator(".lists-more")
    panel = more.locator(".lists-more-panel")
    expect(panel).to_be_hidden()
    more.locator("summary").click()
    expect(panel.locator(".lists-more-item")).to_have_text(["garden", "All tasks"])
    page.keyboard.press("Escape")
    expect(panel).to_be_hidden()
    expect(more.locator("summary")).to_be_focused()
    more.locator("summary").click()
    page.locator("h1").click()
    expect(panel).to_be_hidden()
    more.locator("summary").click()
    panel.get_by_role("link", name="All tasks").click()
    page.wait_for_url(re.compile(r"/tasks$"))
    expect(page.locator(".tasks-place[aria-current]")).to_have_text("All tasks")
    expect(page.locator("h1")).to_have_text("All tasks")
    page.locator(".lists-more summary").click()
    expect(page.locator(".lists-more-item[aria-current]")).to_have_text("All tasks")
    page.locator(".lists-more-item", has_text="garden").click()
    page.wait_for_url(re.compile(r"/tasks\?list=garden$"))
    expect(page.locator(".tasks-place[aria-current]")).to_have_text("garden")
    expect(page.locator("h1")).to_have_text("List: garden")
    # A page embedding a list shows the list, no switcher.
    page.goto("/page/main/shop")
    expect(card(page, "Milk")).to_have_count(0)
    expect(page.locator(".tasks-places")).to_have_count(0)


def test_a_cards_list_is_a_link_to_the_list(page, wiki):
    # A click on the list a card names opens that list: a real link (so
    # Ctrl+click opens it in a tab), underlined only under the pointer.
    make_list(page, "shop")
    page.request.post("/api/tasks", data={"title": "Milk", "list": "shop"})
    page.request.post("/api/tasks", data={"title": "Loose"})
    page.goto("/tasks?view=open&group=none")
    chip = card(page, "Milk").locator("a.task-tag-list")
    expect(chip).to_have_text("shop")
    expect(chip).to_have_attribute("href", "/tasks?list=shop")
    expect(card(page, "Loose").locator("a")).to_have_count(0)
    assert "underline" not in chip.evaluate("el => getComputedStyle(el).textDecorationLine")
    chip.hover()
    assert "underline" in chip.evaluate("el => getComputedStyle(el).textDecorationLine")
    chip.click()
    page.wait_for_url(re.compile(r"/tasks\?list=shop$"))
    expect(page.locator("h1")).to_contain_text("shop")
    open_tab(page, "open")
    expect(card(page, "Milk")).to_be_visible()
    expect(card(page, "Milk").locator(".task-tag-list")).to_have_count(0)   # the list's own view doesn't repeat it


@pytest.mark.task_dialog
def test_tasks_link_shows_my_tasks(page, wiki):
    # The Tasks link opens My tasks, one task app of the signed-in user's
    # tasks (their Inbox, their own lists but one left out, the shared tasks
    # assigned to them), and counts what it shows; a pin decides nothing
    # about it, the switcher marks the pinned lists with one. A new task
    # there goes to the Inbox, and the dialog says so.
    me = settings.TEST_USER
    list_page(page, wiki, "main/tasks", "# My tasks\n\n[[tasks: list=task view=today pin=default]]\n")
    list_page(page, wiki, "main/shop", "# Shop\n\n[[tasks: list=shop view=today pin=1]]\n")
    wiki.write("main/garden", "# Garden\n")
    today = date.today().isoformat()

    def post(**task):
        resp = page.request.post("/api/tasks", data={"due_date": today, **task})
        assert resp.ok, resp.text()
    post(title="Milk", list="shop", assignee=me)
    post(title="Bread", list="shop")                       # a shared task of no one's: not among them
    post(title="Report", list="task", assignee=me)
    post(title="Loose")                                    # in the Inbox: among them
    make_list(page, "cellar")
    post(title="Shelves", list="cellar", assignee=me)      # a list not pinned: among them
    make_list(page, "attic", private=True, pin=True)
    assert page.request.post("/api/tasks/settings", data={"list": "private/attic", "set": {"home": "off"}}).ok
    post(title="Boxes", list="private/attic")              # a list left out, though pinned: not among them
    page.goto("/page/main/garden")
    tasks = page.locator(".sidebar .module-link[data-module=tasks]")
    expect(tasks.locator(".module-due")).to_have_text("4")
    tasks.click()
    page.wait_for_url(re.compile(r"/tasks\?list=mine$"))
    expect(tasks).to_have_attribute("aria-current", "page")
    expect(page.locator("h1")).to_have_text("My tasks")
    line = page.locator(".tasks-mine-line")
    expect(line).to_have_text("Your own tasks and what is assigned to you, but the lists left out of it (Private / attic).")
    expect(line.locator("a")).to_have_attribute("href", "/tasks?list=private/attic")
    expect(page.locator(".tasks-pinned-lists")).to_have_count(0)
    expect(page.locator(".tasks-app")).to_have_count(1)
    expect(card(page, "Report")).to_be_visible()
    expect(card(page, "Milk")).to_be_visible()
    expect(card(page, "Loose")).to_be_visible()
    expect(card(page, "Shelves")).to_be_visible()
    expect(card(page, "Boxes")).to_have_count(0)
    expect(card(page, "Bread")).to_have_count(0)
    # Each card says which list it is in; one in the Inbox says nothing.
    expect(card(page, "Milk").locator(".task-tag-list")).to_have_text("shop")
    expect(card(page, "Loose").locator(".task-tag-list")).to_have_count(0)
    expect(page.locator(".tasks-place-pinned .tasks-place-label")).to_have_text(["task", "shop", "Private / attic"])
    expect(page.locator(".tasks-place-first")).to_have_count(0)        # no pill is where new tasks go
    expect(page.locator(".tasks-place[aria-current]")).to_have_attribute("data-place", "mine")
    # Filed into the list that is left out, a task leaves, and the notice says where it went.
    card(page, "Loose").dblclick()
    edit = page.locator(".task-edit-modal[open]")
    edit.locator("select[id^=task-edit-list]").select_option("private/attic")
    edit.get_by_role("button", name="Save").click()
    expect(card(page, "Loose")).to_have_count(0)
    expect(page.get_by_text("Saved to list “Private / attic”.")).to_be_visible()
    expect(tasks.locator(".module-due")).to_have_text("3")
    page.locator("#task-add-btn").click()
    modal = page.locator(".task-edit-modal[open]")
    target = modal.locator(".task-edit-target")
    lists = modal.locator("select[id^=task-edit-list]")
    expect(lists).to_have_value("")
    expect(target).to_have_text("Adds to your Inbox: only you see it.")
    expect(target).not_to_have_class(re.compile("task-edit-target-warn"))
    # The target follows the List field; a #word in the title is a tag,
    # even one that names a list.
    lists.select_option("task")
    expect(target).to_have_text("Adds to the list task: the main space sees it.")
    lists.select_option("shop")
    expect(target).to_have_text("Adds to the list shop: the main space sees it.")
    lists.select_option("")
    expect(target).to_have_text("Adds to your Inbox: only you see it.")
    modal.locator("[id^=task-edit-title]").fill("Eggs #shop #weekly")
    expect(target).to_have_text("Adds to your Inbox: only you see it.")
    expect(lists).to_have_value("")
    expect(modal.locator("[id^=task-edit-quick]")).to_have_text("#shop · #weekly")
    modal.locator("[id^=task-edit-title]").press("Enter")
    expect(card(page, "Eggs")).to_be_visible()
    eggs = next(t for t in page.request.get("/api/tasks").json() if t["title"] == "Eggs")
    assert (eggs.get("list") or "", eggs["tags"]) == ("", ["shop", "weekly"])
    # Editing a task: no target line.
    card(page, "Eggs").dblclick()
    expect(page.locator(".task-edit-modal[open] .task-edit-target")).to_be_hidden()


def test_tasks_page_opens_linked_task_and_lists(page, wiki):
    # /tasks is one built-in main tasks, whatever embeds the wiki's pages have.
    wiki.write("main/tasks", "# Tasks\n\n[[tasks: tag=work]]\n\n[[tasks: view=open group=day]]\n")
    make_list(page, "groceries")
    tid = page.request.post("/api/tasks", data={"title": "Untagged"}).json()["id"]
    page.request.post("/api/tasks", data={"title": "Milk", "list": "groceries"})
    page.goto(f"/tasks?task={tid}&view=open")
    expect(page.locator(".tasks-app")).to_have_count(1)
    expect(page.locator("#tasks-tabs .active")).to_have_text(["Open"])
    expect(card(page, "Untagged")).to_have_class(re.compile(r"\btask-selected\b"))
    expect(card(page, "Milk")).to_be_visible()     # list tasks too: it's every task

    page.goto("/tasks?list=groceries&view=open&group=none")
    expect(page.locator("h1")).to_have_text("List: groceries")
    expect(card(page, "Milk")).to_be_visible()
    expect(card(page, "Untagged")).to_have_count(0)


def test_search_modal_lists_the_tasks(page, wiki):
    page.goto("/page/main/index")
    page.keyboard.press("Control+p")
    page.locator("#modal-filter").fill("tasks")
    expect(page.locator(".page-list-item").first).to_contain_text("Tasks")
    page.locator("#modal-filter").press("Enter")
    expect(page).to_have_url(re.compile(r"/tasks$"))
    expect(page.locator(".tasks-app")).to_have_count(1)


def test_empty_focus_offers_planning(page, wiki):
    today_tabs(page)   # All tasks with a Today, opening on it
    wiki.write("main/tasks", "# Tasks\n\n[[tasks:]]\n")
    page.goto("/page/main/tasks?view=open&group=none")
    open_tab(page, "focus")
    expect(page.locator(".tasks-empty")).to_contain_text("Nothing planned for today")
    page.get_by_role("button", name="Plan your day").click()
    expect(page.locator("#tasks-tabs .active")).to_have_text(["Open"])


def test_past_start_date_reads_since(page, wiki):
    # The plan date is a start date, so a past one reads "since Sep 21" —
    # not "planned 5d ago", and not styled as stale/overdue.
    today_tabs(page)   # All tasks with a Today, opening on it
    start = date.today() - timedelta(days=5)
    long_ago = date(date.today().year - 1, 3, 4)
    page.request.post("/api/tasks", data={"title": "Started", "start_date": start.isoformat()})
    page.request.post("/api/tasks", data={"title": "Started last year", "start_date": long_ago.isoformat()})
    wiki.write("main/tasks", "# Tasks\n\n[[tasks:]]\n")
    page.goto("/page/main/tasks?view=open&group=none")
    open_tab(page, "focus")
    chip = card(page, "Started").locator(".task-start-info")
    has_icon(chip, "start", "Start")
    expect(chip).to_have_text(f"since {start.strftime('%b')} {start.day}")
    expect(card(page, "Started last year").locator(".task-start-info")).to_have_text(
        f"since Mar 4, {long_ago.year}")
    # Every date of a card is written that way, never ISO: a later start, a
    # deadline, and the day a closed task was done.
    later, due = date.today() + timedelta(days=40), date.today() + timedelta(days=45)
    short = lambda d: f"{d.strftime('%b')} {d.day}" + ("" if d.year == date.today().year else f", {d.year}")
    page.request.post("/api/tasks", data={"title": "Later", "start_date": later.isoformat(), "due_date": due.isoformat()})
    page.request.post("/api/tasks", data={"title": "Done one"})
    page.request.put(f"/api/tasks/{task_by_title(page, 'Done one')['id']}", data={"completed": True})
    page.reload()
    open_tab(page, "open")
    expect(card(page, "Later").locator(".task-start-info")).to_have_text(short(later))
    has_icon(card(page, "Later").locator(".task-due"), "due", "Due")
    expect(card(page, "Later").locator(".task-due")).to_have_text(short(due))
    page.locator("#task-closed-link").click()
    done = card(page, "Done one").locator(".task-date-info", has_text="done:")
    expect(done).to_have_text(f"done: {short(date.today())}")
    assert done.get_attribute("title") == date.today().isoformat()
    page.locator("#task-closed-link").click()
    open_tab(page, "focus")
    chip = card(page, "Started").locator(".task-start-info")
    color = chip.evaluate("el => getComputedStyle(el).color")
    muted = chip.evaluate("""el => { const p = document.createElement('span');
        p.style.color = 'var(--muted)'; el.parentNode.appendChild(p);
        const c = getComputedStyle(p).color; p.remove(); return c; }""")
    assert color == muted, (color, muted)   # plain muted meta colour, no stale red


def section_of(page, title: str) -> str:
    """The drop-bucket key of the board section a card sits in ('' if display-only)."""
    return card(page, title).evaluate(
        "el => { let li = el; while (li && !li.classList.contains('board-day-divider'))"
        " li = li.previousElementSibling; return li ? (li.dataset.dropBucket || li.textContent) : null; }")


def test_board_groups_by_start_date(page, wiki):
    today = date.today()
    page.request.post("/api/tasks", data={"title": "Started earlier",
                                         "start_date": (today - timedelta(days=4)).isoformat()})
    page.request.post("/api/tasks", data={"title": "Deadline only",
                                         "due_date": (today + timedelta(days=2)).isoformat()})
    page.request.post("/api/tasks", data={"title": "Missed",
                                         "due_date": (today - timedelta(days=1)).isoformat()})
    page.set_viewport_size({"width": 1280, "height": 1400})
    open_board(page, wiki)
    # A past start date means "available since": not Overdue, but today's
    # load (it is for today) — on Today, carried over.
    assert section_of(page, "Started earlier") == today.isoformat()
    expect(page.locator(".board-day-divider", has_text="Carried over")).to_have_count(0)
    # A deadline alone is not a plan: the task waits in Unplanned, not on its due day.
    assert section_of(page, "Deadline only") == "unplanned"
    # A missed deadline has no section of its own: without a start date the
    # task heads Unplanned, counted red in its header.
    assert section_of(page, "Missed") == "unplanned"
    expect(page.locator(".board-day-divider[data-drop-bucket='unplanned'] .board-day-overdue")).to_have_text("1 overdue")


def test_today_counts_its_carried_over_tasks_and_a_drop_commits_again(page, wiki):
    today = date.today().isoformat()
    for title, days in (("Slipped", 3), ("Slipped long", 9)):
        page.request.post("/api/tasks", data={"title": title,
                                             "start_date": (date.today() - timedelta(days=days)).isoformat()})
    page.request.post("/api/tasks", data={"title": "Fresh today", "start_date": today})
    page.set_viewport_size({"width": 1280, "height": 1400})
    open_board(page, wiki)
    header = page.locator(f".board-day-divider[data-drop-day='{today}']")
    # Today's count is its whole load, carried-over tasks included.
    expect(header.locator(".board-day-count")).to_have_text("3")
    carried = header.locator(".board-day-carried")
    expect(carried).to_have_text("2 carried")
    carried.click()
    menu = page.locator(".task-menu")
    expect(menu.locator(".task-menu-title")).to_contain_text("Carried over")
    expect(menu.get_by_role("menuitem")).to_have_text(["Slipped long", "Slipped"])
    page.keyboard.press("Escape")
    # Dropped on Today's own heading, a carried-over task starts today again.
    card(page, "Slipped").drag_to(header)
    wait_for_field(page, "Slipped", "start_date", today)
    expect(carried).to_have_text("1 carried")


def test_day_header_counts_deadlines_and_lists_them(page, wiki):
    day = (date.today() + timedelta(days=3)).isoformat()
    page.request.post("/api/tasks", data={"title": "Report", "due_date": day})
    page.request.post("/api/tasks", data={"title": "Slides", "due_date": day,
                                         "start_date": date.today().isoformat()})
    page.set_viewport_size({"width": 1280, "height": 1400})
    open_board(page, wiki)
    header = page.locator(f".board-day-divider[data-drop-day='{day}']")
    due = header.locator(".board-day-due")
    expect(due).to_have_text("2 due")
    expect(header.locator(".board-day-count")).to_have_text("0")   # cards stay put
    expect(page.locator(".board-day-divider[data-drop-day] .board-day-due")).to_have_count(1)
    due.click()
    menu = page.locator(".task-menu")
    expect(menu.locator(".task-menu-title")).to_contain_text("Due")
    expect(menu.get_by_role("menuitem")).to_have_count(2)
    menu.get_by_role("menuitem", name="Report").click()
    expect(card(page, "Report")).to_have_class(re.compile(r"\btask-selected\b"))


def fold(page, bucket: str):
    page.locator(f".board-day-divider[data-drop-bucket='{bucket}'] .board-day-fold").click()


def test_folded_section_hides_its_cards_and_is_remembered(page, wiki):
    page.request.post("/api/tasks", data={"title": "Loose one"})
    page.request.post("/api/tasks", data={"title": "Loose two"})
    page.request.post("/api/tasks", data={"title": "Today one", "start_date": date.today().isoformat()})
    open_board(page, wiki)
    header = page.locator(".board-day-divider[data-drop-bucket='unplanned']")
    fold(page, "unplanned")
    expect(card(page, "Loose one")).to_have_count(0)
    expect(header).to_have_class(re.compile(r"\bboard-day--folded\b"))
    expect(header.locator(".board-day-count")).to_have_text("2")
    expect(header.locator(".board-day-fold")).to_have_attribute("aria-expanded", "false")
    # j skips the folded section: the first card it selects is Today's.
    page.keyboard.press("j")
    expect(card(page, "Today one")).to_have_class(re.compile(r"\btask-selected\b"))
    page.goto("/page/main/tasks?view=open&group=day")   # the same tasks: folding is remembered per task list
    expect(card(page, "Today one")).to_be_visible()
    expect(card(page, "Loose one")).to_have_count(0)
    fold(page, "unplanned")
    expect(card(page, "Loose two")).to_be_visible()


def test_whole_header_folds_but_due_count_opens_its_list(page, wiki):
    day = (date.today() + timedelta(days=2)).isoformat()
    page.request.post("/api/tasks", data={"title": "On the day", "start_date": day, "due_date": day})
    open_board(page, wiki)
    header = page.locator(f".board-day-divider[data-drop-day='{day}']")
    header.locator(".board-day-due").click()
    expect(page.locator(".task-menu")).to_be_visible()
    page.keyboard.press("Escape")
    expect(card(page, "On the day")).to_be_visible()       # the due count didn't fold
    header.locator(".board-day-count").click()              # far from the label
    expect(card(page, "On the day")).to_have_count(0)
    header.click()
    expect(card(page, "On the day")).to_be_visible()


@pytest.mark.parametrize("embed", ["list=task", "tag=task"])
def test_list_and_tag_taskss_fold_too(page, wiki, embed):
    # Regression: the embed's locked filter chip (the list's, #task) counted
    # as the viewer filtering, which shows every section, so nothing could fold.
    make_list(page, "task")
    page.request.post("/api/tasks", data={"title": "Loose", "list": "task", "tags": ["task"]})
    wiki.write("main/tasks", f"# Tasks\n\n[[tasks: {embed}]]\n")
    page.goto("/page/main/tasks?view=open&group=day")
    expect(card(page, "Loose")).to_be_visible()
    fold(page, "unplanned")
    expect(card(page, "Loose")).to_have_count(0)
    filter_field(page).fill("loo")         # the viewer's own filter
    expect(card(page, "Loose")).to_be_visible()


def test_folded_section_still_takes_drops(page, wiki):
    page.request.post("/api/tasks", data={"title": "Loose"})
    page.request.post("/api/tasks", data={"title": "Planned", "start_date": tomorrow()})
    page.set_viewport_size({"width": 1280, "height": 1400})
    open_board(page, wiki)
    fold(page, "unplanned")
    card(page, "Planned").drag_to(page.locator(".board-day-divider[data-drop-bucket='unplanned']"))
    wait_for_field(page, "Planned", "start_date", None)
    expect(page.locator(".board-day-divider[data-drop-bucket='unplanned'] .board-day-count")).to_have_text("2")
    expect(card(page, "Planned")).to_have_count(0)


def test_filter_shows_folded_sections(page, wiki):
    page.request.post("/api/tasks", data={"title": "Hidden match"})
    open_board(page, wiki)
    fold(page, "unplanned")
    expect(card(page, "Hidden match")).to_have_count(0)
    filter_field(page).fill("match")
    expect(card(page, "Hidden match")).to_be_visible()
    expect(page.locator(".board-day-fold")).to_have_count(0)


def test_task_link_unfolds_its_section(page, wiki):
    tid = page.request.post("/api/tasks", data={"title": "Linked"}).json()["id"]
    open_board(page, wiki)
    fold(page, "unplanned")
    expect(card(page, "Linked")).to_have_count(0)
    page.goto(f"/tasks?view=open&group=day&task={tid}")
    expect(card(page, "Linked")).to_have_class(re.compile(r"\btask-selected\b"))


def test_new_task_unfolds_its_section(page, wiki):
    page.request.post("/api/tasks", data={"title": "Loose"})
    open_board(page, wiki)
    fold(page, "unplanned")
    page.locator("#task-add-btn").click()
    page.locator("#task-edit-title").fill("Fresh")
    page.locator("#task-edit-modal").get_by_role("button", name="Save").click()
    expect(card(page, "Fresh")).to_have_class(re.compile(r"\btask-selected\b"))
    expect(card(page, "Loose")).to_be_visible()


def test_number_keys_start_selected_tasks_on_that_day(page, wiki):
    page.request.post("/api/tasks", data={"title": "First"})
    page.request.post("/api/tasks", data={"title": "Second"})
    page.request.post("/api/tasks", data={"title": "Third"})
    open_board(page, wiki)
    card(page, "First").locator(".task-title").click()
    page.keyboard.press("3")
    wait_for_field(page, "First", "start_date", (date.today() + timedelta(days=2)).isoformat())
    # Several at once, with one undo.
    card(page, "Second").locator(".task-title").click()
    card(page, "Third").locator(".task-title").click(modifiers=["Shift"])
    page.keyboard.press("2")
    wait_for_field(page, "Second", "start_date", tomorrow())
    wait_for_field(page, "Third", "start_date", tomorrow())
    expect(page.locator(".task-undo-toast")).to_contain_text("2 tasks start tomorrow")
    page.keyboard.press("0")
    wait_for_field(page, "Second", "start_date", None)
    wait_for_field(page, "Third", "start_date", None)
    # The undo is armed once the write's response is in, a moment after the
    # server has it: Ctrl+Z before that would undo the step before.
    expect(page.locator(".task-undo-toast")).to_contain_text("2 tasks unplanned")
    # In the filter field Ctrl+Z is the field's own: the task stays as it is.
    filter_field(page).focus()
    page.keyboard.press("Control+z")
    page.wait_for_timeout(300)
    assert task_by_title(page, "Second")["start_date"] is None
    page.locator("#task-filter-search").blur()
    page.keyboard.press("Control+z")
    wait_for_field(page, "Second", "start_date", tomorrow())


def test_every_quick_start_is_one_rule(page, wiki):
    # f, F, the card's 📅 and a drop on a day set a start date as 1–7 do
    # (startOn): for the selection, with one undo, and nothing toggles.
    # (f and F were one task's, cleared the date when pressed again and had
    # no undo; the picker and the drop had none either.)
    for title in ("First", "Second", "Third"):
        page.request.post("/api/tasks", data={"title": title})
    open_board(page, wiki)
    toast = page.locator(".task-undo-toast")
    today = date.today().isoformat()

    # f: today, with an undo; again changes nothing.
    card(page, "First").locator(".task-title").click()
    page.keyboard.press("f")
    wait_for_field(page, "First", "start_date", today)
    expect(toast).to_contain_text("Starts Today")
    page.keyboard.press("f")
    page.wait_for_timeout(300)
    assert task_by_title(page, "First")["start_date"] == today      # no toggle
    page.keyboard.press("Control+z")
    wait_for_field(page, "First", "start_date", None)

    # F on several: all of them tomorrow, one undo.
    card(page, "Second").locator(".task-title").click()
    card(page, "Third").locator(".task-title").click(modifiers=["Shift"])
    page.keyboard.press("F")
    wait_for_field(page, "Second", "start_date", tomorrow())
    wait_for_field(page, "Third", "start_date", tomorrow())
    expect(toast).to_contain_text("2 tasks start tomorrow")
    toast.locator(".task-undo-btn").click()
    wait_for_field(page, "Second", "start_date", None)
    wait_for_field(page, "Third", "start_date", None)

    # A drop on a day: an undo too.
    card(page, "First").drag_to(page.locator(".board-day-divider[data-drop-day]", has_text="Tomorrow"))
    wait_for_field(page, "First", "start_date", tomorrow())
    expect(toast).to_contain_text("Starts Tomorrow")
    toast.locator(".task-undo-btn").click()
    wait_for_field(page, "First", "start_date", None)

    # The card's 📅: the same.
    page.keyboard.press("Escape")
    card(page, "First").locator(".task-title").click()
    page.keyboard.press("f")
    wait_for_field(page, "First", "start_date", today)
    card(page, "First").hover()                      # in Today's section the date shows under the pointer
    card(page, "First").locator(".task-start-info").click()
    pick_date(page.locator(".tasks-datepicker"), _day(2))
    wait_for_field(page, "First", "start_date", _day(2))
    expect(toast).to_contain_text("Starts")
    toast.locator(".task-undo-btn").click()
    wait_for_field(page, "First", "start_date", today)


def test_undo_waits_for_the_write_it_belongs_to(page, wiki):
    # A bulk start writes first and arms its undo after the response: Ctrl+Z
    # in between does nothing, instead of undoing the step before.
    page.request.post("/api/tasks", data={"title": "Second"})
    page.request.post("/api/tasks", data={"title": "Third"})
    open_board(page, wiki)
    card(page, "Second").locator(".task-title").click()
    card(page, "Third").locator(".task-title").click(modifiers=["Shift"])
    page.keyboard.press("2")
    expect(page.locator(".task-undo-toast")).to_contain_text("2 tasks start tomorrow")
    held = []
    page.route("**/api/tasks/batch-update", lambda route: held.append(route))
    page.keyboard.press("0")
    wait_until(page, lambda: held, settled=False)
    assert len(held) == 1
    page.keyboard.press("Control+z")
    page.wait_for_timeout(300)
    assert len(held) == 1  # no undo request went out
    held[0].continue_()
    page.unroute("**/api/tasks/batch-update")
    expect(page.locator(".task-undo-toast")).to_contain_text("2 tasks unplanned")
    wait_for_field(page, "Second", "start_date", None)
    page.keyboard.press("Control+z")
    wait_for_field(page, "Second", "start_date", tomorrow())
    wait_for_field(page, "Third", "start_date", tomorrow())


def open_edit(page, title: str):
    card(page, title).locator(".task-title").click(button="right")
    page.get_by_role("menuitem", name="Edit…").click()
    modal = page.locator("#task-edit-modal")
    expect(modal).to_be_visible()
    return modal


def test_modal_days_before_due_sets_start_date(page, wiki):
    page.request.post("/api/tasks", data={"title": "Report", "due_date": "2099-01-10"})
    wiki.write("main/tasks", "# Tasks\n\n[[tasks:]]\n")
    page.goto("/page/main/tasks?view=open&group=none")
    modal = open_edit(page, "Report")
    lead = modal.locator("#task-edit-lead")
    expect(lead).to_be_hidden()                       # shown once asked for
    modal.locator("#task-edit-more-lead").click()
    expect(lead).to_be_focused()
    expect(lead).to_have_value("")
    lead.fill("3")
    expect(modal.locator("#task-edit-start")).to_have_value("2099-01-07")
    modal.get_by_role("button", name="Save").click()
    wait_for_field(page, "Report", "start_date", "2099-01-07")
    assert "defer_days" not in task_by_title(page, "Report")

    # Reopening shows the gap between the two stored dates.
    open_edit(page, "Report")
    expect(lead).to_have_value("3")


def test_modal_lead_disabled_without_due_date(page, wiki):
    page.request.post("/api/tasks", data={"title": "Undated"})
    wiki.write("main/tasks", "# Tasks\n\n[[tasks:]]\n")
    page.goto("/page/main/tasks?view=open&group=none")
    modal = open_edit(page, "Undated")
    expect(page.locator("#task-edit-lead")).to_be_disabled()
    # Nor is it offered: the line of more fields has no "Days before due".
    expect(modal.locator("#task-edit-more-keep")).to_be_visible()
    expect(modal.locator("#task-edit-more-lead")).to_be_hidden()


# ── Stale-tab refresh ────────────────────────────────────────────────────────
# A task list tab can stay open for days; coming back to it reloads the tasks.

def _tasks_with_one_task(page, wiki):
    page.request.post("/api/tasks", data={"title": "Loaded"})
    wiki.write("main/tasks", "# Tasks\n\n[[tasks:]]\n")
    page.goto("/page/main/tasks?view=open&group=none")
    expect(card(page, "Loaded")).to_be_visible()
    # Changed elsewhere (another device) while this tab sat in the background.
    page.request.post("/api/tasks", data={"title": "Added elsewhere"})


def test_tasks_refreshes_when_tab_becomes_visible(page, wiki):
    _tasks_with_one_task(page, wiki)
    page.wait_for_timeout(300)
    expect(card(page, "Added elsewhere")).to_have_count(0)   # no polling
    page.evaluate("document.dispatchEvent(new Event('visibilitychange'))")
    expect(card(page, "Added elsewhere")).to_be_visible()


def test_tasks_show_what_someone_else_changed_within_a_minute(page, wiki):
    """The page asks for the due count every minute while it is used; its
    Zone-Tasks word is another one after a write elsewhere, and the lists
    load again. A list that is busy (its dialog open) is told the next
    minute."""
    page.clock.install()
    page.request.post("/api/tasks", data={"title": "Loaded"})
    wiki.write("main/tasks", "# Tasks\n\n[[tasks:]]\n")
    page.goto("/page/main/tasks?view=open&group=none")
    expect(card(page, "Loaded")).to_be_visible()
    # Nothing changed: a minute later the list is as it was (no reload).
    page.mouse.move(10, 10)
    with page.expect_response(lambda r: "/api/tasks/due-count" in r.url):
        page.clock.fast_forward(61_000)
    page.request.post("/api/tasks", data={"title": "Added elsewhere"})
    # Busy: the edit dialog is open, so the list waits …
    card(page, "Loaded").locator(".task-title").click(button="right")
    page.get_by_role("menuitem", name="Edit…").click()
    expect(page.locator("#task-edit-modal")).to_be_visible()
    page.mouse.move(20, 20)
    with page.expect_response(lambda r: "/api/tasks/due-count" in r.url):
        page.clock.fast_forward(61_000)
    expect(card(page, "Added elsewhere")).to_have_count(0)
    # … and is told again the minute after it is closed.
    page.keyboard.press("Escape")
    expect(page.locator("#task-edit-modal")).to_be_hidden()
    page.mouse.move(30, 30)
    page.clock.fast_forward(61_000)
    expect(card(page, "Added elsewhere")).to_be_visible()


def test_a_long_list_of_every_task_loads_again_every_five_minutes(page, wiki):
    """All tasks of a team is thousands of tasks, and some task changes every
    minute: such a list is told of a change once and loads again when five
    minutes have passed since it last did."""
    page.clock.install()
    _many_tasks(wiki, 160)
    page.goto("/tasks?view=open&group=none")
    expect(card(page, "Task 000")).to_be_visible()
    page.request.post("/api/tasks", data={"title": "Added elsewhere"})
    page.mouse.move(10, 10)
    with page.expect_response(lambda r: "/api/tasks/due-count" in r.url):
        page.clock.fast_forward(61_000)
    page.clock.fast_forward(61_000)
    expect(card(page, "Added elsewhere")).to_have_count(0)
    with page.expect_response(lambda r: r.url.endswith("/api/tasks")):
        page.clock.fast_forward(200_000)
    expect(card(page, "Added elsewhere")).to_be_visible()


def test_a_closed_task_is_deleted_for_good_from_its_menu(page, wiki):
    """Delete for good… in a closed task's menu asks first and then takes
    the task out of the wiki; an open task has no such entry (Won't do
    closes it)."""
    done = page.request.post("/api/tasks", data={"title": "Made by mistake"}).json()
    page.request.put(f"/api/tasks/{done['id']}", data={"wont_do": True})
    page.request.post("/api/tasks", data={"title": "Still open"})
    page.goto("/tasks?view=open&group=none")
    card(page, "Still open").locator(".task-title").click(button="right")
    expect(page.get_by_role("menuitem", name="Won't do")).to_be_visible()
    expect(page.get_by_role("menuitem", name="Delete for good…")).to_have_count(0)
    page.keyboard.press("Escape")
    page.goto("/tasks?view=closed")
    card(page, "Made by mistake").locator(".task-title").click(button="right")
    page.once("dialog", lambda d: d.dismiss())
    page.get_by_role("menuitem", name="Delete for good…").click()
    expect(card(page, "Made by mistake")).to_be_visible()
    card(page, "Made by mistake").locator(".task-title").click(button="right")
    page.once("dialog", lambda d: d.accept())
    page.get_by_role("menuitem", name="Delete for good…").click()
    expect(card(page, "Made by mistake")).to_have_count(0)
    assert page.request.get("/api/tasks/closed").json() == []


@pytest.mark.task_dialog
def test_a_series_occurrence_links_to_the_one_before(page, wiki):
    """Comments stay on the occurrence they were written on; the next one's
    History ends with a link to it."""
    first = page.request.post("/api/tasks", data={"title": "Water the plants", "rec_type": "daily", "due_date": date.today().isoformat()}).json()
    page.request.post(f"/api/tasks/{first['id']}/comments", data={"text": "The fern needs more"})
    page.request.put(f"/api/tasks/{first['id']}", data={"completed": True})
    page.goto("/tasks?view=open&group=none")
    card(page, "Water the plants").locator(".task-title").dblclick()
    modal = page.locator("#task-edit-modal")
    expect(modal).to_be_visible()
    expect(modal.locator(".task-comment-body")).to_have_count(0)
    modal.locator("#task-edit-history summary").click()
    link = modal.locator(".task-history-before")
    expect(link).to_have_text("The occurrence before →")
    assert first["id"] in link.get_attribute("href") and "view=closed" in link.get_attribute("href")


def test_tab_is_the_browsers_on_a_page_that_embeds_a_list(page, wiki):
    """Tab goes through the tabs on the Tasks page, and on any page while a
    task is selected or the focus is in the list; on a page that only embeds
    a list it stays what it is everywhere, the way to the next link or
    field."""
    today_tabs(page)
    page.request.post("/api/tasks", data={"title": "One"})
    wiki.write("main/notes", "# Notes\n\n[A link](/page/main/index)\n\n[[tasks: view=open group=none]]\n")
    page.goto("/page/main/notes")
    expect(card(page, "One")).to_be_visible()
    active = page.locator("#tasks-tabs .active")
    expect(active).to_have_text(["Open"])
    page.keyboard.press("Tab")
    expect(active).to_have_text(["Open"])                 # the page's Tab
    card(page, "One").locator(".task-title").click()
    page.keyboard.press("Tab")
    expect(active).to_have_text(["Today"])


def test_a_link_names_the_tab_and_how_open_shows_its_tasks(page, wiki):
    """?view= says the tab (today, open), ?group= how the Open tab shows its
    tasks; view=open alone opens it as the view's own group says (the board
    by day). The names of before 2026-11 (focus, plan) are no view's: such
    a link opens the default tab, here its Opens on."""
    today_tabs(page)
    page.request.post("/api/tasks", data={"title": "One", "start_date": date.today().isoformat()})
    active = page.locator("#tasks-tabs .active")
    pressed = page.locator(".tasks-cut [aria-pressed='true']")
    page.goto("/tasks?view=open")
    expect(active).to_have_text(["Open"])
    expect(pressed).to_have_text(["Plan"])
    page.goto("/tasks?view=open&group=none")
    expect(active).to_have_text(["Open"])
    expect(pressed).to_have_text(["Flat"])
    expect(page.locator(".board-day-divider")).to_have_count(0)
    page.goto("/tasks?view=today")
    expect(active).to_have_text(["Today"])
    for old in ("focus", "plan", "week"):
        page.goto("/tasks?view=open&group=none")
        expect(active).to_have_text(["Open"])
        page.evaluate("sessionStorage.clear()")
        page.goto(f"/tasks?view={old}")
        expect(card(page, "One")).to_be_visible()
        expect(active).to_have_text(["Today"])


def test_today_of_your_inbox_has_no_grouping_to_choose(page, wiki):
    """Today offers one list where every task is yours and there is no
    list to group by (your own Inbox); the control shows on the Open tab,
    which has Flat and Plan."""
    today_tabs(page, "inbox", opens_on="")
    page.request.post("/api/tasks", data={"title": "One", "start_date": date.today().isoformat()})
    page.goto("/tasks?list=inbox&view=today")
    expect(card(page, "One")).to_be_visible()
    expect(page.locator(".tasks-cut")).to_be_hidden()
    page.locator('#tasks-tabs [data-view="open"]').click()
    expect(page.locator(".tasks-cut button:visible")).to_have_text(["Flat", "Plan"])


def test_save_writes_only_what_was_changed_in_the_dialog(page, wiki):
    """Two people on one task: Save sends the fields changed in this dialog,
    so what someone else changed meanwhile stays; a text both changed is
    refused, and the dialog comes back with what was typed."""
    task = page.request.post("/api/tasks", data={"title": "Shared work", "description": "first"}).json()
    wiki.write("main/tasks", "# Tasks\n\n[[tasks:]]\n")
    page.goto("/page/main/tasks?view=open&group=none")
    card(page, "Shared work").locator(".task-title").click(button="right")
    page.get_by_role("menuitem", name="Edit…").click()
    modal = page.locator("#task-edit-modal")
    expect(modal).to_be_visible()
    # Meanwhile, elsewhere: a deadline and a tag.
    page.request.put(f"/api/tasks/{task['id']}", data={"due_date": "2031-05-06", "tags": ["elsewhere"]})
    modal.locator("#task-edit-title").fill("Shared work, renamed")
    with page.expect_request(lambda r: r.method == "PUT" and r.url.endswith(task["id"])) as sent:
        modal.get_by_role("button", name="Save").click()
    assert sent.value.post_data_json == {"title": "Shared work, renamed", "was": {"title": "Shared work"}}
    expect(modal).to_be_hidden()
    wait_until(page, lambda: page.request.get("/api/tasks").json()[0]["title"] == "Shared work, renamed")
    got = page.request.get("/api/tasks").json()[0]
    assert got["due_date"] == "2031-05-06" and got["tags"] == ["elsewhere"] and got["description"] == "first"
    # Nothing changed: nothing is sent.
    card(page, "Shared work, renamed").locator(".task-title").click(button="right")
    page.get_by_role("menuitem", name="Edit…").click()
    puts = []
    page.on("request", lambda r: puts.append(r) if r.method == "PUT" else None)
    modal.get_by_role("button", name="Save").click()
    expect(modal).to_be_hidden()
    page.wait_for_timeout(200)
    assert not puts
    # The description changed by both: refused, and the dialog is back with what was typed.
    card(page, "Shared work, renamed").locator(".task-title").click(button="right")
    page.get_by_role("menuitem", name="Edit…").click()
    page.request.put(f"/api/tasks/{task['id']}", data={"description": "theirs"})
    task_notes(modal).set_text("mine")
    modal.get_by_role("button", name="Save").click()
    expect(page.get_by_text("Someone changed this task's description")).to_be_visible()
    expect(modal).to_be_visible()
    task_notes(modal).expect_text("mine")
    assert page.request.get("/api/tasks").json()[0]["description"] == "theirs"


@pytest.mark.task_dialog
def test_ctrl_s_and_ctrl_enter_save_the_task_dialog(page, wiki):
    """Ctrl+S and Ctrl+Enter, typed in the title or the description, save
    the task and close the dialog, as its Save does."""
    task = page.request.post("/api/tasks", data={"title": "Draft 0", "description": "Text 0"}).json()
    page.goto("/tasks?view=open&group=none")
    modal = page.locator("#task-edit-modal")
    title, notes = modal.locator("#task-edit-title"), task_notes(modal)
    presses = [(key, field) for key in ("Control+s", "Control+Enter") for field in (title, notes)]
    for n, (key, field) in enumerate(presses, 1):
        open_edit(page, f"Draft {n - 1}")
        title.fill(f"Draft {n}")
        notes.set_text(f"Text {n}")
        field.focus()
        field.press(key)
        expect(modal).to_be_hidden()
        wait_for_field(page, f"Draft {n}", "description", f"Text {n}")
        expect(card(page, f"Draft {n}")).to_be_visible()
        settle(page)
    assert [t["id"] for t in page.request.get("/api/tasks").json()] == [task["id"]]   # saved, not made anew


def test_tasks_refreshes_when_restored_from_bfcache(page, wiki):
    _tasks_with_one_task(page, wiki)
    page.evaluate("window.dispatchEvent(new PageTransitionEvent('pageshow', {persisted: true}))")
    expect(card(page, "Added elsewhere")).to_be_visible()


def test_tasks_refresh_waits_while_editing(page, wiki):
    _tasks_with_one_task(page, wiki)
    card(page, "Loaded").locator(".task-title").click(button="right")
    page.get_by_role("menuitem", name="Edit…").click()
    expect(page.locator("#task-edit-modal")).to_be_visible()
    page.evaluate("document.dispatchEvent(new Event('visibilitychange'))")
    page.wait_for_timeout(300)
    expect(card(page, "Added elsewhere")).to_have_count(0)   # the editor is open: no re-render


# ?task=<id> — search results and a page's "Linked tasks" point at one task.

def _task_link_tasks(page, wiki, tasks="[[tasks:]]"):
    wiki.write("main/tasks", f"# Tasks\n\n{tasks}\n")
    ids = [page.request.post("/api/tasks", data={"title": t}).json()["id"]
           for t in ("Same title", "Same title", "Fix #3 now")]
    return ids


def test_task_link_selects_that_task_by_id(page, wiki):
    ids = _task_link_tasks(page, wiki)
    page.goto(f"/page/main/tasks?task={ids[1]}&view=open")
    target = page.locator(f".task-item[data-id='{ids[1]}']")
    expect(target).to_have_class(re.compile(r"\btask-selected\b"))
    expect(target).to_have_class(re.compile(r"\btask-flash\b"))
    # Nothing is filtered away: the twin and the #word task are still listed.
    expect(page.locator(f".task-item[data-id='{ids[0]}']")).to_be_visible()
    expect(page.locator("#task-filter-search")).to_have_value("")


def test_task_link_to_completed_task(page, wiki):
    ids = _task_link_tasks(page, wiki)
    page.request.put(f"/api/tasks/{ids[0]}", data={"completed": True})
    page.goto(f"/page/main/tasks?task={ids[0]}&view=closed")
    expect(page.locator(f".task-item[data-id='{ids[0]}']")).to_have_class(
        re.compile(r"\btask-selected\b"))


def test_task_link_to_missing_task_says_so(page, wiki):
    _task_link_tasks(page, wiki)
    page.goto("/page/main/tasks?task=no-such-id&view=open")
    expect(page.get_by_text("That task is no longer in your tasks.")).to_be_visible()


# The List field of a task's dialog moves the task into another list.

def test_the_list_field_moves_a_task_to_another_list(page, wiki):
    for name in ("chores", "garden"):
        make_list(page, name)
    page.request.post("/api/tasks", data={"title": "Prune", "list": "chores", "tags": "weekly"})
    wiki.write("main/home", "# Home\n\n[[tasks: list=chores]]\n")
    page.goto("/page/main/home?view=open&group=none")
    # In a view of its list a card doesn't say the list; its tags are tags.
    expect(card(page, "Prune").locator(".task-tag-list")).to_have_count(0)
    modal = open_edit(page, "Prune")
    lists = modal.locator("#task-edit-list")
    expect(lists).to_have_value("chores")
    expect(lists.locator("option")).to_have_text(["🔒 Inbox", "chores", "garden", "New list…"])
    expect(modal.locator(".tag-chip")).to_have_text(["#weekly×"])      # the list is no tag
    lists.select_option("garden")
    modal.get_by_role("button", name="Save").click()
    # It leaves this list and says where it went.
    expect(card(page, "Prune")).to_have_count(0)
    expect(page.get_by_text("Saved to list “garden”.")).to_be_visible()
    wait_for_field(page, "Prune", "list", "garden")
    assert task_by_title(page, "Prune")["tags"] == ["weekly"]


@pytest.mark.task_dialog
def test_the_list_field_makes_a_new_list(page, wiki):
    make_list(page, "chores")
    page.request.post("/api/tasks", data={"title": "Rake"})
    page.goto("/tasks?view=open&group=none")
    modal = open_edit(page, "Rake")
    lists = modal.locator("#task-edit-list")
    lists.select_option(label="New list…")
    dlg = page.locator(".list-new-modal")
    name = dlg.locator("#task-new-list-name")
    expect(name).to_be_focused()
    expect(lists).to_have_value("")                                   # New list… is no choice: the field is as it was
    expect(dlg.locator("#task-new-list-for")).to_have_value("private")   # Rake is tester's alone: its new list starts so
    # Escape leaves only this dialog; the edit modal stays.
    page.keyboard.press("Escape")
    expect(dlg).to_have_count(0)
    expect(modal).to_be_visible()
    expect(lists).to_be_focused()
    # A name there is: said in the dialog. Then the list is made and the field names it.
    lists.select_option(label="New list…")
    name.fill("chores")
    dlg.locator("#task-new-list-for").select_option("")               # the main space's, where chores is
    name.press("Enter")
    expect(dlg.locator(".rename-error")).to_have_text("There is a list #chores already")
    expect(modal).to_be_visible()
    name.fill("Garden")
    name.press("Enter")
    expect(dlg).to_have_count(0)
    expect(lists).to_have_value("garden")
    expect(lists.locator("option")).to_have_text(["🔒 Inbox", "chores", "garden", "New list…"])
    assert "list" not in task_by_title(page, "Rake")                  # the task moves with Save
    modal.get_by_role("button", name="Save").click()
    say_yes(page)                                                     # out of tester's Inbox: asked
    wait_for_field(page, "Rake", "list", "garden")
    expect(card(page, "Rake").locator(".task-tag-list")).to_have_text("garden")
    # A new task: the line under its title follows the list just made.
    page.keyboard.press("Escape")
    page.locator("#task-add-btn").click()
    lists.select_option(label="New list…")
    name.fill("yard")
    dlg.locator("#task-new-list-for").select_option("")
    dlg.get_by_role("button", name="Create").click()
    expect(page.locator("#task-edit-target")).to_have_text("Adds to the list yard: the main space sees it.")


@pytest.mark.task_dialog
def test_a_new_list_from_the_list_field_is_as_private_as_the_task(page, wiki, monkeypatch):
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1"), "bob": ("pw", "t2")})
    page.request.post("/login", form={"username": "bob", "password": "pw"})
    make_list(page, "team")
    page.request.post("/api/tasks", data={"title": "Bob's errand", "list": "team"})
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    make_list(page, "own", private=True)
    page.request.post("/api/tasks", data={"title": "Alice's errand", "list": "private/own"})
    page.goto("/tasks?view=open&group=none")
    lists, note = page.locator("#task-edit-list"), page.locator("#task-edit-list-note")
    space = page.locator("#task-new-list-for")
    # A shared task stays shared: its new list can't be her own.
    open_edit(page, "Bob's errand")
    lists.select_option(label="New list…")
    expect(space.locator("option[value=private]")).to_have_js_property("disabled", True)
    expect(space).to_have_value("")                       # the view's space: All tasks, the main space
    page.keyboard.press("Escape")
    page.keyboard.press("Escape")
    # A private task: its new list starts private, and the task stays so.
    modal = open_edit(page, "Alice's errand")
    lists.select_option(label="New list…")
    expect(space).to_have_value("private")
    page.locator("#task-new-list-name").fill("secret")
    page.locator("#task-new-list-create").click()
    expect(lists).to_have_value("private/secret")
    expect(lists.locator("option")).to_have_text(["🔒 Inbox", "team", "Private / own: only you", "Private / secret: only you", "New list…"])
    expect(note).to_have_text(say.PRIVATE_TASK)
    modal.get_by_role("button", name="Save").click()
    wait_for_field(page, "Alice's errand", "list", "private/secret")
    assert task_by_title(page, "Alice's errand")["private"] is True


@pytest.mark.task_dialog
def test_a_tag_named_as_a_list_is_a_tag(page, wiki):
    # A list is no tag: tagging a task with a list's name leaves it where it
    # is. On the main task list a task that goes into a list stays in view,
    # with its list as a chip.
    page.request.post("/api/tasks", data={"title": "Prune"})
    make_list(page, "garden")
    page.goto("/tasks?view=open&group=none")
    modal = open_edit(page, "Prune")
    modal.locator("#task-edit-tags").fill("garden,")
    modal.get_by_role("button", name="Save").click()
    wait_for_field(page, "Prune", "tags", ["garden"])
    expect(card(page, "Prune")).to_be_visible()
    expect(card(page, "Prune").locator(".task-tag-list")).to_have_count(0)
    assert "list" not in task_by_title(page, "Prune")
    modal = open_edit(page, "Prune")
    modal.locator("#task-edit-list").select_option("garden")
    modal.get_by_role("button", name="Save").click()
    say_yes(page)                                     # Prune goes from tester's Inbox to the main space: asked
    wait_for_field(page, "Prune", "list", "garden")
    expect(card(page, "Prune").locator(".task-tag-list")).to_have_text("garden")
    expect(card(page, "Prune").locator(".task-tag")).to_have_text(["garden", "#garden"])   # its list first, then its tags
    expect(page.get_by_text("Saved to list “garden”.")).to_have_count(0)


# Completed: a link under the list instead of a tab.

def test_completed_link_opens_completed_and_goes_back(page, wiki):
    for title in ("Open one", "Done one", "Done two"):
        tid = page.request.post("/api/tasks", data={"title": title}).json()["id"]
        if title.startswith("Done"):
            page.request.put(f"/api/tasks/{tid}", data={"completed": True})
    wiki.write("main/tasks", "# Tasks\n\n[[tasks:]]\n")
    page.goto("/page/main/tasks")
    open_tab(page, "plan")
    link = page.locator("#task-closed-link")
    expect(link).to_have_text("Closed (2) →")

    link.click()
    expect(page.locator("#tasks-tabs .active")).to_have_count(0)
    expect(page.locator(".task-inbox-divider--only")).to_have_text("Closed")
    expect(card(page, "Done one")).to_be_visible()
    expect(card(page, "Open one")).to_have_count(0)
    expect(link).to_have_text("← Back to Open")   # names the tab it returns to

    # Back returns to the tab it came from.
    link.click()
    expect(page.locator("#tasks-tabs .active")).to_have_text(["Open"])

    # Completed survives a reload, like any view; Tab from there (a task
    # selected: on a page that embeds a list Tab is otherwise the page's)
    # goes to the first tab.
    link.click()
    page.reload()
    expect(card(page, "Done two")).to_be_visible()
    card(page, "Done two").locator(".task-title").click()
    page.keyboard.press("Tab")
    expect(page.locator("#tasks-tabs .active")).to_have_text(["Open"])


def test_completed_count_follows_completion(page, wiki):
    page.request.post("/api/tasks", data={"title": "Finish me"})
    wiki.write("main/tasks", "# Tasks\n\n[[tasks:]]\n")
    page.goto("/page/main/tasks?view=open&group=none")
    expect(page.locator("#task-closed-link")).to_have_text("Closed (0) →")
    card(page, "Finish me").locator("input[type=checkbox]").check()
    expect(page.locator("#task-closed-link")).to_have_text("Closed (1) →")


def test_embed_filter_completed_still_opens_completed(page, wiki):
    tid = page.request.post("/api/tasks", data={"title": "Old work"}).json()["id"]
    page.request.put(f"/api/tasks/{tid}", data={"completed": True})
    wiki.write("main/log", "# Log\n\n[[tasks: view=closed]]\n")
    page.goto("/page/main/log")
    expect(card(page, "Old work")).to_be_visible()
    expect(page.locator("#task-closed-link")).to_have_text("← Back to Open")   # All tasks' Opens on, the leftmost tab


def test_a_filter_does_not_load_the_closed_tasks(page, wiki):
    # While a filter is on, the link has no number (the total would read as
    # what the filter leaves) and the closed tasks aren't counted: that
    # loaded all of them behind every filtered list, and drew it again.
    page.request.post("/api/tasks", data={"title": "Buy milk", "tags": ["shop"]})
    for title in ("Buy bread", "Fix bike"):
        tid = page.request.post("/api/tasks", data={"title": title, "tags": ["shop"]}).json()["id"]
        page.request.put(f"/api/tasks/{tid}", data={"completed": True})
    wiki.write("main/tasks", "# Tasks\n\n[[tasks:]]\n\n[[tasks: tag=shop view=open group=none]]\n")
    asked = []
    page.on("request", lambda r: asked.append(r.url) if "/api/tasks/closed" in r.url and "closed-count" not in r.url else None)
    page.goto("/page/main/tasks?view=open&group=none")
    link = page.locator("#task-closed-link")
    search = filter_field(page)
    expect(link).to_have_text("Closed (2) →")
    expect(page.locator("#task-closed-link-1")).to_have_text("Closed →")   # the embed's tag is a filter

    search.fill("bread")
    expect(page.locator("#tasks-list .tasks-empty")).to_be_visible()   # nothing open matches
    expect(link).to_have_text("Closed →")
    page.wait_for_load_state("networkidle")
    assert asked == []

    link.click()   # the filter carries over into Closed, which loads them
    expect(card(page, "Buy bread")).to_be_visible()
    expect(page.locator("#tasks-list").get_by_text("Fix bike")).to_have_count(0)
    assert asked

    link.click()
    filter_field(page).fill("")
    expect(link).to_have_text("Closed (2) →")
    # Any word of the filter takes the number away: ! and is:updated too
    # (they once left it, and it read as what the filter leaves).
    for words in ("!", "!low", "is:updated", "list:shop", "-list:shop"):
        search.fill(words)
        expect(link).to_have_text("Closed →")
    search.fill("")
    expect(link).to_have_text("Closed (2) →")


def test_a_lists_closed_link_counts_its_closed_tasks(page, wiki):
    # A list's view (and the Inbox's) has its list as a locked chip in the
    # filter: that is no filter, the count is of the list already. (It
    # took the number away on every list.)
    make_list(page, "groceries")
    for title, lst, done in (("Milk", "groceries", False), ("Bread", "groceries", True), ("Eggs", "groceries", True),
                             ("Loose end", None, False), ("Done loose", None, True)):
        tid = page.request.post("/api/tasks", data={"title": title, **({"list": lst} if lst else {})}).json()["id"]
        if done:
            page.request.put(f"/api/tasks/{tid}", data={"completed": True})
    page.goto("/tasks?list=groceries")
    link = page.locator("#task-closed-link")
    expect(page.locator(".tasks-filter .tag-chip")).to_have_text(["groceries"])
    expect(link).to_have_text("Closed (2) →")
    filter_field(page).fill("milk")       # a word of the viewer's is a filter
    expect(link).to_have_text("Closed →")
    filter_field(page).fill("")
    expect(link).to_have_text("Closed (2) →")
    page.goto("/tasks?list=inbox")
    expect(page.locator(".tasks-filter .tag-chip")).to_have_text(["Inbox"])
    expect(page.locator("#task-closed-link")).to_have_text("Closed (1) →")
    # A page's embed of the list too.
    wiki.write("main/shop", "# Shop\n\n[[tasks: list=groceries]]\n")
    page.goto("/page/main/shop")
    expect(page.locator("#task-closed-link")).to_have_text("Closed (2) →")


# Quick-add shorthand in a new task's title.

def test_quick_add_shorthand_fills_fields(page, wiki):
    from datetime import date as _date
    wiki.write("main/tasks", "# Tasks\n\n[[tasks:]]\n")
    page.goto("/page/main/tasks?view=open&group=none")
    page.locator("#task-add-btn").click()
    modal = page.locator("#task-edit-modal")
    title = modal.locator("#task-edit-title")
    preview = modal.locator("#task-edit-quick")
    expect(preview).to_be_hidden()
    title.fill("Call Bob tomorrow #work due:+3")
    expect(preview).to_have_text(re.compile(r"^start Tomorrow · due .+ · #work$"))
    modal.get_by_role("button", name="Save").click()
    expect(card(page, "Call Bob")).to_be_visible()
    t = task_by_title(page, "Call Bob")
    today = _date.today()
    assert t["start_date"] == (today + timedelta(days=1)).isoformat()
    assert t["due_date"] == (today + timedelta(days=3)).isoformat()
    assert t["tags"] == ["work"]


def test_quick_add_is_not_applied_when_editing(page, wiki):
    page.request.post("/api/tasks", data={"title": "Old task"})
    wiki.write("main/tasks", "# Tasks\n\n[[tasks:]]\n")
    page.goto("/page/main/tasks?view=open&group=none")
    modal = open_edit(page, "Old task")
    modal.locator("#task-edit-title").fill("Old task tomorrow")
    expect(modal.locator("#task-edit-quick")).to_be_hidden()
    modal.get_by_role("button", name="Save").click()
    expect(card(page, "Old task tomorrow")).to_be_visible()   # saved, title kept whole
    assert task_by_title(page, "Old task tomorrow")["start_date"] is None


def test_a_titles_tags_join_the_tags_fields(page, wiki):
    page.goto("/tasks?view=open&group=none")
    page.locator("#task-add-btn").click()
    modal = page.locator("#task-edit-modal")
    modal.locator("#task-edit-tags").press_sequentially("home,work,")
    modal.locator("#task-edit-title").fill("Call Bob #work #phone")
    modal.locator("#task-edit-title").press("Enter")
    expect(card(page, "Call Bob")).to_be_visible()
    assert task_by_title(page, "Call Bob")["tags"] == ["home", "work", "phone"]


@pytest.mark.task_dialog
def test_a_title_left_unsaved_says_nothing_of_the_next_task(page, wiki):
    # What a new task's title set is forgotten with it: the fields of the task
    # opened next are its own, and so is its title, whatever words it has.
    page.request.post("/api/tasks", data={"title": "Read it !", "importance": "low"})
    page.goto("/tasks?view=open&group=none")
    page.locator("#task-add-btn").click()
    modal = page.locator("#task-edit-modal")
    modal.locator("#task-edit-title").fill("Pay !high")
    expect(modal.locator("#task-edit-importance")).to_have_value("high")
    page.keyboard.press("Escape")
    expect(modal).to_be_hidden()
    modal = open_edit(page, "Read it !")
    expect(modal.locator("#task-edit-importance")).to_have_value("low")
    modal.locator("#task-edit-importance").select_option("")
    expect(modal.locator("#task-edit-title")).to_have_value("Read it !")
    expect(modal.locator("#task-edit-importance")).to_have_value("")


# ── Separate lists ([[tasks: list=…]]) ──────────────────────────────────────────


def test_the_inbox_has_a_pill_and_a_view_of_its_own(page, wiki):
    # /tasks?list=inbox: the tasks in no list, the second pill of the
    # switcher (they are in My tasks too, which counts them). A task added
    # there is in no list, and one filed into a list leaves.
    page.set_viewport_size(TABLET)   # the row of pills: the sidebar has no names there
    make_list(page, "groceries", pin=True)
    page.request.post("/api/tasks", data={"title": "Loose end", "due_date": date.today().isoformat()})
    page.request.post("/api/tasks", data={"title": "Oat milk", "list": "groceries"})
    page.goto("/tasks?list=groceries")
    more = page.locator(".lists-more")
    expect(more.locator("summary .module-due")).to_have_count(0)       # More has no number
    more.locator("summary").click()
    expect(more.locator(".lists-more-item")).to_have_text(["All tasks"])   # no entry for the tasks in no list there
    expect(page.locator(".lists-more-none")).to_have_count(0)
    page.keyboard.press("Escape")
    mine = page.locator('.tasks-place[data-place="mine"]')
    expect(mine.locator(".module-due")).to_have_text("1")
    inbox = page.locator('.tasks-place[data-place="inbox"]')
    expect(page.locator(".tasks-place .tasks-place-label")).to_have_text(["My tasks", "Inbox", "groceries", "More"])
    expect(inbox.locator(".module-due")).to_have_text("1")
    expect(inbox).to_have_class(re.compile(r"\btasks-place-view\b"))
    expect(inbox).to_have_attribute("title", "Inbox: new tasks land here (only you see it)")
    inbox.click()
    page.wait_for_url(re.compile(r"/tasks\?list=inbox$"))
    expect(page.locator("h1")).to_have_text("Inbox")
    has_icon(page.locator("h1"), "private", "Private")                # tester's alone
    expect(inbox).to_have_attribute("aria-current", "page")
    expect(more.locator("summary .tasks-place-label")).to_have_text("More")
    expect(page.locator(".tasks-inbox-line")).to_have_text("New tasks land here, and only you see them. Move one to a list to file it; in a shared list who is in its space sees it.")
    open_tab(page, "open")
    expect(card(page, "Loose end")).to_be_visible()
    expect(card(page, "Oat milk")).to_have_count(0)
    chip = page.locator(".tasks-filter .tag-chip")
    expect(chip).to_have_text(["Inbox"])
    expect(chip.locator(".tag-chip-x")).to_have_count(0)               # the view's own: locked
    # A new task here goes into the Inbox.
    page.locator("#task-add-btn").click()
    modal = page.locator(".task-edit-modal[open]")
    expect(modal.locator(".task-edit-target")).to_have_text("Adds to your Inbox: only you see it.")
    modal.locator("[id^=task-edit-title]").fill("Another loose end")
    modal.locator("[id^=task-edit-title]").press("Enter")
    expect(card(page, "Another loose end")).to_be_visible()
    assert not task_by_title(page, "Another loose end").get("list")
    # Filed into a list, a task leaves the Inbox, and the notice says where it went.
    card(page, "Another loose end").dblclick()
    modal.locator("select[id^=task-edit-list]").select_option("groceries")
    modal.get_by_role("button", name="Save").click()
    say_yes(page)                                                       # into the main space: asked
    expect(card(page, "Another loose end")).to_have_count(0)
    expect(page.get_by_text("Saved to list “groceries”.")).to_be_visible()
    wait_for_field(page, "Another loose end", "list", "groceries")
    # Done: the due counts on the Inbox and on My tasks go.
    card(page, "Loose end").locator("input[type=checkbox]").check()
    expect(inbox.locator(".module-due")).to_be_hidden(timeout=10000)
    expect(mine.locator(".module-due")).to_be_hidden()
    # ?list=none, its name until the Inbox, is the same view; the name is no list's.
    page.goto("/tasks?list=none")
    expect(page.locator("h1")).to_have_text("Inbox")
    expect(page.locator('.tasks-place[data-place="inbox"]')).to_have_attribute("aria-current", "page")
    for name in ("inbox", "Inbox", "none"):
        resp = page.request.post("/api/tasks/lists", data={"name": name})
        assert resp.status == 400, (name, resp.status)


def test_tag_embed_filter_is_locked_and_says_when_a_task_leaves(page, wiki):
    # tag= chips are locked like a list's, but a task's tags are not: taking
    # #sam off a task on Sam's page is a normal edit, and it says so.
    page.request.post("/api/tasks", data={"title": "Review PR", "tags": "task,sam"})
    wiki.write("main/sam", "# Sam\n\n[[tasks: tag=sam]]\n")
    page.goto("/page/main/sam?view=open&group=none")
    filt = page.locator(".tasks-filter .tag-chip")
    expect(filt).to_have_text(["#sam"])
    expect(filt.locator(".tag-chip-x")).to_have_count(0)
    filter_field(page).click()
    page.keyboard.press("Backspace")
    expect(filt).to_have_text(["#sam"])
    modal = open_edit(page, "Review PR")
    expect(modal.locator(".tag-chip .tag-chip-x")).to_have_count(2)   # #task and #sam removable
    modal.locator("#task-edit-tags").click()
    page.keyboard.press("Backspace")      # drops #sam
    modal.get_by_role("button", name="Save").click()
    expect(card(page, "Review PR")).to_have_count(0)
    expect(page.get_by_text("Saved; it no longer shows here.")).to_be_visible()
    wait_for_field(page, "Review PR", "tags", ["task"])


def test_url_tag_chip_stays_removable(page, wiki):
    page.goto("/tasks?tag=task&view=open&group=none")
    filt = page.locator(".tasks-filter .tag-chip")
    expect(filt.locator(".tag-chip-label")).to_have_text(["#task"])
    expect(filt.locator(".tag-chip-x")).to_have_count(1)


def test_undo_a_move_to_another_list(page, wiki):
    # Undo restores the whole save, not just the list, and leaves no trace.
    for name in ("groceries", "hardware"):
        make_list(page, name)
    page.request.post("/api/tasks", data={"title": "Screws", "list": "groceries",
                                         "due_date": "2099-01-10"})
    wiki.write("main/shop", "# Shop\n\n[[tasks: list=groceries]]\n")
    page.goto("/page/main/shop?view=open&group=none")
    modal = open_edit(page, "Screws")
    modal.locator("#task-edit-more-lead").click()
    modal.locator("#task-edit-lead").fill("3")       # a start date too (logged)
    modal.locator("#task-edit-list").select_option("hardware")
    modal.get_by_role("button", name="Save").click()
    toast = page.locator(".task-undo-toast")
    expect(toast).to_contain_text("Saved to list “hardware”.")
    expect(card(page, "Screws")).to_have_count(0)
    toast.locator(".task-undo-btn").click()
    expect(card(page, "Screws")).to_be_visible()
    wait_for_field(page, "Screws", "list", "groceries")
    t = task_by_title(page, "Screws")
    assert t["start_date"] is None
    assert [e["event"] for e in t["history"]] == ["created"]


def test_undo_removing_the_tag_on_a_tag_page(page, wiki):
    page.request.post("/api/tasks", data={"title": "Review PR", "tags": "task,sam"})
    wiki.write("main/sam", "# Sam\n\n[[tasks: tag=sam]]\n")
    page.goto("/page/main/sam?view=open&group=none")
    modal = open_edit(page, "Review PR")
    modal.locator("#task-edit-tags").click()
    page.keyboard.press("Backspace")      # drops #sam
    modal.get_by_role("button", name="Save").click()
    expect(card(page, "Review PR")).to_have_count(0)
    page.locator(".task-undo-btn").click()
    expect(card(page, "Review PR")).to_be_visible()
    wait_for_field(page, "Review PR", "tags", ["task", "sam"])


def test_undo_a_bulk_untag_on_a_tag_page(page, wiki):
    # Bulk tag (T) taking tasks out of a tag's view: one toast, one undo for all.
    for title in ("Nails", "Glue"):
        page.request.post("/api/tasks", data={"title": title, "tags": "misc,hardware"})
    wiki.write("main/misc", "# Misc\n\n[[tasks: tag=misc]]\n")
    page.goto("/page/main/misc?view=open&group=none")
    card(page, "Glue").locator(".task-title").click()     # newest first: Glue, Nails
    page.keyboard.press("Shift+ArrowDown")
    page.keyboard.press("Shift+T")
    page.locator("#bulk-tag-input").fill("misc")
    page.keyboard.press("Enter")
    toast = page.locator(".task-undo-toast")
    expect(toast).to_contain_text("2 tasks no longer show here.")
    expect(card(page, "Nails")).to_have_count(0)
    expect(card(page, "Glue")).to_have_count(0)
    toast.locator(".task-undo-btn").click()
    expect(card(page, "Nails")).to_be_visible()
    expect(card(page, "Glue")).to_be_visible()
    wait_for_field(page, "Nails", "tags", ["hardware", "misc"])   # put back: last
    wait_for_field(page, "Glue", "tags", ["hardware", "misc"])


def select_by_keys(page, first: str, count: int):
    """Select `count` cards from `first` down (a click, then Shift+↓)."""
    card(page, first).locator(".task-title").click()
    for _ in range(count - 1):
        page.keyboard.press("Shift+ArrowDown")


def test_bulk_tag_dialog_three_states(page, wiki):
    # The selection's tags as rows: on both (✓), on one (–, "1 of 2").
    # A click cycles all → none → some; typed tags are added; one request,
    # one undo that puts every task's tags back.
    page.request.post("/api/tasks", data={"title": "Bolts", "tags": "x,y"})
    page.request.post("/api/tasks", data={"title": "Nuts", "tags": "x"})
    page.goto("/tasks?view=open&group=none")
    select_by_keys(page, "Nuts", 2)                   # newest first: Nuts, Bolts
    page.keyboard.press("t")
    dlg = page.locator(".bulk-tag-modal")
    expect(dlg.locator(".modal-label")).to_have_text("Tags of 2 tasks")
    rows = dlg.locator(".bulk-tag-row")
    expect(rows).to_have_count(2)
    x, y = rows.filter(has_text="#x"), rows.filter(has_text="#y")
    expect(x).to_have_attribute("aria-checked", "true")
    expect(y).to_have_attribute("aria-checked", "mixed")
    expect(y.locator(".bulk-tag-count")).to_have_text("1 of 2")
    expect(page.locator("#bulk-tag-input")).to_be_focused()
    # The box is the field: the input in it has neither a frame nor a ground.
    expect(page.locator("#bulk-tag-input")).to_have_css("background-color", "rgba(0, 0, 0, 0)")
    y.click()
    expect(y).to_have_attribute("aria-checked", "true")
    x.click()
    expect(x).to_have_attribute("aria-checked", "false")
    y.click()
    y.click()                                         # none, then back to some
    expect(y).to_have_attribute("aria-checked", "mixed")
    y.click()                                         # all again
    inp = page.locator("#bulk-tag-input")
    inp.click()
    inp.press_sequentially("new,more")
    expect(dlg.locator(".tag-chip-label")).to_have_text(["#new"])
    dlg.get_by_role("button", name="Apply").click()   # takes the half-typed "more"
    expect(dlg).to_have_count(0)
    toast = page.locator(".task-undo-toast")
    expect(toast).to_contain_text("Tags changed on 2 tasks")
    wait_for_field(page, "Bolts", "tags", ["y", "new", "more"])
    wait_for_field(page, "Nuts", "tags", ["y", "new", "more"])
    expect(card(page, "Nuts").locator(".task-tag")).to_have_text(["#y", "#new", "#more"])
    toast.locator(".task-undo-btn").click()
    wait_for_field(page, "Bolts", "tags", ["y", "x"])   # put back: last
    wait_for_field(page, "Nuts", "tags", ["x"])
    expect(card(page, "Nuts").locator(".task-tag")).to_have_text(["#x"])


def test_bulk_tag_one_tag_says_so_and_skips_unchanged(page, wiki):
    page.request.post("/api/tasks", data={"title": "Bolts", "tags": "work"})
    page.request.post("/api/tasks", data={"title": "Nuts"})
    page.goto("/tasks?view=open&group=none")
    select_by_keys(page, "Nuts", 2)
    page.keyboard.press("t")
    page.locator("#bulk-tag-input").fill("work")
    page.keyboard.press("Enter")
    toast = page.locator(".task-undo-toast")
    # Bolts had it already: one task changed.
    expect(toast).to_contain_text("#work added to 1 task")
    toast.locator(".task-undo-btn").click()
    wait_for_field(page, "Nuts", "tags", [])
    assert task_by_title(page, "Bolts")["tags"] == ["work"]


def test_bulk_tag_nothing_changed_sends_nothing(page, wiki):
    page.request.post("/api/tasks", data={"title": "Bolts", "tags": "work"})
    page.goto("/tasks?view=open&group=none")
    card(page, "Bolts").locator(".task-title").click()
    page.keyboard.press("t")
    requests = []
    page.on("request", lambda r: requests.append(r.url) if "batch-tag" in r.url else None)
    page.locator(".bulk-tag-modal").get_by_role("button", name="Apply").click()
    expect(page.locator(".bulk-tag-modal")).to_have_count(0)
    page.wait_for_timeout(200)
    assert requests == []
    expect(page.locator(".task-undo-toast")).to_have_count(0)


def test_a_reload_keeps_the_tab(page, wiki):
    # A link opens its tab; F5 after going elsewhere stays there.
    today_tabs(page)   # All tasks with a Today, opening on it
    task = page.request.post("/api/tasks", data={"title": "Linked", "start_date": date.today().isoformat()}).json()
    active = page.locator("#tasks-tabs .active")
    page.goto(f"/tasks?task={task['id']}&view=open&group=none")
    expect(active).to_have_text(["Open"])
    expect(card(page, "Linked")).to_have_class(re.compile(r"\btask-selected\b"))
    page.reload()                                     # nothing chosen yet: still the link's tab
    expect(active).to_have_text(["Open"])
    open_tab(page, "focus")
    page.reload()
    expect(active).to_have_text(["Today"])
    expect(card(page, "Linked")).to_be_visible()
    expect(card(page, "Linked")).not_to_have_class(re.compile(r"\btask-selected\b"))  # the link's task isn't picked again
    page.reload()
    expect(active).to_have_text(["Today"])
    # Opening the link again follows it.
    page.goto(f"/tasks?task={task['id']}&view=open&group=none")
    expect(active).to_have_text(["Open"])
    # An embed that names its tab: the same. Opened, its tab; reloaded, the one shown.
    wiki.write("main/board", "# Board\n\n[[tasks: view=open group=none]]\n")
    page.goto("/page/main/board")
    expect(active).to_have_text(["Open"])
    open_tab(page, "focus")
    page.reload()
    expect(active).to_have_text(["Today"])
    page.goto("/page/main/board")
    expect(active).to_have_text(["Open"])


def open_list_settings(page):
    """List settings…, the first item of the toolbar's ⋯ menu."""
    more_menu(page)
    page.get_by_role("menuitem", name="List settings…").click()


def put_task_confirmed(page, title: str, fields: dict):
    """PUT the task's fields; where that moves it to another space (from
    the signed-in user's Inbox into a shared list), which asks first (409
    with its confirm), again with the yes, as the browser does once told
    yes (tests/conftest.py's put_yes, through the page's session)."""
    url = f"/api/tasks/{task_by_title(page, title)['id']}"
    resp = page.request.put(url, data=fields)
    if resp.status == 409:
        resp = page.request.put(url, data={**fields, "confirm": resp.json()["confirm"]})
    assert resp.ok, resp.text()


def seed_four(page):
    # Open shows them newest first: Saw, Glue, Nuts, Bolts.
    for title in ("Bolts", "Nuts", "Glue", "Saw"):
        page.request.post("/api/tasks", data={"title": title})
    page.goto("/tasks?view=open&group=none")


def selected_titles(page):
    return page.locator(".task-item.task-selected .task-title").all_inner_texts()


def test_shift_and_ctrl_click_select(page, wiki):
    seed_four(page)
    bar = page.locator("#task-selbar")
    card(page, "Saw").locator(".task-title").click()
    expect(bar).to_be_hidden()                          # one task: no bar
    card(page, "Nuts").locator(".task-title").click(modifiers=["Shift"])
    assert selected_titles(page) == ["Saw", "Glue", "Nuts"]
    expect(bar.locator(".tasks-selbar-count")).to_have_text("3 selected")
    card(page, "Glue").locator(".task-title").click(modifiers=["Control"])
    assert selected_titles(page) == ["Saw", "Nuts"]
    card(page, "Bolts").locator(".task-title").click(modifiers=["Control"])
    expect(bar.locator(".tasks-selbar-count")).to_have_text("3 selected")
    # Shift+click extends from the last Ctrl+clicked card.
    card(page, "Glue").locator(".task-title").click(modifiers=["Shift"])
    assert selected_titles(page) == ["Glue", "Nuts", "Bolts"]
    # A plain click selects just that one again.
    card(page, "Saw").locator(".task-title").click()
    assert selected_titles(page) == ["Saw"]
    expect(bar).to_be_hidden()


def test_ctrl_a_selects_what_the_filter_shows(page, wiki):
    for title, tags in (("Bolts", "hw"), ("Nuts", "hw"), ("Glue", "")):
        page.request.post("/api/tasks", data={"title": title, "tags": tags})
    page.goto("/tasks?view=open&group=none&tag=hw")
    card(page, "Nuts").locator(".task-title").click()
    page.keyboard.press("Control+a")
    assert sorted(selected_titles(page)) == ["Bolts", "Nuts"]
    bar = page.locator("#task-selbar")
    expect(bar.locator(".tasks-selbar-count")).to_have_text("2 selected")
    expect(bar.locator("[data-sel='all']")).to_be_disabled()
    page.keyboard.press("Escape")
    expect(bar).to_be_hidden()
    assert selected_titles(page) == []


def test_selection_bar_tag_opens_the_dialog(page, wiki):
    seed_four(page)
    card(page, "Saw").locator(".task-title").click()
    card(page, "Glue").locator(".task-title").click(modifiers=["Shift"])
    page.locator("#task-selbar [data-sel='tag']").click()
    expect(page.locator(".bulk-tag-modal .modal-label")).to_have_text("Tags of 2 tasks")
    page.locator("#bulk-tag-input").fill("shop")
    page.keyboard.press("Enter")
    wait_for_field(page, "Saw", "tags", ["shop"])
    wait_for_field(page, "Glue", "tags", ["shop"])
    assert task_by_title(page, "Nuts")["tags"] == []
    # The selection stays for the next action.
    assert selected_titles(page) == ["Saw", "Glue"]


def test_selection_bar_moves_tasks_to_a_list(page, wiki):
    seed_four(page)
    for name in ("shop", "work"):
        make_list(page, name)
    for title, fields in (("Saw", {"list": "Shop", "tags": ["tools"]}), ("Glue", {"list": "work"})):
        put_task_confirmed(page, title, fields)      # shared now, and so tester's
    page.reload()
    card(page, "Saw").locator(".task-title").click()
    for title in ("Glue", "Nuts"):          # by name: tasks made in one second have no order across lists
        card(page, title).locator(".task-title").click(modifiers=["Control"])
    page.locator("#task-selbar [data-sel='list']").click()
    dlg = page.locator(".bulk-list-modal")
    expect(dlg.locator(".modal-label")).to_have_text("Move 3 tasks to a list")
    rows = dlg.locator(".bulk-list-row")
    # Nuts is tester's alone, Saw and Glue are shared: the Inbox takes no
    # shared task, and a shared list shares Nuts (assigned to its maker).
    expect(rows).to_have_text(["Inboxa shared task stays shared",
                               "shopshares it with the main space, assigned to you",
                               "workshares it with the main space, assigned to you", "+New list…"])
    expect(rows.first).to_be_disabled()
    dlg.get_by_role("button", name="work").click()
    say_yes(page)                                                     # Nuts goes to another space: asked
    expect(dlg).to_have_count(0)
    toast = page.locator(".task-undo-toast")
    expect(toast).to_contain_text("2 tasks moved to list “work”")      # Glue was there already
    # Their list changes, their tags stay; the selection is kept.
    wait_for_field(page, "Saw", "list", "work")
    wait_for_field(page, "Nuts", "list", "work")
    assert task_by_title(page, "Saw")["tags"] == ["tools"] and task_by_title(page, "Glue")["list"] == "work"
    assert "list" not in task_by_title(page, "Bolts")
    assert sorted(selected_titles(page)) == ["Glue", "Nuts", "Saw"]
    # Now all three are in work: its row is ticked.
    page.locator("#task-selbar [data-sel='list']").click()
    expect(dlg.locator(".bulk-list-row[aria-current='true']")).to_have_text("work")
    expect(dlg.locator(".bulk-list-row[aria-current='true']")).to_be_focused()
    page.keyboard.press("Escape")
    # One undo puts Saw back in its list.
    toast.locator(".task-undo-btn").click()
    # Nuts, shared by the move, stays shared: no undo takes it back into the
    # Inbox ("a shared task stays shared").
    wait_for_field(page, "Saw", "list", "shop")
    assert task_by_title(page, "Glue")["list"] == "work" and task_by_title(page, "Nuts")["list"] == "work"
    expect(card(page, "Saw").locator(".task-tag-list")).to_have_text("shop")   # the page has them again: the move counts what it holds
    # The menu of a selected card offers the move too; the Inbox takes no
    # shared task ("a shared task stays shared").
    card(page, "Glue").locator(".task-title").click(button="right")
    page.locator(".task-menu").get_by_role("menuitem", name="Move to list…").click()
    expect(dlg.locator(".bulk-list-row", has_text="Inbox")).to_be_disabled()
    # One task alone: Move to list… is in its card's menu too.
    page.keyboard.press("Escape")
    card(page, "Bolts").locator(".task-title").click(button="right")
    page.locator(".task-menu").get_by_role("menuitem", name="Move to list…").click()
    expect(dlg.locator(".modal-label")).to_have_text("Move 1 task to a list")
    dlg.get_by_role("button", name="shop").click()
    say_yes(page)
    wait_for_field(page, "Bolts", "list", "shop")


def test_selection_bar_moves_tasks_into_the_inbox(page, wiki):
    """From a list of your own, Move to list… takes several tasks into
    your Inbox at once, their tags kept on the way; one toast says so."""
    make_list(page, "attic", private=True)
    for title in ("Bolts", "Saw", "Glue"):
        page.request.post("/api/tasks", data={"title": title, "list": "private/attic"})
    page.request.put(f"/api/tasks/{task_by_title(page, 'Saw')['id']}", data={"tags": ["tools"]})
    page.goto("/tasks?list=private/attic&view=open&group=none")
    card(page, "Saw").locator(".task-title").click()
    card(page, "Glue").locator(".task-title").click(modifiers=["Control"])
    page.locator("#task-selbar [data-sel='list']").click()
    dlg = page.locator(".bulk-list-modal")
    expect(dlg.locator(".modal-label")).to_have_text("Move 2 tasks to a list")
    inbox = dlg.locator(".bulk-list-row", has_text="Inbox")
    expect(inbox).to_be_enabled()                                     # yours to yours: nothing to ask
    inbox.click()
    expect(dlg).to_have_count(0)
    expect(page.locator(".task-undo-toast")).to_contain_text("2 tasks moved to the Inbox")
    wait_for_field(page, "Saw", "list", None)
    wait_for_field(page, "Glue", "list", None)
    assert task_by_title(page, "Saw")["tags"] == ["tools"]
    assert task_by_title(page, "Bolts")["list"] == "private/attic"


def test_the_move_dialog_makes_a_new_list(page, wiki):
    # No list yet: the dialog still opens, with the Inbox (where they are) and New list….
    seed_four(page)
    card(page, "Saw").locator(".task-title").click()
    card(page, "Glue").locator(".task-title").click(modifiers=["Shift"])
    page.locator("#task-selbar [data-sel='list']").click()
    dlg = page.locator(".bulk-list-modal")
    expect(dlg.locator(".bulk-list-row")).to_have_text(["Inbox", "+New list…"])
    dlg.get_by_role("button", name="New list…").click()
    expect(dlg.locator(".modal-label")).to_have_text("Move 2 tasks to a new list")
    expect(dlg.locator(".bulk-tag-list")).to_be_hidden()
    name = dlg.locator("#bulk-list-name")
    expect(name).to_be_focused()
    expect(dlg.locator("#bulk-list-for")).to_have_value("private")    # tester's own tasks: their new list starts so
    # A name that won't do: the dialog stays and says why.
    name.fill("a,b")
    name.press("Enter")
    expect(dlg.locator(".rename-error")).to_be_visible()
    # Back shows the rows again; then the list is made and the tasks move.
    dlg.get_by_role("button", name="Back").click()
    expect(dlg.locator(".bulk-tag-list")).to_be_visible()
    expect(dlg.locator(".bulk-list-form")).to_be_hidden()
    dlg.get_by_role("button", name="New list…").click()
    expect(dlg.locator(".rename-error")).to_be_hidden()
    name.fill("Shop")
    dlg.locator("#bulk-list-for").select_option("")                   # the main space's
    name.press("Enter")
    say_yes(page, 2)                                                  # out of tester's Inbox: each asked
    expect(dlg).to_have_count(0)
    toast = page.locator(".task-undo-toast")
    expect(toast).to_contain_text("2 tasks moved to the new list “shop”")
    wait_for_field(page, "Saw", "list", "shop")
    wait_for_field(page, "Glue", "list", "shop")
    expect(card(page, "Saw").locator(".task-tag-list")).to_have_text("shop")   # the page knows the list
    assert selected_titles(page) == ["Saw", "Glue"]
    # The row of lists is there without a reload (the wiki had no list, and so no row):
    # a list made anywhere is pinned, a pill after the Inbox.
    expect(page.locator(".tasks-places .tasks-place .tasks-place-label")).to_have_text(["My tasks", "Inbox", "shop", "All tasks"])
    expect(page.locator("a.tasks-place-pinned[data-place='list:shop']")).to_have_count(1)
    expect(page.locator(".lists-more-item[data-place='list:shop']")).to_have_count(0)
    expect(page.locator(".lists-more-item .lists-more-new")).to_have_count(0)
    # At this width (1280px) the lists stand in the sidebar, there now too.
    expect(page.locator(".lists-rail [data-place='list:shop']")).to_be_visible()
    expect(page.locator(".tasks-places")).to_be_hidden()
    # It is a row now, ticked; a second list of that name is refused.
    page.keyboard.press("m")
    expect(dlg.locator(".bulk-list-row")).to_have_text(["Inboxa shared task stays shared", "shop", "+New list…"])
    dlg.get_by_role("button", name="New list…").click()
    name.fill("shop")
    name.press("Enter")
    expect(dlg.locator(".rename-error")).to_have_text("There is a list #shop already")
    page.keyboard.press("Escape")
    # Shared now, they stay shared: no undo takes them back into the Inbox
    # (test_selection_bar_moves_tasks_to_a_list). A task of the Inbox has
    # the list as a choice.
    page.keyboard.press("Escape")
    page.set_viewport_size(TABLET)   # the task dialog's window (page_window in conftest.py)
    open_edit(page, "Bolts")
    expect(page.locator("#task-edit-list option")).to_have_text(["🔒 Inbox", "shop", "New list…"])


def test_a_list_made_in_the_move_dialog_is_a_pill_beside_the_pinned(page, wiki):
    make_list(page, "work", pin=True)
    page.request.post("/api/tasks", data={"title": "Bolts"})
    page.goto("/tasks?view=open&group=none")
    card(page, "Bolts").locator(".task-title").click(button="right")
    page.locator(".task-menu").get_by_role("menuitem", name="Move to list…").click()
    dlg = page.locator(".bulk-list-modal")
    dlg.get_by_role("button", name="New list…").click()
    dlg.locator("#bulk-list-name").fill("home")
    expect(dlg.locator("#bulk-list-for")).to_have_value("private")   # Bolts is tester's alone: its new list starts so
    dlg.locator("#bulk-list-for").select_option("")                 # the main space's, to be a pill beside work
    dlg.get_by_role("button", name="Create and move").click()
    say_yes(page)                                                   # Bolts goes to another space: asked
    wait_for_field(page, "Bolts", "list", "home")
    pills = page.locator("a.tasks-place[data-place^='list:']")
    expect(pills).to_have_count(2)
    assert pills.evaluate_all("els => els.map(a => a.dataset.place)") == ["list:work", "list:home"]


def test_a_list_made_where_the_list_shown_is_gone_is_a_pill(page, wiki):
    # chores is deleted elsewhere while its view is open: its address is a
    # 404 from then, and the row still takes the list made here.
    make_list(page, "chores", pin=True)
    page.request.post("/api/tasks", data={"title": "Rake", "list": "chores"})
    page.goto("/tasks?list=chores&view=open&group=none")
    card(page, "Rake").locator(".task-title").click(button="right")
    page.get_by_role("menuitem", name="Edit…").click()
    panel = page.get_by_role("complementary", name="Task details")     # beside the list, at this width
    assert page.request.post("/tasks/delete-list", form={"list": "chores"}, max_redirects=0).status == 302
    assert page.request.get("/tasks?list=chores").status == 404
    panel.locator("#task-edit-list").select_option(label="New list…")
    page.locator("#task-new-list-name").fill("garden")
    page.locator("#task-new-list-create").click()
    expect(page.locator(".list-new-modal")).to_have_count(0)
    expect(panel.locator("#task-edit-list")).to_have_value("garden")
    pills = page.locator("a.tasks-place[data-place^='list:']")
    expect(pills).to_have_count(1)
    expect(pills).to_have_attribute("data-place", "list:garden")


def test_moving_tasks_out_of_the_list_shown(page, wiki):
    for name in ("shop", "work"):
        make_list(page, name)
    for title in ("Bolts", "Nuts", "Glue"):
        page.request.post("/api/tasks", data={"title": title, "list": "shop"})
    page.goto("/tasks?list=shop&view=open&group=none")
    card(page, "Glue").locator(".task-title").click()
    card(page, "Nuts").locator(".task-title").click(modifiers=["Shift"])
    page.keyboard.press("m")                                         # as the selection bar's List…
    expect(page.locator(".bulk-list-modal .modal-label")).to_have_text("Move 2 tasks to a list")
    page.locator(".bulk-list-modal").get_by_role("button", name="work").click()
    toast = page.locator(".task-undo-toast")
    expect(toast).to_contain_text("2 tasks moved to list “work”")
    expect(card(page, "Glue")).to_have_count(0)
    expect(card(page, "Nuts")).to_have_count(0)
    expect(card(page, "Bolts")).to_be_visible()
    toast.locator(".task-undo-btn").click()
    expect(card(page, "Glue")).to_be_visible()
    expect(card(page, "Nuts")).to_be_visible()


def test_selection_bar_today_with_undo(page, wiki):
    seed_four(page)
    later = (date.today() + timedelta(days=5)).isoformat()
    page.request.put(f"/api/tasks/{task_by_title(page, 'Glue')['id']}", data={"start_date": later})
    page.reload()
    card(page, "Saw").locator(".task-title").click()
    card(page, "Glue").locator(".task-title").click(modifiers=["Shift"])
    page.locator("#task-selbar [data-sel='today']").click()
    toast = page.locator(".task-undo-toast")
    expect(toast).to_contain_text("2 tasks start today")
    today = date.today().isoformat()
    wait_for_field(page, "Saw", "start_date", today)
    wait_for_field(page, "Glue", "start_date", today)
    toast.locator(".task-undo-btn").click()
    wait_for_field(page, "Saw", "start_date", None)
    wait_for_field(page, "Glue", "start_date", later)
    assert [e["event"] for e in task_by_title(page, "Glue")["history"]] == ["created", "start"]


def test_selection_bar_unplan_with_undo(page, wiki):
    seed_four(page)
    later = (date.today() + timedelta(days=5)).isoformat()
    today = date.today().isoformat()
    page.request.put(f"/api/tasks/{task_by_title(page, 'Glue')['id']}", data={"start_date": later})
    page.request.put(f"/api/tasks/{task_by_title(page, 'Nuts')['id']}", data={"start_date": today})
    page.reload()
    unplan = page.locator("#task-selbar [data-sel='unplan']")
    # Nothing planned among the selected: nothing to unplan.
    card(page, "Saw").locator(".task-title").click()
    card(page, "Bolts").locator(".task-title").click(modifiers=["Control"])
    expect(page.locator("#task-selbar")).to_be_visible()
    expect(unplan).to_be_hidden()
    card(page, "Saw").locator(".task-title").click()
    card(page, "Nuts").locator(".task-title").click(modifiers=["Shift"])
    expect(unplan).to_be_visible()
    unplan.click()
    toast = page.locator(".task-undo-toast")
    expect(toast).to_contain_text("2 tasks unplanned")
    wait_for_field(page, "Glue", "start_date", None)
    wait_for_field(page, "Nuts", "start_date", None)
    assert selected_titles(page) == ["Saw", "Glue", "Nuts"]
    expect(unplan).to_be_hidden()
    toast.locator(".task-undo-btn").click()
    wait_for_field(page, "Glue", "start_date", later)
    wait_for_field(page, "Nuts", "start_date", today)
    expect(unplan).to_be_visible()   # the page has loaded them again: its menu goes by what it holds
    # The menu of a selected card offers it too.
    card(page, "Glue").locator(".task-title").click(button="right")
    page.locator(".task-menu").get_by_role("menuitem", name="Unplan").click()
    wait_for_field(page, "Glue", "start_date", None)
    wait_for_field(page, "Nuts", "start_date", None)


def test_selection_bar_done_and_toast_above_it(page, wiki):
    seed_four(page)
    card(page, "Saw").locator(".task-title").click()
    card(page, "Nuts").locator(".task-title").click(modifiers=["Control"])
    page.locator("#task-selbar [data-sel='done']").click()
    toast = page.locator(".task-undo-toast")
    expect(toast).to_contain_text("2 tasks completed")
    # They stay, ticked, and are no longer selected.
    expect(page.locator(".task-item.task-completing .task-title")).to_have_text(["Saw", "Nuts"])
    expect(page.locator("#task-selbar")).to_be_hidden()
    assert selected_titles(page) == []
    toast.locator(".task-undo-btn").click()
    expect(page.locator(".task-item.task-completing")).to_have_count(0)
    expect(card(page, "Saw")).to_be_visible()
    expect(card(page, "Nuts")).to_be_visible()


def test_menu_on_a_selected_card_acts_on_the_selection(team15b_mate, page, wiki):
    seed_four(page)
    card(page, "Saw").locator(".task-title").click()
    card(page, "Glue").locator(".task-title").click(modifiers=["Shift"])
    card(page, "Glue").locator(".task-title").click(button="right")
    menu = page.locator(".task-menu")
    expect(menu.locator(".task-menu-title")).to_have_text("2 tasks")
    assert selected_titles(page) == ["Saw", "Glue"]       # the right-click kept it
    # A task is never deleted: the menu closes them undone.
    expect(menu.get_by_role("menuitem")).to_have_text(["Tag…", "Move to list…", "Assign…", "Start today", "Done", "Won't do"])
    menu.get_by_role("menuitem", name="Won't do").click()
    toast = page.locator(".task-undo-toast")
    expect(toast).to_contain_text("2 tasks marked won't do")
    expect(card(page, "Saw")).to_have_count(0)
    expect(card(page, "Glue")).to_have_count(0)
    expect(page.locator("#task-selbar")).to_be_hidden()
    wait_until(page, lambda: sorted(t["title"] for t in page.request.get("/api/tasks/closed").json()
                                    if t["wont_do"]) == ["Glue", "Saw"])
    toast.locator(".task-undo-btn").click()
    expect(card(page, "Saw")).to_be_visible()
    expect(card(page, "Glue")).to_be_visible()
    assert page.request.get("/api/tasks/closed").json() == []
    # The ⋯ button of a card not in a multi-selection is that card's own menu.
    card(page, "Nuts").locator(".task-title").click()
    card(page, "Bolts").locator(".task-menu-btn").click()
    expect(page.locator(".task-menu .task-menu-title")).to_have_text("Bolts")


def closed_titles(page):
    return sorted(t["title"] for t in page.request.get("/api/tasks/closed").json() if t["wont_do"])


@pytest.mark.task_dialog
def test_a_task_is_closed_undone_never_deleted(page, wiki):
    seed_four(page)
    # Nothing offers Delete: not the menu, the selection bar or the edit modal.
    card(page, "Bolts").locator(".task-menu-btn").click()
    assert "Delete…" not in page.locator(".task-menu").get_by_role("menuitem").all_inner_texts()
    page.keyboard.press("Escape")
    expect(page.locator("#task-selbar [data-sel='delete']")).to_have_count(0)
    expect(page.locator("#task-delete-modal")).to_have_count(0)
    # The Delete key closes the selected task undone, with an undo.
    card(page, "Saw").locator(".task-title").click()
    page.keyboard.press("Delete")
    toast = page.locator(".task-undo-toast")
    expect(toast).to_contain_text("Marked won't do")
    expect(card(page, "Saw")).to_have_count(0)
    assert selected_titles(page) == ["Glue"]              # the selection moved on
    wait_until(page, lambda: closed_titles(page) == ["Saw"])
    toast.locator(".task-undo-btn").click()
    expect(card(page, "Saw")).to_be_visible()
    wait_until(page, lambda: closed_titles(page) == [])
    # Several: the selection bar's Won't do, one undo for all.
    card(page, "Glue").locator(".task-title").click()
    card(page, "Nuts").locator(".task-title").click(modifiers=["Shift"])
    page.locator("#task-selbar [data-sel='wontdo']").click()
    expect(toast).to_contain_text("2 tasks marked won't do")
    wait_until(page, lambda: closed_titles(page) == ["Glue", "Nuts"])
    # The edit modal's button, for an open task.
    modal = open_edit(page, "Bolts")
    modal.get_by_role("button", name="Won't do").click()
    expect(modal).to_be_hidden()
    wait_until(page, lambda: closed_titles(page) == ["Bolts", "Glue", "Nuts"])
    # In Closed they are still there, and can't be closed again or deleted.
    open_tab(page, "closed")
    expect(card(page, "Bolts")).to_be_visible()
    card(page, "Bolts").locator(".task-title").click()
    page.keyboard.press("Delete")
    expect(card(page, "Bolts")).to_be_visible()
    modal = open_edit(page, "Bolts")
    expect(modal.get_by_role("button", name="Won't do")).to_be_hidden()
    assert closed_titles(page) == ["Bolts", "Glue", "Nuts"]


def closed_as(page) -> dict:
    """How each closed task was closed, by its title."""
    return {t["title"]: "skipped" if t["wont_do"] and t["history"][-1]["event"] == "skipped"
            else "won't do" if t["wont_do"] else "done"
            for t in page.request.get("/api/tasks/closed").json()}


def close_task(page, title, how, **fields):
    """A task made and closed by `how`, the field that closes it; its id."""
    tid = page.request.post("/api/tasks", data={"title": title, **fields}).json()["id"]
    assert page.request.put(f"/api/tasks/{tid}", data={how: True}).ok
    return tid


@pytest.mark.parametrize("repeats", [{}, {"due_date": "2026-01-05", "rec_type": "daily"}], ids=["once", "repeating"])
def test_undoing_a_reopening_gives_back_wont_do(page, wiki, repeats):
    close_task(page, "Saw", "wont_do", **repeats)
    page.goto("/tasks?view=closed&group=none")
    card(page, "Saw").locator("input[type=checkbox]").uncheck()
    toast = page.locator(".task-undo-toast")
    expect(toast).to_contain_text("Task reopened")
    assert open_titles(page) == ["Saw"]
    toast.locator(".task-undo-btn").click()
    wait_until(page, lambda: closed_as(page) == {"Saw": "won't do"})
    assert open_titles(page) == []


def test_undoing_a_reopening_gives_back_a_skip_and_its_next(page, wiki):
    close_task(page, "Water plants", "skip", due_date=date.today().isoformat(), rec_type="daily")
    page.goto("/tasks?view=closed&group=none")
    card(page, "Water plants").locator("input[type=checkbox]").uncheck()
    toast = page.locator(".task-undo-toast")
    expect(toast).to_contain_text("Task reopened")
    assert task_by_title(page, "Water plants")["due_date"] == date.today().isoformat()
    toast.locator(".task-undo-btn").click()
    wait_until(page, lambda: closed_as(page) == {"Water plants": "skipped"})
    assert open_titles(page) == ["Water plants"]
    assert task_by_title(page, "Water plants")["due_date"] == tomorrow()


def test_undoing_a_reopening_of_several_gives_back_each_ones_state(page, wiki):
    daily = {"due_date": date.today().isoformat(), "rec_type": "daily"}
    close_task(page, "Bolts", "wont_do")
    close_task(page, "Glue", "completed")
    close_task(page, "Nuts", "wont_do", **daily)
    close_task(page, "Saw", "skip", **daily)
    was = {"Bolts": "won't do", "Glue": "done", "Nuts": "won't do", "Saw": "skipped"}
    assert closed_as(page) == was
    page.goto("/tasks?view=closed&group=none")
    for title in was:
        card(page, title).locator(".task-title").click(modifiers=["Control"])
    page.keyboard.press("Space")
    toast = page.locator(".task-undo-toast")
    expect(toast).to_contain_text("4 tasks reopened")
    assert open_titles(page) == ["Bolts", "Glue", "Nuts", "Saw"]
    toast.locator(".task-undo-btn").click()
    wait_until(page, lambda: closed_as(page) == was)
    assert open_titles(page) == ["Saw"]
    assert task_by_title(page, "Saw")["due_date"] == tomorrow()


def test_an_undo_of_several_refused_in_part_says_so_and_can_be_tried_again(page, wiki):
    """Of several reopened, one closed another way and one deleted since: the
    others go back, the notice says why not all did, and the undo tried again
    closes none twice (one next occurrence each)."""
    daily = {"due_date": date.today().isoformat(), "rec_type": "daily"}
    bolts = close_task(page, "Bolts", "wont_do")
    glue = close_task(page, "Glue", "wont_do")
    close_task(page, "Nuts", "completed", **daily)
    close_task(page, "Saw", "skip", **daily)
    page.goto("/tasks?view=closed&group=none")
    for title in ("Bolts", "Glue", "Nuts", "Saw"):
        card(page, title).locator(".task-title").click(modifiers=["Control"])
    page.keyboard.press("Space")
    toast = page.locator(".task-undo-toast").filter(has_text="4 tasks reopened")
    expect(toast).to_be_visible()
    assert page.request.put(f"/api/tasks/{bolts}", data={"completed": True}).ok
    assert page.request.delete(f"/api/tasks/{glue}").ok
    now = {"Bolts": "done", "Nuts": "done", "Saw": "skipped"}
    refused = page.get_by_text("The task is already done: reopen it first")
    for _ in range(2):
        toast.locator(".task-undo-btn").click()
        expect(refused).to_be_visible()
        expect(toast).to_be_visible()   # offered again
        wait_until(page, lambda: closed_as(page) == now)
        assert open_titles(page) == ["Nuts", "Saw"]
        assert {task_by_title(page, t)["due_date"] for t in ("Nuts", "Saw")} == {tomorrow()}


def test_undoing_a_reopening_leaves_a_task_closed_another_way_since(page, wiki):
    tid = close_task(page, "Saw", "wont_do")
    page.goto("/tasks?view=closed&group=none")
    card(page, "Saw").locator("input[type=checkbox]").uncheck()
    toast = page.locator(".task-undo-toast")
    expect(toast).to_contain_text("Task reopened")
    page.request.put(f"/api/tasks/{tid}", data={"completed": True})
    toast.locator(".task-undo-btn").click()
    expect(page.get_by_text("The task is already done: reopen it first")).to_be_visible()
    assert closed_as(page) == {"Saw": "done"}


def test_a_task_closed_another_way_meanwhile_says_so_and_goes(page, wiki):
    """A task closed somewhere else since the list was drawn: closing it
    another way is refused with why, and the list is read anew, as its card
    offers no Reopen."""
    seed_four(page)
    ids = {t["title"]: t["id"] for t in page.request.get("/api/tasks").json()}
    page.request.put(f"/api/tasks/{ids['Saw']}", data={"wont_do": True})
    card(page, "Saw").locator(".task-checkbox input").click()
    expect(page.get_by_text("The task is already closed as won't do: reopen it first")).to_be_visible()
    expect(card(page, "Saw")).to_have_count(0)
    page.request.put(f"/api/tasks/{ids['Glue']}", data={"completed": True})
    card(page, "Glue").locator(".task-title").click()
    page.keyboard.press("Delete")
    expect(page.get_by_text("The task is already done: reopen it first")).to_be_visible()
    expect(card(page, "Glue")).to_have_count(0)
    expect(card(page, "Bolts")).to_be_visible()


@pytest.mark.task_dialog
def test_wont_do_in_the_dialog_drops_what_was_typed(page, wiki):
    """Won't do closes the task undone as it was: what was typed in the
    dialog and not saved is not written."""
    page.request.post("/api/tasks", data={"title": "Bolts", "description": "M8", "tags": ["shed"]})
    page.goto("/tasks?view=open&group=none")
    modal = open_edit(page, "Bolts")
    modal.locator("#task-edit-title").fill("Bolts and nuts")
    task_notes(modal).set_text("M10")
    modal.locator("#task-edit-tags").press_sequentially("garden,")
    modal.locator("#task-edit-importance").select_option("high")
    modal.get_by_role("button", name="Won't do").click()
    expect(modal).to_be_hidden()
    expect(page.locator(".task-undo-toast")).to_contain_text("Marked won't do")
    expect(page.locator(".task-item")).to_have_count(0)
    settle(page)
    assert page.request.get("/api/tasks").json() == []
    [closed] = page.request.get("/api/tasks/closed").json()
    assert closed["wont_do"]
    assert (closed["title"], closed["description"], closed["tags"], closed.get("importance")) == ("Bolts", "M8", ["shed"], None)


def test_ctrl_delete_is_the_pages_not_the_selected_tasks(page, wiki):
    # Delete closes the selected tasks as won't do; Ctrl+Delete is the
    # page's Delete page, and only that: it once did both.
    page.request.post("/api/tasks", data={"title": "Keep me"})
    wiki.write("main/tasks", "# Tasks\n\n[[tasks: view=open group=none]]\n")
    page.goto("/page/main/tasks")
    card(page, "Keep me").locator(".task-title").click()
    assert selected_titles(page) == ["Keep me"]
    page.keyboard.press("Control+Delete")
    dialog = page.locator("#page-delete-dialog")
    expect(dialog).to_be_visible()
    dialog.get_by_role("button", name="Cancel").click()
    settle(page)
    expect(card(page, "Keep me")).to_be_visible()
    expect(page.get_by_text("Marked won't do")).to_have_count(0)
    assert closed_titles(page) == []


def test_new_task_in_a_list_embed_goes_into_the_list(page, wiki):
    list_page(page, wiki, "main/shop", "# Shop\n\n[[tasks: list=groceries]]\n")
    page.goto("/page/main/shop?view=open&group=none")
    # The filter says which list this is: a chip of the list's, with no ×.
    filt = page.locator(".tasks-filter .tag-chip")
    expect(filt).to_have_text(["groceries"])
    expect(filt).to_have_class(re.compile(r"\btag-chip-list\b"))
    expect(filt.locator(".tag-chip-x")).to_have_count(0)
    filter_field(page).click()
    page.keyboard.press("Backspace")      # a locked chip stays
    expect(filt).to_have_text(["groceries"])
    page.locator("#task-add-btn").click()
    modal = page.locator("#task-edit-modal")
    # The task starts in the list: the List field says so, and it has no tag for it.
    expect(modal.locator("#task-edit-list")).to_have_value("groceries")
    expect(modal.locator(".task-edit-target")).to_have_text("Adds to the list groceries: the main space sees it.")
    expect(modal.locator(".tag-chip")).to_have_count(0)
    modal.locator("#task-edit-title").fill("Bread")
    modal.get_by_role("button", name="Save").click()
    expect(card(page, "Bread")).to_be_visible()
    wait_for_field(page, "Bread", "list", "groceries")
    assert task_by_title(page, "Bread")["tags"] == []


@pytest.mark.task_dialog
def test_a_cards_list_comes_first_and_marked(page, wiki):
    make_list(page, "groceries")
    page.request.post("/api/tasks", data={"title": "Oat milk", "list": "groceries", "tags": "dairy"})
    page.goto("/tasks?view=open&group=none")
    tags = card(page, "Oat milk").locator(".task-tag")
    expect(tags).to_have_text(["groceries", "#dairy"])
    expect(tags.first).to_have_class(re.compile(r"\btask-tag-list\b"))
    # An icon and a tooltip on the list's chip, no tint in a row; a tag is plain.
    el, plain = tags.first, tags.nth(1)
    assert "svg" in el.evaluate("e => getComputedStyle(e, '::before').maskImage")
    assert plain.evaluate("e => getComputedStyle(e, '::before').content") in ("none", "normal")
    look = "e => [getComputedStyle(e).backgroundColor, getComputedStyle(e).color]"
    assert el.evaluate(look) == plain.evaluate(look)
    assert el.get_attribute("title") == "List"
    assert plain.get_attribute("title") == "Filter by #dairy"
    # The dialog's Tags are its tags alone: the list has its own field.
    modal = open_edit(page, "Oat milk")
    chips = modal.locator(".tag-chip")
    expect(chips.locator(".tag-chip-label")).to_have_text(["#dairy"])
    expect(chips.first).not_to_have_class(re.compile(r"\btag-chip-list\b"))
    expect(modal.locator("#task-edit-list")).to_have_value("groceries")
    page.keyboard.press("Escape")
    # In a view of that one list the cards don't repeat it.
    wiki.write("main/shop", "# Shop\n\n[[tasks: list=groceries]]\n")
    page.goto("/page/main/shop?view=open&group=none")
    expect(card(page, "Oat milk").locator(".task-tag")).to_have_text(["#dairy"])


def test_filter_marks_the_list_and_takes_list_words(page, wiki):
    for name in ("groceries", "hardware"):
        make_list(page, name)
    page.request.post("/api/tasks", data={"title": "Screws", "list": "groceries", "tags": "weekly,dairy"})
    wiki.write("main/shop", "# Shop\n\n[[tasks: list=groceries tag=weekly]]\n")
    page.goto("/page/main/shop?view=open&group=none")
    filt = filter_field(page)
    filt.click()
    page.keyboard.type("#dai")                   # chips come from completion
    page.keyboard.press("Enter")
    chips = page.locator(".tasks-filter .tag-chip")
    expect(chips.locator(".tag-chip-label")).to_have_text(["groceries", "#weekly", "#dairy"])
    bgs = chips.evaluate_all("cs => cs.map(c => getComputedStyle(c).backgroundColor)")
    assert bgs[1] == bgs[2] and bgs[0] != bgs[1]   # the list tinted only
    titles = chips.evaluate_all("cs => cs.map(c => c.title)")
    assert titles == ["List", "Set by this page", ""]
    expect(card(page, "Screws")).to_be_visible()
    # A tag named as a list finds nothing of the list; list: does, on any view.
    page.goto("/tasks?view=open&group=none")
    filt = filter_field(page)
    filt.fill("#groceries")
    expect(card(page, "Screws")).to_have_count(0)
    filt.fill("list:groceries")
    expect(card(page, "Screws")).to_be_visible()
    filt.fill("list:hardware")
    expect(card(page, "Screws")).to_have_count(0)
    filt.fill("-list:hardware #weekly")
    expect(card(page, "Screws")).to_be_visible()


def _focus_titles(page):
    return page.locator(".task-item .task-title")


def _by_order(page, field):
    tasks = [t for t in page.request.get("/api/tasks").json() if t[field] is not None]
    return [t["title"] for t in sorted(tasks, key=lambda t: t[field])]


def test_focus_drag_sorts_into_open_order(page, wiki):
    # A shopping list: Open is the shop's order, Focus today's list. A new item
    # added on Focus is sorted in among today's items, and so lands in the
    # shop's order right after the item above it; items not on today's list
    # keep their places.
    today_tabs(page)   # All tasks with a Today, opening on it
    today = date.today().isoformat()
    ids = [page.request.post("/api/tasks", data={"title": t, "start_date": s}).json()["id"]
           for t, s in (("Apples", today), ("Bread", None), ("Cheese", today),
                        ("Dates", None), ("Eggs", today))]
    rank(page, ids)
    page.goto("/tasks?view=today")
    page.locator("#task-add-btn").click()
    page.locator("#task-edit-title").fill("Butter")
    page.locator("#task-edit-modal").get_by_role("button", name="Save").click()
    expect(_focus_titles(page)).to_have_text(["Butter", "Apples", "Cheese", "Eggs"])
    assert task_by_title(page, "Butter")["start_date"] == today

    # Onto Apples' lower half: after it, so right after Apples in the shop,
    # before Bread, which Focus doesn't show.
    _drop(card(page, "Butter"), card(page, "Apples"), "after")
    expect(_focus_titles(page)).to_have_text(["Apples", "Butter", "Cheese", "Eggs"])
    wait_until(page, lambda: _by_order(page, "sort_order") ==
               ["Apples", "Butter", "Bread", "Cheese", "Dates", "Eggs"])

    # Moving to the top: Apples' upper half, right before it; hidden ones stay put.
    _drop(card(page, "Eggs"), card(page, "Apples"), "before")
    expect(_focus_titles(page)).to_have_text(["Eggs", "Apples", "Butter", "Cheese"])
    wait_until(page, lambda: _by_order(page, "sort_order") ==
               ["Eggs", "Apples", "Butter", "Bread", "Cheese", "Dates"])

    # Open shows the same order.
    open_tab(page, "open")
    assert _open_titles(page) == ["Eggs", "Apples", "Butter", "Bread", "Cheese", "Dates"]


def _day_titles(page, day):
    """Titles in one Plan-board day section, top to bottom."""
    return page.evaluate("""day => {
        const out = [];
        let li = document.querySelector(`.board-day-divider[data-drop-day="${day}"]`)?.nextElementSibling;
        for (; li && !li.classList.contains('board-day-divider'); li = li.nextElementSibling)
          if (li.classList.contains('task-item')) out.push(li.querySelector('.task-title').textContent.trim());
        return out;
    }""", day)


def test_board_reorders_a_day_in_open_order(page, wiki):
    # A day shows Open's order, and a drop on one of its cards edits it:
    # the task lands where the pointer is, hidden tasks keep their place.
    page.set_viewport_size({"width": 1280, "height": 1400})
    today = date.today().isoformat()
    ids = [page.request.post("/api/tasks", data={"title": t, "start_date": s}).json()["id"]
           for t, s in (("Alpha", today), ("Elsewhere", tomorrow()), ("Bravo", today), ("Charlie", today))]
    rank(page, ids)
    page.request.post("/api/tasks", data={"title": "Newbie", "start_date": today})
    page.goto("/tasks?view=open&group=day")
    expect(card(page, "Charlie")).to_be_visible()
    assert _day_titles(page, today) == ["Newbie", "Alpha", "Bravo", "Charlie"]

    _drop(card(page, "Charlie"), card(page, "Alpha"), "before")
    wait_until(page, lambda: _by_order(page, "sort_order") == ["Newbie", "Charlie", "Alpha", "Elsewhere", "Bravo"])
    assert _day_titles(page, today) == ["Newbie", "Charlie", "Alpha", "Bravo"]
    # To the top of the day: before the new task, which stays where it was.
    _drop(card(page, "Bravo"), card(page, "Newbie"), "before")
    wait_until(page, lambda: _by_order(page, "sort_order") == ["Bravo", "Newbie", "Charlie", "Alpha", "Elsewhere"])
    assert _day_titles(page, today) == ["Bravo", "Newbie", "Charlie", "Alpha"]
    expect(page.locator(".plan-subdivider")).to_have_count(0)


def test_board_drop_on_a_card_of_another_day_starts_and_places_it(page, wiki):
    page.set_viewport_size({"width": 1280, "height": 1400})
    today = date.today().isoformat()
    ids = [page.request.post("/api/tasks", data={"title": t, "start_date": s}).json()["id"]
           for t, s in (("Alpha", today), ("Bravo", today), ("Mover", tomorrow()))]
    rank(page, ids)
    page.goto("/tasks?view=open&group=day")
    _drop(card(page, "Mover"), card(page, "Bravo"), "before")
    wait_for_field(page, "Mover", "start_date", today)
    wait_until(page, lambda: _by_order(page, "sort_order") == ["Alpha", "Mover", "Bravo"])
    assert _day_titles(page, today) == ["Alpha", "Mover", "Bravo"]


def test_board_keyboard_reorders_within_a_day_only(page, wiki):
    page.set_viewport_size({"width": 1280, "height": 1400})
    today = date.today().isoformat()
    ids = [page.request.post("/api/tasks", data={"title": t, "start_date": s}).json()["id"]
           for t, s in (("Alpha", today), ("Bravo", today), ("Next", tomorrow()))]
    rank(page, ids)
    page.goto("/tasks?view=open&group=day")
    card(page, "Bravo").click()
    page.keyboard.press("Control+Shift+ArrowUp")
    wait_until(page, lambda: _by_order(page, "sort_order") == ["Bravo", "Alpha", "Next"])
    # Last of its day: it doesn't leave it downwards.
    writes = []
    page.on("request", lambda r: writes.append(r.url) if r.method != "GET" else None)
    card(page, "Alpha").click()
    page.keyboard.press("Control+Shift+ArrowDown")
    page.wait_for_timeout(300)
    assert writes == []
    assert task_by_title(page, "Alpha")["start_date"] == today
    # First of its day: it doesn't leave it upwards either.
    card(page, "Bravo").click()
    page.keyboard.press("Control+Shift+ArrowUp")
    page.wait_for_timeout(300)
    assert writes == []
    assert _day_titles(page, today) == ["Bravo", "Alpha"]


def _unplanned_rows(page):
    """Unplanned's rows top to bottom: card titles, and any label ('# …')."""
    return page.evaluate("""() => {
        const out = [];
        let li = document.querySelector('.board-day-divider[data-drop-bucket="unplanned"]')?.nextElementSibling;
        for (; li && !li.classList.contains('board-day-divider'); li = li.nextElementSibling)
          out.push(li.classList.contains('task-item') ? li.querySelector('.task-title').textContent.trim()
                   : '# ' + li.firstElementChild.textContent.trim());
        return out;
    }""")


def test_board_unplanned_reorders(page, wiki):
    page.set_viewport_size({"width": 1280, "height": 1400})
    ids = [page.request.post("/api/tasks", data={"title": t}).json()["id"] for t in ("Alpha", "Bravo")]
    rank(page, ids)
    page.request.post("/api/tasks", data={"title": "Fresh"})
    page.goto("/tasks?view=open&group=day")
    expect(card(page, "Fresh")).to_be_visible()
    assert _unplanned_rows(page) == ["Fresh", "Alpha", "Bravo"]
    _drop(card(page, "Bravo"), card(page, "Alpha"), "before")
    wait_until(page, lambda: _unplanned_rows(page) == ["Fresh", "Bravo", "Alpha"])
    _drop(card(page, "Fresh"), card(page, "Bravo"), "after")
    wait_until(page, lambda: _unplanned_rows(page) == ["Bravo", "Fresh", "Alpha"])
    page.reload()
    expect(card(page, "Fresh")).to_be_visible()
    assert _unplanned_rows(page) == ["Bravo", "Fresh", "Alpha"]
    # Sorted by deadline (or creation), no labels and no reordering.
    page.locator("select.tasks-sort").select_option("due")
    expect(page.locator(".plan-subdivider")).to_have_count(0)
    expect(page.locator('.board-day-divider[data-drop-bucket="unplanned"][data-ordered]')).to_have_count(0)


def test_board_drop_on_own_heading_changes_nothing_except_later(page, wiki):
    # A drop on the task's own section heading sends nothing (a heading
    # sets the day); Later's heading still asks for another date.
    page.set_viewport_size({"width": 1280, "height": 1400})
    today = date.today().isoformat()
    page.request.post("/api/tasks", data={"title": "Today task", "start_date": today})
    page.request.post("/api/tasks", data={"title": "Loose task"})
    far = (date.today() + timedelta(days=30)).isoformat()
    page.request.post("/api/tasks", data={"title": "Later task", "start_date": far})
    page.goto("/tasks?view=open&group=day")
    expect(card(page, "Later task")).to_be_visible()
    writes = []
    page.on("request", lambda r: writes.append(r.url) if r.method != "GET" else None)

    card(page, "Today task").drag_to(page.locator(f".board-day-divider[data-drop-day='{today}']"))
    card(page, "Loose task").drag_to(page.locator(".board-day-divider[data-drop-bucket='unplanned']"))
    page.wait_for_timeout(300)
    assert writes == []
    expect(page.locator(".tasks-datepicker")).to_have_count(0)

    card(page, "Later task").drag_to(page.locator(".board-day-divider[data-drop-bucket='later']"))
    expect(page.locator(".tasks-datepicker")).to_be_visible()


def test_focus_keyboard_moves_among_what_it_shows(page, wiki):
    today_tabs(page)   # All tasks with a Today, opening on it
    today = date.today().isoformat()
    ids = [page.request.post("/api/tasks", data={"title": t, "due_date" if t == "Deadline" else "start_date": t2}).json()["id"]
           for t, t2 in (("Deadline", today), ("Bravo", today), ("Hidden", None), ("Alpha", today))]
    rank(page, ids)
    page.goto("/tasks?view=today")
    expect(_focus_titles(page)).to_have_text(["Deadline", "Bravo", "Alpha"])
    # ↑ on the first does nothing; ↓ moves one place.
    card(page, "Deadline").click()
    page.keyboard.press("Control+Shift+ArrowUp")
    expect(_focus_titles(page)).to_have_text(["Deadline", "Bravo", "Alpha"])
    page.keyboard.press("Control+Shift+ArrowDown")
    expect(_focus_titles(page)).to_have_text(["Bravo", "Deadline", "Alpha"])
    wait_until(page, lambda: _by_order(page, "sort_order") == ["Bravo", "Deadline", "Hidden", "Alpha"])
    # ↓ again: after Alpha, past the task Today doesn't show.
    page.keyboard.press("Control+Shift+ArrowDown")
    expect(_focus_titles(page)).to_have_text(["Bravo", "Alpha", "Deadline"])
    wait_until(page, lambda: _by_order(page, "sort_order") == ["Bravo", "Hidden", "Alpha", "Deadline"])


def test_focus_limit_is_off_unless_set(page, wiki):
    today_tabs(page)   # All tasks with a Today, opening on it
    today = date.today().isoformat()
    for i in range(5):
        page.request.post("/api/tasks", data={"title": f"Task {i}", "start_date": today})
    # No limit by default: no Focus warning, no flagged day on Plan.
    page.goto("/tasks?view=today")
    expect(_focus_titles(page)).to_have_count(5)
    expect(page.locator(".today-over-limit")).to_have_count(0)
    open_tab(page, "plan")
    expect(page.locator(".board-day-divider", has_text="Today")).to_be_visible()
    expect(page.locator(".board-day--over")).to_have_count(0)
    # A tab's own limit turns it on, Today's on Today and Open's on the
    # board (no ?limit= in the address, nor All tasks' limit from before
    # tabs); the count includes Unsorted.
    page.goto("/tasks?view=today&limit=2")
    expect(page.locator(".today-over-limit")).to_have_count(0)
    registry = wiki.root / layout.lists_file()
    old = json.loads(registry.read_text())
    registry.write_text(json.dumps({**old, "all": {**old.get("all", {}), "limit": "2"}}))
    page.goto("/tasks?view=today")
    expect(page.locator(".today-over-limit")).to_have_count(0)
    limited = [dict(t, limit="5") for t in json.loads(page.locator("#tasks-tabs").get_attribute("data-tabs-shared"))]
    assert page.request.post("/api/tasks/settings", data={"all": True, "tabs": limited,
                                                          "was_tabs": json.loads(page.locator("#tasks-tabs").get_attribute("data-tabs-shared"))}).ok
    page.goto("/tasks?view=today")
    expect(page.locator(".today-over-limit")).to_contain_text("5 tasks in Today (limit: 5)")
    bar, first = box_of(page.locator(".today-over-limit")), box_of(page.locator(".task-item").first)
    assert 4 <= first["y"] - (bar["y"] + bar["height"]) <= 12      # the warning stands off the first row
    open_tab(page, "plan")
    expect(page.locator(".board-day--over")).to_have_count(1)
    # An embed of every task has All tasks' tabs, their limits; its own limit= is ignored.
    wiki.write("main/board", "# Board\n\n[[tasks: view=today limit=3]]\n")
    page.goto("/page/main/board")
    expect(page.locator(".today-over-limit")).to_contain_text("(limit: 5)")


def test_new_task_is_selected_and_scrolled_into_view(page, wiki):
    today = date.today().isoformat()
    for i in range(30):
        page.request.post("/api/tasks", data={"title": f"Filler {i}", "start_date": today})
    page.set_viewport_size({"width": 1000, "height": 600})
    page.goto("/tasks?view=today")
    expect(_focus_titles(page)).to_have_count(30)
    page.locator("#task-add-btn").click()
    page.locator("#task-edit-title").fill("Added now")
    page.locator("#task-edit-modal").get_by_role("button", name="Save").click()
    new = card(page, "Added now")
    expect(new).to_have_class(re.compile(r"\btask-selected\b"))
    expect(new).to_be_in_viewport()
    expect(page.locator(".task-item.task-selected")).to_have_count(1)


def _open_titles(page):
    """Titles of the list's tasks (not Updates'), top to bottom."""
    page.wait_for_selector(".tasks-list > .task-item")
    return page.evaluate("""() => [...document.querySelectorAll('.tasks-list > .task-item:not(.task-update)')]
      .map(el => el.querySelector('.task-title').textContent)""")


@pytest.mark.task_dialog
def test_open_is_one_list_with_new_tasks_on_top(page, wiki):
    ids = [page.request.post("/api/tasks", data={"title": t}).json()["id"] for t in ("Alpha", "Bravo")]
    rank(page, ids)
    for t in ("Old new", "Fresh"):
        page.request.post("/api/tasks", data={"title": t})
    page.request.post("/api/tasks", data={"title": "Overdue", "due_date": "2020-01-01"})
    page.goto("/tasks?view=open&group=none")
    # One manual order, no sections: a new task on top, newest first. No Due
    # section either: a due task sits where the order puts it.
    assert _open_titles(page) == ["Overdue", "Fresh", "Old new", "Alpha", "Bravo"]
    expect(page.locator(".tasks-list .plan-subdivider")).to_have_count(0)
    expect(page.locator(".task-item.task-inbox")).to_have_count(0)
    # No "Move to New" checkbox.
    card(page, "Alpha").dblclick()
    expect(page.locator("#task-edit-modal")).to_be_visible()
    expect(page.locator("#task-edit-inbox")).to_have_count(0)


@pytest.mark.task_dialog
def test_double_click_on_title_or_notes_opens_modal(page, wiki):
    """The title and the notes open the modal too; nothing is edited in place."""
    page.request.post("/api/tasks", data={"title": "Paint fence", "description": "Two coats."})
    page.goto("/tasks?view=open&group=none")
    modal = page.locator("#task-edit-modal")
    for part in (".task-title", ".task-desc"):
        if part == ".task-desc":
            open_details(page, "Paint fence")
        card(page, "Paint fence").locator(part).dblclick()
        expect(modal).to_be_visible()
        expect(page.locator("#task-edit-title")).to_have_value("Paint fence")
        page.keyboard.press("Escape")
        expect(modal).to_be_hidden()
    expect(card(page, "Paint fence").locator("input[type=text]")).to_have_count(0)


def _drop(source, target, side):
    """Drag source onto target's upper (side "before") or lower half ("after")."""
    box = box_of(target)
    source.drag_to(target, target_position={"x": box["width"] / 2,
                                            "y": box["height"] * (0.25 if side == "before" else 0.75)})


def test_open_drag_places_a_task_and_writes_no_other(page, wiki):
    page.set_viewport_size({"width": 1000, "height": 1200})
    ids = [page.request.post("/api/tasks", data={"title": t}).json()["id"] for t in ("Alpha", "Bravo")]
    rank(page, ids)
    for t in ("One", "Two"):
        page.request.post("/api/tasks", data={"title": t})
    page.goto("/tasks?view=open&group=none")
    assert _open_titles(page) == ["Two", "One", "Alpha", "Bravo"]
    before = {t["title"]: t["sort_order"] for t in page.request.get("/api/tasks").json()}
    # Onto a task: where the pointer is, here its lower half, so after it.
    _drop(card(page, "One"), card(page, "Alpha"), "after")
    wait_until(page, lambda: _open_titles(page) == ["Two", "Alpha", "One", "Bravo"])
    wait_until(page, lambda: _by_order(page, "sort_order") == ["Two", "Alpha", "One", "Bravo"])
    # (The number is whatever places it so: a move writes the moved task alone.)
    after = {t["title"]: t["sort_order"] for t in page.request.get("/api/tasks").json()}
    assert {t for t in after if after[t] != before[t]} == {"One"}
    # Up to the top, onto the first task's upper half.
    _drop(card(page, "Bravo"), card(page, "Two"), "before")
    wait_until(page, lambda: _by_order(page, "sort_order") == ["Bravo", "Two", "Alpha", "One"])
    assert _open_titles(page) == ["Bravo", "Two", "Alpha", "One"]


def test_all_tasks_are_space_by_space_and_a_drag_stays_in_its_space(page, wiki, monkeypatch):
    """alice is in the main space, her own and the space dev. All tasks
    shows the main space's tasks, then hers, then dev's, each in its own
    order. A task dragged among its space's tasks moves there; one dropped
    on a task of another space, or moved past one by the keys, stays where
    it was, and nothing is written."""
    page.set_viewport_size({"width": 1000, "height": 1200})
    (wiki.root / ".zone/spaces").mkdir(parents=True, exist_ok=True)
    (wiki.root / layout.member_list("dev")).write_text("members = alice:owns\n")
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "")})
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    for name, place in (("team", ""), ("code", "group:dev")):
        assert page.request.post("/tasks/new-list", form={"name": name, "for": place}, max_redirects=0).status == 302
    for title, fields in (("M2", {"list": "team"}), ("D2", {"list": "dev/code"}), ("P", {}), ("M1", {"list": "team"}), ("D1", {"list": "dev/code"})):
        assert page.request.post("/api/tasks", data={"title": title, **fields}).ok      # each on top of its space
    page.goto("/tasks?view=open&group=none")
    assert _open_titles(page) == ["M1", "M2", "P", "D1", "D2"]
    numbers = lambda: {t["title"]: t["sort_order"] for t in page.request.get("/api/tasks").json()}
    before = numbers()
    # Onto a task of another space: nothing moves, nothing is written.
    _drop(card(page, "D2"), card(page, "M1"), "after")
    _drop(card(page, "P"), card(page, "D1"), "after")
    settle(page)
    assert _open_titles(page) == ["M1", "M2", "P", "D1", "D2"] and numbers() == before
    # Past the last task of its space by the keys: nothing either.
    card(page, "M2").click()
    page.keyboard.press("Control+Shift+ArrowDown")
    settle(page)
    assert _open_titles(page) == ["M1", "M2", "P", "D1", "D2"] and numbers() == before
    # Among its space's tasks it moves.
    _drop(card(page, "D2"), card(page, "D1"), "before")
    wait_until(page, lambda: _open_titles(page) == ["M1", "M2", "P", "D2", "D1"])
    wait_until(page, lambda: numbers()["D2"] < numbers()["D1"])
    assert {t for t, n in numbers().items() if n != before[t]} == {"D2"}
    card(page, "M2").click()
    page.keyboard.press("Control+Shift+ArrowUp")
    wait_until(page, lambda: _open_titles(page) == ["M2", "M1", "P", "D2", "D1"])


def test_a_mouse_drag_carries_a_chip_beside_the_pointer(page, wiki):
    # The browser's drag image was the whole card, over the place it would
    # land, which hid the line that marks it. Now it is a chip with the
    # title, below and right of the pointer, and the line is in the gap
    # between the cards with a dot at its left end.
    page.add_init_script("""
      const set = DataTransfer.prototype.setDragImage;
      DataTransfer.prototype.setDragImage = function (el, x, y) {
        const cs = getComputedStyle(el), chip = el.querySelector('.task-drag-chip');
        window.__dragImage = { text: chip && chip.textContent, x, y,
                               left: parseFloat(cs.paddingLeft), top: parseFloat(cs.paddingTop) };
        return set.call(this, el, x, y);
      };
    """)
    page.set_viewport_size({"width": 1000, "height": 1200})
    ids = [page.request.post("/api/tasks", data={"title": t}).json()["id"] for t in ("Alpha", "Bravo", "Charlie")]
    rank(page, ids)
    page.goto("/tasks?view=open&group=none")
    start, target = box_of(card(page, "Charlie").locator(".task-content")), box_of(card(page, "Alpha"))
    page.mouse.move(start["x"] + 10, start["y"] + start["height"] / 2)
    page.mouse.down()
    for i in range(1, 6):
        page.mouse.move(start["x"] + 10, start["y"] + (target["y"] + target["height"] * 0.25 - start["y"]) * i / 5, steps=2)
    expect(card(page, "Alpha")).to_have_class(re.compile(r"\btask-drop-before\b"))
    image = page.evaluate("window.__dragImage")
    assert image["text"] == "Charlie"
    assert (image["x"], image["y"]) == (0, 0) and image["left"] > 0 and image["top"] > 0
    expect(page.locator(".task-drag-image")).to_have_count(0)    # pictured, then gone
    line = card(page, "Alpha").evaluate(
        "el => { const s = getComputedStyle(el, '::before'), r = el.getBoundingClientRect();"
        " return { content: s.content, top: parseFloat(s.top), left: parseFloat(s.left) } }")
    assert line["content"] == '""' and line["top"] == -5.5       # its 10px centred on the divider above
    page.mouse.up()
    wait_until(page, lambda: _open_titles(page) == ["Charlie", "Alpha", "Bravo"])


def test_the_drop_line_holds_still_and_a_drop_in_the_gap_lands_there(page, wiki):
    # Regression: the line flickered: each element inside a card fires a
    # dragleave that bubbles up to the card, which took the line off until
    # the next dragover, and the gap between two cards (no card's) took it
    # off too, where a drop did nothing. Now the line changes only with the
    # card or its side, stays over the gap, and a drop there lands at it.
    page.set_viewport_size({"width": 1000, "height": 1200})
    ids = [page.request.post("/api/tasks", data={"title": t}).json()["id"] for t in ("Alpha", "Bravo", "Charlie")]
    rank(page, ids)
    page.goto("/tasks?view=open&group=none")
    start = box_of(card(page, "Charlie").locator(".task-content"))
    alpha, bravo = box_of(card(page, "Alpha")), box_of(card(page, "Bravo"))
    y = bravo["y"] + bravo["height"] * 0.3
    page.mouse.move(start["x"] + 10, start["y"] + start["height"] / 2)
    page.mouse.down()
    page.mouse.move(start["x"] + 10, y, steps=6)
    expect(card(page, "Bravo")).to_have_class(re.compile(r"\btask-drop-before\b"))
    # From here on, count each time the line goes off Bravo.
    card(page, "Bravo").evaluate("""el => { window.__offs = 0;
      new MutationObserver(() => { if (!el.classList.contains('task-drop-before')) window.__offs++; })
        .observe(el, { attributes: true, attributeFilter: ['class'] }); }""")
    for x in (bravo["x"] + 12, bravo["x"] + 60, bravo["x"] + bravo["width"] - 20, bravo["x"] + 200):
        page.mouse.move(x, y, steps=4)                                   # across checkbox, title, ⋯
    gap = (alpha["y"] + alpha["height"] + bravo["y"]) / 2
    page.mouse.move(bravo["x"] + 200, gap, steps=3)                      # into the gap above Bravo
    page.wait_for_timeout(100)
    expect(card(page, "Bravo")).to_have_class(re.compile(r"\btask-drop-before\b"))
    assert page.evaluate("window.__offs") == 0
    page.mouse.up()
    wait_until(page, lambda: _open_titles(page) == ["Alpha", "Charlie", "Bravo"])
    expect(page.locator(".task-drop-before, .task-drop-after")).to_have_count(0)


def test_drop_lands_where_the_pointer_is_from_anywhere(page, wiki):
    # Regression: a new task landed after the task dropped on, one from
    # within the order (moving up) before it. Now the pointer decides, the
    # same from anywhere: upper half before, lower half after.
    page.set_viewport_size({"width": 1000, "height": 1200})
    ids = [page.request.post("/api/tasks", data={"title": t}).json()["id"] for t in ("Alpha", "Bravo", "Charlie")]
    rank(page, ids)
    page.request.post("/api/tasks", data={"title": "New"})
    page.goto("/tasks?view=open&group=none")
    assert _open_titles(page) == ["New", "Alpha", "Bravo", "Charlie"]
    _drop(card(page, "New"), card(page, "Bravo"), "before")          # down
    wait_until(page, lambda: _open_titles(page) == ["Alpha", "New", "Bravo", "Charlie"])
    _drop(card(page, "Charlie"), card(page, "Alpha"), "before")      # up
    wait_until(page, lambda: _open_titles(page) == ["Charlie", "Alpha", "New", "Bravo"])
    _drop(card(page, "Charlie"), card(page, "New"), "after")         # down
    wait_until(page, lambda: _open_titles(page) == ["Alpha", "New", "Charlie", "Bravo"])
    _drop(card(page, "Bravo"), card(page, "Alpha"), "after")         # up
    wait_until(page, lambda: _open_titles(page) == ["Alpha", "Bravo", "New", "Charlie"])
    wait_until(page, lambda: _by_order(page, "sort_order") == ["Alpha", "Bravo", "New", "Charlie"])


def test_closed_tasks_survive_the_load_race(page, wiki):
    # Regression: the closed tasks were fetched in parallel with the open
    # ones. When they arrived first, the open tasks replaced the list and the
    # closed ones were lost for good. (It showed in the link's count of
    # matches in Closed, which is gone; Closed opened while the list reloads
    # is the same race.)
    t = page.request.post("/api/tasks", data={"title": "Buy milk"}).json()
    page.request.put(f"/api/tasks/{t['id']}", data={"completed": True})
    page.request.post("/api/tasks", data={"title": "Something else"})

    def slow_open_tasks(route):
        page.wait_for_timeout(400)  # the closed tasks arrive first
        route.continue_()
    page.route("**/api/tasks", slow_open_tasks)
    page.goto("/tasks?view=open&group=none")
    expect(card(page, "Something else")).to_be_visible()
    # Only once the (slow) open tasks are in: before that Closed already
    # showed the task, and the bug only struck when they replaced the list.
    with page.expect_response("**/api/tasks"):
        page.evaluate("() => { document.dispatchEvent(new Event('visibilitychange')); }")  # the list reloads
        page.locator("#task-closed-link").click()
        expect(card(page, "Buy milk")).to_be_visible()
    page.wait_for_timeout(300)
    expect(card(page, "Buy milk")).to_be_visible()
    expect(card(page, "Something else")).to_have_count(0)


def shown_titles(page):
    return page.locator(".task-item .task-title").all_text_contents()


def open_titles(page):
    return sorted(t["title"] for t in page.request.get("/api/tasks").json())


def ticked(page, title):
    """The card of a task ticked off here: still shown, ticked and struck."""
    c = card(page, title)
    expect(c).to_have_class(re.compile(r"\btask-completing\b"))
    expect(c.locator(".task-checkbox input")).to_be_checked()
    return c


def test_a_ticked_task_is_done_at_once_and_stays_where_it_was(page, wiki):
    # A tick is saved at once (it used to wait 5 s, and was lost when the
    # page was left meanwhile), and the card stays in its place, struck, so
    # the list doesn't move under the next tick.
    for title in ("Gamma", "Beta", "Alpha"):
        page.request.post("/api/tasks", data={"title": title})
    page.goto("/tasks?view=open&group=none")
    assert shown_titles(page) == ["Alpha", "Beta", "Gamma"]
    card(page, "Beta").locator("input[type=checkbox]").check()
    wait_until(page, lambda: open_titles(page) == ["Alpha", "Gamma"])
    ticked(page, "Beta")
    expect(page.locator("#task-closed-link")).to_have_text("Closed (1) →")
    card(page, "Alpha").locator("input[type=checkbox]").check()
    wait_until(page, lambda: open_titles(page) == ["Gamma"])
    for title in ("Alpha", "Beta"):
        ticked(page, title)
    assert shown_titles(page) == ["Alpha", "Beta", "Gamma"]
    # A reload of the list (the tab shown again) keeps them.
    page.evaluate("document.dispatchEvent(new Event('visibilitychange'))")
    page.wait_for_timeout(300)
    assert shown_titles(page) == ["Alpha", "Beta", "Gamma"]
    ticked(page, "Beta")
    # Its menu is a closed task's.
    card(page, "Beta").locator(".task-menu-btn").click()
    expect(page.locator(".task-menu").get_by_role("menuitem", name="Reopen")).to_be_visible()
    page.keyboard.press("Escape")

    # Unticked: open again in its place, and nothing of it in its history.
    card(page, "Beta").locator("input[type=checkbox]").uncheck()
    wait_until(page, lambda: sorted(open_titles(page)) == ["Beta", "Gamma"])
    expect(card(page, "Beta")).not_to_have_class(re.compile(r"\btask-completing\b"))
    expect(card(page, "Beta").locator(".task-checkbox input")).not_to_be_checked()
    assert shown_titles(page) == ["Alpha", "Beta", "Gamma"]
    assert [e["event"] for e in task_by_title(page, "Beta").get("history") or []
            if e["event"] in ("done", "reopened")] == []
    # Space unticks too, and ticks.
    card(page, "Alpha").locator(".task-title").click()
    page.keyboard.press("Space")
    wait_until(page, lambda: sorted(open_titles(page)) == ["Alpha", "Beta", "Gamma"])
    expect(card(page, "Alpha")).not_to_have_class(re.compile(r"\btask-completing\b"))
    page.keyboard.press("Space")
    wait_until(page, lambda: sorted(open_titles(page)) == ["Beta", "Gamma"])
    ticked(page, "Alpha")

    # Loaded again, the page shows what is open.
    page.reload()
    expect(card(page, "Gamma")).to_be_visible()
    expect(card(page, "Alpha")).to_have_count(0)


def test_ticked_tasks_go_when_the_view_shows_something_else(page, wiki):
    today_tabs(page)   # All tasks with a Today, opening on it
    today = date.today().isoformat()
    for title in ("Alpha", "Beta", "Gamma"):
        page.request.post("/api/tasks", data={"title": title, "start_date": today})
    page.goto("/tasks?view=open&group=none")
    # Another tab.
    card(page, "Alpha").locator("input[type=checkbox]").check()
    ticked(page, "Alpha")
    wait_until(page, lambda: "Alpha" not in open_titles(page))
    open_tab(page, "focus")
    expect(card(page, "Beta")).to_be_visible()
    expect(card(page, "Alpha")).to_have_count(0)
    # The filter.
    card(page, "Beta").locator("input[type=checkbox]").check()
    ticked(page, "Beta")
    wait_until(page, lambda: open_titles(page) == ["Gamma"])
    filter_field(page).fill("a")
    expect(card(page, "Gamma")).to_be_visible()
    expect(card(page, "Beta")).to_have_count(0)
    # They are under Closed.
    filter_field(page).fill("")
    open_tab(page, "closed")
    expect(card(page, "Alpha")).to_be_visible()
    expect(card(page, "Beta")).to_be_visible()


def test_ticked_tasks_go_ten_minutes_after_the_last_tick(page, wiki):
    for title in ("Alpha", "Beta", "Gamma"):
        page.request.post("/api/tasks", data={"title": title})
    page.clock.install()
    page.goto("/tasks?view=open&group=none")
    card(page, "Alpha").locator("input[type=checkbox]").check()
    ticked(page, "Alpha")
    page.clock.run_for(9 * 60 * 1000)
    ticked(page, "Alpha")
    # Another tick: both stay ten minutes from now.
    card(page, "Beta").locator("input[type=checkbox]").check()
    ticked(page, "Beta")
    page.clock.run_for(9 * 60 * 1000)
    for title in ("Alpha", "Beta"):
        ticked(page, title)
    # Not while a menu is open: they go once it is closed.
    card(page, "Gamma").locator(".task-menu-btn").click()
    expect(page.locator(".task-menu")).to_be_visible()
    page.clock.run_for(2 * 60 * 1000)
    ticked(page, "Alpha")
    page.keyboard.press("Escape")
    expect(page.locator(".task-menu")).to_have_count(0)
    expect(card(page, "Gamma").locator(".task-menu-btn")).to_be_focused()
    page.clock.run_for(6000)
    expect(card(page, "Alpha")).to_have_count(0)
    expect(card(page, "Beta")).to_have_count(0)
    expect(card(page, "Gamma")).to_be_visible()
    wait_until(page, lambda: open_titles(page) == ["Gamma"])


def test_ticked_tasks_stay_while_a_mouse_button_is_down(page, wiki):
    # Regression: the ticked cards left under a pressed button, the list
    # slid up, and the few pixels a hand moves made the press a drag that
    # dropped the pressed card as many places down as cards had left.
    for title in ("Gamma", "Beta", "Alpha"):
        page.request.post("/api/tasks", data={"title": title})
    reorders = []
    page.on("request", lambda r: reorders.append(r.post_data) if r.url.endswith("/api/tasks/reorder") else None)
    page.clock.install()
    page.goto("/tasks?view=open&group=none")
    card(page, "Alpha").locator("input[type=checkbox]").check()
    ticked(page, "Alpha")
    page.clock.run_for(10 * 60 * 1000 - 500)
    box = box_of(card(page, "Beta").locator(".task-content"), moving=True)
    x, y = box["x"] + 60, box["y"] + box["height"] / 2
    page.mouse.move(x, y)
    page.mouse.down()
    page.clock.run_for(60 * 1000)
    ticked(page, "Alpha")
    for d in (2, 4, 6, 8):                  # the hand's few pixels: a drag, dropped where it began
        page.mouse.move(x + d, y + d / 2)
    page.mouse.up()
    page.clock.run_for(6000)
    expect(card(page, "Alpha")).to_have_count(0)
    assert shown_titles(page) == ["Beta", "Gamma"] and reorders == []


def test_a_press_on_the_box_that_moves_ticks_and_drags_nothing(page, wiki):
    # Regression: a press on the box that moved a few pixels picked the
    # whole card up: no tick, and a drop wherever the button came up.
    for title in ("Gamma", "Beta", "Alpha"):
        page.request.post("/api/tasks", data={"title": title})
    page.goto("/tasks?view=open&group=none")
    page.evaluate("() => { window.__drags = 0; document.addEventListener('dragstart', () => window.__drags++, true); }")
    box = box_of(card(page, "Alpha").locator(".task-checkbox input"))
    x, y = box["x"] + box["width"] / 2, box["y"] + box["height"] / 2
    page.mouse.move(x, y)
    page.mouse.down()
    for d in (1, 2, 3, 4):
        page.mouse.move(x + d, y + d)
    page.mouse.up()
    ticked(page, "Alpha")
    # Nor does a press on a button of the card.
    box = box_of(card(page, "Beta").locator(".task-menu-btn"))
    x, y = box["x"] + box["width"] / 2, box["y"] + box["height"] / 2
    page.mouse.move(x, y)
    page.mouse.down()
    for d in (1, 2, 3, 4):
        page.mouse.move(x - d, y + d)
    page.mouse.up()
    page.keyboard.press("Escape")
    assert page.evaluate("window.__drags") == 0
    # The card whose box was pressed is picked up by its line as before.
    card(page, "Alpha").locator("input[type=checkbox]").uncheck()
    expect(card(page, "Alpha")).not_to_have_class(re.compile(r"\btask-completing\b"))
    _drop(card(page, "Alpha"), card(page, "Beta"), "after")
    wait_until(page, lambda: shown_titles(page) == ["Beta", "Alpha", "Gamma"])


def test_a_ticked_task_is_not_counted_and_not_dragged(page, wiki):
    # On the board a ticked task stays in its day, which counts what is
    # still to do.
    today = date.today().isoformat()
    for title in ("Gamma", "Beta", "Alpha"):
        page.request.post("/api/tasks", data={"title": title, "start_date": today, "due_date": today})
    page.goto("/tasks?view=open&group=day")
    head = page.locator(f".board-day-divider[data-drop-day='{today}']")
    expect(head.locator(".board-day-count")).to_have_text("3")
    expect(head.locator(".board-day-due")).to_have_text("3 due")
    expect(card(page, "Beta")).to_have_attribute("draggable", "true")
    card(page, "Beta").locator("input[type=checkbox]").check()
    ticked(page, "Beta")
    expect(head.locator(".board-day-count")).to_have_text("2")
    expect(head.locator(".board-day-due")).to_have_text("2 due")
    expect(card(page, "Beta")).not_to_have_attribute("draggable", "true")
    assert shown_titles(page) == ["Alpha", "Beta", "Gamma"]


def test_moving_a_task_past_a_ticked_one(page, wiki):
    for title in ("Gamma", "Beta", "Alpha"):
        page.request.post("/api/tasks", data={"title": title})
    page.goto("/tasks?view=open&group=none")
    card(page, "Beta").locator("input[type=checkbox]").check()
    ticked(page, "Beta")
    wait_until(page, lambda: open_titles(page) == ["Alpha", "Gamma"])
    card(page, "Alpha").locator(".task-title").click()
    page.keyboard.press("Control+Shift+ArrowDown")
    assert shown_titles(page) == ["Beta", "Alpha", "Gamma"]
    page.keyboard.press("Control+Shift+ArrowDown")
    assert shown_titles(page) == ["Beta", "Gamma", "Alpha"]
    ticked(page, "Beta")
    # The ticked one isn't moved.
    card(page, "Beta").locator(".task-title").click()
    page.keyboard.press("Control+Shift+ArrowDown")
    assert shown_titles(page) == ["Beta", "Gamma", "Alpha"]
    # The server has the open tasks' order.
    page.reload()
    expect(card(page, "Gamma")).to_be_visible()
    assert shown_titles(page) == ["Gamma", "Alpha"]


def test_several_done_at_once_stay_ticked_with_an_undo(page, wiki):
    for title in ("Gamma", "Beta", "Alpha"):
        page.request.post("/api/tasks", data={"title": title})
    page.goto("/tasks?view=open&group=none")
    card(page, "Alpha").locator(".task-title").click()
    card(page, "Beta").locator(".task-title").click(modifiers=["Shift"])
    page.keyboard.press("Space")
    wait_until(page, lambda: open_titles(page) == ["Gamma"])
    for title in ("Alpha", "Beta"):
        ticked(page, title)
    assert shown_titles(page) == ["Alpha", "Beta", "Gamma"]
    expect(page.locator(".task-undo-toast")).to_contain_text("2 tasks completed")
    # One of them unticked, as one ticked alone is.
    card(page, "Beta").locator("input[type=checkbox]").uncheck()
    wait_until(page, lambda: open_titles(page) == ["Beta", "Gamma"])
    expect(card(page, "Beta")).not_to_have_class(re.compile(r"\btask-completing\b"))
    ticked(page, "Alpha")
    card(page, "Alpha").locator(".task-title").click()
    page.keyboard.press("Space")
    wait_until(page, lambda: open_titles(page) == ["Alpha", "Beta", "Gamma"])
    assert shown_titles(page) == ["Alpha", "Beta", "Gamma"]
    # And the toast's Undo takes them all back.
    card(page, "Alpha").locator(".task-title").click()
    card(page, "Beta").locator(".task-title").click(modifiers=["Shift"])
    page.keyboard.press("Space")
    wait_until(page, lambda: open_titles(page) == ["Gamma"])
    page.locator(".task-undo-btn").click()
    wait_until(page, lambda: sorted(open_titles(page)) == ["Alpha", "Beta", "Gamma"])
    for title in ("Alpha", "Beta"):
        expect(card(page, title)).not_to_have_class(re.compile(r"\btask-completing\b"))


def test_unticking_a_repeating_task_takes_its_next_one_back(page, wiki):
    today = date.today().isoformat()
    page.request.post("/api/tasks", data={"title": "Water plants", "due_date": today, "rec_type": "daily"})
    page.goto("/tasks?view=open&group=none")
    card(page, "Water plants").locator("input[type=checkbox]").check()
    # The done one stays ticked beside the next one.
    expect(page.locator(".task-item")).to_have_count(2)
    expect(page.locator(".task-item.task-completing")).to_have_count(1)
    wait_until(page, lambda: open_titles(page) == ["Water plants"])
    assert task_by_title(page, "Water plants")["due_date"] > today
    page.locator(".task-item.task-completing input[type=checkbox]").uncheck()
    expect(page.locator(".task-item")).to_have_count(1)
    expect(page.locator(".task-item.task-completing")).to_have_count(0)
    wait_until(page, lambda: open_titles(page) == ["Water plants"])
    assert task_by_title(page, "Water plants")["due_date"] == today


def test_copy_link_to_a_task(page, wiki):
    # ⋯ → Copy link puts the task's /tasks?task= link in the clipboard (a
    # done one's on Completed); opening it selects the task.
    tid = page.request.post("/api/tasks", data={"title": "Call Bob"}).json()["id"]
    done = page.request.post("/api/tasks", data={"title": "Old one"}).json()["id"]
    page.request.put(f"/api/tasks/{done}", data={"completed": True})
    page.context.grant_permissions(["clipboard-read", "clipboard-write"])
    page.goto("/tasks?view=open&group=none")
    card(page, "Call Bob").locator(".task-menu-btn").click()
    page.locator(".task-menu").get_by_role("menuitem", name="Copy link").click()
    expect(page.locator(".task-undo-toast")).to_contain_text("Link copied")
    base = page.url.split("/tasks")[0]
    link = page.evaluate("navigator.clipboard.readText()")
    assert link == f"{base}/tasks?task={tid}&view=open"
    page.goto("/")
    page.goto(link)
    expect(card(page, "Call Bob")).to_have_class(re.compile(r"\btask-selected\b"))

    open_tab(page, "closed")
    card(page, "Old one").locator(".task-menu-btn").click()
    page.locator(".task-menu").get_by_role("menuitem", name="Copy link").click()
    expect(page.locator(".task-undo-toast")).to_contain_text("Link copied")
    assert page.evaluate("navigator.clipboard.readText()") == f"{base}/tasks?task={done}&view=closed"


def test_click_on_checkbox_label_ticks_without_selecting(page, wiki):
    # A press on the checkbox's label (on touch it reaches beside the box)
    # ticks it like one on the box: it used to select the card as well.
    page.request.post("/api/tasks", data={"title": "Water plants"})
    page.goto("/tasks?view=open&group=none")
    c = card(page, "Water plants")
    label = c.locator(".task-checkbox")
    label.dispatch_event("mousedown", {"button": 0})
    label.dispatch_event("click")
    expect(c).to_contain_class("task-completing")
    expect(c).not_to_contain_class("task-selected")


def test_keep_task_goes_back_to_open_and_unticks(page, wiki):
    # Ticking off a keep task (a staple on a shopping list) takes it back to
    # Open with the day it was last done; its card stays ticked on Today
    # meanwhile, and unticking it gives its dates back.
    today_tabs(page)   # All tasks with a Today, opening on it
    today = date.today().isoformat()
    page.request.post("/api/tasks", data={"title": "Milk", "keep": True, "start_date": today})
    page.request.post("/api/tasks", data={"title": "Bread", "keep": True, "start_date": today})
    page.goto("/tasks?view=today")
    expect(card(page, "Milk").locator(".task-keep")).to_be_visible()
    card(page, "Milk").locator("input[type=checkbox]").check()
    wait_for_field(page, "Milk", "start_date", None)
    assert task_by_title(page, "Milk")["closed_at"] is None
    assert task_by_title(page, "Milk")["last_done"] == today
    ticked(page, "Milk")
    assert shown_titles(page) == ["Bread", "Milk"]

    card(page, "Milk").locator("input[type=checkbox]").uncheck()
    wait_for_field(page, "Milk", "start_date", today)
    expect(card(page, "Milk")).not_to_have_class(re.compile(r"\btask-completing\b"))
    assert task_by_title(page, "Milk")["last_done"] is None

    # Done again, it waits on Open with the day it was last done.
    card(page, "Milk").locator("input[type=checkbox]").check()
    wait_for_field(page, "Milk", "last_done", today)
    open_tab(page, "open")
    expect(card(page, "Milk").locator(".task-last-done")).to_be_visible()
    expect(card(page, "Milk")).not_to_have_class(re.compile(r"\btask-completing\b"))
    open_tab(page, "focus")
    expect(card(page, "Bread")).to_be_visible()
    expect(card(page, "Milk")).to_have_count(0)


def test_keep_checkbox_in_modal(page, wiki):
    # A list whose new tasks are keep tasks (its setting); a keep task can't repeat.
    list_page(page, wiki, "main/shop", "# Shop\n\n[[tasks: list=groceries keep=1 view=open group=none]]\n")
    page.goto("/page/main/shop")
    page.locator("#task-add-btn").click()
    keep = page.locator("#task-edit-keep")
    expect(keep).to_be_checked()
    page.locator("#task-edit-title").fill("Bread")
    page.locator("#task-edit-form button[type=submit]").click()
    expect(card(page, "Bread")).to_be_visible()
    wait_for_field(page, "Bread", "keep", True)

    expect(card(page, "Bread")).to_have_class(re.compile(r"\btask-selected\b"))  # a new task is selected
    page.keyboard.press("Enter")
    expect(page.locator("#task-edit-modal")).to_be_visible()
    expect(keep).to_be_checked()
    expect(page.locator("#task-edit-rec-type")).to_be_disabled()
    keep.uncheck()
    page.locator("#task-edit-form button[type=submit]").click()
    wait_for_field(page, "Bread", "keep", False)


@pytest.mark.task_dialog
def test_a_task_in_a_private_list_is_private(page, wiki, monkeypatch):
    # With users: a task made in a private list of yours is private (🔒 on
    # the card, in your own task files), and stays so in your Inbox; moved
    # into a shared list, it is shared, which the dialog says before Save.
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "token")})
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    make_list(page, "team")
    list_page(page, wiki, layout.own("alice", "todo"), "# Todo\n\n[[tasks: list=errands view=open group=none]]\n")
    page.goto(f"/page/{layout.own("alice", "todo")}")
    page.locator("#task-add-btn").click()
    lists, note = page.locator("#task-edit-list"), page.locator("#task-edit-list-note")
    expect(lists).to_have_value("private/errands")
    expect(lists.locator("option")).to_have_text(["🔒 Inbox", "team", "Private / errands: only you", "New list…"])
    expect(page.locator(".task-edit-target")).to_have_text(say.adds_to(say.ONLY_YOU, "Private / errands"))
    expect(note).to_be_hidden()                                      # a new task: the line under the title says it
    expect(page.locator("#task-edit-private")).to_have_count(0)      # no Private box: the list says it
    page.locator("#task-edit-title").fill("Gift for Bob")
    page.locator("#task-edit-form button[type=submit]").click()
    expect(card(page, "Gift for Bob").locator(".task-private")).to_be_visible()
    wait_for_field(page, "Gift for Bob", "private", True)
    assert "Gift for Bob" in (wiki.root / layout.tasks_file(layout.own("alice"), "errands")).read_text()

    page.keyboard.press("Enter")   # the new task is selected: edit it
    expect(lists).to_have_value("private/errands")
    lists.select_option("")        # her Inbox: as private as her list
    expect(note).to_have_text(say.PRIVATE_TASK)
    lists.select_option("team")
    expect(note).to_have_text("Who is in the main space will see and change this task. It can’t be made private again.")
    lists.select_option("private/errands")
    expect(note).to_have_text(say.PRIVATE_TASK)
    lists.select_option("team")
    page.locator("#task-edit-form button[type=submit]").click()
    say_yes(page)
    wait_for_field(page, "Gift for Bob", "private", False)
    assert task_by_title(page, "Gift for Bob")["list"] == "team"
    # It left the list this page shows; All tasks has it, without the lock.
    expect(card(page, "Gift for Bob")).to_have_count(0)
    page.goto("/tasks?view=open&group=none")
    expect(card(page, "Gift for Bob")).to_be_visible()
    expect(card(page, "Gift for Bob").locator(".task-private")).to_have_count(0)
    assert "Gift for Bob" in (wiki.root / layout.tasks_file(list="team")).read_text()
    # No undo of a share: the toast that says where it went has none to take it back.
    assert not (wiki.root / layout.tasks_file(layout.own("alice"), "errands")).exists()
    # A shared task doesn't go back: neither her list nor her Inbox is offered.
    open_edit(page, "Gift for Bob")
    expect(lists.locator("option[value='private/errands']")).to_have_attribute("disabled", "")
    expect(lists.locator("option").first).to_have_attribute("disabled", "")


def test_a_tag_named_as_a_private_list_keeps_a_task_shared(page, wiki, monkeypatch):
    # gifts is alice's private list, but a tag of that name is a tag: the
    # task stays where its list says. In the title, #gifts is the list.
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "token")})
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    make_list(page, "gifts", private=True)
    make_list(page, "team")
    page.goto("/tasks?list=team&view=open&group=none")
    page.locator("#task-add-btn").click()
    lists = page.locator("#task-edit-list")
    expect(lists).to_have_value("team")         # a shared list: the tag doesn't change that
    page.locator("#task-edit-title").fill("Book")
    page.locator("#task-edit-tags").fill("gifts ")
    expect(lists).to_have_value("team")
    expect(page.locator("#task-edit-list-note")).to_be_hidden()
    expect(page.locator(".task-edit-target")).to_have_text(say.adds_to(say.MAIN_SEES, "team"))
    page.locator("#task-edit-form button[type=submit]").click()
    wait_for_field(page, "Book", "private", False)
    assert task_by_title(page, "Book")["tags"] == ["gifts"] and task_by_title(page, "Book")["list"] == "team"
    # Nor does the title's #gifts, on a page of her own space: a #word in
    # a title is a tag, and the new task goes into her Inbox with it.
    wiki.write(layout.own("alice", "wishes"), "# Wishes\n\n[[tasks: tag=wish view=open group=none]]\n")
    page.goto(f"/page/{layout.own("alice", "wishes")}")
    page.locator("#task-add-btn").click()
    page.locator("#task-edit-title").fill("Ring #gifts")
    expect(page.locator(".task-edit-target")).to_have_text(say.adds_to(say.ONLY_YOU))
    page.locator("#task-edit-form button[type=submit]").click()
    wait_for_field(page, "Ring", "private", True)
    assert (task_by_title(page, "Ring").get("list") or "") == "" and sorted(task_by_title(page, "Ring")["tags"]) == ["gifts", "wish"]


def test_c_t_makes_a_private_task_in_the_users_inbox(page, wiki, monkeypatch):
    # With users, c t starts in the user's Inbox, whatever she pinned: a task
    # nobody chose a place for is not everyone's, and the dialog says who
    # sees it. It is in her My tasks and on her Inbox's pill; bob sees nothing of it.
    page.set_viewport_size(TABLET)   # the row of pills: the sidebar has no names there
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "token"), "bob": ("pw", "t2")})
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    make_list(page, "team", pin=True)
    wiki.write("main/garden", "# Garden\n")
    page.goto("/page/main/garden")
    page.keyboard.press("c")
    page.keyboard.press("t")
    modal = page.locator(".task-edit-modal[open]")
    lists = modal.locator("select[id^=task-edit-list]")
    target = modal.locator(".task-edit-target")
    expect(lists).to_have_value("")
    expect(lists.locator("option")).to_have_text(["🔒 Inbox", "team", "New list…"])
    expect(target).to_have_text(say.adds_to(say.ONLY_YOU))
    expect(modal.locator("[id^=task-edit-start]")).to_have_value(date.today().isoformat())
    lists.select_option("team")
    expect(target).to_have_text(say.adds_to(say.MAIN_SEES, "team"))
    lists.select_option("")
    expect(target).to_have_text(say.adds_to(say.ONLY_YOU))
    modal.locator("[id^=task-edit-title]").fill("Call the bank")
    modal.locator("button[type=submit]").click()
    expect(modal).to_be_hidden()
    wait_for_field(page, "Call the bank", "private", True)
    made = task_by_title(page, "Call the bank")
    assert "list" not in made and "assignee" not in made
    assert "Call the bank" in (wiki.root / layout.tasks_file(layout.own("alice"))).read_text()
    assert not (wiki.root / layout.tasks_file()).exists()   # the main space's file: not hers to make
    # The Tasks link counts it; My tasks and her Inbox show it, with a lock.
    link = page.locator(".sidebar .module-link[data-module=tasks]")
    expect(link.locator(".module-focus")).to_have_text("1")
    link.click()
    page.wait_for_url(re.compile(r"/tasks\?list=mine$"))
    expect(card(page, "Call the bank").locator(".task-private")).to_be_visible()
    inbox = page.locator('.tasks-place[data-place="inbox"]')
    expect(inbox.locator(".module-focus")).to_have_text("1")
    expect(inbox.locator(".tasks-place-lock")).to_have_count(0)         # its tray says what it is, its tooltip whose
    expect(inbox).to_have_attribute("title", f"Inbox: new tasks land here ({say.ONLY_YOU})")
    inbox.click()
    page.wait_for_url(re.compile(r"/tasks\?list=inbox$"))
    expect(page.locator("h1")).to_have_text("Inbox")
    expect(page.locator(".tasks-inbox-line")).to_have_text(
        "New tasks land here, and only you see them. Move one to a list to file it; in a shared list who is in its space sees it.")
    expect(card(page, "Call the bank")).to_be_visible()
    # bob doesn't see it: not in the API, not in his Inbox, not on his Tasks link.
    page.request.post("/login", form={"username": "bob", "password": "pw"})
    assert "Call the bank" not in [t["title"] for t in page.request.get("/api/tasks").json()]
    page.goto("/tasks?list=inbox")
    expect(page.locator("h1")).to_have_text("Inbox")
    expect(page.locator(".task-item")).to_have_count(0)
    expect(page.locator(".sidebar .module-link[data-module=tasks] .module-focus")).to_be_hidden()


def test_a_name_on_a_new_inbox_task_asks_for_a_shared_list(page, wiki, monkeypatch):
    # The Inbox is its user's alone and a task for someone is shared work:
    # naming someone on a new task nobody chose a list for asks for a shared
    # list, in the List field: it is marked, the line under the title says
    # why, and only shared lists can be chosen in it. None is chosen for the
    # user (the List field moved by itself once, and a task went where nobody
    # had looked), and the line has no picker of its own (it had the lists as
    # buttons once, a second one beside the field). Save asks for a list.
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "token"), "bob": ("pw", "t2")})
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    make_list(page, "own", private=True, pin=True)        # a private list, pinned first: no place for it either
    wiki.write("main/garden", "# Garden\n")
    page.goto("/page/main/garden")
    modal = page.locator(".task-edit-modal[open]")
    lists = modal.locator("select[id^=task-edit-list]")
    field = modal.locator("[data-field=list]")
    target = modal.locator(".task-edit-target")
    title = modal.locator("[id^=task-edit-title]")
    warn, marked = re.compile(r"\btask-edit-target-warn\b"), re.compile(r"\btask-prop-warn\b")
    asks = "A task for bob needs a shared list: choose or make one in List."
    to_choose = "el => [...el.options].filter(o => !o.disabled).map(o => o.textContent)"

    def c_t():
        page.keyboard.press("c")
        page.keyboard.press("t")
        expect(lists).to_have_value("")

    # No shared list: the line under the title says what is missing, the
    # field it speaks of is there and marked, and Save refuses.
    c_t()
    title.fill("Ask about the loan @bob")
    expect(lists).to_have_value("")
    expect(target).to_have_text(asks)
    expect(target).to_have_class(warn)
    expect(target.locator("button")).to_have_count(0)     # the field is where a list is chosen
    assert target.evaluate("el => getComputedStyle(el).color") == "rgb(146, 64, 14)"     # a warning, not the muted line
    expect(lists).to_be_visible()
    expect(field).to_have_class(marked)
    assert field.evaluate("el => getComputedStyle(el).borderTopColor") == "rgb(146, 64, 14)"
    assert lists.evaluate(to_choose) == ["New list…"]     # her Inbox and her own list are no place for it
    modal.locator("button[type=submit]").click()
    expect(modal).to_be_visible()
    assert lists.evaluate("el => el.validationMessage") == "A task for someone else needs a shared list"
    assert page.request.get("/api/tasks").json() == []
    title.fill("Ask about the loan")                      # the name gone: her Inbox will do
    expect(target).to_have_text(say.adds_to(say.ONLY_YOU))
    expect(target).not_to_have_class(warn)
    expect(field).not_to_have_class(marked)
    assert lists.evaluate(to_choose) == ["🔒 Inbox", "Private / own: only you", "New list…"]
    # The same for a name in the Assignee field, which is there with her own.
    expect(modal.locator(".task-field-assignee .tag-chip-label")).to_have_text(["@alice"])
    modal.locator("input[name=assignee]").fill("bob")
    expect(target).to_have_text(asks)
    expect(field).to_have_class(marked)
    modal.locator("input[name=assignee]").fill("bo")      # half a name: someone, not yet who
    expect(target).to_have_text("A task for someone else needs a shared list: choose or make one in List.")
    modal.locator("input[name=assignee]").fill("")
    expect(target).to_have_text(say.adds_to(say.ONLY_YOU))
    expect(field).not_to_have_class(marked)
    page.keyboard.press("Escape")

    # Shared lists: they are what the field lets her choose, A–Z, and none is
    # taken for her; Save without one still asks.
    for name in ("team", "board", "zoo"):
        make_list(page, name)
    page.goto("/page/main/garden")
    c_t()
    title.fill("Ask about the loan @bob")
    expect(target).to_have_text(asks)
    expect(field).to_have_class(marked)
    assert lists.evaluate(to_choose) == ["board", "team", "zoo", "New list…"]
    expect(lists).to_have_value("")                       # nothing chosen for her
    modal.locator("button[type=submit]").click()
    expect(modal).to_be_visible()
    assert lists.evaluate("el => el.validationMessage") == "A task for someone else needs a shared list"
    title.fill("Ask about the loan")                      # without the name there is nothing to ask
    expect(target).to_have_text(say.adds_to(say.ONLY_YOU))
    expect(field).not_to_have_class(marked)
    title.fill("Ask about the loan @bob")
    lists.select_option("team")
    expect(target).to_have_text(say.adds_to(say.MAIN_SEES, "team"))
    expect(target).not_to_have_class(warn)
    expect(field).not_to_have_class(marked)
    assert lists.evaluate(to_choose) == ["🔒 Inbox", "board", "team", "zoo", "Private / own: only you", "New list…"]
    title.fill("Ask about the loan")                      # chosen by hand: it stays, whatever the title says
    expect(lists).to_have_value("team")
    title.fill("Ask about the loan @bob")
    modal.locator("button[type=submit]").click()
    expect(modal).to_be_hidden()
    wait_for_field(page, "Ask about the loan", "assignee", "bob")
    task = task_by_title(page, "Ask about the loan")
    assert task["private"] is False and task["list"] == "team"
    # No list is remembered for the next one: the field starts in her Inbox again.
    assert page.evaluate("localStorage.getItem('zone-tasks-shared-list')") is None
    c_t()
    title.fill("Book the room @bob")
    expect(lists).to_have_value("")
    expect(field).to_have_class(marked)


def test_the_list_field_shows_for_a_name_where_there_is_no_list(page, wiki, monkeypatch):
    # In a wiki without a list the dialog has no List field, until the task
    # needs a shared list: New list… in it makes one.
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "token"), "bob": ("pw", "t2")})
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    wiki.write("main/garden", "# Garden\n")
    page.goto("/page/main/garden")
    page.keyboard.press("c")
    page.keyboard.press("t")
    modal = page.locator(".task-edit-modal[open]")
    lists = modal.locator("select[id^=task-edit-list]")
    title = modal.locator("[id^=task-edit-title]")
    title.fill("Ask about the loan")
    expect(lists).to_be_hidden()
    title.fill("Ask about the loan @bob")
    expect(lists).to_be_visible()
    modal.locator("button[type=submit]").click()
    expect(lists).to_be_visible()
    assert lists.evaluate("el => el.validationMessage") == "A task for someone else needs a shared list"
    assert page.request.get("/api/tasks").json() == []


def test_a_new_tasks_fields_follow_its_title(page, wiki, monkeypatch):
    # What the title's words say shows in the fields as it is typed, and what
    # they showed before once the word is gone; a field changed by hand takes
    # its word out of the title. So the dialog never says two things.
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "token"), "bob": ("pw", "t2")})
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    make_list(page, "website")
    make_list(page, "team")
    page.goto("/tasks?list=team&view=open")
    page.locator("[id^=task-add-btn]").click()
    modal = page.locator(".task-edit-modal[open]")
    title = modal.locator("[id^=task-edit-title]")
    lists = modal.locator("select[id^=task-edit-list]")
    start, due = modal.locator("input[id^=task-edit-start]"), modal.locator("input[id^=task-edit-due]")
    importance = modal.locator("select[id^=task-edit-importance]")
    chip = modal.locator("[id^=task-edit-assignee-field] .tag-chip-label")
    expect(lists).to_have_value("team")
    expect(start).to_have_value("")

    title.fill("Fix footer @bob #website tomorrow due:+3 !")
    expect(lists).to_have_value("team")                   # #website is a tag: the list is chosen in List
    expect(start).to_have_value(_day(1))
    expect(due).to_have_value(_day(3))
    expect(importance).to_have_value("high")
    expect(chip).to_have_text(["@bob"])
    expect(modal.locator("[data-date-trigger^=task-edit-start]")).to_have_text("Tomorrow")

    # A word gone: its field is what it was before.
    title.fill("Fix footer @bob tomorrow")
    expect(due).to_have_value("")
    expect(importance).to_have_value("")
    expect(start).to_have_value(_day(1))
    title.fill("Fix footer")
    expect(start).to_have_value("")
    expect(chip).to_have_count(0)

    # A field changed by hand takes its word out of the title, and keeps the hand's.
    title.fill("Fix footer @bob tomorrow !low")
    lists.select_option("website")                        # the list says no word of the title
    expect(title).to_have_value("Fix footer @bob tomorrow !low")
    importance.select_option("")
    expect(title).to_have_value("Fix footer @bob tomorrow")
    modal.locator("[data-date-trigger^=task-edit-start]").click()
    pick_date(modal.locator(".tasks-datepicker"), _day(2))
    expect(title).to_have_value("Fix footer @bob")
    expect(start).to_have_value(_day(2))
    modal.locator("[id^=task-edit-assignee-field] .tag-chip-x").click()
    expect(title).to_have_value("Fix footer")
    expect(chip).to_have_count(0)
    title.fill("Fix footer !")                            # typed on: the other fields keep the hand's
    expect(importance).to_have_value("high")
    expect(lists).to_have_value("website")
    expect(start).to_have_value(_day(2))

    modal.locator("button[type=submit]").click()
    expect(modal).to_be_hidden()
    wait_for_field(page, "Fix footer", "importance", "high")
    task = task_by_title(page, "Fix footer")
    assert (task["list"], task["start_date"], task["due_date"], task.get("assignee")) == ("website", _day(2), None, None)


def test_a_name_typed_before_the_users_are_known_still_counts(page, wiki, monkeypatch):
    # Regression: c t on a page without tasks loads the task app, and with
    # it who a task can be given to. A title typed before that answer came
    # kept its @name as text and the task in the Inbox, at random.
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "token"), "bob": ("pw", "t2")})
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    make_list(page, "team")
    wiki.write("main/garden", "# Garden\n")
    held = []
    page.route("**/api/tasks/assignable", lambda route: held.append(route))
    page.goto("/page/main/garden")
    page.keyboard.press("c")
    page.keyboard.press("t")
    modal = page.locator(".task-edit-modal[open]")
    lists = modal.locator("select[id^=task-edit-list]")
    title = modal.locator("[id^=task-edit-title]")
    title.fill("Ask about the loan @bob")
    wait_until(page, lambda: len(held) > 0, settled=False)
    expect(lists).to_have_value("")                       # bob is no one yet
    expect(modal.locator("[id^=task-edit-quick]")).to_be_hidden()
    for route in held:
        route.continue_()
    expect(modal.locator("[id^=task-edit-quick]")).to_have_text("@bob")
    expect(modal.locator("[id^=task-edit-assignee-field] .tag-chip-label")).to_have_text(["@bob"])
    lists.select_option("team")
    expect(modal.locator(".task-edit-target")).to_have_text(say.adds_to(say.MAIN_SEES, "team"))
    modal.locator("button[type=submit]").click()
    wait_for_field(page, "Ask about the loan", "assignee", "bob")


def test_a_private_and_a_shared_list_of_one_name(page, wiki, monkeypatch):
    # alice has a private list task, and bob made the main space's of that
    # name (he doesn't see hers): her own is "private/task", the main
    # space's "task". A task made in each is as private as its list.
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "token"), "bob": ("pw", "t2")})
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    make_list(page, "task", private=True, pin=True)
    page.request.post("/login", form={"username": "bob", "password": "pw"})
    make_list(page, "task")
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    assert page.request.post("/tasks/pin-list", form={"list": "task", "pin": "first"}).ok
    page.goto("/tasks?list=task&view=open&group=none")
    expect(page.locator("h1")).to_have_text("List: task")
    page.locator("#task-add-btn").click()
    modal = page.locator(".task-edit-modal[open]")
    lists = modal.locator("select[id^=task-edit-list]")
    expect(lists).to_have_value("task")
    expect(lists.locator("option")).to_have_text(["🔒 Inbox", "task", "Private / task: only you", "New list…"])
    expect(modal.locator("[id^=task-edit-list-note]")).to_be_hidden()
    expect(modal.locator(".task-edit-target")).to_have_text(say.adds_to(say.MAIN_SEES, "task"))
    modal.locator("[id^=task-edit-title]").fill("Call the bank")
    modal.locator("button[type=submit]").click()
    expect(modal).to_be_hidden()
    wait_for_field(page, "Call the bank", "private", False)   # the dialog closes before its request is through
    assert task_by_title(page, "Call the bank")["list"] == "task"
    # Her own list of that name: private.
    page.goto("/tasks?list=private/task&view=open&group=none")
    page.locator("#task-add-btn").click()
    expect(lists).to_have_value("private/task")
    expect(modal.locator("[id^=task-edit-list-note]")).to_be_hidden()
    expect(modal.locator(".task-edit-target")).to_have_text(say.adds_to(say.ONLY_YOU, "Private / task"))
    modal.locator("[id^=task-edit-title]").fill("Buy a ring")
    modal.locator("button[type=submit]").click()
    wait_for_field(page, "Buy a ring", "private", True)
    # The switcher has both, hers with a lock, each with its own tasks.
    page.goto("/tasks?list=task&view=open&group=none")
    expect(card(page, "Call the bank")).to_be_visible()
    expect(card(page, "Buy a ring")).to_have_count(0)
    expect(page.locator(".tasks-place[data-place='list:private/task'] .tasks-place-lock")).to_have_count(1)
    expect(page.locator(".tasks-place[data-place='list:task'] .tasks-place-lock")).to_have_count(0)
    page.goto("/tasks?list=private/task&view=open&group=none")
    expect(card(page, "Buy a ring")).to_be_visible()
    expect(card(page, "Call the bank")).to_have_count(0)


@pytest.mark.task_dialog
def test_a_shared_task_cant_go_into_a_private_list(page, wiki, monkeypatch):
    # bob made it in a shared list: it is shared for good, so alice's private
    # list and her Inbox are off for it. Her own private task can leave its
    # list, and the modal says what that does.
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1"), "bob": ("pw", "t2")})
    page.request.post("/login", form={"username": "bob", "password": "pw"})
    for name in ("team", "board"):
        make_list(page, name)
    page.request.post("/api/tasks", data={"title": "Bob's errand", "list": "board"})
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    make_list(page, "own", private=True)
    page.request.post("/api/tasks", data={"title": "Alice's errand", "list": "private/own"})
    page.request.post("/api/tasks", data={"title": "Alice's note"})        # her Inbox
    page.goto("/tasks?view=open&group=none")
    open_edit(page, "Bob's errand")
    lists, note = page.locator("#task-edit-list"), page.locator("#task-edit-list-note")
    expect(lists.locator("option")).to_have_text(["🔒 Inbox", "board", "team", "Private / own: only you", "New list…"])
    expect(lists.locator("option[value='private/own']")).to_have_attribute("disabled", "")
    inbox = lists.locator("option").first
    expect(inbox).to_have_attribute("disabled", "")
    expect(inbox).to_have_attribute("title", "A shared task stays shared")
    expect(lists.locator("option[value=team]")).not_to_have_attribute("disabled", "")
    page.keyboard.press("Escape")
    # (The server says the same to a client that asks anyway.)
    bobs = task_by_title(page, "Bob's errand")
    assert page.request.put(f"/api/tasks/{bobs['id']}", data={"list": ""}).status == 400
    for title in ("Alice's errand", "Alice's note"):
        open_edit(page, title)
        expect(lists.locator("option[value='private/own']")).not_to_have_attribute("disabled", "")
        expect(lists.locator("option").first).not_to_have_attribute("disabled", "")
        expect(note).to_have_text(say.PRIVATE_TASK)
        lists.select_option("team")
        expect(note).to_have_text("Who is in the main space will see and change this task. It can’t be made private again.")
        lists.select_option("private/own")
        expect(note).to_have_text(say.PRIVATE_TASK)
        page.keyboard.press("Escape")
    # Moving several: the private list and the Inbox are off while a shared task is among them.
    card(page, "Alice's errand").locator(".task-title").click()
    card(page, "Bob's errand").locator(".task-title").click(modifiers=["Control"])
    page.locator("#task-selbar [data-sel='list']").click()
    dlg = page.locator(".bulk-list-modal")
    expect(dlg.locator(".bulk-list-row[data-list='private/own']")).to_be_disabled()
    expect(dlg.locator(".bulk-list-row[data-list='private/own']")).to_contain_text("a shared task stays shared")
    inbox_row = dlg.locator(".bulk-list-row[data-list='']")
    expect(inbox_row).to_be_disabled()
    expect(inbox_row).to_have_text(re.compile(r"Inbox\s*a shared task stays shared"))
    expect(dlg.locator(".bulk-list-row[data-list=team]")).to_contain_text("shares it with the main space")
    dlg.locator(".bulk-list-row[data-list=team]").click()
    say_yes(page)
    wait_for_field(page, "Alice's errand", "private", False)
    wait_for_field(page, "Bob's errand", "list", "team")
    assert task_by_title(page, "Alice's errand")["list"] == "team"
    # What was hers alone is assigned to her, so it stays in her My tasks; bob's is whose it was.
    assert task_by_title(page, "Alice's errand")["assignee"] == "alice"
    assert "assignee" not in task_by_title(page, "Bob's errand")


def test_a_new_list_from_the_move_dialog_is_as_private_as_its_tasks(page, wiki, monkeypatch):
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1"), "bob": ("pw", "t2")})
    page.request.post("/login", form={"username": "bob", "password": "pw"})
    make_list(page, "team")
    page.request.post("/api/tasks", data={"title": "Bob's errand", "list": "team"})
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    make_list(page, "own", private=True)
    page.request.post("/api/tasks", data={"title": "Alice's errand", "list": "private/own"})
    page.goto("/tasks?view=open&group=none")
    dlg = page.locator(".bulk-list-modal")
    space, note = dlg.locator("#bulk-list-for"), dlg.locator(".bulk-list-note")

    def new_list_for(title):
        card(page, title).locator(".task-title").click(button="right")
        page.locator(".task-menu").get_by_role("menuitem", name="Move to list…").click()
        dlg.get_by_role("button", name="New list…").click()

    # A shared task stays shared: the new list can't be her own.
    new_list_for("Bob's errand")
    expect(space.locator("option[value=private]")).to_have_js_property("disabled", True)
    expect(space).to_have_value("")
    expect(note).to_be_hidden()
    page.keyboard.press("Escape")
    # A private task: the new list starts private, and choosing another
    # space says what that does.
    new_list_for("Alice's errand")
    expect(space).to_have_value("private")
    expect(note).to_be_hidden()
    space.select_option("")
    expect(note).to_have_text("Who is in the space of the list will see and change this task. It can’t be made private again.")
    space.select_option("private")
    expect(note).to_be_hidden()
    dlg.locator("#bulk-list-name").fill("secret")
    dlg.get_by_role("button", name="Create and move").click()
    wait_for_field(page, "Alice's errand", "list", "private/secret")
    assert task_by_title(page, "Alice's errand")["private"] is True
    expect(card(page, "Alice's errand").locator(".task-tag-list")).to_have_text("Private / secret")


@pytest.mark.task_dialog
def test_a_comment_can_be_edited_by_its_author(page, wiki, monkeypatch):
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1"), "bob": ("pw", "t2")})
    page.request.post("/login", form={"username": "bob", "password": "pw"})
    make_list(page, "team")                     # a task both see is in a shared list
    task = page.request.post("/api/tasks", data={"title": "Errand", "list": "team"}).json()
    page.request.post(f"/api/tasks/{task['id']}/comments", data={"text": "From Bob"})
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    page.request.post(f"/api/tasks/{task['id']}/comments", data={"text": "From Alice"})
    page.goto("/tasks?view=open&group=none")
    open_edit(page, "Errand")
    items = page.locator("#task-edit-comment-list li")
    expect(items.filter(has_text="From Alice").locator("[data-comment-action]")).to_have_count(2)
    expect(items.filter(has_text="From Bob").locator("[data-comment-action]")).to_have_count(0)   # bob's: his alone to change


def test_subtasks_show_their_count_and_ask_before_done(page, wiki):
    # Checklist items in the notes are the task's subtasks: the card says how
    # many are done, and Done with one still open asks.
    notes = "Before the trip:\n\n- [x] passport\n- [ ] tickets\n- [ ] hotel\n\n```\n- [ ] not one\n```"
    page.request.post("/api/tasks", data={"title": "Plan trip", "description": notes})
    page.request.post("/api/tasks", data={"title": "Only notes", "description": "no list here"})
    page.request.post("/api/tasks", data={"title": "All ticked", "description": "- [x] one"})
    page.goto("/tasks?view=open&group=none")
    badge = card(page, "Plan trip").locator(".task-subtasks")
    has_icon(badge, "tasks")
    expect(badge).to_have_text("1/3")
    expect(badge).to_have_attribute("title", "1 of 3 subtasks done")
    has_icon(card(page, "Only notes").locator(".task-has-notes"), "description")
    expect(card(page, "Only notes").locator(".task-subtasks")).to_have_count(0)
    expect(card(page, "All ticked").locator(".task-subtasks-done")).to_have_text("1/1")
    # On the line it is what tells: the notes are hidden. A click opens them.
    expect(card(page, "Plan trip").locator(".task-desc")).to_be_hidden()
    expect(badge).to_be_visible()
    badge.click()
    # Ticking a subtask counts at once.
    card(page, "Plan trip").locator(".task-desc .task-list-item-checkbox").nth(1).click()
    expect(badge).to_have_text("2/3")
    # Done with a subtask open: asks, and Cancel leaves the task as it was.
    dialog = page.locator("#task-subtasks-modal")
    box = card(page, "Plan trip").locator(".task-checkbox input")
    box.click()
    expect(dialog).to_be_visible()
    expect(dialog).to_contain_text("“Plan trip” has 1 open subtask.")
    dialog.get_by_role("button", name="Cancel").click()
    expect(dialog).to_be_hidden()
    expect(box).not_to_be_checked()
    expect(card(page, "Plan trip")).not_to_have_class(re.compile("task-completing"))
    # Complete anyway: it completes as ever, and stays ticked.
    box.click()
    dialog.get_by_role("button", name="Complete anyway").click()
    expect(card(page, "Plan trip")).to_have_class(re.compile("task-completing"))
    # No question without open subtasks.
    card(page, "All ticked").locator(".task-checkbox input").click()
    expect(dialog).to_be_hidden()
    expect(card(page, "All ticked")).to_have_class(re.compile("task-completing"))


def test_space_and_bulk_done_ask_about_open_subtasks(page, wiki):
    page.request.post("/api/tasks", data={"title": "Plan trip", "description": "- [ ] tickets\n- [ ] hotel"})
    page.request.post("/api/tasks", data={"title": "Water plants"})
    page.goto("/tasks?view=open&group=none")
    dialog = page.locator("#task-subtasks-modal")
    card(page, "Plan trip").locator(".task-title").click()
    page.keyboard.press("Space")
    expect(dialog).to_contain_text("“Plan trip” has 2 open subtasks.")
    page.keyboard.press("Escape")
    expect(dialog).to_be_hidden()
    expect(card(page, "Plan trip")).not_to_have_class(re.compile("task-completing"))
    # Several selected: one question for them all; Cancel keeps the selection.
    card(page, "Plan trip").locator(".task-title").click()
    page.keyboard.press("Control+a")
    page.keyboard.press("Space")
    expect(dialog).to_be_visible()
    expect(dialog).to_contain_text("1 of these 2 tasks have open subtasks.")
    dialog.get_by_role("button", name="Cancel").click()
    assert sorted(selected_titles(page)) == ["Plan trip", "Water plants"]
    assert len(page.request.get("/api/tasks").json()) == 2
    page.keyboard.press("Space")
    dialog.get_by_role("button", name="Complete anyway").click()
    expect(page.locator(".task-item.task-completing")).to_have_count(2)
    wait_until(page, lambda: page.request.get("/api/tasks").json() == [])


def test_checkboxes_in_task_notes(page, wiki):
    # "- [ ] item" lines in the notes are real checkboxes, as on a page;
    # ticking one edits the notes (recording when, shown as a date chip),
    # leaves the task itself alone, and can be undone.
    page.request.post("/api/tasks", data={"title": "Bake", "description": "Need:\n- [ ] eggs\n- [x] flour"})
    page.goto("/tasks?view=open&group=none")
    checks = open_details(page, "Bake").locator(".task-desc input[type=checkbox]")
    expect(checks).to_have_count(2)
    expect(checks.nth(0)).not_to_be_checked()
    expect(checks.nth(1)).to_be_checked()
    expect(card(page, "Bake").locator(".task-desc")).not_to_contain_text("[ ]")

    checks.nth(0).check()
    wait_until(page, lambda: re.fullmatch(r"Need:\n- \[x\] eggs <!--d:\S+ by:" + settings.TEST_USER + r"-->\n- \[x\] flour",
                                          task_by_title(page, "Bake")["description"]))
    expect(card(page, "Bake").locator(".task-desc .task-date-done")).to_have_text(date.today().isoformat())
    expect(page.locator("#task-edit-modal")).to_be_hidden()
    assert task_by_title(page, "Bake")["closed_at"] is None
    expect(card(page, "Bake").locator(".task-checkbox input")).not_to_be_checked()
    # Undo unticks it again, and the date goes.
    page.locator(".task-undo-toast button", has_text="Undo").click()
    wait_for_field(page, "Bake", "description", "Need:\n- [ ] eggs\n- [x] flour")
    expect(checks.nth(0)).not_to_be_checked()


@pytest.mark.task_dialog
def test_notes_and_comments_render_as_on_a_page(page, wiki):
    # The page renderer draws the notes: headings, tables, highlighted code,
    # _italic_ (the formatting bar's), one paragraph for lines in a row.
    # Comments too.
    tid = page.request.post("/api/tasks", data={"title": "Fence", "description":
        "## Steps\nsand\nprime\n\n| coat | days |\n|---|---|\n| 1 | 2 |\n\n```python\nx = 1\n```\n\n_soft_ wood"}).json()["id"]
    page.request.post(f"/api/tasks/{tid}/comments", data={"text": "**primed** today\n\n```js\nlet y = 2\n```"})
    page.goto("/tasks?view=open&group=none")
    desc = card(page, "Fence").locator(".task-desc")
    expect(desc.locator("h2")).to_have_text("Steps")
    expect(desc.locator("p").first).to_have_text("sand prime")
    expect(desc.locator("table td").first).to_have_text("1")
    expect(desc.locator("pre code.hljs")).to_have_count(1)
    expect(desc.locator("em")).to_have_text("soft")
    expect(card(page, "Fence").locator(".task-card-comments strong")).to_have_text("primed")
    # Highlighted where it is drawn (js/tasktexts.js highlightIn), again
    # after the list is drawn anew.
    filter_field(page).fill("fence")
    expect(card(page, "Fence").locator(".task-desc pre code.hljs .hljs-number")).to_have_text("1")
    filter_field(page).fill("")
    card(page, "Fence").dblclick()
    expect(page.locator("#task-edit-comment-list strong")).to_have_text("primed")
    expect(page.locator("#task-edit-comment-list pre code.hljs .hljs-number")).to_have_text("2")


@pytest.mark.task_dialog
def test_a_comment_keeps_its_lines(page, wiki):
    # A comment typed on several lines shows on several lines, on the card
    # (under its time, not on the time's line) and in the dialog.
    tid = page.request.post("/api/tasks", data={"title": "Fence"}).json()["id"]
    page.request.post(f"/api/tasks/{tid}/comments", data={"text": "sanded\nprimed"})
    page.goto("/tasks?view=open&group=none")
    expect(card(page, "Fence").locator("div.task-card-comment .task-comment-body br")).to_have_count(1)
    card(page, "Fence").dblclick()
    body = page.locator("#task-edit-comment-list .task-comment-body")
    expect(body.locator("br")).to_have_count(1)
    assert body.inner_text().strip() == "sanded\nprimed"


def test_a_page_draws_its_lists_without_asking_for_the_tasks(page, wiki):
    # The page brings the open tasks and their texts' HTML along: its lists
    # draw from them (each its own), with no request for either. What comes
    # after (a write, the other list's reload) asks the server.
    wiki.write("main/garden", "# Garden\n")
    tid = page.request.post("/api/tasks", data={"title": "Fence", "tags": ["yard"], "description": "see [[/main/garden]]"}).json()["id"]
    page.request.post(f"/api/tasks/{tid}/comments", data={"text": "**primed** today"})
    page.request.post("/api/tasks", data={"title": "Taxes"})
    wiki.write("main/lists", "# Lists\n\n[[tasks: tag=yard view=open group=none]]\n\n[[tasks: view=open group=none]]\n")
    asked = []
    page.on("request", lambda r: asked.append(r.url.split("?")[0].rsplit("/api/", 1)[-1])
            if r.method == "GET" and r.url.endswith("/api/tasks") or "/api/render-notes" in r.url else None)
    page.goto("/page/main/lists")
    yard, everything = page.locator("#tasks-list"), page.locator("#tasks-list-1")
    expect(yard.locator(".task-item")).to_have_count(1)
    expect(everything.locator(".task-item")).to_have_count(2)
    expect(yard.locator(".task-desc a.wikilink")).to_have_attribute("href", "/page/main/garden")
    expect(yard.locator(".task-card-comments strong")).to_have_text("primed")
    page.wait_for_load_state("networkidle")
    assert asked == []
    page.locator("#task-add-btn-1").click()
    page.locator("#task-edit-title-1").fill("Fresh #yard")
    page.locator("#task-edit-modal-1").get_by_role("button", name="Save").click()
    expect(everything.locator(".task-item")).to_have_count(3)
    expect(yard.locator(".task-item")).to_have_count(2)
    assert "tasks" in asked


PASTE = """(url) => {
    const dt = new DataTransfer();
    dt.setData('text/plain', url);
    document.activeElement.dispatchEvent(new ClipboardEvent('paste', {clipboardData: dt, bubbles: true, cancelable: true}));
}"""


def test_title_links(page, wiki):
    # Pasting a URL into the title asks for its name, as in the notes; the
    # card shows [name](url), [[wikilinks]] and bare URLs as links, menus
    # and toasts the plain words. A javascript: link stays text.
    page.request.post("/api/tasks", data={"title": "See [[/main/garden|Garden]] and https://e.x/a or [bad](javascript:alert(1))"})
    page.goto("/tasks?view=open&group=none")
    page.locator("#task-add-btn").click()
    title = page.locator("#task-edit-title")
    title.press_sequentially("Read ")
    page.evaluate(PASTE, "https://example.com/rfc")
    page.locator("#url-name-input").fill("the RFC")
    page.locator("#url-name-input").press("Enter")
    expect(title).to_have_value("Read [the RFC](https://example.com/rfc)")
    expect(title).to_be_focused()
    page.locator("#task-edit-modal").get_by_role("button", name="Save").click()
    link = card(page, "Read the RFC").locator(".task-title a")
    expect(link).to_have_text("the RFC")
    expect(link).to_have_attribute("href", "https://example.com/rfc")
    expect(link).to_have_attribute("target", "_blank")
    other = page.locator(".task-item", has_text="See Garden").locator(".task-title")
    expect(other.locator("a")).to_have_count(2)
    expect(other.locator("a.wikilink")).to_have_attribute("href", "/page/main/garden")
    expect(other).to_contain_text("[bad](javascript:alert(1))")
    card(page, "Read the RFC").click(button="right")
    expect(page.locator(".task-menu")).to_contain_text("Read the RFC")
    expect(page.locator(".task-menu")).not_to_contain_text("](")


@pytest.mark.task_dialog
def test_note_checklist_starts_flush_with_the_text(page, wiki):
    # A checklist's boxes sit in the bullet column: the first starts where
    # the notes' text does, an item's text starts where a bullet item's
    # does, and a nested one is indented. The same in the modal's preview.
    page.request.post("/api/tasks", data={"title": "Pack", "description":
        "Before:\n\n- [ ] tent\n  - [ ] pegs\n  - poles\n- stove"})
    page.goto("/tasks?view=open&group=none")
    desc = open_details(page, "Pack").locator(".task-desc")
    text_x = box_of(desc.locator("p"))["x"]
    checks = desc.locator(".task-list-item-checkbox")
    assert abs(box_of(checks.nth(0))["x"] - text_x) <= 1
    assert box_of(checks.nth(1))["x"] > text_x + 10
    # Where each item's first letter starts: tent, pegs, poles, stove.
    starts = desc.evaluate("""d => [...d.querySelectorAll('li')].map(li => {
        const t = [...li.childNodes].find(n => n.nodeType === 3 && n.textContent.trim());
        const r = document.createRange(), i = t.textContent.search(/\\S/);
        r.setStart(t, i); r.setEnd(t, i + 1);
        return r.getBoundingClientRect().x; })""")
    assert abs(starts[0] - starts[3]) <= 1        # a box item and a bullet item
    assert abs(starts[1] - starts[2]) <= 1        # nested, both kinds
    # The bullets are drawn in the boxes' column, as wide as a box.
    box = box_of(checks.nth(0))
    bullet = desc.evaluate("""d => { const li = d.querySelectorAll('li')[3], st = getComputedStyle(li, '::before');
        return { content: st.content, x: li.getBoundingClientRect().x + parseFloat(st.left), w: parseFloat(st.width) }; }""")
    assert bullet["content"] == '"•"'
    assert abs(bullet["x"] - box["x"]) <= 0.5 and abs(bullet["w"] - box["width"]) <= 0.5
    card(page, "Pack").dblclick()
    page.locator("#task-edit-preview-btn").click()
    preview = page.locator("#task-edit-preview")
    expect(preview.locator(".task-list-item-checkbox")).to_have_count(2)
    assert abs(box_of(preview.locator(".task-list-item-checkbox").first)["x"]
               - box_of(preview.locator("p"))["x"]) <= 1


def test_notes_editor_has_the_bar_and_a_preview(page, wiki):
    page.goto("/tasks?view=open&group=none")
    page.locator("#task-add-btn").click()
    modal = page.locator("#task-edit-modal")
    notes = task_notes(page)
    bar = modal.locator("#task-edit-format")
    expect(bar.locator('[data-fmt="maketask"]')).to_have_count(0)     # the editor's own
    expect(bar.locator('[data-fmt="tasklist"]')).to_have_count(0)     # notes show no embed
    notes.click()
    page.keyboard.type("make it loud")
    notes.select(8, 12)
    bar.locator('[data-fmt="bold"]').click()
    notes.expect_text("make it **loud**")
    expect(notes.locator).to_be_focused()
    # Snippets expand on Tab; otherwise Tab moves on to the next field.
    notes.select(END)
    page.keyboard.type("\n/date")
    page.keyboard.press("Tab")
    notes.expect_text(re.compile(r"make it \*\*loud\*\*\n\d{4}-\d\d-\d\d$"))
    expect(notes.locator).to_be_focused()
    page.keyboard.press("Tab")
    expect(notes.locator).not_to_be_focused()
    # Preview takes the field's place, no shorter than it: the notes as the
    # card will show them; Edit (or F2) goes back.
    preview = modal.locator("#task-edit-preview")
    expect(preview).to_be_hidden()
    field_height = box_of(notes.locator)["height"]
    modal.locator("#task-edit-preview-btn").click()
    expect(preview.locator("strong")).to_have_text("loud")
    expect(notes.locator).to_be_hidden()
    expect(bar).to_be_hidden()
    assert box_of(preview)["height"] >= field_height - 1
    # Labelled, so it is never taken for the text field.
    assert preview.evaluate("el => getComputedStyle(el, '::before').content") == '"Preview"'
    modal.locator("#task-edit-notes-edit-btn").click()
    expect(notes.locator).to_be_focused()
    page.keyboard.press("Control+End")
    page.keyboard.type("\n\n- [ ] eggs")
    page.keyboard.press("F2")
    expect(notes.locator).to_be_hidden()
    expect(preview).to_be_focused()                     # so F2 and Esc still reach the modal
    page.keyboard.press("F2")
    expect(notes.locator).to_be_focused()
    page.keyboard.press("F2")
    expect(preview.locator(".task-list-item-checkbox")).to_have_count(1)
    # Ticking a box in the preview ticks it in the text with the date, as
    # on the card, and the preview shows its chip; unticking takes it out.
    preview.locator(".task-list-item-checkbox").check()
    expect(preview.locator(".task-date-done")).to_have_text(date.today().isoformat())
    expect(preview).to_be_focused()
    preview.locator(".task-list-item-checkbox").uncheck()
    expect(preview.locator(".task-date-done")).to_have_count(0)
    preview.locator(".task-list-item-checkbox").check()
    expect(preview.locator(".task-date-done")).to_have_count(1)
    page.keyboard.press("F2")
    expect(notes.locator).to_be_visible()
    notes.expect_text(re.compile(r"- \[x\] eggs <!--d:\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d by:" + settings.TEST_USER + "-->$"))
    # The modal always opens in Edit.
    page.keyboard.press("F2")
    page.keyboard.press("Escape")
    page.locator("#task-add-btn").click()
    expect(notes.locator).to_be_visible()
    expect(preview).to_be_hidden()


@pytest.mark.task_dialog
def test_notes_preview_ticks_the_box_the_server_rendered(page, wiki):
    # A "- [ ]" in a comment shows no box: ticking the box after it ticks its line.
    notes = "  Ünterwegs:\n\n<!--\n- [ ] hidden\n-->\n\n- [ ] tent"
    page.request.post("/api/tasks", data={"title": "Pack", "description": notes})
    page.goto("/tasks?view=open&group=none")
    card(page, "Pack").dblclick()
    page.locator("#task-edit-preview-btn").click()
    preview = page.locator("#task-edit-preview")
    expect(preview.locator(".task-list-item-checkbox")).to_have_count(1)
    preview.locator(".task-list-item-checkbox").check()
    expect(preview.locator(".task-date-done")).to_have_count(1)
    value = task_notes(page).text()
    assert "- [ ] hidden" in value and re.search(r"- \[x\] tent <!--d:", value)


def test_the_preview_of_an_empty_description_says_so(page, wiki):
    page.goto("/tasks?view=open&group=none")
    page.locator("#task-add-btn").click()
    expect(page.locator("#task-edit-modal")).to_be_visible()
    page.keyboard.press("F2")
    preview = page.locator("#task-edit-preview")
    expect(preview).to_have_text("Nothing to preview")
    expect(preview).to_be_focused()


def test_page_and_tasks_checkboxes_stay_apart(page, wiki):
    # A page with its own checklist and a task list: ticking one never ticks
    # the other, though both render the same checkboxes.
    page.request.post("/api/tasks", data={"title": "Pack", "description": "- [ ] tent"})
    wiki.write("main/trip", "# Trip\n\n[[tasks: view=open group=none]]\n\n- [ ] book train\n")
    page.goto("/page/main/trip")
    tasks_box = open_details(page, "Pack").locator(".task-desc .task-list-item-checkbox")
    tasks_box.check()
    wait_until(page, lambda: task_by_title(page, "Pack")["description"].startswith("- [x] tent"))
    assert "- [ ] book train" in wiki.read("main/trip")
    page.locator("article > ul .task-list-item-checkbox").check()
    wait_until(page, lambda: "- [x] book train" in wiki.read("main/trip"))
    assert task_by_title(page, "Pack")["description"].startswith("- [x] tent")


def test_the_task_form_is_itself_outside_its_dialog(page, wiki):
    # The form keeps its looks and its boxes where no dialog is around it:
    # a box ticked in its preview isn't one of the wiki page's, and a task
    # only read offers no Save.
    page.request.post("/api/tasks", data={"title": "Pack", "description": "- [ ] tent"})
    wiki.write("main/trip", "# Trip\n\n- [ ] book train\n\n[[tasks: view=open group=none]]\n")
    page.goto("/page/main/trip")
    card(page, "Pack").dblclick()
    page.locator(".task-edit-form [data-notes-mode=preview]").first.click()
    box = page.locator(".task-notes-preview .task-list-item-checkbox")
    expect(box).to_have_count(1)
    page.evaluate("""() => {
        const dialog = document.querySelector('dialog.task-edit-modal[open]');
        document.querySelector('article').append(dialog.querySelector('form'));
        dialog.close();
    }""")
    toggles = []
    page.on("request", lambda r: toggles.append(r.url) if "toggle-checkbox" in r.url else None)
    box.check()
    expect(page.locator(".task-notes-preview .task-date-done")).to_have_count(1)
    assert not toggles and "- [ ] book train" in wiki.read("main/trip")
    save = page.locator("article > form .task-edit-actions [type=submit]")
    expect(save).to_be_visible()
    page.evaluate("document.querySelector('article > form').classList.add('task-reads')")
    expect(save).to_be_hidden()


def test_notes_continue_checkbox_list_on_enter(page, wiki):
    # As in the page editor: Enter after a checkbox item starts the next one,
    # Enter on an empty item ends the list.
    page.goto("/tasks?view=open&group=none")
    page.locator("#task-add-btn").click()
    notes = task_notes(page)
    notes.click()
    page.keyboard.type("- [x] eggs")
    page.keyboard.press("Enter")
    notes.expect_text("- [x] eggs\n- [ ] ")
    page.keyboard.type("flour")
    page.keyboard.press("Enter")
    page.keyboard.press("Enter")
    notes.expect_text("- [x] eggs\n- [ ] flour\n\n")
    expect(page.locator("#task-edit-modal")).to_be_visible()   # Enter never submits from the notes


def test_tab_names_rename_the_tabs(page, wiki):
    # A list's tab names (its set's, no labels= since tabs) change only the
    # words: tabs, the back link, tooltips. Views and links keep their names.
    list_page(page, wiki, "main/shop", "# Shop\n\n[[tasks: list=groceries keep=1]]\n")
    named = [{"name": "Catalogue", "open": "1"}, {"name": "Shopping list", "filter": "by:today"}]
    assert page.request.post("/api/tasks/settings", data={"list": "groceries", "tabs": named, "was_tabs": [{"name": "Open", "open": "1"}]}).ok
    page.request.post("/api/tasks", data={"title": "Milk", "list": "groceries", "keep": True})
    page.goto("/page/main/shop?view=open&group=none")
    expect(page.locator("#tasks-tabs [role='tab']")).to_have_text(["Catalogue", "Shopping list"])
    expect(page.locator("#tasks-tabs .active")).to_have_text("Catalogue")
    expect(card(page, "Milk").locator(".task-keep")).to_have_attribute(
        "title", "Keep: back to Catalogue when ticked off")
    open_tab(page, "closed")
    expect(page.locator("#task-closed-link")).to_have_text("← Back to Catalogue")


def test_filter_excludes_tags(page, wiki):
    # -#tag hides tasks with that tag; its suggestions work like #tag's.
    for title, tags in (("Plan trip", "tags,gernot"), ("Call vet", "tags,mary"), ("Untagged", "")):
        page.request.post("/api/tasks", data={"title": title, "tags": tags})
    page.goto("/tasks?view=open&group=none")
    field = filter_field(page)
    field.click()
    page.keyboard.type("-#ma")
    expect(page.locator(".tag-ac-item").first).to_have_text("#mary")
    page.keyboard.press("Enter")
    expect(page.locator(".tasks-filter .tag-chip-label")).to_have_text(["-#mary"])
    expect(field).to_have_value("")
    expect(card(page, "Call vet")).to_have_count(0)
    expect(card(page, "Plan trip")).to_be_visible()
    expect(card(page, "Untagged")).to_be_visible()

    page.keyboard.type("#tags")
    page.keyboard.press("Escape")
    expect(card(page, "Untagged")).to_have_count(0)   # once the debounced filter has run
    expect(card(page, "Plan trip")).to_be_visible()


def test_filter_by_a_day_plans_it(page, wiki):
    # The manual's planning link: Open, filtered by:tomorrow, read on the
    # browser's today: what Today will hold tomorrow, the overdue too. (In
    # a wiki without lists ?list=mine goes to /tasks: make one.)
    make_list(page, "chores")
    for title, fields in (("Starts tomorrow", {"start_date": tomorrow()}), ("Was due", {"due_date": "2001-01-02"}),
                          ("Far off", {"start_date": "2099-01-01"}), ("Undated", {})):
        page.request.post("/api/tasks", data={"title": title, **fields})
    page.goto("/tasks?list=mine&view=open&group=none&search=by:tomorrow")
    expect(card(page, "Starts tomorrow")).to_be_visible()
    expect(card(page, "Was due")).to_be_visible()
    expect(card(page, "Far off")).to_have_count(0)
    expect(card(page, "Undated")).to_have_count(0)


@pytest.mark.task_dialog
def test_history_in_edit_modal_and_undo_leaves_no_trace(page, wiki):
    tid = page.request.post("/api/tasks", data={"title": "Report"}).json()["id"]
    page.request.put(f"/api/tasks/{tid}", data={"due_date": tomorrow()})
    page.goto("/tasks?view=open&group=none")

    # Start today from the ⋯ menu; its undo puts the old log back.
    card(page, "Report").locator(".task-title").click(button="right")
    page.get_by_role("menuitem", name="Start today").click()
    wait_for_field(page, "Report", "start_date", date.today().isoformat())
    page.locator(".task-undo-btn").click()
    wait_for_field(page, "Report", "start_date", None)
    assert [e["event"] for e in task_by_title(page, "Report")["history"]] == ["created", "due"]

    card(page, "Report").click()
    page.keyboard.press("Enter")
    expect(page.locator("#task-edit-modal")).to_be_visible()
    history = page.locator("#task-edit-history")
    expect(history).to_be_visible()
    expect(history.locator("summary")).to_contain_text("2")
    history.locator("summary").click()
    expect(history.locator("li")).to_have_count(2)
    expect(history.locator("li").first).to_contain_text("Due — →")   # newest first
    expect(history.locator("li").last).to_contain_text("Created")


@pytest.mark.task_dialog
def test_history_of_a_task_from_before_the_log(page, wiki):
    # No history field yet: the modal still shows when it was created.
    import json
    (wiki.root / layout.tasks_file()).write_text(json.dumps([{
        "id": "old-1", "title": "Ancient", "created_at": "2025-03-04T09:15:00"}]))
    page.goto("/tasks?view=open&group=none")
    card(page, "Ancient").click()
    page.keyboard.press("Enter")
    history = page.locator("#task-edit-history")
    expect(history.locator("summary")).to_contain_text("1")
    history.locator("summary").click()
    expect(history.locator("li")).to_have_text("Mar 4, 2025 09:15 Created")


def rows_colour(page, name):
    """The colour a variable of :root gives a text."""
    return page.evaluate("""name => { const e = document.body.appendChild(document.createElement('i'));
        e.style.color = `var(${name})`; const c = getComputedStyle(e).color; e.remove(); return c; }""", name)


@pytest.mark.parametrize("scheme", ["light", "dark"])
def test_only_what_is_due_has_a_colour_in_a_row_on_every_tab(new_page, wiki, scheme):
    """The rest is the text's ink or muted, never an opacity: the list, tags,
    the lock, a start, high and low importance, Repeats, all subtasks done."""
    page = new_page(color_scheme=scheme)
    today_tabs(page)
    make_list(page, "garden")
    day = date.today().isoformat()
    late, soon = ((date.today() + timedelta(days=n)).isoformat() for n in (-1, 2))
    for title, extra in (("Late", {"due_date": late, "importance": "high"}), ("Now", {"due_date": day}), ("Soon", {"due_date": soon}),
                         ("Low", {"importance": "low", "tags": ["shed"], "recurrence": {"type": "daily"}}),
                         ("Since", {"start_date": late, "list": "garden", "description": "- [x] all"})):
        page.request.post("/api/tasks", data={"title": title, "start_date": day, **extra})
    page.goto("/tasks?view=open&group=none")
    fg, muted, due, overdue = (rows_colour(page, v) for v in ("--fg", "--muted", "--due", "--overdue"))
    assert len({fg, muted, due, overdue}) == 4
    for tab in ("open", "focus", "plan"):
        if tab != "open":
            open_tab(page, tab)
        for title, colour, name in (("Late", overdue, "Overdue"), ("Now", due, "Due")):
            when = card(page, title).locator(".task-due")
            expect(when).to_have_css("color", colour)
            expect(when).to_have_css("font-weight", "500")
            has_icon(when, "due", name)
        expect(card(page, "Soon").locator(".task-due")).to_have_css("color", muted)
        expect(card(page, "Soon").locator(".task-due")).to_have_css("font-weight", "400")
        expect(card(page, "Low").locator(".task-title")).to_have_css("color", muted)
        looks = page.locator(".task-item").evaluate_all("""rows => rows.flatMap(row => [row, ...row.querySelectorAll('*')]
            .filter(e => !e.closest('.task-due, .task-actions, input') && e.checkVisibility({ checkVisibilityCSS: true }))
            .map(e => [getComputedStyle(e).color, getComputedStyle(e).backgroundColor, getComputedStyle(e).opacity].join('; ')))""")
        assert set(looks) <= {f"{ink}; rgba(0, 0, 0, 0); 1" for ink in (fg, muted)}, tab


def test_rows_are_flat_with_a_line_between_and_a_selected_one_is_whole(page, wiki):
    # In a page too, whose list items have a margin.
    for title in ("Three", "Two", "One"):
        page.request.post("/api/tasks", data={"title": title, "due_date": date.today().isoformat()})
    wiki.write("main/tasks", "# Tasks\n\n[[tasks:]]\n")
    for url in ("/tasks?view=open&group=none", "/page/main/tasks?view=open&group=none"):
        page.goto(url)
        two = card(page, "Two")
        two.locator(".task-title").click()
        expect(two).to_have_class(re.compile(r"\btask-selected\b"))
        page.mouse.move(0, 0)
        boxes = [box_of(card(page, t)) for t in ("One", "Two", "Three")]
        for above, below in zip(boxes, boxes[1:]):
            assert abs(above["y"] + above["height"] - below["y"]) < .1
        for css, value in (("border-bottom-width", "1px"), ("border-top-width", "0px"), ("border-left-width", "0px"), ("border-radius", "0px")):
            expect(two).to_have_css(css, value)
        expect(card(page, "One")).to_have_css("box-shadow", "none")
        # Its mark is inside the row, as the list clips what sticks out.
        expect(two).to_have_css("box-shadow", f"{rows_colour(page, '--accent')} 2px 0px 0px 0px inset")
        expect(two).to_have_css("background-color", rows_colour(page, "--row-picked"))
        expect(two).to_have_css("outline-style", "none")


def rows_fit(page, title):
    """How far ⋯ ends inside its row, the height of the row, and whether the
    marks and dates that show are whole and clear of the title, the tags and ⋯."""
    return card(page, title).evaluate("""row => {
        const box = e => e.getBoundingClientRect(), R = box(row), right = row.querySelector('.task-meta-right');
        const others = [...row.querySelectorAll('.task-content, .task-tags > *, .task-signs > *, .task-assignee, .task-actions')].map(box);
        const clear = b => others.every(o => b.left >= o.right || b.right <= o.left || b.top >= o.bottom - 3 || b.bottom <= o.top + 3);      // a finger's target reaches past its text
        const marks = [...right.children].filter(e => e.checkVisibility({ checkVisibilityCSS: true })).map(box);
        return { inside: R.right - box(row.querySelector('.task-menu-btn')).right, height: R.height,
                 whole: marks.every(b => clear(b) && b.left >= R.left && b.right <= R.right && b.top >= R.top && b.bottom <= R.bottom),
                 lines: new Set(marks.map(b => Math.round((b.top + b.bottom) / 2 / 8))).size }; }""")


def test_a_rows_dates_wrap_when_it_is_short_of_room(page, new_page, wiki):
    """⋯ stays in the row, and no date is cut; a row with room keeps its line."""
    make_list(page, "house")
    january, late = f"{date.today().year + 1}-01-08", (date.today() - timedelta(days=400)).isoformat()
    private, shared = "File the tax return for this year", "Water the seedlings in the greenhouse"
    long = "Two dates and a title that goes on and on until the row has no room left for it at all"
    for title, extra in (
            (private, {"tags": ["waiting-for-reply"], "start_date": late, "due_date": january, "recurrence": {"type": "yearly"}, "description": "- [ ] a"}),
            (shared, {"list": "house", "tags": ["garden"], "start_date": _day(3), "due_date": january, "recurrence": {"type": "weekly"}, "description": "- [ ] a"}),
            (long, {"start_date": _day(3), "due_date": _day(5)})):
        assert page.request.post("/api/tasks", data={"title": title, **extra}).ok
    page.goto("/tasks?view=open&group=none")
    for width in (1440, 1024, 768, 641):
        page.set_viewport_size({"width": width, "height": 900})
        for title in (private, shared, long):
            card(page, title).hover()
            fit = rows_fit(page, title)
            assert fit["inside"] >= 7.5 and fit["whole"], (width, title, fit)
        assert fit["height"] < 40, (width, fit)      # the title is cut before the dates wrap
        if width in (1024, 641):      # the narrower list gives them a line of their own
            assert rows_fit(page, private)["lines"] == 1, width
    tablet = new_page(**{**TOUCH_PHONE, "viewport": {"width": 768, "height": 900}})
    tablet.goto("/tasks?view=open&group=none")
    for title in (private, shared, long):
        fit = rows_fit(tablet, title)
        assert fit["inside"] >= 7.5 and fit["whole"], (title, fit)


NARROW_ROWS = {      # a row's lines in a narrow list (None: as many as its tags need)
    "Paint the fence": 2,
    "Water the seedlings in the greenhouse every single morning before the sun is up": 2,
    "Late bill": 1,
    "One tag, a date and a title that goes on and on until the row has no room left": 1,
    "Nothing but a title": 1,
    "Many tags": None,
}


def narrow_rows(page):
    """The list with NARROW_ROWS in it."""
    make_list(page, "house")
    full = {"list": "house", "tags": ["garden", "outside"], "start_date": _day(3), "due_date": f"{date.today().year + 1}-01-08",
            "recurrence": {"type": "weekly"}, "description": "- [ ] a"}
    has = [full, full, {"list": "house", "tags": ["money"], "due_date": _day(3)}, {"tags": ["work"], "due_date": _day(5)}, {},
           {"tags": ["garden", "outside", "waiting-for-reply", "tools", "spring", "weekend", "neighbours", "borrowed"], "due_date": _day(5)}]
    for title, extra in zip(NARROW_ROWS, has, strict=True):
        assert page.request.post("/api/tasks", data={"title": title, **extra}).ok
    page.goto("/tasks?view=open&group=none")


def narrow_rows_fit(page, title):
    """rows_fit of a row under the mouse; hovering it changes no height, and
    its tags, marks and dates all end inside it."""
    row = card(page, title)
    page.mouse.move(0, 0)
    before = box_of(row)["height"]
    row.hover()
    fit = rows_fit(page, title)
    assert fit["height"] == before, (title, before, fit)
    out = row.evaluate("""row => { const R = row.getBoundingClientRect();
        return [...row.querySelectorAll('.task-content, .task-tags > *, .task-signs > *, .task-assignee, .task-meta-right > *')].filter(e => e.checkVisibility())
            .filter(e => { const b = e.getBoundingClientRect(); return b.right > R.right - 7 || b.left < R.left || b.bottom > R.bottom; }).map(e => e.className); }""")
    assert out == [] and fit["inside"] >= 7.5, (title, out, fit)
    return fit


def test_a_narrow_lists_row_takes_two_lines_at_most(page, wiki):
    """Beside a task's details: what doesn't fit beside the title goes on a
    second line, whole, and a row that fits keeps its one."""
    narrow_rows(page)
    for width in (1241, 1280, 1360, 1440):
        page.set_viewport_size({"width": width, "height": 900})
        still(page)
        expect(page.locator(".task-panel")).to_be_visible()
        for title, lines in NARROW_ROWS.items():
            height = narrow_rows_fit(page, title)["height"]
            if width == 1440:      # a wide list, whose tags go under a title that is cut off beside them
                one = lines == 1 and not title.startswith("One tag")
                assert not one or abs(height - 39) < .6, (title, height)
            elif lines:
                assert abs(height - (39 if lines == 1 else 65)) < .6, (width, title, height)
        assert page.evaluate("document.documentElement.scrollWidth <= innerWidth"), width


def test_a_narrow_lists_title_keeps_room_beside_its_tags(page, wiki):
    """On one line with tags and dates a title has its 10rem, or is whole;
    with less left they go under it, and it is whole there. A short title's
    row that fits stays one line."""
    narrow_rows(page)
    long = "Two tags, a date and a title that goes on until the row has no room"
    assert page.request.post("/api/tasks", data={"title": long, "list": "house", "tags": ["garden", "outside"], "due_date": _day(5)}).ok
    page.reload()
    expect(card(page, long)).to_be_visible()
    for width in (1241, 1280, 1360, 1400, 1420):
        page.set_viewport_size({"width": width, "height": 900})
        still(page)
        for title in (*NARROW_ROWS, long):
            row = card(page, title)
            shown, whole = row.locator(".task-content").evaluate("e => [e.clientWidth, e.scrollWidth]")
            assert shown >= min(whole, 159), (width, title, shown, whole)
    assert abs(box_of(card(page, "Paint the fence"))["height"] - 39) < .6


def test_a_narrow_lists_drop_line_lies_over_the_next_row(page, wiki):
    """The line between two rows is whole where the row under it has a ground."""
    page.set_viewport_size({"width": 1280, "height": 900})
    for title in ("Below", "Above"):
        assert page.request.post("/api/tasks", data={"title": title}).ok
    page.goto("/tasks?view=open&group=none")
    above, below = card(page, "Above"), card(page, "Below")
    above.evaluate("e => e.classList.add('task-drop-after')")
    page.mouse.move(0, 0)
    edge = box_of(below)
    strip = {"x": edge["x"] + 100, "y": round(edge["y"]), "width": 50, "height": 1}      # the line's lowest pixel
    line = page.screenshot(clip=strip)
    below.evaluate("e => e.classList.add('task-selected')")
    still(page)
    assert page.screenshot(clip=strip) == line
    above.evaluate("e => e.classList.remove('task-drop-after')")
    assert page.screenshot(clip=strip) != line      # there was a line


def test_a_narrow_lists_row_opens_under_its_lines(page, wiki):
    """The description as wide as the row, under tags and dates; closing it
    brings the row's height back. ⋯ stays on the title's line."""
    page.set_viewport_size({"width": 1280, "height": 900})
    narrow_rows(page)
    row = card(page, "Paint the fence")
    row.hover()
    was = box_of(row)["height"]
    assert abs(was - 65) < .6, was
    tag, content = box_of(row.locator(".task-tag").first), box_of(row.locator(".task-content"))
    assert tag["y"] >= content["y"] + content["height"], (tag, content)      # under the title
    assert box_of(row.locator(".task-skip-btn"))["width"] > 25      # the mouse's target, as in a wide list
    row.locator(".task-expand-btn").click()
    expect(row.locator(".task-desc")).to_be_visible()
    desc, meta, whole = box_of(row.locator(".task-desc")), box_of(row.locator(".task-tag").last), box_of(row)
    assert desc["y"] >= meta["y"] + meta["height"], (desc, meta)
    assert abs(desc["x"] + desc["width"] - (whole["x"] + whole["width"] - 8)) < 1, (desc, whole)
    dots, title = box_of(row.locator(".task-menu-btn")), box_of(row.locator(".task-title"))
    assert abs(dots["y"] + dots["height"] / 2 - title["y"] - title["height"] / 2) < 2, (dots, title)
    row.locator(".task-expand-btn").click()
    expect(row.locator(".task-desc")).to_be_hidden()
    assert box_of(row)["height"] == was


def test_a_narrow_lists_rows_hold_with_larger_text_and_on_touch(large_text_browser, new_page, base_url, wiki):
    ctx, page = _new_page(large_text_browser, base_url)
    narrow_rows(page)
    for width in (1280, 1700, 2520):      # with the details in the last; the first's list is as narrow as a phone's
        page.set_viewport_size({"width": width, "height": 900})
        still(page)
        assert page.locator(".task-panel").is_visible() == (width == 2520)
        for title, lines in NARROW_ROWS.items():
            height = narrow_rows_fit(page, title)["height"]
            assert not lines or width == 1280 or height <= (79 if lines == 1 else 131), (width, title, height)
    ctx.close()
    tablet = new_page(**{**TOUCH_PHONE, "viewport": {"width": 700, "height": 900}})
    tablet.goto("/tasks?view=open&group=none")
    for title, lines in NARROW_ROWS.items():
        fit = rows_fit(tablet, title)
        assert fit["inside"] >= 7.5 and fit["whole"] and fit["height"] >= 44, (title, fit)
        assert not lines or fit["height"] <= (46 if lines == 1 else 77), (title, fit)


def test_a_rows_title_marks_and_dates_stand_on_one_line(new_page, wiki):
    """On one centre, checkbox and ⋯ too, whatever the row has: on /tasks and
    in a page, whose own text is larger."""
    today, both = date.today().isoformat(), {"tags": ["shed"], "description": "Some"}
    for ctx in ({}, {"viewport": {"width": 700, "height": 900}}, TOUCH_PHONE):
        page = new_page(**ctx)
        phone = ctx is TOUCH_PHONE
        if not ctx:
            wiki.write("main/tasks", "# Tasks\n\n[[tasks:]]\n")
            for title, extra in (("Bare", {}), ("Tagged", {**both, "due_date": today})):
                page.request.post("/api/tasks", data={"title": title, **extra})
        for url in ("/tasks?view=open&group=none", "/page/main/tasks?view=open&group=none"):
            page.goto(url)
            rows = {t: card(page, t).evaluate("""row => {
                const mid = e => { const b = e.getBoundingClientRect(); return (b.top + b.bottom) / 2; };
                const base = e => { const s = e.appendChild(document.createElement('i')); s.style.cssText = 'display:inline-block;width:0;height:0';
                    const y = s.getBoundingClientRect().bottom; s.remove(); return y; };
                const all = (how, s) => [...row.querySelectorAll(s)].filter(e => e.checkVisibility()).map(how);
                return { height: row.getBoundingClientRect().height, box: mid(row.querySelector('.task-checkbox input')),
                         title: base(row.querySelector('.task-title')), text: all(base, '.task-tag, .task-due'),
                         signs: all(mid, '.task-meta .ic'), dots: mid(row.querySelector('.task-menu-btn')) }; }""") for t in ("Bare", "Tagged")}
            if not phone:
                assert abs(rows["Bare"]["height"] - rows["Tagged"]["height"]) < .1, (url, rows)
            for name, r in rows.items():
                assert abs(r["box"] - r["dots"]) < .6 and 4 < r["title"] - r["box"] < 6, (url, r)
                texts = r["text"] if phone else [r["title"], *r["text"]]      # a phone has them on a second line
                assert not texts or max(texts) - min(texts) < .6, (url, name, r)
                line = min(texts) - 5 if texts else r["box"]                # half a capital above the baseline
                assert r["signs"] and all(abs(s - line) < 1 for s in r["signs"]), (url, name, r)


def test_tags_that_wrap_start_under_the_first(new_page, wiki):
    for ctx in ({"viewport": {"width": 1440, "height": 900}}, TOUCH_PHONE):
        page = new_page(**ctx)
        if ctx is not TOUCH_PHONE:
            page.request.post("/api/tasks", data={"title": "Many " + "words " * 20, "tags": ["work", "a-rather-long-tag-name", "garden", "waiting-for-reply", "money", "another-long-tag-name", "and-one-more-that-is-long", "spring-cleaning", "neighbours"]})
        page.goto("/tasks?view=open&group=none")
        starts = page.locator(".task-item").evaluate("""row => {
            const text = e => { const r = document.createRange(); r.selectNodeContents(e); return r.getBoundingClientRect(); };
            const lines = new Map();
            for (const b of [...row.querySelectorAll('.task-tag')].map(text)) if (!lines.has(Math.round(b.top))) lines.set(Math.round(b.top), b.left);
            return [...lines.values()]; }""")
        assert len(starts) > 1 and max(starts) - min(starts) < .5, starts


def test_a_selected_row_has_a_frame_with_forced_colours(new_page, wiki):
    page = new_page(forced_colors="active")
    for title in ("Two", "One"):
        page.request.post("/api/tasks", data={"title": title})
    page.goto("/tasks?view=open&group=none")
    card(page, "One").locator(".task-title").click()
    expect(card(page, "One")).to_have_css("outline-style", "solid")
    expect(card(page, "One")).to_have_css("outline-offset", "-2px")
    expect(card(page, "Two")).to_have_css("outline-style", "none")


def test_a_rows_buttons_show_with_the_pointer_or_the_focus(page, wiki):
    page.request.post("/api/tasks", data={"title": "Notes", "description": "Some"})
    page.goto("/tasks?view=open&group=none")
    dots, chevron = card(page, "Notes").locator(".task-menu-btn"), card(page, "Notes").locator(".task-expand-btn")
    page.mouse.move(0, 0)
    for button in (dots, chevron):
        expect(button).to_have_css("opacity", "0")
    dots.focus()   # by opacity, so a key or a screen reader gets there
    expect(dots).to_be_focused()
    expect(dots).to_have_css("opacity", "1")
    dots.evaluate("e => e.blur()")
    expect(dots).to_have_css("opacity", "0")
    card(page, "Notes").hover()
    for button in (dots, chevron):
        expect(button).to_have_css("opacity", "1")


def test_a_start_its_section_says_shows_under_the_pointer(page, wiki):
    """On the Plan board by day; a carried-over task's "since" too, as Today's
    heading counts those. On a tab without sections it stands there."""
    day, late = date.today().isoformat(), (date.today() - timedelta(days=1)).isoformat()
    for title, start in (("Today's", day), ("Slipped", late)):
        page.request.post("/api/tasks", data={"title": title, "start_date": start})
    open_board(page, wiki)
    page.mouse.move(0, 0)
    start = card(page, "Today's").locator(".task-start-info")
    expect(start).to_be_hidden()
    since = card(page, "Slipped").locator(".task-start-info")
    expect(since).to_be_hidden()
    card(page, "Slipped").hover()
    expect(since).to_be_visible()
    expect(since).to_contain_text("since")
    card(page, "Today's").hover()
    expect(start).to_be_visible()
    expect(since).to_be_hidden()
    start.click()
    pick_date(page.locator(".tasks-datepicker"), _day(2))
    wait_for_field(page, "Today's", "start_date", _day(2))
    open_tab(page, "open")
    page.mouse.move(0, 0)
    expect(start).to_be_visible()


def test_plan_headings_are_quiet_and_their_caret_shows_when_needed(page, wiki):
    day = date.today().isoformat()
    page.request.post("/api/tasks", data={"title": "One", "start_date": day, "due_date": day})
    open_board(page, wiki)
    page.mouse.move(0, 0)
    head, empty = page.locator(f".board-day-divider[data-drop-day='{day}']"), page.locator(".board-day--empty").first
    for css, value in (("text-transform", "none"), ("font-size", "14px"), ("border-bottom-style", "solid"), ("border-top-width", "0px")):
        expect(head).to_have_css(css, value)
        expect(empty).to_have_css(css, value)
    expect(head.locator(".board-day-due")).to_have_css("color", rows_colour(page, "--due"))
    expect(empty).to_have_css("color", rows_colour(page, "--muted"))
    # Under a dragged task an empty day's name takes the accent, as a full one's.
    empty.evaluate("e => e.classList.add('board-drop-over')")
    expect(empty).to_have_css("color", rows_colour(page, "--btn-primary"))
    empty.evaluate("e => e.classList.remove('board-drop-over')")
    caret = lambda: head.locator(".board-day-fold").evaluate("e => getComputedStyle(e, '::after').opacity")
    assert caret() == "0"
    head.hover()
    assert caret() == "1"
    head.locator(".board-day-fold").click()
    page.mouse.move(0, 0)
    expect(head).to_have_class(re.compile(r"\bboard-day--folded\b"))
    assert caret() == "1"


def test_a_private_tasks_lock_stands_on_a_phones_title_line(new_page, wiki):
    phone = new_page(**TOUCH_PHONE)
    title = "A private task with a title so long that the line has to cut it off"
    phone.request.post("/api/tasks", data={"title": title})
    phone.goto("/tasks?view=open&group=none")
    row = card(phone, title)
    lock, text, dots = (box_of(row.locator(s)) for s in (".task-private", ".task-content", ".task-menu-btn"))
    assert text["y"] < lock["y"] and lock["y"] + lock["height"] < text["y"] + text["height"]
    assert lock["x"] + lock["width"] <= dots["x"]
    assert row.locator(".task-content").evaluate("e => parseFloat(getComputedStyle(e).paddingRight)") >= lock["width"]
    assert 44 <= box_of(row)["height"] < 52 and dots["width"] == dots["height"] == 40


@pytest.mark.task_dialog
def test_history_of_a_repeating_task_continues(page, wiki):
    today = date.today().isoformat()
    tid = page.request.post("/api/tasks", data={"title": "Water plants", "rec_type": "daily",
                                               "start_date": today}).json()["id"]
    page.request.put(f"/api/tasks/{tid}", data={"completed": True})
    page.goto("/tasks?view=open&group=none")
    card(page, "Water plants").click()
    page.keyboard.press("Enter")
    history = page.locator("#task-edit-history")
    history.locator("summary").click()
    expect(history.locator("li")).to_have_count(4)             # and the link to the occurrence before
    expect(history.locator("li").nth(0)).to_contain_text("Repeats: next")   # newest first
    expect(history.locator("li").nth(1)).to_contain_text("Done")
    expect(history.locator("li").nth(2)).to_contain_text("Created")


def test_board_drop_past_deadline_moves_deadline_too(page, wiki):
    """Regression: dropping an overdue task on a day set its start date but
    left the card in Overdue (a section the deadline decided, since gone),
    and the task started after it was due. Now it asks to move the deadline
    along; Cancel changes nothing."""
    page.set_viewport_size({"width": 1280, "height": 1400})
    yesterday = (date.today() - timedelta(days=1)).isoformat()
    today = date.today().isoformat()
    soon = (date.today() + timedelta(days=5)).isoformat()
    page.request.post("/api/tasks", data={"title": "Late task", "due_date": yesterday})
    page.request.post("/api/tasks", data={"title": "Due today", "due_date": today})
    page.request.post("/api/tasks", data={"title": "Due soon", "due_date": soon})
    page.goto("/tasks?view=open&group=day")
    tomorrow_div = page.locator(f".board-day-divider[data-drop-day='{tomorrow()}']")
    dialog = page.locator("#task-deadline-modal")

    # Before the deadline: no question, just planned.
    card(page, "Due soon").drag_to(tomorrow_div)
    wait_for_field(page, "Due soon", "start_date", tomorrow())
    expect(dialog).not_to_be_visible()

    # Cancel: nothing is written.
    writes = []
    page.on("request", lambda r: writes.append(r.url) if r.method != "GET" else None)
    card(page, "Due today").drag_to(tomorrow_div)
    expect(dialog).to_be_visible()
    expect(dialog).to_contain_text("“Due today” is due today. Starting it tomorrow")
    page.locator("#task-deadline-cancel").click()
    expect(dialog).not_to_be_visible()
    page.wait_for_timeout(300)
    assert writes == []

    # Move deadline: both dates move, the card goes to Tomorrow.
    card(page, "Late task").drag_to(tomorrow_div)
    expect(dialog).to_contain_text("is due yesterday")
    page.locator("#task-deadline-confirm").click()
    wait_for_field(page, "Late task", "due_date", tomorrow())
    assert task_by_title(page, "Late task")["start_date"] == tomorrow()
    expect(page.locator(".task-undo-toast")).to_contain_text("Starts and due Tomorrow")
    day = card(page, "Late task").evaluate(
        "el => { let li = el; while (li && !li.classList.contains('board-day-divider'))"
        " li = li.previousElementSibling; return li && li.dataset.dropDay; }")
    assert day == tomorrow()

    # Undo restores both dates.
    page.locator(".task-undo-btn").click()
    wait_for_field(page, "Late task", "due_date", yesterday)
    assert task_by_title(page, "Late task")["start_date"] is None

    # Dropped on Today it is caught up on: no question, the deadline stays.
    card(page, "Late task").drag_to(page.locator(f".board-day-divider[data-drop-day='{today}']"))
    wait_for_field(page, "Late task", "start_date", today)
    expect(dialog).to_be_hidden()
    assert task_by_title(page, "Late task")["due_date"] == yesterday


def test_unplanned_overdue_count_lists_them_even_folded(page, wiki):
    page.request.post("/api/tasks", data={"title": "Late", "due_date": "2020-01-01"})
    page.request.post("/api/tasks", data={"title": "Loose"})
    open_board(page, wiki)
    fold(page, "unplanned")
    count = page.locator(".board-day-divider[data-drop-bucket='unplanned'] .board-day-overdue")
    expect(count).to_have_text("1 overdue")
    count.click()
    menu = page.locator(".task-menu")
    expect(menu.locator(".task-menu-title")).to_have_text("Overdue")
    menu.get_by_role("menuitem", name="Late").click()
    expect(card(page, "Late")).to_have_class(re.compile(r"\btask-selected\b"))   # unfolded


def test_completed_shows_earlier_years(page, wiki):
    """Earlier years' closed tasks (the months' archives) are one click
    away in Closed, and a search link to one opens its year."""
    year = date.today().year
    (wiki.root / layout.closed_file(month=f"{year-1}-05")).write_text(
        '[{"id": "old", "title": "Old done", "closed_at": "%d-05-01T10:00:00"}]' % (year - 1),
        encoding="utf-8")
    tid = page.request.post("/api/tasks", data={"title": "New done"}).json()["id"]
    page.request.put(f"/api/tasks/{tid}", data={"completed": True})

    page.goto("/tasks?view=today")
    page.locator("#task-closed-link").click()
    years = page.locator(".closed-years button")
    expect(years).to_have_text([str(year), str(year - 1)])
    expect(years.first).to_have_attribute("aria-pressed", "true")
    expect(card(page, "New done")).to_be_visible()
    expect(card(page, "Old done")).to_have_count(0)

    years.nth(1).click()
    expect(card(page, "Old done")).to_be_visible()
    expect(card(page, "New done")).to_have_count(0)

    # Back to a tab and to Completed again: this year.
    page.locator("#task-closed-link").click()
    page.locator("#task-closed-link").click()
    expect(card(page, "New done")).to_be_visible()
    expect(card(page, "Old done")).to_have_count(0)

    # The search result's link opens the task in its year.
    href = next(r["href"] for r in page.request.get("/api/search?q=old+done").json()
                if r.get("task_id") == "old")
    page.goto(href)
    expect(page.locator(".task-item[data-id='old']")).to_have_class(re.compile(r"\btask-selected\b"))
    expect(page.get_by_text("That task is no longer in your tasks.")).to_have_count(0)


# ── Locale ───────────────────────────────────────────────────────────────────

GERMAN_MONTHS = ["Januar", "Februar", "März", "April", "Mai", "Juni", "Juli",
                 "August", "September", "Oktober", "November", "Dezember"]


def test_locale_formats_dates_and_the_calendar(page, wiki, monkeypatch):
    # locale: dates in German, a calendar with German heads from Monday,
    # and the task chips the server writes in English rewritten in the page.
    today_tabs(page)   # All tasks with a Today, opening on it
    monkeypatch.setattr(settings, "LOCALE", "de-DE")
    long_ago = date(date.today().year - 1, 3, 4)
    t = page.request.post("/api/tasks", data={"title": "Started last year", "start_date": long_ago.isoformat(),
                                              "due_date": (date.today() + timedelta(days=400)).isoformat()}).json()
    wiki.write("main/tasks", "# Tasks\n\n[[tasks:]]\n")
    page.goto("/page/main/tasks?view=open&group=none")
    open_tab(page, "focus")
    expect(card(page, "Started last year").locator(".task-start-info")).to_have_text(
        f"since 4. März {long_ago.year}")

    modal = open_edit(page, "Started last year")
    modal.locator("[data-date-trigger='task-edit-due']").click()
    picker = page.locator(".tasks-datepicker")
    expect(picker.locator(".dp-weekdays span")).to_have_text(["Mo", "Di", "Mi", "Do", "Fr", "Sa", "So"])
    expect(picker.locator(".dp-title")).to_have_text(re.compile(rf"^({'|'.join(GERMAN_MONTHS)}) \d{{4}}$"))
    page.keyboard.press("Escape")

    wiki.write("main/notes", f"# Notes\n\n[[task:{t['id'][:8]}]]\n")
    page.goto("/page/main/notes")
    expect(page.locator(".task-ref-due time")).to_have_text(re.compile(r"^\d+\. \S+ \d{4}$"))


def test_iso_date_format(page, wiki, monkeypatch):
    # date-format = iso: YYYY-MM-DD on cards, the board and in chips; the
    # locale still names the weekdays and starts the week.
    today_tabs(page)   # All tasks with a Today, opening on it
    monkeypatch.setattr(settings, "LOCALE", "en-US")
    monkeypatch.setattr(settings, "DATE_FORMAT", "iso")
    start = date.today() - timedelta(days=5)
    t = page.request.post("/api/tasks", data={"title": "Started", "start_date": start.isoformat(),
                                              "due_date": (date.today() + timedelta(days=40)).isoformat()}).json()
    wiki.write("main/tasks", "# Tasks\n\n[[tasks:]]\n")
    page.goto("/page/main/tasks?view=open&group=none")
    open_tab(page, "focus")
    expect(card(page, "Started").locator(".task-start-info")).to_have_text(f"since {start.isoformat()}")
    in3 = date.today() + timedelta(days=3)
    open_tab(page, "plan")
    expect(page.locator(".board-day-label", has_text=in3.isoformat())).to_have_count(1)

    modal = open_edit(page, "Started")
    modal.locator("[data-date-trigger='task-edit-due']").click()
    expect(page.locator(".tasks-datepicker .dp-weekdays span").first).to_have_text("Su")
    page.keyboard.press("Escape")

    wiki.write("main/notes", f"# Notes\n\n[[task:{t['id'][:8]}]]\n")
    page.goto("/page/main/notes")
    expect(page.locator(".task-ref-due time")).to_have_text(
        (date.today() + timedelta(days=40)).isoformat())


# ── Start after the deadline ─────────────────────────────────────────────────

def _day(offset: int) -> str:
    return (date.today() + timedelta(days=offset)).isoformat()


def _pick(page, d: str):
    """Click date `d` in the open date picker (conftest.pick_date)."""
    pick_date(page.locator(".tasks-datepicker"), d)


@pytest.mark.task_dialog
def test_modal_warns_when_start_is_after_due_and_offers_a_fix(page, wiki):
    page.request.post("/api/tasks", data={"title": "Report", "due_date": _day(2)})
    page.goto("/tasks?view=open&group=none")
    modal = open_edit(page, "Report")
    warn = modal.locator("#task-edit-date-warn")
    expect(warn).to_be_hidden()

    # Start after due: the hint offers to move the deadline (the other date).
    modal.locator("[data-date-trigger='task-edit-start']").click()
    _pick(page, _day(5))
    expect(warn).to_be_visible()
    expect(warn).to_contain_text("Starts after its deadline")
    warn.get_by_role("button", name=re.compile("^Move deadline to")).click()
    expect(modal.locator("#task-edit-due")).to_have_value(_day(5))
    expect(warn).to_be_hidden()

    # Due moved before start: the fix moves the start instead.
    modal.locator("[data-date-trigger='task-edit-due']").click()
    _pick(page, _day(3))
    expect(warn.get_by_role("button", name=re.compile("^Move start to"))).to_be_visible()
    warn.get_by_role("button", name=re.compile("^Move start to")).click()
    expect(modal.locator("#task-edit-start")).to_have_value(_day(3))

    # Only a hint: a late task may start after its deadline on purpose.
    modal.locator("[data-date-trigger='task-edit-start']").click()
    _pick(page, _day(6))
    expect(warn).to_be_visible()
    modal.get_by_role("button", name="Save").click()
    wait_for_field(page, "Report", "start_date", _day(6))
    assert task_by_title(page, "Report")["due_date"] == _day(3)


def test_quick_start_after_the_deadline_asks(page, wiki):
    page.request.post("/api/tasks", data={"title": "Due today", "due_date": _day(0)})
    page.request.post("/api/tasks", data={"title": "Late task", "due_date": _day(-1)})
    page.goto("/tasks?view=open&group=none")
    dialog = page.locator("#task-deadline-modal")

    # ⋯ Start tomorrow on a task due today: asks; Cancel changes nothing.
    card(page, "Due today").locator(".task-title").click(button="right")
    page.get_by_role("menuitem", name="Start tomorrow").click()
    expect(dialog).to_be_visible()
    page.locator("#task-deadline-cancel").click()
    page.wait_for_timeout(300)
    assert task_by_title(page, "Due today")["start_date"] is None

    # A number key (5: four days ahead) on the selected card asks too.
    card(page, "Due today").locator(".task-title").click()
    page.keyboard.press("5")
    expect(dialog).to_be_visible()
    page.locator("#task-deadline-cancel").click()
    expect(dialog).to_be_hidden()

    # F (start tomorrow): Move deadline moves both.
    page.keyboard.press("F")
    expect(dialog).to_be_visible()
    page.locator("#task-deadline-confirm").click()
    wait_for_field(page, "Due today", "due_date", _day(1))
    assert task_by_title(page, "Due today")["start_date"] == _day(1)

    # An overdue task started today: catching up, no question.
    card(page, "Late task").locator(".task-title").click(button="right")
    page.get_by_role("menuitem", name="Start today").click()
    wait_for_field(page, "Late task", "start_date", _day(0))
    expect(dialog).to_be_hidden()
    assert task_by_title(page, "Late task")["due_date"] == _day(-1)


@pytest.mark.task_dialog
def test_comment_paste_of_a_url_asks_for_its_name(page, wiki):
    page.request.post("/api/tasks", data={"title": "Link in comment"})
    page.goto("/tasks?view=open&group=none")
    modal = open_edit(page, "Link in comment")
    field = task_comment(modal)
    modal.get_by_role("button", name="Write a comment…").click()
    field.type("See ")
    page.evaluate(PASTE, "https://example.com/rfc")
    page.locator("#url-name-input").fill("the RFC")
    page.locator("#url-name-input").press("Enter")
    field.expect_text("See [the RFC](https://example.com/rfc)")
    expect(field.locator).to_be_focused()
    field.press("Control+Enter")               # saves it
    expect(modal.locator(".task-comment-list li .task-comment-text a")).to_have_text(["the RFC"])


@pytest.mark.task_dialog
def test_comments_in_edit_modal(page, wiki):
    page.request.post("/api/tasks", data={"title": "Plan on-call"})
    page.goto("/tasks?view=open&group=none")
    modal = open_edit(page, "Plan on-call")
    field = task_comment(modal)
    add = modal.get_by_role("button", name="Write a comment…")
    # The field shows only once it is asked for.
    expect(field.locator).to_be_hidden()
    add.click()
    expect(field.locator).to_be_focused()
    expect(add).to_be_hidden()
    field.set_text("asked Alex")
    field.press("Control+Enter")               # saves the comment, doesn't submit the form
    expect(modal).to_be_visible()
    items = modal.locator(".task-comment-list li")
    expect(items.locator(".task-comment-text")).to_have_text(["asked Alex"])
    expect(field.locator).to_be_hidden()               # put away again
    expect(add).to_be_focused()
    add.click()
    field.expect_text("")
    field.set_text("6 people")
    modal.get_by_role("button", name="Add", exact=True).click()
    expect(items.locator(".task-comment-text")).to_have_text(["6 people", "asked Alex"])   # newest first
    # Esc (or its Cancel) puts the field away with what it held, not the modal.
    add.click()
    field.set_text("never mind")
    field.press("Escape")
    expect(field.locator).to_be_hidden()
    expect(modal).to_be_visible()
    add.click()
    field.expect_text("")
    modal.locator("#task-edit-comment-cancel").click()
    expect(field.locator).to_be_hidden()
    expect(items).to_have_count(2)
    # Saved at once: Cancel keeps them, and the card shows the count.
    modal.locator(".task-edit-actions").get_by_role("button", name="Cancel").click()
    wait_for_field(page, "Plan on-call", "comments",
                   task_by_title(page, "Plan on-call")["comments"])
    assert [c["text"] for c in task_by_title(page, "Plan on-call")["comments"]] == ["asked Alex", "6 people"]
    badge = card(page, "Plan on-call").locator(".task-comments-btn")
    has_icon(badge, "comments")
    expect(badge).to_have_text("2")
    assert badge.get_attribute("title").endswith(": 6 people")
    # The badge opens them under the card's line, newest first; the modal
    # stays closed.
    badge.click()
    expect(card(page, "Plan on-call").locator(".task-card-comment")).to_have_text(
        [re.compile("6 people"), re.compile("asked Alex")])
    expect(modal).to_be_hidden()
    modal = open_edit(page, "Plan on-call")
    # Edit in place: the field takes the comment's place, with its text.
    # Esc cancels without closing the modal, Ctrl+Enter (or Save) saves.
    items.first.hover()
    items.first.get_by_role("button", name="Edit comment").click()
    edit = task_comment(items.first)
    edit.expect_text("6 people")
    expect(edit.locator).to_be_focused()
    expect(items.first.locator(".task-comment-text")).to_be_hidden()
    edit.set_text("nope")
    edit.press("Escape")
    expect(modal).to_be_visible()
    expect(items.first.locator(".task-comment-text")).to_have_text("6 people")
    items.first.hover()
    items.first.get_by_role("button", name="Edit comment").click()
    edit.set_text("6 people, maybe 7")
    edit.press("Control+Enter")
    expect(items.first.locator(".task-comment-text")).to_have_text("6 people, maybe 7")
    items.last.hover()
    items.last.get_by_role("button", name="Edit comment").click()
    task_comment(items.last).set_text("asked Alex twice")
    expect(modal.locator("#task-edit-comment-add")).to_have_text("Save")
    modal.locator("#task-edit-comment-add").click()
    expect(items.last.locator(".task-comment-text")).to_have_text("asked Alex twice")
    items.last.hover()
    items.last.get_by_role("button", name="Edit comment").click()
    task_comment(items.last).set_text("asked Alex")
    task_comment(items.last).press("Control+Enter")
    expect(items.last.locator(".task-comment-text")).to_have_text("asked Alex")
    # Delete, then undo.
    items.first.hover()
    items.first.get_by_role("button", name="Delete comment").click()
    expect(items.locator(".task-comment-text")).to_have_text(["asked Alex"])
    expect(page.locator(".task-undo-toast")).to_contain_text("Comment deleted")
    page.locator(".task-undo-btn").click()
    expect(items.locator(".task-comment-text")).to_have_text(["6 people, maybe 7", "asked Alex"])
    # The toast sits in the modal (else the dialog covers it) and stays,
    # clickable, once the modal is closed.
    items.first.hover()
    items.first.get_by_role("button", name="Delete comment").click()
    modal.locator(".task-edit-actions").get_by_role("button", name="Cancel").click()
    expect(modal).to_be_hidden()
    page.locator(".task-undo-btn").click()
    expect(card(page, "Plan on-call").locator(".task-comments-btn")).to_have_text("2")
    assert len(task_by_title(page, "Plan on-call")["comments"]) == 2


@pytest.mark.task_dialog
def test_comment_of_several_lines(page, wiki):
    # A comment is markdown, as the notes are: paragraphs, lists, code.
    page.request.post("/api/tasks", data={"title": "Paint the fence"})
    page.goto("/tasks?view=open&group=none")
    modal = open_edit(page, "Paint the fence")
    modal.get_by_role("button", name="Write a comment…").click()
    field = task_comment(modal)
    field.type("Bought:")
    field.press("Enter")                       # a new line, not a save
    field.press("Enter")
    field.type("- **two** brushes")
    field.press("Enter")                       # the list goes on, as in the editor
    field.type("primer")
    field.expect_text("Bought:\n\n- **two** brushes\n- primer")
    expect(modal.locator(".task-comment-list li")).to_have_count(0)
    field.press("Control+Enter")
    body = modal.locator(".task-comment-list li .task-comment-text")
    expect(body.locator("p")).to_have_text("Bought:")
    expect(body.locator("li")).to_have_text(["two brushes", "primer"])
    expect(body.locator("strong")).to_have_text("two")
    assert task_by_title(page, "Paint the fence")["comments"][0]["text"] == "Bought:\n\n- **two** brushes\n- primer"
    # The card: its time on a line, the text under it; a one-line comment
    # stays on the line of its time.
    modal.get_by_role("button", name="Write a comment…").click()
    field.set_text("done")
    modal.get_by_role("button", name="Add", exact=True).click()
    expect(modal.locator(".task-comment-list > li")).to_have_count(2)
    # A line between two comments, none above the first.
    listed = modal.locator(".task-comment-list > li")
    expect(listed.first).to_have_css("border-top-width", "0px")
    expect(listed.last).to_have_css("border-top-width", "1px")
    expect(listed.last).to_have_css("border-top-style", "solid")
    modal.locator(".task-edit-actions").get_by_role("button", name="Cancel").click()
    shown = open_details(page, "Paint the fence").locator(".task-card-comment")
    expect(shown).to_have_count(2)
    # On the card: a bar down each comment's left, a gap between two.
    for one in (shown.first, shown.last):
        expect(one).to_have_css("border-left-width", "3px")
        expect(one).to_have_css("border-top-width", "0px")
    first, last = box_of(shown.first), box_of(shown.last)
    assert last["y"] - (first["y"] + first["height"]) >= 5
    expect(shown.first).to_have_js_property("tagName", "P")
    expect(shown.last.locator(".task-comment-body li")).to_have_text(["two brushes", "primer"])
    when, text = shown.last.locator(".task-comment-when"), shown.last.locator(".task-comment-body")
    assert box_of(text)["y"] >= box_of(when)["y"] + box_of(when)["height"] - 1


@pytest.mark.task_dialog
def test_comment_in_its_field_is_saved_with_the_task(page, wiki):
    # Save with a comment still in its field: the comment is not lost.
    page.request.post("/api/tasks", data={"title": "Call Bob"})
    page.goto("/tasks?view=open&group=none")
    modal = open_edit(page, "Call Bob")
    modal.get_by_role("button", name="Write a comment…").click()
    task_comment(modal).set_text("left a voicemail")
    modal.locator("#task-edit-title").fill("Call Bob again")
    modal.locator(".task-edit-actions").get_by_role("button", name="Save").click()
    expect(modal).to_be_hidden()
    wait_for_field(page, "Call Bob again", "title", "Call Bob again")  # the dialog hides before its save is through
    wait_until(page, lambda: [c["text"] for c in task_by_title(page, "Call Bob again")["comments"]] == ["left a voicemail"])


@pytest.mark.task_dialog
def test_a_refused_comment_keeps_the_dialog_open(page, wiki):
    # Save saves the comment in its field first; refused, nothing is lost.
    page.request.post("/api/tasks", data={"title": "Call Bob"})
    page.goto("/tasks?view=open&group=none")
    modal = open_edit(page, "Call Bob")
    title, field = modal.locator("#task-edit-title"), task_comment(modal)
    title.press("Alt+c")
    field.set_text("left a voicemail")
    title.fill("Call Bob again")
    title.press("Alt+c")                       # already open: goes to it, with its text
    expect(field.locator).to_be_focused()
    field.expect_text("left a voicemail")
    page.route("**/api/tasks/*/comments", lambda route: route.fulfill(status=500, json={"error": "No room left"}))
    save = modal.locator(".task-edit-actions").get_by_role("button", name="Save")
    save.click()
    expect(page.get_by_text("No room left")).to_be_visible()
    expect(field.locator).to_be_focused()
    field.expect_text("left a voicemail")
    expect(modal).to_be_visible()
    assert task_by_title(page, "Call Bob")["comments"] == []
    page.unroute("**/api/tasks/*/comments")
    save.click()
    expect(modal).to_be_hidden()
    wait_for_field(page, "Call Bob again", "title", "Call Bob again")
    assert [c["text"] for c in task_by_title(page, "Call Bob again")["comments"]] == ["left a voicemail"]


@pytest.mark.task_dialog
def test_a_comment_changed_while_it_is_edited_is_not_written_over(page, wiki):
    """Edited in the dialog, and by its author elsewhere meanwhile: refused,
    what was typed stays in the field. An edit whose answer was lost is no
    one else's: the next one goes on from it."""
    task = page.request.post("/api/tasks", data={"title": "Call Bob"}).json()
    url = f"/api/tasks/{task['id']}/comments"
    cid = page.request.post(url, data={"text": "Called"}).json()["comments"][0]["id"]
    page.goto("/tasks?view=open&group=none")
    modal = open_edit(page, "Call Bob")
    texts = lambda: [c["text"] for c in task_by_title(page, "Call Bob")["comments"]]  # noqa: E731
    edit, field = modal.get_by_role("button", name="Edit comment"), task_comment(modal)
    modal.locator(".task-comment-list li").hover()
    edit.click()
    page.route(f"**{url}/*", lambda route: (route.fetch(), route.abort()))
    field.set_text("Called, mine")
    field.press("Control+Enter")
    expect(page.get_by_text("Comment not saved: no answer from Zonewiki")).to_be_visible()
    page.unroute(f"**{url}/*")
    field.set_text("Called, mine too")
    field.press("Control+Enter")
    expect(modal.locator(".task-comment-text")).to_have_text("Called, mine too")
    assert texts() == ["Called, mine too"]
    modal.locator(".task-comment-list li").hover()
    edit.click()
    field.set_text("Mine again")
    page.request.put(f"{url}/{cid}", data={"text": "From the phone"})
    field.press("Control+Enter")
    expect(page.get_by_text("Someone changed this comment while you were editing it.")).to_be_visible()
    field.expect_text("Mine again")
    assert texts() == ["From the phone"]


@pytest.mark.parametrize("answer", ["none", "a page"])
@pytest.mark.parametrize("by", ["Save", "Add"])
@pytest.mark.task_dialog
def test_a_comment_with_no_answer_comes_back_to_its_field(page, wiki, by, answer):
    """The comment's request gets no answer (the network gone), or a page
    that isn't the task (a proxy's): a notice says so, the field is
    enabled again with the text, the dialog stays open; once there is an
    answer again, the same button saves it."""
    page.request.post("/api/tasks", data={"title": "Call Bob"})
    page.goto("/tasks?view=open&group=none")
    page.route("**/api/tasks/*/comments", lambda route: route.abort() if answer == "none" else
               route.fulfill(status=200, content_type="text/html", body="<p>Sign in to the hotel's wifi</p>"))
    modal = open_edit(page, "Call Bob")
    title, field = modal.locator("#task-edit-title"), task_comment(modal)
    title.fill("Call Bob again")
    title.press("Alt+c")
    field.set_text("Called")
    button = modal.locator(".task-edit-actions" if by == "Save" else "#task-edit-comments").get_by_role("button", name=by)
    button.click()
    expect(page.get_by_text("Comment not saved: no answer from Zonewiki")).to_be_visible()
    expect(field.locator).to_be_enabled()
    expect(field.locator).to_be_focused()
    field.expect_text("Called")
    expect(modal).to_be_visible()
    assert task_by_title(page, "Call Bob")["comments"] == []

    page.unroute("**/api/tasks/*/comments")
    button.click()
    if by == "Save":
        expect(modal).to_be_hidden()
        wait_for_field(page, "Call Bob again", "title", "Call Bob again")
    else:
        expect(field.locator).to_be_hidden()
    assert [c["text"] for c in task_by_title(page, "Call Bob again" if by == "Save" else "Call Bob")["comments"]] == ["Called"]


@pytest.mark.task_dialog
def test_a_comment_delete_with_no_answer_says_not_deleted(page, wiki):
    """× gets no answer: the notice says the comment wasn't deleted (not
    "saved"), and the comment stays in the list; once there is an answer,
    × deletes it."""
    task = page.request.post("/api/tasks", data={"title": "Call Bob"}).json()
    page.request.post(f"/api/tasks/{task['id']}/comments", data={"text": "left a voicemail"})
    page.goto("/tasks?view=open&group=none")
    page.route("**/api/tasks/*/comments/*", lambda route: route.abort())
    modal = open_edit(page, "Call Bob")
    items = modal.locator(".task-comment-list li")
    items.first.hover()
    items.first.get_by_role("button", name="Delete comment").click()
    expect(page.get_by_text("Comment not deleted: no answer from Zonewiki")).to_be_visible()
    expect(items.locator(".task-comment-text")).to_have_text(["left a voicemail"])
    assert [c["text"] for c in task_by_title(page, "Call Bob")["comments"]] == ["left a voicemail"]

    page.unroute("**/api/tasks/*/comments/*")
    items.first.hover()
    items.first.get_by_role("button", name="Delete comment").click()
    expect(items).to_have_count(0)
    expect(page.locator(".task-undo-toast").filter(has_text="Comment deleted")).to_be_visible()
    assert task_by_title(page, "Call Bob")["comments"] == []


@pytest.mark.parametrize("what", ["Add", "Delete"])
@pytest.mark.task_dialog
def test_a_comment_while_signed_out_says_so_and_stays(page, wiki, what):
    """The session gone, a comment's write is refused:
    the notice says to sign in, the text stays in its enabled field (a
    deleted comment in the list); signed in again, the same click saves."""
    task = page.request.post("/api/tasks", data={"title": "Call Bob"}).json()
    page.request.post(f"/api/tasks/{task['id']}/comments", data={"text": "left a voicemail"})
    page.goto("/tasks?view=open&group=none")
    modal = open_edit(page, "Call Bob")
    field, items = task_comment(modal), modal.locator(".task-comment-list li")
    if what == "Add":
        modal.locator("#task-edit-title").press("Alt+c")
        field.set_text("Called")
    signed_in = page.context.cookies()
    page.context.clear_cookies()

    def click():
        if what == "Add":
            modal.locator("#task-edit-comments").get_by_role("button", name="Add").click()
        else:
            items.first.hover()
            items.first.get_by_role("button", name="Delete comment").click()
    click()
    expect(page.get_by_text("Not saved: you’re no longer signed in as")).to_be_visible()
    expect(items.locator(".task-comment-text")).to_have_text(["left a voicemail"])
    if what == "Add":
        expect(field.locator).to_be_enabled()
        expect(field.locator).to_be_focused()
        field.expect_text("Called")

    page.context.add_cookies(signed_in)
    click()
    expect(items.locator(".task-comment-text")).to_have_text(["Called", "left a voicemail"] if what == "Add" else [])
    assert [c["text"] for c in task_by_title(page, "Call Bob")["comments"]] == (
        ["left a voicemail", "Called"] if what == "Add" else [])

def _tab_stops(page, modal, limit=30):
    """What Tab focuses in the dialog (its id, or what names it), from where the
    focus is until it is back there. Between the last and the first the focus
    may leave the fields (the dialog itself, the browser): no stop."""
    name = """() => { const el = document.activeElement;
        return el.closest('form') ? el.id || el.dataset.dateTrigger || el.name || el.textContent.trim() : ''; }"""
    stops = [page.evaluate(name)]
    for _ in range(limit):
        page.keyboard.press("Tab")
        at = page.evaluate(name)
        if at == stops[0]:
            break
        if at:
            stops.append(at)
    return stops


@pytest.mark.task_dialog
def test_tab_in_the_task_dialog_goes_from_field_to_field(team15b_mate, page, wiki):
    # Not through Edit | Preview, the formatting bar, Write a comment…, a
    # comment's ✎ and ×, links in comments, or History.
    tid = page.request.post("/api/tasks", data={"title": "Plan trip", "description": "notes",
                                                "due_date": "2026-12-24"}).json()["id"]
    page.request.post(f"/api/tasks/{tid}/comments", data={"text": "see [the site](https://example.com)\n\n- [ ] one"})
    page.goto("/tasks?view=open&group=none")
    modal = open_edit(page, "Plan trip")
    expect(modal.locator("#task-edit-title")).to_be_focused()
    # The fields the task has, then the line that offers the others.
    fields = ["task-edit-title", "task-edit-desc", "task-edit-tags", "task-edit-assignee", "task-edit-due", "task-edit-start", "task-edit-importance",
              "task-edit-more-repeat", "task-edit-more-lead", "task-edit-more-keep", "Save", "task-edit-cancel", "task-edit-wontdo"]
    stops = _tab_stops(page, modal)
    assert stops == fields, stops
    # And back the same way.
    modal.locator("#task-edit-tags").focus()
    page.keyboard.press("Shift+Tab")
    expect(task_notes(modal).locator).to_be_focused()
    # The comment field, once asked for (Alt+C), is a field: the last one, before Save.
    task_notes(modal).focus()
    page.keyboard.press("Alt+c")
    comment = task_comment(modal)
    save = modal.get_by_role("button", name="Save", exact=True)
    expect(comment.locator).to_be_focused()
    page.keyboard.press("Tab")
    expect(save).to_be_focused()                                     # nothing written: Add is no stop
    page.keyboard.press("Shift+Tab")
    expect(comment.locator).to_be_focused()
    page.keyboard.press("Shift+Tab")
    expect(modal.locator("#task-edit-more-keep")).to_be_focused()
    comment.focus()
    page.keyboard.type("called Bob")
    page.keyboard.press("Tab")
    expect(modal.locator("#task-edit-comment-add")).to_be_focused()  # with a comment to add, it is
    page.keyboard.press("Enter")
    expect(modal.locator(".task-comment-list > li")).to_have_count(2)
    page.keyboard.press("Tab")
    expect(save).to_be_focused()
    # A new task: the same, without Won't do.
    modal.locator("#task-edit-cancel").click()
    page.locator(".tasks-app").get_by_role("button", name="New task").click()
    stops = _tab_stops(page, modal)
    # Without a due date nothing can start before it: Days before due isn't offered.
    off = ("task-edit-more-lead", "task-edit-wontdo")
    assert stops == [f for f in fields if f not in off], stops
    page.keyboard.press("Alt+c")                                     # no comments on a task not yet made
    expect(comment.locator).to_be_hidden()


@pytest.mark.task_dialog
def test_repeat_stays_where_it_is_when_a_repeat_is_chosen(page, wiki):
    # Repeat has a line of its own under the dates: choosing a repeat adds
    # Every and From done beside it and moves nothing (it used to open on the
    # dates' line and jump to the next with its two fields).
    page.request.post("/api/tasks", data={"title": "Water plants", "due_date": "2099-01-10"})
    page.goto("/tasks?view=open&group=none")
    modal = open_edit(page, "Water plants")
    modal.locator("#task-edit-more-repeat").click()
    rec = modal.locator("#task-edit-rec-type")
    box = lambda loc: box_of(loc.locator("xpath=ancestor::label"))
    due = box_of(modal.locator("[data-date-trigger=task-edit-due]").locator("xpath=ancestor::label"))
    before = box(rec)
    assert before["x"] == due["x"] and before["y"] >= due["y"] + due["height"], (before, due)
    rec.select_option("weekly")
    every = modal.locator("#task-edit-rec-interval")
    expect(every).to_be_visible()
    after = box(rec)
    # (Within a pixel: the line is a hair taller with a number field on it.)
    assert after["x"] == before["x"] and abs(after["y"] - before["y"]) < 1, (before, after)
    assert abs(box(every)["y"] - after["y"]) < 1 and box(every)["x"] > after["x"]   # beside it, on its line


@pytest.mark.task_dialog
def test_description_is_close_to_the_title(page, wiki):
    # "Description" is about as far under the title's field (and, on a new
    # task, the line saying where it goes) as "Tags" is under the description.
    page.goto("/tasks?view=open&group=none")
    page.locator("#task-add-btn").click()
    modal = page.locator("#task-edit-modal")
    bottom = lambda sel: (lambda b: b["y"] + b["height"])(box_of(modal.locator(sel)))
    top = lambda sel: box_of(modal.locator(sel))["y"]
    expect(modal.locator("#task-edit-target")).to_be_visible()
    notes = box_of(task_notes(modal).locator)
    tags_gap = top("label[for=task-edit-tags]") - (notes["y"] + notes["height"])
    assert 0 < top("label[for=task-edit-desc]") - bottom("#task-edit-target") <= tags_gap + 6
    modal.locator("#task-edit-cancel").click()
    page.request.post("/api/tasks", data={"title": "Plain"})
    page.reload()
    open_edit(page, "Plain")                           # editing: no such line
    expect(modal.locator("#task-edit-target")).to_be_hidden()
    assert 0 < top("label[for=task-edit-desc]") - bottom("#task-edit-title") <= tags_gap + 6


@pytest.mark.task_dialog
def test_the_dialog_shows_rare_fields_when_set_or_asked_for(page, wiki):
    # Repeat, Days before due and Keep after done are no part of a plain
    # task's dialog: the line under the fields offers them.
    page.request.post("/api/tasks", data={"title": "Water plants", "due_date": "2099-01-10"})
    page.request.post("/api/tasks", data={"title": "Milk", "keep": True})
    page.goto("/tasks?view=open&group=none")
    modal = open_edit(page, "Water plants")
    rec, every, from_done = (modal.locator(f"#task-edit-rec-{f}") for f in ("type", "interval", "from"))
    keep, more = modal.locator("#task-edit-keep"), lambda f: modal.locator(f"#task-edit-more-{f}")
    for field in (rec, every, from_done, keep, modal.locator("#task-edit-lead")):
        expect(field).to_be_hidden()
    expect(modal.locator(".task-add-field:visible")).to_have_text(["Repeat", "Days before due", "Keep after done"])
    # Asked for, Repeat shows and has the focus; Every and From done come with a type.
    more("repeat").click()
    expect(rec).to_be_focused()
    expect(more("repeat")).to_be_hidden()
    expect(every).to_be_hidden()
    rec.select_option("weekly")
    expect(every).to_be_visible()
    expect(from_done).to_be_visible()
    expect(modal.locator("#task-edit-rec-unit")).to_have_text("week")
    every.fill("2")
    expect(modal.locator("#task-edit-rec-unit")).to_have_text("weeks")
    # Emptied again, the field stays while the dialog is open.
    rec.select_option("")
    expect(rec).to_be_visible()
    expect(every).to_be_hidden()
    rec.select_option("weekly")
    modal.locator(".task-edit-actions").get_by_role("button", name="Save").click()
    wait_until(page, lambda: (task_by_title(page, "Water plants").get("recurrence") or {}).get("interval") == 2)
    # A task that repeats opens with it; one that doesn't, without.
    modal = open_edit(page, "Water plants")
    expect(rec).to_have_value("weekly")
    expect(every).to_have_value("2")
    expect(more("repeat")).to_be_hidden()
    # Keep after done: asked for, it is ticked, and Repeat is off, with the reason.
    more("keep").click()
    expect(keep).to_be_checked()
    expect(keep).to_be_focused()
    expect(rec).to_be_disabled()
    expect(modal.locator("#task-edit-rec-note")).to_have_text("A keep task does not repeat.")
    page.keyboard.press("Escape")
    # A keep task shows its box, and is offered no Repeat.
    modal = open_edit(page, "Milk")
    expect(keep).to_be_visible()
    expect(keep).to_be_checked()
    expect(modal.locator(".task-add-field:visible")).to_have_count(0)
    expect(modal.locator("#task-edit-more")).to_be_hidden()
    keep.uncheck()
    expect(modal.locator(".task-add-field:visible")).to_have_text(["Repeat"])
    # Without a date Repeat shows, off, and says what it needs.
    more("repeat").click()
    expect(rec).to_be_disabled()
    expect(modal.locator("#task-edit-rec-note")).to_have_text("To repeat, a task needs a due or start date.")


@pytest.mark.task_dialog
def test_from_done_is_saved_and_shown_again(page, wiki):
    # From done, in a repeating task's dialog: the next one is counted from
    # the day it is done, not from its date.
    page.request.post("/api/tasks", data={"title": "Water plants", "due_date": "2099-01-10", "rec_type": "weekly"})
    page.goto("/tasks?view=open&group=none")
    repeats_from = lambda: task_by_title(page, "Water plants")["recurrence"]["from"]
    for ticked, stored in ((True, "completion"), (False, "due")):
        modal = open_edit(page, "Water plants")
        box = modal.locator("#task-edit-rec-from")
        expect(box).to_be_visible()
        expect(box).to_be_checked(checked=not ticked)          # as it was saved
        box.set_checked(ticked)
        modal.get_by_role("button", name="Save").click()
        expect(modal).to_be_hidden()
        wait_until(page, lambda: repeats_from() == stored)


def test_a_date_set_by_days_or_the_fix_takes_its_word_out_of_the_title(page, wiki):
    page.goto("/tasks?view=open&group=none")
    page.locator("#task-add-btn").click()
    modal = page.locator("#task-edit-modal")
    title, start, due = (modal.locator(f"#task-edit-{f}") for f in ("title", "start", "due"))
    title.fill("Report tomorrow due:+5")
    expect(start).to_have_value(_day(1))
    # Days before due sets Start, which no longer is what the title said.
    modal.locator("#task-edit-more-lead").click()
    expect(modal.locator("#task-edit-lead")).to_have_value("4")
    modal.locator("#task-edit-lead").fill("3")
    expect(title).to_have_value("Report due:+5")
    expect(start).to_have_value(_day(2))
    # Start after Due: the fix sets the deadline, and the same goes for it.
    modal.locator("[data-date-trigger='task-edit-start']").click()
    _pick(page, _day(6))
    modal.get_by_role("button", name=re.compile("^Move deadline to")).click()
    expect(title).to_have_value("Report")
    expect(start).to_have_value(_day(6))
    expect(due).to_have_value(_day(6))


@pytest.mark.task_dialog
def test_the_description_grows_and_has_its_bar_while_written_in(page, wiki):
    page.goto("/tasks?view=open&group=none")
    page.locator("#task-add-btn").click()
    modal = page.locator("#task-edit-modal")
    notes, bar = task_notes(modal), modal.locator("#task-edit-format")
    label, mode = modal.locator("label[for=task-edit-desc]"), modal.locator(".task-notes-mode")
    # Empty and not written in: its label, no bar, nothing to preview.
    expect(bar).to_be_hidden()
    expect(mode).to_be_hidden()
    empty = box_of(notes.locator)
    assert empty["height"] < 70, empty
    # With the focus the bar takes the label's place, whole, and nothing moves.
    notes.click()
    expect(bar).to_be_visible()
    expect(mode).to_be_visible()
    assert box_of(label)["width"] <= 1                          # there for screen readers
    assert bar.evaluate("b => b.scrollWidth <= b.clientWidth")
    assert box_of(notes.locator) == empty
    # As tall as its text, without a scrollbar of its own.
    page.keyboard.type("one\ntwo\nthree\nfour\nfive\nsix")
    grown = box_of(notes.locator)["height"]
    assert grown > empty["height"] + 50, grown
    assert notes.locator.evaluate("ta => ta.scrollHeight <= ta.clientHeight")
    # Up to a point: then it scrolls, and the dialog's buttons stay in reach.
    notes.set_text("\n".join(f"line {i}" for i in range(80)))
    tall = box_of(notes.locator)["height"]
    assert grown < tall <= page.viewport_size["height"] * 0.45 + 1, tall
    assert notes.locator.evaluate("ta => ta.scrollHeight > ta.clientHeight")
    # Text taken out again: as small as it was.
    notes.set_text("")
    assert box_of(notes.locator)["height"] == empty["height"]
    # Left with text in it: the label is back, and Preview stays.
    notes.set_text("**done**")
    modal.locator("#task-edit-title").focus()
    expect(bar).to_be_hidden()
    expect(mode).to_be_visible()
    assert box_of(label)["width"] > 20
    # A task with a long description opens with its field that tall.
    page.keyboard.press("Escape")
    page.request.post("/api/tasks", data={"title": "Long", "description": "a\n\nb\n\nc\n\nd"})
    page.reload()
    modal = open_edit(page, "Long")
    assert notes.locator.evaluate("ta => ta.scrollHeight <= ta.clientHeight")
    assert box_of(notes.locator)["height"] > empty["height"] + 50


@pytest.mark.task_dialog
def test_importance_shows_before_the_title_and_is_set_four_ways(page, wiki):
    page.request.post("/api/tasks", data={"title": "Tax return", "importance": "high"})
    page.request.post("/api/tasks", data={"title": "Sort photos", "importance": "low"})
    page.request.post("/api/tasks", data={"title": "Water plants"})
    page.goto("/tasks?view=open&group=none")
    mark = lambda title: card(page, title).locator(".task-importance")
    expect(mark("Tax return")).to_have_text("!")
    expect(mark("Tax return")).to_have_attribute("title", "High importance")
    expect(mark("Sort photos")).to_have_text("↓")
    expect(mark("Water plants")).to_have_count(0)                     # normal says nothing
    # Before the title, on its line.
    box, title = box_of(mark("Tax return")), box_of(card(page, "Tax return").locator(".task-title"))
    assert box["x"] < title["x"] and abs(box["y"] - title["y"]) < 6
    expect(mark("Tax return")).to_be_visible()
    # The dialog's field.
    modal = open_edit(page, "Water plants")
    expect(modal.locator("#task-edit-importance")).to_have_value("")
    modal.locator("#task-edit-importance").select_option("high")
    modal.locator(".task-edit-actions").get_by_role("button", name="Save").click()
    expect(mark("Water plants")).to_have_text("!")
    modal = open_edit(page, "Tax return")
    expect(modal.locator("#task-edit-importance")).to_have_value("high")
    modal.locator("#task-edit-importance").select_option("")
    modal.locator(".task-edit-actions").get_by_role("button", name="Save").click()
    expect(mark("Tax return")).to_have_count(0)
    assert "importance" not in task_by_title(page, "Tax return")
    # The ⋯ menu: Importance…, then the level; the task's own is ticked.
    card(page, "Sort photos").locator(".task-title").click(button="right")
    page.get_by_role("menuitem", name="Importance…").click()
    expect(page.locator(".task-menu").get_by_role("menuitem")).to_have_text(["High", "Normal", "Low ✓"])
    page.get_by_role("menuitem", name="High").click()
    expect(mark("Sort photos")).to_have_text("!")
    # The key: i, in turn high, low, normal; several selected take the first one's next.
    card(page, "Tax return").locator(".task-title").click()
    page.keyboard.press("i")
    expect(mark("Tax return")).to_have_text("!")
    page.keyboard.press("i")
    expect(mark("Tax return")).to_have_text("↓")
    page.keyboard.press("i")
    expect(mark("Tax return")).to_have_count(0)
    page.keyboard.press("Control+a")
    page.keyboard.press("i")
    expect(page.locator(".task-importance-high")).to_have_count(3)
    assert {t["title"]: t.get("importance") for t in page.request.get("/api/tasks").json()} == {
        "Tax return": "high", "Sort photos": "high", "Water plants": "high"}


def test_importance_has_an_undo(page, wiki):
    # As every quick action: the toast's Undo and Ctrl+Z give each task its
    # own importance back.
    page.request.post("/api/tasks", data={"title": "Tax return", "importance": "low"})
    page.request.post("/api/tasks", data={"title": "Water plants"})
    page.goto("/tasks?view=open&group=none")
    mark = lambda title: card(page, title).locator(".task-importance")  # noqa: E731
    card(page, "Water plants").locator(".task-title").click(button="right")
    page.get_by_role("menuitem", name="Importance…").click()
    page.get_by_role("menuitem", name="High").click()
    toast = page.locator(".task-undo-toast")
    expect(toast).to_contain_text("High importance")
    wait_for_field(page, "Water plants", "importance", "high")
    toast.locator(".task-undo-btn").click()
    expect(mark("Water plants")).to_have_count(0)
    wait_for_field(page, "Water plants", "importance", None)
    # Several by the key, each back to its own with Ctrl+Z.
    card(page, "Water plants").locator(".task-title").click(button="right")
    page.get_by_role("menuitem", name="Importance…").click()
    page.get_by_role("menuitem", name="High").click()
    expect(mark("Water plants")).to_have_text("!")
    card(page, "Water plants").locator(".task-title").click()
    card(page, "Tax return").locator(".task-title").click(modifiers=["Shift"])
    page.keyboard.press("i")                         # what follows Tax return's low: normal, for both
    expect(toast).to_contain_text("2 tasks of normal importance")
    expect(page.locator(".task-importance")).to_have_count(0)
    wait_for_field(page, "Water plants", "importance", None)
    page.keyboard.press("Control+z")
    expect(mark("Tax return")).to_have_text("↓")
    expect(mark("Water plants")).to_have_text("!")
    wait_for_field(page, "Tax return", "importance", "low")
    wait_for_field(page, "Water plants", "importance", "high")


def test_importance_in_quick_add_and_the_filter(page, wiki):
    page.request.post("/api/tasks", data={"title": "Plain one"})
    page.goto("/tasks?view=open&group=none")
    page.locator(".tasks-app").get_by_role("button", name="New task").click()
    modal = page.locator("#task-edit-modal")
    modal.locator("#task-edit-title").fill("Call the bank ! #money")
    expect(modal.locator("#task-edit-quick")).to_contain_text("high importance")
    modal.locator("#task-edit-title").press("Enter")
    expect(card(page, "Call the bank").locator(".task-importance-high")).to_have_count(1)
    assert task_by_title(page, "Call the bank")["importance"] == "high"
    page.locator(".tasks-app").get_by_role("button", name="New task").click()
    modal.locator("#task-edit-title").fill("Tidy desk !low")
    modal.locator("#task-edit-title").press("Enter")
    expect(card(page, "Tidy desk").locator(".task-importance-low")).to_have_count(1)
    # The filter field: !high (or !), !low.
    search = filter_field(page)
    search.fill("!high")
    expect(page.locator(".task-item .task-title")).to_have_text(["Call the bank"])
    search.fill("!low")
    expect(page.locator(".task-item .task-title")).to_have_text(["Tidy desk"])
    search.fill("")
    expect(page.locator(".task-item")).to_have_count(3)


def test_new_task_has_no_comments_field(page, wiki):
    page.goto("/tasks?view=open&group=none")
    page.locator(".tasks-app").get_by_role("button", name="New task").click()
    expect(page.locator("#task-edit-comments")).to_be_hidden()


def test_date_picker_shortcuts_move_the_start_date(page, wiki):
    page.request.post("/api/tasks", data={"title": "Shift me", "start_date": date.today().isoformat()})
    page.goto("/tasks?view=open&group=none")
    chip = card(page, "Shift me").locator(".task-start-info")
    for label, days in (("Tomorrow", 1), ("In 2 days", 2), ("In a week", 7), ("Today", 0),
                        ("Next Monday", (7 - date.today().weekday()) or 7)):
        before = chip.inner_text()
        chip.click()
        page.locator(".tasks-datepicker").get_by_role("button", name=label, exact=True).click()
        expect(page.locator(".tasks-datepicker")).to_have_count(0)
        wait_for_field(page, "Shift me", "start_date", (date.today() + timedelta(days=days)).isoformat())
        # The page's copy of the task (which the picker marks the current
        # value from) changes after the server's: wait for the card to show
        # it, or under load the next click opens the picker on the old date.
        expect(chip).not_to_have_text(before)
    # The current value is marked, and the tooltip names the day.
    chip.click()
    btn = page.locator(".tasks-datepicker").get_by_role("button", name="Next Monday")
    expect(btn).to_have_class(re.compile(r"\bdp-selected\b"))
    assert btn.get_attribute("title").startswith("Next Monday: Mon")
    # All five fit on one row, also at finger size (test_touch covers the phone).
    quick = page.locator(".dp-quick-btn")
    expect(quick).to_have_text(["Today", "Tmrw", "+2d", "Mon", "+1w"])
    assert quick.evaluate_all("bs => bs.every(b => b.scrollWidth <= b.clientWidth)")
    assert len(set(quick.evaluate_all("bs => bs.map(b => Math.round(b.getBoundingClientRect().top))"))) == 1



def test_new_param_opens_one_modal_on_a_page_with_several_taskss(page, wiki):
    # Regression: every embed took ?new=1. One does: the Inbox's when the
    # page shows it (as New task and c t do), else the first one.
    list_page(page, wiki, "main/lists", "# Lists\n\n[[tasks: list=shop]]\n\n[[tasks: list=inbox]]\n")
    page.goto("/page/main/lists?new=1")
    modal = page.locator(".task-edit-modal[open]")
    expect(modal).to_have_count(1)
    expect(modal.locator("select[id^=task-edit-list]")).to_have_value("")
    expect(modal.locator(".task-edit-target")).to_have_text("Adds to your Inbox: only you see it.")
    page.keyboard.press("Escape")
    wiki.write("main/lists", "# Lists\n\n[[tasks: list=shop]]\n\n[[tasks: tag=later]]\n")
    page.goto("/page/main/lists?new=1")
    expect(modal).to_have_count(1)
    expect(modal.locator("select[id^=task-edit-list]")).to_have_value("shop")


def test_section_wikilinks_in_task_notes(page, wiki):
    # tasks.js renders [[Page#Section]] like the server: the heading's anchor,
    # "Page › Section" as label, the page as written; [[Page#Section|label]] keeps the label.
    wiki.write("main/garden", "# Garden\n\n## Raised beds\n")
    page.request.post("/api/tasks", data={"title": "Weed", "description": "See [[/main/garden#Raised beds]] and [[/main/garden#Raised beds|there]]."})
    page.goto("/tasks?view=open&group=none")
    expect(page.locator(".task-item a[href='/page/main/garden#raised-beds']")).to_have_text(["/main/garden › Raised beds", "there"])


def test_external_links_in_tasks_open_a_new_tab(page, wiki):
    page.request.post("/api/tasks", data={"title": "Read https://example.com/a",
                                          "description": "[docs](https://example.org) and https://example.net/x and [[/main/home]]"})
    page.goto("/tasks?view=open&group=none")
    item = page.locator(".task-item").first
    for href in ("https://example.com/a", "https://example.org", "https://example.net/x"):
        link = item.locator(f'a[href="{href}"]')
        expect(link).to_have_attribute("target", "_blank")
        expect(link).to_have_attribute("rel", "noopener noreferrer")
    expect(item.locator('a[href="/page/main/home"]')).not_to_have_attribute("target", "_blank")


# ── One line per task ────────────────────────────────────────────────────────

def _line_tasks(page):
    page.request.post("/api/tasks", data={"title": "Renew passport", "tags": "personal,admin,travel",
                                          "due_date": "2026-11-15", "description": "Photos first.\nBring the old one."})
    page.request.post("/api/tasks", data={"title": "Plain"})


def test_one_line_per_task(page, wiki):
    page.set_viewport_size({"width": 1600, "height": 800})     # a list of 768px beside the details
    # Every tab shows one line per task, and nothing switches to full cards:
    # not v, which once did, nor a choice an earlier version remembered.
    today_tabs(page)   # All tasks with a Today, opening on it
    _line_tasks(page)
    page.goto("/tasks?view=open&group=none")
    page.evaluate("""() => { for (const view of ['focus', 'open', 'plan', 'closed'])
        localStorage.setItem('zone-tasks-compact:/tasks|||0|' + view, '0'); }""")
    page.reload()
    passport = card(page, "Renew passport")
    for view in ("focus", "plan", "closed", "open"):
        open_tab(page, view)
        if view == "closed":
            # Completed loads from the server after the click: until it has,
            # the open list is still there, and on a slow machine the card
            # was measured while it was being replaced. An open task isn't
            # in it, so wait for the card to go.
            expect(passport).to_have_count(0)
            continue
        if not passport.count():
            continue
        # One line: title, tags, the notes marker and the deadline side by side.
        box = box_of(passport)
        assert box["height"] < 45, view
        expect(passport.locator(".task-desc")).to_be_hidden()
        for sel in (".task-title", ".task-tags-right .task-tag >> nth=0", ".task-due"):
            b = box_of(passport.locator(sel))
            assert box["y"] <= b["y"] and b["y"] + b["height"] <= box["y"] + box["height"], sel
    page.locator("body").click(position={"x": 5, "y": 300})
    page.keyboard.press("v")
    expect(passport.locator(".task-desc")).to_be_hidden()
    assert box_of(passport)["height"] < 45
    expect(page.locator("#shortcuts-modal, .shortcuts-modal").get_by_text("full cards")).to_have_count(0)


def test_phone_cards_show_every_tag_never_clip_dates(new_page, wiki):
    from conftest import TOUCH_PHONE
    phone = new_page(**TOUCH_PHONE)
    _line_tasks(phone)
    phone.request.post("/api/tasks", data={"title": "Pack for the trip", "due_date": "2026-11-15",
                                          "tags": "admin,travel,family,urgent,paperwork,portugal"})
    phone.goto("/tasks?view=open&group=none")
    tid = task_by_title(phone, "Renew passport")["id"]
    phone.request.put(f"/api/tasks/{tid}", data={"rec_type": "yearly", "rec_interval": 10})
    phone.request.post(f"/api/tasks/{tid}/comments", data={"text": "Shop closes at 6"})
    phone.request.post("/api/tasks", data={"title": "Review the canary dashboards carefully", "start_date": tomorrow()})
    phone.reload()
    expect(card(phone, "Pack for the trip")).to_be_visible()
    assert phone.evaluate("document.documentElement.scrollWidth") <= 390
    for item in phone.locator(".task-item").all():
        box = box_of(item)
        assert box["height"] >= 44                                   # finger-sized
        # Regression: with markers (↻ 💬) or a "📅 Tomorrow" the dates
        # were cut at the line's end; every line's meta fits.
        assert item.evaluate("el => { const m = el.querySelector('.task-meta'); return !m || m.scrollWidth <= m.clientWidth + 1; }"), item.inner_text()
        due = item.locator(".task-due:not(.task-date-empty)")
        if due.count():
            d = box_of(due)
            assert due.evaluate("el => el.scrollWidth <= el.clientWidth + 1") and d["x"] + d["width"] <= box["x"] + box["width"]
        # Every tag shows, whole: tags wrap onto more lines rather than
        # drop out when the line is short.
        for tag in item.locator(".task-tag").all():
            expect(tag).to_be_visible()
            b = box_of(tag)
            assert tag.evaluate("el => el.scrollWidth <= el.clientWidth + 1"), tag.inner_text()
            assert box["x"] <= b["x"] and b["x"] + b["width"] <= box["x"] + box["width"]
            assert b["y"] + b["height"] <= box["y"] + box["height"]
    trip = card(phone, "Pack for the trip")
    tags = [box_of(t) for t in trip.locator(".task-tag").all()]
    assert len(tags) == 6 and tags[-1]["y"] > tags[0]["y"]          # on two lines


def test_phone_card_menu_sits_on_the_title_line(new_page, wiki):
    # ⋯ belongs to the first line (the title's), so the second line, with
    # tags and dates, has the card's whole width; the first line doesn't
    # grow for the finger-sized button.
    from conftest import TOUCH_PHONE
    phone = new_page(**TOUCH_PHONE)
    phone.request.post("/api/tasks", data={"title": "Pay rent", "tags": "home,money", "due_date": "2026-11-15"})
    phone.request.post("/api/tasks", data={"title": "Plain"})
    phone.goto("/tasks?view=open&group=none")
    expect(card(phone, "Pay rent")).to_be_visible()
    rent = card(phone, "Pay rent")
    title, menu = box_of(rent.locator(".task-content")), box_of(rent.locator(".task-menu-btn"))
    meta = box_of(rent.locator(".task-meta"))
    assert abs((menu["y"] + menu["height"] / 2) - (title["y"] + title["height"] / 2)) < 2, (menu, title)
    assert menu["width"] >= 40 and menu["height"] >= 40
    assert meta["y"] >= title["y"] + title["height"] - 1
    assert meta["x"] + meta["width"] > menu["x"]                    # the line runs under ⋯
    # A line with nothing but a title stays one finger-sized line.
    assert box_of(card(phone, "Plain"))["height"] < 56


def test_every_card_shows_every_tag(page, wiki):
    # Short of room, the tags all go under the title (the dates stay at the
    # first line's end) and wrap there rather than drop out. They don't
    # squeeze the title: it has the line up to the dates.
    page.set_viewport_size({"width": 800, "height": 800})
    page.request.post("/api/tasks", data={"title": "Call the insurance about the broken window in the kitchen and the hallway",
                                         "tags": "home,insurance,money,calls,waiting,landlord,repairs,insurance-papers,before-the-holiday,ask-the-neighbours",
                                         "due_date": tomorrow()})
    page.request.post("/api/tasks", data={"title": "Plain"})
    page.goto("/tasks?view=open&group=none")
    item = card(page, "Call the insurance about the broken window in the kitchen and the hallway")
    tags = item.locator(".task-tag")
    expect(tags).to_have_count(10)

    def check():
        box, due = box_of(item), box_of(item.locator(".task-due"))
        title = box_of(item.locator(".task-content"))
        for tag in tags.all():
            b = box_of(tag)
            assert box["x"] <= b["x"] and b["x"] + b["width"] <= box["x"] + box["width"]     # whole
            assert b["y"] > title["y"] + title["height"] - 8                  # under the title
            assert b["y"] + b["height"] <= box["y"] + box["height"]           # inside the card
        first = box_of(tags.first)
        assert box_of(tags.last)["y"] > first["y"]                    # wrapped
        assert abs(first["x"] - title["x"]) < 1
        assert abs((due["y"] + due["height"] / 2) - (title["y"] + title["height"] / 2)) < 2
        assert title["width"] > 300                                           # the title has the line
        return box

    page.mouse.move(0, 0)
    line = check()
    assert box_of(item.locator(".task-content"))["height"] < 40    # the title is one line, cut off
    assert box_of(card(page, "Plain"))["height"] < 40              # a line, as ever
    # Hovering shows the empty 📅 in room kept for it: nothing rewraps.
    item.locator(".task-content").hover()
    expect(item.locator(".task-date-empty").first).to_be_visible()
    assert box_of(item)["height"] == line["height"]


# ── Expand a task in place ───────────────────────────────────────────────────

LONG = ("Renew the passport before the trip to Lisbon in spring next year, with new photos "
        "from the shop on Main Street and the filled-in form")
EXPANDED = re.compile(r"\btask-expanded\b")
DETAILS = re.compile(r"\btask-details\b")


def _expand_setup(page):
    page.request.post("/api/tasks", data={"title": LONG, "tags": "admin", "due_date": "2026-11-15",
                                          "description": "At the shop.\n- [ ] old passport"})
    page.request.post("/api/tasks", data={"title": "Short with notes", "description": "Some notes."})
    page.request.post("/api/tasks", data={"title": "Plain"})
    page.goto("/tasks?view=open&group=none")


@pytest.mark.task_dialog
def test_line_selecting_shows_the_title_details_on_request(page, wiki):
    # Selecting a task shows its whole title (wrapped), not its
    # notes; → (or 📝) opens them, ← closes them; Enter opens the modal.
    _expand_setup(page)
    passport = card(page, LONG)
    # 📝 on the one with notes alone (LONG's are subtasks, Plain has none).
    expect(page.locator(".task-has-notes[title='Has a description']")).to_have_count(1)
    one_line = box_of(passport)["height"]
    passport.locator(".task-content").click()                      # select: the whole title
    expect(passport).to_have_class(EXPANDED)
    expect(passport).not_to_have_class(DETAILS)
    expect(passport.locator(".task-desc")).to_be_hidden()
    titled = box_of(passport)["height"]
    assert titled > one_line
    expect(page.locator(".task-edit-modal[open]")).to_have_count(0)
    page.keyboard.press("ArrowRight")                               # the details
    expect(passport).to_have_class(DETAILS)
    expect(passport.locator(".task-desc")).to_be_visible()
    assert box_of(passport)["height"] > titled + 20
    # The notes' checkboxes work; the save re-renders, the details stay open.
    passport.locator(".task-desc .task-list-item-checkbox").check()
    expect(card(page, LONG).locator(".task-desc .task-date-done")).to_be_visible()
    assert task_by_title(page, LONG)["description"].startswith("At the shop.\n- [x] old passport <!--d:")
    expect(card(page, LONG)).to_have_class(DETAILS)
    # The tasks ignores its keys while an input has focus: the ticked box
    # keeps it until the save re-renders the card.
    expect(page.locator(".task-list-item-checkbox:focus")).to_have_count(0)
    page.keyboard.press("ArrowLeft")                                # closes them, the title stays whole
    expect(passport).not_to_have_class(DETAILS)
    expect(passport).to_have_class(EXPANDED)
    expect(passport.locator(".task-desc")).to_be_hidden()
    # 📝 toggles them too.
    passport.locator(".task-has-notes").click()
    expect(passport.locator(".task-desc")).to_be_visible()
    passport.locator(".task-has-notes").click()
    expect(passport.locator(".task-desc")).to_be_hidden()
    page.keyboard.press("Enter")                                    # the modal
    expect(page.locator(".task-edit-modal[open] [id^=task-edit-title]")).to_have_value(LONG)
    page.keyboard.press("Escape")
    # Esc collapses (the selection stays); Enter still opens the modal.
    page.keyboard.press("ArrowRight")
    page.keyboard.press("Escape")
    expect(passport).not_to_have_class(EXPANDED)
    expect(passport).not_to_have_class(DETAILS)
    expect(passport).to_have_class(re.compile(r"\btask-selected\b"))
    page.keyboard.press("Enter")
    expect(page.locator(".task-edit-modal[open]")).to_be_visible()
    page.keyboard.press("Escape")
    # Moving the selection expands the newly selected task when its title
    # is cut off; a short title with notes stays a line until →.
    # (Newest first: "Short with notes" is above.)
    page.keyboard.press("k")
    short = card(page, "Short with notes")
    expect(short).to_have_class(re.compile(r"\btask-selected\b"))
    expect(page.locator(".task-expanded")).to_have_count(0)
    expect(short.locator(".task-desc")).to_be_hidden()
    page.keyboard.press("ArrowRight")
    expect(short.locator(".task-desc")).to_be_visible()
    # Open details stay open on the way: the next selected task shows its
    # own (the previous one's close), until they are closed.
    page.keyboard.press("j")
    expect(short.locator(".task-desc")).to_be_hidden()
    expect(passport).to_have_class(DETAILS)
    expect(passport.locator(".task-desc")).to_be_visible()
    expect(page.locator(".task-expanded.task-selected")).to_have_count(1)
    page.keyboard.press("j")                                            # Plain: nothing to show
    expect(page.locator(".task-details")).to_have_count(0)
    page.keyboard.press("k")                                            # still on
    expect(passport.locator(".task-desc")).to_be_visible()
    page.keyboard.press("h")                                            # off
    page.keyboard.press("k")
    expect(short.locator(".task-desc")).to_be_hidden()
    expect(page.locator(".task-details")).to_have_count(0)
    # Esc turns it off too.
    page.keyboard.press("l")
    expect(short.locator(".task-desc")).to_be_visible()
    page.keyboard.press("Escape")
    page.keyboard.press("j")
    expect(passport.locator(".task-desc")).to_be_hidden()


def test_line_expand_button_and_hl_keys(page, wiki):
    # A line with notes or comments has an expand button (a
    # chevron, left of ⋯): it opens and closes them; l and h do the same
    # from the keyboard, as → and ←. Lines without keep its room, so the
    # dates end at the same place.
    _expand_setup(page)
    short, plain = card(page, "Short with notes"), card(page, "Plain")
    btn = short.locator(".task-expand-btn")
    expect(btn).to_be_visible()
    expect(btn).to_have_attribute("aria-expanded", "false")
    expect(plain.locator(".task-expand-btn")).to_have_count(0)
    p_menu, s_menu = box_of(plain.locator(".task-menu-btn")), box_of(short.locator(".task-menu-btn"))
    assert abs(p_menu["x"] - s_menu["x"]) < 1
    b = box_of(btn)
    assert b["x"] + b["width"] <= s_menu["x"] + 1                        # left of ⋯
    btn.click()
    expect(short.locator(".task-desc")).to_be_visible()
    expect(short).to_have_class(re.compile(r"\btask-selected\b"))
    expect(btn).to_have_attribute("aria-expanded", "true")
    btn.click()
    expect(short.locator(".task-desc")).to_be_hidden()
    expect(btn).to_have_attribute("aria-expanded", "false")
    page.keyboard.press("l")
    expect(short.locator(".task-desc")).to_be_visible()
    expect(btn).to_have_attribute("aria-expanded", "true")
    page.keyboard.press("h")
    expect(short.locator(".task-desc")).to_be_hidden()
    expect(short).to_have_class(re.compile(r"\btask-selected\b"))
    page.keyboard.press("j")                                             # hjkl: j moves on
    expect(short).not_to_have_class(re.compile(r"\btask-selected\b"))


def press_below_an_open_card(page):
    """A press held on the card "Pressed", three cards below one open with
    notes about ten cards tall, and then the few pixels a hand moves: what
    the open card and the pressed one did meanwhile, and the reorders sent.
    (Firefox drags the card pressed, Chromium the one under the pointer when
    the drag begins: tests/e2e/test_firefox.py runs it there.)"""
    page.set_viewport_size({"width": 1100, "height": 1600})
    titles = ["Long notes", "Two", "Three", "Pressed"] + [f"Below {i}" for i in range(1, 11)]
    notes = "\n\n".join(f"Line {i}" for i in range(12))
    rank(page, [page.request.post("/api/tasks", data={"title": t, **({"description": notes} if t == "Long notes" else {})}).json()["id"]
                for t in titles])
    reorders = []
    page.on("request", lambda r: reorders.append(r.post_data) if r.url.endswith("/api/tasks/reorder") else None)
    page.goto("/tasks?view=open&group=none")
    long_notes = open_details(page, "Long notes")
    box = box_of(card(page, "Pressed").locator(".task-content"))
    x, y = box["x"] + 60, box["y"] + box["height"] / 2
    page.mouse.move(x, y)
    page.mouse.down()
    page.wait_for_timeout(1000)             # well past the 400 ms after which the open card closed
    held_open = "task-details" in long_notes.get_attribute("class")
    held_at = box_of(card(page, "Pressed").locator(".task-content"), moving=True)["y"]
    for d in (2, 4, 6, 8):
        page.mouse.move(x + d, y + d / 2)
        page.wait_for_timeout(50)
    page.mouse.up()
    # The button is up: now the open card closes.
    expect(long_notes).not_to_have_class(DETAILS)
    still(page)
    return {"open while held": held_open, "moved while held": held_at != box["y"],
            "reorders": reorders, "titles": shown_titles(page) == titles}


def test_nothing_moves_under_a_pressed_button(page, wiki):
    # Regression: a press held longer than the double-click window let the
    # open card above close, so the list slid up under the pointer, and the
    # press, become a drag by a few pixels, dropped on a card further down.
    assert press_below_an_open_card(page) == {
        "open while held": True, "moved while held": False, "reorders": [], "titles": True}


@pytest.mark.task_dialog
def test_line_double_click_below_expanded_opens_that_card(page, wiki):
    # A press on the card below the open one doesn't close that one at
    # once (which would pull the card up under the pointer): the
    # double-click opens the card it started on, the other closes after.
    page.request.post("/api/tasks", data={"title": "Below", "description": "Some notes."})
    page.request.post("/api/tasks", data={"title": "Long notes", "description": "\n\n".join(f"Line {i}" for i in range(12))})
    # The open card closes 400 ms after the first press (COLLAPSE_DELAY_MS
    # in js/taskview.js), and this test looks twice in between: on a busy
    # machine that took longer, and the card closed under the double-click.
    # The page's clock stands still while the presses are looked at.
    page.clock.install()
    page.goto("/tasks?view=open&group=none")
    long_notes, below = card(page, "Long notes"), card(page, "Below")

    def open_details(item):
        item.locator(".task-content").click()
        page.keyboard.press("ArrowRight")
        expect(item).to_have_class(DETAILS)

    def press(item):
        """One click on the card, the page's clock held from then on; where it stood."""
        still(page)
        box = box_of(item.locator(".task-content"))
        page.mouse.move(box["x"] + 10, box["y"] + box["height"] / 2)
        # pause_at refuses a time the clock has passed, and it runs on while
        # the call travels: half a second ahead, not a millisecond (CI's
        # runner took longer). Nothing waits on a timer here, so the jump
        # changes nothing.
        page.clock.pause_at(datetime.fromtimestamp(page.evaluate("() => Date.now()") / 1000 + 0.5))
        page.mouse.down()
        page.mouse.up()
        return box["y"]

    open_details(long_notes)
    for _ in range(2):                       # every time, not just the first
        # Each press of the double-click leaves the card where it was.
        top = press(below)
        # moving=True: the clock stands, and still() waits for a frame.
        assert box_of(below.locator(".task-content"), moving=True)["y"] == top
        assert "task-details" in long_notes.get_attribute("class")
        page.mouse.down(click_count=2)
        assert box_of(below.locator(".task-content"), moving=True)["y"] == top
        assert "task-details" in long_notes.get_attribute("class")
        page.mouse.up(click_count=2)
        page.clock.resume()
        expect(page.locator(".task-edit-modal[open] [id^=task-edit-title]")).to_have_value("Below")
        page.keyboard.press("Escape")
        expect(long_notes).not_to_have_class(DETAILS)
        # The card closes with a 150ms height animation (finishCollapse): the
        # one below moves up as it runs, not with the class. Read at once,
        # under load, it hadn't moved yet.
        wait_until(page, lambda: box_of(below.locator(".task-content"))["y"] < top)
        open_details(long_notes)
        page.wait_for_timeout(500)
    # A single click: the card stays put for the double-click window.
    top = press(below)
    assert box_of(below.locator(".task-content"), moving=True)["y"] == top
    assert "task-details" in long_notes.get_attribute("class")
    page.clock.resume()
    expect(long_notes).not_to_have_class(DETAILS)
    # The card below closes the same way when the one above is clicked.
    page.keyboard.press("ArrowRight")
    expect(below).to_have_class(DETAILS)
    page.wait_for_timeout(500)
    press(long_notes)
    assert "task-details" in below.get_attribute("class")
    page.clock.resume()
    expect(below).not_to_have_class(DETAILS)


@pytest.mark.task_dialog
def test_line_task_with_nothing_more_stays_a_line(page, wiki):
    # A title that fits: selecting it changes nothing (no "expanded" card a
    # few pixels taller), notes or not; Enter opens it.
    _expand_setup(page)
    for title in ("Plain", "Short with notes"):
        item = card(page, title)
        before = box_of(item)
        item.locator(".task-content").click()
        expect(item).to_have_class(re.compile(r"\btask-selected\b"))
        expect(item).not_to_have_class(EXPANDED)
        assert box_of(item)["height"] == before["height"]
    plain = card(page, "Plain")
    plain.locator(".task-content").click()
    page.keyboard.press("ArrowRight")
    expect(plain).not_to_have_class(DETAILS)
    page.keyboard.press("Enter")
    expect(page.locator(".task-edit-modal[open] [id^=task-edit-title]")).to_have_value("Plain")


def test_line_tap_on_nothing_more_selects_then_opens(new_page, wiki):
    # A task whose title fits stays a line: the first tap only selects it,
    # the second opens the modal.
    from conftest import TOUCH_PHONE
    phone = new_page(**TOUCH_PHONE)
    _expand_setup(phone)
    plain = card(phone, "Plain")
    plain.locator(".task-content").tap()
    expect(plain).to_have_class(re.compile(r"\btask-selected\b"))
    expect(plain).not_to_have_class(EXPANDED)
    expect(phone.locator(".task-edit-modal[open]")).to_have_count(0)
    plain.locator(".task-content").tap()
    expect(phone.locator(".task-edit-modal[open]")).to_be_visible()


def test_line_tap_expands_then_opens(new_page, wiki):
    # On touch: the first tap shows the whole title, a tap on 📝 the notes
    # (and again hides them), a tap on the selected task opens the modal.
    from conftest import TOUCH_PHONE
    phone = new_page(**TOUCH_PHONE)
    _expand_setup(phone)
    passport = card(phone, LONG)
    passport.locator(".task-content").tap()
    expect(passport).to_have_class(EXPANDED)
    expect(passport.locator(".task-desc")).to_be_hidden()
    expect(phone.locator(".task-edit-modal[open]")).to_have_count(0)
    expand = passport.locator(".task-expand-btn")
    b = box_of(expand)
    assert b["width"] >= 40 and b["height"] >= 40
    expand.tap()
    expect(passport.locator(".task-desc")).to_be_visible()
    expand.tap()
    expect(passport.locator(".task-desc")).to_be_hidden()
    notes = passport.locator(".task-has-notes")
    b = box_of(notes)
    assert b["width"] >= 24 and b["height"] >= 24                       # a finger's target
    notes.tap()
    expect(passport.locator(".task-desc")).to_be_visible()
    expect(phone.locator(".task-edit-modal[open]")).to_have_count(0)
    notes.tap()
    expect(passport.locator(".task-desc")).to_be_hidden()
    passport.locator(".task-content").tap()
    expect(phone.locator(".task-edit-modal[open]")).to_be_visible()


@pytest.mark.task_dialog
def test_tasks_keys_work_right_after_the_modal_closes(page, wiki):
    # Regression: focus stayed on the closed modal's title field, so j/k,
    # Enter and Esc did nothing until a click somewhere.
    for t in ("Alpha", "Bravo"):
        page.request.post("/api/tasks", data={"title": t})
    page.goto("/tasks?view=open&group=none")
    card(page, "Bravo").locator(".task-content").click()
    page.keyboard.press("Enter")
    expect(page.locator(".task-edit-modal[open]")).to_be_visible()
    # j while Esc is still down: a moment later the browser itself takes the
    # focus off the closed dialog, and the test would pass without the fix.
    page.keyboard.down("Escape")
    page.keyboard.press("j")
    page.keyboard.up("Escape")
    expect(page.locator(".task-edit-modal[open]")).to_have_count(0)
    expect(card(page, "Alpha")).to_have_class(re.compile(r"\btask-selected\b"))


def test_line_tags_follow_the_title(page, wiki):
    # In the line the tags (pills) come right after the
    # title; dates and markers sit at the right end.
    _line_tasks(page)
    page.goto("/tasks?view=open&group=none")
    passport = card(page, "Renew passport")
    expect(passport.locator(".task-tag").first).to_have_text("#personal")
    title, first, due = (box_of(passport.locator(sel).first) for sel in (".task-title", ".task-tag", ".task-due"))
    assert first["x"] - (title["x"] + title["width"]) < 30
    row = box_of(passport)
    assert due["x"] + due["width"] > row["x"] + row["width"] - 90


# ── Card actions with a mouse ────────────────────────────────────────────────

def test_card_actions_on_hover_and_right_click_menu(page, wiki):
    # ⋯ is always shown; ⏭ on hover and on the selected card.
    page.request.post("/api/tasks", data={"title": "Water plants", "description": "See https://example.com",
                                          "due_date": "2026-11-12", "rec_type": "weekly", "rec_interval": 1})
    page.request.post("/api/tasks", data={"title": "Other"})
    page.goto("/tasks?view=open&group=none")
    water = card(page, "Water plants")
    skip = water.locator(".task-skip-btn")
    expect(water.locator(".task-wontdo-btn")).to_have_count(0)        # no ✗ on cards
    page.mouse.move(0, 0)
    expect(water.locator(".task-menu-btn")).to_be_visible()
    expect(skip).to_be_hidden()
    water.hover()
    expect(skip).to_be_visible()
    water.locator(".task-content").click()                             # selected: stays shown
    page.mouse.move(0, 0)
    page.wait_for_timeout(200)
    expect(skip).to_be_visible()
    # Right-click: the same menu, at the pointer; its actions work.
    box = box_of(card(page, "Other").locator(".task-title"))
    page.mouse.click(box["x"] + 10, box["y"] + 5, button="right")
    menu = page.locator(".task-menu")
    expect(menu.locator(".task-menu-title")).to_have_text("Other")
    m = box_of(menu)
    assert abs(m["x"] - (box["x"] + 10)) < 6 and m["y"] >= box["y"]
    expect(card(page, "Other")).to_have_class(re.compile(r"\btask-selected\b"))
    menu.get_by_role("menuitem", name="Won't do").click()
    expect(card(page, "Other")).to_have_count(0)
    # A link in a card keeps the browser's menu.
    open_details(page, "Water plants")
    water.locator("a[href='https://example.com']").click(button="right")
    expect(page.locator(".task-menu")).to_have_count(0)


def test_dates_end_at_the_right_edge(page, wiki):
    page.set_viewport_size({"width": 1600, "height": 800})     # a list of 768px beside the details
    # What is always shown ends at the row's end on every card, a recurring
    # card's (which has ⏭) too. Hover adds ⋯, ⏭ and the empty 📅 left of it,
    # so nothing on the card moves.
    page.request.post("/api/tasks", data={"title": "Weekly review", "due_date": "2026-11-12",
                                          "rec_type": "weekly", "rec_interval": 1, "tags": "work"})
    page.request.post("/api/tasks", data={"title": "Call the plumber", "due_date": "2026-11-14"})
    page.goto("/tasks?view=open&group=none")
    page.mouse.move(0, 0)
    ends = []
    for title in ("Weekly review", "Call the plumber"):
        row, due = box_of(card(page, title)), box_of(card(page, title).locator(".task-due"))
        ends.append(row["x"] + row["width"] - (due["x"] + due["width"]))
    assert abs(ends[0] - ends[1]) < 1 and 0 <= ends[0] <= 9     # the row's padding alone
    weekly = card(page, "Weekly review")
    shown = (".task-tag", ".task-recurring", ".task-due", ".task-title", ".task-menu-btn")
    before = {sel: box_of(weekly.locator(sel)) for sel in shown}
    weekly.locator(".task-title").hover()
    expect(weekly.locator(".task-skip-btn")).to_be_visible()
    for sel, box in before.items():
        after = box_of(weekly.locator(sel))
        assert abs(after["x"] - box["x"]) < 1 and abs(after["y"] - box["y"]) < 1, sel
    boxes = [box_of(weekly.locator(sel)) for sel in
             (".task-menu-btn", ".task-skip-btn", ".task-start-info.task-date-empty", ".task-recurring", ".task-due")]
    assert all(l["x"] + l["width"] <= r["x"] + 1 for l, r in zip(boxes, boxes[1:]))    # left to right
    dots, title = box_of(weekly.locator(".task-menu-btn svg")), box_of(weekly.locator(".task-title"))
    assert abs((dots["y"] + dots["height"] / 2) - (title["y"] + title["height"] / 2)) < 1.5   # ⋯ on the line's centre


def test_a_dragged_task_does_not_expand(page, wiki):
    # Regression: the press that starts a drag selected the card and so
    # expanded it (the whole title wrapped) as it was dragged, and the
    # card expanded before collapsed 400ms in, under the pointer. The press
    # now expands on release, and nothing closes while a drag lasts.
    page.set_viewport_size({"width": 1000, "height": 1200})
    _expand_setup(page)
    passport, plain = card(page, LONG), card(page, "Plain")
    one_line = box_of(passport)["height"]
    passport.locator(".task-content").click()                           # expanded, selected
    expect(passport).to_have_class(EXPANDED)
    # Press Plain (on top) and drag it below the passport.
    assert _open_titles(page) == ["Plain", "Short with notes", LONG]
    start, target = box_of(plain.locator(".task-content")), box_of(passport)
    page.mouse.move(start["x"] + 10, start["y"] + start["height"] / 2)
    page.mouse.down()
    for i in range(1, 6):
        page.mouse.move(start["x"] + 10, start["y"] + (target["y"] + target["height"] * 0.75 - start["y"]) * i / 5, steps=2)
    expect(plain).to_have_class(re.compile(r"\btask-dragging\b"))
    page.wait_for_timeout(600)                                          # past the collapse's wait
    expect(passport).to_have_class(EXPANDED)                            # nothing moved mid-drag
    page.mouse.up()
    wait_until(page, lambda: _open_titles(page) == ["Short with notes", LONG, "Plain"])
    expect(card(page, "Plain")).to_have_class(re.compile(r"\btask-selected\b"))
    expect(page.locator(".task-expanded")).to_have_count(0)
    # The long one, dragged, stays a line too; a click still expands it.
    _drop(card(page, LONG), card(page, "Short with notes"), "before")
    wait_until(page, lambda: _open_titles(page) == [LONG, "Short with notes", "Plain"])
    expect(card(page, LONG)).to_have_class(re.compile(r"\btask-selected\b"))
    expect(card(page, LONG)).not_to_have_class(EXPANDED)
    assert abs(box_of(card(page, LONG))["height"] - one_line) < 2
    card(page, LONG).locator(".task-content").click()
    expect(card(page, LONG)).to_have_class(EXPANDED)


def test_expanded_task_keeps_its_line(page, wiki):
    # Expanding keeps the first line as it is (signs and dates don't move);
    # the title wraps instead of being cut off, the notes open below.
    page.request.post("/api/tasks", data={"title": "Renew the passport before the trip to Lisbon in spring next year, with new photos from the shop on Main Street and the form",
                                          "tags": "admin", "due_date": "2026-11-15", "description": "At the shop."})
    page.set_viewport_size({"width": 800, "height": 800})
    page.goto("/tasks?view=open&group=none")
    item = page.locator(".task-item").first
    item.locator(".task-content").hover()   # as when clicking it: hover shows the empty 📅 too
    before = {sel: box_of(item.locator(sel).first) for sel in (".task-has-notes", ".task-due")}
    title = item.locator(".task-content")
    text_wider = "el => { const r = document.createRange(); r.selectNodeContents(el); return r.getBoundingClientRect().width > el.clientWidth + 1; }"
    assert title.evaluate(text_wider)                                    # cut off in the line
    item.locator(".task-content").click()                            # select: expands
    expect(item).to_have_class(re.compile(r"\btask-expanded\b"))
    for sel, box in before.items():
        after = box_of(item.locator(sel).first)
        assert abs(after["x"] - box["x"]) < 1 and abs(after["y"] - box["y"]) < 3, sel
    assert not title.evaluate(text_wider)                                # the whole title, wrapped
    expect(item.locator(".task-desc")).to_be_hidden()                    # not the notes
    page.keyboard.press("ArrowRight")                                    # they open below
    for sel, box in before.items():
        after = box_of(item.locator(sel).first)
        assert abs(after["x"] - box["x"]) < 1 and abs(after["y"] - box["y"]) < 3, sel
    desc = box_of(item.locator(".task-desc"))
    assert desc["y"] > box_of(title)["y"] + box_of(title)["height"] - 1


def test_open_task_sets_its_details_apart(page, wiki):
    # An open task's description is plain, each comment hangs on a bar down
    # its left, "Comments" says where the description ends, and the card ends with room
    # before its line.
    page.request.post("/api/tasks", data={"title": "Below"})          # the newest is on top
    tid = page.request.post("/api/tasks", data={"title": "Renew passport", "description": "Photos first."}).json()["id"]
    page.request.post(f"/api/tasks/{tid}/comments", data={"text": "Form printed"})
    page.request.post("/api/tasks", data={"title": "Above"})
    page.goto("/tasks?view=open&group=none")
    passport = card(page, "Renew passport")
    open_details(page, "Renew passport")
    desc, comments = passport.locator(".task-desc"), passport.locator(".task-card-comments")
    # The description is plain; only a comment has a bar.
    for part in (desc, comments):
        expect(part).to_have_css("border-left-width", "0px")
        expect(part).to_have_css("border-top-width", "0px")
    expect(comments.locator(".task-card-comment")).to_have_css("border-left-width", "3px")
    label = comments.locator(".task-card-comments-label")
    expect(label).to_have_text("Comments")
    d, l, c = box_of(desc), box_of(label), box_of(comments.locator(".task-card-comment"))
    assert d["y"] + d["height"] < l["y"] < c["y"]
    assert box_of(passport)["y"] + box_of(passport)["height"] - (c["y"] + c["height"]) >= 8


@pytest.mark.task_dialog
def test_comments_are_the_edit_modals_last_section(page, wiki):
    # After every field of the task, under a line; Save and Cancel stay at
    # the dialog's bottom edge however many comments there are.
    tid = page.request.post("/api/tasks", data={"title": "Renew passport", "description": "Photos first."}).json()["id"]
    for i in range(30):
        page.request.post(f"/api/tasks/{tid}/comments", data={"text": f"Step {i}"})
    page.goto("/tasks?view=open&group=none")
    modal = open_edit(page, "Renew passport")
    order = modal.evaluate("""d => [...d.querySelectorAll('[name=description], [name=tags], [name=rec_type], [name=keep], .task-comments, .task-edit-actions')]
        .map(el => el.name || el.className.split(' ').pop())""")
    assert order == ["description", "tags", "keep", "rec_type", "task-comments", "task-edit-actions"]
    section = modal.locator(".task-comments")
    expect(section).to_have_css("border-top-width", "1px")
    # The line to write one looks like a field and opens the real one.
    line = modal.get_by_role("button", name="Write a comment…")
    box, desc = box_of(line), box_of(modal.locator("[name=description]"))
    assert abs(box["width"] - desc["width"]) < 2
    line.click()
    expect(task_comment(modal).locator).to_be_focused()
    task_comment(modal).press("Escape")
    # Every comment is in the dialog's own scroll, and Save stays in sight.
    expect(modal.locator(".task-comment-list > li")).to_have_count(30)
    assert modal.locator(".task-comment-list").evaluate("ul => ul.scrollHeight <= ul.clientHeight + 1")
    modal.locator(".task-comment-list > li").last.scroll_into_view_if_needed()
    save = modal.get_by_role("button", name="Save", exact=True)
    expect(save).to_be_in_viewport()
    modal.evaluate("d => d.scrollTo(0, 0)")
    expect(save).to_be_in_viewport()


@pytest.mark.task_dialog
def test_expanded_task_shows_its_latest_comments(page, wiki):
    tid = page.request.post("/api/tasks", data={"title": "Renew passport"}).json()["id"]
    for text in ("Photos done", "Form printed", "Appointment Tue", "Paid the fee"):
        page.request.post(f"/api/tasks/{tid}/comments", data={"text": text})
    page.goto("/tasks?view=open&group=none")
    passport = card(page, "Renew passport")
    expect(passport.locator(".task-card-comments")).to_be_hidden()   # the line: hidden too
    passport.locator(".task-comments-btn").click()                  # 💬 opens them on the line
    expect(page.locator(".task-edit-modal[open]")).to_have_count(0)
    comments = passport.locator(".task-card-comments p")
    expect(comments).to_have_count(3)                                # the latest 3, newest first
    expect(comments.first).to_contain_text("Paid the fee")
    expect(comments.last).to_contain_text("Form printed")
    passport.get_by_role("button", name="1 earlier…").click()       # the rest: in the modal
    expect(task_comment(page.locator(".task-edit-modal[open]")).locator).to_be_focused()


def test_line_on_a_phone_is_two_lines(new_page, wiki):
    # A phone's line is too short for title and dates: the title has the
    # first line (nearly the full width), tags and dates the second; a task
    # with neither stays one line. Rows stay finger-sized.
    from conftest import TOUCH_PHONE
    phone = new_page(**TOUCH_PHONE)
    _line_tasks(phone)
    phone.goto("/tasks?view=open&group=none")
    passport, plain = card(phone, "Renew passport"), card(phone, "Plain")
    row, title, due = (box_of(passport.locator(sel).first) for sel in (".task-content", ".task-content", ".task-due"))
    row = box_of(passport)
    assert title["width"] > row["width"] * 0.6
    assert due["y"] >= title["y"] + title["height"] - 1                  # dates on the second line
    assert 44 <= row["height"] < 64
    assert 44 <= box_of(plain)["height"] < 52                     # nothing for a second line


def test_empty_dates_show_on_hover_in_lines_too(page, wiki):
    # With a mouse the empty ⏰ / 📅 placeholders (to set a date) show on
    # hover.
    page.request.post("/api/tasks", data={"title": "No dates yet"})
    page.goto("/tasks?view=open&group=none")
    empty = card(page, "No dates yet").locator(".task-date-empty")
    page.mouse.move(0, 0)
    expect(empty.first).to_be_hidden()
    card(page, "No dates yet").hover()
    expect(empty).to_have_count(2)
    expect(empty.first).to_be_visible()
    expect(empty.last).to_be_visible()


def _list_rows(page):
    """Headings and task titles on the list, top to bottom."""
    return page.evaluate("""() => [...document.querySelectorAll('.tasks-list > li')].map(li =>
        li.classList.contains('task-item') ? li.querySelector('.task-title').textContent.trim()
        : '# ' + li.querySelector('span')?.textContent.trim())""")


def test_open_sorts_by_deadline_then_created_and_remembers_it(page, wiki):
    today_tabs(page)   # All tasks with a Today, opening on it
    soon = (date.today() + timedelta(days=2)).isoformat()
    later = (date.today() + timedelta(days=9)).isoformat()
    ids = [page.request.post("/api/tasks", data={"title": t, "due_date": d}).json()["id"]
           for t, d in (("Plain", None), ("Later due", later), ("Soon due", soon))]
    rank(page, ids)
    page.request.post("/api/tasks", data={"title": "Fresh"})
    page.goto("/tasks?view=open&group=none")
    sel = page.locator("select.tasks-sort")
    expect(sel).to_have_value("manual")
    sel.select_option("due")
    assert _list_rows(page) == ["# By deadline", "Soon due", "Later due",
                                "# No deadline", "Fresh", "Plain"]
    # Nothing drags in this order.
    expect(page.locator(".task-item[data-drag]")).to_have_count(0)
    sel.select_option("created")
    assert _list_rows(page) == ["# Newest first", "Fresh", "Soon due", "Later due", "Plain"]
    # Remembered on reload; Today keeps its own order.
    page.reload()
    expect(card(page, "Fresh")).to_be_visible()
    assert _list_rows(page)[0] == "# Newest first"
    open_tab(page, "focus")
    expect(sel).to_be_visible()
    expect(sel).to_have_value("manual")
    open_tab(page, "open")
    expect(sel).to_have_value("created")
    # o goes on to the manual order.
    page.keyboard.press("o")
    expect(sel).to_have_value("manual")
    assert _list_rows(page) == ["Fresh", "Plain", "Later due", "Soon due"]   # one list, a new task on top


def test_today_sorts_as_open_does_and_keeps_its_own_sort(page, wiki):
    """Today has the Order menu too: the manual order by default, which is
    dragged in; by deadline or newest first for reading. Its sort is its
    own, remembered apart from Open's."""
    today_tabs(page)   # All tasks with a Today, opening on it
    today = date.today().isoformat()
    soon = (date.today() + timedelta(days=2)).isoformat()
    ids = [page.request.post("/api/tasks", data={"title": t, "start_date": today, "due_date": d}).json()["id"]
           for t, d in (("Plain", None), ("Soon due", soon), ("Due today", today))]
    rank(page, ids)
    page.goto("/tasks?view=focus&group=none")
    sel = page.locator("select.tasks-sort")
    expect(sel).to_be_visible()
    expect(sel).to_have_value("manual")
    assert _list_rows(page) == ["Plain", "Soon due", "Due today"]
    expect(page.locator(".task-item[data-drag]")).to_have_count(3)
    page.keyboard.press("o")
    expect(sel).to_have_value("due")
    assert _list_rows(page) == ["# By deadline", "Due today", "Soon due", "# No deadline", "Plain"]
    # Nothing drags in a sort, and the keys say how to get back.
    expect(page.locator(".task-item[data-drag]")).to_have_count(0)
    card(page, "Plain").click()
    writes = []
    page.on("request", lambda r: writes.append(r.url) if r.method != "GET" else None)
    page.keyboard.press("Control+Shift+ArrowUp")
    expect(page.get_by_text("press o until Manual")).to_be_visible()
    page.wait_for_timeout(200)
    assert writes == []
    # Open keeps its own; Today's is remembered.
    open_tab(page, "open")
    expect(sel).to_have_value("manual")
    page.reload()
    open_tab(page, "focus")
    expect(sel).to_have_value("due")
    assert _list_rows(page)[0] == "# By deadline"
    # For this browser tab only: another tab starts in the manual order, which drags.
    other = page.context.new_page()
    other.goto("/tasks?view=focus&group=none")
    expect(other.locator("select.tasks-sort")).to_have_value("manual")
    expect(other.locator(".task-item[data-drag]")).to_have_count(3)
    other.close()
    sel.select_option("manual")
    assert _list_rows(page) == ["Plain", "Soon due", "Due today"]


def test_a_sort_shows_and_one_click_goes_back_to_the_manual_order(page, wiki):
    """A sort turns dragging off, so it is seen: the Order menu, an icon in
    the manual order, is marked and says by what while the tab is sorted,
    and its first entry goes back. Each tab has its own, as it has its own
    sort."""
    today_tabs(page)   # All tasks with a Today, opening on it
    today = date.today().isoformat()
    for t in ("Alpha", "Bravo"):
        page.request.post("/api/tasks", data={"title": t, "start_date": today})
    page.goto("/tasks?view=open&group=none")
    sel = page.locator("select.tasks-sort")
    words = lambda: sel.evaluate("el => getComputedStyle(el).color !== 'rgba(0, 0, 0, 0)'")
    expect(sel).to_have_value("manual")
    expect(sel).not_to_have_class(re.compile("tasks-sort--on"))
    expect(page.locator(".tasks-sort-reset")).to_have_count(0)
    # An icon: no wider than a button of one sign, its words not drawn but in its hover.
    icon = box_of(sel)["width"]
    assert icon <= 36 and not words()
    expect(sel).to_have_attribute("title", "Order (o): Manual, Due date or Created")
    plain = sel.evaluate("el => getComputedStyle(el).backgroundColor")
    sel.select_option("due")
    expect(sel).to_have_class(re.compile("tasks-sort--on"))
    assert sel.evaluate("el => getComputedStyle(el).backgroundColor") != plain
    assert box_of(sel)["width"] > icon + 20 and words()
    expect(page.locator(".task-item[data-drag]")).to_have_count(0)
    # Today is not sorted: an icon again.
    open_tab(page, "focus")
    expect(sel).to_have_value("manual")
    expect(sel).not_to_have_class(re.compile("tasks-sort--on"))
    # Marked after a reload too, and on the board.
    open_tab(page, "open")
    page.reload()
    expect(sel).to_have_class(re.compile("tasks-sort--on"))
    page.locator(".tasks-cut [data-group=day]").click()
    expect(sel).not_to_have_class(re.compile("tasks-sort--on"))   # Plan's sort is its own
    page.keyboard.press("o")
    expect(sel).to_have_class(re.compile("tasks-sort--on"))
    page.locator(".tasks-cut [data-group=none]").click()
    # Its first entry: the manual order, which drags, and the mark is gone.
    sel.select_option("manual")
    expect(sel).not_to_have_class(re.compile("tasks-sort--on"))
    assert box_of(sel)["width"] == icon
    expect(page.locator(".task-item[data-drag]")).to_have_count(2)
    page.reload()
    expect(sel).to_have_value("manual")
    expect(sel).not_to_have_class(re.compile("tasks-sort--on"))


def test_plan_sorts_each_section_and_keeps_its_own_sort(page, wiki):
    today = date.today().isoformat()
    soon = (date.today() + timedelta(days=2)).isoformat()
    later = (date.today() + timedelta(days=9)).isoformat()
    ids = [page.request.post("/api/tasks", data={"title": t, "start_date": today, "due_date": d}).json()["id"]
           for t, d in (("Old", later), ("Mid", None), ("New", soon))]
    rank(page, [ids[1], ids[0], ids[2]])
    page.goto("/tasks?view=open&group=day")
    expect(card(page, "New")).to_be_visible()
    sel = page.locator("select.tasks-sort")
    expect(sel).to_have_value("manual")
    assert _day_titles(page, today) == ["Mid", "Old", "New"]
    page.keyboard.press("o")
    expect(sel).to_have_value("due")
    assert _day_titles(page, today) == ["New", "Old", "Mid"]
    # Sorted, a day is not reorderable: no drop line, and keys only explain.
    expect(page.locator('.board-day-divider[data-ordered]')).to_have_count(0)
    # A card dragged over another lights that one up: a drop there is one on its day.
    card(page, "New").locator(".task-title").hover()
    page.mouse.down()
    over = box_of(card(page, "Mid"))
    page.mouse.move(over["x"] + 200, over["y"] + over["height"] * 0.7, steps=6)
    expect(card(page, "Mid")).to_have_class(re.compile(r"\btask-drag-over\b"))
    expect(page.locator(".task-drop-before, .task-drop-after")).to_have_count(0)
    page.mouse.up()
    expect(page.locator(".task-drag-over, .task-dragging")).to_have_count(0)
    page.keyboard.press("o")
    expect(sel).to_have_value("created")
    assert _day_titles(page, today) == ["New", "Mid", "Old"]
    # Open keeps its own sort, Plan's is remembered.
    open_tab(page, "open")
    expect(sel).to_have_value("manual")
    page.reload()
    open_tab(page, "plan")
    expect(sel).to_have_value("created")


def test_new_list_from_the_tasks_pages_menu(team15b_mate, page, wiki):
    # The Tasks page's ⋯ menu: New list… asks for a name, makes the list and
    # opens it; a name taken comes back saying so.
    page.request.post("/api/tasks", data={"title": "Milk", "tags": "shop"})
    page.goto("/tasks?view=open&group=none")
    page.locator(".page-header .page-menu-btn").click()
    menu = page.locator("#page-menu")
    # The page's one ⋯ menu: the view's settings and tabs, export and import, and New list…; a list's own actions aren't All tasks'.
    expect(menu.get_by_role("menuitem")).to_have_text(["List settings…", "Add a tab…", "Save as tab…", "New list…", "Export tasks", "Import tasks…"])
    menu.get_by_role("menuitem", name="New list…").click()
    dialog = page.locator("#list-new-dialog")
    expect(dialog).to_be_visible()
    name = page.locator("#list-new-input")
    expect(name).to_be_focused()
    name.fill("#Shop")
    space = page.locator("#list-new-for")                             # whose the list is: the main space's unless you say
    expect(space.locator("option")).to_have_text([say.members_see("The main space"), "Only you"])
    expect(space).to_have_value("")
    name.press("Enter")
    # The new list opens, pinned: a pill at once, after the Inbox. A pin is
    # a pill and no more: new tasks go to the Inbox as before, and the page
    # has nothing to say about it.
    page.wait_for_url(re.compile(r"/tasks\?list=shop$"))
    expect(page.locator(".page-header h1")).to_have_text("List: shop")
    expect(page.locator(".tasks-place .tasks-place-label")).to_have_text(["My tasks", "Inbox", "shop", "More"])
    expect(page.locator('.tasks-place[data-place="list:shop"]')).to_have_attribute("aria-current", "page")
    expect(page.locator('.tasks-place-pinned[data-place="list:shop"]')).to_have_count(1)
    expect(page.locator(".tasks-made-first")).to_have_count(0)
    # The Tasks link comes back to the view you are on: the new list.
    expect(page.locator(".sidebar .module-link[data-module=tasks]")).to_have_attribute("href", "/tasks?list=shop")
    page.goto("/tasks?list=shop&view=open&group=none")
    expect(page.locator(".task-item")).to_have_count(0)                # a tag of that name is a tag: the list starts empty
    assert '{"name": "shop", "owners": ["tester"], "tabs": [' in (wiki.root / layout.lists_file()).read_text()   # its set, Open alone
    assert not (wiki.root / "main/lists").exists()                          # a list is no page
    # On a list the menu has its actions too; the same name again is refused in the dialog.
    page.locator(".page-header .page-menu-btn").click()
    expect(menu.get_by_role("menuitem")).to_have_text(["List settings…", "Add a tab…", "Save as tab…", "New list…", "Rename…", "Unpin", "Follow list", "Delete…", "Export tasks", "Import tasks…"])
    menu.get_by_role("menuitem", name="New list…").click()
    name.fill("shop")
    page.locator("#list-new-submit").click()
    expect(dialog).to_be_visible()
    expect(dialog.locator(".rename-error")).to_contain_text("There is a list #shop already")
    expect(name).to_have_value("shop")
    assert "newlist_name=" not in page.url                            # gone from the address
    page.locator("#list-new-cancel").click()
    expect(dialog).to_be_hidden()


def test_rename_and_delete_list_dialogs(page, wiki):
    """Rename… on a list: its name everywhere; a name of another list is
    refused in the dialog. Delete…: its tasks go where the dialog says."""
    list_page(page, wiki, "main/shop", "# Shop\n\n[[tasks: list=shop]]\n")
    make_list(page, "hardware")
    page.request.post("/api/tasks", data={"title": "Milk", "list": "shop", "tags": ["shop"]})
    page.request.post("/api/tasks", data={"title": "Nails", "list": "hardware"})
    page.goto("/tasks?list=shop")
    dialog = page.locator("#list-rename-dialog")
    expect(dialog).to_be_hidden()
    page.locator(".page-header .page-menu-btn").click()             # the page's ⋯ menu
    page.locator("#list-rename-btn").click()
    expect(dialog).to_be_visible()
    expect(page.locator("#list-rename-input")).to_have_value("shop")
    expect(page.locator("#list-rename-input")).to_be_focused()

    page.locator("#list-rename-input").fill("hardware")
    page.locator("#list-rename-submit").click()
    expect(dialog).to_be_visible()   # back, saying why
    expect(dialog).to_contain_text("There is a list #hardware already")
    expect(page.locator("#list-rename-input")).to_have_value("hardware")
    expect(page).not_to_have_url(re.compile("rename_name"))
    page.locator("#list-rename-input").fill("food")
    page.locator("#list-rename-submit").click()
    page.wait_for_url("**/tasks?list=food")
    expect(page.locator(".page-header h1")).to_have_text("List: food")
    open_tab(page, "open")
    expect(card(page, "Milk")).to_be_visible()
    assert "list=food" in (wiki.root / "main/shop.md").read_text()
    assert task_by_title(page, "Milk")["tags"] == ["shop"]            # the tag of the old name is a tag

    # Delete…: the list goes, its tasks into the list chosen.
    page.locator(".page-header .page-menu-btn").click()
    page.locator("#list-delete-btn").click()
    delete = page.locator("#list-delete-dialog")
    expect(delete).to_be_visible()
    # A shared list's tasks stay shared: #general first, no Inbox (Deleting
    # a list in docs/spec/tasks.md).
    expect(delete.locator("#list-delete-to option")).to_have_text(["#general", "#hardware"])
    expect(delete.locator("label", has=page.locator("#list-delete-close"))).to_have_text("Close its open task as won't do")
    expect(delete.locator("#list-delete-close")).not_to_be_checked()
    delete.locator("#list-delete-to").select_option("hardware")
    delete.locator("#list-delete-submit").click()
    page.wait_for_url("**/tasks?list=hardware")
    open_tab(page, "open")
    expect(card(page, "Milk")).to_be_visible()
    expect(card(page, "Nails")).to_be_visible()
    expect(page.locator('.tasks-place[data-place="list:food"]')).to_have_count(0)
    # The page that showed it says so, and offers to make it again.
    page.goto("/page/main/shop")
    expect(page.locator(".tasks-no-list")).to_contain_text("There is no list #food.")
    expect(page.locator(".tasks-app")).to_have_count(0)
    page.locator(".tasks-no-list button").click()
    page.wait_for_url(re.compile(r"/tasks\?list=food$"))            # made, and pinned
    expect(page.locator('.tasks-place-pinned[data-place="list:food"]')).to_have_count(1)
    page.goto("/page/main/shop")
    expect(page.locator(".tasks-app")).to_have_count(1)


def test_pin_and_move_first_from_a_lists_menu(team15b_mate, page, wiki):
    """A list's ⋯ menu pins it for you, moves its pill first, unpins it. A
    pin is a pill and no more: it says nothing about where a new task goes."""
    for name in ("shop", "work"):
        make_list(page, name)
    page.goto("/tasks?list=shop")
    menu = page.locator("#page-menu")
    tasks = page.locator(".sidebar .module-link[data-module=tasks]")
    expect(tasks).to_have_attribute("href", "/tasks?list=shop")   # the view shown, pinned or not
    page.locator(".page-header .page-menu-btn").click()
    menu.get_by_role("menuitem", name="Pin").click()
    page.wait_for_url("**/tasks?list=shop")
    expect(page.locator('.tasks-place-pinned[data-place="list:shop"]')).to_have_count(1)
    expect(tasks).to_have_attribute("href", "/tasks?list=shop")
    page.goto("/tasks?list=work")
    page.locator(".page-header .page-menu-btn").click()
    menu.get_by_role("menuitem", name="Pin").click()
    page.wait_for_url("**/tasks?list=work")
    labels = page.locator(".tasks-place .tasks-place-label")
    expect(labels).to_have_text(["My tasks", "Inbox", "shop", "work", "More"])
    expect(page.locator(".tasks-place-first")).to_have_count(0)                    # no pill is marked as the first
    expect(page.locator('.tasks-place[data-place="list:shop"]')).to_have_attribute("title", "Pinned list shop")
    for attr in ("data-tasks-list", "data-tasks-tags"):
        assert page.locator("body").get_attribute(attr) is None
    # The menu has no Move first: the pills are put in order by dragging them
    # (the list switcher), which the route does here.
    page.locator(".page-header .page-menu-btn").click()
    expect(menu.get_by_role("menuitem")).to_have_text(["List settings…", "Add a tab…", "Save as tab…", "New list…", "Rename…", "Unpin", "Follow list", "Delete…", "Export tasks", "Import tasks…"])
    page.keyboard.press("Escape")
    assert page.request.post("/tasks/pin-list", form={"list": "work", "pin": "first"}).ok
    page.goto("/tasks?list=work")
    expect(labels).to_have_text(["My tasks", "Inbox", "work", "shop", "More"])
    # A new task still goes to the Inbox.
    page.keyboard.press("c")
    page.keyboard.press("t")
    expect(page.locator(".task-edit-modal[open] select[id^=task-edit-list]")).to_have_value("")
    page.keyboard.press("Escape")
    page.locator(".page-header .page-menu-btn").click()
    menu.get_by_role("menuitem", name="Unpin").click()
    page.wait_for_url("**/tasks?list=work")
    expect(labels).to_have_text(["My tasks", "Inbox", "shop", "work"])   # work is under More, which names it
    # The last pin goes as any other.
    page.goto("/tasks?list=shop")
    page.locator(".page-header .page-menu-btn").click()
    menu.get_by_role("menuitem", name="Unpin").click()
    page.wait_for_url("**/tasks?list=shop")
    expect(page.locator(".tasks-place-pinned")).to_have_count(0)
    expect(labels).to_have_text(["My tasks", "Inbox", "shop"])


def test_dragging_a_pill_reorders_the_pinned_lists(page, wiki):
    """A pinned list's pill dragged to another place in the row: the pins in
    that order, kept without the page loading again (the order is all a pin
    has)."""
    page.set_viewport_size(TABLET)   # the row of pills: the sidebar has no names there
    for name in ("a", "b", "c"):
        make_list(page, name, pin=True)
    make_list(page, "quiet")
    page.goto("/tasks")
    labels = page.locator(".tasks-places a.tasks-place .tasks-place-label")
    expect(labels).to_have_text(["My tasks", "Inbox", "a", "b", "c"])
    pill = lambda name: page.locator(f'.tasks-place[data-place="list:{name}"]')
    expect(pill("c")).to_have_attribute("draggable", "true")
    for fixed in ("mine", "inbox"):
        expect(page.locator(f'.tasks-place[data-place="{fixed}"]')).not_to_have_attribute("draggable", "true")
    loads = []
    page.on("framenavigated", lambda frame: loads.append(frame.url))
    with page.expect_response("**/tasks/pin-order") as saved:
        pill("c").drag_to(pill("a"), target_position={"x": 3, "y": 5})    # onto a's left half: before it
    assert saved.value.ok
    expect(labels).to_have_text(["My tasks", "Inbox", "c", "a", "b"])
    assert '"pinned": ["c", "a", "b"]' in own_tasks_file(wiki.root, "lists.json").read_text()   # tester's pins
    page.wait_for_timeout(300)
    assert loads == []                                                    # the page stayed
    # Onto the Inbox: no place for a list; the pills stay behind it.
    pill("b").drag_to(page.locator('.tasks-place[data-place="inbox"]'), target_position={"x": 3, "y": 5})
    expect(labels.nth(0)).to_have_text("My tasks")
    expect(labels.nth(1)).to_have_text("Inbox")
    page.reload()
    expect(labels.nth(1)).to_have_text("Inbox")
    # In sharing mode nobody reorders.
    page.context.add_cookies([{"name": "zone-sharing", "value": "1", "url": page.url}])
    page.reload()
    expect(pill("c")).not_to_have_attribute("draggable", "true")


def test_more_finds_a_list_by_name_and_marks_new_ones(page, wiki):
    """With many lists More has a field that filters them by name; a list
    this browser hasn't shown before is marked new until More is opened."""
    page.set_viewport_size(TABLET)   # the row of pills: the sidebar has no names there
    for i in range(8):
        make_list(page, f"list{i}")
    make_list(page, "garden")
    page.goto("/tasks")
    more = page.locator(".lists-more")
    summary = more.locator("summary")
    expect(summary).not_to_have_class(re.compile("has-new"))            # a first visit knows them all
    summary.click()
    field = more.locator(".lists-more-filter")
    expect(field).to_be_focused()
    expect(more.locator(".lists-more-item:visible")).to_have_count(10)
    field.fill("GAR")
    expect(more.locator(".lists-more-item:visible")).to_have_text(["garden", "All tasks"])
    field.press("Enter")
    page.wait_for_url(re.compile(r"/tasks\?list=garden$"))
    # A list made since (by someone else, or an assistant: one made here is a pill).
    make_list(page, "fresh")
    page.reload()
    summary = page.locator(".lists-more summary")
    expect(summary).to_have_class(re.compile("has-new"))
    summary.click()
    expect(page.locator(".lists-more-item:has(.lists-more-new) .lists-more-name")).to_have_text(["fresh"])
    expect(summary).not_to_have_class(re.compile("has-new"))
    page.reload()
    expect(page.locator(".lists-more summary")).not_to_have_class(re.compile("has-new"))
    expect(page.locator(".lists-more-new")).to_have_count(0)


def test_rename_tag_dialog(page, wiki):
    """Rename tag… on a tag's view: the tag everywhere; a name in use offers the merge, until edited."""
    wiki.write("main/shop", "# Shop\n\n[[tasks: tag=shop]]\n")
    page.request.post("/api/tasks", data={"title": "Milk", "tags": ["shop"]})
    page.request.post("/api/tasks", data={"title": "Nails", "tags": ["hardware"]})
    page.goto("/tasks?tag=shop")
    dialog = page.locator("#tag-rename-dialog")
    expect(dialog).to_be_hidden()
    page.locator(".page-header .page-menu-btn").click()
    page.locator("#tag-rename-btn").click()
    expect(dialog).to_be_visible()
    expect(page.locator("#tag-rename-input")).to_have_value("shop")

    page.locator("#tag-rename-input").fill("hardware")
    page.locator("#tag-rename-submit").click()
    expect(dialog).to_be_visible()   # back, asking
    expect(dialog).to_contain_text("already in use")
    expect(page.locator("#tag-rename-submit")).to_have_text("Merge")
    expect(page).not_to_have_url(re.compile("rename_name"))
    page.locator("#tag-rename-input").fill("food")
    expect(page.locator("#tag-rename-submit")).to_have_text("Rename")   # another name: no merge

    page.locator("#tag-rename-submit").click()
    page.wait_for_url("**/tasks?tag=food")
    open_tab(page, "open")
    expect(card(page, "Milk")).to_be_visible()
    expect(card(page, "Nails")).to_have_count(0)
    assert "tag=food" in (wiki.root / "main/shop.md").read_text()


def test_settings_dialog_changes_the_lists_settings_and_the_pages(team15b_mate, page, wiki):
    """List settings… in the toolbar's ⋯ menu: the tags of a new task are
    the list's own, kept with the list; the tab and the grouping a page
    opens it with are the page's, written into its [[tasks: …]]; the pin
    is yours. Opens on offers the list's tabs in their order."""
    list_page(page, wiki, "main/shopping", "# Shopping\n\nBefore.\n\n[[tasks: list=shop keep=1]]\n\nAfter.\n")
    page.request.post("/api/tasks", data={"title": "Milk", "list": "shop"})
    was = list_tabs_e_shared(page)
    tabs = [{"name": "To buy", "open": "1"}, {"name": "Cart", "filter": "#cart"}]
    assert page.request.post("/api/tasks/settings", data={"list": "shop", "tabs": tabs, "was_tabs": was}).ok
    registry = wiki.root / layout.lists_file()
    page.goto("/page/main/shopping")
    # A list with no Opens on opens on its leftmost tab.
    expect(page.locator("#tasks-tabs [aria-selected='true']")).to_have_text(["To buy"])
    open_list_settings(page)
    dialog = page.locator("#task-settings-modal")
    expect(dialog).to_be_visible()
    # It opens with what the list and the page say.
    expect(dialog.locator("[name=view] option")).to_have_text(["Default", "To buy", "Cart"])
    expect(dialog.locator("[name=view]")).to_have_value("")
    expect(dialog.locator("[name=group]")).to_have_value("day")
    expect(dialog.locator("[name=keep]")).to_be_checked()   # shown: the list makes keep tasks
    expect(dialog.locator("[name=list]")).to_have_count(0)   # which list it shows is the page's to say
    expect(dialog.locator(".task-settings-pin")).to_have_count(0)      # a list is pinned in its ⋯ menu, not here
    expect(dialog.locator(".task-settings-where")).to_contain_text("The list’s settings hold wherever it shows")
    # What is rarely changed shows only when set, so the line under the
    # fields offers each.
    for name in ("tag", "new", "noshare", "homeout"):
        expect(dialog.locator(f"[name={name}]")).to_be_hidden()
    more = dialog.locator(".task-add-field:visible")
    expect(more).to_have_text(["Tags of a new task", "Filter by tag", "Filter by person", "Hide when sharing"])
    more.filter(has_text="Tags of a new task").click()
    expect(dialog.locator("[name=new]")).to_be_focused()
    expect(dialog.locator(".task-add-field:visible")).to_have_text(["Filter by tag", "Filter by person", "Hide when sharing"])
    # The app's shortcuts leave the dialog's typing alone.
    dialog.locator("[name=view]").select_option("Cart")      # not the list's leftmost tab: written
    dialog.locator("[name=group]").select_option("none")
    dialog.locator("[name=new]").fill("weekly, fresh")
    with page.expect_navigation():
        dialog.get_by_role("button", name="Save").click()
    # The list's own to the registry; the tab and the grouping, the page's, into its embed.
    assert '"new": "weekly,fresh"' in registry.read_text()
    assert wiki.read("main/shopping") == "# Shopping\n\nBefore.\n\n[[tasks: list=shop keep=1 view=Cart group=none]]\n\nAfter.\n"
    # The page opens as set: on Cart, as one list.
    expect(page.locator("#tasks-tabs [aria-selected='true']")).to_have_text(["Cart"])
    expect(page.locator(".tasks-cut [data-group=day]")).to_have_attribute("aria-pressed", "false")

    # Saving without a change writes nothing; one change leaves the rest.
    open_list_settings(page)
    expect(dialog.locator("[name=view]")).to_have_value("Cart")
    expect(dialog.locator("[name=new]")).to_have_value("weekly,fresh")
    before = registry.read_text(), wiki.read("main/shopping")
    dialog.get_by_role("button", name="Save").click()
    expect(dialog).to_be_hidden()
    assert (registry.read_text(), wiki.read("main/shopping")) == before
    open_list_settings(page)
    dialog.locator("[name=group]").select_option("day")
    # (The list is pinned meanwhile, as its ⋯ menu's Pin does: no setting of this dialog.)
    assert page.request.post("/tasks/pin-list", form={"list": "shop", "pin": "1"}, max_redirects=0).status == 302   # no visit
    with page.expect_navigation():
        dialog.get_by_role("button", name="Save").click()
    assert '"pinned": ["shop"]' in own_tasks_file(wiki.root, "lists.json").read_text()   # tester's pins
    assert wiki.read("main/shopping") == "# Shopping\n\nBefore.\n\n[[tasks: list=shop keep=1 view=Cart group=day]]\n\nAfter.\n"   # no pin=: the pin is no param of a page
    before = registry.read_text(), wiki.read("main/shopping")

    # The list on /tasks has the same settings; there the tab is the list's own.
    page.goto("/tasks?list=shop")
    open_list_settings(page)
    expect(dialog.locator(".task-settings-where")).to_contain_text("For this list, for everyone")
    expect(dialog.locator(".task-add-field:visible")).to_have_text(["Hide when sharing"])    # no page here: no filter
    expect(dialog.locator("[name=view]")).to_have_value("")     # the list's own: none, its leftmost tab
    dialog.locator("[name=view]").select_option("Cart")
    assert page.request.post("/tasks/pin-list", form={"list": "shop", "pin": "0"}).ok     # unpinned
    with page.expect_navigation():
        dialog.get_by_role("button", name="Save").click()
    assert '"view": "Cart"' in registry.read_text()
    assert '"pinned": []' in own_tasks_file(wiki.root, "lists.json").read_text()   # tester's pins
    assert wiki.read("main/shopping") == before[1]                        # the page keeps its own tab
    # /tasks?list=shop opens on the list's own tab, Cart.
    expect(page.locator("#tasks-tabs [aria-selected='true']")).to_have_text(["Cart"])
    expect(page.locator(".tasks-place-pinned")).to_have_count(0)


def test_plan_default_and_all_tasks_settings(page, wiki):
    """group=none: Open is one list on a fresh load; a flip of the switch lasts
    for the browser tab. All tasks keeps its settings in the lists' registry."""
    today_tabs(page, opens_on="")
    page.request.post("/api/tasks", data={"title": "Some task"})
    wiki.write("main/tasks", "# Tasks\n\n[[tasks: group=none]]\n")
    page.goto("/page/main/tasks")
    plan = page.locator(".tasks-cut [data-group=day]")
    as_list = page.locator(".tasks-cut [data-group=none]")
    expect(page.locator("#tasks-tabs [aria-selected='true']")).to_have_text(["Open"])   # the leftmost tab
    expect(plan).to_have_attribute("aria-pressed", "false")
    plan.click()
    expect(plan).to_have_attribute("aria-pressed", "true")
    page.locator("#tasks-tabs [data-tab='0']").click()
    page.locator("#tasks-tabs [data-view='open']").click()
    expect(plan).to_have_attribute("aria-pressed", "true")
    # A new browser tab starts at the default again.
    other = page.context.new_page()
    other.goto("/page/main/tasks")
    expect(other.locator("#tasks-tabs [aria-selected='true']")).to_have_text(["Open"])
    expect(other.locator(".tasks-cut [data-group=day]")).to_have_attribute("aria-pressed", "false")
    other.close()

    page.goto("/tasks")
    open_list_settings(page)
    dialog = page.locator("#task-settings-modal")
    # No pin and no filter there, nor offered; nor tab names and a limit,
    # which are each tab's (js/taskeditabs.js).
    expect(dialog.locator(".task-settings-pin")).to_be_hidden()
    expect(dialog.locator(".task-add-field:visible")).to_have_text(["Tags of a new task"])
    dialog.locator(".task-add-field", has_text="Tags of a new task").click()
    expect(dialog.locator("[name=new]")).to_be_visible()
    expect(dialog.locator("[name=tag]")).to_be_hidden()
    expect(dialog.locator("[name=view]")).to_have_value("")    # none set: the leftmost tab, Open
    dialog.locator("[name=group]").select_option("none")
    with page.expect_navigation():
        dialog.get_by_role("button", name="Save").click()
    assert '"all": {"group": "none"}' in (wiki.root / layout.lists_file()).read_text()
    expect(page.locator("#tasks-tabs [aria-selected='true']")).to_have_text(["Open"])
    expect(plan).to_have_attribute("aria-pressed", "false")


def test_settings_are_in_the_more_menu_on_a_phone(new_page, wiki):
    """List settings… is the first item of the ⋯ menu, on a phone as
    anywhere: the toolbar has no button of its own for it."""
    from conftest import TOUCH_PHONE
    phone = new_page(**TOUCH_PHONE)
    list_page(phone, wiki, "main/shopping", "# Shopping\n\n[[tasks: list=shop]]\n")
    phone.goto("/page/main/shopping")
    expect(phone.locator("#task-settings-btn")).to_have_count(0)
    more_menu(phone)
    expect(phone.get_by_role("menuitem")).to_have_text(["List settings…", "Add a tab…", "Save as tab…", "Export tasks", "Import tasks…"])
    phone.get_by_role("menuitem", name="List settings…").click()
    dialog = phone.locator("#task-settings-modal")
    expect(dialog).to_be_visible()
    dialog.locator(".task-add-field", has_text="Tags of a new task").tap()
    dialog.locator("[name=new]").fill("food")
    with phone.expect_navigation():
        dialog.get_by_role("button", name="Save").click()
    assert '{"name": "shop", "new": "food", "owners": ["tester"], "tabs": [' in (wiki.root / layout.lists_file()).read_text()
    assert "[[tasks: list=shop]]" in wiki.read("main/shopping")


def test_export_and_import_a_lists_tasks(page, wiki, tmp_path):
    """The list's ⋯ menu: Export saves the list's tasks as a
    file, Import… adds a file's tasks to the list it is opened in, asking for
    a tag of your own once the file is picked."""
    list_page(page, wiki, "main/shopping", "# Shopping\n\n[[tasks: list=shop view=open group=none]]\n")
    list_page(page, wiki, "main/food", "# Food\n\n[[tasks: list=food view=open group=none]]\n")
    page.request.post("/api/tasks", data={"title": "Milk", "list": "shop"})
    page.request.post("/api/tasks", data={"title": "Report", "tags": ["shop"]})     # a tag of that name: not the list's
    page.goto("/page/main/shopping")
    more = page.locator("#task-more-btn")
    dialog = page.locator("#task-import-modal")

    def pick(file):
        more.click()
        with page.expect_file_chooser() as chooser:
            page.get_by_role("menuitem", name="Import tasks…").click()
        chooser.value.set_files(file)

    more.click()
    expect(page.get_by_role("menuitem")).to_have_text(["List settings…", "Add a tab…", "Save as tab…", "Export tasks", "Import tasks…"])
    with page.expect_download() as got:
        page.get_by_role("menuitem", name="Export tasks").click()
    assert re.fullmatch(r"zone-tasks-shop-\d{4}-\d\d-\d\d\.json", got.value.suggested_filename)
    saved = tmp_path / "shop.json"
    got.value.save_as(saved)
    assert '"Milk"' in saved.read_text() and "Report" not in saved.read_text()
    # The settings dialog has none of it.
    open_list_settings(page)
    expect(page.locator("#task-settings-modal")).not_to_contain_text("Export")
    page.keyboard.press("Escape")

    # Here already: nothing to import.
    pick(saved)
    expect(dialog).to_contain_text("Import 1 task from “shop.json”")
    expect(page.locator("#task-import-where")).to_be_hidden()     # they go into this list
    dialog.get_by_role("button", name="Import").click()
    expect(page.locator(".task-undo-toast")).to_have_text("Nothing imported: the tasks are already here.")
    expect(dialog).to_be_hidden()
    # Into another list, once the task is gone from this one: it goes into that list.
    page.request.delete(f"/api/tasks/{task_by_title(page, 'Milk')['id']}")
    page.goto("/page/main/food")
    expect(page.locator("#tasks-list .task-item")).to_have_count(0)
    # Files under its id in another space's folder: left out, and not said to be here.
    left = wiki.root / layout.task_upload("~/tester/home", json.loads(saved.read_text())["tasks"][0]["id"], "x.png")
    left.parent.mkdir(parents=True)
    left.write_bytes(b"x")
    pick(saved)
    dialog.get_by_role("button", name="Import").click()
    expect(page.locator(".task-undo-toast").last).to_have_text("Nothing imported: 1 was left out: files under its id may be elsewhere in the wiki.")
    left.unlink()
    pick(saved)
    # Cancel imports nothing.
    dialog.get_by_role("button", name="Cancel").click()
    expect(dialog).to_be_hidden()
    assert "Milk" not in [t["title"] for t in page.request.get("/api/tasks").json()]
    pick(saved)
    page.locator("#task-import-tag").fill("from anna")
    page.keyboard.press("Enter")
    expect(page.locator(".task-undo-toast").last).to_contain_text("Imported 1 task.")
    expect(dialog).to_be_hidden()
    expect(page.locator("#tasks-list .task-item")).to_have_count(1)
    assert (task_by_title(page, "Milk")["list"], task_by_title(page, "Milk")["tags"]) == ("food", ["from-anna"])
    # Undo takes the imported tasks out again; then without a tag of its own.
    page.locator(".task-undo-btn").click()
    expect(page.locator("#tasks-list .task-item")).to_have_count(0)
    assert "Milk" not in [t["title"] for t in page.request.get("/api/tasks").json()]
    pick(saved)
    expect(page.locator("#task-import-tag")).to_have_value("")
    dialog.get_by_role("button", name="Import").click()
    expect(page.locator("#tasks-list .task-item")).to_have_count(1)
    assert (task_by_title(page, "Milk")["list"], task_by_title(page, "Milk")["tags"]) == ("food", [])

    # A file that is no export says so, without asking for a tag.
    other = tmp_path / "notes.json"
    other.write_text('{"pages": []}')
    pick(other)
    expect(page.locator(".task-undo-toast").last).to_contain_text("exported from Zonewiki")
    expect(dialog).to_be_hidden()
    # One the server refuses says why in the dialog.
    other.write_text('[{"notes": "no title"}]')
    pick(other)
    dialog.get_by_role("button", name="Import").click()
    expect(page.locator("#task-import-error")).to_be_visible()
    expect(dialog).to_be_visible()

    # On My tasks the dialog says where the tasks go, and the notice what went to the Inbox.
    page.goto("/tasks?list=mine")
    other.write_text('[{"title": "Stray"}]')
    page.locator(".page-menu-btn").click()
    with page.expect_file_chooser() as chooser:
        page.get_by_role("menuitem", name="Import tasks…").click()
    chooser.value.set_files(other)
    expect(page.locator("#task-import-where")).to_have_text(
        "Each task goes into the list it names. If you have no such list here, it goes into your Inbox, tagged #imported.")
    dialog.get_by_role("button", name="Import").click()
    expect(page.locator(".task-undo-toast").last).to_contain_text(
        "Imported 1 task; 1 went to your Inbox, tagged #imported: private, assigned to no one.")
    assert task_by_title(page, "Stray")["private"] is True




def _many_tasks(wiki, n):
    """n open tasks in the wiki's file, Task 000 the oldest; Task 000 and
    Task 220 have a description in markdown."""
    tasks = [{"id": str(uuid.UUID(int=i + 1, version=4)), "title": f"Task {i:03d}",
              "description": "Some **bold** words" if i in (0, 220) else "",
              "created_at": f"2026-01-01T{i // 3600:02d}:{i // 60 % 60:02d}:{i % 60:02d}"} for i in range(n)]
    (wiki.root / layout.tasks()).mkdir(exist_ok=True)
    (wiki.root / layout.tasks_file()).write_text(json.dumps(tasks), encoding="utf-8")
    return tasks


def test_a_long_section_draws_its_top_and_shows_the_rest_on_request(page, wiki):
    """All tasks of a large wiki: a section draws its first 200 cards and a
    row that shows the rest; its count is of all, the filter searches all,
    and a task a link names is drawn."""
    tasks = _many_tasks(wiki, 230)
    page.goto("/tasks?view=open&group=none")
    expect(page.locator(".task-item")).to_have_count(200)
    more = page.locator("[data-draw-more]")
    expect(more).to_have_text("Show 30 more")
    expect(card(page, "Task 229")).to_be_visible()          # newest first
    expect(card(page, "Task 000")).to_have_count(0)
    # The filter finds what isn't drawn.
    filter_field(page).fill("Task 000")
    expect(card(page, "Task 000")).to_be_visible()
    expect(page.locator(".task-item")).to_have_count(1)
    filter_field(page).fill("")
    expect(page.locator(".task-item")).to_have_count(200)
    # The rest on request, and it stays through a redraw.
    more.click()
    expect(page.locator(".task-item")).to_have_count(230)
    expect(page.locator("[data-draw-more]")).to_have_count(0)
    filter_field(page).fill("x")
    filter_field(page).fill("")
    expect(page.locator(".task-item")).to_have_count(230)
    # A link to a task past the window: its section shows whole, the task selected.
    page.goto(f"/tasks?view=open&group=none&task={tasks[0]['id']}")
    expect(card(page, "Task 000")).to_be_visible()
    expect(card(page, "Task 000")).to_have_class(re.compile(r"\btask-selected\b|\bselected\b"))
    # The Plan board's sections too.
    page.goto("/tasks?view=open&group=day")
    expect(page.locator(".task-item")).to_have_count(200)
    expect(page.locator("[data-draw-more]")).to_have_text("Show 30 more")


def test_a_long_list_renders_a_description_when_it_is_opened(page, wiki):
    """Over 150 tasks, the page doesn't bring every description's HTML, and
    the list doesn't ask for them: a card's are fetched when its details are
    opened, and no card shows the markdown as plain text."""
    _many_tasks(wiki, 230)
    asked = []
    page.on("request", lambda r: asked.append(r.post_data_json) if r.url.endswith("/api/render-notes") else None)
    page.goto("/tasks?view=open&group=none")
    assert "tasks" not in json.loads(page.locator("script.tasks-initial").inner_text())    # the list asks for them
    row = card(page, "Task 220")
    expect(row).to_be_visible()
    expect(row.locator(".task-desc[data-lazy]")).to_have_count(1)
    assert not asked
    # Opened: fetched, and shown as a page shows it.
    row.locator(".task-has-notes").click()
    expect(row.locator(".task-desc strong")).to_have_text("bold")
    expect(row.locator(".task-desc")).to_be_visible()
    assert [(a["notes"], len(a["note_tasks"]), a["comments"]) for a in asked] == [(["Some **bold** words"], 1, [])]
    expect(page.get_by_text("**bold**")).to_have_count(0)
    # Closed and opened again: nothing asked twice.
    row.locator(".task-has-notes").click()
    row.locator(".task-has-notes").click()
    expect(row.locator(".task-desc strong")).to_be_visible()
    assert len(asked) == 1
    # A short list has its descriptions with it, as always.
    _many_tasks(wiki, 3)
    page.goto("/tasks?view=open&group=none")
    assert json.loads(page.locator("script.tasks-initial").inner_text())["notes"] == ["<p>Some <strong>bold</strong> words</p>\n"]
    expect(card(page, "Task 000").locator(".task-desc strong")).to_have_count(1)


def plus_e_list_tabs(page, tabs):
    """The list shop's own set saved as tabs (name, filter), Open first."""
    was = list_tabs_e_shared(page)
    set_ = [{"name": "Open", "open": "1"}] + [{"name": n, "filter": f} for n, f in tabs]
    assert page.request.post("/api/tasks/settings", data={"list": "shop", "tabs": set_, "was_tabs": was}).ok


def test_a_remembered_tab_doesnt_outlive_a_set_saved_elsewhere(page, wiki):
    """The tab chosen on the list's page is remembered by its place and
    its name: when the set is saved from somewhere else (a box on a page,
    here the route it posts to) so that another tab is in that place, the
    list opens as it would without the memory, not on that other tab."""
    make_list(page, "shop")
    plus_e_list_tabs(page, [("Alpha", "#a"), ("Beta", "#b")])
    page.goto("/tasks?list=shop")
    page.locator("#tasks-tabs [role=tab]", has_text="Beta").click()
    expect(page.locator("#tasks-tabs .active")).to_have_text(["Beta"])
    page.goto("/tasks?list=shop")
    expect(page.locator("#tasks-tabs .active")).to_have_text(["Beta"])
    plus_e_list_tabs(page, [("Beta", "#b"), ("Gamma", "#c")])
    page.goto("/tasks?list=shop")
    expect(page.locator("#tasks-tabs .active")).to_have_text(["Open"])


def test_a_remembered_grouping_keeps_to_its_tab(page, wiki):
    """A filter tab's grouping is remembered by its name, not its place:
    when a set saved elsewhere puts another tab where it was, that tab opens
    with its own grouping, and the tab chosen keeps its own where it went."""
    make_list(page, "shop")
    plus_e_list_tabs(page, [("Alpha", "#a"), ("Beta", "#b")])
    page.goto("/tasks?list=shop&view=Beta")
    cut = page.locator(".tasks-cut")
    cut.locator("[data-group=day]").click()
    expect(cut.locator("[data-group=day]")).to_have_attribute("aria-pressed", "true")
    plus_e_list_tabs(page, [("Alpha", "#a"), ("Gamma", "#c"), ("Beta", "#b")])
    page.goto("/tasks?list=shop&view=Gamma")
    expect(page.locator("#tasks-tabs .active")).to_have_text(["Gamma"])
    expect(cut.locator("[data-group=none]")).to_have_attribute("aria-pressed", "true")
    page.goto("/tasks?list=shop&view=Beta")
    expect(cut.locator("[data-group=day]")).to_have_attribute("aria-pressed", "true")


def test_a_remembered_sort_keeps_to_its_tab(page, wiki):
    """A filter tab's sort is remembered by its name, as its grouping is:
    when a set saved elsewhere puts another tab where it was, that tab opens
    in its own order, and the tab sorted keeps its sort where it went."""
    make_list(page, "shop")
    plus_e_list_tabs(page, [("Alpha", "#a"), ("Beta", "#b")])
    page.goto("/tasks?list=shop&view=Beta")
    sel = page.locator("select.tasks-sort")
    sel.select_option("due")
    plus_e_list_tabs(page, [("Alpha", "#a"), ("Gamma", "#c"), ("Beta", "#b")])
    page.goto("/tasks?list=shop&view=Gamma")
    expect(page.locator("#tasks-tabs .active")).to_have_text(["Gamma"])
    expect(sel).to_have_value("manual")
    page.goto("/tasks?list=shop&view=Beta")
    expect(sel).to_have_value("due")


def test_a_saved_order_shows_over_the_sort_chosen_before(page, wiki):
    """Edit… on a tab with an Order: the tab opens sorted as just saved,
    not by the sort picked on it before in this browser tab."""
    tabs_edit_mine(page)
    page.goto("/tasks?list=mine&view=Work")
    sel = page.locator("select.tasks-sort")
    sel.select_option("created")
    tabs_edit_menu(page, "Work").get_by_role("menuitem", name="Edit…").click()
    with page.expect_navigation():
        tabs_edit_save(page, sort="due")
    expect(page.locator("#tasks-tabs .active")).to_have_text(["Work"])
    expect(sel).to_have_value("due")


def test_a_saved_grouping_shows_over_the_one_chosen_on_a_tab_not_shown(page, wiki):
    """Edit… on a tab other than the one shown: it opens grouped as just
    saved, not as chosen on it before in this browser tab, and Open's
    choice is forgotten with it."""
    tabs_edit_mine(page)
    pressed = page.locator(".tasks-cut [aria-pressed=true]")
    page.goto("/tasks?list=mine&view=open")
    page.locator(".tasks-cut [data-group=none]").click()
    expect(pressed).to_have_attribute("data-group", "none")
    page.goto("/tasks?list=mine&view=Work")
    page.locator(".tasks-cut [data-group=day]").click()
    expect(pressed).to_have_attribute("data-group", "day")
    page.goto("/tasks?list=mine&view=Today")
    tabs_edit_menu(page, "Work").get_by_role("menuitem", name="Edit…").click()
    with page.expect_navigation():
        tabs_edit_save(page, group="list")
    expect(page.locator("#tasks-tabs .active")).to_have_text(["Work"])
    expect(pressed).to_have_attribute("data-group", "list")
    page.goto("/tasks?list=mine&view=open")
    expect(pressed).to_have_attribute("data-group", "day")


def test_a_box_of_a_list_opens_on_default_in_its_dialog(page, wiki):
    """A list= box with no view= of its own: its dialog's Opens on is
    Default, not the tab the list opens on, and choosing that tab writes it
    into the box."""
    make_list(page, "shop")
    plus_e_list_tabs(page, [("Alpha", "#a")])
    assert page.request.post("/api/tasks/settings", data={"list": "shop", "set": {"view": "Alpha"}}).ok
    list_page(page, wiki, "main/shopping", "# Shopping\n\n[[tasks: list=shop]]\n")
    page.goto("/page/main/shopping")
    open_list_settings(page)
    view = page.locator("#task-settings-modal [name=view]")
    expect(view).to_have_value("")
    view.select_option("Alpha")
    page.locator("#task-settings-modal").get_by_role("button", name="Save").click()
    wait_until(page, lambda: "view=Alpha" in (wiki.root / "main/shopping.md").read_text())


def test_on_a_phone_the_descriptions_bar_shows_where_it_scrolls(new_page, wiki):
    """The description's formatting bar, wider than a phone's dialog, shows
    where it scrolls as the editor's does (js/scrollhint.js): › over its
    end, on the dialog's colour, ‹ once scrolled; a tap keeps the field's
    focus."""
    page = new_page(**TOUCH_PHONE)
    page.goto("/tasks?view=open&group=none")
    page.locator("#task-add-btn").click()
    notes = task_notes(page.locator("#task-edit-modal"))
    notes.click()
    hint_scrolls(page, "#task-edit-format", notes.locator)
