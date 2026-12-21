"""Private pages and tasks (docs/spec/users.md): alice's private page,
upload, draft and tasks are hers alone, and what she does with her own
(notes, uploads, moves, tasks made private or shared) keeps them so.

The wiki here is the one tests/test_places.py probes as a user's place:
every route and tool, asked by bob for a word of hers. This module holds
the cases a probe doesn't make."""

import datetime
import html
import json
import re
import subprocess
from io import BytesIO
from urllib.parse import unquote

import pytest

from tests import layout
from tests import said as say
from tests import settings
from tests.conftest import (HOST, confirm_of, content_hash, git_setup, make_space_repo, move_yes, promote_yes, put_yes,
                            write_page)


# In alice's private pages only: no response to bob may contain it. The
# requests search for QUERY, which a response may echo.
SECRET = "quokkaflute"
QUERY = "zebracorn"
DIARY = layout.own("alice", "diary")
SNEAK = "~/bob/home/../../alice/home/diary"   # the diary, by way of bob's own folder
NOTE = layout.own("alice", "2026-10-27_09-00-00_idea")   # her note
HERS = layout.own("alice")   # her space's folder, a repository of its own

USERS = {"alice": ("alice-pw", "alice-token"), "bob": ("bob-pw", "bob-token")}


# alice's private tasks: open (linking to the shared page plans, which
# refers to it), completed this year, archived.
TASK_ID = "a11ce000-0000-4000-8000-000000000001"
DONE_ID = "a11ce000-0000-4000-8000-000000000002"
OLD_ID = "a11ce000-0000-4000-8000-000000000003"
INBOX_ID = "a11ce000-0000-4000-8000-000000000004"      # in no list: in her Inbox
HER_TASKS = (TASK_ID, DONE_ID, OLD_ID, INBOX_ID)
COMMENT_ID = "c0ffee01"


def names_year(text, year):
    """Whether text names the year: the digits on their own, as a file's
    name, a date or a list of years has them, not inside a longer run of hex
    digits (a commit's hash can hold any four)."""
    return re.search(rf"(?<![0-9a-f]){year}(?![0-9a-f])", text) is not None


def private_task(id, title, closed_at=None):
    return {"id": id, "title": f"{title} {SECRET} {QUERY}", "description": f"{QUERY} {SECRET} for [[/main/plans]]\n\n- [ ] Step",
            "tags": [f"{QUERY}-{SECRET}", "secretlist"], "list": "secretlist", "start_date": None, "due_date": "2026-01-01",
            "created_at": "2026-01-01T10:00:00", "closed_at": closed_at, "wont_do": False, "keep": False,
            "last_done": None, "sort_order": None, "recurrence": {"type": "weekly", "interval": 1, "from": "due"},
            "spawned_from": None, "history": [],
            "comments": [{"id": COMMENT_ID, "at": "2026-01-02T10:00", "by": "alice", "text": SECRET}]}


def git(wiki, *args):
    return subprocess.run(["git", *args], cwd=wiki, capture_output=True, text=True, check=True,
                          env=settings.GIT_ENV).stdout.strip()


def make_wiki(git_wiki_dir, monkeypatch):
    """alice's private pages, committed (the diary, a note; an old
    page, deleted) and not (a draft); a shared page linking to the diary,
    which links back."""
    monkeypatch.setattr(settings, "USERS", dict(USERS))
    w = git_wiki_dir
    make_space_repo(w, HERS)
    (w / layout.uploads(layout.own("alice"))).mkdir(parents=True)
    (w / f"{DIARY}.md").write_text(
        f"---\ntags: [{QUERY}-{SECRET}]\n---\n# Diary {SECRET}\n\n{QUERY} {SECRET} with [[/main/plans]].\n\n- [ ] Call\n")
    (w / layout.own("alice", "old.md")).write_text(f"# Old {SECRET}\n\n{QUERY} {SECRET}\n")
    (w / f"{NOTE}.md").write_text(f"# Idea {SECRET}\n\n{QUERY} {SECRET}\n")
    (w / layout.uploads(layout.own("alice"), "photo.png")).write_bytes(SECRET.encode())
    # Names git quotes where it lists files without -z (a letter outside
    # ASCII, a space): read as a path, such a quoted name named no private
    # folder, and Changes showed it to everyone.
    (w / layout.uploads(layout.own("alice"), f"{SECRET} März.pdf")).write_bytes(b"%PDF-1.4\n")
    (w / layout.own("alice", f"{SECRET}-geständnis.md")).write_text(f"# Geständnis {SECRET}\n")
    (w / layout.page(layout.MAIN, "plans.md")).write_text(f"# Plans\n\nSee [[/{DIARY}]] and [[/{DIARY}|my diary]].\n\n- [[task:{TASK_ID[:8]}]]\n")
    # Her tasks: a private list of hers, pinned, a page that shows it and
    # one of her tags, her tasks in that list, and one in her Inbox (in no
    # list). A shared list, team, for the tasks everyone sees. The registries
    # are this Zonewiki's (version 2): a start changes and commits nothing.
    (w / layout.own("alice", "deck.md")).write_text(
        f"# My tasks {SECRET}\n\n[[tasks: list=secretlist]]\n\n[[tasks: tag=secretlist]]\n")
    tasks = w / layout.tasks(layout.own("alice"))
    tasks.mkdir(parents=True)
    (w / layout.lists_file(layout.own("alice"))).write_text(
        '{\n  "lists": [\n    {"name": "secretlist"}\n  ],\n'
        '  "pinned": ["private/secretlist"]\n}\n')
    (w / layout.tasks()).mkdir(exist_ok=True)
    (w / layout.lists_file()).write_text('{\n  "lists": [\n    {"name": "team"}\n  ]\n}\n')
    # Her closed tasks as Zonewiki files them: this month's, and an earlier month's.
    this_month = datetime.date.today().strftime("%Y-%m")
    inbox = {k: v for k, v in private_task(INBOX_ID, "Inbox").items() if k != "list"}
    # Each list's tasks in its folder, those in no list (her Inbox) beside the registry.
    (w / layout.tasks_file(layout.own("alice"))).write_text(json.dumps([inbox], indent=2) + "\n")
    (w / layout.closed_file(layout.own("alice"))).write_text("[]\n")
    hers = w / layout.list_dir(layout.own("alice"), "secretlist")
    hers.mkdir(parents=True)
    (hers / "tasks.json").write_text(json.dumps([private_task(TASK_ID, "Task")], indent=2) + "\n")
    (hers / "closed.json").write_text(
        json.dumps([private_task(DONE_ID, "Done", f"{this_month}-01T10:00:00")], indent=2) + "\n")
    (hers / "closed-2001-01.json").write_text(
        json.dumps([private_task(OLD_ID, "Old", "2001-01-05T10:00:00")], indent=2) + "\n")
    # A file of one of her tasks: kept in the task's space, her own, seen by
    # who sees the task.
    (w / layout.task_upload(layout.own("alice"), TASK_ID)).mkdir(parents=True)
    (w / layout.task_upload(layout.own("alice"), TASK_ID, "photo.png")).write_bytes(SECRET.encode())
    git(w / layout.MAIN, "add", "-A")
    git(w / layout.MAIN, "commit", "-q", "-m", "Plans")
    git(w / HERS, "add", "-A")
    git(w / HERS, "commit", "-q", "-m", "Alice's pages")
    git(w / HERS, "rm", "-q", "old.md", f"{SECRET}-geständnis.md")
    git(w / HERS, "commit", "-q", "-m", "Delete ~/alice/home/old")
    (w / layout.own("alice", "draft.md")).write_text(f"# Draft {SECRET}\n\n{QUERY} {SECRET}\n")
    # Changes she left on the shared page in conflict (the editor's save on leaving).
    (w / ".zone/drafts/alice/main").mkdir(parents=True)
    (w / ".zone/drafts/alice/main/plans.json").write_text(json.dumps(
        {"content": f"# Plans {SECRET}\n", "base": "# Plans\n", "at": datetime.datetime.now().isoformat() + "Z"}))
    return w


@pytest.fixture()
def wiki(git_wiki_dir, monkeypatch):
    return make_wiki(git_wiki_dir, monkeypatch)


@pytest.fixture()
def bob(client, wiki):
    client.post("/login", data={"username": "bob", "password": "bob-pw"}, headers=HOST)
    return client


def _tasks_seed_only(wiki, user):
    """A user's _tasks folder as a start leaves it (My tasks' tabs,
    mineseed.go): their registry alone, with no list in it. Its text."""
    folder = wiki / layout.tasks(layout.own(user))
    assert sorted(p.name for p in folder.iterdir()) == ["lists.json"], "a task or list of theirs"
    text = (folder / "lists.json").read_text()
    reg = json.loads(text)
    assert set(reg) == {"lists", "mine", "mine_tabs"} and reg["lists"] == [], text
    return text


def shared_tasks(wiki):
    """The shared open tasks' files as text ("" while there is none): the
    Inbox's and each list's."""
    return open_tasks(wiki / layout.tasks())


def open_tasks(folder):
    """The open tasks' files of a _tasks folder as text: those of no list
    and each list's (lists/<name>/tasks.json)."""
    return "".join(p.read_text() for p in sorted(folder.rglob("tasks.json")))


def her_tasks(wiki):
    """alice's open tasks' files as text."""
    return open_tasks(wiki / layout.tasks(layout.own("alice")))


def sha(wiki):
    return git(wiki / HERS, "log", "-n1", "--format=%H", "--", "diary.md")


def test_a_link_in_the_wiki_is_no_page(bob, client, wiki):
    """A symlink made on the host is no page (safePath, iterPages): a shared
    name that links to alice's diary, a folder that links to her folder and
    a link to Zonewiki's settings file lead to nothing by any door, search
    reads none of them, and nothing is written through them."""
    (wiki / layout.MAIN / "leak.md").symlink_to(wiki / f"{DIARY}.md")
    (wiki / layout.MAIN / "peek").symlink_to(wiki / layout.own("alice"))
    (wiki / layout.MAIN / "settings.md").symlink_to(wiki / ".zone/config")
    for path in ("/page/main/leak", "/page/main/peek/diary", "/page/main/settings", "/edit/main/leak", "/edit/main/peek/diary",
                 "/history/main/leak", "/api/page-preview/main/leak", "/api/page-preview/main/peek/diary"):
        resp = bob.get(path, headers=HOST)
        body = resp.get_data(as_text=True)
        assert resp.status_code in (400, 404) and SECRET not in body and "[user " not in body, (path, resp.status_code)
    for path, kwargs in (("/api/pages", {}), ("/api/pages-list", {}), ("/api/search", {"query_string": {"q": QUERY}}),
                         ("/search", {"query_string": {"q": QUERY}})):
        body = bob.get(path, headers=HOST, **kwargs).get_data(as_text=True)
        assert SECRET not in body and "leak" not in body and "peek" not in body, path
    # The links are files git doesn't have yet, listed by their own names, not by what they lead to.
    assert SECRET not in bob.get("/uncommitted", headers=HOST).get_data(as_text=True)
    for tool, args in (("read_page", {"slug": "main/leak"}), ("read_page", {"slug": "main/peek/diary"}),
                       ("search_wiki", {"query": QUERY}), ("list_pages", {})):
        text = mcp(client, tool, **args)
        assert SECRET not in text and "peek/diary" not in text.replace(args.get("slug", "\0"), ""), (tool, text)
    diary = (wiki / f"{DIARY}.md").read_text()
    for slug in ("main/leak", "main/peek/diary", "main/peek/new"):
        assert bob.post(f"/api/save/{slug}", data={"content": "# Planted\n"}, headers=HOST).status_code == 400, slug
    assert (wiki / f"{DIARY}.md").read_text() == diary and not (wiki / layout.own("alice", "new.md")).exists()


