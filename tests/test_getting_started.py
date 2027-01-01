"""Getting started (docs/spec/routes.md, Getting started): the wiki's home
page with nothing below its title shows a panel with the ways in, to who
may change it; Add example pages writes the tour and a line on the home
page in one commit, which one undo takes back."""

import subprocess

import pytest

from tests import layout, settings
from tests.conftest import HOST, sign_in, write_page

pytestmark = pytest.mark.skipif(not settings.GIT_ENABLED, reason="git not installed")

USERS = {name: (f"{name}-pw", f"{name}-token") for name in ("alice", "dana", "vera")}
TOUR = ["tour/index.md", "tour/linking.md", "tour/tasks.md", "tour/writing.md"]


@pytest.fixture()
def wiki(git_wiki_dir):
    """A new wiki's home page: its title and nothing else, committed."""
    write_page(git_wiki_dir, "main/index", "# Home\n\n")
    git(git_wiki_dir, "commit", "-qam", "Create index")
    return git_wiki_dir


@pytest.fixture()
def team(wiki, monkeypatch):
    """alice an editor, dana an admin, vera a viewer."""
    monkeypatch.setattr(settings, "USERS", dict(USERS))
    monkeypatch.setattr(settings, "USER_SETTINGS", {"dana": {"role": "admin"}, "vera": {"role": "viewer"}})
    return wiki


def git(wiki, *args):
    return subprocess.run(["git", *args], cwd=wiki / layout.MAIN, capture_output=True, text=True, check=True,
                          env=settings.GIT_ENV).stdout


def home(client):
    resp = client.get("/page/main/index", headers=HOST)
    assert resp.status_code == 200
    return resp.get_data(as_text=True)


def test_an_empty_home_page_shows_the_panel(client, wiki):
    body = home(client)
    assert 'class="getting-started"' in body
    for href in ('href="/edit/main/index"', 'href="/import"', 'action="/example-pages"', 'href="/assistant"',
                 'href="/help/getting-started"', 'href="/help/writing"'):
        assert href in body, href
    assert 'href="/admin/users#new"' in body      # TEST_USER, an admin, may invite
    assert '<a class="btn" href="/import">Import from Obsidian, DokuWiki or Markdown</a>' in body
    # Shown, never written: the page is as it was.
    assert (wiki / "main/index.md").read_text() == "# Home\n\n"


@pytest.mark.parametrize("text", ["# Home\n\nHello.\n", "Hello.\n", "# Home\n\n- [[garden]]\n"])
def test_a_home_page_that_says_anything_has_none(client, wiki, text):
    write_page(wiki, "main/index", text)
    assert 'class="getting-started"' not in home(client)


def test_frontmatter_alone_is_still_empty(client, wiki):
    write_page(wiki, "main/index", "---\ntags: [home]\n---\n# Home\n")
    assert 'class="getting-started"' in home(client)


def test_only_the_wikis_home_page_shows_it(client, wiki):
    write_page(wiki, "main/empty", "# Empty\n")
    body = client.get("/page/main/empty", headers=HOST).get_data(as_text=True)
    assert 'class="getting-started"' not in body


def test_not_in_sharing_mode(client, wiki):
    client.set_cookie("zone-sharing", "1")
    assert 'class="getting-started"' not in home(client)


def test_who_sees_it_in_a_team(client, team):
    sign_in(client, "alice")
    body = home(client)
    assert 'class="getting-started"' in body and 'href="/admin/users' not in body
    sign_in(client, "dana")
    assert 'href="/admin/users#new"' in home(client)   # an admin may invite
    sign_in(client, "vera")
    assert 'class="getting-started"' not in home(client)   # a viewer changes nothing
    assert client.post("/example-pages", headers=HOST).status_code == 403
    assert not (team / "main/tour").exists()


