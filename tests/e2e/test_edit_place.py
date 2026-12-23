"""The reader's place between a page's view and its editor, and the
editor's live "On this page" (docs/spec/editor.md, The reader's place and
The contents while editing)."""

import time

import pytest
from playwright.sync_api import expect

from conftest import DESKTOP, PHONE, box_of
from editor_driver import MarkdownField, page_editor

WIDE = {"width": 1600, "height": 900}

BLOCKS = "# Long page\n\nIntro.\n\n" + "".join(
    f"Block {i} says something about the garden and its beds, line after line. " * 3 + "\n\n" for i in range(1, 41))

TOC_PAGE = "# Release\n\n" + "".join(
    f"## Part {i}\n\n" + "A paragraph of text that fills the line nicely. " * 12 + "\n\n" for i in range(1, 9))

# A block's top below the lowest bar over the text (the site's top bar, 0
# once it has scrolled away; the editor's bar under it, or at the window's
# top on a phone): in the view's article,
# the visual editor, or the markdown field (measured in a mirror of the
# field, as the browser lays its text out).
PLACE_JS = """
const barLine = () => Math.max(0, ...[...document.querySelectorAll(
  '.top-bar, .edit-bar')]
  .map(b => b.getBoundingClientRect().bottom));
function topOf(text, ta) {
  if (ta) {
    const cs = getComputedStyle(ta), m = document.createElement('div');
    for (const p of ['boxSizing', 'width', 'paddingTop', 'paddingRight', 'paddingBottom', 'paddingLeft',
      'fontFamily', 'fontSize', 'fontWeight', 'lineHeight', 'letterSpacing']) m.style[p] = cs[p];
    Object.assign(m.style, { position: 'absolute', visibility: 'hidden', whiteSpace: 'pre-wrap', wordWrap: 'break-word' });
    const at = ta.value.indexOf(text), span = document.createElement('span');
    m.append(ta.value.slice(0, at), span);
    span.textContent = 'x';
    document.body.append(m);
    const top = span.offsetTop;
    m.remove();
    return ta.getBoundingClientRect().top + top;
  }
  const el = [...document.querySelectorAll('article.page-content > *, .ProseMirror > *')]
    .find(e => e.textContent.trim().startsWith(text) && e.getClientRects().length);
  return el.getBoundingClientRect().top;
}
"""


def _offset(page, text, field=None):
    """How far below the top bar the block starting with text is: in the
    markdown field (field, measured through its element) or the page."""
    if isinstance(field, MarkdownField):
        return field.locator.evaluate(f"(ta, t) => {{ {PLACE_JS} return topOf(t, ta) - barLine(); }}", text)
    return page.evaluate(f"t => {{ {PLACE_JS} return topOf(t, null) - barLine(); }}", text)


def _scroll_to(page, text, offset, field=None):
    # Twice: the view's top bar scrolls away.
    for _ in range(2):
        page.evaluate("d => window.scrollBy(0, d)", _offset(page, text, field) - offset)
    assert abs(_offset(page, text, field) - offset) < 2


def _expect_offset(page, text, want, field=None, timeout=5.0):
    end = time.monotonic() + timeout
    while True:
        got = _offset(page, text, field)
        if abs(got - want) <= 4 or time.monotonic() > end:
            break
        time.sleep(0.1)
    assert abs(got - want) <= 4, f"{text!r} is {got:.0f}px below the top bar, not {want}"


@pytest.mark.both_surfaces
@pytest.mark.parametrize("viewport", [DESKTOP, PHONE], ids=["desktop", "phone"])
def test_edit_and_done_keep_the_block_being_read(new_page, wiki, viewport):
    wiki.write("main/long", BLOCKS)
    page = new_page(viewport=viewport)
    page.goto("/page/main/long")
    # 5px: a block at the top bar's edge is under the markdown editor's
    # formatting bar (the visual editor's toolbar on a wide screen) unless
    # the place is measured from that bar.
    _scroll_to(page, "Block 17", 5)
    page.keyboard.press("e")
    page.wait_for_url("**/edit/main/long")
    field = page_editor(page)
    _expect_offset(page, "Block 17", 5, field)
    _scroll_to(page, "Block 25", 60, field)
    page.keyboard.press("Control+s")   # Done, from where the text was scrolled to
    page.wait_for_url("**/page/main/long")
    _expect_offset(page, "Block 25", 60)


@pytest.mark.both_surfaces
def test_a_block_gone_opens_the_editor_at_the_top(new_page, wiki):
    wiki.write("main/long", BLOCKS)
    page = new_page(viewport=DESKTOP)
    page.goto("/page/main/long")
    _scroll_to(page, "Block 17", 37)
    wiki.write("main/long", BLOCKS.replace("Block 17 says", "Something else says"))
    page.locator(".page-header-actions a.btn-head").click()
    page.wait_for_url("**/edit/main/long")
    page_editor(page)
    page.evaluate("() => new Promise(r => requestAnimationFrame(() => requestAnimationFrame(() => setTimeout(r, 200))))")
    assert page.evaluate("window.scrollY") == 0


