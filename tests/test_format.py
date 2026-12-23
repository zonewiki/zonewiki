"""zonewiki format through the binary (The switch to format 4 in
docs/spec/deployment.md): a wiki in format 3 with spaces (a renamed one,
a private one), uploads, tasks, a draft and a watch made one repository
per space, and served; a run killed in its switch and taken on by the
next; --abort before the switch and after it; and the start refusing the
wiki in format 3 and the tombstoned one.

Who sees what is asked of the server after the run (READERS): this
release serves no wiki in format 3, so what each user could open in it is
written out, by the spaces' member lists."""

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
from tests.oldwiki import old_wiki, old_wiki_files, old_wiki_git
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
# Who opens each page, by its path in format 3: dev is alice's and bob's, ops carol's, a user's spaces the user's alone.
READERS = {"index.md": {"alice", "bob", "carol"}, "spaces/dev/roadmap.md": {"alice", "bob"}, "spaces/ops/notes.md": {"carol"},
           "spaces/~/alice/plan.md": {"alice"}, "spaces/~/alice/diary/day.md": {"alice"}}
RENAME = ("--rename", "ops=operations")
# What a start says of a switch cut off (store.FormatCutOffIn), before
# it reads the format: the tombstone beside a journal.
CUT_OFF = "a format of the wiki was cut off in its switch"
ARCHIVE = Path(".zone/archive/before-format-4")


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
    (the run's, never written here): its exit, stdout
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
def wiki(monkeypatch, tmp_path_factory):
    """A stopped wiki in format 3, of alice (an admin), bob and carol:
    PAGES and UPLOADS committed, a task in alice's Inbox, SPACES' files and
    the main space's; bob watches dev's roadmap, alice left a draft of it,
    and a connection of bob's is limited to dev."""
    monkeypatch.setattr(settings, "USERS", dict(USERS))
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"role": "admin"}})
    files = {rel: text for rel, (text, _) in {**PAGES, **UPLOADS}.items()}
    files["spaces/~/alice/_tasks/tasks.json"] = json.dumps(
        [{"id": "t1", "title": "Call the bank", "status": "todo", "created": "2026-01-01"}], indent=2) + "\n"
    w = old_wiki(monkeypatch, tmp_path_factory.mktemp("format") / "wiki", files)
    goserver.write_config(goserver.config_text())
    state = {f"spaces/{name}": text for name, (text, _) in SPACES.items()} | {
        "spaces/main": goserver.MAIN_SPACE, "watch/bob.json": json.dumps({"watch": {"spaces/dev/roadmap": 1767225600}}),
        "drafts/alice/spaces/dev/roadmap.json": json.dumps({
            "content": PAGES["spaces/dev/roadmap.md"][0] + "\nMore.\n", "base": PAGES["spaces/dev/roadmap.md"][0],
            "at": datetime.datetime.now(datetime.timezone.utc).isoformat()})}
    for rel, text in state.items():
        (w / ".zone" / rel).parent.mkdir(parents=True, exist_ok=True)
        (w / ".zone" / rel).write_text(text)
    write_connections(w, [("dev-token", "bob", ["dev"])])   # a connection limited to a space the run doesn't rename,
    grants = json.loads((w / ".zone/grants").read_text())    # as format 3 keeps the limit (spaces, not groups)
    (w / ".zone/grants").write_text(json.dumps([{**{k: v for k, v in g.items() if k != "groups"}, "spaces": g["groups"]}
                                                for g in grants]))
    return w


def format_old_address(c, name, old, new, reads):
    """The page's address in format 3 (old), asked of the server on the
    formatted wiki by who reads it or doesn't."""
    for door, was, now in (("page", old, new), ("folder", old.rpartition("/")[0], new.rpartition("/")[0])):
        if not was:
            continue   # the main space's top: /folder/ is its address still
        resp = c.get(f"/{door}/{was}?a=1", headers=HOST)
        if reads:
            assert (resp.status_code, resp.headers["Location"]) == (302, f"/{door}/{now}?a=1"), (name, was)
        else:
            never = c.get(f"/{door}/{was}-never?a=1", headers=HOST)
            assert resp.status_code in (400, 404) and "Location" not in resp.headers, (name, was, resp.status_code)
            assert (resp.status_code, resp.get_data()) == (
                never.status_code, never.get_data().replace(b"-never", b"")), (name, was)   # a refusal may quote the name typed


def format_seen(log):
    """Who opens each page of the formatted wiki, asked of the server on
    it, by the page's path in format 3 (as READERS); a page that doesn't
    open answers 404, telling no one that it is there. The page's address
    in format 3, and its folder's, lead a reader to the new one, and
    answer anyone else as one where nothing ever was."""
    seen = {}
    with GoClient(log) as c:
        c.live.ensure()
        for name in USERS:
            format_sign_in(c, name)
            for rel, (text, new) in PAGES.items():
                resp = c.get(f"/page/{new.removesuffix('.md')}", headers=HOST)
                assert resp.status_code in (200, 404), (name, new, resp.status_code)
                if resp.status_code == 200:
                    assert f"<h1>{text.splitlines()[0].removeprefix('# ')}</h1>" in resp.get_data(as_text=True), new
                    seen.setdefault(rel, set()).add(name)
                format_old_address(c, name, rel.removesuffix(".md"), new.removesuffix(".md"), resp.status_code == 200)
    return seen


