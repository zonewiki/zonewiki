"""The names Spaces sends for a member list's completion (docs/spec/users.md,
Making and managing a space): the users a task can be assigned to, as the
task app's @ offers them, and the asker's own groups, an admin every group;
nothing in sharing mode, to a viewer or to who isn't signed in.

alice is in family, carol in dev, dana an admin, vera a viewer, dave
disabled. An admin is offered every user an entry may name."""

import re

import pytest

from tests import settings
from tests.conftest import HOST
from tests.test_spaces_own import USERS, page, sign_in


@pytest.fixture()
def wiki(git_wiki_dir, monkeypatch):
    monkeypatch.setattr(settings, "USERS", {**USERS, "dave": ("dave-pw", "dave-token")})
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"groups": "family"}, "carol": {"groups": "dev"},
                                                    "dana": {"role": "admin"}, "vera": {"role": "viewer"},
                                                    "dave": {"disabled": "yes"}})
    return git_wiki_dir


def names(text):
    """The users and groups the page offers to complete, None where it offers none."""
    users = re.search(r'data-member-users="([^"]*)"', text)
    groups = re.search(r'data-member-groups="([^"]*)"', text)
    if not users and not groups:
        return None
    return users.group(1).split(), groups.group(1).split()


def test_a_member_is_offered_the_assignable_users_and_their_own_groups(client, wiki):
    text = page(sign_in(client, "alice"))
    assert names(text) == (["alice", "bob", "carol", "dana"], ["family"])
    assert "data-member-all" not in text


def test_an_admin_is_offered_every_user_and_group(client, wiki):
    text = page(sign_in(client, "dana"))
    assert names(text) == (["alice", "bob", "carol", "dana", "dave", "vera"], ["dev", "family"])
    assert "data-member-all" in text


def test_no_names_in_sharing_mode_to_a_viewer_or_signed_out(client, wiki):
    assert names(page(sign_in(client, "alice")))
    client.set_cookie("zone-sharing", "1")
    assert names(page(client)) is None
    client.delete_cookie("zone-sharing")
    assert names(page(sign_in(client, "vera"))) is None
    client.post("/logout", headers=HOST)
    assert names(page(client)) is None