@pytest.mark.both_surfaces
def test_the_editor_lists_its_own_headings(new_page, wiki):
    wiki.write("main/release", TOC_PAGE)
    page = new_page(viewport=WIDE)
    page.goto("/edit/main/release")
    field = page_editor(page)
    if page.locator(".preview-pane.visible").count():
        # Markdown's preview takes the columns' place; the list, not made
        # while the column is hidden, is made once F2 shows it (also when
        # every pause of the editor's start is long over).
        page.wait_for_timeout(1000)
        page.keyboard.press("F2")
    toc = page.locator(".rail-toc")
    expect(toc.locator("li a")).to_have_text([f"Part {i}" for i in range(1, 9)])
    expect(toc.locator("li")).to_have_class([""] * 8)
    field.set_text(TOC_PAGE + "### Fresh part\n\nMore.\n")
    expect(toc.locator("li a")).to_have_text([f"Part {i}" for i in range(1, 9)] + ["Fresh part"])
    expect(toc.locator("li").last).to_have_class("toc-h3")
    toc.locator("a", has_text="Part 3").click()
    room = page.evaluate("parseFloat(getComputedStyle(document.documentElement).scrollPaddingTop)")
    top = _offset(page, "## Part 3", field) + page.evaluate(f"() => {{ {PLACE_JS} return barLine(); }}") \
        if isinstance(field, MarkdownField) else box_of(page.locator(".ProseMirror > h2", has_text="Part 3"))["y"]
    assert abs(top - room) <= 4, (top, room)
    assert page.url.endswith("/edit/main/release")
    expect(toc.locator("a.active")).to_have_text("Part 3")
    # In the right column, with the saved page's links under it, as clear as
    # on the view, and hidden while F2 shows the preview in its place.
    assert toc.evaluate("el => { let o = 1; for (; el; el = el.parentElement) o *= getComputedStyle(el).opacity; return o; }") == 1
    t, card = box_of(toc), box_of(page.locator(".page-col"))
    assert t["x"] > card["x"] + card["width"]
    if isinstance(field, MarkdownField):
        page.keyboard.press("F2")
        expect(toc).to_be_hidden()
        page.keyboard.press("F2")
        expect(toc.locator("li a").last).to_have_text("Fresh part")
        expect(toc).to_be_visible()


@pytest.mark.both_surfaces
def test_done_at_the_top_drops_a_place_kept_before(new_page, wiki):
    wiki.write("main/long", BLOCKS)
    page = new_page(viewport=DESKTOP)
    page.goto("/edit/main/long")
    field = page_editor(page)
    _scroll_to(page, "Block 20", 60, field)
    page.reload()   # leaving keeps the place for the view
    page_editor(page)
    page.evaluate("window.scrollTo(0, 0)")
    page.keyboard.press("Control+s")
    page.wait_for_url("**/page/main/long")
    page.evaluate("() => new Promise(r => requestAnimationFrame(() => setTimeout(r, 200)))")
    assert page.evaluate("window.scrollY") == 0


def test_a_place_not_as_kept_is_none(new_page, wiki):
    wiki.write("main/long", BLOCKS + "$$\nx^2\n$$\n")
    page = new_page(viewport=DESKTOP)
    page.add_init_script("""if (location.pathname === '/page/main/long') sessionStorage.setItem('zone_place',
      JSON.stringify({ page: '/edit/main/long', to: 'view', i: 3, print: null, top: 5, at: Date.now() }));""")
    page.goto("/edit/main/long")
    field = page_editor(page)
    _scroll_to(page, "Block 20", 60, field)
    page.keyboard.press("Control+s")
    page.wait_for_url("**/page/main/long")
    expect(page.locator("article.page-content .math-display .katex").first).to_be_attached()
    assert page.evaluate("window.scrollY") == 0


@pytest.mark.both_surfaces
def test_the_editor_lists_no_contents_under_three_headings(new_page, wiki):
    wiki.write("main/short", "# Short\n\n## One\n\nText.\n\n## Two\n\nMore.\n")
    page = new_page(viewport=WIDE)
    page.goto("/edit/main/short")
    field = page_editor(page)
    if page.locator(".preview-pane.visible").count():
        page.keyboard.press("F2")
    toc = page.locator(".rail-toc")
    expect(toc).to_be_hidden()
    field.set_text("# Short\n\n## One\n\nText.\n\n## Two\n\nMore.\n\nThree\n---\n\nsnake_case and **bold**\n---\n")
    expect(toc.locator("li a")).to_have_text(["One", "Two", "Three", "snake_case and bold"])
