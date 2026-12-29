"""A public wiki (ZONE_PUBLIC in the deployment's settings;
docs/spec/security.md, Public wikis): whoever isn't signed in, a visitor,
reads the shared pages (view) or edits them too (edit), and nothing else: no
task, no note, no private page, no upload, rename or delete.

Every route Zonewiki registers is asked here without a session
(test_every_route_is_a_visitors_or_closed): one that answers a visitor must
be on the lists below, which must be the server's own (visitorRoutes,
visitorEdits), so a route opens to visitors only by a change to both."""

import json
import os
import re
import subprocess
from pathlib import Path

import pytest

from tests import layout
from tests import settings
from tests.conftest import bare, HOST, tick_fields, write_page
from tests.semantic import make_index

REPO = Path(__file__).resolve().parent.parent

# What no answer to a visitor may hold: alice's private page, and the tasks.
SECRET = "quokkaflute"          # in alice's private page and her private task
TASKWORD = "zebracorn"          # in the shared task: its title, description, comment, tag
TASK_ID = "5ba7ed00-0000-4000-8000-000000000001"
MINE_ID = "a11ce000-0000-4000-8000-000000000001"

USERS = {"alice": ("alice-pw", "alice-token"), "bob": ("bob-pw", "")}

# What a visitor reaches, as go/internal/web/server.go lists it (test_the_lists_are_the_servers).
VISITOR = {
    "GET /{$}", "GET /page/{slug...}", "GET /api/page-preview/{slug...}",
    "GET /pages", "GET /api/pages-list", "GET /api/pages", "GET /folder/{path...}",
    "GET /search", "GET /api/search",
    "GET /history/{slug...}", "GET /revision/{rest...}", "GET /diff/{rest...}",
    "GET /_assets/{path...}", "GET /uploads/main/{file}", "GET /view/uploads/main/{file}", "GET /api/version",
    "GET /help", "GET /help/{name...}", "GET /help/screenshots/{file}",
}
# And besides, where visitors edit.
EDITS = {
    "GET /edit/{slug...}", "POST /api/save/{slug...}", "POST /api/page-hash/{slug...}",
    "GET /new", "POST /new", "POST /api/preview", "POST /api/toggle-checkbox/{slug...}",
}
# What needs no login in any wiki (authExempt): the login's own pages, the
# browser code, the healthcheck, /mcp, OAuth's calls and /git/ (a space's
# clone), which want a token.
NO_LOGIN = {
    "GET /login", "POST /login", "POST /logout", "GET /setup", "POST /setup", "GET /signup", "POST /signup",
    "GET /password/forgot", "POST /password/forgot",
    "GET /welcome/{token}", "POST /welcome/{token}", "GET /api/health", "GET /public/{path...}", "/mcp",
    "GET /.well-known/oauth-protected-resource", "GET /.well-known/oauth-protected-resource/mcp",
    "GET /.well-known/oauth-authorization-server", "POST /oauth/register", "POST /oauth/token",
    "POST /oauth/revoke", "GET /git/{repo...}", "POST /git/{repo...}",
}


def git(wiki, *args):
    return subprocess.run(["git", *args], cwd=wiki, capture_output=True, text=True, check=True,
                          env=settings.GIT_ENV).stdout.strip()


def task(id, title, tags):
    return {"id": id, "title": title, "description": f"{title} for [[garden]]\n\n- [ ] Step", "tags": tags,
            "start_date": None, "due_date": "2026-01-01", "created_at": "2026-01-01T10:00:00", "closed_at": None,
            "wont_do": False, "keep": False, "last_done": None, "sort_order": None, "recurrence": None,
            "spawned_from": None, "history": [],
            "comments": [{"id": "c0ffee01", "at": "2026-01-02T10:00", "by": "alice", "text": title}]}


