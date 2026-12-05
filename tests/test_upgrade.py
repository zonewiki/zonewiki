"""The move into spaces/ (The move into spaces/ in docs/spec/deployment.md): a wiki with users that an
earlier Zonewiki kept, alice's pages in private/alice/ and the groups'
in groups/<group>/, with no space's file, is moved at the first start into
spaces/~alice/ and spaces/<group>/, each group's folder a space whose
member list names the group and its owners, and the main space's list
written. Its pages and uploads are served at the new addresses to who
sees them and to no one else, the old addresses lead nowhere, and a
connection limited by group reaches what it reached."""

import datetime
import hashlib
import json
import os
import re
import subprocess
import time

import pytest

from tests import goserver, settings
from tests.conftest import HOST
from tests.goserver import GoClient, binary

USERS = {name: (f"{name}-pw", "") for name in ("alice", "bob", "carol")}

# dev: alice is in it, no owner; ops: nobody is in it, owned by bob; qa:
# owned by alice, with no folder; groups/old/: a folder of no group.
GROUPS = "[group ops]\nowners = bob\n\n[group qa]\nowners = alice\n"


def git(wiki, *args):
    return subprocess.run(["git", *args], cwd=wiki, capture_output=True, text=True, check=True,
                          env=settings.GIT_ENV).stdout.strip()


def sha(text):
    return "sha256:" + hashlib.sha256(text.encode()).hexdigest()


def write_connections(wiki, connections):
    """.zone/grants as an earlier Zonewiki kept it: a connection for each
    (token, user, groups), limited to those groups ("groups"), the token its
    access token."""
    later = (datetime.datetime.now(datetime.timezone.utc) + datetime.timedelta(days=1)).strftime("%Y-%m-%dT%H:%M:%SZ")
    (wiki / ".zone").mkdir(exist_ok=True)
    (wiki / ".zone/grants").write_text(json.dumps([{
        "id": token, "user": user, "client": "Probe", "client_hash": "", "redirect": "example.org", "read_only": False,
        "no_private": False, "groups": groups, "made": "2026-01-01T00:00:00Z", "used": "", "access": sha(token),
        "access_expires": later, "refresh": sha(token + "-refresh"), "refresh_expires": later} for token, user, groups in connections]))


@pytest.fixture()
def wiki(git_wiki_dir, monkeypatch):
    """alice (in dev), bob and carol; alice's plan and photo in
    private/alice/, dev's roadmap and chart in groups/dev/, ops's notes in
    groups/ops/, a page in groups/old/, the home linking dev's roadmap, all
    committed in format 1; connections limited to dev, to qa and to ops; and
    no space's file, as an earlier Zonewiki had none (the tests' servers
    write none here)."""
    monkeypatch.setattr(settings, "USERS", dict(USERS))
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"groups": "dev"}})
    monkeypatch.setattr(settings, "CONFIG_FILE", GROUPS)
    monkeypatch.setattr(goserver, "write_group_spaces", lambda config: None)
    monkeypatch.setattr(goserver, "write_main_space", lambda config: None)
    w = git_wiki_dir
    files = {
        "private/alice/plan.md": "# Plan\n\n![photo](/private/alice/_assets/photo.png)\n",
        "private/alice/_assets/photo.png": "alice's photo",
        "groups/dev/roadmap.md": "# Roadmap\n\n![chart](/groups/dev/_assets/chart.png)\n",
        "groups/dev/_assets/chart.png": "dev's chart",
        "groups/ops/notes.md": "# Ops notes\n\nRotate the keys.\n",
        "groups/old/archive.md": "# Archive\n\nOld things.\n",
        "index.md": "# Home\n\n[[groups/dev/roadmap]]\n",
    }
    for rel, text in files.items():
        (w / rel).parent.mkdir(parents=True, exist_ok=True)
        (w / rel).write_text(text)
    assert (w / ".zone-format").read_text() == "1\n"
    assert not (w / ".zone" / "spaces").exists()
    write_connections(w, [("dev-token", "alice", ["dev"]), ("qa-token", "alice", ["qa"]), ("ops-token", "bob", ["ops"])])
    git(w, "add", "-A")
    git(w, "commit", "-q", "-m", "An earlier wiki")
    return w


