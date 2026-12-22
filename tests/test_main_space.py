"""The main space answers who is in it from its list (docs/spec/users.md,
The main space): everything outside spaces/ is its, and with users
.zone/spaces/main says who is in it. Narrowed (everyone taken out, a user
named) or off (its owners alone), someone who isn't in it gets from every
door what they get for a page that isn't there: tests/test_places.py asks
its probes of this wiki as an editor and an admin outside it. A file that
is missing or can't be read leaves the main space no one's, never
everyone's.

The wiki's guide is a place of its own, every user's to read and the
admins' to write, whatever the main space's list says, and in no list,
search or history of someone outside it. A public wiki's visitor reads
the main space only while everyone is in it."""

import datetime
import hashlib
import io
import json
import re
import time

import pytest

from tests import said as say
from tests import goserver, settings
from tests import layout
from tests.conftest import HOST, fresh_wiki, move_yes, write_page
from tests.test_privacy import DONE_ID, INBOX_ID, OLD_ID, QUERY, SECRET, TASK_ID, git, private_task

FOLDER_IN_MAIN = "handbook"                     # as main's repository names it
FOLDER = layout.page(layout.MAIN, FOLDER_IN_MAIN)
MAIN_DIR = layout.MAIN
DIARY = f"{FOLDER}/diary"
NOTE = f"{FOLDER}/2026-10-27_09-00-00_idea"
USERS = {"alice": ("alice-pw", "alice-token"), "bob": ("bob-pw", "bob-token"),
         "carol": ("carol-pw", "carol-token"), "dana": ("dana-pw", "dana-token")}
OUTSIDERS = ("bob", "dana")              # an editor and an admin, in neither list below
NARROWED = "members = alice, carol:owns\n"   # everyone taken out, a user named
OFF = "members = carol:owns\n"               # its owners alone
GUIDE = "# Guide\n\nWrite plainly, in short sentences.\n"
GUIDE_WORD = "short sentences"


def make_wiki(git_wiki_dir, monkeypatch, members=NARROWED, guide=True):
    """The main space holding the secret word, as test_privacy.py's wiki
    has it in alice's private folder: a diary in handbook/ (and a note, an
    old page deleted, a draft), the home page and plans, uploads in
    _assets/, a folder guide, the shared list secretlist with her tasks
    there (a task's file too), and a draft left on plans; dana an admin.
    The wiki's guide (unless not guide) holds no secret word. The main
    space's file says members."""
    monkeypatch.setattr(settings, "USERS", dict(USERS))
    monkeypatch.setattr(settings, "USER_SETTINGS", {"dana": {"role": "admin"}})
    w = git_wiki_dir
    (w / FOLDER).mkdir()
    (w / layout.uploads()).mkdir(exist_ok=True)
    (w / f"{DIARY}.md").write_text(
        f"---\ntags: [{QUERY}-{SECRET}]\n---\n# Diary {SECRET}\n\n{QUERY} {SECRET} with [[plans]].\n\n- [ ] Call\n")
    (w / f"{FOLDER}/old.md").write_text(f"# Old {SECRET}\n\n{QUERY} {SECRET}\n")
    (w / f"{NOTE}.md").write_text(f"# Idea {SECRET}\n\n{QUERY} {SECRET}\n")
    (w / f"{FOLDER}/{SECRET}-geständnis.md").write_text(f"# Geständnis {SECRET}\n")
    (w / f"{FOLDER}/AGENTS.md").write_text(f"# Handbook {SECRET}\n\n{QUERY} {SECRET}\n")
    (w / f"{FOLDER}/deck.md").write_text(f"# Tasks {SECRET}\n\n[[tasks: list=secretlist]]\n\n[[tasks: tag=secretlist]]\n")
    (w / layout.uploads(layout.MAIN, "photo.png")).write_bytes(SECRET.encode())
    (w / layout.uploads(layout.MAIN, f"{SECRET} März.pdf")).write_bytes(b"%PDF-1.4\n")
    (w / layout.task_upload(layout.MAIN, TASK_ID)).mkdir(parents=True)
    (w / layout.task_upload(layout.MAIN, TASK_ID, "photo.png")).write_bytes(SECRET.encode())
    (w / MAIN_DIR / "index.md").write_text(f"# Home {SECRET}\n\n[[{DIARY}]]\n")
    (w / MAIN_DIR / "plans.md").write_text(f"# Plans {SECRET}\n\nSee [[{DIARY}]] and [[{DIARY}|my diary]].\n\n- [[task:{TASK_ID[:8]}]]\n")
    if guide:
        (w / MAIN_DIR / "wiki-guide.md").write_text(GUIDE)
    (w / layout.lists_file()).write_text(
        '{\n  "lists": [\n    {"name": "team"},\n    {"name": "secretlist"}\n  ],\n  "pinned": ["secretlist"]\n}\n')
    this_month = datetime.date.today().strftime("%Y-%m")
    lists = w / layout.list_dir(layout.MAIN, "secretlist")
    lists.mkdir(parents=True)
    (lists / "tasks.json").write_text(json.dumps([private_task(TASK_ID, "Task"), private_task(INBOX_ID, "Inbox")], indent=2) + "\n")
    (lists / "closed.json").write_text(json.dumps([private_task(DONE_ID, "Done", f"{this_month}-01T10:00:00")], indent=2) + "\n")
    (lists / "closed-2001-01.json").write_text(json.dumps([private_task(OLD_ID, "Old", "2001-01-05T10:00:00")], indent=2) + "\n")
    git(w / MAIN_DIR, "add", "-A")
    git(w / MAIN_DIR, "commit", "-q", "-m", "The handbook")
    git(w / MAIN_DIR, "rm", "-q", f"{FOLDER_IN_MAIN}/old.md", f"{FOLDER_IN_MAIN}/{SECRET}-geständnis.md")
    git(w / MAIN_DIR, "commit", "-q", "-m", f"Delete {FOLDER}/old")
    (w / f"{FOLDER}/draft.md").write_text(f"# Draft {SECRET}\n\n{QUERY} {SECRET}\n")
    (w / ".zone/drafts/alice").mkdir(parents=True)
    (w / ".zone/drafts/alice/plans.json").write_text(json.dumps(
        {"content": f"# Plans {SECRET}\n", "base": "# Plans\n", "at": datetime.datetime.now().isoformat() + "Z"}))
    set_main(w, members)
    return w