def test_her_archives_by_month_are_hers(client, wiki, tmp_path_factory):
    """A month's file of hers outside its list's folder (put there by hand),
    and a shared one: a start files both by list in one commit of Zonewiki's.
    Bob sees the shared year and nothing of hers: not her tasks, not her
    year, not her files' names in the history; she sees both."""
    write = lambda rel, tasks: (wiki / rel).write_text(json.dumps(tasks, indent=2) + "\n")  # noqa: E731
    hers = "a11ce000-0000-4000-8000-000000001999"
    write(layout.closed_file(layout.own("alice"), "1999-03"), [private_task(hers, "Long ago", "1999-03-05T10:00:00")])
    write(layout.closed_file(month="1998-07"), [{"id": "5ba4ed00-0000-4000-8000-000000001998", "title": "Shared long ago", "list": "team",
                                       "closed_at": "1998-07-05T10:00:00"}])
    for space in (layout.MAIN, HERS):
        git(wiki / space, "add", "-A")
        git(wiki / space, "commit", "-q", "-m", "Archives outside their lists' folders")
    client.live.stop()     # the fixture's server, which started before these files were there
    git_setup(tmp_path_factory)
    assert not (wiki / layout.closed_file(layout.own("alice"), "1999-03")).exists() and not (wiki / layout.closed_file(layout.MAIN, "1998-07")).exists()
    assert hers in (wiki / layout.closed_file(layout.own("alice"), "1999-03", "secretlist")).read_text()
    assert "Shared long ago" in (wiki / layout.closed_file(layout.MAIN, "1998-07", "team")).read_text()
    assert hers not in "".join(p.read_text() for p in (wiki / layout.tasks()).rglob("*.json")), "her task in the shared files"
    for space, month, list in ((layout.MAIN, "1998-07", "team"), (HERS, "1999-03", "secretlist")):   # a commit in each space
        assert git(wiki / space, "log", "-n1", "--format=%s") == "Archive closed tasks", space   # into the list's archive
        files = git(wiki / space, "show", "--no-renames", "--name-only", "--format=", "HEAD").split()
        assert sorted(files) == [layout.closed_file("", month), layout.closed_file("", month, list)], space
    sign_in(client, "bob")
    assert client.get("/api/tasks/closed-years", headers=HOST).get_json()["years"][1:] == ["1998"]
    assert client.get("/api/tasks/closed?year=1999", headers=HOST).get_json() == []
    assert [t["title"] for t in client.get("/api/tasks/closed?year=1998", headers=HOST).get_json()] == ["Shared long ago"]
    for path in ("/api/tasks/export", "/api/tasks/closed?year=2001", "/api/search?q=long+ago", "/uncommitted", "/api/uncommitted",
                 "/page/_deleted", "/history/main/index", "/tasks?view=closed&year=1999"):
        body = client.get(path, headers=HOST).get_data(as_text=True)
        assert hers not in body and "Long ago" not in body and layout.own("alice") not in body and not names_year(body, "1999"), path
    for text in (mcp(client, "history"), mcp(client, "history", limit=50), mcp(client, "search_tasks", status="closed"),
                 mcp(client, "search_wiki", query="long ago")):
        assert layout.own("alice") not in text and "closed-1999" not in text and hers not in text and "Long ago" not in text
    # A write of his files nothing of hers and commits none of her files: a
    # task of hers in closed.json whose month has ended waits for her.
    older = hers[:-4] + "1997"
    (wiki / layout.closed_file(layout.own("alice"))).write_text(json.dumps([private_task(older, "Older", "1997-03-05T10:00:00")]))
    git(wiki / HERS, "add", "-A")
    git(wiki / HERS, "commit", "-q", "-m", "An unfiled task of hers")
    hers_head = git(wiki / HERS, "rev-parse", "HEAD")
    made = client.post("/api/tasks", json={"title": "Bob's", "list": "team"}, headers=HOST).get_json()
    assert client.put(f"/api/tasks/{made['id']}", json={"completed": True}, headers=HOST).status_code == 200
    assert "1997" in (wiki / layout.closed_file(layout.own("alice"))).read_text()
    assert git(wiki / HERS, "rev-parse", "HEAD") == hers_head
    assert "1997" not in client.get("/api/tasks/closed-years", headers=HOST).get_data(as_text=True)
    # Hers: both years, her task, and her own write files her unfiled task.
    sign_in(client, "alice")
    years = client.get("/api/tasks/closed-years", headers=HOST).get_json()["years"]
    assert years[1:] == ["2001", "1999", "1998", "1997"]
    assert [t["id"] for t in client.get("/api/tasks/closed?year=1999", headers=HOST).get_json()] == [hers]
    assert client.put(f"/api/tasks/{hers}", json={"title": "Long ago, edited"}, headers=HOST).status_code == 200
    hers_dir = wiki / layout.list_dir(layout.own("alice"), "secretlist")
    assert (hers_dir / "closed-1997-03.json").exists() and "1997" not in (wiki / layout.closed_file(layout.own("alice"))).read_text()
    assert "Long ago, edited" in (hers_dir / "closed-1999-03.json").read_text()
    files = git(wiki / HERS, "show", "--no-renames", "--name-only", "--format=%an", "HEAD").split()
    assert files[0] == "alice" and sorted(files[1:]) == [
        layout.closed_file(""), layout.closed_file("", "1997-03", "secretlist"), layout.closed_file("", "1999-03", "secretlist")]
    sign_in(client, "bob")
    told = mcp(client, "history")
    assert layout.own("alice") not in told and older not in told and not names_year(told, "1997")

def test_changes_name_only_the_tasks_bob_sees(client, wiki):
    """A change of a shared task and one of alice's own is a commit in
    each space, each naming its task (its Task trailer), and bob sees the
    commit for the shared one: Changes and the tool history give him that
    task's title, and nothing of hers, not her title, her id, nor that
    there was one more."""
    sign_in(client, "alice")
    shared = client.post("/api/tasks", json={"title": "Order chairs", "list": "team"}, headers=HOST).get_json()
    resp = client.post("/api/tasks/batch-tag", json={"ids": [shared["id"], TASK_ID], "add": ["both"]}, headers=HOST)
    assert resp.status_code == 200
    assert f"Task: {TASK_ID}" in git(wiki / HERS, "log", "-n1", "--format=%B")
    assert f"Task: {shared['id']}" in git(wiki / layout.MAIN, "log", "-n1", "--format=%B")
    assert "Order chairs" in client.get("/changes", headers=HOST).get_data(as_text=True)
    assert SECRET in client.get("/changes", headers=HOST).get_data(as_text=True)          # hers, to her
    sign_in(client, "bob")
    body = client.get("/changes", headers=HOST).get_data(as_text=True)
    row = re.findall(r'<li class="hist-row changes-row">(.*?)</li>', body, re.S)[0]
    # Each space's part of a change over two is written "Change tasks", so
    # that it says nothing of what was changed elsewhere.
    assert f'<span class="changes-what">{say.CHANGE_TASKS}</span>' in row, row
    assert f"task={shared['id']}" in row and "Order chairs" in row
    assert SECRET not in body and TASK_ID not in body and "other tasks" not in row and ">Tasks<" not in row
    text = mcp(client, "history")
    assert '"Order chairs" (task ' in text and SECRET not in text and TASK_ID[:8] not in text and "other tasks" not in text


def test_alice_is_offered_the_changes_she_left(alice, wiki):
    body = alice.get("/edit/main/plans", headers=HOST).get_data(as_text=True)
    assert 'id="left-draft"' in body and SECRET in body


def test_alice_sees_her_own(client, wiki):
    client.post("/login", data={"username": "alice", "password": "alice-pw"}, headers=HOST)
    assert SECRET in client.get(f"/page/{DIARY}", headers=HOST).data.decode()
    assert SECRET in client.get("/api/search", query_string={"q": QUERY}, headers=HOST).data.decode()
    plans = client.get("/page/main/plans", headers=HOST).data.decode()
    assert f'href="/page/{layout.own("alice", "diary")}"' in plans
    assert f"Task {SECRET}" in plans                                 # the [[task:…]] chip
    tasks = client.get("/api/tasks", headers=HOST).get_json()
    assert [t["private"] for t in tasks if t["id"] == TASK_ID] == [True]
    # The tasks /tasks brings along are hers too (not bob's: the probes in test_places.py).
    assert TASK_ID in client.get("/tasks", headers=HOST).data.decode().split('class="tasks-initial">', 1)[1].split("</script>", 1)[0]
    assert "2001" in client.get("/api/tasks/closed-years", headers=HOST).get_json()["years"]
    # Her Tasks home is hers: the Tasks link goes to My tasks (in a new
    # browser session: /tasks above made it come back there), which has
    # her pinned private list's task.
    client.delete_cookie("zone-tasks-place")
    assert 'href="/tasks?list=mine"' in client.get("/page/main/index", headers=HOST).data.decode()
    mine = client.get("/api/tasks/export?list=mine", headers=HOST).get_json()["tasks"]
    assert {TASK_ID, INBOX_ID} <= {t["id"] for t in mine}
    # Her Inbox is hers: its view and its export have its task, private.
    inbox = client.get("/api/tasks/export?list=inbox", headers=HOST).get_json()["tasks"]
    assert [(t["id"], t["private"]) for t in inbox] == [(INBOX_ID, True)]
    page = client.get("/tasks?list=inbox", headers=HOST).data.decode()
    assert INBOX_ID in page.split('class="tasks-initial">', 1)[1].split("</script>", 1)[0]
    assert "<h1>Inbox" in page and "Your Inbox: only you see its tasks" in page
    assert client.get("/api/tasks/due-count", headers=HOST).get_json()["count"] == 2      # both are overdue
    assert client.get("/api/tasks/due-count?places=1", headers=HOST).get_json()["places"]["inbox"]["count"] == 1


def test_alice_sees_her_own_names_whole(client, wiki):
    """Her files named with letters outside ASCII and spaces are hers, by
    their own names: in Changes, in her assistant's history, among her
    deleted pages (which left such a page out)."""
    client.post("/login", data={"username": "alice", "password": "alice-pw"}, headers=HOST)
    for text in (client.get("/changes", headers=HOST).get_data(as_text=True), mcp(client, "history", token="alice-token")):
        assert layout.uploads(layout.own("alice"), f"{SECRET} März.pdf") in text and "\\303" not in text
    deleted = client.get("/page/_deleted", headers=HOST).get_data(as_text=True)
    assert layout.own("alice", f"{SECRET}-geständnis") in deleted and "Geständnis" in deleted


def test_bobs_inbox_is_his_own(bob, wiki):
    """Each user's Inbox is their own: bob's view of it is empty while he
    has no task there, counts nothing of alice's, and shows his capture
    only to him."""
    assert bob.get("/api/tasks/export?list=inbox", headers=HOST).get_json()["tasks"] == []
    counts = bob.get("/api/tasks/due-count?places=1", headers=HOST).get_json()
    assert counts["count"] == 0 and counts["places"]["inbox"]["count"] == 0
    made = bob.post("/api/tasks", json={"title": "His capture", "due_date": "2020-01-01"}, headers=HOST).get_json()
    assert made["private"] is True and "list" not in made
    assert [t["title"] for t in bob.get("/api/tasks/export?list=inbox", headers=HOST).get_json()["tasks"]] == ["His capture"]
    assert bob.get("/api/tasks/due-count?places=1", headers=HOST).get_json()["places"]["inbox"]["count"] == 1
    sign_in(bob, "alice")
    alice = bob
    assert "His capture" not in alice.get("/api/tasks", headers=HOST).get_data(as_text=True)
    assert "His capture" not in alice.get("/tasks?list=inbox", headers=HOST).get_data(as_text=True)
    assert [t["id"] for t in alice.get("/api/tasks/export?list=inbox", headers=HOST).get_json()["tasks"]] == [INBOX_ID]
    assert alice.get("/api/tasks/due-count?places=1", headers=HOST).get_json()["places"]["inbox"]["count"] == 1
    assert alice.put(f"/api/tasks/{made['id']}", json={"title": "Hers now"}, headers=HOST).status_code == 404


def test_a_private_page_of_no_one_is_seen_by_no_one(client, wiki):
    (wiki / layout.own("carol")).mkdir(parents=True)
    (wiki / layout.own("carol", "x.md")).write_text(f"# X {SECRET}\n")
    client.post("/login", data={"username": "alice", "password": "alice-pw"}, headers=HOST)
    # Answered as a page of a space no one has: the folder there tells nothing.
    resp = client.get(f"/page/{layout.own("carol", "x")}", headers=HOST)
    assert resp.status_code in (400, 404) and SECRET.encode() not in resp.data
    assert resp.status_code == client.get(f"/page/{layout.own("nobody", "x")}", headers=HOST).status_code
    assert SECRET not in client.get("/api/search", query_string={"q": "X"}, headers=HOST).data.decode()


def test_stray_private_content_is_logged(client, wiki):
    (wiki / layout.own("carol")).mkdir(parents=True)
    client.live.stop()
    client.get("/page/main/index", headers=HOST)   # starts the server again
    assert "~/carol is in ~/ but no user's folder there" in client.live.log.read_text()


def test_stray_private_content_before_naming_is_logged(no_users, client, wiki_dir):
    """Before naming every folder in spaces/~/ is no one's: the start's log
    names it, and that it becomes the user's of that name once one is added."""
    (wiki_dir / layout.own("carol")).mkdir(parents=True)
    (wiki_dir / layout.own("carol", "x.md")).write_text("# X\n")
    client.live.stop()
    client.get("/setup", headers=HOST)   # starts the server again
    log = client.live.log.read_text()
    assert "spaces/~/carol lies in no user's folder, as this wiki is not named yet" in log
    assert "spaces/~/carol is in spaces/ but no user's folder there" not in log


def test_a_tilde_where_no_name_may_hold_one_is_logged(client, wiki):
    (wiki / layout.MAIN / "notes").mkdir(exist_ok=True)
    (wiki / layout.MAIN / "notes/a~b.md").write_text(f"# A {SECRET}\n")
    client.live.stop()
    client.get("/page/main/index", headers=HOST)   # starts the server again
    log = client.live.log.read_text()
    assert "notes/a~b.md" in log and 'Rename each without the "~"' in log and SECRET not in log


LEFT = ("private/alice/left", "groups/dev/left", "private", "groups")
LEFT_WORD = "narwhalquill"   # in what is left there only


