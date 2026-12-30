"""The sidebar (docs/spec/navigation.md, The sidebar): a strip of icons from
641px, with names from 1024px, the page beside it in what it leaves, at
every width; the way past it with the keyboard; none before a login, on a
phone or on paper; collapsed to the strip, and opened over the page."""

import re

import pytest
from playwright.sync_api import expect

from conftest import PHONE, TOUCH_PHONE, box_of, list_page, make_list, still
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
        # The Tasks page's gives way to the details beside it from 960px of room (its column's place is theirs).
        details = 0
        if url.startswith("/tasks"):
            left = width - nav - 2 * side
            details = min(600, max(420, left - 768 - 24)) if left >= 960 else 0
            assert page.locator(".task-panel").is_visible() == bool(details), width
            left -= details and details + 24
        assert abs(box_of(page.locator(".page-col, .sheet").last)["width"] - min(768, left)) < 1, width
        if url.startswith("/tasks"):       # the lists: under Lists with the names, or behind the strip's Tasks; no pills
            icon = page.locator(".sidebar .module-link[data-module=tasks]")
            assert page.locator(".lists-rail").is_visible() == (width >= 1024) != icon.is_visible(), width
            expect(page.locator(".tasks-places")).to_be_hidden()
            row, sheet = box_of(page.locator(".top-bar")), box_of(page.locator(".sheet"))
            assert abs(row["x"] - sheet["x"]) < 1 and abs(row["width"] - sheet["width"] - (details and details + 24)) < 1, (width, row, sheet)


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
    # Wider, each says its name; Tasks' line is My tasks', here without a list All tasks'.
    page.set_viewport_size({"width": 1100, "height": 700})
    expect(lines.pop("Tasks 1")).to_be_hidden()
    expect(nav.get_by_role("link", name="All tasks 1", exact=True)).to_be_visible()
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
    for _ in range(13):
        page.keyboard.press("Tab")
        seen.append(focused())
    assert [name for _, name in seen[:4]] == ["Zonewiki home", "Updates", "Sidebar", "Search"]
    assert [cls for cls, _ in seen[4:11]] == ["module-link", "sidebar-heading", "nav-dots", "module-link", "module-link", "sidebar-heading", "lists-rail-item lists-rail-all"], seen
    assert seen[11][1] == f"{settings.TEST_USER}: account menu", seen
    assert page.evaluate("document.querySelector('main').contains(document.activeElement)"), seen    # then the page
    # The link past it: the next Tab is in the page.
    skip.focus()
    page.keyboard.press("Enter")
    page.keyboard.press("Tab")
    assert page.evaluate("document.querySelector('main').contains(document.activeElement)"), focused()
    # The strip has the bell under Search, and Tab goes there after it.
    page.set_viewport_size({"width": 800, "height": 700})
    skip.focus()
    strip = []
    for _ in range(4):
        page.keyboard.press("Tab")
        strip.append(focused()[1])
    assert strip == ["Zonewiki home", "Sidebar", "Search", "Updates"]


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


# ── Updates, the user button and Sign in ─────────────────────────────────────

DEEP = "main/garden/beds/a-page-with-a-rather-long-name"


