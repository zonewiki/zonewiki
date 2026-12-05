"""A space ended (docs/spec/users.md, A space ended): Remove keeps the
space, closed. Its member list stays as it stood, its members read its
history and its Deleted Pages, nothing else lists it, and nobody changes
anything in it (the doors one by one: tests/test_places.py's ended place,
as its members). To anyone who wasn't in it, it is a name no space has.

The wiki is tests/test_spaces_own.py's: alice, bob and carol are editors,
dana an admin, vera a viewer; alice makes the garden with bob in it, writes
a page there and removes the space, deleting its pages."""

import re
from urllib.parse import urlencode

from tests import layout
from tests import said as say
from tests.conftest import HOST
from tests.test_oauth import asking, register
from tests.test_spaces_own import USERS, body, garden, git, page, sign_in, space_file, until, wiki  # noqa: F401

BEDS = layout.space("garden", "beds")


def end(client):
    """alice removes the garden, deleting its pages, saying yes to the question."""
    resp = client.post("/spaces/garden/end", data={"pages": "delete"}, headers=HOST)
    confirmed = re.search(r'name="confirmed" value="([^"]*)"', body(resp)).group(1)
    resp = client.post("/spaces/garden/end", data={"pages": "delete", "confirmed": confirmed}, headers=HOST)
    assert resp.status_code == 303, body(resp)[:500]


def ended(client, wiki):
    """The garden with a page, beds, in two versions, then removed by alice."""
    garden(client, wiki)
    for text in ("# Beds\n\ntomatoes\n", "# Beds\n\ntomatoes, beans\n"):
        resp = client.post(f"/edit/{BEDS}", data={"content": text}, headers=HOST)
        assert resp.status_code in (302, 303), body(resp)[:300]
    end(client)
    assert until(lambda: "ended = yes" in space_file(wiki, "garden"))
    return git(wiki, "log", "-1", "--format=%H")


def ended_row(text):
    """The garden's row under Ended on Spaces, "" where there is none."""
    ended = text.split('<h2 id="ended-spaces">', 1)
    if len(ended) < 2 or 'data-space="garden"' not in ended[1]:
        return ""
    return ended[1].split('data-space="garden"', 1)[1].split("</li>", 1)[0]


def plain(html):
    """Text without its tags, as it reads, its white space one space."""
    return " ".join(re.sub(r"<[^>]+>", "", html).split())


def test_spaces_lists_it_under_ended(client, wiki):
    """Its members find it under Ended, with its list as it stood and its
    Changes and Deleted Pages; an admin outside it finds it there too, with
    no link into it, and among no other spaces; carol nowhere."""
    ended(client, wiki)
    for who in ("alice", "bob"):
        sign_in(client, who)
        text = page(client)
        row = ended_row(text)
        assert "The garden" in row and "bob:writes, alice:owns · alice, bob" in plain(row), who
        changes = re.search(r'<a href="([^"]+)">Changes</a>', row).group(1)
        assert BEDS in page(client, changes) and 'href="/page/_deleted"' in row, who
        assert text.count('data-space="garden"') == 1 and 'action="/spaces/garden/' not in text, who   # no Manage…, no Leave…
    sign_in(client, "dana")
    text = page(client)
    row = ended_row(text)
    assert "bob:writes, alice:owns" in plain(row) and "href=" not in row and text.count('data-space="garden"') == 1
    sign_in(client, "carol")
    assert "garden" not in page(client).lower()


