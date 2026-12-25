"""The hunt: epochs (tests/crash/epoch.py) side by side until the time is up,
each a process of its own, so that one that fails or hangs ends alone. It runs
unattended for hours: every wait has a limit, an epoch's files go when it is
over, and what it found lies in the failures' folder at once."""

import fcntl
import json
import os
import random
import re
import shutil
import signal
import subprocess
import sys
import tempfile
import time
from collections import Counter
from dataclasses import dataclass, field
from pathlib import Path

from tests.crash import plants
from tests.crash.epoch import judge_again, kind
from tests.crash.limits import SAID
from tests.crash.ops import make_base, set_up
from tests.crash.oracles import SPEC, Serving, reachable, spaces
from tests.crash.spaces import NEVER_ASKED
from tests.crash.trace import HarnessError
from tests.goserver import REPO, binary, config_text, write_config, write_main_space

LINKS = 6                       # epochs of a chain, each on what a cut of the one before left; then a fresh base
CUTS = 20                       # for each epoch
EPOCH_MAX = 20 * 60             # seconds; an epoch still running then is a harness error
SAME = 3                        # folders kept of one finding
KEEP_MAX = 2 << 30              # bytes of failure folders; over it they are only counted
MEMORY_START, MEMORY_GO = 12 << 30, 3 << 30     # available: to begin, and for another epoch
DISK_START = 20 << 30
WORK_GO = 700 << 20             # free where the wikis lie, for another epoch
ERRORS_MAX = 0.01               # of the epochs, or the cuts: over it the harness failed
WAITED_MAX = 0.5                # of the time, for room or memory: over it too

NOTHING, FOUND, FAILED = 0, 1, 2


@dataclass
class Totals:
    epochs: int = 0
    cuts: int = 0
    kills: int = 0
    chained: int = 0                                    # epochs that began with what another left
    as_left: int = 0                                    # of them: before any start had mended it
    did: Counter = field(default_factory=Counter)
    limits: Counter = field(default_factory=Counter)
    found: Counter = field(default_factory=Counter)     # key: how often
    folders: dict[str, list[str]] = field(default_factory=dict)
    errors: list[str] = field(default_factory=list)     # epochs that failed
    cut_errors: list[str] = field(default_factory=list)
    unasked: Counter = field(default_factory=Counter)   # "O6: why it wasn't asked": of how many cuts
    examples: dict[str, str] = field(default_factory=dict)  # one of these, where it was told
    waited: float = 0.0                                 # seconds in which no epoch could begin, for room or memory
    went: float = 0.0                                   # of so many

    def add(self, result: dict) -> None:
        self.epochs += 1
        self.cuts += result["cuts"]
        self.kills += result["kills"]
        self.chained += bool(result.get("begins"))
        self.as_left += "as it lay" in result.get("begins", "").partition(";")[0]
        self.did.update(result.get("did", {}))
        self.limits.update(result["limits"])
        self.unasked.update(result.get("unasked", {}))
        self.examples = {**result.get("examples", {}), **self.examples}
        self.found.update(f["key"] for f in result["findings"])
        self.cut_errors += result["cut_errors"]
        if result["harness"]:
            self.errors.append(result["harness"])

    def code(self) -> int:
        """2 also where nothing was judged, or half the time went by waiting:
        that is no pass."""
        if self.waited > WAITED_MAX * self.went or not self.cuts or len(self.errors) > ERRORS_MAX * self.epochs or len(self.cut_errors) > ERRORS_MAX * (self.cuts + len(self.cut_errors)):
            return FAILED
        return FOUND if self.found else NOTHING

    def line(self, passed: float) -> str:
        met = ", ".join(f"{name} {n}" for name, n in sorted(self.limits.items())) or "none"
        return (f"{passed / 60:.0f} min: {self.epochs} epochs, {self.kills} kills judged, {self.cuts} cuts, "
                f"{sum(self.found.values())} findings ({len(self.found)} kinds), limits met: {met}, not asked: {sum(self.unasked.values())}, "
                f"harness errors: {len(self.errors)} epochs, {len(self.cut_errors)} cuts")

    def summary(self, passed: float) -> str:
        out = ["", "SUMMARY", self.line(passed), f"cuts an hour: {self.cuts / max(passed, 1) * 3600:.0f}",
               f"epochs on what a cut or a kill of another had left: {self.chained}, {self.as_left} of them not mended before",
               "operations: " + ", ".join(f"{name} {n}" for name, n in sorted(self.did.items())), "limits met (counted, no findings):"]
        out += [f"  {self.limits[name]:6} {name}: {said}" for name, said in SAID.items()]
        out.append("not asked, of cuts and kills judged, by oracle:" + ("" if self.unasked else " nothing"))
        for said, n in sorted(self.unasked.items()):
            out += [f"  {n:6} {said}", *([f"         one: {self.examples[said]}"] if said in self.examples else [])]
        out.append(f"never asked, of who reads what (O3): {NEVER_ASKED}")
        out.append(f"waited for room or memory: {self.waited:.0f} s of {self.went:.0f} s")
        out.append("findings:" if self.found else "findings: none")
        for key, n in self.found.most_common():
            out += [f"  {n:6} {key}", f"         promised: {SPEC[key.split(' | ')[0]]}"]
            out += [f"         {folder}" for folder in self.folders.get(key, [])]
        for what, errors in (("epochs", self.errors), ("cuts", self.cut_errors)):
            if errors:
                out.append(f"harness errors, {what}:")
                out += [f"  {n:6} {said}" for said, n in Counter(kind(e) for e in errors).most_common(12)]
        for key, folders in self.folders.items():
            if key.startswith("harness | "):
                out += [f"kept of {key}:", *(f"         {folder}" for folder in folders)]
        code = self.code()
        out.append({NOTHING: "ended: nothing found", FOUND: "ended: findings about Zonewiki",
                    FAILED: "ended: THE HARNESS FAILED (over 1 % errors, no cut judged, or half of the time spent waiting)"}[code] + f" (exit code {code})")
        return "\n".join(out)


