"""Private spaces made and managed on Spaces (docs/spec/spaces.md, Making a
private space, A private space removed, Where private spaces appear):
Only me on Make a space makes a private space of the asker's, its file
.zone/spaces/~<user>/<name> alone, the members field not read; its home is
made at the first visit; Spaces lists it under Only you with Manage…: its
title, Remove, which takes the file away and leaves its pages a folder of
Private. Its name is checked against the asker's own private spaces alone,
so two users each have a journal and nothing said tells of another's.
And a new page from a link on a page of a private space is offered in that
space's folder.

The wiki of test_spaces_own.py: alice, bob and carol are editors, dana an
admin, vera a viewer."""

import re

from tests import layout
from tests.conftest import HOST, write_page
from tests.test_spaces_own import sign_in, until, wiki  # noqa: F401  (wiki: the fixture)

TITLE = "Quillwort"   # alice's journal's title: in no answer to anyone else


def make(client, name, title="", members=""):
    return client.post("/spaces", data={"for": "me", "name": name, "title": title, "members": members}, headers=HOST)


def body(resp):
    return resp.data.decode()


def test_only_me_makes_a_private_space_whose_home_says_it_is_hers_alone(client, wiki):
    sign_in(client, "alice")
    form = body(client.get("/spaces", headers=HOST))
    assert re.search(r'<input type="radio" name="for" value="me"> Only me', form), "Only me"
    assert re.search(r'<input type="radio" name="for" value="others" checked> With others', form), "With others, chosen"
    assert 'name="members"' in form
    resp = make(client, "journal", TITLE, members="bob:owns")
    assert resp.status_code == 303 and resp.headers["Location"] == "/private/journal?made"
    assert (wiki / layout.member_list("~alice/journal")).read_text() == f"title = {TITLE}\n", "the members not read"
    assert not (wiki / ".zone/spaces.log").exists() or "journal" not in (wiki / ".zone/spaces.log").read_text()
    assert until(lambda: client.get("/private/journal?made", headers=HOST).headers.get("Location") == f"/page/{layout.private('alice', 'journal', 'index')}")
    page = body(client.get(f"/page/{layout.private('alice', 'journal', 'index')}", headers=HOST))
    assert TITLE in page and "seen by you alone" in page
    sign_in(client, "bob")
    assert client.get(f"/page/{layout.private('alice', 'journal', 'index')}", headers=HOST).status_code == 404
    assert client.get("/private/journal", headers=HOST).status_code == 404, "bob has no journal"


def test_a_name_is_checked_against_ones_own_private_spaces_alone(client, wiki):
    sign_in(client, "alice")
    assert make(client, "journal", TITLE).status_code == 303
    again = make(client, "journal")
    assert again.status_code == 409 and "You have a private space journal." in body(again)
    for name in ("private", "main", "everyone", "admins", "index", "home"):
        assert make(client, name).status_code == 400, name
    assert make(client, "dev").status_code == 303, "a made space's name"
    sign_in(client, "bob")
    theirs, fresh = make(client, "journal"), make(client, "papers")
    assert (theirs.status_code, theirs.headers["Location"].replace("journal", "papers")) == (fresh.status_code, fresh.headers["Location"])
    assert (wiki / layout.member_list("~bob/journal")).read_text() == "title = journal\n"
    assert TITLE not in body(client.get("/spaces", headers=HOST))


def test_only_you_lists_them_with_manage_and_an_admin_sees_none(client, wiki):
    sign_in(client, "alice")
    make(client, "journal", TITLE)
    assert until(lambda: TITLE in body(client.get("/spaces", headers=HOST)))
    page = body(client.get("/spaces", headers=HOST))
    assert 'id="private-spaces">Only you<' in page
    assert re.search(r'data-private-space="journal">\s*<span class="group-name">🔒 <a href="/private/journal">' + TITLE, page)
    assert 'action="/spaces/private/journal/title"' in page and 'action="/spaces/private/journal/remove"' in page
    sign_in(client, "dana")
    admin = client.get("/spaces", headers=HOST).data
    assert b"journal" not in admin and TITLE.encode() not in admin and b'id="private-spaces"' not in admin


