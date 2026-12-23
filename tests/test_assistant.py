"""Connect an assistant (/assistant, docs/spec/mcp.md): whoever is signed
in makes and revokes their MCP token in the browser, as zonewiki user token
NAME does on the host."""

import hashlib
import io
import re

import pytest

from tests import layout
from tests import settings
from tests.conftest import HOST, write_page

USERS = {"alice": ("alice-pw", "alice-token"), "bob": ("bob-pw", ""), "carol": ("carol-pw", "")}
TOKEN = re.compile(r'id="assistant-token">([0-9a-f]{64})<')


@pytest.fixture()
def users(monkeypatch):
    monkeypatch.setattr(settings, "USERS", dict(USERS))
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"role": "admin"}, "carol": {"role": "viewer"}})


def login(client, name):
    client.post("/logout", headers=HOST)
    resp = client.post("/login", data={"username": name, "password": USERS[name][0]}, headers=HOST)
    assert resp.status_code == 302
    return client


@pytest.fixture()
def bob(client, users):
    return login(client, "bob")


def config(wiki):
    return (wiki / ".zone" / "config").read_text()


def section(wiki, name):
    """The lines of a user's section in the settings file."""
    m = re.search(rf"^\[user {name}\]\n(.*?)(?=^\[|\Z)", config(wiki), re.M | re.S)
    return m.group(1) if m else None


def kept(token):
    return "mcp-token = sha256:" + hashlib.sha256(token.encode()).hexdigest()


def make(client, password=None):
    """POST /assistant/token: the response and the token it shows (None: none)."""
    resp = client.post("/assistant/token", data={} if password is None else {"password": password}, headers=HOST)
    m = TOKEN.search(resp.data.decode())
    return resp, m.group(1) if m else None


def mcp(client, token, tool=None, **args):
    """A call of /mcp with token: the status, and a tool's text."""
    message = {"jsonrpc": "2.0", "id": 1, "method": "tools/list"}
    if tool:
        message = {"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": tool, "arguments": args}}
    resp = client.post("/mcp", headers={**HOST, "Authorization": f"Bearer {token}"}, json=message)
    text = ""
    if tool and resp.status_code == 200:
        text = "".join(c["text"] for c in resp.get_json()["result"]["content"])
    return resp.status_code, text


def states(body):
    """What the page says of the user's two tokens, the full one first."""
    return re.findall(r'<span class="assistant-state[^"]*">(\w+)</span>', body)


