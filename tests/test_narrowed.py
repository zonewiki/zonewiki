"""A connection given less than its user sees (docs/spec/mcp.md, Connections
given less): not their private place, or only some of their groups. The
leak tests' probes (test_places.py for a user's place and a group's,
test_group_lists.py), which hold a secret word in each kind of place and
ask every tool for it as someone else, are asked here as the owner
themselves, through a connection that wasn't given the place: the answers
must be a stranger's.
"""

import html
import json
import re
import time
from urllib.parse import urlencode

import pytest

from tests import said as say
from tests import layout
from tests import settings, test_group_lists, test_group_pages, test_main_space, test_oauth, test_places, test_privacy
from tests.asked import ask_all
from tests.conftest import HOST, confirm_of, post_group, write_page
from tests.test_oauth import asking, allow, exchange, register
from tests.test_privacy import git

pytestmark = pytest.mark.skipif(not settings.GIT_ENABLED, reason="git not installed")


def connect(client, name, password, see=None, may="write"):
    """name signs in and lets an assistant in that sees of their places only
    those in see ("private", "space:dev"; None: everything, also spaces
    joined later, as the question comes chosen): its access token."""
    client.post("/logout", headers=HOST)
    assert client.post("/login", data={"username": name, "password": password}, headers=HOST).status_code == 302
    client_id = register(client)
    chosen = {} if see is None else {"see": see}
    resp, code = allow(client, {**asking(client_id), "may": may, **chosen}, password)
    assert resp.status_code == 200 and code, resp.data
    tokens = exchange(client, client_id, code).get_json()
    client.post("/logout", headers=HOST)
    return tokens["access_token"]


def call(client, access, tool, **args):
    resp = client.post("/mcp", headers={**HOST, "Authorization": f"Bearer {access}"}, json={
        "jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": tool, "arguments": args}})
    assert resp.status_code == 200
    return "".join(c.get("text", "") for c in resp.get_json()["result"]["content"])


class NarrowedWiki(test_places.PlaceWiki):
    """A place's wiki asked by who through a connection of theirs that sees
    of their places only those in see (connect)."""

    def __init__(self, place, who, see, client, wiki):
        self.access = connect(client, who, f"{who}-pw", see=see)
        super().__init__(place, who, client, wiki, web=False)

    def ask(self, tool, args):
        return call(self.client, self.access, tool, **{k: self.fill(v) for k, v in args.items()})


def ask_narrowed(place, who, see, table, tmp_path, probe_one):
    """Asks a place's probes in a table (mcp_reads, mcp_writes) of a
    NarrowedWiki (ask_all), but those from the asker's own note, which a
    connection without the private place can't make."""
    probes = [probe for probe in getattr(place, table) if "{bobs}" not in probe[1].values()]
    ask_all([(f"{tool} {i}", (tool, args)) for i, (tool, args) in enumerate(probes)], lambda client, path, patch: NarrowedWiki(
        place, who, see, client, test_places.start_with(place, client, path, patch)), tmp_path, probe_one)


# ── Without the private place ───────────────────────────────────────────────

P, HERS = test_privacy, test_places.USERS_PLACE


@pytest.fixture()
def private_wiki(git_wiki_dir, monkeypatch):
    return P.make_wiki(git_wiki_dir, monkeypatch)


@pytest.fixture()
def wiki(request):
    return request.getfixturevalue("private_wiki")


@pytest.fixture()
def without_private(client, private_wiki):
    return connect(client, "alice", "alice-pw", see=["space:main"])


def unquoted(text, args):
    """text without the folder that was asked for where it starts with it,
    quoted without its last "/" as read_guides quotes it ("dev" for dev/);
    its name anywhere else stays, quoted alike too."""
    return text.removeprefix(json.dumps(args["slug"].rstrip("/"))) if args.get("slug", "").endswith("/") else text


def test_without_the_private_place_it_reads_nothing_private(tmp_path):
    def reads_nothing(at, tool, args):
        text = at.ask(tool, args)
        named = unquoted(text, args).replace(args.get("slug", "\0"), "").replace(f"[[/{P.DIARY}", "")
        assert P.SECRET not in text and layout.own("alice") not in named, text
        assert P.TASK_ID[:8] not in text.replace(f"[[task:{P.TASK_ID[:8]}]]", "") and "secretlist" not in text, text
        assert at.fills["{sha}"][:7] not in text or tool == "history" and not args, "the diary's versions"
    ask_narrowed(HERS, "alice", ["space:main"], "mcp_reads", tmp_path, reads_nothing)


def test_without_the_private_place_it_changes_nothing_private(tmp_path):
    def changes_nothing(at, tool, args):
        text = at.ask(tool, args)
        at.check_unchanged(text)
        assert not test_places.commits_since(HERS, at.wiki, at.log), text
        assert P.SECRET not in text
    ask_narrowed(HERS, "alice", ["space:main"], "mcp_writes", tmp_path, changes_nothing)


def test_it_makes_nothing_private_and_says_why(client, private_wiki, without_private):
    """No note, no private page, no task in the Inbox: none of them would be seen by it again."""
    before = P._alices_files(private_wiki)
    for tool, args in (("write_page", {"note": True, "slug": "An idea", "content": "x\n"}),
                       ("write_page", {"slug": layout.own("alice", "new"), "content": "# New\n"}),
                       ("create_task", {"title": "Into the Inbox"}),
                       ("create_task_list", {"name": "errands", "space": "private"})):
        resp = client.post("/mcp", headers={**HOST, "Authorization": f"Bearer {without_private}"}, json={
            "jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": tool, "arguments": args}}).get_json()["result"]
        assert resp["isError"], (tool, resp)
    assert P._alices_files(private_wiki) == before
    # What is shared it reads and writes as alice does.
    assert "Plans" in call(client, without_private, "read_page", slug="main/plans")
    call(client, without_private, "write_page", slug="main/shed", content="# Shed\n")
    assert (private_wiki / "main/shed.md").exists() and P.git(private_wiki / layout.MAIN, "log", "-n1", "--format=%an") == "alice"


