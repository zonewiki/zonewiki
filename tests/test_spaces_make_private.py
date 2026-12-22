"""Make private on a made space (docs/spec/spaces.md, Making a space
private): offered under Manage… to its owners, done while the space's
member list is one entry, the asker by name, owning; asked first, it moves the space's pages
into the asker's Private as the private space of the same name, links
following, and its task lists, and ends the made space, its name still
taken. Anyone else not in it finds no such space; a second entry or tasks
in no list refuse it, offered all the same so the refusal says why, and
sharing mode offers none. And a new page from a link on a
page of a private space is offered in that space's folder.

The wiki of test_spaces_own.py: alice, bob and carol are editors, dana an
admin, vera a viewer."""

import re
import time

from tests import layout
from tests.conftest import HOST, make_space_repo, write_page
from tests.test_spaces_own import body, sign_in, until, wiki  # noqa: F401  (wiki: the fixture)
from tests.test_spaces_own import git
from tests import said as say

TITLE = "Toadflax Shed"   # the space's title: in no answer to anyone else


def shed(wiki, members="alice:owns", lists=False):
    """The made space shed, its file listing members, with the pages beds
    and plan (which links to beds), and alice's notes linking to beds."""
    (wiki / ".zone/spaces").mkdir(parents=True, exist_ok=True)
    (wiki / layout.member_list("shed")).write_text(f"title = {TITLE}\nmembers = {members}\n")
    (wiki / layout.space("shed")).mkdir(parents=True)
    (wiki / layout.space("shed", "beds.md")).write_text("# Beds\n\nRaised.\n")
    (wiki / layout.space("shed", "plan.md")).write_text("# Plan\n\n[[beds]]\n")
    if lists:
        (wiki / layout.tasks(layout.space("shed"))).mkdir()
        (wiki / layout.lists_file(layout.space("shed"))).write_text('{\n  "lists": [\n    {"name": "todo"}\n  ]\n}\n')
    make_space_repo(wiki, layout.space("shed"))     # its files the first commit, as a space started with them has it
    write_page(wiki, layout.page(layout.own("alice"), "notes"), "# Notes\n\n[[/shed/beds]]\n")
    git(wiki, "add", "-A", space=layout.own("alice"))
    git(wiki, "commit", "-q", "-m", "The shed", space=layout.own("alice"))
    time.sleep(1.2)                                 # the repository list is looked at again at most once a second


def make_private(client, name="shed", confirmed=""):
    return client.post(f"/spaces/{name}/make-private", data={"confirmed": confirmed}, headers=HOST)


def test_make_private_moves_the_pages_into_private_with_links_working(client, wiki):
    shed(wiki)
    sign_in(client, "alice")
    assert 'action="/spaces/shed/make-private"' in body(client.get("/spaces", headers=HOST))
    asked = make_private(client)
    text = body(asked)
    assert asked.status_code == 200 and f"Make {TITLE} private?" in text and layout.private("alice", "shed") in text
    yes = re.search(r'name="confirmed" value="([0-9a-f]+)"', text)[1]
    assert (wiki / layout.space("shed", "beds.md")).exists(), "moved before the yes"
    done = make_private(client, confirmed=yes)
    assert done.status_code == 303 and done.headers["Location"] == "/spaces?done=private-made&private=shed"
    assert until(lambda: f"Made the private space {TITLE}." in body(client.get(done.headers["Location"], headers=HOST)))
    assert (wiki / layout.private_space_file("alice", "shed")).read_text() == f"title = {TITLE}\n"
    assert "ended = private" in (wiki / layout.member_list("shed")).read_text()
    page = body(client.get(f"/page/{layout.private("alice", "shed", "plan")}", headers=HOST))
    assert f'href="/page/{layout.private("alice", "shed", "beds")}"' in page and "wikilink-missing" not in page
    notes = body(client.get(f"/page/{layout.own("alice", "notes")}", headers=HOST))
    assert f'href="/page/{layout.private("alice", "shed", "beds")}"' in notes
    assert "Raised." in body(client.get(f"/page/{layout.private("alice", "shed", "beds")}", headers=HOST))
    assert TITLE in body(client.get("/private/shed", headers=HOST)) or client.get("/private/shed", headers=HOST).status_code == 302
    # Its name stays taken: a made space of it is refused.
    again = client.post("/spaces", data={"for": "others", "name": "shed", "members": ""}, headers=HOST)
    assert again.status_code == 409 and "taken" in body(again)
    sign_in(client, "bob")
    assert client.get(f"/page/{layout.private("alice", "shed", "beds")}", headers=HOST).status_code == 404
    assert TITLE not in body(client.get("/spaces", headers=HOST))


