"""A space ended (docs/spec/users.md, A space ended): Remove keeps the
space, closed. Its member list stays as it stood, its members read its
history and its Deleted Pages, nothing else lists it, and nobody changes
anything in it (the doors one by one: tests/test_places.py's ended place,
as its members). To anyone who wasn't in it, it is a name no space has.

The wiki is tests/test_spaces_own.py's: alice, bob and carol are editors,
dana an admin, vera a viewer; alice makes the garden with bob in it, writes
a page there and removes the space, deleting its pages."""

import html
import re
import time
from io import BytesIO
from urllib.parse import urlencode

import pytest

from tests import layout
from tests import said as say
from tests.conftest import HOST, append_yes, confirm_of, make_space_repo, move_yes, notes_zip, write_page
from tests.test_oauth import asking, register
from tests.test_spaces_own import USERS, body, garden, git, make, page, sign_in, space_file, until, wiki, write_space  # noqa: F401

GARDEN = layout.space("garden")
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
    return git(wiki, "log", "-1", "--format=%H", space=GARDEN)


def ended_row(text, name="garden"):
    """A space's row under Ended on Spaces, "" where there is none."""
    ended = text.split('<h2 id="ended-spaces">', 1)
    if len(ended) < 2 or f'data-space="{name}"' not in ended[1]:
        return ""
    return ended[1].split(f'data-space="{name}"', 1)[1].split("</li>", 1)[0]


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
        assert text.count('data-space="garden"') == 1, who
        assert re.findall(r'action="/spaces/garden/(\w+)"', text) == (["restore"] if who == "alice" else []), who   # no Manage…, no Leave…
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
        assert BEDS in page(client, "/changes?under=garden"), who
        assert "This page was deleted" in page(client, f"/page/{BEDS}"), who
    sign_in(client, "carol")
    assert BEDS not in page(client, "/page/_deleted") and BEDS not in page(client, "/changes?under=garden")
    for path in (f"/history/{BEDS}", f"/revision/{BEDS}/{gone}"):
        assert client.get(path, headers=HOST).status_code == 404, path


def test_its_pages_come_back_only_once_it_is_restored(client, wiki):
    """Restore on Deleted Pages, and a deleted page's own Restore, are
    refused while the space is ended, saying so, with nothing written; to
    carol it is a page that isn't there."""
    gone = ended(client, wiki)
    head = git(wiki, "rev-parse", "HEAD", space=GARDEN)
    for who in ("alice", "bob"):
        sign_in(client, who)
        assert f'action="/restore-deleted/{BEDS}/' not in page(client, "/page/_deleted"), who
        assert say.space_ended("The garden") in page(client, f"/page/{BEDS}"), who
        resp = client.post(f"/restore-deleted/{BEDS}/{gone}", headers=HOST)
        assert resp.status_code == 403 and say.space_ended("The garden") in body(resp), who
    sign_in(client, "carol")
    resp = client.post(f"/restore-deleted/{BEDS}/{gone}", headers=HOST)
    assert resp.status_code == 404 and "garden" not in body(resp).replace(BEDS, "").lower()
    assert git(wiki, "rev-parse", "HEAD", space=GARDEN) == head and not (wiki / f"{BEDS}.md").exists()


def test_its_files_are_served_to_no_one_until_it_is_restored(client, wiki):
    """A file in the ended garden's uploads is answered to alice, bob and dana, in the browser and
    to their assistants, as a file that isn't there, and a page of alice's
    own that links it lists no file; Restore serves it again."""
    ended(client, wiki)
    notes = layout.own("alice", "notes")
    resp = client.post(f"/edit/{notes}", data={"content": f"# Notes\n\n[a]({layout.upload_url('garden', 'a.png')})\n"}, headers=HOST)
    assert resp.status_code in (302, 303), body(resp)[:300]
    (wiki / layout.uploads(layout.space("garden"), "a.png")).parent.mkdir(parents=True, exist_ok=True)
    (wiki / layout.uploads(layout.space("garden"), "a.png")).write_bytes(b"png")

    def answers(who, name):
        resp = client.get(layout.upload_url("garden", name), headers=HOST)
        said = tool(client, who, "read_file", url=layout.upload_url("garden", name))
        return resp.status_code, resp.get_data(as_text=True), said.replace(name, "…")

    for who in ("alice", "bob", "dana"):
        sign_in(client, who)
        there, missing = answers(who, "a.png"), answers(who, "none.png")
        assert there[2] == missing[2], who     # the assistant's read_file
        assert there[0] == 404 and there == missing, who
    sign_in(client, "alice")
    assert "page-files" not in page(client, f"/page/{notes}")
    assert restore(client)[1].status_code == 303
    assert until(lambda: client.get(layout.upload_url("garden", "a.png"), headers=HOST).status_code == 200)
    assert "a.png (image/png, 3 bytes)" in tool(client, "alice", "read_file", url=layout.upload_url("garden", "a.png"))
    assert "page-files" in page(client, f"/page/{notes}")


