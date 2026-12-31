"""Import pages in a browser: found in the search list, a vault's zip
uploaded with its progress shown, its report read, Import busy while it
runs, the folder's index opened, and the whole import undone from
Changes; a refused upload said in the form, what was typed kept. And a
new space's home, whose Import pages opens the form with that space
chosen; the form on a phone keeps to the screen."""

import re

import pytest
from playwright.sync_api import expect

from tests import layout, settings
from tests.conftest import notes_zip
from tests.e2e.conftest import PHONE, settle, wait_until


def test_upload_report_import_and_undo(page, wiki):
    page.goto("/page/main/index")
    page.keyboard.press("Control+p")
    page.locator("#modal-filter").fill("import")
    page.locator("#modal-page-list a", has_text="Import pages").first.click()
    page.wait_for_url("**/import")
    expect(page.get_by_role("heading", name="Import pages")).to_be_visible()
    page.get_by_label("Zip file").set_input_files({"name": "My Vault.zip", "mimeType": "application/zip",
                                                    "buffer": notes_zip(NOTES)})
    # The upload held at the server's door: the bar shows, Upload waits.
    held = []
    page.route("**/import", lambda route: held.append(route) if route.request.method == "POST" else route.continue_())
    page.get_by_role("button", name="Upload").click()
    bar = page.get_by_role("progressbar")
    expect(bar).to_be_visible()
    expect(page.locator("#import-progress-text")).to_have_text(re.compile(r"Uploading: \d+% \(.+ of .+\)|Unpacking and checking …"))
    expect(page.get_by_role("button", name="Upload")).to_be_disabled()
    held[0].continue_()
    page.wait_for_url(re.compile(r"/import\?id=[0-9a-f]{32}$"))
    page.unroute("**/import")
    expect(page.get_by_role("heading", name="Import “My Vault”")).to_be_visible()
    expect(page.locator(".import-summary")).to_contain_text("2 pages and 1 file will go into the new folder main/my-vault/")
    expect(page.get_by_role("heading", name="Links to nothing")).to_be_visible()
    expect(page.locator(".import-lines")).to_contain_text("[[Nowhere]]")
    assert not (wiki.root / "main/my-vault").exists()
    # Import busy while it runs, no second click: seen with its post kept
    # back (a navigation under way holds every locator), then sent.
    apply = page.locator('form[action="/import/apply"]')
    apply.evaluate("f => f.addEventListener('submit', e => e.preventDefault())")
    page.get_by_role("button", name="Import", exact=True).click()
    expect(page.get_by_role("button", name="Importing …")).to_be_disabled()
    expect(page.get_by_role("button", name="Cancel")).to_be_disabled()
    apply.evaluate("f => f.submit()")
    page.wait_for_url("**/page/main/my-vault/index")
    expect(page.locator("article h2", has_text="Links to nothing")).to_be_visible()
    page.locator("article a", has_text="Garden").first.click()
    page.wait_for_url("**/page/main/my-vault/garden")
    expect(page.locator("article img")).to_have_attribute("src", layout.upload_url(layout.MAIN, "pic.png"))
    # Undone from Changes, whole: the pages, the file, the home's line.
    page.goto("/changes")
    row = page.locator(".changes-row").first
    expect(row).to_contain_text("Import 2 pages and 1 file from My Vault")
    row.get_by_role("button", name="Undo", exact=True).click()
    page.wait_for_url("**/changes?undone=**")
    assert not (wiki.root / "main/my-vault/garden.md").exists() and not (wiki.root / layout.uploads(layout.MAIN, "pic.png")).exists()
    assert "my-vault" not in wiki.read("main/index")



