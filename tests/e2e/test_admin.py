"""The admin page in the browser (docs/spec/users.md, Managing users):
a row's ⋯ menu, Remove… asks in a dialog, your own row offers no Disable or
Remove, and the list fits its sheet."""

import re

import pytest
from playwright.sync_api import expect

from conftest import PHONE, TOUCH_PHONE, box_of
from tests import settings


@pytest.fixture()
def admin(page, wiki, monkeypatch):
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1"), "bob": ("pw", "t2")})
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"role": "admin"}})
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    page.goto("/admin/users")
    return page


def more(row):
    """Open a row's ⋯ menu."""
    row.locator(".user-more > summary").click()
    return row.locator(".user-more-menu")


def test_the_list_fits_its_sheet(new_page, wiki, monkeypatch):
    """The users' table is no wider than the sheet it is on, at a desktop's
    widths, with long names, groups and every kind of row: the last column
    stuck out of it once."""
    names = ["alice", "bob", "carol-anne-fitzgerald", "dave", "erin"]
    monkeypatch.setattr(settings, "USERS", {n: ("pw", "") for n in names})
    monkeypatch.setattr(settings, "USER_SETTINGS", {
        "alice": {"role": "admin", "email": "alice@example.com"},
        "carol-anne-fitzgerald": {"role": "viewer"},
        "dave": {"disabled": "yes"}, "erin": {"disabled": "yes", "pending": "yes"}})
    for width in (700, 761, 1000, 1280, 1600):
        page = new_page(viewport={"width": width, "height": 800})
        page.request.post("/login", form={"username": "alice", "password": "pw"})
        for group in ("design", "dev", "hiring"):
            page.request.post("/groups", form={"name": group, "people": "carol-anne-fitzgerald"})
        page.goto("/admin/users")
        expect(page.locator(".users-list .pick").first).to_be_visible()
        sheet, table = box_of(page.locator(".sheet")), box_of(page.locator(".users-list"))
        assert table["x"] >= sheet["x"] and table["x"] + table["width"] <= sheet["x"] + sheet["width"], width
        for button in page.locator(".users-list .user-actions > *").all():
            box = box_of(button)
            assert box["x"] + box["width"] <= sheet["x"] + sheet["width"], width
        assert page.evaluate("document.documentElement.scrollWidth <= innerWidth"), width
        page.context.close()


def test_a_rows_menu_holds_what_is_done_now_and_then(admin, wiki):
    """Disable, Reset password and Remove… are in the row's ⋯ menu: one menu
    open at a time, closed by Escape and by a click elsewhere."""
    bob, own = admin.locator("tr", has_text="bob"), admin.locator("tr", has_text="(you)")
    expect(bob.get_by_role("button", name="Reset password")).to_be_hidden()
    menu = more(bob)
    expect(menu.locator(".user-more-item")).to_have_text(["Disable", "Reset password", "Remove…"])
    more(own)
    expect(menu).to_be_hidden()                                # the other row's closed it
    expect(own.locator(".user-more-menu")).to_be_visible()
    admin.keyboard.press("Escape")
    expect(own.locator(".user-more-menu")).to_be_hidden()
    expect(own.locator(".user-more > summary")).to_be_focused()
    more(bob)
    admin.locator("h1").click()
    expect(menu).to_be_hidden()
    more(bob).get_by_role("button", name="Reset password").click()
    # The link is a line to copy.
    link = admin.locator(".copy-line", has=admin.locator(".users-link"))
    expect(link.locator("code")).to_contain_text("/welcome/")
    expect(link.get_by_role("button", name="Copy")).to_be_visible()