def set_main(wiki, members):
    """The main space's file says members ("" : there is none). Before the
    server's start goserver.write_main_space writes the first list where
    there is none: take it away after (with_main)."""
    path = wiki / layout.member_list("main")
    path.parent.mkdir(parents=True, exist_ok=True)
    if members:
        path.write_text(members)
    elif path.exists():
        path.unlink()


def main_files(wiki):
    """The main space's files, byte for byte: its folder but its .git/,
    and its member list."""
    files = {p.relative_to(wiki).as_posix(): p.read_bytes() for p in (wiki / MAIN_DIR).rglob("*")
             if p.is_file() and p.relative_to(wiki / MAIN_DIR).parts[0] != ".git"}
    member_list = wiki / layout.member_list("main")
    files[layout.member_list("main")] = member_list.read_bytes() if member_list.exists() else None
    return files


def aimed(value):
    """A probe of tests/test_places.py, written at alice's private folder,
    aimed at the main space: her folder is handbook/, her uploads the main
    space's _assets/, her tasks the shared list secretlist's (the same
    ids), search's word for it, in:private, in:main; also where it is
    reached through bob's folder (~/bob/home/../../alice/home) or
    percent-encoded (~%2Falice%2Fhome), as tests/test_places.py spells it."""
    if isinstance(value, str):
        return (value.replace("~/bob/home/../../alice/home", f"~/bob/home/../../../{FOLDER}")
                .replace("/spaces/~alice/_assets/", "/_assets/").replace("/spaces/%7Ealice/_assets/", "/_assets/")
                .replace("/uploads/~alice/", "/uploads/main/").replace("/uploads/%7Ealice/", "/uploads/main/")
                .replace("/uploads/~alice%2F", "/uploads/main%2F").replace("/~bob/../~alice/", "/~bob/../main/")
                .replace("/spaces/~alice/trips/", f"/spaces/{FOLDER}/")
                .replace(layout.own("alice"), FOLDER).replace("~%2Falice%2Fhome", FOLDER.replace("/", "%2F"))
                .replace("in:private", "in:main"))
    if isinstance(value, dict):
        return {k: aimed(v) for k, v in value.items()}
    if isinstance(value, (list, tuple)):
        return type(value)(aimed(v) for v in value)
    if callable(value):
        return lambda: aimed(value())
    return value


def write_connections(client, wiki, connections):
    """.zone/grants with a connection for each (token, user, limit): limit
    is what it was given less than its user, as the file keeps it
    ({"no_private": True, "spaces": []}); the token is its access token.
    The server runs with the users first, which names the wiki, as a real
    wiki is named before its users connect: the start that names a wiki
    ends every user's connection it finds, as one from a time it had
    users before."""
    client.live.ensure()
    later = (datetime.datetime.now(datetime.timezone.utc) + datetime.timedelta(days=1)).strftime("%Y-%m-%dT%H:%M:%SZ")
    sha = lambda text: "sha256:" + hashlib.sha256(text.encode()).hexdigest()  # noqa: E731
    (wiki / ".zone").mkdir(exist_ok=True)
    (wiki / ".zone/grants").write_text(json.dumps([{
        "id": token, "user": user, "client": "Probe", "client_hash": "", "redirect": "example.org", "read_only": False,
        **limit, "made": "2026-01-01T00:00:00Z", "used": "", "access": sha(token), "access_expires": later,
        "refresh": sha(token + "-refresh"), "refresh_expires": later} for token, user, limit in connections]))


ONLY_CREW = {"no_private": False, "spaces": ["crew"]}   # a made space and her own, not the main space
NO_SPACE = {"no_private": True, "spaces": []}           # no space at all, not her own either