def test_the_folders_before_spaces_are_the_main_spaces(client, wiki):
    """private/ and groups/ at the wiki's top, where Zonewiki 0.7 kept a
    user's and a group's pages, are main-space folders as any other with
    users: what lies there, and a page named private or groups, is read by
    every member of the main space (alice and bob) by every door, its past
    among the changes, and written by them; the start says nothing of it. A
    page named spaces stays no one's. The wiki runs with its users first,
    so it is in the layout of spaces/ (format 2, and 3 from the step after
    its naming) before anything is put there, as a real wiki's would be."""
    assert client.get("/login", headers=HOST).status_code == 200
    assert (wiki / ".zone-format").read_text() == "3\n"
    for slug in LEFT + ("spaces",):
        (wiki / f"{slug}.md").parent.mkdir(parents=True, exist_ok=True)
        (wiki / f"{slug}.md").write_text(f"# Left {LEFT_WORD}\n\n{QUERY} {LEFT_WORD}\n")
    git(wiki, "add", "--", *(f"{slug}.md" for slug in LEFT + ("spaces",)))
    git(wiki, "commit", "-q", "-m", "Left from before")
    client.live.stop()
    for who in ("alice", "bob"):
        sign_in(client, who)
        for slug in LEFT:
            resp = client.get(f"/page/{slug}", headers=HOST)
            assert resp.status_code == 200 and LEFT_WORD in resp.get_data(as_text=True), (who, slug)
        resp = client.get("/page/spaces", headers=HOST)
        assert resp.status_code == 404 and LEFT_WORD not in resp.get_data(as_text=True), who
        body = client.get("/api/pages-list", headers=HOST).get_data(as_text=True)
        assert "private/alice/left" in body and "groups/dev/left" in body, who
        changes = client.get("/changes", headers=HOST).get_data(as_text=True)
        assert "private/alice/left" in changes and "groups/dev/left" in changes, who
        token = USERS[who][1]
        assert LEFT_WORD in mcp(client, "read_page", token=token, slug="private/alice/left"), who
        assert "private/alice/left" in mcp(client, "grep_wiki", token=token, pattern=LEFT_WORD), who
        mcp(client, "write_page", token=token, slug=f"private/alice/new-{who}", content="# New\n")
        assert (wiki / f"private/alice/new-{who}.md").exists(), who
    log = client.live.log.read_text()
    assert "no one's in a wiki with users" not in log


# Where no one is, though it looks like a user's folder: spaces/~ itself (a
# page of that name, one straight in it), a folder there of no user; and,
# no page's name at all, where a user's folder was before the users had
# their own (spaces/~alice/, in another case too, and reached by way of
# bob's), a "~" where no name holds one.
NOWHERE = ("spaces/~", "spaces/~/stray", "spaces/~/ghost/x")
MISPLACED = ("spaces/~alice/longago", "spaces/~Alice/capsago", "spaces/~/bob/../../~alice/longago")
NOWHERE_WORD = "pangolinharp"


def test_the_users_folder_and_its_old_spelling_are_no_ones(client, wiki):
    """spaces/~ holds the users' folders and is no one's place, nor is
    what isn't a user's folder in it, nor a folder spelled as a user's was
    before (spaces/~alice/): what lies there is seen by no one, alice
    neither, by any door, and written by no one; a page there answers as
    a page of a space the asker isn't in does (bob's diary to alice), not
    found. The folders offered for a page name none of them, and
    spaces/~/ only as the asker's own folder. The spelling of a user's
    folder before (spaces/~alice/) names no page: it is answered, to
    everyone alike, as any name with a "~" where none may be (notes/~x),
    whatever lies there, and so is no one's, and no other way to hers."""
    (wiki / layout.own("bob", "diary.md")).parent.mkdir(parents=True, exist_ok=True)
    (wiki / layout.own("bob", "diary.md")).write_text("# Diary\n")
    for slug in NOWHERE + MISPLACED[:2]:
        (wiki / f"{slug}.md").parent.mkdir(parents=True, exist_ok=True)
        (wiki / f"{slug}.md").write_text(f"# Nowhere {NOWHERE_WORD}\n\n{QUERY} {NOWHERE_WORD}\n")
    git(wiki, "add", "-A")
    git(wiki, "commit", "-q", "-m", "Pages where no one is")
    for who in ("alice", "bob"):
        sign_in(client, who)
        seen = lambda slug: client.get(f"/page/{slug}", headers=HOST)
        for slug in NOWHERE + MISPLACED:
            twin = layout.own("bob", "diary") if slug in NOWHERE else "notes/a/../~x" if ".." in slug else "notes/~x"
            resp, other = seen(slug), seen(twin)
            if who == "alice" or slug in MISPLACED:
                assert (resp.status_code, resp.get_data(as_text=True).replace(slug, "…")) == \
                    (other.status_code, other.get_data(as_text=True).replace(twin, "…")), slug
            assert resp.status_code == (404 if slug in NOWHERE else 400) and NOWHERE_WORD not in resp.get_data(as_text=True), (who, slug)
            if slug in MISPLACED and ".." not in slug:     # a path with "..", any, is refused before (dotSegments)
                # Said why, and alike by the doors that read a page's past.
                for path in (f"/page/{slug}", f"/history/{slug}", f"/revision/{slug}/{'a' * 40}", f"/diff/{slug}/{'a' * 40}"):
                    past = client.get(path, headers=HOST)
                    assert (past.status_code, past.get_data(as_text=True).strip()) == (400, say.tilde_in_name(slug)), (who, path)
                for tool, args in (("write_page", {"content": "# New\n"}), ("history", {})):
                    if slug == MISPLACED[0]:     # the tools read a name as a slug first (spaces/~Alice is spaces/~alice)
                        assert mcp(client, tool, token=USERS[who][1], slug=slug, **args) == say.tilde_in_name(slug), (who, tool)
            text = mcp(client, "read_page", token=USERS[who][1], slug=slug)
            if who == "alice" or slug in MISPLACED:
                assert text.replace(slug, "…") == mcp(client, "read_page", token=USERS[who][1], slug=twin).replace(twin, "…"), slug
            assert NOWHERE_WORD not in text, (who, slug)
        for path in ("/api/search?q=" + QUERY, "/search?q=" + QUERY, "/api/pages-list", "/pages", "/changes"):
            body = client.get(path, headers=HOST).get_data(as_text=True)
            assert not [w for w in (NOWHERE_WORD, "stray", "ghost/x", "longago", "capsago") if w in body], (who, path)
        for tool, args in (("search_wiki", {"query": QUERY}), ("grep_wiki", {"pattern": QUERY}), ("list_pages", {})):
            text = mcp(client, tool, token=USERS[who][1], **args)
            assert not [w for w in (NOWHERE_WORD, "stray", "ghost/x", "longago", "capsago") if w in text], (who, tool)
        for slug in ("spaces/~/new", "spaces/~alice/new", "spaces/~/ghost/new"):
            mcp(client, "write_page", token=USERS[who][1], slug=slug, content="# New\n")
            client.post("/new", data={"slug": slug}, headers=HOST)
            assert not (wiki / f"{slug}.md").exists(), (who, slug)
        note = client.post("/api/notes", data={"title": "Standup"}, headers=HOST).get_json()["slug"]
        body = client.get(f"/page/{note}", headers=HOST).get_data(as_text=True)
        folders = re.findall(r'<option value="([^"]*)/"', body.split('id="promote-folders">', 1)[1].split("</datalist>", 1)[0])
        assert [f for f in folders if f.startswith("spaces/")] == [layout.own(who)], (who, folders)


def test_a_page_or_folder_named_as_a_users_folder_was_before_is_told_where_hers_are(alice, wiki):
    """A rename or a folder's move to spaces/~alice/…, the
    users' folders' spelling before, is refused saying where a personal
    space's pages are, not with the words about Zonewiki's own folders,
    and nothing is written."""
    resp = alice.post("/rename/plans", data={"new_name": "spaces/~alice/plans"}, headers=HOST)
    body = alice.get(resp.headers["Location"], headers=HOST).get_data(as_text=True)
    assert say.tilde_in_name("spaces/~alice/plans") in html.unescape(body)
    out = mcp(alice, "rename_page", token="alice-token", slug=layout.own("alice") + "/", new_slug="spaces/~alice/notes")
    assert out == say.tilde_in_name("spaces/~alice/notes"), out
    assert (wiki / "plans.md").exists() and not (wiki / "spaces/~alice").exists()


def test_a_group_named_as_a_user_has_its_own_folder(client, wiki, monkeypatch):
    """alice/ is the folder of the group alice, which bob is in, and
    ~/alice/home/ the user alice's: each sees their own, not the other's."""
    monkeypatch.setattr(settings, "USER_SETTINGS", {"bob": {"groups": "alice"}})
    write_page(wiki, layout.page(layout.space("alice"), "plan"), "# Plan wombatique\n")
    sign_in(client, "bob")
    assert client.get(f"/page/{layout.space("alice", "plan")}", headers=HOST).status_code == 200
    resp = client.get(f"/page/{DIARY}", headers=HOST)
    assert resp.status_code == 404 and SECRET not in resp.get_data(as_text=True)
    assert SECRET not in mcp(client, "read_page", slug=DIARY) and "wombatique" in mcp(client, "read_page", slug=layout.space("alice", "plan"))
    sign_in(client, "alice")
    assert client.get(f"/page/{DIARY}", headers=HOST).status_code == 200
    resp = client.get(f"/page/{layout.space("alice", "plan")}", headers=HOST)
    assert resp.status_code == 404 and "wombatique" not in resp.get_data(as_text=True)
    assert "wombatique" not in mcp(client, "read_page", token="alice-token", slug=layout.space("alice", "plan"))


# ── What alice does with her own ─────────────────────────────────────────────

def sign_in(client, name):
    client.post("/login", data={"username": name, "password": USERS[name][0]}, headers=HOST)


@pytest.fixture()
def alice(client, wiki):
    sign_in(client, "alice")
    return client


def quicknote_titles(client):
    links = re.findall(r'<a href="/page/([^"]+)"', client.get("/notes", headers=HOST).data.decode())
    return links


def test_quicknotes_are_private(alice, wiki):
    (wiki / layout.MAIN / "2026-01-01_10-00-00_shared.md").write_text("# Shared\n")   # from before users: a shared page, in no one's Notes
    slug = alice.post("/api/notes", data={"title": "Mine"}, headers=HOST).get_json()["slug"]
    assert re.fullmatch(r"~/alice/home/\d{4}-\d\d-\d\d_\d\d-\d\d-\d\d_mine", slug)
    assert (wiki / f"{slug}.md").exists()
    notes = quicknote_titles(alice)
    assert slug in notes and NOTE in notes and not [n for n in notes if "2026-01-01_10-00-00_shared" in n]
    assert 'aria-label="Private">🔒</span></h1>' in alice.get("/notes", headers=HOST).data.decode()
    sign_in(alice, "bob")
    bob = alice
    assert quicknote_titles(bob) == []
    assert alice.get("/page/main/2026-01-01_10-00-00_shared", headers=HOST).status_code == 200   # still a page


def test_move_to_wiki_makes_a_private_note_shared(alice, wiki):
    resp = alice.post(f"/promote/{NOTE}", data={"folder": "main/ideas", "name": "Idea"}, headers=HOST)
    assert "promote_to=main%2Fideas" in resp.headers["Location"] and (wiki / f"{NOTE}.md").exists()     # asked first
    assert "Yes, move it" in alice.get(resp.headers["Location"], headers=HOST).get_data(as_text=True)
    yes = promote_yes(alice, NOTE, folder="main/ideas", name="Idea")
    resp = alice.post(f"/promote/{NOTE}", data={"folder": "main/ideas", "name": "Idea", "confirmed": yes}, headers=HOST)
    assert resp.headers["Location"] == "/page/main/ideas/idea"
    assert (wiki / "main/ideas/idea.md").exists() and not (wiki / f"{NOTE}.md").exists()


def test_an_old_shared_note_goes_into_private_only_once_asked(alice, wiki):
    """A note from before users is a shared page, in the main space, and
    no note: no Move to wiki or Append for it. Renamed into ~/alice/home
    it is taken from everyone else, so that asks first, naming them, and
    nothing moves until the yes."""
    name = "2026-01-01_10-00-00_old"
    note = layout.page(layout.MAIN, name)
    (wiki / f"{note}.md").write_text("# Old\n")
    (wiki / "main/log.md").write_text(f"# Log\n\nSee [[{name}]].\n")
    assert alice.post(f"/promote/{note}", data={"folder": "main/notes", "name": "old"}, headers=HOST).status_code == 400
    assert alice.post(f"/append/{note}", data={"page": "main/log", "heading": "Old"}, headers=HOST).status_code == 400
    resp = alice.post(f"/rename/{note}", data={"new_name": layout.own("alice", "old")}, headers=HOST)
    assert "rename_name=" in resp.headers["Location"]
    assert say.loses("bob") in alice.get(resp.headers["Location"], headers=HOST).get_data(as_text=True)
    assert (wiki / f"{note}.md").exists() and f"[[{name}]]" in (wiki / "main/log.md").read_text()
    # Into a shared folder it goes unasked, links following: the same space.
    alice.post(f"/rename/{note}", data={"new_name": "main/notes/old"}, headers=HOST)
    assert (wiki / "main/notes/old.md").exists() and "[[notes/old]]" in (wiki / "main/log.md").read_text()


