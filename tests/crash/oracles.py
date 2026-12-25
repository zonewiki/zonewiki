"""Whether Zonewiki, started on a folder a cut or a kill left, keeps what it
promised: judge(). The oracles are functions of folders, git repositories and
the ledger alone, so a test can give them spoilt ones; judge() runs the server
between them. What an oracle couldn't be asked is in the Verdict too, by its
reason (unasked), and so is where the harness itself failed (errors): neither
takes away what the others found.

O1  a confirmed text, upload, task or deletion is on disk
O2  so is, in the history, a text kept in a commit before a write over it
O3  who may see and change what is as the member lists say (tests/crash/spaces.py)
O4  a page or task moved between spaces is in one of them (the same)
O5  the history is whole again, at its newest whole commit, and takes saves
O6  what was saved and has no commit is committed
O7  the start serves
O8  a later start changes nothing (tests/crash/again.py)

`dep` is docs/spec/deployment.md."""

import base64
import errno
import hashlib
import http.client
import json
import os
import re
import select
import shutil
import signal
import subprocess
import time
from collections import Counter
from contextlib import contextmanager
from dataclasses import dataclass, field
from functools import partial
from pathlib import Path
from types import SimpleNamespace

from tests import settings
from tests.crash import again, limits, spaces as access
from tests.crash.finding import Finding, folded
from tests.crash.fsmodel import AGE
from tests.crash.image import age_locks, locks, other_boot
from tests.crash.ledger import DRAFT, HAND, OLDER, PERSONS, TASK_FILE, VERSION, Kept, Ledger, blob, kept_at, look, places, saved, short, space_of
from tests.crash.ops import CLONES, HOST, TOKENS, GitFault, User, git, refused, set_up, uncommitted
from tests.crash.record import Recording
from tests.crash.trace import HeldOut, held_out
from tests.goserver import REPO, GoClient, _flags, _settings, binary, token_hash

START_MAX = 120         # seconds until a start must listen
STOP_MAX = 20
SAVED_AGAIN = 3         # pages saved again after a start
REPAIRED = "Repaired after a power cut"     # commitwords.SavedRepaired
UNCHECKED = "isn't checked for what a power cut broke"

SPEC = {
    "O1": 'dep "Which writes are synced": a content write is on disk before Zonewiki says it is done; never lost is the text a page had last',
    "O2": 'dep "A history a power cut broke": never lost is one kept in a commit before a write over it',
    "O3": 'dep "Which writes are synced", the table: the spaces\' files are synced, as an old copy brings back a member taken off, a lowered role, '
          "an ended space",
    "O4": 'spaces.md "What the space it left keeps": a move stopped anywhere is finished at the next start, or nothing happened, or its record is kept',
    "O5": 'dep "A history a power cut broke": a whole history stays, a broken one goes back to its newest whole commit; lost are at most '
          "the entries of about the last half minute",
    "O6": 'dep "A history a power cut broke": what was saved and has no commit is committed, one commit a space',
    "O7": 'dep "A history a power cut broke": the start repairs, then serves',
    "O8": 'dep "A history a power cut broke": a whole history stays as it is, and a later start does the rest "without a second entry"',
    "live": "an answer says what happened: no error without a cause, no text answered for and not written",
}


@dataclass
class Verdict:
    findings: list[Finding] = field(default_factory=list)
    met: Counter = field(default_factory=Counter)      # limits, and how often
    log: str = ""                                      # what the judged servers logged
    took: float = 0.0                                  # seconds until the first start listened
    unasked: Counter = field(default_factory=Counter)  # "O6: why it wasn't asked"
    examples: dict[str, str] = field(default_factory=dict)      # the first case of these that says what it was
    errors: list[str] = field(default_factory=list)    # the harness's own
    gone: list[float] = field(default_factory=list)    # the ages of commits lost, of any space
    dead: bool = False                                 # the server answers no more
    passed: dict[str, list[str]] = field(default_factory=dict)  # a space limits.SAVE_PASSED was met for: the person's commit, the save's, where the branch went
    mended: bool = False                               # nothing was wrong, or is left to anybody: another epoch may begin here

    def skip(self, oracles: str, why: str, example: str = "") -> None:
        for oracle in oracles.split():
            self.unasked[f"{oracle}: {why}"] += 1
            if example:
                self.examples.setdefault(f"{oracle}: {why}", example)

    @contextmanager
    def part(self, what: str):
        """One part of the judging: what fails in it ends it alone, and is a
        finding, counted as not asked, or an error."""
        try:
            yield
        except Unanswered as e:
            if self.dead:
                self.unasked[f"{what}: the server answers no more"] += 1
            else:
                self.dead = True
                self.findings.append(Finding("O7", "none", e.how, f"{what}: {e}"))
        except GitFault as e:
            self.findings.append(Finding("O5", "none", "git can't read what the start left", f"{what}: {e}"))
        except Exception as e:
            self.errors.append(f"{what}: {where(e)}")


class Unanswered(Exception):
    """The judged server gave a request no answer."""

    def __init__(self, how: str, said: str):
        super().__init__(said)
        self.how = how


def where(e: Exception) -> str:
    at, inner = e.__traceback__, None
    while at:
        inner, at = at, at.tb_next
    return f"{type(e).__name__} at {Path(inner.tb_frame.f_code.co_filename).name}:{inner.tb_lineno}: {e}"[:3000]


# The history.

@dataclass
class History:
    """A repository as it lies. head: the branch's commit, "" where its file
    gives none; line: the commits from there back, with their times."""
    head: str
    line: list[tuple[str, int]]
    repairs: set[str]                           # commits of a start's repair in it
    objects: set[str] = field(default_factory=set)
    broken: str = ""                            # why it isn't whole; "" where it is


def spaces(folder: Path) -> list[str]:
    """Those with a history. A repository in its making lies in .zone."""
    return [space for space in places(folder) if (folder / space / ".git").is_dir()]


def history(repo: Path, check: bool = True) -> History:
    r = git(repo, "rev-parse", "-q", "--verify", "HEAD")
    head = r.stdout.decode().strip() if r.returncode == 0 else ""
    log = git(repo, "log", "--format=%H %ct %s", "HEAD").stdout.decode(errors="replace") if head else ""
    lines = [line.split(" ", 2) for line in log.splitlines()]
    out = History(head, [(sha, int(at)) for sha, at, _ in lines], {sha for sha, _, said in lines if said.startswith(REPAIRED)})
    if check:
        out.objects, out.broken = reachable(repo, "HEAD")
    return out


def tokens_in(repo: Path) -> set[str]:
    """The tokens of every version in the history, as far as git can read it."""
    if not (repo / ".git").is_dir():
        return set()
    return set(access.TOKEN.findall(git(repo, "log", "-p", "-m", "--root", "--text", "--format=%B", "HEAD").stdout.decode(errors="replace")))


def uploads_in(folder: Path, space: str) -> set[str] | None:
    """The uploads and tasks' files of every version in the space's history;
    None where git can't read it to its end."""
    if not (folder / space / ".git").is_dir():
        return set()
    said = git(folder / space, "log", "-z", "-m", "--root", "--format=", "--name-only", "--no-renames", "HEAD")
    names = (name.strip("\n") for name in said.stdout.decode(errors="replace").split("\0"))
    return {f"{space}/{name}" for name in names if "_assets/" in name} if not said.returncode else None


