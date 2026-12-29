"""A task list's filter: its button in the header, the field on a line of its
own while it is open, and the filter in words while it is closed (The header
in docs/spec/tasks.md)."""

import re

import pytest
from playwright.sync_api import expect

from conftest import TOUCH_PHONE, box_of, filter_field, make_list, page_fits, still, wait_until

FEW_TABS = [{"name": "Open", "open": "1"}, {"name": "Today", "filter": "by:today"}]
MANY_TABS = FEW_TABS + [{"name": f"Some tab {i}", "filter": f"#t{i}"} for i in range(1, 9)]
WHERE = {"tasks": "/tasks?view=open", "page": "/page/main/board?view=open"}


def filter_seed(page, wiki, tabs=FEW_TABS):
    for title, tags in (("Fix bug", "work"), ("Buy milk", "home"), ("Fix fence", "home,work")):
        assert page.request.post("/api/tasks", data={"title": title, "tags": tags}).ok
    # My tasks', and All tasks', which the Tasks page shows one person alone.
    assert page.request.post("/api/tasks/settings", data={"mine": True, "tabs": tabs, "was_tabs": FEW_TABS}).ok
    assert page.request.post("/api/tasks/settings", data={"all": True, "tabs": tabs, "was_tabs": FEW_TABS[:1]}).ok
    wiki.write("main/board", "# Board\n\n[[tasks: list=mine]]\n")


def filter_titles(page):
    return page.locator(".task-item .task-title")


def filter_button(page):
    return page.locator(".tasks-filter-btn")


def filter_line(page):
    """The filter in words, under the header."""
    return page.locator(".tasks-filter-line")


def filter_text(page):
    return page.locator(".tasks-filter-text")


def filter_rows(page):
    """How many lines the header's shown parts stand on, the filter's own line
    left out, and whether each is inside the header."""
    still(page)
    return page.locator(".tasks-header").evaluate("""h => {
        const parts = [...h.querySelectorAll('.view-tabs, .tasks-tabs-more, .tasks-cut, .tasks-toolbar > *')]
            .map(e => e.getBoundingClientRect()).filter(b => b.width);
        const own = h.getBoundingClientRect();
        return [new Set(parts.map(b => Math.round(b.top + b.height / 2))).size,
                parts.every(b => b.left >= own.left - 1 && b.right <= own.right + 1)];
    }""")


# ── One line ─────────────────────────────────────────────────────────────────

@pytest.mark.parametrize("tabs", [FEW_TABS, MANY_TABS], ids=["few", "many"])
def test_the_header_is_one_line_at_every_width(page, wiki, tabs):
    """Tabs, Flat/Plan, filter button, Order and New task on one line, on the
    Tasks page and in a wiki page, sorted too (the Order then says its name)."""
    filter_seed(page, wiki, tabs)
    for url in WHERE.values():
        page.goto(url)
        expect(page.locator(".tasks-cut")).to_be_visible()
        for order in ("manual", "due"):
            page.locator("select.tasks-sort").select_option(order)
            assert page.locator("#tasks-tabs [role=tab]").count() == len(tabs)
            for width in (1600, 1440, 1100, 900, 760, 660):
                page.set_viewport_size({"width": width, "height": 800})
                assert filter_rows(page) == [1, True], (url, order, width)


def test_the_filter_moves_nothing_in_the_header(page, wiki):
    """The header's line is the same with the field closed, open, typed in,
    and with the filter in words below; and the list begins at the same
    height under the field and under the words."""
    filter_seed(page, wiki)
    page.goto(WHERE["tasks"])
    top = "h => [...h.querySelectorAll('.view-tabs, .tasks-toolbar > *')].map(e => { const b = e.getBoundingClientRect(); return [b.x, b.y, b.width]; })"
    header, tasks = page.locator(".tasks-header"), page.locator("#tasks-list")
    still(page)
    before, closed = header.evaluate(top), box_of(tasks)["y"]
    field = filter_field(page)
    opened = box_of(tasks)["y"]
    assert header.evaluate(top) == before and opened > closed
    field.press_sequentially("fix")
    expect(filter_titles(page)).to_have_count(2)
    assert header.evaluate(top) == before and box_of(tasks)["y"] == opened
    field.press("Escape")
    expect(filter_line(page)).to_be_visible()
    assert header.evaluate(top) == before and box_of(tasks)["y"] == opened


# ── The button and the field ─────────────────────────────────────────────────

