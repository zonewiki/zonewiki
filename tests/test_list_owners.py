"""A shared list has owners (Who manages a list, docs/spec/tasks.md): who made
it, and its space's owners (the main space's at first the admins:
admins:owns). They rename it, delete it and set its settings; whoever else
may write tasks makes and changes its tasks and leaves the list as it is.
A list from before owners is its space's owners'; without users whoever may
write may manage, as before. A space's owners also delete its tasks for
good and remove anyone's comment there; an admin not in a space does none
of it."""

import html
import json
import re
import time

import pytest

from tests import layout
from tests import settings
from tests.conftest import HOST, batch_yes, form_yes, put_yes, write_page

USERS = {"alice": ("alice-pw", "alice-token"), "bob": ("bob-pw", "bob-token"), "dave": ("dave-pw", "dave-token")}


def login(client, name):
    client.post("/logout", headers=HOST)
    assert client.post("/login", data={"username": name, "password": USERS[name][0]}, headers=HOST).status_code == 302
    return client


def registry(wiki):
    return json.loads((wiki / layout.lists_file()).read_text())


def entry(wiki, name):
    return next(l for l in registry(wiki)["lists"] if l["name"] == name)


def page(client, ref):
    return client.get(f"/tasks?list={ref}", headers=HOST).get_data(as_text=True)


@pytest.fixture()
def wiki(client, git_wiki_dir, monkeypatch):
    """alice is an admin, bob and dave editors; bob made the shared list ops."""
    monkeypatch.setattr(settings, "USERS", dict(USERS))
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"role": "admin"}})
    login(client, "bob")
    assert client.post("/tasks/new-list", data={"name": "ops"}, headers=HOST).status_code == 302
    return git_wiki_dir


def test_a_shared_list_is_its_makers(client, wiki):
    assert entry(wiki, "ops") == {"name": "ops", "owners": ["bob"]}
    # A private list has no owners to name: it is its user's.
    assert client.post("/tasks/new-list", data={"name": "mine", "private": "1"}, headers=HOST).status_code == 302
    assert '"owners"' not in (wiki / layout.lists_file(layout.own("bob"))).read_text()
    # Made shared, it is theirs to manage.
    assert form_yes(client, "/tasks/share-list", {"list": "private/mine"}).status_code == 302
    assert entry(wiki, "mine") == {"name": "mine", "owners": ["bob"]}


def test_a_member_changes_its_tasks_and_leaves_the_list(client, wiki):
    login(client, "dave")
    # Its tasks are his to make and change.
    made = client.post("/api/tasks", json={"title": "Rotate the keys", "list": "ops"}, headers=HOST)
    assert made.status_code == 201
    assert client.put(f"/api/tasks/{made.get_json()['id']}", json={"title": "Rotate keys"}, headers=HOST).status_code == 200
    # The list itself is not: no Rename… or Delete… in its menu, and the routes refuse.
    html = page(client, "ops")
    assert 'id="list-rename-btn"' not in html and 'id="list-delete-btn"' not in html and 'id="list-pin-btn"' in html
    assert "data-settings-list=" not in html                     # no List settings… for the list
    before = (wiki / layout.lists_file()).read_text()
    resp = client.post("/tasks/rename-list", data={"list": "ops", "new_name": "daves"}, headers=HOST)
    assert resp.status_code == 403 and "bob's list" in resp.get_data(as_text=True)
    assert client.post("/tasks/delete-list", data={"list": "ops", "to": ""}, headers=HOST).status_code == 403
    resp = client.post("/api/tasks/settings", json={"list": "ops", "set": {"limit": "3"}}, headers=HOST)
    assert resp.status_code == 403 and "bob's list" in resp.get_json()["error"]
    assert (wiki / layout.lists_file()).read_text() == before
    # An assistant of his is refused the same way.
    out = client.post("/mcp", headers={**HOST, "Authorization": "Bearer dave-token"}, json={
        "jsonrpc": "2.0", "id": 1, "method": "tools/call",
        "params": {"name": "rename_task_list", "arguments": {"list": "ops", "new_name": "daves", "summary": "x"}}}).get_json()
    assert "bob's list" in json.dumps(out) and (wiki / layout.lists_file()).read_text() == before


