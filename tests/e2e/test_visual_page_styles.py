"""The visual editor shows a page's text as the page view does
(docs/spec/editor.md, The visual surface): the editable element is a
.page-content, so the page's content rules set its blocks. The test opens a
page in the view and in the visual editor and compares, block by block,
where each block's left edge is (from its column's edge, and in the
window: the editor is in the view's frame), its width, font size, line
height and height, and the step from one block's top to the next's.
Absolute tops are compared on a page with its title in place, the line
of who sees it and its meta row (the last tests)."""

import re

import pytest
from conftest import SCREENSHOT_DIR, TOUCH_PHONE, box_of, still
from editor_driver import markdown_field, switch_editor
from playwright.sync_api import expect

from test_spaces import make_garden
from test_visual_editor import visual_editor_default, visual_editor_open
from tests import layout, settings

# Two widths: with the side columns (the view's column 46rem) and without
# them (main's 800px less its padding). Tall, so the screenshot holds the
# whole page.
WIDTHS = [1400, 1000]

STYLES_PAGE = """# Styles page

A paragraph with **bold**, *emphasis* and `inline code`, long enough to wrap onto a second line in a column of the page's reading width, and a third.

A second paragraph.

## Lists

- one
- two
  - nested a
  - nested b
- three

1. first
2. second

- loose one

- loose two

- plain parent
  - [ ] a task under a plain item
- [ ] a parent task
  - [x] a nested task

## Tasks

- [x] **A. Secrets** (`ux-secrets`, landed 2026-12-13, after 3 review rounds: the values never reach the page or the log, and the long line wraps onto the next): values go to podman through its environment (`--env KEY`).
- [ ] **C. Config** (`ux-explain`): settings. 1 review.

## Open

- [x] Whole-range security review: no high or medium findings.

- Rotate the tokens (shown by `--dry-run`).

- Decided: no Go port for now.

### Code

```
def f():
    return 1
```

> A quote that says something.

#### Table

| Name | Value |
|------|-------|
| one | 1 |
| two | 2 |

---

> [!NOTE]
> A callout's text.

The last paragraph.
"""

# The blocks compared, in document order, the same list on both sides. A
# paragraph inside a list item, quote, cell or callout is its container's
# text, measured with it: the view writes a tight list's item without one.
# The frontmatter's form (.zv-box-frontmatter) is the editor's own and
# isn't a block of the view; a callout is compared by its .markdown-alert,
# not by the box the editor keeps it in. The view's title is in the page's
# header and a ## in a .section-header (with the edit and fold buttons): the
# header and that wrapper carry the heading's rule and margins, so their
# boxes stand for the heading's, its font is the heading's.
VISUAL_STYLES_JS = """([rootSel, titleSel]) => {
  const root = document.querySelector(rootSel);
  const cs = getComputedStyle(root);
  const origin = root.getBoundingClientRect().left + root.clientLeft + parseFloat(cs.paddingLeft);
  const inner = 'li, blockquote, td, th, .markdown-alert';
  const blocks = [...root.querySelectorAll('h1, h2, h3, h4, p, li, pre, blockquote, table, hr, .markdown-alert')]
    .filter(el => !el.closest('.zv-box-frontmatter'))
    .filter(el => !el.parentElement.closest(el.matches('li') ? 'blockquote, td, th, .markdown-alert' : inner));
  if (titleSel) blocks.unshift(document.querySelector(titleSel));
  return blocks.map(el => {
    const box = el.closest('.page-header, .section-header-h2') || el;
    const r = box.getBoundingClientRect(), s = getComputedStyle(el);
    return { name: el.tagName.toLowerCase() + ' ' + el.textContent.trim().slice(0, 24),
      left: r.left - origin, x: r.left, width: r.width, top: r.top, height: r.height,
      fontSize: parseFloat(s.fontSize), lineHeight: parseFloat(s.lineHeight),
      marker: el.matches('li') ? s.listStyleType : '',
      accent: (box => box ? getComputedStyle(box).accentColor : '')(
        el.querySelector(':scope > input, :scope > p > input, :scope > label > input')) };
  });
}"""


def visual_styles_measure(page, root, title=None):
    still(page)
    return page.evaluate(VISUAL_STYLES_JS, [root, title])


