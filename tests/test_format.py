"""zonewiki format through the binary (The switch to format 4 in
docs/spec/deployment.md): a wiki in format 3 with spaces (a renamed one,
a private one), uploads, tasks, a draft and a watch made one repository
per space; a run killed in its switch and taken on by the next; --abort
before the switch and after it; and the release before format 4 (this
build's start: store.WikiFormat is 3 until step 6e) refusing the
formatted wiki and the tombstoned one.

Who sees what is checked before the run through the server, and after it
by each page's space and that space's member list: no release serves
format 4 before 6e, which serves it and can ask the server then."""

import datetime
import json
import os
import re
import shutil
import subprocess
from pathlib import Path

import pytest

from tests import goserver, settings
from tests.conftest import HOST
from tests.goserver import REPO, GoClient, binary
from tests.test_upgrade import write_connections

USERS = {name: (f"{name}-pw", "") for name in ("alice", "bob", "carol")}
# Each page by its path in format 3, its text, and its path after the run.
PAGES = {
    "index.md": ("# Home\n\n[[spaces/dev/roadmap]] and ![photo](/_assets/photo.png)\n", "main/index.md"),
    "spaces/dev/roadmap.md": ("# Roadmap\n\n![chart](/spaces/dev/_assets/chart.png) and [[index]]\n", "dev/roadmap.md"),
    "spaces/ops/notes.md": ("# Ops notes\n\nRotate the keys. [[spaces/dev/roadmap]]\n", "operations/notes.md"),
    "spaces/~/alice/plan.md": ("# Plan\n\n![me](/spaces/~alice/_assets/me.png)\n", "~/alice/home/plan.md"),
    "spaces/~/alice/diary/day.md": ("# Day\n\nDear diary. [[spaces/~/alice/plan]]\n", "~/alice/diary/day.md"),
}
UPLOADS = {
    "_assets/photo.png": ("the main photo", "main/_assets/photo.png"),
    "spaces/dev/_assets/chart.png": ("dev's chart", "dev/_assets/chart.png"),
    "spaces/~/alice/_assets/me.png": ("alice's photo", "~/alice/home/_assets/me.png"),
}
# Each space's file in .zone/spaces/, and its name after the run (ops renamed).
SPACES = {"dev": ("members = alice:owns, bob\n", "dev"), "ops": ("members = carol:owns\n", "operations"),
          "~alice/diary": ("title = Diary\n", "~alice/diary")}
RENAME = ("--rename", "ops=operations")
NEWER = "the wiki's files are in format 4 (.zone-format), which a newer Zonewiki wrote"
# What a start says of a switch cut off (store.FormatCutOffIn), before
# it reads the format: the tombstone beside a journal.
CUT_OFF = "a format of the wiki was cut off in its switch"
ARCHIVE = Path(".zone/archive/format-3")


def format_git(wiki, *args):
    return subprocess.run(["git", *args], cwd=wiki, capture_output=True, text=True, check=True,
                          env=settings.GIT_ENV).stdout.strip()


def format_cmd(*args, exe=None, env=None):
    """zonewiki format with args on the tests' wiki (settings.ZONE_DATA),
    by exe (another build) or the tests' binary: its exit, stdout and
    stderr. The wiki's settings file is the one it has: never written
    here, so a run that loses or changes it shows."""
    base = {k: v for k, v in os.environ.items() if not k.startswith("ZONE_")}
    r = subprocess.run([str(exe or binary()), "format", *args], env={**base, **goserver._settings(), **(env or {})},
                       capture_output=True, text=True, timeout=120)
    return r.returncode, r.stdout, r.stderr


