"""Groups made in the browser (docs/spec/users.md, Groups): a group is a
named set of people and nothing else, with no folder of its own. Whoever
may write makes one on /groups and is its owner; its owners say who is in
it and what it is called. Who is in a group stays said on the users
(groups in their sections). A space's member list (.zone/spaces/<name>)
may name it, @group: a rename carries the name in every list, an end takes
it out of every list, and a new group (or user) has every entry already
naming it taken out first, so it is in no space by its name alone.

alice, bob and carol are editors, dana an admin, vera a viewer; carol is in
dev, a group dana made on the host (no owners), whose space dev/
(`@dev:writes`, as an upgraded wiki has it) has a page."""

import html
import json
import re
import subprocess
import time

import pytest

from tests import said as say
from tests import layout
from tests import settings
from tests.conftest import HOST, make_space_repo, write_page

USERS = {name: (f"{name}-pw", f"{name}-token") for name in ("alice", "bob", "carol", "dana", "vera")}


def git(wiki, *args, space=layout.MAIN):
    """git in the space's folder (main's by default): the wiki's top is no repository."""
    return subprocess.run(["git", *args], cwd=wiki / space, capture_output=True, text=True, check=True,
                          env=settings.GIT_ENV).stdout.strip()


@pytest.fixture()
def wiki(git_wiki_dir, monkeypatch):
    monkeypatch.setattr(settings, "USERS", dict(USERS))
    monkeypatch.setattr(settings, "USER_SETTINGS", {"carol": {"groups": "dev"}, "dana": {"role": "admin"}, "vera": {"role": "viewer"}})
    monkeypatch.setattr(settings, "GROUPS", {"product": "dev, design"})
    w = git_wiki_dir
    write_page(w, layout.page(layout.space("dev"), "notes"), "# Dev notes\n\nonlydev\n")
    (w / layout.space("ghosts")).mkdir()                      # a space's repository whose list takes in no one
    (w / layout.space("ghosts", "old.md")).write_text("# Left behind\n")
    make_space_repo(w, layout.space("ghosts"))
    write_page(w, layout.page(layout.MAIN, "plans"), "# Plans\n")
    git(w, "add", "-A")
    git(w, "commit", "-q", "-m", "The wiki")
    git(w, "add", "-A", space=layout.space("dev"))
    git(w, "commit", "-q", "-m", "The wiki", space=layout.space("dev"))
    return w


def sign_in(client, name):
    client.post("/logout", headers=HOST)
    assert client.post("/login", data={"username": name, "password": USERS[name][0]}, headers=HOST).status_code == 302
    return client


def config(wiki):
    return (wiki / ".zone/config").read_text()


def section(wiki, header):
    """The lines of a section of the settings file, without its password and token."""
    body = config(wiki).split(f"[{header}]\n", 1)[1].split("\n[", 1)[0]
    return [line for line in body.splitlines() if line and not line.startswith(("password", "mcp-token"))]


def until(check):
    for _ in range(60):       # a file written by hand is seen within a second
        if check():
            return True
        time.sleep(0.1)
    return check()


def page(client, path="/groups"):
    return say.signs(client.get(path, headers=HOST).get_data(as_text=True))


def make(client, name, people=""):
    return client.post("/groups", data={"name": name, "people": people}, headers=HOST)


def said(resp):
    return html.unescape(resp.get_data(as_text=True))


def space(wiki, name, members=None):
    """The space name's members value; with members, its file is written
    so first (by hand, as the host would)."""
    path = wiki / layout.member_list(name)
    if members is not None:
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(f"members = {members}\n")
        path.chmod(0o600)
        time.sleep(1.1)       # a look at the spaces' files is at most once a second
    return path.read_text().split("members = ", 1)[1].split("\n", 1)[0]


def log_lines(wiki):
    path = wiki / ".zone/spaces.log"
    return [json.loads(line) for line in path.read_text().splitlines()] if path.exists() else []


def files(wiki):
    return {p.relative_to(wiki).as_posix(): p.read_bytes() for p in wiki.rglob("*")
            if p.is_file() and not p.relative_to(wiki).as_posix().startswith(".zone/")
            and ".git" not in p.relative_to(wiki).parts}


