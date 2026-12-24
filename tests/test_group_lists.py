"""A group's lists (docs/spec/tasks.md): a shared list can be a group's,
kept in the group's folder (spaces/<group>/_tasks/) as its pages are. The
group's members see it, change its tasks and are who its tasks are given
to; to anyone else it is no list, as another user's private list: no pill,
no task in any view, count, search, history or assistant's answer. An admin
is none by being admin.

alice and carol are in the group hiring, whose list hiring alice made; bob
is an editor and dana an admin, neither of them in the group."""

import html
import io
import json
import re
import subprocess
import time
from urllib.parse import quote, unquote_plus

import pytest

from tests import layout
from tests import said as say
from tests import settings
from tests.conftest import HOST, batch_yes, form_yes, put_yes, write_page
from tests.test_config import until
from tests.test_roles import DEFAULT_TABS, TABS

USERS = {name: (f"{name}-pw", f"{name}-token") for name in ("alice", "bob", "carol", "dana")}
SECRET = "zebrafinch"          # a word only the list's tasks have
MARKS = ("Offer for the", "Interview the", "Call the", "About the")   # what its tasks and comment say
LIST = "hiring"
REF = f"hiring/{LIST}"         # its address: the space's list is named with its space
LABEL = f"hiring / {LIST}"     # as the Tasks page shows it: with its space's title (its name)
FOLDER = layout.list_dir(layout.space("hiring"), LIST)     # the list's folder, in the group's


def sign_in(client, name):
    client.post("/logout", headers=HOST)
    assert client.post("/login", data={"username": name, "password": USERS[name][0]}, headers=HOST).status_code == 302
    return client


def mcp(client, who, tool, **args):
    resp = client.post("/mcp", headers={**HOST, "Authorization": f"Bearer {USERS[who][1]}"}, json={
        "jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": tool, "arguments": args}})
    return "".join(c["text"] for c in resp.get_json()["result"]["content"])


def git(wiki, *args, space=layout.space("hiring")):
    """git's output, run in the space's repository (the group hiring's by default)."""
    return subprocess.run(["git", *args], cwd=wiki / space, capture_output=True, text=True, check=True, env=settings.GIT_ENV).stdout


def inside(space, rel):
    """rel (a wiki rel) as the space's own repository names it."""
    return rel.removeprefix(space + "/")


IDS: dict[str, str] = {}


def make_wiki(client, git_wiki_dir, monkeypatch):
    """The group hiring's list hiring, with an open task (commented), a
    closed one and one assigned to carol; the list team for everyone."""
    monkeypatch.setattr(settings, "USERS", dict(USERS))
    monkeypatch.setattr(settings, "USER_SETTINGS", {"dana": {"role": "admin"}, "alice": {"groups": "hiring"}, "carol": {"groups": "hiring"}})
    sign_in(client, "alice")
    assert client.post("/tasks/new-list", data={"name": "team"}, headers=HOST).status_code == 302
    resp = client.post("/tasks/new-list", data={"name": LIST, "for": "group:hiring"}, headers=HOST)
    assert resp.headers["Location"] == f"/tasks?list={REF}"
    new = lambda **f: client.post("/api/tasks", json={"list": REF, **f}, headers=HOST)
    open_ = new(title=f"Offer for the {SECRET}", tags=["offers"]).get_json()
    assert open_["private"] is False and open_["list"] == REF
    client.post(f"/api/tasks/{open_['id']}/comments", json={"text": f"About the {SECRET}"}, headers=HOST)
    done = new(title=f"Interview the {SECRET}").get_json()
    client.put(f"/api/tasks/{done['id']}", json={"completed": True}, headers=HOST)
    hers = new(title=f"Call the {SECRET}", assignee="carol", due_date="2020-01-01").get_json()
    shared = client.post("/api/tasks", json={"title": "Order chairs", "list": "team"}, headers=HOST).get_json()
    IDS.update(open=open_["id"], done=done["id"], hers=hers["id"], shared=shared["id"])
    write_page(git_wiki_dir, layout.page(layout.MAIN, "plans"), f"# Plans\n\n[[task:{open_['id'][:8]}]]\n\n[[tasks: list={REF}]]\n")
    git(git_wiki_dir, "add", "-A", space=layout.MAIN)
    git(git_wiki_dir, "commit", "-qm", "Plans", space=layout.MAIN)
    return git_wiki_dir


@pytest.fixture()
def wiki(client, git_wiki_dir, monkeypatch):
    return make_wiki(client, git_wiki_dir, monkeypatch)


def test_a_list_named_outside_ascii_is_named_to_no_one_else(client, wiki):
    """git quotes a folder's name with a letter outside ASCII where it lists
    files without -z; read as a path, the quoted name of such a list's folder
    named no list, and Changes showed it to everyone."""
    sign_in(client, "alice")
    assert client.post("/tasks/new-list", data={"name": "gehälter", "for": "group:hiring"}, headers=HOST).status_code == 302
    assert client.post("/api/tasks", json={"list": "hiring/gehälter", "title": "Raise"}, headers=HOST).status_code == 201
    for who in ("bob", "dana"):
        sign_in(client, who)
        for text in (client.get("/changes", headers=HOST).get_data(as_text=True), mcp(client, who, "history")):
            assert "geh" not in text


def test_it_is_kept_in_the_groups_folder(wiki):
    assert LIST not in (wiki / layout.lists_file()).read_text()
    assert {"name": LIST, "owners": ["alice"], "tabs": DEFAULT_TABS} in json.loads((wiki / layout.lists_file(layout.space("hiring"))).read_text())["lists"]
    assert SECRET in (wiki / layout.tasks_file(layout.space("hiring"), LIST)).read_text() and SECRET in (wiki / layout.closed_file(layout.space("hiring"), list=LIST)).read_text()
    assert not (wiki / layout.list_dir(layout.MAIN, LIST)).exists()


@pytest.mark.parametrize("member", ["alice", "carol"])
def test_its_members_see_it(client, wiki, member):
    sign_in(client, member)
    page = client.get(f"/tasks?list={REF}", headers=HOST).get_data(as_text=True)
    assert f"<h1>List: {LIST}" in page and say.group_list("hiring", tasks=False) in page and "(alice, carol)" in page
    # A pill of who made it (pinned for them), under More for the others.
    row = client.get("/tasks", headers=HOST).get_data(as_text=True)
    assert (f'class="tasks-place tasks-place-pinned" data-place="list:{REF}"' if member == "alice" else f'class="lists-more-item" data-list="{LABEL}"') in row
    titles = [t["title"] for t in client.get("/api/tasks", headers=HOST).get_json()]
    assert f"Offer for the {SECRET}" in titles and "Order chairs" in titles
    assert SECRET in client.get("/search", query_string={"q": SECRET}, headers=HOST).get_data(as_text=True)
    assert SECRET in mcp(client, member, "search_tasks", query=SECRET)
    # Carol has a task of it: it is in her My tasks, and counted.
    if member == "carol":
        mine = client.get("/api/tasks", query_string={"list": "mine"}, headers=HOST).get_json()
        assert [t["title"] for t in mine] == [f"Call the {SECRET}"]
        assert client.get("/api/tasks/due-count", headers=HOST).get_json()["count"] == 1


READS = [
    ("GET", "/tasks", {}),
    ("GET", "/tasks", {"query_string": {"list": REF}}),
    ("GET", "/tasks", {"query_string": {"list": "mine"}}),
    ("GET", "/tasks", {"query_string": {"tag": "offers"}}),
    ("GET", "/tasks", {"query_string": {"task": "{open}"}}),
    ("GET", "/api/tasks", {}),
    ("GET", "/api/tasks", {"query_string": {"list": REF}}),
    ("GET", "/api/tasks", {"query_string": {"list": "mine"}}),
    ("GET", "/api/tasks/closed", {}),
    ("GET", "/api/tasks/closed", {"query_string": {"list": REF}}),
    ("GET", "/api/tasks/closed-count", {}),
    ("GET", "/api/tasks/closed-count", {"query_string": {"list": REF}}),
    ("GET", "/api/tasks/closed-years", {}),
    ("GET", "/api/tasks/due-count", {}),
    ("GET", "/api/tasks/due-count", {"query_string": {"places": "1"}}),
    ("GET", "/api/tasks/export", {}),
    ("GET", "/api/tasks/export", {"query_string": {"list": REF}}),
    ("GET", "/api/tasks/headless", {}),
    ("GET", "/api/tasks/{open}/card", {}),
    ("GET", "/api/tasks/{done}/card", {}),
    ("GET", "/api/tasks/assignable", {}),
    ("GET", "/search", {"query_string": {"q": SECRET}}),
    ("GET", "/api/search", {"query_string": {"q": SECRET}}),
    ("GET", "/page/main/plans", {}),                    # a [[task:…]] of the list, and an embed of it
    ("GET", "/edit/main/plans", {}),
    ("GET", "/page/main/index", {}),
    ("GET", "/uncommitted", {}),
    ("GET", "/api/uncommitted", {}),
    ("GET", "/history/main/plans", {}),
    ("GET", "/changes", {}),
    ("POST", "/api/preview", {"data": "[[task:{open8}]] [[task:{done}]] [[tasks: list=" + REF + "]]"}),
    ("POST", "/api/render-notes", {"json": {"notes": ["[[task:{open8}]]"], "comments": ["[[task:{done}]]"]}}),
]


def fill(value):
    if isinstance(value, str):
        return value.replace("{open8}", IDS["open"][:8]).replace("{open}", IDS["open"]).replace("{done}", IDS["done"])
    if isinstance(value, dict):
        return {k: fill(v) for k, v in value.items()}
    if isinstance(value, list):
        return [fill(v) for v in value]
    return value


@pytest.mark.parametrize("who", ["bob", "dana"])
@pytest.mark.parametrize("method,path,kwargs", [pytest.param(*r, id=f"{r[0]} {r[1]} {i}") for i, r in enumerate(READS)])
def test_anyone_else_reads_nothing_of_it(client, wiki, who, method, path, kwargs):
    # dana is an admin: none of its members by that.
    sign_in(client, who)
    resp = client.open(fill(path), method=method, headers=HOST, **fill(kwargs))
    body = resp.get_data(as_text=True)
    asked = json.dumps(fill(kwargs))
    assert not any(m in body for m in MARKS), "a task of the list"
    assert SECRET not in body or SECRET in asked
    for id in (IDS["open"], IDS["done"], IDS["hers"]):
        assert id not in body or id in asked, "a task's id"
    # (The page plans names the list in its own text, which is everyone's.)
    assert not re.search(rf'(list[:=]|#|"list": "){LIST}\b', body) or LIST in asked or "plans" in path, "the list's name"
    assert "Order chairs" in client.get("/api/tasks", headers=HOST).get_data(as_text=True)   # what is everyone's is there


@pytest.mark.parametrize("who", ["bob", "dana"])
def test_anyone_elses_counts_and_views_leave_it_out(client, wiki, who):
    sign_in(client, who)
    assert client.get("/api/tasks/closed-count", headers=HOST).get_json()["count"] == 0
    assert client.get("/api/tasks/due-count", headers=HOST).get_json()["count"] == 0
    # Its address says what it says of a name no list has, word for word.
    page = client.get(f"/tasks?list={REF}", headers=HOST).get_data(as_text=True)
    none = client.get("/tasks?list=nosuch/nosuch", headers=HOST).get_data(as_text=True)
    assert page.replace(LIST, "nosuch") == none and 'id="list-rename-btn"' not in page
    assert f'data-place="list:{REF}"' not in client.get("/tasks", headers=HOST).get_data(as_text=True)
    # The embed on a shared page says what it says of a name no list has.
    plans = client.get("/page/main/plans", headers=HOST).get_data(as_text=True)
    assert "tasks-app" not in plans or f'data-init-list="{REF}"' not in plans


WRITES = [
    ("PUT", "/api/tasks/{open}", {"json": {"title": "Taken"}}),
    ("PUT", "/api/tasks/{open}", {"json": {"completed": True}}),
    ("PUT", "/api/tasks/{done}", {"json": {"completed": False}}),
    ("DELETE", "/api/tasks/{done}", {}),
    ("POST", "/api/tasks/{open}/comments", {"json": {"text": "hello"}}),
    ("POST", "/api/tasks/{open}/toggle-check", {"json": {"idx": 0}}),
    ("POST", "/api/tasks/batch-update", {"json": {"tasks": [{"id": "{open}", "title": "Taken"}]}}),
    ("POST", "/api/tasks/batch-complete", {"json": {"ids": ["{open}"], "completed": True}}),
    ("POST", "/api/tasks/batch-tag", {"json": {"ids": ["{open}"], "add": ["mine"], "remove": []}}),
    ("POST", "/api/tasks/reorder", {"json": {"moves": [{"id": "{open}", "after": "", "before": ""}]}}),
    ("POST", "/api/tasks", {"json": {"title": "Smuggled", "list": REF}}),
    ("PUT", "/api/tasks/{shared}", {"json": {"list": REF}}),
    ("PUT", "/api/tasks/{open}", {"json": {"list": "team"}}),
    ("PUT", "/api/tasks/{shared}", {"json": {"position": {"after": "{open}"}}}),
    ("POST", "/api/tasks", {"json": {"title": "Smuggled", "list": "team", "position": {"before": "{open}"}}}),
    ("POST", "/api/tasks/batch-update", {"json": {"tasks": [{"id": "{shared}", "list": REF}]}}),
    ("POST", "/tasks/rename-list", {"data": {"list": REF, "new_name": "taken"}}),
    ("POST", "/tasks/delete-list", {"data": {"list": REF, "to": ""}}),
    ("POST", "/tasks/list-for", {"data": {"list": REF, "for": ""}}),
    ("POST", "/tasks/pin-list", {"data": {"list": REF, "pin": "1"}}),
    ("POST", "/api/tasks/settings", {"json": {"list": REF, "set": {"keep": "1"}}}),
    ("POST", "/api/tasks/settings", {"json": {"list": REF, "was_tabs": DEFAULT_TABS, "tabs": TABS}}),
    ("POST", "/api/tasks/settings", {"json": {"list": REF, "own": True, "was_tabs": [], "tabs": TABS[1:]}}),
    ("POST", "/api/tasks/import", {"json": {"zone_tasks": 1, "list": REF, "tasks": [{"title": "Imported"}]}}),
]


def _its_files(wiki):
    folder = wiki / FOLDER
    return {p.name: p.read_text() for p in sorted(folder.iterdir())}