# Where failures are kept.

def keep_folder() -> Path:
    folder = Path(os.environ.get("ZONE_CRASH_KEEP") or Path.home() / ".local/state/zonewiki-crash")
    folder.mkdir(parents=True, exist_ok=True)
    return folder


def only_one(folder: Path):
    """The lock of the one hunt on the machine, held while the file is open."""
    held = open(folder / "lock", "a+")
    try:
        fcntl.flock(held, fcntl.LOCK_EX | fcntl.LOCK_NB)
    except OSError as e:
        raise HarnessError(f"another hunt runs on this machine (it holds {folder / 'lock'})") from e
    return held


def size(folder: Path) -> int:
    return sum(p.stat().st_size for p in folder.rglob("*") if p.is_file())


def available() -> int:
    said = re.search(r"^MemAvailable:\s+(\d+) kB", Path("/proc/meminfo").read_text(), re.M)
    return int(said[1]) << 10 if said else 0


def room(folder: Path) -> None:
    if available() < MEMORY_START:
        raise HarnessError(f"{available() >> 30} GB of memory are available, a hunt starts with {MEMORY_START >> 30}")
    if shutil.disk_usage(folder).free < DISK_START:
        raise HarnessError(f"less than {DISK_START >> 30} GB are free where failures are kept ({folder})")


# Epochs as processes.

@dataclass
class Running:
    epoch: int
    proc: subprocess.Popen
    out: Path
    until: float
    chain: "Chain | None" = None


@dataclass
class Chain:
    """Epochs one after another, numbered so that a seed gives each the same
    base however many jobs run: the nth of the chain is epoch (number - 1) *
    LINKS + n."""
    number: int
    link: int = 0
    base: dict = field(default_factory=dict)    # what the last epoch left (epoch.Onward), {}: a fresh one


def _marked(epoch: str) -> list[int]:
    """The processes of an epoch, whatever became of their parents: each has its
    name in the environment."""
    out = []
    for p in Path("/proc").iterdir():
        try:
            if p.name.isdigit() and f"CRASH_EPOCH={epoch}\0".encode() in (p / "environ").read_bytes():
                out.append(int(p.name))
        except OSError:     # gone, or not ours
            continue
    return out


