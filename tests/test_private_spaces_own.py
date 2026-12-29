"""Private spaces made and managed on Spaces (docs/spec/spaces.md, Making a
private space, A private space closed, Where private spaces appear):
Only me on New space makes a private space of the asker's, its file
.zone/spaces/~<user>/<name> alone, the members field not read; its home is
made at the first visit; Spaces lists it under Only you with Manage…: its
title, and Close…, which keeps everything and lets nobody open it until
Reopen… under Closed. The personal space is there first, with a title and
no Close…. Its name is checked against the asker's own private spaces alone,
so two users each have a journal and nothing said tells of another's.
And a new page from a link on a page of a private space is offered in that
space's folder.

The wiki of test_spaces_own.py: alice, bob and carol are editors, dana an
admin, vera a viewer."""

import html
import re

import pytest

from tests import said as say
from tests import layout
from tests.conftest import HOST, sign_in, write_page
from tests.test_spaces_own import until, wiki  # noqa: F401  (wiki: the fixture)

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
    page = say.signs(body(client.get("/spaces", headers=HOST)))
    assert 'id="private-spaces">Only you<' in page
    assert re.search(r'data-private-space="journal">\s*<span class="group-name">\[private\] <a href="/private/journal">' + TITLE, page)
    assert re.findall(r'data-private-space="([^"]+)"', page) == ["home", "journal"], "the personal space first"
    assert 'action="/spaces/private/journal/title"' in page and 'action="/spaces/private/alice/journal/end"' in page
    sign_in(client, "dana")
    admin = client.get("/spaces", headers=HOST).data
    assert b"journal" not in admin and TITLE.encode() not in admin
    assert re.findall(rb'data-private-space="([^"]+)"', admin) == [b"home"], "her own alone"


def test_title_and_close_are_hers_alone_and_reopen_brings_the_pages_back(client, wiki):
    """alice's journal is titled and closed by her alone: to bob, and to dana,
    an admin, it is a space that isn't there. Closed, everything is kept and
    nobody opens it, alice neither, until it is reopened under Closed."""
    sign_in(client, "alice")
    make(client, "journal", TITLE)
    until(lambda: TITLE in body(client.get("/spaces", headers=HOST)))
    day = layout.private("alice", "journal", "day")
    assert client.post(f"/api/save/{day}", data={"content": "# Day\n\nWrote it down.\n"}, headers=HOST).status_code == 200
    for who in ("bob", "dana"):
        sign_in(client, who)
        for route in ("/spaces/private/{}/title", "/spaces/private/alice/{}/end", "/spaces/private/alice/{}/restore"):
            hers, none = (client.post(route.format(name), data={"title": "Bob's"}, headers=HOST) for name in ("journal", "notebook"))
            assert (hers.status_code, body(hers)) == (none.status_code, body(none)) and hers.status_code == 404, (who, route)
    sign_in(client, "alice")
    resp = client.post("/spaces/private/journal/title", data={"title": "Diary"}, headers=HOST)
    assert resp.status_code == 303 and resp.headers["Location"] == "/spaces?done=private-title&private=journal"
    assert until(lambda: "The private space is called Diary now." in body(client.get(resp.headers["Location"], headers=HOST)))
    done = step(client, "alice", "end", "Close your private space Diary? Everything in it is kept, but nobody can open it, you included")
    assert done.headers["Location"] == "/spaces?done=ended"
    assert (wiki / layout.member_list("~alice/journal")).read_text() == "title = Diary\nended = yes\n"
    page = say.signs(body(client.get("/spaces?done=ended", headers=HOST)))
    assert "Closed the space." in page and 'action="/spaces/private/journal/title"' not in page
    assert re.search(r'\[private\] Diary</span>', page) and 'action="/spaces/private/alice/journal/restore"' in page
    assert (wiki / f"{day}.md").exists() and client.get(f"/page/{day}", headers=HOST).status_code == 404
    again = client.post("/spaces/private/alice/journal/end", headers=HOST)
    assert "Diary" in body(again) and again.status_code == 403
    taken = make(client, "journal")
    assert taken.status_code == 409 and "You closed a private space journal. Reopen it or delete it for good under Closed, or choose another name." in body(taken)
    done = step(client, "alice", "restore", "Reopen your private space Diary? Only you will see it, with everything in it as it was.")
    assert "Reopened the private space Diary. Only you see it." in body(client.get(done.headers["Location"], headers=HOST))
    assert "Wrote it down." in body(client.get(f"/page/{day}", headers=HOST))