@pytest.fixture()
def wiki(git_wiki_dir, monkeypatch):
    """A wiki with users: shared pages (one with a task list and a task
    reference, an old top-level note), an upload, a shared task in a pinned
    list; alice's private page and private task."""
    monkeypatch.setattr(settings, "USERS", dict(USERS))
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"role": "admin"}})
    w = git_wiki_dir
    write_page(w, "main/index", "# Home\n\nWelcome. See [[garden]].\n")
    write_page(w, "main/garden",
        f"# Garden\n\nBeds and paths.\n\n- [ ] water\n\n[[tasks: list=shop]]\n\nSee [[task:{TASK_ID[:8]}]] and "
        "[[~/alice/home/diary]].\n\n## Later\n\nMore.\n")
    write_page(w, "main/2026-01-01_10-00-00_old-note", "# Old note\n\nFrom before users.\n")
    write_page(w, "main/wiki-guide", "# Guide\n\nHow this wiki is kept.\n")
    (w / layout.uploads()).mkdir(exist_ok=True)
    (w / layout.uploads(name="plan.png")).write_bytes(b"png")
    write_page(w, "~/alice/home/diary", f"# Diary {SECRET}\n\n{SECRET} about the [[garden]].\n")
    (w / layout.tasks(layout.own("alice"))).mkdir(exist_ok=True)
    (w / layout.tasks_file(layout.own("alice"))).write_text(json.dumps([task(MINE_ID, f"Mine {SECRET}", ["shop"])]) + "\n")
    (w / layout.lists_file()).write_text('{"lists": [{"name": "shop"}], "pinned": ["shop"]}\n')
    (w / layout.list_dir(layout.MAIN, "shop")).mkdir(parents=True)
    (w / layout.tasks_file(list="shop")).write_text(
        json.dumps([{**task(TASK_ID, f"Buy {TASKWORD}", [TASKWORD]), "list": "shop"}]) + "\n")
    git(w / layout.MAIN, "add", "-A")
    git(w / layout.MAIN, "commit", "-q", "-m", "A wiki")
    git(w / layout.own("alice"), "add", "-A")
    git(w / layout.own("alice"), "commit", "-q", "-m", "A wiki")
    return w


@pytest.fixture(params=["view", "edit"])
def mode(request, wiki, monkeypatch):
    monkeypatch.setattr(settings, "ENV", {"ZONE_PUBLIC": request.param})
    return request.param


@pytest.fixture()
def view(wiki, monkeypatch):
    monkeypatch.setattr(settings, "ENV", {"ZONE_PUBLIC": "view"})


@pytest.fixture()
def edit(wiki, monkeypatch):
    monkeypatch.setattr(settings, "ENV", {"ZONE_PUBLIC": "edit"})


def to_login(resp):
    return resp.status_code == 302 and resp.headers["Location"].startswith("/login?next=")


def text(resp):
    return resp.get_data(as_text=True)


# ── Every route ──────────────────────────────────────────────────────────────

def routes():
    source = "".join(p.read_text() for p in (REPO / "go" / "internal" / "web").glob("*.go") if not p.name.endswith("_test.go"))
    return set(re.findall(r'HandleFunc\("([^"]+)"', source))


def request_for(route, wiki):
    """A request that reaches the route: its method and a path with every
    part filled in."""
    method, _, path = route.rpartition(" ")
    sha = git(wiki / layout.MAIN, "rev-parse", "HEAD")
    for part, value in (("{$}", ""), ("{slug...}", "garden"), ("{rest...}", f"garden/{sha}"), ("{path...}", "plan.png"),
                        ("{id}", TASK_ID), ("{cid}", "c0ffee01"), ("{name}", "bob"), ("{token}", "nosuchtoken"),
                        ("{user}", "alice"), ("{group}", "dev"), ("{space}", "~alice"), ("{sub}", "journal"), ("{file}", "photo.png"), ("{task}", TASK_ID), ("{name...}", "tasks")):
        path = path.replace(part, value)
    assert "{" not in path, route
    return method or "POST", path


@pytest.mark.guard
def test_the_lists_are_the_servers():
    """VISITOR and EDITS are go/internal/web/server.go's visitorRoutes and visitorEdits,
    and every route on a list exists."""
    source = (REPO / "go/internal/web/server.go").read_text()
    for name, expected in (("visitorRoutes", VISITOR), ("visitorEdits", EDITS)):
        block = re.search(r"var %s = map\[string\]bool\{(.*?)\n\}" % name, source, re.S).group(1)
        assert set(re.findall(r'"([^"]+)": true', block)) == expected, name
    assert (VISITOR | EDITS | NO_LOGIN) - routes() == set(), "listed routes that don't exist"
    assert VISITOR & EDITS == set() and (VISITOR | EDITS) & NO_LOGIN == set()


@pytest.mark.guard
def test_the_spec_lists_the_visitors_routes():
    """The table of What a visitor reaches (docs/spec/security.md) names the
    path of every route in VISITOR and EDITS, and no other: a route's
    /page/{slug...} is /page/… there, and / is GET /{$}. The table names no
    methods, so a visitor who only views has GET routes alone."""
    assert not [route for route in VISITOR if not route.startswith("GET ")]
    spec = (REPO / "docs/spec/security.md").read_text()
    section = spec.split("### What a visitor reaches\n")[1].split("\n### ")[0]
    for mode, routes_of in (("`view` and `edit`", VISITOR), ("`edit` only", EDITS)):
        row = next(line for line in section.splitlines() if line.startswith(f"| {mode} |"))
        paths = {re.sub(r"\{[^}]+\}", "…", route.split()[1].replace("{$}", "")) for route in routes_of}
        assert set(re.findall(r"`(/[^`]*)`", row)) == paths, mode