def format_start():
    """The binary started on the tests' wiki, its settings file as it is
    (unlike test_upgrade's run, which writes it first): its exit, stdout
    and stderr for a start that stops; one that serves is ended at once
    (" listening on " in its stdout)."""
    base = {k: v for k, v in os.environ.items() if not k.startswith("ZONE_")}
    proc = subprocess.Popen([str(binary()), "--addr", "127.0.0.1:0", *goserver._flags()], env={**base, **goserver._settings()},
                            text=True, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
    out = proc.stdout.readline()
    if " listening on " in out:
        proc.terminate()
    with proc.stdout, proc.stderr:
        out += proc.stdout.read()
        err = proc.stderr.read()
    return proc.wait(timeout=60), out, err


@pytest.fixture(scope="session")
def format_faultpoints(tmp_path_factory):
    """Zonewiki built for the fault matrix (-tags faultpoints), once a
    session, in a folder pytest removes: ZONE_FAULT=format:<n>:kill kills
    it at the format's nth point."""
    out = tmp_path_factory.mktemp("fault") / "zonewiki"
    subprocess.run([shutil.which("go") or "go", "build", "-tags", "faultpoints", "-o", str(out), "."],
                   cwd=REPO / "go", check=True, timeout=600)
    return out


def format_sign_in(client, name):
    client.post("/logout", headers=HOST)
    assert client.post("/login", data={"username": name, "password": USERS[name][0]}, headers=HOST).status_code == 302
    return client


@pytest.fixture()
def format_users(monkeypatch):
    """alice (an admin), bob and carol from the wiki's first start on."""
    monkeypatch.setattr(settings, "USERS", dict(USERS))
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"role": "admin"}})


@pytest.fixture()
def wiki(format_users, git_wiki_dir, monkeypatch, tmp_path_factory):
    """A wiki in format 3: PAGES and UPLOADS committed, SPACES' files;
    then, through the server, a task of alice's and bob's watch on dev's
    roadmap; a draft alice left of it. Each user's view of each page
    (readers) is noted on the wiki's folder as w.readers."""
    w = git_wiki_dir
    files = {rel: text for rel, (text, _) in {**PAGES, **UPLOADS}.items()}
    for rel, text in files.items():
        (w / rel).parent.mkdir(parents=True, exist_ok=True)
        (w / rel).write_text(text)
    for name, (text, _) in SPACES.items():
        (w / ".zone/spaces" / name).parent.mkdir(parents=True, exist_ok=True)
        (w / ".zone/spaces" / name).write_text(text)
    format_git(w, "add", "-A")
    format_git(w, "commit", "-q", "-m", "The spaces")
    (w / ".zone/drafts/alice/spaces/dev").mkdir(parents=True)
    (w / ".zone/drafts/alice/spaces/dev/roadmap.json").write_text(json.dumps({
        "content": PAGES["spaces/dev/roadmap.md"][0] + "\nMore.\n", "base": PAGES["spaces/dev/roadmap.md"][0],
        "at": datetime.datetime.now(datetime.timezone.utc).isoformat()}))
    readers = {}
    with GoClient(tmp_path_factory.mktemp("go") / "before.log") as c:
        c.live.ensure()
        for name in USERS:
            format_sign_in(c, name)
            for rel in PAGES:
                readers[(name, rel)] = c.get(f"/page/{rel.removesuffix('.md')}", headers=HOST).status_code
        format_sign_in(c, "alice")
        assert c.post("/api/tasks", json={"title": "Call the bank"}, headers=HOST).status_code in (200, 201)
        format_sign_in(c, "bob")
        assert c.post("/watch", data={"page": "spaces/dev/roadmap"}, headers=HOST).status_code == 303
    assert readers == {("alice", "index.md"): 200, ("alice", "spaces/dev/roadmap.md"): 200,
                       ("alice", "spaces/ops/notes.md"): 404, ("alice", "spaces/~/alice/plan.md"): 200,
                       ("alice", "spaces/~/alice/diary/day.md"): 200,
                       ("bob", "index.md"): 200, ("bob", "spaces/dev/roadmap.md"): 200,
                       ("bob", "spaces/ops/notes.md"): 404, ("bob", "spaces/~/alice/plan.md"): 404,
                       ("bob", "spaces/~/alice/diary/day.md"): 404,
                       ("carol", "index.md"): 200, ("carol", "spaces/dev/roadmap.md"): 404,
                       ("carol", "spaces/ops/notes.md"): 200, ("carol", "spaces/~/alice/plan.md"): 404,
                       ("carol", "spaces/~/alice/diary/day.md"): 404}, readers
    write_connections(w, [("dev-token", "bob", ["dev"])])   # a connection limited to a space the run doesn't rename,
    grants = json.loads((w / ".zone/grants").read_text())    # as this release keeps the limit (spaces, not groups)
    (w / ".zone/grants").write_text(json.dumps([{**{k: v for k, v in g.items() if k != "groups"}, "spaces": g["groups"]}
                                                for g in grants]))
    assert "[user alice]" in (w / ".zone/config").read_text()   # the settings file the servers left, read as it is from here on
    return w


