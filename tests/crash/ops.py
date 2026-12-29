"""What is done to a wiki of several spaces in an epoch, drawn at random:
Epoch(rng) is a plan for tests/crash/record.py. One request at a time, but for
moments in half of the epochs when several write at once
(tests/crash/together.py); so what the wiki holds after an answer is what that
answer promised: each mark says what its operation
changed, read from the disk (tests/crash/ledger.py). Every text holds a token
of its own.

What an operation wants to change is said before it is sent, and what it did is
held against that: a kill leaves its own thing whole or as it was, and a start,
a stop, a kill or a commit changes no page, upload or task (deployment.md
"Which writes are synced"). That a killed one's change has no commit yet is
allowed, and asked by O6. A killed move between spaces may be there in part, and
stays so: what it left went only once its new copies were committed, and no
start changes anything of it (spaces.md "What the space it left keeps"). The two readers (tests/crash/spaces.py) write beside the
admin only in such moments; who sees what is asked after a cut.

A thing that is wrong before any cut (that, a 500, a dropped connection without
a kill, a refusal without another writer to give it a reason, or that changed
something, a start that fails, an exit with an error) goes into the mark as
`wrong`."""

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
from urllib.parse import quote

from tests import settings
from tests.crash import together
from tests.crash.ledger import (COMMIT, DRAFT, PERSONS, PLACE, REMOVED, SAFE, VERSION, Want, address, asked_as, beyond, blob, carried, copies, gives, git,
                                look, moved, places, shows, space_of, task_file)
from tests.crash.record import Session
from tests.crash.spaces import ADMIN, READERS, role_in, stands, task_space, uncommitted_copy
from tests.crash.trace import HarnessError
from tests.goserver import GoClient

HOST = {"Host": "localhost:5000"}
TOKEN = "crash-token-of-the-tester"
TOKENS = {ADMIN: TOKEN, **{user: f"crash-token-of-{user}" for user in READERS}}
CLONES = "clone = yes\n"        # the setting that opens /git/
LIST = "chores"
LOOSE = 190         # objects of the base: a start packs from 200
PAUSE = 42.0        # seconds: over the age limit
ASK = "ask to "     # begins the name of a request for the question before a change

WEIGHTS = {"save": 8, "autosave": 6, "new": 4, "append": 4, "delete": 3, "restore": 3,
           "make_task": 5, "change_task": 5, "close_task": 4, "delete_task": 2, "upload": 5, "upload_to_task": 4,
           "edit_in_place": 3, "edit_safely": 3, "remove_by_hand": 1, "commit_by_hand": 3,
           "commit_then_save": 5, "commit_all": 1,
           "move_page": 7, "move_folder": 3, "move_task": 5, "move_tasks": 3, "move_list": 3, "delete_list": 3, "rename_tag": 3, "members": 5, "make_space": 2, "close_space": 1, "reopen_space": 2, "together": 30,
           "make_private": 1, "another": 9}
ANOTHERS = ("save", "save", "autosave", "new", "delete", "upload", "move_page", "move_page")     # what a reader does alone
BY_HAND = ("edit_in_place", "edit_safely", "remove_by_hand", "commit_by_hand", "commit_then_save")
HOME, JOURNAL = f"~/{ADMIN}/home", f"~/{ADMIN}/journal"     # the admin's private spaces in the base
MADE = {"dev": f"bob, carol:reads, {ADMIN}:owns", "ops": f"carol, {ADMIN}:owns"}   # the base's spaces but main


def set_up(wiki: Path) -> None:
    """The settings every server on wiki gets."""
    settings.ZONE_DATA = wiki
    settings.MCP_TOKEN = TOKEN
    settings.CONFIG_FILE = CLONES
    settings.USERS = {ADMIN: (settings.TEST_PASSWORD, ""), **{user: (password, TOKENS[user]) for user, password in READERS.items()}}


def title_words(said: str) -> str:
    """As Zonewiki titles a page by its name (mdtext.TitleWords): each word's
    first letter in upper case, where str.title() takes one after a digit too."""
    out, start = [], True
    for c in said:
        out.append(c.title() if start else c)
        start = not (c.isalpha() or c.isdecimal() or c in "'\u2019")
    return "".join(out)


