"""The crash hunt's later starts (O8, tests/crash/again.py) and its chains, an
epoch on what a cut of another left (tests/crash/epoch.py Onward, hunt.py
Chain). On folders and repositories made by hand; no server, no strace."""

import json
import shutil
import subprocess
from types import SimpleNamespace

import pytest

from tests import test_crash_asked, test_crash_judged
from tests import test_crash_spaces as made
from tests.crash import again, epoch, hunt, limits, oracles
from tests.crash.fsmodel import AGE
from tests.crash.ledger import VERSION
from tests.crash.oracles import REPAIRED, History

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
                                           "-m", REPAIRED], check=True)
    run, _ = spoiling(monkeypatch, asked, 2, entry)
    assert test_crash_asked.keys(run()) == ["O8 the second start: a second entry"]
    (dev / ".git" / oracles.NOTE).write_text("{}\n")
    run, _ = spoiling(monkeypatch, asked, 2, entry)
    verdict = run(log=f"the history in {dev} {oracles.UNCHECKED}: why\n")
    assert not [key for key in test_crash_asked.keys(verdict) if key.startswith("O8")] and not verdict.mended


def test_after_a_cut_the_next_boots_start_makes_no_entry(asked, monkeypatch):
    run, _ = spoiling(monkeypatch, asked, 3, lambda folder: subprocess.run(
        ["git", "-C", str(folder / "dev"), "-c", "user.name=u", "-c", "user.email=u@example.com", "commit", "-q", "--allow-empty", "-m", REPAIRED], check=True))
    assert test_crash_asked.keys(run()) == ["O8 a start in the next boot: a second entry"]


@pytest.mark.parametrize("at, found", [(2, ["O8 the second start: a second entry"]), (3, [])])
def test_after_a_kill_the_next_boots_start_may_make_its_entry(asked, monkeypatch, at, found):
    """In the same boot a start commits no text a kill left (C8 of the design's check)."""
    entry = lambda folder: subprocess.run(["git", "-C", str(folder / "dev"), "-c", "user.name=u", "-c", "user.email=u@example.com", "commit", "-q",
                                           "--allow-empty", "-m", REPAIRED], check=True)
    judge = oracles.judge
    monkeypatch.setattr(oracles, "judge", lambda *args: judge(*args, killed=True))
    run, _ = spoiling(monkeypatch, asked, at, entry)
    assert test_crash_asked.keys(run()) == found


def test_o8_isnt_asked_beside_a_change_that_waits_and_is_beside_one_left_for_good(asked, monkeypatch):
    made.record_in(asked.wiki, "dev/zz.md", "main/zz.md")
    said = "O8: a change across spaces waits for a later start"
    assert asked(log="A sequence 00ab isn't finished and removed: why\n").unasked[said] == 1
    verdict = asked(log=made.LEFT)
    assert said not in verdict.unasked and not verdict.mended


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
    monkeypatch.setattr(epoch, "record", lambda *args: SimpleNamespace(folder=tmp_path / "rec", marks=[], log=ledger.log))
    monkeypatch.setattr(epoch, "ledger_of", lambda rec: ledger)
    monkeypatch.setattr(epoch, "pick", lambda *args: epoch.whole(ledger.log))
    monkeypatch.setattr(epoch, "image", lambda log, cut, folder: folder.mkdir())
    monkeypatch.setattr(epoch, "judge", lambda *args, **more: said.append(more["given"]) or oracles.Verdict())
    epoch.run({"seed": 1, "epoch": 2, "base": str(tmp_path / "base"), "out": str(tmp_path / "out"), "cuts": 1, "known": [], "given": given})
    assert said == [given] and json.loads((tmp_path / "rec/given.json").read_text()) == given


class Settled:
    """The start of its own that a base not taken as it lay gets."""
    up, late, starts = True, False, []

    def __init__(self, folder, log):
        self.starts.append(folder)

    def stop(self):
        pass


