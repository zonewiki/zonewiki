"""The move into spaces/ (The move into spaces/ in docs/spec/deployment.md):
a wiki with users that an earlier Zonewiki kept, alice's pages in
private/alice/ and the group dev's in groups/dev/, is moved at the first
start into spaces/~alice/ and spaces/dev/. Its pages and uploads are
served at the new addresses to who sees them and to no one else, and the
old addresses lead nowhere."""

import subprocess

import pytest

from tests import settings
from tests.conftest import HOST

USERS = {name: (f"{name}-pw", "") for name in ("alice", "bob")}


def git(wiki, *args):
    return subprocess.run(["git", *args], cwd=wiki, capture_output=True, text=True, check=True,
                          env=settings.GIT_ENV).stdout.strip()


@pytest.fixture()
def wiki(git_wiki_dir, monkeypatch):
    """alice (in dev) and bob; alice's plan and photo in private/alice/,
    dev's roadmap and chart in groups/dev/, the home linking both, all
    committed in format 1."""
    monkeypatch.setattr(settings, "USERS", dict(USERS))
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"groups": "dev"}})
    w = git_wiki_dir
    files = {
        "private/alice/plan.md": "# Plan\n\n![photo](/private/alice/_assets/photo.png)\n",
        "private/alice/_assets/photo.png": "alice's photo",
        "groups/dev/roadmap.md": "# Roadmap\n\n![chart](/groups/dev/_assets/chart.png)\n",
        "groups/dev/_assets/chart.png": "dev's chart",
        "index.md": "# Home\n\n[[groups/dev/roadmap]]\n",
    }
    for rel, text in files.items():
        (w / rel).parent.mkdir(parents=True, exist_ok=True)
        (w / rel).write_text(text)
    assert (w / ".zone-format").read_text() == "1\n"
    git(w, "add", "-A")
    git(w, "commit", "-q", "-m", "An earlier wiki")
    return w


def sign_in(client, name):
    client.post("/logout", headers=HOST)
    assert client.post("/login", data={"username": name, "password": USERS[name][0]}, headers=HOST).status_code == 302
    return client


NEW = {"alice": ["/page/spaces/~alice/plan", "/spaces/~alice/_assets/photo.png", "/spaces/%7Ealice/_assets/photo.png",
                 "/page/spaces/dev/roadmap", "/spaces/dev/_assets/chart.png"]}
OLD = ["/page/private/alice/plan", "/private/alice/_assets/photo.png", "/page/groups/dev/roadmap", "/groups/dev/_assets/chart.png"]


def test_the_first_start_moves_them_into_spaces(wiki, client):
    sign_in(client, "alice")
    assert client.get("/page/index", headers=HOST).status_code == 200   # the start has happened
    assert (wiki / ".zone-format").read_text() == "2\n"
    assert not (wiki / "private").exists() and not (wiki / "groups").exists()
    assert git(wiki, "log", "-1", "--format=%an|%s") == "Zonewiki|Move the users' and the groups' folders into spaces/"
    assert git(wiki, "status", "--porcelain") == ""
    assert "/spaces/~alice/_assets/photo.png" in (wiki / "spaces/~alice/plan.md").read_text()
    assert "[[spaces/dev/roadmap" in (wiki / "index.md").read_text()


def test_their_new_addresses_are_theirs_alone(wiki, client):
    sign_in(client, "alice")
    for url in NEW["alice"]:
        assert client.get(url, headers=HOST).status_code == 200, url
    page = client.get("/page/spaces/~alice/plan", headers=HOST).get_data(as_text=True)
    assert "/spaces/~alice/_assets/photo.png" in page
    assert client.get("/spaces/~alice/_assets/photo.png", headers=HOST).get_data() == b"alice's photo"
    sign_in(client, "bob")
    for url in NEW["alice"]:
        assert client.get(url, headers=HOST).status_code == 404, url


@pytest.mark.parametrize("who", ["alice", "bob"])
def test_the_old_addresses_lead_nowhere(wiki, client, who):
    sign_in(client, who)
    for url in OLD:
        assert client.get(url, headers=HOST).status_code == 404, url
