"""Whether Zonewiki, started on a folder a cut or a kill left, keeps what it
promised: judge(). The oracles are functions of folders, git repositories and
the ledger alone, so a test can give them spoilt ones; judge() runs the server
between them.

O1  a confirmed text, upload, task or deletion is on disk
O2  so is, in the history, a text kept in a commit before a write over it
O5  the history is whole again, at its newest whole commit, and takes saves
O6  what was saved and has no commit is committed
O7  the start serves

`dep` is docs/spec/deployment.md."""

import hashlib
import json
import os
import re
import select
import shutil
import subprocess
import time
from collections import Counter
from dataclasses import dataclass, field
from pathlib import Path
from types import SimpleNamespace

from tests import settings
from tests.crash import limits
from tests.crash.fsmodel import AGE
from tests.crash.image import age_locks, locks
from tests.crash.ledger import DRAFT, HAND, PERSONS, VERSION, Kept, Ledger, look
from tests.crash.ops import HOST, User, git, refused, set_up, uncommitted
from tests.goserver import REPO, GoClient, _flags, _settings, binary

START_MAX = 120         # seconds until a start must listen
STOP_MAX = 20
SAVED_AGAIN = 3         # pages saved again after a start
REPAIRED = "Repaired after a power cut"     # commitwords.SavedRepaired
NOTE = "zonewiki-saved"
LEFT = ("isn't whole, or that can't be told", "isn't checked for what a power cut broke")

SPEC = {
    "O1": 'dep "Which writes are synced": a content write is on disk before Zonewiki says it is done; never lost is the text a page had last',
    "O2": 'dep "A history a power cut broke": never lost is one kept in a commit before a write over it',
    "O5": 'dep "A history a power cut broke": a whole history stays, a broken one goes back to its newest whole commit; lost are at most '
          "the entries of about the last half minute",
    "O6": 'dep "A history a power cut broke": what was saved and has no commit is committed, one commit a space',
    "O7": 'dep "A history a power cut broke": the start repairs, then serves',
    "live": "an answer says what happened: no error without a cause, no text answered for and not written",
}


@dataclass
class Finding:
    oracle: str
    op: str         # the kind of operation whose promise broke
    lost: str       # what kind of thing is lost, and how
    said: str

    def key(self) -> str:
        return f"{self.oracle} | {self.op} | {self.lost}"


@dataclass
class Verdict:
    findings: list[Finding] = field(default_factory=list)
    met: Counter = field(default_factory=Counter)      # limits, and how often
    log: str = ""                                      # what the judged servers logged
    took: float = 0.0                                  # seconds until the first start listened


# The history.

@dataclass
class History:
    """A repository as it lies. head: the branch's commit, "" where its file
    gives none; line: the commits from there back, with their times."""
    head: str
    line: list[tuple[str, int]]
    repairs: int                                # commits of a start's repair in it
    objects: set[str] = field(default_factory=set)
    broken: str = ""                            # why it isn't whole; "" where it is


def spaces(folder: Path) -> list[str]:
    return sorted(str(p.parent.relative_to(folder)) for p in folder.rglob(".git") if p.is_dir())


def history(repo: Path, check: bool = True) -> History:
    r = git(repo, "rev-parse", "-q", "--verify", "HEAD")
    head = r.stdout.decode().strip() if r.returncode == 0 else ""
    log = git(repo, "log", "--format=%H %ct %s", "HEAD").stdout.decode(errors="replace") if head else ""
    lines = [line.split(" ", 2) for line in log.splitlines()]
    out = History(head, [(sha, int(at)) for sha, at, _ in lines], sum(said.startswith(REPAIRED) for _, _, said in lines))
    if check:
        out.objects, out.broken = reachable(repo, "HEAD")
    return out


