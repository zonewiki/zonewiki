"""Who may move a page to another space (docs/spec/users.md): whoever
writes in the space the page leaves and in the one it enters, asked first
whenever the two differ, with who will see the page and who no longer
will; no further rule for a move to fewer people, an admin's neither.
Through every door: Rename (the page's dialog and the editor's), a
folder's move, Move to space… and Make shared…, Move to wiki, an assistant's
rename_page and file_note."""

import html
import json
import re
import subprocess
import time
from urllib.parse import parse_qs, quote, urlparse

import pytest

from tests import layout
from tests import said as say
from tests import settings
from tests.conftest import HOST, confirm_of, move_yes, put_yes, write_page
from tests.test_narrowed import connect, errors

USERS = {name: (f"{name}-pw", f"{name}-token") for name in ("alice", "bob", "carol", "dana", "erin", "vera")}


# Who commits by hand: the author named, as the config of a repository
# Zonewiki made names Zonewiki, whose commits don't read as written.
BY_HAND = {"GIT_AUTHOR_NAME": "Rosa", "GIT_AUTHOR_EMAIL": "rosa@example.com"}
FOR_ALICE = "--author=alice <alice@zone>"      # as Zonewiki writes one for her


def git(wiki, *args, space=layout.MAIN):
    """git in the space's repository (main's unless named), paths relative to it, a commit by hand."""
    return subprocess.run(["git", *args], cwd=wiki / space, capture_output=True, text=True, check=True,
                          env={**settings.GIT_ENV, **BY_HAND}).stdout.strip()


def commit_all(wiki, message, space=layout.MAIN, *args):
    """Every change in the space's repository committed by hand (or as args say: FOR_ALICE)."""
    git(wiki, "add", "-A", space=space)
    git(wiki, "commit", "-qm", message, *args, space=space)


def sign_in(client, name):
    client.post("/logout", headers=HOST)
    assert client.post("/login", data={"username": name, "password": USERS[name][0]}, headers=HOST).status_code == 302
    return client


def mcp(client, who, tool, **args):
    return errors(client, USERS[who][1], tool, **args)[0]


def rename(client, slug, new, **more):
    return client.post(f"/rename/{slug}", data={"new_name": new, **more}, headers=HOST)


def query(resp, name):
    return parse_qs(urlparse(resp.headers.get("Location", "")).query).get(name, [""])[0]


def asked(client, resp):
    """What a rename asks before it is made ("" when it asks nothing): the
    dialog it goes back to, its question put by the server from the name
    the redirect carries."""
    if not query(resp, "rename_name"):
        return ""
    return question(client.get(resp.headers["Location"], headers=HOST).get_data(as_text=True))


def yes_of(body):
    """The yes the rename dialog (or Move to wiki's) sends to its question:
    the name and the question's digest ("" for none)."""
    m = re.search(r'name="confirmed" value="([^"]*)"', body)
    return html.unescape(m.group(1)) if m else ""


def moved(client, slug, new, **more):
    """A rename to another space, asked and told yes."""
    return rename(client, slug, new, confirmed=move_yes(client, slug, new), **more)


def share_choices(body):
    """Move to space…'s (or Make shared…'s) choices: each the name it goes to and the
    yes to its question it sends (name#digest)."""
    return [html.unescape(v) for v in re.findall(r'name="share_to" value="([^"]+)"', body)]


def dialog_error(client, resp, dialog):
    """The refusal the page's dialog (its id) comes back with, said again
    by the server ("" for none)."""
    body = client.get(resp.headers["Location"], headers=HOST).get_data(as_text=True)
    return error_in(body, dialog)


def error_in(body, dialog):
    """The refusal shown in the dialog of that id."""
    part = body.split(f'id="{dialog}"', 1)[-1].split("</form>", 1)[0] if f'id="{dialog}"' in body else ""
    m = re.search(r'class="rename-error">([^<]*)<', part)
    return html.unescape(m.group(1)) if m else ""


def question(body):
    """The move's question a page view or the editor shows ("" for none)."""
    m = re.search(r'class="[^"]*rename-ask" role="alert">([^<]*)<', body)
    return html.unescape(m.group(1)) if m else ""


def refused(client, resp):
    """The refusal a rename goes back to its dialog with ("" for none), said
    again by the server from the name the redirect carries."""
    if not query(resp, "rename_name"):
        return ""
    body = client.get(resp.headers["Location"], headers=HOST).get_data(as_text=True)
    return error_in(body, "page-rename-dialog")


def until(check):
    for _ in range(50):
        if check():
            return True
        time.sleep(0.1)
    return check()


@pytest.fixture()
def wiki(client, git_wiki_dir, monkeypatch):
    """alice is in dev and ops, carol in dev, bob in ops, vera (a viewer) in
    dev; dana is an admin in neither, erin an editor in neither. plans and
    the folder notes/ are in the main space, roadmap in dev, run in ops,
    all committed before anyone signed in."""
    monkeypatch.setattr(settings, "USERS", dict(USERS))
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"groups": "dev, ops"}, "carol": {"groups": "dev"},
                                                    "bob": {"groups": "ops"}, "dana": {"role": "admin"},
                                                    "vera": {"role": "viewer", "groups": "dev"}})
    w = git_wiki_dir
    for rel, text in ((layout.page(layout.MAIN, "plans"), "# Plans\n\nThe first version.\n"),
                      (layout.page(layout.MAIN, "notes/a"), "# A\n"),
                      (layout.page(layout.MAIN, "notes/b"), "# B\n\nSee [[plans]].\n"),
                      (layout.page(layout.space("dev"), "roadmap"), "# Roadmap\n"),
                      (layout.page(layout.space("ops"), "run"), "# Run\n")):
        write_page(w, rel, text)
    for space in (layout.MAIN, layout.space("dev"), layout.space("ops")):
        commit_all(w, "Pages", space)
    sign_in(client, "alice")
    return w


# ── Who may ─────────────────────────────────────────────────────────────────

def test_who_writes_in_both_moves_a_page_and_is_asked_first(client, wiki):
    resp = rename(client, "main/plans", layout.space("dev", "plans"))
    said = asked(client, resp)
    assert set(parse_qs(urlparse(resp.headers["Location"]).query)) == {"rename_name"}, resp.headers["Location"]
    # Who loses it, by name, and the space it goes to by its list.
    assert said.startswith(say.loses("bob, dana and erin", say.quoted("main/plans"), say.MAIN, space="dev", seen=say.sees("@dev"))), said
    assert (wiki / "main/plans.md").exists() and not (wiki / layout.space("dev", "plans.md")).exists()
    # The dialog comes back open with the question, and the form's yes is to
    # that name and that question (its digest).
    body = client.get(resp.headers["Location"], headers=HOST).get_data(as_text=True)
    assert re.fullmatch(r"dev/plans#[0-9a-f]{12}", yes_of(body)) and "Yes, move it" in body and say.loses() in body
    # A yes to another name is no yes to this one, nor is the old word share,
    # the name alone, or the name with another question's digest.
    other = "dev/other#" + yes_of(body).split("#")[1]
    for wrong in (other, "share", "main/plans", layout.space("dev", "plans"), "dev/plans#000000000000"):
        assert asked(client, rename(client, "main/plans", layout.space("dev", "plans"), confirmed=wrong)), wrong
    assert (wiki / "main/plans.md").exists()
    resp = rename(client, "main/plans", layout.space("dev", "plans"), confirmed=yes_of(body))
    assert resp.headers["Location"] == f"/page/{layout.space('dev', 'plans')}"
    assert (wiki / layout.space("dev", "plans.md")).exists() and not (wiki / "main/plans.md").exists()
    assert "See [[plans]]." in (wiki / "main/notes/b.md").read_text()          # the space it left keeps its links as they were
    # Back to more people, asked too, with who gains it.
    said = asked(client, rename(client, layout.space("dev", "plans"), "main/plans"))
    assert said == say.kept(say.gains(say.quoted(layout.space("dev", "plans")), "everyone and admins", say.MAIN, say.sees("@dev"), "bob, dana and erin"),
                             "dev"), said
    # Between two spaces of overlapping lists: who loses it and who gains it.
    said = asked(client, rename(client, layout.space("dev", "plans"), layout.space("ops", "plans")))
    assert said.startswith(say.loses("carol and vera", say.quoted(layout.space("dev", "plans")), "dev", gains="bob", space="ops", seen=say.sees("@ops"))), said


def test_the_question_says_the_earlier_versions_stay_with_the_space_left(client, wiki):
    """A page's history doesn't cross spaces: every kind of question says
    where its versions so far stay, to the browser and to an assistant in
    the refusal of its first try; of a folder's pages, theirs."""
    for slug, new, left in (("main/plans", layout.space("dev", "plans"), "the main space"),            # some lose it
                            (layout.space("dev", "roadmap"), "main/roadmap", "dev"),                   # some gain it
                            (layout.space("dev", "roadmap"), layout.space("ops", "roadmap"), "dev"),        # both
                            (layout.own("alice", "x"), layout.own("alice", "y"), None)):              # inside one space: nothing asked
        said = asked(client, rename(client, slug, new))
        tool = mcp(client, "alice", "rename_page", slug=slug, new_slug=new)
        if left is None:
            assert say.EARLIER_VERSIONS not in said + tool
            continue
        assert said.endswith(say.kept("", left)), said
        assert say.kept("", left) in tool and say.NOT_MOVED in tool, tool
    (wiki / layout.member_list("twin")).write_text((wiki / layout.member_list("dev")).read_text())
    said = []
    assert until(lambda: (said.append(asked(client, rename(client, layout.space("dev", "roadmap"), layout.space("twin", "roadmap")))), said[-1])[1]), \
        refused(client, rename(client, layout.space("dev", "roadmap"), layout.space("twin", "roadmap")))
    said = said[-1]
    assert say.same() in said and said.endswith(say.kept("", "dev")), said
    out = mcp(client, "alice", "rename_page", slug="main/notes/", new_slug=layout.space("dev", "notes"))
    assert say.pages(2, "main/notes/a") in out and say.kept("", say.MAIN, many=True) in out, out


def test_an_editor_takes_a_page_from_the_others_asked_first(client, wiki):
    """No further rule for a move to fewer people: erin, an editor in no
    space, takes a page everyone sees into her own, asked first."""
    sign_in(client, "erin")
    assert say.loses(what=say.quoted("main/plans"), left=say.MAIN, space=say.personal("erin"), seen=say.sees("erin")) in asked(client, rename(client, "main/plans", layout.own("erin", "plans")))
    assert moved(client, "main/plans", layout.own("erin", "plans")).headers["Location"] == f"/page/{layout.own('erin', 'plans')}"


def test_a_page_its_sharer_shared_and_others_changed_is_taken_back_alike(client, wiki):
    """Taking back is no rule of its own any more: alice shares a draft, bob
    changes it, and she still moves it back, asked first, as anyone who
    writes in both may."""
    client.post(f"/api/save/{layout.own('alice', 'draft')}", data={"content": "# Draft\n\nHers.\n"}, headers=HOST)
    assert moved(client, layout.own("alice", "draft"), "main/draft").headers["Location"] == "/page/main/draft"
    sign_in(client, "bob")
    assert client.post("/api/save/main/draft", data={"content": "# Draft\n\nHers, and bob's.\n"}, headers=HOST).status_code == 200
    sign_in(client, "alice")
    assert say.loses(what=say.quoted("main/draft")) in asked(client, rename(client, "main/draft", layout.own("alice", "draft")))
    assert moved(client, "main/draft", layout.own("alice", "draft")).headers["Location"] == f"/page/{layout.own('alice', 'draft')}"
    # bob does the same with a page someone else wrote.
    sign_in(client, "bob")
    assert moved(client, "main/plans", layout.own("bob", "plans")).headers["Location"] == f"/page/{layout.own('bob', 'plans')}"


def test_an_admin_moves_only_where_they_write(client, wiki):
    """An admin in neither space moves nothing between them: into a space
    they aren't in it reads as a space that isn't there, out of one as a
    page that isn't there, confirmed or not."""
    sign_in(client, "dana")
    there = refused(client, rename(client, "main/plans", layout.space("dev", "plans"), confirmed=layout.space("dev", "plans")))
    gone = refused(client, rename(client, "main/plans", layout.space("nothere", "plans"), confirmed=layout.space("nothere", "plans")))
    assert there and there.replace("dev/", "nothere/") == gone, (there, gone)
    resp = rename(client, layout.space("dev", "roadmap"), "main/roadmap", confirmed="main/roadmap")
    missing = rename(client, layout.space("nothere", "roadmap"), "main/roadmap", confirmed="main/roadmap")
    assert resp.status_code == missing.status_code == 404
    assert resp.get_data(as_text=True).replace("dev/", "nothere/") == missing.get_data(as_text=True)
    assert (wiki / "main/plans.md").exists() and (wiki / layout.space("dev", "roadmap.md")).exists()
    # Into her own, asked as anyone is.
    assert asked(client, rename(client, "main/plans", layout.own("dana", "plans")))


