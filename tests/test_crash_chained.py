"""The crash hunt's later starts (O8, tests/crash/again.py) and its chains, an
epoch on what a cut of another left (tests/crash/epoch.py Onward, hunt.py
Chain). On folders and repositories made by hand; no server, no strace."""

import json
import os
import random
import shutil
import subprocess
from collections import Counter
from dataclasses import replace
from types import SimpleNamespace

import pytest

from tests import settings, test_crash_asked, test_crash_judged
from tests import test_crash_spaces as made
from tests.crash import again, epoch, hunt, limits, ops, oracles
from tests.crash.fsmodel import AGE
from tests.crash.ledger import COMMIT, DRAFT, PERSONS, PLACE, SAFE, VERSION, WRITTEN, Brought, GaveUp, look
from tests.crash.oracles import REPAIRED, History
from tests.crash.putback import settings_put_back  # noqa: F401

asked = test_crash_asked.asked
repo = test_crash_judged.repo


# O8.

def later(repo, change, may_commit=()):
    was = again.left(repo.wiki)
    change()
    return [f.lost for f in again.o8(repo.wiki, was, again.left(repo.wiki), "the second start", set(may_commit), REPAIRED)]


def test_a_later_start_that_changes_nothing_passes(repo):
    repo.save("old")

    def marks_of_its_own():
        (repo.wiki / ".zone/usage").mkdir(parents=True)
        for name in ("booted", "usage/counts.json", "config.lock"):
            (repo.wiki / ".zone" / name).write_text("x")
        repo.git("gc", "-q")            # packs, logs, the index

    assert later(repo, marks_of_its_own) == []


@pytest.mark.parametrize("path, change, lost", [
    ("main/p.md", "", "a file changed"), ("main/new.md", "x", "a file came"), ("main/q.md", None, "a file went"),
    (".zone/spaces/dev", "members = bob\n", "a file changed"), (".zone/sequences/7/intent.json", None, "an open record went"),
    (".zone/sequences/8/intent.json", "{}", "an open record came")])
def test_a_file_a_later_start_changed_is_found(repo, path, change, lost):
    for name in (".zone/spaces", ".zone/sequences/7", ".zone/sequences/8"):
        (repo.wiki / name).mkdir(parents=True)
    (repo.wiki / ".zone/spaces/dev").write_text("members = tester\n")
    (repo.wiki / ".zone/sequences/7/intent.json").write_text("{}")
    repo.save("q", "q.md")
    repo.save("old")
    file = repo.wiki / path
    assert later(repo, lambda: file.unlink() if change is None else file.write_text(change)) == [f"the second start: {lost}"]


def test_a_second_entry_and_any_other_commit_are_found(repo):
    repo.save("old")
    entry = lambda: repo.git("commit", "-q", "--allow-empty", "-m", f"{REPAIRED}: 1 file")
    assert later(repo, entry) == ["the second start: a second entry"]
    assert later(repo, entry, ["main"]) == [] and later(repo, entry, ["dev"]) == ["the second start: a second entry"]
    assert later(repo, lambda: (entry(), entry()), ["main"]) == ["the second start: a branch changed"]
    assert later(repo, lambda: repo.git("commit", "-q", "--allow-empty", "-m", "s"), ["main"]) == ["the second start: a branch changed"]
    assert later(repo, lambda: repo.git("reset", "-q", "--hard", "HEAD~1"), ["main"]) == ["the second start: a branch changed"]
    assert later(repo, lambda: repo.git("branch", "other")) == ["the second start: a branch came"]
    assert later(repo, lambda: repo.git("checkout", "-q", "other")) == ["the second start: a branch changed"]


def spoiling(monkeypatch, asked, at, spoil):
    """asked with the at-th start of the judging spoiling the wiki."""
    starts = []
    judge = asked

    def run(**how):
        real = oracles._start

        def start(folder, logs, v):
            starts.append(json.loads((folder / ".zone/booted").read_text())["boot"])
            if len(starts) == at:
                spoil(folder)
            return real(folder, logs, v)

        monkeypatch.setattr(oracles, "_start", start)
        return judge(**how)

    (asked.wiki / ".zone/booted").write_text('{"boot":"this"}')
    return run, starts


@pytest.mark.parametrize("at, which", [(2, "the second start"), (3, "a start in the next boot")])
def test_two_more_starts_are_made_and_each_is_asked(asked, monkeypatch, at, which):
    run, starts = spoiling(monkeypatch, asked, at, lambda folder: (folder / "dev/a.md").write_text("cut"))
    verdict = run()
    assert test_crash_asked.keys(verdict) == [f"O8 {which}: a file changed"] and not verdict.errors and not verdict.mended
    assert starts[:2] == ["this", "this"] and starts[2] != "this"


def test_a_space_the_first_start_didnt_check_may_get_its_entry_from_the_second(asked, monkeypatch):
    dev = asked.wiki / "dev"
    entry = lambda folder: subprocess.run(["git", "-C", str(dev), "-c", "user.name=u", "-c", "user.email=u@example.com", "commit", "-q", "--allow-empty",
                                           "-m", REPAIRED], check=True, env=settings.GIT_ENV)
    run, _ = spoiling(monkeypatch, asked, 2, entry)
    assert test_crash_asked.keys(run()) == ["O8 the second start: a second entry"]
    (dev / ".git" / limits.NOTE).write_text("{}\n")
    run, _ = spoiling(monkeypatch, asked, 2, entry)
    verdict = run(log=f"the history in {dev} {oracles.UNCHECKED}: why\n")
    assert not [key for key in test_crash_asked.keys(verdict) if key.startswith("O8")] and not verdict.mended


def test_after_a_cut_the_next_boots_start_makes_no_entry(asked, monkeypatch):
    run, _ = spoiling(monkeypatch, asked, 3, lambda folder: subprocess.run(
        ["git", "-C", str(folder / "dev"), "-c", "user.name=u", "-c", "user.email=u@example.com", "commit", "-q", "--allow-empty", "-m", REPAIRED], check=True, env=settings.GIT_ENV))
    assert test_crash_asked.keys(run()) == ["O8 a start in the next boot: a second entry"]


@pytest.mark.parametrize("at, found", [(2, ["O8 the second start: a second entry"]), (3, [])])
def test_after_a_kill_the_next_boots_start_may_make_its_entry(asked, monkeypatch, at, found):
    """In the same boot a start commits no text a kill left (C8 of the design's check)."""
    entry = lambda folder: subprocess.run(["git", "-C", str(folder / "dev"), "-c", "user.name=u", "-c", "user.email=u@example.com", "commit", "-q",
                                           "--allow-empty", "-m", REPAIRED], check=True, env=settings.GIT_ENV)
    judge = oracles.judge
    monkeypatch.setattr(oracles, "judge", lambda *args: judge(*args, killed=True))
    run, _ = spoiling(monkeypatch, asked, at, entry)
    assert test_crash_asked.keys(run()) == found


def test_o8_isnt_asked_beside_a_change_that_waits_and_is_beside_one_left_for_good(asked, monkeypatch):
    its = made.record_in(asked.wiki, "dev/zz.md", "main/zz.md")
    said = "O8: the spaces of a change across them that waits for a later start"
    assert asked(log=WAITS).unasked[said] == 1
    verdict = asked(log=made.LEFT)
    assert said not in verdict.unasked and not verdict.mended
    (its / "intent.json").write_text("")
    assert "O8: a change across spaces waits for a later start, and which spaces it is of can't be read" in asked(log=WAITS).unasked


WAITS = "A sequence 00ab isn't finished and removed: why\n"


