"""The task lists in the sidebar (docs/spec/tasks.md, The lists in the
sidebar): every list a line under Tasks, the row of pills hidden there;
their counts, the pins dragged up and down, More lists, the find field and
the lists new to this browser; and elsewhere the row as one line that
scrolls and fades. What the row does otherwise is in test_tasks.py."""

import re
from datetime import date

import pytest
from playwright.sync_api import expect

from conftest import PHONE, TABLET, box_of, list_page, make_list, settle, still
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
    # The views (My tasks, the Inbox, All tasks), the pins, every other list A–Z under More lists.
    page.locator(".lists-rail-more").click()
    expect(rail_names(page)).to_have_text(["My tasks", "Inbox", "All tasks", "shop", "garden", "work"])
    expect(rail.locator(".lists-rail-head")).to_have_count(0)
    # One line of the whole sidebar is shaded.
    assert page.locator('.sidebar [aria-current="page"]:visible').count() == 1
    shop = rail.locator('[data-place="list:shop"]')
    expect(shop).to_have_attribute("aria-current", "page")
    expect(shop.locator("svg")).to_have_count(0)                  # no pin: the heading says it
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
    # A line goes to its list.
    rail.locator('[data-place="list:work"]').click()
    page.wait_for_url(re.compile(r"/tasks\?list=work$"))
    expect(page.locator('.lists-rail [aria-current]')).to_have_attribute("data-place", "list:work")
    page.locator(".lists-rail-all").click()
    page.wait_for_url(re.compile(r"/tasks$"))
    expect(page.locator(".lists-rail-all")).to_have_attribute("aria-current", "page")
    # Narrower: the row of pills again, no lines.
    page.set_viewport_size(TABLET)
    expect(rail).to_be_hidden()
    expect(page.locator(".tasks-places")).to_be_visible()


def test_the_lines_show_with_the_sidebars_names(new_page, wiki):
    # Beside the page from 1024px, with no right column at any width (a
    # list's Backlinks at the end and in the breadcrumb's chip); the row of
    # pills below, collapsed, and beside a page the sidebar is open over.
    page = new_page(viewport={"width": 1440, "height": 800})
    page.goto("/tasks")                                  # no list: the one line
    expect(rail_names(page)).to_have_text(["All tasks"])
    list_page(page, wiki, "main/shop", "# Shop\n\n[[tasks: list=shop pin=1]]\n")
    make_list(page, "work")
    page.goto("/tasks?list=shop")
    rail, row = page.locator(".lists-rail"), page.locator(".tasks-places")
    for width in (1023, 1024, 1259, 1260, 1600):
        page.set_viewport_size({"width": width, "height": 800})
        expect(rail).to_be_visible(visible=width >= 1024)
        expect(row).to_be_visible(visible=width < 1024)
        expect(page.locator(".page-foot #backlinks a")).to_have_text(["Shop"])
        expect(page.locator(".breadcrumb-right")).to_be_visible()
        expect(page.locator(".rail")).to_have_count(0)
    tasks, first = box_of(page.get_by_role("button", name="Tasks", exact=True)), box_of(rail)
    wiki_line = box_of(page.locator(".sidebar .module-link[data-module=wiki]"))
    assert wiki_line["y"] + wiki_line["height"] < tasks["y"] and tasks["y"] + tasks["height"] <= first["y"]
    page.set_viewport_size({"width": 800, "height": 800})
    page.locator(".sidebar-toggle").click()
    expect(rail).to_be_visible()
    expect(row).to_be_visible()
    # Another view has My tasks and the list last shown, which leads back.
    page.set_viewport_size({"width": 1440, "height": 800})
    page.goto("/notes")
    expect(rail_names(page)).to_have_text(["My tasks", "shop"])
    page.locator(".lists-rail-item", has_text="shop").click()
    page.wait_for_url(re.compile(r"/tasks\?list=shop$"))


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
    # pills out of sight fades, and More's panel hangs under More, inside
    # the row, even with More scrolled out of sight.
    page = new_page(viewport=TABLET)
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


