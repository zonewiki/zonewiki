"""The "Report a problem" dialog (docs/spec/navigation.md, Reporting a
problem): what it shows is what is sent, and what was typed is lost only
once the report is on its way."""

import json

import pytest
from playwright.sync_api import expect

from conftest import TOUCH_PHONE, box_of
from tests import settings

PNG = b"\x89PNG\r\n\x1a\nrest"
MENU = '.module-menu:not(.spaces-menu)'


@pytest.fixture()
def reports(monkeypatch):
    """A wiki that takes reports, alice's address confirmed; before wiki."""
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "")})
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"role": "admin", "email": "alice@example.org"}})
    monkeypatch.setattr(settings, "ENV", {"ZONE_MAIL_SPOOL": "1", "ZONE_REPORT_TO": "help@example.org"})


def signed_in(page):
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    return page


def open_dialog(page):
    page.locator(".top-user:visible, .sidebar-user:visible").first.click()
    page.locator(MENU).get_by_role("menuitem", name="Report a problem…").click()
    dialog = page.get_by_role("dialog", name="Report a problem")
    expect(dialog).to_be_visible()
    return dialog


def mails(wiki):
    return [json.loads(f.read_text()) for f in sorted((wiki.root / ".zone" / "outbox").glob("*.json"))]


@pytest.mark.parametrize("context", [{}, TOUCH_PHONE], ids=["desktop", "phone"])
def test_what_it_shows_is_what_is_sent(reports, new_page, wiki, context):
    page = signed_in(new_page(**context))
    page.goto("/search?q=quokkaflute")
    # An error of a script's, which quotes a page's text and an address with a query.
    page.evaluate("""() => window.dispatchEvent(new ErrorEvent('error', {
        message: 'Unexpected token in "wombat words" at https://wiki.example.org/x?q=numbat', filename: location.origin + '/js/a.js?v=1', lineno: 7}))""")
    dialog = open_dialog(page)
    dialog.get_by_text("What gets sent").click()
    facts, browser = page.locator("#report-facts").inner_text(), page.locator("#report-browser").inner_text()
    assert "User: alice" in facts
    assert browser.startswith("Page: /search\n") and 'Unexpected token in "…" at /x (/js/a.js:7)' in browser
    assert not any(word in facts + browser for word in ("quokkaflute", "wombat", "numbat"))
    box = box_of(dialog)
    assert box["x"] >= 0 and box["x"] + box["width"] <= page.viewport_size["width"]
    assert box["y"] >= 0 and box["y"] + box["height"] <= page.viewport_size["height"]
    expect(dialog.get_by_label("Reply address")).to_have_value("alice@example.org")
    dialog.get_by_label("What went wrong?").fill("The search is empty")
    dialog.get_by_label("Screenshot").set_input_files({"name": "holiday.png", "mimeType": "image/png", "buffer": PNG})
    dialog.get_by_role("button", name="Send").click()
    expect(dialog.get_by_role("status")).to_have_text("Thank you, your report is on its way.")
    [mail] = mails(wiki)
    assert facts.strip() in mail["body"] and browser.strip() in mail["body"] and "The search is empty" in mail["body"]
    assert mail["reply_to"] == "alice@example.org" and mail["picture_type"] == "image/png" and "holiday" not in str(mail)
    # The next one starts empty.
    dialog.get_by_role("button", name="Close").click()
    dialog = open_dialog(page)
    expect(dialog.get_by_label("What went wrong?")).to_have_value("")
    expect(dialog.get_by_label("Reply address")).to_have_value("alice@example.org")


def test_a_report_that_was_not_sent_stays_typed(reports, new_page, wiki):
    page = signed_in(new_page())
    page.goto("/help")
    dialog = open_dialog(page)
    text, error = dialog.get_by_label("What went wrong?"), dialog.get_by_role("alert")
    text.fill("It broke")
    # Not a picture by its bytes, whatever its name says.
    dialog.get_by_label("Screenshot").set_input_files({"name": "a.png", "mimeType": "image/png", "buffer": b"<svg/>"})
    dialog.get_by_role("button", name="Send").click()
    expect(error).to_have_text("The picture has to be a PNG, JPEG or WebP file")
    dialog.get_by_label("Screenshot").set_input_files([])
    # The session ended: the answer is the login page, which is no "sent".
    page.context.clear_cookies()
    dialog.get_by_role("button", name="Send").click()
    expect(error).to_contain_text("signed out")
    # No answer at all.
    page.route("**/api/report", lambda r: r.abort())
    dialog.get_by_role("button", name="Send").click()
    expect(error).to_contain_text("didn’t answer")
    page.unroute("**/api/report")
    expect(text).to_have_value("It broke")
    expect(dialog.get_by_role("status")).to_be_hidden()
    assert mails(wiki) == []
    # Closed and opened again, it is still there, and goes once signed in.
    dialog.get_by_role("button", name="Cancel").click()
    signed_in(page)
    open_dialog(page)
    expect(text).to_have_value("It broke")
    dialog.get_by_role("button", name="Send").click()
    expect(dialog.get_by_role("status")).to_be_visible()
    assert len(mails(wiki)) == 1


def test_without_the_setting_the_menu_has_no_such_item(page, wiki):
    page.goto("/help")
    page.locator(".top-user:visible, .sidebar-user:visible").first.click()
    expect(page.locator(MENU).get_by_role("menuitem", name="Help")).to_be_visible()
    expect(page.locator(".menu-report, #report-dialog")).to_have_count(0)
