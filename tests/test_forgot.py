"""Forgot your password (docs/spec/users.md, Forgot your password): where
the deployment has mail, the wiki users and base-url, /password/forgot
mails a reset link to the confirmed address of the user named, and says
the same whoever is named. The mail is sent after the answer, so these
tests wait for it in the mail folder (outbox)."""

import re
import time

import pytest

from tests import settings
from tests.conftest import HOST
from tests.test_email import outbox, section

BASE = "http://wiki.example.org"
NAMES = ("alice", "bob", "carol", "dan", "eve", "fay", "gus", "hal", "pat", "sam", "una")
USERS = {name: (f"{name}-pw", "") for name in NAMES}
USER_SETTINGS = {
    "alice": {"role": "admin", "email": "alice@example.org"},
    "bob": {"email": "bob@example.org"},
    "carol": {"role": "admin", "email": "carol@example.org"},
    "dan": {"shared": "yes", "email": "dan@example.org"},
    "eve": {"disabled": "yes", "email": "eve@example.org"},
    "fay": {"email": "fay@example.org"},
    "gus": {"email": "gus@example.org"},
    "hal": {"email": "hal@example.org"},
    "pat": {"pending": "yes", "disabled": "yes", "email": "pat@example.org"},
    "sam": {"email-pending": "sam@example.org"},
}
SAID = "If an account has that name or address, Zonewiki mailed it a link to set a new password."
LINK = re.compile(re.escape(BASE) + r"(/welcome/[0-9a-f]{64})")


@pytest.fixture()
def wiki(wiki_dir, monkeypatch):
    """A wiki with users whose deployment puts mail in the mail folder."""
    monkeypatch.setattr(settings, "USERS", dict(USERS))
    monkeypatch.setattr(settings, "USER_SETTINGS", {k: dict(v) for k, v in USER_SETTINGS.items()})
    monkeypatch.setattr(settings, "BASE_URL", BASE)
    monkeypatch.setattr(settings, "ENV", {"ZONE_MAIL_SPOOL": "1"})
    return wiki_dir


def forgot(client, who, headers=HOST, ip="192.0.2.1"):
    """Asks for who's link, as the client at ip (behind the proxy the tests' server sits behind)."""
    resp = client.post("/password/forgot", data={"who": who}, headers={**headers, "X-Forwarded-For": ip})
    assert resp.status_code == 200 and SAID in resp.data.decode(), (who, resp.status_code)
    return resp


def login(client, name, password=None):
    client.cookies.clear()
    resp = client.post("/login", data={"username": name, "password": password or f"{name}-pw"}, headers=HOST)
    assert resp.status_code == 302, resp.data.decode()
    return client


def set_password(client, link, password="a-new-password"):
    return client.post(link, data={"password": password, "again": password}, headers=HOST)


class TestOff:

    @pytest.mark.parametrize("off", ["mail", "base-url", "users"])
    def test_no_page_and_no_link_on_the_login_page(self, client, wiki, monkeypatch, off):
        if off == "mail":
            monkeypatch.setattr(settings, "ENV", {})
        elif off == "base-url":
            monkeypatch.setattr(settings, "BASE_URL", "")
        else:
            monkeypatch.setattr(settings, "USERS", {})
            monkeypatch.setattr(settings, "USER_SETTINGS", {})
        assert client.get("/password/forgot", headers=HOST).status_code == 404
        assert client.post("/password/forgot", data={"who": "bob"}, headers=HOST).status_code == 404
        assert "/password/forgot" not in client.get("/login", headers=HOST).data.decode()
        if off != "mail":
            outbox(wiki, 0)

    def test_on_the_login_page_and_signed_in_it_sends_you_home(self, client, wiki):
        assert 'href="/password/forgot">Forgot your password?' in client.get("/login", headers=HOST).data.decode()
        assert 'name="who"' in client.get("/password/forgot", headers=HOST).data.decode()
        login(client, "bob")
        resp = client.post("/password/forgot", data={"who": "bob"}, headers=HOST)
        assert resp.status_code == 302 and resp.headers["Location"] == "/"
        outbox(wiki, 0)


