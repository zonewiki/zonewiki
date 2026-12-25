"""The first-run page (docs/spec/security.md, First run): a wiki without
users, wherever it is reached from, shows and changes nothing until its
first user, the admin, is set in the browser."""

import http.client
import re
import subprocess
import time

import pytest

from tests import goserver, layout, settings
from tests.conftest import HOST, write_page
from tests.goserver import GoServer, _flags, _settings, token_hash

FORM = {"username": "alice", "password": "correct horse", "again": "correct horse"}
# The wiki's own MCP token line of an earlier Zonewiki: a known setting
# that nothing reads, which the naming takes out.
LEFTOVER_TOKEN = f"mcp-token = {token_hash('wiki-token-wiki-token-wiki-token')}\n"


# Without users from the first start (not the tests' TEST_USER): a test
# here sets them.
pytestmark = pytest.mark.usefixtures("no_users")


@pytest.fixture()
def fresh(client, git_wiki_dir):
    """A wiki without users (no_users)."""
    write_page(git_wiki_dir, "main/plans", "# Plans\n\nsecret words\n")
    return git_wiki_dir


@pytest.fixture(params=[True, False], ids=["open to the network", "on localhost alone"])
def everywhere(fresh, monkeypatch, request):
    """fresh, open to the network and on localhost alone. Zonewiki can't tell
    who reaches it (a proxy on the same machine hands on anyone's request as
    localhost's): both wait for their first user."""
    monkeypatch.setattr(settings, "ZONE_ALLOW_REMOTE", request.param)
    return fresh


def setup_bobs_commit(wiki):
    """A change by a user, bob, in main's history, as Zonewiki commits one."""
    (wiki / "main/diary.md").write_text("# Diary\n")
    for args in (("add", "-A"), ("commit", "-q", "--author=bob <bob@zone>", "-m", "Create main/diary")):
        subprocess.run(["git", *args], cwd=wiki / "main", env=settings.GIT_ENV, check=True, capture_output=True)


def by_hand(server, path):
    """A GET to a Zonewiki started on its own (GoServer), as localhost: status, Location."""
    conn = http.client.HTTPConnection("127.0.0.1", server.port, timeout=5)
    try:
        conn.request("GET", path, headers=HOST)
        resp = conn.getresponse()
        return resp.status, resp.getheader("Location")
    finally:
        conn.close()


def config(wiki):
    path = wiki / ".zone" / "config"
    return path.read_text() if path.exists() else ""


class TestBeforeALoginIsSet:

    def test_every_page_leads_to_the_form(self, client, everywhere):
        for path in ("/", "/page/main/plans", "/edit/main/plans", "/tasks", "/assistant", "/search?q=secret",
                     "/login", "/admin/users"):
            resp = client.get(path, headers=HOST)   # at once: a page past the gate gets there by /login too
            assert resp.status_code == 302 and resp.headers["Location"] == "/setup", path
        body = client.get("/setup", headers=HOST).get_data(as_text=True)
        assert 'action="/setup"' in body and "has no users yet" in body and "secret words" not in body
        assert "Set a login for" in body and "first user and its admin" in body
        assert "Not now" not in body and "no-login" not in body   # nothing behind it to go back to

    def test_nothing_is_read_or_written(self, client, everywhere):
        for method, path, kwargs in [
                ("GET", "/api/pages", {}), ("GET", "/api/tasks", {}), ("GET", "/api/search?q=secret", {}),
                ("GET", "/api/version", {}), ("POST", "/api/save/main/plans", {"data": {"content": "# Mine\n"}}),
                ("POST", "/delete/main/plans", {}), ("POST", "/api/tasks", {"json": {"title": "T"}}),
                ("POST", "/api/preview", {"data": "[[plans]]"}), ("POST", "/new", {"data": {"slug": "x"}})]:
            resp = client.open(path, method=method, headers=HOST, **kwargs)
            assert resp.status_code == 403 and "has no users yet" in resp.get_data(as_text=True), path
            assert "secret" not in resp.get_data(as_text=True)
        assert (everywhere / layout.MAIN / "plans.md").read_text() == "# Plans\n\nsecret words\n"
        assert not (everywhere / layout.tasks_file()).exists()

    def test_the_browser_code_the_healthcheck_and_sign_out_answer(self, client, fresh):
        assert client.get("/public/style.css", headers=HOST).status_code == 200
        assert client.get("/api/health", headers=HOST).status_code == 200
        resp = client.post("/logout", headers=HOST)
        assert resp.status_code == 302 and resp.headers["Location"] == "/login"

    def test_no_token_works(self, client, fresh, monkeypatch):
        """The wiki's own MCP token (an earlier Zonewiki's) works nowhere
        before the naming: not at /mcp, not for an assistant's files."""
        monkeypatch.setattr(settings, "CONFIG_FILE", LEFTOVER_TOKEN)
        bearer = {**HOST, "Authorization": "Bearer wiki-token-wiki-token-wiki-token"}
        resp = client.post("/mcp", headers=bearer, json={"jsonrpc": "2.0", "id": 1, "method": "tools/list"})
        assert LEFTOVER_TOKEN in config(fresh)
        assert resp.status_code == 403 and "has no users yet" in resp.get_data(as_text=True)
        assert client.post("/api/upload", headers=bearer, data={"file": "x"}).status_code == 403
        assert client.get(layout.upload_url(layout.MAIN, "x.png"), headers=bearer).headers["Location"] == "/setup"
        for path in ("/.well-known/oauth-authorization-server", "/signup", "/welcome/" + "0" * 64):
            assert client.get(path, headers=HOST).headers["Location"] == "/setup", path
        assert client.post("/oauth/register", headers=HOST, json={}).status_code == 403

    def test_another_site_cant_send_the_form(self, client, everywhere):
        resp = client.post("/setup", data=FORM, headers={**HOST, "Origin": "https://elsewhere.example"})
        assert resp.status_code == 403 and config(everywhere) == ""