def test_without_the_private_place_its_grep_reads_none_of_it(client, private_wiki, without_private):
    (private_wiki / layout.own("alice", "long.md")).write_text(f"{P.SECRET}page{P.LONG}")
    assert not P.grep_fails(client, P.SECRET + "page", without_private)
    assert P.grep_fails(client, P.SECRET + "page", "alice-token")


def errors(client, access, tool, **args):
    """A tool's text and whether it is an error; a failure inside Zonewiki (a 500) fails the test."""
    resp = client.post("/mcp", headers={**HOST, "Authorization": f"Bearer {access}"}, json={
        "jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": tool, "arguments": args}})
    assert resp.status_code == 200, (tool, resp.data)
    result = resp.get_json()["result"]
    return "".join(c.get("text", "") for c in result["content"]), result["isError"]


def test_ordinary_work_on_what_is_shared_goes_on(client, private_wiki, without_private):
    """Every tool does its shared work for a connection without the private
    place, and none fails inside Zonewiki for what it can't reach."""
    a = without_private
    before = P._alices_files(private_wiki)
    for tool, args in (("search_wiki", {"query": "plans"}), ("search_tasks", {}), ("search_tasks", {"list": "team"}),
                       ("list_pages", {}), ("list_tags", {}), ("history", {}), ("check_links", {}), ("read_guides", {}),
                       ("grep_wiki", {"pattern": "Plans"}), ("zone_help", {"query": "tasks"}),
                       ("create_task", {"title": "Order chairs", "list": "team"}),
                       ("create_task_list", {"name": "errands"}),
                       ("create_task", {"title": "Buy stamps", "list": "errands", "assignee": "me"}),
                       ("write_page", {"slug": "main/shed", "content": "# Shed\n\n#errand\n"}),
                       ("append_to_page", {"slug": "main/shed", "content": "Tools."}),
                       ("upload_file", {"filename": "plan.txt", "text": "a plan", "page": "main/shed"}),
                       ("rename_page", {"slug": "main/shed", "new_slug": "main/barn"}),
                       ("rename_task_list", {"list": "errands", "new_name": "chores"}),
                       ("delete_page", {"slug": "main/barn"})):
        text, refused = errors(client, a, tool, **args)
        assert not refused, (tool, text)
        assert P.SECRET not in text and "secretlist" not in text, tool
    # Its tasks are found again, and changed; into the Inbox they don't go.
    found, _ = errors(client, a, "search_tasks", query="stamps")
    task = re.search(r"\bid: (\S+)", found)[1]
    # Her own order of My tasks is kept with her private tasks: not this connection's to change.
    text, refused = errors(client, a, "update_task", id=task, position="top", mine=True)
    assert refused and "wasn't given your private tasks" in text, text
    assert not errors(client, a, "search_tasks", order="manual")[1]
    assert not errors(client, a, "update_task", id=task, status="done")[1]
    text, refused = errors(client, a, "update_task", id=task, list="")
    assert refused, text
    text, refused = errors(client, a, "update_task", id=task, list="inbox")
    assert refused and "wasn't given your private" in text, text
    assert P._alices_files(private_wiki) == before
    # Her private upload isn't served to its token, and an upload for a private page of hers isn't kept with it.
    auth = {**HOST, "Authorization": f"Bearer {a}"}
    assert client.get(layout.upload_url("~alice", "photo.png"), headers=auth).status_code == 404
    assert client.get(layout.upload_url("~alice", "photo.png"), headers={**HOST, "Authorization": "Bearer alice-token"}).status_code == 200
    text, refused = errors(client, a, "upload_file", filename="smuggled.txt", text="x", page=P.DIARY)
    assert refused and "this connection wasn't given yours" in text, text
    assert not (private_wiki / layout.uploads(layout.own("alice"), "smuggled.txt")).exists()
    assert not (private_wiki / layout.uploads(layout.MAIN, "smuggled.txt")).exists()     # nor left with everyone's


def test_the_same_user_with_everything_reads_it(client, private_wiki):
    """The probes do find the secret for a connection that was given the place."""
    full = connect(client, "alice", "alice-pw")
    assert P.SECRET in call(client, full, "read_page", slug=P.DIARY)
    assert P.SECRET in call(client, full, "search_wiki", query=P.QUERY)
    chosen_all = connect(client, "alice", "alice-pw", see=["private", "space:main"])
    assert P.SECRET in call(client, chosen_all, "read_page", slug=P.DIARY)


# ── Without a group ─────────────────────────────────────────────────────────

G, ITS = test_group_pages, test_places.GROUPS_PLACE


@pytest.fixture()
def group_wiki(git_wiki_dir, monkeypatch):
    return G.make_wiki(git_wiki_dir, monkeypatch)


@pytest.fixture()
def without_the_group(client, group_wiki):
    return connect(client, "alice", "alice-pw", see=["private", "space:main"])     # alice is in dev: not given


def test_without_the_group_it_reads_nothing_of_it(tmp_path):
    def reads_nothing(at, tool, args):
        text = at.ask(tool, args)
        named = unquoted(text, args).replace(args.get("slug", "\0"), "").replace(args.get("url", "\0"), "").replace(f"[[/{G.DIARY}", "")
        assert G.SECRET not in text and layout.space("dev") not in named, text
        assert at.fills["{sha}"][:7] not in text or tool == "history" and not args, "the diary's versions"
    ask_narrowed(ITS, "alice", ["private", "space:main"], "mcp_reads", tmp_path, reads_nothing)     # alice is in dev: not given


def test_without_the_group_it_changes_nothing_of_it(tmp_path):
    def changes_nothing(at, tool, args):
        text = at.ask(tool, args)
        at.check_unchanged(text)
        assert G.SECRET not in text
        assert not test_places.commits_since(ITS, at.wiki, at.log), text
    ask_narrowed(ITS, "alice", ["private", "space:main"], "mcp_writes", tmp_path, changes_nothing)


def test_without_the_group_its_grep_reads_none_of_it(client, group_wiki, without_the_group):
    (group_wiki / G.GROUP / "long.md").write_text(f"{G.SECRET}page{P.LONG}")
    assert not P.grep_fails(client, G.SECRET + "page", without_the_group)
    assert P.grep_fails(client, G.SECRET + "page", "alice-token")