def test_your_lists_and_other_lists(new_page, wiki, monkeypatch):
    from tests import settings
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", ""), "bob": ("pw", "")})
    page = new_page(viewport=BIG)
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    make_list(page, "team")
    make_list(page, "errands", private=True)
    page.goto("/tasks")
    rail = page.locator(".lists-rail")
    expect(rail.locator(".lists-rail-head")).to_have_text(["Your lists", "Other lists"])
    # Hers (a private list) first, then the lists for everyone she has nothing in.
    rest = rail.locator(".lists-rail-rest .lists-rail-item, .lists-rail-rest .lists-rail-head").all_text_contents()
    assert rest.index("Private / errands") < rest.index("Other lists") < rest.index("team"), rest
    # Its lock after the name, which starts where the others' do.
    mine = rail.locator('[data-place="list:private/errands"]')
    expect(mine.locator(".lists-rail-mark")).to_have_count(1)
    assert box_of(mine.locator(".lists-rail-mark"))["x"] > box_of(mine.locator(".lists-rail-name"))["x"]
    assert round(box_of(mine.locator(".lists-rail-name"))["x"]) == round(box_of(rail.locator('[data-place="list:team"] .lists-rail-name'))["x"])
    expect(rail.locator('[data-place="inbox"] svg')).to_have_count(0)   # the Inbox, always hers, has no lock here


def test_dragging_a_pin_in_the_sidebar_reorders_the_pins(new_page, wiki):
    page = new_page(viewport=BIG)
    for name in ("a", "b", "c"):
        make_list(page, name, pin=True)
    page.goto("/tasks")
    line = lambda name: page.locator(f'.lists-rail [data-place="list:{name}"]')
    expect(line("a")).to_have_attribute("draggable", "true")
    expect(page.locator('.lists-rail [data-place="mine"]')).not_to_have_attribute("draggable", "true")
    with page.expect_response("**/tasks/pin-order") as saved:
        line("c").drag_to(line("a"), target_position={"x": 20, "y": 2})     # onto a's top half: above it
    assert saved.value.ok
    expect(rail_names(page)).to_have_text(["My tasks", "Inbox", "All tasks", "c", "a", "b"])
    assert '"pinned": ["c", "a", "b"]' in own_tasks_file(wiki.root, "lists.json").read_text()   # the pins are tester's


ROW, LINES = ".tasks-places a.tasks-place-pinned", ".lists-rail-pins .lists-rail-item"


def _pins(page, copy):
    return page.locator(copy).evaluate_all("all => all.map(a => a.dataset.place.slice('list:'.length))")


def _drag_first(page, copy, name):
    """Drags the pin name before the first of copy, the row or the lines."""
    first = page.locator(copy).first
    if copy == ROW:
        page.locator(f'{copy}[data-place="list:{name}"]').drag_to(first, target_position={"x": 2, "y": 10})
    else:
        page.locator(f'{copy}[data-place="list:{name}"]').drag_to(first, target_position={"x": 20, "y": 2})


@pytest.mark.parametrize("over, copies", [(False, (LINES, ROW)), (False, (ROW, LINES)), (True, (LINES, ROW)), (True, (ROW, LINES))])
def test_the_row_and_the_lines_keep_one_order_of_the_pins(new_page, wiki, over, copies):
    page = new_page(viewport=TABLET if over else {"width": 1280, "height": 900})
    for name in ("a", "b", "c"):
        make_list(page, name, pin=True)
    page.goto("/tasks")

    def show(copy):
        """By b: the lines beside or over the page, or the row."""
        if (page.locator(".sidebar-toggle").get_attribute("aria-expanded") == "true") != (copy == LINES):
            page.keyboard.press("b")
        expect(page.locator(copy).first).to_be_visible()

    posted = []
    page.on("request", lambda r: posted.append(r.post_data) if r.url.endswith("/tasks/pin-order") else None)
    for copy, name in zip(copies, ("c", "b")):
        show(copy)
        with page.expect_response("**/tasks/pin-order"):
            _drag_first(page, copy, name)
    assert posted == ["list=c&list=a&list=b", "list=b&list=c&list=a"]
    assert _pins(page, ROW) == _pins(page, LINES) == ["b", "c", "a"]
    # Refused, both are as they were.
    page.route("**/tasks/pin-order", lambda route: route.fulfill(status=500))
    with page.expect_response("**/tasks/pin-order"):
        _drag_first(page, copies[1], "a")
    still(page)
    assert _pins(page, ROW) == _pins(page, LINES) == ["b", "c", "a"]


