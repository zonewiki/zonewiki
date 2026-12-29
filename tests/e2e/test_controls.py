"""The controls' look (Styling guidelines in docs/spec/rendering.md): green is a
view's one main action, what is chosen has a neutral ground (and a frame in
high contrast), a button is as high whatever it is made of, and the task
list's header is as high as a finger needs on a phone, where its tabs scroll."""

from datetime import date

import pytest
from playwright.sync_api import expect

from conftest import TOUCH_PHONE, box_of, filter_field, make_list, still, wait_until
from test_tasks import tabs_edit_mine
from tests import settings

PICKED = "rgb(233, 230, 220)"   # --picked, light

VIEWS = ["/tasks", "/tasks?list=mine", "/notes", "/new", "/changes", "/search?q=board", "/uncommitted", "/page/main/board", "/edit/main/board",
         "/import", "/assistant", "/password", "/notifications", "/appearance", "/groups", "/spaces", "/usage", "/admin/users", "/admin/wiki", "/updates"]


@pytest.fixture()
def controls_wiki(wiki, monkeypatch):
    """A page with a task list, a group and a space to manage, someone who
    waits for Approve, mail: every row and form the views have."""
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1"), "bob": ("pw", "")})
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"role": "admin", "email": "alice@example.org"}})
    monkeypatch.setattr(settings, "ENV", {"ZONE_MAIL_SPOOL": "1"})
    wiki.write("main/board", "# Board\n\n[[tasks:]]\n")
    return wiki


def controls_sign_in(page, filled=False):
    """page as alice's; the wiki's group, space and list made unless filled."""
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    if filled:
        return page
    page.request.post("/groups", form={"name": "dev", "people": "bob"})
    page.request.post("/spaces", form={"name": "lab", "title": "Lab"})
    make_list(page, "chores")
    return page


def controls_filled(page):
    """The words of the filled buttons one sees: by their ground, not their class."""
    return page.evaluate("""() => {
        const probe = document.body.appendChild(document.createElement('i'));
        probe.style.color = 'var(--btn-primary)';
        const green = getComputedStyle(probe).color;
        probe.remove();
        return [...document.querySelectorAll('main :is(button, a, summary)')]
          .filter(e => e.checkVisibility() && getComputedStyle(e).backgroundColor === green)
          .map(e => e.getAttribute('aria-label') || e.textContent.trim()); }""")


def test_a_view_has_one_green_button_at_most(page, controls_wiki):
    controls_sign_in(page)
    seen = {}
    for view in VIEWS:
        assert page.goto(view).ok, view
        seen[view] = controls_filled(page)
    assert {v: b for v, b in seen.items() if len(b) > 1} == {}
    assert seen["/tasks"] == ["New task"] and seen["/notes"] == ["New note"] and seen["/edit/main/board"] == ["Done"]
    assert seen["/page/main/board"] == [], "a list in a page is not what the page is for"
    assert seen["/admin/wiki"] == [] and seen["/changes"] == [], "forms of equal weight; a filter"


def test_a_lists_new_task_in_a_page_works_as_a_plain_button(page, controls_wiki):
    controls_sign_in(page).goto("/page/main/board")
    new = page.locator(".tasks-header [aria-label='New task']")
    look = "e => { const s = getComputedStyle(e); return [s.backgroundColor, s.color, s.borderTopColor, s.boxShadow, s.minHeight]; }"
    plain = page.evaluate_handle("""() => { const b = document.createElement('button'); b.className = 'btn';
        document.querySelector('.tasks-toolbar').append(b); return b; }""")
    still(page)   # a button's colours come in by a transition
    assert new.evaluate(look) == plain.evaluate(look)
    page.keyboard.press("Tab")
    new.focus()
    ring, ground = new.evaluate("e => [getComputedStyle(e).outlineColor, getComputedStyle(e).backgroundColor]")
    assert ring == "rgb(47, 107, 88)" != ground


