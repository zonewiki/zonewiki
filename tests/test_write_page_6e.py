"""The test helpers of a repository per space (tests/conftest.py), held to
what the server does with what they write."""

import pytest

from tests import layout
from tests import settings
from tests.conftest import HOST, write_page

pytestmark = pytest.mark.skipif(not settings.GIT_ENABLED, reason="git not installed")


def test_a_page_written_in_a_new_space_reads_at_once(client, git_wiki_dir):
    """write_page making a space's repository while the server runs returns
    once the server has taken it up (it reads .zone/repos again at most
    once a second, ReloadEvery): the next request finds the page."""
    import time
    (git_wiki_dir / layout.member_list("dev")).write_text(f"members = {settings.TEST_USER}:owns\n")
    time.sleep(1.1)
    client.get("/", headers=HOST)   # the space's file taken up: the server's next look is a second away
    write_page(git_wiki_dir, "dev/x", "# X\n")
    assert client.get("/page/dev/x", headers=HOST).status_code == 200
