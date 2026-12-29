"""The settings pages in the browser (Assistant, Password, Notifications,
Appearance, Groups, Spaces, Usage; docs/spec/routes.md, Settings): one look for all of them,
their tabs on a phone, a group's line, the folded address form,
and Notifications' boxes and address."""

import json
import re

import pytest
from playwright.sync_api import expect

from conftest import PHONE, TOUCH_PHONE, box_of, page_fits, wait_until
from tests import settings

TABS = ["/assistant", "/password", "/notifications", "/appearance", "/groups", "/spaces", "/usage"]


@pytest.fixture()
def users(wiki, monkeypatch):
    """alice, an admin with a confirmed mail address in a wiki that sends
    mail (so every tab is there), and bob."""
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1"), "bob": ("pw", "")})
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"role": "admin", "email": "alice@example.org"}})
    monkeypatch.setattr(settings, "ENV", {"ZONE_MAIL_SPOOL": "1"})


def sign_in(page):
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    page.request.post("/groups", form={"name": "dev", "people": "bob"})
    return page


def test_the_settings_pages_have_one_look(page, wiki, users):
    """A button is set in the page's font, not the browser's own for
    controls, and the tabs and links have one colour each on every tab."""
    sign_in(page)
    looks = set()
    for tab in TABS + ["/admin/users", "/admin/wiki"]:
        page.goto(tab)
        expect(page.locator(".sheet.settings > h1")).to_be_visible()
        looks.add(page.evaluate("""() => {
          const of = (sel, prop) => { const e = document.querySelector(sel); return e ? getComputedStyle(e)[prop] : 'none'; };
          return [[of('body', 'fontFamily'), 'none'].includes(of('.sheet button.btn', 'fontFamily')),   // Usage has no button
                  of('.admin-tabs a:not([aria-current])', 'color'),
                  of('.sheet.settings > h1', 'marginBottom')].join(' | ');
        }"""))
    assert len(looks) == 1 and next(iter(looks)).startswith("true"), looks
    page.goto("/assistant")
    link, current = page.locator(".sheet.settings > p a").first, page.locator(".admin-tabs [aria-current]")
    assert link.evaluate("e => getComputedStyle(e).color") == "rgb(47, 107, 88)"   # --link, not the browser's blue
    assert current.evaluate("e => [getComputedStyle(e).backgroundColor, getComputedStyle(e).fontWeight]") == ["rgb(233, 230, 220)", "600"]   # --picked


def test_the_tabs_scroll_on_a_phone(new_page, wiki, users):
    """Seven tabs are wider than a phone: the row scrolls sideways, the page
    doesn't, and the open tab is in sight."""
    phone = sign_in(new_page(**TOUCH_PHONE))
    for tab in TABS:
        phone.goto(tab)
        assert page_fits(phone), tab
        box = box_of(phone.locator(".admin-tabs [aria-current]"))
        assert box["x"] >= 0 and box["x"] + box["width"] <= PHONE["width"], tab


def test_names_without_a_break_push_nothing_off_a_phone(new_page, wiki, users):
    """On every settings and admin page, all that folds open: a title and a
    group's name as long as they may be, and what the changes say of them."""
    phone = sign_in(new_page(**{**TOUCH_PHONE, "viewport": {"width": 360, "height": 800}}))
    long = "Donaudampfschifffahrts" * 4
    phone.request.post("/groups", form={"name": "g" * 40, "people": "alice, bob"})
    phone.request.post("/spaces", form={"for": "others", "name": "s" * 40, "title": "Short", "members": f"bob:owns, @{'g' * 40}"})
    phone.request.post(f"/spaces/{'s' * 40}/title", form={"title": long})
    phone.request.post("/spaces", form={"for": "me", "name": "p" * 40, "title": long})
    for tab in [*TABS, "/admin/users", "/admin/wiki"]:
        phone.goto(tab)
        phone.evaluate("document.querySelectorAll('.sheet details').forEach(d => { d.open = true; })")
        if tab == "/spaces":
            expect(phone.locator(f"li[data-space={'s' * 40}] .space-changes")).to_contain_text("called it " + long)
        box_of(phone.locator(".sheet"))      # once it stands still
        assert page_fits(phone), tab


