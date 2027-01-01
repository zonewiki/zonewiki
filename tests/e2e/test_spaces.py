"""Spaces in the browser (docs/spec/users.md, Making and managing a space):
Settings › Spaces makes a space, manages its members and title, leaves it
and removes it."""

import re
import time

import pytest
from playwright.sync_api import expect

from conftest import box_of, edit_lines, line_tick, lines_ticked, make_list, page_fits, sign_in
from tests import layout
from tests import said as say
from tests import settings


@pytest.fixture()
def bob(page, wiki, monkeypatch):
    """The browser, signed in as bob; alice and carol are users too."""
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1"), "bob": ("pw", "t2"), "carol": ("pw", "t3")})
    page.request.post("/login", form={"username": "bob", "password": "pw"})
    return page


def row(page, name):
    return page.locator(f'.spaces-list li[data-space="{name}"]')


def open_new(page):
    """The form that makes a space, behind New space."""
    page.locator(".settings-new > summary").click()
    expect(page.locator("#new")).to_be_visible()


def members_are(page, name, entries):
    """The space's member list as its row's Manage… holds it."""
    expect(row(page, name).locator('.space-manage input[name="members"]')).to_have_value(entries)


def make_garden(page):
    page.goto("/spaces")
    open_new(page)
    page.get_by_label("The space's name").fill("garden")
    page.get_by_label("Its title").fill("The garden")
    page.get_by_label("Who else is in it").fill("alice")
    page.get_by_role("button", name="Make the space").click()
    page.wait_for_url(f"**/page/{layout.space("garden", "index")}")


def test_make_a_space_from_settings(bob, wiki):
    """Spaces is a tab of Settings beside Groups; Make the space goes to
    its home, which asks what it is for, and the space is listed with its
    members and the pill in the switcher by its title."""
    bob.goto("/page/main/index")
    bob.locator(".top-user").click()
    bob.get_by_role("menuitem", name="Settings").click()
    bob.get_by_role("navigation", name="Settings").get_by_role("link", name="Spaces").click()
    bob.wait_for_url("**/spaces")
    make_garden(bob)
    expect(bob.locator("h1").first).to_contain_text("The garden")
    expect(bob.locator(".page-content em").first).to_have_text("What is this space for? A team, a project: say it here in a line or two.")
    expect(bob.locator('.module-switch .module-link[data-module="spaces"] .module-label')).to_have_text("The garden")
    bob.goto("/spaces")
    members_are(bob, "garden", "alice:writes, bob:owns")
    expect(row(bob, "garden").locator(".group-who")).to_contain_text("you own it")


def test_manage_a_spaces_members_asks_first(bob, wiki):
    """Taking alice out says whom it takes the space from; Yes makes the
    change. The title changes under Manage… too."""
    make_garden(bob)
    bob.goto("/spaces")
    r = row(bob, "garden")
    r.locator(".space-manage summary").click()
    r.get_by_role("button", name="Take out alice").click()
    r.get_by_label("Members", exact=True).fill("carol")
    r.get_by_role("button", name="Save").first.click()
    ask = bob.locator(".space-ask")
    expect(ask).to_contain_text(say.no_longer_sees_space("alice", "The garden"))
    expect(ask).to_contain_text(say.and_will_see_it("carol"))
    assert "alice" in (wiki.root / layout.member_list("garden")).read_text()
    ask.get_by_role("button", name="Yes, do it").click()
    expect(bob.locator(".users-done")).to_contain_text("Saved who is in The garden")
    members_are(bob, "garden", "bob:owns, carol:writes")
    row(bob, "garden").locator(".space-manage summary").click()
    row(bob, "garden").get_by_label("Title").fill("Beds")
    row(bob, "garden").get_by_role("button", name="Save").nth(1).click()
    expect(bob.locator(".users-done")).to_have_text("The space is called Beds now.")


def test_each_entry_has_its_role_chosen(bob, wiki):
    """Manage… lists each entry with its role to choose; lowering alice to
    reads is asked first, and the row then shows her role. One added
    takes the role chosen beside it, and everyone is never offered owns."""
    make_garden(bob)
    bob.goto("/spaces")
    r = row(bob, "garden")
    r.locator(".space-manage summary").click()
    expect(r.get_by_label("The role of bob")).to_have_value("owns")
    r.get_by_label("The role of alice").select_option("reads")
    r.get_by_role("button", name="Save").first.click()
    ask = bob.locator(".space-ask")
    expect(ask).to_contain_text(say.no_longer_writes_space("alice", "The garden"))
    ask.get_by_role("button", name="Yes, do it").click()
    members_are(bob, "garden", "alice:reads, bob:owns")
    r = row(bob, "garden")
    r.locator(".space-manage summary").click()
    expect(r.locator(".roles-row")).to_have_count(2)                 # the page's code has made the rows
    r.get_by_label("Members", exact=True).fill("everyone")
    expect(r.get_by_label("Their role").locator("option")).to_have_text(["reads", "writes"])
    r.get_by_label("Their role").select_option("reads")
    r.get_by_role("button", name="Add").click()
    expect(r.get_by_label("The role of everyone").locator("option")).to_have_text(["reads", "writes"])
    expect(r.get_by_label("The role of everyone")).to_have_value("reads")
    r.get_by_role("button", name="Save").first.click()
    bob.locator(".space-ask").get_by_role("button", name="Yes, do it").click()
    expect(bob.locator(".users-done")).to_contain_text("Saved who is in The garden")
    assert "everyone:reads" in (wiki.root / layout.member_list("garden")).read_text()


