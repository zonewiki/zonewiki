"""The task lists in the sidebar (docs/spec/tasks.md, The lists in the
sidebar): their lines under Lists on every page, the row of pills hidden there;
their counts, edit mode, the menu of those without a line and
the lists new to this browser; on the strip the menu of them all; and on a
phone the row as one line that scrolls and fades. What the row does otherwise is in test_tasks.py."""

import json
import re
from datetime import date

import pytest
from playwright.sync_api import expect

from conftest import PHONE, TABLET, box_of, drag_line, edit_lines, line_pin, line_tick, lines_ticked, list_page, make_list, open_list_settings, settle, sign_in, still
from editor_driver import page_editor
from tests import layout, settings
from tests.conftest import own_tasks_file

BIG = {"width": 1600, "height": 900}


def rail_names(page):
    return page.locator(".lists-rail .lists-rail-item .lists-rail-name")


def test_the_lists_stand_in_the_sidebar_on_a_big_screen(new_page, wiki):
    page = new_page(viewport=BIG)
    make_list(page, "shop", pin=True)
    make_list(page, "work")
    make_list(page, "garden")
    page.request.post("/api/tasks", data={"title": "Milk", "list": "shop", "due_date": date.today().isoformat()})
    page.goto("/tasks?list=shop")
    rail = page.locator(".lists-rail")
    expect(rail).to_be_visible()
    expect(page.locator(".tasks-places")).to_be_hidden()
    # The views (My tasks, the Inbox, All tasks) and the pins; with another list on screen, that too.
    expect(rail_names(page)).to_have_text(["My tasks", "Inbox", "All tasks", "shop"])
    page.goto("/tasks?list=work")
    expect(rail_names(page)).to_have_text(["My tasks", "Inbox", "All tasks", "shop", "work"])
    # One line of the whole sidebar is shaded.
    assert page.locator('.sidebar [aria-current="page"]:visible').count() == 1
    shop = rail.locator('[data-place="list:shop"]')
    expect(rail.locator("[aria-current]")).to_have_attribute("data-place", "list:work")
    expect(shop.locator("svg")).to_have_count(0)                  # no pin glyph: its place among the lines says it
    expect(shop.locator(".module-due")).to_have_text("1")
    expect(rail.locator('[data-place="list:work"] .module-counts')).to_have_count(0)   # no counts on the others
    # One rhythm: the names start in one line, that of the sidebar's others, every line as high.
    names = [b for b in (box_of(n) for n in rail_names(page).all())]
    wiki_name = box_of(page.locator(".sidebar .module-link[data-module=wiki] .module-label"))
    assert len({round(b["x"]) for b in [*names, wiki_name]}) == 1, (names, wiki_name)
    # A small icon before every name: a view its own, every list the list's.
    icon = lambda sel: rail.locator(sel).evaluate(
        "el => { const s = getComputedStyle(el, '::before');"
        " return [s.maskImage || s.webkitMaskImage, parseFloat(s.width), parseFloat(s.height)]; }")
    icons = {sel: icon(sel) for sel in ('[data-place="mine"]', '[data-place="inbox"]', ".lists-rail-all",
                                        '[data-place="list:shop"]', '[data-place="list:work"]')}
    assert all(mask.startswith('url("data:image/svg+xml') and w == h and 10 <= w <= 16 for mask, w, h in icons.values()), icons
    masks = [mask for mask, _, _ in icons.values()]
    assert len(set(masks[:4])) == 4 and masks[3] == masks[4], masks
    for item, name in zip(rail.locator(".lists-rail-item").all(), names):
        left = box_of(item)["x"] + item.evaluate("el => parseFloat(getComputedStyle(el).paddingLeft)")
        assert name["x"] - left >= 13, (name, left)
    lines = [box_of(i)["height"] for i in rail.locator(".lists-rail-item").all()]
    assert len({round(h) for h in lines}) == 1, lines
    # Its counts are kept with the Tasks link's.
    page.request.post("/api/tasks", data={"title": "Bread", "list": "shop", "due_date": date.today().isoformat()})
    page.evaluate("import('/public/js/chrome.js').then(m => m.refreshDueBadge())")
    expect(shop.locator(".module-due")).to_have_text("2")
    # The same lines on a page, their counts kept there too; a line goes to its list.
    page.goto("/notes")
    expect(rail_names(page)).to_have_text(["My tasks", "Inbox", "All tasks", "shop"])
    expect(rail.locator("[aria-current]")).to_have_count(0)
    page.request.post("/api/tasks", data={"title": "Salt", "list": "shop", "due_date": date.today().isoformat()})
    page.evaluate("import('/public/js/chrome.js').then(m => m.refreshDueBadge())")
    expect(shop.locator(".module-due")).to_have_text("3")
    shop.click()
    page.wait_for_url(re.compile(r"/tasks\?list=shop$"))
    expect(shop).to_have_attribute("aria-current", "page")
    page.locator(".lists-rail-all").click()
    page.wait_for_url(re.compile(r"/tasks$"))
    expect(page.locator(".lists-rail-all")).to_have_attribute("aria-current", "page")
    # A phone: the row of pills, no lines.
    page.set_viewport_size(PHONE)
    expect(rail).to_be_hidden()
    expect(page.locator(".tasks-places")).to_be_visible()


def test_the_lines_show_with_the_sidebars_names(new_page, wiki):
    # Beside the page from 1024px, with no right column at any width (a
    # list's Backlinks at the end and in the breadcrumb's chip); the row of
    # pills at a phone's width alone, not beside a page the sidebar is open over.
    page = new_page(viewport={"width": 1440, "height": 800})
    page.goto("/tasks")                                  # no list: the one line
    expect(rail_names(page)).to_have_text(["All tasks"])
    list_page(page, wiki, "main/shop", "# Shop\n\n[[tasks: list=shop pin=1]]\n")
    make_list(page, "work")
    page.goto("/tasks?list=shop")
    rail, row = page.locator(".lists-rail"), page.locator(".tasks-places")
    for width in (640, 641, 1023, 1024, 1259, 1260, 1600):
        page.set_viewport_size({"width": width, "height": 800})
        expect(rail).to_be_visible(visible=width >= 1024)
        expect(row).to_be_visible(visible=width <= 640)
        expect(page.locator(".page-foot #backlinks a")).to_have_text(["Shop"])
        expect(page.locator(".breadcrumb-right")).to_be_visible()
        expect(page.locator(".rail")).to_have_count(0)
    tasks, first = box_of(page.get_by_role("button", name="Lists", exact=True)), box_of(rail)
    wiki_line = box_of(page.locator(".sidebar .module-link[data-module=wiki]"))
    assert wiki_line["y"] + wiki_line["height"] < tasks["y"] and tasks["y"] + tasks["height"] <= first["y"]
    page.set_viewport_size({"width": 800, "height": 800})
    page.locator(".sidebar-toggle").click()
    expect(rail).to_be_visible()
    expect(row).to_be_hidden()


