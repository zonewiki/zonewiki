"""Undo in the page editor's markdown field takes back only my own typing
(docs/spec/editor.md, Undo): another user's change that landed in the field
(applyText marked: a merged save, a live change) is never undone, by Ctrl+Z,
the context menu's Undo (a beforeinput historyUndo) or the browser's own
stack (execCommand('undo'), an input historyUndo), and a save after it
keeps it. Most cases run on a throwaway field under markdownSurface with
ownUndo (the page editor's options), one through two editors."""

import pytest
from playwright.sync_api import expect

from editor_driver import page_editor
from test_merge import PAGE, editors, saved, type_after  # noqa: F401 (editors: a fixture)
from test_surface_markdown import surface_md, surface_md_inputs, surface_md_make

BASE = "one\ntwo\nthree"

# Where their change lands, with my typing " mine" after "two": the text
# after it, and after my step is taken back.
LANDINGS = {
    "above": ("ONE\ntwo mine\nthree", "ONE\ntwo\nthree"),
    "below": ("one\ntwo mine\nthree and theirs", "one\ntwo\nthree and theirs"),
}


def undo_mine_field(page, wiki, text=BASE):
    """The throwaway field with its own undo, holding text, focused."""
    field = surface_md_make(page, wiki, text, {"ownUndo": True})
    surface_md(page, "s.focus()")
    return field


def undo_mine_land(page, text):
    """Another user's change: text put in as a merged save's is."""
    surface_md(page, "s.applyText(arg, { marked: true })", text)


def undo_mine_after(page, anchor):
    """The caret right after anchor."""
    surface_md(page, "s.placeCaret(s.getText().indexOf(arg) + arg.length)", anchor)


def undo_mine_core(page, wiki, where):
    """I type, their change lands (where), Ctrl+Z takes back my step only,
    the caret where it was; Ctrl+Shift+Z puts it back; once nothing of mine
    is left, neither Ctrl+Z nor the browser's own stack changes anything."""
    landed, undone = LANDINGS[where]
    field = undo_mine_field(page, wiki)
    undo_mine_after(page, "two")
    page.keyboard.type(" mine")
    undo_mine_land(page, landed)
    expect(field).to_have_value(landed)
    page.keyboard.press("Control+z")
    expect(field).to_have_value(undone)
    assert surface_md(page, "s.caretOffset()") == undone.index("two") + 3
    page.keyboard.press("Control+Shift+z")
    expect(field).to_have_value(landed)
    page.keyboard.press("Control+z")
    expect(field).to_have_value(undone)
    for _ in range(3):
        page.keyboard.press("Control+z")
    surface_md(page, "document.execCommand('undo')")
    expect(field).to_have_value(undone)
    return field


@pytest.mark.parametrize("where", LANDINGS)
def test_undo_takes_back_my_typing_not_their_change(page, wiki, where):
    undo_mine_core(page, wiki, where)


def test_their_change_in_my_line_leaves_my_step_there(page, wiki):
    # Where in a line they changed my typing now stands only a search could
    # guess: undo does nothing rather than take their text.
    field = undo_mine_field(page, wiki)
    undo_mine_after(page, "two")
    page.keyboard.type(" mine")
    undo_mine_land(page, "one\nX two mine\nthree")
    page.keyboard.press("Control+z")
    page.wait_for_timeout(200)
    expect(field).to_have_value("one\nX two mine\nthree")


def test_redo_by_ctrl_y_and_the_preview_follows(page, wiki):
    field = undo_mine_field(page, wiki)
    undo_mine_after(page, "two")
    page.keyboard.type(" mine")
    inputs = surface_md_inputs(page)
    page.keyboard.press("Control+z")
    expect(field).to_have_value(BASE)
    page.keyboard.press("Control+y")
    expect(field).to_have_value("one\ntwo mine\nthree")
    # Each undo and redo is an input as typing is (preview, dot, auto-save).
    assert surface_md_inputs(page) == inputs + 2


def test_undo_until_nothing_is_left_never_takes_theirs(page, wiki):
    field = undo_mine_field(page, wiki)
    undo_mine_after(page, "one")
    page.keyboard.type(" a\nb")          # a line break ends a step
    undo_mine_land(page, "one a\nb\nTWO\nthree")
    page.keyboard.press("End")
    page.keyboard.press("Control+End")
    page.keyboard.type(" c")
    undo_mine_land(page, "zero\none a\nb\nTWO\nthree c")
    theirs = "zero\none\nTWO\nthree"
    for _ in range(8):
        page.keyboard.press("Control+z")
    expect(field).to_have_value(theirs)
    for _ in range(8):
        page.keyboard.press("Control+Shift+z")
    expect(field).to_have_value("zero\none a\nb\nTWO\nthree c")


