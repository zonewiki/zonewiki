"""A task's row in a wide list (docs/spec/tasks.md, Cards): who has it in a
column at the right, its tags beside the title or all of them under it."""

import re
from datetime import date, timedelta

import pytest
from playwright.sync_api import expect

from conftest import TOUCH_PHONE, box_of, make_list, still
from tests import settings

URL = "/tasks?view=open&group=none"
MANY = ["house", "money", "repair", "offers", "winter", "kitchen", "loft", "phone"]
OFFERS = "Compare offers for the new windows and the front door"
LONG = "Clear the cellar before the plumber comes, and carry what is left of the old shelves " + "up to the loft " * 6


def day(offset):
    return (date.today() + timedelta(days=offset)).isoformat()


ROWS = {
    "Family form": {"assignee": "anna", "due_date": day(-3), "description": "Some"},
    "Shelf": {"assignee": "ben", "tags": ["garden"]},
    "Book the holiday": {"assignee": "anna", "tags": ["travel", "family"], "due_date": day(40), "description": "Some"},
    "Agenda": {"tags": ["school"], "due_date": day(1)},
    OFFERS: {"assignee": "ben", "tags": MANY, "due_date": day(60), "description": "Some"},
    "Bare": {},
}


@pytest.fixture()
def rows(new_page, wiki, monkeypatch):
    """Opens a list with these tasks at a width, signed in as carla."""
    names = ("anna", "ben", "carla", "maximiliane-von-hohenstein")
    monkeypatch.setattr(settings, "USERS", {name: ("pw", "") for name in names})
    monkeypatch.setattr(settings, "USER_SETTINGS", {"carla": {"role": "admin"}})

    def show(tasks=ROWS, width=1100, height=900, url=URL, **ctx):
        page = new_page(**{"viewport": {"width": width, "height": height}, **ctx})
        page.request.post("/login", form={"username": "carla", "password": "pw"})
        if tasks:
            make_list(page, "home")
        for title, extra in tasks.items():
            resp = page.request.post("/api/tasks", data={"title": title, "list": "home", **extra})
            assert resp.ok, resp.text()
        page.goto(url)
        expect(page.locator(".task-item").first).to_be_visible()
        still(page)
        page.mouse.move(0, 0)
        return page
    return show


def row(page, title):
    return page.locator(".task-item").filter(has=page.locator(".task-title", has_text=title))


def places(page, title):
    """Where all that shows in a row stands, to the pixel."""
    return row(page, title).evaluate("""row => [row, ...row.querySelectorAll('.task-content, .task-tag, .task-assignee, .task-signs > *, .task-meta-right > *, .task-menu-btn')]
        .filter(e => e.checkVisibility({ checkVisibilityCSS: true }))
        .map(e => { const b = e.getBoundingClientRect(); return [e.className.replace(/ ?task-(selected|expanded|details)/g, ''), ...[b.x, b.y, b.width, b.height].map(Math.round)]; })""")


def overlaps(page, title):
    """The parts of a row that lie on each other, or reach out of it."""
    return row(page, title).evaluate("""row => {
        const R = row.getBoundingClientRect(), out = [];
        const all = [...row.querySelectorAll('.task-content, .task-tag, .task-assignee, .task-signs > *, .task-meta-right > *, .task-actions')]
            .filter(e => e.checkVisibility()).map(e => [e.className, e.getBoundingClientRect()]);
        all.forEach(([a, p], i) => {
            if (p.left < R.left || p.right > R.right - 7 || p.top < R.top - 1 || p.bottom > R.bottom + 1) out.push(a);
            for (const [b, q] of all.slice(i + 1))
                if (p.left < q.right - 1 && q.left < p.right - 1 && p.top < q.bottom - 8 && q.top < p.bottom - 8)      // a line is 22px, its target or box higher
                    out.push([a, p, b, q].map(x => x.left === undefined ? x : [x.left, x.top, x.right, x.bottom].map(Math.round).join()).join(' '));
        });
        return out; }""")


def mid(box):
    return box["y"] + box["height"] / 2


