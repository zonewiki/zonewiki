"""Editor formatting bar: buttons and Ctrl+B/I/K turn the selection into markdown."""

import re

from playwright.sync_api import expect

from conftest import TOUCH_PHONE, box_of, make_list, wait_until
from editor_driver import END, page_editor
from tests import layout
from tests import settings


def _edit(page, wiki, text, sel_start, sel_end=None):
    """Open an editor on `text` (after the H1) with that part selected.

    A test's later editors get pages of their own (fmt-2, fmt-3 …): the
    editor before may still be saving what the test did in it (auto-save
    two seconds after an edit, a save on leaving), and that save landing
    after this write would bring its text back.
    """
    page.fmt_editors = getattr(page, "fmt_editors", 0) + 1
    slug = "main/fmt" if page.fmt_editors == 1 else f"main/fmt-{page.fmt_editors}"
    wiki.write(slug, "# Fmt\n\n" + text)
    page.goto(f"/edit/{slug}")
    editor = page_editor(page)
    off = len("# Fmt\n\n")
    end = sel_start if sel_end is None else sel_end
    editor.select(off + sel_start, off + end)
    return editor


def _body(editor) -> str:
    return editor.text().removeprefix("# Fmt\n\n")


def _click(page, fmt):
    page.locator(f'#format-bar .fmt-btn[data-fmt="{fmt}"]').click()


def test_bold_wraps_unwraps_and_undoes(page, wiki):
    editor = _edit(page, wiki, "make this loud", 10, 14)
    _click(page, "bold")
    assert _body(editor) == "make this **loud**"
    # The word stays selected and the textarea keeps the focus.
    expect(editor.locator).to_be_focused()
    assert editor.selected_text() == "loud"
    _click(page, "bold")
    assert _body(editor) == "make this loud"
    _click(page, "bold")
    page.keyboard.press("Control+z")
    assert _body(editor) == "make this loud"


def test_wrap_leaves_surrounding_spaces_outside(page, wiki):
    editor = _edit(page, wiki, "a word here", 1, 7)   # " word "
    _click(page, "italic")
    assert _body(editor) == "a _word_ here"


def test_shortcuts_without_selection_put_the_cursor_inside(page, wiki):
    editor = _edit(page, wiki, "", 0)
    page.keyboard.press("Control+b")
    page.keyboard.type("bold")
    page.keyboard.press("End")
    page.keyboard.type(" ")
    page.keyboard.press("Control+i")
    page.keyboard.type("it")
    page.keyboard.press("End")
    page.keyboard.type(" ")
    page.keyboard.press("Control+k")
    page.keyboard.type("label")
    assert _body(editor) == "**bold** _it_ [label]()"


def test_strike_and_inline_code(page, wiki):
    editor = _edit(page, wiki, "old cmd", 0, 3)
    _click(page, "strike")
    editor.select(-3, END)
    _click(page, "code")
    assert _body(editor) == "~~old~~ `cmd`"


def test_code_toggles_off_span_content(page, wiki):
    # Selecting the content inside a code span (marks just outside the selection)
    # and clicking Code must remove the wrapping backticks.
    editor = _edit(page, wiki, "`hello`", 1, 6)   # select 'hello' inside the span
    _click(page, "code")
    assert _body(editor) == "hello"


def test_code_wraps_between_adjacent_spans(page, wiki):
    # Selecting text between two adjacent code spans must wrap it in backticks,
    # not eat the neighbouring spans' backtick markers.
    # Regression: check 1 in toggleWrap fired whenever both neighbours were
    # backticks, even when they belonged to two different spans.
    editor = _edit(page, wiki, "`foo`bar`baz`", 5, 8)   # select 'bar'
    _click(page, "code")
    assert _body(editor) == "`foo``bar``baz`"


def test_lists_switch_kind_number_and_toggle_off(page, wiki):
    text = "eggs\nmilk\n\nbread"
    editor = _edit(page, wiki, text, 0, len(text))
    _click(page, "ul")
    assert _body(editor) == "- eggs\n- milk\n\n- bread"
    _click(page, "ol")
    assert _body(editor) == "1. eggs\n2. milk\n\n3. bread"
    _click(page, "task")
    assert _body(editor) == "- [ ] eggs\n- [ ] milk\n\n- [ ] bread"
    _click(page, "task")
    assert _body(editor) == text


