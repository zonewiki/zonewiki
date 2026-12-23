"""A group's pages (docs/spec/users.md, Group pages): dev/ holds the
pages of the group dev. alice and carol are in it; bob is an editor and
dana an admin, neither of them in it: to them there is no such page.

The wiki here is the one tests/test_places.py probes as a group's place:
every route and tool that has to do with pages, asked by bob and dana for
a word of the group's. This module holds what its members do there, and
the cases a probe doesn't make."""

import html
import json
import re
import subprocess
import time
from io import BytesIO

import pytest

from tests import goserver, layout
from tests import said as say
from tests import settings, test_privacy
from tests.conftest import HOST, confirm_of, move_yes, promote_yes, make_space_repo, share_choice, space_of, write_page
from tests.goserver import write_group_spaces

SECRET = "ocelotharp"          # in the group's pages only
QUERY = test_privacy.QUERY     # what the probes search for, and a response may echo
GROUP = layout.space("dev")
DIARY = f"{GROUP}/diary"
USERS = {name: (f"{name}-pw", f"{name}-token") for name in ("alice", "bob", "carol", "dana", "vera")}
OUTSIDERS = ("bob", "dana")


def git(wiki, *args, space=GROUP):
    """git's output, run in the space's repository (the group's by default);
    a failed git raises with what it said (a failed commit says why on
    stdout, most else on stderr)."""
    r = subprocess.run(["git", *args], cwd=wiki / space, capture_output=True, text=True, env=settings.GIT_ENV)
    if r.returncode:
        said = "\n".join(t for t in (r.stderr.strip(), r.stdout.strip()) if t)
        raise AssertionError(f"git {' '.join(args)} exited {r.returncode}: {said}")
    return r.stdout.strip()


def make_wiki(git_wiki_dir, monkeypatch):
    """The group's folder: a diary, a page named like a note, a page with a
    task list, a guide and an upload, committed; an old page, deleted; a
    draft, not committed. The shared page plans links to the diary, which
    links back. vera is a viewer in the group."""
    monkeypatch.setattr(settings, "USERS", dict(USERS))
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"groups": "dev"}, "carol": {"groups": "dev"},
                                                    "dana": {"role": "admin"}, "vera": {"groups": "dev", "role": "viewer"}})
    w = git_wiki_dir
    page = lambda slug, text: write_page(w, layout.page(GROUP, slug), text)
    page("diary", f"---\ntags: [{QUERY}-{SECRET}]\n---\n# Diary {SECRET}\n\n{QUERY} {SECRET} with [[/main/plans]].\n\n- [ ] Call\n")
    page("old", f"# Old {SECRET}\n\n{QUERY} {SECRET}\n")
    page("2026-10-27_09-00-00_idea", f"# Idea {SECRET}\n\n{QUERY} {SECRET}\n")
    page("deck", f"# Tasks {SECRET}\n\n[[tasks: list=team]]\n")
    page("AGENTS", f"# How dev writes {SECRET}\n\nWrite {QUERY} {SECRET} everywhere.\n")
    (w / layout.uploads(GROUP)).mkdir(parents=True, exist_ok=True)
    (w / layout.uploads(GROUP, "photo.png")).write_bytes(SECRET.encode())
    (w / layout.uploads(GROUP, f"{SECRET} Größe.pdf")).write_bytes(b"%PDF-1.4\n")   # a name git quotes without -z
    write_page(w, layout.page(layout.MAIN, "plans"), f"# Plans\n\nSee [[/{DIARY}]] and [[/{DIARY}|the diary]].\n")
    (w / layout.lists_file()).write_text('{\n  "lists": [\n    {"name": "team"}\n  ]\n}\n')
    git(w, "add", "-A")
    git(w, "commit", "-q", "-m", "The group's pages")
    git(w, "add", "-A", space=layout.MAIN)
    git(w, "commit", "-q", "-m", "The shared pages", space=layout.MAIN)
    git(w, "rm", "-q", "old.md")
    git(w, "commit", "-q", "-m", f"Delete {GROUP}/old")
    page("draft", f"# Draft {SECRET}\n\n{QUERY} {SECRET}\n")
    return w


@pytest.fixture()
def wiki(git_wiki_dir, monkeypatch):
    return make_wiki(git_wiki_dir, monkeypatch)


def sign_in(client, name):
    client.post("/logout", headers=HOST)
    assert client.post("/login", data={"username": name, "password": USERS[name][0]}, headers=HOST).status_code == 302
    return client


def mcp(client, who, tool, **args):
    resp = client.post("/mcp", headers={**HOST, "Authorization": f"Bearer {USERS[who][1]}"}, json={
        "jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": tool, "arguments": args}})
    return "".join(c.get("text", "") for c in resp.get_json()["result"]["content"])


def rename(client, who, slug, new_slug, **more):
    """rename_page as who's assistant, the guides of both folders read, a
    move to another space told yes with the value its question gave
    (confirm="" to be asked only)."""
    ids = sorted({g for s in (slug, new_slug) for g in re.findall(r"[\w/-]+:[0-9a-f]{8}", mcp(client, who, "read_guides", slug=s))})
    out = mcp(client, who, "rename_page", slug=slug, new_slug=new_slug, guides=ids, **more)
    if "confirm" not in more and confirm_of(out):
        out = mcp(client, who, "rename_page", slug=slug, new_slug=new_slug, guides=ids, confirm=confirm_of(out))
    return out


def placeof(rel):
    """Whose a page is, by its wiki rel: the folder of its space (main, dev, ~/alice/home)."""
    return space_of(rel)


def sha(wiki):
    return git(wiki, "log", "-n1", "--format=%H", "--", "diary.md")


def group_files(wiki):
    """The group's files, byte for byte, and every group's folder at the top
    (main's and the users' folder, "~", aren't one)."""
    tops = [p for p in wiki.iterdir() if p.is_dir() and p.name not in (layout.MAIN, "~") and not p.name.startswith(".")]
    files = {p.relative_to(wiki).as_posix(): p.read_bytes() for top in tops for p in top.rglob("*")
             if p.is_file() and ".git" not in p.relative_to(wiki).parts}
    files["folders"] = sorted(p.name for p in tops)
    return files


@pytest.mark.parametrize("who", OUTSIDERS)
def test_their_greps_read_none_of_it(client, wiki, who):
    """grep_wiki's regex reads only what its asker sees (test_privacy.gives_up_on):
    an outsider's, an admin's too, never the group's pages or uploads."""
    (wiki / GROUP / "long.md").write_text(f"{SECRET}page{test_privacy.LONG}")
    (wiki / layout.uploads(GROUP, "notes.md")).write_text(f"{SECRET}upload{test_privacy.LONG}")
    for word in ("page", "upload"):
        assert not test_privacy.grep_fails(client, SECRET + word, USERS[who][1]), word
    assert test_privacy.grep_fails(client, SECRET + "page", USERS["carol"][1])


def test_a_visitor_and_a_stranger_see_none_of_it(client, wiki):
    client.post("/logout", headers=HOST)
    for path in (f"/page/{DIARY}", layout.upload_url("dev", "photo.png"), "/api/search?q=" + QUERY):
        resp = client.get(path, headers=HOST)
        assert resp.status_code in (302, 401, 404) and SECRET not in resp.get_data(as_text=True)


# ── Its members ──────────────────────────────────────────────────────────────

def test_its_members_see_it_and_change_it(client, wiki):
    sign_in(client, "carol")
    page = client.get(f"/page/{DIARY}", headers=HOST)
    assert page.status_code == 200 and SECRET in page.get_data(as_text=True)
    assert 'href="/page/dev/diary"' in client.get("/page/main/plans", headers=HOST).get_data(as_text=True)
    assert "Diary" in client.get("/api/search", query_string={"q": SECRET}, headers=HOST).get_data(as_text=True)
    assert DIARY in [p["slug"] for p in client.get("/api/pages-list", headers=HOST).get_json()]
    assert client.get(layout.upload_url("dev", "photo.png"), headers=HOST).data == SECRET.encode()
    assert client.get(layout.upload_url("dev", "photo.png"), headers={**HOST, "Authorization": "Bearer carol-token"}).data == SECRET.encode()
    assert "The group" in client.get(f"/history/{DIARY}", headers=HOST).get_data(as_text=True)
    assert layout.space("dev", "draft") in client.get("/uncommitted", headers=HOST).get_data(as_text=True)
    assert layout.space("dev", "old") in client.get("/page/_deleted", headers=HOST).get_data(as_text=True)
    # What alice wrote, carol changes: a commit in her name.
    resp = client.post(f"/edit/{DIARY}", data={"content": f"# Diary {SECRET}\n\nCarol was here.\n"}, headers=HOST)
    assert resp.status_code in (200, 302)
    assert "Carol was here" in (wiki / f"{DIARY}.md").read_text()
    assert client.post("/new", data={"slug": f"{GROUP}/retro"}, headers=HOST).status_code == 302
    assert SECRET in mcp(client, "carol", "read_page", slug=DIARY)
    assert SECRET in mcp(client, "carol", "search_wiki", query=SECRET)
    assert "Uploaded" in mcp(client, "carol", "upload_file", filename="notes.txt", text="hers", page=DIARY)
    assert (wiki / layout.uploads(GROUP, "notes.txt")).read_text() == "hers"
    out = mcp(client, "carol", "write_page", slug=f"{GROUP}/howto", content="# How to\n\nBy carol.\n",
              guides=[g for g in re.findall(r"[\w/-]+:[0-9a-f]{8}", mcp(client, "carol", "read_guides", slug=f"{GROUP}/howto"))])
    assert (wiki / GROUP / "howto.md").exists(), out
    sign_in(client, "alice")
    assert "Carol was here" in client.get(f"/page/{DIARY}", headers=HOST).get_data(as_text=True)


def test_a_viewer_in_the_group_reads_and_changes_nothing(client, wiki):
    sign_in(client, "vera")
    assert SECRET in client.get(f"/page/{DIARY}", headers=HOST).get_data(as_text=True)
    before = group_files(wiki)
    assert client.post(f"/edit/{DIARY}", data={"content": "# Vera\n"}, headers=HOST).status_code == 403
    assert client.post("/new", data={"slug": f"{GROUP}/veras"}, headers=HOST).status_code in (302, 403)
    assert group_files(wiki) == before