# overlaps: at the window's width, for each row of the page's lists closed,
# with each of its parts open alone and all open, the names of what lies
# over something else, out of the window, or, being the last button, moved.
OVERLAPS = """() => [...document.querySelectorAll('.groups-list > li')].flatMap(li => {
  const folds = [...li.querySelectorAll(':scope > details')], out = [];
  const parts = () => [...li.querySelectorAll(':scope > .group-name, :scope > .group-who, :scope > details > summary, :scope > form button')]
    .map(e => ({ says: e.textContent.trim().slice(0, 30), r: e.getBoundingClientRect() }));
  const last = () => { const a = li.getBoundingClientRect(), b = li.lastElementChild.querySelector('summary')?.getBoundingClientRect(); return b && [b.right - a.right, b.top - a.top]; };
  const at = last();
  for (const open of [[], ...folds.map(f => [f]), folds]) {
    folds.forEach(f => { f.open = open.includes(f); });
    const ps = parts(), how = open.map(f => f.querySelector('summary').textContent).join('+') || 'closed';
    ps.forEach((p, i) => {
      if (p.r.left < 0 || p.r.right > innerWidth) out.push(`${how}: ${p.says} out of the window`);
      for (const q of ps.slice(0, i))
        if (p.r.left < q.r.right - .5 && q.r.left < p.r.right - .5 && p.r.top < q.r.bottom - .5 && q.r.top < p.r.bottom - .5) out.push(`${how}: ${p.says} on ${q.says}`);
    });
    const now = last();
    if (at && open.length === 1 && Math.hypot(now[0] - at[0], now[1] - at[1]) > 2) out.push(`${how}: the last button moved`);
  }
  folds.forEach(f => { f.open = false; });
  return out;
})"""


def test_a_rows_parts_never_cover_each_other_at_any_width(new_page, wiki, users, monkeypatch):
    """Whatever the window's width: the name, what is beside it and the
    buttons of each kind of row, Manage… or Leave… open or not."""
    long = "carol-anne-fitzgerald"
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1"), "bob": ("pw", ""), "dave": ("pw", ""), long: ("pw", "")})
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"role": "admin", "email": "alice@example.org"},
                                                    "dave": {"disabled": "yes"}, long: {"disabled": "yes", "pending": "yes"}})
    page = sign_in(new_page(viewport={"width": 1000, "height": 900}))
    page.request.post("/spaces", form={"for": "others", "name": "shed", "title": "The garden shed", "members": "bob:owns"})
    page.request.post("/spaces", form={"for": "me", "name": "journal", "title": "Journal"})
    wrong = {}
    for path in ("/admin/users", "/spaces", "/groups", "/assistant"):
        page.goto(path)
        for width in [*range(320, 1001, 20), 641, 721]:
            page.set_viewport_size({"width": width, "height": 900})
            page.wait_for_function("w => innerWidth === w", arg=width)
            if said := page.evaluate(OVERLAPS):
                wrong[f"{path} {width}"] = said
    assert not wrong, json.dumps(wrong, ensure_ascii=False)


def test_each_tokens_button_says_which(page, wiki, users, monkeypatch):
    """With both tokens set there are two Manage…, each named by its token."""
    sign_in(page)
    page.request.post("/assistant/token", form={"password": "pw", "kind": "read"})
    page.goto("/assistant")
    names = [s.get_attribute("aria-label") or s.inner_text() for s in page.locator(".group-manage > summary").all()]
    assert names == ["Manage the token…", "Manage the read-only token…"]


def test_a_groups_buttons_are_on_its_line(page, wiki, users):
    """Manage… stands at the end of the group's line, and stays where it is
    when it unfolds under it."""
    sign_in(page).goto("/groups")
    row = page.locator("li[data-group=dev]")
    expect(row.locator(".group-new")).to_have_count(0)        # a group has no lists of its own: no New list
    name, manage = (box_of(row.locator(sel)) for sel in (".group-name", ".group-manage > summary"))
    assert manage["y"] < name["y"] + name["height"] and name["y"] < manage["y"] + manage["height"]
    assert name["x"] < manage["x"]
    row.locator(".group-manage > summary").click()
    expect(row.get_by_role("button", name="Rename")).to_be_visible()
    after = box_of(row.locator(".group-manage > summary"))
    assert abs(after["x"] - manage["x"]) <= 2 and abs(after["y"] - manage["y"]) <= 2
    row.locator(".group-manage > summary").click()
    expect(row.get_by_role("button", name="Rename")).to_be_hidden()


