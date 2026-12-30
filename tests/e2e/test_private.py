"""Private pages in the browser (docs/spec/users.md): the Private and Notes
pills, the user menu (Sign out), Make private / Make shared in the page menu, and `[[`
completion offering a new page in your private folder."""

import re

import pytest
from playwright.sync_api import expect

from conftest import TOUCH_PHONE, box_of, drag_line, edit_lines, line_tick, lines_ticked, make_list, settle, wait_until
from editor_driver import page_editor
from tests import layout
from tests import said as say
from tests import settings


@pytest.fixture()
def alice(page, wiki, monkeypatch):
    """The browser, signed in as alice (bob exists too)."""
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1"), "bob": ("pw", "t2")})
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    return page


# ── The user menu ───────────────────────────────────────────────────────────────

def test_the_menu_opens_by_click_and_closes_on_escape(alice):
    alice.goto("/page/main/index")
    btn = alice.locator(".top-user")
    menu = alice.locator(".module-menu[aria-label=Account]")
    expect(btn).to_be_visible()
    expect(menu).to_be_hidden()
    btn.click()
    expect(menu).to_be_visible()
    expect(btn).to_have_attribute("aria-expanded", "true")
    expect(menu.get_by_role("menuitem")).to_have_text(["Changes", "Watched pages", "Settings", "Help", "Sign out"])
    expect(menu.locator(".menu-who")).to_have_text("Signed in as alice")
    # In groups, a line between them, as in a task's menu: what changed,
    # the settings, Help, Sign out.
    expect(menu.locator("hr.task-menu-sep")).to_have_count(3)
    # A shortcut at its item's right, no part of its name.
    expect(menu.locator(".menu-changes")).to_have_attribute("data-key", "g c")
    assert menu.locator(".menu-changes").evaluate("e => getComputedStyle(e, '::after').content").startswith('"g c"')
    # The first item has the focus; the menu sits over the button, which is at the window's foot.
    expect(menu.get_by_role("menuitem").first).to_be_focused()
    b, m = box_of(btn), box_of(menu)
    assert m["y"] >= 0 and m["y"] + m["height"] <= b["y"] and abs(m["x"] - b["x"]) < 4
    alice.keyboard.press("Escape")
    expect(menu).to_be_hidden()
    # A note is private with users: the dialog says so.
    alice.keyboard.press("c"); alice.keyboard.press("n")
    expect(alice.locator("#modal .modal-label")).to_have_text("New private note")
    expect(alice.locator("#modal .modal-desc")).to_contain_text("Only you see it")
    alice.keyboard.press("Escape")
    expect(btn).to_have_attribute("aria-expanded", "false")
    expect(btn).to_be_focused()


def test_the_menu_works_from_the_keyboard_and_closes_on_a_click_elsewhere(alice):
    alice.goto("/page/main/index")
    btn = alice.locator(".top-user")
    menu = alice.locator(".module-menu[aria-label=Account]")
    btn.focus()
    alice.keyboard.press("ArrowDown")
    expect(menu).to_be_visible()
    expect(menu.get_by_role("menuitem", name="Changes")).to_be_focused()
    alice.keyboard.press("ArrowDown")
    expect(menu.get_by_role("menuitem", name="Watched pages")).to_be_focused()
    alice.keyboard.press("ArrowDown")
    expect(menu.get_by_role("menuitem", name="Settings")).to_be_focused()
    alice.keyboard.press("ArrowDown")
    expect(menu.get_by_role("menuitem", name="Help")).to_be_focused()
    alice.keyboard.press("ArrowDown")
    expect(menu.get_by_role("menuitem", name="Sign out")).to_be_focused()
    alice.keyboard.press("ArrowDown")   # wraps: Sign out is the last item
    expect(menu.get_by_role("menuitem").first).to_be_focused()
    alice.mouse.click(5, 400)
    expect(menu).to_be_hidden()


def test_settings_are_tabs_of_each_other(alice, wiki):
    """Settings in the menu opens Connect an assistant; Password and Groups
    are tabs beside it, each a page of its own, and the row fits a phone."""
    alice.goto("/page/main/index")
    alice.locator(".top-user").click()
    alice.get_by_role("menuitem", name="Settings").click()
    alice.wait_for_url("**/assistant")
    tabs = alice.get_by_role("navigation", name="Settings").get_by_role("link")
    expect(tabs).to_have_text(["Assistant", "Password", "Appearance", "Groups", "Spaces"])
    expect(tabs.nth(0)).to_have_attribute("aria-current", "page")
    # The row is above the heading, inside the sheet.
    row, h1, sheet = box_of(alice.locator(".settings-tabs")), box_of(alice.locator("h1")), box_of(alice.locator(".sheet"))
    assert sheet["y"] < row["y"] and row["y"] + row["height"] <= h1["y"]
    tabs.nth(3).click()
    alice.wait_for_url("**/groups")
    expect(alice.locator("h1")).to_have_text("Groups")
    expect(tabs.nth(3)).to_have_attribute("aria-current", "page")
    tabs.nth(1).click()
    alice.wait_for_url("**/password")
    expect(alice.locator("h1")).to_have_text("Change your password")
    alice.go_back()
    alice.wait_for_url("**/groups")
    # On a phone's width the tabs stay on one line, which scrolls to the open one.
    alice.set_viewport_size({"width": 360, "height": 740})
    boxes = [box_of(tabs.nth(i)) for i in range(5)]
    assert len({round(b["y"]) for b in boxes}) == 1
    assert boxes[3]["x"] >= 0 and boxes[3]["x"] + boxes[3]["width"] <= 360
    assert alice.evaluate("document.documentElement.scrollWidth") <= 360


