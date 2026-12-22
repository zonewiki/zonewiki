"""Moving a whole wiki: zonewiki export writes it to one file, zonewiki
import makes a wiki from such a file (Moving a wiki in
docs/spec/deployment.md). The archive is taken for what anyone may have made:
what it holds besides the history, the settings file and the users' own
files is never used, and those files are written anew from what they hold."""

import io
import json
import os
import re
import shutil
import stat
import subprocess
import tarfile
from contextlib import contextmanager
from pathlib import Path

import pytest

from tests import goserver, settings
from tests import layout
from tests.conftest import HOST, create_task, write_page
from tests.goserver import GoClient, GoServer, binary
from tests.oldwiki import old_wiki, old_wiki_files, old_wiki_git

ALICE = layout.own("alice")
USERS = {"alice": ("alice-pw", "alice-token"), "bob": ("bob-pw", "")}


def zonewiki(*args, data, stdin: bytes | None = None, cwd=None) -> subprocess.CompletedProcess:
    """The binary's command on the wiki at data; its stderr as text."""
    env = {k: v for k, v in os.environ.items() if not k.startswith("ZONE_")}
    r = subprocess.run([str(binary()), *map(str, args)], env={**env, "ZONE_DATA": str(data)}, input=stdin,
                       capture_output=True, timeout=120, cwd=cwd)
    r.stderr = r.stderr.decode()
    return r


def git(wiki, *args, space=layout.MAIN) -> str:
    """git in a space's repository (main's unless named)."""
    return subprocess.run(["git", *args], cwd=wiki / space, capture_output=True, text=True, check=True,
                          env=settings.GIT_ENV).stdout.strip()


def repos(wiki) -> list[str]:
    """The folders of the wiki's repositories: main, the spaces at the top
    and a user's, as they are on disk."""
    found = [p.parent.relative_to(wiki).as_posix() for p in wiki.glob("*/.git")]
    found += [p.parent.relative_to(wiki).as_posix() for p in wiki.glob("~/*/*/.git")]
    return sorted(found)


def commit(wiki, message="By hand", space=None) -> None:
    """Everything in a space's folder committed (in each of the wiki's repositories unless one is named)."""
    for folder in [space] if space else repos(wiki):
        git(wiki, "add", "-A", space=folder)
        git(wiki, "commit", "-qm", message, "--allow-empty", space=folder)


def login(client, name):
    return client.post("/login", data={"username": name, "password": USERS[name][0]}, headers=HOST)


@pytest.fixture()
def transfer_settings(monkeypatch):
    """The source wiki's settings, set before its first start (the wiki
    makes the personal space of each user the settings name then: no
    tester's)."""
    monkeypatch.setattr(settings, "USERS", dict(USERS))
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"role": "admin"}})
    monkeypatch.setattr(settings, "HOSTS", frozenset({"wiki.example"}))
    monkeypatch.setattr(settings, "LOCALE", "de-AT")
    monkeypatch.setattr(settings, "QUERY_LOG", True)
    monkeypatch.setattr(settings, "CONFIG_FILE", "storage-max = 1GB\nnotice = Moving soon\n")


@pytest.fixture()
def source(transfer_settings, git_wiki_dir, tmp_path_factory):
    """A wiki with two users, pages (one private), an upload and a task,
    and Zonewiki running on it."""
    wiki = git_wiki_dir
    write_page(wiki, "main/garden/roses", "# Roses\n\nPrune in March.\n")
    write_page(wiki, layout.own("alice", "secret"), "# Secret\n\nOnly Alice.\n")
    (wiki / layout.uploads() / "pic.bin").write_bytes(bytes(range(256)) * 4)
    with GoClient(tmp_path_factory.mktemp("go") / "source.log") as c:
        c.live.ensure()
        assert login(c, "alice").status_code == 302
        assert create_task(c, title="Water the roses").status_code in (200, 201)
        commit(wiki, "Pages")
        yield wiki


@pytest.fixture()
def out(tmp_path_factory) -> Path:
    """A folder beside the wiki, for archives and imported wikis (the test's
    tmp_path is the source wiki itself)."""
    return tmp_path_factory.mktemp("moved")


def export(wiki, out: Path) -> Path:
    archive = out / "wiki.tar.gz"
    r = zonewiki("export", "--output", archive, data=wiki)
    assert r.returncode == 0, r.stderr
    return archive


@pytest.fixture()
def old_source(transfer_settings, monkeypatch, tmp_path_factory):
    """An older Zonewiki's wiki in format 3 (tests/oldwiki.py), stopped, with
    source's two users, a shared page and alice's private one, the main
    space's file and alice's watch."""
    with monkeypatch.context() as m:   # source's folder stays the settings' where a test has both
        wiki = old_wiki(m, tmp_path_factory.mktemp("old") / "wiki", {
            "index.md": "# Home\n\n[[garden/roses]]\n", "garden/roses.md": "# Roses\n\nPrune in March.\n",
            "spaces/~/alice/secret.md": "# Secret\n\nOnly Alice.\n"})
        goserver.write_config(goserver.config_text())
    (wiki / ".zone/spaces").mkdir()
    (wiki / ".zone/spaces/main").write_text(goserver.MAIN_SPACE)
    (wiki / ".zone/watch").mkdir()
    (wiki / ".zone/watch/alice.json").write_text(json.dumps({"watch": {"garden/roses": 1700000000}}))
    return wiki


def old_archive(wiki, out: Path, listed: bool = False) -> Path:
    """An older Zonewiki's archive of the wiki in format 3: a clone of its
    one repository at wiki/, the settings, the spaces' and the users' files
    in wiki/.zone/, and with listed the list naming that repository."""
    made = out / "old-export" / "wiki"
    subprocess.run(["git", "clone", "--quiet", "--no-hardlinks", str(wiki), str(made)], check=True, env=settings.GIT_ENV)
    if (made / ".zone").exists():   # what the history holds there: not the archive's state
        shutil.rmtree(made / ".zone")
    (made / ".zone").mkdir()
    shutil.copy(wiki / ".zone/config", made / ".zone/config")
    (made / ".zone/spaces").mkdir()
    shutil.copy(wiki / ".zone/spaces/main", made / ".zone/spaces/main")
    if (wiki / ".zone/spaces/~alice/home").exists():
        shutil.copytree(wiki / ".zone/spaces/~alice", made / ".zone/spaces/~alice")
    shutil.copytree(wiki / ".zone/watch", made / ".zone/watch")
    if listed:
        (made / ".zone/archive.json").write_text(json.dumps({"format": 2, "repos": [{"folder": ""}]}))
    archive = out / "old-wiki.tar.gz"
    with tarfile.open(archive, "w:gz") as t:
        if listed:   # the archive's first entry
            t.add(made / ".zone/archive.json", arcname="wiki/.zone/archive.json")
        t.add(made, arcname="wiki", filter=lambda e: None if listed and e.name == "wiki/.zone/archive.json" else e)
    return archive


def refused_start(wiki: Path, monkeypatch, tmp_path_factory) -> str:
    """The log of a start on the wiki, with the settings file it has and
    without --init, that is refused."""
    monkeypatch.setattr(settings, "ZONE_DATA", wiki)
    env = {k: v for k, v in goserver._settings().items() if k != "ZONE_INIT"}
    log = tmp_path_factory.mktemp("go") / "refused.log"
    with pytest.raises(RuntimeError, match="didn't start"):
        GoServer(env, log, flags=goserver._flags(), config=(wiki / ".zone" / "config").read_text()).stop()
    return log.read_text()


@contextmanager
def served(wiki: Path, monkeypatch, tmp_path_factory):
    """A client of Zonewiki on the wiki at wiki, with the settings file it has."""
    config = wiki / ".zone" / "config"
    text = config.read_text(encoding="utf-8") if config.exists() else ""
    monkeypatch.setattr(settings, "ZONE_DATA", wiki)
    monkeypatch.setattr(goserver, "config_text", lambda: text)
    with GoClient(tmp_path_factory.mktemp("go") / "moved.log") as c:
        c.live.ensure()
        yield c


def rebuilt(archive: Path, change) -> Path:
    """The archive with change(its wiki folder) made to what it holds."""
    folder = archive.parent / (archive.name + ".open")
    with tarfile.open(archive) as t:
        t.extractall(folder, filter="tar")
    change(folder / "wiki")
    changed = archive.parent / ("changed-" + archive.name)
    with tarfile.open(changed, "w:gz") as t:
        t.add(folder / "wiki", arcname="wiki")
    return changed


