"""The browser tests reach Zonewiki's markdown fields through a driver.

The page editor has two surfaces: the markdown one (a textarea) and the
visual one (js/visual/surface.js); a task's notes and its comment field are
textareas. So a test doesn't address the field itself: it asks
page_editor(page), task_notes(scope) or task_comment(scope) for the field's
text, to put text in, to type, to select and to press keys, and each of
those is written here, once per surface.

page_editor waits until the editor has settled on its surface
(#editor-form[data-surface], set by js/editor.js once the visual one has
loaded or fallen back) and gives a MarkdownField or a VisualField. A test
marked @pytest.mark.both_surfaces runs on each (the editor_surface fixture,
tests/e2e/conftest.py); what only a textarea has (a caret as an offset in
the text, a selection by offsets, a value set without an event) raises
MarkdownOnly on the visual one.

A test that checks the field as an element on purpose (its font size,
its box, a property only a textarea has) uses the field's locator.

Timing is the textarea's own: set_text is Playwright's fill (one input
event), type is press_sequentially (key by key at the caret), and the
expect_… methods wait as expect() does.
"""

import re
import time
from typing import NamedTuple

from playwright.sync_api import Error as PlaywrightError, expect

# select(…, END): the end of the text.
END = "end"

# Puts the selection from start to end ("end" for the text's end, a negative
# number counting back from it), after focusing the field when asked.
_SELECT = """(ta, [start, end, focus]) => {
    const n = ta.value.length;
    const at = i => i === 'end' ? n : i < 0 ? n + i : i;
    if (focus) ta.focus();
    ta.setSelectionRange(at(start), at(end));
}"""

# Puts the caret right after the first occurrence of a text, or selects
# that occurrence (select), after focusing the field.
_CARET_AFTER = """(ta, [text, select]) => {
    const i = ta.value.indexOf(text);
    if (i < 0) throw new Error('not in the field: ' + text);
    ta.focus();
    ta.setSelectionRange(select ? i : i + text.length, i + text.length);
}"""


class CaretSpot(NamedTuple):
    """Where the caret is, as a person sees it: up to n characters of its
    line before it and after it (the line as the surface holds it: the
    markdown line, the visual editor's block), and the viewport y of the
    caret's line (its top, in CSS pixels)."""
    before: str
    after: str
    top: float


# The markdown caret's spot: its line around it, and its line's top in the
# viewport (the field's top, less its scroll, plus the line's place in the
# text as the editor measures it: completion.js's textCoords).
_MARKDOWN_SPOT = """async (ta, n) => {
    const { textCoords } = await import('/public/js/completion.js');
    const v = ta.value, c = ta.selectionStart;
    const start = v.lastIndexOf('\\n', c - 1) + 1;
    let end = v.indexOf('\\n', c);
    if (end < 0) end = v.length;
    const top = ta.getBoundingClientRect().top - ta.scrollTop + textCoords(ta, [c])[0].top;
    return [v.slice(Math.max(start, c - n), c), v.slice(c, Math.min(end, c + n)), top];
}"""


# The viewport y of the line that holds a text's first occurrence (its
# top, in CSS pixels), measured as _MARKDOWN_SPOT measures the caret's.
_MARKDOWN_TEXT_TOP = """async (ta, text) => {
    const { textCoords } = await import('/public/js/completion.js');
    const i = ta.value.indexOf(text);
    if (i < 0) throw new Error('not in the field: ' + text);
    return ta.getBoundingClientRect().top - ta.scrollTop + textCoords(ta, [i])[0].top;
}"""