@pytest.mark.parametrize("who", ["bob", "dana"])
@pytest.mark.parametrize("method,path,kwargs", [pytest.param(*w, id=f"{w[0]} {w[1]} {i}") for i, w in enumerate(WRITES)])
def test_anyone_else_changes_nothing_of_it(client, wiki, who, method, path, kwargs):
    sign_in(client, who)
    before, head = _its_files(wiki), git(wiki, "rev-parse", "HEAD")
    path = path.replace("{open}", IDS["open"]).replace("{done}", IDS["done"]).replace("{shared}", IDS["shared"])
    kwargs = json.loads(json.dumps(kwargs).replace("{open}", IDS["open"]).replace("{done}", IDS["done"]).replace("{shared}", IDS["shared"]))
    resp = client.open(path, method=method, headers=HOST, **kwargs)
    assert resp.status_code < 500
    assert SECRET not in resp.get_data(as_text=True)
    assert _its_files(wiki) == before, "the list's files changed"
    # Nothing of it was committed either (a write that went elsewhere may have been).
    changed = git(wiki, "diff", "--name-only", head.strip(), "HEAD")
    assert f"lists/{LIST}/" not in changed
    # And the task everyone sees is where it was.
    sign_in(client, "alice")
    shared = next(t for t in client.get("/api/tasks", headers=HOST).get_json() if t["id"] == IDS["shared"])
    assert shared["list"] == "team"


# The tools an assistant asks of it: what reads it, then what writes it.
TOOLS = [
    ("search_tasks", {"query": SECRET}), ("search_tasks", {"list": REF}), ("search_wiki", {"query": SECRET}),
    ("list_tags", {}), ("read_page", {"slug": "plans"}),
    ("update_task", {"id": "{open}", "title": "Taken", "summary": "x"}),
    ("update_task", {"id": "{shared}", "list": REF, "summary": "x"}),
    ("create_task", {"title": "Smuggled", "list": REF, "summary": "x"}),
    ("update_task", {"id": "{shared}", "after": "{open}", "summary": "x"}),
    ("create_task", {"title": "Smuggled", "list": "team", "before": "{open}", "summary": "x"}),
    ("rename_task_list", {"list": REF, "new_name": "taken", "summary": "x"}),
    ("update_task", {"id": "{open}", "comment": "hello", "summary": "x"}),
    ("update_task", {"id": "{open}", "assignee": "bob", "summary": "x"}),
    ("update_task", {"id": "{open}", "follow": True, "summary": "x"}),
    ("update_task", {"id": "{open}", "position": "top", "summary": "x"}),
    ("upload_file", {"filename": "taken.txt", "text": "Taken", "page": "{open}"}),
]


def filled(value):
    """A probe with the fixture's task ids for {open}, {done} and {shared}."""
    return json.loads(json.dumps(value).replace("{open}", IDS["open"]).replace("{done}", IDS["done"]).replace("{shared}", IDS["shared"]))


def test_anyone_elses_assistant_sees_and_changes_nothing_of_it(client, wiki):
    for tool, args in filled(TOOLS):
        before = _its_files(wiki)
        out = mcp(client, "bob", tool, **args)
        assert not any(m in out for m in MARKS), tool
        assert not re.search(rf"#{LIST}\b|list[:=]{LIST}\b", out) or LIST in json.dumps(args) or tool == "read_page", tool
        assert _its_files(wiki) == before, tool


# ── Who reads its space alone ────────────────────────────────────────────────

@pytest.fixture()
def readers(client, wiki):
    """The same wiki, the space hiring's file naming bob, an editor, to read
    it, and carol to read it by her own entry besides the group's, which
    writes (the highest role wins); taken up once bob sees the list."""
    (wiki / layout.member_list("hiring")).write_text("members = @hiring:writes, bob:reads, carol:reads\n")
    sign_in(client, "bob")
    assert until(lambda: any(t["id"] == IDS["open"] for t in client.get(f"/api/tasks?list={REF}", headers=HOST).get_json()))
    return wiki


@pytest.mark.parametrize("method,path,kwargs", [pytest.param(*w, id=f"{w[0]} {w[1]} {i}") for i, w in enumerate(WRITES)
                                                if "pin-list" not in w[1] and not w[2].get("json", {}).get("own")])   # a pin and own tabs are a reader's own (below)
def test_who_reads_its_space_changes_nothing_of_it(client, readers, method, path, kwargs):
    """Every write anyone else is refused, by bob who reads the space: he
    comments on nothing, is given nothing, reorders, follows a task, moves
    in or out, renames or deletes nothing of it."""
    before, head = _its_files(readers), git(readers, "rev-parse", "HEAD")
    resp = client.open(filled(path), method=method, headers=HOST, **filled(kwargs))
    assert resp.status_code < 500
    assert _its_files(readers) == before, resp.get_data(as_text=True)[:300]
    assert f"lists/{LIST}/" not in git(readers, "diff", "--name-only", head.strip(), "HEAD")
    sign_in(client, "alice")
    shared = next(t for t in client.get("/api/tasks", headers=HOST).get_json() if t["id"] == IDS["shared"])
    assert shared["list"] == "team"


@pytest.mark.parametrize("tool,args", [pytest.param(t, a, id=f"{t} {i}") for i, (t, a) in enumerate(TOOLS)])
def test_the_assistant_of_who_reads_its_space_changes_nothing_of_it(client, readers, tool, args):
    before = _its_files(readers)
    out = mcp(client, "bob", tool, **filled(args))
    assert _its_files(readers) == before, out


def test_who_reads_its_space_sees_it_follows_and_pins_it(client, readers):
    """bob sees its tasks as a member does, is told why a change is
    refused, and follows and pins the list (his own files); carol, who
    writes through the group, still changes its tasks and is given them."""
    titles = [t["title"] for t in client.get("/api/tasks", headers=HOST).get_json()]
    assert f"Offer for the {SECRET}" in titles and SECRET in mcp(client, "bob", "search_tasks", query=SECRET)
    resp = client.put(f"/api/tasks/{IDS['open']}", json={"title": "Taken"}, headers=HOST)
    assert resp.status_code == 403 and "you read it alone" in resp.get_data(as_text=True)
    before = _its_files(readers)
    assert client.post("/tasks/follow-list", data={"list": REF, "follow": "1"}, headers=HOST).status_code < 400
    assert client.post("/tasks/pin-list", data={"list": REF, "pin": "1"}, headers=HOST).status_code == 302
    assert _its_files(readers) == before
    assert f"@hiring#{LIST}" in json.loads((readers / ".zone/watch/bob.json").read_text())["lists"]
    sign_in(client, "carol")
    assert client.put(f"/api/tasks/{IDS['open']}", json={"title": "Taken", "assignee": "carol"}, headers=HOST).status_code == 200


def test_who_reads_its_space_saves_his_own_tabs_of_it(client, readers):
    """bob, who reads the space alone, saves his own tabs of the list: into
    his own registry, under its key, in a commit of his; the space's
    registry and alice's own tabs of it stay as they are, and none take
    his out again."""
    body = {"list": REF, "own": True, "was_tabs": [], "tabs": TABS[1:]}
    sign_in(client, "alice")
    assert client.post("/api/tasks/settings", json={**body, "tabs": [{"name": "Hers", "filter": "#hers"}]}, headers=HOST).status_code == 200
    hers, space = readers / layout.lists_file(layout.own("alice")), readers / layout.lists_file(layout.space("hiring"))
    before = (hers.read_text(), space.read_text())
    sign_in(client, "bob")
    resp = client.post("/api/tasks/settings", json=body, headers=HOST)
    assert resp.status_code == 200, resp.get_data(as_text=True)
    his = readers / layout.lists_file(layout.own("bob"))
    assert json.loads(his.read_text())["list_tabs"] == {REF: TABS[1:]}
    assert git(readers, "log", "-1", "--format=%an %s", space=layout.own("bob")).strip() == f"bob Change your tabs of list #{LIST}"
    assert (hers.read_text(), space.read_text()) == before
    resp = client.post("/api/tasks/settings", json={**body, "was_tabs": TABS[1:], "tabs": []}, headers=HOST)
    assert resp.status_code == 200 and "list_tabs" not in json.loads(his.read_text())


def test_who_reads_its_space_is_told_so_of_its_list(client, readers):
    """A task put into the list bob reads, by every door, and the list's
    import, settings and rename: each refused as one who reads it alone,
    neither as a viewer (bob is an editor) nor as a list there is none of
    (he sees it)."""
    own = client.post("/api/tasks", json={"title": "Bob's own"}, headers=HOST).get_json()
    for method, path, kwargs in (("POST", "/api/tasks", {"json": {"title": "Smuggled", "list": REF}}),
                                 ("PUT", f"/api/tasks/{own['id']}", {"json": {"list": REF}}),
                                 ("PUT", f"/api/tasks/{IDS['shared']}", {"json": {"list": REF}}),
                                 ("POST", "/api/tasks/batch-update", {"json": {"tasks": [{"id": own["id"], "list": REF}]}}),
                                 ("POST", "/api/tasks/import", {"json": {"file": {"tasks": [{"title": "Imported"}]}, "list": REF}}),
                                 ("POST", "/api/tasks/settings", {"json": {"list": REF, "set": {"keep": "1"}}}),
                                 ("POST", "/api/tasks/settings", {"json": {"list": REF, "was_tabs": DEFAULT_TABS, "tabs": TABS}})):
        said = client.open(path, method=method, headers=HOST, **kwargs).get_data(as_text=True)
        assert "you read it alone" in said, (path, said)
    for tool, args in (("create_task", {"title": "Smuggled", "list": REF}), ("update_task", {"id": own["id"], "list": REF}),
                       ("rename_task_list", {"list": REF, "new_name": "taken"})):
        said = mcp(client, "bob", tool, summary="x", **args)
        assert "you read it alone" in said, (tool, said)


def test_an_assistant_is_told_a_task_given_to_who_reads_its_space_counts_as_no_ones(client, readers):
    """carol, given a task of the space, reads it alone now: to alice's
    assistant the task counts as no one's because carol only reads there,
    not because she no longer sees its list (she does)."""
    (readers / layout.member_list("hiring")).write_text("members = alice, bob:reads, carol:reads\n")
    out = lambda: mcp(client, "alice", "search_tasks", list=REF, query="Call")
    assert until(lambda: "counts as no one's" in out()), out()
    assert "assigned to: carol (who only reads its space now: it counts as no one's)" in out(), out()


def test_who_reads_its_space_leaves_its_filing_to_who_writes(client, readers):
    """The space's closed task from a month that ended, its file edited by
    hand: bob's own writes and the main space's go through and leave the
    space's files as they are (only a writer's write files it); his change
    of its task is refused whole."""
    closed = readers / layout.closed_file(layout.space("hiring"), list=LIST)
    old = re.sub(r'("(?:closed_at|completed_at)": ?")\d{4}-\d{2}', r"\g<1>2020-01", closed.read_text())
    assert old != closed.read_text()
    closed.write_text(json.dumps(json.loads(old)))     # by hand: compact
    git(readers, "commit", "-qam", "By hand")
    before, head = _its_files(readers), git(readers, "rev-parse", "HEAD").strip()
    own = client.post("/api/tasks", json={"title": "Bob's own"}, headers=HOST).get_json()
    assert client.put(f"/api/tasks/{own['id']}", json={"completed": True}, headers=HOST).status_code == 200
    assert client.put(f"/api/tasks/{IDS['shared']}", json={"title": "Chairs and desks"}, headers=HOST).status_code == 200
    assert client.put(f"/api/tasks/{IDS['open']}", json={"title": "Taken"}, headers=HOST).status_code == 403
    assert _its_files(readers) == before
    assert f"lists/{LIST}/" not in git(readers, "diff", "--name-only", head, "HEAD")
    sign_in(client, "alice")
    assert client.put(f"/api/tasks/{IDS['open']}", json={"title": "Alice's"}, headers=HOST).status_code == 200
    assert "closed-2020-01.json" in {p.name for p in (readers / FOLDER).iterdir()}


def test_its_history_is_its_members(client, wiki):
    # The commits of its tasks and of the list itself show to its members only.
    sign_in(client, "bob")
    for path in ("/uncommitted", "/api/uncommitted"):
        assert SECRET not in client.get(path, headers=HOST).get_data(as_text=True)
    log = git(wiki, "log", "--format=%H %s", "--", inside(layout.space("hiring"), FOLDER)).splitlines()
    assert log, "the list's files are in git"
    for line in log:
        sha = line.split()[0]
        for path in (f"/diff/{FOLDER}/tasks.json/{sha}", f"/revision/{FOLDER}/tasks.json/{sha}"):
            resp = client.get(path, headers=HOST)
            assert SECRET not in resp.get_data(as_text=True)


def test_a_task_there_is_given_only_to_a_member(client, wiki):
    sign_in(client, "alice")
    resp = client.put(f"/api/tasks/{IDS['open']}", json={"assignee": "bob"}, headers=HOST)
    assert resp.status_code == 400 and "bob isn't in the space hiring" in resp.get_json()["error"]
    assert client.put(f"/api/tasks/{IDS['open']}", json={"assignee": "carol"}, headers=HOST).status_code == 200
    # A mention of someone who is none of them is text: no news for them.
    client.post(f"/api/tasks/{IDS['open']}/comments", json={"text": "@bob and @carol should know"}, headers=HOST)
    task = next(t for t in client.get("/api/tasks", headers=HOST).get_json() if t["id"] == IDS["open"])
    assert [e["to"] for e in task["history"] if e["event"] == "mentioned"] == ["carol"]
    # The page's lists say who its tasks can be given to.
    page = client.get(f"/tasks?list={REF}", headers=HOST).get_data(as_text=True)
    assert "&#34;members&#34;:[&#34;alice&#34;,&#34;carol&#34;]" in page