def new_here(page, name):
    """A list made on the page, which draws the lists again."""
    made = page.request.post("/api/tasks/lists", data={"name": name}).json()
    page.evaluate("list => document.dispatchEvent(new CustomEvent('zone:list-made', { detail: list }))", made)


@pytest.mark.parametrize("width", [900, 1280])
def test_the_strips_tasks_icon_opens_the_lists(new_page, wiki, width):
    """From every page, as Spaces does: what the row has, in its order, with its
    counts. Without a list the icon is the link; with Ctrl and g t it always is."""
    page = new_page(viewport={"width": width, "height": 800})
    page.goto("/notes")
    if width == 1280:
        page.keyboard.press("b")
    icon, menu = page.locator('.sidebar .module-link[data-module="tasks"]'), page.locator(MORE)
    rows, names = menu.locator('[role="menuitem"]:visible'), menu.locator('[role="menuitem"] > span:first-child:visible')
    shop_due = menu.locator('[data-place="list:shop"] .module-due')
    expect(icon).not_to_have_attribute("aria-haspopup", "menu")
    icon.click()
    page.wait_for_url(re.compile(r"/tasks$"))
    new_here(page, "shop")
    expect(icon).to_have_attribute("aria-haspopup", "menu")
    make_list(page, "work")
    make_list(page, "attic", private=True)
    page.request.post("/api/tasks", data={"title": "Milk", "list": "shop", "due_date": date.today().isoformat()})
    page.goto("/notes")
    icon.click()
    expect(menu).to_have_accessible_name("Lists")
    expect(names).to_have_text(["My tasks", "Inbox", "shop", "work", "Private / attic", "All tasks"])
    expect(menu.locator(".module-due:visible")).to_have_text(["1"])    # shop's: no one's, so not in My tasks
    expect(menu.locator(".module-focus:visible")).to_have_count(0)
    expect(menu.get_by_role("searchbox")).to_be_hidden()
    expect(menu.locator("[aria-current]")).to_have_count(0)
    expect(menu.locator('[role="menuitem"] svg')).to_have_count(1)          # the lock of the private one
    expect(rows.first).to_be_focused()
    b, m = box_of(icon), box_of(menu)
    assert abs(m["x"] - b["x"]) < 4 and (m["y"] >= b["y"] + b["height"] or m["y"] + m["height"] <= b["y"]), (b, m)
    page.request.post("/api/tasks", data={"title": "Bread", "list": "shop", "due_date": date.today().isoformat()})
    page.evaluate("import('/public/js/chrome.js').then(m => m.refreshDueBadge())")
    expect(shop_due).to_have_text("2")
    page.keyboard.press("ArrowUp")
    expect(rows.last).to_be_focused()
    page.keyboard.press("Escape")
    expect(menu).to_be_hidden()
    expect(icon).to_be_focused()
    page.keyboard.press("ArrowDown")
    rows.filter(has_text="work").click()
    page.wait_for_url(re.compile(r"/tasks\?list=work$"))
    expect(page.locator(".tasks-places")).to_be_hidden()
    icon.click()
    expect(menu.locator("[aria-current]")).to_have_attribute("data-place", "list:work")
    page.keyboard.press("Escape")
    # A list pinned while the menu is there.
    new_here(page, "shed")
    expect(menu.locator("[data-place^='list:'] > span:first-child")).to_have_text(["shop", "shed", "work", "Private / attic"])
    expect(shop_due).to_have_text("2")
    # With Ctrl it is a link like any, to the view last shown.
    page.evaluate("addEventListener('click', e => { window.left = !e.defaultPrevented && e.target.closest('a').search; e.preventDefault(); }, { once: true })")
    icon.click(modifiers=["ControlOrMeta"])
    assert page.evaluate("window.left") == "?list=work"
    page.goto("/notes")
    page.keyboard.press("g")
    page.keyboard.press("t")
    page.wait_for_url(re.compile(r"/tasks\?list=work$"))
    page.set_viewport_size(PHONE)
    page.locator(".action-buttons .module-link[data-module=tasks]").click()      # the phone's tab opens no menu
    expect(page.locator(".tasks-places")).to_be_visible()
    expect(menu).to_be_hidden()


def test_the_strips_many_lists_have_a_find_field_and_marks(new_page, wiki, monkeypatch):
    """Over ten rows; by name, not by a count; the current one in sight; that some
    can't be read is its description; the same menu beside the names has those
    without a line alone. A viewer's All tasks has the count, kept current."""
    page = new_page(viewport={"width": 1280, "height": 800})
    for i in range(8):
        make_list(page, f"list{i}", pin=i == 0)
    page.request.post("/api/tasks", data={"title": "Milk", "due_date": date.today().isoformat()})
    page.goto("/notes")
    page.keyboard.press("b")
    icon, menu = page.locator('.sidebar .module-link[data-module="tasks"]'), page.locator(MORE)
    rows, find = menu.locator('[role="menuitem"]:visible'), menu.get_by_role("searchbox")
    icon.click()
    expect(find).to_be_focused()
    expect(rows).to_have_count(11)
    find.fill("1")
    expect(rows).to_have_text(["list1"])
    find.press("Enter")
    page.wait_for_url(re.compile(r"/tasks\?list=list1$"))
    page.set_viewport_size({"width": 1280, "height": 400})
    page.goto("/tasks?list=list7")
    icon.click()
    expect(menu.locator("[aria-current]")).to_be_in_viewport(ratio=1)
    expect(find).to_be_focused()
    page.set_viewport_size({"width": 1280, "height": 800})
    make_list(page, "fresh")
    page.goto("/notes")
    icon.click()
    expect(menu.locator('[role="menuitem"]:has(.lists-more-new)')).to_have_text("freshnew")
    still(page)
    page.keyboard.press("Escape")
    page.reload()
    expect(menu.locator(".lists-more-new")).to_have_count(0)
    page.keyboard.press("b")
    more_lists(page).click()
    expect(menu).to_have_accessible_name("More lists")
    expect(rows).to_have_text(["fresh", *(f"list{i}" for i in range(1, 8)), "Edit"])
    expect(find).to_be_hidden()                            # those left are few
    assert page.request.post("/spaces", form={"for": "me", "name": "shelf", "title": "Shelf"}).ok
    unread = wiki.root / layout.lists_file(f"~/{settings.TEST_USER}/shelf")
    unread.parent.mkdir(parents=True, exist_ok=True)
    unread.write_text("{")
    page.reload()
    more_lists(page).click()
    expect(menu).to_have_accessible_description("")
    page.keyboard.press("Escape")
    page.keyboard.press("b")
    icon.click()
    expect(menu).to_have_accessible_description("Some lists can't be read now")
    # A viewer.
    monkeypatch.setattr(settings, "USERS", {**settings.USERS, "vera": ("pw", "")})
    monkeypatch.setattr(settings, "USER_SETTINGS", {"vera": {"role": "viewer"}})
    vera = new_page(viewport=TABLET)
    sign_in(vera, "vera")
    vera.goto("/page/main/index")
    vera.locator('.sidebar .module-link[data-module="tasks"]').click()
    count = vera.locator(MORE).locator('[data-place="all"] .module-due')
    expect(count).to_be_hidden()
    page.request.post("/api/tasks", data={"title": "Bread", "list": "list0", "due_date": date.today().isoformat()})
    vera.evaluate("import('/public/js/chrome.js').then(m => m.refreshDueBadge())")
    expect(count).to_have_text("1")


