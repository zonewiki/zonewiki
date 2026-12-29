"""What a wiki must, may and must not hold at a moment of a recording, from its
marks alone (tests/crash/ops.py writes them).

A thing is a page, an upload, a task or a space's file: ("page", "main/p.md"),
("space", "dev"), a private one's ("space", "~/tester/journal"). A task's own file is an upload, in its task's folder (TASK_FILE).
What it holds is its values: one, none where it isn't there,
and for a task one for each file it is in. A mark's `did` says what its operation made of things: [kind, name,
value, or None where it went]. For a cut at op k:

- answered before k: must hold, and nothing older may;
- sent before k and not answered: may hold, whole or not at all;
- not sent, or refused: must not hold.

`did` is read from the disk, so ops.py asks of each mark, as it is made, that
its operation could do that (beyond): what a kill or a start spoilt is a
finding there, and no truth here.

A move between spaces (a mark's `move`) that a kill or a cut stopped stays as it
is: each of its things may hold what it had or what the move gives, and that
they fit together is O4's (spaces.md "What the space it left keeps"). Once a
start has answered, each holds exactly what the kill left. One
answered as made only in part (its `half`) left both copies.

Several writers in one moment (a mark's `group`, tests/crash/together.py) have
their marks in an order that explains what lay there after them. A cut before
the last was answered may leave what any order of them makes that has all those
answered by then and none not sent (`outcomes`).

A person's edits promise less, as nothing of Zonewiki's syncs them: each may
hold or not until Zonewiki writes or commits the file, or for AGE. One in place
also spoils what the file held: it may then hold anything (unjudged), but is
there.

An epoch may begin on what a cut of another left. What the marks of the epochs
before said of that base, and nothing in it shows, comes along (Brought)."""

import hashlib
import json
import os
import re
import subprocess
from dataclasses import dataclass, field, replace
from collections.abc import Iterable
from pathlib import Path

from tests.crash.fsmodel import AGE, Log

VERSION, DRAFT = "version", "draft"             # by Zonewiki, committed or not
WRITTEN = "written"                             # by Zonewiki, answered as written and not committed (together.uncommitted_beside)
PLACE, SAFE, REMOVED = "place", "safe", "removed"   # by hand: in place; synced and renamed; deleted
COMMIT, PERSONS = "commit", "persons"           # a commit alone, Zonewiki's or a person's
HAND = (PLACE, SAFE, REMOVED)


def saved(mark: dict) -> bool:
    """Whether Zonewiki, once it answered, owes a commit of what the mark's
    operation wrote."""
    return mark["how"] == VERSION


Thing = tuple[str, str]


def places(folder: Path) -> list[str]:
    """The spaces' folders in a wiki: main, made ones, ~/<user>/<space>."""
    tops = [p for p in folder.iterdir() if p.is_dir() and p.name[0] != "."] if folder.is_dir() else []
    own = [p for top in tops if top.name == "~" for p in top.glob("[!.]*/[!.]*") if p.is_dir()]
    return sorted(str(p.relative_to(folder)) for p in (*(top for top in tops if top.name != "~"), *own))


def space_of(name: str) -> str:
    """The space a page or an upload is in."""
    return "/".join(name.split("/")[:3 if name.startswith("~/") else 1])


def look(folder: Path) -> dict[Thing, list[str]]:
    """What the wiki in folder holds: every space's things, and the files that
    say who is in them."""
    out: dict[Thing, list[str]] = {}
    for space in places(folder):
        _look(folder / space, space, out)
    lists = folder / ".zone" / "spaces"
    for path in sorted(lists.iterdir()) if lists.is_dir() else ():
        if path.is_file() and path.name[0] != ".":
            out["space", path.name] = [listed(path.read_text(encoding="utf-8", errors="replace"))]
    for path in sorted(lists.glob("~*/[!.]*")):
        out["space", f"~/{path.parent.name[1:]}/{path.name}"] = [listed_private(path.read_text(encoding="utf-8", errors="replace"), path.parent.name[1:])]
    return out