def test_a_role_typed_is_sent_as_typed(bob, wiki):
    """A role typed after a colon goes to the server as the server reads
    it: in capitals it is the role (carol:OWNS owns), and one Zonewiki
    doesn't know, or everyone:owns, is kept for the server to refuse, not
    turned into writes."""
    make_garden(bob)
    bob.goto("/spaces")
    r = row(bob, "garden")
    r.locator(".space-manage summary").click()
    field = r.locator('input[name="members"]')
    r.get_by_label("Members", exact=True).fill("carol:OWNS")
    r.get_by_label("Members", exact=True).press("Enter")
    expect(r.get_by_label("The role of carol")).to_have_value("owns")
    for typed in ("alice:boss", "everyone:owns"):
        r.get_by_label("Members", exact=True).fill(typed)
        r.get_by_label("Members", exact=True).press("Enter")
    expect(field).to_have_value("alice:boss, bob:owns, carol:owns, everyone:owns")
    r.get_by_role("button", name="Save").first.click()
    expect(bob.locator(".users-error").first).to_contain_text("isn't an entry")
    assert "boss" not in (wiki.root / layout.member_list("garden")).read_text()


def test_a_word_is_split_where_the_server_splits_it(bob, wiki):
    """Typed words part at commas, spaces, tabs and line breaks alone, as
    the server parts them: a no-break space inside a word keeps it one,
    sent as typed for the server to refuse, never two names it would take."""
    make_garden(bob)
    bob.goto("/spaces")
    r = row(bob, "garden")
    r.locator(".space-manage summary").click()
    r.get_by_label("Members", exact=True).fill("carol\u00a0dave")
    r.get_by_label("Members", exact=True).press("Enter")
    expect(r.locator('input[name="members"]')).to_have_value("alice:writes, bob:owns, carol\u00a0dave:writes")


def test_a_name_written_twice_by_hand_shows_its_highest_role(bob, wiki):
    """A list written by hand that names alice twice takes her in with the
    higher role, as the server reads it: her row shows owns, and a save of
    another change keeps her owning."""
    make_garden(bob)
    path = wiki.root / layout.member_list("garden")
    path.write_text(path.read_text().replace("alice:writes", "alice:owns, alice:writes"))
    time.sleep(1.1)       # a look at the spaces' files is at most once a second
    bob.goto("/spaces")
    r = row(bob, "garden")
    r.locator(".space-manage summary").click()
    expect(r.get_by_label("The role of alice")).to_have_value("owns")
    r.get_by_label("Members", exact=True).fill("carol")
    r.get_by_role("button", name="Add").click()
    r.get_by_role("button", name="Save").first.click()
    bob.locator(".space-ask").get_by_role("button", name="Yes, do it").click()
    members_are(bob, "garden", "alice:owns, bob:owns, carol:writes")


def test_leave_a_space(bob, wiki, page):
    """alice, named in the list, leaves by Leave…; the page then names no
    space."""
    make_garden(bob)
    sign_in(bob, "alice")
    bob.goto("/spaces")
    r = row(bob, "garden")
    r.locator(".space-leave summary").click()
    r.get_by_role("button", name="Leave The garden").click()
    expect(bob.locator(".users-done")).to_have_text("You left the space. Its owners can put you back.")
    expect(row(bob, "garden")).to_have_count(0)


def test_close_a_space_and_reopen_it(bob, wiki):
    """Close… asks first, naming who loses sight of it; Yes takes the space
    to Closed, its title and Reopen… alone, its pages open to nobody and
    kept. Reopen… asks who will see it again, and it is there as it was."""
    make_garden(bob)
    wiki.write(layout.space("garden", "beds"), "# Beds\n")
    beds = "/page/" + layout.space("garden", "beds")
    bob.goto("/spaces")
    r = row(bob, "garden")
    r.locator(".space-manage summary").click()
    r.get_by_role("button", name="Close…").click()
    ask = bob.locator(".space-ask")
    expect(ask).to_contain_text("Close The garden? Everything in it is kept")
    expect(ask).to_contain_text("Who loses sight of it: alice, bob.")
    ask.get_by_role("button", name="Yes, do it").click()
    expect(bob.locator(".users-done")).to_have_text("Closed the space. It is kept under Closed, to reopen from there.")
    expect(row(bob, "garden")).to_have_count(1)
    closed = bob.locator('.spaces-ended li[data-space="garden"]')
    expect(closed.locator(".group-name")).to_have_text("The garden")
    assert (wiki.root / layout.space("garden", "beds.md")).exists() and bob.request.get(beds).status == 404
    closed.get_by_role("button", name="Reopen…").click()
    expect(ask).to_contain_text("Reopen The garden? alice, bob will see it again, with everything in it.")
    ask.get_by_role("button", name="Yes, do it").click()
    expect(bob.locator(".users-done")).to_have_text("Reopened The garden: its members see it again.")
    expect(closed).to_have_count(0)
    expect(row(bob, "garden").locator(".group-who")).to_contain_text("you own it")
    assert bob.request.get(beds).status == 200


