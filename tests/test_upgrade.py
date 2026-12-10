"""The move into spaces/ (The move into spaces/ in docs/spec/deployment.md): a wiki with users that an
earlier Zonewiki kept, alice's pages in private/alice/ and the groups'
in groups/<group>/, with no space's file, is moved by Zonewiki 0.8 only:
this one's start refuses it and sends it there, and so a move 0.8 began
and a kill cut off; first users that come while Zonewiki runs are
refused alike."""

import datetime
import hashlib
import json
import os
import subprocess
import time

import pytest

from tests import goserver, settings
from tests.conftest import HOST
from tests.goserver import GoClient, binary

USERS = {name: (f"{name}-pw", "") for name in ("alice", "bob", "carol")}

# dev: alice is in it, no owner; ops: nobody is in it, owned by bob; qa:
# owned by alice, with no folder; groups/old/: a folder of no group.
GROUPS = "[group ops]\nowners = bob\n\n[group qa]\nowners = alice\n"


@pytest.fixture(autouse=True)
def earlier_wiki(no_users, monkeypatch):
    """Each wiki here is an earlier one, made without users (not the
    tests' TEST_USER, which would name it at its first start) and without
    a login on purpose; the users come after."""
    monkeypatch.setattr(settings, "NO_LOGIN", True)


def git(wiki, *args):
    return subprocess.run(["git", *args], cwd=wiki, capture_output=True, text=True, check=True,
                          env=settings.GIT_ENV).stdout.strip()


def sha(text):
    return "sha256:" + hashlib.sha256(text.encode()).hexdigest()


def write_connections(wiki, connections):
    """.zone/grants as an earlier Zonewiki kept it: a connection for each
    (token, user, groups), limited to those groups ("groups"), the token its
    access token."""
    later = (datetime.datetime.now(datetime.timezone.utc) + datetime.timedelta(days=1)).strftime("%Y-%m-%dT%H:%M:%SZ")
    (wiki / ".zone").mkdir(exist_ok=True)
    (wiki / ".zone/grants").write_text(json.dumps([{
        "id": token, "user": user, "client": "Probe", "client_hash": "", "redirect": "example.org", "read_only": False,
        "no_private": False, "groups": groups, "made": "2026-01-01T00:00:00Z", "used": "", "access": sha(token),
        "access_expires": later, "refresh": sha(token + "-refresh"), "refresh_expires": later} for token, user, groups in connections]))


@pytest.fixture()
def wiki(git_wiki_dir, monkeypatch):
    """alice (in dev), bob and carol; alice's plan and photo in
    private/alice/, dev's roadmap and chart in groups/dev/, ops's notes in
    groups/ops/, a page in groups/old/, the home linking dev's roadmap, all
    committed in format 1; connections limited to dev, to qa and to ops; and
    no space's file, as an earlier Zonewiki had none (the tests' servers
    write none here)."""
    monkeypatch.setattr(settings, "USERS", dict(USERS))
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"groups": "dev"}})
    monkeypatch.setattr(settings, "CONFIG_FILE", GROUPS)
    monkeypatch.setattr(goserver, "write_group_spaces", lambda config: None)
    monkeypatch.setattr(goserver, "write_main_space", lambda config: None)
    w = git_wiki_dir
    files = {
        "private/alice/plan.md": "# Plan\n\n![photo](/private/alice/_assets/photo.png)\n",
        "private/alice/_assets/photo.png": "alice's photo",
        "groups/dev/roadmap.md": "# Roadmap\n\n![chart](/groups/dev/_assets/chart.png)\n",
        "groups/dev/_assets/chart.png": "dev's chart",
        "groups/ops/notes.md": "# Ops notes\n\nRotate the keys.\n",
        "groups/old/archive.md": "# Archive\n\nOld things.\n",
        "index.md": "# Home\n\n[[groups/dev/roadmap]]\n",
    }
    for rel, text in files.items():
        (w / rel).parent.mkdir(parents=True, exist_ok=True)
        (w / rel).write_text(text)
    assert (w / ".zone-format").read_text() == "1\n"
    assert not (w / ".zone" / "spaces").exists()
    write_connections(w, [("dev-token", "alice", ["dev"]), ("qa-token", "alice", ["qa"]), ("ops-token", "bob", ["ops"])])
    git(w, "add", "-A")
    git(w, "commit", "-q", "-m", "An earlier wiki")
    return w


def sign_in(client, name):
    client.post("/logout", headers=HOST)
    assert client.post("/login", data={"username": name, "password": USERS[name][0]}, headers=HOST).status_code == 302
    return client


