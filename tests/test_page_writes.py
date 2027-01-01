"""Each page write through both doors, the browser's route and the MCP
tool, on the same wiki: the same checks and the same care for text not
yet in git, whichever door it came through (go/internal/content/pageops*.go)."""

import html
import json
import os
import re
import socket
import subprocess
from concurrent.futures import ThreadPoolExecutor
from io import BytesIO
from urllib.parse import parse_qs, quote, urlparse

import pytest

from tests import layout
from tests import settings
from tests.conftest import bare, HOST, append_yes, confirm_of, notes_zip, promote_yes, put_yes, own_tasks_file, space_of, tick_fields, write_page

pytestmark = pytest.mark.skipif(not settings.GIT_ENABLED, reason="git not installed")

TOKEN = "test-token"
OWN = layout.own(settings.TEST_USER)   # the signed-in user's own space: their tasks and pins
DOORS = ["browser", "mcp"]


@pytest.fixture()
def wiki(git_wiki_dir, monkeypatch):
    monkeypatch.setattr(settings, "MCP_TOKEN", TOKEN)
    return git_wiki_dir


@pytest.fixture()
def client(wiki, client):
    """The server started with the token set, so its settings commit comes first."""
    return client


def git(wiki, *args, space=layout.MAIN):
    """git in the space's repository (main's unless named), paths relative to it."""
    return subprocess.run(["git", *args], cwd=wiki / space, capture_output=True, text=True, check=True,
                          env=settings.GIT_ENV).stdout


def commit(wiki, slug, text, message=None):
    """The page written and committed in its space's repository; that commit."""
    write_page(wiki, slug, text)
    git(wiki, "add", "-A", space=space_of(slug))
    git(wiki, "commit", "-q", "-m", message or f"Write {slug}", space=space_of(slug))
    return git(wiki, "rev-parse", "HEAD", space=space_of(slug)).strip()


def subjects(wiki, space=layout.MAIN):
    return git(wiki, "log", "--format=%s", space=space).splitlines()


def stale_lock(wiki):
    """The main space's index.lock as a stopped git left it: no save waits for it."""
    lock = wiki / "main/.git" / "index.lock"
    lock.write_text("")
    os.utime(lock, (1, 1))
    return lock


def in_history(wiki, text):
    """Whether some commit holds text (a line added by it)."""
    return any(line == "+" + text for line in git(wiki, "log", "-p", "--format=").splitlines())


def mcp(client, tool, token=TOKEN, **args):
    """A tool's text, and whether it is an error."""
    resp = client.post("/mcp", headers={**HOST, "Authorization": f"Bearer {token}"}, json={
        "jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": tool, "arguments": args}})
    result = resp.get_json()["result"]
    return result["content"][0]["text"], result["isError"]


# Each write through a door: True when it was done, False when refused.

def delete(client, door, slug, token=TOKEN):
    if door == "browser":
        return client.post(f"/delete/{slug}", headers=HOST).status_code == 302
    return not mcp(client, "delete_page", token, slug=slug)[1]


def rename(client, door, slug, new, token=TOKEN):
    if door == "browser":
        resp = client.post(f"/rename/{slug}", data={"new_name": new}, headers=HOST)
        return resp.status_code == 302 and resp.headers["Location"] == f"/page/{new}"
    return not mcp(client, "rename_page", token, slug=slug, new_slug=new)[1]


def restore(client, door, slug, sha, token=TOKEN):
    if door == "browser":
        return client.post(f"/restore/{slug}/{sha}", headers=HOST).status_code == 302
    return not mcp(client, "restore_page", token, slug=slug, version=sha)[1]


def create(client, door, slug, token=TOKEN):
    if door == "browser":
        resp = client.post("/new", data={"slug": slug}, headers=HOST)
        return resp.status_code == 302
    return not mcp(client, "write_page", token, slug=slug, content="# New\n")[1]


def append_idea(client, door, note):
    """The note appended to main/plans as its section Idea, with the yes to
    the question of its move from the user's own space into the main space."""
    form = {"page": "main/plans", "heading": "Idea"}
    if door == "browser":
        client.post(f"/append/{note}", data={**form, "confirmed": append_yes(client, note, **form)}, headers=HOST)
    else:
        mcp(client, "file_note", slug=note, **form, confirm=confirm_of(mcp(client, "file_note", slug=note, **form)[0]))


@pytest.mark.parametrize("door", DOORS)
class TestTextNotInGit:
    """A page's uncommitted text (an auto-save left, an edit on disk) is
    committed before a write replaces or removes it: it stays in history."""

    def test_delete(self, client, wiki, door):
        commit(wiki, "main/p", "# P\n\nCommitted.\n")
        write_page(wiki, "main/p", "# P\n\nOnly on disk.\n")
        assert delete(client, door, "main/p")
        assert not (wiki / "main/p.md").exists()
        assert in_history(wiki, "Only on disk.")
        assert git(wiki, "status", "--porcelain") == ""

    def test_restore(self, client, wiki, door):
        v1 = commit(wiki, "main/p", "# P\n\nv1\n")
        commit(wiki, "main/p", "# P\n\nv2\n")
        write_page(wiki, "main/p", "# P\n\nOnly on disk.\n")
        assert restore(client, door, "main/p", v1)
        assert (wiki / "main/p.md").read_text() == "# P\n\nv1\n"
        assert in_history(wiki, "Only on disk.")

    def test_rename_commits_it_apart(self, client, wiki, door):
        """The rename's own commit only moves the page."""
        commit(wiki, "main/p", "# P\n\nCommitted.\n")
        write_page(wiki, "main/p", "# P\n\nOnly on disk.\n")
        assert rename(client, door, "main/p", "main/q")
        assert (wiki / "main/q.md").read_text() == "# P\n\nOnly on disk.\n"
        assert subjects(wiki)[1] == "Save main/p"
        stat = git(wiki, "show", "-M", "--format=", "--name-status", "HEAD")
        assert stat.startswith("R100")


    def test_move_a_note_into_the_wiki(self, client, wiki, door):
        note = client.post("/api/notes", data={"title": "Idea"}, headers=HOST).get_json()["slug"]
        write_page(wiki, note, "# Idea\n\nOnly on disk.\n")
        # From the user's own space into the main space: asked first, then moved with the yes.
        if door == "browser":
            yes = promote_yes(client, note, folder=layout.MAIN, name="idea")
            client.post(f"/promote/{note}", data={"folder": layout.MAIN, "name": "idea", "confirmed": yes}, headers=HOST)
        else:
            mcp(client, "file_note", slug=note, folder=layout.MAIN, name="idea", confirm=confirm_of(mcp(client, "file_note", slug=note, folder=layout.MAIN, name="idea")[0]))
        assert (wiki / "main/idea.md").read_text() == "# Idea\n\nOnly on disk.\n"
        assert subjects(wiki, OWN)[1] == f"Save {note}"

    def test_append_a_note_to_a_page(self, client, wiki, door):
        commit(wiki, "main/plans", "# Plans\n")
        note = client.post("/api/notes", data={"title": "Idea"}, headers=HOST).get_json()["slug"]
        write_page(wiki, note, "# Idea\n\nOnly on disk.\n")
        append_idea(client, door, note)
        assert "Only on disk." in (wiki / "main/plans.md").read_text()
        assert subjects(wiki, OWN)[1] == f"Save {note}"

    @pytest.mark.parametrize("br", ["\n", "\r", "\v", "\x1c", "\u0085", "\u2028"])
    def test_append_refuses_a_heading_with_a_line_break(self, client, wiki, door, br):
        """A section's heading is one line: one with a line break would put
        lines of its own into the page and into the links re-pointed at the
        section (the hub's here). Refused at either door, nothing written."""
        commit(wiki, "main/plans", "# Plans\n")
        note = client.post("/api/notes", data={"title": "Idea"}, headers=HOST).get_json()["slug"]
        commit(wiki, "main/hub", f"# Hub\n\n[[{note}]]\n")
        heading = "Idea" + br + "@other.md"
        if door == "browser":
            resp = client.post(f"/append/{note}", data={"page": "main/plans", "heading": heading}, headers=HOST)
            assert resp.status_code == 302 and "append_heading=" in resp.headers["Location"]
            shown = client.get(resp.headers["Location"], headers=HOST).get_data(as_text=True)
            assert "heading is one line" in shown
        else:
            text, err = mcp(client, "file_note", slug=note, page="main/plans", heading=heading)
            assert err and "heading is one line" in text, text
        assert (wiki / "main/plans.md").read_text() == "# Plans\n"
        assert (wiki / "main/hub.md").read_text() == f"# Hub\n\n[[{note}]]\n"
        assert (wiki / f"{note}.md").exists()

    @pytest.mark.parametrize("br", ["\n", "\x1c", "\u2028"])
    def test_a_title_with_a_line_break_makes_no_page(self, client, wiki, door, br):
        """A note's title, and a new page's name, are its first line "# …":
        one with a line break is refused, nothing made."""
        before = subjects(wiki)
        if door == "browser":
            resp = client.post("/api/notes", data={"title": "Idea" + br + "@other.md"}, headers=HOST)
            assert resp.status_code == 400 and "title is one line" in resp.get_data(as_text=True)
            assert client.post("/new", data={"slug": "Plan" + br + "@other.md"}, headers=HOST).status_code == 400
        else:
            text, err = mcp(client, "write_page", slug="main/Idea" + br + "@other.md", content="Body only.", note=True)
            assert err and "title is one line" in text, text
        assert git(wiki, "status", "--porcelain") == "" and subjects(wiki) == before, subjects(wiki)

    def test_append_keeps_what_the_page_held_too(self, client, wiki, door):
        """The page a note is appended to has text not in git yet: it gets
        its own commit first, through either door, so the append's commit
        holds only the append."""
        commit(wiki, "main/plans", "# Plans\n")
        write_page(wiki, "main/plans", "# Plans\n\nChanged on disk.\n")
        note = client.post("/api/notes", data={"title": "Idea", "content": "A thought."}, headers=HOST).get_json()["slug"]
        append_idea(client, door, note)
        assert "Changed on disk." in (wiki / "main/plans.md").read_text() and "## Idea" in (wiki / "main/plans.md").read_text()
        assert "Save main/plans" in subjects(wiki)[:3], subjects(wiki)[:4]
        shown = subprocess.run(["git", "show", "--format=", "HEAD", "--", "plans.md"], cwd=wiki / layout.MAIN, capture_output=True, text=True,
                               env=settings.GIT_ENV).stdout
        assert "+## Idea" in shown and "+Changed on disk." not in shown


def test_relink_keeps_what_the_page_held(client, wiki):
    """Did you mean (POST /relink, the browser's only: no tool points one
    missing link) on a page with text not in git: that text gets its own
    commit first, the relink's holds only the link."""
    commit(wiki, "main/journal/foo", "# Foo\n")
    commit(wiki, "main/plans", "# Plans\n\n[[foo]]\n")
    write_page(wiki, "main/plans", "# Plans\n\n[[foo]]\n\nChanged on disk.\n")
    resp = client.post("/relink", data={"slug": "main/foo", "on": "main/plans", "target": "main/journal/foo"}, headers=HOST)
    assert resp.status_code == 303
    assert (wiki / "main/plans.md").read_text() == "# Plans\n\n[[journal/foo|foo]]\n\nChanged on disk.\n"
    assert subjects(wiki)[:2] == ["Link to main/journal/foo on main/plans", "Save main/plans"]
    shown = git(wiki, "show", "--format=", "HEAD")
    assert "+[[journal/foo|foo]]" in shown and "+Changed on disk." not in shown
    assert git(wiki, "status", "--porcelain") == ""


