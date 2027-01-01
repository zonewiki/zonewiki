"""/guide-proposals: a change of a guide an assistant proposed over MCP is
shown whole, and confirmed or dismissed in the browser by who writes the
guide. What may be confirmed is decided and tested in
go/internal/pages/guideproposals_test.go."""

import html
import json
import re
import subprocess

import pytest

from tests import layout, settings
from tests.conftest import HOST
from tests.test_spaces_own import write_space

GUIDE = "main/wiki-guide"
FIRST = "# Guide\n\nWrite plumbly.\n\nKeep it short.\n"
WAITS = "An assistant proposed a change of this guide"
ACTS = ["confirm", "dismiss"]


@pytest.fixture()
def wiki(git_wiki_dir, monkeypatch):
    """alice, an admin, with her assistant's token, and bob, who is none."""
    monkeypatch.setattr(settings, "MCP_TOKEN", "")
    monkeypatch.setattr(settings, "USERS", {"alice": ("alice-pw", "alice-token"), "bob": ("bob-pw", "bob-token")})
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"role": "admin"}})
    (git_wiki_dir / f"{GUIDE}.md").write_text(FIRST)
    git(git_wiki_dir, "add", "-A")
    git(git_wiki_dir, "commit", "-qm", "Write the guide")
    return git_wiki_dir


@pytest.fixture()
def client(wiki, client):
    sign_in(client, "alice")
    return client


def git(wiki, *args):
    return subprocess.run(["git", *args], cwd=wiki / layout.MAIN, capture_output=True, text=True, check=True,
                          env=settings.GIT_ENV).stdout


def sign_in(client, name):
    client.post("/logout", headers=HOST)
    assert client.post("/login", data={"username": name, "password": f"{name}-pw"}, headers=HOST).status_code == 302


def propose(client, tool="edit_page", slug=GUIDE, who="alice", **args):
    """An assistant of alice's, or of who's, changes the guide: kept as a proposal."""
    def call(name, **args):
        resp = client.post("/mcp", headers={**HOST, "Authorization": f"Bearer {who}-token"}, json={
            "jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": name, "arguments": args}})
        return resp.get_json()["result"]["content"][0]["text"]
    told = re.findall(r"[a-z]+/[\w/-]+:[0-9a-f]{8}", call("read_guides", slug=slug.rpartition("/")[0] + "/x"))
    said = call(tool, slug=slug, guides=told, **args)
    assert "NOTHING IS CHANGED YET" in said, said


def page(client, path="/guide-proposals", status=200):
    resp = client.get(path, headers=HOST)
    assert resp.status_code == status, resp.data
    return resp.get_data(as_text=True)


def lines(body):
    """The change as the page shows it: each line's class and its text, a
    character that doesn't show as its code in ⟨⟩."""
    shown = re.search(r'<pre class="diff-view diff-whole">(.*?)</pre>', body, re.S).group(1)
    shown = re.sub(r'<b class="unseen">(.*?)</b>', r"⟨\1⟩", shown)
    return [(c, html.unescape(t)) for c, t in re.findall(r'<span class="diff-(\w+)">(.*?)</span>', shown, re.S)]


def answer(client, act, follow=True, **form):
    """Confirm or Dismiss; the id is that of the one that waits, unless given."""
    form = form or {"id": re.search(r'name="id" value="([^"]+)"', page(client)).group(1)}
    resp = client.post(f"/guide-proposals/{act}", data=form, headers=HOST)
    if not follow:
        return resp
    assert resp.status_code == 303, resp.data
    return page(client, resp.headers["Location"])


