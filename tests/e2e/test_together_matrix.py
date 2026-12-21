"""Two people on one page: what alice is doing when bob's change lands,
where it lands, and on which surface, each cell a test of what must hold
(What holds when a change lands, docs/spec/editor.md).

bob has no browser: his change is a save onto the page as his editor's
auto-save makes it (editor_driver.save_elsewhere), so it lands at a moment
the test picks. alice takes it one of two ways:

- she typed (typing, ime, completion, undo, upload): her auto-save is held
  back (a route) until bob's change is on the server, then let go; the
  server merges, and her editor takes the merged text (or, where the same
  lines changed, shows the banner);
- she typed nothing (the selections, dialog, scrolled): her editor's live
  question is turned off until bob's change is on the server, then asked
  at once (editor_driver.ask_now), no 2 s wait.

The matrix: a row per (doing, surface), a mark per place, in PLACES' order:
T tested, X tested and failing today (XFAIL says why), - not tested
(WHY_NOT says why). test_every_cell_is_tested_or_says_why keeps it whole.

What Playwright can and cannot do for an IME: Chromium's DevTools protocol
(Input.imeSetComposition, Input.insertText) runs a real composition, with
its compositionstart/update/end and isComposing input events, so the ime
row is Chromium's; an OS input method's own window (candidates, its
keys) is out of reach, and Firefox has no such protocol.
"""

import fnmatch
import re

import pytest
from playwright.sync_api import expect

from conftest import DESKTOP, PHONE, box_of, wait_until
from editor_driver import ask_now, markdown_field, page_editor, save_elsewhere
from tests import settings

DOING = {
    "typing": "typing in the middle of a word",
    "select_fwd": "holding a selection made forward",
    "select_back": "holding a selection made backward",
    "ime": "composing with an IME (Chromium's DevTools protocol)",
    "completion": "the wikilink completion open ([[)",
    "dialog": "the Rename… dialog open, a name typed in it",
    "undo": "just pressed undo (her typing saved, then undone)",
    "scrolled": "scrolled away from the caret, reading a line further down",
    "upload": "a file uploading (dropped at the caret)",
}

PLACES = {
    "above": "a paragraph put in above her section",
    "below": "a paragraph below her section changed",
    "paragraph": "another line of her paragraph, one line between",
    "next": "the line right after hers",
    "line": "her line, after her caret",
    "heading": "her section's heading",
    "deleted": "her paragraph deleted",
}

SURFACES = {
    "markdown": "the markdown editor, whole page",
    "visual": "the visual editor, whole page",
    "section": "the markdown editor on her section (## One)",
    "phone": "the markdown editor at a phone's size (390×844)",
    "firefox": "the markdown editor in Firefox",
}

MATRIX = """
doing        surface   above below paragraph next line heading deleted
typing       markdown  T     T     T         X    T    T       T
typing       visual    T     T     T         X    T    T       T
typing       section   T     T     T         X    T    X       T
typing       phone     T     -     T         -    T    -       -
typing       firefox   T     -     -         -    T    -       -
select_fwd   markdown  T     T     T         -    T    T       T
select_fwd   visual    T     T     T         -    T    T       T
select_fwd   section   T     -     -         -    T    X       -
select_fwd   phone     -     -     -         -    -    -       -
select_fwd   firefox   -     -     -         -    -    -       -
select_back  markdown  T     T     T         -    T    T       T
select_back  visual    T     T     T         -    T    T       T
select_back  section   -     -     -         -    -    -       -
select_back  phone     T     -     -         -    T    -       -
select_back  firefox   -     -     -         -    T    -       -
ime          markdown  T     T     -         -    T    -       -
ime          visual    X     -     -         -    T    -       -
ime          section   -     -     -         -    -    -       -
ime          phone     -     -     -         -    -    -       -
ime          firefox   -     -     -         -    -    -       -
completion   markdown  T     -     -         -    T    -       -
completion   visual    T     -     -         -    T    -       -
completion   section   T     -     -         -    -    -       -
completion   phone     -     -     -         -    -    -       -
completion   firefox   -     -     -         -    -    -       -
dialog       markdown  T     -     -         -    T    -       -
dialog       visual    T     -     -         -    T    -       -
dialog       section   -     -     -         -    -    -       -
dialog       phone     -     -     -         -    -    -       -
dialog       firefox   -     -     -         -    -    -       -
undo         markdown  T     -     T         -    T    -       -
undo         visual    T     -     T         -    T    -       -
undo         section   T     -     -         -    -    -       -
undo         phone     -     -     -         -    -    -       -
undo         firefox   -     -     -         -    -    -       -
scrolled     markdown  T     T     T         -    T    T       T
scrolled     visual    T     T     T         -    T    T       T
scrolled     section   -     -     -         -    -    -       -
scrolled     phone     T     T     -         -    -    -       -
scrolled     firefox   T     -     -         -    -    -       -
upload       markdown  T     -     -         -    T    -       -
upload       visual    T     -     -         -    T    -       -
upload       section   -     -     -         -    -    -       -
upload       phone     -     -     -         -    -    -       -
upload       firefox   -     -     -         -    -    -       -
"""