def test_whoever_may_write_makes_a_group(client, wiki):
    """A group is its people: making one writes their names and its owner
    into the settings, and makes no folder, no page, no space's file and no
    commit. Its page on Groups links to nothing."""
    sign_in(client, "alice")
    body = page(client)
    assert "You are in no group." in body and 'action="/groups"' in body
    assert 'class="menu-settings">Settings</a>' in body and '<a href="/groups" aria-current="page">Groups</a>' in body   # the user menu's way here: a tab of Settings
    before, head = files(wiki), git(wiki, "rev-parse", "HEAD")
    resp = make(client, "Apollo", "bob")
    assert resp.status_code == 303 and resp.headers["Location"] == "/groups?done=made&group=apollo"
    assert section(wiki, "user alice") == ["groups = apollo"] and section(wiki, "user bob") == ["groups = apollo"]
    assert section(wiki, "group apollo") == ["owners = alice"]
    assert files(wiki) == before and git(wiki, "rev-parse", "HEAD") == head
    assert not (wiki / layout.space("apollo")).exists() and not (wiki / layout.member_list("apollo")).exists()
    body = page(client, resp.headers["Location"])
    assert "Made the group apollo" in body and "alice, bob" in body and "owned by alice" in body
    assert 'action="/groups/apollo/people"' in body and 'name="people" value="alice, bob"' in body
    row = body.split('data-group="apollo"', 1)[1].split("</li>", 1)[0]
    assert "<a " not in row and "newlist_for" not in row and "page" not in re.sub(r"<[^>]+>", "", row.split("<details", 1)[0])
    # No space is theirs by it: apollo/ has no file, and is no one's.
    save = lambda space: client.post(f"/api/save/{layout.space(space, 'roadmap')}", data={"content": "# Roadmap\n"}, headers=HOST).status_code  # noqa: E731
    assert save("apollo") == save("nothere") and save("apollo") in (400, 403, 404)     # as into a space that isn't there (400 on format 4)
    assert not (wiki / layout.space("apollo")).exists()
    sign_in(client, "bob")
    body = page(client)
    assert "[people] apollo" in body and "owned by alice" in body and 'action="/groups/apollo/people"' not in body   # in it, not its owner
    sign_in(client, "carol")
    assert "apollo" not in page(client) and "[people] dev" in page(client)
    assert 'action="/groups/dev/people"' not in page(client)             # dev has no owner: an admin's


def test_groups_is_where_an_admin_manages_every_group(client, wiki):
    """Groups is the one page for groups: someone else sees their own; an
    admin also every other group, with what it includes, the form for a
    group of groups and the folders no one sees. Fields that take users or
    groups say so (data-pick: pills in the browser) and offer only those
    there are."""
    sign_in(client, "alice")
    make(client, "apollo", "bob")
    body = page(client)
    assert 'id="others"' not in body and 'action="/groups/includes"' not in body and "Seen by no one" not in body
    assert 'name="people" value="alice, bob" list="group-people" data-pick="users"' in body
    assert 'name="owners" value="alice" list="group-people" data-pick="users"' in body
    assert '<datalist id="group-people"><option value="alice"><option value="bob"><option value="carol"><option value="dana"><option value="vera"></datalist>' in body
    assert client.post("/groups/includes", data={"group": "apollo", "includes": "dev"}, headers=HOST).status_code == 404
    sign_in(client, "dana")
    body = page(client)
    mine, others = body.split('id="others"', 1)
    assert "You are in no group." in mine
    for g in ("apollo", "design", "dev", "product"):                      # every group, each managed by her
        assert f'data-group="{g}"' in others and f'action="/groups/{g}/people"' in others and f'action="/groups/{g}/rename"' in others
    assert others.count('action="/groups/includes"') == 4                 # each group's (design: one included, with nobody in it)
    assert mine.count('action="/groups/includes"') == 1                   # and a group of groups, under New group
    assert 'name="includes" value="design, dev" list="all-groups" data-pick="groups" data-pick-not="product"' in others
    assert '<datalist id="all-groups"><option value="apollo"><option value="design"><option value="dev"><option value="product"></datalist>' in others
    assert re.findall("<code>([^<]*)</code>", others.split("<strong>Seen by no one:</strong>", 1)[1].split(". ", 1)[0]) == ["design", "ghosts"]    # design: the space of a group with nobody in it
    assert '<a href="/groups/' not in others                               # a group has no folder to link to
    # A group named that there isn't is refused, by whatever door.
    before = config(wiki)
    resp = client.post("/groups/includes", data={"group": "program", "includes": "apollo, nosuch"}, headers=HOST)
    assert resp.status_code in (400, 409) and "There is no group called nosuch" in resp.get_data(as_text=True)
    assert config(wiki) == before


@pytest.mark.parametrize("name,people,says", [
    ("dev", "", "There is a group called dev already"),              # a group there is
    ("product", "", "There is a group called product already"),      # one made of groups
    ("design", "", "There is a group called design already"),        # one a group is said to include, though nobody is in it
    ("Bad Name", "", "a group's name"),
    ("_assets", "", "a group's name"),
    ("fine", "nobody-here", "not a user"),
    ("fine", "bob, x!y", "not a user"),
])
def test_a_group_is_not_made_of_a_name_that_is_taken(client, wiki, name, people, says):
    sign_in(client, "alice")
    before = config(wiki)
    resp = make(client, name, people)
    assert resp.status_code in (400, 409) and says in said(resp), resp.status_code
    assert config(wiki) == before


