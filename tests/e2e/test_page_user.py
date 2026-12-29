"""alice's session ends, her tabs stay open, bob signs in in the same browser
(Whom a page was opened for in docs/spec/security.md): what she then does
there is refused and says why, what she typed stays, and nothing is bob's."""

from datetime import date

import pytest
from conftest import box_of, make_list, settle, wait_until
from editor_driver import is_done, page_editor, task_comment
from playwright.sync_api import expect
from test_spaces import members_are, open_new

from tests.conftest import bare
from tests import layout, settings

WHY = "Not saved: you’re no longer signed in as alice in this browser."
NAMELESS = "Not saved: nothing can be saved from this page as it was opened. Copy anything you typed, then reload the page."


@pytest.fixture()
def alices(page, wiki, monkeypatch):
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1"), "bob": ("pw", "t2")})
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    return page


def test_a_tab_left_open_writes_nothing_as_who_signed_in_since(alices, wiki):
    page = alices
    wiki.write("main/shopping", "# Shopping\n\n- [ ] Milk\n")
    for title in ("Water the plants", "Call the plumber"):
        assert page.request.post("/api/tasks", data={"title": title}).status == 201
    list_tab = page.context.new_page()
    list_tab.goto("/page/main/shopping")
    page.goto("/tasks")
    page.locator(".task-item", has_text="Water the plants").locator(".task-title").click()
    page.get_by_role("button", name="Write a comment…").click()
    comment = task_comment(page)
    comment.type("Only on Mondays")

    page.request.post("/login", form={"username": "bob", "password": "pw"})
    assert page.request.post("/api/tasks", data={"title": "His own"}).status == 201
    before = page.request.get("/api/tasks").json()
    said = page.locator(".raw-toast", has_text=WHY)

    comment.press("Control+Enter")
    expect(said).to_be_visible()
    comment.expect_text("Only on Mondays")
    comment.locator.fill("")
    comment.press("Escape")
    expect(said).to_have_count(0, timeout=8000)

    page.locator("#task-add-btn").click()
    title = page.get_by_role("dialog").locator("#task-edit-title")
    title.fill("Feed the cat")
    title.press("Enter")
    expect(said).to_be_visible()
    expect(title).to_have_value("Feed the cat")
    page.get_by_role("dialog").get_by_role("button", name="Cancel").click()
    expect(said).to_have_count(0, timeout=8000)

    tick = page.locator(".task-item", has_text="Call the plumber").locator(".task-checkbox input")
    tick.click()
    expect(said).to_be_visible()
    expect(tick).not_to_be_checked()

    list_tab.bring_to_front()
    milk = list_tab.locator("article input[type=checkbox]")
    milk.click()
    expect(list_tab.locator(".raw-toast", has_text=WHY)).to_be_visible()
    expect(milk).not_to_be_checked()

    assert page.request.get("/api/tasks").json() == before
    assert wiki.read("main/shopping") == "# Shopping\n\n- [ ] Milk\n"


def refuse(page, path):
    """Every request for path is answered as the write of another user's page is."""
    page.route(path, lambda r: r.fulfill(status=403, content_type="text/plain; charset=utf-8", body=WHY + "\n"))


@pytest.mark.parametrize("opened", ["view", "edit"])
def test_a_visitors_tick_the_wiki_doesnt_take_isnt_shown_as_saved(alices, wiki, monkeypatch, opened):
    """Such a write is sent to /login, whose page is no "saved". By a key on a
    wiki visitors only read, by the mouse on a page opened as they still edited it."""
    page = alices
    page.request.post("/logout")
    wiki.write("main/shopping", "# Shopping\n\n- [ ] Milk\n")
    monkeypatch.setattr(settings, "ENV", {"ZONE_PUBLIC": opened})
    page.goto("/page/main/shopping")
    monkeypatch.setattr(settings, "ENV", {"ZONE_PUBLIC": "view"})
    box = page.locator("article .task-list-item-checkbox")
    if opened == "edit":
        box.click()
    else:
        box.focus()
        page.keyboard.press("Space")
    expect(page.locator(".raw-toast")).to_have_text(["Not saved: this needs signing in. Copy anything you typed, sign in in another tab, then reload the page."])
    expect(box).not_to_be_checked()
    assert wiki.read("main/shopping") == "# Shopping\n\n- [ ] Milk\n"

    # What it says holds: signed in, the page as it was opened writes nothing, reloaded it does.
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    box.focus()
    page.keyboard.press("Space")
    expect(page.locator(".raw-toast")).to_have_text([NAMELESS])
    expect(box).not_to_be_checked()
    page.reload()
    box.click()
    wait_until(page, lambda: "- [x] Milk" in wiki.read("main/shopping"))