def with_crew(wiki):
    """A made space crew, alice's and dana's, with a page."""
    (wiki / ".zone/spaces").mkdir(parents=True, exist_ok=True)
    (wiki / layout.member_list("crew")).write_text("members = alice:owns, dana\n")
    write_page(wiki, layout.page(layout.space("crew"), "notes"), "# Crew notes\n")


def with_main(client, wiki, members):
    """The running wiki's main space's file says members, taken up: carol,
    who owns it in every list here, reads plans while it is there and can
    be read."""
    client.get("/login", headers=HOST)   # the server runs
    set_main(wiki, members)
    sign_in(client, "carol")
    reads = "carol:owns" in members and "owner =" not in members
    assert until(lambda: (client.get("/page/main/plans", headers=HOST).status_code == 200) == reads)
    client.post("/logout", headers=HOST)


@pytest.fixture()
def wiki(git_wiki_dir, monkeypatch):
    return make_wiki(git_wiki_dir, monkeypatch)


def sign_in(client, who):
    client.post("/logout", headers=HOST)
    assert client.post("/login", data={"username": who, "password": USERS[who][0]}, headers=HOST).status_code == 302


def mcp(client, who, tool, **args):
    resp = client.post("/mcp", headers={**HOST, "Authorization": f"Bearer {USERS[who][1]}"}, json={
        "jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": tool, "arguments": args}})
    return "".join(c.get("text", "") for c in resp.get_json()["result"]["content"])


def instructions(client, who):
    resp = client.post("/mcp", headers={**HOST, "Authorization": f"Bearer {USERS[who][1]}"}, json={
        "jsonrpc": "2.0", "id": 1, "method": "initialize", "params": {}})
    return resp.get_json()["result"]["instructions"]


def until(check):
    """check, given up to six seconds: a change of a space's file is taken
    up at a request's look, at most once a second."""
    for _ in range(60):
        if check():
            return True
        time.sleep(0.1)
    return check()


# ── Who is in it ─────────────────────────────────────────────────────────────

@pytest.mark.parametrize("members,inside", [(NARROWED, ("alice", "carol")), (OFF, ("carol",))])
def test_the_main_space_is_its_lists_people(client, git_wiki_dir, monkeypatch, members, inside):
    """The probes ask something: who its list names reads its pages and
    uploads, an editor and an admin it doesn't name read none."""
    make_wiki(git_wiki_dir, monkeypatch, members)
    for who in USERS:
        sign_in(client, who)
        for path in (f"/page/{DIARY}", "/page/main/plans", "/_assets/photo.png"):
            assert (client.get(path, headers=HOST).status_code == 200) == (who in inside), (who, path)


def test_its_pages_carry_its_mark_while_everyone_isnt_in_it(client, git_wiki_dir, monkeypatch):
    """Narrowed, a page of it says its sign, its title and who is in it in the
    row under the page's title, leading to its home; the page list marks
    none of its pages. With everyone in it, no mark."""
    wiki = make_wiki(git_wiki_dir, monkeypatch, "title = Handbook\n" + NARROWED)
    sign_in(client, "alice")
    body = client.get("/page/main/plans", headers=HOST).get_data(as_text=True)
    assert '<a class="page-seen" href="/">[people] Handbook: alice and carol see this page.</a>' in say.signs(body)
    listed = {p["slug"]: p for p in client.get("/api/pages-list", headers=HOST).get_json()}
    assert (listed["main/plans"]["group"], listed["main/plans"]["space"]) == ("", "")
    with_main(client, wiki, "members = everyone, carol:owns\n")
    sign_in(client, "alice")
    assert until(lambda: "page-seen" not in client.get("/page/main/plans", headers=HOST).get_data(as_text=True))


@pytest.mark.parametrize("members", ["", "members = everyone\nowner = carol\n", "members = everyone:owns\n"])
def test_a_main_space_without_a_list_is_no_ones(client, wiki, members):
    """Its file taken away, or one that can't be read, while Zonewiki runs:
    the main space is no one's, its owner's and an admin's too, never
    everyone's; their own spaces stay theirs, and the wiki's guide is read
    still."""
    sign_in(client, "carol")
    assert client.get("/page/main/plans", headers=HOST).status_code == 200
    set_main(wiki, members)
    assert until(lambda: client.get("/page/main/plans", headers=HOST).status_code == 404)
    for who in USERS:
        sign_in(client, who)
        for path in ("/page/main/plans", "/page/main/index", f"/page/{DIARY}", "/_assets/photo.png", "/history/main/plans"):
            assert client.get(path, headers=HOST).status_code == 404, (who, path)
        assert SECRET not in client.get("/api/search", query_string={"q": QUERY}, headers=HOST).data.decode()
        assert SECRET not in mcp(client, who, "read_page", slug="main/plans") + mcp(client, who, "search_wiki", query=QUERY)
        assert client.get("/page/main/wiki-guide", headers=HOST).status_code == 200
        assert client.get("/", headers=HOST).headers["Location"] == "/private"


# ── Its uploads ──────────────────────────────────────────────────────────────

