"""One epoch of a hunt, in a process of its own (tests/crash/hunt.py starts it):
record a run (tests/crash/ops.py), judge how a kill left it, then cuts of it.
And judge_again: a finding's folder, judged once more from its files."""

import gzip
import json
import random
import shutil
import tarfile
import time
from collections import Counter
from dataclasses import asdict
from pathlib import Path

from tests.crash.fsmodel import (CUT, PROFILES, TREE, Cut, Keep, Log, choices, draw, earliest_commit, state, whole)
from tests.crash.image import image
from tests.crash.ledger import Ledger, look
from tests.crash.ops import Epoch, set_up
from tests.crash.oracles import SPEC, Verdict, judge, lines_of, live, mark_here, where
from tests.crash.record import Recording, load, record
from tests.crash.trace import HarnessError


def run(spec: dict) -> None:
    """Runs the epoch spec names and writes out/result.json after each step, so
    that what was found is there though a later one fails or hangs. spec: seed,
    epoch, base, out, cuts, known (findings kept often enough)."""
    out = Path(spec["out"])
    result = {"cuts": 0, "kills": 0, "limits": {}, "unasked": {}, "findings": [], "cut_errors": [], "harness": None, "seconds": {}}
    (out / RESERVE).write_bytes(bytes(1 << 20))
    try:
        _run(spec, out, result)
    except HarnessError as e:
        result["harness"] = str(e)[:3000]
    except Exception as e:
        result["harness"] = where(e)
    _write(out, result)


RESERVE = "reserve"     # room for the result on a full disk


def _write(out: Path, result: dict) -> None:
    new = out / "result.new"
    try:
        new.write_text(json.dumps(result), encoding="utf-8")
    except OSError:
        (out / RESERVE).unlink(missing_ok=True)
        new.write_text(json.dumps(result), encoding="utf-8")
    new.rename(out / "result.json")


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
        if verdict.errors:
            self.error(what, "; ".join(verdict.errors))
        new = [{**asdict(f), "key": f.key(), "folder": ""} for f in verdict.findings]
        result["findings"] += new
        _write(self.out, result)
        if unknown := [said for said in new if said["key"] not in self.spec["known"]]:
            try:
                there = str(folder())
                for said in unknown:    # a cut's findings share one folder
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
    begun = time.monotonic()
    plan = Epoch(rng, f"zqt-{spec['epoch']}")
    found = Found(spec, out, result)
    try:
        rec = record(wiki, out / "recording", plan)
        lines = lines_of(wiki)
        (rec.folder / "lines.json").write_text(json.dumps(lines), encoding="utf-8")
        ledger, end = ledger_of(rec), whole(rec.log)
    except Exception:       # what the wiki did wrong before it stays found
        if plan.s and (wrong := live(plan.s.marks)):
            found.add(Verdict(wrong), "the recording", lambda: keep_unread(out, plan.s.marks))
        raise
    result["seconds"]["record"] = time.monotonic() - begun
    result["did"] = Counter(m["name"] for m in rec.marks)

    if wrong := live(rec.marks):
        verdict = Verdict(wrong, log=(rec.folder / "server.log").read_text(errors="replace"))
        found.add(verdict, "the run", lambda: keep(out, spec, rec, end, False, verdict, None))
    late = sum(m.get("late", False) for m in rec.marks)
    if late:
        result["unasked"]["live: a stop in the run, as the server still ran 5 s after SIGTERM and was killed"] = late

    def judged(what: str, folder: Path, cut: Cut, config: Path, before: Path | None = None) -> bool:
        """Whether all that could be asked was."""
        try:
            verdict = judge(folder, ledger, cut.at, lines, config, out / "judge.log", killed=bool(before))
        except Exception as e:      # this cut's alone
            found.error(what, where(e))
            return False
        found.add(verdict, what, lambda: keep(out, spec, rec, cut, bool(before), verdict, before))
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
    if folder.name not in ("wiki", "before", "again") and not folder.name.startswith("image-"):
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


def ledger_of(rec: Recording) -> Ledger:
    return Ledger(look(rec.folder / "base"), rec.marks, rec.log)


def pick(log: Log, ledger: Ledger, n: int, rng: random.Random) -> Cut:
    """The nth cut of an epoch: the first ones lose all they may, or contents
    alone; the others are drawn, most of them just after an answer or beside a
    sync, where a promise is young."""
    ends = [k for k in ledger.answered if k]
    syncs = [i for i, op in enumerate(log.ops) if op.kind == "sync"]
    # A move and a space's file take a few of the ops each, and are what O3 and O4 are about.
    spans = [(ledger.sent[i], ledger.answered[i]) for i, m in enumerate(ledger.marks)
             if ledger.answered[i] and ("move" in m or any(kind == "space" for kind, _, _ in m["did"]))]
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
    for name in ("recording.json", "lines.json", "server.log"):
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
    (to / "finding.json").write_text(json.dumps({"key": verdict.findings[0].key(), "findings": [asdict(f) for f in verdict.findings]}, indent=1))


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
    with tarfile.open(to, "w:gz", compresslevel=3, format=tarfile.PAX_FORMAT) as tar:
        tar.add(folder, arcname=".")


def report(rec: Recording, cut: Cut, killed: bool, verdict: Verdict, spec: dict) -> str:
    log, ledger = rec.log, ledger_of(rec)
    out = [f"seed {spec['seed']}, epoch {spec['epoch']}" + (f", plant {spec['plant']}" if spec.get("plant") else ""),
           "a real SIGKILL at the end of the run, nothing lost" if killed else
           f"a computed power cut before change {cut.at} of {len(log.ops)}: profile {cut.profile}, commit at {cut.commit}, "
           f"{len(cut.data)} files with contents lost", ""]
    for f in verdict.findings:
        out += [f"FINDING {f.key()}", f"  {f.said}", f"  promised: {SPEC[f.oracle]}", ""]
    out += [f"limits met beside it: {dict(verdict.met) or 'none'}", f"not asked: {dict(verdict.unasked) or 'nothing'}",
            f"errors of the harness beside it: {verdict.errors or 'none'}"]
    out += ["", "operations (a: answered before the cut, s: sent, -: later), their run, and seconds before the cut:"]
    now = ledger.time(cut.at)
    for i, m in enumerate(rec.marks):
        how = "a" if ledger.is_answered(i, cut.at) else "s" if ledger.sent[i] < cut.at else "-"
        out.append(f"  {how} run {m['run']} {now - ledger.time(ledger.sent[i]):7.2f} s  {m['name']} ({m['how']}) "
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
    for name in ("recording.json", "lines.json"):
        shutil.copy2(folder / name, rec_folder / name)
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
    verdict = judge(there, ledger_of(rec), cut.at, lines, rec_folder / "base" / ".zone" / "config", work / "judge.log", killed)
    verdict.findings = live(rec.marks) + verdict.findings
    return verdict


def _untar(tar: Path, to: Path) -> None:
    to.mkdir()
    with tarfile.open(tar) as packed:
        packed.extractall(to, filter="tar")

