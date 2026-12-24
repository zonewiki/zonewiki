"""The oracles of several spaces, asked by tests/crash/oracles.py:

O3  who may see and change what is as the member lists say (deployment.md
    "Which writes are synced", the table: an old copy brings back a member
    taken off, a lowered role, an ended space)
O4  a page or task moved between spaces is in one of them, whole with its
    uploads, or the record that finishes it is there (spaces.md "What the
    space it left keeps")

A space's file is judged as a page is, by what the ledger allows; then each user
asks for what lies in each space. A token is secret from a user only if nothing
that held it was ever in a space they may read: a page that moved away stays in
the old space's history, for its people (spaces.md, the same section)."""

import json
import re
from collections import Counter
from collections.abc import Callable
from dataclasses import dataclass, field
from pathlib import Path
from typing import TYPE_CHECKING

from tests.crash import limits
from tests.crash.finding import Finding
from tests.crash.ledger import Allowed, Ledger, gives, held, places, short, space_of

if TYPE_CHECKING:
    from tests.crash.oracles import Verdict

ADMIN = "tester"        # settings.TEST_USER
READERS = {"bob": "bob-of-the-crash-hunt", "carol": "carol-of-the-crash-hunt"}      # and their passwords
TOKEN = re.compile(r"zqt-[\w-]+\.")
VIEWS = ("/changes", "/search?q=zqt", "/tasks", "/api/tasks", "/api/tasks/closed")
OF_MAIN = 2             # pages of main each reader asks for: everyone's

There = dict[tuple[str, str], list[str]]


# Who may.

def role(user: str, said: str | None) -> str:
    """The user's by a space's file (ledger.listed): owns, writes, reads, or ""
    where they aren't in it, it is closed, or it can't be read."""
    if not said or said[0] != "[":
        return ""
    entries, _, ended = json.loads(said)
    its = {how for who, how in (e.split(":", 1) for e in entries) if who in (user, "everyone") or who == "admins" and user == ADMIN}
    return "" if ended else next((r for r in ("owns", "writes", "reads") if r in its), "")


def role_in(user: str, space: str, there: There) -> str:
    """By what lies there; a space ~/<user>/… is that user's alone."""
    if space.startswith("~/"):
        return "owns" if space.split("/")[1] == user else ""
    return role(user, (there.get(("space", space)) or [None])[0])


def o3_lists(ledger: Ledger, allowed: dict, there: There) -> list[Finding]:
    """Each space's file says what the ledger allows."""
    out = []
    for thing in sorted(t for t in allowed.keys() | there.keys() if t[0] == "space"):
        a, got = allowed.get(thing, Allowed({None})), (there.get(thing) or [None])[0]
        if got in a.values:
            continue
        before = {v for m in ledger.marks for kind, name, v in m["did"] if (kind, name) == thing} | set(ledger.base.get(thing, []))
        how = "gone" if got is None else "old or undone" if got in before else "cut" if got[0] != "[" else "other"
        out.append(Finding("O3", a.last["name"] if a.last else "none", f"member list {how}",
                           f"the file of {thing[1]} must say {' or '.join(short(v) for v in a.values)}\n  and says {short(got)}"))
    return out