def test_a_proposed_change_is_shown_whole_and_confirmed(client, wiki):
    head = git(wiki, "rev-parse", "HEAD")
    assert WAITS not in page(client, f"/page/{GUIDE}") and "No change of a guide waits." in page(client)
    propose(client, old_string="plumbly", new_string="plainly", summary="Say <i>plainly</i>", source="a [[talk]]")
    for path in (f"/page/{GUIDE}", f"/edit/{GUIDE}"):
        body = page(client, path)
        assert WAITS in body and 'href="/guide-proposals"' in body, path
    assert WAITS not in page(client, "/page/main/index")
    body = page(client)
    assert lines(body) == [("ctx", " # Guide"), ("ctx", " "), ("del", "-Write plumbly."), ("add", "+Write plainly."),
                           ("ctx", " "), ("ctx", " Keep it short.")]
    assert "an assistant of <strong>alice</strong>" in body and "confirmed by an admin of this wiki" in body
    assert re.search(r"<li>\d{4}-\d\d-\d\d \d\d:\d\d, through MCP token: Say &lt;i&gt;plainly&lt;/i&gt; \(source: a \[\[talk\]\]\)</li>", body)
    assert (wiki / f"{GUIDE}.md").read_text() == FIRST and git(wiki, "rev-parse", "HEAD") == head, "looking writes nothing"

    body = answer(client, "confirm")
    assert "Confirmed: the change is in the guide now." in body and f'href="/page/{GUIDE}"' in body
    assert "No change of a guide waits." in body
    assert (wiki / f"{GUIDE}.md").read_text() == FIRST.replace("plumbly", "plainly")
    assert git(wiki, "rev-parse", "HEAD~1") == head
    said = git(wiki, "log", "-1", "--format=%an %B")
    assert said.startswith("alice ") and "alice" in said[6:] and "plainly" in said and "Assistant:" not in said
    assert WAITS not in page(client, f"/page/{GUIDE}")


def test_what_doesnt_show_is_marked_and_html_stays_text(client, wiki):
    (wiki / f"{GUIDE}.md").write_text(FIRST.rstrip("\n"))
    propose(client, "write_page", overwrite=True, summary="Tidy\u200b <b>up</b>",
            content='# Guide\n\nWrite\u202e pl\u200bumbly.\u2028\n<script>alert("x")</script>\n</pre>**bold** [[index]] U+200B')
    body = page(client)
    assert lines(body) == [("ctx", " # Guide"), ("ctx", " "), ("del", "-Write plumbly."), ("del", "-"), ("del", "-Keep it short.⟨no line break at the end⟩"),
                           ("add", "+Write⟨U+202E⟩ pl⟨U+200B⟩umbly.⟨U+2028⟩"), ("add", '+<script>alert("x")</script>'),
                           ("add", "+</pre>**bold** [[index]] U+200B")]
    assert "\u202e" not in body and "\u200b" not in body and "<script>alert" not in body and "&lt;b&gt;up&lt;/b&gt;" in body


def test_dismissed_the_guide_stays(client, wiki):
    propose(client, old_string="plumbly", new_string="ill")
    head = git(wiki, "rev-parse", "HEAD")
    assert "Dismissed: the change no longer waits" in answer(client, "dismiss")
    assert (wiki / f"{GUIDE}.md").read_text() == FIRST and git(wiki, "rev-parse", "HEAD") == head


@pytest.mark.parametrize("now, says", [
    (FIRST + "By hand.\n", f"{GUIDE} was changed since this change of it was proposed"),
    (FIRST.replace("plumbly", "ill"), f"{GUIDE} already reads as this change proposes"),
])
def test_what_cant_be_confirmed_is_only_dismissed(client, wiki, now, says):
    propose(client, old_string="plumbly", new_string="ill")
    shown = re.search(r'name="id" value="([^"]+)"', page(client)).group(1)
    (wiki / f"{GUIDE}.md").write_text(now)
    body = page(client)
    assert says in body and 'action="/guide-proposals/confirm"' not in body and 'action="/guide-proposals/dismiss"' in body
    if "already" in says:
        assert "diff-view" not in body
        assert "The guide read so already" in answer(client, "confirm", id=shown)
    else:
        assert ("del", "-By hand.") in lines(body), "against the page as it is now"
        resp = answer(client, "confirm", follow=False, id=shown)
        assert resp.status_code == 409 and says in resp.get_data(as_text=True) and 'role="alert"' in resp.get_data(as_text=True)
        assert shown in page(client), "it still waits"
        answer(client, "dismiss")
    assert (wiki / f"{GUIDE}.md").read_text() == now
    assert "No change of a guide waits." in page(client)


