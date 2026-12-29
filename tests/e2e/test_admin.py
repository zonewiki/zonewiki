"""The admin page in the browser (docs/spec/users.md, Managing users):
a row's Manage…, Remove… asks in a dialog, your own row offers no Disable or
Remove, and the list fits its sheet."""

import re

import pytest
from playwright.sync_api import expect

from conftest import PHONE, TOUCH_PHONE, box_of, page_fits
from tests import settings
from tests.conftest import group_fields


@pytest.fixture()
def admin(page, wiki, monkeypatch):
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1"), "bob": ("pw", "t2")})
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"role": "admin"}})
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    page.goto("/admin/users")
    return page


def row_of(page, name):
    return page.locator(f'.users-list li[data-user="{name}"]')


def manage(row):
    """Open a row's Manage…."""
    row.locator(".user-manage > summary").click()
    return row.locator(".user-manage")


def test_the_list_fits_its_sheet(new_page, wiki, monkeypatch):
    """A row and what it unfolds are no wider than the sheet they are on, at
    a desktop's widths, with long names, groups and every kind of row."""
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
        manage(row_of(page, "carol-anne-fitzgerald"))
        expect(page.locator(".users-list .pick:visible")).to_have_count(1)
        sheet, table = box_of(page.locator(".sheet")), box_of(page.locator(".users-list"))
        assert table["x"] >= sheet["x"] and table["x"] + table["width"] <= sheet["x"] + sheet["width"], width
        for button in page.locator(".users-list .btn:visible").all():
            box = box_of(button)
            assert box["x"] + box["width"] <= sheet["x"] + sheet["width"], width
        assert page_fits(page), width
        page.context.close()


def test_a_row_is_a_name_a_role_and_groups_and_unfolds_the_rest(admin, wiki):
    """At rest a row has no field and one button; Manage… unfolds the fields
    and what is done to a user, each lasting step with its warning beside it."""
    for group in ("design", "dev"):
        admin.request.post("/groups", form={"name": group, "people": "bob"})
    admin.goto("/admin/users")
    bob = row_of(admin, "bob")
    expect(bob.locator(".group-who")).to_have_text(re.compile(r"^editor\s+design, dev$"))
    expect(bob.locator("input:visible, select:visible")).to_have_count(0)
    expect(bob.locator(".btn:visible")).to_have_text(["Manage…"])
    expect(bob.get_by_text("Has an MCP token")).to_be_hidden()
    opened = manage(bob)
    expect(opened.get_by_text("Has an MCP token")).to_be_visible()
    expect(opened.get_by_text("Whoever opens the reset link can sign in as bob")).to_be_visible()
    expect(opened.get_by_text("Disabled, they can't sign in")).to_be_visible()
    # What an admin may do is said while the role is admin.
    says = opened.get_by_text("An admin manages every user, group and space")
    expect(says).to_be_hidden()
    opened.get_by_label("Role", exact=True).select_option("admin")
    expect(says).to_be_visible()
    opened.get_by_role("button", name="Reset password").click()
    # The link is a line to copy.
    link = admin.locator(".copy-line", has=admin.locator(".users-link"))
    expect(link.locator("code")).to_contain_text("/welcome/")
    expect(link.get_by_role("button", name="Copy")).to_be_visible()


@pytest.mark.parametrize("scripts", [True, False])
def test_invite_user_opens_a_form_that_a_refusal_brings_back(new_page, wiki, monkeypatch, scripts):
    """Invite user at the heading, also by #new; refused, the form is open
    with why, the name and the role as sent. Made, the link is in sight."""
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1"), "bob": ("pw", "t2")})
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"role": "admin"}})
    page = new_page(java_script_enabled=scripts)
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    page.goto("/admin/users", ready=scripts, settled=scripts)
    form = page.locator("#new")
    expect(form).to_be_hidden()
    page.get_by_text("Invite user", exact=True).click()
    form.get_by_label("User name").fill("bob")
    form.get_by_label("Role", exact=True).select_option("viewer")
    form.get_by_role("button", name="Make an invite link").click()
    expect(page.get_by_role("alert")).to_contain_text("bob is a user already")
    expect(form).to_be_visible()
    expect(form.get_by_label("Role", exact=True)).to_have_value("viewer")
    form.get_by_label("User name").fill("erin")
    form.get_by_role("button", name="Make an invite link").click()
    expect(page.locator(".users-link")).to_contain_text("/welcome/")
    expect(page.locator(".users-link")).to_be_visible()
    expect(form).to_be_hidden()
    page.goto("/admin/users#new", ready=scripts, settled=scripts)
    expect(form).to_be_visible()