def listed(text: str) -> str:
    """What a space's file says: its entries, its title, whether it is closed."""
    said = {key.strip(): value.strip() for key, eq, value in (line.partition("=") for line in text.splitlines()) if eq}
    if "members" not in said:
        return f"no member list: {text[:80]!r}"
    entries = [e.strip() for e in said["members"].split(",") if e.strip()]
    return json.dumps([sorted(e if ":" in e else f"{e}:writes" for e in entries), said.get("title", ""), "ended" in said])


def listed_private(text: str, user: str) -> str:
    """A private space's file, in listed's words. It lets nobody in: its folder's
    user alone is in the space (spaces.md "A private space's file")."""
    said = {key.strip(): value.strip() for key, eq, value in (line.partition("=") for line in text.splitlines()) if eq}
    return f"no private space's file: {text[:80]!r}" if "members" in said or not said else json.dumps([[f"{user}:owns"], said.get("title", ""), "ended" in said])


def _look(top: Path, space: str, out: dict[Thing, list[str]]) -> None:
    for path in sorted(top.rglob("*")):
        rel = path.relative_to(top)
        if any(part.startswith(".") for part in rel.parts) or not path.is_file():
            continue
        name = f"{space}/{rel}"
        if rel.parts[0] == "_tasks" and "_assets" not in rel.parts:
            if path.name in ("tasks.json", "closed.json") or path.name.startswith("closed-"):
                for task, value in _tasks(path, space):
                    out.setdefault(("task", task), []).append(value)
        elif "_assets" in rel.parts:
            data = path.read_bytes()
            out["upload", name] = [f"{len(data)} {hashlib.sha256(data).hexdigest()}"]
        elif path.suffix == ".md":
            out["page", name] = [path.read_text(encoding="utf-8", errors="replace")]


def address(space: str, name: str) -> str:
    """A list's, as a task's value names it, and but for a private space's the API."""
    return name if space == "main" else f"{space}/{name}"


def task_space(value: str) -> str:
    """The space a task's value says it is in: its list's address."""
    return json.loads(value)[3].rpartition("/")[0] or "main"


def copies(values: Iterable[str | None]) -> frozenset[str]:
    """The spaces a task's values lie in: two copies of one id are two tasks."""
    return frozenset(task_space(line) for value in values for line in (value or "").split("\n") if line[:1] == "[")


def asked_as(address: str) -> str:
    """A list's address as the API names it, to a private space's user."""
    if not address.startswith("~/"):
        return address
    _, _, space, name = address.split("/")
    return f"private/{name}" if space == "home" else f"private/{space}/{name}"


def _tasks(path: Path, space: str) -> list[tuple[str, str]]:
    try:
        said = json.loads(path.read_bytes())
        return [(t["id"], json.dumps([t["title"], t["description"], bool(t["closed_at"]), address(space, t["list"])])) for t in said]
    except (ValueError, KeyError, TypeError) as e:
        return [(f"{address(space, path.name)} can't be read", type(e).__name__)]


def held(kind: str, value: str | None) -> set[str | None]:
    """The values in what a mark says of a thing: a task that a kill left in
    two files has a line for each."""
    return set(value.split("\n")) if kind == "task" and value is not None else {value}


def shows(space: str, name: str) -> str:
    """How a page's text shows an upload of the space."""
    return f"]({kept_at(space, name)})"


def kept_at(space: str, name: str) -> str:
    """An upload's address: a personal space is ~<user> there, another private one ~<user>/<name>."""
    if space.startswith("~/"):
        space = "~" + space[2:].removesuffix("/home")
    return f"/_assets/{name}" if space == "main" else f"/spaces/{space}/_assets/{name}"


TASK_FILE = re.compile(r"(?P<space>.+)/_tasks/files/(?P<task>[^/]+)/_assets/(?P<file>[^/]+)")


def task_file(space: str, task: str, name: str) -> str:
    return f"{space}/_tasks/files/{task}/_assets/{name}"


