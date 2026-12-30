"""The task lists in the sidebar (docs/spec/tasks.md, The lists in the
sidebar): their lines under Tasks on every page, the row of pills hidden there;
their counts, the pins dragged up and down, the menu More lists and
the lists new to this browser; and elsewhere the row as one line that
scrolls and fades. What the row does otherwise is in test_tasks.py."""

import re
from datetime import date

import pytest
from playwright.sync_api import expect

from conftest import PHONE, TABLET, box_of, list_page, make_list, settle, still
from editor_driver import page_editor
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
    # Elsewhere the strip's Tasks goes back to the view last shown.
    page.goto("/notes")
    page.locator('.sidebar .module-link[data-module="tasks"]').click()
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


def test_a_lists_lock_stands_after_its_name(new_page, wiki, monkeypatch):
    from tests import settings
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
    is the order kept; refused, the pins are as last saved. A pin in the menu
    and a list made on the page wait too: no older answer undoes what shows."""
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

    # A pin while an order is on its way.
    page.unroute("**/tasks/pin-order")
    make_list(page, "d")
    page.goto("/tasks")
    pin = page.locator(MORE).get_by_role("menuitemcheckbox", name="Pin d to the sidebar")
    page.route("**/tasks/pin-order", lambda route: held.append(route), times=1)
    _drag_first(page, LINES, "c")
    more_lists(page).click()
    pin.click()
    page.wait_for_timeout(300)
    held[-1].continue_()
    expect(pin).to_have_attribute("aria-checked", "true")
    assert _pins(page, ROW) == _pins(page, LINES) == ["c", "a", "b", "d"]
    # An order, and a list made, while a pin is.
    page.route("**/tasks/pin-list", lambda route: held.append((route, route.fetch())), times=1)
    pin.click()
    page.keyboard.press("Escape")
    _drag_first(page, LINES, "b")
    made = page.request.post("/api/tasks/lists", data={"name": "e"}).json()
    page.evaluate("list => document.dispatchEvent(new CustomEvent('zone:list-made', { detail: list }))", made)
    page.wait_for_timeout(300)
    route, answered = held[-1]
    page.route("**/tasks/pin-order", lambda route: held.append(route), times=1)
    route.fulfill(response=answered)
    page.wait_for_timeout(300)
    assert _pins(page, LINES) == ["b", "c", "a"]
    held[-1].continue_()
    expect(page.locator(LINES)).to_have_text(["b", "c", "a", "e"])
    page.reload()
    assert _pins(page, ROW) == _pins(page, LINES) == ["b", "c", "a", "e"]


MORE = '.spaces-menu[data-module="more-lists"]'


def more_lists(page):
    return page.locator(".nav-more[data-of=more-lists]")


def test_the_first_list_made_on_a_page_brings_the_dots(new_page, wiki):
    """On a page and on the Tasks page, whose row comes too; the strip has none."""
    page = new_page(viewport={"width": 1280, "height": 800})
    page.goto("/notes")
    expect(more_lists(page)).to_be_hidden()
    for path, name, names in (("/notes", "shop", ["shop"]), ("/tasks", "attic", ["shop", "attic"])):
        page.goto(path)
        made = page.request.post("/api/tasks/lists", data={"name": name}).json()
        page.evaluate("list => document.dispatchEvent(new CustomEvent('zone:list-made', { detail: list }))", made)
        expect(rail_names(page)).to_have_text(["My tasks", "Inbox", "All tasks", *names])
        expect(page.locator(".tasks-places-group > a.tasks-place-pinned")).to_have_count(len(names) if path == "/tasks" else 0)
    more_lists(page).click()
    expect(page.locator(MORE).get_by_role("menuitem")).to_have_text(["attic", "shop"])
    page.keyboard.press("Escape")
    expect(more_lists(page)).to_be_focused()
    page.set_viewport_size(TABLET)
    expect(more_lists(page)).to_be_hidden()


def test_a_list_is_pinned_from_the_menu(new_page, wiki):
    """A row's pin pins its list, last, or unpins it: the menu stays open, and
    the sidebar's lines and the list's own ⋯ menu follow, the view last shown
    stays. One that isn't kept says so and changes nothing."""
    page = new_page(viewport={"width": 1280, "height": 800})
    for name, for_ in (("shed", ""), ("shop", ""), ("work", ""), ("shop", "private")):
        assert page.request.post("/api/tasks/lists", data={"name": name, "for": for_}).ok
        assert page.request.post("/tasks/pin-list", form={"list": f"private/{name}" if for_ else name, "pin": "0"}, max_redirects=0).status == 302
    page.goto("/tasks?list=work")
    views, menu = ["My tasks", "Inbox", "All tasks"], page.locator(MORE)
    row = lambda name: menu.get_by_role("menuitemcheckbox", name=f"Pin {name} to the sidebar", exact=True)  # noqa: E731
    find, own = menu.get_by_role("searchbox"), page.locator('form[action="/tasks/pin-list"] button')
    expect(rail_names(page)).to_have_text([*views, "shed", "shop", "work", "Private / shop"])
    more_lists(page).click()
    expect(menu.get_by_role("menuitem")).to_have_text(["shed", "shop", "work", "Private / shop"])
    expect(menu.locator("[aria-current=page]")).to_have_text("work")
    row("work").click()
    expect(rail_names(page)).to_have_text([*views, "work"])
    expect(own).to_have_text(["Unpin"])
    row("Private / shop").click()
    row("shed").click()
    expect(rail_names(page)).to_have_text([*views, "work", "Private / shop", "shed"])      # last, not by name
    expect(row("Private / shop")).to_have_attribute("aria-checked", "true")
    expect(row("shop")).to_have_attribute("aria-checked", "false")
    row("work").click()
    expect(own).to_have_text(["Pin"])
    expect(rail_names(page)).to_have_text([*views, "Private / shop", "shed", "work"])      # the one on screen
    expect(menu).to_be_visible()
    expect(row("work")).to_be_focused()
    row("shed").click()
    pins = [*views, "Private / shop", "work"]
    expect(rail_names(page)).to_have_text(pins)
    for answer, said in ((lambda r: r.fulfill(status=507, json={"error": "The wiki is full."}), "The wiki is full."),
                         (lambda r: r.fulfill(status=200, content_type="text/html", body="<h1>Sign in</h1>"), "Can't tell whether the pin was saved"),
                         (lambda r: r.abort(), "Can't tell whether the pin was saved: no answer from Zonewiki")):
        page.route("**/tasks/pin-list", answer, times=1)
        row("shed").click()
        expect(page.get_by_text(said, exact=True)).to_be_visible()
        expect(row("shed")).to_have_attribute("aria-checked", "false")
        expect(rail_names(page)).to_have_text(pins)
    # A list made elsewhere has its row with the next pin; one deleted there is told in words, and goes with the next.
    assert page.request.post("/api/tasks/lists", data={"name": "attic"}).ok
    row("shop").click()
    expect(menu.get_by_role("menuitem")).to_have_text(["attic", "shed", "shop", "work", "Private / shop"])
    expect(row("shop")).to_be_focused()
    assert page.request.post("/tasks/delete-list", form={"list": "attic"}, max_redirects=0).status == 302
    row("attic").click()
    expect(page.get_by_text("There is no such list among yours.", exact=True)).to_be_visible()
    row("shop").click()
    expect(row("attic")).to_have_count(0)
    # A space renamed elsewhere: the rows that stay have its new name, their pins too.
    def renamed(route):
        got = route.fetch()
        route.fulfill(response=got, body=got.text().replace("Private / shop", "Den / shop"))
    page.route("**/tasks/pin-list", renamed, times=1)
    row("shop").click()
    expect(menu.get_by_role("menuitem")).to_have_text(["shed", "shop", "work", "Den / shop"])
    expect(row("Den / shop")).to_have_attribute("aria-checked", "true")
    # Sharing mode turned on elsewhere: the answer has no pins, and this one is saved.
    page.get_by_text("There is no such list among yours.").wait_for(state="detached")
    page.context.add_cookies([{"name": "zone-sharing", "value": "1", "url": page.url}])
    with page.expect_response("**/tasks/pin-list"):
        row("shed").click()
    expect(row("shed")).to_have_attribute("aria-checked", "true")
    still(page)
    assert page.locator(".raw-toast").all_inner_texts() == []
    page.context.clear_cookies(name="zone-sharing")
    page.reload()
    expect(rail_names(page)).to_have_text([*views, "Private / shop", "shop", "shed", "work"])
    # The view last shown is still this one, not the list pinned last.
    page.goto("/notes")
    expect(page.locator('.sidebar .module-link[data-module="tasks"]')).to_have_attribute("href", "/tasks?list=work")
    # Found by name, a row is a link; with Ctrl it opens another tab.
    more_lists(page).click()
    find.fill("#wor")
    expect(menu.locator('[role="menuitem"]:visible')).to_have_text(["work"])
    with page.context.expect_page() as opened:
        menu.get_by_role("menuitem", name="work").click(modifiers=["ControlOrMeta"])
    opened.value.close()
    more_lists(page).click()
    find.fill("wor")
    find.press("Enter")
    page.wait_for_url(re.compile(r"/tasks\?list=work$"))