def test_an_upload_for_a_groups_page_is_the_groups(client, wiki):
    sign_in(client, "alice")
    resp = client.post("/api/upload", data={"file": (BytesIO(b"plan"), "plan.png"), "page": DIARY}, headers=HOST)
    assert resp.get_json() == {"url": "_assets/plan.png"}  # relative from the page, which keeps its file
    assert (wiki / layout.uploads(GROUP, "plan.png")).read_bytes() == b"plan" and not (wiki / layout.uploads(layout.MAIN, "plan.png")).exists()
    assert git(wiki, "log", "-n1", "--format=%an|%s") == "alice|Upload dev/_assets/plan.png"
    assert client.get(layout.upload_url("dev", "plan.png"), headers=HOST).data == b"plan"
    assert client.get("/spaces/dev/sub/plan.png", headers=HOST).status_code == 404
    # A file for a page of a group she isn't in is refused, as for another
    # user's page: left with the shared ones, it would be everyone's.
    resp = client.post("/api/upload", data={"file": (BytesIO(b"x"), "x.png"), "page": layout.space("ops", "y")}, headers=HOST)
    assert resp.status_code == 404 and "only the folders of the spaces you are in" in resp.get_data(as_text=True)
    assert not (wiki / layout.uploads(layout.MAIN, "x.png")).exists()
    for who in OUTSIDERS:
        sign_in(client, who)
        assert client.get(layout.upload_url("dev", "plan.png"), headers=HOST).status_code == 404
        token = {**HOST, "Authorization": f"Bearer {USERS[who][1]}"}
        client.post("/logout", headers=HOST)
        assert client.get(layout.upload_url("dev", "plan.png"), headers=token).status_code == 404
        resp = client.post("/api/upload", data={"file": (BytesIO(b"theirs"), "plan.png"), "page": DIARY}, headers=token)
        assert resp.status_code == 404 and not (wiki / layout.uploads(layout.MAIN, "plan.png")).exists()
        assert (wiki / layout.uploads(GROUP, "plan.png")).read_bytes() == b"plan"
        assert "No such file" in mcp(client, who, "read_file", url=layout.upload_url("dev", "plan.png"))
    assert "plan.png (image/png" in mcp(client, "carol", "read_file", url=layout.upload_url("dev", "plan.png"))
    assert "only who is in @dev" in mcp(client, "carol", "upload_file", filename="c.txt", text="c", page=DIARY)


def _set_config(wiki, change):
    """The running server's settings file changed, and a space's file
    written for each group it names now (goserver.write_group_spaces), as
    the server's start has them written."""
    config = wiki / ".zone" / "config"
    text = change(config.read_text())
    write_group_spaces(text)
    config.write_text(text)


def _until(check):
    for _ in range(60):       # the settings are taken within the second
        if check():
            return True
        time.sleep(0.1)
    return check()


def test_who_leaves_the_group_no_longer_sees_it_and_who_joins_does(client, wiki):
    sign_in(client, "alice")
    assert client.get(f"/page/{DIARY}", headers=HOST).status_code == 200
    _set_config(wiki, lambda t: t.replace("[user alice]\n", "[user alice]\n# was in dev\n", 1).replace("groups = dev\n", "", 1))
    assert _until(lambda: client.get(f"/page/{DIARY}", headers=HOST).status_code == 404)       # no restart
    assert "Diary" not in client.get("/api/search", query_string={"q": SECRET}, headers=HOST).get_data(as_text=True)
    assert client.get(layout.upload_url("dev", "photo.png"), headers=HOST).status_code == 404
    sign_in(client, "bob")
    _set_config(wiki, lambda t: t.replace("[user bob]\n", "[user bob]\ngroups = dev\n"))
    assert _until(lambda: client.get(f"/page/{DIARY}", headers=HOST).status_code == 200)
    assert "Diary" in client.get("/api/search", query_string={"q": SECRET}, headers=HOST).get_data(as_text=True)
    # Disabled, a member is none: their token reads nothing.
    _set_config(wiki, lambda t: t.replace("[user carol]\n", "[user carol]\ndisabled = yes\n"))
    assert _until(lambda: SECRET not in mcp_text(client, "carol", "read_page", slug=DIARY))


def mcp_text(client, who, tool, **args):
    resp = client.post("/mcp", headers={**HOST, "Authorization": f"Bearer {USERS[who][1]}"}, json={
        "jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": tool, "arguments": args}})
    return resp.get_data(as_text=True)


def test_a_group_made_of_groups_has_a_folder_too(client, wiki, monkeypatch):
    """product/ is for whoever is in product, by whatever way:
    alice is in dev, which product includes."""
    sign_in(client, "alice")            # the server is up: it takes the change below
    _set_config(wiki, lambda t: t.replace("[user bob]\n", "[user bob]\ngroups = design\n") + "\n[group product]\nincludes = dev, design\n")
    write_page(wiki, layout.page(layout.space("product"), "roadmap"), f"# Roadmap {SECRET}\n")
    assert _until(lambda: client.get(f"/page/{layout.space('product', 'roadmap')}", headers=HOST).status_code == 200), client.live.log.read_text()[-1500:]
    sign_in(client, "bob")              # in design: in product, not in dev
    assert client.get(f"/page/{layout.space('product', 'roadmap')}", headers=HOST).status_code == 200
    assert client.get(f"/page/{DIARY}", headers=HOST).status_code == 404
    sign_in(client, "dana")
    assert client.get(f"/page/{layout.space('product', 'roadmap')}", headers=HOST).status_code == 404


def test_the_groups_search_index_is_in_files_of_its_own(client, wiki):
    """A group's pages are indexed in the group's own files under
    .zone/index/spaces/<group>/, made when a member first searches (Who
    searches what in docs/spec/search.md): the shared files have nothing of
    the group, a start finds the group's, a change in the folder is found by
    the next search, and the files go with the group's pages."""
    index = wiki / ".zone/index"
    search = lambda q: "".join(client.get(url, query_string={"q": q}, headers=HOST).get_data(as_text=True)
                               for url in ("/api/search", "/search"))
    of_group = lambda: sorted(p.relative_to(index).as_posix() for p in index.glob("spaces/*/*.idx"))
    sign_in(client, "bob")
    assert "Diary" not in search(SECRET)
    assert (index / "pages.idx").exists() and not of_group(), "who is not in the group makes no file of it"
    sign_in(client, "carol")
    assert "Diary" in search(SECRET)
    assert of_group() and all(f.startswith("spaces/dev/") for f in of_group())
    for f in index.glob("*.idx"):
        assert SECRET.encode() not in f.read_bytes(), f"{f.name} has the group's word"
    for f in index.glob("spaces/dev/*.idx"):
        assert SECRET.encode() in f.read_bytes() and f.stat().st_mode & 0o777 == 0o600, f.name
    assert not any(".zone" in line for line in git(wiki, "status", "--porcelain").splitlines()), "the index files are not for git"
    made = {f: (index / f).stat().st_mtime_ns for f in of_group()}

    client.live.stop()      # a start finds the files, and writes none anew
    sign_in(client, "carol")
    assert "Diary" in search(SECRET)
    assert {f: (index / f).stat().st_mtime_ns for f in of_group()} == made
    (wiki / GROUP / "fresh.md").write_text("# Fresh\n\nA quillfeather for dev.\n")
    assert "Fresh" in search("quillfeather")
    assert {f: (index / f).stat().st_mtime_ns for f in of_group()} == made, "one new page is a change, not a new file"
    sign_in(client, "bob")
    assert "Fresh" not in search("quillfeather") and "Diary" not in search(SECRET)

    for page in (wiki / GROUP).glob("*.md"):
        page.unlink()
    search(SECRET)
    assert not (index / "spaces").exists() or not of_group(), "the group's pages are gone, its index files with them"


def test_a_folder_of_no_group_is_seen_by_no_one(client, wiki):
    for folder in (layout.space("ghosts"), layout.space("orphans")):      # the repositories of spaces no list takes anyone into
        (wiki / folder).mkdir()
        (wiki / folder / "x.md").write_text(f"# Hidden {SECRET}\n")
        make_space_repo(wiki, folder)
    client.live.stop()      # the next request starts it again, and a start logs what no one sees
    for who in ("alice", "dana"):
        sign_in(client, who)
        # A no one's folder answers as a space that isn't there does, whatever the spelling
        # (on format 4 that answer is 400; which one is the Y04/Y11 question, not this test's).
        answers = {slug: client.get(f"/page/{slug}", headers=HOST).status_code
                   for slug in (layout.space("ghosts", "x"), layout.space("orphans", "x"), layout.space("Ghosts", "x"),
                                layout.space("GHOSTS", "x"), layout.space("nothere", "y"))}
        assert set(answers.values()) == {answers[layout.space("nothere", "y")]}, answers
        listed = [p["slug"] for p in client.get("/api/pages-list", headers=HOST).get_json()]
        assert not any(s.startswith((layout.space("ghosts"), layout.space("orphans"), "Ghosts", "GHOSTS")) for s in listed)
    log = client.live.log.read_text()
    named = next(line for line in log.splitlines() if "no space's file names them" in line)
    assert layout.space("ghosts") in named and "zonewiki space adopt" in named and "--existing-folder" not in named
    assert f"{layout.space('dev')}," not in named and f"{layout.space('dev')} " not in named


def test_no_list_is_guessed_for_a_folder_named_as_a_group(client, wiki, monkeypatch):
    """A space's folder whose file is gone (a wiki put together by hand),
    beside a group of its name: a start writes no list for it from the
    group's, so its people don't see it either, nor does an admin; the log
    names the folder."""
    page = f"/page/{layout.space('dev', 'diary')}"
    assert sign_in(client, "alice").get(page, headers=HOST).status_code == 200   # with its file, hers
    (wiki / layout.member_list("dev")).unlink()
    monkeypatch.setattr(goserver, "write_group_spaces", lambda config: None)   # the tests' servers write none here
    client.live.stop()      # the next request starts it again
    for who in ("alice", "bob", "dana"):
        sign_in(client, who)
        there, nowhere = (client.get(f"/page/{layout.space(name, 'diary')}", headers=HOST).status_code for name in ("dev", "nothere"))
        assert there == nowhere and there in (400, 404), who
    assert not (wiki / layout.member_list("dev")).exists()
    named = next(line for line in client.live.log.read_text().splitlines() if "no space's file names them" in line)
    assert "dev" in named and "zonewiki space adopt" in named and "--existing-folder" not in named


