"""Private pages in the browser (docs/spec/users.md): the Private and Notes
pills, the user menu (Sign out), Make private / Make shared in the page menu, and `[[`
completion offering a new page in your private folder."""

import re

import pytest
from playwright.sync_api import expect

from conftest import TOUCH_PHONE, box_of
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
    alice.goto("/page/index")
    btn = alice.locator(".top-user")
    menu = alice.locator(".module-menu")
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
    # The first item has the focus; it sits under the button.
    expect(menu.get_by_role("menuitem").first).to_be_focused()
    b, m = box_of(btn), box_of(menu)
    assert m["y"] >= b["y"] + b["height"] and abs(m["x"] - b["x"]) < 4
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
    alice.goto("/page/index")
    btn = alice.locator(".top-user")
    menu = alice.locator(".module-menu")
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
    alice.goto("/page/index")
    alice.locator(".top-user").click()
    alice.get_by_role("menuitem", name="Settings").click()
    alice.wait_for_url("**/assistant")
    tabs = alice.get_by_role("navigation", name="Settings").get_by_role("link")
    expect(tabs).to_have_text(["Assistant", "Password", "Groups", "Spaces"])
    expect(tabs.nth(0)).to_have_attribute("aria-current", "page")
    # The row is above the heading, inside the sheet.
    row, h1, sheet = box_of(alice.locator(".settings-tabs")), box_of(alice.locator("h1")), box_of(alice.locator(".sheet"))
    assert sheet["y"] < row["y"] and row["y"] + row["height"] <= h1["y"]
    tabs.nth(2).click()
    alice.wait_for_url("**/groups")
    expect(alice.locator("h1")).to_have_text("Groups")
    expect(tabs.nth(2)).to_have_attribute("aria-current", "page")
    tabs.nth(1).click()
    alice.wait_for_url("**/password")
    expect(alice.locator("h1")).to_have_text("Change your password")
    alice.go_back()
    alice.wait_for_url("**/groups")
    # On a phone's width the four tabs stay on one line, inside the page.
    alice.set_viewport_size({"width": 360, "height": 740})
    boxes = [box_of(tabs.nth(i)) for i in range(4)]
    assert len({round(b["y"]) for b in boxes}) == 1
    assert boxes[0]["x"] >= 0 and boxes[3]["x"] + boxes[3]["width"] <= 360
    assert alice.evaluate("document.documentElement.scrollWidth") <= 360


def test_the_menu_leads_to_connect_an_assistant(alice, wiki):
    """The token is made with the password, shown once, and revoked (/assistant)."""
    alice.goto("/page/index")
    alice.locator(".top-user").click()
    alice.get_by_role("menuitem", name="Settings").click()
    alice.wait_for_url("**/assistant")
    expect(alice.locator("h1")).to_have_text("Connect an assistant")
    expect(alice.get_by_role("button", name="Make a new token")).to_be_visible()   # she has one (t1)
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
    alice.goto("/page/index")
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
    alice.goto("/page/index")
    expect(alice.locator(".top-user")).to_have_count(1)   # still signed in


def test_pages_and_tools_are_a_pill_each(alice):
    # Wiki · Private (the pages), Tasks · Notes (the tools); a lock in
    # Private and in Notes, as only you see them.
    alice.goto("/page/index")
    groups = alice.locator(".breadcrumb .module-group")
    expect(groups).to_have_count(2)
    expect(groups.nth(0).locator(".module-label")).to_have_text(["Wiki", "Private"])
    expect(groups.nth(1).locator(".module-label")).to_have_text(["Tasks", "Notes"])
    links = alice.locator(".breadcrumb .module-link")
    for key in ("private", "notes"):
        expect(links.and_(alice.locator(f"[data-module={key}]")).locator(".module-lock")).to_be_visible()
    for key in ("wiki", "tasks"):
        expect(links.and_(alice.locator(f"[data-module={key}]")).locator(".module-lock")).to_have_count(0)
    g0, g1 = box_of(groups.nth(0)), box_of(groups.nth(1))
    assert g0["x"] + g0["width"] < g1["x"] and abs(g0["y"] - g1["y"]) < 1   # two pills in a row
    expect(alice.locator(".top-user")).not_to_have_attribute("aria-current", "page")
    alice.get_by_role("link", name="Private").click()
    alice.wait_for_url("**/page/spaces/~/alice/index")
    expect(alice.locator(".breadcrumb .module-link[data-module=private]")).to_have_attribute("aria-current", "page")
    expect(alice.locator("h1")).to_contain_text("Private")
    expect(alice.locator("h1 .lock")).to_be_visible()


