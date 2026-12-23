"""What one who reads a space alone sees of its pages (docs/spec/users.md,
Members and roles): the page, its history and its files, and Watch, but
no Edit, Rename… or Delete…, no Commit and no Restore or Undo, and once,
below the title, that they read it alone. The server refuses each of
those writes already; the screens no longer offer them. Who also writes
there, through a group, gets everything."""

import time

import pytest
from playwright.sync_api import expect

from conftest import box_of
from tests import layout
from tests import settings

READS_ALONE = "but not change it: you read it alone. Ask one of its owners."


@pytest.fixture()
def bob(page, wiki, monkeypatch):
    """The browser, signed in as bob; alice and carol are users too, carol
    in the group crew."""
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1"), "bob": ("pw", "t2"), "carol": ("pw", "t3")})
    monkeypatch.setattr(settings, "USER_SETTINGS", {"bob": {"role": "admin"}, "carol": {"groups": "crew"}})
    page.request.post("/login", form={"username": "bob", "password": "pw"})
    return page


def sign_in(page, name):
    page.request.post("/logout")
    page.request.post("/login", form={"username": name, "password": "pw"})


def main_members(wiki, members):
    """The main space's member list, written by hand as the host would."""
    path = wiki.root / layout.member_list("main")
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(f"members = {members}\n")
    path.chmod(0o600)
    time.sleep(1.1)       # a look at the spaces' files is at most once a second


def saved_with_a_change(page, wiki, slug):
    """bob saves slug (a wiki rel; a commit of his, which Changes could undo), then
    changes it by hand, uncommitted; the commit's sha."""
    assert page.request.post(f"/edit/{slug}", form={"content": "# Plan\n\n- [ ] dig\n\n## Beds\n\nRoses.\n"}).ok
    sha = wiki.head(slug.split("/")[0])    # the space of the page, the head of its repository
    wiki.write(slug, "# Plan\n\n- [ ] dig\n\n## Beds\n\nRoses, uncommitted.\n")
    return sha


def offers_nothing_to_change(page, slug, sha):
    """The page, its uncommitted change, its history and Changes, as one
    who reads its space alone sees them."""
    page.goto(f"/page/{slug}")
    expect(page.locator(".page-content")).to_contain_text("Roses, uncommitted.")
    expect(page.locator(".page-reads")).to_have_count(1)
    expect(page.locator(".page-reads")).to_contain_text(READS_ALONE)
    expect(page.get_by_role("link", name="Edit", exact=True)).to_have_count(0)
    expect(page.locator(".page-changed")).to_contain_text("Changed")
    expect(page.locator(".commit-file-form")).to_have_count(0)
    why, changed = box_of(page.locator(".page-reads")), box_of(page.locator(".page-changed"))
    assert 4 <= changed["y"] - why["y"] - why["height"] <= 12, ("under why they only read it", why, changed)
    page.locator(".page-header-actions .page-menu-btn").first.click()
    menu = page.locator("#page-menu")
    expect(menu.get_by_role("menuitem", name="Watch")).to_be_visible()
    expect(menu.get_by_role("menuitem", name="Rename…")).to_have_count(0)
    expect(menu.get_by_role("menuitem", name="Delete…")).to_have_count(0)
    page.keyboard.press("Escape")
    page.keyboard.press("Control+Delete")
    expect(page.locator("#page-delete-dialog")).to_have_count(0)
    page.goto(f"/page/{slug}?from=uncommitted")
    expect(page.get_by_role("button", name="Commit")).to_have_count(0)
    page.goto("/uncommitted")
    expect(page.locator(".hist-table")).to_contain_text("Plan")
    expect(page.get_by_role("button", name="Commit All")).to_have_count(0)
    page.goto(f"/diff-uncommitted/{slug}")
    expect(page.locator(".diff-view")).to_contain_text("uncommitted")
    expect(page.get_by_role("button", name="Commit")).to_have_count(0)
    page.goto(f"/revision/{slug}/{sha}")
    expect(page.locator("body")).to_contain_text("Roses.")
    expect(page.get_by_role("button", name="Restore this version")).to_have_count(0)
    page.goto("/changes")
    expect(page.locator("body")).to_contain_text("Plan")
    expect(page.get_by_role("button", name="Undo", exact=True)).to_have_count(0)


def test_a_space_reader_is_offered_no_change_to_its_pages(bob, wiki):
    """alice reads the space garden alone: its page offers her nothing to change."""
    assert bob.request.post("/spaces", form={"name": "garden", "title": "The garden", "members": "bob:owns, alice:reads"}).ok
    slug = layout.space("garden", "plan")
    sha = saved_with_a_change(bob, wiki, slug)
    sign_in(bob, "alice")
    offers_nothing_to_change(bob, slug, sha)
    expect(bob.locator(".page-reads")).to_have_count(0)      # on Changes: no word of it


def test_a_main_space_reader_through_everyone_is_offered_no_change(bob, wiki):
    """Under everyone:reads alice reads the main space alone."""
    sha = saved_with_a_change(bob, wiki, layout.page(layout.MAIN, "plan"))
    main_members(wiki, "everyone:reads, admins:owns, @crew:writes")
    sign_in(bob, "alice")
    offers_nothing_to_change(bob, layout.page(layout.MAIN, "plan"), sha)


def test_a_main_space_reader_who_writes_through_a_group_gets_everything(bob, wiki):
    """carol reads the main space through everyone and writes in it through
    crew: the higher role wins, and every control is there, without the
    word that she reads it alone."""
    saved_with_a_change(bob, wiki, layout.page(layout.MAIN, "plan"))
    main_members(wiki, "everyone:reads, admins:owns, @crew:writes")
    sign_in(bob, "carol")
    bob.goto("/page/main/plan")
    expect(bob.locator(".page-content")).to_contain_text("Roses, uncommitted.")
    expect(bob.get_by_role("link", name="Edit", exact=True)).to_be_visible()
    expect(bob.locator(".page-changed").get_by_role("button", name="Commit")).to_be_visible()
    expect(bob.locator(".page-reads")).to_have_count(0)
    bob.locator(".page-header-actions .page-menu-btn").first.click()
    expect(bob.locator("#page-menu").get_by_role("menuitem", name="Rename…")).to_be_visible()
    bob.keyboard.press("Escape")
    bob.goto("/uncommitted")
    expect(bob.get_by_role("button", name="Commit All")).to_be_visible()
    bob.goto("/diff-uncommitted/main/plan")
    expect(bob.get_by_role("button", name="Commit")).to_be_visible()
