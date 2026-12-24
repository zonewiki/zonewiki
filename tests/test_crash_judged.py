"""What the crash hunt promises, asks and accepts (tests/crash: ledger, oracles,
limits, the hunt's own counting), on small folders and repositories made by
hand: each oracle passes a whole one and fails a spoilt one, each limit is met at
its edge and not beyond it. No server, no strace: those run by ./run.sh crash."""

import json
import os
import random
import shutil
import subprocess
from collections import Counter

import pytest

from tests.crash import __main__ as crash
from tests.crash import hunt, limits, ops, oracles, plants
from tests.crash.epoch import pick, worst
from tests.crash.fsmodel import AGE, FILE, FOLDER, PROFILES, Inode, Log, earliest_commit, state, whole
from tests.crash.ledger import COMMIT, DRAFT, PERSONS, PLACE, REMOVED, SAFE, VERSION, Ledger, look
from tests.crash.ops import refused, uncommitted
from tests.crash.trace import HarnessError

P = "main/p.md"
STEPS = 12


def before(i):
    """The trace's length just before op i of judged_ledger's log."""
    return 2 * i - 1


def judged_ledger(*marks, base=("old",), times=None):
    """A ledger over a log of STEPS ops, a second apart or at times. A mark:
    (how, sent, answered, text of p.md or what it did, more)."""
    log = Log()
    git = log.there(0, "main", Inode(FOLDER, 0o755))
    for name in (".git", "refs", "heads"):
        git = log.there(git, name, Inode(FOLDER, 0o755))
    n = log.there(0, "x", Inode(FILE, 0o644))
    for i in range(STEPS):
        t = times[i] if times else float(i)
        if i in SYNC_AT:
            log.sync((t, t, i, 2 * i, 2 * i + 1), git)
        else:
            log.write((t, t, i, 2 * i, 2 * i + 1), n, 0, b"x")
    said = []
    for how, sent, answered, did, *more in marks:
        did = did if isinstance(did, list) else [["page", P, did]]
        said.append({"name": how, "how": how, "run": 1, "begun": before(sent), "ended": None if answered is None else before(answered),
                     "did": did, "open": [], **(more[0] if more else {})})
    return Ledger({("page", P): list(base)} if base else {}, said, log)


SYNC_AT = set()


@pytest.fixture
def synced_at(monkeypatch):
    def at(*ops):
        monkeypatch.setattr(__import__(__name__, fromlist=["x"]), "SYNC_AT", set(ops))
    return at


def page(text):
    return {("page", P): [text]} if text is not None else {}


def wrong(ledger, k, text, killed=False):
    return [f.lost for f in oracles.o1(ledger, k, page(text), killed)]


# The ledger and O1.

def test_a_text_must_hold_once_answered_and_may_while_it_is_under_way():
    ledger = judged_ledger((VERSION, 2, 4, "new"))
    assert wrong(ledger, 2, "old") == [] and wrong(ledger, 2, "new") == ["page old"]      # not sent yet
    assert wrong(ledger, 3, "old") == wrong(ledger, 3, "new") == []
    assert wrong(ledger, 3, "ne") == ["page cut"] and wrong(ledger, 3, None) == ["page gone"]
    assert wrong(ledger, 4, "new") == [] and wrong(ledger, 4, "old") == ["page old"] and wrong(ledger, 4, "") == ["page empty"]


def test_one_never_answered_may_hold_or_not():
    ledger = judged_ledger((VERSION, 2, None, "new"))
    assert wrong(ledger, 9, "old") == wrong(ledger, 9, "new") == []
    # A kill loses nothing: what was found after it stays.
    assert wrong(ledger, 9, "new", killed=True) == [] and wrong(ledger, 9, "old", killed=True) == ["page old"]


def test_a_deletion_holds_and_a_new_page_is_nowhere_before():
    ledger = judged_ledger((VERSION, 1, 2, None), (VERSION, 5, 6, "again"))
    assert wrong(ledger, 3, None) == [] and wrong(ledger, 3, "old") == ["page back"]
    assert wrong(ledger, 6, "again") == []
    assert [f.lost for f in oracles.o1(ledger, 6, {**page("again"), ("page", "main/x.md"): ["?"]})] == ["page from nowhere"]