CHOSEN = [("/tasks?view=open&group=day", "#tasks-tabs .active"), ("/tasks?view=open&group=day", ".tasks-cut [aria-pressed=true]"),
          ("/tasks?list=mine", ".lists-rail-item[aria-current]"), ("/assistant", ".admin-tabs a[aria-current]"),
          ("/notes", ".module-link[aria-current]")]


def test_what_is_chosen_is_neutral_and_framed_in_high_contrast(new_page, controls_wiki):
    page = controls_sign_in(new_page(viewport={"width": 1440, "height": 900}))
    look = "e => { const s = getComputedStyle(e); return [s.backgroundColor, s.color, s.fontWeight]; }"
    for view, sel in CHOSEN:
        page.goto(view)
        chosen = page.locator(sel).locator("visible=true").first
        ground = "rgb(255, 255, 255)" if "tasks-cut" in sel else PICKED   # raised, on a strip of PICKED
        expect(chosen).to_have_css("background-color", ground)   # it comes in by a transition
        assert chosen.evaluate(look) == [ground, "rgb(29, 31, 28)", "600"], sel
    page.keyboard.press("Control+p")
    page.locator(".search-chip").nth(1).click()
    expect(page.locator(".search-chip[aria-pressed=true]")).to_have_css("background-color", PICKED)
    contrast = controls_sign_in(new_page(viewport={"width": 1440, "height": 900}, forced_colors="active"), filled=True)
    for view, sel in CHOSEN:
        contrast.goto(view)
        chosen = contrast.locator(sel).locator("visible=true").first
        assert chosen.evaluate("e => [getComputedStyle(e).outlineStyle, getComputedStyle(e).outlineWidth]") == ["solid", "2px"], sel
        others = contrast.locator(sel.replace(".active", "[role=tab]").replace("[aria-pressed=true]", "button").replace("[aria-current]", "")).locator("visible=true")
        assert others.evaluate_all("all => all.filter(e => getComputedStyle(e).outlineStyle === 'solid').length") == 1, sel
    # An icon drawn as a mask: in the text's colour, not the ground's.
    contrast.goto("/tasks?list=mine")
    icon, text = contrast.locator(".lists-rail-item").first.evaluate(
        "e => [getComputedStyle(e, '::before').backgroundColor, getComputedStyle(document.body).color]")
    assert icon == text
    # Clear borders are drawn there: the choices' has the ground's colour.
    border, ground = contrast.locator(".tasks-cut button").first.evaluate(
        "e => [getComputedStyle(e).borderTopColor, getComputedStyle(document.body).backgroundColor]")
    assert border == ground


def test_focus_on_what_is_chosen_shows_in_high_contrast(new_page, controls_wiki):
    page = controls_sign_in(new_page(viewport={"width": 1440, "height": 900}, forced_colors="active"))
    ring = "e => { const s = getComputedStyle(e); return [s.outlineStyle, s.outlineWidth]; }"
    for view, sel in CHOSEN:
        page.goto(view)
        chosen = page.locator(sel).locator("visible=true").first
        assert chosen.evaluate(ring) == ["solid", "2px"], sel
        page.keyboard.press("Shift")     # as from the keyboard
        chosen.focus()
        assert chosen.evaluate("e => e.matches(':focus-visible')") and chosen.evaluate(ring) == ["double", "5px"], sel
    # The focus on what holds it: /changes' Filter is a word in its <summary>.
    page.goto("/changes")
    page.locator(".changes-filter-box > summary").focus()
    page.keyboard.press("Enter")
    assert page.locator(".changes-filter-box[open] .changes-filter-btn").evaluate(ring) == ["double", "5px"]


def test_the_date_pickers_chosen_day_button_is_shaded(page, controls_wiki):
    controls_sign_in(page)
    assert page.request.post("/api/tasks", data={"title": "Water", "start_date": date.today().isoformat()}).ok
    page.goto("/tasks?view=open")
    page.locator(".task-item").hover()   # Today's section says the start: it shows under the pointer
    page.locator(".task-item .task-start-info").click()
    expect(page.locator(".dp-quick-btn.dp-selected")).to_have_css("background-color", PICKED)


