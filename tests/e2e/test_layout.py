"""Layout checks that need a real rendering engine.

The overflow test is the mechanical part of "does it render correctly on a
phone": nothing may push the page wider than the viewport.
"""

import re
from datetime import date

import pytest
from playwright.sync_api import expect

from conftest import DESKTOP, PHONE, TOUCH_PHONE, _new_page, box_of, has_icon, list_page, open_tab, still, today_tabs, wait_until
from editor_driver import page_editor, switch_editor
from test_page_text import text_style
from test_sharing import sharing_on
from test_visual_editor import visual_editor_default
from tests import layout
from tests import said as say
from tests import settings

# A page that stresses every wide element: long unbroken words/URLs, a wide
# table, a long code line, an oversized image, and a deep list.
STRESS = """---
tags: layout, stress-test, phone
tldr: A page full of things that like to overflow narrow screens.
---
# Layout Stress

> [!WARNING]
> A callout with a https://example.com/very/long/bare/url/that/must/wrap/somewhere link.

## Long words

Supercalifragilisticexpialidocious_and_then_some_more_unbroken_text_here
and a bare URL https://example.com/a/really/long/path/that/never/breaks/anywhere/at/all

## Table

| Column one | Column two | Column three | Column four | Column five | Column six |
|------------|------------|--------------|-------------|-------------|------------|
| aaaaaaaaaa | bbbbbbbbbb | cccccccccccc | ddddddddddd | eeeeeeeeeee | ffffffffff |

## Code

```python
def a_function_with_a_very_long_signature(argument_one, argument_two, argument_three, argument_four):
    return argument_one
```

## Image

![wide|2000](/public/missing.png)

## Lists

- one
  - two
    - three
      - four

- [ ] a task
- [x] a done task

See [[index]] and [[missing page]].
"""


def seed(wiki, page):
    wiki.write("main/stress", STRESS)
    wiki.write("main/tasks", "# Tasks\n\n[[tasks:]]\n")
    today_tabs(page)   # the tasks-focus view's Today
    for title, extra in [("Short task", {}),
                         ("A task with a rather long title that should wrap on narrow screens",
                          {"tags": ["work", "layout"]}),
                         ("Planned today", {"start_date": _today()})]:
        page.request.post("/api/tasks", data={"title": title, **extra})


def _today():
    from datetime import date
    return date.today().isoformat()


def horizontal_overflow(page) -> int:
    """How many CSS px the document is wider than the viewport (0 = fits)."""
    return page.evaluate(
        "() => document.documentElement.scrollWidth - document.documentElement.clientWidth")


VIEWS = [
    ("page", "/page/main/stress", None),
    ("editor", "/edit/main/stress", None),
    ("tasks-all", "/page/main/tasks", "open"),
    ("tasks-plan", "/page/main/tasks", "plan"),
    ("tasks-focus", "/page/main/tasks", "focus"),
]


def open_view(pg, url, tab):
    pg.goto(url)
    if tab:
        open_tab(pg, tab)
        expect(pg.locator("#tasks-list > li").first).to_be_visible()


@pytest.mark.parametrize("name,url,tab", VIEWS, ids=[v[0] for v in VIEWS])
def test_no_horizontal_scroll_on_phone(new_page, wiki, name, url, tab):
    pg = new_page(viewport=PHONE)
    seed(wiki, pg)
    open_view(pg, url, tab)
    assert horizontal_overflow(pg) <= 0, f"{name} is wider than a {PHONE['width']}px phone"


def test_mobile_preview_button_only_on_phone(new_page, wiki):
    phone = new_page(viewport=PHONE)
    phone.goto("/edit/main/index")
    expect(phone.locator("#mobile-preview-btn")).to_be_visible()
    desktop = new_page(viewport=DESKTOP)
    desktop.goto("/edit/main/index")
    expect(desktop.locator("#mobile-preview-btn")).to_be_hidden()


def test_the_version_is_in_the_pages_bottom_right_corner(new_page, wiki):
    """At the window's end on a short page, at the text's end on a long one,
    so it never lies over anything; before a login too."""
    wiki.write("main/long", "# Long\n\n" + "\n\n".join(f"Paragraph {i}." for i in range(60)) + "\n")
    page = new_page(viewport={"width": 1440, "height": 800})
    def corner(url, width, shown):
        page.set_viewport_size({"width": width, "height": 800})
        page.goto(url)
        build = page.locator(".zone-build")
        expect(build).to_have_count(1)
        expect(build).to_be_visible(visible=shown)
        if shown:
            expect(build).to_have_text(re.compile(r"^Zonewiki \d+\.\d+\.\d+"))
            page.evaluate("scrollTo(0, document.documentElement.scrollHeight)")
            box, main = box_of(build), page.locator("main").evaluate(
                "m => Math.max(...[...m.querySelectorAll('.sheet, .page-col, .rail, form')].map(e => e.getBoundingClientRect().bottom))")
            assert width - 20 < box["x"] + box["width"] <= width and 780 < box["y"] + box["height"] <= 800, box
            assert main <= box["y"], (main, box)
            assert horizontal_overflow(page) == 0
    for url, width, shown in (("/page/main/index", 1440, True), ("/page/main/long", 1440, True), ("/edit/main/long", 1600, True),
                              ("/tasks", 1280, True), ("/page/main/long", 1024, True),
                              ("/page/main/index", 1023, False), ("/page/main/index", 390, False)):
        corner(url, width, shown)
    page.request.post("/logout")
    corner("/login", 1440, True)
    corner("/login", 1000, False)


def test_who_sees_a_page_is_above_its_title_and_changed_beside_its_tags(new_page, wiki):
    """Who sees the page is above the title, on a wide screen out in the
    sheet's top corner; "Changed …" (with Commit) is under the title, after
    the tags and the tldr: on their line, on a phone wrapped as one group
    from the row's start, no gap between the lines."""
    slug = layout.own(settings.TEST_USER, "stress")
    wiki.write(slug, STRESS)   # not committed: the row's longest form
    end = lambda b: b["x"] + b["width"]
    middle = lambda b: b["y"] + b["height"] / 2
    for opts in ({"viewport": {"width": 1440, "height": 900}}, TOUCH_PHONE):
        pg = new_page(**opts)
        pg.goto("/page/" + slug)
        expect(pg.locator(".page-file-row")).to_have_text(say.PRIVATE_PAGE)
        group = pg.locator(".page-meta-wrapper > .page-changed:last-child")
        expect(group).to_contain_text("uncommitted")
        expect(group.get_by_role("button", name="Commit")).to_be_visible()
        still(pg)
        card, seen, header, row, tags, tldr, changed, commit = (box_of(pg.locator(s)) for s in (
            ".page-col", ".page-file-row > .page-seen", ".page-header", ".page-meta-wrapper", ".page-meta-wrapper > .page-tags",
            ".tldr-label", ".page-changed", ".page-changed .commit-link"))
        assert seen["y"] + seen["height"] <= header["y"] and header["y"] + header["height"] <= row["y"], (seen, header, row)
        assert text_style(pg, ".page-changed", "fontSize", "color") == text_style(pg, ".page-meta-wrapper", "fontSize", "color")
        assert text_style(pg, ".page-changed", "fontSize") == ["14px"]
        assert end(changed) <= end(row) + 1 and horizontal_overflow(pg) <= 0, (changed, row)
        assert abs(middle(commit) - middle(changed)) <= 3, "Changed, uncommitted and Commit are one line"
        if opts is TOUCH_PHONE:
            assert abs(seen["x"] - header["x"]) < 1 and abs(changed["x"] - row["x"]) < 1, (seen, header, changed, row)
            above = max(b["y"] + b["height"] for b in (tags, tldr))
            assert 0 <= changed["y"] - above <= 10, ("wrapped without a gap", tags, tldr, changed)
        else:
            assert 0 < seen["y"] - card["y"] <= 8 and 0 < seen["x"] - card["x"] <= 12, (card, seen)
            assert max(map(middle, (tags, tldr, changed))) - min(map(middle, (tags, tldr, changed))) <= 3, (tags, tldr, changed)
            assert end(tags) < tldr["x"] and end(tldr) < changed["x"], (tags, tldr, changed)


def test_a_page_without_tags_says_when_it_changed_under_its_title(new_page, wiki):
    """A page without tags and tldr that everyone sees: no row above its
    title, "Changed …" where the tags would be, the text under it."""
    wiki.write("main/orchard", "# Orchard\n\nApples.\n")
    for opts in ({"viewport": {"width": 1440, "height": 900}}, TOUCH_PHONE):
        pg = new_page(**opts)
        pg.goto("/page/main/orchard")
        expect(pg.locator(".page-file-row")).to_have_count(0)
        expect(pg.locator(".page-meta-wrapper > *")).to_have_count(1)
        still(pg)
        header, changed, text = (box_of(pg.locator(s)) for s in (".page-header", ".page-meta-wrapper > .page-changed", "article > p"))
        assert abs(changed["x"] - header["x"]) < 1, (changed, header)
        assert 0 <= changed["y"] - header["y"] - header["height"] <= 12, (header, changed)
        assert text["y"] > changed["y"] + changed["height"], (changed, text)


def test_changed_goes_under_many_tags_as_one_group(new_page, wiki):
    """Tags that fill their line and more, a long name to commit: "Changed
    …" is under them from the row's start, the page no wider."""
    slug = "main/a-long-name-for-a-page-about-the-orchard-and-everything-in-it"
    tags = ", ".join(f"variety-number-{i}" for i in range(12))
    wiki.write(slug, f"---\ntags: [{tags}]\n---\n# {'The orchard and everything in it ' * 3}\n\nApples.\n")
    for opts in ({"viewport": {"width": 1440, "height": 900}}, TOUCH_PHONE):
        pg = new_page(**opts)
        pg.goto("/page/" + slug)
        still(pg)
        row, tags_box, changed, text = (box_of(pg.locator(s)) for s in (
            ".page-meta-wrapper", ".page-meta-wrapper > .page-tags", ".page-changed", "article > p"))
        assert abs(changed["x"] - row["x"]) < 1 and _right(changed) <= _right(row) + 1, (changed, row)
        assert 0 <= changed["y"] - tags_box["y"] - tags_box["height"] <= 10, (tags_box, changed)
        assert changed["y"] + changed["height"] < text["y"] and horizontal_overflow(pg) <= 0, (changed, text)


def test_a_watched_page_says_so_after_changed_and_unwatches_at_a_click(new_page, wiki):
    """👁 Watching follows "Changed …" on its line (on a phone too, inside
    the screen), and a click unwatches the page."""
    wiki.write("main/orchard", "# Orchard\n\nApples.\n")
    wiki.git("add", "-A")
    wiki.git("commit", "-qm", "seed")
    mark, changed = ".page-meta-wrapper .page-watched", ".page-meta-wrapper > .page-changed > span:first-child"
    end = lambda b: b["x"] + b["width"]
    for name, opts in (("wide", {"viewport": {"width": 1440, "height": 900}}), ("phone", TOUCH_PHONE)):
        pg = new_page(**opts)
        pg.request.post("/watch", form={"page": "main/orchard", "on": "1"})
        pg.goto("/page/main/orchard")
        has_icon(pg.locator(mark), "watching")
        expect(pg.locator(mark)).to_have_text("Watching")
        still(pg)
        m, c, card = box_of(pg.locator(mark)), box_of(pg.locator(changed)), box_of(pg.locator(".page-col"))
        assert m["x"] > end(c) and abs((m["y"] + m["height"] / 2) - (c["y"] + c["height"] / 2)) <= 3, (name, m, c)
        assert end(m) <= end(card) and end(m) <= opts.get("viewport", PHONE)["width"], (name, m, card)
        assert pg.locator(".page-meta-wrapper > .page-changed .page-watched").count() == 1, "in Changed's group"
    pg.locator(mark).click()
    pg.wait_for_load_state()
    expect(pg.locator(mark)).to_have_count(0)
    pg.locator(".page-menu-btn").first.click()
    expect(pg.get_by_role("menuitem", name="Watch", exact=True)).to_be_visible()