def test_an_edit_in_place_spoils_the_file_until_zonewiki_syncs_it():
    ledger = judged_ledger((PLACE, 1, 2, "by hand"), (VERSION, 5, 6, "new"))
    assert wrong(ledger, 4, "") == wrong(ledger, 4, "by h") == wrong(ledger, 5, None) == []
    assert wrong(ledger, 6, "") == ["page empty"]
    ledger = judged_ledger((PLACE, 1, 2, "by hand", {"open": [P]}), (COMMIT, 5, 6, []))
    assert wrong(ledger, 5, "") == [] and wrong(ledger, 6, "") == ["page empty"] and wrong(ledger, 6, "by hand") == []


def test_an_edit_renamed_into_place_is_there_or_the_old_text_is():
    ledger = judged_ledger((SAFE, 1, 2, "by hand"))
    assert wrong(ledger, 9, "old") == wrong(ledger, 9, "by hand") == []
    assert wrong(ledger, 9, "") == ["page empty"] and wrong(ledger, 9, None) == ["page gone"]


@pytest.mark.parametrize("how, text", [(PLACE, "by hand"), (SAFE, "by hand"), (REMOVED, None)])
def test_what_a_person_did_holds_after_the_age_limit(how, text):
    for later, held in ((AGE - 0.5, True), (AGE + 0.5, False)):
        times = [float(i) if i < 3 else 1 + later for i in range(STEPS)]
        assert (wrong(judged_ledger((how, 1, 2, text), times=times), 4, "old") == []) == held


def test_a_task_is_in_no_more_files_than_allowed():
    def task(*values):
        return {("task", "t"): list(values)}

    ledger = judged_ledger((VERSION, 1, 2, [["task", "t", "open"]]), (VERSION, 3, 5, [["task", "t", "closed"]]), base=())
    assert oracles.o1(ledger, 4, task("open", "closed")) == [] and oracles.o1(ledger, 5, task("closed")) == []
    assert [f.lost for f in oracles.o1(ledger, 5, task("open", "closed"))] == ["task twice"]
    assert [f.lost for f in oracles.o1(ledger, 4, {})] == ["task gone"]


def test_the_space_is_read_with_its_tasks_and_uploads(tmp_path):
    main = tmp_path / "main"
    for name in (".git", "_assets", "_tasks/lists/l", "deep"):
        (main / name).mkdir(parents=True)
    (main / "deep/p.md").write_text("text")
    (main / ".p.md.hand").write_text("aside")
    (main / "_assets/a.bin").write_bytes(b"abc")
    task = {"id": "t", "title": "T", "description": "", "closed_at": None, "list": "l"}
    (main / "_tasks/lists/l/tasks.json").write_text(json.dumps([task]))
    (main / "_tasks/lists/l/closed.json").write_text("[{")
    there = look(tmp_path)
    assert there["page", "main/deep/p.md"] == ["text"] and there["upload", "main/_assets/a.bin"][0].startswith("3 ba7816bf")
    assert json.loads(there["task", "t"][0]) == ["T", "", False, "l"]
    assert there["task", "closed.json can't be read"] and len(there) == 4


# Repositories.

class JudgedRepo:
    """A wiki whose space main has a history."""

    def __init__(self, folder):
        self.wiki, self.repo = folder, folder / "main"
        self.repo.mkdir()
        self.git("init", "-q", "-b", "main")

    def git(self, *args, at=None):
        env = {**os.environ, **({"GIT_COMMITTER_DATE": f"{at} +0000"} if at else {})}
        r = subprocess.run(["git", "-C", str(self.repo), "-c", "user.name=u", "-c", "user.email=u@example.com", "-c", "gc.auto=0", *args],
                           check=True, capture_output=True, text=True, env=env)
        return r.stdout.strip()

    def save(self, text, name="p.md", at=None, message="s"):
        (self.repo / name).write_text(text)
        self.git("add", "-A")
        self.git("commit", "-q", "-m", message, at=at)
        return self.git("rev-parse", "HEAD")

    def torn(self, rev, data=b""):
        sha = self.git("rev-parse", rev)
        path = self.repo / ".git/objects" / sha[:2] / sha[2:]
        path.chmod(0o644)
        path.write_bytes(data)
        return sha


@pytest.fixture
def repo(tmp_path):
    return JudgedRepo(tmp_path)