def reachable(repo: Path, rev: str) -> tuple[set[str], str]:
    """Every object rev reaches, each read whole and hashed: an fsck of the
    connections passes over a torn text."""
    listed = git(repo, "rev-list", "--objects", rev)
    ids = {line.split(b" ", 1)[0].decode() for line in listed.stdout.splitlines()}
    if listed.returncode:
        return ids, listed.stderr.decode(errors="replace").strip()[:500] or "git rev-list failed"
    read = subprocess.run(["git", "-C", str(repo), "-c", "safe.directory=*", "cat-file", "--batch"], capture_output=True,
                          input="".join(f"{i}\n" for i in ids).encode(), timeout=60)
    at, seen, out = 0, 0, read.stdout
    while at < len(out):
        end = out.index(b"\n", at)
        said = out[at:end].decode().split()
        if len(said) != 3:
            return ids, " ".join(said)
        data = out[end + 1:end + 1 + int(said[2])]
        if hashlib.sha1(f"{said[1]} {said[2]}\0".encode() + data).hexdigest() != said[0]:
            return ids, f"{said[1]} {said[0]} is torn"
        at, seen = end + 2 + int(said[2]), seen + 1
    if read.returncode or seen != len(ids):
        return ids, read.stderr.decode(errors="replace").strip()[:500] or f"{len(ids) - seen} objects weren't read"
    return ids, ""


def blob(text: str | bytes) -> str:
    data = text.encode() if isinstance(text, str) else text
    return hashlib.sha1(b"blob %d\0" % len(data) + data).hexdigest()


def newest_whole(repo: Path, head: str, line: list[str]) -> str:
    """The newest commit that is whole in repo, from head back along line (the
    history with nothing lost, newest first); "" where head isn't in it."""
    if head not in line:
        return ""
    return next((sha for sha in line[line.index(head):] if not reachable(repo, sha)[1]), "")


def noted(repo: Path) -> dict[str, list]:
    """What the saved note in repo says of each file: its times and sizes, None
    for gone, the last one last."""
    out: dict[str, list] = {}
    for name in (NOTE + ".old", NOTE):
        try:
            text = (repo / ".git" / name).read_text(encoding="utf-8", errors="replace")
        except FileNotFoundError:
            continue
        for line in text.splitlines():
            try:
                files = json.loads(line).get("files", {})
            except (ValueError, AttributeError):    # the end of a note cut short
                continue
            for file, said in files.items():
                out.setdefault(file, []).append(said)
    return out


# The oracles.

def o1(ledger: Ledger, k: int, there: dict, killed: bool = False) -> list[Finding]:
    out = []
    allowed = ledger.allowed(k, killed)
    for thing in sorted(allowed.keys() | there.keys()):
        got = there.get(thing, [])
        a = allowed.get(thing)
        if a is None:
            out.append(Finding("O1", "none", f"{thing[0]} from nowhere", f"{thing[1]} is there, and no operation made it: {_short(got)}"))
            continue
        if a.unjudged or all(g in a.values for g in got) and (got or None in a.values):
            continue
        op = a.last["name"] if a.last else "none"
        how = "gone" if not got else "empty" if got == [""] else "back" if a.values == {None} else "twice" if len(got) > 1 else "other"
        if how == "other" and thing[0] == "page":
            earlier = {v for m in ledger.marks for kind, name, v in m["did"] if (kind, name) == thing} | set(ledger.base.get(thing, []))
            how = "old" if got[0] in earlier else "cut"
        out.append(Finding("O1", op, f"{thing[0]} {how}", f"{thing[1]} must hold {' or '.join(_short(v) for v in a.values)}\n"
                                                         f"  and holds {_short(got)}"))
    return out


def _short(value) -> str:
    if value is None or value == []:
        return "nothing"
    text = value if isinstance(value, str) else "\n".join(value)
    return repr(text) if len(text) < 200 else f"{text[:80]!r}… ({len(text)} characters)"


def o2(ledger: Ledger, k: int, there: dict, objects: set[str]) -> tuple[list[Finding], Counter]:
    out, met = [], Counter()
    for kept in ledger.kept(k, there):
        if blob(kept.value) in objects:
            continue
        if limits.due_sync(kept, ledger):
            met[limits.DUE_SYNC] += 1
            continue
        out.append(Finding("O2", kept.over["name"], f"{kept.how} text " + ("committed alone" if kept.alone else "kept for the write"),
                           f"{kept.name} held {_short(kept.value)}\n  until {kept.over['name']} wrote over it: in no version" + _by(kept)))
    return out, met


def _by(kept: Kept) -> str:
    return f", though {kept.alone['name']} in run {kept.alone['run']} had committed it (the write over it: run {kept.over['run']})" if kept.alone else ""