def test_a_page_watched_with_a_long_folder_stays_in_the_screen(new_page, wiki):
    folder = "main/projects-of-the-orchard-and-the-garden/winter-plans-and-the-rest-of-it"
    wiki.write(folder + "/pears", "# Pears\n")
    phone = new_page(**TOUCH_PHONE)
    phone.request.post("/watch", form={"folder": folder, "on": "1"})
    phone.goto(f"/page/{folder}/pears")
    mark = phone.locator("a.page-watched")
    expect(mark).to_have_text(f"Watched with {folder}/")
    m = box_of(mark)
    assert m["x"] + m["width"] <= PHONE["width"], m


def test_a_large_spaces_mark_is_one_line_on_a_phone(new_page, wiki, monkeypatch):
    """A space of more than three says how many see the page, their names
    in the mark's tip: one line above the title on a phone, however long
    the names."""
    names = ["alexander", "bettina", "christoph", "dominik", "elisabeth", "florian", "gustav", "mary"]
    (wiki.root / ".zone/spaces").mkdir(parents=True, exist_ok=True)
    (wiki.root / layout.member_list("garden")).write_text(
        "title = The garden\nmembers = " + ", ".join(n + ":writes" for n in names) + "\n")
    wiki.write(layout.space("garden", "shed"), STRESS)
    monkeypatch.setattr(settings, "USERS", {n: ("pw", f"t{i}") for i, n in enumerate(names)})   # the server starts again, with them
    phone = new_page(**TOUCH_PHONE)
    phone.request.post("/login", form={"username": "mary", "password": "pw"})
    phone.goto(f"/page/{layout.space("garden", "shed")}")
    seen = phone.locator(".page-file-row > a.page-seen")
    expect(seen).to_have_text("The garden: 8 people see this page.")
    expect(seen).to_have_attribute("title", ", ".join(names[:-1]) + " and mary")
    still(phone)
    line = phone.evaluate("parseFloat(getComputedStyle(document.querySelector('.page-seen')).lineHeight)")
    assert box_of(seen)["height"] < 1.5 * line, "the mark wraps"


def test_tldr_toggle_reveals_text_below_tags(page, wiki):
    wiki.write("main/stress", STRESS)
    page.goto("/page/main/stress")
    tldr = page.locator(".page-tldr")
    label = page.locator("label.tldr-label")
    expect(tldr).to_be_hidden()
    before = box_of(label)
    label.click()
    expect(tldr).to_be_visible()
    after = box_of(label)
    assert (before["x"], before["y"]) == (after["x"], after["y"]), "label must not move"
    assert box_of(tldr)["y"] > after["y"] + after["height"] - 1, "text goes below the row"


def test_tldr_text_lines_up_with_the_row_beside_side_columns(new_page, wiki):
    # From 1024px the page column is wider than the text, which is centred in it.
    wiki.write("main/stress", STRESS)
    pg = new_page(viewport={"width": 1440, "height": 900})
    pg.goto("/page/main/stress")
    pg.locator("label.tldr-label").click()
    row = box_of(pg.locator(".page-meta-wrapper"))
    tldr = box_of(pg.locator(".page-tldr"))
    assert abs(tldr["x"] - row["x"]) < 1 and abs(tldr["width"] - row["width"]) < 1


# Gap above the capital letters vs gap below the baseline, per view tab.
# Uses the font's own metrics, so it holds for whatever font the browser picks.
_TAB_TEXT_GAPS = """() => [...document.querySelectorAll('#tasks-tabs button')].map(b => {
  const r = b.getBoundingClientRect(), cs = getComputedStyle(b);
  const ctx = document.createElement('canvas').getContext('2d');
  ctx.font = `${cs.fontWeight} ${cs.fontSize} ${cs.fontFamily}`;
  const m = ctx.measureText('H');
  const range = document.createRange(); range.selectNodeContents(b);
  const baseline = range.getBoundingClientRect().top + m.fontBoundingBoxAscent;
  return [b.textContent, baseline - m.actualBoundingBoxAscent - r.top, r.bottom - baseline];
})"""


@pytest.mark.parametrize("viewport", [DESKTOP, PHONE], ids=["desktop", "phone"])
def test_view_tab_labels_vertically_centred(new_page, wiki, viewport):
    # Regression: line-height 1.2 put all spare leading below the text, so
    # the labels sat visibly high (caps 1.3px above centre).
    pg = new_page(viewport=viewport)
    wiki.write("main/tasks", "# Tasks\n\n[[tasks:]]\n")
    pg.goto("/page/main/tasks?view=open&group=none")
    for label, above, below in pg.evaluate(_TAB_TEXT_GAPS):
        assert abs(above - below) <= 1.0, f"{label}: {above:.1f}px above vs {below:.1f}px below"


_BOARD_HEADER_GAPS = """() => [...document.querySelectorAll('.board-day-divider')].map(d => {
  const r = d.getBoundingClientRect(), bw = parseFloat(getComputedStyle(d).borderTopWidth);
  const label = d.querySelector('.board-day-fold') || d.querySelector('.board-day-label');
  const cs = getComputedStyle(label);
  const ctx = document.createElement('canvas').getContext('2d');
  ctx.font = `${cs.fontWeight} ${cs.fontSize} ${cs.fontFamily}`;
  const m = ctx.measureText('H');
  const text = [...label.childNodes].find(n => n.nodeType === 3);
  const range = document.createRange(); range.selectNodeContents(text);
  const baseline = range.getBoundingClientRect().top + m.fontBoundingBoxAscent;
  return [text.textContent, baseline - m.actualBoundingBoxAscent - r.top - bw, r.bottom - bw - baseline];
})"""


@pytest.mark.parametrize("viewport", [DESKTOP, PHONE], ids=["desktop", "phone"])
def test_board_header_labels_vertically_centred(new_page, wiki, viewport):
    # Regression: uneven padding and line height 1.6 left the capitals of
    # a header with cards 3px above centre (4.6px above, 11.2px below).
    pg = new_page(viewport=viewport)
    pg.request.post("/api/tasks", data={"title": "Loose"})
    pg.request.post("/api/tasks", data={"title": "Started", "start_date": date.today().isoformat()})
    wiki.write("main/tasks", "# Tasks\n\n[[tasks:]]\n")
    pg.goto("/page/main/tasks?view=open&group=day")
    pg.locator(".board-day-divider").first.wait_for()
    rows = pg.evaluate(_BOARD_HEADER_GAPS)
    assert len(rows) >= 9          # with cards (Unplanned, Today) and empty ones
    for label, above, below in rows:
        assert abs(above - below) <= 1.0, f"{label}: {above:.1f}px above vs {below:.1f}px below"


# ── Backlinks chip ("← N" at the top right) ──────────────────────────────────

def _backlinked_page(wiki):
    wiki.write("main/target", "# Target\n\n" + "Filler paragraph.\n\n" * 80)
    wiki.write("main/alpha", "# Alpha\n\nSee [[target]].\n")
    wiki.write("main/beta", "# Beta\n\nSee [[target]].\n")


def test_backlinks_chip_tap_opens_list_without_scrolling(new_page, wiki):
    # Regression: phones have no hover, so tapping the chip only ever followed
    # its #backlinks href and scrolled to the bottom of the page.
    from conftest import TOUCH_PHONE
    _backlinked_page(wiki)
    phone = new_page(**TOUCH_PHONE)
    phone.goto("/page/main/target")
    chip, tip = phone.locator(".bl-count"), phone.locator(".bl-tooltip")
    expect(chip).to_have_text("← 2")
    expect(tip).to_be_hidden()
    chip.tap()
    expect(tip).to_be_visible()
    assert phone.evaluate("scrollY") == 0
    # Links are finger-sized.
    assert all(box_of(a)["height"] >= 36 for a in tip.locator("a").all())
    chip.tap()                                  # a second tap closes it
    expect(tip).to_be_hidden()
    chip.tap()
    phone.locator("h1").first.tap(position={"x": 10, "y": 10})  # so does a tap elsewhere (the title, clear of the list)
    expect(tip).to_be_hidden()
    chip.tap()
    tip.get_by_role("link", name="Beta").tap()  # and its links navigate
    expect(phone).to_have_url(re.compile(r"/page/main/beta$"))


def test_backlinks_chip_desktop_hover_and_click(page, wiki):
    _backlinked_page(wiki)
    page.set_viewport_size({"width": 1200, "height": 800})   # from 1260px the right column has them
    page.goto("/page/main/target")
    tip = page.locator(".bl-tooltip")
    expect(tip).to_be_hidden()
    # The tooltip shows while the pointer is over the chip (CSS :hover), and
    # the pointer is moved there once: a chip that a late font or badge moves
    # afterwards leaves it behind, and the tooltip never shows.
    still(page)
    page.locator(".bl-count").hover()
    expect(tip).to_be_visible()
    page.locator(".bl-count").click()           # desktop click still jumps to the section
    expect(page).to_have_url(re.compile(r"#backlinks$"))
    page.wait_for_function("() => scrollY > 0")


# The filter field is behind the filter button, on the tabs' line.
TASKS_HEADER_PARTS = ["#tasks-tabs", ".tasks-filter-btn", "#task-add-btn"]


def tasks_header_rows(pg, parts=TASKS_HEADER_PARTS) -> int:
    """Number of distinct lines the Open tab's header controls sit on."""
    centres = sorted(
        (lambda b: b["y"] + b["height"] / 2)(box_of(pg.locator(sel)))
        for sel in parts)
    return 1 + sum(1 for a, b in zip(centres, centres[1:]) if b - a > 8)


@pytest.mark.parametrize("ctx", [{"viewport": DESKTOP}, TOUCH_PHONE], ids=["desktop", "phone"])
def test_tasks_all_tab_header_is_compact(new_page, wiki, ctx):
    # Tabs, filter button and New task: one line on desktop and on a phone;
    # there the Open tab's control and order are on a second one. The field,
    # asked for, is on a line below, and left empty it is put away again.
    pg = new_page(**ctx)
    seed(wiki, pg)
    open_view(pg, "/page/main/tasks", "open")
    phone = ctx is TOUCH_PHONE
    assert tasks_header_rows(pg) == 1
    rows = 2 if phone else 1
    assert tasks_header_rows(pg, TASKS_HEADER_PARTS + ["#task-sort"]) == rows
    field = pg.locator("#task-filter-search")
    expect(field).to_be_hidden()
    press = (lambda at: at.tap()) if phone else (lambda at: at.click())
    press(pg.locator(".tasks-filter-btn"))
    expect(field).to_be_focused()
    assert tasks_header_rows(pg, TASKS_HEADER_PARTS + ["#task-sort", "#task-filter-search"]) == rows + 1
    assert box_of(field)["width"] >= 100
    assert horizontal_overflow(pg) <= 0
    press(pg.locator("h1").first)
    expect(field).to_be_hidden()