@pytest.mark.parametrize("width, nav, remote", [(800, STRIP, True), (1100, WIDE, False), (1100, WIDE, True)])
def test_updates_is_in_the_top_row_or_under_the_strips_search_and_the_user_button_at_the_foot(page, wiki, monkeypatch, width, nav, remote):
    monkeypatch.setattr(settings, "ZONE_ALLOW_REMOTE", remote)
    page.set_viewport_size({"width": width, "height": 700})
    page.goto("/page/main/index")
    bell, user = page.locator(".sidebar .top-updates"), page.locator(".sidebar > .top-user")
    b, u, search, first = (box_of(x) for x in (bell, user, page.locator(".top-search"), page.locator(".sidebar .module-link").first))
    # The logo, the globe where there is one, then the bell and the button; on the strip the bell is under Search.
    row = [box_of(page.locator(sel)) for sel in (".sidebar-home", ".sidebar .remote-badge", ".top-updates", ".sidebar-toggle") if remote or "remote" not in sel]
    if nav == WIDE:
        assert all(x["x"] + x["width"] <= y["x"] for x, y in zip(row, row[1:])) and row[-1]["x"] + row[-1]["width"] <= nav, row
        assert all(x["y"] + x["height"] <= search["y"] for x in row) and b["y"] == row[-1]["y"], (row, search)
        name = page.locator(".sidebar-home .sidebar-label")
        assert name.evaluate("el => el.scrollWidth <= el.clientWidth") and box_of(name)["width"] > 40    # whole
        assert 0 <= first["y"] - search["y"] - search["height"] <= 12, (search, first)     # no line between
    else:
        assert search["y"] + search["height"] <= b["y"] and b["y"] + b["height"] <= first["y"]
    assert u["y"] + u["height"] > 700 - (50 if nav == WIDE else 20) and u["y"] + u["height"] <= 700     # the foot
    for line, name in ((bell, "Updates"), (user, f"{settings.TEST_USER}: account menu")):
        expect(line).to_have_accessible_name(name)
        assert line.get_attribute("title"), name
    # Three digits: whole, in the sidebar, on a ground of their own, and the bell is still seen.
    count = bell.locator(".top-updates-count")
    count.evaluate("el => { el.hidden = false; el.textContent = '128'; }")
    c = box_of(count)
    assert count.evaluate("el => el.scrollWidth <= el.clientWidth") and c["x"] >= 0 and c["x"] + c["width"] <= nav, c
    assert count.evaluate("el => getComputedStyle(el).backgroundColor") != "rgba(0, 0, 0, 0)"
    icon = box_of(bell.locator("svg"))
    assert c["x"] >= icon["x"] + icon["width"] or c["y"] + c["height"] <= icon["y"] + icon["height"] / 2, (c, icon)


@pytest.mark.parametrize("width, height", [(700, 260), (1100, 260), (800, 800), (1440, 800)])
def test_the_account_menu_opens_by_its_line_inside_the_window(page, wiki, width, height):
    page.set_viewport_size({"width": width, "height": height})
    page.goto("/page/main/index")
    user, menu = page.locator(".top-user"), page.locator(".module-menu:not(.spaces-menu)")
    user.click()
    expect(menu).to_be_visible()
    m, u = box_of(menu), box_of(user)
    assert m["x"] >= 0 and m["y"] >= 0 and m["x"] + m["width"] <= width and m["y"] + m["height"] <= height, m
    assert abs(m["x"] - u["x"]) <= 4 and (height == 260 or m["y"] + m["height"] <= u["y"]), (m, u)
    last = menu.get_by_role("menuitem", name="Sign out")
    page.keyboard.press("ArrowUp")                 # from the first round to the last, scrolled to
    expect(last).to_be_focused()
    assert box_of(last)["y"] + box_of(last)["height"] <= height
    page.keyboard.press("Escape")
    expect(menu).to_be_hidden()
    expect(user).to_be_focused()


def test_forced_colours_show_that_updates_is_open_and_the_focus(page, wiki):
    page.goto("/updates")
    page.emulate_media(forced_colors="active")
    for width in (390, 800, 1280):
        page.set_viewport_size({"width": width, "height": 700})
        page.evaluate("document.activeElement.blur()")
        outline = lambda sel: page.locator(sel).evaluate(  # noqa: E731
            "el => { const s = getComputedStyle(el); return [s.outlineStyle, s.outlineWidth]; }")
        assert (outline(".top-updates"), outline(".top-user")[0]) == (["solid", "2px"], "none"), width
        page.keyboard.press("Tab")
        for sel in (".top-updates", ".top-user"):
            page.locator(sel).focus()
            assert outline(sel) == ["double", "5px"], (width, sel)


def test_a_visitor_signs_in_at_the_sidebars_foot(page, wiki, monkeypatch):
    monkeypatch.setattr(settings, "ENV", {"ZONE_PUBLIC": "view"})
    page.request.post("/logout")
    for width, nav in ((800, STRIP), (1100, WIDE)):
        page.set_viewport_size({"width": width, "height": 700})
        page.goto("/page/main/index")
        expect(page.locator(".top-updates, .top-user")).to_have_count(0)
        line = page.get_by_role("link", name="Sign in", exact=True)
        expect(line).to_have_count(1)
        assert line.get_attribute("title") == "Sign in"
        box, icon = box_of(line), box_of(line.locator("svg"))
        assert box["x"] >= 0 and box["x"] + box["width"] <= nav and box["y"] > 600 and icon["width"] >= 16, (box, icon)
        assert (box_of(line.locator(".sidebar-label"))["width"] > 30) == (nav == WIDE)