class TestWithUsers:

    def test_the_menu_offers_it_and_the_page_says_where_to_connect(self, bob):
        assert '<a href="/assistant" role="menuitem"' in bob.get("/page/main/index", headers=HOST).data.decode()
        resp = bob.get("/assistant", headers=HOST)
        body = resp.data.decode()
        assert resp.status_code == 200 and "<h1>Connect an assistant</h1>" in body
        assert "as you, <strong>bob</strong>" in body and "<code>http://localhost:5000/mcp</code>" in body
        assert states(body) == ["None", "None"] and "Revoke" not in body and not TOKEN.search(body)
        assert 'class="breadcrumb"' in body   # the top row, as on every view
        assert not re.search(r'class="module-link"[^>]*aria-current', body)   # in no module

    def test_a_user_makes_their_token(self, bob, wiki_dir):
        resp, token = make(bob, "bob-pw")
        assert resp.status_code == 200 and token
        assert resp.headers["Cache-Control"] == "no-store"
        body = resp.data.decode()
        assert f'claude mcp add --transport http zone http://localhost:5000/mcp --header "Authorization: Bearer {token}"' in body
        # Each line to copy comes with a Copy button, hidden until a script shows it.
        lines = re.findall(r'<div class="copy-line"[^>]*><code[^>]*>([^<]*)</code>(<button type="button" class="btn btn-sm copy-btn" hidden>)?', body)
        assert [text for text, _ in lines][:2] == ["http://localhost:5000/mcp", token] and all(button for _, button in lines)
        # Kept as its hash, in bob's section; the assistant acts as bob.
        assert kept(token) in section(wiki_dir, "bob") and token not in config(wiki_dir)
        status, text = mcp(bob, token, "write_page", note=True, slug="main/From the assistant", content="Hello\n")
        assert status == 200 and list((wiki_dir / layout.own("bob")).glob("*from-the-assistant*")), text
        # Shown once: the page says there is one, and how to end it.
        body = bob.get("/assistant", headers=HOST).data.decode()
        assert states(body) == ["Set", "None"] and token not in body and "A new token replaces it: the old one stops working." in body and "Revoke the token" in body
        assert "Make a new token" in body

    def test_making_one_takes_the_password(self, bob, wiki_dir):
        before = config(wiki_dir)
        for password in ("wrong", "", None, "alice-pw"):
            resp, token = make(bob, password)
            assert resp.status_code == 403 and token is None
            assert "Incorrect password: no token was made." in resp.data.decode()
        assert config(wiki_dir) == before

    def test_wrong_passwords_are_throttled_as_at_the_login(self, bob, wiki_dir):
        for _ in range(5):
            assert make(bob, "wrong")[0].status_code == 403
        resp, token = make(bob, "bob-pw")   # even the right one must wait
        assert resp.status_code == 429 and token is None and "Try again in" in resp.data.decode()
        assert "mcp-token" not in section(wiki_dir, "bob")

    def test_a_new_token_replaces_the_old_one(self, client, users, wiki_dir):
        alice = login(client, "alice")
        assert mcp(alice, "alice-token")[0] == 200
        _, token = make(alice, "alice-pw")
        assert mcp(alice, "alice-token")[0] == 401 and mcp(alice, token)[0] == 200
        assert section(wiki_dir, "alice").count("mcp-token") == 1

    def test_revoking_ends_it_and_leaves_the_others(self, bob, wiki_dir):
        _, token = make(bob, "bob-pw")
        alices = section(wiki_dir, "alice")
        resp = bob.post("/assistant/revoke", headers=HOST)
        assert resp.status_code == 303 and resp.headers["Location"] == "/assistant?done=revoke"
        body = bob.get(resp.headers["Location"], headers=HOST).data.decode()
        assert "Revoked the token" in body and states(body) == ["None", "None"]
        assert "mcp-token" not in section(wiki_dir, "bob") and section(wiki_dir, "alice") == alices
        assert mcp(bob, token)[0] == 401 and mcp(bob, "alice-token")[0] == 200

    def test_the_page_says_revoked_only_when_it_is(self, bob):
        make(bob, "bob-pw")
        assert "Revoked the token" not in bob.get("/assistant?done=revoke", headers=HOST).data.decode()

    def test_a_viewer_makes_one_and_their_assistant_only_reads(self, client, users, wiki_dir):
        carol = login(client, "carol")
        assert "You are a viewer" in carol.get("/assistant", headers=HOST).data.decode()
        resp, token = make(carol, "carol-pw")
        assert resp.status_code == 200 and kept(token) in section(wiki_dir, "carol")
        assert mcp(carol, token, "read_page", slug="main/index")[0] == 200
        _, text = mcp(carol, token, "write_page", slug="main/carols", content="Hers\n")
        assert "you are a viewer" in text and not (wiki_dir / "carols.md").exists()
        assert carol.post("/assistant/revoke", headers=HOST).status_code == 303
        assert "mcp-token" not in section(wiki_dir, "carol")

    def test_it_is_only_ones_own(self, client, users, wiki_dir):
        """No field names a user: a name sent along changes nothing of theirs."""
        bob = login(client, "bob")
        alices = section(wiki_dir, "alice")
        resp = bob.post("/assistant/token", data={"password": "bob-pw", "username": "alice", "name": "alice"}, headers=HOST)
        assert resp.status_code == 200 and section(wiki_dir, "alice") == alices
        assert "mcp-token" in section(wiki_dir, "bob")

    def test_signed_out_it_asks_to_sign_in(self, client, users, wiki_dir):
        resp = client.get("/assistant", headers=HOST)
        assert resp.status_code == 302 and resp.headers["Location"].startswith("/login")
        before = config(wiki_dir)
        for path in ("/assistant/token", "/assistant/revoke"):
            assert client.post(path, data={"password": "alice-pw"}, headers=HOST).status_code in (302, 401)
        assert config(wiki_dir) == before

    def test_another_sites_post_is_refused(self, bob, wiki_dir):
        evil = {**HOST, "Origin": "https://evil.example"}
        assert bob.post("/assistant/token", data={"password": "bob-pw"}, headers=evil).status_code == 403
        make(bob, "bob-pw")
        assert bob.post("/assistant/revoke", headers=evil).status_code == 403
        assert "mcp-token" in section(wiki_dir, "bob")