def test_the_rows_views_have_their_icons_and_a_rule_after_them(new_page, wiki):
    # On a phone the row says which pills are views and which are lists:
    # My tasks and the Inbox start with the lines' icons, a hairline
    # follows them, and a pinned list is its name alone (no pin glyph).
    page = new_page(viewport=PHONE)
    make_list(page, "shop", pin=True)
    page.goto("/tasks?list=mine")
    row = page.locator(".tasks-places")
    expect(row.locator(".tasks-place .tasks-place-label")).to_have_text(["My tasks", "Inbox", "shop", "More"])
    icon = lambda sel: row.locator(sel).evaluate(
        "el => { const s = getComputedStyle(el, '::before');"
        " return [s.content, s.maskImage || s.webkitMaskImage, parseFloat(s.width), parseFloat(s.height)]; }")
    mine, inbox, shop = (icon(f'[data-place="{key}"]') for key in ("mine", "inbox", "list:shop"))
    for content, mask, w, h in (mine, inbox):
        assert content == '""' and mask.startswith('url("data:image/svg+xml') and w == h and 10 <= w <= 16, (mine, inbox)
    assert mine[1] != inbox[1], (mine, inbox)
    assert shop[0] in ("none", "normal"), shop                    # a list: no icon
    expect(row.locator('[data-place="list:shop"] svg')).to_have_count(0)
    # The icon sits before the name, in the pill.
    pill, label = box_of(row.locator('[data-place="inbox"]')), box_of(row.locator('[data-place="inbox"] .tasks-place-label'))
    assert label["x"] - pill["x"] >= 13 + 8, (pill, label)
    # One rule, between the Inbox and the first list, thin and visible.
    rule = row.locator(".tasks-places-rule")
    expect(rule).to_have_count(1)
    r, before, after = box_of(rule), box_of(row.locator('[data-place="inbox"]')), box_of(row.locator('[data-place="list:shop"]'))
    assert before["x"] + before["width"] <= r["x"] and r["x"] + r["width"] <= after["x"], (before, r, after)
    assert r["width"] == 1 and 10 <= r["height"] <= before["height"], r
    # Without a pin the rule is before More.
    page.request.post("/tasks/pin-list", form={"list": "shop", "pin": "0"})
    page.goto("/tasks?list=mine")
    assert rule.evaluate("el => [el.previousElementSibling.dataset.place, el.nextElementSibling.className]") == ["inbox", "lists-more"]


def test_the_row_is_one_line_that_fades_where_it_goes_on(new_page, wiki):
    # The row never wraps: it scrolls sideways, an end with
    # pills out of sight fades, and More's panel hangs under the row, as wide
    # as it, even with More scrolled out of sight.
    page = new_page(viewport=PHONE)
    make_list(page, "shop", pin=True)
    page.goto("/tasks?list=shop")
    nav, group = page.locator(".tasks-places"), page.locator(".tasks-places-group")
    expect(nav).to_be_visible()
    assert nav.evaluate("el => [el.classList.contains('more-before'), el.classList.contains('more-after')]") == [False, False]
    for i in range(12):
        make_list(page, f"a-long-list-name-{i}", pin=True)
    page.goto("/tasks?list=shop")
    pills = [box_of(p) for p in page.locator(".tasks-places .tasks-place").all()]
    assert len({round(b["y"]) for b in pills}) == 1, pills              # one line
    g = box_of(group)
    assert g["height"] < 2 * pills[0]["height"], g
    expect(nav).to_have_class(re.compile(r"\bmore-after\b"))
    expect(nav).not_to_have_class(re.compile(r"\bmore-before\b"))
    fade = nav.evaluate("el => { const s = getComputedStyle(el, '::after'); return [s.content, s.backgroundImage]; }")
    assert fade[0] == '""' and "gradient" in fade[1], fade
    group.evaluate("el => { el.scrollLeft = el.scrollWidth / 2; }")
    expect(nav).to_have_class(re.compile(r"\bmore-before\b"))
    expect(nav).to_have_class(re.compile(r"\bmore-after\b"))
    group.evaluate("el => { el.scrollLeft = el.scrollWidth; }")
    expect(nav).to_have_class(re.compile(r"\bmore-before\b"))
    expect(nav).not_to_have_class(re.compile(r"\bmore-after\b"))
    # More's panel, opened with More out of sight to the right: More comes
    # into view, the panel under it, within the row, and not clipped.
    group.evaluate("el => { el.scrollLeft = 0; }")
    more = page.locator(".lists-more summary")
    more.focus()
    page.keyboard.press("Enter")
    panel = page.locator(".lists-more-panel")
    expect(panel).to_be_visible()
    n, p, m = box_of(nav), box_of(panel), box_of(more)
    assert n["x"] - 1 <= p["x"] and p["x"] + p["width"] <= n["x"] + n["width"] + 1, (n, p)
    assert m["x"] + m["width"] <= n["x"] + n["width"] + 1, (m, n)       # More is in view
    assert p["y"] > m["y"] + m["height"], (p, m)
    hit = page.evaluate("([x, y]) => document.elementFromPoint(x, y)?.closest('.lists-more-panel') !== null",
                        [p["x"] + p["width"] / 2, p["y"] + p["height"] / 2])
    assert hit, "the panel is covered or clipped"


