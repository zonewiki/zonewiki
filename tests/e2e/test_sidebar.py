"""The sidebar (docs/spec/navigation.md, The sidebar): a strip of icons from
641px, with names from 1024px, the page beside it in what it leaves, at
every width; the way past it with the keyboard; none before a login, on a
phone or on paper."""

import pytest
from playwright.sync_api import expect

from conftest import PHONE, box_of, list_page, make_list, still
from tests import settings

STRIP, WIDE = 56, 232
WIDTHS = (641, 1000, 1023, 1024, 1259, 1260, 1319, 1320, 1440, 1920)
TITLE = "The garden and everything that grows in it over the year"


def _sidebar_wiki(page, wiki):
    text = "Words to fill a line of the page. " * 20 + "\n\n"
    wiki.write("main/garden", f"# {TITLE}\n\n" + "".join(f"## Part {i}\n\n{text}" for i in range(4)) + "See [[beds]].\n")
    wiki.write("main/beds", "# Beds\n\nSee [[garden]].\n")
    list_page(page, wiki, "main/shop", "# Shop\n\n[[tasks: list=shop pin=1]]\n")
    make_list(page, "work")


def _room(page, width, nav):
    """The page beside a sidebar nav px wide: nothing scrolls sideways, and
    its sheet and its top row are clear of it and inside the window."""
    assert box_of(page.locator(".sidebar")) == {"x": 0, "y": 0, "width": nav, "height": page.viewport_size["height"]}, width
    assert page.evaluate("document.documentElement.scrollWidth") <= width
    for selector in (".top-bar", ".page-col, .sheet"):
        box = box_of(page.locator(selector).first)
        assert box["x"] >= nav + 15 and box["x"] + box["width"] <= width - 15, (width, selector, box)


@pytest.mark.parametrize("url", ["/page/main/garden", "/tasks?list=shop", "/notes", "/edit/main/garden"])
def test_the_page_fits_beside_the_sidebar_at_every_width(page, wiki, url):
    _sidebar_wiki(page, wiki)
    page.goto(url)
    preview = page.locator(".preview-pane")
    if preview.is_visible():
        page.keyboard.press("F2")
        expect(preview).to_be_hidden()
    for width in WIDTHS:
        page.set_viewport_size({"width": width, "height": 900})
        still(page)
        nav, side = (STRIP, 16) if width < 1024 else (WIDE, 24 if width < 1320 else 32)
        _room(page, width, nav)
        # The sheet: 768px, or what the sides, and from 1260px a column and its gap, leave of it.
        left = width - nav - 2 * side - (240 if width >= 1260 else 0)
        assert abs(box_of(page.locator(".page-col, .sheet").last)["width"] - min(768, left)) < 1, width
        if url.startswith("/tasks"):       # the lists: a column, or the row of pills
            assert page.locator(".lists-rail").is_visible() == (width >= 1260) != page.locator(".tasks-places").is_visible(), width


def test_beside_the_preview_it_is_a_strip_until_there_is_room(page, wiki):
    """The preview has 320px or more wherever it stands beside the text."""
    _sidebar_wiki(page, wiki)
    page.request.post("/admin/wiki/editor", form={"editor": "markdown"})
    page.goto("/edit/main/garden")
    preview = page.locator(".preview-pane")
    if preview.is_hidden():
        page.keyboard.press("F2")
    expect(preview).to_be_visible()
    for width in (1000, 1023, 1024, 1259, 1280, 1440, 1599, 1600, 1920):
        page.set_viewport_size({"width": width, "height": 900})
        still(page)
        _room(page, width, STRIP if width < 1600 else WIDE)
        text, pane = box_of(page.locator(".page-col")), box_of(preview)
        assert pane["width"] >= 320 and pane["x"] >= text["x"] + text["width"], (width, text, pane)
        assert pane["x"] + pane["width"] <= width - 15, (width, pane)
    page.set_viewport_size({"width": 1280, "height": 900})
    page.keyboard.press("F2")
    expect(preview).to_be_hidden()
    assert box_of(page.locator(".sidebar"))["width"] == WIDE


def test_the_strip_names_what_its_icons_are(page, wiki):
    page.request.post("/api/tasks", data={"title": "Pay rent", "due_date": "2020-01-01"})
    page.set_viewport_size({"width": 800, "height": 700})
    page.goto("/page/main/index")
    nav = page.get_by_role("navigation", name="Zonewiki")
    lines = {name: nav.get_by_role(role, name=name, exact=True) for role, name in (
        ("link", "Zonewiki home"), ("button", "Search"), ("link", "Wiki (Zonewiki home)"), ("link", "Tasks 1"),
        ("link", "Notes Private"), ("link", "Private"))}
    for name, line in lines.items():
        expect(line).to_be_visible()
        assert line.get_attribute("title"), name
        label = box_of(line.locator(".sidebar-label, .module-label"))
        assert label["width"] <= 1 and label["height"] <= 1, name       # read, not seen
        box = box_of(line)
        assert box["x"] >= 0 and box["x"] + box["width"] <= STRIP and box["height"] >= 34, (name, box)
    due = box_of(lines["Tasks 1"].locator(".module-due"))
    assert due["x"] + due["width"] <= STRIP, due
    assert nav.evaluate("el => el.scrollWidth <= el.clientWidth")
    # Wider, each says its name.
    page.set_viewport_size({"width": 1100, "height": 700})
    for name, line in lines.items():
        assert box_of(line.locator(".sidebar-label, .module-label"))["width"] > 20, name