def test_o2_a_kept_text_must_be_in_the_history(repo):
    repo.save("by hand")
    repo.save("new")
    objects = oracles.history(repo.repo).objects
    for how, found in (("by hand", 0), ("lost", 1)):
        ledger = judged_ledger((SAFE, 1, 2, how), (VERSION, 3, 5, "new"))
        assert len(oracles.o2(ledger, 5, page("new"), objects)[0]) == found
        # The write not answered yet, and its text there or not.
        assert len(oracles.o2(ledger, 4, page("new"), objects)[0]) == found
        assert oracles.o2(ledger, 4, page(how), objects)[0] == []


def test_o2_asks_only_for_what_zonewiki_keeps():
    def asked(*marks):
        return [(k.value, k.alone and k.alone["how"]) for k in judged_ledger(*marks).kept(9, page("new"))]

    new = (VERSION, 5, 6, "new")
    assert asked((DRAFT, 1, 2, "mine", {"open": [P]}), new) == []                      # a user's own draft
    assert asked((VERSION, 1, 2, "saved"), new) == []                                  # its commit isn't synced, by design
    assert asked((DRAFT, 1, 2, "mine", {"open": [P]}), (COMMIT, 3, 4, []), new) == [("mine", COMMIT)]
    assert asked((SAFE, 1, 2, "hand", {"open": [P]}), new) == [("hand", None)]
    assert asked((SAFE, 1, 2, "hand", {"open": [P]}), (PERSONS, 3, 4, []), new) == []  # a person's commit is theirs
    assert asked((SAFE, 1, 2, "hand", {"open": [P]}), (SAFE, 5, 6, "over")) == []      # a person's write over it too


def test_o5_a_torn_object_is_found_and_the_way_back_to_the_newest_whole_commit(repo):
    first, second, third = (repo.save(text) for text in ("one", "two", "three"))
    line = [third, second, first]
    assert oracles.history(repo.repo).broken == "" and oracles.newest_whole(repo.repo, third, line) == third
    repo.torn("HEAD:p.md")
    assert oracles.history(repo.repo).broken and oracles.newest_whole(repo.repo, third, line) == second
    repo.torn("HEAD~1^{tree}")
    assert oracles.newest_whole(repo.repo, third, line) == first
    assert oracles.newest_whole(repo.repo, "0" * 40, line) == ""


def test_o5_a_text_of_other_bytes_under_its_name_is_torn(repo):
    repo.save("one")
    other = subprocess.run(["git", "hash-object", "-w", "--stdin"], input=b"other", cwd=repo.repo, capture_output=True, check=True).stdout.decode().strip()
    shutil.copy(repo.repo / ".git/objects" / other[:2] / other[2:], repo.repo / "other")
    repo.torn("HEAD:p.md", (repo.repo / "other").read_bytes())
    assert oracles.history(repo.repo).broken


def test_o5_old_commits_and_the_newest_whole_one_must_be_there():
    def asked(after, whole_one="c", old=1000 - AGE - 2):
        line = [["c", 999], ["b", 998], ["a", old]]
        h = [oracles.History(shas[0] if shas else "", [(s, 0) for s in shas], 0) for shas in ("cba", after)]
        return [f.lost for f in oracles.o5_kept("main", h[0], whole_one, h[1], line, 1000.0)]

    assert asked("cba") == [] and asked("ba", whole_one="b") == []
    assert asked("ba") == ["a whole commit given up"]
    assert asked("cb") == ["old commits gone"] and asked("cb", old=1000 - AGE) == []


def test_o6_an_answered_save_uncommitted_and_a_draft(repo):
    repo.save("old")
    (repo.repo / "p.md").write_text("new")
    assert uncommitted(repo.wiki) == [P]

    def asked(k, how=VERSION, notes=None, killed=False):
        found = oracles.o6(judged_ledger((how, 1, 3, "new")), k, repo.wiki, "main", notes or {}, look(repo.wiki), oracles.history(repo.repo).objects, killed)
        return [f.lost for f in found]

    assert asked(3) == asked(3, killed=True) == ["page uncommitted"]
    assert asked(2) == asked(3, DRAFT) == asked(3, SAFE) == []
    st = (repo.repo / "p.md").stat()
    named = {"p.md": [[1, 1], [st.st_mtime_ns, st.st_size], None]}
    assert asked(2, notes=named) == ["noted file uncommitted"] and asked(2, notes=named, killed=True) == []
    assert asked(2, notes={"p.md": [[st.st_mtime_ns + 1, st.st_size]]}) == []
    (repo.repo / "p.md").unlink()
    assert asked(2, notes=named) == ["noted file uncommitted"] and asked(2, notes={"p.md": [None, [1, 1]]}) == []
    repo.save("new")
    assert asked(3) == []
    # A person's newer version, and the page as it was saved before it.
    repo.save("newer")
    (repo.repo / "p.md").write_text("new")
    assert uncommitted(repo.wiki) == [P] and asked(3) == []