def test_a_roles_help_opens_beside_it(admin):
    opened = manage(row_of(admin, "bob"))
    text = opened.get_by_text("A viewer only reads")
    expect(text).to_be_hidden()
    opened.get_by_role("button", name="About Role").click()
    expect(text).to_be_visible()


def test_remove_asks_in_a_dialog(admin, wiki):
    dialog = admin.locator("#user-remove-dialog")
    manage(row_of(admin, "bob")).locator(".user-remove > summary").click()
    assert dialog.is_visible()
    assert "Remove bob from this wiki?" in dialog.inner_text()
    assert row_of(admin, "bob").locator(".user-remove").evaluate("d => d.open") is False
    dialog.locator("#user-remove-cancel").click()
    assert not dialog.is_visible()
    assert "[user bob]" in (wiki.root / ".zone" / "config").read_text()

    row_of(admin, "bob").locator(".user-remove > summary").click()
    dialog.get_by_role("button", name="Remove bob").click()
    admin.wait_for_url("**/admin/users?done=remove**")
    assert "Removed bob." in admin.inner_text("main")
    assert "[user bob]" not in (wiki.root / ".zone" / "config").read_text()


def test_your_own_row_has_no_disable_or_remove(admin):
    own = row_of(admin, "alice")
    expect(own).to_contain_text("(you)")
    expect(manage(own).locator(".group-remove .btn")).to_have_text(["Reset password"])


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


def test_a_role_and_groups_are_changed_in_a_row(admin, wiki):
    """Picking saves nothing by itself, Save does; the groups are pills, of
    the groups there are, and Enter with nothing typed saves them."""
    admin.request.post("/groups", form={"name": "dev", "people": ""})     # alice makes dev on Groups
    admin.goto("/admin/users")
    bob = manage(row_of(admin, "bob"))
    bob.locator("select").select_option("viewer")
    groups = bob.get_by_role("combobox", name="Groups of bob")
    groups.fill("de")
    expect(admin.locator(".wikilink-ac-item")).to_have_text(["dev"])
    groups.press("Enter")
    expect(bob.locator(".pick-pill")).to_have_attribute("data-name", "dev")
    bob.get_by_role("button", name="Take out dev").click()
    expect(bob.locator(".pick-pill")).to_have_count(0)
    saved = (wiki.root / ".zone" / "config").read_text().split("[user bob]")[1]
    assert "role" not in saved and "groups" not in saved
    groups.fill("dev")
    groups.press("Enter")
    groups.press("Enter")                                     # with nothing typed, Enter saves, as the button does
    admin.wait_for_url("**/admin/users?done=groups**")
    assert "groups = dev" in (wiki.root / ".zone" / "config").read_text().split("[user bob]")[1]
    bob = manage(row_of(admin, "bob"))
    # Taking them out of a group asks first.
    bob.get_by_role("button", name="Take out dev").click()
    bob.get_by_role("button", name="Save the groups of bob").click()
    expect(bob.locator(".user-groups-form [type=submit]")).to_have_text("Yes, take bob out of dev")
    bob.locator("select").select_option("viewer")
    bob.get_by_role("button", name="Save the role of bob").click()
    admin.wait_for_url("**/admin/users?done=role**")
    assert "role = viewer" in (wiki.root / ".zone" / "config").read_text()
    expect(row_of(admin, "bob").locator(".user-role")).to_have_text("viewer")


