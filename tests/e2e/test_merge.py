"""Merge on save in the editor: two people on one page (alice and bob, each
in their own browser context). Changes in different lines merge into the
textarea; the same lines bring up the banner (Reload theirs, Keep mine,
Merge by hand)."""

import contextlib
import re
import time

import pytest
from playwright.sync_api import Error as PlaywrightError
from playwright.sync_api import expect

from conftest import box_of, settle, wait_until
from editor_driver import ask_now, markdown_field, page_editor, save_elsewhere, switch_editor, task_notes
from tests import layout, settings

PAGE = "# Plans\n\n## One\n\nFirst.\n\n## Two\n\nSecond.\n"


@pytest.fixture()
def editors(page, new_page, wiki, monkeypatch):
    """alice's and bob's editors on plans, both loaded from the same text,
    taking a change made elsewhere only at their own saves (took_live
    turns live changes on)."""
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1"), "bob": ("pw", "t2")})
    wiki.write("main/plans", PAGE)
    wiki.git("add", "-A")
    wiki.git("commit", "-qm", "Plans")
    bob = new_page()
    for pg, name in ((page, "alice"), (bob, "bob")):
        pg.request.post("/login", form={"username": name, "password": "pw"})
        pg.goto("/edit/main/plans")
        no_live_changes(pg)
    return page, bob


def type_after(pg, text, anchor):
    """Types text at the end of the line that holds anchor."""
    page_editor(pg).caret_after(anchor)
    pg.keyboard.type(text)


def saved(pg):
    expect(pg.locator("#save-dot")).not_to_have_class("save-dot unsaved", timeout=6000)


@contextlib.contextmanager
def save_at_once(pg):
    """What is typed within is saved at its end, not 2 s later: pg's clock
    (page.clock) jumps over the auto-save's wait (SAVE_AFTER in
    js/editsync.js) and runs on as before. For a test that needs the save
    and nothing of its timing; saved() or the banner is still waited for.
    The clock is put in once: again, it would set the page's date back. So
    not on a page whose clock the test holds (fresh_clock_held)."""
    if not getattr(pg, "clock_jumps", False):
        pg.clock.install()      # before the typing: a timer set earlier isn't moved
        pg.clock_jumps = True
    yield
    pg.clock.fast_forward(2000)


def type_saved(pg, text, anchor):
    """type_after, and the text saved at once."""
    with save_at_once(pg):
        type_after(pg, text, anchor)
    saved(pg)


def no_live_changes(pg):
    """pg's editor doesn't take changes made elsewhere while nothing is
    typed (live changes): a test of a save's merge or clash would otherwise
    depend on whether its question comes before the first key."""
    pg.route("**/api/page-hash/**", lambda route: route.abort())


def took_live(pg, want, by="bob"):
    """pg's editor, nothing typed, takes want once someone is at the tab
    (the pointer moves): no conflict, the note says whose it is."""
    pg.unroute("**/api/page-hash/**")
    pg.mouse.move(3, 3)
    pg.mouse.move(9, 9)
    page_editor(pg).expect_text(want, timeout=8000)
    expect(pg.locator("#merge-note")).to_have_text(f"Merged {by}’s changes")
    expect(pg.locator(".conflict-banner")).to_have_count(0)
    expect(pg.locator("#save-dot")).not_to_have_class("save-dot unsaved")


@pytest.mark.both_surfaces
def test_an_idle_editor_takes_a_change_made_elsewhere(editors, wiki, editor_surface):
    """bob saves; alice, who typed nothing, gets his line without a save of
    her own: nothing written for her, no version made; her next change
    saves on top of his."""
    alice, bob = editors
    type_saved(bob, " By Bob.", "Second.")
    head = wiki.head()
    want = PAGE.replace("Second.", "Second. By Bob.")
    took_live(alice, want)
    assert wiki.read("main/plans") == want
    assert wiki.head() == head
    type_after(alice, " By Alice.", "First.")
    saved(alice)
    assert wiki.read("main/plans") == want.replace("First.", "First. By Alice.")
    expect(alice.locator(".conflict-banner")).to_have_count(0)


def fresh_clock_held(pg):
    """pg's timers stopped (page.clock), so a tint stays until the test runs
    the clock on. While held, expect() and actions that wait for the page
    would wait for ever (page_editor's first look too): look with
    fresh_texts and fresh_seen instead, and resume before them."""
    pg.clock.install()
    pg.clock.pause_at(pg.evaluate("Date.now()") + 1000)


def fresh_seen(pg, predicate):
    """wait_until for a page whose clock is held."""
    wait_until(pg, predicate, settled=False)


def fresh_texts(pg):
    return pg.locator(".zv-host .zv-fresh").all_text_contents()


@pytest.mark.parametrize("editor_surface", ["visual"], indirect=True)
def test_the_visual_editor_marks_the_blocks_it_took_for_a_while(editor_surface, editors, wiki):
    """alice's visual editor, taking bob's line, marks its paragraph (not
    the others) for 4 s; her text and undo are as without the mark."""
    alice, bob = editors
    type_saved(bob, " By Bob.", "Second.")
    editor = page_editor(alice)
    fresh_clock_held(alice)
    alice.unroute("**/api/page-hash/**")
    alice.mouse.move(3, 3)
    alice.clock.run_for(2500)               # to the editor's next question
    fresh_seen(alice, lambda: fresh_texts(alice) == ["Second. By Bob."])
    editor.caret_after("First.")
    alice.keyboard.type(" By Alice.")
    fresh_seen(alice, lambda: "By Alice" in editor.text())
    assert fresh_texts(alice) == ["Second. By Bob."]    # mapped through her typing
    alice.clock.run_for(3900)
    assert fresh_texts(alice) == ["Second. By Bob."]
    alice.clock.run_for(200)
    assert fresh_texts(alice) == []
    alice.clock.resume()
    expect(alice.locator("#merge-note")).to_have_text("Merged bob’s changes")
    alice.keyboard.press("Control+z")
    editor.expect_text(PAGE.replace("Second.", "Second. By Bob."))


@pytest.mark.parametrize("editor_surface", ["visual"], indirect=True)
def test_a_merge_that_met_nothing_new_marks_the_visual_text_saved(editor_surface, editors, wiki):
    """bob saved the very line alice then types: her save merges to her own
    text, which the visual editor already shows. It takes it as saved (as
    any save): her typed paragraph is its saved text again, written without
    serializing it."""
    alice, bob = editors
    type_saved(bob, " Same.", "First.")
    type_saved(alice, " Same.", "First.")
    expect(alice.locator("#merge-note")).to_have_text("Merged bob’s changes")
    calls = alice.evaluate("""async () => {
        const s = (await import('/public/js/editor.js')).editorSurface, md = s.editor.markdown;
        const serialize = md.serialize;
        let calls = 0;
        md.serialize = json => { calls++; return serialize.call(md, json); };
        try { s.getText(); } finally { md.serialize = serialize; }
        return calls;
    }""")
    assert (wiki.read("main/plans"), calls) == (PAGE.replace("First.", "First. Same."), 0)


@pytest.mark.parametrize("editor_surface", ["visual"], indirect=True)
@pytest.mark.parametrize("broken", ["Decoration.node", "DecorationSet.prototype.add"])
def test_a_tint_that_fails_takes_the_change_all_the_same(editor_surface, editors, wiki, broken):
    """The tint failing (a test breaks its parts) leaves the take as it is
    without it: bob's line in, the visual editor kept, and alice's next save
    writes both lines."""
    alice, bob = editors
    alice.evaluate("""async broken => {
        const m = await import('/public/vendor/tiptap/tiptap.js');
        const [cls, ...path] = broken.split('.'), name = path.pop();
        const at = path.reduce((o, k) => o[k], m[cls]), was = at[name];
        at[name] = function (...args) {   // the tint's calls only (zvFresh in a decoration's spec)
            if (args.flat().some(a => a?.zvFresh !== undefined || a?.spec?.zvFresh !== undefined)) throw new Error('a test: no tint');
            return was.apply(this, args);
        };
    }""", broken)
    type_saved(bob, " By Bob.", "Second.")
    want = PAGE.replace("Second.", "Second. By Bob.")
    took_live(alice, want)
    expect(alice.locator("#editor-form[data-surface=visual]")).to_have_count(1)
    expect(alice.locator(".zv-host .zv-fresh")).to_have_count(0)
    type_saved(alice, " By Alice.", "First.")
    assert wiki.read("main/plans") == want.replace("First.", "First. By Alice.")


def test_an_idle_section_editor_takes_a_change_to_its_section(editors, wiki):
    """alice edits ## Two alone; bob changes the page: her section is the
    page's as it is now."""
    alice, bob = editors
    alice.goto("/edit/main/plans?section=2")
    page_editor(alice).expect_text("## Two\n\nSecond.")
    type_saved(bob, " By Bob.", "Second.")
    took_live(alice, "## Two\n\nSecond. By Bob.")
    type_after(alice, " By Alice.", "By Bob.")
    saved(alice)
    assert wiki.read("main/plans") == PAGE.replace("Second.", "Second. By Bob. By Alice.")


@pytest.mark.both_surfaces
def test_changes_in_other_lines_merge_into_the_textarea(editors, wiki, editor_surface):
    alice, bob = editors
    type_saved(bob, " By Bob.", "Second.")
    editor = page_editor(alice)
    fresh_clock_held(alice)
    editor.caret_after("First.")
    alice.keyboard.type(" By Alice.")
    alice.clock.run_for(2500)        # to her auto-save
    fresh_seen(alice, lambda: "By Bob" in editor.text())
    if editor_surface == "visual":
        assert fresh_texts(alice) == ["Second. By Bob."]   # his, not hers
    alice.clock.resume()
    saved(alice)
    editor.expect_text(PAGE.replace("First.", "First. By Alice.").replace("Second.", "Second. By Bob."))
    expect(alice.locator("#merge-note")).to_have_text("Merged bob’s changes")
    expect(alice.locator(".conflict-banner")).to_have_count(0)
    assert wiki.read("main/plans") == editor.text()
    # Her cursor stayed where she typed.
    if editor_surface == "markdown":
        assert editor.caret() == editor.text().index("By Alice.") + len("By Alice.")
    else:
        editor.type("!")
        editor.expect_text(re.compile(r"First\. By Alice\.!\n"))
        alice.keyboard.press("Control+z")
        editor.expect_text(re.compile(r"First\. By Alice\.\n"))
    # bob's next save takes alice's line in the same way.
    type_after(bob, "!", "By Bob.")
    saved(bob)
    page_editor(bob).expect_text(re.compile("First. By Alice."))
    # Undo takes back only his own typing, never her line that came in.
    bob.keyboard.press("Control+z")
    page_editor(bob).expect_text(PAGE.replace("First.", "First. By Alice.").replace("Second.", "Second. By Bob."))