@pytest.mark.parametrize("url", [URL, "/tasks?view=plan", "/page/main/tasks?view=open&group=none"])
def test_names_stand_in_a_column_left_of_the_dates(rows, wiki, url):
    wiki.write("main/tasks", "# Tasks\n\n[[tasks: list=home]]\n")
    page = rows(url=url, width=1440 if "page" in url else 1100)
    lefts = set()
    for title in ("Family form", "Shelf", "Book the holiday", OFFERS):
        name, line = box_of(row(page, title).locator(".task-assignee")), box_of(row(page, title).locator(".task-content"))
        lefts.add(round(name["x"]))
        assert abs(mid(name) - mid(line)) < 3, title
        due = row(page, title).locator(".task-due:not(.task-date-empty)")
        assert not due.count() or name["x"] + name["width"] < box_of(due)["x"], title
        assert overlaps(page, title) == [], title
    assert len(lefts) == 1, lefts
    # Right of the middle, clear of title and tags.
    whole = box_of(row(page, "Shelf"))
    assert lefts.pop() > whole["x"] + whole["width"] / 2
    name = row(page, "Shelf").locator(".task-assignee")
    expect(name).to_have_text("@ben")      # a screen reader's; the sign itself doesn't show
    expect(name).to_have_attribute("title", "Assigned to ben")
    assert box_of(name.locator(".task-at"))["width"] <= 1


KINDS = {      # one row for each thing that widens a row's right end, and plain ones
    "Water the seedlings": {"assignee": "anna", "due_date": day(400), "recurrence": {"type": "weekly"}},
    "Paint the fence": {"assignee": "ben", "start_date": day(400), "due_date": day(800), "recurrence": {"type": "weekly"}},      # the widest on any day: both say their year
    "Clean the gutters": {"assignee": "ben", "start_date": day(-40), "due_date": day(0), "tags": ["house"]},
    "Call the school": {"assignee": "anna", "due_date": day(-2)},
    "Sort the photos": {"assignee": "ben"},
    "Fix the lamp": {"assignee": "anna", "start_date": day(0)},
}


def name_lefts(page):
    """Where each row's name starts, by the row's title, measured as they show."""
    still(page)
    return page.evaluate("""() => Object.fromEntries([...document.querySelectorAll('.task-item')]
        .filter(r => r.checkVisibility() && r.querySelector('.task-assignee'))
        .map(r => [r.querySelector('.task-title').textContent.trim(), Math.round(r.querySelector('.task-assignee').getBoundingClientRect().x)]))""")


@pytest.mark.parametrize("width", [1100, 1440, 1900])
def test_names_line_up_whatever_the_dates_and_marks(rows, width):
    """In every group, beside a repeat, two dates and comments."""
    page = rows(KINDS, width=width, url="/tasks?view=plan")
    photos = row(page, "Sort the photos").get_attribute("data-id")
    assert page.request.post(f"/api/tasks/{photos}/comments", data={"text": "Noted."}).ok
    page.reload()
    lefts = name_lefts(page)
    assert {*lefts} == {*KINDS}
    assert len(set(lefts.values())) == 1, lefts
    for title in lefts:
        assert overlaps(page, title) == [], title
        right = row(page, title).evaluate("""r => r.getBoundingClientRect().right - Math.max(...[...r.querySelectorAll('.task-meta-right > *')].filter(e => e.checkVisibility()).map(e => e.getBoundingClientRect().right))""")
        assert right < 10, (title, right)      # dates end at the row's end


def test_names_line_up_again_after_a_change_a_filter_and_being_hidden(rows):
    page = rows(KINDS, width=1440, url="/tasks?view=open&group=none")
    wide = name_lefts(page)
    app = page.locator(".tasks-app").first
    search = "(e, q) => { e.value = q; e.dispatchEvent(new Event('input', { bubbles: true })); }"
    box = page.locator("input[id^=task-filter-search]").first
    box.evaluate(search, "photos")
    expect(page.locator(".task-item")).to_have_count(1)
    alone = name_lefts(page)
    assert alone["Sort the photos"] > wide["Sort the photos"]      # its own dates' room only
    # Drawn while it doesn't show, as in a closed tab.
    app.evaluate("e => e.style.display = 'none'")
    box.evaluate(search, "")
    expect(page.locator(".task-item")).to_have_count(len(KINDS))
    still(page)
    app.evaluate("e => e.style.display = ''")
    assert name_lefts(page) == wide
    # The widest row loses a date: all names move right, still in one column.
    row(page, "Paint the fence").locator(".task-start-info").click()
    page.locator(".tasks-datepicker .dp-clear-btn").click()
    expect(row(page, "Paint the fence").locator(".task-start-info")).to_have_class(re.compile("task-date-empty"))
    page.mouse.move(0, 0)
    lefts = name_lefts(page)
    assert len(set(lefts.values())) == 1 and lefts["Sort the photos"] > wide["Sort the photos"], (lefts, wide)


