"""A group's pages in the browser (docs/spec/users.md, Group pages): Move to space…
in the page menu."""

import re
from urllib.parse import quote

import pytest
from playwright.sync_api import expect

from conftest import box_of, has_icon, wait_ready
from editor_driver import page_editor
from tests import layout
from tests import said as say
from tests import settings


@pytest.fixture()
def alice(page, wiki, monkeypatch):
    """The browser, signed in as alice, who is in dev with carol; bob is in no group."""
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1"), "bob": ("pw", "t2"), "carol": ("pw", "t3")})
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"groups": "dev"}, "carol": {"groups": "dev"}})
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    return page


def test_share_a_private_page_with_a_group(alice, wiki):
    wiki.write(layout.own("alice", "ideas"), "# Ideas\n\nOne.\n")
    wiki.write("main/plans", "# Plans\n\nSee [[~/alice/home/ideas]].\n")
    for space in (layout.MAIN, layout.own("alice")):
        wiki.git("add", "-A", space=space)
        wiki.git("commit", "-qm", "seed", space=space)
    alice.goto(f"/page/{layout.own("alice", "ideas")}")
    alice.locator(".page-menu-btn").first.click()
    expect(alice.get_by_role("menuitem", name="Make shared…")).to_have_count(0)
    alice.get_by_role("menuitem", name="Move to space…").click()
    dialog = alice.locator("#page-privacy-dialog")
    expect(dialog).to_be_visible()
    expect(dialog.locator(".share-choice")).to_have_count(2)
    expect(dialog.locator(".share-choice").first).to_contain_text(say.gains(None, "@dev", "dev", say.sees("alice"), "carol"))
    expect(dialog.locator(".share-choice").last).to_contain_text(say.gains(None, "everyone and admins", say.MAIN))
    expect(dialog.get_by_role("radio").first).to_be_checked()      # the smaller step first
    dialog.get_by_role("button", name="Cancel").click()
    expect(dialog).to_be_hidden()
    assert (wiki.root / layout.own("alice", "ideas.md")).exists()
    alice.locator(".page-menu-btn").first.click()
    alice.get_by_role("menuitem", name="Move to space…").click()
    dialog.get_by_role("button", name="Move").click()
    alice.wait_for_url(f"**/page/{layout.space("dev", "ideas")}")
    # plans is everyone's, the page now @dev's: not every reader of plans
    # sees dev, so its link keeps the old name and says nothing of where
    # the page went.
    assert "[[~/alice/home/ideas]]" in wiki.read("main/plans")
    # From the group's folder it goes on to her own or to everyone, each asked in its line.
    alice.locator(".page-menu-btn").first.click()
    alice.get_by_role("menuitem", name="Move to space…").click()
    expect(dialog.locator(".share-choice")).to_have_count(2)
    expect(dialog.locator(".share-choice").first).to_contain_text(say.loses("carol"))
    dialog.get_by_role("radio").last.check()
    dialog.get_by_role("button", name="Move").click()
    alice.wait_for_url("**/page/main/ideas")
    # From the main space, back to her spaces: the same move, the other way.
    alice.locator(".page-menu-btn").first.click()
    alice.get_by_role("menuitem", name="Move to space…").click()
    expect(dialog.locator(".share-choice").first).to_contain_text(say.loses("bob", say.quoted("main/ideas"), say.MAIN, space="dev", seen=say.sees("@dev")))


