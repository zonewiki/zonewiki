"""The limits accepted of Zonewiki's saving: what an oracle counts under a name
instead of reporting it. Each is asked with all that is known and says yes only
within its own words; anything beyond them stays a finding. No limit is added,
or widened, to silence a finding."""

import hashlib
import json
import re
import zlib
from collections.abc import Callable
from dataclasses import dataclass, field
from pathlib import Path

from tests.crash.fsmodel import AGE, Log, Node, state, whole
from tests.crash.ledger import HAND, PERSONS, SAFE, VERSION, Kept, Ledger, blob, gives, held, saved, space_of, task_space
from tests.crash.trace import HeldOut

LAST_HALF_MINUTE = "design-last-half-minute"
PERSONS_COMMIT = "design-persons-commit-lost"
DUE_SYNC = "putoff-due-sync-forgotten"
YOUNG_LOCK = "design-young-lock"
ON_LOST = "design-persons-on-lost"
MOVE_LEFT = "putoff-move-left"
SAVE_PASSED = "design-save-under-persons-lost"
ON_SAVE = "design-persons-whole-on-save"
GIVEN_UP = "design-given-up-beside"
LOG_BEHIND = "design-log-behind"
EDIT_IN_SAVE = "design-edit-in-saves-commit"
GIT_HELD = "design-persons-git-held"
REFUSED_TEXT = "design-refused-text-under-edit"
REFUSED_RUNNING = "design-refused-save-running"
REFUSED_DELETE = "design-refused-delete-running"
LOCK_BOUND = 1.0     # seconds a commit waits for another git's lock (lockBound in go/internal/gitstore/lockwait.go)

SAID = {
    LAST_HALF_MINUTE: "After a power cut the last half minute's history entries may be gone, never the text a page had last",
    PERSONS_COMMIT: "a person's commit git didn't sync is lost, or a text in it, and neither a note nor git's branch log is left to show the way back, "
                    "or that log says a pull, a merge or a reset brought it: the history is left to the admin, /changes fails for its readers, "
                    "and a move into or out of the space waits",
    ON_LOST: "a person's whole commit stands on one the cut lost, and is never given up: the history is left to the admin, /changes fails for its readers, "
             "and a move into or out of the space waits",
    DUE_SYNC: "A restart forgets a due sync: a text committed by itself in one process, written over within 40 s by a later one, then a cut",
    YOUNG_LOCK: "a git's lock younger than a minute is left, with a line in the log; the start after the minute mends the rest",
    MOVE_LEFT: "a move's part still open in a space closed or not made at a start, or held and saved to, is left to an admin, both copies whole",
    SAVE_PASSED: "a person's last commit is lost on a save's whole one, whose line in the note is open and which no log of the branch names: "
                 "both are given up and named, and the save's texts are committed anew",
    ON_SAVE: "the cut emptied the branch's file as a person had committed on Zonewiki's last commit, and took their line from the branch's log: "
             "whether theirs is the branch's isn't Zonewiki's to say, and the history is left to the admin, with what follows as above",
    GIVEN_UP: "a whole commit of Zonewiki's that an earlier start gave up, and named, still lies in the repository until git prunes it (two weeks), "
              "and holds up a way back to the last known place: the history is left to the admin, with what follows as above",
    LOG_BEHIND: "two cuts, the first of which took the end of git's logs and nothing else, and as the first commit after it a person's, which the second took "
                "with all the logs had of it: nothing left says that the branch was at the whole commit under it, and the history is left to the admin, "
                "with what follows as above",
    EDIT_IN_SAVE: "a person's edit made while a save ran went into the save's commit, and the cut took the edit's file: the saved text lies there "
                  "without its commit until the page's next save, as the note's commit is in the history",
    GIT_HELD: "a write is refused, with nothing changed, as a person's git held the space's index for longer than a save waits (a second) while a text there had to be committed first",
    REFUSED_TEXT: "a person's edit came over a save just placed, which was then refused as the page had changed, and the cut took the edit's file: "
                  "the refused text lies there without a commit, as it did before the edit, and the text before both is in the history",
    REFUSED_RUNNING: "the cut came while a save ran that had placed its text, and was refused only later: the text lies there, as any running save may leave it, "
                     "and the one before it is in the history",
    REFUSED_DELETE: "the cut came while a delete ran that had taken the page away, and was refused only later: the page is gone, as any running delete may leave it, "
                    "and its text is in the history",
}

