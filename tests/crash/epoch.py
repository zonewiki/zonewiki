"""One epoch of a hunt, in a process of its own (tests/crash/hunt.py starts it):
record a run (tests/crash/ops.py), judge how a kill left it, then cuts of it.
And judge_again: a finding's folder, judged once more from its files."""

import gzip
import json
import os
import random
import re
import shutil
import tarfile
import time
from collections import Counter
from dataclasses import asdict, replace
from pathlib import Path

from tests.crash.fsmodel import (CUT, PROFILES, TREE, Cut, Keep, Log, choices, draw, earliest_commit, state, whole)
from tests.crash.image import age_locks, image
from tests.crash.ledger import Brought, Ledger, gave_up_in, given_up_in, look
from tests.crash.ops import Epoch, GitFault, set_up, uncommitted
from tests.crash.oracles import SPEC, Verdict, history, judge, lines_of, live, mark_here, o5_run, spaces, start_alone, tokens_in, uploads_in, where
from tests.crash.record import Recording, load, record
from tests.crash.spaces import Rights, records
from tests.crash.trace import HarnessError


def run(spec: dict) -> None:
    """Runs the epoch spec names and writes out/result.json after each step, so
    that what was found is there though a later one fails or hangs. spec: seed,
    epoch, base, out, cuts, known (findings kept often enough), and of a base
    another epoch left (Onward) also begins, given, brought, same_boot. result's next
    says the same of the one this epoch leaves, None where it leaves none."""
    out = Path(spec["out"])
    result = {"cuts": 0, "kills": 0, "limits": {}, "unasked": {}, "examples": {}, "findings": [], "cut_errors": [], "kept_errors": [],
              "harness": None, "seconds": {}, "next": None}
    (out / RESERVE).write_bytes(bytes(1 << 20))
    try:
        _run(spec, out, result)
    except HarnessError as e:
        result["harness"] = str(e)[:3000]
    except Exception as e:
        result["harness"] = where(e)
    _write(out, result)


FRESH = "the hunt's own, fresh"
RESERVE = "reserve"     # room for the result on a full disk


def _write(out: Path, result: dict) -> None:
    new = out / "result.new"
    try:
        new.write_text(json.dumps(result), encoding="utf-8")
    except OSError:
        (out / RESERVE).unlink(missing_ok=True)
        new.write_text(json.dumps(result), encoding="utf-8")
    new.rename(out / "result.json")


def kind(error: str) -> str:
    """An error's first lines without what differs each time."""
    said = re.sub(r"cut \d+: ", "", " ".join(error.split("\n")[:3]))
    return re.sub(r"[0-9a-f]{12,}|\d+", "N", said)[:300]


def key_of(error: str) -> str:
    """What the folders of an error of the judging are kept under."""
    return f"harness | {kind(error)}"


class Found:
    """What an epoch found, written to its result at once: only then are the
    folders made, whose failing takes nothing away."""

    def __init__(self, spec: dict, out: Path, result: dict):
        self.spec, self.out, self.result = spec, out, result

    def add(self, verdict: Verdict, what: str, folder) -> None:
        """folder: makes the findings' folder, and says where."""
        result = self.result
        for name, counts in (("limits", verdict.met), ("unasked", verdict.unasked)):
            for said, n in counts.items():
                result[name][said] = result[name].get(said, 0) + n
        result["examples"] = {**{why: f"epoch {self.spec['epoch']}, {what}: {one}" for why, one in verdict.examples.items()}, **result["examples"]}
        if verdict.errors:
            self.error(what, "; ".join(verdict.errors))
        new = [{**asdict(f), "key": f.key(), "folder": ""} for f in verdict.findings]
        errors = [{"said": said, "key": key_of(said), "folder": ""} for said in verdict.errors]
        result["findings"] += new
        result["kept_errors"] += errors
        _write(self.out, result)
        if unknown := [said for said in new + errors if said["key"] not in self.spec["known"]]:
            try:
                there = str(folder())
                for said in unknown:    # all of a cut share one folder
                    said["folder"] = there
            except Exception as e:
                self.error(what, f"a finding's folder couldn't be made: {where(e)}")
            _write(self.out, result)

    def error(self, what: str, said: str) -> None:
        self.result["cut_errors"].append(f"{what}: {said}")