def test_tags_leave_a_title_the_widest_dates_leave_too_little(rows):
    """A row without dates of its own, whose name stands left all the same."""
    titles = ["Mow " + "the lawn " * n for n in range(1, 12)]
    page = rows({**{t.strip(): {"assignee": "ben", "tags": ["garden"]} for t in titles}, "Water": KINDS["Paint the fence"]}, width=1440)
    assert len(set(name_lefts(page).values())) == 1
    below = page.evaluate("""() => [...document.querySelectorAll('.task-item:has(.task-tags)')].map(r => {
        const t = r.querySelector('.task-content');
        return [t.scrollWidth > t.clientWidth, r.matches('.task-tags-below')]; })""")
    assert not [b for b in below if b == [True, False]], below      # a title cut off has no tags beside it
    assert {b for _, b in below} == {True, False}


def test_an_extreme_rows_dates_wrap_and_leave_the_titles_their_room(rows, new_page):
    """News in words, a repeat and two dates with their years, in a list just wide enough for a column."""
    page = rows({LONG: {"assignee": "ben", "tags": ["house"]}, "Water": {"assignee": "anna", "tags": ["garden"], "start_date": day(400), "due_date": day(800), "recurrence": {"type": "weekly"}}}, width=1440)
    assert box_of(row(page, "Water"))["height"] < 45
    anna = new_page()
    anna.request.post("/login", form={"username": "anna", "password": "pw"})
    water = row(page, "Water").get_attribute("data-id")
    assert anna.request.post(f"/api/tasks/{water}/comments", data={"text": "Noted."}).ok
    page.reload()
    expect(row(page, "Water").locator(".task-new")).to_be_visible()
    assert len(set(name_lefts(page).values())) == 1
    assert box_of(row(page, "Water").locator(".task-meta-right"))["height"] > 45
    for title in ("Clear the cellar", "Water"):
        assert overlaps(page, title) == [], title
        assert box_of(row(page, title).locator(".task-content"))["width"] >= (40 if title == "Water" else 96)


def test_a_long_name_is_cut_off_and_whole_in_its_tooltip(rows):
    long = "maximiliane-von-hohenstein"
    page = rows({"Long": {"assignee": long, "due_date": day(2)}, "Short": {"assignee": "ben"}})
    name = row(page, "Long").locator(".task-assignee")
    assert name.evaluate("e => e.scrollWidth > e.clientWidth && getComputedStyle(e).textOverflow") == "ellipsis"
    expect(name).to_have_attribute("title", f"Assigned to {long}")
    assert abs(box_of(name)["x"] - box_of(row(page, "Short").locator(".task-assignee"))["x"]) < 1
    assert overlaps(page, "Long") == []


def test_tags_stand_beside_the_title_or_all_of_them_under_it(rows):
    page = rows()
    few, many = row(page, "Book the holiday"), row(page, OFFERS)
    title, tags = box_of(few.locator(".task-title")), [box_of(t) for t in few.locator(".task-tag").all()]
    assert {round(t["y"]) for t in tags} == {round(tags[0]["y"])} and tags[0]["x"] - title["x"] - title["width"] < 30
    assert box_of(few.locator(".task-has-notes"))["x"] > tags[-1]["x"]
    assert abs(box_of(few)["height"] - 39) < .6

    title, tags = box_of(many.locator(".task-title")), [box_of(t) for t in many.locator(".task-tag").all()]
    assert len(tags) == len(MANY) + 1                                          # the list's name too
    assert abs(tags[0]["x"] - title["x"]) < 1 and all(t["y"] >= title["y"] + title["height"] - 1 for t in tags)
    assert len({round(t["y"]) for t in tags}) == 1                              # the row's whole width: one line
    signs, title = box_of(many.locator(".task-has-notes")), box_of(many.locator(".task-content"))
    assert abs(mid(signs) - mid(title)) < 3 and 0 < signs["x"] - title["x"] - title["width"] < 30
    assert box_of(many)["height"] < 66


def test_tags_find_their_place_again_as_the_list_gets_wider_or_narrower(rows):
    page = rows({OFFERS: {"tags": ["kitchen", "loft"], "description": "Some"}}, width=1440)
    tag, title = (row(page, OFFERS).locator(s).first for s in (".task-tag", ".task-title"))
    for width, beside in ((1440, False), (1900, True), (1440, False)):
        page.set_viewport_size({"width": width, "height": 900})
        still(page)
        assert (abs(mid(box_of(tag)) - mid(box_of(title))) < 3) == beside, width
        assert overlaps(page, OFFERS) == [], width


def test_a_row_no_one_has_keeps_no_room_for_a_name(rows):
    """A title takes all up to the dates."""
    page = rows({LONG: {"due_date": day(2)}, LONG + "too": {"due_date": day(2), "assignee": "ben"}, "Bare": {}})
    free, held = (page.locator(".task-item").filter(has=page.locator(".task-assignee")), page.locator(".task-item").filter(has_not=page.locator(".task-assignee"), has_text="cellar"))
    assert box_of(held.locator(".task-content"))["width"] > box_of(free.locator(".task-content"))["width"] + 80