def test_pin_orders_are_saved_one_at_a_time(new_page, wiki):
    """A second drag before the first is saved waits for it, so the last drag
    is the order kept; refused, the pins are as last saved."""
    page = new_page(viewport={"width": 1280, "height": 900})
    for name in ("a", "b", "c"):
        make_list(page, name, pin=True)
    page.goto("/tasks")
    held = []
    page.route("**/tasks/pin-order", lambda route: held.append(route))

    def answer(n, **how):
        page.wait_for_timeout(300)
        assert len(held) == n
        held[-1].fulfill(**how)

    _drag_first(page, LINES, "c")
    _drag_first(page, LINES, "b")
    answer(1, status=200)
    answer(2, status=500)
    page.wait_for_timeout(300)
    assert [r.request.post_data for r in held] == ["list=c&list=a&list=b", "list=b&list=c&list=a"]
    assert _pins(page, ROW) == _pins(page, LINES) == ["c", "a", "b"]


def _many_lists(page):
    for i in range(8):
        make_list(page, f"list{i}")


def test_many_lists_are_folded_and_found_by_name(new_page, wiki):
    page = new_page(viewport=BIG)
    _many_lists(page)
    page.goto("/tasks")
    more, field = page.locator(".lists-rail-more"), page.locator(".lists-rail-filter")
    lines = page.locator(".lists-rail-rest .lists-rail-item:visible")
    expect(more).to_be_visible()
    expect(lines).to_have_count(0)
    expect(field).to_be_hidden()
    more.click()
    expect(lines).to_have_count(8)
    field.fill("list3")
    expect(lines).to_have_text(["list3"])
    expect(page.locator(".lists-rail-all")).to_be_visible()
    field.press("Escape")                                   # empties it
    expect(field).to_have_value("")
    expect(lines).to_have_count(8)
    make_list(page, "herbs", pin=True)                      # made on the page: there at once, More lists still open
    page.evaluate("document.dispatchEvent(new CustomEvent('zone:list-made', { detail: { ref: 'herbs' } }))")
    expect(page.locator(".lists-rail-pins .lists-rail-name")).to_have_text(["herbs"])
    expect(lines).to_have_count(8)
    # A pin whose answer comes while something is typed here leaves it, and the focus.
    held = []
    page.route("**/tasks/pin-list", lambda r: held.append(r), times=1)
    lists_pin(page).click()
    menu = page.locator(PIN_LISTS)
    menu.get_by_role("searchbox").fill("#herb")
    expect(menu.get_by_role("menuitemcheckbox")).to_have_text(["herbs"])
    with page.expect_request("**/tasks/pin-list"):
        menu.get_by_role("menuitemcheckbox").click()
    page.keyboard.press("Escape")
    field.fill("list3")
    held[0].continue_()
    expect(page.locator(".lists-rail-pins")).to_have_count(0)
    expect(field).to_be_focused()
    expect(field).to_have_value("list3")
    expect(lines).to_have_text(["list3"])
    field.press("Enter")
    page.wait_for_url(re.compile(r"/tasks\?list=list3$"))
    expect(page.locator(".lists-rail-rest [aria-current]")).to_be_visible()     # open: it shows one of them


def test_folding_tasks_empties_the_find_field_and_keeps_the_current_line(new_page, wiki):
    page = new_page(viewport=BIG)
    _many_lists(page)
    page.goto("/tasks?list=list0")
    tasks = page.locator('.nav-section[data-section="tasks"]')
    names, heading = tasks.locator(".lists-rail-name:visible"), tasks.locator(".sidebar-heading")
    field = page.locator(".lists-rail-filter")
    before = names.all_inner_texts()
    field.fill("list3")
    expect(page.locator(".lists-rail-rest [aria-current]")).to_be_hidden()
    heading.click()
    expect(names).to_have_text(["list0"])
    heading.click()
    expect(field).to_have_value("")
    expect(names).to_have_text(before)


PIN_LISTS = '.spaces-menu[data-module="pin-lists"]'


def lists_pin(page):
    return page.locator('.nav-section[data-section="tasks"] > .nav-pin')