def test_a_lists_lock_stands_after_its_name(new_page, wiki, monkeypatch):
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", ""), "bob": ("pw", "")})
    page = new_page(viewport=BIG)
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    make_list(page, "team")
    make_list(page, "errands", private=True)
    page.goto("/tasks")
    rail = page.locator(".lists-rail")
    mine = rail.locator('[data-place="list:private/errands"]')
    expect(mine.locator(".lists-rail-mark")).to_have_count(1)
    assert box_of(mine.locator(".lists-rail-mark"))["x"] > box_of(mine.locator(".lists-rail-name"))["x"]
    assert round(box_of(mine.locator(".lists-rail-name"))["x"]) == round(box_of(rail.locator('[data-place="list:team"] .lists-rail-name'))["x"])
    expect(rail.locator('[data-place="inbox"] svg')).to_have_count(0)   # the Inbox, always hers, has no lock here


def test_edit_mode_chooses_the_lines_and_their_order(new_page, wiki):
    """Beside the heading, Edit puts a row for each list with a line in its
    place, ticked: the first change keeps them. They are dragged by a handle, or
    moved with the arrows; one unticked stays where it is, to be ticked again,
    until Done or Esc leaves."""
    page = new_page(viewport=BIG)
    for name in ("a", "b", "c", "d"):
        make_list(page, name)
    page.goto("/tasks")
    file = own_tasks_file(wiki.root, "lists.json")
    pinned = lambda: json.loads(file.read_text()).get("pinned", []) if file.exists() else []  # noqa: E731
    dots = more_lists(page)
    expect(page.locator(".lists-rail [draggable=true]")).to_have_count(0)
    clear = "el => getComputedStyle(el).color === 'rgba(0, 0, 0, 0)'"
    page.mouse.move(800, 400)
    assert dots.evaluate(clear)
    # Each heading's ⋯ ends where the lines do, its menu opens beside the sidebar.
    line = box_of(rail_names(page).first.locator("xpath=ancestor::a"))
    for of in ("spaces", "lists"):
        there = page.locator(f".nav-dots[data-of=more-{of}]")
        there.click()
        at, menu, side = box_of(there), box_of(page.locator(f".spaces-menu[data-module=more-{of}]")), box_of(page.locator(".sidebar"))
        assert abs(at["x"] + at["width"] - line["x"] - line["width"]) <= 1 and menu["x"] >= side["x"] + side["width"], (of, at, line, menu)
        page.keyboard.press("Escape")
    box = edit_lines(page, "tasks")
    expect(line_tick(box, "All tasks")).to_be_focused()
    expect(page.locator(".lists-rail")).to_be_hidden()
    expect(dots).to_be_hidden()
    expect(box.get_by_role("link")).to_have_count(0)
    assert lines_ticked(box) == ["a", "b", "c", "d"] and pinned() == []
    with page.expect_response("**/tasks/pin-list"):
        line_tick(box, "b").click()
    expect(box.locator(".nav-edit-row:not([data-fixed])")).to_have_text(["a", "b", "c", "d"])
    assert lines_ticked(box) == pinned() == ["a", "c", "d"]
    line_tick(box, "b").press("Space")
    expect(box.locator(".nav-edit-handle")).to_have_count(4)
    expect(line_tick(box, "b")).to_be_focused()
    settle(page)
    assert lines_ticked(box) == pinned() == ["a", "b", "c", "d"]           # where it was, not last
    with page.expect_response("**/tasks/pin-order"):
        drag_line(box, "b", "a")
    assert lines_ticked(box) == pinned() == ["b", "a", "c", "d"]
    # Esc lets go of a row, as it was; again it leaves. With the keyboard the arrows move it.
    drag_line(box, "d", "b", drop=False)
    assert lines_ticked(box)[0] == "d"
    page.keyboard.press("Escape")
    page.mouse.up()
    expect(box).to_be_visible()
    assert lines_ticked(box) == ["b", "a", "c", "d"]
    handle = box.get_by_role("button", name="Move d: arrow up or down")
    handle.focus()
    for now in (["b", "a", "d", "c"], ["b", "d", "a", "c"]):
        with page.expect_response("**/tasks/pin-order"):
            page.keyboard.press("ArrowUp")
        settle(page)
        expect(handle).to_be_focused()
        assert lines_ticked(box) == pinned() == now
    line_tick(box, "a").focus()
    page.keyboard.press("ArrowDown")
    expect(line_tick(box, "c")).to_be_focused()
    with page.expect_response("**/tasks/pin-list"):
        page.keyboard.press("Space")
    page.keyboard.press("Escape")
    expect(box).to_be_hidden()
    expect(dots).to_be_focused()
    assert not dots.evaluate(clear)
    expect(rail_names(page)).to_have_text(["My tasks", "Inbox", "All tasks", "b", "d", "a"])
    page.mouse.move(800, 400)
    expect(dots).to_have_attribute("title", "1 more list")
    # Folded, the ⋯ isn't there, and edit mode is over.
    box = edit_lines(page, "tasks")
    expect(box.locator(".nav-edit-row:not([data-fixed])")).to_have_text(["b", "d", "a"])
    page.get_by_role("button", name="Lists", exact=True).click()
    for gone in (box, dots):
        expect(gone).to_be_hidden()
    page.get_by_role("button", name="Lists", exact=True).click()
    expect(rail_names(page).last).to_be_visible()
    expect(box).to_be_hidden()
    edit_lines(page, "tasks").get_by_role("button", name="Done").click()
    expect(box).to_be_hidden()


ROW, LINES = ".tasks-places a.tasks-place-pinned", '.lists-rail .lists-rail-place[data-place^="list:"]'


def _pins(page, copy):
    return page.locator(copy).evaluate_all("all => all.map(a => a.dataset.place.slice('list:'.length))")


@pytest.mark.parametrize("size, copy", [(BIG, LINES), (PHONE, ROW)], ids=["desktop", "phone"])
def test_a_list_is_pinned_in_its_settings(new_page, wiki, size, copy):
    """Pinned, in List settings: a phone has no sidebar to pin in. The first pin
    keeps the lines there are, the private list's too; the lines and the pills
    are right after the save, and the box after a pin in the menu."""
    page = new_page(viewport=size)
    for name, private in (("shed", False), ("shop", False), ("shop", True)):
        make_list(page, name, private=private)

    def save(ref, on):
        page.goto(f"/tasks?list={ref}")
        dialog = open_list_settings(page)
        box = dialog.get_by_label("Pinned")
        expect(box).to_be_checked(checked=not on)
        box.set_checked(on)
        with page.expect_request("**/tasks/pin-list"), page.expect_navigation():
            dialog.get_by_role("button", name="Save").click()
        expect(open_list_settings(page).get_by_label("Pinned")).to_be_checked(checked=on)
        page.keyboard.press("Escape")

    save("private/shop", True)
    assert _pins(page, copy) == ["shed", "shop", "private/shop"]
    save("shop", False)
    assert _pins(page, copy) == ["shed", "private/shop"]
    if size == BIG:
        with page.expect_response("**/tasks/pin-list"):
            line_pin(page, "tasks", "shop").click()
        settle(page)
        page.keyboard.press("Escape")
        expect(open_list_settings(page).get_by_label("Pinned")).to_be_checked()


