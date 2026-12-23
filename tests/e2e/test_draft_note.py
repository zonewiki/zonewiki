"""Edits not saved yet (docs/spec/routes.md): a page whose text bob
auto-saved and didn't make a version says whose edits it is under its
title: bob reads his own with Continue editing and Save as a version,
alice reads his name with his changes a link away."""

from playwright.sync_api import expect

from conftest import PHONE
from editor_driver import page_editor
from tests import settings


def test_an_auto_saved_page_says_whose_edits(page, new_page, wiki, monkeypatch):
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1"), "bob": ("pw", "t2")})
    wiki.write("main/garden", "# Garden\n\nRoses.\n")
    wiki.git("add", "-A")
    wiki.git("commit", "-qm", "Garden")
    alice, bob = page, new_page()
    for pg, name in ((alice, "alice"), (bob, "bob")):
        pg.request.post("/login", form={"username": name, "password": "pw"})
    # bob's editor isn't told as open (Who else is editing): the note names
    # his edits, not him at them.
    bob.route("**/api/page-hash/main/**", lambda route: route.abort())
    bob.goto("/edit/main/garden")
    page_editor(bob).caret_after("Roses.")
    with bob.expect_response("**/api/save/main/garden") as saved:
        bob.keyboard.type(" And tulips.")
    assert saved.value.ok

    alice.goto("/page/main/garden")
    note = alice.locator(".page-meta-wrapper .page-draft")
    expect(note).to_have_text("— bob's edits, not saved yet · see changes")
    expect(note.get_by_role("link", name="see changes")).to_have_attribute("href", "/diff-uncommitted/main/garden")
    expect(alice.locator(".page-changed")).not_to_contain_text("uncommitted")

    bob.goto("/page/main/garden")
    own = bob.locator(".page-meta-wrapper .page-draft")
    expect(own).to_contain_text("Your edits, not saved yet")
    expect(own.get_by_role("link", name="Continue editing")).to_have_attribute("href", "/edit/main/garden")
    expect(own.get_by_role("button", name="Save as a version")).to_be_visible()

    # On a phone the row wraps within the screen: the page grows no wider.
    bob.set_viewport_size(PHONE)
    bob.goto("/page/main/garden")
    expect(own.get_by_role("button", name="Save as a version")).to_be_in_viewport()
    assert bob.evaluate("document.documentElement.scrollWidth") <= PHONE["width"]
