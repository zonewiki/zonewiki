"""A request that needs no login (a login, an OAuth call) isn't counted as
running: one whose body never ends holds no change of the settings or of a
member list back, and the login answers from the one set it began with
(docs/spec/users.md, How reloading works)."""

import copy
import socket
import time

import pytest

from tests.conftest import HOST
from tests.test_config import config, login, signed_in, until, user, write  # noqa: F401
from tests.test_group_lists import sign_in, wiki  # noqa: F401
from tests.test_spaces_own import set_members


def _stalled(client, path, body, length=1000):
    """A POST to path, anonymous, whose body stops after body (of length)."""
    server = client.live.ensure()
    s = socket.create_connection((server.host, server.port))
    s.sendall((f"POST {path} HTTP/1.1\r\nHost: {HOST['Host']}\r\n"
               f"Content-Type: application/x-www-form-urlencoded\r\nContent-Length: {length}\r\n\r\n{body}").encode())
    time.sleep(0.3)  # the server reads the headers and the route waits for the rest
    return s


def _stalls(client):
    return [_stalled(client, "/login", "username=a"), _stalled(client, "/oauth/token", "grant_type=a")]


def test_a_stalled_login_holds_no_settings_change_back(client, config):
    login(client, "alice", "alice-pw")
    assert signed_in(client)
    socks = _stalls(client)
    write(config, user("bob", "bob-pw"))
    assert until(lambda: not signed_in(client), timeout=1)
    for s in socks:
        s.close()


def test_a_stalled_login_holds_no_member_change_back(client, wiki):
    def sees():
        return "/spaces/garden/" in client.get("/spaces", headers=HOST).get_data(as_text=True)
    alice = copy.copy(client)
    alice.cookies = {}
    sign_in(alice, "alice")
    assert alice.post("/spaces", data={"name": "garden", "members": "alice:owns, bob:writes"}, headers=HOST).status_code < 400
    sign_in(client, "bob")
    assert until(sees)
    socks = _stalls(client)
    assert set_members(alice, "garden", "alice:owns").status_code < 400
    assert until(lambda: not sees(), timeout=1)
    for s in socks:
        s.close()


def _answer(s):
    data = b""
    while b"\r\n\r\n" not in data:
        chunk = s.recv(4096)
        if not chunk:
            break
        data += chunk
    head = data.split(b"\r\n\r\n")[0].decode()
    status = int(head.split()[1])
    cookie = next((line.split(":", 1)[1].strip().split(";")[0] for line in head.split("\r\n")
                   if line.lower().startswith("set-cookie:") and "session=" in line), "")
    return status, cookie


@pytest.mark.parametrize("change", ["removed", "password"])
def test_a_login_racing_a_change_makes_no_session_the_change_ended(client, config, change):
    """The login began under the settings before, and its form comes once
    the change is in effect: it signs in under the ones before or fails
    under the new ones; a session it makes doesn't work under the new."""
    login(client, "alice", "alice-pw")
    assert signed_in(client)
    body = "username=alice&password=alice-pw"
    s = _stalled(client, "/login", body[:10], len(body))
    write(config, user("bob", "bob-pw") if change == "removed" else user("alice", "new-pw"))
    assert until(lambda: not signed_in(client), timeout=1)
    s.sendall(body[10:].encode())
    status, cookie = _answer(s)
    s.close()
    assert status in (200, 302)
    if status == 302:
        other = copy.copy(client)
        other.cookies = dict([cookie.split("=", 1)])
        assert not signed_in(other)