def without_repos(wiki: Path, *folders: str) -> None:
    """The archive's wiki folder (rebuilt's) without the repositories at
    or under folders (each folder's whole tree, each from the list of repositories):
    what an archive of a wiki without those spaces holds."""
    listed = wiki / ".zone" / "archive.json"
    archive = json.loads(listed.read_text())
    for folder in folders:   # "~": the users' spaces, all
        shutil.rmtree(wiki / folder)
    gone = lambda r: any(r["folder"] == f or r["folder"].startswith(f + "/") for f in folders)  # noqa: E731
    archive["repos"] = [r for r in archive["repos"] if not gone(r)]
    listed.write_text(json.dumps(archive))


def names(archive: Path) -> list[str]:
    with tarfile.open(archive) as t:
        return t.getnames()


class TestExport:
    def test_the_archive_is_a_clone_with_the_settings_file(self, source, out):
        archive = out / "wiki.tar.gz"
        r = zonewiki("export", "--output", archive, data=source)
        assert r.returncode == 0, r.stderr
        assert f"Exported the wiki to {archive}" in r.stdout.decode()
        assert "hashes of their passwords" in r.stdout.decode()
        assert stat.S_IMODE(archive.stat().st_mode) == 0o600
        held = names(archive)
        for name in ("wiki/main/.git/HEAD", "wiki/main/index.md", "wiki/main/garden/roses.md", "wiki/~/alice/home/secret.md",
                     "wiki/main/_assets/pic.bin", "wiki/.zone/config"):
            assert name in held, name
        # Of .zone/, the list of repositories, the settings file and who is
        # in each space (the main space's file): no session key, no index.
        assert sorted(n for n in held if n.startswith("wiki/.zone/")) == [
            "wiki/.zone/archive.json", "wiki/.zone/config", "wiki/.zone/spaces", "wiki/.zone/spaces/main"]
        assert all(n == "wiki" or n.startswith("wiki/") for n in held)
        # Nothing of the export is left beside it, or in the wiki.
        assert [p.name for p in out.iterdir()] == ["wiki.tar.gz"]
        assert not [p for p in (source / ".zone").iterdir() if "export" in p.name]
        with tarfile.open(archive) as t:
            config = t.extractfile("wiki/.zone/config").read().decode()
            assert stat.S_IMODE(t.getmember("wiki/.zone/config").mode) == 0o600
            assert "origin" not in t.extractfile("wiki/main/.git/config").read().decode()
            # Format 3: one repository, the wiki's, at the top, and the
            # format of the wiki's files, as its .zone/format says.
            wiki_format = int((source / ".zone" / "format").read_text())
            assert json.loads(t.extractfile("wiki/.zone/archive.json").read()) == {
                "format": 3, "wiki_format": wiki_format,
                "repos": [{"folder": "main"}, {"folder": ALICE}, {"folder": layout.own("bob")}]}
        assert "[user alice]" in config and "hosts = wiki.example" in config

    def test_a_file_that_is_there_is_not_written_over(self, source, out):
        archive = export(source, out)
        before = archive.read_bytes()
        r = zonewiki("export", "--output", archive, data=source)
        assert r.returncode == 1 and "is there already" in r.stderr
        assert archive.read_bytes() == before

    def test_the_default_name_is_dated_in_the_current_folder(self, source, out):
        r = zonewiki("export", data=source, cwd=out)
        assert r.returncode == 0, r.stderr
        (made,) = out.iterdir()
        assert made.name.startswith("zonewiki-20") and made.name.endswith(".tar.gz")

    def test_to_stdout_says_nothing_into_the_archive(self, source, out):
        r = zonewiki("export", "--output", "-", data=source)
        assert r.returncode == 0, r.stderr
        assert "Exported the wiki to stdout" in r.stderr
        with tarfile.open(fileobj=io.BytesIO(r.stdout)) as t:
            assert "wiki/main/garden/roses.md" in t.getnames()
        # Put together in the wiki's .zone/, and gone again.
        assert not [p for p in (source / ".zone").iterdir() if "export" in p.name]
        assert git(source, "status", "--porcelain") == ""

    def test_text_that_is_not_committed_is_named(self, source, out):
        write_page(source, "main/draft", "# Draft\n")
        (source / "main/garden" / "roses.md").write_text("# Roses\n\nChanged on disk.\n")
        r = zonewiki("export", "--output", out / "wiki.tar.gz", data=source)
        assert r.returncode == 0, r.stderr
        assert "2 files hold changes that aren't committed yet" in r.stderr
        assert "draft.md" in r.stderr and "garden/roses.md" in r.stderr
        with tarfile.open(out / "wiki.tar.gz") as t:
            assert "wiki/main/draft.md" not in t.getnames()
            assert b"Prune in March" in t.extractfile("wiki/main/garden/roses.md").read()

    def test_a_wiki_without_history_has_nothing_to_export(self, wiki_dir, out):
        r = zonewiki("export", "--output", out / "wiki.tar.gz", data=wiki_dir)
        assert r.returncode == 1 and "holds files (main/) but isn't" in r.stderr
        assert not list(out.iterdir())

    def test_a_link_in_the_history_is_a_file_in_the_archive(self, source, out):
        os.symlink("/etc/hostname", source / "main/link.md")
        commit(source, "A link")
        archive = export(source, out)
        with tarfile.open(archive) as t:
            member = t.getmember("wiki/main/link.md")
            assert member.isfile() and t.extractfile(member).read() == b"/etc/hostname"
        dest = out / "wiki"
        assert zonewiki("import", archive, data=dest).returncode == 0
        assert not (dest / "main/link.md").is_symlink() and (dest / "main/link.md").read_text() == "/etc/hostname"