def test_both_adding_an_item_at_a_lists_end_is_no_clash(editors, wiki):
    """alice and bob both add an item at the end of one list: no banner;
    the page and both editors hold bob's item, saved first, then hers."""
    alice, bob = editors
    listed = PAGE + "\n- one\n- two\n"
    wiki.write("main/plans", listed)
    wiki.git("commit", "-qam", "A list")
    for pg in editors:
        pg.goto("/edit/main/plans")
    for pg, item in ((bob, "bob's"), (alice, "alice's")):
        page_editor(pg).caret_after("- two")
        with save_at_once(pg):
            page_editor(pg).insert("\n- " + item)
        saved(pg)
    want = listed + "- bob's\n- alice's\n"
    page_editor(alice).expect_text(want)
    expect(alice.locator("#merge-note")).to_have_text("Merged bob’s changes")
    expect(alice.locator(".conflict-banner")).to_have_count(0)
    assert wiki.read("main/plans") == want
    took_live(bob, want, by="alice")


def live_asked(pg):
    """pg's editor, live changes on, asked whether its page changed (the
    pointer moved, someone is at the tab) and had its answer."""
    pg.unroute("**/api/page-hash/**")
    with pg.expect_response("**/api/page-hash/**", timeout=8000):
        pg.mouse.move(3, 3)
        pg.mouse.move(9, 9)
    pg.wait_for_timeout(100)   # the answer taken


def no_merge_note(pg):
    """No merge note under Done now (it hides itself after 5 s, so expect's
    wait would pass anyway)."""
    assert pg.evaluate("document.getElementById('merge-note').hidden")


def asks_nothing(pg):
    """pg's editor, live changes on, the pointer moved twice over two of
    its turns, doesn't ask whether its page changed: it asks only who else
    is editing (no hash, so nothing comes to take)."""
    pg.unroute("**/api/page-hash/**")
    asked = []
    pg.on("request", lambda r: asked.append(r.url) if "/api/page-hash/" in r.url else None)
    for at in (3, 9):
        pg.mouse.move(at, at)
        pg.wait_for_timeout(5600)
    assert asked and not [url for url in asked if "hash=" in url]


def test_a_section_editor_takes_no_note_for_another_section(editors, wiki):
    """bob changes ## One; alice's editor on ## Two takes the new hash and
    range alone: no note, and her next save is no merge."""
    alice, bob = editors
    alice.goto("/edit/main/plans?section=2")
    page_editor(alice).expect_text("## Two\n\nSecond.")
    type_saved(bob, " By Bob.", "First.")
    live_asked(alice)
    no_merge_note(alice)
    page_editor(alice).expect_text("## Two\n\nSecond.")
    type_after(alice, " By Alice.", "Second.")
    with alice.expect_response("**/api/save/main/plans") as res:
        pass
    assert not res.value.json().get("merged")
    assert wiki.read("main/plans") == PAGE.replace("First.", "First. By Bob.").replace("Second.", "Second. By Alice.")


def test_unsaved_typing_takes_a_change_in_other_lines_and_stays_unsaved(editors, wiki):
    """alice's typing isn't saved (her saves fail): her question asks with
    the hash all the same, and bob's change, in another line, goes in over
    her typing; the dot stays on, the page holds his change alone."""
    alice, bob = editors
    type_saved(bob, " By Bob.", "Second.")
    alice.route("**/api/save/**", lambda route: route.abort())
    with alice.expect_request("**/api/save/**"):   # her auto-save tried and failed
        type_after(alice, " By Alice.", "First.")
    alice.unroute("**/api/page-hash/**")
    ask_now(alice)
    page_editor(alice).expect_text(PAGE.replace("First.", "First. By Alice.").replace("Second.", "Second. By Bob."))
    expect(alice.locator("#merge-note")).to_have_text("Merged bob’s changes")
    expect(alice.locator("#save-dot")).to_have_class("save-dot unsaved")
    assert wiki.read("main/plans") == PAGE.replace("Second.", "Second. By Bob.")


@pytest.mark.both_surfaces
def test_typing_on_takes_the_other_persons_lines_before_a_pause(editors, wiki, editor_surface):
    """alice types on while each of her saves is on its way (a pause
    shorter than a save's round trip; her saves held by a route) and bob
    adds a line elsewhere: his line shows in her editor at her first
    save's answer, while her next save is still held; her caret stays on
    its character, and all of her typing is in the page at the end."""
    alice, bob = editors
    type_saved(bob, "\n\nBob's line.", "Second.")
    held = []
    alice.route("**/api/save/**", lambda route: held.append(route))
    type_after(alice, " A", "First.")
    wait_until(alice, lambda: held, settled=False)      # her first save on its way
    alice.keyboard.type("B")
    held[0].continue_()
    editor = page_editor(alice)
    editor.expect_text(re.compile(r"First\. AB\n[\s\S]*Second\.\n\nBob's line\."))
    expect(alice.locator("#merge-note")).to_have_text("Merged bob’s changes")
    expect(alice.locator("#save-dot")).to_have_class("save-dot unsaved")
    assert editor.caret_spot().before.endswith("First. AB")
    alice.keyboard.type("C")
    editor.expect_text(re.compile(r"First\. ABC\n"))
    alice.unroute("**/api/save/**")
    for route in held[1:]:
        route.continue_()
    saved(alice)
    want = PAGE.replace("First.", "First. ABC").replace("Second.", "Second.\n\nBob's line.")
    editor.expect_text(want)
    assert wiki.read("main/plans") == want
    expect(alice.locator(".conflict-banner")).to_have_count(0)


@pytest.mark.both_surfaces
def test_nothing_is_taken_while_a_composition_is_open(editors, wiki, editor_surface):
    """alice composes a character (an IME: a composition held open) after
    typing: bob's line in another place is not put in meanwhile; once the
    composition ends, the next question takes it, and the composed
    character is in the page once."""
    alice, bob = editors
    type_saved(bob, "\n\nBob's line.", "Second.")
    alice.route("**/api/save/**", lambda route: route.abort())
    type_after(alice, " A", "First.")
    cdp = alice.context.new_cdp_session(alice)
    cdp.send("Input.imeSetComposition", {"text": "か", "selectionStart": 1, "selectionEnd": 1})
    alice.unroute("**/api/page-hash/**")
    ask_now(alice)
    ask_now(alice)      # in the save queue: the first answer is taken or left by now
    editor = page_editor(alice)
    assert "Bob's line." not in editor.text()
    cdp.send("Input.insertText", {"text": "か"})
    ask_now(alice)
    editor.expect_text(re.compile(r"First\. Aか\n[\s\S]*Bob's line\."))
    alice.unroute("**/api/save/**")
    alice.keyboard.type("!")
    saved(alice)
    want = PAGE.replace("First.", "First. Aか!").replace("Second.", "Second.\n\nBob's line.")
    editor.expect_text(want)
    assert wiki.read("main/plans") == want


def test_a_take_in_a_section_editor_saves_into_the_right_place(editors, wiki):
    """alice edits ## Two and types; bob adds a line to ## One (her
    section moves) and one at her section's end (it grows): she takes his
    line over her typing, and her next save goes into her section as it
    is now, the page whole."""
    alice, bob = editors
    page = PAGE.replace("Second.", "Second.\n\nThird.\n\nFourth.")
    wiki.write("main/plans", page)
    wiki.git("commit", "-qam", "Longer")
    bob.goto("/edit/main/plans")
    alice.goto("/edit/main/plans?section=2")
    page_editor(alice).expect_text("## Two\n\nSecond.\n\nThird.\n\nFourth.")
    with save_at_once(bob):
        type_after(bob, " By Bob, a longer line.", "First.")
        type_after(bob, "\n\nBob's line.", "Fourth.")
    saved(bob)
    alice.route("**/api/save/**", lambda route: route.abort())
    with alice.expect_request("**/api/save/**"):
        type_after(alice, " A", "Second.")
    alice.unroute("**/api/page-hash/**")
    ask_now(alice)
    page_editor(alice).expect_text("## Two\n\nSecond. A\n\nThird.\n\nFourth.\n\nBob's line.")
    alice.unroute("**/api/save/**")
    alice.keyboard.type("B")
    saved(alice)
    assert wiki.read("main/plans") == page.replace("First.", "First. By Bob, a longer line.") \
        .replace("Second.", "Second. AB").replace("Fourth.", "Fourth.\n\nBob's line.")


def test_an_editor_with_the_banner_up_asks_nothing(clash):
    """The clash banner is up: the editor doesn't ask for changes, its text
    stays."""
    alice, _, _ = clash
    asks_nothing(alice)


@pytest.mark.parametrize("editor_surface", ["visual"], indirect=True)
def test_a_change_the_visual_editor_cant_take_says_nothing_and_isnt_tried_again(editor_surface, editors, wiki):
    """bob's text can't be shown (the visual surface can't read it, nor hand
    its own to markdown): nothing is put in, no note, and the same change
    isn't tried again at the next question."""
    alice, bob = editors
    page_editor(alice)
    alice.evaluate("""async () => {
        const s = (await import('/public/js/editor.js')).editorSurface;
        window.zoneTriedApply = 0;
        s.applyText = () => { window.zoneTriedApply++; throw new Error('a test: the merged text'); };
        s.getText = () => null;
    }""")
    type_saved(bob, " By Bob.", "Second.")
    live_asked(alice)
    no_merge_note(alice)
    with alice.expect_response("**/api/page-hash/**", timeout=8000):
        alice.mouse.move(20, 20)
    alice.wait_for_timeout(100)
    assert alice.evaluate("window.zoneTriedApply") == 1
    no_merge_note(alice)


@pytest.mark.both_surfaces
def test_typing_on_while_a_merge_comes_back_settles(editors, wiki):
    """alice types on before her save's merged answer is back: her textarea
    is left alone, and her next save merges bob's change in again."""
    alice, bob = editors
    type_saved(bob, " By Bob.", "Second.")
    alice.evaluate("""() => {
        const f = window.fetch;
        window.zoneSavesHeld = 0;
        window.zoneSavesMerged = [];
        window.fetch = async (...args) => {
            const save = String(args[0]).includes('/api/save/');
            if (save) window.zoneSavesHeld++;
            const res = await f(...args);
            if (save) {
                const body = await res.clone().json().catch(() => null);
                window.zoneSavesMerged.push(Boolean(body && body.merged));
                // The first answer waits for the test, later ones go through.
                if (!window.zoneSaveGoesOn) await new Promise(r => { window.zoneSaveGoesOn = r; });
                window.zoneSavesHeld--;
            }
            return res;
        };
    }""")
    type_after(alice, " A", "First.")
    # The save is out (2 s after the key) and its answer back, held from the
    # editor until she has typed on, however long the server took.
    alice.wait_for_function("() => window.zoneSavesMerged.length === 1", timeout=15000)
    assert alice.evaluate("[window.zoneSavesHeld, window.zoneSavesMerged]") == [1, [True]]
    alice.keyboard.type("B")
    alice.evaluate("() => window.zoneSaveGoesOn()")
    saved(alice)
    want = PAGE.replace("First.", "First. AB").replace("Second.", "Second. By Bob.")
    page_editor(alice).expect_text(want, timeout=10000)
    assert wiki.read("main/plans") == want


@pytest.fixture()
def clash(editors):
    """bob and alice changed the same line; alice's save is refused."""
    alice, bob = editors
    type_saved(bob, " By Bob.", "First.")
    with save_at_once(alice):
        type_after(alice, " By Alice.", "First.")
    banner = alice.locator(".conflict-banner")
    expect(banner).to_contain_text("bob changed the same lines", timeout=6000)
    return alice, bob, banner