def visual_styles_diffs(view, edit, tol=2):
    """Each way the editor's blocks differ from the view's, one line each.
    Not compared: a ###'s width (fit to its text, which in the view holds
    the copy-link and fold buttons), the title's height (the view's header
    is as tall as its Edit button needs) and the step from the title to the
    first block (the view's row of when it changed sits between)."""
    out = []
    if [v["name"][:2] for v in view] != [e["name"][:2] for e in edit]:
        return [f"blocks differ: view {[v['name'] for v in view]}\n edit {[e['name'] for e in edit]}"]
    for i, (v, e) in enumerate(zip(view, edit)):
        for k in ("left", "x", "width", "height", "fontSize", "lineHeight"):
            if (k == "width" and v["name"].startswith("h3")) or (k == "height" and i == 0):
                continue
            if abs(v[k] - e[k]) > (tol if k in ("left", "x", "width", "height") else .5):
                out.append(f"{v['name']!r}: {k} view {v[k]:.1f}, editor {e[k]:.1f}")
        for k in ("marker", "accent"):  # a task item's: no bullet, the box in the wiki's accent
            if v[k] != e[k]:
                out.append(f"{v['name']!r}: {k} view {v[k]!r}, editor {e[k]!r}")
        if 0 < i < len(view) - 1:
            gv, ge = view[i + 1]["top"] - v["top"], edit[i + 1]["top"] - e["top"]
            if abs(gv - ge) > tol:
                out.append(f"{v['name']!r} to {view[i + 1]['name']!r}: step view {gv:.1f}, editor {ge:.1f}")
    return out


# With frontmatter, the editor's form comes before the title (left out of
# the comparison); the title is still set as the page's header shows it.
@pytest.mark.parametrize("width", WIDTHS)
@pytest.mark.parametrize("front", ["", "---\ntags: [style]\n---\n"], ids=["plain", "frontmatter"])
def test_the_visual_editor_sets_a_pages_blocks_as_the_view_does(new_page, wiki, front, width):
    wiki.write("main/styles", front + STYLES_PAGE)
    page = new_page(viewport={"width": width, "height": 1800})
    shot = f"{width}{front and '-front'}"
    page.goto("/page/main/styles")
    expect(page.locator("article.page-content")).to_be_visible()
    view = visual_styles_measure(page, "article.page-content", ".page-header h1")
    page.screenshot(path=str(SCREENSHOT_DIR / f"visual-styles-view-{shot}.png"), full_page=True)

    visual_editor_default(page)
    visual_editor_open(page, "main/styles")
    expect(page.locator(".zv-host .ProseMirror h1")).to_have_text("Styles page")
    edit = visual_styles_measure(page, ".zv-host .ProseMirror")
    page.screenshot(path=str(SCREENSHOT_DIR / f"visual-styles-edit-{shot}.png"), full_page=True)

    diffs = visual_styles_diffs(view, edit)
    assert not diffs, "the visual editor's blocks differ from the view's:\n" + "\n".join(diffs)


def test_the_visual_editors_text_is_where_a_phones_view_has_it_at_16px(new_page, wiki):
    """On a phone the text has the box's whole width, where the view has
    its article's, at 16px (smaller, iOS would zoom in on a tap)."""
    wiki.write("main/styles", STYLES_PAGE)
    page = new_page(**TOUCH_PHONE)
    page.goto("/page/main/styles")
    still(page)
    view = page.evaluate("() => document.querySelector('article.page-content > p').getBoundingClientRect().toJSON()")
    visual_editor_default(page)
    visual_editor_open(page, "main/styles")
    expect(page.locator(".zv-host .ProseMirror h1")).to_have_text("Styles page")
    still(page)
    host, text, size = page.evaluate("""() => {
      const host = document.querySelector('.zv-host'), p = host.querySelector('.ProseMirror > p');
      return [host.getBoundingClientRect().toJSON(), p.getBoundingClientRect().toJSON(), getComputedStyle(p).fontSize];
    }""")
    assert abs(host["width"] - text["width"]) <= 1, (host, text)
    assert abs(text["left"] - view["left"]) <= 1 and abs(text["width"] - view["width"]) <= 1, (view, text)
    assert size == "16px"
    page.screenshot(path=str(SCREENSHOT_DIR / "visual-styles-edit-phone.png"))


# A page with its title (35 characters, two lines on a phone), above it the
# file row (who sees it, a private page; when it changed) and under it a
# meta row (its tags, with frontmatter).
FRAME_PAGE = "# The garden shed and its winter plan\n\nThe first paragraph.\n\n## Later\n\nMore.\n"
FRAME_FRONT = "---\ntags: [garden, plans]\n---\n"
FRAME_SLUG = layout.own("tester", "shed")

