"""Who else is editing (docs/spec/editor.md): an open editor says in its
file row who else has the page's editor open, and on which section; the
page's view says "bob is editing now" while bob's draft is open in his
editor."""

import json
import re
import time

import pytest
from playwright.sync_api import expect

from conftest import box_of
from editor_driver import ask_now, editor_focused, page_editor, selection_spot, switch_editor
from tests import layout
from tests import settings


def test_editors_say_who_else_is_editing(page, new_page, wiki, monkeypatch):
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1"), "bob": ("pw", "t2")})
    wiki.write("main/garden", "# Garden\n\nRoses.\n\n## Setup\n\nBeds.\n")
    wiki.git("add", "-A")
    wiki.git("commit", "-qm", "Garden")
    alice, bob = page, new_page()
    for pg, name in ((alice, "alice"), (bob, "bob")):
        pg.request.post("/login", form={"username": name, "password": "pw"})

    bob.goto("/edit/main/garden?section=1")
    page_editor(bob).expect_text("## Setup\n\nBeds.")
    expect(bob.locator("#editing-note")).to_be_hidden()
    # A section's editor: its file row holds the note alone, so isn't seen.
    expect(bob.locator(".page-file-row")).to_be_hidden()
    alice.goto("/edit/main/garden")
    # In the file row, beside "Changed …", not over the text.
    expect(alice.locator(".page-file-row #editing-note")).to_have_text("bob is editing ‘Setup’")

    # bob's editor asks again once he is at it: alice edits the whole page.
    with bob.expect_response("**/api/page-hash/main/**", timeout=8000):
        bob.mouse.move(3, 3)
        bob.mouse.move(9, 9)
    expect(bob.locator("#editing-note")).to_have_text("alice is also editing")
    expect(bob.locator(".page-file-row")).to_be_visible()  # the note shows its row

    page_editor(bob).caret_after("Beds.")
    with bob.expect_response("**/api/save/main/garden") as saved:
        bob.keyboard.type(" And tulips.")
    assert saved.value.ok

    # alice leaves her editor for the page: bob's draft, bob still at it.
    alice.goto("/page/main/garden")
    note = alice.locator(".page-file-row .page-draft")
    expect(note).to_have_text("— bob is editing now · see changes")
    expect(note.get_by_role("link", name="see changes")).to_have_attribute("href", "/diff-uncommitted/main/garden")