def test_make_private_asks_naming_the_lists_and_carries_them(client, wiki):
    shed(wiki, lists=True)
    (wiki / layout.tasks_file(layout.space("shed"))).write_text(
        '[{"id": "s1", "title": "Dig the bed", "list": "todo", "assignee": "bob", "followers": ["bob", "carol"]}]')
    sign_in(client, "alice")
    text = body(make_private(client))
    assert "Its task lists #todo go along: 1 task, each with its comments and history." in text
    assert "No one is assigned to them or follows them there." in text
    yes = re.search(r'name="confirmed" value="([0-9a-f]+)"', text)[1]
    assert make_private(client, confirmed=yes).status_code == 303
    moved = "".join(f.read_text() for f in (wiki / layout.tasks(layout.private("alice", "shed"))).rglob("*.json"))
    assert "Dig the bed" in moved and "bob" not in moved and "carol" not in moved
    assert "ended = private" in (wiki / layout.member_list("shed")).read_text()
    assert until(lambda: "Dig the bed" in body(client.get("/api/tasks", headers=HOST)))
    sign_in(client, "bob")
    assert "Dig the bed" not in body(client.get("/api/tasks", headers=HOST))


def test_make_private_again_finishes_one_that_stopped(client, wiki):
    """Stopped after the private space's file was written (staged on disk:
    the pages and the file in alice's Private, the list still the made
    space's), Make private again asks anew, saying so, and finishes it."""
    shed(wiki, lists=True)
    (wiki / layout.tasks_file(layout.space("shed"))).write_text('[{"id": "s1", "title": "Dig the bed", "list": "todo"}]')
    (wiki / layout.private("alice", "shed")).mkdir(parents=True)
    for page in ("beds.md", "plan.md"):
        (wiki / layout.space("shed") / page).rename(wiki / layout.private("alice", "shed") / page)
    (wiki / layout.private_space_file("alice")).mkdir(parents=True, exist_ok=True)
    (wiki / layout.private_space_file("alice", "shed")).write_text(f"title = {TITLE}\n")
    make_space_repo(wiki, layout.private("alice", "shed"))
    git(wiki, "add", "-A", space=layout.space("shed"))
    git(wiki, "commit", "-q", "-m", "Stopped", space=layout.space("shed"))
    time.sleep(1.2)
    sign_in(client, "alice")
    assert until(lambda: f"your private space {TITLE} is in your Private already" in body(make_private(client)))
    text = body(make_private(client))
    assert "Its task lists #todo go into it: 1 task" in text
    yes = re.search(r'name="confirmed" value="([0-9a-f]+)"', text)[1]
    assert make_private(client, confirmed=yes).status_code == 303
    assert "Dig the bed" in "".join(f.read_text() for f in (wiki / layout.tasks(layout.private("alice", "shed"))).rglob("*.json"))
    assert "ended = private" in (wiki / layout.member_list("shed")).read_text()
    assert (wiki / layout.private("alice", "shed", "beds.md")).read_text() == "# Beds\n\nRaised.\n"


def test_anyone_else_finds_no_such_space(client, wiki):
    shed(wiki)
    for who in ("bob", "dana"):
        sign_in(client, who)
        assert 'make-private' not in body(client.get("/spaces", headers=HOST)), who
        theirs, none = make_private(client), make_private(client, "nospace")
        assert (theirs.status_code, body(theirs).replace("shed", "nospace")) == (none.status_code, body(none)) and none.status_code == 404, who
    assert (wiki / layout.space("shed", "beds.md")).exists() and "ended" not in (wiki / layout.member_list("shed")).read_text()