def test_the_menu_leads_to_connect_an_assistant(alice, wiki):
    """The token is made with the password, shown once, and revoked (/assistant)."""
    alice.goto("/page/main/index")
    alice.locator(".top-user").click()
    alice.get_by_role("menuitem", name="Settings").click()
    alice.wait_for_url("**/assistant")
    expect(alice.locator("h1")).to_have_text("Connect an assistant")
    expect(alice.get_by_role("button", name="Make a new token")).to_be_hidden()
    alice.get_by_text("Manage…", exact=True).click()   # she has one (t1)
    alice.get_by_label("Password", exact=True).fill("wrong")
    alice.get_by_role("button", name="Make a new token").click()
    expect(alice.get_by_role("alert")).to_have_text("Incorrect password: no token was made.")
    alice.get_by_label("Password", exact=True).fill("pw")
    alice.get_by_role("button", name="Make a new token").click()
    token = alice.locator("#assistant-token")
    expect(token).to_have_text(re.compile(r"^[0-9a-f]{64}$"))
    shown = token.inner_text()
    resp = alice.request.post("/mcp", headers={"Authorization": f"Bearer {shown}"},
                              data={"jsonrpc": "2.0", "id": 1, "method": "tools/list"})
    assert resp.status == 200
    # Each line to copy has a Copy button, which says what it did and goes back.
    alice.context.grant_permissions(["clipboard-read", "clipboard-write"])
    copy = alice.locator(".copy-line").filter(has=token).get_by_role("button")
    expect(alice.locator(".copy-line .copy-btn:visible")).to_have_count(5)   # the address, the token, its command and header, the line to sign in
    copy.click()
    expect(copy).to_have_text("Copied ✓")
    assert alice.evaluate("navigator.clipboard.readText()") == shown
    expect(copy).to_have_text("Copy")
    # The page fits a phone: nothing scrolls sideways, the long lines wrap.
    alice.set_viewport_size({"width": 375, "height": 700})
    assert alice.evaluate("document.documentElement.scrollWidth <= document.documentElement.clientWidth")
    alice.get_by_text("Manage…", exact=True).click()
    alice.get_by_role("button", name="Revoke the token").click()
    expect(alice.get_by_role("status")).to_contain_text("Revoked the token")
    expect(alice.locator("#assistant-token")).to_have_count(0)
    assert alice.request.post("/mcp", headers={"Authorization": f"Bearer {shown}"},
                              data={"jsonrpc": "2.0", "id": 1, "method": "tools/list"}).status == 401


def test_a_copy_button_without_its_script_is_not_shown(alice):
    """The page sends the Copy buttons hidden (js/copyline.js shows them): hidden
    they aren't there to click, although they are .btn."""
    alice.goto("/assistant")
    shown = alice.locator(".copy-line .copy-btn:visible")
    expect(shown).not_to_have_count(0)
    n = shown.count()
    alice.locator(".copy-line .copy-btn").first.evaluate("b => { b.hidden = true; }")
    expect(shown).to_have_count(n - 1)


def test_the_menu_leads_to_change_password(alice, wiki):
    """The password is changed with the one she has; she stays signed in (/password)."""
    alice.goto("/page/main/index")
    alice.locator(".top-user").click()
    alice.get_by_role("menuitem", name="Settings").click()
    alice.get_by_role("navigation", name="Settings").get_by_role("link", name="Password").click()
    alice.wait_for_url("**/password")
    expect(alice.locator("h1")).to_have_text("Change your password")
    alice.get_by_label("Your password now").fill("wrong")
    alice.get_by_label("New password (at least 8 characters)").fill("a new password")
    alice.get_by_label("New password, again").fill("a new password")
    alice.get_by_role("button", name="Change password").click()
    expect(alice.get_by_role("alert")).to_have_text("Incorrect password: nothing was changed.")
    alice.get_by_label("Your password now").fill("pw")
    alice.get_by_label("New password (at least 8 characters)").fill("a new password")
    alice.get_by_label("New password, again").fill("a new password")
    alice.get_by_role("button", name="Change password").click()
    expect(alice.get_by_role("status")).to_contain_text("Your password is changed")
    # The page fits a phone: nothing scrolls sideways.
    alice.set_viewport_size({"width": 375, "height": 700})
    assert alice.evaluate("document.documentElement.scrollWidth <= document.documentElement.clientWidth")
    alice.goto("/page/main/index")
    expect(alice.locator(".top-user")).to_have_count(1)   # still signed in


def test_private_stands_apart_from_the_modules(alice):
    # Notes stands alone, Private first in the section Spaces, a line between
    # it and the wiki's; a lock in Private and in Notes, as only you see them.
    alice.goto("/page/main/index")
    links = alice.locator(".sidebar .module-link")
    expect(links.locator(".module-label")).to_have_text(["Notes", "Private", "Wiki", "Tasks"])
    for key in ("private", "notes"):
        expect(links.and_(alice.locator(f"[data-module={key}]")).locator(".module-lock")).to_be_visible()
    for key in ("wiki", "tasks"):
        expect(links.and_(alice.locator(f"[data-module={key}]")).locator(".module-lock")).to_have_count(0)
    notes, private, wiki = (box_of(line)["y"] for line in links.all()[:3])
    tasks = box_of(alice.locator(".sidebar .lists-rail-item").first)["y"]
    line = box_of(alice.locator('.nav-section[data-section="spaces"] > .nav-sep'))
    assert private < line["y"] < wiki and line["height"] == 1
    # From where the names start, and short: not to be taken for a section's line.
    assert line["x"] == box_of(links.nth(1).locator(".module-label"))["x"]
    assert line["width"] < box_of(links.nth(1))["width"] / 2
    assert wiki - private < private - notes and wiki - private < tasks - wiki
    expect(alice.locator(".top-user")).not_to_have_attribute("aria-current", "page")
    alice.get_by_role("link", name="Private", exact=True).click()
    alice.wait_for_url("**/page/~/alice/home/index")
    expect(alice.locator(".sidebar .module-link[data-module=private]")).to_have_attribute("aria-current", "page")
    expect(alice.locator("h1")).to_contain_text("Private")
    expect(alice.locator(".page-seen")).to_have_text(say.PRIVATE_PAGE)


