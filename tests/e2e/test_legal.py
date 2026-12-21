"""The imprint and privacy links in a browser (docs/spec/users.md): under
the login form, on a phone too, and under a page for a public wiki's visitor."""

from playwright.sync_api import expect

from tests import settings
from tests.e2e.conftest import PHONE, box_of
from tests.e2e.test_layout import horizontal_overflow

BOTH = "imprint = https://example.org/imprint.html\nprivacy = /page/main/privacy\n"


def test_under_the_login_form_on_a_phone(new_page, wiki, monkeypatch):
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "")})
    monkeypatch.setattr(settings, "CONFIG_FILE", BOTH)
    pg = new_page(viewport=PHONE)
    pg.goto("/login")
    imprint, privacy = pg.get_by_role("link", name="Imprint"), pg.get_by_role("link", name="Privacy")
    expect(imprint).to_have_attribute("href", "https://example.org/imprint.html")
    expect(privacy).to_have_attribute("href", "/page/main/privacy")
    form, a, b = box_of(pg.locator(".login-form")), box_of(imprint), box_of(privacy)
    assert a["y"] >= form["y"] + form["height"] and abs(a["y"] - b["y"]) < 2 and a["x"] + a["width"] < b["x"]
    assert horizontal_overflow(pg) <= 0
    # Signed in, they are gone.
    pg.fill("[name=username]", "alice")
    pg.fill("[name=password]", "pw")
    pg.get_by_role("button", name="Sign in").click()
    expect(pg.locator("h1")).to_be_visible()
    expect(pg.locator(".wiki-legal")).to_have_count(0)


def test_under_a_page_for_a_public_wikis_visitor(page, wiki, monkeypatch):
    # A public wiki's visitor, who isn't signed in, has them under the page;
    # whoever is signed in has neither, in the editor too.
    monkeypatch.setattr(settings, "CONFIG_FILE", BOTH)
    monkeypatch.setattr(settings, "ENV", {"ZONE_PUBLIC": "view"})
    wiki.write("main/garden", "# Garden\n\nBeds.\n")
    assert page.request.post("/logout").ok
    page.goto("/page/main/garden")
    expect(page.locator("a:visible", has_text="Sign in")).to_have_count(1)   # a visitor
    text, legal = box_of(page.locator("article").first), box_of(page.locator(".wiki-legal"))
    assert legal["y"] >= text["y"] + text["height"]
    expect(page.get_by_role("link", name="Imprint")).to_have_attribute("href", "https://example.org/imprint.html")
    page.request.post("/login", form={"username": settings.TEST_USER, "password": settings.USERS[settings.TEST_USER][0]})
    page.goto("/page/main/garden")
    expect(page.locator("article.page-content")).to_contain_text("Beds.")
    expect(page.locator(".wiki-legal")).to_have_count(0)
    page.goto("/edit/main/garden")
    expect(page.locator("#editor-form")).to_be_visible()
    expect(page.locator(".wiki-legal")).to_have_count(0)