def test_append_moves_a_private_note_out(alice, wiki):
    form = {"page": "main/plans", "heading": "Idea"}
    resp = alice.post(f"/append/{NOTE}", data=form, headers=HOST)
    assert "append_page=main%2Fplans" in resp.headers["Location"] and (wiki / f"{NOTE}.md").exists()     # asked first
    body = alice.get(resp.headers["Location"], headers=HOST).get_data(as_text=True)
    m = re.search(r'name="confirmed" value="([^"]*)"', body)
    assert "Yes, append it" in body and m
    resp = alice.post(f"/append/{NOTE}", data={**form, "confirmed": html.unescape(m.group(1))}, headers=HOST)
    assert resp.headers["Location"] == "/page/main/plans#idea"
    assert SECRET in (wiki / "main/plans.md").read_text() and not (wiki / f"{NOTE}.md").exists()


def upload(client, page="", name="pic.png", **extra):
    return client.post("/api/upload", data={"file": (BytesIO(b"\x89PNG"), name), "page": page, **extra},
                       content_type="multipart/form-data", headers=HOST)


def test_an_upload_for_a_private_page_is_private(alice, wiki):
    resp = upload(alice, DIARY)
    assert resp.get_json()["url"] == "_assets/pic.png"   # relative from her page (design 6a)
    assert (wiki / layout.uploads(layout.own("alice"), "pic.png")).read_bytes() == b"\x89PNG"
    assert upload(alice, DIARY).status_code == 409                      # the same name there again
    assert upload(alice, "main/plans").get_json()["url"] == "_assets/pic.png"   # a shared page's: shared
    assert upload(alice, "main/notes/plan", "deep.png").get_json()["url"] == "../_assets/deep.png"   # one folder down
    assert upload(alice, layout.own("alice", "notes/plan"), "deep.png").get_json()["url"] == "../_assets/deep.png"
    assert alice.get("/spaces/~alice/_assets/pic.png", headers=HOST).status_code == 200
    assert "Upload ~/alice/home/_assets/pic.png" in git(wiki / HERS, "log", "--format=%s")
    sign_in(alice, "bob")
    bob = alice
    assert bob.get("/spaces/~alice/_assets/pic.png", headers=HOST).status_code == 404
    assert bob.get("/_assets/pic.png", headers=HOST).status_code == 200
    # Not into alice's folder, nor with everyone's, which his file for her page didn't mean.
    resp = upload(bob, DIARY, "b.png")
    assert resp.status_code == 404 and "only your own folder ~/bob/home/" in resp.get_data(as_text=True)
    assert not (wiki / layout.uploads(layout.MAIN, "b.png")).exists() and not (wiki / layout.uploads(layout.own("alice"), "b.png")).exists()
    # The same for a page of hers that isn't there: the place alone decides.
    none = upload(bob, layout.own("alice", "none"), "c.png")
    assert none.status_code == 404 and none.get_data(as_text=True) == resp.get_data(as_text=True).replace("diary", "none")


def test_an_upload_is_asked_for_again_before_it_is_shown_from_the_cache(alice, wiki):
    """An upload is served with its time (Last-Modified), from which a
    browser would keep it in its cache and show it again without asking:
    to whoever signs in next on that browser, or to its user after they
    left the space. So every upload is asked for again (no-cache): the
    server says who sees it each time, a 304 only to them."""
    for path in ("/spaces/~alice/_assets/photo.png", "/_assets/pic.png"):
        if path == "/_assets/pic.png":
            (wiki / layout.uploads(layout.MAIN, "pic.png")).write_bytes(b"\x89PNG")
        resp = alice.get(path, headers=HOST)
        assert resp.status_code == 200 and resp.headers.get("Last-Modified")
        assert {"private", "no-cache"} <= {v.strip() for v in resp.headers.get("Cache-Control", "").split(",")}, path
        again = alice.get(path, headers={**HOST, "If-Modified-Since": resp.headers["Last-Modified"]})
        assert again.status_code == 304
    sign_in(alice, "bob")
    resp = alice.get("/spaces/~alice/_assets/photo.png", headers={**HOST, "If-Modified-Since": "Sun, 01 Jan 2090 00:00:00 GMT"})
    assert resp.status_code == 404


def test_assets_in_other_folders_are_not_served(alice, wiki):
    (wiki / layout.uploads(layout.MAIN, "sub")).mkdir()
    (wiki / layout.uploads(layout.MAIN, "sub/a.png")).write_bytes(b"x")
    (wiki / layout.uploads(layout.own("alice"), "deeper")).mkdir(parents=True)
    (wiki / layout.uploads(layout.own("alice"), "deeper/a.png")).write_bytes(b"x")
    (wiki / layout.uploads(layout.own("alice"), "a.png")).write_bytes(b"x")
    for path in ("/_assets/sub/a.png", "/_assets/spaces/~/alice/a.png", "/spaces/~alice/_assets/deeper/a.png",
                 "/spaces/~alice/_assets/"):
        assert alice.get(path, headers=HOST).status_code == 404, path


def test_a_link_among_the_uploads_is_no_upload(alice, client, wiki):
    """A symlink made on the host among the uploads leads nowhere (uploadPath,
    as safePath for pages): a shared upload that links to alice's private
    one, bob's uploads folder that links to hers. Nothing is served or read
    through them, nothing written through them, and a name with a '\\'
    (out of the folder on Windows) is no upload's name."""
    (wiki / layout.uploads(layout.MAIN, "leak.png")).symlink_to(wiki / layout.uploads(layout.own("alice"), "photo.png"))
    (wiki / layout.own("bob")).mkdir(parents=True, exist_ok=True)
    (wiki / layout.uploads(layout.own("bob"))).symlink_to(wiki / layout.uploads(layout.own("alice")))
    sign_in(alice, "bob")
    bob = alice
    for path in ("/_assets/leak.png", "/spaces/~bob/_assets/photo.png", "/spaces/~bob/_assets/..%5Calice%5C_assets%5Cphoto.png"):
        resp = bob.get(path, headers=HOST)
        assert resp.status_code == 404 and SECRET.encode() not in resp.data, path
    for url in ("/_assets/leak.png", "/spaces/~bob/_assets/photo.png"):
        assert SECRET not in mcp(client, "read_file", url=url)
    # Nor written through: an upload by that name, replacing it, or one into the linked folder
    # (the store's look at the name refuses: "can't be written now", 400; never "not taken").
    assert upload(bob, "", "leak.png", overwrite="1").status_code == 400
    assert upload(bob, layout.own("bob", "x"), "photo.png", overwrite="1").status_code == 400
    assert upload(bob, "", r"a\..\..\spaces\~\alice\_assets\photo.png", overwrite="1").status_code == 400
    assert (wiki / layout.uploads(layout.own("alice"), "photo.png")).read_bytes() == SECRET.encode()


def test_files_name_only_the_uploads_the_reader_may_open(alice, wiki):
    """A shared page's Files (pageFiles) list the uploads it links to that
    the reader may open: alice's private file and her private task's to
    her, not to bob, for whom they are left out as a file that isn't there
    is; a symlink among the uploads to nobody."""
    (wiki / layout.uploads(layout.MAIN, "map.png")).write_bytes(b"map")
    (wiki / layout.uploads(layout.MAIN, "leak.png")).symlink_to(wiki / layout.uploads(layout.own("alice"), "photo.png"))
    (wiki / "main/shelf.md").write_text(
        "# Shelf\n\n![](/_assets/map.png) ![](/spaces/~alice/_assets/photo.png) "
        f"[file](/_tasks/files/{TASK_ID}/_assets/photo.png) ![](/_assets/leak.png) ![](/spaces/~alice/_assets/none.png)\n")

    def files(client):
        body = client.get("/page/main/shelf", headers=HOST).get_data(as_text=True)
        foot = body.split('<div class="page-foot">', 1)[1].split("</div>", 1)[0]
        return re.findall(r'<li><a href="([^"]+)">', foot.split('id="files"', 1)[1]) if 'id="files"' in foot else []

    assert files(alice) == ["/_assets/map.png", "/spaces/~alice/_assets/photo.png", f"/_tasks/files/{TASK_ID}/_assets/photo.png"]
    sign_in(alice, "bob")
    assert files(alice) == ["/_assets/map.png"]


def test_new_private_page(alice, wiki):
    assert 'name="private"' in alice.get("/new", headers=HOST).data.decode()
    resp = alice.post("/new", data={"slug": "Gift ideas", "private": "1"}, headers=HOST)
    assert resp.headers["Location"] == f"/edit/{layout.own("alice", "gift-ideas")}"
    assert (wiki / layout.own("alice", "gift-ideas.md")).exists()
    alice.post("/new", data={"slug": layout.own("alice", "two"), "private": "1"}, headers=HOST)
    assert (wiki / layout.own("alice", "two.md")).exists()


def test_rename_into_another_users_folder_is_refused(bob, wiki):
    resp = bob.post("/rename/main/plans", data={"new_name": layout.own("alice", "plans")}, headers=HOST)
    assert 'class="rename-error"' in bob.get(resp.headers["Location"], headers=HOST).get_data(as_text=True)
    assert (wiki / "main/plans.md").exists() and not (wiki / layout.own("alice", "plans.md")).exists()


def test_history_leaves_out_versions_from_before_a_page_was_shared(alice, wiki):
    before = sha(wiki)[:7]   # alice's commit before the move, in her space's history
    alice.post(f"/rename/{DIARY}", data={"new_name": "main/diary", "confirmed": move_yes(alice, DIARY, "main/diary")}, headers=HOST)
    shas = git(wiki / layout.MAIN, "log", "--follow", "--format=%h", "--", "diary.md").split()
    assert len(shas) == 1   # the move into the main space
    sign_in(alice, "bob")
    bob = alice
    body = bob.get("/history/main/diary", headers=HOST).data.decode()
    assert shas[0] in body and before not in body
    assert bob.get(f"/revision/main/diary/{before}", headers=HOST).status_code == 404


# Names git would read as patterns (its pathspecs: wildcards, ":(magic)")
# that match alice's files: in the wiki's folder (~/alice/home/diary.md),
# her repository's (diary.md) and the old one tree's (spaces/~/alice/…).
PATTERNS = ["*", "s*", "spaces*/diary", "*/*alice/*", ":(glob)spaces/**/diary", ":(glob)**/*", ":/spaces/~/alice/diary",
            "d*", "diary", "~*/alice/home/diary", "*/home/*", ":(glob)**/diary", ":/~/alice/home/diary", ":(top)diary"]


@pytest.mark.parametrize("name", PATTERNS)
def test_a_page_named_like_a_pattern_is_only_itself(bob, wiki, name):
    # A page may be called anything, "*" too: its history, versions and
    # changes are that file's, not those of every file the name matches.
    diary = sha(wiki)
    for path in (f"/diff/main/{name}/{diary}", f"/revision/main/{name}/{diary}", f"/history/main/{name}", f"/page/main/{name}",
                 f"/diff-uncommitted/main/{name}"):
        body = bob.get(path, headers=HOST).get_data(as_text=True)
        assert SECRET not in body and layout.own("alice") not in unquote(body).replace(unquote(name), ""), path
    assert SECRET not in mcp(bob, "history", slug=f"main/{name}", version=diary[:7])


def test_a_page_named_star_shows_no_one_elses_uncommitted_text(bob, wiki):
    # bob's page "*", committed; alice's diary edited since its commit.
    (wiki / "main/*.md").write_text("# Star\n")
    git(wiki / layout.MAIN, "add", "--", "*.md")
    git(wiki / layout.MAIN, "commit", "-q", "-m", "Create main/*", "--", "*.md")
    (wiki / f"{DIARY}.md").write_text(f"# Diary\n\nnot committed: {SECRET}\n")
    resp = bob.get("/diff-uncommitted/main/*", headers=HOST)
    assert resp.status_code == 200 and SECRET not in resp.get_data(as_text=True)
    assert "no changes" in resp.get_data(as_text=True)
    # The page itself still has its history and its changes.
    assert "Created" in bob.get("/history/main/*", headers=HOST).get_data(as_text=True)
    (wiki / "main/*.md").write_text("# Star\n\nbob's own line\n")
    assert "bob&#39;s own line" in bob.get("/diff-uncommitted/main/*", headers=HOST).get_data(as_text=True)


def test_a_pattern_tells_nothing_of_a_deleted_private_page(bob, wiki):
    # ~/alice/home/old was deleted: a name matching it is a page that
    # isn't there (the editor for a new one), not a deleted page to restore.
    resp = bob.get("/page/main/s*/*alice/ol*", headers=HOST)
    assert resp.status_code == 302 and "/edit/" in resp.headers["Location"]
    # Git's own pattern syntax has a ':', which no page's name has: refused
    # for the name alone, the same whatever was deleted.
    resp = bob.get("/page/main/:(glob)spaces/~/alice/*", headers=HOST)
    assert resp.status_code == 400 and "':'" in resp.get_data(as_text=True)
    assert resp.get_data(as_text=True) == bob.get("/page/main/:(glob)spaces/~/nobody/*", headers=HOST).get_data(as_text=True)