def test_rename_to_another_space_asks_first(alice, wiki):
    """Rename… into another place changes who sees the page: the dialog comes
    back saying who will, and the second click is the yes."""
    wiki.write(layout.space("dev", "roadmap"), "# Roadmap\n\nNext.\n")
    wiki.git("add", "-A", space=layout.space("dev"))
    wiki.git("commit", "-qm", "seed", space=layout.space("dev"))
    alice.goto(f"/page/{layout.space("dev", "roadmap")}")
    alice.locator(".page-menu-btn").first.click()
    alice.get_by_role("menuitem", name="Rename…").click()
    dialog = alice.locator("#page-rename-dialog")
    dialog.locator("#page-rename-input").fill("main/roadmap")
    dialog.get_by_role("button", name="Rename").click()
    alice.wait_for_url(f"**/page/{layout.space("dev", "roadmap")}?**")
    expect(dialog).to_be_visible()
    expect(dialog.locator(".rename-ask")).to_contain_text(say.gains(None, "everyone and admins", say.MAIN))
    expect(dialog.locator(".rename-ask")).to_contain_text(say.now_sees(say.sees("@dev"), "bob"))
    assert (wiki.root / layout.space("dev", "roadmap.md")).exists()
    dialog.get_by_role("button", name="Yes, move it").click()
    alice.wait_for_url("**/page/main/roadmap")
    assert (wiki.root / "main/roadmap.md").exists()
    # Back is to fewer people, asked the same.
    alice.locator(".page-menu-btn").first.click()
    alice.get_by_role("menuitem", name="Rename…").click()
    dialog.locator("#page-rename-input").fill(layout.space("dev", "roadmap"))
    dialog.get_by_role("button", name="Rename").click()
    expect(dialog).to_be_visible()
    expect(dialog.locator(".rename-ask")).to_contain_text(say.loses("bob", say.quoted("main/roadmap"), say.MAIN, space="dev", seen=say.sees("@dev")))
    dialog.get_by_role("button", name="Yes, move it").click()
    alice.wait_for_url(f"**/page/{layout.space("dev", "roadmap")}")


def test_move_folder_asks_first_into_another_space(alice, wiki):
    """Move folder… on the folder view: a space and the folder's path in it;
    the dialog comes back with the question, and the second click is the yes."""
    wiki.write("main/recipes/bread", "# Bread\n")
    wiki.write("main/recipes/soup", "# Soup\n\nWith [[recipes/bread]].\n")
    wiki.git("add", "-A")
    wiki.git("commit", "-qm", "seed")
    alice.goto("/folder/main/recipes")
    alice.get_by_role("button", name="Move folder…").click()
    dialog = alice.locator("#folder-move-dialog")
    expect(dialog).to_be_visible()
    dialog.locator("#folder-move-space").select_option(layout.space("dev"))
    dialog.locator("#folder-move-path").fill("cooking")
    dialog.get_by_role("button", name="Move").click()
    alice.wait_for_url("**/folder/main/recipes")    # the question's name leaves the address
    expect(dialog).to_be_visible()
    expect(dialog.locator(".rename-ask")).to_contain_text("bob")
    expect(dialog.locator("#folder-move-space")).to_have_value(layout.space("dev"))
    expect(dialog.locator("#folder-move-path")).to_have_value("cooking")
    assert (wiki.root / "main/recipes/bread.md").exists()
    dialog.get_by_role("button", name="Yes, move it").click()
    alice.wait_for_url(f"**/folder/{layout.space("dev", "cooking")}")
    expect(alice.locator(".folder-pages li a")).to_have_text(["Bread", "Soup"])
    assert "[[cooking/bread]]" in (wiki.root / layout.space("dev", "cooking/soup.md")).read_text()


def test_move_all_of_a_private_space_says_once_that_it_stays(alice, wiki):
    """Move folder… on a private space's top begins with her personal space
    chosen; its pages moved, she is told that the space is still there, and
    what brought the line has left the address."""
    alice.request.post("/spaces", form={"for": "me", "name": "journal", "title": "Journal"})
    journal = layout.private("alice", "journal")
    wiki.write(f"{journal}/day", "# Day\n")
    alice.goto(f"/folder/{journal}")
    alice.get_by_role("button", name="Move folder…").click()
    dialog = alice.locator("#folder-move-dialog")
    expect(dialog.locator("#folder-move-space")).to_have_value(layout.own("alice"))
    expect(dialog.locator("#folder-move-path")).to_have_value("journal")
    dialog.locator("#folder-move-space").select_option(layout.space("dev"))
    dialog.locator("#folder-move-path").fill("")
    dialog.get_by_role("button", name="Move").click()
    expect(dialog.locator(".rename-ask")).to_contain_text("carol")
    expect(dialog.locator("#folder-move-space")).to_have_value(layout.space("dev"))
    dialog.get_by_role("button", name="Yes, move it").click()
    alice.wait_for_url(f"**/folder/{layout.space("dev")}")
    expect(alice.locator("[data-said]")).to_contain_text("is still there")
    trail = alice.evaluate("JSON.parse(sessionStorage.getItem('zoneHistory')).pages")
    assert "said=" not in trail[-1]["url"]   # Recently visited, where Delete… goes back to
    alice.reload()
    expect(alice.locator("[data-said]")).to_have_count(0)
    assert (wiki.root / layout.space("dev", "day.md")).exists()