@pytest.mark.parametrize("who", ["bob", "alice"])
def test_its_owner_and_an_admin_manage_it(client, wiki, who):
    login(client, who)
    html = page(client, "ops")
    assert 'id="list-rename-btn"' in html and 'id="list-delete-btn"' in html and 'data-settings-list="ops"' in html
    assert client.post("/api/tasks/settings", json={"list": "ops", "set": {"limit": "3"}}, headers=HOST).status_code == 200
    resp = client.post("/tasks/rename-list", data={"list": "ops", "new_name": "operations"}, headers=HOST)
    assert resp.headers["Location"] == "/tasks?list=operations"
    assert entry(wiki, "operations") == {"name": "operations", "limit": "3", "owners": ["bob"]}   # still bob's
    assert client.post("/tasks/delete-list", data={"list": "operations", "to": ""}, headers=HOST).headers["Location"] == "/tasks"
    assert all(l["name"] != "operations" for l in registry(wiki)["lists"])


def test_a_member_exports_and_imports_the_lists_tasks(client, wiki):
    # Export and Import… are no list settings: dave, who doesn't manage
    # the list, has them in the ⋯ menu (on /tasks the page's) all the same.
    client.post("/api/tasks", json={"title": "Rotate the keys", "list": "ops"}, headers=HOST)
    login(client, "dave")
    html = page(client, "ops")
    assert 'id="task-more-btn"' in html and 'data-writes="1"' in html and 'id="task-import-modal"' in html
    assert 'data-tasks-action="export"' in html and 'data-tasks-action="import"' in html
    assert "data-settings-" not in html                               # no List settings…
    out = client.get("/api/tasks/export?list=ops", headers=HOST).get_json()
    assert [t["title"] for t in out["tasks"]] == ["Rotate the keys"]


def test_a_list_from_before_owners_is_its_spaces_owners(client, wiki):
    # The main space's: its first list makes the admins its owners (admins:owns).
    reg = registry(wiki)
    reg["lists"].append({"name": "old"})
    (wiki / layout.lists_file()).write_text(json.dumps(reg))
    login(client, "bob")
    assert 'id="list-rename-btn"' not in page(client, "old")
    resp = client.post("/tasks/rename-list", data={"list": "old", "new_name": "older"}, headers=HOST)
    assert resp.status_code == 403 and "changed by the owners of its space" in resp.get_data(as_text=True)
    login(client, "alice")
    assert client.post("/tasks/rename-list", data={"list": "old", "new_name": "older"}, headers=HOST).headers["Location"] == "/tasks?list=older"


def test_without_an_admin_a_writer_manages_only_what_they_made(client, git_wiki_dir, monkeypatch):
    # A wiki with no admin: the main space's admins:owns takes in no one, so
    # its lists are their makers' alone; the space is an admin's to hand on,
    # not everyone's to manage.
    monkeypatch.setattr(settings, "USERS", dict(USERS))
    login(client, "bob")
    assert client.post("/tasks/new-list", data={"name": "ops"}, headers=HOST).status_code == 302
    made = client.post("/api/tasks", json={"title": "Rotate the keys", "list": "ops"}, headers=HOST).get_json()
    login(client, "dave")
    assert 'id="list-rename-btn"' not in page(client, "ops")
    assert client.post("/tasks/rename-list", data={"list": "ops", "new_name": "daves"}, headers=HOST).status_code == 403
    assert client.delete(f"/api/tasks/{made['id']}", headers=HOST).status_code == 403
    login(client, "bob")
    assert client.post("/tasks/rename-list", data={"list": "ops", "new_name": "bobs"}, headers=HOST).headers["Location"] == "/tasks?list=bobs"


def test_without_users_a_list_has_no_owners(client, git_wiki_dir):
    assert client.post("/tasks/new-list", data={"name": "shop"}, headers=HOST).status_code == 302
    assert entry(git_wiki_dir, "shop") == {"name": "shop"}
    assert 'id="list-rename-btn"' in page(client, "shop")


# ── A made space's lists: its owners' ────────────────────────────────────────
#
# garden: bob owns it, erin owns it through the group crew, carol and dave
# write in it; alice, the admin, is not in it. carol made the list seeds,
# a task in it and a comment on it.

SPACE_USERS = {name: (f"{name}-pw", f"{name}-token") for name in ("alice", "bob", "carol", "dave", "erin")}


def sign_in(client, name):
    client.post("/logout", headers=HOST)
    assert client.post("/login", data={"username": name, "password": SPACE_USERS[name][0]}, headers=HOST).status_code == 302
    return client


def write_space(wiki, name, text):
    path = wiki / ".zone/spaces" / name
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(text)
    path.chmod(0o600)
    time.sleep(1.1)           # a look at the spaces' files is at most once a second


