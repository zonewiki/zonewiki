"""Share links (ZONE_SHARE_LINKS): an address that shows one page, or a folder's
start, to someone without an account. Every route Zonewiki registers is asked here
with a live link's token wherever a request can carry one: none but the
share's own may answer with the page. What a link reaches is tested in
go/internal/pages/openshare_test.go, its answers in go/internal/web/shareweb_test.go."""

import re

import pytest

from tests import layout, settings
from tests.conftest import HOST, share_link, sign_in, write_page
from tests.test_public import NO_LOGIN, request_for, routes, to_login

SECRET = "quokkaflute"   # in the shared page alone

# The routes a link's token opens. A new one is put here with its tests.
SHARE = {"GET /share/{token}", "GET /share/{token}/page/{rest...}", "GET /share/{token}/file/{name}"}


@pytest.fixture()
def wiki(git_wiki_dir, monkeypatch):
    monkeypatch.setattr(settings, "USERS", {"alice": ("alice-pw", "alice-token")})
    write_page(git_wiki_dir, "main/garden", f"# Garden {SECRET}\n\n![beds](/uploads/main/beds.txt)\n")
    for name in ("beds.txt", "beside.txt"):
        path = git_wiki_dir / layout.uploads(layout.MAIN, name)
        path.parent.mkdir(exist_ok=True)
        path.write_text(SECRET)
    return git_wiki_dir


@pytest.fixture()
def token(wiki, monkeypatch):
    monkeypatch.setattr(settings, "ENV", {"ZONE_SHARE_LINKS": "on"})
    return share_link(wiki, "main/garden", "alice")


def test_a_token_opens_its_own_address_alone(client, wiki, token):
    assert {r for r in routes() if r.split("/")[1] == "share"} == SHARE
    shown = client.get(f"/share/{token}", headers=HOST)
    assert shown.status_code == 200 and SECRET in shown.get_data(as_text=True)
    assert "Set-Cookie" not in shown.headers
    # A folder's link opens its pages below it; a page's has none.
    write_page(wiki, "main/beds/one", f"# One {SECRET}\n")
    folder = share_link(wiki, "main/beds", "alice", folder=True)
    for at, status in ((folder, 200), (token, 404)):
        resp = client.get(f"/share/{at}/page/one", headers=HOST)
        assert (resp.status_code, SECRET in resp.get_data(as_text=True)) == (status, status == 200)
    # The file the page shows, too, and none that lies beside it.
    for name, status in (("beds.txt", 200), ("beside.txt", 404)):
        resp = client.get(f"/share/{token}/file/{name}", headers=HOST)
        assert resp.status_code == status and (SECRET in resp.get_data(as_text=True)) == (status == 200), name
        assert "Set-Cookie" not in resp.headers and resp.headers["Cache-Control"] == "no-store"
    for name in ("session", "share", "token"):
        client.set_cookie(name, token)
    for n, route in enumerate(sorted(routes() - SHARE)):
        method, path = request_for(route.replace("{repo...}", "main/info/refs"), wiki)
        # In place of each part of the path, and in all of them.
        paths = {path, re.sub(r"\{[^}]+\}", token, route.split(" ")[-1].replace("{$}", ""))}
        # Each from a client of its own, or a wrong bearer's throttle would answer for the route.
        client_of = {**HOST, "X-Forwarded-For": f"10.0.{n // 250}.{n % 250 + 1}"}
        for asked, headers in [(a, h) for a in paths for h in (client_of, {**client_of, "Authorization": f"Bearer {token}"})]:
            resp = client.open(f"{asked}?token={token}&share={token}", method=method, headers=headers)
            assert SECRET not in resp.get_data(as_text=True), f"{method} {asked} shows the shared page"
            assert route in NO_LOGIN or to_login(resp) or resp.status_code in (400, 401, 403), f"{method} {asked}: {resp.status_code}"
    # Nor does its address with a write's method, or anything below it.
    for method, path in (("POST", f"/share/{token}"), ("DELETE", f"/share/{token}"), ("GET", f"/share/{token}/page/garden"), ("GET", f"/share/{token}/file"), ("POST", f"/share/{token}/file/beds.txt"), ("GET", f"/share/{token}/file/a/beds.txt")):
        resp = client.open(path, method=method, headers=HOST)
        assert to_login(resp) or resp.status_code == 404, f"{method} {path}: {resp.status_code}"
        assert SECRET not in resp.get_data(as_text=True)


@pytest.mark.parametrize("public", ["", "view", "edit"])
def test_switched_off_the_address_is_an_unknown_one(client, wiki, public, monkeypatch):
    monkeypatch.setattr(settings, "ENV", {"ZONE_PUBLIC": public} if public else {})
    token = share_link(wiki, "main/garden", "alice")

    def same():
        for method in ("GET", "HEAD", "POST"):
            off, unknown = (client.open(f"/{at}/{token}", method=method, headers=HOST) for at in ("share", "nosuch"))
            assert off.status_code == unknown.status_code and off.status_code in (302, 404), method
            assert off.get_data(as_text=True).replace("share", "nosuch") == unknown.get_data(as_text=True)
            drop = lambda r: sorted((k, v.replace("share", "nosuch")) for k, v in r.headers if k not in ("Date", "Content-Length"))  # noqa: E731
            assert drop(off) == drop(unknown), method
        return off.status_code

    assert same() == 302
    sign_in(client, "alice")
    assert same() == 404
