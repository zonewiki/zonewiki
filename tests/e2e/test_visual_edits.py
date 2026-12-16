"""The visual surface (public/js/visual/surface.js) under structural edits
made with the keys: Enter after the last block, a hard break at a line's
end, Backspace across blocks, typing above the frontmatter, a ticked
checkbox in an edit that adds a line, a deleted done stamp.

Each test checks the text getText writes, and where it says so that the
text reads back as the doc it was written from."""

import pytest

from test_visual_roundtrip import visual_rt, visual_rt_mount


def visual_edits_caret(page, after, at_start=False):
    """The caret just after the text after (or at its start), the surface focused."""
    visual_rt(page, """(() => { let at = null;
      ed.state.doc.descendants((n, pos) => { if (at === null && n.isText && n.text.includes(arg[0]))
        at = pos + n.text.indexOf(arg[0]) + (arg[1] ? 0 : arg[0].length); });
      ed.commands.setTextSelection(at); ed.view.focus(); })()""", [after, at_start])


def visual_edits_reads_back(page):
    """Whether getText's text, opened again, is the doc it was written from."""
    return visual_rt(page, "(() => { const was = v.doc(); s.setText(s.getText()); return v.doc() === was; })()")


@pytest.mark.parametrize("text,keys,want", [
    ("# Title\n\nLast paragraph here\n", ["Enter"], "# Title\n\nLast paragraph here\n\nbar\n"),
    ("Last paragraph here", ["Enter"], "Last paragraph here\n\nbar\n"),
    ("- item one\n", ["Enter", "Enter"], "- item one\n\nbar\n"),
], ids=["paragraph", "no-final-newline", "list"])
@pytest.mark.parametrize("saved", [False, True], ids=["opened", "saved"])
def test_enter_after_the_last_block_starts_a_paragraph(page, wiki, text, keys, want, saved):
    visual_rt_mount(page, wiki)
    visual_rt(page, "s.setText(arg)", text)
    last = "item one" if "item" in text else "here"
    visual_edits_caret(page, last)
    if saved:
        page.keyboard.type("!")
        visual_rt(page, "s.markSaved(s.revision())")
        want = want.replace(last, last + "!")
    for key in keys:
        page.keyboard.press(key)
    page.keyboard.type("bar")
    assert visual_rt(page, "s.getText()") == want
    assert visual_edits_reads_back(page)


def test_a_hard_break_at_a_lines_end_is_kept(page, wiki):
    visual_rt_mount(page, wiki)
    visual_rt(page, "s.setText(arg)", "Shopping MARK\n")
    visual_edits_caret(page, "MARK")
    page.keyboard.press("Shift+Enter")
    page.keyboard.type("- milk")
    assert visual_rt(page, "s.getText()") == "Shopping MARK  \n\\- milk\n"
    assert visual_edits_reads_back(page)
    # Before a line's own break: still one paragraph.
    visual_rt(page, "s.setText(arg)", "First line\nsecond line\n")
    visual_edits_caret(page, "First line")
    page.keyboard.press("Shift+Enter")
    assert visual_rt(page, "s.getText()") == "First line  \nsecond line\n"
    assert visual_rt(page, "ed.state.doc.childCount") == 1
    # Two in a row: an empty line inside the paragraph, not two paragraphs.
    visual_rt(page, "s.setText(arg)", "Line one\n")
    visual_edits_caret(page, "Line one")
    page.keyboard.press("Shift+Enter")
    page.keyboard.press("Shift+Enter")
    page.keyboard.type("two")
    assert visual_rt(page, "s.getText()") == "Line one  \n\\\ntwo\n"
    assert visual_edits_reads_back(page)
    assert visual_rt(page, "ed.state.doc.childCount") == 1


def test_backspace_at_a_blocks_start_joins_it_to_the_one_before(page, wiki):
    visual_rt_mount(page, wiki)
    visual_rt(page, "s.setText(arg)", "# Title\n\nOne here.\n\nTwo here.\n\nThree.\n")
    visual_edits_caret(page, "Two", at_start=True)
    page.keyboard.press("Backspace")
    assert visual_rt(page, "s.getText()") == "# Title\n\nOne here.Two here.\n\nThree.\n"


FRONT = "---\ntags: [a]\nchat: true\n---\n\n# Title\n\nText.\n"


def test_typing_above_the_frontmatter_keeps_it_first(page, wiki):
    visual_rt_mount(page, wiki)
    visual_rt(page, "s.setText(arg)", FRONT)
    visual_edits_caret(page, "Title", at_start=True)
    page.keyboard.press("ArrowLeft")
    page.keyboard.press("ArrowLeft")
    page.keyboard.type("typed")
    out = visual_rt(page, "s.getText()")
    assert out.startswith("---\ntags: [a]\nchat: true\n---\n") and out.endswith("# Title\n\nText.\n")
    # Taking the frontmatter out is an edit like any other.
    visual_rt(page, "(ed.view.dispatch(ed.state.tr.delete(0, ed.state.doc.child(0).nodeSize)), 0)")
    assert visual_rt(page, "s.getText()").startswith("# Title")


def test_a_tick_in_an_edit_that_adds_a_line_records_when(page, wiki):
    visual_rt_mount(page, wiki)
    visual_rt(page, "s.setText(arg)", "- [ ] Print the agenda\n- [ ] Book the room\n")
    # The new line right after the ticked one: no line keeps their place.
    visual_edits_caret(page, "the agenda")
    page.keyboard.press("Enter")
    page.keyboard.type("Order coffee")
    visual_rt(page, """(() => { const tr = ed.state.tr; let done = false; ed.state.doc.descendants((n, pos) => {
      if (!done && n.type.name === 'taskItem') { tr.setNodeMarkup(pos, null, { ...n.attrs, checked: true }); done = true; } });
      ed.view.dispatch(tr); })()""")
    lines = visual_rt(page, "s.getText()").split("\n")
    assert lines[0].startswith("- [x] Print the agenda <!--d:20"), lines
    assert lines[1:] == ["- [ ] Order coffee", "- [ ] Book the room", ""]


def test_a_deleted_done_stamp_stays_deleted(page, wiki):
    visual_rt_mount(page, wiki)
    visual_rt(page, "s.setText(arg)", "- [x] Book the room <!--d:2026-12-01T18:30:00-->\n- [ ] Print\n")
    visual_rt(page, """(() => { let at = null; ed.state.doc.descendants((n, pos) => { if (n.type.name === 'inlineRaw') at = pos; });
      ed.view.dispatch(ed.state.tr.delete(at, at + 1)); })()""")
    out = visual_rt(page, "s.getText()")
    assert "<!--" not in out and out.startswith("- [x] Book the room"), out