def test_who_writes_in_one_only_moves_nothing_between_them(client, wiki):
    sign_in(client, "bob")
    there = refused(client, rename(client, layout.space("ops", "run"), layout.space("dev", "run"), confirmed=layout.space("dev", "run")))
    gone = refused(client, rename(client, layout.space("ops", "run"), layout.space("nothere", "run"), confirmed=layout.space("nothere", "run")))
    assert there and there.replace("dev/", "nothere/") == gone
    sign_in(client, "carol")
    assert rename(client, layout.space("ops", "run"), "main/run", confirmed="main/run").status_code == 404
    assert (wiki / layout.space("ops", "run.md")).exists()


def test_a_viewer_moves_nothing(client, wiki):
    sign_in(client, "vera")
    for new in (layout.space("dev", "road"), "roadmap", layout.own("vera", "roadmap")):
        assert rename(client, layout.space("dev", "roadmap"), new, confirmed=new).status_code == 403, new
    assert mcp(client, "vera", "rename_page", slug=layout.space("dev", "roadmap"), new_slug="main/roadmap", confirm="main/roadmap").startswith("You can read this wiki but not change it")
    assert (wiki / layout.space("dev", "roadmap.md")).exists() and git(wiki, "status", "--porcelain", space=layout.space("dev")) == ""


def test_a_rename_within_a_space_asks_nothing(client, wiki):
    assert rename(client, "main/plans", "main/plans-2026").headers["Location"] == "/page/main/plans-2026"
    assert rename(client, "main/notes/a", "main/archive/a").headers["Location"] == "/page/main/archive/a"
    assert rename(client, layout.space("dev", "roadmap"), layout.space("dev", "later/roadmap")).headers["Location"] == f"/page/{layout.space('dev', 'later', 'roadmap')}"


def test_the_question_is_the_servers_not_the_links(client, wiki):
    """A link can't put a question of its own, in the page's dialog, the
    editor's rename bar or Move to wiki's: whatever it says, the question
    shown is the one the server puts of the name it carries."""
    fake = "Nobody new will see it: the same people see it there."
    for url in (f"/page/main/plans?rename_name=~/alice/home/plans&rename_ask={quote(fake)}",
                f"/edit/main/plans?rename_name=~/alice/home/plans&rename_ask={quote(fake)}"):
        body = client.get(url, headers=HOST).get_data(as_text=True)
        assert fake not in body, url
        assert question(body).startswith(say.loses("bob, carol, dana, erin and vera", say.quoted("main/plans"))), url
    # A name inside the space asks nothing, whatever the link says.
    body = client.get(f"/page/main/plans?rename_name=main/plans-2026&rename_ask={quote(fake)}", headers=HOST).get_data(as_text=True)
    assert fake not in body and not question(body) and 'name="confirmed"' not in body
    note = note_of(client, "Standup")
    body = client.get(f"/page/{note}?promote_to=dev/standup&promote_ask={quote(fake)}", headers=HOST).get_data(as_text=True)
    assert fake not in body and question(body) == say.kept(say.gains(say.quoted(note), "@dev", "dev", say.sees("alice"), "carol and vera"), say.personal("alice"))
    body = client.get(f"/page/{note}?promote_to=~/alice/home/standup&promote_ask={quote(fake)}", headers=HOST).get_data(as_text=True)
    assert fake not in body and not question(body) and 'name="confirmed"' not in body


def test_a_refusal_is_the_servers_not_the_links(client, wiki):
    """Nor can a link put a refusal of its own in the rename dialog, the
    editor's or Move to wiki's: what a dialog refuses is said
    again from the name the redirect carries, and the page to link from
    typed is in its field alone, never in a sentence."""
    fake = "Nobody new will see it: the same people see it there."
    note = note_of(client, "Standup")
    for url in (f"/page/main/plans?rename_name=main/plans-2026&rename_error={quote(fake)}", f"/edit/main/plans?rename_name=main/plans-2026&rename_error={quote(fake)}",
                f"/page/{note}?promote_to=main/standup&promote_error={quote(fake)}"):
        body = client.get(url, headers=HOST).get_data(as_text=True)
        assert fake not in body and not error_in(body, "page-rename-dialog") and not error_in(body, "page-promote-dialog"), url
    body = client.get("/page/main/plans?rename_name=dev/roadmap", headers=HOST).get_data(as_text=True)
    assert error_in(body, "page-rename-dialog") == 'A page named "dev/roadmap" already exists', body
    body = client.get("/edit/main/plans?rename_name=dev/roadmap", headers=HOST).get_data(as_text=True)
    assert error_in(body, "page-rename-dialog") == 'A page named "dev/roadmap" already exists', body
    body = client.get(f"/page/{note}?promote_to=main/standup&promote_link={quote(fake)}", headers=HOST).get_data(as_text=True)
    assert error_in(body, "page-promote-dialog") == "There is no page of that name to link from", body


def test_a_yes_is_to_the_question_it_answers(client, wiki):
    """A yes carries its question's digest: a member list changed between
    the question and the yes asks again, in the rename dialog, Move to space… and
    an assistant's rename_page, and so does a page put into a folder
    since; the yes to the new question moves."""
    said = move_yes(client, "main/plans", layout.space("dev", "plans"))
    choice = share_choices(client.get("/page/main/plans", headers=HOST).get_data(as_text=True))[0]
    told = confirm_of(mcp(client, "alice", "rename_page", slug="main/plans", new_slug=layout.space("dev", "plans")))
    assert said.startswith("dev/plans#") and choice == said == told, (said, choice, told)
    (wiki / layout.member_list("main")).write_text("members = alice, bob, carol:owns\n")
    assert until(lambda: asked(client, rename(client, "main/plans", layout.space("dev", "plans"))).startswith(say.loses("bob", say.quoted("main/plans"))))
    resp = rename(client, "main/plans", layout.space("dev", "plans"), confirmed=said)
    assert asked(client, resp).startswith(say.loses("bob")), resp.headers["Location"]
    resp = client.post("/rename/main/plans", data={"from": "page", "share_to": choice}, headers=HOST)
    assert asked(client, resp).startswith(say.loses("bob")), resp.headers["Location"]
    out = mcp(client, "alice", "rename_page", slug="main/plans", new_slug=layout.space("dev", "plans"), confirm=told)
    assert out.startswith(say.not_moved(say.loses("bob"))) and confirm_of(out) != told, out
    assert (wiki / "main/plans.md").exists()
    assert "Renamed page" in mcp(client, "alice", "rename_page", slug="main/plans", new_slug=layout.space("dev", "plans"), confirm=confirm_of(out))
    # A folder: a page put into it since was never asked about.
    told = confirm_of(mcp(client, "alice", "rename_page", slug="main/notes/", new_slug=layout.space("dev", "notes")))
    (wiki / "main/notes/c.md").write_text("# C\n")
    assert until(lambda: say.pages(3) in mcp(client, "alice", "rename_page", slug="main/notes/", new_slug=layout.space("dev", "notes")))
    out = mcp(client, "alice", "rename_page", slug="main/notes/", new_slug=layout.space("dev", "notes"), confirm=told)
    assert out.startswith(say.not_moved()) and say.pages(3) in out and (wiki / "main/notes/c.md").exists(), out
    out = mcp(client, "alice", "rename_page", slug="main/notes/", new_slug=layout.space("dev", "notes"), confirm=confirm_of(out))
    assert (wiki / layout.space("dev", "notes/c.md")).exists(), out


# ── An assistant ────────────────────────────────────────────────────────────

def test_rename_page_is_told_the_question_and_confirms_the_name(client, wiki):
    out = mcp(client, "alice", "rename_page", slug="main/plans", new_slug=layout.space("dev", "plans"))
    said = confirm_of(out)
    assert out.startswith(say.not_moved(say.loses("bob, dana and erin", say.quoted("main/plans")))) and re.fullmatch(r"dev/plans#[0-9a-f]{12}", said), out
    for wrong in ("dev/other#" + said.split("#")[1], layout.space("dev", "plans"), "dev/plans#000000000000"):
        assert say.NOT_MOVED in mcp(client, "alice", "rename_page", slug="main/plans", new_slug=layout.space("dev", "plans"), confirm=wrong), wrong
    assert (wiki / "main/plans.md").exists()
    out = mcp(client, "alice", "rename_page", slug="main/plans", new_slug=layout.space("dev", "plans"), confirm=said)
    assert "Renamed page" in out and (wiki / layout.space("dev", "plans.md")).exists()
    # To more people it asks as well: one rule both ways.
    out = mcp(client, "alice", "rename_page", slug=layout.space("dev", "plans"), new_slug="main/plans")
    assert say.NOT_MOVED in out and say.new_to_it("bob, dana and erin") in out and (wiki / layout.space("dev", "plans.md")).exists()
    # A folder: every page of it, asked once.
    out = mcp(client, "alice", "rename_page", slug="main/notes/", new_slug=layout.space("dev", "notes"))
    said = confirm_of(out)
    assert say.NOT_MOVED in out and say.pages(2) in out and said.startswith("dev/notes#") and (wiki / "main/notes/a.md").exists()
    assert say.NOT_MOVED in mcp(client, "alice", "rename_page", slug="main/notes/", new_slug=layout.space("dev", "notes"), confirm="ops/notes#" + said.split("#")[1])
    out = mcp(client, "alice", "rename_page", slug="main/notes/", new_slug=layout.space("dev", "notes"), confirm=said)
    assert (wiki / layout.space("dev", "notes/a.md")).exists() and not (wiki / "main/notes").exists(), out
    # Inside one space nothing is asked.
    assert "Renamed page" in mcp(client, "alice", "rename_page", slug=layout.space("dev", "roadmap"), new_slug=layout.space("dev", "road"))


def test_a_folder_moved_into_a_space_is_asked_once_naming_its_pages(client, wiki):
    """A folder's pages land in one space: one question, saying how many
    and who loses them, nothing moved before the yes; one yes moves them
    all."""
    pages = ("foo/a", "foo/sub/b")
    for page in pages:
        write_page(wiki, layout.page(layout.MAIN, page), "# Page\n")
    commit_all(wiki, "foo")
    out = mcp(client, "alice", "rename_page", slug="main/foo/", new_slug="dev/foo")
    assert out.startswith(say.not_moved()) and confirm_of(out).startswith("dev/foo#"), out
    assert "bob, dana and erin will no longer see 2 pages (main/foo/a …)" in out and "@dev sees it" in out, out
    assert all((wiki / f"main/{page}.md").exists() and not (wiki / f"dev/{page}.md").exists() for page in pages)
    out = mcp(client, "alice", "rename_page", slug="main/foo/", new_slug="dev/foo", confirm=confirm_of(out))
    assert all((wiki / f"dev/{page}.md").exists() for page in pages) and not (wiki / "main/foo").exists(), out


def test_an_admins_assistant_moves_only_where_she_writes(client, wiki):
    out = mcp(client, "dana", "rename_page", slug="main/plans", new_slug=layout.space("dev", "plans"), confirm=layout.space("dev", "plans"))
    gone = mcp(client, "dana", "rename_page", slug="main/plans", new_slug=layout.space("nothere", "plans"), confirm=layout.space("nothere", "plans"))
    assert layout.space("dev", "plans") in out and out.replace("dev/", "nothere/") == gone, (out, gone)
    out = mcp(client, "dana", "rename_page", slug="main/notes/", new_slug=layout.space("dev", "notes"), confirm=layout.space("dev", "notes"))
    gone = mcp(client, "dana", "rename_page", slug="main/notes/", new_slug=layout.space("nothere", "notes"), confirm=layout.space("nothere", "notes"))
    assert "Nothing was moved" in out and out.replace("dev/", "nothere/") == gone, (out, gone)
    assert (wiki / "main/plans.md").exists() and (wiki / "main/notes/a.md").exists()


