"""New list…'s For (docs/spec/tasks.md, Making a list): every door that
makes a list asks which space it is for, offering only the spaces the asker
writes in (asked of the place, never of the account's role), and starts on
the space of the view or page it was opened from: a space's list on the
Tasks page, an embed's page; otherwise the main space where the asker
writes there, else their own."""

import html
import json
import re
import subprocess

import pytest

from tests import layout
from tests import said as say
from tests import settings
from tests.conftest import HOST, write_page

USERS = {"alice": ("alice-pw", "alice-token"), "bob": ("bob-pw", "bob-token"), "carol": ("carol-pw", "carol-token")}


@pytest.fixture()
def wiki(client, git_wiki_dir, monkeypatch):
    """alice owns the space recipes; bob owns the space archive, which
    alice isn't in; carol isn't in the main space. Pages in the main space,
    in recipes and alice's own show tasks tagged soup."""
    monkeypatch.setattr(settings, "USERS", dict(USERS))
    spaces = git_wiki_dir / ".zone/spaces"
    spaces.mkdir(parents=True, exist_ok=True)
    (spaces / "recipes").write_text("title = Recipes\nmembers = alice:owns\n")
    (spaces / "archive").write_text("title = Old things\nmembers = bob:owns\n")
    (spaces / "main").write_text("members = alice:owns, bob\n")
    for page, text in ((layout.page(layout.MAIN, "board"), "# Board\n"), (layout.space("recipes", "menu"), "# Menu\n"),
                       (layout.own("alice", "mine"), "# Mine\n")):
        write_page(git_wiki_dir, page, text + "\n[[tasks: tag=soup]]\n")
    sign_in(client, "bob")
    assert client.post("/tasks/new-list", data={"name": "old", "for": "group:archive"}, headers=HOST).status_code == 302
    sign_in(client, "alice")
    for name, place in (("todo", ""), ("todo", "group:recipes"), ("todo", "private")):
        assert client.post("/tasks/new-list", data={"name": name, "for": place}, headers=HOST).status_code == 302
    return git_wiki_dir


def heads(wiki):
    """Each space's repository's HEAD, by its folder: no list was made where none moved."""
    out = {}
    for repo in sorted(wiki.glob("*/.git")) + sorted(wiki.glob("~/*/*/.git")):
        folder = repo.parent
        out[str(folder.relative_to(wiki))] = subprocess.run(
            ["git", "rev-parse", "HEAD"], cwd=folder, capture_output=True, text=True, check=True, env=settings.GIT_ENV).stdout.strip()
    return out


def sign_in(client, name):
    client.post("/logout", headers=HOST)
    client.post("/login", data={"username": name, "password": USERS[name][0]}, headers=HOST)


def new_list_for(client, path):
    """New list…'s For on the Tasks page at path: its choices (value,
    label) and the one it starts on."""
    body = client.get(path, headers=HOST).get_data(as_text=True)
    sel = body.split('id="list-new-for"', 1)[1].split("</select>", 1)[0]
    options = [(html.unescape(v), html.unescape(t)) for v, t in re.findall(r'<option value="([^"]*)"[^>]*>([^<]*)</option>', sel)]
    chosen = re.findall(r'<option value="([^"]*)" selected>', sel)
    return options, chosen[0] if chosen else options[0][0]


def embed_for(client, path):
    """An embed's New list… For: its choices and the one it starts on."""
    body = client.get(path, headers=HOST).get_data(as_text=True)
    m = re.search(r'data-list-places="([^"]*)" data-list-for="([^"]*)"', body)
    return [p["for"] for p in json.loads(html.unescape(m.group(1)))], m.group(2)


def test_new_list_offers_the_spaces_one_writes_in(client, wiki):
    """Not the space alice isn't in; each by its title; her own last."""
    options, chosen = new_list_for(client, "/tasks")
    assert options == [("", say.members_see("The main space")), ("group:recipes", say.members_see("Recipes (recipes)")),
                       ("private", "Only you")]
    assert chosen == ""
    assert embed_for(client, "/page/main/board") == (["", "group:recipes", "private"], "")


def test_new_list_starts_on_the_space_of_the_view(client, wiki):
    """A space's list on the Tasks page: that space; one's own: one's
    own; the main space's, and a view of no one list: the main space."""
    assert new_list_for(client, "/tasks?list=recipes/todo")[1] == "group:recipes"
    assert new_list_for(client, "/tasks?list=private/todo")[1] == "private"
    assert new_list_for(client, "/tasks?list=todo")[1] == ""
    assert new_list_for(client, "/tasks?list=mine")[1] == ""


def test_an_embeds_new_list_starts_on_its_pages_space(client, wiki):
    assert embed_for(client, "/page/recipes/menu")[1] == "group:recipes"
    assert embed_for(client, "/page/~/alice/home/mine")[1] == "private"
    assert embed_for(client, "/page/main/board")[1] == ""
    # The Tasks page's embed of a list starts on the list's space.
    assert embed_for(client, "/tasks?list=recipes/todo")[1] == "group:recipes"


