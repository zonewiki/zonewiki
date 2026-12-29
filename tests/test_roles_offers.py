"""What is offered to who reads a space (docs/spec/users.md, Members and
roles): every form that puts something into a space, or moves it there,
offers only the spaces the user writes in. carol reads the main space
(everyone:reads) and the space dev, owns the space ops and isn't in hr;
the server refuses her writes in the main space and dev (test_roles.py),
so its forms don't offer them."""

import re

import pytest

from tests import layout
from tests.conftest import HOST, sign_in, write_page
from tests.test_group_lists import dialog_in
from tests.test_list_owners import write_space
from tests.test_roles import AS_MEMBER, IDS, make_wiki


@pytest.fixture()
def wiki(client, git_wiki_dir, monkeypatch):
    """test_roles.py's wiki, carol reading the main space; dev, which she
    reads, ops, which she owns, and hr, which she isn't in, each with a
    page and a list of alice's; signed in as carol."""
    wiki = make_wiki(client, git_wiki_dir, monkeypatch, {}, AS_MEMBER["reads"][0])
    for name, members in (("dev", "alice:owns, carol:reads"), ("ops", "alice:owns, carol:owns"), ("hr", "alice:owns")):
        write_space(wiki, name, f"members = {members}\n")
        write_page(wiki, layout.space(name, "home"), f"# {name}\n")
    sign_in(client, "alice")
    for name in ("dev", "ops", "hr"):
        assert client.post("/tasks/new-list", data={"name": "todo", "for": f"group:{name}"}, headers=HOST).status_code == 302
    sign_in(client, "carol")
    return wiki


def options(html, select_id):
    """The values of the select of that id in html."""
    return re.findall(r'<option value="([^"]*)"', html.split(f'id="{select_id}"', 1)[1].split("</select>", 1)[0])


def test_a_new_page_is_offered_where_she_writes(client, wiki):
    assert options(client.get("/new", headers=HOST).get_data(as_text=True), "page-for") == ["group:ops", "private"]


def test_an_import_is_offered_where_she_writes(client, wiki):
    form = client.get("/import", headers=HOST).get_data(as_text=True)
    assert options(form, "import-for") == ["group:ops", "private"]
    for path in ("/import", "/new"):  # asked for in a space she only reads: refused, never open with another
        assert client.get(path, headers=HOST, query_string={"for": "group:dev"}).status_code == 403, path
    assert client.get("/new", headers=HOST, query_string={"in": layout.space("dev")}).status_code == 403


def test_a_list_is_made_and_moved_where_she_writes(client, wiki):
    """New list…'s For, Who sees it…'s, Make shared…'s, and where a
    deleted list's tasks may go: none is a place she only reads."""
    page = client.get("/tasks?list=ops/todo", headers=HOST).get_data(as_text=True)
    assert options(page, "list-for-input") == ["group:ops"]
    assert set(options(page, "list-new-for")) == {"group:ops", "private"}
    moves = options(page, "list-delete-to")
    assert "dev/todo" not in moves and "team" not in moves, moves
    shared = dialog_in(client, "/tasks?list=private/carols-own", "list-share-dialog")
    assert options(shared, "list-share-for") == ["group:ops"]


def test_a_note_is_filed_where_she_writes(client, wiki):
    """Move to wiki…'s folders, and the pages it may be linked from or
    appended to, are where she writes."""
    body = client.get(f"/page/{IDS['note']}", headers=HOST).get_data(as_text=True)
    folders = re.findall(r'<option value="([^"]*)/"', body.split('id="promote-folders">', 1)[1].split("</datalist>", 1)[0])
    assert layout.space("ops") in folders and layout.space("dev") not in folders and "main/folder" not in folders, folders
    pages = re.findall(r'<option value="([^"]*)"', body.split('id="wiki-pages">', 1)[1].split("</datalist>", 1)[0])
    assert layout.space("ops", "home") in pages and layout.space("dev", "home") not in pages and "main/plans" not in pages, pages


def test_a_new_page_from_a_space_she_reads_isnt_offered_there(client, wiki):
    """A link on dev's page to a new page opens it in the main space, now
    one she writes in, which says it is shared; the page isn't offered in
    dev, which she only reads, as it is in ops."""
    write_space(wiki, "main", "members = everyone\n")
    body = client.get("/edit/main/brand-new", headers=HOST, query_string={"from": "group:dev"}).get_data(as_text=True)
    assert "dev/brand-new" not in body
    body = client.get("/edit/main/brand-new", headers=HOST, query_string={"from": "group:ops"}).get_data(as_text=True)
    assert "link to <code>[[/ops/brand-new]]</code> instead" in body
