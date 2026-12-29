"""The page editor with the visual surface (js/editor.js's choose, load and
swap; docs/spec/editor.md, Choosing the editor): which editor a page opens
in, the switch between the two and the choice it keeps, the fallbacks to
markdown with their note, fail-closed saves, and auto-save of a visual
edit. The surface itself is tests/e2e/test_visual_roundtrip.py's."""

import re
from urllib.parse import urlparse

from conftest import PHONE, TOUCH_PHONE, box_of, wait_until
from playwright.sync_api import expect

from editor_driver import composed_key, markdown_field, switch_editor
from test_format_bar import hint_scrolls
from tests import layout, settings

# A page whose markdown the visual editor would write otherwise: written
# back untouched, it must stay byte for byte.
ODD = ("# Odd page\n\n"
       "* star item\n*  two spaces\n\n"
       "1) paren list\n\n"
       "Para one\nwith a second line  \n\n"
       "__strong__ and *em*\n\n\n"
       "Last para.\n")

# The visual surface module, served with its visualSurface wrapped: the
# surface made is window.visualEditorSurface (the editor's actions given it
# window.visualEditorActions), and window.visualEditorCantRead
# makes its setText throw CantRead, as a text it can't show does.
VISUAL_EDITOR_WRAP = """
export function visualSurface(host, opts) {
  const s = visualSurfaceAsBuilt(host, opts);
  window.visualEditorSurface = s;
  window.visualEditorActions = opts.actions;
  if (window.visualEditorCantRead) s.setText = () => { throw new CantRead('a test'); };
  return s;
}
"""


def visual_editor_wrap(page, wrap=VISUAL_EDITOR_WRAP):
    def handle(route):
        res = route.fetch()
        body = res.text().replace("export function visualSurface(", "function visualSurfaceAsBuilt(", 1)
        route.fulfill(response=res, body=body + wrap)
    page.route(re.compile(r"/js/visual/surface\.js(\?.*)?$"), handle)


def visual_editor_default(page, editor="visual"):
    """The wiki's default editor, as the admin (the tester) sets it."""
    res = page.request.post("/admin/wiki/editor", form={"editor": editor}, max_redirects=0)
    assert res.status == 303, res.status


def visual_editor_posts(page, path):
    """The POSTs the page sends to path, as they go (a list that grows)."""
    sent = []
    page.on("request", lambda r: sent.append(r.post_data or "") if r.method == "POST" and path in r.url else None)
    return sent


def visual_editor_open(page, slug, surface="visual"):
    page.goto(f"/edit/{slug}")
    expect(page.locator(f"#editor-form[data-surface={surface}]")).to_have_count(1)


def visual_open(page, wiki, slug, text):
    """The page in the visual editor, the surface wrapped (window.visualEditorSurface)."""
    wiki.write(slug, text)
    visual_editor_wrap(page)
    visual_editor_default(page)
    visual_editor_open(page, slug)
    return page.get_by_role("textbox", name="Page text")


def visual_text(page):
    """The markdown the surface holds now."""
    return page.evaluate("window.visualEditorSurface.getText()")


def test_a_page_opens_in_visual_by_the_wikis_default(page, wiki):
    wiki.write("main/odd", ODD)
    visual_editor_default(page)
    visual_editor_open(page, "main/odd")
    box = page.get_by_role("textbox", name="Page text")
    expect(box).to_be_visible()
    expect(box.locator("h1")).to_have_text("Odd page")
    expect(markdown_field(page).locator).to_be_hidden()
    expect(page.locator("#format-bar")).to_be_hidden()
    # No preview in visual: F2 does nothing.
    expect(page.locator(".preview-pane")).to_be_hidden()
    page.keyboard.press("F2")
    expect(page.locator(".preview-pane")).to_be_hidden()
    expect(page.locator("#editor-note")).to_be_hidden()


def test_a_page_opening_in_visual_never_shows_the_preview_on_the_way(page, wiki):
    # On a wide screen the preview is the markdown editor's: not shown
    # while the visual editor loads (the page's columns would jump), and
    # there once the user switches to markdown.
    wiki.write("main/odd", ODD)
    visual_editor_default(page)
    previews = visual_editor_posts(page, "/api/preview")
    held = visual_switch_held(page)
    page.goto("/edit/main/odd")
    visual_held_wait(page, held)
    expect(page.locator(".preview-pane")).to_be_hidden()
    held[0].continue_()
    expect(page.locator("#editor-form[data-surface=visual]")).to_have_count(1)
    expect(page.locator(".preview-pane")).to_be_hidden()
    assert previews == []
    switch_editor(page, "markdown")
    expect(page.locator(".preview-pane")).to_be_visible()


def test_opening_and_leaving_without_an_edit_saves_nothing(page, wiki):
    wiki.write("main/odd", ODD)
    wiki.git("add", "-A")
    wiki.git("commit", "-qm", "seed")
    visual_editor_default(page)
    saves = visual_editor_posts(page, "/api/save/")
    visual_editor_open(page, "main/odd")
    expect(page.locator("#save-dot")).not_to_have_class(re.compile("unsaved"))
    page.goto("/page/main/odd")
    expect(page.locator(".page-header h1")).to_have_text("Odd page")
    assert saves == []
    assert wiki.read("main/odd") == ODD
    assert wiki.git("status", "--porcelain") == ""


def test_the_switch_keeps_the_text_and_the_choice(page, wiki):
    wiki.write("main/odd", ODD)
    choices = visual_editor_posts(page, "/api/editor-choice")
    saves = visual_editor_posts(page, "/api/save/")
    visual_editor_open(page, "main/odd", "markdown")
    with page.expect_response("**/api/editor-choice") as res:
        switch_editor(page, "visual")
    assert res.value.status == 204
    # Whose editor it is, so that another user's choice isn't changed.
    assert res.value.request.headers.get("zone-page-user") == page.locator("body").get_attribute("data-user")
    expect(page.locator("#editor-form[data-surface=visual]")).to_have_count(1)
    expect(page.get_by_role("textbox", name="Page text").locator("h1")).to_have_text("Odd page")
    with page.expect_response("**/api/editor-choice"):
        switch_editor(page, "markdown")
    expect(page.locator("#editor-form[data-surface=markdown]")).to_have_count(1)
    assert markdown_field(page).locator.input_value() == ODD
    assert choices == ["editor=visual", "editor=markdown"]
    expect(page.locator("#save-dot")).not_to_have_class(re.compile("unsaved"))
    expect(page.locator("#editor-note")).to_be_hidden()
    # Kept: the next page opens in the last one switched to.
    switch_editor(page, "visual")
    expect(page.locator("#editor-form[data-surface=visual]")).to_have_count(1)
    page.goto("/page/main/odd")
    visual_editor_open(page, "main/odd")
    assert saves == []
    assert wiki.read("main/odd") == ODD


def test_a_choice_not_kept_holds_for_the_page_and_says_so(page, wiki):
    wiki.write("main/odd", ODD)
    page.route("**/api/editor-choice", lambda r: r.fulfill(status=500, body="no"))
    visual_editor_open(page, "main/odd", "markdown")
    switch_editor(page, "visual")
    expect(page.locator("#editor-form[data-surface=visual]")).to_have_count(1)
    expect(page.locator("#editor-note")).to_have_text(re.compile("wasn’t remembered"))


def test_a_visitor_switches_and_keeps_nothing(page, wiki, monkeypatch):
    wiki.write("main/odd", ODD)
    monkeypatch.setattr(settings, "ENV", {"ZONE_PUBLIC": "edit"})
    page.request.post("/login", form={"username": settings.TEST_USER, "password": settings.TEST_PASSWORD})
    visual_editor_default(page)
    page.request.post("/logout")
    choices = visual_editor_posts(page, "/api/editor-choice")
    visual_editor_open(page, "main/odd")
    expect(markdown_field(page).locator).not_to_have_attribute("data-editor-remember", re.compile(".*"))
    switch_editor(page, "markdown")
    expect(page.locator("#editor-form[data-surface=markdown]")).to_have_count(1)
    switch_editor(page, "visual")
    expect(page.locator("#editor-form[data-surface=visual]")).to_have_count(1)
    assert choices == []
    expect(page.locator("#editor-note")).to_be_hidden()


def editor_header(page, *before):
    """The page header's buttons, Done and the page's ⋯ after the ones named in
    before, on one line (their middles): the width from Done to the ⋯'s end,
    and their box's height."""
    actions = page.locator(".page-header-actions")
    expect(actions.locator(".btn:visible")).to_have_text([*before, "Done", ""])
    done, more = box_of(actions.get_by_role("button", name="Done", exact=True)), box_of(actions.locator(".page-menu-btn"))
    assert abs(done["y"] + done["height"] / 2 - more["y"] - more["height"] / 2) < 1, (done, more)
    return round(more["x"] + more["width"] - done["x"], 2), round(box_of(actions)["height"], 2)


def test_the_switch_is_an_item_of_the_pages_menu_in_both_editors(page, wiki):
    # Done and ⋯, the view's Edit and ⋯ in their place and size, in both
    # editors; the switch the ⋯'s item naming the other editor, none in the
    # visual toolbar.
    wiki.write("main/odd", ODD)
    choices = visual_editor_posts(page, "/api/editor-choice")
    page.goto("/page/main/odd")
    seen = box_of(page.locator(".page-header-actions"))
    visual_editor_open(page, "main/odd", "markdown")
    at = editor_header(page, "On this page")   # markdown's preview has the right column's place
    assert at == (round(seen["width"], 2), round(seen["height"], 2)), (at, seen)
    page.locator(".edit-bar .page-menu-btn").click()
    expect(page.locator("#page-menu [role=menuitem]:visible")).to_have_text(["Edit visually", "Rename…", "Delete…"])
    page.locator("#editor-switch-item").click()
    expect(page.locator("#editor-form[data-surface=visual]")).to_have_count(1)
    expect(page.locator("#editor-switch-item")).to_have_text("Edit as markdown")
    assert editor_header(page) == at
    expect(page.locator(".zv-toolbar").get_by_role("button", name="Markdown")).to_have_count(0)
    switch_editor(page, "markdown")
    expect(page.locator("#editor-form[data-surface=markdown]")).to_have_count(1)
    wait_until(page, lambda: len(choices) == 2)
    assert choices == ["editor=visual", "editor=markdown"]


def test_on_a_phone_the_menu_switches_the_editor(new_page, wiki):
    # The home page can't be renamed or deleted: the menu holds the contents and the switch.
    phone = new_page(**TOUCH_PHONE)
    visual_editor_open(phone, "main/index", "markdown")
    bar = phone.locator(".page-header-actions")
    assert bar.evaluate("el => el.scrollWidth <= el.clientWidth")
    bar.locator(".page-menu-btn").tap()
    expect(phone.locator("#page-menu [role=menuitem]:visible")).to_have_text(["On this page", "Edit visually"])
    phone.get_by_role("menuitem", name="Edit visually").tap()
    expect(phone.locator("#editor-form[data-surface=visual]")).to_have_count(1)
    expect(phone.locator("#page-menu")).to_be_hidden()   # the menu closed
    bar.locator(".page-menu-btn").tap()
    phone.get_by_role("menuitem", name="Edit as markdown").tap()
    expect(phone.locator("#editor-form[data-surface=markdown]")).to_have_count(1)


def test_without_the_script_no_switch(new_page, wiki):
    # The menu's switch item is shown by the script that switches.
    wiki.write("main/odd", ODD)
    phone = new_page(java_script_enabled=False, **TOUCH_PHONE)
    for name in ("main/index", "main/odd"):
        phone.goto(f"/edit/{name}", ready=False, settled=False)   # no page code runs to be ready
        expect(phone.locator("#editor-switch-item")).to_have_attribute("hidden", "")


def test_markdown_pressed_while_visual_loads_keeps_markdown(page, wiki):
    wiki.write("main/odd", ODD)
    visual_editor_default(page)
    choices = visual_editor_posts(page, "/api/editor-choice")
    held = visual_switch_held(page)
    page.goto("/edit/main/odd")
    # It opens in visual: the item names markdown while visual loads.
    with page.expect_response("**/api/editor-choice"):
        switch_editor(page, "markdown")
    assert choices == ["editor=markdown"]
    # Markdown is there at once, not when visual has loaded.
    expect(page.locator("#editor-form[data-surface=markdown]")).to_have_count(1, timeout=2000)
    visual_held_wait(page, held).continue_()
    expect(page.locator("#editor-form[data-surface=markdown]")).to_have_count(1)
    page.wait_for_timeout(300)   # what a late swap would take
    expect(page.locator("#editor-form[data-surface=markdown]")).to_have_count(1)
    expect(markdown_field(page).locator).to_be_visible()
    expect(page.locator("#editor-switch-item")).to_have_text("Edit visually")
    expect(page.locator("#editor-note")).to_be_hidden()


def visual_switch_one_editor(page, wiki):
    """Once the held visual editor has loaded: one visual editor, shown and
    pressed, and what is typed in it saved."""
    expect(page.locator("#editor-form[data-surface=visual]")).to_have_count(1)
    page.wait_for_timeout(300)   # what a second editor would take to be made
    expect(page.locator(".zv-wrap")).to_have_count(1)
    expect(page.locator(".ProseMirror")).to_have_count(1)
    expect(page.locator("#editor-switch-item")).to_have_text("Edit as markdown")
    visual_editor_edit(page, typed=" Typed.")
    page.get_by_role("button", name="Done").click()
    page.wait_for_url("**/page/main/odd")
    assert "Last para. Typed.\n" in wiki.read("main/odd")


def visual_held_wait(page, held, i=0):
    """held[i], once it has come: a list of held requests (visual_switch_held,
    visual_editor_hold) grows a moment after the click that sends one."""
    wait_until(page, lambda: len(held) > i, settled=False)
    return held[i]


def visual_switch_held(page):
    """surface.js, held until the test lets it go."""
    held = []
    page.route(re.compile(r"/js/visual/surface\.js(\?.*)?$"), lambda r: held.append(r))
    return held


def test_the_page_opening_in_visual_makes_one_editor(page, wiki):
    # While it loads the item names markdown: visual is on its way.
    wiki.write("main/odd", ODD)
    visual_editor_default(page)
    held = visual_switch_held(page)
    page.goto("/edit/main/odd")
    expect(page.locator("#editor-switch-item")).to_have_text("Edit as markdown")
    visual_held_wait(page, held).continue_()
    visual_switch_one_editor(page, wiki)


def test_no_markdown_shows_while_the_page_opens_in_visual(page, wiki):
    """The textarea and the formatting bar keep their room but aren't seen
    while visual loads (they would flash by); a load that fails shows them."""
    wiki.write("main/odd", ODD)
    visual_editor_default(page)
    held = visual_switch_held(page)
    page.goto("/edit/main/odd")
    request = visual_held_wait(page, held)
    # Hidden by an animation that ends by itself (style.css): while it runs.
    field, bar = markdown_field(page).locator, page.locator("#format-bar")
    waits = lambda el: el.evaluate(
        "e => [e.getAnimations().filter(a => a.playState === 'running' && a.animationName).map(a => a.animationName).join(), e.getBoundingClientRect().height > 0]")
    assert waits(field) == ["editor-wait", True]
    assert waits(bar) == ["editor-wait-bar", True]
    # See-through, it still holds the focus: what is typed isn't lost.
    expect(field).to_be_focused()
    request.abort()
    expect(page.locator("#editor-form[data-surface=markdown]")).to_have_count(1)
    assert waits(field)[0] == "" and waits(bar)[0] == ""
    expect(field).to_be_focused()