BOXED = "# Board\n\n> [!TIP]\n> Mine.\n\nMiddle.\n\nLast.\n"


@pytest.fixture()
def boxed(editors, wiki):
    """alice's and bob's editors on a page with a callout, alice's opened
    as markdown, the caret at its end: alice, bob and her box's textarea."""
    wiki.write("main/board", BOXED)
    wiki.git("add", "-A")
    wiki.git("commit", "-qm", "Board")
    for pg in editors:
        pg.goto("/edit/main/board")
    alice, bob = editors
    page_editor(alice)
    alice.get_by_role("button", name="Edit as markdown", exact=True).click()
    raw = alice.locator(".zv-box-raw")
    expect(raw).to_be_focused()
    raw.press("Control+End")
    return alice, bob, raw


def lose_first_save(pg, done=lambda route: route.continue_()):
    """pg's next save is written, its answer lost; done: what a Done after it gets."""
    posts = []

    def lose(route):
        posts.append(route)
        if len(posts) == 1:
            route.fetch()
            route.abort()
        elif 'name="done"' in (route.request.post_data or ""):
            done(route)
        else:
            route.continue_()
    pg.route("**/api/save/**", lose)


@pytest.mark.parametrize("editor_surface", ["visual"], indirect=True)
def test_another_change_waits_for_a_box_typed_in(editor_surface, boxed, wiki):
    """bob's change in other lines, saved while alice types in a box: her
    save is merged with it and her box stays as it is, the caret in it; it
    comes into her editor once she applies, and neither text is lost."""
    alice, bob, raw = boxed
    type_saved(bob, " By Bob.", "Last.")
    alice.keyboard.type(" By Alice.")
    both = BOXED.replace("Mine.", "Mine. By Alice.").replace("Last.", "Last. By Bob.")
    wait_until(alice, lambda: wiki.read("main/board") == both)
    expect(raw).to_be_focused()
    alice.unroute("**/api/page-hash/**")
    with alice.expect_response("**/api/page-hash/**"):
        alice.mouse.move(3, 3)
    alice.keyboard.type(" More.")
    expect(raw).to_have_value("> [!TIP]\n> Mine. By Alice. More.")
    both = both.replace("By Alice.", "By Alice. More.")
    wait_until(alice, lambda: wiki.read("main/board") == both)
    expect(alice.locator(".zv-host")).not_to_contain_text("By Bob.")
    raw.press("Control+Enter")
    alice.mouse.move(9, 9)
    page_editor(alice).expect_text(both, timeout=8000)
    saved(alice)
    assert wiki.read("main/board") == both
    expect(alice.locator(".conflict-banner")).to_have_count(0)


@pytest.mark.parametrize("editor_surface", ["visual"], indirect=True)
def test_a_lost_save_merged_with_another_change_says_that_it_waits_for_the_box(editor_surface, boxed, wiki):
    """alice's save, merged with bob's change, loses its answer while she
    types in a box: nothing is sent while the box is typed in, and the
    notice says why; applied, both texts are saved."""
    alice, bob, raw = boxed
    save_elsewhere(bob.request, "main/board", BOXED.replace("Last.", "Last. By Bob."))
    lose_first_save(alice)
    alice.unroute("**/api/page-hash/**")
    alice.keyboard.type(" By Alice.")
    notice = alice.locator("#save-failed")
    expect(notice).to_contain_text("couldn’t be reached", timeout=8000)
    alice.keyboard.type(" More.")
    expect(notice).to_contain_text("press Apply or Cancel", timeout=8000)
    expect(notice).not_to_contain_text("reached")
    raw.press("Control+Enter")
    both = BOXED.replace("Mine.", "Mine. By Alice. More.").replace("Last.", "Last. By Bob.")
    wait_until(alice, lambda: wiki.read("main/board") == both)
    expect(notice).to_have_count(0)
    page_editor(alice).expect_text(both)


@pytest.mark.parametrize("editor_surface", ["visual"], indirect=True)
def test_cancel_leaves_another_change_that_came_into_the_box(editor_surface, boxed, wiki):
    """Done after a lost save takes the page, bob's change in alice's open
    box too, and fails: Escape in the box doesn't undo bob's change."""
    alice, bob, _ = boxed
    text = BOXED.replace("Mine.", "Mine.\n>\n> Two.\n>\n> Three.")
    alice.keyboard.press("Control+Enter")
    page_editor(alice).set_text(text)
    saved(alice)
    alice.get_by_role("button", name="Edit as markdown", exact=True).click()
    raw = alice.locator(".zv-box-raw")
    expect(raw).to_be_focused()
    raw.evaluate("e => { const at = e.value.indexOf('Mine.') + 5; e.setSelectionRange(at, at); }")
    save_elsewhere(bob.request, "main/board", text.replace("Three.", "Three. By Bob."))
    lose_first_save(alice, done=lambda route: route.fulfill(status=500, content_type="text/plain", body="boom"))
    alice.keyboard.type(" By Alice.")
    expect(alice.locator("#save-failed")).to_be_visible(timeout=8000)
    alice.keyboard.type(" More.")
    alice.unroute("**/api/page-hash/**")
    alice.keyboard.press("Control+s")
    expect(raw).to_have_value(re.compile("By Alice. More.\n>\n> Two.\n>\n> Three. By Bob."))
    expect(raw).to_be_editable()
    raw.press("Escape")
    expect(raw).to_have_count(0)
    expect(alice.locator(".zv-box-callout")).to_contain_text("Three. By Bob.")


@pytest.mark.parametrize("editor_surface", ["visual"], indirect=True)
def test_a_box_stays_open_with_its_text_under_the_banner(editor_surface, boxed, wiki):
    """Under the banner a box typed in can't be applied, left or typed in,
    and keeps its text; Keep mine writes that text, and the box goes on."""
    alice, bob, raw = boxed
    save_elsewhere(bob.request, "main/board", BOXED.replace("Mine.", "Theirs."))
    alice.keyboard.type(" By Alice.")
    banner = alice.locator(".conflict-banner")
    expect(banner).to_be_visible(timeout=8000)
    typed = "> [!TIP]\n> Mine. By Alice."
    raw.press("Control+Enter")
    raw.press("Escape")
    alice.keyboard.type(" Later.")
    expect(raw).to_have_value(typed)
    expect(alice.get_by_role("button", name="Apply")).to_be_disabled()
    banner.get_by_role("button", name="Keep mine").click()
    expect(banner).to_have_count(0)
    mine = BOXED.replace("Mine.", "Mine. By Alice.")
    assert wiki.read("main/board") == mine
    raw.press("Control+End")
    alice.keyboard.type(" Later.")
    alice.get_by_role("button", name="Apply").click()
    expect(raw).to_have_count(0)
    page_editor(alice).expect_text(mine.replace("By Alice.", "By Alice. Later."))


@pytest.mark.both_surfaces
def test_merge_by_hand_waits_for_the_markers_to_go(clash, wiki, editor_surface):
    alice, _, banner = clash
    banner.get_by_role("button", name="Merge by hand").click()
    expect(banner).to_have_count(0)
    # The markers are lines of text: the visual editor swaps to markdown, and says why.
    expect(alice.locator("#editor-form[data-surface=markdown]")).to_have_count(1)
    note = alice.locator("#editor-note")
    if editor_surface == "visual":
        expect(note).to_have_text("Merging by hand is done in the markdown editor.")
    else:
        expect(note).to_be_hidden()
    editor = page_editor(alice)
    editor.expect_text(re.compile(r"<<<<<<< yours\nFirst\. By Alice\.\n=======\nFirst\. By Bob\.\n>>>>>>> bob"))
    alice.wait_for_timeout(2500)
    assert "By Alice" not in wiki.read("main/plans")      # not saved with the markers in
    resolved = PAGE.replace("First.", "First. By Bob and Alice.")
    with save_at_once(alice):
        editor.select_all()
        editor.insert(resolved)
    saved(alice)
    assert wiki.read("main/plans") == resolved
    expect(alice.locator(".conflict-banner")).to_have_count(0)


@pytest.mark.both_surfaces
def test_the_text_is_read_only_while_the_banner_shows(clash, wiki):
    """Under the banner keys and the formatting bar change nothing (a
    choice would replace what they typed), and the banner says so; Keep
    mine writes the text the field holds, and the field takes keys again
    once the banner is gone."""
    alice, _, banner = clash
    expect(banner).to_contain_text("The text can’t be changed until you choose.")
    editor = page_editor(alice)
    held = editor.text()
    # The field itself (the visual one isn't contenteditable now).
    field = markdown_field(alice).locator
    (field if field.is_visible() else alice.locator("#editor-form .zv-host .ProseMirror")).click()
    alice.keyboard.type(" Later.")
    alice.locator(".format-bar:visible, .zv-toolbar:visible").first.get_by_role("button", name="Table", exact=True).click()
    alice.wait_for_timeout(100)
    assert editor.text() == held
    banner.get_by_role("button", name="Keep mine").click()
    expect(banner).to_have_count(0)
    assert wiki.read("main/plans") == PAGE.replace("First.", "First. By Alice.")
    type_saved(alice, " Later.", "By Alice.")
    assert wiki.read("main/plans") == PAGE.replace("First.", "First. By Alice. Later.")


@pytest.mark.both_surfaces
def test_merge_by_hand_waits_and_its_buttons_wait_while_it_asks(clash):
    """The click's question on its way: the banner's buttons wait; then the
    markers, in a field that takes keys."""
    alice, _, banner = clash
    held = []
    alice.route("**/api/save/**", lambda route: held.append(route))
    banner.get_by_role("button", name="Merge by hand").click()
    wait_until(alice, lambda: held, settled=False)
    for name in ("Reload theirs", "Merge by hand", "Keep mine"):
        expect(banner.get_by_role("button", name=name)).to_be_disabled()
    alice.unroute("**/api/save/**")
    for route in held:
        route.continue_()
    expect(banner).to_have_count(0)
    editor = page_editor(alice)
    editor.expect_text(re.compile(r"<<<<<<< yours\nFirst\. By Alice\.\n=======\nFirst\. By Bob\.\n>>>>>>> bob"))
    type_after(alice, " More.", "Second.")
    assert "Second. More." in editor.text()


@pytest.mark.both_surfaces
def test_merge_by_hand_that_cant_ask_keeps_the_banner_and_says_so(clash):
    alice, _, banner = clash
    alice.route("**/api/save/**", lambda route: route.fulfill(status=500, body="boom"))
    banner.get_by_role("button", name="Merge by hand").click()
    expect(banner).to_contain_text("Zonewiki couldn’t merge your text with theirs just now. Your text is still here.")
    for name in ("Reload theirs", "Merge by hand", "Keep mine"):
        expect(banner.get_by_role("button", name=name)).to_be_enabled()
    assert "First. By Alice." in page_editor(alice).text()
    assert "<<<<<<<" not in page_editor(alice).text()