def test_who_isnt_in_the_main_space_starts_on_their_own(client, wiki):
    """carol isn't in the main space: it isn't offered, and her own is first."""
    sign_in(client, "carol")
    assert new_list_for(client, "/tasks") == ([("private", "Only you")], "private")
    assert embed_for(client, "/api/tasks/headless") == (["private"], "private")   # c t on any page


def test_the_dialogs_make_the_list_in_the_space_they_name(client, wiki):
    """POST /api/tasks/lists (the List field's and the move dialog's New
    list…) takes the space as For names it; one alice isn't in is
    refused, as the Tasks page's New list… refuses it."""
    resp = client.post("/api/tasks/lists", json={"name": "Stock", "for": "group:recipes"}, headers=HOST)
    assert resp.status_code == 201, resp.get_json()
    assert (resp.get_json()["ref"], resp.get_json()["space"], resp.get_json()["space_title"]) == ("recipes/stock", "recipes", "Recipes")
    resp = client.post("/api/tasks/lists", json={"name": "Lists", "for": "private"}, headers=HOST)
    assert resp.status_code == 201 and resp.get_json()["ref"] == "private/lists"
    head = heads(wiki)
    resp = client.post("/api/tasks/lists", json={"name": "Stolen", "for": "group:archive"}, headers=HOST)
    assert resp.status_code == 400 and resp.get_json()["error"]
    resp = client.post("/tasks/new-list", data={"name": "Stolen", "for": "group:archive"}, headers=HOST)
    assert resp.status_code == 302 and "newlist_for=group%3Aarchive" in resp.headers["Location"]
    back = client.get(resp.headers["Location"], headers=HOST).get_data(as_text=True)
    assert "That is none of the places to choose from" in back
    assert heads(wiki) == head


@pytest.mark.parametrize("said", ["recipes", "Recipes", "everyone else", "main space", "group"])
def test_a_for_that_names_no_space_is_refused_as_a_space_one_isnt_in(client, wiki, said):
    """A For that is none of New list…'s ("recipes" without group:, or any
    other word) makes no list, in the main space or anywhere: it is
    refused in the words a space alice isn't in is, by the API and by the
    Tasks page's form."""
    head = heads(wiki)
    resp = client.post("/api/tasks/lists", json={"name": "fresh", "for": said}, headers=HOST)
    other = client.post("/api/tasks/lists", json={"name": "fresh", "for": "group:nospace"}, headers=HOST)
    assert resp.status_code == other.status_code == 400
    assert resp.get_json()["error"] == other.get_json()["error"].replace("nospace", said.lower())
    resp = client.post("/tasks/new-list", data={"name": "fresh", "for": said}, headers=HOST)
    assert resp.status_code == 302 and "/tasks?newlist_name=" in resp.headers["Location"]
    back = client.get(resp.headers["Location"], headers=HOST).get_data(as_text=True)
    assert "That is none of the places to choose from" in back
    assert heads(wiki) == head


@pytest.mark.parametrize("said", ["", "main", "group:recipes", "group:archive", "group:nospace"])
def test_for_and_private_naming_two_spaces_are_refused(client, wiki, said):
    """private: true is for: "private"; beside a for naming another space
    neither is taken: the pair is refused, whatever space it names, before
    the space is asked. The same place said twice is a list of one's own."""
    head = heads(wiki)
    resp = client.post("/api/tasks/lists", json={"name": "both", "for": said, "private": True}, headers=HOST)
    assert resp.status_code == 400
    assert resp.get_json()["error"] == 'Give for or private: true, not both: private: true is for: "private"'
    assert heads(wiki) == head
    resp = client.post("/api/tasks/lists", json={"name": "both", "for": "private", "private": True}, headers=HOST)
    assert resp.status_code == 201 and resp.get_json()["ref"] == "private/both"


@pytest.mark.parametrize("said", ["group:", "group: ", "@", "group:everyone", "@everyone"])
def test_a_group_of_no_space_is_refused_never_the_main_space(client, wiki, said):
    """group: or @ with no space's name, or everyone (the main space's old
    word), is no For: the main space's is "" or main alone, so it is refused
    as a space alice isn't in, and no list is made."""
    head = heads(wiki)
    resp = client.post("/api/tasks/lists", json={"name": "fresh", "for": said}, headers=HOST)
    other = client.post("/api/tasks/lists", json={"name": "fresh", "for": "group:nospace"}, headers=HOST)
    assert resp.status_code == other.status_code == 400, resp.get_json()
    assert resp.get_json()["error"] == other.get_json()["error"].replace("nospace", said.strip())
    assert heads(wiki) == head
