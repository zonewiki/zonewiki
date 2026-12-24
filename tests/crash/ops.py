"""What one user does to a wiki of several spaces in an epoch, drawn at random: Epoch(rng) is a
plan for tests/crash/record.py. One request at a time, so what the wiki holds
after an answer is what that answer promised: each mark says what its operation
changed, read from the disk (tests/crash/ledger.py). Every text holds a token
of its own.

What an operation wants to change is said before it is sent, and what it did is
held against that: a kill leaves its own thing whole or as it was, and a start,
a stop, a kill or a commit changes no page, upload or task (deployment.md
"Which writes are synced"). That a killed one's change has no commit yet is
allowed, and asked by O6. A killed move between spaces may be there in part, and
the next start finishes it or finds that nothing happened (spaces.md "What the
space it left keeps"). The two readers (tests/crash/spaces.py) only are members
here: who sees what is asked after a cut.

A thing that is wrong before any cut (that, a 500, a dropped connection without
a kill, a refusal that changed something, a start that fails, an exit with an
error) goes into the mark as `wrong`."""

import hashlib
import html
import http.client
import io
import json
import os
import random
import re
import subprocess
import threading
import time
from pathlib import Path

from tests import settings
from tests.crash.ledger import (COMMIT, DRAFT, PERSONS, PLACE, REMOVED, SAFE, VERSION, Want, address, beyond, gives, look, places,
                                space_of)
from tests.crash.record import Session
from tests.crash.spaces import ADMIN, READERS, stands, task_space
from tests.crash.trace import HarnessError

HOST = {"Host": "localhost:5000"}
TOKEN = "crash-token-of-the-tester"
LIST = "chores"
LOOSE = 190         # objects of the base: a start packs from 200
PAUSE = 42.0        # seconds: over the age limit

WEIGHTS = {"save": 8, "autosave": 6, "new": 4, "append": 4, "delete": 3, "restore": 3,
           "make_task": 5, "change_task": 5, "close_task": 4, "delete_task": 2, "upload": 5,
           "edit_in_place": 3, "edit_safely": 3, "remove_by_hand": 1, "commit_by_hand": 3,
           "commit_then_save": 5, "commit_all": 1,
           "move_page": 7, "move_folder": 3, "move_task": 5, "members": 5, "make_space": 2, "close_space": 1, "reopen_space": 2}
BY_HAND = ("edit_in_place", "edit_safely", "remove_by_hand", "commit_by_hand", "commit_then_save")
MADE = {"dev": f"bob, carol:reads, {ADMIN}:owns", "ops": f"carol, {ADMIN}:owns"}   # the base's spaces but main


def set_up(wiki: Path) -> None:
    """The settings every server on wiki gets."""
    settings.ZONE_DATA = wiki
    settings.MCP_TOKEN = TOKEN
    settings.USERS = {ADMIN: (settings.TEST_PASSWORD, ""), **{user: (password, "") for user, password in READERS.items()}}


def git(repo: Path, *args: str) -> subprocess.CompletedProcess:
    """A git that only looks: it takes no lock and writes no index."""
    return subprocess.run(["git", "-C", str(repo), "-c", "safe.directory=*", "-c", "core.quotepath=off", *args],
                          capture_output=True, env={**os.environ, "GIT_OPTIONAL_LOCKS": "0"}, timeout=60)


class GitFault(HarnessError):
    """git can't read a repository Zonewiki left. By itself no fault of the
    harness: whoever asks says what it means."""


def all_uncommitted(wiki: Path) -> list[str]:
    return [name for space in places(wiki) if (wiki / space / ".git").is_dir() for name in uncommitted(wiki, space)]


def uncommitted(wiki: Path, space: str = "main") -> list[str]:
    """The files git has otherwise in the space's newest version."""
    r = git(wiki / space, "status", "--porcelain=v1", "-z", "-uall", "--no-renames")
    if r.returncode:
        raise (GitFault if r.returncode > 0 else HarnessError)(
            f"git status in {space} ended with {r.returncode}: {r.stderr.decode(errors='replace').strip()[:300]}")
    return sorted(f"{space}/{line[3:]}" for line in r.stdout.decode(errors="replace").split("\0") if line)