def closed_space(page, name, private):
    """bob's space name, made and closed; its row under Closed."""
    page.goto("/spaces")
    open_new(page)
    form = page.locator(".spaces-new")
    if private:
        form.get_by_label("Only me").check()
    form.locator('input[name="name"]').fill(name)
    form.locator('input[name="title"]').fill("My " + name)
    form.get_by_role("button", name="Make the space").click()
    expect(page.locator(".page-seen")).to_be_visible()
    page.goto("/spaces")
    attr = f'data-{"private-" if private else ""}space="{name}"'
    mine = page.locator(f".spaces-list li[{attr}]")
    mine.locator(".space-manage summary").click()
    mine.get_by_role("button", name="Close…").click()
    page.locator(".space-ask").get_by_role("button", name="Yes, do it").click()
    return page.locator(f".spaces-ended li[{attr}]")


@pytest.mark.parametrize("private", [False, True], ids=["shared", "private"])
@pytest.mark.parametrize("width", [1280, 390])
def test_delete_a_closed_space_for_good_by_keyboard(bob, wiki, private, width):
    """Delete for good… under Closed asks, with the cursor where the word is
    typed; another word is refused and the question stays; the right one,
    sent with Enter, deletes the space, and its row is gone. On a phone all
    of it fits the screen."""
    bob.set_viewport_size({"width": width, "height": 800})
    closed = closed_space(bob, "shed", private)
    expect(closed.get_by_role("button", name="Reopen…")).to_be_visible()

    def fits():
        assert page_fits(bob)
        for part in (bob.locator(".space-ask"), bob.locator(".space-ask input[name=typed]"), closed.get_by_role("button", name="Delete for good…")):
            if part.count():
                box = box_of(part)
                assert box["x"] >= 0 and box["x"] + box["width"] <= width, box

    fits()
    closed.get_by_role("button", name="Reopen…").focus()
    bob.keyboard.press("Tab")
    expect(closed.get_by_role("button", name="Delete for good…")).to_be_focused()
    bob.keyboard.press("Enter")
    ask, word = bob.locator(".space-ask"), bob.get_by_label("Word to type")
    expect(ask).to_contain_text("Delete My shed for good?")
    expect(ask).to_contain_text("Type shed to delete it.")
    expect(word).to_be_focused()
    fits()
    bob.keyboard.type("she")
    bob.keyboard.press("Enter")
    expect(bob.locator("p.users-error")).to_have_text("Nothing was deleted: to delete My shed for good, type shed.")
    expect(ask).to_contain_text("Delete My shed for good?")
    expect(word).to_be_focused()
    fits()
    bob.keyboard.type("shed")
    bob.keyboard.press("Enter")
    expect(bob.locator(".users-done")).to_have_text("My shed is deleted for good.")
    expect(closed).to_have_count(0)
    folder = layout.private("bob", "shed") if private else layout.space("shed")
    assert not (wiki.root / folder).exists()
    bob.goto("/spaces")
    assert "shed" not in bob.content()


def test_archive_a_space_and_unarchive_it(bob, wiki):
    """Archive under Manage…: the space leaves the Spaces menu for Archived,
    its page says under its title that it is archived and offers no Edit;
    Unarchive there brings it back as it was."""
    make_garden(bob)
    wiki.write(layout.space("garden", "beds"), "# Beds\n")
    bob.goto("/spaces")
    r = row(bob, "garden")
    r.locator(".space-manage summary").click()
    r.get_by_role("button", name="Archive", exact=True).click()
    expect(bob.locator(".users-done")).to_have_text("Archived The garden: nothing in it changes until it is unarchived.")
    archived = bob.locator('.spaces-archived li[data-space="garden"]')
    expect(archived).to_have_count(1)
    expect(bob.locator('.module-switch .module-link[data-module="spaces"]')).to_have_count(0)
    bob.goto("/page/" + layout.space("garden", "beds"))
    expect(bob.locator(".page-reads")).to_have_text("The garden is archived: nothing in it changes. Its owners unarchive it under Archived on Spaces.")
    expect(bob.get_by_role("link", name="Edit")).to_have_count(0)
    bob.goto("/spaces")
    archived.locator(".space-manage summary").click()
    archived.get_by_role("button", name="Unarchive", exact=True).click()
    expect(bob.locator(".users-done")).to_have_text("Unarchived The garden: its members write in it again as their roles say.")
    expect(bob.locator('.spaces-archived li[data-space="garden"]')).to_have_count(0)
    members_are(bob, "garden", "alice:writes, bob:owns")
    expect(row(bob, "garden").locator(".group-who")).to_contain_text("you own it")
    bob.goto("/page/" + layout.space("garden", "beds"))
    expect(bob.locator(".page-reads")).to_have_count(0)


def test_an_admin_outside_a_space_sees_its_row_but_no_way_in(page, wiki, monkeypatch):
    """An admin not in a space sees it under Other spaces, with its members
    and Manage…, but its title links nowhere and its pages stay closed."""
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1"), "bob": ("pw", "t2")})
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"role": "admin"}})
    page.request.post("/login", form={"username": "bob", "password": "pw"})
    assert page.request.post("/spaces", form={"name": "garden", "title": "The garden"}).ok
    sign_in(page, "alice")
    page.goto("/spaces")
    r = page.locator('#others ~ .spaces-list li[data-space="garden"]')
    expect(r.locator(".group-name")).to_contain_text("The garden")
    expect(r.locator(".group-who")).to_have_text("1 person")
    expect(r.locator('.space-manage input[name="members"]')).to_have_value("bob:owns")
    expect(r.locator(".space-manage summary")).to_be_visible()
    expect(r.locator("a")).to_have_count(0)
    assert page.request.get(f"/page/{layout.space("garden", "index")}").status == 404