def test_list_on_an_empty_line_continues_on_enter(page, wiki):
    editor = _edit(page, wiki, "", 0)
    _click(page, "task")
    page.keyboard.type("first")
    page.keyboard.press("Enter")
    page.keyboard.type("second")
    assert _body(editor) == "- [ ] first\n- [ ] second"


def test_heading_cycles(page, wiki):
    editor = _edit(page, wiki, "Intro\nbody", 2)
    _click(page, "heading")
    assert _body(editor) == "## Intro\nbody"
    _click(page, "heading")
    assert _body(editor) == "### Intro\nbody"
    _click(page, "heading")
    assert _body(editor) == "Intro\nbody"


def test_quote_toggles(page, wiki):
    text = "said this\n\nand that"
    editor = _edit(page, wiki, text, 0, len(text))
    _click(page, "quote")
    assert _body(editor) == "> said this\n>\n> and that"
    _click(page, "quote")
    assert _body(editor) == text


def test_link_from_text_offers_pages(page, wiki):
    wiki.write("main/target-page", "# Target\n")
    editor = _edit(page, wiki, "see the docs", 8, 12)
    _click(page, "link")
    assert _body(editor) == "see the [docs]()"
    item = page.locator(".wikilink-ac-item", has_text="target-page")
    expect(item).to_be_visible()
    item.click()
    assert _body(editor) == "see the [docs](/page/main/target-page)"


def test_link_from_url_asks_for_the_text(page, wiki):
    text = "https://example.com/x"
    editor = _edit(page, wiki, text, 0, len(text))
    _click(page, "link")
    page.keyboard.type("Example")
    assert _body(editor) == "[Example](https://example.com/x)"


def test_wikilink_button(page, wiki):
    wiki.write("main/target-page", "# Target\n")
    editor = _edit(page, wiki, "Target Page", 0, 11)
    _click(page, "wikilink")
    assert _body(editor) == "[[Target Page]]"
    page.keyboard.press("Enter")
    _click(page, "wikilink")
    page.keyboard.type("targ")   # narrows the autocomplete to the one page
    expect(page.locator(".wikilink-ac-item")).to_have_text(["main/target-page"])
    page.keyboard.press("Enter")
    assert _body(editor) == "[[Target Page]]\n[[target-page]]"


def test_code_block_and_table(page, wiki):
    editor = _edit(page, wiki, "ls -l\nText", 0, 5)
    _click(page, "codeblock")
    assert _body(editor) == "```\nls -l\n```\nText"
    page.keyboard.press("Control+End")
    _click(page, "table")
    page.keyboard.type("Name")
    assert _body(editor) == ("```\nls -l\n```\nText\n\n"
                               "| Name | Column 2 |\n| --- | --- |\n|  |  |")


def test_math_inline_in_text_and_a_block_on_lines(page, wiki):
    editor = _edit(page, wiki, "Area x^2 here", 5, 8)
    _click(page, "math")
    assert _body(editor) == "Area $x^2$ here"
    _click(page, "math")   # a second click unwraps
    assert _body(editor) == "Area x^2 here"
    editor = _edit(page, wiki, "Text ", 5)
    _click(page, "math")
    page.keyboard.type("a+b")
    assert _body(editor) == "Text $a+b$"
    editor = _edit(page, wiki, "a = b\\\\\nc = d\nText", 0, 13)
    _click(page, "math")
    assert _body(editor) == "$$\na = b\\\\\nc = d\n$$\nText"
    editor = _edit(page, wiki, "Text\n\nMore", 5)
    _click(page, "math")
    page.keyboard.type("E = mc^2")
    assert _body(editor) == "Text\n$$\nE = mc^2\n$$\nMore"
    expect(page.locator("#editor-preview .math-display .katex")).to_have_count(1)