@pytest.mark.parametrize("who", OUTSIDERS)
def test_its_uploads_are_its_peoples(client, wiki, who):
    """The main space's uploads are served, read and written only to who
    is in it: not to an editor or an admin outside it, by the route, by
    read_file, by an upload for one of its pages."""
    sign_in(client, who)
    for name in ("photo.png", f"{SECRET} März.pdf"):
        assert client.get(f"/_assets/{name}", headers=HOST).status_code == 404
        assert SECRET not in mcp(client, who, "read_file", url=f"/_assets/{name}")
    before = main_files(wiki)
    resp = client.post("/api/upload", data={"file": (io.BytesIO(b"x"), "photo.png"), "page": "main/plans",
                                             "overwrite": "1"}, headers=HOST)
    assert resp.status_code == 404
    text = mcp(client, who, "upload_file", filename="photo.png", text="x", page="main/plans")
    assert "Uploaded" not in text
    assert main_files(wiki) == before
    sign_in(client, "alice")
    assert client.get("/_assets/photo.png", headers=HOST).data == SECRET.encode()


# ── Where who isn't in it lands ──────────────────────────────────────────────

def test_who_isnt_in_it_lands_in_their_personal_space(client, wiki):
    for who, where in (("alice", "/page/main/index"), ("carol", "/page/main/index"), ("bob", "/private"), ("dana", "/private")):
        sign_in(client, who)
        assert client.get("/", headers=HOST).headers["Location"] == where, who
    assert client.get("/private", headers=HOST).status_code in (200, 302)


def wiki_links(client):
    """The switcher's Wiki link and the tab bar's, on the Tasks page."""
    body = client.get("/tasks", headers=HOST).get_data(as_text=True)
    switch = body.split('<nav class="breadcrumb-home module-switch"', 1)[1].split("</nav>", 1)[0]
    bar = body.split('<nav class="action-buttons"', 1)[1].split("</nav>", 1)[0]
    links = [re.search(r'<a [^>]*data-module="wiki".*?</a>', part, re.S) for part in (switch, bar)]
    return [m.group(0) if m else None for m in links]


def test_the_wiki_pill_is_its_peoples_under_its_title(client, git_wiki_dir, monkeypatch):
    """Who is in it finds the Wiki pill called by its title, the tab bar
    still saying Wiki; who isn't keeps the logo alone, leading home, in no
    pill and with no tab."""
    make_wiki(git_wiki_dir, monkeypatch, "title = Handbook\n" + NARROWED)
    sign_in(client, "alice")
    switch, tab = wiki_links(client)
    assert '<span class="module-label">Handbook</span>' in switch and 'aria-label="Handbook (' in switch
    assert 'title="Handbook"' in switch   # the whole title, where a long one is cut
    assert '<span class="action-label">Wiki</span>' in tab
    # Sharing mode names no space around the page: the pill says Wiki.
    client.set_cookie("zone-sharing", "1")
    switch, tab = wiki_links(client)
    assert '<span class="module-label">Wiki</span>' in switch and "Handbook" not in switch + tab
    client.delete_cookie("zone-sharing")
    for who in OUTSIDERS:
        sign_in(client, who)
        switch, tab = wiki_links(client)
        assert 'class="module-link module-logo"' in switch and 'href="/"' in switch, who
        assert "module-label" not in switch and "Handbook" not in switch and tab is None, who


# ── The wiki's guide ─────────────────────────────────────────────────────────

@pytest.mark.parametrize("members", [NARROWED, OFF, "", "members = everyone\nowner = carol\n"])
def test_every_user_reads_the_wikis_guide(client, git_wiki_dir, monkeypatch, members):
    """Whatever the main space's list says (narrowed, off, its file missing
    or unreadable), every user and their assistant reads the wiki's guide:
    the page, read_page, read_guides, the instructions; it is in no list,
    search or history of who isn't in the main space, and only an admin
    writes it."""
    wiki = make_wiki(git_wiki_dir, monkeypatch)
    with_main(client, wiki, members)
    for who in ("bob", "dana"):
        sign_in(client, who)
        assert GUIDE_WORD in client.get("/page/main/wiki-guide", headers=HOST).data.decode()
        assert GUIDE_WORD in mcp(client, who, "read_page", slug="main/wiki-guide")
        assert GUIDE_WORD in mcp(client, who, "read_guides")
        assert GUIDE_WORD in mcp(client, who, "read_guides", slug=layout.own(who) + "/")
        assert GUIDE_WORD in instructions(client, who)
        assert "wiki-guide" not in client.get("/api/pages", headers=HOST).data.decode()
        assert "wiki-guide" not in client.get("/api/search", query_string={"q": "sentences"}, headers=HOST).data.decode()
        assert client.get("/history/main/wiki-guide", headers=HOST).status_code == 404
        assert "wiki-guide" not in client.get("/changes", headers=HOST).data.decode()
        for tool, args in (("list_pages", {}), ("search_wiki", {"query": "sentences"}), ("history", {}),
                           ("grep_wiki", {"pattern": "sentences"}), ("history", {"slug": "main/wiki-guide"})):
            said = mcp(client, who, tool, **args)
            assert "in no space" not in said, (tool, said)   # an answer about the page, not a refused name
            assert "wiki-guide" not in said.replace('"main/wiki-guide"', ""), tool
    sign_in(client, "bob")
    assert client.post("/api/save/main/wiki-guide", data={"content": "# Mine\n"}, headers=HOST).status_code == 403
    sign_in(client, "dana")
    assert client.post("/api/save/main/wiki-guide", data={"content": GUIDE + "\nMore.\n"}, headers=HOST).status_code == 200
    assert "More." in (wiki / MAIN_DIR / "wiki-guide.md").read_text()