def test_every_route_is_a_visitors_or_closed(client, wiki, mode):
    """Without a session, a route answers only if it is a visitor's (in this
    mode) or needs no login anywhere; every other sends to the login page."""
    open_now = VISITOR | (EDITS if mode == "edit" else set())
    for route in sorted(routes() - NO_LOGIN):
        method, path = request_for(route, wiki)
        resp = client.open(path, method=method, headers=HOST)
        if route in open_now:
            assert not to_login(resp), f"{route}: a visitor's, but it sends to the login page"
        else:
            assert to_login(resp), f"{route} answers a visitor with {resp.status_code}: list it, or close it"


def test_nothing_changes_for_a_visitor_of_a_wiki_to_read(client, wiki, view):
    """Every route asked as a visitor with a write's method: the wiki's
    files and its history stay as they were."""
    def state():
        # A task file as what it holds: Zonewiki writes it in its own layout when it starts.
        return {p.relative_to(wiki).as_posix(): json.loads(p.read_bytes()) if p.suffix == ".json" else p.read_bytes()
                for p in wiki.rglob("*") if p.is_file() and ".git" not in p.relative_to(wiki).parts
                and not p.relative_to(wiki).as_posix().startswith(".zone/")}

    def heads():
        # Every space's repository with its HEAD: a visitor's commit in any space shows.
        return {dot.parent.relative_to(wiki).as_posix(): git(dot.parent, "rev-parse", "HEAD")
                for dot in wiki.rglob(".git") if dot.parent != wiki}
    client.get("/page/main/index", headers=HOST)
    before, head = state(), heads()
    for route in sorted(routes() - NO_LOGIN):
        method, path = request_for(route, wiki)
        if method == "GET":
            continue
        for kwargs in ({"data": {"content": "# Changed\n", "slug": "made", "name": "made", "new_name": "moved", **tick_fields("- [ ] water")}},
                       {"json": {"title": "Made", "ids": [TASK_ID], "text": "x", "completed": True}}):
            client.open(path, method=method, headers=HOST, **kwargs)
    assert state() == before and heads() == head


# ── What a visitor reads ─────────────────────────────────────────────────────

READS = [
    "/page/main/index", "/page/main/garden", "/page/main/2026-01-01_10-00-00_old-note", "/page/~/alice/home/diary", "/page/main/nosuchpage",
    "/api/page-preview/main/garden", "/api/page-preview/~/alice/home/diary",
    "/api/page-preview/main/garden?card=1", "/api/page-preview/~/alice/home/diary?card=1",
    "/pages", "/api/pages", "/api/pages-list", "/folder/", "/folder/spaces/~/alice", "/folder/spaces",
    f"/search?q={TASKWORD}", f"/search?q={SECRET}", "/search?q=garden", "/search?q=shop",
    f"/api/search?q={TASKWORD}", f"/api/search?q={SECRET}", "/api/search?q=garden", "/api/search?q=buy",
    "/history/main/garden", "/history/~/alice/home/diary", "/revision/main/garden/{sha}", "/diff/main/garden/{sha}",
    "/revision/~/alice/home/diary/{sha}", "/diff/~/alice/home/diary/{sha}",
    "/revision/main/_tasks/tasks.json/{sha}", "/diff/main/_tasks/tasks/{sha}", "/history/main/_tasks/tasks",
    "/_assets/plan.png", "/uploads/main/plan.png", "/api/version", "/",
    "/uploads/~alice/photo.png",
]


@pytest.mark.parametrize("path", READS)
def test_a_visitor_reads_no_task_and_no_private_page(client, wiki, mode, path):
    folder = layout.own("alice") if "alice" in path else layout.MAIN
    resp = client.get(path.replace("{sha}", git(wiki / folder, "rev-parse", "HEAD")), headers=HOST)
    body = text(resp)
    # The query a search echoes is the visitor's own word, not the wiki's.
    for word in (SECRET, TASKWORD):
        echoed = f"q={word}" in path
        assert body.count(word) == (body.count(word) if echoed else 0), f"{word} in {path}"
        if echoed:
            assert "Buy " + TASKWORD not in body and "Diary" not in body and "Mine" not in body
    assert TASK_ID not in body and MINE_ID not in body and "Buy" not in body
    if layout.own("alice") in path or layout.tasks() in path or path == "/folder/spaces":
        assert resp.status_code in (400, 404), path