def _end(running: Running) -> None:
    """Ends an epoch with all it started. A process that just began a program
    has no environment to be told by for a moment: it is over once two looks
    find none."""
    none = 0
    for _ in range(50):
        left = _marked(str(running.out)) + [running.proc.pid] * (running.proc.poll() is None)
        none = 0 if left else none + 1
        if none == 2:
            break
        for pid in left:
            try:
                os.kill(pid, signal.SIGKILL)
            except ProcessLookupError:
                pass
        time.sleep(0.05)
    try:
        running.proc.wait(10)
    except subprocess.TimeoutExpired:
        pass


def _reap(running: list[Running]) -> None:
    """Orphans that ended wait for process 1, which this is in the container."""
    if os.getpid() != 1:
        return
    ours = {r.proc.pid for r in running}
    for p in Path("/proc").iterdir():
        try:
            state, parent = (p / "stat").read_text().rpartition(")")[2].split()[:2] if p.name.isdigit() else ("", "")
        except OSError:
            continue
        if state == "Z" and parent == "1" and int(p.name) not in ours:
            try:
                os.waitpid(int(p.name), os.WNOHANG)
            except ChildProcessError:
                pass


class Hunt:
    def __init__(self, work: Path, seed: int, jobs: int, keep: Path | None, plant: str = ""):
        """keep None: findings are counted, their folders stay in work only
        while needed (a plant's)."""
        self.work, self.seed, self.jobs, self.keep, self.plant = work, seed, jobs, keep, plant
        self.totals = Totals()
        self.running: list[Running] = []
        self.base = work / "base"
        self.chains, self.resting = 0, []       # chains with no epoch running
        self.kept = size(keep) if keep else 0
        self.seen: list[dict] = []      # a plant's findings
        self.moved: dict[tuple[int, str], str] = {}     # an epoch's folder: where it is kept

    def make_base(self) -> None:
        self.base.mkdir()
        set_up(self.base)
        write_config(config_text())
        write_main_space(config_text())
        for part in range(5):
            server = Serving(self.base, self.work / "base.log")
            if not server.up:
                raise HarnessError("the server doesn't start for the base:\n" + (self.work / "base.log").read_text()[-3000:])
            try:
                if make_base(self.base, server.client, part):
                    break
            finally:
                server.stop()
        else:
            raise HarnessError("the base has too few loose objects")
        for space in spaces(self.base):
            if broken := reachable(self.base / space, "HEAD")[1]:
                raise HarnessError(f"the history of the base's {space} isn't whole: {broken}")
        time.sleep(2)       # its commits are of an earlier second than any epoch's

    def launch(self) -> None:
        if self.resting:
            chain = self.resting.pop(0)
        else:
            self.chains += 1
            chain = Chain(self.chains)
        chain.link += 1
        epoch = (chain.number - 1) * LINKS + chain.link
        out = self.work / f"epoch-{epoch}"
        out.mkdir()
        spec = {"seed": self.seed, "epoch": epoch, "base": str(self.base), **chain.base, "out": str(out), "cuts": CUTS, "plant": self.plant,
                "known": [key for key, folders in self.totals.folders.items() if len(folders) >= SAME]}
        (out / "spec.json").write_text(json.dumps(spec))
        with open(out / "epoch.log", "wb") as log:
            proc = subprocess.Popen([sys.executable, "-m", "tests.crash", "epoch", str(out / "spec.json")], cwd=REPO,
                                    env={**os.environ, "CRASH_EPOCH": str(out)}, stdin=subprocess.DEVNULL, stdout=log, stderr=log)
        self.running.append(Running(epoch, proc, out, time.monotonic() + EPOCH_MAX, chain))

    def collect(self) -> None:
        """Takes in the epochs that are over, or took too long."""
        for r in list(self.running):
            late = time.monotonic() > r.until
            if r.proc.poll() is None and not late:
                continue
            _end(r)
            self.running.remove(r)
            result = self.result(r, f"the epoch took over {EPOCH_MAX // 60} minutes" if late else "")
            self.totals.add({**result, "begins": r.chain.base.get("begins", "") if r.chain else ""})
            if r.chain:
                self.go_on(r.chain, result.get("next"))
            shutil.rmtree(r.out, ignore_errors=True)

    def go_on(self, chain: Chain, left: dict | None) -> None:
        """The chain waits for its next epoch, on what this one left, if anything."""
        if chain.base:
            shutil.rmtree(chain.base["base"], ignore_errors=True)
        chain.base = {}
        if chain.link == LINKS:
            return
        if left:
            to = self.work / f"base-{chain.number}-{chain.link}"
            Path(left["base"]).rename(to)
            chain.base = {**left, "base": str(to)}
        self.resting.append(chain)

    def result(self, r: Running, why: str) -> dict:
        empty = {"cuts": 0, "kills": 0, "limits": {}, "unasked": {}, "findings": [], "cut_errors": [], "kept_errors": [], "harness": None}
        try:
            result = {**empty, **json.loads((r.out / "result.json").read_text())}
        except (OSError, ValueError):
            result = empty
            why = why or f"the epoch ended with {r.proc.returncode} and no result"
        if r.proc and r.proc.returncode:    # after it had written some
            why = why or f"the epoch ended with {r.proc.returncode}"
        if why:
            result["harness"] = f"{why}; its output ends: " + (r.out / "epoch.log").read_text(errors="replace")[-1500:]
        for f in result["findings"]:
            self.seen.append(f)
            self.keep_one(r, f)
        for error in result["kept_errors"]:
            self.keep_one(r, error, "HARNESS ERROR")
        return result

    def keep_one(self, r: Running, found: dict, what: str = "FINDING") -> None:
        """The folder of a finding, or of an error of the judging, to the
        failures', while there is room."""
        new = found["key"] not in self.totals.found and found["key"] not in self.totals.folders
        folders = self.totals.folders.setdefault(found["key"], [])
        if new:
            print(f"{what} {found['key']} (seed {self.seed}, epoch {r.epoch})\n  {found['said'][:1000]}", flush=True)
        if not self.keep or not found["folder"] or len(folders) >= SAME:
            return
        if there := self.moved.get((r.epoch, found["folder"])):     # another finding of the same cut
            if there not in folders:
                folders.append(there)
            return
        there = Path(found["folder"])
        needs = size(there)
        if self.kept + needs > KEEP_MAX:
            folders += ["(not kept: the failures' folder is full)"] * (not folders)
            return
        name = re.sub(r"[^a-z0-9]+", "-", found["key"].lower()).strip("-")[:70]
        to = self.keep / f"{time.strftime('%Y%m%d-%H%M%S')}-s{self.seed}-e{r.epoch}-{there.name.removeprefix('found-')}-{name}"
        try:
            shutil.copytree(there, to)
        except OSError as e:
            self.totals.errors.append(f"a finding's folder couldn't be kept: {e}")
            return
        self.kept += needs
        self.moved[r.epoch, found["folder"]] = str(to)
        folders.append(str(to))
        if new:
            print(f"  kept in {to}", flush=True)

    def go(self, seconds: float, until=lambda hunt: False) -> float:
        """Hunts until the time is up, or until says so. The seconds it took."""
        begun = said = last = time.monotonic()
        waits = False
        try:
            while True:
                self.collect()
                now = time.monotonic()
                self.totals.went = now - begun
                self.totals.waited += (now - last) * waits
                last, waits = now, False
                over = now - begun >= seconds or until(self)
                if over and (not self.running or until(self) or now - begun >= seconds + EPOCH_MAX):
                    break
                if not over and len(self.running) < self.jobs:
                    if available() > MEMORY_GO and shutil.disk_usage(self.work).free > WORK_GO:
                        self.launch()
                    else:
                        waits = True
                    if waits and now - said >= 60:
                        print(f"waiting for memory: {available() >> 20} MB available, "
                              f"{shutil.disk_usage(self.work).free >> 20} MB free in {self.work}", flush=True)
                if now - said >= 60:
                    said = now
                    print(self.totals.line(now - begun), flush=True)
                _reap(self.running)
                time.sleep(0.2)
        finally:
            for r in self.running:
                _end(r)
        return time.monotonic() - begun