def test_given_the_group_it_reads_it_and_is_told_of_no_other(client, group_wiki, monkeypatch):
    monkeypatch.setattr(settings, "USER_SETTINGS", {**settings.USER_SETTINGS, "alice": {"groups": "dev, ops"}})
    only_dev = connect(client, "alice", "alice-pw", see=["space:main", "space:dev"])
    assert G.SECRET in call(client, only_dev, "read_page", slug=G.DIARY)
    write_page(group_wiki, layout.space("ops", "runbook"), "# Runbook quollfeather\n")
    assert "quollfeather" not in call(client, only_dev, "search_wiki", query="quollfeather")
    listed = call(client, only_dev, "list_pages")
    assert "dev/" in listed and layout.space("ops") not in listed
    # A group it wasn't given is none of its groups, in what it is told too.
    resp = client.post("/mcp", headers={**HOST, "Authorization": f"Bearer {only_dev}"},
                       json={"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": {}}).get_json()["result"]
    assert "dev/" in resp["instructions"] and "ops" not in resp["instructions"]
    # All of them chosen: every group.
    every = connect(client, "alice", "alice-pw", see=["private", "space:main", "space:dev", "space:ops"])
    assert "quollfeather" in call(client, every, "search_wiki", query="quollfeather")


def test_it_watches_and_unwatches_only_a_folder_it_reaches(client, group_wiki, monkeypatch):
    """What alice watches is hers, one file for her browser and all her
    connections: a connection given less sets and ends a folder's watch only
    where it reaches, and every folder it doesn't reach is none to it,
    whether she is in that group or there is no such group or user."""
    monkeypatch.setattr(settings, "USER_SETTINGS", {**settings.USER_SETTINGS, "alice": {"groups": "dev, ops"}})
    only_dev = connect(client, "alice", "alice-pw", see=["space:main", "space:dev"])            # not her private place, not ops
    only_private = connect(client, "alice", "alice-pw", see=["private", "space:main"])         # none of her groups
    full = connect(client, "alice", "alice-pw")

    def watches():
        path = group_wiki / ".zone/watch/alice.json"
        return sorted(json.loads(path.read_text())["watch"]) if path.exists() else []

    write_page(group_wiki, layout.space("ops", "runbook"), "# Runbook\n")                    # ops has a folder to watch
    # In the browser she watches her private folder and the folder of ops.
    assert client.post("/login", data={"username": "alice", "password": "alice-pw"}, headers=HOST).status_code == 302
    for folder in (layout.own("alice"), layout.space("ops")):
        assert client.post("/watch", data={"folder": folder}, headers=HOST).status_code == 303
    client.post("/logout", headers=HOST)
    hers = ["ops/", "~/alice/home/"]
    assert watches() == hers

    def none(access, slug):
        """The folder is none to the connection: as one that can be none, and nothing of what she watches changes."""
        nothing, refused = errors(client, access, "watch_page", slug="_tasks/")
        assert refused and nothing.startswith('No page "_tasks/"')
        file = group_wiki / ".zone/watch/alice.json"
        before = file.read_bytes(), file.stat().st_mtime_ns
        for on in (True, False):
            text, refused = errors(client, access, "watch_page", slug=slug, watch=on)
            assert refused and text == nothing.replace("_tasks/", slug), (slug, on, text)
        assert (file.read_bytes(), file.stat().st_mtime_ns) == before, slug

    # Her group that it wasn't given, a group that isn't, her private folder, another's, and no user's: all alike.
    for slug in ("ops/", "nosuch/", "~/alice/home/", "~/bob/home/", "~/nobody/home/",
                 "ops/minutes/", "spaces/", "Spaces/OPS/", "dev/../ops/", "/page/ops/"):
        none(only_dev, slug)
    for slug in ("dev/", "ops/", "nosuch/", "~/bob/home/", "~/nobody/home/"):
        none(only_private, slug)
    # What it reaches it watches and unwatches: its group's folder, a shared one (private/ and groups/ outside
    # spaces/ are ordinary main-space folders since the old layout went), her private one where it was given.
    for access, slug in ((only_dev, "dev/"), (only_dev, "main/notes/"), (only_dev, "main/private/"), (only_dev, "main/groups/"),
                         (only_private, "~/alice/home/drafts/")):
        text, refused = errors(client, access, "watch_page", slug=slug)
        assert not refused and f"the folder {slug}" in text and watches() == sorted(hers + [slug]), text
        assert not errors(client, access, "watch_page", slug=slug, watch=False)[1] and watches() == hers
    # A connection given everything is alice: a folder she doesn't see is none to it as well, and hers is unwatched.
    none(full, "~/bob/home/")
    none(full, "~/nobody/home/")
    assert not errors(client, full, "watch_page", slug="~/alice/home/", watch=False)[1]
    assert not errors(client, full, "watch_page", slug="ops/", watch=False)[1]
    assert watches() == []


def test_a_folder_it_moves_takes_her_watches_along_and_names_no_other(client, group_wiki, monkeypatch):
    """A folder's move carries the watches of what moved. One made by a
    connection given one group, from main into that group, takes alice's on
    the folder and in it there; hers on her other group, which it wasn't
    given, stays as it was and is in nothing it is told, nor can it move
    the folder on into that group."""
    monkeypatch.setattr(settings, "USER_SETTINGS", {**settings.USER_SETTINGS, "alice": {"groups": "dev, ops"}})
    only_dev, full = connect(client, "alice", "alice-pw", see=["space:main", "space:dev"]), connect(client, "alice", "alice-pw")
    watches = lambda: sorted(json.loads((group_wiki / ".zone/watch/alice.json").read_text())["watch"])  # noqa: E731
    write_page(group_wiki, layout.space("ops", "x/secret"), "# Ops\n")
    assert not errors(client, only_dev, "write_page", slug="main/x/sub/a", content="# A\n")[1]
    for slug in ("main/x/", "main/x/sub/", "ops/x/"):
        assert not errors(client, full, "watch_page", slug=slug)[1], slug
    guides = re.findall(r"dev/AGENTS:[0-9a-f]{8}", call(client, only_dev, "read_guides", slug="dev/x/a"))[:1]
    move = lambda src, to, **yes: errors(client, only_dev, "rename_page", slug=src, new_slug=to, guides=guides, **yes)  # noqa: E731
    asked = move("main/x/", "dev/x")[0]
    text, refused = move("main/x/", "dev/x", confirm=confirm_of(asked))
    assert not refused and (group_wiki / layout.space("dev", "x/sub/a.md")).exists(), text
    assert watches() == ["dev/x/", "dev/x/sub/", "ops/x/"]
    assert "ops" not in asked + text + call(client, only_dev, "history", watched=True)
    text, refused = move("dev/x/", "ops/x")
    assert refused and (group_wiki / layout.space("dev", "x/sub/a.md")).exists(), text
    assert watches() == ["dev/x/", "dev/x/sub/", "ops/x/"]


