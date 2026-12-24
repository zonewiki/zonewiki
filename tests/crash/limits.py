"""The limits accepted of Zonewiki's saving: what an oracle counts under a name
instead of reporting it. Each is asked with all that is known and says yes only
within its own words; anything beyond them stays a finding. No limit is added,
or widened, to silence a finding."""

import re

from tests.crash.fsmodel import AGE, Log, state, whole
from tests.crash.ledger import Kept, Ledger

LAST_HALF_MINUTE = "design-last-half-minute"
PERSONS_COMMIT = "design-persons-commit-lost"
DUE_SYNC = "putoff-due-sync-forgotten"
YOUNG_LOCK = "design-young-lock"

SAID = {
    LAST_HALF_MINUTE: "After a power cut the last half minute's history entries may be gone, never the text a page had last",
    PERSONS_COMMIT: "a person's commit git didn't sync is lost, and the history it was the last of left as it is (one that can't be told)",
    DUE_SYNC: "A restart forgets a due sync: a text committed by itself in one process, written over within 40 s by a later one, then a cut",
    YOUNG_LOCK: "a git's lock younger than a minute is left, with a line in the log; the start after the minute mends the rest",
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


def _synced(log: Log, folder: str, begin: int, end: int) -> bool:
    """Whether a sync of the whole .git ran there: it alone syncs this folder."""
    node = state(log, whole(log, end)).get(folder)
    return node is None or any(op.kind == "syncall" or op.kind == "sync" and op.inodes[0] == node.inode for op in log.ops[begin:end])
