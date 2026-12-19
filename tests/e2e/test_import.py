"""Import pages in a browser: found in the search list, a vault's zip
uploaded, its report read, Import, the folder's index opened, and the
whole import undone from Changes. And a new space's home, whose Import
pages opens the form with that space chosen; the form on a phone keeps to
the screen."""

from playwright.sync_api import expect

from tests import settings
from tests.conftest import notes_zip
from tests.e2e.conftest import PHONE, SCREENSHOT_DIR, settle


def test_upload_report_import_and_undo(page, wiki):
    page.goto("/page/index")
    page.keyboard.press("Control+p")
    page.locator("#modal-filter").fill("import")
    page.locator("#modal-page-list a", has_text="Import pages").first.click()
    page.wait_for_url("**/import")
    expect(page.get_by_role("heading", name="Import pages")).to_be_visible()
    page.get_by_label("Zip file").set_input_files({"name": "My Vault.zip", "mimeType": "application/zip",
                                                    "buffer": notes_zip(NOTES)})
    page.get_by_role("button", name="Upload").click()
    expect(page.get_by_role("heading", name="Import “My Vault”")).to_be_visible()
    expect(page.locator(".import-summary")).to_contain_text("2 pages and 1 file will go into the new folder my-vault/")
    expect(page.get_by_role("heading", name="Links to nothing")).to_be_visible()
    expect(page.locator(".import-lines")).to_contain_text("[[Nowhere]]")
    page.screenshot(path=str(SCREENSHOT_DIR / "import-report.png"))
    assert not (wiki.root / "my-vault").exists()
    page.get_by_role("button", name="Import", exact=True).click()
    page.wait_for_url("**/page/my-vault/index")
    expect(page.locator("article h2", has_text="Links to nothing")).to_be_visible()
    page.locator("article a", has_text="Garden").first.click()
    page.wait_for_url("**/page/my-vault/garden")
    expect(page.locator("article img")).to_have_attribute("src", "/_assets/pic.png")
    # Undone from Changes, whole: the pages, the file, the home's line.
    page.goto("/changes")
    row = page.locator(".changes-row").first
    expect(row).to_contain_text("Import 2 pages and 1 file from My Vault")
    row.get_by_role("button", name="Undo", exact=True).click()
    page.wait_for_url("**/changes?undone=**")
    assert not (wiki.root / "my-vault/garden.md").exists() and not (wiki.root / "_assets/pic.png").exists()
    assert "my-vault" not in wiki.read("index")



def test_a_new_spaces_home_leads_to_the_form_with_it_chosen(page, wiki, new_page):
    made = page.request.post("/spaces", form={"name": "garden", "title": "The garden", "members": ""}, max_redirects=0)
    assert made.status == 303
    page.goto("/groups/garden")
    page.wait_for_url("**/page/spaces/garden/index")
    box = page.locator(".space-import")
    expect(box).to_contain_text("This space has no pages yet.")
    page.screenshot(path=str(SCREENSHOT_DIR / "space-import.png"))
    box.get_by_role("link", name="Import pages").click()
    page.wait_for_url("**/import?for=group%3Agarden")
    expect(page.get_by_label("Space")).to_have_value("group:garden")
    expect(page.locator(".import-sources li")).to_have_count(3)
    page.screenshot(path=str(SCREENSHOT_DIR / "import-form.png"), full_page=True)
    phone = new_page(viewport=PHONE)
    phone.goto("/import")
    settle(phone)
    assert phone.evaluate("document.documentElement.scrollWidth") <= PHONE["width"]


def test_a_zip_over_upload_max_is_refused_before_it_is_sent(page, wiki, monkeypatch):
    """Chosen over upload-max: said under the field at once, and Upload sends
    nothing; a smaller zip chosen then clears it and goes."""
    monkeypatch.setattr(settings, "CONFIG_FILE", "upload-max = 2KB\n")
    page.goto("/import")
    field = page.get_by_label("Zip file")
    field.set_input_files({"name": "Big.zip", "mimeType": "application/zip", "buffer": b"x" * 3000})
    said = page.locator("#import-file-error")
    expect(said).to_have_text("“Big.zip” is 2.9 KB. The zip is too large: an upload may be at most 2 KB"
                              " (upload-max in the wiki's settings).")
    sent = []
    page.on("request", lambda r: sent.append(r.url) if r.method == "POST" else None)
    page.get_by_role("button", name="Upload").click()
    expect(field).to_be_focused()   # the submit handler ran, and stopped it
    assert sent == [] and page.url.endswith("/import")
    page.screenshot(path=str(SCREENSHOT_DIR / "import-too-big.png"))
    field.set_input_files({"name": "My Vault.zip", "mimeType": "application/zip", "buffer": notes_zip(NOTES)})
    expect(said).to_be_hidden()
    page.get_by_role("button", name="Upload").click()
    expect(page.get_by_role("heading", name="Import “My Vault”")).to_be_visible()


NOTES = {"My Vault/Garden.md": "# Garden\n\nSee [[Roses]], [[Nowhere]] and ![](pic.png).\n",
         "My Vault/Roses.md": "Red ones.\n", "My Vault/pic.png": b"\x89PNG\r\n\x1a\n"}
