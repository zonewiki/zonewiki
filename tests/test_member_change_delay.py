"""A change that takes a write away holds for writes at once (A write
follows a change at once in docs/spec/security.md). A request held open
holds the settings in effect back for up to 10 s (DrainWait): while one of
alice's is, bob, who writes in the space hiring, is refused a write of its
open task within the second Zonewiki takes to look at a file, through the
web and through his assistant, whatever took the write from him. What he
reads, and a write given to him, wait for the swap."""

import copy
import json
import socket
import time

import pytest

from tests import layout, settings
from tests.conftest import HOST
from tests.goserver import password_hash
from tests.test_config import until
from tests.test_group_lists import IDS, USERS, sign_in, wiki  # noqa: F401
from tests.test_narrowed import connect
from tests.test_oauth import change, mcp_error

pytestmark = pytest.mark.skipif(not settings.GIT_ENABLED, reason="git not installed")

SOON = 3    # seconds: within Zonewiki's look at a file, well inside DrainWait's 10


def signed_in(client, who):
    """A client of its own, signed in as who."""
    c = copy.copy(client)
    c.cookies = {}
    return sign_in(c, who)


def title():
    """A title the task hasn't had: a write that changes nothing goes through."""
    return f"Offer for the zebrafinch {time.monotonic()}"


def writes(bob):
    return bob.put(f"/api/tasks/{IDS['open']}", json={"title": title()}, headers=HOST).status_code == 200


def members(wiki, text):
    (wiki / layout.member_list("hiring")).write_text(f"members = {text}\n")


def held(client):
    """A request of alice's held open, its body never ending: the settings
    in effect wait for it. Closing the socket ends it."""
    alice = signed_in(client, "alice")
    server = client.live.ensure()
    s = socket.create_connection((server.host, server.port))
    cookie = "; ".join(f"{k}={v}" for k, v in alice.cookies.items())
    s.sendall((f"PUT /api/tasks/{IDS['open']} HTTP/1.1\r\nHost: {HOST['Host']}\r\nCookie: {cookie}\r\n"
               "Content-Type: application/json\r\nContent-Length: 1000\r\n\r\n{\"title\": ").encode())
    time.sleep(0.3)
    return s


def bob_writing(client, wiki):
    members(wiki, "alice:owns, bob:writes")
    bob = signed_in(client, "bob")
    assert until(lambda: writes(bob))
    return bob


def by_admin(client, path, **form):
    assert signed_in(client, "dana").post(path, data=form, headers=HOST).status_code < 400


CHANGES = {
    "lowered to read": lambda client, wiki: members(wiki, "alice:owns, bob:reads"),
    "taken off": lambda client, wiki: members(wiki, "alice:owns"),
    "the space ended": lambda client, wiki: members(wiki, "alice:owns, bob:writes\nended = yes"),
    "a viewer": lambda client, wiki: by_admin(client, "/admin/users/bob/role", role="viewer"),
    "removed": lambda client, wiki: by_admin(client, "/admin/users/bob/remove"),
    "users given up for a password":
        lambda client, wiki: (wiki / ".zone" / "config").write_text(f"password = {password_hash('shared-pw')}\n"),
}


@pytest.mark.parametrize("what", list(CHANGES))
def test_a_write_is_refused_at_once_while_a_request_is_held(client, wiki, what):
    bob = bob_writing(client, wiki)
    sock = held(client)
    try:
        start = time.monotonic()
        CHANGES[what](client, wiki)
        assert until(lambda: not writes(bob), timeout=SOON), "bob still writes"
        assert time.monotonic() - start < SOON + 1
        if what == "taken off":
            # What he reads waits for the swap: the request is still held.
            assert IDS["open"] in [t["id"] for t in bob.get("/api/tasks", headers=HOST).get_json()]
    finally:
        sock.close()


def refused(client, access):
    """bob's assistant, with the token access, is refused a write of the task."""
    return mcp_error(client, access, "update_task", id=IDS["open"], title=title(), summary="x")[1]


def test_an_assistants_write_is_refused_at_once(client, wiki):
    bob_writing(client, wiki)
    assert not refused(client, USERS["bob"][1])
    sock = held(client)
    try:
        members(wiki, "alice:owns, bob:reads")
        assert until(lambda: refused(client, USERS["bob"][1]), timeout=SOON)
    finally:
        sock.close()


def test_a_narrowed_connection_writes_no_more_at_once(client, wiki):
    """A connection's limits are kept apart from the settings (.zone/grants)
    and read at each of its requests: one narrowed holds at once too."""
    bob_writing(client, wiki)
    access = connect(client, "bob", USERS["bob"][0])
    assert not refused(client, access)
    gid = json.loads((wiki / ".zone" / "grants").read_text())[0]["id"]
    sock = held(client)
    try:
        assert change(signed_in(client, "bob"), gid, see="private").status_code < 400
        assert until(lambda: refused(client, access), timeout=SOON)
    finally:
        sock.close()


def test_a_write_given_waits_for_the_swap(client, wiki):
    members(wiki, "alice:owns, bob:reads")
    bob = signed_in(client, "bob")
    assert until(lambda: not writes(bob))
    sock = held(client)
    try:
        members(wiki, "alice:owns, bob:writes")
        time.sleep(1.5)
        assert not writes(bob), "a raise wrote within a request begun before it"
    finally:
        sock.close()
    assert until(lambda: writes(bob))