def test_a_page_without_its_tasks(client, wiki, mode):
    page = text(client.get("/page/main/garden", headers=HOST))
    assert "Beds and paths." in page and "Later" in page
    assert "tasks-app" not in page and "tasks-initial" not in page and "[[tasks:" not in page   # no task list
    assert "Linked tasks" not in page and 'class="task-ref task-ref-missing"' in page   # the reference names nothing
    assert 'data-visitor="1"' in page
    assert '<a class="btn top-signin" href="/login?next=%2Fpage%2Fmain%2Fgarden" title="Sign in">' in page
    assert 'data-module="wiki"' in page
    for gone in ('data-module="tasks"', 'data-module="notes"', 'data-module="private"', "uncommitted-badge",
                 'action="/logout"', "signout-user", "module-menu", 'data-team="1"', "data-user=", "data-tasks-tags"):
        assert gone not in page, gone
    # The old note is a page like any other: nothing to move it with.
    note = text(client.get("/page/main/2026-01-01_10-00-00_old-note", headers=HOST))
    assert "From before users." in note and "Move to wiki" not in note
    # The page list has the pages, not the views that want an account.
    slugs = {p["slug"] for p in client.get("/api/pages-list", headers=HOST).get_json()}
    assert {"main/index", "main/garden"} <= slugs and not {"/tasks", "/notes", "_deleted"} & slugs
    assert not any(s.startswith("spaces/") for s in slugs)


def test_a_wiki_to_read_offers_no_edit(client, wiki, view):
    page = text(client.get("/page/main/garden", headers=HOST))
    assert 'href="/edit/main/garden"' not in page and "read-only" in page and 'data-action="rename"' not in page
    assert to_login(client.get("/edit/main/garden", headers=HOST))
    assert to_login(client.post("/api/save/main/garden", data={"content": "# Mine now\n"}, headers=HOST))
    assert "Beds and paths." in (wiki / "main/garden.md").read_text()


# ── What a visitor writes, where visitors edit ───────────────────────────────

def test_a_visitor_edits_and_makes_pages_as_anonymous(client, wiki, edit):
    page = text(client.get("/page/main/garden", headers=HOST))
    assert 'href="/edit/main/garden"' in page
    assert 'data-action="rename"' not in page and 'data-action="delete"' not in page
    editor = text(client.get("/edit/main/garden", headers=HOST))
    assert 'id="editor-textarea"' in editor and "Beds and paths." in editor
    for gone in ('data-action="rename"', 'data-action="delete"', 'id="page-delete-dialog"', "tasks-app", "task-settings-modal"):
        assert gone not in editor, gone
    # An auto-save, then Done: committed, by anonymous.
    held = client.post("/api/page-hash/main/garden", headers=HOST).json["file_hash"]
    assert client.post("/api/save/main/garden", data={"content": "# Garden\n\nNew beds.\n"}, headers=HOST).status_code == 200
    # The editor's question whether the page changed: the page as it is now.
    assert client.post("/api/page-hash/main/garden", query_string={"hash": held}, headers=HOST).json["content"] == "# Garden\n\nNew beds.\n"
    assert (wiki / "main/garden.md").read_text() == "# Garden\n\nNew beds.\n"
    resp = client.post("/api/save/main/garden", data={"done": "1", "content": "# Garden\n\nNew beds, new paths.\n"}, headers=HOST)
    assert resp.status_code == 200 and resp.get_json()["done"]
    assert git(wiki / layout.MAIN, "log", "-1", "--format=%an <%ae> %s") == "anonymous <anonymous@zone> Update main/garden"
    assert git(wiki / layout.MAIN, "status", "--porcelain", "--", "garden.md") == ""
    # A new page.
    resp = client.post("/new", data={"slug": "Compost heap", "in": "main"}, headers=HOST)
    assert resp.status_code == 302 and resp.headers["Location"] == "/edit/main/compost-heap"
    assert (wiki / "main/compost-heap.md").exists()
    assert git(wiki / layout.MAIN, "log", "-1", "--format=%an %s") == "anonymous Create main/compost-heap"
    # A box ticked on a page.
    (wiki / "main/boxes.md").write_text("# Boxes\n\n- [ ] one\n")
    assert client.post("/api/toggle-checkbox/main/boxes", data=tick_fields("- [ ] one"), headers=HOST).status_code == 200
    assert "- [x] one" in (wiki / "main/boxes.md").read_text()
    # Its history names anonymous (and not who made the page), and the next visitor reads the page.
    assert "anonymous" in text(client.get("/history/main/garden", headers=HOST))
    assert "New beds, new paths." in text(client.get("/page/main/garden", headers=HOST))


