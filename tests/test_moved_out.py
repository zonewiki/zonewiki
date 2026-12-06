"""What the space a task left keeps of it (Moved out in docs/spec/tasks.md):
a task moved to a list of another space stays with the list it left, as
it was stored before the write that moved it, comments included, under
Moved out, where anyone who writes there restores it as a task of its
own. So a writer who moves another's task into a space he owns, and
deletes it or its comments there, leaves the space it came from with the
task as it was."""

import html
import pathlib
import re

from tests import layout
from tests import said as say
from tests.conftest import HOST, form_yes, put_yes
from tests.test_list_owners import garden, login, sign_in, wiki, write_space  # noqa: F401 (fixtures)


def all_task_text(root):
    """Every task file's text, and what Moved out keeps, of every space."""
    return "".join(p.read_text() for p in pathlib.Path(root).rglob("_tasks/**/*.json") if p.name != "lists.json")


def make_space(client, name, members):
    resp = client.post("/spaces", data={"name": name, "title": "", "members": members}, headers=HOST)
    assert resp.status_code == 303, resp.get_data(as_text=True)[:500]


def moved_out(client, ref):
    resp = client.get("/api/tasks/moved-out", query_string={"list": ref}, headers=HOST)
    assert resp.status_code == 200, resp.get_data(as_text=True)
    return resp.get_json()["entries"]


def restore(client, ref, entry):
    return client.post("/api/tasks/moved-out/restore", json={"list": ref, "id": entry}, headers=HOST)


# ── A writer's move into a space of his own ─────────────────────────────────
#
# garden (test_list_owners): bob and erin own it, carol and dave write;
# carol made garden/seeds, "Sow the beans" in it and "Soak them first" on
# it. dave makes a space shed where everyone writes (no one in garden loses
# the task by the move) and owns it.


def test_a_writer_deletes_others_task_for_good_by_moving_it_to_a_space_he_makes(client, garden):
    """dave moves carol's task to shed, says yes, and deletes it for good
    there, as shed's owner: garden keeps it, and carol restores it."""
    sign_in(client, "dave")
    make_space(client, "shed", "everyone")
    client.post("/tasks/new-list", data={"name": "box", "for": "group:shed"}, headers=HOST)
    t = garden["task"]
    moved = put_yes(client, t, {"list": "shed/box"})
    assert moved.status_code == 200, moved.get_data(as_text=True)[:300]
    assert client.delete(f"/api/tasks/{t}", headers=HOST).status_code == 204
    assert "Sow the beans" in all_task_text(garden["wiki"]), "carol's task is deleted for good by dave"
    sign_in(client, "carol")
    entry, = moved_out(client, "garden/seeds")
    back = restore(client, "garden/seeds", entry["id"])
    assert back.status_code == 201, back.get_data(as_text=True)
    task, = back.get_json()["tasks"]
    assert task["title"] == "Sow the beans" and [c["text"] for c in task["comments"]] == ["Soak them first"]


def test_a_writer_removes_others_comment_by_moving_the_task_in_one_put(client, garden):
    """The move and the comments without carol's in one PUT is refused; in
    two steps, the move then the comment's delete as shed's owner, garden
    keeps the comment."""
    sign_in(client, "dave")
    make_space(client, "shed", "everyone")
    client.post("/tasks/new-list", data={"name": "box", "for": "group:shed"}, headers=HOST)
    t = garden["task"]
    together = put_yes(client, t, {"list": "shed/box", "comments": []})
    assert together.status_code in (400, 403), together.get_data(as_text=True)[:300]
    assert put_yes(client, t, {"list": "shed/box"}).status_code == 200
    assert client.delete(f"/api/tasks/{t}/comments/{garden['comment']}", headers=HOST).status_code == 200
    assert "Soak them first" in all_task_text(garden["wiki"]), "carol's comment removed by dave"
    sign_in(client, "carol")
    entry, = moved_out(client, "garden/seeds")
    assert [c["text"] for c in entry["tasks"][0]["comments"]] == ["Soak them first"]


def test_in_the_main_space_too(client, wiki):
    """bob made ops and a task in it; dave, an editor who owns nothing in
    the main space, makes a space with everyone in it, moves bob's task
    there and deletes it for good: the main space keeps it, and bob
    restores it."""
    t = client.post("/api/tasks", json={"title": "Rotate the keys", "list": "ops"}, headers=HOST).get_json()["id"]
    login(client, "dave")
    assert client.delete(f"/api/tasks/{t}", headers=HOST).status_code == 403
    make_space(client, "shed", "everyone")
    client.post("/tasks/new-list", data={"name": "box", "for": "group:shed"}, headers=HOST)
    moved = put_yes(client, t, {"list": "shed/box"})
    assert moved.status_code == 200, moved.get_data(as_text=True)[:300]
    assert client.delete(f"/api/tasks/{t}", headers=HOST).status_code == 204
    assert "Rotate the keys" in all_task_text(wiki), "bob's task is deleted for good by dave"
    login(client, "bob")
    entry, = moved_out(client, "ops")
    assert entry["line"] == say.moved_to("dave", say.quoted("Rotate the keys"), "shed/box")
    assert restore(client, "ops", entry["id"]).status_code == 201