FRAME_JS = """(edit) => {
  const box = sel => { const el = document.querySelector(sel); if (!el) return null;
    const r = el.getBoundingClientRect(); return { x: r.x, y: r.y, width: r.width, height: r.height }; };
  const root = edit ? '.zv-host .ProseMirror' : 'article.page-content';
  return { title: box(edit ? root + ' > h1' : '.page-header'), meta: box('.page-meta-wrapper'), file: box('.page-file-row'),
    seen: box('.page-file-row > .page-seen'), first: box(root + ' > p'), frameH1: !!document.querySelector('.page-header h1'),
    front: box('.zv-box-frontmatter'), actions: box('.page-header-actions'), card: box('.page-col'),
    bar: box('.edit-bar'), tools: box('.edit-bar > .zv-toolbar'),
    barGap: edit ? parseFloat(getComputedStyle(document.querySelector('.edit-bar')).marginBottom) : 0 };
}"""


def bar_row(view, edit):
    """How much lower than the view the editor has what follows the file
    row: the view's row is at the card's top edge (a phone: the column's
    top), the editor's close under its bar; the view's may take a line
    more on a phone (Commit, which the editor's doesn't have)."""
    under = edit["file"]["y"] - (edit["bar"]["y"] + edit["bar"]["height"])
    assert 0 <= under <= edit["barGap"], ("the file row is close under the bar", edit["file"], edit["bar"])
    end = lambda f: f["file"]["y"] + f["file"]["height"]
    return end(edit) - end(view)