@pytest.mark.parametrize("name, found", [
    ("dev/a.md", False), ("main/new.md", False), (".zone/sequences/00ab/part-1.json", False), (".zone/moves/00ab.json", False),     # the change's own
    ("ops/a.md", True), (".zone/spaces/ops", True), (".zone/moves/00cd.json", True), (".zone/sequences/00cd/part-1.json", True)])
def test_a_change_that_waits_takes_o8_from_its_own_spaces_alone(asked, monkeypatch, name, found):
    made.record_in(asked.wiki, "dev/zz.md", "main/zz.md")
    made.record_in(asked.wiki, "dev/yy.md", "main/yy.md", id="00cd")        # left for good
    for folder in ("ops", ".zone/moves"):
        (asked.wiki / folder).mkdir()
    run, _ = spoiling(monkeypatch, asked, 2, lambda folder: (folder / name).write_text("changed"))
    assert any(key.startswith("O8 the second start") for key in test_crash_asked.keys(run(log=WAITS + made.LEFT.replace("00ab", "00cd")))) == found


def test_a_wiki_is_mended_only_where_nothing_is_wrong(asked):
    assert asked().mended
    assert not asked(shown=test_crash_asked.LEAKS).mended


# The base a cut left.

def test_an_entry_of_an_earlier_epoch_isnt_this_starts():
    before, after = History("", [], set()), History("c", [], {"a", "c"})        # git tells nothing of the broken one
    assert oracles.o6_one_entry("main", before, after) and not oracles.o6_one_entry("main", before, after, known={"a"})
    assert oracles.o6_one_entry("main", before, History("c", [], {"a", "b", "c"}), known={"a"})


def test_the_bases_own_line_is_known_until_it_is_mended(repo):
    """The run's first start went from lost back to whole; a cut before that."""
    whole, lost = repo.save("whole"), repo.save("lost")
    line, given = [["later", 5], [whole, 1]], [[[lost, 2], [whole, 1]]]
    before = oracles.history(repo.repo, check=False)
    ask = lambda head, given: [f.lost for f in oracles.o5_kept("main", before, "", History(head, [(head, 0)], set()), line, AGE, given)]
    assert ask(whole, given) == [] and ask(whole, []) == ["an unknown commit"]


def test_judge_goes_back_along_the_bases_line(asked):
    """What the base's branch named, and was whole, isn't given up."""
    dev = asked.wiki / "dev"
    line = oracles.lines_of(asked.wiki)["dev"]
    test_crash_asked.commit(dev)
    mine = oracles.lines_of(asked.wiki)["dev"]
    judge = oracles.judge

    def with_given(given, change):
        test_crash_asked.oracles.judge = lambda *args: judge(*args, given=given)
        try:
            return test_crash_asked.keys(asked(change=change))
        finally:
            test_crash_asked.oracles.judge = judge

    assert with_given({"dev": [mine]}, lambda wiki: None) == [] and len(line) == 1
    assert "O5 an unknown commit" in with_given({}, lambda wiki: None)


def test_a_whole_commit_of_the_bases_line_given_up_is_found(asked, monkeypatch):
    dev, judge = asked.wiki / "dev", oracles.judge
    test_crash_asked.commit(dev)
    mine = oracles.lines_of(asked.wiki)["dev"]
    monkeypatch.setattr(oracles, "judge", lambda *args: judge(*args, given={"dev": [mine]}))
    run, _ = spoiling(monkeypatch, asked, 1, lambda folder: subprocess.run(["git", "-C", str(dev), "reset", "-q", "--soft", "HEAD~1"], check=True))
    assert test_crash_asked.keys(run()) == ["O5 a whole commit given up"]


def test_a_wiki_with_a_move_left_to_the_admin_is_no_base(asked):
    made.record_in(asked.wiki, "dev/p.md", "main/p.md")
    text = test_crash_asked.FILES["main/p.md"]
    marks = (made.moved(None, [["page", "dev/p.md", text]], test_crash_asked.MOVE), ("start", "", 4, 5, []), ("save", VERSION, 6, 7, [["page", "dev/b.md", test_crash_asked.FILES["dev/b.md"]]]))
    verdict = asked(*marks, change=lambda wiki: (wiki / "dev/p.md").write_text(text), log=made.LEFT, k=8)
    assert verdict.met[limits.MOVE_LEFT] == 1 and test_crash_asked.keys(verdict) == [] and not verdict.mended


def test_an_epochs_cuts_are_judged_with_the_lines_of_its_base(tmp_path, monkeypatch):
    for name in ("base/.zone", "out", "rec"):
        (tmp_path / name).mkdir(parents=True)
    said, given, ledger = [], {"main": [[["a", 1]]]}, made.spaces_ledger()
    monkeypatch.setattr(epoch, "record", lambda *args: SimpleNamespace(folder=tmp_path / "rec", marks=[], log=ledger.log, said=[]))
    monkeypatch.setattr(epoch, "ledger_of", lambda rec: ledger)
    monkeypatch.setattr(epoch, "pick", lambda *args: epoch.whole(ledger.log))
    monkeypatch.setattr(epoch, "image", lambda log, cut, folder: folder.mkdir())
    monkeypatch.setattr(epoch, "judge", lambda *args, **more: said.append(more["given"]) or oracles.Verdict())
    epoch.run({"seed": 1, "epoch": 2, "base": str(tmp_path / "base"), "out": str(tmp_path / "out"), "cuts": 1, "known": [], "given": given})
    assert said == [given] and json.loads((tmp_path / "rec/given.json").read_text()) == given


class Settled:
    """The start of its own that a base not taken as it lay gets."""
    up, late, took, starts = True, False, 0.1, []

    def __init__(self, folder, log):
        self.starts.append(folder)

    def stop(self):
        pass


@pytest.fixture
def onward(tmp_path, monkeypatch):
    served = type("Served", (Settled,), {"starts": []})
    monkeypatch.setattr(oracles, "Serving", served)
    left = tmp_path / "image-0"
    (left / ".zone").mkdir(parents=True)
    (left / "p").write_text("as cut")
    (tmp_path / "config").write_text("c")

    def take(ledger=made.spaces_ledger(), k=5, killed=False, mended=True, as_left=True, passed={}):
        o = epoch.Onward({"seed": 1, "epoch": 7, "cuts": 20, "begins": "x"}, tmp_path)
        o.after, o.of_kill, o.as_left = 0, True, as_left
        o.copy(left, killed)
        verdict = oracles.Verdict(mended=mended, passed=passed)
        got = o.take(verdict, ledger, k, "cut 3", killed, tmp_path / "config", {"main": [["b", 2]]}, {"main": [[["a", 1]]]})
        if got:
            o.copy(left, killed)        # one is enough
        return got, served.starts

    take.next = tmp_path / "next"
    return take


def test_an_epoch_goes_on_from_a_cut_as_it_lay_with_the_lines_it_had(onward):
    got, starts = onward()
    assert (onward.next / "p").read_text() == "as cut" and starts == []
    assert got["given"] == {"main": [[["b", 2]], [["a", 1]]]} and got["begins"] == "what cut 3 of epoch 7 left, as it lay; that one began with x"
    assert not got["same_boot"] and onward(killed=True)[0]["same_boot"]


def test_what_the_judged_start_passed_over_goes_along_where_the_next_does_it_again(onward):
    passed = {"main": ["a", "b", "c"]}
    assert Brought.of(onward(passed=passed)[0]["brought"]).passed == passed
    assert Brought.of(onward(passed=passed, as_left=False)[0]["brought"]).passed == {}