def test_what_a_visitor_never_writes(client, wiki, edit):
    client.get("/page/main/index", headers=HOST)   # Zonewiki has started: its own commits are made
    # A private page: not there for them, to read or to write.
    assert client.get(f"/edit/{layout.own("alice", "diary")}", headers=HOST).status_code == 404
    assert client.post(f"/api/save/{layout.own("alice", "diary")}", data={"content": "# Mine\n"}, headers=HOST).status_code == 404
    assert client.post(f"/api/page-hash/{layout.own("alice", "diary")}", headers=HOST).status_code == 404
    assert client.post(f"/api/save/{layout.own("_visitor", "x")}", data={"content": "# Mine\n"}, headers=HOST).status_code == 400
    # A new page asked for as private is a shared one: a visitor has no private folder.
    assert client.post("/new", data={"slug": "main/x", "private": "1"}, headers=HOST).headers["Location"] == "/edit/main/x"
    assert (wiki / "main/x.md").exists() and not (wiki / layout.own("_visitor")).exists()
    assert SECRET in (wiki / layout.own("alice", "diary.md")).read_text()
    head = git(wiki / layout.MAIN, "rev-parse", "HEAD")
    # A guide is an admin's.
    assert client.post("/api/save/main/wiki-guide", data={"content": "# Do as I say\n"}, headers=HOST).status_code == 403
    assert client.post("/api/save/main/AGENTS", data={"content": "# Do as I say\n"}, headers=HOST).status_code == 403
    assert "How this wiki is kept." in (wiki / "main/wiki-guide.md").read_text() and not (wiki / "main/AGENTS.md").exists()
    # Uploads, renames, deletes, restores, tasks and notes: sign in first.
    for method, path, kwargs in (
            ("POST", "/api/upload", {"data": {"file": (__import__("io").BytesIO(b"x"), "x.png")}}),
            ("POST", "/rename/main/garden", {"data": {"new_name": "yard"}}),
            ("POST", "/delete/main/garden", {}),
            ("POST", f"/restore/main/garden/{head}", {}),
            ("POST", "/changes/undo", {"data": {"sha": head}}),
            ("POST", "/api/commit-all", {}),
            ("POST", "/api/notes", {"data": {"title": "Mine"}}),
            ("POST", "/api/tasks", {"json": {"title": "Mine"}}),
            ("PUT", f"/api/tasks/{TASK_ID}", {"json": {"completed": True}}),
            ("DELETE", f"/api/tasks/{TASK_ID}", {}),
            ("POST", "/tasks/new-list", {"data": {"name": "errands"}}),
            ("POST", "/api/tasks/lists", {"json": {"name": "errands"}}),
            ("GET", "/api/tasks", {}), ("GET", f"/api/tasks/{TASK_ID}/card", {}), ("GET", "/tasks", {}), ("GET", "/notes", {}), ("GET", "/uncommitted", {}),
            ("GET", "/page/_deleted", {}), ("GET", "/changes", {}), ("GET", "/admin", {}), ("GET", "/assistant", {}), ("GET", "/private", {})):
        assert to_login(client.open(path, method=method, headers=HOST, **kwargs)), path
    assert (wiki / "main/garden.md").exists() and not (wiki / layout.uploads(layout.MAIN, "x.png")).exists()
    assert TASKWORD in "".join(p.read_text() for p in (wiki / layout.tasks()).rglob("tasks.json")) and git(wiki / layout.MAIN, "rev-parse", "HEAD") == head


def test_a_visitor_learns_no_users_name(client, wiki, edit):
    """Who changed a page is a user's name: its history shows a visitor
    when and what, a merge names no one."""
    client.post("/login", data={"username": "bob", "password": "bob-pw"}, headers=HOST)
    client.post("/api/save/main/garden", data={"done": "1", "content": "# Garden\n\nBob's beds.\n"}, headers=HOST)
    assert git(wiki / layout.MAIN, "log", "-1", "--format=%an") == "bob"
    client.post("/logout", headers=HOST)
    history = text(client.get("/history/main/garden", headers=HOST))
    assert history.count("hist-row") >= 2 and "bob" not in history and "hist-by" not in history
    # A save from a text the page no longer has: merged, or refused, without a name.
    from tests.conftest import content_hash
    resp = client.post("/api/save/main/garden", data={"content": "# Garden\n\nMine.\n", "merge": "1",
                                                 "file_hash": content_hash("# Garden\n\nOld.\n")}, headers=HOST)
    assert "bob" not in text(resp)
    # Their own change says anonymous.
    client.post("/api/save/main/garden", data={"done": "1", "content": "# Garden\n\nA visitor's beds.\n"}, headers=HOST)
    assert "anonymous" in text(client.get("/history/main/garden", headers=HOST))


def test_a_visitors_search_names_no_user_either(client, wiki, edit):
    """A search result says who changed its page last, and to a visitor as
    a page's history does: that an assistant did, or a visitor, but no
    user's name."""
    def meta(slug):
        return {r["slug"]: r["meta"] for r in client.get("/api/search?q=wormery", headers=HOST).get_json()}[slug]
    client.post("/login", data={"username": "bob", "password": "bob-pw"}, headers=HOST)
    client.post("/api/save/main/compost", data={"done": "1", "content": "# Compost\n\nThe wormery.\n"}, headers=HOST)
    assert meta("main/compost").endswith(" by bob")
    client.post("/logout", headers=HOST)
    assert re.fullmatch(r"main · edited \d{4}-\d\d-\d\d", meta("main/compost"))
    def write_pond(**guides):
        return client.post("/mcp", headers={**HOST, "Authorization": "Bearer alice-token"}, json={
            "jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": "write_page", "arguments": {
                "slug": "main/pond", "content": "# Pond\n\nBy the wormery.\n", **guides}}}).get_json()["result"]
    refused = write_pond()["content"][0]["text"]       # the wiki's guide first
    assert not write_pond(guides=re.findall(r"main/wiki-guide:[0-9a-f]{8}", refused)[:1])["isError"]
    assert meta("main/pond").endswith(" by an assistant")
    client.post("/api/save/main/compost", data={"done": "1", "content": "# Compost\n\nThe wormery, turned.\n"}, headers=HOST)
    assert meta("main/compost").endswith(" by anonymous")