def sign_in(client, name):
    client.post("/logout", headers=HOST)
    assert client.post("/login", data={"username": name, "password": USERS[name][0]}, headers=HOST).status_code == 302
    return client


def connection(client, token, slug):
    resp = client.post("/mcp", headers={**HOST, "Authorization": f"Bearer {token}"}, json={
        "jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": "read_page", "arguments": {"slug": slug}}})
    assert resp.status_code == 200, resp.data
    return "".join(c.get("text", "") for c in resp.get_json()["result"]["content"])


NEW = {"alice": ["/page/spaces/~alice/plan", "/spaces/~alice/_assets/photo.png", "/spaces/%7Ealice/_assets/photo.png",
                 "/page/spaces/dev/roadmap", "/spaces/dev/_assets/chart.png"]}
OLD = ["/page/private/alice/plan", "/private/alice/_assets/photo.png", "/page/groups/dev/roadmap", "/groups/dev/_assets/chart.png"]


def test_the_first_start_moves_them_into_spaces(wiki, client):
    sign_in(client, "alice")
    assert client.get("/page/index", headers=HOST).status_code == 200   # the start has happened
    assert (wiki / ".zone-format").read_text() == "2\n"
    assert not (wiki / "private").exists() and not (wiki / "groups").exists()
    assert git(wiki, "log", "-1", "--format=%an|%s") == "Zonewiki|Move the users' and the groups' folders into spaces/"
    assert git(wiki, "status", "--porcelain") == ""
    assert "/spaces/~alice/_assets/photo.png" in (wiki / "spaces/~alice/plan.md").read_text()
    assert "[[spaces/dev/roadmap" in (wiki / "index.md").read_text()


def test_each_groups_folder_is_a_space_of_its_people(wiki, client):
    sign_in(client, "alice")
    spaces = wiki / ".zone" / "spaces"
    assert {p.name: p.read_text() for p in spaces.iterdir() if not p.name.startswith(".")} == {
        "main": "members = everyone:writes, admins:owns\n", "dev": "members = @dev:writes\n",
        "ops": "members = @ops:writes, bob:owns\n"}   # none for qa (no folder), nor old (no group)
    for name in ("main", "dev", "ops"):
        assert (spaces / name).stat().st_mode & 0o777 == 0o600
    sees = {"alice": {"/page/spaces/dev/roadmap": 200, "/page/spaces/ops/notes": 404, "/page/spaces/old/archive": 404},
            "bob": {"/page/spaces/dev/roadmap": 404, "/page/spaces/ops/notes": 200, "/page/spaces/old/archive": 404},
            "carol": {"/page/spaces/dev/roadmap": 404, "/page/spaces/ops/notes": 404, "/page/spaces/old/archive": 404}}
    for who, pages in sees.items():
        sign_in(client, who)
        assert client.get("/page/index", headers=HOST).status_code == 200, who   # the main space as before
        for url, code in pages.items():
            assert client.get(url, headers=HOST).status_code == code, (who, url)


def test_a_groups_owners_manage_its_space(wiki, client):
    sign_in(client, "bob")
    assert client.post("/spaces/ops/title", data={"title": "Operations"}, headers=HOST).status_code == 303
    assert "title = Operations" in (wiki / ".zone" / "spaces" / "ops").read_text()
    sign_in(client, "alice")   # in dev, which has no owner: not hers to manage
    assert client.post("/spaces/dev/title", data={"title": "Developers"}, headers=HOST).status_code == 403
    assert client.post("/spaces/ops/title", data={"title": "Mine"}, headers=HOST).status_code == 404


def test_a_connection_limited_by_group_reaches_what_it_reached(wiki, client):
    sign_in(client, "alice")   # the start has happened
    assert "Roadmap" in connection(client, "dev-token", "spaces/dev/roadmap")
    assert "# Home" in connection(client, "dev-token", "index")
    assert "No page" in connection(client, "dev-token", "spaces/ops/notes")
    assert "No page" in connection(client, "qa-token", "spaces/dev/roadmap")
    assert "# Home" in connection(client, "qa-token", "index")
    assert "Rotate the keys" in connection(client, "ops-token", "spaces/ops/notes")
    assert "No page" in connection(client, "ops-token", "spaces/dev/roadmap")
    # qa had no folder and got no space; while a connection is given it, no
    # space of that name can be made, which it would reach.
    assert not (wiki / ".zone" / "spaces" / "qa").exists()
    resp = client.post("/spaces", data={"name": "qa", "title": "", "members": ""}, headers=HOST)
    assert resp.status_code == 409 and "is taken" in resp.get_data(as_text=True)
    assert not (wiki / ".zone" / "spaces" / "qa").exists()
    assert client.post("/spaces", data={"name": "qa2", "title": "", "members": ""}, headers=HOST).status_code == 303
    assert "No page" in connection(client, "qa-token", "spaces/qa/index")


