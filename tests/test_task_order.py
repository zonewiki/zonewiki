"""The manual order, changed by moves (docs/spec/tasks.md, The manual order):
POST /api/tasks/reorder with `moves` places each moved task between the
tasks that are before and after it, in the order the server has, and writes
no other task. Each space has its own order, of its tasks alone; My tasks'
is the user's own, and is changed by moves as well."""

import json
import re
import subprocess

import pytest

from tests import layout
from tests import settings
from tests.conftest import HOST, batch_yes, create_task, form_yes, own_tasks_file, put_yes


def _tasks(client):
    return {t["title"]: t for t in client.get("/api/tasks", headers=HOST).get_json()}


def _ranked(client):
    ranked = [t for t in client.get("/api/tasks", headers=HOST).get_json() if t["sort_order"] is not None]
    return [t["title"] for t in sorted(ranked, key=lambda t: t["sort_order"])]


def _setup(client, *titles):
    """Tasks in this manual order (each made at the bottom)."""
    for title in titles:
        assert create_task(client, title=title, position="bottom").status_code == 201
    return {title: t["id"] for title, t in _tasks(client).items()}


def _move(client, moves, **more):
    return client.post("/api/tasks/reorder", json={"moves": moves, **more}, headers=HOST)


def _unplace(wiki_dir, *ids):
    """The tasks ids without a place, as in a file edited by hand."""
    path = own_tasks_file(wiki_dir)
    tasks = json.loads(path.read_text())
    for t in tasks:
        if t["id"] in ids:
            t["sort_order"] = None
    path.write_text(json.dumps(tasks, indent=1) + "\n")


def test_a_move_places_a_task_between_two_and_writes_no_other(client, wiki_dir):
    ids = _setup(client, "A", "B", "C", "D")
    before = {t: v["sort_order"] for t, v in _tasks(client).items()}
    assert _move(client, [{"id": ids["D"], "after": ids["A"], "before": ids["B"]}]).status_code == 204
    assert _ranked(client) == ["A", "D", "B", "C"]
    after = {t: v["sort_order"] for t, v in _tasks(client).items()}
    assert {t for t in after if after[t] != before[t]} == {"D"}
    # First, last, and into an order from outside it.
    assert _move(client, [{"id": ids["C"], "after": None, "before": ids["A"]}]).status_code == 204
    assert _ranked(client) == ["C", "A", "D", "B"]
    assert _move(client, [{"id": ids["C"], "after": ids["B"], "before": None}]).status_code == 204
    assert _ranked(client) == ["A", "D", "B", "C"]
    # A new task is on top, as it is made.
    create_task(client, title="New")
    assert _ranked(client) == ["New", "A", "D", "B", "C"]
    new = _tasks(client)["New"]["id"]
    assert _move(client, [{"id": new, "after": ids["D"], "before": ids["B"]}]).status_code == 204
    assert _ranked(client) == ["A", "D", "New", "B", "C"]
    # Several at once, each after the one before it.
    assert _move(client, [{"id": ids["B"], "after": None, "before": ids["A"]},
                          {"id": ids["C"], "after": ids["B"], "before": ids["A"]}]).status_code == 204
    assert _ranked(client) == ["B", "C", "A", "D", "New"]
    # Tasks with no place (a file edited by hand) are shown on top, newest
    # first; a move places them there first, so it lands where it was shown.
    _unplace(wiki_dir, *ids.values(), new)
    assert _ranked(client) == []
    assert _move(client, [{"id": ids["A"], "after": None, "before": new}]).status_code == 204
    assert _ranked(client) == ["A", "New", "D", "C", "B"]