def test_the_commits_given_up_go_along(onward, monkeypatch):
    ledger = made.spaces_ledger()
    ledger.brought = Brought(given_up={"a"})
    assert Brought.of(onward(ledger)[0]["brought"]).given_up == {"a"}
    line = f"a power cut broke the history in /w/main: it went back; commits given up: 1: {'b' * 40}; the files\n"
    start_alone = epoch.start_alone
    monkeypatch.setattr(epoch, "start_alone", lambda *a: replace(start_alone(*a), log=line))
    assert Brought.of(onward(ledger, as_left=False)[0]["brought"]).given_up == {"a", "b" * 40}      # a start of its own came between


def test_the_commits_a_start_cut_short_gave_up_go_along_where_the_branch_went_back(onward):
    """The next epoch's start finds that history whole, and names nothing."""
    left = test_crash_judged.JudgedRepo(onward.next.parent / "image-0")
    to = left.save("whole")
    ledger = made.spaces_ledger(("start", "", 1, 9, []))
    ledger.gave_up = [(4, "main", GaveUp("/w/main", to, {"b" * 40}))]
    given_up = lambda k: Brought.of(onward(ledger, k)[0]["brought"]).given_up
    assert given_up(5) == given_up(4) == {"b" * 40} and given_up(3) == set()
    left.save("the branch as it was before that start")
    assert given_up(5) == set() and given_up(9) == {"b" * 40}


def test_one_with_something_wrong_is_no_base(onward):
    assert onward(mended=False)[0] is None and not onward.next.exists()


def test_a_cut_move_is_finished_before_the_next_epoch(onward):
    cut_move = made.spaces_ledger(made.moved(answered=7))
    started = made.spaces_ledger(made.moved(None, []), ("start", "", 6, 8, []))
    for ledger, k, more, settled in ((started, 7, {}, 1), (started, 9, {}, 0), (cut_move, 5, {}, 1), (cut_move, 8, {}, 0), (made.spaces_ledger(), 5, {"as_left": False}, 1)):
        oracles.Serving.starts.clear()
        got, starts = onward(ledger, k, **more)
        assert len(starts) == settled and (got["given"] == {}) == bool(settled)


def test_a_change_left_open_is_finished_before_the_next_epoch(onward, monkeypatch):
    left = onward.next.parent / "image-0"
    made.record_in(left)
    monkeypatch.setattr(oracles.Serving, "stop", lambda self: shutil.rmtree(onward.next / ".zone/sequences"))
    assert onward()[0]["given"] == {} and len(oracles.Serving.starts) == 1


def test_a_base_whose_own_start_fails_is_said(onward):
    oracles.Serving.up = False
    with pytest.raises(epoch.Unsettled) as said:
        onward(as_left=False)
    assert test_crash_asked.keys(said.value.verdict) == ["O7 another start on the same: refused to start"] and not onward.next.exists()


def test_an_epoch_goes_on_with_what_it_brings_along(onward):
    left = onward.next.parent / "image-0"
    for name, text in (("main/a.md", "mine"), ("main/b.md", "zqt-7-1."), ("main/_assets/x.bin", "x")):
        (left / name).parent.mkdir(exist_ok=True, parents=True)
        (left / name).write_text(text)
    subprocess.run(["git", "init", "-q", str(left / "main")], check=True)
    ledger = made.spaces_ledger(("save", VERSION, 1, 2, [["page", "main/a.md", "mine"]]), base={("page", "main/b.md"): ["zqt-7-1."]})
    ledger.brought = Brought(held={"main": {"zqt-6-1."}})
    for as_left in (True, False):
        got = Brought.of(onward(ledger, as_left=as_left)[0]["brought"])
        assert got == Brought({("page", "main/a.md"): (VERSION, "save")}, {"main": ["main/_assets/x.bin", "main/a.md", "main/b.md"]}, {"main": {"zqt-6-1.", "zqt-7-1."}},
                              names={"main": {"main/a", "main/b"}}, uploads={"main": {"main/_assets/x.bin"}}, lain={"main": {"main/_assets/x.bin": "it lay there"}},
                              texts={"main": {"zqt-6-1.", "zqt-7-1."}})
    (left / "main/.git/index").write_bytes(b"no index")
    assert onward(ledger)[0]["brought"]["open"] == {"main": None}


def test_a_chain_is_six_epochs_numbered_whatever_the_jobs(tmp_path, monkeypatch):
    specs = []

    def popen(args, **more):
        specs.append(json.loads(open(args[-1]).read()))
        return SimpleNamespace(pid=0, returncode=0, poll=lambda: 0, wait=lambda s: 0)

    monkeypatch.setattr(hunt.subprocess, "Popen", popen)
    monkeypatch.setattr(hunt, "_end", lambda running: None)
    h = hunt.Hunt(tmp_path, 1, 2, None)
    for n in range(hunt.LINKS):
        h.launch()
        h.launch()
        for r in h.running:
            (r.out / "next").mkdir()
            (r.out / "next/who").write_text(str(r.epoch))
            left = {"base": str(r.out / "next"), "begins": f"of {r.epoch}, as it lay", "given": {}, "same_boot": False}
            (r.out / "result.json").write_text(json.dumps({"next": left if n != 2 else None}))
        for spec in specs[-2:]:
            if spec["base"] != str(h.base):
                assert open(f"{spec['base']}/who").read() == str(spec["epoch"] - 1) and spec["begins"] == f"of {spec['epoch'] - 1}, as it lay"
        h.collect()
    assert [s["epoch"] for s in specs] == [e for n in range(1, 7) for e in (n, n + 6)]
    assert [s["base"] == str(h.base) for s in specs[::2]] == [True, False, False, True, False, False]       # the third left none
    assert (h.totals.chained, h.totals.as_left) == (8, 8) and not list(tmp_path.glob("base-*"))
    h.launch()
    assert specs[-1]["epoch"] == 13 and "begins" not in specs[-1]
    shutil.rmtree(tmp_path)


def test_a_finding_names_and_keeps_its_base(tmp_path, monkeypatch):
    ledger = made.spaces_ledger(("save", VERSION, 1, 2, [["page", "main/a.md", "x"]]))
    rec = SimpleNamespace(folder=tmp_path / "rec", marks=ledger.marks, log=ledger.log)
    (rec.folder / "base").mkdir(parents=True)
    (rec.folder / "base/p").write_text("the base")
    for name, text in (("trace", "t"), ("recording.json", "{}"), ("lines.json", "{}"), ("given.json", '{"main": []}'), ("brought.json", "{}"), ("server.log", "")):
        (rec.folder / name).write_text(text)
    monkeypatch.setattr(epoch, "ledger_of", lambda rec: ledger)
    (before := tmp_path / "before").mkdir()
    verdict = oracles.Verdict([oracles.Finding("O1", "save", "page old", "")])
    verdict.skip("O3", "why", "GET /changes shows bob x.bin")
    spec = {"seed": 1, "epoch": 2, "begins": "what cut 3 of epoch 1 left"}
    to = epoch.keep(tmp_path, spec, rec, epoch.whole(ledger.log), True, verdict, before)
    epoch._untar(to / "base.tar.gz", tmp_path / "again")
    assert (tmp_path / "again/p").read_text() == "the base" and json.loads((to / "given.json").read_text()) == {"main": []}
    assert "what cut 3 of epoch 1 left" in (to / "report.txt").read_text() and json.loads((to / "finding.json").read_text())["base"] == spec["begins"]
    assert "\nnot asked: {'O3: why': 1}\n  one of O3: why: GET /changes shows bob x.bin\n" in (to / "report.txt").read_text()
    # And judge asks with the lines that base had.
    (to / "given.json").write_text('{"main": [[["a", 1]]]}')
    said = []
    monkeypatch.setattr(epoch, "load", lambda folder: SimpleNamespace(folder=folder, marks=ledger.marks, log=ledger.log))
    monkeypatch.setattr(epoch, "judge", lambda *args: said.append(args[-2:]) or oracles.Verdict())
    epoch.judge_again(to, tmp_path / "work")
    assert said == [(True, {"main": [[["a", 1]]]})]