class TestImport:
    def test_the_wiki_moves_with_its_history_and_its_users(self, source, out, monkeypatch, tmp_path_factory):
        archive = export(source, out)
        dest = out / "wiki"   # not there yet: the import makes it
        r = zonewiki("import", archive, data=dest)
        assert r.returncode == 0, r.stderr
        said = r.stdout.decode()
        assert f"Imported the wiki into {dest}" in said and "with 2 users (alice, bob)" in said
        assert "in format " in said
        assert "this host has its own: hosts, storage-max" in said
        assert "Everyone signs in again" in said

        assert (dest / "main/garden" / "roses.md").read_text() == "# Roses\n\nPrune in March.\n"
        assert (dest / layout.uploads(name="pic.bin")).read_bytes() == bytes(range(256)) * 4
        assert (dest / ".zone" / "format").read_text() == (source / ".zone" / "format").read_text()
        assert not (dest / ".zone-import").exists()
        assert git(dest, "rev-parse", "HEAD") == git(source, "rev-parse", "HEAD")
        assert git(dest, "log", "--format=%s") == git(source, "log", "--format=%s")
        assert git(dest, "status", "--porcelain") == "" and git(dest, "remote") == ""
        subprocess.run(["git", "fsck", "--strict"], cwd=dest / layout.MAIN, check=True, capture_output=True, env=settings.GIT_ENV)

        config = dest / ".zone" / "config"
        text = config.read_text()
        assert stat.S_IMODE(config.stat().st_mode) == 0o600
        assert "[user alice]" in text and "[user bob]" in text and "role = admin" in text
        assert "locale = de-AT" in text and "notice = Moving soon" in text and "query-log = yes" in text
        assert "hosts" not in text and "storage-max" not in text
        # Of .zone/, what the import wrote: no key, no sessions of the old
        # host; who is in each space; the settings' empty lock file, which
        # the import's move of .zone/ takes as every settings writer does.
        assert sorted(p.name for p in (dest / ".zone").iterdir()) == ["config", "config.lock", "format", "imported", "repos", "spaces"]
        assert "Who is in each space came along (1 space)." in said

        with served(dest, monkeypatch, tmp_path_factory) as c:
            assert c.get("/page/main/garden/roses", headers=HOST).status_code == 302   # nobody is signed in
            assert login(c, "alice").status_code == 302
            assert b"Prune in March" in c.get("/page/main/garden/roses", headers=HOST).data
            assert b"Only Alice" in c.get(f"/page/{layout.own("alice", "secret")}", headers=HOST).data
            assert b"Water the roses" in c.get("/api/tasks", headers=HOST).data
            assert c.get("/history/main/garden/roses", headers=HOST).status_code == 200
            mcp = c.post("/mcp", headers={**HOST, "Authorization": "Bearer alice-token"}, json={
                "jsonrpc": "2.0", "id": 1, "method": "tools/call",
                "params": {"name": "read_page", "arguments": {"slug": "main/garden/roses"}}})
            assert mcp.status_code == 200 and b"Prune in March" in mcp.data
            assert login(c, "bob").status_code == 302
            assert b"Prune in March" in c.get("/page/main/garden/roses", headers=HOST).data
            private = c.get(f"/page/{layout.own("alice", "secret")}", headers=HOST)
            assert private.status_code in (403, 404) and b"Only Alice" not in private.data

    def test_a_wiki_without_users_arrives_as_one(self, no_users, git_wiki_dir, client, out, monkeypatch, tmp_path_factory):
        """A wiki not named yet, exported and imported, starts where it
        arrives and waits for its first user, who names it."""
        write_page(git_wiki_dir, "main/plans", "# Plans\n")
        assert client.get("/setup", headers=HOST).status_code == 200
        commit(git_wiki_dir, "Pages")
        dest = out / "wiki"
        r = zonewiki("import", export(git_wiki_dir, out), data=dest)
        assert r.returncode == 0, r.stderr
        assert "start on it without" not in r.stdout.decode()
        assert (dest / ".zone/format").read_text() == "4 unnamed\n"
        with served(dest, monkeypatch, tmp_path_factory) as c:
            assert c.get("/page/main/plans", headers=HOST).headers["Location"] == "/setup"
            r = c.post("/setup", headers=HOST, data={"username": "anna", "password": "anna-pw-1", "again": "anna-pw-1"})
            assert r.status_code == 303, r.data
            assert b"Plans" in c.get("/page/main/plans", headers=HOST).data
        assert (dest / ".zone/format").read_text() == "4\n"

    @pytest.mark.parametrize("listed", [False, True], ids=["archive format 1", "archive format 2"])
    def test_an_older_wikis_archive_imports_and_is_formatted(self, old_source, out, monkeypatch, tmp_path_factory, listed):
        """An archive of a wiki in format 3, one repository at wiki/: format
        1 of the archive, which Zonewiki wrote before the list of
        repositories (no wiki/.zone/archive.json), and format 2, which names
        the top. It imports as it is, with its history, its users and what
        they keep; the start refuses the folder, naming zonewiki format, and
        formatted it is served, each page to whom it was."""
        dest = out / "wiki"
        r = zonewiki("import", old_archive(old_source, out, listed), data=dest)
        assert r.returncode == 0, r.stderr
        assert "with 2 users (alice, bob)" in r.stdout.decode()
        assert old_wiki_git(dest, "rev-parse", "HEAD") == old_wiki_git(old_source, "rev-parse", "HEAD")
        assert (dest / ".zone-format").read_text() == "3\n" and not (dest / ".zone/format").exists()
        assert json.loads((dest / ".zone/watch/alice.json").read_text())["watch"] == {"garden/roses": 1700000000}
        said = refused_start(dest, monkeypatch, tmp_path_factory)
        assert "are in format 3" in said and "then run zonewiki format" in said, said
        assert "run zonewiki format on it" in r.stdout.decode() and "Start Zonewiki on it now" not in r.stdout.decode(), r.stdout
        r = zonewiki("format", data=dest)
        assert r.returncode == 0, (r.stdout, r.stderr)
        assert json.loads((dest / ".zone/watch/alice.json").read_text())["watch"] == {"main/garden/roses": 1700000000}
        with served(dest, monkeypatch, tmp_path_factory) as c:
            assert login(c, "alice").status_code == 302
            assert b"Only Alice" in c.get("/page/~/alice/home/secret", headers=HOST).data
            assert login(c, "bob").status_code == 302
            assert b"Prune in March" in c.get("/page/main/garden/roses", headers=HOST).data
            private = c.get("/page/~/alice/home/secret", headers=HOST)
            assert private.status_code in (403, 404) and b"Only Alice" not in private.data
    def test_a_folder_of_the_history_named_like_users_files_is_no_repository(self, source, out):
        """A page folder's .zone/watch/ in the history is work tree: the
        archive imports, and only the top's users' files are read."""
        (source / "main/docs" / ".zone" / "watch").mkdir(parents=True)
        (source / "main/docs" / ".zone" / "watch" / "a.json").write_text("{}")
        git(source, "add", "-f", "docs/.zone/watch/a.json")
        commit(source, "A folder named like Zonewiki's")
        dest = out / "wiki"
        r = zonewiki("import", export(source, out), data=dest)
        assert r.returncode == 0, r.stderr
        assert (dest / "main/docs" / ".zone" / "watch" / "a.json").read_text() == "{}"

    def test_from_stdin(self, source, out):
        r = zonewiki("export", "--output", "-", data=source)
        dest = out / "wiki"
        r = zonewiki("import", "-", data=dest, stdin=r.stdout)
        assert r.returncode == 0, r.stderr
        assert (dest / "main/garden" / "roses.md").exists()

    def test_only_into_an_empty_folder(self, source, out):
        archive = export(source, out)
        dest = out / "wiki"
        dest.mkdir()
        (dest / "index.md").write_text("# Mine\n")
        (dest / "notes").mkdir()
        r = zonewiki("import", archive, data=dest)
        assert r.returncode == 1 and "isn't empty" in r.stderr and "index.md" in r.stderr
        assert (dest / "index.md").read_text() == "# Mine\n"
        assert sorted(p.name for p in dest.iterdir()) == ["index.md", "notes"]
        # The wiki it came from, Zonewiki running on it, is refused before that.
        r = zonewiki("import", archive, data=source)
        assert r.returncode == 1 and "another Zonewiki is running" in r.stderr
        assert (source / "main/garden" / "roses.md").exists()

    def test_a_newer_format_is_refused(self, source, old_source, out):
        """An archive that says its wiki's files are in format 99, in its
        list of repositories, or, of one repository, in the history's
        .zone-format: nothing is written (an export of such a wiki is refused
        already, as the start refuses it)."""
        def future(wiki):
            listed = wiki / ".zone" / "archive.json"
            listed.write_text(json.dumps({**json.loads(listed.read_text()), "wiki_format": 99}))
        (old_source / ".zone-format").write_text("99\n")
        old_wiki_git(old_source, "commit", "-qam", "From the future")
        for archive, said in ((rebuilt(export(source, out), future), "newer Zonewiki"), (old_archive(old_source, out), ".zone-format")):
            dest = out / "wiki"
            r = zonewiki("import", archive, data=dest)
            assert r.returncode == 1 and "format 99" in r.stderr and said in r.stderr, r.stderr
            assert list(dest.iterdir()) == []
    @pytest.mark.parametrize("text, said", [
        ("format = 2\n", "can't be read"),
        ('{"format": 2}', "names no repository"),
        ('{"format": 4, "wiki_format": 3, "repos": [{"folder": ""}]}', "newer Zonewiki"),
        ('{"format": 3, "repos": [{"folder": ""}]}', "doesn't say the format of the wiki's files"),
        ('{"format": 3, "wiki_format": 4, "repos": [{"folder": "main"}, {"folder": "~/alice/home"}, {"folder": "~/bob/home"}, {"folder": "dev"}]}', "no git repository in it (wiki/dev/.git)"),
    ])
    def test_a_list_of_repositories_that_does_not_hold_is_refused(self, source, out, text, said):
        def listed(wiki):
            (wiki / ".zone" / "archive.json").write_text(text)
        dest = out / "wiki"
        r = zonewiki("import", rebuilt(export(source, out), listed), data=dest)
        assert r.returncode == 1 and "list of repositories" in r.stderr and said in r.stderr, r.stderr
        assert list(dest.iterdir()) == []

    def test_an_archive_from_before_the_format_file_is_not_opened(self, old_source, out, monkeypatch, tmp_path_factory):
        """A wiki from before .zone-format imports, and the import says no
        format, and that this release doesn't open it, never to start it. The
        folder holds files and no format file: the start takes it for an
        older wiki all the same, since an import made it, not for a folder of
        files to give --init, and refuses it, writing nothing."""
        old_wiki_git(old_source, "rm", "-q", ".zone-format")
        old_wiki_git(old_source, "commit", "-qm", "As an older Zonewiki left it")
        dest = out / "wiki"
        r = zonewiki("import", old_archive(old_source, out), data=dest)
        assert r.returncode == 0, r.stderr
        assert "in format" not in r.stdout.decode() and not (dest / ".zone-format").exists()
        assert "there is no upgrade" in r.stdout.decode() and "Start Zonewiki" not in r.stdout.decode(), r.stdout
        before = old_wiki_files(dest)
        said = refused_start(dest, monkeypatch, tmp_path_factory)
        assert "there is no upgrade" in said and "Zonewiki 0.9" not in said and "--init" not in said, said
        assert old_wiki_files(dest) == before

    def test_a_settings_file_zonewiki_would_not_start_with_is_refused(self, source, out):
        def broken(wiki):
            (wiki / ".zone" / "config").write_text("locale = de-AT\nnonsense = 1\n")
        dest = out / "wiki"
        r = zonewiki("import", rebuilt(export(source, out), broken), data=dest)
        assert r.returncode == 1 and "the archive's settings file" in r.stderr and "line 2" in r.stderr
        assert list(dest.iterdir()) == []

    def test_an_archive_without_a_settings_file(self, source, out):
        """Its users' spaces would be no one's, or the space of whoever is
        made a user of that name later: refused, writing nothing. Without
        them (here, and in the other archives without users of this file),
        it imports."""
        dest = out / "wiki"
        r = zonewiki("import", rebuilt(export(source, out), lambda wiki: (wiki / ".zone" / "config").unlink()), data=dest)
        assert r.returncode == 1 and "the archive's repository ~/alice/home is of the user alice, whom the archive's settings don't list" in r.stderr
        assert not dest.exists() or list(dest.iterdir()) == []
        (out / "again").mkdir()
        r = zonewiki("import", rebuilt(export(source, out / "again"), lambda wiki: (without_repos(wiki, "~"), (wiki / ".zone" / "config").unlink())), data=dest)
        assert r.returncode == 0, r.stderr
        assert "held no settings file" in r.stdout.decode()
        assert not (dest / ".zone" / "config").exists()

    def test_users_only_leaves_the_hosts_settings(self, source, out):
        dest = out / "wiki"
        r = zonewiki("import", "--users-only", export(source, out), data=dest)
        assert r.returncode == 0, r.stderr
        assert "this host has its own: hosts, query-log, storage-max, notice" in r.stdout.decode()
        text = (dest / ".zone" / "config").read_text()
        assert "[user alice]" in text and "[user bob]" in text and "role = admin" in text and "locale = de-AT" in text
        for key in ("hosts", "query-log", "storage-max", "notice"):
            assert key not in text, key

    def test_users_only_brings_addresses_not_confirmed(self, source, out, monkeypatch):
        """On the host a wiki moves to, a user's address waits for its
        owner (docs/spec/users.md, Mail addresses); a plain import keeps it."""
        def with_addresses(wiki):
            config = wiki / ".zone" / "config"
            config.write_text(config.read_text().replace("[user alice]\n", "[user alice]\nemail = alice@example.org\n")
                              .replace("[user bob]\n", "[user bob]\nemail-pending = bob@example.org\n"))
        archive = rebuilt(export(source, out), with_addresses)
        dest = out / "wiki"
        assert zonewiki("import", "--users-only", archive, data=dest).returncode == 0
        text = (dest / ".zone" / "config").read_text()
        assert "email-pending = alice@example.org" in text and "email-pending = bob@example.org" in text
        assert "\nemail = " not in text
        plain = out / "plain"
        assert zonewiki("import", archive, data=plain).returncode == 0
        assert "\nemail = alice@example.org" in (plain / ".zone" / "config").read_text()

    def test_users_only_takes_no_login_without_users(self, source, out):
        """A wiki with one password and no users: with --users-only its
        login is the host's to give (a first user)."""
        def one_password(wiki):
            without_repos(wiki, "~")
            (wiki / ".zone" / "config").write_text(
                f"password = {goserver.password_hash('pw')}\nmcp-token = {goserver.token_hash('t')}\nlocale = fr\n")
        archive = rebuilt(export(source, out), one_password)
        dest = out / "wiki"
        r = zonewiki("import", "--users-only", archive, data=dest)
        assert r.returncode == 0, r.stderr
        assert (dest / ".zone" / "config").read_text().strip().splitlines()[-1] == "locale = fr"
        assert "password" not in (dest / ".zone" / "config").read_text()
        assert "no users" in r.stdout.decode()
        # Without it, the wiki keeps its password and old token line.
        kept = out / "kept"
        assert zonewiki("import", archive, data=kept).returncode == 0
        assert "password = pbkdf2" in (kept / ".zone" / "config").read_text()
        assert "mcp-token = sha256:" in (kept / ".zone" / "config").read_text()

    def test_no_more_than_max_size(self, source, out):
        archive = export(source, out)
        dest = out / "wiki"
        r = zonewiki("import", "--max-size", "1KB", archive, data=dest)
        assert r.returncode == 1 and "takes more than 1 KB (--max-size)" in r.stderr
        assert list(dest.iterdir()) == []
        r = zonewiki("import", "--max-size", "lots", archive, data=dest)
        assert r.returncode == 1 and "isn't a size" in r.stderr
        r = zonewiki("import", "--max-size", "50MB", archive, data=dest)
        assert r.returncode == 0, r.stderr

    def test_max_size_counts_the_files_a_small_history_unpacks_to(self, source, out):
        (source / layout.uploads(name="zeros.bin")).write_bytes(bytes(8 << 20))
        commit(source, "A file that compresses to nothing")
        archive = export(source, out)
        assert archive.stat().st_size < 1 << 20
        dest = out / "wiki"
        r = zonewiki("import", "--max-size", "2MB", archive, data=dest)
        assert r.returncode == 1 and "takes more than 2 MB (--max-size)" in r.stderr
        assert list(dest.iterdir()) == []
        assert zonewiki("import", "--max-size", "50MB", archive, data=dest).returncode == 0

    def test_work_unpacks_elsewhere_and_leaves_nothing(self, source, out):
        archive = export(source, out)
        work = out / "work"
        work.mkdir()
        dest = out / "wiki"
        r = zonewiki("import", "--work", work, archive, data=dest)
        assert r.returncode == 0, r.stderr
        assert list(work.iterdir()) == [] and (dest / "main/garden" / "roses.md").exists()

    def test_what_is_no_archive(self, source, out):
        dest = out / "wiki"
        (out / "notes.tar.gz").write_text("# Not an archive\n")
        r = zonewiki("import", out / "notes.tar.gz", data=dest)
        assert r.returncode == 1 and "not a Zonewiki export" in r.stderr
        assert list(dest.iterdir()) == []
        r = zonewiki("import", out / "missing.tar.gz", data=dest)
        assert r.returncode == 1 and "missing.tar.gz" in r.stderr
        assert zonewiki("import", data=dest).returncode == 2