def test_a_stale_list_does_not_put_its_old_order_back(client, wiki_dir):
    """Two people rank one list. The second one's browser still has the old
    order: its move names the neighbours it saw, and what the first one did
    stays."""
    ids = _setup(client, "A", "B", "C", "D")
    # The first moves D to the top.
    assert _move(client, [{"id": ids["D"], "after": None, "before": ids["A"]}]).status_code == 204
    # The second, who still sees A B C D, puts C between A and B.
    assert _move(client, [{"id": ids["C"], "after": ids["A"], "before": ids["B"]}]).status_code == 204
    assert _ranked(client) == ["D", "A", "C", "B"]
    # Neighbours that are the other way round by now leave "after" to say where.
    assert _move(client, [{"id": ids["D"], "after": ids["B"], "before": ids["A"]}]).status_code == 204
    assert _ranked(client)[-1] == "D"
    # A neighbour with no place (a file edited by hand) is placed where it
    # is shown, on top, first; one that is no task counts as not named.
    _unplace(wiki_dir, ids["A"])
    assert _move(client, [{"id": ids["B"], "after": ids["A"], "before": ids["C"]}]).status_code == 204
    assert _ranked(client) == ["A", "B", "C", "D"]
    assert _move(client, [{"id": ids["D"], "after": "no-such-task", "before": ids["B"]}]).status_code == 204
    assert _ranked(client) == ["D", "A", "B", "C"]
    assert _move(client, [{"id": "no-such-task", "after": ids["B"], "before": ids["C"]}]).status_code == 204
    assert _ranked(client) == ["D", "A", "B", "C"]


def test_many_moves_into_one_place_make_room_there_only(client):
    """The numbers between two tasks run out after some twenty halvings:
    room is made around that place then, and a task far from it keeps its
    number (a team ranking in one spot doesn't write every task)."""
    far = [f"Far{i}" for i in range(12)]
    ids = _setup(client, "A", "B", *far)
    titles = [f"T{i:02d}" for i in range(70)]
    for title in titles:
        create_task(client, title=title)
    by = {t: v["id"] for t, v in _tasks(client).items()}
    kept = {t: v["sort_order"] for t, v in _tasks(client).items() if t in far}
    below = "B"
    for title in titles:                       # each right after A, before the one moved just before
        assert _move(client, [{"id": by[title], "after": ids["A"], "before": by[below]}]).status_code == 204
        below = title
    assert _ranked(client) == ["A"] + titles[::-1] + ["B"] + far
    order = [v["sort_order"] for v in _tasks(client).values()]
    assert len(set(order)) == len(order)
    assert {t: v["sort_order"] for t, v in _tasks(client).items() if t in far[4:]} == {t: kept[t] for t in far[4:]}


def test_what_a_reorder_refuses(client):
    assert client.post("/api/tasks/reorder", json={"moves": "x"}).status_code == 400
    assert client.post("/api/tasks/reorder", json={"moves": ["x"]}).status_code == 400
    assert client.post("/api/tasks/reorder", json={}).status_code == 400


def test_a_new_or_changed_task_takes_a_position(client):
    """position on POST and PUT /api/tasks: the task at the top or the
    bottom of the manual order, or right after or before a task, in the
    write's own commit (the MCP tools' create_task and update_task send it)."""
    ids = _setup(client, "A", "B")
    made = lambda title, position: create_task(client, title=title, position=position)
    assert made("Last", "bottom").status_code == 201
    assert made("First", "top").status_code == 201
    assert made("Middle", {"after": ids["A"]}).get_json()["sort_order"] is not None
    assert _ranked(client) == ["First", "A", "Middle", "B", "Last"]
    last = _tasks(client)["Last"]["id"]
    resp = client.put(f"/api/tasks/{last}", json={"title": "Now second", "position": {"before": ids["A"]}})
    assert resp.status_code == 200 and resp.get_json()["title"] == "Now second"
    assert _ranked(client) == ["First", "Now second", "A", "Middle", "B"]


