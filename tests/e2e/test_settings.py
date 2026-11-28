"""The settings pages in the browser (Assistant, Password, Notifications,
Groups, Usage; docs/spec/routes.md, Settings): one look for all of them,
their tabs on a phone, a group's line, and the folded address form."""

import pytest
from playwright.sync_api import expect

from conftest import PHONE, TOUCH_PHONE, box_of
from tests import settings

TABS = ["/assistant", "/password", "/notifications", "/groups", "/usage"]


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
    link, green = page.locator(".sheet.settings > p a").first, page.locator(".admin-tabs [aria-current]")
    assert link.evaluate("e => getComputedStyle(e).color") == green.evaluate("e => getComputedStyle(e).borderBottomColor")   # the link colour, not the browser's blue


def test_the_tabs_scroll_on_a_phone(new_page, wiki, users):
    """Five tabs are wider than a phone: the row scrolls sideways, the page
    doesn't, and the open tab is in sight."""
    phone = sign_in(new_page(**TOUCH_PHONE))
    for tab in TABS:
        phone.goto(tab)
        assert phone.evaluate("document.documentElement.scrollWidth <= innerWidth"), tab
        box = box_of(phone.locator(".admin-tabs [aria-current]"))
        assert box["x"] >= 0 and box["x"] + box["width"] <= PHONE["width"], tab


def test_a_groups_buttons_are_on_its_line(page, wiki, users):
    """New list and Manage… stand at the end of the group's line, and stay
    where they are when Manage… unfolds under it."""
    sign_in(page).goto("/groups")
    row = page.locator("li[data-group=dev]")
    name, new, manage = (box_of(row.locator(sel)) for sel in (".group-name", ".group-new .btn", ".group-manage > summary"))
    for button in (new, manage):
        assert button["y"] < name["y"] + name["height"] and name["y"] < button["y"] + button["height"]
    assert name["x"] < new["x"] < manage["x"]
    row.locator(".group-manage > summary").click()
    expect(row.get_by_role("button", name="Rename")).to_be_visible()
    for sel, before in ((".group-new .btn", new), (".group-manage > summary", manage)):
        after = box_of(row.locator(sel))
        assert abs(after["x"] - before["x"]) <= 2 and abs(after["y"] - before["y"]) <= 2, sel
    row.locator(".group-manage > summary").click()
    expect(row.get_by_role("button", name="Rename")).to_be_hidden()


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