@pytest.mark.parametrize("width", [390, 360])
def test_a_rows_button_is_right_of_its_two_lines_on_a_phone(new_page, wiki, users, width):
    """The name, who is in it under it, Manage… at the right of the two; it
    stays there when it opens, and its forms have the row's width. A name
    without a break in it pushes nothing out, Leave… and its question too."""
    phone = sign_in(new_page(**{**TOUCH_PHONE, "viewport": {"width": width, "height": 800}}))
    phone.request.post("/spaces", form={"for": "others", "name": "long", "title": "Donaudampfschifffahrts" * 4, "members": "bob:owns"})
    for tab, row in (("/groups", "li[data-group=dev]"), ("/spaces", "li[data-space=long]")):
        phone.goto(tab)
        row = phone.locator(row)
        name, who, manage = (box_of(row.locator(sel)) for sel in (".group-name", ".group-who", ".space-manage > summary"))
        assert name["y"] + name["height"] <= who["y"] and manage["y"] < who["y"], tab
        first = box_of(row.locator(".group-manage > summary").first)["x"]      # Leave… beside Manage…, where both are
        assert name["x"] + name["width"] <= first and who["x"] + who["width"] <= first, tab
        assert abs(manage["x"] + manage["width"] - (width - 16)) <= 2, tab
        row.locator(".space-manage > summary").click()
        after, form, line = (box_of(row.locator(sel).first) for sel in (".space-manage > summary", ".space-manage > form", ":scope"))
        assert abs(after["x"] - manage["x"]) <= 2 and abs(after["y"] - manage["y"]) <= 2, tab
        assert form["y"] >= after["y"] + after["height"] and abs(form["width"] - line["width"]) <= 2, tab
        for leave in row.locator(".space-leave > summary").all():
            leave.click()
            asks = box_of(row.locator(".space-leave button"))
            assert asks["x"] + asks["width"] <= width - 16, tab
        assert page_fits(phone), tab


@pytest.mark.parametrize("row, make, label", [
    (0, "Make a new token", "Password"),                                          # alice has this one (t1)
    (1, "Make a read-only token", "Password, for the read-only token")])
def test_a_tokens_forms_are_folded(new_page, wiki, users, row, make, label):
    """Without JavaScript, by the keyboard: the row's button unfolds the form;
    a wrong password brings it back open, the reason in sight; the token
    made is in sight, outside what folds."""
    page = sign_in(new_page(java_script_enabled=False, viewport=PHONE))
    page.goto("/assistant", ready=False, settled=False)   # no page code runs to be ready
    fold = page.locator(".group-manage").nth(row)
    password, button = page.get_by_label(label, exact=True), page.get_by_role("button", name=make, exact=True)
    expect(password).to_be_hidden()
    fold.locator("summary").press("Enter")
    password.fill("wrong")
    button.click()
    expect(page.locator(".group-manage[open]")).to_have_count(1)
    expect(fold.get_by_role("alert")).to_have_text("Incorrect password: no token was made.")
    expect(fold.get_by_role("alert")).to_be_in_viewport()
    password.fill("pw")
    button.click()
    expect(page.locator("#assistant-token")).to_be_in_viewport()
    expect(page.locator("details #assistant-token, .group-manage[open]")).to_have_count(0)


def test_a_new_address_is_folded_while_there_is_one(page, wiki, users):
    """With a confirmed address Notifications says so and has Change…,
    which unfolds the form for another."""
    sign_in(page).goto("/notifications")
    expect(page.locator(".email-state")).to_contain_text("alice@example.org is confirmed")
    field = page.locator('input[name="email"]')
    expect(field).to_be_hidden()
    page.locator(".email-change > summary").click()
    expect(field).to_be_visible()
    expect(page.get_by_role("button", name="Remove my address")).to_be_visible()


