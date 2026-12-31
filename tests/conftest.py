"""Shared setup: a fresh temporary wiki for each test (wiki_dir,
git_wiki_dir) and Zonewiki's server on it (client: tests/goserver.py). The
browser tests (tests/e2e) build on git_wiki_dir too."""

import fcntl
import hashlib
import html
import io
import json
import os
import re
import secrets
import subprocess
import shutil
import time
import zipfile
from datetime import datetime, timedelta, timezone
from pathlib import Path

import pytest

from tests import layout, settings
from tests.goserver import GoClient, GoServer, LiveServer, binary

HOST = {"Host": "localhost:5000"}


def pytest_configure(config):
    config.addinivalue_line("markers", "guard: reads the source and says how it is written; left out of ./run.sh test in CI "
                                       "(Guards in docs/spec/testing.md)")
    # Not an xdist worker: build the server once for all (without Go, the
    # tests that need it fail; run.sh's tools image has it).
    if not hasattr(config, "workerinput") and shutil.which("go"):
        binary()


@pytest.fixture()
def wiki_dir(tmp_path, monkeypatch):
    """A fresh wiki (just index.md) that the server points at."""
    return fresh_wiki(monkeypatch, tmp_path)


def fresh_wiki(monkeypatch, path: Path, pages: dict[str, str] | None = None) -> Path:
    """A new wiki at path (main/index.md, and pages in main, by wiki rel), that the server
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
    (path / layout.uploads()).mkdir(parents=True)
    (path / layout.tasks()).mkdir()   # tests write tasks files directly
    write_page(path, layout.page(layout.MAIN, "index"), "# Home\n\nWelcome.\n")
    for rel, text in (pages or {}).items():
        write_page(path, rel, text)
    return path


@pytest.fixture()
def no_users(monkeypatch):
    """No users, not even TEST_USER, from the wiki's first start on: a test
    names it before client or git_wiki_dir (its first argument, or
    pytest.mark.usefixtures), since they start the wiki."""
    monkeypatch.setattr(settings, "USERS", {})
    monkeypatch.setattr(settings, "USER_SETTINGS", {})


@pytest.fixture()
def git_settings(monkeypatch):
    """The settings of a wiki kept in git, with no remote."""
    monkeypatch.setattr(settings, "GIT_REMOTE", "")
    monkeypatch.setattr(settings, "GIT_ENABLED", True)


@pytest.fixture()
def git_wiki_dir(wiki_dir, git_settings, tmp_path_factory):
    """wiki_dir as a git repository, as Zonewiki sets one up when it starts."""
    from tests.goserver import LiveServer, _flags, _settings
    if not LiveServer.started_as(_settings(), _flags()):   # else the test's server (client) did it at its start,
        git_setup(tmp_path_factory)                        # and a start here would stop it (one Zonewiki per folder)
    return wiki_dir


def git_setup(tmp_path_factory) -> None:
    """What Zonewiki does to the wiki when it starts (main's repository and
    first commit at the first, the task files, the format file): a server
    started and stopped, with the settings as they are now. Before it each
    space's folder that holds files and has no repository gets one
    (make_space_repo), as it would have had from the server that made the space; a
    space's folder other than main's before the wiki's first start is the
    test's mistake (the start would move it into main/)."""
    from tests.goserver import _flags, _settings
    wiki = Path(settings.ZONE_DATA)
    for folder in space_folders(wiki):
        if not started(wiki):
            raise AssertionError(f"{folder}/ is there before the wiki's first start, which would move it into main/: "
                                 "write it after the start (git_wiki_dir, client)")
        if settings.GIT_ENABLED and not (wiki / folder / ".git").exists() and space_known(wiki, folder):
            make_space_repo(wiki, folder)
    GoServer(_settings(), tmp_path_factory.mktemp("go") / "setup.log", flags=_flags()).stop()