def test_title_and_remove_are_hers_alone_and_remove_keeps_the_pages(client, wiki):
    sign_in(client, "alice")
    make(client, "journal", TITLE)
    until(lambda: TITLE in body(client.get("/spaces", headers=HOST)))
    # Her page, written in the space once it is made (a folder written before is in no repository).
    day = layout.private("alice", "journal", "day")
    assert client.post(f"/api/save/{day}", data={"content": "# Day\n\nWrote it down.\n"}, headers=HOST).status_code == 200
    sign_in(client, "bob")
    for action, data in (("title", {"title": "Bob's"}), ("remove", {})):
        hers = client.post(f"/spaces/private/journal/{action}", data=data, headers=HOST)
        none = client.post(f"/spaces/private/notebook/{action}", data=data, headers=HOST)
        assert (hers.status_code, body(hers)) == (none.status_code, body(none)) and hers.status_code == 404
    sign_in(client, "alice")
    resp = client.post("/spaces/private/journal/title", data={"title": "Diary"}, headers=HOST)
    assert resp.status_code == 303 and resp.headers["Location"] == "/spaces?done=private-title&private=journal"
    assert until(lambda: "The private space is called Diary now." in body(client.get(resp.headers["Location"], headers=HOST)))
    asked = client.post("/spaces/private/journal/remove", headers=HOST)
    assert asked.status_code == 200 and "Diary will be a folder of Private again; its pages stay." in body(asked)
    assert (wiki / layout.member_list("~alice/journal")).exists(), "removed before the yes"
    yes = re.search(r'name="confirmed" value="([^"]+)"', body(asked)).group(1)
    done = client.post("/spaces/private/journal/remove", data={"confirmed": yes}, headers=HOST)
    assert done.status_code == 303 and not (wiki / layout.member_list("~alice/journal")).exists()
    assert (wiki / layout.private("alice", "journal", "day.md")).exists()
    assert "Wrote it down." in body(client.get(f"/page/{layout.private('alice', 'journal', 'day')}", headers=HOST))
    for action, data in (("remove", {"confirmed": yes}), ("title", {"title": "Again"})):
        gone = client.post(f"/spaces/private/journal/{action}", data=data, headers=HOST)
        none = client.post(f"/spaces/private/notebook/{action}", data=data, headers=HOST)
        assert (gone.status_code, body(gone)) == (none.status_code, body(none)) and gone.status_code == 404
    assert not (wiki / layout.member_list("~alice/journal")).exists()


def test_a_folder_spelled_in_another_case_is_no_part_of_the_space(client, wiki):
    """A folder in ~/alice/ no space is of, put there by hand, its name the
    new space's in another case: the space gets its own folder and home,
    and what lay in the other stays on disk as it was, in no space and
    shown to no one, bob or alice."""
    day = wiki / layout.private("alice", "Journal", "day.md")
    day.parent.mkdir(parents=True)
    day.write_text("# Day\n\nquillwort\n")
    sign_in(client, "alice")
    make(client, "journal", TITLE)
    until(lambda: TITLE in body(client.get("/spaces", headers=HOST)))
    resp = client.get("/private/journal", headers=HOST)
    assert resp.status_code == 302 and resp.headers["Location"] == f"/page/{layout.private('alice', 'journal', 'index')}"
    assert (wiki / layout.private("alice", "journal", "index.md")).exists()
    assert day.read_text() == "# Day\n\nquillwort\n" and not (wiki / layout.private("alice", "journal", "day.md")).exists()
    for who in ("alice", "bob"):
        sign_in(client, who)
        for name in ("Journal", "journal"):
            resp = client.get(f"/page/{layout.private('alice', name, 'day')}", headers=HOST)
            assert "quillwort" not in body(resp), (who, name)
        found = client.get("/api/search?q=quillwort", headers=HOST)
        assert found.status_code == 200 and "Journal" not in body(found) and "journal/day" not in body(found), who


