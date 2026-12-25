"""The limits accepted of Zonewiki's saving: what an oracle counts under a name
instead of reporting it. Each is asked with all that is known and says yes only
within its own words; anything beyond them stays a finding. No limit is added,
or widened, to silence a finding."""

import json
import re
from collections.abc import Callable
from dataclasses import dataclass, field
from pathlib import Path

from tests.crash.fsmodel import AGE, Log, state, whole
from tests.crash.ledger import HAND, PERSONS, VERSION, Kept, Ledger, blob, gives, held, saved, space_of, task_space
from tests.crash.trace import HeldOut

LAST_HALF_MINUTE = "design-last-half-minute"
PERSONS_COMMIT = "design-persons-commit-lost"
LOG_CUT = "design-branch-log-cut"
KILLED_SAVE = "design-killed-save-open"
DUE_SYNC = "putoff-due-sync-forgotten"
YOUNG_LOCK = "design-young-lock"
ON_LOST = "design-persons-on-lost"
MOVE_LEFT = "putoff-move-left"
SAVE_PASSED = "design-save-under-persons-lost"
ON_SAVE = "design-persons-whole-on-save"
ON_PERSONS = "design-save-lost-on-persons"
EDIT_IN_SAVE = "design-edit-in-saves-commit"
GIT_HELD = "design-persons-git-held"
LOCK_BOUND = 1.0     # seconds a commit waits for another git's lock (lockBound in go/internal/gitstore/lockwait.go)

SAID = {
    LAST_HALF_MINUTE: "After a power cut the last half minute's history entries may be gone, never the text a page had last",
    PERSONS_COMMIT: "a person's commit git didn't sync is lost, or a text in it: the history is left to the admin, /changes fails for its readers, "
                    "and a move into or out of the space waits",
    ON_LOST: "a person's whole commit stands on one of Zonewiki's the cut lost: the history is left to the admin, /changes fails for its readers, "
             "and a move into or out of the space waits",
    LOG_CUT: "the cut ended git's branch log within its last line, and the note doesn't have that line's commit: whose it is can't be told, "
             "and the history is left to the admin, with what follows as above",
    KILLED_SAVE: "a server killed between a save's commit and its closing line in the note, and a cut within the minute that lost the commit: "
                 "whose it is can't be told, and the history is left to the admin, with what follows as above",
    DUE_SYNC: "A restart forgets a due sync: a text committed by itself in one process, written over within 40 s by a later one, then a cut",
    YOUNG_LOCK: "a git's lock younger than a minute is left, with a line in the log; the start after the minute mends the rest",
    MOVE_LEFT: "a move's part still open in a space closed or not made at a start, or held and saved to, is left to an admin, both copies whole",
    SAVE_PASSED: "a person's last commit is lost on a save's whole one, whose line in the note is open and which no log of the branch names: "
                 "both are given up and named, and the save's texts are committed anew",
    ON_SAVE: "the cut emptied the branch's file as a person had committed on Zonewiki's last commit, and lost none: whether theirs is the "
             "branch's isn't Zonewiki's to say, and the history is left to the admin, with what follows as above",
    ON_PERSONS: "a person committed between a save's line in the note and its commit, and the cut lost that commit, its closing line and the "
                "log's, or the branch's file: whose it is can't be told, and the history is left to the admin, with what follows as above",
    EDIT_IN_SAVE: "a person's edit made while a save ran went into the save's commit, and the cut took the edit's file: the saved text lies there "
                  "without its commit until the page's next save, as the note's commit is in the history",
    GIT_HELD: "a write is refused, with nothing changed, as a person's git held the space's index for longer than a save waits (a second) while a text there had to be committed first",
}

