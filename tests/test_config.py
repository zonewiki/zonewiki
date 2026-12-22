"""The settings file, .zone/config (docs/spec/users.md): Zonewiki reloads it
when it changes, so users, passwords and tokens change without a restart;
a broken file keeps the settings from before and says so on /api/health;
Zonewiki commits the file (its tokens only as hashes), but no route or history
view shows it."""

import subprocess
import time

import pytest

from tests import layout
from tests import said as say
from tests import settings
from tests.conftest import HOST
from tests.goserver import password_hash, token_hash

USERS = {"alice": ("alice-pw", "alice-token")}


@pytest.fixture()
def config(wiki_dir, client, monkeypatch):
    """alice from the settings file, Zonewiki running; returns the file."""
    monkeypatch.setattr(settings, "USERS", dict(USERS))
    client.live.ensure()
    return wiki_dir / ".zone" / "config"


def write(path, text):
    """Rewrites the file as an editor would, and waits until Zonewiki looks at
    it again (at most once a second, at a request): its next request takes
    the change. (Not polled with logins: wrong ones are throttled.)"""
    path.write_text(text, encoding="utf-8")
    time.sleep(1.1)


def user(name, password, token=""):
    return (f"[user {name}]\npassword = {password_hash(password)}\n"
            + (f"mcp-token = {token_hash(token)}\n" if token else ""))


def until(check, timeout=5.0):
    """check() turns true within timeout (Zonewiki looks at the file at most
    once a second)."""
    end = time.monotonic() + timeout
    while True:
        if check():
            return True
        if time.monotonic() > end:
            return False
        time.sleep(0.1)


def login(client, name, password):
    return client.post("/login", data={"username": name, "password": password}, headers=HOST)


def signed_in(client):
    return client.get("/page/main/index", headers=HOST).status_code == 200


def mcp(client, token):
    return client.post("/mcp", headers={**HOST, "Authorization": f"Bearer {token}"}, json={
        "jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": "list_pages", "arguments": {}}})


def test_a_new_user_signs_in_without_a_restart(client, config):
    server = client.live.server
    assert login(client, "carol", "carol-pw").status_code == 200
    write(config, config.read_text() + user("carol", "carol-pw"))
    assert login(client, "carol", "carol-pw").status_code == 302
    assert signed_in(client) and client.live.server is server


def test_a_removed_user_is_signed_out(client, config):
    login(client, "alice", "alice-pw")
    assert signed_in(client)
    write(config, user("bob", "bob-pw"))
    assert until(lambda: not signed_in(client))


def test_removing_every_user_keeps_the_login_until_a_restart(client, config):
    """No users and no password would open the wiki, and spaces/ with it:
    a running Zonewiki doesn't take that from a reload."""
    login(client, "alice", "alice-pw")
    write(config, "locale = de-AT\n")
    assert until(lambda: client.get("/api/health", headers=HOST).status_code == 503)
    assert "names no user now" in client.get("/api/health", headers=HOST).get_json()["error"]
    client.post("/logout", headers=HOST)
    assert client.get("/page/main/index", headers=HOST).status_code == 302
    assert login(client, "alice", "alice-pw").status_code == 302


def test_a_changed_password(client, config):
    """The new password signs in, the old one not, and a session of the
    old one ends (a stolen cookie with it)."""
    login(client, "alice", "alice-pw")
    assert signed_in(client)
    write(config, user("alice", "new-pw", "alice-token"))
    assert until(lambda: not signed_in(client))
    assert login(client, "alice", "new-pw").status_code == 302
    client.post("/logout", headers=HOST)
    assert login(client, "alice", "alice-pw").status_code == 200


def test_a_changed_mcp_token_takes_effect_at_once(client, config):
    assert mcp(client, "alice-token").status_code == 200
    write(config, user("alice", "alice-pw", "new-token"))
    assert until(lambda: mcp(client, "new-token").status_code == 200)
    assert mcp(client, "alice-token").status_code == 401


