"""A click on a card's tag adds it to the list's filter (A click on a tag in
docs/spec/tasks.md)."""

import re

import pytest
from playwright.sync_api import expect

from conftest import TOUCH_PHONE, box_of, filter_field, make_list, rank, still
from tests import settings

OPEN = "/tasks?view=open&group=none"
SELECTED = re.compile(r"\btask-selected\b")


def tag_tasks(page, tasks, **fields):
    """The tasks { title: tags }, in this order."""
    ids = []
    for title, tags in tasks.items():
        made = page.request.post("/api/tasks", data={"title": title, "tags": tags, **fields})
        assert made.ok, made.text()
        ids.append(made.json()["id"])
    rank(page, ids)


def tag_seed(page):
    tag_tasks(page, {"Fix bug": ["work"], "Buy milk": ["home"], "Fix fence": ["home", "work"]})


def tag_row(root, title):
    return root.locator(f'.task-item:has(.task-title:text-is("{title}"))')


def tag_in(root, title, tag):
    return tag_row(root, title).locator(".task-tag").get_by_text(f"#{tag}", exact=True)


def shows_filter(root, words, titles):
    """The filter's text, its field closed, and the titles it leaves."""
    expect(root.locator(".tasks-filter-text")).to_have_text(words)
    expect(root.locator(".tasks-filter-line")).to_be_visible()
    expect(root.locator(".tasks-filter")).to_be_hidden()
    expect(root.locator(".task-item .task-title")).to_have_text(titles)


def nothing_chosen(page):
    expect(page.locator(".task-selected, .task-expanded")).to_have_count(0)
    expect(page.locator("#task-edit-modal")).to_be_hidden()


def test_a_click_on_a_tag_filters_by_it(page, wiki):
    """It joins what is there, chooses no task, leaves the focus where it
    is, and is a chip like a typed one."""
    tag_seed(page)
    page.goto(OPEN)
    tag_in(page, "Fix fence", "home").click()
    shows_filter(page, "#home", ["Buy milk", "Fix fence"])
    nothing_chosen(page)
    assert page.evaluate("document.activeElement === document.body")
    tag_in(page, "Fix fence", "work").click()
    shows_filter(page, "#home #work", ["Fix fence"])
    tag_in(page, "Fix fence", "home").click()                # required already
    shows_filter(page, "#home #work", ["Fix fence"])
    nothing_chosen(page)
    filter_field(page)
    expect(page.locator(".tasks-filter .tag-chip-label")).to_have_text(["#home", "#work"])
    page.locator(".tasks-filter .tag-chip-x").first.click()
    page.keyboard.press("Escape")
    shows_filter(page, "#work", ["Fix bug", "Fix fence"])
    page.locator(".tasks-filter-clear").click()
    expect(page.locator(".task-item")).to_have_count(3)


def test_a_click_on_a_tag_keeps_the_words_typed(page, wiki):
    """With the field open too: it closes, as at any click beside it."""
    tag_seed(page)
    page.goto(OPEN)
    filter_field(page).fill("fix -#later")
    expect(page.locator(".task-item")).to_have_count(2)
    tag_in(page, "Fix fence", "home").click()
    shows_filter(page, "#home fix -#later", ["Fix fence"])
    nothing_chosen(page)


def test_a_double_click_on_a_tag_is_the_one_click(page, wiki):
    """The filter's line moves the cards down, another one under the pointer."""
    tag_seed(page)
    page.goto(OPEN)
    tag_in(page, "Fix fence", "work").dblclick()
    shows_filter(page, "#work", ["Fix bug", "Fix fence"])
    nothing_chosen(page)
    tag_in(page, "Fix fence", "work").dblclick()
    nothing_chosen(page)


def test_a_click_without_a_pointer_on_a_tag_filters(page, wiki):
    """Assistive technology clicks by script: it has no place to be far from
    the last press of the mouse."""
    tag_seed(page)
    page.goto(OPEN)
    tag_row(page, "Fix bug").locator(".task-title").click()
    tag_in(page, "Fix fence", "home").evaluate("e => e.click()")
    expect(page.locator(".tasks-filter-text")).to_have_text("#home")
    expect(page.locator(".task-item .task-title")).to_have_text(["Buy milk", "Fix fence"])


def test_shift_and_ctrl_on_a_tag_select_the_card(page, wiki):
    tag_seed(page)
    page.goto(OPEN)
    tag_in(page, "Buy milk", "home").click(modifiers=["Control"])
    tag_in(page, "Fix fence", "home").click(modifiers=["Shift"])
    expect(page.locator(".task-selected .task-title")).to_have_text(["Buy milk", "Fix fence"])
    expect(page.locator(".tasks-filter-line")).to_be_hidden()


