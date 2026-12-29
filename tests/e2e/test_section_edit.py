"""A section's ✎ on the page view: when it shows, and the page opened again
from its editor goes back to where the reader was."""

import pytest
from playwright.sync_api import expect

from conftest import box_of
from editor_driver import page_editor

FILLER = "\n\n".join(f"Paragraph {i} of filler text that takes up some room." for i in range(40))
LONG = f"# Long\n\n## First\n\n{FILLER}\n\n## Second\n\n{FILLER}\n\n## Third\n\nThird text.\n\n{FILLER}\n"


def test_a_sections_pencil_shows_on_its_line_and_always_on_touch(page, new_page, wiki):
    """With a mouse: under the pointer anywhere on the heading's line, not on
    another section's, and with the keyboard's focus. On a touch screen
    always, lighter."""
    wiki.write("main/long", LONG)
    page.goto("/page/main/long")
    first, second = (page.locator(f".section-header:has(#{h}) .section-edit-btn") for h in ("first", "second"))
    page.mouse.move(0, 0)
    expect(first).to_have_css("opacity", "0")
    line = box_of(first.locator("xpath=.."))
    page.mouse.move(line["x"] + line["width"] * .7, line["y"] + line["height"] / 2)   # right of the short heading's text
    expect(first).to_have_css("opacity", "1")
    expect(second).to_have_css("opacity", "0")
    muted = first.evaluate("el => getComputedStyle(el).color")
    page.mouse.move(0, 0)
    expect(first).to_have_css("opacity", "0")
    page.keyboard.press("Tab")                       # the keyboard in use: the focus shows
    first.focus()
    expect(first).to_have_css("opacity", "1")
    touch = new_page(viewport={"width": 390, "height": 800}, has_touch=True, is_mobile=True)
    touch.goto("/page/main/long")
    pencil = touch.locator(".section-edit-btn").first
    expect(pencil).to_have_css("opacity", "1")
    assert pencil.evaluate("el => getComputedStyle(el).color") != muted


def _heading_top(page, hid):
    return page.evaluate(f"document.getElementById('{hid}').getBoundingClientRect().top")


@pytest.mark.both_surfaces
def test_done_on_a_section_returns_to_it(page, wiki):
    wiki.write("main/long", LONG)
    page.goto("/page/main/long")
    page.locator("#third").scroll_into_view_if_needed()
    page.evaluate("window.scrollBy(0, -150)")
    top, y = _heading_top(page, "third"), page.evaluate("window.scrollY")
    assert y > 500
    page.locator("#third").locator("xpath=..").locator(".section-edit-btn").click()
    page.wait_for_url("**/edit/main/long?section=3*")
    page_editor(page)
    page.keyboard.press("Control+End")
    page.keyboard.type("Added at the end.")
    page.get_by_role("button", name="Done").click()
    page.wait_for_url("**/page/main/long")
    expect(page.locator("article.page-content")).to_contain_text("Added at the end.")
    assert abs(_heading_top(page, "third") - top) < 3
    # Taken once.
    assert page.evaluate("sessionStorage.getItem('zone_section_return')") is None


def test_whole_page_edit_after_a_section_starts_at_top(page, wiki):
    wiki.write("main/long", LONG)
    page.goto("/page/main/long")
    page.locator("#third").scroll_into_view_if_needed()
    page.locator("#third").locator("xpath=..").locator(".section-edit-btn").click()
    page.wait_for_url("**/edit/main/long?section=3*")
    # Left for the whole page's editor: the section's spot isn't its.
    page.goto("/edit/main/long")
    page_editor(page)
    page.get_by_role("button", name="Done").click()
    page.wait_for_url("**/page/main/long")
    assert page.evaluate("window.scrollY") == 0


def test_modified_click_on_the_pencil_keeps_no_spot(page, wiki):
    wiki.write("main/long", LONG)
    page.goto("/page/main/long")
    page.locator("#third").scroll_into_view_if_needed()
    pencil = page.locator("#third").locator("xpath=..").locator(".section-edit-btn")
    # The browser's own part (a new tab) is no concern here, and waiting for
    # that tab was flaky: a listener on window, after page.js's on document,
    # keeps the click from leaving the page.
    page.evaluate("window.addEventListener('click', e => e.preventDefault())")
    pencil.click(modifiers=["Control"])
    assert page.evaluate("sessionStorage.getItem('zone_section_return')") is None
    assert page.url.endswith("/page/main/long")


def test_renamed_heading_returns_to_the_scroll_position(page, wiki):
    wiki.write("main/long", LONG)
    page.goto("/page/main/long")
    page.locator("#third").scroll_into_view_if_needed()
    y = page.evaluate("window.scrollY")
    page.locator("#third").locator("xpath=..").locator(".section-edit-btn").click()
    page.wait_for_url("**/edit/main/long?section=3*")
    page_editor(page)
    # Done after the heading changed under the editor: the id is gone.
    wiki.write("main/long", LONG.replace("## Third", "## Third, renamed"))
    page.goto("/page/main/long", referer=page.url)
    assert abs(page.evaluate("window.scrollY") - y) < 3


def test_page_opened_from_elsewhere_starts_at_top(page, wiki):
    wiki.write("main/long", LONG)
    page.goto("/page/main/long")
    page.locator("#third").scroll_into_view_if_needed()
    page.locator("#third").locator("xpath=..").locator(".section-edit-btn").click()
    page.wait_for_url("**/edit/main/long?section=3*")
    page.goto("/page/main/long")   # typed in: no referrer from the editor
    assert page.evaluate("window.scrollY") == 0