def test_a_folder_or_a_space_takes_no_groups_name(client, wiki):
    """A group and a space may have the same name, and a folder in spaces/
    is a space's matter: ghosts, a folder nobody sees, and dev's space,
    named like a group, keep no name from a group. The group ghosts is in
    no space by it: the folder stays no one's."""
    sign_in(client, "alice")
    assert make(client, "ghosts", "bob").status_code == 303
    assert section(wiki, "group ghosts") == ["owners = alice"]
    assert client.get(f"/page/{layout.space('ghosts', 'old')}", headers=HOST).status_code in (400, 404)
    sign_in(client, "dana")
    assert "<code>ghosts</code>" in page(client)


def test_everyone_is_no_groups_name(client, wiki):
    """A list for everyone is a shared list, and everyone on a member
    list every user, so a group called everyone would be read as everyone: no door
    makes one or renames a group to it, and the name is said to be one that
    can't be used, not taken. An assistant's list for the space everyone
    is refused: the main space's word is main."""
    sign_in(client, "alice")
    assert make(client, "apollo").status_code == 303
    before = config(wiki)
    for resp in (make(client, "Everyone", "bob"), make(client, "@everyone"),
                 client.post("/groups/apollo/rename", data={"name": "everyone"}, headers=HOST)):
        body = said(resp)
        assert resp.status_code == 400 and "can't be a group's name: a task list for everyone is a shared list, and everyone on a member list means every user" in body and "There is a group" not in body
    sign_in(client, "dana")
    for data in ({"group": "everyone", "includes": "dev", "new": "1"}, {"group": "product", "includes": "dev, everyone"}):
        resp = client.post("/groups/includes", data=data, headers=HOST)
        assert resp.status_code == 400 and "can't be a group's name" in said(resp), data
    assert config(wiki) == before
    resp = client.post("/mcp", headers={**HOST, "Authorization": f"Bearer {USERS['alice'][1]}"}, json={
        "jsonrpc": "2.0", "id": 1, "method": "tools/call",
        "params": {"name": "create_task_list", "arguments": {"name": "all-hands", "space": "everyone", "summary": "x"}}})
    out = "".join(c["text"] for c in resp.get_json()["result"]["content"])
    assert resp.get_json()["result"]["isError"] and '"everyone" is no space reached here' in out, out
    assert not (wiki / layout.space("everyone")).exists()


@pytest.mark.parametrize("name", ["private", "main", "admins", "shared", "Main", "@admins"])
def test_the_names_that_stand_for_places_and_people_are_no_groups(client, wiki, name):
    """private, main, everyone, admins and shared stand for places and people
    wherever a space or its members are named: no door makes a group of
    one, or renames a group to one."""
    sign_in(client, "alice")
    assert make(client, "apollo").status_code == 303
    before = config(wiki)
    for resp in (make(client, name), client.post("/groups/apollo/rename", data={"name": name}, headers=HOST)):
        assert resp.status_code == 400 and "can't be a group's name: private, main, everyone, admins and shared" in said(resp)
    sign_in(client, "dana")
    resp = client.post("/groups/includes", data={"group": name, "includes": "dev", "new": "1"}, headers=HOST)
    assert resp.status_code == 400 and "can't be a group's name" in said(resp)
    assert config(wiki) == before


def test_a_name_a_group_went_by_is_free(client, wiki, monkeypatch):
    """A group's name keeps nothing once the group has another: bob's
    finance, renamed zzz, leaves finance to anyone, and the new finance is
    in none of the spaces zzz is in (the rename carried them). A was left in
    the settings from before keeps no name either."""
    monkeypatch.setattr(settings, "CONFIG_FILE", "\n[group artemis]\nowners = bob\nwas = apollo\n")
    sign_in(client, "bob")
    assert make(client, "finance").status_code == 303
    space(wiki, "books", "@finance:writes, bob:owns")
    write_page(wiki, layout.page(layout.space("books"), "q1"), "# Q1\n\nonlybooks\n")
    assert until(lambda: "onlybooks" in page(client, f"/page/{layout.space('books', 'q1')}"))
    assert client.post("/groups/finance/rename", data={"name": "zzz"}, headers=HOST).status_code == 303
    assert section(wiki, "group zzz") == ["owners = bob"] and space(wiki, "books") == "@zzz:writes, bob:owns"
    sign_in(client, "alice")
    assert make(client, "finance").status_code == 303 and make(client, "apollo").status_code == 303
    assert until(lambda: section(wiki, "user alice") == ["groups = apollo, finance"])
    assert client.get(f"/page/{layout.space('books', 'q1')}", headers=HOST).status_code == 404


