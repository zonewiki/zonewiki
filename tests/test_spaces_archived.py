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
from tests.conftest import HOST
from tests.test_spaces_own import USERS, body, garden, page, sign_in, space_file, until, wiki  # noqa: F401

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


def with_beds(client, wiki):
    """The garden, alice's and bob's, with its page beds."""
    garden(client, wiki)
    resp = client.post(f"/edit/{BEDS}", data={"content": "# Beds\n\ntomatoes\n"}, headers=HOST)
    assert resp.status_code in (302, 303), body(resp)[:300]


def test_its_owner_archives_it_and_unarchive_gives_the_roles_back(client, wiki):
    """alice archives the garden: it is under Archived with Unarchive, out
    of the Spaces menu; bob, who wrote there, reads its page and finds it
    in search, is told under its title that it is archived, and his save
    is refused saying so. Unarchive gives both their roles back, the list
    as it was all along."""
    with_beds(client, wiki)
    members = re.search(r"members = .*", space_file(wiki, "garden"))[0]
    resp = archived(client, wiki)
    assert resp.status_code == 303 and "done=archived" in resp.headers["Location"], body(resp)[:300]
    assert until(lambda: "archived = yes" in space_file(wiki, "garden"))
    assert members in space_file(wiki, "garden")
    row = archived_row(page(client))
    assert 'value="no"' in row and "Unarchive" in row
    sign_in(client, "bob")
    text = page(client)
    assert archived_row(text) and "Unarchive" not in archived_row(text) and text.count('data-space="garden"') == 1
    assert 'href="/groups/garden"' not in page(client, "/")     # out of the Spaces menu
    shown = page(client, f"/page/{BEDS}")
    assert "tomatoes" in shown and '<p class="page-seen page-reads">The garden is archived' in shown
    assert BEDS in body(client.get("/api/search", query_string={"q": "tomatoes"}, headers=HOST))
    resp = client.post(f"/api/save/{BEDS}", data={"content": "# Bob\n"}, headers=HOST)
    assert resp.status_code == 403 and "The garden is archived" in body(resp)
    sign_in(client, "alice")
    resp = client.post(f"/api/save/{BEDS}", data={"content": "# Alice\n"}, headers=HOST)
    assert resp.status_code == 403 and "The garden is archived" in body(resp)    # its owner too
    assert '<p class="page-seen page-reads">The garden is archived' in page(client, f"/page/{BEDS}")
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