@pytest.mark.both_surfaces
def test_reload_theirs_sets_aside_the_text_under_the_banner(clash, wiki):
    alice, _, banner = clash
    banner.get_by_role("button", name="Reload theirs").click()
    page_editor(alice).expect_text(PAGE.replace("First.", "First. By Bob."))
    assert "First. By Alice." in wiki.git("show", "HEAD~1:plans.md")


def test_merge_by_hand_leaves_nothing_to_undo(clash):
    """The markers hold bob's side: one Ctrl+Z must not take it out (the
    field's own history starts over, docs/spec/editor.md, Undo)."""
    alice, _, banner = clash
    banner.get_by_role("button", name="Merge by hand").click()
    field = markdown_field(alice).locator
    expect(field).to_have_value(re.compile(r"=======\nFirst\. By Bob\.\n>>>>>>> bob"))
    merged = field.input_value()
    field.focus()
    alice.keyboard.press("Control+z")
    alice.keyboard.press("Control+z")
    alice.wait_for_timeout(300)
    assert field.input_value() == merged


def test_keep_mine_of_changes_left_leaves_nothing_to_undo(editors, wiki):
    """Keep mine puts her left text over his: one Ctrl+Z must not bring
    his back over hers."""
    alice, bob = editors
    type_saved(bob, " By Bob.", "First.")
    type_after(alice, " By Alice.", "First.")
    alice.goto("/page/main/index")
    wait_until(alice, (wiki.root / ".zone/drafts/alice/main/plans.json").exists)
    alice.goto("/edit/main/plans")
    banner = alice.locator(".conflict-banner")
    banner.get_by_role("button", name="Keep mine").click()
    expect(banner).to_have_count(0)
    field = markdown_field(alice).locator
    expect(field).to_have_value(PAGE.replace("First.", "First. By Alice."))
    field.focus()
    alice.keyboard.press("Control+z")
    alice.wait_for_timeout(300)
    assert field.input_value() == PAGE.replace("First.", "First. By Alice.")


@pytest.mark.both_surfaces
def test_reload_theirs_keeps_mine_in_the_history(clash, wiki):
    alice, _, banner = clash
    banner.get_by_role("button", name="Reload theirs").click()
    page_editor(alice).expect_text(PAGE.replace("First.", "First. By Bob."))
    log = wiki.git("log", "--format=%an %s").splitlines()
    assert log[:3] == ["alice Reload main/plans", "alice Set aside an edit of main/plans", "bob Save main/plans"]
    assert "First. By Alice." in wiki.git("show", "HEAD~1:plans.md")


@pytest.mark.both_surfaces
def test_keep_mine_overwrites_with_theirs_in_git(clash, wiki):
    alice, _, banner = clash
    banner.get_by_role("button", name="Keep mine").click()
    expect(banner).to_have_count(0)
    assert wiki.read("main/plans") == PAGE.replace("First.", "First. By Alice.")
    assert wiki.git("log", "-1", "--format=%an %s").strip() == "bob Save main/plans"
    assert "First. By Bob." in wiki.git("show", "HEAD:plans.md")
    # Her editor saves on from what Keep mine wrote: no merge, no banner.
    type_saved(alice, " Again.", "By Alice.")
    no_merge_note(alice)
    expect(alice.locator(".conflict-banner")).to_have_count(0)
    assert wiki.read("main/plans") == PAGE.replace("First.", "First. By Alice. Again.")


def test_keep_mine_of_an_ignored_page_is_refused_and_merged_by_hand(editors, wiki):
    """A page git ignores, whose text no version keeps: Keep mine is refused
    with what can be done, theirs stays on the page and mine in the editor;
    Merge by hand then saves."""
    alice, bob = editors
    wiki.git("rm", "-q", "--cached", "plans.md")
    wiki.git("commit", "-qm", "Keep plans out")
    (wiki.root / "main" / ".gitignore").write_text("plans.md\n")
    type_saved(bob, " By Bob.", "First.")
    with save_at_once(alice):
        type_after(alice, " By Alice.", "First.")
    banner = alice.locator(".conflict-banner:not(#save-failed)")
    banner.get_by_role("button", name="Keep mine").click()
    failed = alice.locator("#save-failed")
    expect(failed).to_contain_text("git keeps nothing of “main/plans.md”")
    expect(failed).to_contain_text("Copy your text, or press Merge by hand")
    expect(banner).to_be_visible()
    assert wiki.read("main/plans") == PAGE.replace("First.", "First. By Bob.")
    page_editor(alice).expect_text(PAGE.replace("First.", "First. By Alice."))
    banner.get_by_role("button", name="Merge by hand").click()
    expect(banner).to_have_count(0)
    editor = page_editor(alice)
    editor.expect_text(re.compile("By Alice.*By Bob", re.S))
    resolved = PAGE.replace("First.", "First. By Bob and Alice.")
    with save_at_once(alice):
        editor.select_all()
        editor.insert(resolved)
    saved(alice)
    expect(failed).to_have_count(0)
    assert wiki.read("main/plans") == resolved


@pytest.mark.both_surfaces
def test_done_on_a_clash_shows_the_banner_with_its_choices(editors):
    alice, bob = editors
    type_saved(bob, " By Bob.", "First.")
    type_after(alice, " By Alice.", "First.")
    alice.get_by_role("button", name="Done").click()     # before her auto-save
    banner = alice.locator(".conflict-banner")
    expect(banner).to_contain_text("bob changed the same lines")
    expect(banner.get_by_role("button", name="Merge by hand")).to_be_visible()
    assert "/edit/main/plans" in alice.url


@pytest.mark.both_surfaces
def test_changes_left_in_conflict_come_back_on_the_next_visit(editors, wiki):
    """alice leaves the page before her clashing change is saved: it is kept
    for her (not in the page), and her next visit offers the choices."""
    alice, bob = editors
    type_saved(bob, " By Bob.", "First.")
    type_after(alice, " By Alice.", "First.")
    alice.goto("/page/main/index")                  # before her auto-save: the save on leaving
    kept = wiki.root / ".zone/drafts/alice/main/plans.json"
    wait_until(alice, kept.exists)
    assert "By Alice" not in wiki.read("main/plans")
    alice.goto("/edit/main/plans")
    banner = alice.locator(".conflict-banner")
    expect(banner).to_contain_text("You left changes here")
    expect(banner.get_by_role("button", name="Merge by hand")).to_be_visible()
    fresh_clock_held(alice)
    banner.get_by_role("button", name="Keep mine").dispatch_event("click")
    fresh_seen(alice, lambda: banner.count() == 0)
    assert fresh_texts(alice) == []       # her own text: no tint
    alice.clock.resume()
    assert wiki.read("main/plans") == PAGE.replace("First.", "First. By Alice.")
    assert not kept.exists()
    assert "First. By Bob." in wiki.git("show", "HEAD:plans.md")     # his, in git



def test_an_editor_left_open_never_saves_as_the_next_user_signed_in(editors, wiki):
    """alice's session ends without Sign out and bob signs in in her
    browser: her editor still open saves nothing as his, neither its
    auto-save nor Done; the Not saved notice says someone else is signed
    in. Signed in again, her text is saved as hers."""
    alice, _ = editors
    alice.request.post("/login", form={"username": "bob", "password": "pw"})
    type_after(alice, " By Alice.", "First.")
    failed = alice.locator("#save-failed")
    expect(failed).to_contain_text("no longer signed in as alice", timeout=8000)
    alice.get_by_role("button", name="Done").click()
    expect(failed).to_contain_text("no longer signed in as alice")
    settle(alice)
    assert "/edit/main/plans" in alice.url
    assert wiki.read("main/plans") == PAGE
    assert not (wiki.root / ".zone/drafts/bob/main/plans.json").exists()
    alice.request.post("/login", form={"username": "alice", "password": "pw"})
    alice.reload()
    wait_until(alice, lambda: "First. By Alice." in wiki.read("main/plans"))


def test_make_task_in_an_editor_left_open_makes_no_task_of_the_next_users(editors, wiki):
    """bob signed in in alice's browser since her editor opened: her Make
    task is refused, the dialog back with why, no task made and her text
    as it was."""
    alice, _ = editors
    made = []
    alice.on("response", lambda r: made.append(r.status) if r.url.endswith("/api/tasks") and r.request.method == "POST" else None)
    page_editor(alice).caret_after("First.")
    alice.request.post("/login", form={"username": "bob", "password": "pw"})
    alice.locator('.fmt-btn[data-fmt="maketask"]').click()
    modal = alice.locator("#task-edit-modal")
    expect(modal).to_be_visible()
    alice.locator("#task-edit-title").press("Enter")
    expect(alice.get_by_text("no longer signed in as alice")).to_be_visible()
    expect(modal).to_be_visible()
    assert made == [403]
    assert alice.request.get("/api/tasks").json() == []
    assert wiki.read("main/plans") == PAGE


def test_make_tasks_of_several_lines_refused_brings_the_dialog_back(editors, wiki):
    """Several lines the same: refused at the first, the dialog back with
    the tags typed; saved again once alice is back, her tasks."""
    alice, _ = editors
    made = []
    alice.on("response", lambda r: made.append(r.status) if r.url.endswith("/api/tasks") and r.request.method == "POST" else None)
    page_editor(alice).select_all()
    alice.request.post("/login", form={"username": "bob", "password": "pw"})
    alice.locator('.fmt-btn[data-fmt="maketask"]').click()
    modal = alice.locator("#task-edit-modal")
    expect(modal).to_be_visible()
    alice.locator("#task-edit-tags").fill("typedtag")
    modal.get_by_role("button", name="Save").click()
    expect(alice.get_by_text("no longer signed in as alice")).to_be_visible()
    expect(modal).to_be_visible()
    expect(modal).to_contain_text("typedtag")
    assert made == [403]
    assert alice.request.get("/api/tasks").json() == []
    assert wiki.read("main/plans") == PAGE
    alice.request.post("/login", form={"username": "alice", "password": "pw"})
    modal.get_by_role("button", name="Save").click()
    expect(alice.locator(".task-undo-toast", has_text="2 tasks created")).to_be_visible()
    assert {(t["title"], *t["tags"]) for t in alice.request.get("/api/tasks").json()} == {("First.", "typedtag"), ("Second.", "typedtag")}


def test_make_tasks_of_several_lines_saved_again_after_a_lost_answer_makes_none_twice(editors):
    """The first line's task is made but its answer lost: the dialog comes
    back, and Save again takes that task as made and goes on."""
    alice, _ = editors
    sent = []

    def lose_the_first(route):
        if route.request.method != "POST":
            return route.fallback()
        sent.append(route.request.post_data_json["title"])
        if len(sent) > 1:
            return route.continue_()
        route.fetch()
        return route.abort()

    alice.route(re.compile(r"/api/tasks$"), lose_the_first)
    page_editor(alice).select_all()
    alice.locator('.fmt-btn[data-fmt="maketask"]').click()
    modal = alice.locator("#task-edit-modal")
    expect(modal).to_be_visible()
    modal.get_by_role("button", name="Save").click()
    expect(alice.get_by_text("no answer from Zonewiki")).to_be_visible()
    expect(modal).to_be_visible()
    modal.get_by_role("button", name="Save").click()
    expect(alice.locator(".task-undo-toast", has_text="2 tasks created")).to_be_visible()
    assert sent == ["First.", "First.", "Second."]
    tasks = alice.request.get("/api/tasks").json()
    assert sorted(t["title"] for t in tasks) == ["First.", "Second."]
    for t in tasks:
        page_editor(alice).expect_text(re.compile(re.escape(f"[[task:{t['id'][:8]}]]")))


