"""Requiring a mail address (docs/spec/users.md, Requiring a mail address):
with require-email = yes, a user signed in in the browser without a
confirmed address reaches only Settings, Notifications and what sets and
confirms the address until they confirm one; a shared account, an
assistant over MCP and a wiki without the setting go on as before.
Without mail in the deployment it does nothing: a start and a reload take
it, say so in the log, and hold no one."""

import time

import pytest

from tests import settings
from tests.conftest import HOST
from tests.test_email import BASE, link, login, outbox, set_address

REQUIRED = "Confirm your mail address to go on: this wiki asks every account for one."
USERS = {"alice": ("alice-pw", ""), "bob": ("bob-pw", "bob-token"), "carol": ("carol-pw", ""),
         "dan": ("dan-pw", ""), "erin": ("erin-pw", "")}
USER_SETTINGS = {"alice": {"role": "admin", "email": "alice@example.org"}, "carol": {"role": "viewer"},
                 "dan": {"shared": "yes"}, "erin": {"email-pending": "erin@example.org"}}


@pytest.fixture()
def mail_wiki(wiki_dir, monkeypatch):
    """A wiki with users whose deployment puts mail in the mail folder;
    require-email off until a test turns it on."""
    monkeypatch.setattr(settings, "USERS", dict(USERS))
    monkeypatch.setattr(settings, "USER_SETTINGS", {k: dict(v) for k, v in USER_SETTINGS.items()})
    monkeypatch.setattr(settings, "BASE_URL", BASE)
    monkeypatch.setattr(settings, "ENV", {"ZONE_MAIL_SPOOL": "1"})
    return wiki_dir


@pytest.fixture()
def required(mail_wiki, monkeypatch):
    monkeypatch.setattr(settings, "CONFIG_FILE", "require-email = yes\n")
    return mail_wiki


def held(client, path="/page/index"):
    """A GET of path is sent to the Notifications tab."""
    resp = client.get(path, headers=HOST)
    return resp.status_code == 302 and resp.headers["Location"] == "/notifications"


def confirm(client, wiki, name, email):
    """name sets email on Notifications and confirms it by the mailed link."""
    assert set_address(client, email, password=f"{name}-pw").status_code == 303
    (mail,) = [m for m in outbox(wiki) if m["to"] == email]
    token_link = link(mail)
    assert client.get(token_link, headers=HOST).status_code == 200
    resp = client.post(token_link, headers=HOST)
    assert resp.status_code == 303, resp.get_data(as_text=True)


def save(client, slug, content):
    return client.post(f"/edit/{slug}", data={"content": content}, headers=HOST)


def test_a_user_without_an_address_is_held_until_they_confirm_one(client, required):
    login(client, "bob")
    assert held(client, "/") and held(client) and held(client, "/tasks")
    page = client.get("/notifications", headers=HOST)
    assert page.status_code == 200 and REQUIRED in page.get_data(as_text=True)
    resp = save(client, "index", "# Mine\n")
    assert resp.status_code == 403 and REQUIRED in resp.get_data(as_text=True)
    resp = client.get("/api/pages", headers=HOST)
    assert resp.status_code == 403 and REQUIRED in resp.get_data(as_text=True)
    confirm(client, required, "bob", "bob@example.org")
    assert client.get("/page/index", headers=HOST).status_code == 200
    assert save(client, "index", "# Mine\n").status_code in (200, 302)
    assert REQUIRED not in client.get("/notifications", headers=HOST).get_data(as_text=True)


def test_an_address_that_waits_still_holds(client, required):
    login(client, "erin")
    assert held(client)


def test_a_viewer_is_held_and_confirms(client, required):
    login(client, "carol")
    assert held(client)
    confirm(client, required, "carol", "carol@example.org")
    assert client.get("/page/index", headers=HOST).status_code == 200


def test_a_shared_account_and_one_with_an_address_are_not_held(client, required):
    for name in ("dan", "alice"):
        login(client, name)
        assert client.get("/page/index", headers=HOST).status_code == 200