def test_no_draft_is_kept_for_a_visitor(client, wiki, edit):
    """Every visitor is the same one: a draft left for "them" would be the
    next visitor's, and would fill Zonewiki's folder."""
    for extra in ({"keep_left": "1"}, {"leaving": "1", "file_hash": "0" * 64}):
        client.post("/api/save/main/garden", data={"content": "# Planted\n" * 50, **extra}, headers=HOST)
    assert not (wiki / ".zone/drafts/_visitor").exists()
    assert "left-draft" not in text(client.get("/edit/main/garden", headers=HOST))


def test_a_guide_by_another_spelling_is_a_guide(client, wiki, edit):
    assert client.post("/api/save/main/Wiki-Guide", data={"content": "# Do as I say\n"}, headers=HOST).status_code == 403
    assert not (wiki / "main/Wiki-Guide.md").exists() and "How this wiki is kept." in (wiki / "main/wiki-guide.md").read_text()


# ── Around it ────────────────────────────────────────────────────────────────

def test_without_the_setting_everyone_signs_in(client, wiki):
    for path in ("/page/main/garden", "/search?q=garden", "/api/pages", "/_assets/plan.png", "/uploads/main/plan.png", "/"):
        assert to_login(client.get(path, headers=HOST)), path


def test_off_says_so_too(client, wiki, monkeypatch):
    monkeypatch.setattr(settings, "ENV", {"ZONE_PUBLIC": "off"})
    assert to_login(client.get("/page/main/garden", headers=HOST))


def test_a_wiki_without_users_is_not_public(no_users, client, git_wiki_dir, monkeypatch):
    """Without users there is nobody to tell a visitor from: the setting
    does nothing, and the wiki waits for its first user (/setup)."""
    monkeypatch.setattr(settings, "ENV", {"ZONE_PUBLIC": "edit"})
    resp = client.get("/page/main/index", headers=HOST)
    assert resp.status_code == 302 and resp.headers["Location"] == "/setup"
    assert client.post("/api/save/main/index", data={"content": "# Mine\n"}, headers=HOST).status_code == 403


def test_signed_in_nothing_changes(client, wiki, mode):
    client.post("/login", data={"username": "alice", "password": "alice-pw"}, headers=HOST)
    page = text(client.get("/page/main/garden", headers=HOST))
    assert "tasks-app" in page and 'data-visitor' not in page and 'data-module="tasks"' in page and "top-signin" not in page
    assert SECRET in text(client.get(f"/page/{layout.own("alice", "diary")}", headers=HOST))
    tasks = client.get("/api/tasks", headers=HOST).get_json()
    assert {bare(t["id"]) for t in tasks} == {TASK_ID, MINE_ID}
    assert client.post("/rename/main/garden", data={"new_name": "main/yard"}, headers=HOST).status_code == 302
    assert (wiki / "main/yard.md").exists()
    assert git(wiki / layout.MAIN, "log", "-1", "--format=%an", "--", "yard.md") == "alice"   # her diary's link: Zonewiki's, after
    # Signed out again: a visitor.
    client.post("/logout", headers=HOST)
    assert 'data-visitor="1"' in text(client.get("/page/main/yard", headers=HOST))
    assert to_login(client.get("/api/tasks", headers=HOST))


# ── A visitor's search is of what they are shown ─────────────────────────────

QUERIES = ["zebrinx", "beta gamma", "alpha", "alpha beta", "quokkas", "welcome", "beds", "garden", "zebrinxa", "buy",
           '"alpha beta"', "-beta alpha", "note"]


def found(client, q):
    """What a search for q answers, through both doors: the API's results
    whole, and the search page's cards (link, title, line, excerpt)."""
    api = client.get("/api/search", query_string={"q": q}, headers=HOST).get_json()
    page = text(client.get("/search", query_string={"q": q}, headers=HOST))
    cards = re.findall(r'<div class="search-result-card">\s*<a href="([^"]*)">(.*?)</a>\s*'
                       r'<span class="result-meta">(.*?)</span>\s*<p>(.*?)</p>', page, re.S)
    assert len(cards) == len(api), q
    return api, cards