# The commands.

def let_go_of_cache(fd: int = 8) -> None:
    """Closes the shared lock of Go's build cache that scripts/gocache.sh hands
    on, once nothing more is built: held for a hunt's hours, it would keep the
    cache from being trimmed. Any other file there stays open."""
    try:
        if Path(os.readlink(f"/proc/self/fd/{fd}")).name == "zone.lock":
            os.close(fd)
    except FileNotFoundError:
        pass    # none was handed on


def hunt(work: Path, seed: int | None, seconds: float, jobs: int) -> int:
    keep = keep_folder()
    with only_one(keep):
        room(keep)
        seed = random.SystemRandom().randrange(10**6) if seed is None else seed
        print(f"hunting for {seconds / 60:.0f} min with {jobs} jobs: seed {seed}; failures go to {keep}", flush=True)
        binary()        # the one build: the epochs get its path (ZONE_TEST_BINARY)
        let_go_of_cache()
        h = Hunt(work, seed, jobs, keep)
        h.make_base()
        begun = time.monotonic()
        stopped = False
        try:
            h.go(seconds)
        except BaseException as e:      # SIGTERM: what was found counts
            stopped = True
            if type(e).__name__ != "Stopped":
                raise
        finally:
            if stopped:
                for r in h.running:     # cut short: no error of theirs
                    h.totals.add({**h.result(r, ""), "harness": None})
            said = h.totals.summary(time.monotonic() - begun)
            if stopped:
                said += "\nstopped before its time (SIGTERM)"
            print(said, flush=True)
            (keep / f"summary-{time.strftime('%Y%m%d-%H%M%S')}-s{seed}.txt").write_text(f"seed {seed}\n{said}\n", encoding="utf-8")
        return h.totals.code()