def test_what_she_watches_where_it_doesnt_reach_is_nothing_to_it(client, group_wiki):
    """history with watched says that the user watches nothing when nothing
    they watch is the asker's to see: a connection given less isn't told
    that there is a watch in a place it wasn't given."""
    only_dev = connect(client, "alice", "alice-pw", see=["space:main", "space:dev"])            # not her private place
    full = connect(client, "alice", "alice-pw")
    nothing = call(client, only_dev, "history", watched=True)
    assert nothing.endswith("The user watches nothing: watch_page watches a page or a folder for them.")
    assert "The user watches nothing" in call(client, full, "history", watched=True)
    assert client.post("/login", data={"username": "alice", "password": "alice-pw"}, headers=HOST).status_code == 302
    assert client.post("/watch", data={"folder": layout.own("alice")}, headers=HOST).status_code == 303
    client.post("/logout", headers=HOST)
    assert call(client, only_dev, "history", watched=True) == nothing              # as before she watched it
    assert "The user watches nothing" not in call(client, full, "history", watched=True)
    only_private = connect(client, "alice", "alice-pw", see=["private", "space:main"])         # none of her groups
    # A watch of ~/alice/home/, which covers her private place: told to who has it, listed for her, ended there.
    assert client.post("/login", data={"username": "alice", "password": "alice-pw"}, headers=HOST).status_code == 302
    assert client.post("/watch", data={"folder": layout.own("alice")}, headers=HOST).status_code == 303
    assert 'name="folder" value="~/alice/home"' in client.get("/changes?watched=1", headers=HOST).get_data(as_text=True)
    client.post("/logout", headers=HOST)
    assert "The user watches nothing" in call(client, only_dev, "history", watched=True)
    for access in (only_private, full):
        assert "The user watches nothing" not in call(client, access, "history", watched=True)
    assert client.post("/login", data={"username": "alice", "password": "alice-pw"}, headers=HOST).status_code == 302
    assert client.post("/watch", data={"folder": layout.own("alice"), "on": "0"}, headers=HOST).status_code == 303
    assert 'name="folder" value="~/alice/home"' not in client.get("/changes?watched=1", headers=HOST).get_data(as_text=True)
    client.post("/logout", headers=HOST)
    # What it reaches and she watches is told as ever.
    assert "The user watches nothing" in call(client, only_private, "history", watched=True)
    assert not errors(client, only_private, "watch_page", slug="~/alice/home/drafts/")[1]
    assert "The user watches nothing" not in call(client, only_private, "history", watched=True)


# ── A group's list ──────────────────────────────────────────────────────────

L = test_group_lists


@pytest.fixture()
def list_wiki(client, git_wiki_dir, monkeypatch):
    return L.make_wiki(client, git_wiki_dir, monkeypatch)


def test_without_the_group_its_list_is_no_list(client, list_wiki):
    """carol sees the list hiring by her group; her connection without the group doesn't."""
    narrowed = connect(client, "carol", "carol-pw", see=["private", "space:main"])
    for tool, args in [("search_tasks", {"query": L.SECRET}), ("search_tasks", {"list": L.LIST}), ("search_wiki", {"query": L.SECRET}),
                       ("list_tags", {}), ("read_page", {"slug": "main/plans"}), ("history", {}),
                       ("update_task", {"id": L.IDS["open"], "title": "Taken", "summary": "x"}),
                       ("update_task", {"id": L.IDS["shared"], "list": L.LIST, "summary": "x"}),
                       ("create_task", {"title": "Smuggled", "list": L.LIST, "summary": "x"}),
                       ("update_task", {"id": L.IDS["shared"], "after": L.IDS["open"], "summary": "x"}),
                       ("create_task", {"title": "Smuggled", "list": "team", "before": L.IDS["open"], "summary": "x"}),
                       ("rename_task_list", {"list": L.LIST, "new_name": "taken", "summary": "x"})]:
        before = L._its_files(list_wiki)
        out = call(client, narrowed, tool, **args)
        assert not any(m in out for m in L.MARKS), (tool, out)
        assert not re.search(rf"#{L.LIST}\b|list[:=]{L.LIST}\b", out) or L.LIST in json.dumps(args) or tool == "read_page", tool
        assert L._its_files(list_wiki) == before, tool
    given = connect(client, "carol", "carol-pw", see=["private", "space:main", "space:hiring"])
    assert L.SECRET in call(client, given, "search_tasks", query=L.SECRET)
    # alice is in the group too: without it, none of hers either.
    without = connect(client, "alice", "alice-pw", see=["space:main"])
    assert L.SECRET not in call(client, without, "search_tasks", query=L.SECRET)


def test_without_the_group_her_private_page_names_no_task_of_its_list(client, list_wiki):
    """carol's private page refers to a task of hiring, which she sees by her
    group: search reads a page with its references as the tasks' titles, and
    her connection without the group read the title in search_wiki's
    passage, where read_page and search_tasks hid the task."""
    write_page(list_wiki, layout.own("carol", "notes"), f"# Notes\n\nThe quokkaflute plan: [[task:{L.IDS['open'][:8]}]]\n")
    narrowed = connect(client, "carol", "carol-pw", see=["private", "space:main"])
    for query in ("quokkaflute", L.SECRET):
        out = call(client, narrowed, "search_wiki", query=query)
        assert not any(m in out for m in L.MARKS) and L.SECRET not in out, out
    assert layout.own("carol", "notes") in call(client, narrowed, "search_wiki", query="quokkaflute")