def test_the_pin_at_tasks_shows_as_the_one_at_spaces(new_page, wiki):
    """On the heading's line, with the focus, on a touch screen always; not
    folded, nor on the strip, nor on another view, nor without scripts. There
    once the first list is made on the page."""
    page = new_page(viewport={"width": 1280, "height": 800})
    page.goto("/tasks")
    pin, heading = lists_pin(page), page.get_by_role("button", name="Tasks", exact=True)
    expect(pin).to_be_hidden()
    list_ = page.request.post("/api/tasks/lists", data={"name": "shop"}).json()
    page.evaluate("list => document.dispatchEvent(new CustomEvent('zone:list-made', { detail: list }))", list_)
    page.mouse.move(900, 400)
    expect(pin).to_be_visible()
    expect(pin).to_have_css("opacity", "0")
    heading.hover()
    expect(pin).to_have_css("opacity", "1")
    line, at = box_of(heading), box_of(pin)
    assert at["y"] == line["y"] and at["height"] == line["height"] and at["x"] + at["width"] == line["x"] + line["width"]
    pin.click()
    expect(page.locator(PIN_LISTS).get_by_role("menuitemcheckbox")).to_have_text(["shop"])
    expect(heading).to_have_attribute("aria-expanded", "true")
    page.keyboard.press("Escape")
    page.mouse.move(900, 400)
    expect(pin).to_be_focused()
    expect(pin).to_have_css("opacity", "1")
    heading.click()
    expect(pin).to_be_hidden()
    heading.click()
    page.set_viewport_size(TABLET)
    expect(pin).to_be_hidden()
    page.set_viewport_size({"width": 1280, "height": 800})
    page.goto("/notes")
    expect(pin).to_have_count(0)
    state = page.context.storage_state()
    touch = new_page(viewport={"width": 1280, "height": 800}, has_touch=True, is_mobile=True, storage_state=state)
    touch.goto("/tasks")
    expect(lists_pin(touch)).to_have_css("opacity", "1")
    assert box_of(lists_pin(touch))["height"] == 40
    plain = new_page(java_script_enabled=False, viewport={"width": 1280, "height": 800}, storage_state=state)
    plain.goto("/tasks", ready=False, settled=False)
    expect(plain.locator(".lists-rail")).to_be_visible()
    expect(lists_pin(plain)).to_be_hidden()