def test_move_to_wiki_asks_first_out_of_her_space(alice, wiki):
    """Move to wiki into a group's folder comes back filled in, with the
    question, and the second click is the yes."""
    note = layout.own("alice", "2026-10-08_14-03-11_standup")
    wiki.write(note, "# Standup\n\nText.\n")
    wiki.git("add", "-A", space=layout.own("alice"))
    wiki.git("commit", "-qm", "seed", space=layout.own("alice"))
    alice.goto(f"/page/{note}")
    alice.locator(".page-menu-btn").first.click()
    alice.get_by_role("menuitem", name="Move to wiki…").click()
    dialog = alice.locator("#page-promote-dialog")
    alice.locator("#promote-folder").fill(layout.space("dev"))
    dialog.get_by_role("button", name="Move").click()
    alice.wait_for_url(f"**/page/{layout.own("alice", "2026-10-08_14-03-11_standup")}?**")
    expect(dialog).to_be_visible()
    expect(dialog.locator(".rename-ask")).to_contain_text(say.gains(None, "@dev", "dev", say.sees("alice"), "carol"))
    expect(alice.locator("#promote-slug")).to_have_text(layout.space("dev", "standup"))
    assert (wiki.root / f"{note}.md").exists()
    dialog.get_by_role("button", name="Yes, move it").click()
    alice.wait_for_url(f"**/page/{layout.space("dev", "standup")}")
    assert (wiki.root / layout.space("dev", "standup.md")).exists()


# ── [[ completion ────────────────────────────────────────────────────────────

def test_completion_offers_what_every_reader_of_the_page_sees(alice, wiki):
    """On a group's page: a new page in the group's folder, the shared pages
    and the group's; not her private ones, nor another group's. On a shared
    page nothing of a group's."""
    wiki.write("main/secretplans", "# Shared\n")
    wiki.write(layout.space("dev", "secretroadmap"), "# Roadmap\n")
    wiki.write(layout.space("dev", "standup"), "# Standup\n\n")
    wiki.write(layout.own("alice", "secretdiary"), "# Diary\n\n")
    wiki.write("main/notes", "# Notes\n\n")
    items = alice.locator(".wikilink-ac-item")
    alice.goto(f"/edit/{layout.space("dev", "standup")}")
    alice.keyboard.press("Control+End")
    alice.keyboard.type("[[secret")
    # The group's pages before the shared ones; a new shared page after the group's offer.
    expect(items).to_have_text([re.compile("^New page for @dev: secret"), re.compile("^New shared page: secret"),
                                "👥 dev/secretroadmap", "main/secretplans"])
    alice.keyboard.press("Enter")
    page_editor(alice).expect_text(re.compile(r"\[\[secret\|secret\]\]"))
    alice.goto("/edit/main/notes")
    alice.keyboard.press("Control+End")
    alice.keyboard.type("[[secret")
    expect(items).to_have_text(["main/secretplans"])
    alice.goto(f"/edit/{layout.own("alice", "secretdiary")}")       # hers alone: all she sees
    alice.keyboard.press("Control+End")
    alice.keyboard.type("[[secretr")
    expect(items).to_have_text([re.compile("^New private page: secretr"), re.compile("^New shared page: secretr"),
                                "👥 dev/secretroadmap"])


def test_completion_offers_a_new_shared_page_from_the_wikis_top(alice, wiki):
    """`[[idea` on a group's page also offers the shared page idea, written
    [[/main/idea|idea]]: the preview links it to the shared page, and the link,
    once saved, opens that page's editor, not the group's, and stays."""
    wiki.write(layout.space("dev", "standup"), "# Standup\n\n")
    alice.goto(f"/edit/{layout.space("dev", "standup")}")
    alice.keyboard.press("Control+End")
    alice.keyboard.type("[[idea")
    alice.locator(".wikilink-ac-item", has_text="New shared page: idea").click()
    page_editor(alice).expect_text(re.compile(r"\[\[/main/idea\|idea\]\]"))
    expect(alice.locator('#editor-preview a.wikilink-missing[href^="/page/main/idea?"]')).to_have_count(1)
    alice.get_by_role("button", name="Done").click()
    alice.wait_for_url(f"**/page/{layout.space("dev", "standup")}")
    alice.locator("a.wikilink-missing", has_text="idea").click()
    alice.wait_for_url("**/edit/main/idea?from=group:dev")
    banner = alice.locator("#shared-new-banner")
    expect(banner).to_contain_text("This new page is shared")
    banner.get_by_role("button", name="Keep shared").click()
    expect(banner).to_have_count(0)
    alice.keyboard.press("Control+End")
    alice.keyboard.type("Thoughts.")
    alice.get_by_role("button", name="Done").click()
    alice.wait_for_url("**/page/main/idea")
    assert "[[/main/idea|idea]]" in wiki.read(layout.space("dev", "standup"))