@dataclass
class Rights:
    """What the ledger lets each user do after a cut, and what lies there where
    it leaves that open."""
    ledger: Ledger
    k: int
    allowed: dict
    there: There
    past: Callable[[str], set[str]] = lambda space: set()   # the tokens in a space's history after the start

    def may(self, user: str, space: str, roles: tuple[str, ...] = ("reads", "writes", "owns")) -> bool:
        """Whether the user has one of these roles: by the file that lies there
        if the ledger allows it, else only where each file it allows says so,
        and never where none does."""
        lies = role_in(user, space, self.there) in roles
        a = self.allowed.get(("space", space))
        if space.startswith("~/") or a is None:
            return lies
        said = {role(user, value) in roles for value in a.values}
        return said.pop() if len(said) == 1 else lies

    def ever(self, user: str, space: str) -> bool:
        """Whether any file the ledger allows lets the user read the space."""
        a = self.allowed.get(("space", space))
        return role_in(user, space, self.there) != "" if space.startswith("~/") or a is None else any(role(user, v) for v in a.values)

    def who(self, user: str, space: str) -> str:
        said = [v for m in self.ledger.marks for kind, name, v in m["did"] if (kind, name) == ("space", space)]
        was = any(role(user, v) for v in (*said, *self.ledger.base.get(("space", space), [])))
        return "a removed member" if was else "one who was never a member"

    def tokens(self) -> tuple[dict[str, set[str]], dict[str, set[str]]]:
        """The tokens of all that lay in each space, up to the cut: surely, and
        at most. What an operation the cut stopped was to bring lay there
        surely only where it does now, or the space's history has it: a text
        whose move was undone is as secret as before."""
        surely: dict[str, set[str]] = {}
        at_most: dict[str, set[str]] = {}

        def lay(kind: str, name: str, value: str | None, sure: bool = True) -> None:
            for one in held(kind, value) if value else ():
                if kind == "page" or kind == "task" and one[:1] == "[":
                    space, tokens = space_of(name) if kind == "page" else task_space(one), set(TOKEN.findall(one))
                    at_most.setdefault(space, set()).update(tokens)
                    surely.setdefault(space, set()).update(tokens if sure else tokens & self.past(space))

        for (kind, name), values in (*self.ledger.base.items(), *self.there.items()):
            for value in values:
                lay(kind, name, value)
        begun = self.ledger.begun_by(self.k)
        last = max((i for i, _ in begun if self.ledger.is_answered(i, self.k)), default=-1)
        for i, mark in begun:
            # What a kill left was read from the disk before the next operation.
            for kind, name, value in mark["did"]:
                lay(kind, name, value, i <= last)
            for (kind, name), value in gives(mark["move"]).items() if "move" in mark else ():
                lay(kind, name, value, self.ledger.is_answered(i, self.k))
        return surely, at_most


def task_space(value: str) -> str:
    """The space a task's value says it is in: its list's address."""
    return json.loads(value)[3].rpartition("/")[0] or "main"


def o3_reads(user: str, get: Callable, rights: Rights, failed: dict[str, list[str]], v: "Verdict") -> None:
    """What the user is shown. get(path): the answer's status and text.
    failed: where a view that wasn't served is noted, by its path. A finding is
    v's at once: a later request may fail."""
    out, there = v.findings, rights.there
    surely, at_most = rights.tokens()
    seen = set().union(*(said for space, said in surely.items() if rights.ever(user, space)))
    secret = {token: space for space, said in at_most.items() if not rights.ever(user, space) for token in said - seen}

    def shown(path: str, text: str) -> None:
        if told := sorted(secret.keys() & set(TOKEN.findall(text))):
            space = secret[told[0]]
            out.append(Finding("O3", "none", f"{rights.who(user, space)} reads again: a text is shown",
                               f"GET {path} shows {user} {told[:5]}, of {space}, which they may not read"))

    of_main = 0
    for kind, name in sorted(there):
        if kind not in ("page", "upload"):
            continue
        space = space_of(name)
        if space == "main" and (of_main := of_main + 1) > OF_MAIN:
            continue
        path = "/page/" + name.removesuffix(".md") if kind == "page" else "/uploads/" + name.replace("/_assets/", "/")
        status, text = get(path)
        may, shows = rights.may(user, space), set(TOKEN.findall(there[kind, name][0])) if kind == "page" else set()
        if may and (status != 200 or not shows <= set(TOKEN.findall(text))):
            out.append(Finding("O3", "none", f"a member doesn't read a{'n' * (kind == 'upload')} {kind}",
                               f"GET {path} was answered {status} to {user}, who reads {space}"))
        elif not may and status != 404:
            out.append(Finding("O3", "none", f"{rights.who(user, space)} reads again: a{'n' * (kind == 'upload')} {kind}",
                               f"GET {path} was answered {status} to {user}, who may not read {space}: its file must say "
                               f"{' or '.join(short(v) for v in rights.allowed.get(('space', space), Allowed({None})).values)}"))
        shown(path, text)
    for path in (*VIEWS, *(f"/folder/{space}" for space in sorted({space_of(n) for kind, n in there if kind == "page"}))):
        status, text = get(path)
        shown(path, text)
        if path in VIEWS and status != 200:
            failed.setdefault(path, []).append(f"{status} to {user}")
        elif path == "/api/tasks":
            out += _tasks(user, Counter(t["id"] for t in json.loads(text)), rights)


