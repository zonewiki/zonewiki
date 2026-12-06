"""Who reads a made space changes nothing in it through any web door
(docs/spec/spaces.md, Members and roles): carol, an editor who writes in
the main space, reads the space hand through everyone:reads, through a
group, or owns it as a viewer. Every page, file and history write that
reaches hand is probed: no file of hand changes, and no commit touches it.
Who is in no entry of its list is answered as for a space that isn't
there."""

import re
import subprocess
from io import BytesIO

import pytest

from tests import layout
from tests import settings
from tests.conftest import HOST, notes_zip

USERS = {"alice": ("alice-pw", "alice-token"), "carol": ("carol-pw", "carol-token")}
HAND = layout.space("hand")

AS_READER = {
    "everyone": ("members = everyone:reads, alice:owns\n", {}),
    "group": ("members = @crew:reads, alice:owns\n", {"carol": {"groups": "crew"}}),
    "viewer-owns": ("members = carol:owns, alice:owns\n", {"carol": {"role": "viewer"}}),
}
IDS: dict[str, str] = {}


def git(wiki, *args):
    return subprocess.run(["git", *args], cwd=wiki, capture_output=True, text=True, check=True,
                          env=settings.GIT_ENV).stdout.strip()


def login(client, name):
    client.post("/logout", headers=HOST)
    assert client.post("/login", data={"username": name, "password": USERS[name][0]}, headers=HOST).status_code == 302


def hand_state(wiki):
    return {p.relative_to(wiki).as_posix(): p.read_bytes() for p in (wiki / HAND).rglob("*") if p.is_file()}


@pytest.fixture(params=list(AS_READER))
def reader(request, client, git_wiki_dir, monkeypatch):
    return make_wiki(client, git_wiki_dir, monkeypatch, *AS_READER[request.param])


@pytest.fixture()
def outsider(client, git_wiki_dir, monkeypatch):
    """carol in no entry of hand's list."""
    return make_wiki(client, git_wiki_dir, monkeypatch, "members = alice:owns\n", {})


def make_wiki(client, git_wiki_dir, monkeypatch, members, carol):
    """hand with a page alice changed and one she deleted, and its list
    members; a main page and folder; carol's note; signed in as carol,
    whose settings carol are, with an uncommitted change in hand."""
    monkeypatch.setattr(settings, "USERS", dict(USERS))
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"role": "admin"}})
    w = git_wiki_dir
    (w / layout.member_list("hand")).parent.mkdir(parents=True, exist_ok=True)
    (w / layout.member_list("hand")).write_text(members)
    (w / HAND).mkdir(parents=True)
    (w / HAND / "rules.md").write_text("# Rules\n\n- [ ] one\n\n[[gone]] #work\n")
    (w / HAND / "old.md").write_text("# Old\n")
    (w / "plans.md").write_text("# Plans\n\n#work\n")
    (w / "folder").mkdir()
    (w / "folder" / "gone.md").write_text("# Gone\n")
    git(w, "add", "-A")
    git(w, "commit", "-qm", "The wiki")
    (w / HAND / "rules.md").write_text("# Rules\n\n- [ ] one\n\n[[gone]] #work\n\nby alice\n")
    git(w, "commit", "-qam", "Update spaces/hand/rules")
    IDS["edit"] = git(w, "rev-parse", "HEAD")
    git(w, "rm", "-q", f"{HAND}/old.md")
    git(w, "commit", "-qm", "Delete spaces/hand/old")
    IDS["deleted"] = git(w, "rev-parse", "HEAD")
    IDS["first"] = git(w, "rev-parse", "HEAD~2")
    login(client, "carol")
    IDS["note"] = client.post("/api/notes", data={"title": "Carols"}, headers=HOST).get_json()["slug"]
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"role": "admin"}, **carol})
    login(client, "carol")
    (w / HAND / "rules.md").write_text("# Rules\n\n- [ ] one\n\n[[gone]] #work\n\nby alice\n\nuncommitted\n")
    return w