def test_a_page_ticks_undo_is_offered_once_it_is_saved(page, wiki):
    wiki.write("main/shopping", "# Shopping\n\n- [ ] Milk\n- [ ] Tea\n")
    page.goto("/page/main/shopping")
    milk, tea = (page.locator("article .task-list-item-checkbox").nth(i) for i in (0, 1))
    toggle, toasts = "**/api/toggle-checkbox/**", page.locator(".raw-toast")
    held = []
    page.route(toggle, lambda r: held.append(r))

    def answered(status=None):
        """The one toggle on its way is answered: refused, or by the wiki."""
        wait_until(page, lambda: held, settled=False)
        route = held.pop()
        if status:
            route.fulfill(status=status, body="busy", content_type="text/plain")
        else:
            route.continue_()

    # Refused: the box changed at once, goes back, and there never was an Undo.
    milk.click()
    expect(milk).to_be_checked()
    wait_until(page, lambda: held, settled=False)
    expect(toasts).to_have_count(0)
    answered(503)
    expect(toasts).to_have_text(["Could not save the checkbox"])
    expect(milk).not_to_be_checked()

    # Two boxes in a row, the first refused: the second is saved, and alone undone.
    milk.click()
    tea.click()
    answered(403)
    expect(milk).not_to_be_checked()
    expect(tea).to_be_checked()
    answered()
    undo = undo_toast(page, "Checked “Tea”")
    expect(undo).to_be_visible()
    assert "- [ ] Milk" in wiki.read("main/shopping") and "- [x] Tea" in wiki.read("main/shopping")

    # One box twice: "Checked" is no longer true as it is answered, so only the last is undone.
    milk.click()
    milk.click()
    answered()
    wait_until(page, lambda: held, settled=False)   # the second is sent once the first is answered
    expect(undo_toast(page, "Checked “Milk”")).to_have_count(0)
    expect(milk).not_to_be_checked()
    answered()
    undo_toast(page, "Unchecked “Milk”").get_by_role("button").click()
    expect(milk).to_be_checked()
    answered()
    wait_until(page, lambda: "- [x] Milk" in wiki.read("main/shopping"))
    expect(milk).to_be_checked()


def test_a_page_ticks_refused_undo_goes_back_and_can_be_tried_again(page, wiki):
    wiki.write("main/shopping", "# Shopping\n\n- [ ] Milk\n")
    page.goto("/page/main/shopping")
    box, toggle = page.locator("article .task-list-item-checkbox"), "**/api/toggle-checkbox/**"
    box.click()
    undo_toast(page, "Checked “Milk”").wait_for()
    refuse(page, toggle)
    undo_toast(page, "Checked “Milk”").get_by_role("button").click()
    again = undo_toast(page, WHY)
    expect(again).to_be_visible()
    expect(box).to_be_checked()
    assert "- [x] Milk" in wiki.read("main/shopping")
    page.unroute(toggle)
    with page.expect_response(toggle):
        again.get_by_role("button").click()
    expect(box).not_to_be_checked()
    wait_until(page, lambda: "- [ ] Milk" in wiki.read("main/shopping"))

    # Done, but its answer lost: again all the same, and it ends undone.
    box.click()
    undo_toast(page, "Checked “Milk”").wait_for()
    page.route(toggle, answer_lost)
    undo_toast(page, "Checked “Milk”").get_by_role("button").click()
    again = undo_toast(page, "Could not save the checkbox")
    expect(again).to_be_visible()
    expect(box).to_be_checked()
    assert "- [ ] Milk" in wiki.read("main/shopping")
    page.unroute(toggle)
    with page.expect_response(toggle):
        again.get_by_role("button").click()
    settle(page)
    expect(box).not_to_be_checked()
    assert "- [ ] Milk" in wiki.read("main/shopping")


def answer_lost(route):
    """The wiki does what is asked; its answer never comes."""
    route.fetch()
    route.abort()