def test_a_pill_shows_the_line_the_other_editor_is_in(page, new_page, wiki, monkeypatch):
    """Where the others are (docs/spec/editor.md): bob's name in a pill
    beside the line his caret is in, in alice's markdown editor, after his
    question and hers; it follows his caret, stays on its line while alice
    types above it, and goes when he leaves. It touches nothing of alice's
    field, nor its undo. A reader who may not write the page gets no line and no pill."""
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1"), "bob": ("pw", "t2"), "carol": ("pw", "t3")})
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"groups": "crew"}, "bob": {"groups": "crew"}})
    wiki.write("main/garden", "# Garden\n\nRoses.\n\nTulips.\n\nDaisies.\n")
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

    alice.goto("/edit/main/garden")
    mine = page_editor(alice)
    mine.expect_text("# Garden\n\nRoses.\n\nTulips.\n\nDaisies.\n")
    bob.goto("/edit/main/garden")
    page_editor(bob).expect_text("# Garden\n\nRoses.\n\nTulips.\n\nDaisies.\n")
    page_editor(bob).caret_after("Tulips.")
    assert "at=4" in ask_now(bob).request.url

    pill = alice.locator(".place-pill")
    mine.caret_after("Roses.")
    ask_now(alice)
    expect(pill).to_have_text("bob")
    expect(pill).to_have_attribute("data-line", "4")
    expect(pill).to_have_attribute("aria-hidden", "true")
    assert abs(box_of(pill)["y"] - mine.text_top("Tulips.")) < 6
    # Beside the field, never over its text.
    field = box_of(mine.locator)
    assert box_of(pill)["x"] >= field["x"] + field["width"]
    assert mine.caret() == len("# Garden\n\nRoses.")
    assert editor_focused(alice)
    mine.expect_text("# Garden\n\nRoses.\n\nTulips.\n\nDaisies.\n")

    # bob moves on: the pill follows at his next question and alice's.
    page_editor(bob).caret_after("Daisies.")
    assert "at=6" in ask_now(bob).request.url
    ask_now(alice)
    expect(pill).to_have_attribute("data-line", "6")

    # alice types a line above: the pill stays beside Daisies. at once.
    with alice.expect_response("**/api/save/main/garden") as saved:
        mine.type("\nLilies.")
        expect(pill).to_have_attribute("data-line", "7")
    assert saved.value.ok
    # Her save made a new hash: bob's line, noted at the one before, isn't
    # told with it, so the pill goes until he asks at the new one (his
    # first question takes her change, his second notes his line).
    ask_now(alice)
    expect(pill).to_have_count(0)
    ask_now(bob)
    page_editor(bob).expect_text("# Garden\n\nRoses.\nLilies.\n\nTulips.\n\nDaisies.\n")
    assert "at=7" in ask_now(bob).request.url
    ask_now(alice)
    expect(pill).to_have_attribute("data-line", "7")
    assert abs(box_of(pill)["y"] - mine.text_top("Daisies.")) < 6

    # On a phone's width: a thin bar in the field's left padding.
    alice.set_viewport_size({"width": 390, "height": 800})
    expect(pill).to_have_class("place-pill place-bar")
    expect(pill).to_have_attribute("title", "bob")
    alice.set_viewport_size({"width": 1280, "height": 800})

    # carol reads the page alone: her question is refused, her view has no pill.
    held = re.search(r"hash=(\w+)", ask_now(alice).request.url).group(1)
    assert carol.request.post(f"/api/page-hash/main/garden?hash={held}&at=1").status == 403
    carol.goto("/page/main/garden")
    expect(carol.locator(".page-content")).to_contain_text("Lilies.")
    expect(carol.locator(".place-pill")).to_have_count(0)

    # Undo takes back alice's typing (the line break, then the word) and
    # nothing else: laying the pill was no step.
    mine.press("Control+z")
    mine.expect_text("# Garden\n\nRoses.\n\n\nTulips.\n\nDaisies.\n")
    mine.press("Control+z")
    mine.expect_text("# Garden\n\nRoses.\n\nTulips.\n\nDaisies.\n")
    expect(pill).to_have_attribute("data-line", "6")

    # bob leaves his editor: no pill.
    bob.goto("/page/main/garden")
    ask_now(alice)
    expect(pill).to_have_count(0)


# A page of each kind of block the visual editor maps a line to: a heading,
# a paragraph, a nested list, a table, a code block; its lines, 0-based:
# Garden 0, Roses. 2, Tulips 4, Red tulips 5, Daisies 6, Beds 8, the
# table's rows 10 to 13 (11 the delimiter), the code 15 to 18, Lilies. 20.
GARDEN = ("# Garden\n\nRoses.\n\n- Tulips\n  - Red tulips\n- Daisies\n\n## Beds\n\n"
          "| Bed | Plant |\n| --- | --- |\n| North | Roses |\n| South | Lilies |\n\n"
          "```\nmake beds\nwater\n```\n\nLilies.\n")
# Lines enough below it that the window scrolls.
FIELD = "".join(f"\nField {k}.\n" for k in range(40))


def _visual_pill_beside(pg, field, text):
    """The one pill in pg's visual editor sits beside the line of text: at
    its height, right of the field."""
    pill = pg.locator(".place-pill")
    expect(pill).to_have_count(1)
    box, edge = box_of(pill), box_of(field.locator)
    assert abs(box["y"] - field.text_top(text)) < 6, (text, box, field.text_top(text))
    assert box["x"] >= edge["x"] + edge["width"]


