"""Users ([user …] in .zone/config, docs/spec/users.md): a login per user, the session
naming its user, per-user MCP tokens, and commits authored by whoever made
the change."""

import html
import json
import re
import subprocess
from io import BytesIO

import pytest

from tests import layout
from tests import said as say
from tests import settings
from tests.conftest import HOST, content_hash, fresh_wiki, make_list, move_yes, share_choice

USERS = {"alice": ("alice-pw", "alice-token"), "bob": ("bob-pw", "")}


@pytest.fixture()
def users(monkeypatch):
    monkeypatch.setattr(settings, "USERS", dict(USERS))


def login(client, name, password):
    return client.post("/login", data={"username": name, "password": password}, headers=HOST)


def mcp(client, token, tool="list_pages", **args):
    return client.post("/mcp", headers={**HOST, "Authorization": f"Bearer {token}"}, json={
        "jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": tool, "arguments": args}})


def authors(wiki):
    """Each commit's author and subject, newest first."""
    out = subprocess.run(["git", "log", "--format=%an|%s"], cwd=wiki, capture_output=True, text=True,
                         check=True, env=settings.GIT_ENV).stdout
    return [tuple(line.split("|", 1)) for line in out.splitlines()]


class TestLogin:

    def test_login_form_asks_for_the_user_only_with_users(self, client, users, monkeypatch, tmp_path_factory):
        body = client.get("/login", headers=HOST).data.decode()
        assert 'name="username"' in body and 'autocomplete="username"' in body
        fresh_wiki(monkeypatch, tmp_path_factory.mktemp("unnamed"))   # a wiki without users: one never named
        monkeypatch.setattr(settings, "USERS", {})
        monkeypatch.setattr(settings, "PASSWORD", "pw")
        assert 'name="username"' not in client.get("/login", headers=HOST).data.decode()

    def test_each_user_signs_in_with_their_own_password(self, client, users):
        assert client.get("/page/index", headers=HOST).status_code == 302
        assert login(client, "alice", "bob-pw").status_code == 200
        resp = login(client, "Alice", "alice-pw")   # names are lowercase; case and spaces don't matter
        assert resp.status_code == 302
        body = client.get("/page/index", headers=HOST).data.decode()
        assert 'class="top-user module-menu-btn"' in body and 'aria-label="alice: account menu" title="alice"' in body
        assert "signout-form" not in body and body.count('action="/logout"') == 1   # Sign out: in the menu alone
        client.post("/logout", headers=HOST)
        assert login(client, "bob", "bob-pw").status_code == 302
        assert "Signed in as <strong>bob</strong>" in client.get("/page/index", headers=HOST).data.decode()

    def test_wrong_login_keeps_the_name_and_says_so(self, client, users):
        for name, password in [("alice", "nope"), ("carol", "alice-pw"), ("", "")]:
            resp = login(client, name, password)
            body = resp.data.decode()
            assert resp.status_code == 200 and "Incorrect user name or password." in body
        body = login(client, '"><b>x', "pw").data.decode()
        assert 'value="&#34;&gt;&lt;b&gt;x"' in body and "<b>x" not in body
        assert client.get("/page/index", headers=HOST).status_code == 302

    def test_wrong_logins_are_throttled(self, client, users):
        for _ in range(5):
            login(client, "alice", "guess")
        resp = login(client, "alice", "alice-pw")
        assert resp.status_code == 429 and "Try again in" in resp.data.decode()

    def test_signing_in_as_oneself_doesnt_clear_guesses_at_another(self, client, users):
        # bob guesses alice's password and signs in as himself between the
        # guesses: his success clears only his own count (it used to clear
        # the client, so a user had unlimited guesses at the admin's).
        statuses = []
        for round_ in range(4):
            for i in range(4):
                statuses.append(login(client, "alice", f"guess-{round_}-{i}").status_code)
            assert login(client, "bob", "bob-pw").status_code == 302
            client.post("/logout", headers=HOST)
        assert statuses[:5] == [200] * 5 and set(statuses[5:]) == {429}
        assert login(client, "alice", "alice-pw").status_code == 429   # even the right one, for now
        # ... and so is a right current password on Change password, which
        # changes nothing when the new one is refused.
        assert login(client, "bob", "bob-pw").status_code == 302
        resp = client.post("/password", data={"current": "bob-pw", "password": "x", "again": "x"}, headers=HOST)
        assert resp.status_code == 403 and "at least 8" in resp.data.decode()
        client.post("/logout", headers=HOST)
        assert login(client, "alice", "guess").status_code == 429

    def test_guesses_over_many_names_count_together(self, client, users):
        # One client's wrong tries over every name it tries: past 20, every
        # try of it waits, a right one for an account it hasn't tried too.
        for i in range(20):
            assert login(client, f"user{i}", "guess").status_code == 200
        assert login(client, "bob", "bob-pw").status_code == 429
        resp = client.post("/login", data={"username": "bob", "password": "bob-pw"},
                           headers={**HOST, "X-Forwarded-For": "203.0.113.9"})
        assert resp.status_code == 302                                     # another client isn't held up

    def test_logins_sent_at_once_are_counted_one_by_one(self, client, users):
        # Not all let in before the first counts as a failure: five are
        # checked, the rest wait.
        import threading
        client.get("/login", headers=HOST)   # the server with these users is up
        statuses = []
        def guess(i):
            statuses.append(login(client, "alice", f"guess{i}").status_code)
        threads = [threading.Thread(target=guess, args=(i,)) for i in range(15)]
        for t in threads:
            t.start()
        for t in threads:
            t.join()
        assert sorted(statuses) == [200] * 5 + [429] * 10

    def test_an_ipv6_network_is_one_client(self, client, users):
        # A client has a whole /64 to take addresses from: they count together.
        def guess(addr):
            return client.post("/login", data={"username": "alice", "password": "guess"},
                               headers={**HOST, "X-Forwarded-For": addr})
        for i in range(5):
            assert guess(f"2001:db8:0:1::{i + 1}").status_code == 200
        assert guess("2001:db8:0:1:ffff::9").status_code == 429
        assert guess("2001:db8:0:2::1").status_code == 200   # another network

    def test_a_removed_user_is_signed_out(self, client, users, monkeypatch):
        login(client, "alice", "alice-pw")
        assert client.get("/page/index", headers=HOST).status_code == 200
        monkeypatch.setattr(settings, "USERS", {"bob": USERS["bob"]})
        assert client.get("/page/index", headers=HOST).status_code == 302

    def test_switching_from_a_password_to_users_signs_out(self, client, monkeypatch):
        monkeypatch.setattr(settings, "PASSWORD", "pw")
        client.post("/login", data={"password": "pw"}, headers=HOST)
        assert client.get("/page/index", headers=HOST).status_code == 200
        monkeypatch.setattr(settings, "PASSWORD", "")
        monkeypatch.setattr(settings, "USERS", dict(USERS))
        assert client.get("/page/index", headers=HOST).status_code == 302

    def test_no_name_without_users(self, client, monkeypatch):
        monkeypatch.setattr(settings, "PASSWORD", "pw")
        client.post("/login", data={"password": "pw"}, headers=HOST)
        body = client.get("/page/index", headers=HOST).data.decode()
        assert "signout-form" not in body and "Signed in as" not in body and "account menu" not in body
        # The menu is there all the same: three lines open it, at the top
        # right on every screen, and Sign out is in it.
        assert body.count('class="top-user top-menu module-menu-btn"') == 1 and "signout-user" not in body
        assert body.count('action="/logout"') == 1 and 'action="/logout" class="menu-signout"' in body
        menu = body.split('class="module-menu page-menu"', 1)[1].split("</div>", 1)[0]
        assert re.findall(r'href="([^"]*)"', menu) == ["/changes", "/assistant", "/help"] and ">Settings</a>" in menu   # Change password: a tab of Settings
        assert 'action="/logout"' in menu and ">Sign out</button>" in menu and "menu-sharing" not in menu   # Sharing mode: S, not the menu


class TestDisabled:
    """disabled = yes in a user's section: no sign-in, sessions end, the MCP
    token is refused; the files stay."""

    def test_a_disabled_user_cannot_sign_in_and_is_told_so_only_with_the_password(self, client, users, monkeypatch):
        monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"disabled": "yes"}})
        body = login(client, "alice", "alice-pw").data.decode()
        assert "Your account is disabled" in body
        assert client.get("/page/index", headers=HOST).status_code == 302
        body = login(client, "alice", "wrong").data.decode()
        assert "Incorrect user name or password." in body and "disabled" not in body

    def test_disabling_stops_the_session_and_enabling_lets_it_go_on(self, client, users, monkeypatch):
        login(client, "alice", "alice-pw")
        assert client.get("/page/index", headers=HOST).status_code == 200
        monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"disabled": "yes"}})
        assert client.get("/page/index", headers=HOST).status_code == 302
        # Enabled again, a session not yet expired works again (a new
        # password, not disabling, is what ends a stolen one).
        monkeypatch.setattr(settings, "USER_SETTINGS", {})
        assert client.get("/page/index", headers=HOST).status_code == 200

    def test_a_disabled_users_token_is_refused(self, client, users, monkeypatch):
        assert mcp(client, "alice-token").status_code == 200
        monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"disabled": "yes"}})
        assert mcp(client, "alice-token").status_code in (401, 403)


