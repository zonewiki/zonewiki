"""Editor: auto-save, the unsaved indicator, Done, and save-on-navigate."""

import http.client
import re
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

import pytest
from playwright.sync_api import expect

from conftest import _new_page, box_of, list_page, still, wait_until
from editor_driver import END, VisualField, composed_key, is_done, markdown_field, page_editor, task_notes
from tests import layout, settings


def typed_end(typed, surface):
    """What a page typed at its end ends with: the visual editor ends its
    new paragraph with a line break, the markdown one adds nothing."""
    return typed + "\n" if surface == "visual" else typed


@pytest.mark.both_surfaces
def test_autosave_writes_file_without_commit(page, wiki, editor_surface):
    wiki.write("main/notes", "# Notes\n\n")
    wiki.git("add", "-A")
    wiki.git("commit", "-qm", "seed")
    head = wiki.head()

    page.goto("/edit/main/notes")
    editor = page_editor(page)
    expect(editor.locator).to_be_focused()
    dot = page.locator("#save-dot")
    expect(dot).not_to_have_class("save-dot unsaved")

    page.keyboard.press("Control+End")
    page.keyboard.type("typed in the browser")
    expect(dot).to_have_class("save-dot unsaved")

    # Debounced ~2s after the last keystroke, then the dot clears.
    expect(dot).not_to_have_class("save-dot unsaved", timeout=5000)
    assert wiki.read("main/notes").endswith(typed_end("typed in the browser", editor_surface))
    assert wiki.head() == head, "auto-save must not commit"


def test_live_preview_renders_markdown(page, wiki):
    page.goto("/edit/main/preview-me")
    page.keyboard.press("Control+End")
    page.keyboard.type("**bold words**")
    preview = page.locator("#editor-preview")
    expect(preview.locator("strong")).to_have_text("bold words")
    page.keyboard.press("F2")
    expect(preview).to_be_hidden()
    page.keyboard.press("F2")
    expect(preview).to_be_visible()


@pytest.mark.both_surfaces
def test_done_commits_and_shows_page(page, wiki):
    page.goto("/edit/main/fresh")
    page_editor(page)
    page.keyboard.press("Control+End")
    page.keyboard.type("hello from done")
    page.get_by_role("button", name="Done").click()
    page.wait_for_url("**/page/main/fresh")
    expect(page.locator("article.page-content")).to_contain_text("hello from done")
    assert wiki.git("log", "-1", "--format=%s").strip() == "Update main/fresh"


@pytest.mark.both_surfaces
def test_ctrl_s_is_done(page, wiki):
    page.goto("/edit/main/keyed")
    page_editor(page)
    page.keyboard.press("Control+End")
    page.keyboard.type("saved by shortcut")
    page.keyboard.press("Control+s")
    page.wait_for_url("**/page/main/keyed")
    assert "saved by shortcut" in wiki.read("main/keyed")


@pytest.mark.both_surfaces
def test_navigating_away_saves_pending_edit(page, wiki, editor_surface):
    wiki.write("main/draft", "# Draft\n\n")
    page.goto("/edit/main/draft")
    page_editor(page)
    page.keyboard.press("Control+End")
    page.keyboard.type("not yet auto-saved")
    # Leave well inside the 2s debounce: the pagehide beacon must catch it.
    page.goto("/page/main/index")
    page.wait_for_timeout(300)
    assert wiki.read("main/draft").endswith(typed_end("not yet auto-saved", editor_surface))


def test_an_auto_save_and_done_without_a_session_are_not_saved(page, wiki):
    """With the session gone, an auto-save and Done's save, which name their
    page's user, are refused themselves (401), not sent to the login page: the
    dot stays, and the editor stays and says Not saved.
    The text goes with the save on leaving once signed in again."""
    wiki.write("main/draft", "# Draft\n\n")
    page.goto("/edit/main/draft")
    editor = page_editor(page)
    signed_in = page.context.cookies()
    page.context.clear_cookies()
    page.keyboard.press("Control+End")
    with page.expect_response(lambda r: "/api/save/main/draft" in r.url and r.status == 401, timeout=6000):
        page.keyboard.type("typed while signed out")
    # Done's answer taken too: the banner is up from the auto-save already,
    # but the field takes typing again only then. Left before it, the text
    # is kept as the user's draft, not saved (a post cut off may be written).
    with page.expect_response(lambda r: is_done(r.request) and r.status == 401):
        page.get_by_role("button", name="Done").click()
    expect(editor.locator).to_be_editable()
    expect(page.locator("#save-failed")).to_be_visible()
    expect(page.locator("#save-dot")).to_have_class("save-dot unsaved")
    assert "/edit/main/draft" in page.url
    page.context.add_cookies(signed_in)
    # Not settled first: the save on leaving is answered after the page is gone.
    page.goto("/page/main/index", settled=False)
    wait_until(page, lambda: wiki.read("main/draft").endswith("typed while signed out"))


def test_an_auto_save_that_fails_is_told_and_tried_again(page, wiki):
    """An auto-save with no answer (the network gone): the dot stays and
    Not saved says so, once; the save is tried again, and once Zonewiki
    answers the text is written and the notice goes."""
    wiki.write("main/draft", "# Draft\n\n")
    page.goto("/edit/main/draft")
    page_editor(page)
    page.route("**/api/save/main/**", lambda r: r.abort())
    page.keyboard.press("Control+End")
    page.keyboard.type("typed offline")
    notice = page.locator("#save-failed")
    expect(notice).to_contain_text("Not saved: Zonewiki couldn’t be reached.", timeout=6000)
    expect(page.locator("#save-dot")).to_have_class("save-dot unsaved")
    page.unroute("**/api/save/main/**")
    # Tried again after 2 s, then 4 s: within 8 s of the notice.
    expect(notice).to_have_count(0, timeout=10000)
    expect(page.locator("#save-dot")).not_to_have_class("save-dot unsaved")
    assert wiki.read("main/draft").endswith("typed offline")


@pytest.fixture()
def slow_saves(browser, base_url, wiki):
    """A page that reaches Zonewiki through a proxy: auto-saves write the file at
    once, but their answer comes 2.5 seconds later, as over a slow
    connection."""
    upstream = base_url.split("//", 1)[1]

    class Proxy(BaseHTTPRequestHandler):
        def _forward(self):
            body = self.rfile.read(int(self.headers.get("Content-Length") or 0))
            conn = http.client.HTTPConnection(upstream, timeout=30)
            conn.request(self.command, self.path, body or None, dict(self.headers))
            resp = conn.getresponse()
            data = resp.read()
            if self.path.startswith("/api/save/"):
                time.sleep(2.5)
            self.send_response(resp.status)
            for k, v in resp.getheaders():
                if k.lower() not in ("transfer-encoding", "connection", "content-length"):
                    self.send_header(k, v)
            self.send_header("Content-Length", str(len(data)))
            self.end_headers()
            self.wfile.write(data)
            conn.close()

        do_GET = do_POST = do_PUT = do_DELETE = _forward

        def log_message(self, *args):
            pass

    proxy = ThreadingHTTPServer(("127.0.0.1", 0), Proxy)
    threading.Thread(target=proxy.serve_forever, daemon=True).start()
    ctx, pg = _new_page(browser, f"http://127.0.0.1:{proxy.server_port}")
    yield pg
    ctx.close()
    proxy.shutdown()
    assert pg.js_errors == [], f"uncaught JS errors: {pg.js_errors}"


