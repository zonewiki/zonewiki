"""Tests for Zonewiki's git-backed version history — commits on write, history,
revision/diff/restore, deleted pages, and the uncommitted-changes workflow.

Unlike the other test modules, the wiki here is a real git repo
(git_wiki_dir), so every git code path actually executes.
"""

import html
import re
import subprocess
from datetime import datetime, timedelta
from pathlib import Path

import pytest

from tests import layout
from tests import settings
from tests.conftest import HOST, INBOX, append_yes, git_setup, promote_yes, tick_fields, write_page
from tests.goserver import GoServer, _flags, _settings

pytestmark = pytest.mark.skipif(not settings.GIT_ENABLED, reason="git not installed")

# A history row's words, by TEST_USER: the label, then who saved it.
OWN = layout.own(settings.TEST_USER)   # the tester's own space: notes and My tasks

HIST_WHAT = r'<span class="hist-what">([^<]*)<span class="hist-by"> · ' + settings.TEST_USER + '</span></span>'


@pytest.fixture()
def wiki_dir(git_wiki_dir):
    return git_wiki_dir


def git(wiki_dir: Path, *args: str, space: str = layout.MAIN) -> str:
    """git in a space's repository (the main space's unless named)."""
    r = subprocess.run(["git", *args], cwd=wiki_dir / space, capture_output=True, text=True, check=True,
                       env=settings.GIT_ENV)  # no detached maintenance: it would linger as a zombie
    return r.stdout


def in_space(rel: str, space: str = layout.MAIN) -> str:
    """A wiki rel as its space's repository names it."""
    return rel.removeprefix(space + "/")


def commit_messages(wiki_dir: Path, space: str = layout.MAIN) -> list[str]:
    """Commit subjects in a space's repository, newest first."""
    return git(wiki_dir, "log", "--format=%s", space=space).splitlines()


def commits_since(wiki_dir: Path, sha: str, space: str = layout.MAIN) -> list[str]:
    """The whole messages of a space's commits after sha, newest first."""
    return [m.strip() for m in git(wiki_dir, "log", "--format=%B%x00", f"{sha}..HEAD", space=space).split("\0") if m.strip()]


def head_sha(wiki_dir: Path, space: str = layout.MAIN) -> str:
    return git(wiki_dir, "rev-parse", "HEAD", space=space).strip()


def is_clean(wiki_dir: Path, space: str = layout.MAIN) -> bool:
    return git(wiki_dir, "status", "--porcelain", "--untracked-files=all", space=space).strip() == ""


def deleted_pages(client) -> list[tuple[str, str, str]]:
    """The Deleted Pages list: (slug, title, sha), newest deletion first."""
    page = client.get("/page/_deleted", headers=HOST).get_data(as_text=True)
    return [(slug, html.unescape(title), sha) for sha, title, slug in re.findall(
        r'<a href="/revision/[^"]+/(\w+)" class="deleted-page-title">([^<]*)</a><span class="note-date">([^ ]+) ',
        page)]


def history_labels(client, slug: str) -> list[str]:
    page = client.get(f"/history/{slug}", headers=HOST).get_data(as_text=True)
    return [html.unescape(x) for x in re.findall(HIST_WHAT, page)]


def save(client, slug: str, content: str):
    return client.post(f"/api/save/{slug}", data={"done": "1", "content": content}, headers=HOST)


# ===========================================================================
# git_setup
# ===========================================================================


class TestGitSetup:
    # A first start with users, newest first, per repository: main's with
    # its files; the tester's own space's.
    START_COMMITS = ["Start this space's history"]

    def test_initializes_repo_and_imports_existing_files(self, wiki_dir):
        assert (wiki_dir / layout.MAIN / ".git").is_dir()
        assert (wiki_dir / layout.MAIN / ".gitignore").exists()
        assert commit_messages(wiki_dir) == self.START_COMMITS
        assert commit_messages(wiki_dir, OWN) == self.START_COMMITS
        assert "index.md" in git(wiki_dir, "ls-files").splitlines()
        assert (wiki_dir / ".zone" / "format").read_text() == "4\n"   # in no repository
        assert is_clean(wiki_dir) and is_clean(wiki_dir, OWN)

    def test_rerun_is_idempotent(self, wiki_dir, tmp_path_factory):
        git_setup(tmp_path_factory)
        assert commit_messages(wiki_dir) == self.START_COMMITS
        assert commit_messages(wiki_dir, OWN) == self.START_COMMITS

    def test_a_wiki_a_newer_zone_wrote_is_refused(self, wiki_dir, tmp_path_factory):
        """A Zonewiki that knows an older format than .zone/format says doesn't
        start, and changes nothing (The data format in deployment.md)."""
        (wiki_dir / ".zone" / "format").write_text("99\n")
        write_page(wiki_dir, "main/later", "# Later\n")
        head = head_sha(wiki_dir)
        log = tmp_path_factory.mktemp("go") / "refused.log"
        with pytest.raises(RuntimeError):
            GoServer(_settings(), log, flags=_flags())
        assert "the wiki's files are in format 99 (.zone/format), which a newer Zonewiki wrote" in log.read_text()
        assert head_sha(wiki_dir) == head and (wiki_dir / ".zone" / "format").read_text() == "99\n"

    def test_rerun_restores_missing_identity(self, wiki_dir, tmp_path_factory):
        git(wiki_dir, "config", "--unset", "user.name")
        git_setup(tmp_path_factory)
        assert git(wiki_dir, "config", "user.name").strip() == "Zonewiki"

    def test_git_remote_is_ignored_with_a_repository_per_space(self, wiki_dir, monkeypatch, tmp_path_factory):
        """A wiki of a repository per space has no one repository to name a
        remote in: git-remote is ignored, and no space's repository gets it."""
        monkeypatch.setattr(settings, "GIT_REMOTE", "https://example.invalid/a.git")
        git_setup(tmp_path_factory)
        for space in (layout.MAIN, OWN):
            assert git(wiki_dir, "remote", space=space) == ""