class MarkdownField:
    """One markdown field, now a textarea."""

    def __init__(self, locator):
        self.locator = locator

    # What it holds.

    def text(self) -> str:
        return self.locator.input_value()

    def expect_text(self, value, **kw):
        """Waits until the field holds value (a string or a pattern)."""
        expect(self.locator).to_have_value(value, **kw)

    def expect_not_text(self, value, **kw):
        expect(self.locator).not_to_have_value(value, **kw)

    def expect_read_only(self):
        """Waits until the field takes no text."""
        expect(self.locator).to_have_js_property("readOnly", True)

    def caret(self) -> int:
        return self.locator.evaluate("ta => ta.selectionStart")

    def selected_text(self) -> str:
        return self.locator.evaluate("ta => ta.value.slice(ta.selectionStart, ta.selectionEnd)")

    def caret_spot(self, n: int = 12) -> CaretSpot:
        """The caret's spot: n characters of its line on each side, its
        line's viewport y."""
        return CaretSpot(*self.locator.evaluate(_MARKDOWN_SPOT, n))

    def selection_backward(self) -> bool:
        """Whether the selection runs backward (its head, where the caret
        shows, before its anchor)."""
        return self.locator.evaluate("ta => ta.selectionDirection === 'backward'")

    def text_top(self, text: str) -> float:
        """The viewport y of the line that holds the first occurrence of
        text: where a person reading that line sees it."""
        return self.locator.evaluate(_MARKDOWN_TEXT_TOP, text)

    # Changing it.

    def set_text(self, value: str):
        """Replaces all the text, as one input event (Playwright's fill)."""
        self.locator.fill(value)

    def set_text_without_input(self, value: str):
        """Replaces the text without any event, as a script of the page
        would that doesn't tell the editor."""
        self.locator.evaluate("(ta, v) => { ta.value = v; }", value)

    def type(self, text: str):
        """Types at the caret, key by key (focusing the field first)."""
        self.locator.press_sequentially(text)

    def insert(self, text: str):
        """Puts text in place of the selection as the browser's own edit
        (insertText: one undoable input), focusing the field first."""
        self.locator.evaluate("(ta, t) => { ta.focus(); document.execCommand('insertText', false, t); }", text)

    def press(self, key: str):
        self.locator.press(key)

    # The caret and the selection.

    def click(self, **kw):
        self.locator.click(**kw)

    def focus(self):
        self.locator.focus()

    def blur(self):
        self.locator.evaluate("ta => ta.blur()")

    def select(self, start, end=None, focus: bool = False):
        """Selects from start to end (a caret at start without an end);
        END is the text's end, a negative number counts back from it."""
        self.locator.evaluate(_SELECT, [start, start if end is None else end, focus])

    def select_all(self):
        """Focuses the field and selects all its text."""
        self.locator.evaluate("ta => { ta.focus(); ta.select(); }")

    def caret_after(self, text: str):
        """Focuses the field and puts the caret right after the first
        occurrence of text."""
        self.locator.evaluate(_CARET_AFTER, [text, False])

    def select_text(self, text: str):
        """Focuses the field and selects the first occurrence of text."""
        self.locator.evaluate(_CARET_AFTER, [text, True])


class MarkdownOnly(Exception):
    """What only the markdown surface (a textarea) can do, asked of the
    visual one."""


# The live surface, as editor.js exports it (the module the page loaded:
# zonewiki.js imports ./js/editor.js, so the same URL is the same module).
_LIVE = "const s = (await import('/public/js/editor.js')).editorSurface;"

# Puts the caret right after the first occurrence of a text in the doc's
# text (one text node: not across a mark's edge), or selects that
# occurrence (select), and focuses the editor.
_VISUAL_CARET_AFTER = """async ([text, select]) => {
    %s
    const ed = s.editor;
    let at = -1;
    ed.state.doc.descendants((node, pos) => {
        if (at >= 0 || !node.isText) return at < 0;
        const i = node.text.indexOf(text);
        if (i >= 0) at = pos + i + text.length;
    });
    if (at < 0) throw new Error('not in the editor: ' + text);
    ed.view.focus();   // now: Tiptap's focus command waits for the next frame, and keys before it go elsewhere
    ed.commands.setTextSelection(select ? { from: at - text.length, to: at } : at);
}""" % _LIVE


# Selects from the start of a text (past skip others) to the end of a later one (each in one
# text node), backward or not, and focuses the editor.
_VISUAL_SELECT_ACROSS = """async ([start, end, backward, skip]) => {
    %s
    const ed = s.editor;
    let from = -1, to = -1;
    ed.state.doc.descendants((node, pos) => {
        if (to >= 0 || !node.isText) return to < 0;
        if (from < 0) {
            const i = node.text.indexOf(start);
            if (i < 0 || skip-- > 0) return false;
            from = pos + i;
        }
        const j = node.text.indexOf(end, Math.max(0, from + start.length - pos));
        if (j >= 0) to = pos + j + end.length;
    });
    if (to < 0) throw new Error('not in the editor: ' + start + ' … ' + end);
    ed.view.focus();
    const { selection, tr } = ed.state, Sel = selection.constructor;
    ed.view.dispatch(tr.setSelection(Sel.create(ed.state.doc, backward ? to : from, backward ? from : to)));
}""" % _LIVE