def test_a_viewer_makes_no_group(client, wiki):
    sign_in(client, "vera")
    before = config(wiki)
    assert make(client, "mine").status_code == 403
    body = page(client)
    assert "You are in no group." in body and 'action="/groups"' not in body
    assert config(wiki) == before


def test_its_owners_say_who_is_in_it(client, wiki):
    sign_in(client, "alice")
    make(client, "apollo", "bob")
    people = lambda **data: client.post("/groups/apollo/people", data=data, headers=HOST)
    resp = people(people="alice, carol", owners="alice, carol")
    assert resp.status_code == 303
    body = page(client, resp.headers["Location"])
    assert "apollo (owners: alice, carol): alice, carol." in body and "No longer in it: bob. What is for @apollo they no longer see." in body
    assert section(wiki, "user bob") == [] and section(wiki, "user carol") == ["groups = apollo, dev"]
    assert section(wiki, "group apollo") == ["owners = alice, carol"]
    # A group keeps an owner, and its people are users.
    before = config(wiki)
    assert "keeps an owner" in people(people="alice", owners="").get_data(as_text=True)
    assert "not a user" in people(people="alice, zed", owners="alice").get_data(as_text=True)
    assert config(wiki) == before
    # Who doesn't own it changes nothing, member or not; nor a group that has no owner.
    for who in ("bob", "vera"):
        sign_in(client, who)
        assert people(people=who, owners=who).status_code in (403, 404)
    sign_in(client, "alice")
    assert client.post("/groups/dev/people", data={"people": "alice", "owners": "alice"}, headers=HOST).status_code == 404
    assert client.post("/groups/nosuch/people", data={"people": "alice", "owners": "alice"}, headers=HOST).status_code == 404
    assert config(wiki) == before
    # The other owner does; an owner who takes themselves out is out.
    sign_in(client, "carol")
    assert until(lambda: 'action="/groups/apollo/people"' in page(client))
    assert people(people="carol, bob", owners="carol").status_code == 303
    assert section(wiki, "user alice") == [] and section(wiki, "group apollo") == ["owners = carol"]
    sign_in(client, "alice")
    assert until(lambda: "apollo" not in page(client))
    # An admin says it of any group, and may leave one without an owner: it is an admin's then.
    sign_in(client, "dana")
    mine = page(client).split('id="others"', 1)[0]
    assert "apollo" not in mine                                          # not in it: not among her groups,
    assert "owned by carol" in page(client).split('id="others"', 1)[1]   # but among the others, which she manages
    assert people(people="bob", owners="").status_code == 303
    assert "[group apollo]" not in config(wiki) and section(wiki, "user bob") == ["groups = apollo"]
    assert client.post("/groups/dev/people", data={"people": "carol, alice", "owners": "alice"}, headers=HOST).status_code == 303
    assert section(wiki, "group dev") == ["owners = alice"] and section(wiki, "group product") == ["includes = dev, design"]


def test_a_removed_user_owns_nothing_and_leaves_every_list(client, wiki):
    """Removing a user takes them out of every group's owners and every
    space's list, the last entry that owns too: the space stays for its
    other members, and a user added later by the name is in none of it."""
    sign_in(client, "alice")
    make(client, "apollo", "bob")
    space(wiki, "garden", "alice:owns, bob:writes")
    write_page(wiki, layout.page(layout.space("garden"), "plan"), "# Plan\n\nonlygarden\n")
    sign_in(client, "dana")
    assert until(lambda: "owned by alice" in page(client))
    assert client.post("/admin/users/alice/remove", headers=HOST).status_code == 303
    assert "[user alice]" not in config(wiki) and "[group apollo]" not in config(wiki)
    assert section(wiki, "user bob") == ["groups = apollo"]              # the group is there, an admin's now
    assert space(wiki, "garden") == "bob:writes"
    assert any(line["space"] == "garden" and line["removed"] == ["alice"] for line in log_lines(wiki))
    sign_in(client, "bob")
    assert until(lambda: "onlygarden" in page(client, f"/page/{layout.space('garden', 'plan')}"))