@pytest.mark.parametrize("taken", [True, False], ids=["taken in", "sent to a sign-in page"])
def test_an_upload_answered_late_leaves_the_open_dialog_alone(page, wiki, taken):
    """A new note's dialog opened while the zip is on its way: what is typed
    in it stays, and the form links to the report, or says it wasn't taken."""
    page.goto("/import")
    page.get_by_label("Zip file").set_input_files({"name": "Vault.zip", "mimeType": "application/zip", "buffer": notes_zip(NOTES)})
    held = []
    page.route("**/import", lambda route: held.append(route) if route.request.method == "POST" else route.continue_())
    page.get_by_role("button", name="Upload").click()
    wait_until(page, lambda: held, settled=False)
    page.keyboard.press("c")
    page.keyboard.press("n")
    title = page.locator("#new-note-title")
    title.fill("Pears")
    if taken:
        held[0].continue_()
    else:
        held[0].fulfill(status=302, headers={"Location": "/help"})
    said = "The zip is taken in: the page links to its report." if taken else "The zip wasn’t taken in: you are signed out."
    expect(page.locator(".raw-toast")).to_contain_text(said)
    expect(title).to_have_value("Pears")
    page.locator("#new-note-cancel").click()
    if taken:
        page.get_by_role("link", name="Open its report").click()
        expect(page.get_by_role("heading", name="Import “My Vault”")).to_be_visible()
    else:
        expect(page.locator("#import-error")).to_contain_text(said)


def test_a_refused_upload_is_said_in_the_form_with_what_was_typed(page, wiki):
    """Refused by the server (not a zip of notes): said in the form's error
    line, on the same page, the folder typed still there."""
    page.goto("/import")
    page.get_by_label("Zip file").set_input_files({"name": "Notes.zip", "mimeType": "application/zip",
                                                    "buffer": b"just some text, no zip"})
    page.get_by_label("Folder").fill("from/home")
    page.get_by_role("button", name="Upload").click()
    expect(page.locator("#import-error")).to_contain_text("not a zip of notes")
    expect(page.get_by_label("Folder")).to_have_value("from/home")
    expect(page.locator("#import-progress")).to_be_hidden()
    expect(page.get_by_role("button", name="Upload")).to_be_enabled()
    assert page.url.endswith("/import")


def test_the_servers_work_shows_how_far_it_is_and_cancels(page, wiki):
    """What the server says of its work shows as a count, the page's
    address the upload's, also when the browser shows the page again that it
    kept (Back); Cancel leaves the form as it was, nothing waiting."""
    page.goto("/import")
    page.get_by_label("Zip file").set_input_files({"name": "Vault.zip", "mimeType": "application/zip", "buffer": notes_zip(NOTES)})
    page.get_by_label("Folder").fill("from/home")
    said = {"step": "Unpacking", "done": 8200, "total": 14000, "unit": "files"}
    page.route("**/import/progress?*", lambda route: route.fulfill(json=said))
    page.get_by_role("button", name="Upload").click()
    text = page.locator("#import-progress-text")
    expect(text).to_have_text("Unpacking: 8,200 of 14,000 files")
    expect(page.get_by_role("progressbar")).to_have_attribute("value", "58")
    expect(page).to_have_url(re.compile(r"/import\?id=[0-9a-f]{32}$"))
    page.evaluate("window.dispatchEvent(new PageTransitionEvent('pageshow', {persisted: true}))")
    expect(page.get_by_role("progressbar")).to_be_visible()
    expect(page.get_by_role("button", name="Upload")).to_be_disabled()
    page.get_by_role("button", name="Cancel").click()
    expect(page.locator("#import-progress")).to_be_hidden()
    expect(page.get_by_role("button", name="Upload")).to_be_enabled()
    expect(page.get_by_label("Folder")).to_have_value("from/home")
    expect(page).to_have_url(re.compile(r"/import$"))
    wait_until(page, lambda: not list((wiki.root / ".zone/imports").glob("*")))