def test_what_a_position_refuses(client):
    """Refused with nothing written: what isn't a position, a task to put it
    by that is closed or not there (in the same words: it may be another
    user's), and a task closed by the write."""
    ids = _setup(client, "A", "B")
    create_task(client, title="Loose")
    done = create_task(client, title="Done").get_json()["id"]
    assert client.put(f"/api/tasks/{done}", json={"completed": True}).status_code == 200
    before = {t: v["sort_order"] for t, v in _tasks(client).items()}
    for position in ("middle", 3, {"after": ids["A"], "before": ids["B"]}, {"next": ids["A"]}, {"after": ""}):
        resp = create_task(client, title="New", position=position)
        assert resp.status_code == 400 and "position must be" in resp.get_json()["error"], position
    gone = create_task(client, title="New", position={"after": done}).get_json()["error"]
    assert gone == create_task(client, title="New", position={"after": "no-such-task"}).get_json()["error"]
    assert "closed or not there" in gone
    resp = client.put(f"/api/tasks/{ids['A']}", json={"completed": True, "position": "top"})
    assert resp.status_code == 400 and "Only an open task" in resp.get_json()["error"]
    assert {t: v["sort_order"] for t, v in _tasks(client).items()} == before


# ── My tasks' own order ──────────────────────────────────────────────────────

def _mine(client):
    """My tasks' order as the view shows it, by title."""
    got = client.get("/api/tasks?with=order", headers=HOST).get_json()
    title = {t["id"]: t["title"] for t in got["tasks"]}
    return [title[i] for i in got["order"]]


def test_my_tasks_order_is_changed_by_moves_and_writes_no_task(client):
    ids = _setup(client, "One", "Two", "Three")
    places = {t: v["sort_order"] for t, v in _tasks(client).items()}
    assert _mine(client) == ["One", "Two", "Three"]          # the lists' order, until something is ranked there
    assert _move(client, [{"id": ids["Three"], "after": None, "before": ids["One"]}], mine=True).status_code == 204
    assert _mine(client) == ["Three", "One", "Two"]
    assert {t: v["sort_order"] for t, v in _tasks(client).items()} == places
    # A second device still shows One, Two, Three, and puts Two first there:
    # Three stays where the first device put it (a whole order sent from
    # here would have put it back last).
    assert _move(client, [{"id": ids["Two"], "after": None, "before": ids["One"]}], mine=True).status_code == 204
    assert _mine(client) == ["Three", "Two", "One"]
    # After a task, and a task that is no task.
    assert _move(client, [{"id": ids["Three"], "after": ids["One"], "before": None}], mine=True).status_code == 204
    assert _mine(client) == ["Two", "One", "Three"]
    assert _move(client, [{"id": "no-such-task", "after": ids["One"], "before": None}], mine=True).status_code == 204
    assert _mine(client) == ["Two", "One", "Three"]
    # No list's order moved with it.
    assert _ranked(client) == ["One", "Two", "Three"]


def test_a_task_new_to_my_tasks_is_on_top_until_it_is_placed(client):
    ids = _setup(client, "One", "Two")
    assert _move(client, [{"id": ids["Two"], "after": None, "before": ids["One"]}], mine=True).status_code == 204
    older = create_task(client, title="Older", position="bottom").get_json()["id"]
    create_task(client, title="Newer", position="bottom")
    assert _mine(client) == ["Newer", "Older", "Two", "One"]      # newest first, whatever their place in their list
    # A move places them where they are shown, then itself: between the two.
    assert _move(client, [{"id": ids["One"], "after": _tasks(client)["Newer"]["id"], "before": older}], mine=True).status_code == 204
    assert _mine(client) == ["Newer", "One", "Older", "Two"]
    # A closed task is in no order.
    assert client.put(f"/api/tasks/{older}", json={"completed": True}, headers=HOST).status_code == 200
    assert _mine(client) == ["Newer", "One", "Two"]


# ── Each space's own order ───────────────────────────────────────────────────

USERS = {name: (f"{name}-pw", f"{name}-token") for name in ("alice", "bob")}


def _sign_in(client, name):
    client.post("/logout", headers=HOST)
    assert client.post("/login", data={"username": name, "password": USERS[name][0]}, headers=HOST).status_code == 302
    return client


def _git(wiki, *args, space=layout.MAIN):
    return subprocess.run(["git", *args], cwd=wiki / space, capture_output=True, text=True, check=True, env=settings.GIT_ENV).stdout