# A start's reasons for leaving a history (go/internal/gitrepo/mend*.go) that a limit may be. Any other words are a finding.
_LOST = re.compile(r"the lost commit ([0-9a-f]{40,64}) isn't Zonewiki's, or not known to be")
_WHOLE = re.compile(r"the commit ([0-9a-f]{40,64}) is whole itself and stands on what is lost; it isn't Zonewiki's, or not known to be")
_BESIDE = re.compile(r"someone else's commit ([0-9a-f]{40,64}) (stands on the last save's or beside it|is newer than the last save"
                     r"|is newer than what is lost, and isn't on the way back|stood on the branch, or beside it, and isn't on the way back)")
_ENDS = re.compile(r"the branch's log ends at ([0-9a-f]{40,64}), which isn't Zonewiki's")
_TAKEN = re.compile(r"the commit ([0-9a-f]{40,64}) isn't broken itself, and not known to be as the last save made it")
_STOOD = "stood on the branch, or beside it, and isn't on the way back"
_NEWER = "is newer than what is lost, and isn't on the way back"
_NO_NOTE = "the branch's file is torn, and no line of a saved note can be read"
_NOT_BY_HAND = (b"pull", b"merge", b"reset:")       # the log's words for what a repair doesn't go back past
NOTHING_CHANGED = ("Nothing was changed: what this would change couldn't all be read or saved first. "      # MsgNothingChanged in go/internal/wiki/messages.go
                   "Try again, or ask whoever runs this wiki to look at Zonewiki's log.")
_ASKS = {"save": "/edit/", "move page": "/rename/"}     # the operations met so refused: where each asks
NOTE = "zonewiki-saved"
NOTES = (NOTE + ".old", NOTE)       # the older lines first


@dataclass
class Told:
    """What the image has to tell whose a lost commit is, before a start."""
    note: list[dict] = field(default_factory=list)  # the saved note's whole lines
    logged: bytes = b""                             # what the branch's log holds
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


def persons_commit(reason: str, space: str, ledger: Ledger, k: int, torn: list[tuple[str, int]], line: list[tuple[str, int]], told: Told,
                   o1_holds: bool) -> str:
    """The commit this is met for, "" where it isn't. reason: why the start
    left this space's history, in the log's words; torn: the space's commits
    the image doesn't hold whole (oracles.rest), newest first.

    The image has no note and nothing of the branch's log, so nothing shows a
    way back. The reason names the commit; or it says that the branch's file is
    torn and no line of a note can be read, and then all that are lost are a
    person's. The recording says why the newest of Zonewiki's under them has no
    note (_needs_no_note; line: the history with nothing lost). Or the reason
    names it, and the branch's log says that a pull, a merge or a reset brought it.

    The image doesn't hold it whole, a person made it in this space, it wasn't
    synced (git's own way, or the cut came before the sync ended), it was at
    most AGE old at the cut before op k, and every last text is there. It speaks
    of this commit alone: whatever else the history lost is asked by itself."""
    persons, named = _unsynced(ledger, k, space), _LOST.fullmatch(reason)
    if named and _brought(told.logged, named[1]):
        its = named[1]
    elif (named or reason == _NO_NOTE) and not told.note and not told.logged:
        lost = [sha for sha, at in torn if sha in persons or at + 1 <= ledger.time(k) or _made(ledger, k, space, sha)]
        shas = [sha for sha, _ in line]
        under = shas[shas.index(lost[-1]) + 1:] if lost and lost[-1] in shas else []
        save = next((n for n, sha in enumerate(under) if _zonewikis(ledger, sha)), None)
        if save is None or not named and not set(lost) <= persons or not _needs_no_note(ledger, k, space, under[save], next(iter(under[save + 1:]), "")):
            return ""
        its = named[1] if named else lost[0]
    else:
        return ""
    return its if o1_holds and its in persons and its in {sha for sha, _ in torn} else ""


def _brought(logged: bytes, sha: str) -> bool:
    """Whether the log's last whole line that set the branch to sha is of a
    pull, a merge or a reset."""
    to = [line for line in logged.splitlines(True) if line.endswith(b"\n") and line.split(b" ")[1:2] == [sha.encode()]]
    return bool(to) and to[-1].partition(b"\t")[2].startswith(_NOT_BY_HAND)


def _unsynced(ledger: Ledger, k: int, space: str) -> set[str]:
    """The commits a person made in the space that a cut before op k may lose."""
    return {mark["sha"] for i, mark in ledger.begun_by(k) if mark.get("sha") in _late(ledger, k, space) and not (mark.get("synced") and ledger.is_answered(i, k))}


