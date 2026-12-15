"""The browser tests reach Zonewiki's markdown fields through a driver.

The page editor, a task's notes and its comment field are textareas now;
a visual editor surface is to take their place later, and the same tests
are to run against both. So a test doesn't address the textarea itself:
it asks page_editor(page), task_notes(scope) or task_comment(scope) for the
field's text, to put text in, to type, to select and to press keys, and
each of those is written once, here, where another surface swaps it.

A test that checks the textarea as an element on purpose (its font size,
its box, a property only a textarea has) uses the field's locator.

Timing is the textarea's own: set_text is Playwright's fill (one input
event), type is press_sequentially (key by key at the caret), and the
expect_… methods wait as expect() does.
"""

from playwright.sync_api import expect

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

# Puts the caret right after the first occurrence of a text, after focusing
# the field.
_CARET_AFTER = """(ta, text) => {
    const i = ta.value.indexOf(text);
    if (i < 0) throw new Error('not in the field: ' + text);
    ta.focus();
    ta.setSelectionRange(i + text.length, i + text.length);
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

    def caret(self) -> int:
        return self.locator.evaluate("ta => ta.selectionStart")

    def selected_text(self) -> str:
        return self.locator.evaluate("ta => ta.value.slice(ta.selectionStart, ta.selectionEnd)")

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
        self.locator.evaluate(_CARET_AFTER, text)


def page_editor(scope) -> MarkdownField:
    """The page editor's text (/edit/…), in a page or a locator."""
    return MarkdownField(scope.locator("#editor-textarea"))


def task_notes(scope) -> MarkdownField:
    """A task's notes in the task dialog."""
    return MarkdownField(scope.locator("#task-edit-desc"))


def task_comment(scope) -> MarkdownField:
    """The task dialog's comment field: the new comment's, or within a
    comment's item the one that edits it."""
    return MarkdownField(scope.locator("#task-edit-comment"))
