"""On this page, as a menu (docs/spec/routes.md, On this page, as a menu): the
button where the right column doesn't show, on the view, in the editor and in
the manual, a phone's entry in the page's ⋯; the column opened over the page,
its keys, and what closes it."""

import re

import pytest
from playwright.sync_api import expect

from conftest import PHONE, TOUCH_PHONE, _new_page, box_of, list_page
from editor_driver import page_editor
from test_layout import large_text_browser  # noqa: F401 (a fixture)
from test_sharing import sharing_on
from tests import layout, settings

PARTS = "".join(f"## Part {i}\n\n" + "Text.\n\n" * 12 for i in range(1, 7))
LONG = f"# Long\n\nBeans.\n\n{PARTS}### Small print\n\nThe end.\n"
NARROW = {"width": 1100, "height": 700}


def _button(page):
    return page.get_by_role("button", name="On this page", exact=True)


def _menu(page):
    return page.locator(".rail.open")


def _open(page):
    _button(page).click()
    expect(_menu(page)).to_be_visible()


def _closed(page):
    expect(_menu(page)).to_have_count(0)
    expect(page.locator(".toc-btn")).to_have_attribute("aria-expanded", "false")
    expect(page.locator(".toc-backdrop")).to_be_hidden()


def _view(page, wiki, size=NARROW, slug="main/long", text=LONG, query=""):
    wiki.write(slug, text)
    page.set_viewport_size(size)
    page.goto(f"/page/{slug}{query}")


@pytest.mark.parametrize("url", ["/page/main/long", "/help/writing"])
def test_the_button_shows_where_the_column_does_not(page, wiki, url):
    _view(page, wiki)
    page.goto(url)
    for width in (641, 1024, 1259, 1260, 1700):
        page.set_viewport_size({"width": width, "height": 700})
        expect(page.locator(".rail-toc")).to_be_visible(visible=width >= 1260)
        expect(_button(page)).to_be_visible(visible=width < 1260)
        expect(_button(page)).to_have_count(int(width < 1260))
        if width < 1260:
            button, sheet = box_of(_button(page)), box_of(page.locator(".page-col"))
            assert button["y"] + button["height"] < sheet["y"], (width, button, sheet)
    page.set_viewport_size({"width": 1259, "height": 700})
    _open(page)
    page.set_viewport_size({"width": 1260, "height": 700})
    _closed(page)
    expect(page.locator(".rail-toc")).to_be_visible()


def test_the_button_goes_by_the_texts_size(large_text_browser, base_url, wiki):  # noqa: F811
    ctx, page = _new_page(large_text_browser, base_url)
    _view(page, wiki)
    for width in (1300, 2519, 2520):
        page.set_viewport_size({"width": width, "height": 900})
        expect(_button(page)).to_have_count(int(width < 2520))
        expect(page.locator(".rail-toc")).to_be_visible(visible=width >= 2520)
    ctx.close()


@pytest.mark.parametrize("path", ["page", "edit"])
def test_it_stays_in_the_window_at_a_large_text_size(large_text_browser, base_url, wiki, path):  # noqa: F811
    wiki.write("main/long", LONG)
    ctx, page = _new_page(large_text_browser, base_url)
    page.goto(f"/{path}/main/long")
    if path == "edit":
        page_editor(page)
    for width in (641, 1000):
        page.set_viewport_size({"width": width, "height": 900})
        _open(page)
        box = box_of(_menu(page))
        assert box["x"] >= 0 and box["x"] + box["width"] <= width, (width, box)
        page.keyboard.press("Escape")
    ctx.close()


@pytest.mark.parametrize("title", ["Long", "Allotment plan", "A long title of a plan for the beds along the wall"])
def test_a_page_from_uncommitted_changes_fits_a_phone(new_page, wiki, title):
    # It has no ⋯: On this page, Commit and ← Uncommitted are beside its
    # title, or on a line of their own under it.
    wiki.write("main/long", LONG.replace("# Long", f"# {title}"))
    phone = new_page(**TOUCH_PHONE)
    for width in (320, 360, 390):
        phone.set_viewport_size({"width": width, "height": 800})
        phone.goto("/page/main/long?from=uncommitted")
        expect(_button(phone)).to_be_visible()
        buttons = phone.locator(".page-header-actions .btn")
        expect(buttons).to_have_count(3)
        for i in range(3):
            box = box_of(buttons.nth(i))
            assert box["x"] >= 0 and box["x"] + box["width"] <= width, (width, i, box)
        assert phone.evaluate("document.documentElement.scrollWidth <= innerWidth"), width


