"""What one user does to one space in an epoch, drawn at random: Epoch(rng) is a
plan for tests/crash/record.py. One request at a time, so what the wiki holds
after an answer is what that answer promised: each mark says what its operation
changed, read from the disk (tests/crash/ledger.py). Every text holds a token
of its own.

A thing that is wrong before any cut (a 500, a dropped connection without a
kill, an answer whose text isn't on disk, a refusal that changed something, a
start that fails) goes into the mark as `wrong`."""

import http.client
import io
import os
import random
import re
import subprocess
import threading
import time
from pathlib import Path

from tests import settings
from tests.crash.ledger import COMMIT, DRAFT, PERSONS, PLACE, REMOVED, SAFE, VERSION, look
from tests.crash.record import Session
from tests.crash.trace import HarnessError

HOST = {"Host": "localhost:5000"}
TOKEN = "crash-token-of-the-tester"
LIST = "chores"
LOOSE = 190         # objects of the base: a start packs from 200
PAUSE = 42.0        # seconds: over the age limit

WEIGHTS = {"save": 8, "autosave": 6, "new": 4, "append": 4, "delete": 3, "restore": 3,
           "make_task": 5, "change_task": 5, "close_task": 4, "delete_task": 2, "upload": 5,
           "edit_in_place": 3, "edit_safely": 3, "remove_by_hand": 1, "commit_by_hand": 3,
           "commit_then_save": 5, "commit_all": 1}


def set_up(wiki: Path) -> None:
    """The settings every server on wiki gets."""
    settings.ZONE_DATA = wiki
    settings.MCP_TOKEN = TOKEN


def git(repo: Path, *args: str) -> subprocess.CompletedProcess:
    """A git that only looks: it takes no lock and writes no index."""
    return subprocess.run(["git", "-C", str(repo), "-c", "safe.directory=*", "-c", "core.quotepath=off", *args],
                          capture_output=True, env={**os.environ, "GIT_OPTIONAL_LOCKS": "0"}, timeout=60)