# ===========================================================================
# Write operations commit
# ===========================================================================


class TestWritesCommit:

    def test_done_save_commits(self, client, wiki_dir):
        save(client, "main/notes", "# Notes\n\nbody\n")
        assert commit_messages(wiki_dir)[0] == "Update main/notes"
        assert is_clean(wiki_dir)

    def test_done_commits_dirty_file_even_if_content_unchanged(self, client, wiki_dir):
        # Auto-save wrote the file already; Done then posts identical content.
        client.post("/api/save/main/notes", data={"content": "# Notes\n"}, headers=HOST)
        assert not is_clean(wiki_dir)
        save(client, "main/notes", "# Notes\n")
        assert commit_messages(wiki_dir)[0] == "Update main/notes"
        assert is_clean(wiki_dir)

    def test_autosave_does_not_commit(self, client, wiki_dir):
        before = head_sha(wiki_dir)
        resp = client.post("/api/save/main/index", data={"content": "# Home\n\nchanged\n"}, headers=HOST)
        assert resp.status_code == 200
        assert head_sha(wiki_dir) == before
        assert not is_clean(wiki_dir)

    def test_create_page_commits(self, client, wiki_dir):
        client.post("/new", data={"slug": "Fresh Page", "in": layout.MAIN}, headers=HOST)
        assert commit_messages(wiki_dir)[0] == "Create main/fresh-page"

    def test_quicknote_commit(self, client, wiki_dir):
        slug = client.post("/api/notes", data={"title": "Idea"}, headers=HOST).get_json()["slug"]
        assert commit_messages(wiki_dir, OWN)[0] == f"Create {slug}"   # a note: in the tester's own space
        assert is_clean(wiki_dir, OWN)

    def test_delete_commits(self, client, wiki_dir):
        save(client, "main/doomed", "# Doomed\n")
        client.post("/delete/main/doomed", headers=HOST)
        assert commit_messages(wiki_dir)[0] == "Delete main/doomed"
        assert "doomed.md" not in git(wiki_dir, "ls-files")
        assert is_clean(wiki_dir)

    def test_rename_commits_move_and_updated_references_together(self, client, wiki_dir):
        save(client, "main/old", "# Old\n")
        save(client, "main/ref", "# Ref\n\nSee [[old]].\n")
        client.post("/rename/main/old", data={"new_name": "main/new"}, headers=HOST)
        assert commit_messages(wiki_dir)[0] == "Rename main/old to main/new"
        changed = git(wiki_dir, "show", "--name-status", "--format=", "HEAD").split()
        assert "old.md" in changed and "new.md" in changed and "ref.md" in changed
        assert is_clean(wiki_dir)

    def test_rename_commit_includes_updated_tasks_tasks(self, client, wiki_dir):
        save(client, "main/old", "# Old\n")
        client.post("/api/tasks", json={"title": "Task [[old]]"}, headers=HOST)
        client.post("/rename/main/old", data={"new_name": "main/new"}, headers=HOST)
        changed = git(wiki_dir, "show", "--name-only", "--format=", "HEAD", space=OWN).split()
        assert in_space(INBOX, OWN) in changed   # the task's link, rewritten in the tasks' own space
        assert is_clean(wiki_dir) and is_clean(wiki_dir, OWN)

    def test_upload_commits(self, client, wiki_dir):
        import io
        client.post("/api/upload", data={"file": (io.BytesIO(b"x"), "a.txt"), "page": "main/index"},
                    content_type="multipart/form-data", headers=HOST)
        assert commit_messages(wiki_dir)[0] == "Upload a.txt"
        assert in_space(layout.uploads(name="a.txt")) in git(wiki_dir, "ls-files").splitlines()
        # Over a file git ignores: said in plain text, as the page's alert shows
        # it, never as the "replace?" question again, the file kept.
        kept = wiki_dir / layout.uploads(name="b.txt")
        kept.write_text("by hand")
        (wiki_dir / layout.MAIN / ".gitignore").write_text("b.txt\n")
        said = client.post("/api/upload", data={"file": (io.BytesIO(b"x"), "b.txt"), "page": "main/index", "overwrite": "1"},
                           content_type="multipart/form-data", headers=HOST)
        assert said.status_code == 409 and said.headers["Content-Type"].startswith("text/plain")
        assert "under another name" in said.get_data(as_text=True) and kept.read_text() == "by hand"

    def test_toggle_checkbox_leaves_change_uncommitted(self, client, wiki_dir):
        save(client, "main/todo", "# Todo\n\n- [ ] one\n")
        before = head_sha(wiki_dir)
        client.post("/api/toggle-checkbox/main/todo", data=tick_fields("- [ ] one"), headers=HOST)
        assert "- [x] one" in (wiki_dir / layout.MAIN / "todo.md").read_text()
        assert head_sha(wiki_dir) == before

    def test_tasks_write_commits_tasks_file(self, client, wiki_dir):
        client.post("/api/tasks", json={"title": "Task"}, headers=HOST)
        assert in_space(INBOX, OWN) in git(wiki_dir, "ls-files", space=OWN).splitlines()
        assert is_clean(wiki_dir, OWN)


# ===========================================================================
# History / revision / diff / restore
# ===========================================================================


class TestHomePage:

    def test_a_wiki_without_index_gets_one(self, client, wiki_dir, tmp_path_factory):
        (wiki_dir / layout.MAIN / "index.md").unlink()
        git(wiki_dir, "commit", "-qam", "no home")
        git_setup(tmp_path_factory)   # a start
        assert (wiki_dir / layout.MAIN / "index.md").read_text() == "# Home\n\n"
        assert commit_messages(wiki_dir)[0] == "Create main/index"
        assert client.get("/page/main/index", headers=HOST).status_code == 200

    def test_an_existing_index_is_left_alone(self, wiki_dir, tmp_path_factory):
        before = head_sha(wiki_dir)
        git_setup(tmp_path_factory)
        assert (wiki_dir / layout.MAIN / "index.md").read_text() == "# Home\n\nWelcome.\n"
        assert head_sha(wiki_dir) == before