@pytest.mark.both_surfaces
def test_overlapping_autosaves_are_no_conflict(slow_saves, wiki, editor_surface):
    # The second auto-save starts while the first one's answer is still out.
    # It used to send the hash from before the first save and be refused:
    # "File was modified on disk while you were editing."
    page = slow_saves
    wiki.write("main/notes", "# Notes\n\n")
    page.goto("/edit/main/notes")
    page_editor(page)
    page.keyboard.press("Control+End")
    page.keyboard.type("one")
    page.wait_for_timeout(2300)
    page.keyboard.type(" two")
    expect(page.locator("#save-dot")).not_to_have_class("save-dot unsaved", timeout=10000)
    expect(page.locator(".conflict-banner")).to_have_count(0)
    assert wiki.read("main/notes").endswith(typed_end("one two", editor_surface))


@pytest.mark.both_surfaces
def test_done_waits_for_autosave_in_flight(slow_saves, wiki, editor_surface):
    page = slow_saves
    wiki.write("main/notes", "# Notes\n\n")
    page.goto("/edit/main/notes")
    page_editor(page)
    page.keyboard.press("Control+End")
    page.keyboard.type("one")
    page.wait_for_timeout(2300)
    page.keyboard.type(" two")
    page.keyboard.press("Control+s")
    page.wait_for_url("**/page/main/notes", timeout=10000)
    assert wiki.read("main/notes").endswith(typed_end("one two", editor_surface))
    assert wiki.git("log", "-1", "--format=%s").strip() == "Update main/notes"


def test_list_continuation(page, wiki):
    page.goto("/edit/main/lists")
    page.keyboard.press("Control+End")
    page.keyboard.type("- one")
    page.keyboard.press("Enter")
    page.keyboard.type("two")
    page.keyboard.press("Enter")
    page.keyboard.press("Enter")  # empty item exits the list
    page.keyboard.type("after")
    page_editor(page).expect_text("# Lists\n\n- one\n- two\n\nafter")


# Prose brackets, a fenced example and a second bracket on a task line: the
# old client/server counting disagreed with the rendered checkboxes on all of
# these, so a click toggled the wrong line.
TRICKY_TASKS = (
    "# Tasks\n\n"
    "Press [x] to close.\n\n"
    "```\n- [ ] not a real task\n```\n\n"
    "- [ ] first [x] note\n"
    "- [ ] second\n"
)


def tick_and_follow(page, box):
    """Clicks a box of the preview and waits for the preview that follows
    the text. The box is checked from the click itself, so the content the
    preview shows is marked first: the mark goes when it is replaced."""
    page.locator("#editor-preview > *").first.evaluate("el => { el.dataset.before = ''; }")
    box.click()
    expect(page.locator("#editor-preview [data-before]")).to_have_count(0)
    expect(box).to_be_checked()


def test_preview_checkbox_toggles_matching_line(page, wiki):
    wiki.write("main/tasks", TRICKY_TASKS)
    page.goto("/edit/main/tasks")
    boxes = page.locator("#editor-preview .task-list-item-checkbox")
    expect(boxes).to_have_count(2)
    editor = page_editor(page)
    tick_and_follow(page, boxes.nth(0))
    # Ticked, it records when, as the page view does; the next box, after
    # the stamp, is still found where it is now.
    stamp = r" <!--d:\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d by:" + settings.TEST_USER + "-->"
    first = re.escape("- [x] first [x] note") + stamp + "\n"
    editor.expect_text(re.compile(first))
    boxes.nth(1).click()
    editor.expect_text(re.compile("^" + re.escape(TRICKY_TASKS.split("- [ ] first")[0]) + first
                                  + re.escape("- [x] second") + stamp + "\n$"))
    # A real edit: marks unsaved, auto-saves, and is undoable.
    expect(page.locator("#save-dot")).to_have_class("save-dot unsaved")
    expect(page.locator("#save-dot")).not_to_have_class("save-dot unsaved", timeout=5000)
    assert re.search(re.escape("- [x] second") + stamp, wiki.read("main/tasks"))
    editor.focus()
    page.keyboard.press("Control+z")
    page.keyboard.press("Control+z")
    editor.expect_text(TRICKY_TASKS)


def test_page_checkbox_click_persists_matching_line(page, wiki):
    wiki.write("main/tasks", TRICKY_TASKS)
    page.goto("/page/main/tasks")
    boxes = page.locator("article .task-list-item-checkbox")
    expect(boxes).to_have_count(2)
    with page.expect_response("**/api/toggle-checkbox/main/tasks"):
        boxes.nth(0).click()
    content = wiki.read("main/tasks")
    assert "Press [x] to close." in content
    assert "- [ ] not a real task" in content
    assert "- [x] first [x] note" in content
    assert "- [ ] second" in content


@pytest.mark.parametrize("what", ["signed out", "refused", "changed"])
def test_a_page_checkbox_not_saved_goes_back_and_says_why(page, wiki, what):
    """Signed out, or refused for another reason, in the server's words.
    Only the route's own page_changed offers to reload."""
    wiki.write("main/tasks", TRICKY_TASKS)
    page.goto("/page/main/tasks")
    if what == "signed out":
        page.context.clear_cookies()
    else:
        page.route("**/api/toggle-checkbox/**", lambda route: route.fulfill(status=409, **(
            {"json": {"error": "page_changed"}} if what == "changed" else {"body": "Nothing was written.", "content_type": "text/plain; charset=utf-8"})))
    box = page.locator("article .task-list-item-checkbox").nth(0)
    box.click()
    expect(page.get_by_text({"signed out": "Not saved: you’re no longer signed in", "refused": "Nothing was written.",
                             "changed": "The page changed: reload to tick this"}[what])).to_be_visible()
    expect(box).not_to_be_checked()
    assert wiki.read("main/tasks") == TRICKY_TASKS


# Pasting a URL makes a markdown link, and Ctrl+Z undoes it (regression: the
# insert assigned textarea.value, which wiped the browser's undo history).