R = HAND  # short for the paths below
WRITES = [
    ("POST", f"/edit/{R}/rules", {"data": {"content": "# Carol\n"}}),
    ("POST", f"/edit/{R}/fresh", {"data": {"content": "# Carol\n"}}),
    ("POST", f"/api/save/{R}/rules", {"data": {"content": "# Carol\n"}}),
    ("POST", "/new", {"data": {"slug": f"{R}/fresh"}}),
    ("POST", "/link-new", {"data": {"slug": "gone", "on": f"{R}/rules"}}),
    ("POST", "/relink", {"data": {"slug": "gone", "on": f"{R}/rules", "target": "folder/gone"}}),
    ("POST", f"/rename/{R}/rules", {"data": {"new_name": "rules"}}),
    ("POST", "/rename/plans", {"data": {"new_name": f"{R}/plans"}}),
    ("POST", "/rename/folder", {"data": {"new_name": f"{R}/folder", "folder": "1"}}),
    ("POST", f"/delete/{R}/rules", {}),
    ("POST", f"/restore/{R}/rules/{{first}}", {}),
    ("POST", f"/restore-deleted/{R}/old/{{deleted}}", {}),
    ("POST", "/changes/undo?sha={edit}", {}),
    ("POST", "/changes/undo?sha={deleted}", {}),
    ("POST", "/changes/restore?sha={deleted}", {}),
    ("POST", "/promote/{note}", {"data": {"folder": R, "name": "carols"}}),
    ("POST", "/append/{note}", {"data": {"page": f"{R}/rules", "heading": "Carol's"}}),
    ("POST", f"/api/toggle-checkbox/{R}/rules", {"data": {"idx": "0"}}),
    ("POST", "/api/commit-file", {"json": {"filepath": f"{R}/rules.md"}}),
    ("POST", "/api/commit-all", {}),
    ("POST", "/api/upload", {"data": lambda: {"file": (BytesIO(b"c"), "c.png"), "page": f"{R}/rules"}}),
    ("POST", "/api/upload", {"data": lambda: {"file": (BytesIO(b"c"), "c.png"), "page": f"{R}/"}}),
    ("POST", "/tasks/rename", {"data": {"tag": "work", "new_name": "job"}}),
    ("POST", "/import", {"data": lambda: {"file": (BytesIO(notes_zip()), "vault.zip"), "for": "group:hand"}}),
]


@pytest.mark.parametrize("method,path,kwargs", [pytest.param(*w, id=f"{w[1]} {i}") for i, w in enumerate(WRITES)])
def test_who_reads_a_made_space_changes_nothing_in_it(client, reader, method, path, kwargs):
    wiki = reader
    kwargs = {k: (v() if callable(v) else {kk: vv.format(**IDS) if isinstance(vv, str) else vv for kk, vv in v.items()}
                  if isinstance(v, dict) else v) for k, v in kwargs.items()}
    before, head = hand_state(wiki), git(wiki, "rev-parse", "HEAD")
    resp = client.open(path.format(**IDS), method=method, headers=HOST, **kwargs)
    assert resp.status_code < 500, resp.data.decode()[:300]
    assert hand_state(wiki) == before, resp.data.decode()[:300]
    assert git(wiki, "diff", "--name-only", head, "HEAD", "--", HAND, layout.member_list("hand")) == ""


@pytest.mark.parametrize("method,path,kwargs", [pytest.param(*w, id=f"{w[1]} {i}") for i, w in enumerate(WRITES)])
def test_an_outsider_is_answered_as_for_a_space_that_isnt_there(client, outsider, method, path, kwargs):
    """The same write with hand's name and with one no space has: the same answer."""
    def ask(name):
        swap = lambda s: s.replace("spaces/hand", f"spaces/{name}").replace("group:hand", f"group:{name}")
        kw = {k: {kk: swap(vv.format(**IDS)) if isinstance(vv, str) else vv for kk, vv in (v() if callable(v) else v).items()}
              for k, v in kwargs.items()}
        resp = client.open(swap(path.format(**IDS)), method=method, headers=HOST, **kw)
        # An import's id is new each time.
        return resp.status_code, re.sub(r'name="id" value="[0-9a-f]{32}"', "", resp.data.decode().replace(name, "NAME"))
    assert ask("hand") == ask("nosuch")