# A start's reasons for leaving a history (go/internal/gitrepo/mendhistory.go) that a person's lost commit may be.
_LOST = re.compile(r"the lost commit ([0-9a-f]{40,64}) isn't Zonewiki's, or not known to be"
                   r"|someone else's commit ([0-9a-f]{40,64}) (?:stands on the last save's or beside it|is newer than the last save)"
                   r"|the branch's log ends at ([0-9a-f]{40,64}), which isn't Zonewiki's")
_NO_NOTE = "the branch's file is torn, and no line of a saved note can be read"
_LOG_CUT = re.compile(r"the branch's log ends in a cut line from ([0-9a-f]{40,64}) to ([0-9a-f]{40,64}), which isn't Zonewiki's")
NOTHING_CHANGED = ("Nothing was changed: what this would change couldn't all be read or saved first. "      # MsgNothingChanged in go/internal/wiki/messages.go
                   "Try again, or ask whoever runs this wiki to look at Zonewiki's log.")
_ASKS = {"save": "/edit/", "move page": "/rename/"}     # the operations met so refused: where each asks
LANDING = 60.0      # seconds: landingTakes there
NOTE = "zonewiki-saved"
NOTES = (NOTE + ".old", NOTE)       # the older lines first


@dataclass
class Told:
    """What the image has to tell whose a lost commit is, before a start."""
    note: list[dict] = field(default_factory=list)  # the saved note's whole lines
    log: str = ""                                   # the branch's log, from the wiki's top
    logged: bytes = b""                             # what it holds
    heads: bytes = b""                              # what HEAD's log does


def note_lines(text: str) -> list[dict]:
    """The saved note's whole lines."""
    out = []
    for line in text.splitlines():
        try:
            said = json.loads(line)
        except ValueError:      # the end of a note cut short
            continue
        if isinstance(said, dict):
            out.append(said)
    return out


def last_half_minute(ages: list[float], o1_o2_hold: bool) -> bool:
    """Commits gone, each this many seconds old at the cut."""
    return o1_o2_hold and all(age <= AGE for age in ages)


def persons_commit(reason: str, space: str, ledger: Ledger, k: int, torn: list[tuple[str, int]], line: list[tuple[str, int]],
                   o1_holds: bool) -> str:
    """The commit this is met for, "" where it isn't. reason: why the start
    left this space's history, in the log's words; torn: the space's commits
    the image doesn't hold whole (oracles.rest), newest first. The reason names
    the commit; or it says that the branch's file is torn and no line of a note
    can be read, and then all that are lost are a person's, and the recording
    says why the newest of Zonewiki's under them has no note (_needs_no_note;
    line: the history with nothing lost).
    The image doesn't hold it whole, a person made it in this space, it wasn't
    synced (git's own way, or the cut came before the sync ended), it was at
    most AGE old at the cut before op k, and every last text is there. It speaks
    of this commit alone: whatever else the history lost is asked by itself."""
    persons = _unsynced(ledger, k, space)
    if named := _LOST.fullmatch(reason):
        its = named[named.lastindex]
    elif reason == _NO_NOTE:
        lost = [sha for sha, at in torn if sha in persons or at + 1 <= ledger.time(k) or _made(ledger, k, space, sha)]
        shas = [sha for sha, _ in line]
        under = shas[shas.index(lost[-1]) + 1:] if lost and lost[-1] in shas else []
        save = next((n for n, sha in enumerate(under) if _zonewikis(ledger, sha)), None)
        if save is None or not set(lost) <= persons or not _needs_no_note(ledger, k, space, under[save], next(iter(under[save + 1:]), "")):
            return ""
        its = lost[0]
    else:
        return ""
    return its if o1_holds and its in persons and its in {sha for sha, _ in torn} else ""


def _unsynced(ledger: Ledger, k: int, space: str) -> set[str]:
    """The commits a person made in the space that a cut before op k may lose."""
    return {mark["sha"] for i, mark in ledger.begun_by(k) if mark["how"] == PERSONS and mark.get("space", "main") == space
            and not (mark["synced"] and ledger.is_answered(i, k)) and ledger.time(k) - ledger.sent_at(i) <= AGE}