class User:
    """The requests, on any client. The names are WEIGHTS'."""

    def __init__(self, client, rng: random.Random, prefix: str):
        self.client, self.rng, self.prefix, self.count = client, rng, prefix, 0

    def token(self) -> str:
        self.count += 1
        return f"{self.prefix}-{self.count}."

    def text(self, token: str) -> str:
        """A page's text: some over a page of the file system, so that it can
        be cut inside."""
        lines = self.rng.choice((0, 0, 0, 3, 150, 600))
        return f"# Page\n\n{token}\n" + "".join(f"line {n} of {token}\n" for n in range(lines))

    def post(self, path: str, **more):
        return self.client.post(path, headers=HOST, **more)

    def save(self, page: str, text: str):
        return self.post(f"/edit/{page}", data={"content": text, "summary": "s"})

    def autosave(self, page: str, text: str):
        return self.post(f"/api/save/{page}", data={"content": text})

    def append(self, page: str, text: str):
        ask = {"jsonrpc": "2.0", "id": 1, "method": "tools/call",
               "params": {"name": "append_to_page", "arguments": {"slug": page, "content": text}}}
        return self.client.post("/mcp", json=ask, headers={**HOST, "Authorization": f"Bearer {TOKEN}"})

    def restore(self, page: str):
        """The deleted page's Restore, as its page offers it; None: it doesn't."""
        shown = self.client.get(f"/page/{page}", headers=HOST).get_data(as_text=True)
        offered = re.search(r'"(/restore-deleted/[^"]+)"', shown)
        return offered and self.post(offered[1])

    def make_task(self, title: str, space: str = "main"):
        return self.post("/api/tasks", json={"title": title, "list": address(space, LIST)})

    def make_list(self, space: str):
        return self.post("/tasks/new-list", data={"name": LIST, **({} if space == "main" else {"for": f"group:{space}"})})

    def upload(self, name: str, data: bytes, space: str = "main"):
        return self.post("/api/upload", data={"file": (io.BytesIO(data), name), "page": f"{space}/index"},
                         content_type="multipart/form-data")

    def asked(self, path: str, data: dict):
        """The answer to a request that asks first: its question's page."""
        r = self.post(path, data=data)
        there = r.headers.get("Location", "")
        return self.client.get(there, headers=HOST) if "rename_name=" in there or "move_to=" in there else r


def yes_of(r) -> str:
    """The yes a question's page sends, "" for none."""
    if r.headers.get("Content-Type", "").startswith("application/json"):
        return (r.get_json(silent=True) or {}).get("confirm") or ""
    said = re.search(r'name="confirmed" value="([^"]*)"', r.get_data(as_text=True))
    return html.unescape(said[1]) if said else ""


def shows(space: str, name: str) -> str:
    """How a page's text shows an upload of the space."""
    return f"](/_assets/{name})" if space == "main" else f"](/spaces/{space}/_assets/{name})"


def refused(r) -> bool:
    """Whether an answer says that nothing was written: an error, the editor
    again for a conflict, or an assistant's isError."""
    if r.status_code >= 400 or "conflict=1" in r.headers.get("Location", ""):
        return True
    if r.headers.get("Content-Type", "").startswith("application/json"):
        said = r.get_json(silent=True)
        return isinstance(said, dict) and ("error" in said or bool((said.get("result") or {}).get("isError"))
                                           if isinstance(said.get("result") or {}, dict) else False)
    return False


def make_base(wiki: Path, client, part: int) -> bool:
    """The wiki every epoch begins with, made by servers on it, one after
    another (client's is the part-th): the spaces main and MADE, each with
    pages, a list with tasks and an upload its first page shows, and in main
    nearly the loose objects a start packs. One server makes fewer commits than
    it packs after. Whether it is done."""
    user = User(client, random.Random(part), f"zqt-base{part}")
    if not part:
        for space, members in MADE.items():
            _good(user.post("/spaces", data={"name": space, "title": "", "members": members}))
        for n, space in enumerate(("main", *MADE)):
            _good(user.make_list(space))
            for _ in range(2 if n else 4):
                _good(user.make_task(user.token(), space))
            _good(user.upload(f"base{n or ''}.bin", random.Random(n).randbytes(5000), space))
            for page in ("a", "deep/b", "deep/c") if n else ("shown",):
                _good(user.save(f"{space}/{page}", user.text(user.token()) + f"\n![x{shows(space, f'base{n or str()}.bin')}\n"))
    for n in range(35):
        if int(git(wiki / "main", "count-objects").stdout.split()[0]) >= LOOSE:
            return True
        _good(user.save(f"main/p{n % 8}", user.text(user.token())))
    return False


