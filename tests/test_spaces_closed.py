"""A space closed (docs/spec/users.md, A space closed): Close keeps the
space with everything in it, and opens it to nobody, its members neither,
until an owner or an admin reopens it (the doors one by one:
tests/test_places.py's ended place). To who may reopen it, it is a row
under Closed on Spaces, its title and its name; to anyone else, its members
too, it is a name no space has.

The wiki is tests/test_spaces_own.py's: alice, bob and carol are editors,
dana an admin, vera a viewer; alice makes the garden with bob in it, writes
a page there and closes the space."""

import html
import re
import time
from io import BytesIO
from urllib.parse import urlencode

import pytest

from tests import layout
from tests import said as say
from tests.asked import AskedWiki, ask_all, check_asked
from tests.conftest import HOST, append_yes, confirm_of, make_space_repo, move_yes, notes_zip, sign_in, tick_fields, write_page
from tests.test_oauth import asking, register
from tests.test_spaces_own import USERS, body, garden, git, make, make_wiki, page, space_file, until, wiki, write_space  # noqa: F401

GARDEN = layout.space("garden")
BEDS = layout.space("garden", "beds")


def end(client):
    """alice closes the garden, saying yes to the question."""
    resp = client.post("/spaces/garden/end", headers=HOST)
    confirmed = re.search(r'name="confirmed" value="([^"]*)"', body(resp)).group(1)
    resp = client.post("/spaces/garden/end", data={"confirmed": confirmed}, headers=HOST)
    assert resp.status_code == 303 and resp.headers["Location"] == "/spaces?done=ended", body(resp)[:500]


def ended(client, wiki):
    """The garden with a page, beds, in two versions, then closed by alice."""
    garden(client, wiki)
    for text in ("# Beds\n\ntomatoes\n", "# Beds\n\ntomatoes, beans\n"):
        resp = client.post(f"/edit/{BEDS}", data={"content": text}, headers=HOST)
        assert resp.status_code in (302, 303), body(resp)[:300]
    end(client)
    assert until(lambda: "ended = yes" in space_file(wiki, "garden"))
    return git(wiki, "log", "-1", "--format=%H", space=GARDEN)


def ended_row(text, name="garden"):
    """A space's row under Closed on Spaces, "" where there is none."""
    ended = text.split('<h2 id="closed-spaces">', 1)
    if len(ended) < 2 or f'data-space="{name}"' not in ended[1]:
        return ""
    return ended[1].split(f'data-space="{name}"', 1)[1].split("</li>", 1)[0]


def plain(html):
    """Text without its tags, as it reads, its white space one space."""
    return " ".join(re.sub(r"<[^>]+>", "", say.signs(html)).split())


def test_spaces_lists_it_under_closed(client, wiki):
    """alice, who owns it and is no admin, and dana, an admin outside it,
    find it under Closed to reopen, by its title and name alone: none of its
    people, no link into it. bob, who wrote in it, and carol find it
    nowhere."""
    ended(client, wiki)
    for who in ("alice", "dana"):
        sign_in(client, who)
        text = page(client)
        row = ended_row(text)
        assert plain(row).endswith("[people] The garden Reopen… Delete for good…") and "href=" not in row and "bob" not in row, (who, plain(row))
        assert text.count('data-space="garden"') == 1, who
        assert re.findall(r'action="/spaces/garden/(\w+)"', text) == ["restore", "delete"], who     # no Manage…, no Leave…
    for who in ("bob", "carol"):
        sign_in(client, who)
        assert "garden" not in page(client).lower(), who