def _zonewikis(ledger: Ledger, sha: str) -> bool:
    """Whether a commit of the run's history is no person's."""
    return all(mark.get("sha") != sha for mark in ledger.marks if mark["how"] == PERSONS)


def log_cut(reason: str, space: str, ledger: Ledger, k: int, torn: list[tuple[str, int]], told: Told, o1_holds: bool) -> bool:
    """The log's last line is cut in the image, maybe right behind its second
    id, and was whole before op k; the commit it was to name isn't whole in the
    image, and is Zonewiki's or a person's that wasn't synced, at most AGE old;
    and no whole line of the note has it, which would tell whose it is. For
    Zonewiki's the note's last line is its save's, open, and the recording has
    the one that closes it (_closed)."""
    if not (named := _LOG_CUT.fullmatch(reason)) or not o1_holds:
        return False
    sha, last = named[2], told.logged.rpartition(b"\n")[2]
    lost = any(its == sha and ledger.time(k) - at <= AGE + 1 for its, at in torn)
    if not lost or not (_zonewikis(ledger, sha) or sha in _unsynced(ledger, k, space)) or any(sha in (line.get("made"), line.get("head")) for line in told.note):
        return False
    if _zonewikis(ledger, sha) and not (_ends_with(told.note, sha, named[1]) and _closed(ledger, sha)):
        return False
    was = state(ledger.log, whole(ledger.log, k)).get(told.log)
    return (last + b" ").startswith(f"{named[1]} {sha} ".encode()) and was is not None and was.data.startswith(told.logged) and b"\n" in was.data[len(told.logged):]


def killed_save(reason: str, space: str, ledger: Ledger, k: int, torn: list[tuple[str, int]], line: list[tuple[str, int]], told: Told,
                o1_holds: bool) -> bool:
    """The lost commit is Zonewiki's, by the recording made in a run that was
    killed at most LANDING before op k; and the image's note has its save open:
    the line that begins it stands on the commit's parent (line: the history
    with nothing lost), the next one is a later save's, on the commit. The
    recording has no line that closes it: else the image lost that one."""
    named, shas = _LOST.fullmatch(reason), [sha for sha, _ in line]
    if not named or not (sha := named[1]) or not o1_holds or sha not in {its for its, _ in torn} or not _zonewikis(ledger, sha):
        return False
    parent = next(iter(shas[shas.index(sha) + 1:]), None)
    is_open = any(a.get("head") == parent and "at" in a and b.get("head") == sha and "at" in b for a, b in zip(told.note, told.note[1:]))
    if not is_open or any(its.get("made") == sha for its in told.note) or _closed(ledger, sha):
        return False
    first = 0
    for n, mark in enumerate(ledger.marks[1:], 1):
        if mark["run"] == ledger.marks[first]["run"]:
            continue
        if ledger.sent[n] < k and _killed(ledger, n - 1) and ledger.time(k) - ledger.sent_at(n - 1) <= LANDING:
            if _made(ledger, ledger.sent[n], space, sha) and not _made(ledger, ledger.sent[first], space, sha):
                return True
        first = n
    return False


def save_passed(went: tuple[str, str, set[str]], space: str, ledger: Ledger, k: int, head: str, given_up: str, torn: list[tuple[str, int]],
                line: list[tuple[str, int]], told: Told, o1_holds: bool) -> bool:
    """A start went back over given_up, the image's newest whole commit. went:
    from where to where, and what it named (oracles._went_back). The image's
    branch names a person's commit (head) that wasn't synced and isn't whole;
    given_up is Zonewiki's and stands right under it (line: the history with
    nothing lost); the note's last line is open on given_up's parent, where the
    branch went, and the recording has the one that closes it (_closed); no
    line of the branch's log has either; both are named."""
    under = [sha for sha, _ in line]
    under = under[under.index(head):][:3] if head in under else []
    if not o1_holds or len(under) < 3 or under[1] != given_up or head not in _unsynced(ledger, k, space) or head not in {sha for sha, _ in torn}:
        return False
    last = told.note[-1] if told.note else {}
    return (_zonewikis(ledger, given_up) and _closed(ledger, given_up) and "at" in last and last.get("head") == under[2]
            and went[:2] == (head, under[2]) and {head, given_up} <= went[2] and not any(sha.encode() in told.logged for sha in under[:2]))