@pytest.mark.parametrize("front", ["", FRAME_FRONT], ids=["plain", "frontmatter"])
@pytest.mark.parametrize("device", ["desktop", "phone"])
def test_the_visual_editor_keeps_the_title_and_text_where_the_view_has_them(new_page, wiki, device, front):
    """Edit makes the text editable and moves nothing but by the editor's
    bar: the title is the editor's first H1, in the view's title's box
    (the view's header, with the rule under it); the page's file row,
    which starts with who sees it, read-only and outside the editable
    text, above it; the first paragraph where the view has it, less the
    view's row of tags, which the editor's box has. The
    editor's bar comes first, the toolbar, Done and ⋯ in it, and all of it
    is lower by what the bar takes: on a wide screen the bar is the card's
    top edge, on a phone it reaches the screen's sides. With frontmatter
    its box comes next, closed: a line under the bar, and all of it is as
    much lower."""
    wiki.write(FRAME_SLUG, front + FRAME_PAGE)
    page = new_page(**({"viewport": {"width": 1440, "height": 900}} if device == "desktop" else TOUCH_PHONE))
    page.goto("/page/" + FRAME_SLUG)
    still(page)
    view = page.evaluate(FRAME_JS, False)
    page.screenshot(path=str(SCREENSHOT_DIR / f"visual-frame-view-{device}{front and '-front'}.png"))
    visual_editor_default(page)
    visual_editor_open(page, FRAME_SLUG)
    expect(page.locator(".zv-host .ProseMirror > h1")).to_have_text("The garden shed and its winter plan")
    still(page)
    edit = page.evaluate(FRAME_JS, True)
    page.screenshot(path=str(SCREENSHOT_DIR / f"visual-frame-edit-{device}{front and '-front'}.png"))
    assert not edit["frameH1"], "the frame keeps its h1 while the title is the text's"
    shift = edit["title"]["y"] - view["title"]["y"]
    row = bar_row(view, edit)
    assert bool(front) == bool(edit["front"]) == (shift > row + 1), (front, edit["front"], shift, row)
    assert shift >= row - 1, (shift, row)
    bar, actions, tools, card = edit["bar"], edit["actions"], edit["tools"], edit["card"]
    if device == "desktop":
        # The card's top edge, inside its ring (border and shadow, 1px each), from side to side.
        assert abs(bar["y"] - (card["y"] + 2)) <= 1 and abs(bar["x"] - (card["x"] + 2)) <= 1, (bar, card)
        assert abs(bar["x"] + bar["width"] - (card["x"] + card["width"] - 2)) <= 1, (bar, card)
        assert bar["y"] <= actions["y"] and actions["y"] + actions["height"] <= bar["y"] + bar["height"], (bar, actions)
        assert tools and tools["x"] + tools["width"] <= actions["x"], "the toolbar is in the bar, before Done and ⋯"
    else:
        # A phone: the toolbar alone in the bar, from side to side; Done and ⋯ in the top bar's row above it.
        assert bar["x"] == 0 and bar["width"] == 390, bar
        assert tools and bar["y"] <= tools["y"] and tools["y"] + tools["height"] <= bar["y"] + bar["height"], (bar, tools)
        assert actions["y"] + actions["height"] <= bar["y"], (bar, actions)
    assert abs(tools["x"] + 4 - view["title"]["x"]) <= 1, "its first button starts where the text does"
    if front:
        # Closed, the box is its line alone, under the bar.
        assert edit["front"]["height"] <= 30, edit["front"]
        assert edit["front"]["y"] >= edit["bar"]["y"] + edit["bar"]["height"], "the line is under the bar"
    for k in ("title", "seen"):
        assert view[k] and edit[k], f"no {k}: view {view[k]}, editor {edit[k]}"
        for d in ("x", "y", "width", "height") if k == "title" else ("x", "y"):
            moved = (shift if k == "title" else edit["file"]["y"] - view["file"]["y"]) if d == "y" else 0
            assert abs(view[k][d] + moved - edit[k][d]) <= 1, f"{k} {d}: view {view[k]}, editor {edit[k]}, moved {moved}"
    # The first paragraph follows the title as in the view, where the row
    # of tags (the editor has none: its box has them) comes between.
    assert bool(view["meta"]) == bool(front) and not edit["meta"], (view["meta"], edit["meta"])
    after = lambda f: f["first"]["y"] - (f["title"]["y"] + f["title"]["height"])
    assert abs(view["first"]["x"] - edit["first"]["x"]) <= 1, (view["first"], edit["first"])
    if front:
        assert 0 < after(view) - after(edit) <= view["meta"]["height"] + 8, (view, edit)
    else:
        assert abs(after(view) - after(edit)) <= 1, (view, edit)
    if front:
        expect(page.locator(".page-file-row .page-tags")).to_have_count(0)
        expect(page.locator(".zv-box-frontmatter")).to_contain_text("2 tags")
        page.locator(".zv-front-line").click()
        expect(page.locator(".zv-box-frontmatter")).to_contain_text("garden")
    # Never in the text: outside the editable element; the caret goes from
    # the title's end to the first paragraph, by → and by ↓, past it.
    assert page.evaluate("() => !document.querySelector('.page-file-row').closest('[contenteditable]')")
    h1 = page.locator(".zv-host .ProseMirror > h1")
    for key in ("ArrowRight", "ArrowDown"):
        h1.click()
        h1.evaluate("h => { const t = h.firstChild; getSelection().collapse(t, t.length); }")
        page.keyboard.press(key)
        assert page.evaluate("() => getSelection().anchorNode.parentElement.closest('p')?.textContent") == "The first paragraph.", key
    page.keyboard.press("Home")
    page.keyboard.type("Then ")
    expect(page.locator(".zv-host .ProseMirror > p").first).to_have_text("Then The first paragraph.")
    expect(page.locator(".page-file-row")).to_contain_text("Changed")


def test_the_markdown_editor_has_the_title_in_its_text_and_the_file_row_above(page, wiki):
    """In markdown the title is the text's first line, the frame has no h1;
    the file row is above the text, where visual has it."""
    wiki.write(FRAME_SLUG, FRAME_FRONT + FRAME_PAGE)
    visual_editor_default(page)
    visual_editor_open(page, FRAME_SLUG)
    row = page.locator(".page-col > .page-file-row")
    still(page)
    under_bar = lambda: box_of(row)["y"] - box_of(page.locator(".edit-bar"))["y"]
    in_visual = under_bar()
    switch_editor(page, "markdown")
    expect(page.locator("#editor-form[data-surface=markdown]")).to_have_count(1)
    expect(page.locator(".page-header h1")).to_have_count(0)
    expect(row).to_contain_text("Changed")
    expect(row).not_to_contain_text("garden")   # the text's
    expect(page.locator(".page-meta-wrapper")).to_have_count(0)
    field = markdown_field(page).locator
    assert field.input_value().startswith(FRAME_FRONT + "# The garden shed")
    still(page)
    assert under_bar() == in_visual and box_of(row)["y"] + box_of(row)["height"] <= box_of(field)["y"]


