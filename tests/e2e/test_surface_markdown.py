"""The markdown surface (public/js/surface-markdown.js): each member of
the editor surface's interface, called on a throwaway textarea of its own,
behaves as the textarea code it stands for did (docs/spec/editor.md, How it
works). Undo goes through the browser's own Ctrl+Z."""

import pytest
from playwright.sync_api import expect

from conftest import wait_until


def surface_md_make(page, wiki, text="", opts="{}"):
    """A page with a textarea #surface-md under markdownSurface (window.surfaceMd),
    holding text, and window.surfaceMdInputs counting its onInput calls."""
    wiki.write("scratch", "# Scratch\n\nNothing here.\n")
    page.goto("/page/scratch")
    page.evaluate("""async ([text, opts]) => {
        const { markdownSurface } = await import('/public/js/surface-markdown.js');
        const t = document.createElement('textarea');
        t.id = 'surface-md';
        t.rows = 5;
        document.body.prepend(t);
        window.surfaceMd = markdownSurface(t, opts);
        window.surfaceMdInputs = 0;
        window.surfaceMd.onInput(() => { window.surfaceMdInputs++; });
        window.surfaceMd.setText(text);
    }""", [text, opts])
    return page.locator("#surface-md")


def surface_md(page, js, arg=None):
    """The value of js, an expression over s (the surface) and arg."""
    return page.evaluate(f"([arg]) => {{ const s = window.surfaceMd; return {js}; }}", [arg])


def surface_md_inputs(page):
    return page.evaluate("window.surfaceMdInputs")


def test_set_text_is_no_edit(page, wiki):
    field = surface_md_make(page, wiki, "one")
    surface_md(page, "s.focus()")
    page.keyboard.press("Control+z")
    expect(field).to_have_value("one")
    assert surface_md(page, "s.getText()") == "one"
    assert surface_md_inputs(page) == 0


def test_on_input_fires_on_typing(page, wiki):
    field = surface_md_make(page, wiki)
    surface_md(page, "s.focus()")
    page.keyboard.type("hi")
    expect(field).to_have_value("hi")
    assert surface_md_inputs(page) == 2


def test_apply_text_is_one_undo_step_keeping_the_caret(page, wiki):
    field = surface_md_make(page, wiki, "a\nb\nc")
    surface_md(page, "(s.focus(), s.placeCaret(5))")
    surface_md(page, "s.applyText(arg)", "a\nB is new\nc")
    expect(field).to_have_value("a\nB is new\nc")
    assert surface_md(page, "s.caretOffset()") == 12
    assert surface_md_inputs(page) == 1
    page.keyboard.press("Control+z")
    expect(field).to_have_value("a\nb\nc")


def test_apply_text_sets_the_text_where_the_field_cant_have_the_focus(page, wiki):
    field = surface_md_make(page, wiki, "a\nb")
    page.evaluate("""() => {
        const d = document.createElement('dialog');
        const i = document.createElement('input');
        i.id = 'surface-md-dialog-input';
        d.append(i);
        document.body.append(d);
        d.showModal();
        i.focus();
    }""")
    surface_md(page, "s.applyText(arg)", "a\nB")
    expect(field).to_have_value("a\nB")
    expect(page.locator("#surface-md-dialog-input")).to_be_focused()
    expect(page.locator("#surface-md-dialog-input")).to_have_value("")


def test_toggle_checkbox_at_is_undoable_and_keeps_caret_and_scroll(page, wiki):
    text = "- [ ] a\n" + "line\n" * 40 + "- [ ] b"
    field = surface_md_make(page, wiki, text)
    surface_md(page, "(s.focus(), s.placeCaret(2), s.element.scrollTop = 30)")
    at = text.rindex("[ ]") + 1
    surface_md(page, "s.toggleCheckboxAt(arg)", at)
    want = text[:at] + "x" + text[at + 1:]
    expect(field).to_have_value(want)   # no <!--d:…--> stamp
    assert surface_md(page, "[s.caretOffset(), s.element.scrollTop]") == [2, 30]
    assert surface_md_inputs(page) == 1
    page.keyboard.press("Control+z")
    expect(field).to_have_value(text)


def test_toggle_checkbox_at_a_mark_not_there_changes_nothing(page, wiki):
    field = surface_md_make(page, wiki, "- [ ] a")
    surface_md(page, "s.toggleCheckboxAt(0)")
    expect(field).to_have_value("- [ ] a")
    assert surface_md_inputs(page) == 0


@pytest.mark.parametrize("at_end, caret", [(True, 5), (False, 1)])
def test_focus_at_end(page, wiki, at_end, caret):
    field = surface_md_make(page, wiki, "hello")
    surface_md(page, "s.placeCaret(1)")
    page.locator("body").click(position={"x": 5, "y": 300})
    assert surface_md(page, "s.hasFocus()") is False
    surface_md(page, "s.focus({ atEnd: arg })", at_end)
    expect(field).to_be_focused()
    assert surface_md(page, "s.hasFocus()") is True
    assert surface_md(page, "s.caretOffset()") == caret


def test_selected_block_inline_and_its_undo(page, wiki):
    field = surface_md_make(page, wiki, "Buy milk today")
    surface_md(page, "(s.focus(), s.element.setSelectionRange(3, 9))")   # " milk "
    block = surface_md(page, "(window.surfaceMdBlock = s.selectedBlock(), "
                             "{ inline: window.surfaceMdBlock.inline, lines: window.surfaceMdBlock.lines })")
    assert block == {"inline": True, "lines": ["milk"]}
    surface_md(page, "(window.surfaceMdPlaced = window.surfaceMdBlock.replace('[[task:ab]]'), 0)")
    expect(field).to_have_value("Buy [[task:ab]] today")
    assert surface_md(page, "window.surfaceMdPlaced.text()") == "[[task:ab]]"
    assert surface_md(page, "s.caretOffset()") == len("Buy [[task:ab]]")
    surface_md(page, "(window.surfaceMdPlaced.replace('milk'), 0)")
    expect(field).to_have_value("Buy milk today")