@pytest.mark.parametrize("door", DOORS)
class TestRefused:
    """What neither door does; the wiki is left as it was."""

    def test_home_page_cant_be_deleted_or_renamed(self, client, wiki, door):
        head = subjects(wiki)
        assert not delete(client, door, "main/index")
        assert not rename(client, door, "main/index", "main/home")
        assert (wiki / "main/index.md").exists() and not (wiki / "main/home.md").exists()
        assert subjects(wiki) == head

    def test_rename_onto_an_existing_page(self, client, wiki, door):
        commit(wiki, "main/a", "# A\n")
        commit(wiki, "main/b", "# B\n")
        assert not rename(client, door, "main/a", "main/b")
        assert (wiki / "main/a.md").read_text() == "# A\n" and (wiki / "main/b.md").read_text() == "# B\n"

    def test_missing_page(self, client, wiki, door):
        head = subjects(wiki)
        assert not delete(client, door, "main/nothing")
        assert not rename(client, door, "main/nothing", "main/something")
        assert subjects(wiki) == head

    def test_restore_to_the_text_it_has_commits_nothing(self, client, wiki, door):
        v1 = commit(wiki, "main/p", "# P\n\nv1\n")
        head = subjects(wiki)
        restore(client, door, "main/p", v1)
        assert subjects(wiki) == head

    def test_restore_to_a_version_without_text(self, client, wiki, door):
        """The commit that deleted the page has no text to go back to."""
        commit(wiki, "main/p", "# P\n")
        (wiki / "main/p.md").unlink()
        git(wiki, "commit", "-qam", "Delete main/p")
        gone = git(wiki, "rev-parse", "HEAD").strip()
        assert not restore(client, door, "main/p", gone)
        assert not (wiki / "main/p.md").exists()

    def test_create_over_an_existing_page_keeps_it(self, client, wiki, door):
        commit(wiki, "main/p", "# P\n\nKept.\n")
        create(client, door, "main/p")
        assert (wiki / "main/p.md").read_text() == "# P\n\nKept.\n"


@pytest.mark.parametrize("door", DOORS)
class TestAnotherUsersPrivatePage:
    """alice can't touch bob's private pages, nor learn they exist."""

    @pytest.fixture()
    def bobs(self, client, wiki, monkeypatch):
        monkeypatch.setattr(settings, "MCP_TOKEN", "")
        monkeypatch.setattr(settings, "USERS", {"alice": ("alice-pw", "alice-token"), "bob": ("bob-pw", "")})
        client.post("/login", data={"username": "alice", "password": "alice-pw"}, headers=HOST)
        v1 = commit(wiki, layout.own("bob", "diary"), "# Diary\n\nv1\n")
        commit(wiki, layout.own("bob", "diary"), "# Diary\n\nv2\n")
        return v1

    def test_delete_rename_restore(self, client, wiki, door, bobs):
        head = subjects(wiki)
        assert not delete(client, door, layout.own("bob", "diary"), "alice-token")
        assert not rename(client, door, layout.own("bob", "diary"), "diary", "alice-token")
        assert not restore(client, door, layout.own("bob", "diary"), bobs, "alice-token")
        assert (wiki / layout.own("bob", "diary.md")).read_text() == "# Diary\n\nv2\n"
        assert subjects(wiki) == head

    def test_create_in_bobs_folder(self, client, wiki, door, bobs):
        create(client, door, layout.own("bob", "mine"), "alice-token")
        assert not (wiki / layout.own("bob", "mine.md")).exists()

    def test_rename_into_bobs_folder(self, client, wiki, door, bobs):
        commit(wiki, "main/p", "# P\n")
        assert not rename(client, door, "main/p", layout.own("bob", "p"), "alice-token")
        assert (wiki / "main/p.md").exists() and not (wiki / layout.own("bob", "p.md")).exists()

    def test_answers_dont_tell_it_exists(self, client, wiki, door, bobs):
        """The same answer as for a page that isn't there."""
        if door == "browser":
            for url in (f"/delete/{layout.own("bob", "diary")}", f"/rename/{layout.own("bob", "diary")}", f"/restore/{layout.own("bob", "diary")}/{bobs}"):
                assert client.post(url, data={"new_name": "x"}, headers=HOST).status_code == 404, url
        else:
            text, _ = mcp(client, "delete_page", "alice-token", slug=layout.own("bob", "diary"))
            missing, _ = mcp(client, "delete_page", "alice-token", slug=layout.own("bob", "nothing"))
            assert text == missing.replace("nothing", "diary")


def test_a_confirmed_change_of_a_guide_keeps_its_text_not_yet_in_git(client, wiki):
    """The guide as written by hand, which an assistant's change was made
    from, is in the history as the change is confirmed, in a commit of its own."""
    commit(wiki, "main/wiki-guide", "# Guide\n")
    write_page(wiki, "main/wiki-guide", "# Guide\n\nBy hand.\n")
    guides = re.findall(r"main/[\w/-]+:[0-9a-f]{8}", mcp(client, "read_guides", slug="main/x")[0])
    assert not mcp(client, "append_to_page", slug="main/wiki-guide", content="Proposed.", guides=guides)[1]
    shown = re.search(r'name="id" value="([^"]+)"', client.get("/guide-proposals", headers=HOST).get_data(as_text=True)).group(1)
    before = len(subjects(wiki))
    assert client.post("/guide-proposals/confirm", data={"id": shown}, headers=HOST).status_code == 303
    assert (wiki / "main/wiki-guide.md").read_text() == "# Guide\n\nBy hand.\n\nProposed.\n"
    assert len(subjects(wiki)) == before + 2 and git(wiki, "show", "HEAD~1:wiki-guide.md") == "# Guide\n\nBy hand.\n"


def test_a_refused_change_commits_nothing(client, wiki):
    """An edit that doesn't apply leaves the page's uncommitted text as it was."""
    commit(wiki, "main/p", "# P\n\nCommitted.\n")
    write_page(wiki, "main/p", "# P\n\nOnly on disk.\n")
    head = subjects(wiki)
    text, err = mcp(client, "edit_page", slug="main/p", old_string="Not there.", new_string="x")
    assert err and "not found" in text
    assert subjects(wiki) == head and git(wiki, "status", "--porcelain").strip() == "M p.md"


def test_an_import_keeps_the_homes_text_not_yet_in_git(client, wiki):
    """Import pages (the browser's door alone: no tool imports) adds a line
    to the home page: what the home held on disk is committed first, in a
    commit of its own, and the import's adds only its line."""
    commit(wiki, "main/index", "# Home\n\nCommitted.\n")
    write_page(wiki, "main/index", "# Home\n\nCommitted.\n\nOnly on disk.\n")
    resp = client.post("/import", data={"file": (BytesIO(notes_zip()), "My Vault.zip")}, headers=HOST, follow_redirects=True)
    id = re.search(r'name="id" value="([0-9a-f]{32})"', resp.get_data(as_text=True))[1]
    assert client.post("/import/apply", data={"id": id}, headers=HOST).status_code == 303
    assert subjects(wiki)[:2] == ["Import 2 pages and 1 file from My Vault", "Save main/index"]
    assert "+Only on disk." in git(wiki, "show", "--format=", "HEAD~1") and git(wiki, "status", "--porcelain").strip() == ""
    added = [line for line in git(wiki, "show", "--format=", "--", "index.md").splitlines() if line.startswith("+") and not line.startswith("+++")]
    assert added == ["+", "+- [[my-vault/index|My Vault]]"]   # after a blank line, as the text ends in a paragraph


class TestOneWriteAtATime:
    """Writes to pages run one at a time (pagesMu), from the read each
    decides on to its commit: none loses another's change."""

    def test_concurrent_appends_keep_every_line(self, client, wiki):
        commit(wiki, "main/log", "# Log\n")
        lines = [f"Entry {i}." for i in range(16)]
        with ThreadPoolExecutor(len(lines)) as pool:
            results = list(pool.map(lambda line: mcp(client, "append_to_page", slug="main/log", content=line), lines))
        assert not any(err for _, err in results), results
        text = (wiki / "main/log.md").read_text()
        assert all(line in text for line in lines), text

    def test_appends_and_ticks_at_once(self, client, wiki):
        """Ticked checkboxes (the browser) and appends (MCP) at once."""
        commit(wiki, "main/todo", "# Todo\n\n" + "".join(f"- [ ] box {i}\n" for i in range(4)))

        def tick(i):
            return client.post("/api/toggle-checkbox/main/todo", data=tick_fields(f"- [ ] box {i}"), headers=HOST).status_code

        def append(i):
            return mcp(client, "append_to_page", slug="main/todo", content=f"Line {i}.")[1]

        with ThreadPoolExecutor(8) as pool:
            ticks = [pool.submit(tick, i) for i in range(4)]
            appends = [pool.submit(append, i) for i in range(8)]
        assert all(t.result() == 200 for t in ticks)
        assert not any(a.result() for a in appends)
        text = (wiki / "main/todo.md").read_text()
        assert all(f"Line {i}." in text for i in range(8)), text
        assert all(f"- [x] box {i} " in text for i in range(4)), text


@pytest.fixture()
def full(wiki, monkeypatch):
    """A wiki holding more than its storage-max (go/internal/store/storage.go)."""
    monkeypatch.setattr(settings, "CONFIG_FILE", "storage-max = 10KB\n")
    (wiki / layout.uploads()).mkdir(exist_ok=True)
    (wiki / layout.uploads() / "big.bin").write_bytes(b"x" * 20_000)
    return wiki


def note(client, door, title, token=TOKEN):
    if door == "browser":
        return client.post("/api/notes", data={"title": title}, headers=HOST).status_code == 200
    return not mcp(client, "write_page", token, note=True, content=f"# {title}\n")[1]


@pytest.mark.parametrize("door", DOORS)
class TestWikiFull:
    """storage-max: nothing new once the wiki would hold more; an edit, a
    restore, a rename or a delete still goes through, so typed text is never
    refused and there is always a way to make room."""

    def test_nothing_new(self, client, full, door):
        client.get("/", headers=HOST)   # started: its settings committed
        head = subjects(full)
        assert not create(client, door, "main/new-page")
        assert not note(client, door, "Idea")
        assert not (full / "main/new-page.md").exists() and not list(full.glob("*idea*"))
        assert subjects(full) == head

    def test_the_refusal_says_why(self, client, full, door):
        if door == "browser":
            resp = client.post("/new", data={"slug": "main/new-page"}, headers=HOST)
            assert resp.status_code == 507
            text = resp.get_data(as_text=True)
        else:
            text, is_error = mcp(client, "write_page", slug="main/new-page", content="# New\n")
            assert is_error
        assert "The wiki is full:" in text and "of 10 KB used" in text and "Delete pages or files" in text

    def test_edits_restores_renames_and_deletes_go_through(self, client, full, door):
        v1 = commit(full, "main/p", "# P\n\nv1\n")
        commit(full, "main/p", "# P\n\nv2\n")
        if door == "browser":
            resp = client.post("/api/save/main/p", data={"done": "1", "content": "# P\n\n" + "more " * 1000}, headers=HOST)
            assert resp.status_code == 200
        else:
            assert not mcp(client, "append_to_page", slug="main/p", content="more " * 1000)[1]
        assert "more more" in (full / "main/p.md").read_text()
        assert restore(client, door, "main/p", v1)
        assert rename(client, door, "main/p", "main/q")
        assert delete(client, door, "main/q")

    def test_room_again_once_deleted(self, client, full, door):
        """A delete through Zonewiki counts at once (one on disk within seconds)."""
        commit(full, "main/big", "# Big\n\n" + "x" * 20_000)
        assert not create(client, door, "main/new-page")
        (full / layout.uploads(name="big.bin")).unlink()
        assert delete(client, door, "main/big")
        assert create(client, door, "main/new-page")