def test_remove_asks_in_a_dialog(admin, wiki):
    dialog = admin.locator("#user-remove-dialog")
    more(admin.locator("tr", has_text="bob")).locator(".user-remove > summary").click()
    assert dialog.is_visible()
    assert "Remove bob from this wiki?" in dialog.inner_text()
    assert admin.locator("tr", has_text="bob").locator(".user-remove").evaluate("d => d.open") is False
    assert admin.locator("tr", has_text="bob").locator(".user-more").evaluate("d => d.open") is False
    dialog.locator("#user-remove-cancel").click()
    assert not dialog.is_visible()
    assert "[user bob]" in (wiki.root / ".zone" / "config").read_text()

    more(admin.locator("tr", has_text="bob")).locator(".user-remove > summary").click()
    dialog.get_by_role("button", name="Remove bob").click()
    admin.wait_for_url("**/admin/users?done=remove**")
    assert "Removed bob." in admin.inner_text("main")
    assert "[user bob]" not in (wiki.root / ".zone" / "config").read_text()


def test_your_own_row_has_no_disable_or_remove(admin):
    own = admin.locator("tr", has_text="(you)")
    expect(more(own).locator(".user-more-item")).to_have_text(["Reset password"])


def test_a_reset_link_works_in_a_browser(admin, wiki):
    """The welcome page's form is sent by a browser, with its Origin (docs/spec/users.md)."""
    body = admin.request.post("/admin/users/bob/reset").text()
    link = re.search(r"(/welcome/[0-9a-f]{64})</code>", body).group(1)
    admin.request.post("/logout")
    admin.goto(link)
    admin.locator("input[name=password]").fill("a new password")
    admin.locator("input[name=again]").fill("a new password")
    admin.get_by_role("button", name="Set the password").click()
    expect(admin.locator(".top-user")).to_have_attribute("title", "bob")


def test_save_shows_once_a_field_is_edited(admin, wiki):
    """An untouched row has no buttons beside its role and its groups; an
    edit shows the one beside it, and taking the edit back hides it again.
    The groups are pills, of the groups there are."""
    admin.request.post("/groups", form={"name": "dev", "people": ""})     # alice makes dev on Groups
    admin.goto("/admin/users")
    row = admin.locator("tr", has_text="bob")
    change, set_ = row.locator('button[aria-label="Save the role of bob"]'), row.locator('button[aria-label="Save the groups of bob"]')
    expect(change).to_have_text("Save")
    expect(set_).to_have_text("Save")
    expect(change).to_be_hidden()
    expect(set_).to_be_hidden()
    before = box_of(row)
    row.locator("select").select_option("viewer")
    expect(change).to_be_visible()
    expect(set_).to_be_hidden()
    assert box_of(row) == before                      # the button had its place: nothing moves
    assert "role" not in (wiki.root / ".zone" / "config").read_text().split("[user bob]")[1]   # picking saved nothing
    row.locator("select").select_option("editor")
    expect(change).to_be_hidden()
    groups = row.get_by_role("combobox", name="Groups of bob")
    groups.fill("de")
    expect(row.locator(".pick-option")).to_have_text(["dev"])
    groups.press("Enter")
    expect(row.locator(".pick-pill")).to_have_attribute("data-name", "dev")
    expect(set_).to_be_visible()
    row.get_by_role("button", name="Take out dev").click()
    expect(row.locator(".pick-pill")).to_have_count(0)
    expect(set_).to_be_hidden()
    groups.fill("dev")
    groups.press("Enter")
    expect(set_).to_be_visible()
    groups.press("Enter")                                     # with nothing typed, Enter saves, as the button does
    admin.wait_for_url("**/admin/users?done=groups**")
    assert "groups = dev" in (wiki.root / ".zone" / "config").read_text().split("[user bob]")[1]
    row = admin.locator("tr", has_text="bob").first
    expect(row.locator('button[aria-label="Save the groups of bob"]')).to_be_hidden()
    row.locator("select").select_option("viewer")
    row.locator('button[aria-label="Save the role of bob"]').click()
    admin.wait_for_url("**/admin/users?done=role**")
    assert "role = viewer" in (wiki.root / ".zone" / "config").read_text()
    # Groups are made and changed on Groups, which the page links to.
    expect(admin.get_by_role("button", name="Make a group of groups")).to_have_count(0)
    admin.locator('.sheet a[href="/groups"]').click()
    admin.wait_for_url("**/groups")
    admin.locator(".settings-new > summary").click()
    expect(admin.get_by_role("button", name="Make a group of groups")).to_be_visible()