class TestTasksFolder:

    def test_a_new_wiki_gets_the_folder_on_first_write(self, client, wiki_dir):
        (wiki_dir / layout.tasks()).rmdir()   # as in a wiki without tasks yet
        assert not (wiki_dir / INBOX).exists()   # the user's folder may be there: My tasks' seed made it
        client.post("/api/tasks", json={"title": "First"}, headers=HOST)
        assert (wiki_dir / INBOX).exists()   # the inbox's folder, made by the write
        assert not list(wiki_dir.glob("_deck*.json"))


class TestHistory:

    def test_history_lists_commits_newest_first(self, client, wiki_dir):
        save(client, "main/p", "# P\n\nv1\n")
        save(client, "main/p", "# P\n\nv2\n")
        shas = git(wiki_dir, "log", "--format=%H", "--", "p.md").split()
        html = client.get("/history/main/p", headers=HOST).get_data(as_text=True)
        assert "History — P" in html
        # The newest is the page as it is now: marked Current, opening the page.
        rows = html.split('<ol class="hist-list">', 1)[1].split("</ol>", 1)[0].split("<li ")[1:]
        assert 'class="hist-row hist-current"' in rows[0] and 'href="/page/main/p"' in rows[0]
        assert '<span class="hist-badge">Current</span>' in rows[0]
        assert f"/revision/main/p/{shas[1]}" in rows[1] and "Current" not in rows[1]
        assert f"/diff/main/p/{shas[0]}" in rows[0] and f"/diff/main/p/{shas[1]}" in rows[1]
        # What each save did, in words, and how much it changed.
        assert re.search(HIST_WHAT, rows[0])[1] == "Edited"
        assert '<span class="hist-add">+1</span> <span class="hist-del">−1</span>' in rows[0]

    def test_history_names_what_each_save_did(self, client, wiki_dir):
        save(client, "main/draft", "# Talk\n\nv1\n")
        client.post("/rename/main/draft", data={"new_name": "main/talk"}, headers=HOST)
        old = head_sha(wiki_dir)
        save(client, "main/talk", "# Talk\n\nv2\n")
        client.post(f"/restore/main/talk/{old}", headers=HOST)
        html = client.get("/history/main/talk", headers=HOST).get_data(as_text=True)
        what = re.findall(HIST_WHAT, html)
        assert what[0].startswith("Restored the version of 20")
        assert what[1:] == ["Edited", "Renamed from “main/draft”", "Created"]

    def test_promote_commits_and_names_it_in_history(self, client, wiki_dir):
        note = layout.own(settings.TEST_USER, "2026-10-08_14-03-11_notes")   # the tester's note, in their own space
        save(client, note, "# Notes\n\nv1\n")
        save(client, "main/ref", f"# Ref\n\nSee [[/{note}]].\n")
        save(client, "main/hub", "# Hub\n")
        form = {"name": "Notes", "folder": layout.MAIN, "link_from": "main/hub"}   # into the main space: asked first
        before, own_before = head_sha(wiki_dir), head_sha(wiki_dir, OWN)
        client.post(f"/promote/{note}", data={**form, "confirmed": promote_yes(client, note, **form)}, headers=HOST)
        # Two commits, one per repository, each naming its own names alone
        # (Moving a page to another space in docs/spec/spaces.md): main's
        # history never names the private note.
        gained, lost = commits_since(wiki_dir, before), commits_since(wiki_dir, own_before, OWN)
        assert "Move the page main/notes in from another space" in [m.splitlines()[0] for m in gained]
        assert f"Move the page {note} to another space" in [m.splitlines()[0] for m in lost]
        assert not any(note in m or "~/" in m for m in gained) and not any("main/" in m for m in lost)
        changed = git(wiki_dir, "diff", "--name-only", before, "HEAD").split()
        assert "notes.md" in changed and "ref.md" in changed
        assert "hub.md" not in changed                  # linked by pasting, in the editor
        assert in_space(f"{note}.md", OWN) in git(wiki_dir, "diff", "--name-only", own_before, "HEAD", space=OWN).split()
        assert is_clean(wiki_dir) and is_clean(wiki_dir, OWN)
        html = client.get("/history/main/notes", headers=HOST).get_data(as_text=True)
        what = re.findall(HIST_WHAT, html)
        # To the tester, who sees both; what it was in the private space stays there.
        assert len(what) == 1 and what[0].startswith(f"Moved from “{note}”"), what
        assert history_labels(client, note) == ["Moved to “main/notes”", "Created"]

    def test_append_commits_and_names_it_in_history(self, client, wiki_dir):
        note = layout.own(settings.TEST_USER, "2026-10-08_14-03-11_notes")   # the tester's note, in their own space
        save(client, note, "# Notes\n\nv1\n")
        save(client, "main/garden", "# Garden\n")
        save(client, "main/ref", f"# Ref\n\nSee [[/{note}]].\n")
        before, own_before = head_sha(wiki_dir), head_sha(wiki_dir, OWN)
        form = {"page": "main/garden", "heading": "Notes"}   # a page of the main space: asked first
        client.post(f"/append/{note}", data={**form, "confirmed": append_yes(client, note, **form)}, headers=HOST)
        # A write to garden in main's repository, the note's loss in the own
        # space's: neither names the other's pages (docs/spec/spaces.md).
        gained, lost = commits_since(wiki_dir, before), commits_since(wiki_dir, own_before, OWN)
        assert gained and lost
        assert not any(note in m or "~/" in m for m in gained) and not any("main/" in m for m in lost)
        changed = git(wiki_dir, "diff", "--name-only", before, "HEAD").split()
        assert "garden.md" in changed and "ref.md" in changed
        assert in_space(f"{note}.md", OWN) in git(wiki_dir, "diff", "--name-only", own_before, "HEAD", space=OWN).split()
        assert is_clean(wiki_dir) and is_clean(wiki_dir, OWN)
        html = client.get("/history/main/garden", headers=HOST).get_data(as_text=True)
        assert re.findall(HIST_WHAT, html) == ["Note appended", "Created"]
        # The note is in Deleted Pages, so it can be restored.
        assert note in client.get("/page/_deleted", headers=HOST).get_data(as_text=True)

    def test_history_with_edits_not_committed_yet(self, client, wiki_dir):
        # Edits on disk since the last commit: a "Now" row is the current
        # one, and the newest commit is an old version like the rest.
        save(client, "main/p", "# P\n\nv1\n")
        sha = head_sha(wiki_dir)
        (wiki_dir / layout.MAIN / "p.md").write_text("# P\n\nedited on disk\n", encoding="utf-8")
        html = client.get("/history/main/p", headers=HOST).get_data(as_text=True)
        rows = html.split('<ol class="hist-list">', 1)[1].split("<li ")[1:]
        assert "Not committed yet" in rows[0] and 'href="/page/main/p"' in rows[0]
        assert f'href="/revision/main/p/{sha}"' in rows[1] and "Current" not in rows[1]

    def test_history_follows_renames(self, client, wiki_dir):
        save(client, "main/before", "# Page\n\nv1\n")
        client.post("/rename/main/before", data={"new_name": "main/after"}, headers=HOST)
        assert history_labels(client, "main/after") == ["Renamed from “main/before”", "Created"]
        # The old name's history ends with the rename, said as one.
        assert history_labels(client, "main/before") == ["Renamed to “main/after”", "Created"]

    def test_history_of_uncommitted_page_shows_empty_state(self, client, wiki_dir):
        (wiki_dir / layout.MAIN / "loose.md").write_text("# Loose\n", encoding="utf-8")
        resp = client.get("/history/main/loose", headers=HOST)
        assert resp.status_code == 200
        assert b"No history yet" in resp.data

    def test_history_of_unknown_page_404(self, client):
        assert client.get("/history/main/nope", headers=HOST).status_code == 404

    def test_history_of_deleted_page_links_back_to_deleted(self, client, wiki_dir):
        save(client, "main/gone", "# Gone\n")
        client.post("/delete/main/gone", headers=HOST)
        resp = client.get("/history/main/gone", headers=HOST)
        assert resp.status_code == 200
        assert b"/page/_deleted" in resp.data

    def test_page_view_shows_last_changed(self, client, wiki_dir):
        """Only how long ago, short; the day and time on hover."""
        save(client, "main/p", "# P\n")
        html = client.get("/page/main/p", headers=HOST).get_data(as_text=True)
        m = re.search(r'<div class="page-changed"><span>Changed <time datetime="([^"]+)" title="([^"]+)">([^<]+)</time></span>', html)
        assert m, html
        assert re.fullmatch(r"\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(Z|[+-]\d\d:\d\d)", m[1])
        assert re.fullmatch(r"\d{4}-\d\d-\d\d \d\d:\d\d", m[2]) and m[1].startswith(m[2][:10])
        assert m[3] == "just now"
        assert "Last changed" not in html
        assert "— uncommitted" not in html
        assert "commit-file-form" not in html

    def test_last_changed_follows_changes_made_outside_zone(self, client, wiki_dir):
        """What git says of a page is kept between views: a change on disk
        and a commit in a terminal still show at the next view."""
        save(client, "main/p", "# P\n")
        view = lambda: client.get("/page/main/p", headers=HOST).get_data(as_text=True)
        assert "commit-file-form" not in view() and "commit-file-form" not in view()
        (wiki_dir / layout.MAIN / "p.md").write_text("# P\n\nEdited in an editor.\n", encoding="utf-8")
        assert "commit-file-form" in view() and "commit-file-form" in view()
        git(wiki_dir, "commit", "-q", "-m", "by hand", "--", "p.md")
        html = view()
        assert "Changed <time" in html and "commit-file-form" not in html

    def test_page_view_offers_commit_when_dirty(self, client, wiki_dir):
        save(client, "main/p", "# P\n")
        (wiki_dir / layout.MAIN / "p.md").write_text("# P\n\nedited on disk\n", encoding="utf-8")
        html = client.get("/page/main/p", headers=HOST).get_data(as_text=True)
        assert "— uncommitted" in html
        assert 'data-filepath="main/p.md"' in html
        # Commit is one more word on the "Changed …" line, not a button row of its own.
        changed = html.split('class="page-changed"')[1].split("</div>")[0]
        assert 'class="commit-link"' in changed and "btn-primary" not in changed