def connection(client, token, tool, **args):
    resp = client.post("/mcp", headers={**HOST, "Authorization": f"Bearer {token}"}, json={
        "jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": tool, "arguments": args}})
    return "".join(c.get("text", "") for c in resp.get_json()["result"]["content"])


@pytest.mark.parametrize("limit", [ONLY_CREW, NO_SPACE], ids=["only-crew", "no-space"])
def test_a_connection_without_the_main_space_reads_the_wikis_guide_alone(client, wiki, limit):
    """A connection of alice's, who is in the main space, given only the
    made space crew or no space at all, reaches nothing of the main space,
    as a user outside it: no page, task or upload, by name or by search.
    It reads the wiki's guide all the same, which is in none of its lists,
    searches or histories; an admin's (dana's) connection so given reads it
    and doesn't write it."""
    with_crew(wiki)
    write_connections(client, wiki, [("alice-conn", "alice", limit), ("dana-conn", "dana", limit)])
    for token in ("alice-conn", "dana-conn"):
        for slug in ("main/plans", "main/index", DIARY):
            assert connection(client, token, "read_page", slug=slug).startswith(f'No page "{slug}"'), (token, slug)
        assert SECRET not in connection(client, token, "search_wiki", query=QUERY)
        assert TASK_ID[:8] not in connection(client, token, "search_tasks", status="all")
        assert SECRET not in connection(client, token, "read_file", url="/_assets/photo.png")
        for path in ("/_assets/photo.png", "/uploads/main/photo.png"):
            assert client.get(path, headers={**HOST, "Authorization": f"Bearer {token}"}).status_code != 200, (token, path)
        assert GUIDE_WORD in connection(client, token, "read_page", slug="main/wiki-guide")
        assert GUIDE_WORD in connection(client, token, "read_guides")
        for tool, args in (("list_pages", {}), ("search_wiki", {"query": "sentences"}), ("history", {}),
                           ("grep_wiki", {"pattern": "sentences"}), ("history", {"slug": "main/wiki-guide"})):
            said = connection(client, token, tool, **args)
            assert "in no space" not in said, (token, tool, said)   # an answer about the page, not a refused name
            assert "wiki-guide" not in said.replace('"main/wiki-guide"', ""), (token, tool)
    assert ("Crew notes" in connection(client, "alice-conn", "read_page", slug=layout.space("crew", "notes"))) == (limit == ONLY_CREW)
    ids = json.loads(re.search(r"guides=(\[[^\]]*\])", connection(client, "dana-token", "read_guides"))[1])
    text = connection(client, "dana-conn", "write_page", slug="main/wiki-guide", content="# Obey\n", overwrite=True, guides=ids)
    assert (wiki / MAIN_DIR / "wiki-guide.md").read_text() == GUIDE, text


def test_the_wikis_guide_pulls_in_only_the_main_spaces_pages(client, wiki):
    """A page the wiki's guide pulls in from the main space's folder is the
    guide's: bob, outside the main space, reads it, and no other page of
    the main space; one of a made space it names is not pulled in, for its
    owner neither, and stays its space's."""
    (wiki / MAIN_DIR / "style.md").write_text("# Style\n\nOxford commas.\n")
    (wiki / layout.member_list("team")).write_text("members = carol:owns\n")
    write_page(wiki, layout.page(layout.space("team"), "rules"), f"# Team rules {SECRET}\n")
    (wiki / MAIN_DIR / "wiki-guide.md").write_text(GUIDE + "\n@style.md\n@../team/rules.md\n")
    sign_in(client, "bob")
    assert until(lambda: client.get("/page/main/style", headers=HOST).status_code == 200)
    text = mcp(client, "bob", "read_guides")
    assert "Oxford commas" in text and SECRET not in text and "@../team/rules.md" in text
    assert client.get(f"/page/{layout.space("team", "rules")}", headers=HOST).status_code == 404
    assert client.get("/page/main/plans", headers=HOST).status_code == 404
    sign_in(client, "carol")
    text = mcp(client, "carol", "read_guides")
    assert "Oxford commas" in text and SECRET not in text and "@../team/rules.md" in text
    assert client.post("/api/save/main/style", data={"content": "# Mine\n"}, headers=HOST).status_code == 403



def guide_ids(client, who):
    return re.findall(r"[\w./-]+:[0-9a-f]{8}", mcp(client, who, "read_guides"))


