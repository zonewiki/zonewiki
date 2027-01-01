"""Getting started in a browser: a new wiki's empty home page shows the
panel, on a phone too without a page wider than the screen; Add example
pages opens the tour, whose pages render (a diagram, a task list), and an
undo from Changes brings the panel back. With nobody in the main space an
admin has it on the private home."""

from playwright.sync_api import expect

from tests import layout, settings
from tests.e2e.conftest import PHONE, settle, sign_in, wait_until


def test_the_panel_the_tour_and_undo(page, wiki):
    wiki.write("main/index", "# Home\n\n")
    wiki.git("commit", "-qam", "Create index")
    page.goto("/page/main/index")
    panel = page.locator(".getting-started")
    expect(panel.get_by_role("heading", name="Getting started")).to_be_visible()
    panel.get_by_text("Markdown in a minute").click()
    expect(panel.locator("table")).to_be_visible()
    panel.get_by_role("button", name="Add example pages").click()
    page.wait_for_url("**/page/main/tour/index")
    expect(page.locator(".getting-started")).to_have_count(0)
    page.locator("article a", has_text="Writing a page").click()
    page.wait_for_url("**/page/main/tour/writing")
    expect(page.locator("article .markdown-alert-note")).to_be_visible()
    expect(page.locator("article svg[id^=mermaid]")).to_be_visible()
    page.goto("/page/main/tour/tasks")
    expect(page.locator("article .tasks-app, article [id^=tasks-app]").first).to_be_visible()
    settle(page)
    # One undo, from Changes: the tour gone, the panel back.
    page.goto("/changes")
    row = page.locator(".changes-row").first
    expect(row).to_contain_text("Add the example pages")
    row.get_by_role("button", name="Undo", exact=True).click()
    page.wait_for_url("**/changes?undone=**")
    assert not (wiki.root / "main/tour/index.md").exists()
    page.goto("/page/main/index")
    expect(page.locator(".getting-started")).to_be_visible()


def test_on_a_phone_it_fits(new_page, wiki):
    wiki.write("main/index", "# Home\n\n")
    wiki.git("commit", "-qam", "Create index")
    pg = new_page(viewport=PHONE)
    pg.goto("/page/main/index")
    expect(pg.locator(".getting-started")).to_be_visible()
    pg.get_by_text("Markdown in a minute").click()
    assert pg.evaluate("document.documentElement.scrollWidth") <= PHONE["width"]


def test_the_buttons_hold_their_words(page, wiki):
    """Each step's label wraps inside its button, whatever the width."""
    wiki.write("main/index", "# Home\n\n")
    wiki.git("commit", "-qam", "Create index")
    page.goto("/page/main/index")
    buttons = page.locator(".getting-started-steps .btn")
    expect(buttons.first).to_be_visible()
    for width in (1280, 800, 600, 390, 320):
        page.set_viewport_size({"width": width, "height": 800})
        over = buttons.evaluate_all("""els => els.filter(b => {
            const words = document.createRange();
            words.selectNodeContents(b);
            const w = words.getBoundingClientRect(), box = b.getBoundingClientRect();
            return w.left < box.left || w.right > box.right || w.top < box.top || w.bottom > box.bottom;
        }).map(b => b.textContent)""")
        assert over == [], width


def test_on_the_private_home_while_nobody_is_in_main(page, wiki, monkeypatch):
    """The panel's words fit a phone, the tour's links lead on inside the
    private folder, and a note moved with no folder named is previewed, and
    lands, there."""
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1")})
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"role": "admin"}})
    main = wiki.root / layout.member_list("main")
    main.parent.mkdir(parents=True, exist_ok=True)
    main.write_text("members =\n")
    main.chmod(0o600)
    sign_in(page, "alice")
    wait_until(page, lambda: "/home/index" in page.request.get("/").url)   # the list is taken up
    page.goto("/")
    page.wait_for_url("**/page/~/alice/home/index")
    panel = page.locator(".getting-started")
    expect(panel.get_by_role("link", name="Add the main space…")).to_be_visible()
    page.set_viewport_size(PHONE)
    assert page.evaluate("document.documentElement.scrollWidth") <= PHONE["width"]
    panel.get_by_role("button", name="Add example pages").click()
    page.wait_for_url("**/page/~/alice/home/tour/index")
    page.locator("article a", has_text="Linking pages").click()
    page.wait_for_url("**/page/~/alice/home/tour/linking")
    note = "~/alice/home/2026-10-08_14-03-11_alex-notes"
    wiki.write(note, "# Alex notes\n\nText.\n")
    page.goto(f"/page/{note}?promote_to=")   # back from a refusal: the dialog open
    expect(page.locator("#promote-folder")).to_have_attribute("placeholder", "(your private folder)")
    page.locator("#promote-name").fill("Alex sync")
    expect(page.locator("#promote-slug")).to_have_text("~/alice/home/alex-sync")
    expect(page.locator("#promote-link-from")).to_have_value("~/alice/home/index")
    page.locator("#promote-link-from").fill("")
    page.locator("#page-promote-dialog").get_by_role("button", name="Move").click()
    page.wait_for_url("**/page/~/alice/home/alex-sync")