def _killed(ledger: Ledger, last: int) -> bool:
    """Whether the run whose last mark this is ended by a kill."""
    return ledger.marks[last]["name"] == "kill" or any(ledger.marks[n]["ended"] is None for n in ledger.group(last) or [last])


def _made(ledger: Ledger, k: int, space: str, sha: str) -> bool:
    """Whether the commit was there before op k, by the recording: its time is
    of the second."""
    return f"{space}/.git/objects/{sha[:2]}/{sha[2:]}" in state(ledger.log, whole(ledger.log, k))


def persons_on_lost(named: set[str], standing: set[str], o1_holds: bool) -> bool:
    """A history left as it is. named: the commits the log gives as its reason;
    standing: a person's whole commits that stand on one of Zonewiki's the cut
    lost, and the lost ones, as the image's objects say (oracles.on_lost). A
    reason that names no commit, or any other, is something else's."""
    return o1_holds and bool(named) and named <= standing


def persons_on_save(reason: str, space: str, ledger: Ledger, k: int, head: str, torn: list[tuple[str, int]], line: list[tuple[str, int]], told: Told,
                    o1_holds: bool) -> bool:
    """The commit the reason names is a person's, made in this space, not
    synced, at most AGE old at the cut before op k, and the newest there was
    then (line: the history with nothing lost); no commit made before the cut
    is lost. It stands on Zonewiki's last save, the note's last line, open or
    closed; the branch's log ends with its whole line; and the branch's file
    gives no commit (head).

    Or the reason says that no line of a note can be read, as the image has
    none, and names no commit: the newest whole one is such a person's, on one
    of Zonewiki's, and the recording says why that one has no note
    (_needs_no_note). Its whole line may then end HEAD's log alone, where the
    branch's ends with the whole line of the commit under it."""
    named, shas = _LOST.fullmatch(reason), [sha for sha, _ in line]
    no_note = reason == _NO_NOTE and not told.note
    if not no_note and (not named or "stands on the last save's" not in reason) or not o1_holds or head:
        return False
    sha = named[2] if named else next(iter(shas[len(torn):]), "")
    if sha not in shas or sha not in _unsynced(ledger, k, space):
        return False
    newer, under = [(its, at) for its, at in line[:shas.index(sha)]], shas[shas.index(sha) + 1:]
    # torn ends before the first commit that is whole: with just the newer ones in it, sha is.
    if torn != newer or any(at + 1 <= ledger.time(k) or _made(ledger, k, space, its) for its, at in newer) or not under or not _zonewikis(ledger, under[0]):
        return False
    theirs, parent = f"{under[0]} {sha} ".encode(), under[1] if len(under) > 1 else ""
    if no_note:
        if not _needs_no_note(ledger, k, space, under[0], parent):
            return False
        branchs = _last_line(told.logged)
        return branchs.startswith(theirs) or branchs.split(b" ")[1:2] == [under[0].encode()] and _last_line(told.heads).startswith(theirs)
    return _ends_with(told.note, under[0], parent) and _last_line(told.logged).startswith(theirs)


def _ends_with(note: list[dict], sha: str, parent: str) -> bool:
    """Whether the note's last line is of the save that made sha on parent,
    closed or open."""
    last = note[-1] if note else {}
    return last.get("made") == sha or "at" in last and last.get("head") == parent


