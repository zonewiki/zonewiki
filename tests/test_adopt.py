"""zonewiki space adopt through the binary (design-8): on a wiki in
format 4 of its own (a temporary folder), a folder beside it holding a
git repository Zonewiki didn't make is checked, staged and
reported, and left as it was; a real run makes it that space, which
the wiki then serves to its members alone. Nothing the folder's repository names
(its hooks, its config's commands) ever runs, and --json says the
report's counts in one object."""

import http.client
import json
import os
import shutil
import subprocess
import time
from urllib.parse import urlencode

import pytest

from tests import settings
from tests.goserver import REPO, binary, password_hash


ADOPT_USERS = {"alice": "alice-pw", "bob": "bob-pw"}


def adopt_git(folder, *args):
    subprocess.run(["git", "-c", "user.name=T", "-c", "user.email=t@x", *args], cwd=folder, capture_output=True,
                   text=True, check=True, env=settings.GIT_ENV)


def adopt_wiki(tmp_path, files):
    """A wiki in format 4 at tmp_path/wiki, made and named by a first
    start with its users ADOPT_USERS (adopt takes nothing into one not
    named yet) and stopped, and beside it the folder dev, a repository git
    made, on main, with files (rel: text) in one commit: the wiki's
    folder and dev's."""
    wiki = tmp_path / "wiki"
    (wiki / ".zone").mkdir(parents=True)
    (wiki / ".zone" / "config").write_text("".join(f"[user {u}]\npassword = {password_hash(p)}\n" for u, p in ADOPT_USERS.items()))
    (wiki / ".zone" / "config").chmod(0o600)
    proc = adopt_serve(wiki)
    adopt_stop(proc)
    dev = tmp_path / "dev"
    for rel, text in files.items():
        (dev / rel).parent.mkdir(parents=True, exist_ok=True)
        (dev / rel).write_text(text)
    adopt_git(dev, "init", "-q", "-b", "main")
    adopt_git(dev, "add", "-A")
    adopt_git(dev, "commit", "-q", "-m", "one")
    return wiki, dev


def adopt_serve(wiki):
    """Zonewiki started on the wiki at wiki (made where it is empty), its
    log in wiki's parent folder: the process, its port as .port."""
    base = {k: v for k, v in os.environ.items() if not k.startswith("ZONE_")}
    log = open(wiki.parent / "server.log", "ab")
    proc = subprocess.Popen([str(binary()), "--addr", "127.0.0.1:0", "--public", str(REPO / "public")],
                            env={**base, "ZONE_DATA": str(wiki), "ZONE_INIT": "1"}, stdout=subprocess.PIPE, stderr=log)
    log.close()
    line = proc.stdout.readline().decode()
    if " listening on " not in line:
        adopt_stop(proc)
        raise AssertionError((line, (wiki.parent / "server.log").read_text()))
    proc.port = int(line.rsplit(":", 1)[1])
    return proc


def adopt_stop(proc):
    """The server proc stopped."""
    proc.terminate()
    try:
        proc.wait(10)
    except subprocess.TimeoutExpired:
        proc.kill()
        proc.wait()
    proc.stdout.close()


def adopt_cmd(wiki, *args):
    """zonewiki space adopt with args on the wiki at wiki: its exit,
    stdout and stderr."""
    base = {k: v for k, v in os.environ.items() if not k.startswith("ZONE_")}
    r = subprocess.run([str(binary()), "space", "adopt", *map(str, args)], env={**base, "ZONE_DATA": str(wiki)},
                       capture_output=True, text=True, timeout=120)
    return r.returncode, r.stdout, r.stderr


def adopt_marker_script(marks, name):
    """A shell script that writes the file name in marks where it runs."""
    return f"#!/bin/sh\ntouch '{marks / name}'\ncat >/dev/null 2>&1 || true\n"


def test_dry_run_runs_no_folder_config(tmp_path):
    """The folder's hooks (in .git/hooks, which A1 doesn't read) never run
    in a dry run that passes; with a config naming a hooks folder, an
    fsmonitor, a filter and an include, each writing a marker, it passes
    too and runs nothing. That config names an extension no git knows, so
    a git that reads it at all fails."""
    marks = tmp_path / "marks"
    marks.mkdir()
    wiki, dev = adopt_wiki(tmp_path, {"page.md": "# A page\n"})
    hooks = dev / ".git" / "hooks"
    for hook in ("pre-commit", "post-commit", "post-checkout", "reference-transaction", "pre-auto-gc", "post-index-change"):
        (hooks / hook).write_text(adopt_marker_script(marks, hook))
        (hooks / hook).chmod(0o755)
    code, out, err = adopt_cmd(wiki, dev, "dev", "+alice:owns", "--dry-run")
    assert code == 0, (out, err)
    assert not list(marks.iterdir())

    script = tmp_path / "mark.sh"
    script.write_text(adopt_marker_script(marks, "config"))
    script.chmod(0o755)
    include = tmp_path / "included"
    include.write_text(f"[core]\n\tfsmonitor = {script}\n")
    with open(dev / ".git" / "config", "a") as config:
        config.write(f"[extensions]\n\tzonewikiNever = true\n[core]\n\trepositoryformatversion = 1\n\tfsmonitor = {script}\n\thooksPath = {hooks}\n[filter \"x\"]\n\tclean = {script}\n\tsmudge = {script}\n"
                     f"[include]\n\tpath = {include}\n")
    (dev / ".gitattributes").write_text("*.md filter=x\n")
    code, out, err = adopt_cmd(wiki, dev, "dev", "+alice:owns", "--dry-run")
    assert code == 0, (out, err)
    assert not list(marks.iterdir())
    assert not list((wiki / ".zone" / "tmp").iterdir())