class TestMCP:

    def test_each_user_has_their_own_token(self, client, users):
        assert mcp(client, "alice-token").status_code == 200
        assert mcp(client, "wrong").status_code == 401
        assert mcp(client, "").status_code == 401   # bob has none: no empty token gets in

    def test_without_any_token_there_is_the_way_to_sign_in(self, client, monkeypatch):
        # No token is set, but a user can let an assistant in (OAuth, test_oauth.py).
        monkeypatch.setattr(settings, "USERS", {"bob": USERS["bob"]})
        resp = mcp(client, "x")
        assert resp.status_code == 401 and "resource_metadata=" in resp.headers["WWW-Authenticate"]

    def test_off_without_any_token_and_without_oauth(self, client, monkeypatch):
        monkeypatch.setattr(settings, "USERS", {"bob": USERS["bob"]})
        monkeypatch.setattr(settings, "CONFIG_FILE", "mcp-oauth = no\n")
        resp = mcp(client, "x")
        assert resp.status_code == 403 and "./run.sh user token NAME" in resp.get_json()["error"]


class TestSigningOut:
    """Signing out ends the session, not only the browser's cookie of it
    (docs/spec/security.md, Signing out): a copy of the cookie taken before
    stops working, and Zonewiki remembers that across a restart."""

    def test_a_copy_of_the_cookie_stops_working(self, client, git_wiki_dir, users):
        login(client, "alice", "alice-pw")
        copy = client.cookies["session"]
        assert client.get("/page/index", headers=HOST).status_code == 200
        client.post("/logout", headers=HOST)
        client.set_cookie("session", copy)
        resp = client.get("/page/index", headers=HOST)
        assert resp.status_code == 302 and "/login" in resp.headers["Location"]
        # Kept as state beside the session key: the id and until when, not the cookie.
        kept = json.loads((git_wiki_dir / ".zone" / "signed-out").read_text())
        assert len(kept) == 1 and copy not in json.dumps(kept)
        assert ".zone" not in subprocess.run(["git", "status", "--porcelain"], cwd=git_wiki_dir,
                                             capture_output=True, text=True).stdout

    def test_other_sessions_of_the_user_go_on(self, client, users):
        login(client, "alice", "alice-pw")
        phone = client.cookies["session"]
        client.cookies.clear()
        login(client, "alice", "alice-pw")
        client.post("/logout", headers=HOST)
        client.set_cookie("session", phone)
        assert client.get("/page/index", headers=HOST).status_code == 200
        # And signing in again works.
        client.post("/logout", headers=HOST)
        login(client, "alice", "alice-pw")
        assert client.get("/page/index", headers=HOST).status_code == 200

    def test_the_wikis_one_password_too(self, client, monkeypatch):
        monkeypatch.setattr(settings, "PASSWORD", "one password")
        assert client.post("/login", data={"password": "one password"}, headers=HOST).status_code == 302
        copy = client.cookies["session"]
        client.post("/logout", headers=HOST)
        client.set_cookie("session", copy)
        assert client.get("/page/index", headers=HOST).status_code == 302

    def test_a_cookie_zone_didnt_sign_signs_no_one_out(self, client, git_wiki_dir, users):
        client.set_cookie("session", "eyJhdXRoIjp0cnVlfQ.forged")
        client.post("/logout", headers=HOST)
        assert not (git_wiki_dir / ".zone" / "signed-out").exists()


class TestPrivateHome:
    """/private opens the signed-in user's private home, spaces/~/<user>/index
    (docs/spec/users.md, Private pages): made on the first visit, never
    renamed or deleted."""

    def test_opens_your_own_home_and_makes_it_once(self, client, git_wiki_dir, users):
        login(client, "alice", "alice-pw")
        resp = client.get("/private", headers=HOST)
        assert resp.status_code == 302 and resp.headers["Location"] == "/page/spaces/~/alice/index"
        home = git_wiki_dir / layout.own("alice", "index.md")
        assert home.read_text().startswith("# Private\n") and "## Links" in home.read_text()
        assert authors(git_wiki_dir)[0] == ("alice", "Create spaces/~/alice/index")
        assert "hidden from the other users of this wiki." in client.get("/page/spaces/~/alice/index", headers=HOST).data.decode()
        home.write_text("# Mine\n\n[[plans]]\n")
        client.get("/private", headers=HOST)
        assert home.read_text() == "# Mine\n\n[[plans]]\n"   # a later visit leaves it alone

    def test_each_user_gets_their_own(self, client, git_wiki_dir, users):
        login(client, "alice", "alice-pw")
        client.get("/private", headers=HOST)
        client.post("/logout", headers=HOST)
        login(client, "bob", "bob-pw")
        resp = client.get("/private", headers=HOST)
        assert resp.headers["Location"] == "/page/spaces/~/bob/index"
        assert (git_wiki_dir / layout.own("bob", "index.md")).exists()

    def test_needs_a_login(self, client, users):
        resp = client.get("/private", headers=HOST)
        assert resp.status_code == 302 and "/login" in resp.headers["Location"]

    def test_there_is_no_private_home_without_users(self, client, wiki_dir):
        assert client.get("/private", headers=HOST).status_code == 404
        assert not (wiki_dir / "spaces").exists()

    def test_it_is_never_renamed_or_deleted(self, client, wiki_dir, users):
        login(client, "alice", "alice-pw")
        client.get("/private", headers=HOST)
        home = wiki_dir / layout.own("alice", "index.md")
        assert client.post("/delete/spaces/~/alice/index", headers=HOST).status_code == 400
        assert client.post("/rename/spaces/~/alice/index", data={"new_name": layout.own("alice", "start")},
                           headers=HOST).status_code == 400
        for tool, args in [("delete_page", {"slug": layout.own("alice", "index")}),
                           ("rename_page", {"slug": layout.own("alice", "index"), "new_slug": layout.own("alice", "start")})]:
            body = mcp(client, "alice-token", tool, **args).get_json()
            assert "can't be" in str(body), tool
        assert home.exists() and not (wiki_dir / layout.own("alice", "start.md")).exists()
        # Another page in the folder is an ordinary private page.
        write = wiki_dir / layout.own("alice", "diary.md")
        write.write_text("# Diary\n")
        assert client.post("/delete/spaces/~/alice/diary", headers=HOST).status_code in (200, 302)

    def test_without_users_private_index_is_an_ordinary_page(self, client, wiki_dir):
        (wiki_dir / layout.own("alice")).mkdir(parents=True)
        (wiki_dir / layout.own("alice", "index.md")).write_text("# Index\n")
        assert client.post("/delete/spaces/~/alice/index", headers=HOST).status_code in (200, 302)
        assert not (wiki_dir / layout.own("alice", "index.md")).exists()


