"""The visual surface (public/js/visual/surface.js) under structural edits,
made with the keys where there are keys: Enter splitting a paragraph or a
list item, a block deleted, a table's row or column added, Tab and
Shift+Tab in a list, undo back to the opened page, a wikilink with a label
in a table's cell, a paste into a block's middle, IME input.

The rule for each: the text getText writes is what the edit means, and
every block the edit didn't touch stays byte for byte as it was."""

import pytest

from test_visual_edits import visual_edits_caret, visual_edits_reads_back
from test_visual_roundtrip import visual_rt, visual_rt_mount

HEAD = "# Title  \n\nIntro with *stars* and __bold__.\n\n"
TAIL = "\n\n| a   | b   |\n|-----|-----|\n| 1   | 2   |\n\nLast   words.\n"


def visual_structure_open(page, wiki, text):
    """The surface showing text."""
    visual_rt_mount(page, wiki)
    visual_rt(page, "s.setText(arg)", text)


def visual_structure_text(page):
    return visual_rt(page, "s.getText()")


def test_enter_splits_a_paragraph(page, wiki):
    visual_structure_open(page, wiki, HEAD + "Alpha beta gamma." + TAIL)
    visual_edits_caret(page, "gamma", at_start=True)
    page.keyboard.press("Enter")
    # The space before the caret stays at the line's end (markdown drops it).
    assert visual_structure_text(page) == HEAD + "Alpha beta \n\ngamma." + TAIL
    assert visual_edits_reads_back(page)


def test_enter_at_a_soft_break_splits_a_paragraph(page, wiki):
    visual_structure_open(page, wiki, HEAD + "Line one\nLine two" + TAIL)
    visual_edits_caret(page, "Line one")
    page.keyboard.press("Enter")
    # (The new paragraph starts with the soft break, shown as a space and not written.)
    assert visual_structure_text(page) == HEAD + "Line one\n\nLine two" + TAIL


@pytest.mark.parametrize("marker,second", [("* ", "* "), ("+ ", "+ "), ("1) ", "2) "), ("3. ", "4. "), ("* [ ] ", "* [ ] ")],
                         ids=["star", "plus", "paren", "start-3", "task"])
def test_enter_in_a_list_item_keeps_the_marker(page, wiki, marker, second):
    num = marker[0].isdigit()
    nxt = lambda k: f"{int(marker[0]) + k}{marker[1:]}" if num else marker
    lst = f"{marker}one\n{nxt(1)}two\n"
    visual_structure_open(page, wiki, HEAD + lst + TAIL.lstrip("\n").join(["\n", ""]))
    visual_edits_caret(page, "one")
    page.keyboard.press("Enter")
    page.keyboard.type("new")
    out = visual_structure_text(page)
    assert out == HEAD + f"{marker}one\n{nxt(1)}new\n{nxt(1) if num else marker}two\n\n" + TAIL.lstrip("\n"), out
    assert visual_edits_reads_back(page)


def test_enter_in_a_nested_list_item_keeps_its_marker(page, wiki):
    visual_structure_open(page, wiki, "* top\n  + inner one\n  + inner two\n* end\n")
    visual_edits_caret(page, "inner one")
    page.keyboard.press("Enter")
    page.keyboard.type("new")
    assert visual_structure_text(page) == "* top\n  + inner one\n  + new\n  + inner two\n* end\n"
    assert visual_edits_reads_back(page)


def test_a_new_first_item_takes_the_marker_of_the_one_below(page, wiki):
    visual_structure_open(page, wiki, "+ one\n+ two\n")
    visual_edits_caret(page, "one", at_start=True)
    page.keyboard.type("new")
    page.keyboard.press("Enter")
    assert visual_structure_text(page) == "+ new\n+ one\n+ two\n"
    assert visual_edits_reads_back(page)


def test_a_line_typed_in_code_in_a_list_item_stays_as_typed(page, wiki):
    visual_structure_open(page, wiki, "* a\n  * y\n\n  ```\n  old\n  ```\n")
    visual_edits_caret(page, "old")
    page.keyboard.press("Enter")
    page.keyboard.type("- x")
    out = visual_structure_text(page)
    assert out == "* a\n  * y\n\n  ```\n  old\n  - x\n  ```\n", out
    assert visual_edits_reads_back(page)