def test_a_new_page_from_a_groups_page_is_made_there(alice, wiki):
    """A link on a group's page to a page there isn't opens the editor of
    the page in the group's folder, which says so; its first save makes it
    and the link, which already names it from its own space, stays."""
    wiki.write(layout.space("dev", "standup"), "# Standup\n\nSee [[Garden]].\n")
    alice.goto(f"/page/{layout.space("dev", "standup")}")
    expect(alice.locator("a.wikilink-shared-new")).to_have_count(0)
    alice.locator("a.wikilink-missing", has_text="Garden").click()
    alice.wait_for_url(f"**/edit/{layout.space("dev", "garden")}?on={quote(layout.space("dev", "standup"), safe="")}")
    banner = alice.locator("#space-new-banner")
    expect(banner).to_contain_text("This new page will be a page of @dev")
    assert layout.space("dev", "garden") not in wiki.read(layout.space("dev", "standup"))      # nothing written yet
    alice.keyboard.press("Control+End")
    alice.keyboard.type("Beds.")
    alice.get_by_role("button", name="Done").click()
    alice.wait_for_url(f"**/page/{layout.space("dev", "garden")}")
    assert wiki.read(layout.space("dev", "standup")) == "# Standup\n\nSee [[Garden]].\n"


# ── The way in ───────────────────────────────────────────────────────────────

def test_one_space_in_the_switcher_leads_to_its_home(alice, wiki):
    """One space: its pill is called by the space and goes to its home, made
    on the first visit; g g does too; the mark beside a page's title names
    the group and leads back."""
    alice.goto("/page/main/index")
    switch = alice.locator(".module-switch .module-link")
    expect(switch).to_have_text(["Notes", "Private", "Wiki", "dev", "Tasks"])
    expect(alice.locator(".spaces-menu")).to_have_count(0)
    switch.nth(3).click()
    alice.wait_for_url(f"**/page/{layout.space("dev", "index")}")
    expect(alice.locator("h1")).to_contain_text("dev")
    expect(alice.locator('.module-switch .module-link[data-module="spaces"]')).to_have_attribute("aria-current", "page")
    expect(alice.locator('.module-switch .module-link[data-module="wiki"]')).not_to_have_attribute("aria-current", "page")
    wiki.write(layout.space("dev", "roadmap"), "# Roadmap\n\nQ1.\n")
    alice.goto(f"/page/{layout.space("dev", "roadmap")}")
    mark = alice.locator(".page-file-row a.page-seen")
    has_icon(mark, "people")
    expect(mark).to_have_text(say.page_mark("dev", "alice", "carol") + ".")
    mark.click()
    alice.wait_for_url(f"**/page/{layout.space("dev", "index")}")
    alice.goto("/page/main/index")
    alice.keyboard.press("g"); alice.keyboard.press("g")
    alice.wait_for_url(f"**/page/{layout.space("dev", "index")}")


def test_no_spaces_pill_for_who_is_in_none(page, wiki, monkeypatch):
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1"), "bob": ("pw", "t2")})
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"groups": "dev"}})
    page.request.post("/login", form={"username": "bob", "password": "pw"})
    page.goto("/page/main/index")
    expect(page.locator(".module-switch .module-link")).to_have_text(["Notes", "Private", "Wiki", "Tasks"])
    page.keyboard.press("g"); page.keyboard.press("g")
    page.wait_for_timeout(300)
    assert page.url.endswith("/page/main/index")