def test_a_phone_shows_a_user_in_a_few_lines(new_page, wiki, monkeypatch):
    """On a phone a user is a short card (docs/spec/users.md, The Users tab):
    the role and the ⋯ menu beside the name, the groups on one line under
    them, no "Active", and a Save only once there is something to save."""
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1"), "bob": ("pw", "t2"), "dave": ("pw", "")})
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"role": "admin"}, "dave": {"disabled": "yes"}})
    phone = new_page(**TOUCH_PHONE)
    phone.request.post("/login", form={"username": "alice", "password": "pw"})
    phone.request.post("/groups", form={"name": "dev", "people": "bob"})
    phone.request.post("/admin/users/invite", form={"name": "erin", "role": "editor"})
    phone.goto("/admin/users")
    row = phone.locator(".users-list tr", has_text="bob")
    name, role, groups = box_of(row.locator(".user-name")), box_of(row.locator("select")), box_of(row.locator(".pick"))
    actions = box_of(row.locator(".user-actions"))
    assert role["y"] < name["y"] + name["height"] and name["y"] < role["y"] + role["height"]   # one line
    assert actions["x"] + actions["width"] > PHONE["width"] - 30                                # the ⋯ menu at the right end
    assert role["x"] + role["width"] <= actions["x"] and actions["y"] < name["y"] + name["height"]   # the role before it, on the line
    assert groups["y"] >= role["y"] + role["height"] and groups["width"] > 250                  # the groups under them, wide
    assert groups["y"] + groups["height"] - name["y"] < 110                                     # two lines, not five
    expect(row.locator(".user-status")).to_have_count(0)                                        # Active isn't said
    menu = more(row)
    assert box_of(menu)["x"] >= 0 and box_of(menu)["x"] + box_of(menu)["width"] <= PHONE["width"]
    phone.keyboard.press("Escape")
    off = phone.locator(".users-list tr", has_text="dave").locator(".user-status")
    expect(off).to_have_text("Disabled")
    expect(off).to_be_visible()
    # A Save takes no room until there is something to save, then saves.
    save = row.locator('button[aria-label="Save the role of bob"]')
    expect(save).to_be_hidden()
    row.locator("select").select_option("viewer")
    expect(save).to_be_visible()
    assert box_of(save)["x"] + box_of(save)["width"] <= PHONE["width"]
    save.click()
    phone.wait_for_url("**/admin/users?done=role**")
    assert "role = viewer" in (wiki.root / ".zone" / "config").read_text()
    # An open link: Revoke beside the name, what it is and until when under it.
    link = phone.locator(".users-links tr", has_text="erin")
    who, revoke = box_of(link.locator(".user-name")), box_of(link.get_by_role("button", name="Revoke"))
    assert revoke["y"] < who["y"] + who["height"] and revoke["x"] > who["x"]
    assert link.locator(".link-until").evaluate("e => getComputedStyle(e, '::before').content") == '"Works until "'
    assert phone.evaluate("document.documentElement.scrollWidth <= innerWidth")                 # nothing wider than the phone


