"""Spaces made and managed in the browser (docs/spec/users.md, Making
and managing a space): whoever may write makes a space on /spaces and owns it; its owners,
and an admin who isn't in it, change its member list and title and remove
it; whoever its list names leaves it, but its last owner. Each change is a
write, so a viewer who owns changes nothing. A change that takes the space
from anyone, or shows it to anyone new, is asked first, and so is an end.
A space's name is taken for good, and shown to no one outside it but an
admin.

alice, bob and carol are editors, dana an admin, vera a viewer; carol is in
dev (a group on the host, whose space dev/ the fixtures write as
`@dev:writes`). alice makes the space garden with bob in it."""

import html
import re
import subprocess
import time
from urllib.parse import urlencode

import pytest

from tests import layout
from tests import said as say
from tests import settings
from tests.conftest import HOST, batch_yes, form_yes, make_space_repo, put_yes, wait_for_space_repo, write_page
from tests.test_oauth import asking, register

USERS = {name: (f"{name}-pw", f"{name}-token") for name in ("alice", "bob", "carol", "dana", "vera")}


def git(wiki, *args, space=layout.MAIN):
    """git in the space's repository (main's by default)."""
    return subprocess.run(["git", *args], cwd=wiki / space, capture_output=True, text=True, check=True,
                          env=settings.GIT_ENV).stdout.strip()


@pytest.fixture()
def wiki(git_wiki_dir, monkeypatch):
    monkeypatch.setattr(settings, "USERS", dict(USERS))
    monkeypatch.setattr(settings, "USER_SETTINGS", {"carol": {"groups": "dev"}, "dana": {"role": "admin"}, "vera": {"role": "viewer"}})
    w = git_wiki_dir
    write_page(w, layout.page(layout.space("dev"), "notes"), "# Dev notes\n")
    (w / layout.space("attic")).mkdir(parents=True)
    (w / layout.space("attic", "diary.md")).write_text("# Diary\n\nonlythem\n")
    make_space_repo(w, layout.space("attic"))
    wait_for_space_repo(w, layout.page(layout.space("attic"), "diary"))
    return w


def sign_in(client, name):
    client.post("/logout", headers=HOST)
    assert client.post("/login", data={"username": name, "password": USERS[name][0]}, headers=HOST).status_code == 302
    return client


def until(check):
    for _ in range(60):       # a change of a space's file waits for the requests running
        if check():
            return True
        time.sleep(0.1)
    return check()


def body(resp):
    return html.unescape(resp.get_data(as_text=True))


def page(client, path="/spaces"):
    return body(client.get(path, headers=HOST))


def confirmed_of(text):
    """The yes a question's form sends back."""
    return re.search(r'name="confirmed" value="([^"]*)"', text).group(1)


def set_members(client, space, members):
    """The space's member list set to members, saying yes to its question."""
    resp = client.post(f"/spaces/{space}/members", data={"members": members}, headers=HOST)
    if resp.status_code != 200:
        return resp
    return client.post(f"/spaces/{space}/members", data={"members": members, "confirmed": confirmed_of(body(resp))}, headers=HOST)


def space_file(wiki, name):
    path = wiki / layout.member_list(name)
    return path.read_text() if path.exists() else ""


def write_space(wiki, name, text):
    path = wiki / layout.member_list(name)
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(text)
    path.chmod(0o600)
    time.sleep(1.1)           # a look at the spaces' files is at most once a second


def make(client, name, members="", title=""):
    return client.post("/spaces", data={"name": name, "title": title, "members": members}, headers=HOST)


def garden(client, wiki):
    """alice makes the garden with bob, and opens its home."""
    sign_in(client, "alice")
    resp = make(client, "garden", "bob", "The garden")
    assert resp.status_code == 303 and resp.headers["Location"] == "/groups/garden?made", body(resp)[:500]
    make_space_repo(wiki, layout.space("garden"))   # a space made while running has no repository yet (rule 7: the server makes none)
    assert until(lambda: client.get("/groups/garden", headers=HOST).status_code == 302)
    return resp