def choices(html_text):
    """The lists the task app is given (data-lists), by ref."""
    raw = html.unescape(re.search(r'data-lists="([^"]*)"', html_text).group(1))
    return {c["ref"]: c for c in json.loads(raw)}


@pytest.fixture()
def garden(client, git_wiki_dir, monkeypatch):
    monkeypatch.setattr(settings, "USERS", dict(SPACE_USERS))
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"role": "admin"}, "erin": {"groups": "crew"}})
    write_space(git_wiki_dir, "garden", "members = bob:owns, @crew:owns, carol:writes, dave:writes\n")
    sign_in(client, "carol")
    resp = client.post("/tasks/new-list", data={"name": "seeds", "for": "group:garden"}, headers=HOST)
    assert resp.headers["Location"] == "/tasks?list=garden/seeds", resp.headers["Location"]
    task = client.post("/api/tasks", json={"title": "Sow the beans", "list": "garden/seeds"}, headers=HOST).get_json()
    task = client.post(f"/api/tasks/{task['id']}/comments", json={"text": "Soak them first"}, headers=HOST).get_json()
    return {"wiki": git_wiki_dir, "task": task["id"], "comment": task["comments"][0]["id"]}


def space_tasks(wiki):
    """The text of every task file of garden."""
    return "".join(f.read_text() for f in sorted((wiki / layout.tasks(layout.space("garden"))).rglob("*.json")) if f.name != "lists.json")


def space_registry(wiki):
    return json.loads((wiki / layout.lists_file(layout.space("garden"))).read_text())


@pytest.mark.parametrize("who", ["bob", "erin"])
def test_a_spaces_owner_manages_its_lists_tasks_and_comments(client, garden, who):
    """bob owns garden, erin through her group: neither made seeds, its task
    or its comment, and each manages the list, deletes the task for good
    and removes the comment."""
    sign_in(client, who)
    html_text = page(client, "garden/seeds")
    assert 'id="list-rename-btn"' in html_text and 'id="list-delete-btn"' in html_text and 'data-settings-list="garden/seeds"' in html_text
    assert choices(html_text)["garden/seeds"].get("owns") is True
    assert client.post("/api/tasks/settings", json={"list": "garden/seeds", "set": {"limit": "3"}}, headers=HOST).status_code == 200
    resp = client.post("/tasks/rename-list", data={"list": "garden/seeds", "new_name": "sowing"}, headers=HOST)
    assert resp.headers["Location"] == "/tasks?list=garden/sowing", resp.headers["Location"]
    t, c = garden["task"], garden["comment"]
    assert client.delete(f"/api/tasks/{t}/comments/{c}", headers=HOST).status_code == 200
    assert client.delete(f"/api/tasks/{t}", headers=HOST).status_code == 204
    assert client.post("/tasks/delete-list", data={"list": "garden/sowing", "to": ""}, headers=HOST).headers["Location"] == "/tasks"
    assert all(l["name"] != "sowing" for l in space_registry(garden["wiki"])["lists"])


def test_a_member_who_writes_manages_none_of_it(client, garden):
    """dave writes in garden: he changes seeds' tasks, and leaves the list,
    carol's task and carol's comment as they are."""
    sign_in(client, "dave")
    html_text = page(client, "garden/seeds")
    assert 'id="list-rename-btn"' not in html_text and 'id="list-delete-btn"' not in html_text
    assert "owns" not in choices(html_text)["garden/seeds"]
    t, c = garden["task"], garden["comment"]
    assert client.put(f"/api/tasks/{t}", json={"title": "Sow the broad beans"}, headers=HOST).status_code == 200
    before = (garden["wiki"] / layout.lists_file(layout.space("garden"))).read_text()
    resp = client.post("/tasks/rename-list", data={"list": "garden/seeds", "new_name": "daves"}, headers=HOST)
    assert resp.status_code == 403 and "carol's list" in resp.get_data(as_text=True) and "owners" in resp.get_data(as_text=True)
    assert client.post("/tasks/delete-list", data={"list": "garden/seeds", "to": ""}, headers=HOST).status_code == 403
    assert client.post("/api/tasks/settings", json={"list": "garden/seeds", "set": {"limit": "3"}}, headers=HOST).status_code == 403
    assert (garden["wiki"] / layout.lists_file(layout.space("garden"))).read_text() == before
    resp = client.delete(f"/api/tasks/{t}/comments/{c}", headers=HOST)
    assert resp.status_code == 403
    resp = client.delete(f"/api/tasks/{t}", headers=HOST)
    assert resp.status_code == 403 and "space's owners" in resp.get_data(as_text=True)
    assert "Soak them first" in space_tasks(garden["wiki"])