class TestWrites:
    def test_a_page_keeps_its_permissions(self, client, wiki):
        """Written atomically (a new file renamed into place), with the mode it had."""
        commit(wiki, "main/p", "# P\n")
        (wiki / "main/p.md").chmod(0o600)
        assert not mcp(client, "append_to_page", slug="main/p", content="More.")[1]
        assert "More." in (wiki / "main/p.md").read_text()
        assert (wiki / "main/p.md").stat().st_mode & 0o777 == 0o600
        assert not [f for f in wiki.iterdir() if ".tmp-" in f.name]


class TestCommits:
    def test_only_the_writes_files_go_in(self, client, wiki):
        """What is staged by hand stays staged, out of Zonewiki's commit."""
        (wiki / "main/notes.txt").write_text("by hand\n")
        git(wiki, "add", "notes.txt")
        assert create(client, "browser", "main/fresh")
        assert git(wiki, "show", "--format=", "--name-only", "HEAD").split() == ["fresh.md"]
        assert git(wiki, "diff", "--cached", "--name-only").split() == ["notes.txt"]

    @pytest.mark.parametrize("door", DOORS)
    def test_a_page_git_ignores_is_written_not_committed(self, client, wiki, door):
        """A folder in .gitignore: its pages are written, not refused."""
        (wiki / "main/.gitignore").write_text("journal/\n")
        git(wiki, "add", ".gitignore")
        git(wiki, "commit", "-m", "ignore journal")
        head = git(wiki, "rev-parse", "HEAD")
        assert create(client, door, "main/journal/day")
        assert (wiki / "main/journal" / "day.md").exists()
        assert git(wiki, "rev-parse", "HEAD") == head
        if door == "browser":
            # Without the hash of the text it goes over, which no version keeps: refused.
            data = {"content": "# Day\n\nMore.\n"}
            assert client.post("/api/save/main/journal/day", data=data, headers=HOST).status_code == 409
            assert "More." not in (wiki / "main/journal" / "day.md").read_text()
            data["file_hash"] = client.post("/api/page-hash/main/journal/day", headers=HOST).get_json()["file_hash"]
            resp = client.post("/api/save/main/journal/day", data=data, headers=HOST)
            assert resp.status_code == 200, resp.get_data(as_text=True)
        else:
            text, err = mcp(client, "append_to_page", slug="main/journal/day", content="More.")
            assert not err, text
        assert "More." in (wiki / "main/journal" / "day.md").read_text()
        assert delete(client, door, "main/journal/day")
        assert not (wiki / "main/journal" / "day.md").exists()

    @pytest.mark.parametrize("door", DOORS)
    def test_a_rename_with_links_left_is_done(self, client, wiki, door):
        """A page that can't be read (a socket by a page's name, which no one
        opens) keeps its links, and the rename is done: no error, the MCP tool
        says what was left."""
        commit(wiki, "main/p", "# P\n")
        commit(wiki, "main/ref", "# Ref\n\n[[p]]\n")
        with socket.socket(socket.AF_UNIX) as broken:
            broken.bind(str(wiki / "main/broken.md"))
        if door == "browser":
            resp = client.post("/rename/main/p", data={"new_name": "main/q"}, headers=HOST)
            assert resp.status_code == 302 and resp.headers["Location"] == "/page/main/q"
        else:
            text, err = mcp(client, "rename_page", slug="main/p", new_slug="main/q")
            assert not err and "not every link" in text, text
            assert "broken" not in text      # which page kept its link is for the log: it may be one they don't see
        assert (wiki / "main/q.md").exists() and "[[q]]" in (wiki / "main/ref.md").read_text()
        assert subjects(wiki)[0].startswith("Rename main/p to main/q")

    @pytest.mark.parametrize("door", DOORS)
    def test_a_failed_commit_is_reported(self, client, wiki, door):
        """git can't commit (a stale index.lock): the write says so."""
        commit(wiki, "main/p", "# P\n")
        stale_lock(wiki)
        if door == "browser":
            resp = client.post("/new", data={"slug": "main/fresh"}, headers=HOST)
            assert resp.status_code == 500
        else:
            text, err = mcp(client, "append_to_page", slug="main/p", content="More.")
            assert err and "not committed" in text, text

    @pytest.mark.parametrize("door", DOORS)
    def test_text_not_in_git_that_cant_be_committed_stops_the_write(self, client, wiki, door):
        """Deleting it would lose it: nothing is deleted."""
        commit(wiki, "main/p", "# P\n\nCommitted.\n")
        write_page(wiki, "main/p", "# P\n\nOnly on disk.\n")
        stale_lock(wiki)
        assert not delete(client, door, "main/p")
        assert (wiki / "main/p.md").read_text() == "# P\n\nOnly on disk.\n"

    def test_drafts_keep_their_author_when_the_commit_fails(self, client, wiki, monkeypatch):
        """bob's auto-save, committed in his name before alice's write, even
        after a commit that failed in between."""
        monkeypatch.setattr(settings, "MCP_TOKEN", "")
        monkeypatch.setattr(settings, "USERS", {"alice": ("alice-pw", ""), "bob": ("bob-pw", "")})
        commit(wiki, "main/p", "# P\n\nv1\n")
        client.post("/login", data={"username": "bob", "password": "bob-pw"}, headers=HOST)
        saved = client.post("/api/save/main/p", data={"content": "# P\n\nbob's\n"}, headers=HOST)
        assert saved.status_code == 200
        lock = stale_lock(wiki)
        assert client.post("/api/save/main/p", data={"done": "1", "content": "# P\n\nbob's\n"}, headers=HOST).status_code == 500
        lock.unlink()
        client.post("/logout", headers=HOST)
        client.post("/login", data={"username": "alice", "password": "alice-pw"}, headers=HOST)
        assert client.post("/delete/main/p", headers=HOST).status_code == 302
        assert git(wiki, "log", "-2", "--format=%an %s").splitlines() == ["alice Delete main/p", "bob Save main/p"]


# ── Renaming a tag or list ──────────────────────────────────────

def tasks_file(wiki, name="tasks.json", list=""):
    """A task file's tasks: those of no list, or with list a list's
    (_tasks/lists/<list>/)."""
    return json.loads((wiki / layout.tasks() / (f"lists/{list}" if list else "") / name).read_text())


def stored_task(title, tags, closed_at=None):
    return {"id": f"{abs(hash(title)):032x}"[:32], "title": title, "description": "", "tags": tags,
            "start_date": None, "due_date": None, "created_at": "2001-01-01T10:00:00",
            "closed_at": closed_at, "wont_do": False, "keep": False, "last_done": None,
            "sort_order": None, "recurrence": None, "spawned_from": None, "history": [], "comments": []}


def rename_tag(client, door, tag, new, merge=False):
    """True when done, False when refused; the browser's refusal is a redirect to the dialog."""
    if door == "browser":
        resp = client.post("/tasks/rename", data={"tag": tag, "new_name": new}, headers=HOST)
        if merge and "rename_name=" in resp.headers["Location"]:
            yes = merge_in(client.get(resp.headers["Location"], headers=HOST).get_data(as_text=True))
            resp = client.post("/tasks/rename", data={"tag": tag, "new_name": new, "merge": yes}, headers=HOST)
        assert resp.status_code == 302
        return "rename_name=" not in resp.headers["Location"]
    return not mcp(client, "rename_task_tag", tag=tag, new_tag=new, merge=merge)[1]


def merge_in(page):
    """The yes the tag's rename dialog sends to merge (its hidden merge), "" for none."""
    m = re.search(r'name="merge" value="([^"]*)"', page)
    return html.unescape(m.group(1)) if m else ""


@pytest.fixture()
def shop(client, wiki):
    """A tag #shop: on open, completed and archived tasks, in a page's
    embeds and links; and a list of that name with a task in it, which is
    no tag: a tag's rename leaves it alone, its own rename the tag."""
    (wiki / layout.tasks_file()).write_text(json.dumps([
        stored_task("Milk", ["shop", "weekly"]),
        {**stored_task("See list", ["other"]), "description": "On [the tag](/tasks?tag=shop) and [the list](/tasks?list=shop)."}]))
    (wiki / layout.closed_file()).write_text(json.dumps([stored_task("Eggs", ["Shop"], "2099-01-01T10:00:00")]))
    (wiki / layout.closed_file(layout.MAIN, "2001-01")).write_text(json.dumps([{**stored_task("Old", ["shop"], "2001-01-01T10:00:00"), "list": "shop"}]))
    assert client.post("/tasks/new-list", data={"name": "shop", "pin": "0"}, headers=HOST).headers["Location"] == "/tasks?list=shop"
    commit(wiki, "main/lists", "# Lists\n\n[[tasks: list=shop view=open]]\n\n[[tasks: tag=shop,-x new=shop]]\n\n"
                          "[Go](/tasks?tag=shop), [the list](/tasks?list=shop&view=open), #shop\n\n`[[tasks: list=shop tag=shop]]`\n")
    return wiki


@pytest.mark.parametrize("door", DOORS)
def test_rename_tag_changes_it_everywhere_in_one_commit(client, shop, door):
    before = git(shop, "rev-parse", "HEAD").strip()
    assert rename_tag(client, door, "shop", "food")
    assert tasks_file(shop)[0]["tags"] == ["food", "weekly"]
    assert "(/tasks?tag=food) and [the list](/tasks?list=shop)" in tasks_file(shop)[1]["description"]
    assert tasks_file(shop, "closed.json")[0]["tags"] == ["food"]
    old = tasks_file(shop, "closed-2001-01.json")[0]
    assert old["tags"] == ["food"] and old["list"] == "shop"
    text = (shop / "main/lists.md").read_text()
    # The list of that name is no tag: it, its embed and its link stay.
    assert "[[tasks: list=shop view=open]]" in text and "[[tasks: tag=food,-x new=food]]" in text
    assert "(/tasks?tag=food), [the list](/tasks?list=shop&view=open), #shop" in text
    assert "`[[tasks: list=shop tag=shop]]`" in text   # prose and code stay
    assert len(git(shop, "log", "--format=%H", f"{before}..HEAD").split()) == 1
    assert git(shop, "status", "--porcelain", "--", "lists.md", layout.tasks()).strip() == ""
    page = client.get("/tasks?tag=food", headers=HOST).get_data(as_text=True)
    assert 'id="tag-rename-dialog"' in page and "Rename tag #food" in page
    assert 'data-place="list:shop"' in page


