"""Following a task (docs/spec/tasks.md, News on your tasks): a third
way to have to do with a shared task, beside having it and having made it.
Who follows is told what who made it is told (a comment, closed, reopened,
its due date or description changed, given on), in the app and by mail
(what is mailed), without the task being
theirs to do. Kept in the task (followers); only oneself; only who sees it.
The rule's cases are in go/testdata/news_cases.json."""

import json
import re
import time

from tests import layout
from tests.conftest import bare, HOST
from tests.test_config import until
from tests.test_task_notify import alice, login, mail_on, mails, new, smtp  # noqa: F401  (fixtures)


def put(client, task, **fields):
    return client.put(f"/api/tasks/{task['id']}", json=fields, headers=HOST)


def count(client):
    return client.get("/api/tasks/due-count", headers=HOST).get_json().get("new", 0)


def mine(client):
    return {t["id"]: t for t in client.get("/api/tasks?list=mine&with=order", headers=HOST).get_json()["tasks"]}


def updates(client):
    """What Updates holds for who is signed in (GET /api/tasks?updates=1), by id."""
    return {t["id"]: t for t in client.get("/api/tasks?updates=1", headers=HOST).get_json()}


def comment(client, task, text):
    assert client.post(f"/api/tasks/{task['id']}/comments", json={"text": text}, headers=HOST).status_code == 201


def test_follow_and_unfollow_are_kept_in_the_task(alice, wiki_dir, smtp):
    task = new(alice, title="Offer for Acme", assignee="bob")
    assert "followers" not in task
    login(alice, "dan")
    got = put(alice, task, follow=True)
    assert got.status_code == 200 and got.get_json()["followers"] == ["dan"]
    assert put(alice, task, follow=True).get_json()["followers"] == ["dan"]             # once
    login(alice, "alice")
    assert put(alice, task, follow=True).get_json()["followers"] == ["dan", "alice"]
    kept = next(t for t in json.loads((wiki_dir / layout.tasks_file(layout.MAIN, "team")).read_text()) if bare(t["id"]) == bare(task["id"]))
    assert kept["followers"] == ["dan", "alice"]
    # That someone follows is no news and no history: only looks (seen), which the API answers, are there.
    assert {e["event"] for e in kept["history"]} <= {"created", "assigned"}
    # No longer: the key goes with the last one.
    assert put(alice, task, follow=False).get_json()["followers"] == ["dan"]
    login(alice, "dan")
    assert "followers" not in put(alice, task, follow=False).get_json()
    assert "followers" not in (wiki_dir / layout.tasks_file(layout.MAIN, "team")).read_text()
    assert "followers" not in put(alice, task, follow=False).get_json()                 # twice changes nothing


def test_who_follows_is_told_what_its_maker_is_told(alice, smtp):
    task = new(alice, title="Offer for Acme", assignee="bob")
    other = new(alice, title="Not followed", assignee="bob")
    login(alice, "dan")
    assert count(alice) == 0
    assert put(alice, task, follow=True).status_code == 200
    assert count(alice) == 0
    # It is not his to do: My tasks doesn't hold it.
    assert task["id"] not in mine(alice)
    # bob comments on both: news on the one dan follows.
    login(alice, "bob")
    comment(alice, task, "Waiting for the contract")
    comment(alice, other, "Nothing yet")
    login(alice, "dan")
    assert count(alice) == 1
    assert set(updates(alice)) == {task["id"]}                                          # in Updates,
    assert task["id"] not in mine(alice)                                                # and still not his to do
    # He looks: gone. bob closes it: news again; reopened: again.
    assert put(alice, task, seen=True).status_code == 200
    assert count(alice) == 0
    for done in (True, False):
        login(alice, "bob")
        assert put(alice, task, completed=done).status_code == 200
        login(alice, "dan")
        assert count(alice) == 1
        assert put(alice, task, seen=True).status_code == 200
        assert count(alice) == 0
    # A tag is no news; a due date moved is, and given to someone else is.
    login(alice, "bob")
    assert put(alice, task, tags=["acme"]).status_code == 200
    login(alice, "dan")
    assert count(alice) == 0
    login(alice, "bob")
    assert put(alice, task, due_date="2030-01-01").status_code == 200
    login(alice, "dan")
    assert count(alice) == 1
    assert put(alice, task, seen=True).status_code == 200
    login(alice, "bob")
    assert put(alice, task, assignee="alice").status_code == 200
    login(alice, "dan")
    assert count(alice) == 1
    # No longer following: nothing of it is told.
    assert put(alice, task, follow=False).status_code == 200
    assert count(alice) == 0 and task["id"] not in mine(alice)