def _on_the_row(phone, top):
    """The bell (if any) and the user button at the end of a phone's top row,
    which starts top px from the window's; the path is clear of them."""
    row = box_of(phone.locator(".top-bar > .breadcrumb"))
    lying = [box_of(x) for x in phone.locator(".sidebar :is(a, button):visible").all()]
    for box in lying:
        assert box["width"] == box["height"] == 36 and abs(box["y"] - row["y"]) <= 1, (box, row)
        assert row["x"] + row["width"] <= box["x"], (row, box)
    assert abs(lying[-1]["x"] + 36 - (390 - 16)) <= 1 and abs(row["y"] - (top + 12)) <= 1, (lying, row)
    assert all(a["x"] + 36 <= b["x"] for a, b in zip(lying, lying[1:])), lying
    for crumb in phone.locator(".breadcrumb > :visible").all():
        assert box_of(crumb)["x"] + box_of(crumb)["width"] <= lying[0]["x"], lying
    # On top: each takes its own clicks.
    for sel in (".top-updates", ".top-user"):
        for el in phone.locator(sel).all():
            assert el.evaluate("el => { const b = el.getBoundingClientRect();"
                               " return el.contains(document.elementFromPoint(b.x + b.width / 2, b.y + b.height / 2)); }"), sel
    return len(lying), row["width"]


def test_a_phones_bell_and_user_button_stand_on_the_top_row(new_page, wiki):
    wiki.write(DEEP, "# A page with a rather long name\n\n" + "Words.\n\n" * 80)
    phone = new_page(**TOUCH_PHONE)
    phone.goto(f"/page/{DEEP}")
    count, room = _on_the_row(phone, 0)
    assert count == 2
    # They scroll away with the row.
    phone.evaluate("scrollTo(0, 400)")
    still(phone)
    for sel in (".top-updates", ".top-user", ".top-bar"):
        box = box_of(phone.locator(sel))
        assert box["y"] + box["height"] < 0, (sel, box)
    # In the editor its own buttons have their place.
    phone.goto(f"/edit/{DEEP}")
    expect(phone.locator(".edit-bar")).to_be_visible()
    expect(phone.locator(".sidebar :visible")).to_have_count(0)
    expect(phone.get_by_role("navigation", name="Zonewiki")).to_have_count(0)   # nor an empty landmark
    # No bell in sharing mode: the path has its room.
    phone.context.add_cookies([{"name": "zone-sharing", "value": "1", "url": phone.evaluate("location.origin")}])
    phone.goto(f"/page/{DEEP}")
    count, wider = _on_the_row(phone, 0)
    assert count == 1 and wider >= room + 44


def test_a_phones_bell_and_user_button_stand_below_a_notice(new_page, wiki, monkeypatch):
    monkeypatch.setattr(settings, "CONFIG_FILE", "notice = Down for an hour on Friday\n")
    wiki.write(DEEP, "# A page with a rather long name\n")
    phone = new_page(**TOUCH_PHONE)
    phone.goto(f"/page/{DEEP}")
    notice = box_of(phone.locator(".wiki-notice"))
    assert _on_the_row(phone, notice["y"] + notice["height"])[0] == 2


# ── Collapsed, and opened over the page ──────────────────────────────────────

def _button(page):
    return page.get_by_role("button", name="Sidebar", exact=True)


def _nav_cookie(page):
    return [c["value"] for c in page.context.cookies() if c["name"].endswith("zone-nav")]


def _opened_over(page):
    """Opens it with its button: over the page, which stays where it is."""
    before = box_of(page.locator(".top-bar"))
    _button(page).click()
    expect(_button(page)).to_have_attribute("aria-expanded", "true")
    expect(_button(page)).to_be_focused()
    assert box_of(page.locator(".sidebar"))["width"] == WIDE
    assert box_of(page.locator(".top-bar")) == before


def _is_closed(page):
    expect(_button(page)).to_have_attribute("aria-expanded", "false")
    expect(page.locator(".sidebar-backdrop")).to_be_hidden()
    assert box_of(page.locator(".sidebar"))["width"] == STRIP


