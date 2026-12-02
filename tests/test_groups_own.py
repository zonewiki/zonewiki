"""Groups made in the browser (docs/spec/users.md, Groups): whoever may
write makes a group of named people on /groups and is its owner; its owners
say who is in it and what it is called. Who is in a group stays said on the
users (groups in their sections), so its folder and the lists for it work
as for a group an admin made. A rename takes the folder, the links to its
pages, the lists for it and the settings along.

alice, bob and carol are editors, dana an admin, vera a viewer; carol is in
dev, a group dana made on the host (no owners), which has a page."""

import html
import re
import subprocess
import time

import pytest

from tests import settings
from tests.conftest import HOST

USERS = {name: (f"{name}-pw", f"{name}-token") for name in ("alice", "bob", "carol", "dana", "vera")}


def git(wiki, *args):
    return subprocess.run(["git", *args], cwd=wiki, capture_output=True, text=True, check=True,
                          env=settings.GIT_ENV).stdout.strip()


@pytest.fixture()
def wiki(git_wiki_dir, monkeypatch):
    monkeypatch.setattr(settings, "USERS", dict(USERS))
    monkeypatch.setattr(settings, "USER_SETTINGS", {"carol": {"groups": "dev"}, "dana": {"role": "admin"}, "vera": {"role": "viewer"}})
    monkeypatch.setattr(settings, "GROUPS", {"product": "dev, design"})
    w = git_wiki_dir
    (w / "spaces/dev").mkdir(parents=True)
    (w / "spaces/dev/notes.md").write_text("# Dev notes\n\nonlydev\n")
    (w / "spaces/ghosts").mkdir()
    (w / "spaces/ghosts/old.md").write_text("# Left behind\n")
    (w / "plans.md").write_text("# Plans\n")
    git(w, "add", "-A")
    git(w, "commit", "-q", "-m", "The wiki")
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
    for _ in range(60):       # a change of the settings waits for the requests running
        if check():
            return True
        time.sleep(0.1)
    return check()


def page(client, path="/groups"):
    return client.get(path, headers=HOST).get_data(as_text=True)


def make(client, name, people=""):
    return client.post("/groups", data={"name": name, "people": people}, headers=HOST)


def test_whoever_may_write_makes_a_group(client, wiki):
    sign_in(client, "alice")
    body = page(client)
    assert "You are in no group." in body and 'action="/groups"' in body
    assert 'class="menu-settings">Settings</a>' in body and '<a href="/groups" aria-current="page">Groups</a>' in body   # the user menu's way here: a tab of Settings
    resp = make(client, "Apollo", "bob")
    assert resp.status_code == 303 and resp.headers["Location"] == "/groups/apollo?made"   # on to its home
    assert section(wiki, "user alice") == ["groups = apollo"] and section(wiki, "user bob") == ["groups = apollo"]
    assert section(wiki, "group apollo") == ["owners = alice"]
    home = client.get(resp.headers["Location"], headers=HOST)
    assert home.status_code == 302 and home.headers["Location"] == "/page/spaces/apollo/index"
    text = (wiki / "spaces/apollo/index.md").read_text()
    assert text.startswith("# apollo\n\n_What is this group for?") and "whoever is in the group @apollo" in text
    body = page(client, "/groups?done=made&group=apollo")
    assert "Made the group apollo" in body and "alice, bob" in body and "owned by alice" in body
    assert 'action="/groups/apollo/people"' in body and 'name="people" value="alice, bob"' in body
    # Its folder is theirs from the next request, as any group's.
    assert until(lambda: client.get("/groups/apollo", headers=HOST).status_code == 302)
    assert client.post("/api/save/spaces/apollo/roadmap", data={"content": "# Roadmap\n\nonlyapollo\n"}, headers=HOST).status_code == 200
    sign_in(client, "bob")
    assert "onlyapollo" in page(client, "/page/spaces/apollo/roadmap")
    body = page(client)
    assert "👥 apollo" in body and "owned by alice" in body and 'action="/groups/apollo/people"' not in body   # in it, not its owner
    sign_in(client, "carol")
    assert client.get("/page/spaces/apollo/roadmap", headers=HOST).status_code == 404
    assert "apollo" not in page(client) and "👥 dev" in page(client)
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
    assert others.count('action="/groups/includes"') == 5                 # each group's (design: one included, with nobody in it), and a group of groups
    assert 'name="includes" value="design, dev" list="all-groups" data-pick="groups" data-pick-not="product"' in others
    assert '<datalist id="all-groups"><option value="apollo"><option value="design"><option value="dev"><option value="product"></datalist>' in others
    assert "<strong>Seen by no one:</strong> <code>spaces/ghosts</code>." in others
    assert '<a href="/groups/' not in others                               # not her groups: no way to their pages
    # A group named that there isn't is refused, by whatever door.
    before = config(wiki)
    resp = client.post("/groups/includes", data={"group": "program", "includes": "apollo, nosuch"}, headers=HOST)
    assert resp.status_code in (400, 409) and "There is no group called nosuch" in resp.get_data(as_text=True)
    assert config(wiki) == before


