"""How a page's text looks (Page text in docs/spec/rendering.md): its size
in the page, the visual editor, the preview and the markdown field, on a
phone and from 641px; headings by size, a line under each ##; the sheet's and the
text's width beside the side columns; a callout's word, icon and frame on a
screen, on paper and in forced colours; a slide's own scale."""

import pytest
from conftest import box_of, still
from playwright.sync_api import expect

from editor_driver import page_editor
from test_visual_editor import visual_editor_default, visual_editor_open

TEXT = """---
tldr: What it is about.
tags: [garden]
---

# Garden

A paragraph.

> [!WARNING]
> Frost until mid May, and a text long enough to come close to the other end of its box.

# Part

## Beds

- [ ] a point

### Rows

#### Four

##### Five

###### Six

> A quote.

| Bed | Crop |
|-----|------|
| South | Kale |

```
code
```

`some code`
"""

STYLE_JS = "(el, names) => { const s = getComputedStyle(el); return names.map(n => s[n]); }"


def text_style(page, selector, *names):
    return page.locator(selector).first.evaluate(STYLE_JS, list(names))


@pytest.mark.parametrize("width,size,field", [(390, "16px", "16px"), (640, "16px", "16px"), (641, "16px", "14px")])
def test_a_pages_text_has_one_size_in_the_page_and_the_editors(new_page, wiki, width, size, field):
    wiki.write("main/garden", TEXT)
    page = new_page(viewport={"width": width, "height": 900})
    page.goto("/page/main/garden")
    for block in ("p", "li", "blockquote p", ".markdown-alert p:last-child"):
        assert text_style(page, f"article.page-content {block}", "fontSize") == [size], block
    page.goto("/edit/main/garden")
    page.keyboard.press("F2")
    expect(page.locator("#editor-preview > p").first).to_be_visible()
    assert text_style(page, "#editor-preview > p", "fontSize") == [size]
    assert page_editor(page).locator.evaluate(STYLE_JS, ["fontSize"]) == [field]
    visual_editor_default(page)
    visual_editor_open(page, "main/garden")
    for block in ("p", "li p", "blockquote p", ".markdown-alert p:last-child"):
        assert text_style(page, f".zv-host .ProseMirror > {block}" if block == "p" else f".zv-host {block}", "fontSize") == [size], block


@pytest.mark.parametrize("width", [390, 1440])
def test_headings_stand_out_by_size_and_a_section_by_its_line(new_page, wiki, width):
    wiki.write("main/garden", TEXT)
    page = new_page(viewport={"width": width, "height": 900})
    page.goto("/page/main/garden")
    for selector, size in ((".page-header h1", "30px"), ("article h1", "30px"), ("article h2", "22px"), ("article h3", "18px"),
                           ("article h4", "16px"), ("article h5", "14px"), ("article h6", "14px")):
        assert text_style(page, selector, "fontSize", "fontWeight", "borderBottomWidth") == [size, "600", "0px"], selector
    # A section's line is its header's, so it passes under the pencil.
    for wrapper, line in ((".page-header", "0px"), (".section-header-h2", "1px"), (".section-header-h3", "0px")):
        assert text_style(page, wrapper, "borderBottomWidth") == [line], wrapper
    assert text_style(page, "article td", "fontSize") == ["14px"]
    assert text_style(page, "article th", "fontSize") == ["13px"]
    assert text_style(page, "article pre code", "fontSize") == ["14px"]
    # The row under the title: its tags and its tldr alike.
    assert text_style(page, ".page-meta-wrapper .page-tag", "fontSize") == text_style(page, ".tldr-label", "fontSize") == ["14px"]


def test_a_task_list_in_a_page_keeps_the_tasks_size(new_page, wiki):
    wiki.write("main/shed", "# Shed\n\nText.\n\n[[tasks: tag=shed]]\n")
    page = new_page(viewport={"width": 1440, "height": 900})
    page.goto("/page/main/shed")
    assert text_style(page, "article .tasks-app", "fontSize") == ["14px"]


def test_a_nested_list_is_one_step_in_under_a_box_as_under_a_bullet(page, wiki):
    wiki.write("main/nested", """# Nested

- plain
  - [ ] box in plain
  - bullet in plain
- [ ] box
  - [ ] box in box
    - [ ] third
  - bullet in box

1. [ ] numbered
   1. [ ] box in numbered
""")
    page.goto("/page/main/nested")
    still(page)
    # Where each item's first letter starts, and its box.
    at = page.evaluate("""() => Object.fromEntries([...document.querySelectorAll('article.page-content li')].map(li => {
        const t = [...li.childNodes].find(n => n.nodeType === 3 && n.textContent.trim()), r = document.createRange();
        const i = t.textContent.search(/\\S/);
        r.setStart(t, i); r.setEnd(t, i + 1);
        return [t.textContent.trim(), { text: r.getBoundingClientRect().x,
            box: li.querySelector(':scope > input')?.getBoundingClientRect().x }];
    }))""")
    step = at["bullet in plain"]["text"] - at["plain"]["text"]
    assert step > 20
    text = lambda name: at[name]["text"]
    for inner, outer in (("box in plain", "plain"), ("box in box", "box"), ("third", "box in box"),
                         ("bullet in box", "box"), ("box in numbered", "numbered")):
        assert abs(text(inner) - text(outer) - step) <= 5, (inner, at)
    assert abs(at["box in box"]["box"] - at["box in plain"]["box"]) <= 3, at      # one column of boxes