def test_diagram_starts_a_flowchart_or_fences_the_selection(page, wiki):
    editor = _edit(page, wiki, "Text", 4)
    _click(page, "diagram")
    page.keyboard.type("X --> Y")   # the example's edge is selected
    assert _body(editor) == "Text\n\n```mermaid\nflowchart LR\n    X --> Y\n```"
    expect(page.locator("#editor-preview .mermaid-diagram svg")).to_have_count(1)
    editor = _edit(page, wiki, "graph TD\n  A --> B\nText", 0, 18)
    _click(page, "diagram")
    assert _body(editor) == "```mermaid\ngraph TD\n  A --> B\n```\nText"


def _list_dialog(page):
    """The list settings dialog as the editor shows it, and a field of it by name."""
    dialog = page.locator("#task-settings-modal-editor")
    return dialog, lambda name: dialog.locator(f"#task-settings-{name}-editor")


def test_task_list_asks_what_the_list_shows_and_writes_the_embed(page, wiki):
    # The Task list button shows the dialog a list's ⋯ menu shows, with which
    # list the embed shows, and writes the line it makes. (A pin is no
    # param: a list is pinned on the Tasks page, by whoever pins it.)
    make_list(page, "shop")
    editor = _edit(page, wiki, "Shopping", 8)
    _click(page, "tasklist")
    dialog, field = _list_dialog(page)
    expect(dialog).to_be_visible()
    expect(dialog.locator(".modal-label")).to_have_text("Task list")
    expect(field("list")).to_be_focused()
    # The lists there are, to choose from; nothing set embeds all tasks.
    assert "shop" in dialog.locator("datalist option").evaluate_all("os => os.map(o => o.value)")
    expect(field("where")).to_have_text("[[tasks:]]")
    more = lambda name: dialog.locator(".task-add-field", has_text=name)
    # A page says which tasks and how it looks at them (the tab, the
    # grouping, the filter); what they are (keep, a new task's tags) is set
    # on the list, My tasks or All tasks, never here; WIP limits and tab
    # names are the tabs', in no dialog of settings.
    for name in ("Keep tasks", "Tags of a new task"):
        expect(more(name)).to_be_hidden()
    expect(more("Filter by tag")).to_be_visible()
    field("list").fill("#Garden work")                                # cleaned as a list's name is
    for name in ("Keep tasks", "Tags of a new task"):
        expect(more(name)).to_be_hidden()
    field("view").select_option("open")
    expect(field("where")).to_have_text("[[tasks: list=garden-work view=open]]")   # Open, with Plan
    field("group").select_option("none")
    expect(dialog.locator(".task-settings-pin")).to_have_count(0)
    more("Filter by tag").click()
    field("tag").fill("urgent, -later")
    expect(field("where")).to_have_text("[[tasks: list=garden-work view=open group=none tag=urgent,-later]]")
    # Without the list it is All tasks, and still only the page's.
    field("list").fill("")
    for name in ("Keep tasks", "Tags of a new task"):
        expect(more(name)).to_be_hidden()
    line = "[[tasks: view=open group=none tag=urgent,-later]]"
    expect(field("where")).to_have_text(line)
    dialog.get_by_role("button", name="Insert").click()
    expect(dialog).to_be_hidden()
    assert _body(editor) == "Shopping\n\n" + line
    expect(editor.locator).to_be_focused()
    page.keyboard.press("Control+z")                                  # one step back
    assert _body(editor) == "Shopping"


def test_task_list_dialog_cancelled_writes_nothing(page, wiki):
    editor = _edit(page, wiki, "Shopping", 8)
    _click(page, "tasklist")
    dialog, field = _list_dialog(page)
    field("list").fill("shop")
    page.keyboard.press("Escape")
    expect(dialog).to_be_hidden()
    assert _body(editor) == "Shopping"
    expect(editor.locator).to_be_focused()
    _click(page, "tasklist")
    expect(field("list")).to_have_value("")                           # a fresh dialog
    dialog.get_by_role("button", name="Cancel").click()
    assert _body(editor) == "Shopping"
    # All tasks: the bare embed, on a line of its own under the text.
    _click(page, "tasklist")
    field("list").press("Enter")
    assert _body(editor) == "Shopping\n\n[[tasks:]]"
    page.keyboard.press("Control+s")   # Done: to the page
    page.wait_for_url("**/page/main/fmt")
    expect(page.locator(".tasks-app")).to_have_count(1)