PASTE = """(url) => {
    const dt = new DataTransfer();
    dt.setData('text/plain', url);
    document.activeElement.dispatchEvent(new ClipboardEvent('paste', {clipboardData: dt, bubbles: true, cancelable: true}));
}"""


def test_url_paste_over_selection_wraps_it_and_undoes(page, wiki):
    wiki.write("main/links", "# Links\n\n")
    page.goto("/edit/main/links")
    editor = page_editor(page)
    page.keyboard.press("Control+End")
    page.keyboard.type("see docs")
    before = editor.text()
    editor.select(-4, END)
    page.evaluate(PASTE, "https://example.com/d")
    editor.expect_text(before[:-4] + "[docs](https://example.com/d)")
    page.keyboard.press("Control+z")
    editor.expect_text(before)
    # The typing before the paste is still on the undo stack too.
    page.keyboard.press("Control+z")
    editor.expect_not_text(before)


def test_url_paste_asks_for_a_name_and_undoes(page, wiki):
    wiki.write("main/links", "# Links\n\n")
    page.goto("/edit/main/links")
    editor = page_editor(page)
    page.keyboard.press("Control+End")
    before = editor.text()
    page.evaluate(PASTE, "https://example.com")
    name = page.locator("#url-name-input")
    expect(name).to_be_focused()
    name.fill("Example")
    name.press("Enter")
    editor.expect_text(before + "[Example](https://example.com)")
    expect(editor.locator).to_be_focused()
    page.keyboard.press("Control+z")
    editor.expect_text(before)


def test_url_paste_in_task_notes_undoes(page, wiki):
    wiki.write("main/tasks", "# Tasks\n\n[[tasks:]]\n")
    page.goto("/page/main/tasks?view=open&group=none")
    page.locator("#task-add-btn").click()
    notes = task_notes(page)
    notes.click()
    notes.type("read ")
    page.evaluate(PASTE, "https://example.com")
    page.locator("#url-name-input").fill("this")
    page.locator("#url-name-input").press("Enter")
    notes.expect_text("read [this](https://example.com)")
    expect(page.locator("#task-edit-modal")).to_be_visible()
    page.keyboard.press("Control+z")
    notes.expect_text("read ")


PASTE_FILE = """(name) => {
    const dt = new DataTransfer();
    dt.items.add(new File(['hello'], name, {type: 'text/plain'}));
    document.activeElement.dispatchEvent(new ClipboardEvent('paste', {clipboardData: dt, bubbles: true, cancelable: true}));
}"""


def undo_until(page, editor, value, tries=5):
    """Ctrl+Z until the editor holds value (an upload is two steps: its
    link, then the placeholder before it); whether it got there."""
    for _ in range(tries):
        page.keyboard.press("Control+z")
        if editor.text() == value:
            return True
    return False


@pytest.mark.parametrize("how", ["paste", "attach"])
def test_an_upload_keeps_the_undo_history(page, wiki, how):
    # Paste, drop and attach once set the textarea's value: the link went
    # in, and Ctrl+Z had nothing left to undo, the typing before it neither.
    wiki.write("main/files", "# Files\n\n")
    page.goto("/edit/main/files")
    editor = page_editor(page)
    page.keyboard.press("Control+End")
    page.keyboard.type("see")
    typed = editor.text()
    if how == "paste":
        page.evaluate(PASTE_FILE, "notes.txt")
    else:
        page.locator("#fmt-attach-input").set_input_files({"name": "notes.txt", "mimeType": "text/plain", "buffer": b"hello"})
    editor.expect_text(typed + "[notes.txt](_assets/notes.txt)")
    expect(editor.locator).to_be_focused()
    assert undo_until(page, editor, typed)
    page.keyboard.press("Control+z")                 # the typing before it, too
    editor.expect_not_text(typed)


@pytest.mark.both_surfaces
def test_a_file_dropped_on_the_editor_is_uploaded_and_linked(page, wiki):
    wiki.write("main/files", "# Files\n\nsee\n")
    page.goto("/edit/main/files")
    editor = page_editor(page)
    editor.caret_after("see")
    files = page.evaluate_handle("""() => {
        const dt = new DataTransfer();
        dt.items.add(new File(['hello'], 'notes.txt', { type: 'text/plain' }));
        return dt;
    }""")
    editor.locator.dispatch_event("drop", {"dataTransfer": files})
    editor.expect_text(re.compile(r"\[notes\.txt\]\(_assets/notes\.txt\)"))
    assert (wiki.root / layout.uploads(name="notes.txt")).read_text() == "hello"


@pytest.mark.both_surfaces
def test_opening_and_leaving_without_an_edit_saves_nothing(page, wiki, editor_surface):
    # Written back untouched, a page's markdown would change (the visual
    # editor's own way of writing it): nothing is posted, nothing written.
    odd = "# Odd page\n\n* star item\n*  two spaces\n\n1) paren list\n\n__strong__ and *em*\n\n\nLast para.\n"
    wiki.write("main/odd", odd)
    wiki.git("add", "-A")
    wiki.git("commit", "-qm", "seed")
    posts = []
    page.on("request", lambda r: posts.append(r.url) if r.method == "POST" and "/api/save/" in r.url else None)
    page.goto("/edit/main/odd")
    editor = page_editor(page)
    assert isinstance(editor, VisualField) == (editor_surface == "visual")
    expect(editor.locator).to_be_focused()
    expect(page.locator("#save-dot")).not_to_have_class(re.compile("unsaved"))
    page.goto("/page/main/odd")
    expect(page.locator(".page-header h1")).to_have_text("Odd page")
    assert posts == []
    assert wiki.read("main/odd") == odd
    assert wiki.git("status", "--porcelain") == ""