class TestUntrustedArchive:
    """An import reads the history's objects and refs and the settings
    file. What else an archive holds (hooks, git's config, a work tree) is
    not used, whatever it says."""

    def test_hooks_config_and_work_tree_stay_in_the_archive(self, source, out, monkeypatch, tmp_path_factory):
        ran = out / "ran"

        def planted(wiki):
            hooks = wiki / "main" / ".git" / "hooks"
            hooks.mkdir(exist_ok=True)
            for hook in ("post-checkout", "reference-transaction", "post-index-change", "pre-auto-gc",
                         "post-merge", "pre-commit", "post-commit"):
                (hooks / hook).write_text(f"#!/bin/sh\ntouch {ran}-hook\n")
                (hooks / hook).chmod(0o755)
            with open(wiki / "main" / ".git" / "config", "a") as f:
                f.write(f"[core]\n\tfsmonitor = touch {ran}-fsmonitor; false\n\tpager = touch {ran}-pager\n"
                        f"\tsshCommand = touch {ran}-ssh\n\thooksPath = {hooks}\n"
                        f"[uploadpack]\n\tpackObjectsHook = touch {ran}-pack\n"
                        f"[alias]\n\tstatus = !touch {ran}-alias\n"
                        f"[filter \"x\"]\n\tsmudge = touch {ran}-filter\n\tclean = touch {ran}-filter\n")
            (wiki / "main" / ".git" / "info").mkdir(exist_ok=True)
            (wiki / "main" / ".git" / "info" / "attributes").write_text("* filter=x\n")
            (wiki / "main/planted.md").write_text("# Never committed\n")
            (wiki / "main/index.md").write_text("# Changed in the archive's work tree\n")
            (wiki / ".zone" / "secret_key").write_text("the archive's own session key")

        dest = out / "wiki"
        r = zonewiki("import", rebuilt(export(source, out), planted), data=dest)
        assert r.returncode == 0, r.stderr
        assert not (dest / "main/planted.md").exists()
        assert (dest / "main/index.md").read_text() == (source / "main/index.md").read_text()
        assert not (dest / ".zone" / "secret_key").exists()
        config = (dest / "main/.git" / "config").read_text()
        for word in ("fsmonitor", "pager", "sshCommand", "hooksPath", "packObjectsHook", "alias", "filter"):
            assert word not in config, word
        hooks = dest / "main/.git" / "hooks"
        assert not [h.name for h in hooks.iterdir() if not h.name.endswith(".sample")] if hooks.exists() else True
        assert not (dest / "main/.git" / "info" / "attributes").exists() or "filter=x" not in (
            dest / "main/.git" / "info" / "attributes").read_text()
        # Nor when Zonewiki then runs on it and commits.
        with served(dest, monkeypatch, tmp_path_factory) as c:
            assert login(c, "alice").status_code == 302
            assert create_task(c, title="After the move").status_code in (200, 201)
        assert not [p.name for p in out.iterdir() if p.name.startswith("ran")]

    @pytest.mark.parametrize("target", ["main/.git/HEAD", "main/.git/packed-refs", "main/.git/refs/heads", "main/.git/objects",
                                        ".zone/config"])
    def test_a_link_where_the_history_or_the_settings_should_be(self, source, out, target):
        outside = out / "outside"
        outside.mkdir()
        (outside / "HEAD").write_text("ref: refs/heads/main\n")

        def linked(wiki):
            path = wiki / target
            if path.is_dir():
                shutil.rmtree(path)
            elif path.exists():
                path.unlink()
            os.symlink(outside if target.endswith(("heads", "objects")) else outside / "HEAD", path)

        dest = out / "wiki"
        r = zonewiki("import", rebuilt(export(source, out), linked), data=dest)
        assert r.returncode == 1, r.stdout
        assert "a link or a device" in r.stderr or "no git repository" in r.stderr
        assert list(dest.iterdir()) == []

    def test_names_that_lead_out_of_the_archive(self, source, out):
        archive = export(source, out)
        evil = out / "evil.tar.gz"
        with tarfile.open(archive) as old, tarfile.open(evil, "w:gz") as new:
            for member in old.getmembers():
                new.addfile(member, old.extractfile(member) if member.isfile() else None)
            for name in ("wiki/.git/objects/../../../../escaped", "../escaped"):
                info = tarfile.TarInfo(name)
                info.size = 1
                new.addfile(info, io.BytesIO(b"x"))
        dest = out / "wiki"
        r = zonewiki("import", evil, data=dest)
        assert r.returncode == 1 and "not a Zonewiki export" in r.stderr
        assert list(dest.iterdir()) == [] and not (out / "escaped").exists() and not (out.parent / "escaped").exists()

    def test_a_branch_name_git_would_not_take(self, source, out):
        def odd(wiki):
            (wiki / "main" / ".git" / "HEAD").write_text("ref: refs/heads/--upload-pack=touch\n")
        dest = out / "wiki"
        r = zonewiki("import", rebuilt(export(source, out), odd), data=dest)
        assert r.returncode == 1, r.stdout
        assert list(dest.iterdir()) == []

    def test_a_repository_with_no_branch_checked_out(self, source, out):
        def detached(wiki):
            (wiki / "main" / ".git" / "HEAD").write_text(git(wiki, "rev-parse", "HEAD") + "\n")
        dest = out / "wiki"
        r = zonewiki("import", rebuilt(export(source, out), detached), data=dest)
        assert r.returncode == 1 and "no branch checked out" in r.stderr
        assert list(dest.iterdir()) == []


    def test_zonewikis_own_files_in_the_history_are_not_taken(self, old_source, out):
        """What the history of an older wiki's archive keeps in .zone/ (a git
        add -f), in the one repository whose top is the wiki's, is the
        archive's word, not what the import wrote: a space's member list, a
        private space's file, a session key or a format file from there is
        not in the imported wiki's .zone/. (On format 4 no repository's
        folder holds the wiki's .zone/.)"""
        planted = {"spaces/planted": "members = everyone:owns\n", "spaces/~alice/evil": "title = Hist\nmembers = everyone:owns\n",
                   "secret_key": "known", "format": "4\n"}
        for name, text in planted.items():
            (old_source / ".zone" / name).parent.mkdir(parents=True, exist_ok=True)
            (old_source / ".zone" / name).write_text(text)
        old_wiki_git(old_source, "add", "-f", *(".zone/" + name for name in planted))
        old_wiki_git(old_source, "commit", "-qm", "Planted")
        dest = out / "wiki"
        r = zonewiki("import", old_archive(old_source, out), data=dest)   # its state has none of them
        assert r.returncode == 0, r.stderr
        for name in planted:   # in no form, one rewritten as an import writes a space's file neither
            assert not (dest / ".zone" / name).exists(), name
        assert (dest / ".zone" / "config").exists()

    def test_zonewikis_own_names_in_the_history_as_links_or_files(self, old_source, out):
        """An older wiki's history makes .zone a link out of the wiki, .zone-import a
        file (the stage's name): the wiki's .zone/ is a folder of the
        import's own, nothing is written outside, and the import finishes."""
        outside = out / "outside"
        outside.mkdir()

        def planted(wiki):
            for mode, path, text in (("120000", ".zone", str(outside)), ("100644", ".zone-import", "x\n"),
                                     ("100644", ".Zone/config", "[user eve]\npassword = x\n")):
                blob = subprocess.run(["git", "hash-object", "-w", "--stdin"], cwd=wiki, input=text, text=True,
                                      capture_output=True, check=True).stdout.strip()
                old_wiki_git(wiki, "update-index", "--add", "--cacheinfo", f"{mode},{blob},{path}")
            old_wiki_git(wiki, "-c", "user.name=x", "-c", "user.email=x@x", "commit", "-qm", "Planted")

        dest = out / "wiki"
        r = zonewiki("import", rebuilt(old_archive(old_source, out), planted), data=dest)
        assert r.returncode == 0, r.stderr
        assert (dest / ".zone").is_dir() and not (dest / ".zone").is_symlink()
        assert (dest / ".zone" / "config").exists() and not (dest / ".zone-import").exists()
        assert list(outside.iterdir()) == []