@pytest.mark.parametrize("sel, lines", [((2, 4), ["b"]), ((0, 3), ["a", "b"]), ((3, 3), ["b"])])
def test_selected_block_lines(page, wiki, sel, lines):
    field = surface_md_make(page, wiki, "a\nb\nc")
    surface_md(page, "(s.focus(), s.element.setSelectionRange(...arg))", list(sel))
    block = surface_md(page, "(window.surfaceMdBlock = s.selectedBlock(), "
                             "{ inline: window.surfaceMdBlock.inline, lines: window.surfaceMdBlock.lines })")
    assert block == {"inline": False, "lines": lines}
    surface_md(page, "(window.surfaceMdBlock.replace('X'), 0)")
    expect(field).to_have_value("a\nb\nc".replace("\n".join(lines), "X", 1))
    page.keyboard.press("Control+z")
    expect(field).to_have_value("a\nb\nc")


@pytest.mark.parametrize("at, got", [(8, "Some page"), (1, None), (len("see [[Some page]] x"), None)])
def test_wikilink_at_caret(page, wiki, at, got):
    surface_md_make(page, wiki, "see [[Some page]] x")
    surface_md(page, "s.placeCaret(arg)", at)
    assert surface_md(page, "s.wikilinkAtCaret()") == got


def test_caret_moves_are_told_while_focused(page, wiki):
    surface_md_make(page, wiki, "abcdef")
    page.evaluate("() => { window.surfaceMdMoves = []; "
                  "window.surfaceMd.onCaretMove(() => window.surfaceMdMoves.push(window.surfaceMd.caretOffset())); }")
    surface_md(page, "(s.focus(), s.placeCaret(3))")
    wait_until(page, lambda: 3 in page.evaluate("window.surfaceMdMoves"))
    assert surface_md(page, "s.caretOffset()") == 3


def test_read_only_and_disabled(page, wiki):
    field = surface_md_make(page, wiki, "x")
    surface_md(page, "(s.setReadOnly(true), s.focus({ atEnd: true }))")
    page.keyboard.type("y")
    expect(field).to_have_value("x")
    surface_md(page, "(s.setReadOnly(false), s.focus({ atEnd: true }))")
    page.keyboard.type("y")
    expect(field).to_have_value("xy")
    assert surface_md(page, "s.disabled") is False
    surface_md(page, "(s.disabled = true, 0)")
    expect(field).to_be_disabled()
    assert surface_md(page, "s.disabled") is True
    surface_md(page, "(s.disabled = false, 0)")
    expect(field).to_be_enabled()


def test_scroll_ratio_and_on_scroll(page, wiki):
    surface_md_make(page, wiki, "line\n" * 100)
    page.evaluate("() => { window.surfaceMdScrolls = 0; window.surfaceMd.onScroll(() => window.surfaceMdScrolls++); }")
    surface_md(page, "(s.element.scrollTop = s.element.scrollHeight, 0)")
    wait_until(page, lambda: page.evaluate("window.surfaceMdScrolls") > 0)
    assert surface_md(page, "s.scrollRatio()") == 1


def test_fit_grows_the_field_keeping_the_scroller(page, wiki):
    surface_md_make(page, wiki, "line\n" * 30)
    assert surface_md(page, "s.element.clientHeight < s.element.scrollHeight") is True
    surface_md(page, "(document.documentElement.scrollTop = 0, s.fit(document.documentElement), 0)")
    assert surface_md(page, "s.element.clientHeight >= s.element.scrollHeight") is True


def test_update_completion_offers_pages(page, wiki):
    surface_md_make(page, wiki, "see [[scr")
    surface_md(page, "(s.focus({ atEnd: true }), s.updateCompletion(), 0)")
    expect(page.locator(".wikilink-ac")).to_contain_text("scratch")
    assert surface_md_inputs(page) == 0


@pytest.mark.parametrize("dialog", [True, False])
def test_task_list_dialog_opt_wires_the_bars_task_list(page, wiki, dialog):
    # On the editor's page, where the list settings dialog is.
    wiki.write("scratch", "# Scratch\n")
    page.goto("/edit/scratch")
    page.evaluate("""async dialog => {
        const { markdownSurface } = await import('/public/js/surface-markdown.js');
        const t = document.createElement('textarea'), bar = document.createElement('div');
        const b = document.createElement('button');
        t.id = 'surface-md';
        b.className = 'fmt-btn';
        b.dataset.fmt = 'tasklist';
        b.id = 'surface-md-tasklist';
        b.textContent = 'Task list';
        bar.append(b);
        document.body.prepend(bar, t);
        window.surfaceMd = markdownSurface(t, { bar, taskListDialog: dialog });
        t.focus();
    }""", dialog)
    page.locator("#surface-md-tasklist").dispatch_event("click")   # the editor's layout covers it
    modal = page.locator("#task-settings-modal-editor")
    if dialog:
        expect(modal).to_be_visible()
        expect(page.locator("#surface-md")).to_have_value("")
    else:
        expect(page.locator("#surface-md")).to_have_value("[[tasks: ]]")
        expect(modal).to_be_hidden()