def test_the_preview_takes_the_right_columns_place(new_page, wiki):
    # From 1000px wide the preview, shown, takes the right column's place:
    # the card keeps its width, the preview fills the rest, its text
    # at the reading width, a wide table wider. Narrower, it stacks under
    # the card.
    wide_table = "| " + " | ".join(f"Column {i} with a long header" for i in range(8)) + " |\n|" + "---|" * 8 + "\n"
    # Long, so the window scrolls the text and not the preview.
    wiki.write("main/wide", "# Wide\n\n" + ("Words to fill a line. " * 30 + "\n\n") * 12 + wide_table)
    wiki.write("main/other", "# Other\n\n[[wide]]\n")   # a backlink: the right column has something
    page = new_page(viewport={"width": 2200, "height": 900})
    page.goto("/edit/main/wide")
    preview = page.locator("#editor-preview")
    expect(preview.locator("table")).to_be_visible()
    card, pane = box_of(page.locator(".page-col")), box_of(page.locator(".preview-pane"))
    assert abs(card["width"] - 48 * 16) < 1 and pane["x"] > card["x"] + card["width"], (card, pane)
    expect(page.locator(".rail")).to_be_hidden()
    text = box_of(preview.locator("p").first)
    table = box_of(preview.locator("table"))
    assert abs(text["width"] - 42 * 16) < 1 and table["width"] > text["width"] + 100
    # The text is as tall as it is, the window scrolls it; the preview
    # stays where it is, under the top bar and the gap after it, and follows.
    assert markdown_field(page).locator.evaluate("t => t.scrollHeight <= t.clientHeight + 1")
    page.mouse.wheel(0, 600)
    expect(page.locator(".preview-pane")).to_have_css("position", "sticky")
    page.wait_for_function("() => scrollY > 300")
    assert box_of(page.locator(".preview-pane"))["y"] == pane["y"] == box_of(page.locator(".top-bar"))["y"] + 52 + 8
    page.wait_for_function("() => document.querySelector('.preview-pane').scrollTop > 0")
    # Narrower: the preview under the card.
    page.set_viewport_size({"width": 900, "height": 900})
    card, pane = box_of(page.locator(".page-col")), box_of(page.locator(".preview-pane"))
    assert pane["y"] >= card["y"] + card["height"] and abs(pane["x"] - card["x"]) < 40, (card, pane)


@pytest.mark.parametrize("collapsed", [False, True])
def test_the_text_and_its_preview_stand_centred(new_page, wiki, collapsed):
    # The card and the preview's text are one group in the middle of what the
    # sidebar leaves, the top bar as wide; where there is no room to spare
    # they fill it. (The preview's box reaches further, for a wide table.)
    wiki.write("main/garden", "# Garden\n\n" + "Words to fill a line of the page. " * 40 + "\n\n")
    page = new_page(viewport={"width": 1920, "height": 1000})
    page.goto("/page/main/garden")
    if collapsed:
        page.keyboard.press("b")
        expect(page.locator("html")).to_have_class(re.compile("nav-collapsed"))
    page.goto("/edit/main/garden")
    text = page.locator("#editor-preview > p").first
    expect(text).to_be_visible()
    for width in (1000, 1100, 1280, 1440, 1600, 1760, 1920, 2560):
        page.set_viewport_size({"width": width, "height": 1000})
        still(page)
        assert page.evaluate("document.documentElement.scrollWidth") <= width
        nav, bar, card, pane, words = (box_of(at) for at in (
            page.locator(".sidebar"), page.locator(".top-bar"), page.locator(".page-col"), page.locator(".preview-pane"), text))
        assert nav["width"] == (56 if collapsed or width < 1600 else 232), width
        left, right = card["x"] - nav["width"], width - words["x"] - words["width"]
        if words["width"] < 671:         # no room to spare: from side to side, the preview's own side at its right
            assert left <= 32 and abs(right - left - 28) < 1, (width, left, right)
            end = pane["x"] + pane["width"]
        else:
            assert card["width"] == 768 and abs(left - right) < 1, (width, left, right)
            end = words["x"] + words["width"]
        assert abs(bar["x"] - card["x"]) < 1 and abs(bar["x"] + bar["width"] - end) < 1, (width, bar, card, words)
    # A little room to spare goes to the preview's text first.
    page.set_viewport_size({"width": 1652 if collapsed else 1828, "height": 1000})
    still(page)
    assert box_of(text)["width"] == 672
    # Hidden, the card is where the page's is.
    page.keyboard.press("F2")
    expect(page.locator(".preview-pane")).to_be_hidden()
    still(page)
    card = box_of(page.locator(".page-col"))
    page.goto("/page/main/garden")
    assert box_of(page.locator(".page-col"))["x"] == card["x"]


def test_a_task_list_in_the_preview_is_as_wide_as_the_text(new_page, wiki):
    # As on the page, so the text and its preview look centred with one too.
    page = new_page(viewport={"width": 1920, "height": 1000})
    list_page(page, wiki, "main/shop", "# Shop\n\nWhat we need.\n\n[[tasks: list=shop]]\n")
    for width in (1920, 2560):
        page.set_viewport_size({"width": width, "height": 1000})
        for url, within in (("/page/main/shop", ".page-content"), ("/edit/main/shop", "#editor-preview")):
            page.goto(url)
            tasks = page.locator(f"{within} .tasks-app")
            expect(tasks).to_be_visible()
            still(page)
            text, box = box_of(page.locator(f"{within} > p").first), box_of(tasks)
            assert (box["x"], box["width"]) == (text["x"], 672), (width, url, text, box)



def test_date_snippets_use_local_time(new_page, wiki):
    # Regression: /date and /datetime took UTC's day and time
    # (toISOString), so shortly after midnight in Europe /date said
    # yesterday, and /datetime disagreed with /time.
    wiki.write("main/notes", "# Notes\n\n")
    page = new_page(timezone_id="Pacific/Kiritimati")   # UTC+14
    page.clock.set_fixed_time("2026-03-22T23:30:00Z")  # there: 2026-03-23 13:30
    page.goto("/edit/main/notes")
    editor = page_editor(page)
    editor.press("Control+End")
    for snippet in ("/date", " /datetime", " /time"):
        page.keyboard.type(snippet)
        page.keyboard.press("Tab")
    editor.expect_text("# Notes\n\n2026-03-23 2026-03-23 13:30 13:30")


def test_task_notes_complete_page_links(page, wiki):
    # A task's notes and title complete [[ and [text]( like the editor
    # (one implementation, linkAutocomplete in zonewiki.js).
    wiki.write("main/todo", "# Todo\n\n[[tasks:]]\n")
    wiki.write("main/target-page", "# Target\n")
    wiki.write("main/tangent", "# Tangent\n")
    page.goto("/page/main/todo?view=open&group=none")
    page.locator("#task-add-btn").click()
    notes = task_notes(page)
    notes.click()
    page.keyboard.type("see [[ta")
    items = page.locator("#task-edit-modal .wikilink-ac-item")
    expect(items).to_have_text(["main/tangent", "main/target-page"])
    page.keyboard.press("ArrowDown")
    page.keyboard.type("r")          # the list shrinks under the highlight
    expect(items).to_have_text(["main/target-page"])
    page.keyboard.press("Enter")     # still picks it, no new line
    notes.expect_text("see [[target-page]]")   # the list is the page's space's
    page.keyboard.type(" or [docs](tan")
    expect(items).to_have_text(["main/tangent"])
    page.keyboard.press("Tab")
    notes.expect_text("see [[target-page]] or [docs](/page/main/tangent")
    expect(page.locator("#task-edit-modal")).to_be_visible()