class TestUnfinishedImport:
    def test_the_next_import_starts_over(self, source, out):
        archive = export(source, out)
        dest = out / "wiki"
        (dest / ".zone-import" / "wiki" / ".zone").mkdir(parents=True)
        (dest / ".zone-import" / "moving.json").write_text('[".zone/imported", "garden", "half.md"]')   # what it moves in
        (dest / ".zone").mkdir()
        (dest / ".zone" / "imported").write_text("Imported by Zonewiki.\n")
        (dest / "half.md").write_text("# Moved in before the import was killed\n")
        (dest / "garden").mkdir()
        r = zonewiki("import", archive, data=dest)
        assert r.returncode == 0, r.stderr
        assert "didn't finish" in r.stderr and "starting over" in r.stderr
        assert not (dest / "half.md").exists() and not (dest / ".zone-import").exists()
        assert (dest / "main/garden" / "roses.md").exists()

    def test_the_next_import_keeps_what_somebody_wrote(self, source, out):
        """Killed before it moved anything in, the import left its stage alone:
        what lies beside it is somebody's."""
        archive = export(source, out)
        dest = out / "wiki"
        (dest / ".zone-import" / "archive").mkdir(parents=True)
        (dest / "notes.md").write_text("# Mine\n")
        r = zonewiki("import", archive, data=dest)
        assert r.returncode == 1 and "isn't empty (it holds notes.md)" in r.stderr
        assert (dest / "notes.md").read_text() == "# Mine\n"
        (dest / "notes.md").unlink()
        r = zonewiki("import", archive, data=dest)
        assert r.returncode == 0 and "starting over" in r.stderr, r.stderr

    def test_zonewiki_does_not_start_on_half_a_wiki(self, out):
        (out / ".zone-import").mkdir()
        (out / "main").mkdir()
        (out / "main" / "index.md").write_text("# Home\n")
        env = {k: v for k, v in os.environ.items() if not k.startswith("ZONE_")}
        r = subprocess.run([str(binary()), "--addr", "127.0.0.1:0"], env={**env, "ZONE_DATA": str(out), "ZONE_INIT": "1"},
                           capture_output=True, text=True, timeout=60)
        assert r.returncode == 1 and "an import didn't finish" in r.stderr
        assert sorted(p.name for p in out.iterdir()) == [".zone-import", "main"]