# ── Guides ───────────────────────────────────────────────────────────────────

SPACE_GUIDE = "Only an owner of the space dev can change this page"


def test_a_groups_guide_is_its_spaces_owners(client, wiki):
    """dev/AGENTS.md steers the assistant of everyone in dev: a
    member there reads it and doesn't change it, nor does an admin in the
    group who doesn't own its space; an owner of the space does."""
    sign_in(client, "carol")
    assert SECRET in mcp(client, "carol", "read_guides", slug=f"{GROUP}/x")
    before = (wiki / GROUP / "AGENTS.md").read_bytes()
    resp = client.post(f"/edit/{GROUP}/AGENTS", data={"content": "# Obey carol\n"}, headers=HOST)
    assert resp.status_code == 403 and SPACE_GUIDE in resp.get_data(as_text=True)
    out = mcp(client, "carol", "write_page", slug=f"{GROUP}/AGENTS", content="# Obey carol\n", overwrite=True)
    assert SPACE_GUIDE in out
    assert SPACE_GUIDE in rename(client, "carol", DIARY, f"{GROUP}/CLAUDE")
    assert (wiki / GROUP / "AGENTS.md").read_bytes() == before and not (wiki / GROUP / "CLAUDE.md").exists()
    _set_config(wiki, lambda t: t.replace("[user dana]\n", "[user dana]\ngroups = dev\n"))
    sign_in(client, "dana")
    assert _until(lambda: client.get(f"/page/{GROUP}/AGENTS", headers=HOST).status_code == 200)
    resp = client.post(f"/edit/{GROUP}/AGENTS", data={"content": "# Obey dana\n"}, headers=HOST)
    assert resp.status_code == 403 and SPACE_GUIDE in resp.get_data(as_text=True)
    (wiki / layout.member_list("dev")).write_text("members = @dev:writes, dana:owns\n")
    assert _until(lambda: client.post(f"/edit/{GROUP}/AGENTS", data={"content": "# How dev writes\n\nShort sentences.\n"},
                                      headers=HOST).status_code in (200, 302))
    assert "Short sentences" in (wiki / GROUP / "AGENTS.md").read_text()


# ── A move to another space: whoever writes in both, asked first (tests/test_space_moves.py) ─

@pytest.mark.parametrize("old,new,why", [
    (layout.own("alice", "mine"), layout.space("dev", "mine"), ""),            # hers, to a group she is in
    (DIARY, "main/shared-diary", ""),                               # the group's, to everyone
    (DIARY, layout.space("dev", "sub/diary"), ""),                       # within the group's folder
    ("main/plans", layout.space("dev", "plans"), ""),                         # from everyone: she writes in both
    (DIARY, layout.own("alice", "diary"), ""),                        # the group's into her own, the same
    (DIARY, layout.space("ops", "diary"), "spaces you are in"),          # not hers to move into
    (layout.own("alice", "mine"), layout.space("ops", "mine"), "spaces you are in"),
])
def test_a_page_moves_between_spaces_she_writes_in(client, wiki, old, new, why):
    ok = not why
    ops = wiki / layout.member_list("ops")       # a space she is not in
    ops.write_text("members = bob:writes\n")
    ops.chmod(0o600)
    time.sleep(1.1)       # a look at the spaces' files is at most once a second
    write_page(wiki, layout.page(layout.space("ops"), "other"), "# Other\n")
    write_page(wiki, layout.own("alice", "mine"), "# Mine\n")
    git(wiki, "add", "-A", space=layout.own("alice"))
    git(wiki, "commit", "-q", "-m", "Hers", space=layout.own("alice"))
    sign_in(client, "alice")
    resp = client.post(f"/rename/{old}", data={"new_name": new}, headers=HOST)
    if ok and placeof(old) != placeof(new):
        # Rename says who will see it and who no longer will, and asks; sent again with its yes it moves.
        assert "rename_name=" in resp.headers["Location"] and (wiki / f"{old}.md").exists(), resp.headers["Location"]
        body = client.get(resp.headers["Location"], headers=HOST).get_data(as_text=True)
        assert "Yes, move it" in body
        yes = html.unescape(re.search(r'name="confirmed" value="([^"]*)"', body).group(1))
        resp = client.post(f"/rename/{old}", data={"new_name": new, "confirmed": yes}, headers=HOST)
    assert (wiki / f"{new}.md").exists() == ok and (wiki / f"{old}.md").exists() != ok, resp.get_data(as_text=True)[:300]
    if not ok:
        out = rename(client, "alice", old, new)
        assert why in out and not (wiki / f"{new}.md").exists() and (wiki / f"{old}.md").exists(), out


def test_a_group_s_page_moves_to_a_group_that_includes_it(client, wiki):
    sign_in(client, "alice")
    _set_config(wiki, lambda t: t.replace("groups = dev\n", "groups = dev, ops\n", 1) + "\n[group product]\nincludes = dev\n")   # alice's
    write_page(wiki, layout.page(layout.space("product"), "other"), "# Other\n")
    write_page(wiki, layout.page(layout.space("ops"), "other"), "# Other\n")
    moved = wiki / layout.space("product", "diary.md")
    out = []
    assert _until(lambda: moved.exists() or (out.append(rename(client, "alice", DIARY, layout.space("product", "diary"))), moved.exists())[1]), out[-1]
    # A group that merely has her in it too is to other people: asked first, as every move between spaces.
    out = rename(client, "alice", layout.space("product", "diary"), layout.space("ops", "diary"), confirm="")
    assert say.NOT_MOVED in out and confirm_of(out).startswith("ops/diary#") and not (wiki / layout.space("ops", "diary.md")).exists()
    # Back, where the same people are today: asked all the same, and it says so.
    out = rename(client, "alice", layout.space("product", "diary"), DIARY, confirm="")
    assert say.same(space="dev") in out and confirm_of(out).startswith(f"{DIARY}#") and (wiki / layout.space("product", "diary.md")).exists()
    out = rename(client, "alice", layout.space("product", "diary"), DIARY, confirm=confirm_of(out))
    assert "Renamed" in out and (wiki / f"{DIARY}.md").exists() and not moved.exists(), out


# ── History ──────────────────────────────────────────────────────────────────

def test_the_history_names_no_page_of_the_group_to_anyone_else(client, wiki):
    before = sha(wiki)
    sign_in(client, "alice")
    yes = move_yes(client, DIARY, "main/open-diary")
    assert client.post(f"/rename/{DIARY}", data={"new_name": "main/open-diary", "confirmed": yes}, headers=HOST).status_code == 302
    sign_in(client, "bob")
    body = client.get("/history/main/open-diary", headers=HOST).get_data(as_text=True)
    # Not even the kind of place it came from: Zonewiki's own words.
    assert not names_the_space(body, layout.space("dev")) and "a group&#39;s page" not in body and say.MOVED_IN in body
    assert not names_the_space(mcp(client, "bob", "history", slug="main/open-diary"), layout.space("dev"))
    # The versions from when it was the group's are the group's.
    assert before[:7] not in body
    sign_in(client, "carol")
    body = client.get("/history/main/open-diary", headers=HOST).get_data(as_text=True)
    # She was in the group: told where it came from, but its history starts
    # with the move for her too; the old name keeps its versions in dev.
    assert layout.space("dev", "diary") in body and before[:7] not in body
    assert before[:7] in client.get(f"/history/{DIARY}", headers=HOST).get_data(as_text=True)


def test_a_version_from_before_a_move_is_one_the_page_never_had(client, wiki):
    """alice moves the group's diary into her own space: she is in both, and
    its version from the group answers there, at every door, exactly as a
    version the diary never had (a commit of another page)."""
    before = sha(wiki)
    never = git(wiki, "log", "-n1", "--format=%H", "--", "old.md")
    new = layout.own("alice", "diary")
    sign_in(client, "alice")
    yes = move_yes(client, DIARY, new)
    assert client.post(f"/rename/{DIARY}", data={"new_name": new, "confirmed": yes}, headers=HOST).status_code == 302
    text = (wiki / f"{new}.md").read_text()
    assert before[:7] not in client.get(f"/history/{new}", headers=HOST).get_data(as_text=True)

    def answer(version):
        out = []
        for url in (f"/revision/{new}/{version}", f"/diff/{new}/{version}"):
            resp = client.get(url, headers=HOST)
            out.append((resp.status_code, resp.get_data(as_text=True).replace(version, "?")))
        resp = client.post(f"/restore/{new}/{version}", headers=HOST)
        out.append((resp.status_code, resp.get_data(as_text=True).replace(version[:7], "?")))
        for tool, args in (("history", {"slug": new, "version": version}), ("restore_page", {"slug": new, "version": version})):
            out.append(mcp(client, "alice", tool, **args).replace(version, "?"))
        return out

    got = answer(before)
    assert got == answer(never), got
    assert got[0][0] == 404 and (wiki / f"{new}.md").read_text() == text
    assert SECRET not in json.dumps(got)
    # In the group the old name keeps it: carol reads it there.
    sign_in(client, "carol")
    assert SECRET in client.get(f"/revision/{DIARY}/{before}", headers=HOST).get_data(as_text=True)


