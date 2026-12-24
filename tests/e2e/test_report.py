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


def raise_errors(page):
    """Errors of scripts whose messages hold secret words, bare, quoted, in a
    query and as a line of a stack; what may be told of them is their names
    and places."""
    page.evaluate("""() => {
        const at = location.origin, words = `secret1 'secret2' "secret3" https://x.example/s?q=secret4`;
        const thrown = (error, file, lineno) => window.dispatchEvent(new ErrorEvent('error',
            {error, message: `${error?.name}: ${words}`, filename: at + file, lineno}));
        const rejected = reason => window.dispatchEvent(new PromiseRejectionEvent('unhandledrejection',
            {promise: Promise.resolve(), reason}));
        thrown(new TypeError(words), '/js/a.js?v=secret5', 7);
        const message = `${words}\\n    at f (${at}/secret6.js:1:1)`, parse = new SyntaxError(message);
        parse.stack = `SyntaxError: ${message}\\n    at JSON.parse (<anonymous>)\\n    at g (${at}/js/b.js?v=secret7:12:5)\\n    at h (${at}/js/z.js:1:1)`;
        rejected(parse);
        const named = new Error(words);
        named.name = 'secret8 words';
        named.stack = `g@${at}/js/c.js:3:1`;   // Firefox's and Safari's form
        rejected(named);
        rejected(words);
        thrown(null, '/welcome/secret9', 1);
    }""")


def mails(wiki):
    return [json.loads(f.read_text()) for f in sorted((wiki.root / ".zone" / "outbox").glob("*.json"))]


@pytest.mark.parametrize("context", [{}, TOUCH_PHONE], ids=["desktop", "phone"])
def test_what_it_shows_is_what_is_sent(reports, new_page, wiki, context):
    page = signed_in(new_page(**context))
    page.goto("/search?q=quokkaflute")
    raise_errors(page)
    dialog = open_dialog(page)
    dialog.get_by_text("What gets sent").click()
    facts, browser = page.locator("#report-facts").inner_text(), page.locator("#report-browser").inner_text()
    assert "User: alice" in facts
    assert browser.startswith("Page: /search\n") and browser.split("Errors on this page:\n")[1].split("\n") == [
        "  TypeError (/js/a.js:7)", "  SyntaxError (/js/b.js:12)", "  Error (/js/c.js:3)", "  Error", "  Error (/welcome/…:1)"]
    assert "quokkaflute" not in facts + browser
    expect(dialog.get_by_label("Screenshot")).to_have_accessible_description(
        "A photo is sent with all its file holds, often the place it was taken too.")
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
    assert "secret" not in facts + browser + mail["body"]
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


def test_closed_while_it_is_on_its_way(reports, new_page, wiki):
    page = signed_in(new_page())
    page.goto("/help")
    held = []
    page.route("**/api/report", lambda route: held.append(route))
    dialog = open_dialog(page)
    text, send = dialog.get_by_label("What went wrong?"), page.locator("#report-send")
    fields = [text, dialog.get_by_label("Reply address"), dialog.get_by_label("Screenshot"), send]

    def send_and_close(n):
        send.click()
        for field in fields:
            expect(field).to_be_disabled()
        dialog.get_by_role("button", name="Cancel").click()
        open_dialog(page)
        expect(send).to_have_text("Sending…")
        expect(text).to_be_disabled()
        expect(text).to_have_value("It broke")
        page.keyboard.press("Escape")
        expect(page.locator("#report-dialog")).to_be_hidden()
        assert len(held) == n

    # It fails while the dialog is closed: the next opening says so, once.
    text.fill("It broke")
    send_and_close(1)
    held[0].fulfill(status=502, body="No mail went out")
    expect(page.locator("#report-send")).to_have_text("Send")
    open_dialog(page)
    expect(dialog.get_by_role("alert")).to_have_text("No mail went out")
    dialog.get_by_role("button", name="Cancel").click()
    open_dialog(page)
    expect(page.locator("#report-error")).to_be_hidden()
    expect(text).to_have_value("It broke")
    # It goes out while the dialog is closed.
    send_and_close(2)
    held[1].continue_()
    expect(page.locator("#report-send")).to_have_text("Send")
    open_dialog(page)
    expect(dialog.get_by_role("status")).to_have_text("Thank you, your report is on its way.")
    dialog.get_by_role("button", name="Close").click()
    open_dialog(page)
    expect(dialog.get_by_role("status")).to_be_hidden()
    expect(text).to_have_value("")
    expect(text).to_be_enabled()
    assert len(mails(wiki)) == 1


def test_a_confirmation_links_token_is_left_out(reports, new_page, wiki):
    # A welcome link's page has no user menu: its token is in raise_errors.
    page = signed_in(new_page())
    page.goto("/email/confirm/tokentokentoken")
    dialog = open_dialog(page)
    dialog.get_by_text("What gets sent").click()
    assert page.locator("#report-browser").inner_text().startswith("Page: /email/confirm/…\n")
    dialog.get_by_label("What went wrong?").fill("The link is dead")
    dialog.get_by_role("button", name="Send").click()
    expect(dialog.get_by_role("status")).to_be_visible()
    [mail] = mails(wiki)
    assert "Page: /email/confirm/…\n" in mail["body"] and "token" not in mail["body"]


def test_without_the_setting_the_menu_has_no_such_item(page, wiki):
    page.goto("/help")
    page.locator(".top-user:visible, .sidebar-user:visible").first.click()
    expect(page.locator(MENU).get_by_role("menuitem", name="Help")).to_be_visible()
    expect(page.locator(".menu-report, #report-dialog")).to_have_count(0)