@pytest.mark.parametrize("text,after,want", [
    ("-   a\n    -   b\n", "b", "-   a\n    -   b\n    -   c\n"),
    ("1.  a\n    * b\n", "b", "1.  a\n    * b\n    * c\n"),
    ("10. a\n    - b\n\nend\n", "b", "10. a\n    - b\n    - c\n\nend\n"),
], ids=["pandoc-bullets", "wide-ordered", "two-digits"])
def test_a_new_nested_item_stays_under_its_parent(page, wiki, text, after, want):
    visual_structure_open(page, wiki, text)
    visual_edits_caret(page, after)
    page.keyboard.press("Enter")
    page.keyboard.type("c")
    out = visual_structure_text(page)
    assert out == want, out
    assert visual_edits_reads_back(page)


def test_an_item_nested_with_tab_under_a_wide_item_stays_under_it(page, wiki):
    visual_structure_open(page, wiki, "-   a\n-   b\n")
    visual_edits_caret(page, "b")
    page.keyboard.press("Tab")
    out = visual_structure_text(page)
    assert out == "-   a\n    - b\n", out
    assert visual_edits_reads_back(page)


@pytest.mark.parametrize("which", ["middle", "last", "first"])
@pytest.mark.parametrize("gap", ["\n\n", "\n\n\n"], ids=["one-blank", "two-blank"])
def test_a_deleted_block_leaves_one_blank_line(page, wiki, which, gap):
    blocks = ["# Title", "First   para.", "Middle *para*.", "Last   para."]
    gone = {"first": 1, "middle": 2, "last": 3}[which]
    visual_structure_open(page, wiki, gap.join(blocks) + "\n")
    word = blocks[gone].split()[0]
    visual_edits_caret(page, word, at_start=True)
    page.keyboard.press("Shift+End")
    page.keyboard.press("Backspace")
    page.keyboard.press("Backspace")
    want = blocks[:gone] + blocks[gone + 1:]
    assert visual_structure_text(page) == gap.join(want) + "\n"


def test_a_table_row_added_with_tab_in_the_last_cell(page, wiki):
    visual_structure_open(page, wiki, HEAD + "| a   | b   |\n|-----|-----|\n| 1   | 2   |\n\nLast.\n")
    visual_edits_caret(page, "2")
    page.keyboard.press("Tab")
    page.keyboard.type("x")
    out = visual_structure_text(page)
    assert out == HEAD + "| a   | b   |\n|-----|-----|\n| 1   | 2   |\n| x   |     |\n\nLast.\n", out
    assert visual_edits_reads_back(page)


def test_a_table_column_added(page, wiki):
    visual_structure_open(page, wiki, HEAD + "| a | b |\n|---|---|\n| 1 | 2 |\n\nLast.\n")
    visual_edits_caret(page, "2")
    visual_rt(page, "ed.commands.addColumnAfter()")
    page.keyboard.press("Tab")
    page.keyboard.type("x")
    out = visual_structure_text(page)
    assert out == HEAD + "| a | b | |\n| --- | --- | --- |\n| 1 | 2 | x |\n\nLast.\n", out
    assert visual_edits_reads_back(page)


@pytest.mark.parametrize("lst,nested", [
    ("* one\n* two\n* three\n", "* one\n  - two\n* three\n"),
    ("1) one\n2) two\n3) three\n", "1) one\n   1. two\n3) three\n"),
    ("- [ ] one\n- [ ] two\n- [ ] three\n", "- [ ] one\n  - [ ] two\n- [ ] three\n"),
], ids=["bullet", "ordered", "task"])
def test_tab_and_shift_tab_in_a_list(page, wiki, lst, nested):
    visual_structure_open(page, wiki, HEAD + lst + "\nLast.\n")
    visual_edits_caret(page, "two")
    page.keyboard.press("Tab")
    out = visual_structure_text(page)
    # A list nested anew has the serializer's marker (no list of its level to follow).
    assert out == HEAD + nested + "\nLast.\n", out
    assert visual_edits_reads_back(page)
    visual_edits_caret(page, "two")
    page.keyboard.press("Shift+Tab")
    assert visual_structure_text(page) == HEAD + lst + "\nLast.\n"


UNDO = ("---\ntags: [a]\n---\n\n# Title  \n\nIntro with *stars*, __bold__ and [[Page|a label]].\n\n"
        "* one\n* two\n\n1) first\n2) second\n\n| a   | b   |\n|-----|-----|\n| 1   | 2   |\n\n"
        "- [ ] task <!--t:abc-->\n\n> quoted\n> lines\n\nLast   words.")


