"""Asking to join a listed space (docs/spec/users.md, A listed space): Ask
to join in a row of Listed spaces on Spaces tells each of the space's
owners who asks, on their Updates and by mail for who has the mail of
mentions, and the row says Asked. Nothing waits for an answer: the one
thing kept is the ask in each owner's watch file, which stops a second
one until the space's member list changes or a day has passed (the day
and the cap a day: spaceask_test.go). Who may not ask is answered as for
a space that isn't there.

The users of test_spaces_own.py: alice, bob and carol are editors, dana
an admin, vera a viewer. alice and bob own the space garden, which is
listed; carol and vera are outside it."""

import json
import re
import time

import pytest

from tests import settings
from tests.conftest import HOST
from tests.test_spaces_listed import listed_section
from tests.test_spaces_own import USERS, body, page, set_members, sign_in, until, wiki, write_space  # noqa: F401 (wiki: the fixture)
from tests.test_task_notify import BASE, mails, smtp  # noqa: F401 (smtp: the fixture)

GARDEN = "title = Garden beds\nmembers = alice:owns, bob:owns\nlisted = yes\n"


@pytest.fixture()
def mailing(client, wiki, monkeypatch, smtp):
    """A wiki that sends mail, alice with the mail of mentions on, and the
    space garden; carol signed in."""
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"email": "alice@example.org"}, "bob": {"email": "bob@example.org"},
                                                    "dana": {"role": "admin"}, "vera": {"role": "viewer"}})
    monkeypatch.setattr(settings, "BASE_URL", BASE)
    monkeypatch.setattr(settings, "ENV", {"ZONE_SMTP_HOST": "127.0.0.1", "ZONE_SMTP_PORT": str(smtp.server_address[1]),
                                          "ZONE_SMTP_TLS": "none", "ZONE_MAIL_FROM": "wiki@example.org"})
    write_space(wiki, "garden", GARDEN)
    sign_in(client, "alice")
    assert client.post("/notifications", data={"mail": ["mentioned"]}, headers=HOST).status_code == 303
    sign_in(client, "carol")
    return client


def ask(client, space="garden"):
    return client.post(f"/spaces/{space}/ask", headers=HOST)


def row(text, space="garden"):
    return listed_section(text).split(f'data-space="{space}"', 1)[1].split("</li>", 1)[0]


def ask_rows(client):
    """Updates' asks to join: (the space's title, who asks)."""
    text = body(client.get("/updates", headers=HOST))
    return re.findall(r'<li class="updates-row updates-ask"[^>]*><a class="updates-row-page" href="/spaces">([^<]*)</a> '
                      r'<span class="updates-row-what"><strong>([^<]*)</strong> asks to join</span>', text)


def kept(wiki, user):
    path = wiki / ".zone/watch" / f"{user}.json"
    return json.loads(path.read_text()).get("asks", {}) if path.exists() else {}


def test_an_ask_tells_each_owner_once(mailing, smtp, wiki):
    client = mailing
    assert 'action="/spaces/garden/ask"' in row(page(client)) and "Asked" not in row(page(client))
    resp = ask(client)
    assert resp.status_code == 303 and resp.headers["Location"] == "/spaces?asked=garden#listed-spaces"
    assert "Asked" in row(page(client, resp.headers["Location"])) and "Asked" in row(page(client))
    assert 'action="/spaces/garden/ask"' not in row(page(client))
    (to, mail), = mails(smtp, 1)
    mail = mail.replace("\r\n", "\n")
    assert to == "alice@example.org" and "Subject: carol asks to join Garden beds" in mail
    assert f"carol asks to join the space Garden beds on Zonewiki.\n\nTo let them in, add them under Manage… on Spaces:\n  {BASE}/spaces\n" in mail
    for owner in ("alice", "bob"):
        assert list(kept(wiki, owner)) == ["garden/carol"]
    before = kept(wiki, "alice")
    again = ask(client)                                     # a second ask: the same answer, nobody told
    assert (again.status_code, again.headers["Location"]) == (resp.status_code, resp.headers["Location"])
    time.sleep(0.4)
    assert len(smtp.mails) == 1 and kept(wiki, "alice") == before
    sign_in(client, "alice")
    assert ask_rows(client) == [("Garden beds", "carol")]
    assert client.post("/updates/read", data={"ask": "garden/carol"}, headers=HOST).status_code == 204
    assert ask_rows(client) == []
    assert client.post("/updates/unread", data={"ask": "garden/carol"}, headers=HOST).status_code == 204
    assert ask_rows(client) == [("Garden beds", "carol")]
    assert client.post("/updates/read", data={"ask": "garden/carol"}, headers=HOST).status_code == 204
    assert ask_rows(client) == []
    sign_in(client, "carol")                                # read, it still stops a second ask
    assert "Asked" in row(page(client)) and ask(client).status_code == 303
    time.sleep(0.4)
    assert len(smtp.mails) == 1