def test_a_pin_leaves_what_is_typed_in_the_editor(new_page, wiki):
    page = new_page(viewport=BIG)
    for name in ("shed", "shop"):
        assert page.request.post("/api/tasks/lists", data={"name": name}).ok
    wiki.write("main/garden", "# Garden\n")
    page.goto("/edit/main/garden")
    text = page_editor(page)
    text.caret_after("Garden")
    text.type(" of tulips")
    more_lists(page).click()
    page.locator(MORE).get_by_role("menuitemcheckbox").first.click()
    expect(rail_names(page)).to_have_text(["My tasks", "Inbox", "All tasks", "shop"])
    text.expect_text(re.compile("Garden of tulips"))
    assert "/edit/main/garden" in page.url


def test_a_new_list_is_marked_until_its_line_has_shown(new_page, wiki):
    page = new_page(viewport=BIG)
    make_list(page, "list0")
    page.goto("/notes")
    expect(page.locator(".lists-more-new")).to_have_count(0)                # a first visit knows them all
    make_list(page, "garden")
    mark = page.locator('.lists-rail [data-place="list:garden"] .lists-more-new')
    dots = page.locator(".lists-more-btn.has-new, .nav-more.has-new")
    page.goto("/tasks")
    expect(mark).to_have_text("new")
    expect(dots).to_have_count(0)
    page.reload()
    expect(mark).to_have_count(0)
    # Without a line it hasn't shown: a dot on the ⋯, until its menu is open.
    page.request.post("/tasks/pin-list", form={"list": "list0", "pin": "1"}, max_redirects=0)
    make_list(page, "attic")
    for path in ("/tasks", "/notes"):
        page.goto(path)
        expect(more_lists(page)).to_have_class(re.compile("has-new"))
    more_lists(page).click()
    expect(page.locator(MORE).locator('[data-row="list:attic"] .lists-more-new')).to_be_visible()
    expect(dots).to_have_count(0)
    page.goto("/tasks")
    expect(page.locator(".lists-more-new")).to_have_count(0)
    # Nor has a line beside the strip, until the sidebar opens over the page.
    page.set_viewport_size(TABLET)
    page.request.post("/tasks/pin-list", form={"list": "list0", "pin": "0"}, max_redirects=0)
    make_list(page, "cellar")
    page.goto("/tasks")
    expect(page.locator(".lists-more-btn")).to_have_class(re.compile("has-new"))
    page.locator(".sidebar-toggle").click()
    expect(dots).to_have_count(0)