def test_a_second_entry_or_tasks_in_no_list_are_offered_and_refused_and_sharing_mode_offers_none(client, wiki):
    """Make private is offered to an owner while the server refuses it, so
    the refusal says what is in the way: a second entry, a private space
    of the name, tasks in no list; never to who doesn't own it."""
    shed(wiki, members="alice:owns, bob:reads")
    sign_in(client, "alice")
    assert 'action="/spaces/shed/make-private"' in body(client.get("/spaces", headers=HOST))
    refused = make_private(client)
    assert refused.status_code == 409 and say.make_private_not_alone(TITLE, "alice") in body(refused)
    sign_in(client, "bob")
    assert 'make-private' not in body(client.get("/spaces", headers=HOST))
    sign_in(client, "alice")
    (wiki / layout.member_list("shed")).write_text(f"title = {TITLE}\nmembers = alice:owns\n")
    (wiki / layout.private_space_file("alice")).mkdir(parents=True)
    (wiki / layout.private_space_file("alice", "shed")).write_text("title = Mine\n")
    assert until(lambda: say.make_private_space_there("shed", TITLE) in body(make_private(client)))
    assert 'action="/spaces/shed/make-private"' in body(client.get("/spaces", headers=HOST))
    (wiki / layout.private_space_file("alice", "shed")).unlink()
    (wiki / layout.tasks(layout.space("shed"))).mkdir()
    (wiki / layout.tasks_file(layout.space("shed"))).write_text('[{"id": "s9", "title": "lost"}]')
    assert until(lambda: "1 task in no list" in body(make_private(client)))
    assert 'action="/spaces/shed/make-private"' in body(client.get("/spaces", headers=HOST))
    client.set_cookie("zone-sharing", "1")
    (wiki / layout.tasks_file(layout.space("shed"))).unlink()
    (wiki / layout.tasks(layout.space("shed"))).rmdir()
    assert 'make-private' not in body(client.get("/spaces", headers=HOST))
    assert make_private(client).status_code == 404
    assert (wiki / layout.space("shed", "beds.md")).exists() and not (wiki / layout.private("alice", "shed")).exists()


def test_a_new_page_from_a_private_space_is_offered_in_it(client, wiki):
    """A link on a private space's page to a page not there: a bare one
    makes it in that space, and one from the top to a shared page is marked,
    its editor naming that space's page, not one of Private, to link to."""
    sign_in(client, "alice")
    client.post("/spaces", data={"for": "me", "name": "journal"}, headers=HOST)
    assert until((wiki / layout.private_space_file("alice", "journal")).exists)
    day, garden = layout.private("alice", "journal", "day"), layout.private("alice", "journal", "garden")
    write_page(wiki, day, "# Day\n\n[[garden]] [[/main/garden|shared]]\n")
    assert until(lambda: "from=private:journal" in body(client.get(f"/page/{day}", headers=HOST)))
    page = body(client.get(f"/page/{day}", headers=HOST))
    assert re.search(rf'<a href="/page/{garden}\?on=[^"]*" class="wikilink wikilink-missing">garden</a>', page)
    assert '<a href="/page/main/garden?from=private:journal" class="wikilink wikilink-missing wikilink-shared-new"' in page
    edit = body(client.get("/edit/main/garden?from=private:journal", headers=HOST))
    assert 'id="shared-new-banner"' in edit and f"<code>[[/{garden}]]</code>" in edit
    assert client.post(f"/edit/{garden}", data={"content": "# Garden\n"}, headers=HOST).status_code == 302
    assert (wiki / f"{garden}.md").exists() and not (wiki / "main/garden.md").exists()