class TestRevision:

    def test_revision_renders_old_content(self, client, wiki_dir):
        save(client, "main/p", "# P\n\nold text\n")
        old = head_sha(wiki_dir)
        save(client, "main/p", "# P\n\nnew text\n")
        html = client.get(f"/revision/main/p/{old}", headers=HOST).get_data(as_text=True)
        assert "old text" in html and "new text" not in html
        assert f'action="/restore/main/p/{old}"' in html

    def test_revision_says_where_it_stands_and_steps_through(self, client, wiki_dir):
        save(client, "main/p", "# P\n\nv1\n")
        v1 = head_sha(wiki_dir)
        save(client, "main/p", "# P\n\nv2\n")
        v2 = head_sha(wiki_dir)
        save(client, "main/p", "# P\n\nv3\n")
        v3 = head_sha(wiki_dir)
        html = client.get(f"/revision/main/p/{v2}", headers=HOST).get_data(as_text=True)
        assert "· 1 version back" in html
        assert f'<a href="/revision/main/p/{v1}" class="btn">← Older</a>' in html
        assert '<a href="/page/main/p" class="btn">Current →</a>' in html     # the next is the page now
        assert f'href="/diff/main/p/{v2}"' in html
        # Restoring asks first, and is a plain button, not the main action.
        form = html.split('class="version-restore"', 1)[1].split("</form>", 1)[0]
        assert "data-confirm=" in form and 'class="btn">Restore this version' in form
        html = client.get(f"/revision/main/p/{v1}", headers=HOST).get_data(as_text=True)
        assert "· 2 versions back" in html and '<span class="btn" aria-disabled="true">← Older</span>' in html
        assert f'<a href="/revision/main/p/{v2}" class="btn">Newer →</a>' in html
        # The current version can't be restored: it is the page.
        html = client.get(f"/revision/main/p/{v3}", headers=HOST).get_data(as_text=True)
        assert "The current version" in html and "/restore/" not in html

    def test_versions_from_before_a_rename(self, client, wiki_dir):
        # A version saved under the page's old name is found under it:
        # viewing, its changes and restoring it used to 404.
        save(client, "main/draft", "# Talk\n\nold words\n")
        old = head_sha(wiki_dir)
        client.post("/rename/main/draft", data={"new_name": "main/talk"}, headers=HOST)
        renamed = head_sha(wiki_dir)
        save(client, "main/talk", "# Talk\n\nnew words\n")
        resp = client.get(f"/revision/main/talk/{old}", headers=HOST)
        assert resp.status_code == 200 and "old words" in resp.get_data(as_text=True)
        assert client.get(f"/diff/main/talk/{old}", headers=HOST).status_code == 200
        # The rename itself changed no text: not the whole page as new.
        html = client.get(f"/diff/main/talk/{renamed}", headers=HOST).get_data(as_text=True)
        assert "diff-add" not in html and "(no changes)" in html
        assert client.post(f"/restore/main/talk/{old}", headers=HOST).status_code == 302
        assert "old words" in (wiki_dir / layout.MAIN / "talk.md").read_text()

    def test_revision_accepts_short_sha(self, client, wiki_dir):
        save(client, "main/p", "# P\n\nold text\n")
        resp = client.get(f"/revision/main/p/{head_sha(wiki_dir)[:7]}", headers=HOST)
        assert resp.status_code == 200

    @pytest.mark.parametrize("sha", ["HEAD", "abc", "zzzzzzz", "abc1234;rm"])
    def test_revision_rejects_invalid_sha(self, client, sha):
        assert client.get(f"/revision/main/index/{sha}", headers=HOST).status_code == 400

    def test_revision_unknown_sha_404(self, client):
        assert client.get("/revision/main/index/" + "0" * 40, headers=HOST).status_code == 404

    def test_revision_of_deletion_commit_shows_parent_content(self, client, wiki_dir):
        save(client, "main/gone", "# Gone\n\nlast words\n")
        before_delete = head_sha(wiki_dir)
        client.post("/delete/main/gone", headers=HOST)
        html = client.get(f"/revision/main/gone/{head_sha(wiki_dir)}", headers=HOST).get_data(as_text=True)
        assert "last words" in html
        # Restore must target the parent (where the file still exists).
        assert f'action="/restore/main/gone/{before_delete}"' in html