def test_making_a_group_takes_out_the_entries_naming_it(client, wiki):
    """A list says @ops:owns and no group ops exists (a change by hand, a
    file from a backup): the entry counts for no one, and whoever makes the
    group ops is not in that space by it. The entry is gone, said in the
    spaces' log."""
    space(wiki, "board", "@ops:owns, carol:writes")
    write_page(wiki, layout.page(layout.space("board"), "minutes"), "# Minutes\n\nonlyboard\n")
    sign_in(client, "bob")
    assert client.get(f"/page/{layout.space('board', 'minutes')}", headers=HOST).status_code == 404
    assert make(client, "ops").status_code == 303
    assert until(lambda: "[people] ops" in page(client))
    assert client.get(f"/page/{layout.space('board', 'minutes')}", headers=HOST).status_code == 404
    assert space(wiki, "board") == "carol:writes"
    assert {"space": "board", "by": "bob", "removed": ["@ops"]}.items() <= log_lines(wiki)[-1].items()
    sign_in(client, "carol")
    assert "onlyboard" in page(client, f"/page/{layout.space('board', 'minutes')}")


@pytest.fixture()
def launch(client, wiki):
    """alice's group apollo with bob in it, and the space launch whose list
    names @apollo (as it writes) and carol (as she owns), with a page, an
    upload and a list; program, a group made of apollo."""
    sign_in(client, "alice")
    assert make(client, "apollo", "bob").status_code == 303
    space(wiki, "launch", "@apollo:writes, carol:owns")
    write_page(wiki, layout.page(layout.space("launch"), "roadmap"), "# Roadmap\n\nonlylaunch ![plan](/spaces/launch/_assets/plan.png)\n")
    (wiki / layout.uploads(layout.space("launch"))).mkdir(parents=True)
    (wiki / layout.uploads(layout.space("launch"), "plan.png")).write_bytes(b"plan")
    git(wiki, "add", "-A", space=layout.space("launch"))
    git(wiki, "commit", "-q", "-m", "The space launch", space=layout.space("launch"))
    sign_in(client, "dana")
    assert client.post("/groups/includes", data={"group": "program", "includes": "apollo"}, headers=HOST).status_code == 303
    sign_in(client, "alice")
    assert until(lambda: "onlylaunch" in page(client, f"/page/{layout.space('launch', 'roadmap')}"))


def test_a_rename_carries_the_groups_entries(client, wiki, launch):
    """A rename names the group anew in the settings and in every space's
    list, in one operation, with the role the entry had, said in the spaces'
    log; nothing moves and nothing is committed. Its people see the space as
    before, the space's own owner too; nobody else; and a group made later
    as apollo is in none of it."""
    assert client.post("/watch", data={"page": layout.space("launch", "roadmap")}, headers=HOST).status_code == 303
    watched = (wiki / ".zone/watch/alice.json").read_text()
    before, head = files(wiki), git(wiki, "rev-parse", "HEAD")
    resp = client.post("/groups/apollo/rename", data={"name": "Artemis"}, headers=HOST)
    assert resp.status_code == 303 and resp.headers["Location"] == "/groups?done=renamed&group=artemis"
    assert section(wiki, "user alice") == ["groups = artemis"] and section(wiki, "user bob") == ["groups = artemis"]
    assert section(wiki, "group artemis") == ["owners = alice"] and "[group apollo]" not in config(wiki)
    assert section(wiki, "group program") == ["includes = artemis"]
    assert space(wiki, "launch") == "@artemis:writes, carol:owns"
    added, removed = log_lines(wiki)[-2:]
    assert {"space": "launch", "by": "alice", "added": ["@artemis:writes"]}.items() <= added.items() and "removed" not in added
    assert {"space": "launch", "by": "alice", "removed": ["@apollo"]}.items() <= removed.items() and "added" not in removed
    assert files(wiki) == before and git(wiki, "rev-parse", "HEAD") == head
    assert (wiki / ".zone/watch/alice.json").read_text() == watched
    for who in ("alice", "bob", "carol"):
        sign_in(client, who)
        assert until(lambda: "onlylaunch" in page(client, f"/page/{layout.space('launch', 'roadmap')}"))
        assert client.get(layout.upload_url("launch", "plan.png"), headers=HOST).data == b"plan"
    assert "The group is called artemis now" in page(sign_in(client, "alice"), "/groups?done=renamed&group=artemis")
    sign_in(client, "dana")
    assert client.get(f"/page/{layout.space('launch', 'roadmap')}", headers=HOST).status_code == 404
    # The old name is free, and keeps nothing.
    sign_in(client, "carol")
    assert make(client, "apollo", "vera").status_code == 303
    assert space(wiki, "launch") == "@artemis:writes, carol:owns"
    sign_in(client, "vera")
    assert until(lambda: "[people] apollo" in page(client))
    assert client.get(f"/page/{layout.space('launch', 'roadmap')}", headers=HOST).status_code == 404