def test_quicknote_pill_and_g_p_goes_home(alice):
    alice.goto("/page/index")
    alice.get_by_role("link", name="Notes").click()
    alice.wait_for_url("**/notes")
    expect(alice.locator(".breadcrumb .module-link[data-module=notes]")).to_have_attribute("aria-current", "page")
    alice.keyboard.press("g")
    alice.keyboard.press("p")
    alice.wait_for_url("**/page/spaces/~/alice/index")


def test_sign_out_is_in_the_menu_on_desktop(alice):
    alice.goto("/page/index")
    expect(alice.locator(".signout-form")).to_have_count(0)
    alice.locator(".top-user").click()
    alice.get_by_role("menuitem", name="Sign out").click()
    alice.wait_for_url("**/login**")


def test_the_trail_is_its_users_alone(alice, wiki):
    """The trail of visited pages is kept for the browser's tab: who signs
    in next in that tab doesn't get the pages the one before visited, not
    even their titles (a private page's here): neither in what is kept nor
    in the search dialog's Recently visited."""
    wiki.write(layout.own("alice", "diary"), "# Dear diary\n\nx\n")
    wiki.write("plans", "# Plans\n\nx\n")
    wiki.write("ideas", "# Ideas\n\nx\n")
    alice.goto("/page/spaces/~/alice/diary")
    alice.goto("/page/plans")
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
    alice.goto("/page/plans")
    alice.wait_for_function("JSON.parse(sessionStorage.getItem('zoneHistory') || '{}').who === 'bob'")
    assert "diary" not in alice.evaluate("JSON.stringify(sessionStorage)").lower()
    alice.goto("/page/ideas")
    alice.keyboard.press("Control+p")
    expect(alice.locator("#modal-page-list .page-list-visited a")).to_have_text(["Plans"])


def test_without_users_the_menu_is_at_the_top_right(page, wiki):
    """A wiki without users has no user menu, but the menu: three lines after
    Search open Connect an assistant, Set a login and Help."""
    page.goto("/page/index")
    expect(page.locator(".breadcrumb .module-link[data-module=notes]")).to_be_visible()
    btn = page.locator(".top-actions .top-menu")
    expect(btn).to_be_visible()
    expect(page.locator(".signout-form")).to_have_count(0)   # no Sign out without a login
    search, b = box_of(page.locator(".top-search")), box_of(btn)
    assert b["x"] >= search["x"] + search["width"] and abs(b["width"] - b["height"]) < 1
    menu = page.locator(".module-menu")
    expect(menu).to_be_hidden()
    btn.click()
    expect(menu).to_be_visible()
    expect(btn).to_have_attribute("aria-expanded", "true")
    expect(menu.locator('[role="menuitem"]')).to_have_text(["Changes", "Connect an assistant", "Set a login", "Help"])
    expect(menu.locator("hr.task-menu-sep")).to_have_count(2)   # no Sign out: no line before it
    page.keyboard.press("Escape")
    expect(menu).to_be_hidden()
    btn.click()
    menu.get_by_role("menuitem", name="Connect an assistant").click()
    page.wait_for_url("**/assistant")
    page.goto("/page/index")
    page.locator(".top-actions .top-menu").click()
    page.locator(".module-menu").get_by_role("menuitem", name="Set a login").click()
    page.wait_for_url("**/help/self-hosting#setting-a-login")
    expect(page.locator("#setting-a-login")).to_be_visible()