@pytest.mark.parametrize("door", DOORS)
def test_rename_tag_refuses_a_tag_no_one_has(client, shop, door):
    assert not rename_tag(client, door, "nosuch", "food")
    assert not rename_tag(client, door, "shop", "")
    assert not rename_tag(client, door, "shop", "a,b")
    assert "[[tasks: tag=shop,-x new=shop]]" in (shop / "main/lists.md").read_text()


@pytest.mark.parametrize("door", DOORS)
def test_rename_tag_onto_a_name_in_use_merges_only_when_asked(client, shop, door):
    assert not rename_tag(client, door, "shop", "weekly")
    assert tasks_file(shop)[0]["tags"] == ["shop", "weekly"]
    assert rename_tag(client, door, "shop", "weekly", merge=True)
    assert tasks_file(shop)[0]["tags"] == ["weekly"]
    assert tasks_file(shop, "closed.json")[0]["tags"] == ["weekly"]
    assert "Merge tag #shop into #weekly" in git(shop, "log", "-1", "--format=%s")


@pytest.mark.parametrize("door", DOORS)
def test_rename_tag_keeps_text_not_yet_in_git(client, shop, door):
    (shop / "main/lists.md").write_text((shop / "main/lists.md").read_text() + "\nA draft line\n")
    assert rename_tag(client, door, "shop", "food")
    text = (shop / "main/lists.md").read_text()
    assert "A draft line" in text and "tag=food" in text
    assert git(shop, "status", "--porcelain", "--", "lists.md").strip() == ""
    subjects = git(shop, "log", "-2", "--format=%s", "--", "lists.md").split("\n")
    assert subjects[0].startswith("Rename tag") and subjects[1].startswith("Save ")
    assert "A draft line" in git(shop, "show", "HEAD~1:lists.md")


@pytest.mark.parametrize("door", DOORS)
def test_a_corrupt_tasks_file_stops_a_tag_rename_with_nothing_written(client, shop, door):
    (shop / layout.closed_file()).write_text("{not json")
    before = (shop / "main/lists.md").read_text(), (shop / layout.tasks_file()).read_text()
    if door == "browser":
        assert client.post("/tasks/rename", data={"tag": "shop", "new_name": "food"}, headers=HOST).status_code == 503
    else:
        assert rename_tag(client, door, "shop", "food") is False
    assert ((shop / "main/lists.md").read_text(), (shop / layout.tasks_file()).read_text()) == before


def test_rename_tag_changing_only_the_case_is_no_merge(client, shop):
    assert rename_tag(client, "mcp", "weekly", "Weekly")
    assert tasks_file(shop)[0]["tags"] == ["shop", "Weekly"]
    assert not rename_tag(client, "mcp", "Weekly", "Weekly")


def test_rename_tag_works_on_a_plain_tag(client, shop):
    assert rename_tag(client, "browser", "weekly", "every-week")
    assert tasks_file(shop)[0]["tags"] == ["shop", "every-week"]


def test_rename_tag_to_its_own_name_changes_nothing(client, shop):
    head = git(shop, "rev-parse", "HEAD")
    resp = client.post("/tasks/rename", data={"tag": "weekly", "new_name": "#weekly"}, headers=HOST)
    assert resp.status_code == 302 and "rename_name" not in resp.headers["Location"]
    assert git(shop, "rev-parse", "HEAD") == head


def test_rename_tag_to_its_own_name_evens_out_the_spelling(client, shop):
    assert rename_tag(client, "browser", "shop", "shop")
    assert tasks_file(shop, "closed.json")[0]["tags"] == ["shop"]   # it was #Shop


def test_rename_tag_dialog_comes_back_offering_the_merge(client, shop):
    resp = client.post("/tasks/rename", data={"tag": "shop", "new_name": "weekly"}, headers=HOST)
    assert resp.headers["Location"] == "/tasks?tag=shop&rename_name=weekly"
    page = client.get(resp.headers["Location"], headers=HOST).get_data(as_text=True)
    dialog = page.split('<dialog id="tag-rename-dialog"', 1)[1].split("</dialog>", 1)[0]
    assert " data-open>" in dialog.split(">", 1)[0] + ">"
    assert merge_in(dialog).startswith("weekly#") and "already in use" in dialog and 'value="weekly"' in dialog


def test_rename_tag_dialog_says_the_servers_refusal_not_the_links(client, shop):
    """The tag's rename dialog says again on the server what the name it
    came back with is refused for, the merge offer too: a link's words are
    never shown, nor a merge offered that the server didn't put; and the
    merge's yes is to the name it was offered for alone."""
    fake = "Merge to keep your tasks: nothing is lost."
    page = client.get(f"/tasks?tag=shop&rename_name=food&rename_error={quote(fake)}&rename_merge=1", headers=HOST).get_data(as_text=True)
    dialog = page.split('<dialog id="tag-rename-dialog"', 1)[1].split("</dialog>", 1)[0]
    assert fake not in page and 'name="merge"' not in dialog and " data-open" not in dialog.split(">", 1)[0]
    page = client.get(f"/tasks?tag=shop&rename_name=a,b&rename_error={quote(fake)}", headers=HOST).get_data(as_text=True)
    dialog = page.split('<dialog id="tag-rename-dialog"', 1)[1].split("</dialog>", 1)[0]
    assert fake not in page and 'class="rename-error"' in dialog and " data-open" in dialog.split(">", 1)[0]
    yes = merge_in(client.get("/tasks?tag=shop&rename_name=weekly", headers=HOST).get_data(as_text=True))
    # The old merge=1, or a yes to another name, merges nothing.
    for name, merge in (("weekly", "1"), ("other", yes), ("other", "other#" + yes.split("#")[1])):
        resp = client.post("/tasks/rename", data={"tag": "shop", "new_name": name, "merge": merge}, headers=HOST)
        assert resp.headers["Location"] == f"/tasks?tag=shop&rename_name={name}", (name, merge)
    assert tasks_file(shop)[0]["tags"] == ["shop", "weekly"]
    assert client.post("/tasks/rename", data={"tag": "shop", "new_name": "weekly", "merge": yes}, headers=HOST).headers["Location"] == "/tasks?tag=weekly"
    assert tasks_file(shop)[0]["tags"] == ["weekly"]


# ── A new list (the Tasks page's ⋯ menu) ─────────────────────────

def new_list(client, name, **more):
    """The list's URL when made, None when the dialog comes back with a refusal."""
    resp = client.post("/tasks/new-list", data={"name": name, **more}, headers=HOST)
    assert resp.status_code == 302
    return None if "newlist_name=" in resp.headers["Location"] else resp.headers["Location"]


def test_new_list_makes_a_list_and_no_page(client, wiki):
    before, own_before = head(wiki), head(wiki, OWN)
    assert new_list(client, " #Shop  Runs ") == "/tasks?list=shop-runs"   # the list's page; it is pinned, for who made it
    assert not (wiki / "main/lists").exists()
    assert json.loads((wiki / layout.lists_file()).read_text()) == {   # with its tabs, Open alone
        "lists": [{"name": "shop-runs", "owners": [settings.TEST_USER], "tabs": [{"name": "Open", "open": "1"}]}]}
    own = json.loads(own_tasks_file(wiki, "lists.json").read_text())
    assert own["lists"] == [] and own["pinned"] == ["shop-runs"]
    assert git(wiki, "log", "--format=%s", f"{before}..HEAD").splitlines() == ["Create list #shop-runs"]
    assert git(wiki, "log", "--format=%s", f"{own_before}..HEAD", space=OWN).splitlines() == ["Pin a new list"]   # its pin, in the user's own space
    assert git(wiki, "show", "--name-only", "--format=", "HEAD").split() == [layout.lists_file("")]
    assert git(wiki, "show", "--name-only", "--format=", "HEAD", space=OWN).split() == [layout.lists_file("")]
    page = client.get("/tasks?list=shop-runs", headers=HOST).get_data(as_text=True)
    assert 'data-place="list:shop-runs"' in page                     # an entry in the list switcher
    assert "There is no list" not in page
    assert "tasks-made-first" not in page and "New tasks go into this list" not in page     # a pin takes no new task
    # A task made there is in the list.
    assert 'data-init-list="shop-runs"' in page


def test_new_list_of_a_tags_name_takes_no_task(client, shop):
    assert new_list(client, "weekly") == "/tasks?list=weekly"        # a tag of Milk's
    milk = tasks_file(shop)[0]
    assert milk["tags"] == ["shop", "weekly"] and "list" not in milk  # a tag is a tag: the tasks stay as they are


def test_new_list_refuses_a_list_there_is_and_no_name(client, shop):
    head = git(shop, "rev-parse", "HEAD")
    resp = client.post("/tasks/new-list", data={"name": "Shop"}, headers=HOST)
    assert resp.headers["Location"] == "/tasks?newlist_name=Shop&newlist_for="
    page = client.get(resp.headers["Location"], headers=HOST).get_data(as_text=True)
    assert 'id="list-new-dialog" class="modal" data-params="newlist_name newlist_for" data-open' in page    # the dialog again, saying why
    assert "There is a list #shop already" in page and 'value="Shop"' in page
    for name in ("", "  ", "#", "a,b", "x=y", "[x]", "a/b", "inbox", " #Inbox ", "none"):
        assert new_list(client, name) is None, name
    # inbox and none name the Inbox, the tasks in no list: the dialog says so.
    resp = client.post("/tasks/new-list", data={"name": "Inbox"}, headers=HOST)
    page = client.get(resp.headers["Location"], headers=HOST).get_data(as_text=True)
    assert "A list can&#39;t be called inbox: that names the Inbox, the tasks in no list" in page
    assert git(shop, "rev-parse", "HEAD") == head


def test_new_list_dialog_says_the_servers_refusal_not_the_links(client, shop):
    """New list… says again on the server what the name it came back with
    is refused for: a link's words are never shown in it."""
    fake = "Lists are full: delete #shop first."
    page = client.get(f"/tasks?newlist_name=food&newlist_error={quote(fake)}", headers=HOST).get_data(as_text=True)
    assert fake not in page and 'class="rename-error"' not in page.split('<dialog id="list-new-dialog"', 1)[1].split("</dialog>", 1)[0]
    page = client.get(f"/tasks?newlist_name=shop&newlist_error={quote(fake)}", headers=HOST).get_data(as_text=True)
    assert fake not in page and "There is a list #shop already" in page


def test_a_list_made_where_the_page_stays_answers_its_ref(client, wiki):
    """POST /api/tasks/lists (New list… in the dialog that moves tasks):
    the list as New list… makes it, answered as JSON: pinned, last, the
    first list too (a pin is a pill of the switcher, and takes no new task)."""
    before, own_before = head(wiki), head(wiki, OWN)
    resp = client.post("/api/tasks/lists", json={"name": " #Shop  Runs "}, headers=HOST)
    # It is said as the task app knows its lists: with its name and space.
    assert resp.status_code == 201 and resp.get_json() == {"ref": "shop-runs", "name": "shop-runs", "private": False, "space": "main",
                                                           "space_title": "Wiki", "store": "main", "owns": True, "pinned": True}
    registry = wiki / layout.lists_file()
    assert [l["name"] for l in json.loads(registry.read_text())["lists"]] == ["shop-runs"]
    assert json.loads(own_tasks_file(wiki, "lists.json").read_text())["pinned"] == ["shop-runs"]   # the pin is its maker's
    assert git(wiki, "log", "--format=%s", f"{before}..HEAD").splitlines() == ["Create list #shop-runs"]
    assert git(wiki, "log", "--format=%s", f"{own_before}..HEAD", space=OWN).splitlines() == ["Pin a new list"]
    assert git(wiki, "show", "--name-only", "--format=", "HEAD").split() == [layout.lists_file("")]
    resp = client.post("/api/tasks/lists", json={"name": "work"}, headers=HOST)
    assert resp.status_code == 201 and resp.get_json() == {"ref": "work", "name": "work", "private": False, "space": "main",
                                                           "space_title": "Wiki", "store": "main", "owns": True, "pinned": True}
    assert json.loads(own_tasks_file(wiki, "lists.json").read_text())["pinned"] == ["shop-runs", "work"]