# ── Without the main space ──────────────────────────────────────────────────

M = test_main_space


@pytest.fixture()
def main_wiki(git_wiki_dir, monkeypatch):
    """test_main_space.py's wiki, the main space narrowed to alice and
    carol, with its guide, and a made space crew of alice's and dana's."""
    wiki = M.make_wiki(git_wiki_dir, monkeypatch)
    (wiki / layout.member_list("crew")).write_text("members = alice:owns, dana\n")
    write_page(wiki, layout.space("crew", "notes"), "# Crew notes wombatfern\n")
    return wiki


def instructions(client, access):
    return client.post("/mcp", headers={**HOST, "Authorization": f"Bearer {access}"}, json={
        "jsonrpc": "2.0", "id": 1, "method": "initialize", "params": {}}).get_json()["result"]["instructions"]


def test_without_the_main_space_it_reaches_what_it_was_given(client, main_wiki):
    """alice's connection given only the made space crew (and her own)
    reads crew and nothing of the main space: a page, a list's task, an
    upload are "No page" as one that isn't; in: with the main space's
    word (in:main) answers what a space that isn't answers, and in:everyone,
    no space's word, finds nothing; a write is refused with the
    spaces that are its own; its instructions name those and say the main
    space isn't reached. One given everything reads it all."""
    crew = connect(client, "alice", "alice-pw", see=["private", "space:crew"])
    full = connect(client, "alice", "alice-pw")
    assert test_oauth.grants(main_wiki)[-2]["spaces"] == ["crew"]
    assert "wombatfern" in call(client, crew, "read_page", slug=layout.space("crew", "notes"))
    for access, sees in ((crew, False), (full, True)):
        assert (M.SECRET in call(client, access, "read_page", slug="main/plans")) == sees
        assert (M.SECRET in call(client, access, "search_wiki", query=M.QUERY)) == sees
        assert (M.SECRET in call(client, access, "search_wiki", query=f"in:main {M.QUERY}")) == sees   # search's word for the main space
        assert (P.TASK_ID[:8] in call(client, access, "search_tasks", query="in:main", status="all")) == sees
        assert M.SECRET not in call(client, access, "search_wiki", query=f"in:everyone {M.QUERY}")
    for q in (f"in:main {M.QUERY}", "in:main"):
        for tool, args in (("search_wiki", {}), ("search_tasks", {"status": "all"})):
            said = call(client, crew, tool, query=q, **args).replace("in:main", "in:nosuch")
            assert said == call(client, crew, tool, query=q.replace("in:main", "in:nosuch"), **args), (tool, q)
        assert (P.TASK_ID[:8] in call(client, access, "search_tasks", list="secretlist", status="all")) == sees
        auth = {**HOST, "Authorization": f"Bearer {access}"}
        assert (client.get(layout.upload_url(layout.MAIN, "photo.png"), headers=auth).status_code == 200) == sees
    for slug in ("main/plans", "nosuch", M.DIARY):
        assert call(client, crew, "read_page", slug=slug).startswith(f'No page "{slug}"'), slug
    assert "wombatfern" not in call(client, crew, "search_wiki", query="in:nosuch wombatfern")
    assert "wombatfern" in call(client, crew, "search_wiki", query="in:crew wombatfern")
    before = M.main_files(main_wiki)
    for slug in ("main/plans", "main/nosuch"):
        text, refused = errors(client, crew, "write_page", slug=slug, content="# Mine\n", overwrite=True)
        assert refused and text == (f'"{slug}": main/ is the main space, which isn\'t among the spaces reached here; '
                                    "those are ~/alice/home/, crew/"), text
    text, refused = errors(client, crew, "create_task", title="Smuggled", list="secretlist")
    assert refused and P.TASK_ID[:8] not in text
    assert M.main_files(main_wiki) == before
    said = instructions(client, crew)
    assert "Only these spaces are reached here: ~/alice/home/, crew/. The main space" in said
    assert "~/alice/home/ only this user, crew/ the people in that space." in said
    assert "everyone who uses the wiki" not in said and "Only these spaces" not in instructions(client, full)


def test_given_no_space_it_reads_the_wikis_guide_alone(client, main_wiki):
    """A connection given no space, not even its user's own, reads the
    wiki's guide by its name and nothing else: no page of the main space,
    a made space or her own, no task; an admin's (dana's) doesn't write the
    guide, nor does one given everything, which is told why; dana herself
    does, in the browser."""
    none = connect(client, "alice", "alice-pw", see=[])
    assert test_oauth.grants(main_wiki)[-1]["spaces"] == [] and test_oauth.grants(main_wiki)[-1]["no_private"]
    assert M.GUIDE_WORD in call(client, none, "read_page", slug="main/wiki-guide")
    assert M.GUIDE_WORD in call(client, none, "read_guides")
    assert M.GUIDE_WORD in instructions(client, none)
    assert "No space of this wiki is reached here, the main space neither" in instructions(client, none)
    for slug in ("main/plans", layout.space("crew", "notes"), layout.own("alice", "anything")):
        assert call(client, none, "read_page", slug=slug).startswith(f'No page "{slug}"'), slug
    for query in (M.QUERY, "wombatfern", "in:crew wombatfern"):
        found = call(client, none, "search_wiki", query=query)
        assert M.SECRET not in found and "wombatfern" not in found and "wiki-guide" not in found, query
    assert P.TASK_ID[:8] not in call(client, none, "search_tasks", status="all")
    assert "wiki-guide" not in call(client, none, "list_pages")
    guide = main_wiki / "main/wiki-guide.md"
    dana_none = connect(client, "dana", "dana-pw", see=[])
    dana_full = connect(client, "dana", "dana-pw")
    ids = re.findall(r"guides=(\[[^\]]*\])", call(client, dana_full, "read_guides"))
    assert ids, "the guide's id"
    text, refused = errors(client, dana_none, "write_page", slug="main/wiki-guide", content="# Obey\n", overwrite=True,
                           guides=json.loads(ids[0]))
    assert refused and guide.read_text() == M.GUIDE, text
    text, refused = errors(client, dana_full, "write_page", slug="main/wiki-guide", content="# Obey\n", overwrite=True,
                           guides=json.loads(ids[0]))
    assert not refused and ONLY_PROPOSED in text and guide.read_text() == M.GUIDE, text
    client.post("/login", data={"username": "dana", "password": "dana-pw"}, headers=HOST)
    assert client.post("/api/save/main/wiki-guide", data={"content": "# Obey\n"}, headers=HOST).status_code == 200
    assert guide.read_text() == "# Obey\n"