def test_a_list_is_pinned_from_the_heading(new_page, wiki):
    """A row of Pin lists pins its list, last, or unpins it, by a click, Enter
    or Space: the list stays open, and the sidebar's lines, More lists and the
    list's own ⋯ menu follow, the view last shown stays. Enter in the find
    field goes to the first list left and pins nothing, held neither. One that
    isn't kept says so and changes nothing."""
    page = new_page(viewport={"width": 1280, "height": 800})
    for name, for_ in (("shed", ""), ("shop", ""), ("work", ""), ("shop", "private")):
        assert page.request.post("/api/tasks/lists", data={"name": name, "for": for_}).ok
        assert page.request.post("/tasks/pin-list", form={"list": f"private/{name}" if for_ else name, "pin": "0"}, max_redirects=0).status == 302
    page.goto("/tasks?list=work")
    pins, rest = page.locator(".lists-rail-pins .lists-rail-name"), page.locator(".lists-rail-rest .lists-rail-name")
    menu = page.locator(PIN_LISTS)
    row = lambda name: menu.get_by_role("menuitemcheckbox", name=name, exact=True)  # noqa: E731
    find, own = menu.get_by_role("searchbox"), page.locator('form[action="/tasks/pin-list"] button')
    lists_pin(page).focus()
    for key in ("Enter", "Space", "ArrowDown"):
        page.keyboard.press(key)
        expect(find).to_be_focused()
        page.keyboard.press("Escape")
        expect(lists_pin(page)).to_be_focused()
    lists_pin(page).click()
    expect(menu.get_by_role("menuitemcheckbox")).to_have_text(["shed", "shop", "work", "Private / shop"])
    expect(menu.get_by_role("menuitem")).to_have_count(0)
    row("work").click()
    expect(pins).to_have_text(["work"])
    expect(own).to_have_text(["Unpin"])
    row("Private / shop").click()
    expect(pins).to_have_text(["work", "Private / shop"])                    # last, not by name
    expect(rest).to_have_text(["shed", "shop"])
    expect(row("Private / shop")).to_have_attribute("aria-checked", "true")
    expect(row("shop")).to_have_attribute("aria-checked", "false")
    expect(menu).to_be_visible()
    # The keyboard: found by typing, a held Enter pins nothing, one pressed there does, Space unpins.
    sent = []
    page.on("request", lambda r: sent.append(r.url) if r.url.endswith("/tasks/pin-list") else None)
    find.fill("she")
    expect(menu.get_by_role("menuitemcheckbox")).to_have_text(["shed"])
    for _ in range(3):
        page.keyboard.down("Enter")
    page.keyboard.up("Enter")
    expect(row("shed")).to_be_focused()
    settle(page)
    assert sent == []
    for key, there in (("Enter", ["work", "Private / shop", "shed"]), ("Space", ["work", "Private / shop"])):
        page.keyboard.press(key)
        expect(pins).to_have_text(there)
        expect(row("shed")).to_have_attribute("aria-checked", str(len(there) == 3).lower())
        expect(row("shed")).to_be_focused()
    for answer, said in ((lambda r: r.fulfill(status=507, json={"error": "The wiki is full."}), "The wiki is full."),
                         (lambda r: r.fulfill(status=200, content_type="text/html", body="<h1>Sign in</h1>"), "Pin not saved"),
                         (lambda r: r.abort(), "Pin not saved: no answer from Zonewiki")):
        page.route("**/tasks/pin-list", answer, times=1)
        row("shed").click()
        expect(page.get_by_text(said, exact=True)).to_be_visible()
        expect(row("shed")).to_have_attribute("aria-checked", "false")
        expect(pins).to_have_text(["work", "Private / shop"])
    # Saved, but the page can't be read after it: not called unsaved. The next pin's page says it.
    page.route("**/tasks?list=work", lambda r: r.fulfill(status=500, body="no"), times=1)
    row("shed").click()
    expect(page.get_by_text("Reload the page to see whether the pin was saved.", exact=True)).to_be_visible()
    # A list made elsewhere has its row with the next pin; one deleted there is told in words, and goes with the next.
    assert page.request.post("/api/tasks/lists", data={"name": "attic"}).ok
    find.fill("")
    row("shop").click()
    expect(menu.get_by_role("menuitemcheckbox")).to_have_text(["attic", "shed", "shop", "work", "Private / shop"])
    expect(row("shop")).to_be_focused()
    expect(row("shed")).to_have_attribute("aria-checked", "true")
    assert page.request.post("/tasks/delete-list", form={"list": "attic"}, max_redirects=0).status == 302
    row("attic").click()
    expect(page.get_by_text("There is no such list among yours.", exact=True)).to_be_visible()
    for name in ("shop", "shed"):
        row(name).click()
        expect(row(name)).to_have_attribute("aria-checked", "false")
    expect(row("attic")).to_have_count(0)
    expect(pins).to_have_text(["work", "Private / shop"])
    # The view last shown is still this one, not the list pinned last.
    page.goto("/notes")
    expect(rail_names(page)).to_have_text(["My tasks", "work"])
    # Pinned by the ⋯ menu: the row says so.
    page.goto("/tasks?list=work")
    page.locator(".page-menu-btn").click()
    page.locator("#list-unpin-btn").click()
    expect(pins).to_have_text(["Private / shop"])
    lists_pin(page).click()
    expect(row("work")).to_have_attribute("aria-checked", "false")
    row("Private / shop").click()
    expect(page.locator(".lists-rail-pins")).to_have_count(0)                # no pin left
    expect(rest).to_have_text(["Private / shop", "shed", "shop", "work"])


def test_a_new_list_is_marked_until_its_line_has_shown(new_page, wiki):
    page = new_page(viewport=BIG)
    make_list(page, "list0")
    page.goto("/tasks")
    expect(page.locator(".lists-rail .lists-more-new")).to_have_count(0)    # a first visit knows them all
    make_list(page, "garden")
    mark = page.locator('.lists-rail [data-place="list:garden"] .lists-more-new')
    dots = page.locator(".lists-more-btn.has-new, .lists-rail-more.has-new")
    page.goto("/tasks")
    expect(mark).to_have_text("new")
    expect(dots).to_have_count(0)
    page.reload()
    expect(mark).to_have_count(0)
    # Folded, it hasn't shown: a dot on More lists, until that is open.
    for i in range(1, 8):
        make_list(page, f"list{i}")
    for _ in range(2):
        page.goto("/tasks")
        expect(page.locator(".lists-rail-more")).to_have_class(re.compile("has-new"))
    page.locator(".lists-rail-more").click()
    expect(page.locator(".lists-rail .lists-more-new:visible")).to_have_count(7)
    expect(dots).to_have_count(0)
    page.goto("/tasks")
    expect(page.locator(".lists-rail .lists-more-new")).to_have_count(0)
    # Nor has it beside the strip, until the sidebar opens over the page.
    page.set_viewport_size(TABLET)
    page.request.post("/tasks/pin-list", form={"list": "list0", "pin": "1"})
    page.request.post("/tasks/pin-list", form={"list": "list1", "pin": "1"})
    make_list(page, "attic")
    page.goto("/tasks?list=list2")
    expect(page.locator(".lists-more-btn")).to_have_class(re.compile("has-new"))
    page.locator(".sidebar-toggle").click()
    expect(dots).to_have_count(0)


