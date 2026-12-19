"""Shared setup: a fresh temporary wiki for each test (wiki_dir,
git_wiki_dir) and Zonewiki's server on it (client: tests/goserver.py). The
browser tests (tests/e2e) build on git_wiki_dir too."""

import hashlib
import html
import io
import re
import shutil
import time
import zipfile
from pathlib import Path

import pytest

from tests import layout, settings
from tests.goserver import GoClient, GoServer, binary

HOST = {"Host": "localhost:5000"}


def pytest_configure(config):
    # Not an xdist worker: build the server once for all (without Go, the
    # tests that need it fail; run.sh's tools image has it).
    if not hasattr(config, "workerinput") and shutil.which("go"):
        binary()


@pytest.fixture()
def wiki_dir(tmp_path, monkeypatch):
    """A fresh wiki (just index.md) that the server points at."""
    return fresh_wiki(monkeypatch, tmp_path)


def fresh_wiki(monkeypatch, path: Path, pages: dict[str, str] | None = None) -> Path:
    """A new wiki at path (index.md and pages, by slug), that the server
    points at from the next request on, never started: its first start
    names it with the users in the settings then (TEST_USER by default),
    or leaves it without users where a test set USERS = {} before.

    Its start's prune is not due (the mark .zone/pruned, now): a new wiki
    has nothing old to prune, yet the prune's count of what nothing
    reaches, taken while a test commits by hand, can find some, and its
    repack and prune beside that test's git add can take away the folder
    git is writing an object into (git 2.43: "unable to create temporary
    file", exit 128)."""
    monkeypatch.setattr(settings, "ZONE_DATA", path)
    path.mkdir(parents=True, exist_ok=True)
    (path / ".zone").mkdir()
    (path / ".zone/pruned").write_text(f"{int(time.time())}\n")
    (path / layout.uploads()).mkdir()
    (path / layout.tasks()).mkdir()   # tests write tasks files directly
    (path / "index.md").write_text("# Home\n\nWelcome.\n", encoding="utf-8")
    for slug, text in (pages or {}).items():
        write_page(path, slug, text)
    return path


@pytest.fixture()
def no_users(monkeypatch):
    """No users, not even TEST_USER, from the wiki's first start on: a test
    names it before client or git_wiki_dir (its first argument, or
    pytest.mark.usefixtures), since they start the wiki."""
    monkeypatch.setattr(settings, "USERS", {})
    monkeypatch.setattr(settings, "USER_SETTINGS", {})


@pytest.fixture()
def git_wiki_dir(wiki_dir, monkeypatch, tmp_path_factory):
    """wiki_dir as a git repository, as Zonewiki sets one up when it starts."""
    monkeypatch.setattr(settings, "GIT_REMOTE", "")
    monkeypatch.setattr(settings, "GIT_ENABLED", True)
    from tests.goserver import LiveServer, _flags, _settings
    if not LiveServer.started_as(_settings(), _flags()):   # else the test's server (client) did it at its start,
        git_setup(tmp_path_factory)                        # and a start here would stop it (one Zonewiki per folder)
    return wiki_dir


def git_setup(tmp_path_factory) -> None:
    """What Zonewiki does to the wiki when it starts (git init, the first
    commit, the task files, with users its format 2 and spaces): a server
    started and stopped, with the settings as they are now."""
    from tests.goserver import _flags, _settings
    GoServer(_settings(), tmp_path_factory.mktemp("go") / "setup.log", flags=_flags()).stop()


@pytest.fixture()
def client(wiki_dir, tmp_path_factory):
    with GoClient(tmp_path_factory.mktemp("go") / "server.log") as c:
        c.live.ensure()   # its start-up (git, the task files) before the test
        yield c


def write_page(wiki_dir: Path, slug: str, content: str) -> Path:
    path = wiki_dir / f"{slug}.md"
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(content, encoding="utf-8")
    return path


# The signed-in TEST_USER's inbox (their tasks in no list, kept in their
# personal space), relative to the wiki, as git commands take it.
INBOX = layout.tasks_file(layout.own(settings.TEST_USER))


def own_tasks_file(wiki: Path, name: str = "tasks.json") -> Path:
    """A file of the signed-in TEST_USER's own tasks folder: their inbox
    (tasks.json unless named; closed.json …) and their registry
    (lists.json, with their pins). Its folder is made if missing, so a test
    can write one before Zonewiki has: not for a check that Zonewiki made it."""
    path = wiki / layout.tasks(layout.own(settings.TEST_USER), name)
    path.parent.mkdir(parents=True, exist_ok=True)
    return path


def create_task(client, **kwargs):
    """POST a task (title "Test task" unless given); returns the response."""
    return client.post("/api/tasks", json={"title": "Test task", **kwargs})


def make_list(client, name: str, private: bool = False, pin: bool = False, **kwargs):
    """Make a task list as New list… does (private: the user's own), but not
    pinned (the dialog pins the list it makes: pin=True), so a test pins
    what it means to; returns the response, a redirect to the list."""
    data = {"name": name, "pin": "1" if pin else "0", **({"private": "1"} if private else {})}
    return client.post("/tasks/new-list", data=data, **kwargs)