class TestSettingTheLogin:

    def test_the_cursor_starts_where_the_first_word_is_typed(self, client, fresh):
        """In the user name while it is empty, in the password once a
        refused form brings the name back."""
        def focused(body):
            return re.findall(r'<input [^>]*name="(\w+)"[^>]* autofocus', body)
        assert focused(client.get("/setup", headers=HOST).get_data(as_text=True)) == ["username"]
        refused = client.post("/setup", data={**FORM, "again": "another horse"}, headers=HOST).get_data(as_text=True)
        assert 'value="alice"' in refused and focused(refused) == ["password"]

    def test_with_a_name_the_first_user_an_admin(self, client, everywhere):
        resp = client.post("/setup", data={**FORM, "username": " Alice "}, headers=HOST)
        assert resp.status_code == 303 and resp.headers["Location"] == "/"
        assert "[user alice]" in config(everywhere) and "role = admin" in config(everywhere)
        assert (everywhere / ".zone" / "config").stat().st_mode & 0o777 == 0o600
        assert client.get("/admin/users", headers=HOST).status_code == 200
        assert client.get("/setup", headers=HOST).status_code == 302   # the form is gone
        assert "secret words" in client.get("/page/main/plans", headers=HOST).get_data(as_text=True)
        client.post("/logout", headers=HOST)
        assert "/login" in client.get("/page/main/plans", headers=HOST).headers["Location"]
        assert client.post("/login", data={"username": "alice", "password": "correct horse"},
                           headers=HOST).status_code == 302

    def test_an_old_no_login_line_and_token_change_nothing_and_go(self, client, fresh, monkeypatch):
        """Of an earlier Zonewiki's settings, on localhost: ignored, the wiki
        waits for its first user all the same, and the naming's write drops
        both lines."""
        monkeypatch.setattr(settings, "ZONE_ALLOW_REMOTE", False)
        monkeypatch.setattr(settings, "CONFIG_FILE", LEFTOVER_TOKEN + "no-login = yes\n")
        resp = client.get("/page/main/plans", headers=HOST)
        assert (resp.status_code, resp.headers.get("Location")) == (302, "/setup")
        resp = client.get("/setup", headers=HOST)
        assert resp.status_code == 200 and 'action="/setup"' in resp.get_data(as_text=True)
        assert LEFTOVER_TOKEN + "no-login = yes\n" in config(fresh)
        assert client.post("/setup", data=FORM, headers=HOST).status_code == 303
        assert "[user alice]" in config(fresh) and "role = admin" in config(fresh)
        assert not re.search(r"^mcp-token", config(fresh), re.M) and "no-login" not in config(fresh)
        assert client.get("/admin/users", headers=HOST).status_code == 200

    def test_with_a_name_where_someone_had_changed_the_wiki_the_naming_is_refused(self, client, fresh):
        """A wiki that had users (bob's commit in its history), its settings
        naming none now: /setup, which anyone may reach, makes no one its
        admin. The form points to the log and says neither bob's name nor
        what was found, the log says it, the change is taken back, and the
        wiki stays as it was, the form in front of everything."""
        setup_bobs_commit(fresh)
        resp = client.post("/setup", data={**FORM, "username": "alice"}, headers=HOST)
        body = resp.get_data(as_text=True)
        assert resp.status_code == 400 and 'name="password"' in body, body
        assert "log says why" in body and "bob" not in body and "restart" not in body
        assert "this wiki had users before (bob made changes in its history)" in client.live.log.read_text()
        assert "[user alice]" not in config(fresh) and not (fresh / ".zone/spaces/main").exists()
        resp = client.get("/page/main/plans", headers=HOST)
        assert resp.status_code == 302 and resp.headers["Location"] == "/setup"

    def test_users_put_into_the_settings_by_hand_are_refused_as_setup_refuses_them(self, client, fresh):
        """The same wiki, its settings file given a user while Zonewiki runs
        (as zonewiki user add does): the reload takes no one on and names
        nothing, /api/health says that something is wrong and points to the
        log, which says why; it names no user, as no one is signed in to
        read it. The wiki answers as before, with the setup page."""
        assert client.get("/api/health", headers=HOST).status_code == 200
        setup_bobs_commit(fresh)
        (fresh / ".zone/config").write_text(config(fresh) + "\n[user alice]\npassword = "
                                            + goserver.password_hash("alice-pw") + "\nrole = admin\n")
        for _ in range(60):   # a changed settings file is taken up at a request's look, at most once a second
            resp = client.get("/api/health", headers=HOST)
            if resp.status_code == 503:
                break
            time.sleep(0.1)
        assert resp.status_code == 503, client.live.log.read_text()
        error = resp.get_json()["error"]
        assert "see Zonewiki's log" in error and "alice" not in error and "bob" not in error, error
        assert "this wiki had users before (bob made changes in its history)" in client.live.log.read_text()
        assert not (fresh / ".zone/spaces/main").exists()
        resp = client.get("/page/main/plans", headers=HOST)
        assert resp.status_code == 302 and resp.headers["Location"] == "/setup"
        client.post("/login", data={"username": "alice", "password": "alice-pw"}, headers=HOST)   # no login of hers works
        assert client.get("/page/main/plans", headers=HOST).status_code == 302

    def test_with_a_name_the_wiki_is_named_at_once(self, client, fresh):
        """The first user at /setup names the wiki while it runs: format 4
        (the start made it), the main space theirs, no restart."""
        resp = client.post("/setup", data={**FORM, "username": "alice"}, headers=HOST)
        assert resp.status_code == 303
        assert (fresh / ".zone" / "format").read_text() == "4\n"
        assert "admins:owns" in (fresh / ".zone" / "spaces" / "main").read_text()
        assert client.get("/admin/users", headers=HOST).status_code == 200

    @pytest.mark.parametrize("form,why", [
        ({**FORM, "username": ""}, "Choose a user name"),
        ({**FORM, "password": "short", "again": "short"}, "at least 8 characters"),
        ({**FORM, "again": "correct horses"}, "The passwords differ"),
        ({**FORM, "username": "Al ice!"}, "A user name has"),
        ({**FORM, "username": "me"}, "be a user name"),
        ({**FORM, "username": "None"}, "be a user name"),
        ({**FORM, "password": "", "again": ""}, "at least 8 characters"),
    ])
    def test_a_form_that_wont_do_sets_nothing(self, client, fresh, form, why):
        resp = client.post("/setup", data=form, headers=HOST)
        assert resp.status_code == 400 and why in resp.get_data(as_text=True)
        assert config(fresh) == ""
        assert client.get("/page/main/plans", headers=HOST).headers["Location"] == "/setup"

    def test_only_once(self, client, fresh):
        assert client.post("/setup", data=FORM, headers=HOST).status_code == 303
        before = config(fresh)
        client.post("/logout", headers=HOST)
        # The form is gone, and sending it again makes no other admin.
        form = {"username": "mallory", "password": "another one", "again": "another one"}
        resp = client.post("/setup", data=form, headers=HOST)
        assert resp.status_code == 302 and config(fresh) == before
        assert client.get("/setup", headers=HOST).status_code == 302
        assert client.post("/login", data={"username": "mallory", "password": "another one"},
                           headers=HOST).status_code == 200

    def test_with_the_wikis_password_sign_in_first(self, client, everywhere, monkeypatch):
        """A wiki with its own password (Zonewiki 0.8's) is named only by
        whoever signs in with it; then the password goes, and the first
        user's signs in. Until the naming, signed in or not, no page is
        shown and none is written."""
        def held():
            page = client.get("/page/main/plans", headers=HOST)
            save = client.post("/api/save/main/plans", data={"content": "# Mine\n"}, headers=HOST)
            return page.status_code, page.headers.get("Location"), save.status_code

        monkeypatch.setattr(settings, "PASSWORD", "wiki-pw-1")
        assert held() == (302, "/setup", 403), "signed out"
        for resp in (client.get("/setup", headers=HOST), client.post("/setup", data=FORM, headers=HOST)):
            assert resp.status_code == 302 and resp.headers["Location"] == "/login?next=/setup"
        assert "[user" not in config(everywhere)
        assert client.post("/login", data={"password": FORM["password"]}, headers=HOST).status_code == 200   # the form's opens nothing
        resp = client.post("/login?next=/setup", data={"password": "wiki-pw-1"}, headers=HOST)
        assert resp.status_code == 302 and resp.headers["Location"] == "/setup"
        assert held() == (302, "/setup", 403), "signed in with the wiki's password"
        assert 'name="username"' in client.get("/setup", headers=HOST).get_data(as_text=True)
        resp = client.post("/setup", data=FORM, headers=HOST)
        assert resp.status_code == 303 and resp.headers["Location"] == "/"
        assert "[user alice]" in config(everywhere) and "password" not in config(everywhere).split("[user", 1)[0]
        assert client.get("/admin/users", headers=HOST).status_code == 200
        client.post("/logout", headers=HOST)
        assert client.post("/login", data={"password": "wiki-pw-1"}, headers=HOST).status_code == 200
        assert client.post("/login", data={"username": "alice", "password": "correct horse"},
                           headers=HOST).status_code == 302