@pytest.mark.skipif(not settings.GIT_ENABLED, reason="git not installed")
def test_a_connection_moves_only_between_spaces_it_was_given(client, wiki):
    """A connection that only reads moves nothing; one given dev alone moves
    nothing between dev and ops, either way, and its refusal reads as for a
    space, or a page, that isn't there."""
    read_only = connect(client, "alice", "alice-pw", may="read")
    text, err = errors(client, read_only, "rename_page", slug=layout.space("dev", "roadmap"), new_slug=layout.space("dev", "road"), confirm=layout.space("dev", "road"))
    assert err, text
    only_dev = connect(client, "alice", "alice-pw", see=["space:main", "space:dev"])
    there, err = errors(client, only_dev, "rename_page", slug=layout.space("dev", "roadmap"), new_slug=layout.space("ops", "roadmap"), confirm=layout.space("ops", "roadmap"))
    gone, _ = errors(client, only_dev, "rename_page", slug=layout.space("dev", "roadmap"), new_slug=layout.space("nothere", "roadmap"), confirm=layout.space("nothere", "roadmap"))
    assert err and there.replace("ops/", "nothere/") == gone, (there, gone)
    there, err = errors(client, only_dev, "rename_page", slug=layout.space("ops", "run"), new_slug=layout.space("dev", "run"), confirm=layout.space("dev", "run"))
    gone, _ = errors(client, only_dev, "rename_page", slug=layout.space("nothere", "run"), new_slug=layout.space("dev", "run"), confirm=layout.space("dev", "run"))
    assert err and there.replace("ops/", "nothere/") == gone, (there, gone)
    there, err = errors(client, only_dev, "rename_page", slug="ops/", new_slug=layout.space("dev", "ops"), confirm=layout.space("dev", "ops"))
    gone, _ = errors(client, only_dev, "rename_page", slug="nothere/", new_slug=layout.space("dev", "ops"), confirm=layout.space("dev", "ops"))
    assert err and there.replace(layout.space("ops"), layout.space("nothere")) == gone, (there, gone)
    assert (wiki / layout.space("dev", "roadmap.md")).exists() and (wiki / layout.space("ops", "run.md")).exists()
    # Inside dev it moves, unasked.
    text, err = errors(client, only_dev, "rename_page", slug=layout.space("dev", "roadmap"), new_slug=layout.space("dev", "road"))
    assert not err and (wiki / layout.space("dev", "road.md")).exists(), text


# ── Move to space… and Make shared… ────────────────────────────────────────

def test_share_offers_the_spaces_she_writes_in_each_with_its_question(client, wiki):
    client.post(f"/api/save/{layout.own('alice', 'idea')}", data={"content": "# Idea\n"}, headers=HOST)
    body = client.get(f"/page/{layout.own('alice', 'idea')}", headers=HOST).get_data(as_text=True)
    choices = share_choices(body)
    assert [c.split("#")[0] for c in choices] == [layout.space("dev", "idea"), layout.space("ops", "idea"), "main/idea"], choices
    assert all(re.fullmatch(r"[^#]+#[0-9a-f]{12}", c) for c in choices), choices
    assert "<strong>the main space</strong>" in body and "<strong>dev</strong>" in body
    assert say.gains(say.quoted(layout.own("alice", "idea")), "@dev", "dev", say.sees("alice"), "carol and vera") in body
    assert 'name="confirmed"' not in body.split('id="page-privacy-dialog"', 1)[1].split("</dialog>", 1)[0]
    # The old word confirms nothing: asked, not moved.
    resp = client.post(f"/rename/{layout.own('alice', 'idea')}", data={"from": "page", "new_name": layout.space("dev", "idea"), "confirmed": "share"}, headers=HOST)
    assert asked(client, resp) and (wiki / layout.own("alice", "idea.md")).exists()
    # Nor does a choice's name alone, or a name not offered with its yes.
    for wrong in (layout.space("dev", "idea"), "dev/later/idea#" + choices[0].split("#")[1]):
        resp = client.post(f"/rename/{layout.own('alice', 'idea')}", data={"from": "page", "share_to": wrong}, headers=HOST)
        assert asked(client, resp) and (wiki / layout.own("alice", "idea.md")).exists(), wrong
    # A choice is the yes to it.
    resp = client.post(f"/rename/{layout.own('alice', 'idea')}", data={"from": "page", "share_to": choices[0]}, headers=HOST)
    assert resp.headers["Location"] == f"/page/{layout.space('dev', 'idea')}" and (wiki / layout.space("dev", "idea.md")).exists()
    # From a space, Move to space… offers the others she writes in and her own, the way back too.
    body = client.get(f"/page/{layout.space('dev', 'idea')}", headers=HOST).get_data(as_text=True)
    assert [c.split("#")[0] for c in share_choices(body)] == [layout.space("ops", "idea"), layout.own("alice", "idea"), "main/idea"]
    # From the main space: her spaces and her own.
    body = client.get("/page/main/plans", headers=HOST).get_data(as_text=True)
    assert [c.split("#")[0] for c in share_choices(body)] == [layout.space("dev", "plans"), layout.space("ops", "plans"), layout.own("alice", "plans")]
    assert say.loses("bob, dana and erin", say.quoted("main/plans"), say.MAIN, space="dev", seen=say.sees("@dev")) in body.replace("&amp;", "&")


def test_share_offers_nothing_where_she_doesnt_write(client, wiki):
    sign_in(client, "erin")
    body = client.get("/page/main/plans", headers=HOST).get_data(as_text=True)
    assert [c.split("#")[0] for c in share_choices(body)] == [layout.own("erin", "plans")]
    assert not names_the_space(body, layout.space("dev")) and "@dev" not in body
    sign_in(client, "vera")
    body = client.get(f"/page/{layout.space('dev', 'roadmap')}", headers=HOST).get_data(as_text=True)
    assert "share_to" not in body and "Move to space…" not in body


def test_make_shared_shows_the_question_and_is_the_yes(client, wiki):
    sign_in(client, "erin")
    client.post(f"/api/save/{layout.own('erin', 'trip')}", data={"content": "# Trip\n"}, headers=HOST)
    body = client.get(f"/page/{layout.own('erin', 'trip')}", headers=HOST).get_data(as_text=True)
    dialog = body.split('id="page-privacy-dialog"', 1)[1].split("</dialog>", 1)[0]
    assert "Make shared" in dialog and say.gains(None, "everyone and admins", say.MAIN, say.sees("erin"), "") in dialog
    assert [c.split("#")[0] for c in share_choices(dialog)] == ["main/trip"] and 'name="confirmed"' not in dialog
    resp = client.post(f"/rename/{layout.own('erin', 'trip')}", data={"from": "page", "share_to": share_choices(dialog)[0]}, headers=HOST)
    assert resp.headers["Location"] == "/page/main/trip"


# ── Move to wiki ────────────────────────────────────────────────────────────

def note_of(client, title):
    return client.post("/api/notes", data={"title": title}, headers=HOST).get_json()["slug"]


def test_move_to_wiki_asks_and_offers_the_spaces_she_writes_in(client, wiki):
    note = note_of(client, "Standup")
    body = client.get(f"/page/{note}", headers=HOST).get_data(as_text=True)
    folders = re.findall(r'<option value="([^"]*)/"', body.split('id="promote-folders">', 1)[1].split("</datalist>", 1)[0])
    assert layout.space("dev") in folders and layout.space("ops") in folders and "main/notes" in folders and layout.own("alice") in folders
    assert not [f for f in folders if not f.startswith((layout.MAIN, layout.space("dev"), layout.space("ops"), layout.own("alice")))], folders
    resp = client.post(f"/promote/{note}", data={"folder": layout.space("dev"), "name": "standup", "link_from": layout.space("dev", "roadmap")}, headers=HOST)
    # The redirect names where it would go, nothing more: the question is the server's.
    assert query(resp, "promote_to") == layout.space("dev", "standup") and (wiki / f"{note}.md").exists()
    assert set(parse_qs(urlparse(resp.headers["Location"]).query)) == {"promote_to", "promote_link"}, resp.headers["Location"]
    # The dialog comes back filled in, with the question; the yes is to that name and question.
    body = client.get(resp.headers["Location"], headers=HOST).get_data(as_text=True)
    said = question(body)
    assert said == say.kept(say.gains(say.quoted(note), "@dev", "dev", say.sees("alice"), "carol and vera"), say.personal("alice")), said
    dialog = body.split('id="page-promote-dialog"', 1)[1].split("</dialog>", 1)[0]
    assert "data-open" in body.split('id="page-promote-dialog"', 1)[1][:200]
    said = yes_of(dialog)
    assert re.fullmatch(r"dev/standup#[0-9a-f]{12}", said) and 'value="dev"' in dialog and 'value="standup"' in dialog
    assert 'value="dev/roadmap" data-edited="1"' in dialog and "Yes, move it" in dialog and say.new_to_it("carol and vera") + "." in dialog
    # A yes to another name is none.
    for folder, wrong in ((layout.space("ops"), said), (layout.space("dev"), layout.space("dev", "standup"))):
        resp = client.post(f"/promote/{note}", data={"folder": folder, "name": "standup", "confirmed": wrong}, headers=HOST)
        assert query(resp, "promote_to") == f"{folder}/standup" and (wiki / f"{note}.md").exists()
    resp = client.post(f"/promote/{note}", data={"folder": layout.space("dev"), "name": "standup", "confirmed": said}, headers=HOST)
    assert resp.headers["Location"] == f"/page/{layout.space('dev', 'standup')}" and (wiki / layout.space("dev", "standup.md")).exists()
    # Into her own space it stays where it is: nothing to ask.
    note = note_of(client, "Mine")
    assert client.post(f"/promote/{note}", data={"folder": layout.own("alice", "ideas"), "name": "mine"}, headers=HOST).headers["Location"] \
        == f"/page/{layout.own('alice', 'ideas', 'mine')}"


def test_move_to_wiki_moves_nothing_where_she_doesnt_write(client, wiki):
    sign_in(client, "erin")
    note = note_of(client, "Spy")
    there = client.post(f"/promote/{note}", data={"folder": layout.space("dev"), "name": "spy", "confirmed": layout.space("dev", "spy")}, headers=HOST)
    gone = client.post(f"/promote/{note}", data={"folder": layout.space("nothere"), "name": "spy", "confirmed": layout.space("nothere", "spy")}, headers=HOST)
    said = dialog_error(client, there, "page-promote-dialog")
    assert said and said.replace("dev/", "nothere/") == dialog_error(client, gone, "page-promote-dialog"), said
    assert (wiki / f"{note}.md").exists()


def test_file_note_is_told_the_question_and_confirms_the_name(client, wiki):
    note = note_of(client, "Retro")
    out = mcp(client, "alice", "file_note", slug=note, folder=layout.space("dev"), name="retro")
    said = confirm_of(out)
    assert out.startswith(say.not_moved(say.gains(say.quoted(note), "@dev", "dev", ""))) and said.startswith("dev/retro#"), out
    for wrong in ("ops/retro#" + said.split("#")[1], layout.space("dev", "retro")):
        assert say.NOT_MOVED in mcp(client, "alice", "file_note", slug=note, folder=layout.space("dev"), name="retro", confirm=wrong), wrong
    assert (wiki / f"{note}.md").exists()
    out = mcp(client, "alice", "file_note", slug=note, folder=layout.space("dev"), name="retro", confirm=said)
    assert "Moved note" in out and (wiki / layout.space("dev", "retro.md")).exists()


# ── After a move ────────────────────────────────────────────────────────────

def test_what_those_left_out_keep(client, wiki):
    """The question says they keep the page's versions up to now: they do
    (its history is read by its path), and nothing of what comes after."""
    assert moved(client, "main/plans", layout.space("dev", "plans")).status_code == 302
    client.post(f"/api/save/{layout.space('dev', 'plans')}", data={"content": "# Plans\n\nOnly dev reads this now.\n"}, headers=HOST)
    sign_in(client, "bob")
    assert client.get(f"/page/{layout.space('dev', 'plans')}", headers=HOST).status_code == 404
    first = git(wiki, "log", "--format=%h", "--diff-filter=A", "--", "plans.md").split()[-1]
    assert "The first version" in client.get(f"/revision/main/plans/{first}", headers=HOST).get_data(as_text=True)
    for path in ("/history/main/plans", "/page/main/plans", "/page/_deleted", "/api/search?q=reads", f"/revision/dev/plans/{first}"):
        body = client.get(path, headers=HOST, follow_redirects=True).get_data(as_text=True)
        assert "Only dev reads this now" not in body, path
    # The link in the space it left keeps the old name, a page that isn't there: nothing of where it went.
    assert "See [[plans]]." in (wiki / "main/notes/b.md").read_text()
    body = client.get("/page/main/notes/b", headers=HOST).get_data(as_text=True)
    assert layout.space("dev", "plans") not in body