def test_a_spaces_lists_show_by_their_addresses(bob, wiki):
    """A space's list is named with its space: /tasks?list=garden/beds
    shows its tasks, and so does the space's own general, where a deleted
    list's tasks go, at /tasks?list=garden/general; the main space's list
    of the same name keeps its own."""
    make_garden(bob)
    for place in ("group:garden", ""):
        assert bob.request.post("/tasks/new-list", form={"name": "beds", "for": place}).ok
    for title, ref in (("Dig the bed", "garden/beds"), ("Water the lawn", "beds")):
        assert bob.request.post("/api/tasks", data={"title": title, "list": ref}).status == 201
    bob.goto("/tasks?list=garden/beds&view=open&group=none")
    titles = bob.locator(".tasks-list .task-item .task-title")
    expect(titles).to_have_text(["Dig the bed"])
    bob.goto("/tasks?list=beds&view=open&group=none")
    expect(titles).to_have_text(["Water the lawn"])
    assert bob.request.post("/tasks/delete-list", form={"list": "garden/beds"}).ok
    bob.goto("/tasks?list=garden/general&view=open&group=none")
    expect(titles).to_have_text(["Dig the bed"])


def test_an_owner_lists_a_space_and_another_user_finds_it(bob, wiki):
    """Listed under Manage… shows the space to every user under Listed
    spaces on Spaces: its title, its name and its owner, and no way in."""
    make_garden(bob)
    bob.goto("/spaces")
    r = row(bob, "garden")
    r.locator(".space-manage summary").click()
    expect(r.locator(".space-listed-form")).to_contain_text("Every user sees its title, name and owners here")
    r.get_by_label("Listed", exact=True).check()
    r.locator(".space-listed-form").get_by_role("button", name="Save").click()
    expect(bob.locator(".users-done")).to_contain_text("Listed The garden")
    row(bob, "garden").locator(".space-manage summary").click()
    expect(row(bob, "garden").get_by_label("Listed", exact=True)).to_be_checked()
    sign_in(bob, "carol")
    bob.goto("/spaces")
    listed = bob.locator('#listed-spaces ~ .spaces-listed li[data-space="garden"]')
    expect(listed.locator(".group-name")).to_have_text("The garden (garden)")
    expect(listed.locator(".group-who")).to_have_text("owned by bob")
    expect(listed.locator("a")).to_have_count(0)
    expect(bob.locator(".spaces-list li[data-space='garden']")).to_have_count(1)


@pytest.mark.parametrize("width", [900, 390])
def test_managed_choice_sits_beside_its_words(bob, wiki, width):
    """Under Manage… Listed's box is a box's width at the start of its line,
    its words after it, not a field stretched across it; the Title's label
    is above its field, and nothing is wider than the screen of a phone."""
    make_garden(bob)
    bob.set_viewport_size({"width": width, "height": 900})
    bob.goto("/spaces")
    r = row(bob, "garden")
    r.locator(".space-manage summary").click()
    choice = r.locator("label", has_text="Listed").first
    box, words = box_of(choice.locator("input").first), box_of(choice)
    assert box["width"] < 30
    assert box["x"] - words["x"] < 5                              # the box opens its line, its words after it
    title, field = box_of(r.locator("label", has_text="Title")), box_of(r.get_by_label("Title"))
    assert field["y"] - title["y"] > 10 and abs(field["x"] - title["x"]) < 2  # its words above it, not beside
    assert bob.evaluate("document.documentElement.scrollWidth") <= width


def test_ask_to_join_tells_the_owner(bob, wiki):
    """Ask to join in a row of Listed spaces says Asked in its place, and
    the owner finds who asks on Updates, read with Mark read."""
    make_garden(bob)
    assert bob.request.post("/spaces/garden/listed", form={"listed": "yes"}).ok
    sign_in(bob, "carol")
    bob.goto("/spaces")
    listed = bob.locator('.spaces-listed li[data-space="garden"]')
    listed.get_by_role("button", name="Ask to join").click()
    expect(listed.locator(".space-asked")).to_have_text("· Asked")
    expect(listed.get_by_role("button", name="Ask to join")).to_have_count(0)
    bob.reload()
    expect(listed.locator(".space-asked")).to_have_text("· Asked")
    sign_in(bob, "bob")
    bob.goto("/updates")
    ask = bob.locator(".updates-ask")
    expect(ask.locator(".updates-row-what")).to_have_text("carol asks to join")
    expect(ask.locator(".updates-row-page")).to_have_text("The garden")
    expect(bob.locator(".updates-asks .updates-count")).to_have_text("1")
    ask.get_by_role("button", name="Mark read").click()
    expect(ask).to_have_class(re.compile("updates-read"))
    expect(bob.locator(".updates-asks .updates-count")).to_be_hidden()


@pytest.fixture()
def bob_in_family(page, wiki, monkeypatch):
    """The browser, signed in as bob, who is in family; carol is in dev."""
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1"), "bob": ("pw", "t2"), "carol": ("pw", "t3")})
    monkeypatch.setattr(settings, "USER_SETTINGS", {"bob": {"groups": "family"}, "carol": {"groups": "dev"}})
    page.request.post("/login", form={"username": "bob", "password": "pw"})
    return page