def test_a_space_made_private_is_never_restored_and_its_past_stays_hers(client, wiki):
    """alice makes the shed private after a second version of beds and an
    upload; its file says ended = private. Neither dana, an admin, nor alice
    restores it, nor does dana add bob to its list: each is refused with
    why, the Spaces page shows it ended without Restore, and after each try
    bob finds nothing of its pages' past by any door: Deleted Pages,
    History, Changes, search, and his assistant's restore_page,
    undo_changes and history."""
    from tests.test_spaces_ended import ask, ended_row
    shed(wiki)
    (wiki / layout.uploads(layout.space("shed"))).mkdir()
    (wiki / layout.uploads(layout.space("shed"), "seedling.png")).write_bytes(b"\x89PNG\r\n\x1a\nseedling")
    git(wiki, "add", "-A", space=layout.space("shed"))
    git(wiki, "commit", "-q", "-m", "A seedling", space=layout.space("shed"))
    sign_in(client, "alice")
    resp = client.post(f"/edit/{layout.space("shed", "beds")}", data={"content": "# Beds\n\nRaised, cedar-lined.\n\n![](_assets/seedling.png)\n"}, headers=HOST)
    assert resp.status_code in (302, 303), body(resp)[:300]
    edit = git(wiki, "log", "-1", "--format=%H", space=layout.space("shed"))
    yes = re.search(r'name="confirmed" value="([0-9a-f]+)"', body(make_private(client)))[1]
    assert make_private(client, confirmed=yes).status_code == 303
    assert until(lambda: "ended = private" in (wiki / layout.member_list("shed")).read_text())
    before = (wiki / layout.member_list("shed")).read_text()

    def bob_finds_nothing():
        sign_in(client, "bob")
        texts = [body(client.get(path, headers=HOST)) for path in (
            "/page/_deleted", f"/changes?under={layout.space("shed")}", "/changes", f"/history/{layout.space("shed", "beds")}",
            f"/revision/{layout.space("shed", "beds")}/{edit}", "/search?q=Raised", "/spaces")]
        texts += [ask(client, "bob", "history"),
                  ask(client, "bob", "undo_changes", versions=edit), ask(client, "bob", "search_wiki", query="Raised")]
        for i, text in enumerate(texts):
            assert "cedar" not in text and layout.space("shed", "beds") not in text and "seedling" not in text and TITLE not in text, i
        for tool, args in (("restore_page", {"version": edit[:7]}), ("history", {})):
            mine, none = (ask(client, "bob", tool, slug=layout.space(n, "beds"), **args) for n in ("shed", "nothere"))
            assert mine.replace("shed", "nothere") == none, tool
        assert (wiki / layout.member_list("shed")).read_text() == before

    bob_finds_nothing()
    for who in ("dana", "alice"):
        sign_in(client, who)
        page = body(client.get("/spaces", headers=HOST))
        row = ended_row(page, "shed")
        assert row and 'action="/spaces/shed/restore"' not in row, who
        assert "closed for good by its owner: it can't be restored" in row and "private" not in row.lower(), (who, row)
        assert "restores it, but not one closed for good;" in page, who
        resp = client.post("/spaces/shed/restore", headers=HOST)
        assert resp.status_code in (403, 409) and say.space_made_private(TITLE) in body(resp), (who, body(resp)[:300])
        assert "private" not in say.space_made_private(TITLE) and 'name="confirmed"' not in body(resp), who
        bob_finds_nothing()
    sign_in(client, "dana")
    resp = client.post("/spaces/shed/members", data={"members": "alice:owns, bob:writes"}, headers=HOST)
    assert resp.status_code in (403, 404, 409), body(resp)[:300]
    bob_finds_nothing()


def test_a_write_to_a_space_made_private_offers_no_restore(client, wiki):
    """A write in the shed alice made private is refused saying its owner
    closed it for good and it can't be restored, never "Restore the space
    first"."""
    shed(wiki)
    sign_in(client, "alice")
    yes = re.search(r'name="confirmed" value="([0-9a-f]+)"', body(make_private(client)))[1]
    assert make_private(client, confirmed=yes).status_code == 303
    assert until(lambda: "ended = private" in (wiki / layout.member_list("shed")).read_text())
    resp = client.post(f"/edit/{layout.space("shed", "beds")}", data={"content": "# Beds\n\nAgain.\n"}, headers=HOST)
    text = body(resp)
    assert resp.status_code == 403 and say.space_made_private(TITLE) in text, text[:300]
    assert "Restore the space first" not in text


def test_remove_asked_by_one_alone_says_a_restore_shows_the_past(client, wiki):
    """Remove of the shed, alice alone in it, asks saying that an admin's
    later restore with members added shows them its pages' past, and names
    Make private, offered to her, but not in sharing mode, which offers
    none; with bob in it too, it says neither."""
    shed(wiki)
    sign_in(client, "alice")
    text = body(client.post("/spaces/shed/end", data={"pages": "delete"}, headers=HOST))
    assert f"Remove {TITLE} and delete its 2 pages?" in text and say.END_ALONE_MAKE_PRIVATE in text, text[:600]
    client.set_cookie("zone-sharing", "1")  # sharing mode offers no Make private: the question names none
    text = body(client.post("/spaces/shed/end", data={"pages": "delete"}, headers=HOST))
    assert say.END_ALONE in text and "Make private" not in text, text[:600]
    client.delete_cookie("zone-sharing")
    (wiki / layout.member_list("shed")).write_text(f"title = {TITLE}\nmembers = alice:owns, bob:writes\n")

    def asked_without():
        text = body(client.post("/spaces/shed/end", data={"pages": "delete"}, headers=HOST))
        return f"Remove {TITLE} and delete its 2 pages?" in text and "alice, bob" in text and "pages' past" not in text
    assert until(asked_without)