def test_commit_all_commits_only_what_you_see(bob, wiki):
    (wiki / "main/notes.md").write_text("# Bob's\n")
    assert bob.post("/api/commit-all", headers=HOST).get_json()["files"] == ["main/notes.md"]
    assert "draft.md" in git(wiki / HERS, "status", "--porcelain")
    sign_in(bob, "alice")
    assert bob.post("/api/commit-all", headers=HOST).get_json()["files"] == [layout.own("alice", "draft.md")]


def test_links_from_invisible_pages_dont_count(alice, wiki):
    def links(client):
        return {p["slug"]: p["links"] for p in client.get("/api/pages-list", headers=HOST).get_json()}
    assert links(alice)["main/plans"] == 1   # her diary links there
    sign_in(alice, "bob")
    bob = alice
    assert links(bob)["main/plans"] == 0


def test_a_new_task_goes_to_her_inbox(alice, wiki):
    """An embed of her private list shows it; New task / c t (the headless
    app) start a new task in no list, which with users is her Inbox, so
    private, whatever she pinned; the List field names her lists, hers
    marked. Bob has no such list."""
    html = __import__("html")
    assert 'data-init-list="private/secretlist"' in alice.get(f"/page/{layout.own("alice", "deck")}", headers=HOST).data.decode()
    index = alice.get("/page/main/index", headers=HOST).data.decode()
    assert "data-tasks-list" not in index           # nothing on the page says where a new task goes
    tasks = html.unescape(alice.get("/tasks", headers=HOST).data.decode())
    assert 'id="task-edit-list"' in tasks and "task-edit-private" not in tasks
    assert 'data-inbox-private="1"' in tasks and "data-default-list" not in tasks
    assert '{"ref":"private/secretlist","name":"secretlist","private":true,' in tasks and '{"ref":"team","name":"team","private":false,' in tasks
    assert f'data-private-folder="{layout.own("alice")}"' in tasks
    headless = alice.get("/api/tasks/headless", headers=HOST).data.decode()
    assert 'data-inbox-private="1"' in headless and "data-default-list" not in headless
    # The task itself: hers alone, in her files, though her pinned list is another.
    made = alice.post("/api/tasks", json={"title": "Capture"}, headers=HOST).get_json()
    assert made["private"] is True and "list" not in made
    assert made["id"] in (wiki / layout.tasks_file(layout.own("alice"))).read_text()      # her Inbox's file
    assert made["id"] not in shared_tasks(wiki)
    sign_in(alice, "bob")
    bob = alice
    page = bob.get("/tasks", headers=HOST).data.decode()
    assert 'data-inbox-private="1"' in page and "secretlist" not in page and "Capture" not in page


def test_a_task_moves_between_her_files_and_the_shared_ones(alice, wiki):
    task = alice.post("/api/tasks", json={"title": "Gift", "list": "private/secretlist"}, headers=HOST).get_json()
    assert task["private"] is True and task["list"] == "private/secretlist"
    class mine:            # her open tasks, whichever of her folders holds them
        read_text = staticmethod(lambda: her_tasks(wiki))
    assert task["id"] in mine.read_text() and task["id"] not in shared_tasks(wiki)
    # Out of her private list it is in her Inbox: still hers alone, share or not.
    for body in ({"list": ""}, {"list": "private/secretlist"}, {"list": "inbox", "share": True}, {"list": "private/secretlist"}, {"list": None}):
        moved = alice.put(f"/api/tasks/{task['id']}", json=body, headers=HOST)
        assert moved.status_code == 200 and moved.get_json()["private"] is True, body
        assert moved.get_json().get("list") == (body["list"] if body["list"] == "private/secretlist" else None)
        assert task["id"] in mine.read_text() and task["id"] not in shared_tasks(wiki)
        assert "shared" not in [e["event"] for e in moved.get_json()["history"]]
    # Into a shared list it is shared: asked first, as a move to another space.
    refused = alice.put(f"/api/tasks/{task['id']}", json={"list": "team"}, headers=HOST)
    assert refused.status_code == 409 and say.gains() in refused.get_json()["error"] and task["id"] in mine.read_text()
    assert task["id"] not in shared_tasks(wiki)
    moved = put_yes(alice, task['id'], {"list": "team"}).get_json()
    assert moved["private"] is False and moved["list"] == "team"
    assert task["id"] in shared_tasks(wiki) and task["id"] not in mine.read_text()
    # A commit in each space, in her name (and, the main space's first
    # tasks, its empty file of the tasks in no list).
    assert git(wiki / layout.MAIN, "show", "--name-only", "--format=%an", "HEAD").split() == [
        "alice", "_tasks/lists/team/tasks.json", "_tasks/tasks.json"]
    assert git(wiki / HERS, "show", "--name-only", "--format=%an", "HEAD").split() == ["alice", "_tasks/tasks.json"]

    sign_in(alice, "bob")
    assert task["id"] in [t["id"] for t in alice.get("/api/tasks", headers=HOST).get_json()]


def test_a_tag_does_not_make_a_task_private(alice, wiki):
    """secretlist is her private list, but a tag of that name is a tag:
    a task is in a list, and so private, only by its list."""
    a = alice.post("/api/tasks", json={"title": "A", "list": "team", "tags": ["SecretList"]}, headers=HOST).get_json()
    assert a["private"] is False and a["list"] == "team"
    own = alice.post("/api/tasks", json={"title": "B", "list": "private/SecretList"}, headers=HOST).get_json()
    assert own["private"] is True and own["list"] == "private/secretlist" and own["tags"] == []
    c = alice.post("/api/tasks", json={"title": "C", "list": "team"}, headers=HOST).get_json()
    tagged = alice.post("/api/tasks/batch-tag", json={"ids": [c["id"]], "add": ["secretlist"]}, headers=HOST)
    assert tagged.get_json()[0]["private"] is False and tagged.get_json()[0]["list"] == "team"
    # Nor does a tag put a task into the list: one in her Inbox stays there.
    d = alice.post("/api/tasks", json={"title": "D", "tags": ["secretlist", "team"]}, headers=HOST).get_json()
    assert d["private"] is True and "list" not in d


def test_a_shared_task_cannot_be_made_private(alice, wiki):
    """Others have seen it: shared stays shared, by every route and tool:
    it goes neither into a private list nor into an Inbox (with users a
    shared task is always in a list). A private task, though, can be shared
    (and not back)."""
    sign_in(alice, "bob")
    bobs = alice.post("/api/tasks", json={"title": "Bob's", "list": "team"}, headers=HOST).get_json()
    assert bobs["private"] is False
    sign_in(alice, "alice")
    class shared_file:
        read_text = staticmethod(lambda: shared_tasks(wiki))

    class her_file:
        read_text = staticmethod(lambda: her_tasks(wiki))
    for where, why in (("private/secretlist", "stays shared"), ("", "always in a list"), ("inbox", "always in a list"),
                       ("none", "always in a list"), (None, "always in a list")):
        for resp in (alice.put(f"/api/tasks/{bobs['id']}", json={"list": where}, headers=HOST),
                     alice.put(f"/api/tasks/{bobs['id']}", json={"list": where, "share": True}, headers=HOST),
                     alice.post("/api/tasks/batch-update", json={"tasks": [{"id": bobs["id"], "list": where}]}, headers=HOST)):
            assert resp.status_code == 400 and why in resp.get_json()["error"], where
        if where is not None:
            assert why in mcp(alice, "update_task", token="alice-token", id=bobs["id"], list=where)
        assert bobs["id"] in shared_file.read_text() and bobs["id"] not in her_file.read_text()
    # Whoever made it: bob can't take it back into his Inbox either.
    sign_in(alice, "bob")
    assert alice.put(f"/api/tasks/{bobs['id']}", json={"list": ""}, headers=HOST).status_code == 400
    assert not (wiki / layout.tasks_file(layout.own("bob"))).exists() or bobs["id"] not in (wiki / layout.tasks_file(layout.own("bob"))).read_text()
    sign_in(alice, "alice")
    # Her own private task goes the other way; unchanged (the list it is in) is no error.
    mine = alice.post("/api/tasks", json={"title": "Mine", "list": "private/secretlist"}, headers=HOST).get_json()
    assert alice.put(f"/api/tasks/{bobs['id']}", json={"list": "team"}, headers=HOST).status_code == 200
    assert put_yes(alice, mine['id'], {"list": "team"}).get_json()["private"] is False
    assert alice.put(f"/api/tasks/{mine['id']}", json={"list": "private/secretlist"}, headers=HOST).status_code == 400
    assert alice.put(f"/api/tasks/{mine['id']}", json={"list": ""}, headers=HOST).status_code == 400
    assert mine["id"] in shared_file.read_text() and mine["id"] not in her_file.read_text()
    # private is no field of a write: a task is private by its list.
    assert alice.put(f"/api/tasks/{mine['id']}", json={"private": True}, headers=HOST).status_code == 400


def test_a_comment_is_its_authors_to_change(alice, wiki):
    """A shared task is everyone's; a comment on it is its author's: alice
    can't edit or delete bob's, and his own edit keeps him as its author."""
    task = alice.post("/api/tasks", json={"title": "Shared", "list": "team"}, headers=HOST).get_json()
    url = f"/api/tasks/{task['id']}/comments"
    sign_in(alice, "bob")
    his = alice.post(url, json={"text": "His"}, headers=HOST).get_json()["comments"][-1]
    sign_in(alice, "alice")
    assert his["by"] == "bob"
    assert alice.put(f"{url}/{his['id']}", json={"text": "Changed"}, headers=HOST).status_code == 403
    assert alice.delete(f"{url}/{his['id']}", headers=HOST).status_code == 403
    sign_in(alice, "bob")
    edited = alice.put(f"{url}/{his['id']}", json={"text": "Changed"}, headers=HOST).get_json()
    assert [(c["text"], c["by"]) for c in edited["comments"]] == [("Changed", "bob")]
    assert alice.delete(f"{url}/{his['id']}", headers=HOST).get_json()["comments"] == []


def test_sharing_a_task_is_in_its_history(alice, wiki):
    """Making a private task shared is an event in its History, by who did it."""
    task = alice.post("/api/tasks", json={"title": "Own", "list": "private/secretlist"}, headers=HOST).get_json()
    url = f"/api/tasks/{task['id']}"
    # Into her Inbox nothing is shared: no event.
    inbox = alice.put(url, json={"list": "", "share": True}, headers=HOST).get_json()
    assert inbox["private"] is True and "shared" not in [e["event"] for e in inbox["history"]]
    last, given = put_yes(alice, task["id"], {"list": "team"}).get_json()["history"][-2:]
    assert (given["event"], given["to"]) == ("assigned", "alice")              # and it stays hers to do
    assert (last["event"], last["by"]) == ("shared", "alice")
    # Unchanged is no event, and a new private task has none to start with.
    again = alice.put(url, json={"list": "team"}, headers=HOST).get_json()["history"]
    assert [e["event"] for e in again].count("shared") == 1
    for fields in ({"list": "private/secretlist"}, {}):
        new = alice.post("/api/tasks", json={"title": "New", **fields}, headers=HOST).get_json()
        assert [e["event"] for e in new["history"]] == ["created"]


def test_undoing_a_delete_keeps_a_task_private(alice, wiki):
    snap = next(t for t in alice.get("/api/tasks", headers=HOST).get_json() if t["id"] == TASK_ID)
    assert alice.delete(f"/api/tasks/{TASK_ID}", headers=HOST).status_code == 204
    restored = alice.post("/api/tasks/restore", json={"tasks": [snap]}, headers=HOST).get_json()
    assert [t["private"] for t in restored] == [True]
    assert TASK_ID in her_tasks(wiki)


def test_alices_assistant_makes_private_tasks(client, wiki):
    """create_task without a list puts a task into her Inbox, so private,
    whatever she pinned, as c t does; told a list, into that."""
    text = mcp(client, "create_task", token="alice-token", title="Call mum")
    assert "· private" in text and "list:" not in text
    for none in ("", "inbox", "none"):
        text = mcp(client, "create_task", token="alice-token", title="Loose lunch", list=none)
        assert "· private" in text and "list:" not in text, none
    text = mcp(client, "create_task", token="alice-token", title="Wrap the gift", list="private/secretlist")
    assert "· private ·" in text and "list: private/secretlist" in text
    text = mcp(client, "create_task", token="alice-token", title="Team lunch", list="team")
    assert "private" not in text.split("\n")[3] and "list: team" in text
    assert "stays" not in mcp(client, "create_task", token="alice-token", title="x", private=True)   # told to give list
    assert "list" in mcp(client, "create_task", token="alice-token", title="x", private=True)
    her_file = her_tasks(wiki)
    assert all(t in her_file for t in ("Call mum", "Loose lunch", "Wrap the gift")) and "Team lunch" not in her_file
    shared = shared_tasks(wiki)
    assert "Team lunch" in shared and not any(t in shared for t in ("Call mum", "Loose lunch", "Wrap the gift"))
    # Her Inbox, by its name, is hers: bob's has none of it.
    assert "Call mum" in mcp(client, "search_tasks", token="alice-token", list="inbox")
    assert "Wrap the gift" not in mcp(client, "search_tasks", token="alice-token", list="inbox")
    assert "Team lunch" in mcp(client, "search_tasks", query="lunch")
    assert "Loose lunch" not in mcp(client, "search_tasks", query="lunch")
    assert "Call mum" not in mcp(client, "search_tasks", query="mum")
    for name in ("inbox", "none"):
        text = mcp(client, "search_tasks", list=name)
        assert "Call mum" not in text and "Loose lunch" not in text and SECRET not in text