def test_collapsed_it_is_a_strip_on_every_page_after(page, wiki, new_page):
    _sidebar_wiki(page, wiki)
    page.set_viewport_size({"width": 1440, "height": 900})
    page.goto("/page/main/garden")
    button, side = _button(page), page.locator(".sidebar")
    expect(button).to_have_attribute("aria-expanded", "true")
    assert box_of(side)["width"] == WIDE
    button.click()
    expect(button).to_have_attribute("aria-expanded", "false")
    assert box_of(side)["width"] == STRIP and _nav_cookie(page) == ["1"]
    expect(page.locator(".sidebar-backdrop")).to_be_hidden()
    # The next page is drawn so by the server: with the scripts not there
    # yet, and nothing moves once they are.
    page.route("**/*.js*", lambda route: route.abort())
    page.goto("/tasks", ready=False, settled=False)
    assert page.locator("html").get_attribute("class") == "nav-collapsed"
    assert box_of(side, moving=True)["width"] == STRIP
    expect(button).to_have_count(0)
    search = box_of(page.locator(".top-search"), moving=True)
    page.unroute("**/*.js*")
    page.goto("/tasks")
    expect(button).to_be_visible()
    assert box_of(page.locator(".top-search")) == search
    # Every width leaves the page its room.
    for url in ("/page/main/garden", "/tasks?list=shop", "/edit/main/garden"):
        page.goto(url)
        for width in WIDTHS:
            page.set_viewport_size({"width": width, "height": 900})
            still(page)
            _room(page, width, STRIP)
    # b opens it, and it stays open.
    page.goto("/page/main/garden")
    page.keyboard.press("b")
    expect(button).to_have_attribute("aria-expanded", "true")
    assert box_of(side)["width"] == WIDE and _nav_cookie(page) == []
    page.reload()
    assert box_of(side)["width"] == WIDE


def test_without_scripts_it_goes_by_width_and_has_no_button(new_page, wiki):
    page = new_page(java_script_enabled=False, viewport={"width": 800, "height": 700})
    page.goto("/login", ready=False, settled=False)   # no page code runs to be ready
    page.context.add_cookies([{"name": "zone-nav", "value": "1", "url": page.url}])
    for width in (800, 1440):       # collapsed before
        page.set_viewport_size({"width": width, "height": 700})
        page.goto("/page/main/index", ready=False, settled=False)
        assert box_of(page.locator(".sidebar"), moving=True)["width"] == STRIP
        expect(page.locator(".sidebar-toggle")).to_be_hidden()
    page.context.clear_cookies(name="zone-nav")
    page.goto("/page/main/index", ready=False, settled=False)
    assert box_of(page.locator(".sidebar"), moving=True)["width"] == WIDE
    expect(page.locator(".sidebar-toggle")).to_be_hidden()


@pytest.mark.parametrize("how", ["Escape", "click", "focus", "button", "b", "wider"])
def test_opened_over_the_page_it_closes(page, wiki, how):
    wiki.write("main/garden", "# Garden\n\nSee [the beds](/page/main/beds).\n")
    page.set_viewport_size({"width": 800, "height": 700})
    page.goto("/page/main/garden")
    expect(_button(page)).to_have_attribute("aria-expanded", "false")
    _opened_over(page)
    # The names, the account's too, as where it has its room.
    assert box_of(page.locator(".sidebar .module-label").first)["width"] > 20
    assert page.locator(".top-user").evaluate("el => getComputedStyle(el, '::after').content").startswith(f'"{settings.TEST_USER}"')
    if how == "click":
        # On a link of the page: it isn't followed.
        link = box_of(page.get_by_role("link", name="the beds"))
        page.mouse.click(max(link["x"] + link["width"] / 2, WIDE + 20), link["y"] + link["height"] / 2)
    elif how == "focus":
        page.locator(".top-user").focus()
        expect(_button(page)).to_have_attribute("aria-expanded", "true")
        page.keyboard.press("Tab")
        assert page.evaluate("document.querySelector('main').contains(document.activeElement)")
    elif how == "button":
        _button(page).click()
    elif how == "wider":
        page.set_viewport_size({"width": 1100, "height": 700})
        expect(page.locator(".sidebar-backdrop")).to_be_hidden()
        expect(_button(page)).to_have_attribute("aria-expanded", "true")    # beside the page now
        page.set_viewport_size({"width": 800, "height": 700})
    else:
        page.keyboard.press(how)
    _is_closed(page)
    if how in ("Escape", "button", "b"):
        expect(_button(page)).to_be_focused()
    assert page.url.endswith("/page/main/garden") and _nav_cookie(page) == []