def test_nobody_reads_its_pages_or_its_past_until_it_is_reopened(client, wiki):
    """Its page, history, versions, Changes and Deleted Pages are shut to
    alice, bob and dana as to carol; its files and its history stay as they
    were, and reopened it is all there again for alice and bob."""
    last = ended(client, wiki)
    paths = (f"/page/{BEDS}", f"/history/{BEDS}", f"/revision/{BEDS}/{last}", f"/diff/{BEDS}/{last}")
    for who in ("alice", "bob", "dana", "carol"):
        sign_in(client, who)
        for path in paths:
            assert client.get(path, headers=HOST).status_code == 404, (who, path)
        for path in ("/page/_deleted", "/changes", "/changes?under=garden"):
            assert BEDS not in page(client, path), (who, path)
        assert "tomatoes" not in ask(client, who, "read_page", slug=BEDS) + ask(client, who, "history", slug=BEDS), who
    assert (wiki / f"{BEDS}.md").read_text() == "# Beds\n\ntomatoes, beans\n"
    assert git(wiki, "log", "-1", "--format=%H", space=GARDEN) == last
    sign_in(client, "alice")
    assert restore(client)[1].status_code == 303
    assert git(wiki, "log", "-1", "--format=%H", space=GARDEN) == last
    for who in ("alice", "bob"):
        sign_in(client, who)
        assert until(lambda: all(client.get(path, headers=HOST).status_code == 200 for path in paths)), who
        assert BEDS in page(client, "/changes?under=garden"), who


def test_a_page_deleted_before_is_restored_only_once_it_is_reopened(client, wiki):
    """A page in its Deleted Pages: its Restore is refused while the space
    is closed, to alice too as of no such page, with nothing written, and
    works once it is reopened. Of a space without pages, as an
    older version left one it ended, Reopen says where they are."""
    garden(client, wiki)
    assert client.post(f"/edit/{BEDS}", data={"content": "# Beds\n"}, headers=HOST).status_code in (302, 303)
    assert client.post(f"/delete/{BEDS}", headers=HOST).status_code in (302, 303)
    gone = git(wiki, "log", "-1", "--format=%H", space=GARDEN)
    end(client)
    head = git(wiki, "rev-parse", "HEAD", space=GARDEN)
    for who in ("alice", "bob", "carol"):
        sign_in(client, who)
        assert client.post(f"/restore-deleted/{BEDS}/{gone}", headers=HOST).status_code == 404, who
    assert git(wiki, "rev-parse", "HEAD", space=GARDEN) == head and not (wiki / f"{BEDS}.md").exists()
    sign_in(client, "alice")
    assert restore(client)[1].status_code == 303 and not (wiki / f"{BEDS}.md").exists()       # no page comes back by itself
    assert until(lambda: client.post(f"/restore-deleted/{BEDS}/{gone}", headers=HOST).status_code == 302)
    assert (wiki / f"{BEDS}.md").read_text() == "# Beds\n"
    write_space(wiki, "yard", "members = alice:owns\nended = yes\n")
    assert until(lambda: ended_row(page(client), "yard") != "")
    assert say.REOPEN_NO_PAGES in html.unescape(body(client.post("/spaces/yard/restore", headers=HOST)))


def test_its_files_are_served_to_no_one_until_it_is_reopened(client, wiki):
    """A file in the closed garden's uploads is answered to alice, bob and dana, in the browser and
    to their assistants, as a file that isn't there, and a page of alice's
    own that links it lists no file; Reopen serves it again."""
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


def test_nothing_else_lists_a_closed_space(client, wiki):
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
    """Its list stays as it stood: its owner, and an admin, are told it is
    closed; bob and carol are told of no such space."""
    ended(client, wiki)
    before = space_file(wiki, "garden")
    for who in ("alice", "dana", "bob", "carol"):
        sign_in(client, who)
        for path, data in (("/spaces/garden/members", {"members": "alice:owns", "was": ""}), ("/spaces/garden/title", {"title": "Yard"}),
                           ("/spaces/garden/end", {})):
            resp = client.post(path, data=data, headers=HOST)
            told = who in ("alice", "dana")
            assert resp.status_code == (403 if told else 404) and (say.space_ended("The garden") in body(resp)) == told, (who, path)
        assert client.post(f"/edit/{BEDS}", data={"content": "# X\n"}, headers=HOST).status_code == 404, who       # its page: not there, to all
    assert space_file(wiki, "garden") == before and (wiki / f"{BEDS}.md").read_text() == "# Beds\n\ntomatoes, beans\n"