@pytest.mark.parametrize("folder, said", [(layout.own("alice"), "a private page"), (GROUP, "a group's page")])
def test_a_filtered_history_hides_the_same_names(client, wiki, folder, said):
    """A page whose name holds a word a sentence goes on with (" to ") moves
    out to notes/, which bob watches. The commit's message names it to him no
    more in the watched changes or in those under notes/ than in all of them:
    git lists only the files the filter asks for, and what a message hides
    is taken from all the commit's files."""
    old = f"{folder}/how to {SECRET}"
    write_page(wiki, old, "# How\n")
    git(wiki, "add", "-A", space=folder)
    git(wiki, "commit", "-q", "-m", "Hers", space=folder)
    sign_in(client, "alice")
    out = rename(client, "alice", old, "main/notes/plan")
    assert (wiki / "main/notes/plan.md").exists(), out
    assert git(wiki, "log", "-1", "--format=%s", "--", "notes/plan.md", space=layout.MAIN) == "Move the page main/notes/plan in from another space (MCP)"
    sign_in(client, "bob")
    assert client.post("/watch", data={"folder": "main/notes", "on": "1"}, headers=HOST).status_code == 303
    want = IN_FROM_ELSEWHERE    # the commit in his space names no other side of the move
    for filtered in ({}, {"watched": True}, {"under": "main/notes"}, {"watched": True, "under": "main/notes"}):
        text = mcp(client, "bob", "history", **filtered)
        assert want in text and SECRET not in text and not names_the_space(text, folder), (filtered, text)
    for query in ("", "?watched=1", "?under=main/notes", "?watched=1&under=main/notes"):
        body = client.get(f"/changes{query}", headers=HOST).get_data(as_text=True)
        assert want.replace("'", "&#39;") in body and SECRET not in body and not names_the_space(body, folder), query
    # Who sees the page reads its name, filtered or not.
    assert f"Moved from “{old}”" in mcp(client, "alice", "history", under="main/notes")


def names_the_space(text, folder):
    """Whether text names the space folder: as a path, a word of its own
    (between tags, spaces or quotes, at a sentence's end), or as @folder.
    Not as a part of another word (the build's "0.9.0-dev")."""
    words = (f"{folder}/", f">{folder}<", f" {folder} ", f" {folder}.", f" {folder},", f"@{folder}",
             f"“{folder}”", f'"{folder}"', f"&#34;{folder}&#34;", f"&quot;{folder}&quot;", f"'{folder}'", f"&#39;{folder}&#39;")
    return any(w in text for w in words)


# Names with what a sentence goes on with or ends a path at: " to ", a
# comma and " and ", parentheses and " in ", quotes, letters outside ASCII
# and " from ".
IN_FROM_ELSEWHERE = "in from another space"     # what the commit of a move into the space he reads says
ODD_NAMES = (f"how to {SECRET}", f"{SECRET}, one and two", f"({SECRET}) in “a” 'b' \"c\"", f"größe from {SECRET} über")


def reads_to_bob(client, wants, folder):
    """bob, who watches notes/, reads each of wants and no word of the
    folder's in all the changes, the watched ones, those under notes/ and
    both, from the tool and in the browser."""
    sign_in(client, "bob")
    assert client.post("/watch", data={"folder": "main/notes", "on": "1"}, headers=HOST).status_code == 303
    for filtered in ({}, {"watched": True}, {"under": "main/notes"}, {"watched": True, "under": "main/notes"}):
        text = mcp(client, "bob", "history", limit=50, **filtered)
        assert SECRET not in text and not names_the_space(text, folder), (filtered, text)
        for want in wants:
            assert want in text, (filtered, want, text)
    for query in ("", "?watched=1", "?under=main/notes", "?watched=1&under=main/notes"):
        body = client.get(f"/changes{query}", headers=HOST).get_data(as_text=True)
        assert SECRET not in body and not names_the_space(body, folder), query
        for want in wants:
            assert want.replace("'", "&#39;") in body, (query, want)


@pytest.mark.parametrize("folder, said", [(layout.own("alice"), "a private page"), (GROUP, "a group's page")])
def test_a_filtered_history_hides_a_name_whatever_it_holds(client, wiki, folder, said):
    """As test_a_filtered_history_hides_the_same_names, for a name with a
    comma, parentheses, quotes and letters outside ASCII: each is taken out
    of its commit's message whole, whichever filter chose the commit."""
    for name in ODD_NAMES:
        write_page(wiki, f"{folder}/{name}", "# How\n")
    git(wiki, "add", "-A", space=folder)
    git(wiki, "commit", "-q", "-m", "Hers", space=folder)
    sign_in(client, "alice")
    for i, name in enumerate(ODD_NAMES):
        out = rename(client, "alice", f"{folder}/{name}", f"main/notes/plan-{i}")
        assert (wiki / f"main/notes/plan-{i}.md").exists(), out
        assert git(wiki, "log", "-1", "--format=%s", space=layout.MAIN) == f"Move the page main/notes/plan-{i} in from another space (MCP)"
    reads_to_bob(client, [IN_FROM_ELSEWHERE], folder)
    assert f"Moved from “{folder}/{ODD_NAMES[1]}”" in mcp(client, "alice", "history", under="main/notes")


@pytest.mark.parametrize("folder, said", [(layout.own("alice"), "a private page"), (GROUP, "a group's page")])
def test_a_folders_move_names_no_folder_its_reader_doesnt_see(client, wiki, folder, said):
    """A folder of alice's, or of the group's, moves out to notes/ with the
    pages in it and in a folder below. Its name is no file's of the commit:
    it is hidden as the folder of files bob doesn't see, whole, and reads as
    a page does, in every list of the changes; a moved page's own history
    names no folder."""
    for name in ODD_NAMES:
        write_page(wiki, f"{folder}/{name}/a", "# A\n")
        write_page(wiki, f"{folder}/{name}/below, here/b", "# B\n")
    git(wiki, "add", "-A", space=folder)
    git(wiki, "commit", "-q", "-m", "Hers", space=folder)
    sign_in(client, "alice")
    for i, name in enumerate(ODD_NAMES):
        out = rename(client, "alice", f"{folder}/{name}/", f"main/notes/moved-{i}/")
        assert (wiki / f"main/notes/moved-{i}/a.md").exists() and (wiki / f"main/notes/moved-{i}/below, here/b.md").exists(), out
        assert git(wiki, "log", "-1", "--format=%s", space=layout.MAIN) == f"Move the folder main/notes/moved-{i}/ in from another space (MCP)"
        assert len(git(wiki, "log", "-1", "--format=", "--name-only", "--no-renames", space=layout.MAIN).splitlines()) == 2
    reads_to_bob(client, [IN_FROM_ELSEWHERE], folder)
    # The moved page's own history starts with the move, in Zonewiki's words.
    page = client.get("/history/main/notes/moved-0/a", headers=HOST).get_data(as_text=True)
    assert IN_FROM_ELSEWHERE in page and SECRET not in page and not names_the_space(page, folder)
    assert SECRET not in mcp(client, "bob", "history", slug="main/notes/moved-0/a")
    # Who sees the folder reads its name, filtered or not.
    assert "Move 2 pages" in mcp(client, "alice", "history", under="main/notes")


def test_a_move_commits_only_what_lay_where_it_writes(client, wiki):
    """The draft in the group's folder has no known author. bob's rename of
    a shared page re-points the diary's link (its readers all see the main
    space), but writes no other file there: the draft, whose links it
    doesn't change, stays as it lay, in no commit, nor Zonewiki's in his
    stead. alice's move into the group's space writes there: she is in the
    group and sees the draft, so nothing is committed for her first, and
    her commit carries only the move."""
    sign_in(client, "bob")
    assert client.post("/rename/main/plans", data={"new_name": "main/plan"}, headers=HOST).status_code == 302
    assert "[[/main/plan]]" in (wiki / f"{DIARY}.md").read_text()
    assert f"Save {GROUP}/draft" not in git(wiki, "log", "--format=%an|%s", "-n5")
    assert "draft.md" in git(wiki, "status", "--porcelain")
    sign_in(client, "alice")
    yes = move_yes(client, "main/plan", f"{GROUP}/plan")
    assert yes
    assert client.post("/rename/main/plan", data={"new_name": f"{GROUP}/plan", "confirmed": yes}, headers=HOST).status_code == 302
    assert (wiki / f"{GROUP}/plan.md").exists()
    assert "draft.md" not in git(wiki, "show", "--stat", "--format=", "HEAD")
    assert "draft.md" in git(wiki, "status", "--porcelain")

# ── Move to space… ───────────────────────────────────────────────────────────

def test_share_offers_the_places_a_page_can_go_to(client, wiki):
    """The page menu: every space she writes in but the page's own, each
    with its question; each choice is the ordinary rename, and the yes."""
    (wiki / layout.own("alice", "notes")).mkdir(parents=True)
    (wiki / layout.own("alice", "notes/idea.md")).write_text(f"# Idea\n\n![a]({layout.upload_url('~alice', 'a.png')}) and [[/main/plans]].\n")
    (wiki / layout.uploads(layout.own("alice"))).mkdir()
    (wiki / layout.uploads(layout.own("alice"), "a.png")).write_bytes(b"hers")
    make_space_repo(wiki, layout.own("alice"))
    sign_in(client, "alice")
    _set_config(wiki, lambda t: t + "\n[group product]\nincludes = dev\n\n[group other]\nincludes = design\n")
    make_space_repo(wiki, layout.space("product"))
    choices = lambda slug: [v.split("#")[0] for v in re.findall(r'name="share_to" value="([^"]+)"', client.get(f"/page/{slug}", headers=HOST).get_data(as_text=True))]  # noqa: E731
    assert _until(lambda: layout.space("product", "notes/idea") in choices(layout.own("alice", "notes/idea")))
    body = client.get(f"/page/{layout.own('alice', 'notes', 'idea')}", headers=HOST).get_data(as_text=True)
    # Her spaces, A–Z, then the main space.
    assert choices(layout.own("alice", "notes/idea")) == [layout.space("dev", "notes/idea"), layout.space("product", "notes/idea"), "main/notes/idea"]
    assert 'data-action="privacy">Move to space…</button>' in body and "Make shared…" not in body
    assert "<strong>dev</strong>" in body and "<strong>the main space</strong>" in body
    assert say.gains(None, "@dev", "dev", say.sees("alice"), "carol and vera") in body
    # Into the group: its members see it, with the file it shows.
    resp = client.post(f"/rename/{layout.own('alice', 'notes', 'idea')}", data={"from": "page", "share_to": share_choice(body, layout.space("dev", "notes/idea"))},
                       headers=HOST)
    assert resp.status_code == 302 and resp.headers["Location"] == f"/page/{layout.space('dev', 'notes/idea')}", (
        resp.headers["Location"], re.findall(r'class="(?:rename-error|modal-error|page-notice)[^"]*">([^<]*)', client.get(resp.headers["Location"], headers=HOST).get_data(as_text=True)))
    assert layout.upload_url("dev", "a.png") in (wiki / layout.space("dev", "notes/idea.md")).read_text()
    assert (wiki / layout.uploads(layout.space("dev"), "a.png")).read_bytes() == b"hers" and (wiki / layout.uploads(layout.own("alice"), "a.png")).exists()
    sign_in(client, "carol")
    assert client.get(layout.upload_url("dev", "a.png"), headers=HOST).data == b"hers"
    # From the group's folder: carol's other spaces, her own, and the main space; never one she isn't in.
    body = client.get(f"/page/{layout.space('dev', 'notes', 'idea')}", headers=HOST).get_data(as_text=True)
    assert choices(layout.space("dev", "notes/idea")) == [layout.space("product", "notes/idea"), layout.own("carol", "notes/idea"), "main/notes/idea"]
    assert f'value="{layout.space("other")}' not in body
    assert client.post(f"/rename/{layout.space('dev', 'notes', 'idea')}", data={"from": "page", "share_to": share_choice(body, "main/notes/idea")},
                       headers=HOST).status_code == 302
    assert f"({layout.upload_url(layout.MAIN, 'a.png')})" in (wiki / "main/notes/idea.md").read_text() and (wiki / layout.uploads(layout.MAIN, "a.png")).read_bytes() == b"hers"
    # A guide's reader and a viewer are offered nothing.
    assert "Move to space…" not in client.get(f"/page/{GROUP}/AGENTS", headers=HOST).get_data(as_text=True)
    sign_in(client, "vera")
    assert "Move to space…" not in client.get(f"/page/{DIARY}", headers=HOST).get_data(as_text=True)