def test_a_deep_path_fits_on_phone(new_page, wiki):
    # Regression: the breadcrumb was one flex row that neither wrapped nor
    # shrank, so a few long names made the page wider than the phone. The
    # full-screen tasks edit modal grew with it and its Save/Cancel bar ended
    # up off-screen. A deep path's folders in the middle leave the row, the
    # outermost first, a "…" in their place; the first crumb, the nearest
    # folder and the page stay.
    pg = new_page(**TOUCH_PHONE)
    pg.request.post("/api/tasks", data={"title": "Water plants", "start_date": _today()})
    wiki.write("main/garden/raised-beds/vegetables/tomatoes/varieties", "# Heirloom tomato varieties\n")
    pg.goto("/page/main/garden/raised-beds/vegetables/tomatoes/varieties")
    expect(pg.locator(".breadcrumb > .crumb-more")).to_be_visible()
    still(pg)
    shown = pg.locator(".breadcrumb > :not(.breadcrumb-home, .breadcrumb-sep, .breadcrumb-right)").evaluate_all(
        "els => els.filter(e => e.offsetParent).map(e => [e.textContent, e.clientWidth, e.scrollWidth])")
    names = [r[0] for r in shown]
    middle = ["Garden", "Raised Beds", "Vegetables"]
    assert names[:2] == ["The main space", "…"] and names[-2:] == ["Tomatoes", "Heirloom tomato varieties"], names
    assert names[2:-2] == middle[len(middle) - len(names[2:-2]):] and len(names) < 7, names
    assert all(sw <= cw or cw >= 72 for name, cw, sw in shown if name in middle), shown
    assert horizontal_overflow(pg) <= 0

    # A view after the page (its history) leaves the page and its nearest
    # folder in the row too; the "…" is left out for a screen reader.
    pg.goto("/history/main/garden/raised-beds/vegetables/tomatoes/varieties")
    expect(pg.locator(".breadcrumb > .crumb-more")).to_be_visible()
    expect(pg.locator(".breadcrumb > .crumb-more")).to_have_attribute("aria-hidden", "true")
    still(pg)
    names = pg.locator(".breadcrumb > :not(.breadcrumb-home, .breadcrumb-sep, .breadcrumb-right)").evaluate_all(
        "els => els.filter(e => e.offsetParent).map(e => e.textContent)")
    assert names[:2] == ["The main space", "…"] and names[-3:] == ["Tomatoes", "Heirloom tomato varieties", "History"], names

    pg.goto("/tasks?view=today")
    water = pg.locator(".task-item").filter(has=pg.get_by_text("Water plants", exact=True)).locator(".task-content")
    water.tap()     # selects
    water.tap()     # opens
    modal = pg.locator("#task-edit-modal")
    expect(modal).to_be_visible()
    box = box_of(modal)
    assert box["x"] >= 0 and box["x"] + box["width"] <= PHONE["width"] + 0.5, box
    save = box_of(modal.get_by_role("button", name="Save"))
    assert save["x"] + save["width"] <= PHONE["width"] and save["y"] + save["height"] <= PHONE["height"], save


@pytest.mark.parametrize("slug,title", [
    ("short", "A page title that goes on and on and on and does not stop anywhere soon"),
    ("a-page-slug-that-goes-on-and-on-and-does-not-stop", "Long slug"),
    ("unbroken", "Supercalifragilisticexpialidocious-Infrastructure-Troubleshooting"),
    # No hyphen to break at: the slug label cannot wrap.
    ("supercalifragilisticexpialidocious_infrastructure_troubleshooting", "Unbreakable slug"),
])
def test_editor_toolbar_fits_on_phone_with_long_title(new_page, wiki, slug, title):
    # Regression: a long page title or slug pushed the Done button off-screen.
    wiki.write(layout.page(layout.MAIN, slug), f"# {title}\n\nText.\n")
    pg = new_page(**TOUCH_PHONE)
    pg.goto(f"/edit/{layout.page(layout.MAIN, slug)}")
    assert horizontal_overflow(pg) <= 0
    done = box_of(pg.get_by_role("button", name="Done"))
    assert done["x"] >= 0 and done["x"] + done["width"] <= PHONE["width"], done
    # The buttons on one line: the title wraps instead.
    assert box_of(pg.locator(".page-header-actions"))["height"] < 60


def test_a_folder_crumb_stays_after_other_pages(page, wiki):
    # Regression: the trail of visited pages took the breadcrumb's place, so
    # a page's folders could no longer be reached from it once the tab had
    # visited another page.
    wiki.write("main/seeds", "# Seeds\n")
    wiki.write("main/recipes/cakes/sponge", "# Sponge\n")
    page.goto("/page/main/seeds")
    page.goto("/page/main/recipes/cakes/sponge")
    page.locator(".breadcrumb").get_by_role("link", name="Cakes", exact=True).click()
    expect(page).to_have_url(re.compile(r"/folder/main/recipes/cakes$"))
    expect(page.locator("h1")).to_have_text("Cakes")


def test_a_page_at_the_top_leads_to_the_top_folder(page, wiki):
    wiki.write("main/seeds", "# Seeds\n")
    page.goto("/page/main/seeds")
    page.locator(".breadcrumb").get_by_role("link", name="The main space", exact=True).click()
    expect(page).to_have_url(re.compile(r"/folder/main$"))
    expect(page.locator("h1")).to_have_text("The main space")
    expect(page.locator(".folder-pages").get_by_role("link", name="Seeds")).to_be_visible()


def test_code_block_padding_survives_the_highlight_theme(page, wiki):
    # Regression: highlight.js's theme pads `pre code.hljs` by 1em, on top
    # of the pre's own padding.
    wiki.write("main/code", "# Code\n\n```python\nprint('hi')\n```\n")
    page.goto("/page/main/code")
    code = page.locator(".page-content pre code")
    expect(code).to_have_class(re.compile(r"\bhljs\b"))   # highlighted, from the local copy
    assert code.evaluate("c => getComputedStyle(c).paddingTop") == "0px"


# ── The right column (big screens) ───────────────────────────────────────────
# From 1260px a page view shows its table of contents and what links to it in
# one sticky column on its right; the text keeps its width.

BIG = {"width": 1600, "height": 900}

LONG = "# Release\n\nIntro text.\n\n" + "".join(
    f"## Part {i}\n\n" + "A paragraph of text that fills the line nicely. " * 12 + "\n\n" for i in range(1, 7)
) + """## Code and tables

```
short
```

```
""" + "x" * 300 + """
```

| A | B |
|---|---|
| 1 | 2 |

| """ + " | ".join(f"Column {i} with a long header" for i in range(8)) + """ |
|""" + "---|" * 8 + """
| """ + " | ".join("value" for _ in range(8)) + """ |
"""


def _side_wiki(wiki):
    wiki.write("main/release", LONG)
    wiki.write("main/plans", "# Plans\n\nSee [[Release]].\n")


def test_the_right_column_on_big_screens(new_page, wiki):
    _side_wiki(wiki)
    page = new_page(viewport=BIG)
    page.goto("/page/main/release")
    toc, links = page.locator(".rail-toc"), page.locator(".rail-links")
    expect(toc).to_be_visible()
    expect(toc.locator("a")).to_have_count(7)                 # every ## and ###
    expect(links.locator(".backlinks a", has_text="Plans")).to_be_visible()
    # The sections at the end and the breadcrumb's backlinks chip are gone.
    expect(page.locator(".page-foot")).to_be_hidden()
    expect(page.locator(".bl-count")).to_be_hidden()
    t, c, r = box_of(toc), box_of(page.locator(".page-content")), box_of(links)
    sheet = box_of(page.locator(".page-col"))
    assert sheet["x"] + sheet["width"] + 40 == t["x"] == r["x"] and t["width"] == r["width"] == 200
    assert t["y"] + t["height"] < r["y"]                    # the contents above the links
    assert abs(c["width"] - 42 * 16) < 2                    # the reading width
    # Both stay in view while the page scrolls, ↑ Back to top between them
    # without moving the links.
    page.mouse.wheel(0, 2500)
    wait_until(page, lambda: page.evaluate("scrollY") > 1000)
    t2, top, r2 = box_of(toc), box_of(page.locator(".rail-top")), box_of(links)
    assert 0 <= t2["y"] < 100 and t2["y"] + t2["height"] <= top["y"] and top["y"] + top["height"] <= r2["y"]
    assert abs((r2["y"] - t2["y"]) - (r["y"] - t["y"])) < 1


def test_the_right_column_comes_at_1260px(new_page, wiki):
    # The window's width alone decides, a page's and the manual's; the sheet
    # gives way a little beside it, and nothing scrolls sideways.
    _side_wiki(wiki)
    wiki.write("main/plain", "# Plain\n\n## One\n\n### Two\n\n## Three\n\nSee [[Release]].\n")
    wiki.write("main/friend", "# Friend\n\nSee [[Plain]].\n")
    page = new_page(viewport={"width": 1260, "height": 900})
    for url in ("/page/main/plain", "/help/tasks"):
        page.set_viewport_size({"width": 1260, "height": 900})
        page.goto(url)
        toc = page.locator(".rail-toc")
        expect(toc).to_be_visible()
        sheet, column = box_of(page.locator(".page-col")), box_of(page.locator(".rail"))
        assert abs(column["x"] - (sheet["x"] + sheet["width"] + 40)) < 1
        if url.endswith("plain"):
            assert abs(sheet["width"] - 740) < 1      # 768 again from 1303px (1288 without a scrollbar's room)
        assert page.evaluate("document.documentElement.scrollWidth") <= 1260
        page.set_viewport_size({"width": 1259, "height": 900})
        expect(toc).to_be_hidden()
        assert abs(box_of(page.locator(".page-col"))["width"] - 768) < 1
    # ### headings stand in from ## ones.
    page.set_viewport_size({"width": 1260, "height": 900})
    page.goto("/page/main/plain")
    text_x = lambda name: page.locator(".rail-toc a", has_text=name).evaluate(
        "a => { const r = document.createRange(); r.selectNodeContents(a); return r.getBoundingClientRect().x; }")
    assert text_x("Two") > text_x("One") + 8 and text_x("Three") == text_x("One")
    # The editor's text stands where the view's does.
    text = box_of(page.locator(".page-content"))
    assert abs(text["width"] - 668) < 1
    page.goto("/edit/main/plain")
    page_editor(page)
    if page.locator(".preview-pane.visible").count():
        page.keyboard.press("F2")
    expect(page.locator(".rail")).to_be_visible()
    body = box_of(page.locator(".editor-body"))
    assert abs(body["x"] - text["x"]) < 1 and abs(body["width"] - 668) < 1


def _many(wiki, headings: int, links: int):
    wiki.write("main/many", "# Many\n\n" + "".join(f"## Section {i}\n\n" + "Text. " * 80 + "\n\n" for i in range(1, headings + 1)))
    for i in range(1, links + 1):
        wiki.write(f"main/from-{i:02}", f"# From {i:02}\n\nSee [[Many]].\n")


def test_contents_and_links_share_the_columns_height(new_page, wiki):
    # Many headings and many backlinks: both boxes in the window, each
    # scrolling on its own, the contents with at least as much room.
    _many(wiki, 40, 40)
    page = new_page(viewport={"width": 1280, "height": 700})
    page.goto("/page/main/many")
    toc, links = page.locator(".rail-toc"), page.locator(".rail-links")
    page.evaluate("window.scrollTo(0, 3000)")
    expect(page.locator(".rail-top")).to_be_visible()
    t, r = box_of(toc), box_of(links)
    assert t["y"] >= 0 and r["y"] + r["height"] <= 700
    assert t["height"] >= r["height"] >= 200, (t, r)
    for box in (toc, links):
        assert box.evaluate("el => el.scrollHeight > el.clientHeight")
        expect(box).to_have_class(re.compile(r"\brail-more-below\b"))
    scrolled = page.evaluate("scrollY")
    links.evaluate("el => { el.scrollTop = el.scrollHeight; }")
    expect(links.locator("a", has_text="From 40")).to_be_in_viewport()
    expect(links).to_have_class(re.compile(r"\brail-more-above\b"))
    assert page.evaluate("scrollY") == scrolled and box_of(toc) == t