def format_files(root):
    """Every file under root by its path, its bytes, outside git's folders
    and without the locks a run takes (.zone/*.lock)."""
    return {p.relative_to(root).as_posix(): p.read_bytes() for p in root.rglob("*")
            if p.is_file() and ".git" not in p.relative_to(root).parts and not p.name.endswith(".lock")}


def format_snapshot(root):
    """A formatted wiki as two runs on copies of one wiki with one stage's
    journal (its time, so its first commits) make it alike: its files
    (format_files), the time of spaces.log's lines masked (the run's own,
    as it staged), and each repository by its head, its files' blobs (git
    ls-files -s) and its status."""
    snap = format_files(root)
    if ".zone/spaces.log" in snap:
        snap[".zone/spaces.log"] = re.sub(rb'"at":"[^"]*"', b'"at":""', snap[".zone/spaces.log"])
    for git_dir in root.rglob(".git"):
        repo = git_dir.parent
        snap[f"{repo.relative_to(root).as_posix()} repo"] = tuple(format_git(repo, *args) for args in (
            ("rev-parse", "HEAD"), ("ls-files", "-s"), ("status", "--porcelain")))
    return snap


def format_cut_off(pristine, exe, monkeypatch, tmp_path_factory, cut):
    """A copy of the wiki pristine, its format killed at the first point
    whose path (the fault line's) cut(copy, path) takes: point n of a run
    on a fresh copy each, n from 1. ZONE_DATA is the copy then."""
    for n in range(1, 200):
        copy = tmp_path_factory.mktemp("cut") / "wiki"
        shutil.copytree(pristine, copy, symlinks=True)
        monkeypatch.setattr(settings, "ZONE_DATA", copy)
        code, out, err = format_cmd(*RENAME, exe=exe, env={"ZONE_FAULT": f"format:{n}:kill"})
        at = re.search(r'fault point format \d+ \("(.*)"\): kill', err)
        assert at and code == -9, f"point {n}: exit {code}, never cut where asked: {out} {err}"
        if cut(copy, at.group(1)):
            return copy
    raise AssertionError("no point of 200 is the cut asked for")


def format_nth_in(nth, prefix):
    """A cut for format_cut_off: the nth point whose path starts with prefix."""
    seen = []

    def cut(copy, at):
        seen.extend([at] if at.startswith(prefix) else [])
        return len(seen) == nth
    return cut


def format_is(wiki):
    """The wiki's format file: .zone/format, else an older wiki's root .zone-format."""
    now = wiki / ".zone/format"
    return (now if now.is_file() else wiki / ".zone-format").read_text()