@pytest.mark.parametrize("editor_surface", ["visual"], indirect=True)
def test_the_visual_editor_shows_the_pill_on_the_block_of_the_line(page, new_page, wiki, monkeypatch):
    """Where the others are (docs/spec/editor.md), in the visual editor:
    bob's pill beside the block alice sees for the line his caret is in (a
    list item in a list in an item, a heading, a paragraph); it follows him
    and goes when he leaves. Laying it moves nothing of alice's: her
    selection, her focus, the window's scroll, and her editor has no
    change to save."""
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1"), "bob": ("pw", "t2")})
    wiki.write("main/garden", GARDEN + FIELD)
    wiki.git("add", "-A")
    wiki.git("commit", "-qm", "Garden")
    alice, bob = page, new_page()
    for pg, name in ((alice, "alice"), (bob, "bob")):
        pg.request.post("/login", form={"username": name, "password": "pw"})
    alice.goto("/edit/main/garden")
    mine = page_editor(alice)
    mine.expect_text(GARDEN + FIELD)
    bob.goto("/edit/main/garden")
    his = page_editor(bob)
    his.expect_text(GARDEN + FIELD)

    his.caret_after("Gard")
    assert "at=0" in ask_now(bob).request.url
    ask_now(alice)
    _visual_pill_beside(alice, mine, "Garden")
    pill = alice.locator(".place-pill")
    expect(pill).to_have_text("bob")
    expect(pill).to_have_attribute("aria-hidden", "true")

    # It moves with him, and moves nothing of alice's.
    his.caret_after("Red tul")
    assert "at=5" in ask_now(bob).request.url
    mine.select_text("Lilies.")
    alice.evaluate("window.scrollTo(0, 120)")
    before = (selection_spot(mine), alice.evaluate("scrollY"))
    ask_now(alice)
    _visual_pill_beside(alice, mine, "Red tulips")
    assert (selection_spot(mine), alice.evaluate("scrollY")) == before
    assert editor_focused(alice)
    expect(alice.locator("#save-dot")).not_to_have_class("save-dot unsaved")
    mine.expect_text(GARDEN + FIELD)

    for text, line in (("Beds", 8), ("Roses.", 2)):
        his.caret_after(text)
        assert f"at={line}" in ask_now(bob).request.url
        ask_now(alice)
        _visual_pill_beside(alice, mine, text)

    # On a phone's width: a thin bar, his name its title.
    alice.set_viewport_size({"width": 390, "height": 800})
    expect(pill).to_have_class("place-pill place-bar")
    expect(pill).to_have_attribute("title", "bob")
    alice.set_viewport_size({"width": 1280, "height": 800})

    bob.goto("/page/main/garden")
    ask_now(alice)
    expect(pill).to_have_count(0)
    mine.expect_text(GARDEN + FIELD)


def _answer_with(pg, editing):
    """pg's next questions answered as the server answers them, but with
    editing[0] (who else is editing, and on which line) in place of its
    list; while editing[0] is None, failed (a question without an answer
    changes nothing shown)."""
    def answer(route):
        if editing[0] is None:
            route.abort()
            return
        res = route.fetch()
        body = res.json()
        body["editing"] = editing[0]
        route.fulfill(response=res, body=json.dumps(body))
    pg.route("**/api/page-hash/main/**", answer)