def test_an_uploads_page_reloaded_follows_it_to_its_report(page, wiki):
    """Signed out while the zip is worked on, the form says so and the page
    keeps the upload's address for the reload; reloaded, the page shows the
    count, waits with the report while a dialog is open, and links to it."""
    page.goto("/import")
    page.get_by_label("Zip file").set_input_files({"name": "Vault.zip", "mimeType": "application/zip", "buffer": notes_zip(NOTES)})
    said = [None]   # what the server says of its work: a sign-in page, a step, or its own answer
    page.route("**/import/progress?*", lambda route: route.fallback() if said[0] == "its own" else route.fulfill(json=said[0])
               if said[0] else route.fulfill(status=302, headers={"Location": "/help"}))
    page.get_by_role("button", name="Upload").click()
    expect(page.locator("#import-error")).to_contain_text("You are signed out")
    expect(page).to_have_url(re.compile(r"/import\?id=[0-9a-f]{32}$"))

    # This small zip's work is over by now, so the page is put together as
    # import.html shows it while it runs (TestAnImportsWorkKeepsZonewikiUp
    # holds the server to these attributes).
    address = page.url
    id = address.split("=")[1]
    form = page.request.get("/import").text()
    bar = re.search(r'<div class="import-progress".*?</div>', form, re.S)[0]
    working = f'''{bar}<form method="post" action="/import/cancel" id="import-working" data-progress="/import/progress?id={id}">
        <button type="submit" class="btn">Cancel</button></form>'''
    form = re.sub(r'<form class="new-page-form import-form".*?</form>', lambda _: working, form, flags=re.S)
    assert "import-working" in form
    said[0] = {"step": "Checking the pages", "done": 1, "total": 4, "unit": "pages"}
    shown = lambda route: route.fulfill(body=form, content_type="text/html")
    page.route(address, shown)
    page.reload()
    expect(page.locator("#import-progress-text")).to_have_text("Checking the pages: 1 of 4 pages")
    page.keyboard.press("c")
    page.keyboard.press("n")
    page.locator("#new-note-title").fill("Pears")
    page.unroute(address, shown)
    said[0] = "its own"
    expect(page.locator(".raw-toast")).to_contain_text("The zip is taken in: the page links to its report.")
    expect(page.locator("#new-note-title")).to_have_value("Pears")
    page.locator("#new-note-cancel").click()
    page.get_by_role("link", name="Open its report").click()
    expect(page.get_by_role("heading", name="Import “My Vault”")).to_be_visible()


def test_a_form_come_back_with_no_space_chosen_asks_for_one(page, wiki):
    """Sent without the form's script, for a space that is gone: the browser
    sends the form again only once a Space is chosen, the main space as any
    other."""
    page.goto("/import")
    page.evaluate("""() => {
        const form = document.querySelector('.import-form');
        form.querySelector('[name=private]')?.remove();
        const gone = Object.assign(document.createElement('input'), {type: 'hidden', name: 'for', value: 'group:gone'});
        form.querySelector('[name=for]')?.remove();
        form.append(gone);
        form.submit();   // past the script, as a browser without it
    }""")
    space = page.get_by_label("Space", exact=True)
    expect(page.locator("#import-error")).to_contain_text("choose another Space")
    assert space.evaluate("el => [el.selectedIndex, el.checkValidity()]") == [0, False]
    space.select_option(index=1)
    assert space.evaluate("el => [el.value, el.checkValidity()]") == [layout.MAIN, True]


def test_a_new_spaces_home_leads_to_the_form_with_it_chosen(page, wiki, new_page):
    made = page.request.post("/spaces", form={"name": "garden", "title": "The garden", "members": ""}, max_redirects=0)
    assert made.status == 303
    page.goto("/groups/garden")
    page.wait_for_url("**/page/garden/index")
    box = page.locator(".space-import")
    expect(box).to_contain_text("This space has no pages yet.")
    box.get_by_role("link", name="Import pages").click()
    page.wait_for_url("**/import?for=group%3Agarden")
    expect(page.get_by_label("Space", exact=True)).to_have_value("group:garden")
    expect(page.locator(".import-sources li")).to_have_count(3)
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
    field.set_input_files({"name": "My Vault.zip", "mimeType": "application/zip", "buffer": notes_zip(NOTES)})
    expect(said).to_be_hidden()
    page.get_by_role("button", name="Upload").click()
    expect(page.get_by_role("heading", name="Import “My Vault”")).to_be_visible()


NOTES = {"My Vault/Garden.md": "# Garden\n\nSee [[Roses]], [[Nowhere]] and ![](pic.png).\n",
         "My Vault/Roses.md": "Red ones.\n", "My Vault/pic.png": b"\x89PNG\r\n\x1a\n"}