# Why a cell marked X fails today: (doing, surface, place).
XFAIL = {
    ("typing", "markdown", "next"): "a change to the next line brings up the banner (git's merge takes adjacent lines as one)",
    ("typing", "visual", "next"): "a change to the next line brings up the banner (git's merge takes adjacent lines as one)",
    ("typing", "section", "next"): "a change to the next line brings up the banner (git's merge takes adjacent lines as one)",
    ("ime", "visual", "above"): "a change landing mid-composition ends it in the visual editor: the composed か stays beside the committed 漢",
    ("typing", "section", "heading"): "specified design (editor.md, No merge: a section's heading not there once afterwards), "
                                      "kept as a known break of rule 5: the banner (409), though no line of hers changed",
    ("select_fwd", "section", "heading"): "specified design (editor.md, the live answer gives no text where the heading isn't "
                                          "there once), kept as a known break of rule 2: she keeps the old heading",
}

# Why a cell marked - isn't tested: the first pattern (doing, surface,
# place; fnmatch) that matches.
WHY_NOT = [
    (("*", "*", "next"), "a live take has nothing of hers to merge: the next line matters only to a save's merge (typing)"),
    (("ime", "firefox", "*"), "untestable: Firefox has no DevTools protocol to compose with"),
    (("*", "firefox", "*"), "Firefox runs a smoke subset only (typing, a backward selection, a line read above the change), for time"),
    (("ime", "*", "*"), "a composition is typing to the save that merges: the typing row covers each place, this row where it lands"),
    (("scrolled", "section", "*"), "untestable: a section's editor holds one short section, no line further down to read"),
    (("dialog", "section", "*"), "untestable: a section's editor has no Rename… (a whole page's only)"),
    (("*", "section", "*"), "the section editor's own places are in the typing row; this state is the whole page's"),
    (("*", "phone", "*"), "the phone runs the rows its size can change (layout, scroll); the rest is the desktop's code path"),
    (("*", "*", "*"), "the place reaches this state only through the caret and her line, which the typing and selection rows check at every place"),
]

ROWS = [line.split() for line in MATRIX.strip().splitlines()]
COLUMNS = ROWS[0][2:]
CELLS = {(r[0], r[1], place): mark for r in ROWS[1:] for place, mark in zip(COLUMNS, r[2:])}

def why_not(cell):
    return next((why for pattern, why in WHY_NOT
                 if all(fnmatch.fnmatchcase(part, p) for part, p in zip(cell, pattern))), None)


INTRO = "".join(f"Intro line {i}.\n\n" for i in range(24))
TAIL = "\n\n".join(f"Tail line {i}." for i in range(40)) + "\n"
PARAGRAPH = "Alpha line one.\nAlpha target word here.\nAlpha line three.\nAlpha line four.\n\n"
PAGE = ("# Plans\n\n## Intro\n\n" + INTRO + "## One\n\n" + PARAGRAPH
        + "## Two\n\nBeta paragraph.\n\n## Tail\n\n" + TAIL)
SECTION = 2      # ## One (# Plans is 0)
READ = "Tail line 12."   # the line alice reads, scrolled away

# bob's change at each place, made on the page as it is.
LANDS = {
    "above": lambda t: t.replace("## Intro\n\n", "## Intro\n\nNew by bob.\n\n", 1),
    "below": lambda t: t.replace("Beta paragraph.", "Beta paragraph by bob."),
    "paragraph": lambda t: t.replace("Alpha line four.", "Alpha line four by bob."),
    "next": lambda t: t.replace("Alpha line three.", "Alpha line three by bob."),
    "line": lambda t: t.replace("word here.", "word here by bob."),
    "heading": lambda t: t.replace("## One\n", "## One by bob\n"),
    "deleted": lambda t: re.sub(r"Alpha line one\.\n.*?Alpha line four\.\n\n", "", t, flags=re.S),
}

# Where the same lines change: the banner, not a merge.
CLASHES = {"line", "deleted"}


def section_of(text):
    """## One's section as its editor holds it (to the next heading, the
    blank lines before it left out)."""
    m = re.search(r"^## One.*?(?=^## Two)", text, re.S | re.M)
    return m.group(0).rstrip("\n")


