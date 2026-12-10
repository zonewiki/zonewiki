"""The API tests' client (tests/goserver.py): who it is, and what the
server was doing.

A test without users of its own runs as tester, an admin, signed in at its
client's first request; the MCP token it sets (settings.MCP_TOKEN) is
tester's. A test that names its own users has no tester and signs in
itself, and its MCP token is the wiki's, as before.

An answer that never comes, or is cut off, fails its test with an error
from Python's HTTP client that names no cause, and the server's log is
gone with the test's folder. The client adds to that error whether the
server still runs and how its log ends, so a failure seen once on a busy
machine can be told from what it leaves behind.
"""

import pytest

from tests import settings
from tests.conftest import HOST
from tests.goserver import config_text, token_hash


def test_an_answer_that_never_comes_says_what_the_server_did(client):
    assert client.get("/", headers=HOST).status_code in (200, 302)
    server = client.live.server
    server.proc.kill()
    server.proc.wait()
    with pytest.raises(OSError) as failed:
        client.get("/", headers=HOST)
    note, = failed.value.__notes__
    assert note.startswith("GET / wasn't answered whole: the server") and "has ended with" in note and "Its log ends:" in note


def test_the_client_is_tester_an_admin_signed_in(client):
    assert client.get("/admin/users", headers=HOST).status_code == 200
    resp = client.post("/api/notes", data={"title": "Mine"}, headers=HOST)
    assert resp.get_json()["slug"].startswith("spaces/~/tester/"), resp.data


def test_the_sign_in_outlasts_a_restart_and_a_sign_out_stays(client, monkeypatch):
    assert client.get("/page/index", headers=HOST).status_code == 200
    monkeypatch.setattr(settings, "LOCALE", "de-AT")   # a restart
    assert client.get("/admin/users", headers=HOST).status_code == 200
    client.post("/logout", headers=HOST)
    assert client.get("/page/index", headers=HOST).status_code == 302


def test_with_users_of_its_own_a_test_signs_in_itself(client, monkeypatch):
    monkeypatch.setattr(settings, "USERS", {"alice": ("alice-pw", "")})
    assert client.get("/page/index", headers=HOST).status_code == 302
    assert "[user tester]" not in config_text()


def section(text, name):
    return text.partition(f"[user {name}]\n")[2].partition("\n[")[0]


def test_the_mcp_token_is_testers(client, monkeypatch):
    monkeypatch.setattr(settings, "MCP_TOKEN", "test-token")
    text = config_text()
    assert "mcp-token" not in text.partition("\n[user ")[0]
    assert f"mcp-token = {token_hash('test-token')}\n" in section(text, "tester")
    resp = client.post("/mcp", headers={**HOST, "Authorization": "Bearer test-token"}, json={
        "jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": "list_pages", "arguments": {}}})
    assert resp.status_code == 200 and not resp.get_json()["result"]["isError"], resp.data


def test_without_tester_the_mcp_token_is_the_wikis(monkeypatch):
    monkeypatch.setattr(settings, "MCP_TOKEN", "test-token")
    monkeypatch.setattr(settings, "USERS", {"alice": ("alice-pw", "")})
    text = config_text()
    assert f"mcp-token = {token_hash('test-token')}\n" in text.partition("\n[user ")[0]
    assert "mcp-token" not in section(text, "alice")


def test_a_sign_in_without_a_session_fails_loudly(client, monkeypatch):
    """A sign-in answered with a redirect but no session (as /login answers
    where no login is on) fails the test, never runs it signed out."""
    from tests.goserver import GoClient
    monkeypatch.setattr(GoClient, "post", lambda self, path, **kw: self.get("/", headers=HOST))
    with pytest.raises(AssertionError, match="sign-in"):
        client.get("/page/index", headers=HOST)


def test_users_of_its_own_after_the_first_request_leave_tester_signed_out(client, monkeypatch):
    assert client.get("/admin/users", headers=HOST).status_code == 200
    monkeypatch.setattr(settings, "USERS", {"alice": ("alice-pw", "")})
    monkeypatch.setattr(settings, "USER_SETTINGS", {})
    assert client.get("/page/index", headers=HOST).status_code == 302   # tester's session refused