def test_quicknote_pill_and_g_p_goes_home(alice):
    alice.goto("/page/main/index")
    alice.get_by_role("link", name="Notes").click()
    alice.wait_for_url("**/notes")
    expect(alice.locator(".sidebar .module-link[data-module=notes]")).to_have_attribute("aria-current", "page")
    alice.keyboard.press("g")
    alice.keyboard.press("p")
    alice.wait_for_url("**/page/~/alice/home/index")


def test_sign_out_is_in_the_menu_on_desktop(alice):
    alice.goto("/page/main/index")
    expect(alice.locator('form[action="/logout"]')).to_have_count(1)
    alice.locator(".top-user").click()
    alice.get_by_role("menuitem", name="Sign out").click()
    alice.wait_for_url("**/login**")


def test_the_trail_is_its_users_alone(alice, wiki):
    """The trail of visited pages is kept for the browser's tab: who signs
    in next in that tab doesn't get the pages the one before visited, not
    even their titles (a private page's here): neither in what is kept nor
    in the search dialog's Recently visited."""
    wiki.write(layout.own("alice", "diary"), "# Dear diary\n\nx\n")
    wiki.write("main/plans", "# Plans\n\nx\n")
    wiki.write("main/ideas", "# Ideas\n\nx\n")
    alice.goto("/page/~/alice/home/diary")
    alice.goto("/page/main/plans")
    alice.wait_for_function("(sessionStorage.getItem('zoneHistory') || '').includes('Dear diary')")
    alice.keyboard.press("Control+p")
    expect(alice.locator("#modal-page-list .page-list-visited a")).to_have_text(["Dear diary"])
    alice.keyboard.press("Escape")
    alice.locator(".top-user").click()
    alice.get_by_role("menuitem", name="Sign out").click()
    alice.wait_for_url("**/login**")
    alice.fill("input[name=username]", "bob")
    alice.fill("input[name=password]", "pw")
    alice.locator("input[name=password]").press("Enter")
    alice.wait_for_url(lambda u: "/login" not in u)
    alice.goto("/page/main/plans")
    alice.wait_for_function("JSON.parse(sessionStorage.getItem('zoneHistory') || '{}').who === 'bob'")
    assert "diary" not in alice.evaluate("JSON.stringify(sessionStorage)").lower()
    alice.goto("/page/main/ideas")
    alice.keyboard.press("Control+p")
    expect(alice.locator("#modal-page-list .page-list-visited a")).to_have_text(["Plans"])


def _sign_out_seeing_what_is_left(page):
    """Sign out, the sign-in page's script held back: it empties the storage
    too, and would hide what the page signed out from left there."""
    page.route("**/zonewiki.js*", lambda route: route.abort())
    page.evaluate("document.querySelector('form.menu-signout').requestSubmit()")
    page.wait_for_url("**/login**", ready=False)


def test_signing_out_leaves_nothing_seen_in_the_browser(alice, wiki):
    """Sign out while presenting a private page, a second tab open: neither
    tab's storage says what was seen, and what the page kept (the
    presentation, the trail) was there before."""
    wiki.write(layout.own("alice", "diary"), "# Dear diary\n\n## One\n\nx\n\n## Two\n\ny\n")
    kept = "JSON.stringify([Object.entries(localStorage), Object.entries(sessionStorage)])"
    alice.goto("/page/~/alice/home/diary")
    other = alice.context.new_page()
    other.goto("/page/~/alice/home/diary")
    other.wait_for_function("(sessionStorage.getItem('zoneHistory') || '').includes('diary')")
    alice.keyboard.press("p")
    alice.wait_for_function("(sessionStorage.getItem('zone_pres') || '').includes('diary')")
    # A reload opens it again, so what is kept outlives a page's load.
    alice.reload()
    expect(alice.locator(".presentation-overlay")).to_be_visible()
    _sign_out_seeing_what_is_left(alice)
    assert "diary" not in alice.evaluate(kept)
    other.wait_for_function(f"!{kept}.includes('diary')")


def test_signing_out_of_the_editor_leaves_no_place_in_the_browser(alice, wiki):
    """Signed out from a private page's editor, scrolled down: its save of
    the reader's place on leaving comes after the storage was emptied, and
    writes nothing."""
    wiki.write(layout.own("alice", "diary"), "# Dear diary\n\n" + "".join(f"A long secret number {i}\n\n" for i in range(150)))
    alice.goto("/edit/~/alice/home/diary")
    alice.evaluate("window.scrollTo(0, 1500)")
    alice.wait_for_function("window.scrollY > 1000")
    _sign_out_seeing_what_is_left(alice)
    assert "diary" not in alice.evaluate("JSON.stringify([Object.entries(localStorage), Object.entries(sessionStorage)])")


def test_an_ended_session_keeps_what_was_seen_past_the_sign_in_page(alice, wiki):
    """alice's session ends without Sign out: the sign-in page takes nothing
    from the browser's storage, so she has it all as she signs in again."""
    wiki.write("main/plans", "# Plans\n\n## One\n\nx\n")
    alice.goto("/page/main/plans")
    alice.evaluate("localStorage.setItem('zone-tasks-folded:list:garden', '[]')")
    alice.context.clear_cookies()
    alice.goto("/page/main/plans")
    alice.wait_for_url("**/login**")
    alice.fill("input[name=username]", "alice")
    alice.fill("input[name=password]", "pw")
    alice.locator("input[name=password]").press("Enter")
    alice.wait_for_url(lambda u: "/login" not in u)
    assert alice.evaluate("localStorage.getItem('zone-tasks-folded:list:garden')") == "[]"


def test_the_menu_and_g_c_open_changes(page, wiki):
    # Signed in (tester): Changes is in the account menu.
    page.goto("/page/main/index")
    page.locator(".sidebar .top-user").click()
    page.locator(".module-menu[aria-label=Account]").get_by_role("menuitem", name="Changes").click()
    page.wait_for_url("**/changes")
    page.goto("/page/main/index")
    page.keyboard.press("g"); page.keyboard.press("c")
    page.wait_for_url("**/changes")