def _closed(ledger: Ledger, sha: str) -> bool:
    """Whether the recording has the note's line that closes the save that made
    sha, before the cut or after it: one never written wasn't lost in the cut."""
    return any(op.kind == "write" and f'"made":"{sha}"'.encode() in op.data for op in ledger.log.ops)


def _changes(mark: dict, space: str) -> bool:
    """Whether the mark's operation changed a file of the space's repository. A
    task deleted may have been in any."""
    def its(kind: str, name: str, value: str | None) -> str:
        if kind != "task":
            return space_of(name)
        return task_space(value) if (value or "")[:1] == "[" else space

    return any(kind != "space" and its(kind, name, value) == space for kind, name, value in mark["did"])


def _needs_no_note(ledger: Ledger, k: int, space: str, sha: str, parent: str) -> bool:
    """Whether the recording has no note in the space before op k, and says why
    sha, the newest save's commit, on parent, has none: the last note removed
    ended with its save, after it was made; or none was, and it came with the
    base. No save sent after it was made was answered: that one would have a
    commit or a note. Else the note was never written, went too early or was
    lost in the cut; or it can't be told, as where a pack has the commit."""
    git, now = f"{space}/.git", state(ledger.log, whole(ledger.log, k))
    if git not in now or any(f"{git}/{name}" in now for name in NOTES):
        return False
    if any(saved(mark) and ledger.is_answered(i, k) and _changes(mark, space) and _made(ledger, ledger.sent[i], space, sha) for i, mark in ledger.begun_by(k)):
        return False
    slots = [((now[git].inode, name, None),) for name in NOTES]     # a rename has two
    gone = max((i for i, op in enumerate(ledger.log.ops[:k]) if op.slots in slots), default=None)
    if gone is None or not _made(ledger, gone, space, sha):
        return gone is None and _made(ledger, 0, space, sha)
    was = state(ledger.log, whole(ledger.log, gone))
    return _ends_with([line for name in NOTES if (node := was.get(f"{git}/{name}")) for line in note_lines(node.data.decode(errors="replace"))], sha, parent)


def _last_line(log: bytes) -> bytes:
    """A log's, where it is whole."""
    return log.splitlines()[-1] if log.endswith(b"\n") else b""


def save_on_persons(reason: str, space: str, ledger: Ledger, k: int, head: str, torn: list[tuple[str, int]], line: list[tuple[str, int]], told: Told,
                    o1_holds: bool) -> bool:
    """The lost commit the reason names is Zonewiki's, at most AGE old at the
    cut before op k. It stands on a person's whole commit, made in this space
    on the Head of the note's last line, which is open. The branch's file
    (head) names it, and the branch's log ends with the person's whole line; or
    the file gives no commit, and the log ends with that line and its own. No
    other commit made before the cut is lost (line: the history with nothing
    lost). And the recording has the note's line that closes the save, before
    the cut or after it: one never written wasn't lost in the cut."""
    named, shas = _LOST.fullmatch(reason), [sha for sha, _ in line]
    if not named or not (sha := named[1] or named[3]) or not o1_holds or head != (named[1] or "") or sha not in shas or not _zonewikis(ledger, sha):
        return False
    n, now = shas.index(sha), ledger.time(k)
    under, at = shas[n + 1:n + 3], line[n][1]
    # torn ends before the first commit that is whole: so the one under sha is.
    if len(under) < 2 or torn != [(its, made) for its, made in line[:n + 1]] or any(made + 1 <= now or _made(ledger, k, space, its) for its, made in torn[:n]):
        return False
    if not (at + 1 <= now or _made(ledger, k, space, sha)) or now - at > AGE + 1:
        return False
    if not _closed(ledger, sha):
        return False
    persons = {mark["sha"] for _, mark in ledger.begun_by(k) if mark["how"] == PERSONS and mark.get("space", "main") == space}
    last, ends = told.note[-1] if told.note else {}, [f"{under[1]} {under[0]} ".encode()] + ([] if named[1] else [f"{under[0]} {sha} ".encode()])
    lines = told.logged.splitlines()[-len(ends):]
    return (under[0] in persons and under[1] not in persons and "at" in last and last.get("head") == under[1]
            and told.logged.endswith(b"\n") and len(lines) == len(ends) and all(its.startswith(begins) for its, begins in zip(lines, ends)))


