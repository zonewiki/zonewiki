"""What a wiki must, may and must not hold at a moment of a recording, from its
marks alone (tests/crash/ops.py writes them).

A thing is a page, an upload or a task: ("page", "main/p.md"). What it holds is
its values: one, none where it isn't there, and for a task one for each file it
is in. A mark's `did` says what its operation made of things: [kind, name,
value, or None where it went]. For a cut at op k:

- answered before k: must hold, and nothing older may;
- sent before k and not answered: may hold, whole or not at all;
- not sent, or refused: must not hold.

A person's edits promise less, as nothing of Zonewiki's syncs them: each may
hold or not until Zonewiki writes or commits the file, or for AGE. One in place
also spoils what the file held: it may then hold anything (unjudged)."""

import hashlib
import json
from dataclasses import dataclass
from pathlib import Path

from tests.crash.fsmodel import AGE, Log

VERSION, DRAFT = "version", "draft"             # by Zonewiki, committed or not
PLACE, SAFE, REMOVED = "place", "safe", "removed"   # by hand: in place; synced and renamed; deleted
COMMIT, PERSONS = "commit", "persons"           # a commit alone, Zonewiki's or a person's
HAND = (PLACE, SAFE, REMOVED)

Thing = tuple[str, str]


def look(folder: Path) -> dict[Thing, list[str]]:
    """What the space main in folder holds."""
    out: dict[Thing, list[str]] = {}
    top = folder / "main"
    for path in sorted(top.rglob("*")):
        rel = path.relative_to(top)
        if any(part.startswith(".") for part in rel.parts) or not path.is_file():
            continue
        name = f"main/{rel}"
        if rel.parts[0] == "_tasks":
            if path.name in ("tasks.json", "closed.json") or path.name.startswith("closed-"):
                for task, value in _tasks(path):
                    out.setdefault(("task", task), []).append(value)
        elif "_assets" in rel.parts:
            data = path.read_bytes()
            out["upload", name] = [f"{len(data)} {hashlib.sha256(data).hexdigest()}"]
        elif path.suffix == ".md":
            out["page", name] = [path.read_text(encoding="utf-8", errors="replace")]
    return out


def _tasks(path: Path) -> list[tuple[str, str]]:
    try:
        said = json.loads(path.read_bytes())
        return [(t["id"], json.dumps([t["title"], t["description"], bool(t["closed_at"]), t["list"]])) for t in said]
    except (ValueError, KeyError, TypeError) as e:
        return [(f"{path.name} can't be read", type(e).__name__)]


@dataclass
class Allowed:
    values: set[str | None]     # what may be there, None: nothing
    unjudged: bool = False
    last: dict | None = None    # the mark that said so last


@dataclass
class Kept:
    """A text that a commit of Zonewiki's keeps, as a write went over it."""
    name: str
    value: str
    how: str
    over: dict                  # the mark of the write over it
    alone: dict | None          # the mark that committed it by itself; None: committed for that write


class Ledger:
    def __init__(self, base: dict[Thing, list[str]], marks: list[dict], log: Log):
        self.base, self.marks, self.log = base, marks, log
        self.sent = [log.at_line(m["begun"]) for m in marks]
        self.answered = [None if m["ended"] is None else log.at_line(m["ended"]) for m in marks]

    def time(self, at: int) -> float:
        """The moment of a cut before op at."""
        return self.log.ops[max(at, 1) - 1].t

    def begun_by(self, k: int) -> list[tuple[int, dict]]:
        return [(i, m) for i, m in enumerate(self.marks) if self.sent[i] < k]

    def is_answered(self, i: int, k: int) -> bool:
        return self.answered[i] is not None and self.answered[i] <= k

    def allowed(self, k: int, killed: bool = False) -> dict[Thing, Allowed]:
        """What each thing may hold after a cut at k. killed: after a kill
        there instead, which loses nothing: each mark says what was found."""
        out = {thing: Allowed(set(values)) for thing, values in self.base.items()}
        now = self.time(k)
        for i, mark in self.begun_by(k):
            done = killed or self.is_answered(i, k)
            old = done and self.answered[i] is not None and self.time(self.answered[i]) < now - AGE
            for kind, name, value in mark["did"]:
                a = out.setdefault((kind, name), Allowed({None}))
                a.last = mark
                if done and (killed or old or mark["how"] not in HAND):
                    a.values, a.unjudged = {value}, False
                else:
                    a.values.add(value)
                    a.unjudged |= mark["how"] == PLACE
            if done and mark["how"] == COMMIT:     # synced with the folder: what lay there
                for name in self.committed(i):
                    if a := out.get(("page", name)):
                        a.values, a.unjudged = {self.value(name, i)}, False
        return out

    def value(self, name: str, i: int) -> str | None:
        """What the page held after mark i, with nothing lost."""
        for mark in reversed(self.marks[:i + 1]):
            for kind, other, value in mark["did"]:
                if (kind, other) == ("page", name):
                    return value
        return (self.base.get(("page", name)) or [None])[0]

    def committed(self, i: int) -> list[str]:
        """The pages mark i committed without writing them: open before it (git
        had them otherwise), not after."""
        before = self.marks[i - 1]["open"] if i else []
        wrote = {name for _, name, _ in self.marks[i]["did"]}
        return [name for name in before if name not in self.marks[i]["open"] and name not in wrote]

    def kept(self, k: int, there: dict[Thing, list[str]]) -> list[Kept]:
        """The texts whose commit must be there after a cut at k that left
        there: a person's edit Zonewiki wrote over, and a text Zonewiki
        committed by itself before it wrote over it (dep "Which writes are
        synced"). The write over it was answered, or its text is there: the
        commit goes before it. A user's own draft saved over isn't kept, nor
        is a text only a person committed Zonewiki's to keep."""
        out = []
        texts: dict[str, tuple[str | None, str, int]] = {}     # page: its text, how, its mark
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
                was, how, _ = texts.get(name, (None, "", 0))
                by = alone.pop(name, None)
                texts[name] = value, mark["how"], i
                if was is None or mark["how"] in HAND:
                    continue
                if by is not None and self.marks[by]["how"] == PERSONS or by is None and how not in (PLACE, SAFE):
                    continue
                kept = Kept(name, was, how, mark, None if by is None else self.marks[by])
                if self.is_answered(i, k):
                    out.append(kept)
                else:
                    later.setdefault(name, []).append((kept, {value}))
        for name, waiting in later.items():
            value = (there.get(("page", name)) or [None])[0]
            out += [kept for kept, after in waiting if value in after]
        return out

    def last_of(self, name: str, value: str | None, k: int, kind: str = "page") -> tuple[int, dict] | None:
        """The last mark begun before k that gave the page or upload this."""
        for i, mark in reversed(self.begun_by(k)):
            if any((a, b, c) == (kind, name, value) for a, b, c in mark["did"]):
                return i, mark
        return None