def test_whoever_may_write_makes_a_space_and_owns_it(client, wiki):
    """Make the space writes its file (the maker owning it) and nothing
    else; its home is made at the first visit, committed by its maker.
    Spaces lists it for who is in it, by its title, and for no one else."""
    sign_in(client, "alice")
    text = page(client)
    assert re.findall(r'data-space="([^"]+)"', text) == ["main"] and 'action="/spaces"' in text   # the main space alone, first
    assert '<a href="/spaces" aria-current="page">Spaces</a>' in text and '<a href="/groups">Groups</a>' in text   # beside Groups
    head = git(wiki, "rev-parse", "HEAD")
    resp = make(client, "Garden", "bob", "The garden")
    assert resp.status_code == 303 and resp.headers["Location"] == "/groups/garden?made"
    assert space_file(wiki, "garden") == "members = bob:writes, alice:owns\ntitle = The garden\n"
    assert git(wiki, "rev-parse", "HEAD") == head and not (wiki / layout.space("garden")).exists()
    resp = client.get("/groups/garden", headers=HOST)
    assert resp.status_code == 302 and resp.headers["Location"] == f"/page/{layout.space("garden", "index")}"
    assert (wiki / layout.space("garden", "index.md")).read_text().startswith("# The garden\n\n_What is this space for?")
    assert git(wiki, "log", "-1", "--format=%an") == "alice"
    row = page(client).split('data-space="garden"', 1)[1].split("</li>", 1)[0]
    assert "The garden" in row and "bob:writes, alice:owns" in row and "alice, bob" in row and "you own it" in row
    assert 'action="/spaces/garden/members"' in row and "Leave…" not in row       # the last owner doesn't leave
    sign_in(client, "bob")
    row = page(client).split('data-space="garden"', 1)[1].split("</li>", 1)[0]
    assert "you write in it" in row and "Leave…" in row and 'action="/spaces/garden/members"' not in row   # Manage… lists, changes nothing
    sign_in(client, "carol")
    assert "garden" not in page(client).lower()


@pytest.mark.parametrize("who", ["vera", "visitor", "token"])
def test_who_changes_nothing_makes_no_space(client, wiki, who, monkeypatch):
    if who == "visitor":
        monkeypatch.setattr(settings, "ENV", {"ZONE_PUBLIC": "edit"})     # a wiki public to edit: a visitor still makes no space
        client.post("/logout", headers=HOST)
        headers = HOST
    elif who == "token":
        client.post("/logout", headers=HOST)
        headers = {**HOST, "Authorization": f"Bearer {USERS['alice'][1]}"}
    else:
        sign_in(client, who)
        headers = HOST
    resp = client.post("/spaces", data={"name": "porch", "members": ""}, headers=headers)
    assert resp.status_code in (302, 403, 404)          # 302: to the login page, for what has no session
    assert not (wiki / layout.member_list("porch")).exists()


def test_the_names_a_space_cant_have(client, wiki):
    """The words that stand for places and people, and what is no name;
    a user's name and a group's are free (a group has no folder); a name
    whose history git still holds is taken, and "taken" is all that is said."""
    sign_in(client, "alice")
    for name in ("main", "private", "everyone", "admins", "shared", "a_b", "x" * 41):
        resp = make(client, name)
        assert resp.status_code == 400 and "can't be a space's name" in body(resp), name
    resp = make(client, "attic")
    assert resp.status_code == 409 and "The name attic is taken" in body(resp)
    assert "onlythem" not in body(resp) and layout.space("attic") not in body(resp)
    assert not (wiki / layout.member_list("attic")).exists()
    resp = make(client, "dev")                         # the fixtures' space of the group dev
    assert resp.status_code == 409 and "is taken" in body(resp)
    assert client.post("/groups", data={"name": "crew", "people": ""}, headers=HOST).status_code == 303
    for name in ("bob", "crew"):
        assert make(client, name).status_code == 303, name


def test_asking_for_taken_names_is_throttled(client, wiki):
    """Five taken names are free, the next waits: "taken" tells that a
    space of the name is or was."""
    sign_in(client, "alice")
    for _ in range(5):
        assert make(client, "attic").status_code == 409
    resp = make(client, "attic")
    assert resp.status_code == 429 and "attic" not in body(resp).split("<h1>Spaces</h1>", 1)[1].split("<h2", 1)[0].replace('value="attic"', "")


