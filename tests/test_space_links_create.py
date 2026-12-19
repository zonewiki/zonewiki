"""A missing link on a page in a space leads to a new page in that space
(docs/spec/spaces.md, A new page from a link): [[Brand New]] on
spaces/dev/standup opens the editor of spaces/dev/brand-new, not the
shared brand-new; nothing is written until that page is first saved, and
then the link on standup is pointed at it. "Make it shared instead" is
the shared page's editor, as before. Who can't write in the space, and a
link on a shared page, get the shared page's editor as before."""

import html
import re
from urllib.parse import quote

import pytest

from tests import layout
from tests.conftest import HOST
from tests.test_group_pages import git, group_files, make_wiki, sign_in

STANDUP = layout.space("dev", "standup")
LINKED = "/page/brand-new?from=group:dev&on=spaces%2Fdev%2Fstandup"
SPACE_EDITOR = f"/edit/{layout.space("dev", "brand-new")}?on={quote(layout.space("dev", "standup"), safe="")}&link=brand-new"


@pytest.fixture()
def wiki(git_wiki_dir, monkeypatch):
    w = make_wiki(git_wiki_dir, monkeypatch)
    (w / f"{STANDUP}.md").write_text("# Standup\n\nSee [[Brand New]] and [[plans]].\n")
    (w / "notes.md").write_text("# Notes\n\nSee [[Brand New]].\n")
    git(w, "add", "-A")
    git(w, "commit", "-q", "-m", "Standup")
    return w


def state(wiki):
    """What a GET must leave as it is: the group's files, the shared pages, git."""
    return group_files(wiki), sorted(p.name for p in wiki.glob("*.md")), git(wiki, "status", "--porcelain"), git(wiki, "rev-parse", "HEAD")


def standup(wiki):
    return (wiki / f"{STANDUP}.md").read_text()


def test_space_links_create_a_missing_link_opens_the_spaces_editor_and_writes_nothing(client, wiki):
    sign_in(client, "alice")
    before = state(wiki)
    resp = client.get(LINKED, headers=HOST)
    assert resp.status_code == 302 and resp.headers["Location"] == SPACE_EDITOR
    body = client.get(SPACE_EDITOR, headers=HOST).get_data(as_text=True)
    assert 'id="space-new-banner"' in body and "This new page will be a page of @dev" in body
    assert 'href="/edit/brand-new?from=group:dev&amp;on=spaces%2Fdev%2Fstandup"' in body and "Make it shared instead" in body
    assert f'name="link_on" id="space-new-on" value="{layout.space("dev", "standup")}"' in body
    assert 'name="link_slug" id="space-new-slug" value="brand-new"' in body
    assert 'id="shared-new-banner"' not in body
    assert state(wiki) == before                                   # the click and the editor wrote nothing
    # The link is no longer marked as making a shared page.
    page = client.get(f"/page/{STANDUP}", headers=HOST).get_data(as_text=True)
    assert f'<a href="{html.escape(LINKED)}" class="wikilink wikilink-missing">' in page


def test_space_links_create_the_first_save_makes_it_there_and_points_the_link(client, wiki):
    sign_in(client, "alice")
    link = {"link_on": STANDUP, "link_slug": "brand-new"}
    resp = client.post(f"/api/save/{layout.space("dev", "brand-new")}", data={"content": "# Brand New\n\nDraft.\n", **link}, headers=HOST)
    assert resp.status_code == 200
    assert (wiki / layout.space("dev", "brand-new.md")).exists()
    assert "[[spaces/dev/brand-new|Brand New]]" in standup(wiki)
    # A second save as "first" (two auto-saves racing): the link is pointed once, the save goes through.
    resp = client.post(f"/edit/{layout.space("dev", "brand-new")}", data={"content": "# Brand New\n\nDone.\n", **link}, headers=HOST)
    assert resp.status_code == 302 and resp.headers["Location"] == f"/page/{layout.space("dev", "brand-new")}"
    assert standup(wiki).count(layout.space("dev", "brand-new")) == 1
    assert git(wiki, "log", "--format=%s").count("Link to spaces/dev/brand-new") == 1


