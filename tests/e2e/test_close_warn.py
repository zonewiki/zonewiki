"""Editor: closing the tab while the text isn't confirmed saved asks the
browser's own "Leave site?" first (docs/spec/editor.md, Auto-save on
navigate away); once it is saved, or Done or a followed link settles it,
nothing asks."""

import re

import pytest
from playwright.sync_api import expect

from editor_driver import page_editor


def close_warn_asked(page):
    """Whether the browser asked before the page closed (a beforeunload
    dialog, accepted so that it closes). Chromium shows one only after a
    user gesture on the page: typing counts."""
    asked = close_warn_watch(page)
    with page.expect_event("close"):
        page.close(run_before_unload=True)
    return asked == ["beforeunload"]


def close_warn_watch(page):
    """The dialogs the page shows from now on, each accepted: a list of
    their types, filled as they come."""
    seen = []

    def on(dialog):
        seen.append(dialog.type)
        dialog.accept()
    page.on("dialog", on)
    return seen


def close_warn_type(page, slug, text):
    page.goto(f"/edit/{slug}")
    page_editor(page)
    page.keyboard.press("Control+End")
    page.keyboard.type(text)


@pytest.mark.both_surfaces
def test_close_warn_asks_when_closed_before_the_save(page, wiki):
    wiki.write("main/draft", "# Draft\n\n")
    close_warn_type(page, "main/draft", "typed")
    assert close_warn_asked(page)


@pytest.mark.both_surfaces
def test_close_warn_quiet_once_the_save_is_confirmed(page, wiki):
    wiki.write("main/draft", "# Draft\n\n")
    close_warn_type(page, "main/draft", "typed")
    expect(page.locator("#save-dot")).not_to_have_class(re.compile("unsaved"), timeout=6000)
    assert not close_warn_asked(page)


def test_close_warn_asks_after_a_failed_save(page, wiki):
    wiki.write("main/draft", "# Draft\n\n")
    page.route("**/api/save/main/**", lambda r: r.fulfill(status=500, body="oops"))
    close_warn_type(page, "main/draft", "typed")
    expect(page.locator("#save-failed")).to_be_visible(timeout=6000)
    assert close_warn_asked(page)


def test_close_warn_quiet_when_nothing_was_typed(page, wiki):
    wiki.write("main/draft", "# Draft\n\n")
    page.goto("/edit/main/draft")
    page_editor(page)
    # A gesture on the page, so that Chromium would show the prompt.
    page.locator("#editor-preview").click()
    assert not close_warn_asked(page)


@pytest.mark.both_surfaces
def test_close_warn_quiet_on_done(page, wiki):
    wiki.write("main/draft", "# Draft\n\n")
    seen = close_warn_watch(page)
    close_warn_type(page, "main/draft", "typed")
    page.get_by_role("button", name="Done").click()
    page.wait_for_url("**/page/main/draft")
    assert seen == []


def test_close_warn_quiet_on_a_followed_wikilink(page, wiki):
    wiki.write("main/plain", "# Plain\n\nSee [[other]]")
    wiki.write("main/other", "# Other\n")
    seen = close_warn_watch(page)
    close_warn_type(page, "main/plain", " now")
    for _ in range(7):
        page.keyboard.press("ArrowLeft")
    page.keyboard.press("Enter")
    page.wait_for_url("**/page/main/other")
    assert seen == []
    assert wiki.read("main/plain") == "# Plain\n\nSee [[other]] now"