def test_a_page_moved_to_fewer_people_takes_its_files_there_not_to_everyone(client, wiki):
    """A space's page taken into a personal space (or into another space)
    copies the files it shows to that space's _assets/, never to the main
    space's, where every user (and a visitor) could open them."""
    (wiki / layout.uploads(layout.space("dev"))).mkdir(parents=True)
    (wiki / layout.uploads(layout.space("dev"), "photo.png")).write_bytes(b"dev's photo")
    (wiki / layout.space("dev", "plans.md")).write_text("# Plans\n\n![photo](/spaces/dev/_assets/photo.png)\n")
    commit_all(wiki, "dev's plans", layout.space("dev"))
    assert moved(client, layout.space("dev", "plans"), layout.own("alice", "plans")).headers["Location"] == f"/page/{layout.own('alice', 'plans')}"
    assert not (wiki / layout.uploads(layout.MAIN, "photo.png")).exists()
    assert (wiki / layout.uploads(layout.own("alice"), "photo.png")).read_bytes() == b"dev's photo"
    assert layout.upload_url("~alice", "photo.png") in (wiki / layout.own("alice", "plans.md")).read_text()
    assert client.get(layout.upload_url("~alice", "photo.png"), headers=HOST).data == b"dev's photo"
    assert layout.uploads("", "photo.png") in git(wiki, "show", "--name-only", "--format=", "HEAD", space=layout.own("alice"))    # in the move's commit
    sign_in(client, "bob")
    assert client.get(layout.upload_url(layout.MAIN, "photo.png"), headers=HOST).status_code == 404
    assert client.get(layout.upload_url("~alice", "photo.png"), headers=HOST).status_code == 404


# ── What the space it left keeps ────────────────────────────────────────────

def deleted_pages(client):
    """The slugs Deleted Pages lists to the signed-in user, each with its
    Restore form's address ("" for none)."""
    body = client.get("/page/_deleted", headers=HOST).get_data(as_text=True)
    rows = re.findall(r'<span class="note-date">([^<]*) &middot; [^<]*</span></span>(?:<form method="post" action="([^"]*)")?', body)
    return {html.unescape(slug): html.unescape(action) for slug, action in rows}


def deleted_body(client):
    """Deleted Pages as the signed-in user reads it, the ids each answer
    makes anew left out."""
    return re.sub(r"\b[0-9a-f]{32}\b", "…", client.get("/page/_deleted", headers=HOST).get_data(as_text=True))


def test_a_page_moved_out_is_in_the_deleted_pages_of_the_space_it_left(client, wiki):
    """The main space's people who aren't in dev find plans in Deleted
    Pages, and bring its last version back at the old name as a page of its
    own, while the moved page stays where it went; nothing there names
    where it went."""
    assert moved(client, "main/plans", layout.space("dev", "plans")).status_code == 302
    client.post(f"/api/save/{layout.space('dev', 'plans')}", data={"content": "# Plans\n\nOnly dev reads this now.\n"}, headers=HOST)
    sign_in(client, "bob")
    pages = deleted_pages(client)
    assert pages.get("main/plans", "").startswith("/restore-deleted/main/plans/"), pages
    body = client.get("/page/_deleted", headers=HOST).get_data(as_text=True)
    assert not names_the_space(body, layout.space("dev")) and "Only dev" not in body
    last = client.get(pages["main/plans"].replace("/restore-deleted/", "/revision/"), headers=HOST).get_data(as_text=True)
    assert "The first version" in last and not names_the_space(last, layout.space("dev")) and "Only dev" not in last
    assert client.post(pages["main/plans"], headers=HOST).headers["Location"] == "/page/main/plans"
    assert (wiki / "main/plans.md").read_text() == "# Plans\n\nThe first version.\n"
    # From the main space's last version of it, a version of its history there.
    version = git(wiki, "log", "--format=%H", "--diff-filter=A", "--", "plans.md").split()[-1]
    assert git(wiki, "log", "-1", "--format=%s") == f"Restore main/plans to {version[:7]}"
    assert "Only dev reads this now" in (wiki / layout.space("dev", "plans.md")).read_text()
    assert "main/plans" not in deleted_pages(client)


def test_the_prompt_at_the_old_name_brings_back_the_space_s_last_version(client, wiki):
    """bob, in ops alone, opens the old name of a page moved to dev after
    other pages were saved: its prompt restores ops's last version there."""
    assert client.post(f"/api/save/{layout.space('ops', 'other')}", data={"content": "# Other\n"}, headers=HOST).status_code == 200
    assert moved(client, layout.space("ops", "run"), layout.space("dev", "run")).status_code == 302
    sign_in(client, "bob")
    page = client.get(f"/page/{layout.space('ops', 'run')}", headers=HOST).get_data(as_text=True)
    assert not names_the_space(page, layout.space("dev"))
    action = re.search(r'<form method="post" action="([^"]+)"', page)[1]
    assert client.post(action, headers=HOST).headers["Location"] == f"/page/{layout.space('ops', 'run')}"
    assert (wiki / layout.space("ops", "run.md")).read_text() == "# Run\n" and (wiki / layout.space("dev", "run.md")).exists()


def test_a_page_moved_between_spaces_is_deleted_only_in_the_one_it_left(client, wiki):
    """run moved from ops to dev: bob, in ops alone, finds it in Deleted
    Pages and restores it, not told where it went; carol, in dev alone,
    reads Deleted Pages as if nothing had moved."""
    sign_in(client, "carol")
    before = deleted_body(client)
    sign_in(client, "alice")
    assert moved(client, layout.space("ops", "run"), layout.space("dev", "run")).status_code == 302
    assert layout.space("ops", "run") in deleted_pages(client)    # alice is in both: ops lost it
    sign_in(client, "carol")
    assert deleted_body(client) == before
    sign_in(client, "bob")
    pages = deleted_pages(client)
    assert pages.get(layout.space("ops", "run"), "").startswith("/restore-deleted/ops/run/"), pages
    assert not names_the_space(client.get("/page/_deleted", headers=HOST).get_data(as_text=True), layout.space("dev"))
    assert client.post(pages[layout.space("ops", "run")], headers=HOST).headers["Location"] == f"/page/{layout.space('ops', 'run')}"
    assert (wiki / layout.space("ops", "run.md")).read_text() == "# Run\n" and (wiki / layout.space("dev", "run.md")).exists()


def test_a_folder_moved_out_lists_each_page(client, wiki):
    """A folder's move lists every page it took, and so does a folder made
    the top of a space (Make this a space…: notes/ becomes dev/)."""
    out = mcp(client, "alice", "rename_page", slug="main/notes/", new_slug=layout.space("dev", "notes"))
    mcp(client, "alice", "rename_page", slug="main/notes/", new_slug=layout.space("dev", "notes"), confirm=confirm_of(out))
    assert (wiki / layout.space("dev", "notes/a.md")).exists()
    sign_in(client, "bob")
    assert {"main/notes/a", "main/notes/b"} <= set(deleted_pages(client))
    for page in ("foo/a.md", "foo/b.md"):
        (wiki / layout.MAIN / page).parent.mkdir(parents=True, exist_ok=True)
        (wiki / layout.MAIN / page).write_text("# Page\n")
    git(wiki, "add", "-A")
    git(wiki, "commit", "-qm", "foo")
    out = mcp(client, "alice", "rename_page", slug="main/foo/", new_slug=layout.space("dev"))
    out = mcp(client, "alice", "rename_page", slug="main/foo/", new_slug=layout.space("dev"), confirm=confirm_of(out))
    assert (wiki / layout.space("dev", "a.md")).exists() and (wiki / layout.space("dev", "b.md")).exists(), out
    assert {"main/foo/a", "main/foo/b"} <= set(deleted_pages(client))


def test_a_page_moved_out_of_a_personal_space_is_deleted_for_its_user_alone(client, wiki):
    client.post(f"/api/save/{layout.own('alice', 'draft')}", data={"content": "# Draft\n\nHers.\n"}, headers=HOST)
    assert moved(client, layout.own("alice", "draft"), layout.space("dev", "draft")).status_code == 302
    assert layout.own("alice", "draft") in deleted_pages(client)
    for who in ("carol", "bob"):
        sign_in(client, who)
        assert "~/alice" not in client.get("/page/_deleted", headers=HOST).get_data(as_text=True), who


def test_a_rename_inside_one_space_is_no_delete(client, wiki):
    assert rename(client, "main/plans", "main/plans-old").status_code == 302
    assert "Renamed page" in mcp(client, "alice", "rename_page", slug=layout.space("dev", "roadmap"), new_slug=layout.space("dev", "road"))
    out = mcp(client, "alice", "rename_page", slug="main/notes/", new_slug="main/papers")
    assert (wiki / "main/papers/a.md").exists(), out
    pages = deleted_pages(client)
    assert not {"main/plans", layout.space("dev", "roadmap"), "main/notes/a", "main/notes/b"} & set(pages), pages


def test_a_rename_inside_one_space_keeps_an_older_deleted_page_of_its_name(client, wiki):
    """memo deleted, then a new memo made and renamed inside the main
    space: the first memo, a page of its own, stays in Deleted Pages and
    comes back from it as it was; while a page is at that name, or a name
    was only ever renamed, nothing is listed."""
    client.post("/api/save/main/memo", data={"content": "# Memo\n\nThe first memo.\n"}, headers=HOST)
    assert client.post("/delete/main/memo", headers=HOST).status_code == 302
    client.post("/api/save/main/memo", data={"content": "# Memo\n\nAnother memo.\n"}, headers=HOST)
    assert "main/memo" not in deleted_pages(client)          # made anew and there
    assert rename(client, "main/memo", "main/memo-two").status_code == 302
    pages = deleted_pages(client)
    assert "main/memo" in pages and "main/memo-two" not in pages, pages
    assert client.post(pages["main/memo"], headers=HOST).headers["Location"] == "/page/main/memo"
    assert (wiki / "main/memo.md").read_text() == "# Memo\n\nThe first memo.\n"
    assert "Another memo" in (wiki / "main/memo-two.md").read_text()
    assert "main/memo" not in deleted_pages(client)          # restored and there
    client.post("/api/save/main/draft", data={"content": "# Draft\n"}, headers=HOST)
    assert rename(client, "main/draft", "main/draft-two").status_code == 302
    assert "main/draft" not in deleted_pages(client)         # only ever renamed


def test_a_page_back_or_made_again_at_its_old_name_is_not_deleted(client, wiki):
    """A page moved away and back is where it was; one moved away and made
    anew at the old name is there too: neither is listed."""
    assert moved(client, "main/plans", layout.space("dev", "plans")).status_code == 302
    assert "main/plans" in deleted_pages(client)
    assert moved(client, layout.space("dev", "plans"), "main/plans").status_code == 302
    assert "main/plans" not in deleted_pages(client) and layout.space("dev", "plans") in deleted_pages(client)
    assert moved(client, layout.space("ops", "run"), layout.space("dev", "run")).status_code == 302
    assert client.post(f"/api/save/{layout.space('ops', 'run')}", data={"content": "# Run\n\nA new one.\n"}, headers=HOST).status_code == 200
    assert layout.space("ops", "run") not in deleted_pages(client)


def committed(wiki, rev="HEAD", space=layout.MAIN):
    """The files a commit of the space's repository changed, relative to it."""
    return set(git(wiki, "show", "--name-only", "--format=", rev, space=space).split())


def test_a_page_moved_out_of_the_main_space_takes_its_files_along(client, wiki):
    """The main space's uploads (the top _assets/) go along as a space's do:
    copied into the space the page enters, in the move's commit, the link
    re-pointed, the file kept in the main space for its other pages. A link
    to another site's _assets/ is no upload of the wiki's."""
    (wiki / layout.uploads()).mkdir(exist_ok=True)
    (wiki / layout.uploads(layout.MAIN, "photo.png")).write_bytes(b"main's photo")
    (wiki / "main/plans.md").write_text("# Plans\n\n![photo](/_assets/photo.png) ![far](https://example.com/_assets/photo.png)\n")
    commit_all(wiki, "A photo")
    assert moved(client, "main/plans", layout.space("dev", "plans")).headers["Location"] == f"/page/{layout.space('dev', 'plans')}"
    text = (wiki / layout.space("dev", "plans.md")).read_text()
    assert "![photo](/spaces/dev/_assets/photo.png)" in text and "](https://example.com/_assets/photo.png)" in text, text
    assert (wiki / layout.uploads(layout.space("dev"), "photo.png")).read_bytes() == b"main's photo"
    assert (wiki / layout.uploads(layout.MAIN, "photo.png")).read_bytes() == b"main's photo"
    assert "plans.md" in committed(wiki) and {"plans.md", layout.uploads("", "photo.png")} <= committed(wiki, space=layout.space("dev"))
    assert git(wiki, "status", "--porcelain") == "" == git(wiki, "status", "--porcelain", space=layout.space("dev"))