def edit_in_save(name: str, lies: list[int], text_in: Callable[[str, str], str], ledger: Ledger, k: int, i: int, told: Told,
                 line: set[str]) -> bool:
    """The page name lies as mark i, a save, was answered, without a commit; or
    with a text from before mark i, a change that was to commit it first (noted).
    The note's last line that has the file has it as it lies (lies: its time
    and size) and is closed by a commit in the history (line: its commits), one
    made while mark i ran, which has ended; and
    the page's text there (text_in: its id) is a person's edit of it made while
    the save ran. The cut before op k took that edit's file: with nothing lost
    the page has the edit's text. So it is never met after a kill, which takes
    nothing (o6 doesn't ask it then)."""
    file = name.removeprefix(f"{space_of(name)}/")
    n = max((n for n, its in enumerate(told.note) if file in its.get("files", {})), default=None)
    if n is None or told.note[n]["files"][file] != lies:
        return False
    closes = told.note[n + 1] if n + 1 < len(told.note) else {}
    if closes.get("parent") != told.note[n].get("head") or closes.get("made") not in line:
        return False
    save, text = ledger.marks[i], text_in(closes["made"], file)
    if save["ended"] is None or _made(ledger, ledger.sent[i], space_of(name), closes["made"]) \
            or not _made(ledger, min(ledger.answered[i], k), space_of(name), closes["made"]):
        return False
    was = state(ledger.log, whole(ledger.log, k)).get(name)
    if was is None or blob(was.data) != text:
        return False
    return any(mark["how"] in HAND and mark["begun"] < save["ended"] and (mark["ended"] is None or save["begun"] < mark["ended"])
               and any((kind, its) == ("page", name) and value is not None and blob(value) == text for kind, its, value in mark["did"])
               for mark in ledger.marks)


def git_held(mark: dict, group: list[dict], top: str, outs: list[HeldOut]) -> HeldOut | None:
    """The refusal in outs (trace.held_out) that was mark's, one of group's
    several writers. It was answered 500 in these words alone and changed
    nothing, as far as what lies there shows; the server's log said while it
    ran that this kind of request met a space's index lock, one a person's git
    had made and held for longer than a save waits; and that git's commit in the
    space, which it made, ran then."""
    if mark.get("wrong", "").rstrip("\n") != f"{mark['name']} by {mark.get('user')} was answered 500: {NOTHING_CHANGED}" or mark["ended"] is None:
        return None
    if not mark.get("refused") or mark["did"] or any(" leaves what is there: " in its.get("wrong", "") for its in group):
        return None
    for out in outs:
        if (out.held > LOCK_BOUND and mark["name"] in _ASKS and out.path.startswith(_ASKS[mark["name"]]) and mark["begun"] <= out.met and out.at < mark["ended"]
                and any(its["how"] == PERSONS and its.get("sha") and its["begun"] <= out.met and (its["ended"] is None or out.met < its["ended"])
                        and out.lock == f"{top}/{its['space']}/.git/index.lock" for its in group)):
            return out
    return None


def due_sync(kept: Kept, ledger: Ledger, space: str = "main") -> bool:
    """The text was committed by itself in an earlier process than the one that
    wrote over it, at most AGE before, and nothing synced that .git's branches
    between."""
    if kept.alone is None or kept.alone["run"] >= kept.over["run"]:
        return False
    log = ledger.log
    committed, over = log.at_line(kept.alone["begun"]), log.at_line(kept.over["ended"] or kept.over["begun"])
    if ledger.sent_at(next(i for i, m in enumerate(ledger.marks) if m is kept.over)) - ledger.time(log.at_line(kept.alone["ended"] or kept.alone["begun"])) > AGE:
        return False
    return not _synced(log, f"{space}/.git/refs/heads", committed, over)