def _good(r) -> None:
    if refused(r):
        raise HarnessError(f"the base's {r.request.path} was answered {r.status_code}: {r.get_data(as_text=True)[:300]}")


class Slept(Exception):
    """An idle server exited before the next request reached it, as it may."""


class Epoch:
    """A plan: runs of the server with operations, each ended by a stop, a
    kill or an idle exit. ends: how the last one ended ("kill": judged as it
    lies)."""

    def __init__(self, rng: random.Random, prefix: str):
        self.rng, self.prefix = rng, prefix
        self.synced = rng.random() < 0.8        # git by hand, in all of the epoch
        # Under the repository's own user.name, as a real person's git in a
        # space takes it: Zonewiki's. Only the mark tells such a commit.
        self.own = rng.random() < 0.5
        # The saved note and git tell times by the second. Work at a machine's
        # pace puts a person's commit into the second of a save, which people
        # seldom do: in most epochs it stands alone in its second.
        self.apart = rng.random() < 0.75
        self.paused = rng.random() < 0.15
        self.many = rng.random() < 0.1          # over 50 commits in one run: packing by their number
        self.run = 0
        self.ends = ""
        self.s: Session | None = None

    def __call__(self, s: Session) -> None:
        self.s, self.wiki = s, Path(settings.ZONE_DATA)
        self.user = User(s.client, self.rng, self.prefix)
        self.there, self.open = look(self.wiki), all_uncommitted(self.wiki)
        self.cut: dict | None = None    # the move a kill stopped, until a start has answered
        self.gone: dict[str, tuple[set[str], bool]] = {}    # pages deleted here: what they held; whether answered
        self.stopped = False
        runs = 1 if self.many else self.rng.choice((1, 2, 2, 3, 4))
        for n in range(runs):
            idle = not self.many and self.rng.random() < 0.25
            if not self.start(idle):
                return
            try:
                for _ in range(55 if self.many else self.rng.randint(2, 6 if idle else 12)):
                    self.one()
            except Slept:       # end() waits for the exit, and sees that it was one
                pass
            if self.paused and n == runs // 2 and not idle:
                time.sleep(PAUSE)
                self.one()
            self.end("idle" if idle else self.rng.choice(("kill", "kill", "stop") if n < runs - 1 else ("kill", "kill", "kill", "stop")))

    # Marks.

    def do(self, name: str, how: str, act, want: Want | None = None, kill: float | None = None, **more):
        """One operation and its mark. act gives an answer, or anything else
        where it isn't a request. want: what it may change; nothing if left
        out. kill: the server is killed that long after the operation began."""
        s, began, box = self.s, self.s.length(), {}

        def ask() -> None:
            try:
                box["got"] = act()
            except (OSError, http.client.HTTPException) as e:
                box["lost"] = e
            except Exception as e:
                # Begun as the server went: the client finds none to ask.
                box["error" if kill is None else "lost"] = e

        if kill is None:
            ask()
        else:
            thread = threading.Thread(target=ask, daemon=True)
            thread.start()
            time.sleep(kill)
            s.kill(group=self.rng.random() < 0.5)
            thread.join(150)
            if thread.is_alive():
                raise HarnessError(f"{name} still waits for its answer though the server was killed")
        if "error" in box:
            raise box["error"]
        answer = box.get("got")
        if kill is not None and getattr(answer, "status_code", 0) >= 500:   # said as its git was killed beside it
            answer, box["lost"] = None, ConnectionResetError(f"answered {answer.status_code} as it was killed")
        ended = None if "lost" in box else s.length()
        slept = "lost" in box and kill is None and "ZONE_IDLE_EXIT" in settings.ENV
        if slept and isinstance(box["lost"], ConnectionRefusedError):
            raise Slept     # nothing was sent
        if kill is not None:
            s.settle()
        there, opened, fault = look(self.wiki), self.open, ""
        try:
            opened = all_uncommitted(self.wiki)
        except GitFault as e:
            fault = f"after {name}: {e}"
        did = [[*thing, "\n".join(there[thing]) if thing in there else None]
               for thing in sorted(there.keys() | self.there.keys()) if there.get(thing) != self.there.get(thing)]
        mark = {"name": name, "how": how, "run": self.run, "begun": began, "ended": ended, "did": did, "open": opened, **more}
        if hasattr(answer, "status_code"):
            mark["status"] = answer.status_code
        if wrong := self._wrong(name, answer, box.get("lost"), did, want or {}, slept or kill is not None) or fault:
            mark["wrong"] = wrong
        self.there, self.open = there, opened
        s.marks.append(mark)
        if "move" in mark and ended is None:
            self.cut = mark["move"]
        if slept:
            raise Slept
        return answer

    def _wrong(self, name: str, answer, lost, did: list, want: Want, cut: bool) -> str:
        """cut: the server was killed, or exited idle, while it was asked."""
        if lost and not cut:
            return f"{name} got no answer: {type(lost).__name__}: {lost}"[:1500]
        status = getattr(answer, "status_code", None)
        if status and status >= 500:
            return f"{name} was answered {status}: {answer.get_data(as_text=True)[:500]}"
        if status and refused(answer):
            said = beyond(did, self.there, {}, True)
            return f"{name} was refused ({status}), and {said}" if said else ""
        said = beyond(did, self.there, want, not lost)
        how = "was killed" if lost else f"was answered {status}" if status else "was done"
        return f"{name} {how}, and {said}" if said else ""

    # Runs.

    def start(self, idle: bool) -> bool:
        self.run += 1
        settings.ENV = {"ZONE_IDLE_EXIT": "2s"} if idle else {}

        def begin() -> None:
            try:
                self.s.start()
            except HarnessError as e:
                if "didn't start" not in str(e):
                    raise
                self.stopped = True

        # Each thing of a move cut short is as it was found, or as the move
        # leaves it; that they fit together is asked next.
        want = {thing: {value, *self._values(thing)} for thing, value in gives(self.cut).items()} if self.cut else {}
        self.do("start", "", begin, want)
        if self.stopped:
            self._add_wrong("the server didn't start")
        elif self.cut:
            if half := stands(self.cut, self.there):
                self._add_wrong(f"the start left a stopped move half done: {half}")
            self.cut = None
        return not self.stopped

    def _add_wrong(self, said: str) -> None:
        mark = self.s.marks[-1]
        mark["wrong"] = "; ".join(filter(None, (mark.get("wrong"), said)))

    def end(self, how: str) -> None:
        self.ends = how
        if how == "kill":
            if self.rng.random() < 0.7:     # while it works
                self.one(kill=self.rng.uniform(0, 0.15))
            else:
                def kill() -> None:
                    self.s.kill(group=self.rng.random() < 0.5)
                    self.s.settle()

                self.do("kill", "", kill)
        elif how == "idle":     # commits the drafts by itself
            if code := self.do("idle exit", COMMIT, self.s.idle):
                self._add_wrong("the idle server " + ("didn't exit in a minute" if code == "late" else f"exited with {code}"))
        elif (code := self.do("stop", COMMIT, self.s.stop)) == "late":  # killed after 5 s: the machine may be busy
            self.s.marks[-1]["late"] = True
        elif code:
            self._add_wrong(f"the server exited with {code} when stopped")

    # Operations.

    def _values(self, thing: tuple[str, str]) -> list[str | None]:
        return list(self.there.get(thing, [None]))

    def spaces(self, ended: bool = False) -> list[str]:
        """The spaces that are open, or those that are closed."""
        return [name for kind, name in sorted(self.there) if kind == "space" and self.there[kind, name][0][:1] == "["
                and json.loads(self.there[kind, name][0])[2] == ended]

    def pages(self) -> list[str]:
        its = {"main", *self.spaces()}
        return [name.removesuffix(".md") for kind, name in self.there if kind == "page" and name != "main/index.md" and space_of(name) in its]

    def tasks(self) -> list[str]:
        its = {"main", *self.spaces()}
        return [task for (kind, task), values in self.there.items() if kind == "task" and all(v[:1] == "[" and task_space(v) in its for v in values)]

    def with_list(self) -> list[str]:
        """The open spaces that have the list."""
        def has(space: str) -> bool:
            try:
                return f'"{LIST}"' in (self.wiki / space / "_tasks/lists.json").read_text(encoding="utf-8")
            except FileNotFoundError:
                return False
        return [space for space in self.spaces() if has(space)]

    def one(self, kill: float | None = None) -> None:
        """One operation drawn; with kill one that is a request."""
        while True:
            what = self.rng.choices(list(WEIGHTS), list(WEIGHTS.values()))[0]
            if kill is not None and what in BY_HAND:
                continue
            if getattr(self, what)(kill):
                return

    def _page(self) -> str:
        pages = self.pages()
        return self.rng.choice(pages) if pages else "main/first"

    def save(self, kill, page: str = "") -> bool:
        page, token = page or self._page(), self.user.token()
        text = self.user.text(token)
        self.do("save", VERSION, lambda: self.user.save(page, text), self._holds(page, text), kill)
        return True

    @staticmethod
    def _holds(page: str, *texts: str | None) -> Want:
        return {("page", f"{page}.md"): set(texts)}

    def _text(self, page: str) -> str:
        return self.there.get(("page", f"{page}.md"), [""])[0]

    def autosave(self, kill) -> bool:
        page, token = self._page(), self.user.token()
        text = self.user.text(token)
        self.do("autosave", DRAFT, lambda: self.user.autosave(page, text), self._holds(page, text), kill)
        return True

    def new(self, kill) -> bool:
        token = self.user.token()
        name, space = self._name(token), self.rng.choice(self.spaces())
        folder = self.rng.choice(("", "", "deep/", f"{name}/er/"))
        if self.rng.random() < 0.3:     # the dialog's: a heading alone, its name the token
            page = f"{space}/{folder}{name}"
            self.do("new", VERSION, lambda: self.user.post("/new", data={"slug": page}), self._holds(page, f"# {page.title()}\n\n"), kill)
        else:
            text = self.user.text(token)
            page = f"{space}/{folder}{name}"
            self.do("new", VERSION, lambda: self.user.save(page, text), self._holds(page, text), kill)
        return True

    @staticmethod
    def _name(token: str) -> str:
        return "n" + token.strip(".").removeprefix("zqt-")

    def append(self, kill) -> bool:
        page, token = self._page(), self.user.token()
        text = self._text(page).rstrip("\n") + f"\n\n{token}\n"
        self.do("append", VERSION, lambda: self.user.append(page, token), self._holds(page, text), kill)
        return True

    def delete(self, kill) -> bool:
        if len(self.pages()) < 4:
            return False
        page = self._page()
        held = self._text(page)
        self.do("delete", VERSION, lambda: self.user.post(f"/delete/{page}"), self._holds(page, None), kill)
        self.gone[page] = {held}, kill is None
        return True

    def restore(self, kill) -> bool:
        gone = sorted(page for page in self.gone.keys() - set(self.pages()) if space_of(page) in self.spaces())
        if not gone:
            return False
        page = self.rng.choice(gone)
        texts, sure = self.gone[page]
        # A killed deletion may have no version to restore from.
        self.do("restore", VERSION, lambda: self.user.restore(page), self._holds(page, *texts, *(() if sure else (None,))), kill)
        return True

    def make_task(self, kill) -> bool:
        if not (spaces := self.with_list()):
            return False
        token, space = self.user.token(), self.rng.choice(spaces)
        self.do("make task", VERSION, lambda: self.user.make_task(token, space),
                {("task", None): {json.dumps([token, "", False, address(space, LIST)])}}, kill)
        return True

    def _change(self, name: str, kill, **fields) -> bool:
        if not (tasks := self.tasks()):
            return False
        task = self.rng.choice(tasks)
        values = set()
        for value in self.there["task", task]:      # after a kill it may be in two files
            title, description, closed, its = json.loads(value)
            values.add(json.dumps([fields.get("title", title), fields.get("description", description), fields.get("completed", closed), its]))
        self.do(name, VERSION, lambda: self.user.client.put(f"/api/tasks/{task}", json=fields, headers=HOST), {("task", task): values}, kill)
        return True

    def change_task(self, kill) -> bool:
        return self._change("change task", kill, **{self.rng.choice(("title", "description")): self.user.token()})

    def close_task(self, kill) -> bool:
        return self._change("close task", kill, completed=self.rng.random() < 0.8)

    def delete_task(self, kill) -> bool:
        if len(tasks := self.tasks()) < 2:
            return False
        task = self.rng.choice(tasks)
        self.do("delete task", VERSION, lambda: self.user.client.delete(f"/api/tasks/{task}", headers=HOST), {("task", task): {None}}, kill)
        return True

    def upload(self, kill) -> bool:
        name = self.user.token().strip(".") + ".bin"
        data = self.rng.randbytes(self.rng.choice((1, 100, 4096, 5000, 60_000, 300_000)))
        page = self._page()
        space = space_of(page)
        want = {("upload", f"{space}/_assets/{name}"): {f"{len(data)} {hashlib.sha256(data).hexdigest()}"}}
        self.do("upload", VERSION, lambda: self.user.upload(name, data, space), want, kill)
        if kill is None and self.rng.random() < 0.6:    # a page shows it, so that it goes along when the page moves
            text = f"# Page\n\n{self.user.token()}\n\n![x{shows(space, name)}\n"
            self.do("save", VERSION, lambda: self.user.save(page, text), self._holds(page, text))
        return True

    # Between spaces, and who is in them. What asks first is asked by an
    # operation of its own, which changes nothing: a kill then falls into the
    # change.

    def _yes(self, name: str, ask) -> str:
        r = self.do(f"ask to {name}", "", ask)
        if not (yes := yes_of(r)):
            self._add_wrong(f"no question before the {name}: answered {r.status_code}, {r.headers.get('Location', '')} {r.get_data(as_text=True)[:300]}")
        return yes

    def _move(self, kind: str, kill, path: str, form: dict, pages: dict[str, str], to: str) -> bool:
        """pages: the files' names, old and new."""
        its, texts, uploads = space_of(next(iter(pages))), {}, {}
        for old, new in pages.items():
            text = self.there["page", old][0]
            for kind_, name in self.there:
                if kind_ == "upload" and space_of(name) == its and (link := shows(its, name.rpartition("/")[2])) in text:
                    text = text.replace(link, shows(to, name.rpartition("/")[2]))
                    uploads[f"{to}/_assets/{name.rpartition('/')[2]}"] = self.there[kind_, name][0]
            texts[new] = text
        move = {"from": its, "to": to, "pages": pages, "texts": texts, "uploads": uploads, "task": None}
        if yes := self._yes(kind, lambda: self.user.asked(path, form)):
            self.do(kind, VERSION, lambda: self.user.post(path, data={**form, "confirmed": yes}), {thing: {v} for thing, v in gives(move).items()},
                    kill, move=move)
        return True

    def _elsewhere(self, space: str) -> str:
        return self.rng.choice([s for s in self.spaces() if s != space] or [""])

    def move_page(self, kill) -> bool:
        if not self.pages() or not (to := self._elsewhere(space_of(page := self._page()))):
            return False
        new = to + page.removeprefix(space_of(page))
        if ("page", f"{new}.md") in self.there or new in self.gone or self.rng.random() < 0.5:
            new = f"{to}/{self._name(self.user.token())}"
        return self._move("move page", kill, f"/rename/{page}", {"new_name": new}, {f"{page}.md": f"{new}.md"}, to)

    def move_folder(self, kill) -> bool:
        folders = sorted({"/".join(page.split("/")[:2]) for page in self.pages() if page.count("/") > 1})
        if not folders or not (to := self._elsewhere(space_of(folder := self.rng.choice(folders)))):
            return False
        path = self._name(self.user.token())
        pages = {f"{page}.md": f"{to}/{path}{page.removeprefix(folder)}.md" for page in self.pages() if page.startswith(folder + "/")}
        return self._move("move folder", kill, f"/move-folder/{folder}", {"space": to, "path": path}, pages, to)

    def move_task(self, kill) -> bool:
        tasks = [t for t in self.tasks() if len(self.there["task", t]) == 1]
        if not tasks:
            return False
        value = self.there["task", task := self.rng.choice(tasks)][0]
        spaces = [s for s in self.with_list() if s != task_space(value)]
        if not spaces:
            return False
        its = address(self.rng.choice(spaces), LIST)
        after = json.dumps([*json.loads(value)[:3], its])
        move = {"from": task_space(value), "to": task_space(after), "pages": {}, "texts": {}, "uploads": {}, "task": [task, after]}

        def put(**more):
            return self.user.client.put(f"/api/tasks/{task}", json={"list": its, **more}, headers=HOST)

        if yes := self._yes("move task", put):
            self.do("move task", VERSION, lambda: put(confirm=yes), {("task", task): {after}}, kill, move=move)
        return True

    def _change_space(self, name: str, kill, space: str, path: str, form: dict, after: list) -> bool:
        if yes := self._yes(name, lambda: self.user.asked(path, form)):
            self.do(name, VERSION, lambda: self.user.post(path, data={**form, "confirmed": yes}), {("space", space): {json.dumps(after)}}, kill)
        return True

    def members(self, kill) -> bool:
        """A reader taken out, let in, or given another role."""
        if not (spaces := [s for s in self.spaces() if s != "main"]):
            return False
        space, user = self.rng.choice(spaces), self.rng.choice(sorted(READERS))
        entries, title, ended = json.loads(self.there["space", space][0])
        was = next((e.split(":")[1] for e in entries if e.startswith(f"{user}:")), "")
        now = self.rng.choice([r for r in ("", "", "reads", "writes") if r != was])
        entries = sorted([e for e in entries if not e.startswith(f"{user}:")] + ([f"{user}:{now}"] if now else []))
        name = "take out a member" if not now else "change a role" if was else "let in a member"
        return self._change_space(name, kill, space, f"/spaces/{space}/members", {"members": ", ".join(entries)}, [entries, title, ended])

    def make_space(self, kill) -> bool:
        space = "s" + self._name(self.user.token())[1:]
        entries = sorted([f"{ADMIN}:owns", *(f"{user}:{self.rng.choice(('reads', 'writes'))}" for user in READERS if self.rng.random() < 0.7)])
        form = {"name": space, "title": "", "members": ", ".join(entries)}
        self.do("make space", VERSION, lambda: self.user.post("/spaces", data=form), {("space", space): {json.dumps([entries, "", False])}}, kill)
        if kill is None and self.rng.random() < 0.7:
            self.do("make list", VERSION, lambda: self.user.make_list(space))
        return True

    def close_space(self, kill) -> bool:
        if len(spaces := [s for s in self.spaces() if s != "main"]) < 2:
            return False
        space = self.rng.choice(spaces)
        entries, title, _ = json.loads(self.there["space", space][0])
        return self._change_space("close space", kill, space, f"/spaces/{space}/end", {}, [entries, title, True])

    def reopen_space(self, kill) -> bool:
        if not (spaces := self.spaces(ended=True)):
            return False
        space = self.rng.choice(spaces)
        entries, title, _ = json.loads(self.there["space", space][0])
        return self._change_space("reopen space", kill, space, f"/spaces/{space}/restore", {}, [entries, title, False])

    def edit_in_place(self, kill=None) -> bool:
        return self._by_hand(False)

    def edit_safely(self, kill=None) -> bool:
        return self._by_hand(True)

    def _by_hand(self, safely: bool, page: str = "") -> bool:
        page, token = page or self._page(), self.user.token()
        text = self.user.text(token)
        self.do("edit by hand", SAFE if safely else PLACE, lambda: self.s.write(f"{page}.md", text.encode(), safely), self._holds(page, text))
        return True

    def remove_by_hand(self, kill=None) -> bool:
        if len(self.pages()) < 4:
            return False
        page = self._page()
        self.do("delete by hand", REMOVED, lambda: self.s.delete(f"{page}.md"), self._holds(page, None))
        self.gone.pop(page, None)
        return True

    def commit_by_hand(self, kill=None) -> bool:
        if not (texts := [name for name in self.open if name.endswith(".md")]):
            self.edit_safely()
            texts = [name for name in self.open if name.endswith(".md")]
        if not texts:
            return False
        name = self.rng.choice(texts)
        if self.apart:
            time.sleep(1.1)
        sha = self.do("commit by hand", PERSONS, lambda: self.s.commit(name, "by hand", self.synced, self.own), synced=self.synced, own=self.own,
                      space=space_of(name))
        self.s.marks[-1]["sha"] = sha
        if self.apart:
            time.sleep(1.1)
        return True

    def commit_all(self, kill) -> bool:
        self.do("commit all", COMMIT, lambda: self.user.post("/api/commit-all", json={}), kill=kill)
        return True

    def commit_then_save(self, kill=None) -> bool:
        """A text that lies there, committed by itself, then written over at
        once: what the due sync is for."""
        page = self._page()
        if self.rng.random() < 0.5:
            self._by_hand(self.rng.random() < 0.5, page)
        else:
            text = self.user.text(self.user.token())
            self.do("autosave", DRAFT, lambda: self.user.autosave(page, text), self._holds(page, text))
        if self.rng.random() < 0.5:
            self.do("commit file", COMMIT, lambda: self.user.post("/api/commit-file", json={"filepath": f"{page}.md"}))
        else:
            self.commit_all(None)
        return self.save(None, page)