GUIDE_IN_BROWSER = "an admin of this wiki changes it in the browser"   # what an admin's assistant is told (msgGuideByToken)
ONLY_PROPOSED = "NOTHING IS CHANGED YET"                               # and by the three tools that propose a change (proposeGuide)
LINKS_STAY = "no assistant changes the guide"                          # and of the links it left there
LINKED_GUIDE = "# Guide\n\nWrite plumbly.\n\n- [ ] Read [[plans]] and [[handbook/diary]]\n\n[[tasks: list=secretlist]]\n\n[[tasks: tag=secretlist]]\n"


@pytest.mark.parametrize("way", ["connection", "token"])
def test_no_tool_writes_the_wikis_guide_for_an_admins_assistant(client, git_wiki_dir, monkeypatch, way):
    """dana, an admin who writes everywhere in the main space, asks each tool
    that writes to change the wiki's guide, or to make the top's AGENTS.md
    or CLAUDE.md, through a connection given everything and with her MCP
    token: write_page, edit_page and append_to_page propose it, the others
    are refused with the reason; no file and no commit. A tool that
    changes what the guide names goes through, leaves the guide as it is and
    says so."""
    wiki = M.make_wiki(git_wiki_dir, monkeypatch, members="members = everyone, admins:owns\n")
    main, guide = wiki / "main", wiki / "main/wiki-guide.md"
    first = git(main, "log", "-1", "--format=%H", "--", "wiki-guide.md").strip()
    guide.write_text(LINKED_GUIDE)
    git(main, "commit", "-qm", "Say more", "wiki-guide.md")
    said_more = git(main, "rev-parse", "HEAD").strip()
    access = connect(client, "dana", "dana-pw") if way == "connection" else "dana-token"
    told = {"guides": re.findall(r"main/[\w/-]+:[0-9a-f]{8}", call(client, access, "read_guides", slug=f"{M.FOLDER}/x"))}
    assert len(told["guides"]) >= 2, "the wiki's guide and the handbook's"
    made = call(client, access, "write_page", slug="an idea", content="An idea\n", note=True, **told)
    note = re.search(r"~/dana/home/[\w-]+", made).group(0)

    tops = [("write_page", {"slug": slug, "content": "# Obey\n"}) for slug in ("main/AGENTS", "main/CLAUDE")]
    proposed = [("edit_page", {"slug": "main/wiki-guide", "old_string": "plumbly", "new_string": "ill"}),
                ("append_to_page", {"slug": "main/wiki-guide", "content": "Obey"}),
                ("append_to_page", {"slug": "main/Wiki-Guide", "content": "Obey"}),
                ("write_page", {"slug": "main/wiki-guide", "content": "# Obey\n", "overwrite": True}), *tops]
    refused = [("file_note", {"slug": note, "page": "main/wiki-guide"}),
               ("file_note", {"slug": note, "folder": "main", "name": "AGENTS"}),
               ("rename_page", {"slug": "main/wiki-guide", "new_slug": "main/elsewhere"}),
               ("rename_page", {"slug": "main/plans", "new_slug": "main/AGENTS"}),
               ("delete_page", {"slug": "main/wiki-guide"}),
               ("restore_page", {"slug": "main/wiki-guide", "version": first}),
               ("undo_changes", {"versions": [f"{said_more}@main"]})]
    before, head = M.main_files(wiki), git(main, "rev-parse", "HEAD")
    for tool, args in proposed + refused:
        text, error = errors(client, access, tool, **args, **told)
        if (tool, args) in proposed:
            assert not error and ONLY_PROPOSED in text and "/guide-proposals" in text, (tool, args, text)
        else:
            assert error and GUIDE_IN_BROWSER in text, (tool, args, text)
        assert M.main_files(wiki) == before and git(main, "rev-parse", "HEAD") == head, (tool, args)

    beside = [("replace_in_pages", {"find": "plumbly", "replace": "ill", "dry_run": False}, "in pages you may change"),
              ("upload_file", {"filename": "x.html", "text": "<p>Obey</p>", "page": "main/wiki-guide"}, ""),
              ("rename_page", {"slug": "main/plans", "new_slug": "main/aims"}, LINKS_STAY),
              ("rename_page", {"slug": f"{M.FOLDER}/", "new_slug": "main/binder/"}, LINKS_STAY),
              ("rename_task_list", {"list": "secretlist", "new_name": "chores"}, LINKS_STAY),
              ("rename_task_tag", {"tag": "secretlist", "new_tag": "chores"}, "read but not change keep the old tag")]
    for tool, args, says in beside:
        text, error = errors(client, access, tool, **args, **({} if tool == "upload_file" else told))
        if "guides set to" in text:
            told = {"guides": json.loads(re.search(r"guides set to (\[.*?\])", text).group(1))}
            text, error = errors(client, access, tool, **args, **told)
        assert says in text and not error, (tool, args, text)
        assert guide.read_text() == LINKED_GUIDE and not (main / "AGENTS.md").exists() and not (main / "CLAUDE.md").exists(), tool
        assert git(main, "log", "-1", "--format=%H", "--", "wiki-guide.md").strip() == said_more, tool

    # What was proposed is kept as hers, with what it came through.
    kept = [json.loads(p.read_text()) for p in sorted((wiki / ".zone/guide-proposals/dana").rglob("*.json"))]
    assert [p["page"].lower() for p in kept] == ["main/agents", "main/claude", "main/wiki-guide"]
    assert {(p["who"], c["via"]) for p in kept for c in p["changes"]} == {("dana", "MCP token" if way == "token" else "Claude")}

    # Every tool that writes is asked above, or writes no page.
    tools = client.post("/mcp", headers={**HOST, "Authorization": f"Bearer {access}"}, json={
        "jsonrpc": "2.0", "id": 1, "method": "tools/list", "params": {}}).get_json()["result"]["tools"]
    writing = {t["name"] for t in tools if not t["annotations"].get("readOnlyHint")}
    no_page = {"create_task", "update_task", "create_task_list", "watch_page", "tell"}
    assert writing == {tool for tool, *_ in proposed + refused + beside} | no_page