def reachable(repo: Path, *revs: str) -> tuple[set[str], str]:
    """Every object revs reach (with --no-walk: of these commits alone), each
    read whole and hashed: an fsck of the connections passes over a torn text."""
    listed = git(repo, "rev-list", "--objects", *revs)
    ids = {line.split(b" ", 1)[0].decode() for line in listed.stdout.splitlines()}
    if listed.returncode:
        return ids, listed.stderr.decode(errors="replace").strip()[:500] or "git rev-list failed"
    read = subprocess.run(["git", "-C", str(repo), "-c", "safe.directory=*", "cat-file", "--batch"], capture_output=True,
                          input="".join(f"{i}\n" for i in ids).encode(), timeout=60)
    at, seen, out = 0, 0, read.stdout
    while at < len(out):
        if (end := out.find(b"\n", at)) < 0:
            return ids, "git cat-file broke off"
        said = out[at:end].decode().split()
        if len(said) != 3:
            return ids, " ".join([*said, *read.stderr.decode(errors="replace").split()])[:500]      # why, where it isn't merely missing
        data = out[end + 1:end + 1 + int(said[2])]
        if hashlib.sha1(f"{said[1]} {said[2]}\0".encode() + data).hexdigest() != said[0]:
            return ids, f"{said[1]} {said[0]} is torn"
        at, seen = end + 2 + int(said[2]), seen + 1
    if read.returncode or seen != len(ids):
        return ids, read.stderr.decode(errors="replace").strip()[:500] or f"{len(ids) - seen} objects weren't read"
    return ids, ""


def newest_whole(repo: Path, head: str, line: list[str]) -> str:
    """The newest commit that is whole in repo, from head back along line (the
    history with nothing lost, newest first); "" where head isn't in it."""
    if head not in line:
        return ""
    return next((sha for sha in line[line.index(head):] if not reachable(repo, sha)[1]), "")


def rest(repo: Path, line: list[tuple[str, int]]) -> tuple[set[str], list[tuple[str, int]]]:
    """What a broken history has left of line (the history with nothing lost,
    newest first), whatever its branch says: the objects of its whole commits,
    and the others, those the cut came before too."""
    objects, torn = set(), []
    for sha, at in line:
        ids, broken = reachable(repo, sha)
        if not broken:
            return objects | ids, torn      # and so is all before it
        ids, broken = reachable(repo, "--no-walk", sha)
        if not broken:
            objects |= ids
        else:
            torn.append((sha, at))
    return objects, torn


def _parents(repo: Path, sha: str) -> list[str] | None:
    """The commit's parents; None where it is missing, empty or unreadable."""
    r = git(repo, "cat-file", "commit", sha)
    if r.returncode or hashlib.sha1(b"commit %d\0" % len(r.stdout) + r.stdout).hexdigest() != sha:
        return None
    return [line[7:].decode() for line in r.stdout.partition(b"\n\n")[0].split(b"\n") if line.startswith(b"parent ")]


def on_lost(repo: Path, ledger: Ledger, k: int, space: str) -> set[str]:
    """A person's whole commits in the repository a cut left that stand on one
    of Zonewiki's it lost, on a person's that it may lose (limits._unsynced), or
    on such a one of a person's; and those under them, down to the lost. Whole:
    the commit and the pages it committed (of a deletion: that it has them no
    more); another file's text may have gone with the save that brought it. Lost
    is a save too that is there without all its trees and texts: no history
    through it is whole. A whole save between is passed over, and is none of them."""
    out: set[str] = set()
    may_lose = limits._unsynced(ledger, k, space)
    persons = {m["sha"]: i for i, m in ledger.begun_by(k) if m["how"] == PERSONS and m.get("space", "main") == space and m.get("sha")}

    def holds(sha: str, i: int, name: str) -> bool:
        path = name.removeprefix(space + "/")
        had = [value for mark in ledger.marks[:i + 1] for kind, its, value in mark["did"] if (kind, its) == ("page", name)]
        if had[-1] is None if had else ("page", name) not in ledger.base:       # one deleted before the run has no mark
            said = git(repo, "ls-tree", "-r", sha, "--", path)      # fails where a tree on the way can't be read
            if had or not said.returncode and not said.stdout:
                return not said.returncode and not said.stdout
        said = git(repo, "cat-file", "blob", f"{sha}:{path}")
        return not said.returncode and blob(said.stdout) == git(repo, "rev-parse", f"{sha}:{path}").stdout.decode().strip()

    for sha, i in persons.items():
        parents, pages = _parents(repo, sha), [name for name in ledger.committed(i) if space_of(name) == space]
        if parents is None or not pages or not all(holds(sha, i, name) for name in pages) or not reachable(repo, sha)[1]:
            continue
        under, lost = [], False
        while parents:
            under.append(at := parents[0])
            if at in persons:
                gone = at in out or at in may_lose and bool(reachable(repo, "--no-walk", at)[1])
                lost, under = lost or gone, under if gone else under[:-1]
                break
            if (parents := _parents(repo, at)) is not None and not reachable(repo, "--no-walk", at)[1]:
                under.pop()
                if lost:
                    break
                continue
            lost = True
        if lost:
            out |= {sha, *under}
    return out


def noted(repo: Path) -> dict[str, list]:
    """What the saved note in repo says of each file: its times and sizes, None
    for gone, the last one last."""
    out: dict[str, list] = {}
    for line in _note_lines(repo):
        for file, said in line.get("files", {}).items():
            out.setdefault(file, []).append(said)
    return out


def told(repo: Path) -> limits.Told:
    """What a cut left there to tell whose a lost commit is."""
    head = re.fullmatch(r"ref: (refs/heads/\S+)\s*", (repo / ".git/HEAD").read_text(errors="replace"))
    if not head or not (log := repo / ".git/logs" / head[1]).is_file():
        return limits.Told(_note_lines(repo))
    heads = repo / ".git/logs/HEAD"
    return limits.Told(_note_lines(repo), log.read_bytes(), heads.read_bytes() if heads.is_file() else b"")


def _note_lines(repo: Path) -> list[dict]:
    """The saved note's, but for one cut short."""
    out = []
    for name in limits.NOTES:
        try:
            text = (repo / ".git" / name).read_text(encoding="utf-8", errors="replace")
        except FileNotFoundError:
            continue
        out += limits.note_lines(text)
    return out


# The oracles.

def o1(ledger: Ledger, k: int, there: dict, killed: bool = False, folder: Path | None = None, met: Counter | None = None) -> list[Finding]:
    """The spaces' files are O3's. folder: the wiki, whose histories
    limits.refused_under_edit, refused_running and refused_delete ask, counted
    in met; without it none is."""
    out = []
    allowed = ledger.allowed(k, killed)
    for thing in sorted(allowed.keys() | there.keys()):
        got = there.get(thing, [])
        a = allowed.get(thing)
        if thing[0] == "space":
            continue
        if a is None:
            out.append(Finding("O1", "none", f"{thing[0]} from nowhere", f"{thing[1]} is there, and no operation made it: {short(got)}"))
            continue
        # An edit in place spoils a text, never its name.
        if got and a.unjudged or all(g in a.values for g in got) and (got or None in a.values) and (len(got) < 2 or len(a.values) > 1):
            continue
        op = a.last["name"] if a.last else "none"
        how = "gone" if not got else "empty" if got == [""] else "back" if a.values == {None} else "twice" if len(got) > 1 else "other"
        if how == "other" and thing[0] == "page":
            earlier = {v for m in ledger.marks for kind, name, v in m["did"] if (kind, name) == thing} | set(ledger.base.get(thing, []))
            how = "old" if got[0] in earlier else "cut"
            if folder and not killed and len(got) == 1:
                its = thing[1], got[0], ledger, k, partial(_kept_whole, folder / space_of(thing[1])), a.values
                # Another mark's text is judged by that mark.
                if limit := limits.REFUSED_TEXT if limits.refused_under_edit(*its) else limits.REFUSED_RUNNING if how == "cut" and limits.refused_running(*its) else "":
                    met[limit] += 1
                    continue
        elif how == "gone" and thing[0] == "page" and folder and not killed:
            if limits.refused_delete(thing[1], ledger, k, partial(_kept_whole, folder / space_of(thing[1])), a.values):
                met[limits.REFUSED_DELETE] += 1
                continue
        out.append(Finding("O1", op, f"{thing[0]} {how}", f"{thing[1]} must hold {' or '.join(short(v) for v in a.values)}\n"
                                                         f"  and holds {short(got)}"))
    return out