@pytest.mark.parametrize("move", ["keys", "click", "script"])
def test_a_caret_move_ends_a_step(page, wiki, move):
    field = undo_mine_field(page, wiki, "")
    page.keyboard.type("one")
    if move == "keys":
        page.keyboard.press("ArrowLeft")
        page.keyboard.press("ArrowRight")
    elif move == "click":
        field.click()
        page.keyboard.press("End")
    else:
        surface_md(page, "s.placeCaret(1)")
        page.wait_for_timeout(50)            # selectionchange comes after
        surface_md(page, "s.placeCaret(3)")
    page.keyboard.type(" two")
    page.keyboard.press("Control+z")
    expect(field).to_have_value("one")


def test_a_pause_ends_a_step(page, wiki):
    page.clock.install()
    field = undo_mine_field(page, wiki, "")
    page.keyboard.type("one")
    page.clock.fast_forward(1500)
    page.keyboard.type(" two")
    page.clock.fast_forward(500)
    page.keyboard.type(" three")
    page.keyboard.press("Control+z")
    expect(field).to_have_value("one")


def test_the_menus_undo_and_the_browsers_own_are_mine_only(page, wiki):
    # The context menu's or the Edit menu's Undo comes as a beforeinput
    # historyUndo; where a browser sends none, its own undo runs and an
    # input historyUndo follows (execCommand('undo') takes that way in
    # Chromium and Firefox): either is my undo.
    field = undo_mine_field(page, wiki)
    undo_mine_after(page, "two")
    page.keyboard.type(" mine")
    undo_mine_land(page, "ONE\ntwo mine\nthree")
    menu = """type => s.element.dispatchEvent(new InputEvent('beforeinput',
        { inputType: type, cancelable: true, bubbles: true }))"""
    surface_md(page, f"({menu})('historyUndo')")
    expect(field).to_have_value("ONE\ntwo\nthree")
    surface_md(page, f"({menu})('historyRedo')")
    expect(field).to_have_value("ONE\ntwo mine\nthree")
    surface_md(page, "document.execCommand('undo')")
    expect(field).to_have_value("ONE\ntwo\nthree")
    surface_md(page, "document.execCommand('redo')")
    expect(field).to_have_value("ONE\ntwo mine\nthree")
    surface_md(page, "document.execCommand('undo')")
    surface_md(page, "document.execCommand('undo')")
    expect(field).to_have_value("ONE\ntwo\nthree")


def test_an_undo_the_browser_runs_all_the_same_is_one_step(page, wiki):
    # A beforeinput historyUndo that can't be cancelled: the browser's own
    # undo runs all the same, and its input historyUndo runs ours, once.
    field = undo_mine_field(page, wiki)
    undo_mine_after(page, "two")
    page.keyboard.type(" a")
    undo_mine_after(page, "three")
    page.keyboard.type(" b")
    undo_mine_land(page, "ONE\ntwo a\nthree b")
    surface_md(page, """s.element.dispatchEvent(new InputEvent('beforeinput',
        { inputType: 'historyUndo', cancelable: false, bubbles: true }))""")
    surface_md(page, "document.execCommand('undo')")
    expect(field).to_have_value("ONE\ntwo a\nthree")


def test_a_change_that_landed_under_a_dialog_leaves_my_undo(page, wiki):
    field = undo_mine_field(page, wiki)
    undo_mine_after(page, "two")
    page.keyboard.type(" mine")
    page.evaluate("""() => {
        const d = document.createElement('dialog');
        d.append(document.createElement('input'));
        document.body.append(d);
        d.showModal();
        d.querySelector('input').focus();
        window.undoMineDialog = d;
    }""")
    undo_mine_land(page, "ONE\ntwo mine\nthree")
    page.evaluate("window.undoMineDialog.close()")
    surface_md(page, "s.focus()")
    page.keyboard.press("Control+z")
    expect(field).to_have_value("ONE\ntwo\nthree")


def test_a_text_put_in_unmarked_is_one_step_of_mine(page, wiki):
    # Merge by hand's markers, Keep mine of a left draft: the user chose them.
    field = undo_mine_field(page, wiki)
    undo_mine_after(page, "two")
    page.keyboard.type(" mine")
    surface_md(page, "s.applyText(arg)", "one\ntwo mine\nthree\nmarkers")
    page.keyboard.press("Control+z")
    expect(field).to_have_value("one\ntwo mine\nthree")
    page.keyboard.press("Control+z")
    expect(field).to_have_value(BASE)