def test_o6_task_files_and_uploads_are_never_left(repo):
    (repo.repo / "_tasks").mkdir()
    repo.save("[]", "_tasks/tasks.json")
    (repo.repo / "_tasks/tasks.json").write_text("[ ]")
    (repo.repo / "_assets").mkdir()
    (repo.repo / "_assets/a.bin").write_text("a")
    ledger = judged_ledger((VERSION, 1, 4, [["upload", "main/_assets/a.bin", "1 a"]]))
    for k, found in ((3, ["task file uncommitted"]), (4, ["task file uncommitted", "upload uncommitted"])):
        there = {("upload", "main/_assets/a.bin"): ["1 a"]}
        assert sorted(f.lost for f in oracles.o6(ledger, k, repo.wiki, "main", {}, there, set())) == found


def test_o6_one_entry_a_start(repo):
    before_it = repo.save("one") and oracles.history(repo.repo)
    repo.save("two", message=oracles.REPAIRED)
    assert oracles.o6_one_entry("main", before_it, oracles.history(repo.repo)) == []
    repo.save("three", message=oracles.REPAIRED)
    after = oracles.history(repo.repo)
    assert len(oracles.o6_one_entry("main", before_it, after)) == 1 and oracles.o6_one_entry("main", before_it, after, starts=2) == []


def test_the_saved_note_is_read_also_where_it_was_cut(tmp_path):
    (tmp_path / ".git").mkdir()
    assert oracles.noted(tmp_path) == {}
    (tmp_path / ".git/zonewiki-saved.old").write_text('{"at":1,"files":{"p.md":[1,2]}}\n')
    (tmp_path / ".git/zonewiki-saved").write_text('{"made":"x"}\n{"at":2,"files":{"p.md":null,"q.md":[3,4]}}\n{"at":3,"fil')
    assert oracles.noted(tmp_path) == {"p.md": [[1, 2], None], "q.md": [[3, 4]]}


def test_o7_a_panic_and_a_record_left_open(tmp_path):
    assert oracles.o7_log(tmp_path, "Zonewiki: all is well") == []
    (tmp_path / ".zone/sequences").mkdir(parents=True)
    assert oracles.o7_log(tmp_path, "") == []
    (tmp_path / ".zone/sequences/7").mkdir()
    assert [f.lost for f in oracles.o7_log(tmp_path, "x\npanic: no\n")] == ["panic", "a record left open"]


def test_what_was_wrong_before_any_cut_is_a_finding():
    marks = [{"name": "save", "run": 1}, {"name": "upload", "run": 2, "wrong": "answered 500"}]
    assert [(f.oracle, f.op) for f in oracles.live(marks)] == [("live", "upload")]


# The limits, at the edge and beyond.

def test_design_last_half_minute():
    assert limits.last_half_minute([1, AGE], True)
    assert not limits.last_half_minute([1, AGE + 0.1], True) and not limits.last_half_minute([1], False)


def test_design_persons_commit_lost():
    sha = "ab" * 20
    log = f"Zonewiki: … left as it is (the lost commit {sha} isn't Zonewiki's, or not known to be): …"

    def met(log=log, o1=True, later=AGE, k=5, answered=3, **more):
        times = [0.0] + [later] * (STEPS - 1)
        return limits.persons_commit(log, judged_ledger((PERSONS, 1, answered, [], {"sha": sha, "synced": False, **more}), times=times), k, o1)

    assert met() and met(synced=True, answered=6)
    assert not met(synced=True) and not met(o1=False) and not met(later=AGE + 0.1) and not met(sha="cd" * 20)
    assert not met(log="the branch wasn't written by the last save") and not met(k=1)


def test_putoff_due_sync_forgotten(synced_at):
    def met(run=2, later=AGE, commit=(COMMIT, 2, 3, [])):
        times = [0.0, 0.0, 0.0] + [later] * (STEPS - 3)
        ledger = judged_ledger((DRAFT, 1, 2, "mine", {"open": [P]}), *([commit] if commit else []), (VERSION, 5, 7, "new", {"run": run}), times=times)
        found, met = oracles.o2(ledger, 9, page("new"), set())
        assert len(found) + met[limits.DUE_SYNC] == (1 if commit else 0)
        return bool(met)

    assert met() and not met(run=1) and not met(later=AGE + 0.1) and not met(commit=None)
    synced_at(4)        # all of that .git
    assert not met()
    synced_at(8)        # only after the write over it
    assert met()