def test_several_spaces_are_listed(page, wiki, monkeypatch):
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1"), "bob": ("pw", "t2")})
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"groups": "dev, ops"}, "bob": {"groups": "design"}})
    monkeypatch.setattr(settings, "GROUPS", {"product": "dev, design"})
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    page.goto("/page/main/index")
    # Several spaces: a line each, which goes there, and one that opens them all as a menu.
    lines = page.locator(".sidebar .nav-space")
    expect(lines).to_have_text(["dev", "ops", "product", "All your spaces"])
    lines.nth(1).click()
    page.wait_for_url(f"**/page/{layout.space("ops", "index")}")
    expect(page.locator(".sidebar .nav-space[aria-current=page]")).to_have_text("ops")
    page.context.clear_cookies(name="zone-recent-spaces")
    page.goto("/page/main/index")
    pill = page.locator(".sidebar .nav-spaces-all")
    menu = page.locator('.spaces-menu[data-module="all"]')
    expect(pill).to_have_text("All your spaces")
    expect(menu).to_be_hidden()
    pill.click()
    expect(menu).to_be_visible()
    expect(pill).to_have_attribute("aria-expanded", "true")
    expect(menu.get_by_role("menuitem")).to_have_text(["Private", "dev", "ops", "product", "All your spaces"])
    find = menu.get_by_role("searchbox", name="Find a space")
    expect(find).to_be_focused()
    b, m = box_of(pill), box_of(menu)
    assert m["y"] >= b["y"] + b["height"] and abs(m["x"] - b["x"]) < 4      # under the pill
    page.keyboard.press("ArrowDown")
    expect(menu.get_by_role("menuitem", name="Private")).to_be_focused()
    page.keyboard.press("ArrowRight")                                         # no pin beside it to go to
    page.keyboard.press("ArrowDown")
    expect(menu.get_by_role("menuitem", name="dev")).to_be_focused()
    page.keyboard.press("Escape")
    expect(menu).to_be_hidden()
    expect(pill).to_be_focused()
    assert page.url.endswith("/page/main/index")
    # Tab closes it and goes on to the page, which the menu stands before.
    wiki.write(layout.space("ops", "sub/deep"), "# Deep\n")
    page.goto(f"/page/{layout.space("ops", "sub/deep")}")
    badge = page.locator("#uncommitted-badge")      # the page's first link, once it is there
    expect(badge).to_be_visible()
    pill.click()
    expect(find).to_be_focused()
    menu.get_by_role("menuitem").last.focus()
    page.keyboard.press("Tab")
    expect(menu).to_be_hidden()
    expect(badge).to_be_focused()
    page.goto("/page/main/index")
    pill.click()
    menu.get_by_role("menuitem", name="ops").click()
    page.wait_for_url(f"**/page/{layout.space("ops", "index")}")
    expect(lines.nth(1)).to_have_attribute("aria-current", "page")
    expect(page.locator('.sidebar .module-link[data-module="spaces"]')).to_have_attribute("aria-current", "true")   # the strip's icon
    # The list of them is the menu's last entry (and where g g, a phone's tab and a browser without JavaScript go).
    pill.click()
    menu.get_by_role("menuitem", name="All your spaces").click()
    page.wait_for_url("**/spaces")
    expect(page.locator(".spaces-list:not(.spaces-private) .group-name")).to_have_text(["Wiki", "dev", "ops", "product"])
    expect(page.locator(".spaces-list:not(.spaces-private) li").last).to_contain_text("@product:writes")   # its member list as written
    page.locator(".spaces-list:not(.spaces-private) li").last.locator("a").first.click()
    page.wait_for_url(f"**/page/{layout.space("product", "index")}")
    expect(page.locator("a.page-seen")).to_contain_text("product:")
    # The spaces opened last come first, the latest at the top.
    page.goto("/page/main/index")
    pill.click()
    expect(menu.get_by_role("menuitem")).to_have_text(["Private", "product", "ops", "dev", "All your spaces"])
    page.keyboard.press("Escape")
    expect(lines).to_have_text(["dev", "ops", "product", "All your spaces"])           # the lines keep their places
    page.keyboard.press("g"); page.keyboard.press("g")
    page.wait_for_url("**/spaces")
    expect(pill).to_have_attribute("aria-current", "page")