def test_markdown_pressed_after_visual_while_it_loads_keeps_markdown(page, wiki):
    # The last press wins: Visual, then Markdown before visual has loaded.
    wiki.write("main/odd", ODD)
    choices = visual_editor_posts(page, "/api/editor-choice")
    held = visual_switch_held(page)
    visual_editor_open(page, "main/odd", "markdown")
    switch_editor(page, "visual")
    switch_editor(page, "markdown")   # the item names the other of the editor last asked for
    visual_held_wait(page, held).continue_()
    page.wait_for_timeout(400)   # what the dropped swap would take
    expect(page.locator("#editor-form[data-surface=markdown]")).to_have_count(1)
    expect(markdown_field(page).locator).to_be_visible()
    expect(page.locator("#editor-switch-item")).to_have_text("Edit visually")
    assert choices == []
    switch_editor(page, "visual")   # loaded now: swaps at once
    expect(page.locator("#editor-form[data-surface=visual]")).to_have_count(1)
    expect(page.locator(".zv-wrap")).to_have_count(1)


def test_text_typed_while_visual_loads_reaches_visual_and_the_save(page, wiki):
    wiki.write("main/odd", ODD)
    held = visual_switch_held(page)
    visual_editor_open(page, "main/odd", "markdown")
    switch_editor(page, "visual")
    field = markdown_field(page)
    field.caret_after("Last para.")
    field.type(" Early.")
    visual_held_wait(page, held).continue_()
    expect(page.locator("#editor-form[data-surface=visual]")).to_have_count(1)
    expect(page.locator(".ProseMirror")).to_contain_text("Last para. Early.")
    page.get_by_role("button", name="Done").click()
    page.wait_for_url("**/page/main/odd")
    assert "Last para. Early.\n" in wiki.read("main/odd")


def test_the_visual_editor_has_no_frame_and_fills_its_box(page, wiki):
    # The text sits in the card where the view has its article: no border
    # around it, focused or not, and no outline.
    wiki.write("main/odd", "# Odd page\n\nShort.\n")
    visual_editor_default(page)
    visual_editor_open(page, "main/odd")
    box = page.get_by_role("textbox", name="Page text")
    host = page.locator(".zv-wrap > .zv-host")
    hb, h1 = box_of(host), box_of(box.locator("h1"))
    # The first heading at the padding, as the textarea's first line.
    assert h1["y"] - hb["y"] < 20, (h1, hb)
    # A click in the empty lower part of the box is in the text.
    page.mouse.click(hb["x"] + hb["width"] / 2, hb["y"] + hb["height"] - 12)
    expect(box).to_be_focused()
    expect(box).to_have_css("outline-style", "none")
    expect(host).to_have_css("border-top-width", "0px")


def test_a_chat_page_stays_in_markdown(page, wiki):
    chat = "---\nchat: true\n---\n# Talk\n\nHello.\n"
    wiki.write("main/talk", chat)
    visual_editor_default(page)
    choices = visual_editor_posts(page, "/api/editor-choice")
    page.goto("/edit/main/talk")
    expect(page.locator("#editor-note")).to_have_text("A chat page is edited in markdown.")
    expect(page.locator("#editor-form[data-surface=markdown]")).to_have_count(1)
    expect(markdown_field(page).locator).to_have_value(chat)
    # Edit visually is refused: markdown stays, nothing kept.
    switch_editor(page, "visual")
    expect(page.locator(".zv-wrap")).to_have_count(1)
    expect(page.locator(".zv-wrap")).to_be_hidden()
    expect(page.locator("#editor-switch-item")).to_have_text("Edit visually")
    expect(page.locator("#editor-note")).to_have_text("A chat page is edited in markdown.")
    assert choices == []


def test_a_page_the_visual_editor_cant_read_opens_in_markdown(page, wiki):
    wiki.write("main/odd", ODD)
    visual_editor_default(page)
    visual_editor_wrap(page)
    page.add_init_script("window.visualEditorCantRead = true")
    page.goto("/edit/main/odd")
    expect(page.locator("#editor-note")).to_have_text(re.compile("can’t show safely"))
    expect(page.locator("#editor-form[data-surface=markdown]")).to_have_count(1)
    expect(markdown_field(page).locator).to_have_value(ODD)
    # Edit visually is refused the same way: markdown stays.
    page.evaluate("document.getElementById('editor-note').hidden = true")
    switch_editor(page, "visual")
    expect(page.locator("#editor-note")).to_have_text(re.compile("can’t show safely"))
    expect(page.locator("#editor-form[data-surface=markdown]")).to_have_count(1)
    expect(page.locator("#editor-switch-item")).to_have_text("Edit visually")


def test_a_visual_editor_that_doesnt_load_leaves_markdown(page, wiki):
    wiki.write("main/odd", ODD)
    visual_editor_default(page)
    page.route(re.compile(r"/js/visual/surface\.js(\?.*)?$"), lambda r: r.abort())
    page.goto("/edit/main/odd")
    expect(page.locator("#editor-note")).to_have_text(re.compile("didn’t load"))
    expect(page.locator("#editor-form[data-surface=markdown]")).to_have_count(1)
    expect(markdown_field(page).locator).to_be_visible()
    expect(page.locator("#editor-switch-item")).to_have_text("Edit visually")
    expect(page.locator(".zv-wrap")).to_have_count(0)
    expect(page.locator(".preview-pane")).to_be_visible()   # the wide screen's, as in markdown


def test_visual_pressed_after_a_failed_load_stays_in_markdown(page, wiki):
    wiki.write("main/odd", ODD)
    page.route(re.compile(r"/js/visual/surface\.js(\?.*)?$"), lambda r: r.abort())
    visual_editor_open(page, "main/odd", "markdown")
    for _ in range(2):
        page.evaluate("document.getElementById('editor-note').hidden = true")
        switch_editor(page, "visual")
        expect(page.locator("#editor-note")).to_have_text(re.compile("didn’t load"))
        expect(page.locator("#editor-form[data-surface=markdown]")).to_have_count(1)
        expect(page.locator("#editor-switch-item")).to_have_text("Edit visually")
        expect(page.locator(".zv-wrap")).to_have_count(0)
    expect(markdown_field(page).locator).to_be_visible()


def test_a_text_that_cant_be_written_is_never_posted(page, wiki):
    visual_open(page, wiki, "main/odd", ODD)
    # Every POST from here (the preview's, on the way in, aside): the
    # editor's question whether the page changed carries no text, and
    # comes every 2 s; anything else is a text sent.
    posts = []
    page.on("request", lambda r: posts.append((urlparse(r.url).path, r.post_data or ""))
            if r.method == "POST" else None)
    page.get_by_role("textbox", name="Page text").locator("p", has_text="Last para.").click()
    page.keyboard.press("End")
    page.keyboard.type(" More")
    page.evaluate("window.visualEditorSurface.getText = () => null")
    expect(page.locator("#save-dot")).to_have_class(re.compile("unsaved"))
    page.wait_for_timeout(2600)   # the auto-save's pause, passed: it skips
    page.get_by_role("button", name="Done").click()
    expect(page.locator("#save-failed")).to_contain_text("Not saved")
    expect(page.locator("#editor-form[data-surface=visual]")).to_have_count(1)
    # Leaving doesn't post either.
    page.goto("/page/main/odd")
    asked = [p for p in posts if p[0].startswith("/api/page-hash/")]
    assert all(body == "" for _, body in asked), asked
    assert [p for p in posts if p not in asked] == []
    assert wiki.read("main/odd") == ODD


def test_auto_save_of_a_visual_edit_writes_only_that_block(page, wiki):
    wiki.write("main/odd", ODD)
    visual_editor_default(page)
    visual_editor_open(page, "main/odd")
    page.get_by_role("textbox", name="Page text").locator("p", has_text="Last para.").click()
    page.keyboard.press("End")
    with page.expect_response("**/api/save/main/odd") as res:
        page.keyboard.type(" More")
    assert res.value.ok
    expect(page.locator("#save-dot")).not_to_have_class(re.compile("unsaved"))
    assert wiki.read("main/odd") == ODD.replace("Last para.", "Last para. More")
    # Saved, then another edit: the first block stays as saved.
    page.get_by_role("textbox", name="Page text").locator("p", has_text="Para one").click()
    page.keyboard.press("Home")
    with page.expect_response("**/api/save/main/odd"):
        page.keyboard.type("A ")
    assert wiki.read("main/odd") == ODD.replace("Last para.", "Last para. More").replace("Para one", "A Para one")


def visual_editor_edit(page, para="Last para.", typed=" More"):
    """Types at the end of a paragraph of the visual editor."""
    page.get_by_role("textbox", name="Page text").locator("p", has_text=para).click()
    page.keyboard.press("End")
    page.keyboard.type(typed)


def visual_editor_hold(page, path):
    """Requests to path, held until the test lets each go (continue_)."""
    held = []
    page.route(f"**{path}", lambda r: held.append(r) if r.request.method == "POST" else r.continue_())
    return held


def visual_editor_text_unwritable(page):
    page.evaluate("window.visualEditorSurface.getText = () => null")


def test_done_behind_a_save_in_flight_posts_no_text_that_cant_be_written(page, wiki):
    visual_open(page, wiki, "main/odd", ODD)
    held = visual_editor_hold(page, "/api/save/main/odd")
    posts = visual_editor_posts(page, "/api/save/main/odd")
    visual_editor_edit(page)
    visual_held_wait(page, held)   # the auto-save goes, and is held
    page.get_by_role("button", name="Done").click()
    visual_editor_text_unwritable(page)
    visual_held_wait(page, held).continue_()
    expect(page.locator("#save-failed")).to_contain_text("Not saved")
    assert len(posts) == 1 and 'name="done"' not in posts[0]
    assert wiki.read("main/odd") == ODD.replace("Last para.", "Last para. More")   # the auto-save's


def visual_editor_conflict(page, wiki):
    """A visual edit, then the page changed on disk in the same lines, then
    Done: the conflict banner, from Done."""
    visual_open(page, wiki, "main/odd", ODD)
    visual_editor_edit(page)
    wiki.write("main/odd", ODD.replace("Last para.", "Last para. Theirs"))


def test_keep_mine_from_done_submits_no_text_that_cant_be_written(page, wiki):
    visual_editor_conflict(page, wiki)
    page.get_by_role("button", name="Done").click()
    expect(page.locator("#conflict-overwrite")).to_be_visible()
    held = visual_editor_hold(page, "/api/save/main/odd")
    posts = visual_editor_posts(page, "/api/save/main/odd")
    page.locator("#conflict-overwrite").click()
    visual_editor_text_unwritable(page)
    visual_held_wait(page, held).continue_()
    expect(page.locator("#save-failed")).to_contain_text("Not saved")
    assert len(posts) == 1 and 'name="done"' not in posts[0]
    assert wiki.read("main/odd") == ODD.replace("Last para.", "Last para. More")   # Keep mine's


def test_a_merge_the_editor_cant_show_is_not_taken_as_held(page, wiki):
    visual_open(page, wiki, "main/odd", ODD)
    held = visual_editor_hold(page, "/api/save/main/odd")
    visual_editor_edit(page)
    visual_held_wait(page, held)   # the auto-save goes, and is held
    theirs = ODD.replace("# Odd page", "# Odd page, theirs")
    wiki.write("main/odd", theirs)
    page.evaluate("""() => {
        const s = window.visualEditorSurface;
        s.realGetText = s.getText;
        s.applyText = () => { throw new Error('CantRead: a test'); };
        s.getText = () => null;
    }""")
    with page.expect_response("**/api/save/main/odd") as res:
        visual_held_wait(page, held).continue_()
    assert res.value.ok
    expect(page.locator("#save-failed")).to_contain_text("Not saved")
    page.wait_for_timeout(300)
    # Not put into the hidden textarea, nor taken as what the editor holds:
    # once it can write again, the next save merges theirs again.
    assert "theirs" not in markdown_field(page).locator.input_value()
    expect(page.locator("#editor-form[data-surface=visual]")).to_have_count(1)
    page.unroute("**/api/save/main/odd")
    page.evaluate("() => { const s = window.visualEditorSurface; s.getText = s.realGetText; }")
    with page.expect_response("**/api/save/main/odd"):
        visual_editor_edit(page, "Para one", "")
        page.keyboard.type("!")
    expect(page.locator("#save-dot")).not_to_have_class(re.compile("unsaved"))
    text = wiki.read("main/odd")
    assert "# Odd page, theirs" in text and "Last para. More" in text, text


def test_a_save_refused_for_no_text_says_so(page, wiki):
    # The server's 400 for a save without its text: its words in the banner.
    wiki.write("main/odd", ODD)
    visual_editor_open(page, "main/odd", "markdown")
    said = "No text came with this save, so nothing was saved."
    page.route("**/api/save/main/odd", lambda r: r.fulfill(status=400, content_type="text/plain; charset=utf-8", body=said))
    page.get_by_role("button", name="Done").click()
    expect(page.locator("#save-failed")).to_contain_text(said)


# ── The frontmatter's form and the callout's box (js/visual/frontform.js, nodes.js) ──

FRONT_PAGE = ("---\ntitle: Board\ntags: [alpha, beta]\ntldr: Old summary.\n---\n\n"
              "# Board\n\n> [!WARNING]\n> Mind the **gap**.\n\nLast para.\n")


def visual_front_select(page):
    """The frontmatter's box selected as a node: the arrow up from the title's start."""
    page.get_by_role("textbox", name="Page text").locator("h1").click()
    page.keyboard.press("Home")
    page.keyboard.press("ArrowUp")
    expect(page.locator(".zv-box-frontmatter")).to_have_class(re.compile("ProseMirror-selectednode"))


def visual_front_open(page):
    """The frontmatter's box, opened by its line (it opens closed)."""
    box = page.get_by_role("group", name="Frontmatter")
    box.get_by_role("button", name=re.compile("^Properties")).click()
    expect(box.locator(".zv-front-form")).to_be_visible()
    return box


def test_the_frontmatter_form_writes_only_its_lines(page, wiki):
    visual_open(page, wiki, "main/board", FRONT_PAGE)
    box = visual_front_open(page)
    expect(box.locator(".zv-front-tag")).to_have_text(["alpha×", "beta×"])
    expect(box.get_by_role("textbox", name="TL;DR")).to_have_value("Old summary.")
    # Its other key shows, as written.
    expect(box.locator("pre")).to_contain_text("title: Board")
    add = box.get_by_role("textbox", name="Add a tag")
    add.fill("gamma")
    add.press("Enter")
    expect(box.locator(".zv-front-tag")).to_have_count(3)
    # The input is made again, focused: a second tag goes on.
    page.keyboard.type("delta,")
    expect(box.locator(".zv-front-tag")).to_have_count(4)
    # A field left for the other: the focus goes there, in the form made again.
    tldr = box.get_by_role("textbox", name="TL;DR")
    page.keyboard.type("epsilon")
    tldr.click()
    expect(box.locator(".zv-front-tag")).to_have_count(5)
    expect(tldr).to_be_focused()
    page.keyboard.type(" Newer")
    add.click()
    expect(add).to_be_focused()
    expect(tldr).to_have_value("Old summary. Newer")
    box.get_by_role("button", name="Remove tag epsilon").click()
    box.get_by_role("button", name="Remove tag alpha").click()
    tldr.fill("New summary")
    # The keys that end a composition neither put it back nor write it (the
    # form would be made again).
    tldr.evaluate("e => { e.dataset.typed = '1'; }")
    for key in ("Escape", "Enter"):
        composed_key(tldr, key)
        expect(tldr).to_have_value("New summary")
    expect(tldr).to_have_attribute("data-typed", "1")
    tldr.press("Enter")
    expect(tldr).not_to_have_attribute("data-typed", "1")
    want = FRONT_PAGE.replace("[alpha, beta]", "[beta, gamma, delta]").replace("Old summary.", "New summary")
    assert visual_text(page) == want
    expect(page.locator("#save-dot")).to_have_class(re.compile("unsaved"))
    # The editor's undo and redo take the form's edits (quick ones as one).
    page.get_by_role("textbox", name="Page text").locator("p", has_text="Last para.").click()
    page.keyboard.press("Control+z")
    assert visual_text(page) != want
    page.keyboard.press("Control+Shift+z")
    assert visual_text(page) == want
    expect(box.get_by_role("textbox", name="TL;DR")).to_have_value("New summary")
    page.get_by_role("button", name="Done").click()
    expect(page).to_have_url(re.compile("/page/main/board"))
    assert wiki.read("main/board") == want