def test_make_a_space_completes_names_and_groups(bob_in_family, wiki):
    """The box to add an entry completes a user's name and, after @, a group
    of bob's (never dev, which he isn't in): Enter or Tab takes the
    suggestion as a row with its role; a name typed out is a row, unmarked,
    for the server to judge; the form sends the list as before."""
    page = bob_in_family
    page.goto("/spaces")
    open_new(page)
    page.get_by_label("The space's name").fill("garden")
    box = page.get_by_label("Who else is in it")
    box.press_sequentially("al")
    expect(page.locator(".wikilink-ac-item").first).to_have_text("alice")
    box.press("Enter")
    new = page.locator(".spaces-new")
    expect(new.get_by_label("The role of alice")).to_have_value("writes")
    expect(box).to_have_value("")
    box.press_sequentially("@")
    expect(page.locator(".wikilink-ac-item")).to_have_text(["@family"])
    box.press_sequentially("fa")
    box.press("Tab")
    expect(new.get_by_label("The role of @family")).to_have_value("writes")
    box.press_sequentially("@de")
    expect(page.locator(".wikilink-ac-item")).to_have_count(0)
    box.fill("")
    box.press_sequentially("ghost,")
    expect(new.locator('.roles-row[data-who="ghost"]')).to_be_visible()
    expect(new.locator(".roles-wrong")).to_have_count(0)    # bob's page doesn't know every name
    new.get_by_label("Take out ghost").click()
    expect(new.locator('input[name="members"]')).to_have_value("alice:writes, @family:writes")
    page.get_by_role("button", name="Make the space").click()
    page.wait_for_url(f"**/page/{layout.space("garden", "index")}")
    text = (wiki.root / layout.member_list("garden")).read_text()
    assert "alice:writes" in text and "@family:writes" in text


def test_manage_completes_by_click_and_backspace_takes_the_last_off(bob_in_family, wiki):
    """Under Manage… a click takes a suggestion, Escape closes the list,
    Backspace in the empty box takes the last entry off; on a phone the
    list hangs under the box, as wide as it."""
    page = bob_in_family
    page.set_viewport_size({"width": 390, "height": 800})
    make_garden(page)
    page.goto("/spaces")
    r = row(page, "garden")
    r.locator(".space-manage summary").click()
    box = r.get_by_label("Members", exact=True)
    box.press_sequentially("c")
    item = page.locator(".wikilink-ac-item", has_text="carol")
    expect(item).to_be_visible()
    shown, under = box_of(page.locator(".wikilink-ac")), box_of(box)
    assert abs(shown["x"] - under["x"]) < 1 and abs(shown["width"] - under["width"]) < 1
    assert shown["y"] >= under["y"] + under["height"] - 1
    item.click()
    expect(r.get_by_label("The role of carol")).to_have_value("writes")
    box.press_sequentially("a")
    expect(page.locator(".wikilink-ac")).to_be_visible()
    box.press("Escape")
    expect(page.locator(".wikilink-ac")).to_have_count(0)
    expect(box).to_have_value("a")
    box.fill("")
    box.press("Backspace")
    expect(r.locator('.roles-row[data-who="carol"]')).to_have_count(0)
    expect(r.locator('input[name="members"]')).to_have_value("alice:writes, bob:owns")


def test_a_member_typing_a_viewer_sees_no_mark(page, wiki, monkeypatch):
    """A viewer isn't offered to a member, who may still type them: no mark
    says they are no one, and the space is made with them in it."""
    monkeypatch.setattr(settings, "USERS", {"bob": ("pw", "t2"), "vera": ("pw", "t4")})
    monkeypatch.setattr(settings, "USER_SETTINGS", {"vera": {"role": "viewer"}})
    page.request.post("/login", form={"username": "bob", "password": "pw"})
    page.goto("/spaces")
    open_new(page)
    page.get_by_label("The space's name").fill("garden")
    page.get_by_label("Who else is in it").press_sequentially("vera,")
    new = page.locator(".spaces-new")
    expect(new.get_by_label("The role of vera")).to_be_visible()
    expect(new.locator(".roles-wrong")).to_have_count(0)
    page.get_by_role("button", name="Make the space").click()
    page.wait_for_url(f"**/page/{layout.space("garden", "index")}")
    assert "vera:writes" in (wiki.root / layout.member_list("garden")).read_text()


def test_an_admin_sees_a_name_that_is_none_marked(page, wiki, monkeypatch):
    """An admin's page knows every name an entry may have: a viewer is
    offered and unmarked, a name that is none is marked in the server's
    words before the form is sent."""
    monkeypatch.setattr(settings, "USERS", {"dana": ("pw", "t1"), "vera": ("pw", "t4")})
    monkeypatch.setattr(settings, "USER_SETTINGS", {"dana": {"role": "admin"}, "vera": {"role": "viewer"}})
    page.request.post("/login", form={"username": "dana", "password": "pw"})
    page.goto("/spaces")
    open_new(page)
    box = page.get_by_label("Who else is in it")
    box.press_sequentially("ve")
    expect(page.locator(".wikilink-ac-item").first).to_have_text("vera")
    box.press("Enter")
    box.press_sequentially("ghost,")
    new = page.locator(".spaces-new")
    expect(new.locator('.roles-row[data-who="ghost"] .roles-wrong')).to_have_text(say.space_no_one("ghost"))
    expect(new.locator('.roles-row[data-who="vera"] .roles-wrong')).to_have_count(0)


