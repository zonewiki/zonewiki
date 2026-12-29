"""The markdown surface (public/js/surface-markdown.js): each member of
the editor surface's interface, called on a throwaway textarea of its own,
behaves as the textarea code it stands for did (docs/spec/editor.md, How it
works). Undo goes through the browser's own Ctrl+Z."""

import re

import pytest
from playwright.sync_api import expect

from conftest import wait_until
from tests import settings

# The stamp a tick adds: when it was ticked.
STAMP = r" <!--d:\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d by:" + settings.TEST_USER + "-->"


def surface_md_make(page, wiki, text="", opts="{}"):
    """A page with a textarea #surface-md under markdownSurface (window.surfaceMd),
    holding text, and window.surfaceMdInputs counting its onInput calls."""
    wiki.write("main/scratch", "# Scratch\n\nNothing here.\n")
    page.goto("/page/main/scratch")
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


def surface_md_scroll_page(page, top=200):
    """Make the page tall (a spacer after the field) and scroll it to top."""
    page.evaluate("""top => {
        const d = document.createElement('div');
        d.style.height = '4000px';
        document.body.append(d);
        document.documentElement.scrollTop = top;
    }""", top)
    assert surface_md(page, "document.documentElement.scrollTop") == top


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


def test_apply_text_keeps_the_fields_scroll(page, wiki):
    # Chromium moves no scroll here even without the restore: this holds
    # the contract for a browser (or a later Chromium) that does.
    text = "a\n" + "line\n" * 40 + "z"
    field = surface_md_make(page, wiki, text)
    surface_md(page, "(s.focus(), s.placeCaret(arg), s.element.scrollTop = 30)", 12)   # the caret in view
    surface_md(page, "s.applyText(arg)", text[:-1] + "Z")   # a change far below it
    expect(field).to_have_value(text[:-1] + "Z")
    assert surface_md(page, "[s.caretOffset(), s.element.scrollTop]") == [12, 30]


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
    # Ticked, it records when, as the page view and a task's notes do.
    want = re.compile("^" + re.escape(text[:at] + "x" + text[at + 1:]) + STAMP + "$")
    expect(field).to_have_value(want)
    assert surface_md(page, "[s.caretOffset(), s.element.scrollTop]") == [2, 30]
    assert surface_md_inputs(page) == 1
    page.keyboard.press("Control+z")
    expect(field).to_have_value(text)
    # Unticked, the stamp goes again.
    surface_md(page, "s.setText(arg)", text.replace("- [ ] b", "- [x] b <!--d:2026-12-01T10:00:00-->"))
    surface_md(page, "s.toggleCheckboxAt(arg)", at)
    expect(field).to_have_value(text)


def test_the_tick_key_records_and_takes_back_as_a_click_does(page, wiki):
    text = "- [ ] a\n> 1) [x] b <!--d:2026-12-01T10:00:00-->\nno box\n- [ ] c"
    field = surface_md_make(page, wiki, text)
    _, second, third = text.split("\n", 2)
    surface_md(page, "(s.focus(), s.placeCaret(1))")
    page.keyboard.press("Control+Shift+X")
    ticked = "^- \\[x\\] a" + STAMP + "\n"
    expect(field).to_have_value(re.compile(ticked + re.escape(f"{second}\n{third}") + "$"))
    assert surface_md(page, "s.caretOffset()") == 1
    surface_md(page, "s.placeCaret(s.getText().indexOf('b <'))")
    page.keyboard.press("Control+Shift+X")
    expect(field).to_have_value(re.compile(ticked + re.escape(f"> 1) [ ] b\n{third}") + "$"))
    surface_md(page, "s.placeCaret(s.getText().indexOf('no box'))")    # nothing, the next line's box neither
    page.keyboard.press("Control+Shift+X")
    assert surface_md_inputs(page) == 2
    page.keyboard.press("Control+z")
    page.keyboard.press("Control+z")
    expect(field).to_have_value(text)
    # A field that can't be changed keeps its text, by the key and by a click.
    surface_md(page, "(s.setReadOnly(true), s.placeCaret(1))")
    page.keyboard.press("Control+Shift+X")
    expect(field).to_have_value(text)
    surface_md(page, "s.toggleCheckboxAt(3)")
    expect(field).to_have_value(text)