def test_a_card_is_dragged_by_its_tag(page, wiki):
    tag_seed(page)
    page.goto(OPEN)
    tag_in(page, "Fix fence", "home").drag_to(tag_row(page, "Fix bug"), target_position={"x": 200, "y": 3})
    expect(page.locator(".task-item .task-title")).to_have_text(["Fix fence", "Fix bug", "Buy milk"])
    expect(page.locator(".tasks-filter-line")).to_be_hidden()


def test_a_tag_looks_clickable_only_under_the_pointer(page, wiki):
    """And it is no stop of the Tab key: # is the keyboard's way."""
    tag_seed(page)
    page.goto(OPEN)
    tag = tag_in(page, "Buy milk", "home")
    look = lambda: tag.evaluate("e => [getComputedStyle(e).textDecorationLine, getComputedStyle(e).cursor]")  # noqa: E731
    page.mouse.move(0, 0)
    before = box_of(tag)
    assert look()[0] == "none"
    tag.hover()
    assert look() == ["underline", "pointer"]
    assert box_of(tag) == before
    expect(tag).to_have_attribute("title", "Filter by #home")
    assert tag.evaluate("e => e.tabIndex") == -1


def test_only_the_list_of_the_tag_is_filtered(page, wiki):
    """Two lists on a page; the second's own tag= stays, and isn't said twice."""
    tag_seed(page)
    wiki.write("main/two", "# Two\n\n[[tasks:]]\n\n[[tasks: tag=work]]\n")
    page.goto("/page/main/two?view=open&group=none")
    first, second = page.locator(".tasks-app").nth(0), page.locator(".tasks-app").nth(1)
    expect(second.locator(".task-item")).to_have_count(2)
    tag_in(second, "Fix fence", "work").click()
    shows_filter(second, "#work", ["Fix bug", "Fix fence"])
    expect(second.locator(".tasks-filter-clear")).to_be_hidden()   # the page's alone
    tag_in(second, "Fix fence", "home").click()
    shows_filter(second, "#work #home", ["Fix fence"])
    expect(first.locator(".task-item")).to_have_count(3)
    expect(first.locator(".tasks-filter-line")).to_be_hidden()


@pytest.mark.parametrize("url", ["/tasks?view=open&group=day", "/tasks?view=closed", "/tasks?tag=home&view=open&group=none"],
                         ids=["plan", "closed", "tag"])
def test_every_view_filters_by_a_tag(page, wiki, url):
    tag_seed(page)
    if "closed" in url:
        for t in page.request.get("/api/tasks").json():
            assert page.request.put(f"/api/tasks/{t['id']}", data={"completed": True}).ok
    page.goto(url)
    tag_in(page, "Fix fence", "work").click()
    left = ["Fix fence"] if "tag=" in url else ["Fix bug", "Fix fence"]
    expect(page.locator(".tasks-filter-text")).to_have_text("#home #work" if "tag=" in url else "#work")
    expect(page.locator(".task-item")).to_have_count(len(left))
    for title in left:
        expect(tag_row(page, title)).to_be_visible()


@pytest.mark.parametrize("view", ["open", "closed"])
def test_tags_with_the_filters_own_signs(page, wiki, view):
    """In Closed the server reads the words, by the same rule."""
    odd = {"a|b": "#a\\|b", "x-#y": "#x-#y", '<i>"&\'': '#<i>"&\'', "c\\d": "#c\\d", "list:shop": "#list:shop", "!high,z": "#!high,z"}
    tag_tasks(page, {f"Task {i}": [tag] for i, tag in enumerate(odd)})
    tag_tasks(page, {"Plain": ["a", "b", "i"]})
    if view == "closed":
        for t in page.request.get("/api/tasks").json():
            assert page.request.put(f"/api/tasks/{t['id']}", data={"completed": True}).ok
    for i, (tag, word) in enumerate(odd.items()):
        page.goto(f"/tasks?view={view}&group=none")
        cell = tag_in(page, f"Task {i}", tag)
        expect(cell).to_have_attribute("title", f"Filter by #{tag}")
        cell.click()
        shows_filter(page, word, [f"Task {i}"])


def test_who_only_reads_filters_by_a_tag(page, wiki, monkeypatch):
    monkeypatch.setattr(settings, "USERS", {**settings.USERS, "vera": ("pw", "")})
    monkeypatch.setattr(settings, "USER_SETTINGS", {"vera": {"role": "viewer"}})
    make_list(page, "shop")
    tag_tasks(page, {"Milk": ["cold"], "Bread": ["dry"]}, list="shop")
    page.request.post("/logout")
    page.request.post("/login", form={"username": "vera", "password": "pw"})
    page.goto("/tasks?list=shop&view=open&group=none")
    expect(tag_row(page, "Milk")).to_have_class(re.compile(r"\btask-reads\b"))
    tag_in(page, "Milk", "cold").click()
    shows_filter(page, "#cold", ["Milk"])
    nothing_chosen(page)


