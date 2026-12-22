"""The folder view (docs/spec/navigation.md, The folder view): GET
/folder/<path> lists a folder's subfolders, each with how many pages it
holds, then its pages, the index first, by name or by last edit, and New
page here. Who sees what in it is probed in tests/test_places.py (an
outsider's answer, as for a folder that isn't); here what a reader sees."""

import os
import re
import time

from tests import said as say
from tests import settings
from tests import layout
from tests import test_group_pages as G
from tests import test_main_space as M
from tests.conftest import HOST, write_page


def rows(body, kind):
    """The rows of the view's list of kind ("folders", "pages"), as text."""
    found = re.search(rf'<ul class="notes-list folder-{kind}">(.*?)</ul>', say.signs(body), re.S)
    return [re.sub(r"\s+", " ", re.sub(r"<[^>]+>", " ", li)).strip()
            for li in re.findall(r"<li>(.*?)</li>", found.group(1), re.S)] if found else []


def recipes(wiki):
    write_page(wiki, "main/recipes/index", "# Recipes\n\nWhat we cook.\n")
    write_page(wiki, "main/recipes/bread", "# Bread\n\nFlour, water and salt.\n")
    write_page(wiki, "main/recipes/apple-pie", "---\ntldr: Grandma's.\n---\n# Apple Pie\n\nLong.\n")
    write_page(wiki, "main/recipes/cakes/sponge", "# Sponge\n")
    write_page(wiki, "main/recipes/cakes/tarts/lime", "# Lime\n")
    write_page(wiki, "main/recipes/drafts/secret", "---\ntags: noshare\n---\n# Secret\n")
    write_page(wiki, "main/recipes/cakes/hush", "---\ntags: noshare\n---\n# Hush\n")
    old = time.time() - 3600
    os.utime(wiki / "main/recipes/bread.md", (old, old))


def test_a_folder_lists_its_folders_and_pages(client, wiki_dir):
    recipes(wiki_dir)
    body = client.get("/folder/main/recipes", headers=HOST).get_data(as_text=True)
    assert rows(body, "folders")[0].startswith("[folder] cakes 3 pages") and rows(body, "folders")[1].startswith("[folder] drafts 1 page")
    pages = rows(body, "pages")
    assert [p.split(" ")[0] for p in pages] == ["Recipes", "Apple", "Bread"]        # its index first, then by name
    assert "Grandma&#39;s." in pages[1] and "Flour, water and salt." in pages[2] and "What we cook." in pages[0]
    assert 'href="/page/main/recipes/index"' in body and 'href="/folder/main/recipes/cakes"' in body
    assert "New page here" in body and 'href="/new?in=main/recipes"' in body
    assert '<a href="/folder/main/recipes?sort=edited">last edit</a>' in body
    # By last edit, newest first, the index first all the same; the folders keep the order.
    edited = client.get("/folder/main/recipes?sort=edited", headers=HOST).get_data(as_text=True)
    assert [p.split(" ")[0] for p in rows(edited, "pages")] == ["Recipes", "Apple", "Bread"]
    os.utime(wiki_dir / "main/recipes/apple-pie.md", (time.time() - 7200, time.time() - 7200))
    edited = client.get("/folder/main/recipes?sort=edited", headers=HOST).get_data(as_text=True)
    assert [p.split(" ")[0] for p in rows(edited, "pages")] == ["Recipes", "Bread", "Apple"]
    assert 'href="/folder/main/recipes/cakes?sort=edited"' in edited and '<a href="/folder/main/recipes">name</a>' in edited
    # The main space's top: its folders and pages; a folder that isn't, 404.
    top = client.get("/folder/main", headers=HOST).get_data(as_text=True)
    assert rows(top, "folders")[0].startswith("[folder] recipes 7 pages") and 'href="/new?in=main"' in top
    assert client.get("/folder/main/nothing", headers=HOST).status_code == 404


def test_sharing_mode_counts_and_names_only_what_it_shows(client, wiki_dir):
    recipes(wiki_dir)
    client.set_cookie("zone-sharing", "1")
    body = client.get("/folder/main/recipes", headers=HOST).get_data(as_text=True)
    assert rows(body, "folders") == ["[folder] cakes 2 pages"] and "drafts" not in body
    hidden, none = client.get("/folder/main/recipes/drafts", headers=HOST), client.get("/folder/main/nothing", headers=HOST)
    assert hidden.status_code == none.status_code == 404 and hidden.data == none.data


def test_the_breadcrumb_leads_to_the_folders(client, wiki_dir):
    recipes(wiki_dir)
    body = client.get("/page/main/recipes/cakes/tarts/lime", headers=HOST).get_data(as_text=True)
    assert '<a href="/folder/main/recipes" class="crumb-folder">Recipes</a>' in body and '<a href="/folder/main/recipes/cakes/tarts" class="crumb-folder">Tarts</a>' in body
    view = client.get("/folder/main/recipes/cakes/tarts", headers=HOST).get_data(as_text=True)
    assert '<a href="/folder/main/recipes/cakes" class="crumb-folder">Cakes</a>' in view and "<h1>Tarts</h1>" in view