def _run(spec: dict, out: Path, result: dict) -> None:
    seed = f"{spec['seed']}/{spec['epoch']}"
    rng = random.Random(seed)
    wiki = out / "wiki"
    shutil.copytree(spec["base"], wiki, symlinks=True)
    set_up(wiki)
    if spec.get("same_boot"):
        mark_here(wiki)
    given = spec.get("given") or {}
    onward = Onward(spec, out)
    begun = time.monotonic()
    plan = Epoch(rng, f"zqt-{spec['epoch']}")
    found = Found(spec, out, result)
    try:
        rec = record(wiki, out / "recording", plan)
        lines = lines_of(wiki)
        (rec.folder / "lines.json").write_text(json.dumps(lines), encoding="utf-8")
        (rec.folder / "given.json").write_text(json.dumps(given), encoding="utf-8")
        (rec.folder / BROUGHT).write_text(json.dumps(spec.get("brought") or {}), encoding="utf-8")
        ledger, end = ledger_of(rec), whole(rec.log)
    except Exception:       # what the wiki did wrong before it stays found
        if plan.s and (wrong := live(plan.s.marks)):
            found.add(Verdict(wrong), "the recording", lambda: keep_unread(out, plan.s.marks))
        raise
    result["seconds"]["record"] = time.monotonic() - begun
    result["did"] = Counter(m["name"] for m in rec.marks)

    met = Counter()
    if (wrong := live(rec.marks, rec, met) + _starts(rec, ledger, given, lines)) or met:
        verdict = Verdict(wrong, met, log=(rec.folder / "server.log").read_text(errors="replace"))
        found.add(verdict, "the run", lambda: keep(out, spec, rec, end, False, verdict, None))
    late = sum(m.get("late", False) for m in rec.marks)
    if late:
        result["unasked"]["live: a stop in the run, as the server still ran 5 s after SIGTERM and was killed"] = late

    def judged(what: str, folder: Path, cut: Cut, config: Path, before: Path | None = None) -> bool:
        """Whether all that could be asked was."""
        def add(verdict: Verdict, what: str) -> None:
            found.add(verdict, what, lambda: keep(out, spec, rec, cut, bool(before), verdict, before))

        try:
            onward.copy(before or folder, bool(before))
            verdict = judge(folder, ledger, cut.at, lines, config, out / "judge.log", killed=bool(before), given=given)
        except Exception as e:      # this cut's alone
            add(Verdict(errors=[where(e)]), what)
            return False
        add(verdict, what)
        try:
            result["next"] = result["next"] or onward.take(verdict, ledger, cut.at, what, bool(before), config, lines, given)
        except Unsettled as e:
            add(e.verdict, f"{what}, another start on it")
        except Exception as e:
            found.error("the next epoch's base", where(e))
        return not verdict.errors

    def cleared(what: str, *folders: Path) -> None:
        for folder in folders:
            try:
                _remove(folder)
            except Exception as e:
                found.error(what, where(e))

    if plan.ends == "kill":
        # In place, as the kill left it: the same folder, the same boot.
        before = out / "before"
        try:
            shutil.copytree(wiki, before, symlinks=True)
            result["kills"] += judged("the kill", wiki, end, before / ".zone" / "config", before)
        except OSError as e:
            found.error("the kill", where(e))
        cleared("the kill", before)
    cleared("the kill", wiki)
    begun = time.monotonic()
    for n in range(spec["cuts"]):
        folder, what = out / f"image-{n}", f"cut {n}"
        (out / "judge.log").unlink(missing_ok=True)
        try:
            cut = pick(rec.log, ledger, n, rng)
            image(rec.log, cut, folder)
        except Exception as e:
            found.error(what, where(e))
        else:
            result["cuts"] += judged(what, folder, cut, rec.folder / "base" / ".zone" / "config")
        cleared(what, folder)
        _write(out, result)
    result["seconds"]["cuts"] = time.monotonic() - begun


def _remove(folder: Path) -> None:
    """A folder of an epoch's, made here. A git that outlived its server may
    still write there for a moment."""
    if folder.name not in ("wiki", "before", "again", "next") and not folder.name.startswith("image-"):
        raise HarnessError(f"not a folder to remove: {folder}")
    for wait in (0.1, 0.5, 2, None):
        try:
            if folder.exists():
                shutil.rmtree(folder)
            return
        except OSError:
            if wait is None:
                raise
            time.sleep(wait)


class Unsettled(Exception):
    """Another start on what was judged as mended didn't end well."""

    def __init__(self, verdict: Verdict):
        super().__init__("another start on what was judged as mended doesn't end well")
        self.verdict = verdict