def test_its_members_read_its_history_and_its_deleted_pages(client, wiki):
    """alice and bob read the garden's past as before: Deleted Pages lists
    beds, its versions and what each changed open, and Changes lists it;
    carol, who was never in it, gets none of it."""
    gone = ended(client, wiki)
    for who in ("alice", "bob"):
        sign_in(client, who)
        assert BEDS in page(client, "/page/_deleted"), who
        resp = client.get(f"/history/{BEDS}", headers=HOST)
        assert resp.status_code == 200 and "Beds" in body(resp), who
        old = re.findall(rf'/revision/{BEDS}/([0-9a-f]{{40}})', body(resp))
        assert old, who
        assert "tomatoes" in page(client, f"/revision/{BEDS}/{old[-1]}"), who
        assert "beans" in page(client, f"/diff/{BEDS}/{old[0]}"), who
        assert BEDS in page(client, "/changes?under=spaces/garden"), who
        assert "This page was deleted" in page(client, f"/page/{BEDS}"), who
    sign_in(client, "carol")
    assert BEDS not in page(client, "/page/_deleted") and BEDS not in page(client, "/changes?under=spaces/garden")
    for path in (f"/history/{BEDS}", f"/revision/{BEDS}/{gone}"):
        assert client.get(path, headers=HOST).status_code == 404, path


def test_its_pages_come_back_only_once_it_is_restored(client, wiki):
    """Restore on Deleted Pages, and a deleted page's own Restore, are
    refused while the space is ended, saying so, with nothing written; to
    carol it is a page that isn't there."""
    gone = ended(client, wiki)
    head = git(wiki, "rev-parse", "HEAD")
    for who in ("alice", "bob"):
        sign_in(client, who)
        assert f'action="/restore-deleted/{BEDS}/' not in page(client, "/page/_deleted"), who
        assert say.space_ended("The garden") in page(client, f"/page/{BEDS}"), who
        resp = client.post(f"/restore-deleted/{BEDS}/{gone}", headers=HOST)
        assert resp.status_code == 403 and say.space_ended("The garden") in body(resp), who
    sign_in(client, "carol")
    resp = client.post(f"/restore-deleted/{BEDS}/{gone}", headers=HOST)
    assert resp.status_code == 404 and "garden" not in body(resp).replace(BEDS, "").lower()
    assert git(wiki, "rev-parse", "HEAD") == head and not (wiki / f"{BEDS}.md").exists()


def test_nothing_else_lists_an_ended_space(client, wiki):
    """The space switcher, search's Where, a new page's and a new list's
    For, the import's choices, a connection's spaces and the assistant's
    instructions name the garden no longer to alice."""
    ended(client, wiki)
    (wiki / layout.own("alice")).mkdir(parents=True, exist_ok=True)
    (wiki / layout.own("alice", "mine.md")).write_text("# Mine\n")
    for path in (f"/page/{layout.own('alice', 'mine')}", "/new", "/tasks", "/import"):
        assert "garden" not in page(client, path).lower(), path
    text = body(client.get("/oauth/authorize?" + urlencode(asking(register(client))), headers=HOST))
    assert "space:garden" not in text
    resp = client.post("/mcp", headers={**HOST, "Authorization": f"Bearer {USERS['alice'][1]}"}, json={
        "jsonrpc": "2.0", "id": 1, "method": "initialize", "params": {"protocolVersion": "2025-06-18", "capabilities": {}}})
    assert "garden" not in resp.get_json()["result"]["instructions"].lower()


def test_no_one_changes_its_member_list_or_title(client, wiki):
    """Its list stays as it stood: its owner, and an admin, are told it has
    ended; carol is told of no such space."""
    ended(client, wiki)
    before = space_file(wiki, "garden")
    for who in ("alice", "dana", "bob"):
        sign_in(client, who)
        for path, data in (("/spaces/garden/members", {"members": "alice:owns"}), ("/spaces/garden/title", {"title": "Yard"}),
                           ("/spaces/garden/leave", {})):
            resp = client.post(path, data=data, headers=HOST)
            if who == "dana" and path.endswith("leave"):
                assert resp.status_code == 404, path       # an admin outside it isn't named in it: nothing to leave
                continue
            assert resp.status_code == 403 and say.space_ended("The garden") in body(resp), (who, path)
    sign_in(client, "carol")
    assert client.post("/spaces/garden/title", data={"title": "Yard"}, headers=HOST).status_code == 404
    assert space_file(wiki, "garden") == before