def test_a_menu_opened_from_it_is_not_leaving_it(page, wiki):
    page.set_viewport_size({"width": 800, "height": 700})
    page.goto("/page/main/index")
    _opened_over(page)
    user, menu = page.locator(".top-user"), page.locator(".module-menu:not(.spaces-menu)")
    user.click()
    expect(menu).to_be_visible()
    m, u = box_of(menu), box_of(user)
    assert abs(m["x"] - u["x"]) <= 4 and m["y"] + m["height"] <= u["y"], (m, u)
    assert menu.evaluate("""el => { const r = el.getBoundingClientRect();
        return el.contains(document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2)); }""")
    expect(_button(page)).to_have_attribute("aria-expanded", "true")
    page.keyboard.press("b")                       # the menu's keyboard now
    page.keyboard.press("Escape")                  # the menu first
    expect(menu).to_be_hidden()
    expect(user).to_be_focused()
    expect(_button(page)).to_have_attribute("aria-expanded", "true")
    page.keyboard.press("Escape")
    _is_closed(page)
    # Its Search opens the dialog, and closes it.
    _opened_over(page)
    page.locator(".top-search").click()
    expect(page.locator("#search-modal")).to_be_visible()
    _is_closed(page)


def test_it_opens_over_the_selection_bar_which_takes_no_click(page, wiki):
    make_list(page, "garden")
    for title in ("Order seeds", "Dig the bed"):
        page.request.post("/api/tasks", data={"title": title, "list": "garden", "start_date": "2020-01-01"})
    page.set_viewport_size({"width": 660, "height": 700})
    page.goto("/tasks?list=garden&view=open")
    page.locator(".task-item .task-title").first.click()
    page.locator(".task-item .task-title").last.click(modifiers=["Shift"])
    bar = page.locator(".tasks-selbar")
    expect(bar).to_be_visible()
    b = box_of(bar)
    assert b["x"] < WIDE, b
    _opened_over(page)
    on_top = lambda x: page.evaluate(  # noqa: E731
        "([x, y]) => document.elementFromPoint(x, y).closest('.sidebar, .sidebar-backdrop, .tasks-selbar').classList[0]", [x, b["y"] + b["height"] / 2])
    assert (on_top(WIDE - 10), on_top(WIDE + 10)) == ("sidebar", "sidebar-backdrop")
    page.keyboard.press("Escape")                   # the sidebar, not the selection
    _is_closed(page)
    expect(bar).to_be_visible()


def test_beside_the_preview_it_opens_over_the_page(page, wiki):
    _sidebar_wiki(page, wiki)
    page.request.post("/admin/wiki/editor", form={"editor": "markdown"})
    page.set_viewport_size({"width": 1280, "height": 900})
    page.goto("/edit/main/garden")
    preview = page.locator(".preview-pane")
    if preview.is_hidden():
        page.keyboard.press("F2")
    expect(preview).to_be_visible()
    _is_closed(page)
    _opened_over(page)
    assert _nav_cookie(page) == []
    page.keyboard.press("Escape")
    _is_closed(page)
    # Without the preview it has its room again, and says so.
    page.keyboard.press("F2")
    expect(preview).to_be_hidden()
    expect(_button(page)).to_have_attribute("aria-expanded", "true")


def test_collapsed_it_closes_with_the_preview(page, wiki):
    """Its strip is as wide before F2 as after, but there is room now."""
    _sidebar_wiki(page, wiki)
    page.request.post("/admin/wiki/editor", form={"editor": "markdown"})
    page.set_viewport_size({"width": 1280, "height": 900})
    page.goto("/page/main/garden")
    page.keyboard.press("b")
    expect(page.locator("html.nav-collapsed")).to_have_count(1)
    page.goto("/edit/main/garden")
    preview = page.locator(".preview-pane")
    if preview.is_hidden():
        page.keyboard.press("F2")
    expect(preview).to_be_visible()
    _opened_over(page)
    page.wait_for_timeout(300)                      # past what opening it set off
    page.keyboard.press("F2")
    expect(preview).to_be_hidden()
    _is_closed(page)


def _tasks_page(page, width=800):
    """The list garden with two tasks, the first selected; its title."""
    make_list(page, "garden")
    for title in ("Order seeds", "Dig the bed"):
        page.request.post("/api/tasks", data={"title": title, "list": "garden", "start_date": "2020-01-01", "due_date": "2020-01-02"})
    page.set_viewport_size({"width": width, "height": 700})
    page.goto("/tasks?list=garden&view=open")
    page.locator(".task-item .task-title").first.click()
    expect(page.locator(".task-item.task-selected")).to_have_count(1)