def test_few_links_are_whole_under_many_headings(new_page, wiki):
    # A long list gives way to two links; without a list the links have
    # the column's whole height.
    _many(wiki, 40, 2)
    page = new_page(viewport={"width": 1280, "height": 600})
    page.goto("/page/main/many")
    links = page.locator(".rail-links")
    page.evaluate("window.scrollTo(0, 300)")
    assert links.evaluate("el => el.scrollHeight <= el.clientHeight")
    for name in ("From 01", "From 02"):
        expect(links.locator("a", has_text=name)).to_be_in_viewport(ratio=1)
    t = box_of(page.locator(".rail-toc"))
    assert t["height"] > 300 and box_of(links)["y"] >= t["y"] + t["height"]
    _many(wiki, 1, 40)
    page.goto("/page/main/many")
    assert box_of(links)["height"] > 450


def test_a_table_too_wide_for_the_sheet_scrolls_in_itself(new_page, wiki):
    # One that can't break narrower would run under the right column.
    wiki.write("main/wide", "# Wide\n\n| " + " | ".join("unbreakable" * 3 for _ in range(6)) + " |\n|" + "---|" * 6
               + "\n| " + " | ".join("x" for _ in range(6)) + " |\n\n| A | B |\n|---|---|\n| 1 | 2 |\n")
    page = new_page(viewport=DESKTOP)
    page.goto("/page/main/wide")
    wide, small = page.locator(".page-content > table").all()
    for width in (1280, 1100, 800):
        page.set_viewport_size({"width": width, "height": 800})
        wait_until(page, lambda: page.evaluate("document.documentElement.scrollWidth") <= width)
        sheet, box = box_of(page.locator(".page-col")), box_of(wide)
        assert sheet["x"] <= box["x"] and box["x"] + box["width"] <= sheet["x"] + sheet["width"], (width, sheet, box)
        assert wide.evaluate("el => el.scrollWidth > el.clientWidth")
        assert small.evaluate("el => getComputedStyle(el).display") == "table"


UNBREAKABLE = "| " + " | ".join(["Donaudampfschifffahrtsgesellschaft"] * 6) + " |\n|" + "---|" * 6 + "\n" + (
    "| " + " | ".join("x" * 34 for _ in range(6)) + " |\n")


@pytest.mark.parametrize("width", [1260, 1440])
@pytest.mark.parametrize("where", ["list", "quote", "visual"])
def test_an_unbreakable_table_stays_off_the_column_wherever_it_stands(new_page, wiki, where, width):
    # In a list item, in a quote, in the visual editor: it scrolls in itself,
    # and the page doesn't scroll sideways. One that fits fills its room.
    first, rest = {"list": ("- ", "  "), "quote": ("> ", "> "), "visual": ("", "")}[where]
    tables = f"Words\n\n{UNBREAKABLE}\nMore words\n\n| A | B |\n|---|---|\n| 1 | 2 |\n"
    text = first + "".join(rest + line for line in tables.splitlines(True)).removeprefix(rest)
    wiki.write("main/long", f"# Long\n\n## One\n\n{text}\n## Two\n\n## Three\n")
    page = new_page(viewport={"width": width, "height": 900})
    if where == "visual":
        page.goto("/")
        visual_editor_default(page)
        page.goto("/edit/main/long")
        tables = page.locator(".zv-host table")
    else:
        page.goto("/page/main/long")
        tables = page.locator(".page-content table")
    expect(tables).to_have_count(2)
    expect(page.locator(".rail-toc")).to_be_visible()
    still(page)
    long_, short = tables.all()
    sheet, box = box_of(page.locator(".page-col")), box_of(long_)
    assert box["x"] >= sheet["x"] and box["x"] + box["width"] <= sheet["x"] + sheet["width"], (box, sheet)
    assert long_.evaluate("t => t.scrollWidth > t.clientWidth && getComputedStyle(t).overflowX === 'auto'")
    assert horizontal_overflow(page) == 0
    assert abs(box_of(short.locator("tr").first)["width"] - box_of(short)["width"]) < 1


def _wide_page(wiki):
    words = "Words to fill a line of the page. " * 20 + "\n\n"
    wiki.write("main/wide", f"# Wide\n\n## Plan\n\n{words}```\n{'x' * 300}\n```\n\n## Then\n\n{words}## Last\n\n{words}")


def test_the_right_column_stands_still_while_a_wide_page_loads(new_page, wiki):
    # Regression: the page was painted with the narrow sheet first, and the
    # column jumped 96px when the script had measured the wide code.
    _wide_page(wiki)
    page = new_page(viewport={"width": 1600, "height": 900})
    page.add_init_script("""
        window.columnXs = [];
        const look = () => {
          const rail = document.querySelector('.rail');
          if (rail) columnXs.push(Math.round(rail.getBoundingClientRect().x));
          requestAnimationFrame(look);
        };
        requestAnimationFrame(look);""")
    for _ in range(3):
        page.goto("/page/main/wide")
        page.wait_for_function("document.documentElement.dataset.ready")
        ready = page.evaluate("columnXs.length")
        page.wait_for_function("n => columnXs.length > n + 5", arg=ready)
        expect(page.locator(".page-col")).to_have_class(re.compile(r"\bsheet-wide\b"))
        assert len(set(page.evaluate("columnXs"))) == 1, page.evaluate("[...new Set(columnXs)]")


def test_folding_the_only_wide_block_keeps_the_column_in_place(new_page, wiki):
    _wide_page(wiki)
    page = new_page(viewport={"width": 1600, "height": 900})
    page.goto("/page/main/wide")
    before = box_of(page.locator(".rail"))["x"]
    header = page.locator(".section-header", has_text="Plan")
    header.hover()
    header.locator(".section-fold").click()
    expect(page.locator(".page-content > pre")).to_have_attribute("data-fold-hidden", "")
    still(page)
    assert box_of(page.locator(".rail"))["x"] == before


def test_files_in_the_side_column_and_at_the_pages_end(new_page, wiki):
    # A page's Files: in the right column on a big screen, a long name
    # wrapping inside it, each name after its kind's icon on its first
    # line; at the page's end below 1260px.
    long_name = "Quarterly-report-for-the-garden-committee-2026-final-version.pdf"
    (wiki.root / layout.uploads() / long_name).write_bytes(b"%PDF" + b"x" * 5000)
    others = ("beds.png", "budget.xlsx", "walk.mp4", "photos.zip", "seeds.bin")
    for name in others:
        (wiki.root / layout.uploads() / name).write_bytes(b"\x89PNG")
    wiki.write("main/plans", f"# Plans\n\nThe [report](/_assets/{long_name}) and ![Beds](/_assets/beds.png), "
               + ", ".join(f"[{n}](/_assets/{n})" for n in others[1:]) + ".\n\nSee [[Release]].\n")
    wiki.write("main/release", "# Release\n")
    page = new_page(viewport=BIG)
    page.goto("/page/main/plans")
    files = page.locator(".rail-links .page-files")
    expect(files.locator("li")).to_have_count(6)
    expect(files.locator("a", has_text=long_name)).to_have_attribute("href", f"/_assets/{long_name}")
    expect(files.locator(".file-size").first).to_have_text("4.9 KB")
    column = box_of(page.locator(".rail-links"))
    for li in files.locator("li").all():
        box = box_of(li)
        assert box["x"] + box["width"] <= column["x"] + column["width"] + 1
        icon, link = box_of(li.locator(".file-icon")), box_of(li.locator("a"))
        assert abs(icon["x"] - link["x"]) < 1 and link["y"] <= icon["y"] < link["y"] + 16 and icon["width"] == 12
    assert [li.locator(".file-icon").get_attribute("data-kind") for li in files.locator("li").all()] == [
        "doc", "image", "sheet", "media", "archive", "file"]
    page.set_viewport_size({"width": 1000, "height": 900})
    foot = page.locator(".page-foot .page-files")
    expect(foot).to_be_visible()
    expect(foot.locator("a", has_text="beds.png")).to_be_visible()


def test_side_toc_marks_the_section_being_read(new_page, wiki):
    _side_wiki(wiki)
    page = new_page(viewport=BIG)
    page.goto("/page/main/release")
    active = page.locator(".rail-toc a.active")
    expect(active).to_have_text("Part 1")
    page.locator("#part-4").scroll_into_view_if_needed()
    page.evaluate("window.scrollBy(0, document.getElementById('part-4').getBoundingClientRect().top - 40)")
    expect(active).to_have_text("Part 4")
    expect(active).to_have_attribute("aria-current", "location")
    page.evaluate("window.scrollTo(0, document.body.scrollHeight)")
    expect(active).to_have_text("Code and tables")   # the end: the last section
    page.locator(".rail-toc a", has_text="Part 2").click()
    page.wait_for_url("**#part-2")
    expect(active).to_have_text("Part 2")


def test_wide_code_and_tables_grow_short_ones_dont(new_page, wiki):
    _side_wiki(wiki)
    page = new_page(viewport=BIG)
    page.goto("/page/main/release")
    text = box_of(page.locator(".page-content > p").first)
    short, long_ = (box_of(b) for b in page.locator(".page-content > pre").all())
    small, wide = (box_of(b) for b in page.locator(".page-content > table").all())
    for box in (short, small):                         # as wide as the text
        assert abs(box["x"] - text["x"]) < 1 and abs(box["width"] - text["width"]) < 1
    centre = text["x"] + text["width"] / 2
    for box in (long_, wide):                          # wider, centred on the text
        assert box["width"] > text["width"] + 100
        assert abs(box["x"] + box["width"] / 2 - centre) < 1
        assert box["width"] <= box_of(page.locator(".page-col"))["width"] + 1


def test_a_pages_sheet_is_as_wide_as_other_views_unless_it_needs_room(new_page, wiki):
    # A page with only text: its sheet as wide as Notes'. One with a wide code
    # block or table: the whole middle column, so they stay on the sheet.
    _side_wiki(wiki)
    wiki.write("main/plain", "# Plain\n\nJust text, and [[Release]].\n")
    page = new_page(viewport=BIG)
    page.goto("/notes")
    notes = box_of(page.locator(".sheet"))
    page.goto("/page/main/plain")
    plain = box_of(page.locator(".page-col"))
    assert abs(plain["width"] - notes["width"]) < 1 and abs(plain["x"] - notes["x"]) < 1
    page.goto("/page/main/release")
    expect(page.locator(".page-col")).to_have_class(re.compile(r"\bsheet-wide\b"))
    wide = box_of(page.locator(".page-col"))
    assert wide["width"] > notes["width"] + 100
    for el in page.locator(".page-content > :is(pre, table)").all():
        box = box_of(el)
        assert box["x"] >= wide["x"] and box["x"] + box["width"] <= wide["x"] + wide["width"]


def test_no_side_column_below_1260(new_page, wiki):
    _side_wiki(wiki)
    page = new_page(viewport={"width": 1200, "height": 900})
    page.goto("/page/main/release")
    expect(page.locator(".rail")).to_be_hidden()
    expect(page.locator(".page-foot .backlinks a", has_text="Plans")).to_be_visible()
    expect(page.locator(".bl-count")).to_be_visible()
    text = box_of(page.locator(".page-content > p").first)
    for el in page.locator(".page-content > :is(pre, table)").all():
        assert box_of(el)["width"] <= box_of(page.locator(".page-col"))["width"]
    assert text["width"] < 800


def test_top_row_stays_put_across_views_on_big_screens(new_page, wiki):
    # Regression: only page views were wide, so on Notes the
    # path and the top actions jumped inward. Every view shares the top
    # row; the text column has the same middle on each. A page with
    # something wider than the text has a wider sheet: its row starts where
    # the others do and ends on the sheet's edge. (The Tasks page's lies over
    # the list and the details beside it: test_task_panel.py.)
    _side_wiki(wiki)
    page = new_page(viewport=BIG)
    rows = []
    for url in ("/page/main/plans", "/notes", "/page/main/release"):
        page.goto(url)
        sw, ta = box_of(page.locator(".breadcrumb")), box_of(page.locator(".top-bar"))
        header = box_of(page.locator(".page-header").first)
        rows.append((round(sw["x"]), round(ta["x"] + ta["width"]), round(header["x"] + header["width"] / 2)))
    wide, sheet = rows.pop(), box_of(page.locator(".page-col"))
    assert len(set(rows)) == 1, rows
    assert wide == (rows[0][0], round(sheet["x"] + sheet["width"]), rows[0][2]) and wide[1] > rows[0][1], (wide, rows)