@pytest.mark.parametrize("editor_surface", ["visual"], indirect=True)
def test_the_visual_pill_shows_a_line_on_its_block_or_not_at_all(page, wiki):
    """Each line on the block the visual editor has it in: the first, an item
    in a list in an item, a table's header (and its delimiter) and a row, a
    code block's line, the last; a blank line between blocks, no line, or no
    block (an empty page) shows none. Two on one block share its pill; a
    name is text. Undo after a pill was laid takes back only the typing."""
    wiki.write("main/garden", GARDEN)
    wiki.write("main/empty", "")
    wiki.git("add", "-A")
    wiki.git("commit", "-qm", "Garden")
    page.goto("/edit/main/garden")
    mine = page_editor(page)
    mine.expect_text(GARDEN)
    mine.caret_after("Lilies.")
    with page.expect_response("**/api/save/main/garden") as saved:
        mine.type(" Too.")
    assert saved.value.ok
    editing = [[]]
    _answer_with(page, editing)
    pill = page.locator(".place-pill")
    for line, text in ((0, "Garden"), (5, "Red tulips"), (10, "Plant"), (11, "Plant"), (13, "South"),
                       (17, "water"), (20, "Lilies.")):
        editing[0] = [{"name": "bob", "line": line}]
        ask_now(page)
        expect(pill).to_have_attribute("data-line", str(line))
        _visual_pill_beside(page, mine, text)
        expect(pill).to_have_text("bob")

    editing[0] = [{"name": "<b>bob</b>", "line": 4}, {"name": "carol", "line": 4}]
    ask_now(page)
    _visual_pill_beside(page, mine, "Tulips")
    expect(pill).to_have_text("<b>bob</b>, carol")
    expect(pill.locator("b")).to_have_count(0)

    # Laying it was no step: one undo takes back the typing, the pill stays.
    with page.expect_response("**/api/save/main/garden") as saved:
        mine.press("Control+z")
        mine.expect_text(GARDEN)
    assert saved.value.ok
    expect(pill).to_have_count(1)

    for editing[0] in ([{"name": "bob", "line": 3}], [{"name": "bob"}], []):
        ask_now(page)
        expect(pill).to_have_count(0)
        editing[0] = [{"name": "bob", "line": 4}]
        ask_now(page)
        expect(pill).to_have_count(1)

    page.goto("/edit/main/empty")
    page_editor(page).expect_text("")
    editing[0] = [{"name": "bob", "line": 0}]
    ask_now(page)
    expect(page.locator("#editing-note")).to_contain_text("bob")
    expect(pill).to_have_count(0)


# A list whose first item's text goes on after the list in it, a task list
# apart from it; lines: Orchard 0, Apple 2, Pear 3, More apple. 5, Roses
# here. 7, Water 9, Plums. 11.
ORCHARD = ("# Orchard\n\n- Apple\n  - Pear\n\n  More apple.\n\nRoses here.\n\n"
           "- [ ] Water the trees\n\nPlums.\n")


@pytest.mark.parametrize("editor_surface", ["visual"], indirect=True)
def test_the_visual_caret_line_is_where_the_selection_starts_in_its_item(page, wiki):
    """The visual editor's caret line: an item's text after the list in it
    is the item's (both ways), a selection's line is where it starts (as the
    markdown editor's selectionStart), and the empty last paragraph, which
    writes nothing, sends none."""
    wiki.write("main/orchard", ORCHARD)
    wiki.git("add", "-A")
    wiki.git("commit", "-qm", "Orchard")
    page.goto("/edit/main/orchard")
    mine = page_editor(page)
    mine.expect_text(ORCHARD)
    mine.caret_after("More app")
    assert "at=2" in ask_now(page).request.url
    mine.caret_after("Ros")
    mine.press("Shift+ArrowDown")
    mine.press("Shift+ArrowDown")
    assert "at=7" in ask_now(page).request.url

    editing = [[{"name": "bob", "line": 5}]]
    _answer_with(page, editing)
    ask_now(page)
    _visual_pill_beside(page, mine, "Apple")

    mine.caret_after("Plums.")
    mine.press("Enter")
    assert "at=" not in ask_now(page).request.url


