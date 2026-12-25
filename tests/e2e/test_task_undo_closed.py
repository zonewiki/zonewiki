"""The undo of a closing takes back that closing only: a task closed again
since stays closed, with its history, and the notice says so."""

import pytest
from playwright.sync_api import expect

from test_tasks import card, open_titles, ticked
from test_usability import wait_until

AGAIN = "The task “Saw” was closed again since: undoing would take that along."


def seed(page, *titles, **fields):
    """The tasks made; their ids by title."""
    return {t: page.request.post("/api/tasks", data={"title": t, **fields}).json()["id"] for t in titles}


def close_anew(page, tid):
    """Reopened and done somewhere else; the task as it is then."""
    for completed in (False, True):
        assert page.request.put(f"/api/tasks/{tid}", data={"completed": completed}).ok
    return closed(page)[tid]


def closed(page):
    return {t["id"]: t for t in page.request.get("/api/tasks/closed").json()}


@pytest.mark.parametrize("how", ["Won't do", "Skip"])
def test_the_undo_of_wont_do_and_skip_leaves_a_later_done(page, wiki, how):
    tid = seed(page, "Saw", due_date="2099-01-05", rec_type="daily")["Saw"]
    page.goto("/tasks?view=open&group=none")
    card(page, "Saw").locator(".task-title").click()
    if how == "Skip":
        card(page, "Saw").locator(".task-menu-btn").click()
        page.get_by_role("menuitem", name="Skip").click()
    else:
        page.keyboard.press("Delete")
    toast = page.locator(".task-undo-toast").filter(has=page.locator(".task-undo-btn"))
    expect(toast).to_be_visible()
    now, left = close_anew(page, tid), open_titles(page)
    toast.locator(".task-undo-btn").click()
    expect(page.get_by_text(AGAIN)).to_be_visible()
    expect(toast).to_have_count(0)   # not offered again
    assert closed(page)[tid] == now
    assert open_titles(page) == left == ["Saw"]   # its next one


def test_unticking_leaves_a_later_done_and_the_card_ticked(page, wiki):
    tid = seed(page, "Saw")["Saw"]
    page.goto("/tasks?view=open&group=none")
    box = card(page, "Saw").locator(".task-checkbox input")
    box.click()
    wait_until(page, lambda: tid in closed(page))
    now = close_anew(page, tid)
    box.click()
    expect(page.get_by_text(AGAIN)).to_be_visible()
    ticked(page, "Saw")
    assert closed(page)[tid] == now


@pytest.mark.parametrize("key", ["Space", "Delete"])
def test_the_undo_of_several_leaves_and_counts_those_closed_again(page, wiki, key):
    ids = seed(page, "Bolts", "Nuts", "Saw")
    if key == "Space":
        ids |= seed(page, "Milk", "Tea", keep=True)
    page.goto("/tasks?view=open&group=none")
    for title in ids:
        card(page, title).locator(".task-title").click(modifiers=["Control"])
    page.keyboard.press(key)
    undo = page.locator(".task-undo-toast .task-undo-btn")
    expect(undo).to_be_visible()
    now = close_anew(page, ids["Saw"])
    if key == "Space":
        assert page.request.put(f"/api/tasks/{ids['Milk']}", data={"completed": True}).ok
    undo.click()
    says = "2 of 5" if key == "Space" else "1 of 3"
    expect(page.get_by_text(f"Not undone, as closed again since: {says} tasks")).to_be_visible()
    assert closed(page) == {ids["Saw"]: now}
    events = {t["title"]: [e["event"] for e in t["history"]] for t in page.request.get("/api/tasks").json()}
    assert events.pop("Bolts")[-1] == events.pop("Nuts")[-1] == "reopened"
    assert events == ({"Milk": ["created", "done", "done"], "Tea": ["created"]} if key == "Space" else {})


def test_a_chips_undo_leaves_a_later_done(page, wiki):
    tid = seed(page, "Saw")["Saw"]
    wiki.write("main/notes", f"# Notes\n\nToday: [[task:{tid[:8]}]]\n")
    page.goto("/page/main/notes")
    page.locator(".task-ref-check").check()
    toast = page.locator(".task-undo-toast")
    expect(toast).to_contain_text("Done “Saw”")
    now = close_anew(page, tid)
    toast.locator(".task-undo-btn").click()
    expect(toast).to_contain_text(AGAIN)
    expect(toast.locator(".task-undo-btn")).to_have_count(0)
    expect(page.locator(".task-ref-done .task-ref-check")).to_be_checked()
    assert closed(page)[tid] == now


def several_ticked(page, ids):
    for title in ids:
        card(page, title).locator(".task-title").click(modifiers=["Control"])
    page.keyboard.press("Space")


def test_unticking_one_of_several_before_the_list_is_read_anew(page, wiki):
    """Its closing is known by then, so it is no other one."""
    ids = seed(page, "Bolts", "Nuts")
    page.goto("/tasks?view=open&group=none")
    held, asked = [], []
    page.route("**/api/tasks", lambda r: held.append(r) if r.request.method == "GET" and not asked else r.continue_())
    several_ticked(page, ids)
    wait_until(page, lambda: held, settled=False)
    card(page, "Bolts").locator(".task-title").click()
    page.keyboard.press("Space")
    page.wait_for_timeout(300)
    asked.append(True)
    for route in held:
        route.continue_()
    wait_until(page, lambda: list(closed(page)) == [ids["Nuts"]])


def test_the_undo_of_several_opens_one_the_list_still_had_as_closed(page, wiki):
    ids = seed(page, "Bolts", "Nuts")
    page.goto("/tasks?view=open&group=none")
    card(page, "Bolts").locator(".task-checkbox input").click()
    wait_until(page, lambda: ids["Bolts"] in closed(page))
    assert page.request.put(f"/api/tasks/{ids['Bolts']}", data={"completed": False}).ok
    several_ticked(page, ids)
    undo = page.locator(".task-undo-toast .task-undo-btn")
    wait_until(page, lambda: len(closed(page)) == 2)
    undo.click()
    wait_until(page, lambda: not closed(page))