class Onward:
    """The wiki the next epoch of a chain begins with: one a kill or a cut of
    this one left, that was judged with nothing wrong and nothing left open.

    As it lay before the judged start, so that the next epoch records the mending
    and its cuts fall into it too; its histories' lines go along (given), as
    that start goes back on some of their commits. Else, and always where a move
    was cut, which the next epoch's ledger knows nothing of: after a start and a
    stop of its own. What this one's ledger knows of it goes along too (brought)."""

    def __init__(self, spec: dict, out: Path):
        self.rng = random.Random(f"{spec['seed']}/{spec['epoch']}/next")
        self.spec, self.folder, self.log = spec, out / "next", out / "next.log"
        self.of_kill, self.after = self.rng.random() < 0.5, self.rng.randrange(spec["cuts"] or 1)
        self.as_left = self.rng.random() < 0.6
        self.done, self.judged = False, 0

    def copy(self, folder: Path, killed: bool) -> None:
        """Before folder is judged, which writes there."""
        if self.done or not (self.of_kill if killed else self.judged >= self.after):
            self.judged += not killed
            return
        self.judged += not killed
        _remove(self.folder)
        shutil.copytree(folder, self.folder, symlinks=True)

    def take(self, verdict: Verdict, ledger: Ledger, k: int, what: str, killed: bool, config: Path, lines: dict, given: dict) -> dict | None:
        if self.done or not self.folder.exists():
            return None
        if not verdict.mended:
            _remove(self.folder)
            return None
        shutil.copy2(config, self.folder / ".zone" / "config")
        age_locks(self.folder)
        begun = ledger.begun_by(k)
        started = max((i for i, m in begun if m["name"] == "start" and ledger.is_answered(i, k)), default=-1)     # settled what was cut before
        as_left = self.as_left and not records(self.folder) and not any("move" in m and not ledger.is_answered(i, k) for i, m in begun if i > started)
        gave_up = ledger.given_up(k, {space: history(self.folder / space, check=False).head for space in spaces(self.folder)})
        if not as_left:
            again = start_alone(self.folder, self.log)
            if not again.mended:
                _remove(self.folder)
                raise Unsettled(again)
        self.done = True
        begins = f"what {what} of epoch {self.spec['epoch']} left, " + ("as it lay" if as_left else "after a start and a stop")
        before = self.spec.get("begins")
        return {"base": str(self.folder), "begins": begins + (f"; that one began with {before}" if before else ""),
                "same_boot": killed and as_left, "brought": replace(self.brought(ledger, k, killed), passed=verdict.passed if as_left else {},
                                                                              given_up=gave_up | (set() if as_left else given_up_in(again.log))).said(),
                "given": {space: [line, *given.get(space, [])] for space, line in lines.items()} if as_left else {}}


    def brought(self, ledger: Ledger, k: int, killed: bool) -> Brought:
        there, opened = look(self.folder), {}
        for space in spaces(self.folder):
            try:
                opened[space] = uncommitted(self.folder, space)
            except GitFault:
                opened[space] = None
        rights = Rights(ledger, k, ledger.allowed(k, killed), there, lambda space: tokens_in(self.folder / space),
                        files=lambda space: uploads_in(self.folder, space))
        (surely, texts), (lain, uploads) = rights.tokens(), rights.uploads()
        return ledger.hand_on(k, there, killed, opened, surely, rights.names(), uploads, lain, texts)


BROUGHT = "brought.json"    # in a recording's folder: what its base brought along


def ledger_of(rec: Recording) -> Ledger:
    said = rec.folder / BROUGHT
    ledger = Ledger(look(rec.folder / "base"), rec.marks, rec.log, Brought.of(json.loads(said.read_text(encoding="utf-8"))) if said.exists() else None)
    ledger.gave_up = [(rec.log.at_line(end), its.repo.removeprefix(f"{rec.top}/"), its) for end, line in rec.said for its in gave_up_in(line)]
    return ledger


def _starts(rec: Recording, ledger: Ledger, given: dict, lines: dict) -> list:
    return o5_run(rec.marks, rec.folder / "base", given, lines, ledger.brought.passed if ledger.brought else {})