@pytest.mark.parametrize("over", [True, False])
def test_enter_on_a_line_goes_there_with_a_task_selected(page, wiki, over):
    _tasks_page(page)
    if over:
        _opened_over(page)
    page.locator(".sidebar .module-link[data-module=notes]").focus()
    page.keyboard.press("Enter")
    page.wait_for_url("**/notes")


def test_space_and_tab_in_the_strip_are_its_own_with_a_task_selected(page, wiki):
    _tasks_page(page)
    writes = []
    page.on("request", lambda r: writes.append(r.url) if r.method != "GET" else None)
    _button(page).focus()
    page.keyboard.press("Tab")                      # the next line, not the next tab
    expect(page.locator(".top-search")).to_be_focused()
    page.keyboard.press("Shift+Tab")
    expect(_button(page)).to_be_focused()
    page.keyboard.press("Space")                    # the button, not the task's tick
    expect(_button(page)).to_have_attribute("aria-expanded", "true")
    page.wait_for_timeout(300)
    assert writes == []


def test_the_tasks_keys_do_nothing_under_it(page, wiki):
    _tasks_page(page)
    writes = []
    page.on("request", lambda r: writes.append(r.url) if r.method != "GET" else None)
    _opened_over(page)
    for key in ("Delete", "n"):
        page.keyboard.press(key)
        page.wait_for_timeout(300)
        expect(page.locator("dialog[open], .task-undo-toast:visible")).to_have_count(0)
    assert writes == []
    page.keyboard.press("Tab")                      # the next line, not the next tab
    expect(page.locator(".top-search")).to_be_focused()
    expect(_button(page)).to_have_attribute("aria-expanded", "true")
    page.keyboard.press("Escape")
    page.keyboard.press("n")                        # theirs again
    expect(page.locator("dialog[open]")).to_have_count(1)


def test_a_date_picker_has_the_keys_while_it_is_open(page, wiki):
    _tasks_page(page)
    picker = page.locator(".tasks-datepicker")
    page.locator(".task-item .task-clickable-date:visible").first.click()
    expect(picker).to_be_visible()
    page.keyboard.press("b")
    page.wait_for_timeout(300)
    _is_closed(page)
    page.keyboard.press("Escape")
    expect(picker).to_have_count(0)
    page.keyboard.press("b")
    expect(_button(page)).to_have_attribute("aria-expanded", "true")


def test_a_phones_width_measures_the_row_of_lists_again(page, wiki):
    """At a phone's width the lists go from it and the row of pills comes: the
    current one in view, and the end with more that way faded. Collapsed, it doesn't."""
    for i in range(12):
        make_list(page, f"a-long-list-name-{i}", pin=True)
    page.set_viewport_size({"width": 1024, "height": 700})
    page.goto("/tasks?list=a-long-list-name-11")
    row, rail = page.locator(".tasks-places"), page.locator(".lists-rail")
    expect(rail).to_be_visible()
    expect(row).to_be_hidden()
    page.keyboard.press("b")
    expect(page.locator("html.nav-collapsed")).to_have_count(1)
    expect(rail).to_be_hidden()
    expect(row).to_be_hidden()
    page.set_viewport_size({"width": 640, "height": 700})
    expect(row).to_be_visible()
    expect(row).to_have_class(re.compile(r"\bmore-before\b"))
    pill, group = box_of(row.locator("[aria-current]")), box_of(page.locator(".tasks-places-group"))
    assert group["x"] <= pill["x"] and pill["x"] + pill["width"] <= group["x"] + group["width"], (pill, group)
    page.set_viewport_size({"width": 1024, "height": 700})
    page.keyboard.press("b")
    expect(rail).to_be_visible()
    expect(row).to_be_hidden()


@pytest.mark.parametrize("how", ["b", "button", "narrower", "narrower, slowly"])
def test_its_button_takes_the_focus_of_a_line_that_goes(page, wiki, how):
    make_list(page, "garden")
    page.set_viewport_size({"width": 1280, "height": 700})
    page.goto("/tasks")
    page.locator(".lists-rail-all").focus()
    if how == "b":
        page.keyboard.press("b")
    elif how == "button":
        _button(page).click()
    else:
        if how == "narrower, slowly":   # the browser takes the focus off the hidden line first
            page.evaluate("matchMedia('(max-width: 1000px)').addEventListener('change', () => document.activeElement.blur())")
        page.set_viewport_size({"width": 800, "height": 700})
    expect(page.locator(".lists-rail")).to_be_hidden()
    still(page)
    expect(_button(page)).to_be_focused()
    # A line that stays keeps it.
    line = page.locator(".sidebar .module-link[data-module=notes]")
    line.focus()
    page.keyboard.press("b")
    expect(line if not how.startswith("narrower") else _button(page)).to_be_focused()