# Notifications: a box is saved as it is ticked, and a typed address isn't
# dropped without asking (js/notifications.js).

TASK_GIVEN = "a task is given to me"


def mail_of(wiki, name="alice"):
    """The mail name turned on, as the wiki keeps it."""
    path = wiki.root / ".zone" / "watch" / f"{name}.json"
    return json.loads(path.read_text()).get("mail", []) if path.exists() else []


def config_of(wiki):
    return (wiki.root / ".zone" / "config").read_text()


def open_notifications(page, user="alice"):
    """The page, with the form for an address unfolded."""
    sign_in(page)
    page.request.post("/login", form={"username": user, "password": "pw"})
    page.goto("/notifications")
    if page.locator(".email-change").count():
        page.locator(".email-change > summary").click()
    return page


def wait_for_bob(page, wiki):
    """bob's page, his address waiting for his confirmation."""
    page.request.post("/login", form={"username": "bob", "password": "pw"})
    page.request.post("/email", form={"email": "bob@example.org", "password": "pw"})
    return open_notifications(page, "bob")


def answers(page, yes):
    """What the page asks from here on, each answered with yes."""
    asked = []
    page.on("dialog", lambda d: (asked.append(d.message), d.accept() if yes else d.dismiss()))
    return asked


def break_the_boxes(page, how):
    """Saving the boxes fails from here on."""
    if how == "signed out":
        page.context.clear_cookies()
        return
    def answer(route):
        if route.request.method != "POST":
            route.fallback()
        elif how == "no connection":
            route.abort()
        elif how == "another page":
            route.fulfill(status=200, body="Welcome to the hotel's network")
        else:
            route.fulfill(status=403, body="no")
    page.route("**/notifications", answer)


def hold_the_boxes(page):
    """The next save of the boxes waits until what the list gets goes on."""
    held = []
    page.route("**/notifications",
               lambda r: held.append(r) if r.request.method == "POST" and not held else r.fallback())
    return held


def said(page):
    """The line under the boxes."""
    return page.locator(".notify-form").get_by_role("status")


def elsewhere(page, **box):
    """The user changes a box in another tab or on another device."""
    assert page.request.post("/notifications", form=box).ok


def test_a_box_is_saved_as_it_is_ticked(page, wiki, users):
    open_notifications(page)
    expect(page.locator(".notify-form button")).to_have_count(0)
    page.locator('input[name="email"]').fill("new@example.org")
    page.locator('input[name="password"]').fill("half a pass")
    expect(said(page)).to_have_text("")
    page.get_by_label(TASK_GIVEN).check()
    expect(said(page)).to_have_text("Saved.")
    assert mail_of(wiki) == ["assigned"]
    page.get_by_label(TASK_GIVEN).uncheck()
    wait_until(page, lambda: mail_of(wiki) == [])
    expect(page.locator('input[name="email"]')).to_have_value("new@example.org")
    expect(page.locator('input[name="password"]')).to_have_value("half a pass")


def test_a_box_turned_off_elsewhere_stays_off(page, wiki, users):
    """A tick in a tab left open sends its own box alone, and the others then
    show what is kept; back shows it at once."""
    sign_in(page)
    elsewhere(page, on="mentioned")
    open_notifications(page)
    elsewhere(page, off="mentioned")
    page.get_by_label(TASK_GIVEN).check()
    expect(said(page)).to_have_text("Saved.")
    assert mail_of(wiki) == ["assigned"]
    expect(page.get_by_label("someone mentions me")).not_to_be_checked()
    page.goto("/password")
    elsewhere(page, off="assigned")
    page.go_back()
    expect(page.locator(".notify-form")).to_be_visible()
    expect(page.get_by_label(TASK_GIVEN)).not_to_be_checked()