def test_only_a_made_space_clears_the_count_of_taken_names(client, wiki):
    """A refusal that isn't "taken" (a name no space can have) neither
    counts nor clears: between taken names it doesn't buy more tries.
    A space really made clears the count."""
    sign_in(client, "alice")
    for _ in range(4):
        assert make(client, "attic").status_code == 409
    assert make(client, "porch").status_code == 303
    for _ in range(4):
        assert make(client, "attic").status_code == 409
        assert make(client, "main").status_code == 400
    assert make(client, "attic").status_code == 409
    assert make(client, "attic").status_code == 429


def test_owners_and_an_admin_outside_manage_a_space(client, wiki):
    """Its owner and an admin who isn't in it change its title; a member
    who writes, an outsider and a viewer who owns don't. The admin isn't
    led into its pages, and isn't let in by managing it."""
    garden(client, wiki)
    write_space(wiki, "porch", "members = vera:owns, alice:owns\n")
    for who, status in (("bob", 403), ("carol", 404)):
        sign_in(client, who)
        resp = client.post("/spaces/garden/title", data={"title": who}, headers=HOST)
        assert resp.status_code == status, who
        assert "garden" not in body(resp).lower() or who == "bob"
    sign_in(client, "vera")
    assert client.post("/spaces/porch/title", data={"title": "Vera's"}, headers=HOST).status_code == 403
    assert client.post("/spaces/porch/members", data={"members": "vera:owns"}, headers=HOST).status_code == 403
    assert "title" not in space_file(wiki, "porch") and "alice" in space_file(wiki, "porch")
    sign_in(client, "dana")
    text = page(client)
    row = text.split('data-space="garden"', 1)[1].split("</li>", 1)[0]
    assert "Other spaces" in text and "bob:writes, alice:owns" in row and "1 pages" in row
    assert 'href="/groups/garden"' not in text and f'href="/page/{layout.space("garden")}' not in text
    resp = client.post("/spaces/garden/title", data={"title": "Beds"}, headers=HOST)
    assert resp.status_code == 303 and "title = Beds" in space_file(wiki, "garden")
    assert client.get(f"/page/{layout.space("garden", "index")}", headers=HOST).status_code == 404
    sign_in(client, "alice")
    assert client.post("/spaces/garden/title", data={"title": "The beds"}, headers=HOST).status_code == 303
    assert until(lambda: "The beds" in page(client))


def test_taking_someone_out_is_asked_first(client, wiki):
    """Taking bob out says whom it takes the space from, and the change is
    made only with that list confirmed; letting everyone in says whom it
    shows the space to. A list keeps an owner."""
    garden(client, wiki)
    resp = client.post("/spaces/garden/members", data={"members": "alice:owns"}, headers=HOST)
    text = body(resp)
    assert resp.status_code == 200 and say.no_longer_sees_space("bob", "The garden") in text
    assert 'name="members" value="alice:owns"' in text and "bob:writes" in space_file(wiki, "garden")
    yes = confirmed_of(text)
    resp = client.post("/spaces/garden/members", data={"members": "alice:owns, everyone"}, headers=HOST)
    assert say.will_see_space("carol, dana, vera", "The garden") in body(resp) and "bob will no longer" not in body(resp)   # everyone takes bob in
    for wrong in ("alice:owns", confirmed_of(body(resp))):                       # the list, or the yes to another change
        resp = client.post("/spaces/garden/members", data={"members": "alice:owns", "confirmed": wrong}, headers=HOST)
        assert resp.status_code == 200 and say.no_longer_sees_space("bob", "The garden") in body(resp), wrong
    resp = client.post("/spaces/garden/members", data={"members": "alice:owns", "confirmed": yes}, headers=HOST)
    assert resp.status_code == 303 and "members = alice:owns\n" in space_file(wiki, "garden")
    for members, said in (("alice", "keeps an owner"), ("alice:owns, ghost", "names no user or group"),
                          ("everyone:owns, alice:owns", "isn't an entry")):
        resp = client.post("/spaces/garden/members", data={"members": members, "confirmed": members}, headers=HOST)
        assert resp.status_code == 400 and said in body(resp), members
    sign_in(client, "bob")
    assert client.get(f"/page/{layout.space("garden", "index")}", headers=HOST).status_code == 404