def test_a_title_made_a_paragraph_comes_under_the_buttons(new_page, wiki):
    """The title made a paragraph (or a line put above it): the first
    block and the file row come under the editor's bar, with Done and ⋯,
    none of it under them."""
    wiki.write(FRAME_SLUG, FRAME_PAGE)
    page = new_page(viewport={"width": 1440, "height": 900})
    visual_editor_default(page)
    visual_editor_open(page, FRAME_SLUG)
    box = page.get_by_role("textbox", name="Page text")
    box.locator("h1").click()
    page.get_by_role("toolbar", name="Formatting").get_by_role("button", name=re.compile("^Style")).click()
    page.get_by_role("menu", name="Style").get_by_role("menuitemradio", name="Text").click()
    expect(box.locator("h1")).to_have_count(0)
    still(page)
    actions = box_of(page.locator(".page-header-actions"))
    under = actions["y"] + actions["height"]
    first = box_of(box.locator(":scope > p").first)
    row = box_of(page.locator(".page-col > .page-file-row"))
    assert first["y"] >= row["y"] + row["height"] and row["y"] >= under, (actions, first, row)


META_GAP_JS = """() => {
  const h1 = document.querySelector('.zv-host .ProseMirror > h1').getBoundingClientRect();
  const row = document.querySelector('.page-file-row').getBoundingClientRect();
  const bar = document.querySelector('.edit-bar').getBoundingClientRect();
  const note = document.getElementById('editor-note').getBoundingClientRect();
  return { row: row.y, rowEnd: row.bottom, title: h1.y, bar: bar.bottom, note: note.y };
}"""


def test_the_file_row_stays_when_a_note_comes_above_the_text(new_page, wiki):
    # A note comes under the editor's bar and the file row, above the
    # text: the title moves down, the row stays at the top.
    wiki.write(FRAME_SLUG, FRAME_PAGE)
    page = new_page(viewport={"width": 1440, "height": 900})
    visual_editor_default(page)
    visual_editor_open(page, FRAME_SLUG)
    still(page)
    before = page.evaluate(META_GAP_JS)
    page.evaluate("() => { const n = document.getElementById('editor-note'); n.textContent = 'A note.'; n.hidden = false; }")
    still(page)
    after = page.evaluate(META_GAP_JS)
    assert after["bar"] == before["bar"] <= after["note"], ("the note is under the bar, which stays", before, after)
    assert after["title"] > before["title"] + 2, ("the title moved down", before, after)
    assert after["row"] == before["row"] and after["rowEnd"] <= after["note"], ("the file row stays, above the note", before, after)


def test_a_spaces_page_keeps_its_title_where_the_view_has_it(new_page, wiki, monkeypatch):
    """A made space's page says who sees it (👥, its title and people) in
    the row above the title, in the view and the editor: its long title
    breaks where the view's does, in the view's box lower by the editor's
    bar, the first paragraph as much lower."""
    page = new_page(viewport={"width": 1440, "height": 900})
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1"), "bob": ("pw", "t2")})
    page.request.post("/login", form={"username": "bob", "password": "pw"})
    make_garden(page)
    slug = layout.space("garden", "shed")
    wiki.write(slug, FRAME_PAGE.replace("winter plan", "winter plan, the beds and the long list of tools"))
    page.goto("/page/" + slug)
    expect(page.locator(".page-header .page-seen")).to_have_count(0)
    expect(page.locator(".page-file-row > a.page-seen")).to_have_text("👥 The garden: alice and bob see this page.")
    still(page)
    view = page.evaluate(FRAME_JS, False)
    visual_editor_open(page, slug, "markdown")   # the settings bob's users made: markdown first
    switch_editor(page, "visual")
    expect(page.locator("#editor-form[data-surface=visual]")).to_have_count(1)
    expect(page.locator(".page-file-row > a.page-seen")).to_have_text("👥 The garden: alice and bob see this page.")
    expect(page.locator(".edit-bar .page-seen")).to_have_count(0)
    still(page)
    edit = page.evaluate(FRAME_JS, True)
    assert view["title"]["height"] > 60, "the title takes two lines"
    row = bar_row(view, edit)
    for k in ("title", "seen", "first"):
        for d in ("x", "y", "width", "height") if k == "title" else ("x", "y"):
            moved = row if d == "y" else 0
            assert abs(view[k][d] + moved - edit[k][d]) <= 1, f"{k} {d}: view {view[k]}, editor {edit[k]}"