def uncommitted(wiki: Path, space: str = "main") -> list[str]:
    """The files git has otherwise in the space's newest version."""
    r = git(wiki / space, "status", "--porcelain=v1", "-z", "-uall", "--no-renames")
    if r.returncode:
        raise HarnessError(f"git status in {space}: {r.stderr.decode(errors='replace').strip()[:300]}")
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

    def make_task(self, title: str):
        return self.post("/api/tasks", json={"title": title, "list": LIST})

    def upload(self, name: str, data: bytes):
        return self.post("/api/upload", data={"file": (io.BytesIO(data), name), "page": "main/index"},
                         content_type="multipart/form-data")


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
    another (client's is the part-th): pages, a list with tasks, an upload, and
    nearly the loose objects a start packs. One server makes fewer commits than
    it packs after. Whether it is done."""
    user = User(client, random.Random(part), f"zqt-base{part}")
    if not part:
        _good(user.post("/tasks/new-list", data={"name": LIST}))
        for _ in range(4):
            _good(user.make_task(user.token()))
        _good(user.upload("base.bin", random.Random(0).randbytes(5000)))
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
        # The saved note and git tell times by the second. Work at a machine's
        # pace puts a person's commit into the second of a save, which people
        # seldom do: in most epochs it stands alone in its second.
        self.apart = rng.random() < 0.75
        self.paused = rng.random() < 0.15
        self.many = rng.random() < 0.1          # over 50 commits in one run: packing by their number
        self.run = 0
        self.ends = ""

    def __call__(self, s: Session) -> None:
        self.s, self.wiki = s, Path(settings.ZONE_DATA)
        self.user = User(s.client, self.rng, self.prefix)
        self.there, self.open = look(self.wiki), uncommitted(self.wiki)
        self.gone: set[str] = set()     # pages deleted here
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

    def do(self, name: str, how: str, act, token: str = "", kill: float | None = None, **more):
        """One operation and its mark. act gives an answer, or anything else
        where it isn't a request. token: what its change must hold. kill: the
        server is killed that long after the operation began."""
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
        ended = None if "lost" in box else s.length()
        slept = "lost" in box and kill is None and "ZONE_IDLE_EXIT" in settings.ENV
        if slept and isinstance(box["lost"], ConnectionRefusedError):
            raise Slept     # nothing was sent
        if kill is not None:
            s.settle()
        there, opened = look(self.wiki), uncommitted(self.wiki)
        did = [[*thing, "\n".join(there[thing]) if thing in there else None]
               for thing in sorted(there.keys() | self.there.keys()) if there.get(thing) != self.there.get(thing)]
        mark = {"name": name, "how": how, "run": self.run, "begun": began, "ended": ended, "did": did, "open": opened, **more}
        answer = box.get("got")
        if hasattr(answer, "status_code"):
            mark["status"] = answer.status_code
        if wrong := self._wrong(name, answer, box.get("lost"), did, token, kill):
            if not slept:
                mark["wrong"] = wrong
        self.there, self.open = there, opened
        s.marks.append(mark)
        if slept:
            raise Slept
        return answer

    @staticmethod
    def _wrong(name: str, answer, lost, did: list, token: str, kill: float | None) -> str:
        if lost:
            return "" if kill is not None else f"{name} got no answer: {type(lost).__name__}: {lost}"[:1500]
        if not hasattr(answer, "status_code"):
            return ""
        if answer.status_code >= 500:
            return f"{name} was answered {answer.status_code}: {answer.get_data(as_text=True)[:500]}"
        if refused(answer):
            return f"{name} was refused ({answer.status_code}) and changed {[d[:2] for d in did]}" if did else ""
        if len(did) > 1:
            return f"{name} changed more than its own: {[d[:2] for d in did]}"
        if token and not any(token in (d[2] or "") for d in did):
            return f"{name} was answered {answer.status_code}, and its text isn't on disk"
        return ""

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

        self.do("start", "", begin)
        if self.stopped:
            self.s.marks[-1]["wrong"] = "the server didn't start"
        return not self.stopped

    def end(self, how: str) -> None:
        self.ends = how
        if how == "kill":
            if self.rng.random() < 0.7:     # while it works
                self.one(kill=self.rng.uniform(0, 0.15))
            else:
                self.do("kill", "", lambda: self.s.kill(group=self.rng.random() < 0.5))
                self.s.settle()
        elif how == "idle":     # commits the drafts by itself
            self.do("idle exit", COMMIT, self.s.idle)
        else:
            self.do("stop", COMMIT, self.s.stop)

    # Operations.

    def pages(self) -> list[str]:
        return [name.removesuffix(".md") for kind, name in self.there if kind == "page" and name != "main/index.md"]

    def tasks(self) -> list[str]:
        return [task for kind, task in self.there if kind == "task"]

    def one(self, kill: float | None = None) -> None:
        """One operation drawn; with kill one that is a request."""
        while True:
            what = self.rng.choices(list(WEIGHTS), list(WEIGHTS.values()))[0]
            if kill is not None and what in ("edit_in_place", "edit_safely", "remove_by_hand", "commit_by_hand", "commit_then_save"):
                continue
            if getattr(self, what)(kill):
                return

    def _page(self) -> str:
        pages = self.pages()
        return self.rng.choice(pages) if pages else "main/first"

    def save(self, kill, page: str = "") -> bool:
        page, token = page or self._page(), self.user.token()
        text = self.user.text(token)
        self.do("save", VERSION, lambda: self.user.save(page, text), token, kill)
        return True

    def autosave(self, kill) -> bool:
        page, token = self._page(), self.user.token()
        text = self.user.text(token)
        self.do("autosave", DRAFT, lambda: self.user.autosave(page, text), token, kill)
        return True

    def new(self, kill) -> bool:
        token = self.user.token()
        name = "n" + token.strip(".").removeprefix("zqt-")
        folder = self.rng.choice(("", "", "deep/", f"{name}/er/"))
        if self.rng.random() < 0.3:     # the dialog's: a heading alone, its name the token
            self.do("new", VERSION, lambda: self.user.post("/new", data={"slug": f"main/{folder}{name}"}), kill=kill)
        else:
            text = self.user.text(token)
            self.do("new", VERSION, lambda: self.user.save(f"main/{folder}{name}", text), token, kill)
        return True

    def append(self, kill) -> bool:
        page, token = self._page(), self.user.token()
        self.do("append", VERSION, lambda: self.user.append(page, token), token, kill)
        return True

    def delete(self, kill) -> bool:
        if len(self.pages()) < 4:
            return False
        page = self._page()
        self.do("delete", VERSION, lambda: self.user.post(f"/delete/{page}"), kill=kill)
        self.gone.add(page)
        return True

    def restore(self, kill) -> bool:
        gone = sorted(self.gone - set(self.pages()))
        if not gone:
            return False
        page = self.rng.choice(gone)
        self.do("restore", VERSION, lambda: self.user.restore(page), kill=kill)
        return True

    def make_task(self, kill) -> bool:
        token = self.user.token()
        self.do("make task", VERSION, lambda: self.user.make_task(token), token, kill)
        return True

    def _change(self, name: str, kill, token: str = "", **fields) -> bool:
        if not (tasks := self.tasks()):
            return False
        task = self.rng.choice(tasks)
        self.do(name, VERSION, lambda: self.user.client.put(f"/api/tasks/{task}", json=fields, headers=HOST), token, kill)
        return True

    def change_task(self, kill) -> bool:
        token = self.user.token()
        return self._change("change task", kill, token, **{self.rng.choice(("title", "description")): token})

    def close_task(self, kill) -> bool:
        return self._change("close task", kill, completed=self.rng.random() < 0.8)

    def delete_task(self, kill) -> bool:
        if len(tasks := self.tasks()) < 2:
            return False
        task = self.rng.choice(tasks)
        self.do("delete task", VERSION, lambda: self.user.client.delete(f"/api/tasks/{task}", headers=HOST), kill=kill)
        return True

    def upload(self, kill) -> bool:
        name = self.user.token().strip(".") + ".bin"
        data = self.rng.randbytes(self.rng.choice((1, 100, 4096, 5000, 60_000, 300_000)))
        self.do("upload", VERSION, lambda: self.user.upload(name, data), kill=kill)
        return True

    def edit_in_place(self, kill=None) -> bool:
        return self._by_hand(False)

    def edit_safely(self, kill=None) -> bool:
        return self._by_hand(True)

    def _by_hand(self, safely: bool, page: str = "") -> bool:
        page, token = page or self._page(), self.user.token()
        text = self.user.text(token).encode()
        self.do("edit by hand", SAFE if safely else PLACE, lambda: self.s.write(f"{page}.md", text, safely), token)
        return True

    def remove_by_hand(self, kill=None) -> bool:
        if len(self.pages()) < 4:
            return False
        page = self._page()
        self.do("delete by hand", REMOVED, lambda: self.s.delete(f"{page}.md"))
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
        sha = self.do("commit by hand", PERSONS, lambda: self.s.commit(name, "by hand", self.synced), synced=self.synced)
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
            token = self.user.token()
            text = self.user.text(token)
            self.do("autosave", DRAFT, lambda: self.user.autosave(page, text), token)
        if self.rng.random() < 0.5:
            self.do("commit file", COMMIT, lambda: self.user.post("/api/commit-file", json={"filepath": f"{page}.md"}))
        else:
            self.commit_all(None)
        return self.save(None, page)