# ── MCP ──────────────────────────────────────────────────────────────────────

def rpc(client, method, params, token="bob-token"):
    resp = client.post("/mcp", headers={**HOST, "Authorization": f"Bearer {token}"}, json={
        "jsonrpc": "2.0", "id": 1, "method": method, "params": params})
    assert resp.status_code == 200
    return resp.get_json()["result"]


def mcp(client, tool, token="bob-token", **args):
    return rpc(client, "tools/call", {"name": tool, "arguments": args}, token)["content"][0]["text"]


def test_her_private_upload_is_hers_over_mcp_and_with_her_token(client, wiki):
    """read_file and the file routes with a token give alice her private upload, bob none of it."""
    url = "/spaces/~alice/_assets/photo.png"
    mine = rpc(client, "tools/call", {"name": "read_file", "arguments": {"url": url}}, "alice-token")
    assert not mine["isError"] and "photo.png (image/png" in mine["content"][0]["text"]
    assert mine["content"][1]["type"] == "image"
    assert rpc(client, "tools/call", {"name": "read_file", "arguments": {"url": url}})["isError"]
    assert client.get(url, headers={**HOST, "Authorization": "Bearer alice-token"}).data == SECRET.encode()
    assert client.get(url, headers={**HOST, "Authorization": "Bearer bob-token"}).status_code == 404
    # A file for her private page goes to her folder; bob's for the same page doesn't.
    text = mcp(client, "upload_file", token="alice-token", filename="plan.txt", text="hers", page=DIARY)
    assert "[plan.txt](_assets/plan.txt)" in text and say.who_opens_own("alice") in text
    assert (wiki / layout.uploads(layout.own("alice"), "plan.txt")).read_text() == "hers"
    refused = rpc(client, "tools/call", {"name": "upload_file", "arguments": {"filename": "bobs.txt", "text": "his", "page": DIARY}})
    assert refused["isError"] and "Nothing uploaded" in refused["content"][0]["text"]
    assert not (wiki / layout.uploads(layout.MAIN, "bobs.txt")).exists()
    sent = client.post("/api/upload", data={"file": (BytesIO(b"hers too"), "plan.txt"), "page": DIARY},
                       content_type="multipart/form-data", headers={**HOST, "Authorization": "Bearer alice-token"})
    assert sent.get_json() == {"url": "_assets/plan-2.txt"}


def test_alices_assistant_sees_her_own(client, wiki):
    assert SECRET in mcp(client, "read_page", token="alice-token", slug=DIARY)
    assert DIARY in mcp(client, "list_pages", token="alice-token")
    assert DIARY in mcp(client, "search_wiki", token="alice-token", query=QUERY)
    assert DIARY in mcp(client, "grep_wiki", token="alice-token", pattern=QUERY)
    assert "Delete ~/alice/home/old" in mcp(client, "history", token="alice-token")
    assert f"Task {SECRET}" in mcp(client, "search_tasks", token="alice-token", query=QUERY)
    assert "private" in mcp(client, "search_tasks", token="alice-token", query=QUERY).split("\n")[3]


def gives_up_on(word):
    """A regex that gives up on a line holding word (PCRE's match limit:
    the line's characters taken two ways each) and finds nothing on any
    other line: where grep_wiki's engine reads a line with word, the answer
    is an error, so a word in a file bob may not see must never make one."""
    return rf"^(?=.*{word})(?:.|.)*(*FAIL)"


def grep_fails(client, word, token="bob-token"):
    return rpc(client, "tools/call", {"name": "grep_wiki", "arguments": {"pattern": gives_up_on(word)}}, token)["isError"]


LONG = " and some more words, so that the line is long enough to give up on\n"


def test_grep_wiki_reads_no_file_he_may_not_see(client, wiki):
    """grep_wiki's regex runs over what bob sees and nothing else: her
    pages, her uploads, her task's files, a folder of hers made by hand in
    capitals and Zonewiki's own folders stay unread, so no error tells a word
    of them."""
    (wiki / layout.uploads(layout.own("alice"), "keys.md")).write_text(f"{SECRET}upload{LONG}")
    (wiki / layout.task_upload(layout.own("alice"), TASK_ID, "keys.md")).write_text(f"{SECRET}taskfile{LONG}")
    (wiki / layout.own("alice", "Hand/Made")).mkdir(parents=True)
    (wiki / layout.own("alice", "Hand/Made/by-hand.md")).write_text(f"{SECRET}byhand{LONG}")
    (wiki / ".zone/drafts/alice/left.md").write_text(f"{SECRET}draft{LONG}")
    (wiki / layout.own("alice", "long.md")).write_text(f"{SECRET}page{LONG}")
    (wiki / "main/notes").mkdir()
    (wiki / "main/notes/shared.md").write_text(f"bobseesthis{LONG}")
    assert grep_fails(client, "bobseesthis"), "the pattern gives up where it reads the word"
    for word in ("page", "upload", "taskfile", "byhand", "draft"):
        assert not grep_fails(client, SECRET + word), word
    # She sees her own, by hand in capitals too (PlaceOf judges in lower case).
    assert grep_fails(client, SECRET + "page", "alice-token") and grep_fails(client, SECRET + "byhand", "alice-token")
    # A pattern git can't read is said; the regex giving up only that it did.
    text = mcp(client, "grep_wiki", pattern="(")
    assert "missing closing parenthesis" in text or "Unmatched (" in text
    assert "pcre" not in mcp(client, "grep_wiki", pattern=gives_up_on("bobseesthis")).lower()


def test_read_guides_tells_no_folder_he_may_not_see(client, wiki):
    """Whether a folder of hers is there, or a folder outside the wiki,
    read_guides answers bob the same: a folder is one by the pages he sees
    in it, never by the disk."""
    (wiki / layout.own("alice", "jobsearch")).mkdir()
    (wiki / layout.own("alice", "jobsearch/acme.md")).write_text("# Acme\n")
    # Said as asked, a folder without its last "/".
    told = lambda slug: mcp(client, "read_guides", slug=slug).replace(slug.rstrip("/"), "X")
    same = lambda there, none: told(there) == told(none)
    assert same(layout.own("alice", "jobsearch"), layout.own("alice", "nothere"))
    assert same(layout.own("alice", "jobsearch") + "/", layout.own("alice", "nothere") + "/")
    up = "../" * 12
    assert same(up + "etc", up + "nonexistent-folder")
    assert "is no page or folder of this wiki" in mcp(client, "read_guides", slug=up + "etc")
    assert "is no page or folder of this wiki" in mcp(client, "read_guides", slug="_tasks")
    # Hers to her, as a folder.
    (wiki / layout.own("alice", "jobsearch/AGENTS.md")).write_text("# How I keep my job search\n")
    assert "guide ~/alice/home/jobsearch/AGENTS" in mcp(client, "read_guides", token="alice-token",
                                                          slug=layout.own("alice", "jobsearch"))


def test_his_writes_count_none_of_her_files(client, wiki):
    """A rename re-points the links on her pages and in her tasks too, a
    replace changes his own private pages with shared ones: what bob is told,
    and what the history says to her and anyone, counts only what each sees."""
    text = mcp(client, "rename_page", slug="main/plans", new_slug="main/plans-2")
    assert "Renamed page main/plans to main/plans-2." in text and "updated in" not in text
    assert "[[/main/plans-2]]" in (wiki / f"{DIARY}.md").read_text()    # hers follow all the same
    (wiki / "main/notes.md").write_text("# Notes\n\n[[plans-2]]\n")
    assert "Links to it were updated in 1 file." in mcp(client, "rename_page", slug="main/plans-2", new_slug="main/plans")
    (wiki / "main/projects").mkdir()
    (wiki / "main/projects/roadmap.md").write_text("# Roadmap\n")
    (wiki / f"{DIARY}.md").write_text((wiki / f"{DIARY}.md").read_text() + "\n[[/main/projects/roadmap]]\n")
    text = mcp(client, "rename_page", slug="main/projects/", new_slug="main/work")
    assert "Moved folder main/projects/ to main/work/: 1 page." in text and "updated in" not in text
    assert "[[/main/work/roadmap]]" in (wiki / f"{DIARY}.md").read_text()
    # His replace over his private pages and a shared one, not in git yet:
    # neither commit says a count.
    (wiki / layout.own("bob")).mkdir(parents=True, exist_ok=True)   # a start gave him My tasks' tabs there
    for slug in (layout.own("bob", "a"), layout.own("bob", "b"), "main/shed"):
        (wiki / f"{slug}.md").write_text("# X\n\nfoobarbaz\n")
    assert "on 3 pages" in mcp(client, "replace_in_pages", find="foobarbaz", replace="quux", dry_run=False)
    for space in (layout.MAIN, layout.own("bob")):
        assert git(wiki / space, "log", "-2", "--format=%s").splitlines() == [
            'Replace "foobarbaz" (MCP)', 'Save pages before replacing "foobarbaz"'], space
    assert "3 pages" not in mcp(client, "history", token="alice-token")


def test_guides_in_private_folders_stay_private(client, wiki):
    """A guide in alice's folder, and a shared one importing her diary:
    bob's assistant gets neither her guide nor the diary's text, and hers
    not the diary's text either, as a guide pulls in only pages of its own
    place: the line stays as written."""
    (wiki / layout.own("alice", "CLAUDE.md")).write_text(f"# Alice's rules {SECRET}\n")
    (wiki / "main/notes").mkdir()
    (wiki / "main/notes/AGENTS.md").write_text(f"# Notes guide\n\n@../../{DIARY}.md\n")
    tools = rpc(client, "tools/list", {})["tools"]
    guides = next(t for t in tools if t["name"] == "read_guides")["description"]
    assert "main/notes/" in guides and layout.own("alice") not in guides
    text = mcp(client, "read_guides", slug="main/notes/")
    assert "Notes guide" in text and SECRET not in text
    refusal = mcp(client, "write_page", slug="main/notes/x", content="# X\n")
    assert "Notes guide" in refusal and SECRET not in refusal
    alices = rpc(client, "tools/list", {}, token="alice-token")["tools"]
    assert "~/alice/home/" in next(t for t in alices if t["name"] == "read_guides")["description"]
    text = mcp(client, "read_guides", token="alice-token", slug="main/notes/")
    assert SECRET not in text and f"@../../{DIARY}.md" in text


def test_history_names_no_private_page(client, wiki):
    """A commit that moved alice's note into the wiki is in the shared
    page's history, but its message doesn't name the note for bob: in
    Changes and in the page's history, which starts with the move, it says
    the shared page alone, in Zonewiki's words, which name no kind of place."""
    alice = "alice-token"
    mcp(client, "file_note", token=alice, slug=NOTE, name="Idea", folder=layout.MAIN,
        confirm=confirm_of(mcp(client, "file_note", token=alice, slug=NOTE, name="Idea", folder=layout.MAIN)))
    assert NOTE in mcp(client, "history", token=alice, slug="main/idea")
    text = mcp(client, "history", slug="main/idea")
    assert say.page_moved_here("main/idea") in text and "private" not in text and NOTE not in text and layout.own("alice") not in text
    text = mcp(client, "history")
    assert say.page_moved_here("main/idea") in text and "Promote" not in text and layout.own("alice") not in text


def test_recent_changes_fill_the_limit_with_visible_commits(client, wiki):
    for i in range(3):
        (wiki / layout.own("alice", f"p{i}.md")).write_text("# P\n")
        git(wiki / HERS, "add", "-A")
        git(wiki / HERS, "commit", "-q", "-m", f"Create ~/alice/home/p{i}")
    text = mcp(client, "history", limit=2)
    assert "(2, the limit)" in text and layout.own("alice") not in text


def test_bobs_assistant_writes_quicknotes_in_his_folder(client, wiki):
    text = mcp(client, "write_page", note=True, slug="Thought", content="Hm\n")
    assert "Created note ~/bob/home/" in text
    assert "~/bob/home/" in mcp(client, "list_pages", notes=True)
    assert "~/bob/home/" not in mcp(client, "list_pages", token="alice-token", notes=True)


def test_a_private_new_list_is_its_makers_alone(alice, client, wiki):
    """New list… with Private: the list is in alice's registry, named
    private/gifts, so bob has no such list; the main space's gifts is his
    to make, and she then has both."""
    resp = alice.post("/tasks/new-list", data={"name": "Gifts", "private": "1"}, headers=HOST)
    assert resp.headers["Location"] == "/tasks?list=private/gifts"
    assert '{"name": "gifts", "tabs": [' in (wiki / layout.lists_file(layout.own("alice"))).read_text()
    assert not (wiki / layout.own("alice", "lists")).exists() and "gifts" not in (wiki / layout.lists_file()).read_text()
    page = alice.get("/tasks", headers=HOST).get_data(as_text=True)
    assert 'data-place="list:private/gifts"' in page and '<option value="private">Only you</option>' in page
    assert alice.post("/tasks/new-list", data={"name": "gifts", "private": "1"}, headers=HOST).headers["Location"].startswith("/tasks?newlist_name=")
    sign_in(client, "bob")
    assert 'data-place="list:private/gifts"' not in client.get("/tasks", headers=HOST).get_data(as_text=True)
    assert client.post("/tasks/new-list", data={"name": "gifts"}, headers=HOST).headers["Location"] == "/tasks?list=gifts"
    assert '{"name": "gifts", "owners": ["bob"], "tabs": [' in (wiki / layout.lists_file()).read_text()
    sign_in(client, "alice")
    page = client.get("/tasks", headers=HOST).get_data(as_text=True)
    assert 'data-place="list:private/gifts"' in page and 'data-place="list:gifts"' in page