def test_the_phone_has_private_and_quicknote_tabs(new_page, wiki, monkeypatch):
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1")})
    phone = new_page(**TOUCH_PHONE)
    phone.request.post("/login", form={"username": "alice", "password": "pw"})
    phone.goto("/page/main/index")
    bar = phone.locator(".action-buttons")
    items = bar.locator(".action-module, button")
    expect(items).to_have_text(["Wiki", "Private", "Tasks", "Notes", "Note", "Task", "Search"])
    assert all(box_of(i)["width"] >= 40 for i in items.all())
    # Notes' icon carries a small lock, inside its tab and clear of the label.
    tab, lock = bar.locator("[data-module=notes]"), bar.locator(".action-lock")
    expect(lock).to_have_count(1)
    expect(lock).to_be_visible()
    t, l, lab = box_of(tab), box_of(lock), box_of(tab.locator(".action-label"))
    assert t["x"] <= l["x"] and l["x"] + l["width"] <= t["x"] + t["width"] and l["y"] + l["height"] <= lab["y"]
    # The user button is at the top right; Sign out is in its menu.
    expect(phone.locator(".top-user")).to_be_visible()
    expect(phone.locator(".top-search")).to_be_hidden()
    expect(phone.get_by_role("button", name="Sign out")).to_be_hidden()
    bar.get_by_role("link", name="Private").tap()
    phone.wait_for_url("**/page/~/alice/home/index")
    expect(bar.locator(".module-link[data-module=private]")).to_have_attribute("aria-current", "page")



def with_private_spaces(wiki):
    """alice's private spaces journal (with a page) and papers, by their
    files: written before the server starts with users, which reads them."""
    (wiki.root / layout.private_space_file("alice", "journal")).parent.mkdir(parents=True, exist_ok=True)
    (wiki.root / layout.private_space_file("alice", "journal")).write_text("title = Journal\n")
    (wiki.root / layout.private_space_file("alice", "papers")).write_text("title = Papers\n")
    wiki.write(layout.private("alice", "journal", "diary"), "# Diary\n\nDear diary.\n")


def test_the_private_pill_opens_a_menu_of_the_private_spaces(page, wiki, monkeypatch):
    """With a private space besides the personal one each has a line under
    Private, which goes to its home, as Private does to the personal one's;
    on the strip, which hides them, Private opens a menu of them, Private
    first, then by title. A page of one is marked 🔒 and its title, its
    crumb too, and is in its line. In sharing mode the menu is there too."""
    with_private_spaces(wiki)
    alice = page
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1")})
    alice.request.post("/login", form={"username": "alice", "password": "pw"})
    alice.goto("/page/main/index")
    pill = alice.locator('.module-switch .module-link[data-module="private"]')
    menu = alice.locator('.spaces-menu[data-module="private"]')
    expect(pill).to_have_text("Private")
    expect(menu).to_be_hidden()
    lines = alice.locator(".sidebar .nav-space")
    expect(lines).to_have_text(["Journal", "Papers"])
    expect(pill).not_to_have_attribute("aria-haspopup", "menu")
    pill.click()
    alice.wait_for_url("**/page/~/alice/home/index")
    expect(pill).to_have_attribute("aria-current", "page")
    alice.keyboard.press("b")                                              # the strip
    expect(lines.first).to_be_hidden()
    expect(pill).to_have_attribute("aria-haspopup", "menu")
    pill.click()
    expect(menu).to_be_visible()
    expect(pill).to_have_attribute("aria-expanded", "true")
    expect(menu.get_by_role("menuitem")).to_have_text(["Private", "Journal", "Papers"])
    expect(menu.get_by_role("menuitem").first).to_be_focused()
    alice.keyboard.press("Escape")
    expect(menu).to_be_hidden()
    pill.click()
    menu.get_by_role("menuitem", name="Private").click()
    alice.wait_for_url("**/page/~/alice/home/index")
    alice.goto(f"/page/{layout.private('alice', 'journal', 'diary')}")
    expect(alice.locator("a.page-seen")).to_have_text("Journal: only you see this page.")
    expect(alice.locator("a.page-seen")).to_have_attribute("href", f"/page/{layout.private('alice', 'journal', 'index')}")
    expect(alice.locator(".breadcrumb").get_by_role("link", name="Journal")).to_be_visible()
    # The strip shades Private for the line it hides; with the lines, that line alone.
    ground = "e => getComputedStyle(e).backgroundColor"
    expect(pill).to_have_attribute("aria-current", "true")
    shaded, clear = pill.evaluate(ground), alice.locator('.sidebar .module-link[data-module="wiki"]').evaluate(ground)
    assert shaded != clear
    alice.keyboard.press("b")
    expect(lines.first).to_be_visible()
    alice.mouse.move(700, 500)
    assert (pill.evaluate(ground), lines.first.evaluate(ground)) == (clear, shaded)
    expect(lines.first).to_have_attribute("aria-current", "page")
    expect(pill).not_to_have_attribute("aria-haspopup", "menu")
    alice.keyboard.press("g"); alice.keyboard.press("p")
    alice.wait_for_url("**/page/~/alice/home/index")
    lines.first.click()
    alice.wait_for_url(re.compile(r"/(page|edit)/~/alice/journal/index$"))
    alice.goto(f"/page/{layout.private('alice', 'journal', 'diary')}")
    alice.keyboard.press("b")
    alice.context.add_cookies([{"name": "zone-sharing", "value": "1", "url": alice.url}])
    alice.reload()
    expect(alice.locator("html.sharing")).to_have_count(1)
    pill.click()
    expect(menu.get_by_role("menuitem")).to_have_text(["Private", "Journal", "Papers"])