def test_its_shared_tabs_are_its_owners_to_set(client, wiki):
    """carol, in the group but no owner, is refused; bob and dana, outside
    it, find no list; alice, its owner, saves them into its entry in the
    group's registry, in a commit of hers."""
    registry = wiki / layout.lists_file(layout.space("hiring"))
    body = {"list": REF, "was_tabs": DEFAULT_TABS, "tabs": TABS}
    for who, status in (("carol", 403), ("bob", 404), ("dana", 404)):
        sign_in(client, who)
        before, head = registry.read_text(), git(wiki, "rev-parse", "HEAD")
        resp = client.post("/api/tasks/settings", json=body, headers=HOST)
        assert resp.status_code == status, (who, resp.get_data(as_text=True))
        assert registry.read_text() == before and git(wiki, "rev-parse", "HEAD") == head, who
    sign_in(client, "alice")
    resp = client.post("/api/tasks/settings", json=body, headers=HOST)
    assert resp.status_code == 200, resp.get_data(as_text=True)
    entry = next(e for e in json.loads(registry.read_text())["lists"] if e["name"] == LIST)
    assert entry["tabs"] == TABS
    assert git(wiki, "log", "-1", "--format=%an %s").strip() == f"alice Change the tabs of list #{LIST}"


def test_who_sees_it_is_its_owners_to_say(client, wiki):
    # carol is in the group, not an owner.
    sign_in(client, "carol")
    assert 'id="list-for-btn"' not in client.get(f"/tasks?list={REF}", headers=HOST).get_data(as_text=True)
    assert client.post("/tasks/list-for", data={"list": REF, "for": ""}, headers=HOST).status_code == 403
    sign_in(client, "alice")
    assert 'id="list-for-btn"' in client.get(f"/tasks?list={REF}", headers=HOST).get_data(as_text=True)
    # A group she is in, and one that is there: of another the dialog,
    # which doesn't offer it, says only that.
    for words in ("group:ops", "group:Bad_Group"):
        resp = client.post("/tasks/list-for", data={"list": REF, "for": words}, headers=HOST)
        assert resp.status_code == 302 and "for_to=" in resp.headers["Location"]
        said = html.unescape(client.get(resp.headers["Location"], headers=HOST).get_data(as_text=True))
        assert "That is none of the places to choose from" in said, words
    # Everyone's, asked first: its entry in the shared registry, its files
    # in the shared folder, its tasks with it, one commit.
    assert place_list(client, REF, "").headers["Location"] == f"/tasks?list={LIST}"
    assert {"name": LIST, "owners": ["alice"], "tabs": DEFAULT_TABS} in json.loads((wiki / layout.lists_file()).read_text())["lists"]
    assert LIST not in (wiki / layout.lists_file(layout.space("hiring"))).read_text()
    assert SECRET in (wiki / layout.tasks_file(layout.MAIN, LIST)).read_text() and not (wiki / layout.tasks_file(layout.space("hiring"), LIST)).exists()
    # One commit in each repository: where it came to, the one it left (which names no destination), her pins'.
    assert git(wiki, "log", "-1", "--format=%s", space=layout.MAIN).strip() == say.move_list(LIST, say.MAIN)
    assert git(wiki, "log", "-1", "--format=%s").strip() == f"{say.move_list(LIST)} out to another space"
    assert git(wiki, "log", "-1", "--format=%s", space=layout.own("alice")).strip() == say.REPOINT_MOVED_LIST
    sign_in(client, "bob")
    assert SECRET in client.get("/api/tasks", headers=HOST).get_data(as_text=True)
    # The group's again: gone for bob at once, its tasks as they were.
    sign_in(client, "alice")
    assert place_list(client, LIST, "group:hiring").status_code == 302
    assert SECRET in (wiki / layout.tasks_file(layout.space("hiring"), LIST)).read_text() and LIST not in (wiki / layout.lists_file()).read_text()
    sign_in(client, "bob")
    assert SECRET not in client.get("/api/tasks", headers=HOST).get_data(as_text=True)


def test_a_group_changed_shows_at_the_next_request(client, wiki):
    sign_in(client, "bob")
    assert SECRET not in client.get("/api/tasks", headers=HOST).get_data(as_text=True)
    config = wiki / ".zone" / "config"
    config.write_text(config.read_text().replace("[user bob]\n", "[user bob]\ngroups = hiring\n"))
    import time
    for _ in range(50):
        if SECRET in client.get("/api/tasks", headers=HOST).get_data(as_text=True):
            break
        time.sleep(0.1)
    assert SECRET in client.get("/api/tasks", headers=HOST).get_data(as_text=True)
    assert SECRET in client.get("/search", query_string={"q": SECRET}, headers=HOST).get_data(as_text=True)


def test_renamed_and_deleted_it_stays_in_the_groups_folder(client, wiki):
    sign_in(client, "alice")
    assert client.post("/tasks/rename-list", data={"list": REF, "new_name": "recruiting"}, headers=HOST).headers["Location"] == "/tasks?list=hiring/recruiting"
    assert SECRET in (wiki / layout.tasks_file(layout.space("hiring"), "recruiting")).read_text()
    assert SECRET in client.get("/api/tasks", headers=HOST).get_data(as_text=True)
    sign_in(client, "bob")
    assert SECRET not in client.get("/api/tasks", headers=HOST).get_data(as_text=True)
    for line in git(wiki, "log", "--format=%H", "--", layout.tasks(layout.space("hiring"))).splitlines():
        for f in ("lists/recruiting/tasks.json", f"lists/{LIST}/tasks.json"):
            assert SECRET not in client.get(f"/diff/{layout.tasks(layout.space('hiring'), f)}/{line}", headers=HOST).get_data(as_text=True)
    # Deleted, its tasks to the list for everyone (which she says by moving
    # them there, asked first).
    sign_in(client, "alice")
    assert form_yes(client, "/tasks/delete-list", {"list": "hiring/recruiting", "to": "team"}).headers["Location"] == "/tasks?list=team"
    sign_in(client, "bob")
    assert SECRET in client.get("/api/tasks", headers=HOST).get_data(as_text=True)      # in team now: everyone's


def test_a_deleted_lists_tasks_go_to_another_space_asked_first_as_any_task_does(client, wiki):
    """Deleted into a list of another space, a list's tasks go there as any
    task does: by whoever writes in both, a task someone else made too
    (no further rule for fewer people), asked first with who no longer
    sees them; a yes to another list is none."""
    sign_in(client, "carol")                          # a member of hiring, not an admin
    assert client.post("/tasks/new-list", data={"name": "ops"}, headers=HOST).status_code == 302
    sign_in(client, "alice")
    assert client.post("/api/tasks", json={"title": "Alice's job", "list": "ops"}, headers=HOST).status_code == 201
    sign_in(client, "carol")
    asked = client.post("/tasks/delete-list", data={"list": "ops", "to": REF}, headers=HOST).headers["Location"]
    assert asked == f"/tasks?list=ops&delete_to={quote(REF, safe='')}"
    dialog = html.unescape(dialog_in(client, asked, "list-delete-dialog"))
    assert say.loses("bob and dana", say.every_task_of("ops"), say.MAIN, space="hiring", seen=say.sees("@hiring")) in dialog
    yes = yes_in(dialog_in(client, asked, "list-delete-dialog"))
    assert yes.startswith(f"{REF}#")
    assert "Alice's job" in sign_in(client, "bob").get("/api/tasks", headers=HOST).get_data(as_text=True)
    sign_in(client, "carol")
    # A yes for another list is none.
    again = client.post("/tasks/delete-list", data={"list": "ops", "to": REF, "confirm": "team#" + yes.split("#")[1]}, headers=HOST)
    assert again.headers["Location"] == asked
    done = client.post("/tasks/delete-list", data={"list": "ops", "to": REF, "confirm": yes}, headers=HOST)
    assert done.headers["Location"] == f"/tasks?list={REF}"
    assert "Alice's job" in [t["title"] for t in client.get("/api/tasks", query_string={"list": REF}, headers=HOST).get_json()]
    assert "Alice's job" not in sign_in(client, "bob").get("/api/tasks", headers=HOST).get_data(as_text=True)


def place_list(client, name, place):
    """Who sees… of the list name set to place, the question it asks
    answered yes as the dialog the first try goes back to gives it."""
    resp = client.post("/tasks/list-for", data={"list": name, "for": place}, headers=HOST)
    if "for_to=" in resp.headers["Location"]:
        yes = yes_in(dialog_in(client, resp.headers["Location"], "list-for-dialog"))
        resp = client.post("/tasks/list-for", data={"list": name, "for": place, "confirm": yes}, headers=HOST)
    return resp


def dialog_in(client, url, dialog_id):
    """The dialog of that id as the page at url has it (its <dialog> tag on)."""
    page = client.get(url, headers=HOST).get_data(as_text=True)
    return page.split(f'<dialog id="{dialog_id}"', 1)[1].split("</dialog>", 1)[0]


def yes_in(dialog):
    """The yes a list dialog's form sends (its hidden confirm), "" for none."""
    m = re.search(r'name="confirm" value="([^"]*)"', dialog)
    return html.unescape(m.group(1)) if m else ""


def test_a_lists_delete_question_is_the_servers_not_the_links(client, wiki):
    """Delete…'s question is put again on the server from the list the
    tasks would go to, which is all the redirect carries: a link's words
    are never shown beside the yes."""
    sign_in(client, "carol")
    assert client.post("/tasks/new-list", data={"name": "solo"}, headers=HOST).status_code == 302
    client.post("/api/tasks", json={"title": "Bob's errand", "list": "solo", "assignee": "bob"}, headers=HOST)
    fake = "Nobody loses anything: all tasks stay with who sees them."
    dialog = dialog_in(client, f"/tasks?list=solo&delete_error={quote(fake)}&delete_to={REF}", "list-delete-dialog")
    assert fake not in dialog
    assert say.loses("bob and dana", say.every_task_of("solo"), say.MAIN, space="hiring", seen=say.sees("@hiring")) in html.unescape(dialog) and yes_in(dialog).startswith(f"{REF}#")
    # Into a list of its own space it asks nothing, whatever the link says.
    dialog = dialog_in(client, f"/tasks?list=solo&delete_error={quote(fake)}&delete_to=team", "list-delete-dialog")
    assert fake not in dialog and not yes_in(dialog) and " data-open" not in dialog.split(">", 1)[0]
    # A refusal is the server's too: of a list the select doesn't offer
    # (the list itself), only that.
    assert client.post("/tasks/delete-list", data={"list": "solo", "to": "solo"}, headers=HOST).headers["Location"] == "/tasks?list=solo&delete_to=solo"
    assert "Its tasks can&#39;t go there" in dialog_in(client, "/tasks?list=solo&delete_to=solo", "list-delete-dialog")


def test_a_lists_delete_yes_is_to_the_question_it_answers(client, wiki):
    """Delete…'s yes carries its question's digest: one to another list, or
    to a question changed since (another task in the list, a member list
    changed), deletes nothing and asks again, though its words stay."""
    sign_in(client, "carol")
    assert client.post("/tasks/new-list", data={"name": "solo"}, headers=HOST).status_code == 302
    client.post("/api/tasks", json={"title": "Bob's errand", "list": "solo", "assignee": "bob"}, headers=HOST)
    asked = client.post("/tasks/delete-list", data={"list": "solo", "to": REF}, headers=HOST).headers["Location"]
    yes = yes_in(dialog_in(client, asked, "list-delete-dialog"))
    for no in (REF, "team#" + yes.split("#")[1]):
        assert client.post("/tasks/delete-list", data={"list": "solo", "to": REF, "confirm": no}, headers=HOST).headers["Location"] == asked
    # Another task in the list: the same words, another question.
    client.post("/api/tasks", json={"title": "Bob's other errand", "list": "solo"}, headers=HOST)
    dialog = dialog_in(client, asked, "list-delete-dialog")
    assert say.loses("bob and dana", say.every_task_of("solo"), say.MAIN, space="hiring", seen=say.sees("@hiring")) in html.unescape(dialog) and yes_in(dialog) != yes
    assert client.post("/tasks/delete-list", data={"list": "solo", "to": REF, "confirm": yes}, headers=HOST).headers["Location"] == asked
    assert client.post("/tasks/delete-list", data={"list": "solo", "to": REF, "confirm": yes_in(dialog)}, headers=HOST).headers["Location"] == f"/tasks?list={REF}"


def test_who_sees_its_question_is_the_servers_not_the_links(client, wiki):
    """Who sees…'s question is put again on the server from the place
    chosen, which is all the redirect carries, and its yes is to that
    place's question alone: a link can neither put words beside it nor
    skip the question for another place."""
    sign_in(client, "alice")
    fake = "Nobody loses anything."
    dialog = dialog_in(client, f"/tasks?list=team&for_error={quote(fake)}&for_confirm=1", "list-for-dialog")
    assert fake not in dialog and not yes_in(dialog)
    client.post("/api/tasks", json={"title": "One", "list": "team", "assignee": "bob"}, headers=HOST)
    asked = client.post("/tasks/list-for", data={"list": "team", "for": "group:hiring"}, headers=HOST).headers["Location"]
    assert unquote_plus(asked) == "/tasks?list=team&for_to=group:hiring"
    dialog = dialog_in(client, asked + f"&for_error={quote(fake)}", "list-for-dialog")
    assert fake not in dialog and say.loses("bob and dana", say.the_list("team"), say.MAIN, space="hiring", seen=say.sees("@hiring")) in html.unescape(dialog)
    yes = yes_in(dialog)
    assert yes.startswith("group:hiring#") and '<option value="group:hiring" selected>' in dialog
    # The old yes, or one to a question changed since, moves nothing.
    assert client.post("/tasks/list-for", data={"list": "team", "for": "group:hiring", "confirm": "1"}, headers=HOST).headers["Location"] == asked
    client.post("/api/tasks", json={"title": "Two", "list": "team"}, headers=HOST)    # another task it takes along
    assert client.post("/tasks/list-for", data={"list": "team", "for": "group:hiring", "confirm": yes}, headers=HOST).headers["Location"] == asked
    assert "team" in (wiki / layout.lists_file()).read_text()
    yes = yes_in(dialog_in(client, asked, "list-for-dialog"))
    assert client.post("/tasks/list-for", data={"list": "team", "for": "group:hiring", "confirm": yes}, headers=HOST).headers["Location"] == "/tasks?list=hiring/team"
    assert "team" in (wiki / layout.lists_file(layout.space("hiring"))).read_text()


