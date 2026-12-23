"""Getting started (docs/spec/routes.md, Getting started): the wiki's home
page with nothing below its title shows a panel with the ways in, to who
may change it; Add example pages writes the tour and a line on the home
page in one commit, which one undo takes back."""

import subprocess

import pytest

from tests import layout, settings
from tests.conftest import HOST, write_page

pytestmark = pytest.mark.skipif(not settings.GIT_ENABLED, reason="git not installed")

USERS = {name: (f"{name}-pw", "") for name in ("alice", "dana", "vera")}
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


def sign_in(client, name):
    client.post("/logout", headers=HOST)
    assert client.post("/login", data={"username": name, "password": USERS[name][0]}, headers=HOST).status_code == 302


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
    assert 'class="getting-started"' in body and 'href="/admin/users#new"' not in body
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