def test_the_last_tag_and_tldr_taken_out_take_the_frontmatter(page, wiki):
    visual_open(page, wiki, "main/board", "---\ntags: solo\n---\n\n# Board\n\nText.\n")
    box = visual_front_open(page)
    expect(box.locator("pre")).to_have_count(0)
    box.get_by_role("button", name="Remove tag solo").click()
    expect(page.get_by_role("group", name="Frontmatter")).to_have_count(0)
    assert visual_text(page) == "# Board\n\nText.\n"


# What the form writes, for each way a frontmatter can hold its tags and
# tldr (as go/internal/mdtext's ParseFrontmatter reads them).
FRONT_CASES = """async () => {
  const { readFront, writeTags, writeTldr } = await import('/public/js/visual/frontform.js');
  const out = {};
  const block = '---\\nTags:\\n  - a\\n  - "b c"\\ntldr: >\\n  folded one\\n  two\\nother: x\\n---';
  out.blockAdd = writeTags(block, ['a', 'b c', 'd']);
  out.blockRemove = writeTags(block, ['b c']);
  out.blockTldr = writeTldr(block, 'New one');
  out.blockRead = [readFront(block).tags.values, readFront(block).tldr.value, readFront(block).other];
  out.tight = writeTags('---\\ntags: a,b\\n---', ['a', 'b', 'c']);
  out.quoted = writeTags("---\\ntags: ['a', b]\\n---", ['a', 'b', 'x: y']);
  out.crlf = writeTldr('---\\r\\ntags: a\\r\\n---', 'Sum');
  out.newTags = writeTags('---\\ndraft: true\\n---', ['x']);
  out.keptQuote = writeTldr("---\\ntldr: 'old'\\n---", 'new');
  out.literal = readFront('---\\ntldr: |\\n  one\\n\\n  two\\n---').tldr.unusual;
  out.twoKeys = readFront('---\\ntags: a\\ntags: b\\n---').tags.unusual;
  out.same = writeTags(block, ['a', 'b c']) === block;
  return out;
}"""


def test_the_form_writes_tags_and_tldr_in_the_form_they_are(page, wiki):
    wiki.write("main/scratch", "# Scratch\n")
    page.goto("/page/main/scratch")
    out = page.evaluate(FRONT_CASES)
    assert out["blockAdd"] == '---\nTags:\n  - a\n  - "b c"\n  - d\ntldr: >\n  folded one\n  two\nother: x\n---'
    assert out["blockRemove"] == '---\nTags:\n  - "b c"\ntldr: >\n  folded one\n  two\nother: x\n---'
    assert out["blockTldr"] == '---\nTags:\n  - a\n  - "b c"\ntldr: >\n  New one\nother: x\n---'
    assert out["blockRead"] == [["a", "b c"], "folded one two", True]
    assert out["tight"] == "---\ntags: a,b,c\n---"
    assert out["quoted"] == "---\ntags: ['a', b, \"x: y\"]\n---"
    assert out["crlf"] == "---\r\ntags: a\r\ntldr: Sum\r\n---"
    assert out["newTags"] == "---\ntags: x\ndraft: true\n---"
    assert out["keptQuote"] == "---\ntldr: 'new'\n---"
    assert out["literal"] is True and out["twoKeys"] is True and out["same"] is True


def test_a_callout_shows_as_on_the_page_and_edits_as_markdown(page, wiki):
    visual_open(page, wiki, "main/board", FRONT_PAGE)
    box = page.get_by_role("group", name="Warning callout")
    expect(box.locator(".markdown-alert-warning .markdown-alert-title")).to_have_text("Warning")
    expect(box.locator(".markdown-alert-warning strong")).to_have_text("gap")
    # Cancelled (Escape): as it was.
    box.get_by_role("button", name="Edit as markdown").click()
    raw = box.get_by_role("textbox")
    expect(raw).to_be_focused()
    expect(raw).to_have_value("> [!WARNING]\n> Mind the **gap**.")
    raw.fill("> [!TIP]\n> Gone.")
    raw.press("Escape")
    assert visual_text(page) == FRONT_PAGE
    page.get_by_role("group", name="Warning callout").get_by_role("button", name="Edit as markdown").click()
    raw = page.get_by_role("group", name="Warning callout").get_by_role("textbox")
    raw.fill("> [!TIP]\n> Mind the step.\n\n")
    page.get_by_role("button", name="Apply").click()
    expect(page.get_by_role("group", name="Tip callout").locator(".markdown-alert-tip")).to_contain_text("Mind the step.")
    assert visual_text(page) == FRONT_PAGE.replace("> [!WARNING]\n> Mind the **gap**.", "> [!TIP]\n> Mind the step.")
    # Undone as one edit.
    page.get_by_role("textbox", name="Page text").locator("p", has_text="Last para.").click()
    page.keyboard.press("Control+z")
    assert visual_text(page) == FRONT_PAGE


# What the form quotes or refuses to write, and where a frontmatter ends: so Go
# (mdtext.ParseFrontmatter) reads back what the form shows, and no line
# the form doesn't understand is lost.
FRONT_REFUSED = """async () => {
  const { readFront, writeTags, writeTldr } = await import('/public/js/visual/frontform.js');
  const { splitFrontmatter } = await import('/public/js/visual/blocks.js');
  const commented = '---\\ntags:\\n  - a\\n  # why\\n  - b\\nnext: 1\\n---';
  return {
    commented: [readFront(commented).tags.unusual, readFront(commented).other, writeTags(commented, ['a', 'b', 'z'])],
    blank: writeTags('---\\ntags:\\n  - a\\n\\n  - b\\n---', ['a']),
    fence: writeTldr('---\\ntldr: >\\n  x\\nnext: 1\\n---', ' --- '),
    bracket: writeTags('---\\ntags: x\\n---', ['x', 'a[b', 'c]']),
    paren: writeTags('---\\ntags: [x]\\n---', ['x', 'a(b', 'c)']),
    quoteEnd: writeTags('---\\ntags:\\n  - x\\n---', ['x', 'foo"']),
    colon: writeTags('---\\ntags: x\\n---', ['x', 'a: b']),
    flow: writeTags('---\\ntags: [x]\\n---', ['x', 'a{b}']),
    tldrQuotes: writeTldr('---\\ntldr: a\\n---', `'"`),
    backslash: writeTldr('---\\ntldr: "a"\\n---', 'C:\\\\new # x'),
    handQuoted: readFront(`---\\ntldr: "say 'x'"\\ntags: ['it''s', "'a' b"]\\n---`),
    // A line that a new or emptied key would take in: fixed, or the key stays.
    stray: writeTags('---\\n- x\\n---', ['a']),
    indented: writeTldr('---\\n  a: 1\\n---', 'New'),
    between: writeTags('---\\ntldr: a\\ntags: b\\n  c\\n---', []),
    split: splitFrontmatter('---\\na: 1\\n  ---\\nbody\\n---\\n'),
    splitSpaced: splitFrontmatter(' --- \\r\\na: 1\\r\\n---\\r\\nbody\\n'),
    splitNone: splitFrontmatter('---\\na: 1\\n'),
  };
}"""


def test_the_form_writes_every_value_to_read_back_or_is_fixed(page, wiki):
    wiki.write("main/scratch", "# Scratch\n")
    page.goto("/page/main/scratch")
    out = page.evaluate(FRONT_REFUSED)
    # A tag list with lines that are no items: the form leaves it to markdown.
    assert out["commented"] == [True, True, None]
    assert out["blank"] is None
    # A tldr of --- on a line of its own would end the frontmatter for Go.
    assert out["fence"] == "---\ntldr: \"---\"\nnext: 1\n---"
    # A list the brackets or commas would split goes on lines of its own.
    assert out["bracket"] == "---\ntags:\n  - x\n  - a[b\n  - c]\n---"
    assert out["paren"] == "---\ntags:\n  - x\n  - a(b\n  - c)\n---"
    # Quoted as YAML does, for other readers too: a list with a quoted tag in brackets.
    assert out["quoteEnd"] == "---\ntags:\n  - x\n  - 'foo\"'\n---"
    assert out["colon"] == '---\ntags: [x, "a: b"]\n---'
    assert out["flow"] == '---\ntags: [x, "a{b}"]\n---'
    assert out["tldrQuotes"] == "---\ntldr: '''\"'\n---"
    assert out["backslash"] == "---\ntldr: 'C:\\new # x'\n---"
    assert out["handQuoted"]["tldr"]["value"] == "say 'x'" and out["handQuoted"]["tags"]["values"] == ["it's", "'a' b"]
    assert out["stray"] is None and out["indented"] is None
    assert out["between"] == "---\ntldr: a\ntags:\n  c\n---"
    assert out["split"] == ["---\na: 1\n  ---\n", "body\n---\n"]
    assert out["splitSpaced"] == [" --- \r\na: 1\r\n---\r\n", "body\n"]
    assert out["splitNone"] == ["", "---\na: 1\n"]


def test_a_tag_and_a_tldr_that_end_in_a_quote_are_saved_as_typed(page, wiki):
    """The TL;DR auto-saved as it is typed, typed on and Done: in the file,
    in the form opened again and in the page's view as typed."""
    visual_open(page, wiki, "main/board", FRONT_PAGE)
    box = visual_front_open(page)
    box.get_by_role("textbox", name="Add a tag").click()
    page.keyboard.type('19",')
    tldr = box.get_by_role("textbox", name="TL;DR")
    tldr.click()
    page.keyboard.press("Control+a")
    page.keyboard.type("It's a \"quote\"")
    typed = FRONT_PAGE.replace("beta]", "beta, '19\"']").replace("Old summary.", "'It''s a \"quote\"'")
    wait_until(page, lambda: wiki.read("main/board") == typed)
    page.keyboard.type(" 'x'")
    page.get_by_role("button", name="Done").click()
    page.wait_for_url("**/page/main/board")
    assert wiki.read("main/board") == typed.replace("quote\"'", "quote\" ''x'''")
    expect(page.locator(".page-tldr")).to_have_text("It's a \"quote\" 'x'")
    expect(page.locator(".page-meta-wrapper .task-tag")).to_have_text(["alpha", "beta", '19"'])
    page.goto("/edit/main/board")
    box = visual_front_open(page)
    expect(box.locator(".zv-front-tag")).to_have_text(["alpha×", "beta×", '19"×'])
    expect(box.get_by_role("textbox", name="TL;DR")).to_have_value("It's a \"quote\" 'x'")


def test_a_form_made_again_writes_nothing_from_its_old_text(page, wiki):
    visual_open(page, wiki, "main/board", FRONT_PAGE)
    box = visual_front_open(page)
    box.get_by_role("textbox", name="Add a tag").fill("zz")
    # Another change of the frontmatter while the input holds its text and the focus.
    page.evaluate("""() => { const ed = window.visualEditorSurface.editor, n = ed.state.doc.child(0);
        ed.view.dispatch(ed.state.tr.setNodeMarkup(0, undefined, { ...n.attrs, src: n.attrs.src.replace('Old summary.', 'Theirs.') })); }""")
    page.get_by_role("textbox", name="Page text").locator("p", has_text="Last para.").click()
    assert visual_text(page) == FRONT_PAGE.replace("Old summary.", "Theirs.").replace("beta]", "beta, zz]")


def visual_callout_raw(page):
    """The callout's markdown, opened, the caret at its end."""
    box = page.locator(".zv-box-callout")
    box.get_by_role("button", name="Edit as markdown").click()
    raw = box.get_by_role("textbox")
    expect(raw).to_be_focused()
    raw.press("Control+End")
    return raw


# The text field with the focus and its caret; whether the browser would ask on leaving.
VISUAL_TYPING_AT = """() => [document.activeElement.className, document.activeElement.selectionStart]"""
VISUAL_LEAVE_ASKS = "!window.dispatchEvent(new Event('beforeunload', { cancelable: true }))"


def test_done_takes_what_is_typed_in_open_boxes(page, wiki):
    """Two boxes open, the callout's markdown and the frontmatter's form
    with the focus in its field: Ctrl+S without Apply saves both."""
    visual_open(page, wiki, "main/board", FRONT_PAGE)
    visual_callout_raw(page)
    page.keyboard.type(" Or fall.")
    visual_front_open(page).get_by_role("textbox", name="Add a tag").click()
    page.keyboard.type("gamma")
    page.keyboard.press("Control+s")
    page.wait_for_url("**/page/main/board")
    assert wiki.read("main/board") == FRONT_PAGE.replace("**gap**.", "**gap**. Or fall.").replace("beta]", "beta, gamma]")


def test_what_is_typed_in_an_open_box_is_text_not_saved_yet(page, wiki):
    """Typed in a box's open markdown, without Apply: leaving asks, the
    auto-save writes it, the caret and focus stay in it. Escape after the
    save: the next one puts the old text back. Applied after a save: one
    undo step, from the text before the typing."""
    visual_open(page, wiki, "main/board", FRONT_PAGE)
    typed = FRONT_PAGE.replace("**gap**.", "**gap**. Or fall.")
    raw = visual_callout_raw(page)
    page.keyboard.type(" Or fall.")
    at = page.evaluate(VISUAL_TYPING_AT)
    assert at == ["zv-box-raw", len("> [!WARNING]\n> Mind the **gap**. Or fall.")]
    assert visual_text(page) == typed
    assert page.evaluate(VISUAL_LEAVE_ASKS)
    wait_until(page, lambda: wiki.read("main/board") == typed)
    expect(page.locator("#save-dot")).not_to_have_class("save-dot unsaved")
    assert not page.evaluate(VISUAL_LEAVE_ASKS)
    assert page.evaluate(VISUAL_TYPING_AT) == at
    raw.press("Escape")
    expect(raw).to_have_count(0)
    assert visual_text(page) == FRONT_PAGE
    wait_until(page, lambda: wiki.read("main/board") == FRONT_PAGE)
    visual_callout_raw(page)
    page.keyboard.type(" Or fall.")
    wait_until(page, lambda: wiki.read("main/board") == typed)
    page.keyboard.type(" Or slip.")
    page.keyboard.press("Control+Enter")
    expect(page.locator(".zv-box-callout .markdown-alert")).to_contain_text("Mind the gap. Or fall. Or slip.")
    expect(page.get_by_role("textbox", name="Page text")).to_be_focused()      # a frame later
    page.keyboard.press("Control+z")
    assert visual_text(page) == FRONT_PAGE


def test_escape_in_the_tldr_puts_it_back_but_not_while_read_only(page, wiki):
    """While Done's save is out the field typed in stays as it is, its text
    and focus kept, and Escape does nothing; the save failed, Escape puts
    the old TL;DR back, in the text too."""
    visual_open(page, wiki, "main/board", FRONT_PAGE)
    tldr = visual_front_open(page).get_by_role("textbox", name="TL;DR")
    tldr.press("End")
    page.keyboard.type(" Mine.")
    typed = FRONT_PAGE.replace("summary.", "summary. Mine.")
    assert visual_text(page) == typed
    held = []
    page.route("**/api/save/**", lambda route: held.append(route))
    page.keyboard.press("Control+s")
    wait_until(page, lambda: held, settled=False)
    expect(tldr).not_to_be_editable()
    page.keyboard.press("Escape")
    expect(tldr).to_be_focused()
    expect(tldr).to_have_value("Old summary. Mine.")
    assert visual_text(page) == typed
    held[0].fulfill(status=500, content_type="text/plain", body="boom")
    expect(tldr).to_be_editable()
    expect(tldr).to_be_focused()
    page.keyboard.press("Escape")
    expect(tldr).to_have_value("Old summary.")
    assert visual_text(page) == FRONT_PAGE