def pick(log: Log, ledger: Ledger, n: int, rng: random.Random) -> Cut:
    """The nth cut of an epoch: the first ones lose all they may, or contents
    alone; the others are drawn, most of them just after an answer or beside a
    sync, where a promise is young."""
    ends = [k for k in ledger.answered if k]
    syncs = [i for i, op in enumerate(log.ops) if op.kind == "sync"]
    # A move, a space's file and a moment of several writers take a few of the ops each, and are what much is asked about.
    spans = [(ledger.sent[i], ledger.answered[i]) for i, m in enumerate(ledger.marks)
             if ledger.answered[i] and ("move" in m or "group" in m or any(kind == "space" for kind, _, _ in m["did"]))]
    if spans and rng.random() < 0.4:
        sent, answered = rng.choice(spans)
        at = rng.choice((rng.randint(sent + 1, max(answered, sent + 1)), answered + rng.randint(0, 3)))
    else:
        at = _anywhere(log, ends, syncs, rng)
    at = min(max(at, 1), len(log.ops))
    profile = PROFILES[n % 2]
    if n % 5 < 2:
        return worst(log, at, profile, rng)
    if n % 5 == 2:
        return Cut(at, TREE, at, {i: rng.choice(ways) for i, ways in choices(log, at, TREE, at).items() if ways})
    return draw(log, at, profile, rng)


def _anywhere(log: Log, ends: list[int], syncs: list[int], rng: random.Random) -> int:
    return rng.choice((lambda: rng.choice(ends) + rng.randint(0, 3),
                       lambda: rng.choice(syncs) + rng.randint(0, 1),
                       lambda: rng.randint(1, len(log.ops))))()


def worst(log: Log, at: int, profile: str, rng: random.Random) -> Cut:
    """All that may be lost is."""
    commit = earliest_commit(log, at, profile)
    data = {}
    for n, ways in choices(log, at, profile, commit).items():
        lost = [w for w in ways if w.how != CUT] or ways
        if lost:
            data[n] = rng.choice(lost)
    return Cut(at, profile, commit, data)


# A finding's folder.

def keep(out: Path, spec: dict, rec: Recording, cut: Cut, killed: bool, verdict: Verdict, before: Path | None) -> Path:
    """Writes all that a finding takes to be judged again to a folder in out;
    the hunt moves it."""
    n = len([p for p in out.iterdir() if p.name.startswith("found-")])
    to = out / f"found-{n}"
    to.mkdir()
    try:
        _fill(to, out, spec, rec, cut, killed, verdict, before)
    except Exception:       # a half one takes the room the rest may need
        shutil.rmtree(to, ignore_errors=True)
        raise
    return to


def _fill(to: Path, out: Path, spec: dict, rec: Recording, cut: Cut, killed: bool, verdict: Verdict, before: Path | None) -> None:
    with open(rec.folder / "trace", "rb") as trace, gzip.open(to / "trace.gz", "wb", compresslevel=3) as packed:
        shutil.copyfileobj(trace, packed)
    for name in ("recording.json", "lines.json", "given.json", BROUGHT, "server.log"):
        shutil.copy2(rec.folder / name, to / name)
    _tar(rec.folder / "base", to / "base.tar.gz")
    (to / "cut.json").write_text(json.dumps({**asdict(cut), "killed": killed}, indent=1))
    if killed:
        _tar(before, to / "image.tar.gz")
    else:
        try:
            image(rec.log, cut, out / "again")
            _tar(out / "again", to / "image.tar.gz")
        finally:
            _remove(out / "again")
    (to / "judge.log").write_text(verdict.log)
    (to / "report.txt").write_text(report(rec, cut, killed, verdict, spec), encoding="utf-8")
    key = verdict.findings[0].key() if verdict.findings else key_of(verdict.errors[0])
    (to / "finding.json").write_text(json.dumps({"key": key, "findings": [asdict(f) for f in verdict.findings],
                                                 "base": spec.get("begins") or FRESH}, indent=1))


def keep_unread(out: Path, marks: list[dict]) -> Path:
    """The folder of a finding of a run that can't be read as a recording: what
    there is of it, which judge can't take."""
    to = out / "found-unread"
    to.mkdir()
    for name in ("trace", "server.log"):
        if (there := out / "recording" / name).exists():
            with open(there, "rb") as whole_one, gzip.open(to / f"{name}.gz", "wb", compresslevel=3) as packed:
                shutil.copyfileobj(whole_one, packed)
    (to / "marks.json").write_text(json.dumps(marks, indent=1))
    return to


def _tar(folder: Path, to: Path) -> None:
    """With each time to the ns, as the saved note compares it: tarfile keeps a float."""
    def exact(member: tarfile.TarInfo) -> tarfile.TarInfo:
        ns = (folder / member.name).lstat().st_mtime_ns
        member.pax_headers["mtime"] = f"{ns // 10**9}.{ns % 10**9:09d}"
        return member

    with tarfile.open(to, "w:gz", compresslevel=3, format=tarfile.PAX_FORMAT) as tar:
        tar.add(folder, arcname=".", filter=exact)