def test_a_page_tick_whose_answer_was_lost_is_ticked_again(page, wiki):
    wiki.write("main/shopping", "# Shopping\n\n- [ ] Milk\n")
    page.goto("/page/main/shopping")
    box, toggle = page.locator("article .task-list-item-checkbox"), "**/api/toggle-checkbox/**"
    page.route(toggle, answer_lost)
    box.click()
    expect(page.locator(".raw-toast")).to_have_text(["Could not save the checkbox"])
    expect(box).not_to_be_checked()
    assert "- [x] Milk" in wiki.read("main/shopping")
    page.unroute(toggle)
    box.click()
    undo = undo_toast(page, "Checked “Milk”")
    expect(undo).to_be_visible()
    expect(box).to_be_checked()
    assert "- [x] Milk" in wiki.read("main/shopping")
    with page.expect_response(toggle):
        undo.get_by_role("button").click()
    expect(box).not_to_be_checked()
    assert "- [ ] Milk" in wiki.read("main/shopping")


@pytest.mark.parametrize("fails", [(1,), (2,), (1, 2), (1, 3), (2, 3)])
def test_a_page_box_clicked_thrice_ends_as_the_file_is(page, wiki, fails):
    """Clicked on, off and on before the first is answered, some refused."""
    wiki.write("main/shopping", "# Shopping\n\n- [ ] Milk\n")
    page.goto("/page/main/shopping")
    box, held = page.locator("article .task-list-item-checkbox"), []
    page.route("**/api/toggle-checkbox/**", lambda r: held.append(r))
    for _ in range(3):
        box.click()
    for nth in (1, 2, 3):
        wait_until(page, lambda: held, settled=False)
        route = held.pop()
        if nth in fails:
            route.fulfill(status=403, body="Refused.", content_type="text/plain")
        else:
            route.continue_()
    settle(page)
    saved = [on for nth, on in ((1, True), (2, False), (3, True)) if nth not in fails]
    on = saved[-1]
    expect(box).to_be_checked(checked=on)
    assert f"- [{'x' if on else ' '}] Milk" in wiki.read("main/shopping")


def test_a_refused_order_of_the_pins_goes_back_and_says_why(page, wiki):
    for name in ("a", "b"):
        make_list(page, name, pin=True)
    page.goto("/tasks")
    pins = page.locator(".lists-rail-pins .lists-rail-item")
    expect(pins).to_have_text(["a", "b"])
    refuse(page, "**/tasks/pin-order")
    pins.nth(1).drag_to(pins.nth(0), target_position={"x": 20, "y": 2})
    expect(page.locator(".raw-toast", has_text=WHY)).to_be_visible()
    expect(pins).to_have_text(["a", "b"])


def test_a_refused_preview_is_never_shown_as_the_page(page, wiki):
    wiki.write("main/garden", "# Garden\n\nBeds.\n")
    page.goto("/edit/main/garden")
    preview = page.locator("#editor-preview")
    expect(preview).to_contain_text("Beds.")
    refuse(page, "**/api/preview*")
    page.keyboard.press("Control+End")
    with page.expect_response("**/api/preview*"):
        page_editor(page).type("More")
    settle(page)
    expect(preview).to_contain_text("Beds.")
    expect(preview).not_to_contain_text("Not saved")


def undo_toast(page, words):
    return page.locator(".task-undo-toast", has_text=words).filter(has=page.get_by_role("button", name="Undo"))


def test_a_refused_tick_in_a_tasks_notes_offers_no_undo_but_its_undo_again(page, wiki):
    page.request.post("/api/tasks", data={"title": "Plan trip", "description": "- [ ] tickets"})
    page.goto("/tasks")
    page.locator(".task-item .task-subtasks").click()
    box = page.locator(".task-desc .task-list-item-checkbox")
    refuse(page, "**/toggle-check")
    box.click()
    expect(page.locator(".raw-toast")).to_have_text([WHY])
    expect(box).not_to_be_checked()
    expect(page.locator(".raw-toast")).to_have_count(0, timeout=8000)

    # One that went through, its Undo refused: said, and offered again.
    page.unroute("**/toggle-check")
    box.click()
    undo = undo_toast(page, "Checked “tickets”")
    expect(undo).to_be_visible()
    refuse(page, "**/toggle-check")
    undo.get_by_role("button").click()
    why = page.locator(".raw-toast", has_text=WHY)
    expect(why).to_be_visible()
    expect(undo).to_be_visible()
    above, below = box_of(why), box_of(undo)
    assert above["y"] + above["height"] <= below["y"], "the reason and its Undo lie on each other"
    expect(box).to_be_checked()
    page.unroute("**/toggle-check")
    undo.get_by_role("button").click()
    expect(box).not_to_be_checked()

    # Done, but its answer lost: again all the same, and it ends undone.
    box.click()
    expect(undo).to_be_visible()
    page.route("**/toggle-check", answer_lost)
    undo.get_by_role("button").click()
    expect(page.locator(".raw-toast", has_text="Could not save the checkbox")).to_be_visible()
    expect(undo).to_be_visible()
    page.unroute("**/toggle-check")
    with page.expect_response("**/toggle-check"):
        undo.get_by_role("button").click()
    settle(page)
    expect(box).not_to_be_checked()
    [task] = page.request.get("/api/tasks").json()
    assert task["description"] == "- [ ] tickets"