@pytest.mark.parametrize("name,people,says", [
    ("dev", "", "is taken"),              # a group there is
    ("product", "", "is taken"),          # one made of groups
    ("design", "", "is taken"),           # one a group is said to include, though nobody is in it
    ("ghosts", "", "is taken"),           # a folder in spaces/ nobody sees: it would be the new group's
    ("Bad Name", "", "a group's name"),
    ("_assets", "", "a group's name"),
    ("fine", "nobody-here", "not a user"),
    ("fine", "bob, x!y", "not a user"),
])
def test_a_group_is_not_made_of_a_name_that_is_taken(client, wiki, name, people, says):
    sign_in(client, "alice")
    before = config(wiki)
    resp = make(client, name, people)
    assert resp.status_code in (400, 409) and says in html.unescape(resp.get_data(as_text=True)), resp.status_code
    assert config(wiki) == before


def test_everyone_is_no_groups_name(client, wiki):
    """A list for everyone is a shared list, and in:everyone the shared
    wiki, so a group called everyone would be read as everyone: no door
    makes one or renames a group to it, and the name is said to be one that
    can't be used, not taken. An assistant's list for @everyone is the
    shared list it always meant."""
    sign_in(client, "alice")
    assert make(client, "apollo").status_code == 303
    before = config(wiki)
    for resp in (make(client, "Everyone", "bob"), make(client, "@everyone"),
                 client.post("/groups/apollo/rename", data={"name": "everyone"}, headers=HOST)):
        body = html.unescape(resp.get_data(as_text=True))
        assert resp.status_code == 400 and "can't be a group's name: a task list for everyone is a shared list" in body and "is taken" not in body
    sign_in(client, "dana")
    for data in ({"group": "everyone", "includes": "dev", "new": "1"}, {"group": "product", "includes": "dev, everyone"}):
        resp = client.post("/groups/includes", data=data, headers=HOST)
        assert resp.status_code == 400 and "can't be a group's name" in html.unescape(resp.get_data(as_text=True)), data
    assert config(wiki) == before
    resp = client.post("/mcp", headers={**HOST, "Authorization": f"Bearer {USERS['alice'][1]}"}, json={
        "jsonrpc": "2.0", "id": 1, "method": "tools/call",
        "params": {"name": "create_task_list", "arguments": {"name": "all-hands", "group": "@everyone", "summary": "x"}}})
    out = "".join(c["text"] for c in resp.get_json()["result"]["content"])
    assert "shared: everyone who uses the wiki sees it" in out
    assert not (wiki / "spaces/everyone").exists()


def test_a_name_a_group_went_by_is_taken_for_any_other(client, wiki):
    """bob makes finance, with no page yet, and renames it zzz: finance is
    zzz's to take back, and nobody else's, or alice could make her own
    finance, write in it and rename it, and bob would take finance back
    with the history of her pages."""
    sign_in(client, "bob")
    assert make(client, "finance").status_code == 303
    assert client.post("/groups/finance/rename", data={"name": "zzz"}, headers=HOST).status_code == 303
    assert section(wiki, "group zzz") == ["owners = bob", "was = finance"]
    sign_in(client, "alice")
    before = config(wiki)
    resp = make(client, "finance")
    assert resp.status_code in (400, 409) and "is taken" in html.unescape(resp.get_data(as_text=True))
    assert config(wiki) == before
    assert make(client, "budget").status_code == 303
    resp = client.post("/groups/budget/rename", data={"name": "finance"}, headers=HOST)
    assert resp.status_code in (400, 409) and "is taken" in html.unescape(resp.get_data(as_text=True))
    sign_in(client, "bob")
    assert until(lambda: client.post("/groups/zzz/rename", data={"name": "finance"}, headers=HOST).status_code == 303)
    assert section(wiki, "group finance") == ["owners = bob", "was = zzz"]


def test_a_name_two_groups_went_by_is_taken_for_both(client, wiki, monkeypatch):
    """Two groups that went by one name take it back neither, and nobody
    else makes it: the history of spaces/apollo/ holds both their pasts, so
    either would be shown the other's. Only the host writes two such was
    (a hand edit; a group made there of a name another went by, renamed
    since): in the browser a name in a group's was is taken for any other."""
    monkeypatch.setattr(settings, "CONFIG_FILE", "\n[group artemis]\nowners = alice\nwas = apollo\n"
                                                 "\n[group hermes]\nowners = bob\nwas = apollo, zeus\n")
    for who, group in (("alice", "artemis"), ("bob", "hermes")):
        sign_in(client, who)
        resp = client.post(f"/groups/{group}/rename", data={"name": "apollo"}, headers=HOST)
        assert resp.status_code in (400, 409) and "is taken" in html.unescape(resp.get_data(as_text=True)), who
        resp = make(client, "apollo")
        assert resp.status_code in (400, 409) and "is taken" in html.unescape(resp.get_data(as_text=True)), who
    assert section(wiki, "group artemis") == ["owners = alice", "was = apollo"]
    # A name only one of them went by is still its own to take back.
    assert client.post("/groups/hermes/rename", data={"name": "zeus"}, headers=HOST).status_code == 303
    assert section(wiki, "group zeus") == ["owners = bob", "was = apollo, hermes"]