def test_task_list_on_an_embeds_line_changes_that_embed(page, wiki):
    # With the cursor on a [[tasks: …]] the dialog shows its params and
    # writes only what was changed: the rest stays as written, also params
    # the dialog has no field for (pin=, labels=, keep=, new= from before:
    # what the tasks are is set where they are).
    text = "Intro\n\n  [[Tasks: labels=Catalogue,Shopping view=closed pin=default keep=1 new=food]]\n\nOutro"
    editor = _edit(page, wiki, text, 20)
    _click(page, "tasklist")
    dialog, field = _list_dialog(page)
    expect(dialog.locator(".modal-label")).to_have_text("Change the task list")
    expect(field("list")).to_have_value("")
    expect(field("view")).to_have_value("closed")
    for name in ("keep", "new"):
        expect(field(name)).to_be_hidden()
    dialog.locator(".task-add-field", has_text="Filter by tag").click()
    field("tag").fill("weekly")
    dialog.get_by_role("button", name="Change").click()
    assert _body(editor) == ("Intro\n\n  [[tasks: labels=Catalogue,Shopping view=closed pin=default"
                               " keep=1 new=food tag=weekly]]\n\nOutro")
    # Emptied, a param goes.
    _click(page, "tasklist")
    field("tag").fill("")
    field("view").select_option("open")
    field("save").click()
    assert _body(editor) == ("Intro\n\n  [[tasks: labels=Catalogue,Shopping view=open pin=default"
                               " keep=1 new=food]]\n\nOutro")


def test_task_list_reads_a_param_written_twice_or_in_capitals(page, wiki):
    # As the page's list does: a key's case doesn't count, and of two of one
    # key the last value holds, in the first one's place.
    editor = _edit(page, wiki, "[[tasks: TAG=a group=none tag=b]]", 5)
    _click(page, "tasklist")
    dialog, field = _list_dialog(page)
    expect(field("tag")).to_have_value("b")
    expect(field("where")).to_have_text("[[tasks: tag=b group=none]]")


def test_task_list_on_a_lists_embed_changes_what_is_the_pages(page, wiki):
    # An embed of a list: the dialog has the tab, the grouping and the filter.
    # What the line says of the list's own settings (from before they were
    # the list's) has no field, and stays as written.
    text = "[[tasks: list=shop labels=Catalogue,Shopping view=today keep=1 new=food limit=3]]"
    editor = _edit(page, wiki, text, 5)
    _click(page, "tasklist")
    dialog, field = _list_dialog(page)
    expect(field("list")).to_have_value("shop")
    expect(field("view")).to_have_value("today")
    for name in ("keep", "new"):
        expect(field(name)).to_be_hidden()
    field("view").select_option("open")
    field("group").select_option("none")
    dialog.locator(".task-add-field", has_text="Filter by tag").click()
    field("tag").fill("weekly")
    dialog.get_by_role("button", name="Change").click()
    assert _body(editor) == "[[tasks: list=shop labels=Catalogue,Shopping view=open keep=1 new=food limit=3 group=none tag=weekly]]"


def test_task_list_keeps_a_tab_named_by_view(page, wiki):
    # view= naming a tab: the editor's dialog knows no tabs, so it offers
    # the name as written and keeps it when something else changes.
    editor = _edit(page, wiki, "[[tasks: list=shop view=Next_2_days]]", 5)
    _click(page, "tasklist")
    dialog, field = _list_dialog(page)
    expect(field("view")).to_have_value("Next_2_days")
    expect(field("view").locator("option:checked")).to_have_text("Next 2 days")
    field("group").select_option("none")
    dialog.get_by_role("button", name="Change").click()
    assert _body(editor) == "[[tasks: list=shop view=Next_2_days group=none]]"
    # The views' old name is no tab: not offered, the default shown.
    _edit(page, wiki, "[[tasks: list=shop view=focus]]", 5)
    _click(page, "tasklist")
    dialog, field = _list_dialog(page)
    expect(field("view").locator("option")).to_have_text(["Default", "Open"])


