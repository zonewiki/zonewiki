"""A wiki an earlier Zonewiki left (The start's refusals and The move into
spaces/ in docs/spec/deployment.md), older than zonewiki format takes on:
this one's start refuses it, whatever it holds, changes nothing and says
that there is no upgrade: it runs on with Zonewiki 0.8, which also
finishes a move into spaces/ that was cut off. Format 3 is tests/test_format.py's."""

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