def _drag_first(page, copy, name):
    """Drags the pin name before the first of copy: the row's pills, or the rows of edit mode."""
    first = page.locator(copy).first
    if copy == ROW:
        page.locator(f'{copy}[data-place="list:{name}"]').drag_to(first, target_position={"x": 2, "y": 10})
        return
    box = page.locator('.nav-section[data-section="tasks"] .nav-edit')
    if not box.is_visible():
        edit_lines(page, "tasks")
    drag_line(box, name, lines_ticked(box)[0])


@pytest.mark.parametrize("over, copies", [(False, (LINES, ROW)), (True, (ROW, LINES))])
def test_the_row_and_the_lines_keep_one_order_of_the_pins(new_page, wiki, over, copies):
    window = TABLET if over else {"width": 1280, "height": 900}
    page = new_page(viewport=window)
    for name in ("a", "b", "c"):
        make_list(page, name, pin=True)
    page.goto("/tasks")

    def show(copy):
        """The lines beside the page, or by b over it; the row at a phone's width."""
        page.set_viewport_size({"width": 640, "height": 800} if copy == ROW else window)
        if copy == LINES and page.locator(".sidebar-toggle").get_attribute("aria-expanded") != "true":
            page.keyboard.press("b")
        expect(page.locator(copy).first).to_be_visible()

    for copy, name in zip(copies, ("c", "b")):
        show(copy)
        with page.expect_response("**/tasks/pin-order"):
            _drag_first(page, copy, name)
        settle(page)
        if copy == LINES:
            page.keyboard.press("Escape")
    assert _pins(page, ROW) == _pins(page, LINES) == ["b", "c", "a"]
    # Refused, both are as they were.
    page.route("**/tasks/pin-order", lambda route: route.fulfill(status=500))
    show(copies[1])
    with page.expect_response("**/tasks/pin-order"):
        _drag_first(page, copies[1], "a")
    still(page)
    expect(page.get_by_text("Can't tell whether that was saved", exact=True)).to_be_visible()
    assert _pins(page, ROW) == _pins(page, LINES) == ["b", "c", "a"]


def test_changes_of_the_pins_are_saved_one_at_a_time(new_page, wiki):
    """A change made before the last is saved waits for it, and an answer is
    drawn only once none waits: no older one undoes what shows, nor takes a row
    from the hand. A refused one gives back what is kept."""
    page = new_page(viewport={"width": 1280, "height": 900})
    for name in ("a", "b", "c", "d"):
        make_list(page, name, pin=True)
    page.goto("/tasks")
    held = []
    page.route(re.compile("/tasks/pin-(order|list)$"), lambda route: held.append(route))
    box = edit_lines(page, "tasks")
    shown = lambda: box.locator(".nav-edit-row:not([data-fixed])").all_inner_texts()  # noqa: E731

    def answer(n, how=lambda route: route.continue_()):
        page.wait_for_timeout(300)
        assert len(held) == n
        how(held[-1])

    drag_line(box, "c", "a", held=True)
    line_tick(box, "d").click()
    drag_line(box, "b", "c", held=True)
    answer(1)
    answer(2)
    page.wait_for_timeout(300)
    assert shown() == ["b", "c", "a", "d"] and len(held) == 3
    drag_line(box, "a", "b", drop=False, held=True)
    answer(3)
    page.wait_for_timeout(300)
    assert shown() == ["a", "b", "c", "d"]
    page.mouse.up()
    answer(4, lambda route: route.fulfill(status=500))
    expect(box.locator(".nav-edit-row:not([data-fixed])")).to_have_text(["b", "c", "d", "a"])   # d under c, as in the hand
    assert lines_ticked(box) == ["b", "c", "a"]
    line_tick(box, "d").click()                                             # the tick, then its place
    answer(5)
    answer(6)
    expect(box.locator(".nav-edit-handle")).to_have_count(4)
    # A list made on the page while an order is on its way.
    drag_line(box, "d", "b", held=True)
    made = page.request.post("/api/tasks/lists", data={"name": "e"}).json()
    page.evaluate("list => document.dispatchEvent(new CustomEvent('zone:list-made', { detail: list }))", made)
    answer(7)
    answer(8)
    expect(box.locator(".nav-edit-row:not([data-fixed])")).to_have_text(["d", "b", "c", "a", "e"])
    page.reload()
    assert _pins(page, ROW) == _pins(page, LINES) == ["d", "b", "c", "a", "e"]


MORE = '.spaces-menu[data-module="more-lists"]'


def more_lists(page):
    return page.locator(".nav-dots[data-of=more-lists]")


def test_the_first_lists_made_on_a_page_bring_edit(new_page, wiki):
    """On a page and on the Tasks page, whose row comes too: the first is pinned, so there is something to choose."""
    page = new_page(viewport={"width": 1280, "height": 800})
    page.goto("/notes")
    dots = more_lists(page)
    for path, name, names in (("/notes", "shop", ["shop"]), ("/tasks", "attic", ["shop", "attic"])):
        page.goto(path)
        expect(dots).to_be_visible(visible=name == "attic")
        new_here(page, name)
        expect(rail_names(page)).to_have_text(["My tasks", "Inbox", "All tasks", *names])
        expect(page.locator(".tasks-places-group > a.tasks-place-pinned")).to_have_count(len(names) if path == "/tasks" else 0)
    box = edit_lines(page, "tasks")
    assert lines_ticked(box) == ["shop", "attic"]
    page.set_viewport_size(TABLET)                          # the strip: it is over
    expect(page.locator(".is-editing")).to_have_count(0)     # seen a frame later
    expect(box).to_be_hidden()
    expect(dots).to_be_hidden()
    page.set_viewport_size({"width": 1280, "height": 800})
    expect(rail_names(page).last).to_be_visible()