def test_a_folder_moved_out_of_the_main_space_takes_every_pages_files_along(client, wiki):
    """A folder's move copies what each of its pages shows, all in its one commit."""
    (wiki / layout.uploads()).mkdir(exist_ok=True)
    (wiki / layout.uploads(layout.MAIN, "a.png")).write_bytes(b"a")
    (wiki / layout.uploads(layout.MAIN, "b.png")).write_bytes(b"b")
    (wiki / "main/notes/a.md").write_text("# A\n\n![a](/_assets/a.png)\n")
    (wiki / "main/notes/b.md").write_text("# B\n\n![b](/_assets/b.png)\n")
    git(wiki, "add", "-A")
    git(wiki, "commit", "-qm", "Photos")
    out = mcp(client, "alice", "rename_page", slug="main/notes/", new_slug=layout.space("dev", "notes"))
    out = mcp(client, "alice", "rename_page", slug="main/notes/", new_slug=layout.space("dev", "notes"), confirm=confirm_of(out))
    assert (wiki / layout.space("dev", "notes/a.md")).exists(), out
    assert "](/spaces/dev/_assets/a.png)" in (wiki / layout.space("dev", "notes/a.md")).read_text()
    assert "](/spaces/dev/_assets/b.png)" in (wiki / layout.space("dev", "notes/b.md")).read_text()
    assert {layout.uploads("", "a.png"), layout.uploads("", "b.png"), "notes/a.md"} <= committed(wiki, space=layout.space("dev"))
    assert (wiki / layout.uploads(layout.MAIN, "a.png")).exists() and (wiki / layout.uploads(layout.MAIN, "b.png")).exists()


def test_a_page_takes_along_only_the_files_of_the_space_it_leaves(client, wiki):
    """A file of any other space than the one the page leaves isn't copied:
    its link stays as it was, and nothing of that space is written."""
    for f in (layout.uploads(layout.MAIN, "m.png"), layout.uploads(layout.space("ops"), "o.png"), layout.uploads(layout.space("dev"), "d.png")):
        (wiki / f).parent.mkdir(parents=True, exist_ok=True)
        (wiki / f).write_bytes(f.encode())
    shows = "![m](/_assets/m.png) ![o](/spaces/ops/_assets/o.png) ![d](/spaces/dev/_assets/d.png)\n"
    (wiki / layout.space("dev", "plans.md")).write_text("# Plans\n\n" + shows)
    (wiki / "main/plans.md").write_text("# Plans\n\n" + shows)
    for space in (layout.MAIN, layout.space("ops"), layout.space("dev")):
        commit_all(wiki, "Photos", space)
    assert moved(client, layout.space("dev", "plans"), layout.own("alice", "plans")).status_code == 302
    assert (wiki / layout.own("alice", "plans.md")).read_text() == "# Plans\n\n" + shows.replace("/spaces/dev/", "/spaces/~alice/")
    assert sorted(p.name for p in (wiki / layout.uploads(layout.own("alice"))).iterdir()) == ["d.png"]
    assert moved(client, "main/plans", layout.space("ops", "plans")).status_code == 302
    assert (wiki / layout.space("ops", "plans.md")).read_text() == "# Plans\n\n" + shows.replace(layout.upload_url(layout.MAIN, "m.png"), layout.upload_url("ops", "m.png"))
    assert sorted(p.name for p in (wiki / layout.uploads(layout.space("ops"))).iterdir()) == ["m.png", "o.png"]
    assert not (wiki / layout.uploads(layout.space("ops"), "d.png")).exists()


def test_a_move_whose_files_cant_go_along_is_refused_before_anything_is_written(client, wiki):
    """Where a copy can't be made (something in the way where it would go:
    a file where the uploads' folder is, a folder under the file's name),
    the move is refused, naming what is in the way in the space the page
    would enter, and nothing is written: the page stays, no commit."""
    (wiki / layout.uploads()).mkdir(exist_ok=True)
    (wiki / layout.uploads(layout.MAIN, "photo.png")).write_bytes(b"main's photo")
    (wiki / "main/plans.md").write_text("# Plans\n\n![photo](/_assets/photo.png)\n")
    (wiki / "main/notes/a.md").write_text("# A\n\n![photo](/_assets/photo.png)\n")
    (wiki / layout.uploads(layout.space("ops"))).write_text("not a folder")
    (wiki / layout.uploads(layout.space("dev"), "photo.png")).mkdir(parents=True)
    (wiki / layout.uploads(layout.space("dev"), "photo.png/x")).write_text("in the way")
    spaces = (layout.MAIN, layout.space("ops"), layout.space("dev"))
    for space in spaces:
        commit_all(wiki, "Photos", space)
    heads = [git(wiki, "rev-parse", "HEAD", space=space) for space in spaces]
    for to, way in ((layout.space("ops", "plans"), layout.uploads(layout.space("ops"))), (layout.space("dev", "plans"), layout.uploads(layout.space("dev"), "photo.png"))):
        said = refused(client, moved(client, "main/plans", to))
        assert said and way in said, (to, said)
        assert (wiki / "main/plans.md").exists() and not (wiki / f"{to}.md").exists()
    out = mcp(client, "alice", "rename_page", slug="main/plans", new_slug=layout.space("ops", "plans"))
    out = mcp(client, "alice", "rename_page", slug="main/plans", new_slug=layout.space("ops", "plans"), confirm=confirm_of(out))
    assert layout.uploads(layout.space("ops")) in out and (wiki / "main/plans.md").exists(), out
    out = mcp(client, "alice", "rename_page", slug="main/notes/", new_slug=layout.space("ops", "notes"))
    out = mcp(client, "alice", "rename_page", slug="main/notes/", new_slug=layout.space("ops", "notes"), confirm=confirm_of(out))
    assert layout.uploads(layout.space("ops")) in out and (wiki / "main/notes/a.md").exists() and not (wiki / layout.space("ops", "notes")).exists(), out
    assert [git(wiki, "rev-parse", "HEAD", space=space) for space in spaces] == heads
    assert [git(wiki, "status", "--porcelain", space=space) for space in spaces] == ["", "", ""]
    # Who isn't in the space the page leaves is told what a page that isn't there tells.
    (wiki / layout.space("dev", "roadmap.md")).write_text("# Roadmap\n\n![photo](/spaces/dev/_assets/other.png)\n")
    (wiki / layout.uploads(layout.space("dev"), "other.png")).write_bytes(b"dev's")
    (wiki / layout.uploads(layout.own("erin"))).parent.mkdir(parents=True, exist_ok=True)
    (wiki / layout.uploads(layout.own("erin"))).write_text("not a folder")
    sign_in(client, "erin")
    there = rename(client, layout.space("dev", "roadmap"), layout.own("erin", "roadmap"), confirmed=layout.own("erin", "roadmap"))
    gone = rename(client, layout.space("dev", "nothere"), layout.own("erin", "roadmap"), confirmed=layout.own("erin", "roadmap"))
    assert there.status_code == gone.status_code == 404 and there.data == gone.data


def test_a_moved_pages_copies_have_their_past_in_the_new_space_alone(client, wiki):
    """From a main space bob isn't in into ops, where he is: he opens the
    copy, and its past starts at the move; the file it was copied from,
    and the commit that brought that in, stay the main space's."""
    (wiki / layout.member_list("main")).write_text("members = alice, carol:owns\n")
    (wiki / layout.uploads()).mkdir(exist_ok=True)
    (wiki / layout.uploads(layout.MAIN, "photo.png")).write_bytes(b"main's photo")
    (wiki / "main/plans.md").write_text("# Plans\n\n![photo](/_assets/photo.png)\n")
    commit_all(wiki, "The photo from the trip")
    sign_in(client, "bob")
    assert until(lambda: client.get("/page/main/plans", headers=HOST).status_code == 404)
    sign_in(client, "alice")
    assert moved(client, "main/plans", layout.space("ops", "plans")).headers["Location"] == f"/page/{layout.space('ops', 'plans')}"
    sign_in(client, "bob")
    assert client.get(layout.upload_url("ops", "photo.png"), headers=HOST).data == b"main's photo"
    assert client.get(layout.upload_url(layout.MAIN, "photo.png"), headers=HOST).status_code == 404
    for text in (client.get("/changes", headers=HOST).get_data(as_text=True), mcp(client, "bob", "history")):
        assert layout.uploads(layout.space("ops"), "photo.png") in text and "The photo from the trip" not in text, text
    log = git(wiki, "log", "--format=%s", "--", layout.uploads("", "photo.png"), space=layout.space("ops")).splitlines()
    assert log == ["Move the page ops/plans in from another space"], log


def test_the_old_name_of_a_page_renamed_inside_its_space_offers_no_restore(client, wiki):
    """A rename inside one space is no delete: the old name offers no
    Restore and is not in Deleted Pages, as a name never used isn't."""
    assert rename(client, layout.space("dev", "roadmap"), layout.space("dev", "road")).status_code == 302
    assert (wiki / layout.space("dev", "road.md")).exists()
    resp = client.get(f"/page/{layout.space('dev', 'roadmap')}", headers=HOST)
    assert "restore-deleted" not in resp.get_data(as_text=True)
    assert resp.status_code == client.get(f"/page/{layout.space('dev', 'nothere')}", headers=HOST).status_code
    assert layout.space("dev", "roadmap") not in deleted_pages(client)


# ── What a move says to whom ────────────────────────────────────────────────

SUMMARY = "ocelot reasons"        # the mover's words, which no move between spaces keeps
SOURCE = "https://example.com/ocelot"
OUT = say.moved_out_page(layout.space("ops", "run"))
IN = say.MOVED_IN
AWAY = say.page_moved_away(layout.space("ops", "run"))      # the move's commit in ops,
HERE = say.page_moved_here(layout.space("dev", "run"))      # and in dev


def row_of(text, sha):
    """The line of a list of the history tool's that names the commit sha
    ("" for none), a list of all changes as sha@space."""
    return next((line for line in text.splitlines() if re.search(rf"(?:^|\| ){sha[:7]}(?:@\S+)? \|", line)), "")


# What a row of Changes says, a watched page's after its mark "new".
CHANGES_WHAT = r'<span class="changes-what">(?:<span class="changes-new"[^>]*>new</span> )?([^<]*)</span>'


def what_said(client, who, access, sha):
    """What the move sha says to who (signed in) and to their connection
    access, at every door that shows a commit's words: Changes and the
    watched changes, the old name's and the new name's history, a version's
    diff and the history tool's lists and versions."""
    said = {}
    for query in ("", "?watched=1"):
        body = client.get(f"/changes{query}", headers=HOST).get_data(as_text=True)
        said["changes" + query] = re.findall(CHANGES_WHAT + r'(?: <span class="changes-who">(.*?)</span></span>)?', body)
    for slug in (layout.space("ops", "run"), layout.space("dev", "run")):
        resp = client.get(f"/history/{slug}", headers=HOST)
        said["history " + slug] = (resp.status_code, re.findall(r'<span class="hist-what">(.*?)</span><span class="hist-counts">', resp.get_data(as_text=True)))
        resp = client.get(f"/diff/{slug}/{sha}", headers=HOST)
        said["diff " + slug] = (resp.status_code, re.findall(r'<p class="version-where">([^<]*)<', resp.get_data(as_text=True)))
        said["tool " + slug] = row_of(mcp_as(client, access, "history", slug=slug), sha)
        said["tool version " + slug] = mcp_as(client, access, "history", slug=slug, version=sha).split("\n")[0]
    for filtered in ({}, {"watched": True}):
        said["tool changes " + str(filtered)] = row_of(mcp_as(client, access, "history", **filtered), sha)
    return said


def mcp_as(client, access, tool, **args):
    return errors(client, access, tool, **args)[0]