def move_yes(client, slug: str, new: str, **form) -> str:
    """The yes the rename dialog sends to the question of moving the page
    slug to new, in another space: the name and the question's digest, as
    the dialog the first try goes back to gives it ("" where it asks none,
    or refuses). Only for a move that asks: one that doesn't is made."""
    resp = client.post(f"/rename/{slug}", data={"new_name": new, **form}, headers=HOST)
    loc = resp.headers.get("Location", "")
    if "rename_name=" not in loc:
        return ""
    m = re.search(r'name="confirmed" value="([^"]*)"', client.get(loc, headers=HOST).get_data(as_text=True))
    return html.unescape(m.group(1)) if m else ""


def promote_yes(client, note: str, **form) -> str:
    """The yes Move to wiki's dialog sends to the question of moving the note
    into another space (form: its fields), as move_yes does a rename's."""
    resp = client.post(f"/promote/{note}", data=form, headers=HOST)
    loc = resp.headers.get("Location", "")
    if "promote_to=" not in loc:
        return ""
    m = re.search(r'name="confirmed" value="([^"]*)"', client.get(loc, headers=HOST).get_data(as_text=True))
    return html.unescape(m.group(1)) if m else ""


def confirm_of(text: str) -> str:
    """The yes an assistant's refusal tells it to pass with its second try
    (confirm="name#digest"), "" for none."""
    m = re.search(r'confirm="([^"]*)"', text)
    return m.group(1) if m else ""


def put_yes(client, tid: str, body: dict, **kwargs):
    """PUT the task tid's fields; where that moves it to another space, which
    asks first (409 with the question and its confirm), again with the yes,
    as the browser does once told yes. The last response."""
    kwargs.setdefault("headers", HOST)
    resp = client.put(f"/api/tasks/{tid}", json=body, **kwargs)
    asked = resp.get_json(silent=True) or {}
    if resp.status_code == 409 and asked.get("confirm"):
        resp = client.put(f"/api/tasks/{tid}", json={**body, "confirm": asked["confirm"]}, **kwargs)
    return resp


def batch_yes(client, tasks: list, **kwargs):
    """POST batch-update; each task whose move to another space asks first
    (409 naming it) is sent again with its yes. The last response."""
    kwargs.setdefault("headers", HOST)
    tasks = [dict(t) for t in tasks]
    for _ in range(len(tasks) + 1):
        resp = client.post("/api/tasks/batch-update", json={"tasks": tasks}, **kwargs)
        asked = resp.get_json(silent=True) or {}
        if resp.status_code != 409 or not asked.get("confirm"):
            return resp
        for t in tasks:
            if t["id"] == asked.get("id"):
                t["confirm"] = asked["confirm"]
    return resp


def form_yes(client, url: str, data: dict, **kwargs):
    """POST a list dialog's form (Who sees…, Delete…, Make shared…); where it
    comes back asking (the dialog with a hidden confirm), again with that
    yes. The last response."""
    kwargs.setdefault("headers", HOST)
    resp = client.post(url, data=data, **kwargs)
    loc = resp.headers.get("Location", "")
    if resp.status_code in (302, 303) and loc.startswith("/tasks?list="):
        body = client.get(loc, **kwargs).get_data(as_text=True)
        start = body.find(f'<form method="post" action="{url}">')
        form = body[start:body.find("</form>", start)] if start >= 0 else ""
        m = re.search(r'name="confirm" value="([^"]*)"', form)
        if m:
            resp = client.post(url, data={**data, "confirm": html.unescape(m.group(1))}, **kwargs)
    return resp


def share_choice(body: str, name: str) -> str:
    """The share_to Move to space… or Make shared… sends for the name it offers
    (the name and its question's digest), "" when it isn't offered."""
    for v in re.findall(r'name="share_to" value="([^"]+)"', body):
        if html.unescape(v).split("#")[0] == name:
            return html.unescape(v)
    return ""


_EMBED_RE = re.compile(r"\[\[tasks:\s*([^\]]*)\]\]", re.I)


def tabs_of_labels(labels: str = "", limit: str = "") -> list[dict]:
    """A set of tabs as the labels= and limit= of before format 3 made it:
    Open, then Today (by:today) with the limit, named by labels (a,b; "_"
    a space, an empty entry the default name)."""
    names = [n.strip().replace("_", " ") for n in labels.split(",")] + ["", ""]
    today = {"name": names[1] or "Today", "filter": "by:today"}
    if limit:
        today["limit"] = limit
    return [{"name": names[0] or "Open", "open": "1"}, today]