def test_what_was_said_before_is_no_news_to_who_starts_to_follow(alice, smtp):
    task = new(alice, title="Offer for Acme", assignee="bob")
    login(alice, "bob")
    comment(alice, task, "Old news")
    time.sleep(0.05)
    login(alice, "dan")
    assert put(alice, task, follow=True).status_code == 200
    assert count(alice) == 0
    # His look names the comment it saw (what the browser's rule reads), and a
    # comment right after it, in the same minute, is news.
    got = alice.get("/api/tasks?list=team", headers=HOST).get_json()[0]
    (look,) = [e for e in got["history"] if e["event"] == "seen"]
    assert look["by"] == "dan" and look["to"] == got["comments"][-1]["id"]
    login(alice, "bob")
    comment(alice, task, "And this is new")
    login(alice, "dan")
    assert count(alice) == 1


def test_only_oneself_only_a_shared_task_and_no_viewer(alice, smtp, monkeypatch):
    task = new(alice, title="Offer for Acme", assignee="bob")
    # A write names no one: follow is true or false.
    for bad in ("bob", ["bob"], 1):
        assert put(alice, task, follow=bad).status_code == 400
    # followers is no field of a write.
    assert "followers" not in put(alice, task, followers=["bob", "dan"], title="Offer for Acme AG").get_json()
    # A private task has nobody else.
    own = alice.post("/api/tasks", json={"title": "My own"}, headers=HOST).get_json()
    assert own["private"] is True
    resp = put(alice, own, follow=True)
    assert resp.status_code == 400 and "private task" in resp.get_json()["error"]
    # A viewer changes nothing.
    login(alice, "carol")
    assert put(alice, task, follow=True).status_code == 403
    login(alice, "alice")
    assert "followers" not in next(t for t in alice.get("/api/tasks?list=team", headers=HOST).get_json() if t["id"] == task["id"])


def test_a_comment_is_mailed_to_who_follows_and_asked_for_it(alice, smtp):
    task = new(alice, title="Offer for Acme", assignee="dan")       # dan has no address
    mail_on(alice, "bob", "assigned,comments")
    comment(alice, task, "First")
    mails(smtp, 0)                                                  # bob doesn't follow it yet
    login(alice, "bob")
    assert put(alice, task, follow=True).status_code == 200
    login(alice, "alice")
    comment(alice, task, "Any news?")
    (to, text), = mails(smtp, 1)
    assert to == "bob@example.org" and "alice commented" in text and "Any news?" in text
    assert "a task you have, gave or follow" in text
    smtp.mails.clear()
    # His own comment is not mailed to him, and unfollowed nothing is.
    login(alice, "bob")
    comment(alice, task, "Mine")
    assert put(alice, task, follow=False).status_code == 200
    login(alice, "alice")
    comment(alice, task, "Still there?")
    mails(smtp, 0)


def test_the_next_occurrence_keeps_its_followers(alice, smtp):
    task = new(alice, title="Weekly report", assignee="bob", due_date="2030-01-07", rec_type="weekly")
    login(alice, "dan")
    assert put(alice, task, follow=True).status_code == 200
    login(alice, "bob")
    assert put(alice, task, completed=True).status_code == 200
    (following,) = [t for t in alice.get("/api/tasks?list=team", headers=HOST).get_json() if t["title"] == "Weekly report"]
    assert following["id"] != task["id"] and following["followers"] == ["dan"]