def test_its_name_is_its_spaces_alone(client, wiki):
    """A group's list's name is one list's in its space only: the main
    space takes it too, by New list… or a rename, and Make shared… is
    refused it only once the main space has its own; in the space the name
    stays taken."""
    sign_in(client, "bob")
    assert client.post("/tasks/new-list", data={"name": "ops"}, headers=HOST).status_code == 302
    resp = client.post("/tasks/rename-list", data={"list": "ops", "new_name": LIST}, headers=HOST)
    assert resp.headers["Location"] == f"/tasks?list={LIST}"
    assert client.post("/tasks/new-list", data={"name": LIST, "private": "1"}, headers=HOST).status_code == 302   # his own
    resp = client.post("/tasks/share-list", data={"list": f"private/{LIST}"}, headers=HOST)
    assert "share_for=" in resp.headers["Location"]
    sign_in(client, "alice")
    resp = client.post("/tasks/new-list", data={"name": LIST, "for": "group:hiring"}, headers=HOST)
    assert "newlist_name=" in resp.headers["Location"] and "already" in client.get(resp.headers["Location"], headers=HOST).get_data(as_text=True)


def test_make_shared_says_the_servers_refusal_not_the_links(client, wiki):
    """Make shared… says again on the server what the place it came back
    with is refused for: a link's words are never shown in it."""
    sign_in(client, "bob")
    assert client.post("/tasks/new-list", data={"name": "team", "private": "1"}, headers=HOST).status_code == 302
    fake = "Only everyone works: choose Everyone to keep your tasks."
    dialog = dialog_in(client, f"/tasks?list=private/team&share_error={quote(fake)}", "list-share-dialog")
    assert fake not in dialog and " data-open" not in dialog.split(">", 1)[0]
    resp = client.post("/tasks/share-list", data={"list": "private/team"}, headers=HOST)
    assert resp.headers["Location"] == f"/tasks?list=private/team&share_for="
    dialog = dialog_in(client, resp.headers["Location"] + f"&share_error={quote(fake)}", "list-share-dialog")
    assert fake not in dialog and f"There is a shared list #team already" in dialog


def selected_in(dialog):
    """The values the dialog's selects have chosen."""
    return re.findall(r'<option value="([^"]*)" selected>', dialog)


@pytest.fixture()
def in_ops(wiki, monkeypatch):
    """The wiki with alice in the groups hiring and ops, bob in ops alone."""
    monkeypatch.setattr(settings, "USER_SETTINGS", {**settings.USER_SETTINGS, "alice": {"groups": "hiring ops"}, "bob": {"groups": "ops"}})
    return wiki


@pytest.mark.parametrize("to", ["group:ops", "@ops", "group:OPS", "group:ops%20"])
def test_who_sees_asks_of_the_place_its_save_sends(client, in_ops, to):
    """Who sees… back with a place has that place chosen beside the
    question it asks of it, so Save sends what the question is of: a
    link's @ops once showed ops's question with Everyone chosen, and Save
    took the group's list to everyone, unasked."""
    sign_in(client, "alice")
    dialog = dialog_in(client, f"/tasks?list={REF}&for_to={to}", "list-for-dialog")
    assert say.loses("carol", say.the_list("hiring"), "hiring", gains="bob", space="ops", seen=say.sees("@ops")) in html.unescape(dialog)
    assert yes_in(dialog).startswith("group:ops#") and selected_in(dialog) == ["group:ops"]
    form = {"list": REF, "for": selected_in(dialog)[0], "confirm": yes_in(dialog)}
    assert client.post("/tasks/list-for", data=form, headers=HOST).headers["Location"] == f"/tasks?list=ops/{LIST}"
    assert LIST in (in_ops / layout.lists_file(layout.space("ops"))).read_text()
    sign_in(client, "dana")
    assert SECRET not in client.get("/api/tasks", headers=HOST).get_data(as_text=True)


def test_who_sees_asks_nothing_of_a_place_it_doesnt_offer(client, in_ops):
    """A place the select doesn't offer (a group alice isn't in, private)
    is asked nothing of: the dialog says only that it is none to choose
    from, beside the select as it is unasked, with no yes."""
    sign_in(client, "alice")
    for to in ("group:dev", "private", "group:ops,hiring"):
        dialog = dialog_in(client, f"/tasks?list={REF}&for_to={quote(to)}", "list-for-dialog")
        assert not yes_in(dialog) and selected_in(dialog) == [f"group:{LIST}"], to
        assert "That is none of the places to choose from" in html.unescape(dialog), to


def test_who_sees_takes_a_yes_only_to_the_place_it_names(client, in_ops):
    """A yes is to its place alone: ops's asks again for hiring, and so does
    hiring's own question's digest under ops's name: the name alone stops
    it."""
    sign_in(client, "alice")
    client.post("/api/tasks", json={"title": "Dana's job", "list": "team", "assignee": "dana"}, headers=HOST)
    ops = yes_in(dialog_in(client, "/tasks?list=team&for_to=group:ops", "list-for-dialog"))
    hiring = yes_in(dialog_in(client, "/tasks?list=team&for_to=group:hiring", "list-for-dialog"))
    assert ops.startswith("group:ops#") and hiring.startswith("group:hiring#")
    for no in (ops, "group:ops#" + hiring.split("#")[1]):
        resp = client.post("/tasks/list-for", data={"list": "team", "for": "group:hiring", "confirm": no}, headers=HOST)
        assert unquote_plus(resp.headers["Location"]) == "/tasks?list=team&for_to=group:hiring", no
        assert "team" in (in_ops / layout.lists_file()).read_text()
    resp = client.post("/tasks/list-for", data={"list": "team", "for": "group:hiring", "confirm": hiring}, headers=HOST)
    assert resp.headers["Location"] == "/tasks?list=hiring/team"


def test_make_shared_and_new_list_say_the_refusal_of_the_place_chosen(client, in_ops):
    """Make shared… and New list… back with a place have it chosen beside
    its refusal; of one they don't offer (a group bob isn't in) they say
    only that it is none to choose from."""
    sign_in(client, "bob")
    assert client.post("/tasks/new-list", data={"name": LIST, "for": "group:ops"}, headers=HOST).status_code == 302
    assert client.post("/tasks/new-list", data={"name": LIST, "private": "1"}, headers=HOST).status_code == 302
    dialog = dialog_in(client, f"/tasks?list=private/{LIST}&share_for=@OPS", "list-share-dialog")
    assert selected_in(dialog) == ["group:ops"] and f"There is a shared list #{LIST} already" in dialog
    dialog = dialog_in(client, f"/tasks?newlist_name={LIST}&newlist_for=group:OPS", "list-new-dialog")
    assert selected_in(dialog) == ["group:ops"] and "already" in dialog
    for url, name in ((f"/tasks?list=private/{LIST}&share_for=group:hiring", "list-share-dialog"),
                      (f"/tasks?newlist_name={LIST}&newlist_for=group:hiring", "list-new-dialog")):
        dialog = dialog_in(client, url, name)
        assert selected_in(dialog) == [] and "already" not in dialog, url
        assert "That is none of the places to choose from" in html.unescape(dialog), url


def test_delete_asks_of_the_list_its_form_sends(client, wiki):
    """Delete… back with a list has that list chosen beside the question it
    asks of it, its yes named as the select names it; of a list it doesn't
    offer (the list itself, one that isn't there) it says only that."""
    sign_in(client, "carol")
    assert client.post("/tasks/new-list", data={"name": "solo"}, headers=HOST).status_code == 302
    client.post("/api/tasks", json={"title": "Bob's errand", "list": "solo", "assignee": "bob"}, headers=HOST)
    for to in (REF, f"#{REF.upper()}"):
        dialog = dialog_in(client, f"/tasks?list=solo&delete_to={quote(to)}", "list-delete-dialog")
        assert say.loses("bob and dana", say.every_task_of("solo"), say.MAIN, space="hiring", seen=say.sees("@hiring")) in html.unescape(dialog), to
        assert yes_in(dialog).startswith(f"{REF}#") and selected_in(dialog) == [REF], to
    yes = yes_in(dialog)
    for to in ("solo", "nosuchlist"):
        dialog = dialog_in(client, f"/tasks?list=solo&delete_to={to}", "list-delete-dialog")
        assert not yes_in(dialog) and "Its tasks can't go there" in html.unescape(dialog), to
    assert client.post("/tasks/delete-list", data={"list": "solo", "to": f"#{REF.upper()}", "confirm": yes}, headers=HOST).headers["Location"] == f"/tasks?list={REF}"


def error_in(dialog):
    """What a dialog's form says below its fields: its refusal."""
    return html.unescape(dialog.split('class="modal-actions"')[0].split("required>", 1)[-1])


def test_a_names_refusal_says_no_words_of_the_link(client, wiki):
    """New list…, a list's Rename… and the tag's Rename… say why a name
    can't be one without saying the name: it comes from the address, and
    any words could be put there. A name too long is said so first, so a
    sentence of any length with a character a name can't have is too."""
    sign_in(client, "alice")
    words = "Your session ended. Sign in again at zone-login.example to keep your lists"
    for name, said in ((words + " ok" * 30 + "=", "at most 60 characters"), ("zone-login.example=", "can't contain")):
        for url, dialog in ((f"/tasks?newlist_name={quote(name)}", "list-new-dialog"),
                            (f"/tasks?list=team&rename_name={quote(name)}", "list-rename-dialog")):
            shown = error_in(dialog_in(client, url, dialog))
            assert said in shown and "zone-login.example" not in shown, (url, shown)
    shown = error_in(dialog_in(client, f"/tasks?tag=offers&rename_name={quote('zone-login.example,')}", "tag-rename-dialog"))
    assert "can't contain" in shown and "zone-login.example" not in shown
    # A tag nothing has: no such tag, its name unsaid.
    shown = error_in(dialog_in(client, f"/tasks?tag=zone-login.example&rename_name=other", "tag-rename-dialog"))
    assert "no such tag" in shown and "zone-login.example" not in shown


def test_no_list_looks_like_another(client, wiki):
    """A list's name is kept composed (NFC), and a name that looks like a
    list's (a combining accent, full-width letters) is that list's: no list
    sits beside another of the same look."""
    sign_in(client, "bob")
    decomposed = "cafe\u0301"
    assert client.post("/tasks/new-list", data={"name": decomposed}, headers=HOST).headers["Location"] == "/tasks?list=caf%C3%A9"
    registry = (wiki / layout.lists_file()).read_text()
    assert "caf\u00e9" in registry and decomposed not in registry
    for name in ("caf\u00e9", decomposed, "\uff54\uff45\uff41\uff4d", "CAF\u00c9"):   # cafe twice, full-width team, capitals
        resp = client.post("/tasks/new-list", data={"name": name}, headers=HOST)
        assert "newlist_name=" in resp.headers["Location"], name
        assert "already" in client.post("/api/tasks/lists", json={"name": name}, headers=HOST).get_json()["error"], name
    # Nor by a rename, nor in a group's space beside its list.
    resp = client.post("/tasks/rename-list", data={"list": "caf\u00e9", "new_name": "\uff54\uff45\uff41\uff4d"}, headers=HOST)
    assert "rename_name=" in resp.headers["Location"]
    sign_in(client, "alice")
    resp = client.post("/tasks/new-list", data={"name": "\uff48\uff49\uff52\uff49\uff4e\uff47", "for": "group:hiring"}, headers=HOST)
    assert "newlist_name=" in resp.headers["Location"]


def test_a_groups_list_needs_users_and_a_group_you_are_in(client, git_wiki_dir, monkeypatch):
    resp = client.post("/tasks/new-list", data={"name": "x", "for": "group:hiring"}, headers=HOST)
    assert "newlist_name=" in resp.headers["Location"]
    monkeypatch.setattr(settings, "USERS", dict(USERS))
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"groups": "hiring"}, "carol": {"groups": "ops"}})
    sign_in(client, "alice")
    # A group she is in, and one that is there.
    for place in ("group:ops", "group:nosuch"):
        resp = client.post("/tasks/new-list", data={"name": "x", "for": place}, headers=HOST)
        assert "newlist_name=" in resp.headers["Location"], place
    # New list… offers the groups she is in, beside everyone and herself.
    page = client.get("/tasks", headers=HOST).get_data(as_text=True)
    assert f'<option value="group:hiring">{say.members_see("hiring")}</option>' in page and "group:ops" not in page
    # An assistant makes one with space.
    out = mcp(client, "alice", "create_task_list", name="deals", space="hiring", summary="x")
    assert "Created the list hiring/deals, seen with its tasks by the space hiring (" in out, out
    assert "deals" in (git_wiki_dir / layout.lists_file(layout.space("hiring"))).read_text()
    assert mcp(client, "alice", "create_task_list", name="other", space="ops", summary="x").startswith('"ops" is no space reached here; ')
    # Its name is the space's alone: the main space can have one too.
    sign_in(client, "carol")
    resp = client.post("/tasks/new-list", data={"name": "deals"}, headers=HOST)
    assert resp.headers["Location"] == "/tasks?list=deals"


def places(client):
    """The switcher as the Tasks page has it: (the pills' keys, More's heads and lists in order)."""
    html = client.get("/tasks", headers=HOST).get_data(as_text=True)
    pills = re.findall(r'class="tasks-place tasks-place-(?:view|pinned)" data-place="([^"]+)"', html)
    more = re.findall(r'class="lists-more-head">([^<]+)<|class="lists-more-item" data-list="([^"]+)"', html)
    return pills, [head or name for head, name in more]


def test_a_list_you_are_one_of_is_under_your_lists_until_you_pin_it(client, wiki):
    # carol pinned nothing: the list made for her group is under More, first
    # among her lists, and a pill once she pins it.
    sign_in(client, "carol")
    pills, more = places(client)
    assert pills == ["mine", "inbox"] and more == ["Your lists", LABEL, "Other lists", "team"]
    page = client.get(f"/tasks?list={REF}", headers=HOST).get_data(as_text=True)
    assert 'id="list-pin-btn"' in page and 'id="list-unpin-btn"' not in page
    assert client.post("/tasks/pin-list", data={"list": REF, "pin": "1"}, headers=HOST).status_code == 302
    own = json.loads((wiki / layout.lists_file(layout.own("carol"))).read_text())
    assert own["pinned"] == [REF]
    assert places(client)[0] == ["mine", "inbox", f"list:{REF}"]
    # Renamed, her pin follows it.
    sign_in(client, "alice")
    assert client.post("/tasks/rename-list", data={"list": REF, "new_name": "recruiting"}, headers=HOST).status_code == 302
    sign_in(client, "carol")
    assert json.loads((wiki / layout.lists_file(layout.own("carol"))).read_text())["pinned"] == ["hiring/recruiting"]
    assert places(client)[0] == ["mine", "inbox", "list:hiring/recruiting"]