def test_edit_as_markdown_takes_a_tldr_being_typed(page, wiki):
    visual_open(page, wiki, "main/board", FRONT_PAGE)
    box = visual_front_open(page)
    box.get_by_role("textbox", name="TL;DR").fill("Typed.")
    box.get_by_role("button", name="Edit as markdown").click()
    expect(page.locator(".zv-box-frontmatter textarea")).to_have_value(re.compile("tldr: Typed\\."))


# The frontmatter's node views made again, as a change of the editor's
# node views makes them; the old box's element marked, to tell them apart.
VISUAL_FRONT_REMADE = """() => {
  document.querySelector('.zv-box-frontmatter').dataset.old = '1';
  const v = window.visualEditorSurface.editor.view, nv = v.props.nodeViews;
  v.setProps({ nodeViews: { ...nv, blockRaw: (...a) => nv.blockRaw(...a) } });
}"""


def test_the_frontmatter_box_opens_closed_as_a_line_that_says_what_it_holds(page, wiki):
    visual_open(page, wiki, "main/board", FRONT_PAGE)
    box = page.get_by_role("group", name="Frontmatter")
    line = box.get_by_role("button", name=re.compile("^Properties"))
    expect(line).to_have_text("Properties: 2 tags, TL;DR, other keys")
    expect(line).to_have_attribute("aria-expanded", "false")
    expect(box.locator(".zv-front-form")).to_have_count(0)
    expect(box.locator("pre")).to_have_count(0)
    expect(box.get_by_role("button", name="Edit as markdown")).to_have_count(0)
    assert box_of(box)["height"] <= 30, box_of(box)
    # By the keyboard: Enter opens it, its form as it was.
    line.focus()
    page.keyboard.press("Enter")
    expect(line).to_have_attribute("aria-expanded", "true")
    expect(line).to_have_text("Properties")
    expect(line).to_be_focused()
    expect(box.locator(".zv-front-tag")).to_have_count(2)
    expect(box.locator("pre")).to_contain_text("title: Board")
    # The rows' values start at one x: the first chip where the TL;DR's text does.
    chip, tldr = box_of(box.locator(".zv-front-tag").first), box_of(box.get_by_role("textbox", name="TL;DR"))
    assert abs(chip["x"] - tldr["x"]) <= 1, (chip, tldr)
    # It stays open while the tags change (each change makes the form again).
    add = box.get_by_role("textbox", name="Add a tag")
    add.fill("gamma")
    add.press("Enter")
    expect(box.locator(".zv-front-tag")).to_have_count(3)
    expect(box.get_by_role("textbox", name="Add a tag")).to_be_focused()
    # And when the node view is made again.
    page.evaluate(VISUAL_FRONT_REMADE)
    expect(page.locator(".zv-box-frontmatter:not([data-old])")).to_have_count(1)
    expect(line).to_have_attribute("aria-expanded", "true")
    expect(box.locator(".zv-front-form")).to_be_visible()
    # Closed again by its line (Space), nothing written; the count follows the text.
    text = visual_text(page)
    line.focus()
    page.keyboard.press("Space")
    expect(line).to_have_attribute("aria-expanded", "false")
    expect(line).to_have_text("Properties: 3 tags, TL;DR, other keys")
    expect(box.locator(".zv-front-form")).to_have_count(0)
    assert visual_text(page) == text
    page.evaluate(VISUAL_FRONT_REMADE)
    expect(page.locator(".zv-box-frontmatter:not([data-old])")).to_have_count(1)
    expect(line).to_have_attribute("aria-expanded", "false")


def test_a_page_opens_with_the_caret_after_the_frontmatter_box(page, wiki):
    visual_open(page, wiki, "main/board", FRONT_PAGE)
    box = page.locator(".zv-box-frontmatter")
    for opened in ("page", "switch"):
        # Not the box selected, but the start of the title: a letter typed goes there.
        expect(box).not_to_have_class(re.compile("ProseMirror-selectednode"))
        page.evaluate("window.visualEditorSurface.focus()")
        expect(page.get_by_role("textbox", name="Page text")).to_be_focused()
        page.keyboard.type("x")
        typed = visual_text(page)
        # The switch keeps the markdown's place for the caret; never the frontmatter's.
        front = FRONT_PAGE[:FRONT_PAGE.index("# Board")]
        assert typed.startswith(front) and len(typed) == len(FRONT_PAGE) + 1, (opened, typed)
        if opened == "page":
            assert typed == FRONT_PAGE.replace("# Board", "# xBoard")
        expect(box).not_to_have_class(re.compile("ProseMirror-selectednode"))
        # One undo takes it back: no step of its own for the first selection.
        page.keyboard.press("Control+z")
        assert visual_text(page) == FRONT_PAGE, opened
        page.keyboard.press("Control+z")
        assert visual_text(page) == FRONT_PAGE, opened
        switch_editor(page, "markdown")
        switch_editor(page, "visual")
    # Selected by the user (the arrow up from the title's start), it is the node selection, with its ring.
    visual_front_select(page)


def test_text_in_the_frontmatter_form_selects_by_mouse_and_keys(page, wiki):
    visual_open(page, wiki, "main/board", FRONT_PAGE)
    box = visual_front_open(page)
    # The box selected (the arrow up from the title's start).
    visual_front_select(page)
    sel = "e => [e.selectionStart, e.selectionEnd, document.activeElement === e]"
    # Shown, too: the editor hides its own selection's highlight while a
    # node (the box) is selected.
    hidden = """e => !!e.closest('.ProseMirror-hideselection') && (getComputedStyle(e).caretColor === 'rgba(0, 0, 0, 0)'
      || getComputedStyle(e, '::selection').backgroundColor === 'rgba(0, 0, 0, 0)')"""
    for field, value in (("TL;DR", "Old summary."), ("Add a tag", "garden shed")):
        f = box.get_by_role("textbox", name=field)
        if field == "Add a tag":
            f.fill(value)
        r = box_of(f)
        y = r["y"] + min(r["height"] / 2, 10)
        # Dragged across with the mouse.
        page.mouse.move(r["x"] + 1, y)
        page.mouse.down()
        page.mouse.move(r["x"] + r["width"] - 2, y, steps=8)
        page.mouse.up()
        assert f.evaluate(sel) == [0, len(value), True], field
        assert not f.evaluate(hidden), field
        # A double click takes a word.
        page.mouse.dblclick(r["x"] + 8, y)
        assert f.evaluate(sel)[:2] == [0, value.index(" ")], field
        # Shift with the arrows, and Ctrl+A takes the field's text, not the page's.
        page.keyboard.press("End")
        page.keyboard.press("Shift+ArrowLeft")
        page.keyboard.press("Shift+ArrowLeft")
        assert f.evaluate(sel) == [len(value) - 2, len(value), True], field
        page.keyboard.press("Control+a")
        assert f.evaluate(sel) == [0, len(value), True], field
        assert page.evaluate("window.visualEditorSurface.editor.state.selection.toJSON().type") != "all"
    assert visual_text(page) == FRONT_PAGE.replace("beta]", "beta, garden shed]")


def test_text_put_on_the_selected_frontmatter_box_goes_after_it(page, wiki):
    # A page of only frontmatter opens with the box selected (no text after it to hold the caret).
    only = "---\ntags: [alpha]\n---\n"
    visual_open(page, wiki, "main/shed", only)
    page.evaluate("window.visualEditorSurface.focus()")
    page.keyboard.type("x")
    assert visual_text(page) == only + "\nx\n"
    page.get_by_role("button", name="Done").click()
    expect(page).to_have_url(re.compile("/page/main/shed"))
    assert wiki.read("main/shed") == only + "\nx\n"
    # Typed, pasted or composed by an input method while it is selected (the arrow up from the title).
    wiki.write("main/board", FRONT_PAGE)
    visual_editor_open(page, "main/board")
    front, rest = FRONT_PAGE.split("# Board", 1)
    visual_front_select(page)
    page.keyboard.type("x")
    assert visual_text(page) == front + "x\n\n# Board" + rest
    page.keyboard.press("Control+z")
    assert visual_text(page) == FRONT_PAGE
    visual_front_select(page)
    page.evaluate("""() => { const dt = new DataTransfer(); dt.setData('text/plain', 'garden');
      window.visualEditorSurface.editor.view.dom.dispatchEvent(new ClipboardEvent('paste', { clipboardData: dt, bubbles: true, cancelable: true })); }""")
    assert visual_text(page) == front + "garden\n\n# Board" + rest
    page.keyboard.press("Control+z")
    assert visual_text(page) == FRONT_PAGE
    visual_front_select(page)
    cdp = page.context.new_cdp_session(page)
    for t in ["に", "にほ"]:
        cdp.send("Input.imeSetComposition", {"text": t, "selectionStart": len(t), "selectionEnd": len(t)})
    cdp.send("Input.insertText", {"text": "日本"})
    assert visual_text(page) == front + "日本\n\n# Board" + rest
    page.keyboard.press("Control+z")
    assert visual_text(page) == FRONT_PAGE
    # Backspace on it takes it out, as any selected box (one undoable edit).
    visual_front_select(page)
    page.keyboard.press("Backspace")
    assert visual_text(page) == "# Board" + rest
    page.keyboard.press("Control+z")
    assert visual_text(page) == FRONT_PAGE


LIST_PAGE = "# Shopping\n\n[[tasks: list=shopping view=open]]\n\nAfter\n"


def test_text_put_on_a_selected_box_goes_before_it(page, wiki):
    # A letter typed on a selected task list replaced the whole box.
    box = visual_open(page, wiki, "main/shop", LIST_PAGE)
    tasks = box.locator(".zv-block", has_text="[[tasks:")
    head, rest = LIST_PAGE.split("[[tasks:", 1)
    def select(how):
        if how == "click":
            tasks.click()
        else:   # the arrow down from the title's end
            box.locator("h1").click()
            page.keyboard.press("End")
            page.keyboard.press("ArrowDown")
        expect(tasks).to_have_class(re.compile("ProseMirror-selectednode"))
    for how in ("click", "arrow"):
        select(how)
        page.keyboard.type("milk")
        assert visual_text(page) == head + "milk\n\n[[tasks:" + rest, how
        page.keyboard.press("Control+z")
        assert visual_text(page) == LIST_PAGE, how
    select("click")
    page.evaluate("""() => { const dt = new DataTransfer(); dt.setData('text/plain', 'bread');
      window.visualEditorSurface.editor.view.dom.dispatchEvent(new ClipboardEvent('paste', { clipboardData: dt, bubbles: true, cancelable: true })); }""")
    assert visual_text(page) == head + "bread\n\n[[tasks:" + rest
    page.keyboard.press("Control+z")
    select("click")
    cdp = page.context.new_cdp_session(page)
    # As a browser does: the input method's key first.
    cdp.send("Input.dispatchKeyEvent", {"type": "rawKeyDown", "key": "Process", "windowsVirtualKeyCode": 229})
    for t in ["に", "にほ"]:
        cdp.send("Input.imeSetComposition", {"text": t, "selectionStart": len(t), "selectionEnd": len(t)})
    cdp.send("Input.insertText", {"text": "日本"})
    assert visual_text(page) == head + "日本\n\n[[tasks:" + rest
    page.keyboard.press("Control+z")
    assert visual_text(page) == LIST_PAGE
    # Backspace still takes it out, also after the key code an Android keyboard sends for it.
    select("click")
    cdp.send("Input.dispatchKeyEvent", {"type": "rawKeyDown", "key": "Unidentified", "windowsVirtualKeyCode": 229})
    page.keyboard.press("Backspace")
    assert visual_text(page) == "# Shopping\n\nAfter\n"


def test_text_typed_on_a_page_that_opens_with_a_box_goes_before_it(page, wiki):
    only = "[[tasks: list=shopping]]\n"
    visual_open(page, wiki, "main/shop", only)
    page.evaluate("window.visualEditorSurface.focus()")
    page.keyboard.type("x")
    assert visual_text(page) == "x\n\n" + only


def test_enter_or_space_on_the_selected_frontmatter_box_opens_it(page, wiki):
    visual_open(page, wiki, "main/board", FRONT_PAGE)
    box = page.get_by_role("group", name="Frontmatter")
    line = box.get_by_role("button", name=re.compile("^Properties"))
    for key in ("Enter", "Space"):
        visual_front_select(page)
        page.keyboard.press(key)
        expect(line).to_have_attribute("aria-expanded", "true")
        expect(box.get_by_role("textbox", name="Add a tag")).to_be_focused()
        assert visual_text(page) == FRONT_PAGE, key
        # Open and selected, the key is no edit either.
        visual_front_select(page)
        page.keyboard.press(key)
        expect(box.get_by_role("textbox", name="Add a tag")).to_be_focused()
        assert visual_text(page) == FRONT_PAGE, key
        line.click()
        expect(line).to_have_attribute("aria-expanded", "false")


def test_a_click_on_the_open_frontmatter_line_closes_it_and_keeps_what_was_typed(page, wiki):
    # The field's blur writes the value and makes the box again under the click: it closes all the same.
    visual_editor_default(page)
    visual_editor_wrap(page)
    for slug, field, value, want in (("main/board", "Add a tag", "gamma", FRONT_PAGE.replace("beta]", "beta, gamma]")),
                                     ("main/shed", "TL;DR", "New one.", FRONT_PAGE.replace("Old summary.", "New one."))):
        wiki.write(slug, FRONT_PAGE)
        visual_editor_open(page, slug)
        box = visual_front_open(page)
        line = box.get_by_role("button", name=re.compile("^Properties"))
        box.get_by_role("textbox", name=field).fill(value)
        line.click()
        expect(line).to_have_attribute("aria-expanded", "false")
        expect(box.locator(".zv-front-form")).to_have_count(0)
        assert visual_text(page) == want, field
        page.get_by_role("button", name="Done").click()
        expect(page).to_have_url(re.compile(f"/page/{slug}"))
        assert wiki.read(slug) == want, field


def test_a_long_tldr_wraps_and_is_written_on_one_line(page, wiki):
    long = "The shed by the garden gate gets a new roof, a second window and shelves for the pots before the winter comes."
    visual_open(page, wiki, "main/board", FRONT_PAGE.replace("Old summary.", long))
    box = visual_front_open(page)
    tldr = box.get_by_role("textbox", name="TL;DR")
    expect(tldr).to_have_value(long)
    size = "e => [e.scrollHeight, e.clientHeight, parseFloat(getComputedStyle(e).lineHeight)]"
    scroll, client, line = tldr.evaluate(size)
    assert scroll <= client + 1 and client >= 2 * line, (scroll, client, line)
    # Enter writes it, no line break in it.
    tldr.click()
    page.keyboard.press("Control+End")
    page.keyboard.type(" Soon")
    page.keyboard.press("Enter")
    assert visual_text(page) == FRONT_PAGE.replace("Old summary.", long + " Soon")
    # Line breaks put in (a paste) are spaces; it shrinks to its text.
    tldr = box.get_by_role("textbox", name="TL;DR")
    tldr.click()
    page.keyboard.press("Control+a")
    page.keyboard.insert_text("Short\nand sweet")
    expect(tldr).to_have_value("Short and sweet")
    scroll, client, line = tldr.evaluate(size)
    assert client < 2 * line, (client, line)
    tldr.press("Enter")
    assert visual_text(page) == FRONT_PAGE.replace("Old summary.", "Short and sweet")


# ── Link dialog and completion (js/visual/linkdialog.js, complete.js) ────────

LINKS = "# Notes\n\nSome words here.\n"


def visual_links_open(page, wiki):
    """The notes page in the visual editor, its pages there to be found,
    the caret at the end of its paragraph; the surface is
    window.visualEditorSurface."""
    wiki.write("main/garden-plan", "# Garden plan\n")
    visual_open(page, wiki, "main/notes", LINKS)
    visual_editor_edit(page, "Some words here.", "")