class TestMakeShared:
    """Make shared (the page menu: a rename out of the user's private folder), a
    🔒 on private pages, and what a rename into the folder does to the links."""

    PLANS = "# Plans\n\nSee [[ideas]].\n"

    @pytest.fixture()
    def alice(self, client, git_wiki_dir, users):
        (git_wiki_dir / "plans.md").write_text(self.PLANS)
        (git_wiki_dir / "ideas.md").write_text("# Ideas\n\nA shared idea.\n")
        subprocess.run(["git", "add", "-A"], cwd=git_wiki_dir, check=True, env=settings.GIT_ENV)
        subprocess.run(["git", "commit", "-qm", "Pages"], cwd=git_wiki_dir, check=True, env=settings.GIT_ENV)
        login(client, "alice", "alice-pw")
        return client

    def view(self, client, slug):
        return client.get(f"/page/{slug}", headers=HOST).data.decode()

    def test_a_shared_page_offers_no_move_and_has_no_lock(self, alice):
        body = self.view(alice, "ideas")
        assert "Make private" not in body and "Make shared" not in body and 'class="lock"' not in body

    def test_a_private_page_offers_make_shared_and_has_a_lock(self, alice, git_wiki_dir):
        (git_wiki_dir / layout.own("alice")).mkdir(parents=True)
        (git_wiki_dir / layout.own("alice", "notes/deep.md")).parent.mkdir()
        (git_wiki_dir / layout.own("alice", "notes/deep.md")).write_text("# Deep\n")
        body = self.view(alice, layout.own("alice", "notes/deep"))
        assert "Make shared…" in body and "Make private" not in body
        assert share_choice(body, "notes/deep")
        assert '<h1>Deep <span class="lock"' in body

    def test_not_offered_for_homes_quicknotes_or_without_users(self, alice, client, wiki_dir, monkeypatch, tmp_path_factory):
        alice.get("/private", headers=HOST)
        note = alice.post("/api/notes", data={"title": "Idea"}, headers=HOST).get_json()["slug"]
        for slug in ("index", layout.own("alice", "index"), note):
            body = self.view(alice, slug)
            assert "Make shared" not in body, slug
        # A wiki without users is one never named (one that lost its users
        # doesn't start): a new one, with a page where alice's home was.
        own = layout.own("alice", "index")
        fresh_wiki(monkeypatch, tmp_path_factory.mktemp("unnamed"), {own: "# Home\n"})
        monkeypatch.setattr(settings, "USERS", {})
        monkeypatch.setattr(settings, "CONFIG_FILE", "# no login, on purpose\n")
        assert "Make shared" not in self.view(client, own)

    def test_a_shared_page_is_renamed_into_the_folder_only_once_asked(self, alice, git_wiki_dir):
        """Others have seen it, and link to it: the rename asks first, naming
        them (tests/test_space_moves.py), and nothing changes until the yes."""
        before = (git_wiki_dir / "plans.md").read_text()
        head = authors(git_wiki_dir)[0]
        for url, back in (("/rename/ideas", "/edit/ideas"), ("/rename/ideas", "/page/ideas")):
            data = {"new_name": layout.own("alice", "ideas")}
            if back == "/page/ideas":
                data["from"] = "page"
            resp = alice.post(url, data=data, headers=HOST)
            loc = resp.headers["Location"]
            assert resp.status_code == 302 and loc == back + "?rename_name=spaces/~/alice/ideas"
            assert say.loses() in alice.get(loc, headers=HOST).get_data(as_text=True)
        assert (git_wiki_dir / "ideas.md").exists() and not (git_wiki_dir / layout.own("alice", "ideas.md")).exists()
        assert (git_wiki_dir / "plans.md").read_text() == before and authors(git_wiki_dir)[0] == head
        body = alice.get("/page/ideas?rename_name=spaces/~/alice/ideas", headers=HOST).get_data(as_text=True)
        assert 'name="unlink"' not in body

    def test_making_it_shared_takes_its_private_images_along(self, alice, git_wiki_dir):
        """Others can't open /spaces/~alice/_assets/…: the page gets copies in
        _assets/ (a taken name gets a number), her own files stay."""
        mine = git_wiki_dir / layout.uploads(layout.own("alice"))
        mine.mkdir(parents=True)
        (mine / "a.png").write_bytes(b"A")
        (mine / "b.png").write_bytes(b"B")
        (mine / "my map.png").write_bytes(b"M")
        (git_wiki_dir / layout.uploads()).mkdir(exist_ok=True)
        (git_wiki_dir / layout.uploads(layout.MAIN, "b.png")).write_bytes(b"other b")        # a different file by that name
        (git_wiki_dir / layout.own("alice", "trip.md")).write_text(
            "# Trip\n\n![a](/spaces/~alice/_assets/a.png) ![b](/spaces/~alice/_assets/b.png)\n"
            "`/spaces/~alice/_assets/a.png`\n![m](/spaces/~alice/_assets/my%20map.png)\n")
        (git_wiki_dir / layout.own("alice", "other.md")).write_text("# Other\n\n![a](/spaces/~alice/_assets/a.png)\n")
        subprocess.run(["git", "add", "-A"], cwd=git_wiki_dir, check=True, env=settings.GIT_ENV)
        subprocess.run(["git", "commit", "-qm", "Her pages"], cwd=git_wiki_dir, check=True, env=settings.GIT_ENV)
        body = alice.get("/page/spaces/~/alice/trip", headers=HOST).get_data(as_text=True)
        resp = alice.post("/rename/spaces/~/alice/trip", data={"from": "page", "share_to": share_choice(body, "trip")}, headers=HOST)
        assert resp.headers["Location"] == "/page/trip"
        assert (git_wiki_dir / "trip.md").read_text() == (
            "# Trip\n\n![a](/_assets/a.png) ![b](/_assets/b-2.png)\n`/spaces/~alice/_assets/a.png`\n"
            "![m](/_assets/my%20map.png)\n")
        assert (git_wiki_dir / layout.uploads(layout.MAIN, "my map.png")).read_bytes() == b"M"   # a name with a space, encoded in its link
        assert (git_wiki_dir / layout.uploads(layout.MAIN, "a.png")).read_bytes() == b"A"
        assert (git_wiki_dir / layout.uploads(layout.MAIN, "b-2.png")).read_bytes() == b"B"
        assert (git_wiki_dir / layout.uploads(layout.MAIN, "b.png")).read_bytes() == b"other b"
        assert (mine / "a.png").exists() and "/spaces/~alice/_assets/a.png" in (git_wiki_dir / layout.own("alice", "other.md")).read_text()
        # One commit, with the copies.
        shown = subprocess.run(["git", "log", "-1", "--grep=Rename spaces/~/alice/trip", "--name-only", "--format="],
                               cwd=git_wiki_dir, capture_output=True, text=True, check=True).stdout
        assert "_assets/b-2.png" in shown and "_assets/a.png" in shown and "trip.md" in shown

    def test_making_it_shared_re_points_every_link(self, alice, git_wiki_dir):
        """Her own pages and tasks, and the shared page that linked to her private
        one (marked 🔒 for her, plain text for the others), now reach it."""
        (git_wiki_dir / layout.own("alice")).mkdir(parents=True)
        (git_wiki_dir / layout.own("alice", "ideas.md")).write_text("# Ideas\n")
        links = "[[spaces/~/alice/ideas]] [[spaces/~/alice/ideas|Our ideas]] [x](/page/spaces/~/alice/ideas) `[[spaces/~/alice/ideas]]`\n"
        (git_wiki_dir / layout.own("alice", "diary.md")).write_text("# Diary\n\n" + links)
        (git_wiki_dir / "plans.md").write_text("# Plans\n\n" + links)
        alice.post("/tasks/new-list", data={"name": "own", "private": "1"}, headers=HOST)
        mine = alice.post("/api/tasks", json={"title": "Think about [[spaces/~/alice/ideas]]", "list": "private/own"}).get_json()["id"]
        yes = move_yes(alice, layout.own("alice", "ideas"), "shared-ideas")
        alice.post("/rename/spaces/~/alice/ideas", data={"from": "page", "new_name": "shared-ideas", "confirmed": yes}, headers=HOST)
        want = "# {}\n\n[[shared-ideas]] [[shared-ideas|Our ideas]] [x](/page/shared-ideas) `[[spaces/~/alice/ideas]]`\n"
        assert (git_wiki_dir / layout.own("alice", "diary.md")).read_text() == want.format("Diary")
        assert (git_wiki_dir / "plans.md").read_text() == want.format("Plans")
        titles = {t["id"]: t["title"] for t in alice.get("/api/tasks", headers=HOST).get_json()}
        assert titles[mine] == "Think about [[shared-ideas]]"

    def test_a_name_taken_comes_back_with_the_error(self, alice, git_wiki_dir):
        (git_wiki_dir / layout.own("alice")).mkdir(parents=True)
        (git_wiki_dir / layout.own("alice", "ideas.md")).write_text("# Mine\n")
        resp = alice.post("/rename/ideas", data={"from": "page", "new_name": layout.own("alice", "ideas")}, headers=HOST)
        assert resp.headers["Location"] == "/page/ideas?rename_name=spaces/~/alice/ideas" and (git_wiki_dir / "ideas.md").exists()
        body = html.unescape(alice.get(resp.headers["Location"], headers=HOST).get_data(as_text=True))
        assert 'class="rename-error">A page named "spaces/~/alice/ideas" already exists' in body and "Yes, move it" not in body

    def test_page_lists_and_search_mark_private_pages(self, alice, git_wiki_dir):
        (git_wiki_dir / layout.own("alice")).mkdir(parents=True)
        (git_wiki_dir / layout.own("alice", "diary.md")).write_text("# Diary\n\nzebracorn\n")
        (git_wiki_dir / "ideas.md").write_text("# Ideas\n\nzebracorn\n")
        pages = {p["slug"]: p for p in alice.get("/api/pages-list", headers=HOST).get_json()}
        assert pages[layout.own("alice", "diary")]["private"] is True and pages["ideas"]["private"] is False
        hits = {r["slug"]: r for r in alice.get("/api/search?q=zebracorn", headers=HOST).get_json()}
        assert hits[layout.own("alice", "diary")]["meta"].startswith("🔒 ") and "🔒" not in hits["ideas"]["meta"]