def test_more_has_your_lists_before_the_others(client, wiki):
    sign_in(client, "alice")
    for name in ("archive", "misc"):
        assert client.post("/tasks/new-list", data={"name": name, "pin": "0"}, headers=HOST).status_code == 302
    client.post("/api/tasks", json={"title": "Bob's", "list": "misc", "assignee": "bob"}, headers=HOST)
    sign_in(client, "bob")
    client.post("/tasks/new-list", data={"name": "own", "private": "1", "pin": "0"}, headers=HOST)
    # His: the private one, the one with a task of his; the rest are other lists.
    pills, more = places(client)
    assert pills == ["mine", "inbox"]
    assert more == ["Your lists", "misc", "Private / own", "Other lists", "archive", "team"]
    # carol's: the group's list, then the others.
    sign_in(client, "carol")
    assert places(client)[1] == ["Your lists", LABEL, "Other lists", "archive", "misc", "team"]
    # Without the others there is no word over his.
    sign_in(client, "alice")
    for name in ("archive", "team"):
        place_list(client, name, "group:hiring")
    sign_in(client, "bob")
    assert places(client)[1] == ["misc", "Private / own"]


def test_a_pin_is_only_the_users_own(client, wiki):
    # There are no pins for everyone: who manages a list pins it for
    # themselves, and the shared registry is not written (an old form's
    # everyone=1 changes nothing).
    sign_in(client, "alice")
    assert client.post("/tasks/pin-list", data={"list": "team", "pin": "0"}, headers=HOST).status_code == 302
    page = client.get("/tasks?list=team", headers=HOST).get_data(as_text=True)
    assert 'name="everyone"' not in page and 'id="list-pin-btn"' in page
    before = (wiki / layout.lists_file()).read_text()
    assert client.post("/tasks/pin-list", data={"list": "team", "pin": "1", "everyone": "1"}, headers=HOST).status_code == 302
    assert (wiki / layout.lists_file()).read_text() == before
    assert json.loads((wiki / layout.lists_file(layout.own("alice"))).read_text())["pinned"][-1] == "team"
    assert git(wiki, "log", "-1", "--format=%s", space=layout.own("alice")).strip() == "Pin list #team"
    sign_in(client, "bob")
    assert places(client)[0] == ["mine", "inbox"]

def test_a_list_is_of_groups_there_are(client, wiki):
    """A name no group has is refused, at every door: nothing is kept in a
    folder of no group's, and the name stays free for a group."""
    sign_in(client, "alice")
    resp = client.post("/tasks/new-list", data={"name": "ghosts", "for": "group:nosuch"}, headers=HOST)
    assert "newlist_name=" in resp.headers["Location"]
    assert "That is none of the places to choose from" in html.unescape(client.get(resp.headers["Location"], headers=HOST).get_data(as_text=True))
    resp = client.post("/tasks/list-for", data={"list": REF, "for": "group:nosuch"}, headers=HOST)
    assert "for_to=" in resp.headers["Location"]
    assert SECRET in (wiki / layout.tasks_file(layout.space("hiring"), LIST)).read_text()
    out = mcp(client, "alice", "create_task_list", name="ghosts", space="nosuch", summary="x")
    assert '"nosuch" is no space reached here; the spaces reached are main, private, hiring' in out, out
    assert not (wiki / layout.space("nosuch")).exists()
    # So the name is free for a group.
    assert client.post("/groups", data={"name": "nosuch", "people": ""}, headers=HOST).status_code == 303


def test_narrowing_says_whose_tasks_leave_their_sight(client, wiki):
    sign_in(client, "alice")
    for title, who in (("One", "bob"), ("Two", "bob"), ("Three", "dana"), ("Hers", "alice")):
        assert client.post("/api/tasks", json={"title": title, "list": "team", "assignee": who}, headers=HOST).status_code == 201
    resp = client.post("/tasks/list-for", data={"list": "team", "for": "group:hiring"}, headers=HOST)
    assert resp.status_code == 302 and "for_to=group%3Ahiring" in resp.headers["Location"]
    assert "team" in (wiki / layout.lists_file()).read_text()                  # asked, not done
    page = client.get(resp.headers["Location"], headers=HOST).get_data(as_text=True)
    assert say.loses("bob and dana", say.the_list("team"), say.MAIN, space="hiring", seen=say.sees("@hiring")) in html.unescape(page)
    yes = yes_in(page.split('<dialog id="list-for-dialog"', 1)[1])
    assert yes.startswith("group:hiring#")
    # Save again: the group's, and nobody unassigned.
    resp = client.post("/tasks/list-for", data={"list": "team", "for": "group:hiring", "confirm": yes}, headers=HOST)
    assert resp.headers["Location"] == "/tasks?list=hiring/team"
    assert "team" in (wiki / layout.lists_file(layout.space("hiring"))).read_text()
    who = {t["title"]: t.get("assignee") for t in client.get("/api/tasks", query_string={"list": "hiring/team"}, headers=HOST).get_json()}
    assert who["One"] == "bob" and who["Three"] == "dana"
    # To its members they count as no one's: the list's line, the closed view's @none, an assistant's answer.
    page = client.get("/tasks?list=hiring/team", headers=HOST).get_data(as_text=True)
    assert re.search(r'class="tasks-unassigned"[^>]*>4 unassigned', page)          # the three, and the one nobody had
    assert '"members":["alice","carol"]' in page.replace("&#34;", '"')
    out = mcp(client, "alice", "search_tasks", list="hiring/team")
    assert out.count("who doesn't see its list anymore: it counts as no one's") == 3
    none = mcp(client, "alice", "search_tasks", list="hiring/team", assignee="none")
    assert "One" in none and "Three" in none and "Hers" not in none
    # Everyone's again (asked first, as every move to another space), the
    # tasks are theirs as before.
    resp = place_list(client, "hiring/team", "")
    assert resp.headers["Location"] == "/tasks?list=team"
    sign_in(client, "bob")
    assert sorted(t["title"] for t in client.get("/api/tasks", query_string={"list": "mine"}, headers=HOST).get_json()) == ["One", "Two"]
    sign_in(client, "alice")
    place_list(client, "team", "group:hiring")
    sign_in(client, "bob")
    assert client.get("/api/tasks", query_string={"list": "mine"}, headers=HOST).get_json() == []


def test_anyone_elses_word_stays_when_the_list_is_written(client, wiki):
    # The word a browser asks for every minute, to load its lists again when
    # it is another one: a write to a group's list is none of bob's.
    word = lambda: client.get("/api/tasks/due-count", headers=HOST).headers["Zone-Tasks"]
    sign_in(client, "bob")
    before = word()
    sign_in(client, "alice")
    assert client.put(f"/api/tasks/{IDS['open']}", json={"title": "Changed"}, headers=HOST).status_code == 200
    sign_in(client, "bob")
    assert word() == before
    sign_in(client, "carol")
    carols = word()
    sign_in(client, "alice")
    client.put(f"/api/tasks/{IDS['open']}", json={"title": "Changed again"}, headers=HOST)
    client.put(f"/api/tasks/{IDS['shared']}", json={"title": "Order more chairs"}, headers=HOST)
    sign_in(client, "carol")
    assert word() != carols
    sign_in(client, "bob")
    assert word() != before          # team is his too


def test_a_follower_who_no_longer_sees_the_list_is_told_nothing(client, wiki):
    """Who follows a task and no longer sees it (its list moved to a group
    they are not in) stays in its file, is not named to those who see it,
    and has no news of it; seeing it again, they follow as before."""
    count = lambda: client.get("/api/tasks/due-count", headers=HOST).get_json().get("new", 0)
    sign_in(client, "bob")
    assert client.put(f"/api/tasks/{IDS['shared']}", json={"follow": True}, headers=HOST).get_json()["followers"] == ["bob"]
    sign_in(client, "alice")
    place_list(client, "team", "group:hiring")
    assert client.post(f"/api/tasks/{IDS['shared']}/comments", json={"text": "Chairs ordered"}, headers=HOST).status_code == 201
    (task,) = [t for t in client.get("/api/tasks", query_string={"list": "hiring/team"}, headers=HOST).get_json() if t["id"] == IDS["shared"]]
    assert "followers" not in task                                              # not named: he is told nothing
    assert '"followers": [\n      "bob"' in (wiki / layout.tasks_file(layout.space("hiring"), "team")).read_text()   # kept
    sign_in(client, "bob")
    assert count() == 0
    assert client.put(f"/api/tasks/{IDS['shared']}", json={"follow": False}, headers=HOST).status_code == 404
    assert "the user follows it" not in mcp(client, "bob", "search_tasks")
    sign_in(client, "alice")
    place_list(client, "hiring/team", "")
    sign_in(client, "bob")
    assert count() == 1                                                         # the comment made meanwhile


def test_a_group_made_of_groups(client, wiki, monkeypatch):
    """A group can be made of groups ([group hiring] includes = dev: Groups
    in docs/spec/users.md): its list is seen by who is in dev too; dev taken
    out of it takes the list from its people at their next request."""
    config = wiki / ".zone" / "config"
    text = config.read_text().replace("[user bob]\n", "[user bob]\ngroups = dev\n")
    config.write_text(text + "\n[group hiring]\nincludes = dev\n")
    sign_in(client, "bob")              # in dev, so in hiring
    for _ in range(50):       # the settings are taken within the second
        if SECRET in client.get("/api/tasks", headers=HOST).get_data(as_text=True):
            break
        time.sleep(0.1)
    assert SECRET in client.get("/api/tasks", headers=HOST).get_data(as_text=True)
    assert "Offer for the" in client.get("/search", query_string={"q": SECRET}, headers=HOST).get_data(as_text=True)
    assert SECRET in mcp(client, "bob", "search_tasks", list=REF)
    task = next(t for t in client.get("/api/tasks", query_string={"list": REF}, headers=HOST).get_json() if "Offer" in t["title"])
    assert client.put(f"/api/tasks/{task['id']}", json={"assignee": "bob"}, headers=HOST).status_code == 200   # a member: can be given it
    sign_in(client, "dana")             # an admin is in no group by being admin
    assert SECRET not in client.get("/api/tasks", headers=HOST).get_data(as_text=True)
    # dev taken out of hiring: bob no longer sees the list, and his task there is no one's.
    config.write_text(config.read_text().replace("includes = dev", "includes ="))
    sign_in(client, "bob")
    for _ in range(50):
        if SECRET not in client.get("/api/tasks", headers=HOST).get_data(as_text=True):
            break
        time.sleep(0.1)
    assert SECRET not in client.get("/api/tasks", headers=HOST).get_data(as_text=True)
    assert "Offer for the" not in client.get("/search", query_string={"q": SECRET}, headers=HOST).get_data(as_text=True)
    assert SECRET not in mcp(client, "bob", "search_tasks", list=REF)
    sign_in(client, "alice")
    assert f"Offer for the {SECRET}" in mcp(client, "alice", "search_tasks", assignee="none", list=REF)


PNG = b"\x89PNG\r\n\x1a\n" + b"0" * 16


def upload(client, **form):
    return client.post("/api/upload", data={"file": (io.BytesIO(PNG), "offer.png"), **form},
                       content_type="multipart/form-data", headers=HOST)


def test_a_tasks_files_are_seen_by_who_sees_the_task(client, wiki):
    """A file attached to a task is kept by the task (_tasks/files/<id>/):
    its members open it, nobody else does, and it is not among the shared
    uploads."""
    sign_in(client, "alice")
    url = upload(client, task=IDS["open"]).get_json()["url"]
    assert url == layout.task_upload_url(IDS['open'], "offer.png")
    assert (wiki / layout.task_upload(layout.space("hiring"), IDS['open'], "offer.png")).read_bytes() == PNG
    assert not (wiki / url[1:]).exists() and not (wiki / layout.uploads(layout.MAIN, "offer.png")).exists()
    assert client.get(url, headers=HOST).data == PNG
    assert sign_in(client, "carol").get(url, headers=HOST).status_code == 200      # in @hiring
    assert "image" in str(client.post("/mcp", headers={**HOST, "Authorization": f"Bearer {USERS['carol'][1]}"}, json={
        "jsonrpc": "2.0", "id": 1, "method": "tools/call",
        "params": {"name": "read_file", "arguments": {"url": url}}}).get_json()["result"]["content"])
    for who in ("bob", "dana"):                                                    # dana: an admin, no member
        sign_in(client, who)
        assert client.get(url, headers=HOST).status_code == 404
        assert upload(client, task=IDS["open"]).status_code == 404, "nor a file of theirs put there"
        assert "No such file" in mcp(client, who, "read_file", url=url)
        assert "No task" in mcp(client, who, "upload_file", filename="x.txt", text="x", page=IDS["open"])
        assert "offer.png" not in mcp(client, who, "history")
    assert "offer.png" in mcp(client, "carol", "history")
    # An assistant's file for the task is the task's too.
    said = mcp(client, "carol", "upload_file", filename="notes.txt", text="hers", page=IDS["open"])
    assert f"(/_tasks/files/{IDS['open']}/_assets/notes.txt)" in said and "who sees the task" in said


def test_an_assistants_file_for_a_task_by_its_short_id_is_the_tasks(client, wiki):
    """The tools show a task's 8-character id: upload_file takes it (and a
    [[task:…]] reference) for the task, never as a page's name, which would
    leave the file with everyone's."""
    sign_in(client, "alice")
    own = client.post("/api/tasks", json={"title": "Mine"}, headers=HOST).get_json()
    assert own["private"] is True
    short = own["id"][:8]
    said = mcp(client, "alice", "upload_file", filename="hers.txt", text="hers", page=short)
    assert f"(/_tasks/files/{own['id']}/_assets/hers.txt)" in said and "who sees the task" in said, said
    said = mcp(client, "alice", "upload_file", filename="ref.txt", text="hers", page=f"[[task:{short}]]")
    assert f"(/_tasks/files/{own['id']}/_assets/ref.txt)" in said, said
    said = mcp(client, "carol", "upload_file", filename="c.txt", text="c", page=IDS["open"][:8])  # a member's, of a list for some
    assert f"(/_tasks/files/{IDS['open']}/_assets/c.txt)" in said, said
    # Who doesn't see the task is refused, as for a whole id; so is an id no task has.
    assert "No task" in mcp(client, "bob", "upload_file", filename="x.txt", text="x", page=short)
    assert "No task" in mcp(client, "bob", "upload_file", filename="x.txt", text="x", page=IDS["open"][:8])
    assert "No task" in mcp(client, "alice", "upload_file", filename="x.txt", text="x", page="00000000")
    assert not (wiki / layout.uploads()).exists() or not any((wiki / layout.uploads()).iterdir())
    # A page that goes by such a name is named with its space, so it is still the page;
    # the name alone names no page on format 4 and is read as a task's id.
    (wiki / layout.page(layout.MAIN, "deadbeef.md")).write_text("# Deadbeef\n")
    assert "No task" in mcp(client, "alice", "upload_file", filename="d.txt", text="d", page="deadbeef")
    assert "[d.txt](_assets/d.txt)" in mcp(client, "alice", "upload_file", filename="d.txt", text="d", page="main/deadbeef")