def run(wiki, *args):
    """The binary on the wiki, with the settings file the tests' server
    gets: a command, or a start that stops (its exit and
    log); a start that serves is ended at once."""
    goserver.write_config(goserver.config_text())
    env = {**{k: v for k, v in os.environ.items() if not k.startswith("ZONE_")}, **goserver._settings()}
    argv = [str(binary()), *args] if args else [str(binary()), "--addr", "127.0.0.1:0", *goserver._flags()]
    proc = subprocess.Popen(argv, env=env, text=True, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
    out = proc.stdout.readline()
    if " listening on " in out:
        proc.terminate()
    with proc.stdout, proc.stderr:
        out += proc.stdout.read()
        err = proc.stderr.read()
    return proc.wait(timeout=60), out, err


def files_of(wiki):
    return {p: p.read_bytes() for p in wiki.rglob("*") if p.is_file() and ".git" not in p.parts}


def test_the_start_sends_it_to_zonewiki_0_8(wiki):
    """This Zonewiki doesn't move the folders: the start is refused, sent
    to Zonewiki 0.8, which does, and changes nothing."""
    goserver.write_config(goserver.config_text())
    before = files_of(wiki)
    code, out, err = run(wiki)
    assert code != 0 and "start it once with Zonewiki 0.8" in err and "0.7" not in err, err
    assert files_of(wiki) == before


def test_a_move_cut_off_sends_it_to_zonewiki_0_8(wiki):
    """A move that Zonewiki 0.8 began and a kill cut off (its journal there,
    the format already 2) is refused too: 0.8 finishes it."""
    (wiki / ".zone-format").write_text("2\n")
    (wiki / ".zone" / "spaces-move.json").write_text("{}")
    code, out, err = run(wiki)
    assert code != 0 and "was cut off" in err and "start the wiki once with Zonewiki 0.8" in err, err


def until(check):
    """check, given up to six seconds: a change of the settings file is
    taken up at a request's look, at most once a second."""
    for _ in range(60):
        if check():
            return True
        time.sleep(0.1)
    return check()


def test_users_that_come_while_it_runs_get_the_spaces(git_wiki_dir, monkeypatch, tmp_path_factory):
    """A wiki without users, private/alice/ and groups/dev/, groups/ops/ in
    it, gets its first users while Zonewiki runs (the settings file changed
    by hand, as zonewiki user add does): the naming is refused as a start
    refuses it, nothing written, the wiki as it was, /api/health and the
    log saying why (only Zonewiki 0.8 moves the folders, or rename them;
    /api/health only points to the log: no one is signed in to read it);
    the restart is refused too, with the same words."""
    monkeypatch.setattr(goserver, "write_group_spaces", lambda config: None)
    monkeypatch.setattr(goserver, "write_main_space", lambda config: None)
    w = git_wiki_dir
    for rel, text in {"private/alice/plan.md": "# Plan\n", "groups/dev/roadmap.md": "# Roadmap\n",
                      "groups/ops/notes.md": "# Ops notes\n"}.items():
        (w / rel).parent.mkdir(parents=True, exist_ok=True)
        (w / rel).write_text(text)
    git(w, "add", "-A")
    git(w, "commit", "-q", "-m", "Before the users")
    log = tmp_path_factory.mktemp("go") / "without.log"
    spaces = w / ".zone" / "spaces"
    with GoClient(log) as c:
        c.live.ensure()
        with monkeypatch.context() as m:   # the settings file changed by hand, the server running on
            m.setattr(settings, "USERS", dict(USERS))
            m.setattr(settings, "USER_SETTINGS", {"alice": {"groups": "dev"}})
            m.setattr(settings, "CONFIG_FILE", GROUPS)
            text = goserver.config_text()
        (w / ".zone" / "config").write_text(text)
        assert until(lambda: c.get("/api/health", headers=HOST).status_code == 503), log.read_text()
        error = c.get("/api/health", headers=HOST).get_json()["error"]
        assert "see Zonewiki's log" in error and "alice" not in error, error
        assert "Zonewiki 0.8" in log.read_text() and "rename private/ and groups/" in log.read_text()
        assert not (w / ".zone-format").exists() or (w / ".zone-format").read_text() != "2\n"
        assert not (spaces / "main").exists() and not (spaces / "dev").exists() and (w / "groups" / "dev").exists()
        assert c.get("/page/private/alice/plan", headers=HOST).status_code == 200   # as before: no login yet
    monkeypatch.setattr(settings, "USERS", dict(USERS))
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"groups": "dev"}})
    monkeypatch.setattr(settings, "CONFIG_FILE", GROUPS)
    code, out, err = run(w)
    assert code != 0 and "private/alice holds a folder" in err and "rename private/ and groups/" in err, err
    assert (w / "groups" / "dev").exists() and not (spaces / "main").exists() and (w / ".zone-format").read_text() != "2\n"


def test_a_wiki_in_spaces_without_the_files_is_named_and_not_mended(git_wiki_dir, monkeypatch, tmp_path_factory):
    """A wiki in format 2 whose spaces/dev/ has no space's file (as a
    development build left it) is not mended: no list is guessed from the
    group's name, and the start's log names the folder and what an admin
    does."""
    monkeypatch.setattr(goserver, "write_group_spaces", lambda config: None)
    monkeypatch.setattr(settings, "USERS", dict(USERS))
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"groups": "dev"}})
    w = git_wiki_dir
    (w / "spaces" / "dev").mkdir(parents=True)
    (w / "spaces" / "dev" / "roadmap.md").write_text("# Roadmap\n")
    (w / ".zone-format").write_text("2\n")
    git(w, "add", "-A")
    git(w, "commit", "-q", "-m", "In spaces")
    log = tmp_path_factory.mktemp("go") / "server.log"
    with GoClient(log) as c:
        c.live.ensure()
        assert not (w / ".zone" / "spaces" / "dev").exists()
        sign_in(c, "alice")
        assert c.get("/page/spaces/dev/roadmap", headers=HOST).status_code == 404
    said = log.read_text()
    assert "spaces/dev: no space's file names them" in said and "--existing-folder" in said