def _late(ledger: Ledger, k: int, space: str) -> set[str]:
    """Those a person made in the space at most AGE before op k."""
    return {mark["sha"] for i, mark in ledger.begun_by(k) if mark["how"] == PERSONS and mark.get("sha") and mark.get("space", "main") == space
            and ledger.time(k) - ledger.sent_at(i) <= AGE}


def _zonewikis(ledger: Ledger, sha: str) -> bool:
    """Whether a commit of the run's history is no person's."""
    return all(mark.get("sha") != sha for mark in ledger.marks if mark["how"] == PERSONS)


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


def _made(ledger: Ledger, k: int, space: str, sha: str) -> bool:
    """Whether the commit was there before op k, by the recording: its time is
    of the second."""
    return f"{space}/.git/objects/{sha[:2]}/{sha[2:]}" in state(ledger.log, whole(ledger.log, k))


def persons_on_lost(reason: str, standing: set[str], o1_holds: bool, persons: set[str], whole: set[str] = frozenset()) -> bool:
    """A history left as it is. reason: why, in the log's words, which name one
    commit; standing: a person's whole commits that stand on one the cut lost,
    and the lost ones, as the image's objects say (oracles.on_lost). A reason
    in other words, or that names any other, is something else's; so is one
    that takes a save's commit (one not in persons) at the log's end for
    another's. One that calls the commit not broken, as the start took it for
    the open last save's, is met only for a person's whole one (whole:
    oracles.persons_whole)."""
    named = _LOST.fullmatch(reason) or _WHOLE.fullmatch(reason) or _BESIDE.fullmatch(reason)
    if ends := _ENDS.fullmatch(reason):
        named, standing = ends, standing & persons
    if taken := _TAKEN.fullmatch(reason):
        named, standing = taken, standing & whole
    return o1_holds and named is not None and named[1] in standing


def given_up_beside(reason: str, ledger: Ledger, k: int, heads: dict[str, str], line: list[tuple[str, int]], o1_holds: bool) -> bool:
    """The commit the reason names, in the words for one that only lies there, is
    no person's, and the history with nothing lost (line) hasn't it: one that
    is on the branch, or came back to it, isn't given up. A start before the
    cut, before op k, named it as given up (heads: as Ledger.given_up has them);
    or the recording has the note's line of the save that made it. No mark of a
    person's alone doesn't say whose it is: the marks are of this run."""
    named = _BESIDE.fullmatch(reason)
    if not o1_holds or not named or named[2] != _STOOD or not _zonewikis(ledger, sha := named[1]) or sha in {its for its, _ in line}:
        return False
    return sha in ledger.given_up(k, heads) or _closed(ledger, sha)


def log_behind(reason: str, space: str, ledger: Ledger, k: int, head: str, torn: list[tuple[str, int]], line: list[tuple[str, int]], told: Told,
               reaches: Callable[[str], tuple[set[str], str]], o1_holds: bool) -> bool:
    """The run began with the branch at the commit the reason names, a whole
    history whose log ends before it (_began_behind), as an earlier cut leaves
    it. All that was made on it (line: the history with nothing lost) was made
    in the run and is lost; the first of it is a person's that wasn't synced, at
    most AGE old at the cut before op k, and so the rest is no older. The
    branch's file gives no commit (head), or a lost one.

    So nothing in the image says that the branch was at that commit: no line
    of the run's is left in its log, and neither log nor the note names it. Nor
    did a note that lay there right before the cut: it is synced, so one lost
    is a fault of its own.
    reaches: what a commit reaches there, and why it isn't whole
    (oracles.reachable)."""
    named, shas = _BESIDE.fullmatch(reason), [sha for sha, _ in line]
    if not o1_holds or not named or named[2] not in (_STOOD, _NEWER) or (sha := named[1]) not in shas:
        return False
    n = shas.index(sha)
    newer, under = [(its, at) for its, at in line[:n]], shas[n + 1:]
    if not newer or torn != newer or newer[-1][0] not in _unsynced(ledger, k, space):
        return False
    if head and head not in shas[:n] or sha.encode() in told.logged + told.heads or any(sha in its.values() for its in told.note):
        return False
    was = state(ledger.log, whole(ledger.log, k))
    if any(sha.encode() in node.data for name in NOTES if (node := was.get(f"{space}/.git/{name}"))):
        return False
    ids, broken = reaches(sha)
    return not broken and _began_behind(state(ledger.log, whole(ledger.log, 0)), f"{space}/.git", sha, ids, shas[:n], under, told)