def test_a_private_tasks_title_completes_page_links(page, wiki):
    # As its notes: a new task goes to the Inbox, whose links resolve in the
    # user's own space.
    wiki.write("main/target-page", "# Target\n")
    wiki.write(layout.own(settings.TEST_USER, "target-mine"), "# Mine\n")
    page.goto("/tasks?view=open&group=none")
    page.locator("#task-add-btn").click()
    title = page.locator("#task-edit-title")
    title.press_sequentially("see [[target")
    items = page.locator("#task-edit-modal .wikilink-ac-item")
    expect(items).to_have_text([re.compile("^New private page: target"), re.compile("^New shared page: target"),
                                layout.own(settings.TEST_USER, "target-mine"), "main/target-page"])
    items.last.click()
    expect(title).to_have_value("see [[/main/target-page]]")


def test_emoji_completion_in_the_editor(page, wiki):
    # `:name` offers emoji (the exact name first), picking one puts the
    # character itself in the file; a typed-out `:name:` turns into its
    # emoji. Not after a letter or digit (Note:, 10:30), nor in code.
    wiki.write("main/notes", "# Notes\n\n")
    page.goto("/edit/main/notes")
    editor = page_editor(page)
    editor.click()
    page.keyboard.press("Control+End")
    items = page.locator(".wikilink-ac-item")
    page.keyboard.type("Done :smile")
    expect(items.first).to_have_text("😄  smile" + "grinning face with smiling eyes")
    page.keyboard.press("Enter")
    editor.expect_text("# Notes\n\nDone 😄")
    expect(items).to_have_count(0)
    page.keyboard.type(" :happ")              # a tag finds it too
    expect(items.first).to_contain_text("😀")
    page.keyboard.press("Escape")
    page.keyboard.type(" :tada:")             # typed out: replaced at once
    editor.expect_text("# Notes\n\nDone 😄 :happ 🎉")
    page.keyboard.type(" :nosuchemoji:")      # unknown names stay as typed
    page.keyboard.type(" Note:ab 10:30 `x :tada:`")
    expect(items).to_have_count(0)
    page.keyboard.type("\n```\n:tada:\n```\n:+1:")
    editor.expect_text(
        "# Notes\n\nDone 😄 :happ 🎉 :nosuchemoji: Note:ab 10:30 `x :tada:`\n```\n:tada:\n```\n👍")


def test_emoji_completion_in_task_title(page, wiki):
    # The task title (and Description) get the same completion.
    page.goto("/tasks?view=open&group=none")
    page.locator("#task-add-btn").click()
    title = page.locator("#task-edit-title")
    title.click()
    page.keyboard.type("Ship it :rocke")
    expect(page.locator("#task-edit-modal .wikilink-ac-item").first).to_contain_text("🚀")
    page.keyboard.press("Enter")           # picks the emoji, doesn't save yet
    expect(title).to_have_value("Ship it 🚀")
    expect(page.locator("#task-edit-modal")).to_be_visible()
    task_notes(page).click()
    page.keyboard.type("yay :tada:")
    task_notes(page).expect_text("yay 🎉")
    page.keyboard.press("Control+Enter")
    expect(page.locator(".task-item .task-title", has_text="Ship it 🚀")).to_be_visible()


def editor_ticked(text, *items):
    """A pattern of text with each "- [ ] item" line ticked, its stamp after it."""
    pattern = re.escape(text)
    for item in items:
        pattern = pattern.replace(re.escape(f"- [ ] {item}\n"),
                                  re.escape(f"- [x] {item}") + r" <!--d:\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d by:" + settings.TEST_USER + r"-->\n")
    return re.compile("^" + pattern + "$")


HIDDEN_TASKS = (
    "# Häkchen 🎉\n\n"
    "<!--\n- [ ] in a comment\n-->\n\n"
    "<div>\n- [ ] in raw HTML\n</div>\n\n"
    "Text.\n\n    - [ ] indented code\n\n"
    "- [ ] first ✓\n"
    "- [ ] second\n"
)


def test_preview_ticks_the_box_the_server_rendered(page, wiki):
    """The preview shows the boxes the server's parser finds, and a click
    ticks the line of that box (the server says where each one is): a
    "- [ ]" in a comment, raw HTML or indented code shows none and moves
    nothing, and letters outside ASCII before it don't either."""
    wiki.write("main/hidden", HIDDEN_TASKS)
    page.goto("/edit/main/hidden")
    boxes = page.locator("#editor-preview .task-list-item-checkbox")
    expect(boxes).to_have_count(2)
    editor = page_editor(page)
    tick_and_follow(page, boxes.nth(0))
    editor.expect_text(editor_ticked(HIDDEN_TASKS, "first ✓"))
    tick_and_follow(page, boxes.nth(1))
    editor.expect_text(editor_ticked(HIDDEN_TASKS, "first ✓", "second"))
    # A field that can't be changed: nothing is ticked, and the box goes back.
    field = markdown_field(page).locator
    field.evaluate("t => { t.readOnly = true; }")
    boxes.nth(0).click()
    expect(boxes.nth(0)).to_be_checked()
    editor.expect_text(editor_ticked(HIDDEN_TASKS, "first ✓", "second"))
    field.evaluate("t => { t.readOnly = false; }")
    # A text changed since the preview: the click changes nothing until it follows.
    editor.set_text_without_input(editor.text() + "x")
    boxes.nth(0).click()
    expect(boxes.nth(0)).to_be_checked()
    assert "- [x] first" in editor.text()


def test_checkbox_after_inline_code_at_a_lines_start(page, wiki):
    # ```x``` is inline code, no fence: the box below it counts, here as on the server.
    text = "# T\n\n```x``` y\n\n- [ ] box\n"
    wiki.write("main/inline", text)
    page.goto("/edit/main/inline")
    boxes = page.locator("#editor-preview .task-list-item-checkbox")
    expect(boxes).to_have_count(1)
    boxes.first.click()
    page_editor(page).expect_text(editor_ticked(text, "box"))


def test_did_you_mean_points_the_link_at_the_page_of_that_name(page, wiki):
    """A missing link whose name is a page's elsewhere: its editor asks Did
    you mean; Link to points the link there and opens that page, and no
    page is made under the missing name. Write a new page dismisses it."""
    wiki.write("main/journal/foo", "# Foo\n")
    wiki.write("main/plans", "# Plans\n\nSee [[Foo]].\n")
    wiki.git("add", "-A")
    wiki.git("commit", "-qm", "seed")
    page.goto("/page/main/plans")
    page.locator("a.wikilink-missing", has_text="Foo").click()
    page.wait_for_url("**/edit/main/foo?on=main%2Fplans")
    banner = page.locator("#same-name-banner")
    expect(banner).to_contain_text("Did you mean main/journal/foo?")
    banner.get_by_role("button", name="Write a new page").click()
    expect(banner).to_have_count(0)
    page.reload()
    page.locator("#same-name-banner").get_by_role("button", name="Link to main/journal/foo").click()
    page.wait_for_url("**/page/main/journal/foo")
    assert wiki.read("main/plans") == "# Plans\n\nSee [[journal/foo|Foo]].\n"
    assert not (wiki.root / "main/foo.md").exists()