def test_a_folder_judged_again_tells_the_example_of_what_wasnt_asked(tmp_path, monkeypatch, capsys):
    (tmp_path / "cut.json").write_text("{}")
    (tmp_path / "finding.json").write_text('{"key": "k"}')
    verdict = oracles.Verdict()
    verdict.skip("O3", "why", "GET /changes shows bob x.bin")
    monkeypatch.setattr(hunt, "judge_again", lambda folder, work: verdict)
    assert hunt.judge(tmp_path, str(tmp_path)) == hunt.NOTHING
    assert "\nnot asked: {'O3: why': 1}\n  one of O3: why: GET /changes shows bob x.bin\n" in capsys.readouterr().out


def test_a_kept_folder_has_its_times_to_the_ns(tmp_path):
    """The saved note names a file by them: a replay whose times are rounded commits less than the hunt's own start."""
    was, times = tmp_path / "was", {"ops/a.md": 1798170336857298573, "ops/b.md": 1798170337000000001, "ops": 1798170337029299701, "link": 1798170337029299703}
    (was / "ops").mkdir(parents=True)
    (was / "link").symlink_to("ops/gone.md")
    for name in ("a.md", "b.md"):
        (was / "ops" / name).write_text(name)
    for name, ns in times.items():
        os.utime(was / name, ns=(ns, ns), follow_symlinks=False)
    epoch._tar(was, tmp_path / "kept.tar.gz")
    epoch._untar(tmp_path / "kept.tar.gz", tmp_path / "again")
    assert {name: (tmp_path / "again" / name).lstat().st_mtime_ns for name in times} == times


# What the base brought along of the epochs before it (ledger.Brought).

A = "main/a.md"
SAVE = ("save", VERSION, 3, 4, [["page", A, "new"]])
START = ("start", "", 0, 1, [])


def chained_ledger(*marks, base="mine", **brought):
    """A ledger whose base brought main/a.md along."""
    ledger = made.spaces_ledger(*marks, base={("page", A): [base]} if base is not None else {})
    ledger.brought = Brought(**brought)
    return ledger


def kept(ledger):
    return [(k.value, k.alone and k.alone["name"]) for k in ledger.kept(9, {("page", A): ["new"]})]


@pytest.mark.parametrize("how", [SAFE, PLACE])
def test_a_hand_edit_of_the_base_written_over_is_asked(how):
    ask = lambda opened, *marks: kept(chained_ledger(*marks, SAVE, made={("page", A): (how, "edit by hand")}, open={"main": opened}))
    assert ask([A]) == [("mine", None)] and ask([]) == []       # its commit in the base is on the disk: O5's
    left = ("start", "", 0, 1, [], {"open": [A]})
    assert ask(None, left) == [("mine", None)]                  # git couldn't say, and the start left it uncommitted
    assert ask(None, START) == [("mine", "start")]              # or in a commit


def test_a_hand_edit_whose_commit_the_first_start_gave_up_is_asked_once_written_over():
    """git status calls it committed in the base: its commit's text is what the cut took."""
    start = ("start", "", 0, 1, [], {"open": [A]})
    ask = lambda how, *marks: kept(chained_ledger(*marks, SAVE, made={("page", A): (how, "x")}, open={"main": []}))
    for how in (SAFE, PLACE):
        assert ask(how, start) == [("mine", None)] and ask(how, START) == []
        assert ask(how, start, ("commit all", COMMIT, 1, 2, [])) == [("mine", "commit all")]
    assert ask(VERSION, start) == [] and ask(VERSION, start, ("commit all", COMMIT, 1, 2, [])) == [("mine", "commit all")]


def test_a_text_of_the_base_zonewiki_made_is_asked_once_it_is_committed():
    ask = lambda how, *marks: kept(chained_ledger(*marks, SAVE, made={("page", A): (how, "x")}, open={"main": [A]}))
    for how in (VERSION, DRAFT):
        assert ask(how) == [] and ask(how, START) == [("mine", "start")]


def test_o2_finds_a_text_of_the_base_in_no_version(repo):
    repo.save("new", "a.md")
    ledger = chained_ledger(SAVE, made={("page", A): (SAFE, "edit by hand")}, open={"main": [A]})
    found, _ = oracles.o2(ledger, 9, look(repo.wiki), oracles.history(repo.repo).objects)
    assert [(f.op, f.lost) for f in found] == [("save", "safe text kept for the write")]


def test_o6_asks_for_a_save_the_base_brought_along(repo):
    """Its commit lost in the cut of the epoch before, its note gone before the repair was on the disk."""
    repo.save("old", "a.md")
    (repo.repo / "a.md").write_text("mine")
    objects = oracles.history(repo.repo).objects

    def ask(how=VERSION, *marks, left=None, base="mine"):
        ledger = chained_ledger(*marks, base=base, made={("page", A): (how, "append")}, open={"main": [A]})
        return [(f.op, f.lost) for f in oracles.o6(ledger, 9, repo.wiki, "main", {}, look(repo.wiki), objects, left=left)]

    assert ask() == ask(VERSION, START, left=2.0) == [("append", "page uncommitted")]
    assert ask(SAFE) == ask(DRAFT) == ask(WRITTEN) == []
    assert ask(VERSION, START, left=-1.0) == ask(left=2.0) == []        # the repair may be among the last 40 s, or not made yet
    assert ask(VERSION, ("save", VERSION, 1, None, [["page", A, "mine"]])) == []       # this epoch's, not answered
    (repo.repo / "a.md").unlink()
    assert ask(base=None) == [("append", "page uncommitted")]       # a deletion
    edit, commit = ("edit by hand", SAFE, 1, 2, [["page", A, "x"]]), ("commit by hand", PERSONS, 2, 3, [], {"sha": "x"})
    assert ask(VERSION, edit, commit, base=None) == [] and ask(VERSION, commit, base=None) == [("append", "page uncommitted")]


def test_o6_asks_for_what_a_start_brought_over_in_a_move_a_kill_stopped(repo):
    """Once it has answered; and an epoch later."""
    repo.save("old", "a.md")
    (repo.repo / "a.md").write_text("mine")
    there, objects = look(repo.wiki), oracles.history(repo.repo).objects
    finished = lambda answered: ("start", "", 2, answered, [["page", A, "mine"]])
    ask = lambda ledger: [(f.op, f.lost) for f in oracles.o6(ledger, 9, repo.wiki, "main", {}, there, objects)]
    ledger = chained_ledger(finished(3), base="old")
    assert ask(ledger) == [("start", "page uncommitted")] and ask(chained_ledger(finished(None), base="old")) == []
    later = made.spaces_ledger(base=there)
    later.brought = ledger.hand_on(9, there, False, {"main": [A]}, {})
    assert ask(later) == [("start", "page uncommitted")]