def test_many_spaces_are_found_by_typing(page, wiki, monkeypatch):
    """The menu has a find field, focused when it
    opens: typing narrows the spaces by name and title (All your spaces
    stays), ↓ and ↑ move through what is left, Enter opens the first, Esc
    closes; a click in the field leaves the menu open."""
    (wiki.root / ".zone/spaces").mkdir(parents=True, exist_ok=True)
    for i in range(11):
        title = "title = The garden\n" if i == 4 else ""
        (wiki.root / layout.member_list(f"s{i:02d}")).write_text(f"{title}members = alice:writes\n")
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1")})       # the server starts again, with them
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    page.goto("/page/main/index")
    pill = page.locator(".sidebar .nav-spaces-all")
    menu = page.locator('.spaces-menu[data-module="all"]')
    find = menu.get_by_role("searchbox", name="Find a space")
    pill.click()
    expect(find).to_be_focused()
    find.click()
    expect(menu).to_be_visible()
    expect(menu.get_by_role("menuitem")).to_have_count(13)
    find.fill("gar")                                                    # by title
    expect(menu.get_by_role("menuitem")).to_have_text(["The garden (s04)", "All your spaces"])
    find.fill("S1")                                                     # by name, whatever the case
    expect(menu.get_by_role("menuitem")).to_have_text(["s10", "All your spaces"])
    find.fill("s0")
    expect(menu.get_by_role("menuitem")).to_have_count(11)
    page.keyboard.press("ArrowUp")                                      # from the field up: the last, All your spaces
    expect(menu.get_by_role("menuitem", name="All your spaces")).to_be_focused()
    page.keyboard.press("ArrowDown")                                    # and round to the field
    expect(find).to_be_focused()
    page.keyboard.press("ArrowDown")
    expect(menu.get_by_role("menuitem", name="s00")).to_be_focused()
    page.keyboard.press("ArrowUp")                                      # back to the field, to type again
    expect(find).to_be_focused()
    page.keyboard.press("Escape")
    expect(menu).to_be_hidden()
    expect(pill).to_be_focused()
    pill.click()
    expect(find).to_have_value("")                                      # a new start each time
    expect(menu.get_by_role("menuitem")).to_have_count(13)
    find.fill("garden")
    page.keyboard.press("Enter")
    page.wait_for_url(f"**/page/{layout.space("s04", "index")}")


def test_the_phones_bar_has_spaces(alice, wiki):
    alice.set_viewport_size({"width": 390, "height": 800})
    alice.goto("/page/main/index")
    bar = alice.locator(".action-buttons .action-module")
    expect(bar).to_have_count(5)
    expect(bar.nth(1)).to_have_text("Spaces")          # the tab's word stays short, whatever the space is called
    box = box_of(alice.locator(".action-buttons"))
    last = box_of(alice.locator(".action-buttons .action-search"))
    assert last["x"] + last["width"] <= box["x"] + box["width"] + 1 and box["width"] <= 391     # nothing pushed off the screen
    alice.locator('.action-buttons .action-module[data-module="spaces"]').click()
    alice.wait_for_url(f"**/page/{layout.space("dev", "index")}")


# ── A group of your own ──────────────────────────────────────────────────────

