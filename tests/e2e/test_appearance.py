"""Settings, Appearance in a browser (The settings pages in
docs/spec/navigation.md): the chosen look against the device's, on the
screen's ground, the browser's own controls, code and a diagram, and on
paper, which is light whatever was chosen."""

import pytest
from playwright.sync_api import expect

from test_figures import expect_node_colours
from tests import settings

PAGE = """# Seed beds

```python
def sow(bed):
    return "sown"
```

- [ ] Water them

```mermaid
graph LR
  A[Seeds] --> B[Bed]
```
"""
GROUND = {"light": "rgb(246, 244, 238)", "dark": "rgb(7, 23, 27)"}


@pytest.fixture()
def seed_page(wiki, monkeypatch):
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "")})
    wiki.write("main/seeds", PAGE)

    def signed_in(new_page, **kw):
        page = new_page(**kw)
        page.request.post("/login", form={"username": "alice", "password": "pw"})
        return page
    return signed_in


def choose_theme(page, label):
    page.goto("/appearance")
    page.get_by_role("button", name=label).click()
    expect(page.get_by_role("button", name=label)).to_have_attribute("aria-pressed", "true")
    expect(page.locator(".theme-form [aria-pressed=true]")).to_have_count(1)


def looks(page):
    """What the page is drawn in: its ground, the browser's own parts and a keyword of code."""
    return page.evaluate("""() => [getComputedStyle(document.body).backgroundColor,
        getComputedStyle(document.querySelector('article input[type=checkbox]')).colorScheme,
        getComputedStyle(document.querySelector('.hljs-keyword')).color]""")


@pytest.mark.parametrize("device, label", [("light", "Dark"), ("dark", "Light")])
def test_the_choice_wins_over_the_device(new_page, seed_page, device, label):
    page = seed_page(new_page, color_scheme=device)
    chosen = label.lower()
    page.goto("/page/main/seeds")
    expect(page.locator(".hljs-keyword").first).to_be_visible()
    before, node_before = looks(page), expect_node_colours(page)
    assert before[0] == GROUND[device]

    choose_theme(page, label)
    page.goto("/page/main/seeds")
    expect(page.locator(".hljs-keyword").first).to_be_visible()
    after, node = looks(page), expect_node_colours(page)
    assert after[0] == GROUND[chosen] and node != node_before
    assert after[1] == ("dark" if chosen == "dark" else "normal")
    assert after[2] != before[2]
    # The device changing its mind changes nothing now.
    page.emulate_media(color_scheme=chosen)
    page.emulate_media(color_scheme=device)
    assert looks(page) == after and expect_node_colours(page) == node

    # Paper is light: its ground, its code, and the diagram once Print… drew it again.
    page.evaluate("window.print = () => { window.printed = true; }")
    page.locator(".page-menu-btn").click()
    page.get_by_role("menuitem", name="Print…").click()
    page.wait_for_function("window.printed")
    expect_node_colours(page, on_paper=True)
    page.emulate_media(media="print", color_scheme=device)
    ground, controls, keyword = looks(page)
    assert (ground, controls) == ("rgb(255, 255, 255)", "normal")
    assert keyword == (after if chosen == "light" else before)[2]
    page.emulate_media(media="screen", color_scheme=device)
    page.evaluate("window.dispatchEvent(new Event('afterprint'))")
    assert expect_node_colours(page) == node

    # Automatic gives the page back to the device.
    choose_theme(page, "Automatic")
    page.goto("/page/main/seeds")
    expect(page.locator(".hljs-keyword").first).to_be_visible()
    assert looks(page) == before


def test_the_choice_needs_no_javascript(new_page, seed_page):
    page = seed_page(new_page, color_scheme="light", java_script_enabled=False)
    page.goto("/appearance", ready=False, settled=False)   # no page code runs to be ready
    expect(page.locator("body")).to_have_css("background-color", GROUND["light"])
    page.get_by_role("button", name="Dark").click()
    expect(page.get_by_role("button", name="Dark")).to_have_attribute("aria-pressed", "true")
    expect(page.locator("body")).to_have_css("background-color", GROUND["dark"])