def _began_behind(base: dict[str, Node], git: str, sha: str, ids: set[str], newer: list[str], under: list[str], told: Told) -> bool:
    """Whether in base, before any operation, git's branch was at sha with all
    it reaches (ids) whole, and with none of newer; and its log ended with the
    whole line to one of under. The image's (told) has no whole line more, and
    HEAD's log there has all that the base's had. A pack isn't read: what lies
    in one counts as not whole."""
    def lies(its: str) -> bool:
        node = base.get(f"{git}/objects/{its[:2]}/{its[2:]}")
        try:
            return node is not None and hashlib.sha1(zlib.decompress(node.data)).hexdigest() == its
        except zlib.error:
            return False

    ref = base[f"{git}/HEAD"].data.decode().removeprefix("ref: ").strip() if f"{git}/HEAD" in base else ""
    branch, log, heads = (base.get(f"{git}/{name}") for name in (ref, f"logs/{ref}", "logs/HEAD"))
    if not branch or branch.data.decode(errors="replace").strip() != sha or not log or not told.logged.startswith(log.data) or b"\n" in told.logged[len(log.data):]:
        return False
    if heads and not told.heads.startswith(heads.data):
        return False
    ends = _last_line(log.data).split(b" ")[1:2]
    return ends in [[its.encode()] for its in under] and all(map(lies, ids)) and not any(f"{git}/objects/{its[:2]}/{its[2:]}" in base for its in newer)


def persons_on_save(reason: str, space: str, ledger: Ledger, k: int, head: str, torn: list[tuple[str, int]], line: list[tuple[str, int]], told: Told,
                    o1_holds: bool) -> bool:
    """The commit the reason names is a person's, made in this space, at most
    AGE old at the cut before op k, and whole (line: the history with nothing
    lost). It stands on Zonewiki's last save, the note's last line, open or
    closed; the branch's log ends with the whole line to that save, so the cut
    took theirs; and the branch's file gives no commit (head). Lost of what was
    made before the cut is at most one commit, Zonewiki's right on theirs, where
    the note's last line is open and the recording has the one that closes it
    (_closed).

    Or the image has no note, the recording says why that save has none
    (_needs_no_note), nothing made before the cut is lost, and the whole line
    to theirs ends HEAD's log."""
    named, shas = _BESIDE.fullmatch(reason), [sha for sha, _ in line]
    if not named or not o1_holds or head or (sha := named[1]) not in shas or sha not in _late(ledger, k, space):
        return False
    if bool(told.note) != named[2].startswith("stands on the last save's"):
        return False
    n = shas.index(sha)
    newer, under = [(its, at) for its, at in line[:n]], shas[n + 1:]
    # torn ends before the first commit that is whole: with just the newer ones in it, sha is.
    if torn != newer or not under or not _zonewikis(ledger, under[0]) or _last_line(told.logged).split(b" ")[1:2] != [under[0].encode()]:
        return False
    lost, parent = [its for its, at in newer if at + 1 <= ledger.time(k) or _made(ledger, k, space, its)], under[1] if len(under) > 1 else ""
    if not told.note:
        return not lost and _needs_no_note(ledger, k, space, under[0], parent) and _last_line(told.heads).startswith(f"{under[0]} {sha} ".encode())
    last = told.note[-1]
    if lost and not (lost == shas[n - 1:n] and "at" in last and last.get("head") == under[0] and _zonewikis(ledger, lost[0]) and _closed(ledger, lost[0])):
        return False
    return _ends_with(told.note, under[0], parent) or "at" in last and last.get("head") == under[0]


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


