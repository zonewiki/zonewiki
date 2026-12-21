"""Undo in the visual editor when another's change lands (docs/spec/editor.md,
What holds when a change lands, rule 4): alice types two steps in her
paragraph and saves; bob's change lands above it, below it, in another
line of it or at the page's end; or his paragraph lands where her Enter
made room; her Ctrl+Z takes back her last step only and his text stays,
Redo puts hers back, undoing until nothing is left never takes his, and
her next save writes his text with hers undone.

bob has no browser: his change is a save onto the page as his editor's
auto-save makes it (editor_driver.save_elsewhere); alice's editor takes
it live (editor_driver.ask_now), her own typing saved before.
"""

import re

import pytest
from playwright.sync_api import expect

from editor_driver import ask_now, page_editor, save_elsewhere
from tests import settings

LANDED_UNDO_PAGE = ("# Plans\n\n## Intro\n\nIntro text.\n\n## One\n\n"
                    "Alpha line one.\nAlpha target word here.\nAlpha line three.\n\n## Two\n\n- Beta one\n- Beta two\n")

# bob's change at each place, made on the page as it is.
LANDED_UNDO_PLACES = {
    "above": lambda t: t.replace("Intro text.\n", "Intro text.\n\nNew by bob.\n", 1),
    "below": lambda t: t.replace("Beta one", "Beta one by bob"),
    "paragraph": lambda t: t.replace("Alpha line three.", "Alpha line three by bob."),
    # Where the editor's empty last paragraph after the list was, which
    # her first step put in.
    "end": lambda t: t + "\n## End by bob\n",
}


def landed_undo_saved(pg):
    expect(pg.locator("#save-dot")).not_to_have_class("save-dot unsaved", timeout=6000)


@pytest.fixture()
def landed_undo(editor_surface, new_page, wiki, monkeypatch, playwright_driver, base_url):
    """plans written and committed; alice's editor on it (her live question
    off until landed_undo_take) and bob's request context."""
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1"), "bob": ("pw", "t2")})
    wiki.write("main/plans", LANDED_UNDO_PAGE)
    wiki.git("add", "-A")
    wiki.git("commit", "-qm", "Plans")
    bob = playwright_driver.request.new_context(base_url=base_url)
    bob.post("/login", form={"username": "bob", "password": "pw"})
    alice = new_page()
    alice.request.post("/login", form={"username": "alice", "password": "pw"})
    alice.route("**/api/page-hash/main/**", lambda route: route.abort())
    alice.goto("/edit/main/plans")
    yield alice, page_editor(alice), bob
    bob.dispose()


def landed_undo_take(alice, editor, bob, text):
    """bob saves text; alice's editor, everything of hers saved, takes it live."""
    save_elsewhere(bob, "main/plans", text)
    alice.unroute("**/api/page-hash/main/**")
    ask_now(alice)
    editor.expect_text(text)


@pytest.mark.parametrize("editor_surface", ["visual"], indirect=True)
@pytest.mark.parametrize("place", list(LANDED_UNDO_PLACES))
def test_undo_takes_back_only_her_typing_after_a_change_landed(place, landed_undo, wiki):
    alice, editor, bob = landed_undo

    # Her two steps (apart: a step of their own), saved.
    editor.caret_after("Alpha tar")
    alice.keyboard.type("XY")
    editor.caret_after("line one")
    alice.keyboard.type(" ZZ")
    hers = LANDED_UNDO_PAGE.replace("tar", "tarXY", 1).replace("line one", "line one ZZ")
    editor.expect_text(hers)
    landed_undo_saved(alice)
    assert wiki.read("main/plans") == hers

    lands = LANDED_UNDO_PLACES[place]
    landed_undo_take(alice, editor, bob, lands(hers))

    keys = alice.keyboard
    keys.press("Control+z")
    editor.expect_text(lands(hers.replace(" ZZ", "")))
    keys.press("Control+Shift+z")
    editor.expect_text(lands(hers))
    for _ in range(4):
        keys.press("Control+z")
    editor.expect_text(lands(LANDED_UNDO_PAGE))
    landed_undo_saved(alice)
    assert wiki.read("main/plans") == lands(LANDED_UNDO_PAGE)


# Where her Enter made room (an empty paragraph, which writes nothing).
LANDED_UNDO_ROOM = {
    "between": ("Alpha line three.", ["Enter"],
                lambda t: t.replace("Alpha line three.\n\n", "Alpha line three.\n\nMid by bob.\n\n"),
                "Alpha line three.\n\nQ\n\nMid by bob."),
    "end": ("Beta two", ["Enter", "Enter"], lambda t: t + "\nEnd by bob.\n", "- Beta two\n\nQ\n\nEnd by bob.\n"),
}


@pytest.mark.parametrize("editor_surface", ["visual"], indirect=True)
@pytest.mark.parametrize("place", list(LANDED_UNDO_ROOM))
def test_his_paragraph_where_her_enter_made_room_stays_his(place, landed_undo, wiki):
    """Her Enter, then bob's paragraph lands there: her caret stays in her
    empty paragraph, before his (her next key doesn't extend his), and no
    undo deletes his paragraph or joins it into hers."""
    alice, editor, bob = landed_undo
    at, keys, lands, typed = LANDED_UNDO_ROOM[place]
    editor.caret_after(at)
    for key in keys:
        alice.keyboard.press(key)
    landed_undo_saved(alice)
    landed_undo_take(alice, editor, bob, lands(LANDED_UNDO_PAGE))
    alice.keyboard.type("Q")
    editor.expect_text(re.compile(re.escape(typed)))
    for _ in range(4):
        alice.keyboard.press("Control+z")
    editor.expect_text(lands(LANDED_UNDO_PAGE))
    landed_undo_saved(alice)
    assert wiki.read("main/plans") == lands(LANDED_UNDO_PAGE)