def test_inserted_block_keeps_a_blank_line_to_the_text_above(page, wiki):
    # On an empty line right under text the block would join the text's paragraph.
    editor = _edit(page, wiki, "Text\n", 5)
    _click(page, "table")
    assert _body(editor).startswith("Text\n\n| Column 1 |")


def test_button_edit_is_auto_saved(page, wiki):
    editor = _edit(page, wiki, "word", 0, 4)
    _click(page, "bold")
    expect(page.locator("#save-dot")).to_have_class("save-dot unsaved")
    expect(page.locator("#save-dot")).not_to_have_class("save-dot unsaved", timeout=5000)
    assert wiki.read("main/fmt") == "# Fmt\n\n**word**"
    assert _body(editor) == "**word**"


def test_attach_uploads_and_inserts_a_link(page, wiki):
    editor = _edit(page, wiki, "File: ", 6)
    page.locator("#fmt-attach-input").set_input_files(
        {"name": "notes.txt", "mimeType": "text/plain", "buffer": b"hello"})
    editor.expect_text("# Fmt\n\nFile: [notes.txt](_assets/notes.txt)")
    assert (wiki.root / layout.uploads(layout.MAIN, "notes.txt")).read_bytes() == b"hello"


def test_an_attached_html_file_goes_in_as_one_shown(page, wiki):
    editor = _edit(page, wiki, "", 0)
    page.locator("#fmt-attach-input").set_input_files(
        {"name": "report.html", "mimeType": "text/html", "buffer": b"<h1>Sales</h1>"})
    editor.expect_text("# Fmt\n\n![report.html](_assets/report.html)")


def test_an_uploaded_files_name_goes_in_as_text(page, wiki):
    """A file's name is its link's text: no bracket, link or tag of its own."""
    editor = _edit(page, wiki, "File: ", 6)
    page.locator("#fmt-attach-input").set_input_files(
        {"name": "r](https://evil.example/x) <b>[r.txt", "mimeType": "text/plain", "buffer": b"hello"})
    editor.expect_text(re.compile(r"^# Fmt\n\nFile: \[r \(https://evil\.example/x\) &lt;b> r\.txt\]\(_assets/[^()\s]+\)$"))


def test_a_files_name_of_only_brackets_still_gives_a_visible_link(page, wiki):
    """A name that is empty once escaped is written 'file', not an empty link."""
    editor = _edit(page, wiki, "File: ", 6)
    page.locator("#fmt-attach-input").set_input_files(
        {"name": "[]", "mimeType": "text/plain", "buffer": b"hello"})
    editor.expect_text(re.compile(r"^# Fmt\n\nFile: \[file\]\(_assets/[^()\s]+\)$"))


def test_a_refused_upload_says_why(page, wiki, monkeypatch):
    """Over upload-max (413) or with the wiki full (507): the placeholder
    goes and an alert gives the server's message."""
    monkeypatch.setattr(settings, "CONFIG_FILE", "upload-max = 1KB\n")
    editor = _edit(page, wiki, "File: ", 6)
    said = []   # accepted as it opens: an open alert holds the page, and what the test does on it
    page.once("dialog", lambda d: (said.append(d.message), d.accept()))
    with page.expect_event("dialog"):
        page.locator("#fmt-attach-input").set_input_files(
            {"name": "big.bin", "mimeType": "application/octet-stream", "buffer": b"x" * 2000})
    assert "Too large: at most 1 KB" in said[0]
    editor.expect_text("# Fmt\n\nFile: ")
    assert not (wiki.root / layout.uploads(layout.MAIN, "big.bin")).exists()


def test_attach_to_a_private_page_keeps_the_file_private(page, wiki, monkeypatch):
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "token")})
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    wiki.write(layout.own("alice", "fmt"), "# Fmt\n\n")
    page.goto(f"/edit/{layout.own('alice', 'fmt')}")
    page.locator("#fmt-attach-input").set_input_files(
        {"name": "notes.txt", "mimeType": "text/plain", "buffer": b"hello"})
    page_editor(page).expect_text(
        "# Fmt\n\n[notes.txt](_assets/notes.txt)")
    assert (wiki.root / layout.uploads(layout.own("alice"), "notes.txt")).read_bytes() == b"hello"