@pytest.mark.parametrize("where", WHERE)
def test_the_filter_button_opens_and_closes_the_field(page, wiki, where):
    filter_seed(page, wiki)
    page.goto(WHERE[where])
    button, field = filter_button(page), page.locator("#task-filter-search")
    expect(button).to_have_accessible_name("Filter")
    expect(button).to_have_attribute("title", "Filter (/)")
    expect(button).to_have_attribute("aria-expanded", "false")
    expect(page.locator("#" + button.get_attribute("aria-controls"))).to_be_hidden()
    expect(filter_line(page)).to_be_hidden()
    button.click()
    expect(field).to_be_focused()
    expect(button).to_have_attribute("aria-expanded", "true")
    expect(page.locator("#" + button.get_attribute("aria-controls"))).to_be_visible()
    button.click()
    expect(field).to_be_hidden()
    expect(button).to_have_attribute("aria-expanded", "false")
    expect(filter_line(page)).to_be_hidden()


def test_keys_open_the_field_and_esc_closes_it(page, wiki):
    filter_seed(page, wiki)
    page.goto(WHERE["tasks"])
    field = page.locator("#task-filter-search")
    page.keyboard.press("/")
    expect(field).to_be_focused()
    page.keyboard.press("Escape")
    expect(field).to_be_hidden()
    page.keyboard.press("#")
    expect(field).to_have_value("#")
    page.keyboard.type("wo")
    expect(page.locator(".wikilink-ac-item")).to_have_text(["#work"])
    page.keyboard.press("Escape")                 # the completion's
    expect(field).to_be_focused()
    page.keyboard.press("Escape")
    expect(field).to_be_hidden()
    expect(filter_text(page)).to_have_text("#wo")
    # The list has the keys again.
    page.keyboard.press("/")
    field.fill("milk")
    expect(filter_titles(page)).to_have_text(["Buy milk"])
    page.keyboard.press("Escape")
    page.keyboard.press("j")
    page.keyboard.press("Enter")
    expect(page.locator("#task-edit-title")).to_have_value("Buy milk")


def test_a_press_elsewhere_closes_the_field_and_lands(page, wiki):
    """The click that leaves the empty field chooses the task it was made on:
    the list moves up only once the press is over."""
    filter_seed(page, wiki)
    page.goto(WHERE["page"])
    field = filter_field(page)
    row = page.locator(".task-item").last
    box = box_of(row)
    page.mouse.move(box["x"] + box["width"] / 2, box["y"] + box["height"] / 2)
    page.mouse.down()
    expect(field).to_be_visible()
    page.mouse.up()
    expect(row).to_have_class(re.compile(r"\btask-selected\b"))
    expect(field).to_be_hidden()


def test_a_press_elsewhere_leaves_the_selection_of_a_field_focused_again(page, wiki):
    """The next key would else type beside the text instead of over it."""
    filter_seed(page, wiki)
    page.goto(WHERE["tasks"])
    field = filter_field(page)
    field.press_sequentially("milk")
    # In one go: the field is back before what the press left to do is done.
    field.evaluate("""async field => {
        document.dispatchEvent(new MouseEvent('mousedown'));
        field.blur();
        document.dispatchEvent(new MouseEvent('mouseup'));
        field.focus();
        field.select();
        await new Promise(done => setTimeout(done, 50));
    }""")
    page.keyboard.press("Delete")
    expect(field).to_have_value("", timeout=2000)


def test_the_field_stays_for_what_belongs_to_it(page, wiki):
    """Its completion, a chip and its ×, the clear button and the Save as tab
    dialog leave the field open."""
    filter_seed(page, wiki)
    page.goto(WHERE["tasks"])
    field = filter_field(page)
    field.press_sequentially("#ho")
    page.locator(".wikilink-ac-item", has_text="#home").click()
    chip = page.locator(".tasks-filter .tag-chip")
    expect(chip.locator(".tag-chip-label")).to_have_text(["#home"])
    expect(field).to_be_focused()
    chip.locator(".tag-chip-label").click()
    expect(field).to_be_focused()
    page.locator(".tasks-filter .chip-input-save").click()
    dialog = page.locator("#task-tab-modal")
    expect(dialog.locator("[name=name]")).to_be_focused()
    expect(field).to_be_visible()
    dialog.locator(".modal-label").first.click()
    dialog.get_by_role("button", name="Cancel").click()
    expect(field).to_be_focused()
    page.keyboard.type("x")                       # the caret is back too
    expect(field).to_have_value("x")
    page.keyboard.press("Backspace")
    chip.locator(".tag-chip-x").click()
    expect(chip).to_have_count(0)
    expect(field).to_be_focused()
    field.press_sequentially("milk")
    page.locator(".tasks-filter .chip-input-clear").click()
    expect(field).to_have_value("")
    expect(field).to_be_focused()