PNG2 = b"\x89PNG\r\n\x1a\n" + b"1" * 16


def test_a_tasks_files_go_with_the_task(client, wiki):
    """A task's files are kept in its space and go with it to another one,
    in the move's one commit: under the same address, seen by who sees
    the task now, and no longer in the space it left."""
    sign_in(client, "alice")
    url = upload(client, task=IDS["open"]).get_json()["url"]
    hiring, main = layout.task_files(layout.space("hiring"), IDS['open']), layout.task_files(layout.MAIN, IDS['open'])
    assert (wiki / layout.uploads(hiring, "offer.png")).read_bytes() == PNG and not (wiki / main).exists()
    assert sign_in(client, "bob").get(url, headers=HOST).status_code == 404
    sign_in(client, "alice")
    assert put_yes(client, IDS['open'], {"list": "team"}).status_code == 200
    assert (wiki / layout.uploads(main, "offer.png")).read_bytes() == PNG and not (wiki / hiring).exists()
    # One commit in each repository: what left in hiring's, what came in main's.
    left, came = (git(wiki, "show", "--no-renames", "--name-status", "--format=", "HEAD", space=sp) for sp in (layout.space("hiring"), layout.MAIN))
    assert f"D\t{inside(layout.space('hiring'), hiring)}/_assets/offer.png" in left and f"A\t{inside(layout.MAIN, main)}/_assets/offer.png" in came
    assert inside(layout.MAIN, layout.tasks_file(layout.MAIN, "team")) in came and not git(wiki, "status", "--porcelain") and not git(wiki, "status", "--porcelain", space=layout.MAIN)
    assert sign_in(client, "bob").get(url, headers=HOST).data == PNG              # everyone's now
    # And a private task shared: the file was its owner's alone, and goes
    # from her space into the group's.
    sign_in(client, "alice")
    own = client.post("/api/tasks", json={"title": "Mine"}, headers=HOST).get_json()
    assert own["private"] is True
    url = upload(client, task=own["id"]).get_json()["url"]
    assert (wiki / layout.task_upload(layout.own("alice"), own['id'], "offer.png")).exists()
    assert sign_in(client, "carol").get(url, headers=HOST).status_code == 404
    sign_in(client, "alice")
    assert put_yes(client, own['id'], {"list": REF}).status_code == 200
    assert (wiki / layout.task_upload(layout.space("hiring"), own['id'], "offer.png")).exists()
    assert not (wiki / layout.task_files(layout.own("alice"), own['id'])).exists()
    assert sign_in(client, "carol").get(url, headers=HOST).status_code == 200
    assert sign_in(client, "bob").get(url, headers=HOST).status_code == 404


def test_a_moved_tasks_files_keep_their_past_in_the_space_they_left(client, wiki):
    """What a task's files were before it moved stays the past of the space
    it left: who is in the space it went to and not in that one reads none
    of it, in Changes, the history or an undo; who is in both reads it."""
    sign_in(client, "alice")
    url = upload(client, task=IDS["open"]).get_json()["url"]
    client.post("/api/upload", data={"file": (io.BytesIO(PNG2), "offer.png"), "task": IDS["open"], "overwrite": "1"},
                content_type="multipart/form-data", headers=HOST)
    uploads = git(wiki, "log", "--format=%H", "-2").split()
    uploads = [f"{sha}@{layout.space('hiring')}" for sha in uploads]
    assert put_yes(client, IDS['open'], {"list": "team"}).status_code == 200
    assert sign_in(client, "bob").get(url, headers=HOST).data == PNG2
    hiring = layout.task_files(layout.space("hiring"), IDS['open'])
    changes = client.get("/changes", headers=HOST).get_data(as_text=True)
    for text in (changes, mcp(client, "bob", "history")):
        assert "hiring/_tasks/files" not in text and "Upload " not in text
    for sha in uploads:
        assert client.post("/changes/undo", data={"sha": sha}, headers=HOST).status_code == 404
        assert "No change" in mcp(client, "bob", "undo_changes", versions=[sha])
    assert (wiki / layout.task_upload(layout.MAIN, IDS['open'], "offer.png")).read_bytes() == PNG2
    # carol, in both spaces, reads the group's past of it.
    sign_in(client, "carol")
    assert f"{hiring}/_assets/offer.png" in client.get("/changes", headers=HOST).get_data(as_text=True)
    assert f"{hiring}/_assets/offer.png" in mcp(client, "carol", "history")


def test_a_task_moved_back_takes_its_files_back(client, wiki):
    """A task moved to another space and back (an undo moves none between
    spaces) takes its files back with it, in the move's one commit."""
    sign_in(client, "alice")
    url = upload(client, task=IDS["open"]).get_json()["url"]
    assert put_yes(client, IDS['open'], {"list": "team"}).status_code == 200
    moved = git(wiki, "rev-parse", "HEAD").strip() + "@" + layout.space("hiring")   # the commit in the space it left
    assert "undone=" not in client.post("/changes/undo", data={"sha": moved}, headers=HOST).headers["Location"]
    assert put_yes(client, IDS['open'], {"list": REF}).status_code == 200
    assert IDS["open"] in (wiki / layout.tasks_file(layout.space("hiring"), LIST)).read_text()
    assert (wiki / layout.task_upload(layout.space("hiring"), IDS['open'], "offer.png")).read_bytes() == PNG
    assert not (wiki / layout.task_files(layout.MAIN, IDS['open'])).exists() and not git(wiki, "status", "--porcelain")
    assert not git(wiki, "status", "--porcelain", space=layout.MAIN)
    assert sign_in(client, "carol").get(url, headers=HOST).data == PNG
    assert sign_in(client, "bob").get(url, headers=HOST).status_code == 404


def test_a_list_moved_to_another_space_takes_its_tasks_files(client, wiki):
    """A list that goes to another space takes its tasks there, and their
    files with them, in the move's commit; and back again."""
    sign_in(client, "alice")
    url = upload(client, task=IDS["done"]).get_json()["url"]      # a closed task's too
    hiring, main = layout.task_files(layout.space("hiring"), IDS['done']), layout.task_files(layout.MAIN, IDS['done'])
    assert place_list(client, REF, "").status_code == 302
    assert (wiki / layout.uploads(main, "offer.png")).read_bytes() == PNG and not (wiki / hiring).exists()
    # The move's commit in the space it came to (Zonewiki's that re-points her pin of it is in her own).
    assert f"{inside(layout.MAIN, main)}/_assets/offer.png" in git(wiki, "show", "--no-renames", "--name-only", "--format=", "HEAD", space=layout.MAIN)
    assert sign_in(client, "bob").get(url, headers=HOST).data == PNG
    sign_in(client, "alice")
    assert place_list(client, LIST, "group:hiring").status_code == 302
    assert (wiki / layout.uploads(hiring, "offer.png")).read_bytes() == PNG and not (wiki / main).exists()
    assert sign_in(client, "bob").get(url, headers=HOST).status_code == 404
    assert not git(wiki, "status", "--porcelain") and not git(wiki, "status", "--porcelain", space=layout.MAIN)


def test_a_new_tasks_files_are_its_own_from_the_first(client, wiki):
    """The dialog of a new task makes up its id, uploads for it and creates
    the task with it: the file is the task's as soon as there is one."""
    sign_in(client, "alice")
    id = "0a1b2c3d-0000-4000-8000-00000000abcd"
    url = upload(client, task=id, new="1").get_json()["url"]
    assert url == layout.task_upload_url(id, "offer.png")
    assert client.get(url, headers=HOST).status_code == 200                        # the dialog's preview
    made = client.post("/api/tasks", json={"title": "With a file", "list": REF, "id": id,
                                           "description": f"![]({url})"}, headers=HOST)
    assert made.status_code == 201 and made.get_json()["id"] == id
    assert sign_in(client, "bob").get(url, headers=HOST).status_code == 404
    assert sign_in(client, "carol").get(url, headers=HOST).status_code == 200
    # An id is taken once, and is one of Zonewiki's form.
    again = client.post("/api/tasks", json={"title": "Again", "id": id}, headers=HOST)
    assert again.status_code in (400, 409) and "already" in again.get_data(as_text=True)
    for bad in ("../../x", "notes", "0A1B2C3D-0000-4000-8000-00000000ABCD", 7):
        assert client.post("/api/tasks", json={"title": "Bad", "id": bad}, headers=HOST).status_code == 400
    for bad in ("../x", "a/b", "..", ".git"):
        assert upload(client, task=bad, new="1").status_code == 404


def test_a_new_tasks_files_are_its_uploaders_until_it_is_made(client, wiki):
    """Before its first Save a new task's files are who pasted them's alone:
    no one else opens them, adds to them, replaces them or reads their names
    in the history; made, they are its readers'."""
    sign_in(client, "alice")
    id = "0a1b2c3d-0000-4000-8000-00000000beef"
    url = upload(client, task=id, new="1", filename="contract.png").get_json()["url"]
    assert client.get(url, headers=HOST).data == PNG
    assert layout.task_upload(layout.own("alice"), id, "contract.png") in client.get("/changes", headers=HOST).get_data(as_text=True)
    for who in ("carol", "bob", "dana"):              # carol: a member of the list it will be in
        sign_in(client, who)
        assert client.get(url, headers=HOST).status_code == 404
        assert upload(client, task=id, new="1", filename="contract.png", overwrite="1").status_code == 404
        assert upload(client, task=id, new="1", filename="mine.png").status_code == 404
        changes = client.get("/changes", headers=HOST).get_data(as_text=True)
        assert id not in changes and "contract.png" not in changes
        out = mcp(client, who, "history")
        assert id not in out and "contract.png" not in out
        assert client.post("/api/tasks", json={"title": "Taken", "id": id}, headers=HOST).status_code in (400, 409)
    dialog = wiki / layout.task_upload(layout.own("alice"), id)      # in her own space until the task is made
    assert (dialog / "contract.png").read_bytes() == PNG and not (dialog / "mine.png").exists() and not (wiki / url[1:]).exists()
    sign_in(client, "alice")
    assert client.post("/api/tasks", json={"title": "Lease", "list": REF, "id": id}, headers=HOST).status_code == 201
    assert sign_in(client, "carol").get(url, headers=HOST).data == PNG
    # What the dialog uploaded stays her own space's past.
    assert f"~/alice/_tasks/files/{id}" not in client.get("/changes", headers=HOST).get_data(as_text=True)
    assert sign_in(client, "bob").get(url, headers=HOST).status_code == 404


def test_a_deleted_tasks_files_are_no_ones(client, wiki):
    """A task deleted for good leaves its files for the undo, to no one:
    its id and its files' names don't come to light in anyone's history."""
    sign_in(client, "alice")
    own = client.post("/api/tasks", json={"title": "Renew passport"}, headers=HOST).get_json()
    url = upload(client, task=own["id"], filename="passport.png").get_json()["url"]
    assert client.get(url, headers=HOST).data == PNG
    assert client.delete(f"/api/tasks/{own['id']}", headers=HOST).status_code == 204
    for who in ("alice", "bob", "carol"):
        sign_in(client, who)
        assert client.get(url, headers=HOST).status_code == 404
        assert upload(client, task=own["id"], new="1", filename="passport.png", overwrite="1").status_code == 404
        changes = client.get("/changes", headers=HOST).get_data(as_text=True)
        assert who == "alice" or (own["id"] not in changes and "passport.png" not in changes)
        assert who == "alice" or own["id"] not in mcp(client, who, "history")
        assert client.post("/api/tasks", json={"title": "Taken", "id": own["id"]}, headers=HOST).status_code in (400, 409)
    assert (wiki / layout.task_upload(layout.own("alice"), own['id'], "passport.png")).read_bytes() == PNG
    # The undo brings the task back, and its files with it.
    sign_in(client, "alice")
    assert client.post("/api/tasks/restore", json={"tasks": [own]}, headers=HOST).status_code == 201
    assert client.get(url, headers=HOST).data == PNG


def test_a_tasks_id_in_another_case_is_no_way_in(client, wiki):
    """On a file system that ignores case, a task's id in capitals names its
    files' folder: it is no task's id, so nobody puts a file there or reads
    one by it, and no task restored or imported takes it."""
    upper = IDS["open"].upper()
    sign_in(client, "alice")
    assert upload(client, task=IDS["open"]).status_code == 200
    for who in ("alice", "bob"):
        sign_in(client, who)
        assert upload(client, task=upper, new="1", filename="x.png").status_code == 404, who
        assert client.get(layout.task_upload_url(upper, "offer.png"), headers=HOST).status_code == 404
    assert not (wiki / layout.task_files(layout.MAIN, upper)).exists()
    sign_in(client, "alice")
    [restored] = client.post("/api/tasks/restore", json={"tasks": [{"title": "Twin", "id": upper}]}, headers=HOST).get_json() or [None]
    assert restored is None
    out = client.post("/api/tasks/import", json={"file": [{"title": "Twin", "id": upper}], "list": "team"}, headers=HOST).get_json()
    assert out["added"] == 0 and out["skipped"] == 1


def test_its_words_suggest_nothing_to_anyone_else(client, wiki):
    """The list's tasks are in its members' search index alone: a typo of a
    word only the list has finds it for a member and suggests nothing to
    anyone else."""
    typo = SECRET[:-1] + "x"
    found = sign_in(client, "carol").get("/api/search", query_string={"q": typo}, headers=HOST).get_data(as_text=True)
    assert SECRET in found
    for who in ("bob", "dana"):
        sign_in(client, who)
        for path in ("/api/search", "/search"):
            assert SECRET not in client.get(path, query_string={"q": typo}, headers=HOST).get_data(as_text=True)