# ── What rides with a move stays out of the entry ───────────────────────────


def test_one_write_that_moves_and_changes_keeps_the_old_task(client, garden):
    """One PUT moves carol's task to shed and renames, re-notes, retags and
    completes it: garden's entry is the task as garden had it, open."""
    sign_in(client, "dave")
    make_space(client, "shed", "everyone")
    client.post("/tasks/new-list", data={"name": "box", "for": "group:shed"}, headers=HOST)
    fields = {"list": "shed/box", "title": "Sow nothing", "description": "new notes", "tags": ["new"], "completed": True}
    moved = put_yes(client, garden["task"], fields)
    assert moved.status_code == 200, moved.get_data(as_text=True)[:300]
    sign_in(client, "carol")
    entry, = moved_out(client, "garden/seeds")
    was = entry["tasks"][0]
    assert (was["title"], was["description"], was["tags"], was["closed_at"]) == ("Sow the beans", "", [], None), was
    assert "Sow nothing" not in str(entry) and "new notes" not in str(entry)


def test_a_batch_that_moves_and_renames_keeps_the_old_title(client, garden):
    sign_in(client, "dave")
    make_space(client, "shed", "everyone")
    client.post("/tasks/new-list", data={"name": "box", "for": "group:shed"}, headers=HOST)
    entry = {"id": garden["task"], "list": "shed/box", "title": "Sow nothing", "tags": ["new"]}
    resp = client.post("/api/tasks/batch-update", json={"tasks": [entry]}, headers=HOST)
    assert resp.status_code == 409, resp.get_data(as_text=True)
    resp = client.post("/api/tasks/batch-update", json={"tasks": [{**entry, "confirm": resp.get_json()["confirm"]}]}, headers=HOST)
    assert resp.status_code == 200, resp.get_data(as_text=True)
    sign_in(client, "carol")
    kept, = moved_out(client, "garden/seeds")
    assert kept["tasks"][0]["title"] == "Sow the beans" and kept["tasks"][0]["tags"] == []


def test_a_list_deleted_into_another_space_with_close_keeps_its_open_tasks(client, garden):
    """carol deletes garden/seeds into a list of shed, closing its open
    tasks as won't do in the same write: garden keeps the list as one
    entry, its task open as it was."""
    sign_in(client, "dave")
    make_space(client, "shed", "everyone")
    client.post("/tasks/new-list", data={"name": "box", "for": "group:shed"}, headers=HOST)
    sign_in(client, "carol")
    resp = form_yes(client, "/tasks/delete-list", {"list": "garden/seeds", "to": "shed/box", "close": "1"})
    assert resp.status_code == 302 and "shed" in resp.headers["Location"], resp.headers.get("Location")
    entry, = moved_out(client, "garden/seeds")
    assert entry["kind"] == "list" and entry["line"] == say.moved_to("carol", say.the_list("seeds"), "shed/box")
    assert entry["tasks"][0]["closed_at"] is None and not entry["tasks"][0]["wont_do"]
    back = restore(client, "garden/seeds", entry["id"])
    assert back.status_code == 201 and back.get_json()["tasks"][0]["title"] == "Sow the beans"
    assert client.get("/api/tasks", query_string={"list": "garden/seeds"}, headers=HOST).status_code == 200


# ── Who reads where it went ─────────────────────────────────────────────────


def test_where_it_went_is_named_only_to_who_sees_that_space(client, garden):
    """carol moves her task to a space of hers alone: dave, in garden and
    not in it, reads that it moved out of this space, and no word of it."""
    sign_in(client, "carol")
    make_space(client, "attic", "carol:owns")
    client.post("/tasks/new-list", data={"name": "trunk", "for": "group:attic"}, headers=HOST)
    assert put_yes(client, garden["task"], {"list": "attic/trunk"}).status_code == 200
    assert moved_out(client, "garden/seeds")[0]["line"] == say.moved_to("carol", say.quoted("Sow the beans"), "attic/trunk")
    sign_in(client, "dave")
    entry, = moved_out(client, "garden/seeds")
    assert entry["line"] == say.moved_out_of("carol", say.quoted("Sow the beans")) and "to" not in entry
    assert "attic" not in str(entry) and "trunk" not in str(entry)
    page = client.get("/tasks", query_string={"list": "garden/seeds"}, headers=HOST).get_data(as_text=True)
    assert 'data-moved-out="garden/seeds"' in page and "attic" not in page