def format_snapshot(root):
    """A formatted wiki as two runs on copies of one wiki with one stage's
    journal (its time, so its first commits) make it alike: its files
    (old_wiki_files), the time of spaces.log's lines masked (the run's own,
    as it staged), and each repository by its head, its files' blobs (git
    ls-files -s) and its status."""
    snap = old_wiki_files(root)
    if ".zone/spaces.log" in snap:
        snap[".zone/spaces.log"] = re.sub(rb'"at":"[^"]*"', b'"at":""', snap[".zone/spaces.log"])
    for git_dir in root.rglob(".git"):
        repo = git_dir.parent
        snap[f"{repo.relative_to(root).as_posix()} repo"] = tuple(old_wiki_git(repo, *args) for args in (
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


def test_format_whole_wiki(wiki, tmp_path_factory):
    """The run lays each page and upload out in its space's repository
    (one commit, clean), its links and upload links rewritten to resolve
    there; each space keeps its member list under its new name, so its
    pages keep their readers; alice's task, bob's watch and alice's draft
    follow their pages; the settings file, the connections and the other
    files the run keeps are byte for byte as they were; the old history,
    tree and .zone are in the archive, byte for byte; --status says format 4 with
    no journal; and the start serves it, each page to its readers and no one else."""
    tree = {rel: b for rel, b in old_wiki_files(wiki).items() if not rel.startswith(".zone/")}
    state = {rel: b for rel, b in old_wiki_files(wiki).items()
             if rel.startswith(".zone/") and not rel.startswith((".zone/index/", ".zone/tmp/"))}
    head = old_wiki_git(wiki, "rev-parse", "HEAD")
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
        assert old_wiki_git(wiki / repo, "rev-list", "--count", "HEAD") == "1" and old_wiki_git(wiki / repo, "status", "--porcelain") == "", repo
    assert "Call the bank" in (wiki / "~/alice/home/_tasks/tasks.json").read_text()
    watch = (wiki / ".zone/watch/bob.json").read_text()
    assert "dev/roadmap" in watch and "spaces/dev" not in watch, watch
    draft = json.loads((wiki / ".zone/drafts/alice/dev/roadmap.json").read_text())
    assert draft["content"] == (wiki / "dev/roadmap.md").read_text() + "\nMore.\n", draft
    assert not (wiki / ".zone/drafts/alice/spaces").exists()
    archived = wiki / ARCHIVE
    assert old_wiki_files(archived / "tree") == tree
    assert {f".zone/{rel}": b for rel, b in old_wiki_files(archived / "state").items()} == state
    assert old_wiki_git(wiki, "--git-dir", str(archived / "git"), "rev-parse", "HEAD") == head
    assert "An earlier wiki" in old_wiki_git(wiki, "--git-dir", str(archived / "git"), "log", "--format=%s")
    old_wiki_git(wiki, "--git-dir", str(archived / "git"), "fsck", "--no-progress")
    live = old_wiki_files(wiki)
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
    assert format_seen(tmp_path_factory.mktemp("go") / "after.log") == READERS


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
    before = old_wiki_files(cut)
    code, out, err = format_cmd("--abort")
    assert code == 3 and "refused: format:" in err and old_wiki_files(cut) == before, (out, err)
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
    the run made no commit of leftovers), and the wiki is one in format 3
    again: the start refuses it, writing nothing, and sends it to zonewiki
    format, which takes it on."""
    pristine = old_wiki_files(wiki)
    git_was = [old_wiki_git(wiki, *args) for args in (("rev-parse", "HEAD"), ("status", "--porcelain"))]
    cut = format_cut_off(wiki, format_faultpoints, monkeypatch, tmp_path_factory,
                         lambda copy, at: (copy / ".zone/format-journal.json").exists() and format_is(copy) == "3\n"
                         and (copy / ".zone/format-stage").exists())
    code, out, err = format_cmd("--abort")
    assert code == 0 and "aborted" in out, (out, err)
    assert old_wiki_files(cut) == pristine
    assert [old_wiki_git(cut, *args) for args in (("rev-parse", "HEAD"), ("status", "--porcelain"))] == git_was
    old_wiki_git(cut, "fsck", "--no-progress")
    code, out, err = format_start()
    assert code != 0 and "are in format 3" in err and "then run zonewiki format" in err and "Zonewiki 0.9" not in err, (code, out, err)
    assert old_wiki_files(cut) == pristine
    code, out, err = format_cmd(*RENAME)
    assert code == 0 and format_is(cut) == "4\n", (out, err)


def test_a_format_cut_off_at_its_tombstone_is_refused_at_the_start(wiki, format_faultpoints, monkeypatch, tmp_path_factory):
    """A wiki whose format a kill cut off right after its tombstone, the
    journal still saying stage (the cut of test_format_killed_then_resumed
    is one with the journal saying switch), says format 4 and isn't yet:
    the start refuses it as a switch cut off, changing nothing, and sends
    it to zonewiki format."""
    cut = format_cut_off(wiki, format_faultpoints, monkeypatch, tmp_path_factory,
                         lambda copy, at: format_is(copy) == "4\n")
    assert json.loads((cut / ".zone/format-journal.json").read_text())["step"] == "stage"
    before = old_wiki_files(cut)
    code, out, err = format_start()
    assert code != 0 and CUT_OFF in err and "run zonewiki format again" in err, err
    assert old_wiki_files(cut) == before