def test_the_menu_and_g_c_open_changes(page, wiki):
    page.goto("/page/index")
    page.locator(".top-actions .top-menu").click()
    page.locator(".module-menu").get_by_role("menuitem", name="Changes").click()
    page.wait_for_url("**/changes")
    page.goto("/page/index")
    page.keyboard.press("g"); page.keyboard.press("c")
    page.wait_for_url("**/changes")


def test_the_phone_has_private_and_quicknote_tabs(new_page, wiki, monkeypatch):
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1")})
    phone = new_page(**TOUCH_PHONE)
    phone.request.post("/login", form={"username": "alice", "password": "pw"})
    phone.goto("/page/index")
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
    # The user button is the desktop's, alone at the top right; Sign out is in its menu.
    expect(phone.locator(".top-user")).to_be_visible()
    expect(phone.locator(".top-search")).to_be_hidden()
    expect(phone.get_by_role("button", name="Sign out")).to_be_hidden()
    bar.get_by_role("link", name="Private").tap()
    phone.wait_for_url("**/page/spaces/~/alice/index")
    expect(bar.locator(".module-link[data-module=private]")).to_have_attribute("aria-current", "page")



def with_private_spaces(wiki):
    """alice's private spaces journal (with a page) and papers, by their
    files: written before the server starts with users, which reads them."""
    wiki.write(layout.own("alice", "journal/diary"), "# Diary\n\nDear diary.\n")
    (wiki.root / ".zone/spaces/~alice").mkdir(parents=True, exist_ok=True)
    (wiki.root / ".zone/spaces/~alice/journal").write_text("title = Journal\n")
    (wiki.root / ".zone/spaces/~alice/papers").write_text("title = Papers\n")


def test_the_private_pill_opens_a_menu_of_the_private_spaces(page, wiki, monkeypatch):
    """With a private space besides the personal one the Private pill opens
    a menu of them, Private first, then by title; a page of one is marked
    🔒 and its title, its crumb too, and is in Private. In sharing mode the
    pill is the link to /private alone."""
    with_private_spaces(wiki)
    alice = page
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1")})
    alice.request.post("/login", form={"username": "alice", "password": "pw"})
    alice.goto("/page/index")
    pill = alice.locator('.module-switch .module-link[data-module="private"]')
    menu = alice.locator('.spaces-menu[data-module="private"]')
    expect(pill).to_have_text("Private")
    expect(menu).to_be_hidden()
    pill.click()
    expect(menu).to_be_visible()
    expect(pill).to_have_attribute("aria-expanded", "true")
    expect(menu.get_by_role("menuitem")).to_have_text(["🔒 Private", "🔒 Journal", "🔒 Papers"])
    expect(menu.get_by_role("menuitem").first).to_be_focused()
    alice.keyboard.press("Escape")
    expect(menu).to_be_hidden()
    pill.click()
    menu.get_by_role("menuitem", name="🔒 Private").click()
    alice.wait_for_url("**/page/spaces/~/alice/index")
    alice.goto(f"/page/{layout.own('alice', 'journal/diary')}")
    expect(alice.locator("h1 .group-mark")).to_have_text("🔒 Journal")
    expect(alice.locator("h1 .group-mark")).to_have_attribute("href", f"/page/{layout.own('alice', 'journal/index')}")
    expect(alice.locator(".breadcrumb").get_by_role("link", name="🔒 Journal")).to_be_visible()
    expect(pill).to_have_attribute("aria-current", "page")
    alice.context.add_cookies([{"name": "zone-sharing", "value": "1", "url": alice.url}])
    alice.reload()
    expect(alice.locator(".spaces-menu")).to_have_count(0)
    expect(alice.locator("h1 .group-mark")).to_have_text("🔒 Journal")     # the page still shows its own space
    pill.click()
    alice.wait_for_url("**/page/spaces/~/alice/index")