@pytest.fixture()
def team(client, git_wiki_dir, monkeypatch):
    """alice and bob, the shared list team in the main space, and the
    spaces dev (titled Zebra) and ops (titled Apes) that are alice's alone,
    with their lists code and runs. The spaces' files are there when the
    server starts again with the users."""
    monkeypatch.setattr(settings, "USERS", dict(USERS))
    (git_wiki_dir / ".zone/spaces").mkdir(parents=True, exist_ok=True)
    (git_wiki_dir / layout.member_list("dev")).write_text("title = Zebra\nmembers = alice:owns\n")
    (git_wiki_dir / layout.member_list("ops")).write_text("title = Apes\nmembers = alice:owns\n")
    _sign_in(client, "alice")
    for name, place in (("team", ""), ("code", "group:dev"), ("runs", "group:ops")):
        resp = client.post("/tasks/new-list", data={"name": name, "for": place}, headers=HOST)
        assert resp.status_code == 302 and "newlist" not in resp.headers["Location"]
    return git_wiki_dir


def _new(client, title, **fields):
    resp = client.post("/api/tasks", json={"title": title, **fields}, headers=HOST)
    assert resp.status_code == 201, resp.get_json()
    return resp.get_json()


def _space(t):
    """A task's space as its JSON says it: its space's folder (main, ~/alice/home, dev)."""
    return t.get("space") or ""


def _ranked_in(client, space):
    """The manual order of one space's tasks, by title."""
    ranked = [t for t in client.get("/api/tasks", headers=HOST).get_json() if t["sort_order"] is not None and _space(t) == space]
    return [t["title"] for t in sorted(ranked, key=lambda t: t["sort_order"])]


def _files(wiki, folder):
    """Every file under folder, by its path, with what it holds."""
    return {str(p.relative_to(wiki)): p.read_bytes() for p in sorted((wiki / folder).rglob("*"))
            if p.is_file() and ".git" not in p.relative_to(wiki / folder).parts}


def _others_files(wiki):
    """The files of the spaces bob isn't in: alice's own, dev and ops."""
    return {**_files(wiki, layout.own("alice")), **_files(wiki, layout.space("dev")), **_files(wiki, layout.space("ops"))}


def test_a_new_task_is_on_top_of_its_own_spaces_order(client, team):
    """bob doesn't see alice's private task nor her space dev. His new task
    goes on top of the main space's order and one he puts last at its
    bottom, whatever her spaces hold: each space has its own order."""
    _new(client, "Alice's own")                                         # in her Inbox
    _new(client, "Alice's code", list="dev/code")
    _sign_in(client, "bob")
    assert "Alice's own" not in _tasks(client)
    first = _new(client, "Bob's first", list="team")
    _new(client, "Bob's last", list="team", position="bottom")
    _sign_in(client, "alice")
    assert _ranked_in(client, "main") == ["Bob's first", "Bob's last"]
    assert _ranked_in(client, "~/alice/home") == ["Alice's own"] and _ranked_in(client, "dev") == ["Alice's code"]
    # Dragged to the top of what he sees, a task is on top of its space.
    _sign_in(client, "bob")
    last = _tasks(client)["Bob's last"]
    assert _move(client, [{"id": last["id"], "after": None, "before": first["id"]}]).status_code == 204
    _sign_in(client, "alice")
    assert _ranked_in(client, "main") == ["Bob's last", "Bob's first"]
    assert _ranked_in(client, "~/alice/home") == ["Alice's own"] and _ranked_in(client, "dev") == ["Alice's code"]
    # A position by a task of another space is refused, with nothing written.
    before = {t: v["sort_order"] for t, v in _tasks(client).items()}
    resp = create_task(client, title="Elsewhere", list="dev/code", position={"after": first["id"]})
    assert resp.status_code == 400 and "another space" in resp.get_json()["error"]
    code = _tasks(client)["Alice's code"]["id"]
    assert client.put(f"/api/tasks/{code}", json={"position": {"before": last["id"]}}, headers=HOST).status_code == 400
    assert {t: v["sort_order"] for t, v in _tasks(client).items()} == before