def test_a_text_loaded_has_nothing_to_undo(page, wiki):
    field = undo_mine_field(page, wiki)
    page.keyboard.type("x")
    surface_md(page, "s.setText('loaded')")
    page.keyboard.press("Control+z")
    expect(field).to_have_value("loaded")


def test_a_paste_is_one_step(page, wiki):
    page.context.grant_permissions(["clipboard-read", "clipboard-write"])
    field = undo_mine_field(page, wiki, "")
    page.evaluate("navigator.clipboard.writeText('pasted words')")
    page.keyboard.type("ab ")
    page.keyboard.press("Control+v")
    page.keyboard.type(" cd")
    expect(field).to_have_value("ab pasted words cd")
    page.keyboard.press("Control+z")
    expect(field).to_have_value("ab pasted words")
    page.keyboard.press("Control+z")
    expect(field).to_have_value("ab ")


def test_a_composition_is_one_step(page, wiki):
    field = undo_mine_field(page, wiki, "")
    page.keyboard.type("ab ")
    surface_md(page, "s.placeCaret(3)")      # a caret move: a new step
    cdp = page.context.new_cdp_session(page)
    for text in ("n", "ni", "nih"):
        cdp.send("Input.imeSetComposition", {"text": text, "selectionStart": len(text), "selectionEnd": len(text)})
    cdp.send("Input.insertText", {"text": "你好"})
    expect(field).to_have_value("ab 你好")
    page.keyboard.press("Control+z")
    expect(field).to_have_value("ab ")
    page.keyboard.press("Control+Shift+z")
    expect(field).to_have_value("ab 你好")


def undo_mine_editor(page, wiki, text=""):
    """The page editor on a page holding text, the caret at its end."""
    wiki.write("main/notes", "# Notes\n\n" + text)
    page.goto("/edit/main/notes")
    editor = page_editor(page)
    editor.click()
    page.keyboard.press("Control+End")
    return editor


def test_tab_is_a_step_of_its_own_in_the_page_editor(page, wiki):
    # Its two spaces go in by execCommand, as the bar's and the
    # completion's text does: no step of typing, though as short.
    editor = undo_mine_editor(page, wiki)
    page.keyboard.type("ab")
    page.keyboard.press("Tab")
    page.keyboard.type("cd")
    editor.expect_text("# Notes\n\nab  cd")
    page.keyboard.press("Control+z")
    editor.expect_text("# Notes\n\nab  ")
    page.keyboard.press("Control+z")
    editor.expect_text("# Notes\n\nab")


def test_a_bar_command_is_one_step_in_the_page_editor(page, wiki):
    editor = undo_mine_editor(page, wiki, "make this loud")
    page.keyboard.type(" now")
    editor.select(len("# Notes\n\nmake this "), len("# Notes\n\nmake this loud"))
    page.locator('#format-bar .fmt-btn[data-fmt="bold"]').click()
    editor.expect_text("# Notes\n\nmake this **loud** now")
    page.keyboard.press("Control+z")
    editor.expect_text("# Notes\n\nmake this loud now")
    page.keyboard.press("Control+z")
    editor.expect_text("# Notes\n\nmake this loud")


def test_a_completion_is_one_step_in_the_page_editor(page, wiki):
    editor = undo_mine_editor(page, wiki)
    page.keyboard.type("Done :smile")
    expect(page.locator(".wikilink-ac-item").first).to_contain_text("😄")
    page.keyboard.press("Enter")
    editor.expect_text("# Notes\n\nDone 😄")
    page.keyboard.press("Control+z")
    editor.expect_text("# Notes\n\nDone :smile")
    page.keyboard.press("Control+z")
    editor.expect_text("# Notes\n\n")


def test_a_save_after_undo_keeps_their_change(editors, wiki):
    """bob saves a line; alice types, her save merges his in; she undoes
    all of hers: her next save writes his line, not its removal."""
    alice, bob = editors
    type_after(bob, " By Bob.", "Second.")
    saved(bob)
    type_after(alice, " By Alice.", "First.")
    editor = page_editor(alice)
    editor.expect_text(PAGE.replace("First.", "First. By Alice.").replace("Second.", "Second. By Bob."), timeout=8000)
    saved(alice)
    for _ in range(3):
        alice.keyboard.press("Control+z")
    editor.expect_text(PAGE.replace("Second.", "Second. By Bob."))
    saved(alice)
    assert wiki.read("main/plans") == PAGE.replace("Second.", "Second. By Bob.")