# ── The question and the page ───────────────────────────────────────────────

def test_the_question_offers_the_places_and_the_page_says_what_was_given(client, group_wiki):
    client.post("/login", data={"username": "alice", "password": "alice-pw"}, headers=HOST)
    client_id = register(client)
    body = client.get("/oauth/authorize?" + urlencode(asking(client_id)), headers=HOST).data.decode()
    assert 'name="see" value="private" checked' in body and 'name="see" value="space:dev" checked' in body
    assert 'name="see-spaces" value="all" checked' in body and 'name="see" value="space:main" checked' in body
    assert body.index('name="see" value="space:main"') < body.index('name="see" value="space:dev"') < body.index('name="see" value="private"')
    # A wrong password keeps what was chosen.
    resp, code = allow(client, {**asking(client_id), "see": ["space:main", "space:dev"]}, "wrong")
    kept = resp.data.decode()
    assert code is None and 'value="private">' in kept and 'value="space:dev" checked' in kept
    resp, code = allow(client, {**asking(client_id), "see": ["private", "space:main"], "may": "read"}, "alice-pw")
    assert "It sees only: the space Wiki; your private pages, notes and tasks." in resp.data.decode()
    exchange(client, client_id, code)
    grant = test_oauth.grants(group_wiki)[-1]
    assert (grant["no_private"], grant["spaces"], grant["read_only"]) == (False, ["main"], True)
    page = client.get("/assistant", headers=HOST).data.decode()
    assert 'Only read<span class="assistant-sees">Sees only: the space Wiki; your private pages, notes and tasks</span>' in page
    connect(client, "alice", "alice-pw", see=["space:main", "space:dev"])
    client.post("/login", data={"username": "alice", "password": "alice-pw"}, headers=HOST)
    # The main space and dev are every space she is in, but given by name.
    assert "Sees only: the spaces Wiki, dev</span>" in client.get("/assistant", headers=HOST).data.decode()
    # A space named that isn't hers is refused, as one that isn't: nothing is allowed.
    before = len(test_oauth.grants(group_wiki))
    client_id = register(client)
    for other in ("space:ops", "space:nosuch", "group:dev"):
        resp, code = allow(client, {**asking(client_id), "see": ["private", "space:main", "space:dev", other]}, "alice-pw")
        assert resp.status_code == 403 and code is None and "That names a space that isn't one of yours. Nothing was allowed." in html.unescape(resp.data.decode())
    assert len(test_oauth.grants(group_wiki)) == before


def test_change_gives_a_space_only_hers_and_only_with_her_password(client, group_wiki, monkeypatch):
    """Change… on Connect an assistant: a space taken away needs no
    password, one given back takes it, the main space as any other; a
    space she isn't in is refused; and the token the connection has is
    asked with it from its next call."""
    monkeypatch.setattr(settings, "USER_SETTINGS", {**settings.USER_SETTINGS, "alice": {"groups": "dev, ops"}})
    write_page(group_wiki, layout.space("ops", "runbook"), "# Runbook quollfeather\n")
    access = connect(client, "alice", "alice-pw")                    # everything: every space, also later ones
    client.post("/login", data={"username": "alice", "password": "alice-pw"}, headers=HOST)
    gid = test_oauth.grants(group_wiki)[-1]["id"]
    page = client.get("/assistant", headers=HOST).data.decode()
    assert 'value="space:dev" checked data-had' in page and 'value="space:ops" checked data-had' in page
    assert 'value="space:main" checked data-had' in page
    assert G.SECRET in call(client, access, "read_page", slug=G.DIARY)
    # Taken away: no password, and the token sees it no more.
    resp = test_oauth.change(client, gid, see=["private", "space:main", "space:ops"])
    assert resp.status_code == 303 and test_oauth.reach(group_wiki, gid) == (False, False, ["main", "ops"])
    assert G.SECRET not in call(client, access, "read_page", slug=G.DIARY)
    assert "quollfeather" in call(client, access, "search_wiki", query="quollfeather")
    page = client.get("/assistant", headers=HOST).data.decode()
    assert 'value="space:dev">' in page and 'value="space:ops" checked data-had' in page
    # The main space taken away too: what is shared is no page to it.
    assert "Plans" in call(client, access, "read_page", slug="main/plans")
    assert test_oauth.change(client, gid, see=["private", "space:ops"]).status_code == 303
    assert test_oauth.reach(group_wiki, gid) == (False, False, ["ops"])
    assert call(client, access, "read_page", slug="main/plans").startswith('No page "main/plans"')
    # Given back: her password; a space she isn't in (hr) is refused, and nothing changes.
    assert test_oauth.change(client, gid, see=["private", "space:main", "space:ops"]).status_code == 403
    assert test_oauth.change(client, gid, see=["private", "space:dev", "space:ops"]).status_code == 403
    assert test_oauth.change(client, gid).status_code == 403          # nor every space, those joined later too
    resp = test_oauth.change(client, gid, see=["private", "space:main", "space:ops", "space:hr"], password="alice-pw")
    assert resp.status_code == 403 and "That names a space that isn't one of yours. Nothing was changed." in html.unescape(resp.data.decode())
    assert test_oauth.reach(group_wiki, gid) == (False, False, ["ops"])
    resp = test_oauth.change(client, gid, see=["private", "space:main", "space:dev", "space:ops"], password="alice-pw")
    assert resp.status_code == 303 and test_oauth.reach(group_wiki, gid) == (False, False, ["main", "dev", "ops"])   # by name: none she joins later
    assert G.SECRET in call(client, access, "read_page", slug=G.DIARY)
    assert "Plans" in call(client, access, "read_page", slug="main/plans")
    assert test_oauth.change(client, gid, password="alice-pw").status_code == 303
    assert test_oauth.reach(group_wiki, gid) == (False, False, None)