def test_an_undo_of_make_task_refused_keeps_the_reference(editors, wiki):
    """Make task's Undo pressed once bob is signed in: refused with why,
    the task still there and so is its reference."""
    alice, _ = editors
    page_editor(alice).caret_after("First.")
    alice.locator('.fmt-btn[data-fmt="maketask"]').click()
    alice.locator("#task-edit-title").press("Enter")
    toast = alice.locator(".task-undo-toast")
    expect(toast).to_contain_text("created")
    alice.request.post("/login", form={"username": "bob", "password": "pw"})
    with alice.expect_response("**/api/tasks/batch-delete") as deleted:
        toast.get_by_role("button", name="Undo").click()
    assert deleted.value.status == 403
    expect(alice.locator(".task-undo-toast")).to_contain_text("Not saved: you’re no longer signed in as alice")
    page_editor(alice).expect_text(re.compile(r"\[\[task:[0-9a-f]{8}\]\]"))
    alice.request.post("/login", form={"username": "alice", "password": "pw"})
    assert [t["title"] for t in alice.request.get("/api/tasks").json()] == ["First."]


@pytest.mark.both_surfaces
def test_a_file_put_into_an_editor_left_open_is_refused_with_why(editors, wiki):
    """A file dropped on alice's editor, or attached in its Make task's
    dialog, once bob is signed in: not kept, said why, no link put in; a
    file larger than what the server reads after its answer too."""
    alice, _ = editors
    said = []
    alice.on("dialog", lambda d: (said.append(d.message), d.accept()))
    page_editor(alice).caret_after("First.")
    alice.request.post("/login", form={"username": "bob", "password": "pw"})
    for size in (5, 6_000_000):
        files = alice.evaluate_handle("""size => {
            const dt = new DataTransfer();
            dt.items.add(new File(['x'.repeat(size)], 'hers.txt', { type: 'text/plain' }));
            return dt;
        }""", size)
        page_editor(alice).locator.dispatch_event("drop", {"dataTransfer": files})
        wait_until(alice, lambda: len(said) == 1, settled=False)
        assert "no longer signed in as alice" in said.pop()
    expect(page_editor(alice).locator).not_to_contain_text("hers.txt")
    page_editor(alice).caret_after("First.")
    alice.locator('.fmt-btn[data-fmt="maketask"]:visible, [aria-label^="Make a task"]:visible').first.click()
    modal = alice.locator("#task-edit-modal")
    expect(modal).to_be_visible()
    modal.locator("input[type=file]").first.set_input_files({"name": "hers.txt", "mimeType": "text/plain", "buffer": b"hers"})
    wait_until(alice, lambda: len(said) == 1, settled=False)
    assert "no longer signed in as alice" in said[0]
    expect(task_notes(modal).locator).not_to_have_value(re.compile("hers"))
    assert not list(wiki.root.rglob("hers.txt"))


def test_a_new_pages_done_under_another_users_session_stays_in_the_editor(editors, wiki):
    """A new page's Done pressed before any save gave it a hash, with bob
    signed in in alice's browser since: saved first through the auto-save,
    refused there, so the editor stays with the Not saved notice and her
    text kept as her copy, never the refusal's page. Signed in again, the
    text is hers."""
    alice, _ = editors
    alice.goto("/edit/main/fresh-idea")
    alice.request.post("/login", form={"username": "bob", "password": "pw"})
    page_editor(alice).caret_after("Fresh")
    alice.keyboard.type(" words")
    alice.get_by_role("button", name="Done").click()      # before her auto-save
    expect(alice.locator("#save-failed")).to_contain_text("no longer signed in as alice")
    assert "/edit/main/fresh-idea" in alice.url
    assert alice.evaluate("Object.keys(localStorage).filter(k => k.startsWith('zone-copy|alice|main%2Ffresh-idea|')).length") == 1
    assert not (wiki.root / "main/fresh-idea.md").exists()
    alice.request.post("/login", form={"username": "alice", "password": "pw"})
    alice.reload()
    wait_until(alice, lambda: (wiki.root / "main/fresh-idea.md").exists() and " words" in wiki.read("main/fresh-idea"))

def wait_for(pg, path):
    for _ in range(50):
        if path.exists():
            return True
        pg.wait_for_timeout(100)
    return False


@pytest.mark.both_surfaces
@pytest.mark.parametrize("state", ["the banner up", "markers left"])
def test_leaving_in_a_conflict_keeps_the_text(clash, wiki, state):
    """Leaving the page with the banner up, or in a merge by hand not done:
    nothing is written, but the text comes back on the next visit."""
    alice, _, banner = clash
    if state == "markers left":
        banner.get_by_role("button", name="Merge by hand").click()
    alice.goto("/page/main/index")
    assert wait_for(alice, wiki.root / ".zone/drafts/alice/main/plans.json")
    assert "By Alice" not in wiki.read("main/plans")
    alice.goto("/edit/main/plans")
    expect(alice.locator(".conflict-banner")).to_contain_text("You left changes here")


@pytest.mark.both_surfaces
def test_done_under_the_banner_of_changes_left_keeps_them(clash, wiki):
    """Done or Ctrl+S while "You left changes here" asks what to do with
    them: nothing is sent, the banner is scrolled into view, and what was
    left is there as it was, also after leaving without a choice."""
    alice, _, _ = clash
    kept = wiki.root / ".zone/drafts/alice/main/plans.json"
    alice.goto("/page/main/index")
    assert wait_for(alice, kept)
    left = kept.read_text()
    alice.set_viewport_size({"width": 1200, "height": 260})
    alice.goto("/edit/main/plans")
    banner = alice.locator(".conflict-banner")
    expect(banner).to_contain_text("You left changes here")
    expect(alice.locator("#editor-form[data-surface]")).to_have_count(1)
    writes = []
    alice.on("request", lambda r: writes.append(r.url) if "/api/save/" in r.url else None)
    for press in (lambda: alice.get_by_role("button", name="Done").click(), lambda: alice.keyboard.press("Control+s")):
        alice.evaluate("window.scrollTo(0, document.documentElement.scrollHeight)")
        expect(banner).not_to_be_in_viewport()
        press()
        expect(banner).to_be_in_viewport()
    assert "/edit/main/plans" in alice.url and writes == []
    alice.goto("/page/main/index")
    alice.goto("/edit/main/plans")
    expect(banner).to_contain_text("You left changes here")
    assert kept.read_text() == left


@pytest.mark.both_surfaces
def test_a_left_draft_merged_by_hand_goes_at_its_save(clash, wiki):
    """The draft offered, merged by hand into other words: the auto-save
    names it (left_base), so it goes though the page doesn't hold its text."""
    alice, _, _ = clash
    kept = wiki.root / ".zone/drafts/alice/main/plans.json"
    alice.goto("/page/main/index")
    assert wait_for(alice, kept)
    alice.goto("/edit/main/plans")
    banner = alice.locator(".conflict-banner")
    banner.get_by_role("button", name="Merge by hand").click()
    expect(banner).to_have_count(0)
    with save_at_once(alice):
        page_editor(alice).set_text(PAGE.replace("First.", "First. By Bob and Alice."))   # an input event
    saved(alice)
    assert wiki.read("main/plans") == PAGE.replace("First.", "First. By Bob and Alice.")
    assert not kept.exists()


@pytest.mark.parametrize("editor_surface", ["visual"], indirect=True)
def test_merge_by_hand_before_the_visual_editor_loads_says_why(clash, wiki):
    """Merge by hand pressed while the visual editor is still loading: the
    page stays in markdown, and the note says why, as after a swap."""
    alice, _, _ = clash
    alice.goto("/page/main/index")
    assert wait_for(alice, wiki.root / ".zone/drafts/alice/main/plans.json")
    held = []
    alice.route("**/js/visual/surface.js*", lambda route: held.append(route))
    alice.goto("/edit/main/plans")
    banner = alice.locator(".conflict-banner")
    banner.get_by_role("button", name="Merge by hand").click()
    expect(banner).to_have_count(0)
    form = alice.locator("#editor-form")
    expect(form).to_have_attribute("data-surface", "markdown")
    expect(alice.locator("#editor-note")).to_have_text("Merging by hand is done in the markdown editor.")
    assert held, "the visual editor's module was never asked for"
    for route in held:
        route.continue_()
    alice.unroute("**/js/visual/surface.js*")
    expect(form.locator(".zv-wrap")).to_have_count(1)   # loaded now, and it stays out
    expect(form).to_have_attribute("data-surface", "markdown")
    assert page_editor(alice).text().count("<<<<<<<") == 1


@pytest.mark.both_surfaces
def test_a_merge_under_a_dialog_still_reaches_the_textarea(editors, wiki):
    """The merged answer comes while the search dialog is open (the textarea
    can't take focus): the textarea still gets the merged text, and the
    dialog's field none of it."""
    alice, bob = editors
    type_saved(bob, " By Bob.", "Second.")
    type_after(alice, " By Alice.", "First.")
    alice.keyboard.press("Control+p")
    search = alice.get_by_placeholder("Search pages…")
    expect(search).to_be_visible()
    saved(alice)
    assert search.input_value() == ""
    want = PAGE.replace("First.", "First. By Alice.").replace("Second.", "Second. By Bob.")
    page_editor(alice).expect_text(want)
    assert wiki.read("main/plans") == want


# ── Where a change landed: bands over the lines ───────────────────────────────

# Each band over alice's field: which lines it covers, by its top and height
# against the field's own (short lines: none wraps), and whether it is a
# thin one where lines were taken out.
CHANGED_BANDS_JS = """t => {
    const cs = getComputedStyle(t);
    const lh = parseFloat(cs.lineHeight), top0 = t.getBoundingClientRect().top + t.clientTop + parseFloat(cs.paddingTop);
    return [...document.querySelectorAll('.changed-band')].map(b => {
        const r = b.getBoundingClientRect();
        return { line: Math.round((r.top - top0) / lh), lines: Math.round(r.height / lh),
                 hidden: b.getAttribute('aria-hidden'), events: getComputedStyle(b).pointerEvents };
    }).sort((x, y) => x.line - y.line);
}"""


def changed_bands(pg, ms=None):
    """The bands over pg's field ({line, lines, hidden, events}, by line);
    with ms, bands laid from now on stay ms (the field's data-changed-ms)."""
    if ms is not None:
        page_editor(pg).locator.evaluate("(t, ms) => { t.dataset.changedMs = ms; }", str(ms))
    return page_editor(pg).locator.evaluate(CHANGED_BANDS_JS)


def changed_band(line, lines=1):
    return {"line": line, "lines": lines, "hidden": "true", "events": "none"}