# ── The filter in words ──────────────────────────────────────────────────────

@pytest.mark.parametrize("where", WHERE)
def test_a_closed_field_says_the_filter_in_words(page, wiki, where):
    filter_seed(page, wiki)
    page.goto(WHERE[where])
    button, field, text = filter_button(page), page.locator("#task-filter-search"), filter_text(page)
    filter_field(page).press_sequentially("#work")
    page.keyboard.press("Enter")
    page.keyboard.type("fence")
    expect(filter_line(page)).to_be_hidden()
    page.locator("h1").first.click()
    expect(field).to_be_hidden()
    expect(text).to_have_text("#work fence")
    expect(text).to_have_attribute("title", "#work fence")
    expect(button).to_have_class(re.compile(r"\btasks-filter-on\b"))
    expect(filter_titles(page)).to_have_text(["Fix fence"])
    # A click on it edits it.
    text.click()
    expect(field).to_be_focused()
    expect(field).to_have_value("fence")
    expect(filter_line(page)).to_be_hidden()
    page.keyboard.press("Escape")
    # So does Enter, with a task selected too; its × clears.
    page.keyboard.press("j")
    text.focus()
    page.keyboard.press("Enter")
    expect(field).to_be_focused()
    expect(page.locator("#task-edit-modal")).to_be_hidden()
    page.keyboard.press("Escape")
    filter_line(page).get_by_role("button", name="Clear the filter").click()
    expect(filter_line(page)).to_be_hidden()
    expect(field).to_be_hidden()
    expect(button).not_to_have_class(re.compile(r"\btasks-filter-on\b"))
    expect(filter_titles(page)).to_have_count(3)


def test_a_long_filter_stays_one_line(page, wiki):
    filter_seed(page, wiki)
    page.goto(WHERE["page"])
    words = "a rather long filter " * 12
    filter_field(page).fill(words)
    page.keyboard.press("Escape")
    text = filter_text(page)
    expect(text).to_have_attribute("title", words.strip())
    assert text.evaluate("e => e.scrollWidth > e.clientWidth && getComputedStyle(e).textOverflow === 'ellipsis'")
    line, header, clear = box_of(filter_line(page)), box_of(page.locator(".tasks-header")), box_of(page.locator(".tasks-filter-clear"))
    assert line["height"] == 34
    assert clear["x"] + clear["width"] <= header["x"] + header["width"] + 1


@pytest.mark.parametrize("query,words,left", [
    ("tag=work", "#work", 2), ("search=milk", "milk", 1), ("tag=home&search=fix", "#home fix", 1)])
def test_a_filter_from_the_address_shows_in_words(page, wiki, query, words, left):
    """It shows the words and leaves the field closed, from the first time the
    tasks are drawn: they don't move after that."""
    filter_seed(page, wiki)
    page.add_init_script("""new MutationObserver(() => {
        const row = document.querySelector('.task-item');
        if (row && window.firstTop === undefined) requestAnimationFrame(() => { window.firstTop ??= document.querySelector('#tasks-list').offsetTop - document.querySelector('.tasks-header').offsetTop; });
    }).observe(document, { childList: true, subtree: true });""")
    page.goto(f"/tasks?view=open&group=none&{query}")
    expect(filter_text(page)).to_have_text(words)
    expect(page.locator("#task-filter-search")).to_be_hidden()
    expect(filter_titles(page)).to_have_count(left)
    still(page)
    assert page.evaluate("[window.firstTop]") == page.evaluate(
        "[document.querySelector('#tasks-list').offsetTop - document.querySelector('.tasks-header').offsetTop]")


def test_a_tabs_own_words_and_the_tasks_pages_list_are_not_said(page, wiki):
    """The marked tab says its words, the heading of /tasks its list's name;
    a box on a wiki page says its list on the line."""
    filter_seed(page, wiki)
    make_list(page, "shop")
    wiki.write("main/shop", "# Shop\n\n[[tasks: list=shop]]\n")
    page.goto("/tasks?view=today")
    expect(page.locator("#tasks-tabs .active")).to_have_text(["Today"])
    expect(filter_line(page)).to_be_hidden()
    page.goto("/tasks?list=shop&view=open")
    expect(page.locator(".tasks-app[data-loaded]")).to_be_visible()
    expect(filter_line(page)).to_be_hidden()
    page.goto("/page/main/shop?view=open")
    expect(filter_text(page)).to_have_text("shop")
    expect(filter_text(page)).to_have_accessible_name("Edit the filter. Set by the page: list shop")
    expect(page.locator(".tasks-filter-clear")).to_be_hidden()