def test_a_list_made_where_the_page_stays_says_why_not(client, shop):
    head = git(shop, "rev-parse", "HEAD")
    resp = client.post("/api/tasks/lists", json={"name": "Shop"}, headers=HOST)
    assert resp.status_code == 400 and resp.get_json() == {"error": "There is a list #shop already"}
    for body in ({}, {"name": ""}, {"name": "  "}, {"name": "a,b"}, {"name": 3}, {"name": "x", "private": "yes"},
                 {"name": "inbox"}, {"name": "None"}):  # the Inbox's names
        resp = client.post("/api/tasks/lists", json=body, headers=HOST)
        assert resp.status_code == 400 and resp.get_json()["error"], body
    assert client.post("/api/tasks/lists", data="[]", headers=HOST).status_code == 400
    assert git(shop, "rev-parse", "HEAD") == head
    # private as a boolean: the user's own list.
    resp = client.post("/api/tasks/lists", json={"name": "x", "private": True}, headers=HOST)
    assert resp.status_code == 201 and resp.get_json()["ref"] == "private/x"


def test_new_list_is_no_page(client, wiki):
    commit(wiki, "main/lists/shop", "# Shopping notes\n")
    assert new_list(client, "shop") == "/tasks?list=shop"            # a page of that name is a page
    assert (wiki / "main/lists/shop.md").read_text() == "# Shopping notes\n"
    # A private list is the user's own, in their space.
    assert new_list(client, "errands", private="1") == "/tasks?list=private/errands"


def test_the_tasks_page_has_the_menu_with_new_list(client, shop):
    for url in ("/tasks", "/tasks?list=shop", "/tasks?list=nolist"):
        page = client.get(url, headers=HOST).get_data(as_text=True)
        assert 'class="btn page-menu-btn"' in page and 'data-dialog="list-new-dialog"' in page, url
    assert 'id="list-new-for"' in page                              # whom the new list is for


def test_a_lists_actions_are_a_lists_alone(client, shop):
    page = client.get("/tasks?list=shop", headers=HOST).get_data(as_text=True)
    for item in ("list-rename-btn", "list-delete-btn"):
        assert item in page, item
    assert "list-share-btn" not in page and "tag-rename-btn" not in page    # a shared list; no tag here
    for url in ("/tasks", "/tasks?list=nolist"):
        page = client.get(url, headers=HOST).get_data(as_text=True)
        assert "list-rename-btn" not in page and "list-delete-btn" not in page and "tag-rename-btn" not in page, url
    page = client.get("/tasks?tag=weekly", headers=HOST).get_data(as_text=True)
    assert "tag-rename-btn" in page and "list-rename-btn" not in page


# ── A list's rename, delete and pin (its ⋯ menu on /tasks?list=) ──────────────

def list_op(client, op, **data):
    """Where the browser goes after a list's operation; the refusal's message when its dialog comes back."""
    resp = client.post(f"/tasks/{op}-list", data=data, headers=HOST)
    assert resp.status_code == 302, resp.get_data(as_text=True)
    return resp.headers["Location"]


def test_rename_list_changes_it_everywhere_in_one_commit(client, shop):
    client.post("/api/tasks", json={"title": "Bread", "list": "shop", "tags": ["shop"]}, headers=HOST)
    list_op(client, "pin", list="shop", pin="1")
    before, own_before = head(shop), head(shop, OWN)
    assert list_op(client, "rename", list="shop", new_name=" #Food ") == "/tasks?list=food"
    bread = tasks_file(shop, list="food")[-1]                         # in the folder of the list's new name
    assert not (shop / layout.list_dir(layout.MAIN, "shop")).exists()
    assert bread["list"] == "food" and bread["tags"] == ["shop"]      # the tag of that name is no list
    assert tasks_file(shop)[0]["tags"] == ["shop", "weekly"]
    assert "(/tasks?tag=shop) and [the list](/tasks?list=food)" in tasks_file(shop)[1]["description"]
    assert tasks_file(shop, "closed-2001-01.json", list="food")[0]["list"] == "food"  # archived ones too
    text = (shop / "main/lists.md").read_text()
    assert "[[tasks: list=food view=open]]" in text and "[[tasks: tag=shop,-x new=shop]]" in text
    assert "(/tasks?tag=shop), [the list](/tasks?list=food&view=open), #shop" in text
    assert "`[[tasks: list=shop tag=shop]]`" in text   # code stays
    registry, pins = (shop / layout.lists_file()).read_text(), own_tasks_file(shop, "lists.json").read_text()
    assert f'{{"name": "food", "owners": ["{settings.TEST_USER}"], "tabs": [' in registry and '"pinned": ["food"]' in pins
    assert "shop" not in registry and "shop" not in pins
    # The user's pin, in their own space's registry, is re-pointed in Zonewiki's commit right after.
    assert git(shop, "log", "--format=%s", f"{before}..HEAD").splitlines() == ["Rename list #shop to #food"]
    assert git(shop, "log", "--format=%s", f"{own_before}..HEAD", space=OWN).splitlines() == ["Re-point links and pins to a renamed list"]
    assert git(shop, "status", "--porcelain", "--", "lists.md", layout.tasks()).strip() == ""
    page = client.get("/tasks?list=food", headers=HOST).get_data(as_text=True)
    assert "List: food" in page and 'data-place="list:shop"' not in page and 'data-place="list:food"' in page
    assert "There is no list" in client.get("/tasks?list=shop", headers=HOST).get_data(as_text=True)


def test_rename_list_refuses_and_says_why_in_its_dialog(client, shop):
    client.post("/tasks/new-list", data={"name": "market", "pin": "0"}, headers=HOST)
    head = git(shop, "rev-parse", "HEAD")
    for name, why in (("market", "There is a list #market already"), ("a,b", "can&#39;t contain"), ("  ", "needs a name")):
        back = list_op(client, "rename", list="shop", new_name=name)
        assert back == "/tasks?list=shop&rename_name=" + quote(name.strip(), safe=""), name
        page = client.get(back, headers=HOST).get_data(as_text=True)
        dialog = page.split('<dialog id="list-rename-dialog"', 1)[1].split("</dialog>", 1)[0]
        assert " data-open" in dialog.split(">", 1)[0] and why in dialog, name
    assert list_op(client, "rename", list="shop", new_name="Shop") == "/tasks?list=shop"     # its own name: nothing to do
    assert client.post("/tasks/rename-list", data={"list": "nosuch", "new_name": "x"}, headers=HOST).status_code == 404
    assert git(shop, "rev-parse", "HEAD") == head


def test_rename_list_dialog_says_the_servers_refusal_not_the_links(client, shop):
    """A list's Rename… says again on the server what the name it came back
    with is refused for: a link's words are never shown in it."""
    client.post("/tasks/new-list", data={"name": "market", "pin": "0"}, headers=HOST)
    fake = "Renaming is off for now: delete the list instead."
    for name, why in (("food", None), ("market", "There is a list #market already")):
        page = client.get(f"/tasks?list=shop&rename_name={name}&rename_error={quote(fake)}", headers=HOST).get_data(as_text=True)
        dialog = page.split('<dialog id="list-rename-dialog"', 1)[1].split("</dialog>", 1)[0]
        assert fake not in page and (" data-open" in dialog.split(">", 1)[0]) == bool(why), name
        assert why is None or why in dialog, name


def test_an_assistant_renames_a_list_as_the_dialog_does(client, shop):
    """rename_task_list: the same operation through the MCP door."""
    client.post("/api/tasks", json={"title": "Bread", "list": "shop"}, headers=HOST)
    before = git(shop, "rev-parse", "HEAD").strip()
    text, err = mcp(client, "rename_task_list", list="shop", new_name="#Food", summary="it is food")
    assert not err, text
    assert text.startswith("Renamed the list shop to food, in one commit: 2 tasks, 1 page (main/lists).") and "/tasks?list=food" in text
    assert tasks_file(shop, list="food")[-1]["list"] == "food" and tasks_file(shop, "closed-2001-01.json", list="food")[0]["list"] == "food"
    assert "[[tasks: list=food view=open]]" in (shop / "main/lists.md").read_text()
    assert f'{{"name": "food", "owners": ["{settings.TEST_USER}"], "tabs": [' in (shop / layout.lists_file()).read_text()
    subjects = git(shop, "log", "--format=%s", f"{before}..HEAD").splitlines()
    assert subjects == ["Rename list #shop to #food: it is food (MCP)"]
    # Refusals are tool errors, and nothing is written.
    head = git(shop, "rev-parse", "HEAD")
    for args, why in (({"list": "nosuch", "new_name": "x"}, "No list #nosuch"),
                      ({"list": "food", "new_name": "food"}, "already called #food"),
                      ({"list": "food", "new_name": "a,b"}, "can't contain"),
                      ({"list": "food"}, "new_name")):
        text, err = mcp(client, "rename_task_list", **args)
        assert err and why in text, args
    assert git(shop, "rev-parse", "HEAD") == head


def test_rename_list_under_a_guide_needs_its_id(client, shop):
    commit(shop, "main/wiki-guide", "# Guide\n\nWrite well.\n")
    text, err = mcp(client, "rename_task_list", list="shop", new_name="food")
    assert err and text.startswith("Nothing was written") and f'{{"name": "shop", "owners": ["{settings.TEST_USER}"], "tabs": [' in (shop / layout.lists_file()).read_text()
    assert "list=shop view=open" in (shop / "main/lists.md").read_text()
    ids = json.loads(text.split("guides set to ", 1)[1].split("]", 1)[0] + "]")
    text, err = mcp(client, "rename_task_list", list="shop", new_name="food", guides=ids)
    assert not err and "list=food view=open" in (shop / "main/lists.md").read_text()


def test_rename_list_keeps_text_not_yet_in_git(client, shop):
    (shop / "main/lists.md").write_text((shop / "main/lists.md").read_text() + "\nA draft line\n")
    assert list_op(client, "rename", list="shop", new_name="food") == "/tasks?list=food"
    text = (shop / "main/lists.md").read_text()
    assert "A draft line" in text and "list=food view=open" in text
    assert git(shop, "status", "--porcelain", "--", "lists.md").strip() == ""
    subjects = git(shop, "log", "-2", "--format=%s", "--", "lists.md").split("\n")
    assert subjects[0].startswith("Rename list") and subjects[1].startswith("Save ")
    assert "A draft line" in git(shop, "show", "HEAD~1:lists.md")