def test_their_new_addresses_are_theirs_alone(wiki, client):
    sign_in(client, "alice")
    for url in NEW["alice"]:
        assert client.get(url, headers=HOST).status_code == 200, url
    page = client.get("/page/spaces/~alice/plan", headers=HOST).get_data(as_text=True)
    assert "/spaces/~alice/_assets/photo.png" in page
    assert client.get("/spaces/~alice/_assets/photo.png", headers=HOST).get_data() == b"alice's photo"
    sign_in(client, "bob")
    for url in NEW["alice"]:
        assert client.get(url, headers=HOST).status_code == 404, url


@pytest.mark.parametrize("who", ["alice", "bob"])
def test_the_old_addresses_lead_nowhere(wiki, client, who):
    sign_in(client, who)
    for url in OLD:
        assert client.get(url, headers=HOST).status_code == 404, url


def run(wiki, *args):
    """The binary on the wiki, with the settings file the tests' server
    gets: a command (upgrade --dry-run), or a start that stops (its exit and
    log); a start that serves is ended at once."""
    goserver.write_config(goserver.config_text())
    env = {**{k: v for k, v in os.environ.items() if not k.startswith("ZONE_")}, **goserver._settings()}
    argv = [str(binary()), *args] if args else [str(binary()), "--addr", "127.0.0.1:0", *goserver._flags()]
    proc = subprocess.Popen(argv, env=env, text=True, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
    out = proc.stdout.readline()
    if " listening on " in out:
        proc.terminate()
    with proc.stdout, proc.stderr:
        out += proc.stdout.read()
        err = proc.stderr.read()
    return proc.wait(timeout=60), out, err


def test_the_dry_run_says_each_file_it_writes(wiki):
    goserver.write_config(goserver.config_text())
    before = {p: p.read_bytes() for p in wiki.rglob("*") if p.is_file() and ".git" not in p.parts}
    code, out, err = run(wiki, "upgrade", "--dry-run")
    assert code == 0, err
    for line in ("  .zone/spaces/dev: members = @dev:writes\n", "  .zone/spaces/ops: members = @ops:writes, bob:owns\n",
                 "  .zone/spaces/main: members = everyone:writes, admins:owns",
                 "groups/ops/ to spaces/ops/ (the group ops's, whoever is in it, and its owners bob, who manage it)",
                 "groups/old/ to spaces/old/ (no such group: no space's file is written for it, so it is seen by no one"):
        assert line in out, out
    assert "spaces/qa" not in out and ".zone/spaces/old" not in out
    assert {p: p.read_bytes() for p in wiki.rglob("*") if p.is_file() and ".git" not in p.parts} == before


def test_a_start_stopped_half_way_is_finished_by_the_next(wiki, tmp_path_factory):
    hook = wiki / ".git" / "hooks" / "pre-commit"
    hook.parent.mkdir(exist_ok=True)
    hook.write_text("#!/bin/sh\nexit 1\n")
    hook.chmod(0o755)
    code, out, err = run(wiki)
    assert code != 0 and "commit" in err, err
    assert (wiki / ".zone" / "spaces-move.json").exists() and (wiki / "spaces" / "dev" / "roadmap.md").exists()
    assert (wiki / ".zone" / "spaces" / "ops").read_text() == "members = @ops:writes, bob:owns\n"
    hook.unlink()
    with GoClient(tmp_path_factory.mktemp("go") / "again.log") as c:
        c.live.ensure()
        assert not (wiki / ".zone" / "spaces-move.json").exists()
        assert git(wiki, "log", "-1", "--format=%an|%s") == "Zonewiki|Move the users' and the groups' folders into spaces/"
        assert git(wiki, "status", "--porcelain") == ""
        assert (wiki / ".zone" / "spaces" / "ops").read_text() == "members = @ops:writes, bob:owns\n"
        sign_in(c, "bob")
        assert c.get("/page/spaces/ops/notes", headers=HOST).status_code == 200
        assert c.get("/page/spaces/dev/roadmap", headers=HOST).status_code == 404


def until(check):
    """check, given up to six seconds: a change of the settings file is
    taken up at a request's look, at most once a second."""
    for _ in range(60):
        if check():
            return True
        time.sleep(0.1)
    return check()


def test_users_that_come_while_it_runs_get_the_spaces(git_wiki_dir, monkeypatch, tmp_path_factory):
    """A wiki without users, private/alice/ and groups/dev/, groups/ops/ in
    it, gets its first users while Zonewiki runs: format 2 at once, the main
    space's file and the groups' spaces' files then; the next start moves
    the folders and keeps the files as they are."""
    monkeypatch.setattr(goserver, "write_group_spaces", lambda config: None)
    monkeypatch.setattr(goserver, "write_main_space", lambda config: None)
    w = git_wiki_dir
    for rel, text in {"private/alice/plan.md": "# Plan\n", "groups/dev/roadmap.md": "# Roadmap\n",
                      "groups/ops/notes.md": "# Ops notes\n"}.items():
        (w / rel).parent.mkdir(parents=True, exist_ok=True)
        (w / rel).write_text(text)
    git(w, "add", "-A")
    git(w, "commit", "-q", "-m", "Before the users")
    log = tmp_path_factory.mktemp("go") / "without.log"
    with GoClient(log) as c:
        c.live.ensure()
        with monkeypatch.context() as m:   # the settings file changed by hand, the server running on
            m.setattr(settings, "USERS", dict(USERS))
            m.setattr(settings, "USER_SETTINGS", {"alice": {"groups": "dev"}})
            m.setattr(settings, "CONFIG_FILE", GROUPS)
            text = goserver.config_text()
        (w / ".zone" / "config").write_text(text)
        spaces = w / ".zone" / "spaces"
        assert until(lambda: c.get("/page/index", headers=HOST) and (spaces / "main").exists())
        assert (w / ".zone-format").read_text() == "2\n" and (w / ".zone" / "spaces-move-due").exists(), log.read_text()
        assert (spaces / "main").read_text() == "members = everyone:writes, admins:owns\n"
        assert (spaces / "dev").read_text() == "members = @dev:writes\n"
        assert (spaces / "ops").read_text() == "members = @ops:writes, bob:owns\n"
        assert not (spaces / "qa").exists() and (w / "groups" / "dev").exists()
    monkeypatch.setattr(settings, "USERS", dict(USERS))
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"groups": "dev"}})
    monkeypatch.setattr(settings, "CONFIG_FILE", GROUPS)
    with GoClient(tmp_path_factory.mktemp("go") / "with.log") as c:
        c.live.ensure()
        assert not (w / "groups").exists() and not (w / ".zone" / "spaces-move-due").exists()
        assert (spaces / "ops").read_text() == "members = @ops:writes, bob:owns\n"
        sign_in(c, "alice")
        assert c.get("/page/spaces/dev/roadmap", headers=HOST).status_code == 200
        assert c.get("/page/spaces/~alice/plan", headers=HOST).status_code == 200
        sign_in(c, "carol")
        assert c.get("/page/spaces/dev/roadmap", headers=HOST).status_code == 404
        assert c.get("/page/index", headers=HOST).status_code == 200