def test_a_move_says_where_it_went_only_to_who_sees_both_spaces(client, wiki):
    """alice's assistant moves run from ops to dev with a summary and a
    source. bob, in ops alone, reads at every door that the page moved out
    of his space, in Zonewiki's words; carol, in dev alone, that it moved in
    from another space; neither reads the summary or the source, or the
    other space. A connection of alice's given one of the two spaces reads,
    byte for byte, what one in that space alone reads; erin, in neither,
    and her connection read nothing of it; alice, who sees both, reads
    where it went. No repository keeps the summary, the source or the other
    space's name."""
    for who, folder in (("bob", layout.space("ops")), ("carol", layout.space("dev")), ("alice", layout.space("ops")), ("alice", layout.space("dev")),
                        ("erin", "main/notes")):
        sign_in(client, who)
        assert client.post("/watch", data={"folder": folder, "on": "1"}, headers=HOST).status_code == 303
    tokens = {"ops": connect(client, "alice", "alice-pw", see=["space:main", "space:ops"]),
              "dev": connect(client, "alice", "alice-pw", see=["space:main", "space:dev"])}
    sign_in(client, "alice")
    out = mcp(client, "alice", "rename_page", slug=layout.space("ops", "run"), new_slug=layout.space("dev", "run"), summary=SUMMARY, source=SOURCE)
    out = mcp(client, "alice", "rename_page", slug=layout.space("ops", "run"), new_slug=layout.space("dev", "run"), summary=SUMMARY, source=SOURCE,
              confirm=confirm_of(out))
    assert (wiki / layout.space("dev", "run.md")).exists(), out
    sha = {space: git(wiki, "log", "-1", "--format=%H", space=layout.space(space)) for space in ("ops", "dev")}   # each space's part
    for space, other in (("ops", "dev"), ("dev", "ops")):
        kept = git(wiki, "log", "-1", "--format=%B", space=layout.space(space))
        assert "ocelot" not in kept and SOURCE not in kept and not names_the_space(kept, layout.space(other)), kept
    said = {}
    for who in ("bob", "carol", "erin", "alice"):
        sign_in(client, who)
        said[who] = what_said(client, who, USERS[who][1], sha["ops" if who == "bob" else "dev"])
    # The tool's answers as each reads them, for the connections given less.
    for space, reader in (("ops", "bob"), ("dev", "carol")):
        theirs, mine = said[reader], what_said(client, "alice", tokens[space], sha[space])
        for door in theirs:
            if door.startswith("tool"):
                assert theirs[door] == mine[door], (space, door, theirs[door], mine[door])
    for who in ("bob", "carol", "erin"):
        text = json.dumps(said[who], ensure_ascii=False)
        assert SUMMARY not in text and "ocelot" not in text, (who, text)
    # What each reads, but the answers to their asking for the other
    # space's name, which they wrote themselves.
    bob = json.dumps({k: v for k, v in said["bob"].items() if layout.space("dev", "run") not in k}, ensure_ascii=False)
    carol = json.dumps({k: v for k, v in said["carol"].items() if layout.space("ops", "run") not in k}, ensure_ascii=False)
    assert layout.space("dev") not in bob and "a group" not in bob and AWAY in bob and IN not in bob and HERE not in bob, bob
    assert layout.space("ops") not in carol and "a group" not in carol and HERE in carol and OUT not in carol and AWAY not in carol, carol
    for door in ("changes", "changes?watched=1"):
        # Who moved it; that an assistant did is kept with each part (history.PartMark).
        assert AWAY in [what for what, by in said["bob"][door] if by.startswith('<span class="hist-by">alice')], said["bob"][door]
    assert said["bob"]["history ops/run"][1][0].startswith("Moved to another space"), said["bob"]
    assert said["carol"]["history dev/run"][1][-1].startswith(IN), said["carol"]
    assert AWAY in said["bob"]["tool ops/run"], said["bob"]
    assert HERE in said["carol"]["tool changes {}"], said["carol"]
    assert not [s for s in sha.values() if s[:7] in json.dumps(said["erin"])] and said["erin"]["tool changes {}"] == ""
    alice = json.dumps(said["alice"], ensure_ascii=False)
    assert "ocelot" not in alice and SOURCE not in alice and "Moved from “ops/run”" in alice and "Moved to “dev/run”" in alice, alice


def test_the_version_of_a_moves_other_part_answers_as_none(client, wiki):
    """alice moves run from ops to dev, a commit in each space's repository.
    Asked for the commit of a space they aren't in, bare or with a
    space's name, at the diff, the revision and the history tool, bob,
    carol and erin are answered as for a version there is none of."""
    ops, dev = layout.space("ops"), layout.space("dev")
    assert moved(client, f"{ops}/run", f"{dev}/run").status_code == 302
    none = "ab" * 20
    for who, unseen in (("bob", dev), ("carol", ops), ("erin", dev), ("erin", ops)):
        sign_in(client, who)
        sha = git(wiki, "rev-parse", "HEAD", space=unseen)

        def told(slug, door, version):
            if door == "tool":
                answer = mcp(client, who, "history", slug=slug, version=version)
            else:
                resp = client.get(f"/{door}/{slug}/{version}", headers=HOST)
                answer = f"{resp.status_code} {resp.get_data(as_text=True)}"
            for asked_for in (sha, none):
                answer = answer.replace(asked_for, "SHA").replace(asked_for[:7], "SHA")
            return answer

        for slug in (f"{ops}/run", f"{dev}/run", "main/plans"):
            for at in ("", f"@{unseen}", f"@{layout.MAIN}"):
                for door in ("diff", "revision", "tool"):
                    assert told(slug, door, sha + at) == told(slug, door, none + at), (who, slug, door, at)


def test_a_public_wikis_visitor_reads_a_move_in_zonewikis_words(client, wiki, monkeypatch):
    """A visitor of a public wiki, in the main space alone, reads plans'
    move to dev and run's from ops to the main space as anyone in one of
    the two spaces does: not the summary, not the other space."""
    for slug, new in (("main/plans", layout.space("dev", "plans")), (layout.space("ops", "run"), "main/run")):
        out = mcp(client, "alice", "rename_page", slug=slug, new_slug=new, summary=SUMMARY)
        out = mcp(client, "alice", "rename_page", slug=slug, new_slug=new, summary=SUMMARY, confirm=confirm_of(out))
        assert (wiki / f"{new}.md").exists(), out
    monkeypatch.setattr(settings, "ENV", {"ZONE_PUBLIC": "view"})
    client.post("/logout", headers=HOST)
    texts = [client.get(path, headers=HOST) for path in ("/history/main/plans", "/history/main/run")]
    assert [r.status_code for r in texts] == [200, 200]
    texts = [r.get_data(as_text=True) for r in texts]
    what = [re.findall(r'<span class="hist-what">(.*?)</span>', t) for t in texts]
    assert what[0][0].startswith("Moved to another space") and what[1][0].startswith("Moved in from another space"), what
    for text in texts:
        assert SUMMARY not in text and not names_the_space(text, layout.space("dev")) and not names_the_space(text, layout.space("ops")), text


def test_a_moved_pages_links_name_no_space_its_new_readers_dont_all_see(client, wiki):
    """run's relative links, re-based where it goes: one to a page of ops,
    which not all of dev sees, keeps the words it had and leads to no page
    there, naming no space; one to the main space or to dev reaches the
    same page from where run is now."""
    (wiki / layout.space("ops", "sib.md")).write_text("# Sib\n")
    text = "# Run\n\n[sib](sib) [md](sib.md) [also](./sib) [plans](../main/plans) [road](../dev/roadmap.md)\n"
    assert client.post(f"/api/save/{layout.space('ops', 'run')}", data={"content": text}, headers=HOST).status_code == 200
    assert moved(client, layout.space("ops", "run"), layout.space("dev", "run")).status_code == 302
    got = (wiki / layout.space("dev", "run.md")).read_text()
    assert got == "# Run\n\n[sib](../sib) [md](../sib.md) [also](.././sib) [plans](../main/plans) [road](../dev/roadmap.md)\n", got
    sign_in(client, "carol")
    body = client.get(f"/page/{layout.space('dev', 'run')}", headers=HOST).get_data(as_text=True)
    assert "ops" not in body.split('<article', 1)[1].split('</article>', 1)[0]


def names_the_space(text, folder):
    """Whether text names the space folder: as a path, a word of its own
    (between tags, spaces or quotes, at a sentence's end), or as @folder.
    Not as a part of another word (the build's "0.9.0-dev")."""
    words = (f"{folder}/", f">{folder}<", f" {folder} ", f" {folder}.", f" {folder},", f"@{folder}",
             f"“{folder}”", f'"{folder}"', f"&#34;{folder}&#34;", f"&quot;{folder}&quot;", f"'{folder}'", f"&#39;{folder}&#39;")
    return any(w in text for w in words)


def review_changes(client, who, query=""):
    sign_in(client, who)
    return client.get(f"/changes{query}", headers=HOST).get_data(as_text=True)


def review_history(client, who, slug):
    sign_in(client, who)
    return client.get(f"/history/{slug}", headers=HOST).get_data(as_text=True)


def changes_what(body):
    return [html.unescape(w) for w in re.findall(CHANGES_WHAT, body)]


def test_the_outside_filter_doesnt_tell_a_one_space_reader_which_move_had_a_source(client, wiki):
    """bob, in ops alone, filters the changes to those with text from
    outside. Of two moves out of ops, one given a source, one not, he
    can't tell which had one: neither space's part keeps it, so the filter
    finds neither, for alice in both spaces too. A rename inside ops keeps
    its source: the filter finds it for who is in ops, not for carol."""
    (wiki / layout.space("ops", "other.md")).write_text("# Other\n")
    commit_all(wiki, "Other", layout.space("ops"))
    for slug, more in (("run", {"source": SOURCE}), ("other", {})):
        out = mcp(client, "alice", "rename_page", slug=layout.space("ops", slug), new_slug=layout.space("dev", slug), summary=SUMMARY, **more)
        mcp(client, "alice", "rename_page", slug=layout.space("ops", slug), new_slug=layout.space("dev", slug), summary=SUMMARY,
            confirm=confirm_of(out), **more)
    with_source, without = git(wiki, "log", "-2", "--format=%H", space=layout.space("ops")).split()[::-1]
    tool = mcp(client, "bob", "history", outside=True)
    web = review_changes(client, "bob", "?outside=1")
    assert with_source[:7] not in tool and without[:7] not in tool, tool
    assert "Move the page" not in web and "ops/run" not in web and "ops/other" not in web, web
    hers = mcp(client, "alice", "history", outside=True)
    assert with_source[:7] not in hers and without[:7] not in hers, hers
    (wiki / layout.space("ops", "third.md")).write_text("# Third\n")
    commit_all(wiki, "Third", layout.space("ops"))
    mcp(client, "alice", "rename_page", slug=layout.space("ops", "third"), new_slug=layout.space("ops", "fourth"), summary=SUMMARY, source=SOURCE)
    inside = git(wiki, "log", "-1", "--format=%H", space=layout.space("ops"))
    for who, finds in (("alice", True), ("bob", True), ("carol", False)):
        tool, web = mcp(client, who, "history", outside=True), review_changes(client, who, "?outside=1")
        assert (row_of(tool, inside) != "") == finds == ("ops/fourth" in web), (who, tool)


def test_hand_made_commits_are_read_by_who_sees_their_space_alone(client, wiki):
    """A move made in the wiki's folder is a commit in each of the two
    repositories, here with an add beside it in ops, and more there: a task
    file changed, a merge. Whoever sees a space reads its commits, as they
    were written, the other space's page they name too; of the other's
    commits they read nothing,
    not a word, a Source, an assistant's name nor one to filter by, in
    Changes, a page's history and the tool: carol in dev, bob in ops, erin
    in neither."""
    ops, dev = layout.space("ops"), layout.space("dev")
    sign_in(client, "alice")
    ref = client.post("/tasks/new-list", data={"name": "ol", "for": "group:ops"}, headers=HOST).headers["Location"].split("list=")[-1]
    assert client.post("/api/tasks", json={"title": "Plain one", "list": ref}, headers=HOST).status_code == 201
    (wiki / dev / "run.md").write_bytes((wiki / ops / "run.md").read_bytes())
    commit_all(wiki, f"Took {ops}/run in, wombat reasons\n\nAssistant: wombat helper\nSource: https://example.com/wombat", dev)
    git(wiki, "rm", "-q", "run.md", space=ops)
    (wiki / ops / "later.md").write_text("# Later\n")
    commit_all(wiki, f"Let run go to {dev}/run, ocelot reasons\n\nAssistant: ocelot helper\nSource: https://example.com/ocelot", ops)
    tasks = next(f for f in git(wiki, "ls-files", space=ops).split() if f.startswith("_tasks/") and f.endswith("/tasks.json"))
    (wiki / ops / tasks).write_text((wiki / ops / tasks).read_text() + "\n")
    commit_all(wiki, "Tidy the ocelot tasks", ops)
    base = git(wiki, "rev-parse", "--abbrev-ref", "HEAD", space=ops)
    git(wiki, "checkout", "-qb", "side", space=ops)
    (wiki / ops / "hush.md").write_text("# Hush\n")
    commit_all(wiki, "Side, ocelot", ops)
    git(wiki, "checkout", "-q", base, space=ops)
    git(wiki, "merge", "-q", "--no-ff", "side", "-m", "Merge the ocelot side", space=ops)

    def seen(who, page):
        return {"changes": review_changes(client, who), "history": review_history(client, who, page), "tool": mcp(client, who, "history", limit=50),
                "page": mcp(client, who, "history", slug=page), "by assistant": review_changes(client, who, "?assistant=1")}
    carol, bob, erin = seen("carol", f"{dev}/run"), seen("bob", f"{ops}/later"), seen("erin", "main/plans")
    for who, theirs in (("carol", carol), ("bob", bob), ("erin", erin)):
        for word in {"carol": ("ocelot",), "bob": ("wombat",), "erin": ("ocelot", "wombat")}[who]:
            assert not [door for door, text in theirs.items() if word in text], (who, word, theirs)
    took, let = f"Took {ops}/run in, wombat reasons", f"Let run go to {dev}/run, ocelot reasons"
    assert took in changes_what(carol["changes"]) and took in carol["page"] and took in carol["tool"], carol
    assert let in changes_what(bob["changes"]) and let in bob["page"] and let in bob["tool"], bob
    assert "Tidy the ocelot tasks" in bob["tool"], bob["tool"]