class TestModuleMenu:
    """With users the switcher has two pills by kind, Wiki · Private (pages)
    and Tasks · Notes (tools), Private and Notes with a lock, and a user menu
    (who, Sign out) behind the user button; without them one pill with Notes
    third."""

    @staticmethod
    def parts(body):
        crumb = body.split('<div class="breadcrumb"', 1)[1].split("</nav>", 1)[0]
        top = body.split('<div class="top-actions">', 1)[1].split("</div>", 1)[0] if '<div class="top-actions">' in body else ""
        bar = body.split('<nav class="action-buttons"', 1)[1].split("</nav>", 1)[0]
        return crumb, bar, top

    def test_pages_and_tools_are_a_group_each(self, client, users):
        login(client, "alice", "alice-pw")
        body = client.get("/page/index", headers=HOST).data.decode()
        crumb, bar, top = self.parts(body)
        groups = re.findall(r'<span class="module-group">(.*?)</span>(?=<span class="module-group">|</nav>|$)', crumb + "</nav>", re.S)
        assert [re.findall(r'data-module="(\w+)"', g) for g in groups] == [["wiki", "private"], ["tasks", "notes"]]
        assert 'href="/private"' in groups[0] and 'href="/notes"' in groups[1]
        # A lock in Private and in Notes: only you see them; not in Wiki or Tasks.
        links = dict(re.findall(r'data-module="(\w+)"(.*?)</a>', crumb, re.S))
        assert [k for k, v in links.items() if "module-lock" in v] == ["private", "notes"]
        assert f'title="Private: {say.ONLY_YOU}"' in crumb and f'title="Notes: {say.ONLY_YOU}"' in crumb
        # The phone's bar: the four modules with a divider between the groups, then the actions.
        assert re.findall(r'class="action-label"[^>]*>(\w+)<', bar) == ["Wiki", "Private", "Tasks", "Notes", "Note", "Task", "Search"]
        assert bar.count('class="action-sep"') == 3
        # Notes' tab carries a lock (Private's icon is one); no other tab does.
        assert bar.count('class="action-lock"') == 1
        assert bar.index('data-module="notes"') < bar.index('class="action-lock"') < bar.index('class="action-label"', bar.index('data-module="notes"'))
        assert bar.index('data-module="private"') < bar.index('class="action-sep"') < bar.index('data-module="tasks"')
        assert "module-menu-btn" not in bar and "module-menu-btn" not in crumb
        # Desktop: the user button after Search opens the menu: who, Settings (Connect an assistant, its first tab), Help and Sign out only.
        assert top.index("top-search") < top.index('class="top-user module-menu-btn"')
        assert '>A</span></button>' in top and 'title="alice"' in top and 'aria-haspopup="menu" aria-expanded="false"' in top
        assert body.count('class="module-menu page-menu"') == 1 and 'module-menu' not in bar
        menu = body.split('class="module-menu page-menu"', 1)[1].split("</div></div>", 1)[0]
        assert re.findall(r'href="([^"]*)"', menu) == ["/changes", "/changes?watched=1", "/assistant", "/help"]
        assert 'Signed in as <strong>alice</strong>' in menu and 'action="/logout"' in menu and ">Sign out</button>" in menu

    def test_a_private_list_is_in_its_users_switcher_alone(self, client, wiki_dir, users):
        # The task list switcher lists a private list of yours with a lock;
        # another user doesn't see it at all.
        (wiki_dir / "shop.md").write_text("# Shop\n\n[[tasks: list=shop]]\n", encoding="utf-8")
        (wiki_dir / layout.own("alice")).mkdir(parents=True)
        (wiki_dir / layout.own("alice", "gifts.md")).write_text("# Gifts\n\n[[tasks: list=gifts]]\n", encoding="utf-8")
        login(client, "alice", "alice-pw")
        make_list(client, "shop", headers=HOST)
        make_list(client, "gifts", private=True, headers=HOST)
        nav = client.get("/tasks", headers=HOST).data.decode().split('<nav class="tasks-places"', 1)[1].split("</nav>", 1)[0]
        entries = dict(re.findall(r'data-place="([^"]+)"(.*?)</a>', nav, re.S))
        assert list(entries) == ["mine", "updates", "inbox", "list:private/gifts", "list:shop"]   # My tasks, Updates, her Inbox; neither list pinned: under More
        assert "tasks-place-lock" not in entries["inbox"] and say.ONLY_YOU in entries["inbox"]   # her Inbox is hers alone: its tooltip says so, its icon is the tray
        assert "tasks-place-lock" in entries["list:private/gifts"] and say.ONLY_YOU in entries["list:private/gifts"]
        assert "tasks-place-lock" not in entries["list:shop"]
        client.post("/logout", headers=HOST)
        login(client, "bob", "bob-pw")
        body = client.get("/tasks", headers=HOST).data.decode()
        assert 'data-place="list:shop"' in body and "gifts" not in body
        # alice's page embedding a shared list is no Backlink of it for bob.
        (wiki_dir / layout.own("alice", "errands.md")).write_text("# Errands\n\n[[tasks: list=main/shop]]\n", encoding="utf-8")
        body = client.get("/tasks?list=shop", headers=HOST).data.decode()
        assert 'href="/page/shop"' in body and "errands" not in body
        assert "gifts" not in str(client.get("/api/tasks/due-count?places=1").get_json())

    def test_an_empty_quicknote_says_it_is_private(self, client, users):
        login(client, "alice", "alice-pw")
        assert "only you see them" in client.get("/notes", headers=HOST).data.decode()

    def test_without_users_quicknote_stays_a_pill_in_the_third_place(self, client, wiki_dir):
        body = client.get("/page/index", headers=HOST).data.decode()
        crumb, bar, top = self.parts(body)
        # No user menu, but the menu: after Search, three lines open what a
        # wiki without users has of it (no name, no Groups, nothing to sign
        # out of; where a login is set, since there is none).
        assert top.index("top-search") < top.index('class="top-user top-menu module-menu-btn"')
        assert 'aria-label="Menu"' in top and "account menu" not in body
        assert body.count('class="module-menu page-menu"') == 1 and "module-menu" not in bar
        menu = body.split('class="module-menu page-menu"', 1)[1].split("</div>", 1)[0]
        assert 'aria-label="Menu"' in menu
        assert re.findall(r'href="([^"]*)"', menu) == ["/changes", "/assistant", "/help/self-hosting#setting-a-login", "/help"]
        assert "menu-sharing" not in menu and "Signed in as" not in menu and "/logout" not in body
        # Phones: the same three lines, the same button.
        assert "signout-" not in body and body.count("module-menu-btn") == 1
        # Where it leads is there.
        assert client.get("/assistant", headers=HOST).status_code == 200
        assert 'id="setting-a-login"' in client.get("/help/self-hosting", headers=HOST).data.decode()
        assert crumb.count('class="module-group"') == 1 and 'data-module="private"' not in crumb and "module-lock" not in crumb
        assert "action-lock" not in body.split('<nav class="action-buttons"', 1)[1].split("</nav>", 1)[0]
        assert crumb.index('data-module="tasks"') < crumb.index('data-module="notes"')
        assert re.findall(r'class="action-label"[^>]*>(\w+)<', bar)[:3] == ["Wiki", "Tasks", "Notes"]

    def test_the_pills_are_current_in_private_and_quicknote_views(self, client, git_wiki_dir, users):
        login(client, "alice", "alice-pw")
        client.get("/private", headers=HOST)
        (git_wiki_dir / layout.own("alice", "diary.md")).write_text("# Diary\n")
        note = client.post("/api/notes", data={"title": "Idea"}, headers=HOST).get_json()["slug"]
        (git_wiki_dir / "plans.md").write_text("# Plans\n")
        for url, module in [("/page/spaces/~/alice/index", "private"), ("/page/spaces/~/alice/diary", "private"),
                            ("/notes", "notes"), (f"/page/{note}", "notes"),
                            ("/page/plans", "wiki"), ("/tasks", "tasks")]:
            body = client.get(url, headers=HOST).data.decode()
            assert f'<body data-module="{module}"' in body, url
            crumb, bar, top = self.parts(body)
            for part in (crumb, bar):
                current = re.findall(r'data-module="(\w+)"[^>]*aria-current="page"', part)
                assert current == [module], (url, current)