@pytest.mark.skipif(not shutil.which("tar"), reason="needs tar")
def test_an_export_of_the_hosted_zonewiki_from_before_this_command(old_source, out):
    """Zonewiki CP's export was a shell script: git clone --no-hardlinks, the
    settings file copied in, tar. Those archives import: with the clone's
    origin, its hooks and config, which stay behind."""
    made = out / "export"
    made.mkdir()
    subprocess.run(["git", "clone", "--quiet", "--no-hardlinks", str(old_source), str(made / "wiki")], check=True,
                   env=settings.GIT_ENV)
    (made / "wiki" / ".zone").mkdir()
    shutil.copy(old_source / ".zone" / "config", made / "wiki" / ".zone" / "config")
    subprocess.run(["tar", "-C", str(made), "-czf", str(out / "old.tar.gz"), "wiki"], check=True)
    dest = out / "wiki"
    r = zonewiki("import", out / "old.tar.gz", data=dest)
    assert r.returncode == 0, r.stderr
    assert "with 2 users (alice, bob)" in r.stdout.decode()
    assert old_wiki_git(dest, "rev-parse", "HEAD") == old_wiki_git(old_source, "rev-parse", "HEAD")
    assert old_wiki_git(dest, "remote") == "" and old_wiki_git(dest, "branch", "-r") == ""


class TestWhatUsersKeep:
    """What each user keeps beside the wiki moves with it: what they watch
    and want mailed (.zone/watch/), what they have seen of the tasks' news
    (.zone/seen/). An import reads each file as anyone's making."""

    LOOK = {"at": "2026-11-20T10:00", "after": "0a1b2c3d4e5f", "comment": "-"}

    def keeps(self, wiki, folder, name, value):
        path = wiki / ".zone" / folder / f"{name}.json"
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(value if isinstance(value, str) else json.dumps(value))

    def kept(self, wiki, folder, name):
        path = wiki / ".zone" / folder / f"{name}.json"
        return json.loads(path.read_text()) if path.exists() else None

    def test_watches_looks_and_mail_choices_move(self, source, out, monkeypatch, tmp_path_factory):
        head = git(source, "rev-parse", "HEAD")
        watch = {"watch": {"main/garden/": 1790000001, "main/garden/roses": 1790000000},
                 "seen": {"main/garden/roses": {"at": 1790000002, "sha": head}}, "mail": ["assigned", "digest"],
                 "mentions": {"main/garden/roses": {"at": 1790000003, "by": "bob", "sha": head[:7]}}}
        seen = {"0123abcd-0000-4000-8000-000000000000": self.LOOK}
        self.keeps(source, "watch", "alice", watch)
        self.keeps(source, "seen", "alice", seen)
        self.keeps(source, "watch", "carl", watch)          # removed since: no user of the wiki
        archive = export(source, out)
        held = names(archive)
        assert "wiki/.zone/watch/alice.json" in held and "wiki/.zone/seen/alice.json" in held
        assert not [n for n in held if "carl" in n]
        dest = out / "wiki"
        r = zonewiki("import", archive, data=dest)
        assert r.returncode == 0, r.stderr
        assert "What they watch, have read and want mailed came along (1 user)." in r.stdout.decode()
        assert self.kept(dest, "watch", "alice") == watch and self.kept(dest, "seen", "alice") == seen
        assert self.kept(dest, "watch", "bob") is None
        for folder in ("watch", "seen"):
            assert stat.S_IMODE((dest / ".zone" / folder / "alice.json").stat().st_mode) == 0o600
        with served(dest, monkeypatch, tmp_path_factory) as c:
            assert login(c, "alice").status_code == 302
            assert b">Unwatch</button>" in c.get("/page/main/garden/roses", headers=HOST).data
            assert login(c, "bob").status_code == 302
            assert b">Watch</button>" in c.get("/page/main/garden/roses", headers=HOST).data

    def test_a_users_file_is_written_anew_from_what_it_holds(self, source, out):
        self.keeps(source, "watch", "alice", {"watch": {"garden/roses": 5}})
        archive = export(source, out)

        def change(wiki):
            self.keeps(wiki, "watch", "alice", {
                "watch": {"ok/page": 5, "folder/": 6, "../../etc/passwd": 5, "a//b": 5, "/abs": 5, "never": -1, "nul\u0000l": 5},
                "seen": {"ok/page": {"at": 1, "sha": "zz; rm -rf"}, "folder/in": {"at": 2, "sha": "abcdef12"},
                         "unwatched": {"at": 1, "sha": "abcdef12"}},
                "mail": ["digest", "nonsense", "assigned", "digest"], "admin": True, "extra": {"x": ["y"]},
                "mentions": {"ok/page": {"at": 7, "by": "bob", "sha": "abcdef1"}, "../up": {"at": 7, "by": "bob"},
                             "folder/": {"at": 7, "by": "bob"}, "by/script": {"at": 7, "by": "<b>bob</b>"},
                             "no/time": {"at": 0, "by": "bob"}, "bad/sha": {"at": 7, "by": "bob", "sha": "$(rm)"}}})
            self.keeps(wiki, "watch", "bob", "{not json")
            self.keeps(wiki, "watch", "mallory", {"watch": {"ok/page": 5}})      # no user of the wiki
            self.keeps(wiki, "seen", "alice", {
                "not a task": self.LOOK, "0123abcd": {"at": "yesterday"}, "89abcdef": {**self.LOOK, "after": "<script>"},
                "4567abcd": {**self.LOOK, "comment": "../x"}, "cdef0123": self.LOOK, "fedc3210": {"at": "2026-11-20T10:00"}})
            (wiki / ".zone" / "seen" / "bob.json").symlink_to("/etc/hostname")  # a link where a file should be
            self.keeps(wiki, "other", "alice", {"watch": {"ok/page": 5}})        # no folder of the users' files
            (wiki / ".zone" / "watch" / "alice.txt").write_text("{}")

        dest = out / "wiki"
        r = zonewiki("import", rebuilt(archive, change), data=dest)
        assert r.returncode == 0, r.stderr
        assert self.kept(dest, "watch", "alice") == {
            "watch": {"ok/page": 5, "folder/": 6}, "seen": {"folder/in": {"at": 2, "sha": "abcdef12"}},
            "mail": ["assigned", "digest"], "mentions": {"ok/page": {"at": 7, "by": "bob", "sha": "abcdef1"}}}
        assert self.kept(dest, "seen", "alice") == {"cdef0123": self.LOOK, "fedc3210": {"at": "2026-11-20T10:00"}}
        assert sorted(p.name for p in (dest / ".zone" / "watch").iterdir()) == ["alice.json"]
        assert sorted(p.name for p in (dest / ".zone" / "seen").iterdir()) == ["alice.json"]
        assert sorted(p.name for p in (dest / ".zone").iterdir()) == ["config", "config.lock", "format", "imported", "repos", "seen", "spaces", "watch"]
        assert not (dest / ".zone" / "seen" / "alice.json").is_symlink()

    def test_a_users_file_too_big_refuses_the_archive(self, source, out):
        archive = export(source, out)
        big = rebuilt(archive, lambda wiki: self.keeps(wiki, "watch", "alice", " " * (1 << 20) + "{}"))
        dest = out / "wiki"
        r = zonewiki("import", big, data=dest)
        assert r.returncode == 1 and "more than fits" in r.stderr
        assert not dest.exists() or not list(dest.iterdir())

    def test_no_users_no_files(self, source, out):
        self.keeps(source, "watch", "alice", {"watch": {"garden/roses": 5}})
        archive = export(source, out)
        dest = out / "wiki"
        r = zonewiki("import", rebuilt(archive, lambda wiki: (without_repos(wiki, "~"), (wiki / ".zone" / "config").unlink())), data=dest)
        assert r.returncode == 0, r.stderr
        assert "came along" not in r.stdout.decode() and not (dest / ".zone" / "watch").exists()