def test_after_a_change_of_its_members_an_ask_tells_again(mailing, smtp, wiki):
    client = mailing
    assert ask(client).status_code == 303
    mails(smtp, 1)
    sign_in(client, "alice")
    assert set_members(client, "garden", "alice:owns, bob:owns, vera:reads").status_code == 303
    sign_in(client, "carol")
    assert until(lambda: 'action="/spaces/garden/ask"' in row(page(client)))
    assert ask(client).status_code == 303
    assert len(mails(smtp, 2)) == 2


def test_an_owner_demoted_since_is_shown_no_ask(mailing, wiki):
    client = mailing
    assert ask(client).status_code == 303
    sign_in(client, "bob")
    assert ask_rows(client) == [("Garden beds", "carol")]
    sign_in(client, "alice")
    assert set_members(client, "garden", "alice:owns, bob:writes").status_code == 303
    sign_in(client, "bob")
    assert until(lambda: ask_rows(client) == [])


def test_an_owner_demoted_before_isnt_told(mailing, wiki):
    write_space(wiki, "garden", "title = Garden beds\nmembers = alice:owns, bob:writes\nlisted = yes\n")
    assert ask(mailing).status_code == 303
    assert kept(wiki, "bob") == {} and list(kept(wiki, "alice")) == ["garden/carol"]


@pytest.mark.parametrize("change", ["unlisted", "ended", "archived", "joined", "removed"])
def test_an_ask_of_a_space_no_longer_listed_to_its_asker_isnt_shown(mailing, wiki, change):
    client = mailing
    assert ask(client).status_code == 303
    if change == "removed":
        sign_in(client, "dana")
        assert client.post("/admin/users/carol/remove", headers=HOST).status_code in (302, 303)
        sign_in(client, "alice")
    else:
        text = {"unlisted": GARDEN.replace("listed = yes\n", ""), "ended": GARDEN + "ended = yes\n",
                "archived": GARDEN + "archived = yes\n", "joined": GARDEN.replace("bob:owns", "bob:owns, carol:reads")}[change]
        write_space(wiki, "garden", text)
        sign_in(client, "alice")
    assert until(lambda: ask_rows(client) == [])


def test_the_mark_of_who_asked_is_in_no_file_that_cant_be_read(client, wiki):
    """alice's watch file can't be read: carol's ask writes nothing over
    it, bob is told, and the row says Asked by bob's."""
    (wiki / ".zone/watch").mkdir(parents=True, exist_ok=True)
    (wiki / ".zone/watch/alice.json").write_text("{not json")
    write_space(wiki, "garden", GARDEN)
    sign_in(client, "carol")
    assert ask(client).status_code == 303
    assert (wiki / ".zone/watch/alice.json").read_text() == "{not json"
    assert list(kept(wiki, "bob")) == ["garden/carol"] and "Asked" in row(page(client))


def test_without_an_owner_who_can_be_told_the_ask_is_answered_the_same(client, wiki):
    write_space(wiki, "garden", "title = Garden beds\nmembers = dana:owns\nlisted = yes\n")
    (wiki / ".zone/watch").mkdir(parents=True, exist_ok=True)
    (wiki / ".zone/watch/dana.json").write_text("{not json")
    sign_in(client, "carol")
    resp = ask(client)
    assert resp.status_code == 303 and resp.headers["Location"] == "/spaces?asked=garden#listed-spaces"
    assert "Asked" in row(page(client, resp.headers["Location"])) and "Asked" not in row(page(client))


REFUSED = {
    "not listed": ("carol", "title = Garden beds\nmembers = alice:owns\n"),
    "ended": ("carol", GARDEN + "ended = yes\n"),
    "archived": ("carol", GARDEN + "archived = yes\n"),
    "file unread": ("carol", GARDEN + "colour = green\n"),
    "in it": ("bob", GARDEN),
    "a viewer in it": ("vera", GARDEN.replace("bob:owns", "bob:owns, vera:reads")),
    "an admin": ("dana", GARDEN),
    "listing off": ("carol", GARDEN),
    "visitor": (None, GARDEN),
    "sharing mode": ("carol", GARDEN),
    "the main space": ("carol", GARDEN),
}


@pytest.mark.parametrize("case", list(REFUSED))
def test_who_may_not_ask_is_answered_as_for_no_such_space(client, wiki, case):
    who, text = REFUSED[case]
    write_space(wiki, "garden", text)
    if case == "listing off":
        sign_in(client, "dana")
        assert client.post("/admin/wiki/listed-spaces", data={}, headers=HOST).status_code == 303
    if who:
        sign_in(client, who)
    else:
        client.post("/logout", headers=HOST)
    if case == "sharing mode":
        client.set_cookie("zone-sharing", "1")
    space = "main" if case == "the main space" else "garden"
    if case == "listing off":
        until(lambda: ask(client, "garden").status_code == 404)
    resp, none = ask(client, space), ask(client, "nothere")
    assert (resp.status_code, body(resp)) == (none.status_code, body(none))
    assert resp.status_code == 404 or who is None
    assert not any((wiki / ".zone/watch").glob("*.json")) or all(not kept(wiki, u) for u in USERS)


def test_a_viewer_outside_a_space_asks_too(client, wiki):
    write_space(wiki, "garden", GARDEN)
    sign_in(client, "vera")
    assert ask(client).status_code == 303 and list(kept(wiki, "alice")) == ["garden/vera"]