class TestSharedNewPage:
    """A link on a private page to a page that doesn't exist would make a shared
    page: the link is marked, and the editor it opens warns and says how to make
    it private."""

    @pytest.fixture()
    def alice(self, client, git_wiki_dir, users):
        (git_wiki_dir / layout.own("alice")).mkdir(parents=True)
        (git_wiki_dir / layout.own("alice", "diary.md")).write_text(
            "# Diary\n\n[[Garden]] [[garden#beds|Beds]] [[Plans]] [[spaces/~/alice/later]] [[spaces/~/bob/x]]\n")
        (git_wiki_dir / "plans.md").write_text("# Plans\n\n[[Garden]]\n")
        login(client, "alice", "alice-pw")
        return client

    def view(self, client, slug):
        return client.get(f"/page/{slug}", headers=HOST).data.decode()

    def test_a_link_to_a_new_shared_page_is_marked(self, alice):
        body = self.view(alice, layout.own("alice", "diary"))
        on = "&amp;on=spaces%2F~%2Falice%2Fdiary"                  # the page the link is on (Make it private)
        assert (f'<a href="/page/garden?from=private{on}" class="wikilink wikilink-missing wikilink-shared-new" '
                'title="Creates a shared page">Garden</a>') in body
        assert f'<a href="/page/garden?from=private{on}#beds" class="wikilink wikilink-missing wikilink-shared-new"' in body
        # an existing page, a new private page, another user's: nothing to warn of
        assert '<a href="/page/plans" class="wikilink">Plans</a>' in body
        assert 'href="/page/spaces/~/alice/later?on=spaces%2F~%2Falice%2Fdiary" class="wikilink wikilink-missing">' in body
        assert body.count("wikilink-shared-new") == 2

    def test_a_shared_page_marks_nothing(self, alice):
        assert "wikilink-shared-new" not in self.view(alice, "plans") and "from=private" not in self.view(alice, "plans")

    def test_without_users_nothing_is_marked(self, client, wiki_dir):
        (wiki_dir / layout.own("alice")).mkdir(parents=True)
        (wiki_dir / layout.own("alice", "diary.md")).write_text("# Diary\n\n[[Garden]]\n")
        assert "wikilink-shared-new" not in self.view(client, layout.own("alice", "diary"))

    def test_the_preview_marks_by_the_page_it_is_for(self, alice):
        def preview(query):
            return alice.post(f"/api/preview{query}", data="[[Garden]]", headers=HOST).data.decode()
        assert "wikilink-shared-new" in preview("?page=spaces/~/alice/diary")
        assert "wikilink-shared-new" not in preview("")
        assert "wikilink-shared-new" not in preview("?page=plans")
        assert "wikilink-shared-new" not in preview("?page=spaces/~/bob/x")   # not hers

    def test_the_missing_page_opens_its_editor_with_the_hint(self, alice):
        resp = alice.get("/page/garden?from=private", headers=HOST)
        assert resp.status_code == 302 and resp.headers["Location"] == "/edit/garden?from=private"
        assert alice.get("/page/garden", headers=HOST).headers["Location"] == "/edit/garden"
        assert alice.get("/page/garden?from=nonsense", headers=HOST).headers["Location"] == "/edit/garden"
        resp = alice.get("/page/garden?from=private&on=spaces/~/alice/diary", headers=HOST)
        assert resp.headers["Location"] == "/edit/garden?from=private&on=spaces%2F~%2Falice%2Fdiary"

    def test_make_it_private_points_the_link_there(self, alice, git_wiki_dir):
        """The editor of a new shared page, reached by a link on a private
        page, makes it in that folder with one click: the link is pointed
        at it (POST /link-new), and the editor opens for the private page."""
        git = lambda *a: subprocess.run(["git", *a], cwd=git_wiki_dir, capture_output=True, text=True, check=True,
                                        env=settings.GIT_ENV).stdout
        body = alice.get("/edit/garden?from=private&on=spaces/~/alice/diary", headers=HOST).data.decode()
        assert 'action="/link-new"' in body and 'name="on" value="spaces/~/alice/diary"' in body and "Make it private" in body
        assert "<code>spaces/~/alice/garden</code>" not in body          # nothing to do by hand
        # A page that isn't hers, a shared one, one that isn't there: the note only says how.
        for on in (layout.own("bob", "x"), "plans", layout.own("alice", "nope")):
            body = alice.get(f"/edit/garden?from=private&on={on}", headers=HOST).data.decode()
            assert 'action="/link-new"' not in body and "<code>spaces/~/alice/garden</code>" in body, on
        resp = alice.post("/link-new", data={"slug": "garden", "on": layout.own("alice", "diary")}, headers=HOST)
        assert resp.status_code == 303 and resp.headers["Location"] == "/edit/spaces/~/alice/garden"
        after = (git_wiki_dir / layout.own("alice", "diary.md")).read_text()
        assert "[[Garden]]" not in after and "[[garden#" not in after and after.count(layout.own("alice", "garden")) == 2, after
        assert "[[Plans]]" in after and not (git_wiki_dir / "garden.md").exists()
        assert layout.own("alice", "garden") in git("log", "-1", "--format=%s")
        assert "diary" not in git("status", "--porcelain")
        # Nothing to point: refused, nothing written.
        again = alice.post("/link-new", data={"slug": "garden", "on": layout.own("alice", "diary")}, headers=HOST)
        assert again.status_code == 400 and (git_wiki_dir / layout.own("alice", "diary.md")).read_text() == after

    def test_the_editor_warns_and_names_the_private_page(self, alice, git_wiki_dir):
        body = alice.get("/edit/garden?from=private", headers=HOST).data.decode()
        assert 'id="shared-new-banner"' in body and "<code>spaces/~/alice/garden</code>" in body
        assert "This new page is shared" in body
        for url in ("/edit/garden", "/edit/garden?from=other", "/edit/plans?from=private",   # no hint; a page that exists
                    "/edit/spaces/~/alice/garden?from=private"):                               # private already
            assert "shared-new-banner" not in alice.get(url, headers=HOST).data.decode(), url
        (git_wiki_dir / layout.own("alice", "garden.md")).write_text("# Mine\n")
        assert "shared-new-banner" not in alice.get("/edit/garden?from=private", headers=HOST).data.decode()

    def test_did_you_mean_offers_only_what_the_user_sees(self, alice, git_wiki_dir):
        """A missing link's editor offers pages of its name elsewhere (Did
        you mean): her private garden to her, from her diary and from the
        shared plans; to bob never, and he can't point a link at it."""
        (git_wiki_dir / layout.own("alice", "garden.md")).write_text("# Mine\n")
        for on in (layout.own("alice", "diary"), "plans"):
            body = alice.get(f"/edit/garden?on={on}", headers=HOST).data.decode()
            assert 'name="target" value="spaces/~/alice/garden"' in body, on
        login(alice, "bob", "bob-pw")
        bob = alice
        body = bob.get("/edit/garden?on=plans", headers=HOST).data.decode()
        assert "same-name-banner" not in body and layout.own("alice", "garden") not in body
        resp = bob.post("/relink", data={"slug": "garden", "on": "plans", "target": layout.own("alice", "garden")}, headers=HOST)
        nothing = bob.post("/relink", data={"slug": "garden", "on": "plans", "target": layout.own("alice", "nothing")}, headers=HOST)
        assert resp.status_code == nothing.status_code == 400 and resp.data == nothing.data.replace(b"nothing", b"garden")
        assert (git_wiki_dir / "plans.md").read_text() == "# Plans\n\n[[Garden]]\n"
        # Her page, by way of the link on it: not his to change.
        assert bob.post("/relink", data={"slug": "garden", "on": layout.own("alice", "diary"), "target": "garden"},
                        headers=HOST).status_code == 404

    def test_the_editor_does_not_warn_without_users(self, client, wiki_dir):
        assert "shared-new-banner" not in client.get("/edit/garden?from=private", headers=HOST).data.decode()

    def test_a_saved_shared_page_is_taken_back_asked_first(self, alice, git_wiki_dir):
        """Saved, the page is shared; who writes there takes it into their
        folder, asked first, also after someone else changed it."""
        alice.post("/api/save/garden", data={"content": "# Garden\n\nbeds\n"}, headers=HOST)
        resp = alice.post("/rename/garden", data={"new_name": layout.own("alice", "garden")}, headers=HOST)
        assert "rename_name=" in resp.headers["Location"]
        assert "bob" in alice.get(resp.headers["Location"], headers=HOST).get_data(as_text=True).split('rename-ask" role="alert">', 1)[1].split("<", 1)[0]
        assert (git_wiki_dir / "garden.md").exists() and not (git_wiki_dir / layout.own("alice", "garden.md")).exists()
        login(alice, "bob", "bob-pw")
        alice.post("/api/save/garden", data={"content": "# Garden\n\nbeds and bob's\n"}, headers=HOST)
        login(alice, "alice", "alice-pw")
        yes = move_yes(alice, "garden", layout.own("alice", "garden"))
        resp = alice.post("/rename/garden", data={"new_name": layout.own("alice", "garden"), "confirmed": yes}, headers=HOST)
        assert resp.headers["Location"] == "/page/spaces/~/alice/garden"
        assert not (git_wiki_dir / "garden.md").exists() and (git_wiki_dir / layout.own("alice", "garden.md")).exists()