def test_a_viewer_and_sharing_mode_make_none(client, wiki):
    sign_in(client, "vera")
    assert "Only me" not in body(client.get("/spaces", headers=HOST))
    assert make(client, "journal").status_code == 403 and not (wiki / layout.member_list("~vera")).exists()
    sign_in(client, "alice")
    make(client, "journal", TITLE)
    until(lambda: TITLE in body(client.get("/spaces", headers=HOST)))
    client.set_cookie("zone-sharing", "1")
    page = body(client.get("/spaces", headers=HOST))
    assert "Only me" not in page and TITLE not in page
    assert make(client, "papers").status_code == 404 and not (wiki / layout.member_list("~alice/papers")).exists()
    assert client.post("/spaces/private/journal/title", data={"title": "x"}, headers=HOST).status_code == 404


def test_only_me_keeps_what_a_folders_embeds_show(client, wiki):
    """Only me of a folder whose page embeds alice's personal list todo by
    its plain name writes it private/todo first, in a commit of hers, so
    the page shows her tasks of that list before and after; a name of no
    list stays."""
    from tests.conftest import make_list
    from tests.test_spaces_own import git
    (wiki / layout.private("alice", "journal")).mkdir(parents=True)
    (wiki / layout.private("alice", "journal", "day.md")).write_text("# Day\n\n[[tasks: list=todo]]\n\n[[tasks: list=nolist]]\n")
    sign_in(client, "alice")
    assert make_list(client, "todo", private=True, headers=HOST).status_code in (302, 303)
    assert client.post("/api/tasks", json={"title": "Buy stamps", "list": "private/todo"}, headers=HOST).status_code == 201
    assert until(lambda: "Buy stamps" in body(client.get(f"/page/{layout.private('alice', 'journal', 'day')}", headers=HOST))), "before"
    assert make(client, "journal", TITLE).status_code == 303
    text = (wiki / layout.private("alice", "journal", "day.md")).read_text()
    assert text == "# Day\n\n[[tasks: list=private/todo]]\n\n[[tasks: list=nolist]]\n"
    assert git(wiki, "log", "-1", "--format=%an %s") == "alice Re-point embeds to your own lists before making the space journal"
    assert until(lambda: "Buy stamps" in body(client.get(f"/page/{layout.private('alice', 'journal', 'day')}", headers=HOST))), "after"


def test_a_new_page_from_a_private_space_is_offered_in_it(client, wiki):
    """A link on a private space's page to a page not there: a bare one
    makes it in that space, and one from the top to a shared page is marked,
    its editor naming that space's page, not one of Private, to link to."""
    sign_in(client, "alice")
    make(client, "journal")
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


def test_no_route_turns_a_space_into_the_other_kind(client, wiki):
    """A private space is private for good and a made one keeps its member
    list: for its owner, another user, an admin, a viewer and who isn't
    signed in, a post that would share the one or make the other private
    is answered as any address there isn't, and changes nothing."""
    sign_in(client, "alice")
    make(client, "journal", TITLE)
    assert client.post("/spaces", data={"name": "shed", "members": ""}, headers=HOST).status_code == 303
    files = [wiki / layout.member_list(n) for n in ("~alice/journal", "shed")]
    assert until(lambda: all(f.exists() for f in files) and TITLE in body(client.get("/spaces", headers=HOST)))
    before = [f.read_text() for f in files]
    for who in ("alice", "bob", "dana", "vera", None):
        if who:
            sign_in(client, who)
        else:
            client.delete_cookie("zone-session")
        for path in ("/spaces/private/journal/share", "/spaces/shed/make-private"):
            got = client.post(path, data={"members": "bob", "confirmed": "x"}, headers=HOST)
            none = client.post(path.rsplit("/", 1)[0] + "/nosuchthing", data={"members": "bob", "confirmed": "x"}, headers=HOST)
            assert (got.status_code, body(got)) == (none.status_code, body(none)), (who, path)
            assert got.status_code == 404 or who in ("vera", None), (who, path, got.status_code)
    assert [f.read_text() for f in files] == before
    assert not (wiki / layout.member_list("journal")).exists() and not (wiki / layout.member_list("~alice/shed")).exists()
