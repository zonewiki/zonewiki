"""What the space a task left keeps of it (Moved out in docs/spec/tasks.md):
a task moved to a list of another space stays with the list it left, as
it was stored before the write that moved it, comments included, in the
space's Moved out file. So a writer who moves another's task into a space
he owns, and deletes it or its comments there, leaves the space it came
from with the task as it was."""

import json
import pathlib

from tests import layout
from tests.conftest import HOST, form_yes, put_yes
from tests.test_list_owners import garden, login, sign_in, wiki  # noqa: F401 (fixtures)


def all_task_text(root):
    """Every task file's text, and what Moved out keeps, of every space."""
    return "".join(p.read_text() for p in pathlib.Path(root).rglob("_tasks/**/*.json") if p.name != "lists.json")


def make_space(client, name, members):
    resp = client.post("/spaces", data={"name": name, "title": "", "members": members}, headers=HOST)
    assert resp.status_code == 303, resp.get_data(as_text=True)[:500]


def kept(root, folder, name):
    """The entries the Moved out of the space at folder keeps under the list
    name, as its file has them, the latest first."""
    path = pathlib.Path(root) / layout.moved_out_file(folder)
    if not path.exists():
        return []
    return [e for e in reversed(json.loads(path.read_text())["entries"]) if e["list"] == name]


GARDEN = layout.space("garden")


# ── A writer's move into a space of his own ─────────────────────────────────
#
# garden (test_list_owners): bob and erin own it, carol and dave write;
# carol made garden/seeds, "Sow the beans" in it and "Soak them first" on
# it. dave makes a space shed where everyone writes (no one in garden loses
# the task by the move) and owns it.


def test_a_writer_deletes_others_task_for_good_by_moving_it_to_a_space_he_makes(client, garden):
    """dave moves carol's task to shed, says yes, and deletes it for good
    there, as shed's owner: garden keeps it."""
    sign_in(client, "dave")
    make_space(client, "shed", "everyone")
    client.post("/tasks/new-list", data={"name": "box", "for": "group:shed"}, headers=HOST)
    t = garden["task"]
    moved = put_yes(client, t, {"list": "shed/box"})
    assert moved.status_code == 200, moved.get_data(as_text=True)[:300]
    assert client.delete(f"/api/tasks/{t}", headers=HOST).status_code == 204
    assert "Sow the beans" in all_task_text(garden["wiki"]), "carol's task is deleted for good by dave"
    entry, = kept(garden["wiki"], GARDEN, "seeds")
    task, = entry["tasks"]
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
    entry, = kept(garden["wiki"], GARDEN, "seeds")
    assert [c["text"] for c in entry["tasks"][0]["comments"]] == ["Soak them first"]


def test_in_the_main_space_too(client, wiki):
    """bob made ops and a task in it; dave, an editor who owns nothing in
    the main space, makes a space with everyone in it, moves bob's task
    there and deletes it for good: the main space keeps it."""
    t = client.post("/api/tasks", json={"title": "Rotate the keys", "list": "ops"}, headers=HOST).get_json()["id"]
    login(client, "dave")
    assert client.delete(f"/api/tasks/{t}", headers=HOST).status_code == 403
    make_space(client, "shed", "everyone")
    client.post("/tasks/new-list", data={"name": "box", "for": "group:shed"}, headers=HOST)
    moved = put_yes(client, t, {"list": "shed/box"})
    assert moved.status_code == 200, moved.get_data(as_text=True)[:300]
    assert client.delete(f"/api/tasks/{t}", headers=HOST).status_code == 204
    assert "Rotate the keys" in all_task_text(wiki), "bob's task is deleted for good by dave"
    entry, = kept(wiki, layout.MAIN, "ops")
    assert entry["by"] == "dave" and entry["tasks"][0]["title"] == "Rotate the keys"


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
    entry, = kept(garden["wiki"], GARDEN, "seeds")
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
    entry, = kept(garden["wiki"], GARDEN, "seeds")
    assert entry["tasks"][0]["title"] == "Sow the beans" and entry["tasks"][0]["tags"] == []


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
    entry, = kept(garden["wiki"], GARDEN, "seeds")
    assert entry["kind"] == "list" and entry["by"] == "carol"
    assert entry["tasks"][0]["closed_at"] is None and not entry["tasks"][0]["wont_do"]


# ── Nothing that comes in takes an entry out ────────────────────────────────


def shed(client):
    sign_in(client, "dave")
    make_space(client, "shed", "everyone")
    client.post("/tasks/new-list", data={"name": "box", "for": "group:shed"}, headers=HOST)


def test_a_task_moved_back_keeps_its_entry_beside_it(client, garden):
    """dave moves carol's task to shed, deletes carol's comment there as
    shed's owner, and moves the task back: garden keeps the comment under
    Moved out, beside the task."""
    shed(client)
    t = garden["task"]
    assert put_yes(client, t, {"list": "shed/box"}).status_code == 200
    assert client.delete(f"/api/tasks/{t}/comments/{garden['comment']}", headers=HOST).status_code == 200
    assert put_yes(client, t, {"list": "garden/seeds"}).status_code == 200
    entry, = kept(garden["wiki"], GARDEN, "seeds")
    assert [c["text"] for c in entry["tasks"][0]["comments"]] == ["Soak them first"]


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
    entry, = kept(garden["wiki"], GARDEN, "seeds")
    assert entry["tasks"][0]["title"] == "Sow the beans"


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
    assert kept(garden["wiki"], GARDEN, "seeds") == []
