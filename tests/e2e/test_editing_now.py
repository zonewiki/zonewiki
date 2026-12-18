"""Who else is editing (docs/spec/editor.md): an open editor says in its
file row who else has the page's editor open, and on which section; the
page's view says "bob is editing now" while bob's draft is open in his
editor."""

import time

from playwright.sync_api import expect

from editor_driver import page_editor
from tests import layout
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


def place_poll(pg) -> str:
    """pg's editor asks again (it does once it is used): the question's URL."""
    with pg.expect_response("**/api/page-hash/**", timeout=8000) as asked:
        pg.mouse.move(3, 3)
        pg.mouse.move(9, 9)
    assert asked.value.ok
    return asked.value.request.url


def test_a_pill_shows_the_line_the_other_editor_is_in(page, new_page, wiki, monkeypatch):
    """Where the others are (docs/spec/editor.md): bob's name in a pill
    beside the line his caret is in, in alice's markdown editor, after his
    question and hers; it follows his caret, stays on its line while alice
    types above it, and goes when he leaves. It touches nothing of alice's
    field. A reader who may not write the page gets no line and no pill."""
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1"), "bob": ("pw", "t2"), "carol": ("pw", "t3")})
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"groups": "crew"}, "bob": {"groups": "crew"}})
    wiki.write("garden", "# Garden\n\nRoses.\n\nTulips.\n\nDaisies.\n")
    wiki.git("add", "-A")
    wiki.git("commit", "-qm", "Garden")
    path = wiki.root / layout.member_list("main")
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text("members = everyone:reads, @crew:writes\n")
    path.chmod(0o600)
    time.sleep(1.1)       # a look at the spaces' files is at most once a second
    alice, bob, carol = page, new_page(), new_page()
    for pg, name in ((alice, "alice"), (bob, "bob"), (carol, "carol")):
        pg.request.post("/login", form={"username": name, "password": "pw"})

    alice.goto("/edit/garden")
    mine = page_editor(alice)
    mine.expect_text("# Garden\n\nRoses.\n\nTulips.\n\nDaisies.\n")
    bob.goto("/edit/garden")
    page_editor(bob).expect_text("# Garden\n\nRoses.\n\nTulips.\n\nDaisies.\n")
    page_editor(bob).caret_after("Tulips.")
    assert "at=4" in place_poll(bob)

    pill = alice.locator(".place-pill")
    mine.caret_after("Roses.")
    place_poll(alice)
    expect(pill).to_have_text("bob")
    expect(pill).to_have_attribute("data-line", "4")
    expect(pill).to_have_attribute("aria-hidden", "true")
    assert abs(pill.bounding_box()["y"] - mine.text_top("Tulips.")) < 6
    # Beside the field, never over its text.
    field = alice.locator("#editor-textarea").bounding_box()
    assert pill.bounding_box()["x"] >= field["x"] + field["width"]
    assert mine.caret() == len("# Garden\n\nRoses.")
    assert alice.evaluate("document.activeElement.id") == "editor-textarea"
    mine.expect_text("# Garden\n\nRoses.\n\nTulips.\n\nDaisies.\n")

    # bob moves on: the pill follows at his next question and alice's.
    page_editor(bob).caret_after("Daisies.")
    assert "at=6" in place_poll(bob)
    place_poll(alice)
    expect(pill).to_have_attribute("data-line", "6")

    # alice types a line above: the pill stays beside Daisies., at once,
    # after her save, and after her next question.
    with alice.expect_response("**/api/save/garden") as saved:
        mine.type("\nLilies.")
        expect(pill).to_have_attribute("data-line", "7")
    assert saved.value.ok
    place_poll(alice)
    expect(pill).to_have_attribute("data-line", "7")
    assert abs(pill.bounding_box()["y"] - mine.text_top("Daisies.")) < 6

    # On a phone's width: a thin bar in the field's left padding.
    alice.set_viewport_size({"width": 390, "height": 800})
    expect(pill).to_have_class("place-pill place-bar")
    expect(pill).to_have_attribute("title", "bob")
    alice.set_viewport_size({"width": 1280, "height": 800})

    # carol reads the page alone: her question is refused, her view has no pill.
    held = alice.locator("#section-file-hash").input_value()
    assert carol.request.post(f"/api/page-hash/garden?hash={held}&at=1").status == 403
    carol.goto("/page/garden")
    expect(carol.locator(".page-content")).to_contain_text("Lilies.")
    expect(carol.locator(".place-pill")).to_have_count(0)

    # bob leaves his editor: no pill.
    bob.goto("/page/garden")
    place_poll(alice)
    expect(pill).to_have_count(0)