def test_what_an_epoch_hands_on():
    page = lambda name: ("page", f"main/{name}.md")
    marks = [("save", VERSION, 0, 1, [[*page("saved"), "s"], [*page("gone"), None]]), ("edit by hand", SAFE, 1, 2, [[*page("safe"), "h"]]),
             ("edit by hand", PLACE, 2, 3, [[*page("torn"), "whole"]]), ("edit by hand", SAFE, 3, 4, [[*page("undone"), "lost"]]),
             ("save", VERSION, 4, None, [[*page("cut"), "c"]])]
    ledger = made.spaces_ledger(*marks, base={page("undone"): ["was"], page("still"): ["still"]})
    ledger.brought = Brought({page("undone"): (VERSION, "append"), page("away"): (VERSION, "delete")})
    there = {page("saved"): ["s"], page("safe"): ["h"], page("torn"): ["wh"], page("undone"): ["was"], page("cut"): ["c"], page("still"): ["still"]}
    got = ledger.hand_on(9, there, False, {"main": [A]}, {"main": {"t"}})
    assert got.made == {page("saved"): (VERSION, "save"), page("gone"): (VERSION, "save"), page("safe"): (SAFE, "edit by hand"),
                        page("torn"): (PLACE, "edit by hand"), page("undone"): (VERSION, "append"), page("away"): (VERSION, "delete")}
    assert Brought.of(json.loads(json.dumps(got.said()))) == got
    ledger = made.spaces_ledger(*marks[:1], ("edit by hand", SAFE, 3, 4, [[*page("gone"), "x"]]), ("commit by hand", PERSONS, 5, 6, [], {"sha": "x"}), base={})
    assert page("gone") not in ledger.hand_on(9, {page("saved"): ["s"]}, False, {}, {}).made      # git may have the person's


def moved_before(asked, monkeypatch, brought):
    """bob is shown dev/a.md's text, which lay in main an epoch earlier."""
    spaces_ledger = made.spaces_ledger

    def ledger(*marks, **more):
        out = spaces_ledger(*marks, **more)
        out.brought = brought
        return out

    monkeypatch.setattr(made, "spaces_ledger", ledger)
    return asked(shown={("bob", "/changes"): (200, test_crash_asked.FILES["dev/a.md"])})


def test_the_name_of_a_page_gone_an_epoch_earlier_is_still_secret():
    said = lambda names: json.loads(json.dumps(Brought(names=names).said()))
    for names, found, counted in (({made.HOME: {f"{made.HOME}/gone"}}, [made.READS_IT + "a page's name is shown"], 0), ({}, [], 0), (None, [], 1)):
        ledger, there, v = made.spaces_ledger(base=made.wiki()), made.wiki(), oracles.Verdict()
        ledger.brought = Brought.of(said(names))
        assert ledger.brought.names == names
        rights = made.Rights(ledger, 1, ledger.allowed(1), there)
        made.o3_reads("bob", made.serving(there, "bob", shown={"/changes": f"deleted {made.HOME}/gone"}), rights, {}, v)
        assert [f.lost for f in v.findings] == found and sum(n for why, n in v.unasked.items() if "gone before" in why) == counted
        if names is not None:
            assert ledger.hand_on(1, there, False, {}, {}, rights.names()).names == {**names, "main": {"main/p"}, "dev": {"dev/p"}}


def test_the_name_of_an_upload_gone_an_epoch_earlier_is_still_secret():
    gone = f"{made.HOME}/_assets/gone.bin"
    for uploads, found, counted in (({made.HOME: {gone}}, [made.READS_IT + "an upload's name is shown"], 0), ({}, [], 0), (None, [], 1)):
        ledger, there, v = made.spaces_ledger(base=made.wiki()), made.wiki(), oracles.Verdict()
        ledger.brought = Brought.of(json.loads(json.dumps(Brought(uploads=uploads).said())))
        assert ledger.brought.uploads == uploads
        rights = made.Rights(ledger, 1, ledger.allowed(1), there)
        made.o3_reads("bob", made.serving(there, "bob", shown={"/changes": "deleted gone.bin"}), rights, {}, v)
        assert [f.lost for f in v.findings] == found and sum(n for why, n in v.unasked.items() if "an upload gone before" in why) == counted
        if uploads is not None:
            assert ledger.hand_on(1, there, False, {}, {}, {}, rights.uploads()[1]).uploads == {**uploads, "dev": {"dev/_assets/x.bin"}}


def test_what_an_older_folder_doesnt_tell_is_told_by_no_later_epoch_either():
    """Else what went before that folder is neither secret nor counted."""
    there, some, why = made.wiki(), {"main": {"main/gone"}}, {"main": {"main/gone": "it lay there"}}
    for brought, told in ((None, set()), (Brought(names=None, uploads=None, lain=None), set()), (Brought(uploads=None, lain=None), {"names"}),
                          (Brought(lain=None), {"names", "uploads"}), (Brought(), {"names", "uploads", "lain"}), (Brought.of({}), {"names", "uploads", "lain"})):
        ledger = made.spaces_ledger(base=there)
        ledger.brought = brought
        for _ in range(2):      # the next epoch's, and the one's after it
            ledger.brought = Brought.of(json.loads(json.dumps(ledger.hand_on(1, there, False, {}, {}, some, some, why).said())))
            assert {key for key in ("names", "uploads", "lain") if getattr(ledger.brought, key) is not None} == told


def test_an_upload_that_may_have_come_an_epoch_earlier_is_told_from_one_that_did():
    came, found = "main/_assets/x.bin", ["one who was never a member reads again: an upload's name is shown"]
    for lain, files, wrong, why in (({"main": {came: "it lay there"}}, set(), [], "it lay there"), ({}, set(), found, ""), ({}, {came}, [], "it is in its history"),
                                    (None, set(), [], "an older folder doesn't say whether it lay there")):
        ledger, there, v = made.spaces_ledger(base=made.wiki(made.WITHOUT_BOB)), made.wiki(made.WITHOUT_BOB), oracles.Verdict()
        ledger.brought = Brought(uploads={"main": {came}}, lain=lain)
        rights = made.Rights(ledger, 1, ledger.allowed(1), there, files=lambda space: files)
        made.o3_reads("bob", made.serving(there, "bob", shown={"/changes": "added x.bin"}), rights, {}, v)
        assert [f.lost for f in v.findings] == wrong and set(v.unasked) == set(v.examples) == ({made.UNSURE + why} if why else set())


def next_epoch(ledger, k, there, **more):
    """The ledger of the next epoch, on what lies there, with nothing done yet."""
    rights = made.Rights(ledger, k, ledger.allowed(k), there, **more)
    surely, at_most = rights.tokens()
    lain, uploads = rights.uploads()
    out = made.spaces_ledger(base=there)
    out.brought = Brought.of(json.loads(json.dumps(ledger.hand_on(k, there, False, {}, surely, rights.names(), uploads, lain, at_most).said())))
    return out


def bob_shown(ledger, k, there, shown, **more):
    made.o3_reads("bob", made.serving(there, "bob", shown={"/changes": shown}), made.Rights(ledger, k, ledger.allowed(k), there, **more), {}, v := oracles.Verdict())
    return [f.lost for f in v.findings], dict(v.unasked)


def test_that_git_couldnt_say_it_stays_so_in_every_later_epoch():
    there = made.wiki(made.WITHOUT_BOB)
    ledger, unsure = made.spaces_ledger(made.moved(None, [], move=MOVED_IN), base=there), {made.UNSURE + "git can't say whether it lay there": 1}
    assert bob_shown(ledger, 5, there, "added x.bin", files=lambda space: None) == ([], unsure)
    ledger = next_epoch(ledger, 5, there, files=lambda space: None)
    for _ in range(2):      # its history is whole again, and without it
        assert bob_shown(ledger, 1, there, "added x.bin") == ([], unsure)
        ledger = next_epoch(ledger, 1, there)