def test_a_new_tasks_number_tells_nothing_of_a_space_its_maker_isnt_in(client, team):
    """The number a new task gets in bob's space is the same whether or not
    alice's spaces, which he isn't in, have tasks, and wherever they stand:
    no answer of his tells him that they are there."""
    _new(client, "Team task", list="team")
    hidden = [_new(client, "Alice's own")["id"], _new(client, "Alice's code", list="dev/code")["id"]]
    for path, number in ((team / layout.tasks_file(layout.own("alice")), -1000.0), (team / layout.tasks_file(layout.space("dev"), "code"), 1000.0)):
        tasks = json.loads(path.read_text())
        for t in tasks:
            t["sort_order"] = number                                    # far above and below every task of his
        path.write_text(json.dumps(tasks, indent=1) + "\n")

    def answers():
        _sign_in(client, "bob")
        out = []
        for position in ("top", "bottom"):
            made = client.post("/api/tasks", json={"title": "Bob's", "list": "team", "position": position}, headers=HOST)
            out.append((made.status_code, made.get_json()["sort_order"]))
            assert client.delete(f"/api/tasks/{made.get_json()['id']}", headers=HOST).status_code in (200, 204)
        return out

    with_hidden = answers()
    _sign_in(client, "alice")
    for id in hidden:
        assert client.delete(f"/api/tasks/{id}", headers=HOST).status_code in (200, 204)
    assert answers() == with_hidden


def test_room_is_made_in_the_space_alone_and_no_other_spaces_file_is_written(client, team):
    """bob ranks in one spot until the numbers there are used up. Room is
    made among the main space's tasks there; alice's own space and dev,
    which he isn't in, are left byte for byte, and every commit is his."""
    made = {t: _new(client, t, list="team", position="bottom")["id"] for t in ("Z", "A", "S", "B")}
    _new(client, "Alice's own")
    _new(client, "Alice's code", list="dev/code")
    theirs = _others_files(team)
    _sign_in(client, "bob")
    log = _git(team, "log", "--format=%H")
    x, y = _new(client, "X", list="team")["id"], _new(client, "Y", list="team")["id"]
    assert _move(client, [{"id": x, "after": made["A"], "before": made["S"]}]).status_code == 204
    moved, below = y, x
    for _ in range(40):                                                # each right after A, before the other
        assert _move(client, [{"id": moved, "after": made["A"], "before": below}]).status_code == 204
        moved, below = below, moved
    assert _ranked_in(client, "main") == ["Z", "A", "X", "Y", "S", "B"]
    numbers = [t["sort_order"] for t in _tasks(client).values()]
    assert len(set(numbers)) == len(numbers)
    assert _others_files(team) == theirs
    authors = _git(team, "log", "--format=%an|%s", f"{log.split()[0]}..HEAD").splitlines()
    assert authors and all(a.startswith("bob|") for a in authors), authors


def test_a_task_moved_to_another_space_is_on_top_there(client, team):
    """A task that changes its space goes on top of the new space's order,
    as a new task there does: moved alone, several in one write (in the
    order they had), and with its list."""
    for t in ("M1", "M2", "M3"):
        _new(client, t, list="team", position="bottom")
    code = {t: _new(client, t, list="dev/code", position="bottom")["id"] for t in ("C1", "C2", "C3", "C4", "C5")}
    assert put_yes(client, code['C5'], {"list": "team"}).status_code == 200
    assert _ranked_in(client, "main") == ["C5", "M1", "M2", "M3"]
    resp = batch_yes(client, [{"id": code["C4"], "list": "team"}, {"id": code["C3"], "list": "team"}])
    assert resp.status_code == 200
    assert _ranked_in(client, "main") == ["C3", "C4", "C5", "M1", "M2", "M3"]
    # A list that goes to another space takes its tasks on top there, in their order.
    assert form_yes(client, "/tasks/list-for", {"list": "team", "for": "group:dev"}).status_code == 302
    assert _ranked_in(client, "dev") == ["C3", "C4", "C5", "M1", "M2", "M3", "C1", "C2"]