def test_a_yes_to_a_member_change_is_to_its_own_space(client, wiki):
    """Letting bob into two spaces of one title and one list asks the same
    question; the shed's yes asks again for the barn, and lets him into the
    shed."""
    for name in ("shed", "barn"):
        write_space(wiki, name, "title = Store\nmembers = alice:owns\n")
    sign_in(client, "alice")
    asked = {}
    for name in ("shed", "barn"):
        resp = client.post(f"/spaces/{name}/members", data={"members": "alice:owns, bob"}, headers=HOST)
        assert resp.status_code == 200 and say.will_see_space("bob", "Store") in body(resp), name
        asked[name] = confirmed_of(body(resp))
    resp = client.post("/spaces/barn/members", data={"members": "alice:owns, bob", "confirmed": asked["shed"]}, headers=HOST)
    assert resp.status_code == 200 and say.will_see_space("bob", "Store") in body(resp)
    assert "bob" not in space_file(wiki, "barn")
    resp = client.post("/spaces/shed/members", data={"members": "alice:owns, bob", "confirmed": asked["shed"]}, headers=HOST)
    assert resp.status_code == 303 and "bob" in space_file(wiki, "shed")


def test_who_is_named_leaves_but_the_last_owner(client, wiki):
    garden(client, wiki)
    resp = client.post("/spaces/garden/leave", headers=HOST)
    assert resp.status_code == 400 and "last owner" in body(resp)
    sign_in(client, "carol")
    assert client.post("/spaces/garden/leave", headers=HOST).status_code == 404
    sign_in(client, "bob")
    resp = client.post("/spaces/garden/leave", headers=HOST)
    assert resp.status_code == 303 and resp.headers["Location"] == "/spaces?done=left"
    assert "bob" not in space_file(wiki, "garden")
    assert until(lambda: "garden" not in page(client).lower())


def test_an_owner_makes_a_member_one_who_reads_and_they_may_leave(client, wiki):
    """The list's field takes reads (the command line too: go/spacecommand_test.go):
    lowering bob to read is asked first, though he still sees the garden;
    he then reads its home and changes nothing of it, and may leave it."""
    garden(client, wiki)
    resp = client.post("/spaces/garden/members", data={"members": "alice:owns, bob:reads"}, headers=HOST)
    assert resp.status_code == 200 and say.no_longer_writes_space("bob", "The garden") in body(resp)
    assert "will no longer see" not in body(resp) and "bob:writes" in space_file(wiki, "garden")
    assert set_members(client, "garden", "alice:owns, bob:reads").status_code == 303
    assert "bob:reads" in space_file(wiki, "garden")
    sign_in(client, "bob")
    assert until(lambda: client.get(f"/page/{layout.space("garden", "index")}", headers=HOST).status_code == 200)
    shown = page(client)
    assert "alice:owns, bob:reads" in re.sub(r"<[^>]+>", "", shown) and "you read in it" in shown
    before = (wiki / layout.space("garden", "index.md")).read_text()
    assert client.post(f"/api/save/{layout.space("garden", "index")}", data={"content": "# Bob\n"}, headers=HOST).status_code == 403
    assert (wiki / layout.space("garden", "index.md")).read_text() == before
    resp = client.post("/spaces/garden/leave", headers=HOST)
    assert resp.status_code == 303 and "bob" not in space_file(wiki, "garden")


def asks(client, members):
    """What setting the garden's list to members asks, unanswered: the question alone."""
    resp = client.post("/spaces/garden/members", data={"members": members}, headers=HOST)
    assert resp.status_code == 200, (members, resp.status_code)
    return re.search(r'class="users-error space-ask"[^>]*>\s*<p>(.*?)</p>', body(resp), re.S).group(1)