def test_a_text_the_cut_left_nowhere_is_as_secret_in_every_later_epoch():
    there = made.wiki(made.WITHOUT_BOB)
    ledger, k = made.spaces_ledger(("save", VERSION, 1, None, [["page", "dev/p.md", "zqt-5-5."]]), ("save", VERSION, 2, None, [["page", "main/p.md", "zqt-5-6."]]), base=there), 5
    for _ in range(3):
        assert bob_shown(ledger, k, there, "zqt-5-5. zqt-5-6.") == (["one who was never a member reads again: a text is shown"], {})
        ledger, k = next_epoch(ledger, k, there), 1
    ledger.brought.texts["main"].add("zqt-5-5.")        # a move undone was to bring it there: did it commit its part?
    assert bob_shown(ledger, 1, there, "zqt-5-5.", past=lambda space: {"zqt-5-5."} if space == "main" else set()) == ([], {})
    assert len(bob_shown(ledger, 1, there, "zqt-5-5.")[0]) == 1


def test_an_epoch_hands_on_the_texts_that_may_have_lain_there_too(onward):
    ledger = made.spaces_ledger(("save", VERSION, 1, None, [["page", "dev/p.md", "zqt-5-5."]]), base=made.wiki())
    got = Brought.of(onward(ledger)[0]["brought"])
    assert got.texts["dev"] == got.held["dev"] | {"zqt-5-5."} and "zqt-5-5." not in got.held["dev"]
    # An older folder said only what surely did.
    there = made.wiki(made.WITHOUT_BOB)
    ledger = made.spaces_ledger(base=there)
    for texts, counted in ((None, 1), ({}, 0)):
        ledger.brought = Brought(texts=texts)
        assert sum(n for why, n in bob_shown(ledger, 1, there, "")[1].items() if "a text a cut left nowhere" in why) == counted


def test_a_private_space_known_only_by_an_upload_is_secret():
    there = {**made.wiki(), ("upload", f"{made.JOURNAL}/_assets/j.bin"): ["1 a"]}
    assert bob_shown(made.spaces_ledger(base=there), 1, there, f"in {made.JOURNAL}.")[0] == [made.READS_IT + "a private space's name is shown"]


@pytest.mark.parametrize("its", [{}, {("page", f"{made.JOURNAL}/a.md"): ["zqt-9-9."]}, {("upload", f"{made.JOURNAL}/_assets/j.bin"): ["1 a"]}])
def test_a_private_space_whose_file_went_an_epoch_earlier_is_still_secret(its):
    there = made.wiki()
    ledger, k = made.spaces_ledger(base={**there, ("space", made.JOURNAL): [made.OWN], ("page", f"{made.HOME}/a.md"): ["zqt-2-1."], **its}), 5
    for _ in range(3):
        assert bob_shown(ledger, k, there, f"in {made.JOURNAL}.") == ([made.READS_IT + "a private space's name is shown"], {})
        assert bob_shown(ledger, k, there, f"in {made.HOME}.") == ([], {})       # the personal one's says no more than its user's
        ledger, k = next_epoch(ledger, k, there), 1


MOVED_IN = {**made.MOVE, "from": "dev", "to": "main", "pages": {}, "texts": {}, "uploads": {"main/_assets/x.bin": "1 a"}}


def test_an_upload_a_move_undone_had_committed_goes_along_as_one_that_lay_there(onward):
    """Of the uploads of a move cut, the history of the space it was to says it."""
    main = onward.next.parent / "image-0/main"
    (main / "_assets").mkdir(parents=True)
    (main / "_assets/x.bin").write_text("x")
    subprocess.run(["git", "init", "-q", str(main)], check=True)
    ledger = made.spaces_ledger(made.moved(None, [], move=MOVED_IN), ("start", "", 6, 7, []))
    for commit in (False, True):
        if commit:
            test_crash_asked.commit(main)
        (main / "_assets/x.bin").unlink(missing_ok=True)
        test_crash_asked.commit(main)
        got = Brought.of(onward(ledger, k=8)[0]["brought"])
        assert got.uploads["main"] == {"main/_assets/x.bin"} and got.lain == ({"main": {"main/_assets/x.bin": "it is in its history"}} if commit else {})
        (main / "_assets/x.bin").write_text("x")


def test_the_judging_asks_git_for_such_an_upload(asked):
    main = asked.wiki / "main"
    (asked.wiki / "dev/_assets/x.bin").write_text("x")
    judged = lambda: asked(made.moved(None, [], move=MOVED_IN), shown={("bob", "/changes"): (200, "added x.bin")})
    leak = "O3 one who was never a member reads again: an upload's name is shown"
    assert leak in test_crash_asked.keys(judged())
    (main / "_assets").mkdir()
    (main / "_assets/x.bin").write_text("x")
    test_crash_asked.commit(main)
    (main / "_assets/x.bin").unlink()
    test_crash_asked.commit(main)
    verdict = judged()
    assert leak not in test_crash_asked.keys(verdict) and verdict.unasked[made.UNSURE + "it is in its history"] == 1


def test_the_uploads_of_a_history_are_of_every_version_or_not_told(repo):
    assert oracles.uploads_in(repo.wiki, "dev") == set()        # without a history nothing of one is shown
    assert oracles.uploads_in(repo.wiki, "main") is None        # HEAD names no commit
    (repo.repo / "_assets").mkdir()
    (repo.repo / "_tasks/files/t/_assets").mkdir(parents=True)
    repo.save("x", "_assets/\u00e4 b.bin")
    first = repo.save("x", "_tasks/files/t/_assets/y.bin")
    (repo.repo / "_assets/\u00e4 b.bin").unlink()
    repo.save("new")
    assert oracles.uploads_in(repo.wiki, "main") == {"main/_assets/\u00e4 b.bin", "main/_tasks/files/t/_assets/y.bin"}
    repo.git("checkout", "-q", "-b", "other", first)
    repo.git("rm", "-q", "-r", "_tasks")
    repo.save("other", "q.md")
    repo.git("checkout", "-q", "main")
    repo.git("merge", "-q", "--no-commit", "other")
    (repo.repo / "_assets").mkdir(exist_ok=True)
    repo.save("x", "_assets/of-the-merge.bin")
    assert "main/_assets/of-the-merge.bin" in oracles.uploads_in(repo.wiki, "main")
    repo.torn(first)
    assert oracles.uploads_in(repo.wiki, "main") is None


def test_a_text_that_moved_away_an_epoch_earlier_is_no_leak(asked, monkeypatch):
    assert test_crash_asked.keys(moved_before(asked, monkeypatch, Brought(held={"main": {"zqt-1-2."}}))) == []


def test_one_that_didnt_is(asked, monkeypatch):
    assert test_crash_asked.keys(moved_before(asked, monkeypatch, Brought(held={"main": {"zqt-1-9."}}))) == [test_crash_asked.LEAKED[1]]


def test_a_text_that_went_from_a_space_an_epoch_earlier_is_still_secret(asked, monkeypatch):
    monkeypatch.setitem(test_crash_asked.FILES, "dev/a.md", "zqt-0-5.")      # lies nowhere now
    assert test_crash_asked.keys(moved_before(asked, monkeypatch, Brought(held={"dev": {"zqt-0-5."}}))) == [test_crash_asked.LEAKED[1]]


def test_what_an_older_folder_doesnt_say_is_counted_as_not_asked(asked, repo, monkeypatch):
    verdict = moved_before(asked, monkeypatch, None)
    assert test_crash_asked.keys(verdict) == [] and [said[:2] for said in verdict.unasked if said != test_crash_asked.NO_TOKEN] == ["O3"] * 3
    monkeypatch.undo()
    # O2 and O6: only where the text is in no version.
    ledger, unasked = made.spaces_ledger(SAVE, base={("page", A): ["mine"]}), Counter()
    ledger.brought = None
    for text, n in (("mine", 0), ("new", 1)):
        repo.save(text, "a.md")
        objects = {oracles.blob(text)}
        assert oracles.o2(ledger, 9, look(repo.wiki), objects, unasked=unasked)[0] == [] and unasked.total() == n
    (repo.repo / "a.md").write_text("mine")
    assert oracles.o6(ledger, 9, repo.wiki, "main", {}, look(repo.wiki), objects, unasked=unasked) == []
    assert sorted(said[:2] for said in unasked) == ["O2", "O6"]