@pytest.mark.parametrize("over", [True, False])
def test_more_lists_has_its_keys_with_a_task_selected(new_page, wiki, over):
    page = new_page(viewport=TABLET if over else BIG)
    for i in range(3):
        make_list(page, f"list{i}")
    page.request.post("/api/tasks", data={"title": "Dig", "list": "list0"})
    writes = []
    page.on("request", lambda r: writes.append(r.url) if r.method != "GET" else None)
    page.goto("/tasks?view=open")
    page.locator(".task-item .task-title").first.click()
    expect(page.locator(".task-item.task-selected")).to_have_count(1)
    if over:
        page.locator(".sidebar-toggle").click()
    menu = page.locator(MORE)
    more_lists(page).focus()
    page.keyboard.press("Enter")
    expect(menu.get_by_role("searchbox")).to_be_focused()
    page.keyboard.press("ArrowDown")                        # a name: the task's keys do nothing
    expect(menu.get_by_role("menuitem", name="list0")).to_be_focused()
    page.keyboard.press("i")
    page.keyboard.press("Space")
    page.keyboard.press("ArrowRight")                       # its pin: Space and Enter press it
    pin = menu.get_by_role("menuitemcheckbox").first
    expect(pin).to_be_focused()
    page.keyboard.press("i")
    for key, now in (("Space", "true"), ("Enter", "false")):
        page.keyboard.press(key)
        expect(pin).to_have_attribute("aria-checked", now)
    assert [url.split("/tasks/")[1] for url in writes] == ["pin-list"] * 2, writes
    writes.clear()
    menu.get_by_role("searchbox").focus()
    page.keyboard.type("list2")
    expect(menu.locator('[role="menuitem"]:visible')).to_have_text(["list2"])
    page.keyboard.press("Escape")                           # the menu's first
    expect(menu).to_be_hidden()
    expect(page.locator(".sidebar.over")).to_have_count(int(over))
    if over:
        page.keyboard.press("Escape")
    else:
        expect(more_lists(page)).to_be_focused()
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
    more_lists(page).focus()
    page.keyboard.press("Enter")
    page.keyboard.press("ArrowDown")
    page.keyboard.press("Enter")
    page.wait_for_url(re.compile(r"/tasks\?list=list0$"))