def test_only_me_makes_a_private_space_and_remove_keeps_its_pages(bob, wiki):
    """Only me hides the members field and makes a private space, whose
    home is made at the first visit; Spaces lists it under Only you, and
    Close under Manage… asks first and keeps everything, shown to nobody
    until Reopen under Closed."""
    bob.goto("/spaces")
    open_new(bob)
    members = bob.locator(".spaces-new .spaces-new-members")
    expect(members).to_be_visible()
    bob.get_by_label("Only me").check()
    expect(members).to_be_hidden()
    bob.get_by_label("With others").check()
    expect(members).to_be_visible()
    bob.get_by_label("Only me").check()
    bob.get_by_label("The space's name").fill("journal")
    bob.get_by_label("Its title").fill("Journal")
    bob.get_by_role("button", name="Make the space").click()
    bob.wait_for_url(f"**/page/{layout.private("bob", "journal", "index")}")
    expect(bob.locator("h1").first).to_contain_text("Journal")
    wiki.write(layout.private("bob", "journal", "day"), "# Day\n")
    bob.goto("/spaces")
    mine = bob.locator('.spaces-private li[data-private-space="journal"]')
    expect(mine.locator(".group-name")).to_have_text("Journal")
    mine.get_by_text("Manage…").click()
    mine.get_by_role("button", name="Close…").click()
    expect(bob.locator(".space-ask")).to_contain_text("Close your private space Journal?")
    bob.get_by_role("button", name="Yes, do it").click()
    expect(bob.locator(".users-done")).to_contain_text("Closed the space.")
    expect(bob.locator('.spaces-private li[data-private-space="journal"]')).to_have_count(0)
    assert (wiki.root / layout.private("bob", "journal", "day.md")).exists()
    bob.locator('.spaces-ended li[data-private-space="journal"]').get_by_role("button", name="Reopen…").click()
    expect(bob.locator(".space-ask")).to_contain_text("Reopen your private space Journal? Only you will see it")
    bob.get_by_role("button", name="Yes, do it").click()
    expect(bob.locator(".users-done")).to_contain_text("Reopened the private space Journal. Only you see it.")
    expect(bob.locator('.spaces-private li[data-private-space="journal"]')).to_be_visible()


def test_the_personal_spaces_title_is_what_it_is_called(bob, wiki):
    """Manage… of the first row under Only you, which has no Close…, gives
    the personal space a title: its row says it, the crumb of its pages, its
    line and its row in the strip's menu, each with its filled lock and its own
    tooltip; the phone's tab stays Private, and the row fits a phone. The
    others can be pinned, not it."""
    bob.request.post("/spaces", form={"for": "me", "name": "journal", "title": "Journal"})
    bob.request.post("/spaces", form={"name": "garden", "title": "Garden"})
    bob.goto("/spaces")
    mine = bob.locator(".spaces-private li").first
    expect(mine.locator(".group-name")).to_have_text("Private")
    expect(mine.locator(".group-who")).to_have_text("Your default private space: it can't be closed.")
    mine.get_by_text("Manage…").click()
    expect(mine.get_by_role("button")).to_have_text(["Save", "?"])
    mine.get_by_label("Title").fill("Quillwort and other days")
    mine.get_by_role("button", name="Save").click()
    expect(bob.locator(".users-done")).to_have_text("The private space is called Quillwort and other days now.")
    expect(mine.locator(".group-name")).to_have_text("Quillwort and other days")
    bob.set_viewport_size({"width": 360, "height": 740})
    mine.get_by_text("Manage…").click()
    assert page_fits(bob)
    expect(bob.locator('.action-buttons [data-module="private"]')).to_have_text("Private")
    bob.set_viewport_size({"width": 1280, "height": 800})
    line = bob.locator('.sidebar .module-link[data-module="private"]')
    tip = "Your default private space: only you see it"
    filled = lambda at: at.locator("svg rect").evaluate("e => getComputedStyle(e).fill !== 'none'")  # noqa: E731
    lines = bob.locator(".sidebar .nav-space")
    expect(lines).to_have_text(["Journal", "Garden"])
    box = edit_lines(bob, "spaces")
    expect(box.locator(".nav-edit-row")).to_have_text(["Journal", "Garden (garden)"])
    box.get_by_role("checkbox").last.click()
    expect(lines).to_have_text(["Journal"])
    bob.keyboard.press("Escape")
    mine.get_by_role("link", name="Quillwort and other days", exact=True).click()
    bob.wait_for_url(f"**/page/{layout.own('bob', 'index')}")
    expect(bob.locator(".breadcrumb").get_by_role("link", name="Quillwort and other days")).to_be_visible()
    bob.keyboard.press("b")   # folded: the lock opens the menu
    bob.locator('.module-switch .module-link[data-module="private"]').click()
    folded = bob.locator('.spaces-menu[data-module="private"]')
    items = folded.get_by_role("menuitem")
    expect(items).to_have_text(["Quillwort and other days", "Journal"])
    for at in (line, items.first):
        expect(at).to_have_accessible_name("Quillwort and other days")
        expect(at).to_have_accessible_description(tip)
        expect(at).to_have_attribute("title", tip)
        assert filled(at)
    assert not filled(items.nth(1))
    # One long word wraps: the menu doesn't scroll sideways.
    bob.goto("/spaces")
    mine.get_by_text("Manage…").click()
    mine.get_by_label("Title").fill("W" * 60)
    mine.get_by_role("button", name="Save").click()
    expect(mine.locator(".group-name")).to_have_text("W" * 60)
    bob.locator('.module-switch .module-link[data-module="private"]').click()
    expect(folded.get_by_role("menuitem").first).to_have_text("W" * 60)
    assert folded.evaluate("e => e.scrollWidth <= e.clientWidth")