class TestDiff:

    def test_diff_marks_added_and_removed_lines(self, client, wiki_dir):
        save(client, "main/p", "# P\n\nalpha\n")
        save(client, "main/p", "# P\n\nbeta\n")
        html = client.get(f"/diff/main/p/{head_sha(wiki_dir)}", headers=HOST).get_data(as_text=True)
        assert '<span class="diff-del">-alpha</span>' in html
        assert '<span class="diff-add">+beta</span>' in html
        assert '<span class="diff-hunk">⋯</span>' in html
        # No git file headers; it says which save and offers that version.
        assert "diff --git" not in html and "+++ b/" not in html
        assert f'href="/revision/main/p/{head_sha(wiki_dir)}"' in html and "/restore/" not in html

    def test_diff_escapes_html(self, client, wiki_dir):
        save(client, "main/p", "<script>x</script>\n")
        html = client.get(f"/diff/main/p/{head_sha(wiki_dir)}", headers=HOST).get_data(as_text=True)
        assert "<script>x</script>" not in html
        assert "&lt;script&gt;" in html

    def test_diff_rejects_invalid_sha(self, client):
        assert client.get("/diff/main/index/nothex!", headers=HOST).status_code == 400

    def test_diff_unknown_sha_404(self, client):
        assert client.get("/diff/main/index/" + "0" * 40, headers=HOST).status_code == 404

    def test_diffs_hidden_in_sharing_mode(self, client, wiki_dir, monkeypatch):
        # Regression: history and revisions said "Hidden page", but a diff
        # showed what a page not for sharing said.
        monkeypatch.setattr(settings, "NOSHARE_TAGS", frozenset({"noshare"}))
        save(client, "main/secret", "---\ntags: noshare\n---\n# Secret\n\nold words\n")
        save(client, "main/secret", "---\ntags: noshare\n---\n# Secret\n\nnew words\n")
        client.post("/api/save/main/secret", data={"content": "---\ntags: noshare\n---\n# Secret\n\nunsaved words\n"},
                    headers=HOST)
        client.set_cookie("zone-sharing", "1")
        for url in (f"/diff/main/secret/{head_sha(wiki_dir)}", "/diff-uncommitted/main/secret"):
            body = client.get(url, headers=HOST).get_data(as_text=True)
            assert "Hidden page" in body and "words" not in body, url