@pytest.mark.parametrize("over", [True, False])
def test_more_lists_and_its_field_have_their_keys_with_a_task_selected(new_page, wiki, over):
    page = new_page(viewport=TABLET if over else BIG)
    _many_lists(page)
    page.request.post("/api/tasks", data={"title": "Dig", "list": "list0"})
    writes = []
    page.on("request", lambda r: writes.append(r.url) if r.method != "GET" else None)
    page.goto("/tasks?view=open")
    page.locator(".task-item .task-title").first.click()
    expect(page.locator(".task-item.task-selected")).to_have_count(1)
    if over:
        page.locator(".sidebar-toggle").click()
    more, field = page.locator(".lists-rail-more"), page.locator(".lists-rail-filter")
    more.focus()
    for key in ("Enter", "Enter", "Space"):                 # open, shut, open
        page.keyboard.press(key)
    expect(field).to_be_visible()
    page.keyboard.press("Tab")
    expect(field).to_be_focused()
    page.keyboard.type("list3")
    expect(page.locator(".lists-rail-rest .lists-rail-item:visible")).to_have_text(["list3"])
    page.keyboard.press("Escape")                           # the field's first
    expect(field).to_have_value("")
    expect(field).to_be_visible()
    expect(page.locator(".sidebar.over")).to_have_count(int(over))
    page.keyboard.press("Escape")
    expect(page.locator(".sidebar.over")).to_have_count(0)
    expect(page.locator(".task-item.task-selected")).to_have_count(1)
    assert writes == []


def test_a_long_sidebar_scrolls_to_the_current_list_and_the_account(new_page, wiki, monkeypatch):
    from tests import settings
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "")})
    page = new_page(viewport={"width": 1280, "height": 500}, has_touch=True)
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    for i in range(12):
        make_list(page, f"list-{i:02}")
    page.goto("/tasks?list=list-11")
    line = page.locator(".lists-rail [aria-current]")
    expect(line).to_be_in_viewport(ratio=1)
    assert page.evaluate("scrollY") == 0
    assert page.evaluate("document.documentElement.scrollWidth") <= 1280
    # A pin leaves the sidebar where it was scrolled to, the current line out of sight.
    page.locator(".sidebar").evaluate("el => { el.scrollTop = 0; }")
    lists_pin(page).click()
    page.locator(PIN_LISTS).get_by_role("menuitemcheckbox", name="list-11").click()
    expect(page.locator(PIN_LISTS).get_by_role("menuitemcheckbox", name="list-11")).to_have_attribute("aria-checked", "true")
    settle(page)
    assert page.locator(".sidebar").evaluate("el => el.scrollTop") == 0
    page.keyboard.press("Escape")
    account = page.locator(".sidebar .top-user")
    assert box_of(account)["y"] >= box_of(page.locator(".lists-rail"))["y"] + box_of(page.locator(".lists-rail"))["height"]   # after it, not over it
    account.click()
    expect(page.locator(".module-menu[aria-label=Account]")).to_be_visible()


def test_a_finger_has_the_sidebars_line_height(new_page, wiki):
    page = new_page(viewport={"width": 1280, "height": 900}, has_touch=True, is_mobile=True)
    _many_lists(page)
    page.goto("/tasks?list=list0")
    want = box_of(page.locator(".sidebar .module-link[data-module=wiki]"))["height"]
    assert want == 40
    for sel in (".lists-rail-all", ".lists-rail-more", ".lists-rail-filter", ".lists-rail-rest [aria-current]"):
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
    with page.expect_response(lambda r: r.url.endswith("/tasks")) as got:
        page.evaluate("document.dispatchEvent(new CustomEvent('zone:list-made', { detail: { ref: 'garden' } }))")
    assert 'data-place="inbox"' in got.value.text()
    settle(page)
    expect(page.locator("html.sharing .lists-rail")).to_have_count(1)
    expect(page.locator('[data-place="inbox"]')).to_have_count(0)