def test_a_long_sidebar_scrolls_to_the_current_list_and_the_account(new_page, wiki, monkeypatch):
    from tests import settings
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
    # A pin leaves the sidebar where it was scrolled to.
    more_lists(page).click()
    before = page.locator(".sidebar").evaluate("el => el.scrollTop")
    assert before > 0
    page.locator(MORE).get_by_role("menuitemcheckbox", name="Pin list-11 ").click()
    expect(page.locator(MORE).get_by_role("menuitemcheckbox", name="Pin list-11 ")).to_have_attribute("aria-checked", "false")
    settle(page)
    assert page.locator(".sidebar").evaluate("el => el.scrollTop") == before
    page.keyboard.press("Escape")
    account = page.locator(".sidebar .top-user")
    assert box_of(account)["y"] >= box_of(page.locator(".lists-rail"))["y"] + box_of(page.locator(".lists-rail"))["height"]   # after it, not over it
    account.click()
    expect(page.locator(".module-menu[aria-label=Account]")).to_be_visible()


def test_a_finger_has_the_sidebars_line_height(new_page, wiki):
    page = new_page(viewport={"width": 1280, "height": 900}, has_touch=True, is_mobile=True)
    make_list(page, "list0")
    page.goto("/tasks?list=list0")
    want = box_of(page.locator(".sidebar .module-link[data-module=wiki]"))["height"]
    assert want == 40
    for sel in (".lists-rail-all", ".lists-rail [aria-current]", ".nav-more[data-of=more-lists]"):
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