class TestRestore:

    def test_restore_writes_old_content_and_commits(self, client, wiki_dir):
        save(client, "main/p", "# P\n\nv1\n")
        v1 = head_sha(wiki_dir)
        save(client, "main/p", "# P\n\nv2\n")
        resp = client.post(f"/restore/main/p/{v1}", headers=HOST)
        assert resp.headers["Location"] == "/page/main/p"
        assert (wiki_dir / layout.MAIN / "p.md").read_text() == "# P\n\nv1\n"
        assert commit_messages(wiki_dir)[0] == f"Restore main/p to {v1[:7]}"
        assert is_clean(wiki_dir)

    def test_restore_rejects_invalid_sha(self, client):
        assert client.post("/restore/main/index/HEAD", headers=HOST).status_code == 400

    def test_restore_unknown_sha_404(self, client):
        assert client.post("/restore/main/index/" + "0" * 40, headers=HOST).status_code == 404

    @pytest.mark.parametrize("slug", ["main/../escape", "main/../../escape", "../escape"])
    def test_restore_rejects_path_traversal(self, client, wiki_dir, slug):
        resp = client.post(f"/restore/{slug}/{head_sha(wiki_dir)}", headers=HOST)
        assert resp.status_code in (400, 404)
        assert not (wiki_dir / "escape.md").exists() and not (wiki_dir.parent / "escape.md").exists()


# ===========================================================================
# Deleted pages
# ===========================================================================


class TestDeletedPages:

    def test_empty_state(self, client):
        resp = client.get("/page/_deleted", headers=HOST)
        assert resp.status_code == 200
        assert b"No deleted pages in history." in resp.data

    def test_lists_deleted_page_with_title_and_restore(self, client, wiki_dir):
        save(client, "main/gone", "# Gone Title\n")
        client.post("/delete/main/gone", headers=HOST)
        sha = head_sha(wiki_dir)
        html = client.get("/page/_deleted", headers=HOST).get_data(as_text=True)
        assert "Gone Title" in html
        assert f'action="/restore-deleted/main/gone/{sha}"' in html

    def test_newest_deletion_first(self, client, wiki_dir):
        for slug in ("main/first", "main/second"):
            save(client, slug, f"# {slug}\n")
        client.post("/delete/main/first", headers=HOST)
        client.post("/delete/main/second", headers=HOST)
        assert [p[0] for p in deleted_pages(client)] == ["main/second", "main/first"]

    def test_page_deleted_twice_listed_once(self, client, wiki_dir):
        save(client, "main/gone", "# Gone\n")
        client.post("/delete/main/gone", headers=HOST)
        save(client, "main/gone", "# Gone again\n")
        client.post("/delete/main/gone", headers=HOST)
        assert [p[:2] for p in deleted_pages(client)] == [("main/gone", "Gone again")]

    def test_recreated_page_not_listed(self, client, wiki_dir):
        save(client, "main/gone", "# Gone\n")
        client.post("/delete/main/gone", headers=HOST)
        save(client, "main/gone", "# Back\n")
        assert deleted_pages(client) == []

    def test_deleted_assets_not_listed(self, client, wiki_dir):
        (wiki_dir / layout.uploads() / "note.md").write_text("x", encoding="utf-8")
        git(wiki_dir, "add", in_space(layout.uploads(name="note.md")))
        git(wiki_dir, "commit", "-qm", "add")
        git(wiki_dir, "rm", "-q", in_space(layout.uploads(name="note.md")))
        git(wiki_dir, "commit", "-qm", "rm")
        assert deleted_pages(client) == []

    def test_restore_from_deleted_list_roundtrip(self, client, wiki_dir):
        save(client, "main/gone", "# Gone\n\nbody\n")
        client.post("/delete/main/gone", headers=HOST)
        sha = deleted_pages(client)[0][2]
        # The listed sha is the deletion commit; the revision view resolves to
        # its parent for the actual restore.
        page = client.get(f"/revision/main/gone/{sha}", headers=HOST).get_data(as_text=True)
        restore_sha = page.split('action="/restore/main/gone/')[1].split('"')[0]
        client.post(f"/restore/main/gone/{restore_sha}", headers=HOST)
        assert (wiki_dir / layout.MAIN / "gone.md").read_text() == "# Gone\n\nbody\n"
        assert deleted_pages(client) == []

    def test_restore_button_of_the_list_brings_the_page_back(self, client, wiki_dir):
        save(client, "main/gone", "# Gone\n\nbody\n")
        client.post("/delete/main/gone", headers=HOST)
        page = client.get("/page/_deleted", headers=HOST).get_data(as_text=True)
        action = re.search(r'<form method="post" action="(/restore-deleted/main/gone/\w+)"', page)[1]
        assert client.post(action, headers=HOST).headers["Location"] == "/page/main/gone"
        assert (wiki_dir / layout.MAIN / "gone.md").read_text() == "# Gone\n\nbody\n"
        # The version it came back from is the page's last, a version of its history.
        last = git(wiki_dir, "log", "-1", "--format=%H", "HEAD^^", "--", "gone.md").strip()
        assert git(wiki_dir, "log", "-1", "--format=%s").strip() == f"Restore main/gone to {last[:7]}"

    def test_a_listed_page_opens_and_comes_back_past_a_rename_into_its_name(self, client, wiki_dir):
        """memo deleted, then draft renamed to memo and on to memo-two: the
        list's memo opens from its title and comes back as it was, though
        the name's history follows draft."""
        save(client, "main/memo", "# Memo\n\nThe first memo.\n")
        client.post("/delete/main/memo", headers=HOST)
        save(client, "main/draft", "# Draft\n")
        for old, new in (("main/draft", "main/memo"), ("main/memo", "main/memo-two")):
            assert client.post(f"/rename/{old}", data={"new_name": new}, headers=HOST).status_code == 302
        page = client.get("/page/_deleted", headers=HOST).get_data(as_text=True)
        href = re.search(r'<a href="(/revision/main/memo/\w+)" class="deleted-page-title">', page)[1]
        version = client.get(href, headers=HOST).get_data(as_text=True)
        assert "The first memo" in version
        action = re.search(r'<form method="post" action="(/restore-deleted/main/memo/\w+)" class="version-restore"', version)[1]
        assert action == re.search(r'<form method="post" action="(/restore-deleted/main/memo/\w+)"', page)[1]
        assert client.post(action, headers=HOST).headers["Location"] == "/page/main/memo"
        assert (wiki_dir / layout.MAIN / "memo.md").read_text() == "# Memo\n\nThe first memo.\n"
        assert (wiki_dir / layout.MAIN / "memo-two.md").read_text() == "# Draft\n"

    def test_restore_deleted_is_for_a_page_that_is_gone(self, client, wiki_dir):
        """Deleted Pages' door brings back only a page a commit took away,
        and only while nothing is at its name: a page there keeps its text
        (its History restores a version of it)."""
        save(client, "main/p", "# P\n\nv1\n")
        v1 = head_sha(wiki_dir)
        save(client, "main/p", "# P\n\nv2\n")
        client.post("/delete/main/p", headers=HOST)
        gone = head_sha(wiki_dir)
        assert client.post(f"/restore-deleted/main/p/{v1}", headers=HOST).status_code == 404
        assert not (wiki_dir / layout.MAIN / "p.md").exists()
        save(client, "main/p", "# P\n\nanew\n")
        assert client.post(f"/restore-deleted/main/p/{gone}", headers=HOST).status_code == 400
        assert (wiki_dir / layout.MAIN / "p.md").read_text() == "# P\n\nanew\n"

    def test_visiting_deleted_page_offers_restore(self, client, wiki_dir):
        save(client, "main/gone", "# Gone\n")
        client.post("/delete/main/gone", headers=HOST)
        resp = client.get("/page/main/gone", headers=HOST)
        assert resp.status_code == 200
        assert b"/restore-deleted/main/gone/" in resp.data

    @pytest.mark.parametrize("then", ["deleted at once", "others saved between", "saved with another page"])
    def test_the_deleted_pages_prompt_brings_back_its_last_version(self, client, wiki_dir, then):
        """The prompt at a deleted page's address restores the page's last
        version, a version of its history, whatever was committed between
        it and the deletion and whatever else its commit held."""
        save(client, "main/gone", "# Gone\n\nfirst\n")
        if then == "saved with another page":
            (wiki_dir / layout.MAIN / "gone.md").write_text("# Gone\n\nlast\n")
            (wiki_dir / layout.MAIN / "other.md").write_text("# Other\n")
            git(wiki_dir, "add", "-A")
            git(wiki_dir, "commit", "-qm", "Both pages")
        else:
            save(client, "main/gone", "# Gone\n\nlast\n")
        last = head_sha(wiki_dir)
        if then == "others saved between":
            save(client, "main/other", "# Other\n")
        client.post("/delete/main/gone", headers=HOST)
        page = client.get("/page/main/gone", headers=HOST).get_data(as_text=True)
        action = re.search(r'<form method="post" action="([^"]+)"', page)[1]
        assert client.post(action, headers=HOST).headers["Location"] == "/page/main/gone"
        assert (wiki_dir / layout.MAIN / "gone.md").read_text() == "# Gone\n\nlast\n"
        assert git(wiki_dir, "log", "-1", "--format=%s").strip() == f"Restore main/gone to {last[:7]}"

    def test_deleted_listed_in_pages_list(self, client):
        slugs = [p["slug"] for p in client.get("/api/pages-list", headers=HOST).get_json()]
        assert "_deleted" in slugs