def test_a_viewer_makes_no_group_and_a_wiki_without_users_has_none(client, wiki, monkeypatch):
    sign_in(client, "vera")
    before = config(wiki)
    assert make(client, "mine").status_code == 403
    body = page(client)
    assert "You are in no group." in body and 'action="/groups"' not in body
    assert config(wiki) == before
    monkeypatch.setattr(settings, "USERS", {})
    for method, path in (("GET", "/groups"), ("POST", "/groups"), ("POST", "/groups/dev/people"), ("POST", "/groups/dev/rename")):
        assert client.open(path, method=method, data={"name": "x"}, headers=HOST).status_code == 404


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


def test_a_removed_user_owns_nothing(client, wiki):
    sign_in(client, "alice")
    make(client, "apollo", "bob")
    sign_in(client, "dana")
    assert until(lambda: "owned by alice" in page(client))
    assert client.post("/admin/users/alice/remove", headers=HOST).status_code == 303
    assert "[user alice]" not in config(wiki) and "[group apollo]" not in config(wiki)
    assert section(wiki, "user bob") == ["groups = apollo"]              # the group is there, an admin's now


@pytest.fixture()
def apollo(client, wiki):
    """alice's group apollo with bob in it: a roadmap that shows a file and
    links to a page beside it, a file no page shows, a shared page and a
    task that link to the roadmap, the group's list, and a group made of
    it."""
    sign_in(client, "alice")
    make(client, "apollo", "bob")
    assert until(lambda: client.get("/groups/apollo", headers=HOST).status_code == 302)      # its home, as Zonewiki writes it
    save = lambda slug, text: client.post(f"/api/save/{slug}", data={"content": text}, headers=HOST)
    assert save("spaces/apollo/notes", "# Notes\n").status_code == 200
    assert save("spaces/apollo/roadmap", "# Roadmap\n\n![plan](/spaces/apollo/_assets/plan.png) [[spaces/apollo/notes]]\n").status_code == 200
    (wiki / "spaces/apollo/_assets").mkdir()
    (wiki / "spaces/apollo/_assets/plan.png").write_bytes(b"plan")
    (wiki / "spaces/apollo/_assets/spare.png").write_bytes(b"spare")
    assert save("plans", "# Plans\n\nSee [[spaces/apollo/roadmap]].\n").status_code == 200
    assert client.post("/tasks/new-list", data={"name": "launch", "for": "group:apollo"}, headers=HOST).status_code == 302
    task = client.post("/api/tasks", json={"title": "Read [[spaces/apollo/roadmap]]", "list": "launch"}, headers=HOST).get_json()
    sign_in(client, "dana")
    assert client.post("/groups/includes", data={"group": "program", "includes": "apollo"}, headers=HOST).status_code == 303
    git(wiki, "add", "-A")
    git(wiki, "commit", "-q", "-m", "The group's files")
    sign_in(client, "alice")
    return task["id"]


def test_a_rename_rewrites_a_home_an_older_zone_wrote(client, wiki, apollo):
    """A home as Zonewiki wrote it before it asked what the group is for is
    Zonewiki's still: a rename writes the new name's; one its people changed
    stays as they wrote it."""
    (wiki / "spaces/apollo/index.md").write_text(
        "# apollo\n\nPages in this folder are seen and changed by whoever is in the group @apollo, and by no one else in this wiki.\n\n## Links\n\n")
    git(wiki, "commit", "-qam", "The home as it was")
    assert client.post("/groups/apollo/rename", data={"name": "artemis"}, headers=HOST).status_code == 303
    text = (wiki / "spaces/artemis/index.md").read_text()            # what Zonewiki writes now, of the new name
    assert text.startswith("# artemis\n\n_What is this group for?") and "whoever is in the group @artemis," in text
    (wiki / "spaces/artemis/index.md").write_text("# artemis\n\nOur launch.\n")
    git(wiki, "commit", "-qam", "Said what it is for")
    assert client.post("/groups/artemis/rename", data={"name": "hermes"}, headers=HOST).status_code == 303
    assert (wiki / "spaces/hermes/index.md").read_text() == "# artemis\n\nOur launch.\n"