def test_visual_completion_of_a_page_is_a_listbox_and_writes_a_wikilink(page, wiki):
    visual_links_open(page, wiki)
    box = page.get_by_role("textbox", name="Page text")
    page.keyboard.type(" see [[gard")
    options = page.get_by_role("listbox", name="Suggestions").get_by_role("option")
    expect(options.first).to_have_text("main/garden-plan")
    expect(box).to_have_attribute("aria-activedescendant", options.first.get_attribute("id"))
    page.keyboard.press("Enter")
    expect(page.get_by_role("listbox", name="Suggestions")).to_be_hidden()
    expect(box.locator("a.wikilink")).to_have_text("garden-plan")
    assert visual_text(page) == "# Notes\n\nSome words here. see [[garden-plan]]\n"
    # Not in code.
    page.keyboard.type(" ")
    page.keyboard.press("Control+e")
    page.keyboard.type("[[gard")
    page.wait_for_timeout(200)
    expect(page.get_by_role("listbox", name="Suggestions")).to_be_hidden()


def test_visual_completion_of_people_emoji_and_tasks(page, wiki):
    t = page.request.post("/api/tasks", data={"title": "Renew passport"}).json()
    page.route("**/api/mentionable*", lambda r: r.fulfill(json={"names": ["alice", "bob"]}))
    visual_links_open(page, wiki)
    options = page.get_by_role("listbox", name="Suggestions").get_by_role("option")
    page.keyboard.type(" @al")
    expect(options.first).to_have_text("@alice")
    page.keyboard.press("Enter")
    page.keyboard.type("Done :smile")
    expect(options.first).to_contain_text("😄")
    page.keyboard.press("Enter")
    page.keyboard.type(" Note:ab [[task:pass")
    expect(options.first).to_contain_text("Renew passport")
    page.keyboard.press("Tab")
    assert visual_text(page) == (
        f"# Notes\n\nSome words here. @alice Done 😄 Note:ab [[task:{t['id'][:8]}]]\n")


def test_visual_completion_selects_the_first_match_as_the_query_narrows(page, wiki):
    """Typed at a person's pace, each letter narrows the list and selects
    its first match: ":smil" selects 😃, the "e" of ":smile" 😄, which Enter
    puts in. So it does after the arrows moved the selection."""
    visual_links_open(page, wiki)
    box = page.get_by_role("textbox", name="Page text")
    options = page.get_by_role("listbox", name="Suggestions").get_by_role("option")
    selected = page.get_by_role("listbox", name="Suggestions").locator("[aria-selected=true]")
    page.keyboard.type(" :smil", delay=150)
    expect(options.first).to_contain_text("😃")
    expect(selected).to_contain_text("😃")
    page.wait_for_timeout(400)
    page.keyboard.type("e")
    expect(options.first).to_contain_text("😄")
    expect(selected).to_contain_text("😄")
    page.keyboard.press("ArrowDown")
    expect(options.nth(1)).to_have_attribute("aria-selected", "true")
    page.keyboard.type("y", delay=150)   # a letter more and back: the first again
    page.keyboard.press("Backspace")
    expect(selected).to_contain_text("😄")
    page.keyboard.press("Enter")
    assert box.get_attribute("aria-activedescendant") is None
    assert "😄" in visual_text(page)


def test_visual_completion_waits_for_a_composition_to_end(page, wiki):
    # An IME's composition: the list doesn't open while it runs, nor take
    # a key sent as composing (Safari's right after compositionend); at
    # its end it is looked at again.
    wiki.write("main/garden-tools", "# Garden tools\n")
    visual_links_open(page, wiki)
    box = page.get_by_role("textbox", name="Page text")
    listbox = page.get_by_role("listbox", name="Suggestions")
    cdp = page.context.new_cdp_session(page)
    page.keyboard.type(" ")
    cdp.send("Input.imeSetComposition", {"text": "[[gar", "selectionStart": 5, "selectionEnd": 5})
    page.wait_for_timeout(300)
    expect(listbox).to_be_hidden()
    cdp.send("Input.insertText", {"text": "[[gar"})
    expect(listbox.get_by_role("option")).to_have_count(2)
    first = box.get_attribute("aria-activedescendant")
    box.dispatch_event("keydown", {"key": "ArrowDown", "isComposing": True})
    assert box.get_attribute("aria-activedescendant") == first
    box.dispatch_event("keydown", {"key": "Tab", "isComposing": True})
    expect(listbox).to_be_visible()
    cdp.send("Input.imeSetComposition", {"text": "den-p", "selectionStart": 5, "selectionEnd": 5})
    cdp.send("Input.insertText", {"text": "den-p"})
    expect(listbox.get_by_role("option")).to_have_count(1)
    page.keyboard.press("Enter")
    assert visual_text(page) == "# Notes\n\nSome words here. [[garden-plan]]\n"
    # Escape closes it; Enter is then the editor's.
    page.keyboard.type(" [[gard")
    expect(listbox).to_be_visible()
    page.keyboard.press("Escape")
    expect(listbox).to_be_hidden()
    page.keyboard.press("Enter")
    expect(listbox).to_be_hidden()
    expect(box.locator("p")).to_have_count(2)


def test_visual_link_dialog_makes_changes_and_removes_links(page, wiki):
    visual_links_open(page, wiki)
    box = page.get_by_role("textbox", name="Page text")
    page.keyboard.press("Control+k")
    dialog = page.get_by_role("dialog", name="Link")
    field = dialog.get_by_role("combobox", name="Page or web address")
    expect(field).to_be_focused()
    field.press_sequentially("gard")
    option = dialog.get_by_role("listbox", name="Pages").get_by_role("option").first
    expect(option).to_have_text("main/garden-plan")
    expect(field).to_have_attribute("aria-activedescendant", option.get_attribute("id"))
    page.keyboard.press("Enter")
    expect(field).to_have_value("garden-plan")
    expect(dialog.get_by_label("Label (optional)")).to_be_focused()
    page.keyboard.type("Plan")
    page.keyboard.press("Enter")
    expect(dialog).to_be_hidden()
    assert visual_text(page) == "# Notes\n\nSome words here.[[garden-plan|Plan]]\n"
    # A click on the chip opens it: the label taken out.
    box.locator("a.wikilink").click()
    expect(field).to_have_value("garden-plan")
    dialog.get_by_label("Label (optional)").fill("")
    dialog.get_by_role("button", name="Save").click()
    assert visual_text(page) == "# Notes\n\nSome words here.[[garden-plan]]\n"
    # Removed: its words stay.
    box.locator("a.wikilink").click()
    dialog.get_by_role("button", name="Remove link").click()
    expect(box.locator("a.wikilink")).to_have_count(0)
    assert visual_text(page) == "# Notes\n\nSome words here.garden-plan\n"
    # Words selected and a web address: a link on them; Ctrl+K in it changes it.
    box.locator("p", has_text="Some words").dblclick(position={"x": 5, "y": 5})
    page.keyboard.press("Control+k")
    expect(dialog.get_by_label("Label (optional)")).to_have_value("Some")
    field.fill("https://example.org/a b")
    page.keyboard.press("Enter")
    assert visual_text(page) == "# Notes\n\n[Some](https://example.org/a%20b) words here.garden-plan\n"
    page.keyboard.press("ArrowLeft")
    page.keyboard.press("Control+k")
    expect(field).to_have_value("https://example.org/a%20b")
    dialog.get_by_role("button", name="Remove link").click()
    assert visual_text(page) == "# Notes\n\nSome words here.garden-plan\n"


def test_visual_link_dialog_goes_on_to_the_label_with_tab(page, wiki):
    # Past a list long enough to scroll, picking nothing from it.
    for i in range(8):
        wiki.write(f"main/idea-{i}", f"# Idea {i}\n")
    visual_links_open(page, wiki)
    page.keyboard.press("Control+k")
    dialog = page.get_by_role("dialog", name="Link")
    field = dialog.get_by_role("combobox", name="Page or web address")
    expect(field).to_have_attribute("aria-expanded", "false")
    field.press_sequentially("idea")
    expect(dialog.get_by_role("option")).to_have_count(8)
    expect(field).to_have_attribute("aria-expanded", "true")
    page.keyboard.press("Tab")
    expect(field).to_have_value("idea")
    expect(dialog.get_by_label("Label (optional)")).to_be_focused()


def test_visual_link_dialog_lists_no_pages_before_two_letters_while_sharing(page, wiki):
    """Sharing mode: as completion, no page list for one letter; the names
    after @, no content, are listed at once."""
    page.route("**/api/mentionable*", lambda r: r.fulfill(json={"names": ["alice", "bob"]}))
    page.goto("/page/main/index")
    with page.expect_navigation():
        page.keyboard.press("Shift+S")
    expect(page.locator("html.sharing")).to_have_count(1)
    visual_links_open(page, wiki)
    expect(page.locator("html.sharing")).to_have_count(1)
    page.keyboard.type(" @")
    expect(page.get_by_role("listbox", name="Suggestions").get_by_role("option")).to_have_text(["@alice", "@bob"])
    page.keyboard.press("Escape")
    page.keyboard.press("Control+k")
    dialog = page.get_by_role("dialog", name="Link")
    field = dialog.get_by_role("combobox", name="Page or web address")
    field.press_sequentially("g")
    listbox = dialog.get_by_role("listbox", name="Pages")
    page.wait_for_timeout(300)
    expect(listbox.get_by_role("option")).to_have_count(0)
    field.press_sequentially("a")
    expect(listbox.get_by_role("option").first).to_have_text("main/garden-plan")


def test_visual_link_dialog_keeps_a_link_that_is_no_page(page, wiki):
    # A link to a path, an anchor or another scheme stays a link (it isn't
    # a page's name); only safe schemes are made links.
    box = visual_open(page, wiki, "main/notes", "# Notes\n\nSee [intro](/page/main/foo#intro) and [doc](/files/a.pdf).\n")
    dialog = page.get_by_role("dialog", name="Link")
    field = dialog.get_by_role("combobox", name="Page or web address")
    box.locator("a", has_text="intro").click()
    page.keyboard.press("Control+k")
    expect(field).to_have_value("/page/main/foo#intro")
    dialog.get_by_label("Label (optional)").fill("Intro")
    page.keyboard.press("Enter")
    expect(dialog).to_be_hidden()
    box.locator("a", has_text="doc").click()
    page.keyboard.press("Control+k")
    page.keyboard.press("Enter")
    expect(dialog).to_be_hidden()
    assert visual_text(page) == "# Notes\n\nSee [Intro](/page/main/foo#intro) and [doc](/files/a.pdf).\n"
    box.locator("a", has_text="doc").click()
    page.keyboard.press("Control+k")
    field.fill("javascript:alert(1)")
    page.keyboard.press("Enter")
    expect(dialog).to_be_visible()
    assert field.evaluate("f => f.validationMessage") != ""
    page.keyboard.press("Escape")
    expect(dialog).to_be_hidden()
    assert visual_text(page) == "# Notes\n\nSee [Intro](/page/main/foo#intro) and [doc](/files/a.pdf).\n"


def test_visual_link_hrefs_are_written_whole(page, wiki):
    visual_links_open(page, wiki)
    got = page.evaluate("""async () => {
        const url = performance.getEntriesByType('resource').map(e => e.name).find(n => n.includes('/visual/linkdialog.js'));
        const { linkHref } = await import(url);
        return ['https://a.org/x\\\\', 'https://a.org/a b\\t(c)', 'www.x.com/a)', '/page/main/foo#intro', '#top',
                'mailto:a@b.org', 'tel:+123', 'javascript:alert(1)', 'data:text/html,x', 'some page'].map(linkHref);
    }""")
    assert got == ["https://a.org/x%5C", "https://a.org/a%20b%09%28c%29", "https://www.x.com/a%29", "/page/main/foo#intro", "#top",
                   "mailto:a@b.org", "tel:+123", "", "", None]


def test_visual_link_dialog_spares_a_selection_it_cant_link(page, wiki):
    # Across paragraphs, or over a chip: nothing selected is replaced, the
    # link goes at the selection's end.
    wiki.write("main/garden-plan", "# Garden plan\n")
    box = visual_open(page, wiki, "main/notes", "# Notes\n\nOne para.\n\nTwo [[garden-plan]] para.\n")
    dialog = page.get_by_role("dialog", name="Link")
    field = dialog.get_by_role("combobox", name="Page or web address")
    box.locator("p", has_text="One para.").click()
    page.keyboard.press("Home")
    page.keyboard.press("Shift+ArrowDown")
    page.keyboard.press("Shift+End")
    page.keyboard.press("Control+k")
    expect(dialog.get_by_label("Label (optional)")).to_have_value("")
    field.fill("garden-plan")
    dialog.get_by_role("button", name="Insert").click()
    expect(dialog).to_be_hidden()
    assert visual_text(page) == "# Notes\n\nOne para.\n\nTwo [[garden-plan]] para.[[garden-plan]]\n"
    # A page typed with its label after |: one label.
    box.locator("p", has_text="One para.").click()
    page.keyboard.press("End")
    page.keyboard.press("Control+k")
    field.fill("foo|Bar")
    dialog.get_by_role("button", name="Insert").click()
    expect(dialog).to_be_hidden()
    assert visual_text(page).startswith("# Notes\n\nOne para.[[foo|Bar]]\n")


def test_visual_link_dialog_searches_again_when_the_pages_come(page, wiki):
    held = []
    page.route("**/api/pages", lambda r: held.append(r))
    visual_links_open(page, wiki)
    page.keyboard.press("Control+k")
    dialog = page.get_by_role("dialog", name="Link")
    dialog.get_by_role("combobox", name="Page or web address").press_sequentially("gard")
    options = dialog.get_by_role("listbox", name="Pages").get_by_role("option")
    page.wait_for_timeout(200)
    expect(options).to_have_count(0)
    assert held
    held[0].continue_()
    expect(options.first).to_have_text("main/garden-plan")


# ── Uploads, the tick's stamp, Make task, the task list, Enter on a link ─────
# (js/visual/uploads.js, ticks.js, surface.js's taskListTarget; editor.js's
# actions for the visual toolbar.)

VISUAL_STAMP = r" <!--d:\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d by:" + settings.TEST_USER + "-->"


def visual_uploads_caret_end(page, box, para):
    box.locator("p", has_text=para).click()
    page.keyboard.press("End")


def visual_uploads_tick(box, item):
    box.locator("li", has_text=item).locator("input[type=checkbox]").click()


def test_a_tick_in_the_visual_editor_stamps_it_once(page, wiki):
    text = "# Ticks\n\n- [ ] Print the agenda\n- [ ] Book the room\n"
    box = visual_open(page, wiki, "main/ticks", text)
    with page.expect_response("**/api/save/main/ticks"):
        visual_uploads_tick(box, "Print the agenda")
    expect(box.locator(".zv-raw-comment")).to_have_text(re.compile(r"✓ \d{4}-\d\d-\d\d"))
    ticked = visual_text(page)
    assert re.fullmatch(re.escape("# Ticks\n\n- [x] Print the agenda") + VISUAL_STAMP
                        + re.escape("\n- [ ] Book the room\n"), ticked), ticked
    assert wiki.read("main/ticks") == ticked
    # The stamp is the tick's time: written again a second later it is the same.
    page.wait_for_timeout(1100)
    assert visual_text(page) == ticked
    # Unticked, the stamp goes; an undo brings the tick back with its stamp.
    visual_uploads_tick(box, "Print the agenda")
    assert visual_text(page) == text
    page.evaluate("window.visualEditorSurface.editor.commands.undo()")
    assert visual_text(page) == ticked
    page.evaluate("window.visualEditorSurface.editor.commands.undo()")
    assert visual_text(page) == text


def test_a_tick_of_a_task_item_writes_the_d_of_its_t_stamp(page, wiki):
    text = "- [ ] Call Bob <!--t:2026-12-01T09:00:00-->\n"
    box = visual_open(page, wiki, "main/ticks", text)
    visual_uploads_tick(box, "Call Bob")
    assert re.fullmatch(r"- \[x\] Call Bob <!--t:2026-12-01T09:00:00 d:\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d by:" + settings.TEST_USER + r"-->\n",
                        visual_text(page))
    visual_uploads_tick(box, "Call Bob")
    assert visual_text(page) == text