def test_the_phones_private_tab_opens_the_menu(new_page, wiki, monkeypatch):
    with_private_spaces(wiki)
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1")})
    phone = new_page(**TOUCH_PHONE)
    phone.request.post("/login", form={"username": "alice", "password": "pw"})
    phone.goto("/page/index")
    menu = phone.locator('.spaces-menu[data-module="private"]')
    phone.locator(".action-buttons").get_by_role("link", name="Private").tap()
    expect(menu).to_be_visible()
    expect(menu.get_by_role("menuitem")).to_have_text(["🔒 Private", "🔒 Journal", "🔒 Papers"])
    m = box_of(menu)
    assert m["y"] >= 0 and m["y"] + m["height"] <= phone.viewport_size["height"] + 1   # a sheet, as the user menu
    menu.get_by_role("menuitem", name="🔒 Journal").tap()
    phone.wait_for_url(re.compile(r"/(page|edit)/spaces/~/alice/journal/index$"))     # its home, to make where it isn't yet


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
    page.locator(".page-header .page-menu-btn").click()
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
    page.locator(".page-header .page-menu-btn").click()
    page.locator("#list-new-btn").click()
    expect(space).to_have_value("private:journal")          # the view's space
    page.locator("#list-new-input").fill("Todo")
    page.locator("#list-new-submit").click()
    expect(page.locator("#list-new-dialog")).to_contain_text("There is a list #todo already")
    expect(space).to_have_value("private:journal")
    page.goto("/tasks?list=private/journal/todo&view=open")
    page.locator("#task-add-btn").click()
    modal = page.locator("#task-edit-modal")
    expect(modal.locator("#task-edit-list option:checked")).to_have_text("Journal / todo")
    modal.locator("#task-edit-list").select_option(label="New list…")
    expect(page.locator("#task-new-list-for")).to_have_value("private:journal")
    # Move to list… of a task of the journal's list: New list… starts there too.
    assert page.request.post("/api/tasks", data={"title": "Entry", "list": "private/journal/todo"}).status == 201
    page.goto("/tasks?list=private/journal/todo&view=open")
    page.locator(".task-item").filter(has=page.get_by_text("Entry", exact=True)).locator(".task-title").click(button="right")
    page.get_by_role("menuitem", name="Move to list…").click()
    page.locator(".bulk-list-modal").get_by_role("button", name="New list…").click()
    expect(page.locator("#bulk-list-for")).to_have_value("private:journal")


# ── Make shared ──────────────────────────────────────────────────────────────

def test_make_shared_from_the_page_menu(alice, wiki):
    wiki.write("plans", "# Plans\n\nSee [[spaces/~/alice/ideas]].\n")
    wiki.write(layout.own("alice", "ideas"), "# Ideas\n\nOne.\n")
    wiki.write(layout.own("alice", "diary"), "# Diary\n\nSee [[spaces/~/alice/ideas]].\n")
    wiki.git("add", "-A")
    wiki.git("commit", "-qm", "seed")
    alice.goto("/page/ideas")   # a shared page: no move offered, no lock
    alice.goto("/page/plans")
    alice.locator(".page-menu-btn").first.click()
    expect(alice.get_by_role("menuitem", name="Make shared…")).to_have_count(0)
    alice.goto("/page/spaces/~/alice/ideas")
    expect(alice.locator("h1 .lock")).to_be_visible()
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
    alice.wait_for_url("**/page/ideas")
    expect(alice.locator("h1 .lock")).to_have_count(0)
    # The links to it follow, on her private pages and on the shared one.
    assert "[[ideas]]" in wiki.read("plans") and "[[ideas]]" in wiki.read(layout.own("alice", "diary"))


def test_the_page_list_and_search_mark_private_pages(alice, wiki):
    wiki.write(layout.own("alice", "diary"), "# Diary\n\nzebracorn\n")
    wiki.write("ideas", "# Ideas\n\nzebracorn\n")
    alice.goto("/page/index")
    alice.keyboard.press("Control+p")
    items = alice.locator("#search-modal .page-list-item")
    expect(items.filter(has_text="Diary").locator(".lock")).to_be_visible()
    expect(items.filter(has_text="Ideas").locator(".lock")).to_have_count(0)
    alice.locator("#modal-filter").fill("zebracorn")
    cards = alice.locator("#search-modal .search-result-card")
    expect(cards.filter(has_text="Diary").locator(".result-meta")).to_contain_text("🔒")
    expect(cards.filter(has_text="Ideas").locator(".result-meta")).not_to_contain_text("🔒")