@pytest.mark.parametrize("width, nav", [(641, 56), (700, 56), (1024, 232), (1440, 232)])
def test_the_bars_stand_in_the_middle_of_the_room_beside_the_navigation(page, wiki, width, nav):
    """The selection bar (on /tasks and in a page, whose column is a size
    container), a toast and the search's bar: centred in what the sidebar
    leaves of the window, and inside it with every button, however long
    the words searched for."""
    page.set_viewport_size({"width": width, "height": 800})
    list_page(page, wiki, "main/plans", "# Plans\n\n## One\n\n## Two\n\n## Three\n\n[[tasks: list=garden]]\n")
    for title in ("Order seeds", "Dig the bed"):
        page.request.post("/api/tasks", data={"title": title, "list": "garden", "start_date": _today()})   # started: Unplan too
    word = "pneumonoultramicroscopicsilicovolcanoconiosis"
    wiki.write("main/long", f"# Long\n\n## First\n\n{word} {word} {word}\n")
    page.context.grant_permissions(["clipboard-read", "clipboard-write"])

    def in_the_room(selector):
        bar = page.locator(selector)
        expect(bar).to_be_visible()
        assert box_of(page.locator(".sidebar"))["width"] == nav
        b = box_of(bar)
        assert abs(b["x"] + b["width"] / 2 - (nav + width) / 2) < 1, (selector, b)
        assert b["x"] >= nav + 15 and b["x"] + b["width"] <= width - 15, (selector, b)
        for button in bar.locator("button:visible").all():
            box = box_of(button)
            assert b["x"] <= box["x"] and box["x"] + box["width"] <= b["x"] + b["width"], (selector, button, box)

    for url in ("/tasks?list=garden&view=open", "/page/main/plans"):
        page.goto(url)
        page.locator(".task-item .task-title").first.click()
        page.locator(".task-item .task-title").last.click(modifiers=["Shift"])
        in_the_room(".tasks-selbar:visible")
    page.goto(f"/page/main/long?hl={word}+{word}+{word}")
    in_the_room(".search-hl-bar")
    page.locator("article h2").hover()
    page.locator("article h2 .heading-link").click()
    in_the_room(".task-undo-toast")
    # One long word breaks instead of pushing Undo out of the window.
    page.locator(".task-undo-toast span").first.evaluate("(el, w) => { el.textContent = w; }", word * 3)
    in_the_room(".task-undo-toast")


def test_editor_badges_clear_of_the_breadcrumb(page, wiki):
    # Regression: the badges, fixed at the top left, covered the start of
    # the editor's breadcrumb (the logo and the first crumb).
    wiki.write("main/draft", "# Draft\n\nNot committed yet.\n")   # → uncommitted badge
    page.set_viewport_size({"width": 1600, "height": 800})
    page.goto("/edit/main/draft")
    badge = page.locator("#uncommitted-badge")
    expect(badge).to_be_visible()
    b = box_of(badge)
    for sel in (page.locator(".breadcrumb > *"), page.locator(".page-header-actions :is(button, a)"),
                page_editor(page).locator):
        for el in sel.all():
            if el.is_visible():      # a button the toolbar hides has no box
                box = box_of(el)
                assert(b["x"] + b["width"] <= box["x"] or box["x"] + box["width"] <= b["x"] or
                        b["y"] + b["height"] <= box["y"] or box["y"] + box["height"] <= b["y"]), sel


def test_long_side_toc_fades_and_follows(new_page, wiki):
    # A TOC taller than the window scrolls in its column: a fade shows there
    # is more, and the section being read stays in view.
    text = "# Many\n\n" + "".join(f"## Section {i}\n\n" + "Text. " * 80 + "\n\n" for i in range(1, 41))
    wiki.write("main/many", text)
    page = new_page(viewport={"width": 1600, "height": 600})
    page.goto("/page/main/many")
    rail = page.locator(".rail-toc")
    expect(rail).to_have_class(re.compile(r"\brail-more-below\b"))
    expect(rail).not_to_have_class(re.compile(r"\brail-more-above\b"))
    page.evaluate("window.scrollBy(0, document.getElementById('section-30').getBoundingClientRect().top - 40)")
    active = page.locator(".rail-toc a.active")
    expect(active).to_have_text("Section 30")
    expect(rail).to_have_class(re.compile(r"\brail-more-above\b"))
    a, r = box_of(active), box_of(rail)
    assert r["y"] <= a["y"] and a["y"] + a["height"] <= r["y"] + r["height"]
    assert page.locator(".rail-links").evaluate("el => el.className").count("rail-more") == 0


def test_back_to_top_in_the_right_column(new_page, wiki):
    _side_wiki(wiki)
    page = new_page(viewport=BIG)
    page.goto("/page/main/release#part-1")
    top = page.locator(".rail-top")
    page.evaluate("window.scrollTo(0, 0)")
    expect(top).to_be_hidden()
    page.evaluate("window.scrollTo(0, 2000)")
    expect(top).to_be_visible()
    top.click()
    page.wait_for_function("() => window.scrollY === 0")
    assert page.url.endswith("/page/main/release")      # no #hash left behind
    expect(top).to_be_hidden()


def test_page_actions_scroll_away_with_the_top_row(new_page, wiki):
    # Regression: a copy of Edit and ⋯ showed at the top of the right column
    # once the header's scrolled away. They stay where they are, in the top
    # row, and scroll away with it.
    _side_wiki(wiki)
    page = new_page(viewport=BIG)
    page.goto("/page/main/release")
    actions, badge = page.locator(".page-header-actions"), page.locator("#uncommitted-badge")
    before, row = box_of(actions), box_of(badge)
    page.evaluate("window.scrollTo(0, 1500)")
    scrolled = page.evaluate("window.scrollY")
    assert scrolled > before["y"] + before["height"]    # the row is out of view
    after = box_of(actions)
    assert after["x"] == before["x"] and after["y"] == before["y"] - scrolled
    assert box_of(badge)["y"] == row["y"] - scrolled
    expect(page.locator(".rail").get_by_role("link", name="Edit")).to_have_count(0)
    expect(page.locator(".page-menu-btn")).to_have_count(1)


ACTIONS_TITLE = "A plan for everything that grows in the garden over the year and what it needs"
ACTIONS_PAGE = "main/projects/garden/the-long-folder-of-beds/a-plan-for-everything-that-grows"


def _right(box):
    return box["x"] + box["width"]


@pytest.mark.parametrize("width,wide", [(641, False), (1023, False), (1024, False), (1260, False),
                                        (1440, False), (1440, True), (1920, False), (1920, True)])   # code widens the sheet from 1440
def test_a_pages_buttons_end_the_top_row(new_page, wiki, width, wide):
    # Edit and ⋯ on the sheet's right edge, level with the row, a sheet made
    # wider by its code too; before them the uncommitted count, or the Sharing
    # chip, before that the path; the title has the whole width.
    code = "```\n" + "x" * 300 + "\n```\n"
    wiki.write(ACTIONS_PAGE, f"# {ACTIONS_TITLE}\n\nText.\n\n{code if wide else ''}")
    page = new_page(viewport={"width": width, "height": 700})
    page.goto(f"/page/{ACTIONS_PAGE}")
    for before in ("#uncommitted-badge", ".top-sharing"):
        if before == ".top-sharing":   # sharing mode hides the count
            sharing_on(page)
        expect(page.locator(before)).to_be_visible()
        actions = page.locator(".page-header-actions")
        edit, more = box_of(actions.get_by_role("link", name="Edit")), box_of(actions.locator(".page-menu-btn"))
        sheet, last, path = box_of(page.locator(".page-col")), box_of(page.locator(before)), box_of(page.locator(".breadcrumb"))
        if width >= 1440:
            assert (sheet["width"] > 769) == wide, sheet
        assert abs(_right(more) - _right(sheet)) < 1, (more, sheet)
        assert abs(_right(edit) + 8 - more["x"]) < 1 and abs(_right(last) + 8 - edit["x"]) < 1, (last, edit, more)
        assert _right(path) < last["x"], (path, last)
        assert page.locator(".breadcrumb").evaluate("el => el.scrollWidth <= el.clientWidth")
        for box in (edit, more):
            assert abs(box["y"] + box["height"] / 2 - last["y"] - last["height"] / 2) < 1, (before, box, last)
            assert box["y"] + box["height"] < sheet["y"], (box, sheet)
        assert page.locator(".page-header h1").evaluate("el => getComputedStyle(el).paddingInlineEnd") == "0px"
        assert horizontal_overflow(page) <= 0


def test_a_phone_keeps_the_pages_buttons_at_the_title(new_page, wiki):
    wiki.write(ACTIONS_PAGE, f"# {ACTIONS_TITLE}\n\nText.\n")
    phone = new_page(**TOUCH_PHONE)
    phone.goto(f"/page/{ACTIONS_PAGE}")
    actions, title = box_of(phone.locator(".page-header-actions")), box_of(phone.locator(".page-header h1"))
    assert title["y"] < actions["y"] < title["y"] + 10, (title, actions)
    assert abs(_right(actions) - _right(title)) < 1
    text = phone.locator(".page-header h1").evaluate(
        "h => { const r = document.createRange(); r.selectNodeContents(h.firstChild); return r.getBoundingClientRect().right; }")
    assert text <= actions["x"], (text, actions)
    assert phone.locator(".top-bar").evaluate("el => getComputedStyle(el).paddingInlineEnd") == "0px"


def test_tab_goes_from_the_path_to_the_pages_buttons(new_page, wiki):
    # The count, the path, Edit, ⋯, then the page: its title's link, then Commit under it.
    slug = layout.own("tester", "beds/plan")
    wiki.write(slug, "# Plan\n\nText.\n")
    page = new_page(viewport={"width": 800, "height": 700})
    page.goto(f"/page/{slug}")
    expect(page.locator("#uncommitted-badge")).to_be_visible()
    page.locator("#uncommitted-badge").focus()
    seen = []
    for _ in range(12):
        page.keyboard.press("Tab")
        seen.append(page.evaluate("""() => { const el = document.activeElement;
          return ['.breadcrumb', '.page-header-actions', '.page-header h1', '.page-meta-wrapper'].find(s => el.closest(s)) || el.tagName; }"""))
        if seen[-1] == ".page-meta-wrapper":
            break
        if seen[-1] == ".page-header-actions":
            style = page.evaluate("() => { const s = getComputedStyle(document.activeElement); return [s.outlineStyle, parseFloat(s.outlineWidth)]; }")
            assert style[0] != "none" and style[1] >= 1, style
    path = seen.count(".breadcrumb")
    assert path > 0 and seen == [".breadcrumb"] * path + [".page-header-actions"] * 2 + [".page-header h1", ".page-meta-wrapper"], seen


def test_a_page_from_the_uncommitted_list_keeps_its_row(new_page, wiki):
    # Commit and ← Uncommitted stand beside the title, and the top row
    # keeps no room for buttons it doesn't have.
    wiki.write("main/loose", "# Loose\n")
    page = new_page(viewport={"width": 1100, "height": 700})
    page.goto("/page/main/loose?from=uncommitted")
    back = page.locator(".page-header > .page-header-actions").get_by_role("link", name="← Uncommitted")
    title = box_of(page.locator(".page-header h1"))
    assert _right(title) <= box_of(back)["x"] and box_of(back)["y"] < title["y"] + title["height"]
    badge = page.locator("#uncommitted-badge")
    expect(badge).to_be_visible()
    assert abs(_right(box_of(badge)) - _right(box_of(page.locator(".top-bar")))) < 1


