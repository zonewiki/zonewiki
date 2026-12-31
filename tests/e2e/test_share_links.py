"""A share link's page in the browser: its own small script draws what a page may
hold, without an account and with nothing else of the wiki's."""

import base64

from playwright.sync_api import expect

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