def test_an_admin_outside_the_space_manages_none_of_it(client, garden):
    """alice is an admin and not in garden: its list, task and comment are
    to her what ones that don't exist are."""
    sign_in(client, "alice")
    t, c = garden["task"], garden["comment"]
    ghost = "0b7c1b0e-3c6e-4c56-9d8e-2a6f1f3b9a10"
    answers = []
    for name, task, comment in (("garden/seeds", t, c), ("garden/nosuch", ghost, c)):
        rename = client.post("/tasks/rename-list", data={"list": name, "new_name": "alices"}, headers=HOST)
        settings_ = client.post("/api/tasks/settings", json={"list": name, "set": {"limit": "3"}}, headers=HOST)
        drop = client.delete(f"/api/tasks/{task}/comments/{comment}", headers=HOST)
        delete = client.delete(f"/api/tasks/{task}", headers=HOST)
        answers.append([(r.status_code, r.headers.get("Location", "").replace(name, "?"), r.get_data(as_text=True).replace(name, "?").replace(task, "?"))
                        for r in (rename, settings_, drop, delete)])
    assert answers[0] == answers[1]
    text = space_tasks(garden["wiki"])
    assert "Sow the beans" in text and "Soak them first" in text


def test_an_admin_who_only_writes_in_the_space_manages_none_of_it(client, garden):
    """alice, the admin, is let into garden to write: she changes its
    tasks, and leaves the list, carol's task and carol's comment as a member
    who writes does."""
    write_space(garden["wiki"], "garden", "members = bob:owns, @crew:owns, carol:writes, dave:writes, alice:writes\n")
    sign_in(client, "alice")
    html_text = page(client, "garden/seeds")
    assert 'id="list-rename-btn"' not in html_text and "owns" not in choices(html_text)["garden/seeds"]
    t, c = garden["task"], garden["comment"]
    assert client.put(f"/api/tasks/{t}", json={"title": "Sow the broad beans"}, headers=HOST).status_code == 200
    assert client.post("/tasks/rename-list", data={"list": "garden/seeds", "new_name": "alices"}, headers=HOST).status_code == 403
    assert client.delete(f"/api/tasks/{t}/comments/{c}", headers=HOST).status_code == 403
    assert client.delete(f"/api/tasks/{t}", headers=HOST).status_code == 403
    assert "Soak them first" in space_tasks(garden["wiki"])


def test_a_general_made_by_a_members_restore_is_not_theirs(client, garden):
    """dave restores a task of garden whose list is gone: garden's general
    is made for it, and it is its space's owners', not his."""
    sign_in(client, "dave")
    snap = {"id": "r-1", "title": "Mulch", "list": "long-gone", "space": "garden"}
    assert client.post("/api/tasks/restore", json={"tasks": [snap]}, headers=HOST).status_code == 201
    general = next(l for l in space_registry(garden["wiki"])["lists"] if l["name"] == "general")
    assert "owners" not in general, general
    resp = client.post("/tasks/rename-list", data={"list": "garden/general", "new_name": "daves"}, headers=HOST)
    assert resp.status_code == 403, resp.headers.get("Location")
    sign_in(client, "bob")
    resp = client.post("/api/tasks/settings", json={"list": "garden/general", "set": {"limit": "3"}}, headers=HOST)
    assert resp.status_code == 200, resp.get_data(as_text=True)


def test_a_general_made_by_a_members_list_delete_is_not_theirs(client, garden):
    """dave only writes in garden. He makes a list, puts a task in it and
    deletes it with no list named: garden's general is made for the task,
    and it is its space's owners', not his, though he managed the list it
    came from: later deletes, restores and imports put others' tasks there."""
    sign_in(client, "dave")
    assert client.post("/tasks/new-list", data={"name": "mine", "for": "group:garden"}, headers=HOST).status_code == 302
    assert client.post("/api/tasks", json={"title": "Water", "list": "garden/mine"}, headers=HOST).status_code == 201
    assert client.post("/tasks/delete-list", data={"list": "garden/mine", "to": ""}, headers=HOST).status_code == 302
    general = next(l for l in space_registry(garden["wiki"])["lists"] if l["name"] == "general")
    assert "owners" not in general, general
    resp = client.post("/api/tasks/settings", json={"list": "garden/general", "set": {"limit": "3"}}, headers=HOST)
    assert resp.status_code == 403, resp.get_data(as_text=True)
    sign_in(client, "bob")
    assert client.post("/api/tasks/settings", json={"list": "garden/general", "set": {"limit": "3"}}, headers=HOST).status_code == 200