def test_dry_run_json(tmp_path):
    """--dry-run --json writes one object on stdout: the result, the key
    and branch, and the report's counts (commits, people: authors and
    committers, files, pages, files gone, unshown paths named, "/"-led
    links and their pages); the folder is left as it was."""
    wiki, dev = adopt_wiki(tmp_path, {"page.md": "[[/notes/a]] and [b](/x)\n", "old.md": "o\n", ".github/w.yml": "on: push\n"})
    adopt_git(dev, "rm", "-q", "old.md")
    adopt_git(dev, "-c", "user.name=Anna", "-c", "user.email=anna@x", "commit", "-q", "-m", "two")
    before = {p: (p.stat().st_mtime_ns, p.read_bytes() if p.is_file() else None) for p in dev.rglob("*")}
    code, out, err = adopt_cmd(wiki, dev, "dev", "+alice:owns", "--dry-run", "--json")
    assert code == 0, (out, err)
    assert out.count("\n") == 1
    s = json.loads(out)
    assert {k: s[k] for k in ("result", "key", "branch", "commits", "people", "files", "pages", "gone", "unshown",
                              "unshown_paths", "links_absolute", "link_pages", "link_pages_named")} == {
        "result": "dry-run", "key": "dev", "branch": "main", "commits": 2, "people": 2, "files": 2, "pages": 1, "gone": 1,
        "unshown": 1, "unshown_paths": [".github/w.yml"], "links_absolute": 2, "link_pages": 1, "link_pages_named": ["page"]}
    assert before == {p: (p.stat().st_mtime_ns, p.read_bytes() if p.is_file() else None) for p in dev.rglob("*")}
    assert not list((wiki / ".zone" / "tmp").iterdir())


def adopt_real_wiki(tmp_path):
    """adopt_wiki with dev's page and a second commit."""
    wiki, dev = adopt_wiki(tmp_path, {"page.md": "# A page\n"})
    (dev / "page.md").write_text("# A page\n\nSecond draft.\n")
    adopt_git(dev, "commit", "-q", "-a", "-m", "Second draft of the page")
    return wiki, dev


def adopt_get(port, path, cookie=""):
    """GET path from the server on port with the session cookie: status and body."""
    conn = http.client.HTTPConnection("127.0.0.1", port, timeout=60)
    try:
        conn.request("GET", path, headers={"Host": "localhost", **({"Cookie": cookie} if cookie else {})})
        resp = conn.getresponse()
        return resp.status, resp.read().decode()
    finally:
        conn.close()


def adopt_sign_in(port, user):
    """The session cookie of user signed in on the server on port."""
    conn = http.client.HTTPConnection("127.0.0.1", port, timeout=60)
    try:
        conn.request("POST", "/login", body=urlencode({"username": user, "password": ADOPT_USERS[user]}),
                     headers={"Host": "localhost", "Content-Type": "application/x-www-form-urlencoded"})
        resp = conn.getresponse()
        resp.read()
        cookies = [c.split(";", 1)[0] for k, c in resp.getheaders() if k.lower() == "set-cookie"]
        assert resp.status == 302 and any(c.startswith("session=") for c in cookies), (resp.status, cookies)
        return "; ".join(cookies)
    finally:
        conn.close()


def test_adopt_then_serve(tmp_path):
    """After a real run, the wiki started on its folder serves dev as a
    space: its owner reads the page and its history, the adopted commits
    in it; to bob, no member, the page and its history are answered as a
    page dev doesn't have, the store's refusal of a space he isn't in."""
    wiki, dev = adopt_real_wiki(tmp_path)
    code, out, err = adopt_cmd(wiki, dev, "dev", "+alice:owns")
    assert code == 0, (out, err)
    proc = adopt_serve(wiki)
    try:
        port = proc.port
        alice = adopt_sign_in(port, "alice")
        status, body = adopt_get(port, "/page/dev/page", alice)
        assert status == 200 and "Second draft." in body, (status, body[:400])
        status, body = adopt_get(port, "/history/dev/page", alice)
        assert status == 200 and "Second draft of the page" in body, (status, body[:400])
        bob = adopt_sign_in(port, "bob")
        for path in ("/page/dev/page", "/history/dev/page"):
            status, body = adopt_get(port, path, bob)
            assert (status, body) == adopt_get(port, "/page/dev/nothere", bob) and status == 404, (path, status, body[:400])
            assert "There is no such page, or you can't see it." in body, path
    finally:
        adopt_stop(proc)