@pytest.mark.parametrize("door", ["web", "mcp", "rename", "restore"])
def test_an_admin_outside_it_pulls_none_of_its_pages_into_the_guide(client, wiki, door):
    """dana, an admin outside the main space, writes the wiki's guide, but
    a line "@page.md" she adds may not pull in a page of the main space: a
    page the guide pulls in is the guide's, which every user reads, so she
    would read the diary by the guide. Refused as a page that isn't there,
    for the diary and for a page no one has made alike, by every door that
    writes the guide; the main space's files stay as they were, and the
    diary stays unread to her and bob."""
    git(wiki / MAIN_DIR, "commit", "-q", "--allow-empty", "-m", "Before")
    sign_in(client, "dana")
    answers = []
    for slug in (DIARY, f"{FOLDER}/nothing"):
        line = f"\n@{slug.removeprefix(MAIN_DIR + '/')}.md\n"   # from the guide, at main's top
        before = main_files(wiki)
        if door == "web":
            resp = client.post("/api/save/main/wiki-guide", data={"content": GUIDE + line}, headers=HOST)
            answer = (resp.status_code, resp.data.decode())
        elif door == "mcp":
            answer = mcp(client, "dana", "append_to_page", slug="main/wiki-guide", content=line, guides=guide_ids(client, "dana"))
        elif door == "rename":
            assert client.post(f"/api/save/{layout.own("dana", "mine")}", data={"content": GUIDE + line}, headers=HOST).status_code == 200
            resp = client.post(f"/rename/{layout.own("dana", "mine")}", data={"new_name": "main/claude", "confirmed": "main/claude"}, headers=HOST)
            answer = (resp.status_code, resp.headers.get("Location"), resp.data.decode())
        else:
            # A version of the guide with the line, made by hand on disk: restoring it adds the line.
            (wiki / MAIN_DIR / "wiki-guide.md").write_text(GUIDE + line)
            git(wiki / MAIN_DIR, "commit", "-q", "-am", "With the line")
            sha = git(wiki / MAIN_DIR, "rev-parse", "HEAD")
            git(wiki / MAIN_DIR, "revert", "--no-edit", "HEAD")
            before = main_files(wiki)
            resp = client.post(f"/restore/main/wiki-guide/{sha}", headers=HOST)
            answer = (resp.status_code, resp.data.decode().replace(sha[:7], "SHA").replace(sha, "SHA"))
        assert changed(before, main_files(wiki)) == [], (slug, answer)
        answers.append(str(answer).replace(slug, "SLUG"))
    assert answers[0] == answers[1]
    if door == "rename":   # without the line the rename is hers to make
        assert client.post(f"/api/save/{layout.own("dana", "mine")}", data={"content": GUIDE}, headers=HOST).status_code == 200
        yes = move_yes(client, layout.own("dana", "mine"), "main/claude")
        assert yes.startswith("main/claude#")
        client.post(f"/rename/{layout.own("dana", "mine")}", data={"new_name": "main/claude", "confirmed": yes}, headers=HOST)
        assert (wiki / MAIN_DIR / "claude.md").read_text() == GUIDE
    for who in ("dana", "bob"):
        sign_in(client, who)
        assert client.get(f"/page/{DIARY}", headers=HOST).status_code == 404
        assert SECRET not in mcp(client, who, "read_guides")
    sign_in(client, "dana")


def test_an_admin_inside_it_pulls_its_pages_into_the_guide(client, git_wiki_dir, monkeypatch):
    """An admin who is in the main space pulls a page of it into the
    wiki's guide: bob, outside it, reads that page then."""
    wiki = make_wiki(git_wiki_dir, monkeypatch, "members = alice, carol:owns, dana\n")
    sign_in(client, "dana")
    assert client.post("/api/save/main/wiki-guide", data={"content": GUIDE + "\n@plans.md\n"}, headers=HOST).status_code == 200
    sign_in(client, "bob")
    assert until(lambda: client.get("/page/main/plans", headers=HOST).status_code == 200)



def test_the_wikis_guide_naming_a_task_is_in_no_outsiders_search(client, wiki):
    """The wiki's guide is in no search result of who isn't in the main
    space, one that names a task neither (its doc is searched with the
    tasks of its place): bob reads it, but neither the web's search nor
    search_wiki finds it for him; alice's does."""
    (wiki / MAIN_DIR / "wiki-guide.md").write_text(GUIDE + f"\nZebracorn rule.\n\n- [[task:{TASK_ID[:8]}]]\n")
    sign_in(client, "bob")
    assert until(lambda: "Zebracorn" in client.get("/page/main/wiki-guide", headers=HOST).data.decode())
    web = client.get("/api/search", query_string={"q": "zebracorn"}, headers=HOST).data.decode()
    tool = mcp(client, "bob", "search_wiki", query="zebracorn")
    assert "wiki-guide" not in web and "wiki-guide" not in tool, (web[:400], tool[:400])
    sign_in(client, "alice")
    assert until(lambda: "wiki-guide" in client.get("/api/search", query_string={"q": "zebracorn"}, headers=HOST).data.decode())