def eleven_spaces(page, wiki, monkeypatch):
    """Alice at the home page, in six private spaces besides her own and in
    five made ones."""
    with_private_spaces(wiki)
    for i in range(4):
        (wiki.root / layout.private_space_file("alice", f"s{i}")).write_text(f"title = Shelf {i}\n")
    (wiki.root / ".zone/spaces").mkdir(parents=True, exist_ok=True)
    for i in range(5):
        (wiki.root / layout.member_list(f"team{i}")).write_text(f"title = Team {i}\nmembers = alice:writes\n")
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1")})
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    page.goto("/page/main/index")


MORE = '.spaces-menu[data-module="more-spaces"]'


def test_the_last_line_opens_the_spaces_without_one(page, wiki, monkeypatch):
    """"2 more" opens the menu of those without a line, the private ones first, a
    line between the halves, each a link to its home. Its find field narrows
    both, and the line goes with a half that has nothing left; Enter opens the
    first left. On the strip Spaces' menu has the made ones alone, and neither ⋯
    is there. The heading's menu has Edit and Manage spaces…."""
    eleven_spaces(page, wiki, monkeypatch)
    (wiki.root / layout.member_list("team5")).write_text("title = Team 5\nmembers = alice:writes\n")
    wait_until(page, lambda: "2 more" in page.request.get("/page/main/index").text())
    page.reload()
    lines, more, menu = page.locator(".sidebar .nav-space"), page.locator(".nav-more[data-of=more-spaces]"), page.locator(MORE)
    rows, between, find = menu.get_by_role("menuitem"), menu.locator("hr"), menu.get_by_role("searchbox")
    expect(lines).to_have_text(["Journal", "Papers", *[f"Shelf {i}" for i in range(3)], *[f"Team {i}" for i in range(5)]])
    expect(more).to_have_text("2 more")
    more.click()
    expect(rows).to_have_text(["Shelf 3", "Team 5 (team5)"])
    expect(rows.first).to_have_accessible_name("Private Shelf 3")
    expect(more).to_have_attribute("aria-expanded", "true")
    expect(between).to_be_visible()
    find.fill("team")
    expect(menu.locator('[role="menuitem"]:visible')).to_have_text(["Team 5 (team5)"])
    expect(between).to_be_hidden()
    page.keyboard.press("Escape")
    expect(more).to_be_focused()
    expect(menu).to_be_hidden()
    for key in ("ArrowDown", "Space"):                                     # a link, but opened as a button is
        page.keyboard.press(key)
        expect(find).to_be_focused()
        expect(find).to_have_value("")
        page.keyboard.press("Escape")
    more.click()
    find.fill("team 5")
    find.press("Enter")
    page.wait_for_url(re.compile("team5"))
    dots = page.locator(".nav-dots[data-of=edit-spaces]")
    dots.focus()
    page.keyboard.press("Enter")
    expect(page.locator('.spaces-menu[data-module="edit-spaces"]').get_by_role("menuitem")).to_have_text(["Edit", "Manage spaces…"])
    page.get_by_role("menuitem", name="Manage spaces…").click()
    page.wait_for_url("**/spaces")
    page.keyboard.press("b")                                               # the strip
    expect(more).to_be_hidden()
    expect(dots).to_be_hidden()
    page.locator('.sidebar .module-link[data-module="spaces"]').click()
    made = page.locator('.spaces-menu[data-module="spaces"]')
    expect(made.get_by_role("menuitem")).to_have_text([*[f"Team {i} (team{i})" for i in (5, 0, 1, 2, 3, 4)], "Manage spaces…"])
    expect(made.get_by_role("searchbox")).to_have_count(0)


@pytest.mark.parametrize("section, key", [("Spaces", "spaces"), ("Tasks", "tasks")])
def test_a_line_with_the_dots_ends_each_section(page, new_page, wiki, monkeypatch, section, key):
    """The last line of its section, lower, smaller and lighter than the others,
    its dots where their icons are. On a touch screen as high as a finger needs,
    and the ⋯ of the heading always seen. Without JavaScript it goes to Spaces, and
    to the Tasks page, whose row has every list then; so the heading's of Spaces,
    that of Tasks isn't there."""
    eleven_spaces(page, wiki, monkeypatch)
    for i in range(3):
        make_list(page, f"list{i}", pin=i == 0)
    page.goto("/page/main/index")
    more = page.locator(f'.nav-section[data-section="{key}"] > .nav-more')
    line = page.locator(f'.nav-section[data-section="{key}"] :is(.nav-space, .lists-rail-item)').last
    expect(more).to_have_text("1 more" if key == "spaces" else "2 more")
    at, last = box_of(more), box_of(line)
    assert last["y"] + last["height"] <= at["y"] and 24 <= at["height"] < last["height"] and at["width"] == last["width"]
    start = line.evaluate("el => el.getBoundingClientRect().left + parseFloat(getComputedStyle(el).paddingLeft)")
    assert abs(box_of(more.locator("svg"))["x"] - start) <= 1
    style = lambda at, what: at.evaluate(f"el => getComputedStyle(el).{what}")  # noqa: E731
    assert style(more, "color") != style(line, "color") and float(style(more, "fontSize")[:-2]) < float(style(line, "fontSize")[:-2])
    state = page.context.storage_state()
    touch = new_page(viewport={"width": 1280, "height": 800}, has_touch=True, is_mobile=True, storage_state=state)
    touch.goto("/page/main/index")
    assert box_of(touch.locator(f'.nav-section[data-section="{key}"] > .nav-more'))["height"] == 40
    dots = touch.locator(f'.nav-section[data-section="{key}"] .nav-dots')
    assert box_of(dots)["height"] == 40 and style(dots, "color") == style(touch.locator(".nav-more").first, "color")
    plain = new_page(java_script_enabled=False, viewport={"width": 1280, "height": 800}, storage_state=state)
    plain.goto("/page/main/index", ready=False, settled=False)
    dots = plain.locator(f'.nav-section[data-section="{key}"] .nav-dots')
    if key == "spaces":
        expect(dots).to_have_attribute("href", "/spaces")
    else:
        expect(dots).to_be_hidden()
    plain.locator(f'.nav-section[data-section="{key}"] > .nav-more').click()
    plain.wait_for_url(f"**/{key}", ready=False)
    if key == "tasks":
        plain.locator(".lists-more summary").click()
        expect(plain.locator(".tasks-places a:visible")).to_have_count(6)   # My tasks, the Inbox, the lists, All tasks
        plain.set_viewport_size({"width": 900, "height": 800})              # the strip's icon opens no menu then
        expect(plain.locator(".tasks-places")).to_be_visible()