def test_the_personal_space_takes_a_title_and_is_never_closed(client, wiki):
    """alice calls her personal space Quillwort, and it is Private again with
    none; bob's title, and the admin dana's, are their own spaces'. No route
    closes, reopens or deletes it, and no link says one did."""
    title, file = "/spaces/private/home/title", layout.member_list("~alice/home")
    sign_in(client, "alice")
    row = say.signs(body(client.get("/spaces", headers=HOST))).split('data-private-space="home"', 1)[1].split("</li>", 1)[0]
    assert '[private] <a href="/private">Private</a>' in row and "Your default private space: it can't be closed." in row
    assert f'action="{title}"' in row and "Close…" not in row and "/end" not in row and not (wiki / file).exists()
    resp = client.post(title, data={"title": TITLE}, headers=HOST)
    assert resp.status_code == 303 and resp.headers["Location"] == "/spaces?done=private-title&private=home"
    assert f"The private space is called {TITLE} now." in body(client.get(resp.headers["Location"], headers=HOST))
    assert (wiki / file).read_text() == f"title = {TITLE}\n"
    for done in ("private-made", "private-restored", "restored"):
        assert 'class="users-done"' not in body(client.get(f"/spaces?done={done}&private=home", headers=HOST)), done
    for route in ("/spaces/private/alice/home/end", "/spaces/private/alice/home/restore", "/spaces/private/alice/home/delete", "/spaces/private/alice/delete"):
        for data in ({}, {"confirmed": "x", "typed": "home"}):
            assert client.post(route, data=data, headers=HOST).status_code == 404, route
    assert (wiki / file).read_text() == f"title = {TITLE}\n" and client.get("/private", headers=HOST).status_code == 302
    row = html.unescape(body(client.get("/spaces", headers=HOST)).split('data-private-space="home"', 1)[1].split("</li>", 1)[0])
    assert re.search(rf'''open <a href="/[^"]*home[^"]*">{TITLE}'s pages</a> and move a page or a folder from there\.''', row), row
    for who in ("bob", "dana"):
        sign_in(client, who)
        assert client.post(title, data={"title": f"{who}'s days"}, headers=HOST).status_code == 303
        assert (wiki / layout.member_list(f"~{who}/home")).read_text() == f"title = {who}'s days\n"
        assert TITLE not in body(client.get("/spaces?done=private-title&private=home", headers=HOST)), who
    sign_in(client, "alice")
    assert client.post(title, data={"title": ""}, headers=HOST).status_code == 303
    assert (wiki / file).read_text() == "title = Private\n"
    assert not (wiki / ".zone/spaces.log").exists() or TITLE not in (wiki / ".zone/spaces.log").read_text()


def step(client, owner, what, question):
    """Close (end) or Reopen (restore) of owner's journal, asked with
    question first, then said yes to: the answer to the yes."""
    route = f"/spaces/private/{owner}/journal/{what}"
    asked = client.post(route, headers=HOST)
    assert asked.status_code == 200 and question in body(asked), body(asked)
    assert f'action="{route}"' in body(asked)
    yes = re.search(r'name="confirmed" value="([^"]+)"', body(asked)).group(1)
    done = client.post(route, data={"confirmed": yes}, headers=HOST)
    assert done.status_code == 303, body(done)
    return done


