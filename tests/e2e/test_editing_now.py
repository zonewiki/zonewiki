"""Who else is editing (docs/spec/editor.md): an open editor says in its
file row who else has the page's editor open, and on which section; the
page's view says "bob is editing now" while bob's draft is open in his
editor."""

from playwright.sync_api import expect

from editor_driver import page_editor
from tests import settings


def test_editors_say_who_else_is_editing(page, new_page, wiki, monkeypatch):
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1"), "bob": ("pw", "t2")})
    wiki.write("garden", "# Garden\n\nRoses.\n\n## Setup\n\nBeds.\n")
    wiki.git("add", "-A")
    wiki.git("commit", "-qm", "Garden")
    alice, bob = page, new_page()
    for pg, name in ((alice, "alice"), (bob, "bob")):
        pg.request.post("/login", form={"username": name, "password": "pw"})

    bob.goto("/edit/garden?section=1")
    page_editor(bob).expect_text("## Setup\n\nBeds.")
    expect(bob.locator("#editing-note")).to_be_hidden()
    # A section's editor: its file row holds the note alone, so isn't seen.
    expect(bob.locator(".page-file-row")).to_be_hidden()
    alice.goto("/edit/garden")
    # In the file row, beside "Changed …", not over the text.
    expect(alice.locator(".page-file-row #editing-note")).to_have_text("bob is editing ‘Setup’")

    # bob's editor asks again once he is at it: alice edits the whole page.
    with bob.expect_response("**/api/page-hash/**", timeout=8000):
        bob.mouse.move(3, 3)
        bob.mouse.move(9, 9)
    expect(bob.locator("#editing-note")).to_have_text("alice is also editing")
    expect(bob.locator(".page-file-row")).to_be_visible()  # the note shows its row

    page_editor(bob).caret_after("Beds.")
    with bob.expect_response("**/api/save/garden") as saved:
        bob.keyboard.type(" And tulips.")
    assert saved.value.ok

    # alice leaves her editor for the page: bob's draft, bob still at it.
    alice.goto("/page/garden")
    note = alice.locator(".page-file-row .page-draft")
    expect(note).to_have_text("— bob is editing now · see changes")
    expect(note.get_by_role("link", name="see changes")).to_have_attribute("href", "/diff-uncommitted/garden")