@pytest.mark.parametrize("wide", ["table", "wrapping table", "code", ""])
def test_the_visual_editors_sheet_is_as_wide_as_the_views(new_page, wiki, wide):
    """A page whose view has the wider sheet, for a table or code wider than
    the text, stands at the same place in the visual editor. Typing never
    changes the sheet, though the view would then have another; the
    markdown editor has none."""
    block = {"table": UNBREAKABLE, "code": f"```\n{'x' * 300}\n```\n",
             "wrapping table": f"| A | B |\n|---|---|\n| {'some words ' * 15} | {'and more ' * 15} |\n"}.get(wide, "")
    wiki.write("main/sheet", f"# Sheet\n\nText.\n\n| Small | B |\n|---|---|\n| here | 2 |\n\n{block}")
    page = new_page(viewport={"width": 1600, "height": 900})
    page.goto("/page/main/sheet")
    sheet = page.locator(".page-col")

    def at():
        box = box_of(sheet)
        return round(box["x"]), round(box["width"])
    view = at()
    assert (view[1] > 768) == bool(wide), view
    visual_editor_default(page)
    page.goto("/edit/main/sheet")
    cell = page.locator(".zv-host td", has_text="here")
    expect(cell).to_be_visible()
    assert at() == view
    cell.click()
    page.keyboard.type("unbreakable" * 12)
    expect(cell).to_contain_text("unbreakable" * 12)
    assert at() == view
    switch_editor(page, "markdown")
    expect(sheet).not_to_have_class(re.compile("sheet-wide"))


def test_the_visual_editors_sheet_follows_the_window_as_the_views_does(new_page, wiki):
    """Neither has the wider sheet below 1260px, and opened there each has
    the one its page needs once the window is wider, then narrower again. A
    table almost as wide as the text needs none at any width."""
    for name, text in (("wide", UNBREAKABLE), ("near", f"| A |\n|---|\n| {'x' * 86} |\n")):
        wiki.write(f"main/{name}", f"# Sheet\n\nText.\n\n{text}")
    page = new_page(viewport={"width": 1100, "height": 900})
    seen = {}
    for where in ("page", "edit"):
        if where == "edit":
            visual_editor_default(page)
        for name in ("wide", "near"):
            page.set_viewport_size({"width": 1100, "height": 900})
            page.goto(f"/{where}/main/{name}")
            expect(page.locator(".page-content table:visible").first).to_be_visible()
            for width in (1100, 1280, 1600, 1100, 1600):
                page.set_viewport_size({"width": width, "height": 900})
                still(page)
                sheet = page.locator(".page-col")
                seen.setdefault((where, name), []).append(
                    ("sheet-wide" in sheet.get_attribute("class"), round(box_of(sheet)["width"])))
    for name in ("wide", "near"):
        assert seen["edit", name] == seen["page", name], (name, seen)
    assert [wide for wide, _ in seen["page", "wide"]][::2] == [False, True, True], seen


UNBROKEN = "Donaudampfschifffahrtsgesellschaftskapitän"


@pytest.mark.parametrize("width", [320, 360])
@pytest.mark.parametrize("title", ["Plan", UNBROKEN])
def test_a_heading_and_its_buttons_fit_a_phone(new_page, wiki, title, width):
    """The headers with buttons beside the heading: a page's change not
    committed, a page from that list, the list, a page's change and
    version, a folder. Buttons that don't fit beside it are under it, and a
    word wider than the screen breaks."""
    wiki.write("main/beds/plan", f"# {title}\n")
    wiki.git("add", "-A")
    wiki.git("commit", "-qm", "Plan")
    save = wiki.git("rev-parse", "HEAD").strip()
    wiki.write("main/beds/plan", f"# {title}\n\nMore.\n")
    phone = new_page(**TOUCH_PHONE | {"viewport": {"width": width, "height": 700}})
    for path, buttons in (("/diff-uncommitted/main/beds/plan", ["Commit", "← Uncommitted"]),
                          ("/page/main/beds/plan?from=uncommitted", ["Commit", "← Uncommitted"]),
                          ("/uncommitted", ["Commit All"]),
                          (f"/diff/main/beds/plan/{save}", ["← History"]),
                          (f"/revision/main/beds/plan/{save}", ["← History"]),
                          ("/folder/main/beds", ["New page here", "Move folder…"])):
        phone.goto(path)
        shown = phone.locator(".page-header > .page-header-actions .btn:visible")
        expect(shown).to_have_text(buttons)
        for part in [phone.locator(".page-header h1"), *shown.all()]:
            box = box_of(part)
            assert box["x"] >= 0 and _right(box) <= width, (path, box)
        words = phone.locator(".page-header h1").evaluate("""h => { const r = document.createRange();
            r.selectNodeContents(document.createTreeWalker(h, NodeFilter.SHOW_TEXT).nextNode()); return r.getBoundingClientRect().right; }""")
        assert words <= width, path


def test_page_menu(page, wiki):
    # The header's ⋯: keyboard (↓/↑ wrap, Esc back to the ⋯), History,
    # Rename… in a dialog, Delete… in its confirmation dialog; Watch and
    # Move to space… too, and for the tester alone no Discuss… (a team's).
    wiki.write("main/talk", "# Talk\n\n## One\n\nText.\n")
    page.goto("/page/main/talk")
    more = page.locator(".page-header-actions").get_by_role("button", name="More actions")
    menu = page.locator("#page-menu")
    expect(menu).to_be_hidden()
    more.click()
    expect(more).to_have_attribute("aria-expanded", "true")
    assert menu.evaluate("m => [...m.querySelectorAll('[role=menuitem]')].map(i => i.firstChild.textContent)") \
        == ["Present", "History", "Print…", "Watch", "Move to space…", "Rename…", "Delete…"]
    expect(menu.get_by_role("menuitem", name="Present")).to_be_focused()
    page.keyboard.press("ArrowUp")                  # wraps to the last
    expect(menu.get_by_role("menuitem", name="Delete…")).to_be_focused()
    more.evaluate("b => b.addEventListener('focus', () => { window.__atFocus = b.getAttribute('aria-expanded'); })")
    page.keyboard.press("Escape")
    expect(menu).to_be_hidden()
    expect(more).to_be_focused()
    assert page.evaluate("window.__atFocus") == "false"     # closed already as a screen reader reads the button
    expect(more).to_have_attribute("aria-expanded", "false")
    # A click outside closes it.
    more.click()
    page.mouse.click(5, 400)
    expect(menu).to_be_hidden()
    # Rename… renames from the page view and lands on the renamed page.
    more.click()
    menu.get_by_role("menuitem", name="Rename…").click()
    field = page.locator("#page-rename-input")
    expect(field).to_be_focused()
    field.fill("main/speech")
    page.locator("#page-rename-dialog").get_by_role("button", name="Rename").click()
    page.wait_for_url("**/page/main/speech")
    assert (wiki.root / "main/speech.md").exists() and not (wiki.root / "main/talk.md").exists()
    # A taken name brings the dialog back with the error.
    wiki.write("main/other", "# Other\n")
    more.click()
    menu.get_by_role("menuitem", name="Rename…").click()
    field.fill("main/other")
    page.keyboard.press("Enter")
    expect(page.locator("#page-rename-dialog")).to_be_visible()
    expect(page.locator("#page-rename-dialog")).to_contain_text('A page named "main/other" already exists')
    expect(page).not_to_have_url(re.compile("rename_name"))   # waits: page.url may be a moment behind the dialog
    page.keyboard.press("Escape")
    # Delete… asks first.
    more.click()
    menu.get_by_role("menuitem", name="Delete…").click()
    expect(page.locator("#page-delete-dialog")).to_be_visible()
    page.locator("#page-delete-dialog").get_by_role("button", name="Cancel").click()
    assert (wiki.root / "main/speech.md").exists()
    # History is a link.
    more.click()
    expect(menu.get_by_role("menuitem", name="History")).to_have_attribute("href", "/history/main/speech")


def test_section_jump_keys(page, wiki):
    # ] / [ step through the page's sections (any width), the anchor in the
    # URL; the side TOC follows. At the ends nothing happens.
    _side_wiki(wiki)
    page.goto("/page/main/release")
    top = lambda hid: page.evaluate(f"document.getElementById('{hid}').getBoundingClientRect().top")
    page.keyboard.press("]")
    assert abs(top("part-1") - 40) < 2 and page.url.endswith("#part-1")
    page.keyboard.press("]")
    page.keyboard.press("]")
    assert abs(top("part-3") - 40) < 2 and page.url.endswith("#part-3")
    page.keyboard.press("[")
    assert abs(top("part-2") - 40) < 2 and page.url.endswith("#part-2")
    page.keyboard.press("[")
    page.keyboard.press("[")                     # before the first: the top
    assert page.evaluate("window.scrollY") == 0
    for _ in range(10):
        page.keyboard.press("]")
    assert page.url.endswith("#code-and-tables")  # stops at the last


def test_wide_images_use_the_middle_column(new_page, wiki):
    assets = wiki.root / layout.uploads()
    assets.mkdir(exist_ok=True)
    for name, w in (("wide.svg", 1400), ("small.svg", 200)):
        (assets / name).write_text(f'<svg xmlns="http://www.w3.org/2000/svg" width="{w}" height="80">'
                                   f'<rect width="{w}" height="80" fill="#888"/></svg>')
    wiki.write("main/pics", "# Pics\n\nSome text to measure the column by, long enough to fill a line of it.\n\n"
                       "![wide](/_assets/wide.svg)\n\n![small](/_assets/small.svg)\n\n"
                       "In a sentence ![wide](/_assets/wide.svg) stays.\n\n[[tasks:]]\n")
    page = new_page(viewport=BIG)
    page.goto("/page/main/pics")
    text = box_of(page.locator(".page-content > p").first)
    col = box_of(page.locator(".page-col"))
    imgs = page.locator(".page-content img")
    expect(imgs.first).to_have_js_property("complete", True)
    wide, small, inline = (box_of(i) for i in imgs.all())
    assert wide["width"] > text["width"] + 100 and wide["width"] <= col["width"] + 1
    assert abs(wide["x"] + wide["width"] / 2 - (text["x"] + text["width"] / 2)) < 1
    assert small["width"] == 200 and abs(small["x"] - text["x"]) < 1
    assert inline["width"] <= text["width"] + 1
    tasks = box_of(page.locator(".tasks-app"))     # a task list keeps the text's width
    assert abs(tasks["width"] - text["width"]) < 1 and abs(tasks["x"] - text["x"]) < 1


def test_tasks_quicknote_and_wiki_content_share_one_place(new_page, wiki):
    # Every view's content is in one place, on big screens and small: a
    # page's text, a task list embed on it and search results are the text's
    # width; /tasks and Notes, on a sheet as wide as a page's, have narrower
    # sides from 1024px. Where /tasks has its details beside the list the two
    # are in the middle together (test_task_panel.py).
    _side_wiki(wiki)
    wiki.write("main/tasks", "# Tasks\n\n[[tasks:]]\n")
    wiki.write(layout.own(settings.TEST_USER, "2026-10-01_09-00-00_note"), "# Note\n")   # the signed-in user's Notes
    # 1440: side columns, but less room than BIG; they used to squeeze the
    # page's text there.
    for viewport in (BIG, {"width": 1440, "height": 900}, {"width": 1100, "height": 900}):
        page = new_page(viewport=viewport)
        boxes = {}
        page.goto("/page/main/release")
        boxes["text"] = box_of(page.locator(".page-content"))
        page.goto("/page/main/tasks")
        boxes["embed"] = box_of(page.locator(".tasks-app"))
        page.goto("/tasks")
        beside = page.locator(".task-panel").is_visible()
        assert beside == (viewport["width"] >= 1260), viewport
        if not beside:
            boxes["tasks"] = box_of(page.locator(".tasks-app"))
        page.goto("/notes")
        boxes["quicknote"] = box_of(page.locator(".notes-list"))
        page.goto("/search?q=note")
        boxes["search"] = box_of(page.locator(".search-results"))
        middles = {k: round(b["x"] + b["width"] / 2) for k, b in boxes.items()}
        assert len(set(middles.values())) == 1, (viewport, middles)
        widths = {k: round(b["width"]) for k, b in boxes.items()}
        assert widths == {"text": 672, "embed": 672, "search": 672, "quicknote": 710, **({} if beside else {"tasks": 710})}, (viewport, widths)