def test_the_spaces_lines_are_chosen_in_edit_mode(page, wiki, monkeypatch):
    """A row for each, the private ones above the line, each half ordered in
    itself. The first tick keeps the lines there are; the space on screen keeps
    its line without one. Private stays the link to the personal space where no
    other private one has a line."""
    eleven_spaces(page, wiki, monkeypatch)
    assert page.request.post("/api/save/team0/index", form={"content": "# Team 0\n"}).ok
    lines, before = page.locator(".sidebar .nav-space"), ["Journal", "Papers", *[f"Shelf {i}" for i in range(3)]]
    teams = [f"Team {i} (team{i})" for i in range(5)]
    expect(lines).to_have_text([*before, *[f"Team {i}" for i in range(5)]])
    for name in ("shop", "work"):
        make_list(page, name)
    page.reload()
    lists = edit_lines(page, "tasks")
    box = edit_lines(page, "spaces")
    expect(lists).to_be_hidden()                                            # one at a time
    expect(box.get_by_role("searchbox")).to_be_focused()
    expect(page.locator('.sidebar .module-link[data-module="wiki"]')).to_be_hidden()
    expect(box.locator(".nav-edit-row")).to_have_text([*before, "Shelf 3", *teams])
    expect(line_tick(box, "Journal (private)")).to_be_checked()
    assert lines_ticked(box) == [*before, *teams]
    line_tick(box, "Shelf 3 (private)").click()
    expect(line_tick(box, "Shelf 3 (private)")).to_be_checked()
    expect(box.locator(".nav-edit-handle")).to_have_count(11)
    with page.expect_response("**/api/pin-space-order"):
        drag_line(box, "Team 4 (team4)", "Team 0 (team0)")
    settle(page)
    drag_line(box, "Team 3 (team3)", "Papers", drop=False)                  # not into the other half
    assert lines_ticked(box) == [*before, "Shelf 3", teams[3], teams[4], *teams[:3]]
    page.keyboard.press("Escape")
    page.mouse.up()
    for name in (*[f"{name} (private)" for name in (*before, "Shelf 3")], teams[0]):
        line_tick(box, name).click()
    expect(box.locator(".nav-edit-handle")).to_have_count(4)
    page.keyboard.press("Escape")
    expect(lines).to_have_text(["Team 4", "Team 1", "Team 2", "Team 3"])
    expect(page.locator(".nav-more[data-of=more-spaces]")).to_have_text("7 more")
    expect(page.locator('.sidebar .module-link[data-module="private"]')).not_to_have_attribute("aria-haspopup", "menu")
    page.goto("/page/team0/index")
    expect(lines).to_have_text(["Team 4", "Team 1", "Team 2", "Team 3", "Team 0"])
    expect(lines.last).to_have_attribute("aria-current", "page")


def test_the_phones_private_tab_opens_the_menu(new_page, wiki, monkeypatch):
    with_private_spaces(wiki)
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1")})
    phone = new_page(**TOUCH_PHONE)
    phone.request.post("/login", form={"username": "alice", "password": "pw"})
    phone.goto("/page/main/index")
    menu = phone.locator('.spaces-menu[data-module="private"]')
    phone.locator(".action-buttons").get_by_role("link", name="Private").tap()
    expect(menu).to_be_visible()
    expect(menu.get_by_role("menuitem")).to_have_text(["Private", "Journal", "Papers"])
    m = box_of(menu)
    assert m["y"] >= 0 and m["y"] + m["height"] <= phone.viewport_size["height"] + 1   # a sheet, as the user menu
    menu.get_by_role("menuitem", name="Journal").tap()
    phone.wait_for_url(re.compile(r"/(page|edit)/~/alice/journal/index$"))     # its home, to make where it isn't yet


def test_a_list_is_made_in_a_private_space_by_new_list(page, wiki, monkeypatch):
    """New list… on the Tasks page offers alice's private spaces as
    "🔒 Journal: only you"; the list made there is pinned as
    "Journal / todo" with the lock, a second of its name is refused there
    (not checked against her own lists), and on its view the List field
    names it so and New list… in it and in Move to list… starts on the
    journal."""
    with_private_spaces(wiki)
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1")})
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    page.goto("/tasks")
    page.locator(".page-header-actions .page-menu-btn").click()
    page.locator("#list-new-btn").click()
    space = page.locator("#list-new-for")
    expect(space.locator("option[value='private:journal']")).to_have_text("🔒 Journal: only you")
    expect(space.locator("option[value='private:papers']")).to_have_text("🔒 Papers: only you")
    space.select_option("private:journal")
    page.locator("#list-new-input").fill("todo")
    page.locator("#list-new-submit").click()
    page.wait_for_url("**/tasks?list=private/journal/todo")
    pill = page.locator('.tasks-place[data-place="list:private/journal/todo"]')
    expect(pill.locator(".tasks-place-label")).to_have_text("Journal / todo")
    expect(pill.locator(".tasks-place-lock")).to_have_count(1)
    page.locator(".page-header-actions .page-menu-btn").click()
    page.locator("#list-new-btn").click()
    expect(space).to_have_value("private:journal")          # the view's space
    page.locator("#list-new-input").fill("Todo")
    page.locator("#list-new-submit").click()
    expect(page.locator("#list-new-dialog")).to_contain_text("There is a list #todo already")
    expect(space).to_have_value("private:journal")
    page.goto("/tasks?list=private/journal/todo&view=open")
    page.locator("#task-add-btn").click()
    modal = page.locator("#task-edit-modal")
    expect(modal.locator("#task-edit-list option:checked")).to_have_text("Journal / todo: only you")
    modal.locator("#task-edit-list").select_option(label="New list…")
    expect(page.locator("#new-list-for")).to_have_value("private:journal")
    # Move to list… of a task of the journal's list: New list… starts there too.
    assert page.request.post("/api/tasks", data={"title": "Entry", "list": "private/journal/todo"}).status == 201
    page.goto("/tasks?list=private/journal/todo&view=open")
    page.locator(".task-item").filter(has=page.get_by_text("Entry", exact=True)).locator(".task-title").click(button="right")
    page.get_by_role("menuitem", name="Move to list…").click()
    page.locator(".bulk-list-modal").get_by_role("button", name="New list…").click()
    expect(page.locator("#new-list-for")).to_have_value("private:journal")