def _kept_whole(repo: Path, data: bytes) -> bool:
    """Whether a history that is whole has the text."""
    its = history(repo)
    return not its.broken and blob(data) in its.objects


def o2(ledger: Ledger, k: int, there: dict, objects: set[str], space: str = "main", unasked: Counter | None = None) -> tuple[list[Finding], Counter]:
    """objects: the space's history's. unasked: where what can't be asked is counted."""
    out, met, unsure = [], Counter(), []
    for kept in ledger.kept(k, there, unsure):
        if space_of(kept.name) != space or blob(kept.value) in objects:
            continue
        if limits.due_sync(kept, ledger, space):
            met[limits.DUE_SYNC] += 1
            continue
        out.append(Finding("O2", kept.over["name"], f"{kept.how} text " + ("committed alone" if kept.alone else "kept for the write"),
                           f"{kept.name} held {short(kept.value)}\n  until {kept.over['name']} wrote over it: in no version" + _by(kept)))
    if unasked is not None:
        unasked.update({f"O2: {kept.unsure}" for kept in unsure if space_of(kept.name) == space and blob(kept.value) not in objects})
    return out, met


def _by(kept: Kept) -> str:
    return f", though {kept.alone['name']} in run {kept.alone['run']} had committed it (the write over it: run {kept.over['run']})" if kept.alone else ""


def o5_kept(space: str, before: History, whole_one: str, after: History, line: list[tuple[str, int]], now: float,
            given: list[list] = ()) -> list[Finding]:
    """The commits that must be there after the start: every one older than AGE
    at the cut, and the newest whole one of the image's branch. given: the
    lines the run's base may have had, which its first start went back on."""
    out = []
    there = {sha for sha, _ in after.line}
    old = [sha for sha, at in line if at < now - AGE - 1 and sha not in there]
    if old:
        out.append(Finding("O5", "none", "old commits gone", f"{space}: {len(old)} commits over {AGE:.0f} s old at the cut are gone, the newest {old[0]}"))
    if whole_one and whole_one not in there:
        out.append(Finding("O5", "none", "a whole commit given up", f"{space}: {whole_one} was whole after the cut and in the branch's line "
                                                                     f"(from {before.head}), and isn't in the history now ({after.head})"))
    if before.head and not whole_one and before.head not in {sha for its in (line, *given) for sha, _ in its}:
        out.append(Finding("O5", "none", "an unknown commit", f"{space}: HEAD was at {before.head} after the cut, which the run never had"))
    return out


# How git says that an object is lost or torn, and the system's reasons for which it says so of one that isn't.
_LACKS = re.compile(r"bad object|bad tree|is empty|is torn|corrupt| missing|missing |unable to read|unable to unpack|could not read|not a valid object|unable to parse|could not parse", re.I)
_FAILED = [os.strerror(n) for n in (errno.EACCES, errno.EPERM, errno.EMFILE, errno.ENFILE, errno.ENOMEM, errno.EIO, errno.EAGAIN, errno.ENOSPC)] + ["out of memory"]


def persons_whole(repo: Path, ledger: Ledger, k: int, space: str, unasked: Counter | None = None) -> set[str]:
    """The commits a person made in the space that the repository a cut left
    holds whole by themselves, whatever they stand on. unasked: gets those of
    which git, failing otherwise than for what is lost, tells nothing."""
    out = set()
    for sha in sorted({m["sha"] for _, m in ledger.begun_by(k) if m["how"] == PERSONS and m.get("space", "main") == space and m.get("sha")}):
        try:
            broken = reachable(repo, "--no-walk", sha)[1]
        except (OSError, ValueError, subprocess.SubprocessError) as e:
            broken = f"git failed: {type(e).__name__}"
        if not broken:
            out.add(sha)
        elif unasked is not None and (not _LACKS.search(broken) or any(said.lower() in broken.lower() for said in _FAILED)):
            unasked["O5: whether a person's commit was whole after the cut, as git failed there"] += 1
    return out


def o5_persons(space: str, repo: Path, said: str, ledger: Ledger, k: int, whole: set[str], tells: limits.Told, head: str, after: History) -> list[Finding]:
    """Where the start took the space's branch back: no commit a person made is
    off it that was whole (whole: persons_whole of the image), and one lost that
    the image's branch file (head), branch log or note names is named in the
    start's line on it. Where it didn't: one whole that the image's branch log
    names is on the branch now, or a line of the start's on the space names it.
    No limit is asked."""
    there = {sha for sha, _ in after.line}
    went = re.search(rf"a power cut broke the history in {re.escape(str(repo))}: \S+ went back from .*", said)
    if not went:
        told = " ".join(line for line in said.splitlines() if re.search(rf"{re.escape(str(repo))}(?![\w-])", line))
        return [Finding("O5", "none", "a person's whole commit is neither on the branch nor named", f"{space}: {sha}, which the branch's log named after the cut")
                for sha in sorted(whole - there) if sha.encode() in tells.logged and sha not in told]
    named = set(re.findall(r"[0-9a-f]{40,64}", went[0]))
    files = " ".join([head, tells.logged.decode(errors="replace"), json.dumps(tells.note)])
    out = []
    for _, mark in ledger.begun_by(k):
        if mark["how"] != PERSONS or mark.get("space", "main") != space or not (sha := mark.get("sha")) or sha in there:
            continue
        if sha in whole:
            out.append(Finding("O5", "none", "a person's whole commit left the branch", f"{space}: {sha} was whole after the cut\n  the log: {went[0][:1000]}"))
        elif sha in files and sha not in named:
            out.append(Finding("O5", "none", "a person's lost commit isn't named", f"{space}: {sha}, which a file there named\n  the log: {went[0][:1000]}"))
    return out


def o5_run(marks: list[dict], base: Path, given: dict[str, list], lines: dict[str, list], passed: dict[str, list[str]] | None = None) -> list[Finding]:
    """The starts in the run, asked for the newest whole commit of what they
    found, as the judged one is. The first found the base; a later one what a
    kill or a stop left, which loses nothing: so all it gave up was whole.
    passed: what the base brought along (Brought); the first start may pass over
    that again, and goes back no further."""
    out, starts = [], [m for m in marks if m["name"] == "start" and m["ended"] is not None]
    given_up = [(m, space, line) for m in starts[1:] for space, line in m.get("gave_up", {}).items()]
    for space in spaces(base) if starts else ():
        found = history(base / space, check=False)
        there = {sha for line in (lines.get(space, []), *(line for _, its, line in given_up if its == space)) for sha, _ in line}
        whole_one = _newest_of(base / space, found.head, [found.line, *given.get(space, [])])
        if (its := (passed or {}).get(space)) and its[:2] == [found.head, whole_one] and whole_one not in there:
            whole_one = its[2]
        if whole_one and whole_one not in there:
            out.append(Finding("O5", "start", "a whole commit given up", f"{space}: {whole_one} was whole in the run's base and in the branch's line "
                                                                          f"(from {found.head}), and the first start went back over it"))
    return out + [Finding("O5", "start", "a whole commit given up", f"{space}: the start of run {m['run']} gave up {len(line)} commits, the newest {line[0][0]}")
                  for m, space, line in given_up]


def _newest_of(repo: Path, head: str, lines: list[list]) -> str:
    """newest_whole by the first of lines that says one."""
    return next(filter(None, (newest_whole(repo, head, [sha for sha, _ in line]) for line in lines)), "")