def o5_kept(space: str, before: History, whole_one: str, after: History, line: list[tuple[str, int]], now: float) -> list[Finding]:
    """The commits that must be there after the start: every one older than AGE
    at the cut, and the newest whole one of the image's branch."""
    out = []
    there = {sha for sha, _ in after.line}
    old = [sha for sha, at in line if at < now - AGE - 1 and sha not in there]
    if old:
        out.append(Finding("O5", "none", "old commits gone", f"{space}: {len(old)} commits over {AGE:.0f} s old at the cut are gone, the newest {old[0]}"))
    if whole_one and whole_one not in there:
        out.append(Finding("O5", "none", "a whole commit given up", f"{space}: {whole_one} was whole after the cut and in the branch's line "
                                                                     f"(from {before.head}), and isn't in the history now ({after.head})"))
    if before.head and not whole_one and before.head not in {sha for sha, _ in line}:
        out.append(Finding("O5", "none", "an unknown commit", f"{space}: HEAD was at {before.head} after the cut, which the run never had"))
    return out


def o6(ledger: Ledger, k: int, folder: Path, space: str, notes: dict[str, list], there: dict, objects: set[str],
       killed: bool = False) -> list[Finding]:
    """No answered save's text, and no file as the saved note (notes, from
    before the start) names it, lies there uncommitted. One whose text a version
    has (objects, the history's) may: a person's edit and commit after it, the
    edit lost in the cut and the commit not, leaves git with the newer one."""
    out = []
    for path in uncommitted(folder, space):
        name = path.removeprefix(space + "/")
        kind = "upload" if "_assets/" in name else "page"
        value = (there.get((kind, path)) or [None])[0]
        by = ledger.last_of(path, value, k, kind)
        if value is None:
            if by and any(m["how"] == PERSONS for _, m in ledger.begun_by(k)[by[0]:]):
                continue
        elif blob((folder / path).read_bytes()) in objects:
            continue
        if by and by[1]["how"] == VERSION and ledger.is_answered(by[0], k):
            out.append(Finding("O6", by[1]["name"], f"{kind} uncommitted", f"{path} lies as {by[1]['name']} was answered, and is in no version"))
        elif name.startswith("_tasks/"):
            if not killed:
                out.append(Finding("O6", "none", "task file uncommitted", f"{path} is in no version"))
        elif not killed and name in notes:
            try:
                st = (folder / path).stat()
                lies = [st.st_mtime_ns, st.st_size]
            except FileNotFoundError:
                lies = None
            if lies in notes[name] if lies else notes[name][-1] is None:
                out.append(Finding("O6", by[1]["name"] if by else "none", "noted file uncommitted",
                                   f"{path} lies as the saved note named it ({lies}), and is in no version"))
    return out


def o6_one_entry(space: str, before: History, after: History, starts: int = 1) -> list[Finding]:
    more = after.repairs - before.repairs
    return [Finding("O6", "none", "a second entry", f"{space}: {more} commits \"{REPAIRED}\" by {starts} start(s)")] if more > starts else []


def o7_log(folder: Path, log: str) -> list[Finding]:
    out = []
    for word in ("panic:", "fatal error:", "SIGSEGV"):
        if word in log:
            out.append(Finding("O7", "none", "panic", f"the server's log has {word!r}:\n" + log[log.index(word):][:3000]))
            break
    left = folder / ".zone" / "sequences"
    if left.is_dir() and (records := sorted(p.name for p in left.iterdir())):
        out.append(Finding("O7", "none", "a record left open", f"in .zone/sequences: {records}"))
    return out


# The server.

class Serving:
    """A server on folder, untraced, with a time limit on its start and end."""

    def __init__(self, folder: Path, log: Path):
        set_up(folder)
        settings.ENV = {}
        self.folder, self.log = folder, log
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
        self.client = GoClient.on(SimpleNamespace(ensure=lambda: self, stop=self.stop, log=log))

    def stop(self) -> None:
        if self.proc.poll() is None:
            self.proc.terminate()
            try:
                self.proc.wait(STOP_MAX)
            except subprocess.TimeoutExpired:
                self.proc.kill()
                self.proc.wait()
        self.proc.stdout.close()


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


