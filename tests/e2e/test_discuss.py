"""Discussing a page in the browser (docs/spec/tasks.md, Discussing a
page): Discuss… in a page's ⋯ menu and the speech bubble by a heading open
the new-task dialog with the link to the page or section, and what is
selected as a quote; the dialog asks for a list others see; the page then
lists the point without a reload, and opens it where the reader is."""

import json

import pytest
from playwright.sync_api import expect

from conftest import make_list
from editor_driver import task_notes
from tests import layout
from tests import said as say
from tests import settings

GARDEN = "# Garden\n\n## Beds\n\nSoil from the old heap.\n\n## Paths\n\nGravel.\n"


@pytest.fixture()
def alice(page, wiki, monkeypatch):
    """The browser, signed in as alice, who is in the group dev; bob is
    another user. A shared page, a page of the group, the shared list team."""
    monkeypatch.setattr(settings, "USERS", {name: ("pw", "") for name in ("alice", "bob")})
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"groups": "dev"}})
    wiki.write("main/garden", GARDEN)
    wiki.write(layout.space("dev", "plan"), "# Plan\n\n## Goals\n\nShip.\n")
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    make_list(page, "team")
    return page


def discuss(page):
    """Discuss… from the page's ⋯ menu; the dialog it opens."""
    page.locator(".page-header-actions .page-menu-btn").click()
    page.get_by_role("menuitem", name="Discuss…").click()
    modal = page.locator("#task-edit-modal")
    expect(modal).to_be_visible()
    return modal


def tasks(page):
    return page.request.get("/api/tasks").json()


def select_soil(page):
    """Select the paragraph under Beds, as a reader does with the mouse."""
    page.evaluate("""() => {
        const p = [...document.querySelectorAll('article.page-content p')].find(p => p.textContent.includes('Soil'));
        const range = document.createRange();
        range.selectNodeContents(p);
        const sel = getSelection();
        sel.removeAllRanges();
        sel.addRange(range);
    }""")


def test_discuss_makes_a_task_that_links_to_the_page(alice):
    alice.set_viewport_size({"width": 1200, "height": 800})   # the sections at the page's end: no right column
    alice.goto("/page/main/garden")
    expect(alice.locator("#task-backlinks")).to_have_count(0)
    modal = discuss(alice)
    # The link to the page is there; the point is the title.
    task_notes(modal).expect_text("[[/main/garden]]\n")
    title = modal.locator("#task-edit-title")
    expect(title).to_be_focused()
    expect(title).to_have_attribute("placeholder", "Your point, e.g. Is this still right?")
    # A point is for the page's readers: the List field asks, and a list only alice sees is off.
    target = modal.locator("#task-edit-target")
    expect(target).to_have_text("A point on a page is for its readers: choose a list in List.")
    lists = modal.locator("#task-edit-list")
    expect(lists).to_be_visible()
    expect(lists.locator("option", has_text="Inbox")).to_have_attribute("title", "Only you see it: a point on a page is for its readers")
    assert lists.locator("option", has_text="Inbox").evaluate("o => o.disabled")
    title.fill("Is the soil still right?")
    modal.get_by_role("button", name="Save", exact=True).click()
    expect(modal).to_be_visible()                       # not saved into her Inbox
    assert tasks(alice) == []
    lists.select_option("team")
    expect(target).to_have_text(say.adds_to(say.MAIN_SEES, "team"))
    modal.get_by_role("button", name="Save", exact=True).click()
    expect(modal).to_be_hidden()
    # The page lists it at once, without a reload.
    linked = alice.locator("#task-backlinks li a[data-task]")
    expect(linked).to_have_text("Is the soil still right?")
    expect(alice.locator('.rail-links [data-id="task-backlinks"] a[data-task]')).to_have_text("Is the soil still right?")   # and its copy
    made, = tasks(alice)
    assert made["list"] == "team" and made["description"].strip() == "[[/main/garden]]" and not made.get("start_date")
    # It opens where the reader is, and what is said there shows on the page.
    linked.click()
    expect(modal).to_be_visible()
    expect(modal.locator("#task-edit-title")).to_have_value("Is the soil still right?")
    assert alice.url.endswith("/page/main/garden")
    alice.keyboard.press("Escape")
    expect(modal).to_be_hidden()