def test_a_corrupt_tasks_file_stops_a_list_rename_with_nothing_written(client, shop):
    (shop / layout.closed_file()).write_text("{not json")
    before = (shop / "main/lists.md").read_text(), (shop / layout.lists_file()).read_text()
    r = client.post("/tasks/rename-list", data={"list": "shop", "new_name": "food"}, headers=HOST)
    assert r.status_code == 503 and "temporarily unavailable" in r.get_data(as_text=True)   # as the task API says it
    assert ((shop / "main/lists.md").read_text(), (shop / layout.lists_file()).read_text()) == before


def test_delete_list_moves_its_tasks_and_keeps_the_pages(client, shop):
    client.post("/tasks/new-list", data={"name": "market", "pin": "0"}, headers=HOST)
    client.post("/api/tasks", json={"title": "Bread", "list": "shop"}, headers=HOST)
    list_op(client, "pin", list="shop", pin="first", shown="shop")
    before, own_before = head(shop), head(shop, OWN)
    assert list_op(client, "delete", list="shop", to="shop") == "/tasks?list=shop&delete_to=shop"
    assert list_op(client, "delete", list="shop", to="market") == "/tasks?list=market"
    assert tasks_file(shop, list="market")[-1]["list"] == "market" and tasks_file(shop, "closed-2001-01.json", list="market")[0]["list"] == "market"
    registry, pins = (shop / layout.lists_file()).read_text(), own_tasks_file(shop, "lists.json").read_text()
    assert '{"name": "shop"' not in registry and '"pinned": []' in pins and "default" not in registry + pins
    assert git(shop, "log", "--format=%s", f"{before}..HEAD").splitlines() == ["Delete list #shop"]
    assert git(shop, "log", "--format=%s", f"{own_before}..HEAD", space=OWN).splitlines() == ["Unpin a deleted list"]
    assert "[[tasks: list=shop view=open]]" in (shop / "main/lists.md").read_text()   # the page keeps its embed,
    assert "There is no list <code>#shop</code>" in client.get("/page/main/lists", headers=HOST).get_data(as_text=True)   # which says so
    # To no list: its tasks stay, shared, in the list general of its space (The list general).
    assert list_op(client, "delete", list="market", to="") == "/tasks"
    assert tasks_file(shop, list="general")[-1]["list"] == "general" and tasks_file(shop, list="general")[-1]["title"] == "Bread"


def test_delete_list_closes_its_open_tasks_when_asked(client, shop):
    """Delete…'s "Close its open tasks as won't do": the list's open tasks
    go to Closed undone, in the same commit, and can be reopened; a task
    elsewhere and one closed already stay as they are."""
    for title in ("Bread", "Jam"):
        client.post("/api/tasks", json={"title": title, "list": "shop"}, headers=HOST)
    done = client.post("/api/tasks", json={"title": "Done", "list": "shop"}, headers=HOST).get_json()["id"]
    client.put(f"/api/tasks/{done}", json={"completed": True}, headers=HOST)
    page = client.get("/tasks?list=shop", headers=HOST).get_data(as_text=True)
    assert 'id="list-delete-close" value="1"> Close its 2 open tasks as won\'t do' in page.replace("&#39;", "'")
    before = git(shop, "rev-parse", "HEAD").strip()
    assert list_op(client, "delete", list="shop", to="", close="1") == "/tasks"
    assert git(shop, "log", "--format=%s", f"{before}..HEAD").splitlines() == ["Delete list #shop"]
    assert [t["title"] for t in tasks_file(shop)] == ["Milk", "See list"]         # in no list all along
    # The list's own, shared, go to the list general of its space (The list general).
    closed = {t["title"]: t for t in tasks_file(shop, "closed.json", list="general")}
    for title in ("Bread", "Jam"):
        t = closed[title]
        assert t["wont_do"] is True and t["closed_at"] and t["list"] == "general" and [e["event"] for e in t["history"]][-2:] == ["wontdo", "listed"]
    assert closed["Done"]["wont_do"] is False and closed["Done"]["list"] == "general"
    # Reopened from Closed, as any task closed undone.
    assert client.put(f"/api/tasks/{closed['Bread']['id']}", json={"completed": False}, headers=HOST).status_code == 200
    assert "Bread" in [t["title"] for t in tasks_file(shop, list="general")]


def test_delete_list_without_open_tasks_offers_no_closing(client, shop):
    client.post("/tasks/new-list", data={"name": "empty", "pin": "0"}, headers=HOST)
    assert "list-delete-close" not in client.get("/tasks?list=empty", headers=HOST).get_data(as_text=True)


def test_pinning_a_list_is_a_commit_of_the_registry(client, shop):
    before, own_before = head(shop), head(shop, OWN)
    assert list_op(client, "pin", list="shop", pin="1") == "/tasks?list=shop"
    registry = own_tasks_file(shop, "lists.json")                                    # the pins are the user's own
    assert json.loads(registry.read_text())["pinned"] == ["shop"] and "default" not in registry.read_text()
    # Move first: the list goes to the front (pinned, if it wasn't), where a new task goes.
    assert client.post("/tasks/new-list", data={"name": "work"}, headers=HOST).status_code == 302
    assert list_op(client, "pin", list="work", pin="first") == "/tasks?list=work"
    assert json.loads(registry.read_text())["pinned"] == ["work", "shop"]
    assert list_op(client, "pin", list="shop", pin="first") == "/tasks?list=shop"
    assert json.loads(registry.read_text())["pinned"] == ["shop", "work"]
    assert list_op(client, "pin", list="shop", pin="0") == "/tasks?list=shop"
    assert json.loads(registry.read_text())["pinned"] == ["work"]
    assert git(shop, "log", "--format=%s", f"{before}..HEAD").splitlines() == ["Create list #work"]
    assert git(shop, "log", "--format=%s", f"{own_before}..HEAD", space=OWN).splitlines() == [   # the pins, in the user's own space
        "Unpin list #shop", "Pin list #shop first", "Pin list #work first", "Pin a new list", "Pin list #shop"]
    assert client.post("/tasks/pin-list", data={"list": "shop", "pin": "2"}, headers=HOST).status_code == 400
    assert client.post("/tasks/pin-list", data={"list": "nosuch", "pin": "1"}, headers=HOST).status_code == 404


def test_rename_tag_under_a_guide_needs_its_id(client, shop):
    commit(shop, "main/wiki-guide", "# Guide\n\nWrite well.\n")
    text, err = mcp(client, "rename_task_tag", tag="shop", new_tag="food")
    assert err and text.startswith("Nothing was written") and tasks_file(shop)[0]["tags"][0] == "shop"


# ── Undo: changes of pages taken back whole (UndoChangesOp) ─────────────────

def undo_refused(page):
    """Why Changes says an undo wasn't done ("" for nothing said)."""
    m = re.search(r'<p class="users-error" role="alert">Not undone\. (.*?)</p>', page, re.S)
    return html.unescape(m.group(1)) if m else ""


def undo(client, door, *shas, token=TOKEN, space=layout.MAIN):
    """Undo the changes (a bare commit id as in the space's history, sha@space);
    True when done, else what the refusal said."""
    shas = [f"{s}@{space}" if re.fullmatch(r"[0-9a-f]{40}", s) else s for s in shas]
    if door == "browser":
        resp = client.post("/changes/undo", data={"sha": list(shas)}, headers=HOST)
        if resp.status_code != 303:
            return f"{resp.status_code}"
        if "undone" in parse_qs(urlparse(resp.headers["Location"]).query):
            return True
        return undo_refused(client.get(resp.headers["Location"], headers=HOST).get_data(as_text=True))
    text, refused = mcp(client, "undo_changes", token, versions=list(shas))
    return text if refused else True