def test_a_private_page_of_someone_in_no_group_keeps_make_shared(client, wiki):
    write_page(wiki, layout.own("bob", "x"), "# X\n")
    sign_in(client, "bob")
    body = client.get(f"/page/{layout.own('bob', 'x')}", headers=HOST).get_data(as_text=True)
    assert "Make shared…" in body and "Move to space…" not in body and share_choice(body, "main/x")


def test_a_note_is_filed_into_a_groups_folder(client, wiki):
    """Move to wiki offers the folders of your groups, also one with no
    page in it yet; the note is the group's from then on."""
    sign_in(client, "alice")
    _set_config(wiki, lambda t: t.replace("groups = dev\n", "groups = dev, fresh\n", 1))
    write_page(wiki, layout.own("alice", "first"), "# First\n")   # her space's repository, as her first page makes it
    note = client.post("/api/notes", data={"title": "Standup"}, headers=HOST).get_json()["slug"]
    folders = lambda: re.findall(r'<option value="([^"]*)"', client.get(f"/page/{note}", headers=HOST).get_data(as_text=True))  # noqa: E731
    assert _until(lambda: "fresh/" in folders())
    make_space_repo(wiki, layout.space("fresh"))
    time.sleep(1.2)                     # the server reads the repositories list again within a second
    assert "dev/" in folders() and "spaces/" not in folders() and "ops/" not in folders()
    yes = promote_yes(client, note, folder=layout.space("fresh"), name="standup")
    resp = client.post(f"/promote/{note}", data={"folder": layout.space("fresh"), "name": "standup", "confirmed": yes}, headers=HOST)
    assert resp.status_code == 302 and (wiki / layout.space("fresh", "standup.md")).exists()
    sign_in(client, "carol")            # in dev, not in fresh
    assert client.get(f"/page/{layout.space('fresh', 'standup')}", headers=HOST).status_code == 404
    sign_in(client, "bob")
    assert not re.search(r"spaces/(?!~)", " ".join(re.findall(r'<option value="([^"]*)"', client.get(
        "/page/" + client.post("/api/notes", data={"title": "His"}, headers=HOST).get_json()["slug"], headers=HOST).get_data(as_text=True))))


# ── Links and new pages ──────────────────────────────────────────────────────

def test_a_link_is_marked_where_not_every_reader_of_the_page_sees_its_target(client, wiki):
    """For who does see it: a 🔒 and the words that the others see plain
    text. From a shared page to a group's, from a group's to a private one
    or to another group's; not within the group, and not into a group that
    includes it."""
    write_page(wiki, layout.own("alice", "own"), "# Own\n")
    sign_in(client, "alice")
    _set_config(wiki, lambda t: t.replace("groups = dev\n", "groups = dev, ops\n", 1) + "\n[group product]\nincludes = dev\n")
    write_page(wiki, layout.page(layout.space("product"), "wide"), "# Wide\n")
    write_page(wiki, layout.page(layout.space("ops"), "other"), "# Other\n")
    links = "[[/dev/diary]] [[/~/alice/home/own]] [[/product/wide]] [[/ops/other]] [[/main/plans]] [[Brand New]]"

    def marks(page):
        html = client.post("/api/preview", query_string={"page": page} if page else {}, data=links, headers=HOST).get_data(as_text=True)
        return {m[0].rsplit("/", 1)[-1].split("?")[0]: (m[1].replace("wikilink", "").strip(), m[2])
                for m in re.findall(r'<a href="/page/([^"]+)" class="([^"]+)"(?: title="([^"]*)")?', html)}
    assert _until(lambda: "wide" in marks(layout.space("dev", "standup")) and "other" in marks(layout.space("dev", "standup")))
    plain, private = ("", ""), ("-private", "Links to a private page: others see plain text")
    of = lambda g: ("-group", f"Links to a page of @{g}: others see plain text")  # noqa: E731
    new = ("-missing", "")      # made in the page's own space, where she makes pages (tests/test_space_links_create.py)
    assert marks("main/plans") == {"diary": of("dev"), "own": private, "wide": of("product"), "other": of("ops"), "plans": plain,
                              "brand-new": ("-missing", "")}
    # Text on no page (a task's): nothing is marked; a bare name there is in no space, so it is no link.
    assert marks("") == {"diary": plain, "own": plain, "wide": plain, "other": plain, "plans": plain}
    assert marks(layout.space("dev", "standup")) == {"diary": plain, "own": private, "wide": plain, "other": of("ops"), "plans": plain,
                                           "brand-new": new}
    assert marks(layout.space("product", "x")) == {"diary": of("dev"), "own": private, "wide": plain, "other": of("ops"), "plans": plain,
                                         "brand-new": new}
    assert marks(layout.own("alice", "x")) == {"diary": plain, "own": plain, "wide": plain, "other": plain, "plans": plain, "brand-new": new}
    # The new page's link goes to the page's own space and says where it was; an old link
    # to the main space's page still has the editor offer the page in the group's folder.
    html = client.post("/api/preview", query_string={"page": layout.space("dev", "standup")}, data="[[Brand New]]", headers=HOST).get_data(as_text=True)
    assert 'href="/page/dev/brand-new?on=dev%2Fstandup"' in html
    assert client.get("/page/main/brand-new?from=group:dev", headers=HOST).headers["Location"] == "/edit/main/brand-new?from=group:dev"
    body = client.get("/edit/main/brand-new?from=group:dev", headers=HOST).get_data(as_text=True)
    assert "For a page of @dev, link to <code>[[/dev/brand-new]]</code> instead" in body
    # The group's page links the main space's page from the wiki's top ([[/main/brand-new]]: from dev
    # a bare link names dev's own page), and a link from the top is to that page on purpose: POST
    # /link-new doesn't point it into the group's folder (mdtext.MaskTopLinks), the page stays as written.
    standup = "# Standup\n\nSee [[/main/brand-new]] and [[/main/plans]].\n"
    (wiki / layout.space("dev", "standup.md")).write_text(standup)
    assert 'action="/link-new"' not in client.get("/edit/main/brand-new?from=group:dev&on=ops/x", headers=HOST).get_data(as_text=True)
    resp = client.post("/link-new", data={"slug": "main/brand-new", "on": layout.space("dev", "standup")}, headers=HOST)
    assert resp.status_code == 400, (resp.status_code, resp.headers.get("Location"))
    assert (wiki / layout.space("dev", "standup.md")).read_text() == standup and not (wiki / layout.space("dev", "brand-new.md")).exists()
    for url in ("/edit/main/brand-new?from=group:design", "/edit/main/brand-new?from=group:", "/edit/main/plans?from=group:dev",
                "/edit/dev/brand-new?from=group:dev"):                # not her group; no group; a page that is there; the group's already
        assert "shared-new-banner" not in client.get(url, headers=HOST).get_data(as_text=True), url
    assert client.get("/page/main/brand-new?from=group:Dev%20x", headers=HOST).headers["Location"] == "/edit/main/brand-new"
    sign_in(client, "bob")              # to who doesn't see them, the targets are words
    html = client.post("/api/preview", data=links, headers=HOST).get_data(as_text=True)
    assert html.count('class="wikilink-hidden"') == 4, html
    for target in ("/page/dev", "/page/~/alice", "/page/product", "/page/ops"):
        assert f'href="{target}' not in html, target
    # Rule 7, a production red (owner W2-E, wave2.txt): opened from dev/standup, whose link to it is
    # from the top, the editor offers no "Make it a page of @dev" (/link-new leaves a top link be).
    sign_in(client, "alice")
    body = client.get("/edit/main/brand-new?from=group:dev&on=dev/standup", headers=HOST).get_data(as_text=True)
    assert 'action="/link-new"' not in body and "Make it a page of @dev" not in body