def test_make_a_group_say_who_is_in_it_and_rename_it(page, wiki, monkeypatch):
    """Someone in no group makes one from the user menu's Groups, is in it
    and owns it, and is back on Groups: a group is people, with no folder
    or page. Under Manage… they say who else is in it and what it is
    called, and a space whose member list names it names the new name."""
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1"), "bob": ("pw", "t2"), "carol": ("pw", "t3")})
    page.request.post("/login", form={"username": "bob", "password": "pw"})
    page.goto("/page/main/index")
    page.locator(".top-user").click()
    page.get_by_role("menuitem", name="Settings").click()   # Groups is a tab of the settings pages
    page.get_by_role("navigation", name="Settings").get_by_role("link", name="Groups").click()
    page.wait_for_url("**/groups")
    expect(page.locator(".groups-none")).to_have_text("You are in no group.")
    expect(page.get_by_role("button", name="Make the group")).to_be_hidden()
    page.locator(".settings-new > summary").click()
    page.get_by_label("The group's name").fill("apollo")
    page.get_by_role("combobox", name="Who else is in it").fill("ali")
    page.get_by_role("combobox", name="Who else is in it").press("Enter")              # the user offered: a pill
    expect(page.locator(".groups-new .pick-pill")).to_have_attribute("data-name", "alice")
    page.get_by_role("button", name="Make the group").click()
    expect(page.locator(".users-done")).to_have_text("Made the group apollo. A space whose member list names @apollo is its people's: no list names it yet.")
    assert page.url.split("?")[0].endswith("/groups")                                   # back on Groups, no home page
    assert not (wiki.root / layout.space("apollo")).exists()
    row = page.locator('.groups-list li[data-group="apollo"]')
    expect(row.locator(".group-name")).to_have_text("apollo")
    expect(row.locator(".group-name a")).to_have_count(0)                               # it links to nothing
    expect(row.locator(".group-who")).to_have_text("2 people · you own it")
    expect(row.locator(".space-facts")).to_have_text("alice, bob · owned by bob")
    expect(row.locator(".space-facts")).to_be_hidden()
    # A space naming it: the group's line says it, by the space's title.
    assert page.request.post("/spaces", form={"name": "moon", "title": "The moon", "members": "@apollo"}).ok
    page.goto("/groups")
    row.locator("summary").click()
    expect(row.locator(".group-spaces")).to_have_text("in The moon")
    # Manage…: carol in, alice out; then another name.
    people = row.get_by_role("combobox", name="People")
    row.get_by_role("button", name="Take out alice").click()
    people.fill("carol")
    people.press("Enter")
    expect(row.locator("label", has_text="People").locator(".pick-pill")).to_have_count(2)
    row.get_by_role("button", name="Save").first.click()
    # Taking someone out takes from them the spaces they are in only by it: Save says whom first, and the second click saves.
    sure = row.get_by_role("button", name="Yes, take out alice")
    expect(sure).to_be_visible()
    assert "apollo" in (wiki.root / ".zone" / "config").read_text().split("[user alice]")[1].split("[")[0]
    sure.click()
    expect(page.locator(".users-done")).to_contain_text("No longer in it: alice")
    expect(row.locator(".space-facts")).to_contain_text("bob, carol")
    row.locator("summary").click()
    row.get_by_label("Name", exact=True).fill("artemis")
    row.get_by_role("button", name="Rename").click()
    expect(page.locator(".users-done")).to_contain_text("The group is called artemis now")
    expect(page.locator(".groups-list .group-name")).to_have_text(["artemis"])
    moon = (wiki.root / layout.member_list("moon")).read_text()
    assert "@artemis" in moon and "@apollo" not in moon                                 # its people are where they were
    assert (wiki.root / layout.space("moon", "index.md")).exists()                               # nothing moved