def test_a_rename_takes_what_is_the_groups_along(client, wiki, apollo):
    resp = client.post("/groups/apollo/rename", data={"name": "Artemis"}, headers=HOST)
    assert resp.status_code == 303 and resp.headers["Location"] == "/groups?done=renamed&group=artemis"
    # The settings: the users, its section, the group that includes it.
    assert section(wiki, "user alice") == ["groups = artemis"] and section(wiki, "user bob") == ["groups = artemis"]
    assert section(wiki, "group artemis") == ["owners = alice", "was = apollo"] and "[group apollo]" not in config(wiki)
    assert section(wiki, "group program") == ["includes = artemis"]
    # The folder, with the file its page shows and the one none shows, its list
    # and the list's tasks; the links.
    assert not (wiki / "spaces/apollo").exists(), sorted(p.as_posix() for p in (wiki / "spaces").rglob("*"))
    assert sorted(p.relative_to(wiki / "spaces/artemis").as_posix() for p in (wiki / "spaces/artemis").rglob("*") if p.is_file()) == [
        "_assets/plan.png", "_assets/spare.png", "_tasks/lists.json", "_tasks/lists/launch/tasks.json", "index.md", "notes.md", "roadmap.md"]
    assert (wiki / "spaces/artemis/roadmap.md").read_text() == "# Roadmap\n\n![plan](/spaces/artemis/_assets/plan.png) [[spaces/artemis/notes]]\n"
    # A shared page's link keeps its words: those not in the group read them, not the new path.
    assert (wiki / "plans.md").read_text() == "# Plans\n\nSee [[spaces/artemis/roadmap|spaces/apollo/roadmap]].\n"
    assert (wiki / "spaces/artemis/index.md").read_text().startswith("# artemis\n") and "@artemis" in (wiki / "spaces/artemis/index.md").read_text()
    assert git(wiki, "status", "--porcelain") == ""                      # all of it committed
    assert {line.split("|")[0] for line in git(wiki, "log", "-n2", "--format=%an|%s").splitlines()} == {"alice"}   # the pages, the rest
    # Its people see it as before, under the new name: the pages, the file, the list and its task.
    for who in ("alice", "bob"):
        sign_in(client, who)
        assert until(lambda: client.get("/page/spaces/artemis/roadmap", headers=HOST).status_code == 200)
        assert client.get("/spaces/artemis/_assets/plan.png", headers=HOST).data == b"plan"
        assert "The group artemis's list" in page(client, "/tasks?list=launch")
        task = next(t for t in client.get("/api/tasks?list=launch", headers=HOST).get_json() if t["id"] == apollo)
        assert task["title"] == "Read [[spaces/artemis/roadmap|spaces/apollo/roadmap]]"
        assert client.get("/page/spaces/apollo/roadmap", headers=HOST).status_code == 404
        assert "The group is called artemis now" in page(client, "/groups?done=renamed&group=artemis")
    # And nobody else, as before.
    sign_in(client, "carol")
    assert client.get("/page/spaces/artemis/roadmap", headers=HOST).status_code == 404
    assert client.get("/spaces/artemis/_assets/plan.png", headers=HOST).status_code == 404
    assert client.get("/tasks?list=launch", headers=HOST).status_code in (302, 404) or "The group artemis's list" not in page(client, "/tasks?list=launch")
    # The old name stays the group's: its folder's history is read under it, by who is in a group of that
    # name, so nobody else makes one (they would be shown the pages as they were) ...
    resp = make(client, "apollo")
    assert resp.status_code in (400, 409) and "is taken" in html.unescape(resp.get_data(as_text=True))
    assert section(wiki, "group artemis") == ["owners = alice", "was = apollo"]
    # ... and the group takes it back, and may go by the other again.
    sign_in(client, "alice")
    assert client.post("/groups/artemis/rename", data={"name": "apollo"}, headers=HOST).status_code == 303
    assert section(wiki, "group apollo") == ["owners = alice", "was = artemis"]
    assert until(lambda: client.get("/page/spaces/apollo/roadmap", headers=HOST).status_code == 200)
    assert client.post("/groups/apollo/rename", data={"name": "artemis"}, headers=HOST).status_code == 303
    assert section(wiki, "group artemis") == ["owners = alice", "was = apollo"]


def test_a_rename_is_its_owners_and_an_admins(client, wiki, apollo):
    files = lambda: {p.relative_to(wiki).as_posix(): p.read_bytes() for p in wiki.rglob("*")
                     if p.is_file() and not p.relative_to(wiki).as_posix().startswith((".git/", ".zone/"))}
    before, head, settings_before = files(), git(wiki, "rev-parse", "HEAD"), config(wiki)
    rename = lambda group, name, **more: client.post(f"/groups/{group}/rename", data={"name": name, **more}, headers=HOST)
    # A name that is taken, or the same, or none: nothing moves.
    for name, says in (("dev", "is taken"), ("ghosts", "is taken"), ("program", "is taken"), ("apollo", "already"), ("No Name", "a group's name")):
        resp = rename("apollo", name)
        assert resp.status_code in (400, 409) and says in html.unescape(resp.get_data(as_text=True)), name
    # Who doesn't own it: a member, someone else, a viewer; and a group without an owner.
    for who in ("bob", "carol", "vera"):
        sign_in(client, who)
        assert rename("apollo", "theirs").status_code in (403, 404)
    sign_in(client, "carol")
    assert rename("dev", "theirs").status_code == 404                    # carol is in dev, which is an admin's
    assert rename("nosuch", "theirs").status_code == 404
    assert files() == before and git(wiki, "rev-parse", "HEAD") == head and config(wiki) == settings_before
    # An admin renames any group, on Groups, and sees nothing of its pages by it.
    sign_in(client, "dana")
    body = page(client)
    assert 'action="/groups/apollo/rename"' in body and 'action="/groups/dev/rename"' in body
    assert 'action="/groups/dev/rename"' not in page(client, "/admin/users")   # not on the admin page any more
    resp = rename("dev", "core")
    assert resp.status_code == 303 and resp.headers["Location"] == "/groups?done=renamed&group=core"
    assert "The group is called core now" in page(client, resp.headers["Location"])
    assert section(wiki, "user carol") == ["groups = core"] and section(wiki, "group product") == ["includes = core, design"]
    assert (wiki / "spaces/core/notes.md").read_text() == "# Dev notes\n\nonlydev\n" and not (wiki / "spaces/dev").exists()
    assert client.get("/page/spaces/core/notes", headers=HOST).status_code == 404
    assert "Dev notes" not in page(client, "/search?q=onlydev")
    resp = rename("core", "apollo")                                      # refused on Groups, which says why
    assert resp.status_code in (400, 409) and "is taken" in resp.get_data(as_text=True) and "<h1>Groups</h1>" in resp.get_data(as_text=True)
    sign_in(client, "carol")
    assert until(lambda: "onlydev" in page(client, "/page/spaces/core/notes"))