def test_closes_question(client, wiki):
    """Close asks first, naming who loses sight of the space and Archive for
    who would keep it readable; a yes to it holds only for them. Nothing in
    it speaks of deleting or moving its pages."""
    garden(client, wiki)
    row = page(client).split('data-space="garden"', 1)[1].split("\n  </li>", 1)[0]
    form = row.split('action="/spaces/garden/end"', 1)[1].split("</form>", 1)[0]
    assert "Close…" in form and "<input" not in form and "<select" not in form
    asked = client.post("/spaces/garden/end", headers=HOST)
    assert asked.status_code == 200 and say.close_asks("The garden", "alice, bob") in html.unescape(body(asked))
    confirmed = re.search(r'name="confirmed" value="([^"]*)"', body(asked)).group(1)
    write_space(wiki, "garden", "title = The garden\nmembers = alice:owns, bob:writes, carol\n")
    again = lambda: client.post("/spaces/garden/end", data={"confirmed": confirmed}, headers=HOST)
    resp = again()
    assert resp.status_code == 200 and say.close_asks("The garden", "alice, bob, carol") in html.unescape(body(resp))
    assert "ended" not in space_file(wiki, "garden")


def restore(client, name="garden"):
    """POST Restore the space; where it asks, again with the yes. Both responses."""
    asked = client.post(f"/spaces/{name}/restore", headers=HOST)
    m = re.search(r'name="confirmed" value="([^"]*)"', body(asked))
    if asked.status_code != 200 or not m:
        return asked, asked
    return asked, client.post(f"/spaces/{name}/restore", data={"confirmed": m.group(1)}, headers=HOST)


def test_its_owner_reopens_it_asked_first(client, wiki):
    """Reopen asks first: who will see it again, and that connections don't
    get it back; Yes brings it back as it was, listed and written in."""
    ended(client, wiki)
    resp = client.post("/spaces/garden/restore", headers=HOST)
    assert resp.status_code == 200 and say.restore_asks("The garden", "alice, bob") in html.unescape(body(resp))
    assert say.REOPEN_NO_PAGES not in html.unescape(body(resp))
    assert "ended = yes" in space_file(wiki, "garden")
    resp = client.post("/spaces/garden/restore", data={"confirmed": "nope"}, headers=HOST)
    assert resp.status_code == 200 and "ended = yes" in space_file(wiki, "garden")      # a yes to another question
    asked, resp = restore(client)
    assert resp.status_code == 303 and resp.headers["Location"] == "/spaces?done=restored&space=garden"
    assert "ended" not in space_file(wiki, "garden") and "bob:writes, alice:owns" in space_file(wiki, "garden")
    assert "Reopened The garden: its members see it again." in page(client, resp.headers["Location"])
    assert until(lambda: ended_row(page(client)) == "" and 'action="/spaces/garden/members"' in page(client))
    sign_in(client, "bob")
    assert client.post(f"/edit/{BEDS}", data={"content": "# Beds\n\npeas\n"}, headers=HOST).status_code in (302, 303)
    assert (wiki / f"{BEDS}.md").read_text() == "# Beds\n\npeas\n"


def test_who_reopens_it(client, wiki):
    """bob, who wrote in it, and carol are told of no such space; dana, an
    admin outside it, reopens it without a word of its pages; vera, a viewer
    who owns a space, changes nothing; carol reopens one her group owns."""
    ended(client, wiki)
    for who in ("bob", "carol"):
        sign_in(client, who)
        resp = client.post("/spaces/garden/restore", headers=HOST)
        assert resp.status_code == 404 and "garden" not in body(resp).lower(), who
    sign_in(client, "dana")
    asked, resp = restore(client)
    assert "beds" not in body(asked).lower() and "tomatoes" not in body(asked)
    assert resp.status_code == 303 and "ended" not in space_file(wiki, "garden")
    write_space(wiki, "yard", "members = vera:owns, bob:writes\nended = yes\n")
    sign_in(client, "vera")
    assert ended_row(page(client), "yard") == ""
    resp = client.post("/spaces/yard/restore", headers=HOST)
    assert resp.status_code in (403, 404) and "ended = yes" in space_file(wiki, "yard")
    write_space(wiki, "shed", "members = @dev:owns\nended = yes\n")
    sign_in(client, "carol")
    assert until(lambda: ended_row(page(client), "shed") != "")
    assert restore(client, "shed")[1].status_code == 303 and "ended" not in space_file(wiki, "shed")