# Cuts, counting, plants.

@pytest.mark.parametrize("seed", range(5))
def test_the_cuts_drawn_are_possible(seed):
    ledger, rng = judged_ledger((VERSION, 1, 4, "new"), (VERSION, 5, None, "more")), random.Random(seed)
    ledger.log.sync((99.0, 99.0, STEPS, 2 * STEPS, 2 * STEPS + 1), 1)
    for n in range(10):
        state(ledger.log, pick(ledger.log, ledger, n, rng))
    for profile in PROFILES:
        cut = worst(ledger.log, 9, profile, rng)
        assert cut.commit == earliest_commit(ledger.log, 9, profile) and state(ledger.log, cut) != state(ledger.log, whole(ledger.log, 9))


def result(cuts=20, harness=None, findings=(), cut_errors=()):
    return {"cuts": cuts, "kills": 1, "limits": {limits.YOUNG_LOCK: 1}, "harness": harness, "cut_errors": list(cut_errors),
            "findings": [{"key": key} for key in findings]}


@pytest.mark.parametrize("results, code", [
    ([], 2),                                                        # nothing judged is no pass
    ([result(cuts=0)], 2),
    ([result()], 0),
    ([result(), result(findings=["O1 | save | page old"])], 1),
    ([result()] * 99 + [result(harness="it broke")], 0),            # 1 % is allowed
    ([result()] * 98 + [result(harness="it broke")], 2),
    ([result(cut_errors=["cut 1: no"])], 2),
])
def test_how_a_hunt_ends(results, code):
    totals = hunt.Totals()
    for r in results:
        totals.add(r)
    assert totals.code() == code
    said = totals.summary(60)
    assert f"(exit code {code})" in said and all(name in said for name in limits.SAID)
    assert not results or f"{len(results)} {limits.YOUNG_LOCK}" in said


def test_the_same_finding_is_kept_three_times_and_then_counted(tmp_path, monkeypatch, capsys):
    keep, there = tmp_path / "keep", tmp_path / "found-0"
    keep.mkdir()
    there.mkdir()
    (there / "report.txt").write_text("x" * 100)
    h = hunt.Hunt(tmp_path, 1, 1, keep)
    found = {"key": "O1 | save | page old", "said": "…", "folder": str(there), "oracle": "O1"}
    for epoch in range(5):
        h.keep_one(hunt.Running(epoch, None, tmp_path, 0), found)
    assert len(list(keep.iterdir())) == 3 and capsys.readouterr().out.count("FINDING") == 1
    monkeypatch.setattr(hunt, "KEEP_MAX", 350)
    h.keep_one(hunt.Running(9, None, tmp_path, 0), {**found, "key": "O5 | none | other"})
    assert len(list(keep.iterdir())) == 3 and "full" in h.totals.folders["O5 | none | other"][0]


def test_one_hunt_at_a_time(tmp_path):
    with hunt.only_one(tmp_path):
        with pytest.raises(HarnessError, match="another hunt runs"):
            hunt.only_one(tmp_path)
    hunt.only_one(tmp_path).close()


def test_an_epoch_that_hangs_ends_alone_and_counts_as_an_error(tmp_path, monkeypatch):
    out = tmp_path / "epoch-1"
    out.mkdir()
    (out / "epoch.log").write_text("the last it said")
    proc = subprocess.Popen(["sh", "-c", "sleep 60 & wait"], env={**os.environ, "CRASH_EPOCH": str(out)}, start_new_session=True)
    h = hunt.Hunt(tmp_path, 1, 1, None)
    h.running = [hunt.Running(1, proc, out, 0.0)]
    h.collect()
    assert proc.returncode and not hunt._marked(str(out)) and not h.running and not out.exists()
    assert "took over" in h.totals.errors[0] and "the last it said" in h.totals.errors[0]