@pytest.mark.parametrize("key, lined, of, names", [
    ("spaces", ".nav-space", "spaces", ["Journal (private)", "Garden (garden)"]),
    ("tasks", '.lists-rail-item[data-place^="list:"]', "lists", ["attic", "shop"])])
def test_the_last_line_can_be_taken_away(bob, wiki, key, lined, of, names):
    """In edit mode the last tick goes as any other: no line is left but the
    fixed ones, after a reload too, and Edit is still there to tick one again."""
    if key == "spaces":
        bob.request.post("/spaces", form={"for": "me", "name": "journal", "title": "Journal"})
        bob.request.post("/spaces", form={"name": "garden", "title": "Garden", "members": "alice"})
    else:
        for name in names:
            make_list(bob, name)
    bob.goto("/notes")
    section = bob.locator(f'.nav-section[data-section="{key}"]')
    lines, more = section.locator(lined), bob.locator(f".nav-more[data-of=more-{of}]")
    expect(lines).to_have_count(2)
    box = edit_lines(bob, key)
    assert len(lines_ticked(box)) == 2
    for left, name in ((1, names[1]), (0, names[0])):
        with bob.expect_response(re.compile("/pin-(space|list)$")):
            line_tick(box, name).click()
        expect(box.locator(".nav-edit-handle")).to_have_count(left)   # the answer is drawn
        assert len(lines_ticked(box)) == left
    bob.keyboard.press("Escape")
    for _ in range(2):
        expect(more).to_have_text("2 more")
        expect(lines).to_have_count(0)
        bob.reload()
    box = edit_lines(bob, key)
    assert lines_ticked(box) == []
    line_tick(box, names[0]).click()
    expect(box.locator(".nav-edit-handle")).to_have_count(1)
    bob.keyboard.press("Escape")
    expect(lines).to_have_count(1)
    expect(more).to_have_text("1 more")


def test_only_me_without_javascript_ignores_the_members(new_page, wiki, monkeypatch):
    """Without JavaScript Only me and With others are radio buttons, and the
    stylesheet alone hides the members field; with Only me the server
    doesn't read what it holds."""
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1"), "bob": ("pw", "t2")})
    page = new_page(java_script_enabled=False)
    page.request.post("/login", form={"username": "bob", "password": "pw"})
    page.goto("/spaces", ready=False, settled=False)   # no page code runs to be ready
    open_new(page)
    page.locator('.spaces-new input[name="members"]').fill("alice:owns")   # hidden once Only me is chosen, still sent
    page.get_by_label("Only me").check()
    expect(page.locator('.spaces-new input[name="members"]')).to_be_hidden()
    page.get_by_label("The space's name").fill("papers")
    page.get_by_role("button", name="Make the space").click()
    page.wait_for_url(f"**/page/{layout.private("bob", "papers", "index")}", ready=False)
    assert (wiki.root / layout.private_space_file("bob", "papers")).read_text() == "title = papers\n"


def test_a_new_space_says_what_the_choice_is(new_page, monkeypatch):
    """Each choice shows its own words alone, without JavaScript too."""
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1"), "bob": ("pw", "t2")})
    for scripts in (True, False):
        page = new_page(java_script_enabled=scripts)
        page.request.post("/login", form={"username": "bob", "password": "pw"})
        page.goto("/spaces", ready=scripts, settled=scripts)
        open_new(page)
        me = page.get_by_text("Private for good: nobody can be added, and admins don't see it.")
        others = page.get_by_text("Admins see that it exists and can add people.")
        expect(others).to_be_visible()
        expect(me).to_be_hidden()
        page.get_by_label("Only me").check()
        expect(me).to_be_visible()
        expect(others).to_be_hidden()


def test_new_space_opens_its_form(bob):
    """The button at the heading's right opens the form, a link to #new
    does, and after a refusal it is open with what was entered and why."""
    bob.goto("/spaces")
    button, form = bob.locator(".settings-new > summary"), bob.locator("#new")
    expect(button).to_have_text("New space")
    expect(form).to_be_hidden()
    title, there = box_of(bob.locator(".sheet > h1")), box_of(button)
    assert there["y"] < title["y"] + title["height"] and there["y"] + there["height"] > title["y"]   # on its line
    open_new(bob)
    form.get_by_label("The space's name").fill("main")
    form.get_by_label("Its title").fill("Another main")
    form.get_by_role("button", name="Make the space").click()
    expect(form).to_be_visible()
    expect(bob.locator(".settings-new .users-error")).to_be_visible()
    expect(bob.locator("[role=alert]")).to_have_count(1)
    expect(form.get_by_label("The space's name")).to_have_value("main")
    expect(form.get_by_label("Its title")).to_have_value("Another main")
    bob.goto("/page/main/index")
    bob.goto("/spaces#new")
    expect(form).to_be_visible()