def record_waits(its: str, log: str, folder: Path, accepted: dict[str, str]) -> str:
    """The limit a record left open is part of, "" for none. accepted: the
    spaces whose history a start left as it is within a limit, and which. The
    log's last line on the record says that its part in such a space waits, as
    git can't answer there: the part's commit can't be told, or the part didn't
    land for the index the cut emptied."""
    lines = re.findall(rf"equence {re.escape(its)} (.*)", log)
    said = re.match(r"isn't finished and removed: its (?:first )?part in the store \"([^\"]+)\" (.*)", lines[-1]) if lines else None
    if not said or said[1] not in accepted:
        return ""
    store, index = re.escape(said[1]), re.escape(str(folder / said[1] / ".git" / "index"))
    waits = (rf"(?:is in place|has \d+ of its \d+ files placed), its commit can't be told(?: \(|: ){store}: gitstore: git .*",
             rf"didn't land: {store}: git .* failed: fatal: {index}: index file smaller than expected")
    return accepted[said[1]] if any(re.fullmatch(way, said[2]) for way in waits) else ""


def move_open(ledger: Ledger, k: int, i: int, there: dict, log: str, ids: list[str], folder: Path, accepted: dict[str, str]) -> str:
    """The limit met for a move (mark i) whose records (ids) a start left open,
    "" for none. The log names each as left or not finished, and all pages and
    uploads are over, whole, and no old copy is cut: what is in neither space, or
    missing in the new one, is beyond any limit. And:

    - each record waits for a history left as it is (record_waits; accepted is
      its);
    - or both copies of everything are whole; and one of its spaces is closed,
      or has no repository, or an earlier start left it open too and a save
      there came after."""
    move = ledger.marks[i]["move"]
    if not all(re.search(rf"A sequence {re.escape(its)} (has its part in the store .* left|isn't finished)", log) for its in ids):
        return ""
    if any(there.get(thing) != [value] for thing, value in gives(move).items() if thing[0] in ("page", "upload") and value is not None):
        return ""
    olds = {old: there[thing][0] for old in move["pages"] if (thing := ("page", old)) in there}
    if any(text != ledger.value(old, i - 1) for old, text in olds.items()):
        return ""
    if move["task"] and set(there.get(("task", task := move["task"][0]), [])) != {move["task"][1]} | held("task", ledger.value(task, i - 1, "task")):
        return ""
    if all(waits := [record_waits(its, log, folder, accepted) for its in ids]):
        return waits[0]
    if len(olds) < len(move["pages"]):
        return ""
    spaces = (move["from"], move["to"])
    closed = any(said[:1] == "[" and json.loads(said)[2] for s in spaces for said in there.get(("space", s), []))
    not_made = any(not (folder / s / ".git").is_dir() for s in spaces)
    later = [m for n, m in ledger.begun_by(k) if n > i]
    started = next((n for n, m in enumerate(later) if m["name"] == "start" and m["ended"] is not None), len(later))
    saved = any(m["how"] == VERSION and any(kind != "space" and name.startswith(f"{s}/") for kind, name, _ in m["did"] for s in spaces)
                for m in later[started + 1:])
    return MOVE_LEFT if closed or not_made or saved else ""


def _synced(log: Log, folder: str, begin: int, end: int) -> bool:
    """Whether a sync of the whole .git ran there: it alone syncs this folder."""
    node = state(log, whole(log, end)).get(folder)
    return node is None or any(op.kind == "syncall" or op.kind == "sync" and op.inodes[0] == node.inode for op in log.ops[begin:end])
