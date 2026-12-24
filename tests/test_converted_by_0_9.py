"""A wiki that Zonewiki 0.9's zonewiki format changed to format 4 (What the
change to format 4 left in docs/spec/deployment.md) starts with this one,
as it is, each page for whom it was, and a start changes nothing of what
the change left.

data/wiki-from-0.9.tar.gz is such a folder as that command left it (0.9 at
574d1bed, run with --rename ops=operations): alice (an admin), bob and
carol; the spaces dev (alice, bob), operations (carol) and alice's private
diary, uploads, a task and a watch; the archive, the last-change tables
and the redirects beside them. Only git's sample hooks are left out."""

import json
import subprocess
import tarfile
from pathlib import Path

import pytest

from tests import goserver, settings
from tests.conftest import HOST
from tests.goserver import GoClient

READERS = {"main/index": {"alice", "bob", "carol"}, "dev/roadmap": {"alice", "bob"}, "operations/notes": {"carol"},
           "~/alice/home/plan": {"alice"}, "~/alice/diary/day": {"alice"}}
REPOS = ("main", "dev", "operations", "~/alice/home", "~/alice/diary", "~/bob/home", "~/carol/home")


@pytest.fixture()
def converted(monkeypatch, tmp_path_factory):
    wiki = tmp_path_factory.mktemp("converted") / "wiki"
    with tarfile.open(Path(__file__).parent / "data/wiki-from-0.9.tar.gz") as t:
        t.extractall(wiki, filter="tar")
    config = (wiki / ".zone/config").read_text(encoding="utf-8")
    monkeypatch.setattr(settings, "ZONE_DATA", wiki)
    monkeypatch.setattr(settings, "USERS", {name: (f"{name}-pw", "") for name in ("alice", "bob", "carol")})
    monkeypatch.setattr(goserver, "config_text", lambda: config)   # the settings file it has
    return wiki


def converted_git(wiki, repo, *args):
    return subprocess.run(["git", *args], cwd=wiki / repo, capture_output=True, text=True, check=True, env=settings.GIT_ENV).stdout


def converted_files(wiki):
    """Every file outside the spaces' repositories, the archive's among
    them, and each page and upload. Not what 0.9 writes in such a wiki as
    well: the users' task files (My tasks' tabs, one written by hand put as
    Zonewiki writes it) and bob's watch, which notes what he opens."""
    files = {p.relative_to(wiki).as_posix(): p.read_bytes() for p in wiki.rglob("*") if p.is_file()}
    return {rel: b for rel, b in files.items() if rel.startswith(".zone/archive/")
            or "/.git/" not in rel and "/home/_tasks/" not in rel and rel != ".zone/watch/bob.json"}


def test_a_wiki_that_0_9_changed_starts_and_keeps_what_the_change_left(converted, tmp_path_factory):
    files = converted_files(converted)
    heads = {repo: converted_git(converted, repo, "rev-parse", "HEAD").strip() for repo in REPOS}
    assert {".zone/format", ".zone-format", ".zone/repos", ".zone/last-change/dev.json", ".zone/format.lock",
            ".zone/archive/before-format-4/about.json", ".zone/archive/before-format-4/git/HEAD"} <= files.keys()
    seen = {}
    with GoClient(tmp_path_factory.mktemp("go") / "converted.log") as c:
        c.live.ensure()
        for name in settings.USERS:
            c.post("/logout", headers=HOST)
            assert c.post("/login", data={"username": name, "password": f"{name}-pw"}, headers=HOST).status_code == 302
            for page in READERS:
                status = c.get(f"/page/{page}", headers=HOST).status_code
                assert status in (200, 404), (name, page, status)
                if status == 200:
                    seen.setdefault(page, set()).add(name)
            for path in ("archive/before-format-4/tree/index.md", "last-change/dev.json"):
                assert c.get(f"/.zone/{path}", headers=HOST).status_code == 404, (name, path)
    assert seen == READERS
    now = converted_files(converted)
    assert {rel: now.get(rel) for rel in files} == files
    for repo, head in heads.items():   # its history goes on from the commit the change gave it, with task files alone
        assert converted_git(converted, repo, "status", "--porcelain") == "", repo
        since = converted_git(converted, repo, "diff", "--name-only", head, "HEAD").split()
        assert all(repo.endswith("/home") and path.startswith("_tasks/") for path in since), (repo, since)
        converted_git(converted, repo, "merge-base", "--is-ancestor", head, "HEAD")
    made = {rel for rel in now.keys() - files.keys() if not rel.startswith(".zone/")}
    assert not made, "a start writes beside the wiki's files"
    assert "Call the bank" in (converted / "~/alice/home/_tasks/tasks.json").read_text()
    assert "dev/roadmap" in json.loads((converted / ".zone/watch/bob.json").read_text())["watch"]