def test_a_generals_own_owners_from_before_manage_nothing(client, garden):
    """A general an older Zonewiki gave owners (who deleted a list into it)
    is its space's owners' all the same: its own owners are not read."""
    reg = space_registry(garden["wiki"])
    reg["lists"].append({"name": "general", "owners": ["dave"]})
    (garden["wiki"] / layout.lists_file(layout.space("garden"))).write_text(json.dumps(reg))
    sign_in(client, "dave")
    assert 'id="list-rename-btn"' not in page(client, "garden/general")
    resp = client.post("/api/tasks/settings", json={"list": "garden/general", "set": {"limit": "3"}}, headers=HOST)
    assert resp.status_code == 403, resp.get_data(as_text=True)
    assert client.post("/tasks/delete-list", data={"list": "garden/general", "to": ""}, headers=HOST).status_code == 403
    sign_in(client, "bob")
    assert client.post("/api/tasks/settings", json={"list": "garden/general", "set": {"limit": "3"}}, headers=HOST).status_code == 200


def test_a_generals_owners_from_before_go_with_its_name(client, garden):
    """bob, garden's owner, renames a general an older Zonewiki gave owners:
    the renamed list's entry names none, so dave, whom it named, manages it
    no more than he managed general."""
    reg = space_registry(garden["wiki"])
    reg["lists"].append({"name": "general", "owners": ["dave"]})
    (garden["wiki"] / layout.lists_file(layout.space("garden"))).write_text(json.dumps(reg))
    sign_in(client, "bob")
    resp = client.post("/tasks/rename-list", data={"list": "garden/general", "new_name": "chores"}, headers=HOST)
    assert resp.status_code == 302 and "chores" in resp.headers["Location"], resp.headers.get("Location")
    chores = next(l for l in space_registry(garden["wiki"])["lists"] if l["name"] == "chores")
    assert "owners" not in chores, chores
    sign_in(client, "dave")
    resp = client.post("/api/tasks/settings", json={"list": "garden/chores", "set": {"limit": "3"}}, headers=HOST)
    assert resp.status_code == 403, resp.get_data(as_text=True)


def test_a_members_first_task_in_its_spaces_general_makes_it(client, garden):
    """dave only writes in garden, which has no general: his new task there
    (where an embed on a garden page starts it) makes it, with no owners,
    and carol, another member, sees the task. alice, an admin outside
    garden, is told there is no list, as for a name no list has, and
    nothing is written."""
    wiki = garden["wiki"]
    before = space_registry(wiki)
    sign_in(client, "alice")
    said = []
    for ref in ("garden/general", "garden/nosuch"):
        resp = client.post("/api/tasks", json={"title": "Mulch", "list": ref}, headers=HOST)
        said.append((resp.status_code, resp.get_data(as_text=True).replace(ref, "?")))
    assert said[0] == said[1] and said[0][0] == 400, said
    assert space_registry(wiki) == before and "Mulch" not in space_tasks(wiki)
    sign_in(client, "dave")
    resp = client.post("/api/tasks", json={"title": "Mulch", "list": "garden/general"}, headers=HOST)
    assert resp.status_code == 201 and resp.get_json()["list"] == "garden/general", resp.get_data(as_text=True)
    general = next(l for l in space_registry(wiki)["lists"] if l["name"] == "general")
    assert "owners" not in general, general
    resp = client.post("/api/tasks", json={"title": "Weed", "list": "garden/plans"}, headers=HOST)
    assert resp.status_code == 400, resp.get_data(as_text=True)
    sign_in(client, "carol")
    titles = [t["title"] for t in client.get("/api/tasks", query_string={"list": "garden/general"}, headers=HOST).get_json()]
    assert titles == ["Mulch"], titles


def embeds_new_lists(client, slug):
    """Of each task app on the page, not the hidden one of c t: what a new
    task made there starts in (data-new-list, "" none: the Inbox), with
    the lists it is given (data-lists)."""
    text = client.get(f"/page/{slug}", headers=HOST).get_data(as_text=True)
    out = []
    for tag in re.findall(r'<div class="tasks-app"[^>]*>', text):
        if "data-headless" not in tag:
            m = re.search(r'data-new-list="([^"]*)"', tag)
            out.append((html.unescape(m.group(1)) if m else "", choices(tag)))
    assert out, text
    return out