def test_every_cell_is_tested_or_says_why():
    """Each cell of the matrix is tested, expected to fail with a reason,
    or not tested with one; no reason is left for a cell that has none."""
    assert COLUMNS == list(PLACES)
    assert {(d, s) for d, s, _ in CELLS} == {(d, s) for d in DOING for s in SURFACES}
    assert len(CELLS) == len(DOING) * len(SURFACES) * len(PLACES)
    assert set(CELLS.values()) <= set("TX-")
    gaps = [c for c, m in CELLS.items() if m == "-" and not why_not(c)]
    assert gaps == []
    assert {c for c, m in CELLS.items() if m == "X"} == set(XFAIL)
    assert all(XFAIL.values())


def cell_params(surfaces):
    params = []
    for (doing, surface, place), mark in CELLS.items():
        if surface not in surfaces or mark == "-":
            continue
        marks = [pytest.mark.xfail(strict=True, raises=AssertionError,
                                   reason=XFAIL[doing, surface, place])] if mark == "X" else []
        params.append(pytest.param(doing, surface, place, "visual" if surface == "visual" else "markdown",
                                   marks=marks, id=f"{doing}-{surface}-{place}"))
    return params


@pytest.fixture()
def together(new_page, wiki, monkeypatch, playwright_driver, base_url):
    """plans written and committed; bob signed in, no browser (his request
    context); open(surface) gives alice's editor on it, her live question
    off (no take but the one the test asks for)."""
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1"), "bob": ("pw", "t2")})
    wiki.write("main/plans", PAGE)
    wiki.write("main/garden", "# Garden\n")
    wiki.git("add", "-A")
    wiki.git("commit", "-qm", "Plans")
    bob = playwright_driver.request.new_context(base_url=base_url)
    bob.post("/login", form={"username": "bob", "password": "pw"})

    def open_(surface):
        alice = new_page(viewport=PHONE if surface == "phone" else DESKTOP)
        alice.request.post("/login", form={"username": "alice", "password": "pw"})
        alice.route("**/api/page-hash/main/**", lambda route: route.abort())
        alice.goto(f"/edit/main/plans?section={SECTION}" if surface == "section" else "/edit/main/plans")
        return alice

    yield open_, bob
    bob.dispose()


class Held:
    """alice's requests to a path held back until let go (no answer meanwhile)."""

    def __init__(self, pg, pattern):
        self.pg, self.pattern, self.routes = pg, pattern, []
        pg.route(pattern, lambda route: self.routes.append(route))

    def wait(self):
        wait_until(self.pg, lambda: self.routes, settled=False)

    def let_go(self):
        self.pg.unroute(self.pattern)
        for route in self.routes:
            route.continue_()


def drop_file(pg, editor):
    """A small text file dropped on the editor at its caret."""
    files = pg.evaluate_handle("""() => {
        const dt = new DataTransfer();
        dt.items.add(new File(['hello'], 'notes.txt', { type: 'text/plain' }));
        return dt;
    }""")
    editor.locator.dispatch_event("drop", {"dataTransfer": files})


