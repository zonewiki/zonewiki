"""The test helpers of a repository per space (tests/conftest.py), held to
what the server does with what they write."""

import time

import pytest

from tests import layout
from tests import settings
from tests.conftest import HOST, make_space_repo, sign_in, write_page
from tests.test_privacy import git

pytestmark = pytest.mark.skipif(not settings.GIT_ENABLED, reason="git not installed")


def test_a_folder_made_by_hand_opens_at_the_request_after_its_repository_is_made(client, git_wiki_dir, monkeypatch):
    """A space's folder put there by hand, with a page and no repository,
    can't be read by who is in the space (500); to who isn't there is none,
    before and after (404). Made a repository on .zone/repos, it is opened
    by the next request for it, without a restart, not only once the server
    reads that list again (Go's TestReposChangeRefreshesKeys holds that)."""
    monkeypatch.setattr(settings, "USERS", {**settings.USERS, "bob": ("bob-pw", "bob-token")})
    client.live.ensure()
    server = client.live.server
    (git_wiki_dir / layout.member_list("dev")).write_text(f"members = {settings.TEST_USER}:owns\n")
    (git_wiki_dir / "dev").mkdir()
    (git_wiki_dir / "dev/x.md").write_text("# X\n")

    def status():
        return client.get("/page/dev/x", headers=HOST).status_code

    end = time.monotonic() + 5
    while (got := status()) == 404 and time.monotonic() < end:    # until the space's file is taken up
        time.sleep(0.05)
    assert got == 500
    sign_in(client, "bob")
    assert status() == 404
    sign_in(client, settings.TEST_USER)
    make_space_repo(git_wiki_dir, "dev")
    assert status() == 200
    sign_in(client, "bob")
    assert status() == 404
    assert client.live.server is server, "started again"


def test_a_page_written_in_a_new_space_reads_at_once(client, git_wiki_dir):
    """write_page making a space's repository while the server runs returns
    once the server has it: the next request finds the page, and the page
    is a change in the repository, uncommitted. What the settings file says
    by then stays."""
    config = git_wiki_dir / ".zone/config"
    config.write_text(config.read_text() + "\n[group crew]\n")
    (git_wiki_dir / layout.member_list("dev")).write_text(f"members = {settings.TEST_USER}:owns\n")
    write_page(git_wiki_dir, "dev/x", "# X\n")
    assert git(git_wiki_dir / "dev", "status", "--porcelain") == "?? x.md"
    assert client.get("/page/dev/x", headers=HOST).status_code == 200
    assert "[group crew]" in config.read_text()