def test_nothing_else_lists_an_ended_space(client, wiki):
    """The space switcher, search's Where, a new page's and a new list's
    For, the import's choices, a connection's spaces and the assistant's
    instructions name the garden no longer to alice."""
    ended(client, wiki)
    write_page(wiki, layout.page(layout.own("alice"), "mine"), "# Mine\n")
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


def test_end_keeps_its_files_closed_and_restore_brings_them_back(client, wiki):
    """End, deleting the garden's pages, keeps its uploads: a.png answers
    404 while it is ended, Restore's question says its files come back,
    and after it a.png is served again. A space that holds files and no
    page is asked about as one whose files stay, not one holding nothing."""
    garden(client, wiki)
    upload = wiki / layout.uploads(layout.space("garden"), "a.png")
    upload.parent.mkdir(parents=True, exist_ok=True)
    upload.write_bytes(b"png")
    assert client.get(layout.upload_url("garden", "a.png"), headers=HOST).status_code == 200
    end(client)
    assert until(lambda: client.get(layout.upload_url("garden", "a.png"), headers=HOST).status_code == 404)
    assert upload.read_bytes() == b"png"
    asked, yes = restore(client)
    assert say.RESTORE_FILES_BACK in plain(body(asked)) and yes.status_code == 303
    assert until(lambda: client.get(layout.upload_url("garden", "a.png"), headers=HOST).status_code == 200)

    assert make(client, "shed", "bob", "The shed").status_code == 303
    sent = lambda: client.post("/api/upload", data={"file": (BytesIO(b"pdf"), "b.pdf"), "page": layout.space("shed", "index")}, headers=HOST).status_code
    assert until(lambda: sent() in (200, 409)) and (wiki / layout.uploads(layout.space("shed"), "b.pdf")).read_bytes() == b"pdf"
    resp = client.post("/spaces/shed/end", headers=HOST)
    assert say.end_files_stay("The shed") in plain(body(resp)) and "holds nothing" not in body(resp)


def test_ends_question_says_its_files_stay_where_its_pages_go(client, wiki):
    """Deleting the pages of a space that holds a file too, End's dialog
    says, after what becomes of the pages, that its files stay closed with
    it and come back with Restore; with bob in it too, nothing of an
    admin's restore."""
    garden(client, wiki)
    upload = wiki / layout.uploads(layout.space("garden"), "a.pdf")
    upload.parent.mkdir(parents=True, exist_ok=True)
    upload.write_bytes(b"pdf")
    text = plain(body(client.post("/spaces/garden/end", data={"pages": "delete"}, headers=HOST)))
    assert "Remove The garden and delete its" in text and say.END_FILES_STAY in text, text[:800]
    assert text.index("Remove The garden and delete its") < text.index(say.END_FILES_STAY)
    assert "open its files" not in text, text[:800]    # bob is in it too


def restore(client, name="garden"):
    """POST Restore the space; where it asks, again with the yes. Both responses."""
    asked = client.post(f"/spaces/{name}/restore", headers=HOST)
    m = re.search(r'name="confirmed" value="([^"]*)"', body(asked))
    if asked.status_code != 200 or not m:
        return asked, asked
    return asked, client.post(f"/spaces/{name}/restore", data={"confirmed": m.group(1)}, headers=HOST)