def ask(client, who, tool, **args):
    """A tool's answer to who's assistant: all of its text."""
    resp = client.post("/mcp", headers={**HOST, "Authorization": f"Bearer {USERS[who][1]}"}, json={
        "jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": tool, "arguments": args}})
    return "".join(c.get("text", "") for c in resp.get_json()["result"]["content"])


def twins(client, git_wiki, sha):
    """The answers to who may not reopen the garden, closed, beside those to the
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
                ("POST", f"/spaces/{name}/restore", {"confirmed": "x"}), ("POST", f"/spaces/{name}/members", {"members": "bob:owns", "was": ""}),
                ("POST", f"/spaces/{name}/title", {"title": "Mine"}), ("POST", f"/spaces/{name}/leave", {}),
                ("POST", f"/spaces/{name}/end", {}), ("POST", f"/spaces/{name}/end", {"confirmed": "x"})):
            resp = client.open(path, method=method, data=data, headers=HOST)
            text = re.sub(r"\b[0-9a-f]{32}\b", "…", resp.get_data(as_text=True))
            out.append((path, resp.status_code, resp.headers.get("Location", ""), text))
        return out
    return answer("garden"), [tuple(v.replace("nothere", "garden") if isinstance(v, str) else v for v in a) for a in answer("nothere")]


def test_to_who_may_not_reopen_it_it_is_no_space(client, wiki):
    """carol, never in it, and bob, who wrote in it until it was closed, are
    answered of the garden as of nothere, by every route and tool that reads
    or changes it or its past; making a space of its name is "taken"."""
    garden(client, wiki)
    resp = client.post(f"/edit/{BEDS}", data={"content": "# Beds\n\ntomatoes\n"}, headers=HOST)
    assert resp.status_code in (302, 303)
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
    and puts no task there, in the browser (told it is closed) or through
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


def test_its_lists_close_with_it_and_come_back_with_reopen(client, wiki):
    """A space with a list closes: the question names the
    list and its open tasks; the task folder stays as it was; then no one,
    alice its owner and bob its assignee neither, sees the task in the
    task app, its pin, an embed on a main-space page, search or MCP;
    Reopen names the list coming back and brings the task back by its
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
    resp = client.post("/spaces/garden/end", headers=HOST)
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


def test_its_tasks_in_no_list_close_with_it_counted_and_come_back_with_reopen(client, wiki):
    """Tasks in no list (written by hand) close with the space as its list
    does: the question counts them beside the list, a yes to it asks again
    once another one is there, the file stays as it was, nobody sees them
    while it is closed, and Reopen counts them coming back."""
    garden(client, wiki)
    resp = client.post("/api/tasks/lists", json={"name": "chores", "for": "group:garden"}, headers=HOST)
    assert resp.status_code in (200, 201), body(resp)[:300]
    resp = client.post("/api/tasks", json={"title": "Rake", "list": "garden/chores"}, headers=HOST)
    assert resp.status_code == 201, body(resp)[:300]
    loose = wiki / layout.tasks(layout.space("garden"), "tasks.json")
    loose.write_text('[{"id": "s1", "title": "Water the zebrawombat"}]')
    assert until(lambda: "zebrawombat" in body(client.get("/api/tasks", headers=HOST)))
    one = say.end_lists_close("#chores and 1 task in no list", "2 open tasks")
    assert until(lambda: one in html.unescape(body(client.post("/spaces/garden/end", headers=HOST))))
    asked = client.post("/spaces/garden/end", headers=HOST)
    confirmed = re.search(r'name="confirmed" value="([^"]*)"', body(asked)).group(1)
    loose.write_text('[{"id": "s1", "title": "Water the zebrawombat"}, {"id": "s2", "title": "Weed"}]')
    two = say.end_lists_close("#chores and 2 tasks in no list", "3 open tasks")
    assert until(lambda: two in html.unescape(body(client.post("/spaces/garden/end", headers=HOST))))
    resp = client.post("/spaces/garden/end", data={"confirmed": confirmed}, headers=HOST)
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