def test_who_sees_neither_space_reads_a_hand_made_commit_as_written(client, wiki, monkeypatch):
    """Hand-made commits move run from ops to dev (one in each space's
    repository) and change plans in the main space's, whose message names
    the move. erin, in neither space, reads the main space's whole
    repository, so she reads its commit as it was written; of a commit
    Zonewiki wrote for alice she reads neither page's name, in Changes and
    in the page's history, nor does a public wiki's visitor; in sharing
    mode, where a message naming a page not shown isn't told, she reads
    Zonewiki's words; of ops' and dev's commits she reads nothing."""
    ops, dev = layout.space("ops"), layout.space("dev")
    (wiki / dev / "run.md").write_bytes((wiki / ops / "run.md").read_bytes())
    git(wiki, "rm", "-q", "run.md", space=ops)
    git(wiki, "commit", "-qm", f"Move {ops}/run to {dev}/run", space=ops)
    commit_all(wiki, f"Move {ops}/run to {dev}/run", space=dev)
    (wiki / layout.page(layout.MAIN, "plans.md")).write_text("# Plans\n\nThe second version.\n")
    commit_all(wiki, f"Tidy up: move {ops}/run to {dev}/run, and main/plans")
    (wiki / layout.page(layout.MAIN, "notes/a.md")).write_text("# A\n\nMore.\n")
    commit_all(wiki, f"Tidy more: move {ops}/run to {dev}/run", layout.MAIN, FOR_ALICE)
    tool = mcp(client, "erin", "history")
    web = review_changes(client, "erin")
    assert f"| Move {ops}/run to {dev}/run |" not in tool and f"Move {ops}/run to {dev}/run" not in changes_what(web), tool
    row = next(line for line in tool.splitlines() if "plans" in line and "|" in line)
    assert f" | Tidy up: move {ops}/run to {dev}/run, and main/plans (by Rosa) | main/plans" in row, row
    assert f"Tidy up: move {ops}/run to {dev}/run, and main/plans" in changes_what(web), changes_what(web)
    hidden = "move a group's page"
    assert f" | Tidy more: {hidden} (by alice) | main/notes/a" in tool and f"Tidy more: {hidden}" in changes_what(web), tool
    assert f"@{ops}" not in tool and f"@{dev}" not in tool, tool

    def newest(slug):
        body = client.get(f"/history/{slug}", headers=HOST).get_data(as_text=True)
        return html.unescape(re.search(r'<span class="hist-what">([^<]*)<', body)[1])

    assert newest("main/plans") == f"Tidy up: move {ops}/run to {dev}/run, and main/plans"
    assert newest("main/notes/a") == f"Tidy more: {hidden}"
    client.set_cookie("zone-sharing", "1")
    shared = changes_what(client.get("/changes", headers=HOST).get_data(as_text=True))
    assert {"Update main/plans", "Update main/notes/a"} <= set(shared), shared
    assert not [w for w in shared if f"{ops}/run" in w or f"{dev}/run" in w or "Tidy" in w], shared
    assert newest("main/plans") == "Edited"
    client.delete_cookie("zone-sharing")
    monkeypatch.setattr(settings, "ENV", {"ZONE_PUBLIC": "view"})
    client.post("/logout", headers=HOST)
    assert newest("main/plans") == f"Tidy up: {hidden}"


def test_an_odd_name_in_a_hand_made_commit_reads_as_written(client, wiki):
    """A hand-made commit in the main space's repository changes plans, and
    its message names a page of ops whose name has quotes, parentheses and
    a comma (that page's own commits are in ops' repository): carol, in
    dev and the main space, reads plans' commit as it was written, the name
    whole on one line, in Changes and the tool; one Zonewiki wrote for
    alice doesn't name it so; of ops' own commits she reads nothing."""
    ops = layout.space("ops")
    name = "(ocelot) in “a” 'b' \"c\", one"
    (wiki / ops / f"{name}.md").write_text("# X\n")
    commit_all(wiki, "Odd", space=ops)
    (wiki / ops / f"{name}.md").write_text("# X\n\nMore.\n")
    commit_all(wiki, f"Edit {ops}/{name}", space=ops)
    (wiki / layout.page(layout.MAIN, "plans.md")).write_text("# Plans\n\nThe second version.\n")
    commit_all(wiki, f"Edit {ops}/{name} and main/plans")
    (wiki / layout.page(layout.MAIN, "notes/a.md")).write_text("# A\n\nMore.\n")
    commit_all(wiki, f"Edit {ops}/{name} and main/notes/a", layout.MAIN, FOR_ALICE)
    tool = mcp(client, "carol", "history")
    web = review_changes(client, "carol")
    hist = review_history(client, "carol", "main/plans")
    own = f"Edit {ops}/{name}"            # ops' second commit, as written
    assert own not in changes_what(web) and f" | {own} | " not in tool and "Odd" not in tool + web, (changes_what(web)[:3], tool)
    said = f"Edit {ops}/{name} and main/plans"
    assert said in changes_what(web) and f" | {said} (by Rosa) | main/plans" in tool, (changes_what(web)[:2], tool)
    assert " | Edit a group's page (by alice) | main/notes/a" in tool and "Edit a group's page" in changes_what(web), tool
    assert "ocelot" not in tool.replace(said, "") + " ".join(changes_what(web)).replace(said, ""), tool
    assert said in html.unescape(hist) and f"@{ops}" not in tool, tool


@pytest.mark.parametrize("name", ["Plan (wombat)", "Layoffs to wombat", "Plan and wombat", "Plan, wombat", "Plan. wombat", "(wombat) plan"])
def test_a_summary_lands_without_any_of_another_spaces_odd_name(client, wiki, name):
    """alice's assistant names a page of ops, its name with a word or a
    sign a message goes on with, in its summary or as its source, in the
    main space: nothing of the name lands there, so neither erin, in the
    main space alone, nor a clone reads it, nor an undo that quotes it."""
    ops = layout.space("ops")
    sign_in(client, "alice")
    assert client.post(f"/api/save/{ops}/{quote(name)}", data={"content": "# X\n"}, headers=HOST).status_code == 200
    assert (wiki / ops / f"{name}.md").exists()
    before = git(wiki, "rev-parse", "HEAD")
    mcp(client, "alice", "append_to_page", slug="main/plans", content="One.", summary=f"Taken from {ops}/{name}")
    mcp(client, "alice", "append_to_page", slug="main/plans", content="Two.", source=f"{ops}/{name}")
    mcp(client, "alice", "delete_page", slug="main/notes/a", summary=f"Now in {ops}/{name}")
    out = mcp(client, "alice", "undo_changes", versions=[f"{git(wiki, 'rev-parse', 'HEAD')}@{layout.MAIN}"])
    assert "Undone" in out, out
    landed = git(wiki, "log", f"{before}..HEAD", "--format=%B")
    read = {"tool": mcp(client, "erin", "history"), "changes": " | ".join(changes_what(review_changes(client, "erin"))),
            "page": review_history(client, "erin", "main/plans")}
    assert "Append to main/plans: Taken from" in read["tool"], read["tool"]
    told = [line for text in (landed, *read.values()) for line in text.splitlines() if "wombat" in line]
    assert not told, told


def test_an_odd_old_name_reads_on_one_line_in_the_move_out_line(client, wiki):
    """alice moves a page of ops whose name has quotes and markup to dev:
    bob, in ops alone, reads its old name in the line, escaped in the
    browser and as it is in the tool, and not where it went. (A name with a
    line break is no one's to see: cleanPath.)"""
    ops = layout.space("ops")
    name = "say “<b>hi” & bye"
    (wiki / ops / f"{name}.md").write_text("# X\n")
    commit_all(wiki, "Odd", ops)
    sign_in(client, "alice")
    moved(client, f"{ops}/{name}", layout.space("dev", "x-marks"))
    assert (wiki / layout.space("dev", "x-marks.md")).exists()
    want = say.page_moved_away(f"{ops}/{name}")
    web = review_changes(client, "bob")
    assert want in changes_what(web) and "<b>hi" not in web and "x-marks" not in web, changes_what(web)
    tool = mcp(client, "bob", "history")
    assert f"| {want} (by alice) | {ops}/{name}\n" in tool and "x-marks" not in tool, tool


def test_a_page_moved_beyond_the_main_space_leaves_no_link_to_it(client, wiki):
    """With the main space's list alice and carol, alice moves notes/b,
    whose wikilink and relative link lead to plans, into ops, where bob
    isn't in the main space: what not every reader of ops sees is linked
    no more, the wikilink its words, the relative link one that leads to
    no page, the same text for everyone."""
    (wiki / "main/notes/b.md").write_text("# B\n\nSee [[plans]] and [the plans](../plans).\n")
    commit_all(wiki, "Links")
    (wiki / layout.member_list("main")).write_text("members = alice, carol:owns\n")
    sign_in(client, "bob")
    assert until(lambda: client.get("/page/main/plans", headers=HOST).status_code == 404)
    sign_in(client, "alice")
    assert moved(client, "main/notes/b", layout.space("ops", "b")).status_code == 302
    assert (wiki / layout.space("ops", "b.md")).read_text() == "# B\n\nSee plans and [the plans](../plans).\n"
    hers = client.get(f"/page/{layout.space('ops', 'b')}", headers=HOST).get_data(as_text=True)
    assert hers.split("<article", 1)[1].split("</article>", 1)[0].count("/page/main/plans") == 0, hers
    sign_in(client, "bob")
    his = client.get(f"/page/{layout.space('ops', 'b')}", headers=HOST).get_data(as_text=True)
    assert "/page/main/plans" not in his and "ops/" not in his.split("<article", 1)[1].split("</article>", 1)[0]


def test_a_commit_of_tasks_she_sees_part_of_keeps_the_assistants_summary_from_her(client, wiki):
    """alice's assistant tags a task of the ops list and one of the main
    space's list in one commit, with a summary. carol, in dev and the main
    space, doesn't see the ops list's file: she reads the commit in
    Zonewiki's words, without the summary."""
    sign_in(client, "alice")
    assert client.post("/tasks/new-list", data={"name": "team"}, headers=HOST).status_code == 302
    resp = client.post("/tasks/new-list", data={"name": "ol", "for": "group:ops"}, headers=HOST)
    assert resp.status_code == 302, resp.headers
    ref = resp.headers["Location"].split("list=")[-1]
    a = client.post("/api/tasks", json={"title": "Plain one", "list": ref}, headers=HOST).get_json()
    b = client.post("/api/tasks", json={"title": "Plain two", "list": "team"}, headers=HOST).get_json()
    out = mcp(client, "alice", "update_task", ids=[a["id"], b["id"]], add_tags=["x"], summary=SUMMARY)
    assert "Tags changed on 2" in out, out
    files = git(wiki, "show", "--name-only", "--format=", "HEAD").split() + git(wiki, "show", "--name-only", "--format=", "HEAD", space=layout.space("ops")).split()
    assert any(f.startswith("_tasks/lists/ol/") for f in files) and any(f.startswith("_tasks/lists/team/") for f in files), files
    web = changes_what(review_changes(client, "carol"))
    tool = mcp(client, "carol", "history")
    assert "ocelot" not in json.dumps(web, ensure_ascii=False) + tool, (web[:2], tool[:600])
    assert web.count(say.CHANGE_TASKS) == 1, web[:3]   # the main space's part; its second's order is the feed's