def test_an_admin_reopens_a_private_space_seeing_its_name_and_owner_alone(client, wiki):
    """alice's journal and dana's own, both closed: dana, an admin, finds
    alice's under Closed as journal, private space of alice, and reopens it
    for alice alone; no title, page or list of hers is in a page or answer
    dana gets, and the answer after names no space."""
    for who, title in (("alice", TITLE), ("dana", "Dana's days")):
        sign_in(client, who)
        make(client, "journal", title)
        assert until(lambda: title.replace("'", "&#39;") in client.get("/spaces", headers=HOST).data.decode())
        assert client.post("/api/tasks/lists", json={"name": f"list-{who}", "for": "private:journal"}, headers=HOST).status_code == 201
        assert client.post(f"/api/save/{layout.private(who, 'journal', 'secretday')}", data={"content": "# Day\n"}, headers=HOST).status_code == 200
        step(client, who, "end", f"#list-{who}")
    secrets = (TITLE, "list-alice", "secretday")
    page = body(client.get("/spaces", headers=HOST))
    assert "private space of alice" in page and 'action="/spaces/private/alice/journal/restore"' in page
    assert "Dana" in page and 'action="/spaces/private/dana/journal/restore"' in page
    assert not [s for s in secrets if s in page]
    asked = client.post("/spaces/private/alice/journal/restore", headers=HOST)
    assert not [s for s in secrets if s in body(asked)]
    done = step(client, "alice", "restore", "Reopen the private space journal of alice? Only alice will see it.")
    after = body(client.get(done.headers["Location"], headers=HOST))
    assert "Reopened the private space. Only its owner sees it." in after and not [s for s in secrets if s in after]
    assert "private space of alice" not in after and client.get(f"/page/{layout.private('alice', 'journal', 'secretday')}", headers=HOST).status_code == 404
    sign_in(client, "bob")
    assert 'id="closed-spaces"' not in body(client.get("/spaces", headers=HOST))
    sign_in(client, "alice")
    assert client.get(f"/page/{layout.private('alice', 'journal', 'secretday')}", headers=HOST).status_code == 200


@pytest.mark.parametrize("folder", ["journal", "Journal"])
def test_a_folder_that_lies_at_its_place_takes_the_name(client, wiki, folder):
    """A folder in ~/alice/ no space is of, put there by hand, its name the
    new space's, or that in another case: Only me is refused as taken, naming
    the place, nothing written, and what lies there stays on disk as it was,
    in no space and shown to no one, bob or alice."""
    day = wiki / layout.private("alice", folder, "day.md")
    day.parent.mkdir(parents=True)
    text = "# Day\n\nquillwort [[tasks: list=todo]]\n"
    day.write_text(text)
    sign_in(client, "alice")
    resp = make(client, "journal", TITLE)
    assert resp.status_code == 409 and "something lies at ~/alice/journal that belongs to no space" in body(resp)
    assert not (wiki / layout.member_list("~alice/journal")).exists()
    assert day.read_text() == text and not (wiki / layout.private("alice", "journal", "index.md")).exists()
    for who in ("alice", "bob"):
        sign_in(client, who)
        for name in ("Journal", "journal"):
            resp = client.get(f"/page/{layout.private('alice', name, 'day')}", headers=HOST)
            assert resp.status_code == 404 and "quillwort" not in body(resp), (who, name)
        found = client.get("/api/search?q=quillwort", headers=HOST)
        assert found.status_code == 200 and "Journal" not in body(found) and "journal/day" not in body(found), who


def test_a_viewer_makes_none(client, wiki):
    sign_in(client, "vera")
    assert "Only me" not in body(client.get("/spaces", headers=HOST))
    assert make(client, "journal").status_code == 403 and not (wiki / layout.member_list("~vera")).exists()
    assert 'id="private-spaces"' not in body(client.get("/spaces", headers=HOST)), "nor titles her personal space"
    assert client.post("/spaces/private/home/title", data={"title": "Vera's"}, headers=HOST).status_code == 403
    assert not (wiki / layout.member_list("~vera")).exists()


def test_sharing_mode_shows_and_changes_them_as_ever(client, wiki):
    """Its name is no content (Sharing mode in docs/spec/navigation.md):
    Spaces lists it, its address opens it, and it is made, called and
    closed as with sharing off."""
    sign_in(client, "alice")
    client.set_cookie("zone-sharing", "1")
    make(client, "journal", TITLE)
    assert until(lambda: TITLE in body(client.get("/spaces", headers=HOST)))
    assert "Only me" in body(client.get("/spaces", headers=HOST))
    assert client.get("/private/journal", headers=HOST).status_code == 302
    renamed = client.post("/spaces/private/journal/title", data={"title": "Logbook"}, headers=HOST)
    assert renamed.status_code == 303 and "Logbook" in body(client.get("/spaces", headers=HOST))
    assert "Close your private space Logbook?" in body(client.post("/spaces/private/alice/journal/end", headers=HOST))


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
    assert client.post(f"/api/save/{garden}", data={"done": "1", "content": "# Garden\n"}, headers=HOST).status_code == 200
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