def test_a_page_of_the_main_space_leads_to_its_top(client, git_wiki_dir, monkeypatch):
    """A page of the main space names the main space first, a link to the
    top's folder view, as the view names itself: for a member, a viewer and
    a visitor of a public wiki, at the top and in a folder; a space's page
    names its space instead."""
    wiki = G.make_wiki(git_wiki_dir, monkeypatch)
    write_page(wiki, "main/recipes/bread", "# Bread\n")
    top = '<a href="/folder/main">The main space</a>'
    for who in ("alice", "vera", None):
        if who:
            G.sign_in(client, who)
        else:
            client.post("/logout", headers=HOST)
            monkeypatch.setattr(settings, "ENV", {"ZONE_PUBLIC": "view"})
        assert G.crumbs(client.get("/page/main/plans", headers=HOST).get_data(as_text=True)).startswith("› The main space › Plans"), who
        assert top in client.get("/page/main/recipes/bread", headers=HOST).get_data(as_text=True), who
        assert "<h1>The main space</h1>" in client.get("/folder/main", headers=HOST).get_data(as_text=True), who
    G.sign_in(client, "alice")
    diary = client.get(f"/page/{G.DIARY}", headers=HOST).get_data(as_text=True)
    assert G.crumbs(diary).startswith("› [people Shared] dev › Diary") and 'href="/folder/main"' not in diary


def test_the_top_leads_to_the_main_space_for_a_page_not_made_yet(client, git_wiki_dir, monkeypatch):
    """A page not made yet, at the top or in a folder no page is in, still
    names the main space as a link for who is in it: the top's view lists
    its folders and pages. The folders it would be in are plain words."""
    G.make_wiki(git_wiki_dir, monkeypatch)
    G.sign_in(client, "alice")
    for url in ("/edit/main/not-made-yet", "/edit/main/nowhere/not-made-yet"):
        body = client.get(url, headers=HOST).get_data(as_text=True)
        assert '<a href="/folder/main">The main space</a>' in body, url
    assert 'href="/folder/main/nowhere"' not in client.get("/edit/main/nowhere/not-made-yet", headers=HOST).get_data(as_text=True)


def test_the_top_is_a_plain_word_where_its_view_answers_404(client, wiki_dir):
    """In sharing mode with every page of the top not for sharing, the
    top's view answers 404, and a page not made yet names it as a plain word."""
    for f in wiki_dir.rglob("*.md"):
        f.unlink()
    write_page(wiki_dir, "main/index", "---\ntags: [noshare]\n---\n# Home\n")
    assert '<a href="/folder/main">' in client.get("/edit/main/not-made-yet", headers=HOST).get_data(as_text=True)
    client.set_cookie("zone-sharing", "1")
    assert client.get("/folder/main", headers=HOST).status_code == 404
    body = client.get("/edit/main/not-made-yet", headers=HOST).get_data(as_text=True)
    assert '<a href="/folder/main">' not in body and "<span>The main space</span>" in body


def test_built_in_views_name_no_space(client, git_wiki_dir, monkeypatch):
    """Deleted Pages and Uncommitted Changes belong to no space: their
    breadcrumb starts with their own name, not the main space's."""
    G.make_wiki(git_wiki_dir, monkeypatch)
    G.sign_in(client, "alice")
    for url, first in (("/page/_deleted", "Deleted Pages"), ("/uncommitted", "Uncommitted Changes"),
                       ("/page/main/plans?from=uncommitted", "Uncommitted Changes")):
        row = G.crumbs(client.get(url, headers=HOST).get_data(as_text=True))
        assert row.startswith(f"› {first}"), (url, row)
    body = client.get("/page/main/plans?from=uncommitted", headers=HOST).get_data(as_text=True)
    assert '<a href="/uncommitted">Uncommitted Changes</a>' in body


def test_who_is_outside_the_main_space_gets_no_crumb_of_it(client, git_wiki_dir, monkeypatch):
    """Who is in a space but not in the main space (titled) sees no crumb
    of the main space, nor its title, on their space's pages, on a page not
    made yet or on a built-in view."""
    wiki = M.make_wiki(git_wiki_dir, monkeypatch, "title = Handbook\n" + M.NARROWED)
    (wiki / layout.member_list("cakes")).write_text("members = bob:owns\n")
    write_page(wiki, layout.space("cakes", "sponge"), "# Sponge\n")
    M.sign_in(client, "bob")
    for url in (f"/page/{layout.space('cakes', 'sponge')}", "/edit/main/not-made-yet", "/page/_deleted", "/page/main/wiki-guide"):
        body = client.get(url, headers=HOST).get_data(as_text=True)
        row = G.crumbs(body) if '<div class="breadcrumb"' in body else ""   # not made yet: no editor, no row
        assert "main space" not in row.lower() and "Handbook" not in row, (url, row)
        assert row or url == "/edit/main/not-made-yet", url
    body = client.get(f"/page/{layout.space('cakes', 'sponge')}", headers=HOST).get_data(as_text=True)
    assert 'href="/folder/main"' not in body.split('<div class="breadcrumb"', 1)[1].split("</div>", 1)[0]