def test_format_whole_wiki(wiki):
    """The run lays each page and upload out in its space's repository
    (one commit, clean), its links and upload links rewritten to resolve
    there; each space keeps its member list under its new name, so its
    pages keep their readers; alice's task, bob's watch and alice's draft
    follow their pages; the settings file, the connections and the other
    files the run keeps are byte for byte as they were; the old history,
    tree and .zone are in the archive, byte for byte; --status says format 4 with no journal."""
    tree = {rel: b for rel, b in format_files(wiki).items() if not rel.startswith(".zone/") and rel != ".zone-format"}
    state = {rel: b for rel, b in format_files(wiki).items()
             if rel.startswith(".zone/") and not rel.startswith((".zone/index/", ".zone/tmp/"))}
    head = format_git(wiki, "rev-parse", "HEAD")
    code, out, err = format_cmd("--json", *RENAME)
    assert code == 0 and json.loads(out)["result"] == "formatted", (out, err)
    assert format_is(wiki) == "4\n" and not (wiki / ".git").exists() and not (wiki / "spaces").exists()
    for old, (was, new) in PAGES.items():   # each link opens what it opened, each upload link shows what it showed
        text, page = (wiki / new).read_text(), wiki / new
        assert [PAGES[link + ".md"][1] for link in re.findall(r"\[\[([^]|]+)", was)] == \
            [link.removeprefix("/") + ".md" for link in re.findall(r"\[\[([^]|]+)", text)], (new, text)
        assert [UPLOADS[url.removeprefix("/").replace("~alice", "~/alice")][0] for url in re.findall(r"\]\(([^)]+)\)", was)] == \
            [page.parent.joinpath(url).read_text() for url in re.findall(r"\]\(([^)]+)\)", text)], (new, text)
    for old, (data, new) in UPLOADS.items():
        assert (wiki / new).read_text() == data
    for old, (text, new) in SPACES.items():
        assert (wiki / ".zone/spaces" / new).read_text() == text, new
    assert (wiki / ".zone/spaces/main").read_text() == goserver.MAIN_SPACE and not (wiki / ".zone/spaces/ops").exists()
    for repo in ("main", "dev", "operations", "~/alice/home", "~/alice/diary", "~/bob/home", "~/carol/home"):
        assert format_git(wiki / repo, "rev-list", "--count", "HEAD") == "1" and format_git(wiki / repo, "status", "--porcelain") == "", repo
    assert "Call the bank" in (wiki / "~/alice/home/_tasks/tasks.json").read_text()
    watch = (wiki / ".zone/watch/bob.json").read_text()
    assert "dev/roadmap" in watch and "spaces/dev" not in watch, watch
    draft = json.loads((wiki / ".zone/drafts/alice/dev/roadmap.json").read_text())
    assert draft["content"] == (wiki / "dev/roadmap.md").read_text() + "\nMore.\n", draft
    assert not (wiki / ".zone/drafts/alice/spaces").exists()
    archived = wiki / ARCHIVE
    assert format_files(archived / "tree") == tree
    assert {f".zone/{rel}": b for rel, b in format_files(archived / "state").items()} == state
    assert format_git(wiki, "--git-dir", str(archived / "git"), "rev-parse", "HEAD") == head
    assert "The spaces" in format_git(wiki, "--git-dir", str(archived / "git"), "log", "--format=%s")
    format_git(wiki, "--git-dir", str(archived / "git"), "fsck", "--no-progress")
    live = format_files(wiki)
    rewritten = (".zone/watch/", ".zone/drafts/", ".zone/spaces/ops", ".zone/tasks-checked", ".zone/spaces.log", ".zone/grants")
    kept = {rel: b for rel, b in state.items() if not rel.startswith(rewritten)}
    assert {".zone/config", ".zone/secret_key"} <= kept.keys()
    assert {rel: live.get(rel) for rel in kept} == kept   # design 8's kept files: the settings (users, roles) above all
    # The connections are written again as Zonewiki writes them (a space was renamed), every field kept.
    assert [{k: g[k] for k in was} for g, was in zip(json.loads(live[".zone/grants"]), json.loads(state[".zone/grants"]))] == \
        json.loads(state[".zone/grants"])
    assert live[".zone/spaces.log"].startswith(state.get(".zone/spaces.log", b""))
    code, out, err = format_cmd("--status", "--json")
    assert code == 0 and json.loads(out) == {"format": 4, "journal": "none"}, (out, err)