class TestThePage:

    def test_the_address_is_the_base_urls(self, client, monkeypatch):
        monkeypatch.setattr(settings, "BASE_URL", "https://wiki.example.org")
        assert "<code>https://wiki.example.org/mcp</code>" in client.get("/assistant", headers=HOST).data.decode()

    def test_the_help_dialog_links_to_it(self, client):
        assert '<a href="/assistant">Connect an AI assistant</a>' in client.get("/page/main/index", headers=HOST).data.decode()


class TestASharedAccount:
    """An account several people sign in to (shared = yes): none of them
    makes or revokes its token, which would end the others' assistants."""

    @pytest.fixture()
    def demo(self, client, monkeypatch):
        monkeypatch.setattr(settings, "USERS", {**USERS, "demo": ("demo-pw", "demo-token")})
        monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"role": "admin"}, "demo": {"shared": "yes"}})
        client.post("/logout", headers=HOST)
        assert client.post("/login", data={"username": "demo", "password": "demo-pw"}, headers=HOST).status_code == 302
        return client

    def test_the_page_offers_no_token_form(self, demo):
        body = demo.get("/assistant", headers=HOST).data.decode()
        assert "<h1>Connect an assistant</h1>" in body and states(body) == ["Set", "None"] and "A new token" not in body
        assert 'action="/assistant/token"' not in body and 'action="/assistant/revoke"' not in body
        assert "its token is set by whoever runs this wiki, not here" in body

    def test_no_token_is_made_even_with_the_password(self, demo, wiki_dir):
        before = section(wiki_dir, "demo")
        resp, token = make(demo, "demo-pw")
        assert resp.status_code == 403 and token is None
        assert "demo is an account several people sign in to: its token is set by whoever runs this wiki" in resp.data.decode()
        assert section(wiki_dir, "demo") == before
        assert mcp(demo, "demo-token")[0] == 200       # the one from the host goes on

    def test_the_token_is_not_revoked(self, demo, wiki_dir):
        resp = demo.post("/assistant/revoke", headers=HOST)
        assert resp.status_code == 403
        assert kept("demo-token") in section(wiki_dir, "demo")
        assert mcp(demo, "demo-token")[0] == 200

    def test_a_wrong_password_is_not_counted(self, demo):
        for _ in range(12):
            assert make(demo, "wrong")[0].status_code == 403
        demo.post("/logout", headers=HOST)
        assert demo.post("/login", data={"username": "demo", "password": "demo-pw"}, headers=HOST).status_code == 302


def kept_read(token):
    return "mcp-read-token = sha256:" + hashlib.sha256(token.encode()).hexdigest()


def make_read(client, password=None):
    """POST /assistant/token with kind=read: the response and the token it shows."""
    data = {"kind": "read", **({} if password is None else {"password": password})}
    resp = client.post("/assistant/token", data=data, headers=HOST)
    m = TOKEN.search(resp.data.decode())
    return resp, m.group(1) if m else None


def tools(client, token):
    resp = client.post("/mcp", headers={**HOST, "Authorization": f"Bearer {token}"},
                       json={"jsonrpc": "2.0", "id": 1, "method": "tools/list"})
    return [t["name"] for t in resp.get_json()["result"]["tools"]]