def test_section_task_chip_opens_its_tasks(page, wiki):
    wiki.write("main/garden", "# Garden\n\n## Beds\n\nSoil.\n")
    page.request.post("/api/tasks", data={"title": "Weed [[/main/garden#Beds]]"})
    page.goto("/page/main/garden")
    chip = page.locator(".section-header .section-tasks")
    has_icon(chip.locator("summary"), "tasks", "Linked tasks")
    expect(chip.locator("summary")).to_have_text("1")
    expect(chip.locator("ul")).to_be_hidden()
    chip.locator("summary").click()
    link = chip.locator("ul a")
    expect(link).to_have_text("Weed /main/garden › Beds")
    # The link leads to the task in the tasks; a click opens its dialog on the page (js/discuss.js).
    expect(link).to_have_attribute("href", re.compile(r"^/tasks\?task="))
    link.click()
    modal = page.locator("#task-edit-modal")
    expect(modal).to_be_visible()
    expect(modal.locator("#task-edit-title")).to_have_value("Weed [[/main/garden#Beds]]")
    assert page.url.endswith("/page/main/garden")


@pytest.mark.parametrize("width", [1920, 1000])
def test_top_row_is_one_aligned_row(new_page, wiki, monkeypatch, width):
    # Regression: the status badges were fixed to the window's corner, above
    # and left of the row. Badge and path share the row's centre line, and the
    # last item ends where the page's Edit and ⋯ begin, which end on the
    # content's right edge: the Sharing chip while
    # sharing mode is on, which hides the badge, else the badge. 🌐 is in the
    # sidebar, by the logo.
    monkeypatch.setattr(settings, "ZONE_ALLOW_REMOTE", True)
    _side_wiki(wiki)                                   # uncommitted pages: the badge shows
    page = new_page(viewport={"width": width, "height": 700})
    page.goto("/page/main/release")
    middle = lambda sel: (lambda b: b["y"] + b["height"] / 2)(box_of(page.locator(sel).first))  # noqa: E731
    edge = box_of(page.locator(".top-bar"))

    def ends_the_row(selector):
        expect(page.locator(selector)).to_be_visible()
        box = box_of(page.locator(selector))
        assert abs(middle(selector) - middle(".breadcrumb > a:not(.breadcrumb-home)")) < 1.5, selector
        buttons = box_of(page.locator(".page-header-actions"))
        assert abs(box["x"] + box["width"] + 8 - buttons["x"]) < 1, (selector, box, buttons)
        assert abs(buttons["x"] + buttons["width"] - (edge["x"] + edge["width"])) < 1, (buttons, edge)
        path = box_of(page.locator(".breadcrumb"))
        assert path["x"] == edge["x"] and path["x"] + path["width"] < box["x"], (selector, path)

    ends_the_row("#uncommitted-badge")
    globe, logo, side = (box_of(page.locator(f".sidebar {sel}")) for sel in (".remote-badge", ".sidebar-home svg", ".top-search"))
    expect(page.locator(".remote-badge")).to_have_count(1)
    expect(page.locator(".remote-badge")).to_have_attribute("title", "Remote access enabled")
    assert globe["x"] >= side["x"] - 1 and globe["x"] + globe["width"] <= side["x"] + side["width"] + 1 and globe["y"] + globe["height"] <= side["y"]
    if width >= 1024:
        assert abs(globe["y"] + globe["height"] / 2 - (logo["y"] + logo["height"] / 2)) < 1.5, (globe, logo)
    with page.expect_navigation():
        page.keyboard.press("Shift+S")
    ends_the_row(".top-sharing")


def test_history_flow(page, wiki):
    # History lists versions; a row opens one, ← Older / Newer → step through
    # them, Restore asks first, and "What this save changed" shows the diff.
    for text in ("v1", "v2", "v3"):
        page.request.post("/edit/main/talk", form={"content": f"# Talk\n\n{text}\n"})
    page.goto("/history/main/talk")
    rows = page.locator(".hist-row")
    expect(rows).to_have_count(3)
    expect(rows.first.locator(".hist-badge")).to_have_text("Current")
    rows.nth(2).locator(".hist-main").click()
    expect(page.locator(".version-where")).to_contain_text("2 versions back")
    expect(page.locator("article.page-content")).to_have_text("v1")
    page.get_by_role("link", name="Newer →").click()
    expect(page.locator("article.page-content")).to_have_text("v2")
    # Declining the question changes nothing; accepting restores. The question
    # is asked by a module, so wait until the page's modules have run: a click
    # before that submits the form unasked.
    page.wait_for_load_state("load")
    page.once("dialog", lambda d: d.dismiss())
    page.get_by_role("button", name="Restore this version").click()
    expect(page.locator(".version-where")).to_contain_text("1 version back")
    assert "v3" in wiki.read("main/talk")
    page.once("dialog", lambda d: d.accept())
    page.get_by_role("button", name="Restore this version").click()
    page.wait_for_url("**/page/main/talk")
    assert "v2" in wiki.read("main/talk")
    page.goto("/history/main/talk")
    expect(rows.first.locator(".hist-what")).to_contain_text("Restored the version of")
    rows.nth(1).get_by_role("link", name="Changes").click()
    expect(page.locator(".diff-view .diff-add")).to_have_text("+v3")
    page.get_by_role("link", name="View this version").click()
    expect(page.locator("article.page-content")).to_have_text("v3")


def test_move_quicknote_to_wiki(page, wiki):
    # A note's ⋯ has Move to wiki…: folder, name (its title), the
    # date and the page to link from, with the page's slug previewed while
    # typing.
    note = layout.own(settings.TEST_USER, "2026-10-08_14-03-11_alex-notes")   # the signed-in user's note
    wiki.write(note, "# Alex notes\n\nText.\n")
    wiki.write("main/conversations/2026-07-08_debrief", "# Debrief\n")
    wiki.write("main/conversations/index", "# Conversations\n")
    page.goto(f"/page/{note}")
    page.locator(".page-header-actions").get_by_role("button", name="More actions").click()
    page.locator("#page-menu").get_by_role("menuitem", name="Move to wiki…").click()
    dialog = page.locator("#page-promote-dialog")
    expect(page.locator("#promote-name")).to_be_focused()
    expect(page.locator("#promote-slug")).to_have_text("main/alex-notes")
    link_from = page.locator("#promote-link-from")
    # No folder: the home page is suggested to link from.
    expect(link_from).to_have_value("main/index")
    # A folder without an index page: none.
    page.locator("#promote-folder").fill("main/journal")
    expect(link_from).to_have_value("")
    page.locator("#promote-folder").fill("main/conversations/")
    # The folder's index page is suggested to link from.
    expect(link_from).to_have_value("main/conversations/index")
    page.locator("#promote-name").fill("Alex sync")
    dialog.get_by_label("Keep the date").check()
    expect(page.locator("#promote-slug")).to_have_text("main/conversations/2026-10-08_alex-sync")
    page.context.grant_permissions(["clipboard-read", "clipboard-write"])
    dialog.get_by_role("button", name="Move").click()
    # Out of the private space it asks first; the yes moves it.
    expect(dialog.locator(".rename-ask")).to_be_visible()
    dialog.get_by_role("button", name="Yes, move it").click()
    # The page to link from opens in the editor, the link in the clipboard.
    page.wait_for_url("**/edit/main/conversations/index")
    assert (wiki.root / "main/conversations/2026-10-08_alex-sync.md").exists()
    link = "[[/main/conversations/2026-10-08_alex-sync|Alex notes]]"
    hint = page.locator(".paste-hint")
    expect(hint).to_contain_text("Link copied.")
    expect(hint.locator("code")).to_have_text(link)
    assert page.evaluate("navigator.clipboard.readText()") == link
    editor = page_editor(page)
    editor.focus()
    page.keyboard.press("Control+End")
    page.keyboard.press("Control+v")
    editor.expect_text(f"# Conversations\n{link}")
    hint.get_by_role("button", name="Close").click()
    expect(hint).to_have_count(0)
    assert not (wiki.root / f"{note}.md").exists()


def test_append_quicknote_to_page(page, wiki):
    # Append to page…: pick the page, keep the suggested heading, and land
    # on the new section there.
    note = layout.own(settings.TEST_USER, "2026-10-08_14-03-11_alex-notes")   # the signed-in user's note
    wiki.write(note, "# Alex notes\n\nText.\n")
    wiki.write("main/people/alex", "# Alex\n\nAbout.\n")
    page.goto(f"/page/{note}")
    page.locator(".page-header-actions").get_by_role("button", name="More actions").click()
    page.locator("#page-menu").get_by_role("menuitem", name="Append to page…").click()
    dialog = page.locator("#page-append-dialog")
    expect(page.locator("#append-page")).to_be_focused()
    expect(page.locator("#append-heading")).to_have_value("Alex notes (2026-10-08)")
    page.locator("#append-page").fill("main/people/alex")
    dialog.get_by_role("button", name="Append").click()
    # Out of the private space it asks first; the yes appends it.
    expect(dialog.locator(".rename-ask")).to_be_visible()
    dialog.get_by_role("button", name="Yes, append it").click()
    page.wait_for_url("**/page/main/people/alex#alex-notes-2026-10-08")
    expect(page.locator("#alex-notes-2026-10-08")).to_be_visible()
    assert not (wiki.root / f"{note}.md").exists()
    # A page that doesn't exist brings the dialog back with the error.
    wiki.write(note, "# Alex notes\n")
    page.goto(f"/page/{note}")
    page.locator(".page-header-actions").get_by_role("button", name="More actions").click()
    page.locator("#page-menu").get_by_role("menuitem", name="Append to page…").click()
    page.locator("#append-page").fill("main/nowhere")
    page.keyboard.press("Enter")
    expect(dialog).to_be_visible()
    expect(dialog).to_contain_text("There is no page of that name")
    expect(page.locator("#append-page")).to_have_value("main/nowhere")
    expect(page).not_to_have_url(re.compile("append_page"))   # waits: page.url may be a moment behind the dialog


@pytest.mark.parametrize("width", [320, 390, 1100, 1600])
def test_uncommitted_list_layout(new_page, wiki, width):
    # Commit All sits in the header, ending where the list ends (it was a
    # bare button under the list, at the window's edge from 1320px), and on
    # a phone the list fits the screen.
    wiki.write("main/loose", "# Loose\n")
    wiki.write("main/other-notes", "# Other notes with a longer title\n")
    page = new_page(viewport={"width": width, "height": 700})
    page.goto("/uncommitted")
    btn = box_of(page.locator(".page-header-actions #commit-all-btn"))
    table = box_of(page.locator(".hist-table"))
    assert abs(btn["x"] + btn["width"] - (table["x"] + table["width"])) < 1
    assert horizontal_overflow(page) <= 0
    assert table["x"] + table["width"] <= width