def test_a_plain_member_opens_who_is_in_a_space(bob, wiki):
    """Who doesn't manage a space has no Manage…; the number of its people
    opens who they are, its member list, its address and its changes."""
    make_garden(bob)
    sign_in(bob, "alice")
    bob.goto("/spaces")
    r = row(bob, "garden")
    expect(r.locator(".space-manage")).to_have_count(0)
    expect(r.locator(".space-who > summary")).to_have_text("2 people · you write in it")
    expect(r.get_by_text("alice, bob", exact=True)).to_be_hidden()
    r.locator(".space-who > summary").click()
    expect(r.locator(".space-facts")).to_have_text("alice, bob · member list: alice:writes, bob:owns · address: garden")
    expect(r.locator(".space-changes")).to_contain_text("bob added alice:writes, bob:owns")


def test_manage_of_a_private_space_leads_to_where_its_pages_are_moved(bob, wiki):
    """Manage… of a private space says how to share something from it, its
    link the space's folder, where Move folder… is."""
    bob.request.post("/spaces", form={"for": "me", "name": "journal", "title": "Journal"})
    wiki.write(layout.private("bob", "journal", "day"), "# Day\n")
    bob.goto("/spaces")
    mine = bob.locator('.spaces-private li[data-private-space="journal"]')
    mine.get_by_text("Manage…").click()
    mine.get_by_role("link", name="Journal's pages").click()
    bob.wait_for_url(f"**/folder/{layout.private('bob', 'journal')}")
    expect(bob.get_by_role("button", name="Move folder…").first).to_be_visible()


def test_the_browser_refuses_a_bad_name_before_it_is_sent(page, wiki, monkeypatch):
    """A new space's and a group's name field each take only what their hint
    says: a pattern the browser can't read (it logs so) checks nothing."""
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1")})
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"role": "admin"}})
    page.request.post("/login", form={"username": "alice", "password": "pw"})
    page.request.post("/groups", form={"name": "dev", "people": "alice"})
    logged = []
    page.on("console", lambda m: logged.append(m.text))
    for path, fields in (("/spaces", ["name"]), ("/groups", ["group", "name", "name"])):   # a new one, one of groups, Rename
        page.goto(path)
        found = page.locator("input[pattern]").evaluate_all("""els => els.map(el => {
            const good = v => { el.value = v; return el.checkValidity(); };
            return [el.name, ["dev-2", "7up", "a", "Dev-2", "Z"].every(good), ["a b", "a_b", "-a", "a!", "a^", "a[", "a`", "a\\\\", "é", "\u212a"].filter(good)];
        })""")
        assert sorted(found) == [[name, True, []] for name in fields], path
    # Capitals are taken; the space and the group then have the lowercase name.
    page.goto("/spaces")
    open_new(page)
    page.get_by_label("The space's name").fill("Recipes")
    page.get_by_role("button", name="Make the space").click()
    page.wait_for_url(f"**/page/{layout.space('recipes', 'index')}")
    page.goto("/spaces")
    expect(row(page, "recipes")).to_be_visible()
    page.goto("/groups")
    renamed = page.locator('.groups-list li[data-group="dev"]')
    renamed.locator("summary").click()
    renamed.get_by_label("Name", exact=True).fill("Cooks")
    renamed.get_by_role("button", name="Rename").click()
    expect(page.locator(".groups-list .group-name")).to_have_text(["cooks"])
    assert not [text for text in logged if "regular expression" in text], logged


@pytest.mark.parametrize("width", [1280, 390])
def test_an_admin_adds_the_main_space(page, wiki, monkeypatch, width):
    """Nobody in the main space: its line stands above the spaces, and the
    form says what the first list chosen does. Only people I choose asks,
    with the pages it opens, and the yes leaves the admin with its
    Manage…, to add the others."""
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1"), "bob": ("pw", "t2")})
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"role": "admin"}})
    wiki.write("main/plans", "# Plans\n")
    page.set_viewport_size({"width": width, "height": 800})
    sign_in(page, "alice")
    (wiki.root / layout.member_list("main")).write_text("members = \n")
    time.sleep(1.1)   # a look at the spaces' files is at most once a second
    page.goto("/spaces#main-space")
    line = page.locator("#main-space")
    expect(line).to_contain_text("nobody is in it, so it isn't shown")
    line.locator("summary").click()
    everyone, chosen = line.locator(".space-add-everyone"), line.locator(".space-add-chosen")
    expect(line.get_by_label("Everyone who uses this wiki")).to_be_checked()
    expect(everyone).to_be_visible()
    expect(chosen).to_be_hidden()
    assert page_fits(page)
    line.get_by_label("Only people I choose").check()
    expect(everyone).to_be_hidden()
    expect(chosen).to_be_visible()
    line.get_by_role("button", name="Add it…").click()
    expect(page.locator(".space-ask")).to_contain_text(re.compile(r"^\s*alice will see Wiki: its \d+ pages?, lists and history"))
    assert page_fits(page)
    page.get_by_role("button", name="Yes, do it").click()
    expect(page.locator("#main-space")).to_have_count(0)
    members_are(page, "main", "alice:owns")