def test_a_field_is_as_high_as_the_button_beside_it(new_page, controls_wiki):
    """In the forms of Users, Spaces, Changes, Password and the admin page. On a
    phone a field's letters are 16px (iOS zooms on less), its height the same."""
    fields = """() => [...document.querySelectorAll('main form')].flatMap(form => {
        const seen = sel => [...form.querySelectorAll(sel)].filter(e => e.checkVisibility() && e.getClientRects().length);
        if (!seen('.btn:not(.btn-sm)').length) return [];
        return seen('select, input:not([type=checkbox], [type=radio], .pick-input), .pick, .btn:not(.btn-sm)')
          .map(e => [e.name || e.className, e.getBoundingClientRect().height, e.matches('input, select') ? getComputedStyle(e).fontSize : '']); })"""
    for ctx, high in (({"viewport": {"width": 1440, "height": 900}}, 34), (TOUCH_PHONE, 36)):
        page = controls_sign_in(new_page(**ctx), filled=high != 34)
        for view, needs in (("/admin/users", {"name", "role", "pick"}), ("/spaces", {"roles-role", "roles-who", "title"}),
                            ("/changes?user=alice", {"user", "under", "since"}), ("/password", {"current"}), ("/admin/wiki", set())):
            page.goto(view)
            page.evaluate("""() => { document.querySelectorAll('details').forEach(d => { d.open = !d.matches('.user-remove'); }); }""")
            still(page)
            seen = page.evaluate(fields)
            assert needs <= {name for name, *_ in seen}, (view, seen)
            assert [f for f in seen if abs(f[1] - high) > .5] == [], (view, high)
            assert {f[2] for f in seen} <= {"", "14px" if high == 34 else "16px"}, (view, seen)


def test_a_link_and_a_button_are_as_high(new_page, controls_wiki):
    """And as wide words as they need, centred; the small ones stay small."""
    heights = """() => { const row = document.createElement('p');
        row.innerHTML = '<a class="btn" href="/">Word</a><button class="btn">Word</button><button class="btn btn-sm">Word</button>'
          + '<a class="btn btn-small" href="/">Word</a><button class="btn" hidden>Word</button><button class="btn"><svg class="ic"></svg></button>';
        document.querySelector('main').append(row);
        return [...row.children].map(e => Math.round(e.getBoundingClientRect().height)); }"""
    for ctx, high, low in (({}, 34, 24), (TOUCH_PHONE, 36, 30)):
        page = controls_sign_in(new_page(**ctx), filled=high != 34)
        page.goto("/notes")
        link, button, sm, small, hidden, icon = page.evaluate(heights)
        assert link == button == icon == high and max(sm, small) <= low and hidden == 0, (ctx, link, button, sm, small, hidden, icon)
        for view, sel in (("/admin/users", ".user-manage > summary"), ("/page/main/board", ".page-menu-btn")):
            page.goto(view)
            assert round(box_of(page.locator(sel).first)["height"]) == high, sel


def test_the_task_header_is_one_row_of_36px_tabs_on_a_phone(new_page, controls_wiki):
    page = controls_sign_in(new_page(**{**TOUCH_PHONE, "viewport": {"width": 360, "height": 740}}))
    page.goto("/tasks?view=open&group=day")
    tab, choice = box_of(page.locator("#tasks-tabs .active")), box_of(page.locator(".tasks-cut button").first)
    assert tab["height"] == 36 and choice["height"] == 38   # the tabs' frame is 2px more
    row = [box_of(page.locator(sel)) for sel in ("#tasks-tabs", ".tasks-filter-btn", "#task-add-btn")]
    assert len({(b["y"], b["height"]) for b in row}) == 1, row
    assert row[-1]["width"] == 40 and row[-1]["x"] + row[-1]["width"] <= 360
    expect(page.locator("#task-add-btn > .ic")).to_be_visible()
    expect(page.locator("#task-add-btn .task-add-label")).to_be_hidden()
    assert page.evaluate("document.documentElement.scrollWidth <= innerWidth")