def test_toggle_checkbox_at_doesnt_scroll_the_page_to_the_field(page, wiki):
    text = "- [ ] a"
    field = surface_md_make(page, wiki, text)
    surface_md_scroll_page(page)   # the field out of view, above
    surface_md(page, "s.toggleCheckboxAt(3)")
    expect(field).to_have_value(re.compile("^- \\[x\\] a" + STAMP + "$"))
    assert surface_md(page, "document.documentElement.scrollTop") == 200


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
    # The editor's field is as tall as its text and the window scrolls: the
    # ratio is how far the window has scrolled through the field.
    surface_md_make(page, wiki, "line\n" * 100)
    surface_md(page, "(s.fit(document.documentElement), 0)")
    assert surface_md(page, "s.scrollRatio()") == 0
    page.evaluate("() => { window.surfaceMdScrolls = 0; window.surfaceMd.onScroll(() => window.surfaceMdScrolls++); }")
    surface_md(page, "(window.scrollTo(0, s.element.getBoundingClientRect().bottom), 0)")
    wait_until(page, lambda: page.evaluate("window.surfaceMdScrolls") > 0)
    assert surface_md(page, "s.scrollRatio()") == 1


def test_scroll_ratio_of_a_field_shorter_than_the_window_stays_at_its_top(page, wiki):
    # A short field in a window that still scrolls: the preview stays at
    # its top, never runs back up as the window scrolls down.
    surface_md_make(page, wiki, "line\n" * 3)
    page.evaluate("() => { const d = document.createElement('div'); d.style.height = '300px'; document.body.prepend(d); }")
    surface_md_scroll_page(page, 100)
    assert surface_md(page, "s.element.getBoundingClientRect().height < window.innerHeight") is True
    assert surface_md(page, "Math.round(s.element.getBoundingClientRect().top)") == 200
    assert surface_md(page, "s.scrollRatio()") == 0
    surface_md(page, "(document.documentElement.scrollTop = 600, 0)")
    assert surface_md(page, "s.scrollRatio()") == 0


def test_fit_grows_the_field_keeping_the_scroller(page, wiki):
    surface_md_make(page, wiki, "line\n" * 100)
    assert surface_md(page, "s.element.clientHeight < s.element.scrollHeight") is True
    surface_md(page, "(s.fit(document.documentElement), 0)")
    assert surface_md(page, "s.element.clientHeight >= s.element.scrollHeight") is True
    # Scrolled to the end of a page as long as the field makes it: measuring
    # lets the height go, which would pull the page back up.
    bottom = surface_md(page, "(document.documentElement.scrollTop = 1e6, "
                              "document.documentElement.scrollTop)")
    assert bottom > 0
    surface_md(page, "(s.setText(s.getText() + 'more\\n'), s.fit(document.documentElement), 0)")
    assert surface_md(page, "document.documentElement.scrollTop") == bottom


def test_update_completion_offers_pages(page, wiki):
    surface_md_make(page, wiki, "see [[scr")
    surface_md(page, "(s.focus({ atEnd: true }), s.updateCompletion(), 0)")
    expect(page.locator(".wikilink-ac")).to_contain_text("scratch")
    assert surface_md_inputs(page) == 0


def test_update_completion_offers_again_after_a_dismissal_left_behind(page, wiki):
    # A tap in the text closes the list for that completion; refreshed
    # outside any completion, the dismissal is forgotten, as an input event
    # forgets it, so back in the same `[[` the list is offered again.
    field = surface_md_make(page, wiki, "x see [[scr")
    surface_md(page, "(s.focus({ atEnd: true }), s.updateCompletion(), 0)")
    ac = page.locator(".wikilink-ac")
    expect(ac).to_be_visible()
    field.dispatch_event("pointerdown")
    field.dispatch_event("click")
    expect(ac).to_be_hidden()
    surface_md(page, "(s.updateCompletion(), 0)")
    expect(ac).to_be_hidden()   # the dismissal holds in the same completion
    surface_md(page, "(s.placeCaret(1), s.updateCompletion(), 0)")
    expect(ac).to_be_hidden()
    surface_md(page, "(s.focus({ atEnd: true }), s.updateCompletion(), 0)")
    expect(ac).to_be_visible()


@pytest.mark.parametrize("dialog", [True, False])
def test_task_list_dialog_opt_wires_the_bars_task_list(page, wiki, dialog):
    # On the editor's page, where the list settings dialog is.
    wiki.write("main/scratch", "# Scratch\n")
    page.goto("/edit/main/scratch")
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