def _search_tasks(client, user, **args):
    resp = client.post("/mcp", headers={**HOST, "Authorization": f"Bearer {USERS[user][1]}"}, json={
        "jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": "search_tasks", "arguments": args}})
    return "".join(c.get("text", "") for c in resp.get_json()["result"]["content"])


def test_a_member_of_several_spaces_sees_them_space_by_space(client, team):
    """alice is in the main space, her own, dev (titled Zebra) and ops
    (titled Apes). A view over them shows them space by space, each in its
    own order: the main space, her own, then the made spaces by title. The
    page names them in that order for the browser's views; My tasks, until
    she ranks something there, and search_tasks' manual order list them so."""
    for title, fields in (("M", {"list": "team", "assignee": "alice"}), ("P", {}), ("O", {"list": "ops/runs", "assignee": "alice"}),
                          ("D", {"list": "dev/code", "assignee": "alice"}), ("M0", {"list": "team", "assignee": "alice"})):
        _new(client, title, **fields)                                   # each on top of its space
    page = client.get("/tasks", headers=HOST).get_data(as_text=True)
    assert 'data-space-order="ops dev"' in page
    assert _mine(client) == ["M0", "M", "P", "O", "D"]
    text = _search_tasks(client, "alice", order="manual")
    assert re.findall(r"^Task: (.*)$", text, re.M) == ["M0", "M", "P", "O", "D"], text


def test_a_drag_in_one_space_writes_no_other_spaces_file(client, team):
    """alice has a task without a place in dev (a file edited by hand). A
    drag in the main space and a task made there leave dev's files as they
    are: the unplaced are placed in the space of the tasks moved alone."""
    a = _new(client, "A", list="team", position="bottom")["id"]
    b = _new(client, "B", list="team", position="bottom")["id"]
    _new(client, "Code", list="dev/code")
    path = team / layout.tasks_file(layout.space("dev"), "code")
    path.write_text(re.sub(r'"sort_order": [-0-9.e]+', '"sort_order": null', path.read_text()))
    _git(team, "add", "-A", space=layout.space("dev"))
    _git(team, "commit", "-qm", "Edit by hand", space=layout.space("dev"))
    theirs = _files(team, layout.space("dev"))
    assert _move(client, [{"id": b, "after": None, "before": a}]).status_code == 204
    assert _ranked_in(client, "main") == ["B", "A"]
    assert _files(team, layout.space("dev")) == theirs
    _new(client, "New in main", list="team")
    assert _files(team, layout.space("dev")) == theirs


def test_a_closed_task_that_changes_its_space_goes_on_top_when_reopened(client, team):
    """A task closed in dev, alice's alone, is moved into the main space and
    reopened there by bob, who isn't in dev: it is on top of the main
    space's order, as a task that changes its space goes, and the number it
    has is none of dev's. So is one closed in a list that goes to another
    space, reopened with the others."""
    for t in ("M1", "M2"):
        _new(client, t, list="team", position="bottom")
    for t in ("C1", "C2", "C3", "C4", "C5", "C6"):
        _new(client, t, list="dev/code", position="bottom")
    c5, c6 = _tasks(client)["C5"], _tasks(client)["C6"]
    for t in (c5, c6):
        assert client.put(f"/api/tasks/{t['id']}", json={"completed": True}, headers=HOST).status_code == 200
    assert put_yes(client, c6['id'], {"list": "team"}).status_code == 200
    _sign_in(client, "bob")
    reopened = client.put(f"/api/tasks/{c6['id']}", json={"completed": False}, headers=HOST).get_json()
    assert reopened["sort_order"] != c6["sort_order"]
    assert _ranked_in(client, "main") == ["C6", "M1", "M2"]
    # A list moved to another space takes its closed tasks along, out of its old order.
    _sign_in(client, "alice")
    assert form_yes(client, "/tasks/list-for", {"list": "dev/code", "for": ""}).status_code == 302
    resp = client.post("/api/tasks/batch-complete", json={"ids": [c5["id"]], "completed": False}, headers=HOST)
    assert resp.status_code == 200, resp.get_json()
    assert _ranked_in(client, "main")[0] == "C5"