def test_a_wiki_in_spaces_without_the_files_is_named_and_not_mended(git_wiki_dir, monkeypatch, tmp_path_factory):
    """A wiki in format 2 whose spaces/dev/ has no space's file (as a
    development build left it) is not mended: no list is guessed from the
    group's name, and the start's log names the folder and what an admin
    does."""
    monkeypatch.setattr(goserver, "write_group_spaces", lambda config: None)
    monkeypatch.setattr(settings, "USERS", dict(USERS))
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"groups": "dev"}})
    w = git_wiki_dir
    (w / "spaces" / "dev").mkdir(parents=True)
    (w / "spaces" / "dev" / "roadmap.md").write_text("# Roadmap\n")
    (w / ".zone-format").write_text("2\n")
    git(w, "add", "-A")
    git(w, "commit", "-q", "-m", "In spaces")
    log = tmp_path_factory.mktemp("go") / "server.log"
    with GoClient(log) as c:
        c.live.ensure()
        assert not (w / ".zone" / "spaces" / "dev").exists()
        sign_in(c, "alice")
        assert c.get("/page/spaces/dev/roadmap", headers=HOST).status_code == 404
    said = log.read_text()
    assert "spaces/dev: no space's file names them" in said and "--existing-folder" in said


# The lists of lists_wiki, and pages and pins that name them the way before
# addresses: a plain name was one's own private list first, else the
# shared or group one; shared/<name> the shared one beside a private one;
# an embed on a page not one's own showed the shared or group list.
FORMER_LISTS = {
    "_tasks/lists.json": '{"lists": [{"name": "shop"}, {"name": "gifts"}]}',
    "private/alice/_tasks/lists.json": '{"lists": [{"name": "gifts"}], "pinned": ["gifts", "shared/gifts", "devlist"]}',
    "private/bob/_tasks/lists.json": '{"lists": [{"name": "books"}], "pinned": ["books"]}',
    "groups/dev/_tasks/lists.json": '{"lists": [{"name": "devlist"}]}',
    "lists.md": "# Lists\n\n[[tasks: list=shop]]\n\n[[tasks: list=devlist]]\n\n[[tasks: list=shared/gifts]]\n\n[Books](/tasks?list=books)\n",
    "groups/dev/board.md": "# Board\n\n[[tasks: list=devlist]]\n\n[[tasks: list=shop]]\n",
    "private/alice/mine.md": "# Mine\n\n[[tasks: list=gifts]]\n\n[[tasks: list=shared/gifts]]\n",
    "look.md": "# Look\n\n[Gifts](/tasks?list=gifts)\n",
}