def judge(work: Path, name: str) -> int:
    folder = Path(name) if (Path(name) / "cut.json").is_file() else keep_folder() / Path(name).name
    if not (folder / "cut.json").is_file() and (folder / "marks.json").is_file():
        raise HarnessError(f"{folder} is of a run that couldn't be read as a recording: read its marks.json (\"wrong\") and logs")
    if not (folder / "cut.json").is_file():
        raise HarnessError(f"no finding's folder: {name} (they lie in {keep_folder()})")
    was = json.loads((folder / "finding.json").read_text())["key"]
    print(f"judging {folder} again; found then: {was}", flush=True)
    verdict = judge_again(folder, work / "judge")
    for f in verdict.findings:
        print(f"FINDING {f.key()}\n  {f.said}\n  promised: {SPEC[f.oracle]}")
    told = "".join(f"\n  one of {why}: {one}" for why, one in verdict.examples.items())
    print(f"limits met: {dict(verdict.met) or 'none'}\nnot asked: {dict(verdict.unasked) or 'nothing'}{told}\nerrors of the harness: {verdict.errors or 'none'}")
    print("the server's log:\n" + verdict.log[-3000:])
    return FOUND if verdict.findings else FAILED if verdict.errors else NOTHING


def plant(work: Path, names: list[str], seed: int | None, jobs: int) -> int:
    """Each plant hunted until a finding named for it comes."""
    if unknown := [n for n in names if n not in plants.PLANTS]:
        raise HarnessError(f"no plant {unknown[0]!r}: {', '.join(plants.PLANTS)}")
    missed = 0
    with only_one(keep_folder()):
        for name in names or plants.PLANTS:
            p = plants.PLANTS[name]
            there = work / name
            there.mkdir()
            os.environ["ZONE_TEST_BINARY"] = str(plants.build(p, there))
            binary.__globals__["_binary"] = None
            h = Hunt(there, 1 if seed is None else seed, jobs, None, name)
            h.make_base()
            took = h.go(plants.LIMIT, lambda h, p=p: any(p.names(f["key"]) for f in h.seen))
            by = Counter(f["key"] for f in h.seen)
            caught = [key for key in by if p.names(key)]
            missed += not caught
            print(f"{name} ({p.what}): " + (f"caught by {caught[0]}" if caught else f"NOT CAUGHT by {' or '.join(map(str, p.finds))}") +
                  f" after {took:.0f} s, {h.totals.cuts} cuts; all it found: {dict(by)}; harness errors: {h.totals.errors + h.totals.cut_errors}", flush=True)
            shutil.rmtree(there, ignore_errors=True)
    return FAILED if missed else NOTHING


def work_folder() -> Path:
    return Path(tempfile.mkdtemp(prefix="crash-", dir=os.environ.get("ZONE_CRASH_DIR")))