def test_a_private_list_made_where_the_page_stays_is_its_makers_alone(alice, client, wiki):
    """New list… in the dialog that moves tasks, with Private; the main
    space's gifts is another list."""
    resp = alice.post("/api/tasks/lists", json={"name": "Gifts", "private": True}, headers=HOST)
    assert resp.status_code == 201 and resp.get_json()["ref"] == "private/gifts" and resp.get_json()["private"] is True
    assert (resp.get_json()["space"], resp.get_json()["space_title"]) == ("private", "Private")   # as the List field says it
    assert '{"name": "gifts", "tabs": [' in (wiki / layout.lists_file(layout.own("alice"))).read_text()
    assert "gifts" not in (wiki / layout.lists_file()).read_text()
    assert alice.post("/api/tasks/lists", json={"name": "gifts", "private": True}, headers=HOST).status_code == 400
    sign_in(client, "bob")
    assert 'data-place="list:private/gifts"' not in client.get("/tasks", headers=HOST).get_data(as_text=True)
    assert client.post("/api/tasks/lists", json={"name": "gifts"}, headers=HOST).get_json()["ref"] == "gifts"


def _alices_files(wiki):
    """alice's private files, and whether a shared tasks file holds one of
    her task ids (a restore of a snapshot with her id)."""
    files = {p.relative_to(wiki).as_posix(): p.read_bytes()
             for p in (wiki / "~").rglob("*") if p.is_file() and ".git" not in p.relative_to(wiki).parts
             and "~/bob/" not in p.relative_to(wiki).as_posix() + "/"}   # bob's own, bob may change

    shared = "".join(p.read_text() for p in (wiki / layout.tasks()).rglob("*.json"))
    files["shared tasks has her ids"] = str(any(id in shared for id in HER_TASKS))
    return files


def _private_tags(wiki, owner="alice"):
    return json.loads((wiki / layout.tasks_file(layout.own(owner))).read_text())[0]["tags"]


def test_a_shared_tags_rename_leaves_private_files_and_tells_nothing(bob, wiki):
    """secretlist on a shared task too is one tag for all, but bob's rename
    writes only where he writes: alice's private tasks and embeds keep it,
    and he is told only of what he sees."""
    made = bob.post("/api/tasks", json={"title": "Shared", "list": "team", "tags": ["secretlist"]}, headers=HOST)
    assert made.status_code < 300 and made.get_json()["private"] is False
    deck = (wiki / layout.own("alice", "deck.md")).read_text()
    out = mcp(bob, "rename_task_tag", tag="secretlist", new_tag="renamed")
    assert out == "Renamed tag #secretlist to #renamed, in one commit: 1 task."
    assert "renamed" not in _private_tags(wiki) and "secretlist" in _private_tags(wiki)
    assert (wiki / layout.own("alice", "deck.md")).read_text() == deck
    assert '{"name": "secretlist"}' in (wiki / layout.lists_file(layout.own("alice"))).read_text()


def test_a_tag_only_she_sees_stays_hers(alice, wiki):
    """A tag on nothing shared is hers: bob's private tag of that name is another tag,
    and nothing about it shows in the history bob reads."""
    bobs = wiki / layout.tasks(layout.own("bob"))
    bobs.mkdir(parents=True, exist_ok=True)     # a start gave him My tasks' tabs there
    (bobs / "tasks.json").write_text(json.dumps([{**private_task(TASK_ID[:-1] + "9", "Bob's"), "tags": ["secretlist"], "list": ""}]))
    out = mcp(alice, "rename_task_tag", token="alice-token", tag="secretlist", new_tag="lumenword")
    assert "Renamed tag" in out and layout.own("alice", "deck") in out, out
    assert "lumenword" in _private_tags(wiki)
    assert _private_tags(wiki, "bob") == ["secretlist"]
    assert "lumenword" not in mcp(alice, "history", token="bob-token")


def test_a_name_she_uses_is_not_taken_for_bob(bob, wiki):
    """Renaming to a name only alice uses is no merge for bob: the refusal would tell him it exists."""
    bob.post("/api/tasks", json={"title": "Bob's", "tags": ["errands"]}, headers=HOST)
    out = mcp(bob, "rename_task_tag", tag="errands", new_tag="secretlist")
    assert "Renamed tag" in out, out


def test_a_path_through_his_own_folder_stays_in_it(bob, wiki):
    """~/bob/home/../../alice/home/… is judged as it is opened, alice's: what bob
    writes by such a name lands in his own folder, if anywhere."""
    def hers():
        return {p.relative_to(wiki).as_posix(): p.read_bytes() for p in (wiki / layout.own("alice")).rglob("*")
                if p.is_file() and ".git" not in p.relative_to(wiki).parts}
    before = hers()
    mcp(bob, "write_page", slug=SNEAK, content="# Bob was here\n", overwrite=True)
    note = bob.post("/api/notes", data={"title": "Bobs"}, headers=HOST).get_json()["slug"]
    bob.post(f"/promote/{note}", data={"folder": "~/bob/home/../../alice/home", "name": "x"}, headers=HOST)
    assert hers() == before


def test_an_assistant_makes_a_shared_page_private_only_once_asked(alice, wiki):
    """Renaming a shared page, or a folder of shared pages, into alice's
    folder takes it from the others: it is asked first, naming them, and
    nothing moves until the user's yes comes back as confirm."""
    (wiki / "main/toy.md").write_text("# Toy\n")
    (wiki / "main/games.md").write_text("# Games\n\nSee [[toy]].\n")
    out = mcp(alice, "rename_page", token="alice-token", slug="main/toy", new_slug=layout.own("alice", "toy"))
    toy = confirm_of(out)
    assert say.NOT_MOVED in out and say.loses("bob", say.quoted("main/toy")) in out and toy.startswith(layout.own("alice", "toy#")), out
    assert (wiki / "main/toy.md").exists() and "[[toy]]" in (wiki / "main/games.md").read_text()
    (wiki / "main/stuff").mkdir()
    (wiki / "main/stuff/a.md").write_text("# A\n")
    out = mcp(alice, "rename_page", token="alice-token", slug="main/stuff/", new_slug=layout.own("alice", "stuff"))
    assert say.NOT_MOVED in out and (wiki / "main/stuff/a.md").exists()
    assert "Renamed page" in mcp(alice, "rename_page", token="alice-token", slug="main/toy", new_slug=layout.own("alice", "toy"), confirm=toy)
    assert "Moved folder" in mcp(alice, "rename_page", token="alice-token", slug="main/stuff/", new_slug=layout.own("alice", "stuff"), confirm=confirm_of(out))
    # Inside her folder nothing is asked.
    assert "Renamed page" in mcp(alice, "rename_page", token="alice-token", slug=DIARY, new_slug=layout.own("alice", "journal"))


def test_moving_the_private_folder_is_refused(client, wiki):
    """With a note of bob's in ~/, ~/ is a folder he sees, but it holds
    alice's too: nothing moves."""
    mcp(client, "write_page", note=True, slug="Bobs", content="Bob's\n")
    before = _alices_files(wiki)
    assert "Nothing was moved" in mcp(client, "rename_page", slug="~/", new_slug="main/stolen")
    assert _alices_files(wiki) == before and not (wiki / "main/stolen").exists()


def test_a_position_by_her_task_is_told_as_by_no_task(bob, wiki):
    """bob's task put after alice's private one: refused in the words a
    task that isn't there gets, through the API and his assistant alike,
    and nothing is made."""
    nosuch = "deadbeef-0000-4000-8000-000000000000"
    said = [bob.post("/api/tasks", json={"title": "Bob's", "list": "team", "position": {"after": id}}, headers=HOST)
            for id in (TASK_ID, nosuch)]
    assert [r.status_code for r in said] == [400, 400] and said[0].get_json() == said[1].get_json()
    told = [mcp(bob, "create_task", title="Bob's", list="team", after=id) for id in (TASK_ID, nosuch)]
    assert told[0].replace(TASK_ID, "X") == told[1].replace(nosuch, "X") and "No task with id" in told[0]
    assert "Bob's" not in shared_tasks(wiki)


def test_link_warnings_dont_tell_which_private_pages_exist(client, wiki):
    """A link into alice's folder is never reported broken, whether or not the page is
    there (else "no such page" would tell bob which exist); his own folder still is."""
    links = f"[[/{DIARY}]] [[/~/alice/home/nonexistent]] [[/~/bob/home/nope]] [[nope-shared]]"
    for out in (
        mcp(client, "write_page", slug="main/probe", content=f"# Probe\n\n{links}\n"),
        mcp(client, "read_page", slug="main/probe"),
        mcp(client, "check_links"),
    ):
        assert layout.own("alice") not in out.split("\n---\n")[-1].replace(DIARY, "")
        assert layout.own("bob", "nope") in out and "nope-shared" in out
    assert "alice" not in mcp(client, "edit_page", slug="main/probe", old="nope-shared", new=layout.own("alice", "zzz"))


def test_link_guesses_are_only_pages_the_asker_sees(client, wiki):
    """check_links guesses the one page with a broken link's last path part: never alice's
    diary for bob's [[diary]], and her diary doesn't make his shared one of that name one of
    several (which would tell him hers exists)."""
    (wiki / "main/probe.md").write_text("# Probe\n\n[[diary]]\n")
    out = mcp(client, "check_links")
    assert "[[diary]]" in out and "maybe" not in out and "alice" not in out
    (wiki / "main/journal").mkdir()
    (wiki / "main/journal/diary.md").write_text("# Diary\n")
    out = mcp(client, "check_links")
    assert "main/probe: [[diary]] (maybe [[journal/diary]]?)" in out and "alice" not in out
    # alice sees both: for her, the name is no longer one page's.
    assert "\nmain/probe: [[diary]]\n" in mcp(client, "check_links", token="alice-token") + "\n"


def test_search_statistics_ignore_private_pages(client, wiki):
    """Fuzzy matching only runs for a word no page has. If alice's pages counted,
    bob's typo "quokkaflutte" would stop finding his page the moment her
    "quokkaflute" exists, which tells him her pages have that word."""
    (wiki / "main/bobs.md").write_text("# Bobs\n\nquokkaflutte is how he spells it\n")
    assert "bobs" in mcp(client, "search_wiki", query=SECRET)


# ── A shared rename rewrites links on private pages: not her draft too ─────────

def _authors(repo):
    out = git(repo, "log", "--format=%an|%s").splitlines()
    return [tuple(line.split("|", 1)) for line in out]


def _added(repo):
    """The lines the newest commit adds."""
    return [l for l in git(repo, "show", "HEAD", "--format=").splitlines() if l.startswith("+") and not l.startswith("+++")]


def _rename_as_bob(bob, wiki):
    """bob renames plans, in the main space's repository (its commit, his,
    touches nothing of hers): her space's log and its newest commit's stat."""
    assert bob.post("/rename/main/plans", data={"new_name": "main/plans-2"}, headers=HOST).status_code in (200, 302)
    assert _authors(wiki / layout.MAIN)[0][0] == "bob" and "Rename" in _authors(wiki / layout.MAIN)[0][1]
    assert "diary" not in git(wiki / layout.MAIN, "show", "HEAD", "--format=", "--stat")
    return _authors(wiki / HERS), git(wiki / HERS, "show", "HEAD", "--format=", "--stat")


DRAFT = f"# Diary {SECRET}\n\n{QUERY} {SECRET} with [[/main/plans]].\n\nA line alice wrote and has not committed.\n"


def test_a_rename_leaves_her_saved_draft_to_her(client, wiki):
    """Alice auto-saved her private page, which links to plans; bob renames plans.
    Her text goes into git as hers, not into bob's rename, and the link
    re-pointed on her page in Zonewiki's commit after his, not in his."""
    client.post("/login", data={"username": "alice", "password": "alice-pw"}, headers=HOST)
    base = (wiki / f"{DIARY}.md").read_text()
    assert client.post(f"/api/save/{DIARY}", data={"content": DRAFT, "file_hash": content_hash(base)},
                       headers=HOST).status_code == 200
    client.post("/logout", headers=HOST)
    client.post("/login", data={"username": "bob", "password": "bob-pw"}, headers=HOST)
    log, stat = _rename_as_bob(client, wiki)
    # The links pointed in her space to a page in another: its name isn't said there.
    assert log[0] == ("Zonewiki", "Re-point the links to a moved page") and "diary.md" in stat
    assert not any("has not committed" in l for l in _added(wiki / HERS))
    assert log[1][0] == "alice" and log[1][1].startswith("Save ")   # her files, in her name
    assert "has not committed" in git(wiki / HERS, "show", "HEAD~1:diary.md")
    assert "[[/main/plans-2]]" in (wiki / f"{DIARY}.md").read_text()