# The visual caret's spot: its block's text around it (a leaf inline node
# as U+FFFC), and its line's top in the viewport (ProseMirror's coordsAtPos).
_VISUAL_SPOT = """async n => {
    %s
    const { view } = s.editor, { $head, head } = view.state.selection;
    const block = $head.parent, at = $head.parentOffset;
    return [block.textBetween(Math.max(0, at - n), at, '', '\\ufffc').slice(-n),
            block.textBetween(at, Math.min(block.content.size, at + n), '', '\\ufffc').slice(0, n),
            view.coordsAtPos(head).top];
}""" % _LIVE


# The viewport y of the line where a text first occurs in the doc's text
# (one text node, as _VISUAL_CARET_AFTER finds it).
_VISUAL_TEXT_TOP = """async text => {
    %s
    const { view } = s.editor;
    let at = -1;
    view.state.doc.descendants((node, pos) => {
        if (at >= 0 || !node.isText) return at < 0;
        const i = node.text.indexOf(text);
        if (i >= 0) at = pos + i;
    });
    if (at < 0) throw new Error('not in the editor: ' + text);
    return view.coordsAtPos(at).top;
}""" % _LIVE


class VisualField:
    """The page editor's visual surface. Read and changed through the live
    surface (editor.js's editorSurface), so a swap to markdown meanwhile
    (Merge by hand) is followed; keys go through the browser."""

    def __init__(self, scope):
        self.page = getattr(scope, "page", scope)
        self.locator = scope.locator("#editor-form .zv-host [contenteditable=true]")   # not a leaf inline node's (a soft break: false)

    def _live(self, body: str, arg=None):
        return self.page.evaluate("async a => { %s %s }" % (_LIVE, body), arg)

    # What it holds.

    def text(self) -> str:
        return self._live("return s ? s.getText() : null;")   # null while a reloaded page loads

    def _wait_text(self, value, want: bool, timeout: float):
        match = (lambda t: t is not None and value.search(t) is not None) if isinstance(value, re.Pattern) \
            else (lambda t: t == value)
        end = time.monotonic() + timeout / 1000
        while True:
            try:
                got = self.text()
            except PlaywrightError as e:   # the page left meanwhile (Reload theirs)
                if "context was destroyed" not in str(e):
                    raise
                got = None
            if match(got) == want:
                return
            if time.monotonic() > end:
                raise AssertionError(f"the visual editor's text {'is not' if want else 'is still'} "
                                     f"{value!r}: {got!r}")
            self.page.wait_for_timeout(100)

    def expect_text(self, value, timeout: float = 5000):
        """Waits until the editor's text is value (a string or a pattern,
        searched as expect's to_have_value does)."""
        self._wait_text(value, True, timeout)

    def expect_not_text(self, value, timeout: float = 5000):
        self._wait_text(value, False, timeout)

    def caret(self) -> int:
        raise MarkdownOnly("caret(): the visual editor's caret is no offset in the text")

    def caret_spot(self, n: int = 12) -> CaretSpot:
        """The caret's spot: n characters of its block on each side, its
        line's viewport y."""
        return CaretSpot(*self.page.evaluate(_VISUAL_SPOT, n))

    def selection_backward(self) -> bool:
        """Whether the selection runs backward (its head before its anchor)."""
        return self._live("const { anchor, head } = s.editor.state.selection; return head < anchor;")

    def text_top(self, text: str) -> float:
        """The viewport y of the line where text first occurs."""
        return self.page.evaluate(_VISUAL_TEXT_TOP, text)

    def selected_text(self) -> str:
        return self._live("const { from, to } = s.editor.state.selection;"
                          "return s.editor.state.doc.textBetween(from, to, '\\n');")

    # Changing it.

    def set_text(self, value: str):
        """Replaces all the text as one undoable input (the unsaved dot,
        auto-save), focused: the surface's applyText. A merge, not an edit:
        each block is kept as given and written back byte for byte, never
        through the serializer, and the selection isn't one a user made. So
        a test of what the visual editor writes types (type, press) instead.
        (Not a paste: Tiptap reads a pasted text/plain as plain paragraphs,
        not markdown.)"""
        self.select_all()
        self._live("s.applyText(a);", value)

    def set_text_without_input(self, value: str):
        raise MarkdownOnly("set_text_without_input(): the visual editor has no value to set behind its back")

    def type(self, text: str):
        """Types at the caret, key by key (focusing the editor first)."""
        self.locator.press_sequentially(text)

    def insert(self, text: str):
        """Puts text in place of the selection as the browser's own edit,
        focusing the editor first."""
        self.locator.focus()
        self.page.keyboard.insert_text(text)

    def press(self, key: str):
        self.locator.press(key)

    # The caret and the selection.

    def click(self, **kw):
        self.locator.click(**kw)

    def focus(self):
        self._live("s.editor.view.focus();")

    def blur(self):
        self.locator.evaluate("el => el.blur()")

    def select(self, start, end=None, focus: bool = False):
        raise MarkdownOnly("select(): the visual editor's selection is no offsets in the text")

    def select_all(self):
        """Focuses the editor and selects all its text."""
        self._live("s.editor.view.focus(); s.editor.commands.selectAll();")

    def caret_after(self, text: str):
        """Focuses the editor and puts the caret right after the first
        occurrence of text (as it reads, not as markdown)."""
        self.page.evaluate(_VISUAL_CARET_AFTER, [text, False])

    def select_text(self, text: str):
        """Focuses the editor and selects the first occurrence of text (as
        it reads, within one text node)."""
        self.page.evaluate(_VISUAL_CARET_AFTER, [text, True])

    def select_across(self, start: str, end: str, backward: bool = False, skip: int = 0):
        """Focuses the editor and selects from the start of the first
        occurrence of start (past skip others) to the end of the first
        occurrence of end after it (each within one text node, so across
        blocks), the head at the start where backward."""
        self.page.evaluate(_VISUAL_SELECT_ACROSS, [start, end, backward, skip])