@pytest.fixture(scope="module")
def adopt_faultpoints(tmp_path_factory):
    """Zonewiki built for the fault matrix (-tags faultpoints), once a
    module: ZONE_FAULT=adopt:<n>:fail fails adopt's nth point."""
    out = tmp_path_factory.mktemp("fault") / "zonewiki"
    subprocess.run([shutil.which("go") or "go", "build", "-tags", "faultpoints", "-o", str(out), "."],
                   cwd=REPO / "go", check=True, timeout=600)
    return out


def test_exit_codes(tmp_path, adopt_faultpoints):
    """A real run's exit codes: 0 adopted; 3 for a second adopt of the
    key, refused as taken; 5 for a run that fails once the space is in place
    (each earlier point's failure, 4, leaves the wiki as it was), then
    0 for the rerun that finishes it."""
    first, dev = adopt_real_wiki(tmp_path / "first")
    code, out, err = adopt_cmd(first, dev, "dev", "+alice:owns")
    assert code == 0, (out, err)
    code, out, err = adopt_cmd(first, dev, "dev", "+alice:owns")
    assert code == 3 and "refused: taken:" in err, (out, err)

    wiki, dev = adopt_real_wiki(tmp_path / "second")
    base = {k: v for k, v in os.environ.items() if not k.startswith("ZONE_")}
    for n in range(1, 100):
        r = subprocess.run([str(adopt_faultpoints), "space", "adopt", str(dev), "dev", "+alice:owns"], capture_output=True, text=True,
                           env={**base, "ZONE_DATA": str(wiki), "ZONE_FAULT": f"adopt:{n}:fail"}, timeout=120)
        assert r.returncode in (4, 5), (n, r.returncode, r.stdout, r.stderr)
        if r.returncode == 5:
            break
    else:
        raise AssertionError("no point of 100 is past the list")
    assert "run the same command again" in r.stderr, r.stderr
    code, out, err = adopt_cmd(wiki, dev, "dev", "+alice:owns")
    assert code == 0, (out, err)
    assert "members = alice:owns" in (wiki / ".zone" / "spaces" / "dev").read_text()


def test_killed_as_it_is_put_in_place(tmp_path, adopt_faultpoints):
    """Killed between the line on .zone/repos and the rename, or right after
    the rename, the space has no file, and a run of the same command
    finishes it."""
    for step in ("list-store", "sync-store"):
        wiki, dev = adopt_real_wiki(tmp_path / step)
        base = {k: v for k, v in os.environ.items() if not k.startswith("ZONE_")}
        r = subprocess.run([str(adopt_faultpoints), "space", "adopt", str(dev), "dev", "+alice:owns"], capture_output=True, text=True,
                           env={**base, "ZONE_DATA": str(wiki), "ZONE_FAULT": f"{step}:1:kill"}, timeout=120)
        assert r.returncode == -9, (step, r.returncode, r.stderr)
        assert "dev\tadopt\t" in (wiki / ".zone" / "repos").read_text()
        assert (wiki / "dev").exists() == (step == "sync-store") and not (wiki / ".zone" / "spaces" / "dev").exists()
        code, out, err = adopt_cmd(wiki, dev, "dev", "+alice:owns")
        assert code == 0, (step, out, err)
        assert "members = alice:owns" in (wiki / ".zone" / "spaces" / "dev").read_text()


def test_adopt_beside_a_server(tmp_path):
    """A server that runs while the space is adopted serves it afterwards,
    without a restart, to its owner alone."""
    wiki, dev = adopt_real_wiki(tmp_path)
    proc = adopt_serve(wiki)
    try:
        alice, bob = adopt_sign_in(proc.port, "alice"), adopt_sign_in(proc.port, "bob")
        assert adopt_get(proc.port, "/page/dev/page", alice)[0] == 404
        code, out, err = adopt_cmd(wiki, dev, "dev", "+alice:owns")
        assert code == 0, (out, err)
        until = time.time() + 30
        while (got := adopt_get(proc.port, "/page/dev/page", alice))[0] != 200 and time.time() < until:
            time.sleep(0.2)
        assert got[0] == 200 and "Second draft." in got[1], (got[0], got[1][:400])
        assert adopt_get(proc.port, "/page/dev/page", bob)[0] == 404
    finally:
        adopt_stop(proc)