def test_a_name_field_takes_only_users_and_groups_there_are(page, wiki, monkeypatch):
    """The fields that take users or groups are pills, chosen from those
    there are: typing offers them, what names nobody is marked and the form
    isn't sent with it, Backspace takes the last pill out, a pasted list
    becomes pills; an admin's Everyone in offers groups, not the group
    itself."""
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1"), "bob": ("pw", "t2"), "caro": ("pw", "t4"), "carol": ("pw", "t3")})
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"role": "admin", "groups": "dev"}, "bob": {"groups": "design, devops"}})
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    page.goto("/groups")
    page.locator(".settings-new > summary").click()
    form = page.locator(".groups-new").first
    field = form.get_by_role("combobox", name="Who else is in it")
    people = form.locator('input[name="people"]')
    marked = page.get_by_role("option", selected=True)
    field.fill("x")
    expect(form.get_by_role("status")).to_contain_text("No user called x")   # politely: said at each letter
    field.press("Enter")
    expect(field).to_have_attribute("aria-invalid", "")
    form.get_by_label("The group's name").fill("apollo")
    form.get_by_role("button", name="Make the group").click()
    page.wait_for_timeout(300)
    assert page.url.endswith("/groups") and "[group apollo]" not in (wiki.root / ".zone/config").read_text()   # not sent
    field.fill("")
    field.fill("bob, carol, zed ")                         # a pasted list: who there is becomes a pill
    expect(form.locator(".pick-pill")).to_have_count(2)
    expect(field).to_have_value("zed")
    expect(field).to_have_attribute("aria-invalid", "")
    field.fill("")
    field.press("Backspace")                               # the last pill goes
    expect(form.locator(".pick-pill")).to_have_count(1)
    expect(page.get_by_role("option")).to_have_text(["alice", "caro", "carol"])   # who is not chosen yet, none marked
    expect(marked).to_have_count(0)
    # The mark follows the text: each letter marks the first match again, the
    # arrows' choice is Enter's and a comma's while the text is the same.
    field.press_sequentially("car")
    field.press("ArrowDown")
    expect(marked).to_have_text("carol")
    field.press_sequentially("o")
    expect(marked).to_have_text("caro")
    field.press("ArrowDown")
    field.press_sequentially(",")
    expect(people).to_have_value("bob, carol")
    field.press("Backspace")
    # With nothing typed any more, or after a pick, none is marked.
    field.press_sequentially("c")
    field.press("ArrowDown")
    field.press("Backspace")
    expect(marked).to_have_count(0)
    field.press("ArrowDown")
    field.press("ArrowDown")
    expect(marked).to_have_text("caro")
    page.get_by_role("option", name="alice").click()
    expect(people).to_have_value("bob, alice")
    expect(marked).to_have_count(0)
    field.press("Backspace")
    # A name typed whole that is chosen already adds nobody, not carol.
    for _ in range(2):
        field.press_sequentially("caro")
        field.press("Enter")
        expect(people).to_have_value("bob, caro")
        expect(field).to_have_value("")
    field.press("Backspace")
    field.press("ArrowUp")                                 # from none marked, the last
    field.press("Enter")
    expect(form.locator(".pick-pill")).to_have_count(2)
    expect(people).to_have_value("bob, carol")
    form.get_by_role("button", name="Make the group").click()
    expect(page.locator(".users-done")).to_contain_text("Made the group apollo.")   # back on Groups
    wait_ready(page)   # a new page: its pickers take focus once its code runs
    assert "groups = apollo" in (wiki.root / ".zone/config").read_text().split("[user carol]")[1]
    # An admin's Everyone in: the groups there are, less the group itself.
    row = page.locator('.groups-list li[data-group="dev"]')
    row.locator("summary").click()
    everyone = row.get_by_role("combobox", name="Everyone in")
    for typing in (everyone, row.get_by_role("combobox", name="People")):   # no box inside the pills' box
        assert typing.evaluate("e => getComputedStyle(e).borderTopStyle") == "none"
    everyone.focus()
    expect(page.get_by_role("option")).to_have_text(["apollo", "design", "devops"])
    expect(page.get_by_role("option").locator("svg")).to_have_count(3)      # a group's sign, as on its pill
    everyone.press_sequentially("de")
    expect(page.get_by_role("option")).to_have_text(["design", "devops"])
    everyone.press_sequentially("v")                       # itself, typed whole: not devops
    everyone.press("Enter")
    expect(everyone).to_have_value("dev")
    expect(row.locator('form[action="/groups/includes"] .pick-pill')).to_have_count(0)
    everyone.fill("des")
    everyone.press("Tab")
    expect(row.locator('form[action="/groups/includes"] .pick-pill')).to_have_attribute("data-name", "design")
    row.locator('form[action="/groups/includes"]').get_by_role("button", name="Save").click()
    expect(page.locator(".users-done")).to_contain_text("dev includes design")
    # A click on a label's words is in the field that took the named one's place.
    for path, label, box in (("/groups", "Everyone in", ".pick-input"), ("/admin/users", "Groups", ".pick-input"), ("/spaces", "Members", ".roles-who")):
        page.goto(path)
        row = page.locator(".groups-list > li").first
        row.locator(".group-manage > summary").last.click()
        row.locator(".group-label label", has_text=label).click()
        expect(row.locator(box).last if path == "/groups" else row.locator(box)).to_be_focused()
    assert "[group dev]\nincludes = design" in (wiki.root / ".zone/config").read_text()


def test_remove_a_group_takes_it_out_of_the_spaces_naming_it(page, wiki, monkeypatch):
    """Remove, under Manage… of a group you own, asks nothing about pages
    (a group has none): the group goes, and a space whose member list
    named it no longer does, its pages where they were."""
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1"), "bob": ("pw", "t2")})
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    assert page.request.post("/groups", form={"name": "apollo", "people": "bob"}).ok
    assert page.request.post("/spaces", form={"name": "moon", "members": "@apollo"}).ok
    page.goto("/groups")
    row = page.locator('.groups-list li[data-group="apollo"]')
    row.locator("summary").click()                            # Manage…
    form = row.locator(".group-remove form")
    expect(form).to_contain_text("no space's member list names it any more")
    expect(form.get_by_role("radio")).to_have_count(0)
    form.get_by_role("button", name="Remove apollo").click()
    expect(page.locator(".users-done")).to_have_text("Removed the group apollo. No space's member list names it any more.")
    expect(page.locator('.groups-list li[data-group="apollo"]')).to_have_count(0)
    assert "[group apollo]" not in (wiki.root / ".zone" / "config").read_text()
    assert "@apollo" not in (wiki.root / layout.member_list("moon")).read_text()
    assert (wiki.root / layout.space("moon", "index.md")).exists()