def test_example_pages_come_in_one_commit_that_one_undo_takes_back(client, wiki):
    head = git(wiki, "rev-parse", "HEAD").strip()
    resp = client.post("/example-pages", headers=HOST)
    assert resp.status_code == 303 and resp.headers["Location"] == "/page/main/tour/index"
    assert sorted(p.relative_to(wiki / "main").as_posix() for p in (wiki / "main/tour").glob("*.md")) == TOUR
    assert (wiki / "main/index.md").read_text() == "# Home\n\n- [[tour/index|A tour of Zonewiki]]\n"
    assert git(wiki, "log", "--format=%s", f"{head}..HEAD").splitlines() == ["Add the example pages"]
    assert sorted(git(wiki, "show", "--name-only", "--format=", "HEAD").split()) == ["index.md", *TOUR]
    # The home page says something now: the panel is gone.
    assert 'class="getting-started"' not in home(client)
    # Every page of the tour shows, and its links lead to pages there are.
    for page in TOUR:
        slug = page.removesuffix(".md")
        assert client.get(f"/page/main/{slug}", headers=HOST).status_code == 200, slug
    # One undo takes all of it back, the home page's line too.
    sha = git(wiki, "rev-parse", "HEAD").strip() + "@" + layout.MAIN
    assert client.post("/changes/undo", data={"sha": sha}, headers=HOST).status_code == 303
    assert not list((wiki / "main/tour").glob("*.md"))
    assert (wiki / "main/index.md").read_text() == "# Home\n\n"
    assert 'class="getting-started"' in home(client)


def test_a_second_click_opens_the_tour_as_it_is(client, wiki):
    client.post("/example-pages", headers=HOST)
    write_page(wiki, "main/tour/index", "# Mine now\n")
    head = git(wiki, "rev-parse", "HEAD").strip()
    resp = client.post("/example-pages", headers=HOST)
    assert resp.status_code == 303 and resp.headers["Location"] == "/page/main/tour/index"
    assert (wiki / "main/tour/index.md").read_text() == "# Mine now\n"
    assert git(wiki, "rev-parse", "HEAD").strip() == head


def test_the_tours_links_lead_somewhere(client, wiki):
    client.post("/example-pages", headers=HOST)
    for page in TOUR:
        text = (wiki / "main" / page).read_text()
        for target in ("tour/index", "tour/writing", "tour/linking", "tour/tasks"):
            if f"[[{target}" in text:
                assert (wiki / f"main/{target}.md").exists(), target
    # The one link meant to lead nowhere, to show a page made from its link.
    assert "[[tour/my-first-page]]" in (wiki / "main/tour/linking.md").read_text()


# ── On the private home, while nobody is in the main space ───────────────────

@pytest.fixture()
def alone(team):
    """The team's wiki, with nobody in its main space."""
    path = team / layout.member_list("main")
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text("members =\n")
    return team


def private_home(client, who):
    """who, signed in, led from / to their private home: its text."""
    sign_in(client, who)
    resp = client.get("/", headers=HOST)
    assert resp.headers["Location"] == "/private"
    resp = client.get("/private", headers=HOST)
    assert resp.headers["Location"] == f"/page/~/{who}/home/index"
    resp = client.get(resp.headers["Location"], headers=HOST)
    assert resp.status_code == 200
    return resp.get_data(as_text=True)


def test_an_admins_private_home_has_the_panel_while_nobody_is_in_main(client, alone):
    body = private_home(client, "dana")
    assert "This is your private home page: only you see it." in body
    for part in ('href="/import?for=private"', 'name="for" value="private"', 'href="/help/getting-started"',
                 'href="/spaces#main-space"', 'href="/admin/users#new"'):
        assert part in body, part
    assert 'class="space-import"' not in body    # the panel offers the import
    assert '<option value="private" selected' in client.get("/import?for=private", headers=HOST).get_data(as_text=True)
    # A viewer has no private home, and none is made: / opens Spaces.
    sign_in(client, "vera")
    assert client.get("/", headers=HOST).headers["Location"] == "/spaces"
    assert client.get("/spaces", headers=HOST).status_code == 200
    assert not (alone / "~/vera/home/index.md").exists()
    # No admin: as before, the import alone, and no way to the main space.
    body = private_home(client, "alice")
    assert 'class="space-import"' in body
    assert 'class="getting-started"' not in body and "main-space" not in body