def test_who_is_in_a_group_says_by_which_way_and_a_large_one_is_counted(client, wiki, monkeypatch):
    """/groups names the people a group is named on, then each group it
    includes with its people; past eight it says how many, and how."""
    who = lambda body, g: " ".join(re.sub(r"<[^>]+>", "", body.split(f'data-group="{g}"', 1)[1].split(
        '<span class="group-who">', 1)[1].split('<span class="group-pages">', 1)[0]).split())
    monkeypatch.setattr(settings, "USER_SETTINGS", {"carol": {"groups": "dev, product"}, "bob": {"groups": "design"},
                                                    "alice": {"groups": "dev"}, "dana": {"role": "admin"}})
    body = page(sign_in(client, "carol"))
    assert who(body, "dev") == "alice, carol"
    assert who(body, "product") == "carol, and everyone in design (bob) and dev (alice, carol)"
    many = {f"u{n}": (f"u{n}-pw", f"u{n}-token") for n in range(8)}
    monkeypatch.setattr(settings, "USERS", {**USERS, **many})
    monkeypatch.setattr(settings, "USER_SETTINGS", {"carol": {"groups": "dev, product"}, "dana": {"role": "admin"},
                                                    **{name: {"groups": "dev"} for name in many}})
    body = page(sign_in(client, "carol"))
    assert who(body, "dev") == "9 people" and "u3" not in body.split('data-group="dev"', 1)[1].split("</li>", 1)[0].split("<details", 1)[0]
    assert who(body, "product") == "9 people (everyone in design and dev, and 1 named on it)"


def test_a_member_leaves_a_group(client, wiki):
    """Who is in a group someone owns takes themselves out on /groups: only
    themselves, only a group named on them, and not one an admin keeps."""
    leave = lambda group: client.post(f"/groups/{group}/leave", headers=HOST)
    sign_in(client, "alice")
    make(client, "apollo", "bob, carol")
    assert 'action="/groups/apollo/leave"' not in page(client)           # its owner has Manage…, where a group keeps an owner
    assert leave("apollo").status_code == 404
    sign_in(client, "bob")
    assert until(lambda: 'action="/groups/apollo/leave"' in page(client))
    assert client.get("/groups/apollo", headers=HOST).status_code == 302
    before = config(wiki)
    assert leave("nosuch").status_code == 404 and leave("dev").status_code == 404   # not his; and dev is an admin's
    assert config(wiki) == before
    resp = leave("apollo")
    assert resp.status_code == 303 and resp.headers["Location"] == "/groups?done=left&group=apollo"
    assert section(wiki, "user bob") == [] and section(wiki, "user carol") == ["groups = apollo, dev"]   # himself alone
    assert section(wiki, "group apollo") == ["owners = alice"]
    body = html.unescape(page(client, resp.headers["Location"]))
    assert "You are no longer in apollo" in body and 'data-group="apollo"' not in body
    assert until(lambda: client.get("/groups/apollo", headers=HOST).status_code == 404)
    assert leave("apollo").status_code == 404                            # not twice
    # The message is said to nobody it isn't true of.
    sign_in(client, "carol")
    assert "You are no longer in" not in page(client, "/groups?done=left&group=apollo")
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


def no_commits_of_the_groups_pages(wiki):
    """From now on git refuses a commit that holds a page of a group's:
    what a full disk or a broken repository does to one step of a write."""
    hook = wiki / ".git/hooks/pre-commit"
    hook.parent.mkdir(exist_ok=True)
    hook.write_text("#!/bin/sh\nif git diff --cached --name-only | grep -q '^spaces/[^~]'; then echo 'no room' >&2; exit 1; fi\n")
    hook.chmod(0o755)
    return hook


def test_a_rename_says_that_a_file_stayed_behind(client, wiki, apollo):
    """Something is in the way where the group's task lists would go (put
    there while the pages moved): the rename goes on, as its pages are in the
    new folder, and says that a file stayed in the old one."""
    hook = wiki / ".git/hooks/pre-commit"
    hook.parent.mkdir(exist_ok=True)
    hook.write_text("#!/bin/sh\n[ -d spaces/artemis ] && [ ! -L spaces/artemis/_tasks ] && ln -s /nowhere spaces/artemis/_tasks\nexit 0\n")
    hook.chmod(0o755)
    resp = client.post("/groups/apollo/rename", data={"name": "artemis"}, headers=HOST)
    body = html.unescape(resp.get_data(as_text=True))
    assert resp.status_code == 500 and "The group is called artemis now" in body
    assert "the group's pages are in spaces/artemis/, but a file stayed in spaces/apollo/" in body
    assert section(wiki, "user bob") == ["groups = artemis"] and section(wiki, "group artemis") == ["owners = alice", "was = apollo"]
    assert (wiki / "spaces/artemis/roadmap.md").exists() and (wiki / "spaces/apollo/_tasks/lists.json").exists()


