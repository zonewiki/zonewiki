"""A space archived (docs/spec/users.md, A space archived): Archive under
Manage… keeps a space for reading. Its list takes everyone in to read
alone, so nobody changes anything in it through any door (the doors one
by one: tests/test_places.py's archived place, as its members); its
owners still manage it, and Unarchive gives every role back as it was. It
leaves the Spaces menu for Archived on Spaces; its pages are still read
and searched by its members. To anyone outside it, it is a name no space
has.

The wiki is tests/test_spaces_own.py's: alice, bob and carol are editors,
dana an admin, vera a viewer; alice makes the garden with bob in it and
writes a page there."""

import re

from tests import layout
from tests.conftest import HOST, sign_in, tick_fields
from tests.test_spaces_own import USERS, body, garden, git, page, set_members, space_file, until, wiki  # noqa: F401
from tests.test_spaces_closed import tool

BEDS = layout.space("garden", "beds")


def archived(client, wiki, yes=True):
    """Whoever is signed in archives the garden (unarchives it: yes False)."""
    return client.post("/spaces/garden/archive", data={"archived": "yes" if yes else "no"}, headers=HOST)


def archived_row(text, name="garden"):
    """A space's row under Archived on Spaces, "" where there is none."""
    rows = text.split('<h2 id="archived-spaces">', 1)
    if len(rows) < 2 or f'data-space="{name}"' not in rows[1]:
        return ""
    return rows[1].split(f'data-space="{name}"', 1)[1].split("</li>", 1)[0]


def commits(wiki):
    """Every commit of the main space's repository and the garden's."""
    return [git(wiki, "log", "--format=%H", space=folder) for folder in (layout.MAIN, layout.space("garden"))]


def with_beds(client, wiki):
    """The garden, alice's and bob's, with its page beds."""
    garden(client, wiki)
    resp = client.post(f"/api/save/{BEDS}", data={"done": "1", "content": "# Beds\n\ntomatoes\n"}, headers=HOST)
    assert resp.status_code == 200, body(resp)[:300]


def test_its_owner_archives_it_and_unarchive_gives_the_roles_back(client, wiki):
    """alice archives the garden: it is under Archived with Unarchive, out
    of the Spaces menu; bob, who wrote there, reads its page and finds it
    in search, is told under its title that it is archived, and his save
    is refused saying so. Unarchive gives both their roles back, the list
    as it was all along."""
    with_beds(client, wiki)
    members = re.search(r"members = .*", space_file(wiki, "garden"))[0]
    assert 'href="/groups/garden"' in page(client, "/page/main/index")
    resp = archived(client, wiki)
    assert resp.status_code == 303 and "done=archived" in resp.headers["Location"], body(resp)[:300]
    assert until(lambda: "archived = yes" in space_file(wiki, "garden"))
    assert members in space_file(wiki, "garden")
    row = archived_row(page(client))
    assert 'value="no"' in row and "Unarchive" in row
    sign_in(client, "bob")
    text = page(client)
    assert archived_row(text) and "Unarchive" not in archived_row(text) and text.count('data-space="garden"') == 1
    assert 'href="/groups/garden"' not in page(client, "/page/main/index")     # out of the Spaces menu
    shown = page(client, f"/page/{BEDS}")
    assert "tomatoes" in shown and '<p class="page-reads">The garden is archived' in shown
    assert BEDS in body(client.get("/api/search", query_string={"q": "tomatoes"}, headers=HOST))
    resp = client.post(f"/api/save/{BEDS}", data={"content": "# Bob\n"}, headers=HOST)
    assert resp.status_code == 403 and "The garden is archived" in body(resp)
    sign_in(client, "alice")
    resp = client.post(f"/api/save/{BEDS}", data={"content": "# Alice\n"}, headers=HOST)
    assert resp.status_code == 403 and "The garden is archived" in body(resp)    # its owner too
    assert '<p class="page-reads">The garden is archived' in page(client, f"/page/{BEDS}")
    assert 'value="group:garden"' not in page(client, "/new")    # no space to put a page in
    assert archived(client, wiki, yes=False).status_code == 303
    assert until(lambda: "archived" not in space_file(wiki, "garden"))
    assert members in space_file(wiki, "garden") and 'value="group:garden"' in page(client, "/new")
    sign_in(client, "bob")
    assert client.post(f"/api/save/{BEDS}", data={"content": "# Bob\n"}, headers=HOST).status_code == 200
    assert "is archived" not in page(client, f"/page/{BEDS}")