def lay(client, wiki, ended):
    """The garden with pages lying in it, as pages put there by hand
    would (beds in two versions, old deleted, loose not yet committed):
    open, or the same ended. alice and bob are named in it, carol owns it
    through dev, and dana, an admin, writes in it. The server
    starts again on what lies there: the space's file is taken up at once."""
    client.live.stop()
    write_page(wiki, layout.page(layout.MAIN, "plans"), "# Plans\n")
    git(wiki, "add", "-A")
    git(wiki, "commit", "-q", "-m", "Plans")
    space = wiki / layout.member_list("garden")
    space.parent.mkdir(parents=True, exist_ok=True)
    space.write_text("members = alice:owns, bob:writes, @dev:owns, dana:writes\n" + ("ended = yes\n" if ended else ""))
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


def gardens(wiki):
    """What the garden holds: its files, and its last commit."""
    folder = wiki / GARDEN
    files = {p.relative_to(folder).as_posix(): p.read_bytes() for p in sorted(folder.rglob("*"))
             if p.is_file() and ".git" not in p.relative_to(folder).parts}
    return {**files, "HEAD": git(wiki, "rev-parse", "HEAD", space=GARDEN)}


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
    "checkbox": lambda c, w, who: c.post(f"/api/toggle-checkbox/{BEDS}", data=tick_fields("- [ ] weed"), headers=HOST),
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


WHO = ["alice", "bob", "carol", "dana"]     # its owner, one who writes in it, an owner through a group, an admin named in it


def told(answer):
    return answer if isinstance(answer, str) else (answer.status_code, body(answer)[:300])


@pytest.mark.parametrize("who", WHO)
@pytest.mark.parametrize("door", list(DOORS))
def test_every_door_writes_in_it_open(wiki, client, door, who):
    """Each door changes the garden while it is open, whoever of WHO asks:
    the twin of the test below, which ends it."""
    lay(client, wiki, ended=False)
    sign_in(client, who)
    before = gardens(wiki)
    answer = DOORS[door](client, wiki, who)
    assert gardens(wiki) != before, told(answer)


class EndedGarden(AskedWiki):
    """The garden lying there ended, its doors asked by who."""

    def __init__(self, who, client, path, monkeypatch):
        wiki = make_wiki(path, monkeypatch)
        lay(client, wiki, ended=True)
        super().__init__(sign_in(client, who), wiki)

    def kept(self):
        return gardens(self.wiki)

    def check_targets(self):
        """What the doors aim at lies there, the space ended still, and who
        asks is still signed in."""
        assert "ended = yes" in space_file(self.wiki, "garden") and (self.wiki / f"{BEDS}.md").read_text() == BEDS_TEXT
        assert all(commit_of(self.wiki, message) for message in ("one", "two", "gone"))
        assert f"{LOOSE}.md".rsplit("/", 1)[1] in git(self.wiki, "ls-files", "--others", space=GARDEN)
        assert self.open("GET", "/spaces", {}).status_code == 200


@pytest.mark.parametrize("who", WHO)
def test_no_door_writes_in_it_ended(tmp_path, who):
    """The same doors, asked of the garden ended (ask_all), change nothing
    of it (its files, its history), whoever asks. The probes of
    tests/test_places.py's ended place mostly stop short of the closed
    space (a guide not read, a move not said yes to); these go as far as
    the open space lets them."""
    def changes_nothing(at, door):
        answer = DOORS[door](at.as_signed_in(), at.wiki, who)
        if not isinstance(answer, str):
            check_asked(answer)
        at.check_unchanged(told(answer))
    ask_all([(f"{door}-{who}", (door,)) for door in DOORS], lambda *at: EndedGarden(who, *at), tmp_path, changes_nothing)