class TestLinkToPrivateFromShared:
    """A shared page linking to the user's private page: marked for the author
    (others see plain text), so it is noticed."""

    @pytest.fixture()
    def alice(self, client, git_wiki_dir, users):
        (git_wiki_dir / layout.own("alice")).mkdir(parents=True)
        (git_wiki_dir / layout.own("alice", "diary.md")).write_text("# Diary\n\n[[spaces/~/alice/other]] [[plans]]\n")
        (git_wiki_dir / layout.own("alice", "other.md")).write_text("# Other\n")
        (git_wiki_dir / "plans.md").write_text("# Plans\n\n[[spaces/~/alice/diary]] [[index]]\n")
        login(client, "alice", "alice-pw")
        return client

    def view(self, client, slug):
        return client.get(f"/page/{slug}", headers=HOST).data.decode()

    def test_the_author_sees_the_mark(self, alice):
        body = self.view(alice, "plans")
        assert ('<a href="/page/spaces/~/alice/diary" class="wikilink wikilink-private" '
                'title="Links to a private page: others see plain text">spaces/~/alice/diary</a>') in body
        assert body.count("wikilink-private") == 1   # [[index]] is a shared page

    def test_private_pages_link_privately_without_a_mark(self, alice):
        assert "wikilink-private" not in self.view(alice, layout.own("alice", "diary"))

    def test_others_see_plain_text_and_no_mark(self, alice):
        alice.post("/logout", headers=HOST)
        login(alice, "bob", "bob-pw")
        body = self.view(alice, "plans")
        assert "wikilink-private" not in body and 'href="/page/spaces/~/alice/diary"' not in body

    def test_the_preview_marks_by_the_page_it_is_for(self, alice):
        def preview(query):
            return alice.post(f"/api/preview{query}", data="[[spaces/~/alice/diary]]", headers=HOST).data.decode()
        assert "wikilink-private" in preview("?page=plans")
        assert "wikilink-private" not in preview("?page=spaces/~/alice/other")
        assert "wikilink-private" not in preview("")

    def test_without_users_nothing_is_marked(self, client, wiki_dir):
        (wiki_dir / layout.own("alice")).mkdir(parents=True)
        (wiki_dir / layout.own("alice", "diary.md")).write_text("# Diary\n")
        (wiki_dir / "plans.md").write_text("# Plans\n\n[[spaces/~/alice/diary]]\n")
        assert "wikilink-private" not in client.get("/page/plans", headers=HOST).data.decode()


class TestLinkToPrivateFromShared:
    """A shared page linking to the user's private page: marked for the author
    (others see plain text), so it is noticed."""

    @pytest.fixture()
    def alice(self, client, git_wiki_dir, users):
        (git_wiki_dir / layout.own("alice")).mkdir(parents=True)
        (git_wiki_dir / layout.own("alice", "diary.md")).write_text("# Diary\n\n[[spaces/~/alice/other]] [[plans]]\n")
        (git_wiki_dir / layout.own("alice", "other.md")).write_text("# Other\n")
        (git_wiki_dir / "plans.md").write_text("# Plans\n\n[[spaces/~/alice/diary]] [[index]]\n")
        login(client, "alice", "alice-pw")
        return client

    def view(self, client, slug):
        return client.get(f"/page/{slug}", headers=HOST).data.decode()

    def test_the_author_sees_the_mark(self, alice):
        body = self.view(alice, "plans")
        assert ('<a href="/page/spaces/~/alice/diary" class="wikilink wikilink-private" '
                'title="Links to a private page: others see plain text">spaces/~/alice/diary</a>') in body
        assert body.count("wikilink-private") == 1   # [[index]] is a shared page

    def test_private_pages_link_privately_without_a_mark(self, alice):
        assert "wikilink-private" not in self.view(alice, layout.own("alice", "diary"))

    def test_others_see_plain_text_and_no_mark(self, alice):
        alice.post("/logout", headers=HOST)
        login(alice, "bob", "bob-pw")
        body = self.view(alice, "plans")
        assert "wikilink-private" not in body and 'href="/page/spaces/~/alice/diary"' not in body

    def test_the_preview_marks_by_the_page_it_is_for(self, alice):
        def preview(query):
            return alice.post(f"/api/preview{query}", data="[[spaces/~/alice/diary]]", headers=HOST).data.decode()
        assert "wikilink-private" in preview("?page=plans")
        assert "wikilink-private" not in preview("?page=spaces/~/alice/other")
        assert "wikilink-private" not in preview("")

    def test_without_users_nothing_is_marked(self, client, wiki_dir):
        (wiki_dir / layout.own("alice")).mkdir(parents=True)
        (wiki_dir / layout.own("alice", "diary.md")).write_text("# Diary\n")
        (wiki_dir / "plans.md").write_text("# Plans\n\n[[spaces/~/alice/diary]]\n")
        assert "wikilink-private" not in client.get("/page/plans", headers=HOST).data.decode()