def test_an_assistant_lists_and_restores_it(client, garden):
    sign_in(client, "dave")
    make_space(client, "shed", "everyone")
    client.post("/tasks/new-list", data={"name": "box", "for": "group:shed"}, headers=HOST)
    assert put_yes(client, garden["task"], {"list": "shed/box"}).status_code == 200
    from tests.test_list_owners import SPACE_USERS

    def tool(name, **args):
        resp = client.post("/mcp", headers={**HOST, "Authorization": f"Bearer {SPACE_USERS['carol'][1]}"}, json={
            "jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": name, "arguments": args}})
        return "".join(c["text"] for c in resp.get_json()["result"]["content"])

    listed = tool("search_tasks", list="garden/seeds", status="moved_out")
    entry = re.search(r"id ([0-9a-f-]{36})", listed)
    assert say.moved_to("dave", say.quoted("Sow the beans"), "shed/box") in listed and entry, listed
    done = tool("update_task", id=entry[1], list="garden/seeds", status="restore")
    assert "Restored" in done and "“Sow the beans”" in done, done
    assert "Nothing moved out" in tool("search_tasks", list="garden/seeds", status="moved_out")
    assert html.unescape(done).count("Sow the beans") == 1


# ── Only a restore or Remove takes an entry out ─────────────────────────────


def shed(client):
    sign_in(client, "dave")
    make_space(client, "shed", "everyone")
    client.post("/tasks/new-list", data={"name": "box", "for": "group:shed"}, headers=HOST)


def test_a_task_moved_back_keeps_its_entry_beside_it(client, garden):
    """dave moves carol's task to shed, deletes carol's comment there as
    shed's owner, and moves the task back: garden keeps the comment under
    Moved out, beside the task; only a restore or Remove takes it out."""
    shed(client)
    t = garden["task"]
    assert put_yes(client, t, {"list": "shed/box"}).status_code == 200
    assert client.delete(f"/api/tasks/{t}/comments/{garden['comment']}", headers=HOST).status_code == 200
    assert put_yes(client, t, {"list": "garden/seeds"}).status_code == 200
    sign_in(client, "carol")
    kept = moved_out(client, "garden/seeds")
    assert "Soak them first" in all_task_text(garden["wiki"]), f"carol's comment is gone for good; Moved out: {kept}"


def test_a_task_of_its_id_coming_in_takes_nothing_kept_away(client, garden):
    """dave moves carol's task to shed, deletes it for good there, imports
    a task of his under its id into shed and moves that into garden:
    garden's entry of carol's task stays."""
    shed(client)
    t = garden["task"]
    assert put_yes(client, t, {"list": "shed/box"}).status_code == 200
    assert client.delete(f"/api/tasks/{t}", headers=HOST).status_code == 204
    imp = client.post("/api/tasks/import", json={"file": [{"id": t, "title": "Nothing"}], "list": "shed/box"}, headers=HOST)
    assert imp.status_code == 200 and imp.get_json()["added"] == 1, imp.get_data(as_text=True)
    assert put_yes(client, t, {"list": "garden/seeds"}).status_code == 200
    sign_in(client, "carol")
    kept = moved_out(client, "garden/seeds")
    assert "Sow the beans" in all_task_text(garden["wiki"]), f"carol's task is gone for good; Moved out: {kept}"


def answers(client, ref, entry):
    """What each door of Moved out answers about ref, ref's words taken out."""
    got = client.get("/api/tasks/moved-out", query_string={"list": ref}, headers=HOST)
    r = client.post("/api/tasks/moved-out/restore", json={"list": ref, "id": entry}, headers=HOST)
    m = client.post("/api/tasks/moved-out/remove", json={"list": ref, "id": entry}, headers=HOST)
    page = client.get("/tasks", query_string={"list": ref}, headers=HOST)
    return [(x.status_code, x.get_data(as_text=True).replace(ref, "REF")) for x in (got, r, m, page)]