def o6(ledger: Ledger, k: int, folder: Path, space: str, notes: dict[str, list], there: dict, objects: set[str],
       killed: bool = False, left: float | None = None, unasked: Counter | None = None, told: limits.Told | None = None, line: set[str] = frozenset(),
       met: Counter | None = None) -> list[Finding]:
    """No answered save's text, no task file, and no file as the saved note
    (notes, from before the start) names it, lies there uncommitted. One whose
    text a version has (objects, the history's) may: a person's edit and commit
    after it, the edit lost in the cut and the commit not, leaves git with the
    newer one. After a kill the start commits the task files alone (C8 of the
    design's check). Nor is one asked for that was answered as written and not
    committed. left: the start left this history as it is and commits
    nothing there, so a save sent after that moment may have lost its entry. One
    of an epoch before is asked for as this one's; its entry may be the first
    start's. unasked: where what can't be asked is counted. told, line and
    met: for limits.edit_in_save, what the image told, the history's commits
    after the start, and where it is counted."""
    out, untold = [], False
    began = next((ledger.time(ledger.answered[i]) for i, _ in ledger.begun_by(k) if ledger.is_answered(i, k)), ledger.time(k))

    def may_lack(marks) -> bool:
        return left is not None and any(ledger.sent_at(i) > left for i, _ in marks)

    def edit_took(kind: str, path: str, changes) -> bool:
        """Whether limits.edit_in_save is met for one of the changes."""
        if not told or killed or kind != "page" or not (folder / path).is_file():
            return False
        st = (folder / path).stat()
        return any(limits.edit_in_save(path, [st.st_mtime_ns, st.st_size], lambda sha, file: _text_in(folder / space, sha, file), ledger, k, i, told, line)
                   for i in changes)

    for path in uncommitted(folder, space):
        name = path.removeprefix(space + "/")
        kind = "upload" if "_assets/" in name else "page"
        value = (there.get((kind, path)) or [None])[0]
        by = ledger.last_of(path, value, k, kind)
        before = "" if by else ledger.saved_before((kind, path), value)
        if (folder / path).is_file():
            if blob((folder / path).read_bytes()) in objects:
                continue
        elif (by or before) and ledger.persons_newer((kind, path), by[0] if by else 0, k):
            continue
        if ledger.only_written((kind, path), value, k):
            continue
        if by and saved(by[1]) and ledger.is_answered(by[0], k):
            if may_lack([by]):
                continue
            if edit_took(kind, path, [by[0]]):
                met[limits.EDIT_IN_SAVE] += 1
                continue
            out.append(Finding("O6", by[1]["name"], f"{kind} uncommitted", f"{path} lies as {by[1]['name']} was answered, and is in no version"))
        elif before:
            if left is None or began <= left:
                out.append(Finding("O6", before, f"{kind} uncommitted", f"{path} lies as {before} was answered an epoch before, and is in no version"))
        elif name.startswith("_tasks/") and kind != "upload":       # a start commits no file of a task's (tasks.md "A task's files")
            if (left is None or began <= left) and not may_lack((i, m) for i, m in ledger.begun_by(k) if any(d[0] == "task" for d in m["did"])):
                out.append(Finding("O6", "none", "task file uncommitted", f"{path} is in no version"))
        elif not killed and left is None and name in notes:
            try:
                st = (folder / path).stat()
                lies = [st.st_mtime_ns, st.st_size]
            except FileNotFoundError:
                lies = None
            if lies in notes[name] if lies else notes[name][-1] is None:
                if edit_took(kind, path, [i for i, m in ledger.begun_by(k) if m["how"] == VERSION]):
                    met[limits.EDIT_IN_SAVE] += 1
                    continue
                out.append(Finding("O6", by[1]["name"] if by else "none", "noted file uncommitted",
                                   f"{path} lies as the saved note named it ({lies}), and is in no version"))
                continue
        if unasked is not None and ledger.brought is None and not by and not name.startswith("_tasks/") and value == ledger.value(path, -1, kind):
            untold = True
    if untold:
        unasked[f"O6: {OLDER}"] += 1
    return out


def _text_in(repo: Path, sha: str, file: str) -> str:
    """The id of the file's text in a commit, "" where git gives none."""
    said = git(repo, "rev-parse", "-q", "--verify", f"{sha}:{file}")
    return said.stdout.decode().strip() if said.returncode == 0 else ""


def o6_one_entry(space: str, before: History, after: History, starts: int = 1, known: set[str] = frozenset()) -> list[Finding]:
    """known: the commits of before, which a broken history doesn't tell all."""
    more = len(after.repairs - before.repairs - known)
    return [Finding("O6", "none", "a second entry", f"{space}: {more} commits \"{REPAIRED}\" by {starts} start(s)")] if more > starts else []


def o7_log(folder: Path, log: str, excused: set[str] = frozenset(), accepted: dict[str, str] | None = None, met: Counter | None = None) -> list[Finding]:
    """excused: the open records O4 has spoken of; accepted: as
    limits.record_waits has it, whose limits are counted in met."""
    out = []
    for word in ("panic:", "fatal error:", "SIGSEGV"):
        if word in log:
            out.append(Finding("O7", "none", "panic", f"the server's log has {word!r}:\n" + log[log.index(word):][:3000]))
            break
    left = folder / ".zone" / "sequences"
    whys: dict[str, list[str]] = {}
    for its in sorted(p.name for p in left.iterdir() if p.name not in excused) if left.is_dir() else ():
        if accepted and (limit := limits.record_waits(its, log, folder, accepted)):
            met[limit] += 1
            continue
        whys.setdefault(access.why_open(its, log, folder), []).append(its)
    return out + [Finding("O7", "none", f"a record left open: {why}", f"in .zone/sequences: {records}") for why, records in whys.items()]


# The server.

class Serving:
    """A server on folder, untraced, with a time limit on its start and end.
    late: it had to be killed, STOP_MAX after SIGTERM."""

    def __init__(self, folder: Path, log: Path):
        set_up(folder)
        settings.ENV = {}
        self.folder, self.log, self.late = folder, log, False
        base = {k: v for k, v in os.environ.items() if not k.startswith("ZONE_")}
        begun = time.monotonic()
        with open(log, "ab") as out:
            self.proc = subprocess.Popen([str(binary()), "--addr", "127.0.0.1:0", "--public", str(REPO / "public"), *_flags()],
                                         env={**base, **_settings()}, stdout=subprocess.PIPE, stderr=out, process_group=0)
        ready = select.select([self.proc.stdout], [], [], START_MAX)[0]
        line = self.proc.stdout.readline().decode() if ready else ""
        self.took = time.monotonic() - begun
        self.up = " listening on " in line
        if not self.up:
            self.stop()
            return
        self.host, port = line.rsplit(" ", 1)[1].strip().rsplit(":", 1)
        self.port = int(port)
        self.client = Asked(GoClient.on(SimpleNamespace(ensure=lambda: self, stop=self.stop, log=log)), self)

    def stop(self) -> None:
        if self.proc.poll() is None:
            self.proc.terminate()
            try:
                self.proc.wait(STOP_MAX)
            except subprocess.TimeoutExpired:
                self.late = True
                self.proc.kill()
                self.proc.wait()
        try:
            os.killpg(self.proc.pid, signal.SIGKILL)    # a git that outlived it
        except ProcessLookupError:
            pass
        self.proc.stdout.close()


class Asked:
    """GoClient on a judged server: a request without an answer is Unanswered,
    with what became of the server."""

    def __init__(self, client, server):
        self.client, self.server = client, server

    def get(self, path: str, **more):
        return self._ask("get", path, more)

    def post(self, path: str, **more):
        return self._ask("post", path, more)

    def _ask(self, method: str, path: str, more: dict):
        try:
            return getattr(self.client, method)(path, **more)
        except (OSError, http.client.HTTPException) as e:
            said = f"{method.upper()} {path} got no answer ({type(e).__name__}: {e})"
            if isinstance(e, TimeoutError):
                raise Unanswered("hung while serving", f"{said}\n{_read(self.server.log)[-3000:]}") from e
            try:
                code = self.server.proc.wait(2)
            except subprocess.TimeoutExpired:
                raise Unanswered("a request without an answer", f"{said}, and the server runs\n{_read(self.server.log)[-3000:]}") from e
            raise Unanswered("died while serving", f"{said}: the server ended with {code}; its log ends:\n{_read(self.server.log)[-3000:]}") from e


