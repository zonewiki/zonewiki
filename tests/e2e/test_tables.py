"""Tables: clicking a column header sorts the rows (view only), and a
column's alignment, wherever the page's text shows."""

import pytest
from conftest import still
from playwright.sync_api import expect

from test_visual_editor import visual_editor_default

TABLE = """# Prices

| Item | Price | Note |
|------|-------|------|
| banana | 10 | |
| Apple | 9.5 | ripe |
| cherry | -2 | sour |
| item 10 | 1,200 | |
| item 9 | | x |
"""


def column(page, n):
    return page.locator(f".page-content tbody tr td:nth-child({n})")


def test_header_click_cycles_asc_desc_original(page, wiki):
    wiki.write("main/prices", TABLE)
    page.goto("/page/main/prices")
    item = page.locator(".page-content thead th", has_text="Item")
    original = ["banana", "Apple", "cherry", "item 10", "item 9"]
    expect(column(page, 1)).to_have_text(original)

    item.click()
    # Case-insensitive, and "item 9" before "item 10"
    expect(column(page, 1)).to_have_text(["Apple", "banana", "cherry", "item 9", "item 10"])
    expect(item).to_have_attribute("aria-sort", "ascending")
    item.click()
    expect(column(page, 1)).to_have_text(["item 10", "item 9", "cherry", "banana", "Apple"])
    item.click()
    expect(column(page, 1)).to_have_text(original)
    expect(item).to_have_attribute("aria-sort", "none")
    # The file is untouched
    assert wiki.read("main/prices") == TABLE


def test_numeric_column_and_empty_cells_last(page, wiki):
    wiki.write("main/prices", TABLE)
    page.goto("/page/main/prices")
    price = page.locator(".page-content thead th", has_text="Price")
    price.click()
    expect(column(page, 2)).to_have_text(["-2", "9.5", "10", "1,200", ""])
    price.click()
    expect(column(page, 2)).to_have_text(["1,200", "10", "9.5", "-2", ""])
    # Sorting another column resets the first one's arrow
    page.locator(".page-content thead th", has_text="Note").click()
    expect(price).to_have_attribute("aria-sort", "none")
    expect(column(page, 3)).to_have_text(["ripe", "sour", "x", "", ""])


def test_keyboard_sorts(page, wiki):
    wiki.write("main/prices", TABLE)
    page.goto("/page/main/prices")
    page.locator(".page-content thead th", has_text="Item").focus()
    page.keyboard.press("Enter")
    expect(column(page, 1).first).to_have_text("Apple")


def test_editor_preview_tables_not_sortable(page, wiki):
    wiki.write("main/prices", TABLE)
    page.goto("/edit/main/prices")
    expect(page.locator("#editor-preview table")).to_be_attached()
    expect(page.locator(".sortable-table")).to_have_count(0)


def test_a_table_has_lines_only_under_its_rows(page, wiki):
    """No line between the columns or at the edges, a firmer one under the
    header row; the first column starts where the text does (style.css)."""
    wiki.write("main/prices", TABLE)
    page.goto("/page/main/prices")
    rows = page.evaluate("""() => [...document.querySelectorAll('.page-content tr')].map(tr =>
        [...tr.children].map(c => { const s = getComputedStyle(c);
            return [s.borderLeftWidth, s.borderRightWidth, s.borderTopWidth, s.borderBottomWidth, s.borderBottomColor, s.paddingLeft]; }))""")
    assert all(cell[:3] == ["0px"] * 3 and cell[3] == "1px" for row in rows for cell in row), rows
    assert all(row[0][5] == "0px" for row in rows), rows
    assert rows[0][0][4] != rows[1][0][4], rows


ALIGNED = """# Aligned

| Item | Middle | Price |
|------|:------:|------:|
| a banana | x | 10 |
| b | something longer | 1,200.50 |
"""

# Each row's cells as [left, right] of their own text (a header's arrow is
# not in it), in px from the table's left edge; and the table's width.
TEXT_EDGES = """table => {
  const from = table.getBoundingClientRect();
  return { width: from.width, rows: [...table.querySelectorAll('tr')].map(tr => [...tr.children].map(cell => {
    const text = document.createTreeWalker(cell, NodeFilter.SHOW_TEXT).nextNode(), range = document.createRange();
    range.selectNodeContents(text);
    const r = range.getBoundingClientRect();
    return [r.left - from.left, r.right - from.left];
  })) };
}"""


def assert_aligned(table):
    still(table.page)
    got = table.evaluate(TEXT_EDGES)
    for left, middle, right in got["rows"]:
        assert abs(left[0]) < 1, got
        assert abs(sum(middle) - sum(got["rows"][0][1])) < 2, got     # one centre
        assert abs(right[1] - got["width"]) < 1, got                  # up to the table's edge
    assert abs(got["rows"][1][1][0] - got["rows"][2][1][0]) > 20, got  # the short one inside the long one


@pytest.mark.parametrize("where", ["view", "print", "preview", "visual"])
def test_a_columns_alignment_shows(page, wiki, where):
    wiki.write("main/aligned", ALIGNED)
    if where == "visual":
        page.goto("/")
        visual_editor_default(page)
    page.goto("/page/main/aligned" if where in ("view", "print") else "/edit/main/aligned")
    if where == "print":
        page.emulate_media(media="print")
    table = page.locator({"preview": "#editor-preview table", "visual": ".zv-host table"}.get(where, "article table"))
    expect(table).to_be_visible()
    assert_aligned(table)


def test_a_headers_sort_arrow_leaves_its_text_aligned(page, wiki):
    """The arrow stands before a right-aligned header, so the header's end
    stays over its numbers', and takes no room beside a centred one."""
    wiki.write("main/aligned", ALIGNED)
    page.goto("/page/main/aligned")
    table = page.locator("article table")
    arrows = "th => ['::before', '::after'].map(p => getComputedStyle(th, p).content)"
    for name, shown in (("Middle", ["none", '"{}"']), ("Price", ['"{}"', "none"])):
        header = table.get_by_role("columnheader", name=name)
        header.hover()
        assert header.evaluate(arrows) == [s.format("↕") for s in shown]
        assert_aligned(table)
        for arrow in "▲▼":
            header.click()
            assert header.evaluate(arrows) == [s.format(arrow) for s in shown]
            assert_aligned(table)