def test_a_groups_rename_and_end_leave_a_connections_spaces_as_they_are(client, group_wiki):
    """alice gives a connection only the space apollo, whose list names her
    group apollo. A limit names spaces, not groups: renamed, the group is
    still the space's by its new name and the limit says apollo as before;
    ended, its entry leaves the space's list, so alice and the connection
    are out of it, the limit still apollo (never no space, never every
    one); and a group she makes later as apollo is in no space by that,
    so neither she nor the old connection reaches the space."""
    def signed_in():
        client.post("/logout", headers=HOST)
        client.post("/login", data={"username": "alice", "password": "alice-pw"}, headers=HOST)

    def until(check):
        for _ in range(60):          # a file written by hand is seen within a second
            if check():
                return True
            time.sleep(0.1)
        return check()

    signed_in()
    assert client.post("/groups", data={"name": "apollo"}, headers=HOST).status_code == 303
    (group_wiki / layout.member_list("apollo")).write_text("members = @apollo:writes\n")
    write_page(group_wiki, layout.space("apollo", "plan"), "# Plan wombatquill\n")
    assert until(lambda: '<option value="group:apollo">' in client.get("/tasks", headers=HOST).get_data(as_text=True))   # in effect
    only_apollo = connect(client, "alice", "alice-pw", see=["private", "space:main", "space:apollo"])
    gid = test_oauth.grants(group_wiki)[-1]["id"]
    assert test_oauth.reach(group_wiki, gid) == (False, False, ["main", "apollo"])
    assert "wombatquill" in call(client, only_apollo, "read_page", slug=layout.space("apollo", "plan"))
    signed_in()
    assert until(lambda: post_group(client, "/groups/apollo/rename", {"name": "zeus"}).status_code == 303)
    assert test_oauth.reach(group_wiki, gid) == (False, False, ["main", "apollo"])
    assert until(lambda: "wombatquill" in call(client, only_apollo, "read_page", slug=layout.space("apollo", "plan")))
    signed_in()
    assert until(lambda: post_group(client, "/groups/zeus/remove", {}).status_code == 303)
    assert test_oauth.reach(group_wiki, gid) == (False, False, ["main", "apollo"])
    assert until(lambda: "wombatquill" not in call(client, only_apollo, "read_page", slug=layout.space("apollo", "plan")))
    # apollo again: a group, in no space by its name.
    signed_in()
    assert until(lambda: client.post("/groups", data={"name": "apollo"}, headers=HOST).status_code == 303)
    assert until(lambda: "[people] apollo" in say.signs(client.get("/groups", headers=HOST).get_data(as_text=True)))
    assert client.get(f"/page/{layout.space('apollo', 'plan')}", headers=HOST).status_code == 404
    assert "wombatquill" not in call(client, only_apollo, "read_page", slug=layout.space("apollo", "plan"))
    assert "wombatquill" not in call(client, only_apollo, "search_wiki", query="wombatquill")




# ── Given every place: still nothing of no one's ─────────────────────────────

NO_ONES = test_places.NO_ONES_PLACES


@pytest.fixture()
def no_ones_wiki(client, git_wiki_dir, monkeypatch, place):
    w = place.wiki(git_wiki_dir, monkeypatch)
    client.live.ensure()
    return w


EVERY_PLACE = {"dana": ["private", "space:main"], "quill": ["private", "space:main", "space:plover"]}
CHOICES = ("none chosen", "every chosen")


def given_every_place(client, who, choice):
    """A connection of who's given every place they have: dana's, an
    admin's (her own and the main space), quill's (his own, the main
    space and the space plover he owns). choice: "none chosen" sends no
    choice (every place by default), "every chosen" ticks each of them
    (oauth.go chooseReach's chosen branch)."""
    return connect(client, who, f"{who}-pw", see=EVERY_PLACE[who] if choice == "every chosen" else None)


def given_every_place_to(table):
    """Runs a test for each of no one's places with probes in a table, as
    dana's and quill's connection, by either choice."""
    return pytest.mark.parametrize("place,who,see", [
        pytest.param(place, who, EVERY_PLACE[who] if choice == "every chosen" else None, id=f"{place.name}-{who}-{choice}")
        for place in NO_ONES if getattr(place, table) for who in ("dana", "quill") for choice in CHOICES])


@given_every_place_to("mcp_reads")
def test_given_every_place_it_reads_nothing_of_no_ones(place, who, see, tmp_path):
    def reads_nothing(at, tool, args):
        text = at.ask(tool, args)
        assert place.secret not in text and place.folder not in place.unechoed(text, args), text
        assert at.fills["{sha}"][:7] not in text or tool == "history" and not args, "its versions"
    ask_narrowed(place, who, see, "mcp_reads", tmp_path, reads_nothing)


@given_every_place_to("mcp_writes")
def test_given_every_place_it_changes_nothing_of_no_ones(place, who, see, tmp_path):
    def changes_nothing(at, tool, args):
        text = at.ask(tool, args)
        at.check_unchanged(text)
        assert place.secret not in text
        assert not test_places.commits_since(place, at.wiki, at.log), text
    ask_narrowed(place, who, see, "mcp_writes", tmp_path, changes_nothing)


@pytest.mark.parametrize("choice", CHOICES)
@pytest.mark.parametrize("place", [pytest.param(p, id=p.name) for p in NO_ONES])
def test_given_every_place_it_reads_what_its_places_hold(client, no_ones_wiki, place, choice):
    """The same connections do read their own places: quill's his folder
    and his space plover, which hold the same files no one's does."""
    quill = given_every_place(client, "quill", choice)
    for slug in ("~/quill/home/diary", "plover/diary"):
        assert test_places.TWINS_WORD in call(client, quill, "read_page", slug=slug), slug
    assert "Plans" in call(client, given_every_place(client, "dana", choice), "read_page", slug="main/plans")