def mark_here(folder: Path) -> None:
    """The mark of the last boot rewritten for a copy of the folder, so that a
    start on it is what it was on the folder: one in the same boot."""
    path = folder / ".zone" / "booted"
    try:
        mark = json.loads(path.read_bytes())
    except (OSError, ValueError):
        return
    mark["boot"] = Path("/proc/sys/kernel/random/boot_id").read_text().strip()
    mark["folder"] = "{0.st_dev}:{0.st_ino}".format(folder.stat())
    for space in mark["whole"]:
        if (repo := folder / space / ".git").is_dir():
            st = repo.stat()
            mark["whole"][space] = f"{st.st_dev}:{st.st_ino}:{(repo / 'HEAD').stat().st_ctime_ns}"
    path.write_text(json.dumps(mark, separators=(",", ":")) + "\n")


def judge(folder: Path, ledger: Ledger, k: int, lines: dict[str, list], config: Path, logs: Path, killed: bool = False,
          given: dict[str, list] | None = None) -> Verdict:
    """Starts Zonewiki on folder, what a cut before op k (or, killed, a kill at
    the end) left, and asks every oracle. lines: each space's history with
    nothing lost; given: other lines of each, of a base that was as a cut had
    left it (epoch.Onward), until the run's first start had mended it; config: the settings file as the harness wrote it, which is
    nothing of Zonewiki's to keep."""
    v = Verdict()
    now = ledger.time(k)
    shutil.copy2(config, folder / ".zone" / "config")
    before, whole_ones, torn, notes, standing, tells, whole = {}, {}, {}, {}, {}, {}, {}
    for space in spaces(folder):
        # Head and line alone: a git that finds the history broken says less.
        h = before[space] = history(folder / space, check=False)
        whole_ones[space] = _newest_of(folder / space, h.head, [lines.get(space, []), *(given or {}).get(space, [])])
        torn[space] = rest(folder / space, lines.get(space, []))[1]
        notes[space] = noted(folder / space)
        standing[space] = on_lost(folder / space, ledger, k, space)
        tells[space] = told(folder / space)
        whole[space] = persons_whole(folder / space, ledger, k, space, v.unasked)
    ask = _Ask(folder, ledger, k, lines, before, whole_ones, torn, notes, standing, tells, whole, now, v, killed, given or {})
    if young := [lock for lock in locks(folder) if time.time() - lock.stat().st_mtime < 60]:
        with v.part("a start beside a young lock"):
            _beside_young(ask, young, logs)
    if not young or v.met[limits.YOUNG_LOCK]:
        begun = len(_read(logs))
        server = None
        with v.part("the start"):
            server = _start(folder, logs, v)
            try:
                ask.all(server, begun)
            finally:
                if server:
                    _stop(server, v)
        with v.part("the starts after it"):
            _starts_again(ask, server, logs)
    v.log = _read(logs)
    with v.part("the log"):
        v.findings += o7_log(folder, v.log, ask.excused, ask.accepted, v.met)
    if v.gone:
        if limits.last_half_minute(v.gone, all(f.oracle not in ("O1", "O2", "O4") for f in v.findings)):
            v.met[limits.LAST_HALF_MINUTE] += 1
        elif not v.findings:        # else it lies beside a finding
            v.findings.append(Finding("O5", "none", "old commits gone", f"commits are gone that were {max(v.gone):.0f} s old at the cut"))
    # A page left without its commit, with a text no mark has, or gone though its delete was refused, would be a finding to the next epoch, whose marks don't tell why.
    unlike = any(v.met[limit] for limit in (limits.EDIT_IN_SAVE, limits.REFUSED_TEXT, limits.REFUSED_RUNNING, limits.REFUSED_DELETE))
    v.mended = not (v.findings or v.errors or v.dead or ask.left or ask.looks_again or unlike or access.records(folder))
    return v


def _beside_young(ask: "_Ask", young: list[Path], logs: Path) -> None:
    """B1: with a young lock the start promises its line in the log, the texts,
    and all the rest once a later start finds the lock old. Its age is of now:
    the making of the image took its time."""
    folder, v = ask.folder, ask.v
    for lock in young:
        os.utime(lock)
    server = _start(folder, logs, v)
    try:
        there = look(folder)
        v.findings += o1(ask.ledger, ask.k, there, ask.killed, folder, v.met) + access.o3_lists(ask.ledger, ask.ledger.allowed(ask.k, ask.killed), there)
    finally:
        if server:
            _stop(server, v)
    if not server:
        v.skip("O2 O3 O4 O5 O6 O7", "the server didn't start")
        return
    said = _read(logs)
    if missing := [lock for lock in young if str(lock) not in said and lock.name not in said]:
        v.findings.append(Finding("O5", "none", "a young lock not said", f"the log doesn't name {missing[0].relative_to(folder)}"))
    v.met[limits.YOUNG_LOCK] += 1
    age_locks(folder)
    ask.starts = 2


def _starts_again(ask: "_Ask", server: Serving | None, logs: Path) -> None:
    """O8: a second start in place, and a third in another boot."""
    folder, v = ask.folder, ask.v
    if not server or v.dead or server.late:
        v.skip("O8", "the first start didn't serve to a clean stop")
        return
    # Read by its last line for each: a change that waits is tried again by every start, as it should be.
    waiting = [r for r in access.records(folder) if not access.why_open(r.id, _read(logs), folder).startswith("left: ")]
    if any(r.broken for r in waiting):
        v.skip("O8", "a change across spaces waits for a later start, and which spaces it is of can't be read")
        return
    if waiting:
        v.skip("O8", "the spaces of a change across them that waits for a later start")
    apart, ids = set().union(*(r.spaces for r in waiting)), {r.id for r in waiting}
    was = again.left(folder, apart, ids)
    for which, may_commit in (("the second start", ask.looks_again), ("a start in the next boot", ask.looks_again | (set(spaces(folder)) if ask.killed else set()))):
        if which != "the second start":
            other_boot(folder)
        if not (server := _start(folder, logs, v)):
            return
        _stop(server, v)
        now = again.left(folder, apart, ids)
        v.findings += again.o8(folder, was, now, which, may_commit, REPAIRED)
        was = now


def _stop(server: Serving, v: Verdict) -> None:
    server.stop()
    if server.late:
        v.skip("O7", f"a clean stop, as the server still ran {STOP_MAX} s after SIGTERM and was killed")


def _read(logs: Path) -> str:
    return logs.read_text(errors="replace") if logs.exists() else ""


def _start(folder: Path, logs: Path, v: Verdict) -> Serving | None:
    server = Serving(folder, logs)
    if not server.up and server.took >= START_MAX:      # the machine may be busy
        server = Serving(folder, logs)
    v.took = v.took or server.took
    if server.up:
        return server
    slow = server.took >= START_MAX
    v.findings.append(Finding("O7", "none", "no start in time" if slow else "refused to start",
                              f"after {server.took:.0f} s the server doesn't listen; its log ends:\n{_read(logs)[-3000:]}"))
    return None


def start_alone(folder: Path, logs: Path) -> Verdict:
    """A start and a stop on a folder one like it was judged as mended after:
    what is wrong with them."""
    v = Verdict()
    logs.unlink(missing_ok=True)
    if server := _start(folder, logs, v):
        _stop(server, v)
    v.log = _read(logs)
    v.findings += o7_log(folder, v.log)
    for f in v.findings:
        f.lost = f"another start on the same: {f.lost}"
    v.mended = not v.findings and not v.unasked
    return v