def test_is_following_filters_and_an_assistant_follows_for_its_user(alice, smtp):
    task = new(alice, title="Offer for Acme", assignee="bob")
    other = new(alice, title="Not followed", assignee="bob")
    call = lambda who, tool, **args: "".join(c["text"] for c in alice.post(
        "/mcp", headers={**HOST, "Authorization": f"Bearer {who}-token"},
        json={"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": tool, "arguments": args}}).get_json()["result"]["content"])
    call("dan", "update_task", id=task["id"], follow=True)
    out = call("dan", "search_tasks", list="team")
    assert out.count("the user follows it") == 1
    assert "the user follows it" not in call("bob", "search_tasks", list="team")
    # The filter's word, where the server filters (the Closed view's page).
    for t in (task, other):
        login(alice, "bob")
        assert put(alice, t, completed=True).status_code == 200
    login(alice, "dan")
    page = alice.get("/api/tasks/closed", query_string={"limit": "10", "q": "is:following"}, headers=HOST).get_json()
    assert [t["title"] for t in page["tasks"]] == ["Offer for Acme"] and page["total"] == 1
    login(alice, "bob")
    assert alice.get("/api/tasks/closed", query_string={"limit": "10", "q": "is:following"}, headers=HOST).get_json()["total"] == 0
    call("dan", "update_task", id=task["id"], follow=False)
    login(alice, "dan")
    assert alice.get("/api/tasks/closed", query_string={"limit": "10", "q": "is:following"}, headers=HOST).get_json()["total"] == 0


def test_an_assistant_is_told_all_that_happened_since_its_user_looked(alice, smtp):
    """search_tasks says of a task with news all of it, the oldest first, as
    its card in Updates does: not the latest alone."""
    task = new(alice, title="Offer for Acme", assignee="bob")
    call = lambda who, tool, **args: "".join(c["text"] for c in alice.post(
        "/mcp", headers={**HOST, "Authorization": f"Bearer {who}-token"},
        json={"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": tool, "arguments": args}}).get_json()["result"]["content"])
    assert "update:" not in call("alice", "search_tasks", status="updated")
    login(alice, "bob")
    comment(alice, task, "Called them")
    assert "update: bob commented (" in call("alice", "search_tasks", status="updated")
    comment(alice, task, "They said yes")
    login(alice, "dan")
    comment(alice, task, "Nice")
    login(alice, "bob")
    assert put(alice, task, completed=True).status_code == 200
    out = call("alice", "search_tasks", status="updated")
    # (All within a minute here, where a comment counts as the later one:
    # the order of the three isn't what this asks.)
    said = out.split("update: ", 1)[1].split(" (", 1)[0].split(", ")
    assert sorted(said) == ["bob closed it", "bob commented twice", "dan commented"]
    # Her look takes all of it away.
    login(alice, "alice")
    assert put(alice, task, seen=True).status_code == 200
    assert "update:" not in call("alice", "search_tasks", status="updated")