# ── [[ completion ────────────────────────────────────────────────────────────

def test_completion_offers_a_new_private_page_on_a_private_page(alice, wiki):
    wiki.write(layout.own("alice", "diary"), "# Diary\n\n")
    alice.goto("/edit/spaces/~/alice/diary")
    alice.keyboard.press("Control+End")
    alice.keyboard.type("See [[Garden beds")
    item = alice.locator(".wikilink-ac-item")
    expect(item).to_have_text(re.compile(r"New private page: Garden beds"))
    alice.keyboard.press("Enter")
    expect(alice.locator("#editor-textarea")).to_have_value(re.compile(r"See \[\[spaces/~/alice/garden-beds\|Garden beds\]\]"))


def test_completion_offers_a_new_page_in_the_private_space_the_page_is_in(page, wiki, monkeypatch):
    """On a page of a private space of hers (its file, .zone/spaces/~alice/journal),
    `[[` offers the new page in that space's folder, not in her personal one."""
    (wiki.root / ".zone/spaces/~alice").mkdir(parents=True, exist_ok=True)
    (wiki.root / ".zone/spaces/~alice/journal").write_text("title = Journal\n")
    wiki.write(layout.own("alice", "journal/diary"), "# Diary\n\n")
    alice = page
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1")})       # the server starts again, with the file
    alice.request.post("/login", form={"username": "alice", "password": "pw"})
    alice.goto("/edit/spaces/~/alice/journal/diary")
    alice.keyboard.press("Control+End")
    alice.keyboard.type("See [[Garden beds")
    expect(alice.locator(".wikilink-ac-item").first).to_have_text(re.compile(r"New private page: Garden beds"))
    alice.keyboard.press("Enter")
    expect(alice.locator("#editor-textarea")).to_have_value(re.compile(r"See \[\[spaces/~/alice/journal/garden-beds\|Garden beds\]\]"))


def test_the_offer_comes_first_unless_the_name_is_an_existing_page(alice, wiki):
    wiki.write("garden", "# Garden\n")
    wiki.write("gardening", "# Gardening\n")
    wiki.write("old-plans", "# Old plans\n")
    wiki.write("plans", "# Plans\n")
    wiki.write(layout.own("alice", "diary"), "# Diary\n\n")
    alice.goto("/edit/spaces/~/alice/diary")
    alice.keyboard.press("Control+End")
    items = alice.locator(".wikilink-ac-item")
    # Partly typed: the offer first, so Enter makes the private page.
    alice.keyboard.type("[[gard")
    expect(items).to_have_text([re.compile("^New private page: gard"), "garden", "gardening"])
    alice.keyboard.press("Enter")
    expect(alice.locator("#editor-textarea")).to_have_value(re.compile(r"\[\[spaces/~/alice/gard\|gard\]\]"))
    # A whole page name: that page first (even when others sort before it), the offer second.
    alice.keyboard.type(" [[plans")
    expect(items).to_have_text(["plans", re.compile("^New private page: plans"), "old-plans"])
    alice.keyboard.press("Enter")
    expect(alice.locator("#editor-textarea")).to_have_value(re.compile(r"\[\[plans\]\]"))


def test_a_shared_page_gets_no_offer(alice, wiki):
    wiki.write("notes", "# Notes\n\n")
    alice.goto("/edit/notes")
    alice.keyboard.press("Control+End")
    alice.keyboard.type("[[brandnew")
    expect(alice.locator(".wikilink-ac-item")).to_have_count(0)


# ── A link from a private page to a new shared page ──────────────────────────

@pytest.fixture()
def diary(alice, wiki):
    wiki.write(layout.own("alice", "diary"), "# Diary\n\nSee [[Garden]].\n")
    wiki.git("add", "-A")
    wiki.git("commit", "-qm", "seed")
    alice.goto("/page/spaces/~/alice/diary")
    return alice