def test_a_live_take_bands_each_changed_run_until_its_time_is_up(editors, wiki):
    """bob changes two far-apart lines: alice's field shows a band over each
    (lines 4 and 8 of PAGE), gone after their time."""
    alice, bob = editors
    with save_at_once(bob):
        type_after(bob, " By Bob.", "First.")
        type_after(bob, " By Bob.", "Second.")
    saved(bob)
    changed_bands(alice, ms=2500)
    took_live(alice, PAGE.replace("First.", "First. By Bob.").replace("Second.", "Second. By Bob."))
    assert changed_bands(alice) == [changed_band(4), changed_band(8)]
    expect(alice.locator(".changed-band")).to_have_count(0, timeout=4000)


def test_a_merged_save_bands_only_the_other_users_lines(editors, wiki):
    """alice's own line isn't banded, bob's is; her next key takes it away."""
    alice, bob = editors
    type_saved(bob, " By Bob.", "Second.")
    type_saved(alice, " By Alice.", "First.")
    expect(alice.locator("#merge-note")).to_have_text("Merged bob’s changes")
    assert changed_bands(alice) == [changed_band(8)]
    alice.keyboard.type("!")
    expect(alice.locator(".changed-band")).to_have_count(0)


def bob_changed_second(alice, bob, ms=60000):
    """bob's line comes into alice's idle editor: one band, at line 8,
    staying ms (long: what takes it away is then what the test does)."""
    changed_bands(alice, ms=ms)
    type_saved(bob, " By Bob.", "Second.")
    took_live(alice, PAGE.replace("Second.", "Second. By Bob."))
    assert changed_bands(alice) == [changed_band(8)]


def test_the_bands_go_on_a_switch_to_the_visual_editor(editors, wiki):
    alice, bob = editors
    bob_changed_second(alice, bob)
    switch_editor(alice, "visual")
    expect(alice.locator(".changed-band")).to_have_count(0)


def test_the_bands_go_when_the_field_gets_narrower(editors, wiki):
    """Its lines may wrap otherwise: no resize of the window needed."""
    alice, bob = editors
    bob_changed_second(alice, bob)
    page_editor(alice).locator.evaluate("t => { t.style.width = '60%'; }")
    expect(alice.locator(".changed-band")).to_have_count(0)


def test_the_bands_go_without_fading_under_reduced_motion(editors, wiki):
    alice, bob = editors
    alice.emulate_media(reduced_motion="reduce")
    alice.evaluate("""() => new MutationObserver(ms => {
        if (ms.some(m => m.target.classList.contains('changed-fading'))) window.bandFaded = true;
    }).observe(document.getElementById('editor-form'), { subtree: true, attributeFilter: ['class'] })""")
    bob_changed_second(alice, bob, ms=800)
    expect(alice.locator(".changed-band")).to_have_count(0)
    assert alice.evaluate("window.bandFaded") is None


def test_bands_that_cant_be_laid_leave_the_take_alone(editors, wiki):
    """The bands are decoration: one that fails (here: put beside the field)
    takes nothing from the take, nor counts as the visual editor failing,
    which would keep the editor in markdown."""
    alice, bob = editors
    errors = []
    alice.on("console", lambda m: m.type == "error" and errors.append(m.text))
    page_editor(alice).locator.evaluate("t => { t.after = () => { throw new Error('a test: no bands'); }; }")
    type_saved(bob, " By Bob.", "Second.")
    took_live(alice, PAGE.replace("Second.", "Second. By Bob."))
    expect(alice.locator(".changed-band")).to_have_count(0)
    assert not [e for e in errors if "visual editor" in e]
    switch_editor(alice, "visual")
    expect(alice.locator("#editor-form[data-surface=visual]")).to_have_count(1)


def test_lines_taken_out_at_the_end_band_below_the_last_line(page, wiki):
    """A text with no line break at its end loses its last line: the thin
    band lies below the line now last (line 2), not over it."""
    wiki.write("main/plans", PAGE)
    page.goto("/page/main/plans")
    line = page.evaluate("""async () => {
        const { markdownSurface } = await import('/public/js/surface-markdown.js');
        const t = document.createElement('textarea');
        t.rows = 6;
        t.style.lineHeight = '20px';
        document.body.prepend(t);
        const s = markdownSurface(t);
        s.setText('a\\nb\\nc');
        s.applyText('a\\nb', { marked: true });
        const cs = getComputedStyle(t), band = document.querySelector('.changed-out');
        const top0 = t.getBoundingClientRect().top + t.clientTop + parseFloat(cs.paddingTop);
        return (band.getBoundingClientRect().top + band.offsetHeight / 2 - top0) / parseFloat(cs.lineHeight);
    }""")
    assert abs(line - 2) < 0.2


# Each run: (from, to) in the new text, then (oldFrom, oldTo), the old lines it replaced.
@pytest.mark.parametrize("old,new,runs", [
    ("a\nb", "a\nb", []),
    ("a\nb\nc", "a\nB\nc", [(1, 2, 1, 2)]),
    ("a\nb\nc\nd\ne", "A\nb\nc\nd\nE", [(0, 1, 0, 1), (4, 5, 4, 5)]),       # far apart: two runs
    ("a\nb\nc\nd", "a\nx\nb\nc\ny\nd", [(1, 2, 1, 1), (4, 5, 3, 3)]),      # added between kept lines
    ("a\nb\nc", "a\nc", [(1, 1, 1, 2)]),                                # taken out: where they were
    ("a\nb", "a", [(1, 1, 1, 2)]),                                        # taken out at the end
    ("a\nb\nc\nd", "a\nX\nd", [(1, 2, 1, 3)]),                           # two lines for one
    ("a\nb\nc\nd\ne", "a\nc\nd\nE\nF\ne", [(1, 1, 1, 2), (3, 5, 4, 4)]),  # out above, in below
    ("", "x\n", [(0, 1, 0, 0)]),
    ("s\n" + "\n".join(f"o{i}" for i in range(300)) + "\ne",       # past the edits looked at: one run
     "s\n" + "\n".join(f"n{i}" for i in range(300)) + "\ne", [(1, 301, 1, 301)]),
])
def test_changed_line_runs(page, wiki, old, new, runs):
    wiki.write("main/plans", PAGE)
    page.goto("/page/main/plans")
    got = page.evaluate("""async ([old, text]) => {
        const { changedLineRuns } = await import('/public/js/linediff.js');
        return changedLineRuns(old, text).map(r => [r.from, r.to, r.oldFrom, r.oldTo]);
    }""", [old, new])
    assert got == [list(r) for r in runs]


def section_clash(page, wiki, theirs):
    """An editor on ## Two, then the page changed to theirs, the same lines too."""
    wiki.write("main/plans", PAGE)
    no_live_changes(page)
    page.goto("/edit/main/plans?section=2")
    wiki.write("main/plans", theirs)
    with save_at_once(page):
        type_after(page, " Mine.", "Second.")
    banner = page.locator(".conflict-banner")
    expect(banner).to_be_visible()
    return banner


@pytest.mark.both_surfaces
def test_keep_mine_finds_its_section_after_one_was_added_above(page, wiki):
    theirs = PAGE.replace("## One", "## New\n\nNew.\n\n## One").replace("Second.", "Second, theirs.")
    banner = section_clash(page, wiki, theirs)
    banner.get_by_role("button", name="Keep mine").click()
    expect(banner).to_have_count(0)
    assert wiki.read("main/plans") == theirs.replace("Second, theirs.", "Second. Mine.")


@pytest.mark.both_surfaces
def test_keep_mine_writes_nothing_when_its_section_is_gone(page, wiki):
    theirs = PAGE.replace("## Two\n\nSecond.", "## Renamed\n\nSecond, theirs.")
    banner = section_clash(page, wiki, theirs)
    banner.get_by_role("button", name="Keep mine").click()
    expect(banner).to_contain_text("nothing was overwritten")
    assert wiki.read("main/plans") == theirs


# ── The visual editor: a merged text it can't show ────────────────────────────

# The live surface's applyText fails, as on a text it can't show (CantRead).
# (When it can't write its own text either, nothing is put in:
# test_visual_editor.py, test_a_merge_the_editor_cant_show_is_not_taken_as_held.)
VISUAL_CANT_APPLY = """async () => {
    const s = (await import('/public/js/editor.js')).editorSurface;
    s.applyText = () => { throw new Error('a test: the merged text'); };
}"""


@pytest.mark.parametrize("editor_surface", ["visual"], indirect=True)
def test_a_merge_the_visual_editor_cant_show_goes_into_markdown(editor_surface, editors, wiki):
    alice, bob = editors
    type_saved(bob, " By Bob.", "Second.")
    page_editor(alice)
    alice.evaluate(VISUAL_CANT_APPLY)
    type_saved(alice, " By Alice.", "First.")
    want = PAGE.replace("First.", "First. By Alice.").replace("Second.", "Second. By Bob.")
    expect(alice.locator("#editor-form[data-surface=markdown]")).to_have_count(1)
    expect(alice.locator("#editor-note")).to_have_text(
        "This page has text the visual editor can’t show safely, so it is in markdown.")
    page_editor(alice).expect_text(want)
    assert wiki.read("main/plans") == want


LONG = ("# Plans\n\n" + "".join(f"Intro paragraph {i}.\n\n" for i in range(3)) + "## List\n\n"
        + "".join(f"- Item {i:02d}\n" for i in range(40)) + "\n## End\n\nLast.\n")


@pytest.fixture()
def long_plans(page, new_page, wiki, monkeypatch):
    """open(text) writes text (LONG by default) as plans and gives alice's
    page with its editor on it (her live question off until the test asks)
    and bob's, both signed in."""
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1"), "bob": ("pw", "t2")})

    def open_(text=LONG):
        wiki.write("main/plans", text)
        wiki.git("add", "-A")
        wiki.git("commit", "-qm", "Plans")
        alice, bob = page, new_page()
        alice.request.post("/login", form={"username": "alice", "password": "pw"})
        bob.request.post("/login", form={"username": "bob", "password": "pw"})
        alice.goto("/edit/main/plans")
        no_live_changes(alice)
        return alice, bob
    return open_


def long_plans_take(alice, bob, text):
    """bob saves text onto plans, alice's editor takes it."""
    save_elsewhere(bob.request, "main/plans", text)
    alice.unroute("**/api/page-hash/**")
    ask_now(alice)
    page_editor(alice).expect_text(text)


@pytest.mark.parametrize("editor_surface", ["visual"], indirect=True)
@pytest.mark.parametrize("where", ["top", "scrolled", "away"])
def test_their_item_above_leaves_the_read_line_where_it_was(editor_surface, long_plans, where):
    """bob adds an item above the line alice reads, in her list: the line
    stays where it was on screen (within 2 px), the window scrolled by what
    came in. She reads the caret's line where the window shows it (top: the
    window at its top; scrolled: further down), else the top line it shows
    (away: the caret above the window). Her caret stays on its character,
    the editor keeps the focus."""
    alice, bob = long_plans()
    editor = page_editor(alice)
    caret, read, before = {"top": ("Item 06", "Item 06", "Item 01"), "scrolled": ("Item 30", "Item 30", "Item 02"),
                           "away": ("Item 03", "Item 25", "Item 10")}[where]
    editor.caret_after(caret)
    if where != "top":
        alice.evaluate("y => window.scrollBy(0, y)", editor.text_top(read) - 400)
    assert alice.evaluate("scrollY > 0") == (where != "top")
    spot, top = editor.caret_spot(5), editor.text_top(read)
    assert 0 < top < alice.viewport_size["height"]
    long_plans_take(alice, bob, LONG.replace(f"- {before}\n", f"- By bob\n- {before}\n"))
    assert abs(editor.text_top(read) - top) <= 2, "the line she reads stays where it was"
    now = editor.caret_spot(5)
    assert (now.before, now.after) == (spot.before, spot.after), "the caret stays on its character"
    expect(editor.locator).to_be_focused()