# ===========================================================================
# Uncommitted changes
# ===========================================================================


class TestUncommitted:

    def test_clean_repo(self, client):
        assert client.get("/api/uncommitted", headers=HOST).get_json() == []
        assert b"No uncommitted changes" in client.get("/uncommitted", headers=HOST).data

    def test_lists_modified_page_and_untracked_asset(self, client, wiki_dir):
        client.post("/api/save/main/index", data={"content": "# Home\n\nedit\n"}, headers=HOST)
        (wiki_dir / layout.uploads() / "pic.png").write_bytes(b"png")
        entries = {e["filepath"]: e for e in client.get("/api/uncommitted", headers=HOST).get_json()}
        assert entries["main/index.md"] == {"slug": "main/index", "title": "Home", "filepath": "main/index.md"}
        assert entries[layout.uploads(name="pic.png")]["slug"] is None
        html = client.get("/uncommitted", headers=HOST).get_data(as_text=True)
        assert "/diff-uncommitted/main/index" in html
        header = html.split('<header class="page-header">', 1)[1].split("</header>", 1)[0]
        assert 'id="commit-all-btn"' in header     # with the title, not loose under the list

    def test_lists_file_deleted_outside_zone(self, client, wiki_dir):
        save(client, "main/p", "# P\n")
        (wiki_dir / layout.MAIN / "p.md").unlink()
        entries = client.get("/api/uncommitted", headers=HOST).get_json()
        assert entries == [{"slug": "main/p", "title": "P", "filepath": "main/p.md"}]

    def test_page_view_from_uncommitted_shows_commit_button(self, client, wiki_dir):
        client.post("/api/save/main/index", data={"content": "# Home\n\nedit\n"}, headers=HOST)
        html = client.get("/page/main/index?from=uncommitted", headers=HOST).get_data(as_text=True)
        assert 'data-filepath="main/index.md"' in html
        assert "← Uncommitted" in html

    def test_diff_uncommitted_modified(self, client, wiki_dir):
        client.post("/api/save/main/index", data={"content": "# Home\n\nedited\n"}, headers=HOST)
        html = client.get("/diff-uncommitted/main/index", headers=HOST).get_data(as_text=True)
        assert '<span class="diff-add">+edited</span>' in html
        assert '<span class="diff-del">-Welcome.</span>' in html
        assert 'data-filepath="main/index.md"' in html

    def test_diff_uncommitted_untracked(self, client, wiki_dir):
        (wiki_dir / layout.MAIN / "brand-new.md").write_text("# New\n\nhello\n", encoding="utf-8")
        html = client.get("/diff-uncommitted/main/brand-new", headers=HOST).get_data(as_text=True)
        assert '<span class="diff-add">+hello</span>' in html

    def test_diff_uncommitted_missing_page_404(self, client):
        assert client.get("/diff-uncommitted/main/nope", headers=HOST).status_code == 404

    def test_file_names_with_spaces_and_umlauts(self, client, wiki_dir):
        # Regression: git quotes such names in plain --porcelain output
        # ("_assets/my \303\274.pdf"), so the list showed the quoted name and
        # committing it failed.
        (wiki_dir / layout.uploads() / "my ü.pdf").write_bytes(b"pdf")
        entries = client.get("/api/uncommitted", headers=HOST).get_json()
        assert [e["filepath"] for e in entries] == [layout.uploads(name="my ü.pdf")]
        resp = client.post("/api/commit-file", json={"filepath": layout.uploads(name="my ü.pdf")}, headers=HOST)
        assert resp.get_json() == {"success": True}
        assert is_clean(wiki_dir)

    def test_commit_file_without_json_body(self, client):
        resp = client.post("/api/commit-file", data="filepath=index.md", headers=HOST)
        assert resp.status_code == 400

    def test_commit_file(self, client, wiki_dir):
        client.post("/api/save/main/index", data={"content": "# Home\n\nedit\n"}, headers=HOST)
        resp = client.post("/api/commit-file", json={"filepath": "main/index.md"}, headers=HOST)
        assert resp.get_json() == {"success": True}
        assert commit_messages(wiki_dir)[0] == "Save main/index"
        assert is_clean(wiki_dir)

    def test_commit_file_asset_message(self, client, wiki_dir):
        (wiki_dir / layout.uploads() / "pic.png").write_bytes(b"png")
        client.post("/api/commit-file", json={"filepath": layout.uploads(name="pic.png")}, headers=HOST)
        assert commit_messages(wiki_dir)[0] == "Update main/_assets/pic.png"

    def test_commit_file_requires_filepath(self, client):
        assert client.post("/api/commit-file", json={}, headers=HOST).status_code == 400

    @pytest.mark.parametrize("filepath", ["main/index.md", "main/../outside.md", "main/missing.md"])
    def test_commit_file_rejects_files_not_in_uncommitted_list(self, client, wiki_dir, filepath):
        before = head_sha(wiki_dir)
        resp = client.post("/api/commit-file", json={"filepath": filepath}, headers=HOST)
        assert resp.status_code == 400
        assert head_sha(wiki_dir) == before

    def test_commit_all_one_commit_per_file(self, client, wiki_dir):
        client.post("/api/save/main/index", data={"content": "# Home\n\nedit\n"}, headers=HOST)
        (wiki_dir / layout.MAIN / "other.md").write_text("# Other\n", encoding="utf-8")
        resp = client.post("/api/commit-all", headers=HOST).get_json()
        assert resp["committed"] == 2
        assert sorted(resp["files"]) == ["main/index.md", "main/other.md"]
        assert sorted(commit_messages(wiki_dir)[:2]) == ["Save main/index", "Save main/other"]
        assert is_clean(wiki_dir)

    def test_a_git_failure_is_said_not_an_empty_list(self, client, wiki_dir):
        """git status failing (here its index broken) is an error, never
        "no uncommitted changes" or "committed 0"; nothing is committed."""
        client.post("/api/save/main/index", data={"content": "# Home\n\nedit\n"}, headers=HOST)
        before = head_sha(wiki_dir)
        (wiki_dir / layout.MAIN / ".git" / "index").write_bytes(b"not an index")
        said = "Which files aren't committed couldn't be read (see Zonewiki's log)"
        resp = client.get("/api/uncommitted", headers=HOST)
        assert resp.status_code == 500 and resp.get_json()["error"] == said  # git's words in the log alone
        assert client.get("/uncommitted", headers=HOST).status_code == 500
        resp = client.post("/api/commit-all", headers=HOST)
        assert resp.status_code == 500 and resp.get_json()["error"] == said
        resp = client.post("/api/commit-file", json={"filepath": "main/index.md"}, headers=HOST)
        assert resp.status_code == 500 and resp.get_json()["error"] == said
        assert head_sha(wiki_dir) == before