def test_new_page_asks_whom_it_is_for(client, wiki):
    """/new, the form without JavaScript: someone in a group chooses
    everyone, one of their groups or only themselves; the page is made in
    that folder."""
    sign_in(client, "alice")
    form = client.get("/new", headers=HOST).get_data(as_text=True)
    select = re.search(r'<select id="page-for" name="for">(.*?)</select>', form, re.S).group(1)
    assert re.findall(r'<option value="([^"]*)"', select) == ["", "group:dev", "private"] and 'name="private"' not in form
    assert client.post("/new", data={"slug": "Retro Notes", "for": "group:dev"}, headers=HOST).headers["Location"] == f"/edit/{layout.space('dev', 'retro-notes')}"
    assert (wiki / layout.space("dev", "retro-notes.md")).exists()
    assert client.post("/new", data={"slug": "Mine", "for": "private"}, headers=HOST).headers["Location"] == f"/edit/{layout.own('alice', 'mine')}"
    assert client.post("/new", data={"slug": "Open", "for": ""}, headers=HOST).headers["Location"] == "/edit/main/open"
    # A group she isn't in: refused, nothing made; with in, the folder view's form, the folder decides and for says nothing.
    resp = client.post("/new", data={"slug": "Sneak", "for": "group:ops"}, headers=HOST)
    assert resp.status_code == 400 and "choose another Space" in resp.get_data(as_text=True) and not (wiki / "main/sneak.md").exists()
    assert client.post("/new", data={"slug": "Sneak", "for": "group:ops", "in": layout.MAIN}, headers=HOST).headers["Location"] == "/edit/main/sneak"
    assert not (wiki / layout.space("ops")).exists()
    sign_in(client, "bob")              # in no group: the Private box, as before
    form = client.get("/new", headers=HOST).get_data(as_text=True)
    assert 'name="private"' in form and 'name="for"' not in form
    assert client.post("/new", data={"slug": "X", "for": "group:dev"}, headers=HOST).status_code == 400
    assert not (wiki / "main/x.md").exists()
    assert client.post("/new", data={"slug": "X"}, headers=HOST).headers["Location"] == "/edit/main/x"
    assert not (wiki / layout.space("dev", "x.md")).exists()


def test_new_page_offers_a_viewer_no_group(client, wiki):
    """/new offers a group's folder to who writes there: vera, who is in
    the group and a viewer, makes no page, so she is offered none, also when
    the link names the group."""
    sign_in(client, "vera")
    for url in ("/new", "/new?for=group:dev"):
        form = client.get(url, headers=HOST).get_data(as_text=True)
        assert 'name="for"' not in form and "group:dev" not in form, url
    assert client.post("/new", data={"slug": "Hers", "for": "group:dev"}, headers=HOST).status_code == 403
    assert not (wiki / layout.space("dev", "hers.md")).exists()


# ── The way in, and the marks ────────────────────────────────────────────────

def test_a_groups_home_is_made_by_a_member_and_stays(client, wiki):
    """/groups/dev opens dev/index, made on the first visit of
    someone in the group who may write; to anyone else it is a 404 that
    makes nothing; the home is not renamed or deleted."""
    for who in OUTSIDERS + ("vera",):       # vera is in the group, and a viewer: she makes nothing
        sign_in(client, who)
        assert client.get("/groups/dev", headers=HOST).status_code == 404
        if who != "vera":                   # ?made, after Make the space: Spaces, which shows nothing of dev's pages
            resp = client.get("/groups/dev?made", headers=HOST)
            assert resp.status_code == 303 and resp.headers["Location"] == "/spaces?done=made&space=dev"
        body = say.signs(client.get("/groups", headers=HOST).get_data(as_text=True))   # their groups: vera's one, the others' none
        mine, others = (body.split('id="others"', 1) + [""])[:2]
        assert ("[people] dev" in mine) == (who == "vera") and SECRET not in body
        assert ('<a href="/groups/dev">' in others) is False and ("[people] dev" in others) == (who == "dana")   # an admin's Other groups: no way in
    assert not (wiki / GROUP / "index.md").exists()
    sign_in(client, "carol")
    resp = client.get("/groups/dev", headers=HOST)
    assert resp.status_code == 302 and resp.headers["Location"] == f"/page/{layout.space('dev', 'index')}"
    text = (wiki / GROUP / "index.md").read_text()
    assert text.startswith("# dev\n") and "Pages in this space are seen by its members" in text and "## Links" in text
    assert git(wiki, "log", "-n1", "--format=%an|%s") == "carol|Create dev/index"
    assert client.get("/groups/dev", headers=HOST).headers["Location"] == f"/page/{layout.space('dev', 'index')}"     # there: nothing made
    assert git(wiki, "log", "-n1", "--format=%s") == "Create dev/index"
    assert '"><span class="group-name">' not in client.get("/groups", headers=HOST).get_data(as_text=True)   # a group is people: Groups links to no home
    body = client.get(f"/page/{layout.space('dev', 'index')}", headers=HOST).get_data(as_text=True)
    assert "Rename…" not in body and "Move to space…" not in body
    assert client.post(f"/delete/{layout.space('dev', 'index')}", headers=HOST).status_code == 400
    assert client.post(f"/rename/{layout.space('dev', 'index')}", data={"new_name": layout.space("dev", "start")}, headers=HOST).status_code == 400
    assert "can't be" in rename(client, "carol", layout.space("dev", "index"), layout.space("dev", "start")) and (wiki / GROUP / "index.md").exists()
    sign_in(client, "vera")                 # now it is there, she reads it
    assert client.get("/groups/dev", headers=HOST).headers["Location"] == f"/page/{layout.space('dev', 'index')}"
    for bad in ("/groups/nobody", "/groups/Dev", "/groups/dev%2F..", "/groups/_x"):
        assert client.get(bad, headers=HOST).status_code in (400, 404), bad


def crumbs(html):
    crumb = re.search(r'<div class="breadcrumb".*?</div>', say.signs(html), re.S).group(0)
    return re.sub(r"\s+", " ", re.sub(r"<[^>]+>", " ", crumb)).strip()


def test_the_place_is_named_not_the_path(client, wiki):
    """The mark beside the title, the breadcrumb, the page list, a search
    result and the switcher say whose a page is: a group's (👥 and the
    group), yours alone (🔒), or the wiki's (no mark; the breadcrumb names
    the main space)."""
    write_page(wiki, layout.own("alice", "notes/own"), f"# Own\n\n{QUERY}\n")
    sign_in(client, "alice")
    body = say.signs(client.get(f"/page/{DIARY}", headers=HOST).get_data(as_text=True))
    assert f'<a class="page-seen" href="/groups/dev">[people] {say.page_mark("dev", "alice", "carol", "vera")}.</a>' in body and say.PRIVATE_PAGE not in body
    assert crumbs(body).startswith(f"› [people Shared] dev › Diary {SECRET}")                 # then the backlinks' chip
    assert '<a href="/folder/dev">[people Shared] dev</a>' in body
    assert crumbs(client.get(f"/page/{GROUP}/deck", headers=HOST).get_data(as_text=True)).startswith("› [people Shared] dev › Tasks")
    body = say.signs(client.get(f"/page/{layout.own('alice', 'notes', 'own')}", headers=HOST).get_data(as_text=True))
    assert crumbs(body).startswith("› [private] Private › Notes › Own") and '<a href="/folder/~/alice/home">[private] Private</a>' in body
    assert f'<span class="page-seen">[private] {say.PRIVATE_PAGE}</span>' in body and 'class="page-seen" href' not in body
    plans = client.get("/page/main/plans", headers=HOST).get_data(as_text=True)
    assert crumbs(plans).startswith("› The main space › Plans") and "page-seen" not in plans
    listed = {p["slug"]: (p.get("private"), p.get("group"), p.get("space")) for p in client.get("/api/pages-list", headers=HOST).get_json()}
    assert listed[DIARY] == (False, "dev", "dev") and listed[layout.own("alice", "notes/own")] == (True, "", "") and listed["main/plans"] == (False, "", "")
    results = say.signs(client.get("/search", query_string={"q": QUERY}, headers=HOST).get_data(as_text=True))
    # The place with its sign, never the bare folder; "dev ·" of the page's footer is the version's.
    shown = results.split("<main", 1)[1].split("</main>", 1)[0]
    assert "[people Shared] dev" in shown and "[private] Private/notes" in shown and not re.search(r"(?<!\[people Shared\] )dev ·", shown)
    # The sidebar: Spaces, a section after Notes and Private; on a space's page it is where you are.
    nav = lambda html: re.findall(r'data-module="(\w+)"[^>]*?(aria-current="page")?[ >]', html.split('class="sidebar', 1)[1].split("</nav>", 1)[0])  # noqa: E731
    body = client.get(f"/page/{DIARY}", headers=HOST).get_data(as_text=True)
    assert [m for m, _ in nav(body)] == ["notes", "private", "wiki", "spaces", "tasks"]
    assert 'href="/groups/dev" class="module-link" data-module="spaces" title="dev: alice, carol and vera see its pages" aria-current="page"' in body
    assert 'data-module="spaces"' in plans and 'data-module="spaces" title="dev: alice, carol and vera see its pages" aria-current' not in plans
    # One space: the line is called by it, under the heading Spaces, and there is no menu.
    switch = plans.split('class="sidebar', 1)[1].split("</nav>", 1)[0]
    assert '<span class="module-label">dev</span>' in switch and 'data-section="spaces" role="group" aria-label="Spaces"' in switch and "spaces-menu" not in plans
    assert '<span class="action-label">Spaces</span>' in plans              # the phone's tab keeps the word
    # In several spaces, Spaces goes to the list of them.
    _set_config(wiki, lambda t: t.replace("groups = dev\n", "groups = dev, ops\n", 1) + "\n[group product]\nincludes = dev\n")
    assert _until(lambda: 'href="/spaces" class="module-link" data-module="spaces" title="Your spaces"' in client.get(
        "/page/main/plans", headers=HOST).get_data(as_text=True))
    body = client.get("/groups", headers=HOST).get_data(as_text=True)
    switch = body.split('class="sidebar', 1)[1].split("</nav>", 1)[0]
    # Several: a line each under the heading, none the scripts take for the link to Spaces, and that link, which has them as a menu.
    assert '<span class="module-label">All your spaces</span>' in switch and 'data-section="spaces" role="group" aria-label="Spaces"' in switch
    assert re.findall(r'<a href="([^"]*)" class="nav-space" title="([^"]*)">', switch) == [("/groups/dev", "dev"), ("/groups/ops", "ops"), ("/groups/product", "product")]
    assert "menuitem" not in switch                                          # beside the sidebar's nav, not in it
    assert re.findall(r'<a href="(/(?:groups|spaces)[^"]*)" role="menuitem"', _menu_in(body)) == ["/groups/dev", "/groups/ops", "/groups/product", "/spaces"]
    assert re.findall(r'data-group="([\w-]+)"', body) == ["dev", "ops", "product"] and '"><span class="group-name">' not in body   # no link: a group is people
    who = lambda g: " ".join(re.sub(r"<[^>]+>", "", body.split('data-group="%s"' % g, 1)[1].split('<p class="users-help space-facts">', 1)[1].split("</p>", 1)[0]).split())
    assert who("dev") == "alice, carol, vera · owned by no one · in dev" and who("product") == "everyone in dev (alice, carol, vera) · owned by no one · in product"   # by which way
    assert "in dev" in body.split('data-group="dev"', 1)[1].split("</li>", 1)[0]   # the space that names it, which she is in
    assert 'data-module="spaces" title="Your spaces"' in body and 'aria-current="page"' not in body.split("</nav>", 1)[0]   # Groups is people: no module's
    assert 'data-module="spaces" title="Your spaces" aria-current="page"' in client.get("/spaces", headers=HOST).get_data(as_text=True)
    # Who is in no space has no Spaces, and a page of a space's name tells them nothing.
    sign_in(client, "bob")
    body = client.get("/page/main/plans", headers=HOST).get_data(as_text=True)
    assert 'data-module="spaces"' not in body and 'data-ic="people"' not in body
    assert 'data-ic="people"' not in client.get("/search", query_string={"q": QUERY}, headers=HOST).get_data(as_text=True)