def list_page(client, wiki_dir: Path, slug: str, content: str, **kwargs) -> Path:
    """write_page, and the lists the page's [[tasks: list=…]] embeds show,
    made through the routes the browser uses: each list if it isn't there
    yet (private for a page in spaces/~/<you>/), with the embed's list settings
    (view, keep, plan, new) when it was made here, its labels= and limit=
    as the list's tabs (tabs_of_labels), and pinned
    as a pin= in the embed says (pin=1; pin=default: pinned first). A list is no longer
    declared by a page nor pinned by one: pin= in the text means nothing to
    Zonewiki, it tells this helper what the test wants. Code is skipped."""
    path = write_page(wiki_dir, slug, content)
    kwargs.setdefault("headers", HOST)
    text = re.sub(r"```.*?```|`[^`\n]*`", "", content, flags=re.S)
    for m in _EMBED_RE.finditer(text):
        p = dict(w.split("=", 1) for w in m.group(1).split() if "=" in w)
        name = p.get("list", "").strip("#").lower()
        if not name:
            continue
        made = client.post("/tasks/new-list", data={"name": name, "pin": "0", **({"private": "1"} if slug.startswith("spaces/~/") else {})}, **kwargs)
        ref = f"private/{name}" if slug.startswith("spaces/~/") and "/" not in name else name   # its address
        own = {k: p[k] for k in ("view", "keep", "plan", "new") if k in p}
        fresh = "newlist_name=" not in made.headers.get("Location", "")
        if own and fresh:
            assert client.post("/api/tasks/settings", json={"list": ref, "set": own}, **kwargs).status_code == 200
        if fresh and ("labels" in p or "limit" in p):
            assert client.post("/api/tasks/settings", json={"list": ref, "was_tabs": [{"name": "Open", "open": "1"}],
                                                            "tabs": tabs_of_labels(p.get("labels", ""), p.get("limit", ""))},
                               **kwargs).status_code == 200
        if p.get("pin"):
            pin = "first" if p["pin"].lower() == "default" else "1"
            assert client.post("/tasks/pin-list", data={"list": ref, "pin": pin}, **kwargs).status_code == 302
    return path


def notes_zip(files: dict | None = None) -> bytes:
    """A zip of a folder of notes, for Import pages (POST /import): its
    files by name, text or bytes; a small Obsidian vault zipped as its
    folder ("My Vault/…", with .obsidian/) when none are given."""
    if files is None:
        files = {"My Vault/Garden.md": "# Garden\n\nSee [[Roses]] and ![[pic.png]].\n",
                 "My Vault/Roses.md": "Red ones.\n", "My Vault/pic.png": b"\x89PNG\r\n\x1a\n",
                 "My Vault/.obsidian/app.json": "{}"}
    # A fixed date, not the time it is made: the same files are the same
    # bytes, as a test's parameters must be on every xdist worker.
    out = io.BytesIO()
    with zipfile.ZipFile(out, "w", zipfile.ZIP_DEFLATED) as z:
        for name, data in files.items():
            z.writestr(zipfile.ZipInfo(name, date_time=(2026, 1, 1, 0, 0, 0)), data, zipfile.ZIP_DEFLATED)
    return out.getvalue()


def content_hash(text: str) -> str:
    """The editor's hash of a page's text (file_hash), for conflict checks."""
    return hashlib.sha256(text.encode("utf-8")).hexdigest()[:16]


def section_fields(client, slug: str, section_idx: int) -> dict:
    """The editor's hidden fields for editing one section (file_hash,
    start_char, end_char), as its page has them."""
    page = client.get(f"/edit/{slug}", query_string={"section": section_idx}, headers=HOST)
    assert page.status_code == 200, f"no section {section_idx}"
    fields = dict(re.findall(r'<input type="hidden" name="(file_hash|start_char|end_char)"[^>]* value="([^"]*)"',
                             page.get_data(as_text=True)))
    assert "start_char" in fields, f"no section {section_idx}"
    return {k: html.unescape(v) for k, v in fields.items()}


def rendered(client, wiki_dir: Path, content: str, slug: str = "render-test") -> str:
    """The HTML of a page with this text, its article only."""
    write_page(wiki_dir, slug, content)
    page = client.get(f"/page/{slug}", headers=HOST).get_data(as_text=True)
    start = page.index("<article")
    return page[page.index(">", start) + 1:page.rindex("</article>")]


def preview(client, text: str) -> str:
    """Markdown as Zonewiki renders it (the editor's preview: no page around it)."""
    return client.post("/api/preview", data=text.encode("utf-8"), headers=HOST).get_data(as_text=True)


def _link_section(client, slug: str, section_id: str) -> str:
    page = client.get(f"/page/{slug}", headers=HOST).get_data(as_text=True)
    start = page.find(f'id="{section_id}"')
    return "" if start < 0 else page[start:page.index("</section>", start)]


def backlinks(client, slug: str) -> list[str]:
    """The pages a page's Backlinks section lists, by slug."""
    return re.findall(r'<a href="/page/([^"#?]+)"', _link_section(client, slug, "backlinks"))


def task_backlinks(client, slug: str) -> list[str]:
    """The tasks a page's Linked tasks section lists, by title."""
    return [html.unescape(re.sub(r"<[^>]+>", "", t)) for t in
            re.findall(r"<a [^>]*>(.*?)</a>", _link_section(client, slug, "task-backlinks"))]
