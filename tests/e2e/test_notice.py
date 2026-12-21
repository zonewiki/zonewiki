"""The notice setting's line in a browser (docs/spec/users.md): across the
top, and what is fixed at the top moves down by its height, the editor
and the badges too, so it covers nothing."""

from playwright.sync_api import expect

from tests import settings
from tests.e2e.conftest import box_of
from tests.e2e.editor_driver import page_editor, switch_editor

NOTICE = "This demo is put back at every full hour"


def bottom(locator):
    box = box_of(locator)
    return box["y"] + box["height"]


def test_it_covers_nothing_on_a_page_or_in_the_editor(page, wiki, monkeypatch):
    monkeypatch.setattr(settings, "CONFIG_FILE", f"notice = {NOTICE}\n")
    wiki.write("main/garden", "# Garden\n\nBeds.\n")
    page.goto("/page/main/garden")
    notice = page.locator(".wiki-notice")
    expect(notice).to_have_text(NOTICE)
    box = box_of(notice)
    assert box["y"] == 0 and box["width"] == page.viewport_size["width"]
    assert box_of(page.locator("h1"))["y"] >= bottom(notice)
    assert box_of(page.locator(".breadcrumb"))["y"] >= bottom(notice)
    page.goto("/edit/main/garden")
    expect(page.locator(".wiki-notice")).to_have_text(NOTICE)
    assert box_of(page.locator(".breadcrumb"))["y"] >= bottom(page.locator(".wiki-notice"))
    assert box_of(page_editor(page).locator)["y"] >= bottom(page.locator(".wiki-notice"))


def test_the_badges_sit_under_it(page, wiki, monkeypatch):
    monkeypatch.setattr(settings, "CONFIG_FILE", f"notice = {NOTICE}\n")
    monkeypatch.setattr(settings, "USERS", {"demo": ("demo-pw", "")})
    page.request.post("/login", form={"username": "demo", "password": "demo-pw"})
    page.set_viewport_size({"width": 390, "height": 780})
    page.goto("/page/main/index")
    notice = page.locator(".wiki-notice")
    expect(notice).to_be_visible()
    assert box_of(page.locator(".top-badges"))["y"] >= bottom(notice)


def test_a_long_one_stays_one_line(page, wiki, monkeypatch):
    long = "Maintenance tonight from 22:00 to 23:00 UTC: save your work before then, " * 2
    monkeypatch.setattr(settings, "CONFIG_FILE", f"notice = {long.strip()}\n")
    page.set_viewport_size({"width": 390, "height": 780})
    page.goto("/page/main/index")
    notice = page.locator(".wiki-notice")
    assert box_of(notice)["height"] < 40
    expect(notice).to_have_attribute("title", long.strip())


def test_without_one_nothing_moves(page, wiki):
    page.goto("/page/main/index")
    at = box_of(page.locator(".breadcrumb"))["y"]
    page.goto("/edit/main/index")
    expect(page.locator(".wiki-notice")).to_have_count(0)
    assert box_of(page.locator(".breadcrumb"))["y"] == at


def test_the_editors_sticky_bars_and_preview_stay_under_it(page, wiki, monkeypatch):
    # Scrolled down a long page, the format bar, the preview beside it and
    # the visual editor's toolbar stick below the notice, never behind it,
    # and the preview's end can be seen.
    monkeypatch.setattr(settings, "CONFIG_FILE", f"notice = {NOTICE}\n")
    wiki.write("main/long", "# Long\n\n" + "".join(f"Line {i}.\n\n" for i in range(150)))
    page.goto("/edit/main/long")
    expect(page.locator(".preview-pane")).to_be_visible()
    page.evaluate("window.scrollTo(0, 1500)")
    notice = bottom(page.locator(".wiki-notice"))
    assert box_of(page.locator("#format-bar"))["y"] >= notice
    assert box_of(page.locator(".preview-pane"))["y"] >= notice
    assert bottom(page.locator(".preview-pane")) <= page.viewport_size["height"]
    switch_editor(page, "visual")
    expect(page.locator("#editor-form[data-surface=visual]")).to_have_count(1)
    page.evaluate("window.scrollTo(0, 1500)")
    assert box_of(page.locator(".zv-toolbar"))["y"] >= notice