def test_a_newer_change_isnt_confirmed_by_the_one_shown(client, wiki):
    propose(client, old_string="plumbly", new_string="ill")
    shown = re.search(r'name="id" value="([^"]+)"', page(client)).group(1)
    propose(client, old_string="short", new_string="long")
    for act in ACTS:
        resp = answer(client, act, follow=False, id=shown)
        assert resp.status_code == 404 and "replaced by a newer one" in resp.get_data(as_text=True), act
    assert ("add", "+Keep it long.") in lines(page(client)) and (wiki / f"{GUIDE}.md").read_text() == FIRST


@pytest.mark.parametrize("deleted", [False, True])
def test_a_guide_that_isnt_there_is_made(client, wiki, deleted):
    """Said on the page's editor, and where it was deleted."""
    (wiki / f"{GUIDE}.md").unlink()
    slug = GUIDE if deleted else "main/AGENTS"
    git(wiki, "commit", "-qam", "Delete the guide")
    propose(client, "write_page", slug=slug, content="# New guide\n")
    assert WAITS in page(client, f"/page/{slug}" if deleted else f"/edit/{slug}")
    body = page(client)
    assert "It makes a new page." in body and lines(body) == [("add", "+# New guide")]
    answer(client, "confirm")
    made = [p for p in (wiki / "main").glob("*.md") if p.stem.lower() == slug.split("/")[1].lower()]
    assert [p.read_text() for p in made] == ["# New guide\n"]


def test_one_that_cant_be_read_is_said_and_dismissed(client, wiki):
    propose(client, old_string="plumbly", new_string="ill")
    kept = wiki / ".zone/guide-proposals/alice" / f"{GUIDE}.json"
    kept.write_text("{")
    body = page(client)
    assert "can&#39;t be read" in body or "can't be read" in body
    assert "No change of a guide waits." not in body and "/confirm" not in body
    assert WAITS in page(client, f"/page/{GUIDE}")
    assert "Dismissed" in answer(client, "dismiss", who="alice", page=GUIDE)
    assert not kept.exists()


def test_proposals_that_cant_be_listed_are_no_empty_page(client, wiki):
    (wiki / ".zone/guide-proposals").write_text("")
    assert "Whether changes of guides wait can't be told." in page(client, status=500)
    assert "Whether a proposed change of this guide waits couldn't be read" in page(client, f"/page/{GUIDE}")
    sign_in(client, "bob")
    page(client, status=404)
    for act in ACTS:
        assert answer(client, act, follow=False, id="none", who="alice", page=GUIDE).status_code == 404, act


@pytest.mark.parametrize("who", ["bob", "alice sharing", "nobody", "a token"])
def test_who_may_not_confirm_finds_nothing(client, wiki, who):
    propose(client, old_string="plumbly", new_string="ill")
    shown = re.search(r'name="id" value="([^"]+)"', page(client)).group(1)
    headers, form = dict(HOST), {"id": shown, "who": "alice", "page": GUIDE}
    if who == "bob":
        sign_in(client, "bob")
    elif who == "alice sharing":
        client.set_cookie("zone-sharing", "1")
    else:
        client.post("/logout", headers=HOST)
        if who == "a token":
            headers["Authorization"] = "Bearer alice-token"

    def asked():
        told = [client.get("/guide-proposals", query_string={"done": "confirmed", "page": GUIDE}, headers=headers)]
        told += [client.post(f"/guide-proposals/{act}", data=form, headers=headers) for act in ACTS]
        return [(r.status_code, r.headers.get("Location"), r.data) for r in told]
    waiting = asked()
    if who in ("bob", "alice sharing"):
        assert {code for code, _, _ in waiting} == {404}
        assert WAITS not in page(client, f"/page/{GUIDE}")
    else:   # no one signed in: sent to sign in, as from any route, whatever waits
        assert {(code, to.partition("?")[0]) for code, to, _ in waiting} == {(302, "/login")}
    kept = wiki / ".zone/guide-proposals/alice" / f"{GUIDE}.json"
    assert kept.exists() and (wiki / f"{GUIDE}.md").read_text() == FIRST
    kept.unlink()
    assert asked() == waiting, "as where none waits"