def run_cell(doing, surface, place, together, wiki):
    """alice does `doing` on `surface`, bob's change lands at `place`, and
    what the spec says must hold is checked."""
    open_, bob = together
    alice = open_(surface)
    editor = page_editor(alice)
    keys = alice.keyboard
    saves = Held(alice, "**/api/save/main/plans")
    upload = cdp = None

    def caret_at(anchor):
        """The caret after anchor, its line in the window's middle, as
        where one works."""
        editor.caret_after(anchor)
        alice.evaluate("y => window.scrollBy(0, y)", editor.caret_spot().top - 400)

    # What she is doing.
    if doing in ("typing", "scrolled"):
        caret_at("Alpha tar")
        if doing == "typing":
            keys.type("XY")
    elif doing == "select_fwd":
        caret_at("Alpha target")
        for _ in "target":
            keys.press("ArrowLeft")
        for _ in "target":
            keys.press("Shift+ArrowRight")
    elif doing == "select_back":
        caret_at("Alpha target")
        for _ in "target":
            keys.press("Shift+ArrowLeft")
    elif doing == "ime":
        caret_at("Alpha tar")
        cdp = alice.context.new_cdp_session(alice)
        cdp.send("Input.imeSetComposition", {"text": "か", "selectionStart": 1, "selectionEnd": 1})
    elif doing == "completion":
        caret_at("word here.")
        keys.type(" [[")
        expect(alice.locator(".wikilink-ac")).to_be_visible()
    elif doing == "dialog":
        alice.locator(".edit-bar .page-menu-btn").click()
        alice.get_by_role("menuitem", name="Rename…").click()
        alice.locator("#page-rename-input").fill("main/plans-renamed")
    elif doing == "undo":
        caret_at("Alpha tar")
        keys.type("XY")
        saves.wait()
        with alice.expect_response("**/api/save/main/plans"):
            saves.let_go()
        expect(alice.locator("#save-dot")).not_to_have_class("save-dot unsaved")
        saves = Held(alice, "**/api/save/main/plans")
        keys.press("Control+z")
        editor.expect_text(re.compile("Alpha target word"))
    elif doing == "upload":
        upload = Held(alice, "**/api/upload")
        caret_at("word here.")
        drop_file(alice, editor)
        upload.wait()
    if doing == "scrolled":
        alice.evaluate("y => window.scrollBy(0, y)", editor.text_top(READ) - 300)
    if doing == "upload" and surface == "visual":
        # The visual editor saves nothing while a file uploads: bob's change
        # waits on the server until the file is in, and lands with her save.
        save_elsewhere(bob, "main/plans", LANDS[place](wiki.read("main/plans")))
        upload.let_go()
        editor.expect_text(re.compile(re.escape("word here.[notes.txt](_assets/notes.txt)")))
    # Typed (the dot says so): her auto-save went, held back, and merges;
    # else her editor takes the change live.
    typed = "unsaved" in alice.locator("#save-dot").get_attribute("class")
    if typed:
        saves.wait()
    else:
        saves.let_go()

    # How it is before bob's change.
    mine = editor.text()
    spot = editor.caret_spot(5)
    selected = editor.selected_text()
    backward = editor.selection_backward()
    read_top = editor.text_top(READ) if doing == "scrolled" else None
    page_then = wiki.read("main/plans")
    whole_mine = page_then.replace(section_of(page_then), mine) if surface == "section" else mine

    # bob's change lands.
    want_page = LANDS[place](whole_mine)
    if not (doing == "upload" and surface == "visual"):
        bobs = save_elsewhere(bob, "main/plans", LANDS[place](page_then))
    clash = typed and place in CLASHES
    if typed:
        with alice.expect_response("**/api/save/main/plans") as res:
            saves.let_go()
        # Landed: merged with his (the page's check below), or refused.
        assert res.value.status == (409 if clash else 200) and (clash or res.value.json().get("merged")), \
            f"her save: {res.value.status} {res.value.text()[:120]}"
    else:
        alice.unroute("**/api/page-hash/main/**")
        ask_now(alice)
        # Landed: her editor holds the page's hash now, also where his
        # change shows nothing in it (a section's editor, a change outside).
        expect(alice.locator("#section-file-hash")).to_have_value(bobs)
    want = section_of(want_page) if surface == "section" else want_page

    # What must hold.
    if clash:
        expect(alice.locator(".conflict-banner")).to_be_visible()
        assert editor.text() == mine, "her text is kept under the banner"
        if surface == "visual":
            # Read-only under the banner: not editable, so neither focused
            # nor holding a caret to keep (the markdown field keeps both).
            expect(alice.locator("#editor-form .zv-host .ProseMirror")).to_have_attribute("contenteditable", "false")
            return
        expect(markdown_field(alice).locator).to_have_js_property("readOnly", True)
    elif doing == "ime" and surface == "markdown":
        # Nothing lands while she composes: the page holds the merge, her
        # field her text. The composition ends where it began, and her
        # next save brings the change in, nothing lost.
        alice.wait_for_timeout(300)
        assert editor.text() == mine, "nothing lands while she composes"
        assert wiki.read("main/plans") == want_page, "the page holds her typing and his change"
        cdp.send("Input.insertText", {"text": "漢"})
        want, want_page = (t.replace("tarかget", "tar漢get") for t in (want, want_page))
        spot = spot._replace(before=spot.before.replace("か", "漢"), after=spot.after.replace("か", "漢"))
        editor.expect_text(want)
        expect(alice.locator(".conflict-banner")).to_have_count(0)
        wait_until(alice, lambda: wiki.read("main/plans") == want_page)
    else:
        editor.expect_text(want)
        expect(alice.locator(".conflict-banner")).to_have_count(0)
        if typed:
            assert wiki.read("main/plans") == want_page, "the page holds her typing and his change"
    if doing == "dialog":
        expect(alice.locator("#page-rename-dialog")).to_be_visible()
        expect(alice.locator("#page-rename-input")).to_be_focused()
        expect(alice.locator("#page-rename-input")).to_have_value("main/plans-renamed")
        return
    expect(editor.locator).to_be_focused()
    if doing == "completion":
        expect(alice.locator(".wikilink-ac")).to_be_visible()
    if place == "deleted" and not clash:
        return   # her paragraph is gone: no character for the caret to stay on
    now = editor.caret_spot(5)
    assert (now.before, now.after) == (spot.before, spot.after), "the caret stays on its character"
    if doing == "scrolled":
        assert abs(editor.text_top(READ) - read_top) <= 4, "the line she reads stays where it was"
    elif not (surface == "section" and clash):
        # A section's editor opens with the window at its top, where a
        # clash's banner moves the text down by its height (editor.md, A clash).
        assert abs(now.top - spot.top) <= 4, "the caret's line stays where it was in the window"
    assert (editor.selected_text(), editor.selection_backward()) == (selected, backward), "the selection is kept"
    if clash or doing == "completion":
        return
    if doing == "ime" and surface != "markdown":   # the composition ends where it began
        cdp.send("Input.insertText", {"text": "漢"})
        editor.expect_text(want.replace("tarかget", "tar漢get"))
        return
    if doing == "upload":   # its link goes in its placeholder's place
        if surface != "visual":
            upload.let_go()
        editor.expect_text(want.replace("[notes.txt]()", "[notes.txt](_assets/notes.txt)"))
        return
    # Undo takes back only her typing, on every surface: the change that
    # landed stays.
    keys.press("Control+z")
    editor.expect_text(want.replace("tarXYget", "target").replace("tar漢get", "target"))