def carried(there: dict[Thing, list[str]], task: str, its: str, to: str) -> dict[str, str]:
    """The files a task takes along from its space to another: their values, by
    the new name (tasks.md "A task's files")."""
    return {task_file(to, task, at["file"]): values[0] for (kind, name), values in there.items()
            if kind == "upload" and (at := TASK_FILE.fullmatch(name)) and (at["space"], at["task"]) == (its, task)}


def moved(there: dict[Thing, list[str]], pages: dict[str, str], to: str) -> dict:
    """The move (gives) of these pages, by their files' old names and new, to
    another space, of what lies there. The uploads they show go along."""
    its, texts, uploads = space_of(next(iter(pages))), {}, {}
    for old, new in pages.items():
        text = there["page", old][0]
        for kind, name in there:
            if kind == "upload" and space_of(name) == its and (link := shows(its, name.rpartition("/")[2])) in text:
                text = text.replace(link, shows(to, name.rpartition("/")[2]))
                uploads[f"{to}/_assets/{name.rpartition('/')[2]}"] = there[kind, name][0]
        texts[new] = text
    return {"from": its, "to": to, "pages": pages, "texts": texts, "uploads": uploads, "tasks": {}}


# What an operation may change: each thing, and what it may hold then, None:
# gone. A thing Zonewiki names is (kind, None): one that wasn't there.
Want = dict[tuple[str, str | None], set[str | None]]


def beyond(did: list, had: dict[Thing, list[str]], want: Want, answered: bool) -> str:
    """What an operation did to what was there (had) that it may not, or, once
    answered, didn't though it had to; "" where all is right. One not answered
    has done a thing whole or not at all; a task it moves between two files may
    be in both (tasks.md "The task files"), and is in one of them again after a
    later write or a start, where both are of one space: a copy in another is a
    task of its own."""
    left = dict(want)
    for kind, name, value in did:
        was = had.get((kind, name), [])
        key = (kind, name) if (kind, name) in left or was else (kind, None)
        now = held(kind, value)
        may = left.get(key, set())
        if value in may or key in left and not answered and now <= set(was).union(*(held(kind, v) for v in may)) and (
                kind != "task" or any(copies([v]) <= copies(now) for v in (*may, "\n".join(was)))):
            del left[key]
        elif not (kind == "task" and now < set(was) and copies(now) == copies(was)):
            return f"{kind} {name} held {short(was)} and holds {short(value)}" + (
                f", not {' or '.join(short(v) for v in left[key])}" if key in left else ", which it had no part in")
    for (kind, name), values in left.items() if answered else ():
        if name is None or not values & set(had.get((kind, name)) or [None]):
            return f"{kind} {name or 'of its own'} doesn't hold {' or '.join(short(v) for v in values)}"
    return ""


def gives(move: dict) -> dict[Thing, str | None]:
    """What each thing of a move holds once it is done. A move: the spaces from
    and to, pages (the old name: the new one), texts (by the new name), uploads
    that come along (their value, by the new name; a task's own leave the old
    space, a page's stay there too), tasks (their value then, by the id)."""
    out: dict[Thing, str | None] = {("page", old): None for old in move["pages"]}
    out |= {("page", new): text for new, text in move["texts"].items()}
    out |= {("upload", name): value for name, value in move["uploads"].items()}
    out |= {("upload", task_file(move["from"], at["task"], at["file"])): None for name in move["uploads"] if (at := TASK_FILE.fullmatch(name))}
    return out | {("task", task): value for task, value in move["tasks"].items()}


def half(move: dict, there: dict[Thing, list[str]]) -> dict[Thing, str | None]:
    """What a move of what lies there has made that stopped with its new copies
    placed: a task then lies in both spaces, in the order look gives them."""
    return {(kind, name): value if kind != "task" else "\n".join(sorted([*there[kind, name], value], key=task_space))
            for (kind, name), value in gives(move).items() if value is not None}


def git(repo: Path, *args: str) -> subprocess.CompletedProcess:
    """A git that only looks: it takes no lock and writes no index."""
    return subprocess.run(["git", "-C", str(repo), "-c", "safe.directory=*", "-c", "core.quotepath=off", *args],
                          capture_output=True, env={**os.environ, "GIT_OPTIONAL_LOCKS": "0"}, timeout=60)


