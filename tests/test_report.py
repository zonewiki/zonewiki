"""Reporting a problem (docs/spec/navigation.md) over HTTP, from the
deployment's settings on: ZONE_REPORT_TO turns it on, and only with mail.
What a report may hold, who may send one and what its mail says is
go/internal/web/report_test.go's."""

from io import BytesIO

import pytest

from tests import settings
from tests.conftest import HOST
from tests.test_email import login, outbox
from tests.test_signup import FakeSMTP

TO = "help@example.org"
PNG = b"\x89PNG\r\n\x1a\nrest"


@pytest.fixture()
def wiki(wiki_dir, monkeypatch):
    """A wiki whose viewer carol has mail in the mail folder and reports on."""
    monkeypatch.setattr(settings, "USERS", {"alice": ("alice-pw", ""), "carol": ("carol-pw", "carol-token")})
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"role": "admin"}, "carol": {"role": "viewer"}})
    monkeypatch.setattr(settings, "ENV", {"ZONE_MAIL_SPOOL": "1", "ZONE_REPORT_TO": TO})
    return wiki_dir


def send(client, headers=HOST, **more):
    return client.post("/api/report", data={"text": "It broke", "reply": "carol@example.org", **more},
                       content_type="multipart/form-data", headers=headers)


def test_a_viewer_sends_one_with_a_picture(client, wiki):
    login(client, "carol")
    assert "report-dialog" in client.get("/help", headers=HOST).text
    resp = send(client, context="Page: /help", picture=(BytesIO(PNG), "my secret name.png"))
    assert resp.status_code == 200 and resp.get_json() == {"ok": True}
    [mail] = outbox(wiki, 1)
    assert mail["to"] == TO and mail["reply_to"] == "carol@example.org" and mail["picture_type"] == "image/png"
    assert "User: carol\n" in mail["body"] and "It broke" in mail["body"] and "secret name" not in str(mail)


@pytest.mark.parametrize("env", [{}, {"ZONE_MAIL_SPOOL": "1"}, {"ZONE_REPORT_TO": TO}], ids=["neither", "mail", "address"])
def test_without_both_settings_it_is_not_there(client, wiki, monkeypatch, env):
    monkeypatch.setattr(settings, "ENV", env)
    login(client, "carol")
    none = client.post("/api/no-such-route", headers=HOST)
    resp = send(client)
    assert (resp.status_code, resp.data) == (none.status_code, none.data)
    page = client.get("/help", headers=HOST).text
    assert "report-dialog" not in page and "menu-report" not in page
    assert outbox(wiki, 0) == []


def test_not_signed_out_from_another_site_or_with_a_token(client, wiki):
    login(client, "carol")
    assert send(client, headers={**HOST, "Origin": "http://evil.example", "Sec-Fetch-Site": "cross-site"}).status_code == 403
    client.cookies.clear()
    assert send(client).status_code in (302, 401)
    assert send(client, headers={**HOST, "Authorization": "Bearer carol-token"}).status_code in (302, 401)
    assert outbox(wiki, 0) == []


def test_through_a_mail_server(client, wiki, monkeypatch):
    smtp = FakeSMTP()
    try:
        monkeypatch.setattr(settings, "ENV", {
            "ZONE_SMTP_HOST": "127.0.0.1", "ZONE_SMTP_PORT": str(smtp.server_address[1]), "ZONE_SMTP_TLS": "none",
            "ZONE_MAIL_FROM": "wiki@example.org", "ZONE_REPORT_TO": TO})
        login(client, "carol")
        assert send(client, picture=(BytesIO(PNG), "p.png")).status_code == 200
        [(rcpt, text)] = smtp.mails
        assert rcpt == TO and "Reply-To: carol@example.org\r\n" in text and "Content-Type: image/png\r\n" in text
    finally:
        smtp.shutdown()
        smtp.server_close()