@pytest.mark.parametrize("url", ["/edit/main/broken", "/edit/main/broken?section=2"])
def test_done_that_git_fails_says_so(page, wiki, url):
    # Done whose commit git refuses (its branch locked) says so above the text,
    # for a section as for the whole page, and leaves the text as it is.
    wiki.write("main/broken", "# Broken\n\n## Part\n\nold line\n")
    wiki.git("add", "-A")
    wiki.git("commit", "-qm", "seed")
    head = wiki.head()
    lock = wiki.branch_lock()
    page.goto(url)
    page.keyboard.press("Control+End")
    page.keyboard.type("\nnew line")
    page.get_by_role("button", name="Done").click()
    expect(page.locator("#save-failed")).to_have_text(
        "Not saved: Zonewiki couldn\u2019t write the page (its log says why). Your text is still here.")
    assert page.url.endswith(url)
    page_editor(page).expect_text(re.compile(r"old line\n\nnew line$"))
    assert wiki.head() == head
    lock.unlink()
    page.get_by_role("button", name="Done").click()
    page.wait_for_url("**/page/main/broken")
    assert wiki.read("main/broken") == "# Broken\n\n## Part\n\nold line\n\nnew line"


def _answer_done(page, **answer):
    # Done's save (a followed link's too) answered as given (a proxy's page, say); the rest as it is.
    page.route("**/api/save/main/plain", lambda r: r.fulfill(**answer) if is_done(r.request) else r.continue_())


def test_done_answered_by_an_html_page_says_not_saved_in_its_own_words(page, wiki):
    # A proxy's 413 page is HTML: its markup isn't put into the banner.
    wiki.write("main/plain", "# Plain\n")
    _answer_done(page, status=413, content_type="text/html",
                 body="<html><body><h1>413 Request Entity Too Large</h1></body></html>")
    page.goto("/edit/main/plain")
    page.get_by_role("button", name="Done").click()
    expect(page.locator("#save-failed")).to_have_text(
        "Not saved: Zonewiki couldn’t write the page (its log says why). Your text is still here.")


@pytest.mark.both_surfaces
def test_a_refused_done_leaves_the_caret_where_it_was(page, wiki, editor_surface):
    # Ctrl+S refused: the text was read-only while Done's save was out;
    # writable again, it still has the focus and the caret, so typing
    # goes on where it stopped.
    wiki.write("main/plain", "# Plain\n\nold")
    _answer_done(page, status=413, content_type="text/plain", body="Too large.")
    page.goto("/edit/main/plain")
    editor = page_editor(page)
    page.keyboard.press("Control+End")
    page.keyboard.type(" one")
    page.keyboard.press("Control+s")
    expect(page.locator("#save-failed")).to_be_visible()
    page.keyboard.type(" two")
    editor.expect_text(re.compile(r"old one two\n?$"))


def test_enter_on_a_wikilink_whose_save_is_refused_stays_and_says_so(page, wiki):
    # The save before following a link refused: the editor stays with the
    # text, as Done does, instead of leaving it unsaved.
    wiki.write("main/plain", "# Plain\n\nSee [[other]]")
    wiki.write("main/other", "# Other\n")
    _answer_done(page, status=413, content_type="text/plain", body="Too large.")
    page.goto("/edit/main/plain")
    page.keyboard.press("Control+End")
    page.keyboard.type(" now")
    for _ in range(7):
        page.keyboard.press("ArrowLeft")
    page.keyboard.press("Enter")
    expect(page.locator("#save-failed")).to_have_text("Not saved: Too large. Your text is still here.")
    assert page.url.endswith("/edit/main/plain")
    page_editor(page).expect_text("# Plain\n\nSee [[other]] now")


def test_enter_on_a_wikilink_that_clashes_follows_it_once_mine_is_kept(page, wiki):
    # The save before following a link clashes: the banner; Keep mine saves,
    # and the link is followed then.
    wiki.write("main/plain", "# Plain\n\nSee [[other]]")
    wiki.write("main/other", "# Other\n")
    _answer_done(page, status=409, json={"error": "file_changed", "by": "bob"})
    page.goto("/edit/main/plain")
    page.keyboard.press("Control+End")
    page.keyboard.type(" now")
    for _ in range(7):
        page.keyboard.press("ArrowLeft")
    page.keyboard.press("Enter")
    banner = page.locator(".conflict-banner")
    expect(banner).to_contain_text("bob changed the same lines")
    page.unroute("**/api/save/main/plain")
    banner.get_by_role("button", name="Keep mine").click()
    page.wait_for_url("**/page/main/other")
    assert wiki.read("main/plain") == "# Plain\n\nSee [[other]] now"


def test_done_without_the_script_keeps_the_text(page, new_page, wiki):
    # The script didn't load: Done stays disabled, and the field keeps the text.
    wiki.write("main/plain", "# Plain\n")
    page.route("**/zonewiki.js*", lambda r: r.abort())
    page.goto("/edit/main/plain", ready=False)
    field = markdown_field(page).locator
    field.fill("# Plain\n\ntyped")
    expect(page.get_by_role("button", name="Done")).to_be_disabled()
    assert page.url.endswith("/edit/main/plain")
    expect(field).to_have_value("# Plain\n\ntyped")
    expect(page.locator("noscript p")).to_have_count(0)
    # With JavaScript off, a line says so too.
    off = new_page(java_script_enabled=False)
    off.goto("/edit/main/plain", ready=False, settled=False)
    expect(off.locator("noscript p")).to_be_visible()
    expect(off.locator("noscript p")).to_contain_text("Editing needs JavaScript")
    expect(off.get_by_role("button", name="Done")).to_be_disabled()
    # With the script the editor enables it.
    page.unroute("**/zonewiki.js*")
    page.goto("/edit/main/plain")
    expect(page.get_by_role("button", name="Done")).to_be_enabled()


# The caret's line in the editor, top and bottom in the window, measured
# apart from completion.js: a copy of the textarea holding the text up to the
# caret, as tall as that text, ends where the caret's line does.
_AC_MOBILE_CARET_LINE = """ta => {
  const copy = ta.cloneNode();   // keeps its id: the editor's styles are by id
  copy.style.cssText = `position:absolute; visibility:hidden; height:0; min-height:0; width:${ta.offsetWidth}px`;
  copy.value = ta.value.slice(0, ta.selectionStart);
  ta.parentNode.appendChild(copy);
  const cs = getComputedStyle(ta);
  const end = copy.scrollHeight - parseFloat(cs.paddingBottom);
  copy.remove();
  const r = ta.getBoundingClientRect();
  const bottom = r.top + ta.clientTop + end - ta.scrollTop;
  return { top: bottom - (parseFloat(cs.lineHeight) || 20), bottom };
}"""