def test_a_tick_in_a_tasks_notes_whose_answer_was_lost_is_ticked_again(page, wiki):
    page.request.post("/api/tasks", data={"title": "Plan trip", "description": "- [ ] tickets"})
    page.goto("/tasks")
    page.locator(".task-item .task-subtasks").click()
    box = page.locator(".task-desc .task-list-item-checkbox")
    page.route("**/toggle-check", answer_lost)
    box.click()
    expect(page.locator(".raw-toast")).to_have_text(["Could not save the checkbox"])
    expect(box).not_to_be_checked()
    page.unroute("**/toggle-check")
    box.click()
    expect(undo_toast(page, "Checked “tickets”")).to_be_visible()
    expect(box).to_be_checked()
    [task] = page.request.get("/api/tasks").json()
    assert task["description"].startswith("- [x] tickets")


def test_a_closed_task_not_reopened_stays_ticked(page, wiki):
    task = page.request.post("/api/tasks", data={"title": "Plan trip"}).json()
    page.request.put(f"/api/tasks/{task['id']}", data={"completed": True})
    page.goto("/tasks?view=closed")
    box = page.locator(".task-item .task-checkbox input")
    expect(box).to_be_checked()
    refuse(page, "**/api/tasks/*")
    box.click()
    expect(page.locator(".raw-toast")).to_have_text([WHY])
    expect(box).to_be_checked()


def test_a_chips_refused_undo_can_be_tried_again(page, wiki):
    today = date.today().isoformat()
    task = page.request.post("/api/tasks", data={"title": "Milk", "keep": True, "start_date": today}).json()
    wiki.write("main/shopping", f"# Shopping\n\n- [[task:{task['id'][:8]}]]\n")
    page.goto("/page/main/shopping")
    page.locator(".task-ref-check").check()
    undo = page.locator(".task-undo-toast").get_by_role("button", name="Undo")
    expect(page.locator(".task-undo-toast")).to_contain_text("Done “Milk”")
    its = f"**/api/tasks/{bare(task['id'])}*"   # by its full name
    refuse(page, its)
    undo.click()
    expect(page.locator(".task-undo-toast")).to_contain_text(WHY)
    page.unroute(its)
    with page.expect_response(its) as answer:
        undo.click()
    assert answer.value.json()["start_date"] == today


def test_a_refused_undo_on_updates_can_be_tried_again(alices, wiki, new_page):
    page, bob = alices, new_page()
    make_list(page, "team")
    bob.request.post("/login", form={"username": "bob", "password": "pw"})
    assert bob.request.post("/api/save/main/minutes", form={"done": "1", "content": "# Minutes\n\nAsk @alice about it.\n"}).ok
    assert bob.request.post("/api/tasks", data={"title": "From bob", "list": "team", "assignee": "alice"}).ok
    page.goto("/updates")
    expect(page.locator(".task-item.task-update")).to_have_count(1)
    button, read = page.locator("#updates-read-btn"), page.locator(".updates-row.updates-read, .task-item.task-read")
    button.click()
    expect(button).to_have_text("Undo")
    expect(read).to_have_count(2)
    refuse(page, "**/updates/unread")
    refuse(page, "**/api/tasks/*")
    button.click()
    expect(page.locator(".raw-toast", has_text=WHY).first).to_be_visible()
    settle(page)
    expect(button).to_have_text("Undo")
    expect(button).to_be_visible()
    expect(read).to_have_count(2)
    page.unroute("**/updates/unread")
    page.unroute("**/api/tasks/*")
    button.click()
    expect(read).to_have_count(0)
    expect(button).to_have_text("Mark all read")