def blob(text: str | bytes) -> str:
    """git's id of a file that holds it."""
    data = text.encode() if isinstance(text, str) else text
    return hashlib.sha1(b"blob %d\0" % len(data) + data).hexdigest()


def short(value) -> str:
    if value is None or value == []:
        return "nothing"
    text = value if isinstance(value, str) else "\n".join(value)
    return repr(text) if len(text) < 200 else f"{text[:80]!r}… ({len(text)} characters)"


@dataclass
class Allowed:
    values: set[str | None]     # what may be there, None: nothing
    unjudged: bool = False
    last: dict | None = None    # the mark that said so last
    spaces: frozenset[str] = frozenset()    # a task's: those that must have a copy of it


@dataclass
class Kept:
    """A text that a commit of Zonewiki's keeps, as a write went over it."""
    name: str
    value: str
    how: str
    over: dict                  # the mark of the write over it
    alone: dict | None          # the mark that committed it by itself; None: committed for that write
    unsure: str = ""            # why it can't be asked whether it had to be kept


SEVERAL = "a text written over by one of several writers at once, in no version"
OLDER = "what the base brought along, as this older folder doesn't say"


NAMED = ("names", "uploads", "lain", "texts")    # what of Brought an older folder may not tell


@dataclass(frozen=True)
class Brought:
    """What the base of an epoch brought along of the ones before it. Of a
    fresh base there is nothing to say."""
    # A page or upload, there or gone: how it came so (VERSION: by one answered), and by which operation.
    made: dict[Thing, tuple[str, str]] = field(default_factory=dict)
    open: dict[str, list[str] | None] = field(default_factory=dict)         # each space: its files without a commit; None where git couldn't say
    held: dict[str, set[str]] = field(default_factory=dict)                 # each space: the tokens that surely lay there
    passed: dict[str, list[str]] = field(default_factory=dict)              # as Verdict.passed, of the start judged on this very base
    given_up: set[str] = field(default_factory=set)                         # the commits a start of an earlier epoch named as given up (given_up_in)
    names: dict[str, set[str]] | None = field(default_factory=dict)         # each space: the pages that may have lain there; None: not told
    uploads: dict[str, set[str]] | None = field(default_factory=dict)       # and the uploads and tasks' files
    lain: dict[str, dict[str, str]] | None = field(default_factory=dict)    # and those of these that did, or of which nothing says they didn't: why
    texts: dict[str, set[str]] | None = field(default_factory=dict)         # and the tokens that may have lain there

    def said(self) -> dict:
        """For a file."""
        return {"made": [[*thing, *how] for thing, how in sorted(self.made.items())], "open": self.open,
                "held": {space: sorted(tokens) for space, tokens in self.held.items()}, "passed": self.passed, "given_up": sorted(self.given_up),
                **{key: {space: names if key == "lain" else sorted(names) for space, names in its.items()} for key in NAMED if (its := getattr(self, key)) is not None}}

    @staticmethod
    def of(said: dict) -> "Brought":
        def named(key: str) -> dict[str, set[str] | dict[str, str]] | None:
            return {space: dict(names) if key == "lain" else set(names) for space, names in said.get(key, {}).items()} if key in said or not said else None

        return Brought({(kind, name): (how, by) for kind, name, how, by in said.get("made", [])}, said.get("open", {}),
                       {space: set(tokens) for space, tokens in said.get("held", {}).items()}, said.get("passed", {}), set(said.get("given_up", [])),
                       **{key: named(key) for key in NAMED})


_GAVE_UP = re.compile(r"(?:a power cut broke the history|commits of Zonewiki's) in ([^\n]*?)"
                      r"(?:: \S+ went back from [^\n;]* to ([0-9a-f]+), its newest whole commit|( are on no branch or other ref))?"
                      r"; commits given up: [a-z ]*\d+: ([0-9a-f ]+)([^\n]*)")