VISUAL_UPLOADS_PASTE = """([name, type]) => {
    const dt = new DataTransfer();
    dt.items.add(new File(['hello'], name, {type}));
    document.activeElement.dispatchEvent(new ClipboardEvent('paste', {clipboardData: dt, bubbles: true, cancelable: true}));
}"""


def test_a_file_pasted_in_the_visual_editor_stands_as_a_chip_until_linked(page, wiki):
    box = visual_open(page, wiki, "main/files", "# Files\n\nSee here\n")
    held = visual_editor_hold(page, "/api/upload")
    visual_uploads_caret_end(page, box, "See here")
    page.keyboard.type(" ")
    page.evaluate(VISUAL_UPLOADS_PASTE, ["notes.txt", "text/plain"])
    expect(box.locator(".zv-uploading")).to_have_text("Uploading notes.txt…")
    # Written meanwhile: no half link.
    assert visual_text(page) == "# Files\n\nSee here\n"
    visual_held_wait(page, held).continue_()
    expect(box.locator(".zv-uploading")).to_have_count(0)
    expect(box.locator("a", has_text="notes.txt")).to_have_count(1)
    assert visual_text(page) == "# Files\n\nSee here [notes.txt](_assets/notes.txt)\n"
    assert (wiki.root / layout.uploads(layout.MAIN, "notes.txt")).read_bytes() == b"hello"


def test_an_image_attached_or_a_file_dropped_in_the_visual_editor_goes_in(page, wiki):
    box = visual_open(page, wiki, "main/files", "# Files\n\nPicture\n")
    visual_uploads_caret_end(page, box, "Picture")
    with page.expect_file_chooser() as chooser:
        page.evaluate("window.visualEditorActions.attach()")
    chooser.value.set_files({"name": "pic.png", "mimeType": "image/png", "buffer": b"\x89PNG\r\n\x1a\n"})
    expect(box.locator(".zv-raw-image")).to_have_count(1)
    assert visual_text(page) == "# Files\n\nPicture![pic.png](_assets/pic.png)\n"
    # Dropped at the heading's end: put where it falls.
    page.locator(".zv-host h1").evaluate("""h => {
      const dt = new DataTransfer();
      dt.items.add(new File(['x'], 'drop.txt', {type: 'text/plain'}));
      const r = h.getBoundingClientRect();
      h.dispatchEvent(new DragEvent('drop', {dataTransfer: dt, clientX: r.left + h.firstChild.textContent.length * 40,
        clientY: r.top + r.height / 2, bubbles: true, cancelable: true}));
    }""")
    expect(box.locator("a", has_text="drop.txt")).to_have_count(1)
    assert visual_text(page).startswith("# Files[drop.txt](_assets/drop.txt)\n")


def test_a_files_name_goes_into_the_visual_editor_as_text(page, wiki):
    """A file's name is its link's text: no link, tag or image of its own."""
    box = visual_open(page, wiki, "main/files", "# Files\n\nSee\n")
    visual_uploads_caret_end(page, box, "See")
    page.evaluate(VISUAL_UPLOADS_PASTE, ["r](https://evil.example/x) <b>[r.txt", "text/plain"])
    expect(box.locator("a")).to_have_count(1)
    expect(box.locator("a")).to_have_text("r (https://evil.example/x) <b> r.txt")
    assert re.fullmatch(r"# Files\n\nSee\[r \(https://evil\.example/x\) &lt;b> r\.txt\]\(_assets/[^()\s]+\)\n",
                        visual_text(page))


def test_a_name_clash_in_the_visual_editor_asks_for_another(page, wiki):
    (wiki.root / layout.uploads()).mkdir(exist_ok=True)
    (wiki.root / layout.uploads(layout.MAIN, "notes.txt")).write_bytes(b"old")
    box = visual_open(page, wiki, "main/files", "# Files\n\nSee\n")
    visual_uploads_caret_end(page, box, "See")
    page.evaluate(VISUAL_UPLOADS_PASTE, ["notes.txt", "text/plain"])
    modal = page.locator("#upload-conflict-modal")
    expect(modal).to_be_visible()
    page.locator("#upload-conflict-name").fill("notes2.txt")
    page.locator("#upload-conflict-confirm").click()
    expect(box.locator("a", has_text="notes2.txt")).to_have_count(1)
    assert visual_text(page) == "# Files\n\nSee[notes2.txt](_assets/notes2.txt)\n"
    assert (wiki.root / layout.uploads(layout.MAIN, "notes.txt")).read_bytes() == b"old"
    # Cancelled: the chip goes, nothing is linked.
    page.evaluate(VISUAL_UPLOADS_PASTE, ["notes.txt", "text/plain"])
    expect(modal).to_be_visible()
    page.locator("#upload-conflict-cancel").click()
    expect(box.locator(".zv-uploading")).to_have_count(0)
    assert visual_text(page) == "# Files\n\nSee[notes2.txt](_assets/notes2.txt)\n"
    # A refusal in plain text, a conflict too, is said as it is, no question.
    said = []
    page.once("dialog", lambda d: (said.append(d.message), d.dismiss()))
    page.route("**/api/upload", lambda route: route.fulfill(status=409, content_type="text/plain; charset=utf-8", body="Nothing was <b>written"))
    with page.expect_event("dialog"):
        page.evaluate(VISUAL_UPLOADS_PASTE, ["notes.txt", "text/plain"])
    expect(box.locator(".zv-uploading")).to_have_count(0)
    expect(modal).to_be_hidden()
    assert said == ["Nothing was <b>written"]
    assert visual_text(page) == "# Files\n\nSee[notes2.txt](_assets/notes2.txt)\n"


def test_make_task_in_the_visual_editor_puts_its_reference_there(page, wiki):
    box = visual_open(page, wiki, "main/notes", "# Notes\n\nAction items:\n\n- Call Bob\n- Buy milk\n")
    page.locator(".tasks-app[data-ready]").wait_for(state="attached")
    box.locator("li", has_text="Call Bob").click()
    page.evaluate("window.visualEditorActions.maketask()")
    modal = page.locator("#task-edit-modal")
    expect(modal).to_be_visible()
    expect(page.locator("#task-edit-title")).to_have_value("Call Bob")
    page.keyboard.press("Enter")
    expect(modal).to_be_hidden()
    expect(page.locator(".task-undo-toast")).to_contain_text("Task “Call Bob” created")
    assert re.fullmatch(r"# Notes\n\nAction items:\n\n- \[\[task:[0-9a-f]{8}\]\]\n- Buy milk\n", visual_text(page))
    expect(box.locator(".zv-raw-task")).to_have_count(1)


def test_make_tasks_lines_keep_the_marks_on_a_chip(page, wiki):
    visual_open(page, wiki, "main/notes", "# Notes\n\n**[[Garden]]** and _[[Shed|the shed]]_ today\n")
    page.evaluate("""() => { const ed = window.visualEditorSurface.editor;
      let at = null; ed.state.doc.descendants((n, pos) => { if (at === null && n.isText && n.text.includes('today')) at = pos; });
      ed.commands.setTextSelection(at); }""")
    assert page.evaluate("window.visualEditorSurface.selectedBlock().lines") == \
        ["**[[Garden]]** and _[[Shed|the shed]]_ today"]


def test_the_task_list_dialog_writes_a_box_in_the_visual_editor(page, wiki):
    box = visual_open(page, wiki, "main/tl", "# Lists\n\nShopping\n")
    visual_uploads_caret_end(page, box, "Shopping")
    page.evaluate("window.visualEditorActions.tasklist()")
    dialog = page.locator("#task-settings-modal-editor")
    expect(dialog).to_be_visible()
    dialog.locator("#task-settings-view-editor").select_option("open")
    dialog.get_by_role("button", name="Insert").click()
    expect(dialog).to_be_hidden()
    expect(box.locator(".zv-block pre")).to_have_text("[[tasks: view=open]]")
    assert visual_text(page) == "# Lists\n\nShopping\n\n[[tasks: view=open]]\n"
    # The box selected: the dialog changes it.
    page.evaluate("window.visualEditorActions.tasklist()")
    expect(dialog.locator(".modal-label")).to_have_text("Change the task list")
    dialog.locator("#task-settings-group-editor").select_option("none")
    dialog.get_by_role("button", name="Change").click()
    expect(dialog).to_be_hidden()
    assert visual_text(page) == "# Lists\n\nShopping\n\n[[tasks: view=open group=none]]\n"


def test_the_task_list_dialog_leaves_a_box_of_lines_whole(page, wiki):
    # A box of more than one line whose first is a task list (a definition
    # list's term here): the dialog changes that line, the others stay.
    text = "# Lists\n\n[[tasks: view=open]]\n: the list of the week\n"
    box = visual_open(page, wiki, "main/tl", text)
    assert page.evaluate("""() => { const ed = window.visualEditorSurface.editor; let at = null;
      ed.state.doc.descendants((n, pos) => { if (at === null && n.type.name === 'blockRaw') at = pos; });
      ed.commands.setNodeSelection(at); return ed.state.selection.node.attrs.src; }""") \
        == "[[tasks: view=open]]\n: the list of the week"
    page.evaluate("window.visualEditorActions.tasklist()")
    dialog = page.locator("#task-settings-modal-editor")
    expect(dialog).to_be_visible()
    dialog.locator("#task-settings-group-editor").select_option("none")
    dialog.get_by_role("button", name=re.compile("^(Insert|Change)$")).click()
    expect(dialog).to_be_hidden()
    assert visual_text(page) == "# Lists\n\n[[tasks: view=open group=none]]\n: the list of the week\n"


def test_enter_on_a_selected_wikilink_in_the_visual_editor_follows_it(page, wiki):
    wiki.write("main/garden", "# Garden\n")
    box = visual_open(page, wiki, "main/links", "# Links\n\nSee [[garden]] now\n")
    visual_uploads_caret_end(page, box, "now")
    page.keyboard.type(" more")   # an edit, saved before it goes
    # The caret after the chip: Enter splits the line, as typing would.
    page.evaluate("""() => { const ed = window.visualEditorSurface.editor;
      let at = null; ed.state.doc.descendants((n, pos) => { if (n.type.name === 'wikilink') at = pos; });
      window.visualUploadsChip = at; ed.commands.setTextSelection(at + 1); }""")
    assert page.evaluate("window.visualEditorSurface.wikilinkAtCaret()") == "garden"
    page.keyboard.press("Enter")
    assert visual_text(page) == "# Links\n\nSee [[garden]]\n\n now more\n"
    page.keyboard.press("Backspace")
    # The chip selected: Enter follows it.
    page.evaluate("window.visualEditorSurface.editor.commands.setNodeSelection(window.visualUploadsChip)")
    page.keyboard.press("Enter")
    page.wait_for_url("**/page/main/garden")
    assert wiki.read("main/links") == "# Links\n\nSee [[garden]] now more\n"


def visual_uploads_held_paste(page, box, para, held):
    """notes.txt pasted at the end of para, its upload held (in held once sent)."""
    visual_uploads_caret_end(page, box, para)
    page.evaluate(VISUAL_UPLOADS_PASTE, ["notes.txt", "text/plain"])
    expect(box.locator(".zv-uploading")).to_have_count(1)
    visual_held_wait(page, held)


def test_the_switch_to_markdown_waits_for_an_upload(page, wiki):
    box = visual_open(page, wiki, "main/files", "# Files\n\nSee here\n")
    held = visual_editor_hold(page, "/api/upload")
    visual_uploads_held_paste(page, box, "See here", held)
    switch_editor(page, "markdown")
    expect(page.locator("#editor-note")).to_have_text("Switching to markdown once the files are uploaded.")
    expect(page.locator("#editor-form[data-surface=visual]")).to_have_count(1)
    held[0].continue_()
    expect(page.locator("#editor-form[data-surface=markdown]")).to_have_count(1)
    assert markdown_field(page).text() == "# Files\n\nSee here[notes.txt](_assets/notes.txt)\n"
    expect(page.locator("#editor-note")).to_be_hidden()


def test_a_save_merged_while_a_file_uploads_keeps_its_place(page, wiki):
    box = visual_open(page, wiki, "main/files", "# Files\n\nSee here\n\nOther\n")
    held = visual_editor_hold(page, "/api/upload")
    visual_uploads_caret_end(page, box, "See here")
    page.keyboard.type(" x")
    visual_uploads_held_paste(page, box, "See here x", held)
    # No question takes the change in before the save (it comes every 2 s,
    # as the save 2 s after the key): the save is what merges it.
    page.route("**/api/page-hash/main/**", lambda route: route.abort())
    wiki.write("main/files", "# Files\n\nSee here\n\nOther changed elsewhere\n")
    with page.expect_response("**/api/save/main/files") as res:
        pass
    assert res.value.json().get("merged")
    expect(box.locator("p", has_text="Other changed elsewhere")).to_have_count(1)
    expect(box.locator(".zv-uploading")).to_have_count(1)
    held[0].continue_()
    expect(box.locator("a", has_text="notes.txt")).to_have_count(1)
    assert visual_text(page) == \
        "# Files\n\nSee here x[notes.txt](_assets/notes.txt)\n\nOther changed elsewhere\n"


def test_an_undo_after_a_slow_upload_leaves_no_chip(page, wiki):
    box = visual_open(page, wiki, "main/files", "# Files\n\nSee here\n")
    held = visual_editor_hold(page, "/api/upload")
    visual_uploads_held_paste(page, box, "See here", held)
    page.wait_for_timeout(800)   # longer than an undo step's grouping
    held[0].continue_()
    expect(box.locator("a", has_text="notes.txt")).to_have_count(1)
    page.evaluate("window.visualEditorSurface.editor.commands.undo()")
    expect(box.locator("a", has_text="notes.txt")).to_have_count(0)
    expect(box.locator(".zv-uploading")).to_have_count(0)
    assert visual_text(page) == "# Files\n\nSee here\n"


def test_done_waits_for_an_upload_in_the_visual_editor(page, wiki):
    box = visual_open(page, wiki, "main/files", "# Files\n\nSee here\n")
    held = visual_editor_hold(page, "/api/upload")
    visual_uploads_held_paste(page, box, "See here", held)
    page.get_by_role("button", name="Done").click()
    expect(page.locator("#editor-note")).to_have_text("Saving once the files are uploaded.")
    held[0].continue_()
    page.wait_for_url("**/page/main/files")
    assert wiki.read("main/files") == "# Files\n\nSee here[notes.txt](_assets/notes.txt)\n"


def test_enter_on_a_wikilink_with_a_text_that_cant_be_written_stays(page, wiki):
    wiki.write("main/garden", "# Garden\n")
    visual_open(page, wiki, "main/links", "# Links\n\nSee [[garden]] now\n")
    visual_editor_text_unwritable(page)
    page.evaluate("""() => { const ed = window.visualEditorSurface.editor;
      let at = null; ed.state.doc.descendants((n, pos) => { if (n.type.name === 'wikilink') at = pos; });
      ed.commands.setNodeSelection(at); ed.view.focus(); }""")
    page.keyboard.press("Enter")
    expect(page.locator("#save-failed")).to_be_visible()
    assert "/edit/main/links" in page.url


def test_the_task_list_dialog_writes_where_the_block_is_now(page, wiki):
    box = visual_open(page, wiki, "main/tl", "# Lists\n\nShopping\n")
    visual_uploads_caret_end(page, box, "Shopping")
    page.evaluate("window.visualEditorActions.tasklist()")
    dialog = page.locator("#task-settings-modal-editor")
    expect(dialog).to_be_visible()
    # The doc changes while the dialog is open (an upload done, a merge).
    page.evaluate("window.visualEditorSurface.editor.commands.insertContentAt(0, '<p>New first</p>')")
    dialog.locator("#task-settings-view-editor").select_option("open")
    dialog.get_by_role("button", name="Insert").click()
    expect(dialog).to_be_hidden()
    assert visual_text(page) == "New first\n\n# Lists\n\nShopping\n\n[[tasks: view=open]]\n"