def test_a_delete_beside_an_add_out_of_sight_is_no_move(client, wiki):
    """Commits made in git at once delete a page of ops (in its repository)
    and make an unrelated one in dev (in dev's), one message for both:
    bob, in ops alone, reads a delete, carol, in dev alone, a new page;
    neither reads of a move, which would tell of a page out of their
    sight."""
    ops, dev = layout.space("ops"), layout.space("dev")
    time.sleep(1.1)             # /changes orders the repositories' commits by the second (wave2.txt, Y08)
    (wiki / ops / "other.md").write_text("# Other\n\nThe words of ops, long enough to be a page.\n")
    commit_all(wiki, "Other", space=ops)
    time.sleep(1.1)
    git(wiki, "rm", "-q", "other.md", space=ops)
    git(wiki, "commit", "-qm", "Both", space=ops)
    (wiki / dev / "fresh.md").write_text("# Fresh\n\nNothing like it at all, in dev alone.\n")
    commit_all(wiki, "Both", space=dev)
    # Each repository's commit names only its own space's page: its words are shown as made.
    for who, first, out_of_sight in (("bob", ("Both", f"{ops}/other"), dev), ("carol", ("Both", f"{dev}/fresh"), ops)):
        body = review_changes(client, who)
        assert changes_what(body)[0] == first[0], (who, changes_what(body))
        row = body.split('<span class="changes-what">', 2)[1]
        assert first[1] in row and f"{out_of_sight}/" not in body and "Mov" not in row, (who, row)


# ── New pages ───────────────────────────────────────────────────────────────

def test_a_link_to_a_page_that_isnt_there_offers_its_space_where_she_writes(client, wiki):
    """A link's path names the space its new page is made in: one she
    writes in opens the editor, one she isn't in is no page."""
    assert client.get(f"/page/{layout.space('dev', 'new-thing')}", headers=HOST).status_code in (200, 302)
    sign_in(client, "erin")
    assert client.get(f"/page/{layout.space('dev', 'new-thing')}", headers=HOST).status_code == 404
    assert client.get(f"/edit/{layout.space('dev', 'new-thing')}", headers=HOST).status_code == 404


# ── A main space everyone isn't in ─────────────────────────────────────────

def test_a_narrowed_main_space_is_moved_into_and_out_of_by_its_people_alone(client, wiki):
    """With the main space's list alice and carol, erin moves nothing into
    it or out of it, and is offered none of it; alice is asked, the
    question naming the main space's people."""
    (wiki / layout.member_list("main")).write_text("members = alice, carol:owns\n")
    sign_in(client, "erin")
    assert until(lambda: client.get("/page/main/plans", headers=HOST).status_code == 404)
    client.post(f"/api/save/{layout.own('erin', 'trip')}", data={"content": "# Trip\n"}, headers=HOST)
    there = refused(client, rename(client, layout.own("erin", "trip"), "main/trip", confirmed="main/trip"))
    assert there and "alice" not in there and "carol" not in there and (wiki / layout.own("erin", "trip.md")).exists()
    resp = rename(client, "main/plans", layout.own("erin", "plans"), confirmed=layout.own("erin", "plans"))
    assert resp.status_code == rename(client, "main/nothere", layout.own("erin", "plans"), confirmed=layout.own("erin", "plans")).status_code == 404
    body = client.get(f"/page/{layout.own('erin', 'trip')}", headers=HOST).get_data(as_text=True)
    assert "share_to" not in body and "Make shared…" not in body
    sign_in(client, "alice")
    assert asked(client, rename(client, "main/plans", layout.space("dev", "plans"))).startswith(
        say.gains(say.quoted("main/plans"), "@dev", "dev", say.sees("alice", "carol"), "vera")), asked(client, rename(client, "main/plans", layout.space("dev", "plans")))
    assert asked(client, rename(client, layout.space("dev", "roadmap"), "main/roadmap")).startswith(
        say.loses("vera", say.quoted(layout.space("dev", "roadmap")), "dev", space=say.MAIN, seen=say.sees("alice", "carol")))


# ── A folder's move in Changes ─────────────────────────────────────────────

def folder_moved(client, wiki, folder=layout.space("dev", "f"), to=layout.space("ops", "f")):
    """dev's folder f (p, q) moved whole to ops by alice; the move's sha."""
    (wiki / folder).mkdir(parents=True, exist_ok=True)
    (wiki / folder / "p.md").write_text("# P\n\nThe p.\n")
    (wiki / folder / "q.md").write_text("# Q\n\nThe q.\n")
    commit_all(wiki, "f", folder.split("/")[0])
    out = mcp(client, "alice", "rename_page", slug=folder + "/", new_slug=to)
    out = mcp(client, "alice", "rename_page", slug=folder + "/", new_slug=to, confirm=confirm_of(out))
    assert (wiki / to / "p.md").exists(), out
    return git(wiki, "log", "-1", "--format=%H", space=folder.split("/")[0])


def test_a_folders_move_is_one_line_in_changes_and_its_pages_come_back_one_by_one(client, wiki):
    """Of the move of f from dev to ops: carol, in dev alone, and vera, a
    viewer there, read it in Zonewiki's words, naming nothing of ops; bob,
    in ops alone, reads it moved in; erin, in neither, not at all. No row
    offers to bring it back whole: carol brings p back from Deleted Pages,
    while the pages that moved stay in ops."""
    sha = folder_moved(client, wiki)
    seen = {who: review_changes(client, who) for who in ("carol", "vera", "bob", "erin")}
    for who in ("carol", "vera"):
        assert "Move the folder dev/f/ to another space" in changes_what(seen[who]), who
        assert layout.space("ops") not in seen[who], who
    assert "Move the folder ops/f/ in from another space" in changes_what(seen["bob"]) and sha[:7] not in seen["erin"]
    assert not any("/changes/restore" in body for body in seen.values())
    sign_in(client, "carol")
    pages = deleted_pages(client)
    assert client.post(pages[layout.space("dev", "f/p")], headers=HOST).status_code == 302
    assert (wiki / layout.space("dev", "f/p.md")).read_text() == "# P\n\nThe p.\n" and not (wiki / layout.space("dev", "f/q.md")).exists()
    assert (wiki / layout.space("ops", "f/p.md")).exists() and (wiki / layout.space("ops", "f/q.md")).exists()


def test_restore_page_takes_no_folder(client, wiki):
    """restore_page of the folder f, with the version of its move out of
    dev, is a tool error that says how its pages come back, and writes
    nothing: a folder is not taken for a page."""
    sha = folder_moved(client, wiki)
    out, failed = errors(client, USERS["carol"][1], "restore_page", slug="dev/f/", version=sha[:7])
    assert failed and "is a folder" in out and "page by page" in out, out
    assert not (wiki / layout.space("dev", "f/p.md")).exists() and not (wiki / layout.space("dev", "f.md")).exists()
    assert git(wiki, "log", "-1", "--format=%H", space=layout.space("dev")) == sha
    # bob, in ops alone: dev's folder is told as a folder nowhere is.
    said = [errors(client, USERS["bob"][1], "restore_page", slug=s + "/", version=sha[:7]) for s in (layout.space("dev", "f"), layout.space("none", "f"))]
    assert said[0][1] and said[0][0].replace(layout.space("dev", "f"), layout.space("none", "f")) == said[1][0], said


def test_a_restore_of_a_whole_move_from_before_reads_as_written(client, wiki):
    """A commit Restore of a whole move made in a wiki's history before it
    was taken away (its words no longer Zonewiki's): carol, in dev, reads
    it as written in Changes and in p's history; bob, in ops alone, and
    erin, in neither, don't see it."""
    sha = folder_moved(client, wiki)
    (wiki / layout.space("dev", "f")).mkdir()
    for name in ("p", "q"):
        (wiki / layout.space("dev", f"f/{name}.md")).write_text(git(wiki, "show", f"{sha}^:f/{name}.md", space=layout.space("dev")) + "\n")
    git(wiki, "add", "-A", space=layout.space("dev"))
    subject = f"Restore dev/f/ from before {sha[:7]}"
    git(wiki, "commit", "-qm", subject, FOR_ALICE, space=layout.space("dev"))
    assert subject in changes_what(review_changes(client, "carol"))
    resp = client.get(f"/history/{layout.space('dev', 'f', 'p')}", headers=HOST)
    assert resp.status_code == 200 and subject in html.unescape(resp.get_data(as_text=True))
    for who in ("bob", "erin"):
        assert "from before" not in review_changes(client, who), who


# ── Who reads a space alone ─────────────────────────────────────────────────

def with_readers(wiki):
    """dev with erin to read it and ops with carol to read it, besides the
    groups that write there; taken up once alice's move asks of them."""
    (wiki / layout.member_list("dev")).write_text("members = @dev:writes, erin:reads\n")
    (wiki / layout.member_list("ops")).write_text("members = @ops:writes, carol:reads\n")
    time.sleep(1.1)           # a look at the spaces' files is at most once a second


def test_who_reads_a_space_is_counted_among_who_gains_and_loses_a_move(client, wiki):
    """A move names who reads alone among who gains it and who loses it, as
    anyone else: erin, who reads dev, loses roadmap when it goes to ops,
    and gains run when it comes to dev; carol, who writes in dev and reads
    ops, keeps sight of both and is named in neither."""
    with_readers(wiki)
    said = asked(client, rename(client, layout.space("dev", "roadmap"), layout.space("ops", "roadmap")))
    assert said.startswith(say.loses("erin and vera", say.quoted(layout.space("dev", "roadmap")), "dev", gains="bob")), said
    said = asked(client, rename(client, layout.space("ops", "run"), layout.space("dev", "run")))
    assert said.startswith(say.loses("bob", say.quoted(layout.space("ops", "run")), "ops", gains="erin and vera")), said


def test_a_task_given_to_who_only_reads_where_it_goes_is_said_to_count_as_no_ones(client, wiki):
    """carol's task of a list of dev goes to ops, where she only reads: the
    question says it will count as no one's there, for the task and for
    the list that takes it along, and a yes moves it; given to alice, who
    writes in both, it says nothing of the kind."""
    for space in ("dev", "ops"):
        assert client.post("/tasks/new-list", data={"name": f"{space}-todo", "for": f"group:{space}"}, headers=HOST).status_code == 302
    hers = client.post("/api/tasks", json={"title": "Sow", "list": "dev/dev-todo", "assignee": "carol"}, headers=HOST).get_json()["id"]
    mine = client.post("/api/tasks", json={"title": "Reap", "list": "ops/ops-todo", "assignee": "alice"}, headers=HOST).get_json()["id"]
    with_readers(wiki)
    no_ones = say.reads_only_no_ones("ops", "carol")
    resp = client.put(f"/api/tasks/{hers}", json={"list": "ops/ops-todo"}, headers=HOST)
    assert resp.status_code == 409 and resp.get_json()["error"].endswith(no_ones), resp.get_data(as_text=True)
    assert resp.get_json()["error"].startswith(say.loses("erin and vera", say.quoted("Sow"), "dev", gains="bob"))
    out = mcp(client, "alice", "rename_task_list", list="dev/dev-todo", new_name="ops/dev-todo")
    assert no_ones in out and say.the_list("dev-todo") in out, out
    resp = client.put(f"/api/tasks/{mine}", json={"list": "dev/dev-todo"}, headers=HOST)
    assert resp.status_code == 409 and "no one's" not in resp.get_json()["error"], resp.get_data(as_text=True)
    assert put_yes(client, hers, {"list": "ops/ops-todo"}).status_code == 200


def test_a_move_that_gives_the_task_to_another_names_whom_it_will_be_given_to(client, wiki):
    """A move that names the task's assignee in the same write (the task
    dialog's save, an undo) is asked of whom the task will be given to:
    carol's task given to alice on its way to ops says nothing of carol;
    alice's task given back to carol, who had it once, on its way to ops,
    where she only reads, says it will count as no one's."""
    for space in ("dev", "ops"):
        assert client.post("/tasks/new-list", data={"name": f"{space}-todo", "for": f"group:{space}"}, headers=HOST).status_code == 302
    hers = client.post("/api/tasks", json={"title": "Sow", "list": "dev/dev-todo", "assignee": "carol"}, headers=HOST).get_json()["id"]
    back = client.post("/api/tasks", json={"title": "Reap", "list": "dev/dev-todo", "assignee": "carol"}, headers=HOST).get_json()["id"]
    assert client.put(f"/api/tasks/{back}", json={"assignee": "alice"}, headers=HOST).status_code == 200
    with_readers(wiki)
    resp = client.put(f"/api/tasks/{hers}", json={"list": "ops/ops-todo", "assignee": "alice"}, headers=HOST)
    assert resp.status_code == 409 and "no one's" not in resp.get_json()["error"], resp.get_data(as_text=True)
    resp = client.put(f"/api/tasks/{back}", json={"list": "ops/ops-todo", "assignee": "carol"}, headers=HOST)
    assert resp.status_code == 409 and resp.get_json()["error"].endswith(say.reads_only_no_ones("ops", "carol")), resp.get_data(as_text=True)