def test_heading_links_copy_page_and_section_urls(page, wiki):
    # A link icon after the title and each heading, hidden until hovered;
    # a click copies the page's or the section's URL.
    wiki.write("main/linked", "# Linked\n\n## First part\n\nText.\n\n### A detail\n\nMore.\n")
    page.goto("/page/main/linked")
    page.context.grant_permissions(["clipboard-read", "clipboard-write"])
    title_link = page.locator(".page-header h1 .heading-link")
    section_link = page.locator("article h2#first-part .heading-link")
    expect(page.locator("article .heading-link")).to_have_count(2)
    # After the heading's text, not in the margin left of it.
    for h, link in ((page.locator(".page-header h1"), title_link), (page.locator("article h2#first-part"), section_link)):
        assert box_of(link)["x"] > box_of(h)["x"] + 20
    # The section's ✎, always shown, is as muted as the fold's chevron, not a link's colour.
    signs = [page.locator(s).first for s in ("article .section-edit-btn", "article .section-fold")]
    pencil, chevron = (s.evaluate("el => getComputedStyle(el).color") for s in signs)
    assert pencil == chevron
    expect(section_link).to_have_css("opacity", "0")
    page.locator("article h2#first-part").hover()
    expect(section_link).not_to_have_css("opacity", "0")
    section_link.click()
    expect(page.locator(".task-undo-toast")).to_contain_text("Link copied")
    # A ✓ in the icon's place for a moment.
    expect(section_link).to_have_class(re.compile(r"\bcopied\b"))
    expect(section_link).not_to_have_class(re.compile(r"\bcopied\b"), timeout=3000)
    base = page.url.split("#")[0]
    assert page.evaluate("navigator.clipboard.readText()") == base + "#first-part"
    assert page.url.endswith("#first-part")
    page.locator(".page-header h1").hover()
    title_link.click()
    assert page.evaluate("navigator.clipboard.readText()") == base
    # The rail's "On this page" and the title text are unchanged.
    expect(page.locator(".page-header h1")).to_have_text("Linked")


# The title's text line by line, and its box: the view's header, the editor's first H1.
TITLE_LINES_JS = """sel => {
  const h1 = document.querySelector(sel), lines = [];
  const text = document.createTreeWalker(h1, NodeFilter.SHOW_TEXT).nextNode();
  for (const word of text.data.matchAll(/\\S+/g)) {
    const range = document.createRange();
    range.setStart(text, word.index); range.setEnd(text, word.index + word[0].length);
    const top = Math.round(range.getBoundingClientRect().top);
    if (lines.at(-1)?.top === top) lines.at(-1).words += ' ' + word[0]; else lines.push({ top, words: word[0] });
  }
  return { lines: lines.map(l => l.words), line: parseFloat(getComputedStyle(h1).lineHeight),
    height: (h1.closest('.page-header') || h1).getBoundingClientRect().height };
}"""


@pytest.mark.parametrize("title,lines", [
    ("Garden plan", 1), ("A plan for the beds", 2), ("Garden plans for the coming year", 3)])
def test_a_phones_title_has_no_empty_line_for_its_link_icon(new_page, wiki, title, lines):
    """The hidden copy-link icon after a page's title takes no room on a
    phone, so it never wraps to a line of its own; the editor's title
    breaks at the same words and is as high."""
    wiki.write("main/garden", f"# {title}\n\nText.\n")
    page = new_page(viewport=PHONE)
    page.goto("/page/main/garden")
    expect(page.locator(".page-header h1 .heading-link")).to_have_count(1)
    still(page)
    view = page.evaluate(TITLE_LINES_JS, ".page-header h1")
    assert horizontal_overflow(page) == 0
    page.request.post("/admin/wiki/editor", form={"editor": "visual"}, max_redirects=0)
    page.goto("/edit/main/garden")
    expect(page.locator("#editor-form[data-surface=visual]")).to_have_count(1)
    expect(page.locator(".zv-host .ProseMirror > h1")).to_have_text(title)
    still(page)
    edit = page.evaluate(TITLE_LINES_JS, ".zv-host .ProseMirror > h1")
    assert horizontal_overflow(page) == 0
    assert view["lines"] == edit["lines"] and len(view["lines"]) == lines, (view, edit)
    # The rule and the room above it are less than half a line.
    fits = [part["height"] < (lines + .5) * part["line"] for part in (view, edit)]
    assert fits == [True, True], ("an empty line under the title", view, edit)
    assert abs(view["height"] - edit["height"]) <= 1, (view, edit)


def test_rename_into_private_asks_first(page, wiki, monkeypatch):
    # A move to another space: the dialog comes back with the question, the name kept.
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "token")})
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    wiki.write("main/ideas", "# Ideas\n")
    page.goto("/page/main/ideas")
    page.locator(".page-header-actions").get_by_role("button", name="More actions").click()
    page.get_by_role("menuitem", name="Rename…").click()
    dialog = page.locator("#page-rename-dialog")
    dialog.locator("#page-rename-input").fill(layout.own("alice", "ideas"))
    dialog.get_by_role("button", name="Rename").click()
    expect(dialog).to_be_visible()
    expect(dialog.locator(".rename-ask")).to_contain_text(say.same(space=say.personal("alice")))
    expect(dialog.locator("#page-rename-input")).to_have_value(layout.own("alice", "ideas"))
    expect(page).not_to_have_url(re.compile("rename_"))
    assert (wiki.root / "main/ideas.md").exists()
    dialog.get_by_role("button", name="Yes, move it").click()
    page.wait_for_url(f"**/page/{layout.own("alice", "ideas")}")


def test_the_remote_badge_leaves_a_page_before_the_login_in_place(no_users, new_page, wiki, monkeypatch):
    # Regression: on the pages before a login (setup, forgot, signup, oauth,
    # welcome) the top bar has no row, and 🌐 fell into the page's flow, a
    # line of its own that pushed the form down. It sits in the margin left
    # of the content's edge, out of the flow.
    page = new_page(viewport={"width": 1000, "height": 700})
    tops = {}
    for remote in (False, True):
        monkeypatch.setattr(settings, "ZONE_ALLOW_REMOTE", remote)
        page.goto("/setup")
        tops[remote] = box_of(page.locator("form.login-form"))["y"]
    globe, form = box_of(page.locator(".remote-badge")), box_of(page.locator("form.login-form"))
    assert tops[True] == tops[False], tops
    assert globe["x"] >= 0 and globe["y"] < form["y"], (globe, form)


def test_an_overflowing_path_stays_under_the_badges(new_page, wiki):
    # With the browser's text two times its size and more, a 641px window's
    # row leaves the path less room than its "…", separators and backlinks
    # chip need; it runs on under the count or the Sharing chip, which cover
    # it: nothing of it shows through them or in the gap before them.
    slug = "main/garden/beds/a-long-page-name-here"
    wiki.write(slug, "# A long page name here\n")
    wiki.write("main/plans", "# Plans\n\nSee [[garden/beds/a-long-page-name-here]].\n")
    page = new_page(viewport={"width": 641, "height": 700})
    page.goto(f"/page/{slug}")
    expect(page.locator(".breadcrumb-right")).to_be_visible()
    for sel, size in (("#uncommitted-badge", 36), (".top-sharing", 32)):
        if sel == ".top-sharing":   # sharing mode hides the badge and the backlinks chip
            sharing_on(page)
        page.add_style_tag(content=f"html {{ font-size: {size}px; }}")
        item, path = page.locator(sel), page.locator(".breadcrumb")
        expect(item).to_be_visible()
        still(page)
        at, gap = box_of(item), size / 2
        ends = path.evaluate("el => el.getBoundingClientRect().x + el.scrollWidth")
        assert ends > at["x"] + 10, (sel, "the path doesn't reach it: the test shows nothing", ends)
        clip = {"x": at["x"] - gap, "y": at["y"], "width": at["width"] + gap, "height": at["height"]}
        with_path = page.screenshot(clip=clip)
        path.evaluate("el => { el.style.visibility = 'hidden'; }")
        assert page.screenshot(clip=clip) == with_path, sel


@pytest.fixture
def large_text_browser(playwright_driver):
    """Chromium with its text size set to 32px, twice the usual: what em in a
    media query goes by, which no style on the page changes."""
    b = playwright_driver.chromium.launch(args=["--blink-settings=defaultFontSize=32"])
    yield b
    b.close()


def test_the_uncommitted_list_keeps_its_titles_whole_at_twice_the_text(large_text_browser, base_url, wiki):
    wiki.write("main/other-notes", "# Other notes with a longer title\n")
    ctx, page = _new_page(large_text_browser, base_url)
    for width in (390, 320):
        page.set_viewport_size({"width": width, "height": 800})
        page.goto("/uncommitted")
        assert box_of(page.locator(".hist-msg"))["width"] >= 160, width       # 5rem
        diff, view = (box_of(page.locator(".hist-acts .btn", has_text=t)) for t in ("Diff", "View"))
        assert view["y"] >= diff["y"] + diff["height"], width                 # as on a small phone
    ctx.close()


def test_the_right_column_asks_for_room_in_the_texts_size(large_text_browser, base_url, wiki):
    # Regression: the column came at 1260px whatever the text's size, and
    # left the sheet so little beside it that the title ran out of it and
    # Edit and ⋯ lay over the count and the Sharing chip.
    wiki.write(ACTIONS_PAGE, f"# {ACTIONS_TITLE}\n\nText.\n\n" + "".join(f"## Part {i}\n\nText.\n\n" for i in range(4)))
    ctx, page = _new_page(large_text_browser, base_url)
    page.goto(f"/page/{ACTIONS_PAGE}")
    assert page.evaluate("getComputedStyle(document.documentElement).fontSize") == "32px"
    for last in ("#uncommitted-badge", ".top-sharing"):
        if last == ".top-sharing":   # sharing mode hides the count
            sharing_on(page)
        for width in (1260, 1320, 1440, 2519, 2520):
            page.set_viewport_size({"width": width, "height": 900})
            still(page)
            assert page.locator(".rail").is_visible() == (width >= 2520), width
            item, buttons = box_of(page.locator(last)), box_of(page.locator(".page-header-actions"))
            sheet, row = box_of(page.locator(".page-col")), box_of(page.locator(".top-bar"))
            assert row["x"] <= item["x"] and _right(item) <= buttons["x"], (width, last, item, buttons)
            assert abs(_right(buttons) - _right(sheet)) < 1, (width, buttons, sheet)
            title = page.locator(".page-header h1").evaluate(
                "h => { const r = document.createRange(); r.selectNodeContents(h.firstChild); return r.getBoundingClientRect().right; }")
            assert title <= _right(sheet), (width, title, sheet)
    ctx.close()


@pytest.mark.parametrize("scheme", ["light", "dark"])
def test_the_focus_shows_on_what_the_accent_fills(new_page, wiki, scheme):
    # A filled button: the ring isn't in the colour under it.
    page = new_page(color_scheme=scheme)

    def ring(target):
        page.keyboard.press("Tab")   # the keyboard is in use: focus() shows the ring
        target.focus()
        return target.evaluate("""e => { const s = getComputedStyle(e);
            return [s.outlineStyle, s.outlineWidth, parseFloat(s.outlineOffset) < 0, s.outlineColor === s.color,
                    s.outlineColor !== s.backgroundColor]; }""")

    page.goto("/new")
    shown = ["solid", "2px", True, True, True]
    assert ring(page.get_by_role("button", name="Create", exact=True)) == shown


def test_links_outside_a_pages_text_have_the_links_colour(page, wiki):
    # Not the browser's own blue.
    wiki.write("main/garden", "# Garden\n")
    wiki.git("add", "-A")
    wiki.git("commit", "-m", "A garden")
    page.goto("/help")
    link = page.evaluate("""() => { const i = document.body.appendChild(document.createElement('i'));
        i.style.color = 'var(--link)'; return getComputedStyle(i).color; }""")
    expect(page.locator(".help-next")).to_have_css("color", link)
    page.goto("/history/main/garden")
    expect(page.locator(".hist-intro a").first).to_have_css("color", link)