def test_the_question_says_who_no_longer_writes_and_who_now_does(client, wiki):
    """A role lowered to reads, or raised from it, is asked first and said
    by the people it comes to, through a group and everyone too; who only
    reads counts among who sees the space and who loses it; a viewer, who
    changes nothing anyway, is neither lowered nor raised."""
    garden(client, wiki)
    assert set_members(client, "garden", "alice:owns, bob, @dev").status_code == 303
    text = asks(client, "alice:owns, bob, @dev:reads")                      # carol, through dev
    assert say.no_longer_writes_space("carol", "The garden") in text and "bob will" not in text
    assert set_members(client, "garden", "alice:owns, bob:reads, @dev:reads").status_code == 303
    text = asks(client, "alice:owns, bob, @dev:reads")
    assert say.now_writes_space("bob", "The garden") + " " + say.SAVE_TO_CHANGE in text and "carol" not in text
    text = asks(client, "alice:owns, bob:reads")                             # carol, a reader, loses it
    assert say.no_longer_sees_space("carol", "The garden") in text and "bob will" not in text
    text = asks(client, "alice:owns, bob:reads, @dev:reads, dana:reads")     # dana, a reader, gains it
    assert say.will_see_space("dana", "The garden") in text
    text = asks(client, "alice:owns, bob, everyone:reads")                   # gains as a reader, raised, both said
    assert say.will_see_space("dana, vera", "The garden") in text and say.now_writes_space("bob", "The garden") in text
    assert set_members(client, "garden", "alice:owns, everyone:reads").status_code == 303
    text = asks(client, "alice:owns, everyone")
    assert say.now_writes_space("bob, carol, dana", "The garden") in text and "will see" not in text
    assert set_members(client, "garden", "alice:owns, everyone").status_code == 303
    text = asks(client, "alice:owns, everyone:reads")
    assert say.no_longer_writes_space("bob, carol, dana", "The garden") in text and "vera" not in text


def test_a_space_removed_deletes_its_pages_and_keeps_its_name(client, wiki):
    """Remove asks first, then deletes its pages (in git still), keeps its
    file as ended: listed under Ended alone, its name taken
    (tests/test_spaces_ended.py has the rest)."""
    garden(client, wiki)
    resp = client.post("/spaces/garden/end", data={"pages": "delete"}, headers=HOST)
    text = body(resp)
    assert resp.status_code == 200 and "Remove The garden and delete its 1 page?" in text and "alice, bob" in text
    assert (wiki / layout.space("garden", "index.md")).exists()
    confirmed = re.search(r'name="confirmed" value="([^"]*)"', text).group(1)
    resp = client.post("/spaces/garden/end", data={"pages": "delete", "confirmed": confirmed}, headers=HOST)
    assert resp.status_code == 303 and resp.headers["Location"] == "/spaces?done=ended"
    assert not any((wiki / layout.space("garden")).rglob("*.md")) and "ended = yes" in space_file(wiki, "garden")
    assert until(lambda: client.get("/groups/garden", headers=HOST).status_code == 404)
    assert page(client).count('data-space="garden"') == 1 and '<h2 id="ended-spaces">' in page(client)
    assert make(client, "garden").status_code == 409


def test_a_space_whose_lists_cant_be_read_isnt_removed(client, wiki):
    """Remove reads the space's lists strictly: a lists.json that can't be
    read refuses it, naming the file, and nothing is deleted (it used to
    read as "no lists", and the folder went with every list in it)."""
    garden(client, wiki)
    registry, stray = wiki / layout.lists_file(layout.space("garden")), wiki / layout.list_dir(layout.space("garden"), "seeds") / "tasks.json"
    stray.parent.mkdir(parents=True)
    stray.write_text('[{"id": "t1", "title": "Sow", "created_at": "2026-01-01T00:00:00Z"}]')
    registry.write_text("{not json")
    resp = client.post("/spaces/garden/end", data={"pages": "delete"}, headers=HOST)
    assert resp.status_code == 409 and layout.lists_file(layout.space("garden")) in body(resp), body(resp)[:500]
    assert registry.exists() and stray.exists() and (wiki / layout.space("garden", "index.md")).exists()
    assert "ended = yes" not in space_file(wiki, "garden")