def test_the_link_is_marked_and_opens_a_warning_editor(diary):
    link = diary.locator("a.wikilink-shared-new")
    expect(link).to_have_attribute("title", "Creates a shared page")
    assert "\U0001F310" in link.evaluate("el => getComputedStyle(el, '::after').content")
    link.click()
    diary.wait_for_url("**/edit/garden?from=private&on=**")
    banner = diary.locator("#shared-new-banner")
    expect(banner).to_contain_text("This new page is shared")
    expect(banner.get_by_role("button")).to_have_text(["Make it private", "Keep shared"])
    # Keep shared: the banner goes, the page stays shared.
    banner.get_by_role("button", name="Keep shared").click()
    expect(banner).to_have_count(0)
    diary.keyboard.press("Control+End")
    diary.keyboard.type("beds")
    expect(diary.locator("#save-dot")).not_to_have_class("save-dot unsaved", timeout=5000)


def test_the_editors_preview_marks_the_link_too(alice, wiki):
    wiki.write(layout.own("alice", "diary"), "# Diary\n\n")
    alice.goto("/edit/spaces/~/alice/diary")
    alice.keyboard.press("Control+End")
    alice.keyboard.type("See [[Garden]]")
    expect(alice.locator("#editor-preview a.wikilink-shared-new")).to_have_count(1)


# ── Private pages are not offered where the text is shared ───────────────────

def test_completion_lists_private_pages_only_on_private_pages(alice, wiki):
    wiki.write("secretplans", "# Shared\n")
    wiki.write(layout.own("alice", "secretdiary"), "# Diary\n\n")
    wiki.write("notes", "# Notes\n\n")
    items = alice.locator(".wikilink-ac-item")
    alice.goto("/edit/notes")
    alice.keyboard.press("Control+End")
    alice.keyboard.type("[[secret")
    expect(items).to_have_text(["secretplans"])
    alice.goto("/edit/spaces/~/alice/secretdiary")
    alice.keyboard.press("Control+End")
    alice.keyboard.type("[[secret")
    expect(items).to_have_text([re.compile("^New private page: secret"), "secretplans", layout.own("alice", "secretdiary")])


def test_a_typed_link_from_a_shared_page_to_a_private_one_is_marked(alice, wiki):
    wiki.write(layout.own("alice", "diary"), "# Diary\n")
    wiki.write("notes", "# Notes\n\n")
    alice.goto("/edit/notes")
    alice.keyboard.press("Control+End")
    alice.keyboard.type("[[spaces/~/alice/diary]]")
    link = alice.locator("#editor-preview a.wikilink-private")
    expect(link).to_have_attribute("title", "Links to a private page: others see plain text")


def test_without_users_private_is_an_ordinary_folder_for_completion(page, wiki):
    wiki.write(layout.space("diary"), "# Diary\n\n")
    wiki.write("notes", "# Notes\n\n")
    items = page.locator(".wikilink-ac-item")
    page.goto("/edit/notes")
    page.keyboard.press("Control+End")
    page.keyboard.type("[[dia")
    expect(items).to_have_text([layout.space("diary")])
    page.goto("/edit/spaces/diary")
    page.keyboard.press("Control+End")
    page.keyboard.type("[[note")
    expect(items).to_have_text(["notes"])   # no "New private page" offer


# ── The pills' labels ───────────────────────────────────────────────────────────

_PILL_LABEL_GAPS = """() => [...document.querySelectorAll('.module-switch .module-link')].map(a => {
  const r = a.getBoundingClientRect(), label = a.querySelector('.module-label');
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


def test_the_pills_labels_are_vertically_centred(alice):
    # Regression: padding tuned for Windows' Segoe UI (more below than above)
    # put Wiki, Private, Tasks and Notes high in their pills with other fonts.
    alice.goto("/page/index")
    rows = alice.evaluate(_PILL_LABEL_GAPS)
    assert [r[0] for r in rows] == ["Wiki", "Private", "Tasks", "Notes"]
    for label, above, below in rows:
        assert abs(above - below) <= 1.0, f"{label}: {above:.1f}px above vs {below:.1f}px below"