# The surface a test runs on (the editor_surface fixture, when the test
# is parametrised over it), None otherwise: page_editor checks the page
# opened in it, so a visual run that fell back to markdown can't pass as
# a second markdown run.
WANTED = None

# Whether page_editor has seen this document before (set on its first look).
_SEEN = "() => { const seen = !!window.zoneDriverSeen; window.zoneDriverSeen = true; return seen; }"

# Merge by hand's swap: the one way a visual run is in markdown by design.
_HAND_MERGE_NOTE = "Merging by hand is done in the markdown editor."

# Two frames: what the editor put off to the next one (Tiptap's focus
# command focuses in a requestAnimationFrame) has happened, so keys
# pressed after it reach the editor, not the page's shortcuts.
_FRAMES = "() => new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r)))"


def page_editor(scope, timeout: float = 10000):
    """The page editor (/edit/…), in a page or a locator: once it has
    settled on its surface and taken the focus it was given, a
    MarkdownField or a VisualField. The first look at a page checks it
    opened in the surface the test runs on (WANTED)."""
    form = scope.locator("#editor-form[data-surface]")
    page = getattr(scope, "page", scope)
    for tries in range(3):
        expect(form).to_have_count(1, timeout=timeout)
        try:
            page.evaluate(_FRAMES)
            surface = form.get_attribute("data-surface")
            seen = page.evaluate(_SEEN)
            break
        except PlaywrightError as e:
            # The page left meanwhile (Reload theirs reloads it): look at the next one.
            if "context was destroyed" not in str(e) or tries == 2:
                raise
    if WANTED and not seen and surface != WANTED:
        note = scope.locator("#editor-note")
        assert WANTED == "visual" and note.is_visible() and note.text_content() == _HAND_MERGE_NOTE, (
            f"the test runs on the {WANTED} editor, the page is in {surface}"
            + (f" ({note.text_content()})" if note.is_visible() else ""))
    if surface == "visual":
        return VisualField(scope)
    return markdown_field(scope)


def markdown_field(scope) -> MarkdownField:
    """The page editor's markdown surface, live or not: behind the visual
    one it is the hidden textarea, not kept in step (for the visual editor's
    own tests, which check just that)."""
    return MarkdownField(scope.locator("#editor-textarea"))


def task_notes(scope) -> MarkdownField:
    """A task's notes in the task dialog."""
    return MarkdownField(scope.locator("#task-edit-desc"))


def task_comment(scope) -> MarkdownField:
    """The task dialog's comment field: the new comment's, or within a
    comment's item the one that edits it."""
    return MarkdownField(scope.locator("#task-edit-comment"))


def composed_key(locator, key: str) -> bool:
    """The key as Safari sends the one that ends an input method's
    composition: after it, told by its keyCode alone. Whether the page left
    it to the browser."""
    return locator.evaluate("(el, key) => el.dispatchEvent(new KeyboardEvent('keydown', "
                            "{ key, keyCode: 229, bubbles: true, cancelable: true, composed: true }))", key)