def test_a_phones_task_tabs_scroll_to_the_last(new_page, controls_wiki):
    """Eight tabs at 390px: the row scrolls, a fade where it goes on; the
    chosen one is in sight after a load, and its menu is whole."""
    page = controls_sign_in(new_page(**{**TOUCH_PHONE, "viewport": {"width": 390, "height": 844}}), filled=True)   # tabs_edit_mine makes the list
    tabs_edit_mine(page, [{"name": "Open", "open": "1"}, {"name": "Today", "filter": "by:today"}]
                   + [{"name": f"Tab {i}", "filter": f"#t{i}"} for i in range(1, 7)])
    page.goto("/tasks?list=mine&view=open")
    still(page)
    row, last = page.locator("#tasks-tabs"), page.locator("#tasks-tabs [role=tab]").last
    faded = "r => [r.classList.contains('tabs-more-before'), r.classList.contains('tabs-more-after')]"

    def whole(tab):
        r, t = box_of(row), box_of(tab)
        return r["x"] <= t["x"] and t["x"] + t["width"] <= r["x"] + r["width"] + .5
    assert not whole(last) and row.evaluate(faded) == [False, True]
    assert row.evaluate("r => getComputedStyle(r).maskImage") != "none"
    assert row.evaluate("r => r.offsetHeight - r.clientHeight") == 2, "its frame, no scrollbar"
    at = box_of(row)
    swipe = page.context.new_cdp_session(page)
    x, y = at["x"] + at["width"] - 20, at["y"] + 18
    swipe.send("Input.dispatchTouchEvent", {"type": "touchStart", "touchPoints": [{"x": x, "y": y}]})
    for dx in range(20, 220, 20):
        swipe.send("Input.dispatchTouchEvent", {"type": "touchMove", "touchPoints": [{"x": x - dx, "y": y}]})
    swipe.send("Input.dispatchTouchEvent", {"type": "touchEnd", "touchPoints": []})
    wait_until(page, lambda: row.evaluate(faded) == [True, False])
    assert whole(last)
    last.tap()
    expect(last).to_have_class("active")
    page.goto("/tasks?list=mine&view=tab_6")
    expect(last).to_have_class("active")
    still(page)
    assert whole(last) and row.evaluate("r => r.scrollLeft") > 0
    assert page.evaluate("document.documentElement.scrollWidth") == 390
    last.tap()
    menu = page.locator(".task-menu")
    expect(menu).to_be_visible()
    still(page)
    b = box_of(menu)
    assert b["x"] == 0 and b["width"] == 390 and b["y"] + b["height"] <= 844 and b["height"] > 100, b
    assert menu.evaluate("""m => { const b = m.getBoundingClientRect();
        return m.contains(document.elementFromPoint(b.left + b.width / 2, b.top + 10)); }""")


def test_the_task_headers_controls_are_one_height(new_page, controls_wiki):
    page = controls_sign_in(new_page(viewport={"width": 1440, "height": 900}))
    page.goto("/tasks?view=open&group=day")
    filter_field(page)
    parts = {sel: box_of(page.locator(sel))["height"] for sel in
             ("#tasks-tabs", ".tasks-cut [aria-pressed=true]", ".tasks-filter-btn", ".tasks-filter .chip-input", ".tasks-sort", "#task-add-btn", ".page-menu-btn")}
    assert set(parts.values()) == {34}, parts
    # The choices are drawn lower, on a strip, and take clicks at the full height.
    assert box_of(page.locator(".tasks-cut"))["height"] == 30
    chosen = page.locator(".tasks-cut [aria-pressed=true]")
    assert chosen.evaluate("e => [e.offsetHeight, e.clientHeight, getComputedStyle(e).backgroundClip]") == [34, 24, "padding-box"]
    expect(page.locator("#task-add-btn")).to_have_text("New task")
    expect(page.locator("#task-add-btn > .ic")).to_be_hidden()   # the words say it