def test_a_broken_file_keeps_the_settings_and_fails_health(client, config):
    assert client.get("/api/health", headers=HOST).get_json() == {"ok": True}
    login(client, "alice", "alice-pw")
    good = config.read_text()
    write(config, good + "pasword = x\n")
    assert until(lambda: client.get("/api/health", headers=HOST).status_code == 503)
    error = client.get("/api/health", headers=HOST).get_json()["error"]
    assert "line" in error and "keeps its settings from before" in error
    assert signed_in(client)                                      # alice stays in
    client.post("/logout", headers=HOST)
    assert client.get("/page/main/index", headers=HOST).status_code == 302   # and no one else gets in
    assert login(client, "alice", "alice-pw").status_code == 302
    write(config, good + "\n")
    assert until(lambda: client.get("/api/health", headers=HOST).status_code == 200)


def test_health_needs_no_login(client, config):
    assert client.get("/api/health", headers=HOST).status_code == 200


def test_health_tells_only_who_may_read_the_wiki_what_is_wrong(client, config):
    """The error may name users: without a session, only that there is one."""
    write(config, config.read_text() + "[user dave]\n")
    assert until(lambda: client.get("/api/health", headers=HOST).status_code == 503)
    error = client.get("/api/health", headers=HOST).get_json()["error"]
    assert "dave" not in error and "see Zonewiki's log" in error
    login(client, "alice", "alice-pw")
    assert "dave" in client.get("/api/health", headers=HOST).get_json()["error"]


def test_settings_reload_too(client, config):
    write(config, "locale = de-AT\nhosts = wiki.example.org\n" + config.read_text())
    login(client, "alice", "alice-pw")
    assert until(lambda: 'data-locale="de-AT"' in client.get("/page/main/index", headers=HOST).data.decode())


def test_a_password_without_users(no_users, client, wiki_dir, monkeypatch):
    """The file's password is a hash, as an earlier Zonewiki's config passwd
    made it: it signs in, to name the wiki (/setup)."""
    monkeypatch.setattr(settings, "CONFIG_FILE", f"password = {password_hash('pw')}\n")
    assert client.get("/page/main/index", headers=HOST).headers["Location"] == "/setup"
    assert client.get("/setup", headers=HOST).headers["Location"] == "/login?next=/setup"
    assert client.post("/login", data={"password": "nope"}, headers=HOST).status_code == 200
    assert client.post("/login", data={"password": "pw"}, headers=HOST).status_code == 302
    assert 'name="username"' in client.get("/setup", headers=HOST).get_data(as_text=True)


def git(wiki, *args):
    return subprocess.run(["git", *args], cwd=wiki, capture_output=True, text=True, check=True,
                          env=settings.GIT_ENV).stdout


def test_the_file_is_kept_out_of_git_and_never_shown(client, git_wiki_dir, monkeypatch):
    """Zonewiki keeps all of .zone/ out of git, the settings file too (account data
    stays out of git); a change goes to the log, names and keys only; no page
    route serves it, and Zonewiki's history leaves it out."""
    monkeypatch.setattr(settings, "USERS", dict(USERS))
    login(client, "alice", "alice-pw")
    config = git_wiki_dir / ".zone" / "config"
    main = git_wiki_dir / layout.MAIN   # a repository per space: .zone/ is the wiki's, no space's
    files = git(main, "ls-files")
    assert ".zone/" not in files and git(main, "log", "--all", "--format=%H", "--", ".zone/config") == ""
    write(config, config.read_text() + user("carol", "carol-pw", "carol-token"))
    client.get("/page/main/index", headers=HOST)
    assert until(lambda: "Change settings: add user carol" in client.live.log.read_text())
    assert "carol-pw" not in client.live.log.read_text() and "pbkdf2" not in client.live.log.read_text()
    assert git(main, "status", "--porcelain").strip() == ""
    # Each probe aims at a file that is there on format 4: the wiki's settings and its
    # format and repository list, and the main space's git settings.
    for there in (config, git_wiki_dir / ".zone" / "format", git_wiki_dir / ".zone" / "repos", main / ".git" / "config"):
        assert there.is_file(), there
    for path in ("/page/.zone/config", "/api/page-preview/.zone/config", "/edit/.zone/config", "/_assets/../.zone/config",
                 "/page/main/../.zone/config", "/page/main/%2E%2E/.zone/config", "/api/page-preview/main/../.zone/config",
                 "/edit/main/../.zone/config", "/main/_assets/../../.zone/config",
                 "/page/.zone/format", "/page/.zone/repos", "/page/main/../.zone/repos",
                 "/page/main/.git/config", "/api/page-preview/main/.git/config", "/edit/main/.git/config",
                 "/main/_assets/../.git/config", "/_assets/../main/.git/config",
                 "/page/.leaf/config", "/_assets/../.leaf/config"):
        resp = client.get(path, headers=HOST)
        assert resp.status_code in (400, 404) and b"pbkdf2" not in resp.data and b"repositoryformatversion" not in resp.data, path
        assert not any(name in resp.data for name in (b"alice-token", b"carol-token", b"[core]")), path
    for path in ("/uncommitted", "/api/uncommitted"):
        body = client.get(path, headers=HOST).data.decode()
        assert ".zone" not in body, path