def test_space_links_create_a_save_elsewhere_points_no_link(client, wiki):
    """The posted link names the page saved: another page's save, or one
    from a page not in the space, leaves the link as it is."""
    sign_in(client, "alice")
    before = standup(wiki)
    client.post(f"/api/save/{layout.space("dev", "other")}", data={"content": "# Other\n", "link_on": STANDUP, "link_slug": "brand-new"}, headers=HOST)
    client.post(f"/api/save/{layout.space("dev", "brand-new")}", data={"content": "# B\n", "link_on": "notes", "link_slug": "brand-new"}, headers=HOST)
    assert standup(wiki) == before and (wiki / "notes.md").read_text() == "# Notes\n\nSee [[Brand New]].\n"


def test_space_links_create_make_it_shared_instead(client, wiki):
    sign_in(client, "alice")
    body = client.get("/edit/brand-new?from=group:dev&on=spaces%2Fdev%2Fstandup", headers=HOST).get_data(as_text=True)
    assert 'id="shared-new-banner"' in body and "space-new-banner" not in body and 'name="link_on"' not in body
    resp = client.post("/edit/brand-new", data={"content": "# Brand New\n"}, headers=HOST)
    assert resp.status_code == 302
    assert (wiki / "brand-new.md").exists() and not (wiki / layout.space("dev", "brand-new.md")).exists()
    assert "[[Brand New]]" in standup(wiki)
    assert 'href="/page/brand-new" class="wikilink"' in client.get(f"/page/{STANDUP}", headers=HOST).get_data(as_text=True)


def test_space_links_create_who_cant_write_there_gets_the_shared_editor(client, wiki):
    sign_in(client, "vera")                                        # a viewer in the group
    resp = client.get(LINKED, headers=HOST)
    assert resp.headers["Location"] == "/edit/brand-new?from=group:dev&on=spaces%2Fdev%2Fstandup"
    page = client.get(f"/page/{STANDUP}", headers=HOST).get_data(as_text=True)
    assert "wikilink-shared-new" in page


def test_space_links_create_a_link_on_a_shared_page_is_as_before(client, wiki):
    sign_in(client, "alice")
    page = client.get("/page/notes", headers=HOST).get_data(as_text=True)
    assert re.search(r'<a href="/page/brand-new\?on=notes" class="wikilink wikilink-missing">', page)
    assert client.get("/page/brand-new?on=notes", headers=HOST).headers["Location"] == "/edit/brand-new?on=notes"


def test_space_links_create_from_a_private_page(client, wiki):
    (wiki / layout.own("alice")).mkdir(parents=True)
    (wiki / layout.own("alice", "diary.md")).write_text("# Diary\n\n[[Garden]]\n")
    sign_in(client, "alice")
    resp = client.get("/page/garden?from=private&on=spaces%2F~%2Falice%2Fdiary", headers=HOST)
    editor = f"/edit/{layout.own("alice", "garden")}?on={quote(layout.own("alice", "diary"), safe="")}&link=garden"
    assert resp.headers["Location"] == editor
    body = client.get(editor, headers=HOST).get_data(as_text=True)
    assert "This new page will be in your private space" in body
    assert 'href="/edit/garden?from=private&amp;on=spaces%2F~%2Falice%2Fdiary"' in body