def line_of(repo: Path) -> list[list]:
    """The commits from HEAD back, each with its time, as far as git reads them."""
    return [[sha, int(at)] for sha, at in (line.split() for line in git(repo, "log", "--format=%H %ct", "HEAD").stdout.decode().splitlines())]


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

    def make_task(self, title: str, space: str = "main", name: str = LIST):
        return self.post("/api/tasks", json={"title": title, "list": asked_as(address(space, name))})

    def make_private(self, name: str):
        return self.post("/spaces", data={"name": name, "title": "", "for": "me"})

    def make_list(self, space: str, name: str = LIST):
        if space == HOME:
            return self.post("/tasks/new-list", data={"name": name, "private": "1"})
        return self.post("/tasks/new-list", data={"name": name, **({} if space == "main" else {"for": f"group:{space}"})})

    def upload(self, name: str, data: bytes, space: str = "main"):
        return self.post("/api/upload", data={"file": (io.BytesIO(data), name), "page": f"{space}/index"},
                         content_type="multipart/form-data")

    def upload_to_task(self, name: str, data: bytes, task: str):
        return self.post("/api/upload", data={"file": (io.BytesIO(data), name), "task": task}, content_type="multipart/form-data")

    def list_shown(self, space: str) -> str:
        """The space's member list as its form on Spaces was opened with it."""
        shown = self.client.get("/spaces", headers=HOST).get_data(as_text=True)
        said = re.search(rf'action="/spaces/{re.escape(space)}/members"[^>]*><input type="hidden" name="was" value="([^"]*)"', shown)
        return html.unescape(said[1]) if said else ""

    def asked(self, path: str, data: dict):
        """The answer to a request that asks first: its question's page."""
        r = self.post(path, data=data)
        there = r.headers.get("Location", "")
        return self.client.get(there, headers=HOST) if any(f"{its}=" in there for its in ASKING) else r


ASKING = ("rename_name", "move_to", "for_to", "delete_to")      # in the address of a dialog that asks


def yes_of(r, form: str = "") -> str:
    """The yes a question's page sends, "" for none. form: the address its form
    goes to, on a page of several."""
    if r.headers.get("Content-Type", "").startswith("application/json"):
        return (r.get_json(silent=True) or {}).get("confirm") or ""
    text = r.get_data(as_text=True)
    text = text.partition(f'action="{form}"')[2].partition("</form>")[0] if form else text
    said = re.search(r'name="confirm(?:ed)?" value="([^"]*)"', text)
    return html.unescape(said[1]) if said else ""


def in_both(r) -> bool:
    """Whether a move was answered as stopped, with both copies left."""
    return getattr(r, "status_code", 0) == 409 and "Moved only in part" in r.get_data(as_text=True)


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
        _good(user.make_private(JOURNAL.rpartition("/")[2]))
        for reader, password in READERS.items():
            its = User(GoClient.beside(getattr(client, "client", client)), user.rng, f"zqt-base{reader[0]}")
            its.post("/login", data={"username": reader, "password": password})
            for page in ("a", "deep/b"):
                _good(its.save(f"~/{reader}/home/{page}", its.text(its.token())))
        _good(user.save(f"{JOURNAL}/a", user.text(user.token())))
        for n, space in enumerate(("main", *MADE, HOME)):
            _good(user.make_list(space))
            for at in range(2 if n else 4):
                _good(made := user.make_task(user.token(), space))
                if not at:
                    _good(user.upload_to_task(f"zqt-base{n}t.bin", random.Random(9 + n).randbytes(5000), made.get_json()["id"]))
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


def asks_again(r) -> bool:
    """Whether a request that brought its yes is answered by the question, as
    what it was about has changed since."""
    return any(f"{its}=" in r.headers.get("Location", "") for its in ASKING)


class NotCommitted:
    """What a person's commit gives that git refused beside other writers."""


class Slept(Exception):
    """An idle server exited before the next request reached it, as it may."""


