"""Where the other person is (Who else is editing in docs/spec/editor.md):
an editor's poll, POST /api/page-hash, sends the line its caret is in
(at) and is told the others' lines in its own frame, the page's or its
section's. Only a writer of the page is noted and told; a reader is
refused at the door, a user of another space finds no page, a visitor
is told no one, and the page view carries no line. Which lines are
noted and told is Go's (TestAnEditorsPlaceIsALineOfThePage); here the
route's wiring and who may ask."""

import re

import pytest

from tests import layout
from tests import settings
from tests.conftest import HOST, content_hash, write_page

USERS = {"alice": ("alice-pw", ""), "bob": ("bob-pw", ""), "carol": ("carol-pw", ""), "dave": ("dave-pw", "")}
RULES = "# Rules\n\nintro\n\n## Setup\n\nbeds\n"   # lines 0-7; Setup is lines 4-6
SLUG = layout.page(layout.space("hand"), "rules")
GARDEN = layout.page(layout.MAIN, "garden")


def login(client, name):
    client.post("/logout", headers=HOST)
    assert client.post("/login", data={"username": name, "password": USERS[name][0]}, headers=HOST).status_code == 302


def poll(client, slug=SLUG, **query):
    return client.post(f"/api/page-hash/{slug}", query_string=query, headers=HOST)


def others(client, slug=SLUG, **query):
    resp = poll(client, slug, **query)
    assert resp.status_code == 200, resp.status_code
    return resp.get_json().get("editing")


@pytest.fixture()
def wiki(git_wiki_dir, monkeypatch):
    """The space hand, bob writing in it, carol reading it, dave in no
    entry of its list; its page rules, and the main space's garden."""
    monkeypatch.setattr(settings, "USERS", dict(USERS))
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"role": "admin"}})
    w = git_wiki_dir
    (w / layout.member_list("hand")).parent.mkdir(parents=True, exist_ok=True)
    (w / layout.member_list("hand")).write_text("members = alice:owns, bob:writes, carol:reads\n")
    write_page(w, SLUG, RULES)
    write_page(w, GARDEN, "# Garden\n\nBeds.\n")
    return w


def test_a_place_comes_to_the_other_editor_in_their_frame(client, wiki):
    held = content_hash(RULES)
    login(client, "bob")
    assert others(client, hash=held, h="## Setup", at="2") is None
    login(client, "alice")
    assert others(client, hash=held) == [{"name": "bob", "section": "Setup", "line": 6}]
    assert others(client, hash=held, h="## Setup") == [{"name": "bob", "section": "Setup", "line": 2}]
    assert others(client, hash=held, h="# Rules") == [{"name": "bob", "section": "Setup"}]
    assert others(client, hash=held, h="## Made up") == [{"name": "bob", "section": "Setup"}]
    assert others(client, hash=held, at="0") == [{"name": "bob", "section": "Setup", "line": 6}]
    login(client, "bob")
    assert others(client, hash=held, h="## Setup", at="+1") == [{"name": "alice"}]   # line 0: not in Setup
    assert others(client, hash=held, at="+1") == [{"name": "alice", "line": 0}]
    login(client, "alice")
    assert others(client, hash=held) == [{"name": "bob"}]   # his last poll: the whole page, no line


def test_a_reader_and_another_spaces_user_are_refused(client, wiki):
    held = content_hash(RULES)
    login(client, "alice")
    assert others(client, hash=held, at="2") is None
    login(client, "carol")   # reads hand
    assert poll(client, hash=held, at="4").status_code == 403
    login(client, "dave")    # in no entry of hand's list
    assert poll(client, hash=held, at="4").status_code == 404
    login(client, "bob")
    assert others(client, hash=held) == [{"name": "alice", "line": 2}]


def test_a_visitor_is_told_no_place(client, wiki, monkeypatch):
    monkeypatch.setattr(settings, "ENV", {"ZONE_PUBLIC": "edit"})
    held = content_hash("# Garden\n\nBeds.\n")
    login(client, "alice")
    assert others(client, GARDEN, hash=held, at="2") is None
    client.post("/logout", headers=HOST)
    resp = poll(client, GARDEN, hash=held, at="0")
    assert resp.status_code == 200 and "editing" not in resp.get_json()
    login(client, "alice")
    assert others(client, GARDEN, hash=held) is None   # the visitor isn't noted


def test_the_page_view_has_no_place(client, wiki):
    login(client, "alice")
    typed = RULES + "\nalice's\n"
    assert client.post(f"/api/save/{SLUG}", data={"content": typed, "file_hash": content_hash(RULES)},
                       headers=HOST).status_code == 200
    assert others(client, hash=content_hash(typed), at="8") is None
    login(client, "bob")
    view = client.get(f"/page/{SLUG}", headers=HOST).get_data(as_text=True)
    assert "alice is editing now" in view
    assert '"line"' not in view and not re.search(r'data-place="\d', view)  # the sidebar's are words
    assert others(client, hash=content_hash(typed)) == [{"name": "alice", "line": 8}]