# ── Forms the browser posts itself (js/forms.js) ──

RELOAD = "Nothing you entered is lost: sign in as alice in another tab, then reload this page and confirm to send it again."


def signs_in(page, user):
    """user signs in in the page's browser, in no tab of it."""
    assert page.request.post("/login", form={"username": user, "password": "pw"}, max_redirects=0).status == 302


def put_form(page, html):
    """A form put into the page beside what Zonewiki renders, as its own are."""
    page.evaluate("html => { document.body.insertAdjacentHTML('beforeend', html); }", html)


def posted(page, press):
    """What pressing something posts to /probe: its body, as the browser sends it."""
    sent = []
    page.route("**/probe", lambda r: (sent.append(r.request.post_data), r.fulfill(status=204)))
    press()
    wait_until(page, lambda: sent, settled=False)
    page.unroute("**/probe")
    return sent[0]


def test_a_form_left_open_writes_nothing_as_who_signed_in_since(alices, wiki):
    page = alices
    wiki.write("main/plans", "# Plans\n")

    def opened(path):
        signs_in(page, "alice")
        page.goto(path)
        settle(page)

    def refused(press):
        signs_in(page, "bob")
        press()
        expect(page.locator("body")).to_have_text(f"{WHY} {RELOAD}")
        assert wiki.read("main/plans") == "# Plans\n"

    # A click.
    opened("/page/main/plans")
    page.get_by_role("button", name="More actions").click()
    page.get_by_role("menuitem", name="Delete").click()
    refused(lambda: page.locator("#page-delete-dialog button[type=submit]").click())

    # A script's form.submit(), which sends no submit event: Rename from the editor.
    opened("/edit/main/plans")
    page.evaluate("document.getElementById('page-rename-dialog').showModal()")
    rename = page.locator("#page-rename-dialog")
    rename.locator("input[type=text]").first.fill("ideas")
    refused(lambda: rename.locator("button[type=submit]").click())

    # A button with an address of its own.
    opened("/page/main/plans")
    put_form(page, '<form method="post" action="/nowhere"><button formaction="/delete/main/plans">Away</button></form>')
    refused(lambda: page.get_by_role("button", name="Away").click())


def reloaded_form_is_saved(page, wiki):
    """alice's new space refused under bob: once she is signed in again in
    another tab, a reload makes it, once and as hers (test_firefox.py too)."""
    signs_in(page, "alice")
    page.goto("/spaces")
    open_new(page)
    page.get_by_label("The space's name").fill("garden")
    page.get_by_label("Its title").fill("The garden")
    signs_in(page, "bob")
    page.get_by_role("button", name="Make the space").click()
    expect(page.locator("body")).to_have_text(f"{WHY} {RELOAD}")
    home = layout.space("garden", "index")
    assert not (wiki.root / f"{home}.md").exists()

    other = page.context.new_page()
    other.goto("/login")
    other.locator("[name=username]").fill("alice")
    other.locator("[name=password]").fill("pw")
    other.locator("[name=password]").press("Enter")
    other.wait_for_url(lambda url: "/login" not in url)
    page.reload()
    page.wait_for_url(f"**/page/{home}")
    expect(page.locator("h1").first).to_contain_text("The garden")
    page.goto("/spaces")
    members_are(page, "garden", "alice:owns")


def test_a_refused_form_is_saved_by_a_reload_once_its_user_is_back(alices, wiki):
    reloaded_form_is_saved(alices, wiki)