@pytest.mark.parametrize("before", ["saved", "refused"])
def test_a_save_moves_no_box(page, wiki, users, before):
    """Scrolled to the end, a tick during a save finds each box where it was:
    the line keeps its room, that of a long reason too."""
    page.set_viewport_size({"width": 390, "height": 600})
    open_notifications(page)
    why = "Not saved: the server gave a reason of several lines. " * 3
    if before == "refused":
        page.route("**/notifications", lambda r: r.fulfill(status=403, content_type="text/plain; charset=utf-8", body=why)
                   if r.request.method == "POST" else r.fallback(), times=1)
    last = page.get_by_label("the day starts")
    last.click()
    expect(said(page)).to_have_text(why.strip() if before == "refused" else "Saved.")
    held = hold_the_boxes(page)
    page.evaluate("scrollTo(0, document.documentElement.scrollHeight)")
    places = [box_of(last, moving=True)["y"]]
    last.click()
    wait_until(page, lambda: held, settled=False)
    expect(said(page)).to_have_text("")
    places.append(box_of(last, moving=True)["y"])
    held[0].continue_()
    expect(said(page)).to_have_text("Saved.")
    places.append(box_of(last, moving=True)["y"])
    assert places == [places[0]] * 3


def test_a_save_without_an_answer_isnt_called_lost(page, wiki, users):
    """The connection went after the server had saved."""
    open_notifications(page)

    def lost(route):
        if route.request.method != "POST":
            return route.fallback()
        route.fetch(max_redirects=0)
        route.abort()
    page.route("**/notifications", lost)
    page.get_by_label(TASK_GIVEN).click()
    expect(said(page)).to_contain_text("it isn’t known whether this was saved. Reload the page")
    expect(page.get_by_label(TASK_GIVEN)).not_to_be_checked()
    assert mail_of(wiki) == ["assigned"]


def test_the_boxes_have_a_save_button_without_javascript(new_page, wiki, users):
    page = sign_in(new_page(java_script_enabled=False))
    page.goto("/notifications", ready=False, settled=False)   # no page code runs to be ready
    page.get_by_label(TASK_GIVEN).check()
    page.get_by_role("button", name="Save", exact=True).click()
    expect(page.locator(".users-done")).to_have_text("Saved.")
    assert mail_of(wiki) == ["assigned"]


def test_sending_the_link_again_asks_for_a_typed_address(page, wiki, users):
    wait_for_bob(page, wiki)
    page.locator('input[name="email"]').fill("new@example.org")
    asked = answers(page, yes=False)
    again = page.get_by_role("button", name="Send the link again")
    again.click()
    wait_until(page, lambda: len(asked) == 1)
    assert "new@example.org" in asked[0]
    expect(page.locator('input[name="email"]')).to_have_value("new@example.org")
    page.locator('input[name="email"]').fill("")
    again.click()
    expect(page.locator(".users-done")).to_contain_text("Check your mail")
    assert len(asked) == 1                  # nothing typed: nothing to ask


def test_an_address_filled_into_the_folded_form_isnt_asked_about(page, wiki, users):
    """By the browser or a password manager: nobody typed it."""
    wait_for_bob(page, wiki)
    page.reload()                           # the form folded again
    expect(page.locator('input[name="email"]')).to_be_hidden()
    page.evaluate("document.querySelector('input[name=email]').value = 'bob@else.org'")
    asked = answers(page, yes=False)
    page.get_by_role("button", name="Send the link again").click()
    expect(page.locator(".users-done")).to_contain_text("Check your mail")
    assert asked == []


@pytest.mark.parametrize("first", ["saved", "lost"])
def test_boxes_ticked_during_a_save_are_saved_after_it(page, wiki, users, first):
    """Each in its own, in order, and the line speaks of the one that wasn't.
    The browser asks before the page is left meanwhile."""
    open_notifications(page)
    held, posts = hold_the_boxes(page), []
    page.on("request", lambda r: posts.append(r.post_data) if r.method == "POST" else None)
    page.get_by_label(TASK_GIVEN).check()
    wait_until(page, lambda: held, settled=False)
    page.get_by_label("someone mentions me").check()
    page.get_by_label("the day starts").check()
    page.get_by_label("the day starts").uncheck()
    expect(said(page)).to_have_text("")
    asked = answers(page, yes=False)
    page.evaluate("location.reload()")
    wait_until(page, lambda: len(asked) == 1, settled=False)
    held[0].continue_() if first == "saved" else held[0].abort()
    expect(said(page)).to_contain_text("Saved." if first == "saved" else "it isn’t known whether")
    assert mail_of(wiki) == (["assigned", "mentioned"] if first == "saved" else ["mentioned"])
    expect(page.get_by_label(TASK_GIVEN)).to_be_checked(checked=first == "saved")
    expect(page.get_by_label("someone mentions me")).to_be_checked()
    expect(page.get_by_label("the day starts")).not_to_be_checked()
    assert posts == ["on=assigned", "on=mentioned", "on=digest", "off=digest"]