def test_its_owner_restores_it_asked_first(client, wiki):
    """Restore the space asks first, who will see it again, that its pages
    stay in Deleted Pages and connections don't get it back; Yes brings it
    back as it was: listed, written in, its pages restored one by one."""
    gone = ended(client, wiki)
    row = ended_row(page(client))
    assert 'action="/spaces/garden/restore"' in row and "Restore the space…" in row
    resp = client.post("/spaces/garden/restore", headers=HOST)
    assert resp.status_code == 200 and say.restore_asks("The garden", "alice, bob") in body(resp)
    assert "ended = yes" in space_file(wiki, "garden")
    resp = client.post("/spaces/garden/restore", data={"confirmed": "nope"}, headers=HOST)
    assert resp.status_code == 200 and "ended = yes" in space_file(wiki, "garden")      # a yes to another question
    asked, resp = restore(client)
    assert resp.status_code == 303 and resp.headers["Location"] == "/spaces?done=restored&space=garden"
    assert "ended" not in space_file(wiki, "garden") and "bob:writes, alice:owns" in space_file(wiki, "garden")
    assert "Restored the space The garden." in page(client, resp.headers["Location"])
    assert until(lambda: ended_row(page(client)) == "" and 'action="/spaces/garden/members"' in page(client))
    sign_in(client, "bob")
    assert client.post(f"/restore-deleted/{BEDS}/{gone}", headers=HOST).status_code == 302
    assert (wiki / f"{BEDS}.md").read_text() == "# Beds\n\ntomatoes, beans\n"
    assert not (wiki / layout.space("garden", "index.md")).exists()        # no page comes back by itself


def test_who_restores_it(client, wiki):
    """bob, who writes in it, is told its owners restore it; carol is told
    of no such space; dana, an admin outside it, restores it without a
    word of its pages; vera, a viewer who owns a space, changes nothing;
    carol restores one her group owns."""
    ended(client, wiki)
    sign_in(client, "bob")
    assert 'action="/spaces/garden/restore"' not in page(client)
    resp = client.post("/spaces/garden/restore", headers=HOST)
    assert resp.status_code == 403 and "Only the owners of The garden, and an admin, restore it." in body(resp)
    sign_in(client, "carol")
    resp = client.post("/spaces/garden/restore", headers=HOST)
    assert resp.status_code == 404 and "garden" not in body(resp).lower()
    sign_in(client, "dana")
    assert 'action="/spaces/garden/restore"' in ended_row(page(client))
    asked, resp = restore(client)
    assert "beds" not in body(asked).lower() and "tomatoes" not in body(asked)
    assert resp.status_code == 303 and "ended" not in space_file(wiki, "garden")
    write_space(wiki, "yard", "members = vera:owns, bob:writes\nended = yes\n")
    sign_in(client, "vera")
    row = ended_row(page(client), "yard")
    assert "vera:owns" in row and "restore" not in row
    resp = client.post("/spaces/yard/restore", headers=HOST)
    assert resp.status_code == 403 and "ended = yes" in space_file(wiki, "yard")
    write_space(wiki, "shed", "members = @dev:owns\nended = yes\n")
    sign_in(client, "carol")
    assert restore(client, "shed")[1].status_code == 303 and "ended" not in space_file(wiki, "shed")


def ask(client, who, tool, **args):
    """A tool's answer to who's assistant: all of its text."""
    resp = client.post("/mcp", headers={**HOST, "Authorization": f"Bearer {USERS[who][1]}"}, json={
        "jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": tool, "arguments": args}})
    return "".join(c.get("text", "") for c in resp.get_json()["result"]["content"])