def test_a_form_arrives_as_it_was_behind_its_pages_user(alices, wiki):
    page = alices
    wiki.write("main/plans", "# Plans\n")
    page.goto("/page/main/plans")
    fields = """<input name="who" value="ann"><input name="page_user" value="bob"><input name="who" value="ben">
      <input name="method" value="x"><textarea name="text">a\nb é</textarea><input type="file" name="none"><button name="go" value="now">Send"""
    put_form(page, f'<form method="POST" action="/probe">{fields} it</button></form>')
    assert posted(page, page.get_by_role("button", name="Send it").click) == (
        "page_user=alice&who=ann&who=ben&method=x&text=a%0D%0Ab+%C3%A9&none=&go=now")
    put_form(page, f'<form method="post" action="/probe" enctype="multipart/form-data">{fields} whole</button></form>')
    body = posted(page, page.get_by_role("button", name="Send whole").click)
    boundary = body.split("\r\n", 1)[0]
    parts = [p.removeprefix("\r\nContent-Disposition: form-data; ") for p in body.split(boundary)[1:-1]]
    assert parts == ['name="page_user"\r\n\r\nalice\r\n', 'name="who"\r\n\r\nann\r\n', 'name="who"\r\n\r\nben\r\n',
                     'name="method"\r\n\r\nx\r\n', 'name="text"\r\n\r\na\r\nb é\r\n',
                     'name="none"; filename=""\r\nContent-Type: application/octet-stream\r\n\r\n\r\n', 'name="go"\r\n\r\nnow\r\n']
    # A form that asks (GET) names no one: its fields are its address.
    put_form(page, '<form action="/search"><input name="q" value="plans"><button>Ask</button></form>')
    page.get_by_role("button", name="Ask", exact=True).click()
    page.wait_for_url("**/search?q=plans")


@pytest.mark.parametrize("path,user", [("/page/main/plans", "alice"), ("/page/main/not-there", "alice"), ("/edit/main/plans", "alice"),
                                       ("/tasks", "alice"), ("/help", "alice"), ("/login", "")])
def test_every_page_names_its_user_first_in_a_form(alices, wiki, path, user):
    """Each kind of page has the script that does it."""
    page = alices
    wiki.write("main/plans", "# Plans\n")
    if not user:
        page.request.post("/logout")
    page.goto(path)
    settle(page)
    put_form(page, '<form method="post" action="/probe" id="put"><input name="a" value="1"></form>')
    assert posted(page, lambda: page.evaluate("document.getElementById('put').submit()")) == f"page_user={user}&a=1"


@pytest.mark.parametrize("then", ["bob", "no one"])
def test_done_for_another_user_says_why_once_and_keeps_the_text(alices, wiki, then):
    page = alices
    wiki.write("main/plans", "# Plans\n")
    page.goto("/edit/main/plans")
    editor = page_editor(page)
    if then == "bob":
        signs_in(page, "bob")
    else:
        page.context.clear_cookies()
    page.route("**/api/save/**", lambda r: r.continue_() if is_done(r.request) else r.abort())   # Done alone is answered, not the auto-save
    editor.type("Hers ")
    with page.expect_response(lambda r: is_done(r.request)) as done:
        page.get_by_role("button", name="Done", exact=True).click()
    assert done.value.status == (403 if then == "bob" else 401)
    why = "you’re no longer signed in as alice in this browser." if then == "bob" else "you’re no longer signed in. Log in again in another tab"
    banner = page.locator("#save-failed")
    expect(banner).to_contain_text(why)
    assert banner.text_content().count("Not saved:") == 1
    assert "Hers" in editor.text()
    assert wiki.read("main/plans") == "# Plans\n"

    # What it says holds: signed in again in another tab, Done here saves, without a reload.
    signs_in(page, "alice")
    page.get_by_role("button", name="Done", exact=True).click()
    page.wait_for_url("**/page/main/plans")
    assert "Hers" in wiki.read("main/plans")


@pytest.mark.parametrize("since", ["signed in", "closed to visitors"])
def test_a_visitors_editor_says_to_copy_the_text_before_a_reload(alices, wiki, monkeypatch, since):
    """Signing in alone doesn't help a page that names no one, and a visitor's
    text has no copy in the browser: a reload loses it."""
    page = alices
    page.request.post("/logout")
    wiki.write("main/plans", "# Plans\n")
    monkeypatch.setattr(settings, "ENV", {"ZONE_PUBLIC": "edit"})
    page.goto("/edit/main/plans")
    if since == "signed in":
        signs_in(page, "alice")
        why = NAMELESS
    else:
        monkeypatch.setattr(settings, "ENV", {"ZONE_PUBLIC": "view"})
        why = "Not saved: this needs signing in. Copy anything you typed, sign in in another tab, then reload the page."
    page_editor(page).type("Theirs ")
    expect(page.locator("#save-failed")).to_have_text(f"{why} Your text is still here.", timeout=10000)
    assert wiki.read("main/plans") == "# Plans\n"