class TestTheLink:

    @pytest.mark.parametrize("who", ["bob", " Bob ", "bob@example.org", "BOB@Example.ORG"])
    def test_a_name_or_address_mails_the_confirmed_address_a_link_that_sets_the_password(self, client, wiki, who):
        login(client, "bob")
        old_session = client.cookies["session"]
        client.cookies.clear()
        forgot(client, who)
        (mail,) = outbox(wiki, 1)
        assert mail["to"] == "bob@example.org" and mail["subject"] == "A new password on Zonewiki"
        assert "a new password for the user bob on Zonewiki (http://wiki.example.org)" in mail["body"]
        assert "within 24 hours; it works once" in mail["body"] and "nothing has changed" in mail["body"]
        link = LINK.search(mail["body"]).group(1)
        before = section(wiki, "bob")["password"]
        assert client.get(link, headers=HOST).status_code == 200
        assert section(wiki, "bob")["password"] == before   # opening it changes nothing
        assert set_password(client, link).status_code == 303
        assert section(wiki, "bob")["password"] != before
        login(client, "bob", "a-new-password")
        client.set_cookie("session", old_session)
        assert client.get("/page/index", headers=HOST).status_code == 302   # the old session ended
        assert client.get(link, headers=HOST).status_code == 404   # once

    @pytest.mark.parametrize("who", ["nobody", "nobody@example.org", "dan", "dan@example.org", "eve", "pat",
                                     "sam", "sam@example.org", "una", "", "x" * 400])
    def test_no_mail_but_the_same_page(self, client, wiki, who):
        forgot(client, who)
        outbox(wiki, 0)

    def test_the_link_is_on_base_url_whatever_host_the_request_names(self, client, wiki, monkeypatch):
        # A host the wiki answers on (hosts), as a proxy that passes any Host on would make every one.
        monkeypatch.setattr(settings, "HOSTS", frozenset({"evil.example.com"}))
        forgot(client, "bob", headers={"Host": "evil.example.com", "X-Forwarded-Host": "evil.example.com"})
        (mail,) = outbox(wiki, 1)
        assert "evil" not in mail["body"] and LINK.search(mail["body"])

    def test_a_mailed_link_replaces_an_admins_and_shows_as_mailed(self, client, wiki):
        login(client, "alice")
        resp = client.post("/admin/users/bob/reset", headers=HOST)
        admins = re.search(r'<code class="users-link">https?://[^/]+(/welcome/[0-9a-f]{64})</code>', resp.data.decode()).group(1)
        client.cookies.clear()
        forgot(client, "bob")
        (mail,) = outbox(wiki, 1)
        assert client.get(admins, headers=HOST).status_code == 404
        login(client, "alice")
        assert "mailed to them" in client.get("/admin/users", headers=HOST).data.decode()
        client.cookies.clear()
        assert set_password(client, LINK.search(mail["body"]).group(1)).status_code == 303

    def test_a_demoted_admins_cleanup_leaves_a_mailed_link(self, client, wiki):
        login(client, "carol")
        resp = client.post("/admin/users/fay/reset", headers=HOST)
        carols = re.search(r'<code class="users-link">https?://[^/]+(/welcome/[0-9a-f]{64})</code>', resp.data.decode()).group(1)
        client.cookies.clear()
        forgot(client, "bob")
        (mail,) = outbox(wiki, 1)
        login(client, "alice")
        assert client.post("/admin/users/carol/role", data={"role": "editor"}, headers=HOST).status_code == 303
        client.cookies.clear()
        assert client.get(carols, headers=HOST).status_code == 404   # carol's ended with her role
        assert set_password(client, LINK.search(mail["body"]).group(1)).status_code == 303


class TestALinkThatNoLongerHolds:
    """A mailed link works only while what it was mailed for holds: the
    user's confirmed address is still the one it went to, and they may
    still have one (ResetMailable). Else it is dead, as an expired one."""

    def mailed(self, client, wiki):
        forgot(client, "bob")
        (mail,) = outbox(wiki, 1)
        return LINK.search(mail["body"]).group(1)

    def test_dead_once_the_address_changed(self, client, wiki):
        link = self.mailed(client, wiki)
        login(client, "bob")
        assert client.post("/email", data={"email": "bob@example.net", "password": "bob-pw"}, headers=HOST).status_code == 303
        client.cookies.clear()
        assert client.get(link, headers=HOST).status_code == 404
        assert set_password(client, link).status_code == 404

    def test_dead_once_the_address_is_removed(self, client, wiki):
        link = self.mailed(client, wiki)
        login(client, "bob")
        assert client.post("/email", data={"email": "", "password": "bob-pw", "remove": "1"}, headers=HOST).status_code == 303
        client.cookies.clear()
        assert set_password(client, link).status_code == 404

    def test_dead_while_the_user_is_disabled(self, client, wiki):
        link = self.mailed(client, wiki)
        login(client, "alice")
        assert client.post("/admin/users/bob/disable", headers=HOST).status_code == 303
        client.cookies.clear()
        assert set_password(client, link).status_code == 404


class TestLimits:

    def test_three_a_user_a_day_and_the_page_says_the_same(self, client, wiki):
        for i in range(3):
            forgot(client, "bob", ip=f"192.0.2.{i + 1}")
            outbox(wiki, i + 1)
        forgot(client, "bob@example.org", ip="192.0.2.9")
        time.sleep(0.4)
        outbox(wiki, 3)
        forgot(client, "fay", ip="192.0.2.10")
        outbox(wiki, 4)   # another user's isn't held back

    def test_five_asks_a_client_an_hour(self, client, wiki):
        for name in ("bob", "fay", "gus", "hal", "nobody"):   # an ask for no one counts too
            forgot(client, name)
        outbox(wiki, 4)
        forgot(client, "alice")
        time.sleep(0.4)
        outbox(wiki, 4)
        forgot(client, "alice", ip="192.0.2.77")   # another client isn't held back
        outbox(wiki, 5)

    def test_fifty_a_wiki_an_hour(self, client, wiki, monkeypatch):
        many = [f"u{i:02}" for i in range(20)]
        monkeypatch.setattr(settings, "USERS", {**USERS, **{n: (f"{n}-pw", "") for n in many}})
        monkeypatch.setattr(settings, "USER_SETTINGS", {**USER_SETTINGS, **{n: {"email": f"{n}@example.org"} for n in many}})
        asks = [(n, f"198.51.100.{i}") for i, n in enumerate(n for n in many for _ in range(3))]   # 60, 3 a user
        for name, ip in asks[:50]:
            forgot(client, name, ip=ip)
        outbox(wiki, 50)
        for name, ip in asks[50:52]:
            forgot(client, name, ip=ip)
        time.sleep(0.4)
        outbox(wiki, 50)