def test_who_doesnt_manage_it_archives_nothing(client, wiki):
    """bob, who writes in it, is refused (403); carol, outside it, is
    answered as for a space there is none of; vera, a viewer, as for her
    account. An admin outside it archives it and unarchives it, as she
    manages every space; the main space is never archived."""
    with_beds(client, wiki)
    file = space_file(wiki, "garden")
    sign_in(client, "bob")
    assert archived(client, wiki).status_code == 403
    sign_in(client, "carol")
    resp, none = archived(client, wiki), client.post("/spaces/nosuch/archive", data={"archived": "yes"}, headers=HOST)
    assert resp.status_code == none.status_code == 404 and "garden" not in body(resp).lower()
    assert space_file(wiki, "garden") == file
    sign_in(client, "dana")
    assert archived(client, wiki).status_code == 303
    assert until(lambda: "archived = yes" in space_file(wiki, "garden"))
    assert archived(client, wiki, yes=False).status_code == 303
    main = space_file(wiki, "main")
    resp = client.post("/spaces/main/archive", data={"archived": "yes"}, headers=HOST)
    assert resp.status_code == 400 and "never archived" in body(resp)
    assert space_file(wiki, "main") == main


def test_a_member_of_an_archived_space_still_manages_and_leaves_it(client, wiki):
    """Its owner still changes its title and member list while it is
    archived, and bob, named in it, still leaves it."""
    with_beds(client, wiki)
    assert archived(client, wiki).status_code == 303
    assert until(lambda: "archived = yes" in space_file(wiki, "garden"))
    assert client.post("/spaces/garden/title", data={"title": "Old garden"}, headers=HOST).status_code == 303
    assert until(lambda: "title = Old garden" in space_file(wiki, "garden"))
    sign_in(client, "bob")
    assert client.post("/spaces/garden/leave", headers=HOST).status_code == 303
    assert until(lambda: "bob" not in space_file(wiki, "garden"))
    assert "archived = yes" in space_file(wiki, "garden")


def test_an_admin_who_owns_it_and_its_assignee_change_nothing_of_it(client, wiki):
    """Beside the probes' doors (whose admin is outside it): dana, an admin
    who owns it, saves no page and changes no task; bob, a task's assignee,
    completes it nowhere nor ticks its box; no task moves in or out, even
    with the move's yes; no page is renamed in or out. Nothing is committed."""
    with_beds(client, wiki)
    assert set_members(client, "garden", "alice:owns, bob:writes, dana:owns").status_code == 303
    plot = client.post("/api/tasks/lists", json={"name": "plot", "for": "group:garden"}, headers=HOST).get_json()["ref"]
    water = client.post("/api/tasks", json={"title": "Water", "list": plot, "assignee": "bob", "description": "- [ ] seeds"},
                        headers=HOST).get_json()["id"]
    chores = client.post("/api/tasks/lists", json={"name": "chores", "for": ""}, headers=HOST).get_json()["ref"]
    main = client.post("/api/tasks", json={"title": "Sweep", "list": chores}, headers=HOST).get_json()["id"]
    assert client.post("/api/save/main/kale", data={"done": "1", "content": "# Kale\n"}, headers=HOST).status_code == 200
    assert archived(client, wiki).status_code == 303
    assert until(lambda: "archived = yes" in space_file(wiki, "garden"))
    log = commits(wiki)
    for who in ("dana", "bob"):
        sign_in(client, who)
        out = client.put(f"/api/tasks/{water}", json={"list": chores}, headers=HOST).get_json()
        resps = [client.post(f"/api/save/{BEDS}", data={"content": "# X\n"}, headers=HOST),
                 client.put(f"/api/tasks/{water}", json={"completed": True}, headers=HOST),
                 client.post("/api/tasks/batch-complete", json={"ids": [water], "completed": True}, headers=HOST),
                 client.post(f"/api/tasks/{water}/toggle-check", json=tick_fields("- [ ] seeds", True), headers=HOST),
                 client.put(f"/api/tasks/{water}", json={"assignee": "alice"}, headers=HOST),
                 client.put(f"/api/tasks/{main}", json={"list": plot}, headers=HOST),
                 client.put(f"/api/tasks/{water}", json={"list": chores, "confirm": out.get("confirm")}, headers=HOST),
                 client.post(f"/rename/{BEDS}", data={"new_name": "beds"}, headers=HOST),
                 client.post("/rename/main/kale", data={"new_name": layout.space("garden", "kale")}, headers=HOST)]
        assert [r.status_code for r in resps] == [403] * len(resps), [(r.status_code, body(r)[:80]) for r in resps]
        assert all("The garden is archived" in body(r) for r in resps)
    assert commits(wiki) == log