class TestAuthors:

    def test_commits_are_by_whoever_made_the_change(self, client, git_wiki_dir, users):
        login(client, "alice", "alice-pw")
        client.post("/new", data={"slug": "plans"}, headers=HOST)
        client.post("/api/tasks", json={"title": "Call Sam"}, headers=HOST)
        client.post("/api/notes", data={"title": "Idea"}, headers=HOST)
        client.post("/api/upload", data={"file": (BytesIO(b"\x89PNG"), "a.png")},
                    content_type="multipart/form-data", headers=HOST)
        mcp(client, "alice-token", "write_page", slug="from-mcp", content="# From MCP\n")
        client.post("/logout", headers=HOST)
        login(client, "bob", "bob-pw")
        client.post("/rename/plans", data={"new_name": "plans-2026"}, headers=HOST)
        log = authors(git_wiki_dir)
        assert log[0] == ("bob", "Rename plans to plans-2026")
        by = {subject: author for author, subject in log[1:]}
        assert by["Create plans"] == "alice" and by["Upload a.png"] == "alice"
        assert by["Create task"] == "alice"
        assert [a for a, s in log if s.startswith("Create from-mcp")] == ["alice"]   # alice's token
        assert [a for a, s in log if s.endswith("_idea")] == ["alice"]               # the note
        assert log[-1][0] == "Zonewiki"                                                  # Zonewiki's start-up commit

    def test_without_users_zone_is_the_author(self, client, git_wiki_dir):
        client.post("/new", data={"slug": "plans"}, headers=HOST)
        assert authors(git_wiki_dir)[0] == ("Zonewiki", "Create plans")

    def test_history_names_the_author(self, client, git_wiki_dir, users):
        login(client, "alice", "alice-pw")
        client.post("/new", data={"slug": "plans"}, headers=HOST)
        body = client.get("/history/plans", headers=HOST).data.decode()
        assert '<span class="hist-by"> · alice</span>' in body
        client.post("/logout", headers=HOST)
        text = mcp(client, "alice-token", "history", slug="plans").get_json()["result"]["content"][0]["text"]
        assert "Create plans (by alice)" in text

    @staticmethod
    def shared_task(client, **fields):
        """A task in the shared list team (made when it isn't there): with
        users a task without a list is its maker's alone."""
        client.post("/tasks/new-list", data={"name": "team"}, headers=HOST)
        task = client.post("/api/tasks", json={"list": "team", **fields}, headers=HOST).get_json()
        assert task["private"] is False
        return task

    def test_comments_name_their_author(self, client, git_wiki_dir, users):
        login(client, "alice", "alice-pw")
        task = self.shared_task(client, title="Call Sam")
        resp = client.post(f"/api/tasks/{task['id']}/comments", json={"text": "Left a message"}, headers=HOST)
        [comment] = resp.get_json()["comments"]
        assert comment["by"] == "alice"
        resp = client.put(f"/api/tasks/{task['id']}/comments/{comment['id']}", json={"text": "Called"}, headers=HOST)
        assert resp.get_json()["comments"][0]["by"] == "alice"   # an edit keeps the author
        assert '"by": "alice"' in "".join(p.read_text() for p in (git_wiki_dir / layout.tasks()).rglob("tasks.json"))
        client.post("/logout", headers=HOST)
        text = mcp(client, "alice-token", "search_tasks", query="Sam").get_json()["result"]["content"][0]["text"]
        assert "(alice): Called" in text

    def test_task_history_names_who_did_what(self, client, git_wiki_dir, users):
        login(client, "alice", "alice-pw")
        task = self.shared_task(client, title="Water plants", due_date="2030-01-01",
                                recurrence={"type": "weekly", "interval": 1})
        client.put(f"/api/tasks/{task['id']}", json={"due_date": "2030-01-02"}, headers=HOST)
        client.post("/logout", headers=HOST)
        login(client, "bob", "bob-pw")
        done = client.put(f"/api/tasks/{task['id']}", json={"completed": True}, headers=HOST).get_json()
        events = [(e["event"], e.get("by")) for e in done["history"]]
        assert events == [("created", "alice"), ("due", "alice"), ("done", "bob")]
        [spawn] = [t for t in client.get("/api/tasks", headers=HOST).get_json() if t["spawned_from"] == task["id"]]
        assert spawn["history"][-1]["event"] == "repeat" and spawn["history"][-1]["by"] == "bob"
        # Undo puts a snapshot back: the authors stay.
        client.put(f"/api/tasks/{task['id']}", json={"completed": False, "history": done["history"][:2]}, headers=HOST)
        [back] = [t for t in client.get("/api/tasks", headers=HOST).get_json() if t["id"] == task["id"]]
        assert [e.get("by") for e in back["history"]][:2] == ["alice", "alice"]

    def test_nobody_writes_under_anothers_name(self, client, users):
        # The lists a client sends whole (an undo, a restore, an import) may
        # say anything: a name other than the sender's stays only on what
        # Zonewiki has seen under it (docs/spec/users.md, Who made a change).
        login(client, "bob", "bob-pw")
        forged_c = {"id": "c-forged", "at": "2026-01-02T10:00", "by": "alice", "text": "I approve"}
        forged_h = {"at": "2026-01-02T10:00", "event": "done", "by": "alice"}
        own_c = {"id": "c-own", "at": "2026-01-02T10:00", "by": "bob", "text": "Mine"}
        task = client.post("/api/tasks", json={"title": "Budget"}, headers=HOST).get_json()
        put = client.put(f"/api/tasks/{task['id']}", json={"comments": [forged_c, own_c], "history": [forged_h]},
                         headers=HOST).get_json()
        # The name goes: a new comment is the sender's (by no one it would be
        # everyone's to change), an entry Zonewiki never had is no entry.
        assert [(c["text"], c.get("by")) for c in put["comments"]] == [("I approve", "bob"), ("Mine", "bob")]
        assert [(e["event"], e.get("by")) for e in put["history"]] == [("created", "bob")]
        [batch] = client.post("/api/tasks/batch-update", json={"tasks": [{"id": task["id"], "history": [forged_h]}]},
                             headers=HOST).get_json()
        assert [(e["event"], e.get("by")) for e in batch["history"]] == [("created", "bob")]
        snap = {"id": "restored-1", "title": "Restored", "comments": [forged_c], "history": [forged_h]}
        [restored] = client.post("/api/tasks/restore", json={"tasks": [snap]}, headers=HOST).get_json()
        assert "by" not in restored["comments"][0] and "by" not in restored["history"][0]
        client.post("/api/tasks/import", json={"file": [{**snap, "id": "00000000-0000-4000-8000-000000000001"}]},
                    headers=HOST)
        imported = [t for t in client.get("/api/tasks", headers=HOST).get_json() if t["title"] == "Restored"]
        assert len(imported) == 2
        assert all("by" not in t["comments"][0] and "by" not in t["history"][0] for t in imported)

    def test_a_sent_history_doesnt_change_who_made_a_task(self, client, users, wiki_dir):
        """An undo sends a task's history back whole: one that drops its
        "created" entry, or adds one or an "assigned" in the sender's name,
        makes nobody else its maker (who may delete it, or move it to fewer
        people) and gives it to nobody."""
        login(client, "alice", "alice-pw")
        task = self.shared_task(client, title="Budget")
        client.post("/logout", headers=HOST)
        login(client, "bob", "bob-pw")
        forged = [{"at": "2026-01-01T09:00", "event": "created", "by": "bob"},
                  {"at": "2026-01-01T09:01", "event": "assigned", "by": "bob", "from": "", "to": "carol"}]
        for sent in ([], forged):
            put = client.put(f"/api/tasks/{task['id']}", json={"history": sent}, headers=HOST).get_json()
            assert [(e["event"], e.get("by")) for e in put["history"]] == [("created", "alice")], put["history"]
            [batch] = client.post("/api/tasks/batch-update", json={"tasks": [{"id": task["id"], "history": sent}]},
                                 headers=HOST).get_json()
            assert [(e["event"], e.get("by")) for e in batch["history"]] == [("created", "alice")]
        assert client.delete(f"/api/tasks/{task['id']}", headers=HOST).status_code == 403
        assert any(t["id"] == task["id"] for t in client.get("/api/tasks", headers=HOST).get_json())
        # An undo of bob's own change still puts the history back as it was.
        before = client.put(f"/api/tasks/{task['id']}", json={"due_date": "2030-01-02"}, headers=HOST).get_json()
        client.put(f"/api/tasks/{task['id']}", json={"due_date": "2030-01-03"}, headers=HOST)
        back = client.put(f"/api/tasks/{task['id']}", json={"due_date": "2030-01-02", "history": before["history"]},
                          headers=HOST).get_json()
        assert back["history"] == before["history"]

    def test_a_comment_sent_without_a_name_is_the_senders(self, client, users):
        """A whole-list write's new comment by no one would be everyone's to
        change: it is its sender's."""
        login(client, "bob", "bob-pw")
        task = self.shared_task(client, title="Budget")
        new = {"id": "c-new", "at": "2026-01-02T10:00", "text": "Nobody's"}
        put = client.put(f"/api/tasks/{task['id']}", json={"comments": [new]}, headers=HOST).get_json()
        assert put["comments"][0]["by"] == "bob"
        client.post("/logout", headers=HOST)
        login(client, "alice", "alice-pw")
        assert client.put(f"/api/tasks/{task['id']}/comments/c-new", json={"text": "Mine now"},
                          headers=HOST).status_code == 403

    def test_an_undo_keeps_the_names_zone_has_seen(self, client, users, monkeypatch):
        monkeypatch.setattr(settings, "USER_SETTINGS", {"bob": {"role": "admin"}})   # an owner of the main space (admins:owns) deletes anyone's comment
        login(client, "alice", "alice-pw")
        task = self.shared_task(client, title="Call Sam")
        task = client.post(f"/api/tasks/{task['id']}/comments", json={"text": "Left a message"}, headers=HOST).get_json()
        [comment] = task["comments"]
        client.post("/logout", headers=HOST)
        login(client, "bob", "bob-pw")
        # A comment's delete, undone with the whole list.
        client.delete(f"/api/tasks/{task['id']}/comments/{comment['id']}", headers=HOST)
        back = client.put(f"/api/tasks/{task['id']}", json={"comments": task["comments"]}, headers=HOST).get_json()
        assert [(c["text"], c["by"]) for c in back["comments"]] == [("Left a message", "alice")]
        # The task's delete, undone with its snapshot.
        client.delete(f"/api/tasks/{task['id']}", headers=HOST)
        [restored] = client.post("/api/tasks/restore", json={"tasks": [back]}, headers=HOST).get_json()
        assert restored["comments"][0]["by"] == "alice"
        assert [e["by"] for e in restored["history"]] == [e["by"] for e in back["history"]] == ["alice"]
        # Seen as alice's is that comment, not another under its name.
        other = {**comment, "id": "c-other"}
        put = client.put(f"/api/tasks/{task['id']}", json={"comments": [restored["comments"][0], other]}, headers=HOST)
        assert put.get_json()["comments"][1]["by"] == "bob"      # its sender's

    def test_a_comment_seen_as_someones_stays_on_its_task(self, client, users):
        """Zonewiki has seen alice's comment as hers: that comment, with its text,
        on its task. Sent to another task, or with other words, by a restore,
        an import or a whole-list write, it is not hers; nor is a task that
        comes back under a deleted task's id with other words."""
        login(client, "alice", "alice-pw")
        x = self.shared_task(client, title="Pick a caterer")
        x = client.post(f"/api/tasks/{x['id']}/comments", json={"text": "Fine by me"}, headers=HOST).get_json()
        [said] = x["comments"]
        gone = self.shared_task(client, title="Hire Sam")
        gone = client.post(f"/api/tasks/{gone['id']}/comments", json={"text": "Agreed"}, headers=HOST).get_json()
        assert client.delete(f"/api/tasks/{gone['id']}", headers=HOST).status_code == 204
        client.post("/logout", headers=HOST)
        login(client, "bob", "bob-pw")
        assert client.put(f"/api/tasks/{x['id']}", json={}, headers=HOST).status_code == 200   # Zonewiki reads X again
        forged = {**said, "text": "I approve the budget"}
        snap = {"title": "Budget", "list": "team", "comments": [forged]}
        [restored] = client.post("/api/tasks/restore", json={"tasks": [snap]}, headers=HOST).get_json()
        assert "by" not in restored["comments"][0]
        imported = client.post("/api/tasks/import", json={"file": [{**snap, "title": "Budget 2"}], "list": "team"},
                               headers=HOST).get_json()["ids"]
        [budget2] = [t for t in client.get("/api/tasks", headers=HOST).get_json() if t["id"] in imported]
        assert "by" not in budget2["comments"][0]
        # Word for word, but on another task: the sender's.
        y = self.shared_task(client, title="Sign the lease")
        put = client.put(f"/api/tasks/{y['id']}", json={"comments": [said]}, headers=HOST).get_json()
        assert put["comments"][0]["by"] == "bob"
        # The deleted task's id with other words: neither its comment nor its
        # history is alice's.
        other = {**gone, "title": "Fire Sam"}
        [back] = client.post("/api/tasks/restore", json={"tasks": [other]}, headers=HOST).get_json()
        assert "by" not in back["comments"][0] and all("by" not in e for e in back["history"]), back

    def test_an_admins_import_keeps_the_files_names(self, client, users, monkeypatch):
        # A wiki moved or a backup put back: the admin's to do.
        monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"role": "admin"}})
        login(client, "alice", "alice-pw")
        client.post("/api/tasks/import", json={"file": [{
            "id": "00000000-0000-4000-8000-000000000002", "title": "Moved",
            "comments": [{"id": "c1", "at": "2026-01-02T10:00", "by": "bob", "text": "hi"}]}]}, headers=HOST)
        [moved] = [t for t in client.get("/api/tasks", headers=HOST).get_json() if t["title"] == "Moved"]
        assert moved["comments"][0]["by"] == "bob"

    def test_without_users_comments_and_history_have_no_author(self, client, git_wiki_dir):
        task = client.post("/api/tasks", json={"title": "Call Sam"}, headers=HOST).get_json()
        client.post(f"/api/tasks/{task['id']}/comments", json={"text": "Left a message"}, headers=HOST)
        client.put(f"/api/tasks/{task['id']}", json={"due_date": "2030-01-02"}, headers=HOST)
        assert '"by"' not in (git_wiki_dir / layout.tasks() / "tasks.json").read_text()
        assert "hist-by" not in client.get("/history/index", headers=HOST).data.decode()