@pytest.fixture
def onward(tmp_path, monkeypatch):
    monkeypatch.setattr(epoch, "Serving", type("Served", (Settled,), {"starts": []}))
    left = tmp_path / "image-0"
    (left / ".zone").mkdir(parents=True)
    (left / "p").write_text("as cut")
    (tmp_path / "config").write_text("c")

    def take(ledger=made.spaces_ledger(), k=5, killed=False, mended=True, as_left=True):
        o = epoch.Onward({"seed": 1, "epoch": 7, "cuts": 20, "begins": "x"}, tmp_path)
        o.after, o.of_kill, o.as_left = 0, True, as_left
        o.copy(left, killed)
        verdict = oracles.Verdict(mended=mended)
        got = o.take(verdict, ledger, k, "cut 3", killed, tmp_path / "config", {"main": [["b", 2]]}, {"main": [[["a", 1]]]})
        if got:
            o.copy(left, killed)        # one is enough
        return got, epoch.Serving.starts

    take.next = tmp_path / "next"
    return take


def test_an_epoch_goes_on_from_a_cut_as_it_lay_with_the_lines_it_had(onward):
    got, starts = onward()
    assert (onward.next / "p").read_text() == "as cut" and starts == []
    assert got["given"] == {"main": [[["b", 2]], [["a", 1]]]} and got["begins"] == "what cut 3 of epoch 7 left, as it lay; that one began with x"
    assert not got["same_boot"] and onward(killed=True)[0]["same_boot"]


def test_one_with_something_wrong_is_no_base(onward):
    assert onward(mended=False)[0] is None and not onward.next.exists()


def test_a_cut_move_is_finished_before_the_next_epoch(onward):
    cut_move = made.spaces_ledger(made.moved(answered=7))
    started = made.spaces_ledger(made.moved(None, []), ("start", "", 6, 8, []))
    for ledger, k, more, settled in ((started, 7, {}, 1), (started, 9, {}, 0), (cut_move, 5, {}, 1), (cut_move, 8, {}, 0), (made.spaces_ledger(), 5, {"as_left": False}, 1)):
        epoch.Serving.starts.clear()
        got, starts = onward(ledger, k, **more)
        assert len(starts) == settled and (got["given"] == {}) == bool(settled)


def test_a_change_left_open_is_finished_before_the_next_epoch(onward, monkeypatch):
    left = onward.next.parent / "image-0"
    made.record_in(left)
    monkeypatch.setattr(epoch.Serving, "stop", lambda self: shutil.rmtree(onward.next / ".zone/sequences"))
    assert onward()[0]["given"] == {} and len(epoch.Serving.starts) == 1


def test_a_base_whose_own_start_fails_is_said(onward):
    epoch.Serving.up = False
    (onward.next.parent / "next.log").write_text("it broke")
    with pytest.raises(epoch.HarnessError, match="it broke"):
        onward(as_left=False)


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
    for name, text in (("trace", "t"), ("recording.json", "{}"), ("lines.json", "{}"), ("given.json", '{"main": []}'), ("server.log", "")):
        (rec.folder / name).write_text(text)
    monkeypatch.setattr(epoch, "ledger_of", lambda rec: ledger)
    (before := tmp_path / "before").mkdir()
    verdict = oracles.Verdict([oracles.Finding("O1", "save", "page old", "")])
    spec = {"seed": 1, "epoch": 2, "begins": "what cut 3 of epoch 1 left"}
    to = epoch.keep(tmp_path, spec, rec, epoch.whole(ledger.log), True, verdict, before)
    epoch._untar(to / "base.tar.gz", tmp_path / "again")
    assert (tmp_path / "again/p").read_text() == "the base" and json.loads((to / "given.json").read_text()) == {"main": []}
    assert "what cut 3 of epoch 1 left" in (to / "report.txt").read_text() and json.loads((to / "finding.json").read_text())["base"] == spec["begins"]
    # And judge asks with the lines that base had.
    (to / "given.json").write_text('{"main": [[["a", 1]]]}')
    said = []
    monkeypatch.setattr(epoch, "load", lambda folder: SimpleNamespace(folder=folder, marks=ledger.marks, log=ledger.log))
    monkeypatch.setattr(epoch, "judge", lambda *args: said.append(args[-2:]) or oracles.Verdict())
    epoch.judge_again(to, tmp_path / "work")
    assert said == [(True, {"main": [[["a", 1]]]})]