def closed_for_good(client, wiki):
    """The garden with a page, beds, in two versions and an upload, its files
    then gone and its file saying ended = private; the page's last version."""
    garden(client, wiki)
    for text in ("# Beds\n\ntomatoes\n", "# Beds\n\nRaised, cedar-lined.\n"):
        assert client.post(f"/edit/{BEDS}", data={"content": text}, headers=HOST).status_code in (302, 303)
    assert client.post("/api/upload", data={"file": (BytesIO(b"\x89PNG\r\n\x1a\nseed"), "seedling.png"), "page": BEDS}, headers=HOST).status_code == 200
    sha = git(wiki, "log", "-1", "--format=%H", "--", "beds.md", space=GARDEN)
    git(wiki, "rm", "-rqf", ".", space=GARDEN)
    git(wiki, "commit", "-q", "-m", "Gone", space=GARDEN)
    write_space(wiki, "garden", space_file(wiki, "garden") + "ended = private\n")
    return sha


def test_a_space_closed_for_good_is_never_reopened(client, wiki):
    """A space whose file says ended = private: neither dana, an admin, nor
    alice, its owner, reopens it, nor does dana add bob to its list; each is
    refused with why, the Spaces page shows it closed for good without
    Reopen, and after each try bob finds nothing of its pages' past by any
    door: Deleted Pages, History, Changes, search, and his assistant's
    restore_page, undo_changes and history; nor does alice, who is told of
    the space alone. A page of it is not there to her, and a change of its
    list is refused without the word to reopen it first."""
    sha = closed_for_good(client, wiki)
    title = re.search(r"title = (.*)", space_file(wiki, "garden"))[1]
    before = space_file(wiki, "garden")

    def finds_nothing(who):
        sign_in(client, who)
        texts = [page(client, path) for path in (
            "/page/_deleted", f"/changes?under={GARDEN}", "/changes", f"/history/{BEDS}", f"/revision/{BEDS}/{sha}", "/search?q=Raised", "/spaces")]
        texts += [ask(client, who, "history"), ask(client, who, "undo_changes", versions=sha), ask(client, who, "search_wiki", query="Raised")]
        for i, text in enumerate(texts):
            assert "cedar" not in text and BEDS not in text and "seedling" not in text and (who == "alice" or title not in text), (who, i)
        for tool_name, args in (("restore_page", {"version": sha[:7]}), ("history", {})):
            mine, none = (ask(client, who, tool_name, slug=layout.space(n, "beds"), **args) for n in ("garden", "nothere"))
            assert mine.replace("garden", "nothere") == none, tool_name
        assert space_file(wiki, "garden") == before

    sign_in(client, "alice")
    assert until(lambda: "closed for good" in ended_row(page(client)))
    finds_nothing("bob")
    finds_nothing("alice")
    for who in ("dana", "alice"):
        sign_in(client, who)
        row = ended_row(page(client))
        assert "closed for good" in row and "<a " not in row and "/restore" not in row and "alice" not in row, (who, row)
        resp = client.post("/spaces/garden/restore", headers=HOST)
        assert resp.status_code in (403, 409) and say.space_made_private(title) in body(resp), (who, body(resp)[:300])
        assert 'name="confirmed"' not in body(resp), who
        finds_nothing("bob")
    sign_in(client, "dana")
    resp = client.post("/spaces/garden/members", data={"members": "alice:owns, bob:writes", "was": ""}, headers=HOST)
    assert resp.status_code in (403, 404, 409), body(resp)[:300]
    finds_nothing("bob")
    sign_in(client, "alice")
    resp = client.post(f"/edit/{BEDS}", data={"content": "# Beds\n\nAgain.\n"}, headers=HOST)
    assert resp.status_code == 404, body(resp)[:300]  # nobody reads it, its owner neither: as in any closed space
    assert client.get(f"/page/{BEDS}", headers=HOST).status_code == 404
    resp = client.post("/spaces/garden/members", data={"members": "alice:owns, bob:writes", "was": ""}, headers=HOST)
    assert say.space_made_private(title) in body(resp) and "Reopen it first" not in body(resp), body(resp)[:300]
    assert space_file(wiki, "garden") == before