def test_phone_bar_is_finger_sized_and_scrolls_sideways(new_page, wiki):
    wiki.write("main/fmt", "# Fmt\n")
    phone = new_page(**TOUCH_PHONE)
    phone.goto("/edit/main/fmt")
    bar = phone.locator("#format-bar")
    expect(bar).to_be_visible()
    assert box_of(phone.locator("#format-bar .fmt-btn").first)["height"] >= 40
    # One line that scrolls inside itself, never widening the page.
    assert bar.evaluate("b => b.scrollWidth > b.clientWidth")
    assert phone.evaluate("document.documentElement.scrollWidth") <= 390
    editor = page_editor(phone)
    editor.select(2, 5)   # "Fmt"
    phone.locator('#format-bar .fmt-btn[data-fmt="bold"]').tap()
    editor.expect_text("# **Fmt**\n")


def test_bar_sits_close_above_the_textarea(new_page, wiki):
    # A phone: the editor's bar, which holds it, is above the text, with
    # no more than the page's file row between them.
    wiki.write("main/fmt", "# Fmt\n")
    page = new_page(**TOUCH_PHONE)
    page.goto("/edit/main/fmt")
    band = box_of(page.locator(".edit-bar:has(> #format-bar)"))
    ta = box_of(page_editor(page).locator)
    meta = box_of(page.locator(".page-file-row"))
    assert band["y"] + band["height"] <= meta["y"] and 0 <= ta["y"] - (meta["y"] + meta["height"]) <= 32, (band, meta, ta)


def test_whole_bar_fits_beside_the_preview_on_a_laptop(new_page, wiki):
    # Regression: at 1280px the editor (half the window, the preview beside
    # it) was too narrow for every button; the last ones had to be scrolled to.
    wiki.write("main/fmt", "# Fmt\n")
    page = new_page(viewport={"width": 1280, "height": 800})
    page.goto("/edit/main/fmt")
    bar = page.locator("#format-bar")
    assert bar.evaluate("b => b.scrollWidth <= b.clientWidth")
    expect(page.locator('#format-bar [data-fmt="wikilink"]')).to_have_text("[[]]")


def test_on_a_phone_done_stays_in_the_top_bar_while_the_preview_is_read(new_page, wiki):
    """A phone's preview is under the text, past the editor's bar's reach:
    scrolled to its end, Done and ⋯ are still in the top bar's row and take
    a tap."""
    wiki.write("main/fmt", "# Fmt\n" + "\nA line of text.\n" * 60)
    page = new_page(**TOUCH_PHONE)
    page.goto("/edit/main/fmt")
    done, top = page.get_by_role("button", name="Done", exact=True), page.locator(".top-bar")
    at_rest = box_of(done)
    page.get_by_role("button", name="Preview").tap()
    expect(page.locator(".preview-pane.visible")).to_be_visible()
    expect(page.locator(".preview-pane p").nth(59)).to_be_attached()
    page.evaluate("scrollTo(0, document.documentElement.scrollHeight)")
    wait_until(page, lambda: page.locator(".edit-bar").evaluate("b => b.getBoundingClientRect().y") < -100)
    assert box_of(done) == at_rest, (box_of(done), at_rest)
    assert box_of(top)["y"] <= at_rest["y"] and at_rest["y"] + at_rest["height"] <= box_of(top)["y"] + box_of(top)["height"]
    for b in (done, page.locator(".edit-bar .page-menu-btn"), page.get_by_role("button", name="Preview")):
        assert b.evaluate("b => { const r = b.getBoundingClientRect(); return b.contains(document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2)); }")