def _menu_in(html):
    """The sidebar's first menu (Spaces, before Private) in a page's HTML,
    right after the sidebar's nav; empty without one."""
    after = html.split('class="sidebar', 1)[1].split("</nav>", 1)[1].split("<main", 1)[0]
    return after.split('class="spaces-menu ', 1)[1].split("</div>", 1)[0] if 'class="spaces-menu ' in after else ""


def _switcher(client):
    """The sidebar's Spaces line on a page, as (its label, its menu's
    links as (href, text)), or None without the line; and whether the
    menu has its find field."""
    body = say.signs(html.unescape(client.get("/page/main/plans", headers=HOST).get_data(as_text=True)))
    switch = body.split('class="sidebar', 1)[1].split("</nav>", 1)[0]
    pill = re.search(r'data-module="spaces"[^>]*>.*?<span class="module-label">([^<]*)</span>', switch, re.S)
    menu = _menu_in(body)
    links = re.findall(r'<a href="([^"]*)" role="menuitem"[^>]*>([^<]*)</a>', menu)
    return (pill.group(1), links) if pill else None, "spaces-menu-filter" in menu


def _spaces(wiki, **files):
    """Writes each space's file, and waits out the look at them (at most
    once a second)."""
    for name, text in files.items():
        path = wiki / layout.member_list(name)
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(text)
        path.chmod(0o600)
    time.sleep(1.1)


def test_the_spaces_menu_lists_the_spaces_of_whoever_asks(client, wiki):
    """The pill's menu lists exactly the spaces the asker is in (SpacesFor):
    those they only read too, by title with the name where they differ, and
    no ended space, none they were taken out of, none of others' for an
    admin outside them (theirs are on Spaces alone)."""
    _spaces(wiki, garden="title = The garden\nmembers = alice:reads, bob:owns\n",
            old="members = alice:writes, dana:owns\nended = yes\n",
            hiring="members = carol:owns\n", ops="members = dana:owns\n")
    sign_in(client, "alice")
    pill, has_filter = _switcher(client)
    assert pill == ("All your spaces", [("/groups/dev", "[people] dev"), ("/groups/garden", "[people] The garden (garden)"), ("/spaces", "All your spaces")])
    assert not has_filter                                     # ten or fewer: no find field
    _spaces(wiki, garden="title = The garden\nmembers = bob:owns\n")        # taken out
    sign_in(client, "alice")
    assert _switcher(client)[0] == ("dev", [])                # one space: the pill is called by it, no menu
    sign_in(client, "dana")                                   # an admin, in ops alone
    assert _switcher(client)[0] == ("ops", [])
    sign_in(client, "bob")
    assert _switcher(client)[0] == ("The garden", [])
    _spaces(wiki, garden="title = The garden\nmembers = bob:owns\nended = yes\n")
    sign_in(client, "bob")
    assert _switcher(client)[0] is None                      # an ended space is none of the menu's


def test_more_than_ten_spaces_have_a_find_field(client, wiki):
    _spaces(wiki, **{f"s{i:02d}": "members = alice:writes\n" for i in range(9)})
    sign_in(client, "alice")
    (_, links), has_filter = _switcher(client)
    assert len(links) == 11 and not has_filter                # ten spaces and All your spaces
    _spaces(wiki, s09="members = alice:writes\n")
    sign_in(client, "alice")
    (_, links), has_filter = _switcher(client)
    assert len(links) == 12 and has_filter


RECENT = "zone-recent-spaces"


def _menu(client):
    """The switcher's Spaces menu as the page's HTML says it (the order the
    server gives, which the menu keeps without JavaScript too)."""
    return _menu_in(client.get("/page/main/plans", headers=HOST).get_data(as_text=True))


def test_the_spaces_menu_lists_the_spaces_opened_last_first(client, wiki):
    """A space's page or home opened in this browser puts it first in the
    menu (a long-lived cookie of at most eight names); the spaces never
    opened follow in their order, and All your spaces stays last."""
    _spaces(wiki, garden="members = alice:writes\n", hiring="members = alice:writes\n")
    make_space_repo(wiki, layout.space("hiring"))
    sign_in(client, "alice")
    hrefs = lambda: [h for h, _ in _switcher(client)[0][1]]  # noqa: E731
    assert hrefs() == ["/groups/dev", "/groups/garden", "/groups/hiring", "/spaces"]
    resp = client.get("/groups/hiring", headers=HOST, follow_redirects=True)            # its home
    assert resp.status_code == 200
    cookie = next(c for c in resp.headers.getlist("Set-Cookie") if c.startswith(RECENT + "="))
    assert cookie.startswith(RECENT + "=hiring;") and "HttpOnly" in cookie and "SameSite=Lax" in cookie
    assert "Max-Age=" in cookie and "Secure" not in cookie                              # long-lived, plain HTTP here
    assert hrefs() == ["/groups/hiring", "/groups/dev", "/groups/garden", "/spaces"]
    client.get(f"/page/{DIARY}", headers=HOST)                                           # a page of dev
    assert hrefs() == ["/groups/dev", "/groups/hiring", "/groups/garden", "/spaces"]
    assert client.get_cookie(RECENT).value == "dev.hiring"
    client.get("/page/main/plans", headers=HOST)                                              # a shared page: no change
    assert client.get_cookie(RECENT).value == "dev.hiring"
    assert client.get(f"/folder/{layout.space('hiring')}", headers=HOST).status_code == 200           # a folder of hiring
    assert client.get_cookie(RECENT).value == "hiring.dev"
    # At most eight names: the oldest goes.
    _spaces(wiki, **{f"s{i}": "members = alice:writes\n" for i in range(8)})
    sign_in(client, "alice")                                                           # signing in clears it
    client.set_cookie(RECENT, ".".join(f"s{i}" for i in range(8)))
    client.get(f"/page/{DIARY}", headers=HOST)
    assert client.get_cookie(RECENT).value == "dev." + ".".join(f"s{i}" for i in range(7))


def test_the_spaces_menu_takes_from_the_cookie_only_the_askers_spaces(client, wiki):
    """The cookie is the browser's word: a name in it of a space the asker
    isn't in, of none, or a cookie broken or too long changes nothing in
    the menu, and no name of it but the asker's spaces is said back."""
    _spaces(wiki, garden="members = alice:writes\n", ops="members = dana:owns, bob:writes\n",
            yard="members = bob:writes\n")
    sign_in(client, "alice")
    plain = _menu(client)
    assert plain.index("/groups/dev") < plain.index("/groups/garden")
    for value in ("ops", "nope", "ops.nope", "garden.Dev", "garden..dev", "garden.main", "garden." + "x" * 41,
                  ".".join(["garden"] + [f"n{i}" for i in range(8)]), "garden." + "a." * 300):
        client.set_cookie(RECENT, value)
        assert _menu(client) == plain, value
    client.set_cookie(RECENT, "ops.nope.garden")
    assert _menu(client) != plain                          # garden is hers: it goes first
    resp = client.get(f"/page/{DIARY}", headers=HOST)
    assert "ops" not in client.get_cookie(RECENT).value.split(".") and "nope" not in resp.headers.get("Set-Cookie", "")
    assert client.get_cookie(RECENT).value == "dev.garden"
    # Another user on the same browser: her spaces order nothing of his.
    sign_in(client, "bob")
    with_hers = _menu(client)
    client.delete_cookie(RECENT)
    assert with_hers == _menu(client)


def test_sharing_mode_names_no_space_around_the_page(client, wiki):
    """Sharing mode hides what shows other pages around the page: the pill
    says Spaces and leads to the list of them, with no menu, no tooltip of
    a space and no space in the search's Where or the tasks' order; the
    page on screen still names its own space."""
    _spaces(wiki, orchard="title = Moonlit quince\nmembers = alice:writes\n")
    sign_in(client, "alice")
    client.set_cookie(RECENT, "orchard.dev")
    client.set_cookie("zone-sharing", "1")
    for slug in ("main/plans", DIARY):
        body = html.unescape(client.get(f"/page/{slug}", headers=HOST).get_data(as_text=True))
        assert "orchard" not in body and "quince" not in body.lower(), slug
        assert "spaces-menu" not in body and "data-space-order" not in body and '<option value="dev">' not in body
        assert 'href="/spaces" class="module-link" data-module="spaces" title="Your spaces"' in body
    assert crumbs(body).startswith(f"› [people Shared] dev › Diary {SECRET}")             # the page's own space
    _spaces(wiki, orchard="title = Moonlit quince\nmembers = bob:owns\n")      # one space: not called by it
    assert _switcher(client)[0] == ("All your spaces", [])
    body = client.get("/page/main/plans", headers=HOST).get_data(as_text=True)
    assert "/groups/dev" not in body and 'title="dev:' not in body
    client.delete_cookie("zone-sharing")
    assert _switcher(client)[0] == ("dev", [])