def test_a_rename_leaves_a_draft_leaf_doesnt_know_to_its_owner(bob, wiki):
    """The same for text on disk that Zonewiki never saw (written by hand, or before a
    restart): in a private folder the owner is known from the path."""
    (wiki / f"{DIARY}.md").write_text(DRAFT)
    log, stat = _rename_as_bob(bob, wiki)
    assert [a for a, s in log[:2]] == ["Zonewiki", "alice"]
    assert not any("has not committed" in l for l in _added(wiki / HERS))
    assert log[1][1].startswith("Save ")   # her files, in her name
    assert "has not committed" in git(wiki / HERS, "show", "HEAD~1:diary.md")


def test_many_unsaved_private_files_are_one_commit_of_theirs(bob, wiki):
    for i in range(5):
        (wiki / layout.own("alice", f"wip-{i}.md")).write_text(f"# Wip {i}\n\n[[/main/plans]]\n")
    before = len(_authors(wiki / HERS))
    log, stat = _rename_as_bob(bob, wiki)
    assert [a for a, s in log[:2]] == ["Zonewiki", "alice"] and len(log) == before + 2
    assert log[1][1].startswith("Save ") and "files in ~/alice/home" in log[1][1]
    assert git(wiki / HERS, "status", "--porcelain", "--", "wip-0.md") == ""


def test_an_exported_private_task_stays_private_when_imported(alice, wiki):
    """alice's export has her private tasks; imported again, on a shared
    page too, they are hers alone."""
    file = alice.get("/api/tasks/export", headers=HOST).get_json()
    mine = [t for t in file["tasks"] if t["id"] == TASK_ID]
    assert mine and mine[0]["private"] is True
    alice.delete(f"/api/tasks/{TASK_ID}", headers=HOST)
    shared_before = (wiki / layout.tasks_file()).read_text() if (wiki / layout.tasks_file()).exists() else ""
    alice.post("/tasks/new-list", data={"name": "shared"}, headers=HOST)
    out = alice.post("/api/tasks/import", json={"file": {"tasks": mine}, "list": "shared"}, headers=HOST).get_json()
    assert out == {"added": 1, "skipped": 0, "ids": [TASK_ID]}
    # Into a shared list: it stays hers, in her Inbox; no list is made for it.
    back = next(t for t in json.loads((wiki / layout.tasks_file(layout.own("alice"))).read_text()) if t["id"] == TASK_ID)
    assert "list" not in back and '"private"' not in (wiki / layout.lists_file(layout.own("alice"))).read_text()
    assert ((wiki / layout.tasks_file()).read_text() if (wiki / layout.tasks_file()).exists() else "") == shared_before


# ── A new task nobody chose a place for is its user's own: the Inbox ────────────


@pytest.mark.parametrize("named", [{}, {"list": ""}, {"list": None}, {"list": "inbox"}, {"list": "None"}])
def test_a_new_task_that_names_no_list_goes_to_its_makers_inbox(bob, wiki, named):
    """With users a new task that names no list is in its maker's Inbox:
    theirs alone, in their files, with no list made for it. A private task
    can be shared later, a shared one never made private. His folder has
    only the registry a start gives him (My tasks' tabs, mineseed.go)."""
    seeded = _tasks_seed_only(wiki, "bob")
    # Nothing on a page says where c t puts a task; the task app is told
    # that no list means private.
    body = bob.get("/page/main/plans", headers=HOST).get_data(as_text=True)
    assert "data-tasks-list" not in body
    app = bob.get("/tasks", headers=HOST).get_data(as_text=True)
    assert 'data-inbox-private="1"' in app and "data-default-list" not in app
    choices = json.loads(re.search(r'data-lists="([^"]*)"', app).group(1).replace("&#34;", '"'))
    assert choices == [{"ref": "team", "name": "team", "private": False, "space": "main", "space_title": "Wiki", "store": "main"}]
    assert _tasks_seed_only(wiki, "bob") == seeded      # looking makes nothing
    made = bob.post("/api/tasks", json={"title": "Call the bank", **named}, headers=HOST)
    assert made.status_code == 201 and made.get_json()["private"] is True and "list" not in made.get_json()
    assert "Call the bank" in (wiki / layout.tasks_file(layout.own("bob"))).read_text()
    assert "Call the bank" not in shared_tasks(wiki)
    assert (wiki / layout.lists_file(layout.own("bob"))).read_text() == seeded      # no list "private" is made any more
    changed = git(wiki / layout.own("bob"), "show", "--name-only", "--format=", "HEAD").split()
    assert layout.tasks_file("") in changed and not any(f.endswith("lists.json") for f in changed)

    # An assistant's create_task goes there too.
    text = mcp(bob, "create_task", title="Renew the passport", **{k: v for k, v in named.items() if v is not None})
    assert "· private" in text and "list:" not in text
    assert "Renew the passport" in (wiki / layout.tasks_file(layout.own("bob"))).read_text(), text
    assert '"id"' not in shared_tasks(wiki)
    # Nobody else sees them, whatever they ask for.
    sign_in(bob, "alice")
    for url in ("/api/tasks", "/api/tasks/export?list=inbox", "/api/tasks/export?list=mine", "/tasks?list=inbox", "/tasks",
                "/api/tasks?updates=1", "/updates"):
        seen = bob.get(url, headers=HOST).get_data(as_text=True)
        assert "Call the bank" not in seen and "Renew the passport" not in seen, url
    assert "Call the bank" not in mcp(bob, "search_tasks", token="alice-token", query="bank passport")


def test_the_inbox_is_a_pill_and_a_view(bob, wiki):
    """The switcher has the Inbox after My tasks and Updates, with its counts; its view
    is headed Inbox, marked private, and has its tasks; a task filed into a
    shared list leaves it."""
    made = bob.post("/api/tasks", json={"title": "Call the bank", "due_date": "2020-01-01"}, headers=HOST).get_json()
    page = bob.get("/tasks?list=inbox", headers=HOST).get_data(as_text=True)
    places = re.findall(r'data-place="([^"]+)"', page)
    assert places[:2] == ["mine", "inbox"]
    pill = page.split('data-place="inbox"', 1)[1].split("</a>", 1)[0]
    assert 'aria-current="page"' in pill and f"({say.ONLY_YOU})" in pill and ">Inbox<" in pill
    assert '<a href="/tasks?list=inbox" class="tasks-place tasks-place-view" data-place="inbox"' in page
    assert "<h1>Inbox" in page and "Your Inbox: only you see its tasks" in page
    assert "New tasks land here, and only you see them." in page
    assert 'data-init-list="inbox"' in page
    assert made["id"] in page.split('class="tasks-initial">', 1)[1].split("</script>", 1)[0]
    # ?list=none is the same view.
    assert "<h1>Inbox" in bob.get("/tasks?list=none", headers=HOST).get_data(as_text=True)
    counts = lambda: bob.get("/api/tasks/due-count?places=1", headers=HOST).get_json()
    assert counts()["count"] == 1 and counts()["places"]["inbox"]["count"] == 1
    # Filed (share) as no one's: it is the list's, and in no Inbox.
    filed = put_yes(bob, made['id'], {"list": "team", "assignee": None})
    assert filed.status_code == 200 and filed.get_json()["private"] is False
    assert counts()["count"] == 0 and counts()["places"]["inbox"]["count"] == 0
    assert bob.get("/api/tasks/export?list=inbox", headers=HOST).get_json()["tasks"] == []
    sign_in(bob, "alice")
    assert [t["id"] for t in bob.get("/api/tasks/export?list=team", headers=HOST).get_json()["tasks"]] == [made["id"]]
    assert made["id"] not in [t["id"] for t in bob.get("/api/tasks/export?list=inbox", headers=HOST).get_json()["tasks"]]


def test_sharing_mode_shows_no_inbox_of_a_user(alice, wiki):
    """Sharing mode (a screen others look at) shows nothing of what is
    private in the switcher: with users the Inbox has no pill there, and no
    view by its name."""
    assert 'data-place="inbox"' in alice.get("/tasks", headers=HOST).get_data(as_text=True)
    alice.set_cookie("zone-sharing", "1")
    page = alice.get("/tasks", headers=HOST).get_data(as_text=True)
    assert 'data-place="mine"' in page and 'data-place="inbox"' not in page
    for name in ("inbox", "none"):
        view = alice.get(f"/tasks?list={name}", headers=HOST).get_data(as_text=True)
        assert "<h1>Inbox" not in view and "tasks-inbox-line" not in view and 'class="tasks-app"' not in view, name


def test_a_list_called_private_is_an_ordinary_list(bob, wiki):
    """Until 2026-11 a user's list "private" took their new tasks and
    stayed pinned while nothing else was. It is a list like any other now:
    it pins and unpins, and a new task doesn't go into it."""
    assert bob.post("/tasks/new-list", data={"name": "private", "private": "1"}, headers=HOST).status_code == 302
    assert "list-unpin-btn" in bob.get("/tasks?list=private/private", headers=HOST).get_data(as_text=True)
    assert bob.post("/tasks/pin-list", data={"list": "private/private", "pin": "0"}, headers=HOST).status_code == 302
    page = bob.get("/tasks?list=private/private", headers=HOST).get_data(as_text=True)
    assert "list-unpin-btn" not in page and "list-pin-btn" in page
    assert 'data-place="list:private/private"' not in page.split('<nav class="tasks-places"', 1)[1].split('class="lists-more"', 1)[0]
    made = bob.post("/api/tasks", json={"title": "Call the bank"}, headers=HOST).get_json()
    assert made["private"] is True and "list" not in made
    # Unpinned, its tasks are in his My tasks all the same: a pin is a pill.
    listed = bob.post("/api/tasks", json={"title": "Listed", "list": "private/private"}, headers=HOST).get_json()
    mine = [t["id"] for t in bob.get("/api/tasks/export?list=mine", headers=HOST).get_json()["tasks"]]
    assert sorted(mine) == sorted([made["id"], listed["id"]])


def test_an_assistants_task_for_someone_is_not_made_private(bob, wiki):
    """create_task without a list goes into the user's Inbox, which only
    they see: with an assignee that would be a task its assignee never
    hears of, so it is refused, and the answer names the shared lists (not
    a private one, the asker's own or anyone's)."""
    for token, other in (("bob-token", "alice"), ("alice-token", "bob")):
        text = mcp(bob, "create_task", title="Check the invoice", assignee=other, token=token)
        assert "has to be in a shared list" in text and text.rstrip().endswith("Pass list: team"), text
        assert "secretlist" not in text
    assert '"id"' not in shared_tasks(wiki)
    _tasks_seed_only(wiki, "bob")
    assert "Check the invoice" not in (wiki / layout.tasks_file(layout.own("alice"))).read_text()
    # In a shared list it is made, and assigned.
    text = mcp(bob, "create_task", title="Sign the form", assignee="alice", list="team")
    shared = {t["title"]: t for t in json.loads((wiki / layout.tasks_file(layout.MAIN, "team")).read_text())}
    assert shared["Sign the form"]["list"] == "team" and shared["Sign the form"]["assignee"] == "alice", text
    # Without an assignee it is in the asker's Inbox.
    mcp(bob, "create_task", title="Wrap the gift", token="alice-token")
    assert "Wrap the gift" in (wiki / layout.tasks_file(layout.own("alice"))).read_text()
    assert "Wrap the gift" not in (wiki / layout.tasks_file()).read_text()


def test_deleting_a_private_list_keeps_its_tasks_private(alice, wiki):
    """A deleted private list's tasks go to their user's Inbox when no list
    is named: private still, with or without share; into a shared list only
    with share."""
    her_file = wiki / layout.tasks_file(layout.own("alice"))
    refused = alice.post("/tasks/delete-list", data={"list": "private/secretlist", "to": "team"}, headers=HOST)
    assert "delete_to=team" in refused.headers["Location"] and "secretlist" in (wiki / layout.lists_file(layout.own("alice"))).read_text()
    gone = alice.post("/tasks/delete-list", data={"list": "private/secretlist", "to": ""}, headers=HOST)
    assert gone.status_code == 302 and "delete_to" not in gone.headers["Location"]
    assert "secretlist" not in (wiki / layout.lists_file(layout.own("alice"))).read_text()
    tasks = {t["id"]: t for t in json.loads(her_file.read_text())}
    assert "list" not in tasks[TASK_ID] and '"id"' not in shared_tasks(wiki)
    closed = json.loads((wiki / layout.closed_file(layout.own("alice"))).read_text())
    assert "list" not in closed[0] and closed[0]["id"] == DONE_ID
    mine = alice.get("/api/tasks/export?list=inbox", headers=HOST).get_json()["tasks"]
    assert sorted(t["id"] for t in mine) == sorted(HER_TASKS) and all(t["private"] for t in mine)    # open and closed
    sign_in(alice, "bob")
    assert SECRET not in alice.get("/api/tasks", headers=HOST).get_data(as_text=True)
    assert SECRET not in alice.get("/tasks?list=inbox", headers=HOST).get_data(as_text=True)