def test_a_space_removed_moves_its_pages_where_its_owner_writes(client, wiki):
    garden(client, wiki)
    sign_in(client, "dana")
    resp = client.post("/spaces/garden/end", data={"pages": "move", "to": "main", "folder": "beds"}, headers=HOST)
    assert resp.status_code == 403 and "only by deleting" in body(resp)
    sign_in(client, "alice")
    resp = client.post("/spaces/garden/end", data={"pages": "move", "to": "dev", "folder": ""}, headers=HOST)
    assert resp.status_code == 400 and "You don't write in a space called dev" in body(resp)
    row = page(client).split('data-space="garden"', 1)[1].split("\n  </li>", 1)[0]
    assert 'name="folder" autocomplete' in row and 'value="garden"' not in row     # no folder made up from its name
    assert "sees the folder's name" in row
    resp = client.post("/spaces/garden/end", data={"pages": "move", "to": "main", "folder": ""}, headers=HOST)
    assert resp.status_code == 400 and "Say the folder its pages go into" in body(resp)
    data = {"pages": "move", "to": "main", "folder": "beds"}
    resp = client.post("/spaces/garden/end", data=data, headers=HOST)
    assert "move its 1 page to main/beds/ in Wiki" in body(resp)
    confirmed = re.search(r'name="confirmed" value="([^"]*)"', body(resp)).group(1)
    assert client.post("/spaces/garden/end", data={**data, "confirmed": confirmed}, headers=HOST).status_code == 303
    assert (wiki / layout.page(layout.MAIN, "beds/index.md")).exists() and not any((wiki / layout.space("garden")).rglob("*.md"))


def test_an_ended_spaces_pages_are_offered_only_where_its_owner_writes(client, wiki):
    """alice, outside the main space, isn't offered it as where garden's
    pages go: with no other space of hers, Remove offers only to delete."""
    garden(client, wiki)
    write_space(wiki, "main", "members = bob:writes, admins:owns\n")
    row = page(client).split('data-space="garden"', 1)[1].split("\n  </li>", 1)[0]
    assert 'action="/spaces/garden/end"' in row and 'value="delete"' in row
    assert 'value="main"' not in row and "main space" not in row and 'value="move"' not in row, row


def test_no_outsider_learns_a_spaces_name(client, wiki):
    """Links that name a space say nothing to who isn't in it, and every
    refusal reads as for a space that isn't there."""
    garden(client, wiki)
    sign_in(client, "carol")
    for done in ("made", "members", "title"):
        assert "garden" not in page(client, f"/spaces?done={done}&space=garden").lower()
    for path in ("/spaces/garden/title", "/spaces/garden/members", "/spaces/garden/leave", "/spaces/garden/end",
                 "/spaces/nothere/title", "/spaces/nothere/members"):
        resp = client.post(path, data={"title": "x", "members": "carol:owns", "pages": "delete"}, headers=HOST)
        assert resp.status_code == 404 and "garden" not in body(resp).lower(), path
    assert client.get("/groups/garden", headers=HOST).status_code == 404
    resp = client.get("/groups/garden?made", headers=HOST)                       # what Make the space leads to
    assert resp.status_code == 303 and resp.headers["Location"] == "/spaces?done=made&space=garden"
    assert "garden" not in page(client, resp.headers["Location"]).lower()
    # A space carol is in, but can't move pages to, names no other.
    resp = client.post("/spaces/dev/end", data={"pages": "move", "to": "garden"}, headers=HOST)
    assert "garden" not in body(resp).lower().replace('value="garden"', "") or resp.status_code in (403, 404)


def test_its_pages_name_it_by_its_title(client, wiki):
    """The row under a page's title, the first crumb and the page list's
    tooltip name the space by its title, its address by its name."""
    garden(client, wiki)
    text = page(client, f"/page/{layout.space("garden", "index")}")
    assert '<a class="page-seen" href="/groups/garden">👥 The garden: alice and bob see this page.</a>' in text
    assert f'<a href="/folder/{layout.space("garden")}">👥 The garden</a>' in text   # the first crumb, to the space's folder view
    listed = {p["slug"]: p for p in client.get("/api/pages-list", headers=HOST).get_json()}
    assert (listed[layout.space("garden", "index")]["group"], listed[layout.space("garden", "index")]["space"]) == ("garden", "The garden")