# ===========================================================================
# Git disabled — graceful degradation
# ===========================================================================


class TestGitDisabled:

    @pytest.fixture()
    def nogit(self, client, monkeypatch):
        monkeypatch.setattr(settings, "GIT_ENABLED", False)
        return client

    @pytest.mark.parametrize("url", [
        "/history/main/index", "/revision/main/index/abcdef1", "/diff/main/index/abcdef1",
        "/page/_deleted", "/uncommitted", "/diff-uncommitted/main/index",
    ])
    def test_git_views_404(self, nogit, url):
        assert nogit.get(url, headers=HOST).status_code == 404

    def test_restore_404(self, nogit):
        assert nogit.post("/restore/main/index/abcdef1", headers=HOST).status_code == 404

    @pytest.mark.parametrize("url", ["/api/commit-all", "/api/commit-file"])
    def test_commit_endpoints_400(self, nogit, url):
        assert nogit.post(url, json={"filepath": "index.md"}, headers=HOST).status_code == 400

    def test_save_still_works_without_commit(self, nogit, wiki_dir):
        before = head_sha(wiki_dir)
        save(nogit, "main/p", "# P\n")
        assert (wiki_dir / layout.MAIN / "p.md").exists()
        assert head_sha(wiki_dir) == before

    def test_page_view_has_no_meta(self, nogit):
        html = nogit.get("/page/main/index", headers=HOST).get_data(as_text=True)
        assert "Changed <time" not in html

    def test_no_history_no_deleted_pages(self, nogit, wiki_dir):
        assert history_labels(nogit, "main/index") == []
        assert deleted_pages(nogit) == []


def test_secret_key_folder_is_kept_out_of_git(client, wiki_dir):
    assert (wiki_dir / ".zone" / "secret_key").exists()   # beside the spaces' repositories, in none:
    top = subprocess.run(["git", "-C", str(wiki_dir), "rev-parse", "--show-toplevel"], capture_output=True, text=True,
                         env=settings.GIT_ENV)
    assert top.returncode != 0 or Path(top.stdout.strip()).resolve() != wiki_dir.resolve()   # the wiki's top is none