def test_a_phone_shows_a_user_in_two_lines(new_page, wiki, monkeypatch):
    """On a phone (docs/spec/users.md, The Users tab) Manage… is beside the
    name, the role and groups under them; open, the button stays there."""
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1"), "bob": ("pw", "t2"), "dave": ("pw", "")})
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"role": "admin"}, "dave": {"disabled": "yes"}})
    phone = new_page(**TOUCH_PHONE)
    phone.request.post("/login", form={"username": "alice", "password": "pw"})
    phone.request.post("/groups", form={"name": "dev", "people": "bob"})
    phone.request.post("/admin/users/invite", form={"name": "erin", "role": "editor"})
    phone.goto("/admin/users")
    row = row_of(phone, "bob")
    button = row.locator(".user-manage > summary")
    name, who, rest = box_of(row.locator(".group-name")), box_of(row.locator(".group-who")), box_of(button)
    assert rest["y"] < name["y"] + name["height"] and rest["x"] + rest["width"] > PHONE["width"] - 30
    assert who["y"] >= name["y"] + name["height"] and box_of(row)["height"] < 90
    expect(row.locator(".user-status")).to_have_count(0)                                        # Active isn't said
    dave = row_of(phone, "dave")
    expect(dave.locator(".user-status")).to_have_text("Disabled")
    enable = dave.get_by_role("button", name="Enable")
    before = box_of(enable)
    manage(dave)
    assert abs(box_of(enable)["x"] - before["x"]) < 1.5 and box_of(enable)["y"] == before["y"]
    manage(row)
    after = box_of(button)
    assert abs(after["x"] - rest["x"]) < 1.5 and after["y"] - box_of(row)["y"] < 14
    save = row.get_by_role("button", name="Save the role of bob")
    row.locator("select").select_option("viewer")
    assert box_of(save)["x"] + box_of(save)["width"] <= PHONE["width"]
    assert page_fits(phone)
    save.click()
    phone.wait_for_url("**/admin/users?done=role**")
    assert "role = viewer" in (wiki.root / ".zone" / "config").read_text()
    # An open link: Revoke beside the name, what it is and until when under it.
    link = phone.locator(".users-links tr", has_text="erin")
    who, revoke = box_of(link.locator(".user-name")), box_of(link.get_by_role("button", name="Revoke"))
    assert revoke["y"] < who["y"] + who["height"] and revoke["x"] > who["x"]
    assert link.locator(".link-until").evaluate("e => getComputedStyle(e, '::before').content") == '"Works until "'
    assert page_fits(phone)                 # nothing wider than the phone


@pytest.mark.parametrize("width", [320, 360, 390, 1000])
def test_a_rows_buttons_never_cover_each_other(new_page, wiki, monkeypatch, width):
    """Enable, Approve and Manage… of a user with a long name stay where
    they were as Manage… opens, inside the window and over nothing else, on
    a phone as on a wide screen."""
    long = "carol-anne-fitzgerald"
    monkeypatch.setattr(settings, "USERS", {n: ("pw", "") for n in ("alice", "dave", long, "pia", long + "-b")})
    monkeypatch.setattr(settings, "USER_SETTINGS", {
        "alice": {"role": "admin"}, "dave": {"disabled": "yes"}, long: {"disabled": "yes", "groups": "design, gardeners"},
        "pia": {"disabled": "yes", "pending": "yes"}, long + "-b": {"disabled": "yes", "pending": "yes", "groups": "design, gardeners"}})
    page = new_page(viewport={"width": width, "height": 800})
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    page.goto("/admin/users")

    def boxes(row):
        parts = [row.locator(".user-id"), row.locator(".user-manage > summary"), row.locator(".group-new button"),
                 *row.locator(".group-who > span").all()]
        return [box_of(p) for p in parts]

    def check(row, what):
        found, top = boxes(row), box_of(row)["y"]
        for i, a in enumerate(found):
            assert a["x"] >= 0 and a["x"] + a["width"] <= width, (what, i)
            for j, b in enumerate(found[:i]):
                apart = a["x"] >= b["x"] + b["width"] - .5 or b["x"] >= a["x"] + a["width"] - .5 \
                    or a["y"] >= b["y"] + b["height"] - .5 or b["y"] >= a["y"] + a["height"] - .5
                assert apart, (what, i, j)
        return [(b["x"], b["y"] - top) for b in found]

    for name in ("dave", long, "pia", long + "-b"):
        row = row_of(page, name)
        closed = check(row, f"{name} closed")
        manage(row)
        opened = check(row, f"{name} open")
        for was, now in zip(closed[:3], opened[:3], strict=True):
            assert abs(was[0] - now[0]) < 1.5 and abs(was[1] - now[1]) < 1.5, name
        row.get_by_role("button", name=re.compile("Enable|Approve")).click(trial=True)     # nothing is over it
        row.locator(".user-manage > summary").click()                                      # and Manage… closes again
        expect(row.locator(".user-manage")).not_to_have_attribute("open", "")
    assert page_fits(page)


