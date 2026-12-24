"""A box ticked in a view whose text was changed elsewhere since: the item the
view shows is ticked, or none (A page changed since the view loaded in
docs/spec/editor.md), on a page and in a task's notes."""

import re

import pytest
from playwright.sync_api import expect

TWINS = "# Mon\n\n- [ ] milk\n\n# Tue\n\n- [ ] milk\n- [ ] tea"
MOVED = "# Mon\n\n# Tue\n\n- [ ] milk\n- [ ] tea\n\n# Wed\n\n- [ ] milk"
NOTES_CHANGED = "The task's notes changed, so nothing was ticked. Look at them again, then tick."


def shown_notes(page, text, url="/tasks", **fields):
    """A task with these notes, its card open on url; its id and its boxes."""
    tid = page.request.post("/api/tasks", data={"title": "Errands", "description": text, **fields}).json()["id"]
    page.goto(url)
    page.locator(".task-item .task-subtasks").click()
    return tid, page.locator(".task-desc .task-list-item-checkbox")


def notes(page, tid):
    return next(t["description"] for t in page.request.get("/api/tasks").json() if t["id"] == tid)


def change(page, tid, text):
    assert page.request.put(f"/api/tasks/{tid}", data={"description": text}).ok


def undo(page, words):
    return page.locator(".task-undo-toast", has_text=words).get_by_role("button", name="Undo")


@pytest.mark.parametrize("where", ["tasks", "embed"])
def test_a_tick_in_notes_with_an_item_added_above_is_the_items(page, wiki, where):
    wiki.write("main/list", "# List\n\n- [ ] the page's\n\n[[tasks:]]\n")
    tid, boxes = shown_notes(page, "- [ ] milk\n- [ ] tea", "/tasks" if where == "tasks" else "/page/main/list")
    change(page, tid, "- [ ] new\n- [ ] milk\n- [ ] tea")
    boxes.nth(0).click()
    expect(undo(page, "Checked “milk”")).to_be_visible()
    expect(boxes).to_have_count(3)
    assert re.fullmatch(r"- \[ \] new\n- \[x\] milk <!--d:.*-->\n- \[ \] tea", notes(page, tid))
    undo(page, "Checked “milk”").click()
    expect(boxes.nth(1)).not_to_be_checked()
    assert notes(page, tid) == "- [ ] new\n- [ ] milk\n- [ ] tea"


@pytest.mark.parametrize("text, now, nth", [
    (TWINS, MOVED, 0),
    (TWINS, TWINS.replace("# Mon\n\n- [ ] milk", "# Mon"), 0),
    ("- [ ] milk\n- [ ] milk", "- [ ] new\n- [ ] milk\n- [ ] milk", 1),
    ("- [ ] milk\n- [ ] tea", "- [ ] tea", 0),
], ids=["twin moved", "twin gone", "above twins", "gone"])
def test_a_tick_in_notes_that_cant_be_told_ticks_nothing_and_shows_them_anew(page, wiki, text, now, nth):
    tid, boxes = shown_notes(page, text)
    change(page, tid, now)
    boxes.nth(nth).click()
    expect(page.locator(".raw-toast")).to_have_text([NOTES_CHANGED])
    expect(boxes).to_have_count(now.count("[ ]"))
    expect(page.locator(".task-desc input:checked")).to_have_count(0)
    expect(page.locator(".task-undo-toast")).to_have_count(0)
    assert notes(page, tid) == now
    # Drawn anew, a click ticks the box it is on.
    last = now.count("[ ]") - 1
    boxes.nth(last).click()
    expect(undo(page, "Checked")).to_be_visible()
    assert [m == "x" for m in re.findall(r"\[([ x])\]", notes(page, tid))] == [i == last for i in range(last + 1)]


def test_an_undo_in_notes_changed_since_isnt_offered_again(page, wiki):
    tid, boxes = shown_notes(page, "- [ ] milk\n- [ ] milk")
    boxes.nth(1).click()
    expect(undo(page, "Checked “milk”")).to_be_visible()
    now = "- [ ] new\n" + notes(page, tid)
    change(page, tid, now)
    undo(page, "Checked “milk”").click()
    expect(page.locator(".raw-toast")).to_have_text([NOTES_CHANGED])
    expect(boxes).to_have_count(3)
    expect(page.locator(".task-undo-toast")).to_have_count(0)
    assert notes(page, tid) == now


@pytest.mark.parametrize("fields", [{}, {"recurrence": {"type": "weekly", "interval": 1}, "due_date": "2030-01-07"}, {"keep": True}],
                         ids=["plain", "recurring", "keep"])
def test_twins_in_notes_ticked_quickly_and_undone(page, wiki, fields):
    tid, boxes = shown_notes(page, "- [ ] milk\n- [ ] milk\n- [ ] milk", **fields)
    page.evaluate("""() => { for (const i of [2, 0]) document.querySelectorAll('.task-desc .task-list-item-checkbox')[i].click(); }""")
    expect(undo(page, "Checked “milk”")).to_be_visible()
    expect(page.locator(".task-desc input:checked")).to_have_count(2)
    expect(boxes.nth(1)).not_to_be_checked()
    undo(page, "Checked “milk”").click()
    expect(boxes.nth(0)).not_to_be_checked()
    expect(boxes.nth(2)).to_be_checked()
    assert re.fullmatch(r"- \[ \] milk\n- \[ \] milk\n- \[x\] milk <!--d:.*-->", notes(page, tid))


@pytest.mark.parametrize("now, nth", [(MOVED, 0), (TWINS.replace("# Mon\n\n- [ ] milk", "# Mon"), 0),
                                      ("- [ ] new\n\n" + TWINS, 1), (TWINS.replace("- [ ] tea", "tea"), 2)],
                         ids=["twin moved", "twin gone", "above twins", "gone"])
def test_a_tick_on_a_page_that_cant_be_told_ticks_nothing(page, wiki, now, nth):
    wiki.write("main/shop", TWINS + "\n")
    page.goto("/page/main/shop")
    boxes = page.locator("article .task-list-item-checkbox")
    wiki.write("main/shop", now + "\n")
    boxes.nth(nth).click()
    expect(page.locator(".raw-toast")).to_contain_text("The page changed: reload to tick this")
    expect(boxes.nth(nth)).not_to_be_checked()
    assert wiki.read("main/shop") == now + "\n"


def test_twins_on_a_page_are_ticked_and_undone_each_by_itself(page, wiki):
    wiki.write("main/shop", TWINS + "\n")
    page.goto("/page/main/shop")
    boxes = page.locator("article .task-list-item-checkbox")
    for nth in (1, 0):
        with page.expect_response("**/api/toggle-checkbox/**") as got:
            boxes.nth(nth).click()
        assert got.value.ok
    page.locator(".raw-toast", has_text="Checked “milk”").get_by_role("button").last.click()
    expect(boxes.nth(0)).not_to_be_checked()
    expect(boxes.nth(1)).to_be_checked()
    expect(page.locator(".raw-toast", has_text="changed")).to_have_count(0)
    assert re.search(r"# Mon\n\n- \[ \] milk\n\n# Tue\n\n- \[x\] milk <!--d:", wiki.read("main/shop"))