def test_an_embed_of_every_task_starts_a_new_one_in_its_spaces_general(client, garden):
    """An embed of no list on a page of the main space or of garden starts
    a new task in that space's general, offered in the List field before
    it is there, for carol, who writes in both. On her own and her private
    space's pages, in an embed of a list, My tasks or the Inbox, and in a
    space she only reads, it is her Inbox, as before."""
    wiki = garden["wiki"]
    write_space(wiki, "commons", "members = everyone:reads, bob:owns\n")
    write_space(wiki, "~carol/journal", "title = Journal\n")
    pages = {"notes": "[[tasks:]]", layout.space("garden", "beds"): "[[tasks: tag=weed]]",
             layout.own("carol", "mine"): "[[tasks:]]", layout.own("carol", "journal/index"): "[[tasks:]]",
             layout.space("garden", "lists"): "[[tasks: list=seeds]]\n\n[[tasks: mine=1]]\n\n[[tasks: list=inbox]]",
             layout.space("commons", "index"): "[[tasks:]]"}
    for slug, text in pages.items():
        write_page(wiki, slug, f"# Page\n\n{text}\n")
    sign_in(client, "carol")
    [(ref, lists)] = embeds_new_lists(client, layout.space("garden", "beds"))
    assert ref == "garden/general" and lists[ref]["space"] == "garden" and "reads" not in lists[ref], lists.get(ref)
    [(ref, lists)] = embeds_new_lists(client, "notes")
    assert ref == "general" and lists[ref]["space"] == "main", lists.get(ref)
    for slug in (layout.own("carol", "mine"), layout.own("carol", "journal/index"), layout.space("garden", "lists"), layout.space("commons", "index")):
        for ref, lists in embeds_new_lists(client, slug):
            assert ref == "" and "garden/general" not in lists and "general" not in lists, slug
    # Made by its first task, it is given once.
    assert client.post("/api/tasks", json={"title": "Weed", "list": "garden/general"}, headers=HOST).status_code == 201
    [(ref, lists)] = embeds_new_lists(client, layout.space("garden", "beds"))
    assert ref == "garden/general" and list(lists).count(ref) == 1


def test_an_embed_filtered_by_person_starts_a_new_task_in_the_inbox(client, garden):
    """Per option of an embed of no list on garden's page: one that shows
    each reader their own (assignee=, whatever it names, the empty one too)
    is a personal view, as My tasks, and keeps a new task in the typist's
    Inbox; a filter by tag, a tab, a grouping and the options an embed
    ignores (limit, labels, new, keep, pin) show the space's tasks as such:
    its general."""
    general = ["", "tag=weed", "tag=-weed", "view=open", "group=person", "limit=3",
               "labels=a,b,c", "new=weed", "keep=1", "pin=1"]
    inbox = ["assignee=me", "assignee=carol", "assignee=bob", "assignee=none", "assignee=-bob",
             "assignee=me|none", "assignee=", "tag=weed assignee=me", "mine=1", "list=inbox"]
    embeds = "\n\n".join(f"[[tasks: {o}]]" for o in general + inbox)
    write_page(garden["wiki"], layout.space("garden", "beds"), f"# Beds\n\n{embeds}\n")
    sign_in(client, "carol")
    got = [ref for ref, _ in embeds_new_lists(client, layout.space("garden", "beds"))]
    want = ["garden/general"] * len(general) + [""] * len(inbox)
    assert dict(zip(general + inbox, got)) == dict(zip(general + inbox, want))


def test_without_users_an_embed_starts_a_new_task_in_the_inbox(client, git_wiki_dir):
    write_page(git_wiki_dir, "notes", "# Notes\n\n[[tasks:]]\n")
    [(ref, _)] = embeds_new_lists(client, "notes")
    assert ref == ""


def tool_as(client, who, tool, **args):
    """The JSON-RPC answer to who's assistant calling tool with args."""
    return client.post("/mcp", headers={**HOST, "Authorization": f"Bearer {SPACE_USERS[who][1]}"}, json={
        "jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": tool, "arguments": args}}).get_json()


GENERAL_REFUSED = "that lose their list, so only the space"