def judge(folder: Path, ledger: Ledger, k: int, lines: dict[str, list], config: Path, logs: Path, killed: bool = False) -> Verdict:
    """Starts Zonewiki on folder, what a cut before op k (or, killed, a kill at
    the end) left, and asks every oracle. lines: each space's history with
    nothing lost; config: the settings file as the harness wrote it, which is
    nothing of Zonewiki's to keep."""
    v = Verdict()
    now = ledger.time(k)
    shutil.copy2(config, folder / ".zone" / "config")
    before, whole_ones, notes = {}, {}, {}
    for space in spaces(folder):
        # Head and line alone: a git that finds the history broken says less.
        h = before[space] = history(folder / space, check=False)
        whole_ones[space] = newest_whole(folder / space, h.head, [sha for sha, _ in lines.get(space, [])])
        notes[space] = noted(folder / space)
    young = [lock for lock in locks(folder) if time.time() - lock.stat().st_mtime < 60]
    starts = 1
    if young and (server := _start(folder, logs, v)):
        # B1: with a young lock the start promises its line in the log, the
        # texts, and all the rest once a later start finds the lock old.
        v.findings += o1(ledger, k, look(folder), killed)
        server.stop()
        said = _read(logs)
        if missing := [lock for lock in young if str(lock) not in said and lock.name not in said]:
            v.findings.append(Finding("O5", "none", "a young lock not said", f"the log doesn't name {missing[0].relative_to(folder)}"))
        v.met[limits.YOUNG_LOCK] += 1
        age_locks(folder)
        starts = 2
    if server := _start(folder, logs, v):
        try:
            _ask(server, folder, ledger, k, lines, before, whole_ones, notes, now, starts, v, killed)
        finally:
            server.stop()
    v.log = _read(logs)
    v.findings += o7_log(folder, v.log)
    if not v.findings:
        gone = _ages(lines, folder, now)
        if gone and limits.last_half_minute(gone, True):
            v.met[limits.LAST_HALF_MINUTE] += 1
    return v


def _read(logs: Path) -> str:
    return logs.read_text(errors="replace") if logs.exists() else ""


def _ages(lines: dict[str, list], folder: Path, now: float) -> list[float]:
    """How old at the cut each commit was that is gone from the history."""
    out = []
    for space, line in lines.items():
        if (folder / space / ".git").is_dir():
            there = {sha for sha, _ in history(folder / space, check=False).line}
            out += [now - at for sha, at in line if at + 1 <= now and sha not in there]
    return out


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


def _ask(server: Serving, folder: Path, ledger: Ledger, k: int, lines: dict, before: dict[str, History], whole_ones: dict[str, str],
         notes: dict[str, dict], now: float, starts: int, v: Verdict, killed: bool) -> None:
    there = look(folder)
    v.findings += (texts := o1(ledger, k, there, killed))
    v.findings += _served(server, ledger, k, there)
    said = _read(server.log)
    for space in spaces(folder):
        after = history(folder / space)
        if after.broken:
            if limits.persons_commit(said, ledger, k, not texts):
                v.met[limits.PERSONS_COMMIT] += 1
                continue
            v.findings.append(Finding("O5", _persons(ledger, k), "history broken: " + _why(said, folder / space), f"{space} after the start: {after.broken}\n  the log: {_about(said)}"))
            continue
        v.findings += o5_kept(space, before.get(space) or History("", [], 0), whole_ones.get(space, ""), after, lines.get(space, []), now)
        if space == "main":
            found, met = o2(ledger, k, there, after.objects)
            v.findings += found
            v.met += met
        held = (folder / space / ".git" / NOTE).exists() and any(words in said for words in LEFT)
        if not held:
            v.findings += o6(ledger, k, folder, space, notes.get(space, {}), there, after.objects, killed)
            v.findings += o6_one_entry(space, before.get(space) or History("", [], 0), after, starts)
        if space == "main":
            v.findings += _saves_again(server, folder, ledger, k, there)


