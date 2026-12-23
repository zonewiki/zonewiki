"""The "?" beside a label or a heading (The settings pages in
docs/spec/navigation.md), on Settings › Spaces."""

import pytest
from playwright.sync_api import expect

from conftest import TOUCH_PHONE, box_of
from tests import settings

ABOUT = "Every user sees its title, name and owners here and can ask to join."


@pytest.fixture()
def tips(new_page, wiki, monkeypatch):
    """Opens /spaces as bob, who owns garden, its Manage… open; gives the
    page, Listed's "?" and its text."""
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1"), "bob": ("pw", "t2")})

    def open_tips(**context):
        page = new_page(**context)
        page.request.post("/login", form={"username": "bob", "password": "pw"})
        page.request.post("/spaces", form={"name": "garden", "title": "The garden", "members": "alice"})
        scripts = context.get("java_script_enabled", True)
        page.goto("/spaces", ready=scripts, settled=scripts)
        page.locator('li[data-space="garden"] .space-manage > summary').click()
        return page, page.get_by_role("button", name="About Listed", exact=True), page.get_by_text(ABOUT)
    return open_tips


def test_hover_opens_the_help_and_leaving_closes_it(tips):
    """It stays while the pointer is on the text; a click keeps it open
    after the pointer left."""
    page, button, text = tips()
    expect(text).to_be_hidden()
    button.hover()
    expect(text).to_be_visible()
    text.hover()
    page.wait_for_timeout(400)   # longer than it may be away
    expect(text).to_be_visible()
    page.mouse.move(2, 2)
    expect(text).to_be_hidden()
    button.hover()
    expect(text).to_be_visible()
    button.click()
    page.mouse.move(2, 2)
    page.wait_for_timeout(400)
    expect(text).to_be_visible()
    button.click()
    expect(text).to_be_hidden()


def test_escape_a_click_elsewhere_and_another_close_the_help(tips):
    page, button, text = tips()
    button.click()
    expect(text).to_be_visible()
    page.keyboard.press("Escape")
    expect(text).to_be_hidden()
    button.click()
    expect(text).to_be_visible()
    page.locator("h1").click()
    expect(text).to_be_hidden()
    button.click()
    page.get_by_role("button", name="About Members", exact=True).click()
    expect(page.get_by_text("At least one entry owns")).to_be_visible()
    expect(text).to_be_hidden()


def test_the_help_opens_by_key_and_is_named(tips):
    """Enter and Space open and close it, Tab goes on and closes it; it is
    a button by the name of what it explains, described by its text."""
    page, button, text = tips()
    expect(button).to_have_accessible_description(ABOUT + " They see nothing in it.")
    button.focus()
    expect(text).to_be_hidden()
    page.keyboard.press("Enter")
    expect(text).to_be_visible()
    page.keyboard.press("Space")
    expect(text).to_be_hidden()
    page.keyboard.press("Enter")
    page.keyboard.press("Tab")
    expect(text).to_be_hidden()
    expect(page.locator(".space-listed-form").get_by_role("button", name="Save")).to_be_focused()


def test_a_tap_opens_the_help_inside_a_phones_window(tips):
    """Every one of the page's stays between the window's sides, and its
    button takes a finger's tap 20px from its middle."""
    page, button, text = tips(**TOUCH_PHONE)
    width = page.viewport_size["width"]
    for one in page.locator(".help-tip:visible").all():
        one.tap()
        box = box_of(page.locator(".help-text:popover-open"))
        assert box["x"] >= 0 and box["x"] + box["width"] <= width, box
        at = box_of(one)
        assert box["y"] >= at["y"] + at["height"] or box["y"] + box["height"] <= at["y"], "over its button"
        page.keyboard.press("Escape")
    at = box_of(button)
    page.touchscreen.tap(at["x"] + at["width"] / 2, at["y"] + at["height"] / 2 - 20)
    expect(text).to_be_visible()
    # One at the window's right side: its text is moved in, whole.
    page.keyboard.press("Escape")
    button.evaluate("b => { b.style.position = 'fixed'; b.style.right = '4px'; b.style.top = '100px'; }")
    button.tap()
    box = box_of(text)
    assert box["x"] >= 0 and box["x"] + box["width"] <= width, box


@pytest.mark.parametrize("by", ["click", "tap", "Enter"])
def test_pressing_the_help_in_a_dialog_closes_neither(tips, by):
    """A dialog closes by a press on its backdrop, not by one that began in
    a help's text or on its button, wherever it ends."""
    page, button, text = tips(**(TOUCH_PHONE if by == "tap" else {}))
    dialog = page.locator("#shortcuts-modal")
    dialog.evaluate("(el, b) => { el.append(b, b.nextElementSibling); el.showModal(); }", button.element_handle())
    if by == "Enter":
        button.focus()
        page.keyboard.press("Enter")
    else:
        getattr(button, by)()
    expect(text).to_be_visible()
    text.tap() if by == "tap" else text.click()
    expect(dialog).to_be_visible()
    expect(text).to_be_visible()
    if by != "tap":
        for part in (text, button):
            part.hover()
            page.mouse.down()
            page.mouse.move(3, 3)
            page.mouse.up()
            expect(dialog).to_be_visible()
    page.mouse.click(3, 3)
    expect(dialog).to_be_hidden()


def test_the_help_opens_without_javascript(tips):
    page, button, text = tips(java_script_enabled=False)
    expect(text).to_be_hidden()
    button.click()
    expect(text).to_be_visible()
    page.keyboard.press("Escape")
    expect(text).to_be_hidden()
