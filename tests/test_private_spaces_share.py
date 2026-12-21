"""Share… on a private space (docs/spec/spaces.md, Sharing a private
space): under Manage… on Spaces, for its user alone and only if they may
make a made space, it asks who will see the pages, then makes the made
space of its name by renaming its repository whole (links following, its
uploads and history with it) and takes the private space's file away. Before the yes nobody new sees anything.

The wiki of test_spaces_own.py: alice, bob and carol are editors, dana an
admin, vera a viewer."""

import re
from io import BytesIO
from urllib.parse import urljoin

from tests import layout
from tests.conftest import HOST
from tests.test_private_spaces_own import TITLE, body, make
from tests.test_spaces_own import sign_in, until, wiki  # noqa: F401  (wiki: the fixture)

PNG = b"\x89PNG\r\n\x1a\nshared"


def journal(client, wiki):
    """alice's journal: day showing an upload of the space and linking a
    personal page of hers; her personal plans linking day (another space's
    page, so from the top: [[/~/alice/journal/day]])."""
    shed = layout.private("alice", "journal")
    sign_in(client, "alice")
    make(client, "journal", TITLE)
    assert until(lambda: TITLE in body(client.get("/spaces", headers=HOST)))
    # Written by the server, whose first write to each space makes its repository.
    for slug, text in ((f"{shed}/day", "# Day\n\n![p](_assets/p.png)\n\n[[/~/alice/home/secret]]\n"),
                       (layout.own("alice", "secret"), "# Secret\n"),
                       (layout.own("alice", "plans"), "# Plans\n\n[[/~/alice/journal/day]]\n")):
        assert client.post(f"/api/save/{slug}", data={"content": text}, headers=HOST).status_code == 200, slug
    assert client.post("/api/upload", data={"file": (BytesIO(PNG), "p.png"), "page": f"{shed}/day"}, headers=HOST).status_code == 200
    assert client.post("/api/commit-all", headers=HOST).status_code == 200


def share(client, data):
    return client.post("/spaces/private/journal/share", data=data, headers=HOST)


def test_share_asks_who_will_see_and_bob_sees_the_pages_only_after_the_yes(client, wiki):
    journal(client, wiki)
    page = body(client.get("/spaces", headers=HOST))
    assert 'action="/spaces/private/journal/share"' in page and 'class="group-form space-share"' in page
    asked = share(client, {"name": "journal", "title": "", "members": "bob:writes"})
    assert asked.status_code == 200
    text = body(asked)
    assert "will be seen by bob and alice (" + TITLE + ")" in text and "New to it: bob." in text
    assert not (wiki / layout.member_list("journal")).exists() and not (wiki / layout.space("journal")).exists()
    sign_in(client, "bob")
    assert client.get(f"/page/{layout.own('alice', 'journal', 'day')}", headers=HOST).status_code == 404
    sign_in(client, "alice")
    fields = dict(re.findall(r'<input type="hidden" name="([a-z]+)" value="([^"]*)">', text))
    assert fields["members"] == "bob:writes" and fields["name"] == "journal"
    done = share(client, fields)
    assert done.status_code == 303 and done.headers["Location"] == "/groups/journal"
    assert not (wiki / layout.member_list("~alice/journal")).exists(), "the private space's file is left"
    # Her link follows as Move folder… makes it follow, though the made
    # space isn't in effect yet in the request that moves the pages.
    assert "[[/journal/day]]" in (wiki / layout.own("alice", "plans.md")).read_text(), "her link follows"
    day = (wiki / layout.space("journal", "day.md")).read_text()
    assert "[[/~/alice/home/secret]]" in day, "a link to her personal page stays as written"
    assert "![p](_assets/p.png)" in day
    sign_in(client, "bob")
    assert until(lambda: client.get(f"/page/{layout.space('journal', 'day')}", headers=HOST).status_code == 200)
    assert client.get("/uploads/journal/p.png", headers=HOST).data == PNG, "the upload went along"
    assert client.get(f"/page/{layout.own('alice', 'secret')}", headers=HOST).status_code == 404


def test_share_is_hers_alone_and_refuses_what_make_a_space_refuses(client, wiki):
    journal(client, wiki)
    for other in ("bob", "dana", "vera"):  # an editor, an admin, a viewer
        sign_in(client, other)
        hers = client.post("/spaces/private/journal/share", data={"name": "jj"}, headers=HOST)
        none = client.post("/spaces/private/notebook/share", data={"name": "jj"}, headers=HOST)
        assert (hers.status_code, body(hers)) == (none.status_code, body(none)), other
        assert hers.status_code == (403 if other == "vera" else 404), other
    assert not (wiki / layout.member_list("jj")).exists()
    sign_in(client, "alice")
    assert share(client, {"name": "jj", "members": "nobody"}).status_code == 400, "a name no one has"
    # It keeps its name, which a made space can have already.
    assert client.post("/spaces", data={"name": "journal", "members": "carol"}, headers=HOST).status_code == 303
    assert share(client, {}).status_code == 409
    assert (wiki / layout.member_list("~alice/journal")).exists() and (wiki / layout.private("alice", "journal", "day.md")).exists()