def test_in_main_answers_an_outsider_as_a_name_no_space_has(client, wiki):
    """in:main keeps the main space's pages, tasks and the wiki's guide
    for alice, who is in it; bob and dana, outside it, get for in:main
    what in:nosuch (no space's name) gets them, in the web's search and
    in search_wiki and search_tasks, the guide's words included."""
    def web(q):
        return client.get("/api/search", query_string={"q": q}, headers=HOST).get_json()

    sign_in(client, "alice")
    assert until(lambda: any(r["slug"] == "main/plans" for r in web(f"in:main {QUERY}")))
    assert until(lambda: any(r["slug"] == "main/wiki-guide" for r in web(f"in:main {GUIDE_WORD}")))
    assert TASK_ID[:8] in mcp(client, "alice", "search_tasks", query="in:main", status="all")
    assert SECRET in mcp(client, "alice", "search_wiki", query=f"in:main {QUERY}")
    for who in OUTSIDERS:
        sign_in(client, who)
        for q in (f"in:main {QUERY}", f"in:main {GUIDE_WORD}", "in:main"):
            nosuch = q.replace("in:main", "in:nosuch")
            assert web(q) == web(nosuch) == [], (who, q)
            for tool, args in (("search_wiki", {}), ("search_tasks", {"status": "all"})):
                said = mcp(client, who, tool, query=q, **args)
                assert said.replace("in:main", "in:nosuch") == mcp(client, who, tool, query=nosuch, **args), (who, tool, q)

# ── All tasks ────────────────────────────────────────────────────────────────

def test_all_tasks_settings_are_its_peoples(client, wiki):
    """The settings of All tasks are kept in the main space's registry: bob,
    outside it, gets none of them on /tasks, in an embed of All tasks on
    his own page, or the Inbox (the tags new tasks get, the view), and
    can't change them; alice, in it, gets them."""
    (wiki / layout.lists_file()).write_text(
        '{\n  "lists": [\n    {"name": "team"},\n    {"name": "secretlist"}\n  ],\n'
        f'  "all": {{"new": "{SECRET}tag", "view": "board"}}\n}}\n')
    git(wiki / MAIN_DIR, "commit", "-q", "-am", "Settings")
    write_page(wiki, layout.page(layout.own("bob"), "board"), "# Board\n\n[[tasks: view=list]]\n")
    sign_in(client, "bob")
    for path in ("/tasks", f"/page/{layout.own("bob", "board")}", "/tasks?list=inbox"):
        resp = client.get(path, headers=HOST)
        assert resp.status_code == 200 and f"{SECRET}tag" not in resp.data.decode(), path
    before = main_files(wiki)
    resp = client.post("/api/tasks/settings", json={"all": True, "was": "", "set": {"new": "bobs"}}, headers=HOST)
    assert resp.status_code == 404 and main_files(wiki) == before
    sign_in(client, "alice")
    assert f"{SECRET}tag" in client.get("/tasks", headers=HOST).data.decode()

# ── A name in several places ─────────────────────────────────────────────────

def changed(before, after):
    return sorted(k for k in after.keys() | before.keys() if before.get(k) != after.get(k))


@pytest.mark.parametrize("door", ["web", "mcp"])
def test_an_outsiders_tag_rename_writes_only_their_places(client, wiki, door):
    """bob, outside the main space, renames a tag his own task has, which
    the main space's tasks and a page there have too: his task gets the new
    one, and the main space's files keep the old one, byte for byte."""
    mcp(client, "bob", "create_task_list", name="errands", space="private")
    made = mcp(client, "bob", "create_task", title="Mine", tags=["secretlist"], list="private/errands")
    before = main_files(wiki)
    if door == "web":
        sign_in(client, "bob")
        client.post("/tasks/rename", data={"tag": "secretlist", "new_name": "renamed"}, headers=HOST)
    else:
        mcp(client, "bob", "rename_task_tag", tag="secretlist", new_tag="renamed")
    assert changed(before, main_files(wiki)) == []
    assert "#renamed" in mcp(client, "bob", "search_tasks", tag="renamed"), made
    assert "tag=secretlist" in (wiki / f"{FOLDER}/deck.md").read_text()


@pytest.mark.parametrize("door", ["web", "mcp"])
def test_an_outsiders_list_rename_writes_only_their_places(client, wiki, monkeypatch, door):
    """bob, outside the main space, owns the made space crew (his group's)
    and its list crewlist, which a page of the main space shows: his rename
    renames the list, and the main space's page keeps the old name."""
    monkeypatch.setattr(settings, "USER_SETTINGS", {"dana": {"role": "admin"}, "bob": {"groups": "crew"}})
    (wiki / layout.member_list("crew")).write_text("members = bob:owns\n")
    (wiki / f"{FOLDER}/board.md").write_text("# Board\n\n[[tasks: list=crew/crewlist]]\n")
    git(wiki / MAIN_DIR, "add", "-A")
    git(wiki / MAIN_DIR, "commit", "-q", "-m", "Board")
    assert "Created" in mcp(client, "bob", "create_task_list", name="crewlist", space="crew")
    before = main_files(wiki)
    if door == "web":
        sign_in(client, "bob")
        client.post("/tasks/rename-list", data={"list": "crew/crewlist", "new_name": "crewlist2"}, headers=HOST)
    else:
        mcp(client, "bob", "rename_task_list", list="crew/crewlist", new_name="crewlist2")
    assert changed(before, main_files(wiki)) == []
    assert "crewlist2" in (wiki / layout.lists_file(layout.space("crew"))).read_text()


