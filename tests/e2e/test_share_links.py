"""A share link's page in the browser: its own small script draws what a page may
hold, without an account and with nothing else of the wiki's."""

import base64

from playwright.sync_api import expect

from conftest import PHONE, TOUCH_PHONE, box_of, wait_until
from tests import layout, settings
from tests.conftest import share_link

SHARED = """# Shared

Euler: $e^{i\\pi} + 1 = 0$

```mermaid
flowchart LR
  Write --> Search
```

```python
print("coloured")
```

![A dot](/uploads/main/dot.png)

![A sheet](/uploads/main/sheet.html)
"""
PNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=="
SHEET = "<!doctype html><h1>Sheet</h1><script>document.querySelector('h1').textContent = 'Ran'</script>"


def test_a_shared_page_draws_its_figures(page, wiki, monkeypatch):
    monkeypatch.setattr(settings, "ENV", {"ZONE_SHARE_LINKS": "on"})
    wiki.write("main/shared", SHARED)
    uploads = wiki.root / layout.uploads()
    uploads.mkdir(exist_ok=True)
    (uploads / "dot.png").write_bytes(base64.b64decode(PNG))
    (uploads / "sheet.html").write_text(SHEET)
    token = share_link(wiki.root, "main/shared", settings.TEST_USER)
    assert page.request.post("/logout").ok
    asked, failed = [], []
    page.on("request", lambda r: asked.append(r.url.split("/", 3)[3]))
    page.on("requestfailed", lambda r: failed.append(r.url))
    page.on("response", lambda r: failed.append(r.url) if r.status >= 400 else None)
    page.goto(f"/share/{token}")
    article = page.locator("article.page-content")
    expect(article.locator(".math-inline .katex")).to_have_count(1)
    expect(article.locator(".mermaid-diagram svg")).to_contain_text("Search")
    expect(article.locator("pre code.language-python.hljs")).to_have_count(1)
    expect(page.locator("h1")).to_have_text("Shared")
    # Its files by its own address, the HTML one in its frame, where no script runs.
    expect(article.locator("img")).to_have_js_property("naturalWidth", 1)
    expect(page.frame_locator("article iframe").locator("h1")).to_have_text("Sheet")
    page.wait_for_load_state("networkidle")
    assert failed == []
    files = [f"share/{token}/file/{name}" for name in ("dot.png", "sheet.html")]
    assert sorted(u for u in asked if not u.startswith("public/")) == [f"share/{token}", *files]


def test_a_shared_folder_is_read_from_its_start(page, wiki, monkeypatch):
    monkeypatch.setattr(settings, "ENV", {"ZONE_SHARE_LINKS": "on"})
    wiki.write("main/trip/index", "# The trip\n\nFirst [[trip/packing list|what to pack]].\n")
    wiki.write("main/trip/packing list", "# Packing\n\nA coat.\n")
    wiki.write("main/trip/days/one", "# Day one\n")
    token = share_link(wiki.root, "main/trip", settings.TEST_USER, folder=True)
    assert page.request.post("/logout").ok
    page.goto(f"/share/{token}")
    pages = page.get_by_role("navigation", name="Pages")
    expect(pages.get_by_role("link")).to_have_text(["Day one", "Packing"])
    page.locator("article").get_by_role("link", name="what to pack").click()
    expect(page.locator("h1")).to_have_text("Packing")
    page.get_by_role("link", name="All shared pages").click()
    expect(page.locator("h1")).to_have_text("The trip")
    pages.get_by_role("link", name="Day one").click()
    expect(page.locator("h1")).to_have_text("Day one")


def refused_and_unanswered(page, route, press, lost):
    """press's write refused, then without an answer: the dialog says so each
    time and stays; then it is let through."""
    for fault, words in ((lambda r: r.fulfill(status=409, content_type="text/plain", body="Not now"), "Not now"), (lambda r: r.abort(), lost)):
        page.route(route, fault)
        press()
        expect(page.locator("dialog[open]").get_by_role("alert")).to_contain_text(words)
        page.unroute(route)