def _persons(ledger: Ledger, k: int) -> str:
    """Whether a person's own commit was among the last: what a broken history
    is told apart by."""
    now = ledger.time(k)
    synced = [m["synced"] and ledger.is_answered(i, k) for i, m in ledger.begun_by(k)
              if m["how"] == PERSONS and now - ledger.time(ledger.sent[i]) <= AGE]
    return "none" if not synced else "commit by hand, synced" if all(synced) else "commit by hand, not synced yet"


def _why(said: str, repo: Path) -> str:
    """Why the log says the history was left broken, without the ids."""
    left = re.search(re.escape(f"the history in {repo} isn't whole, or that can't be told, and was left as it is (") + r"(.*?)\): saves", said)
    return re.sub(r"[0-9a-f]{40,64}", "N", left[1])[:120] if left else "the log doesn't say"


def _about(said: str) -> str:
    return "\n  ".join(line for line in said.splitlines() if "power cut" in line or "histor" in line)[:2500]


def _served(server: Serving, ledger: Ledger, k: int, there: dict) -> list[Finding]:
    """The start serves: a page changed last with its text, the tasks, the
    admin's page."""
    pages = [name for _, m in reversed(ledger.begun_by(k)) for kind, name, _ in m["did"] if kind == "page" and there.get((kind, name))]
    asks = [("/admin", ""), ("/page/main/index", "")]
    if pages and (token := re.search(r"zqt-[\w-]+\.", there["page", pages[0]][0])):
        asks.append(("/page/" + pages[0].removesuffix(".md"), token[0]))
    out = []
    for path, token in asks:
        r = server.client.get(path, headers=HOST, follow_redirects=True)
        if r.status_code != 200 or token not in r.get_data(as_text=True):
            out.append(Finding("O7", "none", "a page not served", f"GET {path} was answered {r.status_code}, " + (f"without {token}" if token else "")))
    r = server.client.get("/api/tasks", headers=HOST)
    shown = {t["id"] for t in r.get_json()} if r.status_code == 200 else set()
    opened = [t for (kind, t), values in there.items() if kind == "task" and any(not json.loads(v)[2] for v in values if v[:1] == "[")]
    if missing := [t for t in opened if t not in shown]:
        out.append(Finding("O7", "none", "a task not served", f"/api/tasks ({r.status_code}) misses {missing}"))
    return out


def _saves_again(server: Serving, folder: Path, ledger: Ledger, k: int, there: dict) -> list[Finding]:
    """The pages written last take saves: another text, the one before it (its
    torn object, set aside or not, isn't used again), then the text they had;
    the history is whole after them."""
    user = User(server.client, None, "zqt-again")
    pages: dict[str, list[str]] = {}
    for _, m in reversed(ledger.begun_by(k)):
        for kind, name, value in m["did"]:
            if kind == "page" and value and there.get((kind, name)) and m["how"] not in (*HAND, DRAFT):
                pages.setdefault(name, []).append(value)
    for name, texts in list(pages.items())[:SAVED_AGAIN]:
        for text in (f"# Again\n\n{user.token()}\n", *reversed(texts[:2]), there["page", name][0]):
            r = user.save(name.removesuffix(".md"), text)
            got = look(folder).get(("page", name))
            if refused(r) or got != [text]:
                return [Finding("O5", "none", "a save after the start fails", f"{name} saved again was answered {r.status_code} "
                                f"{r.get_data(as_text=True)[:500]}, and holds {_short(got)}")]
    if pages:
        after = history(folder / "main")
        if after.broken:
            return [Finding("O5", "none", "history broken by a save", f"main after pages were saved again: {after.broken}")]
        # A page whose text a person had put there is a version now: only what
        # was saved here is asked.
        if left := [name for name in list(pages)[:SAVED_AGAIN] if name in uncommitted(folder)]:
            return [Finding("O6", "none", "a save uncommitted", f"{left} saved again, and uncommitted")]
    return []


def live(marks: list[dict]) -> list[Finding]:
    """What was wrong while the wiki was used, before any cut."""
    return [Finding("live", m["name"], "wrong before any cut", f"run {m['run']}: {m['wrong']}") for m in marks if m.get("wrong")]


def lines_of(wiki: Path) -> dict[str, list]:
    """Each space's history as the run left it."""
    return {space: history(wiki / space, check=False).line for space in spaces(wiki)}