def test_a_tick_is_drawn_by_its_answer(new_page, wiki):
    """The lines and the row follow a tick, the view last
    shown stays. One that isn't kept says so and changes nothing; a list made or
    deleted elsewhere comes and goes with the next."""
    page = new_page(viewport={"width": 1280, "height": 800})
    for name, private in (("shed", False), ("shop", False), ("work", False), ("shop", True)):
        make_list(page, name, private=private)
    page.goto("/tasks?list=work")
    views = ["My tasks", "Inbox", "All tasks"]
    expect(rail_names(page)).to_have_text([*views, "shed", "shop", "work", "Private / shop"])
    box = edit_lines(page, "tasks")
    row = lambda name: line_tick(box, name)  # noqa: E731
    # The page's first change refused: the ticks are the lines again, nothing is pinned.
    page.route("**/tasks/pin-list", lambda r: r.fulfill(status=507, json={"error": "No room."}), times=1)
    row("shed").click()
    expect(page.get_by_text("No room.", exact=True)).to_be_visible()
    expect(row("shed")).to_be_checked()
    row("work").click()
    expect(rail_names(page)).to_have_text([*views, "shed", "shop", "Private / shop", "work"])      # the one on screen
    row("work").click()
    expect(row("work")).to_be_checked()
    for answer, said in ((lambda r: r.fulfill(status=507, json={"error": "The wiki is full."}), "The wiki is full."),
                         (lambda r: r.fulfill(status=200, content_type="text/html", body="<h1>Sign in</h1>"), "Can't tell whether that was saved"),
                         (lambda r: r.abort(), "Can't tell whether that was saved: no answer from Zonewiki")):
        page.route("**/tasks/pin-list", answer, times=1)
        row("shed").click()
        expect(page.get_by_text(said, exact=True)).to_be_visible()
        expect(row("shed")).to_be_checked()
    # Kept, its answer lost: the next one has it.
    page.route("**/tasks/pin-list", lambda r: (r.fetch(), r.abort()), times=1)
    row("shed").click()
    expect(row("shed")).to_be_checked()
    assert page.request.post("/api/tasks/lists", data={"name": "attic"}).ok
    row("shop").click()
    expect(row("shed")).not_to_be_checked()
    expect(box.locator(".nav-edit-row:not([data-fixed])")).to_have_text(["shed", "shop", "work", "Private / shop", "attic"])
    assert page.request.post("/tasks/delete-list", form={"list": "attic"}, max_redirects=0).status == 302
    row("attic").click()
    expect(page.get_by_text("There is no such list among yours.", exact=True)).to_be_visible()
    expect(row("attic")).to_be_checked()                    # as it was: a list one makes is pinned
    row("shop").click()
    expect(row("attic")).not_to_be_checked()                # gone with Done
    # Sharing mode turned on elsewhere: this one is saved, and the answer has nothing to choose.
    page.get_by_text("There is no such list among yours.").wait_for(state="detached")
    page.context.add_cookies([{"name": "zone-sharing", "value": "1", "url": page.url}])
    row("shed").click()
    expect(box).to_be_hidden()
    assert page.locator(".raw-toast").all_inner_texts() == []
    page.context.clear_cookies(name="zone-sharing")
    page.reload()
    expect(rail_names(page)).to_have_text([*views, "shed", "shop", "work", "Private / shop"])
    page.goto("/notes")                                     # not the list pinned last
    expect(page.locator('.sidebar .module-link[data-module="tasks"]')).to_have_attribute("href", "/tasks?list=work")


def test_the_menu_has_the_lists_that_arent_pinned(new_page, wiki):
    """The heading's ⋯ opens them beside the sidebar, each a link and a pin, the
    one on screen too, then Edit; with many a field finds one."""
    page = new_page(viewport={"width": 1280, "height": 600})
    make_list(page, "shop", pin=True)
    for name in ("work", "garden", "workshop"):
        make_list(page, name)
    page.goto("/tasks?list=garden")
    menu, more = page.locator(MORE), more_lists(page)
    expect(more).to_have_attribute("title", "3 more lists")
    expect(more).to_have_accessible_name("Lists: 3 more")
    page.mouse.move(800, 400)
    assert more.evaluate("el => getComputedStyle(el).color") != "rgba(0, 0, 0, 0)"   # in sight without the pointer
    more.click()
    expect(menu.get_by_role("menuitem")).to_have_text(["garden", "work", "workshop", "Edit"])
    expect(menu.get_by_role("menuitem", name="garden")).to_have_attribute("aria-current", "page")
    expect(menu.get_by_role("searchbox")).to_have_count(0)
    side, m = box_of(page.locator(".sidebar")), box_of(menu)
    assert m["x"] >= side["x"] + side["width"] and m["y"] >= 0 and m["y"] + m["height"] <= 600
    page.keyboard.press("Escape")
    expect(more).to_be_focused()
    for i in range(8):
        make_list(page, f"shed{i}")
    page.reload()
    more.click()
    expect(menu.get_by_role("menuitem", name="Edit")).to_be_in_viewport(ratio=1)
    menu.get_by_role("searchbox").fill("#shop")
    expect(menu.locator('[role="menuitem"]:visible')).to_have_text(["workshop", "Edit"])
    # With Ctrl it is a link like any: the browser's to open (headless, it now and then opens no tab, for no link).
    page.evaluate("addEventListener('click', e => { window.left = !e.defaultPrevented && e.target.closest('a').search; e.preventDefault(); }, { once: true })")
    menu.get_by_role("menuitem", name="workshop").click(modifiers=["ControlOrMeta"])
    assert page.evaluate("window.left") == "?list=workshop"
    if menu.is_hidden():
        more.click()
    menu.get_by_role("searchbox").fill("work")
    menu.get_by_role("searchbox").press("Enter")
    page.wait_for_url(re.compile(r"/tasks\?list=work$"))
    # In a low window it scrolls: the row the arrows go to is never behind Edit or the field.
    page.set_viewport_size({"width": 1280, "height": 300})
    more.click()
    for key in ["ArrowDown"] * 12 + ["ArrowUp"] * 12:
        page.keyboard.press(key)
        assert page.evaluate("(el => { const b = el.getBoundingClientRect(), at = y => el.contains(document.elementFromPoint(b.left + 20, y));"
                             " return at(b.top + 3) && at(b.bottom - 3); })(document.activeElement)"), page.evaluate("document.activeElement.textContent")
    # Ten left once one is pinned: the field goes with the menu, not from under the pointer.
    line_pin(page, "tasks", "shed0").click()
    expect(line_pin(page, "tasks", "shed0")).to_be_checked()
    expect(rail_names(page).filter(has_text="shed0")).to_have_count(1)
    expect(menu.get_by_role("searchbox")).to_be_visible()
    page.keyboard.press("Escape")
    more.click()
    expect(menu.get_by_role("menuitem", name="shed1")).to_be_visible()
    expect(menu.get_by_role("searchbox")).to_have_count(0)