def test_a_rename_onto_a_name_a_list_still_has_takes_that_entry_out(client, wiki, launch):
    """A list that names @artemis by hand, with no such group: renaming
    apollo to artemis gives the group what was apollo's, never that entry's."""
    space(wiki, "secret", "@artemis:owns, carol:owns")
    write_page(wiki, layout.page(layout.space("secret"), "x"), "# X\n\nonlysecret\n")
    assert client.post("/groups/apollo/rename", data={"name": "artemis"}, headers=HOST).status_code == 303
    assert space(wiki, "secret") == "carol:owns" and space(wiki, "launch") == "@artemis:writes, carol:owns"
    sign_in(client, "bob")
    assert until(lambda: "onlylaunch" in page(client, f"/page/{layout.space('launch', 'roadmap')}"))
    assert client.get(f"/page/{layout.space('secret', 'x')}", headers=HOST).status_code == 404


def test_a_rename_is_its_owners_and_an_admins(client, wiki, launch):
    before, head, settings_before = files(wiki), git(wiki, "rev-parse", "HEAD"), config(wiki)
    rename = lambda group, name, **more: client.post(f"/groups/{group}/rename", data={"name": name, **more}, headers=HOST)
    # A name that is taken, or the same, or none: nothing changes.
    for name, says in (("dev", "already"), ("program", "already"), ("apollo", "already"), ("No Name", "a group's name")):
        resp = rename("apollo", name)
        assert resp.status_code in (400, 409) and says in said(resp), name
    # Who doesn't own it: a member, someone else, a viewer; and a group without an owner.
    for who in ("bob", "carol", "vera"):
        sign_in(client, who)
        assert rename("apollo", "theirs").status_code in (403, 404)
    sign_in(client, "carol")
    assert rename("dev", "theirs").status_code == 404                    # carol is in dev, which is an admin's
    assert rename("nosuch", "theirs").status_code == 404
    assert files(wiki) == before and git(wiki, "rev-parse", "HEAD") == head and config(wiki) == settings_before
    assert space(wiki, "launch") == "@apollo:writes, carol:owns"
    # An admin renames any group, on Groups, and sees nothing of the spaces it is in by it.
    sign_in(client, "dana")
    body = page(client)
    assert 'action="/groups/apollo/rename"' in body and 'action="/groups/dev/rename"' in body
    assert 'action="/groups/dev/rename"' not in page(client, "/admin/users")   # not on the admin page any more
    resp = rename("dev", "core")
    assert resp.status_code == 303 and resp.headers["Location"] == "/groups?done=renamed&group=core"
    assert "The group is called core now" in page(client, resp.headers["Location"])
    assert section(wiki, "user carol") == ["groups = core"] and section(wiki, "group product") == ["includes = core, design"]
    assert space(wiki, "dev") == "@core:writes" and (wiki / layout.space("dev", "notes.md")).exists() and not (wiki / layout.space("core")).exists()
    assert client.get(f"/page/{layout.space('dev', 'notes')}", headers=HOST).status_code == 404
    assert "Dev notes" not in page(client, "/search?q=onlydev")
    resp = rename("core", "apollo")                                      # refused on Groups, which says why
    assert resp.status_code in (400, 409) and "already" in said(resp) and "<h1>Groups</h1>" in said(resp)
    sign_in(client, "carol")
    assert until(lambda: "onlydev" in page(client, f"/page/{layout.space('dev', 'notes')}"))


def test_groups_names_a_groups_spaces_only_to_who_is_in_them(client, wiki, launch):
    """Each group on Groups says which spaces name it, of those the viewer
    is in: no space is named to someone outside it, an admin managing the
    group neither."""
    row = lambda body, g: body.split(f'data-group="{g}"', 1)[1].split("</li>", 1)[0]
    assert "in launch" in row(page(client), "apollo")
    sign_in(client, "dana")
    assert "launch" not in page(client)
    sign_in(client, "carol")
    assert "launch" not in row(page(client), "dev")
    assert "in dev" in row(page(client), "dev")                           # dev's space, which names @dev and which she is in


def test_who_is_in_a_group_says_by_which_way_and_a_large_one_is_counted(client, wiki, monkeypatch):
    """/groups names the people a group is named on, then each group it
    includes with its people; past eight it says how many, and how."""
    who = lambda body, g: " ".join(re.sub(r"<[^>]+>", "", body.split(f'data-group="{g}"', 1)[1].split(
        '<p class="users-help space-facts">', 1)[1].split("</p>", 1)[0]).split())
    monkeypatch.setattr(settings, "USER_SETTINGS", {"carol": {"groups": "dev, product"}, "bob": {"groups": "design"},
                                                    "alice": {"groups": "dev"}, "dana": {"role": "admin"}})
    body = page(sign_in(client, "carol"))
    assert who(body, "dev") == "alice, carol · owned by no one · in dev" and ">2 people</span>" in body
    assert who(body, "product") == "carol, and everyone in design (bob) and dev (alice, carol) · owned by no one · in product"
    many = {f"u{n}": (f"u{n}-pw", f"u{n}-token") for n in range(8)}
    monkeypatch.setattr(settings, "USERS", {**USERS, **many})
    monkeypatch.setattr(settings, "USER_SETTINGS", {"carol": {"groups": "dev, product"}, "dana": {"role": "admin"},
                                                    **{name: {"groups": "dev"} for name in many}})
    body = page(sign_in(client, "carol"))
    assert who(body, "dev") == "owned by no one · in dev" and "u3" not in body.split('<datalist', 1)[0] and body.count(">9 people</span>") == 2
    assert who(body, "product") == "everyone in design and dev, and 1 named on it · owned by no one · in product"


