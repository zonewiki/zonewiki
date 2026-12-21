"""The Commit buttons (js/git.js): each commits the page and lands where it
says. Regression: html/template wrote the attribute data-on-success as a
script's string, so every Commit went on to /page/"reload" (Bad Request)
or /page/"/uncommitted" after committing."""

from playwright.sync_api import expect


def commit_open_page(page, wiki, path, text="New text."):
    wiki.write("main/garden", f"# Garden\n\n{text}\n")   # written, not committed
    page.goto(path)
    page.once("dialog", lambda d: d.accept())
    button = page.locator(".commit-file-form button")
    expect(button).to_have_count(1)
    # The page reloads or leaves once the commit is in: wait for that load.
    with page.expect_navigation(), page.expect_response("**/api/commit-file") as res:
        button.click()
    assert res.value.ok
    assert wiki.git("status", "--porcelain", "garden.md").strip() == ""


def test_commit_on_the_page_reloads_it(page, wiki):
    commit_open_page(page, wiki, "/page/main/garden")
    expect(page.locator(".page-changed")).not_to_contain_text("uncommitted")
    assert page.url.endswith("/page/main/garden")


def test_commit_from_the_uncommitted_list_goes_back_to_it(page, wiki):
    for path in ("/page/main/garden?from=uncommitted", "/diff-uncommitted/main/garden"):
        commit_open_page(page, wiki, path, text=path)
        page.wait_for_url("**/uncommitted")
        expect(page.locator("h1")).to_be_visible()