class TestATokenThatOnlyReads:
    """A second token beside the user's (mcp-read-token): an assistant with
    it reads as its user and changes nothing."""

    def test_the_page_offers_it_beside_the_token(self, bob):
        body = bob.get("/assistant", headers=HOST).data.decode()
        assert "<h2>A token that only reads</h2>" in body and states(body) == ["None", "None"]
        assert "Make a read-only token" in body and '<input type="hidden" name="kind" value="read">' in body

    def test_it_reads_as_its_user_and_changes_nothing(self, bob, wiki_dir):
        write_page(wiki_dir, layout.page(layout.own("bob"), "diary"), "Bob's own\n")
        resp, token = make_read(bob, "bob-pw")
        assert resp.status_code == 200 and token and "Your new token that only reads" in resp.data.decode()
        assert kept_read(token) in section(wiki_dir, "bob") and "mcp-token" not in section(wiki_dir, "bob")
        # It sees what bob sees, his private pages too, and is offered no writing tool.
        status, text = mcp(bob, token, "read_page", slug=layout.own("bob", "diary"))
        assert status == 200 and "Bob's own" in text
        names = tools(bob, token)
        assert "search_wiki" in names and "write_page" not in names and "create_task" not in names
        # A writing tool called all the same is refused, and nothing is written.
        _, text = mcp(bob, token, "write_page", slug="main/from-the-reader", content="No\n")
        assert "This connection only reads" in text and not (wiki_dir / layout.MAIN / "from-the-reader.md").exists()
        _, text = mcp(bob, token, "create_task", title="No")
        assert "This connection only reads" in text
        # An upload with it is refused too.
        resp = bob.post("/api/upload", data={"file": (io.BytesIO(b"x"), "x.txt"), "page": "main/index"},
                        headers={**HOST, "Authorization": f"Bearer {token}"})
        assert resp.status_code == 403
        body = bob.get("/assistant", headers=HOST).data.decode()
        assert states(body) == ["None", "Set"] and token not in body and "Revoke the read-only token" in body

    def test_the_two_tokens_are_apart(self, bob, wiki_dir):
        _, full = make(bob, "bob-pw")
        _, read = make_read(bob, "bob-pw")
        assert full != read and kept(full) in section(wiki_dir, "bob") and kept_read(read) in section(wiki_dir, "bob")
        assert "write_page" in tools(bob, full) and "write_page" not in tools(bob, read)
        # A new one of either kind replaces only its own.
        _, read2 = make_read(bob, "bob-pw")
        assert mcp(bob, read)[0] == 401 and mcp(bob, read2)[0] == 200 and mcp(bob, full)[0] == 200
        # Revoking the one leaves the other.
        resp = bob.post("/assistant/revoke", data={"kind": "read"}, headers=HOST)
        assert resp.status_code == 303 and resp.headers["Location"].endswith("/assistant?done=revoke-read")
        assert "Revoked the token that only reads" in bob.get("/assistant?done=revoke-read", headers=HOST).data.decode()
        assert mcp(bob, read2)[0] == 401 and mcp(bob, full)[0] == 200
        assert "mcp-read-token" not in section(wiki_dir, "bob") and kept(full) in section(wiki_dir, "bob")
        _, read3 = make_read(bob, "bob-pw")
        assert bob.post("/assistant/revoke", headers=HOST).status_code == 303
        assert mcp(bob, full)[0] == 401 and mcp(bob, read3)[0] == 200

    def test_making_one_takes_the_password(self, bob, wiki_dir):
        before = config(wiki_dir)
        for password in ("wrong", None):
            resp, token = make_read(bob, password)
            assert resp.status_code == 403 and token is None
            body = resp.data.decode()       # its form comes back open, the other token's doesn't
            assert re.findall(r'<details class="group-manage[^>]*?( open)?>', body) == ["", " open"]
        assert config(wiki_dir) == before

    def test_a_shared_account_makes_none(self, client, monkeypatch, wiki_dir):
        monkeypatch.setattr(settings, "USERS", {**USERS, "demo": ("demo-pw", "")})
        monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"role": "admin"}, "demo": {"shared": "yes"}})
        client.post("/logout", headers=HOST)
        assert client.post("/login", data={"username": "demo", "password": "demo-pw"}, headers=HOST).status_code == 302
        resp, token = make_read(client, "demo-pw")
        assert resp.status_code == 403 and token is None and "mcp-read-token" not in section(wiki_dir, "demo")
        assert client.post("/assistant/revoke", data={"kind": "read"}, headers=HOST).status_code == 403