def test_a_member_leaves_a_group(client, wiki, launch):
    """Who is in a group someone owns takes themselves out on /groups: only
    themselves, only a group named on them, and not one an admin keeps;
    they are no longer in the spaces they were in by it."""
    leave = lambda group: client.post(f"/groups/{group}/leave", headers=HOST)
    assert 'action="/groups/apollo/leave"' not in page(client)           # its owner has Manage…, where a group keeps an owner
    assert leave("apollo").status_code == 404
    assert client.post("/groups/apollo/people", data={"people": "alice, bob, carol", "owners": "alice"}, headers=HOST).status_code == 303
    sign_in(client, "bob")
    assert until(lambda: 'action="/groups/apollo/leave"' in page(client))
    assert "onlylaunch" in page(client, f"/page/{layout.space('launch', 'roadmap')}")
    before = config(wiki)
    assert leave("nosuch").status_code == 404 and leave("dev").status_code == 404   # not his; and dev is an admin's
    assert config(wiki) == before
    resp = leave("apollo")
    assert resp.status_code == 303 and resp.headers["Location"] == "/groups?done=left&group=apollo"
    assert section(wiki, "user bob") == [] and section(wiki, "user carol") == ["groups = apollo, dev"]   # himself alone
    assert section(wiki, "group apollo") == ["owners = alice"]
    body = html.unescape(page(client, resp.headers["Location"]))
    assert "You are no longer in apollo" in body and 'data-group="apollo"' not in body
    assert until(lambda: client.get(f"/page/{layout.space('launch', 'roadmap')}", headers=HOST).status_code == 404)
    assert leave("apollo").status_code == 404                            # not twice
    # The message is said to nobody it isn't true of.
    sign_in(client, "carol")
    assert "You are no longer in apollo" not in html.unescape(page(client, "/groups?done=left&group=apollo"))
    # dev has no owner: carol is in it by an admin's word, and stays.
    assert 'action="/groups/dev/leave"' not in page(client) and leave("dev").status_code == 404
    # In a group by way of one it includes: there is nothing of it on her to take off.
    assert 'data-group="product"' in page(client) and leave("product").status_code == 404
    # Its owner puts bob back.
    sign_in(client, "alice")
    assert client.post("/groups/apollo/people", data={"people": "alice, bob, carol", "owners": "alice"}, headers=HOST).status_code == 303
    assert section(wiki, "user bob") == ["groups = apollo"]
    # A viewer changes nothing, this neither.
    assert client.post("/groups/apollo/people", data={"people": "alice, bob, carol, vera", "owners": "alice"}, headers=HOST).status_code == 303
    sign_in(client, "vera")
    assert until(lambda: 'data-group="apollo"' in page(client))
    assert 'action="/groups/apollo/leave"' not in page(client) and leave("apollo").status_code in (403, 404)
    assert "groups = apollo" in section(wiki, "user vera")


# ── A group ended ────────────────────────────────────────────────────────────

def remove(client, group, **data):
    return client.post(f"/groups/{group}/remove", data=data, headers=HOST)