def remove_group(admin, group):
    """The group removed in another tab."""
    path = f"/groups/{group}/remove"
    assert admin.request.post(path, form=group_fields(admin.request.get("/groups").text(), path)).ok


def test_a_refused_save_opens_its_row_at_the_field(admin):
    """Groups refused (dev was removed meanwhile): bob's row is open, why in
    it, and the field that takes groups has what was chosen and the focus."""
    admin.request.post("/groups", form={"name": "dev", "people": ""})
    admin.goto("/admin/users")
    bob = manage(row_of(admin, "bob"))
    bob.get_by_role("combobox", name="Groups of bob").fill("dev ")
    expect(bob.locator(".pick-pill")).to_have_attribute("data-name", "dev")
    remove_group(admin, "dev")
    bob.get_by_role("button", name="Save the groups of bob").click()
    expect(bob.locator(".users-error")).to_contain_text("dev")
    expect(admin.locator(".users-error:visible")).to_have_count(1)
    expect(bob.locator(".pick-pill")).to_have_attribute("data-name", "dev")
    expect(bob.locator(".pick-input")).to_be_focused()
    expect(bob.locator(".pick-input")).to_be_in_viewport()


def test_after_a_refused_save_the_question_names_what_is_lost(admin, wiki):
    """bob is in design and dev; design and a group gone meanwhile are
    refused. Without the gone one, Save asks about dev, which he does lose,
    and not about the gone one, which he was never in."""
    for group in ("design", "dev"):
        admin.request.post("/groups", form={"name": group, "people": "bob"})
    admin.request.post("/groups", form={"name": "gone", "people": ""})
    admin.goto("/admin/users")
    bob = manage(row_of(admin, "bob"))
    bob.get_by_role("combobox", name="Groups of bob").fill("gone ")
    bob.get_by_role("button", name="Take out dev").click()
    save = bob.locator(".user-groups-form [type=submit]")
    remove_group(admin, "gone")
    save.click()
    expect(save).to_have_text("Yes, take bob out of dev")
    save.click()
    expect(bob.locator(".users-error")).to_contain_text("gone")
    bob.get_by_role("button", name="Take out gone").click()
    save.click()
    expect(save).to_have_text("Yes, take bob out of dev")
    assert "groups = design, dev" in (wiki.root / ".zone" / "config").read_text()
    save.click()
    admin.wait_for_url("**/admin/users?done=groups**")
    assert "groups = design\n" in (wiki.root / ".zone" / "config").read_text().split("[user bob]")[1]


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
    field, mine = page.get_by_label("Timezone", exact=True), page.locator("[data-browser-zone]")
    expect(field).to_have_value("")
    expect(mine).to_have_text("Use this browser's: Pacific/Auckland")
    mine.click()
    expect(field).to_have_value("Pacific/Auckland")
    expect(mine).to_be_hidden()
    page.locator(".timezone-form").get_by_role("button", name="Save").click()
    expect(page.get_by_role("status")).to_have_text("The wiki's timezone is Pacific/Auckland now.")
    expect(page.locator(".wiki-time")).to_contain_text("(Pacific/Auckland)")
    expect(page.locator("[data-browser-zone]")).to_be_hidden()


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
    assert page_fits(phone)