# The ⋯ menu's switch item, by the editor it switches to.
_SWITCH_ITEM = {"markdown": "Edit as markdown", "visual": "Edit visually"}


def press_tool(page, name: str):
    """Presses the editor's formatting button `name` as a user does: the
    markdown format bar's, or the visual toolbar's, opening its More
    formatting panel first when the bar is folded (too narrow for all)."""
    tool = page.get_by_role("button", name=name).locator("visible=true")
    more = page.get_by_role("button", name="More formatting")
    if tool.count() == 0 and more.is_visible():
        more.click()
    page.get_by_role("button", name=name).locator("visible=true").click()


def switch_editor(page, to: str):
    """Switches the page editor to `to` ("markdown" or "visual") as a user
    does: the page's ⋯, then its item naming that editor (#editor-switch-item),
    which the menu closes on."""
    page.locator(".edit-bar .page-menu-btn").click()
    item = page.locator("#editor-switch-item")
    expect(item).to_have_text(_SWITCH_ITEM[to])
    item.click()
    expect(item).to_be_hidden()


def ask_now(pg, timeout: float = 8000):
    """Makes pg's editor ask now whether its page changed, as it does every
    2 s while someone is at the tab (js/util.js whileUsed, which also asks
    when the tab comes to the front: the visibilitychange this sends), and
    waits for the answer. Its routes for /api/page-hash/ are up to the test
    (an abort there leaves it asking nothing). Gives the answer."""
    with pg.expect_response("**/api/page-hash/**", timeout=timeout) as asked:
        pg.evaluate("document.dispatchEvent(new Event('visibilitychange'))")
    return asked.value


def holds_hash(pg, want):
    """pg's editor saves against the page whose hash is want: its next
    question names it (made once what it asked before was taken)."""
    asked = ask_now(pg).request.url
    assert f"hash={want}" in asked, f"the editor holds another text's hash: {asked}, not {want}"


def is_done(request) -> bool:
    """request is Done's save (or a followed link's): done=1 among its fields."""
    return "/api/save/" in request.url and b'name="done"' in (request.post_data_buffer or b"")


def save_elsewhere(request, slug: str, text: str) -> str:
    """Saves text onto slug as another editor's auto-save does, signed in as
    request is (an APIRequestContext of its own): onto the hash an editor
    opened now holds, so it is no merge on this side. Another person's
    change landing, without a browser for them. Gives the page's new hash."""
    page = request.get(f"/edit/{slug}")
    found = re.search(r'id="section-file-hash" value="([^"]*)"', page.text())
    assert page.ok and found, f"no editor on {slug}: {page.status}"
    res = request.post(f"/api/save/{slug}", form={"content": text, "file_hash": found.group(1), "merge": "1"})
    assert res.ok and not res.json().get("merged"), f"the save onto {slug}: {res.status} {res.text()[:200]}"
    return res.json()["file_hash"]


# ── For the fuzz of several editors (test_together_fuzz.py) ──────────────────
# Read while the page's clock is held (page.clock paused): none of these
# waits for a frame or an element, as page_editor and expect do.

class SelectionSpot(NamedTuple):
    """What a selection holds and which way it was made: backward when its
    head (where the caret is) comes before its anchor."""
    text: str
    backward: bool


_MARKDOWN_SELECTION = """ta => [ta.value.slice(ta.selectionStart, ta.selectionEnd),
                                ta.selectionDirection === 'backward']"""

_VISUAL_SELECTION = """async () => {
    %s
    const { from, to, head, anchor } = s.editor.state.selection;
    return [s.editor.state.doc.textBetween(from, to, '\\n'), head < anchor];
}""" % _LIVE


def selection_spot(field) -> SelectionSpot:
    """The field's selection (empty for a caret) and its direction."""
    if isinstance(field, VisualField):
        return SelectionSpot(*field.page.evaluate(_VISUAL_SELECTION))
    return SelectionSpot(*field.locator.evaluate(_MARKDOWN_SELECTION))


def field_now(page):
    """The page editor's field on the surface it is on now, without
    waiting (page_editor waits for frames, which a held clock never
    draws): after Merge by hand the visual editor's page is in markdown."""
    surface = page.evaluate("() => document.getElementById('editor-form')?.dataset.surface")
    return VisualField(page) if surface == "visual" else markdown_field(page)


def editor_focused(page) -> bool:
    """Whether the focus is in the page editor's field (either surface)."""
    return page.evaluate("() => !!document.activeElement?.closest('#editor-form')")