def test_a_list_is_pinned_in_the_menu(new_page, wiki):
    """A pin gives its list a line at once; its row stays in its place, to take
    that back, until the menu closes. A refused one is unpinned again, in edit
    mode too, where its row was just unticked."""
    page = new_page(viewport=BIG)
    for name in ("d", "a", "b", "c"):
        make_list(page, name, pin=name == "d")
    page.goto("/notes")
    menu, pin = page.locator(MORE), lambda name: line_pin(page, "tasks", name)
    names, views = menu.locator(".spaces-menu-row > a"), ["My tasks", "Inbox", "All tasks"]
    for name, lines in (("b", ["d", "b"]), ("a", ["d", "b", "a"])):
        pin(name).click()
        expect(rail_names(page)).to_have_text([*views, *lines])
        expect(names).to_have_text(["a", "b", "c"])
        expect(pin(name)).to_be_checked()
        expect(pin(name)).to_be_focused()
    page.keyboard.press("Space")
    expect(rail_names(page)).to_have_text([*views, "d", "b"])
    expect(pin("a")).not_to_be_checked()
    page.route("**/tasks/pin-list", lambda r: r.fulfill(status=507, json={"error": "No room."}), times=1)
    pin("c").click()
    expect(page.get_by_text("No room.", exact=True)).to_be_visible()
    expect(pin("c")).not_to_be_checked()
    expect(pin("b")).to_be_checked()
    page.keyboard.press("Escape")
    more_lists(page).click()
    expect(names).to_have_text(["a", "c"])
    page.reload()
    expect(rail_names(page)).to_have_text([*views, "d", "b"])
    box = edit_lines(page, "tasks")
    line_tick(box, "b").click()
    expect(rail_names(page)).to_have_text([*views, "d"])
    page.route("**/tasks/pin-list", lambda r: r.fulfill(status=507, json={"error": "No room."}), times=1)
    line_tick(box, "b").click()
    expect(page.get_by_text("No room.", exact=True)).to_be_visible()
    expect(line_tick(box, "b")).not_to_be_checked()


def test_all_tasks_can_be_hidden(new_page, wiki):
    """Unticked in edit mode, All tasks has no line but on its own page; it is in
    the menu then, whose pin brings it back, and always in the strip's. It can't
    be moved, and chooses no lists."""
    page = new_page(viewport=BIG)
    for name in ("a", "b"):
        make_list(page, name)
    page.goto("/notes")
    box = edit_lines(page, "tasks")
    expect(box.locator(".nav-edit-row")).to_have_text(["All tasks", "a", "b"])
    expect(box.locator(".nav-edit-handle")).to_have_count(2)
    line_tick(box, "All tasks").click()
    expect(rail_names(page)).to_have_text(["My tasks", "Inbox", "a", "b"])
    expect(line_tick(box, "All tasks")).not_to_be_checked()
    page.keyboard.press("Escape")
    assert "pinned" not in json.loads(own_tasks_file(wiki.root, "lists.json").read_text())
    page.goto("/tasks")
    expect(rail_names(page)).to_have_text(["My tasks", "Inbox", "All tasks", "a", "b"])
    page.goto("/notes")
    page.keyboard.press("b")
    page.locator('.sidebar .module-link[data-module="tasks"]').click()
    expect(page.locator(MORE).get_by_role("menuitem")).to_have_text(["My tasks", "Inbox", "a", "b", "All tasks"])
    expect(page.locator(MORE).get_by_role("menuitemcheckbox")).to_have_count(0)
    page.keyboard.press("Escape")
    page.keyboard.press("b")
    line_pin(page, "tasks", "All tasks").click()
    expect(rail_names(page)).to_have_text(["My tasks", "Inbox", "All tasks", "a", "b"])


def test_a_pin_leaves_what_is_typed_in_the_editor(new_page, wiki):
    page = new_page(viewport=BIG)
    for name in ("shed", "shop"):
        assert page.request.post("/api/tasks/lists", data={"name": name}).ok
    wiki.write("main/garden", "# Garden\n")
    page.goto("/edit/main/garden")
    text = page_editor(page)
    text.caret_after("Garden")
    text.type(" of tulips")
    box = edit_lines(page, "tasks")
    line_tick(box, "shop").click()
    expect(box.locator(".nav-edit-handle")).to_have_count(1)
    page.keyboard.press("Escape")
    expect(rail_names(page)).to_have_text(["My tasks", "Inbox", "All tasks", "shed"])
    text.expect_text(re.compile("Garden of tulips"))
    assert "/edit/main/garden" in page.url


def test_a_new_list_is_marked_until_its_line_has_shown(new_page, wiki):
    page = new_page(viewport=BIG)
    make_list(page, "list0")
    page.goto("/notes")
    expect(page.locator(".lists-more-new")).to_have_count(0)                # a first visit knows them all
    make_list(page, "garden")
    mark = page.locator('.lists-rail [data-place="list:garden"] .lists-more-new')
    dots = page.locator(".lists-more-btn.has-new, .nav-dots.has-new")
    page.goto("/tasks")
    expect(mark).to_have_text("new")
    expect(dots).to_have_count(0)
    page.reload()
    expect(mark).to_have_count(0)
    # A line beside the strip hasn't shown it, until the sidebar opens over the page.
    page.set_viewport_size(TABLET)
    make_list(page, "cellar")
    page.goto("/tasks")
    expect(page.locator(".lists-more-btn")).to_have_class(re.compile("has-new"))
    page.locator(".sidebar-toggle").click()
    expect(dots).to_have_count(0)
    page.set_viewport_size(BIG)
    # Without a line it hasn't shown: a dot on the ⋯, until its menu is open.
    page.request.post("/tasks/pin-list", form={"list": "list0", "pin": "1", "shown": "list0"}, max_redirects=0)
    make_list(page, "attic")
    for path in ("/tasks", "/notes"):
        page.goto(path)
        expect(more_lists(page)).to_have_class(re.compile("has-new"))
    more_lists(page).click()
    expect(page.locator(MORE).locator('[data-place="list:attic"] .lists-more-new')).to_be_visible()
    expect(dots).to_have_count(0)
    page.goto("/tasks")
    expect(page.locator(".lists-more-new")).to_have_count(0)