def test_a_hidden_neighbour_answers_as_no_task(client, team):
    """A task bob doesn't see, named as a neighbour or a position, answers
    as an id no task has, by every door that places a task."""
    hidden = _new(client, "Alice's code", list="dev/code")["id"]
    _sign_in(client, "bob")
    mine = _new(client, "Bob's", list="team")["id"]
    answers = []
    for by in (hidden, "00000000-0000-4000-8000-000000000000"):
        made = client.post("/api/tasks", json={"title": "X", "list": "team", "position": {"after": by}}, headers=HOST)
        put = client.put(f"/api/tasks/{mine}", json={"position": {"before": by}}, headers=HOST)
        moved = _move(client, [{"id": mine, "after": by, "before": None}])
        answers.append((made.status_code, made.get_json(), put.status_code, put.get_json(), moved.status_code,
                        _tasks(client)["Bob's"]["sort_order"]))
    assert answers[0] == answers[1], answers


@pytest.mark.parametrize("close", [{"completed": True}, {"skip": True}], ids=["completed", "skipped"])
def test_the_next_copy_of_a_task_moved_and_closed_is_on_top_of_its_new_space(client, team, close):
    """A repeating task moved into another space and closed in one write
    makes its next copy there: open in the new space, on top of its order,
    with no number of the old space's."""
    for t in ("M1", "M2"):
        _new(client, t, list="team", position="bottom")
    for i in range(8):
        _new(client, f"C{i}", list="dev/code", position="bottom")
    weekly = _new(client, "Weekly", list="dev/code", position="bottom", due_date="2099-01-05", rec_type="weekly", rec_interval=1)
    resp = put_yes(client, weekly['id'], {"list": "team", **close})
    assert resp.status_code == 200, resp.get_json()
    copies = [t for t in client.get("/api/tasks", headers=HOST).get_json() if t.get("spawned_from") == weekly["id"]]
    assert len(copies) == 1 and _space(copies[0]) == "main"
    assert copies[0]["sort_order"] != weekly["sort_order"]
    assert _ranked_in(client, "main") == ["Weekly", "M1", "M2"]


def _kept(wiki, id):
    """The task id as its files keep it, closed or open."""
    for path in wiki.rglob("*.json"):
        try:
            tasks = json.loads(path.read_text())
        except ValueError:
            continue
        for t in tasks if isinstance(tasks, list) else []:
            if isinstance(t, dict) and t.get("id") == id:
                return t
    raise AssertionError(id)


def test_a_closed_task_keeps_its_number_in_its_space_and_loses_it_leaving(client, team):
    """A closed task that changes its list inside its space keeps its
    number, by a single and a batch update; one that leaves the space loses
    it, and reopened (won't do taken back) goes on top of the new space."""
    assert client.post("/tasks/new-list", data={"name": "code2", "for": "group:dev"}, headers=HOST).status_code == 302
    for t in ("M1", "M2"):
        _new(client, t, list="team", position="bottom")
    ids = {t: _new(client, t, list="dev/code", position="bottom")["id"] for t in ("C1", "C2", "C3", "C4")}
    for t in ("C3", "C4"):
        assert client.put(f"/api/tasks/{ids[t]}", json={"wont_do": True}, headers=HOST).status_code == 200
    kept = _kept(team, ids["C3"])["sort_order"]
    assert kept is not None
    assert client.put(f"/api/tasks/{ids['C3']}", json={"list": "dev/code2"}, headers=HOST).status_code == 200
    assert _kept(team, ids["C3"])["sort_order"] == kept
    resp = batch_yes(client, [{"id": ids["C3"], "list": "dev/code"}, {"id": ids["C4"], "list": "team"}])
    assert resp.status_code == 200, resp.get_json()
    assert _kept(team, ids["C3"])["sort_order"] == kept and _kept(team, ids["C4"])["sort_order"] is None
    _sign_in(client, "bob")
    assert client.put(f"/api/tasks/{ids['C4']}", json={"wont_do": False}, headers=HOST).status_code == 200
    assert _ranked_in(client, "main") == ["C4", "M1", "M2"]