@pytest.mark.parametrize("doing,surface,place,editor_surface",
                         cell_params({"markdown", "visual", "section", "phone"}), indirect=["editor_surface"])
def test_a_change_lands(doing, surface, place, editor_surface, together, wiki):
    run_cell(doing, surface, place, together, wiki)


# ── The screen as she sees it (rule 3), on the markdown surface ─────────────
# bob's change lands live (her editor's question, asked now) while alice
# works: what she sees stays where it is.

# bob's change in two lines far apart above her caret: one run of changed
# lines, taller than the window.
KEPT_VIEW_SPAN = lambda t: t.replace("# Plans", "# Plans by bob").replace("Intro line 23.", "Intro line 23 by bob.")


def kept_view_open(together, at="Alpha tar"):
    """alice's markdown editor, the caret after at, its line in the
    window's middle; bob's request context."""
    open_, bob = together
    alice = open_("markdown")
    editor = page_editor(alice)
    editor.caret_after(at)
    alice.evaluate("y => window.scrollBy(0, y)", editor.caret_spot().top - 400)
    return alice, editor, bob


def kept_view_land(alice, bob, wiki, change):
    """bob saves change(the page), alice's editor asks and takes it."""
    want = change(wiki.read("main/plans"))
    bobs = save_elsewhere(bob, "main/plans", want)
    alice.unroute("**/api/page-hash/main/**")
    ask_now(alice)
    expect(alice.locator("#section-file-hash")).to_have_value(bobs)
    page_editor(alice).expect_text(want)


def kept_view_window_stays(together, wiki):
    alice, editor, bob = kept_view_open(together)
    spot, y = editor.caret_spot(), alice.evaluate("scrollY")
    # Where the window is as the change goes in (its input event: the
    # preview and the completion follow it), and after.
    editor.locator.evaluate("ta => { window.keptViewScrolls = []; "
                            "ta.addEventListener('input', () => keptViewScrolls.push(scrollY)); }")
    kept_view_land(alice, bob, wiki, KEPT_VIEW_SPAN)
    alice.wait_for_timeout(300)   # a scroll the browser puts off to its next frame
    went = alice.evaluate("keptViewScrolls") + [alice.evaluate("scrollY")]
    assert set(went) == {y}, f"the window scrolled from {y} through {went}"
    assert abs(editor.caret_spot().top - spot.top) <= 4, "the caret's line stays where it was in the window"


def test_a_change_landing_never_scrolls_the_window(together, wiki):
    kept_view_window_stays(together, wiki)


def kept_view_mouse_down_holds(together, wiki):
    # Her mouse button down in the field (selecting as she drags): the
    # window isn't moved under the pointer; the text above it grows.
    alice, editor, bob = kept_view_open(together)
    box, spot = box_of(editor.locator), editor.caret_spot()
    alice.mouse.move(box["x"] + 20, spot.top + 5)
    alice.mouse.down()
    y = alice.evaluate("scrollY")
    kept_view_land(alice, bob, wiki, LANDS["above"])
    alice.wait_for_timeout(300)   # a scroll the browser puts off to its next frame
    assert alice.evaluate("scrollY") == y, "the window moved while her button was down"
    alice.mouse.up()


def test_a_change_landing_holds_no_line_while_her_mouse_is_down(together, wiki):
    kept_view_mouse_down_holds(together, wiki)


def test_a_change_landing_takes_no_focus(together, wiki):
    alice, editor, bob = kept_view_open(together)
    editor.blur()
    kept_view_land(alice, bob, wiki, LANDS["above"])
    assert alice.evaluate("document.activeElement === document.body"), "the field took the focus"