def test_space_links_create_did_you_mean_comes_first(client, wiki):
    """A page of the name elsewhere is offered above the space's note, and
    its button points the link's own slug there (POST /relink)."""
    (wiki / layout.own("alice")).mkdir(parents=True)
    (wiki / layout.own("alice", "brand-new.md")).write_text("# Mine\n")
    sign_in(client, "alice")
    body = client.get(SPACE_EDITOR, headers=HOST).get_data(as_text=True)
    assert 0 < body.index('id="same-name-banner"') < body.index('id="space-new-banner"')
    assert f'<input type="hidden" name="slug" value="brand-new"><input type="hidden" name="on" value="{layout.space("dev", "standup")}">' in body
    resp = client.post("/relink", data={"slug": "brand-new", "on": STANDUP, "target": layout.own("alice", "brand-new")}, headers=HOST)
    assert resp.status_code == 303 and "[[spaces/~/alice/brand-new|Brand New]]" in standup(wiki)


def test_space_links_create_a_link_to_the_top_stays_shared(client, wiki):
    """[[/idea|idea]] (New shared page) means the shared idea on purpose:
    its link opens the shared page's editor, not the space's, and no save,
    not even one posted as the space page's first, points it into the space."""
    (wiki / f"{STANDUP}.md").write_text("# Standup\n\nSee [[/idea|idea]].\n")
    sign_in(client, "alice")
    page = client.get(f"/page/{STANDUP}", headers=HOST).get_data(as_text=True)
    href = html.unescape(re.search(r'<a href="([^"]*)"[^>]*>idea</a>', page).group(1))
    assert href.startswith("/page/idea?") and "on=" not in href
    resp = client.get(href, headers=HOST)
    assert resp.status_code == 302 and resp.headers["Location"].startswith("/edit/idea?")
    body = client.get(resp.headers["Location"], headers=HOST).get_data(as_text=True)
    assert 'id="shared-new-banner"' in body and 'id="space-new-banner"' not in body
    resp = client.post("/api/save/idea", data={"content": "# Idea\n"}, headers=HOST)
    assert resp.status_code == 200 and (wiki / "idea.md").exists()
    assert standup(wiki) == "# Standup\n\nSee [[/idea|idea]].\n"
    # An editor of spaces/dev/idea opened before (a crafted first save): the link stays.
    link = {"link_on": STANDUP, "link_slug": "idea"}
    (wiki / "idea.md").unlink()
    resp = client.post(f"/api/save/{layout.space("dev", "idea")}", data={"content": "# Idea\n", **link}, headers=HOST)
    assert resp.status_code == 200
    assert standup(wiki) == "# Standup\n\nSee [[/idea|idea]].\n"


def test_space_links_create_and_the_save_rule_dont_fight(client, wiki):
    """The new page's first save points the one link on the page it was
    opened from (LinkNewOp) and its own links (the save rule, its writer's
    save); the linking page's other links stay: its save rule is for its
    own save, and [[/shared]] is the shared page on purpose."""
    notes = layout.space("dev", "notes")
    (wiki / f"{notes}.md").write_text("# Notes\n\nSee [[idea]], [[/shared]] and [[later]].\n")
    sign_in(client, "alice")
    page = client.get(f"/page/{notes}", headers=HOST).get_data(as_text=True)
    href = html.unescape(re.search(r'<a href="([^"]*)"[^>]*>idea</a>', page).group(1))
    editor = client.get(href, headers=HOST).headers["Location"]
    assert editor == f"/edit/{layout.space("dev", "idea")}?on={quote(layout.space("dev", "notes"), safe="")}&link=idea"
    body = client.get(editor, headers=HOST).get_data(as_text=True)
    assert 'id="space-new-banner"' in body
    link = {"link_on": notes, "link_slug": "idea"}
    resp = client.post(f"/edit/{layout.space("dev", "idea")}", data={"content": "# Idea\n\nSee [[plan]].\n", **link}, headers=HOST)
    assert resp.status_code == 302
    assert (wiki / f"{notes}.md").read_text() == "# Notes\n\nSee [[spaces/dev/idea|idea]], [[/shared]] and [[later]].\n"
    assert (wiki / layout.space("dev", "idea.md")).read_text() == "# Idea\n\nSee [[spaces/dev/plan|plan]].\n"