def _ac_mobile_editor(new_page, wiki, height=520):
    wiki.write("main/notes", "# Notes\n\n" + "line\n" * 60)
    wiki.write("main/ideas", "# Ideas\n")
    for i in range(8):                        # a full list, 200px tall
        wiki.write(f"main/idea-{i}", f"# Idea {i}\n")
    page = new_page(viewport={"width": 390, "height": height}, has_touch=True, is_mobile=True)
    page.goto("/edit/main/notes")
    editor = page_editor(page)
    editor.click()
    page.keyboard.press("Control+End")
    return page, editor


def test_completion_never_covers_the_caret_line_on_a_phone(new_page, wiki):
    # The caret low in a short window (a phone with its keyboard up): the
    # list goes above the line being typed, not over it, and stays on screen.
    page, editor = _ac_mobile_editor(new_page, wiki)
    page.keyboard.type("see [[idea")
    ac = page.locator(".wikilink-ac")
    expect(page.locator(".wikilink-ac-item")).to_have_count(8)
    line = editor.locator.evaluate(_AC_MOBILE_CARET_LINE)
    box = box_of(ac)
    assert line["bottom"] > 520 - 220, line      # low enough to have been covered
    assert box["y"] + box["height"] <= line["top"] + 1 or box["y"] >= line["bottom"] - 1, (box, line)
    assert box["y"] >= 0 and box["y"] + box["height"] <= 520, box


def test_completion_closes_on_a_tap_in_the_text(new_page, wiki):
    # A phone has no Escape: a tap in the text closes the list, typing on in
    # the same link leaves it closed, a new `[[` opens it again, and its
    # items can still be tapped.
    page, editor = _ac_mobile_editor(new_page, wiki)
    ac = page.locator(".wikilink-ac")
    page.keyboard.type("see [[")
    expect(ac).to_be_visible()
    # The field is as tall as its text, the window scrolled to its end:
    # a tap where it shows, below the top bar and the editor's bar stuck
    # at the top.
    box = box_of(editor.locator)
    page.touchscreen.tap(box["x"] + box["width"] - 20, max(box["y"], 0) + 130)
    expect(ac).to_have_count(0)
    page.keyboard.press("Control+End")
    page.keyboard.type("id")
    editor.expect_text(re.compile(r"see \[\[id$"))
    expect(ac).to_have_count(0)
    page.keyboard.type("]] and [[ideas")
    expect(ac).to_be_visible()
    page.locator(".wikilink-ac-item", has_text="ideas").tap()
    editor.expect_text(re.compile(r"see \[\[id\]\] and \[\[ideas\]\]$"))
    expect(ac).to_have_count(0)
    expect(editor.locator).to_be_focused()
    page.keyboard.type(" :smil")
    expect(ac).to_be_visible()
    page.keyboard.press("Escape")
    expect(ac).to_have_count(0)


def test_completion_stays_off_the_caret_line_when_the_text_scrolls(new_page, wiki):
    # The field scrolled under an open list: the list follows its line.
    page, editor = _ac_mobile_editor(new_page, wiki)
    for _ in range(30):                       # the caret high up: the list below it
        page.keyboard.press("ArrowUp")
    page.keyboard.type("see [[idea")
    ac = page.locator(".wikilink-ac")
    expect(page.locator(".wikilink-ac-item")).to_have_count(8)
    line, box = editor.locator.evaluate(_AC_MOBILE_CARET_LINE), box_of(ac)
    assert box["y"] >= line["bottom"] - 1, (box, line)
    editor.locator.evaluate("ta => { ta.scrollTop -= 60; }")   # the line moves down into it

    def off_the_line():
        line = editor.locator.evaluate(_AC_MOBILE_CARET_LINE)
        box = box_of(ac, moving=True)
        return box["y"] + box["height"] <= line["top"] + 1 or box["y"] >= line["bottom"] - 1
    wait_until(page, off_the_line)


def test_completion_survives_a_finger_scroll_in_the_text(new_page, wiki):
    # A scroll is no tap: the list isn't closed for good by it, typing on
    # in the link shows it.
    page, editor = _ac_mobile_editor(new_page, wiki)
    ac = page.locator(".wikilink-ac")
    page.keyboard.type("see [[")
    expect(ac).to_be_visible()
    box = box_of(editor.locator)
    x, y = box["x"] + box["width"] / 2, max(box["y"], 0) + 100   # where the field shows (above)
    cdp = page.context.new_cdp_session(page)
    cdp.send("Input.synthesizeScrollGesture", {"x": x, "y": y, "yDistance": 120,
                                               "gestureSourceType": "touch", "speed": 2000})
    page.keyboard.press("Control+End")
    page.keyboard.type("id")
    expect(ac).to_be_visible()


def test_completion_closed_by_a_tap_opens_again_after_leaving_the_field(new_page, wiki):
    # The mark a tap leaves ends with the field's focus: back in the same
    # link, the list shows again.
    page, editor = _ac_mobile_editor(new_page, wiki)
    ac = page.locator(".wikilink-ac")
    page.keyboard.type("see [[")
    box = box_of(editor.locator)
    page.touchscreen.tap(box["x"] + box["width"] - 20, box["y"] + 10)
    expect(ac).to_have_count(0)
    editor.blur()
    editor.focus()
    page.keyboard.press("Control+End")
    page.keyboard.type("id")
    expect(ac).to_be_visible()


def _ac_is_placed(page, field, bottom):
    """The open list is whole in the window down to bottom, off the
    caret's line but beside it, its selected option seen in it."""
    def placed():
        line, box = field.locator.evaluate(_AC_MOBILE_CARET_LINE), box_of(page.locator(".wikilink-ac"), moving=True)
        top, end = box["y"], box["y"] + box["height"]
        chosen = box_of(page.locator(".wikilink-ac-item.selected"), moving=True)
        return (top >= 0 and end <= bottom and (abs(end - line["top"]) <= 2 or abs(top - line["bottom"]) <= 2)
                and top <= chosen["y"] and chosen["y"] + chosen["height"] <= end)
    wait_until(page, placed)