# ── Make shared ──────────────────────────────────────────────────────────────

def test_make_shared_from_the_page_menu(alice, wiki):
    wiki.write("main/plans", "# Plans\n\nSee [[/~/alice/home/ideas]].\n")
    wiki.write(layout.own("alice", "ideas"), "# Ideas\n\nOne.\n")
    wiki.write(layout.own("alice", "diary"), "# Diary\n\nSee [[ideas]].\n")
    for space in (layout.MAIN, layout.own("alice")):
        wiki.git("add", "-A", space=space)
        wiki.git("commit", "-qm", "seed", space=space)
    alice.goto("/page/main/ideas")   # a shared page: no move offered, no lock
    alice.goto("/page/main/plans")
    alice.locator(".page-menu-btn").first.click()
    expect(alice.get_by_role("menuitem", name="Make shared…")).to_have_count(0)
    alice.goto("/page/~/alice/home/ideas")
    expect(alice.locator(".page-seen")).to_have_text(say.PRIVATE_PAGE)
    alice.locator(".page-menu-btn").first.click()
    expect(alice.get_by_role("menuitem", name="Make private…")).to_have_count(0)
    alice.get_by_role("menuitem", name="Make shared…").click()
    dialog = alice.locator("#page-privacy-dialog")
    expect(dialog).to_be_visible()
    expect(dialog).to_contain_text("ideas")
    expect(dialog).to_contain_text(say.gains(None, "everyone and admins", say.MAIN, say.sees("alice")))
    dialog.get_by_role("button", name="Cancel").click()
    expect(dialog).to_be_hidden()
    assert (wiki.root / layout.own("alice", "ideas.md")).exists()
    alice.locator(".page-menu-btn").first.click()
    alice.get_by_role("menuitem", name="Make shared…").click()
    dialog.get_by_role("button", name="Make shared").click()
    alice.wait_for_url("**/page/main/ideas")
    expect(alice.locator("h1 .lock")).to_have_count(0)
    # The links to it follow, on her private pages and on the shared one.
    assert "[[/main/ideas]]" in wiki.read("main/plans") and "[[/main/ideas]]" in wiki.read(layout.own("alice", "diary"))


def test_the_page_list_and_search_mark_private_pages(alice, wiki):
    wiki.write(layout.own("alice", "diary"), "# Diary\n\nzebracorn\n")
    wiki.write("main/ideas", "# Ideas\n\nzebracorn\n")
    alice.goto("/page/main/index")
    alice.keyboard.press("Control+p")
    items = alice.locator("#search-modal .page-list-item")
    expect(items.filter(has_text="Diary").locator(".lock")).to_be_visible()
    expect(items.filter(has_text="Ideas").locator(".lock")).to_have_count(0)
    alice.locator("#modal-filter").fill("zebracorn")
    cards = alice.locator("#search-modal .search-result-card")
    expect(cards.filter(has_text="Diary").locator(".result-meta svg[data-ic=private]")).to_be_visible()
    expect(cards.filter(has_text="Ideas").locator(".result-meta svg.ic")).to_have_count(0)


# ── [[ completion ────────────────────────────────────────────────────────────

def test_completion_offers_a_new_private_page_on_a_private_page(alice, wiki):
    wiki.write(layout.own("alice", "diary"), "# Diary\n\n")
    alice.goto("/edit/~/alice/home/diary")
    alice.keyboard.press("Control+End")
    alice.keyboard.type("See [[Garden beds")
    item = alice.locator(".wikilink-ac-item").first
    expect(item).to_have_text(re.compile(r"New private page: Garden beds"))
    alice.keyboard.press("Enter")
    page_editor(alice).expect_text(re.compile(r"See \[\[garden-beds\|Garden beds\]\]"))


def test_completion_offers_a_new_page_in_the_private_space_the_page_is_in(page, wiki, monkeypatch):
    """On a page of a private space of hers (its file, .zone/spaces/~alice/journal),
    `[[` offers the new page in that space's folder, not in her personal one."""
    (wiki.root / layout.private_space_file("alice", "journal")).parent.mkdir(parents=True, exist_ok=True)
    (wiki.root / layout.private_space_file("alice", "journal")).write_text("title = Journal\n")
    wiki.write(layout.private("alice", "journal", "diary"), "# Diary\n\n")
    alice = page
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1")})       # the server starts again, with the file
    alice.request.post("/login", form={"username": "alice", "password": "pw"})
    alice.goto("/edit/~/alice/journal/diary")
    alice.keyboard.press("Control+End")
    alice.keyboard.type("See [[Garden beds")
    expect(alice.locator(".wikilink-ac-item").first).to_have_text(re.compile(r"New private page: Garden beds"))
    alice.keyboard.press("Enter")
    page_editor(alice).expect_text(re.compile(r"See \[\[garden-beds\|Garden beds\]\]"))


