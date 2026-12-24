"""A wiki an earlier Zonewiki left (The start's refusals and The move into
spaces/ in docs/spec/deployment.md): this one's start refuses it, whatever
it holds, changes nothing and says where it goes on. One older than format
3 has no upgrade: it runs on with Zonewiki 0.8, which also finishes a move
into spaces/ that was cut off. One in format 3, or whose change to format 4
began and didn't finish, is Zonewiki 0.9's to change."""

import datetime
import hashlib
import json
import os
import subprocess

import pytest

from tests import goserver, settings
from tests.goserver import binary
from tests.oldwiki import old_wiki, old_wiki_files, old_wiki_git

USERS = {name: (f"{name}-pw", "") for name in ("alice", "bob", "carol")}

# dev: alice is in it, no owner; ops: nobody is in it, owned by bob; qa:
# owned by alice, with no folder; groups/old/: a folder of no group.
GROUPS = "[group ops]\nowners = bob\n\n[group qa]\nowners = alice\n"

# A wiki with users from before spaces/ (format 1, or before the format
# file), and one in format 2, whose lists still say labels= and limit= and
# whose pages say mine=1.
BEFORE_SPACES = {
    "private/alice/plan.md": "# Plan\n\n![photo](/private/alice/_assets/photo.png)\n",
    "private/alice/_assets/photo.png": "alice's photo",
    "groups/dev/roadmap.md": "# Roadmap\n\n![chart](/groups/dev/_assets/chart.png)\n",
    "groups/dev/_assets/chart.png": "dev's chart",
    "groups/ops/notes.md": "# Ops notes\n\nRotate the keys.\n",
    "groups/old/archive.md": "# Archive\n\nOld things.\n",
    "index.md": "# Home\n\n[[groups/dev/roadmap]]\n",
}
BEFORE_TABS = {
    "index.md": "# Home\n\n[[spaces/dev/roadmap]]\n",
    "plans.md": "# Plans\n\n[[tasks: mine=1 labels=Me,Doing limit=4]]\n",
    "spaces/dev/roadmap.md": "# Roadmap\n",
    "spaces/~/alice/plan.md": "# Plan\n",
    "_tasks/lists.json": json.dumps({"lists": [{"name": "shop", "labels": "Buy,Now", "limit": "3", "view": "today"}]}, indent=2) + "\n",
}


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


def upgrade_wiki(monkeypatch, tmp_path_factory, files, fmt):
    """A stopped wiki of files in format fmt with the users alice (in dev),
    bob and carol, and connections limited to dev, to qa and to ops."""
    monkeypatch.setattr(settings, "USERS", dict(USERS))
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"groups": "dev"}})
    monkeypatch.setattr(settings, "CONFIG_FILE", GROUPS)
    w = old_wiki(monkeypatch, tmp_path_factory.mktemp("upgrade") / "wiki", files, fmt)
    goserver.write_config(goserver.config_text())
    write_connections(w, [("dev-token", "alice", ["dev"]), ("qa-token", "alice", ["qa"]), ("ops-token", "bob", ["ops"])])
    return w


def upgrade_start():
    """The binary started on the tests' wiki, with the folder as it is: its
    exit, stdout and stderr; a start that serves is ended at once."""
    env = {**{k: v for k, v in os.environ.items() if not k.startswith("ZONE_")}, **goserver._settings()}
    proc = subprocess.Popen([str(binary()), "--addr", "127.0.0.1:0", *goserver._flags()], env=env, text=True,
                            stdout=subprocess.PIPE, stderr=subprocess.PIPE)
    out = proc.stdout.readline()
    if " listening on " in out:
        proc.terminate()
    with proc.stdout, proc.stderr:
        out += proc.stdout.read()
        err = proc.stderr.read()
    return proc.wait(timeout=60), out, err


@pytest.mark.parametrize("files, fmt", [(BEFORE_SPACES, None), (BEFORE_SPACES, "1"), (BEFORE_TABS, "2")],
                         ids=["before the format file", "format 1", "format 2"])