def test_a_text_written_over_by_several_is_counted_as_not_asked():
    group = lambda at: {"group": {"at": at, "size": 2}, "outcomes": []}
    ledger = made.spaces_ledger(("edit by hand", SAFE, 0, 1, [["page", A, "mine"]]), ("edit by hand", SAFE, 3, 4, [["page", A, "x"]], group(0)),
                                ("save", VERSION, 3, 4, [["page", A, "new"]], group(1)), base={("page", A): ["old"]})
    for objects, n in ((set(), 1), ({oracles.blob("mine"), oracles.blob("x")}, 0)):
        unasked = Counter()
        assert oracles.o2(ledger, 9, {("page", A): ["new"]}, objects, unasked=unasked)[0] == [] and unasked.total() == n


# The starts in the run.

def test_a_later_start_of_the_run_that_gives_up_a_commit_is_found(repo):
    whole, lost = repo.save("one"), repo.save("two")

    class Server:
        marks = []

        def length(self):
            return 1

        def start(self):
            repo.git("reset", "-q", "--soft", whole)

    plan = ops.Epoch(random.Random(1), "zqt-1")
    plan.s, plan.wiki, plan.there, plan.open, plan.cut, plan.stopped = Server(), repo.wiki, look(repo.wiki), [], None, False
    plan.start(False)
    again, = plan.s.marks
    assert [sha for sha, _ in again["gave_up"]["main"]] == [lost]
    repo.save("three")
    lines, first = oracles.lines_of(repo.wiki), {**again, "gave_up": {}}
    ask = lambda *marks: [(f.oracle, f.op, f.lost) for f in oracles.o5_run(list(marks), repo.wiki / "none", {}, lines)]
    assert ask(first) == [] and ask(first, again) == [("O5", "start", "a whole commit given up")]


def test_the_runs_first_start_goes_back_no_further_than_it_must(repo, tmp_path):
    shas = [repo.save(text) for text in ("one", "two", "three")]
    shutil.copytree(repo.repo, tmp_path / "base/main")
    base, line = made_repo(tmp_path / "base"), [[sha, 1] for sha in reversed(shas)]
    base.torn(shas[2])                                  # as the cut of the epoch before left it
    repo.git("reset", "-q", "--soft", shas[1])
    start = {"name": "start", "run": 1, "ended": 5, "gave_up": {"main": [[shas[2], 1]]}}
    ask = lambda *more: [f.lost for f in oracles.o5_run([start, *more], tmp_path / "base", {"main": [line]}, oracles.lines_of(repo.wiki))]
    assert ask() == []
    repo.git("reset", "-q", "--soft", shas[0])
    assert ask() == ["a whole commit given up"]
    later = {**start, "gave_up": {"main": [[shas[1], 1]]}}
    assert ask(later) == ["a whole commit given up"]    # the later one's alone


def test_what_a_start_passed_over_within_its_limit_is_no_finding_an_epoch_later(repo, tmp_path):
    """design-save-under-persons-lost: the next epoch's first start does it again, on the same image."""
    under, save, persons = (repo.save(text) for text in ("one", "two", "three"))
    shutil.copytree(repo.repo, tmp_path / "base/main")
    base, line = made_repo(tmp_path / "base"), [[persons, 1], [save, 1], [under, 1]]
    base.torn(persons)
    repo.git("reset", "-q", "--soft", under)
    start = {"name": "start", "run": 1, "ended": 5}
    ask = lambda passed: [f.lost for f in oracles.o5_run([start], tmp_path / "base", {"main": [line]}, oracles.lines_of(repo.wiki), passed)]
    assert ask({"main": [persons, save, under]}) == []
    assert ask({}) == ask({"dev": [persons, save, under]}) == ask({"main": [save, save, under]}) == ask({"main": [persons, under, under]}) == ["a whole commit given up"]
    repo.git("checkout", "-q", "--orphan", "other")
    repo.save("four")
    assert ask({"main": [persons, save, under]}) == ["a whole commit given up"]


@pytest.mark.parametrize("passed, met", [(True, True), (False, False)])
def test_a_cut_before_that_start_was_over_is_judged_with_it(asked, monkeypatch, passed, met):
    dev = asked.wiki / "dev"
    shas = []
    for _ in range(3):
        test_crash_asked.commit(dev)
        shas.append(subprocess.run(["git", "-C", str(dev), "rev-parse", "HEAD"], check=True, capture_output=True, text=True).stdout.strip())
    under, save, persons = shas
    mine, whole = oracles.lines_of(asked.wiki)["dev"], made.spaces_ledger
    brought = Brought(passed={"dev": [persons, save, under]} if passed else {})

    def ledger(*marks, **more):
        out = whole(*marks, **more)
        out.brought = Brought.of(json.loads(json.dumps(brought.said())))
        return out

    judge = oracles.judge
    monkeypatch.setattr(oracles, "judge", lambda *args: judge(*args, given={"dev": [mine]}))
    monkeypatch.setattr(made, "spaces_ledger", ledger)
    (dev / ".git/objects" / persons[:2] / persons[2:]).unlink()
    run, _ = spoiling(monkeypatch, asked, 1, lambda folder: next((dev / ".git/refs/heads").iterdir()).write_text(under + "\n"))
    verdict = run(log=f"a power cut broke the history in {dev}: refs/heads/main went back from {persons} to {under}, its newest whole commit; "
                      f"commits given up: 2: {persons} {save}; the files are as they were\n")
    assert ("O5 a whole commit given up" in test_crash_asked.keys(verdict)) != met and bool(verdict.met[limits.SAVE_PASSED]) == met


def made_repo(folder):
    out = test_crash_judged.JudgedRepo.__new__(test_crash_judged.JudgedRepo)
    out.wiki, out.repo = folder, folder / "main"
    return out


# Around an epoch.

def one_epoch(tmp_path, monkeypatch, judge, marks=(), **spec):
    """epoch.run with one cut, judged by judge; what it wrote."""
    for name in ("base/.zone", "out", "rec/base/.zone"):
        (tmp_path / name).mkdir(parents=True)
    (tmp_path / "rec/base/.zone/config").write_text("c")
    for name, text in (("trace", "t"), ("recording.json", "{}"), ("server.log", "")):
        (tmp_path / "rec" / name).write_text(text)
    ledger = made.spaces_ledger()

    def image(log, cut, folder):
        (folder / ".zone").mkdir(parents=True)

    monkeypatch.setattr(epoch, "record", lambda *args: SimpleNamespace(folder=tmp_path / "rec", marks=list(marks), log=ledger.log, top="/w", said=[]))
    monkeypatch.setattr(epoch, "pick", lambda *args: epoch.whole(ledger.log))
    monkeypatch.setattr(epoch, "image", image)
    monkeypatch.setattr(epoch, "judge", judge)
    epoch.run({"seed": 1, "epoch": 2, "base": str(tmp_path / "base"), "out": str(tmp_path / "out"), "cuts": 1, "known": [], **spec})
    return json.loads((tmp_path / "out/result.json").read_text())


def test_an_epochs_cuts_are_judged_with_what_its_base_brought(tmp_path, monkeypatch):
    brought, seen = Brought({("page", A): (SAFE, "edit by hand")}, {"main": None}, {"main": {"zqt-1-1."}}), []
    result = one_epoch(tmp_path, monkeypatch, lambda folder, ledger, *args, **more: seen.append(ledger.brought) or oracles.Verdict(), brought=brought.said())
    assert seen == [brought] and not result["cut_errors"] and not result["harness"]