def test_a_merge_keeps_the_block_typed_in_and_the_caret(page, wiki):
    box = visual_open(page, wiki, "main/files", "# Files\n\nSee here\n\nOther\n")
    visual_uploads_caret_end(page, box, "See here")
    # The caret after " x" is typed, from the text: a caret read after the
    # typing may already be the one a merge left.
    caret = len(" x") + page.evaluate("""() => { let end = null;
      window.visualEditorSurface.editor.state.doc.descendants((n, pos) => { if (n.text === 'See here') end = pos + n.nodeSize; });
      return end; }""")
    # The change comes while the save is on its way, however late that is,
    # and no question takes it in first: the save is what merges it.
    page.route("**/api/page-hash/main/**", lambda route: route.abort())

    def changed_elsewhere(route):
        wiki.write("main/files", "# Files\n\nSee here\n\nOther changed elsewhere\n")
        route.continue_()
    page.route("**/api/save/main/files", changed_elsewhere, times=1)
    with page.expect_response("**/api/save/main/files") as res:
        page.keyboard.type(" x")
    assert res.value.json().get("merged")
    expect(box.locator("p", has_text="Other changed elsewhere")).to_have_count(1)
    assert page.evaluate("window.visualEditorSurface.editor.state.selection.from") == caret
    page.keyboard.type("y")
    assert visual_text(page) == "# Files\n\nSee here xy\n\nOther changed elsewhere\n"


# ── The toolbar and accessibility (js/visual/toolbar.js) ─────────────────────

TOOLBAR_PAGE = ("# Title\n\n"
                "Plain **bold** text\n\n"
                "- one\n- two\n\n"
                "| a | b |\n|---|---|\n| 1 | 2 |\n\n"
                "Last line.\n")

# The surface made with an attach action of a test's: a click counts in
# window.visualToolbarAttached.
VISUAL_TOOLBAR_ATTACH = """
export function visualSurface(host, opts) {
  window.visualToolbarAttached = 0;
  const s = visualSurfaceAsBuilt(host, { ...opts, actions: { ...opts.actions, attach: () => window.visualToolbarAttached++ } });
  window.visualEditorSurface = s;
  return s;
}
"""


# The surface given only the switch among the editor's actions.
VISUAL_TOOLBAR_BARE = """
export function visualSurface(host, opts) {
  const s = visualSurfaceAsBuilt(host, { ...opts, actions: { markdown: opts.actions.markdown } });
  window.visualEditorSurface = s;
  return s;
}
"""


def visual_toolbar_open(page, wiki, text=TOOLBAR_PAGE, wrap=VISUAL_EDITOR_WRAP):
    """The page 'tb' in the visual editor, its surface
    window.visualEditorSurface; returns (toolbar, textbox). In a window
    narrower than 641px (a phone's stays), where the bar has all its buttons in one line
    (scrolling sideways): what it does is the same on a
    wide screen, where a narrower card folds some behind More (the
    visual_wide_open tests)."""
    wiki.write("main/tb", text)
    visual_editor_default(page)
    if page.viewport_size["width"] > 640:
        page.set_viewport_size({"width": 600, "height": 800})
    visual_editor_wrap(page, wrap)
    visual_editor_open(page, "main/tb")
    return page.get_by_role("toolbar", name="Formatting"), page.get_by_role("textbox", name="Page text")


def test_the_toolbars_buttons_follow_the_selection(page, wiki):
    bar, box = visual_toolbar_open(page, wiki)
    bold = bar.get_by_role("button", name="Bold (Ctrl+B)")
    bullets = bar.get_by_role("button", name="Bulleted list")
    # Each drawing is the formatting bar's for its construct, but of what that bar hasn't.
    assert page.evaluate("""() => [...document.querySelectorAll('.zv-toolbar button:has(svg)')].filter(b => b.querySelector('svg').outerHTML
        !== document.querySelector(`#format-bar [title^="${b.title}"] svg`)?.outerHTML).map(b => b.title)""") == [
        "More formatting", "Undo (Ctrl+Z)", "Redo (Ctrl+Shift+Z)"]
    box.locator("strong").click()
    expect(bold).to_have_attribute("aria-pressed", "true")
    expect(bar.get_by_role("button", name="Italic (Ctrl+I)")).to_have_attribute("aria-pressed", "false")
    expect(bullets).to_have_attribute("aria-pressed", "false")
    box.locator("li", has_text="two").click()
    expect(bold).to_have_attribute("aria-pressed", "false")
    expect(bullets).to_have_attribute("aria-pressed", "true")
    expect(bar.get_by_role("button", name="Checklist")).to_have_attribute("aria-pressed", "false")
    # A toggle acts on the selection: the list becomes a numbered one.
    bar.get_by_role("button", name="Numbered list").click()
    expect(box.locator("ol li")).to_have_count(2)
    expect(bar.get_by_role("button", name="Numbered list")).to_have_attribute("aria-pressed", "true")
    assert "1. one\n2. two" in visual_text(page)
    # Undo is there once there is something to undo.
    undo = bar.get_by_role("button", name="Undo (Ctrl+Z)")
    expect(undo).to_be_enabled()
    undo.click()
    assert visual_text(page) == TOOLBAR_PAGE
    expect(bar.get_by_role("button", name="Redo (Ctrl+Shift+Z)")).to_be_enabled()


def test_the_style_menu_names_and_sets_the_blocks_style(page, wiki):
    bar, box = visual_toolbar_open(page, wiki)
    style = bar.get_by_role("button", name=re.compile("^Style"))
    box.locator("h1").click()
    expect(style).to_have_accessible_name("Style: Heading 1")
    box.locator("p", has_text="Plain").click()
    expect(style).to_have_accessible_name("Style: Text")
    style.click()
    menu = page.get_by_role("menu", name="Style")
    expect(menu).to_be_visible()
    expect(menu.get_by_role("menuitemradio", name="Text")).to_have_attribute("aria-checked", "true")
    expect(menu.get_by_role("menuitemradio", name="Text")).to_be_focused()
    menu.get_by_role("menuitemradio", name="Heading 2").click()
    expect(menu).to_be_hidden()
    expect(box.locator("h2")).to_have_text("Plain bold text")
    expect(style).to_have_accessible_name("Style: Heading 2")
    assert "\n## Plain **bold** text\n" in visual_text(page)
    # By keys: Down opens it at the style checked, Down moves, Enter picks.
    style.focus()
    page.keyboard.press("ArrowDown")
    expect(menu.get_by_role("menuitemradio", name="Heading 2")).to_be_focused()
    page.keyboard.press("ArrowDown")
    page.keyboard.press("ArrowDown")
    expect(menu.get_by_role("menuitemradio", name="Quote")).to_be_focused()
    page.keyboard.press("Enter")
    expect(box.locator("blockquote p")).to_have_text("Plain bold text")
    assert "\n> Plain **bold** text\n" in visual_text(page)
    # Esc closes it, back on the button.
    style.focus()
    page.keyboard.press("ArrowDown")
    expect(menu).to_be_visible()
    page.keyboard.press("Escape")
    expect(menu).to_be_hidden()
    expect(style).to_be_focused()
    # Text takes the quote away again; Code makes a code block.
    style.click()
    menu.get_by_role("menuitemradio", name="Text").click()
    expect(box.locator("blockquote")).to_have_count(0)
    assert "\nPlain **bold** text\n" in visual_text(page)
    box.locator("p", has_text="Last line.").click()
    style.click()
    menu.get_by_role("menuitemradio", name="Code").click()
    expect(box.locator("pre", has_text="Last line.")).to_have_count(1)
    expect(style).to_have_accessible_name("Style: Code")


def test_the_table_controls_show_in_a_table_and_merge_none(page, wiki):
    bar, box = visual_toolbar_open(page, wiki)
    controls = bar.get_by_role("group", name="Table")
    insert = bar.get_by_role("button", name="Table", exact=True)
    box.locator("p", has_text="Last line.").click()
    expect(controls).to_be_hidden()
    expect(insert).to_be_visible()
    box.locator("td", has_text="1").click()
    expect(controls).to_be_visible()
    expect(insert).to_be_hidden()
    expect(bar.get_by_role("button", name=re.compile("merge", re.I))).to_have_count(0)
    controls.get_by_role("button", name="Add a row").click()
    expect(box.locator("tr")).to_have_count(3)
    controls.get_by_role("button", name="Add a column").click()
    expect(box.locator("tr").first.locator("th")).to_have_count(3)
    controls.get_by_role("button", name="Delete the column").click()
    controls.get_by_role("button", name="Delete the row").click()
    expect(box.locator("tr")).to_have_count(2)
    expect(box.locator("tr").first.locator("th")).to_have_count(2)
    controls.get_by_role("button", name="Delete the table").click()
    expect(box.locator("table")).to_have_count(0)
    expect(controls).to_be_hidden()
    assert "|" not in visual_text(page)
    # A new table, from a paragraph: with a header row, as markdown needs.
    box.locator("p", has_text="Last line.").click()
    insert.click()
    expect(box.locator("table th")).to_have_count(3)
    expect(controls).to_be_visible()


def test_an_action_not_given_has_no_button_and_one_given_has(page, wiki):
    bar, box = visual_toolbar_open(page, wiki, wrap=VISUAL_TOOLBAR_BARE)
    for name in ("Link (Ctrl+K)", "Attach a file or image", "Make a task from the line or selection",
                 "Task list (embed the tasks)"):
        expect(bar.get_by_role("button", name=name)).to_have_count(0)
    page.goto("/page/main/tb")
    page.unroute(re.compile(r"/js/visual/surface\.js(\?.*)?$"))
    bar, box = visual_toolbar_open(page, wiki, wrap=VISUAL_TOOLBAR_ATTACH)
    bar.get_by_role("button", name="Attach a file or image").click()
    assert page.evaluate("window.visualToolbarAttached") == 1


def test_the_toolbar_has_one_tab_stop_moved_by_the_arrows(page, wiki):
    bar, box = visual_toolbar_open(page, wiki)
    stops = bar.locator("button[tabindex='0']")
    expect(stops).to_have_count(1)
    style = bar.get_by_role("button", name=re.compile("^Style"))
    expect(stops).to_have_accessible_name(re.compile("^Style"))
    # Undo, disabled, is no stop.
    expect(bar.get_by_role("button", name="Undo (Ctrl+Z)")).to_be_disabled()
    style.focus()
    page.keyboard.press("ArrowRight")
    bold = bar.get_by_role("button", name="Bold (Ctrl+B)")
    expect(bold).to_be_focused()
    page.keyboard.press("ArrowLeft")
    expect(style).to_be_focused()
    page.keyboard.press("ArrowLeft")   # round to the last
    expect(bar.get_by_role("button", name="Task list (embed the tasks)")).to_be_focused()
    page.keyboard.press("Home")
    page.keyboard.press("ArrowRight")
    expect(bold).to_be_focused()
    expect(stops).to_have_count(1)
    expect(stops).to_have_accessible_name("Bold (Ctrl+B)")
    # Back into the bar from the text: at the control last used.
    box.locator("h1").click()
    page.keyboard.press("Shift+Tab")
    expect(bold).to_be_focused()


def test_the_textbox_is_labelled_in_the_wikis_language(page, wiki, monkeypatch):
    monkeypatch.setattr(settings, "LOCALE", "de-AT")
    bar, box = visual_toolbar_open(page, wiki, text=TOOLBAR_PAGE + "\nDone <!--d:2026-12-01T10:00:00--> and [[tasks: #x]] inline.\n")
    expect(box).to_have_attribute("spellcheck", "true")
    expect(box).to_have_attribute("autocorrect", "on")
    expect(box).to_have_attribute("autocapitalize", "sentences")
    expect(box).to_have_attribute("lang", "de-AT")
    expect(box).to_have_attribute("aria-multiline", "true")
    expect(box.get_by_role("img", name="Done 2026-12-01")).to_have_count(1)
    expect(box.get_by_role("img", name="Task list, kept as written")).to_have_count(1)


def test_a_ticks_chip_names_who_ticked_unless_its_the_reader(page, wiki):
    text = (TOOLBAR_PAGE + "\n- [x] theirs <!--d:2026-12-01T10:00:00 by:someone-else-->\n"
            "- [x] mine <!--d:2026-12-02T10:00:00 by:" + settings.TEST_USER + "-->\n")
    _, box = visual_toolbar_open(page, wiki, text=text)
    expect(box.get_by_role("img", name="Done 2026-12-01 by someone-else")).to_have_text("✓ 2026-12-01 · someone-else")
    expect(box.get_by_role("img", name="Done 2026-12-02", exact=True)).to_have_text("✓ 2026-12-02")


def test_tab_indents_in_a_list_and_moves_in_a_table_and_esc_tab_leaves(page, wiki):
    bar, box = visual_toolbar_open(page, wiki)
    box.locator("li", has_text="two").click()
    page.keyboard.press("End")
    page.keyboard.press("Tab")
    assert re.search(r"- one\n +- two", visual_text(page)), visual_text(page)
    page.keyboard.press("Shift+Tab")
    assert "- one\n- two" in visual_text(page)
    box.locator("td", has_text="1").click()
    page.keyboard.press("Tab")
    assert page.evaluate("getSelection().anchorNode.parentElement.closest('td, th').textContent") == "2"
    # Esc, then Tab: out of the editor, the list as it was.
    box.locator("li", has_text="two").click()
    page.keyboard.press("Escape")
    page.keyboard.press("Tab")
    expect(box).not_to_be_focused()
    assert visual_text(page) == TOOLBAR_PAGE
    # Esc and another key between: Tab is the editor's again.
    box.locator("li", has_text="two").click()
    page.keyboard.press("Escape")
    page.keyboard.press("End")
    page.keyboard.press("Tab")
    expect(box).to_be_focused()
    assert re.search(r"- one\n +- two", visual_text(page))


def test_on_a_phone_the_toolbar_shows_where_it_scrolls(new_page, wiki):
    """The phone's toolbar, wider than the screen, shows where it scrolls as
    the formatting bar does (js/scrollhint.js): an arrow over each edge with
    buttons beyond it, a tap scrolling the bar, the text keeping the focus."""
    page = new_page(**TOUCH_PHONE)
    bar, box = visual_toolbar_open(page, wiki)
    box.locator("p").first.click()
    hint_scrolls(page, ".zv-toolbar", box)
    # In markdown the toolbar's arrows go with it, the formatting bar's show.
    switch_editor(page, "markdown")
    expect(page.locator(".scroll-hint-start:has(+ .zv-toolbar):visible, .zv-toolbar + .scroll-hint-end:visible")).to_have_count(0)
    expect(page.locator("#format-bar + .scroll-hint-end")).to_be_visible()