def test_the_wiki_tab_takes_this_browsers_timezone(new_page, wiki, monkeypatch):
    """Admin, Wiki: the button names the browser's own timezone and fills the
    field with it; Save sets it, the page says the wiki's time there, and
    the button is gone once the field says the same."""
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1")})
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"role": "admin"}})
    page = new_page(timezone_id="Pacific/Auckland")
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    page.goto("/admin/users")
    page.get_by_role("link", name="Wiki", exact=True).click()
    expect(page.locator(".wiki-time")).to_contain_text("no timezone is set")
    field, mine = page.get_by_label("Timezone"), page.locator("[data-browser-zone]")
    expect(field).to_have_value("")
    expect(mine).to_have_text("Use this browser's: Pacific/Auckland")
    mine.click()
    expect(field).to_have_value("Pacific/Auckland")
    expect(mine).to_be_hidden()
    page.locator(".timezone-form").get_by_role("button", name="Save").click()
    expect(page.get_by_role("status")).to_have_text("The wiki's timezone is Pacific/Auckland now.")
    expect(page.locator(".wiki-time")).to_contain_text("(Pacific/Auckland)")
    expect(page.locator("[data-browser-zone]")).to_be_hidden()


def test_the_list_at_rest_is_names_roles_and_groups(admin, wiki):
    """Invite someone stands above the list. A row's Groups box has no frame
    until the pointer is on the row or the focus in it, and two groups stand
    on one line: their Save takes no room until there is something to save."""
    for group in ("design", "dev"):
        admin.request.post("/groups", form={"name": group, "people": "bob"})
    admin.goto("/admin/users")
    invite, table = box_of(admin.locator(".users-invite-box")), box_of(admin.locator(".users-list"))
    assert invite["y"] + invite["height"] <= table["y"]
    row = admin.locator(".users-list tr", has_text="bob")
    pick, pills = row.locator(".pick"), row.locator(".pick-pill")
    expect(pills).to_have_count(2)
    assert len({round(box_of(pill)["y"]) for pill in pills.all()}) == 1
    assert box_of(pick)["height"] < 2 * box_of(pills.first)["height"]
    admin.mouse.move(0, 0)
    border, none = "e => getComputedStyle(e).borderTopColor", "rgba(0, 0, 0, 0)"
    expect(pick).to_have_css("border-top-color", none)
    row.hover()
    assert pick.evaluate(border) != none
    admin.mouse.move(0, 0)
    row.get_by_role("combobox", name="Groups of bob").focus()
    assert pick.evaluate(border) != none                        # the focus shows it too


def test_a_wiki_setting_is_its_field_with_save_beside_it(new_page, wiki, monkeypatch):
    """Admin, Wiki: the checkbox stands before its words on their line (it
    stood above them, at the far end), a select looks as a field does, and
    Save stands beside its field at the field's height; on a phone under it."""
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1")})
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"role": "admin"}})
    page = new_page()
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    page.goto("/admin/wiki")
    label = page.locator(".listed-spaces-form label")
    box, words = box_of(label.locator("input")), box_of(label)
    assert box["x"] == words["x"] and words["height"] < 2 * box["height"]
    assert box["y"] >= words["y"] and box["y"] + box["height"] <= words["y"] + words["height"]
    looks = set()
    for form, name in ((".timezone-form", "input[name=timezone]"), (".editor-default-form", "select")):
        field, save = page.locator(form).locator(name), page.locator(form).get_by_role("button", name="Save")
        f, b = box_of(field), box_of(save)
        assert b["x"] >= f["x"] + f["width"] and abs(b["y"] - f["y"]) < 1 and abs(b["height"] - f["height"]) < 1, form
        looks.add(field.evaluate(
            "e => { const s = getComputedStyle(e); return [s.fontFamily, s.fontSize, s.borderTopColor, s.borderRadius].join() }"))
    assert len(looks) == 1
    phone = new_page(viewport=PHONE)
    phone.request.post("/login", form={"username": "alice", "password": "pw"})
    phone.goto("/admin/wiki")
    form = phone.locator(".editor-default-form")
    f, b = box_of(form.locator("select")), box_of(form.get_by_role("button", name="Save"))
    assert b["y"] >= f["y"] + f["height"]
    assert phone.evaluate("document.documentElement.scrollWidth <= innerWidth")