def test_a_share_link_is_made_opened_and_revoked(page, new_page, wiki, monkeypatch):
    monkeypatch.setattr(settings, "ENV", {"ZONE_SHARE_LINKS": "on"})
    wiki.write("main/trip", "# The trip\n\nPack the quokka.\n")
    page.goto("/page/main/trip")
    page.locator(".page-menu-btn").first.click()
    page.get_by_role("menuitem", name="Share link…").click()
    dialog = page.get_by_role("dialog", name="Share link")
    expect(dialog.get_by_label("The link works for").locator("option:checked")).to_contain_text("30 days")
    make = dialog.get_by_role("button", name="Make the link")
    refused_and_unanswered(page, "**/spaces/main/links", make.click, "Can't tell whether the link was made")
    make.click()
    copy = dialog.get_by_role("button", name="Copy")
    expect(copy).to_be_focused()
    address = dialog.locator(".copy-line code").inner_text()

    stranger = new_page()
    assert stranger.request.post("/logout").ok
    stranger.goto(address)
    expect(stranger.locator("article")).to_contain_text("Pack the quokka.")

    # Closed, the page says who shares it, and the address is nowhere on it.
    with page.expect_navigation():
        page.keyboard.press("Escape")
    expect(page.locator(".page-shared")).to_be_visible()
    assert address.rsplit("/", 1)[1] not in page.content()

    page.on("dialog", lambda box: box.accept())
    page.locator(".page-menu-btn").first.click()
    page.get_by_role("menuitem", name="Share link…").click()
    revoke = dialog.get_by_role("button", name="Revoke the link until")
    refused_and_unanswered(page, "**/revoke", revoke.click, "Not known to be revoked")
    revoke.click()
    expect(revoke).to_have_count(0)
    assert stranger.request.get(address).status == 404
    # One revoked where it was just made: its address goes with it.
    make.click()
    expect(copy).to_be_visible()
    revoke.click()
    expect(copy).to_have_count(0)

    # Closed before the answer, the dialog opens again with it.
    held = []
    for route, press, answer, shown, links in (
            ("**/spaces/main/links", make, lambda r: r.abort(), dialog.get_by_role("alert"), 0),
            ("**/spaces/main/links", make, lambda r: r.continue_(), copy, 1),
            ("**/revoke", revoke, lambda r: r.abort(), dialog.get_by_role("alert"), 1)):
        page.route(route, lambda r: held.append(r))
        press.click()
        page.keyboard.press("Escape")
        expect(dialog).to_be_hidden()
        wait_until(page, lambda: held, settled=False)
        answer(held.pop())
        expect(shown).to_be_visible()
        expect(revoke).to_have_count(links)
        page.unroute(route)

    # Closed just before the answer is read: the browser tells of the closing later.
    page.evaluate("""() => {
      const text = Response.prototype.text;
      Response.prototype.text = async function () {
        const said = await text.call(this);
        const dialog = document.getElementById('share-link-dialog');
        dialog.addEventListener('close', () => { dialog.dataset.told = 'yes'; });
        dialog.close();
        return said;
      };
    }""")
    make.click()
    expect(page.locator("#share-link-dialog[data-told]")).to_be_visible()
    expect(copy).to_be_visible()


def test_a_folder_offers_its_share_link_on_a_phone(new_page, wiki, monkeypatch):
    monkeypatch.setattr(settings, "ENV", {"ZONE_SHARE_LINKS": "on"})
    wiki.write("main/trip/one", "# Day one\n")
    phone = new_page(**TOUCH_PHONE)
    phone.goto("/folder/main/trip")
    share = phone.get_by_role("button", name="Share link…")
    box = box_of(share)
    assert box["x"] + box["width"] <= PHONE["width"]
    share.click()
    dialog = phone.get_by_role("dialog", name="Share link")
    expect(dialog).to_contain_text("every page in main/trip/, also those added later")
    dialog.get_by_role("button", name="Make the link").click()
    expect(dialog.locator(".share-link-list li")).to_contain_text("The folder main/trip/, until")


def test_an_owner_revokes_a_link_under_manage(page, new_page, wiki, monkeypatch):
    monkeypatch.setattr(settings, "ENV", {"ZONE_SHARE_LINKS": "on"})
    wiki.write("main/trip", "# The trip\n\nPack the quokka.\n")
    wiki.write("main/plans/one", "# One\n")
    token, other = share_link(wiki.root, "main/trip", settings.TEST_USER), share_link(wiki.root, "main/plans", settings.TEST_USER, folder=True)
    stranger = new_page()
    assert stranger.request.post("/logout").ok
    assert stranger.request.get(f"/share/{token}").status == 200
    page.goto("/spaces")
    space = page.locator('[data-space="main"]')
    space.get_by_text("Manage…").click()
    links = space.locator(".space-shares")
    expect(links.get_by_role("listitem")).to_have_count(2)
    revoke = links.get_by_role("button", name="Revoke the link to main/trip until")
    page.on("dialog", lambda box: box.accept())
    page.route("**/revoke", lambda r: r.abort())
    revoke.click()
    expect(links.get_by_role("alert")).to_contain_text("Not known to be revoked")
    expect(revoke).to_be_focused()   # to try again
    page.unroute("**/revoke")
    revoke.click()
    expect(revoke).to_have_count(0)
    last = links.get_by_role("button", name="Revoke the link to main/plans/ until")
    expect(last).to_be_focused()
    assert stranger.request.get(f"/share/{token}").status == 404
    assert stranger.request.get(f"/share/{other}").status == 200
    last.click()
    expect(links).to_have_count(0)
    assert stranger.request.get(f"/share/{other}").status == 404


def test_a_late_revoke_leaves_the_focus_where_it_is(page, wiki, monkeypatch):
    monkeypatch.setattr(settings, "ENV", {"ZONE_SHARE_LINKS": "on"})
    for name in "abcd":
        wiki.write(f"main/{name}", "# A page\n")
        share_link(wiki.root, f"main/{name}", settings.TEST_USER)
    page.goto("/spaces")
    space = page.locator('[data-space="main"]')
    space.get_by_text("Manage…").click()
    rows = space.locator(".space-shares li")
    held = []
    page.on("dialog", lambda box: box.accept())
    page.route("**/revoke", lambda r: held.append(r))

    def press(row):
        with page.expect_request("**/revoke"):
            rows.nth(row).get_by_role("button").click()

    # Answered while a title is typed.
    press(0)
    title = space.get_by_label("Title")
    title.focus()
    held.pop().continue_()
    expect(rows).to_have_count(3)
    expect(title).to_be_focused()
    # Two at once: the first one answered goes to a Revoke that can be pressed.
    press(0)
    press(1)
    held.pop().continue_()
    expect(rows).to_have_count(2)
    expect(rows.nth(1).get_by_role("button")).to_be_focused()
    # The other one refused: the list keeps its row, and the focus stays.
    held.pop().abort()
    expect(space.get_by_role("alert")).to_contain_text("Not known to be revoked")
    expect(rows.nth(1).get_by_role("button")).to_be_focused()