def kept_view_completion(alice, editor):
    """The open completion: its entries, the chosen one, its top less the
    caret line's."""
    ac = alice.locator(".wikilink-ac")
    expect(ac).to_be_visible()
    items = ac.locator(".wikilink-ac-item").all_inner_texts()
    chosen = ac.locator(".wikilink-ac-item.selected").inner_text()
    return items, chosen, box_of(ac)["y"] - editor.caret_spot().top


def kept_view_completion_stays(together, wiki):
    alice, editor, bob = kept_view_open(together, "word here.")
    with alice.expect_response("**/api/save/main/plans"):   # her typing saved: his change lands live
        alice.keyboard.type(" [[g")
    expect(alice.locator(".wikilink-ac")).to_be_visible()
    alice.keyboard.press("ArrowDown")
    items, chosen, below = kept_view_completion(alice, editor)
    for change in (LANDS["above"], LANDS["paragraph"]):
        kept_view_land(alice, bob, wiki, change)
        alice.wait_for_timeout(300)
        assert kept_view_completion(alice, editor)[:2] == (items, chosen), "the same entries, the same one chosen"
        assert abs(kept_view_completion(alice, editor)[2] - below) <= 4, "the list stays under its line"
        assert editor.caret_spot(7).before == "re. [[g"
    return alice, editor


def test_the_completion_stays_open_with_its_query_and_choice(together, wiki):
    kept_view_completion_stays(together, wiki)


def test_the_completion_closes_when_its_link_is_taken_out(together, wiki):
    alice, editor, bob = kept_view_open(together, "word here.")
    with alice.expect_response("**/api/save/main/plans"):
        alice.keyboard.type(" [[g")
    expect(alice.locator(".wikilink-ac")).to_be_visible()
    kept_view_land(alice, bob, wiki, lambda t: t.replace("here. [[g", "here."))
    expect(alice.locator(".wikilink-ac")).to_have_count(0)


def test_the_completion_taken_after_a_landing_replaces_her_own_word(together, wiki):
    alice, editor = kept_view_completion_stays(together, wiki)
    before = editor.text()
    at = before.index("here. [[g")
    rest = before[at + len("here. [[g"):]
    alice.keyboard.press("Enter")
    expect(alice.locator(".wikilink-ac")).to_have_count(0)
    after = editor.text()
    assert after[:at] == before[:at] and after.endswith(rest), "his lines above and below stay as they were"
    assert re.fullmatch(r"here\. \[\[[^\]\n]+\]\]", after[at:len(after) - len(rest)]), after[at:len(after) - len(rest)]


def test_a_landing_completes_no_shortcode_at_her_caret(together, wiki):
    # A literal :tada: in the page, her caret right after it: only typing
    # the closing colon turns it into the emoji, not a change of his.
    alice, editor, bob = kept_view_open(together)
    with alice.expect_response("**/api/save/main/plans"):   # her typing saved: his changes land live
        editor.type(" :smi")                             # the emoji's names loaded
        expect(alice.locator(".wikilink-ac-item").first).to_contain_text("smile")
        editor.press("Escape")
    kept_view_land(alice, bob, wiki, lambda t: t.replace("Intro line 23.", "Intro line 23 :tada:"))
    editor.caret_after("Intro line 23 :tada:")
    kept_view_land(alice, bob, wiki, LANDS["above"])
    assert "Intro line 23 :tada:" in editor.text()


def test_the_completion_closes_when_its_link_is_taken_out(together, wiki):
    alice, editor, bob = kept_view_open(together, "word here.")
    with alice.expect_response("**/api/save/main/plans"):
        alice.keyboard.type(" [[g")
    expect(alice.locator(".wikilink-ac")).to_be_visible()
    kept_view_land(alice, bob, wiki, lambda t: t.replace("here. [[g", "here."))
    expect(alice.locator(".wikilink-ac")).to_have_count(0)


# A selection across two blocks (the end of one, the start of the next),
# and bob's change, made on the page as it is: her selection's text after
# it, read as the driver reads it (a newline between blocks).
SELECT_ACROSS_LANDS = {
    "above": (lambda t: t.replace("## Intro\n\n", "## Intro\n\nNew by bob.\n\n", 1), "line 22.\nIntro"),
    "same_block": (lambda t: t.replace("Intro line 23.", "Intro line 23 by bob."), "line 22.\nIntro"),
    "between": (lambda t: t.replace("Intro line 22.\n\n", "Intro line 22.\n\nNew by bob.\n\n"),
                "line 22.\nNew by bob.\nIntro"),
    # The block an end is in taken out: that end goes back inside, to the
    # end of the block before it; the join to the block after it isn't
    # selected.
    "deleted": (lambda t: t.replace("Intro line 23.\n\n", ""), "line 22."),
    # Text put in right at an end stays outside the selection.
    "at_end": (lambda t: t.replace("Intro line 23.", "Introduction line 23."), "line 22.\nIntro"),
}