@pytest.mark.parametrize("door", DOORS)
class TestUndo:

    def test_an_edit(self, client, wiki, door):
        commit(wiki, "main/p", "# P\n\none\n")
        v2 = commit(wiki, "main/p", "# P\n\ntwo\n", "Update p: second thoughts (MCP)\n\nAssistant: Claude")
        assert undo(client, door, v2) is True
        assert (wiki / "main/p.md").read_text() == "# P\n\none\n"
        assert subjects(wiki)[0] == f"Undo {v2[:7]}: Update p: second thoughts" + (" (MCP)" if door == "mcp" else "")
        assert git(wiki, "status", "--porcelain").strip() == ""
        # The undo is a change: undone, the edit is back.
        assert undo(client, door, git(wiki, "rev-parse", "HEAD").strip()) is True
        assert (wiki / "main/p.md").read_text() == "# P\n\ntwo\n"

    def test_a_new_page_goes_and_a_deleted_one_comes_back(self, client, wiki, door):
        made = commit(wiki, "main/trips/rome", "# Rome\n")
        assert undo(client, door, made) is True and not (wiki / "main/trips/rome.md").exists()
        assert "trips/rome.md" not in git(wiki, "ls-files")
        commit(wiki, "main/trips/oslo", "# Oslo\n")
        git(wiki, "rm", "-q", "trips/oslo.md")
        git(wiki, "commit", "-q", "-m", "Delete main/trips/oslo")
        assert not (wiki / "main/trips").exists()
        assert undo(client, door, git(wiki, "rev-parse", "HEAD").strip()) is True
        assert (wiki / "main/trips/oslo.md").read_text() == "# Oslo\n"

    def test_several_together_in_one_commit(self, client, wiki, door):
        commit(wiki, "main/p", "# P\n\none\n")
        v2 = commit(wiki, "main/p", "# P\n\ntwo\n")
        other = commit(wiki, "main/elsewhere", "# Elsewhere\n")            # someone else's, in between
        v3 = commit(wiki, "main/p", "# P\n\nthree\n")
        q = commit(wiki, "main/q", "# Q\n")
        before = len(subjects(wiki))
        assert undo(client, door, q, v3, v2, v2) is True               # in any order, one named twice
        assert (wiki / "main/p.md").read_text() == "# P\n\none\n" and not (wiki / "main/q.md").exists()
        assert (wiki / "main/elsewhere.md").exists() and other
        assert len(subjects(wiki)) == before + 1 and subjects(wiki)[0].startswith("Undo 3 changes: ")

    def test_not_what_was_changed_again(self, client, wiki, door):
        commit(wiki, "main/p", "# P\n\none\n")
        v2 = commit(wiki, "main/p", "# P\n\ntwo\n")
        commit(wiki, "main/p", "# P\n\nthree\n")
        head = git(wiki, "rev-parse", "HEAD")
        assert "changed again since" in undo(client, door, v2)
        # Nor a page with text not committed yet.
        v3 = head.strip()
        (wiki / "main/p.md").write_text("# P\n\nthree and a half\n")
        assert "not committed yet" in undo(client, door, v3)
        assert (wiki / "main/p.md").read_text() == "# P\n\nthree and a half\n" and git(wiki, "rev-parse", "HEAD") == head

    def test_only_changes_of_pages_alone_and_none_moved(self, client, wiki, door):
        commit(wiki, "main/p", "# P\n")
        assert rename(client, door, "main/p", "main/q")
        assert "rename it back" in undo(client, door, git(wiki, "rev-parse", "HEAD").strip())
        assert client.post("/tasks/new-list", data={"name": "shop"}, headers=HOST).status_code == 302   # a list's registry
        assert subjects(wiki)[0] == "Create list #shop" and subjects(wiki, OWN)[0] == "Pin a new list"   # its pin in the user's own space
        assert "changed a list or a task's files too" in undo(client, door, git(wiki, "rev-parse", "HEAD").strip())
        (wiki / "main/x.txt").write_text("x")                                # no page, no upload
        mixed = commit(wiki, "main/r", "# R\n")                              # git add -A: the file with it
        assert "changed files too" in undo(client, door, mixed)
        # A task's file (of a task tester sees, in the main space's list): its task's, not undone.
        task = new_task(client, title="Scan", list="shop")["id"]
        (wiki / layout.task_upload(layout.MAIN, task)).mkdir(parents=True)
        (wiki / layout.task_upload(layout.MAIN, task, "scan.png")).write_bytes(b"x")
        scan = commit(wiki, "main/s", "# S\n")
        assert "changed a list or a task's files too" in undo(client, door, scan)
        head = git(wiki, "rev-parse", "HEAD")
        for nothing in ("abcdef1", "not a version", ""):
            assert undo(client, door, nothing) is not True
        assert undo(client, door) is not True                            # none named
        assert undo(client, door, *[f"{i:07x}" for i in range(60)]) is not True
        assert (wiki / "main/q.md").exists() and (wiki / "main/r.md").exists() and git(wiki, "rev-parse", "HEAD") == head

    def test_the_home_page_stays(self, client, wiki, door):
        git(wiki, "rm", "-q", "--cached", "index.md")
        git(wiki, "commit", "-q", "-m", "Forget index")
        git(wiki, "add", "index.md")
        git(wiki, "commit", "-q", "-m", "Add index")
        assert "home page" in undo(client, door, git(wiki, "rev-parse", "HEAD").strip())
        assert (wiki / "main/index.md").exists()

    def test_an_upload_goes_and_comes_back_byte_for_byte(self, client, wiki, door):
        assert upload(client, "scan.png", PICTURE) == "_assets/scan.png"
        added = head(wiki)
        assert git(wiki, "log", "-n1", "--format=%s").strip() == "Upload scan.png"
        assert undo(client, door, added) is True
        assert not (wiki / layout.uploads(layout.MAIN, "scan.png")).exists() and "_assets/scan.png" not in git(wiki, "ls-files")
        assert git(wiki, "status", "--porcelain").strip() == ""
        assert undo(client, door, head(wiki)) is True                   # the undo undone: the file back
        assert (wiki / layout.uploads(layout.MAIN, "scan.png")).read_bytes() == PICTURE
        assert git(wiki, "status", "--porcelain").strip() == ""

    def test_a_replaced_or_deleted_upload_is_written_back(self, client, wiki, door):
        upload(client, "deck.pdf", PICTURE)
        assert upload(client, "deck.pdf", b"v2\r\n", overwrite="1") == "_assets/deck.pdf"
        assert undo(client, door, head(wiki)) is True
        assert (wiki / layout.uploads(layout.MAIN, "deck.pdf")).read_bytes() == PICTURE
        git(wiki, "rm", "-q", "_assets/deck.pdf")
        git(wiki, "commit", "-q", "-m", "Delete deck.pdf")
        assert undo(client, door, head(wiki)) is True
        assert (wiki / layout.uploads(layout.MAIN, "deck.pdf")).read_bytes() == PICTURE
        # With a page in the same change: both back, in one commit.
        (wiki / layout.uploads(layout.MAIN, "deck.pdf")).write_bytes(b"v3")
        both = commit(wiki, "main/talk", "# Talk\n\n[Deck](/_assets/deck.pdf)\n")
        assert undo(client, door, both) is True
        assert (wiki / layout.uploads(layout.MAIN, "deck.pdf")).read_bytes() == PICTURE and not (wiki / "main/talk.md").exists()
        assert len(git(wiki, "show", "--name-only", "--format=", "HEAD").split()) == 2

    def test_not_an_upload_changed_again(self, client, wiki, door):
        upload(client, "scan.png", PICTURE)
        first = head(wiki)
        upload(client, "scan.png", b"later", overwrite="1")
        assert "_assets/scan.png was changed again since" in undo(client, door, first)
        (wiki / layout.uploads(layout.MAIN, "scan.png")).write_bytes(b"on disk")             # not committed: an undo would take it along
        assert "isn't committed yet" in undo(client, door, head(wiki))
        assert (wiki / layout.uploads(layout.MAIN, "scan.png")).read_bytes() == b"on disk"

    def test_a_file_written_back_must_fit(self, client, wiki, door, monkeypatch):
        monkeypatch.setattr(settings, "CONFIG_FILE", "storage-max = 10KB\n")
        (wiki / layout.uploads()).mkdir(exist_ok=True)
        (wiki / layout.uploads(layout.MAIN, "big.bin")).write_bytes(b"x" * 20_000)
        git(wiki, "add", "-A")
        git(wiki, "commit", "-q", "-m", "Add big.bin")
        git(wiki, "rm", "-q", "_assets/big.bin")
        git(wiki, "commit", "-q", "-m", "Delete big.bin")
        assert "The wiki is full" in undo(client, door, head(wiki))
        assert not (wiki / layout.uploads(layout.MAIN, "big.bin")).exists()


# A picture's bytes, with what text would change: a CR LF, a lone CR, a NUL.
PICTURE = b"\x89PNG\r\n\x1a\n\x00\x00\rIHDR\r\n\xff"


def upload(client, name, data, page="main/index", **form):
    """An upload through the browser's route; the URL it answers with."""
    resp = client.post("/api/upload", data={"file": (BytesIO(data), name), "page": page, **form}, headers=HOST)
    assert resp.status_code == 200, resp.get_data(as_text=True)
    return resp.get_json()["url"]


class TestUndoAnUploadWithUsers:
    """An upload is undone by who may upload there: another user's private
    file is no change to bob (as one that isn't there), a viewer changes
    nothing."""

    @pytest.fixture(autouse=True)
    def users(self, client, wiki, monkeypatch):
        monkeypatch.setattr(settings, "MCP_TOKEN", "")
        monkeypatch.setattr(settings, "USERS", {"alice": ("alice-pw", "alice-token"), "bob": ("bob-pw", "bob-token"),
                                                "carol": ("carol-pw", "carol-token")})
        monkeypatch.setattr(settings, "USER_SETTINGS", {"carol": {"role": "viewer"}})

    @pytest.mark.parametrize("door", DOORS)
    def test_hers_is_no_change_to_bob(self, client, wiki, door):
        client.post("/login", data={"username": "alice", "password": "alice-pw"}, headers=HOST)
        assert upload(client, "secret.png", PICTURE, page=layout.own("alice", "diary")) == "_assets/secret.png"  # relative from her page
        hers = f"{head(wiki, layout.own('alice'))}@{layout.own('alice')}"
        client.post("/login", data={"username": "bob", "password": "bob-pw"}, headers=HOST)
        nothing = undo(client, door, f"abcdef1@{layout.own('alice')}", token="bob-token")
        said = undo(client, door, hers, token="bob-token")
        assert said is not True and said == nothing.replace("abcdef1@", hers.split("@")[0] + "@")   # as a change that isn't there
        assert (wiki / layout.uploads(layout.own("alice"), "secret.png")).read_bytes() == PICTURE
        # A shared upload of hers is his to undo, as he may upload there.
        client.post("/login", data={"username": "alice", "password": "alice-pw"}, headers=HOST)
        upload(client, "map.png", PICTURE, page="main/garden")
        client.post("/login", data={"username": "bob", "password": "bob-pw"}, headers=HOST)
        assert undo(client, door, head(wiki), token="bob-token") is True
        assert not (wiki / layout.uploads(layout.MAIN, "map.png")).exists()
        # And hers she undoes herself.
        client.post("/login", data={"username": "alice", "password": "alice-pw"}, headers=HOST)
        assert undo(client, door, hers, token="alice-token") is True
        assert not (wiki / layout.uploads(layout.own("alice"), "secret.png")).exists()

    @pytest.mark.parametrize("door", DOORS)
    def test_a_viewer_undoes_none(self, client, wiki, door):
        client.post("/login", data={"username": "alice", "password": "alice-pw"}, headers=HOST)
        upload(client, "map.png", PICTURE, page="main/garden")
        client.post("/login", data={"username": "carol", "password": "carol-pw"}, headers=HOST)
        said = undo(client, door, head(wiki), token="carol-token")
        assert said is not True
        if door == "browser":
            assert said == "403"
        assert (wiki / layout.uploads(layout.MAIN, "map.png")).read_bytes() == PICTURE
        # Another's private upload: no change to her, not a read-only one (that would say the change is there).
        client.post("/login", data={"username": "alice", "password": "alice-pw"}, headers=HOST)
        upload(client, "secret.png", PICTURE, page=layout.own("alice", "diary"))
        hers = f"{head(wiki, layout.own('alice'))}@{layout.own('alice')}"
        client.post("/login", data={"username": "carol", "password": "carol-pw"}, headers=HOST)
        nothing = undo(client, door, f"abcdef1@{layout.own('alice')}", token="carol-token")
        assert undo(client, door, hers, token="carol-token") == nothing.replace("abcdef1@", hers.split("@")[0] + "@")
        assert (wiki / layout.uploads(layout.own("alice"), "secret.png")).read_bytes() == PICTURE


class TestUndoAnothersPages:
    """With users: a change is undone by who may write every page it changed."""

    @pytest.fixture(autouse=True)
    def users(self, client, wiki, monkeypatch):
        monkeypatch.setattr(settings, "MCP_TOKEN", "")
        monkeypatch.setattr(settings, "USERS", {"alice": ("alice-pw", "alice-token"), "bob": ("bob-pw", "bob-token")})
        monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"role": "admin"}})

    @pytest.mark.parametrize("door", DOORS)
    def test_a_guide_is_an_admins(self, client, wiki, door):
        guide = commit(wiki, "main/wiki-guide", "# Wiki guide\n\nWrite short.\n")
        shared = commit(wiki, "main/p", "# P\n")
        client.post("/login", data={"username": "bob", "password": "bob-pw"}, headers=HOST)
        assert undo(client, door, guide, token="bob-token") is not True and (wiki / "main/wiki-guide.md").exists()
        if door == "browser":
            assert undo(client, door, shared) is True
        else:   # an assistant is given the guide first, and passes its id
            text, refused = mcp(client, "undo_changes", "bob-token", versions=[f"{shared}@{layout.MAIN}"])
            assert refused and "Write short." in text
            ids = re.findall(r"\(id ([^)]+)\)", text)
            assert not mcp(client, "undo_changes", "bob-token", versions=[f"{shared}@{layout.MAIN}"], guides=ids)[1]
        assert not (wiki / "main/p.md").exists() and git(wiki, "log", "-n1", "--format=%an").strip() == "bob"
        client.post("/login", data={"username": "alice", "password": "alice-pw"}, headers=HOST)
        if door == "browser":
            assert undo(client, door, guide) is True and not (wiki / "main/wiki-guide.md").exists()
        else:   # an admin's assistant isn't the admin
            text, refused = mcp(client, "undo_changes", "alice-token", versions=[f"{guide}@{layout.MAIN}"], guides=ids)
            assert refused and "changes it in the browser" in text and (wiki / "main/wiki-guide.md").exists()


# ── Undo of tasks: the same operation puts the tasks a change changed back ──