def test_a_clone_without_its_users_doesnt_start_open(client, git_wiki_dir, monkeypatch):
    """A wiki whose history has users' commits but no settings file (a clone
    of its git remote) won't start without a login, nor with a file of
    comments only, nor with an old no-login = yes (ignored): its
    .zone/format says 4, not 4 unnamed, as only a named wiki's does."""
    monkeypatch.setattr(settings, "USERS", dict(USERS))
    login(client, "alice", "alice-pw")
    client.post("/api/notes", data={"title": "Alices"}, headers=HOST)   # a commit by alice
    monkeypatch.setattr(settings, "USERS", {})   # no settings file at all
    with pytest.raises(RuntimeError, match="didn't start"):
        client.get("/page/main/index", headers=HOST)
    log = client.live.log.read_text()
    assert "names no user" in log and "zonewiki user add NAME" in log
    assert "create an empty" not in log
    monkeypatch.setattr(settings, "CONFIG_FILE", "# no login, on purpose\n")
    with pytest.raises(RuntimeError, match="didn't start"):
        client.get("/page/main/index", headers=HOST)
    monkeypatch.setattr(settings, "CONFIG_FILE", "no-login = yes\n")
    with pytest.raises(RuntimeError, match="didn't start"):
        client.get("/page/main/index", headers=HOST)


def test_an_emptied_settings_file_doesnt_open_its_users_pages(client, git_wiki_dir, monkeypatch):
    """A wiki with two users, each with a private page, whose settings file
    is emptied while it is down (a failed write, a truncation, a bad
    restore): its next start is refused, not open to everyone with every
    private page and its words in search."""
    users = {"alice": ("alice-pw", ""), "bob": ("bob-pw", "")}
    monkeypatch.setattr(settings, "USERS", users)
    for name in users:
        login(client, name, f"{name}-pw")
        resp = client.post("/api/notes", data={"title": "Vacation", "content": f"zanzibar{name}"}, headers=HOST)
        assert resp.get_json()["slug"].startswith(f"~/{name}/home/"), resp.data   # committed as theirs
        client.post("/logout", headers=HOST)
    for name in users:
        assert name in git(git_wiki_dir / layout.own(name), "log", "--format=%an")
    client.live.stop()
    (git_wiki_dir / ".zone" / "config").write_text("")   # 0 bytes, kept by the harness (it wrote other text)
    monkeypatch.setattr(settings, "USERS", {})
    with pytest.raises(RuntimeError, match="didn't start"):
        client.get("/search", query_string={"q": "zanzibaralice"}, headers=HOST)
    assert (git_wiki_dir / ".zone" / "config").read_text() == ""
    log = client.live.log.read_text()
    assert "names no user" in log and "Restore .zone/config" in log


def test_an_old_no_login_line_is_said_at_start_and_goes_at_a_write(client, git_wiki_dir, monkeypatch):
    """A file from 0.8 that says no-login = yes beside its users: the start
    logs that it is ignored, and the next write of the file, a password
    changed in the browser, drops it."""
    monkeypatch.setattr(settings, "USERS", dict(USERS))
    monkeypatch.setattr(settings, "CONFIG_FILE", "no-login = yes\n")
    assert client.get("/page/main/index", headers=HOST).status_code == 302   # a login all the same
    assert ".zone/config has a no-login line, which is ignored" in client.live.log.read_text()
    login(client, "alice", "alice-pw")
    client.get("/password", headers=HOST)
    new = "a-vacation-pw"
    resp = client.post("/password", data={"current": "alice-pw", "password": new, "again": new}, headers=HOST)
    assert resp.status_code == 303, resp.data
    text = (git_wiki_dir / ".zone" / "config").read_text()
    assert "no-login" not in text and "[user alice]" in text