def test_a_typed_address_goes_once_the_page_asked(page, wiki, users):
    open_notifications(page)
    page.locator('input[name="email"]').fill("new@example.org")
    page.locator('input[name="password"]').fill("pw")
    asked = answers(page, yes=True)
    page.get_by_role("button", name="Remove my address").click()
    expect(page.locator(".users-done")).to_contain_text("Your mail address is removed")
    assert len(asked) == 1


@pytest.mark.parametrize("how, why", [
    ("no connection", "it isn’t known whether this was saved"), ("refused", "Not saved (403)."),
    ("signed out", "you’re no longer signed in as"),
    ("another page", "Not saved (200).")])
def test_a_box_that_cant_be_saved_goes_back(page, wiki, users, how, why):
    """To what was saved last, and the page says why."""
    open_notifications(page)
    page.get_by_label("someone mentions me").check()
    expect(said(page)).to_have_text("Saved.")
    page.locator('input[name="email"]').fill("new@example.org")
    break_the_boxes(page, how)
    page.get_by_label(TASK_GIVEN).click()
    expect(said(page)).to_contain_text(why)
    expect(said(page)).to_be_in_viewport(ratio=.95)     # a scroll ends on a whole pixel
    expect(page.get_by_label(TASK_GIVEN)).not_to_be_checked()
    expect(page.get_by_label("someone mentions me")).to_be_checked()
    expect(page.locator('input[name="email"]')).to_have_value("new@example.org")
    assert mail_of(wiki) == ["mentioned"]


def test_a_refused_address_is_still_typed(page, wiki, users):
    open_notifications(page)
    page.locator('input[name="email"]').fill("new@example.org")
    page.locator('input[name="password"]').fill("wrong")
    page.get_by_role("button", name="Save and send the link").click()
    expect(page.locator(".users-error")).to_contain_text("Incorrect password")
    expect(page.locator('input[name="email"]')).to_be_visible()
    expect(page.locator('input[name="email"]')).to_have_value("new@example.org")
    expect(page.locator('input[name="password"]')).to_have_value("")


def test_a_watch_file_that_cant_be_read_is_said(page, wiki, users):
    """The wiki can't keep the boxes: the page says why, as the server does."""
    watch = wiki.root / ".zone" / "watch" / "alice.json"
    watch.parent.mkdir(exist_ok=True)
    watch.write_text("{not json")
    open_notifications(page)
    page.get_by_label(TASK_GIVEN).click()
    expect(said(page)).to_contain_text("couldn't be read, or couldn't be saved")
    expect(page.get_by_label(TASK_GIVEN)).not_to_be_checked()
    assert watch.read_text() == "{not json"


def test_a_page_without_boxes_asks_for_a_typed_address_too(page, wiki, users):
    """Where there is no mail to choose, the address's form is alone."""
    wait_for_bob(page, wiki)

    def without_boxes(route):
        body = re.sub(r'<form [^>]*class="notify-form"[^>]*>.*?</form>', "", page.request.get("/notifications").text(), flags=re.S)
        route.fulfill(status=200, content_type="text/html", body=body)
    page.route("**/notifications", without_boxes)
    open_notifications(page, "bob")
    expect(page.locator(".notify-form")).to_have_count(0)
    page.locator('input[name="email"]').fill("new@example.org")
    asked = answers(page, yes=False)
    page.get_by_role("button", name="Send the link again").click()
    wait_until(page, lambda: len(asked) == 1)
    expect(page.locator('input[name="email"]')).to_have_value("new@example.org")
    page.locator('input[name="password"]').fill("pw")
    page.get_by_role("button", name="Save and send the link").click()
    wait_until(page, lambda: "email-pending = new@example.org" in config_of(wiki))
    assert len(asked) == 1