@pytest.mark.parametrize("width", [641, 767, 768, 1024, 1259])
def test_the_top_row_keeps_the_buttons_room(page, wiki, width):
    # A deep path, the uncommitted count or the Sharing chip, the buttons:
    # each beside the next, all inside the window.
    slug = layout.own("tester", "allotment/beds-along-the-wall/a-very-long-folder-name/plan-of-the-year")
    _view(page, wiki, {"width": width, "height": 700}, slug, LONG.replace("# Long", "# " + "A long title of a plan " * 4))
    for last in ("#uncommitted-badge", ".top-sharing"):
        if last == ".top-sharing":   # sharing mode hides the count
            sharing_on(page)
        expect(page.locator(last)).to_be_visible()
        actions = page.locator(".page-header-actions")
        row = [box_of(t) for t in (page.locator(".breadcrumb"), page.locator(last), _button(page),
                                   actions.get_by_role("link", name="Edit"), actions.locator(".page-menu-btn"))]
        for a, b in zip(row, row[1:]):
            assert a["x"] + a["width"] <= b["x"] + .5, (last, row)
        assert abs(row[2]["x"] + row[2]["width"] + 8 - row[3]["x"]) < 1, row
        assert abs(row[2]["y"] - row[3]["y"]) < 1 and abs(row[2]["height"] - row[3]["height"]) < 1, row
        assert _button(page).evaluate("el => el.scrollWidth <= el.clientWidth")
        assert page.locator(".toc-word").evaluate("el => el.offsetWidth > 1") == (width >= 768)
        assert page.evaluate("document.documentElement.scrollWidth <= innerWidth")


def test_it_opens_under_the_button_on_the_section_being_read(page, wiki):
    wiki.write("main/other", "# Other\n\n[[long]]\n")
    _view(page, wiki)
    page.locator("#part-3").evaluate("el => el.scrollIntoView()")
    _button(page).evaluate("el => el.click()")
    menu = _menu(page)
    expect(menu.locator("a.active")).to_have_text("Part 3")
    expect(menu.locator("a.active")).to_be_focused()
    expect(menu.locator(".rail-toc a")).to_have_text([f"Part {i}" for i in range(1, 7)] + ["Small print"])
    expect(menu.locator(".rail-links")).to_be_hidden()
    expect(_button(page)).to_have_attribute("aria-expanded", "true")
    page.keyboard.press("Escape")
    _closed(page)
    page.evaluate("window.scrollTo(0, 0)")
    _open(page)
    button, box = box_of(_button(page)), box_of(menu)
    assert abs(box["x"] + box["width"] - button["x"] - button["width"]) < 1, (button, box)
    assert 0 <= box["y"] - button["y"] - button["height"] <= 6, (button, box)
    assert box["y"] + box["height"] <= 700
    # A long list scrolls in it, in a low window too.
    page.keyboard.press("Escape")
    page.set_viewport_size({"width": 1100, "height": 260})
    _open(page)
    box = box_of(menu)
    assert box["y"] >= 0 and box["y"] + box["height"] <= 260, box
    assert menu.locator(".rail-toc").evaluate("el => el.scrollHeight > el.clientHeight")


def test_its_keys(page, wiki):
    _view(page, wiki)
    links = page.locator(".rail-toc a")
    _open(page)
    expect(links.first).to_be_focused()
    page.keyboard.press("ArrowDown")
    expect(links.nth(1)).to_be_focused()
    page.keyboard.press("Tab")
    expect(links.nth(2)).to_be_focused()
    for _ in range(3):
        page.keyboard.press("ArrowUp")
    expect(links.last).to_be_focused()
    page.keyboard.press("Tab")                      # past the end: on from the button
    _closed(page)
    expect(page.locator(".page-top .btn-head")).to_be_focused()
    page.keyboard.press("Shift+Tab")
    expect(_button(page)).to_be_focused()
    page.keyboard.press("Enter")
    expect(links.first).to_be_focused()
    page.keyboard.press("Shift+Tab")
    _closed(page)
    expect(_button(page)).to_be_focused()
    page.keyboard.press("Enter")
    page.keyboard.press("ArrowDown")
    page.keyboard.press("Enter")                    # a choice
    _closed(page)
    expect(page).to_have_url(re.compile("#part-2$"))