def test_a_groups_end_takes_its_entries_out_of_every_list(client, wiki, launch):
    """Remove asks nothing of pages (a group has none): the group goes from
    the settings, and its entries from every space's list, in the same
    operation. A space it alone owned is left without an owner and stays as
    it is for its other members; nothing moves, and the group's people who
    are in it by no other entry no longer see it."""
    space(wiki, "crew", "@apollo:owns, carol:writes")
    write_page(wiki, layout.page(layout.space("crew"), "rota"), "# Rota\n\nonlycrew\n")
    sign_in(client, "dana")
    assert client.post("/groups/includes", data={"group": "program", "includes": ""}, headers=HOST).status_code == 303
    sign_in(client, "alice")
    assert until(lambda: 'action="/groups/apollo/remove"' in page(client))
    body = page(client)
    assert 'name="pages"' not in body and "a space it alone owned is left without an owner" in body
    before, head = files(wiki), git(wiki, "rev-parse", "HEAD")
    resp = remove(client, "apollo")
    assert resp.status_code == 303 and resp.headers["Location"] == "/groups?done=removed&group=apollo"
    assert "Removed the group apollo. No space's member list names it any more." in html.unescape(page(client, resp.headers["Location"]))
    assert "[group apollo]" not in config(wiki) and section(wiki, "user alice") == [] and section(wiki, "user bob") == []
    assert space(wiki, "launch") == "carol:owns" and space(wiki, "crew") == "carol:writes"
    assert files(wiki) == before and git(wiki, "rev-parse", "HEAD") == head
    for who, sees in (("alice", False), ("bob", False), ("carol", True), ("dana", False)):
        sign_in(client, who)
        assert until(lambda: ("onlycrew" in page(client, f"/page/{layout.space('crew', 'rota')}")) == sees), who
        assert ("onlylaunch" in page(client, f"/page/{layout.space('launch', 'roadmap')}")) == sees, who
    # A group made later as apollo is in none of it.
    sign_in(client, "bob")
    assert make(client, "apollo").status_code == 303
    assert until(lambda: "[people] apollo" in page(client))
    assert client.get(f"/page/{layout.space('crew', 'rota')}", headers=HOST).status_code == 404


def test_a_group_without_spaces_is_removed_too(client, wiki):
    sign_in(client, "alice")
    make(client, "mistake", "bob")
    assert until(lambda: 'action="/groups/mistake/remove"' in page(client))
    assert remove(client, "mistake").status_code == 303
    assert "mistake" not in config(wiki)
    assert make(client, "mistake").status_code == 303


def test_who_removes_a_group(client, wiki, launch):
    sign_in(client, "dana")
    assert client.post("/groups/includes", data={"group": "program", "includes": ""}, headers=HOST).status_code == 303
    before = config(wiki)
    for who in ("bob", "carol", "vera"):                                  # a member, someone else, a viewer
        sign_in(client, who)
        assert remove(client, "apollo").status_code in (403, 404)
    sign_in(client, "carol")
    assert remove(client, "dev").status_code == 404                      # in dev, which is an admin's
    assert remove(client, "nosuch").status_code == 404
    assert config(wiki) == before and space(wiki, "launch") == "@apollo:writes, carol:owns"
    # A group another is made of: an owner asks an admin; an admin removes it, and it is out of the larger one.
    sign_in(client, "dana")
    assert client.post("/groups/includes", data={"group": "program", "includes": "apollo, design"}, headers=HOST).status_code == 303
    sign_in(client, "alice")
    assert until(lambda: "is made of apollo" in page(client))
    resp = remove(client, "apollo")
    assert resp.status_code == 409 and "The group program is made of apollo" in said(resp)
    sign_in(client, "dana")
    assert remove(client, "apollo").status_code == 303
    assert section(wiki, "group program") == ["includes = design"] and space(wiki, "launch") == "carol:owns"


def test_what_was_done_is_said_only_to_who_sees_the_group(client, wiki):
    """/groups?done=…&group=… says who is in a group (and that there is one)
    to its people, its owners and an admin: to nobody else, whatever the
    link says."""
    sign_in(client, "alice")
    assert make(client, "Apollo", "bob").status_code == 303
    links = ["/groups?done=people&group=apollo", "/groups?done=made&group=apollo",
             "/groups?done=renamed&group=apollo", "/groups?done=renamed-lost&group=apollo", "/groups?done=includes&group=apollo&left=carol",
             "/groups?done=people&group=dev", "/groups?done=includes&group=product&left=alice"]
    for who, sees in (("alice", {"apollo"}), ("bob", {"apollo"}), ("carol", {"dev", "product"}),
                      ("vera", set()), ("dana", {"apollo", "dev", "product"})):
        sign_in(client, who)
        for link in links:
            group = link.split("group=")[1].split("&")[0]
            body = html.unescape(page(client, link))
            shown = any(text in body for text in (f"Made the group {group}", f"The group is called {group} now",
                                                  f'<p class="users-done" role="status">{group}'))
            assert shown == (group in sees), (who, link)
            if group not in sees:
                assert "No longer in it" not in body, (who, link)


def test_an_owner_is_told_a_settings_file_that_cant_be_read_without_the_path(client, wiki):
    # A group's owner, no admin: the file is named by its name in the
    # wiki's folder, never by the server's path to it.
    from tests.test_admin import settings_file_unreadable
    sign_in(client, "alice")
    assert make(client, "apollo", "bob").status_code == 303
    with settings_file_unreadable(wiki):
        resp = client.post("/groups/apollo/people", data={"people": "alice, carol", "owners": "alice"}, headers=HOST)
    body = said(resp)
    assert resp.status_code == 409 and ".zone/config" in body, body
    assert str(wiki) not in body