@pytest.mark.parametrize("width", [1440, 1100, 768, 700])
def test_wide_dates_lie_on_nothing(rows, width):
    full = {"assignee": "anna", "due_date": day(400), "start_date": day(-400), "recurrence": {"type": "weekly"}, "description": "- [ ] a"}
    page = rows({"Water": {**full, "tags": ["garden"]}, OFFERS: {**full, "tags": MANY}, LONG: full, "Shelf": {"assignee": "ben"}}, width=width)
    for title in ("Water", OFFERS, "Clear the cellar"):
        assert not overlaps(page, title), overlaps(page, title)
        row(page, title).hover()
        assert overlaps(page, title) == [], title
        dots, whole = box_of(row(page, title).locator(".task-menu-btn")), box_of(row(page, title))
        assert dots["x"] + dots["width"] <= whole["x"] + whole["width"] - 7


def test_hovering_and_opening_a_row_move_nothing_on_its_line(rows):
    page = rows({**ROWS, "Paint": {"tags": [*MANY, "spring", "neighbours"], "assignee": "ben", "description": "Some"}, "Bins": {"assignee": "ben", "tags": ["house"], "due_date": day(3), "recurrence": {"type": "weekly"}}, LONG: {"tags": ["house"], "assignee": "anna"}})
    for title in (*ROWS, "Bins", "Clear the cellar"):
        page.mouse.move(0, 0)
        before = places(page, title)
        row(page, title).hover()
        shown = places(page, title)
        assert [p for p in before if p not in shown] == [], title
    # Opened, it shows more under its line; the line stays.
    for title in (OFFERS, "Paint", "Book the holiday", "Clear the cellar"):
        item = row(page, title)
        line = {s: box_of(item.locator(s).first) for s in (".task-assignee", ".task-menu-btn", ".task-meta-right", ".task-content")}
        tags = [box_of(t) for t in item.locator(".task-tag").all()]
        item.evaluate("e => e.classList.add('task-expanded', 'task-details')")
        for s, was in line.items():
            now = box_of(item.locator(s).first)
            assert abs(now["x"] - was["x"]) < 1 and abs(now["y"] - was["y"]) < 3, (title, s)
        if title in ("Paint", "Book the holiday"):      # the others' titles wrap, their tags are under that
            assert [box_of(t) for t in item.locator(".task-tag").all()] == tags, title
        item.evaluate("e => e.classList.remove('task-expanded', 'task-details')")


def test_an_open_rows_tags_keep_their_place_when_the_list_is_drawn_again(rows):
    page = rows({LONG: {"tags": ["house"]}, "Bare": {}})
    item = row(page, "Clear the cellar")
    assert box_of(item.locator(".task-tag").first)["y"] > box_of(item.locator(".task-title"))["y"] + 15
    item.locator(".task-content").click()
    expect(item).to_have_class(re.compile("task-expanded"))
    page.set_viewport_size({"width": 1060, "height": 900})
    still(page)
    title, tag = box_of(item.locator(".task-content")), box_of(item.locator(".task-tag").first)
    assert tag["y"] >= title["y"] + title["height"] - 9 and title["width"] > 500


@pytest.mark.parametrize("ctx", [{"width": 1280, "url": "/tasks?view=open&group=none"}, TOUCH_PHONE], ids=["narrow list", "phone"])
def test_a_narrow_list_and_a_phone_have_the_name_after_the_tags(rows, ctx):
    page = rows({"Holiday": {"assignee": "anna", "tags": ["travel"], "due_date": day(1), "description": "Some"}}, **ctx)
    assert page.locator(".tasks-list").evaluate("e => e.clientWidth") < 640
    item = row(page, "Holiday")
    order = [box_of(item.locator(s).last) for s in (".task-tag", ".task-assignee", ".task-has-notes", ".task-due")]
    assert all(a["x"] + a["width"] <= b["x"] + 1 for a, b in zip(order, order[1:])), order
    assert order[1]["x"] - order[0]["x"] - order[0]["width"] < 12
    assert max(map(mid, order)) - min(map(mid, order)) < 4
    assert box_of(item.locator(".task-at"))["width"] > 5      # "@anna", as ever


def test_a_touch_screens_rows_are_as_high_as_ever(rows):
    page = rows(viewport={"width": 768, "height": 1000}, has_touch=True, is_mobile=True)
    heights = {t: round(box_of(row(page, t))["height"]) for t in ("Bare", "Shelf", "Family form")}
    assert set(heights.values()) == {45}, heights
    for title in ROWS:
        assert overlaps(page, title) == [], title