def not_served(failed: dict[str, list[str]], left: set[str]) -> list[Finding]:
    """One finding for each view that failed, for whomever. left: the spaces
    whose history the start left broken; that such a one takes the view from
    all its members is said apart."""
    return [Finding("O7", "none", f"{path} fails" + (" beside a broken history" if left else ""),
                    f"GET {path} was answered {', '.join(who)}" + (f"; the start left the history of {', '.join(sorted(left))} broken" if left else ""))
            for path, who in failed.items()]


def _tasks(user: str, ids: Counter, rights: Rights) -> list[Finding]:
    out = []
    open_in = {task: [v for v in values if v[:1] == "[" and not json.loads(v)[2]] for (kind, task), values in rights.there.items() if kind == "task"}
    if missing := [t for t, values in open_in.items() if any(rights.may(user, task_space(v)) for v in values) and t not in ids]:
        out.append(Finding("O3", "none", "a member doesn't read a task", f"/api/tasks misses {missing} for {user}"))
    for task in (t for t, values in open_in.items() if t in ids and values and not any(rights.may(user, task_space(v)) for v in values)):
        space = task_space(open_in[task][0])
        out.append(Finding("O3", "none", f"{rights.who(user, space)} reads again: a task", f"/api/tasks shows {user} {task}, of {space}"))
    if twice := [t for t, n in ids.items() if n > 1]:
        out.append(Finding("O4", "none", "task shown twice", f"/api/tasks shows {user} {twice} more than once"))
    return out


def o3_writes(user: str, space: str, save: Callable, holds: Callable, rights: Rights) -> list[Finding]:
    """Whether the user can make a page there. save(page, text): the answer's
    status; holds(page): what lies there then."""
    page, text = f"{space}/asked-by-{user}", f"# Asked\n\nby {user}\n"
    may, was = rights.may(user, space, ("writes", "owns")), holds(page)
    status = save(page, text)
    got = holds(page)
    if may and got != text:
        return [Finding("O3", "none", "a writer can't write", f"{user} writes in {space}; a new page there was answered {status} and holds {short(got)}")]
    if not may and got != was:
        return [Finding("O3", "none", f"{'a reader' if rights.may(user, space) else rights.who(user, space)} writes",
                        f"{user} may not write in {space}; a new page there was answered {status} and is there")]
    return []


# Moves.

@dataclass
class Record:
    """An open change across spaces, as .zone/sequences keeps it."""
    id: str
    names: set[str] = field(default_factory=set)    # files it writes or takes away, from the wiki's top
    spaces: set[str] = field(default_factory=set)
    broken: str = ""                                # why it can't be read


def records(folder: Path) -> list[Record]:
    top, out = folder / ".zone" / "sequences", []
    for its in sorted(top.iterdir()) if top.is_dir() else ():
        out.append(record := Record(its.name))
        try:
            parts = json.loads((its / "intent.json").read_bytes())["parts"] or []
            for n, part in enumerate(parts, 1):
                record.spaces.add(store := part["store"])
                for write in json.loads((its / f"part-{n}.json").read_bytes())["writes"] or []:
                    rel = write["rel"]
                    record.names.add(rel if rel.startswith(f"{store}/") else f"{store}/{rel}")
        except (OSError, ValueError, KeyError, TypeError) as e:
            record.broken = f"{type(e).__name__}: {e}"[:200]
    return out