def report(rec: Recording, cut: Cut, killed: bool, verdict: Verdict, spec: dict) -> str:
    log, ledger = rec.log, ledger_of(rec)
    out = [f"seed {spec['seed']}, epoch {spec['epoch']}" + (f", plant {spec['plant']}" if spec.get("plant") else ""),
           f"base (base.tar.gz): {spec.get('begins') or FRESH}",
           "a real SIGKILL at the end of the run, nothing lost" if killed else
           f"a computed power cut before change {cut.at} of {len(log.ops)}: profile {cut.profile}, commit at {cut.commit}, "
           f"{len(cut.data)} files with contents lost", ""]
    for f in verdict.findings:
        out += [f"FINDING {f.key()}", f"  {f.said}", f"  promised: {SPEC[f.oracle]}", ""]
    out += [f"limits met beside it: {dict(verdict.met) or 'none'}", f"not asked: {dict(verdict.unasked) or 'nothing'}", *(f"  one of {why}: {one}" for why, one in verdict.examples.items()),
            f"errors of the harness beside it: {verdict.errors or 'none'}"]
    out += ["", "operations (a: answered before the cut, s: sent, -: later), their run, and seconds before the cut:"]
    now = ledger.time(cut.at)
    for i, m in enumerate(rec.marks):
        by = f" by {m['user']}" if "group" in m else ""
        how = "a" if ledger.is_answered(i, cut.at) else "s" if ledger.sent[i] < cut.at else "-"
        out.append(f"  {how} run {m['run']} {now - ledger.sent_at(i):7.2f} s  {m['name']}{by} ({m['how']}) "
                   f"{m.get('status', '')} {', '.join(d[1] for d in m['did'])}" + ("" if m["ended"] else "  no answer: killed"))
    if not killed:
        left, there = state(log, cut), state(log, whole(log, cut.at))
        out += ["", "lost in the cut (what lay there at that moment, and what is left):"]
        for path in sorted(left.keys() | there.keys()):
            a, b = there.get(path), left.get(path)
            if a is None or b is None or a.data != b.data:
                out.append(f"  {path}: {'nothing' if a is None else f'{len(a.data)} bytes'} -> {'nothing' if b is None else f'{len(b.data)} bytes'}")
    out += ["", "the judged server's log:", verdict.log[-6000:]]
    return "\n".join(out) + "\n"


def judge_again(folder: Path, work: Path) -> Verdict:
    """A finding's folder judged once more: the same image, a new start."""
    rec_folder = work / "recording"
    rec_folder.mkdir(parents=True)
    with gzip.open(folder / "trace.gz", "rb") as packed, open(rec_folder / "trace", "wb") as trace:
        shutil.copyfileobj(packed, trace)
    for name in ("recording.json", "lines.json", "given.json", BROUGHT):
        if (folder / name).exists():        # the last two: not in every older folder
            shutil.copy2(folder / name, rec_folder / name)
    if not (folder / BROUGHT).exists() and json.loads((folder / "finding.json").read_text()).get("base", FRESH) == FRESH:
        (rec_folder / BROUGHT).write_text("{}")
    _untar(folder / "base.tar.gz", rec_folder / "base")
    rec = load(rec_folder)
    said = json.loads((folder / "cut.json").read_text())
    killed = said.pop("killed")
    cut = Cut(**{**said, "data": {int(n): Keep(**kept) for n, kept in said["data"].items()}})
    there = work / "image"
    if killed:
        _untar(folder / "image.tar.gz", there)
        mark_here(there)
    else:
        image(rec.log, cut, there)
    lines = json.loads((rec_folder / "lines.json").read_text())
    given = json.loads((rec_folder / "given.json").read_text()) if (rec_folder / "given.json").exists() else {}
    ledger = ledger_of(rec)
    verdict = judge(there, ledger, cut.at, lines, rec_folder / "base" / ".zone" / "config", work / "judge.log", killed, given)
    verdict.findings = live(rec.marks, rec, verdict.met) + _starts(rec, ledger, given, lines) + verdict.findings
    return verdict


def _untar(tar: Path, to: Path) -> None:
    to.mkdir()
    with tarfile.open(tar) as packed:
        packed.extractall(to, filter="tar")
        for member in packed:
            seconds, _, rest = member.pax_headers.get("mtime", "").partition(".")
            if seconds:
                ns = int(seconds) * 10**9 + int(rest[:9].ljust(9, "0"))
                os.utime(to / member.name, ns=(ns, ns), follow_symlinks=False)