def archived_lists(client, wiki):
    """The garden with its list plot and a task in it, and the main space's
    list chores with one, archived: the two lists' refs and tasks."""
    with_beds(client, wiki)
    plot = client.post("/api/tasks/lists", json={"name": "plot", "for": "group:garden"}, headers=HOST).get_json()["ref"]
    water = client.post("/api/tasks", json={"title": "Water", "list": plot}, headers=HOST).get_json()["id"]
    chores = client.post("/api/tasks/lists", json={"name": "chores", "for": ""}, headers=HOST).get_json()["ref"]
    sweep = client.post("/api/tasks", json={"title": "Sweep", "list": chores}, headers=HOST).get_json()["id"]
    assert archived(client, wiki).status_code == 303
    assert until(lambda: "archived = yes" in space_file(wiki, "garden"))
    return plot, water, chores, sweep


def test_an_archived_lists_view_says_why_it_is_read_alone(client, wiki):
    """The view of a list of the archived garden says under its heading,
    to its members, what a page of it says: it is archived. A list of the
    main space says nothing of the kind. Nor does its menu offer to show
    its unassigned tasks in My tasks: no one is given tasks there."""
    plot, _, chores, _ = archived_lists(client, wiki)
    for who in ("alice", "bob"):
        sign_in(client, who)
        theirs, other = page(client, f"/tasks?list={plot}"), page(client, f"/tasks?list={chores}")
        assert '<p class="page-reads">The garden is archived' in theirs and "list-unassigned-show-btn" not in theirs
        assert "page-reads" not in other and "list-unassigned-show-btn" in other


def test_a_move_out_of_or_into_an_archived_space_is_refused_before_its_question(client, wiki):
    """A task or a list moved out of the archived garden or into it, by
    the task app, Who sees it… or update_task, is refused at once saying
    it is archived, never asked about first (409). carol, outside the
    garden, is answered of its task as of one there is none of."""
    plot, water, chores, sweep = archived_lists(client, wiki)
    for who in ("alice", "bob"):
        sign_in(client, who)
        resps = [client.put(f"/api/tasks/{water}", json={"list": chores}, headers=HOST),
                 client.put(f"/api/tasks/{sweep}", json={"list": plot}, headers=HOST)]
        if who == "alice":
            resps += [client.post("/tasks/list-for", data={"list": plot, "for": ""}, headers=HOST),
                      client.post("/tasks/list-for", data={"list": chores, "for": "group:garden"}, headers=HOST)]
        assert [r.status_code for r in resps] == [403] * len(resps), [(r.status_code, body(r)[:120]) for r in resps]
        assert all("The garden is archived" in body(r) for r in resps)
        said = tool(client, who, "update_task", id=water, list=chores)
        assert "The garden is archived" in said and "?" not in said, said
    sign_in(client, "carol")
    resp, none = (client.put(f"/api/tasks/{t}", json={"list": chores}, headers=HOST) for t in (water, "0" * 32))
    assert resp.status_code == none.status_code == 404 and body(resp) == body(none)