def test_signing_out_and_in_stay_open(client, required):
    login(client, "bob")
    assert client.post("/logout", headers=HOST).status_code in (302, 303)
    assert client.get("/login", headers=HOST).status_code == 200
    assert client.get("/page/index", headers=HOST).headers["Location"].startswith("/login")


def test_an_assistant_goes_on_working_while_its_user_is_held(client, required):
    login(client, "bob")
    assert held(client)
    resp = client.post("/mcp", headers={**HOST, "Authorization": "Bearer bob-token"}, json={
        "jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": "list_pages", "arguments": {}}})
    assert resp.status_code == 200 and not resp.get_json()["result"]["isError"]


def test_the_users_tab_says_who_has_no_address(client, required):
    login(client, "alice")
    body = client.get("/admin/users", headers=HOST).get_data(as_text=True)
    row = body[body.index('<span class="user-id">bob</span>'):]
    assert ">no address</span>" in row[:row.index("</tr>")]
    row = body[body.index('<span class="user-id">dan</span>'):]
    assert ">no address</span>" not in row[:row.index("</tr>")]


def test_without_the_setting_nothing_is_held(client, mail_wiki):
    login(client, "bob")
    assert client.get("/page/index", headers=HOST).status_code == 200
    assert REQUIRED not in client.get("/notifications", headers=HOST).get_data(as_text=True)
    login(client, "alice")
    assert ">no address</span>" not in client.get("/admin/users", headers=HOST).get_data(as_text=True)


NO_MAIL = "require-email = yes does nothing without mail"


def test_a_start_without_mail_takes_it_and_holds_no_one(client, required, monkeypatch):
    monkeypatch.setattr(settings, "ENV", {})
    login(client, "bob")
    assert client.get("/page/index", headers=HOST).status_code == 200
    assert NO_MAIL in client.live.log.read_text()
    login(client, "alice")
    assert ">no address</span>" not in client.get("/admin/users", headers=HOST).get_data(as_text=True)
    # A write of the settings by the server reloads them: the setting was on before, so no second line.
    resp = client.post("/password", data={"current": "alice-pw", "password": "alice-new-pw", "again": "alice-new-pw"},
                       headers=HOST)
    assert resp.status_code in (200, 303), resp.get_data(as_text=True)
    assert client.live.log.read_text().count(NO_MAIL) == 1


def test_a_reload_without_mail_takes_it_and_holds_no_one(client, mail_wiki, monkeypatch):
    monkeypatch.setattr(settings, "ENV", {})
    login(client, "bob")
    config = mail_wiki / ".zone" / "config"
    config.write_text("require-email = yes\n" + config.read_text(), encoding="utf-8")
    time.sleep(1.1)
    end = time.monotonic() + 5
    while NO_MAIL not in client.live.log.read_text() and time.monotonic() < end:
        client.get("/api/health", headers=HOST)
        time.sleep(0.1)
    assert NO_MAIL in client.live.log.read_text()
    assert client.get("/api/health", headers=HOST).status_code == 200
    assert client.get("/page/index", headers=HOST).status_code == 200


def test_a_wiki_without_users_is_told_the_setting_does_nothing(client, required, monkeypatch):
    monkeypatch.setattr(settings, "USERS", {})
    monkeypatch.setattr(settings, "USER_SETTINGS", {})
    assert client.get("/page/index", headers=HOST).status_code == 200
    assert "require-email = yes does nothing yet" in client.live.log.read_text()


def test_head_of_a_page_is_sent_on_as_a_get_is(client, required):
    login(client, "bob")
    resp = client.head("/page/index", headers=HOST)
    assert resp.status_code == 302 and resp.headers["Location"] == "/notifications"


def test_a_held_user_changes_their_password(client, required):
    login(client, "bob")
    assert client.get("/password", headers=HOST).status_code == 200
    resp = client.post("/password", data={"current": "bob-pw", "password": "bob-new-pw", "again": "bob-new-pw"},
                       headers=HOST)
    assert resp.status_code in (200, 303), resp.get_data(as_text=True)
    client.cookies.clear()
    assert client.post("/login", data={"username": "bob", "password": "bob-new-pw"}, headers=HOST).status_code == 302