def slugs(client, q):
    """The pages a search for q finds, in order; both doors agree."""
    api, cards = found(client, q)
    pages = [r["slug"] for r in api if r.get("type") != "task"]
    assert [href.split("?")[0].split("#")[0] for href, *_ in cards if href.startswith("/page/")] == ["/page/" + s for s in pages]
    return pages


def put(path, content, seconds):
    """A file written on disk, its time moved on so that Zonewiki takes it for changed."""
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(content)
    at = path.stat().st_mtime_ns + seconds * 1_000_000_000
    os.utime(path, ns=(at, at))


def test_a_visitors_search_takes_nothing_from_what_they_are_not_shown(client, wiki, mode):
    """Search ranks by how many pages and tasks hold a word, and matches a
    typo only when no word starts as it was typed: with the shared tasks
    (and the pages that say a task's title) counted for a visitor, their
    results told, word by word, what the tasks hold. A visitor finds what a
    wiki holding only what they are shown gives, and a page is theirs from
    the moment it loses its task reference until it has one again."""
    shop, garden = wiki / layout.tasks_file(layout.MAIN, "shop"), wiki / "main/garden.md"
    put(wiki / "main/z.md", "# Zed\n\nzebrina quokkas\n", 0)
    put(wiki / "main/a.md", "# Ay\n\nalpha beta\n", 0)
    put(wiki / "main/b.md", "# Bee\n\nalpha gamma\n", 0)
    # The tasks say a word that starts as the typo does, and one of the two
    # words three times; garden, which refers to a task, says alpha.
    tasks = [{**task(TASK_ID, f"Buy {TASKWORD}", [TASKWORD]), "list": "shop"}]
    for i, title in enumerate(["Zebrinxa plan", "Beta one", "Beta two", "Beta three"]):
        tasks.append({**task(f"5ba7ed00-0000-4000-8000-00000000001{i}", title, []), "list": "shop"})
    put(shop, json.dumps(tasks) + "\n", 1)
    with_ref = garden.read_text() + "\nalpha alpha beds.\n"
    put(garden, with_ref, 1)

    assert slugs(client, "zebrinx") == ["main/z"]            # by the typo: no word a visitor is shown starts so
    assert slugs(client, "beta gamma") == ["main/a", "main/b"]    # a tie, in the pages' order
    assert slugs(client, "beds") == [] and slugs(client, "alpha") == ["main/a", "main/b"]
    full = {q: found(client, q) for q in QUERIES}

    # Who sees the tasks finds by them, as before.
    client.post("/login", data={"username": "bob", "password": "bob-pw"}, headers=HOST)
    api, _ = found(client, "zebrinx")
    assert [r.get("task_id") for r in api] == ["5ba7ed00-0000-4000-8000-000000000010"]   # the prefix, so no typo's match
    assert slugs(client, "beta gamma") == ["main/b", "main/a"]    # beta is in four docs, gamma in one
    assert slugs(client, "beds") == ["main/garden"]
    client.post("/logout", headers=HOST)
    assert {q: found(client, q) for q in QUERIES} == full

    # The page without its reference is a visitor's, with all its words…
    put(garden, with_ref.replace(f"[[task:{TASK_ID[:8]}]]", "the list"), 2)
    assert slugs(client, "beds") == ["main/garden"] and sorted(slugs(client, "alpha")) == ["main/a", "main/b", "main/garden"]
    # …and with it again, nothing of it is.
    put(garden, with_ref, 3)
    assert {q: found(client, q) for q in QUERIES} == full

    # The wiki holding only what a visitor is shown: no task, no page that
    # refers to one, nothing private. Every answer is the same.
    put(shop, "[]\n", 2)
    garden.unlink()
    (wiki / layout.own("alice", "diary.md")).unlink()
    put(wiki / layout.tasks_file(layout.own("alice")), "[]\n", 2)
    assert {q: found(client, q) for q in QUERIES} == full


def related(client, slug):
    page = text(client.get(f"/page/main/{slug}", headers=HOST))
    start = page.find('id="related"')
    return set(re.findall(r'href="/page/main/([^"]+)"', page[start:page.find("</section>", start)])) if start >= 0 else set()


def test_related_tells_a_visitor_nothing_of_a_task(client, wiki, view, monkeypatch):
    """With semantic search, a page that refers to a task is as close to
    other pages as its task's title makes it: to a visitor it is related to
    nothing, and nothing to it."""
    put(wiki / "main/golf.md", "# Golf\n\nNotes on the course.\n", 0)
    put(wiki / "main/plan.md", f"# Plan\n\nSee [[task:{TASK_ID[:8]}]].\n", 0)
    put(wiki / layout.tasks_file(layout.MAIN, "shop"),
        json.dumps([{**task(TASK_ID, "Werkstatt Mechaniker Bremsen", []), "list": "shop"}]) + "\n", 1)
    index = make_index()
    index.sync()
    monkeypatch.setattr(settings, "SEMANTIC", index)
    assert related(client, "golf") == set() and related(client, "plan") == set()
    client.post("/login", data={"username": "bob", "password": "bob-pw"}, headers=HOST)
    assert "plan" in related(client, "golf") and "golf" in related(client, "plan")