def test_a_changed_date_or_description_is_news_and_several_saves_are_one(alice, wiki_dir, smtp):
    """Not only a comment: someone else setting, moving or taking away the
    due date, or changing the description, is news for who has the task,
    made it or follows it; the start date for who has it alone. A description saved three times in a row is one
    "described" in the history; what came with giving the task is that."""
    task = new(alice, title="Offer for Acme", assignee="bob", due_date="2026-12-01", description="First")
    login(alice, "bob")
    assert put(alice, task, seen=True).status_code == 200
    assert count(alice) == 0
    login(alice, "alice")
    for text in ("Second", "Third", "Fourth"):
        assert put(alice, task, description=text).status_code == 200
    kept = next(t for t in json.loads((wiki_dir / layout.tasks_file(layout.MAIN, "team")).read_text()) if bare(t["id"]) == bare(task["id"]))
    assert [e["event"] for e in kept["history"]].count("described") == 1
    login(alice, "bob")
    assert count(alice) == 1
    assert put(alice, task, seen=True).status_code == 200
    # His own change of the description is none of his news, and none for alice either
    # unless she has to do with it: she made it, so she is told.
    assert put(alice, task, description="Bob's take").status_code == 200
    assert count(alice) == 0
    login(alice, "alice")
    assert count(alice) == 1
    assert put(alice, task, seen=True).status_code == 200
    # The start date: bob's own planning is no news to alice, who made it;
    # alice's of his task is news to him, who has it (his Today moves).
    login(alice, "bob")
    assert put(alice, task, start_date="2026-11-29").status_code == 200
    login(alice, "alice")
    assert count(alice) == 0
    assert put(alice, task, start_date="2026-11-30").status_code == 200
    login(alice, "bob")
    assert count(alice) == 1
    assert put(alice, task, seen=True).status_code == 200
    login(alice, "alice")
    assert put(alice, task, due_date="2026-12-08").status_code == 200
    login(alice, "bob")
    assert count(alice) == 1


# The box of a list's settings, not ticked.
FOLLOW = '<input type="checkbox" id="list-follow" name="follow" data-own="/tasks/follow-list">'


def list_settings(client, ref):
    """What the settings of the list ref hold for who is signed in: the ids of
    its buttons and boxes and its headings, None without the dialog."""
    page = client.get(f"/tasks?list={ref}", headers=HOST).get_data(as_text=True)
    if '<dialog id="task-settings-modal"' not in page:
        return None
    dialog = page.split('<dialog id="task-settings-modal"', 1)[1].split("</dialog>", 1)[0]
    return re.findall(r"<h3[^>]*>([^<]*)", dialog), re.findall(r'id="(list-(?:rename|for|share|delete)-btn|list-follow|list-unassigned|list-pinned|task-settings-(?:view|where))"', dialog)


def test_a_lists_settings_hold_what_each_may_set(alice):
    """Who manages a shared list has its settings and their own choices, a
    member who doesn't only those, a viewer no settings; of a private list
    there is only the pin beside its own."""
    own = ["list-follow", "list-unassigned", "list-pinned"]
    parts, ids = list_settings(alice, "team")
    assert parts == ["The list", "Only for you"]
    assert ids == ["task-settings-where", "list-rename-btn", "task-settings-view", *own, "list-delete-btn"]
    assert alice.post("/tasks/new-list", data={"name": "errands", "private": "1", "pin": "0"}, headers=HOST).status_code == 302
    assert list_settings(alice, "private/errands") == (
        ["The list", "Only for you"], ["task-settings-where", "list-rename-btn", "list-share-btn", "task-settings-view", "list-pinned", "list-delete-btn"])
    login(alice, "dan")
    assert list_settings(alice, "team") == (["Only for you"], own)
    login(alice, "carol")                                                            # a viewer
    assert list_settings(alice, "team") is None
    login(alice, "alice")
    alice.set_cookie("zone-sharing", "1")
    assert list_settings(alice, "team") is None


def follow_list(client, ref, on=True):
    return client.post("/tasks/follow-list", data={"list": ref, "follow": "1" if on else "0"}, headers=HOST)


def watch_file(wiki_dir, name):
    path = wiki_dir / ".zone" / "watch" / f"{name}.json"
    return json.loads(path.read_text()) if path.exists() else {}