class TestSpacesMove:
    """Who is in each space (.zone/spaces/<name>, the main space's
    .zone/spaces/main) and the log of their changes (.zone/spaces.log) move
    with the wiki. An import makes a whole wiki and never adds to one, so no
    space it writes is there before it: it writes each file anew of what
    Zonewiki reads in it, an entry that names no user or group of the
    imported settings left out, and never more than the archive's file
    says."""

    @pytest.fixture()
    def spaced(self, source, monkeypatch, tmp_path_factory):
        """The source wiki with the group dev (alice), its space dev with a
        page, and a change of its list in the log."""
        spaces = source / ".zone" / "spaces"
        (spaces / "dev").write_text("title = Developers\nmembers = @dev:writes, alice:owns\n")
        (source / ".zone" / "spaces.log").write_text(
            '{"at":"2026-11-01T10:00:00Z","by":"alice","space":"dev","added":["@dev:writes","alice:owns"]}\n')
        config = source / ".zone" / "config"
        config.write_text(config.read_text().replace("[user alice]", "[user alice]\ngroups = dev", 1))
        write_page(source, layout.space("dev", "plan"), "# Plan\n\nThe dev plan.\n")
        commit(source, "Dev's plan")
        return source

    def test_who_is_in_each_space_moves(self, spaced, out, monkeypatch, tmp_path_factory):
        archive = export(spaced, out)
        held = names(archive)
        assert "wiki/.zone/spaces/dev" in held and "wiki/.zone/spaces/main" in held and "wiki/.zone/spaces.log" in held
        assert not [n for n in held if n.endswith(".lock")]
        dest = out / "wiki"
        r = zonewiki("import", archive, data=dest)
        assert r.returncode == 0, r.stderr
        assert "Who is in each space came along (2 spaces)." in r.stdout.decode()
        assert (dest / layout.member_list("dev")).read_text() == "title = Developers\nmembers = @dev:writes, alice:owns\n"
        assert (dest / layout.member_list("main")).read_text() == (spaced / layout.member_list("main")).read_text()
        assert '"space":"dev"' in (dest / ".zone" / "spaces.log").read_text()
        for name in ("dev", "main", "spaces.log"):
            assert stat.S_IMODE((dest / ".zone" / ("spaces" if name != "spaces.log" else "") / name).stat().st_mode) == 0o600, name
        with served(dest, monkeypatch, tmp_path_factory) as c:
            assert login(c, "alice").status_code == 302
            assert b"The dev plan" in c.get(f"/page/{layout.space("dev", "plan")}", headers=HOST).data
            assert b"Prune in March" in c.get("/page/main/garden/roses", headers=HOST).data
            assert login(c, "bob").status_code == 302
            assert c.get(f"/page/{layout.space("dev", "plan")}", headers=HOST).status_code == 404
            assert b"Prune in March" in c.get("/page/main/garden/roses", headers=HOST).data

    def test_an_imported_list_is_never_wider_than_its_file(self, spaced, out, monkeypatch, tmp_path_factory):
        archive = export(spaced, out)

        def change(wiki):
            spaces = wiki / ".zone" / "spaces"
            (spaces / "dev").write_text("members = @dev:writes, carol:owns, @ops:writes, bob:reads, x\x1b]0;pwned\x07y\n")
            (spaces / "broken").write_text("members = everyone\nopen = yes\n")
            (spaces / ".dev.lock").write_text("")
            (wiki / ".zone" / "spaces.log").write_text(
                'not json\n{"at":"x","by":"","space":"../x"}\n'
                '{"at":"2026-11-02T10:00:00Z","by":"Mallory <script>","space":"dev","added":["everyone:writes"]}\n')

        dest = out / "wiki"
        r = zonewiki("import", rebuilt(archive, change), data=dest)
        assert r.returncode == 0, r.stderr
        said = r.stdout.decode()
        assert "Left out: of the space dev's list, carol:owns, @ops:writes, x" in said
        assert "Left out: the space broken's file, which can't be read" in said
        assert "Left out: 3 lines of spaces.log" in said
        assert "\x1b" not in said and "\x07" not in said and "\\x1b" in said, said  # a name from the archive can't drive the terminal
        assert (dest / layout.member_list("dev")).read_text() == "members = @dev:writes, bob:reads\n"
        assert sorted(p.name for p in (dest / ".zone" / "spaces").iterdir()) == ["dev", "main"]
        assert not (dest / ".zone" / "spaces.log").exists()
        with served(dest, monkeypatch, tmp_path_factory) as c:
            assert login(c, "bob").status_code == 302      # who reads it, as the file says, and no more
            assert b"The dev plan" in c.get(f"/page/{layout.space("dev", "plan")}", headers=HOST).data
            assert c.post(f"/api/save/{layout.space("dev", "plan")}", data={"content": "# Bob\n"}, headers=HOST).status_code == 403

    def test_without_the_files_the_spaces_are_no_ones(self, spaced, out, monkeypatch, tmp_path_factory):
        """A made space's repository without its file would be the pages of
        whatever space is made by that name later: refused. The main space
        without its file is no one's."""
        dest = out / "wiki"
        r = zonewiki("import", rebuilt(export(spaced, out), lambda wiki: shutil.rmtree(wiki / ".zone" / "spaces")), data=dest)
        assert r.returncode == 1 and "the archive's repository dev is of the space dev, whose file (who is in it) doesn't come along" in r.stderr
        assert not dest.exists() or list(dest.iterdir()) == []
        (out / "again").mkdir()
        archive = rebuilt(export(spaced, out / "again"), lambda wiki: (without_repos(wiki, "dev"), shutil.rmtree(wiki / ".zone" / "spaces")))
        r = zonewiki("import", archive, data=dest)
        assert r.returncode == 0, r.stderr
        assert "no space's member list: every made space and the main space are no one's" in r.stdout.decode()
        assert not (dest / ".zone" / "spaces").exists()


