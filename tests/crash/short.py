"""The short check, the one run of a hunt in the normal suites
(tests/test_crash_short.py): always the same saves by one user, a kill judged
in place, and two cuts chosen, not drawn, as a run that every change waits for
must not fail by a draw. Each cut loses all it may of one sort, right after an
answer: the operations no sync kept, or every unsynced file's contents."""

import os
import random
import subprocess
import sys
import time
from pathlib import Path

from tests.crash import plants
from tests.crash.epoch import BROUGHT, ledger_of, report
from tests.crash.fsmodel import EMPTY, TREE, Cut, Log, choices, earliest_commit, state, whole
from tests.crash.hunt import FAILED, FOUND, NOTHING, work_folder
from tests.crash.image import image
from tests.crash.ops import Epoch, User, _good, set_up
from tests.crash.oracles import Serving, Verdict, judge, lines_of, live
from tests.crash.record import record
from tests.crash.trace import HarnessError, command
from tests.goserver import REPO, config_text, write_config, write_main_space

PAGE = "main/plans"
QUIET, QUIET_MAX = 0.4, 20.0    # seconds without a call traced; waited for at most


def cannot_trace(work: Path) -> str:
    """Why strace can't record here, "" where it can."""
    try:
        r = subprocess.run([*command(work / "probe"), "true"], capture_output=True, text=True, timeout=60)
    except FileNotFoundError:
        return "no strace on this machine"
    return "" if r.returncode == 0 else f"strace can't trace here: {r.stderr.strip()[:300]}"


class Short(Epoch):
    """One run: a page made, written over, drafted and written over again, a
    task made and changed; then a kill of the server at rest."""

    def runs(self) -> None:
        if not self.start(False):
            return
        self.save(None, PAGE)
        self.save(None, PAGE)
        self.make_task(None)
        self._change("change task", None, title=self.user.token())
        self.upload(None)
        self.save(None, PAGE)
        self.rest()
        self.ends = "kill"
        self.do("kill", "", lambda: (self.s.kill(group=True), self.s.settle()))

    def rest(self) -> None:
        """Until the server does nothing more: of a call that a kill cuts,
        nothing may say whether it took effect."""
        until, long = time.monotonic() + QUIET_MAX, -1
        while (now := self.s.length()) != long:
            if time.monotonic() > until:
                raise HarnessError(f"the server wasn't at rest after {QUIET_MAX:.0f} s")
            long = now
            time.sleep(QUIET)


def make_wiki(wiki: Path, log: Path) -> None:
    wiki.mkdir()
    set_up(wiki)
    write_config(config_text())
    write_main_space(config_text())
    server = Serving(wiki, log)
    if not server.up:
        raise HarnessError("the server doesn't start for the base:\n" + log.read_text(errors="replace")[-3000:])
    try:
        user = User(server.client, random.Random(0), "zqt-base")
        _good(user.make_list("main"))
        _good(user.make_task(user.token()))
        _good(user.save("main/shown", user.text(user.token())))
    finally:
        server.stop()
    time.sleep(1.1)     # its commits are of an earlier second than the run's


def cuts(log: Log, at: int) -> dict[str, Cut]:
    """Both under the profile that keeps the least."""
    def emptied(commit: int) -> dict:
        return {n: next((w for w in ways if w.how == EMPTY), ways[0]) for n, ways in choices(log, at, TREE, commit).items() if ways}

    least = earliest_commit(log, at, TREE)
    return {"all no sync kept lost": Cut(at, TREE, least, emptied(least)), "contents alone lost": Cut(at, TREE, at, emptied(at))}


def must_lose(log: Log, what: str, cut: Cut) -> None:
    """A cut that loses nothing asks nothing: no pass, but an error."""
    if state(log, cut) == state(log, whole(log, cut.at)):
        raise HarnessError(f"the cut {what!r} loses nothing")


def run(work: Path) -> int:
    """NOTHING or FOUND, the findings printed; an error is raised."""
    if why := cannot_trace(work):
        raise HarnessError(why)
    wiki, config = work / "wiki", work / "recording" / "base" / ".zone" / "config"
    begun = time.monotonic()

    def took(what: str) -> None:
        print(f"{time.monotonic() - begun:5.1f} s: {what}", flush=True)

    make_wiki(wiki, work / "base.log")
    took("the wiki is made")
    rec = record(wiki, work / "recording", Short(random.Random(1), "zqt-1"))
    lines = lines_of(wiki)
    (rec.folder / BROUGHT).write_text("{}")
    ledger, found = ledger_of(rec), 0
    took(f"recorded: {', '.join(m['name'] for m in rec.marks)}")

    def judged(what: str, verdict: Verdict, cut: Cut, killed: bool) -> None:
        nonlocal found
        took(f"{what}: {len(verdict.findings)} findings; limits met: {dict(verdict.met) or 'none'}; not asked: {dict(verdict.unasked) or 'nothing'}")
        if verdict.findings or verdict.errors:
            found += len(verdict.findings)
            print(report(rec, cut, killed, verdict, {"seed": 1, "epoch": what}), flush=True)
        if verdict.errors:
            raise HarnessError("; ".join(verdict.errors))

    if wrong := live(rec.marks):
        judged("the run", Verdict(wrong, log=(rec.folder / "server.log").read_text(errors="replace")), whole(rec.log), True)
    answered = ledger.answered[-2]      # the last save's, before the kill
    for what, cut in cuts(rec.log, answered).items():
        must_lose(rec.log, what, cut)
        folder = work / what.replace(" ", "-")
        image(rec.log, cut, folder)
        judged(what, judge(folder, ledger, cut.at, lines, config, folder.with_suffix(".log")), cut, False)
    end = whole(rec.log)        # last: its starts write to the wiki
    judged("the kill", judge(wiki, ledger, end.at, lines, config, work / "kill.log", killed=True), end, True)
    return FOUND if found else NOTHING


def caught(names: list[str]) -> int:
    """Whether the check finds each plant named, by a finding of that plant's."""
    missed = 0
    for name in names:
        if name not in plants.PLANTS:
            raise HarnessError(f"no plant {name!r}: {', '.join(plants.PLANTS)}")
        there = work_folder()
        env = {**os.environ, "ZONE_TEST_BINARY": str(plants.build(plants.PLANTS[name], there)), "ZONE_CRASH_DIR": str(there)}
        r = subprocess.run([sys.executable, "-m", "tests.crash", "short"], cwd=REPO, env=env, capture_output=True, text=True, timeout=600)
        keys = [line.removeprefix("FINDING ") for line in r.stdout.splitlines() if line.startswith("FINDING ")]
        its = [key for key in keys if plants.PLANTS[name].names(key)]
        missed += not its
        print(f"{name}: " + (f"caught by {its[0]}" if its else f"NOT CAUGHT; ended with {r.returncode}, all it found: {keys}\n{r.stdout[-3000:]}{r.stderr[-3000:]}"), flush=True)
    return FAILED if missed else NOTHING