def test_who_follows_a_list_is_told_of_every_task_in_it(alice, wiki_dir, smtp):
    """Following a list (Following a list in docs/spec/tasks.md): opt-in, the
    user's own (their watch file, no commit), and from then on what who
    follows a task is told, of every task in the list, plus a task someone
    else adds. What came before is no news; a task can be unfollowed alone."""
    before = new(alice, title="Old one", assignee="bob")
    mails(smtp, 1)                                                                   # bob's mail about the task given to him
    smtp.mails.clear()
    login(alice, "bob")
    comment(alice, before, "Said before dan followed")
    login(alice, "dan")
    head = alice.get("/tasks?list=team", headers=HOST).get_data(as_text=True)
    assert FOLLOW in head
    assert follow_list(alice, "team").status_code == 302
    assert "#team" in watch_file(wiki_dir, "dan")["lists"]
    assert FOLLOW[:-1] + " checked>" in alice.get("/tasks?list=team", headers=HOST).get_data(as_text=True)
    assert count(alice) == 0                                                         # what was before is no news
    # bob adds a task, and comments on the old one: both are news to dan.
    login(alice, "bob")
    added = new(alice, title="New one")
    comment(alice, before, "Said after")
    login(alice, "dan")
    assert set(updates(alice)) == {added["id"], before["id"]}
    # He unfollows the old one alone: its news goes, the list's stays; Follow takes it back.
    assert put(alice, before, follow=False).status_code == 200
    assert watch_file(wiki_dir, "dan")["unfollowed"] == [bare(before["id"])]
    assert set(updates(alice)) == {added["id"]}
    assert put(alice, before, follow=True).status_code == 200
    assert "unfollowed" not in watch_file(wiki_dir, "dan")
    assert "followers" not in put(alice, before, seen=True).get_json()             # the task's own followers don't change
    # A comment is mailed to who follows the list and asked for it.
    mail_on(alice, "bob", "comments")
    login(alice, "bob")
    assert put(alice, before, seen=True).status_code == 200
    assert follow_list(alice, "team").status_code == 302
    login(alice, "alice")
    comment(alice, added, "On the new one")
    (to, text), = mails(smtp, 1)
    assert to == "bob@example.org" and "Subject: alice commented: New one" in text
    # Renamed, the list is still followed; unfollowed, nothing more is told.
    assert alice.post("/tasks/rename-list", data={"list": "team", "new_name": "crew"}, headers=HOST).status_code == 302
    assert list(watch_file(wiki_dir, "dan")["lists"]) == ["#crew"]
    login(alice, "dan")
    assert put(alice, added, seen=True).status_code == 200
    assert follow_list(alice, "crew", on=False).status_code == 302
    assert watch_file(wiki_dir, "dan") == {}
    login(alice, "bob")
    comment(alice, added, "Nobody follows the list for dan now")
    login(alice, "dan")
    assert count(alice) == 0


def test_only_a_shared_list_by_who_may_change_tasks(alice, wiki_dir, smtp):
    assert alice.post("/tasks/new-list", data={"name": "errands", "private": "1", "pin": "0"}, headers=HOST).status_code == 302
    follow_list(alice, "errands")
    assert "lists" not in watch_file(wiki_dir, "alice")
    assert 'id="list-follow"' not in alice.get("/tasks?list=private/errands", headers=HOST).get_data(as_text=True)
    login(alice, "carol")                                                            # a viewer
    follow_list(alice, "team")
    assert "lists" not in watch_file(wiki_dir, "carol")
    assert 'id="list-follow"' not in alice.get("/tasks?list=team", headers=HOST).get_data(as_text=True)


def test_an_assistant_follows_a_list_for_its_user(alice, wiki_dir, smtp):
    """watch_page with '#name' is Follow this list, at the MCP door."""
    def call(**args):
        resp = alice.post("/mcp", headers={**HOST, "Authorization": "Bearer dan-token"}, json={
            "jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": "watch_page", "arguments": args}}).get_json()
        return resp["result"]["content"][0]["text"], resp["result"].get("isError", False)
    text, err = call(slug="#team")
    assert not err and "follows the task list team" in text
    assert "#team" in watch_file(wiki_dir, "dan")["lists"]
    task = new(alice, title="Added by alice")
    login(alice, "dan")
    found = alice.post("/mcp", headers={**HOST, "Authorization": "Bearer dan-token"}, json={
        "jsonrpc": "2.0", "id": 2, "method": "tools/call", "params": {"name": "search_tasks", "arguments": {"query": "Added by alice"}}}).get_json()
    said = found["result"]["content"][0]["text"]
    assert "alice added it" in said and "the user follows it with its list" in said
    text, err = call(slug="#team", watch=False)
    assert not err and watch_file(wiki_dir, "dan") == {}
    text, err = call(slug="#nosuch")
    assert err and "No list" in text
    assert task["id"]