def test_a_click_outside_closes_it_and_the_focus_goes_back(page, wiki):
    _view(page, wiki)
    _open(page)
    page.mouse.click(400, 600)
    _closed(page)
    expect(_button(page)).to_be_focused()
    _open(page)
    page.set_viewport_size({"width": 900, "height": 700})   # it would hang beside the button
    _closed(page)
    expect(_button(page)).to_be_focused()
    _open(page)
    page.evaluate("window.dispatchEvent(new PageTransitionEvent('pagehide', { persisted: true }))")
    _closed(page)


def test_esc_and_b_are_its_own_while_it_is_open(page, wiki):
    # Before the search highlights' Esc, and under it b opens no sidebar.
    _view(page, wiki, query="?hl=beans")
    bar = page.locator(".search-hl-bar")
    expect(bar).to_be_visible()
    _open(page)
    page.keyboard.press("b")
    expect(page.locator("html.nav-collapsed")).to_have_count(0)
    expect(_menu(page)).to_be_visible()
    page.keyboard.press("Escape")
    _closed(page)
    expect(bar).to_be_visible()
    page.keyboard.press("Escape")
    expect(bar).to_be_hidden()


@pytest.mark.parametrize("start", ["the key", "the entry"])
def test_a_presentation_closes_it(page, wiki, start):
    _view(page, wiki)
    _open(page)
    if start == "the key":
        page.keyboard.press("p")
    else:
        page.locator("#present-btn").evaluate("el => el.click()")
    slides = page.locator(".presentation-overlay")
    expect(slides).to_be_visible()
    _closed(page)
    page.keyboard.press("ArrowDown")
    expect(slides.locator(".slide-counter")).to_have_text(re.compile("^2 / "))
    page.keyboard.press("Space")                    # opens nothing under them
    _closed(page)
    page.keyboard.press("Escape")
    expect(slides).to_have_count(0)


def test_the_tasks_keys_do_nothing_under_it(page, wiki):
    page.set_viewport_size(NARROW)
    list_page(page, wiki, "main/shed", "# Shed\n\n## One\n\n## Two\n\n## Three\n\n[[tasks: list=work]]\n")
    page.goto("/page/main/shed")
    expect(page.locator(".tasks-app[data-ready]").first).to_be_visible()
    _open(page)
    page.keyboard.press("n")
    page.wait_for_timeout(300)
    expect(page.locator("dialog[open]")).to_have_count(0)
    expect(_menu(page)).to_be_visible()
    page.keyboard.press("Escape")
    page.keyboard.press("n")                        # theirs again
    expect(page.locator("dialog[open]")).to_have_count(1)


def test_a_links_card_does_not_stay_over_it(page, wiki):
    wiki.write("main/other", "# Other\n\nWhat the other page says.\n")
    _view(page, wiki, text=LONG.replace("Beans.", "[[other]]"))
    page.locator(".page-content a", has_text="other").first.hover()
    card = page.locator("#link-card")
    expect(card).to_be_visible()
    _button(page).evaluate("el => el.click()")      # the pointer stays on the link
    expect(_menu(page)).to_be_visible()
    expect(card).to_be_hidden()


def test_who_only_reads_has_the_button(page, new_page, wiki, monkeypatch):
    monkeypatch.setattr(settings, "ENV", {"ZONE_PUBLIC": "view"})
    _view(page, wiki)
    sharing_on(page)
    _open(page)
    expect(_menu(page).locator(".rail-toc a")).to_have_count(7)
    page.context.clear_cookies()
    page.goto("/page/main/long")
    expect(page.get_by_role("link", name="Edit", exact=True)).to_have_count(0)
    _open(page)
    expect(_menu(page).locator(".rail-toc a")).to_have_count(7)