@pytest.mark.parametrize(("size", "keyboard"), [((390, 520), 300), ((1000, 420), 200)])
def test_completion_in_the_task_dialog_keeps_beside_its_line(new_page, wiki, size, keyboard):
    # Low in the window, the dialog scrolled, over a phone's keyboard (the
    # second with no room for the whole list); the arrows show the
    # option they select and leave the form where it is.
    for i in range(8):
        wiki.write(f"main/idea-{i}", f"# Idea {i}\n")
    page = new_page(viewport={"width": size[0], "height": size[1]}, has_touch=True, is_mobile=size[0] < 640)
    page.goto("/tasks?view=open&group=none")
    page.locator("#task-add-btn").click()
    notes, modal = task_notes(page), page.locator("#task-edit-modal")
    notes.click()
    page.keyboard.type("one\ntwo\nthree\nsee [[idea")
    items = modal.get_by_role("listbox", name="Suggestions").get_by_role("option")
    expect(items).to_have_count(10)           # two new pages offered with them
    expect(notes.locator).to_have_attribute("aria-activedescendant", items.first.get_attribute("id"))
    _ac_is_placed(page, notes, size[1])
    modal.evaluate("d => { d.scrollTop += 40; }")
    _ac_is_placed(page, notes, size[1])
    page.evaluate("""height => {
        Object.defineProperty(visualViewport, 'height', { get: () => height, configurable: true });
        visualViewport.dispatchEvent(new Event('resize'));
    }""", keyboard)
    # What the browser does then: the field scrolled up over the keyboard.
    modal.evaluate("(d, by) => { d.scrollTop += by; }",
                   max(0, notes.locator.evaluate(_AC_MOBILE_CARET_LINE)["bottom"] - keyboard + 20))
    _ac_is_placed(page, notes, keyboard)
    at = modal.evaluate("d => d.scrollTop")
    page.keyboard.press("ArrowUp")            # the last one
    expect(items.last).to_have_attribute("aria-selected", "true")
    still(page)
    _ac_is_placed(page, notes, keyboard)
    assert modal.evaluate("d => d.scrollTop") == at
    page.keyboard.press("Tab")
    notes.expect_text("one\ntwo\nthree\nsee [[/main/idea-7]]")
    expect(items).to_have_count(0)
    assert notes.locator.get_attribute("aria-activedescendant") is None


def test_escape_in_the_task_dialog_closes_only_the_completion(page, wiki):
    wiki.write("main/ideas", "# Ideas\n")
    page.goto("/tasks?view=open&group=none")
    page.locator("#task-add-btn").click()
    notes = task_notes(page)
    notes.click()
    page.keyboard.type("see [[idea")
    items = page.locator("#task-edit-modal .wikilink-ac-item")
    expect(items.last).to_have_text("main/ideas")
    page.keyboard.press("Escape")
    expect(items).to_have_count(0)
    still(page)
    expect(page.locator("#task-edit-modal")).to_be_visible()
    expect(notes.locator).to_be_focused()
    page.keyboard.type("s")
    items.filter(has_text=re.compile("^main/ideas$")).click()
    notes.expect_text("see [[/main/ideas]]")


def test_completion_leaves_a_compositions_keys_alone(page, wiki):
    # An input method's: its Enter takes the composed word, not the list's
    # choice; the composition ended, the keys are the list's.
    wiki.write("main/ideas", "# Ideas\n")
    wiki.write("main/idea-two", "# Idea two\n")
    wiki.write("main/notes", "x\n")
    page.goto("/edit/main/notes")
    editor = page_editor(page)
    editor.click()
    page.keyboard.press("Control+End")
    cdp = page.context.new_cdp_session(page)
    cdp.send("Input.imeSetComposition", {"text": "[[idea", "selectionStart": 6, "selectionEnd": 6})
    items = page.locator(".wikilink-ac-item")
    expect(items).to_have_count(2)            # offered while it is composed
    for key in ("ArrowDown", "Enter", "Tab"):
        editor.locator.dispatch_event("keydown", {"key": key, "isComposing": True, "bubbles": True, "cancelable": True})
    expect(items.first).to_have_class(re.compile("selected"))
    editor.expect_text("x\n[[idea")
    cdp.send("Input.insertText", {"text": "[[ideas"})
    expect(items).to_have_count(1)
    # Safari's Enter that ends one comes after it, told by its keyCode alone.
    composed_key(editor.locator, "Enter")
    editor.expect_text("x\n[[ideas")
    page.keyboard.press("Enter")
    editor.expect_text("x\n[[ideas]]")


def test_the_enter_that_ends_a_composition_continues_no_list(page, wiki):
    page.goto("/edit/main/lists")
    editor = page_editor(page)
    page.keyboard.press("Control+End")
    page.keyboard.type("- one")
    composed_key(editor.locator, "Enter")
    editor.expect_text("# Lists\n\n- one")
    page.keyboard.press("Enter")
    editor.expect_text("# Lists\n\n- one\n- ")


# Where the caret's line is in the window: a mirror of the field's text up
# to the caret (the textarea has no caret box of its own).
CARET_TOP = """t => { const cs = getComputedStyle(t), div = document.createElement('div');
    for (const k of ['width', 'font', 'padding', 'border', 'boxSizing', 'letterSpacing', 'tabSize', 'lineHeight']) div.style[k] = cs[k];
    Object.assign(div.style, { position: 'absolute', visibility: 'hidden', whiteSpace: 'pre-wrap', overflowWrap: 'break-word' });
    div.textContent = t.value.slice(0, t.selectionStart);
    const mark = div.appendChild(document.createElement('span'));
    mark.textContent = '\\u200b';
    document.body.append(div);
    const top = mark.offsetTop;
    div.remove();
    return t.getBoundingClientRect().top + top; }"""


@pytest.mark.parametrize("width", [1440, 390])
def test_the_line_typed_on_stops_below_the_bars(new_page, wiki, width):
    """In markdown, the site's top bar and the format bar under it stick
    to the window's top (a phone's format bar alone); a letter typed on a
    line under them scrolls it out from under them, and so does a line
    moved to with the arrows (the root's scroll padding, style.css)."""
    wiki.write("main/long", "# Long\n\n" + "".join(f"## Part {i}\n\n" + "Words here. " * 60 + "\n\n" for i in range(8)))
    page = new_page(viewport={"width": width, "height": 800})
    page.goto("/edit/main/long")
    field = markdown_field(page).locator
    field.click()
    field.evaluate("t => { const at = t.value.indexOf('## Part 4'); t.setSelectionRange(at, at); }")
    page.evaluate("y => window.scrollBy(0, y)", field.evaluate(CARET_TOP) - 40)
    wait_until(page, lambda: field.evaluate(CARET_TOP) < 50)
    page.keyboard.type("x")
    bar = box_of(page.locator("#format-bar"))
    wait_until(page, lambda: field.evaluate(CARET_TOP) >= bar["y"] + bar["height"])
    for _ in range(6):
        page.keyboard.press("ArrowUp")
    wait_until(page, lambda: field.evaluate(CARET_TOP) >= bar["y"] + bar["height"])