def test_an_uploads_older_address_follows_a_share(client, wiki):
    """A page that shows an upload of the journal by its older address
    (/spaces/~alice/journal/_assets/…, still served) shows it in the made
    space too, to alice and bob."""
    journal(client, wiki)
    slug = layout.private("alice", "journal", "trip")
    assert client.post(f"/api/save/{slug}", data={"content": "# Trip\n\n![p](/spaces/~alice/journal/_assets/p.png)\n"}, headers=HOST).status_code == 200
    assert client.get("/spaces/~alice/journal/_assets/p.png", headers=HOST).data == PNG
    asked = share(client, {"title": "", "members": "bob:writes"})
    assert share(client, dict(re.findall(r'<input type="hidden" name="([a-z]+)" value="([^"]*)">', body(asked)))).status_code == 303
    sign_in(client, "bob")
    page = lambda: client.get(f"/page/{layout.space('journal', 'trip')}", headers=HOST)
    assert until(lambda: page().status_code == 200)
    src = re.search(r'<img[^>]* src="([^"]+)"', body(page()))[1]
    assert client.get(urljoin("/page/journal/trip", src), headers=HOST).data == PNG, src


def test_make_private_after_share_takes_the_uploads_back_too(client, wiki):
    """Share… takes the journal's upload along with its folder; Make
    private of the made space takes both back, the upload as it was."""
    journal(client, wiki)
    asked = share(client, {"name": "journal", "title": "", "members": ""})
    fields = dict(re.findall(r'<input type="hidden" name="([a-z]+)" value="([^"]*)">', body(asked)))
    assert share(client, fields).status_code == 303
    assert (wiki / layout.uploads(layout.private("alice", "journal"), "p.png")).exists() is False, "left behind"
    assert (wiki / layout.uploads(layout.space("journal"), "p.png")).read_bytes() == PNG
    assert until(lambda: client.get(f"/page/{layout.space('journal', 'day')}", headers=HOST).status_code == 200)
    asked = client.post("/spaces/journal/make-private", data={"confirmed": ""}, headers=HOST)
    yes = re.search(r'name="confirmed" value="([0-9a-f]+)"', body(asked))
    assert asked.status_code == 200 and yes, body(asked)
    done = client.post("/spaces/journal/make-private", data={"confirmed": yes[1]}, headers=HOST)
    assert done.status_code == 303, body(done)
    assert (wiki / layout.private("alice", "journal", "day.md")).exists() and not (wiki / layout.space("journal", "day.md")).exists()
    assert (wiki / layout.uploads(layout.private("alice", "journal"), "p.png")).read_bytes() == PNG
    assert (wiki / layout.member_list("~alice/journal")).exists()
    assert "ended = private" in (wiki / layout.member_list("journal")).read_text()


def test_share_carries_the_journals_lists_and_bob_sees_them_only_after_the_yes(client, wiki):
    """Share… of a journal with two lists of its own names them in its
    question, their tasks counted; bob reaches none of them before the
    yes; with it, both lists are the made space's, in its folder, each
    task with its comment and shared by alice, and bob reaches them."""
    journal(client, wiki)
    for name in ("todo", "reading"):
        made = client.post("/api/tasks/lists", json={"name": name, "for": "private:journal"}, headers=HOST)
        assert made.status_code == 201, made.data
    tid = client.post("/api/tasks", json={"title": "Write", "list": "private/journal/todo"}, headers=HOST).get_json()["id"]
    assert client.post(f"/api/tasks/{tid}/comments", json={"text": "a note"}, headers=HOST).status_code == 201
    asked = share(client, {"name": "journal", "title": "", "members": "bob:writes"})
    text = body(asked)
    assert "The task lists #reading, #todo of " + TITLE + " go along: 1 task, each with its comments and history." in text, text
    sign_in(client, "bob")
    assert tid not in client.get("/api/tasks", headers=HOST).data.decode()
    sign_in(client, "alice")
    fields = dict(re.findall(r'<input type="hidden" name="([a-z]+)" value="([^"]*)">', text))
    assert share(client, fields).status_code == 303
    assert (wiki / layout.tasks_file(layout.space("journal"), "todo")).exists()
    assert not (wiki / layout.member_list("~alice/journal")).exists(), "the private space's file is left"
    sign_in(client, "bob")
    todo = lambda: client.get("/api/tasks", query_string={"list": "journal/todo"}, headers=HOST)
    assert until(lambda: todo().status_code == 200 and tid in todo().data.decode())
    task = next(t for t in todo().get_json() if t["id"] == tid)
    assert [c["text"] for c in task["comments"]] == ["a note"], task
    assert any(e["event"] == "shared" and e["by"] == "alice" for e in task["history"]), task
    listed = client.get("/api/tasks", query_string={"list": "journal/reading"}, headers=HOST)
    assert listed.status_code == 200, listed.data