@pytest.mark.parametrize("backward", [False, True], ids=["forward", "backward"])
@pytest.mark.parametrize("place", SELECT_ACROSS_LANDS)
@pytest.mark.parametrize("editor_surface", ["visual"], indirect=True)
def test_a_change_landing_keeps_a_selection_across_two_blocks(place, backward, editor_surface, together, wiki):
    open_, bob = together
    alice = open_("visual")
    editor = page_editor(alice)
    editor.select_across("line 22.", "Intro")
    if backward:
        editor.select_across("line 22.", "Intro", backward=True)
    assert (editor.selected_text(), editor.selection_backward()) == ("line 22.\nIntro", backward)
    change, selected = SELECT_ACROSS_LANDS[place]
    kept_view_land(alice, bob, wiki, change)
    assert (editor.selected_text(), editor.selection_backward()) == (selected, backward), \
        "her selection stays on its text, each end in its place"


@pytest.mark.parametrize("backward", [False, True], ids=["forward", "backward"])
@pytest.mark.parametrize("editor_surface", ["visual"], indirect=True)
def test_a_change_landing_keeps_a_selection_across_from_a_twin_block(backward, editor_surface, together, wiki):
    """Her selection's end in the second of two equal blocks, bob takes one
    out: hers is the one that stays."""
    wiki.write("main/plans", PAGE.replace("Intro line 21.", "Twin.").replace("Intro line 22.", "Twin."))
    wiki.git("commit", "-qam", "Twins")
    open_, bob = together
    alice = open_("visual")
    editor = page_editor(alice)
    editor.select_across("win.", "Intro", backward=backward, skip=1)
    assert (editor.selected_text(), editor.selection_backward()) == ("win.\nIntro", backward)
    kept_view_land(alice, bob, wiki, lambda t: t.replace("Twin.\n\nTwin.\n\n", "Twin.\n\n"))
    assert (editor.selected_text(), editor.selection_backward()) == ("win.\nIntro", backward), \
        "her selection stays on its text, each end in its place"


# A block next to the block of an end that bob takes out: the end goes
# back into her selection, never over that block or into it (a Backspace
# would take out the rule, or join the rest of her block to the code; a
# key typed would go into the table's cell).
SELECT_ACROSS_BESIDE = {
    "rule": "---",
    "table": "| h1 | h2 |\n|---|---|\n| c1 | c2 |",
    "code": "```\ncode\n```",
}


@pytest.mark.parametrize("backward", [False, True], ids=["forward", "backward"])
@pytest.mark.parametrize("beside", SELECT_ACROSS_BESIDE)
@pytest.mark.parametrize("editor_surface", ["visual"], indirect=True)
def test_a_change_landing_moves_no_selection_end_over_a_block_beside_it(beside, backward, editor_surface,
                                                                         together, wiki):
    block = SELECT_ACROSS_BESIDE[beside]
    wiki.write("main/plans", PAGE.replace("Intro line 20.\n\n", f"Intro line 20.\n\n{block}\n\n")
               .replace("Intro line 23.\n\n", f"{block}\n\nIntro line 23.\n\n"))
    wiki.git("commit", "-qam", "Blocks beside")
    open_, bob = together
    alice = open_("visual")
    editor = page_editor(alice)
    editor.select_across("line 21.", "Intro", backward=backward)
    assert (editor.selected_text(), editor.selection_backward()) == ("line 21.\nIntro", backward)
    # The block of her head taken out: the line 22 forward, 21 backward.
    kept_view_land(alice, bob, wiki, lambda t: t.replace(f"Intro line {21 if backward else 22}.\n\n", ""))
    assert (editor.selected_text(), editor.selection_backward()) == ("Intro" if backward else "line 21.", backward), \
        "the end goes back to her own text"
    editor.press("Backspace")
    editor.expect_text(re.compile(re.escape(block)))
    assert editor.text().count(block) == 2, "nothing she didn't select is taken out"


# A block beside her selection when bob takes out all of it: before it,
# or after it (a rule or an HTML box there must not end up selected
# whole, or a key typed or a Backspace takes it out).
SELECT_ACROSS_GONE = {
    "paragraph": ("Before.", False),
    "heading": ("### Before", False),
    "code": ("```\nbefore\n```", False),
    "rule_after": ("---", True),
    "html_after": ("<div>box</div>", True),
}