def test_a_rename_whose_commit_fails_is_made_all_the_same(client, wiki, apollo):
    """The folder's move is made but git doesn't take it: the rename goes on
    to the settings, or the pages were in a folder of no group, seen by no
    one. It says that the change isn't committed."""
    hook = no_commits_of_the_groups_pages(wiki)
    resp = client.post("/groups/apollo/rename", data={"name": "artemis"}, headers=HOST)
    body = html.unescape(resp.get_data(as_text=True))
    assert resp.status_code == 500 and "The group is called artemis now" in body and "written but not committed" in body
    assert section(wiki, "user bob") == ["groups = artemis"] and section(wiki, "group artemis") == ["owners = alice", "was = apollo"]
    assert not (wiki / "spaces/apollo").exists() and (wiki / "spaces/artemis/roadmap.md").exists()
    assert (wiki / "plans.md").read_text() == "# Plans\n\nSee [[spaces/artemis/roadmap|spaces/apollo/roadmap]].\n"
    assert "spaces/artemis/roadmap.md" in git(wiki, "status", "--porcelain")     # in the Uncommitted list
    for who in ("alice", "bob"):                                         # its people see all of it, under the new name
        sign_in(client, who)
        assert until(lambda: client.get("/page/spaces/artemis/roadmap", headers=HOST).status_code == 200)
        assert client.get("/spaces/artemis/_assets/spare.png", headers=HOST).data == b"spare"
        assert "The group artemis's list" in page(client, "/tasks?list=launch")
    sign_in(client, "carol")
    assert client.get("/page/spaces/artemis/roadmap", headers=HOST).status_code == 404
    # Once git works again the next write there commits it.
    hook.unlink()
    sign_in(client, "alice")
    assert client.post("/api/save/spaces/artemis/notes", data={"content": "# Notes\n\nmore\n"}, headers=HOST).status_code == 200
    git(wiki, "add", "-A")
    git(wiki, "commit", "-q", "-m", "What was left")
    assert git(wiki, "status", "--porcelain") == ""


def test_a_rename_that_cannot_move_the_folder_changes_nothing(client, wiki, apollo):
    """A page of the group has text not in git yet, and git doesn't take it:
    nothing may move, its lists (in its folder) neither, and everything is
    as it was."""
    (wiki / "spaces/apollo/notes.md").write_text("# Notes\n\nnot in git yet\n")
    no_commits_of_the_groups_pages(wiki)
    before = config(wiki)
    resp = client.post("/groups/apollo/rename", data={"name": "artemis"}, headers=HOST)
    assert resp.status_code >= 400 and "nothing was changed" in html.unescape(resp.get_data(as_text=True))
    assert config(wiki) == before
    assert (wiki / "spaces/apollo/roadmap.md").exists() and not (wiki / "spaces/artemis").exists()
    assert (wiki / "spaces/apollo/notes.md").read_text() == "# Notes\n\nnot in git yet\n"
    assert (wiki / "plans.md").read_text() == "# Plans\n\nSee [[spaces/apollo/roadmap]].\n"
    assert git(wiki, "log", "-1", "--format=%s").strip() == "The group's files"
    for who in ("alice", "bob"):
        sign_in(client, who)
        assert "The group apollo's list" in page(client, "/tasks?list=launch")
        assert client.get("/page/spaces/apollo/roadmap", headers=HOST).status_code == 200


# ── A group ended ────────────────────────────────────────────────────────────

def remove(client, group, **data):
    return client.post(f"/groups/{group}/remove", data=data, headers=HOST)


def said(resp):
    return html.unescape(resp.get_data(as_text=True))


def test_a_list_of_the_group_keeps_it(client, wiki, apollo):
    """A list has its own owners: the group isn't removed while it has one,
    and nothing changes."""
    before, head = config(wiki), git(wiki, "rev-parse", "HEAD")
    resp = remove(client, "apollo", pages="delete")
    assert resp.status_code == 409 and "The group has a task list (#launch)" in said(resp)
    assert "The group has a task list (#launch)" in page(client)          # said under Manage… too
    assert config(wiki) == before and git(wiki, "rev-parse", "HEAD") == head and (wiki / "spaces/apollo/roadmap.md").exists()


@pytest.fixture()
def free(client, wiki, apollo):
    """apollo with nothing left that keeps it: its list is for everyone, and program no longer includes it."""
    assert client.post("/tasks/list-for", data={"list": "launch", "for": ""}, headers=HOST).status_code == 302
    sign_in(client, "dana")
    assert client.post("/groups/includes", data={"group": "program", "includes": ""}, headers=HOST).status_code == 303
    sign_in(client, "alice")
    assert until(lambda: 'action="/groups/apollo/remove"' in page(client))