def test_a_spaces_guide_is_its_owners_to_confirm(client, wiki):
    """bob owns garden and is no admin; alice, an admin, isn't in it."""
    guide = "garden/beds/AGENTS"
    write_space(wiki, "garden", "title = Garden beds\nmembers = bob:owns\n")
    (wiki / "garden/beds").mkdir(parents=True, exist_ok=True)
    (wiki / f"{guide}.md").write_text("# Beds\n\nWrite plumbly.\n")
    sign_in(client, "bob")
    assert "No change of a guide waits." in page(client)
    propose(client, slug=guide, who="bob", old_string="plumbly", new_string="plainly")
    assert WAITS in page(client, f"/page/{guide}")
    body = page(client)
    assert ("add", "+Write plainly.") in lines(body) and "confirmed by an owner of its space" in body
    shown = re.search(r'name="id" value="([^"]+)"', body).group(1)

    sign_in(client, "alice")
    for path in ("/guide-proposals", f"/guide-proposals?done=confirmed&page={guide}"):
        body = page(client, path)
        assert "No change of a guide waits." in body and "garden" not in body.lower() and "Confirmed" not in body
    for form in ({"id": shown}, {"who": "bob", "page": guide, "id": shown}):
        for act in ACTS:
            assert answer(client, act, follow=False, **form).status_code == 404
    assert "plumbly" in (wiki / f"{guide}.md").read_text()

    sign_in(client, "bob")
    body = answer(client, "confirm")
    assert "Confirmed: the change is in the guide now." in body and f'href="/page/{guide}"' in body
    assert (wiki / f"{guide}.md").read_text() == "# Beds\n\nWrite plainly.\n"


def test_the_names_of_hidden_places_arent_told(client, monkeypatch, wiki):
    """To bob, an admin by now, who doesn't see alice's own pages."""
    propose(client, old_string="plumbly", new_string="ill", summary="From ~/alice/home/divorce", source="~/alice/home/lawyer")
    assert "~/alice/home/divorce" in page(client) and "~/alice/home/lawyer" in page(client)
    resp = client.post("/admin/users/bob/role", data={"role": "admin"}, headers=HOST)
    assert resp.status_code == 303, resp.data
    sign_in(client, "bob")
    body = page(client)
    assert ("add", "+Write ill.") in lines(body) and "divorce" not in body and "lawyer" not in body


def test_a_page_too_large_to_compare_is_said(client, wiki):
    propose(client, old_string="plumbly", new_string="ill")
    shown = re.search(r'name="id" value="([^"]+)"', page(client)).group(1)
    (wiki / f"{GUIDE}.md").write_text(FIRST + "x" * (256 << 10))
    body = page(client)
    assert "too large to be compared" in body and "diff-view" not in body and '/confirm"' not in body
    assert "too large to be compared" in answer(client, "confirm", follow=False, id=shown).get_data(as_text=True)
    assert "Dismissed" in answer(client, "dismiss")


def test_changes_no_longer_kept_are_counted(client, wiki):
    propose(client, old_string="plumbly", new_string="ill", summary="Say ill")
    assert "before these" not in page(client)
    kept = wiki / ".zone/guide-proposals/alice" / f"{GUIDE}.json"
    kept.write_text(json.dumps({**json.loads(kept.read_text()), "older": 7}))
    assert "and 7 more before these" in page(client)