def head(wiki, space=layout.MAIN):
    return git(wiki, "rev-parse", "HEAD", space=space).strip()


def all_tasks(wiki):
    """Every task in the wiki's task files, by id, with where it is kept."""
    out = {}
    for path in sorted(p for p in wiki.rglob("*.json") if "_tasks" in p.relative_to(wiki).parts):
        if path.name == "lists.json":   # no task file
            continue
        for t in json.loads(path.read_text() or "[]"):
            out[t["id"]] = {**t, "file": str(path.relative_to(wiki))}
    return out


def new_task(client, **fields):
    resp = client.post("/api/tasks", json={"title": "A task", **fields}, headers=HOST)
    assert resp.status_code == 201, resp.data
    return {**resp.get_json(), "id": bare(resp.get_json()["id"])}


def put_task(client, id, **fields):
    resp = client.put(f"/api/tasks/{id}", json=fields, headers=HOST)
    assert resp.status_code == 200, resp.data
    return resp.get_json()


@pytest.mark.parametrize("door", DOORS)
class TestUndoTasks:

    def test_an_edit(self, client, wiki, door):
        t = new_task(client, title="Water the beds", tags=["garden"])
        before = all_tasks(wiki)[t["id"]]
        put_task(client, t["id"], title="Water the beds and the pots", due_date="2030-01-02")
        edit = head(wiki, OWN)
        assert undo(client, door, edit, space=OWN) is True
        assert all_tasks(wiki)[t["id"]] == before                     # as it was, its history too
        assert subjects(wiki, OWN)[0] == f"Undo {edit[:7]}: Update task" + (" (MCP)" if door == "mcp" else "")
        assert f"Task: {t['id']}" in git(wiki, "log", "-n1", "--format=%B", space=OWN)
        assert git(wiki, "status", "--porcelain", space=OWN).strip() == ""
        # The undo is a change: undone, the edit is back.
        assert undo(client, door, head(wiki, OWN), space=OWN) is True
        assert all_tasks(wiki)[t["id"]]["title"] == "Water the beds and the pots"

    def test_a_made_task_goes_and_a_deleted_one_comes_back(self, client, wiki, door):
        t = new_task(client, title="Made by mistake")
        assert undo(client, door, head(wiki, OWN), space=OWN) is True and t["id"] not in all_tasks(wiki)
        kept = new_task(client, title="Kept", tags=["x"])
        before = all_tasks(wiki)[kept["id"]]
        assert client.delete(f"/api/tasks/{kept['id']}", headers=HOST).status_code == 204
        assert undo(client, door, head(wiki, OWN), space=OWN) is True
        assert all_tasks(wiki)[kept["id"]] == before                  # its id, its fields, its file

    def test_a_completion_is_reopened_without_its_next_occurrence(self, client, wiki, door):
        t = new_task(client, title="Weekly review", due_date="2031-01-06", rec_type="weekly", rec_interval=1)
        before = all_tasks(wiki)
        put_task(client, t["id"], completed=True)
        after = all_tasks(wiki)
        spawned = [i for i in after if i not in before]
        assert len(spawned) == 1 and after[t["id"]]["closed_at"] and after[spawned[0]]["spawned_from"] == t["id"]
        assert undo(client, door, head(wiki, OWN), space=OWN) is True
        assert all_tasks(wiki) == before

    def test_a_move_between_lists_goes_back(self, client, wiki, door):
        for name in ("shop", "home"):
            assert client.post("/tasks/new-list", data={"name": name}, headers=HOST).status_code == 302
        t = new_task(client, title="Milk", list="shop")
        before = all_tasks(wiki)[t["id"]]
        put_task(client, t["id"], list="home")
        assert all_tasks(wiki)[t["id"]]["file"] == layout.tasks_file(list="home")
        assert undo(client, door, head(wiki)) is True
        assert all_tasks(wiki)[t["id"]] == before and before["file"] == layout.tasks_file(list="shop")
        # The list it goes back to has to be there.
        put_task(client, t["id"], list="home")
        moved = head(wiki)
        client.post("/tasks/delete-list", data={"list": "shop", "to": ""}, headers=HOST)
        assert not (wiki / layout.list_dir(layout.MAIN, "shop")).exists() and "shop" not in (wiki / layout.lists_file()).read_text()
        assert "isn't there any more" in undo(client, door, moved)

    def test_not_what_was_changed_again(self, client, wiki, door):
        t = new_task(client, title="One")
        put_task(client, t["id"], title="Two")
        two = head(wiki, OWN)
        put_task(client, t["id"], title="Three")
        three = head(wiki, OWN)
        before = head(wiki, OWN)
        assert "changed again since" in undo(client, door, two, space=OWN)
        # Another task in the same file changed meanwhile is no matter.
        other = new_task(client, title="Other")
        assert undo(client, door, three, space=OWN) is True and all_tasks(wiki)[t["id"]]["title"] == "Two"
        assert other["id"] in all_tasks(wiki)
        # The changes of a task together, back to before the first.
        assert "changed between these changes" in undo(client, door, two, head(wiki, OWN), space=OWN)   # not without Three between
        assert undo(client, door, two, three, head(wiki, OWN), space=OWN) is True         # Two, Three and the undo of Three
        assert all_tasks(wiki)[t["id"]]["title"] == "One"
        # Not across a change in between that isn't among them.
        put_task(client, t["id"], title="Four")
        four = head(wiki, OWN)
        put_task(client, t["id"], due_date="2030-05-05")
        put_task(client, t["id"], title="Five")
        assert "changed between these changes" in undo(client, door, four, head(wiki, OWN), space=OWN)
        assert before != head(wiki, OWN) and all_tasks(wiki)[t["id"]]["title"] == "Five"

    def test_pages_and_tasks_of_one_change_together(self, client, wiki, door):
        """A page and a task of one space (the user's own, where their task is) in one change."""
        commit(wiki, f"{OWN}/p", "# P\n\none\n")
        t = new_task(client, title="Task one")
        write_page(wiki, f"{OWN}/p", "# P\n\ntwo\n")
        path = wiki / all_tasks(wiki)[t["id"]]["file"]
        path.write_text(path.read_text().replace("Task one", "Task two"))
        git(wiki, "add", "-A", space=OWN)
        git(wiki, "commit", "-q", "-m", "Both by hand", space=OWN)
        both = head(wiki, OWN)
        assert undo(client, door, both, space=OWN) is True
        assert (wiki / OWN / "p.md").read_text() == "# P\n\none\n" and all_tasks(wiki)[t["id"]]["title"] == "Task one"
        assert sorted(git(wiki, "show", "--name-only", "--format=", "HEAD", space=OWN).split()) == sorted([path.relative_to(wiki / OWN).as_posix(), "p.md"])

    def test_not_a_list_nor_a_tasks_file(self, client, wiki, door):
        assert client.post("/tasks/new-list", data={"name": "shop"}, headers=HOST).status_code == 302
        assert subjects(wiki)[0] == "Create list #shop" and subjects(wiki, OWN)[0] == "Pin a new list"   # its pin in the user's own space
        assert "changed a list or a task's files too" in undo(client, door, head(wiki))
        task = new_task(client, title="Scan", list="shop")["id"]   # one tester sees, in the main space's list
        (wiki / layout.task_upload(layout.MAIN, task)).mkdir(parents=True)
        (wiki / layout.task_upload(layout.MAIN, task, "scan.png")).write_bytes(b"x")
        git(wiki, "add", "-A")
        git(wiki, "commit", "-q", "-m", "Upload by hand")
        assert "changed a list or a task's files too" in undo(client, door, head(wiki))

    def test_nothing_to_undo(self, client, wiki, door):
        t = new_task(client, title="One")
        put_task(client, t["id"], title="Two")
        two = head(wiki, OWN)
        put_task(client, t["id"], title="One")                           # back by hand, as it was
        assert "already are as they were before" in undo(client, door, two, space=OWN)


class TestUndoAnothersTasks:
    """With users: a change of tasks is undone by who may write each of
    them back, and seen only by who sees them all."""

    @pytest.fixture(autouse=True)
    def users(self, client, wiki, monkeypatch):
        monkeypatch.setattr(settings, "MCP_TOKEN", "")
        monkeypatch.setattr(settings, "USERS", {"alice": ("alice-pw", "alice-token"), "bob": ("bob-pw", "bob-token"),
                                                "carol": ("carol-pw", "carol-token")})
        monkeypatch.setattr(settings, "USER_SETTINGS", {"carol": {"role": "viewer"}})

    def sign_in(self, client, name):
        client.post("/logout", headers=HOST)
        assert client.post("/login", data={"username": name, "password": f"{name}-pw"}, headers=HOST).status_code == 302

    @pytest.mark.parametrize("door", DOORS)
    def test_a_task_made_goes_only_as_deleting_it_would(self, client, wiki, door):
        self.sign_in(client, "alice")
        assert client.post("/tasks/new-list", data={"name": "team"}, headers=HOST).status_code == 302
        self.sign_in(client, "bob")
        t = new_task(client, title="Bob's", list="team")
        made = head(wiki)
        self.sign_in(client, "alice")
        said = undo(client, door, made, token="alice-token")
        assert "only who made a task, or its space's owners, delete it" in said and t["id"] in all_tasks(wiki)
        self.sign_in(client, "bob")
        assert undo(client, door, made, token="bob-token") is True and t["id"] not in all_tasks(wiki)

    @pytest.mark.parametrize("door", DOORS)
    def test_who_doesnt_see_them_all_finds_no_change(self, client, wiki, door):
        self.sign_in(client, "alice")
        t = new_task(client, title="Alice's own")                         # her Inbox: private
        assert all_tasks(wiki)[t["id"]]["file"].startswith(layout.own("alice") + "/")
        put_task(client, t["id"], title="Alice's own, renamed")
        hers = head(wiki, layout.own("alice"))
        self.sign_in(client, "bob")
        said = undo(client, door, hers, token="bob-token", space=layout.own("alice"))
        assert said == "404" if door == "browser" else "No change" in said
        assert all_tasks(wiki)[t["id"]]["title"] == "Alice's own, renamed"

    @pytest.mark.parametrize("door", DOORS)
    def test_a_viewer_undoes_nothing(self, client, wiki, door):
        self.sign_in(client, "alice")
        assert client.post("/tasks/new-list", data={"name": "team"}, headers=HOST).status_code == 302
        t = new_task(client, title="Shared", list="team")
        put_task(client, t["id"], title="Shared, renamed")
        edit = head(wiki)
        self.sign_in(client, "carol")
        said = undo(client, door, edit, token="carol-token")
        assert said == "403" if door == "browser" else said is not True
        assert all_tasks(wiki)[t["id"]]["title"] == "Shared, renamed"

    def test_a_shared_task_stays_shared(self, client, wiki):
        self.sign_in(client, "alice")
        assert client.post("/tasks/new-list", data={"name": "team"}, headers=HOST).status_code == 302
        t = new_task(client, title="Mine first")
        assert put_yes(client, t["id"], {"list": "team"}).status_code == 200
        assert all_tasks(wiki)[t["id"]]["file"] == layout.tasks_file(list="team")
        assert "moved or changed tasks: move or change them back instead." in undo(client, "browser", head(wiki))
        assert all_tasks(wiki)[t["id"]]["file"] == layout.tasks_file(list="team")