def git_in_each(wiki: Path, *args: str) -> dict[str, str]:
    """git's output in every repository the wiki has now, by its folder:
    main's and each user's own that is there (the wiki's top is in none). A
    failed git, or no repository at all, fails the test."""
    repos = [r for r in (wiki / layout.MAIN, *sorted(wiki.glob(layout.own("*")))) if (r / ".git").exists()]
    assert repos, f"no repository in {wiki}"
    return {r.relative_to(wiki).as_posix(): subprocess.run(["git", *args], cwd=r, capture_output=True, text=True,
                                                           check=True, env=settings.GIT_ENV).stdout
            for r in repos}


def started(wiki: Path) -> bool:
    """The wiki has had its first start: its format file is there."""
    return (wiki / ".zone" / "format").exists()


def space_folders(wiki: Path) -> list[str]:
    """The folders of the wiki's spaces other than main's, by key, as they
    are on disk: each folder at the top but main/, .zone/ and ~/, and each
    in a user's folder in ~/."""
    found = []
    for e in sorted(wiki.iterdir()) if wiki.is_dir() else []:
        if not e.is_dir() or e.name in (layout.MAIN, "~") or e.name.startswith("."):
            continue
        found.append(e.name)
    users = wiki / "~"
    for u in sorted(users.iterdir()) if users.is_dir() else []:
        found += [f"~/{u.name}/{e.name}" for e in sorted(u.iterdir()) if u.is_dir() and e.is_dir()]
    return found


def space_of(rel: str) -> str:
    """The folder of the space a wiki rel is in (main, dev, ~/alice/home,
    ~/alice/shed); a rel in none (a bare slug, the old spaces/…) fails the
    test, naming the page's space."""
    parts = rel.split("/")
    folder = "/".join(parts[:3]) if parts[0] == "~" else parts[0]
    if len(parts) < (4 if parts[0] == "~" else 2) or folder.startswith(("_", ".")) \
            or folder in ("spaces", "private", "groups") or "" in parts:
        raise AssertionError(f"{rel!r} is in no space: name the page's space ({layout.page(layout.MAIN, rel)}, "
                             "layout.page(layout.space(...), ...))")
    return folder


def space_known(wiki: Path, folder: str) -> bool:
    """The settings make folder a space now: main; a personal space's of a
    user in USERS; a made or private space whose file is in .zone/spaces
    (or a group's, which the server's start writes: goserver.group_spaces)."""
    from tests.goserver import config_text, group_spaces
    parts = folder.split("/")
    if folder == layout.MAIN:
        return True
    if parts[0] == "~":
        if parts[2] == "home":
            return parts[1] in settings.USERS
        return (wiki / layout.private_space_file(parts[1], parts[2])).is_file()
    return (wiki / layout.member_list(folder)).is_file() or folder in group_spaces(config_text())


REPOS_HEADER = "# The repositories Zonewiki made: key, how, first commit. Zonewiki opens no other.\n"