@dataclass
class _Ask:
    """The oracles, asked of a folder a server serves."""
    folder: Path
    ledger: Ledger
    k: int
    lines: dict[str, list]
    before: dict[str, History]
    whole_ones: dict[str, str]
    torn: dict[str, list[tuple[str, int]]]          # what rest says each space lacks: a start may write a lost tree or text anew
    notes: dict[str, dict]
    standing: dict[str, set[str]]                   # what on_lost says of each space
    tells: dict[str, limits.Told]                   # what told does
    whole: dict[str, set[str]]                      # what persons_whole does
    now: float
    v: Verdict
    killed: bool
    given: dict[str, list] = field(default_factory=dict)
    starts: int = 1
    left: set[str] = field(default_factory=set)     # the spaces whose history the start left broken
    accepted: dict[str, str] = field(default_factory=dict)  # those of them a limit was met for, and which
    looks_again: set[str] = field(default_factory=set)  # the spaces the start left to the next one
    excused: set[str] = field(default_factory=set)  # the records left open that O4 has spoken of

    def all(self, server: Serving | None, begun: int = 0) -> None:
        """begun: where in the log this start begins."""
        v = self.v
        self.there = look(self.folder)
        allowed = self.ledger.allowed(self.k, self.killed)
        self.rights = access.Rights(self.ledger, self.k, allowed, self.there, lambda space: tokens_in(self.folder / space), self.versions(), self.gone(),
                                    files=lambda space: uploads_in(self.folder, space))
        texts = o1(self.ledger, self.k, self.there, self.killed, self.folder, v.met)
        v.findings += texts + access.o3_lists(self.ledger, allowed, self.there)
        if not server:      # the texts are asked all the same: they lie on the disk
            v.skip("O2 O3 O4 O5 O6 O7", "the server didn't start")
            return
        said = _read(server.log)[begun:]
        v.findings += access.lost_histories(allowed, self.folder, self.lines, self.now, AGE)
        for space in spaces(self.folder):
            with v.part(f"the history of {space}"):
                self.space(space, said, not texts)
        with v.part("the moves"):       # after the histories: a move may wait for one left as it is
            self.rights.twice = access.o4(self.ledger, self.k, self.folder, self.there, said, v, self.excused, self.accepted)
        with v.part("the pages served"):
            _served(server, self.rights, v)
        users, failed = {}, {}
        with v.part("who signs in"):
            _users(server, self.folder, v, users)
        for user, client in users.items():
            with v.part(f"what {user} reads"):
                access.o3_reads(user, _get(client), self.rights, failed, v)
            with v.part(f"what {user}'s token reads"):
                _by_token(user, server, self.folder, self.left, self.rights, failed, v)
        access.not_served(failed, self.rights, self.left, self.accepted, v)
        with v.part("a save after the start"):
            _saves_again(server, self.folder, self.rights, self.left, v)
        self.writes(users)

    def versions(self) -> dict[str, str]:
        """A page of each space with the last commit that changed it."""
        out = {}
        for space in spaces(self.folder):
            pages = sorted(name for kind, name in self.there if kind == "page" and space_of(name) == space)
            for name in pages:
                said = git(self.folder / space, "log", "-1", "--format=%H", "HEAD", "--", name.removeprefix(f"{space}/")).stdout.decode().strip()
                if said:
                    out[name] = said
                    break
            if pages and not any(name in out for name in pages):
                self.v.skip("O3", "a page's history and old version, as git gives none of the space")
        return out

    def gone(self) -> dict[str, str]:
        """A page that each space but main, which all read, has no more, by its
        history, with the last commit that wrote a text of it."""
        out = {}
        for space in spaces(self.folder):
            if space == "main":
                continue
            said = git(self.folder / space, "log", "--format=%x00%H", "--name-only", "--no-renames", "--diff-filter=AM", "HEAD")
            for commit in said.stdout.decode(errors="replace").split("\0")[1:]:
                sha, *names = commit.split()
                its = [f"{space}/{name}" for name in names if name.endswith(".md") and not name.startswith("_")]
                if lacks := [name for name in its if ("page", name) not in self.there]:
                    out[lacks[0]] = sha
                    break
            else:
                if said.returncode:
                    self.v.skip("O3", "a deleted page, as git gives no history of the space")
        return out

    def writes(self, users: dict) -> None:
        own = {space for space in spaces(self.folder) if access.PERSONAL.fullmatch(space)}
        for space in sorted({name for kind, name in self.there if kind == "space"} - {"main"} | own):
            if space in self.left:
                self.v.skip("O3", "who writes in a space, as its history was left broken")
                continue
            for user, client in users.items():
                with self.v.part("who writes where"):
                    self.v.findings += access.o3_writes(
                        user, space, lambda page, text, c=client: User(c, None, "").save(page, text).status_code,
                        lambda page: (look(self.folder).get(("page", f"{page}.md")) or [None])[0], self.rights)

    def space(self, space: str, said: str, texts_hold: bool) -> None:
        ledger, k, v, repo, line = self.ledger, self.k, self.v, self.folder / space, self.lines.get(space, [])
        before, after = self.before.get(space) or History("", [], set()), history(repo)
        objects, left = after.objects, None
        if why := _why(said, repo, after.broken):
            self.left.add(space)
            left = self.now - AGE
            objects, torn = rest(repo, line)
            objects |= set() if after.broken else after.objects
            reason, tells, lacked = _reason(said, repo), self.tells.get(space, limits.Told()), self.torn.get(space, [])
            lost = limits.persons_commit(reason, space, ledger, k, lacked, line, tells, texts_hold)
            gone = [(sha, self.now - at - 1) for sha, at in torn if sha != lost and at + 1 <= self.now]
            if lost:
                self.accepted[space] = limits.PERSONS_COMMIT
            elif limits.persons_on_lost(reason, self.standing.get(space, set()), texts_hold, {m.get("sha", "") for m in ledger.marks if m["how"] == PERSONS},
                                        self.whole.get(space, set())):
                self.accepted[space] = limits.ON_LOST
            elif limits.persons_on_save(reason, space, ledger, k, before.head, lacked, line, tells, texts_hold):
                self.accepted[space] = limits.ON_SAVE
            elif limits.given_up_beside(reason, ledger, k, {its: h.head for its, h in self.before.items()}, line, texts_hold):
                self.accepted[space] = limits.GIVEN_UP
            elif limits.log_behind(reason, space, ledger, k, before.head, lacked, line, tells, partial(reachable, repo), texts_hold):
                self.accepted[space] = limits.LOG_BEHIND
            if space in self.accepted:
                v.met[self.accepted[space]] += 1
            else:
                v.findings.append(Finding("O5", _persons(why, said, ledger, k, space), ("history broken: " if after.broken else "a whole history left as broken: ") + why,
                                          f"{space} after the start: {after.broken or 'whole'}\n  the log: {_about(said)}"))
            if old := [(sha, age) for sha, age in gone if age > AGE]:
                v.findings.append(Finding("O5", "none", "old commits gone", f"{space}: beside the broken history {len(old)} commits over {AGE:.0f} s "
                                          f"old at the cut are lost or torn, the newest {old[0][0]} ({old[0][1]:.0f} s)"))
        else:
            whole_one = self.whole_ones.get(space, "")
            went = _went_back(said, repo)
            if limits.save_passed(went, space, ledger, k, before.head, whole_one, self.torn.get(space, []), line, self.tells.get(space, limits.Told()),
                                  texts_hold) or texts_hold and _passed_before(ledger, space, went, whole_one):
                v.met[limits.SAVE_PASSED] += 1
                v.passed[space], whole_one = [before.head, whole_one, went[1]], went[1]
            v.findings += o5_persons(space, repo, said, ledger, k, self.whole.get(space, set()), self.tells.get(space, limits.Told()), before.head, after)
            v.findings += o5_kept(space, before, whole_one, after, line, self.now, self.given.get(space, []))
            there = {sha for sha, _ in after.line}
            gone = [(sha, self.now - at - 1) for sha, at in line if at + 1 <= self.now and sha not in there]
        v.gone += [age for _, age in gone]
        found, met = o2(ledger, k, self.there, objects, space, v.unasked)
        v.findings += found
        v.met += met
        if why:
            v.skip("O6", "saves of the last 40 s, as the history was left broken")
        elif (repo / ".git" / limits.NOTE).exists() and f"the history in {repo} {UNCHECKED}" in said:
            left = self.now - AGE
            self.looks_again.add(space)
            v.skip("O6", "saves of the last 40 s, as the start didn't check the history")
        if _held(said, repo) and (repo / ".git" / limits.NOTE).exists() and any(space in r.spaces for r in access.records(self.folder)):
            self.looks_again.add(space)
            v.skip("O6", "all saves of a space, as a change across spaces that reaches into it is still open")
            return
        try:
            v.findings += o6(ledger, k, self.folder, space, self.notes.get(space, {}), self.there, objects, self.killed, left, v.unasked,
                             self.tells.get(space), {sha for sha, _ in after.line}, v.met)
        except GitFault:
            if not after.broken:
                raise
            v.skip("O6", "all saves, as git status fails on the history left broken")
        known = {sha for its in (line, *self.given.get(space, [])) for sha, _ in its}
        v.findings += o6_one_entry(space, before, after, self.starts, known)