@pytest.mark.parametrize("then", ["bob", "no one"])
def test_reload_theirs_refused_says_why_and_works_once_its_user_is_back(alices, wiki, then):
    page = alices
    wiki.write("main/plans", "# Plans\n\nFirst.\n")
    page.goto("/edit/main/plans")
    editor = page_editor(page)
    wiki.write("main/plans", "# Plans\n\nFirst, theirs.\n")
    editor.caret_after("First")
    page.keyboard.type(", hers")
    theirs = page.get_by_role("button", name="Reload theirs")
    expect(theirs).to_be_visible(timeout=10000)
    if then == "bob":
        signs_in(page, "bob")
    else:
        page.context.clear_cookies()
    theirs.click()
    banner = page.locator(".conflict-banner", has=theirs)
    expect(banner).to_contain_text(f"{WHY} Sign in as alice in another tab, then try again here.")
    assert "First, hers" in editor.text()
    signs_in(page, "alice")
    with page.expect_navigation():
        theirs.click()
    expect(page.locator(".conflict-banner")).to_have_count(0)
    assert "First, theirs." in page_editor(page).text()


@pytest.mark.parametrize("then", ["bob", "no one"])
def test_every_save_of_the_editor_names_the_pages_user(alices, wiki, then):
    """The auto-save, a copy kept in the browser posted again (kept as the
    script before the deploy kept it) and the save on leaving are refused as
    any write of alice's page is, before anything is done for who is signed in
    now. Both texts stay hers, and are saved once she is back."""
    page = alices
    plans = "# Plans\n\nFirst.\n\nSecond.\n\nThird.\n"
    wiki.write("main/plans", plans)
    page.goto("/edit/main/plans")
    page.evaluate("""([base, text]) => localStorage.setItem('zone-copy|alice|main%2Fplans|old', JSON.stringify({ v: 1, at: Date.now(), text, base,
        fields: [['file_hash', document.getElementById('section-file-hash').value], ['merge', '1'], ['leaving', '1']] }))""",
                  [plans, plans.replace("Third.", "Third, kept.")])
    answers = []
    page.on("response", lambda r: answers.append(r) if "/api/save/" in r.url else None)
    page.route("**/api/save/**", lambda r: r.abort())
    with page.expect_event("requestfailed", lambda r: "/api/save/" in r.url):   # the copy, tried again in 2 s
        page.reload()
    if then == "bob":
        signs_in(page, "bob")
    else:
        page.context.clear_cookies()
    page.unroute("**/api/save/**")
    editor = page_editor(page)
    editor.caret_after("First")
    page.keyboard.type(", hers")
    banner = page.locator("#save-failed")
    expect(banner).to_contain_text("you’re no longer signed in as alice in this browser." if then == "bob"
                                   else "you’re no longer signed in. Log in again in another tab", timeout=10000)
    wait_until(page, lambda: answers, settled=False)
    page.evaluate("window.dispatchEvent(new Event('pagehide'))")
    wait_until(page, lambda: any(b'"leaving"' in r.request.post_data_buffer and b'"replay"' not in r.request.post_data_buffer
                                 for r in answers), settled=False)
    refused = list(answers)
    replays = [b'"replay"' in r.request.post_data_buffer for r in refused]
    assert True in replays and False in replays
    for r in refused:
        assert r.request.headers["zone-page-user"] == "alice"
        assert r.status == (403 if then == "bob" else 401)
        assert r.text().startswith(WHY)
        assert "set-cookie" not in r.headers or then == "no one"   # the dead session's cookies are forgotten
    assert banner.text_content().count("Not saved:") == 1
    assert "First, hers" in editor.text()
    assert wiki.read("main/plans") == plans
    kept = page.evaluate("Object.entries(localStorage).filter(([k]) => k.startsWith('zone-copy|')).map(([k, v]) => [k.split('|')[1], JSON.parse(v).text]).sort()")
    assert [who for who, _ in kept] == ["alice", "alice"]
    assert any("Third, kept." in text for _, text in kept) and any("First, hers" in text for _, text in kept)
    signs_in(page, "alice")
    if then == "bob":
        page.reload()   # refused for good: her next editor posts them
    both = plans.replace("First.", "First, hers.").replace("Third.", "Third, kept.")
    wait_until(page, lambda: wiki.read("main/plans") == both, settled=False)