def make_space_repo(wiki: Path, folder: str) -> str:
    """The space's folder with the files a test put there made a repository,
    as Zonewiki makes a space's (go/internal/spacerepo/makerepo.go
    MakeSpaceRepo); one with no files yet the server makes itself. A
    .gitignore, git init, the exclude rules, one commit of its files by
    Zonewiki ("Start this space's history", its key in a trailer), then
    its line on .zone/repos ("write"), under the list's lock as Zonewiki
    takes it. A running server that has read the space's file opens it at
    the next request; one that hasn't, once it has, within a second, or at
    once when started again (restart_on). Its first commit's sha."""
    path = wiki / folder
    path.mkdir(parents=True, exist_ok=True)
    (path / ".gitignore").touch()
    env = {**settings.GIT_ENV, "GIT_AUTHOR_NAME": "Zonewiki", "GIT_AUTHOR_EMAIL": "zonewiki@localhost",
           "GIT_COMMITTER_NAME": "Zonewiki", "GIT_COMMITTER_EMAIL": "zonewiki@localhost"}
    run = lambda *args: subprocess.run(["git", *args], cwd=path, env=env, capture_output=True, text=True,
                                       check=True).stdout.strip()
    run("init", "-q", "--template=")
    (path / ".git" / "info").mkdir(exist_ok=True)
    with open(path / ".git" / "info" / "exclude", "a", encoding="utf-8") as f:
        f.write("/.zone/*\n.*.tmp-[0-9]*\n")
    run("config", "user.email", "zonewiki@localhost")
    run("config", "user.name", "Zonewiki")
    run("add", "-A", "--", ".")
    run("commit", "-q", "--no-verify", "--allow-empty", "-m", f"Start this space's history\n\nZone-Space: {folder}")
    sha = run("rev-parse", "HEAD")
    state = wiki / ".zone"
    with open(state / "repos.lock", "a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX)
        repos = state / "repos"
        lines = repos.read_text(encoding="utf-8").splitlines() if repos.exists() else []
        kept = {ln.split("\t")[0]: ln for ln in lines if ln and not ln.startswith("#")}
        kept[folder] = f"{folder}\twrite\t{sha}"
        tmp = state / "repos.test-tmp"
        tmp.write_text(REPOS_HEADER + "".join(kept[k] + "\n" for k in sorted(kept)), encoding="utf-8")
        tmp.chmod(0o600)
        os.replace(tmp, repos)
    return sha


@pytest.fixture()
def client(wiki_dir, tmp_path_factory):
    with GoClient(tmp_path_factory.mktemp("go") / "server.log") as c:
        c.live.ensure()   # its start-up (git, the task files) before the test
        yield c


def sign_in(client, name: str):
    """The client signed in as name instead, with their password in
    settings.USERS (as the test has set them)."""
    client.post("/logout", headers=HOST)
    resp = client.post("/login", data={"username": name, "password": settings.USERS[name][0]}, headers=HOST)
    assert resp.status_code == 302, resp.data
    return client


def write_page(wiki_dir: Path, rel: str, content: str) -> Path:
    """The page at the wiki rel (layout.page: main/x, dev/x, ~/alice/home/x)
    written, not committed. A space other than main's has had the wiki's
    first start (else it would move into main/) and is a space by the
    settings; with git it gets its repository first where it has none
    (make_space_repo), so the page is a change in it, as one in main is,
    and a running server opens it (restart_on, before the page is there)."""
    folder = space_of(rel)
    if folder != layout.MAIN:
        if not started(wiki_dir):
            raise AssertionError(f"{rel} is written before the wiki's first start, which would move it into main/: "
                                 "write it after the start (git_wiki_dir, client)")
        if not space_known(wiki_dir, folder):
            raise AssertionError(f"{rel} is in {folder}/, which the settings make no space: write its file (or the "
                                 "user) first, or name the page's space")
        if settings.GIT_ENABLED and not (wiki_dir / folder / ".git").exists():
            make_space_repo(wiki_dir, folder)
            restart_on(wiki_dir)
    path = wiki_dir / f"{rel}.md"
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(content, encoding="utf-8")
    return path


def restart_on(wiki: Path) -> None:
    """The live server on the wiki, if one runs, started again, for a test
    that wrote a file of .zone/ by hand (.zone/repos, a space's file, the
    settings) and whose next request is to find it in effect: a running
    server looks at them at most once a second (people.ReloadEvery), a
    start reads them all. A test of a running server that takes up a change
    waits for that instead.

    What only the process held is gone with it (who is seen editing, the
    counts it kept, a throttle's); sessions stay."""
    live = LiveServer.running_on(str(wiki))
    if live:
        live.restart()


# The signed-in TEST_USER's inbox (their tasks in no list, kept in their
# personal space), relative to the wiki (git takes it relative to
# layout.own(TEST_USER), the space's repository).
INBOX = layout.tasks_file(layout.own(settings.TEST_USER))


def share_link(wiki: Path, target: str, by: str, folder: bool = False) -> str:
    """A share link to a page or a folder put into .zone/share-links as access
    keeps it (go/internal/access/sharelinks.go), without its maker signed in: its
    address's token. Only a server started with ZONE_SHARE_LINKS on keeps it."""
    token, kept = secrets.token_hex(32), wiki / ".zone" / "share-links"
    links = json.loads(kept.read_text()) if kept.exists() else []
    now = datetime.now(timezone.utc)
    links.append({"id": secrets.token_hex(4), "hash": "sha256:" + hashlib.sha256(token.encode()).hexdigest(), "target": target,
                  "folder": folder, "by": by, "made": (now - timedelta(hours=1)).isoformat(), "until": (now + timedelta(days=7)).isoformat(), "moving": False})
    kept.write_text(json.dumps(links))
    kept.chmod(0o600)
    return token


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


def bare(name: str) -> str:
    """A task's id alone, as its file has it, of the name the API gives it (<id>@<space>)."""
    return name.split("@", 1)[0]


def bring_in(client, *tasks, **body) -> list:
    """Import tasks (as the API or an export gave them), each into the list
    it names unless body says list; returns those added, as the API shows
    them, in that order."""
    resp = client.post("/api/tasks/import", json={"file": list(tasks), **body}, headers=HOST)
    assert resp.status_code == 200, resp.get_data(as_text=True)
    shown = {bare(t["id"]): t for path in ("/api/tasks", "/api/tasks/closed") for t in client.get(path, headers=HOST).get_json()}
    return [shown[i] for i in resp.get_json()["ids"]]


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


def append_yes(client, note: str, **form) -> str:
    """The yes Append to page's dialog sends to the question of moving the
    note into a page of another space (form: its fields), as promote_yes."""
    loc = client.post(f"/append/{note}", data=form, headers=HOST).headers.get("Location", "")
    if "append_page=" not in loc:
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
    yet (private for a page in ~/<you>/), with the embed's list settings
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
        made = client.post("/tasks/new-list", data={"name": name, "pin": "0", **({"private": "1"} if slug.startswith("~/") else {})}, **kwargs)
        ref = f"private/{name}" if slug.startswith("~/") and "/" not in name else name   # its address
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
            assert client.post("/tasks/pin-list", data={"list": ref, "pin": pin, "shown": ref}, **kwargs).status_code == 302   # it alone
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


def tick_fields(line: str, on="true") -> dict:
    """What a tick of the checkbox on `line`, there once in its text, sends:
    its key (TaskLineKeys in go/internal/mdtext/mdtext.go) and the state
    wanted (on: True or False in JSON)."""
    return {"key": content_hash(re.sub(r"\[[xX]\]", "[ ]", line, count=1))[:8], "on": on}


def section_fields(client, slug: str, section_idx: int) -> dict:
    """The editor's hidden fields for editing one section (file_hash,
    start_char, end_char), as its page has them."""
    page = client.get(f"/edit/{slug}", query_string={"section": section_idx}, headers=HOST)
    assert page.status_code == 200, f"no section {section_idx}"
    fields = dict(re.findall(r'<input type="hidden" name="(file_hash|start_char|end_char)"[^>]* value="([^"]*)"',
                             page.get_data(as_text=True)))
    assert "start_char" in fields, f"no section {section_idx}"
    return {k: html.unescape(v) for k, v in fields.items()}


def group_fields(page: str, path: str, group: str = "") -> dict:
    """The hidden fields of the page's form for path that changes a group or
    a user's groups (what it was opened for), of several (/groups/includes)
    group's; empty ones where the page has none, as for who may not."""
    for form in re.findall(rf'<form method="post" action="{re.escape(path)}"[^>]*>(.*?)</form>', page, re.S):
        fields = {k: html.unescape(v) for k, v in re.findall(r'<input type="hidden" name="([^"]+)" value="([^"]*)">', form)}
        if "new" not in fields and fields.pop("group", group) == group:
            return fields
    return {"id": "", "was": "", "was-owners": ""}


def post_group(client, path: str, data: dict):
    """POST a form that changes a group, or a user's groups, as its page has
    it now, with data typed in."""
    page = client.get("/admin/users" if path.startswith("/admin/") else "/groups", headers=HOST).get_data(as_text=True)
    return client.post(path, data={**group_fields(page, path, data.get("group", "")), **data}, headers=HOST)


def rendered(client, wiki_dir: Path, content: str, slug: str = "main/render-test") -> str:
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