def test_a_space_offered_by_title_shows_its_name_too(client, wiki):
    """Titles are no one's: carol makes a space with the garden's title and
    puts alice in it. Wherever a space is offered by its title (the space
    switcher, its tooltip, search's Where, a new page's and a new list's
    For, Move to space…, Remove's targets), its name stands beside it, so the two
    are told apart."""
    garden(client, wiki)
    sign_in(client, "carol")
    assert make(client, "garden-x", "alice", "The garden").status_code == 303
    make_space_repo(wiki, layout.space("garden-x"))
    time.sleep(1.2)         # the repository list is looked at again at most once a second
    sign_in(client, "alice")
    assert until(lambda: "(garden-x)" in page(client))
    write_page(wiki, layout.page(layout.own("alice"), "mine"), "# Mine\n")
    text = page(client, f"/page/{layout.own("alice", "mine")}")
    for name in ("garden", "garden-x"):
        assert f'<a href="/groups/{name}" role="menuitem">👥 The garden ({name})</a>' in text, name   # the switcher
        assert f'<option value="{name}">👥 The garden ({name})</option>' in text, name                # search's Where
        assert f'<strong>The garden ({name})</strong>' in text, name                                   # Move to space…
    assert 'data-module="spaces" title="Your spaces"' in text                  # the menu names them, the tooltip not again
    text = page(client, "/new")
    assert say.members_see("The garden (garden)") in text and say.members_see("The garden (garden-x)") in text
    text = page(client, "/tasks")
    assert say.members_see("The garden (garden-x)") in text
    row = page(client).split('data-space="garden"', 1)[1].split("</li>", 1)[0]
    assert '<option value="garden-x">The garden (garden-x)</option>' in row                             # Remove's targets
    text = body(client.get("/oauth/authorize?" + urlencode(asking(register(client))), headers=HOST))
    for name in ("garden", "garden-x"):
        assert re.search(rf'value="space:{name}"[^>]*> <span>The space <strong>The garden \({name}\)</strong>', text), name  # a connection's What may it see?


def test_an_admin_who_lets_themselves_in_is_seen_to(client, wiki):
    """An admin outside the garden adds herself and takes herself out
    again: under Manage… its members, bob too, who doesn't own it, read
    both changes, by whom; carol, outside it, reads nothing of it."""
    garden(client, wiki)
    sign_in(client, "dana")
    for members in ("bob:writes, alice:owns, dana", "bob:writes, alice:owns"):
        assert set_members(client, "garden", members).status_code == 303
    sign_in(client, "bob")
    row = page(client).split('data-space="garden"', 1)[1].split("\n  </li>", 1)[0]   # its changes are a list in it
    assert "Manage…" in row and 'action="/spaces/garden/members"' not in row       # read only
    changes = row.split('class="space-changes"', 1)[1]
    assert re.search(r"dana</strong> took out dana\b", changes) and re.search(r"dana</strong> added dana:writes", changes)
    assert changes.index("took out") < changes.index("added")                        # newest first
    assert "alice</strong> added bob:writes, alice:owns" in changes                   # the space made
    sign_in(client, "carol")
    assert "garden" not in page(client).lower()


def test_an_admin_who_comes_in_by_a_group_is_seen_to(client, wiki):
    """garden's list names @dev: an admin outside it puts herself into dev
    (an admin manages every group), and so into garden, and takes herself
    out again. Under Manage… its members read who came in and who left,
    by whom, though its list didn't change."""
    garden(client, wiki)
    write_space(wiki, "garden", "members = bob:writes, alice:owns, @dev:writes\n")
    sign_in(client, "dana")
    for people in ("carol, dana", "carol"):
        resp = client.post("/groups/dev/people", data={"people": people, "owners": ""}, headers=HOST)
        assert resp.status_code == 303, body(resp)[:300]
    sign_in(client, "bob")
    row = page(client).split('data-space="garden"', 1)[1].split("\n  </li>", 1)[0]
    changes = row.split('class="space-changes"', 1)[1]
    assert re.search(r"dana</strong> changed a group it names or who is an admin: dana left", changes), changes
    assert re.search(r"dana</strong> changed a group it names or who is an admin: dana came in", changes), changes
    assert changes.index("dana left") < changes.index("dana came in")                 # newest first