def git(wiki, *args):
    return subprocess.run(["git", *args], cwd=wiki, capture_output=True, text=True, check=True,
                          env=settings.GIT_ENV).stdout


class TestDrafts:
    """Several people on one page: the text someone auto-saved is
    committed in their name before another's write to the page, so it is
    in git under its author and not in the other's commit."""

    PAGE = "# Plans\n\nThe start.\n\n- [ ] Item\n"
    BOBS = "# Plans\n\nThe start.\n\n- [ ] Item\n\nBob's line.\n"

    @pytest.fixture()
    def bobs_draft(self, client, git_wiki_dir, users):
        """plans, committed; bob's auto-save on it, not committed; alice signed in."""
        (git_wiki_dir / "plans.md").write_text(self.PAGE)
        git(git_wiki_dir, "add", "-A")
        git(git_wiki_dir, "commit", "-q", "-m", "Plans")
        login(client, "bob", "bob-pw")
        assert client.post("/api/save/plans", data={"content": self.BOBS, "file_hash": content_hash(self.PAGE)},
                           headers=HOST).status_code == 200
        client.post("/logout", headers=HOST)
        login(client, "alice", "alice-pw")
        return git_wiki_dir

    def test_another_users_save_commits_the_draft_first(self, client, bobs_draft):
        alices = self.BOBS + "\nAlice's line.\n"
        assert client.post("/api/save/plans", data={"content": alices, "file_hash": content_hash(self.BOBS)},
                           headers=HOST).status_code == 200
        assert authors(bobs_draft)[0] == ("bob", "Save plans")
        assert git(bobs_draft, "show", "HEAD:plans.md") == self.BOBS
        client.post("/edit/plans", data={"content": alices, "file_hash": content_hash(alices)}, headers=HOST)
        assert authors(bobs_draft)[:2] == [("alice", "Update plans"), ("bob", "Save plans")]
        diff = git(bobs_draft, "show", "HEAD", "--format=")
        assert "+Alice's line." in diff and "+Bob's line." not in diff

    def test_done_by_another_user_doesnt_take_the_draft(self, client, bobs_draft):
        client.post("/edit/plans", data={"content": self.BOBS, "file_hash": content_hash(self.BOBS)}, headers=HOST)
        assert authors(bobs_draft)[0] == ("bob", "Save plans")
        assert git(bobs_draft, "status", "--porcelain") == ""

    def test_ones_own_drafts_stay_uncommitted(self, client, bobs_draft):
        client.post("/logout", headers=HOST)
        login(client, "bob", "bob-pw")
        more = self.BOBS + "More.\n"
        client.post("/api/save/plans", data={"content": more, "file_hash": content_hash(self.BOBS)}, headers=HOST)
        assert "Save plans" not in [s for a, s in authors(bobs_draft)]   # no commit per pause in typing
        client.post("/edit/plans", data={"content": more, "file_hash": content_hash(more)}, headers=HOST)
        assert authors(bobs_draft)[0] == ("bob", "Update plans")

    @pytest.mark.parametrize("write", ["checkbox", "delete", "rename", "commit-all", "commit-file", "mcp"])
    def test_other_writes_commit_the_draft_first(self, client, bobs_draft, write):
        """Bob's line goes into git in a commit of his, never in one of alice's."""
        if write == "checkbox":
            client.post("/api/toggle-checkbox/plans", data={"idx": "0"}, headers=HOST)
        elif write == "delete":
            client.post("/delete/plans", headers=HOST)
        elif write == "rename":
            client.post("/rename/plans", data={"new_name": "plans-2"}, headers=HOST)
        elif write == "commit-all":
            client.post("/api/commit-all", headers=HOST)
        elif write == "commit-file":
            client.post("/api/commit-file", json={"filepath": "plans.md"}, headers=HOST)
        else:
            mcp(client, "alice-token", "edit_page", slug="plans", old_string="The start.", new_string="The begin.")
        with_line = [author for author, diff in self.commits(bobs_draft) if "+Bob's line." in diff]
        assert with_line == ["bob"]

    @staticmethod
    def commits(wiki):
        """Each commit's author and diff, newest first."""
        shas = git(wiki, "log", "--format=%H").split()
        return [(git(wiki, "show", "-s", "--format=%an", sha).strip(), git(wiki, "show", "--format=", sha))
                for sha in shas]

    @pytest.mark.parametrize("write", ["rename a page it links to", "append a note to it"])
    def test_writes_that_change_it_on_the_way_commit_the_draft_first(self, client, bobs_draft, write):
        """A rename re-points links on bob's page, an append adds to it:
        his draft goes into git in his name first, not in alice's commit."""
        (bobs_draft / "golf.md").write_text("# Golf\n")
        git(bobs_draft, "add", "golf.md")
        git(bobs_draft, "commit", "-q", "-m", "Golf")
        (bobs_draft / "plans.md").write_text(self.BOBS + "\nSee [[golf]].\n")   # still bob's draft
        if write.startswith("rename"):
            client.post("/rename/golf", data={"new_name": "golfing"}, headers=HOST)
        else:
            note = client.post("/api/notes", data={"title": "Idea"}, headers=HOST).get_json()["slug"]
            client.post(f"/append/{note}", data={"page": "plans", "heading": "Idea"}, headers=HOST)
        with_line = [author for author, diff in self.commits(bobs_draft) if "+Bob's line." in diff]
        assert with_line == ["bob"]

    def test_a_merge_names_whose_change_it_met(self, client, git_wiki_dir, users):
        """alice's save from the page as it was meets bob's draft: merged,
        named, and his draft committed as his first."""
        (git_wiki_dir / "plans.md").write_text(self.PAGE)
        login(client, "alice", "alice-pw")
        client.get("/edit/plans", headers=HOST)
        client.post("/logout", headers=HOST)
        login(client, "bob", "bob-pw")
        client.post("/api/save/plans", data={"content": self.BOBS, "file_hash": content_hash(self.PAGE)}, headers=HOST)
        client.post("/logout", headers=HOST)
        login(client, "alice", "alice-pw")
        resp = client.post("/api/save/plans", data={"content": self.PAGE.replace("The start.", "The begin."),
                                                    "file_hash": content_hash(self.PAGE), "merge": "1"}, headers=HOST)
        assert resp.get_json()["by"] == "bob" and "Bob's line." in resp.get_json()["content"]
        assert authors(git_wiki_dir)[0] == ("bob", "Save plans")

    def test_without_users_nothing_changes(self, client, git_wiki_dir):
        (git_wiki_dir / "plans.md").write_text(self.PAGE)
        client.post("/api/save/plans", data={"content": self.BOBS, "file_hash": content_hash(self.PAGE)},
                    headers=HOST)
        client.post("/api/save/plans", data={"content": self.BOBS + "x\n", "file_hash": content_hash(self.BOBS)},
                    headers=HOST)
        assert "Save plans" not in [s for a, s in authors(git_wiki_dir)]