def test_its_pages_moved_out_tell_its_members_nothing_of_where(client, wiki):
    """alice moves the garden's pages into the folder hidden-beds of her
    own space yard, which bob isn't in, and ends it: bob reads the garden's
    history, the move out of it too, and nothing of yard, its title or the
    folder, through any door that reads the past."""
    garden(client, wiki)
    resp = client.post(f"/edit/{BEDS}", data={"content": "# Beds\n\ntomatoes\n"}, headers=HOST)
    assert resp.status_code in (302, 303)
    assert client.post("/spaces", data={"name": "yard", "title": "The yard", "members": ""}, headers=HOST).status_code == 303
    assert until(lambda: client.get("/groups/yard", headers=HOST).status_code == 302)
    data = {"pages": "move", "to": "yard", "folder": "hidden-beds"}
    resp = client.post("/spaces/garden/end", data=data, headers=HOST)
    confirmed = re.search(r'name="confirmed" value="([^"]*)"', body(resp)).group(1)
    assert client.post("/spaces/garden/end", data={**data, "confirmed": confirmed}, headers=HOST).status_code == 303
    assert (wiki / layout.space("yard", "hidden-beds", "beds.md")).exists()
    moved = git(wiki, "log", "-1", "--format=%H", space=GARDEN)
    sign_in(client, "bob")
    texts = [page(client, path) for path in ("/page/_deleted", "/changes?under=garden", "/changes", f"/history/{BEDS}",
                                             f"/revision/{BEDS}/{moved}", f"/diff/{BEDS}/{moved}", f"/page/{BEDS}", "/spaces")]
    assert BEDS in texts[0] and BEDS in texts[1] and "Beds" in texts[3]
    texts += [ask(client, "bob", "history", slug=BEDS), ask(client, "bob", "history"), ask(client, "bob", "read_page", slug=BEDS)]
    for i, text in enumerate(texts):
        assert "yard" not in text.lower() and "hidden-beds" not in text, i


def twins(client, git_wiki, sha):
    """The answers to who isn't in the garden, ended, beside those to the
    same asked of nothere, a name no space has: each the same, the names
    swapped. Routes and tools that read or change the space or its past."""
    def answer(name):
        beds = layout.space(name, "beds")
        out = []
        for method, path, data in (
                ("GET", "/spaces", None), ("GET", f"/groups/{name}", None), ("GET", f"/changes?under={name}", None),
                ("GET", f"/history/{beds}", None), ("GET", f"/revision/{beds}/{sha}", None), ("GET", f"/diff/{beds}/{sha}", None),
                ("GET", f"/page/{beds}", None), ("GET", "/page/_deleted", None), ("GET", f"/spaces/{name}/_assets/photo.png", None),
                ("POST", f"/restore-deleted/{beds}/{sha}", {}), ("POST", f"/spaces/{name}/restore", {}),
                ("POST", f"/spaces/{name}/restore", {"confirmed": "x"}), ("POST", f"/spaces/{name}/members", {"members": "bob:owns"}),
                ("POST", f"/spaces/{name}/title", {"title": "Mine"}), ("POST", f"/spaces/{name}/leave", {}),
                ("POST", f"/spaces/{name}/end", {"pages": "delete"})):
            resp = client.open(path, method=method, data=data, headers=HOST)
            text = re.sub(r"\b[0-9a-f]{32}\b", "…", resp.get_data(as_text=True))
            out.append((path, resp.status_code, resp.headers.get("Location", ""), text))
        return out
    return answer("garden"), [tuple(v.replace("nothere", "garden") if isinstance(v, str) else v for v in a) for a in answer("nothere")]


def test_to_who_wasnt_in_it_it_is_no_space(client, wiki):
    """carol, never in it, and bob, taken out before its end, are answered
    of the ended garden as of nothere, by every route and tool that reads
    or changes it or its past; making a space of its name is "taken"."""
    garden(client, wiki)
    resp = client.post(f"/edit/{BEDS}", data={"content": "# Beds\n\ntomatoes\n"}, headers=HOST)
    assert resp.status_code in (302, 303)
    resp = client.post("/spaces/garden/members", data={"members": "alice:owns"}, headers=HOST)
    confirmed = re.search(r'name="confirmed" value="([^"]*)"', body(resp)).group(1)
    assert client.post("/spaces/garden/members", data={"members": "alice:owns", "confirmed": confirmed}, headers=HOST).status_code == 303
    sha = git(wiki, "log", "-1", "--format=%H", "--", "beds.md", space=GARDEN)
    end(client)
    assert until(lambda: "ended = yes" in space_file(wiki, "garden"))
    for who in ("carol", "bob"):
        sign_in(client, who)
        there, nothing = twins(client, wiki, sha)
        for a, b in zip(there, nothing):
            assert a == b, (who, a[0])
        for name in ("garden", "nothere"):
            text = ask(client, who, "history", slug=layout.space(name, "beds"))
            other = ask(client, who, "history", slug=layout.space("nothere" if name == "garden" else "garden", "beds"))
            assert text.replace("nothere", "garden") == other.replace("nothere", "garden"), who
        assert ask(client, who, "restore_page", slug=BEDS, version=sha[:7]).replace("garden", "nothere") == \
            ask(client, who, "restore_page", slug=layout.space("nothere", "beds"), version=sha[:7]), who
        assert client.post("/spaces", data={"name": "garden"}, headers=HOST).status_code == 409