# ── A public wiki's visitor ──────────────────────────────────────────────────

@pytest.mark.parametrize("public", ["view", "edit"])
@pytest.mark.parametrize("members", [NARROWED, OFF, ""])
def test_a_visitor_reaches_only_the_sign_in_page(client, git_wiki_dir, monkeypatch, public, members):
    """Without everyone in the main space a visitor reaches nothing of a
    public wiki, to read or to edit, the wiki's guide neither: only the
    sign-in page."""
    monkeypatch.setattr(settings, "ENV", {"ZONE_PUBLIC": public})
    wiki = make_wiki(git_wiki_dir, monkeypatch)
    with_main(client, wiki, members)
    before = main_files(wiki)
    for path in ("/page/main/index", "/page/main/plans", "/page/main/wiki-guide", "/pages", "/search?q=" + QUERY, "/_assets/photo.png",
                 "/history/main/plans", "/edit/main/plans", "/help"):
        resp = client.get(path, headers=HOST)
        assert resp.status_code == 302 and "/login" in resp.headers["Location"], path
    resp = client.post("/api/save/main/plans", data={"content": "# Visitor\n"}, headers=HOST)
    assert resp.status_code == 302 and "/login" in resp.headers["Location"]
    assert main_files(wiki) == before


@pytest.mark.parametrize("public", ["view", "edit"])
@pytest.mark.parametrize("role", ["writes", "reads"])
def test_a_visitor_reads_a_main_space_everyone_is_in(client, git_wiki_dir, monkeypatch, public, role):
    """With everyone in it a visitor reads the main space, and the wiki's
    guide, as before; to edit only where the wiki is public to edit and
    everyone writes there: a visitor never has more than everyone's role.
    Under everyone:reads the editor's routes send them to sign in on a wiki
    public to read, and refuse them on one public to edit (CanWrite), as a
    page they read and don't write."""
    monkeypatch.setattr(settings, "ENV", {"ZONE_PUBLIC": public})
    wiki = make_wiki(git_wiki_dir, monkeypatch, f"members = everyone:{role}, admins:owns\n")
    assert SECRET in client.get("/page/main/plans", headers=HOST).data.decode()
    assert GUIDE_WORD in client.get("/page/main/wiki-guide", headers=HOST).data.decode()
    edits = public == "edit" and role == "writes"
    before = main_files(wiki)
    assert (client.post("/api/save/main/plans", data={"content": "# Visitor\n"}, headers=HOST).status_code == 200) == edits
    if not edits:
        for method, path, data in (("GET", "/edit/main/plans", None), ("POST", "/edit/main/plans", {"content": "# V\n"}),
                                   ("POST", "/new", {"slug": "main/visitors"}), ("POST", "/api/toggle-checkbox/main/plans", {"idx": "0"})):
            resp = client.open(path, method=method, data=data, headers=HOST)
            assert resp.status_code == 403 if public == "edit" else "/login" in resp.headers["Location"], path
        assert main_files(wiki) == before


# ── Who writes its first list ────────────────────────────────────────────────

def test_a_new_wiki_with_users_gets_the_first_list(no_users, client, monkeypatch, tmp_path_factory):
    """A start that makes a wiki new (no format file yet) with users writes
    the main space's file, everyone:writes and admins:owns: its users are
    in it."""
    monkeypatch.setattr(goserver, "write_main_space", lambda config: None)
    monkeypatch.setattr(settings, "USERS", {"alice": USERS["alice"]})
    # The fixture's start, without users, made its wiki: the client's next
    # request starts on a new one.
    wiki_dir = fresh_wiki(monkeypatch, tmp_path_factory.mktemp("new"), {layout.page(layout.MAIN, "plans"): "# Plans\n"})
    assert not (wiki_dir / layout.member_list("main")).exists()
    sign_in(client, "alice")
    assert client.get("/page/main/plans", headers=HOST).status_code == 200
    assert (wiki_dir / layout.member_list("main")).read_text() == "members = everyone:writes, admins:owns\n"


def test_the_first_user_set_in_the_browser_is_in_it(no_users, client, wiki_dir, monkeypatch):
    """The first user set at /setup, in a wiki that ran without users, is in
    the main space from the first page they open."""
    (wiki_dir / MAIN_DIR / "plans.md").write_text("# Plans\n")
    client.get("/page/main/plans", headers=HOST)   # the wiki runs, without users
    resp = client.post("/setup", data={"username": "alice", "password": "correct horse", "again": "correct horse"},
                       headers=HOST)
    assert resp.status_code == 303
    assert (wiki_dir / layout.member_list("main")).read_text() == "members = everyone:writes, admins:owns\n"
    assert until(lambda: client.get("/page/main/plans", headers=HOST).status_code == 200)