SHORT = "# Plans\n\nIntro.\n\n" + "".join(f"- Item {i:02d}\n" for i in range(6))


@pytest.mark.both_surfaces
def test_their_item_above_leaves_the_read_line_where_it_was_on_a_short_page(editor_surface, long_plans):
    """The page fits the window with room to spare, the window at its top,
    alice's caret on its last item, and bob adds an item above: the line
    she reads stays where it was on screen (within 2 px). The editor
    leaves room under the text, about the window's height, so the window
    can scroll by what came in."""
    alice, bob = long_plans(SHORT)
    editor = page_editor(alice)
    editor.caret_after("Item 05")
    top = editor.text_top("Item 05")
    assert alice.evaluate("scrollY") == 0
    assert 0 < top < alice.viewport_size["height"] * 3 / 4, "the text fits the window"
    long_plans_take(alice, bob, SHORT.replace("- Item 01\n", "- By bob\n- Item 01\n"))
    assert abs(editor.text_top("Item 05") - top) <= 2, "the line she reads stays where it was"
    expect(editor.locator).to_be_focused()


def test_the_preview_beside_the_text_stays_in_the_window_scrolled_into_the_room(long_plans):
    """The markdown editor with its preview beside it (a wide window), a
    long page, the window scrolled to its end, into the room under the
    page: the preview still sticks to the window's top, its foot at the
    window's foot."""
    alice, _ = long_plans()
    pane = alice.locator(".preview-pane.visible")
    expect(pane).to_contain_text("Item 39")
    alice.evaluate("window.scrollTo(0, document.documentElement.scrollHeight)")
    box = box_of(pane)
    assert box["y"] > 0, "its top in the window"
    assert abs(box["y"] + box["height"] - alice.viewport_size["height"]) <= 2, "its foot at the window's foot"


@pytest.mark.parametrize("editor_surface", ["visual"], indirect=True)
@pytest.mark.parametrize("change, held", [("put_before", "Item 20"), ("rewritten", "Rewritten by bob")])
def test_their_change_at_the_top_line_leaves_the_window_where_it_was(editor_surface, long_plans, change, held):
    """The caret above the window, alice reads its top line (Item 20, its
    top just under the top bar), and bob's change starts right there: an
    item put in before it (her line held, the window scrolled by the new
    item), or that item rewritten as two (the change's first line where
    hers was: the window doesn't scroll by what came in)."""
    alice, bob = long_plans()
    editor = page_editor(alice)
    editor.caret_after("Item 03")
    bar = alice.evaluate("parseFloat(getComputedStyle(document.documentElement).scrollPaddingTop) || 0")
    alice.evaluate("y => window.scrollBy(0, y)", editor.text_top("Item 20") - bar + 5)
    top = editor.text_top("Item 20")
    assert bar - 8 < top < bar
    lines = {"put_before": "- By bob\n- Item 20\n", "rewritten": "- Rewritten by bob\n- Over two lines by bob\n"}
    long_plans_take(alice, bob, LONG.replace("- Item 20\n", lines[change]))
    assert abs(editor.text_top(held) - top) <= 2, "the window doesn't move by what came in"
    expect(editor.locator).to_be_focused()


WRAPPED = "- Item 20 " + "and more words " * 25 + "middle " + "and more words " * 25 + "\n"


@pytest.mark.parametrize("editor_surface", ["visual"], indirect=True)
def test_their_rewrite_of_the_top_line_doesnt_scroll_the_window(editor_surface, long_plans):
    """The caret above the window, alice reads its top line, inside a long
    item that wraps over several lines, and bob rewrites that item (longer):
    the read line is gone, nothing above it changed, so the window stays
    (the item's first line where it was), rather than scrolling by what
    came in."""
    alice, bob = long_plans(LONG.replace("- Item 20\n", WRAPPED))
    editor = page_editor(alice)
    editor.caret_after("Item 03")
    bar = alice.evaluate("parseFloat(getComputedStyle(document.documentElement).scrollPaddingTop) || 0")
    alice.evaluate("y => window.scrollBy(0, y)", editor.text_top("middle") - bar + 5)
    first = editor.text_top("Item 20 and")
    assert first < bar - 40, "the item starts above the window"
    long_plans_take(alice, bob, LONG.replace("- Item 20\n", "- Rewritten by bob " + "other words " * 80 + "\n"))
    assert abs(editor.text_top("Rewritten by bob") - first) <= 2, "the window doesn't move by what came in"



def copy_keys(pg):
    """The keys of the copies of unsaved text kept in pg's browser (js/editcopy.js)."""
    return pg.evaluate("Object.keys(localStorage).filter(k => k.startsWith('zone-copy|')).sort()")


def test_signing_out_removes_the_copies(editors):
    """alice's saves fail and she leaves: a copy of her text stays in the
    browser. A copy of bob's there (a stale tab of his) goes at her next
    page; Sign out removes hers, so the next one to sign in here finds
    none."""
    alice, _ = editors
    alice.route("**/api/save/**", lambda route: route.abort())
    type_after(alice, " By Alice.", "First.")
    wait_until(alice, lambda: copy_keys(alice), settled=False)
    alice.goto("/page/main/index")
    keys = copy_keys(alice)
    assert len(keys) == 1 and keys[0].startswith("zone-copy|alice|main%2Fplans|")
    alice.evaluate("localStorage.setItem('zone-copy|bob|main%2Fplans|x', JSON.stringify("
                   "{v: 1, at: Date.now(), text: 'his', fields: []}))")
    alice.reload()
    assert copy_keys(alice) == keys
    alice.locator(".top-user").click()
    alice.locator(".module-menu[aria-label=Account]").get_by_role("menuitem", name="Sign out").click()
    alice.wait_for_url(re.compile(r"/login"))
    assert copy_keys(alice) == []


def test_signing_out_from_the_editor_leaves_no_copy(editors):
    """alice types in the editor and signs out at once, her saves failing,
    answering that she leaves: the page's save on leaving (pagehide) comes
    after Sign out removed the copies and writes none again."""
    alice, _ = editors
    alice.route("**/api/save/**", lambda route: route.abort())
    type_after(alice, " By Alice.", "First.")
    alice.once("dialog", lambda d: d.accept())
    signout_press(alice)
    alice.wait_for_url(re.compile(r"/login"))
    assert copy_keys(alice) == []


def signout_press(pg):
    pg.locator(".top-user").click()
    pg.locator(".module-menu[aria-label=Account]").get_by_role("menuitem", name="Sign out").click()


@pytest.mark.parametrize("where", ["the editor", "the Tasks page"])
def test_staying_at_sign_outs_question_changes_nothing(editors, where):
    """A copy waits and something typed isn't saved: Sign out asks, and Stay
    keeps the copy, sets no mark and leaves the button working. Asked again
    and answered Sign out, she is signed out and no copy is left."""
    alice, _ = editors
    alice.route("**/api/save/**", lambda route: route.abort())
    type_after(alice, " By Alice.", "First.")
    wait_until(alice, lambda: copy_keys(alice), settled=False)
    if where == "the Tasks page":
        assert alice.request.post("/api/tasks", data={"title": "Paint"}).ok
        alice.goto("/tasks")
        alice.locator(".task-item .task-title").click()
        alice.get_by_role("complementary", name="Task details").locator("#task-edit-title").fill("Paint it")
    keys = copy_keys(alice)
    assert len(keys) == 1
    asked = []
    stay = lambda d: (asked.append(d.type), d.dismiss())
    alice.on("dialog", stay)
    for press in (1, 2):
        signout_press(alice)
        wait_until(alice, lambda: len(asked) == press, settled=False)
        assert copy_keys(alice) == keys
        assert alice.evaluate("localStorage.getItem('zone-copy-signedout|alice')") is None
        button = alice.locator(".menu-signout button")
        expect(button).to_have_text("Sign out")
        expect(button).not_to_have_attribute("aria-busy", "true")
        alice.keyboard.press("Escape")
    alice.remove_listener("dialog", stay)
    alice.on("dialog", lambda d: (asked.append(d.type), d.accept()))
    signout_press(alice)
    alice.wait_for_url(re.compile(r"/login"))
    assert len(asked) == 3, "asked once, not by the browser too"
    assert copy_keys(alice) == []
    assert alice.evaluate("localStorage.getItem('zone-copy-signedout|alice')") == "1"


@pytest.mark.parametrize("ends", ["stopped", "answered 204"])
def test_a_sign_out_whose_post_led_nowhere_is_posted_again_at_the_next_press(editors, ends):
    """alice, a copy of her text in the browser, signs out, and the post is
    ended by the browser's stop or answered with no page: she is still on
    hers. A further press asks again about the text still not saved and
    posts again, and no copy was written meanwhile."""
    alice, _ = editors
    alice.route("**/api/save/**", lambda route: route.abort())
    type_after(alice, " By Alice.", "First.")
    wait_until(alice, lambda: copy_keys(alice), settled=False)
    asked, posts = [], []
    alice.on("dialog", lambda d: (asked.append(d.type), d.accept()))

    def answer(route):
        posts.append(route)
        if len(posts) > 1:
            route.continue_()
        elif ends == "stopped":
            route.abort("aborted")       # as the browser's stop ends it
        else:
            route.fulfill(status=204)
    alice.route("**/logout", answer)
    button = alice.locator(".menu-signout button")
    signout_press(alice)
    wait_until(alice, lambda: len(posts) == 1, settled=False)
    expect(button).to_have_text("Signing out…")
    assert copy_keys(alice) == []
    if not button.is_visible():
        alice.locator(".top-user").click()
    button.click()
    alice.wait_for_url(re.compile(r"/login"))
    assert (len(posts), asked) == (2, ["confirm"] * 2)
    assert copy_keys(alice) == []
    assert alice.evaluate("localStorage.getItem('zone-copy-signedout|alice')") == "1"