def test_no_list_or_task_goes_into_it(client, wiki):
    """alice, its owner, makes no list there, moves or shares none there,
    and puts no task there, in the browser (told it has ended) or through
    her assistant (which reaches no closed space's lists)."""
    ended(client, wiki)
    lists = wiki / layout.lists_file(layout.space("garden"))
    resp = client.post("/tasks/new-list", data={"name": "seeds", "for": "group:garden"}, headers=HOST)
    assert resp.status_code == 403 and say.space_ended("The garden") in body(resp)
    assert client.post("/tasks/new-list", data={"name": "beds"}, headers=HOST).status_code == 302
    client.post("/tasks/list-for", data={"list": "beds", "for": "group:garden"}, headers=HOST)
    assert client.post("/tasks/new-list", data={"name": "pots", "private": "1"}, headers=HOST).status_code == 302
    client.post("/tasks/share-list", data={"list": "private/pots", "for": "group:garden"}, headers=HOST)
    resp = client.post("/api/tasks", json={"title": "Weed", "list": "garden/general"}, headers=HOST)
    assert resp.status_code >= 400
    # Its lists closed, the space is none her assistant reaches for lists.
    assert "The garden" not in ask(client, "alice", "create_task_list", name="weeds", space="garden")
    assert not lists.exists() and not (wiki / layout.tasks(layout.space("garden"))).exists()


def test_its_lists_close_with_it_and_come_back_with_restore(client, wiki):
    """A space with a list ends (no longer refused): the question names the
    list and its open tasks; the task folder stays as it was; then no one,
    alice its owner and bob its assignee neither, sees the task in the
    task app, its pin, an embed on a main-space page, search or MCP;
    Restore names the list coming back and brings the task back by its
    id."""
    garden(client, wiki)
    resp = client.post("/api/tasks/lists", json={"name": "chores", "for": "group:garden"}, headers=HOST)
    assert resp.status_code in (200, 201), body(resp)[:300]
    resp = client.post("/api/tasks", json={"title": "Rake the zebrawombat #leafy", "list": "garden/chores", "assignee": "bob"}, headers=HOST)
    assert resp.status_code == 201, body(resp)[:300]
    tid = resp.get_json()["id"]
    assert client.post("/edit/main/plans", data={"content": "# Plans\n\n[[tasks: tag=leafy]]\n"}, headers=HOST).status_code in (302, 303)
    folder = layout.tasks(layout.space("garden"))
    files = {p: p.read_bytes() for p in (wiki / folder).rglob("*") if p.is_file()}

    def sees(who):
        sign_in(client, who)
        return [tid in body(client.get("/api/tasks", headers=HOST)),
                "zebrawombat" in body(client.get("/api/search?q=zebrawombat", headers=HOST)),
                "zebrawombat" in body(client.get("/main/plans", headers=HOST)),
                "zebrawombat" in ask(client, who, "search_tasks", query="zebrawombat"),
                client.get(f"/api/tasks/{tid}", headers=HOST).status_code == 200,
                "chores" in body(client.get("/tasks", headers=HOST))]

    assert until(lambda: all(sees("bob")[:2]))
    assert any(sees("alice"))
    resp = client.post("/spaces/garden/end", data={"pages": "delete"}, headers=HOST)
    assert resp.status_code == 200 and say.end_lists_close("#chores", "1 open task") in html.unescape(body(resp))
    end(client)
    assert until(lambda: "ended = yes" in space_file(wiki, "garden"))
    assert {p: p.read_bytes() for p in (wiki / folder).rglob("*") if p.is_file()} == files
    assert git(wiki, "status", "--porcelain", "--", layout.tasks(""), space=GARDEN) == ""
    for who in ("alice", "bob"):
        found = sees(who)
        assert not any(found), (who, found)
    sign_in(client, "alice")
    asked, resp = restore(client)
    assert say.restore_lists_back("#chores", "1 open task") in html.unescape(body(asked))
    assert resp.status_code == 303
    sign_in(client, "bob")
    assert until(lambda: tid in body(client.get("/api/tasks", headers=HOST)))