def test_example_pages_of_the_private_home_are_its_users_alone(client, alone):
    private_home(client, "dana")
    mine = alone / "~/dana/home"
    before = (mine / "index.md").read_text()
    resp = client.post("/example-pages", data={"for": "private"}, headers=HOST)
    assert resp.status_code == 303 and resp.headers["Location"] == "/page/~/dana/home/tour/index"
    assert sorted(p.relative_to(mine).as_posix() for p in (mine / "tour").glob("*.md")) == TOUR
    assert (mine / "index.md").read_text() == before + "- [[tour/index|A tour of Zonewiki]]\n"
    assert 'class="getting-started"' not in private_home(client, "dana")
    # Their links to each other lead to each other there.
    for page, to in (("index", "tour/index"), ("tour/index", "tour/writing"), ("tour/index", "tour/linking"),
                     ("tour/index", "tour/tasks"), ("tour/writing", "tour/linking"), ("tour/linking", "tour/writing")):
        body = client.get(f"/page/~/dana/home/{page}", headers=HOST).get_data(as_text=True)
        assert f'href="/page/~/dana/home/{to}"' in body, (page, to)
    # Nobody else's, and nothing in the main space.
    assert not (alone / "main/tour").exists() and (alone / "main/index.md").read_text() == "# Home\n\n"
    sign_in(client, "alice")
    assert client.get("/page/~/dana/home/tour/index", headers=HOST).status_code == 404
    # One undo takes them back.
    sign_in(client, "dana")
    sha = subprocess.run(["git", "rev-parse", "HEAD"], cwd=mine, capture_output=True, text=True, check=True,
                         env=settings.GIT_ENV).stdout.strip()
    assert client.post("/changes/undo", data={"sha": f"{sha}@~/dana/home"}, headers=HOST).status_code == 303
    assert not list((mine / "tour").glob("*.md")) and (mine / "index.md").read_text() == before


def test_a_private_panel_sent_after_main_was_filled_writes_nothing_there(client, team):
    """The form still open when somebody came into the main space."""
    assert 'class="getting-started"' not in private_home_page(client, "dana")
    resp = client.post("/example-pages", data={"for": "private"}, headers=HOST)
    assert resp.headers["Location"] == "/page/~/dana/home/tour/index"
    assert not (team / "main/tour").exists() and (team / "main/index.md").read_text() == "# Home\n\n"


def private_home_page(client, who):
    """who's private home, opened by its own address: / leads elsewhere."""
    sign_in(client, who)
    return client.get(client.get("/private", headers=HOST).headers["Location"], headers=HOST).get_data(as_text=True)


def test_move_to_wiki_names_where_no_folder_leads(client, alone):
    private_home(client, "alice")
    note = "~/alice/home/2026-01-02_10-00-00_idea"
    write_page(alone, note, "# Idea\n")
    body = client.get(f"/page/{note}", headers=HOST).get_data(as_text=True)
    assert 'data-unnamed="~/alice/home" placeholder="(your private folder)"' in body
    resp = client.post(f"/promote/{note}", data={"folder": "", "name": "Idea"}, headers=HOST)
    assert resp.headers["Location"] == "/page/~/alice/home/idea"
    # Refused, the name taken now: the dialog comes back with that name there.
    write_page(alone, note, "# Idea\n")
    resp = client.post(f"/promote/{note}", data={"folder": "", "name": "Idea"}, headers=HOST)
    assert "promote_to=~%2Falice%2Fhome%2Fidea&" in resp.headers["Location"]
    # An assistant's is held to the private folder's guide.
    write_page(alone, "~/alice/home/AGENTS", "# Mine\n\nShort names.\n")
    resp = client.post("/mcp", headers={**HOST, "Authorization": "Bearer alice-token"}, json={
        "jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": "file_note", "arguments": {"slug": note, "name": "Other"}}})
    assert "=== guide ~/alice/home/AGENTS (id " in resp.get_json()["result"]["content"][0]["text"]
    assert (alone / f"{note}.md").exists()
    # Deleted with no page to go back to: /, which leads home.
    resp = client.post("/delete/~/alice/home/idea", headers=HOST)
    assert resp.headers["Location"] == "/"