@pytest.mark.parametrize("users", [True, False], ids=["users", "no users"])
def test_the_start_refuses_an_older_wiki(monkeypatch, tmp_path_factory, files, fmt, users):
    """This Zonewiki takes nothing over from formats before 3: the start is
    refused, saying that there is no upgrade and that the wiki runs on with
    Zonewiki 0.8, with its users in the settings and without (their file
    lost), ZONE_INIT set or not (the tests' starts set it); no file is
    written and nothing committed, so 0.8 finds the wiki as it was."""
    w = upgrade_wiki(monkeypatch, tmp_path_factory, files, fmt)
    if not users:
        (w / ".zone/config").unlink()
    before, head = old_wiki_files(w), old_wiki_git(w, "rev-parse", "HEAD")
    code, out, err = upgrade_start()
    assert code != 0 and " listening on " not in out, (out, err)
    assert (f"in format {fmt} " if fmt else "has no format file") in err and "there is no upgrade" in err, err
    assert "runs on with Zonewiki 0.8" in err and "Zonewiki 0.9" not in err and "zonewiki format" not in err, err
    assert old_wiki_files(w) == before
    assert old_wiki_git(w, "rev-parse", "HEAD") == head and old_wiki_git(w, "status", "--porcelain") == ""


def test_a_move_cut_off_is_zonewiki_0_8s_to_finish(monkeypatch, tmp_path_factory):
    """A move that Zonewiki 0.8 began and a kill cut off (its journal there,
    the format already 2) is refused too: 0.8 alone finishes it, and runs
    the wiki on."""
    w = upgrade_wiki(monkeypatch, tmp_path_factory, BEFORE_SPACES, "2")
    (w / ".zone" / "spaces-move.json").write_text("{}")
    before = old_wiki_files(w)
    code, out, err = upgrade_start()
    assert code != 0 and "was cut off" in err and "only Zonewiki 0.8 finishes it" in err and "there is no upgrade" in err and "Zonewiki 0.9" not in err, err
    assert old_wiki_files(w) == before


def everything(root):
    """What is in root: each path, a file's bytes with it, the locks and
    git's folders among them."""
    return {p.relative_to(root).as_posix(): p.read_bytes() if p.is_file() else None for p in root.rglob("*")}


def test_the_start_sends_a_wiki_in_format_3_to_zonewiki_0_9(monkeypatch, tmp_path_factory):
    """Zonewiki 0.9's zonewiki format changed such a wiki; this one's start
    says so and writes nothing, ZONE_INIT set (the tests' starts set it)."""
    w = upgrade_wiki(monkeypatch, tmp_path_factory, BEFORE_TABS, "3")
    before = everything(w)
    code, out, err = upgrade_start()
    assert code != 0 and " listening on " not in out, (out, err)
    assert "are in format 3" in err and "run Zonewiki 0.9's zonewiki format on it first" in err, err
    assert everything(w) == before


@pytest.mark.parametrize("at", ["staging", "said 4", "moved away"])
def test_a_change_of_format_cut_off_is_zonewiki_0_9_s_to_finish(monkeypatch, tmp_path_factory, at):
    """A change to format 4 that Zonewiki 0.9 began and a kill cut off: as
    it put the new layout together, right after its format file said 4, and
    with the whole old wiki moved into the archive and nothing moved in yet.
    The last looks like a folder no wiki was ever in, and is no new one:
    each is refused, nothing written, ZONE_INIT set, and sent to 0.9."""
    w = upgrade_wiki(monkeypatch, tmp_path_factory, BEFORE_TABS, "3")
    stage, archive = w / ".zone/format-stage", w / ".zone/archive/before-format-4"
    (stage / "main").mkdir(parents=True)
    (stage / "main/index.md").write_text("# Home\n")
    (w / ".zone/format-journal.json").write_text(json.dumps(
        {"from": 3, "to": 4, "step": "switch" if at == "moved away" else "stage", "at": 1797800000}))
    if at != "staging":
        (w / ".zone/format").write_text("4\n")
    if at == "moved away":
        (archive / "tree").mkdir(parents=True)
        (w / ".git").rename(archive / "git")
        for entry in [e for e in w.iterdir() if e.name != ".zone"]:
            entry.rename(archive / "tree" / entry.name)
    before = everything(w)
    code, out, err = upgrade_start()
    assert code != 0 and " listening on " not in out, (out, err)
    assert "a change of the wiki to format 4 began and didn't finish" in err and "finish it with Zonewiki 0.9's zonewiki format" in err, err
    assert everything(w) == before