def test_the_text_is_42rem_on_a_sheet_of_48(new_page, wiki):
    wiki.write("main/garden", TEXT)
    wide = "| " + " | ".join(f"A column number {i}" for i in range(9)) + " |\n"
    wiki.write("main/wide", "# Wide\n\nText.\n\n" + wide + "|---" * 9 + "|\n" + wide)
    page = new_page(viewport={"width": 1440, "height": 900})
    page.goto("/page/main/garden")
    still(page)
    sheet = box_of(page.locator(".page-col"))
    assert abs(sheet["width"] - 768) < 1, sheet
    for selector in (".page-header", ".page-meta-wrapper", "article", "article > p"):
        box = box_of(page.locator(selector).first)
        assert abs(box["width"] - 672) < 1 and abs(box["x"] - sheet["x"] - 48) < 1, (selector, box, sheet)
    page.goto("/page/main/wide")
    still(page)
    assert abs(box_of(page.locator("article > p").first)["width"] - 672) < 1
    assert box_of(page.locator("article > table"))["width"] > 700
    # A view with no page's text: the same sheet, more of it for what it holds.
    page.goto("/notes")
    assert abs(box_of(page.locator(".sheet"))["width"] - 768) < 1
    assert text_style(page, ".sheet", "paddingLeft") == ["28px"]


def test_a_callouts_word_shows_where_its_ground_doesnt(new_page, wiki):
    """On a screen the icon and the ground say the kind and the word is
    only read out; on paper and in forced colours, which drop grounds, the
    word shows and the box has a frame."""
    wiki.write("main/garden", TEXT)
    page = new_page(viewport={"width": 780, "height": 900})
    page.goto("/page/main/garden")
    box, word = page.locator("article .markdown-alert"), page.locator("article .markdown-alert-title")
    expect(word).to_have_text("Warning")

    def shown():
        size = box_of(word)
        return size["width"] > 20 and size["height"] > 15 and word.evaluate("w => getComputedStyle(w).clipPath") == "none"

    assert not shown()
    expect(box).to_have_css("border-top-width", "0px")
    assert "svg" in box.evaluate("b => getComputedStyle(b, '::before').maskImage")
    for media in ({"media": "print"}, {"media": "screen", "forced_colors": "active"}):
        page.emulate_media(**media)
        assert shown(), media
        expect(box).to_have_css("border-top-width", "1px")
        if media["media"] == "print":
            expect(page.locator("article .section-fold").first).to_be_hidden()
            # The icon's ground ends within its mask, else a PDF has a hairline there.
            assert box.evaluate("b => { const s = getComputedStyle(b, '::before'); return [s.borderTopWidth, s.backgroundClip]; }") == ["1px", "padding-box"]
    page.emulate_media(media="screen", forced_colors="none")
    assert not shown()


def test_edit_as_markdown_covers_none_of_a_callouts_text(new_page, wiki):
    wiki.write("main/garden", TEXT)
    for width in (390, 1440):
        page = new_page(viewport={"width": width, "height": 900})
        visual_editor_default(page)
        visual_editor_open(page, "main/garden")
        still(page)
        button = box_of(page.locator(".zv-box-callout > .zv-box-edit"))
        text = box_of(page.locator(".zv-box-callout .markdown-alert > p").last)
        assert button["y"] + button["height"] <= text["y"] + 1, (width, button, text)
        page.mouse.click(button["x"] + 30, button["y"] + button["height"] - 4)   # over the box's ground
        expect(page.locator(".zv-box-callout .zv-box-raw")).to_be_visible()
        page.keyboard.press("Escape")
        above = box_of(page.locator(".zv-host .ProseMirror > p").first)
        assert button["y"] >= above["y"] + above["height"] - 1, (width, button, above)


def test_a_folded_callout_takes_no_room(page, wiki):
    wiki.write("main/garden", TEXT.replace("# Part", "## Later", 1).replace("A paragraph.", "## Now"))
    page.goto("/page/main/garden")
    page.locator("article #now .section-fold").click()
    still(page)
    assert box_of(page.locator("article .markdown-alert"))["height"] == 0


def test_a_slides_title_stands_well_over_its_text(page, wiki):
    wiki.write("main/garden", TEXT)
    page.goto("/page/main/garden")
    page.keyboard.press("p")
    overlay = page.locator(".presentation-overlay")
    expect(overlay).to_be_visible()
    for title in ("h1", "h2", "h3"):
        if title != "h1":
            page.keyboard.press("ArrowRight")
        expect(overlay.locator(f".slide-body {title}").first).to_be_visible()
        body = float(text_style(page, ".slide-body", "fontSize")[0][:-2])
        head = float(text_style(page, f".slide-body {title}", "fontSize")[0][:-2])
        assert body == 24 and head >= 1.7 * body, (title, head, body)
    cell, th, code = (float(text_style(page, f".slide-body {s}", "fontSize")[0][:-2]) for s in ("td", "th", "pre code"))
    assert min(cell, th, code) >= 17, (cell, th, code)
    assert text_style(page, ".pres-edit-btn", "opacity") == ["1"]