def test_forced_colours_show_the_current_module_and_the_focus(page, wiki):
    """Grounds are the system's there: outlines tell them, two that differ."""
    page.set_viewport_size({"width": 800, "height": 700})
    page.goto("/notes")
    page.emulate_media(forced_colors="active")
    outline = lambda module: page.locator(f".sidebar .module-link[data-module={module}]").evaluate(
        "el => { const s = getComputedStyle(el); return [s.outlineStyle, s.outlineWidth]; }")
    assert (outline("notes"), outline("tasks")[0]) == (["solid", "2px"], "none")
    page.keyboard.press("Tab")        # the keyboard is in use, so focus shows
    page.locator(".sidebar .module-link[data-module=notes]").focus()
    assert outline("notes") == ["double", "5px"]
    page.locator(".sidebar .module-link[data-module=tasks]").focus()
    assert (outline("notes"), outline("tasks")) == (["solid", "2px"], ["double", "5px"])


def test_a_long_title_is_cut_in_its_line(page, wiki):
    page.goto("/page/main/index")
    label = page.locator(".sidebar .module-link[data-module=wiki] .module-label")
    label.evaluate("(el, t) => { el.textContent = t; }", TITLE)
    line = box_of(page.locator(".sidebar .module-link[data-module=wiki]"))
    assert line["x"] + line["width"] <= WIDE and line["height"] < 40
    assert label.evaluate("el => el.scrollWidth > el.clientWidth && getComputedStyle(el).textOverflow === 'ellipsis'")


def test_tab_goes_through_the_sidebar_or_past_it(page, wiki):
    wiki.write("main/garden", "# Garden\n\nSee [the beds](/page/main/beds).\n")
    page.goto("/page/main/garden")
    focused = lambda: page.evaluate("[document.activeElement.className, document.activeElement.getAttribute('aria-label') || document.activeElement.textContent.trim()]")  # noqa: E731
    skip = page.get_by_role("link", name="Skip to the page")
    page.keyboard.press("Tab")
    expect(skip).to_be_focused()
    box = box_of(skip)
    assert box["x"] >= 0 and box["y"] >= 0 and skip.evaluate("el => getComputedStyle(el).clipPath") == "none"
    seen = []
    for _ in range(7):
        page.keyboard.press("Tab")
        seen.append(focused())
    assert [name for _, name in seen[:2]] == ["Zonewiki home", "Search"]
    assert page.locator(".sidebar .module-link").count() == 4 and all("module-link" in cls for cls, _ in seen[2:6]), seen
    assert page.evaluate("document.querySelector('main').contains(document.activeElement)"), seen    # then the page
    # The link past it: the next Tab is in the page.
    skip.focus()
    page.keyboard.press("Enter")
    page.keyboard.press("Tab")
    assert page.evaluate("document.querySelector('main').contains(document.activeElement)"), focused()


def test_none_before_a_login_and_no_room_kept_for_it(page, wiki):
    page.request.post("/logout")
    for width in (800, 1440):
        page.set_viewport_size({"width": width, "height": 800})
        page.goto("/login")
        expect(page.locator(".sidebar, .skip-link, .module-link")).to_have_count(0)
        form = box_of(page.locator(".login-form"))
        assert abs(form["x"] + form["width"] / 2 - width / 2) < 1, (width, form)


def test_none_on_a_phone_or_on_paper(new_page, wiki):
    phone = new_page(viewport=PHONE)
    phone.goto("/page/main/index")
    expect(phone.locator(".sidebar")).to_be_hidden()
    expect(phone.locator(".action-buttons")).to_be_visible()
    room = lambda p: p.evaluate("getComputedStyle(document.body).paddingInlineStart")  # noqa: E731
    assert room(phone) == "0px"
    phone.keyboard.press("Tab")
    expect(phone.locator(".skip-link")).to_be_hidden()
    page = new_page(viewport={"width": 1280, "height": 800})
    page.goto("/page/main/index")
    assert room(page) == f"{WIDE}px"
    page.emulate_media(media="print")
    expect(page.locator(".sidebar")).to_be_hidden()
    expect(page.locator(".skip-link")).to_be_hidden()
    assert room(page) == "0px"


def test_it_starts_under_a_notice(page, wiki, monkeypatch):
    monkeypatch.setattr(settings, "CONFIG_FILE", "notice = Down for an hour on Friday\n")
    page.goto("/page/main/index")
    notice, side = box_of(page.locator(".wiki-notice")), box_of(page.locator(".sidebar"))
    assert notice["x"] == 0 and side["y"] == notice["y"] + notice["height"]
    assert side["y"] + side["height"] == page.viewport_size["height"]