def stands(move: dict, there: There) -> list[tuple[str, str, str]]:
    """What is wrong with where a move's things are, no start being left to
    finish it: what, of which thing, and a page's new name. A new name that holds another text than
    the move's is O1's to judge."""
    out, new, old = [], [], []
    for was, now in move["pages"].items():
        a, b = there.get(("page", was)), there.get(("page", now))
        if a and b == [move["texts"][now]]:
            out.append(("page in both spaces", f"{was} and {now}", now))
        elif not a and not b:
            out.append(("page in neither space", f"{was} and {now}", now))
        elif b and not a:
            new.append(now)
        else:
            old.append(was)
    if new and old:
        out.append(("folder half moved", f"{new} went, {old} didn't", ""))
    if new or any(what == "page in both spaces" for what, *_ in out):
        out += [("page without its upload", name, "") for name, value in move["uploads"].items() if there.get(("upload", name)) != [value]]
    if move["task"]:
        spaces = {task_space(v) for v in there.get(("task", move["task"][0]), []) if v[:1] == "["}
        if len(spaces) != 1:
            out.append(("task in both spaces" if spaces else "task in neither space", move["task"][0], ""))
    return out


def o4(ledger: Ledger, k: int, folder: Path, there: There, log: str, v: "Verdict", excused: set[str]) -> None:
    """The findings, the limits met and what wasn't asked go to v; to excused,
    the records left open that a limit or a finding here speaks of."""
    begun, left = ledger.begun_by(k), records(folder)
    for at, (i, mark) in enumerate(begun):
        if not (move := mark.get("move")):
            continue
        things = set(gives(move))
        # A start's part in them is the move's own end.
        if any((kind, name) in things for _, m in begun[at + 1:] if m["name"] != "start" for kind, name, _ in m["did"]) or any(
                things & set(gives(m["move"])) for _, m in begun[at + 1:] if "move" in m):
            v.skip("O4", "a move whose things a later operation changed (O1 and O7 ask for them)")
            continue
        for what, which, name in stands(move, there):
            its = [r for r in left if r.names & _files(move)]
            excused.update(r.id for r in its)
            if its and (limit := limits.move_open(ledger, k, i, there, log, [r.id for r in its], folder, what, name)):
                v.met[limit] += 1
                continue
            broken = [f"{r.id}: {r.broken}" for r in left if r.broken]
            v.findings.append(Finding("O4", mark["name"], f"{what}, " + ("its record left open" if its else "no record"),
                               f"{mark['name']} from {move['from']} to {move['to']}, {'answered' if ledger.is_answered(i, k) else 'not answered'}: {which}\n"
                               f"  the records left open: {[r.id for r in its] or broken or 'none'}"))


def _files(move: dict) -> set[str]:
    """The files a move's record names: of a task, its lists' own."""
    out = {name for pair in move["pages"].items() for name in pair}
    if move["task"]:
        name = json.loads(move["task"][1])[3].rpartition("/")[2]
        out |= {f"{space}/_tasks/lists/{name}/{file}" for space in (move["from"], move["to"]) for file in ("tasks.json", "closed.json")}
    return out


def lost_histories(allowed: dict, folder: Path, lines: dict[str, list], now: float, age: float) -> list[Finding]:
    """A space that must be there has its repository: one made is synced whole
    before it is the wiki's (deployment.md "Which writes are synced")."""
    out = []
    for space in sorted(lines.keys() - {s for s in places(folder) if (folder / s / ".git").is_dir()}):
        a = allowed.get(("space", space))
        if a is not None and None not in a.values or any(at < now - age - 1 for _, at in lines[space]):
            out.append(Finding("O5", "none", "a space's history gone", f"{space} has no .git"))
    return out