class Epoch:
    """A plan: runs of the server with operations, each ended by a stop, a
    kill or an idle exit. ends: how the last one ended ("kill": judged as it
    lies)."""
    chores, host = LIST, HOST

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
        self.several = rng.random() < 0.5       # moments with more than one writer
        self.run = 0
        self.ends = ""
        self.s: Session | None = None
        self.who = ADMIN                        # at work: whose requests are drawn

    def __call__(self, s: Session) -> None:
        self.s, self.wiki = s, Path(settings.ZONE_DATA)
        self.user = User(s.client, self.rng, self.prefix)
        self.there = look(self.wiki)
        self.users: dict[str, User] = {}        # the readers signed in on this run's server
        self.idle = False
        try:
            self.open = all_uncommitted(self.wiki)
        except GitFault:    # as a cut left it: the first start mends it
            self.open = []
        self.gone: dict[str, tuple[set[str], bool]] = {}    # pages deleted here: what they held; whether answered
        self.went: dict[str, tuple[set[str], bool]] = {}    # and those a move took to another space, by their old names
        self.stopped = False
        self.runs()

    def runs(self) -> None:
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

        if kill is None:
            self.asked(act, box, False)
        else:
            thread = threading.Thread(target=self.asked, args=(act, box, True), daemon=True)
            thread.start()
            time.sleep(kill)
            s.kill(group=self.rng.random() < 0.5)
            thread.join(150)
            if thread.is_alive():
                raise HarnessError(f"{name} still waits for its answer though the server was killed")
        if "error" in box:
            raise box["error"]
        answer = box.get("got")
        ended = None if "lost" in box else s.length()
        slept = "lost" in box and kill is None and "ZONE_IDLE_EXIT" in settings.ENV
        if slept and isinstance(box["lost"], ConnectionRefusedError):
            raise Slept     # nothing was sent
        if kill is not None:
            s.settle()
        there, (opened, fault) = look(self.wiki), self.opened(name)
        did = [[*thing, "\n".join(there[thing]) if thing in there else None]
               for thing in sorted(there.keys() | self.there.keys()) if there.get(thing) != self.there.get(thing)]
        mark = {"name": name, "how": how, "user": self.who, "run": self.run, "begun": began, "ended": ended, "did": did, "open": opened, **more}
        if hasattr(answer, "status_code"):
            mark["status"] = answer.status_code
        if wrong := self._wrong(name, answer, box.get("lost"), did, want or {}, slept or kill is not None) or fault:
            mark["wrong"] = wrong
        self.there, self.open = there, opened
        s.marks.append(mark)
        if "move" in mark and ended is None and (left := stands(mark["move"], there) or uncommitted_copy(mark["move"], self.wiki, there)):
            self._add_wrong(f"the kill left the move wrong: {left}")
        if slept:
            raise Slept
        return answer

    @staticmethod
    def asked(act, box: dict, killed: bool) -> None:
        """One request: its answer to the box as got, or as lost why there is none."""
        try:
            box["got"] = act()
        except (OSError, http.client.HTTPException) as e:
            box["lost"] = e
        except Exception as e:
            # Begun as the server went: the client finds none to ask.
            box["lost" if killed else "error"] = e
        if killed and (status := getattr(box.get("got"), "status_code", 0)) >= 500:     # said as its git was killed beside it
            del box["got"]
            box["lost"] = ConnectionResetError(f"answered {status} as it was killed")

    def opened(self, name: str) -> tuple[list[str], str]:
        """What lies uncommitted after an operation, and what is wrong where git can't say."""
        try:
            return all_uncommitted(self.wiki), ""
        except GitFault as e:
            return self.open, f"after {name}: {e}"

    # What tests/crash/together.py takes.

    def together(self, kill) -> bool:
        return self.several and not self.idle and together.draw(self, kill)

    @staticmethod
    def refused(answer) -> bool:
        return isinstance(answer, NotCommitted) or hasattr(answer, "status_code") and (refused(answer) or asks_again(answer))

    @staticmethod
    def in_both(answer) -> bool:
        return in_both(answer)

    def user_of(self, name: str) -> User:
        return self.user if name == self.who else self.users[name]

    def sign_in(self, name: str) -> None:
        """Once on each run's server."""
        if name in self.users:
            return
        client = GoClient.beside(self.s.client)
        r = self.do("sign in", "", lambda: client.post("/login", data={"username": name, "password": READERS[name]}, headers=HOST))
        if r.status_code != 302 or not client.cookies:
            self._add_wrong(f"{name}'s sign-in was answered {r.status_code}")
        self.users[name] = User(client, self.rng, f"{self.prefix}{name[0]}{self.run}")

    def commit(self, name: str):
        try:
            return self.s.commit(name, "by hand", self.synced, self.own)
        except HarnessError as e:
            if "RuntimeError: git" not in str(e):
                raise
            return NotCommitted()

    def _wrong(self, name: str, answer, lost, did: list, want: Want, cut: bool) -> str:
        """cut: the server was killed, or exited idle, while it was asked."""
        if lost and not cut:
            return f"{name} got no answer: {type(lost).__name__}: {lost}"[:1500]
        status = getattr(answer, "status_code", None)
        if status and status >= 500:
            return f"{name} was answered {status}: {answer.get_data(as_text=True)[:500]}"
        if status and refused(answer):
            if said := beyond(did, self.there, {}, True):
                return f"{name} was refused ({status}), and {said}"
            # What asks first may ask by a refusal (409); ask_yes wants its question.
            return "" if name.startswith(ASK) else f"{name} was refused ({status}), though nobody was beside it: {answer.get_data(as_text=True)[:300]}"
        said = beyond(did, self.there, want, not lost)
        how = "was killed" if lost else f"was answered {status}" if status else "was done"
        return f"{name} {how}, and {said}" if said else ""

    # Runs.

    def start(self, idle: bool) -> bool:
        self.run += 1
        self.idle, self.users = idle, {}
        settings.ENV = {"ZONE_IDLE_EXIT": "2s"} if idle else {}

        def begin() -> None:
            try:
                self.s.start()
            except HarnessError as e:
                if "didn't start" not in str(e):
                    raise
                self.stopped = True

        lines = {space: line_of(self.wiki / space) for space in places(self.wiki) if (self.wiki / space / ".git").is_dir()}
        self.do("start", "", begin)
        now = {space: {sha for sha, _ in line_of(self.wiki / space)} for space in lines}
        self.s.marks[-1]["gave_up"] = {space: gone for space, line in lines.items() if (gone := [c for c in line if c[0] not in now[space]])}
        if self.stopped:
            self._add_wrong("the server didn't start")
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

    def spaces(self, ended: bool = False) -> list[str]:
        """The shared spaces that are open and the one at work writes in, or
        those that are closed."""
        return [name for kind, name in sorted(self.there) if kind == "space" and name[0] != "~" and self.there[kind, name][0][:1] == "["
                and json.loads(self.there[kind, name][0])[2] == ended and (ended or role_in(self.who, name, self.there) in ("writes", "owns"))]

    def private(self, user: str = "") -> list[str]:
        """The user's own, or those of the one at work."""
        its = f"~/{user or self.who}/"
        return [f"{its}home", *(name for kind, name in sorted(self.there) if kind == "space" and name.startswith(its))]

    def pages(self, user: str = "") -> list[str]:
        """user: with the private ones of that user, not of the one at work."""
        its = {"main", *self.spaces(), *self.private(user)}
        return [name.removesuffix(".md") for kind, name in self.there if kind == "page" and name != "main/index.md" and space_of(name) in its]

    def tasks(self) -> list[str]:
        its = {"main", *self.spaces(), *self.private()}
        return [task for (kind, task), values in self.there.items() if kind == "task" and all(v[:1] == "[" and task_space(v) in its for v in values)]

    def with_list(self) -> list[str]:
        """The open spaces that have the list."""
        def has(space: str) -> bool:
            try:
                text = (self.wiki / space / "_tasks/lists.json").read_text(encoding="utf-8")
            except FileNotFoundError:
                return False
            return any(entry["name"] == LIST for entry in json.loads(text)["lists"])     # a pin of that name is none
        return [space for space in (*self.spaces(), *self.private()) if has(space)]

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
        name, space = self._name(token), self.rng.choice([*self.spaces(), *self.private()])
        folder = self.rng.choice(("", "", "deep/", f"{name}/er/"))
        if self.rng.random() < 0.3:     # the dialog's: a heading alone, its name the token
            page = f"{space}/{folder}{name}"
            self.do("new", VERSION, lambda: self.user.post("/new", data={"slug": page}), self._holds(page, f"# {title_words(page)}\n\n"), kill)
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
        """Of a page deleted, or moved to another space: the old name offers it
        too (navigation.md, Deleted Pages), and the page is then in both."""
        its = {**self.went, **self.gone}
        gone = sorted(page for page in its.keys() - set(self.pages()) if space_of(page) in (*self.spaces(), *self.private()))
        if not gone:
            return False
        page = self.rng.choice(gone)
        texts, sure = its[page]
        # A killed deletion or move may have no version to restore from.
        self.do("restore", VERSION, lambda: self.user.restore(page), self._holds(page, *texts, *(() if sure else (None,))), kill)
        return True

    def make_task(self, kill) -> bool:
        if not (spaces := self.with_list()):
            return False
        token, space = self.user.token(), self.rng.choice(spaces)
        self.do("make task", VERSION, lambda: self.user.make_task(token, space),
                {("task", None): {json.dumps([token, "", False, address(space, LIST)])}}, kill)
        return True

    def _change(self, name: str, kill, task: str = "", **fields) -> bool:
        if not (tasks := self.tasks()):
            return False
        task = task or self.rng.choice(tasks)
        space, address = self._copy(task)
        values = set()
        for value in self._only(task, space):       # after a kill it may be in two files
            title, description, closed, its = json.loads(value)
            changed = json.dumps([fields.get("title", title), fields.get("description", description), fields.get("completed", closed), its])
            values.add(self._beside(task, space, changed))
        self.do(name, VERSION, lambda: self.user.client.put(address, json=fields, headers=HOST), {("task", task): values}, kill)
        return True

    def _copy(self, task: str) -> tuple[str, str]:
        """One of the task's copies, by its space, and its address in the API:
        of two in two spaces each has its own (tasks.md "Two tasks of one id")."""
        its = sorted(copies(self.there["task", task]))
        space = self.rng.choice(its) if len(its) > 1 else its[0]
        return space, f"/api/tasks/{quote(self._named(task, space), safe='')}"

    def _named(self, task: str, space: str) -> str:
        return f"{task}@{space}" if len(copies(self.there["task", task])) > 1 else task

    def _only(self, task: str, space: str) -> list[str]:
        return [value for value in self.there["task", task] if task_space(value) == space]

    def _beside(self, task: str, space: str, value: str | None) -> str | None:
        """What the task holds once its copy in the space holds value: a copy
        in another space stays as it is."""
        others = [other for other in self.there["task", task] if task_space(other) != space]
        return "\n".join(sorted([*others, *([value] if value else [])], key=task_space)) or None

    def change_task(self, kill) -> bool:
        return self._change("change task", kill, **{self.rng.choice(("title", "description")): self.user.token()})

    def close_task(self, kill) -> bool:
        return self._change("close task", kill, completed=self.rng.random() < 0.8)

    def delete_task(self, kill) -> bool:
        if len(tasks := self.tasks()) < 2:
            return False
        space, address = self._copy(task := self.rng.choice(tasks))
        self.do("delete task", VERSION, lambda: self.user.client.delete(address, headers=HOST), {("task", task): {self._beside(task, space, None)}}, kill)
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

    def upload_to_task(self, kill) -> bool:
        """A task's own file, kept in the space of the task (tasks.md "A task's files")."""
        if not (tasks := self.tasks()):
            return False
        task, name = self.rng.choice(tasks), self.user.token().strip(".") + ".bin"
        space, _ = self._copy(task)
        data = self.rng.randbytes(self.rng.choice((1, 4096, 5000, 60_000)))
        want = {("upload", task_file(space, task, name)): {f"{len(data)} {hashlib.sha256(data).hexdigest()}"}}
        self.do("upload to a task", VERSION, lambda: self.user.upload_to_task(name, data, self._named(task, space)), want, kill)
        if kill is None and len(copies(self.there["task", task])) == 1 and self.rng.random() < 0.4:    # its text links it
            self._change("change task", None, task, description=f"{self.user.token()} ![x](/_tasks/files/{task}/_assets/{name})")
        return True

    # Between spaces, and who is in them. What asks first is asked by an
    # operation of its own, which changes nothing: a kill then falls into the
    # change.

    def ask_yes(self, name: str, ask, form: str = "") -> str:
        r = self.do(f"{ASK}{name}", "", ask)
        if not (yes := yes_of(r, form)):
            self._add_wrong(f"no question before the {name}: answered {r.status_code}, {r.headers.get('Location', '')} {r.get_data(as_text=True)[:300]}")
        return yes

    def _move(self, kind: str, kill, path: str, form: dict, pages: dict[str, str], to: str) -> bool:
        """pages: the files' names, old and new."""
        move, held = moved(self.there, pages, to), {old.removesuffix(".md"): self._text(old.removesuffix(".md")) for old in pages}
        if yes := self.ask_yes(kind, lambda: self.user.asked(path, form)):
            self.do(kind, VERSION, lambda: self.user.post(path, data={**form, "confirmed": yes}), {thing: {v} for thing, v in gives(move).items()},
                    kill, move=move)
            for page, text in held.items():
                self.gone.pop(page, None)
                self.went[page] = {text}, kill is None
        return True

    def _elsewhere(self, space: str) -> str:
        """Not from one private space to another: that asks nobody (spaces.md
        "Moving all of a private space's pages" says who is asked)."""
        return self.rng.choice([s for s in (*self.spaces(), *(() if space[0] == "~" else self.private())) if s != space] or [""])

    def move_page(self, kill) -> bool:
        if not self.pages() or not (drawn := self.page_to_move(self._page())):
            return False
        return self._move(drawn[0], kill, *drawn[1:])

    def page_to_move(self, page: str) -> tuple | None:
        """The page's move to a space drawn: its kind, path, form, the files'
        names and the space."""
        if not (to := self._elsewhere(space_of(page))):
            return None
        new = to + page.removeprefix(space_of(page))
        if ("page", f"{new}.md") in self.there or new in self.gone or self.rng.random() < 0.5:
            new = f"{to}/{self._name(self.user.token())}"
        return "move page", f"/rename/{page}", {"new_name": new}, {f"{page}.md": f"{new}.md"}, to

    def move_folder(self, kill) -> bool:
        folders = sorted({f"{space_of(page)}/{rest[0]}" for page in self.pages() if len(rest := page.removeprefix(space_of(page) + "/").split("/")) > 1})
        if not folders or not (to := self._elsewhere(space_of(folder := self.rng.choice(folders)))):
            return False
        path = self._name(self.user.token())
        pages = {f"{page}.md": f"{to}/{path}{page.removeprefix(folder)}.md" for page in self.pages() if page.startswith(folder + "/")}
        return self._move("move folder", kill, f"/move-folder/{folder}", {"space": to, "path": path}, pages, to)

    def move_task(self, kill) -> bool:
        tasks = [t for t in self.tasks() if len(self.there["task", t]) == 1]
        if not tasks or not (drawn := self.task_to_move(task := self.rng.choice(tasks))):
            return False
        put, move_of = drawn
        move = move_of(self.there)
        if yes := self.ask_yes("move task", put):
            self.do("move task", VERSION, lambda: put(confirm=yes), {thing: {v} for thing, v in gives(move).items()}, kill, move=move)
        return True

    def move_tasks(self, kill) -> bool:
        """Several of one space in one request, which asks for each."""
        alone = [t for t in self.tasks() if len(self.there["task", t]) == 1]
        space = task_space(self.there["task", self.rng.choice(alone)][0]) if alone else ""
        its = [t for t in alone if task_space(self.there["task", t][0]) == space]
        spaces = [s for s in self.with_list() if s != space and s[0] != "~"]
        if len(its) < 2 or not spaces:
            return False
        tasks, to = self.rng.sample(its, self.rng.randint(2, min(3, len(its)))), address(self.rng.choice(spaces), LIST)
        yes: dict[str, dict] = {}

        def put():
            r = self.user.post("/api/tasks/batch-update", json={"tasks": [{"id": t, "list": asked_as(to), **yes.get(t, {})} for t in tasks]})
            if r.status_code == 409 and (asked := r.get_json(silent=True) or {}).get("confirm"):
                yes[asked["id"]] = {"confirm": asked["confirm"]}
            return r

        if all(self.ask_yes("move tasks", put) for _ in tasks):
            self._tasks_go("move tasks", put, tasks, to, kill)
        return True

    def _tasks_go(self, name: str, act, tasks: list[str], to: str, kill) -> None:
        """to: the address of the list they go to, in another space."""
        after = {t: json.dumps([*json.loads(self.there["task", t][0])[:3], to]) for t in tasks}
        its, there = task_space(self.there["task", tasks[0]][0]), task_space(after[tasks[0]])
        uploads = {upload: value for t in tasks for upload, value in carried(self.there, t, its, there).items()}
        move = {"from": its, "to": there, "pages": {}, "texts": {}, "uploads": uploads, "tasks": after}
        self.do(name, VERSION, act, {thing: {v} for thing, v in gives(move).items()}, kill, move=move)

    def _new_list(self) -> tuple[str, str, list[str]] | None:
        """A list made with two tasks in a shared space: its space, its name, the tasks."""
        if not (spaces := self.spaces()):
            return None
        space, name, tasks = self.rng.choice(spaces), self._name(self.user.token()), []
        self.do("make list", VERSION, lambda: self.user.make_list(space, name))
        for _ in range(2):
            title = self.user.token()
            r = self.do("make task", VERSION, lambda title=title: self.user.make_task(title, space, name),
                        {("task", None): {json.dumps([title, "", False, address(space, name)])}})
            tasks.append((r.get_json(silent=True) or {}).get("id"))
        return (space, name, tasks) if all(("task", t) in self.there for t in tasks) else None

    def _list_goes(self, name: str, kill, path: str, form: dict, tasks: list[str], to: str) -> bool:
        if yes := self.ask_yes(name, lambda: self.user.asked(path, form), path):
            self._tasks_go(name, lambda: self.user.post(path, data={**form, "confirm": yes}), tasks, to, kill)
        return True

    def move_list(self, kill) -> bool:
        spaces = [s for s in self.spaces() if s != "main"]      # what goes to everyone's space may ask nobody
        if not spaces or not (made := self._new_list()):
            return False
        space, name, tasks = made
        if not (to := [s for s in spaces if s != space]):
            return False
        to = self.rng.choice(to)
        return self._list_goes("move list", kill, "/tasks/list-for", {"list": address(space, name), "for": f"group:{to}"}, tasks, address(to, name))

    def delete_list(self, kill) -> bool:
        """Its tasks go to a list of another space."""
        if not (made := self._new_list()):
            return False
        space, name, tasks = made
        if not (to := [s for s in self.with_list() if s not in (space, "main") and s[0] != "~"]):
            return False
        its = address(self.rng.choice(to), LIST)
        return self._list_goes("delete list", kill, "/tasks/delete-list", {"list": address(space, name), "to": its}, tasks, its)

    def rename_tag(self, kill) -> bool:
        """A tag two pages of two spaces list the tasks of: a commit for each space."""
        if len(spaces := [*self.spaces(), *self.private()]) < 2:
            return False
        old, new, texts = "t" + self._name(self.user.token()), "t" + self._name(self.user.token()), {}
        for space in self.rng.sample(spaces, 2):
            token = self.user.token()
            page, text = f"{space}/{self._name(token)}", f"# Page\n\n{token}\n\n[[tasks: tag={old}]]\n"
            self.do("save", VERSION, lambda page=page, text=text: self.user.save(page, text), self._holds(page, text))
            texts["page", f"{page}.md"] = {text.replace(old, new)}
        self.do("rename tag", VERSION, lambda: self.user.post("/tasks/rename", data={"tag": old, "new_name": new}), texts, kill)
        return True

    def task_to_move(self, task: str) -> tuple | None:
        """The task's move to a space drawn: the request, and the move as it is
        of what lies there."""
        # A shared task stays shared, and one in a private list may be shared (tasks.md).
        spaces = [s for s in self.with_list() if s != task_space(self.there["task", task][0]) and s[0] != "~"]
        if not spaces:
            return None
        its = address(self.rng.choice(spaces), LIST)

        def move_of(there: dict) -> dict:
            value = there["task", task][0]
            after = json.dumps([*json.loads(value)[:3], its])
            was, to = task_space(value), task_space(after)
            return {"from": was, "to": to, "pages": {}, "texts": {}, "uploads": carried(there, task, was, to), "tasks": {task: after}}

        def put(**more):
            return self.user.client.put(f"/api/tasks/{task}", json={"list": asked_as(its), **more}, headers=HOST)

        return put, move_of

    def _change_space(self, name: str, kill, space: str, path: str, form: dict, after: list) -> bool:
        if yes := self.ask_yes(name, lambda: self.user.asked(path, form)):
            self.do(name, VERSION, lambda: self.user.post(path, data={**form, "confirmed": yes}), {("space", space): {json.dumps(after)}}, kill)
        return True

    def members(self, kill) -> bool:
        """A reader taken out, let in, or given another role."""
        if not (spaces := [s for s in self.spaces() if s != "main"]):
            return False
        name, path, form, after = self.member_change(space := self.rng.choice(spaces))
        return self._change_space(name, kill, space, path, form, after)

    def member_change(self, space: str) -> tuple[str, str, dict, list]:
        """Of one drawn: its name, path, form, and what the space's file says then."""
        user = self.rng.choice(sorted(READERS))
        entries, title, ended = json.loads(self.there["space", space][0])
        was = next((e.split(":")[1] for e in entries if e.startswith(f"{user}:")), "")
        now = self.rng.choice([r for r in ("", "", "reads", "writes") if r != was])
        entries = sorted([e for e in entries if not e.startswith(f"{user}:")] + ([f"{user}:{now}"] if now else []))
        name = "take out a member" if not now else "change a role" if was else "let in a member"
        return name, f"/spaces/{space}/members", {"members": ", ".join(entries), "was": self.user.list_shown(space)}, [entries, title, ended]

    def make_space(self, kill) -> bool:
        space = "s" + self._name(self.user.token())[1:]
        entries = sorted([f"{ADMIN}:owns", *(f"{user}:{self.rng.choice(('reads', 'writes'))}" for user in READERS if self.rng.random() < 0.7)])
        form = {"name": space, "title": "", "members": ", ".join(entries)}
        self.do("make space", VERSION, lambda: self.user.post("/spaces", data=form), {("space", space): {json.dumps([entries, "", False])}}, kill)
        if kill is None and self.rng.random() < 0.7:
            self.do("make list", VERSION, lambda: self.user.make_list(space))
        return True

    def make_private(self, kill) -> bool:
        name = "s" + self._name(self.user.token())[1:]
        self.do("make private space", VERSION, lambda: self.user.make_private(name),
                {("space", f"~/{ADMIN}/{name}"): {json.dumps([[f"{ADMIN}:owns"], name, False])}}, kill)      # its title, where none is given
        return True

    def another(self, kill) -> bool:
        """What a reader does alone: in their own space, and where they may write."""
        name = self.rng.choice(sorted(READERS))
        self.sign_in(name)
        admin, self.user, self.who = self.user, self.users[name], name
        try:
            return getattr(self, self.rng.choice(ANOTHERS))(kill)
        finally:
            self.user, self.who = admin, ADMIN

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
        self.went.pop(page, None)
        return True

    def to_commit(self) -> list[str]:
        """The pages git can add and commit: one there, or gone and still in git's
        index (a stopped deletion may have taken it out of both). Not one that
        lies as HEAD has it, where only the index has it otherwise."""
        def known(name: str) -> bool:
            space = space_of(name)
            path = name.removeprefix(f"{space}/")
            if (self.wiki / name).is_file():
                return git(self.wiki / space, "rev-parse", "-q", "--verify", f"HEAD:{path}").stdout.decode().strip() != blob((self.wiki / name).read_bytes())
            return bool(git(self.wiki / space, "ls-files", "--", path).stdout)
        return [name for name in self.open if name.endswith(".md") and known(name)]

    def commit_by_hand(self, kill=None) -> bool:
        if not (texts := self.to_commit()):
            self.edit_safely()
            texts = self.to_commit()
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