@pytest.mark.parametrize("answered", ["after Stay", "while asked"])
def test_staying_at_a_later_press_keeps_the_page_from_the_post_under_way(editors, answered):
    """alice's sign-out is posted and not answered yet when she types on and
    presses again. The question says that it may have gone through; Stay
    keeps the page and its text, though the post is answered after, or
    while the question stands. The browser asks again before the page is
    left, and the button works."""
    alice, _ = editors
    alice.route("**/api/save/**", lambda route: route.abort())
    type_after(alice, " By Alice.", "First.")
    wait_until(alice, lambda: copy_keys(alice), settled=False)
    asked, posts, stayed = [], [], []

    def answer_first():
        with contextlib.suppress(PlaywrightError):     # stopped: no one waits for it
            posts[0].continue_()

    def on_dialog(d):
        asked.append((d.type, d.message))
        if len(asked) == 2:
            if answered == "while asked":
                answer_first()
                time.sleep(1)
            d.dismiss()
            stayed.append(True)
        else:
            d.accept()
    alice.on("dialog", on_dialog)
    alice.route("**/logout", lambda route: posts.append(route) if not posts else route.continue_())
    # From the page: Playwright's own click and evaluate wait for the post.
    alice.evaluate("""() => { const form = document.querySelector('.menu-signout button').form;
      const until = (test, then) => { const id = setInterval(() => { if (test()) { clearInterval(id); then(); } }, 50); };
      setTimeout(() => {
        form.requestSubmit();
        until(() => localStorage.getItem('zone-copy-signedout|alice'), () => setTimeout(() => form.requestSubmit(), 1500));
      }, 200); }""")
    wait_until(alice, lambda: stayed, settled=False)
    assert [kind for kind, _ in asked] == ["confirm"] * 2
    assert "may have gone through" not in asked[0][1] and "may have gone through" in asked[1][1]
    assert len(posts) == 1
    if answered == "after Stay":
        answer_first()
    alice.wait_for_timeout(1000)
    assert "/edit/" in alice.url
    assert "By Alice." in page_editor(alice).text()
    expect(alice.locator(".menu-signout button")).to_have_text("Sign out")
    assert alice.evaluate("!window.dispatchEvent(new Event('beforeunload', { cancelable: true }))")
    signout_press(alice)
    alice.wait_for_url(re.compile(r"/login"))
    assert len(asked) == 3


def test_signing_in_again_keeps_copies_again(editors):
    """alice signs out (the mark stops her tabs' copies) and signs in
    again: her next page removes the mark, so her editor, its saves
    failing, keeps a copy again."""
    alice, _ = editors
    alice.locator(".top-user").click()
    alice.locator(".module-menu[aria-label=Account]").get_by_role("menuitem", name="Sign out").click()
    alice.wait_for_url(re.compile(r"/login"))
    assert alice.evaluate("localStorage.getItem('zone-copy-signedout|alice')") == "1"
    alice.request.post("/login", form={"username": "alice", "password": "pw"})
    alice.goto("/edit/main/plans")
    assert alice.evaluate("localStorage.getItem('zone-copy-signedout|alice')") is None
    alice.route("**/api/save/**", lambda route: route.abort())
    type_after(alice, " By Alice.", "First.")
    wait_until(alice, lambda: copy_keys(alice), settled=False)
    assert copy_keys(alice)[0].startswith("zone-copy|alice|main%2Fplans|")


def copy_left(pg, wiki, text, anchor, url=None):
    """pg, in the editor (or opening url's), types text after anchor and
    leaves at once (before any auto-save) with no session cookie: the save
    on leaving is refused, its copy stays in the browser. The cookie comes
    back after. (Not a route, nor offline: the request a page sends as it
    goes, keepalive, passes both.)"""
    if url:
        pg.goto(url)
    type_after(pg, text, anchor)
    before = wiki.read("main/plans")
    cookies = pg.context.cookies()
    pg.context.clear_cookies()
    try:
        pg.goto("/login")
    finally:
        pg.context.add_cookies(cookies)
    pg.goto("/page/main/index")
    assert copy_keys(pg), "the save on leaving kept a copy"
    assert wiki.read("main/plans") == before, "the save on leaving failed"


def copy_saves(pg):
    """The saves pg's page posts from now on, each as its form fields' text."""
    out = []
    pg.on("request", lambda r: out.append(r.post_data or "")
          if r.method == "POST" and "/api/save/" in r.url else None)
    return out


@pytest.mark.both_surfaces
def test_a_text_whose_save_failed_on_leaving_comes_back(editors, wiki, editor_surface):
    """alice's save on leaving fails; at her next opening of the editor
    her copy is posted again: the page holds her text, and so does her
    editor (reloaded with it); the copy is gone."""
    alice, _ = editors
    copy_left(alice, wiki, " By Alice.", "First.")
    alice.goto("/edit/main/plans")
    want = PAGE.replace("First.", "First. By Alice.")
    wait_until(alice, lambda: wiki.read("main/plans") == want)
    page_editor(alice).expect_text(want)
    expect(alice.locator(".conflict-banner")).to_have_count(0)
    assert copy_keys(alice) == []


def test_a_copy_of_a_page_changed_since_is_offered_with_the_banner(editors, wiki):
    """bob changes the same line after alice's save on leaving failed: her
    copy, posted again, is kept as her left draft, and her editor shows it
    with the banner at once; the page keeps bob's line."""
    alice, bob = editors
    copy_left(alice, wiki, " By Alice.", "First.")
    type_saved(bob, " By Bob.", "First.")
    alice.goto("/edit/main/plans")
    expect(alice.locator(".conflict-banner")).to_be_visible(timeout=8000)
    assert wiki.read("main/plans") == PAGE.replace("First.", "First. By Bob.")
    assert copy_keys(alice) == []


def test_a_copy_of_a_page_changed_since_in_other_lines_is_merged(editors, wiki):
    alice, bob = editors
    copy_left(alice, wiki, " By Alice.", "First.")
    type_saved(bob, " By Bob.", "Second.")
    alice.goto("/edit/main/plans")
    want = PAGE.replace("First.", "First. By Alice.").replace("Second.", "Second. By Bob.")
    wait_until(alice, lambda: wiki.read("main/plans") == want)
    page_editor(alice).expect_text(want)
    expect(alice.locator(".conflict-banner")).to_have_count(0)
    assert copy_keys(alice) == []


def test_a_sections_copy_goes_into_its_section(editors, wiki):
    alice, _ = editors
    copy_left(alice, wiki, " By Alice.", "Second.", url="/edit/main/plans?section=2")
    alice.goto("/edit/main/plans?section=2")
    wait_until(alice, lambda: wiki.read("main/plans") == PAGE.replace("Second.", "Second. By Alice."))
    page_editor(alice).expect_text("## Two\n\nSecond. By Alice.")
    assert copy_keys(alice) == []


def test_leaving_and_coming_back_reloads_nothing(editors, wiki):
    """alice leaves at once and her save on leaving arrives (its copy
    stays: the page gone never saw the answer). At her next opening the
    copy holds the text loaded: it goes unsent, nothing reloads, no
    banner."""
    alice, _ = editors
    type_after(alice, " By Alice.", "First.")
    alice.goto("/page/main/index")
    want = PAGE.replace("First.", "First. By Alice.")
    wait_until(alice, lambda: wiki.read("main/plans") == want)
    assert copy_keys(alice), "the save on leaving kept a copy"
    saves = copy_saves(alice)
    loads = []
    alice.on("framenavigated", lambda f: loads.append(f.url) if f == alice.main_frame else None)
    alice.goto("/edit/main/plans")
    page_editor(alice).expect_text(want)
    wait_until(alice, lambda: copy_keys(alice) == [])
    assert saves == [] and len(loads) == 1
    expect(alice.locator(".conflict-banner")).to_have_count(0)


def test_signing_out_posts_the_copies_first(editors, wiki):
    """alice's save on leaving failed; at Sign out her copy is posted
    first: the page holds her text, then the copies go and she is signed
    out."""
    alice, _ = editors
    copy_left(alice, wiki, " By Alice.", "First.")
    alice.locator(".top-user").click()
    alice.locator(".module-menu[aria-label=Account]").get_by_role("menuitem", name="Sign out").click()
    alice.wait_for_url(re.compile(r"/login"))
    assert wiki.read("main/plans") == PAGE.replace("First.", "First. By Alice.")
    assert copy_keys(alice) == []


def copy_bob_signs_in_here(alice, wiki):
    """bob signs in in alice's browser and opens plans: his editor and the
    page hold none of her text, and nothing he sends carries it. (These
    tests check the defences together: Sign out's removal, the removal of
    another user's copies at bob's first page, the user in the key; each
    alone is pinned by tests/test_editsync.py.)"""
    saves = copy_saves(alice)
    alice.request.post("/login", form={"username": "bob", "password": "pw"})
    alice.goto("/edit/main/plans")
    page_editor(alice).expect_text(PAGE)
    settle(alice)
    assert copy_keys(alice) == []
    assert not any("By+Alice" in s or "By Alice" in s for s in saves)
    assert "By Alice" not in wiki.read("main/plans")


def test_another_user_after_sign_out_finds_no_copy(editors, wiki):
    alice, _ = editors
    copy_left(alice, wiki, " By Alice.", "First.")
    alice.context.route("**/api/save/**", lambda route: route.abort())   # her copy unsent at Sign out
    alice.locator(".top-user").click()
    alice.locator(".module-menu[aria-label=Account]").get_by_role("menuitem", name="Sign out").click()
    alice.wait_for_url(re.compile(r"/login"))
    alice.context.unroute("**/api/save/**")
    copy_bob_signs_in_here(alice, wiki)


def test_another_user_after_an_ended_session_finds_no_copy(editors, wiki):
    """alice's session ends (no Sign out) with her copy waiting; bob signs
    in in the same browser: his first page removes her copy."""
    alice, _ = editors
    copy_left(alice, wiki, " By Alice.", "First.")
    alice.context.clear_cookies()
    copy_bob_signs_in_here(alice, wiki)


def test_a_user_without_access_any_more_is_shown_nothing(editors, wiki):
    """A copy of alice's of a page she may no longer edit (bob's private
    one): her editor never opens there, so nothing is sent or shown."""
    alice, _ = editors
    wiki.write(layout.own("bob", "notes"), "# Notes\n\nHis.\n")
    alice.evaluate("""localStorage.setItem('zone-copy|alice|' + encodeURIComponent('~/bob/home/notes') + '|x',
                      JSON.stringify({v: 1, at: Date.now(), text: '# Notes\\n\\nHers.\\n', fields: [['leaving', '1']]}))""")
    saves = copy_saves(alice)
    alice.goto(f"/edit/{layout.own("bob", "notes")}")
    settle(alice)
    expect(alice.locator("body")).not_to_contain_text("Hers.")
    assert saves == []
    assert wiki.read(layout.own("bob", "notes")) == "# Notes\n\nHis.\n"


def test_a_visitor_keeps_no_copy(page, wiki, monkeypatch):
    """A visitor's editor keeps no copy of its text on leaving, and reads,
    sends or removes none at the next opening (alice's left in this
    browser stays, unsent)."""
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "")})
    monkeypatch.setattr(settings, "ENV", {"ZONE_PUBLIC": "edit"})
    wiki.write("main/plans", PAGE)
    page.goto("/edit/main/plans")
    page.evaluate("localStorage.setItem('zone-copy|alice|main%2Fplans|x', JSON.stringify("
                  "{v: 1, at: Date.now(), text: 'hers', fields: []}))")
    type_after(page, " By Visitor.", "First.")
    page.goto("/page/main/index")
    assert copy_keys(page) == ["zone-copy|alice|main%2Fplans|x"]
    saves = copy_saves(page)
    page.goto("/edit/main/plans")
    settle(page)
    page_editor(page).expect_text(wiki.read("main/plans"))
    assert saves == [] and copy_keys(page) == ["zone-copy|alice|main%2Fplans|x"]
