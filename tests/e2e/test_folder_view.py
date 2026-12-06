"""The folder view (docs/spec/navigation.md, The folder view): opened from
a page's breadcrumb, sorted by a link, and New page here."""
import os
import re
import time

from playwright.sync_api import expect


def test_a_folder_opens_from_the_breadcrumb_sorts_and_makes_a_page(page, wiki):
    wiki.write("recipes/index", "# Recipes\n\nWhat we cook.\n")
    wiki.write("recipes/bread", "# Bread\n\nFlour, water and salt.\n")
    wiki.write("recipes/apple-pie", "# Apple Pie\n\nGrandma's.\n")
    wiki.write("recipes/cakes/sponge", "# Sponge\n")
    old = time.time() - 3600
    os.utime(wiki.root / "recipes/apple-pie.md", (old, old))
    page.goto("/page/recipes/cakes/sponge")
    page.locator(".breadcrumb a", has_text="Recipes").click()
    expect(page).to_have_url(re.compile(r"/folder/recipes$"))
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
    expect(page.locator(".new-page-in")).to_have_text("In recipes/")
    page.locator("#page-name").fill("Soup")
    page.get_by_role("button", name="Create").click()
    expect(page).to_have_url(re.compile(r"/edit/recipes/soup$"))
    assert (wiki.root / "recipes/soup.md").exists()