# What the pages say after the upgrade, by their paths then.
NAMED = {
    # dev's devlist stays as written: bob and carol read the page and aren't in dev, and dev/devlist would tell them of it
    "lists.md": "# Lists\n\n[[tasks: list=shop]]\n\n[[tasks: list=devlist]]\n\n[[tasks: list=gifts]]\n\n[Books](/tasks?list=private/books)\n",
    "spaces/dev/board.md": "# Board\n\n[[tasks: list=devlist]]\n\n[[tasks: list=main/shop]]\n",
    "spaces/~alice/mine.md": "# Mine\n\n[[tasks: list=gifts]]\n\n[[tasks: list=main/gifts]]\n",
    "look.md": "# Look\n\n[Gifts](/tasks?list=gifts)\n",   # alice's own gifts to her, the shared one to bob: left for a look
}

# The lists each page's embeds show each reader after the upgrade, in order
# (a list one doesn't see shows none), as they did before but for the name
# left for a look (dev's devlist on lists.md, which alice saw); a page one
# doesn't read: None.
SHOWN = {
    "/page/lists": {"alice": ["shop", "gifts"], "bob": ["shop", "gifts"], "carol": ["shop", "gifts"]},
    "/page/spaces/dev/board": {"alice": ["dev/devlist", "shop"], "bob": None, "carol": None},
    "/page/spaces/~alice/mine": {"alice": ["private/gifts", "gifts"], "bob": None, "carol": None},
}


@pytest.fixture()
def lists_wiki(wiki):
    for rel, text in FORMER_LISTS.items():
        (wiki / rel).parent.mkdir(parents=True, exist_ok=True)
        (wiki / rel).write_text(text)
    git(wiki, "add", "-A")
    git(wiki, "commit", "-q", "-m", "Lists")
    return wiki


def embedded(client, url):
    """The lists a page's embeds show to who asks, in order (data-init-list:
    a list's address where there is no page), None for a page they don't
    read."""
    resp = client.get(url, headers=HOST)
    if resp.status_code == 404:
        return None
    return re.findall(r'data-init-list="([^"]*)"', resp.get_data(as_text=True))


def pins(wiki, user):
    return json.loads((wiki / f"spaces/~{user}/_tasks/lists.json").read_text()).get("pinned")