def test_new_page_here_makes_it_in_the_folder(client, wiki_dir):
    recipes(wiki_dir)
    form = client.get("/new?in=main/recipes/cakes", headers=HOST).get_data(as_text=True)
    assert 'name="in" value="main/recipes/cakes"' in form
    resp = client.post("/new", data={"slug": "Carrot Cake", "in": "main/recipes/cakes"}, headers=HOST)
    assert resp.status_code == 302 and resp.headers["Location"] == "/edit/main/recipes/cakes/carrot-cake"
    assert (wiki_dir / "main/recipes/cakes/carrot-cake.md").read_text().startswith("# Carrot Cake")
    # A folder the form can't name (none there) is left out of it.
    assert 'name="in"' not in client.get("/new?in=main/nothing", headers=HOST).get_data(as_text=True)


def test_a_spaces_top_is_its_first_folder(client, git_wiki_dir, monkeypatch):
    """A made space's top, dev, and a personal one's, each named by
    its place; the main space's top is its folder main. A viewer is offered
    no New page here."""
    wiki = G.make_wiki(git_wiki_dir, monkeypatch)
    G.sign_in(client, "alice")   # her space's store made: a folder there before it would be no store
    (wiki / layout.own("alice", "notes")).mkdir()
    (wiki / layout.own("alice", "notes/own.md")).write_text("# Own\n")
    dev = client.get(f"/folder/{layout.space("dev")}", headers=HOST).get_data(as_text=True)
    assert "<h1>[people Shared] dev</h1>" in say.signs(dev) and f"Diary {G.SECRET}" in dev and f'href="/new?in={layout.space("dev")}"' in dev
    own = client.get(f"/folder/{layout.own("alice")}", headers=HOST).get_data(as_text=True)
    assert "<h1>[private] Private</h1>" in say.signs(own) and rows(own, "folders") == ["[folder] notes 1 page"]
    notes = client.get(f"/page/{layout.own("alice", "notes/own")}", headers=HOST).get_data(as_text=True)
    assert f'<a href="/folder/{layout.own("alice")}">[private] Private</a>' in say.signs(notes) and f'<a href="/folder/{layout.own("alice", "notes")}" class="crumb-folder">Notes</a>' in notes
    top = client.get("/folder/main", headers=HOST).get_data(as_text=True)
    assert "spaces" not in "".join(rows(top, "folders")) and "Plans" in "".join(rows(top, "pages"))
    assert client.get("/folder/spaces", headers=HOST).status_code == 404
    G.sign_in(client, "vera")
    viewer = client.get(f"/folder/{layout.space("dev")}", headers=HOST).get_data(as_text=True)
    assert f"Diary {G.SECRET}" in viewer and "New page here" not in viewer


def test_a_page_read_but_not_found_leads_to_no_folder(client, git_wiki_dir, monkeypatch):
    """A page of the main space the wiki's guide pulls in, read by a user
    outside the narrowed main space, who doesn't find it in a list: its
    folder crumb is no link to a folder view that answers them 404."""
    from tests import test_main_space as M
    wiki = M.make_wiki(git_wiki_dir, monkeypatch)
    (wiki / "main/wiki-guide.md").write_text(M.GUIDE + "\n@style/rules.md\n")
    write_page(wiki, "main/style/rules", "# Rules\n\nShort.\n")
    M.sign_in(client, "bob")
    body = client.get("/page/main/style/rules", headers=HOST).get_data(as_text=True)
    assert ">Style<" in body and client.get("/folder/main/style", headers=HOST).status_code == 404
    assert 'href="/folder/main/style"' not in body


def test_new_page_here_whatever_the_guide_pulls_in(client, git_wiki_dir, monkeypatch):
    """A folder where the wiki's guide pulls in a page x: an editor is
    offered New page here all the same, a page there being theirs to make."""
    wiki = G.make_wiki(git_wiki_dir, monkeypatch)
    (wiki / "main/wiki-guide.md").write_text("# Guide\n\n@recipes/x.md\n")
    write_page(wiki, "main/recipes/bread", "# Bread\n")
    G.sign_in(client, "bob")
    assert 'href="/new?in=main/recipes"' in client.get("/folder/main/recipes", headers=HOST).get_data(as_text=True)
    assert client.post("/new", data={"slug": "Rye", "in": "main/recipes"}, headers=HOST).status_code == 302


def test_a_page_not_made_yet_leads_to_no_empty_folder(client, wiki_dir):
    """The editor of a page not made yet, in a folder that holds nothing:
    that folder's crumb is a word, not a link to a view that answers 404;
    the folder above, which holds pages, still leads to its view."""
    recipes(wiki_dir)
    body = client.get("/edit/main/recipes/soups/tomato", headers=HOST).get_data(as_text=True)
    assert client.get("/folder/main/recipes/soups", headers=HOST).status_code == 404
    assert ">Soups<" in body and 'href="/folder/main/recipes/soups"' not in body
    assert '<a href="/folder/main/recipes" class="crumb-folder">Recipes</a>' in body