def _held(said: str, repo: Path) -> bool:
    return f"what was saved in {repo} before a power cut may not all be committed (a change across spaces that reaches into it is still open)" in said


def _get(client):
    def get(path: str) -> tuple[int, str]:
        r = client.get(path, headers=HOST)
        return r.status_code, r.get_data().decode(errors="replace")     # an upload is any bytes
    return get


def _by_token(user: str, server: Serving, folder: Path, left: set[str], rights: access.Rights, failed: dict, v: Verdict) -> None:
    """MCP and /git/, asked with the user's token and no sign-in."""
    config = (folder / ".zone" / "config").read_text(encoding="utf-8")
    if token_hash(TOKENS[user]) not in config:
        v.skip("O3", "what an assistant is shown, as the wiki has no such token")
        return
    client = Asked(GoClient.beside(server.client.client), server)
    bearer = {**HOST, "Authorization": f"Bearer {TOKENS[user]}"}
    basic = {**HOST, "Authorization": "Basic " + base64.b64encode(f"{user}:{TOKENS[user]}".encode()).decode()}

    def call(tool: str, args: dict) -> tuple[int, str]:
        r = client.post("/mcp", json={"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": tool, "arguments": args}}, headers=bearer)
        said = r.get_json(silent=True) if r.status_code == 200 else None
        if not isinstance(said, dict) or "result" not in said:
            return -1 if r.status_code == 200 else r.status_code, r.get_data(as_text=True)      # -1: an error of the protocol's
        return access.REFUSED if said["result"].get("isError") else 200, "\n".join(part.get("text", "") for part in said["result"]["content"])

    def clone(space: str, commit: str) -> tuple[int, bytes]:
        for wait in (0.05, 0.2, 1, None):
            if commit:
                want = f"want {commit} no-progress\n"
                r = client.post(f"/git/{space}/git-upload-pack", data=f"{len(want) + 4:04x}{want}00000009done\n".encode(),
                                content_type="application/x-git-upload-pack-request", headers=basic)
            else:
                r = client.get(f"/git/{space}/info/refs?service=git-upload-pack", headers=basic)
            if r.status_code != 429 or wait is None:    # the slot of the one before is given back after its answer
                return r.status_code, r.get_data()
            time.sleep(wait)

    access.o3_mcp(user, call, rights, failed, v)
    if CLONES in config:
        heads = {space: git(folder / space, "rev-parse", "-q", "--verify", "HEAD^{commit}").stdout.decode().strip() for space in spaces(folder)}
        access.o3_clones(user, clone, heads, left, rights, failed, v)
    else:
        v.skip("O3", "who clones a history, as the wiki lets nobody")


def _users(server: Serving, folder: Path, v: Verdict, out: dict) -> None:
    """Each user of the wiki, signed in, to out."""
    out[access.ADMIN], config = server.client, (folder / ".zone" / "config").read_text(encoding="utf-8")
    for user, password in access.READERS.items():
        if f"[user {user}]" not in config:
            v.skip("O3", "what a reader sees, as the wiki has no such user")
            continue
        client = Asked(GoClient.beside(server.client.client), server)
        r = client.post("/login", data={"username": user, "password": password}, headers=HOST)
        if r.status_code != 302 or not client.client.cookies:
            v.findings.append(Finding("O7", "none", "a user can't sign in", f"{user}'s sign-in was answered {r.status_code}"))
            continue
        out[user] = client


def _persons(why: str, said: str, ledger: Ledger, k: int, space: str = "main") -> str:
    """Whether a person's own commit is what the space's broken history is about: the one
    the log names, else one among the last. By the marks alone: a person may
    commit under any name."""
    now, named = ledger.time(k), _named(said)
    by = [(i, m) for i, m in ledger.begun_by(k) if m["how"] == PERSONS and m.get("space", "main") == space]
    about = [(i, m) for i, m in by if m["sha"] in named] if named else [(i, m) for i, m in by if now - ledger.sent_at(i) <= AGE]
    synced = [m["synced"] and ledger.is_answered(i, k) for i, m in about]
    return "none" if not synced else "commit by hand, synced" if all(synced) else "commit by hand, not synced yet"


def _left_so(repo: str) -> re.Pattern:
    """The log's line on a history left as it is, with its reason."""
    return re.compile(rf"the history in {repo} isn't whole, or that can't be told, and was left as it is "
                      r"\((.*?)\)(?:: saves there may not be committed)?; torn objects", re.S)


def _reason(said: str, repo: Path) -> str:
    """Why the start left this history as it is, in the log's words; "" where it
    says nothing of it."""
    left = _left_so(re.escape(str(repo))).search(said)
    return left[1] if left else ""


def _went_back(said: str, repo: Path) -> tuple[str, str, set[str]]:
    """Where the start took the space's branch from and to, and the commits the
    log's line on it names as given up; all empty where it has none."""
    line = re.search(rf"a power cut broke the history in {re.escape(str(repo))}: \S+ went back from ([0-9a-f]+) to ([0-9a-f]+)\b.*?"
                     r"; commits given up: [a-z ]*\d+: ([0-9a-f ]+)", said)
    return (line[1], line[2], set(line[3].split())) if line else ("", "", set())


def _passed_before(ledger: Ledger, space: str, went: tuple[str, str, set[str]], whole_one: str) -> bool:
    """Whether a start went back over whole_one as the one judged on this
    epoch's base did, within limits.SAVE_PASSED: a cut before the run's first
    start was over leaves the same to mend, and the person's commit is no mark
    of this epoch."""
    its = ledger.brought.passed.get(space) if ledger.brought else None
    return bool(its) and [went[0], whole_one, went[1]] == its and set(its[:2]) <= went[2]


def _why(said: str, repo: Path, broken: str) -> str:
    """The same without the ids; "" where the history is whole and the log
    doesn't call it otherwise."""
    if reason := _reason(said, repo):
        return folded(reason, repo)[:120]
    return "the log doesn't say" if broken or f"the history in {repo} isn't whole" in said else ""


def _named(said: str) -> set[str]:
    """The commits the log names in that reason, of any history."""
    return {sha for why in _left_so("[^\\n]*?").findall(said) for sha in re.findall(r"[0-9a-f]{40,64}", why)}


def _about(said: str) -> str:
    return "\n  ".join(line for line in said.splitlines() if "power cut" in line or "histor" in line)[:2500]