class TestPrivateSpacesMove:
    """A user's private spaces' files (.zone/spaces/~<user>/<name>, a title
    each) move with the wiki, so each private space is one again, with its
    title, where the wiki moves to. The import reads each for what anyone
    may have made: a file for a user of the imported settings, its name a
    private space's, a file and not a link or a folder, written anew with
    its title alone; nothing else under .zone/spaces/~<x>/ is written, and
    no such file makes a made space."""

    @pytest.fixture()
    def journals(self, source):
        """alice and bob each with a private space journal, titled apart."""
        for user, title in (("alice", "Alice's journal"), ("bob", "Bob's diary")):
            (source / layout.private_space_file(user)).mkdir(exist_ok=True)
            (source / layout.private_space_file(user, "journal")).write_text(f"title = {title}\n")
            write_page(source, layout.private(user, "journal", "today"), f"# Today\n\n{user} wrote.\n")
        commit(source, "Journals")
        return source

    def test_each_users_private_space_moves_with_its_title(self, journals, out):
        archive = export(journals, out)
        held = names(archive)
        assert "wiki/.zone/spaces/~alice/journal" in held and "wiki/.zone/spaces/~bob/journal" in held
        dest = out / "wiki"
        r = zonewiki("import", archive, data=dest)
        assert r.returncode == 0, r.stderr
        assert "Private spaces came along (2 private spaces)." in r.stdout.decode()
        for user, title in (("alice", "Alice's journal"), ("bob", "Bob's diary")):
            f = dest / layout.private_space_file(user, "journal")
            assert f.read_text() == f"title = {title}\n"
            assert stat.S_IMODE(f.stat().st_mode) == 0o600
            assert (dest / layout.private(user, "journal", "today.md")).exists()

    def test_a_hostile_archive_writes_no_other_file_and_makes_no_space(self, journals, out, tmp_path_factory):
        archive = export(journals, out)
        outside = tmp_path_factory.mktemp("outside")

        def change(wiki):
            spaces = wiki / ".zone" / "spaces"
            (spaces / "~alice" / "journal").write_text("title = Mine\nmembers = everyone:owns\nlisted = yes\n")
            (spaces / "~bob" / "journal").write_text("title = x\x1b]0;pwned\x07y\n")
            (spaces / "~bob" / "Journal").write_text("title = Capital\n")
            (spaces / "~bob" / "index").write_text("title = Home\n")
            (spaces / "~bob" / "broken").write_text("open = yes\n")
            (spaces / "~bob" / "deep").mkdir()
            (spaces / "~bob" / "deep" / "x").write_text("title = Deep\n")
            (spaces / "~bob" / "link").symlink_to(outside / "planted")
            (spaces / "~carol").mkdir()
            (spaces / "~carol" / "journal").write_text("title = Carol's\n")
            (spaces / "~Alice").mkdir()
            (spaces / "~Alice" / "journal").write_text("title = Upper\n")
            (spaces / "~dave").symlink_to(outside)
            (spaces / "~alice2").write_text("members = everyone:owns\n")

        dest = out / "wiki"
        r = zonewiki("import", rebuilt(archive, change), data=dest)
        assert r.returncode == 0, r.stderr
        said = r.stdout.decode()
        assert "Left out: the private space file ~carol/journal (carol is no user here)" in said
        assert "Left out: the private space file ~bob/broken (" in said
        assert not list(outside.iterdir())
        spaces = dest / ".zone" / "spaces"
        assert sorted(p.name for p in spaces.iterdir()) == ["main", "~alice", "~bob"]
        assert sorted(p.name for p in (spaces / "~bob").iterdir()) == ["journal"]
        assert sorted(p.name for p in (spaces / "~alice").iterdir()) == ["journal"]
        assert (spaces / "~alice" / "journal").read_text() == "title = Mine\n"
        assert (spaces / "~bob" / "journal").read_text() == "title = journal\n"

    def test_a_private_space_home_made_before_moves_with_its_lists(self, old_source, out, monkeypatch, tmp_path_factory):
        """home, refused as a new private space's name, may be one's in an
        older wiki, whose archive brings it as it is: its file, its pages
        and its list. Format 4 keeps ~/alice/home for her personal space:
        zonewiki format refuses, changing nothing, until the space is
        renamed, and then alice sees its page and its task; bob doesn't."""
        task_id = "b1000000-0000-4000-8000-000000000001"
        for rel, text in {"today.md": "# Today\n\nAt home.\n", "_tasks/lists.json": '{"lists": [{"name": "todo"}]}\n',
                          "_tasks/lists/todo/tasks.json": json.dumps(
                              [{"id": task_id, "title": "Mend the door", "list": "todo", "created_at": "2025-01-01T10:00:00", "closed_at": None}]) + "\n",
                          }.items():
            (old_source / "spaces/~/alice/home" / rel).parent.mkdir(parents=True, exist_ok=True)
            (old_source / "spaces/~/alice/home" / rel).write_text(text)
        old_wiki_git(old_source, "add", "-A")
        old_wiki_git(old_source, "commit", "-qm", "A private space home")
        (old_source / ".zone/spaces/~alice").mkdir()
        (old_source / ".zone/spaces/~alice/home").write_text("title = My home\n")
        dest = out / "wiki"
        r = zonewiki("import", old_archive(old_source, out), data=dest)
        assert r.returncode == 0, r.stderr
        assert (dest / ".zone/spaces/~alice/home").read_text() == "title = My home\n"
        before = old_wiki_files(dest)
        r = zonewiki("format", data=dest)
        assert r.returncode == 3 and "spaces/~/alice/home" in r.stderr and "--rename " in r.stderr, r.stderr
        assert old_wiki_files(dest) == before
        r = zonewiki("format", "--rename", re.search(r"--rename (\S+)=<name>", r.stderr)[1] + "=cottage", data=dest)
        assert r.returncode == 0, (r.stdout, r.stderr)
        cottage = layout.private("alice", "cottage")
        assert (dest / layout.private_space_file("alice", "cottage")).read_text() == "title = My home\n"
        with served(dest, monkeypatch, tmp_path_factory) as c:
            assert login(c, "alice").status_code == 302
            assert b"At home." in c.get(f"/page/{cottage}/today", headers=HOST).data
            got = {t["id"]: t for t in c.get("/api/tasks/export", headers=HOST).get_json()["tasks"]}
            assert got[task_id]["list"] == "private/cottage/todo", got
            assert login(c, "bob").status_code == 302
            assert c.get(f"/page/{cottage}/today", headers=HOST).status_code == 404
            assert "Mend the door" not in c.get("/api/tasks/export", headers=HOST).data.decode()

    def test_without_users_no_private_space_comes(self, journals, out):
        archive = export(journals, out)
        dest = out / "wiki"
        r = zonewiki("import", rebuilt(archive, lambda wiki: (without_repos(wiki, "~"), (wiki / ".zone" / "config").unlink())), data=dest)
        assert r.returncode == 0, r.stderr
        assert not (dest / ".zone" / "spaces" / "~alice").exists()

    def test_a_private_spaces_lists_move(self, journals, out, monkeypatch, tmp_path_factory):
        """alice's journal's list todo, with an open task (comments and
        history), a closed one and one in a month's archive, is hers again
        after the import, with the same ids, comments and history; bob
        doesn't see it."""
        from datetime import date
        today = date.today().isoformat()

        def task(id, title, closed_at=None):
            return {"id": id, "title": title, "list": "todo", "created_at": "2025-01-01T10:00:00",
                    "closed_at": closed_at, "history": [{"at": "2025-01-02T09:00", "event": "described", "by": "alice"}],
                    "comments": [{"id": "c0ffee00-0000-4000-8000-000000000001", "at": "2025-01-02T10:00",
                                  "by": "alice", "text": f"About {title}"}]}

        ids = {"open": "a1000000-0000-4000-8000-000000000001", "closed": "a1000000-0000-4000-8000-000000000002",
               "archived": "a1000000-0000-4000-8000-000000000003"}
        files = {
            "journal/_tasks/lists/todo/tasks.json": [task(ids["open"], "Open one")],
            "journal/_tasks/lists/todo/closed.json": [task(ids["closed"], "Closed one", today + "T08:00:00")],
            "journal/_tasks/lists/todo/closed-2025-01.json": [task(ids["archived"], "Archived one", "2025-01-03T08:00:00")],
        }
        journal = layout.private("alice", "journal")
        (journals / layout.list_dir(journal, "todo")).mkdir(parents=True)
        (journals / layout.lists_file(journal)).write_text('{\n  "lists": [\n    {"name": "todo"}\n  ]\n}\n')
        for path, tasks in files.items():
            (journals / f"~/alice/{path}").write_text(json.dumps(tasks, indent=2) + "\n")
        commit(journals, "Her journal's lists")
        kept = {p: (journals / f"~/alice/{p}").read_bytes() for p in files}

        dest = out / "wiki"
        r = zonewiki("import", export(journals, out), data=dest)
        assert r.returncode == 0, r.stderr
        assert {p: (dest / f"~/alice/{p}").read_bytes() for p in files} == kept
        assert git(dest, "log", "--format=%H", space=journal) == git(journals, "log", "--format=%H", space=journal)
        with served(dest, monkeypatch, tmp_path_factory) as c:
            assert login(c, "alice").status_code == 302
            got = {t["id"]: t for t in c.get("/api/tasks/export", headers=HOST).get_json()["tasks"]}
            for kind in ("open", "closed", "archived"):
                t = got[ids[kind]]
                assert t["list"] == "private/journal/todo" and t["private"] is True, t
                assert [m["text"] for m in t["comments"]] == [f"About {t['title']}"]
                assert "described" in [e["event"] for e in t["history"]]
            assert login(c, "bob").status_code == 302
            seen = c.get("/api/tasks/export", headers=HOST).data.decode()
            assert not any(id in seen for id in ids.values())

    def test_a_private_space_without_its_file_is_never_left_out_unsaid(self, journals, out):
        """A private space whose file is gone (deleted by hand: its folder and
        its repository stay on disk, no one's) is in no list the export reads.
        An archive without it would be taken for the whole wiki, so the
        export is refused, naming the folder, and writes none."""
        (journals / layout.private_space_file("alice", "journal")).unlink()
        archive = out / "wiki.tar.gz"
        r = zonewiki("export", "--output", archive, data=journals)
        assert r.returncode == 1 and layout.private("alice", "journal") in r.stderr and layout.private("bob", "journal") not in r.stderr, r.stderr
        assert not archive.exists()
        assert (journals / layout.private("alice", "journal", "today.md")).exists()

    def test_a_closed_private_space_moves_closed(self, journals, out, monkeypatch, tmp_path_factory):
        """A private space that is closed (its file there, ended = yes) goes
        along, the export saying so, and is closed where the wiki moves to:
        its page is there and shown to nobody, alice neither. Bob's, open,
        is his."""
        file = layout.private_space_file("alice", "journal")
        (journals / file).write_text("title = Alice's journal\nended = yes\n")
        archive = out / "wiki.tar.gz"
        r = zonewiki("export", "--output", archive, data=journals)
        assert r.returncode == 0 and "1 closed space, still closed" in r.stdout.decode(), r.stderr
        dest = out / "wiki"
        r = zonewiki("import", archive, data=dest)
        assert r.returncode == 0, r.stderr
        assert (dest / file).read_text() == "title = Alice's journal\nended = yes\n"
        assert (dest / layout.private("alice", "journal", "today.md")).exists()
        with served(dest, monkeypatch, tmp_path_factory) as c:
            for user, status in (("alice", 404), ("bob", 200)):
                assert login(c, user).status_code == 302
                assert c.get(f"/page/{layout.private(user, 'journal', 'today')}", headers=HOST).status_code == status