@pytest.mark.parametrize("editor_surface", ["visual"], indirect=True)
def test_the_visual_pill_stays_through_a_tick_a_save_and_a_switch(page, wiki):
    """A pill goes only when its block does or a new text is set: it stays
    through a switch to markdown and back (shown on the surface shown
    only), a task item ticked (a transaction with one appended) and an
    auto-save of the block it is on (markSaved re-marks the block)."""
    wiki.write("main/orchard", ORCHARD)
    wiki.git("add", "-A")
    wiki.git("commit", "-qm", "Orchard")
    page.goto("/edit/main/orchard")
    mine = page_editor(page)
    mine.expect_text(ORCHARD)
    editing = [[{"name": "bob", "line": 7}]]
    _answer_with(page, editing)
    ask_now(page)
    _visual_pill_beside(page, mine, "Roses here.")
    shown = page.locator(".place-pill:visible")

    switch_editor(page, "markdown")
    expect(shown).to_have_count(1)
    expect(shown).to_have_attribute("data-line", "7")
    switch_editor(page, "visual")
    mine = page_editor(page)
    expect(shown).to_have_count(1)
    _visual_pill_beside(page, mine, "Roses here.")

    # No answers from here on: what keeps the pill is the editor alone.
    editing[0] = None
    with page.expect_response("**/api/save/main/orchard") as saved:
        page.locator(".zv-host li[data-checked] input").click()
    assert saved.value.ok
    page_editor(page)
    _visual_pill_beside(page, mine, "Roses here.")
    mine.caret_after("Roses")
    with page.expect_response("**/api/save/main/orchard") as saved:
        mine.type(" red")
    assert saved.value.ok
    page_editor(page)
    _visual_pill_beside(page, mine, "Roses red here.")


# Daisies. on line 6 wraps in any editor.
GARDEN_BEDS = "# Garden\n\nRoses.\n\nTulips.\n\n" + "Daisies. " * 30 + "\n"


@pytest.mark.both_surfaces
def test_a_tint_lies_on_the_line_of_each_pill(page, wiki):
    """Where the others are (docs/spec/editor.md): the line (or block)
    with a pill is tinted across the field, each one with someone on it,
    shown and gone with its pill, over all the rows of a wrapped line.
    The tint takes no click (one on it puts the caret in its line) and is
    nothing of the markdown saved."""
    wiki.write("main/garden", GARDEN_BEDS)
    wiki.git("add", "-A")
    wiki.git("commit", "-qm", "Garden")
    page.goto("/edit/main/garden")
    mine = page_editor(page)
    mine.expect_text(GARDEN_BEDS)
    editing = [[{"name": "alice", "line": 4}, {"name": "bob", "line": 6}]]
    _answer_with(page, editing)
    ask_now(page)
    pills, tints = page.locator(".place-pill:visible"), page.locator(".place-tint:visible")
    expect(pills).to_have_count(2)
    expect(tints).to_have_count(2)
    field = box_of(mine.locator)
    by_top = lambda boxes: sorted((box_of(boxes.nth(k)) for k in range(2)), key=lambda b: b["y"])
    for text, pill, tint in zip(("Tulips.", "Daisies."), by_top(pills), by_top(tints)):
        middle = pill["y"] + pill["height"] / 2
        assert tint["y"] <= middle <= tint["y"] + tint["height"], (text, pill, tint)
        assert tint["y"] <= mine.text_top(text) + 4 < tint["y"] + tint["height"], (text, tint)
        assert tint["x"] <= field["x"] + 8 and tint["x"] + tint["width"] >= field["x"] + field["width"] - 8
        # Daisies. wraps: its tint spans all its rows, Tulips.'s one.
        assert (tint["height"] > 2 * pill["height"]) == (text == "Daisies."), (text, pill, tint)

    # A click on the tinted line puts the caret there; what is typed is
    # all the markdown saved.
    tint = by_top(tints)[0]
    mine.click(position={"x": 4, "y": tint["y"] + tint["height"] / 2 - field["y"]})
    spot = mine.caret_spot()
    assert spot.before + spot.after == "Tulips.", spot
    mine.press("Home")
    with page.expect_response("**/api/save/main/garden") as saved:
        mine.type("Red ")
    assert saved.value.ok
    assert wiki.read("main/garden") == GARDEN_BEDS.replace("Tulips.", "Red Tulips.")

    # Gone with the pills.
    editing[0] = [{"name": "bob", "line": 6}]
    ask_now(page)
    expect(pills).to_have_count(1)
    expect(tints).to_have_count(1)
    editing[0] = []
    ask_now(page)
    expect(pills).to_have_count(0)
    expect(tints).to_have_count(0)