def test_a_headings_bubble_discusses_its_section_and_quotes_the_selection(alice):
    alice.goto("/page/main/garden")
    # What is selected in the section goes along as a quote.
    select_soil(alice)
    beds = alice.locator("article h2#beds")
    beds.hover()
    bubble = beds.locator(".heading-discuss")
    expect(bubble).to_have_attribute("title", "Discuss this section")
    bubble.click()
    modal = alice.locator("#task-edit-modal")
    expect(modal).to_be_visible()
    task_notes(modal).expect_text("[[/main/garden#Beds]]\n\n> Soil from the old heap.\n")
    modal.locator("#task-edit-title").fill("Which heap?")
    modal.locator("#task-edit-list").select_option("team")
    modal.get_by_role("button", name="Save", exact=True).click()
    expect(modal).to_be_hidden()
    # The section's chip and the page's Linked tasks have it, without a reload.
    chip = alice.locator("article .section-header", has=alice.locator("#beds")).locator(".section-tasks")
    expect(chip.locator("summary")).to_have_text("1")
    expect(alice.locator("#task-backlinks li")).to_contain_text("Which heap?")
    expect(alice.locator("#task-backlinks .task-bl-section")).to_have_text("§ Beds")
    # A selection in another section is not about this one.
    select_soil(alice)
    paths = alice.locator("article h2#paths")
    paths.hover()
    paths.locator(".heading-discuss").click()
    task_notes(modal).expect_text("[[/main/garden#Paths]]\n")
    alice.keyboard.press("Escape")
    expect(modal).to_be_hidden()
    # Discuss… from the menu takes the selection and its section.
    select_soil(alice)
    modal = discuss(alice)
    task_notes(modal).expect_text("[[/main/garden#Beds]]\n\n> Soil from the old heap.\n")


def test_a_point_on_a_groups_page_says_when_more_people_see_the_list(alice):
    alice.goto("/page/dev/plan")
    modal = discuss(alice)
    task_notes(modal).expect_text("[[/dev/plan]]\n")
    modal.locator("#task-edit-list").select_option("team")
    expect(modal.locator("#task-edit-target")).to_have_text(
        say.adds_to(say.MAIN_SEES, "team") + " That is more people than see the page (the space dev).")


def test_a_page_of_your_own_has_no_discuss(alice, wiki):
    wiki.write(layout.own("alice", "diary"), "# Diary\n\n## Monday\n\nMine.\n")
    alice.goto("/page/~/alice/home/diary")
    alice.locator(".page-header-actions .page-menu-btn").click()
    expect(alice.get_by_role("menuitem", name="Print…")).to_be_visible()
    expect(alice.get_by_role("menuitem", name="Discuss…")).to_have_count(0)
    expect(alice.locator(".heading-discuss")).to_have_count(0)


def test_a_link_to_the_page_opens_its_own_of_two_tasks_of_one_id(alice, wiki):
    """Where the task is, on the page: the link names the copy (<id>@<space>)."""
    alice.set_viewport_size({"width": 1200, "height": 800})   # else the section is hidden behind the right column
    for folder, title in (("main", "Main copy"), ("dev", "Dev copy")):
        path = wiki.root / layout.tasks(folder, "tasks.json")
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(json.dumps([{"id": "0a1b2c3d-0000-4000-8000-0000000000e1", "title": title, "description": "[[/main/garden]]", "tags": [],
                                     "created_by": "alice", "created_at": "2026-01-01T00:00:00Z", "assignee": "alice"}]))
    alice.goto("/page/main/garden")
    links, modal = alice.locator("#task-backlinks li a[data-task]"), alice.locator("#task-edit-modal")
    expect(links).to_have_count(2)
    for title in ("Dev copy", "Main copy"):
        links.filter(has_text=title).click()
        expect(modal.locator("#task-edit-title")).to_have_value(title)
        assert alice.url.endswith("/page/main/garden")
        alice.keyboard.press("Escape")
        expect(modal).to_be_hidden()