def test_the_menu_of_a_wide_page_starts_with_what_shows(page, wiki):
    # The phone's entry is there, unseen: the focus passes over it.
    _view(page, wiki)
    page.locator(".page-top .page-menu-btn").click()
    expect(page.locator("#page-menu .toc-item")).to_be_hidden()
    expect(page.get_by_role("menuitem", name="Present")).to_be_focused()
    page.keyboard.press("ArrowUp")
    expect(page.get_by_role("menuitem", name="Delete…")).to_be_focused()


def test_a_page_with_few_headings_has_none(page, wiki):
    _view(page, wiki, PHONE, text="# Short\n\n## One\n\n## Two\n")
    page.locator(".page-menu-btn").click()
    expect(page.locator("#page-menu")).to_be_visible()
    expect(page.locator("#page-menu .toc-item")).to_be_hidden()
    page.set_viewport_size(NARROW)
    expect(_button(page)).to_have_count(0)


@pytest.mark.parametrize("path", ["page", "edit"])
def test_a_phones_entry_opens_it_as_a_sheet(new_page, wiki, path):
    wiki.write("main/long", LONG)
    phone = new_page(**TOUCH_PHONE)
    phone.goto(f"/{path}/main/long")
    if path == "edit":
        page_editor(phone)
    expect(_button(phone)).to_have_count(0)
    more = phone.locator(".page-menu-btn")
    more.click()
    entry = phone.get_by_role("menuitem").first
    expect(entry).to_have_text("On this page")
    entry.click()
    menu, size = _menu(phone), phone.viewport_size
    expect(phone.locator("#page-menu")).to_be_hidden()
    expect(menu.locator("a.active")).to_be_focused()
    box = box_of(menu)
    assert abs(box["x"]) < 1 and abs(box["width"] - size["width"]) < 1, box
    assert abs(box["y"] + box["height"] - size["height"]) < 1 and box["y"] > 100, box
    last = box_of(menu.locator(".rail-toc a").last)
    on_top = phone.evaluate("([x, y]) => !!document.elementFromPoint(x, y).closest('.rail.open')",
                            [last["x"] + 20, last["y"] + last["height"] / 2])
    assert on_top and last["height"] >= 40, last
    phone.keyboard.press("Escape")
    _closed(phone)
    expect(more).to_be_focused()
    more.click()
    entry.click()
    menu.locator("a", has_text="Part 5").click()
    _closed(phone)
    if path == "edit":                              # no keyboard over the text
        expect(phone.locator("textarea:focus, .ProseMirror:focus")).to_have_count(0)
    else:
        expect(phone).to_have_url(re.compile("#part-5$"))


def test_the_manual_has_it_on_a_phone(new_page, wiki):
    phone = new_page(**TOUCH_PHONE)
    phone.goto("/help/writing")
    button, title = box_of(_button(phone)), phone.locator(".help-content > h1")
    text = title.evaluate("h => { const r = document.createRange(); r.selectNodeContents(h); return r.getBoundingClientRect().right; }")
    top = box_of(title)
    assert text <= button["x"] and top["y"] <= button["y"] < top["y"] + 12, (text, top, button)
    _open(phone)
    expect(_menu(phone).locator("a.active")).to_be_focused()


@pytest.mark.both_surfaces
def test_the_editors_follows_the_text(new_page, wiki):
    wiki.write("main/short", "# Short\n\n## One\n\nText.\n\n## Two\n\nMore.\n")
    page = new_page(viewport=NARROW)
    page.goto("/edit/main/short")
    field = page_editor(page)
    _open(page)
    menu = _menu(page)
    expect(menu.get_by_text("The list comes with three headings.")).to_be_visible()
    expect(menu).to_be_focused()
    page.keyboard.press("Escape")
    expect(_button(page)).to_be_focused()
    field.set_text(LONG)
    _open(page)                                     # made as it opens, not after the pause
    assert menu.locator(".rail-toc a").count() == 7
    expect(menu.locator(".rail-few")).to_be_hidden()
    page.keyboard.press("ArrowDown")
    at = page.evaluate("document.activeElement.textContent")
    page.wait_for_timeout(600)                      # made again after it: the focus stays on its line
    assert page.evaluate("document.activeElement.textContent") == at
    menu.locator("a", has_text="Part 4").click()
    _closed(page)
    expect(page.locator("textarea:focus, .ProseMirror:focus")).to_have_count(1)
    page.keyboard.type("New ")                      # the caret is at the heading
    assert re.search("^(## New Part 4|New ## Part 4)$", field.text(), re.M), field.text()