@pytest.mark.parametrize("over", [True, False])
def test_the_sidebar_has_its_keys_with_a_task_selected(new_page, wiki, over):
    page = new_page(viewport=TABLET if over else BIG)
    for i in (1, 0, 2):
        make_list(page, f"list{i}", pin=i == 1)
    page.request.post("/api/tasks", data={"title": "Dig", "list": "list0"})
    writes = []
    page.on("request", lambda r: writes.append(r.url) if r.method != "GET" else None)
    page.goto("/tasks?view=open")
    page.locator(".task-item .task-title").first.click()
    expect(page.locator(".task-item.task-selected")).to_have_count(1)
    if over:
        page.locator(".sidebar-toggle").click()
    menu, more = page.locator(MORE), more_lists(page)
    more.focus()
    page.keyboard.press("Enter")
    expect(menu.get_by_role("menuitem", name="list0")).to_be_focused()      # the task's keys do nothing
    page.keyboard.press("i")
    page.keyboard.press("ArrowRight")
    expect(line_pin(page, "tasks", "list0")).to_be_focused()
    page.keyboard.press("i")
    page.keyboard.press("ArrowLeft")
    page.keyboard.press("Space")
    page.keyboard.press("Escape")                           # the menu's first
    expect(menu).to_be_hidden()
    expect(page.locator(".sidebar.over")).to_have_count(int(over))
    page.keyboard.press("Enter")
    page.keyboard.press("ArrowUp")                          # the last
    expect(page.get_by_role("menuitem", name="Edit")).to_be_focused()
    page.keyboard.press("i")
    page.keyboard.press("Enter")
    box = page.locator('.nav-section[data-section="tasks"] .nav-edit')
    expect(line_tick(box, "All tasks")).to_be_focused()
    page.keyboard.press("ArrowDown")                        # a tick
    expect(line_tick(box, "list1")).to_be_focused()
    page.keyboard.press("i")
    page.keyboard.press("Enter")
    page.keyboard.press("Space")
    expect(line_tick(box, "list1")).not_to_be_checked()
    page.evaluate("document.activeElement.blur()")          # nor with the focus on nothing
    page.keyboard.press("i")
    page.keyboard.press("Space")
    settle(page)
    assert [url.split("/tasks/")[1] for url in writes] == ["pin-list"], writes
    writes.clear()
    page.keyboard.press("Escape")                           # edit mode's, then the sidebar's
    expect(box).to_be_hidden()
    expect(page.locator(".sidebar.over")).to_have_count(int(over))
    if over:
        page.keyboard.press("Escape")
    else:
        page.keyboard.press("i")                            # nor on a line of the sidebar
        settle(page)
    expect(page.locator(".sidebar.over")).to_have_count(0)
    expect(page.locator(".task-item.task-selected")).to_have_count(1)
    assert writes == []
    # The focus on the page again, so are the task's keys; and Enter on a name goes there.
    page.evaluate("document.activeElement.blur()")
    with page.expect_response(lambda r: r.request.method == "PUT" and "/api/tasks/" in r.url):
        page.keyboard.press("i")
    if over:
        page.locator(".sidebar-toggle").click()
    more.focus()
    page.keyboard.press("Enter")
    page.keyboard.press("ArrowDown")
    page.keyboard.press("ArrowDown")
    page.keyboard.press("Enter")
    page.wait_for_url(re.compile(r"/tasks\?list=list2$"))


def test_a_long_sidebar_scrolls_to_the_current_list_and_the_account(new_page, wiki, monkeypatch):
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "")})
    page = new_page(viewport={"width": 1280, "height": 500}, has_touch=True)
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    for i in range(12):
        make_list(page, f"list-{i:02}", pin=True)
    page.goto("/tasks?list=list-11")
    line = page.locator(".lists-rail [aria-current]")
    expect(line).to_be_in_viewport(ratio=1)
    assert page.evaluate("scrollY") == 0
    assert page.evaluate("document.documentElement.scrollWidth") <= 1280
    # In edit mode Done stays in sight, a tick leaves the sidebar where it was
    # scrolled to, and a finger drags a row, the sidebar going along.
    box, side = edit_lines(page, "tasks"), page.locator(".sidebar")
    line_tick(box, "list-10").scroll_into_view_if_needed()
    before = side.evaluate("el => el.scrollTop")
    assert before > 0
    expect(box.get_by_role("button", name="Done")).to_be_in_viewport(ratio=1)
    line_tick(box, "list-10").click()
    expect(line_tick(box, "list-10")).not_to_be_checked()
    settle(page)
    assert side.evaluate("el => el.scrollTop") == before
    box.get_by_role("button", name="Move list-11: arrow up or down").scroll_into_view_if_needed()
    at, touch = box_of(box.get_by_role("button", name="Move list-11: arrow up or down")), page.context.new_cdp_session(page)
    x, y = at["x"] + at["width"] / 2, at["y"] + at["height"] / 2
    finger = lambda kind, *at: touch.send("Input.dispatchTouchEvent", {"type": kind, "touchPoints": [{"x": x, "y": y} for y in at]})  # noqa: E731
    finger("touchStart", y)
    for up in (20, 60):
        finger("touchMove", y - up)
    finger("touchMove", 20)
    expect(box.locator(".nav-edit-row:not([data-fixed])").first).to_have_class(re.compile("is-dragging"))
    with page.expect_response("**/tasks/pin-order"):
        finger("touchEnd")
    settle(page)
    assert lines_ticked(box) == ["list-11", *[f"list-{i:02}" for i in range(10)]]
    box.get_by_role("button", name="Done").click()
    account = page.locator(".sidebar .top-user")
    assert box_of(account)["y"] >= box_of(page.locator(".lists-rail"))["y"] + box_of(page.locator(".lists-rail"))["height"]   # after it, not over it
    account.click()
    expect(page.locator(".module-menu[aria-label=Account]")).to_be_visible()


def test_a_finger_has_the_sidebars_line_height(new_page, wiki):
    page = new_page(viewport={"width": 1280, "height": 900}, has_touch=True, is_mobile=True)
    make_list(page, "list0", pin=True)
    make_list(page, "list1")
    page.goto("/tasks?list=list0")
    want = box_of(page.locator(".sidebar .module-link[data-module=wiki]"))["height"]
    assert want == 40
    for sel in (".lists-rail-all", ".lists-rail [aria-current]", ".nav-dots[data-of=more-lists]"):
        assert box_of(page.locator(sel))["height"] == want, sel


def test_a_page_still_sharing_brings_no_inbox_with_a_list_made(new_page, wiki, base_url):
    # Another tab turned sharing mode off; this one's is on until it is loaded
    # again, and a list made here asks for the switcher of now.
    page = new_page(viewport=BIG)
    make_list(page, "garden")
    sharing = {"name": "zone-sharing", "url": base_url}
    page.context.add_cookies([{**sharing, "value": "1"}])
    page.goto("/tasks")
    page.context.add_cookies([{**sharing, "value": "0"}])
    with page.expect_response("**/tasks/pin-list") as got:
        page.evaluate("document.dispatchEvent(new CustomEvent('zone:list-made', { detail: { ref: 'garden' } }))")
    assert 'data-place="inbox"' in got.value.text()
    settle(page)
    expect(page.locator("html.sharing .lists-rail")).to_have_count(1)
    expect(page.locator('[data-place="inbox"]')).to_have_count(0)