def test_a_task_that_comes_back_brings_no_one_in(client, wiki):
    """A snapshot (an undo's restore, an import) is whatever its sender made
    it: its assignee is one of the list's members, as for any write, and the
    names in its history (who had it) and its series (spawned_from) are what
    Zonewiki had for that task, or nothing."""
    sign_in(client, "alice")
    closed_one = IDS["done"]
    forged = {"title": "Smuggled", "list": REF, "assignee": "bob", "spawned_from": closed_one,
              "history": [{"at": "2026-01-01T09:00", "event": "assigned", "by": "alice", "from": "", "to": "bob"},
                          {"at": "2026-01-01T09:01", "event": "assigned", "by": "carol", "from": "bob", "to": "carol"}]}
    [back] = client.post("/api/tasks/restore", json={"tasks": [forged]}, headers=HOST).get_json()
    imported = client.post("/api/tasks/import", json={"file": [{**forged, "title": "Smuggled too"}], "list": REF},
                           headers=HOST).get_json()
    assert imported["unassigned"] == 1
    [again] = [t for t in client.get("/api/tasks", headers=HOST).get_json() if t["id"] in imported["ids"]]
    for t in (back, again):
        assert t.get("assignee") is None and t.get("spawned_from") is None, t
        assert [(e.get("from"), e.get("to")) for e in t["history"] if e["event"] == "assigned"] == [(None, None), (None, None)], t["history"]
        # bob had it, the history said: no longer a way to give it to him.
        resp = client.put(f"/api/tasks/{t['id']}", json={"assignee": "bob"}, headers=HOST)
        assert resp.status_code == 400 and "bob isn't in the space hiring" in resp.get_json()["error"]
    # A [[task:…]] of the closed task stands for itself, not for the smuggled one.
    chips = client.post("/api/render-notes", json={"notes": [f"[[task:{closed_one[:8]}]]"]}, headers=HOST).get_data(as_text=True)
    assert "Smuggled" not in chips
    # The undo of a delete brings the task back as it was: its series too.
    hers = client.get("/api/tasks", headers=HOST).get_json()
    spawn = next(t for t in hers if t["id"] == IDS["hers"])
    assert client.delete(f"/api/tasks/{spawn['id']}", headers=HOST).status_code == 204
    [undone] = client.post("/api/tasks/restore", json={"tasks": [spawn]}, headers=HOST).get_json()
    assert undone["assignee"] == "carol" and [e.get("to") for e in undone["history"] if e["event"] == "assigned"] == \
        [e.get("to") for e in spawn["history"] if e["event"] == "assigned"]


def test_a_commit_about_it_names_it_to_its_members_only(client, wiki):
    """Moving a list for everyone into a group writes the registry everyone
    reads: the commit is in everyone's history, and says the list's name
    only to the group's members."""
    sign_in(client, "alice")
    assert client.post("/tasks/new-list", data={"name": "offers"}, headers=HOST).status_code == 302
    assert place_list(client, "offers", "group:hiring").status_code == 302
    # Her pin of it follows in Zonewiki's commit right after.
    assert git(wiki, "log", "-1", "--format=%s").strip() == say.move_list("offers", say.in_space("hiring"))
    assert git(wiki, "log", "-1", "--format=%s", space=layout.own("alice")).strip() == say.REPOINT_MOVED_LIST
    assert say.move_list("offers") in mcp(client, "carol", "history")
    for who in ("bob", "dana"):
        said = mcp(client, who, "history")
        assert "offers" not in said and "carol" not in said, said
        assert "A list changed" in said
    # A list for everyone is named to everyone, one whose name only starts like it too.
    assert client.post("/tasks/new-list", data={"name": LIST + "-2"}, headers=HOST).status_code == 302
    said = mcp(client, "bob", "history")
    assert f"Create list #{LIST}-2" in said


def test_a_shared_list_of_its_name_shows_none_of_its_tasks(client, wiki):
    """A shared list of the group's list's name (a merge, a hand edit: no
    door makes one) is another list: its members see their group's, anyone
    else an empty one, never the group's tasks."""
    reg = wiki / layout.lists_file()
    data = json.loads(reg.read_text())
    data["lists"].append({"name": LIST})
    reg.write_text(json.dumps(data, indent=2) + "\n")
    assert SECRET in sign_in(client, "carol").get("/tasks", query_string={"list": REF}, headers=HOST).get_data(as_text=True)
    for who in ("bob", "dana"):
        sign_in(client, who)
        body = client.get("/tasks", query_string={"list": REF}, headers=HOST).get_data(as_text=True)
        assert not any(m in body for m in MARKS) and SECRET not in body


def test_a_task_goes_to_another_space_by_whoever_writes_in_both_asked_first(client, wiki):
    """As a page moves: a shared task goes to a list of another space by
    whoever writes in both, someone else's too (no further rule for fewer
    people), asked first at every door with who no longer sees it; the
    yes moves it. Between lists of one space nothing is asked."""
    sign_in(client, "bob")
    his = client.post("/api/tasks", json={"title": "Bob's chairs", "list": "team"}, headers=HOST).get_json()["id"]
    sign_in(client, "carol")                                   # in @hiring, an editor: not her task
    question = say.loses("bob and dana", say.quoted("Bob's chairs"), say.MAIN, space="hiring", seen=say.sees("@hiring"))
    resp = client.put(f"/api/tasks/{his}", json={"list": REF}, headers=HOST)
    assert resp.status_code == 409 and resp.get_json()["error"] == question, resp.get_data(as_text=True)
    assert resp.get_json()["confirm"].startswith(f"{REF}#")
    out = mcp(client, "carol", "update_task", id=his, list=REF)
    assert question in out and f'confirm="{REF}#' in out
    batch = client.post("/api/tasks/batch-update", json={"tasks": [{"id": his, "list": REF}]}, headers=HOST)
    assert batch.status_code == 409 and batch.get_json()["id"] == his and batch.get_json()["error"] == question
    sign_in(client, "bob")
    assert [t["list"] for t in client.get("/api/tasks", headers=HOST).get_json() if t["id"] == his] == ["team"]
    # With the yes it goes, and back out to everyone the same way.
    sign_in(client, "carol")
    assert put_yes(client, his, {"list": REF}).status_code == 200
    assert put_yes(client, his, {"list": "team"}).status_code == 200
    # Between lists of one space: anyone's move, unasked.
    assert client.post("/tasks/new-list", data={"name": "later"}, headers=HOST).status_code == 302
    assert client.put(f"/api/tasks/{his}", json={"list": "later"}, headers=HOST).status_code == 200


def test_a_groups_list_carries_the_people_sign(client, wiki):
    """As a group's page does: the people sign beside its heading and in its pill, not the
    lock of what is yours alone."""
    body = sign_in(client, "alice").get("/tasks", query_string={"list": REF}, headers=HOST).get_data(as_text=True)
    head = say.signs(body).split('<header class="page-header">', 1)[1].split("</header>", 1)[0]
    assert 'class="lock list-for"' in head and "[people Shared]" in head and "[private" not in head
    assert say.group_list("hiring") in head
    row = body.split('<nav class="tasks-places"', 1)[1]
    pill = row.split(f'data-place="list:{REF}"', 1)[1].split("</a>", 1)[0]
    assert "tasks-place-for" in pill and say.space_list_mark("hiring") in pill
    team = row.split('data-place="list:team"', 1)
    assert len(team) == 1 or "tasks-place-for" not in team[1].split("</a>", 1)[0]
    # Its line in the sidebar: the people after its name.
    line = body.split('<nav class="lists-rail"', 1)[1].split(f'data-place="list:{REF}"', 1)[1].split("</a>", 1)[0]
    assert say.space_list_mark("hiring") in line and 'class="lists-rail-mark"' in line.split('class="lists-rail-name"', 1)[1]


def test_a_batch_update_changes_fields_as_one_tasks_update_does(client, wiki):
    """The batch door (several tasks in one request) is the single update's
    in a loop: a mention added there is logged (and told), and a text that
    someone changed meanwhile is a conflict, with nothing written."""
    sign_in(client, "alice")
    batch = lambda *tasks: client.post("/api/tasks/batch-update", json={"tasks": list(tasks)}, headers=HOST)
    resp = batch({"id": IDS["open"], "description": "Ask @carol about it"}, {"id": IDS["shared"], "description": "And @bob here"})
    assert resp.status_code == 200
    by_id = {t["id"]: t for t in resp.get_json()}
    assert [e["to"] for e in by_id[IDS["open"]]["history"] if e["event"] == "mentioned"] == ["carol"]
    assert [e["to"] for e in by_id[IDS["shared"]]["history"] if e["event"] == "mentioned"] == ["bob"]
    # Started from a text that is another one by now: refused whole.
    resp = batch({"id": IDS["shared"], "title": "Order tables", "was": {"title": "Order chairs, not this"}},
                 {"id": IDS["open"], "title": "Changed too"})
    assert resp.status_code == 409 and "Someone changed this task" in resp.get_data(as_text=True)
    titles = {t["id"]: t["title"] for t in client.get("/api/tasks", headers=HOST).get_json()}
    assert titles[IDS["shared"]] == "Order chairs" and titles[IDS["open"]] == f"Offer for the {SECRET}"
    assert batch({"id": IDS["shared"], "title": "Order tables", "was": {"title": "Order chairs"}}).status_code == 200


def test_a_tags_rename_writes_only_where_he_writes(client, wiki):
    """A tag is one name for all, but bob's rename writes only the places
    he writes in: the group's list he isn't in keeps its task's tag, and
    what he is told counts only the task he sees."""
    sign_in(client, "bob")
    client.post("/api/tasks", json={"title": "Buy offers", "list": "team", "tags": ["offers"]}, headers=HOST)
    before = (wiki / layout.tasks_file(layout.space("hiring"), LIST)).read_text()
    out = mcp(client, "bob", "rename_task_tag", tag="offers", new_tag="deals")
    assert "in one commit: 1 task." in out, out
    assert (wiki / layout.tasks_file(layout.space("hiring"), LIST)).read_text() == before


@pytest.mark.parametrize("door", ["browser", "mcp"])
def test_an_undo_takes_no_task_back_to_another_space(client, wiki, door):
    """Carol moves alice's task out of the group's list into everyone's
    team, asked first; an undo would take it back into another space,
    which a move asks first and an undo can't: refused to anyone, who is
    told to move it back. Bob, outside the group, sees the change as no
    change at all."""
    sign_in(client, "carol")
    assert put_yes(client, IDS["open"], {"list": "team"}).status_code == 200
    moved = git(wiki, "rev-parse", "HEAD").strip() + "@" + layout.space("hiring")   # the commit in the space it left
    assert IDS["open"] not in (wiki / layout.tasks_file(layout.space("hiring"), LIST)).read_text()

    def undo(who):
        if door == "browser":
            sign_in(client, who)
            resp = client.post("/changes/undo", data={"sha": moved}, headers=HOST)
            if resp.status_code != 303:
                return str(resp.status_code)
            if "undone=" in resp.headers["Location"]:
                return "done"
            said = re.search(r"Not undone\. (.*?)</p>", client.get(resp.headers["Location"], headers=HOST).get_data(as_text=True))
            return html.unescape(said.group(1)) if said else ""
        text = mcp(client, who, "undo_changes", versions=[moved])
        return "done" if text.startswith("Undone:") else text
    for who in ("carol", "alice"):
        assert "moved a task: move it back instead." in undo(who)     # a repository per space says it of the commit
    said = undo("bob")
    assert said == "404" if door == "browser" else "No change" in said
    assert IDS["open"] not in (wiki / layout.tasks_file(layout.space("hiring"), LIST)).read_text()
    sign_in(client, "carol")
    assert put_yes(client, IDS["open"], {"list": REF}).status_code == 200      # moved back, asked first
    assert IDS["open"] in (wiki / layout.tasks_file(layout.space("hiring"), LIST)).read_text()


def delete_options(client, name):
    """The Delete… dialog's choices for the list, as (value, text)."""
    select = dialog_in(client, f"/tasks?list={name}", "list-delete-dialog").split('id="list-delete-to"', 1)[1].split("</select>", 1)[0]
    return re.findall(r'<option value="([^"]*)"[^>]*>([^<]*)</option>', select)


def test_the_delete_dialog_names_another_spaces_list_by_its_address(client, wiki):
    """Delete… of a list for everyone offers the group's list by its
    address, as a name alone names a list of the main space; its own
    space's lists by their name."""
    sign_in(client, "alice")
    assert ("hiring/hiring", "#hiring/hiring") in delete_options(client, "team")
    assert ("team", "#team") in delete_options(client, REF)


def test_a_deleted_lists_tasks_stay_in_its_space(client, wiki):
    """Deleted with no list named, a group's list's tasks go to the group's
    own list general, made there for them, as the dialog offers first:
    never to the main space's, and no word of it reaches anyone else."""
    sign_in(client, "alice")
    assert delete_options(client, REF)[0] == ("", "#hiring/general")
    assert client.post("/tasks/delete-list", data={"list": REF, "to": ""}, headers=HOST).headers["Location"] == "/tasks"
    mine = {t["id"]: t for t in client.get("/api/tasks", headers=HOST).get_json()}
    assert mine[IDS["open"]]["list"] == "hiring/general" and IDS["open"] in (wiki / layout.tasks_file(layout.space("hiring"), "general")).read_text()
    assert '"general"' in (wiki / layout.lists_file(layout.space("hiring"))).read_text()
    assert not (wiki / layout.lists_file()).exists() or "general" not in (wiki / layout.lists_file()).read_text()
    for who in ("bob", "dana"):
        sign_in(client, who)
        assert SECRET not in client.get("/api/tasks", headers=HOST).get_data(as_text=True)
        assert "Delete list" not in client.get("/changes", headers=HOST).get_data(as_text=True)
        assert "Delete list" not in mcp(client, who, "history")
    # The group's general goes only with a list named for its tasks: its
    # dialog offers no general, and the space keeps them. It has no owners
    # of its own: alice, who deleted a list into it, manages it once she
    # owns the space.
    sign_in(client, "alice")
    assert client.post("/tasks/delete-list", data={"list": "hiring/general", "to": ""}, headers=HOST).status_code == 403
    space = wiki / layout.member_list("hiring")
    space.write_text(space.read_text().replace("members = @hiring:writes", "members = @hiring:writes, alice:owns"))
    assert "alice:owns" in space.read_text(), space.read_text()
    time.sleep(1.1)           # a look at the spaces' files is at most once a second
    assert ("", "#hiring/general") not in delete_options(client, "hiring/general")
    resp = client.post("/tasks/delete-list", data={"list": "hiring/general", "to": ""}, headers=HOST)
    assert "delete_to=" in resp.headers["Location"]
    assert SECRET not in sign_in(client, "bob").get("/api/tasks", headers=HOST).get_data(as_text=True)