def test_a_new_wikis_first_commit_has_no_secret_key(client, wiki_dir, monkeypatch):
    monkeypatch.setattr(settings, "GIT_ENABLED", True)
    monkeypatch.setattr(settings, "CONFIG_FILE", "locale = de-AT\n")
    client.get("/page/main/index", headers=HOST)
    files = git(wiki_dir / layout.MAIN, "ls-files")
    assert "index.md" in files and ".zone/" not in files


def test_an_upload_ticket_has_no_more_than_its_user_has_now(client, config, wiki_dir):
    """A ticket from upload_file (docs/spec/mcp.md, Upload tickets) is asked
    again when it is used: its user made a viewer since uploads nothing, and
    one disabled since has no ticket."""
    from io import BytesIO

    def ticket():
        resp = client.post("/mcp", headers={**HOST, "Authorization": "Bearer alice-token"}, json={
            "jsonrpc": "2.0", "id": 1, "method": "tools/call",
            "params": {"name": "upload_file", "arguments": {"filename": "plan.txt", "page": layout.own("alice", "diary")}}})
        text = resp.get_json()["result"]["content"][0]["text"]
        assert say.who_opens_own("alice") in text
        return text.split("Bearer ")[1].split("'")[0]

    def send(ticket):
        return client.post("/api/upload", data={"file": (BytesIO(b"hers"), "x.txt")}, content_type="multipart/form-data",
                           headers={**HOST, "Authorization": f"Bearer {ticket}"})

    first, second, third = ticket(), ticket(), ticket()
    # The link relative from her page, which keeps its file (design 6a).
    assert send(first).get_json()["url"] == "_assets/plan.txt"
    write(config, user("alice", "alice-pw", "alice-token") + "role = viewer\n" + user("bob", "bob-pw") + "role = admin\n")
    assert until(lambda: mcp(client, "alice-token").status_code == 200)
    assert send(second).status_code == 403
    write(config, user("alice", "alice-pw", "alice-token") + "disabled = true\n" + user("bob", "bob-pw") + "role = admin\n")
    assert until(lambda: mcp(client, "alice-token").status_code == 401)
    assert send(third).status_code == 401
    assert sorted(p.name for p in (wiki_dir / layout.uploads(layout.own("alice"))).iterdir()) == ["plan.txt"]


def test_an_upload_ticket_is_of_the_token_that_asked(client, config, wiki_dir):
    """A ticket handed out under a token is spent only while that token is
    still the user's: a settings reload that leaves it keeps the ticket, a
    new token in its place ends it."""
    from io import BytesIO

    def ticket():
        resp = client.post("/mcp", headers={**HOST, "Authorization": "Bearer alice-token"}, json={
            "jsonrpc": "2.0", "id": 1, "method": "tools/call",
            "params": {"name": "upload_file", "arguments": {"filename": "plan.txt", "page": layout.own("alice", "diary")}}})
        return resp.get_json()["result"]["content"][0]["text"].split("Bearer ")[1].split("'")[0]

    def send(ticket):
        return client.post("/api/upload", data={"file": (BytesIO(b"hers"), "x.txt")}, content_type="multipart/form-data",
                           headers={**HOST, "Authorization": f"Bearer {ticket}"})

    first, second = ticket(), ticket()
    write(config, user("alice", "alice-pw", "alice-token") + user("bob", "bob-pw") + "role = viewer\n")
    assert until(lambda: mcp(client, "alice-token").status_code == 200)
    assert send(first).status_code == 200
    write(config, user("alice", "alice-pw", "alice-token-2") + user("bob", "bob-pw"))
    assert until(lambda: mcp(client, "alice-token").status_code == 401)
    assert send(second).status_code == 401