def test_on_a_phone_the_bars_stick_to_the_windows_top(new_page, wiki):
    """A phone's toolbar is alone in the editor's bar, from side to side, in
    one line that scrolls sideways; Done (a check mark) and ⋯ are in the top
    bar's row above it, where the bell and the menu's button are otherwise.
    Both rows stay where they are while the text scrolls, and go as far down
    as a keyboard moved what is seen of a page it doesn't resize."""
    page = new_page(**TOUCH_PHONE)
    bar, box = visual_toolbar_open(page, wiki, TOOLBAR_PAGE + "\nline\n" * 60)
    band, top = page.locator(".edit-bar"), page.locator(".top-bar")
    done, more = band.get_by_role("button", name="Done"), band.locator(".page-menu-btn")
    expect(band.locator(".zv-toolbar")).to_have_count(1)
    expect(page.locator(".top-updates, .top-user")).to_have_count(2)
    for gone in page.locator(".top-updates, .top-user").all():
        expect(gone).to_be_hidden()
    expect(done.locator("svg")).to_be_visible()
    expect(done.locator(".btn-word")).to_be_hidden()
    assert box_of(done)["width"] == box_of(more)["width"] == 44, (box_of(done), box_of(more))
    rest = {"top": box_of(top), "band": box_of(band), "done": box_of(done)}
    for b in (done, more):
        at = box_of(b)
        assert rest["top"]["y"] <= at["y"] and at["y"] + at["height"] <= rest["top"]["y"] + rest["top"]["height"], (at, rest)
        assert at["x"] + at["width"] <= PHONE["width"] - 12, at
    crumb = box_of(page.locator(".top-bar > .breadcrumb"))
    assert crumb["x"] + crumb["width"] <= rest["done"]["x"], (crumb, rest)
    # They take the tap (nothing of the top bar lies over them).
    hit = "b => { const r = b.getBoundingClientRect(); return b.contains(document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2)); }"
    assert done.evaluate(hit) and more.evaluate(hit)
    assert abs(rest["band"]["y"] - (rest["top"]["y"] + rest["top"]["height"])) <= 1, rest
    assert rest["band"]["y"] + rest["band"]["height"] <= box_of(box)["y"], (rest, box_of(box))
    assert rest["band"]["x"] == 0 and rest["band"]["width"] == PHONE["width"], rest
    assert abs(box_of(bar)["x"] + box_of(bar)["width"] - (PHONE["width"] - 16)) <= 1, box_of(bar)
    assert bar.evaluate("b => b.scrollWidth > b.clientWidth")
    expect(bar).to_have_css("overflow-x", "auto")
    assert page.evaluate("document.documentElement.scrollWidth") == PHONE["width"]
    # The style menu opens right under its button.
    style = bar.get_by_role("button", name="Style")
    style.click()
    menu = page.locator(".zv-style-menu")
    expect(menu).to_be_visible()
    assert abs(box_of(menu)["y"] - (box_of(style)["y"] + box_of(style)["height"])) <= 8, (box_of(menu), box_of(style))
    page.keyboard.press("Escape")
    expect(menu).to_be_hidden()
    def places():
        return {"top": box_of(top)["y"], "band": box_of(band)["y"], "done": box_of(done)["y"]}
    at_rest = places()
    # Scrolled: nothing of it has moved.
    page.evaluate("scrollTo(0, 500)")
    wait_until(page, lambda: page.evaluate("scrollY") > 300)
    assert places() == at_rest, (places(), at_rest)
    assert done.evaluate(hit) and more.evaluate(hit)
    # A keyboard that moved what is seen 120px down the page: both rows with it.
    shift = '''n => {
        const vv = window.visualViewport;
        if (n === null) delete vv.offsetTop;
        else Object.defineProperty(vv, 'offsetTop', { configurable: true, get: () => n });
        vv.dispatchEvent(new Event('scroll'));
    }'''
    page.evaluate(shift, 120)
    wait_until(page, lambda: box_of(top)["y"] == 120)
    assert places() == {k: v - at_rest["top"] + 120 for k, v in at_rest.items()}, places()
    page.evaluate(shift, None)
    wait_until(page, lambda: places() == at_rest)


# A window whose card has no room for all the toolbar's buttons.
NARROW_CARD = 660


def visual_wide_open(new_page, wiki, width):
    """The page 'tb' (its title in place) in the visual editor in a window
    width wide; returns (page, toolbar, textbox)."""
    wiki.write("main/tb", TOOLBAR_PAGE + "\nline\n" * 40)
    page = new_page(viewport={"width": width, "height": 800})
    visual_editor_default(page)
    visual_editor_open(page, "main/tb")
    return page, page.get_by_role("toolbar", name="Formatting"), page.get_by_role("textbox", name="Page text")


def test_the_toolbar_is_in_the_editors_bar_on_a_wide_screen(new_page, wiki):
    """On a wide screen the toolbar is in the editor's bar, the card's
    first row, before Done and ⋯ and clear of them, the title under it;
    the bar stays where it is while the page scrolls, Done with it; its
    buttons act on the text's selection. In markdown the toolbar is hidden, the formatting bar in its place."""
    page, bar, box = visual_wide_open(new_page, wiki, 1440)
    expect(page.locator(".edit-bar > .zv-toolbar")).to_have_count(1)
    expect(page.locator(".zv-wrap > .zv-toolbar")).to_have_count(0)
    expect(bar.get_by_role("button", name="More formatting")).to_be_hidden()
    task_list = bar.get_by_role("button", name="Task list (embed the tasks)")
    expect(task_list).to_be_visible()
    band = page.locator(".edit-bar")
    at, actions = box_of(band), box_of(page.locator(".page-header-actions"))
    title, top = box_of(box.locator("h1")), box_of(page.locator(".top-bar"))
    assert at["y"] >= top["y"] + top["height"], (at, top)
    assert at["y"] <= actions["y"] and actions["y"] + actions["height"] <= at["y"] + at["height"], (at, actions)
    assert box_of(task_list)["x"] + box_of(task_list)["width"] <= actions["x"], "clear of Done and ⋯"
    assert title["y"] >= at["y"] + at["height"], (title, at)
    # A word selected in the text, Bold in the bar: it is bold.
    box.locator("p", has_text="Plain").dblclick(position={"x": 5, "y": 5})
    bar.get_by_role("button", name="Bold (Ctrl+B)").click()
    expect(box.locator("p", has_text="Plain").locator("strong")).to_have_count(2)
    # Scrolled: where it was, and the top bar too.
    page.mouse.wheel(0, 700)
    wait_until(page, lambda: page.evaluate("scrollY") > 300)
    assert box_of(band) == at and box_of(page.locator(".top-bar")) == top, (box_of(band), at)
    done = box_of(page.get_by_role("button", name="Done", exact=True))
    assert box_of(band)["y"] <= done["y"] and done["y"] + done["height"] <= box_of(band)["y"] + box_of(band)["height"], "Done stays in the bar"
    switch_editor(page, "markdown")
    expect(page.locator(".zv-toolbar")).to_be_hidden()
    expect(page.locator(".edit-bar > #format-bar")).to_be_visible()
    switch_editor(page, "visual")
    expect(page.locator(".zv-toolbar")).to_be_visible()


def test_the_toolbar_folds_behind_more_where_the_card_is_narrow(new_page, wiki):
    """Where the card has no room for all the buttons, the lists, the
    table, undo and redo and the editor's own fold behind More: a panel
    under it, its buttons acting on the selection; Esc closes it. Wider,
    they are back in the bar."""
    page, bar, box = visual_wide_open(new_page, wiki, NARROW_CARD)
    more = bar.get_by_role("button", name="More formatting")
    bullets = bar.get_by_role("button", name="Bulleted list")
    expect(more).to_be_visible()
    expect(bullets).to_be_hidden()
    assert box_of(more)["x"] + box_of(more)["width"] <= box_of(page.locator(".page-header-actions"))["x"]
    box.locator("p", has_text="Last line.").click()
    more.click()
    expect(more).to_have_attribute("aria-expanded", "true")
    expect(bullets).to_be_visible()
    expect(bullets).to_be_focused()
    bullets.click()
    expect(box.locator("ul li", has_text="Last line.")).to_have_count(1)
    expect(bullets).to_be_hidden()
    more.click()
    page.keyboard.press("Escape")
    expect(bullets).to_be_hidden()
    expect(more).to_be_focused()
    page.set_viewport_size({"width": 1440, "height": 800})
    expect(more).to_be_hidden()
    expect(bullets).to_be_visible()


def test_the_toolbar_sticks_and_keeps_the_rail_and_the_caret_clear(new_page, wiki):
    """While editing, the site's top bar and the editor's bar stay where
    they are when the text scrolls, the card's top edge in sight; the Links
    column sticks below the top bar, and the line typed on, scrolled to,
    stops below the toolbar, never under it."""
    wiki.write("main/tb-friend", "# Friend\n\nSee [[tb]].\n")
    page, bar, box = visual_wide_open(new_page, wiki, 1440)
    top = page.locator(".top-bar")
    row0, at0 = box_of(top), box_of(page.locator(".edit-bar"))
    page.mouse.wheel(0, 900)
    wait_until(page, lambda: page.evaluate("scrollY") > 600)
    row, at = box_of(top), box_of(bar)
    assert row == row0 and box_of(page.locator(".edit-bar")) == at0, (row, row0, at0)
    # The card's top edge, drawn by the bar now: its ring above the bar, the
    # page's colour over the gap between it and the top bar.
    ring = page.locator(".edit-bar").evaluate("""el => { const b = getComputedStyle(el, '::after'), a = getComputedStyle(el, '::before');
        return [b.borderTopWidth, b.borderTopColor, getComputedStyle(el.closest('.page-col')).borderTopColor, a.backgroundColor, getComputedStyle(document.body).backgroundColor]; }""")
    assert ring[0] == "2px" and ring[1] == ring[2] and ring[3] == ring[4], ring
    assert at0["y"] == row["y"] + row["height"] + 8 + 2, (at0, row)
    # A click on either cover stays out of the text scrolled under it.
    x = at["x"] + at["width"] / 2
    for y in (row["y"] / 2, row["y"] + row["height"] + 4):
        hit = page.evaluate("([x, y]) => { const el = document.elementFromPoint(x, y); return [el.className, !!el.closest('.ProseMirror')]; }", [x, y])
        assert hit[1] is False, (y, hit)
    rail = box_of(page.locator(".rail"))
    assert rail["y"] >= row["y"] + row["height"], (rail, row)
    # The caret on a line just above the toolbar's bottom, under it: a
    # letter typed scrolls it out from under the bar.
    line = box.locator("p", has_text=re.compile("^line$")).nth(20).element_handle()
    line.click()
    top_of = lambda: line.evaluate("el => el.getBoundingClientRect().top")
    page.evaluate("y => window.scrollBy(0, y)", top_of() - (at["y"] + at["height"]) + 12)
    wait_until(page, lambda: top_of() < at["y"] + at["height"])
    page.keyboard.type("x")
    wait_until(page, lambda: line.text_content() == "linex")
    assert top_of() >= at["y"] + at["height"], (top_of(), at)


def test_the_more_formatting_panel_follows_and_keeps_the_focus(new_page, wiki):
    """More formatting (not the page's More actions): its panel stays
    under it while the page scrolls the bar to the top bar's bottom; a
    resize that folds the bar anew gives the focus in the panel back to
    More formatting, never to a hidden button."""
    page, bar, box = visual_wide_open(new_page, wiki, NARROW_CARD)
    more = bar.get_by_role("button", name="More formatting")
    panel = page.get_by_role("group", name="More formatting")
    box.locator("p", has_text="Last line.").click()
    page.evaluate("window.scrollTo(0, 0)")
    more.click()
    expect(panel).to_be_visible()
    page.evaluate("window.scrollBy(0, 40)")
    wait_until(page, lambda: page.evaluate("scrollY") >= 40)
    wait_until(page, lambda: abs(box_of(panel)["y"] - (box_of(more)["y"] + box_of(more)["height"] + 4)) <= 1)
    expect(bar.get_by_role("button", name="Bulleted list")).to_be_focused()
    page.set_viewport_size({"width": 645, "height": 800})   # a narrower card: folded anew
    expect(more).to_be_focused()
    expect(more).to_have_attribute("aria-expanded", "false")


# ── What the toolbar refuses: a command that can't keep a block's source ─────

def visual_toolbar_menu(page, bar):
    """Opens the style menu; returns it."""
    bar.get_by_role("button", name=re.compile("^Style")).click()
    menu = page.get_by_role("menu", name="Style")
    expect(menu).to_be_visible()
    return menu


def test_code_is_refused_where_a_block_holds_chips(page, wiki):
    text = "Para with [[Home]] and <b>x</b> $x$.\n\nPlain line.\n"
    bar, box = visual_toolbar_open(page, wiki, text=text)
    box.locator("p", has_text="Para with").click()
    menu = visual_toolbar_menu(page, bar)
    expect(menu.get_by_role("menuitemradio", name="Code")).to_be_disabled()
    expect(menu.get_by_role("menuitemradio", name="Heading 2")).to_be_enabled()
    page.keyboard.press("Escape")
    assert visual_text(page) == text
    # Nor by its shortcut, which the menu can't grey out.
    box.locator("p", has_text="Para with").click()
    page.keyboard.press("Control+Alt+c")
    assert visual_text(page) == text, "the code block's shortcut"
    box.locator("p", has_text="Plain line.").click()
    menu = visual_toolbar_menu(page, bar)
    expect(menu.get_by_role("menuitemradio", name="Code")).to_be_enabled()


def test_a_table_cell_takes_no_block_style_nor_list(page, wiki):
    bar, box = visual_toolbar_open(page, wiki)
    box.locator("td", has_text="1").click()
    menu = visual_toolbar_menu(page, bar)
    for name in ("Heading 1", "Heading 2", "Heading 3", "Quote", "Code"):
        expect(menu.get_by_role("menuitemradio", name=name)).to_be_disabled()
    expect(menu.get_by_role("menuitemradio", name="Text")).to_be_enabled()
    page.keyboard.press("Escape")
    for name in ("Bulleted list", "Numbered list", "Checklist"):
        expect(bar.get_by_role("button", name=name)).to_be_disabled()
    box.locator("li", has_text="two").click()
    expect(bar.get_by_role("button", name="Numbered list")).to_be_enabled()


def test_a_task_item_keeps_its_box_heading_and_quote_refused(page, wiki):
    text = "- [x] one\n- [ ] two <!--d:2026-12-01-->\n"
    bar, box = visual_toolbar_open(page, wiki, text=text)
    box.locator("li", has_text="two").click()
    menu = visual_toolbar_menu(page, bar)
    for name in ("Heading 1", "Heading 2", "Heading 3", "Quote", "Code"):
        expect(menu.get_by_role("menuitemradio", name=name)).to_be_disabled()
    page.keyboard.press("Escape")
    assert visual_text(page) == text


def test_the_frontmatter_is_never_quoted(page, wiki):
    text = "---\ntags: [a]\n---\n\nHello\n\nWorld\n"
    bar, box = visual_toolbar_open(page, wiki, text=text)
    box.locator("p", has_text="Hello").click()
    page.keyboard.press("Control+a")
    menu = visual_toolbar_menu(page, bar)
    expect(menu.get_by_role("menuitemradio", name="Quote")).to_be_disabled()
    page.keyboard.press("Escape")
    # Nor by any other way: the frontmatter box stays the page's first block, at the top.
    page.evaluate("window.visualEditorSurface.editor.chain().selectAll().wrapIn('blockquote').run()")
    assert visual_text(page) == text


def test_tab_in_the_style_menu_goes_on(page, wiki):
    bar, box = visual_toolbar_open(page, wiki)
    box.locator("h1").click()
    menu = visual_toolbar_menu(page, bar)
    page.keyboard.press("Tab")
    expect(menu).to_be_hidden()
    expect(box).to_be_focused()


def test_deleting_the_header_row_makes_the_next_the_header(page, wiki):
    bar, box = visual_toolbar_open(page, wiki)
    box.locator("th", has_text="a").click()
    bar.get_by_role("group", name="Table").get_by_role("button", name="Delete the row").click()
    expect(box.locator("tr")).to_have_count(1)
    expect(box.locator("th")).to_have_text(["1", "2"])
    assert re.search(r"\| *1 *\| *2 *\|\n\|[ -]*\|[ -]*\|", visual_text(page)), visual_text(page)


def test_a_chips_label_says_what_it_holds(page, wiki):
    text = "A ![a cat](a.png) and note[^1] and $x^2$.\n\n[^1]: The note.\n\n[[tasks: #x]]\n"
    bar, box = visual_toolbar_open(page, wiki, text=text)
    expect(box.get_by_role("img", name="Image: a cat, kept as written")).to_have_count(1)
    expect(box.get_by_role("img", name="Footnote 1, kept as written")).to_have_count(1)
    expect(box.get_by_role("img", name="Math: $x^2$, kept as written")).to_have_count(1)
    expect(box.get_by_role("group", name="Task list, kept as written")).to_have_count(1)
