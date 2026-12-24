"""The limits accepted of Zonewiki's saving: what an oracle counts under a name
instead of reporting it. Each is asked with all that is known and says yes only
within its own words; anything beyond them stays a finding. No limit is added,
or widened, to silence a finding."""

import json
import re
from pathlib import Path

from tests.crash.fsmodel import AGE, Log, state, whole
from tests.crash.ledger import PLACE, VERSION, Kept, Ledger, gives, held

LAST_HALF_MINUTE = "design-last-half-minute"
PERSONS_COMMIT = "design-persons-commit-lost"
DUE_SYNC = "putoff-due-sync-forgotten"
YOUNG_LOCK = "design-young-lock"
ON_LOST = "design-persons-on-lost"
MOVE_LEFT = "putoff-move-left"
MOVED_FILE = "putoff-moved-file"

SAID = {
    LAST_HALF_MINUTE: "After a power cut the last half minute's history entries may be gone, never the text a page had last",
    PERSONS_COMMIT: "a person's commit git didn't sync is lost, and the history it was the last of left as it is (one that can't be told)",
    ON_LOST: "a person's whole commit stands on one of Zonewiki's the cut lost: the history is left to the admin, /changes fails for its readers",
    DUE_SYNC: "A restart forgets a due sync: a text committed by itself in one process, written over within 40 s by a later one, then a cut",
    YOUNG_LOCK: "a git's lock younger than a minute is left, with a line in the log; the start after the minute mends the rest",
    MOVE_LEFT: "a move's part still open in a space closed or not made at a start, or held and saved to, is left to an admin, both copies whole",
    MOVED_FILE: "a file moved between spaces isn't synced again: a hand edit in place no sync had covered, moved, then a cut",
}

_LOST = re.compile(r"the lost commit ([0-9a-f]{40,64}) isn't Zonewiki's, or not known to be")


def last_half_minute(ages: list[float], o1_o2_hold: bool) -> bool:
    """Commits gone, each this many seconds old at the cut."""
    return o1_o2_hold and all(age <= AGE for age in ages)


def persons_commit(log_text: str, ledger: Ledger, k: int, o1_holds: bool) -> str:
    """The commit this is met for, "" where it isn't: the start's log names it
    as lost, a person made it here, it wasn't synced (git's own way, or the cut
    came before the sync ended), it was at most AGE old at the cut before op k,
    and every last text is there. It speaks of this commit alone: whatever else
    the history lost is asked by itself."""
    lost = _LOST.search(log_text)
    met = bool(lost) and o1_holds and any(
        mark["how"] == "persons" and mark["sha"] == lost[1] and not (mark["synced"] and ledger.is_answered(i, k))
        and ledger.time(k) - ledger.time(ledger.sent[i]) <= AGE for i, mark in ledger.begun_by(k))
    return lost[1] if met else ""


def persons_on_lost(named: set[str], standing: set[str], o1_holds: bool) -> bool:
    """A history left as it is. named: the commits the log gives as its reason;
    standing: a person's whole commits that stand on one of Zonewiki's the cut
    lost, and the lost ones, as the image's objects say (oracles.on_lost). A
    reason that names no commit, or any other, is something else's."""
    return o1_holds and bool(named) and named <= standing


def due_sync(kept: Kept, ledger: Ledger, space: str = "main") -> bool:
    """The text was committed by itself in an earlier process than the one that
    wrote over it, at most AGE before, and nothing synced that .git's branches
    between."""
    if kept.alone is None or kept.alone["run"] >= kept.over["run"]:
        return False
    log = ledger.log
    committed, over = log.at_line(kept.alone["begun"]), log.at_line(kept.over["ended"] or kept.over["begun"])
    if ledger.time(log.at_line(kept.over["begun"])) - ledger.time(log.at_line(kept.alone["ended"] or kept.alone["begun"])) > AGE:
        return False
    return not _synced(log, f"{space}/.git/refs/heads", committed, over)


def move_open(ledger: Ledger, k: int, i: int, there: dict, log: str, ids: list[str], folder: Path, name: str) -> str:
    """The limit met for a move (mark i) whose record a start left open, "" for
    none; name: the new one of the page asked for, where it is in both spaces.
    The log names the record as left or not finished, and all pages and uploads
    are over, whole: what is in neither space, or missing in the new one, is
    beyond any limit. And:

    - the page was edited by hand (moved_file), and no other's old copy is cut;
    - or both copies of everything are whole; and one of its spaces is closed,
      or has no repository, or an earlier start left it open too and a save
      there came after."""
    move = ledger.marks[i]["move"]
    if not all(re.search(rf"A sequence {re.escape(its)} (has its part in the store .* left|isn't finished)", log) for its in ids):
        return ""
    if any(there.get(thing) != [value] for thing, value in gives(move).items() if thing[0] in ("page", "upload") and value is not None):
        return ""
    cut = [old for old in move["pages"] if there.get(("page", old), [None])[0] != ledger.value(old, i - 1)]
    if name and moved_file(ledger, k, name) and all(move["pages"][old] == name or ("page", old) not in there for old in cut):
        return MOVED_FILE
    if cut:
        return ""
    if move["task"] and set(there.get(("task", task := move["task"][0]), [])) != {move["task"][1]} | held("task", ledger.value(task, i - 1, "task")):
        return ""
    spaces = (move["from"], move["to"])
    closed = any(said[:1] == "[" and json.loads(said)[2] for s in spaces for said in there.get(("space", s), []))
    not_made = any(not (folder / s / ".git").is_dir() for s in spaces)
    later = [m for n, m in ledger.begun_by(k) if n > i]
    started = next((n for n, m in enumerate(later) if m["name"] == "start" and m["ended"] is not None), len(later))
    saved = any(m["how"] == VERSION and any(kind != "space" and name.startswith(f"{s}/") for kind, name, _ in m["did"] for s in spaces)
                for m in later[started + 1:])
    return MOVE_LEFT if closed or not_made or saved else ""


def moved_file(ledger: Ledger, k: int, name: str) -> bool:
    """Whether the page came to this name by a move begun before op k, right
    after a person's edit of it in place, at most AGE old at the cut, that
    nothing of Zonewiki's had written or committed since."""
    for i, mark in reversed(ledger.begun_by(k)):
        if not any((kind, its) == ("page", name) for kind, its, _ in mark["did"]) and name not in mark.get("move", {}).get("texts", {}):
            continue
        if "move" not in mark or name not in mark["move"]["texts"]:
            if mark["name"] == "start":     # it finished the move
                continue
            return False
        old = next(old for old, new in mark["move"]["pages"].items() if new == name)
        for n, by in reversed(list(enumerate(ledger.marks[:i]))):
            if old in ledger.committed(n):
                return False
            if any((kind, its) == ("page", old) for kind, its, _ in by["did"]):
                return by["how"] == PLACE and ledger.time(k) - ledger.time(ledger.sent[n]) <= AGE
        return False
    return False


def _synced(log: Log, folder: str, begin: int, end: int) -> bool:
    """Whether a sync of the whole .git ran there: it alone syncs this folder."""
    node = state(log, whole(log, end)).get(folder)
    return node is None or any(op.kind == "syncall" or op.kind == "sync" and op.inodes[0] == node.inode for op in log.ops[begin:end])
