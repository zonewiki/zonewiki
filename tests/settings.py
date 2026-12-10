"""The settings the tests give Zonewiki (tests/goserver.py): the deployment's
as the server's environment and flags, the wiki's in its settings file
(.zone/config). A test patches them here (monkeypatch.setattr(settings,
"PASSWORD", "pw")); the server restarts with them before its next
request. A few values are typed as Zonewiki parses them (HOSTS a set of names,
noshare as NOSHARE_TAGS and NOSHARE_FOLDERS); passwords and tokens plain,
goserver.py writes their hashes."""

import os
import shutil
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent

ZONE_DATA: Path = Path("/nonexistent")   # each test's wiki (conftest's wiki_dir)
ZONE_BUILD = "test"
PASSWORD = ""
# The MCP token: TEST_USER's while USERS has them, else the wiki's.
MCP_TOKEN = ""
# Users: name → (password, MCP token or ""); the settings file gets their
# hashes (goserver.py). By default one admin, TEST_USER, whom the client
# signs in at its first request (GoClient); a test that sets its own USERS
# has no TEST_USER and signs in itself. Patch in a new dict, never change
# these in place: they are every test's defaults.
TEST_USER = "tester"
TEST_PASSWORD = "tester-password"
USERS: dict[str, tuple[str, str]] = {TEST_USER: (TEST_PASSWORD, "")}
# More of a user's settings (role, disabled): name → {key: value}.
USER_SETTINGS: dict[str, dict[str, str]] = {TEST_USER: {"role": "admin"}}
# Groups made of groups: group → what it includes ("dev, design"), a
# [group …] section each, after the users.
GROUPS: dict[str, str] = {}
# More of the settings file's text (after the settings above, before the
# users).
CONFIG_FILE = ""
BASE_URL = ""
ZONE_HOST_DATA = ""
QUERY_LOG = False
GIT_REMOTE = ""
# No Host check against the test client's (a test of the check turns it on).
ZONE_ALLOW_REMOTE = True
# No login on purpose (no-login = yes in the settings file), for a test of
# a wiki without users or a password that sets it: without it, such a wiki
# reached like from another device (ZONE_ALLOW_REMOTE) shows /setup.
NO_LOGIN = False
HOSTS: frozenset[str] = frozenset()
NOSHARE_TAGS: frozenset[str] = frozenset({"noshare"})
NOSHARE_FOLDERS: tuple[str, ...] = ()
LOCALE = ""
DATE_FORMAT = ""
# Whether the server finds git on its PATH.
GIT_ENABLED = shutil.which("git") is not None
# Zonewiki's docs (README.md, docs/spec/) for zone_help; None: none there.
DOCS: Path | None = REPO
# The semantic index, a tests.semantic.FakeIndex; None: semantic search off.
SEMANTIC = None
# Extra environment (ZONE_SEMANTIC_SEARCH …).
ENV: dict[str, str] = {}

# The environment of the tests' own git calls: as Zonewiki's, no detached
# maintenance (it would linger as a zombie).
GIT_ENV = {
    **os.environ,
    "GIT_CONFIG_COUNT": "2",
    "GIT_CONFIG_KEY_0": "maintenance.autoDetach", "GIT_CONFIG_VALUE_0": "false",
    "GIT_CONFIG_KEY_1": "gc.autoDetach", "GIT_CONFIG_VALUE_1": "false",
}