def test_the_offer_comes_first_unless_the_name_is_an_existing_page(alice, wiki):
    wiki.write("main/garden", "# Garden\n")
    wiki.write("main/gardening", "# Gardening\n")
    wiki.write("main/old-plans", "# Old plans\n")
    wiki.write("main/plans", "# Plans\n")
    wiki.write(layout.own("alice", "diary"), "# Diary\n\n")
    alice.goto("/edit/~/alice/home/diary")
    alice.keyboard.press("Control+End")
    items = alice.locator(".wikilink-ac-item")
    # Partly typed: the offer first, so Enter makes the private page.
    alice.keyboard.type("[[gard")
    expect(items).to_have_text([re.compile("^New private page: gard"), re.compile("^New shared page: gard"), "main/garden", "main/gardening"])
    alice.keyboard.press("Enter")
    page_editor(alice).expect_text(re.compile(r"\[\[gard\|gard\]\]"))
    # A whole page name: that page first (even when others sort before it), the offer second.
    alice.keyboard.type(" [[plans")
    expect(items).to_have_text(["main/plans", re.compile("^New private page: plans"), "main/old-plans"])
    alice.keyboard.press("Enter")
    page_editor(alice).expect_text(re.compile(r"\[\[/main/plans\]\]"))


def test_a_shared_page_gets_no_offer(alice, wiki):
    wiki.write("main/notes", "# Notes\n\n")
    alice.goto("/edit/main/notes")
    alice.keyboard.press("Control+End")
    alice.keyboard.type("[[brandnew")
    expect(alice.locator(".wikilink-ac-item")).to_have_count(0)


# ── A link from a private page to a new shared page ──────────────────────────

@pytest.fixture()
def diary(alice, wiki):
    wiki.write(layout.own("alice", "diary"), "# Diary\n\nSee [[Garden]].\n")
    wiki.git("add", "-A", space=layout.own("alice"))
    wiki.git("commit", "-qm", "seed", space=layout.own("alice"))
    alice.goto("/page/~/alice/home/diary")
    return alice


def test_the_link_opens_the_private_pages_editor(diary):
    """Her own space: the new page is made there, not marked as shared, and
    its editor says so."""
    expect(diary.locator("a.wikilink-shared-new")).to_have_count(0)
    diary.locator("a.wikilink-missing", has_text="Garden").click()
    diary.wait_for_url("**/edit/~/alice/home/garden?on=**")
    expect(diary.locator("#space-new-banner")).to_contain_text("This new page will be in your private space")
    diary.keyboard.press("Control+End")
    diary.keyboard.type("beds")
    expect(diary.locator("#save-dot")).not_to_have_class("save-dot unsaved", timeout=5000)


def test_the_editors_preview_leads_to_the_private_page_too(alice, wiki):
    wiki.write(layout.own("alice", "diary"), "# Diary\n\n")
    alice.goto("/edit/~/alice/home/diary")
    alice.keyboard.press("Control+End")
    alice.keyboard.type("See [[Garden]]")
    expect(alice.locator("#editor-preview a.wikilink-missing")).to_have_attribute("href", re.compile(r"^/page/~/alice/home/garden\?on="))
    expect(alice.locator("#editor-preview a.wikilink-shared-new")).to_have_count(0)


# ── Private pages are not offered where the text is shared ───────────────────

def test_completion_lists_private_pages_only_on_private_pages(alice, wiki):
    wiki.write("main/secretplans", "# Shared\n")
    wiki.write(layout.own("alice", "secretdiary"), "# Diary\n\n")
    wiki.write("main/notes", "# Notes\n\n")
    items = alice.locator(".wikilink-ac-item")
    alice.goto("/edit/main/notes")
    alice.keyboard.press("Control+End")
    alice.keyboard.type("[[secret")
    expect(items).to_have_text(["main/secretplans"])
    alice.goto("/edit/~/alice/home/secretdiary")
    alice.keyboard.press("Control+End")
    alice.keyboard.type("[[secret")
    expect(items).to_have_text([re.compile("^New private page: secret"), re.compile("^New shared page: secret"),
                                layout.own("alice", "secretdiary"), "main/secretplans"])


def test_a_typed_link_from_a_shared_page_to_a_private_one_is_marked(alice, wiki):
    wiki.write(layout.own("alice", "diary"), "# Diary\n")
    wiki.write("main/notes", "# Notes\n\n")
    alice.goto("/edit/main/notes")
    alice.keyboard.press("Control+End")
    alice.keyboard.type("[[/~/alice/home/diary]]")
    link = alice.locator("#editor-preview a.wikilink-private")
    expect(link).to_have_attribute("title", "Links to a private page: others see plain text")


# ── The lines' labels ───────────────────────────────────────────────────────────

_PILL_LABEL_GAPS = """() => [...document.querySelectorAll('.module-switch :is(.module-link, .lists-rail-item)')].filter(a => a.getClientRects().length).map(a => {
  const r = a.getBoundingClientRect(), label = a.querySelector('.module-label, .lists-rail-name');
  const cs = getComputedStyle(label);
  const ctx = document.createElement('canvas').getContext('2d');
  ctx.font = `${cs.fontWeight} ${cs.fontSize} ${cs.fontFamily}`;
  const m = ctx.measureText('H');
  const range = document.createRange(); range.selectNodeContents(label.firstChild);
  const box = range.getClientRects()[0];
  // The baseline: the text's line box less the font's descent below it.
  const baseline = box.bottom - m.fontBoundingBoxDescent;
  return [label.textContent, baseline - m.actualBoundingBoxAscent - r.top, r.bottom - baseline];
})"""


def test_the_sidebars_labels_are_vertically_centred(alice):
    # Regression: padding tuned for Windows' Segoe UI (more below than above)
    # put Wiki, Private, Tasks and Notes high in their lines with other fonts.
    alice.goto("/page/main/index")
    rows = alice.evaluate(_PILL_LABEL_GAPS)
    assert [r[0] for r in rows][:3] == ["Notes", "Private", "Wiki"] and len(rows) > 3
    for label, above, below in rows:
        assert abs(above - below) <= 1.0, f"{label}: {above:.1f}px above vs {below:.1f}px below"