def _change_the_text(page, text):
    """The editor's text changed with the focus left in the menu, as another
    writer's change that is merged in."""
    page.evaluate("async t => (await import('/public/js/editor.js')).editorSurface.applyText(t)", text)


@pytest.mark.both_surfaces
def test_a_change_of_the_text_leaves_it_open_and_reaches_the_list(new_page, wiki):
    wiki.write("main/long", LONG)
    page = new_page(viewport=NARROW)
    page.goto("/edit/main/long")
    page_editor(page)
    _open(page)
    links = _menu(page).locator(".rail-toc a")
    expect(links).to_have_count(7)
    page.evaluate("scrollTo(0, 0)")
    # The same headings, further down: the list is as it was, their places are not.
    _change_the_text(page, LONG.replace("Beans.", "Beans.\n\n" * 40))
    page.wait_for_timeout(600)
    expect(_menu(page)).to_be_visible()
    links.nth(3).click()
    _closed(page)
    expect(page.locator(".rail-toc a.active")).to_have_text("Part 4")
    _open(page)
    _change_the_text(page, LONG + "\n## One more\n\nText.\n")
    expect(links).to_have_count(8)
    expect(links.last).to_have_text("One more")
    expect(_menu(page)).to_be_visible()


@pytest.mark.both_surfaces
def test_a_press_held_while_the_list_is_made_again_chooses(new_page, wiki):
    wiki.write("main/long", LONG)
    page = new_page(viewport=NARROW)
    page.goto("/edit/main/long")
    page_editor(page)
    _open(page)
    entry = box_of(_menu(page).locator("a", has_text="Part 5"), moving=True)
    page.mouse.move(entry["x"] + 5, entry["y"] + entry["height"] / 2)
    page.mouse.down()
    page.wait_for_timeout(600)
    page.mouse.up()
    _closed(page)
    expect(page.locator(".rail-toc a.active")).to_have_text("Part 5")


def test_the_preview_shown_or_hidden_closes_it(new_page, wiki):
    # The button stays, but elsewhere, as the card has another width.
    wiki.write("main/long", LONG)
    page = new_page(viewport=NARROW)
    page.goto("/edit/main/long")
    page_editor(page)
    preview = page.locator(".preview-pane")
    shown = preview.is_visible()
    for _ in range(2):
        _open(page)
        page.keyboard.press("F2")
        shown = not shown
        expect(preview).to_be_visible(visible=shown)
        _closed(page)
        expect(_button(page)).to_be_focused()


@pytest.mark.parametrize("width", [1260, 1700, 2560, 3840])
def test_beside_the_preview_it_shows_at_any_width(new_page, wiki, width):
    wiki.write("main/long", LONG)
    page = new_page(viewport={"width": width, "height": 900})
    page.goto("/edit/main/long")
    page_editor(page)
    expect(page.locator(".preview-pane")).to_be_visible()
    _open(page)
    expect(_menu(page).locator(".rail-toc a")).to_have_count(7)
    page.keyboard.press("F2")                       # the column is back
    _closed(page)
    expect(page.locator(".rail-links")).to_be_attached()
    expect(page.locator(".rail-toc")).to_be_visible()
    expect(_button(page)).to_have_count(0)


def test_it_is_not_on_paper(page, wiki):
    # A phone's, whose menu stays open: the ground behind it neither.
    _view(page, wiki, PHONE)
    page.locator(".page-header-actions .page-menu-btn").click()
    page.get_by_role("menuitem", name="On this page").click()
    expect(_menu(page)).to_be_visible()
    page.emulate_media(media="print")
    expect(page.locator(".rail, .toc-btn, .toc-backdrop").filter(visible=True)).to_have_count(0)


def test_forced_colours_show_the_section_being_read(page, wiki):
    _view(page, wiki)
    page.emulate_media(forced_colors="active")
    _open(page)
    style = "el => { const s = getComputedStyle(el); return [s.outlineStyle, s.outlineWidth]; }"
    marked = page.locator(".rail-toc a.active")
    page.keyboard.press("ArrowDown")
    assert marked.evaluate(style) == ["solid", "2px"]
    page.keyboard.press("ArrowUp")
    assert marked.evaluate(style) == ["double", "5px"]
