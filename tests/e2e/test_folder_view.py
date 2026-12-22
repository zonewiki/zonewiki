"""The folder view (docs/spec/navigation.md, The folder view): opened from
a page's breadcrumb, sorted by a link, and New page here."""
import os
import re
import time

from playwright.sync_api import expect


def test_a_folder_opens_from_the_breadcrumb_sorts_and_makes_a_page(page, wiki):
    wiki.write("main/recipes/index", "# Recipes\n\nWhat we cook.\n")
    wiki.write("main/recipes/bread", "# Bread\n\nFlour, water and salt.\n")
    wiki.write("main/recipes/apple-pie", "# Apple Pie\n\nGrandma's.\n")
    wiki.write("main/recipes/cakes/sponge", "# Sponge\n")
    old = time.time() - 3600
    os.utime(wiki.root / "main/recipes/apple-pie.md", (old, old))
    page.goto("/page/main/recipes/bread")
    page.locator(".breadcrumb a", has_text="Recipes").click()
    expect(page).to_have_url(re.compile(r"/folder/main/recipes$"))
    titles = page.locator(".folder-pages li a")
    expect(titles).to_have_text(["Recipes", "Apple Pie", "Bread"])
    expect(page.locator(".folder-folders li")).to_have_count(1)
    expect(page.locator(".folder-folders li")).to_contain_text("1 page")
    expect(page.locator(".folder-pages li").nth(2)).to_contain_text("Flour, water and salt.")

    page.get_by_role("link", name="last edit").click()
    expect(titles).to_have_text(["Recipes", "Bread", "Apple Pie"])
    page.get_by_role("link", name="name").click()
    expect(titles).to_have_text(["Recipes", "Apple Pie", "Bread"])

    page.get_by_role("link", name="New page here").click()
    expect(page.locator(".new-page-in")).to_have_text("In main/recipes/")
    page.locator("#page-name").fill("Soup")
    page.get_by_role("button", name="Create").click()
    expect(page).to_have_url(re.compile(r"/edit/main/recipes/soup$"))
    assert (wiki.root / "main/recipes/soup.md").exists()


def test_an_old_copys_line_takes_its_parameters_out_of_the_address(page, wiki):
    """After a move that kept its old copy the view says so once: its
    parameters, which name the old place, leave the address, the others
    stay, and a reload says it no more. The trail (Recently visited, where
    Delete… goes back to) keeps the address without them."""
    wiki.write("main/projects/plan", "# Plan\n")
    for view in ("/folder/main/projects", "/page/main/projects/plan", "/edit/main/projects/plan"):
        page.goto(f"{view}?old_copy=left&old_at=main/old/plan&x=1")
        expect(page.locator(".old-copy")).to_contain_text("its old copy is still at")
        page.wait_for_url(f"**{view}?x=1")
        trail = page.evaluate("JSON.parse(sessionStorage.getItem('zoneHistory')).pages")
        assert trail[-1]["url"] == f"{view}?x=1"   # before the reload, which records it anew
        page.reload()
        expect(page.locator(".old-copy")).to_have_count(0)