def test_a_visual_editor_that_didnt_load_shows_the_title_in_markdown(page, wiki):
    """The visual editor not loaded, the title is markdown's first line,
    under the buttons: the header keeps their height."""
    wiki.write(FRAME_SLUG, FRAME_PAGE)
    visual_editor_default(page)
    page.route(re.compile(r"/js/visual/surface\.js(\?.*)?$"), lambda r: r.abort())
    page.goto("/edit/" + FRAME_SLUG)
    expect(page.locator("#editor-note")).to_have_text(re.compile("didn’t load"))
    field = markdown_field(page).locator
    assert field.input_value().startswith("# The garden shed")
    expect(page.locator(".page-header h1")).to_have_count(0)
    actions = box_of(page.locator(".page-header-actions"))
    assert box_of(field)["y"] >= actions["y"] + actions["height"]


EDIT_LOOK_JS = """() => {
  const probe = document.createElement('i'); probe.style.color = 'var(--accent)'; document.body.append(probe);
  const accent = getComputedStyle(probe).color; probe.remove();
  const css = sel => { const el = document.querySelector(sel); return el && getComputedStyle(el); };
  const card = css('.page-col'), rail = css('.rail-context'), line = getComputedStyle(document.body, '::before');
  const bar = css('.edit-bar');
  return { accent, border: card.borderTopColor, ring: card.boxShadow, card: card.backgroundColor,
    bar: bar && bar.backgroundColor, rail: rail && rail.opacity,
    line: line.content !== 'none' && { position: line.position, top: line.top, height: line.height, colour: line.backgroundColor } };
}"""


def test_the_editor_looks_unlike_the_view_on_a_wide_screen(new_page, wiki):
    """Edit moves nothing, so colour says the text is editable: the card has
    a ring in the accent, the editor's bar, with the visual toolbar or
    markdown's formatting bar, is a band tinted with it, and the saved page's column stands back
    until the pointer or the focus is in it. The view has none of it."""
    wiki.write(FRAME_SLUG, FRAME_PAGE)
    wiki.write(layout.own("tester", "tools"), f"# Tools\n\nKept in [[shed]].\n")
    page = new_page(viewport={"width": 1440, "height": 900})
    page.goto("/page/" + FRAME_SLUG)
    expect(page.locator(".rail-context")).to_contain_text("Tools")
    still(page)
    view = page.evaluate(EDIT_LOOK_JS)
    assert view["border"] != view["accent"] and view["accent"] not in view["ring"], view
    assert view["rail"] == "1" and not view["line"], view
    visual_editor_default(page)
    visual_editor_open(page, FRAME_SLUG)
    expect(page.locator(".rail-context")).to_contain_text("Tools")
    for surface in ("visual", "markdown"):
        if surface == "markdown":   # its preview takes the columns' place
            switch_editor(page, "markdown")
            expect(page.locator("#editor-form[data-surface=markdown]")).to_have_count(1)
        still(page)
        edit = page.evaluate(EDIT_LOOK_JS)
        assert edit["border"] == edit["accent"], (surface, edit)
        assert edit["ring"] == edit["accent"] + " 0px 0px 0px 1px inset", (surface, edit)
        assert edit["bar"] not in (edit["card"], "rgba(0, 0, 0, 0)"), (surface, edit)
        assert not edit["line"], (surface, edit)
        if surface == "visual":
            assert edit["rail"] == "0.7", edit
            for enter, leave in ((lambda: page.locator(".rail-context").hover(), lambda: page.mouse.move(0, 0)),
                                 (lambda: page.locator(".rail-context a").first.focus(), lambda: None)):
                enter()
                still(page)
                assert page.evaluate(EDIT_LOOK_JS)["rail"] == "1"
                leave()
            page.screenshot(path=str(SCREENSHOT_DIR / "edit-look-visual-desktop.png"))
    page.screenshot(path=str(SCREENSHOT_DIR / "edit-look-markdown-desktop.png"))


def test_a_phones_editor_has_a_line_in_the_accent_at_the_windows_top(new_page, wiki):
    """A phone has no card to ring: a line in the accent is fixed at the
    window's top while the editor is open, and the view has none."""
    wiki.write(FRAME_SLUG, FRAME_PAGE)
    page = new_page(**TOUCH_PHONE)
    page.goto("/page/" + FRAME_SLUG)
    still(page)
    assert not page.evaluate(EDIT_LOOK_JS)["line"]
    visual_editor_default(page)
    visual_editor_open(page, FRAME_SLUG)
    still(page)
    edit = page.evaluate(EDIT_LOOK_JS)
    assert edit["line"] == {"position": "fixed", "top": "0px", "height": "3px", "colour": edit["accent"]}, edit