def refused_under_edit(name: str, text: str, ledger: Ledger, k: int, in_history: Callable[[bytes], bool], expected: set[str | None]) -> bool:
    """The page name holds text after a cut before op k, and the recording shows
    that it held it right before a person's edit renamed into place, the last
    change of it: an edit at most AGE old at the cut, its folder not synced since. One
    of the writers beside the edit put it there: a save that meant this very
    text for this page, was refused while it changed it, and answered after the
    edit was in place. The text before that save is one the page must hold
    (expected, the ledger's), else an answered save's was gone already; and it is
    in a commit that is there (in_history), so nothing is lost but the edit."""
    i, edit = next(((i, m) for i, m in reversed(ledger.begun_by(k)) if any(d[:2] == ["page", name] for d in m["did"])), (0, None))
    if edit is None or edit["how"] != SAFE or not (group := ledger.group(i)) or ledger.is_answered(i, k) and ledger.time(ledger.answered[i]) < ledger.time(k) - AGE:
        return False
    puts = _puts(ledger.log, name, k)
    if len(puts) < 2:
        return False
    (saved_at, before), (edit_at, under) = puts
    if not before or not under or under.data != text.encode() or before.data.decode(errors="replace") not in expected or not in_history(before.data):
        return False
    now = state(ledger.log, whole(ledger.log, k)).get(name)
    if now is None or ["page", name, now.data.decode(errors="replace")] not in edit["did"] or not _ran(ledger, i, edit_at):
        return False
    if _synced(ledger.log, name.rpartition("/")[0], edit_at, k):
        return False
    return any(ledger.marks[n].get("refused") and ledger.marks[n]["how"] == VERSION and ["page", name, text] in (ledger.marks[n].get("meant") or [])
               and _ran(ledger, n, saved_at) and _ran(ledger, n, edit_at) for n in group)


def refused_running(name: str, text: str, ledger: Ledger, k: int, in_history: Callable[[bytes], bool], expected: set[str | None]) -> bool:
    """The page name holds text after a cut before op k, and the recording shows
    that it held it right before the cut. A save that was running then had put
    it there, one that meant this very text for this page, and was refused
    later: at the cut it was one whose text may be there or not, like any
    other's. The text before it is one the page must hold (expected, the
    ledger's), else an answered save's was gone already; and it is in a commit
    that is there (in_history), so nothing is lost."""
    now = state(ledger.log, whole(ledger.log, k)).get(name)
    if now is None or now.data != text.encode() or not (puts := _puts(ledger.log, name, k)):
        return False
    saved_at, before = puts[-1]
    if not before or before.data.decode(errors="replace") not in expected or not in_history(before.data):
        return False
    return any(mark.get("refused") and mark["how"] == VERSION and ["page", name, text] in (mark.get("meant") or [])
               and not ledger.is_answered(n, k) and _ran(ledger, n, saved_at) for n, mark in ledger.begun_by(k))


def refused_delete(name: str, ledger: Ledger, k: int, in_history: Callable[[bytes], bool], expected: set[str | None]) -> bool:
    """The page name is gone after a cut before op k, and the recording shows
    that a delete of it that was running then had taken it away, one refused
    later. With nothing lost the page was still gone, or a person's edit that
    ran had made it anew, its folder not synced since. The text before the
    delete is one the page must hold (expected, the ledger's), and is in a
    commit that is there (in_history), so nothing is lost but the edit."""
    if not (puts := _puts(ledger.log, name, k)):
        return False
    (gone_at, before), now = puts[-1], state(ledger.log, whole(ledger.log, k)).get(name)
    if now is not None:
        made_at = gone_at
        if len(puts) < 2 or before is not None or _synced(ledger.log, name.rpartition("/")[0], made_at, k):
            return False
        if not any(mark["how"] in HAND and _ran(ledger, n, made_at) and any(did[:2] == ["page", name] and did[2] is not None for did in mark["did"])
                   for n, mark in ledger.begun_by(k)):
            return False
        gone_at, before = puts[-2]
    if not before or before.data.decode(errors="replace") not in expected or not in_history(before.data):
        return False
    return any(mark.get("refused") and mark["name"] == "delete" and ["page", name, None] in (mark.get("meant") or [])
               and not ledger.is_answered(n, k) and _ran(ledger, n, gone_at) for n, mark in ledger.begun_by(k))


def _puts(log: Log, name: str, k: int) -> list[tuple[int, Node | None]]:
    """The last two ops before op k that gave the name another file, or none,
    each with what was there before it. Its folder is the one of op k."""
    folder, _, file = name.rpartition("/")
    if (at := state(log, whole(log, k)).get(folder)) is None:
        return []
    ops = [n for n, op in enumerate(log.ops[:k]) if any(slot[:2] == (at.inode, file) for slot in op.slots)]
    return [(n, state(log, whole(log, n)).get(name)) for n in ops[-2:]]


def _ran(ledger: Ledger, i: int, at: int) -> bool:
    """Whether op at was made while mark i's operation ran."""
    return ledger.sent[i] <= at and (ledger.answered[i] is None or at < ledger.answered[i])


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
    """Whether a sync of the folder ended there (of a .git's only one of the whole .git syncs it)."""
    node = state(log, whole(log, end)).get(folder)
    return node is None or any(op.kind == "syncall" or op.kind == "sync" and op.inodes[0] == node.inode for op in log.ops[begin:end])