def test_the_bar_is_in_the_editors_bar_at_every_width(page, wiki):
    """The formatting bar is in the editor's bar: on a wide screen before
    Done and ⋯, and narrowed to a phone's width alone in it, from side to
    side (Done is in the top bar's row there, above it), nothing wider
    than the window."""
    wiki.write("main/fmt", "# Fmt\n")
    page.goto("/edit/main/fmt")
    bar = page.locator("#format-bar")
    def in_the_band(phone=False):
        expect(page.locator(".edit-bar > #format-bar")).to_be_visible()
        band, done = box_of(page.locator(".edit-bar")), box_of(page.get_by_role("button", name="Done", exact=True))
        first = box_of(bar.locator(".fmt-btn").first)
        assert band["y"] <= first["y"] and first["y"] + first["height"] <= band["y"] + band["height"], (band, first)
        at = box_of(bar)
        if phone:
            top = box_of(page.locator(".top-bar"))
            assert top["y"] <= done["y"] and done["y"] + done["height"] <= top["y"] + top["height"] <= band["y"] + 1, (top, done, band)
        else:
            assert at["x"] + at["width"] <= done["x"], "clear of Done"
        return band
    in_the_band()
    assert bar.evaluate("b => b.scrollWidth <= b.clientWidth")
    page.set_viewport_size({"width": 390, "height": 844})
    band = in_the_band(phone=True)
    assert band["x"] == 0 and band["width"] == 390, band
    assert bar.evaluate("b => b.scrollWidth > b.clientWidth")
    assert page.evaluate("document.documentElement.scrollWidth") == 390
    expect(page.get_by_role("button", name="Preview")).to_be_in_viewport()
    page.set_viewport_size({"width": 1280, "height": 800})
    in_the_band()
    editor = page_editor(page)
    editor.select(2, 5)   # "Fmt"
    bar.locator('.fmt-btn[data-fmt="bold"]').click()
    editor.expect_text("# **Fmt**\n")


def hint_scrolls(page, bar_css, field):
    """A bar that scrolls sideways shows › at its end, not ‹ at its start; a
    tap on › scrolls it on and keeps the text's focus; at its end only ‹
    shows; a tap on ‹ goes back."""
    bar = page.locator(bar_css)
    start, end = page.locator(f".scroll-hint-start:has(+ {bar_css})"), page.locator(f"{bar_css} + .scroll-hint-end")
    expect(end).to_be_visible()
    expect(start).to_be_hidden()
    # Over the bar's end, in the band, and it takes the tap.
    b, e = box_of(bar), box_of(end)
    assert abs(e["x"] + e["width"] - (b["x"] + b["width"])) <= 1 and abs(e["y"] - b["y"]) <= 1, (e, b)
    assert end.evaluate("a => a === document.elementFromPoint(a.getBoundingClientRect().right - 8, a.getBoundingClientRect().y + 8)")
    assert end.get_attribute("aria-hidden") == "true"
    end.tap()
    wait_until(page, lambda: bar.evaluate("b => b.scrollLeft") > 50)
    expect(start).to_be_visible()
    s = box_of(start)
    assert abs(s["x"] - b["x"]) <= 1 and abs(s["y"] - b["y"]) <= 1, (s, b)
    expect(field).to_be_focused()
    bar.evaluate("b => { b.style.scrollBehavior = 'auto'; b.scrollLeft = b.scrollWidth; }")
    expect(end).to_be_hidden()
    expect(start).to_be_visible()
    start.tap()
    wait_until(page, lambda: bar.evaluate("b => b.scrollLeft < b.scrollWidth - b.clientWidth - 50"))
    expect(end).to_be_visible()


def test_on_a_phone_the_bar_shows_where_it_scrolls(new_page, wiki):
    """The phone's formatting bar is wider than the screen: its edges with
    buttons beyond them fade under an arrow (js/scrollhint.js); a wide
    screen's bar fits, and shows none."""
    wiki.write("main/fmt", "# Fmt\n")
    page = new_page(**TOUCH_PHONE)
    page.goto("/edit/main/fmt")
    field = page_editor(page).locator
    field.focus()
    hint_scrolls(page, "#format-bar", field)
    wide = new_page(viewport={"width": 1440, "height": 900})
    wide.goto("/edit/main/fmt")
    expect(wide.locator("#format-bar")).to_be_visible()
    assert wide.locator("#format-bar").evaluate("b => b.scrollWidth <= b.clientWidth")
    expect(wide.locator(".scroll-hint:visible")).to_have_count(0)