def test_its_tasks_in_no_list_close_with_it_counted_and_come_back_with_restore(client, wiki):
    """Tasks in no list (written by hand) close with the space as its list
    does: the question counts them beside the list, a yes to it asks again
    once another one is there, the file stays as it was, nobody sees them
    while it is ended, and Restore counts them coming back."""
    garden(client, wiki)
    resp = client.post("/api/tasks/lists", json={"name": "chores", "for": "group:garden"}, headers=HOST)
    assert resp.status_code in (200, 201), body(resp)[:300]
    resp = client.post("/api/tasks", json={"title": "Rake", "list": "garden/chores"}, headers=HOST)
    assert resp.status_code == 201, body(resp)[:300]
    loose = wiki / layout.tasks(layout.space("garden"), "tasks.json")
    loose.write_text('[{"id": "s1", "title": "Water the zebrawombat"}]')
    assert until(lambda: "zebrawombat" in body(client.get("/api/tasks", headers=HOST)))
    one = say.end_lists_close("#chores and 1 task in no list", "2 open tasks")
    assert until(lambda: one in html.unescape(body(client.post("/spaces/garden/end", data={"pages": "delete"}, headers=HOST))))
    asked = client.post("/spaces/garden/end", data={"pages": "delete"}, headers=HOST)
    confirmed = re.search(r'name="confirmed" value="([^"]*)"', body(asked)).group(1)
    loose.write_text('[{"id": "s1", "title": "Water the zebrawombat"}, {"id": "s2", "title": "Weed"}]')
    two = say.end_lists_close("#chores and 2 tasks in no list", "3 open tasks")
    assert until(lambda: two in html.unescape(body(client.post("/spaces/garden/end", data={"pages": "delete"}, headers=HOST))))
    resp = client.post("/spaces/garden/end", data={"pages": "delete", "confirmed": confirmed}, headers=HOST)
    assert resp.status_code == 200 and two in html.unescape(body(resp))          # the stale yes asks again
    assert "ended" not in space_file(wiki, "garden")
    end(client)
    assert until(lambda: "ended = yes" in space_file(wiki, "garden"))
    assert "s2" in loose.read_text()
    assert "zebrawombat" not in body(client.get("/api/tasks", headers=HOST))
    asked, resp = restore(client)
    assert say.restore_lists_back("#chores and 2 tasks in no list", "3 open tasks") in html.unescape(body(asked))
    assert resp.status_code == 303
    assert until(lambda: "zebrawombat" in body(client.get("/api/tasks", headers=HOST)))

# ── Every door, open and ended ───────────────────────────────────────────────

ROWS, OLD, LOOSE = layout.space("garden", "rows"), layout.space("garden", "old"), layout.space("garden", "loose")
BEDS_TEXT = "# Beds\n\n- [ ] weed\n\ntomatoes beans\n\n[[tasks: tag=seedy]]\n"


@pytest.fixture(params=[False, True], ids=["open", "ended"])
def lying(request, wiki):
    """The garden with pages lying in it, as pages put there by hand
    would (beds in two versions, old deleted, loose not yet committed):
    open, or the same ended. alice and bob are named in it, carol owns it
    through dev, and dana, an admin, writes in it."""
    write_page(wiki, layout.page(layout.MAIN, "plans"), "# Plans\n")
    git(wiki, "add", "-A")
    git(wiki, "commit", "-q", "-m", "Plans")
    space = wiki / layout.member_list("garden")     # before the server starts (the test asks for it first): taken up at once
    space.parent.mkdir(parents=True, exist_ok=True)
    space.write_text("members = alice:owns, bob:writes, @dev:owns, dana:writes\n" + ("ended = yes\n" if request.param else ""))
    space.chmod(0o600)
    make_space_repo(wiki, GARDEN)                   # its history starts empty, as a space made by hand and started has it
    (wiki / f"{BEDS}.md").write_text(BEDS_TEXT.replace(" beans", ""))
    (wiki / f"{OLD}.md").write_text("# Old\n")
    git(wiki, "add", "-A", space=GARDEN)
    git(wiki, "commit", "-q", "-m", "one", space=GARDEN)
    (wiki / f"{BEDS}.md").write_text(BEDS_TEXT)
    git(wiki, "commit", "-q", "-am", "two", space=GARDEN)
    git(wiki, "rm", "-q", "old.md", space=GARDEN)
    git(wiki, "commit", "-q", "-m", "gone", space=GARDEN)
    (wiki / f"{LOOSE}.md").write_text("# Loose\n")
    return request.param