def test_format_killed_then_resumed(wiki, format_faultpoints, monkeypatch, tmp_path_factory):
    """Killed in its switch (the second root entry about to be moved into
    the archive, the first moved: the resume finds that one done, its
    source gone and its target there), the wiki is tombstoned: a start
    refuses it, --abort is refused and changes nothing, --status says the
    switch (exit 5); the next run takes it on and leaves the wiki as a run
    never killed does. That run is not a fresh one: both begin from one
    stage cut off, its journal written here by hand (step stage, a fixed
    time), so they commit at one time and their repositories' heads are
    alike too; test_format_whole_wiki checks a fresh run."""
    (wiki / ".zone/format-journal.json").write_text('{"from":3,"to":4,"step":"stage","at":1797800000}')
    cut = format_cut_off(wiki, format_faultpoints, monkeypatch, tmp_path_factory, format_nth_in(2, f"{ARCHIVE}/tree/"))
    assert format_is(cut) == "4\n" and (cut / ".zone/format-journal.json").exists()
    assert len([e for e in (cut / ARCHIVE / "tree").iterdir()]) == 1, "the first root entry is not moved yet"
    code, out, err = format_start()
    assert code != 0 and CUT_OFF in err and "run zonewiki format again" in err, err
    before = format_files(cut)
    code, out, err = format_cmd("--abort")
    assert code == 3 and "refused: format:" in err and format_files(cut) == before, (out, err)
    code, out, err = format_cmd("--status")
    assert code == 5 and "format 4" in out, (out, err)
    code, out, err = format_cmd(*RENAME)
    assert code == 0, (out, err)
    monkeypatch.setattr(settings, "ZONE_DATA", wiki)
    code, out, err = format_cmd(*RENAME)
    assert code == 0, (out, err)
    assert format_snapshot(cut) == format_snapshot(wiki)


def test_format_abort_before_switch_restores(wiki, format_faultpoints, monkeypatch, tmp_path_factory):
    """Killed while it stages, the wiki is the old one with a stage and a
    journal beside it; --abort removes them, every file as it was, the
    repository too (its head, status and fsck: the wiki was committed, so
    the run made no commit of leftovers), and the wiki starts."""
    pristine = format_files(wiki)
    git_was = [format_git(wiki, *args) for args in (("rev-parse", "HEAD"), ("status", "--porcelain"))]
    cut = format_cut_off(wiki, format_faultpoints, monkeypatch, tmp_path_factory,
                         lambda copy, at: (copy / ".zone/format-journal.json").exists() and format_is(copy) == "3\n"
                         and (copy / ".zone/format-stage").exists())
    code, out, err = format_cmd("--abort")
    assert code == 0 and "aborted" in out, (out, err)
    assert format_files(cut) == pristine
    assert [format_git(cut, *args) for args in (("rev-parse", "HEAD"), ("status", "--porcelain"))] == git_was
    format_git(cut, "fsck", "--no-progress")
    code, out, err = format_start()
    assert " listening on " in out, (code, out, err)


def test_previous_release_refuses_formatted_wiki(wiki, format_faultpoints, monkeypatch, tmp_path_factory):
    """The release before format 4 (this build's start) refuses the
    formatted wiki with its newer-Zonewiki words, and one a kill cut off
    right after its tombstone, the journal still saying stage (the cut of
    test_format_killed_then_resumed is one with the journal saying
    switch), as a switch cut off, sending it to zonewiki format."""
    cut = format_cut_off(wiki, format_faultpoints, monkeypatch, tmp_path_factory,
                         lambda copy, at: format_is(copy) == "4\n")
    assert json.loads((cut / ".zone/format-journal.json").read_text())["step"] == "stage"
    code, out, err = format_start()
    assert code != 0 and CUT_OFF in err and "run zonewiki format again" in err, err
    monkeypatch.setattr(settings, "ZONE_DATA", wiki)
    assert format_cmd(*RENAME)[0] == 0
    code, out, err = format_start()
    assert code != 0 and "a format this release" in err and "doesn't serve" in err, err
    assert "snapshot taken before" in err and "Going back" in err, err
    assert "newer Zonewiki wrote" not in err and "import that archive" not in err, err