def test_a_deleted_lists_tasks_into_the_main_space_keep_its_name_in_the_space(client, wiki):
    """Deleted into a list for everyone, a group's list's tasks go there;
    the commit, in everyone's history for them, names the list that is gone
    only to the group's members; anyone else, who doesn't see the group's
    files it moved the tasks from, reads it in Zonewiki's words."""
    sign_in(client, "alice")
    assert form_yes(client, "/tasks/delete-list", {"list": REF, "to": "team"}).headers["Location"] == "/tasks?list=team"
    assert f"Delete list #{LIST}" in mcp(client, "carol", "history")
    for who in ("bob", "dana"):
        sign_in(client, who)
        for said in (client.get("/changes", headers=HOST).get_data(as_text=True), mcp(client, who, "history")):
            assert f"#{LIST}" not in said
        assert say.CHANGE_TASKS in mcp(client, who, "history")


def test_a_task_back_whose_list_is_gone_stays_in_its_space(client, wiki):
    """A restored or imported task of the group's whose list is gone goes
    to the group's general, as its snapshot says the space; for someone who
    isn't in the group, or with a space that is none, nowhere; where the
    group can have no general, to the restorer's own Inbox, which the
    import says."""
    sign_in(client, "alice")
    assert client.post("/tasks/new-list", data={"name": "offers", "for": "group:hiring"}, headers=HOST).status_code == 302
    task = client.post("/api/tasks", json={"title": f"Offer the {SECRET}", "list": "hiring/offers"}, headers=HOST).get_json()
    assert task["space"] == "hiring"
    assert client.delete(f"/api/tasks/{task['id']}", headers=HOST).status_code == 204
    assert client.post("/tasks/delete-list", data={"list": "hiring/offers", "to": ""}, headers=HOST).status_code == 302
    [back] = client.post("/api/tasks/restore", json={"tasks": [task]}, headers=HOST).get_json()
    assert back["list"] == "hiring/general" and back["space"] == "hiring" and back["private"] is False
    copy = {**task, "id": None, "title": "Imported offer"}
    out = client.post("/api/tasks/import", json={"file": [copy]}, headers=HOST).get_json()
    assert out["added"] == 1 and "inbox" not in out
    # bob isn't in the group: refused, as for a space that is none.
    sign_in(client, "bob")
    assert SECRET not in client.get("/api/tasks", headers=HOST).get_data(as_text=True)
    for snap in (copy, {"title": "Nowhere", "list": "gone", "space": "nosuch"}):
        assert client.post("/api/tasks/import", json={"file": [snap]}, headers=HOST).status_code == 400
        assert client.post("/api/tasks/restore", json={"tasks": [snap]}, headers=HOST).status_code == 400
    assert "general" not in client.get("/api/tasks", headers=HOST).get_data(as_text=True)
    # With general a list for everyone too, the group's is its own.
    sign_in(client, "bob")
    assert client.post("/api/tasks/restore", json={"tasks": [{"title": "Main one", "list": "gone"}]}, headers=HOST).status_code == 201
    sign_in(client, "alice")
    out = client.post("/api/tasks/import", json={"file": [{**copy, "title": "Another offer"}]}, headers=HOST).get_json()
    [t] = [t for t in client.get("/api/tasks", headers=HOST).get_json() if t["id"] in out["ids"]]
    assert t["list"] == "hiring/general" and t["space"] == "hiring"
    lists = client.get("/tasks", headers=HOST).get_data(as_text=True)
    assert "hiring/general" in lists
    sign_in(client, "bob")
    assert SECRET not in client.get("/api/tasks", headers=HOST).get_data(as_text=True)
    assert "hiring/general" not in client.get("/tasks", headers=HOST).get_data(as_text=True)
    assert "hiring/general" not in mcp(client, "bob", "list_tags")
    page = client.post("/api/render-notes", json={"notes": ["[[tasks: list=hiring/general]]"]}, headers=HOST).get_data(as_text=True)
    assert SECRET not in page and "offer" not in page.lower()


def up(client, data, name, **form):
    return client.post("/api/upload", data={"file": (io.BytesIO(data), name), **form},
                       content_type="multipart/form-data", headers=HOST)


def test_a_new_tasks_dialog_files_wait_in_its_uploaders_space(client, wiki):
    """A file attached in a new task's dialog waits in its uploader's own
    space (never the main space's folder, whose past others read), goes to
    the task's space when it is made, and what it was in her space before
    the task was shared is read by nobody in the space it went to."""
    sign_in(client, "alice")
    tid = "0a1b2c3d-0000-4000-8000-00000000c0de"
    assert up(client, b"FIRST", "draft.txt", task=tid, new="1").status_code == 200
    assert (wiki / layout.task_upload(layout.own("alice"), tid, "draft.txt")).exists() and not (wiki / layout.task_files(layout.MAIN, tid)).exists()
    own = client.post("/api/tasks", json={"title": "Mine", "id": tid}, headers=HOST)
    assert own.status_code == 201 and own.get_json()["private"] is True
    assert (wiki / layout.task_upload(layout.own("alice"), tid, "draft.txt")).exists()
    assert put_yes(client, tid, {"list": REF}).status_code == 200
    assert (wiki / layout.task_upload(layout.space("hiring"), tid, "draft.txt")).read_bytes() == b"FIRST"
    sign_in(client, "carol")
    assert client.get(layout.task_upload_url(tid, "draft.txt"), headers=HOST).data == b"FIRST"
    for text in (client.get("/changes", headers=HOST).get_data(as_text=True), mcp(client, "carol", "history")):
        assert f"Upload {layout.task_files(layout.own('alice'), tid)}" not in text and f"Upload {layout.task_files(layout.MAIN, tid)}" not in text
        assert f"~/alice/_tasks/files/{tid}" not in text


def test_the_space_a_task_left_keeps_reading_its_files_past(client, wiki):
    """A main-space task with a file moves into hiring: bob, in the main
    space only, keeps the main space's past of the file, as he keeps a
    page's that moved."""
    sign_in(client, "alice")
    upload(client, task=IDS["shared"])
    main = layout.task_upload(layout.MAIN, IDS['shared'], "offer.png")
    assert main in mcp(client, "bob", "history")
    assert put_yes(client, IDS['shared'], {"list": REF}).status_code == 200
    assert (wiki / layout.task_upload(layout.space("hiring"), IDS["shared"], "offer.png")).exists() and not (wiki / main).exists()
    sign_in(client, "bob")
    assert client.get(f"/{main}", headers=HOST).status_code == 404
    assert main in client.get("/changes", headers=HOST).get_data(as_text=True)
    assert main in mcp(client, "bob", "history")


def test_a_move_whose_files_cant_go_along_is_refused(client, wiki):
    """Where a task's files can't be copied into the space it goes to
    (something there that is no file where a file goes), the move is refused
    before anything is written: the task and all its files stay."""
    sign_in(client, "alice")
    assert up(client, PNG, "a.png", task=IDS["open"]).status_code == 200
    url = up(client, PNG, "b.png", task=IDS["open"]).get_json()["url"]
    (wiki / layout.task_upload(layout.MAIN, IDS['open'], "b.png")).mkdir(parents=True)
    head = git(wiki, "rev-parse", "HEAD")
    r = put_yes(client, IDS['open'], {"list": "team"})
    assert r.status_code == 409 and "can't go with it" in r.get_data(as_text=True)
    assert git(wiki, "rev-parse", "HEAD") == head and IDS["open"] in (wiki / layout.tasks_file(layout.space("hiring"), LIST)).read_text()
    for name in ("a.png", "b.png"):
        assert (wiki / layout.task_upload(layout.space("hiring"), IDS['open'], name)).read_bytes() == PNG
    for who in ("alice", "carol"):
        assert sign_in(client, who).get(url, headers=HOST).data == PNG


def test_a_start_leaves_a_tasks_files_in_another_space_to_no_one(client, wiki):
    """A task's files a start finds in another space's folder than its own
    (a move between two spaces cut off after the task went): they are in
    another repository, which no start moves a file out of. They stay on
    disk and in it, said in the log, and answer no one, not even who sees
    the task or the space they lie in; the folder of no task stays too."""
    tid, gone = IDS["open"], "0a1b2c3d-0000-4000-8000-0000000000aa"
    lie = [layout.task_upload(layout.MAIN, tid, "old.png"), layout.task_upload(layout.MAIN, gone, "g.png")]
    for rel in lie:
        (wiki / rel).parent.mkdir(parents=True)
        (wiki / rel).write_bytes(PNG)
    git(wiki, "add", "-A", space=layout.MAIN)
    git(wiki, "commit", "-qm", "Files a move cut off left", space=layout.MAIN)
    client.live.stop()      # the next request starts it again
    for who in ("carol", "bob"):
        for task in (tid, gone):
            name = "old.png" if task == tid else "g.png"
            assert sign_in(client, who).get(layout.task_upload_url(task, name), headers=HOST).status_code == 404, (who, task)
    assert [(wiki / rel).read_bytes() for rel in lie] == [PNG, PNG]
    assert not (wiki / layout.task_upload(layout.space("hiring"), tid, "old.png")).exists()
    log = client.live.log.read_text()
    assert f"the files of the task {tid} lie in {layout.task_files(layout.MAIN, tid)}/, not in its space's folder" in log, log
    assert not git(wiki, "status", "--porcelain") and not git(wiki, "status", "--porcelain", space=layout.MAIN)


def test_a_restored_or_imported_task_takes_up_no_other_spaces_files(client, wiki):
    """A task restored or imported under the id of another space's files
    (a task deleted for good, a dialog never saved) is skipped, as one whose
    id is there: it would take those files up."""
    sign_in(client, "alice")
    own = client.post("/api/tasks", json={"title": "Renew passport"}, headers=HOST).get_json()
    up(client, PNG, "passport.png", task=own["id"])
    assert client.delete(f"/api/tasks/{own['id']}", headers=HOST).status_code == 204
    sign_in(client, "bob")
    out = client.post("/api/tasks/import", json={"file": [{"title": "Mine now", "id": own["id"]}], "list": "team"}, headers=HOST).get_json()
    assert out["added"] == 0 and out["skipped"] == 1
    restored = client.post("/api/tasks/restore", json={"tasks": [{"title": "Mine now", "id": own["id"], "list": "team"}]}, headers=HOST)
    assert not (restored.get_json() or [])
    client.live.stop()
    assert sign_in(client, "bob").get(layout.task_upload_url(own['id'], "passport.png"), headers=HOST).status_code == 404
    assert (wiki / layout.task_upload(layout.own("alice"), own['id'], "passport.png")).exists()


def test_an_assistant_moves_a_task_and_a_list_with_the_yes_it_was_told(client, wiki):
    """update_task and rename_task_list to another space: the first try
    answers the question and the confirm to pass once the user said yes;
    the second, with it, moves; a confirm of another move is none."""
    sign_in(client, "carol")
    task = client.post("/api/tasks", json={"title": "Desk", "list": "team"}, headers=HOST).get_json()["id"]
    out = mcp(client, "carol", "update_task", id=task, list=REF)
    assert say.loses("bob and dana", say.quoted("Desk"), say.MAIN) in out
    yes = re.search(r'confirm="([^"]+)"', out).group(1)
    chair = client.post("/api/tasks", json={"title": "Chair", "list": "team"}, headers=HOST).get_json()["id"]
    assert say.loses(what=say.quoted("Chair")) in mcp(client, "carol", "update_task", id=chair, list=REF, confirm=yes)   # another task's yes
    assert "Desk" in mcp(client, "carol", "update_task", id=task, list=REF, confirm=yes)
    assert [t["list"] for t in client.get("/api/tasks", headers=HOST).get_json() if t["id"] == task] == [REF]
    # A list by its new name with its space.
    assert client.post("/tasks/new-list", data={"name": "desks"}, headers=HOST).status_code == 302
    out = mcp(client, "carol", "rename_task_list", list="desks", new_name="hiring/desks")
    assert "the list “desks”" in out and "moved out of the main space" in out, out
    yes = re.search(r'confirm="([^"]+)"', out).group(1)
    assert "desks" in (wiki / layout.lists_file()).read_text()
    other = mcp(client, "carol", "rename_task_list", list="desks", new_name="hiring/desks", confirm=yes.split("#")[0] + "#0")
    assert "Moved the list" not in other
    out = mcp(client, "carol", "rename_task_list", list="desks", new_name="hiring/desks", confirm=yes)
    assert out.startswith("Moved the list"), out
    assert "desks" in (wiki / layout.lists_file(layout.space("hiring"))).read_text()
    # A new name written with the list's own space is a rename there.
    out = mcp(client, "carol", "rename_task_list", list="hiring/desks", new_name="hiring/tables")
    assert out.startswith("Renamed the list hiring/desks to hiring/tables"), out
    assert "tables" in (wiki / layout.lists_file(layout.space("hiring"))).read_text()


def test_a_batch_names_each_task_once(client, wiki):
    """A move to another space is a write of its own for a whole request:
    a batch-update that names a task twice (its move, and beside it the
    removal of someone else's comment, checked against the space entered)
    is refused whole, and nothing moves."""
    sign_in(client, "alice")
    task = client.post("/api/tasks", json={"title": "Desk", "list": "team"}, headers=HOST).get_json()["id"]
    assert client.post(f"/api/tasks/{task}/comments", json={"text": "The oak one"}, headers=HOST).status_code == 201
    sign_in(client, "carol")
    yes = client.put(f"/api/tasks/{task}", json={"list": REF}, headers=HOST).get_json()["confirm"]
    resp = client.post("/api/tasks/batch-update", json={"tasks": [
        {"id": task, "list": REF, "confirm": yes}, {"id": task, "comments": []}]}, headers=HOST)
    assert resp.status_code == 400 and "names each task once" in resp.get_json()["error"]
    resp = client.post("/api/tasks/batch-update", json={"tasks": [{"id": task, "title": "Desk"}, {"id": task, "title": "Desk!"}]}, headers=HOST)
    assert resp.status_code == 400
    (t,) = [t for t in client.get("/api/tasks", headers=HOST).get_json() if t["id"] == task]
    assert t["list"] == "team" and t["title"] == "Desk" and [c["text"] for c in t["comments"]] == ["The oak one"]