def test_the_first_esc_closes_it_and_the_next_the_highlights(page, wiki):
    wiki.write("main/garden", "# Garden\n\nBeans and more beans.\n")
    page.set_viewport_size({"width": 800, "height": 700})
    page.goto("/page/main/garden?hl=beans")
    bar = page.locator(".search-hl-bar")
    expect(bar).to_be_visible()
    _opened_over(page)
    page.keyboard.press("Escape")
    _is_closed(page)
    expect(bar).to_be_visible()
    page.keyboard.press("Escape")
    expect(bar).to_be_hidden()


def test_over_the_page_it_does_not_outlive_a_phones_width_or_the_page(page, wiki):
    page.goto("/page/main/index")
    page.set_viewport_size({"width": 800, "height": 700})
    _opened_over(page)
    page.set_viewport_size(PHONE)
    expect(page.locator(".sidebar.over")).to_have_count(0)
    page.set_viewport_size({"width": 800, "height": 700})
    _is_closed(page)
    # A browser may keep the page a link in it leads away from, and show it
    # again as it was left (the tests' doesn't: only the event is played).
    _opened_over(page)
    page.evaluate("window.dispatchEvent(new PageTransitionEvent('pagehide', { persisted: true }))")
    _is_closed(page)


def test_b_does_nothing_where_it_is_not_the_sidebars(new_page, wiki):
    wiki.write("main/garden", "# Garden\n\nWords.\n\n## Beds\n\nMore.\n")
    page = new_page(viewport={"width": 1440, "height": 900})
    page.goto("/page/main/garden")
    collapsed = page.locator("html.nav-collapsed")
    page.keyboard.press("p")
    slides = page.locator(".presentation-overlay")
    expect(slides).to_be_visible()
    page.keyboard.press("b")
    expect(collapsed).to_have_count(0)
    page.keyboard.press("Escape")
    expect(slides).to_have_count(0)
    page.keyboard.press("?")
    expect(page.locator("#shortcuts-modal")).to_be_visible()
    page.keyboard.press("b")
    expect(collapsed).to_have_count(0)
    page.keyboard.press("Escape")
    expect(page.locator("#shortcuts-modal")).to_be_hidden()
    page.keyboard.press("Control+p")               # typed
    page.keyboard.press("b")
    expect(page.locator("#modal-filter")).to_have_value("b")
    page.keyboard.press("Escape")
    expect(page.locator("#search-modal")).to_be_hidden()
    expect(page.locator("#modal-filter")).not_to_be_focused()
    expect(collapsed).to_have_count(0)
    page.keyboard.press("b")
    expect(collapsed).to_have_count(1)
    # A page before a login, and a phone: no button, no room, nothing to press.
    page.request.post("/logout")
    page.goto("/login")
    expect(page.locator(".sidebar-toggle, .sidebar-backdrop, html.nav-collapsed")).to_have_count(0)
    form = box_of(page.locator(".login-form"))
    assert abs(form["x"] + form["width"] / 2 - 720) < 1, form
    phone = new_page(viewport=PHONE)
    phone.goto("/login")
    phone.context.add_cookies([{"name": "zone-nav", "value": "1", "url": phone.url}])
    phone.goto("/page/main/garden")
    phone.keyboard.press("b")
    expect(phone.locator(".sidebar-toggle, .sidebar-backdrop")).to_have_count(2)
    expect(phone.locator(".sidebar-toggle:visible, .sidebar-backdrop:visible, .sidebar.over")).to_have_count(0)
    assert phone.evaluate("getComputedStyle(document.body).paddingInlineStart") == "0px"


def test_forced_colours_show_the_focus_on_its_button(page, wiki):
    page.set_viewport_size({"width": 800, "height": 700})
    page.goto("/page/main/index")
    page.emulate_media(forced_colors="active")
    page.keyboard.press("Tab")
    _button(page).focus()
    assert _button(page).evaluate("el => { const s = getComputedStyle(el); return [s.outlineStyle, s.outlineWidth]; }") == ["double", "5px"]


# ── Its sections ─────────────────────────────────────────────────────────────

def _section(page, name):
    return page.locator(f'.nav-section[data-section="{name}"]')


