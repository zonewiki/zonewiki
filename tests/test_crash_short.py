"""The short check (tests/crash/short.py) on this server: recorded under strace,
killed, cut twice, started again and judged. ./run.sh's tools image has strace
and so has CI, which runs the suites in it."""

import os
import re
import subprocess
import sys

import pytest

from tests.crash import plants, short
from tests.crash.fsmodel import state, whole
from tests.crash.limits import LAST_HALF_MINUTE
from tests.goserver import REPO, binary
from tests.test_crash import Told

LIMIT = 100     # seconds: a hang; it takes about 5 (docs/spec/testing.md)


def traceable(tmp_path):
    if why := short.cannot_trace(tmp_path):
        said = f"the crash harness's short check needs strace, which ./run.sh's tools image has, on this machine and in CI: {why}"
        pytest.fail(said) if os.environ.get("CI") else pytest.skip(said)


def said_by(run, limit, slow=15):
    """What run prints until its end; a failure with it where it hangs."""
    try:
        return run.communicate(timeout=limit)[0]
    except subprocess.TimeoutExpired:
        run.terminate()     # it stops its server
        try:
            said = run.communicate(timeout=slow)[0]
        except subprocess.TimeoutExpired as late:
            said = (late.output or b"").decode(errors="replace")
        pytest.fail(f"over {limit} s:\n{said}")
    finally:
        run.kill()


def test_a_kill_and_two_power_cuts_lose_nothing_promised(tmp_path):
    traceable(tmp_path)
    # A process of its own: the harness sets the settings, for good.
    run = subprocess.Popen([sys.executable, "-m", "tests.crash", "short"], cwd=REPO, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE,
                           stderr=subprocess.STDOUT, text=True, env={**os.environ, "ZONE_CRASH_DIR": str(tmp_path), "ZONE_TEST_BINARY": str(binary())})
    said = said_by(run, LIMIT)
    assert run.returncode == 0, said
    # That it judged what it is meant to: a pass says nothing where nothing was done, or asked.
    assert "s: recorded: start, save, save, make task, change task, upload, save, kill\n" in said, said
    judged = re.findall(r"s: (.*): 0 findings; limits met: (.*); not asked: (.*)\n", said)
    assert [(what, unasked) for what, _, unasked in judged] == [(what, "nothing") for what in ("all no sync kept lost", "contents alone lost", "the kill")], said
    # A busy machine may meet the one: its commits are then older at the end.
    assert all(re.fullmatch(rf"none|{{'{LAST_HALF_MINUTE}': \d+}}", met) for _, met, _ in judged), said


def test_a_hang_that_stops_slowly_still_says_what_it_said():
    run = subprocess.Popen(["sh", "-c", "trap '' TERM; echo recorded; sleep 3"], stdout=subprocess.PIPE, text=True)
    with pytest.raises(pytest.fail.Exception, match="over 0.5 s:\nrecorded"):
        said_by(run, 0.5, slow=0.5)


def test_without_strace_it_is_skipped_and_fails_in_ci(tmp_path, monkeypatch):
    monkeypatch.setattr(short, "command", lambda log: [str(tmp_path / "strace")])
    monkeypatch.delenv("CI", raising=False)
    with pytest.raises(pytest.skip.Exception, match="which ./run.sh's tools image has.*no strace on this machine"):
        traceable(tmp_path)
    monkeypatch.setenv("CI", "true")
    with pytest.raises((pytest.fail.Exception, pytest.skip.Exception), match="no strace") as met:
        traceable(tmp_path)
    assert met.type is pytest.fail.Exception    # a skip would pass on as this test's own
    monkeypatch.setattr(short, "command", lambda log: ["sh", "-c", "echo ptrace: not permitted >&2; exit 1"])
    assert short.cannot_trace(tmp_path) == "strace can't trace here: ptrace: not permitted"


def test_its_cuts_lose_what_no_sync_kept():
    told = Told(start={"d/": None, "d/old": b"old"})
    told.new("d/new", b"new")
    told.write("d/old", b"OLD")
    log = told.log
    at = len(log.ops)
    left = {what: {path: node.data for path, node in state(log, cut).items() if node.kind == "file"} for what, cut in short.cuts(log, at).items()}
    assert left["all no sync kept lost"].keys() == {"d/old"}
    assert left["contents alone lost"].keys() == {"d/old", "d/new"} and left["contents alone lost"]["d/new"] == b""


def test_a_cut_that_loses_nothing_is_an_error():
    told = Told()
    told.new("new", b"new")
    log = told.log
    for what, cut in short.cuts(log, len(log.ops)).items():
        short.must_lose(log, what, cut)
    with pytest.raises(short.HarnessError, match="the cut 'all' loses nothing"):
        short.must_lose(log, "all", whole(log))


def test_an_unknown_plant_is_an_error():
    with pytest.raises(short.HarnessError, match="no plant 'P0': P1, "):
        short.caught(["P0"])


@pytest.mark.parametrize("findings, code", [(["O1 | save | page empty"], 0), (["O1 | save | page gone"], 2), ([], 2)])
def test_a_plant_counts_as_caught_by_its_own_finding_alone(findings, code, tmp_path, monkeypatch, capsys):
    monkeypatch.setattr(short, "work_folder", lambda: tmp_path)
    monkeypatch.setattr(plants, "build", lambda plant, work: work / "zonewiki")
    said = "".join(f"FINDING {key}\n  said\n" for key in findings)
    monkeypatch.setattr(short.subprocess, "run", lambda *a, **k: subprocess.CompletedProcess(a, 1, said, ""))
    assert short.caught(["P1"]) == code
    assert ("NOT CAUGHT" in capsys.readouterr().out) == bool(code)