def test_a_hunt_stopped_early_writes_its_summary_and_ends_by_what_it_found(tmp_path, monkeypatch, capsys):
    out = tmp_path / "epoch-1"
    out.mkdir()
    (out / "result.json").write_text(json.dumps(result(cuts=7, findings=["O1 | save | page old"])).replace('"key"', '"folder": "", "said": "", "key"'))

    def go(self, seconds):
        self.running = [hunt.Running(1, None, out, 0.0)]
        raise crash.Stopped

    monkeypatch.setenv("ZONE_CRASH_KEEP", str(tmp_path / "keep"))
    monkeypatch.setattr(hunt.Hunt, "make_base", lambda self: None)
    monkeypatch.setattr(hunt.Hunt, "go", go)
    monkeypatch.setattr(hunt, "room", lambda folder: None)
    monkeypatch.setattr(hunt, "binary", lambda: None)
    assert hunt.hunt(tmp_path, 5, 60, 1) == 1
    summary, = (tmp_path / "keep").glob("summary-*-s5.txt")
    assert "7 cuts, 1 findings" in summary.read_text() and "stopped before its time" in summary.read_text()
    assert "7 cuts" in capsys.readouterr().out


def test_a_copy_of_a_killed_wiki_is_of_this_boot(tmp_path):
    (tmp_path / ".zone").mkdir()
    (tmp_path / "main/.git").mkdir(parents=True)
    (tmp_path / "main/.git/HEAD").write_text("ref: refs/heads/main")
    oracles.mark_here(tmp_path)     # no mark: nothing to do
    (tmp_path / ".zone/booted").write_text('{"boot":"x","folder":"1:2","whole":{"main":"3:4:5","gone":"6:7:8"}}')
    oracles.mark_here(tmp_path)
    mark = json.loads((tmp_path / ".zone/booted").read_text())
    git, head = (tmp_path / "main/.git").stat(), (tmp_path / "main/.git/HEAD").stat()
    assert mark["whole"] == {"main": f"{git.st_dev}:{git.st_ino}:{head.st_ctime_ns}", "gone": "6:7:8"}
    assert mark["folder"] == f"{git.st_dev}:{tmp_path.stat().st_ino}" and len(mark["boot"]) == 36


@pytest.mark.parametrize("name", plants.PLANTS)
def test_a_plants_place_is_there_once(name, tmp_path):
    plant = plants.PLANTS[name]
    said = json.loads(plants.overlay(plant, tmp_path).read_text())["Replace"]
    (source, changed), = said.items()
    assert open(source).read() != open(changed).read() and set(plant.oracles) <= oracles.SPEC.keys()
    with pytest.raises(HarnessError, match="0 times"):
        plants.overlay(plants.Plant("", plant.file, "not in this file", "", ()), tmp_path)


def test_refusals_are_told_from_answers():
    class Answer:
        def __init__(self, status, location="", said=None):
            self.status_code, self.said = status, said
            self.headers = {"Location": location, "Content-Type": "application/json" if said is not None else "text/html"}

        def get_json(self, silent):
            return self.said

    assert Counter(refused(a) for a in (Answer(302, "/page/main/p"), Answer(200, said={"url": "x"}), Answer(200, said=[1]),
                                        Answer(200, said={"result": {"isError": False}}))) == {False: 4}
    assert Counter(refused(a) for a in (Answer(302, "/edit/main/p?conflict=1"), Answer(404), Answer(200, said={"error": "no"}),
                                        Answer(200, said={"result": {"isError": True}}))) == {True: 4}


class IdleSession:
    """A session whose client finds the server gone."""

    def __init__(self, error):
        self.marks, self.error = [], error

    def length(self):
        return 1

    def ask(self):
        raise self.error


@pytest.mark.parametrize("idle, error, marks, wrong", [
    (True, ConnectionRefusedError(), 0, None),      # nothing was sent
    (True, ConnectionResetError(), 1, None),        # sent as it went: may hold or not
    (False, ConnectionRefusedError(), 1, "save got no answer: ConnectionRefusedError: "),
])
def test_an_idle_server_that_went_isnt_a_dropped_connection(repo, monkeypatch, idle, error, marks, wrong):
    repo.save("old")
    monkeypatch.setattr(ops.settings, "ENV", {"ZONE_IDLE_EXIT": "2s"} if idle else {})
    epoch = ops.Epoch(random.Random(1), "zqt-1")
    epoch.s, epoch.wiki, epoch.there, epoch.open = s, _, _, _ = IdleSession(error), repo.wiki, look(repo.wiki), []
    try:
        epoch.do("save", VERSION, s.ask)
        assert not idle
    except ops.Slept:
        assert idle
    assert [m.get("wrong") for m in s.marks] == [wrong] * marks and all(m["ended"] is None for m in s.marks)