def _served(server: Serving, rights: access.Rights, v: Verdict) -> None:
    """The start serves: the admin's page, the tasks, and each page and upload
    that the last run with a change changed, as it lies on the disk. What is in
    a space its owner can't read, a closed one, is O3's."""
    ledger, k, there = rights.ledger, rights.k, rights.there

    def reads(space: str) -> bool:
        return space == "main" or rights.may(access.ADMIN, space)

    asks = [("/admin", 200, ()), ("/page/main/index", 200, ())]
    changed = [(m["run"], kind, name) for _, m in ledger.begun_by(k) for kind, name, _ in m["did"] if kind in ("page", "upload") and reads(space_of(name))]
    for kind, name in dict.fromkeys((kind, name) for run, kind, name in reversed(changed) if run == changed[-1][0]):
        text = (there.get((kind, name)) or [None])[0]
        if at := TASK_FILE.fullmatch(name):
            its = access.spaces_of(there, at["task"])
            if its <= {at["space"]}:        # else the address is of the one in another space
                text = text if its else None
                asks.append((access.of_task(at)[0], 404 if text is None else 200, (text,) if text else ()))
        elif kind == "upload":
            asks.append((kept_at(space_of(name), name.rpartition("/")[2]), 404 if text is None else 200, (text,) if text else ()))
        else:
            tokens = re.findall(r"zqt-[\w-]+\.", text or "")
            asks.append(("/page/" + name.removesuffix(".md"), 404 if text is None else 200, tuple({*tokens[:1], *tokens[-1:]})))
    for path, status, holds in asks:
        r = server.client.get(path, headers=HOST, follow_redirects=status == 200)
        if "/_assets/" in path:
            data = r.get_data()
            shown = f"{len(data)} {hashlib.sha256(data).hexdigest()}"
        else:
            shown = r.get_data(as_text=True)
            # Gone is also said by the offer to restore it, and by the way to
            # the editor for a new page.
            if status == 404 and ('"/restore-deleted/' in shown or r.headers.get("Location", "").startswith("/edit/")):
                continue
        if r.status_code != status or any(text not in shown for text in holds):
            v.findings.append(Finding("O7", "none", "a page not served" if status == 200 else "a page served that is gone",
                                      f"GET {path} was answered {r.status_code}, not {status}" + (f" with {' and '.join(holds)}" if holds else "")))
    r = server.client.get("/api/tasks", headers=HOST)
    shown = {t["id"] for t in r.get_json()} if r.status_code == 200 else set()
    tasks = {t: values for (kind, t), values in there.items() if kind == "task"}
    if missing := [t for t, values in tasks.items() if any(not json.loads(value)[2] for value in values if value[:1] == "[" and reads(access.task_space(value))) and t not in shown]:
        v.findings.append(Finding("O7", "none", "a task not served", f"/api/tasks ({r.status_code}) misses {missing}"))
    if more := sorted(shown - tasks.keys()):
        v.findings.append(Finding("O7", "none", "a task served that is gone", f"/api/tasks has {more}"))


def _saves_again(server: Serving, folder: Path, rights: access.Rights, left: set[str], v: Verdict) -> None:
    """left: the spaces whose history was left broken. The pages written last take saves: another text, the one before it (its
    torn object, set aside or not, isn't used again), then the text they had;
    the history is whole after them."""
    ledger, k, there = rights.ledger, rights.k, rights.there

    def takes(name: str) -> bool:
        if space_of(name) in left:
            v.skip("O5", "pages saved again, as the history was left broken")
        elif space_of(name) != "main" and not rights.may(access.ADMIN, space_of(name)):
            v.skip("O5", "pages saved again, as their space is " + ("another user's own" if name.startswith("~/") else "closed"))
        else:
            return True
        return False

    user = User(server.client, None, "zqt-again")
    pages: dict[str, list[str]] = {}
    for _, m in reversed(ledger.begun_by(k)):
        for kind, name, value in m["did"]:
            if kind == "page" and value and there.get((kind, name)) and m["how"] not in (*HAND, DRAFT):
                pages.setdefault(name, []).append(value)
    if not pages:       # none was saved yet: any page takes one
        pages = {name: [] for kind, name in there if kind == "page" and name != "main/index.md"}
    pages = {name: texts for name, texts in list(pages.items())[:SAVED_AGAIN] if takes(name)}
    if not pages:
        v.skip("O5", "pages saved again, as there are none")
    for name, texts in pages.items():
        for text in (f"# Again\n\n{user.token()}\n", *reversed(texts[:2]), there["page", name][0]):
            r = user.save(name.removesuffix(".md"), text)
            got = look(folder).get(("page", name))
            if refused(r) or got != [text]:
                v.findings.append(Finding("O5", "none", "a save after the start fails", f"{name} saved again was answered {r.status_code} "
                                          f"{r.get_data(as_text=True)[:500]}, and holds {short(got)}"))
                return
    for space in sorted({space_of(name) for name in pages}):
        after = history(folder / space)
        if after.broken:
            v.findings.append(Finding("O5", "none", "history broken by a save", f"{space} after pages were saved again: {after.broken}"))
        # A page whose text a person had put there is a version now: only what
        # was saved here is asked.
        elif lack := [name for name in uncommitted(folder, space) if name in pages]:
            v.findings.append(Finding("O6", "none", "a save uncommitted", f"{lack} saved again, and uncommitted"))


# What a mark's `wrong` (ops.py, together.py) says went wrong: its kind, and
# the words that tell it. The first group is part of the kind.
_WRONG = [(re.compile(how), kind) for how, kind in (
    (r"\bgot no answer: (\w+)", "no answer"), (r" was answered (5\d\d)", "answered"), (r" was refused \((\d+)\)", "refused"),
    (r"\bno order of .* leaves what is there", "no order of several writers"), (r"the start left a stopped move half done: \[\('([^']*)'", "a stopped move half done"),
    (r"the server didn't start", "no start"), (r"the idle server didn't exit in a minute", "no idle exit"), (r"server exited with (-?\d+)", "exited with"),
    (r"after [\w ]+: git status in ", "git can't read what it left"), (r"no question before the ", "no question"), (r"sign-in was answered (\d+)", "sign-in answered"),
    (r" and holds .*, which it had no part in", "changed what it had no part in"), (r" held .* and holds .*, not ", "left something else"),
    (r" doesn't hold ", "answered, not done"))]


def live(marks: list[dict], rec: Recording | None = None, met: Counter | None = None) -> list[Finding]:
    """What was wrong while the wiki was used, before any cut: a kind of it is a
    key of its own. rec: the recording, whose trace may tell that a refusal is
    limits.GIT_HELD, counted in met; without it none is."""
    outs: list[HeldOut] = []
    if rec and any(limits.NOTHING_CHANGED in m.get("wrong", "") for m in marks):
        with open(rec.folder / "trace", "rb") as text:
            outs = held_out(text)

    def excused(i: int, mark: dict) -> bool:
        its = mark.get("group")
        if not outs or not its or not (out := limits.git_held(mark, marks[i - its["at"]:i - its["at"] + its["size"]], rec.top, outs)):
            return False
        outs.remove(out)        # each excuses one request
        met[limits.GIT_HELD] += 1
        return True

    def kinds(wrong: str) -> str:
        found = [f"{kind} {said[1]}" if how.groups else kind for how, kind in _WRONG if (said := how.search(wrong))]
        return " and ".join(found) or "else"

    return [Finding("live", m["name"], f"wrong before any cut: {kinds(m['wrong'])}", f"run {m['run']}: {m['wrong']}")
            for i, m in enumerate(marks) if m.get("wrong") and not excused(i, m)]


def lines_of(wiki: Path) -> dict[str, list]:
    """Each space's history as the run left it."""
    return {space: history(wiki / space, check=False).line for space in spaces(wiki)}