@pytest.mark.parametrize("backward", [False, True], ids=["forward", "backward"])
@pytest.mark.parametrize("beside", SELECT_ACROSS_GONE)
@pytest.mark.parametrize("editor_surface", ["visual"], indirect=True)
def test_a_change_taking_out_all_of_a_selection_leaves_the_blocks_beside_it(beside, backward, editor_surface,
                                                                            together, wiki):
    """Nothing of her selection left: a caret, no join of the blocks beside
    it and no block selected, so a key typed and a Backspace leave them."""
    block, after = SELECT_ACROSS_GONE[beside]
    wiki.write("main/plans", PAGE.replace("Intro line 23.", f"{block}\n\nIntro line 23.") if after
               else PAGE.replace("Intro line 20.", block))
    wiki.git("commit", "-qam", "Block beside")
    open_, bob = together
    alice = open_("visual")
    editor = page_editor(alice)
    editor.select_across("line 21.", "Intro", backward=backward)
    assert (editor.selected_text(), editor.selection_backward()) == ("line 21.\nIntro", backward)
    kept_view_land(alice, bob, wiki, lambda t: t.replace("Intro line 21.\n\nIntro line 22.\n\n", ""))
    assert editor.selected_text() == "", "nothing of her selection is left"
    apart = re.escape(block) + r"\n\nX?Intro line 23\."
    editor.type("X")
    editor.expect_text(re.compile(apart))
    editor.press("Backspace")
    editor.expect_text(re.compile(apart))


# bob's change in her block around her selection, her own text left
# unchanged inside it: what he put in at an end stays outside. Each: the
# block's text before, what she selects (select_across: start, end,
# skip), bob's block, the block after her Backspace.
SELECT_AROUND_LANDS = {
    "both_ends": ("Intro line 21.", ("line 2", "1", 2), "Intro XXline 21YY.", "Intro XXYY."),
    "one_end_and_past": ("Intro line 21.", ("line 2", "1", 2), "Intro XXline 21!", "Intro XX!"),
    # One character: a single kept character between his runs is hers.
    "one_char": ("Intro line 2Q1.", ("Q", "", 0), "Intro line 2XQY1.", "Intro line 2XY1."),
}


@pytest.mark.parametrize("backward", [False, True], ids=["forward", "backward"])
@pytest.mark.parametrize("change", SELECT_AROUND_LANDS)
@pytest.mark.parametrize("editor_surface", ["visual"], indirect=True)
def test_a_change_around_a_selection_leaves_it_on_her_text(change, backward, editor_surface, together, wiki):
    """His text put in at both ends of her selection, or at one end with a
    change past the other, lands as steps around her text, not one
    replace over it: her selection stays on her text, and a Backspace
    takes out none of his."""
    block, (start, end, skip), his, left = SELECT_AROUND_LANDS[change]
    if block != "Intro line 21.":
        wiki.write("main/plans", PAGE.replace("Intro line 21.", block))
        wiki.git("commit", "-qam", "Her block")
    open_, bob = together
    alice = open_("visual")
    editor = page_editor(alice)
    editor.select_across(start, end, backward=backward, skip=skip)
    selected = editor.selected_text()
    assert (selected, editor.selection_backward()) == ("Q" if change == "one_char" else "line 21", backward)
    kept_view_land(alice, bob, wiki, lambda t: t.replace(block, his))
    assert (editor.selected_text(), editor.selection_backward()) == (selected, backward), \
        "her selection stays on her text, his outside it"
    editor.press("Backspace")
    editor.expect_text(re.compile(re.escape(left)))


@pytest.mark.parametrize("editor_surface", ["visual"], indirect=True)
def test_a_change_from_a_selection_end_to_past_the_other_selects_nothing(editor_surface, together, wiki):
    """bob's change in her block from right at her selection's start to
    past its end, none of her text left in it, lands as one replace with
    her end inside it: a caret, not his text selected (a Backspace would
    take it out)."""
    open_, bob = together
    alice = open_("visual")
    editor = page_editor(alice)
    editor.select_text("line 21")
    assert editor.selected_text() == "line 21"
    kept_view_land(alice, bob, wiki, lambda t: t.replace("Intro line 21.", "Intro XYZ!"))
    assert editor.selected_text() == "", "nothing she selected is left"
    editor.press("Backspace")
    editor.expect_text(re.compile(r"Intro XYZ\n"))


class TestFirefox:
    """The Firefox cells: the same, in Firefox."""

    @pytest.fixture()
    def browser(self, firefox_browser):
        return firefox_browser

    @pytest.mark.parametrize("doing,surface,place,editor_surface", cell_params({"firefox"}),
                             indirect=["editor_surface"])
    def test_a_change_lands(self, doing, surface, place, editor_surface, together, wiki):
        run_cell(doing, surface, place, together, wiki)


    def test_a_change_landing_never_scrolls_the_window(self, together, wiki):
        kept_view_window_stays(together, wiki)

    def test_the_completion_stays_open_with_its_query_and_choice(self, together, wiki):
        kept_view_completion_stays(together, wiki)

    def test_a_change_landing_holds_no_line_while_her_mouse_is_down(self, together, wiki):
        kept_view_mouse_down_holds(together, wiki)