@pytest.mark.parametrize("cards", [8, 7])
def test_updates_filters_by_a_tag_where_it_has_a_filter(page, wiki, monkeypatch, cards):
    """Fewer than eight cards have no filter there: their tags stay plain."""
    monkeypatch.setattr(settings, "USERS", {name: ("pw", "") for name in ("alice", "bob")})
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"role": "admin"}})
    page.request.post("/login", form={"username": "bob", "password": "pw"})
    make_list(page, "team")
    tag_tasks(page, {f"Task {i}": ["odd" if i % 2 else "even"] for i in range(cards)}, list="team", assignee="alice")
    page.request.post("/logout")
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    page.goto("/updates")
    expect(page.locator(".task-item")).to_have_count(cards)
    tag = tag_in(page, "Task 1", "odd")
    if cards == 8:
        tag.click()
        expect(page.locator(".tasks-filter-text")).to_have_text("#odd")
        expect(page.locator(".task-item")).to_have_count(4)
        nothing_chosen(page)
    else:
        assert tag.get_attribute("title") is None
        tag.hover()
        assert tag.evaluate("e => getComputedStyle(e).textDecorationLine") == "none"
        tag.click()
        expect(tag_row(page, "Task 1")).to_have_class(SELECTED)
        expect(page.locator(".task-item")).to_have_count(cards)


def test_a_tap_on_a_tag_selects_first_then_filters(new_page, wiki):
    """As on the card's list: only the selected card's tag is the tag's."""
    phone = new_page(**TOUCH_PHONE)
    tag_seed(phone)
    phone.goto(OPEN)
    fence = tag_row(phone, "Fix fence")
    tag_in(phone, "Fix fence", "home").tap()
    expect(fence).to_have_class(SELECTED)
    expect(phone.locator(".tasks-filter-line")).to_be_hidden()
    still(phone)
    tag_in(phone, "Fix fence", "home").tap()
    shows_filter(phone, "#home", ["Buy milk", "Fix fence"])
    expect(fence).to_have_class(SELECTED)
    expect(phone.locator("#task-edit-modal")).to_be_hidden()
    tag_in(phone, "Buy milk", "home").tap()                    # another card's: selects that one
    expect(tag_row(phone, "Buy milk")).to_have_class(SELECTED)
    expect(phone.locator("#task-edit-modal")).to_be_hidden()


@pytest.mark.parametrize("typed, chip", [("#a\\|b", "#a\\|bc"), ("-#a\\|b", "-#a\\|bc"), ("#home|a\\|b", "#home|a\\|bc"), ("#a\\|bc|ho", "#a\\|bc|home")])
def test_a_tag_with_a_pipe_is_completed_whole(page, wiki, typed, chip):
    tag_tasks(page, {"Piped": ["a|bc"], "Buy milk": ["home"], "Other": ["bcd"]})
    page.goto(OPEN)
    filter_field(page).press_sequentially(typed)
    expect(page.locator(".tag-ac-item")).to_have_text(["#home" if chip.endswith("home") else "#a|bc"])   # not #bcd
    page.keyboard.press("Tab")
    expect(page.locator(".tasks-filter .tag-chip-label")).to_have_text([chip])


def test_a_press_moved_along_a_tag_is_no_click(page, wiki, monkeypatch):
    """As when selecting text, on a card that isn't dragged: one the user
    only reads. A hand that shakes a little still clicks."""
    monkeypatch.setattr(settings, "USERS", {**settings.USERS, "vera": ("pw", "")})
    monkeypatch.setattr(settings, "USER_SETTINGS", {"vera": {"role": "viewer"}})
    make_list(page, "shop")
    tag_tasks(page, {"Milk": ["refrigerated"], "Bread": ["dry"]}, list="shop")
    page.request.post("/logout")
    page.request.post("/login", form={"username": "vera", "password": "pw"})
    page.goto("/tasks?list=shop&view=open&group=none")
    box = box_of(tag_in(page, "Milk", "refrigerated"))
    x, y = box["x"] + 8, box["y"] + box["height"] / 2

    def press(by):
        page.mouse.move(x, y)
        page.mouse.down()
        page.mouse.move(x + by, y, steps=4)
        page.mouse.up()

    press(30)
    still(page)
    expect(page.locator(".tasks-filter-line")).to_be_hidden()
    nothing_chosen(page)
    press(2)
    shows_filter(page, "#refrigerated", ["Milk"])