def _lines(section):
    return section.locator("a:visible:not(.nav-dots)").all_inner_texts()


def _fold_cookie(page):
    return [c["value"] for c in page.context.cookies() if c["name"] == "zone-nav-folded"]


def test_a_section_folds_to_the_views_line_on_every_page_after(page, wiki):
    _sidebar_wiki(page, wiki)
    page.request.post("/api/tasks", data={"title": "Milk", "due_date": "2020-01-01"})
    page.goto("/page/main/garden")
    spaces, tasks = _section(page, "spaces"), _section(page, "tasks")
    heading = page.get_by_role("button", name="Spaces", exact=True)
    expect(heading).to_have_attribute("aria-expanded", "true")
    names = _lines(spaces)
    # The count is on My tasks; folded, on the heading.
    count = tasks.locator(".sidebar-heading .module-due")
    expect(count).to_be_hidden()
    expect(tasks.locator(".lists-rail [data-place=mine] .module-due")).to_have_text("1")
    tasks.locator(".sidebar-heading").click()
    expect(tasks.locator("a:visible")).to_have_count(0)
    expect(count).to_have_text("1")
    page.request.post("/api/tasks", data={"title": "Bread", "due_date": "2020-01-01"})
    page.evaluate("import('/public/js/chrome.js').then(m => m.refreshDueBadge())")
    expect(count).to_have_text("2")
    # The keyboard folds Spaces: the view's line, the wiki's, stays.
    heading.focus()
    page.keyboard.press("Enter")
    expect(heading).to_have_attribute("aria-expanded", "false")
    expect(heading).to_be_focused()
    expect(spaces.locator(".nav-sep")).to_be_hidden()
    assert names[:2] == ["Private", "Wiki"] and _lines(spaces) == ["Wiki"] and _fold_cookie(page) == ["tasks.spaces"]
    # So on the next page, as the server draws it; on another's none of them.
    page.goto("/notes")
    assert _lines(spaces) == _lines(tasks) == []
    page.goto("/tasks?list=work")
    assert _lines(tasks) == ["work"]
    page.set_viewport_size({"width": 800, "height": 700})           # the strip shows every icon
    expect(page.locator(".sidebar .module-link:visible")).to_have_count(4)
    expect(spaces.locator(".nav-sep")).to_be_hidden()
    page.set_viewport_size({"width": 1280, "height": 700})
    for section in (spaces, tasks):
        section.locator(".sidebar-heading").click()
    assert _lines(spaces) == names and len(_lines(tasks)) > 3 and _fold_cookie(page) == []


@pytest.mark.parametrize("width", [800, 1280])
def test_nothing_above_the_lists_moves_between_views(page, wiki, width):
    _sidebar_wiki(page, wiki)
    page.set_viewport_size({"width": width, "height": 900})
    places = []
    for url in ("/page/main/garden", "/tasks?list=shop", "/notes", "/updates"):
        page.goto(url)
        lines = page.locator(".sidebar :is(.top-search, .top-updates, .module-link, .sidebar-heading):visible")
        places.append([(line.get_attribute("title"), box_of(line)) for line in lines.all()])
        assert page.locator('.sidebar [aria-current="page"]:visible').count() == 1, url
    assert len(places[0]) > 5 and places[0] == places[1] == places[2] == places[3], places


def test_a_thin_line_sets_the_sections_apart_and_the_arrow_shows_when_asked(new_page, wiki):
    page = new_page(viewport={"width": 1280, "height": 800})
    page.goto("/page/main/index")
    for name in ("spaces", "tasks"):
        assert _section(page, name).evaluate("el => { const s = getComputedStyle(el); return [s.borderTopWidth, s.borderTopStyle]; }") == ["1px", "solid"]
    arrow = _section(page, "spaces").locator(".nav-fold-caret")
    shown = lambda a: a.evaluate("el => getComputedStyle(el).visibility")  # noqa: E731
    page.mouse.move(900, 400)
    assert shown(arrow) == "hidden"
    page.get_by_role("button", name="Spaces", exact=True).hover()
    assert shown(arrow) == "visible"
    touch = new_page(viewport={"width": 1280, "height": 800}, has_touch=True, is_mobile=True)
    touch.goto("/page/main/index")
    assert shown(_section(touch, "spaces").locator(".nav-fold-caret")) == "visible"
    assert box_of(touch.get_by_role("button", name="Spaces", exact=True))["height"] == 40