def test_a_refusal_beside_a_persons_git_is_counted_by_an_epoch_and_as_it_is_judged_again(tmp_path, monkeypatch):
    monkeypatch.setattr(oracles, "held_out", lambda text: [test_crash_judged.HELD] if text.read() == b"t" else [])
    marks = test_crash_judged.refused_beside()
    result = one_epoch(tmp_path, monkeypatch, lambda *args, **more: oracles.Verdict(), marks)
    assert result["findings"] == [] and result["limits"] == {limits.GIT_HELD: 1} and not result["cut_errors"] and not result["harness"]
    ledger = made.spaces_ledger()
    rec = SimpleNamespace(folder=tmp_path / "rec", marks=marks, log=ledger.log, top="/w", said=[])
    (tmp_path / "before").mkdir()
    to = epoch.keep(tmp_path, {"seed": 1, "epoch": 2}, rec, epoch.whole(ledger.log), True, oracles.Verdict([oracles.Finding("O1", "save", "x", "")]), tmp_path / "before")
    monkeypatch.setattr(epoch, "load", lambda folder: SimpleNamespace(folder=folder, marks=marks, log=ledger.log, top="/w", said=[]))
    verdict = epoch.judge_again(to, tmp_path / "work")
    assert verdict.findings == [] and verdict.met == {limits.GIT_HELD: 1}


@pytest.mark.parametrize("judge, said", [
    (lambda *args, **more: oracles.Verdict(errors=["the pages served: it broke"]), "it broke"),
    (lambda *args, **more: 1 / 0, "ZeroDivisionError")])
def test_an_error_of_the_judging_keeps_its_image(tmp_path, monkeypatch, judge, said):
    result = one_epoch(tmp_path, monkeypatch, judge)
    error, = result["kept_errors"]
    assert result["findings"] == [] and said in result["cut_errors"][0] and error["key"].startswith("harness | ")
    folder = tmp_path / "out/found-0"
    assert error["folder"] == str(folder) and (folder / "image.tar.gz").exists() and (folder / "brought.json").exists()
    assert said in json.loads((folder / "finding.json").read_text())["key"]


def test_a_kept_error_is_no_finding_and_is_in_the_summary(tmp_path, capsys):
    (there := tmp_path / "found-0").mkdir()
    (keep := tmp_path / "keep").mkdir()
    error = {"key": "harness | it broke", "said": "it broke", "folder": str(there)}
    (tmp_path / "result.json").write_text(json.dumps({"cuts": 200, "cut_errors": ["cut 1: it broke"], "kept_errors": [error]}))
    h = hunt.Hunt(tmp_path, 1, 1, keep)
    h.totals.add(h.result(hunt.Running(1, SimpleNamespace(returncode=0), tmp_path, 0), ""))
    kept, = keep.iterdir()
    assert h.totals.code() == hunt.NOTHING and not h.seen and "FINDING" not in capsys.readouterr().out
    assert str(kept) in h.totals.summary(60) and h.totals.folders == {error["key"]: [str(kept)]}


@pytest.mark.parametrize("broken", ["refused to start", "a record left open"])
def test_another_start_that_fails_is_a_finding_with_its_folder(tmp_path, monkeypatch, broken):
    def serving(folder, log):
        log.write_text("it broke")
        if broken != "refused to start":
            made.record_in(folder)
        return SimpleNamespace(up=broken != "refused to start", late=False, took=0.1, stop=lambda: None)

    monkeypatch.setattr(oracles, "Serving", serving)
    draw = epoch.Onward.__init__

    def init(self, spec, out):
        draw(self, spec, out)
        self.after, self.as_left = 0, False

    monkeypatch.setattr(epoch.Onward, "__init__", init)
    result = one_epoch(tmp_path, monkeypatch, lambda *args, **more: oracles.Verdict(mended=True))
    found, = result["findings"]
    assert found["key"].startswith(f"O7 | none | another start on the same: {broken}") and not result["cut_errors"] and not result["next"]
    assert (tmp_path / "out/found-0/image.tar.gz").exists() and found["folder"] == str(tmp_path / "out/found-0")
    assert "it broke" in (tmp_path / "out/found-0/judge.log").read_text()


@pytest.mark.parametrize("base, brought, known", [(epoch.FRESH, None, True), ("what cut 3 of epoch 1 left", None, False),
                                                  ("what cut 3 of epoch 1 left", Brought({("page", A): (SAFE, "x")}), True)])
def test_a_folder_is_judged_again_with_what_its_base_brought(tmp_path, monkeypatch, base, brought, known):
    """One of before says nothing of it: unknown but for a fresh base."""
    ledger = made.spaces_ledger()
    rec = SimpleNamespace(folder=tmp_path / "rec", marks=[], log=ledger.log, said=[])
    (rec.folder / "base").mkdir(parents=True)
    for name in ("trace", "recording.json", "lines.json", "given.json", "brought.json", "server.log"):
        (rec.folder / name).write_text("{}")
    if brought:
        (rec.folder / "brought.json").write_text(json.dumps(brought.said()))
    (before := tmp_path / "before").mkdir()
    to = epoch.keep(tmp_path, {"seed": 1, "epoch": 2, "begins": base}, rec, epoch.whole(ledger.log), True, oracles.Verdict([oracles.Finding("O1", "save", "x", "")]), before)
    if not brought:
        (to / "brought.json").unlink()
    seen = []
    monkeypatch.setattr(epoch, "load", lambda folder: SimpleNamespace(folder=folder, marks=[], log=ledger.log, said=[]))
    monkeypatch.setattr(epoch, "judge", lambda folder, ledger, *args: seen.append(ledger.brought) or oracles.Verdict())
    epoch.judge_again(to, tmp_path / "work")
    assert seen == [(brought or Brought()) if known else None]


def test_a_folder_is_judged_again_with_what_the_runs_own_starts_gave_up(tmp_path, monkeypatch):
    """By the trace, which each folder has."""
    line = f"Zonewiki: a power cut broke the history in /w/main: refs/heads/m went back from {'a' * 40} to {'c' * 40}, its newest whole commit; commits given up: 1: %s; the files\n"
    ledger = made.spaces_ledger(("start", "", 1, 3, []), ("start", "", 6, 8, []))
    rec = SimpleNamespace(folder=tmp_path / "rec", marks=ledger.marks, log=ledger.log, top="/w", said=[(test_crash_judged.before(2), line % ("a" * 40)), (test_crash_judged.before(7), line % ("b" * 40))])
    (rec.folder / "base").mkdir(parents=True)
    for name in ("trace", "recording.json", "lines.json", "given.json", "brought.json", "server.log"):
        (rec.folder / name).write_text("{}")
    (there := tmp_path / "before").mkdir()
    to = epoch.keep(tmp_path, {"seed": 1, "epoch": 2}, rec, epoch.whole(ledger.log), True, oracles.Verdict([oracles.Finding("O1", "save", "x", "")]), there)
    monkeypatch.setattr(epoch, "load", lambda folder: SimpleNamespace(**{**vars(rec), "folder": folder}))
    monkeypatch.setattr(epoch, "_starts", lambda *args: [])
    seen = []
    monkeypatch.setattr(epoch, "judge", lambda folder, ledger, *args: seen.extend(ledger.given_up(k, {}) for k in (2, 5, 9)) or oracles.Verdict())
    epoch.judge_again(to, tmp_path / "work")
    assert seen == [set(), {"a" * 40}, {"a" * 40, "b" * 40}]        # none of a start answered, or begun, after the cut
