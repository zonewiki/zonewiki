"""Who may move a page to another space (docs/spec/users.md): whoever
writes in the space the page leaves and in the one it enters, asked first
whenever the two differ, with who will see the page and who no longer
will; no further rule for a move to fewer people, an admin's neither.
Through every door: Rename (the page's dialog and the editor's), a
folder's move, Share… and Make shared…, Move to wiki, an assistant's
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
from tests.conftest import HOST, confirm_of, move_yes, put_yes
from tests.test_narrowed import connect, errors

USERS = {name: (f"{name}-pw", f"{name}-token") for name in ("alice", "bob", "carol", "dana", "erin", "vera")}


def git(wiki, *args):
    return subprocess.run(["git", *args], cwd=wiki, capture_output=True, text=True, check=True, env=settings.GIT_ENV).stdout.strip()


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
    """Share…'s (or Make shared…'s) choices: each the name it goes to and the
    yes to its question it sends (name#digest)."""
    return [html.unescape(v) for v in re.findall(r'name="share_to" value="([^"]+)"', body)]


def dialog_error(client, resp, dialog):
    """The refusal the page's dialog (its id) comes back with, said again
    by the server ("" for none)."""
    body = client.get(resp.headers["Location"], headers=HOST).get_data(as_text=True)
    return error_in(body, dialog)


def error_in(body, dialog):
    """The refusal shown in the dialog (or the editor's rename bar) of that id."""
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
    return error_in(body, "page-rename-dialog") or error_in(body, "rename-bar")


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
    (w / "plans.md").write_text("# Plans\n\nThe first version.\n")
    (w / "notes").mkdir()
    (w / "notes/a.md").write_text("# A\n")
    (w / "notes/b.md").write_text("# B\n\nSee [[plans]].\n")
    (w / layout.space("dev")).mkdir(parents=True)
    (w / layout.space("dev", "roadmap.md")).write_text("# Roadmap\n")
    (w / layout.space("ops")).mkdir(parents=True)
    (w / layout.space("ops", "run.md")).write_text("# Run\n")
    git(w, "add", "-A")
    git(w, "commit", "-qm", "Pages")
    sign_in(client, "alice")
    return w


# ── Who may ─────────────────────────────────────────────────────────────────

def test_who_writes_in_both_moves_a_page_and_is_asked_first(client, wiki):
    resp = rename(client, "plans", layout.space("dev", "plans"))
    said = asked(client, resp)
    assert set(parse_qs(urlparse(resp.headers["Location"]).query)) == {"rename_name"}, resp.headers["Location"]
    # Who loses it, by name, and the space it goes to by its list.
    assert said.startswith(say.loses("bob, dana and erin", say.quoted("plans"), say.MAIN, space="dev", seen=say.sees("@dev"))), said
    assert (wiki / "plans.md").exists() and not (wiki / layout.space("dev", "plans.md")).exists()
    # The dialog comes back open with the question, and the form's yes is to
    # that name and that question (its digest).
    body = client.get(resp.headers["Location"], headers=HOST).get_data(as_text=True)
    assert re.fullmatch(r"spaces/dev/plans#[0-9a-f]{12}", yes_of(body)) and "Yes, move it" in body and say.loses() in body
    # A yes to another name is no yes to this one, nor is Share…'s old word,
    # the name alone, or the name with another question's digest.
    other = "spaces/dev/other#" + yes_of(body).split("#")[1]
    for wrong in (other, "share", "plans", layout.space("dev", "plans"), "spaces/dev/plans#000000000000"):
        assert asked(client, rename(client, "plans", layout.space("dev", "plans"), confirmed=wrong)), wrong
    assert (wiki / "plans.md").exists()
    resp = rename(client, "plans", layout.space("dev", "plans"), confirmed=yes_of(body))
    assert resp.headers["Location"] == "/page/spaces/dev/plans"
    assert (wiki / layout.space("dev", "plans.md")).exists() and not (wiki / "plans.md").exists()
    assert "See [[plans]]." in (wiki / "notes/b.md").read_text()          # the space it left keeps its links as they were
    # Back to more people, asked too, with who gains it.
    said = asked(client, rename(client, layout.space("dev", "plans"), "plans"))
    assert said == say.kept(say.gains(say.quoted(layout.space("dev", "plans")), "everyone and admins", say.MAIN, say.sees("@dev"), "bob, dana and erin"),
                             "dev"), said
    # Between two spaces of overlapping lists: who loses it and who gains it.
    said = asked(client, rename(client, layout.space("dev", "plans"), layout.space("ops", "plans")))
    assert said.startswith(say.loses("carol and vera", say.quoted(layout.space("dev", "plans")), "dev", gains="bob", space="ops", seen=say.sees("@ops"))), said


def test_the_question_says_the_earlier_versions_stay_with_the_space_left(client, wiki):
    """A page's history doesn't cross spaces: every kind of question says
    where its versions so far stay, to the browser and to an assistant in
    the refusal of its first try; of a folder's pages, theirs."""
    for slug, new, left in (("plans", layout.space("dev", "plans"), "the main space"),            # some lose it
                            (layout.space("dev", "roadmap"), "roadmap", "dev"),                   # some gain it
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
    assert until(lambda: (said.append(asked(client, rename(client, layout.space("dev", "roadmap"), layout.space("twin", "roadmap")))), said[-1])[1]), said
    said = said[-1]
    assert say.same() in said and said.endswith(say.kept("", "dev")), said
    out = mcp(client, "alice", "rename_page", slug="notes/", new_slug=layout.space("dev", "notes"))
    assert say.pages(2, "notes/a") in out and say.kept("", say.MAIN, many=True) in out, out


def test_an_editor_takes_a_page_from_the_others_asked_first(client, wiki):
    """No further rule for a move to fewer people: erin, an editor in no
    space, takes a page everyone sees into her own, asked first."""
    sign_in(client, "erin")
    assert say.loses(what=say.quoted("plans"), left=say.MAIN, space=say.personal("erin"), seen=say.sees("erin")) in asked(client, rename(client, "plans", layout.own("erin", "plans")))
    assert moved(client, "plans", layout.own("erin", "plans")).headers["Location"] == "/page/spaces/~/erin/plans"


def test_a_page_its_sharer_shared_and_others_changed_is_taken_back_alike(client, wiki):
    """Taking back is no rule of its own any more: alice shares a draft, bob
    changes it, and she still moves it back, asked first, as anyone who
    writes in both may."""
    client.post("/api/save/spaces/~/alice/draft", data={"content": "# Draft\n\nHers.\n"}, headers=HOST)
    assert moved(client, layout.own("alice", "draft"), "draft").headers["Location"] == "/page/draft"
    sign_in(client, "bob")
    assert client.post("/api/save/draft", data={"content": "# Draft\n\nHers, and bob's.\n"}, headers=HOST).status_code == 200
    sign_in(client, "alice")
    assert say.loses(what=say.quoted("draft")) in asked(client, rename(client, "draft", layout.own("alice", "draft")))
    assert moved(client, "draft", layout.own("alice", "draft")).headers["Location"] == "/page/spaces/~/alice/draft"
    # bob does the same with a page someone else wrote.
    sign_in(client, "bob")
    assert moved(client, "plans", layout.own("bob", "plans")).headers["Location"] == "/page/spaces/~/bob/plans"


def test_an_admin_moves_only_where_they_write(client, wiki):
    """An admin in neither space moves nothing between them: into a space
    they aren't in it reads as a space that isn't there, out of one as a
    page that isn't there, confirmed or not."""
    sign_in(client, "dana")
    there = refused(client, rename(client, "plans", layout.space("dev", "plans"), confirmed=layout.space("dev", "plans")))
    gone = refused(client, rename(client, "plans", layout.space("nothere", "plans"), confirmed=layout.space("nothere", "plans")))
    assert there and there.replace("spaces/dev/", "spaces/nothere/") == gone, (there, gone)
    resp = rename(client, layout.space("dev", "roadmap"), "roadmap", confirmed="roadmap")
    missing = rename(client, layout.space("nothere", "roadmap"), "roadmap", confirmed="roadmap")
    assert resp.status_code == missing.status_code == 404
    assert resp.get_data(as_text=True).replace("spaces/dev/", "spaces/nothere/") == missing.get_data(as_text=True)
    assert (wiki / "plans.md").exists() and (wiki / layout.space("dev", "roadmap.md")).exists()
    # Into her own, asked as anyone is.
    assert asked(client, rename(client, "plans", layout.own("dana", "plans")))


def test_who_writes_in_one_only_moves_nothing_between_them(client, wiki):
    sign_in(client, "bob")
    there = refused(client, rename(client, layout.space("ops", "run"), layout.space("dev", "run"), confirmed=layout.space("dev", "run")))
    gone = refused(client, rename(client, layout.space("ops", "run"), layout.space("nothere", "run"), confirmed=layout.space("nothere", "run")))
    assert there and there.replace("spaces/dev/", "spaces/nothere/") == gone
    sign_in(client, "carol")
    assert rename(client, layout.space("ops", "run"), "run", confirmed="run").status_code == 404
    assert (wiki / layout.space("ops", "run.md")).exists()


def test_a_viewer_moves_nothing(client, wiki):
    sign_in(client, "vera")
    for new in (layout.space("dev", "road"), "roadmap", layout.own("vera", "roadmap")):
        assert rename(client, layout.space("dev", "roadmap"), new, confirmed=new).status_code == 403, new
    assert mcp(client, "vera", "rename_page", slug=layout.space("dev", "roadmap"), new_slug="roadmap", confirm="roadmap").startswith("You can read this wiki but not change it")
    assert (wiki / layout.space("dev", "roadmap.md")).exists() and git(wiki, "status", "--porcelain") == ""


def test_a_rename_within_a_space_asks_nothing(client, wiki):
    assert rename(client, "plans", "plans-2026").headers["Location"] == "/page/plans-2026"
    assert rename(client, "notes/a", "archive/a").headers["Location"] == "/page/archive/a"
    assert rename(client, layout.space("dev", "roadmap"), layout.space("dev", "later/roadmap")).headers["Location"] == "/page/spaces/dev/later/roadmap"


def test_the_question_is_the_servers_not_the_links(client, wiki):
    """A link can't put a question of its own, in the page's dialog, the
    editor's rename bar or Move to wiki's: whatever it says, the question
    shown is the one the server puts of the name it carries."""
    fake = "Nobody new will see it: the same people see it there."
    for url in (f"/page/plans?rename_name=spaces/~/alice/plans&rename_ask={quote(fake)}",
                f"/edit/plans?rename_name=spaces/~/alice/plans&rename_ask={quote(fake)}"):
        body = client.get(url, headers=HOST).get_data(as_text=True)
        assert fake not in body, url
        assert question(body).startswith(say.loses("bob, carol, dana, erin and vera", say.quoted("plans"))), url
    # A name inside the space asks nothing, whatever the link says.
    body = client.get(f"/page/plans?rename_name=plans-2026&rename_ask={quote(fake)}", headers=HOST).get_data(as_text=True)
    assert fake not in body and not question(body) and 'name="confirmed"' not in body
    note = note_of(client, "Standup")
    body = client.get(f"/page/{note}?promote_to=spaces/dev/standup&promote_ask={quote(fake)}", headers=HOST).get_data(as_text=True)
    assert fake not in body and question(body) == say.kept(say.gains(say.quoted(note), "@dev", "dev", say.sees("alice"), "carol and vera"), say.personal("alice"))
    body = client.get(f"/page/{note}?promote_to=spaces/~/alice/standup&promote_ask={quote(fake)}", headers=HOST).get_data(as_text=True)
    assert fake not in body and not question(body) and 'name="confirmed"' not in body


def test_a_refusal_is_the_servers_not_the_links(client, wiki):
    """Nor can a link put a refusal of its own in the rename dialog, the
    editor's rename bar or Move to wiki's: what a dialog refuses is said
    again from the name the redirect carries, and the page to link from
    typed is in its field alone, never in a sentence."""
    fake = "Nobody new will see it: the same people see it there."
    note = note_of(client, "Standup")
    for url in (f"/page/plans?rename_name=plans-2026&rename_error={quote(fake)}", f"/edit/plans?rename_name=plans-2026&rename_error={quote(fake)}",
                f"/page/{note}?promote_to=standup&promote_error={quote(fake)}"):
        body = client.get(url, headers=HOST).get_data(as_text=True)
        assert fake not in body and not error_in(body, "page-rename-dialog") and not error_in(body, "page-promote-dialog"), url
    body = client.get("/page/plans?rename_name=spaces/dev/roadmap", headers=HOST).get_data(as_text=True)
    assert error_in(body, "page-rename-dialog") == 'A page named "spaces/dev/roadmap" already exists', body
    body = client.get("/edit/plans?rename_name=spaces/dev/roadmap", headers=HOST).get_data(as_text=True)
    assert error_in(body, "rename-bar") == 'A page named "spaces/dev/roadmap" already exists', body
    body = client.get(f"/page/{note}?promote_to=standup&promote_link={quote(fake)}", headers=HOST).get_data(as_text=True)
    assert error_in(body, "page-promote-dialog") == "There is no page of that name to link from", body


def test_a_yes_is_to_the_question_it_answers(client, wiki):
    """A yes carries its question's digest: a member list changed between
    the question and the yes asks again, in the rename dialog, Share… and
    an assistant's rename_page, and so does a page put into a folder
    since; the yes to the new question moves."""
    said = move_yes(client, "plans", layout.space("dev", "plans"))
    choice = share_choices(client.get("/page/plans", headers=HOST).get_data(as_text=True))[0]
    told = confirm_of(mcp(client, "alice", "rename_page", slug="plans", new_slug=layout.space("dev", "plans")))
    assert said.startswith("spaces/dev/plans#") and choice == said == told, (said, choice, told)
    (wiki / layout.member_list("main")).write_text("members = alice, bob, carol:owns\n")
    assert until(lambda: asked(client, rename(client, "plans", layout.space("dev", "plans"))).startswith(say.loses("bob", say.quoted("plans"))))
    resp = rename(client, "plans", layout.space("dev", "plans"), confirmed=said)
    assert asked(client, resp).startswith(say.loses("bob")), resp.headers["Location"]
    resp = client.post("/rename/plans", data={"from": "page", "share_to": choice}, headers=HOST)
    assert asked(client, resp).startswith(say.loses("bob")), resp.headers["Location"]
    out = mcp(client, "alice", "rename_page", slug="plans", new_slug=layout.space("dev", "plans"), confirm=told)
    assert out.startswith(say.not_moved(say.loses("bob"))) and confirm_of(out) != told, out
    assert (wiki / "plans.md").exists()
    assert "Renamed page" in mcp(client, "alice", "rename_page", slug="plans", new_slug=layout.space("dev", "plans"), confirm=confirm_of(out))
    # A folder: a page put into it since was never asked about.
    told = confirm_of(mcp(client, "alice", "rename_page", slug="notes/", new_slug=layout.space("dev", "notes")))
    (wiki / "notes/c.md").write_text("# C\n")
    assert until(lambda: say.pages(3) in mcp(client, "alice", "rename_page", slug="notes/", new_slug=layout.space("dev", "notes")))
    out = mcp(client, "alice", "rename_page", slug="notes/", new_slug=layout.space("dev", "notes"), confirm=told)
    assert out.startswith(say.not_moved()) and say.pages(3) in out and (wiki / "notes/c.md").exists(), out
    out = mcp(client, "alice", "rename_page", slug="notes/", new_slug=layout.space("dev", "notes"), confirm=confirm_of(out))
    assert (wiki / layout.space("dev", "notes/c.md")).exists(), out


# ── An assistant ────────────────────────────────────────────────────────────

def test_rename_page_is_told_the_question_and_confirms_the_name(client, wiki):
    out = mcp(client, "alice", "rename_page", slug="plans", new_slug=layout.space("dev", "plans"))
    said = confirm_of(out)
    assert out.startswith(say.not_moved(say.loses("bob, dana and erin", say.quoted("plans")))) and re.fullmatch(r"spaces/dev/plans#[0-9a-f]{12}", said), out
    for wrong in ("spaces/dev/other#" + said.split("#")[1], layout.space("dev", "plans"), "spaces/dev/plans#000000000000"):
        assert say.NOT_MOVED in mcp(client, "alice", "rename_page", slug="plans", new_slug=layout.space("dev", "plans"), confirm=wrong), wrong
    assert (wiki / "plans.md").exists()
    out = mcp(client, "alice", "rename_page", slug="plans", new_slug=layout.space("dev", "plans"), confirm=said)
    assert "Renamed page" in out and (wiki / layout.space("dev", "plans.md")).exists()
    # To more people it asks as well: one rule both ways.
    out = mcp(client, "alice", "rename_page", slug=layout.space("dev", "plans"), new_slug="plans")
    assert say.NOT_MOVED in out and say.new_to_it("bob, dana and erin") in out and (wiki / layout.space("dev", "plans.md")).exists()
    # A folder: every page of it, asked once.
    out = mcp(client, "alice", "rename_page", slug="notes/", new_slug=layout.space("dev", "notes"))
    said = confirm_of(out)
    assert say.NOT_MOVED in out and say.pages(2) in out and said.startswith("spaces/dev/notes#") and (wiki / "notes/a.md").exists()
    assert say.NOT_MOVED in mcp(client, "alice", "rename_page", slug="notes/", new_slug=layout.space("dev", "notes"), confirm="spaces/ops/notes#" + said.split("#")[1])
    out = mcp(client, "alice", "rename_page", slug="notes/", new_slug=layout.space("dev", "notes"), confirm=said)
    assert (wiki / layout.space("dev", "notes/a.md")).exists() and not (wiki / "notes").exists(), out
    # Inside one space nothing is asked.
    assert "Renamed page" in mcp(client, "alice", "rename_page", slug=layout.space("dev", "roadmap"), new_slug=layout.space("dev", "road"))


def test_a_folder_moved_into_several_spaces_is_asked_once_naming_each(client, wiki):
    """A folder whose pages land in dev and in ops: one question, each space
    with its own pages and who loses them; one yes moves them all."""
    for page in ("foo/dev/a.md", "foo/ops/b.md"):
        (wiki / page).parent.mkdir(parents=True, exist_ok=True)
        (wiki / page).write_text("# Page\n")
    git(wiki, "add", "-A")
    git(wiki, "commit", "-qm", "foo")
    out = mcp(client, "alice", "rename_page", slug="foo/", new_slug="spaces")
    assert out.startswith(say.not_moved()) and confirm_of(out).startswith("spaces#"), out
    assert say.loses("bob, dana and erin", say.quoted("foo/dev/a"), say.MAIN, space="dev", seen=say.sees("@dev")) in out, out
    assert say.loses("carol, dana, erin and vera", say.quoted("foo/ops/b"), say.MAIN, space="ops", seen=say.sees("@ops")) in out, out
    out = mcp(client, "alice", "rename_page", slug="foo/", new_slug="spaces", confirm=confirm_of(out))
    assert (wiki / layout.space("dev", "a.md")).exists() and (wiki / layout.space("ops", "b.md")).exists() and not (wiki / "foo").exists(), out


def test_an_admins_assistant_moves_only_where_she_writes(client, wiki):
    out = mcp(client, "dana", "rename_page", slug="plans", new_slug=layout.space("dev", "plans"), confirm=layout.space("dev", "plans"))
    gone = mcp(client, "dana", "rename_page", slug="plans", new_slug=layout.space("nothere", "plans"), confirm=layout.space("nothere", "plans"))
    assert layout.space("dev", "plans") in out and out.replace("spaces/dev/", "spaces/nothere/") == gone, (out, gone)
    out = mcp(client, "dana", "rename_page", slug="notes/", new_slug=layout.space("dev", "notes"), confirm=layout.space("dev", "notes"))
    gone = mcp(client, "dana", "rename_page", slug="notes/", new_slug=layout.space("nothere", "notes"), confirm=layout.space("nothere", "notes"))
    assert "Nothing was moved" in out and out.replace("spaces/dev/", "spaces/nothere/") == gone, (out, gone)
    assert (wiki / "plans.md").exists() and (wiki / "notes/a.md").exists()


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
    assert err and there.replace("spaces/ops/", "spaces/nothere/") == gone, (there, gone)
    there, err = errors(client, only_dev, "rename_page", slug=layout.space("ops", "run"), new_slug=layout.space("dev", "run"), confirm=layout.space("dev", "run"))
    gone, _ = errors(client, only_dev, "rename_page", slug=layout.space("nothere", "run"), new_slug=layout.space("dev", "run"), confirm=layout.space("dev", "run"))
    assert err and there.replace("spaces/ops/", "spaces/nothere/") == gone, (there, gone)
    there, err = errors(client, only_dev, "rename_page", slug="spaces/ops/", new_slug=layout.space("dev", "ops"), confirm=layout.space("dev", "ops"))
    gone, _ = errors(client, only_dev, "rename_page", slug="spaces/nothere/", new_slug=layout.space("dev", "ops"), confirm=layout.space("dev", "ops"))
    assert err and there.replace(layout.space("ops"), layout.space("nothere")) == gone, (there, gone)
    assert (wiki / layout.space("dev", "roadmap.md")).exists() and (wiki / layout.space("ops", "run.md")).exists()
    # Inside dev it moves, unasked.
    text, err = errors(client, only_dev, "rename_page", slug=layout.space("dev", "roadmap"), new_slug=layout.space("dev", "road"))
    assert not err and (wiki / layout.space("dev", "road.md")).exists(), text


# ── Share… and Make shared… ────────────────────────────────────────────────

def test_share_offers_the_spaces_she_writes_in_each_with_its_question(client, wiki):
    client.post("/api/save/spaces/~/alice/idea", data={"content": "# Idea\n"}, headers=HOST)
    body = client.get("/page/spaces/~/alice/idea", headers=HOST).get_data(as_text=True)
    choices = share_choices(body)
    assert [c.split("#")[0] for c in choices] == [layout.space("dev", "idea"), layout.space("ops", "idea"), "idea"], choices
    assert all(re.fullmatch(r"[^#]+#[0-9a-f]{12}", c) for c in choices), choices
    assert "<strong>the main space</strong>" in body and "<strong>dev</strong>" in body
    assert say.gains(say.quoted(layout.own("alice", "idea")), "@dev", "dev", say.sees("alice"), "carol and vera") in body
    assert 'name="confirmed"' not in body.split('id="page-privacy-dialog"', 1)[1].split("</dialog>", 1)[0]
    # The old word confirms nothing: asked, not moved.
    resp = client.post("/rename/spaces/~/alice/idea", data={"from": "page", "new_name": layout.space("dev", "idea"), "confirmed": "share"}, headers=HOST)
    assert asked(client, resp) and (wiki / layout.own("alice", "idea.md")).exists()
    # Nor does a choice's name alone, or a name not offered with its yes.
    for wrong in (layout.space("dev", "idea"), "spaces/dev/later/idea#" + choices[0].split("#")[1]):
        resp = client.post("/rename/spaces/~/alice/idea", data={"from": "page", "share_to": wrong}, headers=HOST)
        assert asked(client, resp) and (wiki / layout.own("alice", "idea.md")).exists(), wrong
    # A choice is the yes to it.
    resp = client.post("/rename/spaces/~/alice/idea", data={"from": "page", "share_to": choices[0]}, headers=HOST)
    assert resp.headers["Location"] == "/page/spaces/dev/idea" and (wiki / layout.space("dev", "idea.md")).exists()
    # From a space, Share… offers the others she writes in and her own, the way back too.
    body = client.get("/page/spaces/dev/idea", headers=HOST).get_data(as_text=True)
    assert [c.split("#")[0] for c in share_choices(body)] == [layout.space("ops", "idea"), layout.own("alice", "idea"), "idea"]
    # From the main space: her spaces and her own.
    body = client.get("/page/plans", headers=HOST).get_data(as_text=True)
    assert [c.split("#")[0] for c in share_choices(body)] == [layout.space("dev", "plans"), layout.space("ops", "plans"), layout.own("alice", "plans")]
    assert say.loses("bob, dana and erin", say.quoted("plans"), say.MAIN, space="dev", seen=say.sees("@dev")) in body.replace("&amp;", "&")


def test_share_offers_nothing_where_she_doesnt_write(client, wiki):
    sign_in(client, "erin")
    body = client.get("/page/plans", headers=HOST).get_data(as_text=True)
    assert [c.split("#")[0] for c in share_choices(body)] == [layout.own("erin", "plans")]
    assert layout.space("dev") not in body and "@dev" not in body
    sign_in(client, "vera")
    body = client.get("/page/spaces/dev/roadmap", headers=HOST).get_data(as_text=True)
    assert "share_to" not in body and "Share…" not in body


def test_make_shared_shows_the_question_and_is_the_yes(client, wiki):
    sign_in(client, "erin")
    client.post("/api/save/spaces/~/erin/trip", data={"content": "# Trip\n"}, headers=HOST)
    body = client.get("/page/spaces/~/erin/trip", headers=HOST).get_data(as_text=True)
    dialog = body.split('id="page-privacy-dialog"', 1)[1].split("</dialog>", 1)[0]
    assert "Make shared" in dialog and say.gains(None, "everyone and admins", say.MAIN, say.sees("erin"), "") in dialog
    assert [c.split("#")[0] for c in share_choices(dialog)] == ["trip"] and 'name="confirmed"' not in dialog
    resp = client.post("/rename/spaces/~/erin/trip", data={"from": "page", "share_to": share_choices(dialog)[0]}, headers=HOST)
    assert resp.headers["Location"] == "/page/trip"


# ── Move to wiki ────────────────────────────────────────────────────────────

def note_of(client, title):
    return client.post("/api/notes", data={"title": title}, headers=HOST).get_json()["slug"]


def test_move_to_wiki_asks_and_offers_the_spaces_she_writes_in(client, wiki):
    note = note_of(client, "Standup")
    body = client.get(f"/page/{note}", headers=HOST).get_data(as_text=True)
    folders = re.findall(r'<option value="([^"]*)/"', body.split('id="promote-folders">', 1)[1].split("</datalist>", 1)[0])
    assert layout.space("dev") in folders and layout.space("ops") in folders and "notes" in folders and layout.own("alice") in folders
    assert not [f for f in folders if f.startswith("spaces/") and f not in (layout.space("dev"), layout.space("ops"), layout.own("alice"))], folders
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
    assert re.fullmatch(r"spaces/dev/standup#[0-9a-f]{12}", said) and 'value="spaces/dev"' in dialog and 'value="standup"' in dialog
    assert 'value="spaces/dev/roadmap" data-edited="1"' in dialog and "Yes, move it" in dialog and say.new_to_it("carol and vera") + "." in dialog
    # A yes to another name is none.
    for folder, wrong in ((layout.space("ops"), said), (layout.space("dev"), layout.space("dev", "standup"))):
        resp = client.post(f"/promote/{note}", data={"folder": folder, "name": "standup", "confirmed": wrong}, headers=HOST)
        assert query(resp, "promote_to") == f"{folder}/standup" and (wiki / f"{note}.md").exists()
    resp = client.post(f"/promote/{note}", data={"folder": layout.space("dev"), "name": "standup", "confirmed": said}, headers=HOST)
    assert resp.headers["Location"] == "/page/spaces/dev/standup" and (wiki / layout.space("dev", "standup.md")).exists()
    # Into her own space it stays where it is: nothing to ask.
    note = note_of(client, "Mine")
    assert client.post(f"/promote/{note}", data={"folder": layout.own("alice", "ideas"), "name": "mine"}, headers=HOST).headers["Location"] \
        == "/page/spaces/~/alice/ideas/mine"


def test_move_to_wiki_moves_nothing_where_she_doesnt_write(client, wiki):
    sign_in(client, "erin")
    note = note_of(client, "Spy")
    there = client.post(f"/promote/{note}", data={"folder": layout.space("dev"), "name": "spy", "confirmed": layout.space("dev", "spy")}, headers=HOST)
    gone = client.post(f"/promote/{note}", data={"folder": layout.space("nothere"), "name": "spy", "confirmed": layout.space("nothere", "spy")}, headers=HOST)
    said = dialog_error(client, there, "page-promote-dialog")
    assert said and said.replace("spaces/dev/", "spaces/nothere/") == dialog_error(client, gone, "page-promote-dialog"), said
    assert (wiki / f"{note}.md").exists()


def test_file_note_is_told_the_question_and_confirms_the_name(client, wiki):
    note = note_of(client, "Retro")
    out = mcp(client, "alice", "file_note", slug=note, folder=layout.space("dev"), name="retro")
    said = confirm_of(out)
    assert out.startswith(say.not_moved(say.gains(say.quoted(note), "@dev", "dev", ""))) and said.startswith("spaces/dev/retro#"), out
    for wrong in ("spaces/ops/retro#" + said.split("#")[1], layout.space("dev", "retro")):
        assert say.NOT_MOVED in mcp(client, "alice", "file_note", slug=note, folder=layout.space("dev"), name="retro", confirm=wrong), wrong
    assert (wiki / f"{note}.md").exists()
    out = mcp(client, "alice", "file_note", slug=note, folder=layout.space("dev"), name="retro", confirm=said)
    assert "Moved note" in out and (wiki / layout.space("dev", "retro.md")).exists()


# ── After a move ────────────────────────────────────────────────────────────

def test_what_those_left_out_keep(client, wiki):
    """The question says they keep the page's versions up to now: they do
    (its history is read by its path), and nothing of what comes after."""
    assert moved(client, "plans", layout.space("dev", "plans")).status_code == 302
    client.post("/api/save/spaces/dev/plans", data={"content": "# Plans\n\nOnly dev reads this now.\n"}, headers=HOST)
    sign_in(client, "bob")
    assert client.get("/page/spaces/dev/plans", headers=HOST).status_code == 404
    first = git(wiki, "log", "--format=%h", "--diff-filter=A", "--", "plans.md").split()[-1]
    assert "The first version" in client.get(f"/revision/plans/{first}", headers=HOST).get_data(as_text=True)
    for path in ("/history/plans", "/page/plans", "/page/_deleted", "/api/search?q=reads", f"/revision/spaces/dev/plans/{first}"):
        body = client.get(path, headers=HOST, follow_redirects=True).get_data(as_text=True)
        assert "Only dev reads this now" not in body, path
    # The link in the space it left keeps the old name, a page that isn't there: nothing of where it went.
    assert "See [[plans]]." in (wiki / "notes/b.md").read_text()
    body = client.get("/page/notes/b", headers=HOST).get_data(as_text=True)
    assert layout.space("dev", "plans") not in body


def test_a_page_moved_to_fewer_people_takes_its_files_there_not_to_everyone(client, wiki):
    """A space's page taken into a personal space (or into another space)
    copies the files it shows to that space's _assets/, never to the main
    space's, where every user (and a visitor) could open them."""
    (wiki / layout.uploads(layout.space("dev"))).mkdir(parents=True)
    (wiki / layout.uploads(layout.space("dev"), "photo.png")).write_bytes(b"dev's photo")
    (wiki / layout.space("dev", "plans.md")).write_text("# Plans\n\n![photo](/spaces/dev/_assets/photo.png)\n")
    git(wiki, "add", "-A")
    git(wiki, "commit", "-qm", "dev's plans")
    assert moved(client, layout.space("dev", "plans"), layout.own("alice", "plans")).headers["Location"] == "/page/spaces/~/alice/plans"
    assert not (wiki / layout.uploads(layout.MAIN, "photo.png")).exists()
    assert (wiki / layout.uploads(layout.own("alice"), "photo.png")).read_bytes() == b"dev's photo"
    assert "/spaces/~alice/_assets/photo.png" in (wiki / layout.own("alice", "plans.md")).read_text()
    assert client.get("/spaces/~alice/_assets/photo.png", headers=HOST).data == b"dev's photo"
    assert layout.uploads(layout.own("alice"), "photo.png") in git(wiki, "show", "--name-only", "--format=", "HEAD")    # in the move's commit
    sign_in(client, "bob")
    assert client.get("/_assets/photo.png", headers=HOST).status_code == 404
    assert client.get("/spaces/~alice/_assets/photo.png", headers=HOST).status_code == 404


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
    assert moved(client, "plans", layout.space("dev", "plans")).status_code == 302
    client.post("/api/save/spaces/dev/plans", data={"content": "# Plans\n\nOnly dev reads this now.\n"}, headers=HOST)
    sign_in(client, "bob")
    pages = deleted_pages(client)
    assert pages.get("plans", "").startswith("/restore-deleted/plans/"), pages
    body = client.get("/page/_deleted", headers=HOST).get_data(as_text=True)
    assert layout.space("dev") not in body and "Only dev" not in body
    last = client.get(pages["plans"].replace("/restore-deleted/", "/revision/"), headers=HOST).get_data(as_text=True)
    assert "The first version" in last and layout.space("dev") not in last and "Only dev" not in last
    assert client.post(pages["plans"], headers=HOST).headers["Location"] == "/page/plans"
    assert (wiki / "plans.md").read_text() == "# Plans\n\nThe first version.\n"
    # From the main space's last version of it, a version of its history there.
    version = git(wiki, "log", "--format=%H", "--diff-filter=A", "--", "plans.md").split()[-1]
    assert git(wiki, "log", "-1", "--format=%s") == f"Restore plans to {version[:7]}"
    assert "Only dev reads this now" in (wiki / layout.space("dev", "plans.md")).read_text()
    assert "plans" not in deleted_pages(client)


def test_the_prompt_at_the_old_name_brings_back_the_space_s_last_version(client, wiki):
    """bob, in ops alone, opens the old name of a page moved to dev after
    other pages were saved: its prompt restores ops's last version there."""
    assert client.post("/api/save/spaces/ops/other", data={"content": "# Other\n"}, headers=HOST).status_code == 200
    assert moved(client, layout.space("ops", "run"), layout.space("dev", "run")).status_code == 302
    sign_in(client, "bob")
    page = client.get("/page/spaces/ops/run", headers=HOST).get_data(as_text=True)
    assert layout.space("dev") not in page
    action = re.search(r'<form method="post" action="([^"]+)"', page)[1]
    assert client.post(action, headers=HOST).headers["Location"] == "/page/spaces/ops/run"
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
    assert pages.get(layout.space("ops", "run"), "").startswith("/restore-deleted/spaces/ops/run/"), pages
    assert layout.space("dev") not in client.get("/page/_deleted", headers=HOST).get_data(as_text=True)
    assert client.post(pages[layout.space("ops", "run")], headers=HOST).headers["Location"] == "/page/spaces/ops/run"
    assert (wiki / layout.space("ops", "run.md")).read_text() == "# Run\n" and (wiki / layout.space("dev", "run.md")).exists()


def test_a_folder_moved_out_lists_each_page(client, wiki):
    """A folder's move lists every page it took, and so does a folder made
    the top of a space (Make this a space…: notes/ becomes spaces/dev/)."""
    out = mcp(client, "alice", "rename_page", slug="notes/", new_slug=layout.space("dev", "notes"))
    mcp(client, "alice", "rename_page", slug="notes/", new_slug=layout.space("dev", "notes"), confirm=confirm_of(out))
    assert (wiki / layout.space("dev", "notes/a.md")).exists()
    sign_in(client, "bob")
    assert {"notes/a", "notes/b"} <= set(deleted_pages(client))
    for page in ("foo/a.md", "foo/b.md"):
        (wiki / page).parent.mkdir(parents=True, exist_ok=True)
        (wiki / page).write_text("# Page\n")
    git(wiki, "add", "-A")
    git(wiki, "commit", "-qm", "foo")
    out = mcp(client, "alice", "rename_page", slug="foo/", new_slug=layout.space("dev"))
    out = mcp(client, "alice", "rename_page", slug="foo/", new_slug=layout.space("dev"), confirm=confirm_of(out))
    assert (wiki / layout.space("dev", "a.md")).exists() and (wiki / layout.space("dev", "b.md")).exists(), out
    assert {"foo/a", "foo/b"} <= set(deleted_pages(client))


def test_a_page_moved_out_of_a_personal_space_is_deleted_for_its_user_alone(client, wiki):
    client.post("/api/save/spaces/~/alice/draft", data={"content": "# Draft\n\nHers.\n"}, headers=HOST)
    assert moved(client, layout.own("alice", "draft"), layout.space("dev", "draft")).status_code == 302
    assert layout.own("alice", "draft") in deleted_pages(client)
    for who in ("carol", "bob"):
        sign_in(client, who)
        assert "~/alice" not in client.get("/page/_deleted", headers=HOST).get_data(as_text=True), who


def test_a_rename_inside_one_space_is_no_delete(client, wiki):
    assert rename(client, "plans", "plans-old").status_code == 302
    assert "Renamed page" in mcp(client, "alice", "rename_page", slug=layout.space("dev", "roadmap"), new_slug=layout.space("dev", "road"))
    out = mcp(client, "alice", "rename_page", slug="notes/", new_slug="papers")
    assert (wiki / "papers/a.md").exists(), out
    pages = deleted_pages(client)
    assert not {"plans", layout.space("dev", "roadmap"), "notes/a", "notes/b"} & set(pages), pages


def test_a_rename_inside_one_space_keeps_an_older_deleted_page_of_its_name(client, wiki):
    """memo deleted, then a new memo made and renamed inside the main
    space: the first memo, a page of its own, stays in Deleted Pages and
    comes back from it as it was; while a page is at that name, or a name
    was only ever renamed, nothing is listed."""
    client.post("/api/save/memo", data={"content": "# Memo\n\nThe first memo.\n"}, headers=HOST)
    assert client.post("/delete/memo", headers=HOST).status_code == 302
    client.post("/api/save/memo", data={"content": "# Memo\n\nAnother memo.\n"}, headers=HOST)
    assert "memo" not in deleted_pages(client)          # made anew and there
    assert rename(client, "memo", "memo-two").status_code == 302
    pages = deleted_pages(client)
    assert "memo" in pages and "memo-two" not in pages, pages
    assert client.post(pages["memo"], headers=HOST).headers["Location"] == "/page/memo"
    assert (wiki / "memo.md").read_text() == "# Memo\n\nThe first memo.\n"
    assert "Another memo" in (wiki / "memo-two.md").read_text()
    assert "memo" not in deleted_pages(client)          # restored and there
    client.post("/api/save/draft", data={"content": "# Draft\n"}, headers=HOST)
    assert rename(client, "draft", "draft-two").status_code == 302
    assert "draft" not in deleted_pages(client)         # only ever renamed


def test_a_page_back_or_made_again_at_its_old_name_is_not_deleted(client, wiki):
    """A page moved away and back is where it was; one moved away and made
    anew at the old name is there too: neither is listed."""
    assert moved(client, "plans", layout.space("dev", "plans")).status_code == 302
    assert "plans" in deleted_pages(client)
    assert moved(client, layout.space("dev", "plans"), "plans").status_code == 302
    assert "plans" not in deleted_pages(client) and layout.space("dev", "plans") in deleted_pages(client)
    assert moved(client, layout.space("ops", "run"), layout.space("dev", "run")).status_code == 302
    assert client.post("/api/save/spaces/ops/run", data={"content": "# Run\n\nA new one.\n"}, headers=HOST).status_code == 200
    assert layout.space("ops", "run") not in deleted_pages(client)


def committed(wiki, rev="HEAD"):
    """The files a commit changed."""
    return set(git(wiki, "show", "--name-only", "--format=", rev).split())


def test_a_page_moved_out_of_the_main_space_takes_its_files_along(client, wiki):
    """The main space's uploads (the top _assets/) go along as a space's do:
    copied into the space the page enters, in the move's commit, the link
    re-pointed, the file kept in the main space for its other pages. A link
    to another site's _assets/ is no upload of the wiki's."""
    (wiki / layout.uploads()).mkdir(exist_ok=True)
    (wiki / layout.uploads(layout.MAIN, "photo.png")).write_bytes(b"main's photo")
    (wiki / "plans.md").write_text("# Plans\n\n![photo](/_assets/photo.png) ![far](https://example.com/_assets/photo.png)\n")
    git(wiki, "add", "-A")
    git(wiki, "commit", "-qm", "A photo")
    assert moved(client, "plans", layout.space("dev", "plans")).headers["Location"] == "/page/spaces/dev/plans"
    text = (wiki / layout.space("dev", "plans.md")).read_text()
    assert "![photo](/spaces/dev/_assets/photo.png)" in text and "](https://example.com/_assets/photo.png)" in text, text
    assert (wiki / layout.uploads(layout.space("dev"), "photo.png")).read_bytes() == b"main's photo"
    assert (wiki / layout.uploads(layout.MAIN, "photo.png")).read_bytes() == b"main's photo"
    assert {"plans.md", layout.space("dev", "plans.md"), layout.uploads(layout.space("dev"), "photo.png")} <= committed(wiki)
    assert git(wiki, "status", "--porcelain") == ""


def test_a_folder_moved_out_of_the_main_space_takes_every_pages_files_along(client, wiki):
    """A folder's move copies what each of its pages shows, all in its one commit."""
    (wiki / layout.uploads()).mkdir(exist_ok=True)
    (wiki / layout.uploads(layout.MAIN, "a.png")).write_bytes(b"a")
    (wiki / layout.uploads(layout.MAIN, "b.png")).write_bytes(b"b")
    (wiki / "notes/a.md").write_text("# A\n\n![a](/_assets/a.png)\n")
    (wiki / "notes/b.md").write_text("# B\n\n![b](/_assets/b.png)\n")
    git(wiki, "add", "-A")
    git(wiki, "commit", "-qm", "Photos")
    out = mcp(client, "alice", "rename_page", slug="notes/", new_slug=layout.space("dev", "notes"))
    out = mcp(client, "alice", "rename_page", slug="notes/", new_slug=layout.space("dev", "notes"), confirm=confirm_of(out))
    assert (wiki / layout.space("dev", "notes/a.md")).exists(), out
    assert "](/spaces/dev/_assets/a.png)" in (wiki / layout.space("dev", "notes/a.md")).read_text()
    assert "](/spaces/dev/_assets/b.png)" in (wiki / layout.space("dev", "notes/b.md")).read_text()
    assert {layout.uploads(layout.space("dev"), "a.png"), layout.uploads(layout.space("dev"), "b.png"), layout.space("dev", "notes/a.md")} <= committed(wiki)
    assert (wiki / layout.uploads(layout.MAIN, "a.png")).exists() and (wiki / layout.uploads(layout.MAIN, "b.png")).exists()


def test_a_page_takes_along_only_the_files_of_the_space_it_leaves(client, wiki):
    """A file of any other space than the one the page leaves isn't copied:
    its link stays as it was, and nothing of that space is written."""
    for f in ("_assets/m.png", layout.uploads(layout.space("ops"), "o.png"), layout.uploads(layout.space("dev"), "d.png")):
        (wiki / f).parent.mkdir(parents=True, exist_ok=True)
        (wiki / f).write_bytes(f.encode())
    shows = "![m](/_assets/m.png) ![o](/spaces/ops/_assets/o.png) ![d](/spaces/dev/_assets/d.png)\n"
    (wiki / layout.space("dev", "plans.md")).write_text("# Plans\n\n" + shows)
    (wiki / "plans.md").write_text("# Plans\n\n" + shows)
    git(wiki, "add", "-A")
    git(wiki, "commit", "-qm", "Photos")
    assert moved(client, layout.space("dev", "plans"), layout.own("alice", "plans")).status_code == 302
    assert (wiki / layout.own("alice", "plans.md")).read_text() == "# Plans\n\n" + shows.replace("/spaces/dev/", "/spaces/~alice/")
    assert sorted(p.name for p in (wiki / layout.uploads(layout.own("alice"))).iterdir()) == ["d.png"]
    assert moved(client, "plans", layout.space("ops", "plans")).status_code == 302
    assert (wiki / layout.space("ops", "plans.md")).read_text() == "# Plans\n\n" + shows.replace("/_assets/m.png", "/spaces/ops/_assets/m.png")
    assert sorted(p.name for p in (wiki / layout.uploads(layout.space("ops"))).iterdir()) == ["m.png", "o.png"]
    assert not (wiki / layout.uploads(layout.space("ops"), "d.png")).exists()


def test_a_move_whose_files_cant_go_along_is_refused_before_anything_is_written(client, wiki):
    """Where a copy can't be made (something in the way where it would go:
    a file where the uploads' folder is, a folder under the file's name),
    the move is refused, naming what is in the way in the space the page
    would enter, and nothing is written: the page stays, no commit."""
    (wiki / layout.uploads()).mkdir(exist_ok=True)
    (wiki / layout.uploads(layout.MAIN, "photo.png")).write_bytes(b"main's photo")
    (wiki / "plans.md").write_text("# Plans\n\n![photo](/_assets/photo.png)\n")
    (wiki / "notes/a.md").write_text("# A\n\n![photo](/_assets/photo.png)\n")
    (wiki / layout.uploads(layout.space("ops"))).write_text("not a folder")
    (wiki / layout.uploads(layout.space("dev"), "photo.png")).mkdir(parents=True)
    (wiki / layout.uploads(layout.space("dev"), "photo.png/x")).write_text("in the way")
    git(wiki, "add", "-A")
    git(wiki, "commit", "-qm", "Photos")
    head = git(wiki, "rev-parse", "HEAD")
    for to, way in ((layout.space("ops", "plans"), layout.uploads(layout.space("ops"))), (layout.space("dev", "plans"), layout.uploads(layout.space("dev"), "photo.png"))):
        said = refused(client, moved(client, "plans", to))
        assert said and way in said, (to, said)
        assert (wiki / "plans.md").exists() and not (wiki / f"{to}.md").exists()
    out = mcp(client, "alice", "rename_page", slug="plans", new_slug=layout.space("ops", "plans"))
    out = mcp(client, "alice", "rename_page", slug="plans", new_slug=layout.space("ops", "plans"), confirm=confirm_of(out))
    assert layout.uploads(layout.space("ops")) in out and (wiki / "plans.md").exists(), out
    out = mcp(client, "alice", "rename_page", slug="notes/", new_slug=layout.space("ops", "notes"))
    out = mcp(client, "alice", "rename_page", slug="notes/", new_slug=layout.space("ops", "notes"), confirm=confirm_of(out))
    assert layout.uploads(layout.space("ops")) in out and (wiki / "notes/a.md").exists() and not (wiki / layout.space("ops", "notes")).exists(), out
    assert git(wiki, "rev-parse", "HEAD") == head and git(wiki, "status", "--porcelain") == ""
    # Who isn't in the space the page leaves is told what a page that isn't there tells.
    (wiki / layout.space("dev", "roadmap.md")).write_text("# Roadmap\n\n![photo](/spaces/dev/_assets/other.png)\n")
    (wiki / layout.uploads(layout.space("dev"), "other.png")).write_bytes(b"dev's")
    (wiki / layout.uploads(layout.own("erin"))).parent.mkdir(parents=True)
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
    (wiki / "plans.md").write_text("# Plans\n\n![photo](/_assets/photo.png)\n")
    git(wiki, "add", "-A")
    git(wiki, "commit", "-qm", "The photo from the trip")
    sign_in(client, "bob")
    assert until(lambda: client.get("/page/plans", headers=HOST).status_code == 404)
    sign_in(client, "alice")
    assert moved(client, "plans", layout.space("ops", "plans")).headers["Location"] == "/page/spaces/ops/plans"
    sign_in(client, "bob")
    assert client.get("/spaces/ops/_assets/photo.png", headers=HOST).data == b"main's photo"
    assert client.get("/_assets/photo.png", headers=HOST).status_code == 404
    for text in (client.get("/changes", headers=HOST).get_data(as_text=True), mcp(client, "bob", "history")):
        assert layout.uploads(layout.space("ops"), "photo.png") in text and "The photo from the trip" not in text, text
    log = git(wiki, "log", "--format=%s", "--", layout.uploads(layout.space("ops"), "photo.png")).splitlines()
    assert log == ["Rename plans to spaces/ops/plans"], log


def test_the_old_name_of_a_page_renamed_inside_its_space_offers_no_restore(client, wiki):
    """A rename inside one space is no delete: the old name offers no
    Restore and is not in Deleted Pages, as a name never used isn't."""
    assert rename(client, layout.space("dev", "roadmap"), layout.space("dev", "road")).status_code == 302
    assert (wiki / layout.space("dev", "road.md")).exists()
    resp = client.get("/page/spaces/dev/roadmap", headers=HOST)
    assert "restore-deleted" not in resp.get_data(as_text=True)
    assert resp.status_code == client.get("/page/spaces/dev/nothere", headers=HOST).status_code
    assert layout.space("dev", "roadmap") not in deleted_pages(client)


# ── What a move says to whom ────────────────────────────────────────────────

SUMMARY = "ocelot reasons"        # the mover's words, for who sees both spaces alone
SOURCE = "https://example.com/ocelot"
OUT = say.moved_out_page(layout.space("ops", "run"))
IN = say.MOVED_IN


def row_of(text, sha):
    """The line of a list of the history tool's that names the commit sha
    ("" for none)."""
    return next((line for line in text.splitlines() if f"| {sha[:7]} |" in line or line.startswith(f"{sha[:7]} |")), "")


def what_said(client, who, access, sha):
    """What the move sha says to who (signed in) and to their connection
    access, at every door that shows a commit's words: Changes and the
    watched changes, the old name's and the new name's history, a version's
    diff and the history tool's lists and versions."""
    said = {}
    for query in ("", "?watched=1"):
        body = client.get(f"/changes{query}", headers=HOST).get_data(as_text=True)
        said["changes" + query] = re.findall(r'<span class="changes-what">([^<]*)</span>(?: <span class="changes-who">(.*?)</span></span>)?', body)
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
    and her connection read nothing of it; alice reads it as committed."""
    for who, folder in (("bob", layout.space("ops")), ("carol", layout.space("dev")), ("alice", layout.space("ops")), ("alice", layout.space("dev")),
                        ("erin", "notes")):
        sign_in(client, who)
        assert client.post("/watch", data={"folder": folder, "on": "1"}, headers=HOST).status_code == 303
    tokens = {"ops": connect(client, "alice", "alice-pw", see=["space:main", "space:ops"]),
              "dev": connect(client, "alice", "alice-pw", see=["space:main", "space:dev"])}
    sign_in(client, "alice")
    out = mcp(client, "alice", "rename_page", slug=layout.space("ops", "run"), new_slug=layout.space("dev", "run"), summary=SUMMARY, source=SOURCE)
    out = mcp(client, "alice", "rename_page", slug=layout.space("ops", "run"), new_slug=layout.space("dev", "run"), summary=SUMMARY, source=SOURCE,
              confirm=confirm_of(out))
    assert (wiki / layout.space("dev", "run.md")).exists(), out
    sha = git(wiki, "log", "-1", "--format=%H")
    assert SUMMARY in git(wiki, "log", "-1", "--format=%s")
    said = {}
    for who in ("bob", "carol", "erin", "alice"):
        sign_in(client, who)
        said[who] = what_said(client, who, USERS[who][1], sha)
    # The tool's answers as each reads them, for the connections given less.
    for space, reader in (("ops", "bob"), ("dev", "carol")):
        theirs, mine = said[reader], what_said(client, "alice", tokens[space], sha)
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
    assert layout.space("dev") not in bob and "a group" not in bob and OUT in bob and IN not in bob, bob
    assert layout.space("ops") not in carol and "a group" not in carol and IN in carol and OUT not in carol, carol
    for door in ("changes", "changes?watched=1"):
        # Who moved it, but not through what: the assistant is the commit's word too.
        assert (OUT, '<span class="hist-by">alice') in said["bob"][door], said["bob"][door]
    assert said["bob"]["history spaces/ops/run"][1][0].startswith(OUT), said["bob"]
    assert said["carol"]["history spaces/dev/run"][1][-1].startswith(IN), said["carol"]
    assert said["bob"]["tool spaces/ops/run"].split(" | ")[3] == OUT + " (by alice)", said["bob"]
    assert said["carol"]["tool changes {}"].split(" | ")[2] == IN + " (by alice)", said["carol"]
    assert sha[:7] not in json.dumps(said["erin"]) and said["erin"]["tool changes {}"] == ""
    alice = json.dumps(said["alice"], ensure_ascii=False)
    assert SUMMARY in alice and SOURCE in alice and OUT not in alice and IN not in alice


def test_a_public_wikis_visitor_reads_a_move_in_zonewikis_words(client, wiki, monkeypatch):
    """A visitor of a public wiki, in the main space alone, reads plans'
    move to dev and run's from ops to the main space as anyone in one of
    the two spaces does: not the summary, not the other space."""
    for slug, new in (("plans", layout.space("dev", "plans")), (layout.space("ops", "run"), "run")):
        out = mcp(client, "alice", "rename_page", slug=slug, new_slug=new, summary=SUMMARY)
        out = mcp(client, "alice", "rename_page", slug=slug, new_slug=new, summary=SUMMARY, confirm=confirm_of(out))
        assert (wiki / f"{new}.md").exists(), out
    monkeypatch.setattr(settings, "ENV", {"ZONE_PUBLIC": "view"})
    client.post("/logout", headers=HOST)
    texts = [client.get(path, headers=HOST) for path in ("/history/plans", "/history/run")]
    assert [r.status_code for r in texts] == [200, 200]
    texts = [r.get_data(as_text=True) for r in texts]
    assert say.moved_out_page("plans") in texts[0] and IN in texts[1], texts
    for text in texts:
        assert SUMMARY not in text and "spaces/" not in text, text


def test_a_moved_pages_links_name_no_space_its_new_readers_dont_all_see(client, wiki):
    """run's relative links, re-based where it goes: one to a page of ops,
    which not all of dev sees, keeps the words it had and leads to no page
    there, naming no space; one to the main space or to dev reaches the
    same page from where run is now."""
    (wiki / layout.space("ops", "sib.md")).write_text("# Sib\n")
    text = "# Run\n\n[sib](sib) [md](sib.md) [also](./sib) [plans](../../plans) [road](../dev/roadmap.md)\n"
    assert client.post("/api/save/spaces/ops/run", data={"content": text}, headers=HOST).status_code == 200
    assert moved(client, layout.space("ops", "run"), layout.space("dev", "run")).status_code == 302
    got = (wiki / layout.space("dev", "run.md")).read_text()
    assert got == "# Run\n\n[sib](sib) [md](sib.md) [also](./sib) [plans](../../plans) [road](roadmap.md)\n", got
    sign_in(client, "carol")
    body = client.get("/page/spaces/dev/run", headers=HOST).get_data(as_text=True)
    assert "ops" not in body.split('<article', 1)[1].split('</article>', 1)[0]


def review_changes(client, who, query=""):
    sign_in(client, who)
    return client.get(f"/changes{query}", headers=HOST).get_data(as_text=True)


def review_history(client, who, slug):
    sign_in(client, who)
    return client.get(f"/history/{slug}", headers=HOST).get_data(as_text=True)


def changes_what(body):
    return [html.unescape(w) for w in re.findall(r'<span class="changes-what">([^<]*)</span>', body)]


def test_the_outside_filter_doesnt_tell_a_one_space_reader_which_move_had_a_source(client, wiki):
    """bob, in ops alone, filters the changes to those with text from
    outside. Of two moves out of ops, one given a source, one not, he
    can't tell which had one: the source is the mover's, for who sees both
    spaces alone."""
    (wiki / layout.space("ops", "other.md")).write_text("# Other\n")
    git(wiki, "add", "-A")
    git(wiki, "commit", "-qm", "Other")
    for slug, more in (("run", {"source": SOURCE}), ("other", {})):
        out = mcp(client, "alice", "rename_page", slug=layout.space("ops", slug), new_slug=layout.space("dev", slug), summary=SUMMARY, **more)
        mcp(client, "alice", "rename_page", slug=layout.space("ops", slug), new_slug=layout.space("dev", slug), summary=SUMMARY,
            confirm=confirm_of(out), **more)
    with_source, without = git(wiki, "log", "-2", "--format=%H").split()[::-1]
    tool = mcp(client, "bob", "history", outside=True)
    web = review_changes(client, "bob", "?outside=1")
    assert with_source[:7] not in tool and without[:7] not in tool, tool
    assert OUT not in web and say.moved_out_page(layout.space("ops", "other"), whole=False) not in web
    assert with_source[:7] in mcp(client, "alice", "history", outside=True)


def test_a_hand_made_move_with_an_add_in_the_space_left_is_told_in_zonewikis_words(client, wiki):
    """A commit made in the wiki's folder moves run from ops to dev and
    adds a page in ops: carol, in dev alone, and bob, in ops alone, read
    Zonewiki's words of what they see, never its message."""
    git(wiki, "mv", layout.space("ops", "run.md"), layout.space("dev", "run.md"))
    (wiki / layout.space("ops", "later.md")).write_text("# Later\n")
    git(wiki, "add", "-A")
    git(wiki, "commit", "-qm", f"Took run to dev, {SUMMARY}")
    seen = {
        "carol changes": review_changes(client, "carol"),
        "carol history": review_history(client, "carol", layout.space("dev", "run")),
        "carol tool": mcp(client, "carol", "history", slug=layout.space("dev", "run")),
        "bob changes": review_changes(client, "bob"),
        "bob history": review_history(client, "bob", layout.space("ops", "run")),
    }
    assert not [door for door, text in seen.items() if "ocelot" in text], seen
    assert changes_what(seen["bob changes"])[0] == OUT + "; Create spaces/ops/later"
    assert changes_what(seen["carol changes"])[0] == IN
    assert changes_what(review_changes(client, "alice"))[0] == f"Took run to dev, {SUMMARY}"


def test_a_hand_made_swap_between_two_spaces_is_told_in_zonewikis_words(client, wiki):
    """One commit moves run from ops to dev and roadmap from dev to ops."""
    git(wiki, "mv", layout.space("ops", "run.md"), layout.space("dev", "run.md"))
    git(wiki, "mv", layout.space("dev", "roadmap.md"), layout.space("ops", "roadmap.md"))
    git(wiki, "commit", "-qm", f"Swapped run and roadmap, {SUMMARY}")
    seen = {
        "carol changes": review_changes(client, "carol"),
        "carol history": review_history(client, "carol", layout.space("dev", "run")),
        "bob changes": review_changes(client, "bob"),
        "bob history": review_history(client, "bob", layout.space("ops", "roadmap")),
    }
    assert not [door for door, text in seen.items() if "ocelot" in text], seen
    assert changes_what(seen["bob changes"])[0] == OUT + "; " + IN
    assert changes_what(seen["carol changes"])[0] == say.moved_out_page(layout.space("dev", "roadmap")) + "; " + IN


def test_who_sees_neither_space_reads_only_the_page_they_see_changed(client, wiki):
    """A hand-made commit moves run from ops to dev and changes plans (main
    space). erin, in neither space, reads that plans changed, nothing of a
    move."""
    git(wiki, "mv", layout.space("ops", "run.md"), layout.space("dev", "run.md"))
    (wiki / "plans.md").write_text("# Plans\n\nThe second version.\n")
    git(wiki, "add", "-A")
    git(wiki, "commit", "-qm", "Tidy up")
    tool = mcp(client, "erin", "history")
    row = next(line for line in tool.splitlines() if "plans" in line and "|" in line)
    assert " | Update plans | plans" in row and "Moved" not in row and "Tidy" not in row, row
    assert review_history(client, "erin", "plans").count('<span class="hist-what">Edited') == 1


def test_an_odd_name_in_a_commit_that_is_no_move_is_hidden(client, wiki):
    """A commit that is no move but names a page of ops whose name has
    quotes, parentheses and a comma, and changes plans too: carol, in dev,
    reads plans' commit without the name, in Changes, the tool and the
    page's history."""
    name = "(ocelot) in “a” 'b' \"c\", one"
    (wiki / layout.space("ops", f"{name}.md")).write_text("# X\n")
    git(wiki, "add", "-A")
    git(wiki, "commit", "-qm", "Odd")
    (wiki / layout.space("ops", f"{name}.md")).write_text("# X\n\nMore.\n")
    (wiki / "plans.md").write_text("# Plans\n\nThe second version.\n")
    git(wiki, "add", "-A")
    git(wiki, "commit", "-qm", f"Edit spaces/ops/{name} and plans")
    tool = mcp(client, "carol", "history")
    web = review_changes(client, "carol")
    hist = review_history(client, "carol", "plans")
    assert "ocelot" not in tool + web + hist, tool
    assert changes_what(web)[0] == "Update plans" and " | Update plans | plans" in tool


def test_an_odd_old_name_reads_on_one_line_in_the_move_out_line(client, wiki):
    """A page of ops whose name has quotes and markup moves to dev by hand:
    bob, in ops alone, reads its old name in the line, escaped in the
    browser and as it is in the tool. (A name with a line break is no
    one's to see: cleanPath.)"""
    name = 'say “<b>hi” & bye'
    (wiki / layout.space("ops", f"{name}.md")).write_text("# X\n")
    git(wiki, "add", "-A")
    git(wiki, "commit", "-qm", "Odd")
    git(wiki, "mv", layout.space("ops", f"{name}.md"), layout.space("dev", "x.md"))
    git(wiki, "commit", "-qm", f"Away, {SUMMARY}")
    want = say.moved_out_page(layout.space("ops", "say “<b>hi” & bye"))
    web = review_changes(client, "bob")
    assert changes_what(web)[0] == want and "<b>hi" not in web and "ocelot" not in web, changes_what(web)
    tool = mcp(client, "bob", "history")
    assert f"| {want} | " in tool, tool
    assert "ocelot" not in tool


def test_a_page_moved_beyond_the_main_space_keeps_its_links_to_it(client, wiki):
    """With the main space's list alice and carol, alice moves notes/b,
    whose wikilink and relative link lead to plans, into ops, where bob
    isn't in the main space: both go on leading to plans, the relative
    link re-based from where the page is now (a main-space page's path
    names no space), the same text for everyone; to alice they lead to
    the page, to bob each reads as a link to a page that isn't there."""
    (wiki / "notes/b.md").write_text("# B\n\nSee [[plans]] and [the plans](../plans).\n")
    git(wiki, "add", "-A")
    git(wiki, "commit", "-qm", "Links")
    (wiki / layout.member_list("main")).write_text("members = alice, carol:owns\n")
    sign_in(client, "bob")
    assert until(lambda: client.get("/page/plans", headers=HOST).status_code == 404)
    sign_in(client, "alice")
    assert moved(client, "notes/b", layout.space("ops", "b")).status_code == 302
    assert (wiki / layout.space("ops", "b.md")).read_text() == "# B\n\nSee [[plans]] and [the plans](../../plans).\n"
    hers = client.get("/page/spaces/ops/b", headers=HOST).get_data(as_text=True)
    assert hers.count('href="/page/plans"') == 2, hers
    sign_in(client, "bob")
    his = client.get("/page/spaces/ops/b", headers=HOST).get_data(as_text=True)
    assert "/page/plans" not in his and "spaces/" not in his.split("<article", 1)[1].split("</article>", 1)[0]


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
    files = git(wiki, "show", "--name-only", "--format=", "HEAD").split()
    assert any(f.startswith("spaces/ops/") for f in files) and any(not f.startswith("spaces/") for f in files), files
    web = changes_what(review_changes(client, "carol"))
    tool = mcp(client, "carol", "history")
    assert "ocelot" not in json.dumps(web, ensure_ascii=False) + tool, (web[:2], tool[:600])
    assert web[0] == say.CHANGE_TASKS, web[:2]


def test_a_hand_made_commit_of_tasks_she_sees_part_of_keeps_its_words_and_source(client, wiki):
    """A commit made in git changes a task file of ops and one of the main
    space, with words and a Source trailer: carol, in dev, reads neither."""
    sign_in(client, "alice")
    assert client.post("/tasks/new-list", data={"name": "team"}, headers=HOST).status_code == 302
    resp = client.post("/tasks/new-list", data={"name": "ol", "for": "group:ops"}, headers=HOST)
    ref = resp.headers["Location"].split("list=")[-1]
    client.post("/api/tasks", json={"title": "Plain one", "list": ref}, headers=HOST)
    client.post("/api/tasks", json={"title": "Plain two", "list": "team"}, headers=HOST)
    tracked = git(wiki, "ls-files").split()
    ops = next(f for f in tracked if f.startswith("spaces/ops/_tasks/") and not f.endswith("lists.json"))
    main = next(f for f in tracked if f.startswith("_tasks/") and not f.endswith("lists.json"))
    for f in (ops, main):
        with open(wiki / f, "a") as fh:
            fh.write("\n")
    git(wiki, "add", "-A")
    git(wiki, "commit", "-qm", f"Tidy, {SUMMARY}", "-m", "Assistant: Claude\nSource: https://example.com/ocelot")
    tool = mcp(client, "carol", "history")
    web = review_changes(client, "carol")
    assert "ocelot" not in tool and "ocelot" not in web, (changes_what(web)[:2], tool[:600])


def test_a_hand_made_merge_is_told_in_zonewikis_words_in_a_pages_history(client, wiki):
    """A merge made in git brings a page into ops and changes plans on
    both sides. erin, in neither space, reads plans' history: not the
    merge's words, which git gives no files of unless asked against each
    parent; she reads what she sees of it."""
    (wiki / "plans.md").write_text("# Plans\n\nOne.\n\nTwo.\n\nThree.\n\nFour.\n\nFive.\n")
    git(wiki, "add", "-A")
    git(wiki, "commit", "-qm", "Longer")
    base = git(wiki, "rev-parse", "--abbrev-ref", "HEAD")
    git(wiki, "checkout", "-qb", "side")
    (wiki / "plans.md").write_text("# Plans\n\nOne side.\n\nTwo.\n\nThree.\n\nFour.\n\nFive.\n")
    (wiki / layout.space("ops", "hush.md")).write_text("# Hush\n")
    git(wiki, "add", "-A")
    git(wiki, "commit", "-qm", "Side")
    git(wiki, "checkout", "-q", base)
    (wiki / "plans.md").write_text("# Plans\n\nOne.\n\nTwo.\n\nThree.\n\nFour.\n\nFive main.\n")
    git(wiki, "add", "-A")
    git(wiki, "commit", "-qm", "Main side")
    git(wiki, "merge", "-q", "--no-ff", "side", "-m", f"Merge {SUMMARY} for spaces/ops/hush")
    assert layout.space("ops", "hush.md") in git(wiki, "diff", "--name-only", "HEAD^1", "HEAD")
    hist = review_history(client, "erin", "plans")
    tool = mcp(client, "erin", "history", slug="plans")
    assert "ocelot" not in hist and "ocelot" not in tool, tool
    assert "| Update plans" in tool, tool


def test_a_hand_made_assistant_trailer_is_no_part_of_zonewikis_words(client, wiki):
    """A commit made in git moves run from ops to dev, its Assistant
    trailer holding words: bob, in ops alone, is told the move in
    Zonewiki's words, and reads no assistant of it either: not in the
    list, nor among the assistants Changes filters by."""
    git(wiki, "mv", layout.space("ops", "run.md"), layout.space("dev", "run.md"))
    git(wiki, "commit", "-qm", "Away", "-m", "Assistant: ocelot to dev")
    web = review_changes(client, "bob")
    tool = mcp(client, "bob", "history")
    assert changes_what(web)[0] == OUT, changes_what(web)
    assert "ocelot" not in web and "ocelot" not in tool, [l for l in tool.splitlines() if "Moved" in l]
    sha = git(wiki, "log", "-1", "--format=%h")
    assert sha not in mcp(client, "bob", "history", assistant="ocelot to dev")
    assert OUT not in changes_what(review_changes(client, "bob", "?assistant=1"))
    assert "ocelot" not in review_changes(client, "bob")


def test_two_listed_commits_take_their_own_renames(client, wiki):
    """Two commits, both asking renames: one moves run from ops to dev, the
    next deletes ops/other and makes notes/z. bob reads each by its own."""
    (wiki / layout.space("ops", "other.md")).write_text("# Other\n\nSame words here, long enough to pair.\n")
    git(wiki, "add", "-A")
    git(wiki, "commit", "-qm", "Other")
    git(wiki, "mv", layout.space("ops", "run.md"), layout.space("dev", "run.md"))
    git(wiki, "commit", "-qm", "One")
    git(wiki, "rm", "-q", layout.space("ops", "other.md"))
    (wiki / "notes/z.md").write_text("# Zed\n\nquite different text\n")
    (wiki / layout.space("dev", "blob.txt")).write_text("unrelated\n")
    git(wiki, "add", "-A")
    git(wiki, "commit", "-qm", "Two")
    what = changes_what(review_changes(client, "bob"))
    assert what[:2] == ["Delete spaces/ops/other; Create notes/z", OUT], what[:3]


def test_a_delete_beside_an_add_out_of_sight_is_no_move(client, wiki):
    """A commit made in git deletes a page of ops and makes an unrelated
    one in dev, which git pairs with nothing: bob, in ops alone, reads a
    delete, carol, in dev alone, a new page; neither reads of a move, which
    would tell of a page out of their sight."""
    (wiki / layout.space("ops", "other.md")).write_text("# Other\n\nThe words of ops, long enough to be a page.\n")
    git(wiki, "add", "-A")
    git(wiki, "commit", "-qm", "Other")
    git(wiki, "rm", "-q", layout.space("ops", "other.md"))
    (wiki / layout.space("dev", "fresh.md")).write_text("# Fresh\n\nNothing like it at all, in dev alone.\n")
    git(wiki, "add", "-A")
    git(wiki, "commit", "-qm", "Both")
    assert changes_what(review_changes(client, "bob"))[0] == "Delete spaces/ops/other"
    assert changes_what(review_changes(client, "carol"))[0] == "Create spaces/dev/fresh"


# ── New pages ───────────────────────────────────────────────────────────────

def test_a_link_to_a_page_that_isnt_there_offers_its_space_where_she_writes(client, wiki):
    """A link's path names the space its new page is made in: one she
    writes in opens the editor, one she isn't in is no page."""
    assert client.get("/page/spaces/dev/new-thing", headers=HOST).status_code in (200, 302)
    sign_in(client, "erin")
    assert client.get("/page/spaces/dev/new-thing", headers=HOST).status_code == 404
    assert client.get("/edit/spaces/dev/new-thing", headers=HOST).status_code == 404


# ── A main space everyone isn't in ─────────────────────────────────────────

def test_a_narrowed_main_space_is_moved_into_and_out_of_by_its_people_alone(client, wiki):
    """With the main space's list alice and carol, erin moves nothing into
    it or out of it, and is offered none of it; alice is asked, the
    question naming the main space's people."""
    (wiki / layout.member_list("main")).write_text("members = alice, carol:owns\n")
    sign_in(client, "erin")
    assert until(lambda: client.get("/page/plans", headers=HOST).status_code == 404)
    client.post("/api/save/spaces/~/erin/trip", data={"content": "# Trip\n"}, headers=HOST)
    there = refused(client, rename(client, layout.own("erin", "trip"), "trip", confirmed="trip"))
    assert there and "alice" not in there and "carol" not in there and (wiki / layout.own("erin", "trip.md")).exists()
    resp = rename(client, "plans", layout.own("erin", "plans"), confirmed=layout.own("erin", "plans"))
    assert resp.status_code == rename(client, "nothere", layout.own("erin", "plans"), confirmed=layout.own("erin", "plans")).status_code == 404
    body = client.get("/page/spaces/~/erin/trip", headers=HOST).get_data(as_text=True)
    assert "share_to" not in body and "Make shared…" not in body
    sign_in(client, "alice")
    assert asked(client, rename(client, "plans", layout.space("dev", "plans"))).startswith(
        say.gains(say.quoted("plans"), "@dev", "dev", say.sees("alice", "carol"), "vera")), asked(client, rename(client, "plans", layout.space("dev", "plans")))
    assert asked(client, rename(client, layout.space("dev", "roadmap"), "roadmap")).startswith(
        say.loses("vera", say.quoted(layout.space("dev", "roadmap")), "dev", space=say.MAIN, seen=say.sees("alice", "carol")))


# ── A move brought back whole ──────────────────────────────────────────────

def folder_moved(client, wiki, folder=layout.space("dev", "f"), to=layout.space("ops", "f")):
    """dev's folder f (p, q) moved whole to ops by alice; the move's sha."""
    (wiki / folder).mkdir(parents=True, exist_ok=True)
    (wiki / folder / "p.md").write_text("# P\n\nThe p.\n")
    (wiki / folder / "q.md").write_text("# Q\n\nThe q.\n")
    git(wiki, "add", "-A")
    git(wiki, "commit", "-qm", "f")
    out = mcp(client, "alice", "rename_page", slug=folder + "/", new_slug=to)
    out = mcp(client, "alice", "rename_page", slug=folder + "/", new_slug=to, confirm=confirm_of(out))
    assert (wiki / to / "p.md").exists(), out
    return git(wiki, "log", "-1", "--format=%H")


def move_backs(body):
    """The Restore forms of the rows of Changes: each its sha and from."""
    return re.findall(r'<form method="post" action="/changes/restore"><input type="hidden" name="sha" value="([^"]*)">'
                      r'<input type="hidden" name="from" value="([^"]*)">', body)


def test_a_folders_move_comes_back_whole_from_its_line_in_changes(client, wiki):
    """carol, in dev alone, reads the move of f to ops in Zonewiki's words
    with a Restore, which brings p and q back in dev as they were, in one
    commit, while the pages that moved stay in ops; then it is offered no
    more, and a second one is refused, said on Changes."""
    sha = folder_moved(client, wiki)
    body = review_changes(client, "carol")
    assert move_backs(body) == [(sha, "spaces/dev/f/")], move_backs(body)
    row = next(li for li in body.split("<li ") if sha in li)
    assert say.moved_out_page("spaces/dev/f/") in html.unescape(row) and layout.space("ops") not in row, row
    resp = client.post("/changes/restore", data={"sha": sha, "from": "spaces/dev/f/", "back": "/changes?under=spaces/dev"}, headers=HOST)
    assert resp.status_code == 303 and resp.headers["Location"] == "/changes?under=spaces%2Fdev", resp.headers
    assert (wiki / layout.space("dev", "f/p.md")).read_text() == "# P\n\nThe p.\n" and (wiki / layout.space("dev", "f/q.md")).read_text() == "# Q\n\nThe q.\n"
    assert (wiki / layout.space("ops", "f/p.md")).exists() and (wiki / layout.space("ops", "f/q.md")).exists()
    assert git(wiki, "log", "-1", "--format=%an|%s") == f"carol|Restore spaces/dev/f/ from before {sha[:7]}"
    assert git(wiki, "rev-parse", "HEAD^") == sha
    assert move_backs(review_changes(client, "carol")) == []
    resp = client.post("/changes/restore", data={"sha": sha, "from": "spaces/dev/f/", "back": "/changes"}, headers=HOST)
    assert resp.status_code == 303 and "restore_refused=" in resp.headers["Location"], resp.headers
    said = client.get(resp.headers["Location"], headers=HOST).get_data(as_text=True)
    assert "Not restored. The pages of this move are back already, as they were." in said, said


def test_a_moves_restore_is_offered_and_done_by_who_writes_where_it_left_alone(client, wiki):
    """Of the move of f from dev to ops: alice, in both, has the Restore
    beside the move as written; vera, a viewer in dev, sees the line and
    no Restore; bob, in ops alone, reads it moved in, and erin, in
    neither, not at all, without a Restore. The door answers each of
    them as it answers them for a commit that isn't there (a 404; vera,
    who writes nowhere, the viewer's 403 of every write), and writes
    nothing."""
    sha = folder_moved(client, wiki)
    body = review_changes(client, "alice")
    assert move_backs(body) == [(sha, "spaces/dev/f/")], move_backs(body)
    seen = {who: review_changes(client, who) for who in ("vera", "bob", "erin")}
    assert say.moved_out_page("spaces/dev/f/") in html.unescape(seen["vera"])
    assert IN in seen["bob"] and sha[:7] not in seen["erin"]
    for who in ("vera", "bob", "erin"):
        assert "/changes/restore" not in seen[who], who
        sign_in(client, who)
        answers = [client.post("/changes/restore", data={"sha": s, "from": f, "back": "/changes"}, headers=HOST)
                   for s, f in ((sha, "spaces/dev/f/"), (sha, ""), ("0" * 40, "spaces/dev/f/"))]
        assert [r.status_code for r in answers] == [403 if who == "vera" else 404] * 3, (who, [r.status_code for r in answers])
        assert len({r.get_data() for r in answers}) == 1, who
    assert not (wiki / layout.space("dev", "f/p.md")).exists()


def test_a_moves_restore_names_a_page_made_meanwhile_and_brings_nothing_back(client, wiki):
    """A new q in dev at the old name: carol's Restore brings nothing back
    and Changes says which page stops it; with q gone and p brought back
    from Deleted Pages, the Restore brings q back and leaves p."""
    sha = folder_moved(client, wiki)
    sign_in(client, "carol")
    assert client.post("/api/save/spaces/dev/f/q", data={"content": "# Q\n\nA new q.\n"}, headers=HOST).status_code == 200
    assert move_backs(client.get("/changes", headers=HOST).get_data(as_text=True)) == [(sha, "spaces/dev/f/")]
    resp = client.post("/changes/restore", data={"sha": sha, "from": "spaces/dev/f/", "back": "/changes"}, headers=HOST)
    said = html.unescape(client.get(resp.headers["Location"], headers=HOST).get_data(as_text=True))
    assert "Not restored. Nothing was restored: pages are at these names again: spaces/dev/f/q" in said, said
    assert not (wiki / layout.space("dev", "f/p.md")).exists()
    assert client.post("/delete/spaces/dev/f/q", headers=HOST).status_code == 302
    pages = deleted_pages(client)
    assert client.post(pages[layout.space("dev", "f/p")], headers=HOST).status_code == 302
    resp = client.post("/changes/restore", data={"sha": sha, "from": "spaces/dev/f/", "back": "/changes"}, headers=HOST)
    assert resp.status_code == 303 and "restore_refused" not in resp.headers["Location"]
    assert (wiki / layout.space("dev", "f/q.md")).read_text() == "# Q\n\nThe q.\n"
    assert git(wiki, "show", "--name-only", "--format=", "HEAD").split() == [layout.space("dev", "f/q.md")]


def test_restore_page_brings_a_folders_move_back_for_who_writes_where_it_left(client, wiki):
    """restore_page with the folder and the move's version: bob's
    assistant (in ops alone) and a connection of carol's not given dev are
    told what a version that isn't there tells them, and nothing is
    written; carol's own brings p and q back in dev, in one commit with
    her summary."""
    sha = folder_moved(client, wiki)
    narrow = connect(client, "carol", "carol-pw", see=["space:main"])
    for who, access in (("bob", USERS["bob"][1]), ("carol given main", narrow)):
        said = [errors(client, access, "restore_page", slug="spaces/dev/f/", version=v) for v in (sha[:12], "0" * 12)]
        assert said[0][0].replace(sha[:12], "0" * 12) == said[1][0] and said[0][1] and "No move 000000000000" in said[1][0], (who, said)
    assert not (wiki / layout.space("dev", "f/p.md")).exists()
    out, failed = errors(client, USERS["carol"][1], "restore_page", slug="spaces/dev/f/", version=sha[:7], summary="bring f back")
    assert not failed and out.startswith("Restored 2 pages as they were before the move."), out
    assert layout.space("ops") not in out, out
    assert (wiki / layout.space("dev", "f/p.md")).read_text() == "# P\n\nThe p.\n" and (wiki / layout.space("ops", "f/p.md")).exists()
    assert git(wiki, "log", "-1", "--format=%an|%s") == f"carol|Restore spaces/dev/f/ from before {sha[:7]}: bring f back (MCP)"


def commit_by_hand(w, msg, moves=(), writes=()):
    """writes committed, then moves made with git mv (and what writes gave
    the new names) committed as msg, as someone may in git; its sha."""
    for path, text in writes:
        (w / path).parent.mkdir(parents=True, exist_ok=True)
        (w / path).write_text(text)
    git(w, "add", "-A")
    git(w, "commit", "-qm", "setup " + msg, "--allow-empty")
    for old, new in moves:
        (w / new).parent.mkdir(parents=True, exist_ok=True)
        git(w, "mv", old, new)
    git(w, "commit", "-qm", msg)
    return git(w, "log", "-1", "--format=%H")


def restore_move(client, sha, frm):
    r = client.post("/changes/restore", data={"sha": sha, "from": frm, "back": "/changes"}, headers=HOST)
    return r.status_code, r.get_data()


def test_a_short_page_whose_link_the_move_rebased_comes_back_with_the_rest(client, wiki):
    """alice moves dev's f (a short p with a relative link to plans, a
    longer q) to ops/sub/f: the move re-bases p's link, so git sees p
    deleted and added, not renamed; carol's Restore brings both back, and
    is offered until both are."""
    (wiki / layout.space("dev", "f")).mkdir(parents=True)
    (wiki / layout.space("dev", "f/p.md")).write_text("# P\n\nSee [plans](../../../plans).\n")
    (wiki / layout.space("dev", "f/q.md")).write_text("# Q\n\nThe q, a page with some more words in it so it is longer than "
                                             "one line of text here.\nSee [plans](../../../plans).\n")
    git(wiki, "add", "-A")
    git(wiki, "commit", "-qm", "f")
    out = mcp(client, "alice", "rename_page", slug="spaces/dev/f/", new_slug=layout.space("ops", "sub/f"))
    out = mcp(client, "alice", "rename_page", slug="spaces/dev/f/", new_slug=layout.space("ops", "sub/f"), confirm=confirm_of(out))
    sha = git(wiki, "log", "-1", "--format=%H")
    assert "D\tspaces/dev/f/p.md" in git(wiki, "diff-tree", "-M", "-r", "--name-status", sha + "^", sha), out
    sign_in(client, "carol")
    assert client.post("/delete/spaces/dev/roadmap", headers=HOST).status_code == 302   # Undo, not Restore, beside a delete
    assert move_backs(client.get("/changes", headers=HOST).get_data(as_text=True)) == [(sha, "spaces/dev/f/")]
    out, failed = errors(client, USERS["carol"][1], "restore_page", slug="spaces/dev/f/", version=sha[:12])
    assert not failed and out.startswith("Restored 2 pages"), out
    assert (wiki / layout.space("dev", "f/p.md")).read_text() == "# P\n\nSee [plans](../../../plans).\n"


def test_a_hand_made_commit_across_spaces_brings_back_only_what_left_where_the_asker_writes(client, wiki):
    """One hand-made commit: dev's g/a to ops (its text changed on the way),
    ops' h/b to dev, ops' k to the main space, ops' run to alice's space.
    carol (dev alone) gets a back in dev as it was, and nothing else,
    through every from; the ops texts reach no place."""
    sha = commit_by_hand(wiki, "mixed", writes=[(layout.space("dev", "g/a.md"), "# A\n\nDev text a.\n"),
                                                (layout.space("ops", "h/b.md"), "# B\n\nOps secret b.\n"),
                                                (layout.space("ops", "k.md"), "# K\n\nOps secret k.\n")],
                         moves=[(layout.space("dev", "g/a.md"), layout.space("ops", "g/a.md")), (layout.space("ops", "h/b.md"), layout.space("dev", "h/b.md")),
                                (layout.space("ops", "k.md"), "k.md"), (layout.space("ops", "run.md"), layout.own("alice", "run.md"))])
    (wiki / layout.space("ops", "g/a.md")).write_text("# A in ops\n\nAll new words, nothing like the old.\n")
    git(wiki, "commit", "-q", "--amend", "-am", "mixed")
    sha = git(wiki, "log", "-1", "--format=%H")
    sign_in(client, "carol")
    nothing = restore_move(client, "0" * 40, "")
    for frm in ("spaces/ops/", layout.space("ops", "h"), "../spaces/ops", "/spaces/ops/", "spaces/~/alice/", "spaces/dev/h/",
                "spaces//ops/", "SPACES/OPS/", "k", "spaces/dev/f/../../ops/"):
        assert restore_move(client, sha, frm)[0] == nothing[0] == 404, frm
    assert restore_move(client, sha, "spaces/dev/g//")[0] == 303
    assert (wiki / layout.space("dev", "g/a.md")).read_text() == "# A\n\nDev text a.\n"
    assert git(wiki, "show", "--name-only", "--format=", "HEAD").split() == [layout.space("dev", "g/a.md")]
    assert "secret" not in git(wiki, "show", "HEAD")
    out, failed = errors(client, USERS["carol"][1], "restore_page", slug="/", version=sha[:12])
    assert failed and "back already" in out, out


def test_commits_that_took_nothing_out_of_the_askers_space_answer_as_none(client, wiki):
    """A move between ops and alice's space, a rename inside dev, a sha of
    a tree: carol is told as for a commit that isn't there. A delete in
    dev took road2 out of its folder: its Restore brings it back."""
    other = commit_by_hand(wiki, "others", moves=[(layout.space("ops", "run.md"), layout.own("alice", "run.md"))])
    inside = commit_by_hand(wiki, "inside", moves=[(layout.space("dev", "roadmap.md"), layout.space("dev", "road2.md"))])
    git(wiki, "rm", "-q", layout.space("dev", "road2.md"))
    git(wiki, "commit", "-qm", "del")
    deleted = git(wiki, "log", "-1", "--format=%H")
    tree = git(wiki, "rev-parse", "HEAD^{tree}")
    sign_in(client, "carol")
    nothing = restore_move(client, "0" * 40, "")
    for sha in (other, inside, tree, other[:7]):
        assert restore_move(client, sha, "") == nothing, sha
    for sha in (other, inside):
        a = errors(client, USERS["carol"][1], "restore_page", slug="spaces/", version=sha[:12])
        b = errors(client, USERS["carol"][1], "restore_page", slug="spaces/", version="0" * 12)
        assert a[1] and a[0].replace(sha[:12], "0" * 12) == b[0], (sha, a, b)
    assert not (wiki / layout.space("ops", "run.md")).exists()
    sign_in(client, "bob")
    assert restore_move(client, deleted, "spaces/dev/") == nothing
    sign_in(client, "carol")
    assert restore_move(client, deleted, "spaces/dev/")[0] == 303
    assert (wiki / layout.space("dev", "road2.md")).read_text() == "# Roadmap\n"


def test_a_folder_moved_with_its_guide_comes_back_whole_for_who_writes_the_guide(client, wiki):
    """A hand-made move of dev's g, its guide AGENTS.md and a page, to ops:
    alice, who writes in dev but not its guide, brings back nothing and is
    told on Changes which guide stops it, as for a page at an old name
    (not a bare 403); carol, made an owner of dev, brings back both."""
    sha = commit_by_hand(wiki, "guide", writes=[(layout.space("dev", "g/AGENTS.md"), "# Rules\n\nBe kind.\n"),
                                                (layout.space("dev", "g/a.md"), "# A\n")],
                         moves=[(layout.space("dev", "g/AGENTS.md"), layout.space("ops", "g/AGENTS.md")), (layout.space("dev", "g/a.md"), layout.space("ops", "g/a.md"))])
    resp = client.post("/changes/restore", data={"sha": sha, "from": "spaces/dev/g/", "back": "/changes"}, headers=HOST)
    assert resp.status_code == 303 and "restore_refused=" in resp.headers["Location"], (resp.status_code, resp.headers)
    said = html.unescape(client.get(resp.headers["Location"], headers=HOST).get_data(as_text=True))
    assert "Not restored. Nothing was restored: spaces/dev/g/AGENTS is among the pages." in said and "it is a guide" in said, said
    assert not (wiki / layout.space("dev", "g/a.md")).exists()
    (wiki / layout.member_list("dev")).write_text("members = @dev, carol:owns\n")
    sign_in(client, "carol")
    assert until(lambda: restore_move(client, sha, "spaces/dev/g/")[0] == 303 and (wiki / layout.space("dev", "g/a.md")).exists())
    assert (wiki / layout.space("dev", "g/AGENTS.md")).read_text() == "# Rules\n\nBe kind.\n" and (wiki / layout.space("dev", "g/a.md")).exists()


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