def test_a_group_with_pages_asks_what_becomes_of_them(client, wiki, free):
    body = page(client)
    assert 'name="pages" value="move" required' in body and 'name="pages" value="delete" required' in body
    assert 'name="folder" value="apollo"' in body and "3 pages will be seen and changed by everyone" in body
    before, head = config(wiki), git(wiki, "rev-parse", "HEAD")
    resp = remove(client, "apollo")
    assert resp.status_code == 400 and "say what becomes of them" in said(resp)
    # Where they can't go: a folder there is, one that isn't the shared wiki's, one Zonewiki skips.
    (wiki / "taken").mkdir()
    (wiki / "taken/x.md").write_text("# X\n")
    for folder, why in (("taken", "There is a folder"), ("spaces/~alice/apollo", "no folder of the shared wiki"),
                        ("spaces/dev/apollo", "no folder of the shared wiki"), ("_hidden", "can't go in folders")):
        resp = remove(client, "apollo", pages="move", folder=folder)
        assert resp.status_code in (400, 409) and why in said(resp), folder
    assert config(wiki) == before and git(wiki, "rev-parse", "HEAD") == head and (wiki / "spaces/apollo/roadmap.md").exists()


def test_a_groups_rename_carries_every_watch_along(client, wiki, apollo):
    """The place moves whole: a watch of its folder, of a page and of a
    folder in it that holds no page are under the group's new name."""
    import json
    for what in ({"folder": "spaces/apollo"}, {"folder": "spaces/apollo/later"}, {"page": "spaces/apollo/roadmap"}):
        assert client.post("/watch", data=what, headers=HOST).status_code == 303
    assert client.post("/groups/apollo/rename", data={"name": "artemis"}, headers=HOST).status_code == 303
    assert sorted(json.loads((wiki / ".zone/watch/alice.json").read_text())["watch"]) == [
        "spaces/artemis/", "spaces/artemis/later/", "spaces/artemis/roadmap"]


def test_a_groups_end_carries_every_watch_to_the_wiki(client, wiki, free):
    """The place moves whole, as in a rename: a watch of its folder, of a
    page and of a folder in it that holds no page are where the pages are."""
    import json
    for what in ({"folder": "spaces/apollo"}, {"folder": "spaces/apollo/later"}, {"page": "spaces/apollo/roadmap"}):
        assert client.post("/watch", data=what, headers=HOST).status_code == 303
    assert remove(client, "apollo", pages="move", folder="archive").status_code == 303
    assert sorted(json.loads((wiki / ".zone/watch/alice.json").read_text())["watch"]) == [
        "archive/", "archive/later/", "archive/roadmap"]


def test_its_pages_go_to_the_wiki(client, wiki, free):
    """Moved: the pages are in a folder of the shared wiki, the home too,
    links to them follow, the file a page shows goes along, and everyone
    sees them; the group is gone from the settings, and its name stays its
    own (its folder has a history)."""
    resp = remove(client, "apollo", pages="move", folder="")
    assert resp.status_code == 303 and resp.headers["Location"] == "/groups?done=removed&group=apollo&folder=apollo&pages="
    assert "Removed the group apollo: its pages are in apollo/ now, for everyone" in page(client, resp.headers["Location"])
    assert "[group apollo]" not in config(wiki) and section(wiki, "user alice") == [] and section(wiki, "user bob") == []
    assert not (wiki / "spaces/apollo").exists()
    assert (wiki / "apollo/roadmap.md").read_text() == "# Roadmap\n\n![plan](/_assets/plan.png) [[apollo/notes]]\n"
    assert (wiki / "apollo/index.md").exists() and (wiki / "_assets/plan.png").read_bytes() == b"plan"
    assert (wiki / "plans.md").read_text() == "# Plans\n\nSee [[apollo/roadmap]].\n"
    assert git(wiki, "status", "--porcelain") == ""
    sign_in(client, "carol")                                              # was no member: sees them now
    assert until(lambda: client.get("/page/apollo/roadmap", headers=HOST).status_code == 200)
    assert client.get("/page/spaces/apollo/roadmap", headers=HOST).status_code in (302, 404)
    assert "apollo" not in page(client)
    resp = make(client, "apollo")
    assert resp.status_code in (400, 409) and "is taken" in said(resp)


def test_no_page_of_the_group_becomes_a_guide_by_its_move(client, wiki, free):
    """Who manages a group moves its pages whoever wrote them, but none
    lands where only an admin writes (adminsOnly): on a page a shared guide
    pulls in, which every user's assistant would follow. Nor does a rename
    take one there. Anywhere else they go."""
    (wiki / "AGENTS.md").write_text("# How we write\n\n@space/roadmap.md\n@spaces/artemis/roadmap.md\n")
    git(wiki, "add", "-A")
    git(wiki, "commit", "-q", "-m", "The guide")
    time.sleep(1.1)                    # what the guides pull in is looked up at most once a second
    before, head = config(wiki), git(wiki, "rev-parse", "HEAD")
    resp = remove(client, "apollo", pages="move", folder="space")
    assert resp.status_code == 403 and "space/roadmap" in said(resp) and "guide" in said(resp), said(resp)
    resp = client.post("/groups/apollo/rename", data={"name": "artemis"}, headers=HOST)
    assert resp.status_code == 403 and "spaces/artemis/roadmap" in said(resp), said(resp)
    assert config(wiki) == before and git(wiki, "rev-parse", "HEAD") == head
    assert (wiki / "spaces/apollo/roadmap.md").exists() and not (wiki / "space").exists() and not (wiki / "spaces/artemis").exists()
    assert remove(client, "apollo", pages="move", folder="elsewhere").status_code == 303
    assert (wiki / "elsewhere/roadmap.md").exists()


