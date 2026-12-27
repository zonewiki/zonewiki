"""A missing link on a page in a space leads to a new page in that space
(docs/spec/spaces.md, A new page from a link): [[Brand New]] on
dev/standup opens the editor of dev/brand-new, never of a page the whole
wiki reads; nothing is written until that page is first saved, and the
link, which names it already, stays as written. A link from the top
([[/main/x]]) and Did you mean are tests/test_space_links_top.py's."""

import html
import re
from urllib.parse import quote

import pytest

from tests import layout
from tests.conftest import HOST, sign_in, write_page
from tests.test_group_pages import git, group_files, make_wiki

STANDUP = layout.space("dev", "standup")
NEW = layout.space("dev", "brand-new")
TEXT = "# Standup\n\nSee [[Brand New]] and [[plans]].\n"


@pytest.fixture()
def wiki(git_wiki_dir, monkeypatch):
    w = make_wiki(git_wiki_dir, monkeypatch)
    write_page(w, STANDUP, TEXT)
    write_page(w, "main/notes", "# Notes\n\nSee [[Brand New]].\n")
    git(w, "add", "-A")
    git(w, "commit", "-q", "-m", "Standup")
    git(w, "add", "-A", space=layout.MAIN)
    git(w, "commit", "-q", "-m", "Notes", space=layout.MAIN)
    return w


def state(wiki):
    """What a GET must leave as it is: the group's files, the shared pages, git."""
    return group_files(wiki), sorted(p.name for p in (wiki / layout.MAIN).glob("*.md")), git(wiki, "status", "--porcelain"), git(wiki, "rev-parse", "HEAD"), git(wiki, "rev-parse", "HEAD", space=layout.MAIN)


def link_to_new(client, page, text):
    """The link reading text on page's view: its href and its class."""
    body = client.get(f"/page/{page}", headers=HOST).get_data(as_text=True)
    href, css = re.search(rf'<a href="([^"]*)" class="([^"]*)"[^>]*>{re.escape(text)}</a>', body).groups()
    return html.unescape(href), css


@pytest.mark.parametrize("page, new", [(STANDUP, NEW), (layout.own("alice", "diary"), layout.own("alice", "brand-new")),
                                       ("main/notes", "main/brand-new")], ids=["a group's", "a private", "a shared"])
def test_space_links_create_a_missing_link_makes_the_page_in_its_own_space(client, wiki, page, new):
    """The link, its editor and the first save, on a page of each kind of
    space: the click and the editor write nothing, the save makes the page
    beside the one the link is on and in no other space, and the link
    leads to it as it was written."""
    if page.startswith("~"):
        write_page(wiki, page, "# Diary\n\n[[Brand New]]\n")
    written = (wiki / f"{page}.md").read_text()
    sign_in(client, "alice")
    before = state(wiki)
    href, css = link_to_new(client, page, "Brand New")
    on = f"?on={quote(page, safe='')}"
    assert (href, css) == (f"/page/{new}{on}", "wikilink wikilink-missing")          # not marked as making a shared page
    resp = client.get(href, headers=HOST)
    assert resp.status_code == 302 and resp.headers["Location"] == f"/edit/{new}{on}"
    body = client.get(resp.headers["Location"], headers=HOST).get_data(as_text=True)
    assert 'id="shared-new-banner"' not in body                                       # nothing to warn of
    whose = "a page of @dev" if new == NEW else "in your private space" if new.startswith("~") else None
    assert ('id="space-new-banner"' in body, whose is None or f"This new page will be {whose}." in body) == (whose is not None, True)
    assert state(wiki) == before
    resp = client.post(f"/api/save/{new}", data={"content": "# Brand New\n\nDraft.\n"}, headers=HOST)
    assert resp.status_code == 200
    made = {p.relative_to(wiki).as_posix() for p in wiki.rglob("brand-new.md") if ".zone" not in p.parts}
    assert made == {f"{new}.md"}
    assert (wiki / f"{page}.md").read_text() == written
    assert link_to_new(client, page, "Brand New") == (f"/page/{new}", "wikilink")
    sign_in(client, "bob")                                                          # in no group, and not alice
    assert client.get(f"/page/{new}", headers=HOST).status_code == (200 if new.startswith("main/") else 404)


def test_space_links_create_a_save_elsewhere_points_no_link(client, wiki):
    """A page's save writes that page alone: one that posts a link (as an
    editor of an earlier Zonewiki left open does) changes no other page,
    the one the link is on or another."""
    sign_in(client, "alice")
    for new, on, link in (("main/brand-new", STANDUP, NEW), (NEW, "main/notes", "main/brand-new")):
        resp = client.post(f"/api/save/{new}", data={"content": "# New\n", "link_on": on, "link_slug": link}, headers=HOST)
        assert resp.status_code == 200 and (wiki / f"{new}.md").exists()
        assert (wiki / f"{STANDUP}.md").read_text() == TEXT
        assert (wiki / layout.MAIN / "notes.md").read_text() == "# Notes\n\nSee [[Brand New]].\n"


def test_space_links_create_who_cant_write_there_makes_no_page(client, wiki):
    """vera only reads in dev: the link leads her to dev's page as anyone,
    whose editor she isn't given, and to no shared page in its stead; her
    save is refused, nothing written."""
    sign_in(client, "vera")                                        # a viewer in the group
    before = state(wiki)
    href, _ = link_to_new(client, STANDUP, "Brand New")
    editor = client.get(href, headers=HOST).headers["Location"]
    assert editor.startswith(f"/edit/{NEW}?") and client.get(editor, headers=HOST).status_code == 403
    assert client.post(f"/api/save/{NEW}", data={"content": "# Hers\n"}, headers=HOST).status_code == 403
    assert state(wiki) == before