def commit_of(wiki, message):
    return git(wiki, "log", "--format=%H", f"--grep=^{message}$", space=GARDEN)


def tool(client, who, tool_name, **args):
    resp = client.post("/mcp", headers={**HOST, "Authorization": f"Bearer {USERS[who][1]}"}, json={
        "jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": tool_name, "arguments": args}})
    return "".join(c.get("text", "") for c in resp.get_json()["result"]["content"])


def note(client):
    return client.post("/api/notes", data={"title": "Mine"}, headers=HOST).get_json()["slug"]


def imported(client):
    resp = client.post("/import", data={"file": (BytesIO(notes_zip()), "v.zip"), "folder": "vault", "for": "group:garden"}, headers=HOST,
                       follow_redirects=True)   # to its report, or the form refused
    ids = set(re.findall(r'name="id" value="([0-9a-f]{32})"', resp.get_data(as_text=True)))
    return client.post("/import/apply", data={"id": ids.pop()}, headers=HOST) if len(ids) == 1 else resp


def appended(client):
    slug, form = note(client), {"page": BEDS, "heading": "H"}
    return client.post(f"/append/{slug}", data={**form, "confirmed": append_yes(client, slug, **form)}, headers=HOST)


def note_filed(client, who):
    args = {"slug": note(client), "page": BEDS}
    return tool(client, who, "file_note", **args, confirm=confirm_of(tool(client, who, "file_note", **args)))


def promoted(client):
    slug, data = note(client), {"folder": layout.space("garden"), "name": "idea"}
    loc = client.post(f"/promote/{slug}", data=data, headers=HOST).headers.get("Location", "")
    m = re.search(r'name="confirmed" value="([^"]*)"', page(client, loc)) if loc else None
    return client.post(f"/promote/{slug}", data={**data, "confirmed": html.unescape(m.group(1)) if m else ""}, headers=HOST)


def moved(client, slug, new):
    return client.post(f"/rename/{slug}", data={"new_name": new, "confirmed": move_yes(client, slug, new)}, headers=HOST)