def test_a_member_makes_no_list_called_general(client, garden):
    """dave, who only writes in garden, may not make a list general there:
    it takes garden's lost tasks, so it is its owners' to make. New list…
    goes back to its dialog, which says why; the task app's New list… and
    his assistant are refused alike. bob, garden's owner, makes it."""
    sign_in(client, "dave")
    before = space_registry(garden["wiki"])
    resp = client.post("/tasks/new-list", data={"name": "general", "for": "group:garden"}, headers=HOST)
    assert resp.status_code == 302 and resp.headers["Location"].startswith("/tasks?newlist_name=general"), resp.headers.get("Location")
    said = html.unescape(client.get(resp.headers["Location"], headers=HOST).get_data(as_text=True))
    assert GENERAL_REFUSED in said and "ask one of them" in said
    resp = client.post("/api/tasks/lists", json={"name": "general", "for": "group:garden"}, headers=HOST)
    assert resp.status_code == 400 and GENERAL_REFUSED in resp.get_json()["error"], resp.get_data(as_text=True)
    out = tool_as(client, "dave", "create_task_list", name="general", space="garden", summary="x")
    assert GENERAL_REFUSED in json.dumps(out), out
    assert space_registry(garden["wiki"]) == before
    sign_in(client, "bob")
    resp = client.post("/tasks/new-list", data={"name": "general", "for": "group:garden"}, headers=HOST)
    assert resp.headers["Location"] == "/tasks?list=garden/general", resp.headers["Location"]


def test_a_list_whose_name_looks_like_general_is_its_spaces_owners(client, garden):
    """dave may not make a list whose name looks like general (full-width)
    in garden either. bob makes one, and deletes a list there with no other
    named: its task goes to that list, which dave can't rename."""
    lookalike = "ｇｅｎｅｒａｌ"
    sign_in(client, "dave")
    resp = client.post("/tasks/new-list", data={"name": lookalike, "for": "group:garden"}, headers=HOST)
    assert resp.status_code == 302 and resp.headers["Location"].startswith("/tasks?newlist_name="), resp.headers.get("Location")
    assert sorted(l["name"] for l in space_registry(garden["wiki"])["lists"]) == ["seeds"]
    sign_in(client, "bob")
    for name in (lookalike, "beds"):
        assert client.post("/tasks/new-list", data={"name": name, "for": "group:garden"}, headers=HOST).status_code == 302
    task = client.post("/api/tasks", json={"list": "garden/beds", "title": "Water the ferns"}, headers=HOST).get_json()
    assert client.post("/tasks/delete-list", data={"list": "garden/beds", "to": ""}, headers=HOST).status_code == 302
    assert sorted(l["name"] for l in space_registry(garden["wiki"])["lists"]) == ["seeds", lookalike]
    sign_in(client, "dave")
    assert {t["id"]: t["list"] for t in client.get("/api/tasks", headers=HOST).get_json()}[task["id"]] == f"garden/{lookalike}"
    resp = client.post("/tasks/rename-list", data={"list": f"garden/{lookalike}", "new_name": "daves"}, headers=HOST)
    assert resp.status_code == 403


def test_a_generals_owners_from_before_are_not_named_in_its_refusal(client, garden):
    """Refused, dave and carol read that general is its space's owners',
    not that it is dave's: the owners an older Zonewiki wrote are no one's."""
    reg = space_registry(garden["wiki"])
    reg["lists"].append({"name": "general", "owners": ["dave"]})
    (garden["wiki"] / layout.lists_file(layout.space("garden"))).write_text(json.dumps(reg))
    for who in ("dave", "carol"):
        sign_in(client, who)
        resp = client.post("/api/tasks/settings", json={"list": "garden/general", "set": {"limit": "3"}}, headers=HOST)
        assert resp.status_code == 403
        said = resp.get_json()["error"]
        assert "dave" not in said and "changed by the owners of its space" in said, f"{who}: {said}"


def test_all_tasks_settings_are_the_main_spaces_owners(client, wiki):
    """The settings of All tasks are kept in the main space's registry: its
    owners change them (alice, an admin: admins:owns), whoever else writes
    there doesn't."""
    login(client, "dave")
    before = (wiki / layout.lists_file()).read_text()
    resp = client.post("/api/tasks/settings", json={"all": True, "was": "", "set": {"limit": "7"}}, headers=HOST)
    assert resp.status_code == 403 and (wiki / layout.lists_file()).read_text() == before
    assert "data-settings-raw" not in client.get("/tasks", headers=HOST).get_data(as_text=True)
    login(client, "alice")
    assert "data-settings-raw" in client.get("/tasks", headers=HOST).get_data(as_text=True)
    assert client.post("/api/tasks/settings", json={"all": True, "was": "", "set": {"limit": "7"}}, headers=HOST).status_code == 200


# ── A move to another space ─────────────────────────────────────────────────