def test_vectors_made_with_a_tasks_title_tell_a_visitor_nothing(client, wiki, view, monkeypatch):
    """The semantic index follows the pages after they are saved, so a
    page's vectors can be of its text before the last save. Those of a text
    with a task's title in it are no visitor's, though the page as it is now
    refers to no task: it is found by what it says now, or not at all."""
    plan = wiki / "main/plan.md"
    put(wiki / "main/golf.md", "# Golf\n\nNotes on the course.\n", 0)
    put(plan, f"# Plan\n\nSee [[task:{TASK_ID[:8]}]].\n", 0)
    put(wiki / layout.tasks_file(layout.MAIN, "shop"),
        json.dumps([{**task(TASK_ID, "Werkstatt Mechaniker Bremsen", []), "list": "shop"}]) + "\n", 1)
    index = make_index()
    index.sync()
    monkeypatch.setattr(settings, "SEMANTIC", index)
    assert slugs(client, "car repair") == ["main/golf"] and related(client, "golf") == set()
    # Saved without its reference, and not embedded again yet.
    put(plan, "# Plan\n\nSee the list.\n", 2)
    assert "Werkstatt" not in text(client.get("/page/main/plan", headers=HOST))
    assert slugs(client, "car repair") == ["main/golf"]
    assert related(client, "golf") == set() and related(client, "plan") == set()
    # Embedded again, it is what it says now: nothing of a car.
    index.sync()
    assert slugs(client, "car repair") == ["main/golf"]
    assert related(client, "golf") == set() and related(client, "plan") == set()


def test_a_page_with_a_task_reference_is_no_visitors_related(client, wiki, view, monkeypatch):
    """A page that refers to a task shows a visitor no Related and is offered
    to one as Related by nothing, going by the page as it is now: also while
    its vectors are still those of its text before the reference came, which
    say nothing of a task."""
    plan = wiki / "main/plan.md"
    put(wiki / "main/golf.md", "# Golf\n\nNotes on the course.\n", 0)
    put(plan, "# Plan\n\nWerkstatt, Mechaniker.\n", 0)
    index = make_index()
    index.sync()
    monkeypatch.setattr(settings, "SEMANTIC", index)
    assert related(client, "golf") == {"plan"} and related(client, "plan") == {"golf"}
    # Saved with a reference, and not embedded again yet.
    put(plan, f"# Plan\n\nWerkstatt, Mechaniker, see [[task:{TASK_ID[:8]}]].\n", 2)
    assert related(client, "plan") == set()
    assert related(client, "golf") == set()
    client.post("/login", data={"username": "bob", "password": "bob-pw"}, headers=HOST)
    assert related(client, "golf") == {"plan"} and related(client, "plan") == {"golf"}


def test_mcp_wants_its_token_as_ever(client, wiki, mode):
    call = {"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": "search_tasks", "arguments": {}}}
    assert client.post("/mcp", json=call, headers=HOST).status_code == 401
    resp = client.post("/mcp", json=call, headers={**HOST, "Authorization": "Bearer alice-token"})
    assert resp.status_code == 200 and TASKWORD in text(resp)
    # A file by its token still works; without one, an upload is a visitor's: none.
    assert to_login(client.post("/api/upload", data={"file": (__import__("io").BytesIO(b"x"), "y.png")}, headers=HOST))


def test_the_login_page_comes_back_to_the_page(client, wiki, view):
    resp = client.post("/login?next=%2Fpage%2Fmain%2Fgarden", data={"username": "bob", "password": "bob-pw"}, headers=HOST)
    assert resp.status_code == 302 and resp.headers["Location"] == "/page/main/garden"


def test_a_session_the_browser_dropped_leaves_no_space_names_on_a_public_wiki(client, wiki, mode):
    """The session cookie runs out in the browser after 30 days, the spaces
    opened last (zone-recent-spaces, a year) name made spaces the next
    person on the browser, a visitor, may not be in: their first request
    clears it there too, as on a wiki without visitors, and a visitor's
    pages set nothing of it."""
    client.set_cookie("zone-recent-spaces", "hiring")
    client.set_cookie("zone-tasks-place", "list:hiring/todo")
    assert client.get("/page/main/garden", headers=HOST).status_code == 200
    assert client.get_cookie("zone-recent-spaces") is None and client.get_cookie("zone-tasks-place") is None
    client.get("/page/main/garden", headers=HOST)
    assert client.get_cookie("zone-recent-spaces") is None