def test_undo_back_to_the_opened_page_is_byte_identical(page, wiki):
    visual_structure_open(page, wiki, UNDO)
    edits = 0
    for at, keys in [("stars", ["Enter"]), ("one", ["Enter", "Tab"]), ("second", ["Enter"]), ("2", ["Tab"]),
                     ("quoted", ["Backspace"]), ("Last", ["Shift+Home", "Backspace"]), ("Intro", ["Enter"])]:
        visual_edits_caret(page, at)
        for k in keys:
            page.keyboard.press(k)
        page.keyboard.type("x")
        edits += 1
    assert visual_structure_text(page) != UNDO
    for _ in range(60):
        page.keyboard.press("Control+z")
    assert visual_structure_text(page) == UNDO


def test_a_labelled_wikilink_in_a_table_cell(page, wiki):
    escaped = "| page | note |\n|------|------|\n| [[Home\\|the home]] | stale |\n"
    visual_structure_open(page, wiki, HEAD + escaped)
    # The cell's link is a wikilink node in the table.
    assert visual_rt(page, "(() => { const t = ed.state.doc.child(2); let n = 0; t.descendants(x => { "
                           "if (x.type.name === 'wikilink') n++; }); return t.type.name + ' ' + n; })()") == "table 1"
    visual_edits_caret(page, "stale", at_start=True)
    page.keyboard.type("not ")
    out = visual_structure_text(page)
    assert out == HEAD + escaped.replace("| stale |", "| not stale |"), out
    assert visual_edits_reads_back(page)
    # Unescaped (GFM splits the row at its |): a box, written as it was.
    plain = "| page | note |\n|------|------|\n| [[Home|the home]] | old |\n"
    visual_rt(page, "s.setText(arg)", HEAD + plain)
    assert visual_rt(page, "ed.state.doc.child(2).type.name") == "blockRaw"
    visual_edits_caret(page, "Intro")
    page.keyboard.type("!")
    assert visual_structure_text(page) == HEAD.replace("Intro", "Intro!") + plain


def visual_structure_paste(page, text):
    """A plain-text paste at the caret."""
    visual_rt(page, """(() => { const dt = new DataTransfer(); dt.setData('text/plain', arg);
      ed.view.dom.dispatchEvent(new ClipboardEvent('paste', { clipboardData: dt, bubbles: true, cancelable: true })); })()""", text)


@pytest.mark.parametrize("pasted,want", [
    ("pasted words ", "Alpha beta pasted words gamma."),
    # Read as markdown, as the markdown surface shows a paste of it.
    ("two *stars* and 1_000 ", "Alpha beta two *stars* and 1_000 gamma."),
], ids=["words", "markdown-signs"])
def test_a_paste_into_a_blocks_middle(page, wiki, pasted, want):
    visual_structure_open(page, wiki, HEAD + "Alpha beta gamma." + TAIL)
    visual_edits_caret(page, "gamma", at_start=True)
    visual_structure_paste(page, pasted)
    out = visual_structure_text(page)
    assert out == HEAD + want + TAIL, out
    assert visual_edits_reads_back(page)


def test_a_paste_of_lines_into_a_blocks_middle(page, wiki):
    visual_structure_open(page, wiki, HEAD + "Alpha beta gamma." + TAIL)
    visual_edits_caret(page, "gamma", at_start=True)
    visual_structure_paste(page, "one\ntwo\n")
    out = visual_structure_text(page)
    # Read as markdown (paste.js): one paragraph of two lines, ended by the last line break.
    assert out == HEAD + "Alpha beta one\ntwo\n\ngamma." + TAIL, out
    assert visual_edits_reads_back(page)


def test_ime_input_through_composition(page, wiki):
    visual_structure_open(page, wiki, HEAD + "Alpha beta gamma." + TAIL)
    visual_edits_caret(page, "gamma", at_start=True)
    cdp = page.context.new_cdp_session(page)
    for t in ["に", "にほ", "にほん"]:
        cdp.send("Input.imeSetComposition", {"text": t, "selectionStart": len(t), "selectionEnd": len(t)})
    cdp.send("Input.insertText", {"text": "日本"})
    page.keyboard.type(" ")
    out = visual_structure_text(page)
    assert out == HEAD + "Alpha beta 日本 gamma." + TAIL, out
    assert visual_edits_reads_back(page)