def test_outsiders_and_visitors_get_what_a_list_there_isnt_gets(client, garden):
    """alice, an admin not in garden, and a visitor signed out get from
    every door of garden's Moved out what a list there isn't gets."""
    shed(client)
    assert put_yes(client, garden["task"], {"list": "shed/box"}).status_code == 200
    sign_in(client, "carol")
    entry, = moved_out(client, "garden/seeds")
    sign_in(client, "alice")  # an admin, not in garden
    hidden, none = answers(client, "garden/seeds", entry["id"]), answers(client, "nosuch/seeds", entry["id"])
    for (h, n) in zip(hidden[:3], none[:3]):
        assert h == n, (h, n)
    assert "Sow the beans" not in str(hidden)
    client.post("/logout", headers=HOST)
    hidden, none = answers(client, "garden/seeds", entry["id"]), answers(client, "nosuch/seeds", entry["id"])
    for (h, n) in zip(hidden[:3], none[:3]):
        assert h == n, (h, n)
    assert "Sow the beans" not in str(hidden)
    assert (pathlib.Path(garden["wiki"]) / layout.moved_out_file(layout.space("garden"))).exists()


def test_an_entry_of_another_space_restores_nothing(client, garden):
    """dave's own move out of shed has an entry in shed; dave, writing in
    garden, sends that entry's id with garden's list: no such entry."""
    shed(client)
    t = client.post("/api/tasks", json={"title": "Dave's own", "list": "shed/box"}, headers=HOST).get_json()["id"]
    assert put_yes(client, t, {"list": "garden/seeds"}).status_code == 200
    entry, = moved_out(client, "shed/box")
    r = client.post("/api/tasks/moved-out/restore", json={"list": "garden/seeds", "id": entry["id"]}, headers=HOST)
    assert r.status_code == 404, r.get_data(as_text=True)


def test_a_batch_whose_target_fails_loses_no_task(client, garden):
    """A batch moving carol's task and one of dave's to shed, where the
    file shed's list is kept in can't be written: both stay in garden, and
    nothing is kept under Moved out."""
    shed(client)
    mine = client.post("/api/tasks", json={"title": "Dave's own", "list": "garden/seeds"}, headers=HOST).get_json()["id"]
    box = pathlib.Path(garden["wiki"]) / layout.list_dir(layout.space("shed"), "box")
    box.parent.mkdir(parents=True, exist_ok=True)
    box.write_text("in the way")
    entries = [{"id": garden["task"], "list": "shed/box"}, {"id": mine, "list": "shed/box"}]
    resp = client.post("/api/tasks/batch-update", json={"tasks": entries}, headers=HOST)
    while resp.status_code == 409 and "confirm" in resp.get_json():  # each task asked in turn
        asked = resp.get_json()
        entries = [{**e, "confirm": asked["confirm"]} if e["id"] == asked["id"] else e for e in entries]
        resp = client.post("/api/tasks/batch-update", json={"tasks": entries}, headers=HOST)
    assert resp.status_code >= 400, resp.get_data(as_text=True)
    text = all_task_text(garden["wiki"])
    assert "Sow the beans" in text and "Dave's own" in text
    sign_in(client, "carol")
    assert moved_out(client, "garden/seeds") == []


def test_who_reads_the_space_sees_its_entries_and_neither_restores_nor_removes_them(client, garden, monkeypatch):
    """fern reads garden alone: she sees its Moved out, through the web and
    the tools, and her restore and her Remove are refused at each door;
    the entry stays."""
    from tests import settings
    from tests.test_list_owners import SPACE_USERS
    users = {**SPACE_USERS, "fern": ("fern-pw", "fern-token")}
    monkeypatch.setattr(settings, "USERS", users)
    shed(client)
    assert put_yes(client, garden["task"], {"list": "shed/box"}).status_code == 200
    write_space(garden["wiki"], "garden", "members = bob:owns, @crew:owns, carol:writes, dave:writes, fern:reads\n")
    client.post("/logout", headers=HOST)
    assert client.post("/login", data={"username": "fern", "password": "fern-pw"}, headers=HOST).status_code == 302
    entry, = moved_out(client, "garden/seeds")
    assert entry["line"] == say.moved_to("dave", say.quoted("Sow the beans"), "shed/box")
    assert restore(client, "garden/seeds", entry["id"]).status_code == 403
    assert client.post("/api/tasks/moved-out/remove", json={"list": "garden/seeds", "id": entry["id"]}, headers=HOST).status_code == 403

    def tool(name, **args):
        resp = client.post("/mcp", headers={**HOST, "Authorization": "Bearer fern-token"}, json={
            "jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": name, "arguments": args}})
        return resp.get_json()["result"]

    listed = "".join(c["text"] for c in tool("search_tasks", list="garden/seeds", status="moved_out")["content"])
    assert entry["id"] in listed and "Sow the beans" in listed, listed
    done = tool("update_task", id=entry["id"], list="garden/seeds", status="restore")
    assert done.get("isError") and "Restored" not in done["content"][0]["text"], done
    assert [e["id"] for e in moved_out(client, "garden/seeds")] == [entry["id"]]