class TestWhenThereIsNoPage:

    def test_wherever_the_port_is_published(self, client, fresh, monkeypatch):
        # compose hands Zonewiki the address its port is published on
        # (ZONE_BIND): localhost's or not, the wiki waits for its first user.
        monkeypatch.setattr(settings, "ZONE_ALLOW_REMOTE", False)
        for bind in ("0.0.0.0", "127.0.0.1", ""):
            monkeypatch.setattr(settings, "ENV", {"ZONE_BIND": bind})
            resp = client.get("/page/main/plans", headers=HOST)
            assert (resp.status_code, resp.headers.get("Location")) == (302, "/setup"), bind

    def test_started_by_hand_a_port_alone_is_localhost_only(self, fresh, tmp_path, monkeypatch):
        # The downloaded binary, run as the README says: on localhost alone,
        # and still waiting for its first user (the Host check is no door).
        monkeypatch.setattr(settings, "ZONE_ALLOW_REMOTE", False)
        server = GoServer(_settings(), tmp_path / "server.log", ":0", _flags())
        try:
            assert server.host == "127.0.0.1"
            assert by_hand(server, "/page/main/plans") == (302, "/setup")
        finally:
            server.stop()

    def test_started_by_hand_open_to_the_network_asks_for_a_login(self, fresh, tmp_path, monkeypatch):
        for remote, addr in [(True, ":0"), (False, "0.0.0.0:0")]:
            monkeypatch.setattr(settings, "ZONE_ALLOW_REMOTE", remote)
            server = GoServer(_settings(), tmp_path / "server.log", addr, _flags())
            try:
                assert server.host in ("[::]", "0.0.0.0"), addr
                assert by_hand(server, "/page/main/plans") == (302, "/setup"), addr
            finally:
                server.stop()

    def test_names_in_hosts_count(self, client, fresh, monkeypatch):
        monkeypatch.setattr(settings, "ZONE_ALLOW_REMOTE", False)
        monkeypatch.setattr(settings, "HOSTS", frozenset({"wiki.example.org"}))
        assert client.get("/page/main/plans", headers={"Host": "wiki.example.org"}).headers["Location"] == "/setup"

    def test_the_log_says_so_at_start(self, client, fresh):
        client.get("/setup", headers=HOST)
        assert "this wiki has no users yet" in client.live.log.read_text()