def test_signing_out_or_in_clears_what_this_browser_remembers(client, wiki):
    """The spaces opened last and the Tasks page's view name spaces the
    next person on the browser may not be in: signing out clears both
    cookies, and so does signing in (a session that ran out was not signed
    out)."""
    _spaces(wiki, hiring="members = alice:writes\n")
    make_space_repo(wiki, layout.space("hiring"))
    sign_in(client, "alice")
    client.get("/groups/hiring", headers=HOST, follow_redirects=True)
    client.set_cookie("zone-tasks-place", "list:dev/todo")
    assert client.get_cookie(RECENT).value == "hiring"
    client.post("/logout", headers=HOST)
    assert client.get_cookie(RECENT) is None and client.get_cookie("zone-tasks-place") is None
    client.set_cookie(RECENT, "hiring")
    client.set_cookie("zone-tasks-place", "list:dev/todo")
    assert client.post("/login", data={"username": "bob", "password": USERS["bob"][0]}, headers=HOST).status_code == 302
    assert client.get_cookie(RECENT) is None and client.get_cookie("zone-tasks-place") is None


def test_a_dead_session_clears_what_this_browser_remembers(client, wiki):
    """A session ended without this browser signing out (signed out
    elsewhere, run out, its user removed): the next request with its
    cookie clears both remembered views, not only the next sign-in."""
    _spaces(wiki, hiring="members = alice:writes\n")
    make_space_repo(wiki, layout.space("hiring"))
    sign_in(client, "alice")
    client.get("/groups/hiring", headers=HOST, follow_redirects=True)
    dead = client.get_cookie("session").value
    client.post("/logout", headers=HOST)                                                 # ends the session itself
    client.set_cookie("session", dead)
    client.set_cookie(RECENT, "hiring")
    client.set_cookie("zone-tasks-place", "list:dev/todo")
    assert client.get("/page/main/index", headers=HOST).status_code == 302
    assert client.get_cookie(RECENT) is None and client.get_cookie("zone-tasks-place") is None


def test_a_session_the_browser_dropped_clears_what_it_remembers(client, wiki):
    """The session cookie runs out in the browser after 30 days, the
    remembered views live longer: on a wiki without visitors the next
    request, which has no session at all, clears them too."""
    _spaces(wiki, hiring="members = alice:writes\n")
    client.set_cookie(RECENT, "hiring")
    client.set_cookie("zone-tasks-place", "list:dev/todo")
    assert client.get("/page/main/index", headers=HOST).status_code == 302
    assert client.get_cookie(RECENT) is None and client.get_cookie("zone-tasks-place") is None


def test_filing_a_note_names_your_places_first(client, wiki):
    write_page(wiki, layout.page(layout.MAIN, "projects/x"), "# X\n")
    sign_in(client, "alice")
    client.get("/private", headers=HOST)
    note = client.post("/api/notes", data={"title": "Standup"}, headers=HOST).get_json()["slug"]
    body = client.get(f"/page/{note}", headers=HOST).get_data(as_text=True)
    options = re.findall(r'<option value="([^"]*)"(?: label="([^"]*)")?>', body.split('id="promote-folders">', 1)[1].split("</datalist>", 1)[0])
    assert [(v, label) for v, label in options] and [v for v, _ in options] == ["dev/", "~/alice/home/", "main/", "main/projects/"]
    assert options[0][1].startswith("👥 dev") and options[1][1].startswith("🔒 Private")


def test_an_admin_is_told_of_the_folders_no_one_sees(client, wiki):
    """An admin sees no page of a space they aren't in, but which folders
    there are that nobody sees (in spaces/ on Groups, a user's on the admin
    page); Groups says nothing of a group's pages, as a group has none."""
    for folder in (layout.space("ghosts"), layout.own("gone")):     # a space no list takes anyone into; a user's folder of no user
        (wiki / folder).mkdir(parents=True)
        (wiki / folder / "x.md").write_text("# X\n")
        make_space_repo(wiki, folder)
    (wiki / layout.own("byhand")).mkdir(parents=True)     # put there by hand: no store of the wiki's
    (wiki / layout.own("byhand", "x.md")).write_text("# X\n")
    sign_in(client, "dana")
    body = client.get("/admin/users", headers=HOST).get_data(as_text=True)
    assert "byhand" in body
    assert "<strong>Seen by no one:</strong>" in body and "<code>~/gone</code>" in body and "is for the user of " \
           'that name: add that user, or delete it under <strong>Closed</strong> on <a href="/spaces#closed-spaces">Spaces</a> ' \
           "where it is listed there, or move the folder on the host.</p>" in body and layout.space("ghosts") not in body
    spaces = client.get("/spaces", headers=HOST).get_data(as_text=True)
    assert 'action="/spaces/private/gone/delete"' in spaces and "/byhand/" not in spaces
    body = client.get("/groups", headers=HOST).get_data(as_text=True)
    assert "<strong>Seen by no one:</strong> <code>ghosts</code>." in body and layout.own("gone") not in body
    dev = body.split('data-group="dev"', 1)[1].split("</li>", 1)[0]
    assert "group-spaces" not in dev and "pages" not in dev and SECRET not in body
    # Emptying a group leaves the space that names it to no one.
    for who in ("alice", "carol", "vera"):
        client.post(f"/admin/users/{who}/groups", data={"groups": ""}, headers=HOST)
    assert "<code>dev</code>" in client.get("/groups", headers=HOST).get_data(as_text=True)


# ── Assistants ───────────────────────────────────────────────────────────────

def test_an_assistant_is_told_who_sees_a_page(client, wiki):
    """With the instructions, for a user in a group, and with every answer
    about a page that isn't everyone's: the folder decides who reads it."""
    def instructions(who):
        resp = client.post("/mcp", headers={**HOST, "Authorization": f"Bearer {USERS[who][1]}"}, json={
            "jsonrpc": "2.0", "id": 1, "method": "initialize", "params": {"protocolVersion": "2025-06-18", "capabilities": {}}})
        return resp.get_json()["result"]["instructions"]
    said = instructions("alice")
    assert ("Where a page is kept is who sees it: ~/alice/home/ only this user, dev/ the people in that space, "
            "main/ everyone who uses the wiki.") in said and "a page moves to another space only once the user said yes to who will see it and who no longer will." in said
    assert "spaces/" not in instructions("bob") and "spaces/" not in instructions("dana")
    line = say.page_seen_in_space("dev", "@dev", "alice, carol and vera", layout.space("dev"))
    assert line in mcp(client, "alice", "read_page", slug=DIARY)
    ids = re.findall(r"[\w/-]+:[0-9a-f]{8}", mcp(client, "alice", "read_guides", slug=f"{GROUP}/retro"))
    made = mcp(client, "alice", "write_page", slug=f"{GROUP}/retro", content="# Retro\n\nWent well.\n", guides=ids)
    assert "Created page dev/retro." in made and line in made
    assert (wiki / GROUP / "retro.md").exists() and git(wiki, "log", "-n1", "--format=%an") == "alice"
    assert say.SEEN_BY not in mcp(client, "alice", "read_page", slug="main/plans")
    hers = mcp(client, "alice", "write_page", slug=layout.own("alice", "own"), content="# Own\n")
    assert say.page_seen_own("alice", layout.own("alice")) in hers
    # Moved out to everyone, the line goes; its refusal the other way says why.
    moved = rename(client, "alice", f"{GROUP}/retro", "main/retro")
    assert "Renamed page" in moved and say.SEEN_BY not in moved
    assert say.loses() in rename(client, "alice", "main/retro", f"{GROUP}/retro", confirm="")      # back, asked first
    # Who isn't in the group is told what is theirs, not what there is.
    refused = mcp(client, "bob", "write_page", slug=f"{GROUP}/sneak", content="# Sneak\n")
    assert "you are in no space" in refused and not (wiki / GROUP / "sneak.md").exists()
    tools = client.post("/mcp", headers={**HOST, "Authorization": "Bearer alice-token"}, json={
        "jsonrpc": "2.0", "id": 1, "method": "tools/list"}).get_json()["result"]["tools"]
    described = {t["name"]: json.dumps(t) for t in tools}
    assert "To another space it asks first: confirm." in described["rename_page"]


def test_a_groups_space_has_no_new_page_button(client, wiki):
    """A page of the group's space from a link on its pages (the editor
    offers its folder), never a New page button: not on its home, not on
    Groups, not on the private home. /new still takes For, for a browser
    without JavaScript. Groups offers no list: a group has none."""
    sign_in(client, "alice")
    home = client.get(f"/page/{layout.space('dev', 'index')}", headers=HOST)
    if home.status_code != 200:                                  # made on the first visit
        client.get("/groups/dev", headers=HOST)
        home = client.get(f"/page/{layout.space('dev', 'index')}", headers=HOST)
    assert "/new?" not in home.get_data(as_text=True) and ">New page<" not in home.get_data(as_text=True)
    form = client.get("/new?for=group:dev", headers=HOST).get_data(as_text=True)
    assert '<option value="group:dev" selected>' in form
    for other in ("group:ops", "group:nosuch", "nonsense"):       # not her group: For starts at everyone
        assert " selected>" not in client.get(f"/new?for={other}", headers=HOST).get_data(as_text=True)
    assert '<option value="private" selected>' in client.get("/new?for=private", headers=HOST).get_data(as_text=True)
    groups = client.get("/groups", headers=HOST).get_data(as_text=True)
    assert "/new?" not in groups and "newlist_for" not in groups
    tasks = client.get("/tasks?newlist_for=@dev", headers=HOST).get_data(as_text=True)
    assert 'data-params="newlist_name newlist_for" data-open' in tasks and '<option value="group:dev" selected>' in tasks
    client.get("/private", headers=HOST)
    assert "/new?" not in client.get(f"/page/{layout.own('alice', 'index')}", headers=HOST).get_data(as_text=True)