# Each a write that changes the garden while it is open, as who is in it.
DOORS = {
    "edit": lambda c, w, who: c.post(f"/edit/{BEDS}", data={"content": "# X\n"}, headers=HOST),
    "save": lambda c, w, who: c.post(f"/api/save/{BEDS}", data={"content": "# X\n"}, headers=HOST),
    "checkbox": lambda c, w, who: c.post(f"/api/toggle-checkbox/{BEDS}", data={"idx": "0"}, headers=HOST),
    "delete": lambda c, w, who: c.post(f"/delete/{BEDS}", headers=HOST),
    "new": lambda c, w, who: c.post("/new", data={"slug": layout.space("garden", "fresh")}, headers=HOST),
    "rename within": lambda c, w, who: moved(c, BEDS, ROWS),
    "move out": lambda c, w, who: moved(c, BEDS, layout.page(layout.MAIN, "beds")),
    "move in": lambda c, w, who: moved(c, layout.page(layout.MAIN, "plans"), layout.space("garden", "plans")),
    "restore a version": lambda c, w, who: c.post(f"/restore/{BEDS}/{commit_of(w, 'one')}", headers=HOST),
    "restore deleted": lambda c, w, who: c.post(f"/restore-deleted/{OLD}/{commit_of(w, 'gone')}", headers=HOST),
    "undo an edit": lambda c, w, who: c.post(f"/changes/undo?sha={commit_of(w, 'two')}@{GARDEN}", headers=HOST),
    "undo a delete": lambda c, w, who: c.post(f"/changes/undo?sha={commit_of(w, 'gone')}@{GARDEN}", headers=HOST),
    "upload": lambda c, w, who: c.post("/api/upload", data={"file": (BytesIO(b"x"), "p.png"), "page": BEDS}, headers=HOST),
    "commit a file": lambda c, w, who: c.post("/api/commit-file", json={"filepath": f"{LOOSE}.md"}, headers=HOST),
    "commit all": lambda c, w, who: c.post("/api/commit-all", headers=HOST),
    "import": lambda c, w, who: imported(c),
    "append a note": lambda c, w, who: appended(c),
    "promote a note": lambda c, w, who: promoted(c),
    "embed's settings": lambda c, w, who: c.post("/api/tasks/settings", json={"page": BEDS, "index": 0, "was": "tag=seedy",
                                                                             "set": {"view": "open"}}, headers=HOST),
    "tag renamed": lambda c, w, who: c.post("/tasks/rename", data={"tag": "seedy", "new_name": "sown"}, headers=HOST),
    "new list": lambda c, w, who: c.post("/tasks/new-list", data={"name": "seeds", "for": "group:garden"}, headers=HOST),
    "write_page": lambda c, w, who: tool(c, who, "write_page", slug=layout.space("garden", "fresh"), content="# F\n"),
    "write_page over": lambda c, w, who: tool(c, who, "write_page", slug=BEDS, content="# F\n", overwrite=True),
    "edit_page": lambda c, w, who: tool(c, who, "edit_page", slug=BEDS, old_string="beans", new_string="peas"),
    "append_to_page": lambda c, w, who: tool(c, who, "append_to_page", slug=BEDS, content="more"),
    "replace_in_pages": lambda c, w, who: tool(c, who, "replace_in_pages", find="beans", replace="peas", dry_run=False),
    "delete_page": lambda c, w, who: tool(c, who, "delete_page", slug=BEDS),
    "rename_page": lambda c, w, who: tool(c, who, "rename_page", slug=BEDS, new_slug=ROWS),
    "restore_page": lambda c, w, who: tool(c, who, "restore_page", slug=BEDS, version=commit_of(w, "one")),
    "undo_changes": lambda c, w, who: tool(c, who, "undo_changes", versions=f"{commit_of(w, 'two')}@{GARDEN}"),
    "undo_changes a delete": lambda c, w, who: tool(c, who, "undo_changes", versions=f"{commit_of(w, 'gone')}@{GARDEN}"),
    "upload_file": lambda c, w, who: tool(c, who, "upload_file", filename="a.txt", text="x", page=BEDS),
    "file_note": lambda c, w, who: note_filed(c, who),
    "rename_task_tag": lambda c, w, who: tool(c, who, "rename_task_tag", tag="seedy", new_tag="sown"),
    "create_task_list": lambda c, w, who: tool(c, who, "create_task_list", name="seeds", space="garden"),
}


@pytest.mark.parametrize("who", ["alice", "bob", "carol", "dana"])
@pytest.mark.parametrize("door", list(DOORS))
def test_every_door_writes_in_it_open_and_none_ended(wiki, lying, client, door, who):
    """Twins: each door changes the garden while it is open, as its owner,
    one who writes in it, an owner through a group and an admin named in
    it; the same, ended, changes nothing of it (its files, its history),
    whoever asks. The probes of tests/test_places.py's ended place mostly
    stop short of the closed space (a guide not read, a move not said yes
    to); these go as far as the open space lets them."""
    sign_in(client, who)
    folder = wiki / layout.space("garden")
    files = lambda: {p: p.read_bytes() for p in sorted(folder.rglob("*")) if p.is_file() and ".git" not in p.relative_to(folder).parts}
    before, head = files(), git(wiki, "rev-parse", "HEAD", space=GARDEN)
    answer = DOORS[door](client, wiki, who)
    touched = git(wiki, "log", "--format=%H", f"{head}..HEAD", space=GARDEN).split()
    changed = files() != before or touched != []
    assert changed != lying, answer if isinstance(answer, str) else (answer.status_code, body(answer)[:300])