def test_the_upgrade_names_the_lists_by_their_addresses(lists_wiki, client):
    """Each name on a page and in a pin becomes the address that shows each
    reader the list it showed them before, and no other, in the move's one
    commit; a link that showed alice her own gifts and bob the shared
    one stays as it is."""
    sign_in(client, "alice")
    for rel, text in NAMED.items():
        assert (lists_wiki / rel).read_text() == text, rel
    assert pins(lists_wiki, "alice") == ["private/gifts", "gifts", "dev/devlist"]
    assert pins(lists_wiki, "bob") == ["private/books"]
    assert git(lists_wiki, "log", "-1", "--format=%an|%s") == "Zonewiki|Move the users' and the groups' folders into spaces/"
    assert git(lists_wiki, "status", "--porcelain") == ""
    assert (lists_wiki / ".zone" / "list-addresses").exists()
    for who in ("alice", "bob", "carol"):
        sign_in(client, who)
        for url, lists in SHOWN.items():
            assert embedded(client, url) == lists[who], (who, url)


def test_the_dry_run_says_what_it_names(lists_wiki):
    code, out, err = run(lists_wiki, "upgrade", "--dry-run")
    assert code == 0, err
    for line in ("It names the task lists by their addresses on 3 pages: lists.md, spaces/dev/board.md, spaces/~alice/mine.md.",
                 "It names 4 pins of 2 users by their lists' addresses: alice, bob.",
                 "LOOK: it leaves as they are the list names on 2 pages or tasks that named another list to each reader, or a "
                 "space's list to some who aren't in it, which no one address keeps: lists.md, look.md."):
        assert line in out, out


def test_a_wiki_moved_before_gets_its_lists_named_once(lists_wiki, tmp_path_factory):
    """A wiki an earlier start moved into spaces/ without naming the lists
    (format 2, Zonewiki's commit of the move without the line that says the
    lists are named, no mark) has them named at
    its next start, in a commit of their own; a start that stopped before
    its commit is finished by the next; and once named, a page written the
    old way again stays as it is."""
    code, out, err = run(lists_wiki)
    assert " listening on " in out, err
    for rel in ("lists.md", "spaces/dev/board.md", "spaces/~alice/mine.md"):   # as an earlier start left them
        (lists_wiki / rel).write_text(FORMER_LISTS[{"spaces/dev/board.md": "groups/dev/board.md",
                                                    "spaces/~alice/mine.md": "private/alice/mine.md"}.get(rel, rel)])
    reg = lists_wiki / "spaces/~alice/_tasks/lists.json"
    reg.write_text(FORMER_LISTS["private/alice/_tasks/lists.json"])
    # The move's commit as an earlier build made it: by Zonewiki, without the line that says the lists are named.
    git(lists_wiki, "add", "-A")
    git(lists_wiki, "commit", "-q", "--author", "Zonewiki <zonewiki@localhost>", "-m", "Move the users' and the groups' folders into spaces/")
    (lists_wiki / ".zone" / "list-addresses").unlink()
    code, out, err = run(lists_wiki, "upgrade", "--dry-run")
    assert code == 0 and "It names the task lists by their addresses on 3 pages" in out, out
    hook = lists_wiki / ".git" / "hooks" / "pre-commit"
    hook.parent.mkdir(exist_ok=True)
    hook.write_text("#!/bin/sh\nexit 1\n")
    hook.chmod(0o755)
    code, out, err = run(lists_wiki)
    assert code != 0 and "can't be committed" in err, err
    assert (lists_wiki / ".zone" / "list-names.json").exists()
    hook.unlink()
    with GoClient(tmp_path_factory.mktemp("go") / "again.log") as c:
        c.live.ensure()
        for rel in ("lists.md", "spaces/dev/board.md", "spaces/~alice/mine.md"):
            assert (lists_wiki / rel).read_text() == NAMED[rel], rel
        assert pins(lists_wiki, "alice") == ["private/gifts", "gifts", "dev/devlist"]
        assert git(lists_wiki, "log", "-1", "--format=%an|%s") == "Zonewiki|Name the task lists by their addresses"
        assert git(lists_wiki, "status", "--porcelain") == ""
        assert not (lists_wiki / ".zone" / "list-names.json").exists()
        for who in ("alice", "bob", "carol"):
            sign_in(c, who)
            for url, lists in SHOWN.items():
                assert embedded(c, url) == lists[who], (who, url)
    (lists_wiki / "lists.md").write_text(FORMER_LISTS["lists.md"])
    git(lists_wiki, "commit", "-q", "-am", "Old again")
    code, out, err = run(lists_wiki)
    assert " listening on " in out and (lists_wiki / "lists.md").read_text() == FORMER_LISTS["lists.md"], err