@dataclass(frozen=True)
class GaveUp:
    """What a start's line says on a history it mended, or found without commits of its own."""
    repo: str
    to: str             # the commit the branch went back to; "": in words not known here
    commits: set[str]   # those it names as given up, but for those that, by the same line, may be a person's
    synced: bool = False    # the branch they aren't on was on disk before the line (sayLeft in go/internal/store/commitsaved.go)


def gave_up_in(log: str) -> list[GaveUp]:
    out = []
    for repo, to, off, commits, rest in _GAVE_UP.findall(log):
        others = re.search(r"; not noted as Zonewiki's: ([0-9a-f ]+)", rest)
        out.append(GaveUp(repo, to, set(commits.split()) - set(others[1].split() if others else []), bool(off)))
    return out


def given_up_in(log: str) -> set[str]:
    """The commits the starts in a server's log name as given up (GaveUp)."""
    return {sha for its in gave_up_in(log) for sha in its.commits}


class Ledger:
    def __init__(self, base: dict[Thing, list[str]], marks: list[dict], log: Log, brought: Brought | None = Brought()):
        """brought: None where it isn't known."""
        self.base, self.marks, self.log, self.brought = base, marks, log, brought
        self.gave_up: list[tuple[int, str, GaveUp]] = []    # what the run's own starts say: the op it was said before, and the space
        self.sent = [log.at_line(m["begun"]) for m in marks]
        self.answered = [None if m["ended"] is None else log.at_line(m["ended"]) for m in marks]
        # The pages a move took to another space, by its mark's number. They
        # weren't written over: O1 asks for their texts where they went.
        self.away: dict[int, set[str]] = {
            i: {name for kind, name, value in mark["did"] if kind == "page" and value is None and name in mark["move"]["pages"]}
            for i, mark in enumerate(marks) if "move" in mark}

    def time(self, at: int) -> float:
        """The moment of a cut before op at."""
        return self.log.ops[max(at, 1) - 1].t

    def sent_at(self, i: int) -> float:
        """When mark i's operation began: the first change that ended after it
        was asked, so never before that, and no later than anything it did. Of
        one that changed nothing before its answer or its run's end the change
        before it, so that nothing old passes as young."""
        n, end = self.sent[i], self.answered[i]
        if end is None:
            end = next((at for at, m in zip(self.sent[i + 1:], self.marks[i + 1:]) if m["run"] > self.marks[i]["run"]), len(self.log.ops))
        return self.log.ops[n].t if n < end else self.time(n)

    def begun_by(self, k: int) -> list[tuple[int, dict]]:
        return [(i, m) for i, m in enumerate(self.marks) if self.sent[i] < k]

    def is_answered(self, i: int, k: int) -> bool:
        return self.answered[i] is not None and self.answered[i] <= k

    def allowed(self, k: int, killed: bool = False) -> dict[Thing, Allowed]:
        """What each thing may hold after a cut at k. killed: after a kill
        there instead, which loses nothing: each mark says what was found,
        and ops.py has asked whether it may."""
        out = {thing: Allowed(set(values), spaces=copies(values) if thing[0] == "task" else frozenset()) for thing, values in self.base.items()}
        now = self.time(k)
        spoken: set[int] = set()        # the groups asked for as a whole
        cut: dict[Thing, tuple[dict, Allowed]] = {}     # of a move no start has followed yet: its mark, and what the kill left
        for i, mark in self.begun_by(k):
            if not killed and (group := self.group(i)) and (may := self.outcomes_at(i, k)):
                if group.start not in spoken:
                    spoken.add(group.start)
                    self._of_several(out, group, may, k)
                continue
            done = killed or self.is_answered(i, k)
            old = done and self.answered[i] is not None and self.time(self.answered[i]) < now - AGE
            if "move" in mark and not done:
                cut |= {thing: (mark, replace(a, values=set(a.values))) for thing in gives(mark["move"]) for a in [out.get(thing, Allowed({None}))]}
                cut |= {(kind, name): (mark, Allowed(held(kind, value), False, mark, copies([value]) if kind == "task" else frozenset()))
                        for kind, name, value in mark["did"]}
            for kind, name, value in mark["did"]:
                a = out.setdefault((kind, name), Allowed({None}))
                a.last = mark
                its = copies([value]) if kind == "task" else frozenset()
                if done and (killed or old or mark["how"] not in HAND):
                    a.values, a.unjudged, a.spaces = held(kind, value), False, its
                else:
                    a.values |= held(kind, value)
                    a.unjudged |= mark["how"] == PLACE
                    a.spaces &= its
            if "move" in mark and not done:
                for thing, value in gives(mark["move"]).items():
                    a = out.setdefault(thing, Allowed({None}))
                    a.values.add(value)
                    a.spaces, a.last = frozenset(), mark
            if mark["name"] == "start" and done:
                out |= {thing: left for thing, (move, left) in cut.items() if out[thing].last is move}      # else changed since
                cut = {}
            if done and mark["how"] == COMMIT:     # synced with the folder: what lay there
                for name in self.committed(i):
                    if a := out.get(("page", name)):
                        a.values, a.unjudged = {self.value(name, i)}, False
        return out

    def group(self, i: int) -> range | None:
        """The marks of the writers that were at work together with mark i's."""
        its = self.marks[i].get("group")
        return range(i - its["at"], i - its["at"] + its["size"]) if its else None

    def outcomes_at(self, i: int, k: int) -> list[tuple[list[dict], dict[Thing, str | None]]]:
        """What the writers of mark i's group may have left after a cut at k:
        for each outcome the marks that had a part in it, and what they made of
        things. None where all were answered by then: their marks say it."""
        if not (group := self.group(i)) or all(self.is_answered(n, k) for n in group):
            return []
        now = self.time(k)
        halved = {n - group.start: self.marks[n].get("half", False) for n in group if "move" in self.marks[n] and self.is_answered(n, k)}
        sent = {n - group.start for n in group if self.sent[n] < k}
        sure = {n - group.start for n in group if self.is_answered(n, k) and not self.marks[n].get("refused")
                and (self.marks[n]["how"] not in HAND or self.time(self.answered[n]) < now - AGE)}
        return [([self.marks[group.start + at] for at in o["of"]], {(kind, name): value for kind, name, value in o["did"]})
                for o in self.marks[group.start]["outcomes"] if sure <= set(o["of"]) <= sent
                and all((at in o.get("half", ())) == its for at, its in halved.items() if at in o["of"])]

    def _of_several(self, out: dict[Thing, Allowed], group: range, may: list, k: int) -> None:
        begun = [self.marks[n] for n in group if self.sent[n] < k]
        for thing in {thing for _, did in may for thing in did}:
            was = out.get(thing, Allowed({None}))
            values, unjudged, its = set(), False, []
            for by, did in may:
                values |= held(thing[0], did[thing]) if thing in did else was.values
                its.append(was.spaces if thing not in did or thing[0] != "task" else copies([did[thing]]))
                # The last to touch it in this order: what Zonewiki writes over an edit in place is whole.
                touched = next((m for m in reversed(by) if any([*thing] == d[:2] for d in m["did"])), None)
                unjudged |= touched["how"] == PLACE if touched else was.unjudged and thing not in did
            last = next((m for m in reversed(begun) if any([*thing] == d[:2] for d in m["did"])), begun[-1])
            out[thing] = Allowed(values, unjudged, last, frozenset.intersection(*its))

    def value(self, name: str, i: int, its: str = "page") -> str | None:
        """What the page (or its, another kind) held after mark i, with nothing
        lost."""
        for mark in reversed(self.marks[:i + 1]):
            for kind, other, value in mark["did"]:
                if (kind, other) == (its, name):
                    return value
        return "\n".join(self.base[its, name]) if (its, name) in self.base else None

    def committed(self, i: int) -> list[str]:
        """The pages mark i committed without writing them: open before it (git
        had them otherwise), not after."""
        if "committed" in self.marks[i]:
            return self.marks[i]["committed"]
        before = self.marks[i - 1]["open"] if i else self.open_first()
        wrote = {name for _, name, _ in self.marks[i]["did"]}
        return [name for name in before if name not in self.marks[i]["open"] and name not in wrote]

    def open_first(self) -> list[str]:
        """The base's files without a commit. Where git couldn't say it, all
        the epochs before made: one the first start leaves with a commit has it
        on the disk, whoever made it."""
        if self.brought is None:
            return []
        return [name for space, names in self.brought.open.items()
                for name in (names if names is not None else [name for _, name in self.brought.made if space_of(name) == space])]

    def _left_open(self) -> list[str]:
        """And those the first start left without one: git calls a file
        committed whose commit's text the cut took, until the start gives that
        commit up."""
        first = self.marks[0] if self.marks and self.brought is not None else {"open": [], "did": []}
        wrote = {name for _, name, _ in first["did"]}
        return list(dict.fromkeys([*self.open_first(), *(name for name in first["open"] if first["name"] == "start" and name not in wrote)]))

    def given_up(self, k: int, heads: dict[str, str]) -> set[str]:
        """The commits a start named as given up before op k, in the run or an
        epoch before it. One not answered by then counts only for a space whose
        branch, in what the cut left (heads: each space's), is where the start
        said it went back to: the cut may have taken that write. Not so where the
        branch was on disk before the start said it (synced)."""
        started = max((self.answered[i] for i, m in enumerate(self.marks) if m["name"] == "start" and self.is_answered(i, k)), default=-1)
        return set(self.brought.given_up if self.brought else ()).union(*(its.commits for at, space, its in self.gave_up
                                                                               if at <= started or at <= k and (its.synced or its.to and heads.get(space) == its.to)))

    def hand_on(self, k: int, there: dict[Thing, list[str]], killed: bool, opened: dict, held: dict, names: dict | None = None,
                uploads: dict | None = None, lain: dict | None = None, texts: dict | None = None) -> Brought:
        """What the next epoch's base brings along where it is there, left by a
        cut at k. opened, held, names, uploads, lain, texts: as Brought has them. What
        this one's base wasn't told of these, the next isn't either."""
        allowed, made = self.allowed(k, killed), {}
        for thing in allowed.keys() | there.keys() | self._made().keys():
            kind, name = thing
            if kind not in ("page", "upload"):
                continue
            value, first = (there.get(thing) or [None])[0], 0
            if by := self.last_of(name, value, k, kind):
                first, mark = by
                how = (VERSION if self.is_answered(first, k) else "") if saved(mark) else mark["how"], mark["name"]
            elif value == self.value(name, -1, kind):
                how = self._made().get(thing, ("", ""))
            else:       # an edit in place, cut
                a = allowed.get(thing, Allowed(set()))
                how = (PLACE if a.unjudged else "", a.last["name"] if a.last else "")
            if how[0] and not (value is None and self.persons_newer(thing, first, k)):
                made[thing] = how
        named = {"names": names, "uploads": uploads, "lain": lain, "texts": texts}
        return Brought(made, opened, held, **{key: {space: type(its)(its) for space, its in (named[key] or {}).items()}
                                              if self.brought and getattr(self.brought, key) is not None else None for key in NAMED})

    def persons_newer(self, thing: Thing, since: int, k: int) -> bool:
        """Whether git may have a person's version of a thing that is gone since
        mark since: it was written after that, or beside it, and a person
        committed in its space. The cut then took the file, and not the commit."""
        begun = [(i, m) for i, m in self.begun_by(k) if i >= (self.group(since) or [since])[0]]
        return any((kind, name) == thing and value is not None for _, m in begun for kind, name, value in m["did"]) and any(
            m["how"] == PERSONS and m.get("space", "main") == space_of(thing[1]) for _, m in begun)

    def _made(self) -> dict[Thing, tuple[str, str]]:
        return self.brought.made if self.brought else {}

    def saved_before(self, thing: Thing, value: str | None) -> str:
        """The operation of an epoch before that made it so and was answered,
        where it lies as the base had it; "" for none."""
        how, by = self._made().get(thing, ("", ""))
        return by if how == VERSION and value == self.value(thing[1], -1, thing[0]) else ""

    def only_written(self, thing: Thing, value: str | None, k: int) -> bool:
        """Whether what lies there was last answered as written and not
        committed, in this epoch or one before: no commit of it is promised."""
        if by := self.last_of(thing[1], value, k, thing[0]):
            return by[1]["how"] == WRITTEN
        return self._made().get(thing, ("", ""))[0] == WRITTEN and value == self.value(thing[1], -1, thing[0])

    def kept(self, k: int, there: dict[Thing, list[str]], unsure: list[Kept] | None = None) -> list[Kept]:
        """The texts whose commit must be there after a cut at k that left
        there: a person's edit Zonewiki wrote over, and a text Zonewiki
        committed by itself before it wrote over it (dep "Which writes are
        synced"). The write over it was answered, or its text is there: the
        commit goes before it. A user's own draft saved over isn't kept, nor
        is a text only a person committed Zonewiki's to keep. unsure: takes
        those of which that can't be told."""
        out = []
        # page: its text, how, its mark (-1: the base's)
        texts: dict[str, tuple[str | None, str, int]] = {name: (self.value(name, -1), self._made().get(("page", name), ("",))[0], -1)
                                                         for name in self._left_open()}
        alone: dict[str, int] = {}                             # page: the mark that committed that text by itself
        later: dict[str, list[tuple[Kept, set[str | None]]]] = {}
        for i, mark in self.begun_by(k):
            for name in self.committed(i):
                alone[name] = i
            for kind, name, value in mark["did"]:
                if kind != "page":
                    continue
                for _, after in later.get(name, []):
                    after.add(value)
                older = self.brought is None and name not in texts
                was, how, at = texts.get(name, (self.value(name, -1) if older else None, "", -1))
                by = alone.pop(name, None)
                texts[name] = value, mark["how"], i
                if was is None or mark["how"] in HAND or name in self.away.get(i, ()):
                    continue
                if by is not None and self.marks[by]["how"] == PERSONS:
                    continue
                older = older and by is None
                if by is None and not older and how not in (PLACE, SAFE) and not self._anothers_draft(name, at, i):
                    continue
                kept = Kept(name, was, how, mark, None if by is None else self.marks[by],
                            OLDER if older else SEVERAL if self._first_unsure(name, at, i) else "")
                if self.is_answered(i, k):
                    out.append(kept)
                else:
                    later.setdefault(name, []).append((kept, {value}))
        for name, waiting in later.items():
            value = (there.get(("page", name)) or [None])[0]
            out += [kept for kept, after in waiting if value in after]
        if unsure is not None:
            unsure += [kept for kept in out if kept.unsure]
        return [kept for kept in out if not kept.unsure]

    def _anothers_draft(self, name: str, at: int, over: int) -> bool:
        """Whether mark at left a draft that a save of another user's, in the
        same run, wrote over without having seen it (editor.md "Another user's
        draft": it is committed first)."""
        if at < 0:
            return False
        draft, by = self.marks[at], self.marks[over]
        others = [self.marks[n] for n in self.group(over) or [over] if any(d[:2] == ["page", name] for d in self.marks[n]["did"])]
        return draft["how"] == DRAFT and draft["run"] == by["run"] and all(
            m["name"] in ("save", "autosave") and m.get("user", "") != draft.get("user", "") for m in others)

    def _first_unsure(self, name: str, at: int, over: int) -> bool:
        """Whether the write over it was one of several in a moment, with one
        among them that keeps no text: a person's, a move, or the text itself;
        or a person's commit of it, which left Zonewiki nothing to commit."""
        group = self.group(over)
        return bool(group) and (at in group or any(
            self.marks[n]["how"] == PERSONS and self.marks[n].get("file") == name and not self.marks[n].get("refused") or
            (self.marks[n]["how"] in HAND or "move" in self.marks[n]) and any(d[:2] == ["page", name] for d in self.marks[n]["did"]) for n in group))

    def last_of(self, name: str, value: str | None, k: int, kind: str = "page") -> tuple[int, dict] | None:
        """The last mark begun before k that gave the page or upload this."""
        for i, mark in reversed(self.begun_by(k)):
            if any((a, b, c) == (kind, name, value) for a, b, c in mark["did"]):
                return i, mark
        return None