def reads_main(client, wiki_dir, role, probe):
    """bob's role in the main space now role, taken up (his change of the
    task probe goes through, or once he only reads is refused); alice
    signed in afterwards."""
    (wiki_dir / layout.member_list("main")).write_text(f"members = alice:owns, bob:{role}, dan\n")
    login(client, "bob")
    assert until(lambda: (put(client, probe, title=f"Probe {time.monotonic()}").status_code == 200) == (role != "reads"))
    login(client, "alice")


def bobs_tasks(client):
    """What bob's assistant reads of the list team (search_tasks)."""
    said = client.post("/mcp", headers={**HOST, "Authorization": "Bearer bob-token"}, json={
        "jsonrpc": "2.0", "id": 1, "method": "tools/call",
        "params": {"name": "search_tasks", "arguments": {"list": "team"}}}).get_json()["result"]["content"]
    return "".join(c["text"] for c in said)


def test_who_only_reads_its_space_is_told_nothing_as_its_follower(alice, wiki_dir, smtp):
    """bob follows the task while he writes in the main space; once he only
    reads there his follow doesn't count (he could not let go of it, which
    writes the task): no comment's mail, no Updates, not shown as following
    it, while his name stays in its file; a mention still reaches him, and
    once he writes there again he is told as before, his assistant too."""
    probe, task = new(alice, title="Probe"), new(alice, title="Offer for Acme")
    reads_main(alice, wiki_dir, "writes", probe)
    mail_on(alice, "bob", "comments,mentioned")
    login(alice, "bob")
    assert put(alice, task, follow=True).status_code == 200
    reads_main(alice, wiki_dir, "reads", probe)
    comment(alice, task, "Any news?")
    mails(smtp, 0)
    shown = next(t for t in alice.get("/api/tasks?list=team", headers=HOST).get_json() if t["id"] == task["id"])
    assert "bob" not in shown.get("followers", [])
    assert "bob" in json.dumps(json.loads((wiki_dir / layout.tasks_file(list="team")).read_text()))
    login(alice, "bob")
    assert count(alice) == 0 and task["id"] not in updates(alice)
    assert alice.get("/api/tasks/closed", query_string={"limit": "10", "q": "is:following"}, headers=HOST).get_json()["total"] == 0
    assert "the user follows it" not in bobs_tasks(alice)
    login(alice, "alice")
    comment(alice, task, "@bob have a look")
    (to, text), = mails(smtp, 1)
    assert to == "bob@example.org" and "mentioned you" in text
    smtp.mails.clear()
    reads_main(alice, wiki_dir, "writes", probe)
    comment(alice, task, "Still there?")
    (to, text), = mails(smtp, 1)
    assert to == "bob@example.org" and "alice commented" in text
    assert "the user follows it" in bobs_tasks(alice)


def test_who_only_reads_its_space_is_told_nothing_as_its_assignee(alice, wiki_dir, smtp):
    """A task given to bob while he wrote in the main space counts as no
    one's once he only reads there (not in his My tasks): nor is he told of
    it as the one who has it, by Updates or a comment's mail."""
    probe = new(alice, title="Probe")
    reads_main(alice, wiki_dir, "writes", probe)
    mail_on(alice, "bob", "comments")
    task = new(alice, title="Check the invoice", assignee="bob")
    reads_main(alice, wiki_dir, "reads", probe)
    comment(alice, task, "Any news?")
    mails(smtp, 0)
    login(alice, "bob")
    assert task["id"] not in mine(alice)
    assert count(alice) == 0 and task["id"] not in updates(alice)