def test_its_pages_are_deleted(client, wiki, free):
    resp = remove(client, "apollo", pages="delete")
    assert resp.status_code == 303
    assert "deleted its pages (they are in git still" in page(client, resp.headers["Location"])
    assert not (wiki / "spaces/apollo").exists() and not (wiki / "apollo").exists()
    assert "[group apollo]" not in config(wiki) and section(wiki, "user bob") == []
    assert git(wiki, "status", "--porcelain") == ""
    log = git(wiki, "log", "-3", "--format=%s")
    assert "Remove the group apollo: its pages" in log
    assert "Roadmap" in git(wiki, "log", "-p", "-3", "--", "spaces/apollo/roadmap.md")
    # The link to it is a link to a page there isn't.
    assert (wiki / "plans.md").read_text() == "# Plans\n\nSee [[spaces/apollo/roadmap]].\n"


def test_a_group_without_pages_is_removed_without_a_question(client, wiki):
    sign_in(client, "alice")
    make(client, "mistake", "bob")
    assert until(lambda: 'action="/groups/mistake/remove"' in page(client))
    assert "It has no pages." in page(client)
    assert remove(client, "mistake").status_code == 303
    assert "mistake" not in config(wiki)
    assert make(client, "mistake").status_code == 303                     # never had a folder: free again


def test_who_removes_a_group(client, wiki, free):
    before = config(wiki)
    for who in ("bob", "carol", "vera"):                                  # a member, someone else, a viewer
        sign_in(client, who)
        assert remove(client, "apollo", pages="delete").status_code in (403, 404)
    sign_in(client, "carol")
    assert remove(client, "dev", pages="delete").status_code == 404      # in dev, which is an admin's
    assert remove(client, "nosuch").status_code == 404
    assert config(wiki) == before and (wiki / "spaces/apollo/roadmap.md").exists()
    # A group another is made of: an owner asks an admin; an admin removes it, and it is out of the larger one.
    sign_in(client, "dana")
    assert client.post("/groups/includes", data={"group": "program", "includes": "apollo, design"}, headers=HOST).status_code == 303
    sign_in(client, "alice")
    assert until(lambda: "is made of apollo" in page(client))
    resp = remove(client, "apollo", pages="delete")
    assert resp.status_code == 409 and "The group program is made of apollo" in said(resp)
    sign_in(client, "dana")
    assert remove(client, "apollo", pages="move", folder="space/apollo").status_code == 303
    assert section(wiki, "group program") == ["includes = design"] and (wiki / "space/apollo/roadmap.md").exists()


def test_a_removal_whose_commit_fails_is_made_all_the_same(client, wiki, free):
    """The pages moved but git doesn't take the commit: the removal goes on
    to the settings, or the pages were in the wiki while the group they came
    from was still there, and says that the change isn't committed."""
    hook = wiki / ".git/hooks/pre-commit"
    hook.write_text("#!/bin/sh\nif git diff --cached --name-only | grep -q '^apollo/'; then echo 'no room' >&2; exit 1; fi\n")
    hook.chmod(0o755)
    resp = remove(client, "apollo", pages="move")
    body = said(resp)
    assert resp.status_code == 500 and "Removed the group apollo" in body and "written but not committed" in body, body[:400]
    assert "[group apollo]" not in config(wiki) and (wiki / "apollo/roadmap.md").exists() and not (wiki / "spaces/apollo").exists()


def test_what_was_done_is_said_only_to_who_sees_the_group(client, wiki):
    """/groups?done=…&group=… says who is in a group (and that there is one)
    to its people, its owners and an admin: to nobody else, whatever the
    link says."""
    sign_in(client, "alice")
    assert make(client, "Apollo", "bob").status_code == 303
    links = ["/groups?done=people&group=apollo", "/groups?done=made&group=apollo",
             "/groups?done=renamed&group=apollo", "/groups?done=includes&group=apollo&left=carol",
             "/groups?done=people&group=dev", "/groups?done=includes&group=product&left=alice"]
    for who, sees in (("alice", {"apollo"}), ("bob", {"apollo"}), ("carol", {"dev", "product"}),
                      ("vera", set()), ("dana", {"apollo", "dev", "product"})):
        sign_in(client, who)
        for link in links:
            group = link.split("group=")[1].split("&")[0]
            body = html.unescape(page(client, link))
            said = any(text in body for text in (f"Made the group {group}", f"The group is called {group} now",
                                                 f'<p class="users-done" role="status">{group}'))
            assert said == (group in sees), (who, link)
            if group not in sees:
                assert "No longer in it" not in body, (who, link)