def shed(client):
    """dave makes a space shed where everyone writes, with a list box."""
    sign_in(client, "dave")
    resp = client.post("/spaces", data={"name": "shed", "title": "", "members": "everyone"}, headers=HOST)
    assert resp.status_code == 303, resp.get_data(as_text=True)[:500]
    client.post("/tasks/new-list", data={"name": "box", "for": "group:shed"}, headers=HOST)


def refused_in_place(client, resp, mend):
    """resp went back to its list's dialog, which says the general refusal
    and mend, what to do instead."""
    loc = resp.headers.get("Location", "")
    assert resp.status_code == 302 and loc.startswith("/tasks?list="), loc
    said = html.unescape(client.get(loc, headers=HOST).get_data(as_text=True))
    assert GENERAL_REFUSED in said and mend in said


def test_a_member_renames_no_list_to_general(client, garden):
    """dave may not rename his list in garden to general: the Rename…
    dialog says why, his assistant is refused alike; bob, garden's owner,
    renames it so."""
    sign_in(client, "dave")
    assert client.post("/tasks/new-list", data={"name": "mine", "for": "group:garden"}, headers=HOST).status_code == 302
    before = space_registry(garden["wiki"])
    refused_in_place(client, client.post("/tasks/rename-list", data={"list": "garden/mine", "new_name": "general"}, headers=HOST), "choose another name")
    out = tool_as(client, "dave", "rename_task_list", list="garden/mine", new_name="general", summary="x")
    assert GENERAL_REFUSED in json.dumps(out), out
    assert space_registry(garden["wiki"]) == before
    sign_in(client, "bob")
    resp = client.post("/tasks/rename-list", data={"list": "garden/mine", "new_name": "general"}, headers=HOST)
    assert resp.headers["Location"] == "/tasks?list=garden/general", resp.headers.get("Location")


def test_a_member_moves_or_shares_no_general_into_a_space(client, garden):
    """dave owns shed and his own lists, and only writes in garden: shed's
    general doesn't go to garden by Who sees…, nor his own general by Make
    shared…; each dialog says why, and garden gets no general."""
    shed(client)
    assert client.post("/tasks/new-list", data={"name": "general", "for": "group:shed"}, headers=HOST).status_code == 302
    assert client.post("/tasks/new-list", data={"name": "general", "private": "1"}, headers=HOST).status_code == 302
    refused_in_place(client, form_yes(client, "/tasks/list-for", {"list": "shed/general", "for": "group:garden"}), "rename the list first, choose another space")
    refused_in_place(client, form_yes(client, "/tasks/share-list", {"list": "private/general", "for": "group:garden"}), "rename the list first, choose another space")
    assert all(l["name"] != "general" for l in space_registry(garden["wiki"])["lists"])


def test_a_move_to_another_space_changes_no_comment_in_the_same_write(client, garden):
    """dave's move of carol's task to shed together with its comments taken
    off is refused, the task as it was; the move alone goes through."""
    shed(client)
    t = garden["task"]
    together = put_yes(client, t, {"list": "shed/box", "comments": []})
    assert together.status_code in (400, 403), together.get_data(as_text=True)[:300]
    assert "Soak them first" in space_tasks(garden["wiki"])
    assert put_yes(client, t, {"list": "shed/box"}).status_code == 200


def test_a_batch_whose_target_fails_loses_no_task(client, garden):
    """A batch moving carol's task and one of dave's to shed, where the
    file shed's list is kept in can't be written: both stay in garden."""
    shed(client)
    mine = client.post("/api/tasks", json={"title": "Dave's own", "list": "garden/seeds"}, headers=HOST).get_json()["id"]
    box = garden["wiki"] / layout.list_dir(layout.space("shed"), "box")
    box.parent.mkdir(parents=True, exist_ok=True)
    box.write_text("in the way")
    entries = [{"id": garden["task"], "list": "shed/box"}, {"id": mine, "list": "shed/box"}]
    resp = client.post("/api/tasks/batch-update", json={"tasks": entries}, headers=HOST)
    while resp.status_code == 409 and "confirm" in resp.get_json():  # each task asked in turn
        asked = resp.get_json()
        entries = [{**e, "confirm": asked["confirm"]} if e["id"] == asked["id"] else e for e in entries]
        resp = client.post("/api/tasks/batch-update", json={"tasks": entries}, headers=HOST)
    assert resp.status_code >= 400, resp.get_data(as_text=True)
    text = space_tasks(garden["wiki"])
    assert "Sow the beans" in text and "Dave's own" in text