@pytest.mark.parametrize("window", [{}, TOUCH_PHONE], ids=["wide", "phone"])
def test_a_pages_own_words_are_said_before_the_viewers(new_page, wiki, window):
    """What a page's tag= and assignee= narrow stands under the header while
    the field is closed, quieter than the viewer's words and without an ×;
    the button is marked for the viewer's alone."""
    page = new_page(**window)
    make_list(page, "shop")
    for title in ("Fix bug", "Fix fence"):
        assert page.request.post("/api/tasks", data={"title": title, "tags": "work", "list": "shop"}).ok
    wiki.write("main/work", "# Work\n\n[[tasks: assignee=none tag=work,work]]\n")   # named twice, said once
    page.goto("/page/main/work?view=open&group=none")
    text, clear = filter_text(page), page.locator(".tasks-filter-clear")
    marked = re.compile(r"\btasks-filter-on\b")

    def pages_alone():
        expect(filter_titles(page)).to_have_count(2)
        expect(text).to_have_text("#work @none")
        expect(text).to_have_accessible_name("Edit the filter. Set by the page: #work @none")
        expect(clear).to_be_hidden()
        expect(filter_button(page)).not_to_have_class(marked)

    pages_alone()
    # The list drawn anew between the press and the release: a click still.
    text.hover()
    page.mouse.down()
    text.evaluate("el => el.replaceChildren(...[...el.childNodes].map(n => n.cloneNode(true)))")
    page.mouse.up()
    expect(filter_line(page)).to_be_hidden()
    expect(page.locator(".tasks-filter .tag-chip-locked")).to_have_text(["#work", "@none"])
    filter_field(page).fill("fence  #work")
    page.keyboard.press("Escape")
    expect(filter_titles(page)).to_have_text(["Fix fence"])
    expect(text).to_have_text("#work @none fence")           # the page's word typed again narrows nothing
    expect(text).to_have_accessible_name("Edit the filter: fence. Set by the page: #work @none")
    expect(text).to_have_attribute("title", "fence. Set by the page: #work @none")
    expect(filter_button(page)).to_have_class(marked)
    colours = text.locator("span").evaluate_all("els => els.map(e => getComputedStyle(e).color)")
    assert len(set(colours)) == 2
    clear.click()
    pages_alone()


def test_the_second_list_of_a_page_has_a_field_of_its_own(page, wiki):
    filter_seed(page, wiki)
    wiki.write("main/two", "# Two\n\n[[tasks:]]\n\n[[tasks: tag=work]]\n")
    page.goto("/page/main/two?view=open&group=none")
    first, second = page.locator(".tasks-app").nth(0), page.locator(".tasks-app").nth(1)
    second.locator(".tasks-filter-btn").click()
    expect(second.locator(".tasks-filter input")).to_be_focused()
    expect(first.locator(".tasks-filter")).to_be_hidden()
    first.locator(".tasks-filter-btn").click()
    expect(first.locator(".tasks-filter input")).to_be_focused()
    expect(second.locator(".tasks-filter")).to_be_hidden()


# ── The phone ────────────────────────────────────────────────────────────────

def test_a_phones_filter_goes_by_the_same_rules(new_page, wiki):
    phone = new_page(**TOUCH_PHONE)
    filter_seed(phone, wiki)
    phone.goto(WHERE["page"])
    field, text = phone.locator("#task-filter-search"), filter_text(phone)
    filter_button(phone).tap()
    expect(field).to_be_focused()
    field.fill("fence")
    expect(filter_titles(phone)).to_have_text(["Fix fence"])
    phone.locator("h1").first.tap()
    expect(field).to_be_hidden()
    expect(text).to_have_text("fence")
    line = box_of(filter_line(phone))
    assert line["y"] >= max(box_of(phone.locator(sel))["y"] for sel in ("#tasks-tabs", ".tasks-cut", "#task-sort")) + 30
    assert box_of(phone.locator(".tasks-filter-clear"))["height"] >= 36
    text.tap()
    expect(field).to_be_focused()
    filter_button(phone).tap()
    expect(field).to_be_hidden()
    phone.locator(".tasks-filter-clear").tap()
    expect(filter_line(phone)).to_be_hidden()
    wait_until(phone, lambda: filter_titles(phone).count() == 3)
    assert page_fits(phone)
