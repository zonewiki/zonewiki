"""The visual editor shows a page's text as the page view does
(docs/spec/editor.md, The visual surface): the editable element is a
.page-content, so the page's content rules set its blocks. The test opens a
page in the view and in the visual editor and compares, block by block,
where each block's left edge is (from its column's edge, and in the
window: the editor is in the view's frame), its width, font size, line
height and height, and the step from one block's top to the next's.
Absolute tops are compared on a page with its title in place, the line
of who sees it and its meta row (the last tests)."""

import pytest
from conftest import SCREENSHOT_DIR, TOUCH_PHONE, box_of, still
from editor_driver import markdown_field, switch_editor
from playwright.sync_api import expect

from test_visual_editor import visual_editor_default, visual_editor_open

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
    wiki.write("styles", front + STYLES_PAGE)
    page = new_page(viewport={"width": width, "height": 1800})
    shot = f"{width}{front and '-front'}"
    page.goto("/page/styles")
    expect(page.locator("article.page-content")).to_be_visible()
    view = visual_styles_measure(page, "article.page-content", ".page-header h1")
    page.screenshot(path=str(SCREENSHOT_DIR / f"visual-styles-view-{shot}.png"), full_page=True)

    visual_editor_default(page)
    visual_editor_open(page, "styles")
    expect(page.locator(".zv-host .ProseMirror h1")).to_have_text("Styles page")
    edit = visual_styles_measure(page, ".zv-host .ProseMirror")
    page.screenshot(path=str(SCREENSHOT_DIR / f"visual-styles-edit-{shot}.png"), full_page=True)

    diffs = visual_styles_diffs(view, edit)
    assert not diffs, "the visual editor's blocks differ from the view's:\n" + "\n".join(diffs)


def test_the_visual_editors_text_is_where_a_phones_view_has_it_at_16px(new_page, wiki):
    """On a phone the text has the box's whole width, where the view has
    its article's, at 16px (smaller, iOS would zoom in on a tap)."""
    wiki.write("styles", STYLES_PAGE)
    page = new_page(**TOUCH_PHONE)
    page.goto("/page/styles")
    still(page)
    view = page.evaluate("() => document.querySelector('article.page-content > p').getBoundingClientRect().toJSON()")
    visual_editor_default(page)
    visual_editor_open(page, "styles")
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


# A page with its title (35 characters, two lines on a phone), the line of
# who sees it (a private page; shown where nothing hovers) and a meta row
# (when it changed; its tags with frontmatter).
FRAME_PAGE = "# The garden shed and its winter plan\n\nThe first paragraph.\n\n## Later\n\nMore.\n"
FRAME_FRONT = "---\ntags: [garden, plans]\n---\n"
FRAME_SLUG = "spaces/~/tester/shed"

FRAME_JS = """(edit) => {
  const box = sel => { const el = document.querySelector(sel); if (!el) return null;
    const r = el.getBoundingClientRect(); return { x: r.x, y: r.y, width: r.width, height: r.height }; };
  const root = edit ? '.zv-host .ProseMirror' : 'article.page-content';
  return { title: box(edit ? root + ' > h1' : '.page-header'), meta: box('.page-meta-wrapper'),
    seen: box('.page-seen'), first: box(root + ' > p'), frameH1: !!document.querySelector('.page-header h1'),
    front: box('.zv-box-frontmatter'), actions: box('.page-header-actions') };
}"""


@pytest.mark.parametrize("front", ["", FRAME_FRONT], ids=["plain", "frontmatter"])
@pytest.mark.parametrize("device", ["desktop", "phone"])
def test_the_visual_editor_keeps_the_title_and_text_where_the_view_has_them(new_page, wiki, device, front):
    """Edit makes the text editable and moves nothing: the title is the
    editor's first H1, in the view's title's box (the view's header, with
    the rule under it), the buttons beside it as wide as the view's; the
    page's line of who sees it and its meta row, read-only and outside the
    editable text, under it; the first paragraph where the view has it.
    With frontmatter its box comes first, under the buttons, and all of
    it is as much lower."""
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
    assert bool(front) == bool(edit["front"]) == (shift > 0), (front, edit["front"], shift)
    if front:
        assert edit["front"]["y"] >= edit["actions"]["y"] + edit["actions"]["height"], "the box is under the buttons"
    for k in ("title", "meta", "seen", "first"):
        if k == "seen" and not (view[k] or {}).get("height"):
            continue  # a screen that hovers: the mark's tooltip says it
        assert edit[k], f"the editor has no {k}"
        for d in ("x", "y", "width", "height") if k != "first" else ("x", "y"):
            moved = shift if d == "y" else 0
            assert abs(view[k][d] + moved - edit[k][d]) <= 1, f"{k} {d}: view {view[k]}, editor {edit[k]}, front {moved}"
    assert device == "desktop" or view["seen"], "a phone's view says who sees the page"
    if front:
        expect(page.locator("#editor-page-meta .page-tags")).to_have_text("gardenplans")
    # Never in the text: outside the editable element; the caret goes from
    # the title's end to the first paragraph, by → and by ↓, past it.
    assert page.evaluate("() => !document.querySelector('#editor-page-meta').closest('[contenteditable]')")
    h1 = page.locator(".zv-host .ProseMirror > h1")
    for key in ("ArrowRight", "ArrowDown"):
        h1.click()
        h1.evaluate("h => { const t = h.firstChild; getSelection().collapse(t, t.length); }")
        page.keyboard.press(key)
        assert page.evaluate("() => getSelection().anchorNode.parentElement.closest('p')?.textContent") == "The first paragraph.", key
    page.keyboard.press("Home")
    page.keyboard.type("Then ")
    expect(page.locator(".zv-host .ProseMirror > p").first).to_have_text("Then The first paragraph.")
    expect(page.locator("#editor-page-meta .page-meta-wrapper")).to_contain_text("Changed")


def test_the_markdown_editor_has_the_title_in_its_text_and_the_meta_above(page, wiki):
    """In markdown the title is the text's first line, the frame has no h1;
    the meta row is above the text, and comes back there from visual."""
    wiki.write(FRAME_SLUG, FRAME_FRONT + FRAME_PAGE)
    visual_editor_default(page)
    visual_editor_open(page, FRAME_SLUG)
    meta = page.locator("#editor-page-meta .page-meta-wrapper")
    expect(page.locator(".zv-wrap > #editor-page-meta")).to_have_count(1)
    switch_editor(page, "markdown")
    expect(page.locator("#editor-form[data-surface=markdown]")).to_have_count(1)
    expect(page.locator(".page-header h1")).to_have_count(0)
    expect(page.locator(".page-col > #editor-page-meta")).to_have_count(1)
    expect(meta).to_contain_text("garden")
    field = markdown_field(page).locator
    assert field.input_value().startswith(FRAME_FRONT + "# The garden shed")
    assert box_of(meta)["y"] < box_of(field)["y"]