def test_a_made_space_that_is_no_group_has_lists(client, wiki):
    """The For menu offers a made space by its name, a group's or not: a
    list is made there, moved there and shared there, and its members see
    it. Who isn't in it is refused in the same words whether it is there
    or not."""
    garden(client, wiki)                                   # no group is called garden
    assert 'value="group:garden"' in page(client, "/tasks")
    resp = client.post("/tasks/new-list", data={"name": "seeds", "for": "group:garden"}, headers=HOST)
    assert resp.headers["Location"] == "/tasks?list=garden/seeds", resp.headers["Location"]
    assert client.post("/tasks/new-list", data={"name": "beds"}, headers=HOST).status_code == 302
    resp = form_yes(client, "/tasks/list-for", {"list": "beds", "for": "group:garden"})
    assert "for_to=" not in resp.headers["Location"], resp.headers["Location"]
    assert client.post("/tasks/new-list", data={"name": "pots", "private": "1"}, headers=HOST).status_code == 302
    resp = form_yes(client, "/tasks/share-list", {"list": "private/pots", "for": "group:garden"})
    assert "share_for=" not in resp.headers["Location"], resp.headers["Location"]
    lists = (wiki / layout.lists_file(layout.space("garden"))).read_text()
    assert all(f'"{name}"' in lists for name in ("seeds", "beds", "pots")), lists
    sign_in(client, "bob")
    assert "seeds" in page(client, "/tasks?list=garden/seeds")
    sign_in(client, "carol")                               # not in garden
    refused = []
    for space in ("garden", "nosuch"):
        resp = client.post("/tasks/new-list", data={"name": "weeds", "for": f"group:{space}"}, headers=HOST)
        assert "newlist_name=" in resp.headers["Location"]
        refused.append(page(client, resp.headers["Location"]).split('id="list-new-dialog"', 1)[1].split("</dialog>", 1)[0].replace(space, "?"))
    assert refused[0] == refused[1]
    assert "weeds" not in (wiki / layout.lists_file(layout.space("garden"))).read_text()


def test_a_list_moved_to_a_space_stays_unnamed_once_renamed(client, wiki):
    """carol (in dev) makes the list beds in the main space, moves it to
    the space dev and renames it plots there. bob, in the main space but not
    in dev, read beds made; of the move, which wrote dev's files too, he
    reads in Zonewiki's words that tasks changed, not which list nor
    where: not by the name it had, nor by its new one."""
    sign_in(client, "carol")
    assert client.post("/tasks/new-list", data={"name": "beds"}, headers=HOST).status_code == 302
    resp = form_yes(client, "/tasks/list-for", {"list": "beds", "for": "group:dev"})
    assert "for_to=" not in resp.headers["Location"], resp.headers["Location"]
    resp = client.post("/tasks/rename-list", data={"list": "dev/beds", "new_name": "plots"}, headers=HOST)
    assert "rename_name=" not in resp.headers["Location"], resp.headers["Location"]
    subjects = "\n".join(git(wiki, "log", "-5", "--format=%s", space=folder)      # and Zonewiki's re-pointing her pin
                         for folder in (layout.MAIN, layout.own("carol"), layout.space("dev")))
    assert "#beds" in subjects and "#plots" in subjects and "dev" in subjects, subjects
    sign_in(client, "bob")
    changes = page(client, "/changes")
    said = re.findall(r'class="changes-what">([^<]*)<', changes)
    assert "Create list #beds" in said and say.CHANGE_TASKS in said, said
    assert not [m for m in said if "Move" in m or "Rename" in m or "plots" in m or " dev" in m], said
    sign_in(client, "carol")                               # in dev: she reads them whole
    changes = page(client, "/changes")
    assert "#beds" in changes and "#plots" in changes
